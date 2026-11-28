package converter

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"time"

	"github.com/apkgap/gconverter/internal/domain"
)

// officeConverter ports ConversionJob_Office + _Word/_Excel/_PowerPoint (docs/01 §4.4) —
// backend name "office".
//
//	office input ──(PDF export: COM on Windows, soffice fallback)──▶ intermediate.pdf
//	 └─ OutputType==Pdf: the EXPORTED PDF IS the job's single output (no chain, pdfDirect)
//	 └─ otherwise: chained preset "Pdf to image" (domain.CloneForChain + "pdf") runs through
//	    the SAME registry (factory re-entry: pdf + image output → image pipeline; Ico → ico
//	    chain; Gif → gif chain; other outputs fall to ffmpeg and fail there, legacy parity),
//	    handed the OUTER job's fully generated path list — the chained stage performs no
//	    uniquification of its own (§4.4).
//
// Office jobs are NEVER cancelable (ConversionJob_Office.cs:29 — engine enforces
// JobDTO.Cancelable=false and Cancel() is a documented no-op).
//
// DEVIATION 1 (BUILDLOG_B): Excel page count SUMS per-sheet Pages.Count; the legacy assigned
// it inside the loop and therefore counted only the LAST worksheet (docs/01 §4.4 row
// "Page count", flagged fix-or-replicate — the brief orders the fix).
type officeConverter struct {
	reg *Registry
	app domain.OfficeApplication

	mu         sync.Mutex
	engine     officeEngine
	intermed   string // temp pdf for the chain stage; == output slot for Pdf output
	pdfDirect  bool
	chainJob   *domain.Job
	chainConv  domain.Converter
	chainOwned bool // true once Convert created the chain (export-first ordering)
}

func newOfficeConverter(reg *Registry, app domain.OfficeApplication) *officeConverter {
	return &officeConverter{reg: reg, app: app}
}

// Name is the stable backend id ("office", docs/00 §4).
func (c *officeConverter) Name() string { return "office" }

// officeEngine abstracts the app-level automation surface so Windows can drive IDispatch and
// every platform (plus the Windows-without-Office branch) can drive LibreOffice.
type officeEngine interface {
	// available reports whether this engine can process documents for app.
	available(app domain.OfficeApplication) bool
	// pageCount returns the number of output pages the chain would produce (1 for PDF output
	// documents handled by pdfDirect; the caller short-circuits that case).
	pageCount(ctx context.Context, app domain.OfficeApplication, inputPath string) (int, error)
	// exportPDF converts the document to PDF at outPath.
	exportPDF(ctx context.Context, app domain.OfficeApplication, inputPath, outPath string) error
	// preExported lets engines that produced the intermediate PDF during Prepare (the soffice
	// page-count strategy) tell Convert to skip a duplicate export.
	preExported() bool
}

// missingMessage selects the legacy resource text for an unavailable app (§4.4 table).
func (c *officeConverter) missingMessage() string {
	switch c.app {
	case domain.OfficeWord:
		return ErrorMicrosoftWordIsNotAvailable
	case domain.OfficePowerPoint:
		return ErrorMicrosoftPowerPointIsNotAvailable
	case domain.OfficeExcel:
		return ErrorMicrosoftExcelIsNotAvailable
	}
	return ErrorMicrosoftOfficeIsNotAvailable
}

// Prepare mirrors the availability probe of ConversionJob_Office.Initialize: when nothing can
// render the document the job fails with the exact resource string (a legacy ConversionFailed
// inside Initialize — JobFailedError semantics). Then GetOutputFilesCount (§4.4):
// Pdf output = 1; otherwise the document's page/slide/sheet-page count.
func (c *officeConverter) Prepare(ctx context.Context, job *domain.Job) (int, error) {
	if job.Preset == nil {
		return 0, domain.ErrNilPreset
	}
	engine := newOfficeEngine(c.reg)
	if engine == nil || !engine.available(c.app) {
		return 0, &JobFailedError{Message: c.missingMessage()}
	}
	c.mu.Lock()
	c.engine = engine
	c.pdfDirect = job.Preset.OutputType == domain.OutputPdf
	c.mu.Unlock()

	if job.Preset.OutputType == domain.OutputPdf {
		return 1, nil // all three legacy jobs return 1 immediately for Pdf output
	}
	return engine.pageCount(ctx, c.app, job.InputPath)
}

// OnOutputPathsAssigned resolves the intermediate path exactly like the three legacy
// Initialize bodies: Pdf output writes straight to the final slot; otherwise the temp PDF is
// GenerateUniquePath(tempdir + GetFileNameWithoutExtension(INPUT) + ".pdf").
func (c *officeConverter) OnOutputPathsAssigned(ctx context.Context, job *domain.Job) error {
	c.mu.Lock()
	engine := c.engine
	direct := c.pdfDirect
	c.mu.Unlock()
	if engine == nil {
		return errors.New(c.missingMessage())
	}

	if direct {
		c.mu.Lock()
		c.intermed = job.OutputPath()
		c.mu.Unlock()
		return nil
	}
	inter := uniqueTempPDF(c.reg, job.InputPath)
	c.mu.Lock()
	c.intermed = inter
	c.mu.Unlock()
	return nil
}

// uniqueTempPDF: Path.GetTempPath() + Path.GetFileNameWithoutExtension(InputFilePath) + ".pdf".
func uniqueTempPDF(reg *Registry, inputPath string) string {
	dir, stem := pathWithoutExt(inputPath)
	_ = dir
	return reg.uniquePath(filepath.Join(tempDir(), stem+".pdf"))
}

// Convert runs the legacy Convert body (§4.4): "Read document" → load/export → "Conversion" →
// chained stage with 40 ms progress mirroring → intermediate cleanup.
func (c *officeConverter) Convert(ctx context.Context, job *domain.Job) error {
	c.mu.Lock()
	engine, inter, direct := c.engine, c.intermed, c.pdfDirect
	c.mu.Unlock()
	if engine == nil {
		return errors.New(c.missingMessage())
	}

	c.reg.reportProgress(job.ID, 0, UserStateReadDocument)

	if direct {
		if err := engine.exportPDF(ctx, c.app, job.InputPath, inter); err != nil {
			if errors.Is(err, errOfficeLoadFailed) {
				return &JobFailedError{Message: ErrorUnableToUseMicrosoftOffice}
			}
			return err
		}
		c.reg.reportProgress(job.ID, 1, UserStateConversion)
		return nil
	}

	// Chain path: the intermediate must exist before the chained job can be created (the Go
	// port exports FIRST, then prepares the chain against the real pdf — the legacy prepared
	// earlier because its explicit path list made counting unnecessary; observable behavior is
	// identical, see BUILDLOG_B deviation 8).
	if !engine.preExported() {
		if err := engine.exportPDF(ctx, c.app, job.InputPath, inter); err != nil {
			if errors.Is(err, errOfficeLoadFailed) {
				return &JobFailedError{Message: ErrorUnableToUseMicrosoftOffice}
			}
			return err
		}
	} else {
		// The soffice engine exported the pdf during Prepare into a DIFFERENT temp path; move
		// it onto the slot-resolved intermediate.
		if err := relocateExportedPDF(engine, inter); err != nil {
			return err
		}
	}

	// Legacy check (Word/Excel/PowerPoint Convert bodies, docs/01 §4.4): the intermediate
	// PDF must exist after the export before the chained stage may start.
	if !fileExists(inter) {
		return &JobFailedError{Message: ErrorCantFindOutputFiles}
	}

	chainPreset := job.Preset.CloneForChain(domain.IntermediatePresetNamePDF, "pdf")
	chainJob, chainConv, err := c.reg.prepareInnerWithPaths(ctx, chainPreset, job.ID+"/pdf2image", inter, job.OutputPaths)
	if err != nil {
		removeIfExists(c.reg, inter) // deviation 4
		return err
	}
	c.mu.Lock()
	c.chainJob, c.chainConv, c.chainOwned = chainJob, chainConv, true
	c.mu.Unlock()

	c.reg.reportProgress(job.ID, 0, UserStateConversion)
	stopMirror := c.startMirrorLoop(ctx, job.ID, chainJob)
	defer stopMirror()

	// Chained-job state is shared with the mirror goroutine — all access under the converter
	// mutex (data race fix R1, same pattern as the gif chain).
	setChainedState(&c.mu, chainJob, domain.StateInProgress)
	if err := chainConv.Convert(ctx, chainJob); err != nil {
		failChained(&c.mu, chainJob, err.Error())
		removeIfExists(c.reg, inter) // deviation 4 (legacy leaked)
		if errors.Is(err, ErrJobCanceled) {
			return ErrJobCanceled
		}
		return innerFailure(chainJob, err)
	}
	setChainedState(&c.mu, chainJob, domain.StateDone)
	logf(c.reg.Logger(), "Delete intermediate file %s.", inter)
	_ = osRemove(inter)
	c.reg.reportProgress(job.ID, 1, UserStateDone)
	return nil
}

// relocateExportedPDF asks the engine where its pre-exported pdf lives and copies it to the
// slot-resolved intermediate path.
func relocateExportedPDF(engine officeEngine, dst string) error {
	type exported interface {
		exportedPDF() string
	}
	ex, ok := engine.(exported)
	if !ok {
		return nil
	}
	src := ex.exportedPDF()
	if src == "" || src == dst {
		return nil
	}
	if err := fileCopy(src, dst); err != nil {
		return err
	}
	_ = osRemove(src)
	return nil
}

// startMirrorLoop mirrors the chained job's progress + user state on a 40 ms tick
// (the §4.4/§4.3 UpdateProgress pattern).
func (c *officeConverter) startMirrorLoop(ctx context.Context, outerID string, chainJob *domain.Job) func() {
	done := make(chan struct{})
	var once sync.Once
	go func() {
		t := time.NewTicker(40 * time.Millisecond)
		defer t.Stop()
		for {
			select {
			case <-done:
				return
			case <-ctx.Done():
				return
			case <-t.C:
				if readChainedState(&c.mu, chainJob) != domain.StateInProgress {
					continue
				}
				if rec, ok := c.reg.Snapshot(chainJob.ID); ok {
					c.reg.reportProgress(outerID, rec.Progress, rec.UserState)
				}
			}
		}
	}()
	return func() { once.Do(func() { close(done) }) }
}

// Cancel is the legacy no-op: Office jobs report not-cancelable and cancel never forwards
// (docs/01 §5.5, engine enforces the same rule for CancelAllRequests).
func (c *officeConverter) Cancel(job *domain.Job) {}

// errOfficeLoadFailed is the internal sentinel for "the app object could not be created/opened
// a second time" (legacy TryLoadDocumentIfNecessary false path).
var errOfficeLoadFailed = errors.New("office document load failed")
