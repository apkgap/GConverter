package updater

// status.go — the shared status model for the self-update workflow. The JSON tags below are the
// wire contract for both the GetUpdateStatus return value and the "update:progress" event payload
// (docs/UPDATE_FLOW.md § Contract; same shape style as docs/00 § 5.3: lowercase camelCase keys,
// optional fields omitted when empty).

// States of the updater state machine (docs/UPDATE_FLOW.md § State machine):
//
//	idle         — nothing running; a feed check may or may not have happened (see checkError)
//	downloading  — the release archive is streaming into the staging folder (percent/bytes live)
//	verifying    — the archive SHA-256 (and payload extraction) are being checked
//	staged       — a verified archive sits in the staging folder, ready for Apply
//	swapping     — the running exe has been renamed and the payload is being copied into place;
//	               success ends the process (relaunch + exit), so clients see this state briefly
//	error        — the last operation failed (error filled); staged artifacts, when they survive,
//	               stay in the staging folder for a retry
const (
	StateIdle        = "idle"
	StateDownloading = "downloading"
	StateVerifying   = "verifying"
	StateStaged      = "staged"
	StateSwapping    = "swapping"
	StateError       = "error"
)

// EventProgressName is the Wails event emitted on every state transition and, while a download
// runs, on throttled progress ticks (≤ 10 Hz; transitions always emit immediately). The payload
// is a single Status JSON object.
const EventProgressName = "update:progress"

// Status is the updater's full view at one instant. Percent is nil when no meaningful percentage
// exists (no Content-Length, idle), so the field disappears from the JSON instead of lying with a
// fake 0. Asset fields (assetName/assetSize/hasChecksum/checksumSource) describe the release
// archive discovered by the LAST successful feed check, so the UI can show size + verification
// state BEFORE any byte is downloaded.
type Status struct {
	State      string `json:"state"`
	Percent    *int   `json:"percent,omitempty"`
	BytesDone  int64  `json:"bytesDone"`
	BytesTotal int64  `json:"bytesTotal"`

	// StagedPath is the verified archive inside the staging folder (set from "verifying" onward,
	// cleared when the swap consumes it).
	StagedPath string `json:"stagedPath,omitempty"`
	// NewVersion is the pending release version (e.g. "2.2.2") when a newer release is known.
	NewVersion string `json:"newVersion,omitempty"`
	// AssetName / AssetSize describe the release archive of the known newer release.
	AssetName string `json:"assetName,omitempty"`
	AssetSize int64  `json:"assetSize,omitempty"`
	// HasChecksum tells the UI whether archive SHA-256 verification will run; ChecksumSource is
	// "checksums.txt", "asset digest" or "" when the release carries no checksum at all.
	HasChecksum    bool   `json:"hasChecksum"`
	ChecksumSource string `json:"checksumSource,omitempty"`

	// Deferred marks a staged update whose swap failed only because the running exe was locked;
	// it is applied automatically on the next startup (docs/UPDATE_FLOW.md § Swap mechanics).
	Deferred bool `json:"deferred,omitempty"`
	// CheckError is a human-readable note from the LAST feed check ("cannot check" state: offline,
	// 404 no release, malformed manifest). Empty means the last check succeeded (or none ran).
	CheckError string `json:"checkError,omitempty"`
	// NoRelease is the friendly subset of the "cannot check" state: GitHub answered the feed but
	// the repository has no published release yet (HTTP 404).
	NoRelease bool `json:"noRelease,omitempty"`
	// LastCheck is the RFC3339 timestamp of the last feed check attempt, success or failure.
	LastCheck string `json:"lastCheck,omitempty"`
	// Error is the failure of the last download/apply operation (state == error).
	Error string `json:"error,omitempty"`
}

// pct is a tiny helper keeping the Status literals readable (mwmanager convention).
func pct(n int) *int { v := n; return &v }
