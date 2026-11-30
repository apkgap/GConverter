// Package ipc implements Worker C's process-boundary contracts: the legacy-parity CLI parser,
// the \\.\pipe\GConverterIPC named-pipe control channel, the second-instance forwarder and
// the 150 ms batch coalescer (docs/03 § 2.2, § 6.1; docs/00 § 6).
//
// Deletion ownership deviation (documented per docs/00 § 6): the legacy shell extension deleted
// its input-list temp file after the conversion PROCESS exited
// (FileConverterExtension.cs:374-387). In this port the ingesting process (the primary instance,
// or a direct CLI invocation) deletes the list file immediately AFTER a successful read, so no
// stale list survives a crashed conversion. Failed reads leave the file in place, matching the
// legacy 0x03 diagnostics behaviour.
package ipc

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/apkgap/gconverter/internal/domain"
)

// Application identity constants. The port tracks the legacy release it reproduces
// (File Converter 2.2.0) in Major.Minor; Patch is GConverter's own release counter,
// kept in sync with wails.json/build info and the GitHub tag (v2.2.2 == 2.2.2).
const (
	VersionMajor = 2
	VersionMinor = 2
	VersionPatch = 2
)

// VersionString renders the application version with the legacy .NET Version.ToString() rule:
// a zero patch component is omitted, so 2.2.0 prints as "2.2" (legacy Version.cs:48-56, verified
// in docs/03 § 2.1). --version must print exactly this string for scripted parity.
func VersionString() string {
	if VersionPatch == 0 {
		return fmt.Sprintf("%d.%d", VersionMajor, VersionMinor)
	}
	return fmt.Sprintf("%d.%d.%d", VersionMajor, VersionMinor, VersionPatch)
}

// FullVersionString is the AppInfoDTO.Version display value ("2.2.0").
func FullVersionString() string {
	return fmt.Sprintf("%d.%d.%d", VersionMajor, VersionMinor, VersionPatch)
}

// TerminalKind names the CLI command that ends the process (or, inside the GUI, must not start
// one) at parse time. Legacy semantics: each of these called Application.AskForShutdown() and
// returned from Initialize(); --version/--register*/--unregister*/--post-install-init never show
// a window.
type TerminalKind int

const (
	// TerminalNone means parsing completed without a terminal command.
	TerminalNone TerminalKind = iota
	// TerminalHelp is the zero-argument launch: legacy showed only the Help window.
	TerminalHelp
	// TerminalVersion is --version: print VersionString() to stdout, exit with FirstErrorCode.
	TerminalVersion
	// TerminalRegister is --register-shell-extension <path>.
	TerminalRegister
	// TerminalUnregister is --unregister-shell-extension <path>.
	TerminalUnregister
	// TerminalPostInstallInit is --post-install-init.
	TerminalPostInstallInit
	// TerminalError is a parse failure carrying a coded error (0x01, 0x02, 0x03, 0x10 and the
	// blueprint-locked 0x0B/0x0D fix) — the process exits with the code instead of the legacy
	// silent break/no-exit paths (docs/03 § 7 A2, docs/00 § 3 ExitUnknownArgument).
	TerminalError
)

// CLIError is a coded CLI error mapped onto the frozen domain error model. Message is the
// legacy verbatim literal; Error() renders the user-visible text via domain.ErrorText
// ("{message} (code 0x{CODE})", uppercase hex).
type CLIError struct {
	Code    int
	Message string
}

func (e *CLIError) Error() string { return domain.ErrorText(e.Message, e.Code) }

// ParseResult is the outcome of ParseCommandLine. Options mirrors the legacy local variables of
// Initialize(); FirstErrorCode reproduces Debug.FirstErrorCode semantics (docs/03 § 2.3): the
// FIRST coded error wins and becomes the process exit code.
type ParseResult struct {
	Options        domain.CLIOptions
	Terminal       TerminalKind
	Error          *CLIError // last recorded parse error (nil when none)
	FirstErrorCode int       // 0 when no coded error was recorded
}

// Record registers a coded error with first-nonzero-wins semantics and returns the CLIError.
func (r *ParseResult) Record(code int, message string, log Logf) *CLIError {
	if r.FirstErrorCode == 0 {
		r.FirstErrorCode = code
	}
	r.Error = &CLIError{Code: code, Message: message}
	if log != nil {
		log("%s", domain.ErrorText(message, code))
	}
	return r.Error
}

// IsHeadless reports whether the command must run BEFORE any WebView/Wails initialisation and
// exit without showing a window (HEADLESS FAST-EXIT requirement).
func (r ParseResult) IsHeadless() bool {
	switch r.Terminal {
	case TerminalVersion, TerminalRegister, TerminalUnregister, TerminalPostInstallInit, TerminalError:
		return true
	default:
		return false
	}
}

// HasConversionIntent reports the legacy needToRunConversionThread flag (Application.xaml.cs:440):
// set when a preset name was given (files may or may not have been resolved yet). Positional
// files WITHOUT a preset never start conversions (docs/03 § 2.5 matrix row "no window").
func (r ParseResult) HasConversionIntent() bool {
	return r.Options.ConversionPresetName != ""
}

// Logf is the minimal logging sink used while parsing (decoupled from Worker A: main.go passes
// either the real diagnostics logger or a console fallback).
type Logf func(format string, args ...any)

// BannerLog emits the legacy Initialize() preamble (Application.xaml.cs:220-237): the version
// banner with the process bitness, "Retrieve arguments...", one "Arg{index}: {argument}" line per
// argument and a trailing empty line.
func BannerLog(log Logf, args []string) {
	if log == nil {
		return
	}
	bits := "64 bits"
	if arch := runtime.GOARCH; strings.Contains(arch, "386") || arch == "arm" {
		bits = "32 bits"
	}
	log("GConverter v%s (%s)", VersionString(), bits)
	log("Retrieve arguments...")
	for i, a := range args {
		log("Arg%d: %s", i, a)
	}
	log("")
}

// ParseCommandLine implements the legacy parse loop verbatim (Application.xaml.cs:249-381,
// behaviour table: docs/03 § 2.2). Legacy parity preserved:
//
//   - empty arguments are skipped (IsNullOrEmpty check at :252);
//   - flag titles are lower-cased (:260 ToLowerInvariant — the eight flags are pure ASCII), while
//     VALUES are never lower-cased (--conversion-preset keeps exact case, :331);
//   - --settings stops the loop (legacy break at :321) — trailing positional paths after
//     --settings are ignored, parity quirk preserved;
//   - missing values for --conversion-preset/--input-files abort with codes 0x01/0x02 exactly as
//     the legacy shutdown path (:326, :338);
//   - --input-files ingestion matches the .NET reader semantics (see ReadInputFileList).
//
// Blueprint-locked deviations (the ONLY changes, mandated by docs/00 § 3 and docs/03 § 6.2/§ 7):
//   - missing values for --register-shell-extension/--unregister-shell-extension: legacy recorded
//     0x0B/0x0D and BREAKed, continuing parsing with no shutdown (docs/03 § 7 A2); these now
//     terminate with the same codes;
//   - unknown flags: legacy logged WITHOUT a code, abandoned parsing and left the GUI process
//     running with no window (Application.xaml.cs:372-374); the same legacy message text now
//     carries domain.ExitUnknownArgument (0x10) and terminates the process.
func ParseCommandLine(args []string, log Logf) ParseResult {
	BannerLog(log, args)

	res := ParseResult{}
	opts := &res.Options

	// Zero-argument launch: help mode (Application.xaml.cs:239-244).
	if len(args) <= 1 {
		opts.ShowHelp = true
		res.Terminal = TerminalHelp
		return res
	}

	for index := 1; index < len(args); index++ {
		argument := args[index]
		if argument == "" { // legacy string.IsNullOrEmpty(argument)
			continue
		}

		if strings.HasPrefix(argument, "--") {
			parameterTitle := strings.ToLower(argument[2:])
			switch parameterTitle {
			case "post-install-init":
				opts.PostInstallInit = true
				res.Terminal = TerminalPostInstallInit
				return res

			case "register-shell-extension":
				if index >= len(args)-1 {
					res.Record(domain.ExitRegisterMissingValue, "Invalid format.", log)
					res.Terminal = TerminalError
					return res
				}
				opts.RegisterShellExtension = args[index+1]
				res.Terminal = TerminalRegister
				return res

			case "unregister-shell-extension":
				if index >= len(args)-1 {
					res.Record(domain.ExitUnregisterMissingValue, "Invalid format.", log)
					res.Terminal = TerminalError
					return res
				}
				opts.UnregisterShellExtension = args[index+1]
				res.Terminal = TerminalUnregister
				return res

			case "version":
				opts.PrintVersion = true
				res.Terminal = TerminalVersion
				return res

			case "settings":
				opts.ShowSettings = true
				// legacy break at :321 — the loop stops, everything BEFORE it already applied
				return res

			case "conversion-preset":
				if index >= len(args)-1 {
					res.Record(domain.ExitConversionPresetMissingValue, "Invalid format.", log)
					res.Terminal = TerminalError
					return res
				}
				opts.ConversionPresetName = args[index+1] // NOT lower-cased (:331 parity)
				index++

			case "input-files":
				if index >= len(args)-1 {
					res.Record(domain.ExitInputFilesMissingValue, "Invalid format.", log)
					res.Terminal = TerminalError
					return res
				}
				listPath := args[index+1]
				opts.InputFilesListPath = listPath // recorded even on failure for diagnostics
				lines, readErr := ReadInputFileList(listPath)
				if readErr != nil {
					res.Record(domain.ExitInputFilesListUnreadable,
						fmt.Sprintf("Can't read input files list: %v", readErr), log)
					res.Terminal = TerminalError
					return res
				}
				opts.InputFiles = append(opts.InputFiles, lines...)
				DeleteIngestedInputList(listPath)
				index++

			case "verbose":
				opts.Verbose = true

			default:
				opts.UnknownArgument = argument
				res.Record(domain.ExitUnknownArgument,
					fmt.Sprintf("Unknown application argument: '--%s'.", parameterTitle), log)
				res.Terminal = TerminalError
				return res
			}
			continue
		}

		opts.InputFiles = append(opts.InputFiles, argument)
	}

	return res
}

var utf8BOM = []byte{0xEF, 0xBB, 0xBF}

// ReadInputFileList reads a UTF-8 path-per-line list exactly the way .NET's
// StreamReader(File.OpenRead) + while(!EndOfStream) Add(ReadLine) does
// (Application.xaml.cs:346-353): CR, LF and CRLF all terminate a line; a trailing unterminated
// segment is returned as the last line; interior blank lines are preserved as empty entries; an
// empty file yields zero entries; a leading UTF-8 BOM is consumed (StreamReader encoding
// detection). The legacy final "\r\n" does NOT produce a spurious empty last entry because
// EndOfStream turns true after it is consumed.
func ReadInputFileList(path string) ([]string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	data = bytes.TrimPrefix(data, utf8BOM)
	return dotNetReadLines(data), nil
}

// dotNetReadLines implements .NET TextReader.ReadLine splitting over a complete buffer.
func dotNetReadLines(data []byte) []string {
	var lines []string
	start := 0
	for i := 0; i < len(data); i++ {
		switch data[i] {
		case '\n':
			lines = append(lines, string(data[start:i]))
			start = i + 1
		case '\r':
			lines = append(lines, string(data[start:i]))
			start = i + 1
			if start < len(data) && data[start] == '\n' {
				start++
				i++
			}
		}
	}
	if start < len(data) {
		lines = append(lines, string(data[start:]))
	}
	return lines
}

// DeleteIngestedInputList removes a consumed temp list file (best effort, like the legacy
// try/catch-swallowing File.Delete in the exited-process handler).
func DeleteIngestedInputList(path string) {
	if path == "" {
		return
	}
	_ = os.Remove(path)
}

// SweepInputLists removes stale gconverter-input-list*.txt temp files (crash remnants from
// launches that died before ingestion). Only this app's own prefix is touched — legacy
// file-converter-input-list* remnants belong to the old product and stay untouched; files
// modified within maxAge are kept — they may belong to a launch that is still ingesting.
// Returns the names removed (for the diagnostics log).
func SweepInputLists(tempDir string, maxAge time.Duration) []string {
	entries, err := os.ReadDir(tempDir)
	if err != nil {
		return nil
	}
	cutoff := time.Now().Add(-maxAge)
	var removed []string
	for _, e := range entries {
		name := e.Name()
		if !strings.HasPrefix(name, "gconverter-input-list") || !strings.HasSuffix(name, ".txt") {
			continue
		}
		info, err := e.Info()
		if err != nil || info.ModTime().After(cutoff) {
			continue
		}
		if err := os.Remove(filepath.Join(tempDir, name)); err == nil {
			removed = append(removed, name)
		}
	}
	return removed
}

// ResolveRelativeList re-roots a relative --input-files path against a working directory
// (options.SecondInstanceData.WorkingDirectory of the forwarding child, docs/00 § 6).
func ResolveRelativeList(opts *domain.CLIOptions, workingDir string) {
	if opts == nil || opts.InputFilesListPath == "" || workingDir == "" {
		return
	}
	if !filepath.IsAbs(opts.InputFilesListPath) {
		opts.InputFilesListPath = filepath.Join(workingDir, opts.InputFilesListPath)
	}
}

// preResolveInputLists rewrites a relative "--input-files <rel>" argv slot to
// workingDir/<rel> when that file exists — the child's list lives in the CHILD's world
// (docs/00 § 6). argv[0] (the child's exe path) is never touched. Other slots stay as-is so the
// parser remains the single authority.
func preResolveInputLists(args []string, workingDir string) []string {
	if workingDir == "" {
		return args
	}
	out := append([]string(nil), args...)
	for i := 1; i < len(out); i++ {
		a := out[i]
		if !strings.HasPrefix(a, "--") {
			continue
		}
		if strings.ToLower(a[2:]) != "input-files" || i+1 >= len(out) {
			continue
		}
		p := out[i+1]
		if p == "" || filepath.IsAbs(p) {
			i++
			continue
		}
		if cand := filepath.Join(workingDir, p); fileExists(cand) {
			out[i+1] = cand
		}
		i++
	}
	return out
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

// IngestSecondInstance re-runs the parser over a second instance's argv (docs/00 § 6:
// data.Args[0] is the CHILD's exe path — skip it; relative --input-files paths resolve against
// the child's working directory). List ingestion (read + delete) happens here, inside the primary
// process. If the working-directory rewrite did not rescue the list, the original error is
// reported against the child's verbatim argv (legacy message identity, code 0x03).
func IngestSecondInstance(args []string, workingDir string, log Logf) ParseResult {
	if len(args) <= 1 {
		// Bare relaunch (no args beyond the child's exe path): just raise the primary window —
		// no options, no intent, no help re-show (the GUI is already up).
		return ParseResult{Options: domain.CLIOptions{}}
	}
	// ParseCommandLine itself skips argv[0] (it is the child's exe path — docs/00 § 6), so the
	// full vector goes in unmodified apart from the list-path pre-resolution.
	res := ParseCommandLine(preResolveInputLists(args, workingDir), log)
	if res.Error != nil && res.Error.Code == domain.ExitInputFilesListUnreadable {
		if orig := ParseCommandLine(args, nil); orig.Error != nil {
			return orig
		}
		return res
	}
	ResolveRelativeList(&res.Options, workingDir)
	return res
}

// UnknownPresetError is the legacy 0x02-reuse site (Application.xaml.cs:412): the resolved
// --conversion-preset name was not found (exact, case-sensitive FullName match, Settings.cs:27-30).
func UnknownPresetError(name string) *CLIError {
	return &CLIError{
		Code:    domain.ExitUnknownPreset,
		Message: fmt.Sprintf("Invalid conversion preset '%s'.", name),
	}
}

// SettingsUnloadableError is the legacy 0x04 site (Application.xaml.cs:391) whose message embeds
// the concrete user-settings path the user must fix or delete.
func SettingsUnloadableError(userSettingsPath string) *CLIError {
	return &CLIError{
		Code: domain.ExitSettingsUnloadable,
		Message: fmt.Sprintf("Can't load File Converter settings. The application will now shutdown, "+
			"if you want to fix the problem yourself please edit or delete the file: %s.", userSettingsPath),
	}
}

// HeadlessDeps carries the collaborators a pre-GUI CLI command needs. Log may be nil (then coded
// errors only go to Stderr) — the fast paths never require Worker A or B to exist.
type HeadlessDeps struct {
	Stdout    io.Writer
	Stderr    io.Writer
	Log       Logf
	Store     domain.StoreAPI
	Installer domain.InstallerAPI
}

// RunHeadless executes the terminal CLI commands before any WebView/Wails initialisation and
// returns (exitCode, handled). handled=false means the command needs the GUI (help/settings/
// conversion intent) and the caller must continue into wails.Run.
//
// Exit-code chain parity (docs/03 § 2.3/§ 2.4): the process exit code is the FIRST coded error
// (Debug.FirstErrorCode). For register/unregister the legacy ordering is reproduced: the
// installer itself logged the coded 0x05 site (Helpers.cs:136/168, regasm failure) BEFORE the
// uncoded preconditions and BEFORE the Application-level 0x0C/0x0E wrap (Application.xaml.cs:287),
// so 0x05 wins when it is first.
func RunHeadless(res ParseResult, deps HeadlessDeps) (int, bool) {
	if !res.IsHeadless() {
		return res.FirstErrorCode, false
	}
	out, errW := deps.Stdout, deps.Stderr
	if out == nil {
		out = os.Stdout
	}
	if errW == nil {
		errW = os.Stderr
	}
	logErr := func(code int, message string) {
		res.Record(code, message, deps.Log)
		fmt.Fprintln(errW, domain.ErrorText(message, code))
	}

	switch res.Terminal {
	case TerminalError:
		// ParseCommandLine already recorded the code via res.Record.
		if res.Error != nil {
			fmt.Fprintln(errW, res.Error.Error())
		}
		return res.FirstErrorCode, true

	case TerminalVersion:
		fmt.Fprintln(out, VersionString())
		return res.FirstErrorCode, true

	case TerminalRegister:
		path := res.Options.RegisterShellExtension
		if deps.Installer == nil {
			logErr(domain.ExitRegisterFailed,
				fmt.Sprintf("Failed to register shell extension %s.", path))
			return res.FirstErrorCode, true
		}
		if regErr := deps.Installer.Register(context.Background(), path); regErr != nil {
			if IsRegistryWriteError(regErr) {
				// 0x05 first — mirrors Helpers.cs:136 ("{path} failed to register.")
				logErr(domain.ExitShellRegAsmFailed, fmt.Sprintf("%s failed to register.", path))
			} else if deps.Log != nil {
				// Legacy precondition failures (not elevated, path missing) were UNCODED
				// LogError lines — they never touch FirstErrorCode (docs/03 § 2.3).
				deps.Log("%s", regErr.Error())
			}
			// Application-level wrap (Application.xaml.cs:287)
			logErr(domain.ExitRegisterFailed,
				fmt.Sprintf("Failed to register shell extension %s.", path))
			return res.FirstErrorCode, true
		}
		return res.FirstErrorCode, true

	case TerminalUnregister:
		path := res.Options.UnregisterShellExtension
		if deps.Installer == nil {
			logErr(domain.ExitUnregisterFailed,
				fmt.Sprintf("Failed to unregister shell extension %s.", path))
			return res.FirstErrorCode, true
		}
		if unRegErr := deps.Installer.Unregister(context.Background(), path); unRegErr != nil {
			if IsRegistryWriteError(unRegErr) {
				logErr(domain.ExitShellRegAsmFailed, fmt.Sprintf("%s failed to uninstall.", path))
			} else if deps.Log != nil {
				deps.Log("%s", unRegErr.Error())
			}
			logErr(domain.ExitUnregisterFailed,
				fmt.Sprintf("Failed to unregister shell extension %s.", path))
			return res.FirstErrorCode, true
		}
		return res.FirstErrorCode, true

	case TerminalPostInstallInit:
		ok := false
		var initErr error
		if deps.Store != nil {
			ok, initErr = deps.Store.PostInstallInit(context.Background())
			if initErr != nil && deps.Log != nil {
				// legacy surfaced load failures via plain LogError lines (no code)
				deps.Log("%s", initErr.Error())
			}
		}
		if !ok {
			logErr(domain.ExitPostInstallInitFailed,
				"Failed to execute post install initialization.")
			return res.FirstErrorCode, true
		}
		return res.FirstErrorCode, true
	}
	return res.FirstErrorCode, true
}
