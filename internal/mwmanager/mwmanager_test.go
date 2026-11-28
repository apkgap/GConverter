package mwmanager

// mwmanager_test.go — the whole install pipeline (HTTPS download → sha256 → selective zip
// extraction → promotion), the status model and every safety gate run against an httptest fake
// server and synthetic temp directories. NO test touches the real network, %LOCALAPPDATA% or a
// real ffmpeg/gs binary.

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

func makeZip(t *testing.T, files map[string][]byte) []byte {
	t.Helper()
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

func shaHex(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

type recorder struct {
	mu     sync.Mutex
	events []Status
}

func (r *recorder) emit(s Status) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.events = append(r.events, s)
}

func (r *recorder) snapshot() []Status {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]Status, len(r.events))
	copy(out, r.events)
	return out
}

// testManager wires a Manager against a fake resolver (installDir scan), a temp install target
// and an httptest TLS server. The caller registers payload handlers before use via the returned
// mux-backed server (srv.Config.Handler can be swapped).
func testManager(t *testing.T, srv *httptest.Server) (*Manager, *recorder, string) {
	t.Helper()
	installDir := t.TempDir()
	rec := &recorder{}
	m := New(Options{
		Resolve: dirResolver(installDir),
		Emit:    rec.emit,
		AllowedHosts: map[string]bool{
			"127.0.0.1": true,
		},
		Client:       srv.Client(),
		VersionProbe: func(context.Context, string, string) string { return "test-ver" },
		ExeDir:       func() string { return installDir },
		ManagedDir:   func() string { return filepath.Join(installDir, "managed") },
	})
	return m, rec, installDir
}

// dirResolver mimics the § 7.6 chain against one synthetic directory tree: bare names plus the
// legacy gs//ffmpeg/ subfolder layouts.
func dirResolver(dir string) func(tool string) (string, string, error) {
	return func(tool string) (string, string, error) {
		for _, rel := range []string{tool, filepath.Join("gs", tool), filepath.Join("ffmpeg", tool)} {
			p := filepath.Join(dir, rel)
			if st, err := os.Stat(p); err == nil && !st.IsDir() {
				return p, "exe-dir", nil
			}
		}
		return "", "", fmt.Errorf("can't find %s", tool)
	}
}

func gsSource(url string, archive []byte, fileHashes map[string]string) Source {
	return Source{
		URL:        url,
		SHA256:     shaHex(archive),
		MaxBytes:   MaxDownloadBytes,
		Files:      []string{"gswin64c.exe", "gsdll64.dll"},
		FileSHA256: fileHashes,
	}
}

func setSource(m *Manager, component string, src Source) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sources[component] = src
}

// waitIdle blocks until no install is running for the component (bounded).
func waitIdle(t *testing.T, m *Manager, component string) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for m.IsInstalling(component) {
		if time.Now().After(deadline) {
			t.Fatal("install did not reach a terminal state in time")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// lastEvent returns the newest recorded event for a component.
func lastEvent(t *testing.T, rec *recorder, component string) Status {
	t.Helper()
	var found Status
	ok := false
	for _, ev := range rec.snapshot() {
		if ev.Name == component {
			found, ok = ev, true
		}
	}
	if !ok {
		t.Fatalf("no %s events recorded", component)
	}
	return found
}

func mustFile(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("expected %s: %v", path, err)
	}
	return b
}

func noGlob(t *testing.T, dir, prefix string) {
	t.Helper()
	ents, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range ents {
		if strings.HasPrefix(e.Name(), prefix) {
			t.Fatalf("leftover %q in %s", e.Name(), dir)
		}
	}
}

// ---------------------------------------------------------------------------
// happy path + manifest gates
// ---------------------------------------------------------------------------

func TestInstallHappyGhostscript(t *testing.T) {
	exe := []byte("MZ-fake-gswin64c")
	dll := []byte("MZ-fake-gsdll64")
	archive := makeZip(t, map[string][]byte{
		"gs10021/bin/gswin64c.exe": exe,
		"gs10021/bin/gsdll64.dll":  dll,
		"gs10021/doc/licenses.txt": []byte("not extracted"),
	})
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(archive)
	}))
	defer srv.Close()

	m, rec, installDir := testManager(t, srv)
	setSource(m, ComponentGhostscript, gsSource(srv.URL+"/gs.zip", archive, map[string]string{
		"gswin64c.exe": shaHex(exe),
		"gsdll64.dll":  shaHex(dll),
	}))

	if err := m.Install(context.Background(), ComponentGhostscript, true); err != nil {
		t.Fatalf("install rejected: %v", err)
	}
	waitIdle(t, m, ComponentGhostscript)

	got := lastEvent(t, rec, ComponentGhostscript)
	if got.State != StateFound || got.Percent == nil || *got.Percent != 100 {
		t.Fatalf("terminal status = %+v, want found/100", got)
	}
	if filepath.Base(got.Path) != "gswin64c.exe" || got.Version != "test-ver" {
		t.Fatalf("found detail = %+v", got)
	}
	if b := mustFile(t, filepath.Join(installDir, "gswin64c.exe")); !bytes.Equal(b, exe) {
		t.Fatal("gswin64c.exe payload mismatch")
	}
	if b := mustFile(t, filepath.Join(installDir, "gsdll64.dll")); !bytes.Equal(b, dll) {
		t.Fatal("gsdll64.dll payload mismatch")
	}
	if _, err := os.Stat(filepath.Join(installDir, "licenses.txt")); !os.IsNotExist(err) {
		t.Fatal("non-manifest files must not be extracted")
	}
	noGlob(t, installDir, "gconverter-mw-") // work dir fully cleaned up

	// Progress contract: installing ticks exist and the percent never decreases.
	var last = -1
	sawInstalling := false
	for _, ev := range rec.snapshot() {
		if ev.Name != ComponentGhostscript {
			continue
		}
		if ev.State == StateInstalling {
			sawInstalling = true
			if ev.Percent != nil {
				if *ev.Percent < last {
					t.Fatalf("percent went backwards: %d after %d", *ev.Percent, last)
				}
				last = *ev.Percent
			}
		}
	}
	if !sawInstalling {
		t.Fatal("expected installing events during the workflow")
	}
}

func TestInstallRejectsMissingConfirmation(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("server must not be contacted without confirmation")
	}))
	defer srv.Close()
	m, _, _ := testManager(t, srv)
	setSource(m, ComponentGhostscript, gsSource(srv.URL, nil, nil))

	if err := m.Install(context.Background(), "ghostscript", false); err == nil {
		t.Fatal("confirm=false must be rejected")
	}
	if err := m.Install(context.Background(), "gimp", true); err == nil ||
		!strings.Contains(err.Error(), "unknown middleware") {
		t.Fatalf("unknown component error = %v", err)
	}
}

func TestDefaultManifestShape(t *testing.T) {
	s := DefaultSources()
	if len(s) != 2 {
		t.Fatalf("manifest components = %d, want 2", len(s))
	}
	gs, ok := s[ComponentGhostscript]
	if !ok || !strings.HasPrefix(gs.URL, "https://github.com/") || len(gs.Files) != 2 {
		t.Fatalf("ghostscript manifest = %+v", gs)
	}
	ff, ok := s[ComponentFFmpeg]
	if !ok || !strings.HasPrefix(ff.URL, "https://www.gyan.dev/") || ff.SHA256 == "" {
		t.Fatalf("ffmpeg manifest = %+v", ff)
	}
	for name, src := range s {
		if err := validateSource(name, src); err != nil {
			t.Fatalf("validateSource(%s): %v", name, err)
		}
	}
	if gs.SHA256 != "567c4526e29bb55e6273281364d87dbf5a290bf71e617ac41e4ec55edb5bdc92" {
		t.Fatal("ghostscript archive pin drifted from the repack documented in MIDDLEWARE_PLAN.md")
	}
	if ff.MaxBytes > MaxDownloadBytes {
		t.Fatal("manifest cap exceeds the global 400 MB limit")
	}
}

// ---------------------------------------------------------------------------
// integrity failures
// ---------------------------------------------------------------------------

func TestArchiveShaMismatch(t *testing.T) {
	archive := makeZip(t, map[string][]byte{"gswin64c.exe": []byte("MZ"), "gsdll64.dll": []byte("MZ")})
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(archive)
	}))
	defer srv.Close()

	m, rec, installDir := testManager(t, srv)
	src := gsSource(srv.URL, archive, nil)
	src.SHA256 = strings.Repeat("00", 32) // a wrong pin
	setSource(m, ComponentGhostscript, src)

	if err := m.Install(context.Background(), "ghostscript", true); err != nil {
		t.Fatal(err)
	}
	waitIdle(t, m, ComponentGhostscript)
	got := lastEvent(t, rec, ComponentGhostscript)
	if got.State != StateError || !strings.Contains(got.Error, "sha256 mismatch") {
		t.Fatalf("status = %+v, want error/sha256", got)
	}
	if _, err := os.Stat(filepath.Join(installDir, "gswin64c.exe")); !os.IsNotExist(err) {
		t.Fatal("nothing may be promoted after a bad archive digest")
	}
	noGlob(t, installDir, "gconverter-mw-")

	// The error must remain visible on the next idle status query.
	st := m.Status(context.Background())
	if len(st) != 2 {
		t.Fatalf("status list = %+v", st)
	}
	var gs Status
	for _, x := range st {
		if x.Name == ComponentGhostscript {
			gs = x
		}
	}
	if gs.State != StateError {
		t.Fatalf("sticky error lost: %+v", gs)
	}
}

func TestFileShaMismatchAfterGoodArchive(t *testing.T) {
	exe := []byte("MZ-exe")
	dll := []byte("MZ-dll")
	archive := makeZip(t, map[string][]byte{"bin/gswin64c.exe": exe, "bin/gsdll64.dll": dll})
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(archive)
	}))
	defer srv.Close()

	m, rec, installDir := testManager(t, srv)
	setSource(m, ComponentGhostscript, gsSource(srv.URL, archive, map[string]string{
		"gswin64c.exe": shaHex(exe),
		"gsdll64.dll":  strings.Repeat("11", 32), // pin mismatch on the second file
	}))
	if err := m.Install(context.Background(), "ghostscript", true); err != nil {
		t.Fatal(err)
	}
	waitIdle(t, m, ComponentGhostscript)
	if got := lastEvent(t, rec, ComponentGhostscript); got.State != StateError ||
		!strings.Contains(got.Error, "sha256 check") {
		t.Fatalf("status = %+v", got)
	}
	noGlob(t, installDir, "gconverter-mw-")
	if _, err := os.Stat(filepath.Join(installDir, "gswin64c.exe")); !os.IsNotExist(err) {
		t.Fatal("the rollback must remove already-renamed files too")
	}
}

func TestCorruptArchiveAndMissingMember(t *testing.T) {
	junk := []byte("this is definitely not a zip file")
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(junk)
	}))
	defer srv.Close()
	m, rec, installDir := testManager(t, srv)
	setSource(m, ComponentGhostscript, gsSource(srv.URL, junk, nil))
	if err := m.Install(context.Background(), "ghostscript", true); err != nil {
		t.Fatal(err)
	}
	waitIdle(t, m, ComponentGhostscript)
	if got := lastEvent(t, rec, ComponentGhostscript); got.State != StateError ||
		!strings.Contains(got.Error, "not a valid zip") {
		t.Fatalf("corrupt-archive status = %+v", got)
	}
	noGlob(t, installDir, "gconverter-mw-")

	// Well-formed zip WITHOUT gsdll64.dll → explicit missing-member error.
	partial := makeZip(t, map[string][]byte{"bin/gswin64c.exe": []byte("MZ")})
	mux := http.NewServeMux()
	mux.HandleFunc("/partial", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(partial) })
	srv2 := httptest.NewTLSServer(mux)
	defer srv2.Close()
	m2, rec2, _ := testManager(t, srv2)
	setSource(m2, ComponentGhostscript, gsSource(srv2.URL+"/partial", partial, nil))
	if err := m2.Install(context.Background(), "ghostscript", true); err != nil {
		t.Fatal(err)
	}
	waitIdle(t, m2, ComponentGhostscript)
	if got := lastEvent(t, rec2, ComponentGhostscript); got.State != StateError ||
		!strings.Contains(got.Error, "does not contain gsdll64.dll") {
		t.Fatalf("missing-member status = %+v", got)
	}
}

// ---------------------------------------------------------------------------
// safety gates: size cap, host pin, scheme, redirects
// ---------------------------------------------------------------------------

func TestSizeCapContentLengthAndStream(t *testing.T) {
	// incompressible payloads so the zip stays above the tiny cap
	randBytes := func(n int) []byte {
		b := make([]byte, n)
		for i := range b {
			b[i] = byte(i*7919 + i>>8)
		}
		return b
	}
	archive := makeZip(t, map[string][]byte{"gswin64c.exe": randBytes(64 << 10), "gsdll64.dll": randBytes(64 << 10)})
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("chunked") == "1" {
			// Suppress Content-Length: multiple flushes of a big body.
			w.Header().Del("Content-Length")
			_, _ = w.Write(archive)
			if f, ok := w.(http.Flusher); ok {
				f.Flush()
			}
			return
		}
		_, _ = w.Write(archive)
	}))
	defer srv.Close()

	m, rec, _ := testManager(t, srv)
	src := gsSource(srv.URL, archive, nil)
	src.MaxBytes = 1024 // tiny cap
	setSource(m, ComponentGhostscript, src)

	// (a) honest Content-Length → rejected before streaming completes
	if err := m.Install(context.Background(), "ghostscript", true); err != nil {
		t.Fatal(err)
	}
	waitIdle(t, m, ComponentGhostscript)
	if got := lastEvent(t, rec, ComponentGhostscript); got.State != StateError ||
		!strings.Contains(got.Error, "download cap") {
		t.Fatalf("cap status = %+v", got)
	}

	// (b) lying server (chunked) → stream-side cap triggers
	m2, rec2, _ := testManager(t, srv)
	src2 := src
	src2.SHA256 = "" // chunked body cannot match the whole-archive digest anyway
	src2.URL = srv.URL + "/?chunked=1"
	setSource(m2, ComponentGhostscript, src2)
	if err := m2.Install(context.Background(), "ghostscript", true); err != nil {
		t.Fatal(err)
	}
	waitIdle(t, m2, ComponentGhostscript)
	if got := lastEvent(t, rec2, ComponentGhostscript); got.State != StateError ||
		!strings.Contains(got.Error, "size cap") && !strings.Contains(got.Error, "download cap") &&
			!strings.Contains(got.Error, "stream failed") {
		t.Fatalf("chunked cap status = %+v", got)
	}
}

func TestPlainHTTPAndUnpinnedHostRefused(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("plain-HTTP server must never be contacted")
	}))
	defer srv.Close()

	m, rec, _ := testManager(t, srv)
	bad := Source{URL: srv.URL, MaxBytes: MaxDownloadBytes, Files: []string{"x.exe"}}
	setSource(m, ComponentGhostscript, bad)
	if err := m.Install(context.Background(), "ghostscript", true); err == nil ||
		!strings.Contains(err.Error(), "HTTPS") {
		t.Fatalf("http:// URL must be rejected synchronously, got %v", err)
	}

	// Unpinned host: the manifest shape is fine, so the gate fires inside the workflow before
	// any socket is opened — no bytes are ever sent to evil.example.
	bad2 := Source{URL: "https://not-a-mirror.example/gs.zip", MaxBytes: MaxDownloadBytes, Files: []string{"x.exe"}}
	setSource(m, ComponentGhostscript, bad2)
	if err := m.Install(context.Background(), "ghostscript", true); err != nil {
		t.Fatal(err)
	}
	waitIdle(t, m, ComponentGhostscript)
	if got := lastEvent(t, rec, ComponentGhostscript); got.State != StateError ||
		!strings.Contains(got.Error, "allow-list") {
		t.Fatalf("unpinned host status = %+v", got)
	}
}

func TestRedirectEscapesRefused(t *testing.T) {
	archive := makeZip(t, map[string][]byte{"gswin64c.exe": []byte("MZ"), "gsdll64.dll": []byte("MZ")})
	mux := http.NewServeMux()
	mux.HandleFunc("/redirect", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://127.0.0.1:1/plain", http.StatusFound) // https → http escape
	})
	mux.HandleFunc("/hop-host", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "https://evil.example/gs.zip", http.StatusFound) // host escape
	})
	mux.HandleFunc("/ok", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(archive) })
	srv := httptest.NewTLSServer(mux)
	defer srv.Close()

	for _, tc := range []struct{ path, want string }{
		{"/redirect", "non-HTTPS"},
		{"/hop-host", "allow-list"},
	} {
		m, rec, _ := testManager(t, srv)
		src := Source{URL: srv.URL + tc.path, MaxBytes: MaxDownloadBytes, Files: []string{"gswin64c.exe"}}
		setSource(m, ComponentGhostscript, src)
		if err := m.Install(context.Background(), "ghostscript", true); err != nil {
			t.Fatal(err)
		}
		waitIdle(t, m, ComponentGhostscript)
		if got := lastEvent(t, rec, ComponentGhostscript); got.State != StateError ||
			!strings.Contains(got.Error, tc.want) {
			t.Fatalf("redirect %s must be refused (%s): %+v", tc.path, tc.want, got)
		}
	}
}

func TestZipSlipStaysContained(t *testing.T) {
	// "../pwned.exe" style members are flattened to their basename and must never escape the
	// temp extraction dir.
	archive := makeZip(t, map[string][]byte{
		"bin/../pwned.exe": []byte("MZ-a"),
		"../outside.exe":   []byte("MZ-b"),
		"gswin64c.exe":     []byte("MZ"),
		"gsdll64.dll":      []byte("MZ"),
	})
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(archive)
	}))
	defer srv.Close()
	m, rec, installDir := testManager(t, srv)
	setSource(m, ComponentGhostscript, gsSource(srv.URL, archive, nil))
	if err := m.Install(context.Background(), "ghostscript", true); err != nil {
		t.Fatal(err)
	}
	waitIdle(t, m, ComponentGhostscript)
	if got := lastEvent(t, rec, ComponentGhostscript); got.State != StateFound {
		t.Fatalf("status = %+v", got)
	}
	for _, name := range []string{"pwned.exe", "outside.exe"} {
		if _, err := os.Stat(filepath.Join(installDir, name)); !os.IsNotExist(err) {
			t.Fatalf("%s escaped into the install target", name)
		}
	}
}

// ---------------------------------------------------------------------------
// cancellation
// ---------------------------------------------------------------------------

func TestCancelDuringDownloadLeavesNothing(t *testing.T) {
	block := make(chan struct{})
	defer close(block)
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Del("Content-Length")
		// stream forever in small chunks so the client can be mid-download
		for i := 0; i < 2000; i++ {
			select {
			case <-r.Context().Done():
				return
			case <-block:
				return
			default:
			}
			_, _ = w.Write(bytes.Repeat([]byte{byte(i)}, 512))
			if f, ok := w.(http.Flusher); ok {
				f.Flush()
			}
			time.Sleep(2 * time.Millisecond)
		}
	}))
	defer srv.Close()

	m, rec, installDir := testManager(t, srv)
	src := Source{URL: srv.URL, MaxBytes: MaxDownloadBytes, Files: []string{"gswin64c.exe"}}
	setSource(m, ComponentGhostscript, src)

	if err := m.Install(context.Background(), "ghostscript", true); err != nil {
		t.Fatal(err)
	}
	// wait until progress really started, then cancel
	deadline := time.Now().Add(10 * time.Second)
	for !m.Cancel(ComponentGhostscript) {
		if time.Now().After(deadline) {
			t.Fatal("install never registered")
		}
		time.Sleep(5 * time.Millisecond)
	}
	waitIdle(t, m, ComponentGhostscript)

	if got := lastEvent(t, rec, ComponentGhostscript); got.State != StateMissing ||
		!strings.Contains(got.Error, "canceled") {
		t.Fatalf("cancel status = %+v", got)
	}
	noGlob(t, installDir, "gconverter-mw-")
	if _, err := os.Stat(filepath.Join(installDir, "gswin64c.exe")); !os.IsNotExist(err) {
		t.Fatal("canceled install must not leave binaries")
	}
	if m.Cancel(ComponentGhostscript) {
		t.Fatalf("cancel of a non-running install should report false; active=%v installing=%v", m.activeSnapshot(ComponentGhostscript), m.IsInstalling(ComponentGhostscript))
	}
}

func TestDoubleInstallRefused(t *testing.T) {
	block := make(chan struct{})
	rel := sync.OnceFunc(func() { close(block) })
	defer rel()
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Del("Content-Length")
		_, _ = w.Write([]byte("PK\x03\x04"))
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		<-block
	}))
	defer srv.Close()
	m, _, _ := testManager(t, srv)
	src := Source{URL: srv.URL, MaxBytes: MaxDownloadBytes, Files: []string{"gswin64c.exe"}}
	setSource(m, ComponentGhostscript, src)
	if err := m.Install(context.Background(), "ghostscript", true); err != nil {
		t.Fatal(err)
	}
	if err := m.Install(context.Background(), "ghostscript", true); err == nil ||
		!strings.Contains(err.Error(), "already running") {
		t.Fatalf("second install must be refused, got %v", err)
	}
	rel()
	waitIdle(t, m, ComponentGhostscript)
}

// ---------------------------------------------------------------------------
// status model
// ---------------------------------------------------------------------------

func TestStatusFoundMissingAndInstalling(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer srv.Close()
	installDir := t.TempDir()
	rec := &recorder{}

	// pre-seed a found ffmpeg next to the fake exe dir
	if err := os.WriteFile(filepath.Join(installDir, "ffmpeg.exe"), []byte("MZ"), 0o755); err != nil {
		t.Fatal(err)
	}
	probes := 0
	m := New(Options{
		Resolve:      dirResolver(installDir),
		Emit:         rec.emit,
		AllowedHosts: map[string]bool{"127.0.0.1": true},
		Client:       srv.Client(),
		VersionProbe: func(context.Context, string, string) string {
			probes++
			return "8.0.1"
		},
		ExeDir:     func() string { return installDir },
		ManagedDir: func() string { return filepath.Join(installDir, "managed") },
	})

	st := m.Status(context.Background())
	if len(st) != 2 || st[0].Name != ComponentFFmpeg || st[1].Name != ComponentGhostscript {
		t.Fatalf("status shape = %+v", st)
	}
	if st[0].State != StateFound || st[0].Path == "" || st[0].Version != "8.0.1" ||
		st[0].Source != "exe-dir" || st[0].Percent != nil {
		t.Fatalf("ffmpeg status = %+v", st[0])
	}
	if st[1].State != StateMissing || st[1].Path != "" || st[1].Error != "" {
		t.Fatalf("ghostscript status = %+v", st[1])
	}

	// version probe is cached per path: a second snapshot must not re-probe.
	before := probes
	_ = m.Status(context.Background())
	if probes != before {
		t.Fatalf("version probe re-ran (%d → %d)", before, probes)
	}
}

func TestStatusDuringActiveInstall(t *testing.T) {
	block := make(chan struct{})
	var release sync.Once
	rel := func() { release.Do(func() { close(block) }) }
	defer rel()
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Del("Content-Length")
		_, _ = w.Write([]byte("PK\x03\x04"))
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		<-block
	}))
	defer srv.Close()
	m, _, _ := testManager(t, srv)
	src := Source{URL: srv.URL, MaxBytes: MaxDownloadBytes, Files: []string{"gswin64c.exe"}}
	setSource(m, ComponentGhostscript, src)
	if err := m.Install(context.Background(), "ghostscript", true); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(10 * time.Second)
	var sawInstalling bool
	for time.Now().Before(deadline) {
		for _, s := range m.Status(context.Background()) {
			if s.Name == ComponentGhostscript && s.State == StateInstalling {
				sawInstalling = true
			}
		}
		if sawInstalling {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if !sawInstalling {
		t.Fatal("active install must shadow the resolver view with state=installing")
	}
	// Let the workflow reach a terminal state (the truncated body fails the zip check →
	// error) before the deferred release + temp-dir cleanup run, so RemoveAll never races
	// the still-open download file.
	rel()
	waitIdle(t, m, ComponentGhostscript)
}

func TestInstallTargetFallsBackToManagedDir(t *testing.T) {
	archive := makeZip(t, map[string][]byte{"bin/gswin64c.exe": []byte("MZ"), "bin/gsdll64.dll": []byte("MZ")})
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(archive)
	}))
	defer srv.Close()

	installDir := t.TempDir()
	managed := filepath.Join(installDir, "managed")
	rec := &recorder{}
	m := New(Options{
		// resolver only looks at the managed dir: a promoted file there resolves
		Resolve:      dirResolver(managed),
		Emit:         rec.emit,
		AllowedHosts: map[string]bool{"127.0.0.1": true},
		Client:       srv.Client(),
		VersionProbe: func(context.Context, string, string) string { return "" },
		ExeDir:       func() string { return "" }, // exe dir unknown/locked → managed fallback
		ManagedDir:   func() string { return managed },
	})
	src := gsSource(srv.URL, archive, nil)
	setSource(m, ComponentGhostscript, src)
	if err := m.Install(context.Background(), "ghostscript", true); err != nil {
		t.Fatal(err)
	}
	waitIdle(t, m, ComponentGhostscript)
	if got := lastEvent(t, rec, ComponentGhostscript); got.State != StateFound {
		t.Fatalf("status = %+v", got)
	}
	mustFile(t, filepath.Join(managed, "gswin64c.exe"))
	mustFile(t, filepath.Join(managed, "gsdll64.dll"))
}

func TestInstallTargetNoneWritable(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer srv.Close()
	m, rec, _ := testManager(t, srv)
	m.exeDir = func() string { return "" }
	m.managedDir = func() string { return "" }
	setSource(m, ComponentGhostscript, Source{URL: srv.URL, MaxBytes: MaxDownloadBytes, Files: []string{"gswin64c.exe"}})
	if err := m.Install(context.Background(), "ghostscript", true); err != nil {
		t.Fatal(err)
	}
	waitIdle(t, m, ComponentGhostscript)
	if got := lastEvent(t, rec, ComponentGhostscript); got.State != StateError ||
		!strings.Contains(got.Error, "no writable middleware directory") {
		t.Fatalf("status = %+v", got)
	}
}

// ---------------------------------------------------------------------------
// extract unit tests (no HTTP) + misc
// ---------------------------------------------------------------------------

func TestExtractZipBasenamesAndOrder(t *testing.T) {
	archive := makeZip(t, map[string][]byte{
		"dir/sub/FFMPEG.EXE": []byte("upper"),
		"skipme.txt":         []byte("no"),
	})
	dir := t.TempDir()
	zipPath := filepath.Join(dir, "a.zip")
	if err := os.WriteFile(zipPath, archive, 0o644); err != nil {
		t.Fatal(err)
	}
	files, err := extractZip(context.Background(), zipPath, []string{"ffmpeg.exe"}, nil, dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 || filepath.Base(files[0]) != "ffmpeg.exe" {
		t.Fatalf("files = %v", files)
	}
	if b := mustFile(t, files[0]); string(b) != "upper" {
		t.Fatal("case-insensitive basename match failed")
	}
}

func TestExtractZipDuplicateNameFails(t *testing.T) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, n := range []string{"a/gswin64c.exe", "b/gswin64c.exe"} {
		w, _ := zw.Create(n)
		_, _ = w.Write([]byte("MZ"))
	}
	_, _ = zw.Create("gsdll64.dll")
	_ = zw.Close()
	dir := t.TempDir()
	zipPath := filepath.Join(dir, "dup.zip")
	if err := os.WriteFile(zipPath, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := extractZip(context.Background(), zipPath, []string{"gswin64c.exe", "gsdll64.dll"}, nil, dir); err == nil ||
		!strings.Contains(err.Error(), "twice") {
		t.Fatalf("duplicate member must fail, got %v", err)
	}
}

func TestCheckEndpointFunc(t *testing.T) {
	allowed := map[string]bool{"github.com": true}
	if err := checkEndpointFunc(allowed, "http://github.com/a.zip"); err == nil {
		t.Fatal("plain http must be refused")
	}
	if err := checkEndpointFunc(allowed, "https://evil.com/a.zip"); err == nil {
		t.Fatal("unpinned host must be refused")
	}
	if err := checkEndpointFunc(allowed, "https://github.com/a.zip"); err != nil {
		t.Fatalf("pinned https host must pass: %v", err)
	}
}

func TestProbeVersionMissingBinaryIsSilent(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if got := ProbeVersion(ctx, "ffmpeg.exe", filepath.Join(t.TempDir(), "nope.exe")); got != "" {
		t.Fatalf("probe of a missing exe must return empty, got %q", got)
	}
}

func TestValidateSourceGuards(t *testing.T) {
	base := Source{URL: "https://x.example/a.zip", MaxBytes: MaxDownloadBytes, Files: []string{"a.exe"}}
	if err := validateSource("x", base); err != nil {
		t.Fatal(err)
	}
	if err := validateSource("x", Source{URL: "ftp://x/a.zip", MaxBytes: 10, Files: []string{"a"}}); err == nil {
		t.Fatal("non-https manifest must be rejected")
	}
	bad := base
	bad.MaxBytes = MaxDownloadBytes * 2
	if err := validateSource("x", bad); err == nil {
		t.Fatal("oversized cap must be rejected")
	}
	nofiles := base
	nofiles.Files = nil
	if err := validateSource("x", nofiles); err == nil {
		t.Fatal("empty file list must be rejected")
	}
	badhash := base
	badhash.SHA256 = "zz"
	if err := validateSource("x", badhash); err == nil {
		t.Fatal("malformed sha256 pin must be rejected")
	}
}
