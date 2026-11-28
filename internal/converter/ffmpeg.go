package converter

import (
	"context"
	"errors"
	"sync"

	"github.com/apkgap/gconverter/internal/domain"
)

// JobFailedError marks the legacy `ConversionFailed(<resource string>)`-inside-Initialize paths:
// the job fails DIRECTLY with this message (missing ffmpeg, unsupported input format in this
// build), it is NOT wrapped into "Error during conversion job initialization." The engine honors
// the distinction (docs/01 §5.2 step 8 note: "jobs that inside Initialize call ConversionFailed
// leave state Failed" with their own message).
type JobFailedError struct {
	Message string
}

func (e *JobFailedError) Error() string { return e.Message }

// ffmpegConverter is the domain.Converter port of ConversionJob_FFMPEG — backend name "ffmpeg".
// Every legacy behavior lives here: the FFMpegPass model, the verbatim stderr parsing, the
// cancel-kills-process contract and the post-run intermediate deletion.
type ffmpegConverter struct {
	reg *Registry

	mu          sync.Mutex
	passes      []FFMpegPass
	cancelChild context.CancelFunc // set while Convert runs; nil otherwise
}

func newFFmpegConverter(reg *Registry) *ffmpegConverter {
	return &ffmpegConverter{reg: reg}
}

// Name is the stable backend id surfaced in JobDTO.Backend (docs/00 §4).
func (c *ffmpegConverter) Name() string { return "ffmpeg" }

// Prepare performs the cheap part of legacy Initialize (null-preset guard + ffmpeg existence,
// ConversionJob_FFMPEG.cs:63-76) and reports one output slot (audio/video = single file).
func (c *ffmpegConverter) Prepare(ctx context.Context, job *domain.Job) (int, error) {
	if job.Preset == nil {
		return 0, domain.ErrNilPreset // "The conversion preset must be valid." throws in Initialize
	}
	if _, err := c.reg.ensureFFmpeg(); err != nil {
		return 0, err
	}
	return 1, nil
}

// OnOutputPathsAssigned is legacy step 8 of PrepareConversion with the slots now known: build
// the pass list (FillFFMpegArgumentsList) so the templates embed real paths. Errors follow the
// mapping documented on JobFailedError.
func (c *ffmpegConverter) OnOutputPathsAssigned(ctx context.Context, job *domain.Job) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	passes, err := c.buildPasses(job)
	if err != nil {
		return err
	}
	c.passes = passes
	return nil
}

// buildPasses constructs the pass list for the job's CURRENT paths. Gif output through the raw
// ffmpeg backend needs the palette temp file named exactly like legacy
// (Path.GetTempPath() + Path.GetFileName(input) + " - palette.png", unique-ified, §3.6 Gif row).
func (c *ffmpegConverter) buildPasses(job *domain.Job) ([]FFMpegPass, error) {
	in := FFMpegArgsInput{
		Preset:         job.Preset,
		InputFilePath:  job.InputPath,
		OutputFilePath: job.OutputPath(),
		HwAccel:        c.reg.HwAccel(),
		Logger:         c.reg.Logger(),
	}
	if job.Preset.OutputType == domain.OutputGif {
		in.PaletteFilePath = c.palettePath(job)
	}
	return BuildFFMpegPasses(in)
}

// palettePath reproduces ConversionJob_FFMPEG.cs:168-170 verbatim: temp dir + the INPUT file
// name WITH its extension + the suffix " - palette.png", uniquified.
func (c *ffmpegConverter) palettePath(job *domain.Job) string {
	fileName := trimPathToName(job.InputPath)
	return c.reg.uniquePath(joinTemp(fileName + " - palette.png"))
}

// Convert runs the multi-pass execution loop (ConversionJob_FFMPEG.cs:428-492).
func (c *ffmpegConverter) Convert(ctx context.Context, job *domain.Job) error {
	c.mu.Lock()
	passes := c.passes
	if len(passes) == 0 {
		// Standalone use (unit harnesses, chained callers that skipped the hook): build now
		// that the paths exist.
		p, err := c.buildPasses(job)
		if err != nil {
			c.mu.Unlock()
			return err
		}
		passes = p
		c.passes = p
	}
	runCtx, cancel := context.WithCancel(ctx)
	c.cancelChild = cancel
	c.mu.Unlock()
	defer cancel()
	defer func() {
		c.mu.Lock()
		c.cancelChild = nil
		c.mu.Unlock()
	}()

	ffmpegPath, err := c.reg.ensureFFmpeg()
	if err != nil {
		return err
	}

	parser := &ffmpegOutputParser{inputPath: job.InputPath, outputPath: job.OutputPath()}

	// cleanupIntermediate mirrors the legacy tail (478-491): every pass with a FileToDelete gets
	// its file removed with the exact log line. Deviation 4 (BUILDLOG_B): the loop is deferred so
	// failure and cancel paths clean the palette too — legacy leaked it there.
	defer cleanupIntermediate(c.reg, passes)

	for _, pass := range passes {
		c.reg.setUserState(job.ID, pass.Name)
		logf(c.reg.Logger(), "Execute command: %s %s.", ffmpegPath, pass.Arguments)

		argv, argvErr := Argv(pass.Arguments)
		if argvErr != nil {
			// Malformed custom command quoting: Windows still parsed the legacy string into a
			// process launch; keep going with the tokenized (best-effort) argv.
			logf(c.reg.Logger(), "unbalanced quote while tokenizing ffmpeg arguments: %v", argvErr)
		}
		// exec.Command-style vector: Argv returns only the arguments (no exe), legacy startInfo
		// likewise passed FileName + Arguments separately.

		runErr := RunHidden(runCtx, ffmpegPath, argv, func(stream, line string) {
			if stream == "stderr" {
				parser.parseStderrLine(line)
				logf(c.reg.Logger(), "ffmpeg output: %s", line)
			} else {
				parser.parseStdoutLine(line)
			}
			c.reg.setProgress(job.ID, parser.currentProgress())
		})

		if errors.Is(runErr, ErrProcessKilled) || runCtx.Err() != nil {
			// Cancel path: legacy kills the child inside the stderr loop (453-456); the job was
			// already marked Failed("Canceled.") by the engine at cancel time.
			return ErrJobCanceled
		}
		if runErr != nil {
			var es *ExitStatus
			if !errors.As(runErr, &es) {
				// The child could not be launched at all: legacy ErrorFailedToLaunchFFMPEG +
				// rethrow (469-473).
				logf(c.reg.Logger(), "ffmpeg launch failure: %v", runErr)
				return errors.New(ErrorFailedToLaunchFFMPEG)
			}
			// Non-zero exit with no sniffed error: legacy ignores the exit code entirely
			// (docs/01 §3.3) — continue with the next pass.
		}
		// Progress after the pass completes.
		c.reg.setProgress(job.ID, parser.currentProgress())
	}

	if failed, rawLine := parser.failure(); failed {
		// ConversionFailed(rawLine): the RAW stderr line is the user-facing message (§3.4 item 3).
		return errors.New(rawLine)
	}
	return nil
}

// Cancel forwards the legacy CancelIsRequested → process kill: the running child is terminated
// immediately (docs/01 §5.5).
func (c *ffmpegConverter) Cancel(job *domain.Job) {
	c.mu.Lock()
	cancel := c.cancelChild
	c.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// cleanupIntermediate deletes pass intermediates with the legacy log line.
func cleanupIntermediate(reg *Registry, passes []FFMpegPass) {
	for _, pass := range passes {
		if pass.FileToDelete == "" {
			continue
		}
		logf(reg.Logger(), "Delete intermediate file %s.", pass.FileToDelete)
		if fileExists(pass.FileToDelete) {
			_ = osRemove(pass.FileToDelete)
		}
	}
}

// ensureFFmpeg resolves the executable, reproducing the legacy missing-binary failure text and
// log line (docs/00 §7.6 tail). Returns the path on success.
func (r *Registry) ensureFFmpeg() (string, error) {
	if r.ffmpegPath != "" && fileExists(r.ffmpegPath) {
		return r.ffmpegPath, nil
	}
	// Late re-resolve: the file may have appeared after construction (repair install).
	if p, src, err := Resolve(FFmpegExe); err == nil {
		r.ffmpegPath, r.ffmpegSource = p, src
		return p, nil
	}
	reported := r.ffmpegPath
	if reported == "" {
		reported = FFmpegExe
	}
	logf(r.Logger(), "Can't find ffmpeg executable (%s). Try to reinstall the application.", reported)
	return "", &JobFailedError{Message: ErrorCantFindFFMPEG}
}

// ensureGhostscript resolves gswin64c.exe with the same shape of message (docs/00 §7.6).
func (r *Registry) ensureGhostscript() (string, error) {
	if r.gsPath != "" && fileExists(r.gsPath) {
		return r.gsPath, nil
	}
	if p, src, err := Resolve(GhostscriptExe); err == nil {
		r.gsPath, r.gsSource = p, src
		return p, nil
	}
	reported := r.gsPath
	if reported == "" {
		reported = GhostscriptExe
	}
	logf(r.Logger(), "Can't find ghostscript executable (%s). Try to reinstall the application.", reported)
	return "", &JobFailedError{Message: ErrorCantFindGhostscript}
}

// DecodeStill converts an input media file to a still PNG through ffmpeg (docs/00 §7.5
// converter.ffmpegDecodeStill wire-up for image inputs the Go decoders cannot read).
func DecodeStill(ctx context.Context, reg *Registry, inputPath, outPNG string) error {
	ffmpegPath, err := reg.ensureFFmpeg()
	if err != nil {
		return err
	}
	args := []string{"-hide_banner", "-loglevel", "error", "-y", "-i", inputPath, outPNG}
	runErr := RunHidden(ctx, ffmpegPath, args, nil)
	if !fileExists(outPNG) {
		ext := fileExtOf(inputPath)
		if runErr != nil {
			var es *ExitStatus
			if !errors.As(runErr, &es) {
				logf(reg.Logger(), "ffmpeg decode-still launch failure for %s: %v", inputPath, runErr)
				return errors.New(ErrorFailedToLaunchFFMPEG)
			}
		}
		// The bundled build cannot decode this format (docs/00 §7.5 declared gap).
		return UnsupportedInputFormatError(ext)
	}
	if runErr != nil {
		// Output exists despite a nonzero exit: legacy parity — no exit-code inspection when the
		// product is there (docs/01 §3.3).
		logf(reg.Logger(), "ffmpeg decode-still exited abnormally for %s but produced the PNG", inputPath)
	}
	return nil
}
