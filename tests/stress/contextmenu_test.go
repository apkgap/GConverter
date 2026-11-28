//go:build windows

package stress

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows/registry"
)

// Scenario G6 — Windows context-menu registration lifecycle (HKCU only, self-guarded, full
// cleanup, unrelated classes untouched). The registry is inspected through the real API
// (golang.org/x/sys/windows/registry), NOT reg.exe — reg.exe emits redirected output in the
// console codepage (cp874 here), which would mangle the Thai Unicode workspace path and cause
// false negatives. HKLM is never touched (the elevation-gated code path is covered by
// internal/shell unit tests against a temp HKCU root).

func TestContextMenuHKCU6(t *testing.T) {
	mustStressEnv(t)
	exe := repoExe(t, "gconverter.exe")
	launcher := repoExe(t, "gconverter-launcher.exe")

	roots := map[string]string{
		"*":         `Software\Classes\*\shell\GConverter`,
		"Directory": `Software\Classes\Directory\shell\GConverter`,
		"Drive":     `Software\Classes\Drive\shell\GConverter`,
	}
	appKey := `Software\GConverter`

	// Baseline must be clean so "all created keys removed" is decidable.
	for label, sub := range roots {
		if keyExistsHKCU(t, sub) {
			t.Fatalf("pre-existing HKCU\\%s (%s) — baseline not clean", sub, label)
		}
	}

	// UNRELATED-class invariant: snapshot the user's REAL HKCU\.png subtree (subkeys + string and
	// binary values) before register and re-compare after unregister — byte-identical required.
	// If .png is absent here, fall back to snapshotting a planted decoy we own and clean up.
	useRealPng := keyExistsHKCU(t, `Software\Classes\.png`)
	if !useRealPng {
		dk, _, derr := registry.CreateKey(registry.CURRENT_USER, `Software\Classes\.png`, registry.SET_VALUE)
		if derr != nil {
			t.Fatalf("plant decoy .png: %v", derr)
		}
		_ = dk.SetStringValue("", "PNGFILE.ThaiTest.ไฟล์ทดสอบ")
		dk.Close()
		sk, _, serr := registry.CreateKey(registry.CURRENT_USER, `Software\Classes\.png\shell\UnrelatedTest`, registry.SET_VALUE)
		if serr == nil {
			_ = sk.SetStringValue("Command", "keep me")
			sk.Close()
		}
		t.Cleanup(func() {
			_ = registry.DeleteKey(registry.CURRENT_USER, `Software\Classes\.png\shell\UnrelatedTest`)
			_ = registry.DeleteKey(registry.CURRENT_USER, `Software\Classes\.png\shell`)
			_ = registry.DeleteKey(registry.CURRENT_USER, `Software\Classes\.png`)
		})
	}

	// Snapshot the class recursively (unrelated class must survive byte-identical).
	pngBefore := dumpKey(t, `Software\Classes\.png`)
	if !useRealPng && pngBefore == "" {
		t.Fatal("decoy snapshot empty — dumpKey broken")
	}

	// ---- register ----
	rc, out := runCmd(t, exe, "--register-shell-extension", exe)
	t.Logf("register rc=%d out=%s", rc, firstLineOf(out))
	if rc != 0 {
		t.Fatalf("register exit code = %d, want 0 (out: %s)", rc, out)
	}
	for label, sub := range roots {
		if !keyExistsHKCU(t, sub) {
			t.Errorf("missing verb root after register: HKCU\\%s (%s)", sub, label)
		}
	}
	if got := readValue(t, appKey, "Path"); !strings.EqualFold(got, exe) {
		t.Errorf("HKCU\\%s Path = %q, want %q", appKey, got, exe)
	}

	// Preset cascade — valid Windows SubCommands="" + \shell\ hierarchy.
	if got := readValue(t, `Software\Classes\*\shell\GConverter`, "MUIVerb"); got != "GConverter" {
		t.Errorf("root MUIVerb = %q, want GConverter", got)
	}
	if got := readValue(t, `Software\Classes\*\shell\GConverter`, "SubCommands"); got != "" {
		t.Errorf("root SubCommands = %q, want empty string", got)
	}
	treeDump := dumpKey(t, `Software\Classes\*\shell\GConverter`)
	if !strings.Contains(treeDump, `--conversion-preset "To Webp" "%1"`) {
		t.Errorf("To Webp command missing from cascading tree")
	}
	if !strings.Contains(treeDump, launcher) && !strings.Contains(treeDump, exe) {
		t.Errorf("cascade commands point nowhere valid")
	}
	cfg := readValue(t, `Software\Classes\*\shell\GConverter\shell\99_ConfigurePresets\command`, "")
	if !strings.Contains(cfg, "--settings") {
		t.Errorf("ConfigurePresets command = %q (want ...--settings)", cfg)
	}
	if !strings.Contains(treeDump, `--conversion-preset "To Mp3" "%1"`) || !strings.Contains(treeDump, `--conversion-preset "To Pdf" "%1"`) {
		t.Errorf("Audio/Document presets missing from balanced 16-item cascade")
	}

	// ---- right-click simulation ----
	// No primary running: the launcher misses the pipe and spawns the GUI exe via the registry
	// Path — the full verb command line, end to end, on a Thai/space/paren filename.
	dir := filepath.Join(os.TempDir(), fmt.Sprintf("fc-g6-file-%d", time.Now().UnixNano()))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(dir, "ทดสอบ คลิกขวา (test).png")
	if err := pngEncodeSpeed(src, synthetic(120, 90, 77)); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(src, historical, historical); err != nil {
		t.Fatal(err)
	}
	if rc, errout := runCmd(t, launcher, "--conversion-preset", "To Webp", src); rc != 0 {
		t.Fatalf("launcher rc=%d out=%s", rc, errout)
	}
	outWebp := strings.TrimSuffix(src, ".png") + ".webp"
	deadline := time.Now().Add(90 * time.Second)
	for time.Now().Before(deadline) && !exists(outWebp) {
		time.Sleep(500 * time.Millisecond)
	}
	if !exists(outWebp) {
		t.Fatal("verb-launched conversion did not produce output (enqueue failed end-to-end)")
	}
	t.Logf("right-click simulation produced %s", filepath.Base(outWebp))
	_ = exec.Command("taskkill", "/F", "/IM", "gconverter.exe").Run()
	waitGone(t, "gconverter.exe", 20*time.Second)

	// ---- unregister ----
	rc, out = runCmd(t, exe, "--unregister-shell-extension", exe)
	t.Logf("unregister rc=%d out=%s", rc, firstLineOf(out))
	if rc != 0 {
		t.Fatalf("unregister exit code = %d, want 0 (out: %s)", rc, out)
	}
	for label, sub := range roots {
		if keyExistsHKCU(t, sub) {
			t.Errorf("%s survived unregister: HKCU\\%s", label, sub)
		}
		// The class root itself must remain (we delete only OUR subtree).
		if !keyExistsHKCU(t, strings.TrimSuffix(sub, `\shell\GConverter`)) {
			t.Errorf("class root vanished — collateral damage: %s", sub)
		}
	}
	if keyExistsHKCU(t, appKey) {
		if p := readValue(t, appKey, "Path"); strings.EqualFold(p, exe) {
			t.Errorf("HKCU\\%s Path still points at %s", appKey, exe)
		}
	}

	// ---- unrelated class byte-identical ----
	pngAfter := dumpKey(t, `Software\Classes\.png`)
	if pngBefore != pngAfter {
		t.Errorf("HKCU\\.png changed during register/unregister:\n before: %s\n after: %s", pngBefore, pngAfter)
	}
	t.Logf("G6 PASS: register/unregister cycle clean; .png class unchanged (%d bytes snapshot)", len(pngAfter))
}

// ---- registry helpers (direct API — Unicode-safe, no console codepage dependency) ----

func openHKCU(t *testing.T, sub string) (registry.Key, bool) {
	t.Helper()
	k, err := registry.OpenKey(registry.CURRENT_USER, sub, registry.READ|registry.ENUMERATE_SUB_KEYS)
	if err != nil {
		return 0, false
	}
	return k, true
}

func keyExistsHKCU(t *testing.T, sub string) bool {
	k, ok := openHKCU(t, sub)
	if ok {
		k.Close()
	}
	return ok
}

func readValue(t *testing.T, sub, name string) string {
	t.Helper()
	k, ok := openHKCU(t, sub)
	if !ok {
		return ""
	}
	defer k.Close()
	s, _, err := k.GetStringValue(name)
	if err != nil {
		return ""
	}
	return s
}

// dumpKey renders a recursive key/value snapshot in a stable order for byte-comparison.
// Captures string values AND binary/none-typed values (e.g. OpenWithProgids REG_NONE entries),
// plus the full subkey skeleton even where no readable values exist.
func dumpKey(t *testing.T, sub string) string {
	t.Helper()
	var b strings.Builder
	var walk func(string)
	walk = func(path string) {
		k, ok := openHKCU(t, path)
		if !ok {
			return
		}
		defer k.Close()
		fmt.Fprintf(&b, "KEY|%s\n", path)
		names, err := k.ReadValueNames(-1)
		if err == nil {
			sort.Strings(names)
			for _, n := range names {
				if s, _, e := k.GetStringValue(n); e == nil {
					fmt.Fprintf(&b, "VAL|%s|%s=STR:%s\n", path, n, s)
					continue
				}
				if bin, _, e := k.GetBinaryValue(n); e == nil {
					fmt.Fprintf(&b, "VAL|%s|%s=BIN:%x\n", path, n, bin)
				}
			}
		}
		subs, serr := k.ReadSubKeyNames(-1)
		if serr == nil {
			sort.Strings(subs)
			for _, s := range subs {
				walk(path + `\` + s)
			}
		}
	}
	walk(sub)
	return b.String()
}
