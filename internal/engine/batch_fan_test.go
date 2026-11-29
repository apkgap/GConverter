package engine

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime/debug"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/apkgap/gconverter/internal/converter"
	"github.com/apkgap/gconverter/internal/domain"
)

// B1 engine-side tests: grouping, slot accounting, cancel semantics, fallback surfacing and
// the kill switch; plus the B2 GC boost lifecycle.

type batchHarness struct {
	e   *Engine
	st  *domain.Settings
	src *fakeSource
	tpl *fakeTemplate
}

func newBatchHarness(t *testing.T, st *domain.Settings, maxFiles int, disabled bool) *batchHarness {
	t.Helper()
	for _, p := range st.Presets {
		p.SplitFullName()
		p.LowercaseInputTypes()
	}
	h := &batchHarness{st: st, tpl: &fakeTemplate{}, src: &fakeSource{
		byExt: map[string]*behavior{}, byOT: map[domain.OutputType]*behavior{},
		store: map[string]converter.ProgressRecord{},
	}}
	h.e = New(Options{
		Settings:       func() *domain.Settings { return h.st },
		Template:       h.tpl,
		Converters:     h.src,
		Emitter:        &recorder{},
		ArchiveFolderName: func() string { return DefaultArchiveFolderName },
		Clock:          fixedClock{},
		BatchMaxFiles:  maxFiles,
		BatchFanDisabled: disabled,
	})
	return h
}

func writeInputs(t *testing.T, dir string, n int, ext string) []string {
	t.Helper()
	var out []string
	for i := 0; i < n; i++ {
		p := filepath.Join(dir, fmt.Sprintf("in%02d.%s", i, ext))
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		out = append(out, p)
	}
	return out
}

func TestBatchFanGroupsSameKey(t *testing.T) {
	dir := t.TempDir()
	st := domain.DefaultSettingsDocument()
	st.MaximumNumberOfSimultaneousConversions = 1 // free==1: the whole queue joins ONE group
	st.Presets = []*domain.Preset{preset(domain.OutputWebp, domain.PostActionNone, "png")}
	h := newBatchHarness(t, st, 0, false)

	var groupSize int
	var mu sync.Mutex
	h.src.defaultB = &behavior{name: "image", outputFile: true, contents: []byte("W"), batchKey: "k1",
		batchFunc: func(ctx context.Context, items []converter.BatchItem,
			onDone func(converter.BatchItem, error)) error {
			mu.Lock()
			groupSize = len(items)
			mu.Unlock()
			for _, it := range items {
				_ = os.WriteFile(it.OutputPath, []byte("W"), 0o644)
				onDone(it, nil)
			}
			return nil
		}}

	inputs := writeInputs(t, dir, 6, "png")
	if _, err := h.e.EnqueueBatch(context.Background(), domain.EnqueueBatchRequest{
		PresetName: "To Webp", FilePaths: inputs}); err != nil {
		t.Fatal(err)
	}
	h.e.Start(context.Background())
	if !waitFor(func() bool { return h.e.Summary().Done == 6 }, 5*time.Second) {
		t.Fatalf("groups never completed: %+v", h.e.Summary())
	}
	if got := h.src.defaultB.batchCalls.Load(); got != 1 {
		t.Fatalf("expected ONE batch run for 6 same-key jobs, got %d", got)
	}
	mu.Lock()
	defer mu.Unlock()
	if groupSize != 6 {
		t.Fatalf("group size %d want 6", groupSize)
	}
	for _, j := range h.e.Jobs() {
		if j.State != domain.StateDone {
			t.Fatalf("job %+v", j)
		}
	}
}

func TestBatchFanChunkedByMaxFiles(t *testing.T) {
	dir := t.TempDir()
	st := domain.DefaultSettingsDocument()
	st.MaximumNumberOfSimultaneousConversions = 2 // two lanes; group cap 2 → 3 groups + one single
	st.Presets = []*domain.Preset{preset(domain.OutputWebp, domain.PostActionNone, "png")}
	h := newBatchHarness(t, st, 2, false)
	h.src.defaultB = &behavior{name: "image", outputFile: true, contents: []byte("W"), batchKey: "k1"}

	inputs := writeInputs(t, dir, 7, "png")
	if _, err := h.e.EnqueueBatch(context.Background(), domain.EnqueueBatchRequest{
		PresetName: "To Webp", FilePaths: inputs}); err != nil {
		t.Fatal(err)
	}
	h.e.Start(context.Background())
	if !waitFor(func() bool { return h.e.Summary().Done == 7 }, 5*time.Second) {
		t.Fatalf("never done: %+v", h.e.Summary())
	}
	// 7 jobs with a 2-job group cap: three groups of two + one single on the classic path.
	if got := h.src.defaultB.batchCalls.Load(); got != 3 {
		t.Fatalf("batch calls %d want 3", got)
	}
}

func TestBatchFanGroupUsesOneSlot(t *testing.T) {
	dir := t.TempDir()
	st := domain.DefaultSettingsDocument()
	st.MaximumNumberOfSimultaneousConversions = 1 // pool = 1: a batch group must not starve on size
	st.Presets = []*domain.Preset{preset(domain.OutputWebp, domain.PostActionNone, "png", "jpg")}
	h := newBatchHarness(t, st, 25, false)
	gate := make(chan struct{})
	seen := make(chan struct{}, 4)
	h.src.byExt["png"] = &behavior{name: "image", outputFile: true, contents: []byte("P"), batchKey: "kA",
		batchFunc: func(ctx context.Context, items []converter.BatchItem,
			onDone func(converter.BatchItem, error)) error {
			seen <- struct{}{}
			select {
			case <-gate:
			case <-ctx.Done():
			}
			for _, it := range items {
				_ = os.WriteFile(it.OutputPath, []byte("P"), 0o644)
				onDone(it, nil)
			}
			return nil
		}}
	h.src.byExt["jpg"] = &behavior{name: "image", outputFile: true, contents: []byte("J"), batchKey: "kB"}

	var inputs []string
	for i := 0; i < 3; i++ {
		inputs = append(inputs, writeInputs(t, dir, 1, "png")...)
		inputs = append(inputs, writeInputs(t, dir, 1, "jpg")...)
	}
	// rename the pngs/jpgs are per index; inputs alternate png,jpg...
	if _, err := h.e.EnqueueBatch(context.Background(), domain.EnqueueBatchRequest{
		PresetName: "To Webp", FilePaths: inputs}); err != nil {
		t.Fatal(err)
	}
	h.e.Start(context.Background())
	<-seen // the kA group is live (one slot, two members)
	time.Sleep(150 * time.Millisecond)
	if s := h.e.Summary(); s.Done != 0 {
		t.Fatalf("work leaked past the single slot: %+v", s)
	}
	if n := h.src.byExt["jpg"].batchCalls.Load(); n != 0 {
		t.Fatalf("kB group started while the only slot was busy with kA")
	}
	close(gate)
	if !waitFor(func() bool { return h.e.Summary().Done == 6 }, 5*time.Second) {
		t.Fatalf("never drained: %+v", h.e.Summary())
	}
	if n := h.src.byExt["png"].batchCalls.Load(); n != 1 {
		t.Fatalf("kA batch calls %d want 1", n)
	}
	if n := h.src.byExt["jpg"].batchCalls.Load(); n != 1 {
		t.Fatalf("kB batch calls %d want 1", n)
	}
}

func TestBatchCancelKillsGroupAndCleansPartials(t *testing.T) {
	dir := t.TempDir()
	st := domain.DefaultSettingsDocument()
	st.MaximumNumberOfSimultaneousConversions = 1 // single lane → all four jobs in ONE group
	st.Presets = []*domain.Preset{preset(domain.OutputWebp, domain.PostActionNone, "png")}
	h := newBatchHarness(t, st, 25, false)

	inFlight := make(chan struct{}, 1)
	h.src.defaultB = &behavior{name: "image", batchKey: "k1",
		batchFunc: func(ctx context.Context, items []converter.BatchItem,
			onDone func(converter.BatchItem, error)) error {
			// item 0 finishes, item 1 has a partial file, 2..3 never started.
			_ = os.WriteFile(items[0].OutputPath, []byte("DONE"), 0o644)
			onDone(items[0], nil)
			_ = os.WriteFile(items[1].OutputPath, []byte("PARTIAL"), 0o644)
			inFlight <- struct{}{}
			<-ctx.Done()
			for _, it := range items[1:] {
				onDone(it, converter.ErrJobCanceled)
			}
			return nil
		}}

	inputs := writeInputs(t, dir, 4, "png")
	ids, err := h.e.EnqueueBatch(context.Background(), domain.EnqueueBatchRequest{
		PresetName: "To Webp", FilePaths: inputs})
	if err != nil {
		t.Fatal(err)
	}
	h.e.Start(context.Background())
	<-inFlight
	if !waitFor(func() bool { return h.e.Summary().Running == 4 }, 3*time.Second) {
		t.Fatalf("group members never all went InProgress: %+v", h.e.Summary())
	}
	if !h.e.CancelJob(ids[2]) {
		t.Fatal("CancelJob refused on a running group member")
	}
	if !waitFor(func() bool { return h.e.Summary().Done+h.e.Summary().Failed == 4 }, 5*time.Second) {
		t.Fatalf("group never terminated after cancel: %+v", h.e.Summary())
	}
	jobs := map[string]domain.JobDTO{}
	for _, j := range h.e.Jobs() {
		jobs[j.ID] = j
	}
	if jobs[ids[0]].State != domain.StateDone {
		t.Fatalf("completed member must stay Done: %+v", jobs[ids[0]])
	}
	for _, id := range ids[1:] {
		j := jobs[id]
		if j.State != domain.StateFailed || j.ErrorMessage != "Canceled." {
			t.Fatalf("running member %s = %+v, want Failed Canceled.", id, j)
		}
	}
	// Partial output cleanup: job1's PARTIAL file must be gone, job0's DONE file must stay.
	out0 := expectedOut(t, h, ids[0])
	if _, err := os.Stat(out0); err != nil {
		t.Fatalf("done member output removed by mistake: %v", err)
	}
	out1 := expectedOut(t, h, ids[1])
	if _, err := os.Stat(out1); err == nil {
		t.Fatal("partial output survived the cancel cleanup")
	}
	if h.src.defaultB.started.Load() {
		t.Fatal("no single-file Convert may run for grouped jobs")
	}
}

func expectedOut(t *testing.T, h *batchHarness, id string) string {
	t.Helper()
	for _, j := range h.e.Jobs() {
		if j.ID == id {
			return j.OutputPath
		}
	}
	t.Fatalf("job %s not found", id)
	return ""
}

func TestBatchItemErrorSurfacesVerbatim(t *testing.T) {
	dir := t.TempDir()
	st := domain.DefaultSettingsDocument()
	st.MaximumNumberOfSimultaneousConversions = 1 // lane forces both jobs into one group
	st.Presets = []*domain.Preset{preset(domain.OutputWebp, domain.PostActionNone, "png")}
	h := newBatchHarness(t, st, 25, false)
	h.src.defaultB = &behavior{name: "image", batchKey: "k1",
		batchFunc: func(ctx context.Context, items []converter.BatchItem,
			onDone func(converter.BatchItem, error)) error {
			for i, it := range items {
				if i == 0 {
					onDone(it, errors.New("legacy-shaped ffmpeg error line"))
					continue
				}
				_ = os.WriteFile(it.OutputPath, []byte("W"), 0o644)
				onDone(it, nil)
			}
			return nil
		}}
	inputs := writeInputs(t, dir, 2, "png")
	ids, err := h.e.EnqueueBatch(context.Background(), domain.EnqueueBatchRequest{
		PresetName: "To Webp", FilePaths: inputs})
	if err != nil {
		t.Fatal(err)
	}
	h.e.Start(context.Background())
	if !waitFor(func() bool { s := h.e.Summary(); return s.Done+s.Failed == 2 }, 5*time.Second) {
		t.Fatal("group never finished")
	}
	for _, j := range h.e.Jobs() {
		if j.ID == ids[0] {
			if j.State != domain.StateFailed || j.ErrorMessage != "legacy-shaped ffmpeg error line" {
				t.Fatalf("item error not surfaced verbatim: %+v", j)
			}
		}
	}
}

func TestBatchFanBalancesAcrossSlots(t *testing.T) {
	// Regression for the measured pool=2 starvation bug: a greedy full-cap group must NOT
	// swallow the whole queue and leave lane #2 idle — the group size is balanced (ceil)
	// across the free slots, so 24 jobs on 2 lanes form two 12-job groups, not one 24-group.
	dir := t.TempDir()
	st := domain.DefaultSettingsDocument()
	st.MaximumNumberOfSimultaneousConversions = 2
	st.Presets = []*domain.Preset{preset(domain.OutputWebp, domain.PostActionNone, "png")}
	h := newBatchHarness(t, st, 25, false)
	var sizes []int
	var mu sync.Mutex
	var count atomic.Int32
	second := make(chan struct{})
	h.src.defaultB = &behavior{name: "image", outputFile: true, contents: []byte("W"), batchKey: "k1",
		batchFunc: func(ctx context.Context, items []converter.BatchItem,
			onDone func(converter.BatchItem, error)) error {
			mu.Lock()
			sizes = append(sizes, len(items))
			mu.Unlock()
			if count.Add(1) == 2 {
				close(second) // the other lane started — deterministic overlap
			} else {
				select {
				case <-second:
				case <-time.After(3 * time.Second):
				}
			}
			for _, it := range items {
				_ = os.WriteFile(it.OutputPath, []byte("W"), 0o644)
				onDone(it, nil)
			}
			return nil
		}}
	inputs := writeInputs(t, dir, 24, "png")
	if _, err := h.e.EnqueueBatch(context.Background(), domain.EnqueueBatchRequest{
		PresetName: "To Webp", FilePaths: inputs}); err != nil {
		t.Fatal(err)
	}
	h.e.Start(context.Background())
	if !waitFor(func() bool { return h.e.Summary().Done == 24 }, 5*time.Second) {
		t.Fatalf("drain stuck: %+v", h.e.Summary())
	}
	mu.Lock()
	defer mu.Unlock()
	if len(sizes) != 2 || sizes[0] != 12 || sizes[1] != 12 {
		t.Fatalf("groups not balanced across the two lanes: %v (want [12 12])", sizes)
	}
}

func TestBatchFanDisabledKeepsClassicPath(t *testing.T) {
	dir := t.TempDir()
	st := domain.DefaultSettingsDocument()
	st.MaximumNumberOfSimultaneousConversions = 2
	st.Presets = []*domain.Preset{preset(domain.OutputWebp, domain.PostActionNone, "png")}
	h := newBatchHarness(t, st, 25, true) // BatchFanDisabled
	h.src.defaultB = &behavior{name: "image", outputFile: true, contents: []byte("W"), batchKey: "k1"}
	inputs := writeInputs(t, dir, 4, "png")
	if _, err := h.e.EnqueueBatch(context.Background(), domain.EnqueueBatchRequest{
		PresetName: "To Webp", FilePaths: inputs}); err != nil {
		t.Fatal(err)
	}
	h.e.Start(context.Background())
	if !waitFor(func() bool { return h.e.Summary().Done == 4 }, 5*time.Second) {
		t.Fatal("classic path broken")
	}
	if n := h.src.defaultB.batchCalls.Load(); n != 0 {
		t.Fatalf("batch ran despite the kill switch: %d calls", n)
	}
	if !h.src.defaultB.started.Load() {
		t.Fatal("single path must be used when batching is off")
	}
}

func TestGCBoostOnLargeBatch(t *testing.T) {
	defer debug.SetGCPercent(100) // global-state safety net
	dir := t.TempDir()
	st := domain.DefaultSettingsDocument()
	st.MaximumNumberOfSimultaneousConversions = 8
	st.Presets = []*domain.Preset{preset(domain.OutputMp3, domain.PostActionNone, "wav")}
	h := newBatchHarness(t, st, 25, false)
	h.src.defaultB = &behavior{name: "ffmpeg", outputFile: true, contents: []byte("o")}

	inputs := writeInputs(t, dir, 120, "wav")
	if _, err := h.e.EnqueueBatch(context.Background(), domain.EnqueueBatchRequest{
		PresetName: "To Mp3", FilePaths: inputs}); err != nil {
		t.Fatal(err)
	}
	if !h.e.GCBoosted() {
		t.Fatal("120 queued jobs must raise the GC headroom (B2)")
	}
	h.e.Start(context.Background())
	if !waitFor(func() bool { return h.e.Summary().Done == 120 }, 20*time.Second) {
		t.Fatalf("queue stuck: %+v", h.e.Summary())
	}
	if h.e.GCBoosted() {
		t.Fatal("GC boost must revert once the queue drains (B2)")
	}
}

func TestGCBoostSmallQueueUnchanged(t *testing.T) {
	dir := t.TempDir()
	st := domain.DefaultSettingsDocument()
	st.Presets = []*domain.Preset{preset(domain.OutputMp3, domain.PostActionNone, "wav")}
	h := newBatchHarness(t, st, 25, false)
	h.src.defaultB = &behavior{name: "ffmpeg", outputFile: true, contents: []byte("o")}
	inputs := writeInputs(t, dir, 10, "wav")
	if _, err := h.e.EnqueueBatch(context.Background(), domain.EnqueueBatchRequest{
		PresetName: "To Mp3", FilePaths: inputs}); err != nil {
		t.Fatal(err)
	}
	if h.e.GCBoosted() {
		t.Fatal("small queues (<100) must not touch the GC")
	}
	h.e.Start(context.Background())
	if !waitFor(func() bool { return h.e.Summary().Done == 10 }, 10*time.Second) {
		t.Fatal("drain stuck")
	}
}
