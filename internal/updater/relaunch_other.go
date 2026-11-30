//go:build !windows

package updater

// relaunch_other.go — self-update restart is Windows-only (the shipped artifact is a Windows
// binary; the non-Windows build keeps every other workflow testable). Apply() checks the relaunch
// seam result before the copy phase can be observed as "success" without a way back, and the
// production default here simply reports the platform boundary.

import "errors"

func (m *Manager) defaultRelaunch() error {
	return errors.New("automatic self-update restart is only supported on Windows builds")
}
