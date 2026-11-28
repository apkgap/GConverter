package ipc

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/apkgap/gconverter/internal/domain"
)

// devNull discards the legacy banner/arg logging so table tests stay readable.
func devNull(format string, args ...any) {}

func TestParseZeroArgsIsHelp(t *testing.T) {
	res := ParseCommandLine([]string{`C:\Apps\GConverter.exe`}, devNull)
	if res.Options.ShowHelp != true {
		t.Fatalf("zero-arg launch must set ShowHelp (docs/03 § 2.2)")
	}
	if res.Terminal != TerminalHelp || res.IsHeadless() {
		t.Fatalf("help mode is GUI (help window), not headless: %+v", res)
	}
}

func TestParseFlagTable(t *testing.T) {
	cases := []struct {
		name     string
		args     []string
		wantOpts domain.CLIOptions
		wantTerm TerminalKind
		wantCode int
	}{
		{
			name:     "version",
			args:     []string{"exe", "--version"},
			wantOpts: domain.CLIOptions{PrintVersion: true},
			wantTerm: TerminalVersion,
		},
		{
			name:     "version uppercase title is lower-cased",
			args:     []string{"exe", "--VERSION"},
			wantOpts: domain.CLIOptions{PrintVersion: true},
			wantTerm: TerminalVersion,
		},
		{
			name:     "empty args are skipped",
			args:     []string{"exe", "", "--verbose", ""},
			wantOpts: domain.CLIOptions{Verbose: true},
			wantTerm: TerminalNone,
		},
		{
			name:     "settings stops the loop (legacy break parity)",
			args:     []string{"exe", "a.txt", "--settings", "b.txt"},
			wantOpts: domain.CLIOptions{ShowSettings: true, InputFiles: []string{"a.txt"}},
			wantTerm: TerminalNone,
		},
		{
			name:     "preset keeps value case",
			args:     []string{"exe", "--conversion-preset", "Audio/To Mp3"},
			wantOpts: domain.CLIOptions{ConversionPresetName: "Audio/To Mp3"},
			wantTerm: TerminalNone,
		},
		{
			name:     "preset then positional files",
			args:     []string{"exe", "--conversion-preset", "To Webp", `C:\a (1).png`, `D:\ภาพไทย.jpg`},
			wantOpts: domain.CLIOptions{ConversionPresetName: "To Webp", InputFiles: []string{`C:\a (1).png`, `D:\ภาพไทย.jpg`}},
			wantTerm: TerminalNone,
		},
		{
			name:     "conversion preset missing value is 0x01",
			args:     []string{"exe", "--conversion-preset"},
			wantOpts: domain.CLIOptions{},
			wantTerm: TerminalError,
			wantCode: domain.ExitConversionPresetMissingValue,
		},
		{
			name:     "input files missing value is 0x02",
			args:     []string{"exe", "--input-files"},
			wantTerm: TerminalError,
			wantCode: domain.ExitInputFilesMissingValue,
		},
		{
			name:     "register missing value is 0x0B terminal (legacy broke, docs/03 § 7 A2 fix)",
			args:     []string{"exe", "--register-shell-extension"},
			wantTerm: TerminalError,
			wantCode: domain.ExitRegisterMissingValue,
		},
		{
			name:     "unregister missing value is 0x0D terminal",
			args:     []string{"exe", "--unregister-shell-extension"},
			wantTerm: TerminalError,
			wantCode: domain.ExitUnregisterMissingValue,
		},
		{
			name:     "register consumes the next arg even if flag-looking (legacy :282 parity)",
			args:     []string{"exe", "--register-shell-extension", "--weird-name"},
			wantOpts: domain.CLIOptions{RegisterShellExtension: "--weird-name"},
			wantTerm: TerminalRegister,
		},
		{
			name:     "unregister with path",
			args:     []string{"exe", "--unregister-shell-extension", `C:\x\FileConverterExtension.dll`},
			wantOpts: domain.CLIOptions{UnregisterShellExtension: `C:\x\FileConverterExtension.dll`},
			wantTerm: TerminalUnregister,
		},
		{
			name:     "post install init",
			args:     []string{"exe", "--post-install-init"},
			wantOpts: domain.CLIOptions{PostInstallInit: true},
			wantTerm: TerminalPostInstallInit,
		},
		{
			name:     "unknown flag is 0x10 terminal (blueprint fix, docs/00 § 3)",
			args:     []string{"exe", "--BOGUS", "x"},
			wantOpts: domain.CLIOptions{UnknownArgument: "--BOGUS"},
			wantTerm: TerminalError,
			wantCode: domain.ExitUnknownArgument,
		},
		{
			name:     "single-dash args are positional paths (StartsWith -- only)",
			args:     []string{"exe", "-v", "photo.png"},
			wantOpts: domain.CLIOptions{InputFiles: []string{"-v", "photo.png"}},
			wantTerm: TerminalNone,
		},
		{
			name:     "flags after positional paths still parse",
			args:     []string{"exe", "a.mp4", "--verbose", "--conversion-preset", "To Mp3", "b.mp4"},
			wantOpts: domain.CLIOptions{Verbose: true, ConversionPresetName: "To Mp3", InputFiles: []string{"a.mp4", "b.mp4"}},
			wantTerm: TerminalNone,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res := ParseCommandLine(tc.args, devNull)
			if res.Terminal != tc.wantTerm {
				t.Fatalf("terminal = %v, want %v", res.Terminal, tc.wantTerm)
			}
			if tc.wantCode != 0 {
				if res.Error == nil || res.Error.Code != tc.wantCode {
					t.Fatalf("coded error = %+v, want code 0x%X", res.Error, tc.wantCode)
				}
				if res.FirstErrorCode != tc.wantCode {
					t.Fatalf("FirstErrorCode = 0x%X, want 0x%X", res.FirstErrorCode, tc.wantCode)
				}
			}
			assertOptionsShallowEqual(t, res.Options, tc.wantOpts)
		})
	}
}

func assertOptionsShallowEqual(t *testing.T, got, want domain.CLIOptions) {
	t.Helper()
	if got.ShowHelp != want.ShowHelp || got.ShowSettings != want.ShowSettings ||
		got.Verbose != want.Verbose || got.PostInstallInit != want.PostInstallInit ||
		got.PrintVersion != want.PrintVersion ||
		got.RegisterShellExtension != want.RegisterShellExtension ||
		got.UnregisterShellExtension != want.UnregisterShellExtension ||
		got.ConversionPresetName != want.ConversionPresetName ||
		got.UnknownArgument != want.UnknownArgument {
		t.Fatalf("options mismatch:\n got  %+v\n want %+v", got, want)
	}
	if len(got.InputFiles) != len(want.InputFiles) {
		t.Fatalf("InputFiles len = %d, want %d (%v)", len(got.InputFiles), len(want.InputFiles), got.InputFiles)
	}
	for i := range want.InputFiles {
		if got.InputFiles[i] != want.InputFiles[i] {
			t.Fatalf("InputFiles[%d] = %q, want %q", i, got.InputFiles[i], want.InputFiles[i])
		}
	}
}

func TestLegacyErrorTextUppercaseHex(t *testing.T) {
	// docs/03 § 2.3: 0x0B renders "(code 0xB)" — uppercase A–F.
	e := &CLIError{Code: domain.ExitRegisterMissingValue, Message: "Invalid format."}
	if e.Error() != "Invalid format. (code 0xB)" {
		t.Fatalf("rendering = %q", e.Error())
	}
	e1 := &CLIError{Code: domain.ExitPostInstallInitFailed, Message: "Failed to execute post install initialization."}
	if !strings.HasSuffix(e1.Error(), "(code 0xF)") {
		t.Fatalf("rendering = %q", e1.Error())
	}
}

func TestUnknownArgumentMessageMatchesLegacyVerbatim(t *testing.T) {
	res := ParseCommandLine([]string{"exe", "--Some-Unknown"}, devNull)
	if res.Error == nil {
		t.Fatal("expected coded error")
	}
	want := fmt.Sprintf("Unknown application argument: '--some-unknown'. (code 0x%X)", domain.ExitUnknownArgument)
	if res.Error.Error() != want {
		t.Fatalf("got %q, want %q", res.Error.Error(), want)
	}
}

func TestReadInputFileListDotNetLineSemantics(t *testing.T) {
	cases := []struct {
		name  string
		raw   string // %s substitutions for paths written by the test
		want  []string
		crlf  bool // write with \r\n instead of \n
		bom   bool
		noEOL bool // no trailing newline
	}{
		{name: "simple lf", raw: "a\nb", want: []string{"a", "b"}},
		{name: "trailing line keeps no empty entry", raw: "a\n", want: []string{"a"}},
		{name: "crlf", raw: "a\r\nb", want: []string{"a", "b"}},
		{name: "blank interior line preserved", raw: "a\n\nb\n", want: []string{"a", "", "b"}},
		{name: "empty file zero lines", raw: "", want: nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			p := filepath.Join(dir, "list.txt")
			if err := os.WriteFile(p, []byte(tc.raw), 0o600); err != nil {
				t.Fatal(err)
			}
			got, err := ReadInputFileList(p)
			if err != nil {
				t.Fatal(err)
			}
			if len(got) != len(tc.want) {
				t.Fatalf("lines = %q, want %q", got, tc.want)
			}
			for i := range tc.want {
				if got[i] != tc.want[i] {
					t.Fatalf("line %d = %q, want %q", i, got[i], tc.want[i])
				}
			}
		})
	}
}

func TestReadInputFileListUnicodeAndBOM(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "uni.txt")
	content := "\xEF\xBB\xBF" + "C:\\Users\\me\\Temp\\ภาษาไทย (1).jpg\r\nD:\\视频\\émoji 🎞️.mkv\r\n"
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := ReadInputFileList(p)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{`C:\Users\me\Temp\ภาษาไทย (1).jpg`, `D:\视频\émoji 🎞️.mkv`}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestInputFilesIngestionDeletesListAfterRead(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "gconverter-input-list-3.txt")
	if err := os.WriteFile(p, []byte("a.png\r\nb.png\r\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	res := ParseCommandLine([]string{"exe", "--input-files", p}, devNull)
	if res.Terminal != TerminalNone {
		t.Fatalf("unexpected terminal %v (%+v)", res.Terminal, res.Error)
	}
	if strings.Join(res.Options.InputFiles, ",") != "a.png,b.png" {
		t.Fatalf("files = %q", res.Options.InputFiles)
	}
	if res.Options.InputFilesListPath != p {
		t.Fatalf("list path not recorded: %q", res.Options.InputFilesListPath)
	}
	if _, err := os.Stat(p); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("temp list must be deleted after ingestion, stat err = %v", err)
	}
}

func TestInputFilesUnreadableIs0x03(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "nope.txt")
	res := ParseCommandLine([]string{"exe", "--input-files", missing}, devNull)
	if res.Error == nil || res.Error.Code != domain.ExitInputFilesListUnreadable {
		t.Fatalf("want 0x03, got %+v", res.Error)
	}
	if !strings.HasPrefix(res.Error.Message, "Can't read input files list: ") {
		t.Fatalf("message = %q", res.Error.Message)
	}
}

func TestFirstErrorCodeIsFirstRecorded(t *testing.T) {
	res := ParseResult{}
	res.Record(domain.ExitRegisterFailed, "second", devNull)
	res.Record(domain.ExitShellRegAsmFailed, "third", devNull)
	if res.FirstErrorCode != domain.ExitRegisterFailed {
		t.Fatalf("FirstErrorCode = 0x%X", res.FirstErrorCode)
	}
	if res.Error == nil || res.Error.Code != domain.ExitShellRegAsmFailed {
		t.Fatalf("Error must track the LAST recording, got %+v", res.Error)
	}
}

func TestIngestSecondInstanceResolvesRelativeListInWorkingDir(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "rel-list.txt"), []byte("x.png\r\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	saved, _ := os.Getwd()
	// Simulate the PRIMARY running with a different cwd than the child (Wails gives us the
	// child's WorkingDirectory; docs/00 § 6).
	if err := os.Chdir(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(saved)

	res := IngestSecondInstance(
		[]string{`C:\Apps\gconverter.exe`, "--conversion-preset", "To Png", "--input-files", "rel-list.txt"},
		dir, devNull)
	if res.Terminal == TerminalError && res.Error != nil && res.Error.Code == domain.ExitInputFilesListUnreadable {
		t.Fatalf("relative list must resolve against the child's working dir: %+v", res.Error)
	}
	if res.Options.ConversionPresetName != "To Png" || len(res.Options.InputFiles) != 1 || res.Options.InputFiles[0] != "x.png" {
		t.Fatalf("ingestion failed: %+v", res.Options)
	}
}

func TestVersionHelpers(t *testing.T) {
	if VersionString() != "2.2" {
		t.Fatalf("legacy Version.ToString omits a zero patch: got %q", VersionString())
	}
	if FullVersionString() != "2.2.0" {
		t.Fatalf("got %q", FullVersionString())
	}
	if got := (UnknownPresetError("To Xyz")).Error(); got != "Invalid conversion preset 'To Xyz'. (code 0x2)" {
		t.Fatalf("got %q", got)
	}
	we := SettingsUnloadableError(`C:\Users\u\AppData\Local\FileConverter\Settings.user.xml`)
	if we.Code != domain.ExitSettingsUnloadable ||
		!strings.Contains(we.Message, "please edit or delete the file: C:\\Users\\u") ||
		!strings.Contains(we.Message, "Can't load File Converter settings.") {
		t.Fatalf("0x04 message drift: %q", we.Message)
	}
}

// --- headless execution -----------------------------------------------------

type stubInstaller struct {
	regErr   error
	unRegErr error
	regCalls int
	unCalls  int
	admin    bool
}

func (s *stubInstaller) Register(_ context.Context, _ string) error {
	s.regCalls++
	return s.regErr
}

func (s *stubInstaller) Unregister(_ context.Context, _ string) error {
	s.unCalls++
	return s.unRegErr
}

func (s *stubInstaller) IsAdmin() bool { return s.admin }

func (s *stubInstaller) MenuEntries(_ []*domain.Preset, _ []string) []domain.MenuEntry {
	return nil
}

func (s *stubInstaller) Paths() domain.ShellPaths {
	return domain.ShellPaths{Executable: "gconverter.exe", Launcher: "gconverter-launcher.exe"}
}

// registryWriteErr carries the ipc.RegistryWriteMarker so RunHeadless maps it onto the legacy
// coded 0x05 site (Helpers.cs:136/168) before the 0x0C wrap.
type registryWriteErr struct{ inner error }

func (e registryWriteErr) Error() string         { return e.inner.Error() }
func (e registryWriteErr) IsRegistryWrite() bool { return true }
func (e registryWriteErr) Unwrap() error         { return e.inner }

type stubStore struct {
	postOK  bool
	postErr error
	calls   int
}

func (s *stubStore) Load(_ context.Context, _ domain.CorruptPolicy) (*domain.Settings, error) {
	return domain.DefaultSettingsDocument(), nil
}
func (s *stubStore) Save(_ context.Context, _ *domain.Settings) error { return nil }
func (s *stubStore) Revert(_ context.Context) (*domain.Settings, error) {
	return domain.DefaultSettingsDocument(), nil
}
func (s *stubStore) PostInstallInit(_ context.Context) (bool, error) {
	s.calls++
	return s.postOK, s.postErr
}
func (s *stubStore) ExportPresets(_ context.Context, _ string, _ []*domain.Preset) error {
	return nil
}
func (s *stubStore) ImportPresets(_ context.Context, _ string) ([]*domain.Preset, error) {
	return nil, nil
}
func (s *stubStore) RegistryValue(_ context.Context, _ string) (string, error) { return "", nil }
func (s *stubStore) SetRegistryValue(_ context.Context, _, _ string) error     { return nil }
func (s *stubStore) Paths() (domain.SettingsStorePaths, error) {
	return domain.SettingsStorePaths{}, nil
}

func TestRunHeadlessVersion(t *testing.T) {
	var out, errOut bytes.Buffer
	code, handled := RunHeadless(
		ParseCommandLine([]string{"exe", "--version"}, devNull),
		HeadlessDeps{Stdout: &out, Stderr: &errOut})
	if !handled || code != 0 {
		t.Fatalf("handled=%v code=0x%X", handled, code)
	}
	if out.String() != "2.2\n" {
		t.Fatalf("stdout = %q, want \"2.2\\n\" (legacy Version.ToString parity)", out.String())
	}
	if errOut.Len() != 0 {
		t.Fatalf("unexpected stderr %q", errOut.String())
	}
}

func TestRunHeadlessNotTerminalLeavesToGUI(t *testing.T) {
	res := ParseCommandLine([]string{"exe", "--conversion-preset", "To Png", "a.png"}, devNull)
	if _, handled := RunHeadless(res, HeadlessDeps{Stdout: &bytes.Buffer{}, Stderr: &bytes.Buffer{}}); handled {
		t.Fatal("conversion intent must continue into wails.Run (queue pre-filled window)")
	}
	if !res.HasConversionIntent() {
		t.Fatal("conversion intent flag lost")
	}
}

func TestRunHeadlessRegisterFailureCodes(t *testing.T) {
	// Precondition-style failure (no marker) → legacy Helpers returned false with an UNCODED log;
	// only 0x0C is recorded → exit 0x0C.
	plain := &stubInstaller{regErr: errors.New("GConverter needs administrator privileges to register the shell extension.")}
	res := ParseCommandLine([]string{"exe", "--register-shell-extension", `C:\x.dll`}, devNull)
	var errOut bytes.Buffer
	code, handled := RunHeadless(res, HeadlessDeps{Stderr: &errOut, Installer: plain})
	if !handled || code != domain.ExitRegisterFailed {
		t.Fatalf("code=0x%X handled=%v", code, handled)
	}
	if !strings.Contains(errOut.String(), "Failed to register shell extension C:\\x.dll. (code 0xC)") {
		t.Fatalf("stderr = %q", errOut.String())
	}

	// Registry-write failure → the coded 0x05 is recorded FIRST (Helpers.cs:136), so it wins the
	// exit code over the 0x0C wrap (docs/03 § 2.3 FirstErrorCode semantics).
	writeFail := &stubInstaller{regErr: registryWriteErr{inner: errors.New("boom")}}
	res2 := ParseCommandLine([]string{"exe", "--register-shell-extension", `C:\x.dll`}, devNull)
	errOut.Reset()
	code2, _ := RunHeadless(res2, HeadlessDeps{Stderr: &errOut, Installer: writeFail})
	if code2 != domain.ExitShellRegAsmFailed {
		t.Fatalf("code=0x%X, want 0x5", code2)
	}
	if !strings.Contains(errOut.String(), "C:\\x.dll failed to register. (code 0x5)") ||
		!strings.Contains(errOut.String(), "(code 0xC)") {
		t.Fatalf("stderr = %q", errOut.String())
	}
}

func TestRunHeadlessUnregisterFailureCode(t *testing.T) {
	inst := &stubInstaller{unRegErr: registryWriteErr{inner: errors.New("denied")}}
	res := ParseCommandLine([]string{"exe", "--unregister-shell-extension", `C:\x.dll`}, devNull)
	var errOut bytes.Buffer
	code, handled := RunHeadless(res, HeadlessDeps{Stderr: &errOut, Installer: inst})
	if !handled || code != domain.ExitShellRegAsmFailed {
		t.Fatalf("code=0x%X handled=%v", code, handled)
	}
	if !strings.Contains(errOut.String(), "C:\\x.dll failed to uninstall. (code 0x5)") {
		t.Fatalf("stderr = %q", errOut.String())
	}
	if !strings.Contains(errOut.String(), "(code 0xE)") {
		t.Fatalf("missing 0x0E wrap: %q", errOut.String())
	}
}

func TestRunHeadlessPostInstallInit(t *testing.T) {
	store := &stubStore{postOK: true}
	res := ParseCommandLine([]string{"exe", "--post-install-init"}, devNull)
	code, handled := RunHeadless(res, HeadlessDeps{Stdout: &bytes.Buffer{}, Stderr: &bytes.Buffer{}, Store: store})
	if !handled || code != 0 || store.calls != 1 {
		t.Fatalf("success path: code=0x%X handled=%v calls=%d", code, handled, store.calls)
	}

	failing := &stubStore{postOK: false}
	var errOut bytes.Buffer
	code2, _ := RunHeadless(ParseCommandLine([]string{"exe", "--post-install-init"}, devNull),
		HeadlessDeps{Stderr: &errOut, Store: failing})
	if code2 != domain.ExitPostInstallInitFailed {
		t.Fatalf("code=0x%X, want 0xF", code2)
	}
	if !strings.Contains(errOut.String(), "Failed to execute post install initialization. (code 0xF)") {
		t.Fatalf("stderr = %q", errOut.String())
	}
}

func TestRunHeadlessUnknownArgumentExitsNonZero(t *testing.T) {
	// docs/03 § 6.2 + docs/00 § 3: unknown flags must exit non-zero (legacy had a silent no-exit).
	var errOut bytes.Buffer
	code, handled := RunHeadless(
		ParseCommandLine([]string{"exe", "--frobnicate"}, devNull),
		HeadlessDeps{Stderr: &errOut})
	if !handled || code != domain.ExitUnknownArgument {
		t.Fatalf("code=0x%X handled=%v", code, handled)
	}
	if !strings.Contains(errOut.String(), "Unknown application argument: '--frobnicate'. (code 0x10)") {
		t.Fatalf("stderr = %q", errOut.String())
	}
}

func TestSweepInputListsOnlyOwnFilesAndAge(t *testing.T) {
	dir := t.TempDir()
	own := filepath.Join(dir, "gconverter-input-list-7.txt")
	ownBase := filepath.Join(dir, "gconverter-input-list.txt")
	legacy := filepath.Join(dir, "file-converter-input-list-old.txt")
	foreign := filepath.Join(dir, "not-mine.txt")
	for _, p := range []string{own, ownBase, legacy, foreign} {
		if err := os.WriteFile(p, []byte("x\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	old := time.Now().Add(-48 * time.Hour)
	if err := os.Chtimes(own, old, old); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(legacy, old, old); err != nil {
		t.Fatal(err)
	}
	removed := SweepInputLists(dir, 24*time.Hour)
	if len(removed) != 1 || removed[0] != filepath.Base(own) {
		t.Fatalf("removed = %v", removed)
	}
	if _, err := os.Stat(own); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("aged own file must be removed")
	}
	if _, err := os.Stat(ownBase); err != nil {
		t.Fatal("fresh own file must be kept")
	}
	if _, err := os.Stat(foreign); err != nil {
		t.Fatal("foreign file must be untouched")
	}
	if _, err := os.Stat(legacy); err != nil {
		t.Fatal("legacy file-converter-input-list* remnants (old product) must be untouched")
	}
}
