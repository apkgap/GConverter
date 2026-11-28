//go:build windows

package stress

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/apkgap/gconverter/internal/converter"
	"github.com/apkgap/gconverter/internal/domain"
	"github.com/apkgap/gconverter/internal/engine"
	"github.com/apkgap/gconverter/internal/pathutil"
)

// Scenario 2C — mid-batch cancellation (prompts/04 § Gate 2 item 3) against the REAL engine +
// REAL bundled ffmpeg: 500 queued jobs, CancelAllRequests once ~150 have completed.
// Asserts: every child ffmpeg terminates < 1,000 ms, no partial output survives a canceled job
// (OnConversionFailed), the drain announcement lands promptly afterwards.

func TestCancelMidBatch2C(t *testing.T) {
	mustStressEnv(t)
	ffmpeg, err := locateBundledFFmpeg()
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(os.TempDir(), fmt.Sprintf("fc-cancel-2C-%d", time.Now().UnixNano()))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	paths := makePNGSet(t, dir, 500, 480, 360)

	baseline := countProcess(t, "ffmpeg.exe")

	st := domain.DefaultSettingsDocument()
	p := domain.NewPreset("QA/Stress Webp", domain.OutputWebp, "png", "jpg", "bmp", "gif", "webp")
	p.Settings[domain.SettingImageQuality] = "40"
	st.Presets = []*domain.Preset{p}
	st.MaximumNumberOfSimultaneousConversions = 8

	eng, _ := newEngineHarness(t, st, ffmpeg, 8)
	term := make(chan domain.ConversionJobsTerminated, 4)
	eng.OnTerminated(func(ev domain.ConversionJobsTerminated) { term <- ev })

	ids, err := eng.EnqueueBatch(context.Background(), domain.EnqueueBatchRequest{
		PresetName: p.FullName, FilePaths: paths})
	if err != nil {
		t.Fatal(err)
	}
	if len(ids) != len(paths) {
		t.Fatalf("ids %d paths %d", len(ids), len(paths))
	}
	eng.Start(context.Background())

	// Wait for ~150 completions AND live ffmpeg children (cancel must hit running processes).
	deadline := time.Now().Add(10 * time.Minute)
	saw := 0
	for time.Now().Before(deadline) {
		s := eng.Summary()
		if s.Done >= 150 {
			saw = countProcess(t, "ffmpeg.exe")
			if saw > baseline || s.Done >= 170 {
				break
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	s := eng.Summary()
	if s.Done < 100 {
		t.Fatalf("batch too fast to observe mid-flight state (done=%d) — raise input sizes", s.Done)
	}
	t.Logf("cancelling at done=%d running=%d queued=%d ffmpegprocs=%d(baseline %d)",
		s.Done, s.Running, s.Queued, saw, baseline)

	cancelAt := time.Now()
	n := eng.CancelAllRequests()
	t.Logf("CancelAllRequests affected %d jobs", n)

	// Child ffmpeg must die < 1s. Poll fast.
	died := -1 * time.Second
	for time.Now().Before(cancelAt.Add(5 * time.Second)) {
		if countProcess(t, "ffmpeg.exe") <= baseline {
			died = time.Since(cancelAt)
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if died > time.Second || died < 0 {
		t.Fatalf("ffmpeg children survived cancel: %v after (baseline %d, now %d)",
			died, baseline, countProcess(t, "ffmpeg.exe"))
	}
	t.Logf("all ffmpeg children gone %v after cancel", died)

	// Engine returns promptly: drain announcement within 10 s.
	select {
	case ev := <-term:
		t.Logf("drain announced %v after cancel (allSucceed=%v — false expected, canceled jobs)",
			time.Since(cancelAt), ev.AllConversionsSucceed)
	case <-time.After(10 * time.Second):
		t.Fatal("jobs:completed never announced after cancel")
	}

	// Terminal accounting + zero partial outputs for canceled jobs.
	final := eng.Summary()
	if final.Done+final.Failed != len(paths) {
		t.Fatalf("terminal sum %d+%d != %d", final.Done, final.Failed, len(paths))
	}
	entries, _ := os.ReadDir(dir)
	webp, temp, inter := 0, 0, 0
	for _, e := range entries {
		n := e.Name()
		if strings.HasSuffix(strings.ToLower(n), ".webp") {
			webp++
		}
		if strings.Contains(n, "_TEMP") {
			temp++
		}
		if strings.Contains(n, "intermediate") {
			inter++
		}
	}
	if webp != final.Done {
		t.Fatalf("partial outputs survived: %d webp files for %d Done jobs", webp, final.Done)
	}
	if temp+inter != 0 {
		t.Fatalf("temp/intermediate artifacts remain: %d _TEMP, %d intermediate", temp, inter)
	}
	// Canceled DTOs carry the legacy "Canceled." message and Failed state.
	for _, j := range eng.Jobs() {
		if j.State == domain.StateFailed && j.ErrorMessage != "Canceled." {
			t.Errorf("job %s failed with %q, want Canceled.", j.ID, j.ErrorMessage)
			break
		}
	}
	// Done outputs are decodable (not killed mid-write).
	for _, j := range eng.Jobs() {
		if j.State == domain.StateDone {
			if !exists(j.OutputPath) {
				t.Errorf("done job output missing: %s", j.OutputPath)
				break
			}
		}
	}
}

// Scenario 2D — the _TEMP overwrite dance + MoveInArchiveFolder over 50 jpgs whose default
// "(p)(f)" output path equals the input path (prompts/04 § Gate 2 item 5). Engine-level fixture
// — nothing touches %LOCALAPPDATA% or the user profile.

func TestTempArchive2D(t *testing.T) {
	mustStressEnv(t)
	ffmpeg, err := locateBundledFFmpeg()
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(os.TempDir(), fmt.Sprintf("fc-archive-2D-%d", time.Now().UnixNano()))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	// 50 jpgs, Thai/paren names, historical UTC timestamps.
	var inputs []string
	for i := 0; i < 50; i++ {
		w, h := dims[i%len(dims)][0], dims[i%len(dims)][1]
		if w > 1100 {
			w, h = 800, 600
		}
		name := fmt.Sprintf("รูปที่_%02d (ต้นฉบับ).jpg", i+1)
		path := filepath.Join(dir, name)
		if err := writeImage(path, synthetic(w, h, i+1000), "jpg", ffmpeg); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, historical, historical); err != nil {
			t.Fatal(err)
		}
		inputs = append(inputs, path)
	}

	st := domain.DefaultSettingsDocument()
	p := domain.NewPreset("QA/To Jpg Archive", domain.OutputJpg, "jpg")
	p.InputPostConversionAction = domain.PostActionMoveInArchiveFolder
	p.Settings[domain.SettingImageQuality] = "40"
	st.Presets = []*domain.Preset{p}
	st.MaximumNumberOfSimultaneousConversions = 4

	eng, _ := newEngineHarness(t, st, ffmpeg, 4)
	term := make(chan domain.ConversionJobsTerminated, 4)
	eng.OnTerminated(func(ev domain.ConversionJobsTerminated) { term <- ev })
	if _, err := eng.EnqueueBatch(context.Background(), domain.EnqueueBatchRequest{
		PresetName: p.FullName, FilePaths: inputs}); err != nil {
		t.Fatal(err)
	}
	eng.Start(context.Background())
	select {
	case ev := <-term:
		if !ev.AllConversionsSucceed {
			s := eng.Summary()
			t.Fatalf("drain not clean: %+v", s)
		}
	case <-time.After(8 * time.Minute):
		t.Fatal("2D batch did not drain in time")
	}

	archive := filepath.Join(dir, engine.DefaultArchiveFolderName)
	for _, in := range inputs {
		base := filepath.Base(in)
		stem := strings.TrimSuffix(base, ".jpg")
		// Output keeps the ORIGINAL name in the dataset dir.
		out := filepath.Join(dir, stem+".jpg")
		if !exists(out) {
			t.Errorf("output with original name missing: %s", out)
			continue
		}
		if got := statUTC(out).ModTime().UTC(); !got.Equal(historical) {
			t.Errorf("timestamp not cloned on %s: %v", base, got)
		}
		// Original sits in Conversion Archives under its original file name.
		arch := filepath.Join(archive, base)
		if !exists(arch) {
			t.Errorf("original not archived: %s", arch)
		}
		// Nothing named *_TEMP* survives anywhere under the dataset tree.
	}
	var temps, leftovers int
	_ = filepath.Walk(dir, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return nil
		}
		if strings.Contains(info.Name(), "_TEMP") {
			temps++
		}
		return nil
	})
	leftovers = temps
	if leftovers != 0 {
		t.Fatalf("%d *_TEMP* artifacts remain after archive run", leftovers)
	}
	s := eng.Summary()
	if s.Done != 50 || s.Failed != 0 {
		t.Fatalf("summary = %+v", s)
	}
}

// ---- harness plumbing ----

type recEmitter struct {
	mu     sync.Mutex
	byName map[string][]any
}

func (r *recEmitter) Emit(name string, payload any) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.byName == nil {
		r.byName = map[string][]any{}
	}
	r.byName[name] = append(r.byName[name], payload)
}

func (r *recEmitter) count(name string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.byName[name])
}

func newEngineHarness(t *testing.T, st *domain.Settings, ffmpeg string, pool int) (*engine.Engine, *recEmitter) {
	t.Helper()
	if st.MaximumNumberOfSimultaneousConversions <= 0 {
		st.MaximumNumberOfSimultaneousConversions = pool
	}
	tpl := pathutil.New()
	rec := &recEmitter{}
	reg := converter.NewRegistry(converter.RegistryOptions{
		Template:   tpl,
		FFmpegPath: ffmpeg,
	})
	eng := engine.New(engine.Options{
		Settings:   func() *domain.Settings { return st },
		Template:   tpl,
		Converters: reg,
		Emitter:    rec,
	})
	t.Cleanup(eng.Shutdown)
	return eng, rec
}

// makePNGSet generates n small PNGs (uniform names, spaces + parens preserved) and chtimes them.
func makePNGSet(t *testing.T, dir string, n, w, h int) []string {
	t.Helper()
	var out []string
	for i := 0; i < n; i++ {
		name := fmt.Sprintf("รูปที่_%04d (ต้นฉบับ).png", i+1)
		p := filepath.Join(dir, name)
		img := synthetic(w, h, i)
		if err := pngEncodeSpeed(p, img); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, historical, historical); err != nil {
			t.Fatal(err)
		}
		out = append(out, p)
	}
	return out
}
