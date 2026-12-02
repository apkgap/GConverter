package engine

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"runtime"
	"sync"
	"time"

	"github.com/apkgap/gconverter/internal/converter"
	"github.com/apkgap/gconverter/internal/domain"
)

// JobsCompletedEvent is THIS package's richer terminal payload (the frozen
// domain.ConversionJobsTerminated carries only the boolean — PROGRESS.md open issue 2 says do
// NOT invent fields on domain). Worker C may consume it via Engine.OnCompleted or read the
// collected lists after OnTerminated without touching internal/domain.
type JobsCompletedEvent struct {
	// ConversionJobsTerminated embeds the frozen shape ({"AllConversionsSucceed": bool}).
	domain.ConversionJobsTerminated
	// StartedPaths is the legacy clipboard StringCollection: every slot path recorded at JOB
	// START (docs/01 §5.5 item 2, lines 127-130 — dedup, includes started-but-later-failed
	// paths). This is the list the clipboard step consumes, parity-faithful.
	StartedPaths []string
	// SucceededPaths lists outputs of Done jobs that still exist at drain end — the honest
	// "what did I produce" view the UI wants (deliberate addition, not legacy).
	SucceededPaths []string
	// DoneCount/FailedCount/TotalCount snapshot the final summary.
	DoneCount   int
	FailedCount int
	TotalCount  int
}

// PathProvider is the read seam Worker C can assert on (without importing internals):
// `var pp interface{ CollectedOutputPaths() []string } = engineImpl`.
type PathProvider interface {
	CollectedOutputPaths() []string
}

// Engine implements domain.ServiceAPI (compile-time assertion at the bottom of this file).
type Engine struct {
	opts Options

	mu       sync.Mutex
	jobs     []*domain.Job // registration order == Jobs() order
	byID     map[string]*domain.Job
	convByID map[string]domain.Converter
	cancelFn map[string]context.CancelFunc
	lastSent map[string]domain.JobDTO // for delta computation
	// liveSlot is the in-flight output-slot cursor reported by converters (ProgressRecord.Slot).
	// It lives HERE, not in job.CurrentOutputIndex, because the converter goroutine reads
	// domain.Job.OutputPath() lock-free while Convert runs — merging into the shared field raced
	// (data race fix R3: queue.go:424 write ↔ dto.go:122-128 read). runJob persists the final
	// value into the job after Convert returns, when no lock-free reader remains.
	liveSlot map[string]int
	// batchOf maps a job id to its live batch-group id (B1 batch fan). All members of one
	// group share a single pool slot (slotsUsedLocked); entries drop when the group finishes.
	batchOf     map[string]int64
	nextBatchID int64
	// gcRaised marks the B2 GC boost (debug.SetGCPercent while a large batch is active).
	gcRaised    bool
	dirty       bool
	terminated bool // current drain already announced
	// sawWork gates the drain announcement: legacy ConversionJobsTerminated fired ONLY after the
	// conversion queue had actually been worked (the ConvertFiles thread ran only with
	// needToRunConversionThread set, ConversionService.cs — docs/01 §5.5). Without this gate an
	// idle engine that was Start()ed at GUI startup (conversion intent present, files arriving
	// later through the coalescer) would announce an empty jobs:completed drain immediately,
	// prematurely arming the auto-exit countdown and emitting a spurious terminal event.
	sawWork bool

	startedOnce sync.Once
	pumpWake    chan struct{}
	doneSlot    chan struct{}
	flushReq    chan struct{}

	termCB      []func(domain.ConversionJobsTerminated)
	completedCB []func(JobsCompletedEvent)

	startedPaths   []string
	startedSeen    map[string]bool
	collectedPaths []string // == startedPaths (legacy list), exposed via PathProvider
	succeededPaths []string // outputs of Done jobs that exist at record time (addition, not legacy)
	cleanedUp      map[string]bool

	poolSize   int
	baseCtx    context.Context
	baseCancel context.CancelFunc

	clock domain.Clock
	logf  func(format string, args ...any)
}

// New builds the engine. Options.Validate-style requirements are enforced eagerly so wiring
// mistakes surface at startup instead of at the first enqueue.
func New(opts Options) *Engine {
	e := &Engine{
		opts:        opts,
		byID:        map[string]*domain.Job{},
		convByID:    map[string]domain.Converter{},
		cancelFn:    map[string]context.CancelFunc{},
		lastSent:    map[string]domain.JobDTO{},
		liveSlot:    map[string]int{},
		batchOf:     map[string]int64{},
		pumpWake:    make(chan struct{}, 1),
		doneSlot:    make(chan struct{}, 64),
		flushReq:    make(chan struct{}, 1),
		startedSeen: map[string]bool{},
		cleanedUp:   map[string]bool{},
	}
	if e.opts.Settings == nil {
		e.opts.Settings = func() *domain.Settings { return domain.DefaultSettingsDocument() }
	}
	if e.opts.ArchiveFolderName == nil {
		e.opts.ArchiveFolderName = func() string { return DefaultArchiveFolderName }
	}
	if e.opts.Clock != nil {
		e.clock = e.opts.Clock
	} else {
		e.clock = realClock{}
	}
	if e.opts.Logger != nil {
		e.logf = e.opts.Logger.Log
	} else {
		e.logf = func(string, ...any) {}
	}
	e.poolSize = e.computePoolSize()
	return e
}

// computePoolSize is ConversionService.cs:35-42: the setting, else max(1, NumCPU/2). (The
// legacy fallback LOG line printed the setting value instead of the computed count — logging
// bug noted in docs/01 §5.5; irrelevant here.)
func (e *Engine) computePoolSize() int {
	if s := e.opts.Settings(); s != nil && s.MaximumNumberOfSimultaneousConversions > 0 {
		return s.MaximumNumberOfSimultaneousConversions
	}
	n := runtime.NumCPU() / 2
	if n < 1 {
		n = 1
	}
	return n
}

// Start drains the queue; idempotent per process (docs/00 §4). Safe to call before or after the
// first EnqueueBatch; jobs registered later wake the pump (the fixed legacy defect).
func (e *Engine) Start(ctx context.Context) {
	e.startedOnce.Do(func() {
		// The pool is resolved HERE, not in New: production wiring builds the engine before
		// OnStartup loads the settings document (legacy ran the ConversionService ctor only
		// AFTER SettingsService.Load), so computing it in New read an unloaded snapshot and
		// silently shipped max(1, NumCPU/2) regardless of the user's
		// MaximumNumberOfSimultaneousConversions (A/B harness finding, docs/PERF_AB_REPORT.md).
		// Test harnesses hand New a settings closure that is already loaded, so this recompute
		// is a no-op for them.
		e.mu.Lock()
		e.poolSize = e.computePoolSize()
		e.mu.Unlock()
		e.baseCtx, e.baseCancel = context.WithCancel(ctx)
		go e.pump(e.baseCtx)
		go e.batcher(e.baseCtx)
	})
	e.wakePump()
}

// EnqueueBatch registers a whole batch (prepared immediately — the anti-defect contract) and
// returns the assigned ids in file order. An unknown preset name fails the whole batch with the
// legacy "Invalid conversion preset '{name}'." (Worker C maps it to exit 0x02 on the CLI path).
func (e *Engine) EnqueueBatch(ctx context.Context, req domain.EnqueueBatchRequest) ([]string, error) {
	settings := e.opts.Settings()
	var preset *domain.Preset
	if settings != nil {
		preset = settings.ConversionPresetByName(req.PresetName)
	}
	if preset == nil {
		return nil, fmt.Errorf("%s", InvalidConversionPresetMessage(req.PresetName))
	}

	batchID := req.BatchID
	if batchID == "" {
		batchID = newID("batch")
	}
	// One run = one EnqueueBatch call: capture the grouping timestamp ONCE (internal/engine/
	// grouping.go) so every job of this batch shares the same "yyyy-MM-dd HH-mm" run folder even
	// if the drain crosses a minute boundary or file preparation is slow.
	runTime := e.nowTime()
	ids := make([]string, 0, len(req.FilePaths))
	e.mu.Lock()
	for _, inputPath := range req.FilePaths {
		id := newID("job")
		job := &domain.Job{
			ID:               id,
			BatchID:          batchID,
			Preset:           preset,
			InitialInputPath: inputPath,
			InputPath:        inputPath,
			State:            domain.StateUnknown,
			UserState:        converter.UserStatePrepareConversion,
		}
		e.jobs = append(e.jobs, job)
		e.byID[id] = job
		ids = append(ids, id)
	}
	if len(ids) > 0 {
		e.sawWork = true
		e.maybeBoostGCLocked() // B2: large batch — raise GC headroom for the drain
	}
	e.mu.Unlock()

	// Prepare OUTSIDE the lock (GetOutputFilesCount may run ghostscript/COM, legacy §5.2/§4.4).
	for _, id := range ids {
		e.mu.Lock()
		job := e.byID[id]
		e.mu.Unlock()
		e.prepareJob(ctx, job, runTime)
	}

	e.wakePump()
	e.flushNow()
	return ids, nil
}

// CancelJob cancels one running job; false when not cancelable (Office parity, docs/00 §4).
func (e *Engine) CancelJob(id string) bool {
	e.mu.Lock()
	job, ok := e.byID[id]
	if !ok || !e.cancelableLocked(job) {
		e.mu.Unlock()
		return false
	}
	e.cancelJobLocked(job) // the gate above guarantees State == InProgress: Convert is still live
	e.mu.Unlock()
	e.runTerminalSideEffects(job, true)
	e.wakePump()
	e.flushNow()
	return true
}

// CancelAllRequests is the deliberate Go-side addition (docs/00 §4): every non-terminal,
// non-Office job is marked Failed with the legacy "Canceled." message; returns the count.
func (e *Engine) CancelAllRequests() int {
	e.mu.Lock()
	type canceledJob struct {
		job     *domain.Job
		running bool
	}
	var affected []canceledJob
	for _, job := range e.jobs {
		if job.State.Terminal() {
			continue
		}
		if e.isOfficeJobLocked(job) {
			continue // CancelAllRequests never cancels Office jobs (docs/00 §4)
		}
		// "Every non-terminal job" (Ready or InProgress) — the deliberate Go-side addition.
		// For Ready jobs there is no child to kill; the pump skips them once they are Failed.
		// InProgress jobs are recorded as running so their cleanup ownership moves to the
		// authoritative post-Convert onConversionFailed (2C survivor fix, see
		// runTerminalSideEffects).
		running := job.State == domain.StateInProgress
		e.cancelJobLocked(job)
		affected = append(affected, canceledJob{job, running})
	}
	e.mu.Unlock()
	for _, c := range affected {
		e.runTerminalSideEffects(c.job, c.running)
	}
	e.wakePump()
	return len(affected)
}

// Jobs returns a consistent snapshot for the virtualized list.
func (e *Engine) Jobs() []domain.JobDTO {
	e.syncProgress()
	e.mu.Lock()
	defer e.mu.Unlock()
	out := make([]domain.JobDTO, 0, len(e.jobs))
	for _, job := range e.jobs {
		out = append(out, e.dtoLocked(job))
	}
	return out
}

// Summary returns the aggregate counters + taskbar state.
func (e *Engine) Summary() domain.QueueSummaryDTO {
	e.syncProgress()
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.summaryLocked()
}

// OnTerminated registers queue-drain callbacks (frozen domain payload only).
func (e *Engine) OnTerminated(cb func(domain.ConversionJobsTerminated)) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.termCB = append(e.termCB, cb)
}

// OnCompleted registers the richer engine-internal callback (Worker C seam, see
// JobsCompletedEvent).
func (e *Engine) OnCompleted(cb func(JobsCompletedEvent)) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.completedCB = append(e.completedCB, cb)
}

// CollectedOutputPaths exposes the started-path collection (legacy clipboard list) after a
// drain; PathProvider implementation (docs/00 §4 escape hatch: no new domain fields).
func (e *Engine) CollectedOutputPaths() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]string(nil), e.collectedPaths...)
}

// Shutdown cancels everything in flight and stops the pump (Wails OnShutdown seam).
func (e *Engine) Shutdown() {
	e.mu.Lock()
	if e.baseCancel != nil {
		e.baseCancel()
	}
	e.mu.Unlock()
}

// ---- internals ----

func (e *Engine) wakePump() {
	select {
	case e.pumpWake <- struct{}{}:
	default:
	}
}

func (e *Engine) cancelableLocked(job *domain.Job) bool {
	// IsCancelable parity: State == InProgress (ConversionJob.cs:201), and Office jobs are
	// never cancelable (ConversionJob_Office.cs:29).
	return job.State == domain.StateInProgress && !e.isOfficeJobLocked(job)
}

func (e *Engine) isOfficeJobLocked(job *domain.Job) bool {
	return job.Converter != nil && job.Converter.Name() == "office"
}

func (e *Engine) cancelJobLocked(job *domain.Job) {
	// Cancel() sets CancelIsRequested then marks Failed("Canceled.") immediately (docs/01 §5.5);
	// the backend observes the cancellation cooperatively via the job context.
	job.CancelRequested = true
	if job.State == domain.StateFailed {
		return // ConversionFailed idempotence (ConversionJob.cs:460-464)
	}
	job.State = domain.StateFailed
	job.UserState = converter.UserStateFailed
	job.ErrorMessage = converter.ErrorCanceled
	if cancel := e.cancelFn[job.ID]; cancel != nil {
		cancel()
	}
	if job.Converter != nil {
		go job.Converter.Cancel(job)
	}
	e.notifyFlush()
}

func (e *Engine) summaryLocked() domain.QueueSummaryDTO {
	s := domain.QueueSummaryDTO{}
	var progresses []float64
	var states []domain.ConversionState
	allSucceed := true
	for _, job := range e.jobs {
		s.Total++
		progresses = append(progresses, clamp01(job.Progress))
		states = append(states, job.State)
		switch job.State {
		case domain.StateReady, domain.StateUnknown:
			s.Queued++
		case domain.StateInProgress:
			s.Running++
		case domain.StateDone:
			s.Done++
		case domain.StateFailed:
			s.Failed++
			allSucceed = false
		}
	}
	s.MeanProgress = domain.AggregateProgress(progresses)
	s.TaskbarState = domain.AggregateTaskbarState(states)
	s.AllSucceed = allSucceed
	return s
}

// recordStartedPath appends a slot path to the legacy clipboard collection (dedup, recorded at
// START not success — docs/01 §5.5 item 2).
func (e *Engine) recordStartedPath(path string) {
	if path == "" || e.startedSeen[path] {
		return
	}
	e.startedSeen[path] = true
	e.startedPaths = append(e.startedPaths, path)
	e.collectedPaths = append(e.collectedPaths, path)
}

func (e *Engine) dtoLocked(job *domain.Job) domain.JobDTO {
	eta, etaText := domain.EstimatedRemainingSeconds(job.State, job.StartTime, e.clock.Now(), clamp01(job.Progress))
	backend := ""
	if job.Converter != nil {
		backend = job.Converter.Name()
	}
	// Category of the input extension WITHOUT lowercasing (Q2 verbatim, docs/01 §1.7/§5.2).
	category := domain.CategoryOf(trimExtNoLower(job.InitialInputPath))
	short := ""
	full := ""
	if job.Preset != nil {
		full = job.Preset.FullName
		short = job.Preset.ShortName
		if short == "" {
			short = lastSegment(full)
		}
	}
	outputType := domain.OutputNone
	if job.Preset != nil {
		outputType = job.Preset.OutputType
	}
	return domain.JobDTO{
		ID:              job.ID,
		BatchID:         job.BatchID,
		PresetFullName:  full,
		PresetShortName: short,
		OutputType:      outputType,
		InputPath:       job.InputPath,
		OutputPaths:     append([]string(nil), job.OutputPaths...),
		OutputPath:      e.outputPathLocked(job),
		State:           job.State,
		UserState:       job.UserState,
		Progress:        clamp01(job.Progress),
		StartTime:       job.StartTime,
		ErrorMessage:    job.ErrorMessage,
		Cancelable:      e.cancelableLocked(job),
		EtaSeconds:      eta,
		EtaText:         etaText,
		Category:        category,
		Backend:         backend,
	}
}

// syncProgress merges converter-reported progress into the job under the lock (the batcher and
// the snapshot readers share this single merge point; docs/00 §4 progress contract). Progress and
// UserState are safe to merge into the struct — converters never read them during Convert; the
// slot cursor is merged into the engine-local liveSlot map instead of job.CurrentOutputIndex,
// which the running converter reads lock-free via job.OutputPath() (data race fix R3).
func (e *Engine) syncProgress() {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, job := range e.jobs {
		if job.State != domain.StateInProgress {
			continue
		}
		if rec, ok := e.opts.Converters.Snapshot(job.ID); ok {
			changed := job.Progress != clamp01(rec.Progress) || (rec.UserState != "" && job.UserState != rec.UserState)
			job.Progress = clamp01(rec.Progress)
			if rec.UserState != "" {
				job.UserState = rec.UserState
			}
			if rec.HasSlot {
				// Engine-local merge (R3) — see Engine.liveSlot; the shared job field is only
				// written once, by prepareJob and by runJob after Convert returned.
				e.liveSlot[job.ID] = rec.Slot
			}
			if changed {
				e.dirty = true
			}
		}
	}
}

// outputPathLocked resolves the DTO's currently-written output slot: while a job runs the
// cursor is the engine-local liveSlot merge (R3); before prepare and after runJob persisted it,
// it is the job's own field. Both sources hold the same value whenever both exist, so the
// wire-visible OutputPath is identical to the pre-fix behavior.
func (e *Engine) outputPathLocked(job *domain.Job) string {
	if slot, ok := e.liveSlot[job.ID]; ok {
		return clampSlotPath(job.OutputPaths, slot)
	}
	return job.OutputPath()
}

// clampSlotPath mirrors domain.Job.OutputPath's legacy index clamping (ConversionJob.cs:73-94:
// empty → "", negative → first slot, past the end → last slot) for an externally supplied index.
func clampSlotPath(paths []string, index int) string {
	if len(paths) == 0 {
		return ""
	}
	if index < 0 {
		return paths[0]
	}
	if index >= len(paths) {
		return paths[len(paths)-1]
	}
	return paths[index]
}

// finalizeSlotLocked persists the live slot cursor into the job and drops the engine-local
// entry. Only safe after conv.Convert returned: the converter goroutine was the sole lock-free
// reader of CurrentOutputIndex (via job.OutputPath()).
func (e *Engine) finalizeSlotLocked(job *domain.Job) {
	if slot, ok := e.liveSlot[job.ID]; ok {
		job.CurrentOutputIndex = slot
		e.deleteLiveSlotLocked(job.ID)
	}
}

func (e *Engine) deleteLiveSlotLocked(jobID string) {
	delete(e.liveSlot, jobID)
}

func (e *Engine) nowTime() time.Time { return e.clock.Now() }

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

// newID builds a unique identifier (122 bits of crypto/rand — no external dependency,
// collision-free for queues of any realistic size).
func newID(prefix string) string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		// crypto/rand cannot realistically fail on Windows; degrade to a time-based value.
		return fmt.Sprintf("%s-%d", prefix, time.Now().UnixNano())
	}
	return prefix + "-" + hex.EncodeToString(b[:])
}

// compile-time proof the engine fulfils the frozen façade.
var (
	_ domain.ServiceAPI = (*Engine)(nil)
	_ PathProvider      = (*Engine)(nil)
)
