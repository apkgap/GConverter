//go:build windows

package perf

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"
	"time"
)

// The A/B suites (docs/PERF_AB_REPORT.md). Gated by FC_AB=1 — normal `go test ./...` skips
// everything here (no processes launched, nothing written outside %TEMP%).
//
// Knobs:
//   FC_AB=1            required to run
//   FC_AB_COUNT=550    dataset size per side
//   FC_AB_RUNS=2       repetitions per side (median taken)
//   FC_AB_SUITES=webp  comma list: webp, scale25 (default both when FC_AB full)
//   FC_AB_POOL=NumCPU  pool value for the "ours-poolN" variant
//   FC_AB_TIMEOUT=25   minutes per measured run

func mustABEnv(t *testing.T) {
	t.Helper()
	if os.Getenv("FC_AB") != "1" {
		t.Skip("FC_AB != 1 — A/B benchmark gate skipped (needs the original File Converter installed)")
	}
}

func abCount() int { return abEnvInt("FC_AB_COUNT", 550) }
func abRuns() int  { return abEnvInt("FC_AB_RUNS", 2) }
func abPoolCPU() int {
	if v := abEnvInt("FC_AB_POOL", 0); v > 0 {
		return v
	}
	return runtime.NumCPU()
}

func abEnvInt(key string, def int) int {
	if v := os.Getenv(key); v != "" {
		var n int
		if _, err := fmt.Sscanf(v, "%d", &n); err == nil && n > 0 {
			return n
		}
	}
	return def
}

func abTimeout() time.Duration { return time.Duration(abEnvInt("FC_AB_TIMEOUT", 25)) * time.Minute }

const (
	origRootName = "AB-เดิม (Batch)" // ORIGINAL side
	oursRootName = "AB-ใหม่ (Batch)"  // GConverter side
)

func datasetRoots(count int) (string, string) {
	suffix := ""
	if count != 550 {
		suffix = fmt.Sprintf(" %d", count) // keep the canonical 550 dirs exactly as specced
	}
	tmp := os.TempDir()
	return filepath.Join(tmp, origRootName+suffix), filepath.Join(tmp, oursRootName+suffix)
}

// resolveExe finds build/bin/gconverter.exe by walking up from the test CWD (never retyping
// the Unicode workspace path).
func resolveExe(t *testing.T, name string) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 6 && dir != ""; i++ {
		cand := filepath.Join(dir, "build", "bin", name)
		if st, serr := os.Stat(cand); serr == nil && st.Size() > 0 {
			return cand
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	t.Fatalf("%s not found under build/bin", name)
	return ""
}

func originalExe(t *testing.T) string {
	t.Helper()
	exe := `C:\Program Files\File Converter\FileConverter.exe`
	if _, err := os.Stat(exe); err != nil {
		return ""
	}
	return exe
}

func sides(t *testing.T) []side {
	filter := os.Getenv("FC_AB_SIDES") // optional comma list of side names to measure
	notify := func(name string) bool {
		if filter == "" {
			return true
		}
		for _, p := range strings.Split(filter, ",") {
			if strings.TrimSpace(p) == name {
				return true
			}
		}
		return false
	}
	out := []side{}
	if exe := originalExe(t); exe != "" && notify("original") {
		out = append(out, side{
			Name: "original", Exe: exe, Tracked: "FileConverter,ffmpeg",
			Ours: false, NaturalExit: false, DismissErrorDialogs: true,
			AppImages: []string{"FileConverter.exe"},
		})
	} else if exe := originalExe(t); exe == "" {
		t.Logf("ORIGINAL app not found at C:\\Program Files\\File Converter\\FileConverter.exe — measuring ours only")
	}
	out = append(out,
		side{
			Name: "ours-default", Exe: resolveExeOrEnv(t), Tracked: "gconverter,gconverter-launcher,ffmpeg",
			Ours: true, Pool: 0, NaturalExit: true, AppImages: []string{"gconverter.exe"},
		},
		side{
			Name: "ours-default-nobatch", Exe: resolveExeOrEnv(t), Tracked: "gconverter,gconverter-launcher,ffmpeg",
			Ours: true, Pool: 0, NaturalExit: true, AppImages: []string{"gconverter.exe"},
			ExtraEnv: []string{"GCONVERTER_NO_BATCH_FAN=1"},
		},
		side{
			Name: fmt.Sprintf("ours-pool%d", abPoolCPU()), Exe: resolveExeOrEnv(t),
			Tracked: "gconverter,gconverter-launcher,ffmpeg",
			Ours:    true, Pool: abPoolCPU(), NaturalExit: true, AppImages: []string{"gconverter.exe"},
		},
		side{
			Name: fmt.Sprintf("ours-pool%d-nobatch", abPoolCPU()), Exe: resolveExeOrEnv(t),
			Tracked: "gconverter,gconverter-launcher,ffmpeg",
			Ours:    true, Pool: abPoolCPU(), NaturalExit: true, AppImages: []string{"gconverter.exe"},
			ExtraEnv: []string{"GCONVERTER_NO_BATCH_FAN=1"},
		},
	)
	// The AS-BUILT exe from before the Start-time pool fix (FC_AB_PREFIX_EXE): its engine.New
	// snapshots pool while settings are unloaded, so it silently runs NumCPU/2 lanes regardless
	// of the settings document — this side documents the "current default auto" behavior.
	if v := os.Getenv("FC_AB_PREFIX_EXE"); v != "" {
		if !filepath.IsAbs(v) {
			// repo-relative (walk up to go.mod): the test CWD is tests/perf.
			if root, err := repoRoot(); err == nil {
				v = filepath.Join(root, filepath.FromSlash(v))
			}
		}
		if _, err := os.Stat(v); err != nil {
			t.Fatalf("FC_AB_PREFIX_EXE=%s: %v", v, err)
		}
		out = append(out, side{
			Name: "ours-asbuilt", Exe: v, Tracked: "gconverter,gconverter-launcher,ffmpeg",
			Ours: true, Pool: 0, NaturalExit: true, AppImages: []string{"gconverter.exe"},
		})
	}
	if filter != "" { // keep only filtered names (the two ours sides are appended unconditionally)
		var kept []side
		for _, s := range out {
			if notify(s.Name) {
				kept = append(kept, s)
			}
		}
		out = kept
	}
	return out
}

// resolveExeOrEnv: FC_AB_OURS_EXE overrides the measured gconverter path (used for the
// pre-fix vs post-fix comparison without clobbering build/bin between phases).
func resolveExeOrEnv(t *testing.T) string {
	if v := os.Getenv("FC_AB_OURS_EXE"); v != "" {
		if _, err := os.Stat(v); err != nil {
			t.Fatalf("FC_AB_OURS_EXE=%s: %v", v, err)
		}
		return v
	}
	return resolveExe(t, "gconverter.exe")
}

func TestABToWebp(t *testing.T) {
	mustABEnv(t)
	runSuite(t, "To Webp", "webp", "webp")
}

func TestABScale25ToJpg(t *testing.T) {
	mustABEnv(t)
	if !abSuitesHas("scale25") {
		t.Skip("FC_AB_SUITES excludes scale25")
	}
	runSuite(t, "Scale 25%/To Jpg", "scale25", "jpg")
}

func abSuitesHas(name string) bool {
	v := os.Getenv("FC_AB_SUITES")
	if v == "" {
		return false // extra suites run only when explicitly selected
	}
	for _, p := range strings.Split(v, ",") {
		if strings.TrimSpace(p) == name {
			return true
		}
	}
	return false
}

func runSuite(t *testing.T, preset, suite, outExt string) {
	t.Helper()
	count := abCount()
	oRoot, mRoot := datasetRoots(count)
	origFiles, err := ensureDataset(oRoot, count)
	if err != nil {
		t.Fatalf("original dataset: %v", err)
	}
	oursFiles, err := ensureDataset(mRoot, count)
	if err != nil {
		t.Fatalf("ours dataset: %v", err)
	}
	if len(origFiles) != count || len(oursFiles) != count {
		t.Fatalf("dataset sizes %d/%d != %d", len(origFiles), len(oursFiles), count)
	}

	// Pre-flight: no app instances of either program may be running.
	for _, img := range []string{"FileConverter.exe", "gconverter.exe"} {
		if n := countImage(t, img); n != 0 {
			t.Fatalf("%d %s process(es) running — close them first", n, img)
		}
	}

	var all []measurement
	for _, s := range sides(t) {
		files := oursFiles
		if s.Name == "original" {
			files = origFiles
		}
		for run := 1; run <= abRuns(); run++ {
			m := runMeasured(t, s, files, preset, outExt, abTimeout(), run)
			all = append(all, m)
		}
	}
	writeResults(t, suite, all)
	summary(t, suite, all)
}

// ---- results output ------------------------------------------------------------------------

type sideSummary struct {
	Side       string    `json:"side"`
	Runs       []runMini `json:"runs"`
	MedianWall float64   `json:"median_wall_s"`
	MedianTP   float64   `json:"median_img_per_s"`
	MedianPeak float64   `json:"median_peak_core_mb"`
	AllOK      bool      `json:"all_runs_complete"`
}

type runMini struct {
	Run        int     `json:"run"`
	Wall       float64 `json:"wall_s"`
	Throughput float64 `json:"img_per_s"`
	PeakCoreMB float64 `json:"peak_core_mb"`
	PeakAllMB  float64 `json:"peak_all_mb"`
	Outputs    int     `json:"outputs"`
	Missing    int     `json:"missing"`
	BadDims    int     `json:"bad_dims"`
	BadSig     int     `json:"bad_sig"`
	BadTs      int     `json:"bad_ts"`
	Natural    bool    `json:"natural_exit"`
	Leftover   int     `json:"leftover"`
	Note       string  `json:"note,omitempty"`
}

func writeResults(t *testing.T, suite string, all []measurement) {
	t.Helper()
	dir := filepath.Join(".", "results")
	_ = os.MkdirAll(dir, 0o755)
	name := filepath.Join(dir, fmt.Sprintf("ab-%s-%s.json", suite, time.Now().UTC().Format("20060102-150405")))
	data, err := json.MarshalIndent(all, "", " ")
	if err != nil {
		t.Logf("marshal results: %v", err)
		return
	}
	if err := os.WriteFile(name, data, 0o644); err != nil {
		t.Logf("write results: %v", err)
		return
	}
	t.Logf("results written: %s", name)
}

func summary(t *testing.T, suite string, all []measurement) {
	t.Helper()
	bySide := map[string][]measurement{}
	var order []string
	for _, m := range all {
		if _, ok := bySide[m.Side]; !ok {
			order = append(order, m.Side)
		}
		bySide[m.Side] = append(bySide[m.Side], m)
	}
	summaries := make([]sideSummary, 0, len(order))
	for _, name := range order {
		ms := bySide[name]
		ss := sideSummary{Side: name, AllOK: true}
		walls := make([]float64, 0, len(ms))
		tps := make([]float64, 0, len(ms))
		peaks := make([]float64, 0, len(ms))
		for _, m := range ms {
			ss.Runs = append(ss.Runs, runMini{
				Run: m.Run, Wall: m.WallSeconds, Throughput: m.Throughput,
				PeakCoreMB: m.PeakCoreMB, PeakAllMB: m.PeakAllMB,
				Outputs: m.NewOutputs, Missing: m.Missing, BadDims: m.BadDims,
				BadSig: m.BadSig, BadTs: m.BadTs, Natural: m.NaturalExit,
				Leftover: m.LeftoverApp + m.LeftoverFF, Note: m.Note,
			})
			walls = append(walls, m.WallSeconds)
			tps = append(tps, m.Throughput)
			peaks = append(peaks, m.PeakCoreMB)
			ss.AllOK = ss.AllOK && m.Missing == 0 && m.LeftoverApp == 0 && m.Note == ""
		}
		ss.MedianWall = median(walls)
		ss.MedianTP = median(tps)
		ss.MedianPeak = median(peaks)
		summaries = append(summaries, ss)
	}
	for _, ss := range summaries {
		t.Logf("SUMMARY[%s/%s] median wall=%.2fs throughput=%.2f img/s peak-core=%.1fMB complete=%v",
			suite, ss.Side, ss.MedianWall, ss.MedianTP, ss.MedianPeak, ss.AllOK)
	}
}

func median(vals []float64) float64 {
	if len(vals) == 0 {
		return 0
	}
	v := append([]float64(nil), vals...)
	sort.Float64s(v)
	n := len(v)
	if n%2 == 1 {
		return v[n/2]
	}
	return (v[n/2-1] + v[n/2]) / 2
}
