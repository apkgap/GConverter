package domain

// SettingsSchemaVersion is Settings.Version (Settings.cs:16) — written as the
// SerializationVersion attribute. Absent on read means 0 and triggers the full migration chain
// (docs/02 §4.1).
const SettingsSchemaVersion = 4

// Settings mirrors FileConverter.Settings (Settings.cs:14-279). Defaults come from the C# field
// initializers: exit=false (18), duration=3 (19), checkUpgrade=true (21), maxSimultaneous=0 (23),
// clipboard=false (24), hwaccel=Off (25).
type Settings struct {
	SerializationVersion int `xml:"SerializationVersion,attr" json:"serializationVersion"`

	ApplicationLanguageName                           string            `xml:"ApplicationLanguageName,omitempty" json:"applicationLanguageName"`
	ExitApplicationWhenConversionsFinished            bool              `xml:"ExitApplicationWhenConversionsFinished" json:"exitApplicationWhenConversionsFinished"`
	DurationBetweenEndOfConversionsAndApplicationExit float64           `xml:"DurationBetweenEndOfConversionsAndApplicationExit" json:"durationBetweenEndOfConversionsAndApplicationExit"`
	MaximumNumberOfSimultaneousConversions            int               `xml:"MaximumNumberOfSimultaneousConversions" json:"maximumNumberOfSimultaneousConversions"`
	Presets                                           []*Preset         `xml:"ConversionPreset"            json:"presets"`
	CheckUpgradeAtStartup                             bool              `xml:"CheckUpgradeAtStartup"       json:"checkUpgradeAtStartup"`
	CopyFilesInClipboardAfterConversion               bool              `xml:"CopyFilesInClipboardAfterConversion" json:"copyFilesInClipboardAfterConversion"`
	HardwareAccelerationMode                          HardwareAccelMode `xml:"HardwareAccelerationMode" json:"hardwareAccelerationMode"`

	// GroupOutputsIntoRunFolder is the ONE additive (GConverter-native) field: when true, every
	// conversion run collects its outputs into a folder named "GConverter - <OutputType> -
	// <yyyy-MM-dd HH-mm>" created NEXT TO EACH SOURCE FILE's directory (one folder per source
	// dir, one shared run timestamp per EnqueueBatch call). Presets whose output-file-name
	// template redirects output away from the input directory (folder-producing tokens such as
	// (p:d)-family, (path), (dN) or a literal sub-folder) are NOT wrapped — the user's template
	// wins (skip rule, documented in internal/engine/grouping.go and README).
	//
	// Default is ON for real users: config.DecodeSettings treats an ABSENT attribute as true
	// (legacy C# never had this member; existing Settings.user.xml files must not regress to the
	// old layout when opened by this build). The Go zero value stays false on purpose so
	// code-built Settings (unit-test harnesses, chained-job fixtures) keep the legacy
	// co-located behavior unless they opt in. Explicit "false" in the XML is preserved.
	GroupOutputsIntoRunFolder bool `xml:"GroupOutputsIntoRunFolder,attr,omitempty" json:"groupOutputsIntoRunFolder"`
}

// DefaultSettingsDocument is what a first run looks like before the catalog is applied.
func DefaultSettingsDocument() *Settings {
	return &Settings{
		SerializationVersion:                              SettingsSchemaVersion,
		DurationBetweenEndOfConversionsAndApplicationExit: 3,
		CheckUpgradeAtStartup:                             true,
		HardwareAccelerationMode:                          HwAccelOff,
	}
}

// Normalize applies Settings.OnDeserializationComplete (Settings.cs:240-277): clamp the exit
// duration into [0,10] (242), then per preset lowercase+coerce input types, then resolve the
// language name ("" => nil => auto-detect; unknown => "en" fallback with a log line 273).
func (s *Settings) Normalize() {
	s.DurationBetweenEndOfConversionsAndApplicationExit = clampDuration(s.DurationBetweenEndOfConversionsAndApplicationExit)
	for _, p := range s.Presets {
		if p != nil {
			p.SplitFullName()
			p.LowercaseInputTypes()
		}
	}
	if s.Presets == nil {
		s.Presets = []*Preset{}
	}
}

func clampDuration(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 10 {
		return 10
	}
	return v
}

// Clean runs Preset.Clean over the whole document (Settings.cs:32-38), called before every save.
func (s *Settings) Clean() {
	for _, p := range s.Presets {
		if p != nil {
			p.Clean()
		}
	}
}

// PDFCompressionPresetID identifies the built-in queue action independently of saved presets.
const PDFCompressionPresetID = "@gconverter/compress-pdf"

// ConversionPresetByName resolves queue actions and user-configured presets.
func (s *Settings) ConversionPresetByName(name string) *Preset {
	if name != PDFCompressionPresetID {
		return s.PresetByName(name)
	}
	preset := NewPreset("Compress PDF", OutputPdf, "pdf")
	preset.compressPDF = true
	preset.OutputFileNameTemplate = "(p)(f) - compressed"
	return preset
}

// PresetByName is Settings.GetPresetFromName (Settings.cs:27-30): ordinal, case-SENSITIVE,
// whole-FullName comparison, first match in file order wins. The CLI resolves
// --conversion-preset through it and emits 0x02 on a miss (Application.xaml.cs:409-415).
func (s *Settings) PresetByName(fullName string) *Preset {
	for _, p := range s.Presets {
		if p != nil && p.FullName == fullName {
			return p
		}
	}
	return nil
}

// MergeDefaults reproduces Settings.Merge (Settings.cs:40-59): whole-preset precedence, first
// occurrence wins, receiver mutated, user entries shadow default entries of the same FullName.
func (s *Settings) MergeDefaults(other *Settings) {
	if other == nil {
		return
	}
	for _, p := range other.Presets {
		if p == nil {
			continue
		}
		if s.PresetByName(p.FullName) != nil {
			continue
		}
		s.Presets = append(s.Presets, p)
	}
}

// DropDefaultFlaggedPresets is the post-install removal pass (SettingsService.cs:89-99): iterate
// backwards and drop every preset whose IsDefaultSettings is true, before merging the shipped
// catalog back in.
func (s *Settings) DropDefaultFlaggedPresets() {
	kept := s.Presets[:0]
	for _, p := range s.Presets {
		if p != nil && p.IsDefaultSettings {
			continue
		}
		kept = append(kept, p)
	}
	s.Presets = kept
}

// RegistryKey names used in %LOCALAPPDATA%\FileConverter\Registry.xml (Registry.cs:200-204).
const (
	RegistryKeyLastUpdateCheckDate = "LastUpdateCheckDate"
	RegistryKeyImportInitialFolder = "ImportInitialFolder"
)

// RootElementOverride names the four XML roots the legacy code serializes with an explicit root
// (docs/02 §2.1 table): settings documents, the registry store, preset import/export files and the
// upgrade manifest.
const (
	XMLRootSettings = "Settings"
	XMLRootRegistry = "Registry"
	XMLRootPresets  = "Presets"
	XMLRootVersion  = "Version"
)
