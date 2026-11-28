package converter

import (
	"fmt"
	"math"

	"github.com/apkgap/gconverter/internal/domain"
)

// FFMpegPass is the Go port of the legacy FFMpegPass struct
// (ConversionJob_FFMPEG.cs:545-564, docs/01 §3.2).
type FFMpegPass struct {
	// Name is shown as UserState while the pass runs; the one-argument constructor seeds
	// "Conversion" (line 560), the two-pass Gif palette pass overrides it with "Indexing colors".
	Name string
	// Arguments is the FULL CLI argument line for one process launch — the legacy template
	// rendered byte-exactly, including the double spaces the legacy interpolation produced where
	// an optional segment (channel args, filter args, custom command) came out empty
	// (docs/01 §3.6 preamble). RunHidden tokenizes it with Argv into the real argv vector.
	Arguments string
	// FileToDelete is the intermediate file removed after ALL passes ("" when none) —
	// for Gif this is the palette PNG (docs/01 §3.3 tail).
	FileToDelete string
}

// NewFFMpegPass is the legacy single-argument constructor (Name "Conversion", FileToDelete "").
func NewFFMpegPass(arguments string) FFMpegPass {
	return FFMpegPass{Name: UserStateConversion, Arguments: arguments, FileToDelete: ""}
}

// NewFFMpegPassNamed is the legacy three-argument constructor.
func NewFFMpegPassNamed(name, arguments, fileToDelete string) FFMpegPass {
	return FFMpegPass{Name: name, Arguments: arguments, FileToDelete: fileToDelete}
}

// baseArgs is the verbatim prefix of every legacy pass template (ConversionJob_FFMPEG.cs:91):
// "-n -progress pipe:1".
const baseArgs = "-n -progress pipe:1"

// MP3MetadataArgs / AACMetadataArgs — verbatim constants (ConversionJob_FFMPEG.cs:106,109).
// MP3 flags exist so Windows shell metadata readers work (jonhall.info id3v2 note in the legacy
// comment); AAC gets ApeV2 tags because native AAC has no standard tag system.
const (
	MP3MetadataArgs = "-id3v2_version 3 -write_id3v1 1"
	AACMetadataArgs = "-write_apetag 1"
)

// FFMpegArgsInput carries everything the argument builders read: the preset (settings dictionary),
// the concrete input/output paths for the CURRENT output slot, the resolved palette path for the
// Gif templates, the global hardware acceleration mode (Settings.HardwareAccelerationMode is read
// by the Mkv/Mp4 pipeline, docs/01 §3.6 Mkv&Mp4 detail), and an optional logger for the legacy
// "Unsupported rotation" line.
type FFMpegArgsInput struct {
	Preset          *domain.Preset
	InputFilePath   string
	OutputFilePath  string
	PaletteFilePath string // Gif only
	HwAccel         domain.HardwareAccelMode
	Logger          domain.Logger // may be nil
}

// BuildFFMpegPasses reproduces FillFFMPEGArgumentsList (ConversionJob_FFMPEG.cs:89-426),
// including its two post-build validations: empty pass list → ErrNoFFMPEGArgs, any empty
// Arguments → ErrInvalidFFMPEGArgs (docs/01 §3.2). Pdf/Avif/None throw the legacy
// NotImplementedException text, surfaced as an error here.
func BuildFFMpegPasses(in FFMpegArgsInput) ([]FFMpegPass, error) {
	if in.Preset == nil {
		return nil, domain.ErrNilPreset
	}

	// Custom-command override is checked FIRST for every FFMPEG type (lines 93-103): when enabled,
	// ALL other settings are ignored and exactly one pass is emitted with the custom string
	// inserted VERBATIM between -i and the output path. It REPLACES the encoder-args segment —
	// nothing is merged (docs/01 §3.6 "Custom-command override"). Reachable types are exactly the
	// ten that seed EnableFFMPEGCustomCommand; the check itself runs before the switch, so a
	// hand-seeded key on any other output type behaves like the legacy (override wins).
	if boolFromLegacy(in.Preset.Settings[domain.SettingEnableFFMPEGCustomCommand]) {
		customCommand := in.Preset.Settings[domain.SettingFFMPEGCustomCommand] // ?? string.Empty parity: missing → ""
		arguments := fmt.Sprintf(`%s -i "%s" %s "%s"`, baseArgs, in.InputFilePath, customCommand, in.OutputFilePath)
		passes := []FFMpegPass{NewFFMpegPass(arguments)}
		return validatePasses(passes)
	}

	var passes []FFMpegPass
	switch in.Preset.OutputType {
	case domain.OutputAac:
		channelArgs := computeAudioChannelArgs(in.Preset)
		bitrate, err := settingInt(in.Preset, domain.SettingAudioBitrate)
		if err != nil {
			return nil, err
		}
		quality, err := AACBitrateToQualityIndex(bitrate)
		if err != nil {
			return nil, err
		}
		encoderArgs := fmt.Sprintf("-c:a aac -q:a %s %s %s", quality, channelArgs, AACMetadataArgs)
		passes = append(passes, NewFFMpegPass(singlePassLine(in, encoderArgs)))

	case domain.OutputAvi:
		videoQuality, err := settingInt(in.Preset, domain.SettingVideoQuality)
		if err != nil {
			return nil, err
		}
		audioBitrate, err := settingInt(in.Preset, domain.SettingAudioBitrate)
		if err != nil {
			return nil, err
		}
		transformArgs := computeTransformArgs(in, domain.HwAccelOff)
		audioArgs := "-an"
		if boolFromLegacy(in.Preset.Settings[domain.SettingEnableAudio]) {
			idx, err := MP3VBRBitrateToQualityIndex(audioBitrate)
			if err != nil {
				return nil, err
			}
			audioArgs = fmt.Sprintf("-c:a libmp3lame -qscale:a %d", idx)
		}
		videoFilteringArgs := encapsulate("-vf", transformArgs)
		encoderArgs := fmt.Sprintf("-c:v mpeg4 -vtag xvid -qscale:v %d %s %s %s",
			MPEG4QualityToQualityIndex(videoQuality), audioArgs, videoFilteringArgs, MP3MetadataArgs)
		passes = append(passes, NewFFMpegPass(singlePassLine(in, encoderArgs)))

	case domain.OutputFlac:
		channelArgs := computeAudioChannelArgs(in.Preset)
		encoderArgs := fmt.Sprintf("-compression_level 12 %s", channelArgs)
		passes = append(passes, NewFFMpegPass(singlePassLine(in, encoderArgs)))

	case domain.OutputGif:
		transformArgs := computeTransformArgs(in, domain.HwAccelOff)
		fps, err := settingInt(in.Preset, domain.SettingVideoFramesPerSecond)
		if err != nil {
			return nil, err
		}
		// fps is ALWAYS appended; the comma appears before it only when a transform already
		// exists (ConversionJob_FFMPEG.cs:176-181), so the filter graph is never empty.
		if transformArgs != "" {
			transformArgs += ","
		}
		transformArgs += fmt.Sprintf("fps=%d", fps)

		encoderArgs := fmt.Sprintf(`-vf "%s,palettegen"`, transformArgs)
		arguments := fmt.Sprintf(`%s -i "%s" %s "%s"`, baseArgs, in.InputFilePath, encoderArgs, in.PaletteFilePath)
		passes = append(passes, NewFFMpegPassNamed(UserStateIndexingColors, arguments, in.PaletteFilePath))

		encoderArgs = fmt.Sprintf(`-i "%s" -lavfi "%s,paletteuse"`, in.PaletteFilePath, transformArgs)
		arguments = fmt.Sprintf(`%s -i "%s" %s "%s"`, baseArgs, in.InputFilePath, encoderArgs, in.OutputFilePath)
		passes = append(passes, NewFFMpegPass(arguments))

	case domain.OutputIco:
		// encoderArgs = empty string: ffmpeg infers ICO muxing from the ".ico" output.
		// The double space before the quoted output is legacy-verbatim (line 199).
		encoderArgs := ""
		passes = append(passes, NewFFMpegPass(singlePassLine(in, encoderArgs)))

	case domain.OutputJpg:
		quality, err := settingInt(in.Preset, domain.SettingImageQuality)
		if err != nil {
			return nil, err
		}
		scaleArgs := imageScaleArgs(in.Preset)
		encoderArgs := fmt.Sprintf("-q:v %d %s", JPGQualityToQualityIndex(quality), scaleArgs)
		passes = append(passes, NewFFMpegPass(singlePassLine(in, encoderArgs)))

	case domain.OutputMp3:
		channelArgs := computeAudioChannelArgs(in.Preset)
		mode, err := settingEncodingMode(in.Preset)
		if err != nil {
			return nil, err
		}
		bitrate, err := settingInt(in.Preset, domain.SettingAudioBitrate)
		if err != nil {
			return nil, err
		}
		encoderArgs := ""
		switch mode {
		case domain.EncMp3VBR:
			idx, err := MP3VBRBitrateToQualityIndex(bitrate)
			if err != nil {
				return nil, err
			}
			encoderArgs = fmt.Sprintf("-codec:a libmp3lame -q:a %d %s %s", idx, channelArgs, MP3MetadataArgs)
		case domain.EncMp3CBR:
			encoderArgs = fmt.Sprintf("-codec:a libmp3lame -b:a %dk %s %s", bitrate, channelArgs, MP3MetadataArgs)
		default:
			// Other modes → empty encoderArgs; the command is STILL built with just the base
			// args (docs/01 §3.6 Mp3 row). Faithful legacy behavior.
		}
		passes = append(passes, NewFFMpegPass(singlePassLine(in, encoderArgs)))

	case domain.OutputMkv, domain.OutputMp4:
		pass, err := buildMkvMp4Pass(in)
		if err != nil {
			return nil, err
		}
		passes = append(passes, pass)

	case domain.OutputOgg:
		channelArgs := computeAudioChannelArgs(in.Preset)
		bitrate, err := settingInt(in.Preset, domain.SettingAudioBitrate)
		if err != nil {
			return nil, err
		}
		idx, err := OGGVBRBitrateToQualityIndex(bitrate)
		if err != nil {
			return nil, err
		}
		encoderArgs := fmt.Sprintf("-vn -codec:a libvorbis -qscale:a %d %s", idx, channelArgs)
		passes = append(passes, NewFFMpegPass(singlePassLine(in, encoderArgs)))

	case domain.OutputOgv:
		videoQuality, err := settingInt(in.Preset, domain.SettingVideoQuality)
		if err != nil {
			return nil, err
		}
		audioBitrate, err := settingInt(in.Preset, domain.SettingAudioBitrate)
		if err != nil {
			return nil, err
		}
		transformArgs := computeTransformArgs(in, domain.HwAccelOff)
		videoFilteringArgs := encapsulate("-vf", transformArgs)
		audioArgs := "-an"
		if boolFromLegacy(in.Preset.Settings[domain.SettingEnableAudio]) {
			idx, err := OGGVBRBitrateToQualityIndex(audioBitrate)
			if err != nil {
				return nil, err
			}
			audioArgs = fmt.Sprintf("-codec:a libvorbis -qscale:a %d", idx)
		}
		encoderArgs := fmt.Sprintf("-codec:v libtheora -qscale:v %d %s %s",
			OGVTheoraQualityToQualityIndex(videoQuality), audioArgs, videoFilteringArgs)
		passes = append(passes, NewFFMpegPass(singlePassLine(in, encoderArgs)))

	case domain.OutputPng:
		scaleArgs := imageScaleArgs(in.Preset)
		encoderArgs := fmt.Sprintf("-compression_level 100 %s", scaleArgs)
		passes = append(passes, NewFFMpegPass(singlePassLine(in, encoderArgs)))

	case domain.OutputWav:
		channelArgs := computeAudioChannelArgs(in.Preset)
		mode, err := settingEncodingMode(in.Preset)
		if err != nil {
			return nil, err
		}
		codec, err := WAVEncodingToCodecArgument(mode)
		if err != nil {
			return nil, err
		}
		encoderArgs := fmt.Sprintf("-acodec %s %s", codec, channelArgs)
		passes = append(passes, NewFFMpegPass(singlePassLine(in, encoderArgs)))

	case domain.OutputWebm:
		videoQuality, err := settingInt(in.Preset, domain.SettingVideoQuality)
		if err != nil {
			return nil, err
		}
		audioQuality, err := settingInt(in.Preset, domain.SettingAudioBitrate)
		if err != nil {
			return nil, err
		}
		encodingArgs := ""
		if videoQuality == 63 {
			// Maximum slider quality becomes lossless (ConversionJob_FFMPEG.cs:381-385).
			encodingArgs = "-lossless 1"
		} else {
			encodingArgs = fmt.Sprintf("-crf %d -b:v 0", WebmQualityToCRF(videoQuality))
		}
		transformArgs := computeTransformArgs(in, domain.HwAccelOff)
		videoFilteringArgs := encapsulate("-vf", transformArgs)
		audioArgs := "-an"
		if boolFromLegacy(in.Preset.Settings[domain.SettingEnableAudio]) {
			idx, err := OGGVBRBitrateToQualityIndex(audioQuality)
			if err != nil {
				return nil, err
			}
			audioArgs = fmt.Sprintf("-c:a libvorbis -qscale:a %d", idx)
		}
		encoderArgs := fmt.Sprintf("-c:v libvpx-vp9 %s %s %s", encodingArgs, audioArgs, videoFilteringArgs)
		passes = append(passes, NewFFMpegPass(singlePassLine(in, encoderArgs)))

	case domain.OutputPdf, domain.OutputAvif, domain.OutputNone:
		return nil, ffmpegNotImplementedOutput(in.Preset.OutputType.String())

	default:
		return nil, ffmpegNotImplementedOutput(in.Preset.OutputType.String())
	}

	return validatePasses(passes)
}

// buildMkvMp4Pass is the shared Mkv/Mp4 case (ConversionJob_FFMPEG.cs:254-303) including the
// three hardware flag sets (docs/01 §3.6 table).
func buildMkvMp4Pass(in FFMpegArgsInput) (FFMpegPass, error) {
	videoQuality, err := settingInt(in.Preset, domain.SettingVideoQuality)
	if err != nil {
		return FFMpegPass{}, err
	}
	speed, err := settingVideoSpeed(in.Preset)
	if err != nil {
		return FFMpegPass{}, err
	}
	audioBitrate, err := settingInt(in.Preset, domain.SettingAudioBitrate)
	if err != nil {
		return FFMpegPass{}, err
	}

	transformArgs := computeTransformArgs(in, in.HwAccel)
	videoFilteringArgs := encapsulate("-vf", transformArgs)

	audioArgs := "-an"
	if boolFromLegacy(in.Preset.Settings[domain.SettingEnableAudio]) {
		quality, err := AACBitrateToQualityIndex(audioBitrate)
		if err != nil {
			return FFMpegPass{}, err
		}
		audioArgs = fmt.Sprintf("-c:a aac -qscale:a %s", quality)
	}

	videoCodec := "libx264"
	presetName, err := H264EncodingSpeedToPreset(speed)
	if err != nil {
		return FFMpegPass{}, err
	}
	videoCodecArgs := fmt.Sprintf("-preset %s -crf %d", presetName, H264QualityToCRF(videoQuality))
	hwAccelArg := ""

	switch in.HwAccel {
	case domain.HwAccelCUDA:
		videoCodec = "h264_nvenc"
		nvencQP := H264QualityToCRF(videoQuality)
		nvencPreset, err := H264EncodingSpeedToNVENCPreset(speed)
		if err != nil {
			return FFMpegPass{}, err
		}
		videoCodecArgs = fmt.Sprintf("-preset %s -rc constqp -qp %d", nvencPreset, nvencQP)
		hwAccelArg = "-hwaccel cuda -hwaccel_output_format cuda"

	case domain.HwAccelAMF:
		// AMF adds NO -hwaccel argument — encoder-side only (docs/01 §3.6 + §6 item 4).
		amfQP := H264QualityToCRF(videoQuality)
		amfBFrameQP := math.Min(51, float64(amfQP+2))
		amfQuality, err := H264EncodingSpeedToAMFQuality(speed)
		if err != nil {
			return FFMpegPass{}, err
		}
		videoCodec = "h264_amf"
		videoCodecArgs = fmt.Sprintf("-usage transcoding -quality %s -qp_i %d -qp_p %d -qp_b %d",
			amfQuality, amfQP, amfQP, int(amfBFrameQP))
	}

	encoderArgs := fmt.Sprintf("-c:v %s %s %s %s", videoCodec, videoCodecArgs, audioArgs, videoFilteringArgs)
	// hwAccelArg sits BEFORE -i in the legacy line; empty → the double space stays (line 298).
	arguments := fmt.Sprintf(`%s %s -i "%s" %s "%s"`, baseArgs, hwAccelArg, in.InputFilePath, encoderArgs, in.OutputFilePath)
	return NewFFMpegPass(arguments), nil
}

// singlePassLine renders the legacy `${baseArgs} -i "{in}" {encoderArgs} "{out}"` interpolation.
func singlePassLine(in FFMpegArgsInput, encoderArgs string) string {
	return fmt.Sprintf(`%s -i "%s" %s "%s"`, baseArgs, in.InputFilePath, encoderArgs, in.OutputFilePath)
}

// validatePasses applies the two structural checks of ConversionJob_FFMPEG.cs:414-425.
func validatePasses(passes []FFMpegPass) ([]FFMpegPass, error) {
	if len(passes) == 0 {
		return nil, domain.ErrNoFFMPEGArgs
	}
	for _, p := range passes {
		if p.Arguments == "" {
			return nil, domain.ErrInvalidFFMPEGArgs
		}
	}
	return passes, nil
}

// encapsulate is Encapsulate(optionName, args) (Converters.cs:12-20): empty args → "",
// otherwise `{optionName} "{args}"` (the filter graph is ONE quoted argv token).
func encapsulate(optionName, args string) string {
	if args == "" {
		return ""
	}
	return fmt.Sprintf(`%s "%s"`, optionName, args)
}

// computeAudioChannelArgs is ComputeAudioChannelArgs (Converters.cs:28-38):
// AudioChannelCount > 0 → "-ac {n}", else "". A missing/blank key reads as 0 (GetSettingsValue
// default) which keeps the input channels.
func computeAudioChannelArgs(preset *domain.Preset) string {
	n, err := settingInt(preset, domain.SettingAudioChannelCount)
	if err != nil {
		// A garbage value threw in C# and failed the job during Initialize; the caller-side
		// settingInt validations in BuildFFMpegPasses re-surface it. Channels: keep input.
		return ""
	}
	if n > 0 {
		return fmt.Sprintf("-ac %d", n)
	}
	return ""
}

// computeTransformArgs is ComputeTransformArgs (Converters.cs:40-118) — scale part, rotation
// part, assembly, yuv420p final touch — in that exact order.
func computeTransformArgs(in FFMpegArgsInput, hwAccel domain.HardwareAccelMode) string {
	preset := in.Preset
	scaleFactor := settingFloat(preset, domain.SettingVideoScale)

	scaleArgs := ""
	if preset.OutputType == domain.OutputMkv || preset.OutputType == domain.OutputMp4 {
		// h264 requires dimensions divisible by 2 — applied EVEN when scaleFactor == 1.
		f := formatScale(float64(scaleFactor))
		if hwAccel == domain.HwAccelCUDA {
			scaleArgs = fmt.Sprintf("scale_cuda=trunc(iw*%s/2)*2:trunc(ih*%s/2)*2:format=yuv420p", f, f)
		} else {
			scaleArgs = fmt.Sprintf("scale=trunc(iw*%s/2)*2:trunc(ih*%s/2)*2", f, f)
		}
	} else if math.Abs(float64(scaleFactor)-1) >= 0.005 {
		f := formatScale(float64(scaleFactor))
		scaleArgs = fmt.Sprintf("scale=iw*%s:ih*%s", f, f)
	}

	angle := settingFloat(preset, domain.SettingVideoRotation)
	rotationArgs := ""
	if math.Abs(float64(angle)-0) >= 0.05 {
		// Transpose codes (Converters.cs:67-71): 0 = 90° CCW + vertical flip, 1 = 90° CW,
		// 2 = 90° CCW, 3 = 90° CW + vertical flip. The app's angle semantics are CCW-positive.
		switch {
		case math.Abs(float64(angle)-90) <= 0.05:
			rotationArgs = "transpose=2"
		case math.Abs(float64(angle)-180) <= 0.05:
			rotationArgs = "vflip,hflip"
		case math.Abs(float64(angle)-270) <= 0.05:
			rotationArgs = "transpose=1"
		default:
			logf(in.Logger, fmt.Sprintf("Unsupported rotation: %s°", formatScale(float64(angle))))
		}
	}

	transformArgs := scaleArgs
	if rotationArgs != "" {
		if transformArgs != "" {
			transformArgs += ","
		}
		transformArgs += rotationArgs
	}

	// yuv420p for H.264 in MP4/MKV for broad player compatibility; CUDA excluded because
	// scale_cuda already set format=yuv420p (Converters.cs:107-115).
	if hwAccel != domain.HwAccelCUDA && (preset.OutputType == domain.OutputMkv || preset.OutputType == domain.OutputMp4) {
		if transformArgs != "" {
			transformArgs += ","
		}
		transformArgs += "format=yuv420p"
	}
	return transformArgs
}

// imageScaleArgs renders the Jpg/Png template scale segment
// (`-vf scale=iw*{f}:ih*{f}` iff |ImageScale−1| ≥ 0.005, else empty — ConversionJob_FFMPEG.cs
// lines 210-215 / 344-349).
func imageScaleArgs(preset *domain.Preset) string {
	scale := settingFloat(preset, domain.SettingImageScale)
	if math.Abs(float64(scale)-1) >= 0.005 {
		f := formatScale(float64(scale))
		return fmt.Sprintf("-vf scale=iw*%s:ih*%s", f, f)
	}
	return ""
}

// ---- legacy GetSettingsValue<T> semantics over the flat string dictionary (docs/01 §2.2) ----

func settingInt(preset *domain.Preset, key string) (int, error) {
	return intFromLegacy(preset.Settings[key])
}

func settingFloat(preset *domain.Preset, key string) float32 {
	// GetSettingsValue<float>: missing → default(float) = 0; a garbage value threw in C# —
	// treat it as 0 here, callers of float settings only compare against tolerances (a corrupt
	// catalog is Worker A's validation problem, docs/02 §4).
	v, err := floatFromLegacy(preset.Settings[key])
	if err != nil {
		return 0
	}
	return float32(v)
}

func settingEncodingMode(preset *domain.Preset) (domain.EncodingMode, error) {
	raw, ok := preset.Settings[domain.SettingAudioEncodingMode]
	if !ok || raw == "" {
		return domain.EncWav8, nil // default(T) parity for the missing key (C# null → default)
	}
	var m domain.EncodingMode
	if err := m.UnmarshalText([]byte(raw)); err != nil {
		return m, fmt.Errorf("unknown EncodingMode %q", raw) // case-sensitive Enum.Parse failure
	}
	return m, nil
}

func settingVideoSpeed(preset *domain.Preset) (domain.VideoEncodingSpeed, error) {
	raw, ok := preset.Settings[domain.SettingVideoEncodingSpeed]
	if !ok || raw == "" {
		// GetSettingsValue<VideoEncodingSpeed>: missing → default = 0 = UltraFast (NOT the
		// String() fallback "Medium" — C# default(enum) is the zero member; legacy quirk kept).
		return domain.SpeedUltraFast, nil
	}
	var s domain.VideoEncodingSpeed
	if err := s.UnmarshalText([]byte(raw)); err != nil {
		return s, fmt.Errorf("unknown VideoEncodingSpeed %q", raw)
	}
	return s, nil
}

// logf writes through the optional diagnostics logger (nil-safe: unit tests of the pure builders
// never need a logger).
func logf(l domain.Logger, format string, args ...any) {
	if l == nil {
		return
	}
	l.Log(format, args...)
}
