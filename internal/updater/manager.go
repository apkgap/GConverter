package updater

// manager.go — the self-update state machine (docs/UPDATE_FLOW.md). One Manager per App; every
// ambient dependency is injectable through Options so the whole pipeline (feed → download →
// verify → unpack → swap → relaunch → cleanup) runs against httptest servers and temp folders in
// tests, never touching the real network, %LOCALAPPDATA% or a real process.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// MaxArchiveMB is the human-readable cap quoted in error messages (300 MB, docs/UPDATE_FLOW.md).
const MaxArchiveMB = MaxDownloadBytes >> 20

// markerFileName is the staging-folder record that makes a staged update survive a restart
// (deferred swap + startup cleanup).
const markerFileName = "pending-swap.json"

// oldExePattern matches the renamed self (gconverter.exe.old-20261130-120101) — the ONLY files
// Cleanup is allowed to delete inside the application folder.
var oldExePattern = regexp.MustCompile(`(?i)^.+\.exe\.old-\d{8}-\d{6}$`)

// archiveVersionPattern pulls a version out of a staged zip name for staleness sweeps.
var archiveVersionPattern = regexp.MustCompile(`(?i)^GConverter-(\d+)\.(\d+)(?:\.(\d+))?-win64\.zip$`)

// Options injects every ambient dependency. Zero values select the production defaults.
type Options struct {
	// FeedURL overrides the GitHub Releases endpoint; "" → DefaultFeedURL (env seam applies).
	FeedURL string
	// Client is the HTTP client; nil → NewClient(AllowedHosts).
	Client *http.Client
	// AllowedHosts is the pinned host set; nil → AllowedHosts() + GCONVERTER_UPDATE_ALLOW_HOSTS.
	AllowedHosts map[string]bool
	// StagingDir returns %LOCALAPPDATA%\GConverter\update by default (tests inject a temp dir).
	StagingDir func() string
	// AppDir returns the directory of the running executable by default.
	AppDir func() string
	// ExePath returns the full path of the running executable by default.
	ExePath func() string
	// Current returns the running (Major, Minor, Patch); nil → (0,0,0) — every release is newer.
	Current func() (int, int, int)
	// Relaunch starts the updated executable; nil → the platform default (detached spawn).
	// Tests inject a recorder so no process is ever spawned.
	Relaunch func() error
	// Exit terminates the process after a successful relaunch; nil → func(code int){ os.Exit(code) }.
	// Tests inject a recorder.
	Exit func(code int)
	// Flush drains the diagnostics logger BEFORE the swap exits the process; nil → no-op.
	Flush func()
	// Emit receives every Status publish (state transitions always, progress ≤10 Hz); nil → silent.
	Emit func(Status)
	// Log mirrors domain.Logger.Log; nil → silent.
	Log func(format string, args ...any)
	// Throttle is the progress emission floor (≤10 Hz contract); 0 → 100 * time.Millisecond.
	Throttle time.Duration
	// Now is the clock (tests pin it); nil → time.Now.
	Now func() time.Time
}

// marker is the JSON body of pending-swap.json.
type marker struct {
	Version     string `json:"version"` // release version full form ("2.2.2")
	TagName     string `json:"tagName"`
	AssetName   string `json:"assetName"`
	StagedZip   string `json:"stagedZip"`
	UnpackedDir string `json:"unpackedDir"`
	ArchiveSHA  string `json:"archiveSha256"` // "" when the release shipped no checksum
	CreatedAt   string `json:"createdAt"`     // RFC3339
	Attempts    int    `json:"attempts"`      // failed startup swaps before giving up
	// AutoApplyOnStart is set ONLY when a user-requested swap failed because the exe was locked:
	// the next startup finishes exactly that swap (docs/UPDATE_FLOW.md § Deferred swap).
	AutoApplyOnStart bool `json:"autoApplyOnStart"`
	// ChecksumSource records how the staged archive was verified ("checksums.txt", "asset digest"
	// or "" = unverified, user-confirmed only). It lets the UI report honestly after a restart.
	ChecksumSource string `json:"checksumSource"`
}

// Manager drives the update workflow. All exported methods are safe for concurrent use.
type Manager struct {
	feedURL    string
	client     *http.Client
	allowed    map[string]bool
	stagingDir func() string
	appDir     func() string
	exePath    func() string
	current    func() (int, int, int)
	relaunch   func() error
	exit       func(int)
	flush      func()
	emit       func(Status)
	log        func(format string, args ...any)
	throttle   time.Duration
	now        func() time.Time

	mu            sync.Mutex
	state         string
	percent       *int
	bytesDone     int64
	bytesTotal    int64
	release       *Release // newest release known NEWER than the running version
	checkError    string
	checkError404 bool
	lastCheck     time.Time
	err           string
	deferred      bool
	running       bool // a download pipeline owns the staging folder right now
	cancel        context.CancelFunc
	mrk           *marker   // staged update on disk (synced lazily at first use)
	synced        bool      // staging scan happened
	lastEmit      time.Time // publish throttle bookkeeping
	lastEmitState string
	pendingExe    string // app-folder exe the relaunch step must start after a swap
}

// New builds a Manager with the option defaults documented on Options.
func New(opts Options) *Manager {
	feed := opts.FeedURL
	if feed == "" {
		feed = feedURLOrEnv()
	}
	allowed := opts.AllowedHosts
	if allowed == nil {
		allowed = allowedHostsFor(hostsFromEnv())
	}
	client := opts.Client
	if client == nil {
		client = NewClient(allowed)
	} else {
		// Pin redirects on the exact client we will use (same belt as internal/mwmanager).
		client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
			if len(via) >= 10 {
				return errors.New("too many redirects")
			}
			return checkEndpoint(allowed, req.URL.String())
		}
	}
	m := &Manager{
		feedURL:    feed,
		client:     client,
		allowed:    allowed,
		stagingDir: opts.StagingDir,
		appDir:     opts.AppDir,
		exePath:    opts.ExePath,
		current:    opts.Current,
		relaunch:   opts.Relaunch,
		exit:       opts.Exit,
		flush:      opts.Flush,
		emit:       opts.Emit,
		log:        opts.Log,
		throttle:   opts.Throttle,
		now:        opts.Now,
		state:      StateIdle,
	}
	if m.throttle <= 0 {
		m.throttle = 100 * time.Millisecond
	}
	if m.now == nil {
		m.now = time.Now
	}
	if m.stagingDir == nil {
		m.stagingDir = DefaultStagingDir
	}
	if m.appDir == nil {
		m.appDir = defaultAppDir
	}
	if m.exePath == nil {
		m.exePath = defaultExePath
	}
	if m.current == nil {
		m.current = func() (int, int, int) { return 0, 0, 0 }
	}
	if m.relaunch == nil {
		m.relaunch = m.defaultRelaunch
	}
	if m.exit == nil {
		m.exit = func(code int) { os.Exit(code) }
	}
	if m.flush == nil {
		m.flush = func() {}
	}
	return m
}

// DefaultStagingDir is %LOCALAPPDATA%\GConverter\update on Windows (via the OS cache dir, which
// equals LOCALAPPDATA there); "" when no cache folder exists.
func DefaultStagingDir() string {
	cache, err := os.UserCacheDir()
	if err != nil || cache == "" {
		return ""
	}
	return filepath.Join(cache, "GConverter", "update")
}

func defaultAppDir() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	return filepath.Dir(exe)
}

func defaultExePath() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	return exe
}

// ---------------------------------------------------------------------------
// feed check
// ---------------------------------------------------------------------------

// Check probes the release feed, refreshes the check-state fields and remembers the release when
// it is newer than the running version. The error (possibly *FeedError) is returned verbatim for
// the caller's log line; the state machine stays in its previous operation state — a failed check
// never wipes a staged update.
func (m *Manager) Check(ctx context.Context) (*Release, error) {
	m.mu.Lock()
	m.syncLocked(ctx)
	m.mu.Unlock()

	rel, err := FetchRelease(ctx, m.client, m.feedURL, m.allowed, FeedTimeout)
	m.mu.Lock()
	m.lastCheck = m.now()
	if err != nil {
		m.checkError = err.Error()
		m.checkError404 = false
		if fe, ok := err.(*FeedError); ok && fe.Kind == FeedErrorNoRelease {
			m.checkError = "no GitHub release has been published yet"
			m.checkError404 = true
		}
		m.mu.Unlock()
		m.publish(m.snapshotLocked(), true)
		return nil, err
	}
	m.checkError = ""
	m.checkError404 = false
	cmaj, cmin, cpat := m.current()
	if rel.Newer(cmaj, cmin, cpat) {
		m.release = rel
	} else {
		m.release = nil
	}
	m.err = ""
	snap := m.snapshotLocked()
	m.mu.Unlock()
	m.publish(snap, true)
	return rel, nil
}

// KnownRelease returns the newest known release that is newer than the running version (nil when
// none — the honest basis for the Update button's enablement).
func (m *Manager) KnownRelease() *Release {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.release
}

// ---------------------------------------------------------------------------
// download + verify + stage
// ---------------------------------------------------------------------------

// Download validates the request, then runs the download→verify→unpack→stage pipeline in the
// background; progress and the terminal state arrive through the emitter. It returns
// synchronously: either the workflow started (nil) or the request was rejected (error).
//
// confirm MUST be true — the update-flow contract forbids unattended byte (same gate semantics
// as InstallMiddleware). When the release ships no checksum, the confirmation is what covers the
// unverified archive; the caller must have shown the size and the checksum state first (the
// Status fields exist exactly for that UI step).
func (m *Manager) Download(ctx context.Context, confirm bool) error {
	m.mu.Lock()
	m.syncLocked(ctx)
	if !confirm {
		m.mu.Unlock()
		return errors.New("update download requires explicit user confirmation")
	}
	if m.running {
		m.mu.Unlock()
		return errors.New("an update download is already running")
	}
	if m.state == StateSwapping {
		m.mu.Unlock()
		return errors.New("an update is being applied right now")
	}
	rel := m.release
	if rel == nil {
		m.mu.Unlock()
		return errors.New("no update is known - check for updates first")
	}
	if m.mrk != nil && m.mrk.AssetName == rel.AssetName {
		m.mu.Unlock()
		return fmt.Errorf("update %s is already downloaded and staged", m.mrk.Version)
	}
	stale := m.mrk // a different staged version is discarded before the new download starts
	cctx, cancel := context.WithCancel(ctx)
	m.running = true
	m.cancel = cancel
	m.state = StateDownloading
	m.percent = pct(0)
	m.bytesDone, m.bytesTotal = 0, 0
	m.err = ""
	m.deferred = false
	out := m.snapshotLocked()
	m.mu.Unlock()
	if stale != nil {
		_ = os.Remove(stale.StagedZip)
		_ = os.RemoveAll(stale.UnpackedDir)
		if staging := m.stagingDir(); staging != "" {
			_ = os.Remove(filepath.Join(staging, markerFileName))
		}
	}
	m.publish(out, true)

	go m.runDownload(cctx, cancel, rel)
	return nil
}

// Cancel aborts an in-flight download (deleting every partial artifact) and reports whether a
// workflow was actually running.
func (m *Manager) Cancel() bool {
	m.mu.Lock()
	run, cancel := m.running, m.cancel
	m.mu.Unlock()
	if !run || cancel == nil {
		return false
	}
	cancel()
	return true
}

// IsRunning reports whether a download pipeline is in flight.
func (m *Manager) IsRunning() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.running
}

func (m *Manager) runDownload(ctx context.Context, cancel context.CancelFunc, rel *Release) {
	fail := func(err error) {
		m.mu.Lock()
		m.running = false
		m.cancel = nil
		m.state = StateError
		m.err = err.Error()
		m.percent = nil
		out := m.snapshotLocked()
		m.mu.Unlock()
		_ = os.Remove(filepath.Join(m.stagingDir(), rel.AssetName))
		m.publish(out, true)
		cancel()
	}
	abort := func(err error) { // context cancellation is not an error state
		m.mu.Lock()
		m.running = false
		m.cancel = nil
		m.state = StateIdle
		m.err = ""
		m.percent = nil
		m.bytesDone, m.bytesTotal = 0, 0
		out := m.snapshotLocked()
		m.mu.Unlock()
		m.logf("Update download canceled.")
		m.publish(out, true)
		cancel()
	}

	staging := m.stagingDir()
	if staging == "" {
		fail(errors.New("no staging folder is available: the user cache directory does not exist"))
		return
	}
	if err := os.MkdirAll(staging, 0o755); err != nil {
		fail(fmt.Errorf("cannot create the update staging folder: %w", err))
		return
	}
	zipPath := filepath.Join(staging, rel.AssetName)

	var lastPct = -1
	progress := func(done, total int64) {
		p := -1
		if total > 0 {
			p = int(done * 90 / total) // download owns 0..90; verify + unpack own 92/98
		}
		m.mu.Lock()
		m.bytesDone, m.bytesTotal = done, total
		if p >= 0 {
			if p == lastPct {
				m.mu.Unlock()
				return
			}
			lastPct = p
			m.percent = pct(p)
		} else {
			m.percent = nil
		}
		out := m.snapshotLocked()
		m.mu.Unlock()
		m.publish(out, false) // throttled tick
	}

	if _, err := downloadArchive(ctx, m.client, m.allowed, rel.AssetURL, zipPath, rel.ArchiveSHA256, progress); err != nil {
		if errors.Is(err, context.Canceled) {
			abort(err)
			return
		}
		fail(err)
		return
	}
	if err := ctx.Err(); err != nil {
		abort(err)
		return
	}

	// verifying: when the feed did not pin the digest (no checksums.txt, no GitHub digest) the
	// archive still gets its computed sha256 recorded in the marker — not as verification, but so
	// the apply step and the logs speak about the exact bytes that were staged.
	m.mu.Lock()
	m.state = StateVerifying
	m.percent = pct(92)
	out := m.snapshotLocked()
	m.mu.Unlock()
	m.publish(out, true)

	archiveSHA, herr := fileSHA256(zipPath)
	if herr != nil {
		fail(herr)
		return
	}
	if rel.ArchiveSHA256 != "" && !strings.EqualFold(rel.ArchiveSHA256, archiveSHA) {
		fail(fmt.Errorf("archive sha256 mismatch (want %s, got %s)", rel.ArchiveSHA256, archiveSHA))
		return
	}
	if rel.ArchiveSHA256 == "" {
		m.logf("Release %s ships no checksums.txt asset: the archive is staged UNVERIFIED "+
			"(sha256 %s recorded in the staging marker).", rel.Version, archiveSHA)
	}

	unpacked := filepath.Join(staging, "unpacked", rel.VersionFull)
	if _, uerr := unpackArchive(ctx, zipPath, unpacked); uerr != nil {
		_ = os.Remove(zipPath)
		fail(fmt.Errorf("the release archive was rejected: %w", uerr))
		return
	}
	if !hasExeFile(unpacked) {
		_ = os.Remove(zipPath)
		_ = os.RemoveAll(unpacked)
		fail(fmt.Errorf("the release archive carries no executable payload"))
		return
	}

	mrk := &marker{
		Version:        rel.VersionFull,
		TagName:        rel.TagName,
		AssetName:      rel.AssetName,
		StagedZip:      zipPath,
		UnpackedDir:    unpacked,
		ArchiveSHA:     archiveSHA,
		CreatedAt:      m.now().UTC().Format(time.RFC3339),
		ChecksumSource: rel.ChecksumSource,
	}
	if err := writeMarker(staging, mrk); err != nil {
		_ = os.Remove(zipPath)
		_ = os.RemoveAll(unpacked)
		fail(fmt.Errorf("the staging folder could not be finalized: %w", err))
		return
	}

	m.mu.Lock()
	m.running = false
	m.cancel = nil
	m.state = StateStaged
	m.percent = pct(100)
	m.bytesDone, m.bytesTotal = rel.AssetSize, rel.AssetSize
	m.mrk = mrk
	m.err = ""
	out = m.snapshotLocked()
	m.mu.Unlock()
	m.logf("Update %s staged in %s.", mrk.Version, staging)
	m.publish(out, true)
	cancel()
}

// ---------------------------------------------------------------------------
// apply (swap)
// ---------------------------------------------------------------------------

// Apply performs the swap NOW (docs/UPDATE_FLOW.md § Swap mechanics): rename the running
// executable aside (Windows permits renaming a running exe), copy the verified payload over the
// application folder, relaunch the new binary and exit. A locked executable is NOT fatalised:
// the staged update is marked deferred and the next startup finishes it.
//
// The staging folder and the application folder are the ONLY write targets. On any copy failure
// everything is rolled back from per-file backups taken seconds earlier.
func (m *Manager) Apply(ctx context.Context) error {
	m.mu.Lock()
	m.syncLocked(ctx)
	if m.running {
		m.mu.Unlock()
		return errors.New("the update download has not finished yet")
	}
	if m.state == StateSwapping {
		m.mu.Unlock()
		return errors.New("an update is being applied right now")
	}
	mrk := m.mrk
	m.mu.Unlock()
	if mrk == nil {
		return errors.New("no verified update is staged - download the update first")
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	// staleness guard: never downgrade onto a newer/equal running version
	cmaj, cmin, cpat := m.current()
	vmaj, vmin, vpat, ok := parseVersionFields(mrk.Version)
	if !ok {
		return fmt.Errorf("the staged update version %q is unusable", mrk.Version)
	}
	if !versionNewer(vmaj, vmin, vpat, cmaj, cmin, cpat) {
		m.forgetStaged("staged update is not newer than the running version")
		return fmt.Errorf("the staged update %s is not newer than the running version", mrk.Version)
	}

	appDir := m.appDir()
	exe := m.exePath()
	if appDir == "" || exe == "" {
		return errors.New("the application folder could not be determined")
	}
	if !dirWritable(appDir) {
		err := fmt.Errorf("the application folder %s is not writable - close any other GConverter "+
			"instance (or move the app to a writable folder), or update manually from the release page", appDir)
		m.markError(err.Error())
		return err
	}

	// re-verify the staged bytes before touching anything (cheap: the zip is local)
	if mrk.ArchiveSHA != "" {
		if got, herr := fileSHA256(mrk.StagedZip); herr != nil {
			return herr
		} else if !strings.EqualFold(got, mrk.ArchiveSHA) {
			m.forgetStaged("staged archive no longer matches its recorded sha256")
			return errors.New("the staged archive no longer matches its recorded sha256 - download the update again")
		}
	}
	if _, statErr := os.Stat(mrk.UnpackedDir); statErr != nil {
		m.forgetStaged("staged unpack folder is gone")
		return errors.New("the staged unpack folder is gone - download the update again")
	}

	m.mu.Lock()
	m.state = StateSwapping
	m.err = ""
	out := m.snapshotLocked()
	m.mu.Unlock()
	m.publish(out, true)

	// 1. rename ourselves out of the way
	oldName := filepath.Base(exe) + ".old-" + m.now().UTC().Format("20060102-150405")
	oldPath := filepath.Join(filepath.Dir(exe), oldName)
	renameErr := os.Rename(exe, oldPath)
	if renameErr != nil {
		// locked by something that survives us (another instance, AV scan): defer to next start
		m.mu.Lock()
		m.state = StateStaged
		m.deferred = true
		if m.mrk != nil {
			m.mrk.AutoApplyOnStart = true
		}
		out := m.snapshotLocked()
		m.mu.Unlock()
		if werr := writeMarker(m.stagingDir(), mrk); werr != nil {
			m.logf("Could not persist the deferred-update marker: %v.", werr)
		}
		msg := fmt.Sprintf("GConverter could not be restarted right now (the application is in use) - "+
			"the update will finish automatically the next time GConverter starts (%v)", renameErr)
		m.logf("%s", msg)
		m.publish(out, true)
		return errors.New("the application is in use - the update will finish the next time GConverter starts")
	}

	// 2. copy the payload over the app folder with per-file backups (staging-local backup dir,
	//    deleted together with the rest of the staging folder once the swap is final)
	backupDir := filepath.Join(m.stagingDir(), "backup")
	rollback, err := copyTree(ctx, mrk.UnpackedDir, appDir, backupDir)
	if err != nil {
		// roll back: restore every overwritten file, delete the fresh ones, rename self back
		if restoreErr := rollback(); restoreErr != nil {
			m.logf("Update rollback incomplete: %v", restoreErr)
		}
		if rrErr := os.Rename(oldPath, exe); rrErr != nil {
			m.logf("Update rollback could not restore %s: %v", filepath.Base(exe), rrErr)
		}
		_ = os.RemoveAll(backupDir)
		m.mu.Lock()
		m.state = StateStaged // staged update survives; user can retry from the Upgrade page
		out := m.snapshotLocked()
		m.mu.Unlock()
		m.publish(out, true)
		return fmt.Errorf("the update could not be applied and was rolled back: %w", err)
	}

	// 3. success: clear the staging remnants, relaunch, exit
	// Relaunch target: the release convention name first, then the original exe name — the
	// running image path is NOT trustworthy after a self-rename on Windows.
	for _, cand := range []string{filepath.Join(appDir, "gconverter.exe"), exe} {
		if _, serr := os.Stat(cand); serr == nil {
			m.pendingExe = cand
			break
		}
	}
	if err := m.consumeStaging(mrk); err != nil {
		m.logf("The update landed but staging cleanup failed: %v.", err)
	}
	_ = os.RemoveAll(backupDir)
	m.flush()
	if err := m.relaunch(); err != nil {
		m.markError(fmt.Sprintf("GConverter was updated but could not be restarted automatically: %v - "+
			"start it again yourself from %s", err, appDir))
		return fmt.Errorf("GConverter was updated but could not be restarted automatically (%v) - "+
			"start it again from the application folder", err)
	}
	m.logf("GConverter updated to %s; restarting.", mrk.Version)
	m.exit(0)
	return nil // unreachable with the default exit; tests observe the recorder instead
}

// TryDeferredApply finishes a swap that a previous session could not complete (locked exe).
// Returns true when a swap STARTED (the process exits on success); failures keep the staged
// update for the next attempt and give up after three.
func (m *Manager) TryDeferredApply(ctx context.Context) bool {
	m.mu.Lock()
	m.syncLocked(ctx)
	mrk := m.mrk
	start := mrk != nil && mrk.AutoApplyOnStart
	m.mu.Unlock()
	if !start {
		return false
	}
	if err := m.Apply(ctx); err != nil {
		m.mu.Lock()
		if m.mrk != nil {
			m.mrk.Attempts++
			if m.mrk.Attempts >= 3 {
				m.mrk.AutoApplyOnStart = false
				m.logf("The deferred update %s failed 3 startup attempts - it stays staged; run Update from the Upgrade page.", m.mrk.Version)
			}
			_ = writeMarker(m.stagingDir(), m.mrk)
		}
		m.mu.Unlock()
		return false
	}
	return true // Apply exited the process
}

// ---------------------------------------------------------------------------
// startup cleanup
// ---------------------------------------------------------------------------

// Cleanup removes self-update remnants: renamed old executables in the application folder and
// stale staging artifacts for versions the running build already includes. It NEVER touches
// anything else in the app folder (settings, user middleware, unrelated files stay untouched)
// and never deletes a staged update that is still newer than the running version (that one is
// either awaited by the user or by the deferred-swap marker). Returns the number of removed
// filesystem entries.
func (m *Manager) Cleanup() int {
	m.mu.Lock()
	m.syncLocked(context.Background())
	mrk := m.mrk
	m.mu.Unlock()

	removed := 0
	if dir := m.appDir(); dir != "" {
		if entries, err := os.ReadDir(dir); err == nil {
			for _, e := range entries {
				if e.IsDir() || !oldExePattern.MatchString(e.Name()) {
					continue
				}
				if err := os.Remove(filepath.Join(dir, e.Name())); err == nil {
					removed++
					m.logf("Removed update remnant %s.", e.Name())
				} else {
					m.logf("Could not remove update remnant %s yet (still locked?): %v.", e.Name(), err)
				}
			}
		}
	}

	staging := m.stagingDir()
	if staging == "" {
		return removed
	}
	cmaj, cmin, cpat := m.current()
	notNewer := func(maj, min, pat int) bool { return !versionNewer(maj, min, pat, cmaj, cmin, cpat) }

	if mrk != nil {
		if vmaj, vmin, vpat, ok := parseVersionFields(mrk.Version); !ok || notNewer(vmaj, vmin, vpat) {
			m.forgetStaged("running version already includes the staged update")
			removed++
		}
	}
	// sweep leftover staging objects that no marker references anymore
	if entries, err := os.ReadDir(staging); err == nil {
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			if mm := archiveVersionPattern.FindStringSubmatch(e.Name()); mm != nil {
				maj, min, pat := atoiSafe(mm[1]), atoiSafe(mm[2]), atoiSafe(mm[3])
				if notNewer(maj, min, pat) && (mrk == nil || !strings.EqualFold(filepath.Base(mrk.StagedZip), e.Name())) {
					if err := os.Remove(filepath.Join(staging, e.Name())); err == nil {
						removed++
					}
				}
			}
		}
	}
	if entries, err := os.ReadDir(filepath.Join(staging, "unpacked")); err == nil {
		for _, e := range entries {
			if vmaj, vmin, vpat, ok := parseVersionFields(e.Name()); ok && notNewer(vmaj, vmin, vpat) &&
				(mrk == nil || !strings.EqualFold(filepath.Base(mrk.UnpackedDir), e.Name())) {
				if err := os.RemoveAll(filepath.Join(staging, "unpacked", e.Name())); err == nil {
					removed++
				}
			}
		}
	}
	return removed
}

// ---------------------------------------------------------------------------
// status + internals
// ---------------------------------------------------------------------------

// Status snapshots the updater state (lazily syncing the staging folder first so a restart sees
// the deferred update).
func (m *Manager) Status() Status {
	m.mu.Lock()
	m.syncLocked(context.Background())
	out := m.snapshotLocked()
	m.mu.Unlock()
	return out
}

// syncLocked reads pending-swap.json ONCE per process and adopts a still-valid staged update.
// Caller holds m.mu.
func (m *Manager) syncLocked(_ context.Context) {
	if m.synced {
		return
	}
	m.synced = true
	staging := m.stagingDir()
	if staging == "" {
		return
	}
	mrk, err := readMarker(staging)
	if err != nil || mrk == nil {
		return
	}
	if _, err := os.Stat(mrk.StagedZip); err != nil {
		_ = os.Remove(filepath.Join(staging, markerFileName))
		return
	}
	if _, err := os.Stat(mrk.UnpackedDir); err != nil {
		_ = os.Remove(filepath.Join(mrk.StagedZip))
		_ = os.Remove(filepath.Join(staging, markerFileName))
		return
	}
	m.mrk = mrk
	if m.state == StateIdle || m.state == StateError {
		m.state = StateStaged
	}
	m.deferred = mrk.AutoApplyOnStart
}

// forgetStaged drops the marker + staged files (with reason in the log) and returns to idle.
func (m *Manager) forgetStaged(reason string) {
	m.mu.Lock()
	mrk := m.mrk
	m.mrk = nil
	if m.state == StateStaged || m.state == StateError {
		m.state = StateIdle
		m.percent = nil
	}
	m.deferred = false
	out := m.snapshotLocked()
	m.mu.Unlock()
	if mrk != nil {
		_ = os.Remove(mrk.StagedZip)
		_ = os.RemoveAll(mrk.UnpackedDir)
		_ = os.Remove(filepath.Dir(mrk.UnpackedDir))
	}
	if staging := m.stagingDir(); staging != "" {
		_ = os.Remove(filepath.Join(staging, markerFileName))
	}
	m.logf("Staged update discarded (%s).", reason)
	m.publish(out, true)
}

// consumeStaging deletes the marker, archive and unpack folder after a successful swap.
func (m *Manager) consumeStaging(mrk *marker) error {
	first := error(nil)
	if err := os.Remove(mrk.StagedZip); err != nil && !errors.Is(err, os.ErrNotExist) && first == nil {
		first = err
	}
	if err := os.RemoveAll(mrk.UnpackedDir); err != nil && first == nil {
		first = err
	}
	// tidy the shared unpacked/ parent when the last version folder is gone (Remove fails on a
	// non-empty parent, which is exactly the right behaviour)
	_ = os.Remove(filepath.Dir(mrk.UnpackedDir))
	if staging := m.stagingDir(); staging != "" {
		if err := os.Remove(filepath.Join(staging, markerFileName)); err != nil && !errors.Is(err, os.ErrNotExist) && first == nil {
			first = err
		}
	}
	m.mu.Lock()
	m.mrk = nil
	m.release = nil
	m.deferred = false
	m.mu.Unlock()
	return first
}

// markError records a terminal failure note (staged artifacts, when they exist, stay).
func (m *Manager) markError(msg string) {
	m.mu.Lock()
	m.state = StateError
	m.err = msg
	m.percent = nil
	out := m.snapshotLocked()
	m.mu.Unlock()
	m.publish(out, true)
}

func (m *Manager) snapshotLocked() Status {
	st := Status{State: m.state, Percent: m.percent, BytesDone: m.bytesDone, BytesTotal: m.bytesTotal}
	if m.release != nil {
		st.NewVersion = m.release.Version
		st.AssetName = m.release.AssetName
		st.AssetSize = m.release.AssetSize
		st.HasChecksum = m.release.ArchiveSHA256 != ""
		st.ChecksumSource = m.release.ChecksumSource
	}
	if m.mrk != nil {
		st.StagedPath = m.mrk.StagedZip
		if m.release == nil {
			st.NewVersion = displayVersion3(m.mrk.Version)
			st.AssetName = filepath.Base(m.mrk.StagedZip)
			if st.AssetName == "" || st.AssetName == "." {
				st.AssetName = m.mrk.AssetName
			}
			st.HasChecksum = m.mrk.ChecksumSource != ""
			st.ChecksumSource = m.mrk.ChecksumSource
			if st.AssetSize == 0 {
				if fi, err := os.Stat(m.mrk.StagedZip); err == nil {
					st.AssetSize = fi.Size()
				}
			}
		}
	}
	st.Deferred = m.deferred
	st.CheckError = m.checkError
	st.NoRelease = m.checkError404
	if !m.lastCheck.IsZero() {
		st.LastCheck = m.lastCheck.UTC().Format(time.RFC3339)
	}
	st.Error = m.err
	return st
}

// publish sends the status, honouring the ≤10 Hz throttle WITHIN one state; transitions (force)
// always go out immediately.
func (m *Manager) publish(st Status, force bool) {
	if m.emit == nil {
		return
	}
	m.mu.Lock()
	now := m.now()
	if !force && st.State == m.lastEmitState && now.Sub(m.lastEmit) < m.throttle {
		m.mu.Unlock()
		return
	}
	m.lastEmit = now
	m.lastEmitState = st.State
	m.mu.Unlock()
	m.emit(st)
}

func (m *Manager) logf(format string, args ...any) {
	if m.log != nil {
		m.log(format, args...)
	}
}

// ---------------------------------------------------------------------------
// filesystem helpers
// ---------------------------------------------------------------------------

func readMarker(staging string) (*marker, error) {
	data, err := os.ReadFile(filepath.Join(staging, markerFileName))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var mrk marker
	if err := json.Unmarshal(data, &mrk); err != nil {
		return nil, fmt.Errorf("malformed %s: %w", markerFileName, err)
	}
	if mrk.StagedZip == "" || mrk.UnpackedDir == "" || mrk.Version == "" {
		return nil, fmt.Errorf("incomplete %s", markerFileName)
	}
	return &mrk, nil
}

func writeMarker(staging string, mrk *marker) error {
	if staging == "" {
		return errors.New("no staging folder available")
	}
	data, err := json.MarshalIndent(mrk, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(staging, markerFileName), data, 0o644)
}

func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", fmt.Errorf("cannot open %s: %w", filepath.Base(path), err)
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", fmt.Errorf("cannot hash %s: %w", filepath.Base(path), err)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// hasExeFile asserts that the unpacked payload carries at least one .exe at its top level — a
// zip that would leave the app folder without a launchable binary is rejected before the swap.
func hasExeFile(unpacked string) bool {
	entries, err := os.ReadDir(unpacked)
	if err != nil {
		return false
	}
	for _, e := range entries {
		if !e.IsDir() && strings.EqualFold(filepath.Ext(e.Name()), ".exe") {
			return true
		}
	}
	return false
}

// dirWritable probes with a real create/delete round trip (read-only OneDrive placeholders and
// ACL-denied Program Files folders both fail this — the Program Files handoff case).
func dirWritable(dir string) bool {
	probe, err := os.CreateTemp(dir, ".gconverter-update-probe-*")
	if err != nil {
		return false
	}
	name := probe.Name()
	_ = probe.Close()
	_ = os.Remove(name)
	return true
}

// parseVersionFields reads "2.2.2" / "2.2" (leading v tolerated).
func parseVersionFields(s string) (int, int, int, bool) {
	t := strings.TrimSpace(s)
	t = strings.TrimPrefix(t, "v")
	t = strings.TrimPrefix(t, "V")
	parts := strings.Split(t, ".")
	if len(parts) < 2 || len(parts) > 3 {
		return 0, 0, 0, false
	}
	out := []int{0, 0, 0}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return 0, 0, 0, false
		}
		out[i] = n
	}
	return out[0], out[1], out[2], true
}

// displayVersion3 renders a stored full version through the legacy display rule ("2.2.0" → "2.2").
func displayVersion3(full string) string {
	if maj, min, pat, ok := parseVersionFields(full); ok {
		return displayVersion(maj, min, pat)
	}
	return full
}

func atoiSafe(s string) int {
	n, err := strconv.Atoi(s)
	if err != nil {
		return 0
	}
	return n
}
