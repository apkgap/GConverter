package ipc

import (
	"sync"
	"testing"
	"time"

	"github.com/apkgap/gconverter/internal/domain"
)

type emitted struct {
	mu   sync.Mutex
	reqs []domain.EnqueueBatchRequest
}

func (e *emitted) add(r domain.EnqueueBatchRequest) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.reqs = append(e.reqs, r)
}

func (e *emitted) snapshot() []domain.EnqueueBatchRequest {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := make([]domain.EnqueueBatchRequest, len(e.reqs))
	copy(out, e.reqs)
	return out
}

func TestCoalescerMergesBurstIntoOneEnqueue(t *testing.T) {
	var got emitted
	c := NewCoalescer(60*time.Millisecond, 2*time.Second, got.add)
	defer c.Close()

	c.Add("Video/To Mp4", []string{"a.mp4", "b.mp4"})
	c.Add("Video/To Mp4", []string{"c.mp4"}) // slides the window, merges into the same batch
	<-time.After(150 * time.Millisecond)

	reqs := got.snapshot()
	if len(reqs) != 1 {
		t.Fatalf("burst must coalesce to ONE enqueue, got %d: %+v", len(reqs), reqs)
	}
	if reqs[0].PresetName != "Video/To Mp4" || len(reqs[0].FilePaths) != 3 {
		t.Fatalf("batch content wrong: %+v", reqs[0])
	}
	if reqs[0].BatchID == "" {
		t.Fatal("batch id must be assigned")
	}
}

func TestCoalescerSeparatesPresetsAndCaseSensitivity(t *testing.T) {
	var got emitted
	c := NewCoalescer(40*time.Millisecond, 2*time.Second, got.add)
	defer c.Close()

	c.Add("To Png", []string{"1.png"})
	c.Add("to png", []string{"2.png"}) // preset names are case-SENSITIVE (Settings.PresetByName)
	<-time.After(160 * time.Millisecond)

	reqs := got.snapshot()
	if len(reqs) != 2 {
		t.Fatalf("distinct preset spellings must not merge, got %+v", reqs)
	}
	if reqs[0].PresetName != "To Png" || reqs[1].PresetName != "to png" {
		t.Fatalf("order/content wrong: %+v", reqs)
	}
}

func TestCoalescerSlidingWindowHasAbsoluteCap(t *testing.T) {
	// Continuous arrivals keep sliding the 150 ms window; the absolute cap must still flush so a
	// 500-file split into dozens of launches makes progress.
	var got emitted
	c := NewCoalescer(50*time.Millisecond, 130*time.Millisecond, got.add)
	defer c.Close()

	start := time.Now()
	for i := 0; i < 8; i++ {
		c.Add("To Webp", []string{time.Now().String()})
		<-time.After(25 * time.Millisecond)
	}
	if time.Since(start) < 130*time.Millisecond {
		t.Fatalf("test pacing too fast to exercise the cap: %v", time.Since(start))
	}
	<-time.After(120 * time.Millisecond)
	reqs := got.snapshot()
	if len(reqs) < 2 {
		t.Fatalf("cap must force intermediate flushes, got %d", len(reqs))
	}
	total := 0
	for _, r := range reqs {
		total += len(r.FilePaths)
	}
	if total < 8 {
		t.Fatalf("lost batches: %d of 8", total)
	}
}

func TestCoalescerIgnoresEmptyTargets(t *testing.T) {
	var got emitted
	c := NewCoalescer(20*time.Millisecond, time.Second, got.add)
	defer c.Close()
	if c.Add("", []string{"a"}) {
		t.Fatal("empty preset must be ignored (no conversion intent)")
	}
	if c.Add("To Png", nil) {
		t.Fatal("empty path list must be ignored")
	}
	<-time.After(80 * time.Millisecond)
	if len(got.snapshot()) != 0 {
		t.Fatal("nothing should have been emitted")
	}
}

func TestCoalescerCloseFlushesPending(t *testing.T) {
	var got emitted
	c := NewCoalescer(time.Hour, time.Hour, got.add) // window that would never fire
	c.Add("To Flac", []string{"x.flac"})
	c.Close()
	reqs := got.snapshot()
	if len(reqs) != 1 || reqs[0].FilePaths[0] != "x.flac" {
		t.Fatalf("Close must flush pending work: %+v", reqs)
	}
	if c.Add("To Flac", []string{"y.flac"}) {
		t.Fatal("Add after Close must be rejected")
	}
	<-time.After(30 * time.Millisecond)
	if len(got.snapshot()) != 1 {
		t.Fatal("no emission after Close")
	}
}

func TestCoalescerConcurrentAddsRaceClean(t *testing.T) {
	var got emitted
	c := NewCoalescer(5*time.Millisecond, time.Second, got.add)
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			for i := 0; i < 25; i++ {
				c.Add("To Ogg", []string{"f"})
			}
		}(g)
	}
	wg.Wait()
	c.Close()

	total := 0
	for _, r := range got.snapshot() {
		total += len(r.FilePaths)
	}
	if total != 8*25 {
		t.Fatalf("dropped paths under concurrency: %d", total)
	}
}

func TestBatchIDsUnique(t *testing.T) {
	seen := map[string]bool{}
	for i := 0; i < 500; i++ {
		id := randomBatchID()
		if seen[id] {
			t.Fatalf("duplicate batch id %s", id)
		}
		seen[id] = true
	}
}
