package converter

// office_fallback.go — the LibreOffice headless fallback (docs/00 §7.2: "…with LibreOffice
// `soffice --headless --convert-to pdf` fallback when Office is absent"). The machine targeted
// by Phase 2 has neither Office COM servers nor LibreOffice guaranteed, so the chain degrades
// to the exact legacy per-app resource failure (officeConverter.Prepare → JobFailedError);
// when a soffice IS discoverable, document conversion goes through it and the "Pdf to image"
// chain runs unchanged.

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"

	"github.com/apkgap/gconverter/internal/domain"
)

// sofficeEngine implements officeEngine with the LibreOffice CLI. Page counting is not
// expressible through --convert-to, so the engine exports once (into %TEMP%), counts pages
// with Ghostscript (the same §4.1 page model as the image pipeline), and hands the exported
// pdf to Convert via exportedPDF()/preExported() (office.go relocation step).
type sofficeEngine struct {
	reg      *Registry
	binary   string
	exported string // temp pdf produced during Prepare (chain path only)
}

// newSofficeEngine discovers a usable soffice binary; nil when absent (the caller then fails
// the job with the legacy resource text).
func newSofficeEngine(reg *Registry) officeEngine {
	bin := findSoffice()
	if bin == "" {
		return nil
	}
	return &sofficeEngine{reg: reg, binary: bin}
}

// findSoffice checks PATH first (Linux/macOS convention), then the Windows install roots.
func findSoffice() string {
	if p, err := exec.LookPath("soffice"); err == nil {
		return p
	}
	if p, err := exec.LookPath("libreoffice"); err == nil {
		return p
	}
	if runtime.GOOS == "windows" {
		for _, env := range []string{"ProgramFiles(x86)", "ProgramFiles", "LOCALAPPDATA"} {
			base := os.Getenv(env)
			if base == "" {
				continue
			}
			candidate := filepath.Join(base, "LibreOffice", "program", "soffice.exe")
			if fileExists(candidate) {
				return candidate
			}
		}
	} else {
		for _, p := range []string{"/usr/bin/soffice", "/usr/lib/libreoffice/program/soffice", "/Applications/LibreOffice.app/Contents/MacOS/soffice"} {
			if fileExists(p) {
				return p
			}
		}
	}
	return ""
}

func (e *sofficeEngine) available(_ domain.OfficeApplication) bool { return e.binary != "" }

func (e *sofficeEngine) preExported() bool { return e.exported != "" }

// exportedPDF reports the temp pdf produced during Prepare (interface checked by office.go).
func (e *sofficeEngine) exportedPDF() string { return e.exported }

func (e *sofficeEngine) pageCount(ctx context.Context, app domain.OfficeApplication, inputPath string) (int, error) {
	outDir := joinTemp(trimPathToName(inputPath) + "-soffice-export")
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return 0, err
	}
	pdf := filepath.Join(outDir, stemOf(inputPath)+".pdf")
	if err := e.runConvert(ctx, inputPath, outDir); err != nil {
		return 0, err
	}
	if !fileExists(pdf) {
		return 0, errors.New(ErrorCantFindOutputFiles)
	}
	e.exported = pdf
	count, err := countPDFPages(ctx, e.reg, pdf)
	if err != nil {
		return 0, err
	}
	return count, nil
}

func (e *sofficeEngine) exportPDF(ctx context.Context, app domain.OfficeApplication, inputPath, outPath string) error {
	outDir := filepath.Dir(outPath)
	if e.exported != "" && sameAbsPath(e.exported, outPath) {
		return nil // the Prepare export already produced exactly this file
	}
	if err := e.runConvert(ctx, inputPath, outDir); err != nil {
		return err
	}
	produced := filepath.Join(outDir, stemOf(inputPath)+".pdf")
	if !fileExists(produced) {
		return errors.New(ErrorCantFindOutputFiles)
	}
	if produced != outPath {
		if err := fileCopy(produced, outPath); err != nil {
			return err
		}
		_ = osRemove(produced)
	}
	return nil
}

// runConvert executes `soffice --headless --convert-to pdf --outdir <dir> <input>`.
func (e *sofficeEngine) runConvert(ctx context.Context, inputPath, outDir string) error {
	args := []string{"--headless", "--norestore", "--convert-to", "pdf", "--outdir", outDir, inputPath}
	logf(e.reg.Logger(), "Execute command: %s %v.", e.binary, args)
	err := RunHidden(ctx, e.binary, args, func(stream, line string) {
		logf(e.reg.Logger(), "soffice output: %s", line)
	})
	if err != nil {
		var es *ExitStatus
		if !errors.As(err, &es) {
			return fmt.Errorf("%w (%v)", errOfficeLoadFailed, err)
		}
	}
	return nil
}

// stemOf is Path.GetFileNameWithoutExtension.
func stemOf(p string) string {
	f := trimPathToName(p)
	return trimNameExt(f)
}

func trimNameExt(f string) string {
	if i := lastDot(f); i > 0 {
		return f[:i]
	}
	return f
}

func lastDot(s string) int {
	for i := len(s) - 1; i >= 0; i-- {
		if s[i] == '.' {
			return i
		}
	}
	return -1
}

// sameAbsPath compares cleaned absolute forms.
func sameAbsPath(a, b string) bool {
	aa, ea := filepath.Abs(a)
	bb, eb := filepath.Abs(b)
	if ea != nil || eb != nil {
		return a == b
	}
	return aa == bb
}
