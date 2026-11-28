// gconverter-launcher is the tiny context-menu helper registered in the shell verbs (docs/00 § 8:
// "-H windowsgui", no Wails import, no CGO, startup budget < 5 ms — no settings parse, logging
// only as a best-effort file append behind FC_LAUNCHER_DEBUG).
//
// Flow (docs/00 § 6, docs/03 § 1.8/§ 6.1):
//
//	Explorer verb: "<launcher>" --conversion-preset "<Folder/Name>" "%1"  [+ appended selections]
//	  ├─ collect argv (literal unexpanded "%N" placeholders are dropped defensively)
//	  ├─ TRY named-pipe forward to the live primary (\\.\pipe\GConverterIPC, ERROR_PIPE_BUSY
//	  │   handled by WaitNamedPipe retry inside ipc) → exit immediately on success
//	  ├─ otherwise resolve the main executable (HKCU\Software\GConverter "Path", the value
//	  │   internal/shell writes; fallbacks: FC_MAIN_EXE, sibling gconverter.exe next to the
//	  │   launcher, then READ-ONLY the legacy HKCU\Software\FileConverter "Path"; values that
//	  │   point back at a launcher binary are skipped so a verb can never self-spawn forever)
//	  ├─ short command line (≤ 7500 chars): spawn main exe with --conversion-preset + file args
//	  └─ long selection: write %TEMP%\gconverter-input-list[-N].txt (UTF-8, CRLF, legacy
//	      naming algorithm FileConverterExtension.cs:340-346 reproduced under the new prefix) and
//	      spawn main exe --conversion-preset "<name>" --input-files "<list>"; the PRIMARY ingests
//	      and deletes the list (ipc package-doc deviation note).
//
// Build (Phase 3): go build -trimpath -ldflags "-s -w -H windowsgui" -o build/bin/gconverter-launcher.exe ./cmd/shell-launcher
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/apkgap/gconverter/internal/domain"
	"github.com/apkgap/gconverter/internal/ipc"
)

// maxCmdChars is the spawn-side guard from the brief (the legacy constant was
// MaximumProcessArgumentsLength = 8000 at FileConverterExtension.cs:24; this port starts writing
// the temp list earlier at 7500 to leave headroom for quoting growth in the Windows argument
// builder — documented deviation, strictly safer).
const maxCmdChars = 7500

func main() {
	os.Exit(run(os.Args))
}

func run(argv []string) int {
	if hasSettingsFlag(argv) {
		opts := domain.CLIOptions{ShowSettings: true}
		if err := forwardViaPipe(opts); err == nil {
			return 0
		}
		exe, err := resolveMainExe()
		if err != nil {
			launcherDebugf("main exe unresolved for --settings: %v", err)
			return 1
		}
		return spawnDetached(exe, []string{"--settings"})
	}

	preset, files := parseVerbArgs(argv)
	if preset == "" && len(files) == 0 {
		return 0 // nothing the shell asked us to do
	}

	launcherDebugf("startup preset=%q files=%d", preset, len(files))

	// Fast path: hand the batch to the running primary. The 150 ms coalescer there merges this
	// burst with sibling launches into ONE enqueue (docs/03 § 6.1).
	if preset != "" && len(files) > 0 {
		opts := domain.CLIOptions{ConversionPresetName: preset, InputFiles: files}
		if err := forwardViaPipe(opts); err == nil {
			launcherDebugf("forwarded to primary")
			return 0
		} else {
			launcherDebugf("pipe forward failed: %v", err)
		}
	}

	// Cold-start serialization: when Windows Explorer launches 100-500 launcher processes in
	// parallel on a cold start, only the FIRST process spawns gconverter.exe and waits briefly
	// for \\.\pipe\GConverterIPC to appear. All sibling launchers then forward over the pipe in
	// <2ms instead of spawning 500 duplicate GUI processes.
	releaseMutex := acquireColdStartMutex()
	defer releaseMutex()

	if preset != "" && len(files) > 0 {
		opts := domain.CLIOptions{ConversionPresetName: preset, InputFiles: files}
		if err := forwardViaPipe(opts); err == nil {
			launcherDebugf("forwarded to primary after mutex")
			return 0
		}
	}

	// Fallback: launch the main executable.
	exe, err := resolveMainExe()
	if err != nil {
		launcherDebugf("main exe unresolved: %v", err)
		return 1
	}

	args := make([]string, 0, len(files)+4)
	if preset != "" {
		args = append(args, "--conversion-preset", preset)
	}
	var rc int
	if total := estimatedCmdLen(exe, args, files); total > maxCmdChars {
		list, werr := writeInputList(files)
		if werr == nil {
			launcherDebugf("temp list %s (%d files, cmd would be %d chars)", list, len(files), total)
			args = append(args, "--input-files", list)
			rc = spawnDetached(exe, args)
		} else {
			launcherDebugf("temp list write failed, falling back to argv: %v", werr)
			args = append(args, files...)
			rc = spawnDetached(exe, args)
		}
	} else {
		args = append(args, files...)
		rc = spawnDetached(exe, args)
	}
	if rc == 0 {
		waitForPrimaryPipe(3 * time.Second)
	}
	return rc
}

func hasSettingsFlag(argv []string) bool {
	for i := 1; i < len(argv); i++ {
		if strings.EqualFold(argv[i], "--settings") {
			return true
		}
	}
	return false
}

// parseVerbArgs mirrors the legacy flag semantics: only "--conversion-preset" is consumed as a
// flag (its value keeps case); everything else non-empty becomes a file path. Unexpanded literal
// shell placeholders (%1, %2, …) that some shells leave in the command line are dropped — they
// can never be real paths (docs/03 § 1.10 TOCTOU/quirk consciousness).
func parseVerbArgs(argv []string) (preset string, files []string) {
	for i := 1; i < len(argv); i++ {
		a := argv[i]
		if a == "" {
			continue
		}
		if strings.HasPrefix(a, "--") {
			if strings.ToLower(a[2:]) == "conversion-preset" && i+1 < len(argv) {
				preset = argv[i+1]
				i++
			}
			continue
		}
		if isShellPlaceholder(a) {
			continue
		}
		files = append(files, a)
	}
	return preset, files
}

func isShellPlaceholder(a string) bool {
	if len(a) < 2 || a[0] != '%' {
		return false
	}
	for _, r := range a[1:] {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// pickMainExe selects the GUI executable a verb spawns, pure so the ordering and the self-spawn
// guards are unit-testable on every platform. Candidate priority:
//
//  1. newPathVal  — HKCU\Software\GConverter "Path" (written by internal/shell Register)
//  2. envExe      — FC_MAIN_EXE override (explicit developer intent; existence only)
//  3. sibling     — gconverter.exe next to the launcher
//  4. legacyPathVal — legacy HKCU\Software\FileConverter "Path", READ-ONLY fallback for machines
//     migrated from the pre-rebrand build or the legacy MSI (settings/paths reuse)
//
// Registry candidates (1 and 4) are skipped when the file does not exist, when they resolve to
// the launcher itself, or when their base name is a "-launcher.exe" — a Path pointing at a
// launcher would make right-click spawn launchers forever instead of the GUI.
func pickMainExe(newPathVal, envExe, sibling, legacyPathVal, self string, exists func(string) bool) string {
	if v := usableGUIExe(newPathVal, self, exists); v != "" {
		return v
	}
	if envExe != "" && exists(envExe) {
		return envExe
	}
	if sibling != "" && exists(sibling) {
		return sibling
	}
	return usableGUIExe(legacyPathVal, self, exists)
}

func usableGUIExe(v, self string, exists func(string) bool) string {
	if v == "" || !exists(v) {
		return ""
	}
	if self != "" && strings.EqualFold(v, self) {
		return ""
	}
	if strings.HasSuffix(strings.ToLower(filepath.Base(v)), "-launcher.exe") {
		return ""
	}
	return v
}

// forwardViaPipe uses the ipc transport (Send performs the ERROR_PIPE_BUSY WaitNamedPipe retry
// internally). No server object is started by the launcher.
func forwardViaPipe(opts domain.CLIOptions) error {
	f := ipc.NewLocalForwarder()
	return f.Send(contextBackground(), opts)
}

// estimatedCmdLen approximates the Windows command line: quoted exe + quoted args + spaces.
func estimatedCmdLen(exe string, head []string, files []string) int {
	n := len(exe) + 2 + 1
	for _, a := range head {
		n += len(a) + 2 + 1
	}
	for _, f := range files {
		n += len(f) + 2 + 1
	}
	return n
}

// writeInputList reproduces the legacy temp-list ALGORITHM (FileConverterExtension.cs:340-346)
// under this app's own prefix: %TEMP%\gconverter-input-list.txt, then -1, -2… to the first FREE
// index, one path per line, UTF-8 without BOM, CRLF line endings (StreamWriter WriteLine parity).
func writeInputList(files []string) (string, error) {
	dir := os.TempDir()
	path := filepath.Join(dir, "gconverter-input-list.txt")
	for index := 1; fileExistsAt(path); index++ {
		path = filepath.Join(dir, fmt.Sprintf("gconverter-input-list-%d.txt", index))
	}
	var b strings.Builder
	for _, f := range files {
		b.WriteString(f)
		b.WriteString("\r\n")
	}
	if err := os.WriteFile(path, []byte(b.String()), 0o600); err != nil {
		return "", err
	}
	return path, nil
}

func fileExistsAt(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

// launcherDebugf is the ONLY logging in the hot path and stays behind an environment flag so the
// <5 ms budget holds (docs/00 § 8).
func launcherDebugf(format string, args ...any) {
	if os.Getenv("FC_LAUNCHER_DEBUG") == "" {
		return
	}
	line := fmt.Sprintf("[gconverter-launcher %s] %s\n",
		time.Now().UTC().Format(time.RFC3339), fmt.Sprintf(format, args...))
	f, err := os.OpenFile(filepath.Join(os.TempDir(), "gconverter-launcher.log"),
		os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	_, _ = f.WriteString(line)
	_ = f.Close()
}
