//go:build !windows

package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

func contextBackground() context.Context { return context.Background() }

// The launcher is a Windows shell helper; off-windows it still builds (CI hygiene) but only a
// sibling gconverter / FC_MAIN_EXE can be resolved.
func resolveMainExe() (string, error) {
	if env := os.Getenv("FC_MAIN_EXE"); env != "" && fileExistsAt(env) {
		return env, nil
	}
	if self, err := os.Executable(); err == nil {
		cand := filepath.Join(filepath.Dir(self), "gconverter")
		if fileExistsAt(cand) {
			return cand, nil
		}
	}
	return "", errors.New("GConverter main executable not found")
}

func spawnDetached(exe string, args []string) int {
	cmd := exec.Command(exe, args...)
	if err := cmd.Start(); err != nil {
		launcherDebugf("spawn failed: %v", err)
		return 1
	}
	go func() { _ = cmd.Wait() }()
	return 0
}

func acquireColdStartMutex() func()        { return func() {} }
func waitForPrimaryPipe(_ time.Duration)   {}
