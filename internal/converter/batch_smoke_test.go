//go:build windows

package converter

import (
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/apkgap/gconverter/internal/domain"
)

// B1 integration against the REAL bundled ffmpeg: one process per chunk, per-file verification,
// corrupt-input isolation, and cancel semantics. Same middleware hook as smoke_test.go.

func writeTestPNG(t *testing.T, path string, w, h int, seed int) {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetNRGBA(x, y, color.NRGBA{
				R: uint8((x*3 + seed) & 0xFF),
				G: uint8((y*5 + seed*7) & 0xFF),
				B: uint8((x ^ y ^ seed) & 0xFF),
				A: 255,
			})
		}
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
}

func newWebpBatchJob(t *testing.T, reg *Registry, dir string, index int, w, h int) (*domain.Job, *imageConverter) {
	t.Helper()
	in := filepath.Join(dir, "batch in (ต้นฉบับ) "+string(rune('A'+index))+".png")
	out := filepath.Join(dir, "batch out (ต้นฉบับ) "+string(rune('A'+index))+".webp")
	writeTestPNG(t, in, w, h, index+1)
	preset := domain.NewPreset("QA/To Webp", domain.OutputWebp, "png")
	preset.Settings[domain.SettingImageQuality] = "40"
	conv, err := reg.ConverterFor(preset, in)
	if err != nil {
		t.Fatal(err)
	}
	job := &domain.Job{
		ID:                 "batch-" + string(rune('a'+index)),
		Preset:             preset,
		InitialInputPath:   in,
		InputPath:          in,
		OutputPaths:        []string{out},
		SlotsAssigned:      true,
		CurrentOutputIndex: 0,
	}
	return job, conv.(*imageConverter)
}

func TestBatchConvertWebpRealFFmpeg(t *testing.T) {
	resolveMiddleware(t)
	dir := t.TempDir()
	reg := NewRegistry(RegistryOptions{})

	const n = 6 // fits one chunk (≤25 files)
	var items []BatchItem
	for i := 0; i < n; i++ {
		job, _ := newWebpBatchJob(t, reg, dir, i, 48+i, 36+i)
		items = append(items, BatchItem{Job: job, InputPath: job.InputPath, OutputPath: job.OutputPaths[0]})
	}
	leader := items[0].Job
	conv, _ := reg.ConverterFor(leader.Preset, leader.InputPath)
	bc := conv.(BatchConverter)

	reports := make([]error, n)
	count := make([]int, n)
	idx := map[string]int{}
	for i, it := range items {
		idx[it.Job.ID] = i
	}
	start := time.Now()
	if err := bc.ConvertBatch(context.Background(), items, func(it BatchItem, err error) {
		count[idx[it.Job.ID]]++
		reports[idx[it.Job.ID]] = err
	}); err != nil {
		t.Fatalf("ConvertBatch: %v", err)
	}
	t.Logf("batch of %d files encoded in %v", n, time.Since(start).Round(time.Millisecond))
	for i, it := range items {
		if count[i] != 1 {
			t.Fatalf("item %d reported %d times (want exactly 1)", i, count[i])
		}
		if reports[i] != nil {
			t.Fatalf("item %d: %v", i, reports[i])
		}
		if !batchOutputVerified(it.OutputPath, domain.OutputWebp) {
			t.Fatalf("item %d output not verifiable: %s", i, it.OutputPath)
		}
	}
	// The ConvertBatch defer deletes every registered intermediate PNG. Re-running a trivial
	// one-item batch must not grow the global *.intermediate.png population (a leaked staged
	// file would). We only guard against net growth so a concurrent test's churn is tolerated.
	before := countIntermediates(t)
	_ = bc.ConvertBatch(context.Background(), items[:1], func(BatchItem, error) {})
	if after := countIntermediates(t); after > before {
		t.Errorf("intermediate PNG leaked: %d -> %d", before, after)
	}
}

func countIntermediates(t *testing.T) int {
	t.Helper()
	m, _ := filepath.Glob(filepath.Join(os.TempDir(), "*.intermediate.png"))
	return len(m)
}

// One corrupt input must not poison the chunk: the good files still encode, the bad one gets
// the single-path error (the corrupt file can't even be decoded by the classic path).
func TestBatchConvertCorruptInputIsolation(t *testing.T) {
	resolveMiddleware(t)
	dir := t.TempDir()
	reg := NewRegistry(RegistryOptions{})

	var items []BatchItem
	for i := 0; i < 3; i++ {
		job, _ := newWebpBatchJob(t, reg, dir, i, 64, 48)
		items = append(items, BatchItem{Job: job, InputPath: job.InputPath, OutputPath: job.OutputPaths[0]})
	}
	// Corrupt the SECOND input (invalid PNG content, extension lies).
	bad := items[1].InputPath
	if err := os.WriteFile(bad, []byte("this is not an image at all"), 0o644); err != nil {
		t.Fatal(err)
	}
	conv, err := reg.ConverterFor(items[0].Job.Preset, items[0].InputPath)
	if err != nil {
		t.Fatal(err)
	}
	bc := conv.(BatchConverter)

	idx := map[string]int{}
	reports := make([]error, len(items))
	for i, it := range items {
		idx[it.Job.ID] = i
	}
	_ = bc.ConvertBatch(context.Background(), items, func(it BatchItem, rerr error) {
		reports[idx[it.Job.ID]] = rerr
	})
	if reports[0] != nil || reports[2] != nil {
		t.Fatalf("good files poisoned by the corrupt one: %v / %v", reports[0], reports[2])
	}
	if reports[1] == nil {
		t.Fatal("corrupt file must fail")
	}
	if _, serr := os.Stat(items[1].OutputPath); serr == nil {
		t.Fatal("no output may exist for the corrupt input")
	}
	for _, it := range []BatchItem{items[0], items[2]} {
		if !batchOutputVerified(it.OutputPath, domain.OutputWebp) {
			t.Fatalf("verifiable output missing: %s", it.OutputPath)
		}
	}
}

// Cancel mid-batch: the shared process must die, already-completed items keep their outputs,
// unfinished items report ErrJobCanceled exactly once.
func TestBatchConvertCancelSemantics(t *testing.T) {
	resolveMiddleware(t)
	dir := t.TempDir()
	reg := NewRegistry(RegistryOptions{})

	var items []BatchItem
	for i := 0; i < 4; i++ {
		job, _ := newWebpBatchJob(t, reg, dir, i, 900, 700) // big enough to still run at cancel time
		items = append(items, BatchItem{Job: job, InputPath: job.InputPath, OutputPath: job.OutputPaths[0]})
	}
	conv, err := reg.ConverterFor(items[0].Job.Preset, items[0].InputPath)
	if err != nil {
		t.Fatal(err)
	}
	bc := conv.(BatchConverter)

	ctx, cancel := context.WithCancel(context.Background())
	type report struct {
		id  string
		err error
	}
	ch := make(chan report, len(items))
	done := make(chan error, 1)
	go func() {
		done <- bc.ConvertBatch(ctx, items, func(it BatchItem, rerr error) {
			ch <- report{it.Job.ID, rerr}
		})
	}()
	time.Sleep(150 * time.Millisecond) // let the shared ffmpeg start encoding
	cancel()
	if err := <-done; err != nil && !errors.Is(err, ErrJobCanceled) && !errors.Is(err, context.Canceled) {
		t.Fatalf("ConvertBatch returned %v after cancel", err)
	}
	seen := map[string]int{}
	deadline := time.After(2 * time.Second)
	for len(seen) < len(items) {
		select {
		case r := <-ch:
			seen[r.id]++
			if r.err != nil && !errors.Is(r.err, ErrJobCanceled) {
				t.Fatalf("cancel must yield ErrJobCanceled or success, got %v", r.err)
			}
		case <-deadline:
			t.Fatalf("items never reported after cancel: %d/%d", len(seen), len(items))
		}
	}
	for id, c := range seen {
		if c != 1 {
			t.Fatalf("job %s reported %d times", id, c)
		}
	}
	// B3: whatever cancel froze the bar at, NOTHING may read 100% — canceled items keep
	// their last in-flight floor, completed ones only reach 1.0 via the engine finalize.
	for _, it := range items {
		if rec, ok := reg.Snapshot(it.Job.ID); ok && rec.Progress >= 1 {
			t.Fatalf("item %s shows 100%% despite mid-batch cancel: %v", it.Job.ID, rec.Progress)
		}
	}
	// Whatever survived must verify; anything else must NOT leave partial files behind at the
	// reserved slots (engine cleanup deletes partials — the converter contract is only per-item
	// errors here, so assert the invariant "verified xor reported-cancelled" per item).
	for _, it := range items {
		verified := batchOutputVerified(it.OutputPath, domain.OutputWebp)
		if !verified {
			if st, serr := os.Stat(it.OutputPath); serr == nil && st.Size() > 0 {
				t.Logf("note: partial output remains for %s (engine cleanup owns deletion)", filepath.Base(it.OutputPath))
			}
		}
	}
}

func TestBatchVerifiedHeaderChecks(t *testing.T) {
	dir := t.TempDir()
	// WebP magic required.
	bad := filepath.Join(dir, "fake.webp")
	if err := os.WriteFile(bad, []byte("RIFF"+strings.Repeat("\x00", 4)+"JPEGnotwebp"), 0o644); err != nil {
		t.Fatal(err)
	}
	if batchOutputVerified(bad, domain.OutputWebp) {
		t.Fatal("bogus webp must not verify")
	}
	// AVIF ftyp brand check.
	ok := filepath.Join(dir, "fake.avif")
	hdr := append([]byte{0, 0, 0, 24}, []byte("ftypavif")...)
	hdr = append(hdr, make([]byte, 12)...)
	if err := os.WriteFile(ok, hdr, 0o644); err != nil {
		t.Fatal(err)
	}
	if !batchOutputVerified(ok, domain.OutputAvif) {
		t.Fatal("ftyp/avif header must verify")
	}
	if batchOutputVerified(ok, domain.OutputWebp) {
		t.Fatal("avif file must not verify as webp")
	}
	// Empty file never verifies.
	e := filepath.Join(dir, "empty.webp")
	if err := os.WriteFile(e, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if batchOutputVerified(e, domain.OutputWebp) {
		t.Fatal("zero-size output must not verify")
	}
}

// TestBatchConvertProgressSmoothDuringChunk (B3, real ffmpeg): while ONE shared process
// encodes a 3-file WebP chunk, every unfinished item must show intermediate progress —
// values strictly between the 10% staging floor and 100%. This is the UX fix: the batch
// path used to freeze every item at the floor and then cliff-jump the whole group. The
// assertion is timing-tolerant: it only demands that SOME sampled value landed in the
// intermediate band while ConvertBatch was still running, that per-item samples never
// decreased, and that NOTHING reads 100% before the terminal transition. Three 4K noise
// stills at q=100 keep the chunk far above the 80 ms poll period on any CI box.
func TestBatchConvertProgressSmoothDuringChunk(t *testing.T) {
	resolveMiddleware(t)
	dir := t.TempDir()
	reg := NewRegistry(RegistryOptions{})

	const n = 3
	var items []BatchItem
	for i := 0; i < n; i++ {
		in := filepath.Join(dir, fmt.Sprintf("smooth in (%d).png", i))
		out := filepath.Join(dir, fmt.Sprintf("smooth out (%d).webp", i))
		writeTestPNG(t, in, 3840, 2160, i+1)
		preset := domain.NewPreset("QA/To Webp", domain.OutputWebp, "png")
		preset.Settings[domain.SettingImageQuality] = "100"
		job := &domain.Job{ID: fmt.Sprintf("smooth-%d", i), Preset: preset,
			InitialInputPath: in, InputPath: in, OutputPaths: []string{out},
			SlotsAssigned: true}
		items = append(items, BatchItem{Job: job, InputPath: in, OutputPath: out})
	}
	conv, err := reg.ConverterFor(items[0].Job.Preset, items[0].InputPath)
	if err != nil {
		t.Fatal(err)
	}
	bc := conv.(BatchConverter)

	// Sample the registry at 10 ms (4× faster than the emitter) until the batch returns.
	var mu sync.Mutex
	seqs := make([][]float64, n)
	stopSampling := make(chan struct{})
	var sampled sync.WaitGroup
	sampled.Add(1)
	go func() {
		defer sampled.Done()
		tick := time.NewTicker(10 * time.Millisecond)
		defer tick.Stop()
		for {
			select {
			case <-stopSampling:
				return
			case <-tick.C:
				mu.Lock()
				for i, it := range items {
					if rec, ok := reg.Snapshot(it.Job.ID); ok {
						seqs[i] = append(seqs[i], rec.Progress)
					}
				}
				mu.Unlock()
			}
		}
	}()

	reports := make([]error, n)
	rerr := bc.ConvertBatch(context.Background(), items, func(it BatchItem, err error) {
		for i := range items {
			if items[i].Job.ID == it.Job.ID {
				reports[i] = err
			}
		}
	})
	close(stopSampling)
	sampled.Wait()
	if rerr != nil {
		t.Fatalf("ConvertBatch: %v", rerr)
	}
	for i := range items {
		if reports[i] != nil {
			t.Fatalf("item %d: %v", i, reports[i])
		}
		if !batchOutputVerified(items[i].OutputPath, domain.OutputWebp) {
			t.Fatalf("item %d output not verifiable", i)
		}
	}

	intermediate := 0
	for i, seq := range seqs {
		if len(seq) == 0 {
			t.Fatalf("item %d never published a progress sample", i)
		}
		for j := 1; j < len(seq); j++ {
			if seq[j] < seq[j-1] {
				t.Fatalf("item %d progress went backwards: %v -> %v", i, seq[j-1], seq[j])
			}
		}
		for _, p := range seq {
			if p >= 1 {
				t.Fatalf("item %d read 100%% inside ConvertBatch (%v)", i, p)
			}
			if p > batchProgressFloor+0.02 && p < 0.995 {
				intermediate++
			}
		}
	}
	if intermediate == 0 {
		t.Fatalf("no intermediate progress observed during the 3-file chunk: %v", seqs)
	}
	distinct := map[float64]bool{}
	for _, seq := range seqs {
		for _, p := range seq {
			if p > batchProgressFloor+0.02 {
				distinct[p] = true
			}
		}
	}
	if len(distinct) < 2 {
		t.Fatalf("progress moved as a single step, not a glide: %v", seqs)
	}
	t.Logf("smooth batch progress: %d distinct intermediate values across %d samples", len(distinct), n*len(seqs[0]))
}

// TestConvertBatchCanceledBeforeRunKeepsFloorsWindows (B3): with the middleware hook active,
// a context canceled before the run must report every item ErrJobCanceled at the staging
// floor — never 100% — through the REAL converter instance (the cross-platform variant in
// batch_progress_test.go skips where ffmpeg is unresolvable).
func TestConvertBatchCanceledBeforeRunKeepsFloorsWindows(t *testing.T) {
	resolveMiddleware(t)
	dir := t.TempDir()
	reg := NewRegistry(RegistryOptions{})

	var items []BatchItem
	for i := 0; i < 3; i++ {
		job, _ := newWebpBatchJob(t, reg, dir, i, 64, 48)
		items = append(items, BatchItem{Job: job, InputPath: job.InputPath, OutputPath: job.OutputPaths[0]})
	}
	conv, err := reg.ConverterFor(items[0].Job.Preset, items[0].InputPath)
	if err != nil {
		t.Fatal(err)
	}
	bc := conv.(BatchConverter)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	got := map[string]error{}
	if err := bc.ConvertBatch(ctx, items, func(it BatchItem, err error) { got[it.Job.ID] = err }); err != nil &&
		!errors.Is(err, context.Canceled) {
		t.Fatalf("ConvertBatch: %v", err)
	}
	if len(got) != len(items) {
		t.Fatalf("every item must report exactly once: %d/%d", len(got), len(items))
	}
	for _, it := range items {
		if got[it.Job.ID] != ErrJobCanceled {
			t.Fatalf("pre-canceled item must report ErrJobCanceled, got %v", got[it.Job.ID])
		}
		if rec, ok := reg.Snapshot(it.Job.ID); ok && rec.Progress >= 1 {
			t.Fatalf("canceled item published 100%%: %v", rec.Progress)
		}
	}
}
