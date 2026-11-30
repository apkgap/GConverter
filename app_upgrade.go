package main

// app_upgrade.go — the OURS-FEED upgrade probe + the self-update surface (docs/UPDATE_FLOW.md).
//
// The legacy chain shipped THREE dead code defects (download nulls the description → the
// install-on-exit promise can never fire; a NullReferenceException race during OnExit; closing
// the upgrade page cancels a pending download — docs/03 § 7 A1–A3). The port never reproduced
// them, and this revision replaces the SECOND half of the legacy compromise too: the probe used
// to read Tichau/FileConverter's version.xml — the abandoned upstream feed, which is why the
// page forever reported "up to date". The feed is now GitHub Releases on OUR repository
// (https://api.github.com/repos/apkgap/GConverter/releases/latest, User-Agent
// "GConverter-updater", 5 s budget, HTTPS pinned to the GitHub host set), and a real
// auto-updater (internal/updater) downloads, verifies and swaps the application in place.
//
// Deliberately NOT recreated: the "install when I exit" promise. The swap happens when the user
// presses Update (immediate, with an automatic restart), and ONLY a locked application folder
// defers it to the next launch through the staging marker. Settings, the context menu (HKCU keys
// reference the exe PATH, which never changes) and all user data are outside the write set.
//
// Frozen-surface decisions (contract ledger, docs/00 § 5.2 / docs/UPDATE_FLOW.md § Contract):
//   - CheckForUpgrade KEEPS its name, signature and the legacy one-day Registry gate +
//     versionNewer semantics; UpgradeInfoDTO stays exactly {latest, installed, available, url}
//     (URL = the release page — the manual-download escape hatch). Release/asset/progress data
//     cross the boundary through the NEW updater.Status DTO only (internal/updater owns it;
//     internal/domain was not touched).
//   - NEW bound methods (additive, like the middleware trio): DownloadUpdate, GetUpdateStatus,
//     ApplyUpdate, CancelUpdate, CleanupAfterUpdate.
//   - NEW event (9th): "update:progress" — payload is one updater.Status JSON object, emitted on
//     every state transition and throttled to ≤10 Hz for byte-progress ticks.

import (
	"fmt"
	"time"

	"github.com/apkgap/gconverter/internal/config"
	"github.com/apkgap/gconverter/internal/domain"
	"github.com/apkgap/gconverter/internal/ipc"
	"github.com/apkgap/gconverter/internal/updater"
)

// updaterBoundNames lists the self-update additions for the docs/00 § 5.2 registry (they are NOT
// part of the frozen 27; the frontend shims + contract ledger include them verbatim).
var updaterBoundNames = []string{"DownloadUpdate", "GetUpdateStatus", "ApplyUpdate", "CancelUpdate", "CleanupAfterUpdate"}

// EventUpdateProgress is the frozen event name (lowercase, colon separated, § 5.3 style).
const EventUpdateProgress = updater.EventProgressName

// parseRegistryCheckDate reads the Registry.xml LastUpdateCheckDate value the way the legacy
// does (Registry.cs:56-63 stores DateTime.Now.ToFileTime() TEXT and GetValue<long> crashes on
// anything else). Builds up to the GConverter rebrand mistakenly wrote RFC3339 here — which
// made the installed original File Converter fail with a modal "Can't convert registry value"
// error on every upgrade-gated start (A/B harness finding, docs/PERF_AB_REPORT.md). The writer
// is back to the legacy FILETIME format; the reader stays tolerant of the old bad values.
func parseRegistryCheckDate(value string) (time.Time, error) {
	if t, err := config.ParseFileTime(value); err == nil {
		return t, nil
	}
	return time.Parse(time.RFC3339, value)
}

// checkForUpgradeOnce implements the § 4.6 gate + fetch + comparison with the frozen semantics,
// now against the GitHub Releases feed of THIS project:
//   - file-Registry LastUpdateCheckDate within 1 day → skip (return cached finding, else nil);
//   - fetch releases/latest + checksums.txt (5 s budget, pinned hosts);
//   - semantic compare Major→Minor→Patch against the embedded version (legacy Version operators);
//   - store the check timestamp; publish the DTO on a real upgrade; remember the release in the
//     updater so DownloadUpdate knows what to fetch;
//   - offline / 404 (no release published yet) / malformed manifest → clean "cannot check" state
//     recorded on the updater status (never a dialog, never a stale success).
func (a *App) checkForUpgradeOnce() *domain.UpgradeInfoDTO {
	a.mu.Lock()
	cached := a.upgrade
	a.mu.Unlock()

	ctx := a.contextOrBackground()
	if a.deps.Store != nil {
		if last, err := a.deps.Store.RegistryValue(ctx, domain.RegistryKeyLastUpdateCheckDate); err == nil && last != "" {
			if t, perr := parseRegistryCheckDate(last); perr == nil && time.Since(t) < 24*time.Hour {
				return cached // day gate; cached finding (nil = none known)
			}
		}
	}

	rel, err := a.updaterService().Check(ctx)
	if err != nil {
		if a.log != nil {
			a.log.Log("Failed to check upgrade: %v.", err)
		}
		return cached // a failed check keeps the last known truth; the status explains why
	}
	if a.deps.Store != nil {
		if serr := a.deps.Store.SetRegistryValue(ctx, domain.RegistryKeyLastUpdateCheckDate,
			config.FormatFileTime(time.Now())); serr != nil && a.log != nil {
			a.log.Log("Failed to store LastUpdateCheckDate: %v.", serr)
		}
	}

	// legacy: `if (versionDescription.LatestVersion <= Application.ApplicationVersion) return null;`
	if !versionNewer(rel.Major, rel.Minor, rel.Patch,
		ipc.VersionMajor, ipc.VersionMinor, ipc.VersionPatch) {
		return nil
	}
	info := &domain.UpgradeInfoDTO{
		Latest:    versionDisplay(rel.Major, rel.Minor, rel.Patch),
		Installed: ipc.FullVersionString(),
		Available: true,
		URL:       rel.HTMLURL,
	}
	a.mu.Lock()
	a.upgrade = info
	a.mu.Unlock()
	if a.log != nil {
		a.log.Log("A new version of GConverter has been found: %s.", info.Latest)
	}
	return info
}

// versionNewer is the legacy Version operator chain (Version.cs:75-90): Major→Minor→Patch.
func versionNewer(aMajor, aMinor, aPatch, bMajor, bMinor, bPatch int) bool {
	if aMajor != bMajor {
		return aMajor > bMajor
	}
	if aMinor != bMinor {
		return aMinor > bMinor
	}
	return aPatch > bPatch
}

// versionDisplay applies the legacy ToString rule (omit a zero patch) to manifest values.
func versionDisplay(major, minor, patch int) string {
	if patch == 0 {
		return fmt.Sprintf("%d.%d", major, minor)
	}
	return fmt.Sprintf("%d.%d.%d", major, minor, patch)
}

// ---------------------------------------------------------------------------
// updater wiring (lazy, per-App — same sink pattern as middlewareManager)
// ---------------------------------------------------------------------------

// updaterService lazily constructs the self-update manager bound to this App: production
// defaults for feed/paths, the App logger, the diagnostics flush seam and the Wails event sink.
// Tests (and exotic launches) may pre-set App.updater instead.
func (a *App) updaterService() *updater.Manager {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.updater == nil {
		a.updater = updater.New(updater.Options{
			Current: func() (int, int, int) { return ipc.VersionMajor, ipc.VersionMinor, ipc.VersionPatch },
			Emit: func(st updater.Status) {
				a.emit(EventUpdateProgress, st)
			},
			Log: func(format string, args ...any) {
				if a.log != nil {
					a.log.Log(format, args...)
				}
			},
			Flush: func() {
				if a.log != nil {
					a.log.Flush()
				}
			},
		})
	}
	return a.updater
}

// upgradeMaintenance runs the startup housekeeping (docs/UPDATE_FLOW.md § Startup): stale
// artifact cleanup first, then the deferred swap a locked previous session left behind. It is
// best-effort and never blocks startup; a successful deferred swap exits this process (the
// updated binary is already relaunching).
func (a *App) upgradeMaintenance() {
	if a.log != nil {
		if removed := a.updaterService().Cleanup(); removed > 0 {
			a.log.Log("Update maintenance removed %d stale update artifact(s).", removed)
		}
	}
	a.updaterService().TryDeferredApply(a.contextOrBackground())
}

// ---------------------------------------------------------------------------
// bound methods (additive to the frozen § 5.2 list)
// ---------------------------------------------------------------------------

// DownloadUpdate starts the confirmed archive download into %LOCALAPPDATA%\GConverter\update
// (async: it returns once the workflow is accepted; progress and the terminal state arrive on
// update:progress). confirm MUST be true — same gate semantics as InstallMiddleware; the Upgrade
// view collects the acknowledgement (size + checksum state from GetUpdateStatus) first. When the
// release ships no checksums.txt the archive is staged unverified and the log says so.
func (a *App) DownloadUpdate(confirm bool) error {
	err := a.updaterService().Download(a.contextOrBackground(), confirm)
	if err != nil && a.log != nil {
		a.log.Log("Update download rejected: %v.", err)
	}
	return err
}

// GetUpdateStatus snapshots the updater state machine:
// {state: idle|downloading|verifying|staged|swapping|error, percent, bytesDone/bytesTotal,
//
//	stagedPath, newVersion, assetName, assetSize, hasChecksum, checksumSource, deferred,
//	checkError, noRelease, lastCheck, error}.
func (a *App) GetUpdateStatus() updater.Status {
	return a.updaterService().Status()
}

// ApplyUpdate performs the swap NOW: the running exe is renamed aside (Windows permits renaming
// a running image), the verified payload is copied over the application folder with per-file
// rollback, the new binary is relaunched and this process exits 0. Refused while conversions are
// running. A locked application folder does NOT lose the update: it stays staged and the next
// startup finishes it automatically (up to three attempts).
func (a *App) ApplyUpdate() error {
	if a.deps.Engine != nil {
		for _, j := range a.deps.Engine.Jobs() {
			if !j.State.Terminal() {
				return fmt.Errorf("Finish or cancel the running conversions before updating.")
			}
		}
	}
	return a.updaterService().Apply(a.contextOrBackground())
}

// CancelUpdate aborts an in-flight download and deletes every partial artifact. It reports
// whether a workflow was actually running — false means "nothing to cancel".
func (a *App) CancelUpdate() bool {
	return a.updaterService().Cancel()
}

// CleanupAfterUpdate deletes renamed *.exe.old-* remnants next to the running exe and stale
// staging artifacts whose version the running build already includes. It is called from startup
// (upgradeMaintenance) and bound so the Upgrade view can offer a manual sweep; it never touches
// settings, user data, middleware or any other file. Returns the number of removed entries.
func (a *App) CleanupAfterUpdate() int {
	return a.updaterService().Cleanup()
}
