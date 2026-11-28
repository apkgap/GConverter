package domain

import (
	"fmt"
	"strings"
)

// OutputType mirrors FileConverter.OutputType (OutputType.cs:5-26) with its declaration order
// intact: the XML attribute stores the NAME, and the Go text codec below is case-sensitive to keep
// parity with Enum.Parse (ConversionPreset.cs:379-382, docs/01 §2.2).
type OutputType int

const (
	OutputNone OutputType = iota // 7
	OutputAac                    // 9
	OutputAvi                    // 10
	OutputAvif                   // 11
	OutputFlac                   // 12
	OutputGif                    // 13
	OutputIco                    // 14
	OutputJpg                    // 15
	OutputMkv                    // 16
	OutputMp3                    // 17
	OutputMp4                    // 18
	OutputOgg                    // 19
	OutputOgv                    // 20
	OutputPdf                    // 21
	OutputPng                    // 22
	OutputWav                    // 23
	OutputWebm                   // 24
	OutputWebp                   // 25
)

// outputTypeNames is indexable by OutputType and is the single source of truth for the wire name,
// the produced file extension and the ffmpeg/magick format string.
var outputTypeNames = [...]string{
	OutputNone: "None",
	OutputAac:  "Aac",
	OutputAvi:  "Avi",
	OutputAvif: "Avif",
	OutputFlac: "Flac",
	OutputGif:  "Gif",
	OutputIco:  "Ico",
	OutputJpg:  "Jpg",
	OutputMkv:  "Mkv",
	OutputMp3:  "Mp3",
	OutputMp4:  "Mp4",
	OutputOgg:  "Ogg",
	OutputOgv:  "Ogv",
	OutputPdf:  "Pdf",
	OutputPng:  "Png",
	OutputWav:  "Wav",
	OutputWebm: "Webm",
	OutputWebp: "Webp",
}

func (o OutputType) String() string {
	if o < 0 || int(o) >= len(outputTypeNames) {
		return "None"
	}
	return outputTypeNames[o]
}

// FileExtension reproduces outputType.ToString().ToLowerInvariant()
// (PathHelpers.cs:151, docs/01 §1.1) — "Mp4" -> "mp4", "Jpg" -> "jpg".
func (o OutputType) FileExtension() string { return strings.ToLower(o.String()) }

func (o OutputType) MarshalText() ([]byte, error) { return []byte(o.String()), nil }

func (o *OutputType) UnmarshalText(text []byte) error {
	s := string(text)
	for i, name := range outputTypeNames {
		if name == s {
			*o = OutputType(i)
			return nil
		}
	}
	return fmt.Errorf("unknown OutputType %q", s) // parity: case-sensitive Enum.Parse failure
}

// OutputTypes returns the 17 real output types in declaration order, excluding OutputNone —
// the list the Settings UI dropdown binds (SettingsViewModel.cs:75-90, docs/03 §4.3).
func OutputTypes() []OutputType {
	out := make([]OutputType, 0, len(outputTypeNames)-1)
	for i := 1; i < len(outputTypeNames); i++ {
		out = append(out, OutputType(i))
	}
	return out
}

// ConversionState mirrors ConversionJobs/ConversionState.cs:5-13.
type ConversionState int

const (
	StateUnknown    ConversionState = iota // 7
	StateReady                             // 9
	StateInProgress                        // 10
	StateDone                              // 11
	StateFailed                            // 12
)

var stateNames = [...]string{StateUnknown: "Unknown", StateReady: "Ready",
	StateInProgress: "InProgress", StateDone: "Done", StateFailed: "Failed"}

func (s ConversionState) String() string {
	if s < 0 || int(s) >= len(stateNames) {
		return "Unknown"
	}
	return stateNames[s]
}

func (s ConversionState) MarshalText() ([]byte, error) { return []byte(s.String()), nil }

func (s *ConversionState) UnmarshalText(text []byte) error {
	for i, n := range stateNames {
		if n == string(text) {
			*s = ConversionState(i)
			return nil
		}
	}
	return fmt.Errorf("unknown ConversionState %q", string(text))
}

// Terminal reports the states that let the queue consider a job finished
// (ConversionService.cs:84 — anything not Ready and not InProgress, docs/01 §5.5).
func (s ConversionState) Terminal() bool {
	return s == StateDone || s == StateFailed || s == StateUnknown
}

// InputPostConversionAction mirrors InputPostConversionAction.cs:5-11.
type InputPostConversionAction int

const (
	PostActionNone                InputPostConversionAction = iota // 7
	PostActionMoveInArchiveFolder                                  // 8
	PostActionDelete                                               // 9
)

var postActionNames = [...]string{
	PostActionNone:                "None",
	PostActionMoveInArchiveFolder: "MoveInArchiveFolder",
	PostActionDelete:              "Delete",
}

func (a InputPostConversionAction) String() string {
	if a < 0 || int(a) >= len(postActionNames) {
		return "None"
	}
	return postActionNames[a]
}

func (a InputPostConversionAction) MarshalText() ([]byte, error) { return []byte(a.String()), nil }

func (a *InputPostConversionAction) UnmarshalText(text []byte) error {
	for i, n := range postActionNames {
		if n == string(text) {
			*a = InputPostConversionAction(i)
			return nil
		}
	}
	return fmt.Errorf("unknown InputPostConversionAction %q", string(text))
}

// ConversionFlags mirrors ConversionJobs/ConversionFlags.cs:7-13 ([Flags] None=0x00,
// CdDriveExtraction=0x01). The queue ORs the flags of all InProgress jobs and blocks every other
// start while CdDriveExtraction is set (docs/01 §5.5): it is flag aggregation, NOT a kernel mutex.
type ConversionFlags uint32

const (
	FlagNone              ConversionFlags = 0x00
	FlagCdDriveExtraction ConversionFlags = 0x01
)

// HardwareAccelMode mirrors Helpers.HardwareAccelerationMode (Helpers.cs:355-360) — three members
// only. The four extra resource keys D3D11/DXVA2/OpenCL/Vulkan have no enum member and no code path
// (docs/03 §4.3, §5.2): they are pruned from the Go catalog, see § 9.
type HardwareAccelMode int

const (
	HwAccelOff  HardwareAccelMode = iota // 357
	HwAccelCUDA                          // 358
	HwAccelAMF                           // 359
)

var hwAccelNames = [...]string{HwAccelOff: "Off", HwAccelCUDA: "CUDA", HwAccelAMF: "AMF"}

func (h HardwareAccelMode) String() string {
	if h < 0 || int(h) >= len(hwAccelNames) {
		return "Off"
	}
	return hwAccelNames[h]
}

func (h HardwareAccelMode) MarshalText() ([]byte, error) { return []byte(h.String()), nil }

func (h *HardwareAccelMode) UnmarshalText(text []byte) error {
	for i, n := range hwAccelNames {
		if n == string(text) {
			*h = HardwareAccelMode(i)
			return nil
		}
	}
	return fmt.Errorf("unknown HardwareAccelerationMode %q", string(text))
}

// EncodingMode mirrors Controls/EncodingMode.cs:5-18. OggVBR/AacVBR exist for the UI slider tag
// only; the ffmpeg audio paths never branch on them (docs/01 §2.6).
type EncodingMode int

const (
	EncWav8   EncodingMode = iota // 7
	EncWav16                      // 8
	EncWav24                      // 9
	EncWav32                      // 10
	EncMp3VBR                     // 12
	EncMp3CBR                     // 13
	EncOggVBR                     // 15
	EncAacVBR                     // 17
)

var encodingModeNames = [...]string{EncWav8: "Wav8", EncWav16: "Wav16", EncWav24: "Wav24",
	EncWav32: "Wav32", EncMp3VBR: "Mp3VBR", EncMp3CBR: "Mp3CBR",
	EncOggVBR: "OggVBR", EncAacVBR: "AacVBR"}

func (e EncodingMode) String() string {
	if e < 0 || int(e) >= len(encodingModeNames) {
		return "Mp3VBR"
	}
	return encodingModeNames[e]
}

func (e EncodingMode) MarshalText() ([]byte, error) { return []byte(e.String()), nil }

func (e *EncodingMode) UnmarshalText(text []byte) error {
	for i, n := range encodingModeNames {
		if n == string(text) {
			*e = EncodingMode(i)
			return nil
		}
	}
	return fmt.Errorf("unknown EncodingMode %q", string(text))
}

// VideoEncodingSpeed mirrors ConversionJobs/VideoEncodingSpeed.cs:5-16 (9 members, order matters —
// it is the UI combo order, docs/03 §4.4).
type VideoEncodingSpeed int

const (
	SpeedUltraFast VideoEncodingSpeed = iota // 7
	SpeedSuperFast                           // 8
	SpeedVeryFast                            // 9
	SpeedFaster                              // 10
	SpeedFast                                // 11
	SpeedMedium                              // 12
	SpeedSlow                                // 13
	SpeedSlower                              // 14
	SpeedVerySlow                            // 15
)

var videoSpeedNames = [...]string{SpeedUltraFast: "UltraFast", SpeedSuperFast: "SuperFast",
	SpeedVeryFast: "VeryFast", SpeedFaster: "Faster", SpeedFast: "Fast", SpeedMedium: "Medium",
	SpeedSlow: "Slow", SpeedSlower: "Slower", SpeedVerySlow: "VerySlow"}

func (v VideoEncodingSpeed) String() string {
	if v < 0 || int(v) >= len(videoSpeedNames) {
		return "Medium"
	}
	return videoSpeedNames[v]
}

func (v VideoEncodingSpeed) MarshalText() ([]byte, error) { return []byte(v.String()), nil }

func (v *VideoEncodingSpeed) UnmarshalText(text []byte) error {
	for i, n := range videoSpeedNames {
		if n == string(text) {
			*v = VideoEncodingSpeed(i)
			return nil
		}
	}
	return fmt.Errorf("unknown VideoEncodingSpeed %q", string(text))
}

// LegacyVideoSpeedLabels are the four spaced spellings that survive in v1/v2 settings files and
// that migration rule R1 rewrites (SettingsService.Migration.cs:35-52, docs/02 §4.2).
var LegacyVideoSpeedLabels = map[string]VideoEncodingSpeed{
	"Ultra Fast": SpeedUltraFast,
	"Super Fast": SpeedSuperFast,
	"Very Fast":  SpeedVeryFast,
	"Very Slow":  SpeedVerySlow,
}

// stringsToLower is strings.ToLower (invariant, matching ToLowerInvariant on the ASCII paths that
// extensions take).
func stringsToLower(s string) string { return strings.ToLower(s) }
