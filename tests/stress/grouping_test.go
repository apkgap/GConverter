//go:build windows

package stress

// Per-run grouping folder — the ONE grouping-ON integration proof of the feature shipped by
// internal/engine/grouping.go (default ON for users, forced OFF everywhere else in this suite:
// mustStressEnv + childEnv set GCONVERTER_GROUP_OUTPUTS=0 because the 550-file scenarios assume
// co-located outputs). This scenario runs the REAL engine + REAL bundled ffmpeg with the
// "To Webp" shape over 12 Thai-named PNGs and asserts:
//
//   - all 12 outputs land in exactly ONE folder named "GConverter - Webp - <yyyy-MM-dd HH-mm>"
//     (locked template) next to the source directory,
//   - the run timestamp is shared by every job (one folder, no per-file drift),
//   - nothing is written next to the inputs,
//   - outputs are real decodable WebP images (integrity 100%),
//   - the historical input timestamps were cloned onto every output (cloneTimestamps still works
//     inside the new folder).
//
// It is NOT FC_QA_STRESS-gated (12 tiny files, seconds) and skips only when no ffmpeg is
// resolvable, so plain `go test ./...` runs it on the QA machine.

import (
	"context"
	"fmt"
	"image"
	_ "image/gif" // DecodeConfig registrations (dataset files import them too; harmless repeat)
	_ "image/jpeg"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/apkgap/gconverter/internal/domain"
)

// runFolderNameRe pins the locked template: literal "GConverter - ", the OutputType enum name,
// and a "yyyy-MM-dd HH-mm" stamp (no ':' or '/' can appear, the sanitizer guarantees it).
var runFolderNameRe = regexp.MustCompile(`^GConverter - Webp - \d{4}-\d{2}-\d{2} \d{2}-\d{2}$`)

func TestGroupingRunFolderWebp12(t *testing.T) {
	ffmpeg, err := locateBundledFFmpeg()
	if err != nil {
		t.Skipf("no bundled ffmpeg to convert with: %v", err)
	}
	// Force the feature ON through the documented harness seam even if the ambient environment
	// carries an override, and flip the settings field too — production runs on the field alone.
	t.Setenv("GCONVERTER_GROUP_OUTPUTS", "1")

	dir := filepath.Join(os.TempDir(), fmt.Sprintf("fc-grouping-webp-%d", time.Now().UnixNano()))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	paths := makePNGSet(t, dir, 12, 320, 240)

	st := domain.DefaultSettingsDocument()
	st.GroupOutputsIntoRunFolder = true
	p := domain.NewPreset("QA/Grouping Webp", domain.OutputWebp, "png", "jpg", "bmp", "gif", "webp")
	p.Settings[domain.SettingImageQuality] = "40"
	st.Presets = []*domain.Preset{p}

	eng, _ := newEngineHarness(t, st, ffmpeg, 4)
	term := make(chan domain.ConversionJobsTerminated, 2)
	eng.OnTerminated(func(ev domain.ConversionJobsTerminated) { term <- ev })

	enqueueAt := time.Now()
	if _, err := eng.EnqueueBatch(context.Background(), domain.EnqueueBatchRequest{
		PresetName: p.FullName, FilePaths: paths}); err != nil {
		t.Fatal(err)
	}
	eng.Start(context.Background())
	select {
	case ev := <-term:
		if !ev.AllConversionsSucceed {
			t.Fatalf("not all conversions succeeded: %+v", ev)
		}
	case <-time.After(10 * time.Minute):
		t.Fatal("drain never announced")
	}
	if s := eng.Summary(); s.Done != 12 || s.Failed != 0 {
		t.Fatalf("summary = %+v, want Done=12 Failed=0", s)
	}

	// Exactly one run folder, name matches the locked template, stamp inside the enqueue minute.
	var folders []string
	var strays int
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.IsDir() && runFolderNameRe.MatchString(e.Name()) {
			folders = append(folders, e.Name())
			continue
		}
		if !e.IsDir() && strings.EqualFold(filepath.Ext(e.Name()), ".webp") {
			strays++
		}
	}
	if len(folders) != 1 {
		t.Fatalf("grouping folders = %v, want exactly one shared per-run folder", folders)
	}
	if strays != 0 {
		t.Fatalf("%d stray .webp files next to the inputs", strays)
	}
	folder := filepath.Join(dir, folders[0])
	stamp := strings.TrimPrefix(folders[0], "GConverter - Webp - ")
	stampTime, terr := time.ParseInLocation("2006-01-02 15-04", stamp, time.Local)
	if terr != nil {
		t.Fatalf("unparsable stamp %q: %v", stamp, terr)
	}
	if stampTime.Before(enqueueAt.Add(-time.Hour)) || stampTime.After(time.Now().Add(time.Hour)) {
		t.Errorf("run stamp %s not near the enqueue instant %s", stampTime, enqueueAt)
	}
	t.Logf("grouping ON: 12/12 outputs in ONE folder %q", folder)

	// Every source contributes one same-stem .webp inside the folder; integrity + timestamp clone.
	inside, err := os.ReadDir(folder)
	if err != nil {
		t.Fatal(err)
	}
	if len(inside) != 12 {
		t.Fatalf("run folder holds %d files, want 12", len(inside))
	}
	wantNames := map[string]bool{}
	for _, src := range paths {
		wantNames[strings.TrimSuffix(filepath.Base(src), ".png")+".webp"] = true
	}
	for _, e := range inside {
		if !wantNames[e.Name()] {
			t.Errorf("unexpected file in run folder: %s", e.Name())
			continue
		}
		full := filepath.Join(folder, e.Name())
		f, oerr := os.Open(full)
		if oerr != nil {
			t.Errorf("open output: %v", oerr)
			continue
		}
		cfg, _, derr := image.DecodeConfig(f)
		f.Close()
		if derr != nil {
			t.Errorf("decode %s: %v", e.Name(), derr)
			continue
		}
		if cfg.Width != 320 || cfg.Height != 240 {
			t.Errorf("%s dims %dx%d want 320x240", e.Name(), cfg.Width, cfg.Height)
		}
		st, serr := os.Stat(full)
		if serr != nil {
			t.Errorf("stat %s: %v", e.Name(), serr)
			continue
		}
		if !st.ModTime().Equal(historical) {
			t.Errorf("%s mtime = %v, want cloned historical %v", e.Name(), st.ModTime(), historical)
		}
	}
	if t.Failed() {
		t.Fatalf("grouping-ON Webp integrity gate failed (folder %s)", folder)
	}
	t.Log("grouping ON: 0 strays, 12/12 decodable, timestamps cloned — PASS")
}
