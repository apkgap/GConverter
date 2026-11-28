package mwmanager

// manager.go — status detection + the confirmed install workflow + per-component cancellation.
// The manager holds NO path truth of its own: found/missing always comes from the injected
// resolver (converter.Resolve by default, docs/00 § 7.6 order incl. the managed-dir step), so
// the UI, AppInfoDTO and the converters can never disagree.

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/apkgap/gconverter/internal/converter"
)

// Options injects every ambient dependency (tests run the whole package without network,
// without touching %LOCALAPPDATA% and without executing real binaries).
type Options struct {
	// Resolve mirrors the converter.Resolve signature; nil → converter.Resolve.
	Resolve func(tool string) (path, source string, err error)
	// Emit receives every Status change (docs/00 § 5.3 sink pattern). nil → silent.
	Emit func(Status)
	// Sources is the component manifest; nil → DefaultSources().
	Sources map[string]Source
	// AllowedHosts is the pinned host set; nil → AllowedHosts() + GCONVERTER_MW_ALLOW_HOSTS.
	AllowedHosts map[string]bool
	// Client is the HTTP client; nil → NewClient(). Whatever is injected gets its
	// CheckRedirect wrapped with the same scheme+host pin, so redirects cannot escape.
	Client *http.Client
	// VersionProbe returns a short version label for a resolved tool exe ("" when unknown);
	// nil → the converter.RunHidden-backed probe.
	VersionProbe func(ctx context.Context, tool, path string) string
	// ExeDir returns the directory of the running executable; nil → os.Executable().
	ExeDir func() string
	// ManagedDir returns the per-user install landing spot; nil → converter.ManagedUserDir().
	ManagedDir func() string
}

// Manager drives the middleware status model and on-demand installs.
type Manager struct {
	resolve    func(tool string) (path, source string, err error)
	emit       func(Status)
	sources    map[string]Source
	allowed    map[string]bool
	client     *http.Client
	probe      func(ctx context.Context, tool, path string) string
	exeDir     func() string
	managedDir func() string

	mu       sync.Mutex
	active   map[string]*installRun // component → in-flight install (cancel + last snapshot)
	lastErr  map[string]string      // component → failure note until the next good resolve
	versions map[string]string      // resolved exe path → cached version label
}

// installRun tracks one in-flight workflow; the cancel func is what Cancel() invokes
// (the plan's StoreCancel requirement lives here).
type installRun struct {
	cancel context.CancelFunc
	last   Status
}

// New builds a Manager with the option defaults documented on Options.
func New(opts Options) *Manager {
	allowed := opts.AllowedHosts
	if allowed == nil {
		allowed = allowedHostsFor(hostsFromEnv())
	}
	client := opts.Client
	if client == nil {
		client = NewClient(allowed)
	} else {
		// Pin redirects on the exact client we will use (mutating an injected client is safe:
		// callers never set CheckRedirect for this package's purposes).
		client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
			if len(via) >= 10 {
				return errors.New("too many redirects")
			}
			return checkEndpointFunc(allowed, req.URL.String())
		}
	}
	m := &Manager{
		resolve:    opts.Resolve,
		emit:       opts.Emit,
		sources:    opts.Sources,
		allowed:    allowed,
		client:     client,
		probe:      opts.VersionProbe,
		exeDir:     opts.ExeDir,
		managedDir: opts.ManagedDir,
		active:     map[string]*installRun{},
		lastErr:    map[string]string{},
		versions:   map[string]string{},
	}
	if m.resolve == nil {
		m.resolve = converter.Resolve
	}
	if m.probe == nil {
		m.probe = ProbeVersion
	}
	if m.sources == nil {
		m.sources = DefaultSources()
	}
	if m.exeDir == nil {
		m.exeDir = defaultExeDir
	}
	if m.managedDir == nil {
		m.managedDir = converter.ManagedUserDir
	}
	return m
}

// defaultExeDir mirrors converter's internal helper through the public os API.
func defaultExeDir() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	return filepath.Dir(exe)
}

// primaryTool is the executable whose resolution defines a component's found state. The Ghostscript
// DLL travels WITH the exe (the installer always places both); gswin64c.exe finds gsdll64.dll in
// its own folder, exactly like the legacy Middleware/gs layout.
func primaryTool(component string) string {
	switch component {
	case ComponentFFmpeg:
		return converter.FFmpegExe
	case ComponentGhostscript:
		return converter.GhostscriptExe
	default:
		return ""
	}
}

// Status snapshots every managed component in ComponentOrder. An in-flight install wins over the
// resolver view (state "installing" with the last progress tick); otherwise the tool is resolved
// through the § 7.6 chain: found (path/source/version) or missing/error.
func (m *Manager) Status(ctx context.Context) []Status {
	out := make([]Status, 0, len(ComponentOrder))
	for _, comp := range ComponentOrder {
		out = append(out, m.statusOne(ctx, comp))
	}
	return out
}

func (m *Manager) statusOne(ctx context.Context, comp string) Status {
	m.mu.Lock()
	if run, ok := m.active[comp]; ok {
		st := run.last
		m.mu.Unlock()
		return st
	}
	m.mu.Unlock()

	path, source, err := m.resolve(primaryTool(comp))
	if err == nil && path != "" {
		m.mu.Lock()
		delete(m.lastErr, comp) // manually installed since the last failure — the note is stale
		m.mu.Unlock()
		return Status{Name: comp, State: StateFound, Path: path, Source: source, Version: m.versionFor(ctx, comp, path)}
	}
	m.mu.Lock()
	note := m.lastErr[comp]
	m.mu.Unlock()
	if note != "" {
		// The previous install attempt failed and nothing resolved since — surface WHY, and
		// remember the note for the next idle query.
		return Status{Name: comp, State: StateError, Error: note}
	}
	return Status{Name: comp, State: StateMissing}
}

// versionFor caches the best-effort version label per resolved path.
func (m *Manager) versionFor(ctx context.Context, comp, path string) string {
	m.mu.Lock()
	if v, ok := m.versions[path]; ok {
		m.mu.Unlock()
		return v
	}
	m.mu.Unlock()

	cctx, cancel := context.WithTimeout(ctx, versionProbeTimeout)
	defer cancel()
	v := m.probe(cctx, primaryTool(comp), path)

	m.mu.Lock()
	m.versions[path] = v
	m.mu.Unlock()
	return v
}

// Install validates the request, then runs the download→verify→extract→promote workflow in the
// background, reporting through the injected emitter. The function itself returns synchronously:
// either it started the workflow (nil) or it rejected the request (error).
//
// confirm MUST be true — the plan forbids any unattended byte from ever leaving the app toward a
// vendor server. name is "ffmpeg" or "ghostscript".
func (m *Manager) Install(ctx context.Context, name string, confirm bool) error {
	name = strings.ToLower(strings.TrimSpace(name))
	m.mu.Lock()
	src, known := m.sources[name]
	m.mu.Unlock()
	if !known {
		return fmt.Errorf("unknown middleware %q (valid: %s)", name, strings.Join(ComponentOrder, ", "))
	}
	if !confirm {
		return fmt.Errorf("%s installation requires explicit user confirmation", name)
	}
	if err := validateSource(name, src); err != nil {
		return err
	}

	m.mu.Lock()
	if _, busy := m.active[name]; busy {
		m.mu.Unlock()
		return fmt.Errorf("%s installation is already running", name)
	}
	cctx, cancel := context.WithCancel(ctx)
	m.active[name] = &installRun{
		cancel: cancel,
		last:   Status{Name: name, State: StateInstalling, Percent: pct(0)},
	}
	delete(m.lastErr, name)
	m.mu.Unlock()

	m.emitStatus(m.activeSnapshot(name))
	go m.runInstall(cctx, name, src)
	return nil
}

// Cancel aborts an in-flight install (deleting everything it had written so far) and reports
// whether a workflow was actually running.
func (m *Manager) Cancel(name string) bool {
	name = strings.ToLower(strings.TrimSpace(name))
	m.mu.Lock()
	run, ok := m.active[name]
	m.mu.Unlock()
	if !ok {
		return false
	}
	run.cancel()
	return true
}

// IsInstalling reports whether a workflow is running for the component (bound-layer helper).
func (m *Manager) IsInstalling(name string) bool {
	m.mu.Lock()
	_, ok := m.active[strings.ToLower(strings.TrimSpace(name))]
	m.mu.Unlock()
	return ok
}

// runInstall performs the pipeline; every terminal outcome goes through the emitter.
func (m *Manager) runInstall(ctx context.Context, name string, src Source) {
	target, terr := m.installTarget()
	if terr == nil {
		terr = m.install(ctx, name, src, target)
	}
	if terr != nil {
		if errors.Is(terr, context.Canceled) {
			m.finish(name, Status{Name: name, State: StateMissing, Error: "installation canceled"})
			return
		}
		m.mu.Lock()
		m.lastErr[name] = terr.Error()
		m.mu.Unlock()
		m.finish(name, Status{Name: name, State: StateError, Error: terr.Error()})
		return
	}

	path, source, err := m.resolve(primaryTool(name))
	if err != nil {
		e := fmt.Errorf("%s was installed but no longer resolves: %w", name, err)
		m.mu.Lock()
		m.lastErr[name] = e.Error()
		m.mu.Unlock()
		m.finish(name, Status{Name: name, State: StateError, Error: e.Error()})
		return
	}
	cctx, cancel := context.WithTimeout(ctx, versionProbeTimeout)
	version := m.probe(cctx, primaryTool(name), path)
	cancel()

	m.mu.Lock()
	m.versions[path] = version
	m.mu.Unlock()
	m.finish(name, Status{Name: name, State: StateFound, Path: path, Source: source, Version: version, Percent: pct(100)})
}

// install downloads, verifies and extracts src into target, promoting the files at the end.
func (m *Manager) install(ctx context.Context, name string, src Source, target string) error {
	workDir, err := os.MkdirTemp(target, "gconverter-mw-")
	if err != nil {
		return fmt.Errorf("cannot prepare the install folder: %w", err)
	}
	defer os.RemoveAll(workDir) // covers cancel, corrupt archives, promotion failures alike

	zipPath := filepath.Join(workDir, name+".download.zip")
	var lastPct = -1
	progress := func(done, total int64) {
		if total <= 0 {
			return // no Content-Length: indeterminate bar, no percent ticks
		}
		p := int(done * 90 / total) // the download owns 0..90, extraction/promotion the rest
		if p == lastPct {
			return
		}
		lastPct = p
		m.tick(name, p)
	}
	if _, err := m.download(ctx, src, zipPath, progress); err != nil {
		return err
	}

	m.tick(name, 92)
	if err := ctx.Err(); err != nil {
		return err
	}
	extractDir := filepath.Join(workDir, "unpacked")
	if err := os.MkdirAll(extractDir, 0o755); err != nil {
		return fmt.Errorf("cannot create the unpack folder: %w", err)
	}
	files, err := extractZip(ctx, zipPath, src.Files, src.FileSHA256, extractDir)
	if err != nil {
		return err
	}

	m.tick(name, 96)
	var promoted []string
	for _, f := range files {
		dst := filepath.Join(target, filepath.Base(f))
		if err := os.Rename(f, dst); err != nil {
			// Roll back whatever already landed so a half-installed tool never resolves.
			for _, p := range promoted {
				_ = os.Remove(p)
			}
			return fmt.Errorf("cannot place %s into %s (close any running conversions and retry): %w", filepath.Base(f), target, err)
		}
		promoted = append(promoted, dst)
	}
	return nil
}

// installTarget picks the landing directory: next to the exe when writable (docs/00 § 7.6 step 1
// then finds it with zero configuration), otherwise the managed %LOCALAPPDATA% folder (resolution
// step 4). Never requires admin, never writes outside these two spots.
func (m *Manager) installTarget() (string, error) {
	if dir := m.exeDir(); dir != "" && dirWritable(dir) {
		return dir, nil
	}
	managed := m.managedDir()
	if managed == "" {
		return "", errors.New("no writable middleware directory: the application folder is locked and %LOCALAPPDATA% is unavailable")
	}
	if err := os.MkdirAll(managed, 0o755); err != nil {
		return "", fmt.Errorf("cannot create the managed middleware folder: %w", err)
	}
	if !dirWritable(managed) {
		return "", fmt.Errorf("the managed middleware folder is not writable: %s", managed)
	}
	return managed, nil
}

// dirWritable probes a directory with a real create/delete round trip (read-only OneDrive
// placeholders and ACL-denied Program Files folders both fail this, which is exactly the point).
func dirWritable(dir string) bool {
	probeFile, err := os.CreateTemp(dir, ".gconverter-write-probe-*")
	if err != nil {
		return false
	}
	name := probeFile.Name()
	_ = probeFile.Close()
	_ = os.Remove(name)
	return true
}

// tick updates the in-flight snapshot and emits installing/percent.
func (m *Manager) tick(name string, percent int) {
	m.mu.Lock()
	run, ok := m.active[name]
	if ok {
		run.last = Status{Name: name, State: StateInstalling, Percent: pct(percent)}
	}
	m.mu.Unlock()
	if ok {
		m.emitStatus(run.last)
	}
}

// finish emits the terminal status and retires the in-flight record.
func (m *Manager) finish(name string, final Status) {
	m.mu.Lock()
	delete(m.active, name)
	m.mu.Unlock()
	m.emitStatus(final)
}

// emitStatus delivers one event payload; the emitter may be nil (library use without a UI).
func (m *Manager) emitStatus(st Status) {
	if m.emit != nil {
		m.emit(st)
	}
}

// activeSnapshot copies the current in-flight status (taken under the lock).
func (m *Manager) activeSnapshot(name string) Status {
	m.mu.Lock()
	defer m.mu.Unlock()
	if run, ok := m.active[name]; ok {
		return run.last
	}
	return Status{Name: name, State: StateInstalling, Percent: pct(0)}
}

// ---------------------------------------------------------------------------
// version probing (best effort; empty label never breaks the found state)
// ---------------------------------------------------------------------------

// versionProbeTimeout bounds one --version child process.
const versionProbeTimeout = 10 * time.Second

var (
	ffmpegVersionRe = regexp.MustCompile(`(?i)^ffmpeg version (\S+)`)
	gsVersionRe     = regexp.MustCompile(`(?i)ghostscript[ /]+([0-9]+(?:\.[0-9]+)*)`)
)

// ProbeVersion runs the resolved tool with its version switch through converter.RunHidden
// (CREATE_NO_WINDOW + Job Object — the AGENTS.md § 3.2 rules apply to helper spawns too) and
// extracts a short version label. Any failure yields "".
func ProbeVersion(ctx context.Context, tool, path string) string {
	var args []string
	switch tool {
	case converter.FFmpegExe:
		args = []string{"-hide_banner", "-version"}
	case converter.GhostscriptExe:
		args = []string{"-q", "-dNODISPLAY", "-dBATCH", "-dNOPAUSE", "-v"}
	default:
		return ""
	}
	var lines []string
	err := converter.RunHidden(ctx, path, args, func(stream, line string) {
		if stream == "stdout" && strings.TrimSpace(line) != "" {
			lines = append(lines, line)
		}
	})
	if len(lines) == 0 && err != nil {
		return ""
	}
	if tool == converter.FFmpegExe {
		return ParseFFmpegVersion(lines)
	}
	return ParseGhostscriptVersion(lines)
}

// ParseFFmpegVersion extracts the build label from `ffmpeg -version` stdout (first line shape:
// "ffmpeg version 9.1-essentials_build-www.gyan.dev Copyright (c) the FFmpeg developers").
func ParseFFmpegVersion(lines []string) string {
	if len(lines) == 0 {
		return ""
	}
	if mm := ffmpegVersionRe.FindStringSubmatch(strings.TrimSpace(lines[0])); mm != nil {
		return mm[1]
	}
	return ""
}

// ParseGhostscriptVersion extracts X.Y.Z from the gs banner line
// ("GPL Ghostscript 10.02.1 (2023-11-13)").
func ParseGhostscriptVersion(lines []string) string {
	for _, l := range lines {
		if mm := gsVersionRe.FindStringSubmatch(l); mm != nil {
			return mm[1]
		}
	}
	return ""
}
