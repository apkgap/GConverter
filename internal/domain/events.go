package domain

import "time"

// Event names are frozen strings; the frontend subscribes with exactly these.
const (
	EventJobsBatchUpdated  = "jobs:batch-updated"
	EventQueueSummary      = "queue:summary"
	EventJobsCompleted     = "jobs:completed"
	EventAutoExitCountdown = "app:auto-exit-countdown"
	EventAppNavigate       = "app:navigate"
	EventDiagnosticsEntry  = "diagnostics:entry"
	EventSettingsChanged   = "settings:changed"
)

// BatchFlushInterval is the coalescer period behind EventJobsBatchUpdated: 80 ms ≈ 12.5 Hz, inside
// the 10–15 Hz contract. Terminal transitions force an immediate flush.
const BatchFlushInterval = 80 * time.Millisecond

// CoalesceWindow is the second-instance merge window (docs/03 §6.1).
const CoalesceWindow = 150 * time.Millisecond

// WindowName values are the legacy Pages.cs:7-11 strings.
type WindowName = string

const (
	WindowHelp        WindowName = "Help"
	WindowMain        WindowName = "Main"
	WindowSettings    WindowName = "Settings"
	WindowDiagnostics WindowName = "Diagnostics"
	WindowUpgrade     WindowName = "Upgrade"
)

// AutoExitCancelled is the Go equivalent of the legacy float.NaN sentinel
// (ApplicationTerminateArgs / Application.CancelAutoExit, docs/03 §2.7/§2.8).
const AutoExitCancelled = -1.0

type CountdownEvent struct {
	RemainingSeconds float64 `json:"remainingSeconds"`
	Cancelled        bool    `json:"cancelled"`
	Text             string  `json:"text"`
}

type NavigateEvent struct {
	Window WindowName `json:"window"`
}

type DiagnosticsEvent struct {
	Thread string `json:"thread"`
	Level  string `json:"level"` // "log" | "error"
	Text   string `json:"text"`
	Code   int    `json:"code,omitempty"`
}

type DiagnosticsTabDTO struct {
	Name    string `json:"name"`
	Content string `json:"content"`
	Path    string `json:"path"`
}

type UpgradeInfoDTO struct {
	Latest    string `json:"latest"`
	Installed string `json:"installed"`
	Available bool   `json:"available"`
	URL       string `json:"url"`
}

type ExtensionDTO struct {
	Name      string `json:"name"`
	Checked   bool   `json:"checked"`
	OfficeApp string `json:"officeApp"` // "" | "Word" | "Excel" | "PowerPoint"
	Error     string `json:"error"`     // legacy ErrorMicrosoft*IsNotAvailable text, "" when Office is present
}

type ExtensionCategoryDTO struct {
	Name       string         `json:"name"`
	Extensions []ExtensionDTO `json:"extensions"`
	Checked    *bool          `json:"checked"` // nil == indeterminate (IsThreeState parity)
}

// Locales returns the 27 shipped culture codes in dropdown order (§ 9): en, th, then the legacy
// codes sorted by canonical code.
func Locales() []string {
	return []string{
		"en", "th",
		"ar-EG", "cs-CZ", "de-DE", "el-GR", "es-ES", "fa-IR", "fr-FR", "he-IL", "hi-IN", "hu-HU",
		"id-ID", "it-IT", "ja-JP", "ko-KR", "pl-PL", "pt-BR", "pt-PT", "ru", "sr-Cyrl", "sr-Latn",
		"sv-SE", "tr-TR", "ur", "vi-VN", "zh-CN", "zh-TW",
	}
}
