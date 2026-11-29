package engine

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/apkgap/gconverter/internal/converter"
	"github.com/apkgap/gconverter/internal/domain"
)

func TestEnqueueHappyPathAndDrain(t *testing.T) {
	dir := t.TempDir()
	input := filepath.Join(dir, "song.wav")
	if err := os.WriteFile(input, []byte("RIFFfake"), 0o644); err != nil {
		t.Fatal(err)
	}
	st := domain.DefaultSettingsDocument()
	p := preset(domain.OutputMp3, domain.PostActionNone, "wav")
	st.Presets = []*domain.Preset{p}
	h := newHarness(t, st)
	h.src.defaultB = &behavior{name: "ffmpeg", outputFile: true, contents: []byte("MP3"),
		progress: []float64{0.2, 0.6}, userStates: []string{"Conversion", "Conversion"}}

	ids, err := h.e.EnqueueBatch(context.Background(), domain.EnqueueBatchRequest{
		PresetName: p.FullName, FilePaths: []string{input}})
	if err != nil {
		t.Fatal(err)
	}
	if len(ids) != 1 {
		t.Fatalf("ids %v", ids)
	}
	// Prepared immediately (no Start needed for the Ready state — the anti-defect contract).
	jobs := h.e.Jobs()
	if jobs[0].State != domain.StateReady {
		t.Fatalf("state after enqueue = %v (%s)", jobs[0].State, jobs[0].ErrorMessage)
	}
	if jobs[0].UserState != converter.UserStateInQueue {
		t.Errorf("user state = %q", jobs[0].UserState)
	}

	var term domain.ConversionJobsTerminated
	termFired := make(chan struct{}, 1)
	h.e.OnTerminated(func(ev domain.ConversionJobsTerminated) {
		term = ev
		select {
		case termFired <- struct{}{}:
		default:
		}
	})
	h.e.Start(context.Background())

	select {
	case <-termFired:
	case <-time.After(5 * time.Second):
		t.Fatal("OnTerminated never fired")
	}
	if !term.AllConversionsSucceed {
		t.Fatal("all should succeed")
	}
	jobs = h.e.Jobs()
	if jobs[0].State != domain.StateDone || jobs[0].Progress != 1 || jobs[0].UserState != "Done" {
		t.Fatalf("terminal job %+v", jobs[0])
	}
	if _, err := os.Stat(jobs[0].OutputPath); err != nil {
		t.Errorf("output missing: %v", err)
	}
	// Frozen payload check: domain event carries ONLY the boolean.
	payloads := h.emitted.take(domain.EventJobsCompleted)
	if len(payloads) == 0 {
		t.Fatal("jobs:completed not emitted")
	}
	if _, ok := payloads[0].(domain.ConversionJobsTerminated); !ok {
		t.Errorf("payload type %T", payloads[0])
	}
	// Engine-internal richer payload (Worker C seam).
	var ev JobsCompletedEvent
	got := make(chan JobsCompletedEvent, 1)
	h.e.OnCompleted(func(e JobsCompletedEvent) { got <- e })
	// Drain already fired for THIS engine; trigger a second mini-drain.
	if err := os.WriteFile(filepath.Join(dir, "two.wav"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := h.e.EnqueueBatch(context.Background(), domain.EnqueueBatchRequest{
		PresetName: p.FullName, FilePaths: []string{filepath.Join(dir, "two.wav")}}); err != nil {
		t.Fatal(err)
	}
	select {
	case ev = <-got:
	case <-time.After(5 * time.Second):
		t.Fatal("second drain did not fire OnCompleted")
	}
	if ev.TotalCount != 2 || ev.DoneCount != 2 || !ev.AllConversionsSucceed {
		t.Errorf("event %+v", ev)
	}
	// Per-drain collection: this event belongs to the SECOND drain (the first terminated and
	// its collection was already delivered), so it carries exactly its own started paths.
	if len(ev.StartedPaths) != 1 {
		t.Errorf("per-drain started paths = %v", ev.StartedPaths)
	}
	if len(h.e.CollectedOutputPaths()) == 0 {
		t.Error("PathProvider seam empty")
	}
	// Batch events present (throttled, but terminal transitions force flushes).
	if h.emitted.count(domain.EventQueueSummary) == 0 {
		t.Error("queue:summary never emitted")
	}
}

func TestUnknownPresetFailsWholeBatch(t *testing.T) {
	st := domain.DefaultSettingsDocument()
	st.Presets = []*domain.Preset{preset(domain.OutputMp3, domain.PostActionNone, "wav")}
	h := newHarness(t, st)
	_, err := h.e.EnqueueBatch(context.Background(), domain.EnqueueBatchRequest{
		PresetName: "Does Not Exist", FilePaths: []string{`C:\a.wav`}})
	if err == nil || err.Error() != InvalidConversionPresetMessage("Does Not Exist") {
		t.Fatalf("err = %v", err)
	}
	if len(h.e.Jobs()) != 0 {
		t.Error("no jobs may register for an unknown preset")
	}
}

func TestCompatGateRejectsCdaToVideo(t *testing.T) {
	// PROGRESS/spec: cda (Audio category) → video outputs REJECTED in PrepareConversion
	// (docs/01 §1.6/§1.7 consequence 5), job still visible as Failed.
	st := domain.DefaultSettingsDocument()
	st.Presets = []*domain.Preset{preset(domain.OutputMp4, domain.PostActionNone, "mp4", "mkv")}
	h := newHarness(t, st)
	h.src.byExt["cda"] = &behavior{name: "cda"}
	ids, err := h.e.EnqueueBatch(context.Background(), domain.EnqueueBatchRequest{
		PresetName: "To Mp4", FilePaths: []string{`E:\Track01.cda`}})
	if err != nil || len(ids) != 1 {
		t.Fatal(err, ids)
	}
	j := h.e.Jobs()[0]
	if j.State != domain.StateFailed || j.ErrorMessage != converter.ErrorInputTypeIncompatibleWithOutputType {
		t.Fatalf("job = %+v", j)
	}
}

func TestTempRenameDanceAndDeleteAction(t *testing.T) {
	dir := t.TempDir()
	input := filepath.Join(dir, "pic.png")
	if err := os.WriteFile(input, []byte("PNGDATA"), 0o644); err != nil {
		t.Fatal(err)
	}
	st := domain.DefaultSettingsDocument()
	// Jpg output from png input with DELETE action and the classic (p)(f) collapse: the
	// template renders the SAME path as the input → the _TEMP rename must fire.
	st.Presets = []*domain.Preset{preset(domain.OutputJpg, domain.PostActionDelete, "png")}
	h := newHarness(t, st)
	h.tpl.renderTo = input // force path == InputFilePath
	h.src.defaultB = &behavior{name: "image", outputFile: true, contents: []byte("JPG")}

	if _, err := h.e.EnqueueBatch(context.Background(), domain.EnqueueBatchRequest{
		PresetName: "To Jpg", FilePaths: []string{input}}); err != nil {
		t.Fatal(err)
	}
	h.e.Start(context.Background())

	ok := waitFor(func() bool {
		for _, j := range h.e.Jobs() {
			if j.State.Terminal() {
				return j.State == domain.StateDone
			}
		}
		return false
	}, 5*time.Second)
	if !ok {
		st := h.e.Jobs()[0]
		t.Fatalf("job did not finish: %+v", st)
	}
	// The slot took the ORIGINAL name; the fake wrote "JPG" there.
	data, err := os.ReadFile(input)
	if err != nil || string(data) != "JPG" {
		t.Fatalf("output at freed original name missing/wrong: %q %v", data, err)
	}
	j := h.e.Jobs()[0]
	base := filepath.Base(j.InputPath)
	if base != "pic_TEMP.png" {
		t.Errorf("input path after dance = %s", base)
	}
	// Delete action removed the _TEMP source, not the fresh output.
	if _, err := os.Stat(filepath.Join(dir, "pic_TEMP.png")); !os.IsNotExist(err) {
		t.Error("_TEMP input must be consumed by the Delete action")
	}
}

func TestMoveInArchiveFolder(t *testing.T) {
	dir := t.TempDir()
	input := filepath.Join(dir, "song.wav")
	if err := os.WriteFile(input, []byte("WAV"), 0o644); err != nil {
		t.Fatal(err)
	}
	st := domain.DefaultSettingsDocument()
	st.Presets = []*domain.Preset{preset(domain.OutputMp3, domain.PostActionMoveInArchiveFolder, "wav")}
	h := newHarness(t, st)
	h.src.defaultB = &behavior{name: "ffmpeg", outputFile: true, contents: []byte("M")}

	h.e.EnqueueBatch(context.Background(), domain.EnqueueBatchRequest{PresetName: "To Mp3", FilePaths: []string{input}})
	h.e.Start(context.Background())

	archived := filepath.Join(dir, DefaultArchiveFolderName, "song.wav")
	ok := waitFor(func() bool {
		_, err := os.Stat(archived)
		return err == nil
	}, 5*time.Second)
	if !ok {
		t.Fatalf("input not archived; jobs = %+v", h.e.Jobs())
	}
	if _, err := os.Stat(input); !os.IsNotExist(err) {
		t.Error("original location must be vacated")
	}
}

func TestFailureCleansPartialOutputs(t *testing.T) {
	dir := t.TempDir()
	input := filepath.Join(dir, "clip.mkv")
	if err := os.WriteFile(input, []byte("V"), 0o644); err != nil {
		t.Fatal(err)
	}
	st := domain.DefaultSettingsDocument()
	st.Presets = []*domain.Preset{preset(domain.OutputMp4, domain.PostActionNone, "mkv")}
	h := newHarness(t, st)
	h.src.defaultB = &behavior{name: "ffmpeg", outputFile: true, contents: []byte("HALF"),
		failWith: errors.New("Some ffmpeg error line")}

	h.e.EnqueueBatch(context.Background(), domain.EnqueueBatchRequest{PresetName: "To Mp4", FilePaths: []string{input}})
	h.e.Start(context.Background())

	ok := waitFor(func() bool {
		j := h.e.Jobs()[0]
		return j.State == domain.StateFailed
	}, 5*time.Second)
	if !ok {
		t.Fatalf("job not failed: %+v", h.e.Jobs()[0])
	}
	j := h.e.Jobs()[0]
	if j.ErrorMessage != "Some ffmpeg error line" {
		t.Errorf("message = %q", j.ErrorMessage)
	}
	if _, err := os.Stat(j.OutputPath); !os.IsNotExist(err) {
		t.Errorf("partial output survived cleanup: %s", j.OutputPath)
	}
	// Input untouched on failure.
	if _, err := os.Stat(input); err != nil {
		t.Error("input must never be deleted on failure")
	}
}

func TestJobFailedErrorNotWrapped(t *testing.T) {
	// converter.JobFailedError surfaces with its RAW legacy text; plain errors get the
	// ErrorDuringJobInitialization wrapper (docs/01 §5.2 step 8 note).
	dir := t.TempDir()
	input := filepath.Join(dir, "a.wav")
	_ = os.WriteFile(input, []byte("W"), 0o644)
	st := domain.DefaultSettingsDocument()
	st.Presets = []*domain.Preset{preset(domain.OutputMp3, domain.PostActionNone, "wav")}
	h := newHarness(t, st)
	h.src.defaultB = &behavior{name: "ffmpeg", prepareErr: &converter.JobFailedError{Message: converter.ErrorCantFindFFMPEG}}
	h.e.EnqueueBatch(context.Background(), domain.EnqueueBatchRequest{PresetName: "To Mp3", FilePaths: []string{input}})
	if j := h.e.Jobs()[0]; j.State != domain.StateFailed || j.ErrorMessage != converter.ErrorCantFindFFMPEG {
		t.Fatalf("job = %+v", j)
	}

	h2 := newHarness(t, st)
	h2.src.defaultB = &behavior{name: "ffmpeg", prepareErr: errors.New("Unknown VBR bitrate.")}
	h2.e.EnqueueBatch(context.Background(), domain.EnqueueBatchRequest{PresetName: "To Mp3", FilePaths: []string{input}})
	if j := h2.e.Jobs()[0]; j.ErrorMessage != converter.ErrorDuringJobInitialization {
		t.Fatalf("wrapped job = %+v", j)
	}
}

func TestCancelInProgressAndOfficeRule(t *testing.T) {
	dir := t.TempDir()
	mkInput := func(name string) string {
		p := filepath.Join(dir, name)
		_ = os.WriteFile(p, []byte("x"), 0o644)
		return p
	}
	st := domain.DefaultSettingsDocument()
	st.MaximumNumberOfSimultaneousConversions = 2
	st.Presets = []*domain.Preset{
		preset(domain.OutputMp3, domain.PostActionNone, "wav"),
		preset(domain.OutputPdf, domain.PostActionNone, "docx"),
	}
	h := newHarness(t, st)
	block := make(chan struct{})
	mp3 := &behavior{name: "ffmpeg", outputFile: true, contents: []byte("part"), block: block,
		progress: []float64{0.1}}
	doc := &behavior{name: "office", outputFile: true, contents: []byte("P")}
	h.src.byExt["wav"] = mp3
	h.src.byExt["docx"] = doc

	h.e.EnqueueBatch(context.Background(), domain.EnqueueBatchRequest{PresetName: "To Mp3", FilePaths: []string{mkInput("a.wav")}})
	h.e.EnqueueBatch(context.Background(), domain.EnqueueBatchRequest{PresetName: "To Pdf", FilePaths: []string{mkInput("d.docx")}})
	h.e.Start(context.Background())

	// Wait until the ffmpeg job is InProgress.
	if !waitFor(func() bool { return h.e.Jobs()[0].State == domain.StateInProgress }, 3*time.Second) {
		t.Fatal("ffmpeg job never started")
	}
	// The pump flips InProgress synchronously BEFORE spawning the worker goroutine, and the fake
	// writes its partial slot a moment after Convert is entered: cancel only once Convert has
	// actually produced the partial output. (Phase-3 flakes under load: cancelling inside either
	// gap leaves nothing to delete / nothing started.) Intent preserved: cancel a mid-Convert
	// job that HAS a partial output, then assert that output is removed.
	if !waitFor(func() bool {
		if !mp3.started.Load() {
			return false
		}
		_, err := os.Stat(h.e.Jobs()[0].OutputPath)
		return err == nil
	}, 3*time.Second) {
		t.Fatal("converter Convert() never reached the partial-output stage")
	}
	if h.e.CancelJob(h.e.Jobs()[0].ID) != true {
		t.Fatal("ffmpeg job must be cancelable")
	}
	// Office job: NOT cancelable (docs/00 §4 CancelJob parity + §5.5).
	if h.e.CancelJob(h.e.Jobs()[1].ID) != false {
		t.Fatal("office job must report non-cancelable")
	}
	j := h.e.Jobs()[0]
	if j.State != domain.StateFailed || j.ErrorMessage != converter.ErrorCanceled {
		t.Fatalf("canceled job = %+v", j)
	}
	// cancelJobLocked dispatches Converter.Cancel on a goroutine (never block the caller —
	// docs/01 §5.5 cooperative cancel), so poll for the invocation instead of assuming sync.
	if !waitFor(func() bool { return mp3.canceled.Load() }, 2*time.Second) {
		t.Error("converter.Cancel() not invoked")
	}
	if !mp3.started.Load() {
		t.Error("job never started")
	}
	// Cancellation must remove the partial output (engine OnConversionFailed path).
	if !waitFor(func() bool {
		_, err := os.Stat(h.e.Jobs()[0].OutputPath)
		return os.IsNotExist(err)
	}, 3*time.Second) {
		t.Errorf("partial output survived cancel: %s", h.e.Jobs()[0].OutputPath)
	}

	// Unblock the office job for clean teardown.
	close(block)
	<-time.After(200 * time.Millisecond)
}

func TestCancelAllRequestsSkipsOffice(t *testing.T) {
	dir := t.TempDir()
	in := filepath.Join(dir, "a.wav")
	_ = os.WriteFile(in, []byte("x"), 0o644)
	in2 := filepath.Join(dir, "d.docx")
	_ = os.WriteFile(in2, []byte("x"), 0o644)
	st := domain.DefaultSettingsDocument()
	st.Presets = []*domain.Preset{
		preset(domain.OutputMp3, domain.PostActionNone, "wav"),
		preset(domain.OutputPdf, domain.PostActionNone, "docx"),
	}
	h := newHarness(t, st)
	h.src.defaultB = &behavior{name: "ffmpeg", outputFile: true, contents: []byte("z")}
	h.src.byExt["docx"] = &behavior{name: "office", block: make(chan struct{})}

	// Enqueue while NOT started → jobs are Ready, never run.
	h.e.EnqueueBatch(context.Background(), domain.EnqueueBatchRequest{PresetName: "To Mp3", FilePaths: []string{in}})
	h.e.EnqueueBatch(context.Background(), domain.EnqueueBatchRequest{PresetName: "To Pdf", FilePaths: []string{in2}})
	// Office job is Ready (not started) — CancelAll never cancels Office jobs at all.
	n := h.e.CancelAllRequests()
	if n != 1 {
		jobs := h.e.Jobs()
		t.Fatalf("canceled %d: %+v %+v", n, jobs[0], jobs[1])
	}
	jobs := h.e.Jobs()
	if jobs[0].ErrorMessage != converter.ErrorCanceled {
		t.Errorf("queued job cancel message = %q", jobs[0].ErrorMessage)
	}
	if jobs[1].State != domain.StateReady {
		t.Errorf("office job state after CancelAll = %v", jobs[1].State)
	}
}

func TestPoolBoundAndDynamicEnqueue(t *testing.T) {
	dir := t.TempDir()
	mk := func(i int) string {
		p := filepath.Join(dir, fmt.Sprintf("in%d.wav", i))
		_ = os.WriteFile(p, []byte("x"), 0o644)
		return p
	}
	st := domain.DefaultSettingsDocument()
	st.MaximumNumberOfSimultaneousConversions = 2
	st.Presets = []*domain.Preset{preset(domain.OutputMp3, domain.PostActionNone, "wav")}
	h := newHarness(t, st)

	gate := make(chan struct{}) // closed to release every blocked Convert at once
	h.src.byExt["wav"] = &behavior{name: "ffmpeg", outputFile: true, contents: []byte("o"),
		block: gate, progress: []float64{0.5}}

	for i := 0; i < 4; i++ {
		if _, err := h.e.EnqueueBatch(context.Background(), domain.EnqueueBatchRequest{
			PresetName: "To Mp3", FilePaths: []string{mk(i)}}); err != nil {
			t.Fatal(err)
		}
	}
	h.e.Start(context.Background())

	var peak atomic.Int64
	stop := make(chan struct{})
	var watch sync.WaitGroup
	watch.Add(1)
	go func() {
		defer watch.Done()
		for {
			select {
			case <-stop:
				return
			case <-time.After(time.Millisecond):
			}
			var n int64
			for _, j := range h.e.Jobs() {
				if j.State == domain.StateInProgress {
					n++
				}
			}
			for {
				old := peak.Load()
				if n <= old || peak.CompareAndSwap(old, n) {
					break
				}
			}
		}
	}()
	time.Sleep(250 * time.Millisecond)

	// DYNAMIC ENQUEUE WHILE RUNNING — the legacy defect this port must fix: a batch registered
	// mid-drain must be prepared AND started (docs/01 §5.5, docs/00 §6).
	if _, err := h.e.EnqueueBatch(context.Background(), domain.EnqueueBatchRequest{
		PresetName: "To Mp3", FilePaths: []string{mk(99)}}); err != nil {
		t.Fatal(err)
	}
	jobs := h.e.Jobs()
	late := jobs[len(jobs)-1]
	if late.State == domain.StateUnknown {
		t.Fatal("late batch was not prepared — legacy defect reproduced")
	}

	time.Sleep(150 * time.Millisecond)
	if peak.Load() > 2 {
		t.Errorf("pool bound violated: peak concurrency %d > 2", peak.Load())
	}
	if peak.Load() < 1 {
		t.Errorf("nothing ever ran (peak %d)", peak.Load())
	}

	close(gate)
	ok := waitFor(func() bool {
		s := h.e.Summary()
		return s.Running == 0 && s.Queued == 0 && s.Total == 5 && s.Done == 5
	}, 10*time.Second)
	close(stop)
	watch.Wait()
	if !ok {
		t.Fatalf("queue not drained: %+v", h.e.Summary())
	}
	for _, j := range h.e.Jobs() {
		if j.ID == late.ID && j.State != domain.StateDone {
			t.Errorf("late job never ran: %+v", j)
		}
	}
}

func TestPoolResolvedAtStartNotNew(t *testing.T) {
	// Regression found by the A/B benchmark harness (docs/PERF_AB_REPORT.md): production wiring
	// builds the engine in main.go BEFORE OnStartup loads the settings document, so resolving
	// the pool in New read an unloaded snapshot and silently shipped max(1, NumCPU/2) regardless
	// of the user's MaximumNumberOfSimultaneousConversions. The pool must be resolved when the
	// drain starts (the point legacy read it at: ConversionService ctor after SettingsService.Load).
	dir := t.TempDir()
	var inputs []string
	for i := 0; i < 6; i++ {
		p := filepath.Join(dir, fmt.Sprintf("p%d.wav", i))
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		inputs = append(inputs, p)
	}
	if runtime.NumCPU()/2 <= 1 {
		t.Skip("machine too small to distinguish pool=1 from the NumCPU/2 fallback")
	}
	st := domain.DefaultSettingsDocument()
	st.MaximumNumberOfSimultaneousConversions = 1 // the ONLY pool read allowed: settings, not cores
	pr := preset(domain.OutputMp3, domain.PostActionNone, "wav")
	pr.SplitFullName()
	pr.LowercaseInputTypes()
	st.Presets = []*domain.Preset{pr}

	var mu sync.Mutex
	held := (*domain.Settings)(nil) // what main.go's engine.New sees: settings not loaded yet
	src := &fakeSource{byExt: map[string]*behavior{}, byOT: map[domain.OutputType]*behavior{},
		store: map[string]converter.ProgressRecord{}}
	gate := make(chan struct{})
	src.defaultB = &behavior{name: "ffmpeg", outputFile: true, contents: []byte("o"), block: gate}
	e := New(Options{
		Settings:   func() *domain.Settings { mu.Lock(); defer mu.Unlock(); return held },
		Template:   &fakeTemplate{},
		Converters: src,
		Emitter:    &recorder{},
		Clock:      fixedClock{},
	})

	mu.Lock()
	held = st // OnStartup finished loading
	mu.Unlock()
	if _, err := e.EnqueueBatch(context.Background(), domain.EnqueueBatchRequest{
		PresetName: pr.FullName, FilePaths: inputs}); err != nil {
		t.Fatal(err)
	}
	e.Start(context.Background())
	if !waitFor(func() bool { return e.Summary().Running == 1 }, 3*time.Second) {
		t.Fatalf("first job never started: %+v", e.Summary())
	}
	time.Sleep(400 * time.Millisecond)
	if s := e.Summary(); s.Running != 1 || s.Queued != 5 {
		t.Fatalf("pool ignored the settings value (running=%d queued=%d, want 1/5 — NumCPU/2=%d shipped instead)",
			s.Running, s.Queued, runtime.NumCPU()/2)
	}
	close(gate)
	if !waitFor(func() bool { return e.Summary().Done == 6 }, 5*time.Second) {
		t.Fatalf("drain stuck: %+v", e.Summary())
	}
}

func TestCDFlagGateSerializes(t *testing.T) {
	dir := t.TempDir()
	in := filepath.Join(dir, "a.wav")
	_ = os.WriteFile(in, []byte("x"), 0o644)
	cda := filepath.Join(dir, "b.wav")
	_ = os.WriteFile(cda, []byte("x"), 0o644)

	st := domain.DefaultSettingsDocument()
	st.MaximumNumberOfSimultaneousConversions = 4
	st.Presets = []*domain.Preset{preset(domain.OutputMp3, domain.PostActionNone, "wav")}
	h := newHarness(t, st)
	gate := make(chan struct{})
	// Both jobs share one blocked behavior: if the CD flag gate were missing, job two would
	// start immediately (pool size 4). Staying Ready while job one runs IS the proof.
	h.src.defaultB = &behavior{name: "ffmpeg", outputFile: true, contents: []byte("o"), block: gate}
	// The template gate marks the FIRST file as living on a CD drive.
	h.tpl.onCDFor = map[string]bool{cda: true}

	h.e.EnqueueBatch(context.Background(), domain.EnqueueBatchRequest{PresetName: "To Mp3", FilePaths: []string{cda, in}})
	h.e.Start(context.Background())

	if !waitFor(func() bool { return h.e.Jobs()[0].State == domain.StateInProgress }, 3*time.Second) {
		t.Fatal("cda job never started")
	}
	if h.e.Jobs()[0].State != domain.StateInProgress {
		t.Fatalf("cda job %+v", h.e.Jobs()[0])
	}
	time.Sleep(120 * time.Millisecond)
	if h.e.Jobs()[1].State != domain.StateReady {
		t.Fatalf("non-CD job bypassed the flag gate: %+v", h.e.Jobs()[1])
	}
	close(gate)
	ok := waitFor(func() bool {
		s := h.e.Summary()
		return s.Done == 2 && s.Running == 0 && s.Queued == 0
	}, 5*time.Second)
	if !ok {
		t.Fatalf("gate never released: %+v", h.e.Jobs())
	}
}

func TestStartIdempotentAndSummary(t *testing.T) {
	dir := t.TempDir()
	in := filepath.Join(dir, "a.wav")
	_ = os.WriteFile(in, []byte("x"), 0o644)
	st := domain.DefaultSettingsDocument()
	st.Presets = []*domain.Preset{preset(domain.OutputMp3, domain.PostActionNone, "wav")}
	h := newHarness(t, st)
	h.src.defaultB = &behavior{name: "ffmpeg", outputFile: true, contents: []byte("o"),
		progress: []float64{0.4}}
	h.e.EnqueueBatch(context.Background(), domain.EnqueueBatchRequest{PresetName: "To Mp3", FilePaths: []string{in}})
	h.e.Start(context.Background())
	h.e.Start(context.Background()) // idempotent per process (docs/00 §4)
	ok := waitFor(func() bool { return h.e.Summary().Done == 1 }, 5*time.Second)
	if !ok {
		t.Fatalf("summary: %+v", h.e.Summary())
	}
	s := h.e.Summary()
	if s.Total != 1 || s.Queued != 0 || s.Running != 0 || s.Failed != 0 || !s.AllSucceed {
		t.Errorf("summary = %+v", s)
	}
	if s.TaskbarState != "none" { // Done-only queue reports none (domain.AggregateTaskbarState)
		t.Errorf("taskbar = %s", s.TaskbarState)
	}
	if s.MeanProgress != 1 {
		t.Errorf("mean = %v", s.MeanProgress)
	}
}

func TestProgressBatchingRace(t *testing.T) {
	// -race stress: 40 jobs, concurrent snapshots + flushes + queries.
	dir := t.TempDir()
	st := domain.DefaultSettingsDocument()
	st.MaximumNumberOfSimultaneousConversions = 4
	st.Presets = []*domain.Preset{preset(domain.OutputMp3, domain.PostActionNone, "wav")}
	h := newHarness(t, st)
	var inputs []string
	for i := 0; i < 40; i++ {
		p := filepath.Join(dir, fmt.Sprintf("r%02d.wav", i))
		_ = os.WriteFile(p, []byte("x"), 0o644)
		inputs = append(inputs, p)
	}
	h.src.defaultB = &behavior{name: "ffmpeg", outputFile: true, contents: []byte("o"),
		progress: []float64{0.1, 0.5, 0.9}, userStates: []string{"Conversion"}}
	h.e.Start(context.Background())
	h.e.EnqueueBatch(context.Background(), domain.EnqueueBatchRequest{PresetName: "To Mp3", FilePaths: inputs})

	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			for j := 0; j < 50; j++ {
				_ = h.e.Jobs()
			}
		}()
		go func() {
			defer wg.Done()
			for j := 0; j < 30; j++ {
				h.e.flushNow()
				time.Sleep(time.Millisecond)
			}
		}()
	}
	ok := waitFor(func() bool {
		s := h.e.Summary()
		return s.Done+s.Failed == 40
	}, 15*time.Second)
	if !ok {
		t.Fatalf("stress queue stuck: %+v", h.e.Summary())
	}
	wg.Wait()
	for _, j := range h.e.Jobs() {
		if j.State != domain.StateDone {
			t.Fatalf("job %+v", j)
		}
	}
}
