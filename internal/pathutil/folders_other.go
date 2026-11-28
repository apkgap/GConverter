//go:build !windows

package pathutil

// On non-Windows builds there is no shell-folder database and no GetDriveType; the template
// engine falls back to $HOME subfolders (folders.go) and OnCD is always false. The production
// target is Windows — this file only keeps the package cross-compilable for vet/test.

func knownFolderFromOS(f Folder) (string, bool) { return "", false }

func isCDDrive(letter byte) bool { return false }
