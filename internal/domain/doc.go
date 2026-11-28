// Package domain holds the pure data contract of GConverter (the Go port of File Converter 2.2.0): enums that keep the
// legacy C# wire names, the XML v4 settings model, the DTOs crossing the Wails boundary, the event
// names and payloads, and the interfaces that decouple the four Phase-2 workers from each other.
//
// It imports nothing from this module. Legacy provenance:
//
//	Application/FileConverter/OutputType.cs, InputPostConversionAction.cs,
//	ConversionJobs/ConversionState.cs, ConversionJobs/ConversionFlags.cs,
//	ConversionJobs/VideoEncodingSpeed.cs, Controls/EncodingMode.cs,
//	ConversionPreset/ConversionPreset.cs, Settings.cs, Helpers.cs, Services/IConversionService.cs.
//
// Behavioural specs live in docs/01_COMPRESSION_ENGINE.md, docs/02_PRESETS_AND_FILES.md and
// docs/03_QUEUE_AND_SYSTEM_CONTRACT.md.
package domain
