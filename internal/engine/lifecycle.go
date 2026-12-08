package engine

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/apkgap/gconverter/internal/converter"
	"github.com/apkgap/gconverter/internal/domain"
)

// prepareJob reproduces PrepareConversion (docs/01 §5.2) step-for-step and lands the job in
// Ready (promoted only from Unknown, step 9) or Failed (every failure path keeps its own legacy
// message). The converter's Prepare == GetOutputFilesCount + cheap guards; OnOutputPathsAssigned
// == legacy Initialize (runs AFTER slots exist, exactly like C#).
//
// Concurrency (data race fix R3): the registered *domain.Job is shared with the batcher, the
// pump and every Jobs()/Summary() snapshot reader — all synchronized on e.mu — while prepare
// performs slow I/O (ghostscript/COM/renames) that must NOT hold the lock. The whole sequence
// therefore runs against a thread-local staging copy and the result is published into the
// registered job at one point while holding e.mu.
func (e *Engine) prepareJob(ctx context.Context, job *domain.Job, runTime time.Time) {
	// Snapshot the registered fields under the lock: a concurrent CancelAllRequests may be
	// writing this very job (CancelRequested/State) right now.
	e.mu.Lock()
	staged := *job
	e.mu.Unlock()

	e.prepareStaged(ctx, &staged, runTime)

	e.mu.Lock()
	if job.CancelRequested && !staged.CancelRequested {
		// A cancel landed on the registered job while prepare ran (CancelAllRequests also marks
		// Unknown jobs): keep its terminal result instead of overwriting it with the staged copy.
		staged.CancelRequested = true
		if !staged.State.Terminal() {
			staged.State = domain.StateFailed
			staged.UserState = converter.UserStateFailed
			staged.ErrorMessage = converter.ErrorCanceled
		}
	}
	*job = staged
	e.mu.Unlock()
}

// prepareStaged is the legacy PrepareConversion body, reproducing it step-for-step; it lands the
// STAGING job in Ready (promoted only from Unknown, step 9) or Failed (every failure path keeps
// its own legacy message). The registered job is untouched until prepareJob publishes.
func (e *Engine) prepareStaged(ctx context.Context, job *domain.Job, runTime time.Time) {
	if job.Preset == nil {
		markFailedStaged(job, domain.ErrNilPreset.Error()) // "The conversion preset must be valid." throws
		return
	}

	// Step 2: InputPath resets to the initial path (re-entrant safe, ConversionJob.cs:221).
	job.InputPath = job.InitialInputPath

	// Step 3: compatibility gate (extension is NOT lowercased here — Q2, docs/01 §1.7).
	ext := trimExtNoLower(job.InitialInputPath)
	category := domain.CategoryOf(ext)
	if !domain.IsCategoryCompatibleWithOutputType(job.Preset.OutputType, category) {
		markFailedStaged(job, converter.ErrorInputTypeIncompatibleWithOutputType)
		return
	}

	// Step 4: output slot count via the converter (GetOutputFilesCount).
	conv, err := e.opts.Converters.ConverterFor(job.Preset, job.InitialInputPath)
	if err != nil {
		e.failStagedWrapInit(job, err)
		return
	}
	job.Converter = conv
	count, perr := conv.Prepare(ctx, job)
	if perr != nil {
		// A converter that FAILED like legacy ConversionFailed inside code (missing ffmpeg,
		// declared gap format, no CD drive) surfaces its exact text; anything else is an init
		// exception.
		var jfe *converter.JobFailedError
		if errors.As(perr, &jfe) {
			markFailedStaged(job, jfe.Message)
			e.logf("Fail: %s", jfe.Message)
		} else {
			e.failStagedWrapInit(job, perr)
		}
		return
	}
	if count <= 0 {
		count = 1
	}

	// Step 5: per-slot generation (render → validate → _TEMP dance → folders → unique).
	// Grouping (GConverter feature, internal/engine/grouping.go): resolve the run folder ONCE
	// per job from the SHARED run timestamp (captured at the EnqueueBatch boundary), then wrap
	// every rendered slot that passes the skip rule. With a wrap active the rendered slot can
	// no longer equal the input path, so the _TEMP dance below simply never fires for it.
	runFolder := ""
	if e.groupOutputsOn() {
		runFolder = runFolderName(job.Preset.OutputType, runTime)
	}
	wrappedAny := false
	slots := make([]string, count)
	for index := 0; index < count; index++ {
		path, rerr := e.opts.Template.Render(job.InitialInputPath, job.Preset.OutputType,
			job.Preset.OutputFileNameTemplate, index+1, count)
		if rerr != nil {
			markFailedStaged(job, rerr.Error()) // invalid input path token error, legacy throw text
			return
		}
		path = e.wrapRunFolder(job, path, runFolder, &wrappedAny)
		if !e.opts.Template.IsPathValid(path) {
			markFailedStaged(job, converter.ErrorInvalidOutputPath)
			e.logf("Invalid output path generated: %s from input: %s.", path, job.InputPath)
			return
		}
		if path == job.InputPath &&
			(job.Preset.InputPostConversionAction == domain.PostActionMoveInArchiveFolder ||
				job.Preset.InputPostConversionAction == domain.PostActionDelete) {
			// The _TEMP rename trick (ConversionJob.cs:256-267): free the original name for the
			// output while keeping a unique source for the later move/delete.
			inputExt := filepath.Ext(job.InputPath)
			stem := strings.TrimSuffix(job.InputPath, inputExt)
			renamed, uerr := e.opts.Template.UniquePath(stem + "_TEMP" + inputExt)
			if uerr != nil {
				markFailedStaged(job, converter.ErrorFailToGenerateUniqueOutputPath)
				return
			}
			job.InputPath = renamed
			if merr := os.Rename(job.InitialInputPath, job.InputPath); merr != nil {
				markFailedStaged(job, merr.Error())
				return
			}
			e.logf("Input file renamed to free the output path: '%s' -> '%s'.", job.InitialInputPath, job.InputPath)
		}
		if cerr := e.opts.Template.CreateFolders(path); cerr != nil {
			e.logf("Cannot create the output directory for %q: %v", path, cerr)
			markFailedStaged(job, converter.ErrorFailToCreateOutputPathFolders)
			return
		}
		unique, uerr := e.opts.Template.UniquePath(path, slots...)
		if uerr != nil {
			markFailedStaged(job, converter.ErrorFailToGenerateUniqueOutputPath)
			e.logf("%s", uerr.Error())
			return
		}
		slots[index] = unique
	}
	job.OutputPaths = slots
	if wrappedAny {
		e.logf("Grouping outputs into run folder next to the source: '%s'.", runFolder)
	}

	// Step 6: current slot = first.
	job.CurrentOutputIndex = 0

	// Step 7: CD gate (PathHelpers.IsOnCDDrive — Worker A's OnCD, drive letter comparison).
	if e.opts.Template.OnCD(job.InputPath) {
		job.StateFlags = domain.FlagCdDriveExtraction
	}

	// Step 8: the legacy Initialize half that needs concrete paths.
	if pa, ok := conv.(converter.PathsAssignedAware); ok {
		if iaerr := pa.OnOutputPathsAssigned(ctx, job); iaerr != nil {
			var jfe *converter.JobFailedError
			if errors.As(iaerr, &jfe) {
				markFailedStaged(job, jfe.Message)
				e.logf("Fail: %s", jfe.Message)
			} else {
				e.failStagedWrapInit(job, iaerr)
			}
			return
		}
	}

	// Step 9: promote Unknown→Ready only.
	if job.State == domain.StateUnknown {
		job.State = domain.StateReady
	}
	job.SlotsAssigned = true
	e.logf("Job initialized: Preset: '%s' Input: %s Output: %s",
		job.Preset.FullName, job.InputPath, job.OutputPath())
	if job.State != domain.StateFailed {
		job.UserState = converter.UserStateInQueue
	}
}

// runJob is ExecuteConversionJob (ConversionService.cs:159-181) + StartConversion
// (ConversionJob.cs:323-368) merged: the slot was assigned to this goroutine already, so the
// Ready-guard is a formality, then the full lifecycle with side effects runs.
func (e *Engine) runJob(job *domain.Job) {
	defer func() {
		select {
		case e.doneSlot <- struct{}{}:
		default:
		}
	}()

	e.mu.Lock()
	// The pump already flipped Ready→InProgress to reserve the slot (replacing the legacy
	// Thread.Sleep(20) double-start guard, docs/01 §5.5). Bail only if the job left the running
	// set in the meantime (canceled before the goroutine got scheduled).
	if job.State == domain.StateFailed || job.State == domain.StateDone {
		e.logf("Fail to execute conversion job.")
		e.finalizeSlotLocked(job) // persist any merged slot cursor; no converter ever ran on it
		e.mu.Unlock()
		return
	}
	inputPath := job.InputPath
	e.recordStartedSlotsLocked(job)
	conv := job.Converter
	e.mu.Unlock()

	ctx, cancel := context.WithCancel(e.baseCtx)
	e.mu.Lock()
	e.cancelFn[job.ID] = cancel
	e.mu.Unlock()
	defer func() {
		cancel()
		e.mu.Lock()
		delete(e.cancelFn, job.ID)
		e.mu.Unlock()
	}()

	e.logf("Convert file %s to %s.", inputPath, job.OutputPath())

	convErr := func() (rerr error) {
		defer func() {
			if rec := recover(); rec != nil {
				rerr = errAsPanic(rec)
			}
		}()
		return conv.Convert(ctx, job)
	}()

	e.finalizeConvertedJob(job, convErr)
	e.flushNow()
	e.wakePump()
}

// finalizeConvertedJob is the shared post-Convert tail of ExecuteConversionJob
// (ConversionService.cs:159-181 + ConversionJob.cs:343-368): merge the final converter
// snapshot, decide canceled/failed/done with the legacy messages, run the §5.4 side effects
// and the terminal audit, and drop the engine bookkeeping. Both the single-file path
// (runJob) and the batch-fan group (runBatchGroup) land here, so cancel/cleanup/timestamp
// semantics stay identical on every execution shape (B1 regression contract).
func (e *Engine) finalizeConvertedJob(job *domain.Job, convErr error) {
	// Merge the final converter snapshot (progress + slot) before deciding.
	e.syncProgress()

	e.mu.Lock()
	job.StateFlags = domain.FlagNone // ConversionJob.cs:349 post-run clear (releases the CD gate)
	// Convert has returned: this goroutine is the last writer of the slot cursor again, so the
	// engine-local liveSlot value can be persisted into the job (data race fix R3).
	e.finalizeSlotLocked(job)
	canceled := job.CancelRequested
	if convErr != nil && !canceled {
		if errors.Is(convErr, converter.ErrJobCanceled) || errors.Is(convErr, converter.ErrProcessKilled) {
			canceled = true
		}
	}
	if canceled {
		// The cancel path already marked Failed("Canceled.") in CancelJob; make sure it did
		// (defensive: ErrJobCanceled without a prior CancelJob call — e.g. engine shutdown).
		e.markFailedLocked(job, converter.ErrorCanceled)
	} else if convErr != nil {
		e.markFailedLocked(job, convErr.Error()) // StartConversion catch → ConversionFailed(msg)
	}
	state := job.State
	e.mu.Unlock()

	if state == domain.StateFailed {
		e.onConversionFailed(job)
	} else {
		e.onConversionSucceed(job)
	}

	// Terminal audit (ConversionJob.cs:360-367).
	if state == domain.StateDone && !allOutputsExist(job) {
		e.logf("%s", converter.ErrorCantFindOutputFiles)
	} else if state == domain.StateFailed && anyOutputExists(job) {
		e.logf("%s", converter.ErrorConversionFailedWithOutput)
	}

	// The store entry disappears below; any slot cursor re-merged between the terminal block and
	// here (success keeps State=InProgress until onConversionSucceed) carries the SAME value the
	// persisted index already has — drop it so the map entry cannot outlive the job.
	e.mu.Lock()
	e.deleteLiveSlotLocked(job.ID)
	e.mu.Unlock()
	e.opts.Converters.ClearProgress(job.ID)
}

// onConversionFailed deletes every existing output slot (docs/01 §5.4) with the legacy per-file
// failure logs.
func (e *Engine) onConversionFailed(job *domain.Job) {
	e.mu.Lock()
	if e.cleanedUp[job.ID] {
		e.mu.Unlock()
		return
	}
	e.cleanedUp[job.ID] = true
	paths := append([]string(nil), job.OutputPaths...)
	e.mu.Unlock()
	e.logf("Conversion Failed: %s", job.ErrorMessage)
	e.deleteOutputs(paths)
}

// deleteOutputs is the OnConversionFailed body (docs/01 §5.4): each existing slot is removed
// with per-file try/catch logging.
func (e *Engine) deleteOutputs(paths []string) {
	for _, out := range paths {
		if out == "" {
			continue
		}
		if _, err := os.Stat(out); err == nil {
			if derr := os.Remove(out); derr != nil {
				e.logf("Can't delete file '%s' after conversion job failure.", out)
				e.logf("An exception as been thrown: %v.", derr)
			}
		}
	}
}

// onConversionSucceed: timestamp clone → post-action → Progress=1/Done/"Done"
// (ConversionJob.cs:416-454, §5.4).
func (e *Engine) onConversionSucceed(job *domain.Job) {
	e.logf("Conversion Succeed!")

	cloneTimestamps(job.InputPath, job.OutputPaths, e.logf)

	switch job.Preset.InputPostConversionAction {
	case domain.PostActionNone:
	case domain.PostActionMoveInArchiveFolder:
		e.moveInArchiveFolder(job)
	case domain.PostActionDelete:
		if derr := os.Remove(job.InputPath); derr != nil {
			e.logf("An exception as been thrown: %v.", derr)
		}
		e.logf("Input file deleted: '%s'", job.InitialInputPath)
	}

	e.logf("")

	e.mu.Lock()
	job.Progress = 1
	job.State = domain.StateDone
	job.UserState = converter.UserStateDone
	e.recordSucceededPathsLocked(job)
	e.mu.Unlock()
	e.logf("Conversion Done!")
}

// moveInArchiveFolder is §5.4 step 2: "<dir(initialInputPath)>\\<Conversion Archives>",
// created if missing, uniquified file name, move the (possibly _TEMP-renamed) input.
func (e *Engine) moveInArchiveFolder(job *domain.Job) {
	basePath := filepath.Dir(job.InitialInputPath)
	inputFilename := filepath.Base(job.InitialInputPath)
	archivePath := filepath.Join(basePath, e.opts.ArchiveFolderName())
	if err := os.MkdirAll(archivePath, 0o755); err != nil {
		e.logf("An exception as been thrown: %v.", err)
		return
	}
	newPath, uerr := e.opts.Template.UniquePath(filepath.Join(archivePath, inputFilename))
	if uerr != nil {
		e.logf("An exception as been thrown: %v.", uerr)
		return
	}
	if merr := os.Rename(job.InputPath, newPath); merr != nil {
		e.logf("An exception as been thrown: %v.", merr)
		return
	}
	e.logf("Input file moved in archive folder: '%s'", newPath)
}

// runTerminalSideEffects applies the failure-side cleanup for jobs canceled from outside a
// running Convert (Ready-state CancelAll, or InProgress cancel where the converter already
// exited). Idempotent via the cleanedUp bookkeeping (domain.Job is a frozen struct, so the
// engine keeps its own per-job state maps).
//
// running == true means the job's Convert was still live at cancel time. The optimistic delete
// here races with the killed child's final output flush (ffmpeg can complete its partial file
// milliseconds AFTER this pass), so cleanup ownership must stay with the authoritative
// post-Convert onConversionFailed — no writer can exist once Convert returned. Consuming the
// cleanedUp token here used to suppress that second pass and left orphan partial outputs behind
// canceled jobs (stress 2C survivor flake; closed together with the -race fixes, root cause,
// no test weakened).
func (e *Engine) runTerminalSideEffects(job *domain.Job, running bool) {
	e.mu.Lock()
	done := e.cleanedUp[job.ID]
	failed := job.State == domain.StateFailed
	if failed && !done && !running {
		e.cleanedUp[job.ID] = true
	}
	paths := append([]string(nil), job.OutputPaths...)
	e.mu.Unlock()
	if failed && !done {
		e.deleteOutputs(paths)
	}
}

// markFailedLocked is ConversionFailed with idempotence (ConversionJob.cs:456-469).
func (e *Engine) markFailedLocked(job *domain.Job, message string) {
	if job.State == domain.StateFailed {
		return
	}
	job.State = domain.StateFailed
	job.UserState = converter.UserStateFailed
	job.ErrorMessage = message
}

// markFailedStaged is ConversionFailed with idempotence (ConversionJob.cs:456-469) applied to
// the thread-local prepare staging copy — no lock needed, the registered job is only updated
// when prepareJob publishes under e.mu (data race fix R3).
func markFailedStaged(job *domain.Job, message string) {
	if job.State == domain.StateFailed {
		return
	}
	job.State = domain.StateFailed
	job.UserState = converter.UserStateFailed
	job.ErrorMessage = message
}

func (e *Engine) failStagedWrapInit(job *domain.Job, cause error) {
	e.logf("%s", cause.Error())
	markFailedStaged(job, converter.ErrorDuringJobInitialization)
}

func (e *Engine) recordStartedSlotsLocked(job *domain.Job) {
	for _, out := range job.OutputPaths {
		e.recordStartedPath(out)
	}
}

func (e *Engine) recordSucceededPathsLocked(job *domain.Job) {
	if job.State != domain.StateDone {
		return
	}
	for _, out := range job.OutputPaths {
		if out == "" {
			continue
		}
		if _, err := os.Stat(out); err == nil {
			if !containsString(e.succeededPaths, out) {
				e.succeededPaths = append(e.succeededPaths, out)
			}
		}
	}
}

func allOutputsExist(job *domain.Job) bool {
	for _, out := range job.OutputPaths {
		if out == "" {
			return false
		}
		if _, err := os.Stat(out); err != nil {
			return false
		}
	}
	return true
}

func anyOutputExists(job *domain.Job) bool {
	for _, out := range job.OutputPaths {
		if out == "" {
			continue
		}
		if _, err := os.Stat(out); err == nil {
			return true
		}
	}
	return false
}

func containsString(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

func errAsPanic(rec any) error {
	if err, ok := rec.(error); ok {
		return err
	}
	return errors.New(toString(rec))
}

func toString(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	if err, ok := v.(error); ok {
		return err.Error()
	}
	return "unknown panic"
}

// trimExtNoLower is Path.GetExtension minus the dot, NO case change (Q2: PrepareConversion never
// lowercases before GetExtensionCategory, docs/01 §1.7 quirk list).
func trimExtNoLower(path string) string {
	e := filepath.Ext(path)
	return strings.TrimPrefix(e, ".")
}

func lastSegment(full string) string {
	if i := strings.LastIndexByte(full, '/'); i >= 0 {
		return full[i+1:]
	}
	return full
}
