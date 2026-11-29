//go:build windows

package perf

// Measurement machinery for the A/B benchmark (docs/PERF_AB_REPORT.md).
//
// Design notes:
//   - Both apps CLONE the source UTC timestamps onto outputs, so file mtimes are NOT a usable
//     completion clock; the original side is measured by OUTPUT-POLL detection (500 ms cadence),
//     ours by NATURAL PROCESS EXIT (isolated Settings.user.xml flips
//     ExitApplicationWhenConversionsFinished=true / duration=0 — measurement convenience only,
//     pool value untouched per variant).
//   - RAM: one persistent powershell.exe runs ram-sampler.ps1 (Get-Process WorkingSet64 every
//     200 ms), core = app process(es) + ffmpeg children; msedgewebview2 tracked separately
//     because the legacy WPF app has no webview — both numbers are reported.
//   - The user's REAL %LOCALAPPDATA%\FileConverter\Settings.user.xml is only ever READ; its
//     SHA-256 is asserted before/after every ORIGINAL run. Our side runs against an ISOLATED
//     LOCALAPPDATA (config/store.go honors the env var) so nothing touches the user profile.
//   - The ORIGINAL cannot be redirected (.NET SHGetFolderPath ignores LOCALAPPDATA), so it runs
//     exactly as installed (pool=2 from the user settings). Killing is scoped to the process
//     tree we launched (CIM descendant walk), never blanket-by-image for ffmpeg.

import (
	"bufio"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"fmt"
	"image"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/apkgap/gconverter/internal/config"

	_ "golang.org/x/image/webp" // DecodeConfig for webp outputs
)

// side describes one measured runner configuration.
type side struct {
	Name string // "original" | "ours-default" | "ours-pool28" | ...
	Exe  string // full path to the exe to launch
	// Tracked is the comma list passed to ram-sampler.ps1 -Names.
	Tracked string
	// Ours builds an isolated LOCALAPPDATA whose Settings.user.xml forces Pool (0 = keep the
	// copied value) and enables natural exit (Exit=true, Duration=0). The ORIGINAL side keeps
	// Ours=false: ambient env, its own installed settings, poll-then-kill.
	Ours bool
	Pool int
	// NaturalExit waits for the process to exit by itself (ours); false = poll outputs then
	// kill the tree (the original never auto-exits with ExitApplicationWhenConversionsFinished
	// =false in the user settings).
	NaturalExit bool
	// DismissErrorDialogs runs dismiss-dialogs.ps1 against the launched pid (the ORIGINAL side
	// only — legacy Debug.LogError modals block its UI thread; the dialog itself is a
	// compatibility defect found by this harness and reported honestly).
	DismissErrorDialogs bool
	// ExtraEnv appends NAME=value entries to the child environment (batch-fan kill switch…).
	ExtraEnv []string
	// AppImages are tasklist image names counted for leftovers after the run.
	AppImages []string
}

type measurement struct {
	Side        string    `json:"side"`
	Preset      string    `json:"preset"`
	Run         int       `json:"run"`
	WallSeconds float64   `json:"wall_seconds"`
	Throughput  float64   `json:"img_per_s"`
	PeakCoreMB  float64   `json:"peak_core_mb"`
	PeakWebMB   float64   `json:"peak_web_mb"`
	PeakAllMB   float64   `json:"peak_all_mb"`
	Samples     int       `json:"ram_samples"`
	Inputs      int       `json:"inputs"`
	NewOutputs  int       `json:"new_outputs"`
	Missing     int       `json:"integrity_missing"`
	BadDims     int       `json:"integrity_dims"`
	BadSig      int       `json:"integrity_sig"`
	BadTs       int       `json:"integrity_ts"`
	NaturalExit bool      `json:"natural_exit"`
	ExitCode    int       `json:"exit_code"`
	LeftoverApp int       `json:"leftover_app_procs"`
	LeftoverFF  int       `json:"leftover_ffmpeg_procs"`
	OutBytesAvg float64   `json:"out_bytes_avg"`
	OutBytesSum int64     `json:"out_bytes_sum"`
	FinishedAt  time.Time `json:"finished_at"`
	Note        string    `json:"note,omitempty"`
}

func abEnvBase() []string {
	var out []string
	for _, kv := range os.Environ() {
		switch {
		case strings.HasPrefix(kv, "FILE_CONVERTER_GO_MIDDLEWARE="),
			strings.HasPrefix(kv, "GCONVERTER_MIDDLEWARE="),
			strings.HasPrefix(kv, "FC_QA_STRESS="),
			strings.HasPrefix(kv, "FC_QA_FFMPEG="),
			strings.HasPrefix(kv, "FC_QA_COUNT="):
			// Strip QA/middleware overrides: production resolution (§7.6 walk) must run for real.
			continue
		}
		out = append(out, kv)
	}
	return out
}

func hiddenAttr() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
}

// ---- user settings integrity guard -------------------------------------------------------

func realUserSettingsPath() string {
	local := os.Getenv("LOCALAPPDATA")
	if local == "" {
		return ""
	}
	return filepath.Join(local, "FileConverter", "Settings.user.xml")
}

func sha256File(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return strings.ToUpper(hex.EncodeToString(h.Sum(nil))), nil
}

// ensureLegacyRegistryFormat repairs the SHARED %LOCALAPPDATA%\FileConverter\Registry.xml when
// its LastUpdateCheckDate entry holds a non-numeric value — pre-fix GConverter builds wrote
// RFC3339 there, and the ORIGINAL app's Registry.GetValue<long> then aborts every conversion run
// behind a modal "Can't convert registry value" error (A/B harness finding C-1,
// docs/PERF_AB_REPORT.md). Returns a note ("" when nothing was done); a one-time backup of the
// original bytes lands next to %TEMP%. The user's Settings.user.xml is never touched here.
func ensureLegacyRegistryFormat(t *testing.T) string {
	t.Helper()
	path := realRegistryXMLPath()
	if path == "" {
		return ""
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	s := string(data)
	re := regexp.MustCompile(`(?s)(<Entry Key="LastUpdateCheckDate">)([^<]*)(</Entry>)`)
	m := re.FindStringSubmatch(s)
	if m == nil {
		return ""
	}
	v := strings.TrimSpace(m[2])
	if v == "" {
		return ""
	}
	if _, perr := strconv.ParseInt(v, 10, 64); perr == nil {
		return "" // already legacy FILETIME text
	}
	ts, perr := time.Parse(time.RFC3339, v)
	if perr != nil {
		return "registry LastUpdateCheckDate unparsable by both formats: " + v
	}
	bak := filepath.Join(os.TempDir(), "Registry.xml.iso-value-backup")
	if _, eerr := os.Stat(bak); eerr != nil {
		_ = os.WriteFile(bak, data, 0o644)
	}
	fixed := re.ReplaceAllString(s, m[1]+config.FormatFileTime(ts.UTC())+m[3])
	if werr := os.WriteFile(path, []byte(fixed), 0o644); werr != nil {
		return "registry repair write failed: " + werr.Error()
	}
	return fmt.Sprintf("repaired Registry.xml LastUpdateCheckDate ISO(%s)->FILETIME; backup %s", v, bak)
}

func realRegistryXMLPath() string {
	local := os.Getenv("LOCALAPPDATA")
	if local == "" {
		return ""
	}
	return filepath.Join(local, "FileConverter", "Registry.xml")
}

// ---- isolated LOCALAPPDATA for OUR runs ---------------------------------------------------

// buildIsolatedSettings creates <temp>\fc-ab-local-<tag>\ with FileConverter\Settings.user.xml
// derived from the user's real settings (read-only copy) with pool/exit overrides applied.
// Falls back to the repo's assets/Settings.default.xml when the user file is unavailable.
func buildIsolatedSettings(t *testing.T, tag string, pool int) string {
	t.Helper()
	root := filepath.Join(os.TempDir(), fmt.Sprintf("fc-ab-local-%s-%d", tag, time.Now().UnixNano()))
	dir := filepath.Join(root, "FileConverter")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir isolated localappdata: %v", err)
	}
	src := realUserSettingsPath()
	data, err := os.ReadFile(src)
	if err != nil {
		repo, rerr := repoRoot()
		if rerr != nil {
			t.Fatalf("read user settings (%v) and repo root: %v", err, rerr)
		}
		data, err = os.ReadFile(filepath.Join(repo, "assets", "Settings.default.xml"))
		if err != nil {
			t.Fatalf("read fallback default settings: %v", err)
		}
	}
	s := string(data)
	if pool > 0 {
		s = replaceTag(s, "MaximumNumberOfSimultaneousConversions", strconv.Itoa(pool))
	}
	s = replaceTag(s, "ExitApplicationWhenConversionsFinished", "true")
	s = replaceTag(s, "DurationBetweenEndOfConversionsAndApplicationExit", "0")
	out := filepath.Join(dir, "Settings.user.xml")
	if err := os.WriteFile(out, []byte(s), 0o644); err != nil {
		t.Fatalf("write isolated settings: %v", err)
	}
	return root
}

var tagCache = map[string]*regexp.Regexp{}

func replaceTag(s, tag, value string) string {
	re, ok := tagCache[tag]
	if !ok {
		re = regexp.MustCompile(`(?s)<` + tag + `>.*?</` + tag + `>`)
		tagCache[tag] = re
	}
	repl := "<" + tag + ">" + value + "</" + tag + ">"
	if re.MatchString(s) {
		return re.ReplaceAllString(s, repl)
	}
	// Element absent (e.g. ExitApp in the shipped default catalog): inject after the root tag.
	if i := strings.Index(s, "SerializationVersion=\"4\">"); i >= 0 {
		j := i + len("SerializationVersion=\"4\">")
		return s[:j] + "\n    " + repl + s[j:]
	}
	return s
}

func repoRoot() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for i := 0; i < 6 && dir != ""; i++ {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return "", fmt.Errorf("go.mod not found by ancestor walk")
}

// ---- output planning ----------------------------------------------------------------------

// expectedOutput maps one input spec to the slot the "(p)(f)" template + legacy/Go UniquePath
// " (2)" rule produce (inputs already carrying the output extension get the " (2)" suffix).
func expectedOutput(spec FileSpec, outExt string) string {
	stem := strings.TrimSuffix(spec.Path, filepath.Ext(spec.Path))
	if strings.EqualFold(filepath.Ext(spec.Path), "."+outExt) {
		return stem + " (2)." + outExt
	}
	return stem + "." + outExt
}

func writeListFile(t *testing.T, dir, name string, paths []string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(strings.Join(paths, "\n")), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// ---- RAM sampler --------------------------------------------------------------------------

type ramSampler struct {
	cmd      *exec.Cmd
	csvPath  string
	stopPath string
	stopped  bool
	peakCore int64
	peakWeb  int64
	rows     int
}

func startRAMSampler(t *testing.T, tracked string, maxSeconds int) *ramSampler {
	t.Helper()
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(cwd, "ram-sampler.ps1")
	if _, err := os.Stat(script); err != nil {
		t.Fatalf("ram-sampler.ps1 next to the test package: %v", err)
	}
	s := &ramSampler{
		csvPath:  filepath.Join(os.TempDir(), fmt.Sprintf("fc-ab-ram-%d.csv", time.Now().UnixNano())),
		stopPath: filepath.Join(os.TempDir(), fmt.Sprintf("fc-ab-ram-%d.stop", time.Now().UnixNano())),
	}
	cmd := exec.Command("powershell.exe", "-NoProfile", "-ExecutionPolicy", "Bypass", "-File", script,
		"-Names", tracked, "-IntervalMs", "200", "-Csv", s.csvPath, "-StopFile", s.stopPath,
		"-MaxSeconds", strconv.Itoa(maxSeconds))
	cmd.SysProcAttr = hiddenAttr()
	if err := cmd.Start(); err != nil {
		t.Fatalf("start ram sampler: %v", err)
	}
	s.cmd = cmd
	return s
}

func (s *ramSampler) stop(t *testing.T) {
	t.Helper()
	if s.stopped {
		return
	}
	s.stopped = true
	_ = os.WriteFile(s.stopPath, []byte("stop"), 0o644)
	done := make(chan error, 1)
	go func() { done <- s.cmd.Wait() }()
	select {
	case <-done:
	case <-time.After(15 * time.Second):
		_ = s.cmd.Process.Kill()
	}
	s.parse(t)
	_ = os.Remove(s.stopPath)
}

func (s *ramSampler) parse(t *testing.T) {
	t.Helper()
	f, err := os.Open(s.csvPath)
	if err != nil {
		t.Logf("ram csv missing: %v", err)
		return
	}
	defer f.Close()
	r := csv.NewReader(bufio.NewReader(f))
	r.FieldsPerRecord = -1
	first := true
	for {
		row, err := r.Read()
		if err != nil {
			break
		}
		if first {
			first = false
			if len(row) > 0 && row[0] == "unix_ms" {
				continue
			}
		}
		if len(row) < 3 {
			continue
		}
		core, e1 := strconv.ParseInt(row[1], 10, 64)
		web, e2 := strconv.ParseInt(row[2], 10, 64)
		if e1 != nil || e2 != nil {
			continue
		}
		s.rows++
		if core > s.peakCore {
			s.peakCore = core
		}
		if web > s.peakWeb {
			s.peakWeb = web
		}
	}
	_ = os.Remove(s.csvPath)
}

// ---- process helpers ----------------------------------------------------------------------

func countImage(t *testing.T, image string) int {
	t.Helper()
	cmd := exec.Command("tasklist", "/FI", "IMAGENAME eq "+image, "/FO", "CSV", "/NH")
	cmd.SysProcAttr = hiddenAttr()
	out, err := cmd.Output()
	if err != nil {
		return 0
	}
	n := 0
	for _, line := range strings.Split(string(out), "\n") {
		if strings.Contains(strings.ToLower(line), strings.ToLower(`"`+image+`"`)) {
			n++
		}
	}
	return n
}

// killTree stops the process we launched plus its WHOLE descendant chain (FileConverter.exe →
// ffmpeg.exe children survive a parent kill, so the chain must be walked via CIM) and then the
// root itself.
func killTree(t *testing.T, pid int) {
	t.Helper()
	ps := fmt.Sprintf(`
$kids = @()
$queue = New-Object System.Collections.Generic.Queue[int]
$queue.Enqueue(%d)
while ($queue.Count -gt 0) {
  $cur = $queue.Dequeue()
  $children = Get-CimInstance Win32_Process -Filter ("ParentProcessId=" + $cur) -ErrorAction SilentlyContinue
  foreach ($c in $children) { $kids += $c.ProcessId; $queue.Enqueue($c.ProcessId) }
}
foreach ($k in $kids) { Stop-Process -Id $k -Force -ErrorAction SilentlyContinue }
Stop-Process -Id %d -Force -ErrorAction SilentlyContinue
`, pid, pid)
	cmd := exec.Command("powershell.exe", "-NoProfile", "-ExecutionPolicy", "Bypass", "-Command", ps)
	cmd.SysProcAttr = hiddenAttr()
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Logf("killTree(pid=%d) rc=%v out=%.300s", pid, err, string(out))
	}
}

// waitGone polls until zero processes of the given image remain (or the deadline passes).
func waitGone(t *testing.T, image string, d time.Duration) bool {
	t.Helper()
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		if countImage(t, image) == 0 {
			return true
		}
		time.Sleep(250 * time.Millisecond)
	}
	return countImage(t, image) == 0
}

// ---- integrity ----------------------------------------------------------------------------

type integrityResult struct {
	missing, badDims, badSig, badTs int
	bytesSum                        int64
	avgBytes                        float64
}

func checkIntegrity(t *testing.T, files []FileSpec, outExt string, expectDims func(FileSpec) [2]int) integrityResult {
	t.Helper()
	var res integrityResult
	n := 0
	for _, spec := range files {
		out := expectedOutput(spec, outExt)
		st, err := os.Stat(out)
		if err != nil || st.Size() == 0 {
			res.missing++
			continue
		}
		n++
		res.bytesSum += st.Size()
		f, oerr := os.Open(out)
		if oerr != nil {
			res.missing++
			continue
		}
		cfg, format, derr := image.DecodeConfig(f)
		head := make([]byte, 12)
		_, _ = f.ReadAt(head, 0)
		f.Close()
		if derr != nil {
			res.badSig++
			continue
		}
		if outExt == "webp" && (string(head[0:4]) != "RIFF" || string(head[8:12]) != "WEBP") {
			res.badSig++
		}
		if outExt == "jpg" && format != "jpeg" {
			res.badSig++
		}
		if expectDims != nil {
			want := expectDims(spec)
			if cfg.Width != want[0] || cfg.Height != want[1] {
				res.badDims++
			}
		}
		if !st.ModTime().UTC().Equal(historical) {
			res.badTs++
		}
	}
	if n > 0 {
		res.avgBytes = float64(res.bytesSum) / float64(n)
	}
	return res
}

// newOutputCount counts files under dir whose extension is outExt and which are NOT inputs
// (naming-robust completion signal for the ORIGINAL side).
func newOutputCount(dir, outExt string, inputs map[string]bool) int {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0
	}
	n := 0
	for _, e := range entries {
		name := e.Name()
		if !strings.HasSuffix(strings.ToLower(name), "."+outExt) {
			continue
		}
		full := filepath.Join(dir, name)
		if inputs[strings.ToLower(full)] {
			continue
		}
		if st, serr := e.Info(); serr == nil && st.Size() > 0 {
			n++
		}
	}
	return n
}

func inputSetOf(files []FileSpec) map[string]bool {
	m := make(map[string]bool, len(files))
	for _, f := range files {
		m[strings.ToLower(f.Path)] = true
	}
	return m
}

// ---- the measured run ----------------------------------------------------------------------

func runMeasured(t *testing.T, s side, files []FileSpec, preset, outExt string, maxWall time.Duration, run int) measurement {
	t.Helper()
	m := measurement{Side: s.Name, Preset: preset, Inputs: len(files), Run: run}

	dir := filepath.Dir(files[0].Path)
	inputs := inputSetOf(files)
	paths := make([]string, 0, len(files))
	for _, f := range files {
		paths = append(paths, f.Path)
	}

	// Pre-clean: remove ALL outputs of this extension (not just the expected names) so a
	// crashed earlier run cannot inflate the "new files" poll. Input files never carry the
	// " (N)" suffix; same-extension inputs are skipped via the input set.
	if entries, err := os.ReadDir(dir); err == nil {
		for _, e := range entries {
			name := e.Name()
			if !strings.HasSuffix(strings.ToLower(name), "."+outExt) {
				continue
			}
			full := filepath.Join(dir, name)
			if inputs[strings.ToLower(full)] {
				continue
			}
			_ = os.Remove(full)
		}
	}

	listDir := filepath.Join(os.TempDir(), "fc-ab-lists")
	list := writeListFile(t, listDir, fmt.Sprintf("list-%s.txt", s.Name), paths)

	// Settings isolation for our side; integrity guard for the original side.
	var isolated string
	var shaBefore, shaAfter string
	if s.Ours {
		isolated = buildIsolatedSettings(t, s.Name, s.Pool)
	} else {
		p := realUserSettingsPath()
		shaBefore, _ = sha256File(p)
		if note := ensureLegacyRegistryFormat(t); note != "" {
			t.Logf("COMPAT %s", note)
			m.Note = note
		}
	}

	env := abEnvBase()
	if isolated != "" {
		replaced := false
		for i, kv := range env {
			if strings.HasPrefix(strings.ToUpper(kv), "LOCALAPPDATA=") {
				env[i] = "LOCALAPPDATA=" + isolated
				replaced = true
				break
			}
		}
		if !replaced {
			env = append(env, "LOCALAPPDATA="+isolated)
		}
		// Keep the WebView2 runtime cache OUT of the exe folder (its default landing spot);
		// identical location for every ours run so cache warmth is equal across variants.
		env = append(env, "WEBVIEW2_USER_DATA_FOLDER="+filepath.Join(isolated, "webview2"))
	}
	env = append(env, s.ExtraEnv...)

	ffBaseline := countImage(t, "ffmpeg.exe")
	appBaseline := 0
	for _, img := range s.AppImages {
		appBaseline += countImage(t, img)
	}
	if appBaseline != 0 {
		t.Fatalf("%s: %d app process(es) already running — close them before the A/B run", s.Name, appBaseline)
	}

	sampler := startRAMSampler(t, s.Tracked, int(maxWall.Seconds())+120)

	t0 := time.Now()
	cmd := exec.Command(s.Exe, "--conversion-preset", preset, "--input-files", list)
	cmd.Env = env
	cmd.SysProcAttr = hiddenAttr()
	if err := cmd.Start(); err != nil {
		sampler.stop(t)
		t.Fatalf("launch %s: %v", s.Name, err)
	}
	pid := cmd.Process.Pid

	var dismiss *exec.Cmd
	var dismissStop string
	if s.DismissErrorDialogs {
		cwd, cerr := os.Getwd()
		if cerr != nil {
			t.Fatal(cerr)
		}
		dismissStop = filepath.Join(os.TempDir(), fmt.Sprintf("fc-ab-dismiss-%d.stop", time.Now().UnixNano()))
		dismiss = exec.Command("powershell.exe", "-NoProfile", "-ExecutionPolicy", "Bypass", "-File",
			filepath.Join(cwd, "dismiss-dialogs.ps1"), "-TargetPid", strconv.Itoa(pid),
			"-StopFile", dismissStop, "-MaxSeconds", strconv.Itoa(int(maxWall.Seconds())+120))
		dismiss.SysProcAttr = hiddenAttr()
		if err := dismiss.Start(); err != nil {
			t.Logf("dismiss watcher failed to start: %v", err)
			dismiss = nil
		}
	}
	stopDismiss := func() {
		if dismiss == nil {
			return
		}
		_ = os.WriteFile(dismissStop, []byte("stop"), 0o644)
		done := make(chan error, 1)
		go func() { done <- dismiss.Wait() }()
		select {
		case <-done:
		case <-time.After(10 * time.Second):
			_ = dismiss.Process.Kill()
		}
		_ = os.Remove(dismissStop)
	}

	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()

	if s.NaturalExit {
		select {
		case werr := <-exited:
			m.WallSeconds = time.Since(t0).Seconds()
			m.NaturalExit = true
			m.ExitCode = exitCode(werr)
			stopDismiss()
		case <-time.After(maxWall):
			note := fmt.Sprintf("TIMEOUT waiting natural exit after %v", maxWall)
			m.Note += " | " + note
			t.Errorf("%s: %s — killing pid %d", s.Name, note, pid)
			sampler.stop(t) // measure the run window, not the cleanup
			stopDismiss()
			killTree(t, pid)
			m.WallSeconds = time.Since(t0).Seconds()
		}
	} else {
		target := len(files)
		sawFull := false
		earlyExit := false
		deadline := t0.Add(maxWall)
		for time.Now().Before(deadline) {
			if newOutputCount(dir, outExt, inputs) >= target {
				m.WallSeconds = time.Since(t0).Seconds()
				sawFull = true
				break
			}
			select {
			case werr := <-exited: // process died early (or exited on its own)
				m.WallSeconds = time.Since(t0).Seconds()
				m.ExitCode = exitCode(werr)
				m.Note += " | process exited before all outputs were detected"
				earlyExit = true
			case <-time.After(500 * time.Millisecond):
			}
			if earlyExit {
				break
			}
		}
		if !sawFull && !earlyExit {
			m.WallSeconds = time.Since(t0).Seconds()
			m.Note += fmt.Sprintf(" | TIMEOUT: only %d/%d outputs after %v", newOutputCount(dir, outExt, inputs), target, maxWall)
			t.Errorf("%s: %s", s.Name, m.Note)
		}
		stopDismiss()
		killTree(t, pid)
		for _, img := range s.AppImages {
			waitGone(t, img, 10*time.Second)
		}
	}

	sampler.stop(t)
	m.PeakCoreMB = float64(sampler.peakCore) / (1024 * 1024)
	m.PeakWebMB = float64(sampler.peakWeb) / (1024 * 1024)
	m.PeakAllMB = m.PeakCoreMB + m.PeakWebMB
	m.Samples = sampler.rows
	m.NewOutputs = newOutputCount(dir, outExt, inputs)
	if m.WallSeconds > 0 {
		m.Throughput = float64(m.NewOutputs) / m.WallSeconds
	}
	for _, img := range s.AppImages {
		m.LeftoverApp += countImage(t, img)
	}
	m.LeftoverFF = countImage(t, "ffmpeg.exe") - ffBaseline
	if m.LeftoverFF < 0 {
		m.LeftoverFF = 0
	}
	ig := checkIntegrity(t, files, outExt, nil)
	m.Missing, m.BadDims, m.BadSig, m.BadTs = ig.missing, ig.badDims, ig.badSig, ig.badTs
	m.OutBytesSum, m.OutBytesAvg = ig.bytesSum, ig.avgBytes
	m.FinishedAt = time.Now().UTC()

	// The list file: ours must delete it after ingestion (contract); the original may leave it.
	if _, err := os.Stat(list); err == nil && s.NaturalExit {
		m.Note += " | input list NOT deleted after ingestion"
	}
	_ = os.Remove(list)

	if isolated != "" {
		_ = os.RemoveAll(isolated)
	} else {
		shaAfter, _ = sha256File(realUserSettingsPath())
		if shaBefore != "" && shaAfter != "" && shaBefore != shaAfter {
			m.Note += " | USER SETTINGS CHANGED DURING ORIGINAL RUN"
			t.Errorf("USER SETTINGS MODIFIED by the original app: %s -> %s", shaBefore, shaAfter)
		}
		t.Logf("user Settings.user.xml sha before=%s after=%s (unchanged=%v)", shaBefore, shaAfter, shaBefore == shaAfter)
	}

	t.Logf("RESULT side=%s run=%d preset=%q inputs=%d outputs=%d wall=%.2fs throughput=%.2f img/s peakCore=%.1fMB peakWeb=%.1fMB peakAll=%.1fMB missing=%d dims=%d sig=%d ts=%d naturalExit=%v leftoverApp=%d leftoverFF=%d note=%q",
		m.Side, m.Run, m.Preset, m.Inputs, m.NewOutputs, m.WallSeconds, m.Throughput,
		m.PeakCoreMB, m.PeakWebMB, m.PeakAllMB, m.Missing, m.BadDims, m.BadSig, m.BadTs,
		m.NaturalExit, m.LeftoverApp, m.LeftoverFF, m.Note)
	return m
}

func exitCode(werr error) int {
	if werr == nil {
		return 0
	}
	var ee *exec.ExitError
	if asExit(werr, &ee) {
		return ee.ExitCode()
	}
	return -1
}

func asExit(err error, target **exec.ExitError) bool {
	if e, ok := err.(*exec.ExitError); ok {
		*target = e
		return true
	}
	return false
}
