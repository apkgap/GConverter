package engine

import (
	"github.com/apkgap/gconverter/internal/converter"
	"github.com/apkgap/gconverter/internal/domain"
)

// Emitter is the minimal event sink Worker C adapts to Wails
// (`runtime.EventsEmit(ctx, event, payload)`). Events fire on the engine's goroutines; the
// adapter must be goroutine-safe (Wails' is).
type Emitter interface {
	Emit(event string, payload any)
}

// ConverterSource is the converter-layer seam: the §1.7 factory plus the progress store the
// batcher polls. *converter.Registry satisfies it; tests inject a fake.
type ConverterSource interface {
	ConverterFor(preset *domain.Preset, inputPath string) (domain.Converter, error)
	Snapshot(jobID string) (converter.ProgressRecord, bool)
	ClearProgress(jobID string)
}

// Options wires the engine to the other contracts. Only Settings, Template and Converters are
// required; nil-able seams degrade silently exactly where the legacy had hard dependencies
// (logger, clipboard, emitter are optional surfaces).
type Options struct {
	// Settings returns the LIVE settings snapshot (pool size, clipboard flag, preset catalog).
	Settings func() *domain.Settings
	// Template is Worker A's path-safety engine (docs/00 §4 TemplateAPI).
	Template domain.TemplateAPI
	// Converters is the converter registry (ConverterFor + progress store).
	Converters ConverterSource
	// Emitter publishes jobs:batch-updated / queue:summary / jobs:completed.
	Emitter Emitter
	// Clipboard writes the CF_HDROP drop list after a successful drain when
	// Settings.CopyFilesInClipboardAfterConversion is true (docs/01 §5.5 item 3).
	Clipboard domain.ClipboardAPI
	// Logger may be nil.
	Logger domain.Logger
	// ArchiveFolderName resolves the localized "Conversion Archives" name source (docs/01 §5.4
	// step 2 — the legacy reads Properties.Resources.ConversionArchives, which is NOT
	// serialized). nil → English default.
	ArchiveFolderName func() string
	// Clock may be nil (real time).
	Clock domain.Clock
	// BatchFanDisabled turns the B1 batch fan off entirely (every job keeps the classic
	// one-process-per-file path). Used by tests and available as the GCONVERTER_NO_BATCH_FAN=1
	// escape hatch; default (false) = batching active for batchable converters.
	BatchFanDisabled bool
	// BatchMaxFiles caps jobs per batch group (0 = converter.MaxBatchFiles = 25; 1 disables
	// grouping). The converter additionally splits chunks to stay under the command-length cap.
	BatchMaxFiles int
	// GCBoostLargeBatches enables the B2 runtime tuning: while >= GCBoostThreshold non-terminal
	// jobs are queued, debug.SetGCPercent(GCBoostPercent); the boost is reverted when the queue
	// drains. Zero value = enabled with the documented defaults.
	GCBoostDisabled bool
}

// DefaultArchiveFolderName is the English resource text ("Conversion Archives",
// Resources.resx:439-441).
const DefaultArchiveFolderName = "Conversion Archives"

// InvalidConversionPresetMessage is the legacy CLI text for an unknown preset name,
// "Invalid conversion preset '{name}'." (Application.xaml.cs:412, exit 0x02). EnqueueBatch
// returns it as the batch error; Worker C maps it to the exit code.
func InvalidConversionPresetMessage(name string) string {
	return "Invalid conversion preset '" + name + "'."
}
