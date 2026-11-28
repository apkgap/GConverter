package domain

import (
	"fmt"
	"time"
)

// JobDTO is the one-and-only job shape crossing the Wails boundary. Field set mirrors the
// observable properties of ConversionJob (docs/03 §3.3) plus the derived display data the legacy
// converters computed in XAML (ETA, colors, taskbar aggregation).
type JobDTO struct {
	ID              string     `json:"id"`
	BatchID         string     `json:"batchId"`
	PresetFullName  string     `json:"presetFullName"`
	PresetShortName string     `json:"presetShortName"`
	OutputType      OutputType `json:"outputType"`
	InputPath       string     `json:"inputPath"`
	// OutputPaths is the full generated list; OutputPath is the currently-written slot
	// (ConversionJob.OutputFilePath index semantics, docs/01 §5.2).
	OutputPaths []string        `json:"outputPaths"`
	OutputPath  string          `json:"outputPath"`
	State       ConversionState `json:"state"`
	// UserState is the localized free-text status: "Prepare conversion" | "In queue" |
	// "Read document" | "Read input image" | "Conversion" | "Extraction" | "Done" | "Failed" |
	// "Indexing colors" (docs/03 §3.3 table).
	UserState    string    `json:"userState"`
	Progress     float64   `json:"progress"` // normalized [0,1] — ProgressBar Minimum 0/Maximum 1
	StartTime    time.Time `json:"startTime"`
	ErrorMessage string    `json:"errorMessage"`
	Cancelable   bool      `json:"cancelable"` // parity: false for every Office job
	EtaSeconds   int64     `json:"etaSeconds"` // -1 = no ETA (see § 2.9)
	EtaText      string    `json:"etaText"`    // "~{h:mm:ss}" legacy rendering, "" when none
	Category     string    `json:"inputCategory"`
	Backend      string    `json:"backend"` // "ffmpeg"|"image"|"ico"|"gif"|"office"|"cda"
}

// BatchProgressDTO is the payload of the throttled "jobs:batch-updated" event.
type BatchProgressDTO struct {
	BatchID     string          `json:"batchId"`
	GeneratedAt time.Time       `json:"generatedAt"`
	Jobs        []JobDTO        `json:"jobs"` // only jobs whose snapshot changed since the last flush
	Totals      QueueSummaryDTO `json:"totals"`
}

// QueueSummaryDTO is the payload of "queue:summary" (cheap, always full).
type QueueSummaryDTO struct {
	Total        int     `json:"total"`
	Queued       int     `json:"queued"`
	Running      int     `json:"running"`
	Done         int     `json:"done"`
	Failed       int     `json:"failed"`
	MeanProgress float64 `json:"meanProgress"` // ConversionJobsToProgressValue: sum/count, 0 when empty
	TaskbarState string  `json:"taskbarState"` // "none"|"normal"|"error" — first terminal observation wins
	AllSucceed   bool    `json:"allSucceed"`   // parity of AllConversionsSucceed (docs/01 §5.5)
}

// CLIOptions is the parsed command line, shared between main.go (Worker C) and the launcher.
type CLIOptions struct {
	ShowHelp                 bool     `json:"showHelp"`
	ShowSettings             bool     `json:"showSettings"`
	Verbose                  bool     `json:"verbose"`
	PostInstallInit          bool     `json:"postInstallInit"`
	RegisterShellExtension   string   `json:"registerShellExtension"`
	UnregisterShellExtension string   `json:"unregisterShellExtension"`
	PrintVersion             bool     `json:"printVersion"`
	ConversionPresetName     string   `json:"conversionPresetName"`
	InputFilesListPath       string   `json:"inputFilesListPath"`
	InputFiles               []string `json:"inputFiles"`
	UnknownArgument          string   `json:"unknownArgument"`
}

// EnqueueBatchRequest is what the shell extension / launcher send and what coalescing produces.
type EnqueueBatchRequest struct {
	BatchID    string   `json:"batchId"`
	PresetName string   `json:"presetName"`
	FilePaths  []string `json:"filePaths"`
}

// AppInfoDTO backs GetAppInfo for the Help/About views.
type AppInfoDTO struct {
	Version             string   `json:"version"`
	GoVersion           string   `json:"goVersion"`
	Platform            string   `json:"platform"`
	UserSettingsPath    string   `json:"userSettingsPath"`
	DefaultSettingsPath string   `json:"defaultSettingsPath"`
	DiagnosticsPath     string   `json:"diagnosticsPath"`
	FfmpegPath          string   `json:"ffmpegPath"`
	GhostscriptPath     string   `json:"ghostscriptPath"`
	MiddlewareSource    string   `json:"middlewareSource"` // resolution order actually used, § 7.6
	Locales             []string `json:"locales"`
}

// Job is the engine-side mutable state; JobDTO is its immutable projection. Field names mirror the
// observable ConversionJob properties (docs/03 §3.3) so the port has one vocabulary.
type Job struct {
	ID                 string
	BatchID            string
	Preset             *Preset
	InitialInputPath   string   // ConversionJob.initialInputPath — never mutated
	InputPath          string   // may be renamed to "<stem>_TEMP<ext>", docs/01 §5.2 step 5
	OutputPaths        []string // one slot per produced file; "" until assigned
	CurrentOutputIndex int
	State              ConversionState
	UserState          string
	Progress           float64
	StartTime          time.Time
	ErrorMessage       string
	StateFlags         ConversionFlags
	CancelRequested    bool
	Converter          Converter
	// SlotsAssigned marks "PrepareConversion already ran", which the legacy queue uses to decide
	// whether a job may start (docs/01 §5.5: a job still in Unknown is silently never converted).
	SlotsAssigned bool
}

// OutputPath is the legacy index-clamped accessor (ConversionJob.cs:73-94): empty list -> "",
// negative index -> first slot, past the end -> last slot.
func (j *Job) OutputPath() string {
	if len(j.OutputPaths) == 0 {
		return ""
	}
	if j.CurrentOutputIndex < 0 {
		return j.OutputPaths[0]
	}
	if j.CurrentOutputIndex >= len(j.OutputPaths) {
		return j.OutputPaths[len(j.OutputPaths)-1]
	}
	return j.OutputPaths[j.CurrentOutputIndex]
}

// CanStart is ConversionJob.CanStartConversion (ConversionJob.cs:209-212): the CD flag aggregate
// blocks every other job while set.
func (j *Job) CanStart(aggregate ConversionFlags) bool {
	return aggregate&FlagCdDriveExtraction == 0
}

// EstimatedRemainingSeconds is ConversionJobToEstimatedRemainingDuration.cs:13-45 verbatim:
// empty when progress<=0, when the state is not InProgress, or when fewer than 10 seconds have
// elapsed; otherwise (1-p)*elapsed/p floored to whole seconds.
// Returns (-1, "") when there is nothing to show.
func EstimatedRemainingSeconds(state ConversionState, startTime time.Time, now time.Time, progress float64) (int64, string) {
	if progress <= 0 {
		return -1, ""
	}
	if state == StateUnknown || state == StateReady || state == StateFailed || state == StateDone {
		return -1, ""
	}
	elapsed := now.Sub(startTime)
	if elapsed.Seconds() < 10 {
		return -1, ""
	}
	remaining := (1 - progress) * elapsed.Seconds() / progress
	secs := int64(floor(remaining))
	return secs, "~" + formatGoDuration(secs) // legacy TimeSpan.ToString("g") == h:mm:ss
}

// AggregateProgress is ConversionJobsToProgressValue.cs:22-32 (arithmetic mean, 0 for empty).
func AggregateProgress(progresses []float64) float64 {
	if len(progresses) == 0 {
		return 0
	}
	sum := 0.0
	for _, p := range progresses {
		sum += p
	}
	return sum / float64(len(progresses))
}

// AggregateTaskbarState is ConversionJobsToProgressState.cs:24-40: scan jobs in order, the FIRST
// Failed wins "error", else the first InProgress wins "normal", else "none" (a Done-only queue
// reports none).
func AggregateTaskbarState(states []ConversionState) string {
	for _, s := range states {
		if s == StateFailed {
			return "error"
		}
		if s == StateInProgress {
			return "normal"
		}
	}
	return "none"
}

// AutoExitMessage is MainViewModel.Application_OnApplicationTerminate (MainViewModel.cs:120-143):
// NaN clears, >=2 uses the plural format with the integer part, ==1 the singular, <=0 terminating.
func AutoExitMessage(remaining float64, translate func(key string, args ...any) string) string {
	if isNaN(remaining) {
		return ""
	}
	n := int(remaining)
	switch {
	case n >= 2:
		return translate("ApplicationWillTerminateInMultipleSeconds", n)
	case n == 1:
		return translate("ApplicationWillTerminateInOneSecond")
	default:
		return translate("ApplicationIsTerminating")
	}
}

// floor is math.Floor without importing math into the enum file.
func floor(v float64) float64 {
	if v < 0 && v != float64(int64(v)) {
		return float64(int64(v) - 1)
	}
	return float64(int64(v))
}

// isNaN is the float64 NaN test used by the auto-exit sentinel (Application.xaml.cs:69-77).
func isNaN(v float64) bool { return v != v }

// formatGoDuration renders TimeSpan.ToString("g") for non-negative spans: no leading zero for the
// hours when < 1h ("mm:ss"), otherwise "h:mm:ss"; legacy "g" also prints fractional seconds only
// when non-zero, and our span is already floored to whole seconds, so it never does.
func formatGoDuration(totalSeconds int64) string {
	h := totalSeconds / 3600
	m := (totalSeconds % 3600) / 60
	s := totalSeconds % 60
	if h == 0 {
		return fmt.Sprintf("%d:%02d:%02d", 0, m, s) // "g" prints 0:mm:ss for sub-hour spans
	}
	return fmt.Sprintf("%d:%02d:%02d", h, m, s)
}
