package converter

import (
	"context"
	"math/rand"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/apkgap/gconverter/internal/domain"
)

// B3 unit tests for the batch progress mapper + chunk output observer + poller wiring.
// All of this is ffmpeg-free: the mapper is a pure function of injected times, the observer
// works on plain temp files (AVIF verification = byte header, so fixtures are cheap), and
// the poller is exercised through the Registry snapshot seam.

// avifHeader builds a minimal byte sequence batchOutputVerified accepts as AVIF.
func avifHeader() []byte {
	hdr := append([]byte{0, 0, 0, 24}, []byte("ftypavif")...)
	return append(hdr, make([]byte, 12)...)
}

// ---- mapper: monotonicity + bounds ----------------------------------------------------------

func TestBatchProgressMapperMonotonicAndBounded(t *testing.T) {
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	m := newBatchProgressMapper(10, batchTauSeed(false))
	m.startChunk(10, t0)

	prev := -1.0
	rnd := rand.New(rand.NewSource(7))
	at := t0
	// Randomized-but-deterministic stream: ticks, completions, chunk end.
	for i := 0; i < 400; i++ {
		at = at.Add(time.Duration(rnd.Intn(120)+5) * time.Millisecond)
		if rnd.Intn(10) == 0 && i < 380 {
			m.noteCompletion(at)
		}
		v := m.value(at)
		if v < prev {
			t.Fatalf("value decreased at step %d: %v -> %v", i, prev, v)
		}
		if v < batchProgressFloor || v >= 1 {
			t.Fatalf("value out of [floor,1) at step %d: %v", i, v)
		}
		prev = v
	}
	v := m.finishChunk(10, at.Add(50*time.Millisecond))
	if v < prev || v >= 1 {
		t.Fatalf("chunk end must lift (or hold) the floor below 1: %v after %v", v, prev)
	}
}

func TestBatchProgressMapperNeverHundredUntilFinalize(t *testing.T) {
	t0 := time.Now()
	m := newBatchProgressMapper(4, batchTauSeed(false))
	m.startChunk(4, t0)
	// Every single output verified mid-run, then time races far ahead: still < 1.
	for i := 0; i < 4; i++ {
		m.noteCompletion(t0.Add(time.Duration(i+1) * 80 * time.Millisecond))
	}
	v := m.value(t0.Add(time.Hour))
	if v >= 1 {
		t.Fatalf("in-flight batch read 100%%: %v", v)
	}
	if v < 0.98 {
		t.Fatalf("converged value should sit just under the ceil, got %v", v)
	}
	// Chunk finalize (the terminal verdict path) — still below 1: only the ENGINE's
	// onConversionSucceed writes exactly 1.0.
	v = m.finishChunk(4, t0.Add(time.Hour))
	if v >= 1 {
		t.Fatalf("value after full chunk must stay < 1 (engine owns 100%%): %v", v)
	}
	if d := batchProgressCeil - v; d > 1e-6 || v > batchProgressCeil {
		t.Fatalf("fully finished in-flight value should sit at the ceiling, got %v want ≈%v", v, batchProgressCeil)
	}
}

// ---- mapper: completion transitions ----------------------------------------------------------

func TestBatchProgressMapperCompletionLiftsRemainingFloor(t *testing.T) {
	t0 := time.Now()
	m := newBatchProgressMapper(10, batchTauSeed(false)) // tau 0.15s
	m.startChunk(5, t0)

	// Early in the chunk (before the time ramp overtakes the step model) a verified output
	// strictly lifts the shared value at the SAME timestamp: (k + 0) > (k − 1 + 0.9).
	before := m.value(t0.Add(150 * time.Millisecond)) // step = k + min(0.9, dt/tau) = 0 + 0.9
	m.noteCompletion(t0.Add(150 * time.Millisecond))
	after := m.value(t0.Add(150 * time.Millisecond))
	if phiR := m.phi(t0.Add(150 * time.Millisecond)); phiR > float64(m.done+m.k)/float64(m.total) {
		t.Logf("ramp term dominates at this point (φ_r=%.3f): completion lift is via the ramp — %v -> %v",
			phiR, before, after)
	}
	if after < before {
		t.Fatalf("completion must never lower the floor: %v -> %v", before, after)
	}
	if m.k != 1 {
		t.Fatalf("completion not counted: k=%d", m.k)
	}

	// The chunk-boundary transition is the guaranteed strict lift of the remaining items:
	// finishChunk folds the exact (done+n)/total share in, which the sub-1 ramp never reached.
	end := m.finishChunk(5, t0.Add(200*time.Millisecond))
	if end <= before {
		t.Fatalf("chunk end must strictly lift the floor above the mid-ramp value: %v -> %v", before, end)
	}
}

// ---- mapper: division across varying chunk sizes ---------------------------------------------

func TestBatchProgressMapperChunksOfVariousSizes(t *testing.T) {
	t0 := time.Now()
	m := newBatchProgressMapper(7, batchTauSeed(false))

	var seq []float64
	runChunk := func(n int, dur time.Duration) {
		m.startChunk(n, t0)
		seq = append(seq, m.value(t0)) // baseline at chunk start
		t0 = t0.Add(dur)
		seq = append(seq, m.value(t0.Add(-dur/2))) // mid-chunk glide
		seq = append(seq, m.finishChunk(n, t0))    // chunk boundary
	}
	runChunk(3, 2*time.Second)
	runChunk(3, 300*time.Millisecond)
	runChunk(1, 90*time.Millisecond)

	// Monotonic across the whole sequence.
	for i := 1; i < len(seq); i++ {
		if seq[i] < seq[i-1] {
			t.Fatalf("sequence not monotonic at %d: %v", i, seq)
		}
	}
	// Chunk boundaries land exactly on done/total (glide converged by the boundary emit).
	want := []float64{3.0 / 7, 6.0 / 7, 7.0 / 7}
	for i, w := range want {
		got := (seq[2+3*i] - batchProgressFloor) / (batchProgressCeil - batchProgressFloor)
		if i == len(want)-1 {
			// The very last chunk saturates the guard below 1, not exactly 1.
			if got < 0.9999 || got >= 1 {
				t.Fatalf("final chunk fraction = %v, want just-under-1", got)
			}
			continue
		}
		if diff := got - w; diff > 1e-9 || diff < -1e-9 {
			t.Fatalf("chunk %d boundary fraction = %.6f, want %.6f (seq %v)", i, got, w, seq)
		}
	}
	// Mid-chunk values move: the slow first chunk must have advanced past its start.
	if seq[1] <= seq[0] {
		t.Fatalf("mid-chunk glide did not advance the bar: %v -> %v", seq[0], seq[1])
	}
	for _, v := range seq {
		if v >= 1 || v < batchProgressFloor {
			t.Fatalf("value out of bounds: %v", v)
		}
	}
}

func TestBatchProgressMapperNoBackwardClock(t *testing.T) {
	// A monotonic-clock hiccup (or duplicate emits) must never lower the emitted value.
	t0 := time.Now()
	m := newBatchProgressMapper(6, batchTauSeed(false))
	m.startChunk(6, t0)
	high := m.value(t0.Add(10 * time.Second))
	low := m.value(t0) // clock goes back
	if low != high {
		t.Fatalf("value decreased on backward timestamp: %v after %v", low, high)
	}
}

// ---- observer: exists + size-stable + verified ------------------------------------------------

func TestBatchOutputObserverStabilityAndVerify(t *testing.T) {
	dir := t.TempDir()
	good := filepath.Join(dir, "a.avif")
	grower := filepath.Join(dir, "b.avif")
	empty := filepath.Join(dir, "c.avif")
	junk := filepath.Join(dir, "d.avif")

	write := func(p string, data []byte) {
		if err := os.WriteFile(p, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(good, avifHeader())
	write(grower, avifHeader()[:8]) // partial, grows before the next poll
	write(empty, nil)
	write(junk, []byte("0123456789abcdef0123456789abcdef")) // stable but not a valid AVIF

	obs := newBatchOutputObserver([]string{good, grower, empty, junk}, domain.OutputAvif)
	if n := obs.poll(); n != 0 {
		t.Fatalf("first observation must only record sizes, counted %d", n)
	}
	write(grower, avifHeader()) // size changed between polls → not finished this poll
	if n := obs.poll(); n != 1 {
		t.Fatalf("second poll: want only %s finished, got %d", filepath.Base(good), n)
	}
	if n := obs.poll(); n != 1 {
		t.Fatalf("grown file must count once stable+verified, got %d", n)
	}
	// empty never counts, junk is stable but fails the verify gate, finished files count once.
	if n := obs.poll(); n != 0 {
		t.Fatalf("files must be counted exactly once, got %d", n)
	}
}

// ---- poller wiring: cancel mid-chunk keeps the last floor ------------------------------------

func TestWatchBatchChunkCancelKeepsLastFloor(t *testing.T) {
	reg := NewRegistry(RegistryOptions{})
	c := &imageConverter{reg: reg, outputType: domain.OutputWebp}

	ids := []string{"wp-a", "wp-b", "wp-c"}
	for _, id := range ids {
		reg.setProgress(id, batchProgressFloor) // staging floor
	}
	m := newBatchProgressMapper(len(ids), batchTauSeed(false))
	m.startChunk(len(ids), time.Now())

	// A live poller with no outputs yet: values must climb off the floor on the 80 ms ticks.
	stop := c.watchBatchChunk(context.Background(), m, []string{"no1.webp", "no2.webp", "no3.webp"}, ids)
	deadline := time.Now().Add(3 * time.Second)
	moved := func() bool {
		rec, ok := reg.Snapshot(ids[0])
		return ok && rec.Progress > batchProgressFloor+1e-9
	}
	for time.Now().Before(deadline) && !moved() {
		time.Sleep(20 * time.Millisecond)
	}
	if !moved() {
		t.Fatal("poller never advanced the shared value above the staging floor")
	}

	ctx, cancel := context.WithCancel(context.Background())
	stop() // join the first poller, then run one under a canceled context
	c.watchBatchChunk(ctx, m, nil, ids)
	cancel()
	time.Sleep(200 * time.Millisecond) // past several 80 ms ticks
	// With ctx already done the poller must exit WITHOUT writing: every item keeps its
	// last floor, and nothing may reach 1.
	rec, ok := reg.Snapshot(ids[0])
	if !ok {
		t.Fatal("snapshot vanished")
	}
	settled := rec.Progress
	if settled >= 1 {
		t.Fatalf("canceled item must never show 100%%: %v", settled)
	}
	second := c.watchBatchChunk(ctx, m, nil, ids)
	second()
	for _, id := range ids {
		r2, _ := reg.Snapshot(id)
		if r2.Progress != settled {
			t.Fatalf("canceled poller moved progress: %v -> %v", settled, r2.Progress)
		}
	}
}

// ---- full batch path: pre-canceled ctx never fakes completion ---------------------------------

func TestConvertBatchCanceledBeforeRunKeepsFloors(t *testing.T) {
	// No encoding happens: a canceled context makes the staging loop report every item
	// ErrJobCanceled before any output work; no item may ever be published at 100%.
	dir := t.TempDir()
	reg := NewRegistry(RegistryOptions{})
	if _, err := reg.ensureFFmpeg(); err != nil {
		t.Skip("ffmpeg not resolvable on this machine")
	}
	preset := &domain.Preset{Settings: map[string]string{domain.SettingImageQuality: "40"}}
	webp, _ := reg.ConverterFor(&domain.Preset{OutputType: domain.OutputWebp,
		Settings: map[string]string{domain.SettingImageQuality: "40"}}, filepath.Join(dir, "a.png"))
	bc := webp.(BatchConverter)

	var items []BatchItem
	for i := 0; i < 3; i++ {
		in := filepath.Join(dir, "img.png")
		items = append(items, BatchItem{
			Job: &domain.Job{ID: filepath.Base(in) + string(rune('0'+i)),
				Preset:      preset,
				OutputPaths: []string{filepath.Join(dir, "out.webp")}},
			InputPath:  in,
			OutputPath: filepath.Join(dir, "out.webp"),
		})
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	got := map[string]error{}
	if err := bc.ConvertBatch(ctx, items, func(it BatchItem, err error) { got[it.Job.ID] = err }); err != nil && err != context.Canceled {
		t.Fatalf("ConvertBatch: %v", err)
	}
	if len(got) != len(items) {
		t.Fatalf("every item must report exactly once: %d/%d", len(got), len(items))
	}
	for _, it := range items {
		if err := got[it.Job.ID]; err != ErrJobCanceled {
			t.Fatalf("pre-canceled item must report ErrJobCanceled, got %v", err)
		}
		if rec, ok := reg.Snapshot(it.Job.ID); ok && rec.Progress >= 1 {
			t.Fatalf("canceled item published 100%%: %v", rec.Progress)
		}
	}
}
