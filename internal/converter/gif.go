package converter

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/apkgap/gconverter/internal/domain"
)

// gifConverter ports ConversionJob_Gif (docs/01 §4.3) — backend name "gif".
//
// Branch condition (legacy line 42): the input extension's CATEGORY is Image and it is not
// "png" → an intermediate pure-Go PNG is produced first through the chained preset
// "To compatible image" (no size overrides), then the ffmpeg two-pass palettegen/paletteuse
// pipeline consumes it. Video / gif / png / Misc inputs feed the original path straight to
// ffmpeg, exactly like the legacy else-branch.
type gifConverter struct {
	reg *Registry

	mu            sync.Mutex
	intermediate  string // "" when no PNG stage applies
	pngJob        *domain.Job
	pngConv       domain.Converter
	gifJob        *domain.Job
	gifConv       domain.Converter
	inputToFFmpeg string
}

func newGifConverter(reg *Registry) *gifConverter {
	return &gifConverter{reg: reg}
}

// Name is the stable backend id ("gif", docs/00 §4).
func (c *gifConverter) Name() string { return "gif" }

// gifNeedsPNGStage mirrors `Helpers.GetExtensionCategory(extension) == Image && extension !=
// "png"` with the factory's lowercase-then-strip normalization.
func gifNeedsPNGStage(inputPath string) bool {
	ext := fileExtOf(inputPath) // lowercased, dot stripped
	return domain.CategoryOf(ext) == domain.CategoryImage && ext != "png"
}

// Prepare reports one output slot (a gif is a single file) and pre-checks the backend tools.
func (c *gifConverter) Prepare(ctx context.Context, job *domain.Job) (int, error) {
	if job.Preset == nil {
		return 0, domain.ErrNilPreset
	}
	if _, err := c.reg.ensureFFmpeg(); err != nil {
		return 0, err
	}
	return 1, nil
}

// OnOutputPathsAssigned is the legacy Initialize (lines 27-64) executed once the outer output
// slot exists: intermediate path + chained job creation on both stages.
func (c *gifConverter) OnOutputPathsAssigned(ctx context.Context, job *domain.Job) error {
	input := job.InputPath
	intermediate := ""
	if gifNeedsPNGStage(input) {
		intermediate = c.reg.uniquePath(joinTemp(trimPathToName(job.OutputPath()) + ".png"))
	}

	// ffmpeg stage. Legacy builds the chained preset for the PNG stage with
	// new ConversionPreset("To compatible image", Png, ConversionPreset.InputTypes.ToArray()).
	if intermediate != "" {
		preset := domain.NewPreset(domain.IntermediatePresetNameImage, domain.OutputPng, job.Preset.InputTypes...)
		preset.OutputFileNameTemplate = job.Preset.OutputFileNameTemplate
		inner, conv, err := c.reg.prepareInner(ctx, preset, job.ID+"/png", input, []string{intermediate})
		if err != nil {
			return err
		}
		c.mu.Lock()
		c.intermediate = intermediate
		c.pngJob, c.pngConv = inner, conv
		c.mu.Unlock()
		input = intermediate
	}

	gifJob, gifConv, err := c.reg.prepareInnerWith(ctx, gifStagePreset(job.Preset),
		newFFmpegConverter(c.reg), job.ID+"/ffmpeg", input, []string{job.OutputPath()})
	if err != nil {
		return err
	}
	c.mu.Lock()
	c.gifJob, c.gifConv = gifJob, gifConv
	c.inputToFFmpeg = input
	c.mu.Unlock()
	return nil
}

// gifStagePreset clones the user preset for the inner ffmpeg stage. The legacy passes
// this.ConversionPreset directly (the chain shares the user's settings dictionary); cloning
// keeps the same values while guaranteeing the inner job's overrides never mutate the catalog.
func gifStagePreset(user *domain.Preset) *domain.Preset {
	return &domain.Preset{
		FullName:                  user.FullName,
		OutputType:                user.OutputType,
		IsDefaultSettings:         user.IsDefaultSettings,
		InputTypes:                append([]string(nil), user.InputTypes...),
		InputPostConversionAction: user.InputPostConversionAction,
		Settings:                  domain.DefaultSettings(user.OutputType),
		OutputFileNameTemplate:    user.OutputFileNameTemplate,
		ParentFoldersNames:        append([]string(nil), user.ParentFoldersNames...),
		ShortName:                 user.ShortName,
	}
}

// Convert runs the stages with the legacy UpdateProgress mirroring (docs/01 §4.3: 40 ms loop;
// ported as a goroutine ticker instead of the CDA hot-spin, per the §4.5 improvement note).
func (c *gifConverter) Convert(ctx context.Context, job *domain.Job) error {
	c.mu.Lock()
	intermediate := c.intermediate
	pngJob, pngConv := c.pngJob, c.pngConv
	gifJob, gifConv := c.gifJob, c.gifConv
	c.mu.Unlock()

	stopMirror := c.startMirrorLoop(ctx, job.ID, pngJob, gifJob)
	defer stopMirror()

	if pngConv != nil {
		c.reg.reportProgress(job.ID, 0, UserStateReadInputImage)
		logf(c.reg.Logger(), "Convert image to PNG (intermediate format).")
		setChainedState(&c.mu, pngJob, domain.StateInProgress)
		err := pngConv.Convert(ctx, pngJob)
		setChainedState(&c.mu, pngJob, domain.StateDone)
		if err != nil {
			failChained(&c.mu, pngJob, err.Error())
			// Deviation 4: intermediate is cleaned even on failure (legacy leaked it).
			removeIfExists(c.reg, intermediate)
			if errors.Is(err, ErrJobCanceled) {
				return ErrJobCanceled
			}
			return innerFailure(pngJob, err)
		}
	}

	logf(c.reg.Logger(), "Convert png intermediate image to gif.")
	setChainedState(&c.mu, gifJob, domain.StateInProgress)
	err := gifConv.Convert(ctx, gifJob)
	if err != nil {
		failChained(&c.mu, gifJob, err.Error())
		// ffmpeg's own pass cleanup already handled the palette; the intermediate PNG goes here
		// (deviation 4).
		removeIfExists(c.reg, intermediate)
		if errors.Is(err, ErrJobCanceled) {
			return ErrJobCanceled
		}
		return innerFailure(gifJob, err)
	}
	setChainedState(&c.mu, gifJob, domain.StateDone)
	removeIfExists(c.reg, intermediate)
	c.reg.reportProgress(job.ID, 1, UserStateConversion)
	return nil
}

// startMirrorLoop replicates UpdateProgress (ConversionJob_Gif.cs:110-128): while the ffmpeg
// stage has not terminated, mirror the png stage's progress while it runs, then the gif stage's
// progress AND user state while it runs, on a 40 ms tick.
func (c *gifConverter) startMirrorLoop(ctx context.Context, outerID string, pngJob, gifJob *domain.Job) func() {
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
				// Chained-job state is shared with Convert — read it through the mutex (R1).
				if pngJob != nil && readChainedState(&c.mu, pngJob) == domain.StateInProgress {
					if rec, ok := c.reg.Snapshot(pngJob.ID); ok {
						c.reg.reportProgress(outerID, rec.Progress, UserStateReadInputImage)
					}
				}
				if gifJob != nil && readChainedState(&c.mu, gifJob) == domain.StateInProgress {
					if rec, ok := c.reg.Snapshot(gifJob.ID); ok {
						c.reg.reportProgress(outerID, rec.Progress, rec.UserState)
					}
				}
			}
		}
	}()
	return func() { once.Do(func() { close(done) }) }
}

// ---- chained-job state access (data race fix R1) ----
//
// A chained job (gif's png/ffmpeg stages, office's pdf2image stage, cda's wav stage) is a plain
// *domain.Job shared between the Convert goroutine that drives the stage and the 40 ms mirror
// goroutine started by startMirrorLoop — the -race sweep flagged exactly that pair
// (gif.go:141 write ↔ gif.go:181 read). Every read/write of a chained job's MUTABLE state
// therefore goes through the owning converter's mutex. IDs, paths and presets are immutable
// once prepared and need no synchronization; ErrorMessage is written under the same lock so the
// failure snapshot stays consistent with State.

func setChainedState(mu *sync.Mutex, inner *domain.Job, state domain.ConversionState) {
	mu.Lock()
	inner.State = state
	mu.Unlock()
}

func failChained(mu *sync.Mutex, inner *domain.Job, message string) {
	mu.Lock()
	inner.State = domain.StateFailed
	inner.ErrorMessage = message
	mu.Unlock()
}

func readChainedState(mu *sync.Mutex, inner *domain.Job) domain.ConversionState {
	mu.Lock()
	defer mu.Unlock()
	return inner.State
}

// innerFailure extracts the user-facing message the legacy copies via
// ConversionFailed(innerJob.ErrorMessage).
func innerFailure(inner *domain.Job, err error) error {
	if inner.ErrorMessage != "" {
		return errors.New(inner.ErrorMessage)
	}
	return err
}

// removeIfExists deletes an intermediate with the legacy log line, tolerating absence.
func removeIfExists(reg *Registry, path string) {
	if path == "" || !fileExists(path) {
		return
	}
	logf(reg.Logger(), "Delete intermediate file %s.", path)
	_ = osRemove(path)
}

// Cancel forwards to both inner jobs (ConversionJob_Gif.cs:19-25) with their OWN job objects,
// since the inner converters key their stores on the inner ids.
func (c *gifConverter) Cancel(job *domain.Job) {
	c.mu.Lock()
	pngJob, pngConv := c.pngJob, c.pngConv
	gifJob, gifConv := c.gifJob, c.gifConv
	c.mu.Unlock()
	if pngConv != nil && pngJob != nil {
		pngConv.Cancel(pngJob)
	}
	if gifConv != nil && gifJob != nil {
		gifConv.Cancel(gifJob)
	}
}

// icoConverter ports ConversionJob_Ico (docs/01 §4.2) — backend name "ico".
//
// The chain is identical to legacy: intermediate unique temp PNG named after the OUTPUT file
// (".ico.png"), chained preset "To compatible image" (Png) with the two overrides
// ImageClampSizePowerOf2=True / ImageMaximumSize=256 (domain.IcoChainedOverrides), produced by
// the pure-Go image pipeline. The final container differs BY DESIGN (docs/00 §7.2/§7.4
// locked): a hand-rolled single-entry PNG payload replaces the legacy ffmpeg `ico` muxer's
// BI_RGB DIB; geometry, the 256 ceiling and the decode-validity bar are identical, and byte
// parity with the muxer was explicitly declared out of scope (docs/01 §4.2 tail).
type icoConverter struct {
	reg *Registry

	mu           sync.Mutex
	intermediate string
	pngJob       *domain.Job
	pngConv      domain.Converter
}

func newIcoConverter(reg *Registry) *icoConverter {
	return &icoConverter{reg: reg}
}

// Name is the stable backend id ("ico", docs/00 §4).
func (c *icoConverter) Name() string { return "ico" }

// Prepare reports one output slot and pre-checks tools the chain needs.
func (c *icoConverter) Prepare(ctx context.Context, job *domain.Job) (int, error) {
	if job.Preset == nil {
		return 0, domain.ErrNilPreset
	}
	return 1, nil
}

// OnOutputPathsAssigned performs the legacy Initialize steps 1-3 (intermediate path + chained
// PNG job; the ffmpeg step 4 is replaced by the hand-rolled container stage above).
func (c *icoConverter) OnOutputPathsAssigned(ctx context.Context, job *domain.Job) error {
	intermediate := c.reg.uniquePath(joinTemp(trimPathToName(job.OutputPath()) + ".png"))

	preset := domain.NewPreset(domain.IntermediatePresetNameImage, domain.OutputPng, job.Preset.InputTypes...)
	preset.OutputFileNameTemplate = job.Preset.OutputFileNameTemplate
	// The two seeded PNG keys ARE relevant, so these land (docs/01 §2.4 tail note).
	for k, v := range domain.IcoChainedOverrides() {
		_ = preset.SetSetting(k, v)
	}

	inner, conv, err := c.reg.prepareInner(ctx, preset, job.ID+"/png", job.InputPath, []string{intermediate})
	if err != nil {
		return err
	}
	c.mu.Lock()
	c.intermediate = intermediate
	c.pngJob, c.pngConv = inner, conv
	c.mu.Unlock()
	return nil
}

// Convert: run the PNG stage, then wrap its frame into the hand-rolled ICO container.
func (c *icoConverter) Convert(ctx context.Context, job *domain.Job) error {
	c.mu.Lock()
	intermediate := c.intermediate
	pngJob, pngConv := c.pngJob, c.pngConv
	c.mu.Unlock()

	if pngConv == nil || pngJob == nil {
		return errors.New(ErrorDuringJobInitialization)
	}

	c.reg.reportProgress(job.ID, 0, UserStateReadInputImage)
	logf(c.reg.Logger(), "Convert image to PNG (intermediate format).")
	pngJob.State = domain.StateInProgress
	if err := pngConv.Convert(ctx, pngJob); err != nil {
		pngJob.State = domain.StateFailed
		pngJob.ErrorMessage = err.Error()
		removeIfExists(c.reg, intermediate) // deviation 4
		if errors.Is(err, ErrJobCanceled) {
			return ErrJobCanceled
		}
		return innerFailure(pngJob, err)
	}
	pngJob.State = domain.StateDone
	c.reg.setProgress(job.ID, 0.5)

	// Container stage. The legacy ran the ffmpeg ico muxer with the empty-encoderArgs template
	// here; the Go port writes the locked PNG-entry container directly from the clamped frame.
	pngBytes, err := readFile(intermediate)
	if err != nil {
		removeIfExists(c.reg, intermediate)
		return errors.New(ErrorCantFindOutputFiles)
	}
	frame, err := decodePNGFile(intermediate)
	if err != nil {
		removeIfExists(c.reg, intermediate)
		return err
	}
	ico := IcoEncode(toRGBA(frame), pngBytes)
	if err := writeFileAtomic(job.OutputPath(), ico); err != nil {
		removeIfExists(c.reg, intermediate)
		return err
	}
	logf(c.reg.Logger(), "Delete intermediate file %s.", intermediate)
	_ = osRemove(intermediate)
	c.reg.reportProgress(job.ID, 1, UserStateConversion)
	return nil
}

// Cancel forwards to the inner PNG job (ConversionJob_Ico.cs:18-24).
func (c *icoConverter) Cancel(job *domain.Job) {
	c.mu.Lock()
	conv, inner := c.pngConv, c.pngJob
	c.mu.Unlock()
	if conv != nil && inner != nil {
		conv.Cancel(inner)
	}
}
