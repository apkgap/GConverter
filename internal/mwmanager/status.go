package mwmanager

// status.go — the shared status model for every managed tool. The JSON tags below are the wire
// contract for both the GetMiddlewareStatus return value and the "middleware:status" event
// payload (docs/MIDDLEWARE_PLAN.md § Bound surface; mirrors the docs/00 § 5.3 shape style:
// lowercase camelCase keys, optional fields omitted when empty).

// Managed component names (the `name` argument of InstallMiddleware / CancelMiddlewareInstall and
// the `name` field of every event payload). Values are frozen lowercase identifiers.
const (
	ComponentFFmpeg      = "ffmpeg"
	ComponentGhostscript = "ghostscript"
)

// ComponentOrder is the display/return order of Status snapshots.
var ComponentOrder = []string{ComponentFFmpeg, ComponentGhostscript}

// States of the middleware status model (docs/MIDDLEWARE_PLAN.md § Status model):
//
//	found      — converter.Resolve located the tool (path + source filled)
//	missing    — not installed (and no install running)
//	installing — a confirmed on-demand download/extraction is running (percent meaningful)
//	error      — the last install attempt failed (error filled; missing tools fall back to
//	             missing on the next successful status re-check)
const (
	StateFound      = "found"
	StateMissing    = "missing"
	StateInstalling = "installing"
	StateError      = "error"
)

// EventStatusName is the Wails event emitted on every state transition or progress tick
// (docs/00 § 5.3 naming style: lowercase, colon-separated). The payload is a single Status.
const EventStatusName = "middleware:status"

// Status is one component's view. Path/Source/Version are set for found, Error for error (and
// for a cancel notice on missing), Percent for in-flight installs (nil when not meaningful, so
// the field is absent from the JSON rather than a fake 0).
type Status struct {
	Name    string `json:"name"`
	State   string `json:"state"`
	Path    string `json:"path,omitempty"`
	Source  string `json:"source,omitempty"`
	Version string `json:"version,omitempty"`
	Error   string `json:"error,omitempty"`
	Percent *int   `json:"percent,omitempty"`
}

// SourceLabel describes where a found tool was resolved from; it reuses the converter.Source*
// constants verbatim so AppInfoDTO.MiddlewareSource and middleware:status can never disagree.
// (The empty string means "not resolved".)

// pct is a tiny helper keeping the Status literals readable.
func pct(n int) *int { v := n; return &v }
