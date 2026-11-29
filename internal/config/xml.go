package config

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/apkgap/gconverter/internal/domain"
)

// Legacy serialization machinery being reproduced (FileConverterExtension/XmlHelpers.cs:12-73,
// docs/02 § 2.1): XmlReaderSettings{IgnoreWhitespace,IgnoreComments} on read; on write a UTF-8
// <?xml?> declaration, 4-space indent, xmlns:xsd/xmlns:xsi declarations on the root, and an
// explicit root-element name override. Machine-written legacy files end every line with CRLF and
// carry no trailing newline (verified byte-level on assets/Settings.default.xml and
// FileConverter/PresetSamples/*.xml).
const xmlDeclaration = `<?xml version="1.0" encoding="utf-8"?>`

const (
	xsdNamespace = "http://www.w3.org/2001/XMLSchema"
	xsiNamespace = "http://www.w3.org/2001/XMLSchema-instance"
)

// defaultPresetName is Properties.Resources.DefaultPresetName ("New preset", Resources.resx:433-435),
// the value the parameterless ConversionPreset ctor assigns when the Name attribute is absent
// (ConversionPreset.cs:26-29).
const defaultPresetName = "New preset"

// --- wire types (PROGRESS.md open issue #3: these live HERE, never in internal/domain) ---

// wireSetting is one <Settings Key="k" Value="v" /> child of <ConversionPreset>
// (ConversionSetting struct, ConversionPreset.cs:580-601). Both attributes are required on read:
// legacy SetSettingsValue throws ArgumentNullException for a null key or null value
// (ConversionPreset.cs:329-337). encoding/xml v1.x ignores the ",required" tag option on
// attributes (verified on the pinned toolchain), so both fields are *string and "attribute
// absent" (null in C# → ArgumentNullException → whole-file load failure) is detected manually.
type wireSetting struct {
	Key   *string `xml:"Key,attr"`
	Value *string `xml:"Value,attr"`
}

// wirePreset mirrors the § 2.3 grammar. Pointers distinguish "attribute absent" from "empty":
// Name absent keeps the ctor default "New preset" (ConversionPreset.cs:26-29, 87-101).
type wirePreset struct {
	FullName                  *string                          `xml:"Name,attr"`
	OutputType                *domain.OutputType               `xml:"OutputType,attr"`
	IsDefault                 bool                             `xml:"IsDefaultSettings,attr"`
	InputTypes                []string                         `xml:"InputTypes"`
	InputPostConversionAction domain.InputPostConversionAction `xml:"InputPostConversionAction"`
	Settings                  []wireSetting                    `xml:"Settings"`
	OutputFileNameTemplate    string                           `xml:"OutputFileNameTemplate,omitempty"`
}

// wireSettings is the <Settings> document. Pointer app-level fields distinguish absent elements
// from zero values so the C# field initializers apply exactly like the legacy parameterless ctor
// (Settings.cs:18-25): exit=false, duration=3, checkUpgrade=true, maxSimultaneous=0,
// clipboard=false, hwaccel=Off. Field order reproduces the machine-written child order
// (Settings.cs declaration order, docs/02 § 2.2).
type wireSettings struct {
	XMLName                                           xml.Name                  `xml:"Settings"`
	XMLnsXSD                                          string                    `xml:"xmlns:xsd,attr"`
	XMLnsXSI                                          string                    `xml:"xmlns:xsi,attr"`
	SerializationVersion                              int                       `xml:"SerializationVersion,attr"`
	ApplicationLanguageName                           string                    `xml:"ApplicationLanguageName,omitempty"`
	ExitApplicationWhenConversionsFinished            bool                      `xml:"ExitApplicationWhenConversionsFinished"`
	DurationBetweenEndOfConversionsAndApplicationExit *float64                  `xml:"DurationBetweenEndOfConversionsAndApplicationExit"`
	MaximumNumberOfSimultaneousConversions            *int                      `xml:"MaximumNumberOfSimultaneousConversions"`
	Presets                                           []wirePreset              `xml:"ConversionPreset"`
	CheckUpgradeAtStartup                             *bool                     `xml:"CheckUpgradeAtStartup"`
	CopyFilesInClipboardAfterConversion               *bool                     `xml:"CopyFilesInClipboardAfterConversion"`
	HardwareAccelerationMode                          *domain.HardwareAccelMode `xml:"HardwareAccelerationMode"`
	// GroupOutputsIntoRunFolder is the additive GConverter setting (docs live in
	// internal/domain/settings.go + README "Output organization"). Pointer = three-state:
	// nil (element absent, e.g. every legacy-written Settings.user.xml) defaults the feature to
	// ON (user decision), while an explicit true/false survives round-trips. EncodeSettings
	// writes the element ONLY for the non-default value (false = legacy co-located behavior),
	// so documents that keep the ON default stay byte-identical to the pre-feature shape —
	// the legacy C# app can still read every file we save with the feature left ON.
	GroupOutputsIntoRunFolder *bool `xml:"GroupOutputsIntoRunFolder,omitempty"`
}

// wirePresets is the import/export document (docs/02 § 2.7): root <Presets>, NO
// SerializationVersion attribute, no app-level elements — only <ConversionPreset> children.
type wirePresets struct {
	XMLName  xml.Name     `xml:"Presets"`
	XMLnsXSD string       `xml:"xmlns:xsd,attr"`
	XMLnsXSI string       `xml:"xmlns:xsi,attr"`
	Presets  []wirePreset `xml:"ConversionPreset"`
}

// --- decoding ---------------------------------------------------------------------------

// DecodeSettings parses a <Settings> document (root name enforced, like the legacy
// XmlRootAttribute override). Attribute renames R4/R5 and relevance pruning R6 happen here at
// decode time (ConversionPreset.cs:195-221 + SetSettingsValue 327-352), and the
// OnDeserializationComplete hook (R7/R8, Settings.cs:240-277 + ConversionPreset.cs:293-301) runs
// before the function returns — exactly the sequence the legacy XmlHelpers.LoadFromFile produces.
func DecodeSettings(data []byte) (*domain.Settings, error) {
	var w wireSettings
	if err := xml.Unmarshal(data, &w); err != nil {
		return nil, fmt.Errorf("can't deserialize settings: %w", err)
	}

	s := &domain.Settings{
		// SerializationVersion absent => 0 => full migration chain (docs/02 § 4.1).
		SerializationVersion:                              w.SerializationVersion,
		ApplicationLanguageName:                           w.ApplicationLanguageName,
		ExitApplicationWhenConversionsFinished:            false,
		DurationBetweenEndOfConversionsAndApplicationExit: 3,                 // Settings.cs:19 initializer
		MaximumNumberOfSimultaneousConversions:            0,                 // Settings.cs:23
		CheckUpgradeAtStartup:                             true,              // Settings.cs:21
		CopyFilesInClipboardAfterConversion:               false,             // Settings.cs:24
		HardwareAccelerationMode:                          domain.HwAccelOff, // Settings.cs:25
	}
	if w.ExitApplicationWhenConversionsFinished {
		s.ExitApplicationWhenConversionsFinished = true
	}
	if w.DurationBetweenEndOfConversionsAndApplicationExit != nil {
		s.DurationBetweenEndOfConversionsAndApplicationExit = *w.DurationBetweenEndOfConversionsAndApplicationExit
	}
	if w.MaximumNumberOfSimultaneousConversions != nil {
		s.MaximumNumberOfSimultaneousConversions = *w.MaximumNumberOfSimultaneousConversions
	}
	if w.CheckUpgradeAtStartup != nil {
		s.CheckUpgradeAtStartup = *w.CheckUpgradeAtStartup
	}
	if w.CopyFilesInClipboardAfterConversion != nil {
		s.CopyFilesInClipboardAfterConversion = *w.CopyFilesInClipboardAfterConversion
	}
	if w.HardwareAccelerationMode != nil {
		s.HardwareAccelerationMode = *w.HardwareAccelerationMode
	}
	// Grouping defaults: an absent GroupOutputsIntoRunFolder element (every pre-feature document,
	// including the byte-frozen Settings.default.xml catalog) means the feature is ON — the user
	// decision "ค่า default". An explicit value (written by a save after toggling the checkbox OFF
	// or back ON) is honored verbatim.
	group := true
	if w.GroupOutputsIntoRunFolder != nil {
		group = *w.GroupOutputsIntoRunFolder
	}
	s.GroupOutputsIntoRunFolder = group

	s.Presets = make([]*domain.Preset, 0, len(w.Presets))
	for i := range w.Presets {
		p, err := decodePreset(&w.Presets[i])
		if err != nil {
			return nil, err
		}
		s.Presets = append(s.Presets, p)
	}

	// Settings-level hook: duration clamp (R8) + per-preset lowercase/coerce (R7) are applied to
	// every document on load (Settings.cs:240-277). Normalize also SplitFullName's each preset,
	// which decodePreset already did — repeating it is idempotent.
	s.Normalize()

	// Language validation. C# throws CultureNotFoundException from CultureInfo.GetCultureInfo
	// (Settings.cs:115) for an unknown non-empty name, which would fail the whole load; the Go
	// port deviates deliberately (documented in BUILDLOG_A) and falls back to "en" with the
	// legacy fallback wording, because catalog membership here is the static domain.Locales() list
	// rather than the satellite-folder probe GetSupportedCultures performs at runtime.
	if s.ApplicationLanguageName != "" && !isKnownLocale(s.ApplicationLanguageName) {
		s.ApplicationLanguageName = "en"
	}

	return s, nil
}

// DecodePresets parses a preset import/export document (<Presets> root, no version, no migration;
// docs/02 § 2.7 point 1 and 4). The decode-time renames/pruning and the OnDeserializationComplete
// hook still apply — they belong to the ConversionPreset deserializer, not to the migrator.
func DecodePresets(data []byte) ([]*domain.Preset, error) {
	var w wirePresets
	if err := xml.Unmarshal(data, &w); err != nil {
		return nil, fmt.Errorf("can't deserialize presets: %w", err)
	}
	out := make([]*domain.Preset, 0, len(w.Presets))
	for i := range w.Presets {
		p, err := decodePreset(&w.Presets[i])
		if err != nil {
			return nil, err
		}
		// Per-preset OnDeserializationComplete (already inside decodePreset); there is no
		// document-level Settings hook for import files, matching the legacy List<ConversionPreset>
		// load path.
		out = append(out, p)
	}
	return out, nil
}

func decodePreset(w *wirePreset) (*domain.Preset, error) {
	if w.OutputType == nil {
		// The attribute is serialized always (ConversionPreset.cs:123-135); its absence fails the
		// load just like the legacy serializer exception on the enum converter.
		return nil, fmt.Errorf("%s %s", domain.ErrMissingDefaultSettings, domain.OutputNone)
	}
	outputType := *w.OutputType
	if outputType == domain.OutputNone {
		// Legacy: InitializeDefaultSettings(None) throws "Missing default settings for type None"
		// (ConversionPreset.cs:551-552) — the load fails.
		return nil, fmt.Errorf("%s %s", domain.ErrMissingDefaultSettings, domain.OutputNone)
	}
	seed := domain.DefaultSettings(outputType)
	if seed == nil {
		return nil, fmt.Errorf("%s %s", domain.ErrMissingDefaultSettings, outputType)
	}

	fullName := defaultPresetName
	if w.FullName != nil {
		fullName = *w.FullName
	}

	// Legacy InputTypes is null when the document carries no <InputTypes> element, and
	// OnDeserializationComplete dereferences it (ConversionPreset.cs:295) → NullReferenceException
	// fails the whole file load. Reproduced as a decode error.
	if w.InputTypes == nil {
		return nil, fmt.Errorf("conversion preset %q: can't deserialize a preset without <InputTypes> elements", fullName)
	}

	p := &domain.Preset{
		FullName:                  fullName,
		OutputType:                outputType,
		IsDefaultSettings:         w.IsDefault,
		InputTypes:                append([]string{}, w.InputTypes...),
		InputPostConversionAction: w.InputPostConversionAction,
		OutputFileNameTemplate:    w.OutputFileNameTemplate,
		Settings:                  seed,
	}
	p.SplitFullName()

	// R4/R5 decode-time renames + R6 relevance pruning (ConversionPreset.cs:195-221).
	for _, st := range w.Settings {
		if st.Key == nil || st.Value == nil || *st.Key == "" {
			// ArgumentNullException parity (ConversionPreset.cs:329-337): null key, null value or
			// empty key fail the whole file load, exactly like the legacy serializer exception.
			return nil, fmt.Errorf("conversion preset %q: %w", fullName, domain.ErrEmptySettingKey)
		}
		key := *st.Key
		switch key {
		case domain.LegacySettingBitrate:
			key = domain.SettingAudioBitrate
		case domain.LegacySettingEncoding:
			key = domain.SettingAudioEncodingMode
		}
		if err := p.SetSetting(key, *st.Value); err != nil {
			return nil, fmt.Errorf("conversion preset %q: %w", fullName, err)
		}
	}

	// R7: OnDeserializationComplete lowercase + CoerceInputTypes (ConversionPreset.cs:293-301).
	p.LowercaseInputTypes()
	return p, nil
}

func isKnownLocale(name string) bool {
	for _, l := range domain.Locales() {
		if strings.EqualFold(l, name) {
			return true
		}
	}
	return false
}

// --- encoding --------------------------------------------------------------------------

// EncodeSettings renders the <Settings> document in the legacy machine-written shape (docs/02
// § 2.2): declaration, CRLF line endings, 4-space indent, xmlns declarations, attributes in
// declaration order, children in Settings.cs property order. The caller runs Settings.Clean()
// before saving (legacy does it in SettingsService.Save:193).
func EncodeSettings(s *domain.Settings) ([]byte, error) {
	if s == nil {
		return nil, fmt.Errorf("can't serialize a nil settings document")
	}
	dur := s.DurationBetweenEndOfConversionsAndApplicationExit
	max := s.MaximumNumberOfSimultaneousConversions
	check := s.CheckUpgradeAtStartup
	clip := s.CopyFilesInClipboardAfterConversion
	hw := s.HardwareAccelerationMode
	w := wireSettings{
		XMLnsXSD:                               xsdNamespace,
		XMLnsXSI:                               xsiNamespace,
		SerializationVersion:                   s.SerializationVersion,
		ApplicationLanguageName:                s.ApplicationLanguageName,
		ExitApplicationWhenConversionsFinished: s.ExitApplicationWhenConversionsFinished,
		DurationBetweenEndOfConversionsAndApplicationExit: &dur,
		MaximumNumberOfSimultaneousConversions:            &max,
		CheckUpgradeAtStartup:                             &check,
		CopyFilesInClipboardAfterConversion:               &clip,
		HardwareAccelerationMode:                          &hw,
	}
	// Minimal-delta persistence (see the wireSettings field comment): the element is written only
	// when the user turned grouping OFF, so default-ON documents keep the exact pre-feature byte
	// shape and stay readable by the legacy app.
	if !s.GroupOutputsIntoRunFolder {
		grp := false
		w.GroupOutputsIntoRunFolder = &grp
	}
	w.Presets = make([]wirePreset, 0, len(s.Presets))
	for _, p := range s.Presets {
		if p == nil {
			continue
		}
		w.Presets = append(w.Presets, encodePreset(p))
	}
	return marshalLegacy(&w)
}

// EncodePresets renders the <Presets> import/export document (no SerializationVersion, docs/02
// § 2.7). Legacy export serializes the live List<ConversionPreset> without a Clean pass; key
// order here is deterministic (seed order, then lexicographic leftovers) so files diff cleanly.
func EncodePresets(presets []*domain.Preset) ([]byte, error) {
	w := wirePresets{
		XMLnsXSD: xsdNamespace,
		XMLnsXSI: xsiNamespace,
	}
	w.Presets = make([]wirePreset, 0, len(presets))
	for _, p := range presets {
		if p == nil {
			continue
		}
		w.Presets = append(w.Presets, encodePreset(p))
	}
	return marshalLegacy(&w)
}

func encodePreset(p *domain.Preset) wirePreset {
	name := p.FullName
	ot := p.OutputType
	w := wirePreset{
		FullName:                  &name,
		OutputType:                &ot,
		IsDefault:                 p.IsDefaultSettings,
		InputTypes:                append([]string{}, p.InputTypes...),
		InputPostConversionAction: p.InputPostConversionAction,
		OutputFileNameTemplate:    p.OutputFileNameTemplate,
	}
	for _, key := range orderedSettingKeys(p) {
		k, v := key, p.Settings[key]
		w.Settings = append(w.Settings, wireSetting{Key: &k, Value: &v})
	}
	return w
}

// orderedSettingKeys reproduces the legacy Dictionary insertion order — which, because the XML
// <Settings> values only ever OVERWRITE already-seeded keys (unknown keys are dropped at
// SetSettingsValue, so nothing appends out of order), is exactly the InitializeDefaultSettings
// seed order (ConversionPreset.cs:411-556, docs/02 § 2.4). Any key outside the seed set (only
// reachable before a Clean() pass) is appended in lexicographic order for determinism.
func orderedSettingKeys(p *domain.Preset) []string {
	seed := settingSeedOrder[p.OutputType]
	out := make([]string, 0, len(p.Settings))
	seen := make(map[string]bool, len(p.Settings))
	for _, key := range seed {
		if _, ok := p.Settings[key]; ok {
			out = append(out, key)
			seen[key] = true
		}
	}
	var extra []string
	for key := range p.Settings {
		if !seen[key] {
			extra = append(extra, key)
		}
	}
	sort.Strings(extra)
	return append(out, extra...)
}

// settingSeedOrder lists the seeded keys of InitializeDefaultSettings in code order per output
// type (docs/02 § 2.4 table, verified against ConversionPreset.cs:411-556 and the file order of
// every Settings.default.xml preset). Values themselves come from domain.DefaultSettings.
var settingSeedOrder = map[domain.OutputType][]string{
	domain.OutputAac: {domain.SettingAudioBitrate, domain.SettingAudioChannelCount,
		domain.SettingEnableFFMPEGCustomCommand, domain.SettingFFMPEGCustomCommand},
	domain.OutputFlac: {domain.SettingAudioChannelCount,
		domain.SettingEnableFFMPEGCustomCommand, domain.SettingFFMPEGCustomCommand},
	domain.OutputOgg: {domain.SettingAudioBitrate, domain.SettingAudioChannelCount,
		domain.SettingEnableFFMPEGCustomCommand, domain.SettingFFMPEGCustomCommand},
	domain.OutputMp3: {domain.SettingAudioEncodingMode, domain.SettingAudioBitrate,
		domain.SettingAudioChannelCount, domain.SettingEnableFFMPEGCustomCommand,
		domain.SettingFFMPEGCustomCommand},
	domain.OutputWav: {domain.SettingAudioEncodingMode, domain.SettingAudioChannelCount,
		domain.SettingEnableFFMPEGCustomCommand, domain.SettingFFMPEGCustomCommand},
	domain.OutputAvi: {domain.SettingEnableAudio, domain.SettingVideoQuality, domain.SettingVideoScale,
		domain.SettingVideoRotation, domain.SettingAudioBitrate,
		domain.SettingEnableFFMPEGCustomCommand, domain.SettingFFMPEGCustomCommand},
	domain.OutputMkv: {domain.SettingEnableAudio, domain.SettingVideoQuality,
		domain.SettingVideoEncodingSpeed, domain.SettingVideoScale, domain.SettingVideoRotation,
		domain.SettingAudioBitrate, domain.SettingEnableFFMPEGCustomCommand,
		domain.SettingFFMPEGCustomCommand},
	domain.OutputMp4: {domain.SettingEnableAudio, domain.SettingVideoQuality,
		domain.SettingVideoEncodingSpeed, domain.SettingVideoScale, domain.SettingVideoRotation,
		domain.SettingAudioBitrate, domain.SettingEnableFFMPEGCustomCommand,
		domain.SettingFFMPEGCustomCommand},
	domain.OutputOgv: {domain.SettingEnableAudio, domain.SettingVideoQuality, domain.SettingVideoScale,
		domain.SettingVideoRotation, domain.SettingAudioBitrate,
		domain.SettingEnableFFMPEGCustomCommand, domain.SettingFFMPEGCustomCommand},
	domain.OutputWebm: {domain.SettingEnableAudio, domain.SettingAudioBitrate,
		domain.SettingVideoQuality, domain.SettingVideoScale, domain.SettingVideoRotation,
		domain.SettingEnableFFMPEGCustomCommand, domain.SettingFFMPEGCustomCommand},
	domain.OutputAvif: {domain.SettingImageQuality, domain.SettingImageScale,
		domain.SettingImageRotation, domain.SettingImageClampSizePowerOf2,
		domain.SettingImageMaximumSize},
	domain.OutputGif: {domain.SettingVideoScale, domain.SettingVideoRotation,
		domain.SettingVideoFramesPerSecond},
	domain.OutputPng: {domain.SettingImageScale, domain.SettingImageRotation,
		domain.SettingImageClampSizePowerOf2, domain.SettingImageMaximumSize},
	domain.OutputJpg: {domain.SettingImageQuality, domain.SettingImageScale,
		domain.SettingImageRotation, domain.SettingImageClampSizePowerOf2,
		domain.SettingImageMaximumSize},
	domain.OutputWebp: {domain.SettingImageQuality, domain.SettingImageScale,
		domain.SettingImageRotation, domain.SettingImageClampSizePowerOf2,
		domain.SettingImageMaximumSize},
	domain.OutputIco: {},
	domain.OutputPdf: {},
}

// marshalLegacy encodes a wire struct and applies the three byte-level XmlWriter behaviors that
// encoding/xml does not reproduce natively:
//  1. the utf-8 declaration + CRLF line endings + no trailing newline (StreamWriter/XmlWriter
//     defaults, docs/02 Appendix A.4),
//  2. self-closed empty elements `<X />` / `<X … />` (XmlWriter writes empty name+content as one
//     self-closed tag; Go writes `<X></X>`),
//  3. &quot; for double quotes in attribute values (Go escapes them as &#34;; XmlWriter and every
//     legacy file use &quot;).
//
// The empty-element rewrite only fires for `<TAG></TAG>` pairs on the same line, and the quote
// rewrite only converts the numeric escape Go itself produced (&#34; can never appear from raw
// input text, which would have been escaped to &amp;#34;), so both are safe on arbitrary content.
func marshalLegacy(v interface{}) ([]byte, error) {
	var body bytes.Buffer
	enc := xml.NewEncoder(&body)
	enc.Indent("", "    ")
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	if err := enc.Flush(); err != nil {
		return nil, err
	}
	out := body.Bytes()
	out = selfClosingEmpty.ReplaceAll(out, []byte("$1 />"))
	out = bytes.ReplaceAll(out, []byte("&#34;"), []byte("&quot;"))
	out = bytes.ReplaceAll(out, []byte("&#39;"), []byte("'"))
	// The indented encoder separates tokens with "\n"; legacy XmlWriter emitted CRLF line
	// breaks (verified on the shipped files). Newline characters inside XML content are either
	// entity-escaped by the encoder (attributes) or nonexistent in practice for this schema, so
	// the global conversion is safe here.
	out = bytes.ReplaceAll(out, []byte("\r\n"), []byte("\n"))
	out = bytes.ReplaceAll(out, []byte("\n"), []byte("\r\n"))
	var buf bytes.Buffer
	buf.WriteString(xmlDeclaration)
	buf.WriteString("\r\n")
	buf.Write(out)
	return buf.Bytes(), nil
}

// selfClosingEmpty collapses `<Tag attrs></Tag>` (produced by the indented encoder for
// attribute-only or empty-text elements) into the legacy `<Tag attrs />` form.
var selfClosingEmpty = regexp.MustCompile(`(<[A-Za-z][A-Za-z0-9:_]*(?: [^<>]*)?)></[A-Za-z][A-Za-z0-9:_]*>`)
