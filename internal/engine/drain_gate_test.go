package engine

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/apkgap/gconverter/internal/domain"
)

// Phase-3 regression: Start() on an idle engine (GUI launch with a conversion intent whose files
// still arrive through the 150 ms coalescer) must NOT announce an empty drain. Legacy fired
// ConversionJobsTerminated only once the conversion queue had actually been worked
// (docs/01 § 5.5). A premature "jobs:completed" would arm the auto-exit countdown before the
// first real batch and desync the frontend terminal-event contract (docs/00 § 5.3).

func TestIdleStartDoesNotAnnounceDrain(t *testing.T) {
	st := domain.DefaultSettingsDocument()
	p := preset(domain.OutputMp3, domain.PostActionNone, "wav")
	st.Presets = []*domain.Preset{p}
	h := newHarness(t, st)
	h.src.defaultB = &behavior{name: "ffmpeg", outputFile: true, contents: []byte("MP3")}

	var fired int
	done := make(chan int, 4)
	h.e.OnTerminated(func(domain.ConversionJobsTerminated) { done <- 1 })

	h.e.Start(context.Background())
	// Give the pump + batcher several flush windows to misbehave.
	time.Sleep(300 * time.Millisecond)
	select {
	case <-done:
		fired++
	default:
	}
	if fired != 0 {
		t.Fatal("idle Start must not emit jobs:completed")
	}
	if n := len(h.emitted.take(domain.EventJobsCompleted)); n != 0 {
		t.Fatalf("empty-drain payload emitted %d time(s) before any work", n)
	}
	if s := h.e.Summary(); s.Total != 0 {
		t.Fatalf("summary should be empty, got %+v", s)
	}

	// First real batch: exactly one drain announcement, all succeed.
	dir := t.TempDir()
	input := filepath.Join(dir, "song.wav")
	if err := os.WriteFile(input, []byte("RIFFfake"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := h.e.EnqueueBatch(context.Background(), domain.EnqueueBatchRequest{
		PresetName: p.FullName, FilePaths: []string{input}}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("OnTerminated never fired after real work")
	}
	if s := h.e.Summary(); s.Done != 1 || s.Total != 1 || !s.AllSucceed {
		t.Fatalf("summary after drain = %+v", s)
	}
}

// A second batch after a completed drain re-announces exactly one terminal event (once-per-drain
// semantics with the sawWork gate in place).
func TestSecondBatchReannouncesDrainOnce(t *testing.T) {
	st := domain.DefaultSettingsDocument()
	p := preset(domain.OutputMp3, domain.PostActionNone, "wav")
	st.Presets = []*domain.Preset{p}
	h := newHarness(t, st)
	h.src.defaultB = &behavior{name: "ffmpeg", outputFile: true, contents: []byte("MP3")}

	done := make(chan struct{}, 8)
	h.e.OnTerminated(func(domain.ConversionJobsTerminated) { done <- struct{}{} })
	h.e.Start(context.Background())

	dir := t.TempDir()
	eq := func(name string) {
		t.Helper()
		input := filepath.Join(dir, name)
		if err := os.WriteFile(input, []byte("RIFFfake"), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := h.e.EnqueueBatch(context.Background(), domain.EnqueueBatchRequest{
			PresetName: p.FullName, FilePaths: []string{input}}); err != nil {
			t.Fatal(err)
		}
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatalf("drain not announced for %s", name)
		}
	}
	eq("one.wav")
	eq("two.wav")
	// No third announcement while idle.
	select {
	case <-done:
		t.Fatal("spurious drain announcement while idle")
	case <-time.After(300 * time.Millisecond):
	}
	if s := h.e.Summary(); s.Done != 2 || s.Total != 2 {
		t.Fatalf("summary = %+v", s)
	}
}
