package updater

// manager_test.go — the whole self-update pipeline against httptest fakes and temp folders:
// confirm gate, feed state mapping, download → sha256 verify → guarded unpack → staged, progress
// throttling, the swap simulation (dummy exe in a temp app folder), the deferred-swap path when
// the rename is blocked, rollback on copy failure, and startup cleanup. NO test touches the real
// network, %LOCALAPPDATA% or a real process.

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// ---------------------------------------------------------------------------
// helpers
// ---------------------------------------------------------------------------

func releaseZip(t *testing.T, versionFull string, extra map[string][]byte) []byte {
	t.Helper()
	root := "GConverter-" + versionFull + "-win64/"
	files := map[string][]byte{
		root + "gconverter.exe":          []byte("NEW-EXE-" + versionFull),
		root + "gconverter-launcher.exe": []byte("NEW-LAUNCHER-" + versionFull),
		root + "README.md":               []byte("# GConverter " + versionFull + "\n"),
	}
	for k, v := range extra {
		files[k] = v
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(content); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

type fakeEnv struct {
	srv      *httptest.Server
	staging  string
	appDir   string
	exe      string
	events   []Status
	evMu     sync.Mutex
	relaunch int
	exits    []int
	nowVal   time.Time
	nowMu    sync.Mutex
}

func (f *fakeEnv) addEvent(s Status) {
	f.evMu.Lock()
	f.events = append(f.events, s)
	f.evMu.Unlock()
}

func (f *fakeEnv) snapshotEvents() []Status {
	f.evMu.Lock()
	defer f.evMu.Unlock()
	out := make([]Status, len(f.events))
	copy(out, f.events)
	return out
}

// newEnv wires a fake GitHub (manifest + zip + checksums) on a loopback TLS server plus temp
// staging/app folders. zip == nil → the feed answers 404 (no published release). The running
// version is 2.2.0; the exe and one user file sit in the temp app folder.
func newEnv(t *testing.T, tag string, zip []byte) *fakeEnv {
	t.Helper()
	env := &fakeEnv{nowVal: time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)}
	mux := http.NewServeMux()
	var srv *httptest.Server
	mux.HandleFunc("/latest", func(w http.ResponseWriter, r *http.Request) {
		if zip == nil {
			http.NotFound(w, r)
			return
		}
		fmt.Fprintf(w, `{"tag_name":%q,"html_url":"https://github.com/apkgap/GConverter/releases/tag/%s","assets":[
			{"name":"GConverter-%s-win64.zip","size":%d,"browser_download_url":"%s/zip"},
			{"name":"checksums.txt","size":10,"browser_download_url":"%s/sums"}]}`,
			tag, tag, strings.TrimPrefix(tag, "v"), len(zip), srv.URL, srv.URL)
	})
	mux.HandleFunc("/sums", func(w http.ResponseWriter, r *http.Request) {
		if zip == nil {
			http.NotFound(w, r)
			return
		}
		sum := sha256.Sum256(zip)
		fmt.Fprintf(w, "%s  GConverter-%s-win64.zip\n", hex.EncodeToString(sum[:]), strings.TrimPrefix(tag, "v"))
	})
	mux.HandleFunc("/zip", func(w http.ResponseWriter, r *http.Request) {
		if zip == nil {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(zip)
	})
	srv = httptest.NewTLSServer(mux)
	t.Cleanup(srv.Close)
	env.srv = srv

	env.staging = t.TempDir()
	env.appDir = t.TempDir()
	env.exe = filepath.Join(env.appDir, "gconverter.exe")
	if err := os.WriteFile(env.exe, []byte("OLD-EXE"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(env.appDir, "Settings.user.xml"), []byte("<user-data/>"), 0o644); err != nil {
		t.Fatal(err) // must survive every operation untouched
	}
	return env
}

func (env *fakeEnv) manager(t *testing.T) *Manager {
	t.Helper()
	return env.managerWith(t, env.srv, env.srv.URL+"/latest")
}

func (env *fakeEnv) managerWith(t *testing.T, srv *httptest.Server, feed string) *Manager {
	t.Helper()
	return New(Options{
		FeedURL:      feed,
		Client:       srv.Client(),
		AllowedHosts: map[string]bool{"127.0.0.1": true},
		StagingDir:   func() string { return env.staging },
		AppDir:       func() string { return env.appDir },
		ExePath:      func() string { return env.exe },
		Current:      func() (int, int, int) { return 2, 2, 0 },
		Relaunch:     func() error { env.relaunch++; return nil },
		Exit:         func(code int) { env.exits = append(env.exits, code) },
		Flush:        func() {},
		Emit:         env.addEvent,
		Log:          func(string, ...any) {},
		Now:          func() time.Time { env.nowMu.Lock(); defer env.nowMu.Unlock(); return env.nowVal },
	})
}

func waitForState(t *testing.T, m *Manager, want string, timeout time.Duration) Status {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		st := m.Status()
		if st.State == want {
			return st
		}
		if st.State == StateError {
			t.Fatalf("reached error state while waiting for %s: %s", want, st.Error)
		}
		if time.Now().After(deadline) {
			t.Fatalf("never reached state %s (last: %+v)", want, st)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func mustFile(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return b
}

func fileExists(path string) bool { _, err := os.Stat(path); return err == nil }

// ---------------------------------------------------------------------------
// confirm gate + check states
// ---------------------------------------------------------------------------

func TestDownloadRequiresConfirmAndKnownRelease(t *testing.T) {
	env := newEnv(t, "v2.2.2", releaseZip(t, "2.2.2", nil))
	m := env.manager(t)

	if err := m.Download(context.Background(), false); err == nil ||
		!strings.Contains(err.Error(), "requires explicit user confirmation") {
		t.Fatalf("confirm=false must reject with the stable message, got %v", err)
	}
	if err := m.Download(context.Background(), true); err == nil ||
		!strings.Contains(err.Error(), "no update is known") {
		t.Fatalf("download without a feed check must reject honestly, got %v", err)
	}
}

func TestCheckStatesHappyAnd404(t *testing.T) {
	env := newEnv(t, "v2.2.2", releaseZip(t, "2.2.2", nil))
	m := env.manager(t)

	st := m.Status()
	if st.State != StateIdle || st.NewVersion != "" || st.CheckError != "" {
		t.Fatalf("fresh manager must be idle and silent: %+v", st)
	}
	if _, err := m.Check(context.Background()); err != nil {
		t.Fatalf("check: %v", err)
	}
	if rel := m.KnownRelease(); rel == nil || rel.Version != "2.2.2" {
		t.Fatalf("newer release must be remembered: %+v", rel)
	}
	st = m.Status()
	if st.NewVersion != "2.2.2" || st.AssetName != "GConverter-2.2.2-win64.zip" ||
		st.AssetSize == 0 || !st.HasChecksum || st.ChecksumSource != ChecksumSourceFile ||
		st.LastCheck == "" {
		t.Fatalf("release fields must surface for the pre-download UI: %+v", st)
	}

	// 404 feed → clean "cannot check / no release yet" state, never an error dialog
	dead := newEnv(t, "v2.2.2", nil)
	dm := dead.manager(t)
	_, err := dm.Check(context.Background())
	fe, ok := err.(*FeedError)
	if !ok || fe.Kind != FeedErrorNoRelease {
		t.Fatalf("404 must classify as no-release, got %v", err)
	}
	dst := dm.Status()
	if dst.State != StateIdle || !dst.NoRelease || dst.CheckError == "" || dst.NewVersion != "" {
		t.Fatalf("404 must leave an idle cannot-check state: %+v", dst)
	}
	if !strings.Contains(dst.CheckError, "no GitHub release") {
		t.Fatalf("404 check note must read as no-release, got %q", dst.CheckError)
	}
}

// ---------------------------------------------------------------------------
// download → verify → stage
// ---------------------------------------------------------------------------

func TestDownloadVerifyStageHappyPath(t *testing.T) {
	env := newEnv(t, "v2.2.2", releaseZip(t, "2.2.2", nil))
	m := env.manager(t)
	if _, err := m.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := m.Download(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	st := waitForState(t, m, StateStaged, 20*time.Second)
	if st.Percent == nil || *st.Percent != 100 {
		t.Fatalf("staged status must end at 100%%: %+v", st)
	}
	if filepath.Dir(st.StagedPath) != env.staging || !fileExists(st.StagedPath) {
		t.Fatalf("archive must live in the staging folder: %+v", st)
	}
	if !fileExists(filepath.Join(env.staging, markerFileName)) {
		t.Fatal("marker file missing")
	}
	unpacked := filepath.Join(env.staging, "unpacked", "2.2.2")
	if string(mustFile(t, filepath.Join(unpacked, "gconverter.exe"))) != "NEW-EXE-2.2.2" {
		t.Fatal("payload not unpacked under the release-root-stripped path")
	}
	// ordering: downloading → verifying → staged
	var states []string
	for _, ev := range env.snapshotEvents() {
		if len(states) == 0 || states[len(states)-1] != ev.State {
			states = append(states, ev.State)
		}
	}
	if strings.Join(states, ",") != "idle,downloading,verifying,staged" {
		t.Fatalf("state order %v", states)
	}
	// double-download of the staged version rejects
	if err := m.Download(context.Background(), true); err == nil ||
		!strings.Contains(err.Error(), "already downloaded and staged") {
		t.Fatalf("second download must reject, got %v", err)
	}
	// app folder untouched until Apply
	if string(mustFile(t, env.exe)) != "OLD-EXE" {
		t.Fatal("staging must not modify the application folder")
	}
}

func TestShaMismatchRejectsStaging(t *testing.T) {
	zipBytes := releaseZip(t, "2.2.2", nil)
	env := newEnv(t, "v2.2.2", nil) // base env for folders; its feed is 404 and unused

	var badSrv *httptest.Server
	mux := http.NewServeMux()
	mux.HandleFunc("/latest", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"tag_name":"v2.2.2","html_url":"u","assets":[
			{"name":"GConverter-2.2.2-win64.zip","size":%d,"browser_download_url":"%s/zip"},
			{"name":"checksums.txt","size":10,"browser_download_url":"%s/sums"}]}`, len(zipBytes), badSrv.URL, badSrv.URL)
	})
	mux.HandleFunc("/zip", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(zipBytes) })
	mux.HandleFunc("/sums", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(strings.Repeat("ab", 32) + "  GConverter-2.2.2-win64.zip\n"))
	})
	badSrv = httptest.NewTLSServer(mux)
	t.Cleanup(badSrv.Close)

	m := env.managerWith(t, badSrv, badSrv.URL+"/latest")
	if _, err := m.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := m.Download(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(20 * time.Second)
	var st Status
	for {
		st = m.Status()
		if st.State == StateError || time.Now().After(deadline) {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if st.State != StateError || !strings.Contains(st.Error, "sha256 mismatch") {
		t.Fatalf("mismatched checksum must reject the stage: %+v", st)
	}
	if fileExists(filepath.Join(env.staging, "GConverter-2.2.2-win64.zip")) {
		t.Fatal("rejected archive must be deleted from staging")
	}
	if env.relaunch != 0 {
		t.Fatal("nothing may be relaunched after a rejected digest")
	}
}

func TestTraversalAttackZipRejected(t *testing.T) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, _ := zw.Create("GConverter-2.2.2-win64/gconverter.exe")
	_, _ = w.Write([]byte("ok"))
	evil, _ := zw.Create("GConverter-2.2.2-win64/../../evil.txt")
	_, _ = evil.Write([]byte("ESCAPED"))
	abs, _ := zw.Create("GConverter-2.2.2-win64/C:/Windows/system32/evil2.exe")
	_, _ = abs.Write([]byte("ESCAPED"))
	_ = zw.Close()

	env := newEnv(t, "v2.2.2", buf.Bytes())
	m := env.manager(t)
	if _, err := m.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := m.Download(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(20 * time.Second)
	var st Status
	for {
		st = m.Status()
		if st.State == StateError || st.State == StateStaged || time.Now().After(deadline) {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if st.State != StateError || !strings.Contains(st.Error, "rejected") {
		t.Fatalf("hostile zip must be rejected: %+v", st)
	}
	for _, leak := range []string{
		filepath.Join(filepath.Dir(env.staging), "evil.txt"),
		filepath.Join(env.staging, "evil.txt"),
		filepath.Join(env.appDir, "evil.txt"),
		filepath.Join(env.appDir, "C:"),
	} {
		if fileExists(leak) {
			t.Fatalf("traversal payload escaped into %s", leak)
		}
	}
	if fileExists(filepath.Join(env.staging, "GConverter-2.2.2-win64.zip")) {
		t.Fatal("rejected archive must be deleted from staging")
	}
}

func TestCancelDuringDownloadLeavesNothing(t *testing.T) {
	zipBytes := releaseZip(t, "2.2.2", nil)
	env := newEnv(t, "v2.2.2", nil) // folders only; slow server below owns the wire
	var slow *httptest.Server
	release := make(chan struct{})
	var once sync.Once
	mux := http.NewServeMux()
	mux.HandleFunc("/latest", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"tag_name":"v2.2.2","html_url":"u","assets":[
			{"name":"GConverter-2.2.2-win64.zip","size":%d,"browser_download_url":"%s/zip"}]}`, len(zipBytes), slow.URL)
	})
	mux.HandleFunc("/zip", func(w http.ResponseWriter, r *http.Request) {
		// write one chunk, flush, then hold the stream open until the client goes away
		_, _ = w.Write(zipBytes[:16])
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		once.Do(func() { close(release) })
		<-r.Context().Done()
	})
	slow = httptest.NewTLSServer(mux)
	t.Cleanup(slow.Close)

	m := env.managerWith(t, slow, slow.URL+"/latest")
	if _, err := m.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := m.Download(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	select {
	case <-release:
	case <-time.After(10 * time.Second):
		t.Fatal("stream handler never served a chunk")
	}
	deadline := time.Now().Add(5 * time.Second)
	for m.Status().BytesDone == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if !m.Cancel() {
		t.Fatal("cancel must report a running workflow")
	}
	waitForIdle := time.Now().Add(10 * time.Second)
	for m.IsRunning() && time.Now().Before(waitForIdle) {
		time.Sleep(5 * time.Millisecond)
	}
	st := m.Status()
	if st.State != StateIdle || m.IsRunning() {
		t.Fatalf("cancel must return the machine to idle: %+v", st)
	}
	if fileExists(filepath.Join(env.staging, "GConverter-2.2.2-win64.zip")) {
		t.Fatal("partial download must be deleted on cancel")
	}
	if m.Cancel() {
		t.Fatal("second cancel must report nothing running")
	}
}

func TestPublishThrottleIsTenHz(t *testing.T) {
	env := newEnv(t, "v2.2.2", nil)
	m := env.manager(t)
	base := m.now()
	st := Status{State: StateDownloading, Percent: pct(1)}
	// same state, sub-throttle ticks: only the first one goes out
	m.publish(st, false)
	env.nowVal = base.Add(20 * time.Millisecond)
	m.publish(st, false)
	env.nowVal = base.Add(50 * time.Millisecond)
	m.publish(st, false)
	if got := len(env.snapshotEvents()); got != 1 {
		t.Fatalf("20 ms/50 ms ticks must be throttled, got %d events", got)
	}
	// past the 100 ms floor the next tick goes out
	env.nowVal = base.Add(150 * time.Millisecond)
	m.publish(st, false)
	if got := len(env.snapshotEvents()); got != 2 {
		t.Fatalf("150 ms tick must pass the throttle, got %d events", got)
	}
	// a state transition always emits
	env.nowVal = base.Add(160 * time.Millisecond)
	m.publish(Status{State: StateStaged, Percent: pct(100)}, true)
	if got := len(env.snapshotEvents()); got != 3 {
		t.Fatalf("forced transition must emit, got %d events", got)
	}
}

// ---------------------------------------------------------------------------
// apply (swap)
// ---------------------------------------------------------------------------

func stageHappyPath(t *testing.T, env *fakeEnv) *Manager {
	t.Helper()
	m := env.manager(t)
	if _, err := m.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := m.Download(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	waitForState(t, m, StateStaged, 20*time.Second)
	return m
}

func TestApplySwapsAndRestarts(t *testing.T) {
	env := newEnv(t, "v2.2.2", releaseZip(t, "2.2.2", nil))
	m := stageHappyPath(t, env)

	if err := m.Apply(context.Background()); err != nil {
		t.Fatalf("apply: %v", err)
	}
	if string(mustFile(t, env.exe)) != "NEW-EXE-2.2.2" {
		t.Fatal("new exe payload did not land at the original path")
	}
	if string(mustFile(t, filepath.Join(env.appDir, "gconverter-launcher.exe"))) != "NEW-LAUNCHER-2.2.2" {
		t.Fatal("launcher not swapped")
	}
	if string(mustFile(t, filepath.Join(env.appDir, "Settings.user.xml"))) != "<user-data/>" {
		t.Fatal("user data inside the app folder must survive the swap")
	}
	entries, _ := os.ReadDir(env.appDir)
	var oldCount int
	for _, e := range entries {
		if oldExePattern.MatchString(e.Name()) {
			oldCount++
		}
	}
	if oldCount != 1 {
		t.Fatalf("exactly one renamed old exe expected, found %d", oldCount)
	}
	if env.relaunch != 1 {
		t.Fatalf("relaunch calls: %d", env.relaunch)
	}
	if len(env.exits) != 1 || env.exits[0] != 0 {
		t.Fatalf("exit calls: %v", env.exits)
	}
	if fileExists(filepath.Join(env.staging, markerFileName)) ||
		fileExists(filepath.Join(env.staging, "GConverter-2.2.2-win64.zip")) ||
		fileExists(filepath.Join(env.staging, "unpacked")) {
		t.Fatal("staging folder must be emptied after a successful swap")
	}
	// last observed status: swapping (the process would exit right here)
	events := env.snapshotEvents()
	if events[len(events)-1].State != StateSwapping {
		t.Fatalf("final state must be swapping, got %+v", events[len(events)-1])
	}
}

func TestApplyWithoutStagedFails(t *testing.T) {
	env := newEnv(t, "v2.2.2", releaseZip(t, "2.2.2", nil))
	m := env.manager(t)
	if err := m.Apply(context.Background()); err == nil ||
		!strings.Contains(err.Error(), "no verified update is staged") {
		t.Fatalf("apply before download must reject, got %v", err)
	}
	if string(mustFile(t, env.exe)) != "OLD-EXE" {
		t.Fatal("rejected apply must not touch the exe")
	}
}

func TestApplyLockedExeDefersToNextStartup(t *testing.T) {
	env := newEnv(t, "v2.2.2", releaseZip(t, "2.2.2", nil))
	m := stageHappyPath(t, env)

	// block the rename portably: the deterministic target name (pinned clock) already exists
	// as a directory, exactly like a stale lock holder would
	blockedDir := filepath.Join(env.appDir, "gconverter.exe.old-20261130-120000")
	if err := os.MkdirAll(blockedDir, 0o755); err != nil {
		t.Fatal(err)
	}
	err := m.Apply(context.Background())
	if err == nil || !strings.Contains(err.Error(), "next time GConverter starts") {
		t.Fatalf("locked rename must defer honestly, got %v", err)
	}
	st := m.Status()
	if st.State != StateStaged || !st.Deferred {
		t.Fatalf("locked apply must leave the update staged+deferred: %+v", st)
	}
	if string(mustFile(t, env.exe)) != "OLD-EXE" {
		t.Fatal("deferred apply must not touch the running exe")
	}
	data, rerr := os.ReadFile(filepath.Join(env.staging, markerFileName))
	if rerr != nil || !strings.Contains(string(data), `"autoApplyOnStart": true`) {
		t.Fatalf("deferred marker must request the startup swap: %s (%v)", data, rerr)
	}
	if env.relaunch != 0 || len(env.exits) != 0 {
		t.Fatal("deferred apply must not relaunch")
	}

	// the next startup: a NEW manager on the same staging adopts the marker and finishes the
	// swap automatically once the lock holder is gone
	m2 := env.manager(t)
	if st := m2.Status(); st.State != StateStaged || !st.Deferred {
		t.Fatalf("restart must adopt the deferred staged update: %+v", st)
	}
	if err := os.Remove(blockedDir); err != nil {
		t.Fatal(err)
	}
	if !m2.TryDeferredApply(context.Background()) {
		t.Fatal("deferred apply must run and exit")
	}
	if string(mustFile(t, env.exe)) != "NEW-EXE-2.2.2" {
		t.Fatal("deferred swap did not replace the exe")
	}
	if env.relaunch != 1 || len(env.exits) != 1 {
		t.Fatalf("deferred swap must relaunch once and exit: %d %v", env.relaunch, env.exits)
	}
	if fileExists(filepath.Join(env.staging, markerFileName)) {
		t.Fatal("marker must be cleared after the deferred swap")
	}
}

func TestDeferredGiveUpAfterThreeAttempts(t *testing.T) {
	env := newEnv(t, "v2.2.2", releaseZip(t, "2.2.2", nil))
	m := stageHappyPath(t, env)
	// rename stays blocked by the pinned-clock target for every attempt
	blockedDir := filepath.Join(env.appDir, "gconverter.exe.old-20261130-120000")
	if err := os.MkdirAll(blockedDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := m.Apply(context.Background()); err == nil {
		t.Fatal("expected deferral")
	}
	for i := 1; i <= 3; i++ {
		m2 := env.manager(t)
		if m2.TryDeferredApply(context.Background()) {
			t.Fatalf("attempt %d must not report success while blocked", i)
		}
		data := mustFile(t, filepath.Join(env.staging, markerFileName))
		if !strings.Contains(string(data), fmt.Sprintf(`"attempts": %d`, i)) {
			t.Fatalf("attempt %d must bump the counter: %s", i, data)
		}
		if i < 3 && !strings.Contains(string(data), `"autoApplyOnStart": true`) {
			t.Fatalf("attempt %d must keep auto-apply: %s", i, data)
		}
		if i == 3 && strings.Contains(string(data), `"autoApplyOnStart": true`) {
			t.Fatalf("third failure must stop retrying on startup: %s", data)
		}
	}
	m4 := env.manager(t)
	if m4.TryDeferredApply(context.Background()) {
		t.Fatal("no startup attempt after giving up")
	}
	if env.relaunch != 0 {
		t.Fatal("nothing relaunched while blocked")
	}
}

func TestApplyStaleMarkerDiscards(t *testing.T) {
	env := newEnv(t, "v2.2.2", nil)
	m := env.manager(t)
	// hand-plant a marker for 2.1.0 (not newer than the running 2.2.0)
	staged := filepath.Join(env.staging, "GConverter-2.1.0-win64.zip")
	_ = os.WriteFile(staged, []byte("old"), 0o644)
	unpacked := filepath.Join(env.staging, "unpacked", "2.1.0")
	if err := os.MkdirAll(unpacked, 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(unpacked, "gconverter.exe"), []byte("OLD"), 0o755)
	if err := writeMarker(env.staging, &marker{Version: "2.1.0", AssetName: "GConverter-2.1.0-win64.zip",
		StagedZip: staged, UnpackedDir: unpacked, CreatedAt: "now"}); err != nil {
		t.Fatal(err)
	}
	if err := m.Apply(context.Background()); err == nil ||
		!strings.Contains(err.Error(), "not newer than the running version") {
		t.Fatalf("stale staged update must be refused, got %v", err)
	}
	if fileExists(staged) || fileExists(unpacked) || fileExists(filepath.Join(env.staging, markerFileName)) {
		t.Fatal("stale staged artifacts must be discarded")
	}
}

func TestApplyUnwritableAppFolderHandoff(t *testing.T) {
	env := newEnv(t, "v2.2.2", releaseZip(t, "2.2.2", nil))
	// build the staged state against a valid app dir, then repoint AppDir at a locked-down path
	mLocked := env.manager(t)
	if _, err := mLocked.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := mLocked.Download(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	waitForState(t, mLocked, StateStaged, 20*time.Second)

	missing := filepath.Join(t.TempDir(), "does", "not", "exist")
	m := New(Options{
		FeedURL: env.srv.URL + "/latest", Client: env.srv.Client(),
		AllowedHosts: map[string]bool{"127.0.0.1": true},
		StagingDir:   func() string { return env.staging },
		AppDir:       func() string { return missing },
		ExePath:      func() string { return filepath.Join(missing, "gconverter.exe") },
		Current:      func() (int, int, int) { return 2, 2, 0 },
		Relaunch:     func() error { env.relaunch++; return nil },
		Exit:         func(int) {},
		Emit:         env.addEvent,
		Log:          func(string, ...any) {},
	})
	err := m.Apply(context.Background())
	if err == nil || !strings.Contains(err.Error(), "not writable") || !strings.Contains(err.Error(), "release page") {
		t.Fatalf("Program Files case must explain + point at the release page, got %v", err)
	}
	if m.Status().State != StateError {
		t.Fatalf("unwritable folder must surface as error state: %+v", m.Status())
	}
}

func TestApplyRollbackOnCopyFailure(t *testing.T) {
	zipBytes := releaseZip(t, "2.2.2", nil)
	env := newEnv(t, "v2.2.2", zipBytes)
	// add an existing app-folder file that the payload also overwrites (rollback proof)
	if err := os.WriteFile(filepath.Join(env.appDir, "README.md"), []byte("OLD-README"), 0o644); err != nil {
		t.Fatal(err)
	}
	m := stageHappyPath(t, env)

	// force the copy phase to fail: the backup slot for the alphabetically FIRST payload file
	// (README.md at walk index 000) is pre-occupied by a directory (os.Rename onto it fails)
	if err := os.MkdirAll(filepath.Join(env.staging, "backup", "000-README.md"), 0o755); err != nil {
		t.Fatal(err)
	}
	err := m.Apply(context.Background())
	if err == nil || !strings.Contains(err.Error(), "rolled back") {
		t.Fatalf("copy failure must roll back, got %v", err)
	}
	if string(mustFile(t, env.exe)) != "OLD-EXE" {
		t.Fatal("rollback must restore the running exe name")
	}
	if string(mustFile(t, filepath.Join(env.appDir, "README.md"))) != "OLD-README" {
		t.Fatal("rollback must restore overwritten files")
	}
	if fileExists(filepath.Join(env.appDir, "gconverter-launcher.exe")) {
		t.Fatal("rollback must remove files the payload newly created")
	}
	if st := m.Status(); st.State != StateStaged {
		t.Fatalf("failed swap returns to staged for a retry: %+v", st)
	}
	if env.relaunch != 0 || len(env.exits) != 0 {
		t.Fatal("rolled-back swap must never relaunch")
	}
}

// ---------------------------------------------------------------------------
// cleanup + restart adoption
// ---------------------------------------------------------------------------

func TestCleanupRemovesRemnantsKeepsPending(t *testing.T) {
	env := newEnv(t, "v2.2.2", nil)
	for _, name := range []string{"gconverter.exe.old-20261129-101010", "gconverter-launcher.exe.old-20261129-101010"} {
		if err := os.WriteFile(filepath.Join(env.appDir, name), []byte("remnant"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	keepMe := filepath.Join(env.appDir, "README.md")
	if err := os.WriteFile(keepMe, []byte("file"), 0o644); err != nil {
		t.Fatal(err)
	}
	notExe := filepath.Join(env.appDir, "data.old-20261129-101010") // never removed: not an exe remnant
	if err := os.WriteFile(notExe, []byte("file"), 0o644); err != nil {
		t.Fatal(err)
	}
	// stale staging: old-version zip + unpack dir, NO marker (an already-applied update)
	staleZip := filepath.Join(env.staging, "GConverter-2.1.0-win64.zip")
	if err := os.WriteFile(staleZip, []byte("stale"), 0o644); err != nil {
		t.Fatal(err)
	}
	staleUnpacked := filepath.Join(env.staging, "unpacked", "2.1.0")
	if err := os.MkdirAll(staleUnpacked, 0o755); err != nil {
		t.Fatal(err)
	}
	// still-newer staging (no marker): must survive — the user may want it
	newerZip := filepath.Join(env.staging, "GConverter-2.2.2-win64.zip")
	if err := os.WriteFile(newerZip, []byte("fresh"), 0o644); err != nil {
		t.Fatal(err)
	}
	m := env.manager(t)
	removed := m.Cleanup()
	if removed < 4 {
		t.Fatalf("expected >=4 removals (2 remnants + stale zip + stale unpacked), got %d", removed)
	}
	if fileExists(filepath.Join(env.appDir, "gconverter.exe.old-20261129-101010")) ||
		fileExists(filepath.Join(env.appDir, "gconverter-launcher.exe.old-20261129-101010")) {
		t.Fatal("exe remnants must be deleted")
	}
	if !fileExists(notExe) || !fileExists(keepMe) || string(mustFile(t, env.exe)) != "OLD-EXE" {
		t.Fatal("cleanup must never touch non-remnant files")
	}
	if fileExists(staleZip) || fileExists(staleUnpacked) {
		t.Fatal("staging artifacts of an already-applied update must be swept")
	}
	if !fileExists(newerZip) {
		t.Fatal("staging archive of a NOT-yet-applied newer release must survive")
	}
}

func TestStartupAdoptsStagedMarkerWithoutNetwork(t *testing.T) {
	env := newEnv(t, "v2.2.2", releaseZip(t, "2.2.2", nil))
	stageHappyPath(t, env)
	m2 := env.manager(t)
	st := m2.Status()
	if st.State != StateStaged || st.NewVersion != "2.2.2" || !strings.Contains(st.StagedPath, "GConverter-2.2.2-win64.zip") {
		t.Fatalf("fresh manager must adopt the staged marker: %+v", st)
	}
	if !st.HasChecksum {
		t.Fatal("marker must carry the verification source across restarts")
	}
	// a staged manager without an Apply is idle-safe: Cleanup must KEEP everything
	if m2.Cleanup() != 0 {
		t.Fatal("pending staged update must survive cleanup")
	}
}

func TestContextCancelBeforeStartIsHonoured(t *testing.T) {
	env := newEnv(t, "v2.2.2", releaseZip(t, "2.2.2", nil))
	m := env.manager(t)
	if _, err := m.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := m.Download(ctx, true); err != nil {
		t.Fatalf("start is async; it accepts the request then fails through the emitter: %v", err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for m.IsRunning() && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	st := m.Status()
	if st.State != StateIdle {
		t.Fatalf("canceled context must land the machine back at idle: %+v", st)
	}
	if m.Apply(context.Background()) == nil {
		t.Fatal("apply after a canceled download must reject")
	}
	if m.Cancel() {
		t.Fatal("nothing must be cancellable after the pipeline ended")
	}
}
