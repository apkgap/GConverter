package config

import (
	"strings"
	"testing"

	"github.com/apkgap/gconverter/internal/domain"
)

func minimalDoc(body string) []byte {
	return []byte(`<?xml version="1.0" encoding="utf-8"?>` + "\r\n" +
		`<Settings xmlns:xsd="http://www.w3.org/2001/XMLSchema" xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance"` +
		body + `</Settings>`)
}

const mp3PresetXML = `<ConversionPreset Name="To Mp3" OutputType="Mp3" IsDefaultSettings="true">` +
	`<InputTypes>mp3</InputTypes><InputTypes>WAV</InputTypes>` +
	`<InputPostConversionAction>None</InputPostConversionAction>` +
	`<Settings Key="AudioBitrate" Value="190" />` +
	`<OutputFileNameTemplate>(p)(f)</OutputFileNameTemplate>` +
	`</ConversionPreset>`

func TestDecodeDefaultsWhenElementsAbsent(t *testing.T) {
	s, err := DecodeSettings(minimalDoc(` SerializationVersion="4">
    ` + mp3PresetXML + `
    `))
	if err != nil {
		t.Fatal(err)
	}
	if s.DurationBetweenEndOfConversionsAndApplicationExit != 3 {
		t.Errorf("duration default: got %v want 3", s.DurationBetweenEndOfConversionsAndApplicationExit)
	}
	if !s.CheckUpgradeAtStartup {
		t.Errorf("CheckUpgradeAtStartup default: got false want true")
	}
	if s.ExitApplicationWhenConversionsFinished || s.CopyFilesInClipboardAfterConversion ||
		s.MaximumNumberOfSimultaneousConversions != 0 || s.HardwareAccelerationMode != domain.HwAccelOff {
		t.Errorf("unexpected non-default app fields: %+v", s)
	}
	if len(s.Presets) != 1 {
		t.Fatalf("presets: %d", len(s.Presets))
	}
	p := s.Presets[0]
	if p.FullName != "To Mp3" || p.ShortName != "To Mp3" || len(p.ParentFoldersNames) != 0 {
		t.Errorf("name split: %+v", p)
	}
	if !p.IsDefaultSettings {
		t.Errorf("IsDefaultSettings not read")
	}
}

func TestDecodeVersionAbsentMeansZero(t *testing.T) {
	s, err := DecodeSettings(minimalDoc(`>` + mp3PresetXML))
	if err != nil {
		t.Fatal(err)
	}
	if s.SerializationVersion != 0 {
		t.Fatalf("absent SerializationVersion must read as 0 (full migration path), got %d", s.SerializationVersion)
	}
}

// TestDecodeGroupOutputsAbsentMeansTrue pins the grouping default: every pre-feature document
// (no GroupOutputsIntoRunFolder element — e.g. the legacy-written Settings.user.xml or the
// byte-frozen Settings.default.xml catalog) loads with grouping ON, while an explicit value is
// preserved verbatim (user toggled the feature OFF/ON in Settings and saved).
func TestDecodeGroupOutputsAbsentMeansTrue(t *testing.T) {
	s, err := DecodeSettings(minimalDoc(` SerializationVersion="4">
    ` + mp3PresetXML + `
    `))
	if err != nil {
		t.Fatal(err)
	}
	if !s.GroupOutputsIntoRunFolder {
		t.Errorf("absent GroupOutputsIntoRunFolder must default to true, got false")
	}
}

func TestDecodeGroupOutputsExplicitFalsePreserved(t *testing.T) {
	s, err := DecodeSettings(minimalDoc(` SerializationVersion="4">
    <GroupOutputsIntoRunFolder>false</GroupOutputsIntoRunFolder>
    ` + mp3PresetXML + `
    `))
	if err != nil {
		t.Fatal(err)
	}
	if s.GroupOutputsIntoRunFolder {
		t.Errorf("explicit false must stay false after decode")
	}
	s2, err := DecodeSettings(minimalDoc(` SerializationVersion="4">
    <GroupOutputsIntoRunFolder>true</GroupOutputsIntoRunFolder>
    ` + mp3PresetXML + `
    `))
	if err != nil {
		t.Fatal(err)
	}
	if !s2.GroupOutputsIntoRunFolder {
		t.Errorf("explicit true must stay true after decode")
	}
}

// TestGroupOutputsRoundTripStable covers both persistence directions: an OFF document writes the
// element and re-reads as OFF (byte-stable), while an ON document writes NO element at all —
// keeping the saved file in the exact pre-feature shape (legacy-readable) and re-reading as ON.
func TestGroupOutputsRoundTripStable(t *testing.T) {
	for _, on := range []bool{false, true} {
		s := domain.DefaultSettingsDocument()
		s.Presets = []*domain.Preset{domain.NewPreset("To Mp3", domain.OutputMp3, "mp3")}
		s.GroupOutputsIntoRunFolder = on
		e1, err := EncodeSettings(s)
		if err != nil {
			t.Fatal(err)
		}
		text := string(e1)
		has := strings.Contains(text, "<GroupOutputsIntoRunFolder>")
		if has == on {
			t.Errorf("group=%v: element present = %v (expected the inverse: written only when OFF)", on, has)
		}
		decoded, err := DecodeSettings(e1)
		if err != nil {
			t.Fatalf("group=%v: re-decode: %v", on, err)
		}
		if decoded.GroupOutputsIntoRunFolder != on {
			t.Errorf("group=%v lost in round trip", on)
		}
		e2, err := EncodeSettings(decoded)
		if err != nil {
			t.Fatal(err)
		}
		if string(e1) != string(e2) {
			t.Errorf("group=%v not byte-stable:\n%s\n----\n%s", on, e1, e2)
		}
	}
}

func TestDecodeLegacyKeyRenamesAtLoad(t *testing.T) {
	// R4: Bitrate → AudioBitrate (relevant on Mp3 → kept).
	// R5: Encoding → AudioEncodingMode verbatim value (Mp3 seeds the key → stored untouched).
	doc := `<Settings xmlns:xsd="x" xmlns:xsi="y" SerializationVersion="4">
      <ConversionPreset Name="P" OutputType="Mp3" IsDefaultSettings="true">
        <InputTypes>mp3</InputTypes>
        <Settings Key="Bitrate" Value="175" />
        <Settings Key="Encoding" Value="Mp3CBR" />
      </ConversionPreset>
      <ConversionPreset Name="Q" OutputType="Ogg" IsDefaultSettings="false">
        <InputTypes>aac</InputTypes>
        <Settings Key="Bitrate" Value="200" />
        <Settings Key="Encoding" Value="Mp3VBR" />
      </ConversionPreset>
      <ConversionPreset Name="R" OutputType="Wav" IsDefaultSettings="false">
        <InputTypes>wav</InputTypes>
        <Settings Key="Bitrate" Value="128" />
        <Settings Key="Encoding" Value="Wav24" />
      </ConversionPreset>
    </Settings>`
	s, err := DecodeSettings([]byte(doc))
	if err != nil {
		t.Fatal(err)
	}
	p := s.Presets[0]
	if p.Settings["AudioBitrate"] != "175" {
		t.Errorf("R4: %v", p.Settings)
	}
	if _, stale := p.Settings[domain.LegacySettingBitrate]; stale {
		t.Errorf("R4 must drop the original key")
	}
	if p.Settings["AudioEncodingMode"] != "Mp3CBR" {
		t.Errorf("R5: %v", p.Settings)
	}
	if _, stale := p.Settings[domain.LegacySettingEncoding]; stale {
		t.Errorf("R5 must drop the original key")
	}
	// Ogg seeds AudioBitrate (kept) but no AudioEncodingMode (R6 drops the renamed Encoding).
	q := s.Presets[1]
	if q.Settings["AudioBitrate"] != "200" {
		t.Errorf("R4 on Ogg: %v", q.Settings)
	}
	if _, has := q.Settings["AudioEncodingMode"]; has {
		t.Errorf("R6 must drop irrelevant AudioEncodingMode on Ogg")
	}
	// Wav seeds no AudioBitrate → the v1 Bitrate resolves to AudioBitrate then gets discarded
	// (docs/02 R6 example), but AudioEncodingMode is relevant and kept verbatim.
	r := s.Presets[2]
	if _, has := r.Settings["AudioBitrate"]; has {
		t.Errorf("R6: Wav must not keep AudioBitrate: %v", r.Settings)
	}
	if r.Settings["AudioEncodingMode"] != "Wav24" {
		t.Errorf("R5 value must survive verbatim where relevant: %v", r.Settings)
	}
}

func TestDecodeRelevancePruningAndDeadKeys(t *testing.T) {
	doc := `<Settings SerializationVersion="4">
      <ConversionPreset Name="P" OutputType="Mp3" IsDefaultSettings="false">
        <InputTypes>mp3</InputTypes>
        <Settings Key="EnableVideo" Value="True" />
        <Settings Key="VideoQuality" Value="7" />
        <Settings Key="ImageQuality" Value="9" />
      </ConversionPreset>
    </Settings>`
	s, err := DecodeSettings([]byte(doc))
	if err != nil {
		t.Fatal(err)
	}
	st := s.Presets[0].Settings
	if _, has := st["EnableVideo"]; has {
		t.Errorf("EnableVideo is seeded nowhere and must be dropped")
	}
	if _, has := st["VideoQuality"]; has {
		t.Errorf("VideoQuality is irrelevant to Mp3 and must be dropped")
	}
	if _, has := st["ImageQuality"]; has {
		t.Errorf("ImageQuality is irrelevant to Mp3 and must be dropped")
	}
	if st["AudioBitrate"] != "190" {
		t.Errorf("seeded default must remain: %v", st)
	}
}

func TestDecodeErrorPaths(t *testing.T) {
	cases := map[string]string{
		"unknown root":       `<Presets></Presets>`,
		"unknown outputtype": `<Settings><ConversionPreset Name="P" OutputType="Exe" IsDefaultSettings="false"><InputTypes>x</InputTypes></ConversionPreset></Settings>`,
		"none outputtype":    `<Settings><ConversionPreset Name="P" OutputType="None" IsDefaultSettings="false"><InputTypes>x</InputTypes></ConversionPreset></Settings>`,
		"missing inputtypes": `<Settings><ConversionPreset Name="P" OutputType="Mp3" IsDefaultSettings="false"></ConversionPreset></Settings>`,
		"missing Value attr": `<Settings><ConversionPreset Name="P" OutputType="Mp3" IsDefaultSettings="false"><InputTypes>x</InputTypes><Settings Key="AudioBitrate" /></ConversionPreset></Settings>`,
		"empty key":          `<Settings><ConversionPreset Name="P" OutputType="Mp3" IsDefaultSettings="false"><InputTypes>x</InputTypes><Settings Key="" Value="1" /></ConversionPreset></Settings>`,
		"bad postaction":     `<Settings><ConversionPreset Name="P" OutputType="Mp3" IsDefaultSettings="false"><InputTypes>x</InputTypes><InputPostConversionAction>Shred</InputPostConversionAction></ConversionPreset></Settings>`,
		"bad hwaccel":        `<Settings><HardwareAccelerationMode>D3D11</HardwareAccelerationMode><ConversionPreset Name="P" OutputType="Mp3" IsDefaultSettings="false"><InputTypes>x</InputTypes></ConversionPreset></Settings>`,
		"garbage":            `this is not xml at all`,
		"case-wrong enum":    `<Settings><ConversionPreset Name="P" OutputType="mp3" IsDefaultSettings="false"><InputTypes>x</InputTypes></ConversionPreset></Settings>`,
	}
	for name, doc := range cases {
		if _, err := DecodeSettings([]byte(doc)); err == nil {
			t.Errorf("%s: expected decode error, got nil", name)
		}
	}
}

func TestDecodeIsCaseSensitiveOnEnums(t *testing.T) {
	// "MoveInArchiveFolder" must parse; the enum text codec is exact-name.
	doc := `<Settings SerializationVersion="4"><ConversionPreset Name="P" OutputType="Mp3" IsDefaultSettings="false">
      <InputTypes>mp3</InputTypes><InputPostConversionAction>MoveInArchiveFolder</InputPostConversionAction>
      </ConversionPreset></Settings>`
	s, err := DecodeSettings([]byte(doc))
	if err != nil {
		t.Fatal(err)
	}
	if s.Presets[0].InputPostConversionAction != domain.PostActionMoveInArchiveFolder {
		t.Errorf("post action: %v", s.Presets[0].InputPostConversionAction)
	}
}

func TestDecodeNameAttributeAbsentKeepsDefaultPresetName(t *testing.T) {
	doc := `<Settings SerializationVersion="4"><ConversionPreset OutputType="Mp3" IsDefaultSettings="false">
      <InputTypes>mp3</InputTypes></ConversionPreset></Settings>`
	s, err := DecodeSettings([]byte(doc))
	if err != nil {
		t.Fatal(err)
	}
	if s.Presets[0].FullName != defaultPresetName {
		t.Errorf("got %q want %q", s.Presets[0].FullName, defaultPresetName)
	}
}

func TestDecodeInputTypesLowercaseAndCoercion(t *testing.T) {
	doc := `<Settings SerializationVersion="4"><ConversionPreset Name="A/P" OutputType="Mp3" IsDefaultSettings="false">
      <InputTypes>MP3</InputTypes><InputTypes>Png</InputTypes><InputTypes>wav</InputTypes><InputTypes>weirdext</InputTypes>
      </ConversionPreset></Settings>`
	s, err := DecodeSettings([]byte(doc))
	if err != nil {
		t.Fatal(err)
	}
	p := s.Presets[0]
	// Png (Image) is incompatible with Mp3 → removed; weirdext → Misc → kept; MP3 lowercased.
	want := []string{"mp3", "wav", "weirdext"}
	if strings.Join(p.InputTypes, ",") != strings.Join(want, ",") {
		// order in file: mp3, (png removed), wav, weirdext… wait: file order MP3, Png, wav,
		// weirdext → kept MP3, wav, weirdext in original relative order.
		t.Errorf("input types: got %v want %v", p.InputTypes, want)
	}
	if p.ShortName != "P" || len(p.ParentFoldersNames) != 1 || p.ParentFoldersNames[0] != "A" {
		t.Errorf("folder split: %+v", p)
	}
}

func TestEncodeProducesLegacyByteShape(t *testing.T) {
	p := domain.NewPreset("To Mp3", domain.OutputMp3, "mp3")
	p.Settings["FFMPEGCustomCommand"] = `-filter:a "loudnorm"`
	p.IsDefaultSettings = true
	s := domain.DefaultSettingsDocument()
	s.Presets = []*domain.Preset{p}

	out, err := EncodeSettings(s)
	if err != nil {
		t.Fatal(err)
	}
	text := string(out)
	if !strings.HasPrefix(text, xmlDeclaration+"\r\n<Settings ") {
		t.Fatalf("declaration/root: %q", text[:80])
	}
	if !strings.Contains(text, `xmlns:xsd="http://www.w3.org/2001/XMLSchema" xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance" SerializationVersion="4">`) {
		t.Errorf("root attributes wrong:\n%s", text[:200])
	}
	if !strings.Contains(text, `<ConversionPreset Name="To Mp3" OutputType="Mp3" IsDefaultSettings="true">`) {
		t.Errorf("preset attributes wrong")
	}
	if !strings.Contains(text, `<Settings Key="FFMPEGCustomCommand" Value="-filter:a &quot;loudnorm&quot;" />`) {
		t.Errorf("&quot; escaping / self-close wrong:\n%s", text)
	}
	if strings.Contains(text, "</Settings>\r\n") || !strings.HasSuffix(text, "</Settings>") {
		t.Errorf("trailing newline policy wrong")
	}
	if strings.Contains(text, "\n") && strings.Contains(text, "\r\n") == false {
		t.Errorf("CRLF policy wrong")
	}
	if !strings.Contains(text, "<Settings Key=\"AudioEncodingMode\" Value=\"Mp3VBR\" />") {
		t.Errorf("seed order / value wrong: %s", text)
	}
	// Seed-order check: first Settings child of an Mp3 preset is AudioEncodingMode, then
	// AudioBitrate, AudioChannelCount, EnableFFMPEGCustomCommand, FFMPEGCustomCommand.
	first := text[strings.Index(text, "<ConversionPreset"):]
	iMode := strings.Index(first, `Key="AudioEncodingMode"`)
	iBit := strings.Index(first, `Key="AudioBitrate"`)
	iCh := strings.Index(first, `Key="AudioChannelCount"`)
	iEn := strings.Index(first, `Key="EnableFFMPEGCustomCommand"`)
	iCmd := strings.Index(first, `Key="FFMPEGCustomCommand"`)
	if !(iMode < iBit && iBit < iCh && iCh < iEn && iEn < iCmd) {
		t.Errorf("settings seed order violated")
	}
}

func TestRoundTripIsByteStableAfterFirstSave(t *testing.T) {
	doc := minimalDoc(` SerializationVersion="1">
    <ConversionPreset IsDefaultSettings="false" Name="A/B/To Mp3" OutputType="Mp3">
        <OutputFileNameTemplate>(p)(f)</OutputFileNameTemplate>
        <Settings Key="AudioBitrate" Value="210" />
        <Settings Value="Mp3CBR" Key="Encoding" />
        <InputTypes>wav</InputTypes>
        <InputTypes>mp3</InputTypes>
        <InputPostConversionAction>Delete</InputPostConversionAction>
    </ConversionPreset>
    </Settings>`)
	s1, err := DecodeSettings(doc)
	if err != nil {
		t.Fatal(err)
	}
	e1, err := EncodeSettings(s1)
	if err != nil {
		t.Fatal(err)
	}
	s2, err := DecodeSettings(e1)
	if err != nil {
		t.Fatalf("re-decode failed: %v\n%s", err, e1)
	}
	e2, err := EncodeSettings(s2)
	if err != nil {
		t.Fatal(err)
	}
	if string(e1) != string(e2) {
		t.Errorf("not byte-stable:\n%s\n----\n%s", e1, e2)
	}
	if s2.SerializationVersion != 1 {
		t.Errorf("version attribute must round-trip verbatim (migration is a Load concern, not a codec concern)")
	}
	p := s2.Presets[0]
	if p.InputPostConversionAction != domain.PostActionDelete {
		t.Errorf("post action lost")
	}
	if p.Settings["AudioBitrate"] != "210" || p.Settings["AudioEncodingMode"] != "Mp3CBR" {
		t.Errorf("values lost: %v", p.Settings)
	}
}

func TestEncodePresetsRootNoVersion(t *testing.T) {
	p := domain.NewPreset("To Ico", domain.OutputIco, "png")
	out, err := EncodePresets([]*domain.Preset{p})
	if err != nil {
		t.Fatal(err)
	}
	text := string(out)
	if !strings.Contains(text, "<Presets xmlns:xsd=") {
		t.Errorf("root wrong: %s", text[:120])
	}
	if strings.Contains(text, "SerializationVersion") {
		t.Errorf("Presets document must not carry SerializationVersion")
	}
	// Ico seeds an empty dictionary → the preset must serialize with zero <Settings> children.
	if strings.Contains(text, "<Settings ") {
		t.Errorf("Ico preset must have no Settings elements:\n%s", text)
	}
	if !strings.Contains(text, `<ConversionPreset Name="To Ico" OutputType="Ico" IsDefaultSettings="false">`) {
		t.Errorf("attrs wrong:\n%s", text)
	}
}

func TestDecodePresetsFileWithShuffledChildren(t *testing.T) {
	// Exactly the child order found in FileConverter/PresetSamples/To48kSampleRateWav.xml:
	// OutputFileNameTemplate BEFORE InputTypes.
	doc := `<Presets xmlns:xsd="http://www.w3.org/2001/XMLSchema" xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance">
    <ConversionPreset OutputType="Wav" Name="To 48k sample rate Wav" IsDefaultSettings="false">
        <OutputFileNameTemplate>(p)(f)</OutputFileNameTemplate>
        <InputPostConversionAction>None</InputPostConversionAction>
        <InputTypes>wav</InputTypes>
        <Settings Key="FFMPEGCustomCommand" Value="-vn -ar 48000" />
    </ConversionPreset>
</Presets>`
	ps, err := DecodePresets([]byte(doc))
	if err != nil {
		t.Fatal(err)
	}
	if len(ps) != 1 || ps[0].OutputFileNameTemplate != "(p)(f)" || ps[0].Settings["FFMPEGCustomCommand"] != "-vn -ar 48000" {
		t.Fatalf("decode mismatch: %+v", ps[0])
	}
}
