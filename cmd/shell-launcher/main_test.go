package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseVerbArgs(t *testing.T) {
	preset, files := parseVerbArgs([]string{
		`gconverter-launcher.exe`,
		"--conversion-preset", "Audio/To Mp3",
		`C:\a (1).wav`,
		"%2", "%3", // unexpanded shell placeholders must never become jobs
		"",
		`D:\ภาพไทย.wav`,
	})
	if preset != "Audio/To Mp3" {
		t.Fatalf("preset = %q", preset)
	}
	if len(files) != 2 || files[0] != `C:\a (1).wav` || files[1] != `D:\ภาพไทย.wav` {
		t.Fatalf("files = %q", files)
	}
}

func TestParseVerbArgsNoPresetKeepsFiles(t *testing.T) {
	preset, files := parseVerbArgs([]string{"x", `a.png`, `b.png`})
	if preset != "" || len(files) != 2 {
		t.Fatalf("preset=%q files=%q", preset, files)
	}
	if p, f := parseVerbArgs([]string{"x"}); p != "" || len(f) != 0 {
		t.Fatalf("bare launch must no-op: %q %q", p, f)
	}
}

func TestShellPlaceholderFilter(t *testing.T) {
	for _, s := range []string{"%1", "%9", "%12"} {
		if !isShellPlaceholder(s) {
			t.Fatalf("%s should be filtered", s)
		}
	}
	for _, s := range []string{"%file", "%", `C:\a`, "%1.txt"} {
		if isShellPlaceholder(s) {
			t.Fatalf("%s must survive as a path", s)
		}
	}
}

func TestWriteInputListLegacyNaming(t *testing.T) {
	savedTemp := os.Getenv("TMP")
	defer os.Setenv("TMP", savedTemp)
	dir := t.TempDir()
	if err := os.Setenv("TMP", dir); err != nil {
		t.Fatal(err)
	}

	// Base name free → gconverter-input-list.txt (rebrand prefix; legacy naming ALGORITHM kept).
	p1, err := writeInputList([]string{`A:\one.png`, `B:\สอง.png`})
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(p1) != "gconverter-input-list.txt" {
		t.Fatalf("first name = %s", p1)
	}
	data, err := os.ReadFile(p1)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(string(data), ".png\r\n") || !strings.Contains(string(data), "สอง") ||
		strings.Contains(string(data), "\xEF\xBB\xBF") {
		t.Fatalf("content must be UTF-8 (no BOM) CRLF per line: %q", string(data))
	}

	// Base taken → -1, then -2 (legacy FileConverterExtension.cs:340-346 index rule).
	p2, err := writeInputList([]string{"x"})
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(p2) != "gconverter-input-list-1.txt" {
		t.Fatalf("second name = %s", p2)
	}
	p3, err := writeInputList([]string{"y"})
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(p3) != "gconverter-input-list-2.txt" {
		t.Fatalf("third name = %s", p3)
	}
}

func TestEstimatedCmdLenCrossesThreshold(t *testing.T) {
	long := make([]string, 0, 300)
	for i := 0; i < 300; i++ {
		long = append(long, strings.Repeat("x", 25)+`.png`)
	}
	if estimatedCmdLen(`C:\app\gconverter.exe`, []string{"--conversion-preset", "To Png"}, long) <= maxCmdChars {
		t.Fatal("300 long paths must exceed the temp-list threshold")
	}
	if estimatedCmdLen(`C:\app\gconverter.exe`, []string{"--conversion-preset", "To Png"}, []string{"a.png"}) > maxCmdChars {
		t.Fatal("single short path must stay under the threshold")
	}
}

// ---------------------------------------------------------------------------
// pickMainExe — rebrand resolution order + self-spawn guards (registry separation)
// ---------------------------------------------------------------------------

func stubExists(files ...string) func(string) bool {
	set := map[string]bool{}
	for _, f := range files {
		set[f] = true
	}
	return func(p string) bool { return set[p] }
}

func TestPickMainExeOrder(t *testing.T) {
	self := `C:\app\gconverter-launcher.exe`
	sibling := `C:\app\gconverter.exe`

	// 1. The bundled pair stays together even if a different registered app still exists.
	registered := `C:\old install\gconverter.exe`
	if got := pickMainExe(registered, `X:\env.exe`, sibling, `C:\legacy\FileConverter.exe`, self, stubExists(registered, sibling)); got != sibling {
		t.Fatalf("bundle must take precedence over a stale registry path: %q", got)
	}
	// 2. A standalone launcher can still use the registered application.
	if got := pickMainExe(registered, `X:\env.exe`, sibling, ``, self, stubExists(registered, `X:\env.exe`)); got != registered {
		t.Fatalf("registered application must be used when the sibling is missing: %q", got)
	}
	// 3. No sibling or registered path → development fallback.
	if got := pickMainExe(``, `X:\env.exe`, sibling, ``, self, stubExists(`X:\env.exe`)); got != `X:\env.exe` {
		t.Fatalf("env fallback must be used: %q", got)
	}
	// 4. Nothing else → legacy Path READ-ONLY fallback (legacy exe passes the guards).
	if got := pickMainExe(``, ``, ``, `C:\Program Files\File Converter\FileConverter.exe`, self,
		stubExists(`C:\Program Files\File Converter\FileConverter.exe`)); got != `C:\Program Files\File Converter\FileConverter.exe` {
		t.Fatalf("legacy fallback must work: %q", got)
	}
	// 5. Nothing usable → empty string.
	if got := pickMainExe(``, ``, ``, ``, self, stubExists()); got != "" {
		t.Fatalf("expected empty, got %q", got)
	}
}

func TestPickMainExeSkipsLauncherSelfReferences(t *testing.T) {
	self := `C:\app\gconverter-launcher.exe`
	sibling := `C:\app\gconverter.exe`
	exists := stubExists(self, sibling)

	// New-key Path pointing back at the launcher (the shape the live registry currently holds
	// after --register-shell-extension <launcher>) must be SKIPPED — spawning it would loop.
	if got := pickMainExe(self, ``, sibling, ``, self, exists); got != sibling {
		t.Fatalf("launcher self-reference must fall through to sibling: %q", got)
	}
	// Any "-launcher.exe" value is equally poisoned, also for the legacy fallback.
	if got := pickMainExe(`C:\app\gconverter-launcher.exe`, ``, ``, `C:\old\build\bin\shell-launcher.exe`, self, exists); got != "" {
		t.Fatalf("launcher-typed values must never be spawned: %q", got)
	}
	// Case-insensitive match of self via the -launcher rule even when paths differ in case.
	if got := pickMainExe(`C:\APP\GCONVERTER-LAUNCHER.EXE`, ``, ``, ``, self, stubExists(self, `C:\APP\GCONVERTER-LAUNCHER.EXE`)); got != "" {
		t.Fatalf("case-insensitive launcher guard failed: %q", got)
	}
	// Missing file under the new key → fallback chain continues (exists gate).
	if got := pickMainExe(`C:\gone\gconverter.exe`, ``, ``, `C:\legacy\FileConverter.exe`, self,
		stubExists(`C:\legacy\FileConverter.exe`)); got != `C:\legacy\FileConverter.exe` {
		t.Fatalf("dead new-key path must not be returned: %q", got)
	}
}
