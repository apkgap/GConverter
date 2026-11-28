package domain

import (
	"errors"
	"fmt"
)

// Exit codes. Legacy provenance: every Debug.LogError(errorCode: 0xNN, message) literal in
// Application/FileConverter/Application.xaml.cs plus Helpers.cs:136,168 (full table: docs/03 §2.3).
// 0x06–0x0A are unallocated and MUST NOT be invented.
const (
	ExitOK = 0

	ExitConversionPresetMissingValue = 0x01 // Application.xaml.cs:326
	ExitInputFilesMissingValue       = 0x02 // Application.xaml.cs:338
	ExitUnknownPreset                = 0x02 // Application.xaml.cs:412 — SAME code, intentional
	ExitInputFilesListUnreadable     = 0x03 // Application.xaml.cs:357
	ExitSettingsUnloadable           = 0x04 // Application.xaml.cs:391
	ExitShellRegAsmFailed            = 0x05 // Helpers.cs:136, 168
	ExitRegisterMissingValue         = 0x0B // Application.xaml.cs:278
	ExitRegisterFailed               = 0x0C // Application.xaml.cs:287
	ExitUnregisterMissingValue       = 0x0D // Application.xaml.cs:298
	ExitUnregisterFailed             = 0x0E // Application.xaml.cs:307
	ExitPostInstallInitFailed        = 0x0F // Application.xaml.cs:268

	// New in the Go port (deliberate improvement, docs/03 §6.2: unknown flags must exit non-zero
	// instead of the legacy silent no-exit path at Application.xaml.cs:372-374):
	ExitUnknownArgument = 0x10
)

// ErrorText renders the legacy console/dialog text: "{message} (code 0x{CODE})" with the hex
// letters UPPERCASE, exactly like $"{message} (code 0x{errorCode:X})" (Diagnostics/Debug.cs:94) — so 0x0B
// prints as "(code 0xB)".
func ErrorText(message string, code int) string {
	return fmt.Sprintf("%s (code 0x%X)", message, code)
}

// Errors returned across package boundaries. Messages are the legacy literals, verbatim, because
// they surface in the UI and in diagnostics files.
var (
	ErrNilPreset               = errors.New("The conversion preset must be valid.")  // ConversionJob.cs:216-219
	ErrInvalidStateStart       = errors.New("Invalid conversion state.")             // ConversionJob.cs:330-333
	ErrEmptySettingKey         = errors.New("settingsKey must not be null or empty") // ConversionPreset.cs:329-332
	ErrMissingDefaultSettings  = errors.New("Missing default settings for type")     // + " " + type (551-552)
	ErrUnknownVBRBitrate       = errors.New("Unknown VBR bitrate.")                  // Converters.cs:161, 449
	ErrUnknownOggVBRBitrate    = errors.New("Unknown Ogg VBR bitrate.")              // Converters.cs:214
	ErrUnknownWavEncoding      = errors.New("Unknown Wav encoding.")                 // Converters.cs:252
	ErrUnknownVideoSpeed       = errors.New("Unknown H264 encoding speed.")          // Converters.cs:329, 365, 393
	ErrNoFFMPEGArgs            = errors.New("No ffmpeg arguments generated.")        // ConversionJob_FFMPEG.cs:414-417
	ErrInvalidFFMPEGArgs       = errors.New("Invalid ffmpeg process arguments.")     // ConversionJob_FFMPEG.cs:419-425
	ErrUnsupportedOutputFormat = errors.New("Unsupported output format")             // + " '<X>'." — ImageMagick 244
	ErrInvalidInputPathArg     = errors.New("Invalid input file path (argument 0).") // PathHelpers.cs:144-147
)
