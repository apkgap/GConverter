package converter

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
)

// MiddlewareEnvVar is the explicit override for CI / unusual installs (docs/00 §7.6 step 3).
const MiddlewareEnvVar = "FILE_CONVERTER_GO_MIDDLEWARE"

// ManagedDirName is the folder the on-demand middleware manager writes into when it cannot write
// next to the running exe (docs/MIDDLEWARE_PLAN.md). It lives under %LOCALAPPDATA% so the install
// never requires admin rights. resolution step 3.5 (below) probes it after the CI env override and
// before the gs-only PATH fallback, so a user-installed Ghostscript/ffmpeg is found without any
// parallel source of truth.
const ManagedDirName = "middleware"

// ManagedAppDirName is the LOCALAPPDATA application folder for GConverter (rebrand mapping).
const ManagedAppDirName = "GConverter"

// maxMiddlewareWalkUp bounds the step-2 parent walk so a stray FileConverter/Middleware far up
// the tree (or a filesystem root loop) can never hijack resolution. 6 levels covers project root,
// build/bin and dist/<name>/ layouts with room to spare.
const maxMiddlewareWalkUp = 6

// Middleware source identifiers reported verbatim in AppInfoDTO.MiddlewareSource and in the
// startup diagnostics line (docs/00 §7.6). SourceManaged is a documented extension of the frozen
// § 7.6 order (see docs/MIDDLEWARE_PLAN.md); it slots between "env" and "path".
const (
	SourceExeDir           = "exe-dir"
	SourceLegacyMiddleware = "legacy-middleware"
	SourceEnv              = "env"
	SourceManaged          = "managed-dir"
	SourcePath             = "path"
	SourceSystem           = "system-install"
)

// Resolve finds a bundled tool. The order is normative and identical for ffmpeg.exe, gswin64c.exe
// and gsdll64.dll (docs/00 §7.6, locked, plus the documented managed-dir extension of
// docs/MIDDLEWARE_PLAN.md):
//
//  1. <dir of the running executable>/                       — installed layout; legacy parity
//     (ConversionJob_FFMPEG.cs:50-57 only looks here).
//  2. <dir of the running executable>/../FileConverter/Middleware/ — dev checkout next to
//     file-converter-go; the probe additionally walks up a bounded number of parent folders so
//     build/bin and dist layouts still find the legacy middleware tree (see maxMiddlewareWalkUp).
//  3. $FILE_CONVERTER_GO_MIDDLEWARE, if set                  — explicit override for CI.
//  4. $GCONVERTER_MIDDLEWARE (if set) then %LOCALAPPDATA%\GConverter\middleware\ — the on-demand
//     install landing spots (docs/MIDDLEWARE_PLAN.md); reported as "managed-dir".
//  5. PATH — only for gswin64c.exe; never for ffmpeg.exe, so a stray system ffmpeg cannot change
//     the output.
//
// The returned source is one of the Source* constants above. A tool name may carry a relative
// layout of its own (legacy keeps ffmpeg.exe in a "ffmpeg" sub-folder of Middleware): both the
// bare name and the known sub-folder layouts are probed at every step.
func Resolve(tool string) (path string, source string, err error) {
	return resolveFromDirs(executableDir(), os.Getenv(MiddlewareEnvVar), managedDirs(), tool)
}

// ManagedMiddlewareEnvVar points at an explicit managed-middleware directory (test/CI seam for
// the on-demand install landing spots; same semantics as MiddlewareEnvVar but for step 4).
const ManagedMiddlewareEnvVar = "GCONVERTER_MIDDLEWARE"

// ManagedUserDir returns the per-user middleware folder (%LOCALAPPDATA%\GConverter\middleware)
// where the on-demand installer lands binaries when the exe folder is not writable. Empty string
// when %LOCALAPPDATA% is unavailable (non-Windows dev builds, hardened environments); callers
// skip that landing spot then.
func ManagedUserDir() string {
	localAppData := os.Getenv("LOCALAPPDATA")
	if localAppData == "" {
		return ""
	}
	return filepath.Join(localAppData, ManagedAppDirName, ManagedDirName)
}

// managedDirs lists the step-4 candidates in probe order (env override first, then the
// %LOCALAPPDATA% landing spot).
func managedDirs() []string {
	var dirs []string
	if d := os.Getenv(ManagedMiddlewareEnvVar); d != "" {
		dirs = append(dirs, d)
	}
	if d := ManagedUserDir(); d != "" {
		dirs = append(dirs, d)
	}
	return dirs
}

// resolveFromDirs is Resolve with the ambient inputs (running exe dir, environment override,
// managed dirs) injected, so the § 7.6 walk is unit-testable against synthetic directory trees.
func resolveFromDirs(exeDir, envDir string, userDirs []string, tool string) (path string, source string, err error) {
	candidates := relativeLayouts(tool)

	// Step 1 — installed layout, next to the running executable.
	for _, rel := range candidates {
		p := filepath.Join(exeDir, rel)
		if fileExists(p) {
			return p, SourceExeDir, nil
		}
	}

	// Step 2 — dev checkout: the legacy repo sits next to file-converter-go. The blueprint's
	// literal path (<exe-dir>/../FileConverter/Middleware) assumes an exe at the project root;
	// the canonical Phase-3 build output lives one or two folders deeper (build/bin, dist tree),
	// so the probe walks up the parent chain (bounded) and accepts the first
	// FileConverter/Middleware hit. The § 7.6 ORDER is untouched: this is still step 2, and the
	// source reported is still "legacy-middleware".
	if exeDir != "" {
		dir := filepath.Dir(exeDir) // the blueprint literal: exeDir/../FileConverter/Middleware
		for depth := 0; dir != "" && depth < maxMiddlewareWalkUp; depth++ {
			for _, rel := range candidates {
				p := filepath.Join(dir, "FileConverter", "Middleware", rel)
				if fileExists(p) {
					return p, SourceLegacyMiddleware, nil
				}
			}
			parent := filepath.Dir(dir)
			if parent == dir {
				break // filesystem root
			}
			dir = parent
		}
	}

	// Step 3 — explicit environment override.
	if envDir != "" {
		for _, rel := range candidates {
			p := filepath.Join(envDir, rel)
			if fileExists(p) {
				return p, SourceEnv, nil
			}
		}
	}

	// Step 4 — managed on-demand landing spots (docs/MIDDLEWARE_PLAN.md): the
	// $GCONVERTER_MIDDLEWARE override first, then %LOCALAPPDATA%\GConverter\middleware. These are
	// directories THIS application writes (never a system search path), so probing them for
	// ffmpeg.exe keeps the § 7.6 "a stray system ffmpeg cannot change the output" guarantee.
	for _, dir := range userDirs {
		for _, rel := range candidates {
			p := filepath.Join(dir, rel)
			if fileExists(p) {
				return p, SourceManaged, nil
			}
		}
	}

	// Step 5 — PATH lookup, gswin64c.exe only (never ffmpeg.exe, never the gs DLL).
	if tool == GhostscriptExe {
		if p, e := lookPathInSystem(tool); e == nil {
			return p, SourcePath, nil
		}
		if runtime.GOOS == "windows" {
			for _, name := range []string{"ProgramW6432", "ProgramFiles"} {
				if root := os.Getenv(name); root != "" {
					if path := installedGhostscript(root); path != "" {
						return path, SourceSystem, nil
					}
				}
			}
		}
	}

	return "", "", fmt.Errorf("can't find %s", tool)
}

// installedGhostscript finds the newest Ghostscript in the official installer's default layout.
func installedGhostscript(programFiles string) string {
	root := filepath.Join(programFiles, "gs")
	entries, err := os.ReadDir(root)
	if err != nil {
		return ""
	}
	var bestVersion, bestRelease, bestPatch int
	var bestPath string
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		var version, release, patch int
		if n, _ := fmt.Sscanf(entry.Name(), "gs%d.%d.%d", &version, &release, &patch); n < 2 {
			continue
		}
		newer := bestPath == "" || version > bestVersion ||
			(version == bestVersion && (release > bestRelease || (release == bestRelease && patch > bestPatch)))
		path := filepath.Join(root, entry.Name(), "bin", GhostscriptExe)
		if newer && fileExists(path) {
			bestVersion, bestRelease, bestPatch, bestPath = version, release, patch, path
		}
	}
	return bestPath
}

// relativeLayouts returns the accepted locations of a tool inside one middleware root: the bare
// name plus the legacy sub-folder shapes seen in FileConverter/Middleware (ffmpeg/ffmpeg.exe,
// gs/gswin64c.exe, gs/gsdll64.dll). Installed layouts copy the files flat next to the exe
// (FileConverter.csproj PostBuildEvent, docs/01 §0.2), which is exactly the bare-name case.
func relativeLayouts(tool string) []string {
	switch tool {
	case FFmpegExe:
		return []string{FFmpegExe, filepath.Join("ffmpeg", FFmpegExe)}
	case GhostscriptExe:
		return []string{GhostscriptExe, filepath.Join("gs", GhostscriptExe)}
	case GhostscriptDLL:
		return []string{GhostscriptDLL, filepath.Join("gs", GhostscriptDLL)}
	default:
		return []string{tool}
	}
}

// Tool file names used across the package.
const (
	FFmpegExe      = "ffmpeg.exe"
	GhostscriptExe = "gswin64c.exe"
	GhostscriptDLL = "gsdll64.dll"
)

func fileExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

// lookPathInSystem is exec.LookPath isolated for a single-line unit seam.
func lookPathInSystem(tool string) (string, error) {
	return exec.LookPath(tool)
}

// executableDir wraps os.Executable with the fallback the legacy code never needed: some test
// harnesses report an empty path; every caller degrades gracefully when it is "".
func executableDir() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	return filepath.Dir(exe)
}
