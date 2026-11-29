//go:build windows

package stress

import (
	"bytes"
	"encoding/csv"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// repoExe returns <repo>/build/bin/<name>, walking up from the test CWD (never retyping the
// Unicode workspace path — CRUSH.md § 2).
func repoExe(t *testing.T, name string) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 6 && dir != ""; i++ {
		cand := filepath.Join(dir, "build", "bin", name)
		if st, err := os.Stat(cand); err == nil && st.Size() > 0 {
			return cand
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	t.Fatalf("%s not found under build/bin (run the G7 builds first)", name)
	return ""
}

// childEnv strips the middleware env override so a spawned exe MUST resolve tools through its
// own § 7.6 exe-dir/legacy-middleware walk — exactly the production behaviour under test.
// It also FORCES the run-folder grouping off (GCONVERTER_GROUP_OUTPUTS=0): every exe scenario
// here asserts co-located outputs, while the shipped default is ON (see grouping_test.go for
// the dedicated grouping-ON proof).
func childEnv(t *testing.T) []string {
	t.Helper()
	var out []string
	for _, kv := range os.Environ() {
		if strings.HasPrefix(kv, "FILE_CONVERTER_GO_MIDDLEWARE=") ||
			strings.HasPrefix(kv, "FC_QA_STRESS=") ||
			strings.HasPrefix(kv, "FC_QA_FFMPEG=") ||
			strings.HasPrefix(kv, "GCONVERTER_GROUP_OUTPUTS=") {
			continue
		}
		out = append(out, kv)
	}
	return append(out, "GCONVERTER_GROUP_OUTPUTS=0")
}

// launch starts the production exe hidden (it is a -H windowsgui binary; exec from here never
// shows a console for it) and returns the process plus a RAM sampler that tracks the combined
// working set of every gconverter.exe / gconverter-launcher.exe / ffmpeg.exe child on the
// machine (poll-interval tasklist snapshot — the -race-less toolchain's substitute for runtime
// metrics; powershell Get-Counter is avoided for startup cost).
type guiProc struct {
	Cmd     *exec.Cmd
	sampler *ramSampler
	stop    chan struct{}
	done    chan struct{}
}

func launch(t *testing.T, exe string, args ...string) *guiProc {
	t.Helper()
	cmd := exec.Command(exe, args...)
	cmd.Env = childEnv(t)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatalf("launch %s: %v", exe, err)
	}
	s := newRAMSampler(t, "gconverter.exe", "gconverter-launcher.exe", "ffmpeg.exe", "gswin64c.exe")
	p := &guiProc{Cmd: cmd, sampler: s, stop: make(chan struct{}), done: make(chan struct{})}
	go func() {
		s.Run(p.stop)
		close(p.done)
	}()
	return p
}

// PeakMB reports the highest observed combined working set in MB (rounded up).
func (p *guiProc) PeakMB() float64 { return float64(p.sampler.PeakBytes()) / (1024 * 1024) }

// Samples returns the per-interval combined working-set series in MB.
func (p *guiProc) Samples() []int64 { return p.sampler.Samples() }

// Close politely terminates the GUI (WM_CLOSE via taskkill, fallback /F) and stops the sampler.
func (p *guiProc) Close(t *testing.T) {
	t.Helper()
	close(p.stop)
	<-p.done
	if p.Cmd.Process == nil {
		return
	}
	pid := strconv.Itoa(p.Cmd.Process.Pid)
	kill := exec.Command("taskkill", "/PID", pid)
	kill.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	_ = kill.Run()
	waitDone := make(chan error, 1)
	go func() { waitDone <- p.Cmd.Wait() }()
	select {
	case <-waitDone:
	case <-time.After(10 * time.Second):
		force := exec.Command("taskkill", "/F", "/PID", pid)
		force.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
		_ = force.Run()
		<-waitDone
	}
}

// ---- tasklist-based helpers ----

func tasklistRows(t *testing.T) [][]string {
	t.Helper()
	cmd := exec.Command("tasklist", "/FO", "CSV", "/NH")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	out, err := cmd.Output()
	if err != nil {
		t.Logf("tasklist failed: %v", err)
		return nil
	}
	r := csv.NewReader(bytes.NewReader(out))
	r.FieldsPerRecord = -1
	rows, err := r.ReadAll()
	if err != nil && len(rows) == 0 {
		return nil
	}
	return rows
}

// countProcess returns how many processes carry the given image name (case-insensitive).
func countProcess(t *testing.T, image string) int {
	t.Helper()
	n := 0
	for _, row := range tasklistRows(t) {
		if len(row) > 0 && strings.EqualFold(row[0], image) {
			n++
		}
	}
	return n
}

type ramSampler struct {
	names   []string
	mu      sync.Mutex
	peak    int64
	samples []int64
}

func newRAMSampler(t *testing.T, names ...string) *ramSampler {
	return &ramSampler{names: names}
}

func (s *ramSampler) Run(stop <-chan struct{}) {
	tick := time.NewTicker(300 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-stop:
			return
		case <-tick.C:
			total := int64(0)
			cmd := exec.Command("tasklist", "/FO", "CSV", "/NH")
			cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
			out, err := cmd.Output()
			if err != nil {
				continue
			}
			r := csv.NewReader(bytes.NewReader(out))
			r.FieldsPerRecord = -1
			rows, _ := r.ReadAll()
			for _, row := range rows {
				if len(row) < 5 {
					continue
				}
				match := false
				for _, n := range s.names {
					if strings.EqualFold(row[0], n) {
						match = true
						break
					}
				}
				if !match {
					continue
				}
				kb := parseKB(row[len(row)-1])
				total += kb * 1024
			}
			s.mu.Lock()
			s.samples = append(s.samples, total)
			if total > s.peak {
				s.peak = total
			}
			s.mu.Unlock()
		}
	}
}

// parseKB parses tasklist's "17,340 K" style RSS column under any thousand-separator locale.
// PeakBytes / Samples are safe to read while Run samples (guarded by ramSampler.mu).
func (s *ramSampler) PeakBytes() int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.peak
}

func (s *ramSampler) Samples() []int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]int64(nil), s.samples...)
}

func parseKB(cell string) int64 {
	cell = strings.TrimSpace(cell)
	cell = strings.TrimSuffix(cell, " K")
	cell = strings.ReplaceAll(cell, ",", "")
	cell = strings.ReplaceAll(cell, ".", "")
	v, err := strconv.ParseInt(strings.TrimSpace(cell), 10, 64)
	if err != nil {
		return 0
	}
	return v
}

// ---- list files / outputs ----

// WriteListFile writes the --input-files list EXACTLY like the legacy extension: UTF-8 without
// BOM, one path per line, CRLF terminators (StreamWriter.WriteLine parity).
func WriteListFile(t *testing.T, dir, name string, paths []string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, name)
	var b strings.Builder
	for _, p := range paths {
		b.WriteString(p)
		b.WriteString("\r\n")
	}
	if err := os.WriteFile(path, []byte(b.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// OutputFor maps an input path to the default-template output path (template "(p)(f)" —
// same folder, same file name, new extension).
func OutputFor(input, outExt string) string {
	return strings.TrimSuffix(input, filepath.Ext(input)) + "." + outExt
}

func exists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir() && st.Size() > 0
}

func firstLineOf(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}

// runCmd executes exe with args synchronously (hidden console) and returns (exitcode, combined
// stdout+stderr). Env strips the middleware override so the child resolves tools itself.
func runCmd(t *testing.T, exe string, args ...string) (int, string) {
	t.Helper()
	cmd := exec.Command(exe, args...)
	cmd.Env = childEnv(t)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	var buf bytes.Buffer
	cmd.Stdout = &buf
	cmd.Stderr = &buf
	err := cmd.Run()
	rc := 0
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			rc = ee.ExitCode()
		} else {
			return -1, err.Error()
		}
	}
	return rc, buf.String()
}
