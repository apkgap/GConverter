package converter

import (
	"os"
	"path/filepath"
	"testing"
)

// Phase-3 regression: the docs/00 § 7.6 step-2 probe must find the dev-checkout middleware tree
// not only for an exe at the project root (the blueprint's literal path) but also for the
// canonical build/bin layout, by walking up the parent chain.

func writeFile(t *testing.T, p string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte{0x4D, 0x5A}, 0o755); err != nil {
		t.Fatal(err)
	}
}

func TestResolveStep2ParentWalk(t *testing.T) {
	root := t.TempDir()
	mw := filepath.Join(root, "FileConverter", "Middleware")
	writeFile(t, filepath.Join(mw, "ffmpeg", FFmpegExe))
	writeFile(t, filepath.Join(mw, "gs", GhostscriptExe))
	writeFile(t, filepath.Join(mw, "gs", GhostscriptDLL))

	// § 7.6 literal: exe directly under the project folder → parent holds FileConverter/Middleware.
	got, source, err := resolveFromDirs(filepath.Join(root, "file-converter-go"), "", nil, FFmpegExe)
	if err != nil {
		t.Fatalf("root layout must resolve: %v", err)
	}
	if source != SourceLegacyMiddleware {
		t.Fatalf("source = %q, want %q", source, SourceLegacyMiddleware)
	}
	if want := filepath.Join(mw, "ffmpeg", FFmpegExe); got != want {
		t.Fatalf("path = %q, want %q", got, want)
	}

	// Phase-3 canonical layout: exe in <project>/build/bin → hit two parents up.
	got, source, err = resolveFromDirs(filepath.Join(root, "file-converter-go", "build", "bin"), "", nil, FFmpegExe)
	if err != nil || source != SourceLegacyMiddleware {
		t.Fatalf("build/bin layout: got=%q source=%q err=%v", got, source, err)
	}
	if want := filepath.Join(mw, "ffmpeg", FFmpegExe); got != want {
		t.Fatalf("path = %q, want %q", got, want)
	}

	// The gs folder layout + DLL resolve through the same walk.
	if _, source, err := resolveFromDirs(filepath.Join(root, "x", "y", "z"), "", nil, GhostscriptExe); err != nil || source != SourceLegacyMiddleware {
		t.Fatalf("gs exe: source=%q err=%v", source, err)
	}
	if _, source, err := resolveFromDirs(filepath.Join(root, "x", "y", "z"), "", nil, GhostscriptDLL); err != nil || source != SourceLegacyMiddleware {
		t.Fatalf("gs dll: source=%q err=%v", source, err)
	}
}

func TestResolveStep1BeatsStep2(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "FileConverter", "Middleware", "ffmpeg", FFmpegExe))
	exeDir := filepath.Join(root, "proj", "build", "bin")
	writeFile(t, filepath.Join(exeDir, FFmpegExe)) // installed layout: flat next to the exe

	got, source, err := resolveFromDirs(exeDir, "", nil, FFmpegExe)
	if err != nil {
		t.Fatal(err)
	}
	if source != SourceExeDir {
		t.Fatalf("installed layout must win, got source=%q", source)
	}
	if want := filepath.Join(exeDir, FFmpegExe); got != want {
		t.Fatalf("path = %q, want %q", got, want)
	}
}

func TestResolveStep3EnvOverride(t *testing.T) {
	root := t.TempDir()
	envDir := filepath.Join(root, "ci-middleware")
	writeFile(t, filepath.Join(envDir, FFmpegExe))

	got, source, err := resolveFromDirs(filepath.Join(root, "nowhere"), envDir, nil, FFmpegExe)
	if err != nil {
		t.Fatal(err)
	}
	if source != SourceEnv {
		t.Fatalf("source = %q, want %q", source, SourceEnv)
	}
	if want := filepath.Join(envDir, FFmpegExe); got != want {
		t.Fatalf("path = %q, want %q", got, want)
	}
}

func TestResolveFFmpegNeverFromPATH(t *testing.T) {
	// The PATH step is gs-only: with no exe-dir/step-2/env/managed hit, ffmpeg must NOT resolve
	// via PATH even
	// if a stray system ffmpeg exists (docs/00 § 7.6 "so a stray system ffmpeg cannot change
	// the output"). We do not touch PATH here; the guarantee is structural in resolveFromDirs
	// (the PATH branch gates on tool == GhostscriptExe only), pinned by asserting the error.
	missing := filepath.Join(t.TempDir(), "deep", "sub")
	if err := os.MkdirAll(missing, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, _, err := resolveFromDirs(missing, "", nil, FFmpegExe); err == nil {
		t.Fatal("ffmpeg must not resolve from PATH")
	}
}

// docs/MIDDLEWARE_PLAN.md extension: step 4 probes the managed on-demand landing spots. The
// exe-dir/legacy/env steps keep absolute precedence; the PATH step stays gs-only, but the managed
// dir is OUR directory, so finding ffmpeg.exe there is intentional (reported as "managed-dir").
func TestResolveStep4ManagedDirs(t *testing.T) {
	root := t.TempDir()
	envDir := filepath.Join(root, "ci")
	managedOverride := filepath.Join(root, "managed-env")
	userDir := filepath.Join(root, "localappdata-managed")
	writeFile(t, filepath.Join(envDir, FFmpegExe))
	writeFile(t, filepath.Join(managedOverride, FFmpegExe))
	writeFile(t, filepath.Join(userDir, GhostscriptExe))
	writeFile(t, filepath.Join(userDir, GhostscriptDLL))

	// env (step 3) beats the managed candidates (step 4).
	got, source, err := resolveFromDirs(filepath.Join(root, "nowhere"), envDir, []string{managedOverride, userDir}, FFmpegExe)
	if err != nil || source != SourceEnv {
		t.Fatalf("env must win: source=%q err=%v", source, err)
	}

	// $GCONVERTER_MIDDLEWARE (first managed candidate) beats %LOCALAPPDATA% (second).
	got, source, err = resolveFromDirs(filepath.Join(root, "nowhere"), "", []string{managedOverride, userDir}, FFmpegExe)
	if err != nil || source != SourceManaged {
		t.Fatalf("managed override: source=%q err=%v", source, err)
	}
	if want := filepath.Join(managedOverride, FFmpegExe); got != want {
		t.Fatalf("path = %q, want %q", got, want)
	}

	// Ghostscript exe + DLL resolve from the user landing spot when nothing earlier matches.
	if _, source, err := resolveFromDirs(filepath.Join(root, "nowhere"), "", []string{userDir}, GhostscriptExe); err != nil || source != SourceManaged {
		t.Fatalf("gs exe from managed dir: source=%q err=%v", source, err)
	}
	if _, source, err := resolveFromDirs(filepath.Join(root, "nowhere"), "", []string{userDir}, GhostscriptDLL); err != nil || source != SourceManaged {
		t.Fatalf("gs dll from managed dir: source=%q err=%v", source, err)
	}

	// The bare-name sub-folder layouts also work inside a managed dir (gs/gswin64c.exe shape).
	writeFile(t, filepath.Join(userDir, "gs", GhostscriptExe))
	if got, source, err := resolveFromDirs(filepath.Join(root, "nowhere"), "", []string{userDir}, GhostscriptExe); err != nil || source != SourceManaged {
		t.Fatalf("gs subfolder layout: source=%q err=%v", source, err)
	} else if want := filepath.Join(userDir, GhostscriptExe); got != want {
		t.Fatalf("bare name must win inside one dir: got %q want %q", got, want)
	}
}

func TestManagedUserDirHonorsLocalAppData(t *testing.T) {
	t.Setenv("LOCALAPPDATA", filepath.Join("tmp", "FakeLocal"))
	if got := ManagedUserDir(); got != filepath.Join("tmp", "FakeLocal", ManagedAppDirName, ManagedDirName) {
		t.Fatalf("ManagedUserDir = %q", got)
	}
	t.Setenv("LOCALAPPDATA", "")
	if got := ManagedUserDir(); got != "" {
		t.Fatalf("empty LOCALAPPDATA must yield empty managed dir, got %q", got)
	}
}

func TestInstalledGhostscriptUsesNewestCompleteVersion(t *testing.T) {
	root := t.TempDir()
	for _, version := range []string{"gs9.56.1", "gs10.02.1", "gs10.08.0"} {
		writeFile(t, filepath.Join(root, "gs", version, "bin", GhostscriptExe))
	}
	writeFile(t, filepath.Join(root, "gs", "gs10.09.0", "bin", "gswin32c.exe"))
	want := filepath.Join(root, "gs", "gs10.08.0", "bin", GhostscriptExe)
	if got := installedGhostscript(root); got != want {
		t.Fatalf("installedGhostscript = %q, want %q", got, want)
	}
}
