//go:build !windows

package clipboard

// New returns the no-op clipboard on platforms without CF_HDROP semantics (docs/00 §4
// ClipboardAPI: "No-op on non-Windows"). The engine still calls it under
// CopyFilesInClipboardAfterConversion; the call succeeds without effect.
func New() *Clip { return &Clip{} }

// Clip is the portable no-op implementation of domain.ClipboardAPI.
type Clip struct{}

// WriteFileDropList does nothing off Windows and reports success.
func (c *Clip) WriteFileDropList(paths []string) error { return nil }
