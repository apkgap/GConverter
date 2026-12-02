package domain

// PresetSettings is the flat string dictionary behind <Settings Key="X" Value="Y" /> elements.
// Values are
// ALWAYS strings in the XML and in memory (ConversionPreset.cs:179-221 + ConversionSettings.cs:7-9);
// typed access happens through the getters below, mirroring GetSettingsValue<T>
// (ConversionPreset.cs:354-385): missing bool=false, missing int=0, missing float=0, enums parsed
// case-sensitively, numbers in invariant culture.
type PresetSettings map[string]string

// Preset mirrors FileConverter.ConversionPreset. XML tags reproduce the C# XmlSerializer shape:
// attributes Name/OutputType/IsDefaultSettings, then repeated InputTypes elements, then
// InputPostConversionAction, then repeated Settings elements, then OutputFileNameTemplate.
// Reading is order-insensitive; writing follows this struct order (docs/02 §2.2/§2.3).
//
// There is NO IsExternalPreset attribute in v2.2.0 (zero occurrences in the legacy source) — the
// only flag is IsDefaultSettings (ConversionPreset.cs:137-142).
type Preset struct {
	compressPDF               bool
	FullName                  string                    `xml:"Name,attr"                   json:"fullName"`
	OutputType                OutputType                `xml:"OutputType,attr"             json:"outputType"`
	IsDefaultSettings         bool                      `xml:"IsDefaultSettings,attr"      json:"isDefaultSettings"`
	InputTypes                []string                  `xml:"InputTypes,omitempty"        json:"inputTypes"`
	InputPostConversionAction InputPostConversionAction `xml:"InputPostConversionAction"   json:"inputPostConversionAction"`
	Settings                  PresetSettings            `xml:"Settings"                    json:"settings"`
	OutputFileNameTemplate    string                    `xml:"OutputFileNameTemplate"      json:"outputFileNameTemplate"`

	// ParentFoldersNames / ShortName are derived from FullName by splitting on '/'
	// (ConversionPreset.cs:68-102) and are never serialized.
	ParentFoldersNames []string `xml:"-" json:"parentFoldersNames"`
	ShortName          string   `xml:"-" json:"shortName"`
}

func (p *Preset) CompressesPDF() bool { return p.compressPDF }

// NewPreset builds a code-side preset the way the chained jobs do: ShortName + OutputType +
// input types, template "(p)(f)", and the per-type defaults seeded (ConversionPreset.cs:31-40).
func NewPreset(shortName string, outputType OutputType, inputTypes ...string) *Preset {
	p := &Preset{
		FullName:                  shortName,
		OutputType:                outputType,
		ShortName:                 shortName,
		InputTypes:                append([]string(nil), inputTypes...),
		InputPostConversionAction: PostActionNone,
		OutputFileNameTemplate:    DefaultOutputFileNameTemplate,
		Settings:                  DefaultSettings(outputType),
	}
	p.coerceInputTypes()
	return p
}

// CloneForChain reproduces the copy constructor (ConversionPreset.cs:42-66) used by the Office
// chained preset "Pdf to image": folder path, output type (defaults re-seeded), source input types
// plus the additions, the source template, and every source key/value filtered by relevance.
func (p *Preset) CloneForChain(shortName string, additionalInputTypes ...string) *Preset {
	out := NewPreset(shortName, p.OutputType)
	out.ParentFoldersNames = append([]string(nil), p.ParentFoldersNames...)
	out.FullName = shortName
	if len(out.ParentFoldersNames) > 0 {
		out.FullName = joinFullName(out.ParentFoldersNames, shortName)
	}
	types := append([]string(nil), p.InputTypes...)
	out.InputTypes = append(types, additionalInputTypes...)
	out.OutputFileNameTemplate = p.OutputFileNameTemplate
	out.InputPostConversionAction = p.InputPostConversionAction
	out.Settings = DefaultSettings(p.OutputType)
	for k, v := range p.Settings {
		if _, ok := out.Settings[k]; ok { // SetSettingsValue drops irrelevant keys (339-342)
			out.Settings[k] = v
		}
	}
	out.coerceInputTypes()
	return out
}

func joinFullName(folders []string, shortName string) string {
	s := ""
	for _, f := range folders {
		s += f + "/"
	}
	return s + shortName
}

// SplitFullName is the FullName setter of ConversionPreset.cs:87-101: split on '/', last segment is
// ShortName, the rest are ParentFoldersNames. A trailing '/' therefore yields an empty ShortName.
func (p *Preset) SplitFullName() {
	parts := splitOnSlash(p.FullName)
	p.ShortName = parts[len(parts)-1]
	p.ParentFoldersNames = parts[:len(parts)-1]
}

func splitOnSlash(s string) []string {
	out := []string{}
	cur := ""
	for _, r := range s {
		if r == '/' {
			out = append(out, cur)
			cur = ""
			continue
		}
		cur += string(r)
	}
	return append(out, cur)
}

// IsRelevantSetting == "this output type seeds that key" (ConversionPreset.cs:387-390).
func (p *Preset) IsRelevantSetting(key string) bool {
	_, ok := p.Settings[key]
	return ok
}

// SetSetting mirrors ConversionPreset.SetSettingsValue (327-352): an empty key or a nil value is an
// error, an irrelevant key is silently ignored, otherwise add-or-overwrite.
func (p *Preset) SetSetting(key string, value string) error {
	if key == "" {
		return ErrEmptySettingKey
	}
	if _, ok := p.Settings[key]; !ok {
		return nil // silently dropped, exactly like the legacy engine
	}
	p.Settings[key] = value
	return nil
}

// Clean prunes keys that became irrelevant after an output-type change (ConversionPreset.cs:275-291).
// Settings.Clean() runs it over every preset on EVERY save (Settings.cs:32-38 + SettingsService.cs:193).
func (p *Preset) Clean() {
	for k := range p.Settings {
		if _, ok := defaultSettingsFor(p.OutputType)[k]; !ok {
			delete(p.Settings, k)
		}
	}
}

// coerceInputTypes drops extensions whose category is incompatible with OutputType
// (ConversionPreset.cs:392-409).
func (p *Preset) coerceInputTypes() {
	kept := p.InputTypes[:0]
	for _, e := range p.InputTypes {
		if IsCategoryCompatibleWithOutputType(p.OutputType, CategoryOf(e)) {
			kept = append(kept, e)
		}
	}
	p.InputTypes = kept
}

// LowercaseInputTypes reproduces both the InputTypes setter (144-162) and
// OnDeserializationComplete (293-301).
func (p *Preset) LowercaseInputTypes() {
	for i, e := range p.InputTypes {
		p.InputTypes[i] = stringsToLower(e)
	}
	p.coerceInputTypes()
}

// DefaultSettings returns the exact dictionary InitializeDefaultSettings seeds for an output type
// (ConversionPreset/ConversionPreset.cs:411-556). Values are strings. Ico and Pdf seed NOTHING;
// OutputNone panics with an error, because the legacy code throws
// "Missing default settings for type None" (551-552).
//
// The two AudioEncodingMode seeds use force:true; every other seed is first-write-wins, and because
// settings.Clear() runs at 413 first, force only matters for ordering (docs/02 §2.4).
func DefaultSettings(o OutputType) PresetSettings { return cloneSettings(defaultSettingsFor(o)) }

func defaultSettingsFor(o OutputType) PresetSettings {
	switch o {
	case OutputAac:
		return PresetSettings{SettingAudioBitrate: "128", SettingAudioChannelCount: "0",
			SettingEnableFFMPEGCustomCommand: "False", SettingFFMPEGCustomCommand: ""}
	case OutputFlac:
		return PresetSettings{SettingAudioChannelCount: "0",
			SettingEnableFFMPEGCustomCommand: "False", SettingFFMPEGCustomCommand: ""}
	case OutputOgg:
		return PresetSettings{SettingAudioBitrate: "160", SettingAudioChannelCount: "0",
			SettingEnableFFMPEGCustomCommand: "False", SettingFFMPEGCustomCommand: ""}
	case OutputMp3:
		return PresetSettings{SettingAudioEncodingMode: EncMp3VBR.String(), SettingAudioBitrate: "190",
			SettingAudioChannelCount: "0", SettingEnableFFMPEGCustomCommand: "False",
			SettingFFMPEGCustomCommand: ""}
	case OutputWav:
		return PresetSettings{SettingAudioEncodingMode: EncWav16.String(), SettingAudioChannelCount: "0",
			SettingEnableFFMPEGCustomCommand: "False", SettingFFMPEGCustomCommand: ""}
	case OutputAvi:
		return PresetSettings{SettingEnableAudio: "True", SettingVideoQuality: "20",
			SettingVideoScale: "1", SettingVideoRotation: "0", SettingAudioBitrate: "190",
			SettingEnableFFMPEGCustomCommand: "False", SettingFFMPEGCustomCommand: ""}
	case OutputMkv, OutputMp4:
		return PresetSettings{SettingEnableAudio: "True", SettingVideoQuality: "28",
			SettingVideoEncodingSpeed: SpeedMedium.String(), SettingVideoScale: "1",
			SettingVideoRotation: "0", SettingAudioBitrate: "128",
			SettingEnableFFMPEGCustomCommand: "False", SettingFFMPEGCustomCommand: ""}
	case OutputOgv:
		return PresetSettings{SettingEnableAudio: "True", SettingVideoQuality: "7",
			SettingVideoScale: "1", SettingVideoRotation: "0", SettingAudioBitrate: "160",
			SettingEnableFFMPEGCustomCommand: "False", SettingFFMPEGCustomCommand: ""}
	case OutputWebm:
		return PresetSettings{SettingEnableAudio: "True", SettingAudioBitrate: "160",
			SettingVideoQuality: "40", SettingVideoScale: "1", SettingVideoRotation: "0",
			SettingEnableFFMPEGCustomCommand: "False", SettingFFMPEGCustomCommand: ""}
	case OutputAvif:
		return PresetSettings{SettingImageQuality: "50", SettingImageScale: "1",
			SettingImageRotation: "0", SettingImageClampSizePowerOf2: "False",
			SettingImageMaximumSize: "0"}
	case OutputGif:
		return PresetSettings{SettingVideoScale: "1", SettingVideoRotation: "0",
			SettingVideoFramesPerSecond: "15"}
	case OutputPng:
		return PresetSettings{SettingImageScale: "1", SettingImageRotation: "0",
			SettingImageClampSizePowerOf2: "False", SettingImageMaximumSize: "0"}
	case OutputJpg:
		return PresetSettings{SettingImageQuality: "90", SettingImageScale: "1",
			SettingImageRotation: "0", SettingImageClampSizePowerOf2: "False",
			SettingImageMaximumSize: "0"}
	case OutputWebp:
		return PresetSettings{SettingImageQuality: "40", SettingImageScale: "1",
			SettingImageRotation: "0", SettingImageClampSizePowerOf2: "False",
			SettingImageMaximumSize: "0"}
	case OutputIco, OutputPdf:
		return PresetSettings{} // empty case bodies: 544-545 / 547-549
	default:
		return nil // caller turns nil into ErrMissingDefaultSettings (551-552)
	}
}

// IcoChainedOverrides is the two-key override the ICO job applies to its chained PNG preset
// (ConversionJob_Ico.cs:42-43): ImageClampSizePowerOf2=True, ImageMaximumSize=256. Both keys ARE
// relevant because Png seeds them (docs/01 §2.4 note).
func IcoChainedOverrides() PresetSettings {
	return PresetSettings{SettingImageClampSizePowerOf2: "True", SettingImageMaximumSize: "256"}
}

// cloneSettings returns a fresh map so no two presets ever share a dictionary (the C# code
// allocates a new ConversionSettings per preset).
func cloneSettings(src PresetSettings) PresetSettings {
	out := make(PresetSettings, len(src))
	for k, v := range src {
		out[k] = v
	}
	return out
}
