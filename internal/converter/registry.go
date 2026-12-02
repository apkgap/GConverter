package converter

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/apkgap/gconverter/internal/domain"
)

// ProgressRecord is the engine-visible progress snapshot a converter publishes while its
// Convert runs. The engine merges it into domain.Job fields under its own mutex (docs/00 §2.8
// "Convert … publishing progress into job.Progress" — observable semantics identical; the store
// exists so the 80 ms batcher, pool workers and converters never race on raw fields, see
// BUILDLOG_B.md deviation 6).
type ProgressRecord struct {
	Progress  float64 // normalized [0,1] before clamping (raw ratios allowed, engine clamps)
	UserState string
	Slot      int  // converter's current output slot (legacy CurrentOutputFilePathIndex)
	HasSlot   bool // false until a converter explicitly moves the slot cursor
}

// RegistryOptions wires the converter layer into the other contracts.
type RegistryOptions struct {
	// Template is the path-safety / template engine (Worker A). Required in production; unit
	// tests inject a fake. nil falls back to this package's spec-exact unique-path helper
	// (used ONLY for intermediate temp names, never for output slots — the engine owns those).
	Template domain.TemplateAPI
	// Logger may be nil (pure builders / tests).
	Logger domain.Logger
	// HwAccel returns the CURRENT global Settings.HardwareAccelerationMode (read per pass,
	// exactly like settingsService.Settings.HardwareAccelerationMode at
	// ConversionJob_FFMPEG.cs:263). nil → Off.
	HwAccel func() domain.HardwareAccelMode

	// FFmpegPath / GhostscriptPath are explicit overrides (used by AppInfo display and CI).
	// Empty → docs/00 §7.6 Resolve at construction.
	FFmpegPath      string
	GhostscriptPath string
}

// Registry selects converters per the docs/01 §1.7 decision tree, owns the middleware paths and
// the per-job progress store. It is the single instance Worker C builds and hands to the engine.
type Registry struct {
	opts RegistryOptions

	ffmpegPath   string
	ffmpegSource string
	gsPath       string
	gsSource     string

	mu       sync.Mutex
	progress map[string]*ProgressRecord
}

// NewRegistry resolves middleware once (docs/00 §7.6) and returns a ready registry. Resolution
// failures are NOT fatal here — the legacy checks ffmpeg existence at job Initialize time and
// fails the individual job with the exact resource string, which onConversionPathsAssigned
// reproduces.
func NewRegistry(opts RegistryOptions) *Registry {
	r := &Registry{opts: opts, progress: map[string]*ProgressRecord{}}
	if r.opts.HwAccel == nil {
		r.opts.HwAccel = func() domain.HardwareAccelMode { return domain.HwAccelOff }
	}

	if opts.FFmpegPath != "" {
		r.ffmpegPath, r.ffmpegSource = opts.FFmpegPath, SourceExeDir
	} else if p, src, err := Resolve(FFmpegExe); err == nil {
		r.ffmpegPath, r.ffmpegSource = p, src
	}

	if opts.GhostscriptPath != "" {
		r.gsPath, r.gsSource = opts.GhostscriptPath, SourceExeDir
	} else if p, src, err := Resolve(GhostscriptExe); err == nil {
		r.gsPath, r.gsSource = p, src
	}
	return r
}

// FFMPEGInfo reports the resolved ffmpeg path + middleware source for AppInfoDTO.
func (r *Registry) FFMPEGInfo() (path, source string) { return r.ffmpegPath, r.ffmpegSource }

// GhostscriptInfo reports the resolved gswin64c.exe path + middleware source for AppInfoDTO.
func (r *Registry) GhostscriptInfo() (path, source string) { return r.gsPath, r.gsSource }

// Logger returns the wired diagnostics logger (possibly nil).
func (r *Registry) Logger() domain.Logger { return r.opts.Logger }

// HwAccel returns the current global hardware acceleration mode.
func (r *Registry) HwAccel() domain.HardwareAccelMode { return r.opts.HwAccel() }

// ---- progress store ----

// Snapshot returns the latest progress record for a job id.
func (r *Registry) Snapshot(jobID string) (ProgressRecord, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	rec, ok := r.progress[jobID]
	if !ok {
		return ProgressRecord{}, false
	}
	cp := *rec
	return cp, true
}

// ClearProgress drops a finished job's store entry (engine calls it at terminal transition).
func (r *Registry) ClearProgress(jobID string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.progress, jobID)
}

func (r *Registry) report(jobID string, fn func(*ProgressRecord)) {
	r.mu.Lock()
	defer r.mu.Unlock()
	rec, ok := r.progress[jobID]
	if !ok {
		rec = &ProgressRecord{}
		r.progress[jobID] = rec
	}
	fn(rec)
}

func (r *Registry) setUserState(jobID, state string) {
	r.report(jobID, func(rec *ProgressRecord) { rec.UserState = state })
}

func (r *Registry) setProgress(jobID string, p float64) {
	r.report(jobID, func(rec *ProgressRecord) { rec.Progress = p })
}

func (r *Registry) setSlot(jobID string, slot int) {
	r.report(jobID, func(rec *ProgressRecord) { rec.Slot = slot; rec.HasSlot = true })
}

// reportProgress sets progress + user state together (the common converter call).
func (r *Registry) reportProgress(jobID string, p float64, userState string) {
	r.report(jobID, func(rec *ProgressRecord) {
		rec.Progress = p
		if userState != "" {
			rec.UserState = userState
		}
	})
}

// ---- decision tree (docs/01 §1.7, SOURCE ORDER — extension beats output type) ----

// ConverterFor mirrors ConversionJobFactory.Create. Quirk Q1 (files without extension crashed the
// C# Substring) is consciously FIXED (docs/01 §1.7 quirk list): an empty extension simply falls
// through the rules to the ffmpeg backend, which then fails naturally.
//
// OutputNone is NOT rejected here: rules 1–4 still select Office jobs for it, and the ffmpeg
// backend fails during OnOutputPathsAssigned with the legacy
// "Converter not implemented for output file type None." text (docs/01 §1.7 consequence 4).
func (r *Registry) ConverterFor(preset *domain.Preset, inputFilePath string) (domain.Converter, error) {
	if preset == nil {
		return nil, domain.ErrNilPreset
	}
	if preset.CompressesPDF() {
		if !isPDFInput(inputFilePath) {
			return nil, &JobFailedError{Message: "PDF compression requires a PDF input file."}
		}
		return newImageConverter(r, domain.OutputPdf), nil
	}
	ext := strings.ToLower(filepath.Ext(inputFilePath))
	ext = strings.TrimPrefix(ext, ".")

	switch ext {
	case "cda":
		return newCDAAudioConverter(r), nil
	case "docx", "odt", "doc":
		return newOfficeConverter(r, domain.OfficeWord), nil
	case "xlsx", "ods", "xls":
		return newOfficeConverter(r, domain.OfficeExcel), nil
	case "pptx", "odp", "ppt":
		return newOfficeConverter(r, domain.OfficePowerPoint), nil
	}

	switch preset.OutputType {
	case domain.OutputIco:
		return newIcoConverter(r), nil
	case domain.OutputGif:
		return newGifConverter(r), nil
	case domain.OutputPdf, domain.OutputAvif, domain.OutputJpg, domain.OutputPng, domain.OutputWebp:
		return newImageConverter(r, preset.OutputType), nil
	}
	return newFFmpegConverter(r), nil
}

// innerConverterFor is the factory re-entry used by chained jobs (Gif→PNG, Ico→PNG,
// Office→Pdf-to-image, CDA→user-preset-on-wav): identical tree, explicit output type
// substitution where a chain forces one (docs/01 §4.2–§4.5).
func (r *Registry) innerConverterFor(preset *domain.Preset, inputFilePath string) (domain.Converter, error) {
	return r.ConverterFor(preset, inputFilePath)
}

// ---- shared path helpers ----

// tempDir is Path.GetTempPath() — os.TempDir() honors TMP on Windows exactly like .NET.
func tempDir() string { return os.TempDir() }

// joinTemp mirrors `Path.GetTempPath() + Path.GetFileName(x)` (temp dir already ends with a
// separator on Windows; filepath.Join normalizes equivalently on every OS).
func joinTemp(fileName string) string { return filepath.Join(tempDir(), fileName) }

// uniquePath is PathHelpers.GenerateUniquePath (docs/01 §5.3): while the path exists OR equals a
// blacklisted entry, try "{base} ({index}){ext}" starting at 2. Prefer the injected TemplateAPI
// (Worker A's implementation is normative); fall back to the spec-exact local loop for
// intermediate temp files in unit tests that only fake the template engine partially.
func (r *Registry) uniquePath(path string, blacklist ...string) string {
	if r.opts.Template != nil {
		p, err := r.opts.Template.UniquePath(path, blacklist...)
		if err == nil {
			return p
		}
	}
	return generateUniquePath(path, blacklist...)
}

// generateUniquePath is the local spec-exact implementation of docs/01 §5.3, used for
// converter-internal intermediate files.
func generateUniquePath(path string, blacklist ...string) string {
	occupied := func(candidate string) bool {
		for _, b := range blacklist {
			if b == candidate {
				return true
			}
		}
		_, err := os.Stat(candidate)
		return err == nil
	}
	if !occupied(path) {
		return path
	}
	dir := filepath.Dir(path)
	base := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	ext := filepath.Ext(path)
	for index := 2; ; index++ {
		candidate := filepath.Join(dir, fmt.Sprintf("%s (%d)%s", base, index, ext))
		if !occupied(candidate) {
			return candidate
		}
	}
}

// PathsAssignedAware is the optional converter hook the engine invokes as the legacy step 8 of
// PrepareConversion (docs/01 §5.2: Initialize() runs AFTER the output slots exist, because
// argument templates embed concrete paths). Errors returned here surface exactly like the
// legacy Initialize throw: job Failed with ErrorDuringJobInitialization + the text logged.
type PathsAssignedAware interface {
	OnOutputPathsAssigned(ctx context.Context, job *domain.Job) error
}

// prepareInner runs the legacy "chained job creation" sequence:
// factory → PrepareConversion(explicit paths) → Ready. The chained preset is ALWAYS a fresh
// object built by the caller (domain.NewPreset / domain.CloneForChain + overrides) so a user
// preset's dictionary is never mutated — the legacy constructs new ConversionPreset instances
// for every chain (docs/01 §4.2/§4.3/§4.4/§4.5). The inner job lives only inside the outer
// converter; its progress is mirrored by the caller the way ConversionJob_Gif.UpdateProgress did.
func (r *Registry) prepareInner(ctx context.Context, preset *domain.Preset, innerID, inputPath string, outputPaths []string) (*domain.Job, domain.Converter, error) {
	return r.prepareInnerWith(ctx, preset, nil, innerID, inputPath, outputPaths)
}

// prepareInnerWith is the legacy DIRECT-instantiation branch: ConversionJob_Gif and
// ConversionJob_Ico construct `new ConversionJob_FFMPEG(...)` / the image stage explicitly
// instead of re-entering the factory (ConversionJob_Gif.cs:62, ConversionJob_Ico.cs:44+48).
// A nil conv falls back to the factory lookup.
func (r *Registry) prepareInnerWith(ctx context.Context, preset *domain.Preset, conv domain.Converter, innerID, inputPath string, outputPaths []string) (*domain.Job, domain.Converter, error) {
	var err error
	if conv == nil {
		conv, err = r.innerConverterFor(preset, inputPath)
		if err != nil {
			return nil, nil, err
		}
	}
	inner := &domain.Job{
		ID:               innerID,
		BatchID:          "",
		Preset:           preset,
		InitialInputPath: inputPath,
		InputPath:        inputPath,
		OutputPaths:      append([]string(nil), outputPaths...),
		State:            domain.StateUnknown,
		UserState:        UserStatePrepareConversion,
	}
	if _, err := conv.Prepare(ctx, inner); err != nil {
		return inner, conv, err
	}
	if pa, ok := conv.(PathsAssignedAware); ok {
		if err := pa.OnOutputPathsAssigned(ctx, inner); err != nil {
			return inner, conv, err
		}
	}
	inner.State = domain.StateReady
	inner.SlotsAssigned = true
	return inner, conv, nil
}

// prepareInnerWithPaths is the Office-chain variant (§4.4): the OUTER job's fully generated
// path list is handed to the chained job, which therefore performs NO counting and NO
// uniquification of its own — exactly like pdf2ImageConversionJob.PrepareConversion(this.
// OutputFilePaths). The chained converter's slot-time behavior (multi-page raster loops) is
// driven by len(job.OutputPaths).
func (r *Registry) prepareInnerWithPaths(ctx context.Context, preset *domain.Preset, innerID, inputPath string, outputPaths []string) (*domain.Job, domain.Converter, error) {
	conv, err := r.innerConverterFor(preset, inputPath)
	if err != nil {
		return nil, nil, err
	}
	inner := &domain.Job{
		ID:               innerID,
		Preset:           preset,
		InitialInputPath: inputPath,
		InputPath:        inputPath,
		OutputPaths:      append([]string(nil), outputPaths...),
		State:            domain.StateUnknown,
		UserState:        UserStatePrepareConversion,
	}
	if pa, ok := conv.(PathsAssignedAware); ok {
		if err := pa.OnOutputPathsAssigned(ctx, inner); err != nil {
			return inner, conv, err
		}
	}
	inner.State = domain.StateReady
	inner.SlotsAssigned = true
	return inner, conv, nil
}
