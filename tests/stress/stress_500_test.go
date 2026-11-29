//go:build windows

package stress

import (
	"fmt"
	"image"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	_ "golang.org/x/image/webp" // image.DecodeConfig("webp") for VP8/VP8L/VP8X
)

// Scenario 2A — 8,000+ character CLI overflow through the production exe:
//
//	gconverter.exe --conversion-preset "To Webp" --input-files "<550-path list>"
//
// with the follow-up "Scale 25%/To Jpg" and "Rotate right/To Jpg" runs (the real v2.2.0 catalog
// FullName strings — no combined scale+rotate preset exists). Driven only under FC_QA_STRESS=1.

var (
	dsOnce sync.Once
	ds     *Dataset
	dsErr  error
)

func sharedDataset(t *testing.T) *Dataset {
	t.Helper()
	n := StressCount(550)
	dsOnce.Do(func() { ds, dsErr = GenerateImages(n) })
	if dsErr != nil {
		t.Fatalf("dataset generation: %v", dsErr)
	}
	return ds
}

// StressCount lets the harness smoke with a reduced N via FC_QA_COUNT (full gate keeps 550).
func StressCount(def int) int {
	if v := os.Getenv("FC_QA_COUNT"); v != "" {
		var n int
		if _, err := fmt.Sscanf(v, "%d", &n); err == nil && n > 0 {
			return n
		}
	}
	return def
}

func mustStressEnv(t *testing.T) {
	t.Helper()
	if os.Getenv("FC_QA_STRESS") != "1" {
		t.Skip("FC_QA_STRESS != 1 — long real-exe stress gate (run scripts/run-stress-500.ps1)")
	}
	// The 550-file suite asserts CO-LOCATED outputs (OutputFor(p) = sibling of the input) and the
	// _TEMP/archive semantics of the legacy layout, so the per-run grouping folder
	// (internal/engine/grouping.go, default ON for real users) must be forced OFF for every
	// scenario that calls this gate — the documented GCONVERTER_GROUP_OUTPUTS=0 harness seam.
	// t.Setenv also flows into launched children (childEnv re-asserts it defensively).
	t.Setenv("GCONVERTER_GROUP_OUTPUTS", "0")
}

func TestStress550ToWebp(t *testing.T) {
	mustStressEnv(t)
	dataset := sharedDataset(t)
	runExeScenario(t, dataset, "To Webp", "webp", nil)
}

func TestStress550JpgScale25(t *testing.T) {
	mustStressEnv(t)
	dataset := sharedDataset(t)
	runExeScenario(t, dataset, "Scale 25%/To Jpg", "jpg", func(spec FileSpec) [2]int {
		return [2]int{roundHalf(float64(spec.Width) * 0.25), roundHalf(float64(spec.Height) * 0.25)}
	})
}

func TestStress550JpgRotateRight(t *testing.T) {
	mustStressEnv(t)
	dataset := sharedDataset(t)
	runExeScenario(t, dataset, "Rotate right/To Jpg", "jpg", func(spec FileSpec) [2]int {
		// Catalog value ImageRotation=270 (CCW semantics in this app) => W/H swap.
		return [2]int{spec.Height, spec.Width}
	})
}

func roundHalf(v float64) int { return int(float64(int64(v + 0.5))) }

func runExeScenario(t *testing.T, dataset *Dataset, preset, outExt string, expectDims func(FileSpec) [2]int) {
	t.Helper()
	exe := repoExe(t, "gconverter.exe")

	// Baseline ffmpeg processes (other user apps on the machine may run some).
	ffmpegBaseline := countProcess(t, "ffmpeg.exe")

	paths := dataset.Paths()
	listDir := filepath.Join(os.TempDir(), "fc-stress-lists")
	list := WriteListFile(t, listDir, fmt.Sprintf("list-%s.txt", strings.ReplaceAll(preset, "/", "-")), paths)
	info, err := os.Stat(list)
	if err != nil {
		t.Fatal(err)
	}
	if info.Size() <= 8000 {
		if StressCount(550) == 550 {
			t.Fatalf("list file must exceed the 8,000-char CLI limit, got %d bytes", info.Size())
		}
		t.Logf("smoke mode (%d files): list is %d bytes — 8000-char overflow assertion active only at full 550",
			len(paths), info.Size())
	}
	t.Logf("preset=%q inputs=%d list=%s (%d chars)", preset, len(paths), list, info.Size())

	start := time.Now()
	proc := launch(t, exe, "--conversion-preset", preset, "--input-files", list)
	t.Cleanup(func() {
		// Ensure no GUI instance survives the scenario even on assertion failure.
		_ = exec.Command("taskkill", "/F", "/IM", "gconverter.exe").Run()
	})

	outputs := make([]string, 0, len(paths))
	for _, p := range paths {
		out := OutputFor(p, outExt)
		// When the input already carries the output extension ("To Jpg" over .jpg, "To Webp"
		// over .webp) the default "(p)(f)" template would overwrite the source. With the catalog
		// default PostActionNone there is no _TEMP rename, so the app's UniquePath step appends
		// " (2)" — that IS the expected output name for those inputs.
		if strings.EqualFold(filepath.Ext(p), "."+outExt) {
			out = strings.TrimSuffix(p, filepath.Ext(p)) + " (2)." + outExt
		}
		outputs = append(outputs, out)
	}

	// Pre-clean: three exe scenarios share one dataset dir. Delete any leftover outputs from a
	// previous scenario so the UniquePath "(2)/(3)" chain restarts from a known-empty slate.
	// None of these paths is ever a source file (sources keep their own extension), so this is
	// safe.
	for _, o := range outputs {
		_ = os.Remove(o)
	}

	deadline := time.Now().Add(30 * time.Minute)
	lastCount := -1
	stableSince := time.Time{}
	for {
		done := 0
		for _, o := range outputs {
			if exists(o) {
				done++
			}
		}
		if done == len(outputs) {
			if lastCount == done && time.Since(stableSince) > 5*time.Second {
				break // quiesced (no flip-flopping sizes)
			}
			if lastCount != done {
				lastCount = done
				stableSince = time.Now()
			}
		} else {
			lastCount = done
		}
		if time.Now().After(deadline) {
			t.Fatalf("timeout waiting outputs: %d/%d after %v", done, len(outputs), time.Since(start))
		}
		time.Sleep(2 * time.Second)
	}
	wall := time.Since(start)

	// Temp list must be deleted after ingestion (docs/00 § 6 deviation, ipc package doc).
	if _, err := os.Stat(list); err == nil {
		t.Errorf("--input-files list not deleted after ingestion: %s", list)
	}

	// Integrity: every output exists, >0 bytes, decodes, carries the expected geometry and the
	// historical UTC LastWriteTime.
	badDims, badTs, badSig := 0, 0, 0
	for i, spec := range dataset.Files {
		out := outputs[i]
		if !exists(out) {
			t.Errorf("missing output %s", out)
			continue
		}
		f, oerr := os.Open(out)
		if oerr != nil {
			t.Errorf("open %s: %v", out, oerr)
			continue
		}
		cfg, _, derr := image.DecodeConfig(f)
		f.Close()
		if derr != nil {
			t.Errorf("DecodeConfig %s: %v", out, derr)
			continue
		}
		want := [2]int{spec.Width, spec.Height}
		if expectDims != nil {
			want = expectDims(spec)
		}
		if cfg.Width != want[0] || cfg.Height != want[1] {
			badDims++
			if badDims <= 5 {
				t.Errorf("dims %s = %dx%d want %dx%d (in %dx%d %s)",
					filepath.Base(out), cfg.Width, cfg.Height, want[0], want[1], spec.Width, spec.Height, spec.Ext)
			}
		}
		if outExt == "webp" {
			head := make([]byte, 12)
			hf, herr := os.Open(out)
			if herr == nil {
				_, _ = hf.Read(head)
				hf.Close()
			}
			if string(head[0:4]) != "RIFF" || string(head[8:12]) != "WEBP" {
				badSig++
				t.Errorf("webp signature broken: %s", filepath.Base(out))
			}
		}
		mt := statUTC(out).ModTime().UTC()
		if !mt.Equal(historical) {
			badTs++
			if badTs <= 5 {
				t.Errorf("LastWriteTime not cloned on %s: %v want %v", filepath.Base(out), mt, historical)
			}
		}
	}

	// No stray _TEMP / intermediate artifacts left in the dataset dir. (Counting *all* outExt
	// files is deliberately avoided: the mixed dataset already ships 70 webp inputs, so an
	// extension-count heuristic would false-positive; the per-input existence + geometry checks
	// above already prove 550/550.)
	entries, _ := os.ReadDir(dataset.Root)
	strayTemp := 0
	for _, e := range entries {
		n := e.Name()
		if strings.Contains(n, "_TEMP") {
			strayTemp++
		}
		if strings.Contains(n, "intermediate") {
			t.Errorf("intermediate leaked into dataset dir: %s", n)
		}
	}
	if strayTemp != 0 {
		t.Errorf("%d *_TEMP* artifacts remain", strayTemp)
	}

	// Close the GUI, verify zero leftover child processes.
	proc.Close(t)
	waitGone(t, "gconverter.exe", 15*time.Second)
	if !waitGoneQuiet(t, "ffmpeg.exe", 10*time.Second, ffmpegBaseline) {
		t.Errorf("ffmpeg processes left over (baseline %d)", ffmpegBaseline)
	}

	throughput := float64(len(outputs)) / wall.Seconds()
	peakMB := proc.PeakMB()
	t.Logf("RESULT scenario=%q files=%d wall=%s throughput=%.2f img/s peakRAM=%.1fMB decodeDimFail=%d tsFail=%d sigFail=%d",
		preset, len(outputs), wall.Round(time.Millisecond), throughput, peakMB, badDims, badTs, badSig)

	if badDims+badTs+badSig > 0 {
		t.Fatalf("integrity failures: dims=%d ts=%d sig=%d", badDims, badTs, badSig)
	}
}

func statUTC(p string) os.FileInfo {
	st, err := os.Stat(p)
	if err != nil {
		return fakeInfo{}
	}
	return st
}

type fakeInfo struct{}

func (fakeInfo) Name() string       { return "" }
func (fakeInfo) Size() int64        { return 0 }
func (fakeInfo) Mode() os.FileMode  { return 0 }
func (fakeInfo) ModTime() time.Time { return time.Time{} }
func (fakeInfo) IsDir() bool        { return false }
func (fakeInfo) Sys() any           { return nil }

func waitGone(t *testing.T, image string, d time.Duration) {
	t.Helper()
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		if countProcess(t, image) == 0 {
			return
		}
		time.Sleep(250 * time.Millisecond)
	}
	t.Errorf("%s still running after %v", image, d)
}

func waitGoneQuiet(t *testing.T, image string, d time.Duration, baseline int) bool {
	t.Helper()
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		if countProcess(t, image) <= baseline {
			return true
		}
		time.Sleep(250 * time.Millisecond)
	}
	return countProcess(t, image) <= baseline
}

// pngEncodeSpeed is used by the 2B dataset generator (small uniform files).
func pngEncodeSpeed(path string, img image.Image) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	enc := png.Encoder{CompressionLevel: png.BestSpeed}
	if err := enc.Encode(f, img); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}
