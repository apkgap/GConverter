//go:build windows

package updater

// relaunch_windows.go — the default restart of the updated binary on Windows. The swap writes the
// new payload back to the ORIGINAL exe path, so the relaunch starts that path (Windows permits
// renaming a running image, but the running process's own image path is unreliable after a
// self-rename — the swap's own target list decides, not os.Executable). The spawn is detached
// (DETACHED_PROCESS | CREATE_NEW_PROCESS_GROUP) with no CLI arguments: an auto-update restart
// opens the normal GUI, never a replayed batch. The HKCU context-menu registration keeps working
// untouched because the exe path itself never changes.

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
)

func (m *Manager) defaultRelaunch() error {
	target := m.pendingExe
	if target == "" {
		target = m.exePath()
	}
	if target == "" {
		return errors.New("the executable path is unknown")
	}
	if _, err := os.Stat(target); err != nil {
		alt := filepath.Join(filepath.Dir(target), "gconverter.exe")
		if _, aerr := os.Stat(alt); aerr != nil {
			return errors.New("the updated executable is not where the swap put it")
		}
		target = alt
	}
	cmd := exec.Command(target)
	cmd.Dir = filepath.Dir(target)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: creationDetach | creationNewGroup}
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}

const (
	creationDetach   = 0x00000008 // DETACHED_PROCESS
	creationNewGroup = 0x00000200 // CREATE_NEW_PROCESS_GROUP
)
