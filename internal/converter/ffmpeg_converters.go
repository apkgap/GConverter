package converter

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/apkgap/gconverter/internal/domain"
)

// Every formula in this file is a verbatim port of
// FileConverter/Application/FileConverter/ConversionJobs/ConversionJob_FFMPEG.Converters.cs
// (docs/01 §3.5). The lookup tables are exact-key switches in the legacy: an unmatched value
// THROWS, it never rounds or snaps, so the Go versions return errors carrying the legacy
// exception messages ("Unknown VBR bitrate.", "Unknown Ogg VBR bitrate.", "Unknown Wav
// encoding.", "Unknown H264 encoding speed.") — domain.ErrUnknown* wraps the same texts.

// mp3VBRBitrateTable is MP3VBRBitrateToQualityIndex (Converters.cs:126-162): the ten libmp3lame
// VBR ticks of the UI slider (docs/01 §2.6) mapped to -q:a indexes.
var mp3VBRBitrateTable = []struct {
	bitrate int
	quality int
}{
	{245, 0}, {225, 1}, {190, 2}, {175, 3}, {165, 4},
	{130, 5}, {115, 6}, {100, 7}, {85, 8}, {65, 9},
}

// MP3VBRBitrateToQualityIndex converts an MP3 VBR bitrate (kbit/s) into the libmp3lame -q:a
// index. Unknown bitrates fail with domain.ErrUnknownVBRBitrate ("Unknown VBR bitrate."),
// exactly like the legacy throw.
func MP3VBRBitrateToQualityIndex(bitrate int) (int, error) {
	for _, row := range mp3VBRBitrateTable {
		if row.bitrate == bitrate {
			return row.quality, nil
		}
	}
	return 0, domain.ErrUnknownVBRBitrate
}

// oggVBRBitrateTable is OGGVBRBitrateToQualityIndex (Converters.cs:170-215): thirteen libvorbis
// -qscale:a levels. The parent brief called this function "OGGVorbisBitrateToQualityIndex"; the
// audited legacy identifier (and the Go name) is OGGVBRBitrateToQualityIndex (docs/01 §3.5).
var oggVBRBitrateTable = []struct {
	bitrate int
	quality int
}{
	{500, 10}, {320, 9}, {256, 8}, {224, 7}, {192, 6}, {160, 5}, {128, 4},
	{112, 3}, {96, 2}, {80, 1}, {64, 0}, {48, -1}, {32, -2},
}

// OGGVBRBitrateToQualityIndex converts an Ogg VBR bitrate into the libvorbis quality level.
func OGGVBRBitrateToQualityIndex(bitrate int) (int, error) {
	for _, row := range oggVBRBitrateTable {
		if row.bitrate == bitrate {
			return row.quality, nil
		}
	}
	return 0, domain.ErrUnknownOggVBRBitrate
}

// aacBitrateTable is AACBitrateToQualityIndex (Converters.cs:402-450), the "retro engineered"
// native-AAC -q:a mapping provenanced to Resources/FFMPEG retro engineering.ods (docs/01 §3.5).
// Values are STRINGS because ffmpeg takes fractional -q:a quality numbers.
var aacBitrateTable = []struct {
	bitrate int
	quality string
}{
	{460, "3.9"}, {340, "3"}, {256, "2.2"}, {224, "1.9"}, {192, "1.6"}, {155, "1.3"},
	{128, "1"}, {112, "0.9"}, {96, "0.75"}, {80, "0.6"}, {64, "0.45"}, {48, "0.3"},
	{32, "0.2"}, {16, "0.1"},
}

// AACBitrateToQualityIndex converts an AAC bitrate into the ffmpeg native-encoder quality
// string. Unknown bitrates fail with domain.ErrUnknownVBRBitrate (legacy shares the MP3 throw).
func AACBitrateToQualityIndex(bitrate int) (string, error) {
	for _, row := range aacBitrateTable {
		if row.bitrate == bitrate {
			return row.quality, nil
		}
	}
	return "", domain.ErrUnknownVBRBitrate
}

// MPEG4QualityToQualityIndex is MPEG4QualityToQualityIndex (Converters.cs:262-265): the Avi
// -qscale:v inversion (range 1-31, 1 best).
func MPEG4QualityToQualityIndex(quality int) int { return 31 - quality }

// H264QualityToCRF is H264QualityToCRF (Converters.cs:275-278): Mkv/Mp4 -crf, NVENC -qp and
// AMF -qp_i/-qp_p all derive from 51 − quality.
func H264QualityToCRF(quality int) int { return 51 - quality }

// JPGQualityToQualityIndex is JPGQualityToQualityIndex (Converters.cs:287-290): the legacy ffmpeg
// Jpg template's -q:v value (31 − quality).
func JPGQualityToQualityIndex(quality int) int { return 31 - quality }

// WebmQualityToCRF is WebmQualityToCRF (Converters.cs:459-462): VP9 uses CRF 0-63, quality 63
// flips the template to -lossless 1 BEFORE this function runs (docs/01 §3.6 Webm row).
func WebmQualityToCRF(quality int) int { return 63 - quality }

// OGVTheoraQualityToQualityIndex is the identity mapping of Converters.cs:224-227 — theora
// -qscale:v consumes the 0-10 quality index unchanged. Kept as a named function because the
// legacy calls it by name inside the Ogv template.
func OGVTheoraQualityToQualityIndex(quality int) int { return quality }

// WAVEncodingToCodecArgument maps the Wav EncodingMode to its PCM codec (Converters.cs:235-253);
// anything else throws "Unknown Wav encoding." (domain.ErrUnknownWavEncoding).
func WAVEncodingToCodecArgument(encoding domain.EncodingMode) (string, error) {
	switch encoding {
	case domain.EncWav8:
		return "pcm_s8le", nil
	case domain.EncWav16:
		return "pcm_s16le", nil
	case domain.EncWav24:
		return "pcm_s24le", nil
	case domain.EncWav32:
		return "pcm_s32le", nil
	}
	return "", domain.ErrUnknownWavEncoding
}

// h264PresetTable is H264EncodingSpeedToPreset (Converters.cs:297-330): all nine libx264
// -preset names, in enum order.
var h264PresetTable = []string{"ultrafast", "superfast", "veryfast", "faster", "fast",
	"medium", "slow", "slower", "veryslow"}

// H264EncodingSpeedToPreset converts the video encoding speed to the libx264 -preset value.
func H264EncodingSpeedToPreset(speed domain.VideoEncodingSpeed) (string, error) {
	if speed < 0 || int(speed) >= len(h264PresetTable) {
		return "", errUnknownH264Speed(speed)
	}
	return h264PresetTable[speed], nil
}

// nvenvPresetTable is H264EncodingSpeedToNVENCPreset (Converters.cs:337-366). The legacy groups
// Faster/Fast/Medium all to "p4" — reproduced, not "fixed".
var nvencPresetTable = []string{"p1", "p2", "p3", "p4", "p4", "p4", "p5", "p6", "p7"}

// H264EncodingSpeedToNVENCPreset converts the speed to the h264_nvenc -preset value.
func H264EncodingSpeedToNVENCPreset(speed domain.VideoEncodingSpeed) (string, error) {
	if speed < 0 || int(speed) >= len(nvencPresetTable) {
		return "", errUnknownH264Speed(speed)
	}
	return nvencPresetTable[speed], nil
}

// amfQualityTable is H264EncodingSpeedToAMFQuality (Converters.cs:373-394): the five fast speeds
// map to "speed", Medium/Slow to "balanced", Slower/VerySlow to "quality".
var amfQualityTable = []string{"speed", "speed", "speed", "speed", "speed",
	"balanced", "balanced", "quality", "quality"}

// H264EncodingSpeedToAMFQuality converts the speed to the h264_amf -quality value.
func H264EncodingSpeedToAMFQuality(speed domain.VideoEncodingSpeed) (string, error) {
	if speed < 0 || int(speed) >= len(amfQualityTable) {
		return "", errUnknownH264Speed(speed)
	}
	return amfQualityTable[speed], nil
}

func errUnknownH264Speed(speed domain.VideoEncodingSpeed) error {
	return fmt.Errorf("Unknown H264 encoding speed.: %v", speed)
}

// AvifCRFFromQuality maps the legacy 0..100 ImageQuality slider onto libaom's 0..63 CRF,
// preserving the legacy polarity (higher quality => lower CRF) and reproducing the documented
// endpoints: quality 100 => CRF 0 (visually lossless), quality 0 => CRF 63.
// Formula: crf = round((100 - quality) * 63 / 100), clamped to [0, 63]. (docs/00 §7.3, frozen
// identifier converter.AvifCRFFromQuality; shipped default ImageQuality=50 yields CRF 32.)
func AvifCRFFromQuality(quality int) int {
	crf := int(math.Round(float64(100-quality) * 63.0 / 100.0))
	if crf < 0 {
		return 0
	}
	if crf > 63 {
		return 63
	}
	return crf
}

// formatScale renders a float the way C#'s value.ToString("#.##", InvariantCulture) does inside
// the legacy filter templates: at most two decimals, trailing zeros trimmed, dot separator
// (docs/01 §3.5 scale part).
func formatScale(v float64) string {
	s := strconv.FormatFloat(v, 'f', 2, 64)
	s = strings.TrimRight(s, "0")
	s = strings.TrimRight(s, ".")
	if s == "-0" {
		s = "0"
	}
	return s
}

// floatFromLegacy parses a legacy setting value in invariant culture (the C# side uses
// Convert.ChangeType with NumberFormatInfo.InvariantInfo, docs/01 §2.2). The settings store
// keeps "," as a thousands/decimal artifact only via migration R2/R3 (docs/02 §4.2) which the
// config layer resolves BEFORE values reach the engine, so no comma handling happens here.
func floatFromLegacy(s string) (float64, error) {
	if s == "" {
		return 0, nil
	}
	return strconv.ParseFloat(strings.TrimSpace(s), 64)
}

// intFromLegacy mirrors GetSettingsValue<int> for a missing/blank setting → 0, tolerant of the
// stray spaces the legacy XML sometimes carries.
func intFromLegacy(s string) (int, error) {
	if s == "" {
		return 0, nil
	}
	return strconv.Atoi(strings.TrimSpace(s))
}

// boolFromLegacy mirrors GetSettingsValue<bool> semantics: "True"/"true" → true; missing or any
// other text → false (Enum.Parse would throw for enums but bool goes through
// Convert.ChangeType, which throws too; legacy catalogs only ever ship "True"/"False").
func boolFromLegacy(s string) bool {
	return strings.EqualFold(s, "true")
}
