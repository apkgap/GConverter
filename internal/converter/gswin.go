package converter

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/apkgap/gconverter/internal/domain"
)

// gswin.go — the Ghostscript adapter (docs/00 §7.2: "PDF rasterize via gswin64c.exe").
// The legacy app rasterized PDFs through Magick.NET's in-process Ghostscript hook
// (MagickNET.SetGhostscriptDirectory, docs/01 §0.3); with no ImageMagick in the Go port the
// CLI front-end is driven directly. All launches go through RunHidden (CREATE_NO_WINDOW +
// Job Object), so cancellation kills gs immediately.

// compressPDF rewrites a document with Ghostscript's balanced image downsampling preset.
func (c *imageConverter) compressPDF(ctx context.Context, job *domain.Job) error {
	gs, err := c.reg.ensureGhostscript()
	if err != nil {
		return err
	}
	runCtx, done := c.childContext(ctx)
	defer done()
	if c.isAborted(runCtx) {
		return context.Canceled
	}

	tempDir, err := os.MkdirTemp("", "gconverter-compress-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tempDir)
	// Ghostscript on Windows can misread Unicode paths passed as CLI arguments.
	// Go opens the original and output paths, and Ghostscript sees only ASCII filenames.
	const inputName, resultName = "input.pdf", "compressed.pdf"
	original, err := os.Open(job.InputPath)
	if err != nil {
		return err
	}
	defer original.Close()
	staged, err := os.Create(filepath.Join(tempDir, inputName))
	if err != nil {
		return err
	}
	originalSize, stageErr := io.Copy(staged, original)
	if err := errors.Join(stageErr, staged.Close(), original.Close(), runCtx.Err()); err != nil {
		return err
	}
	args := []string{"-dSAFER", "-dBATCH", "-dNOPAUSE", "-dPDFSTOPONERROR", "-sDEVICE=pdfwrite",
		"-dPDFSETTINGS=/ebook", "-sOutputFile=" + resultName, "-f", inputName}
	c.reg.setSlot(job.ID, 0)
	c.reg.setUserState(job.ID, UserStateConversion)
	err = runHiddenInDir(runCtx, gs, args, tempDir, func(_ string, line string) {
		logf(c.reg.Logger(), "gs output: %s", line)
	})
	if c.isAborted(runCtx) {
		return context.Canceled
	}
	if err != nil {
		return fmt.Errorf("PDF compression failed: %w", err)
	}
	src, err := os.Open(filepath.Join(tempDir, resultName))
	if err != nil {
		return err
	}
	defer src.Close()
	info, err := src.Stat()
	if err != nil {
		return err
	}
	if info.Size() == 0 {
		return errors.New(ErrorCantFindOutputFiles)
	}
	if info.Size() >= originalSize {
		return &JobFailedError{Message: "The PDF is already compact at this quality. No smaller file was produced."}
	}
	dst, err := os.Create(job.OutputPaths[0])
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(dst, src)
	return errors.Join(copyErr, dst.Close(), runCtx.Err())
}

// countPDFPages asks gs for pdfpagecount. Command shape (classic Ghostscript idiom, verified
// against GPL Ghostscript 10.x; -dNOSAFER is required because the file operand comes from a -c
// program string):
//
//	gswin64c -q -dNODISPLAY -dBATCH -dNOPAUSE -dNOSAFER -c "(<escaped path>) (r) file runpdfbegin pdfpagecount = quit"
//
// stdout carries the integer.
func countPDFPages(ctx context.Context, reg *Registry, pdfPath string) (int, error) {
	gs, err := reg.ensureGhostscript()
	if err != nil {
		return 0, err
	}
	psProgram := fmt.Sprintf("(%s) (r) file runpdfbegin pdfpagecount = quit", gsEscapeString(pdfPath))
	args := []string{"-q", "-dNODISPLAY", "-dBATCH", "-dNOPAUSE", "-dNOSAFER", "-c", psProgram}

	var out strings.Builder
	runErr := RunHidden(ctx, gs, args, func(stream, line string) {
		if stream == "stdout" {
			out.WriteString(line)
			out.WriteByte('\n')
		} else {
			logf(reg.Logger(), "gs output: %s", line)
		}
	})
	if runErr != nil {
		var es *ExitStatus
		if !errors.As(runErr, &es) {
			logf(reg.Logger(), "ghostscript launch failure: %v", runErr)
			return 0, errors.New(ErrorFailedToLaunchGhostscript)
		}
	}
	m := pdfPageCountRe.FindStringSubmatch(out.String())
	if m == nil {
		return 0, errors.New(ErrorCantFindOutputFiles + " (pdf page count unreadable)")
	}
	n, err := strconv.Atoi(m[1])
	if err != nil || n <= 0 {
		return 0, errors.New(ErrorCantFindOutputFiles + " (pdf page count invalid)")
	}
	return n, nil
}

// pdfPageCountRe extracts the bare integer line printed by `pdfpagecount =`.
var pdfPageCountRe = regexp.MustCompile(`(?m)^([0-9]+)\s*$`)

// rasterizePDF renders (at most) pageCount pages of the input to PNG files at the requested
// DPI using the §4.1 density math already applied by the caller (200f × scaleFactor × 1):
//
//	gswin64c -q -dBATCH -dNOPAUSE -dNOSAFER -sDEVICE=png16m -r{dpi} -o {temp}name-%d.png {input}
//
// Returns the per-page temp paths in page order (missing trailing pages are dropped; a
// single-page document whose output ignored the counter is accepted too).
func rasterizePDF(ctx context.Context, reg *Registry, pdfPath string, dpi int, pageCount int) ([]string, error) {
	gs, err := reg.ensureGhostscript()
	if err != nil {
		return nil, err
	}
	if dpi <= 0 {
		dpi = int(baseDpiForPdfConversion)
	}
	tmpBase := reg.uniquePath(joinTemp(trimPathToName(pdfPath) + "-page"))
	outPattern := tmpBase + "-%d.png"

	args := []string{
		"-q", "-dBATCH", "-dNOPAUSE", "-dNOSAFER",
		"-sDEVICE=png16m",
		fmt.Sprintf("-r%d", dpi),
		"-o", outPattern,
		pdfPath,
	}
	logf(reg.Logger(), "Execute command: %s %s", gs, strings.Join(args, " "))

	runErr := RunHidden(ctx, gs, args, func(stream, line string) {
		logf(reg.Logger(), "gs output: %s", line)
	})
	if runErr != nil {
		var es *ExitStatus
		if !errors.As(runErr, &es) {
			logf(reg.Logger(), "ghostscript launch failure: %v", runErr)
			return nil, errors.New(ErrorFailedToLaunchGhostscript)
		}
	}

	pages := make([]string, 0, pageCount)
	for i := 1; i <= pageCount; i++ {
		p := fmt.Sprintf(outPattern, i)
		if !fileExists(p) {
			break
		}
		pages = append(pages, p)
	}
	if len(pages) == 0 {
		// Older gs naming without the counter for single-page documents.
		single := strings.Replace(outPattern, "-%d.png", ".png", 1)
		if fileExists(single) {
			pages = append(pages, single)
		}
	}
	if len(pages) == 0 {
		return nil, errors.New(ErrorCantFindOutputFiles)
	}
	return pages, nil
}

// gsEscapeString doubles backslashes and escapes parentheses for use inside a PostScript
// literal string — the quoting Ghostscript's CLI parser expects on Windows paths.
func gsEscapeString(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch r {
		case '\\':
			b.WriteString("\\\\")
		case '(':
			b.WriteString("\\(")
		case ')':
			b.WriteString("\\)")
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}
