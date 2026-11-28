package domain

import (
	"context"
	"time"
)

// Converter is one backend engine (ffmpeg / native image / ico / pdf / office / cda). Worker B owns
// every implementation; Worker C never references a concrete type. Selection is
// ConverterFor(ConversionJobFactory's decision tree, docs/01 §1.7) — extension first, then output
// type — never by asking the concrete type.
type Converter interface {
	// Name is the stable backend id surfaced in JobDTO.Backend:
	// "ffmpeg" | "image" | "ico" | "gif" | "office" | "cda".
	Name() string
	// Prepare resolves paths/intermediates without touching the network or spawning processes.
	// It returns the number of output slots the job will produce (1, or page/track/slide count),
	// reproducing GetOutputFilesCount (docs/01 §5.2 step 4).
	Prepare(ctx context.Context, job *Job) (outputFileCount int, err error)
	// Convert performs the work, publishing progress into job.Progress as a normalized [0,1] float.
	Convert(ctx context.Context, job *Job) error
	// CancelRequested is honoured cooperatively, exactly like the legacy flag: ffmpeg child killed,
	// image pipeline aborted at the next page, CD read told to stop (docs/01 §5.5).
	Cancel(job *Job)
}

// ServiceAPI is the engine façade bound to Wails by Worker C.
type ServiceAPI interface {
	// EnqueueBatch registers a whole batch (never prepared yet) and returns the assigned ids.
	EnqueueBatch(ctx context.Context, req EnqueueBatchRequest) ([]string, error)
	// CancelJob cancels one job; returns false when the job is not cancelable (Office parity).
	CancelJob(id string) bool
	// CancelAllRequests is a deliberate Go-side addition (legacy has no CancelAll, docs/03 §3.1):
	// it marks every non-terminal job failed with the legacy "Canceled." message and returns the
	// number of jobs affected. It never cancels Office jobs.
	CancelAllRequests() int
	// Jobs returns a consistent snapshot for the virtualized list.
	Jobs() []JobDTO
	// Summary returns the aggregate counters + taskbar state.
	Summary() QueueSummaryDTO
	// Start drains the queue; idempotent per process.
	Start(ctx context.Context)
	// OnTerminated fires once when the queue empties (legacy ConversionJobsTerminated, whose
	// payload is ONLY the AllConversionsSucceed bool — docs/01 §5.5 item 4).
	OnTerminated(func(ConversionJobsTerminated))
}

// ConversionJobsTerminated is the Go shape of
// Services/ConversionJobsTerminatedEventArgs.cs:7-19: a single boolean, no output path list.
type ConversionJobsTerminated struct {
	AllConversionsSucceed bool
}

// StoreAPI is the settings/registry persistence contract (Worker A).
type StoreAPI interface {
	// Load merges %LOCALAPPDATA%\FileConverter\Settings.user.xml with the embedded default catalog,
	// running migrations R1–R10 when SerializationVersion != 4. A corrupt user file is deleted and
	// rebuilt from defaults after the user confirms (docs/02 §1.4) — in the Go port the confirmation
	// is a dialog from the frontend, so Load takes a policy instead of showing UI.
	Load(ctx context.Context, onCorrupt CorruptPolicy) (*Settings, error)
	Save(ctx context.Context, s *Settings) error
	// Revert reloads from disk, discarding in-memory edits (SettingsService.cs:112-116); the Go port
	// must ALSO rebuild the frontend view state, fixing the legacy singleton staleness
	// (docs/03 §4.3 "Close without save").
	Revert(ctx context.Context) (*Settings, error)
	// PostInstallInit is the --post-install-init path: defaults + user merge with the
	// IsDefaultSettings removal pass (SettingsService.cs:41-105).
	PostInstallInit(ctx context.Context) (bool, error)
	// ExportPresets writes a <Presets> document (root override "Presets", no SerializationVersion).
	ExportPresets(ctx context.Context, path string, presets []*Preset) error
	// ImportPresets reads a <Presets> document; no migration runs on imported presets (docs/02 §2.7).
	ImportPresets(ctx context.Context, path string) ([]*Preset, error)
	// RegistryValue / SetRegistryValue address %LOCALAPPDATA%\FileConverter\Registry.xml
	// (LastUpdateCheckDate, ImportInitialFolder).
	RegistryValue(ctx context.Context, key string) (string, error)
	SetRegistryValue(ctx context.Context, key, value string) error
	// UserSettingsPath / DefaultSettingsPath / UserDataDir / DiagnosticsDir are resolved exactly
	// like FileConverterExtension/PathHelpers.cs:14-74 — note GetUserDataFolderPath CREATES the
	// directory as a side effect.
	Paths() (SettingsStorePaths, error)
}

// CorruptPolicy tells Load what to do with an unreadable user settings file.
type CorruptPolicy int

const (
	CorruptAsk              CorruptPolicy = iota // legacy behavior: Yes/No dialog (not available headless)
	CorruptDeleteAndRebuild                      // used by --post-install-init and by the CLI
	CorruptFail                                  // used when the frontend wants to decide
)

// SettingsStorePaths is the resolved storage topology table of docs/02 §1.1.
type SettingsStorePaths struct {
	UserSettingsXML    string
	DefaultSettingsXML string
	TempSettingsXML    string
	RegistryXML        string
	DiagnosticsDir     string
	AppDir             string
}

// TemplateAPI is the filename template engine (Worker A), port of PathHelpers.cs:142-216.
// numberIndex is 1-based, numberMax the total output count (docs/02 §5.1 step 10).
type TemplateAPI interface {
	Render(inputPath string, outputType OutputType, template string, numberIndex, numberMax int) (string, error)
	UniquePath(path string, blacklist ...string) (string, error)
	IsPathValid(path string) bool
	IsDrivePrefixValid(path string) bool
	DrivePrefix(path string) string
	FileName(path string) string
	Drive(path string) string
	Folders(path string) []string
	CreateFolders(filePath string) error
	// OnCD returns true when the path's drive letter is a CD-ROM drive (ConversionFlags gate,
	// PathHelpers.cs:31-51).
	OnCD(path string) bool
	CDATrackNumber(path string) (int, error)
}

// Logger is the diagnostics contract (Worker A). Legacy semantics preserved: per-thread buffered
// log + per-thread file, unbounded (no ring buffer, docs/03 §4.5), console mirror on the main
// thread only, FirstErrorCode = first non-zero coded error.
type Logger interface {
	Log(format string, args ...any)
	LogThread(threadName string, format string, args ...any)
	Error(message string)               // no code — legacy modal MessageBox path
	ErrorCode(code int, message string) // sets the exit code; text rendered by ErrorText
	Flush()
	Dir() string
}

// ClipboardAPI writes the CF_HDROP drop list after a batch (ConversionService.cs:139-145,
// docs/03 §6.4). No-op on non-Windows.
type ClipboardAPI interface {
	WriteFileDropList(paths []string) error
}

// InstallerAPI is the shell-integration contract (Worker C).
type InstallerAPI interface {
	// Register writes HKCR\*\shellex\ContextMenuHandlers + the launcher verb and the
	// HKCU\Software\FileConverter Path value; requires elevation, mirrors Helpers.cs:110-140.
	Register(ctx context.Context, extensionPath string) error
	Unregister(ctx context.Context, extensionPath string) error
	// IsAdmin mirrors Application.IsInAdmininstratorPrivileges (Application.xaml.cs:61-67,
	// including the legacy misspelling of the member name in the docs).
	IsAdmin() bool
	// MenuEntries reproduces the intersection-enable rule: a preset is *visible* when it matches
	// any selected extension and *enabled* only when ExtensionRefCount == distinctExtensionCount
	// (FileConverterExtension.cs:207-239).
	MenuEntries(presets []*Preset, selectedFiles []string) []MenuEntry
	Paths() ShellPaths
}

// MenuEntry is the extension-side preset reference (PresetReference, docs/03 §1.4).
type MenuEntry struct {
	FullName   string   `json:"fullName"`
	ShortName  string   `json:"shortName"`
	Folders    []string `json:"folders"`
	InputTypes []string `json:"inputTypes"`
	Enabled    bool     `json:"enabled"`
}

// ShellPaths is what the installer needs to know about the filesystem layout.
type ShellPaths struct {
	Executable      string
	Launcher        string
	RegistryKeyName string // HKCU\Software\FileConverter
}

// Forwarder is the single-instance/coalescing boundary (Worker C's ipc package).
type Forwarder interface {
	// Send hands a second instance's CLIOptions to the running primary.
	Send(ctx context.Context, opts CLIOptions) error
	// OnForwarded registers the primary-side callback; the 150 ms coalescer batches the arrivals
	// into one EnqueueBatch per (preset, window) (docs/03 §6.1).
	OnForwarded(func(CLIOptions))
	Close() error
}

// Clock lets tests freeze the 10-second ETA guard and the auto-exit countdown.
type Clock interface {
	Now() time.Time
}
