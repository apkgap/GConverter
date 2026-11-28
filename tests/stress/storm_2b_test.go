//go:build windows

package stress

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// Scenario 2B — Explorer multi-process burst coalescing: 25 shell-launcher invocations fired
// back-to-back (22 files each = 550 paths), simulating a 500-file right-click that Windows
// Explorer splits across multiple verb processes. Hard assertions (prompts/04 § Gate 2 item 2):
//
//   - exactly ONE persistent gconverter.exe instance (SingleInstanceLock folds the storm),
//   - all 550 jobs land in that one queue (550 outputs, no dropped files),
//   - zero duplicate-output collisions (" (2)" suffixes) — the coalescer merged the bursts.

func TestIPCStorm2B(t *testing.T) {
	mustStressEnv(t)
	launcher := repoExe(t, "gconverter-launcher.exe")

	dir := filepath.Join(os.TempDir(), fmt.Sprintf("fc-storm-2B-%d", time.Now().UnixNano()))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	const total, perBurst = 550, 22
	var paths []string
	for i := 0; i < total; i++ {
		name := fmt.Sprintf("รูปที่_%04d (ต้นฉบับ).png", i+1)
		paths = append(paths, filepath.Join(dir, name))
	}
	if err := generatePNGSetRaw(dir, total, 400, 300); err != nil {
		t.Fatalf("2B dataset: %v", err)
	}

	t.Cleanup(func() {
		_ = exec.Command("taskkill", "/F", "/IM", "gconverter.exe").Run()
	})

	// Fire 25 launches as fast as the OS lets us.
	start := time.Now()
	for b := 0; b < total/perBurst; b++ {
		args := append([]string{"--conversion-preset", "To Jpg"}, paths[b*perBurst:(b+1)*perBurst]...)
		cmd := exec.Command(launcher, args...)
		cmd.Env = childEnv(t)
		cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
		if err := cmd.Start(); err != nil {
			t.Fatalf("burst %d: %v", b, err)
		}
	}
	burst := time.Since(start)
	t.Logf("25 launcher processes spawned in %v (~%d ms apart)", burst, burst.Milliseconds()/25)

	// Watch the instance count: transient second instances are EXPECTED (they forward argv via
	// SingleInstanceLock and exit); the contract is that ONE of them survives as the primary.
	peak := 0
	watch := func() {
		for i := 0; i < 120; i++ {
			if n := countProcess(t, "gconverter.exe"); n > peak {
				peak = n
			}
			time.Sleep(250 * time.Millisecond)
		}
	}
	go watch()

	deadline := time.Now().Add(15 * time.Minute)
	for {
		done := 0
		for _, p := range paths {
			if exists(strings.TrimSuffix(p, ".png") + ".jpg") {
				done++
			}
		}
		if done == total {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("2B timeout: %d/%d outputs", done, total)
		}
		time.Sleep(2 * time.Second)
	}

	// Give transient forwarders time to exit, then demand a single instance.
	time.Sleep(12 * time.Second)
	if n := countProcess(t, "gconverter.exe"); n != 1 {
		t.Fatalf("expected exactly 1 persistent gconverter.exe, got %d (peak during storm %d)", n, peak)
	}
	t.Logf("single primary confirmed (peak concurrent instances during storm: %d — second instances exited after forwarding)", peak)

	entries, _ := os.ReadDir(dir)
	jpgs, dupes, temps := 0, 0, 0
	for _, e := range entries {
		n := e.Name()
		if strings.EqualFold(filepath.Ext(n), ".jpg") {
			jpgs++
			if strings.Contains(n, "(2)") {
				dupes++
			}
		}
		if strings.Contains(n, "_TEMP") {
			temps++
		}
	}
	if jpgs != total {
		t.Fatalf("output count %d != %d (dropped or duplicated files)", jpgs, total)
	}
	if dupes != 0 || temps != 0 {
		t.Fatalf("coalescing defects: %d (2)-collisions, %d _TEMP remnants", dupes, temps)
	}

	_ = exec.Command("taskkill", "/IM", "gconverter.exe").Run()
	waitGone(t, "gconverter.exe", 15*time.Second)
	t.Logf("RESULT 2B launches=25 files=550 burst=%s outputs=%d collisions=0 singleInstance=true",
		burst.Round(time.Millisecond), jpgs)
}

// generatePNGSetRaw is the dataset helper without the Thai-dataset naming wrapper.
func generatePNGSetRaw(dir string, n, w, h int) error {
	var srcs []FileSpec
	for i := 0; i < n; i++ {
		name := fmt.Sprintf("รูปที่_%04d (ต้นฉบับ).png", i+1)
		p := filepath.Join(dir, name)
		if err := pngEncodeSpeed(p, synthetic(w, h, i+5000)); err != nil {
			return err
		}
		if err := os.Chtimes(p, historical, historical); err != nil {
			return err
		}
		srcs = append(srcs, FileSpec{Path: p, Width: w, Height: h, Ext: "png"})
	}
	_ = srcs
	return nil
}
