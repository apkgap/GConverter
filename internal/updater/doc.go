// Package updater implements GConverter's self-update workflow (docs/UPDATE_FLOW.md): the GitHub
// Releases feed probe, the confirmed download + SHA-256 verification into the per-user staging
// folder, the in-place binary swap (Windows renames a running exe legally, so we rename ourselves
// out of the way, copy the new payload in, relaunch and exit) and the stale-artifact cleanup that
// finishes a deferred swap on the next launch.
//
// Design rules (hard, mirrors the mwmanager house style):
//
//   - HTTPS only, pinned GitHub hosts (api.github.com + the release-asset redirect hosts), full
//     TLS verification, a 5 s feed budget and a 300 MB archive cap.
//   - NOTHING is ever applied without an explicit user confirmation (confirm == true, same gate
//     semantics as InstallMiddleware) and nothing outside the staging folder
//     (%LOCALAPPDATA%\GConverter\update) and the application folder is ever written. Settings and
//     user data live under %LOCALAPPDATA%\FileConverter and are untouchable by design; the HKCU
//     context-menu registration keeps working because the exe path never changes across a swap.
//   - Integrity: the release's checksums.txt asset (or the asset's GitHub digest field) pins the
//     archive SHA-256. Without any checksum the download still proceeds (GitHub HTTPS is the
//     trust root) but the manager records the fact so the UI can show the size and the unverified
//     warning before the user confirms.
//   - Extraction is path-traversal-guarded (absolute paths, drive letters, ".." segments and zip
//     entries escaping the unpack folder are rejected) and the payload's single common root
//     folder (the release convention GConverter-<ver>-win64/) is stripped before copying.
//   - The legacy install-on-exit chain (docs/03 § 7 A1-A3: download nulls the description, the
//     install promise never fires, OnExit races a NullReferenceException) is deliberately NOT
//     reproduced. This package never defers work to process exit: an update is applied when the
//     user presses Update (immediate swap + restart), and only a locked application folder
//     defers the swap to the next startup via the staging-folder marker.
//   - Every ambient dependency (HTTP client, staging dir, app dir, current version, relaunch,
//     process exit, log, emit) is injectable through Options, so the whole pipeline runs against
//     httptest fakes and temp folders in tests: no test touches the real network, %LOCALAPPDATA%
//     or a real process.
package updater
