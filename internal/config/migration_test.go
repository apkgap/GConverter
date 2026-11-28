package config

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/apkgap/gconverter/internal/domain"
)

// vDoc builds a settings document with the given serialization version (empty ⇒ attribute
// absent) containing one preset of the given output type and settings children.
func vDoc(version, name, outputType string, children string) string {
	attr := ""
	if version != "" {
		attr = ` SerializationVersion="` + version + `"`
	}
	return `<Settings xmlns:xsd="http://www.w3.org/2001/XMLSchema" xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance"` +
		attr + `><ConversionPreset Name="` + name + `" OutputType="` + outputType + `" IsDefaultSettings="false">` +
		`<InputTypes>mp3</InputTypes><InputTypes>avi</InputTypes><InputTypes>png</InputTypes>` +
		children + `</ConversionPreset></Settings>`
}

// R1 — VideoEncodingSpeed spaced labels, gated settingsVersion <= 2 (docs/02 § 4.2 row R1).
func TestR1VideoEncodingSpeed(t *testing.T) {
	cases := []struct {
		version string
		raw     string
		want    string
		changed bool
	}{
		{"2", "Ultra Fast", "UltraFast", true},
		{"2", "Super Fast", "SuperFast", true},
		{"2", "Very Fast", "VeryFast", true},
		{"2", "Very Slow", "VerySlow", true},
		{"0", "Ultra Fast", "UltraFast", true},   // version absent ⇒ all gates apply
		{"2", "Medium", "Medium", false},         // already parses
		{"2", "VeryFast", "VeryFast", false},     // ironically already parses
		{"2", "Turbo", "Turbo", false},           // unparseable, unknown label: kept as-is
		{"2", "12", "12", false},                 // numeric text parses in C# Enum.TryParse
		{"3", "Ultra Fast", "Ultra Fast", false}, // gate <= 2 does NOT fire for v3
		{"4", "Ultra Fast", "Ultra Fast", false},
	}
	for _, c := range cases {
		doc := vDoc(c.version, "V", "Mkv", `<Settings Key="VideoEncodingSpeed" Value="`+c.raw+`" />`)
		s, err := DecodeSettings([]byte(doc))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := MigrateSettingsToCurrentVersion(s); err != nil {
			t.Fatal(err)
		}
		got := s.Presets[0].Settings[domain.SettingVideoEncodingSpeed]
		if got != c.want {
			t.Errorf("R1 v%s %q: got %q want %q", c.version, c.raw, got, c.want)
		}
	}
}

// R2/R3 — comma→dot for ImageScale/VideoScale, gated settingsVersion <= 3.
func TestR2R3DecimalComma(t *testing.T) {
	doc := vDoc("3", "S", "Mkv",
		`<Settings Key="VideoScale" Value="0,75" /><Settings Key="ImageScale" Value="1,25" />`)
	s, err := DecodeSettings([]byte(doc))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := MigrateSettingsToCurrentVersion(s); err != nil {
		t.Fatal(err)
	}
	// Mkv seeds VideoScale but NOT ImageScale → R2's write is dropped by relevance (R6 rule),
	// R3 fixes VideoScale.
	if got := s.Presets[0].Settings[domain.SettingVideoScale]; got != "0.75" {
		t.Errorf("R3 VideoScale: %q", got)
	}
	if _, has := s.Presets[0].Settings[domain.SettingImageScale]; has {
		t.Errorf("R2 on Mkv: ImageScale irrelevant → must stay pruned")
	}

	// Jpg seeds ImageScale → fixed there.
	doc = vDoc("1", "S", "Jpg", `<Settings Key="ImageScale" Value="0,75" />`)
	s, err = DecodeSettings([]byte(doc))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := MigrateSettingsToCurrentVersion(s); err != nil {
		t.Fatal(err)
	}
	if got := s.Presets[0].Settings[domain.SettingImageScale]; got != "0.75" {
		t.Errorf("R2 ImageScale on Jpg: %q", got)
	}

	// v4 ⇒ untouched (gate).
	doc = vDoc("4", "S", "Jpg", `<Settings Key="ImageScale" Value="0,75" />`)
	s, err = DecodeSettings([]byte(doc))
	if err != nil {
		t.Fatal(err)
	}
	res, err := MigrateSettingsToCurrentVersion(s)
	if err != nil {
		t.Fatal(err)
	}
	if res.Migrated {
		t.Errorf("v4 must not run the migrator at all")
	}
	if got := s.Presets[0].Settings[domain.SettingImageScale]; got != "0,75" {
		t.Errorf("R2 must not fire on v4: %q", got)
	}
}

// R4/R5/R6 — decode-time renames + relevance pruning (already covered in xml_test.go); this test
// pins the docs' R6 example end-to-end: a v1 Bitrate inside a Wav preset resolves to AudioBitrate
// and is then discarded.
func TestR6V1BitrateInWavDiscarded(t *testing.T) {
	doc := vDoc("1", "W", "Wav", `<Settings Key="Bitrate" Value="128" />`)
	s, err := DecodeSettings([]byte(doc))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := MigrateSettingsToCurrentVersion(s); err != nil {
		t.Fatal(err)
	}
	if _, has := s.Presets[0].Settings["AudioBitrate"]; has {
		t.Errorf("R6: v1 Bitrate on Wav must be pruned")
	}
}

// R5 — legacy Encoding values are stored VERBATIM, never translated (no value mapping in 2.2.0).
func TestR5EncodingValueVerbatim(t *testing.T) {
	// Wav seeds AudioEncodingMode; a legacy lowercase-ish value survives untouched even though it
	// would fail Enum.Parse later at use time — that is the documented legacy behavior.
	doc := vDoc("1", "W", "Wav", `<Settings Key="Encoding" Value="Pcm16" />`)
	s, err := DecodeSettings([]byte(doc))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := MigrateSettingsToCurrentVersion(s); err != nil {
		t.Fatal(err)
	}
	if got := s.Presets[0].Settings[domain.SettingAudioEncodingMode]; got != "Pcm16" {
		t.Errorf("R5 must keep the value verbatim: %q", got)
	}
}

// R7 — InputTypes lowercase + coercion, applied on EVERY load (no gate).
func TestR7CoercionAlways(t *testing.T) {
	doc := `<Settings xmlns:xsd="a" xmlns:xsi="b" SerializationVersion="4">
      <ConversionPreset Name="A" OutputType="Mp3" IsDefaultSettings="false">
        <InputTypes>WAV</InputTypes><InputTypes>PNG</InputTypes><InputTypes>doc</InputTypes><InputTypes>xyz</InputTypes>
      </ConversionPreset>
    </Settings>`
	s, err := DecodeSettings([]byte(doc))
	if err != nil {
		t.Fatal(err)
	}
	// Mp3 accepts Audio+Video+Misc: wav kept (lowercased), png and doc dropped, xyz kept.
	got := strings.Join(s.Presets[0].InputTypes, ",")
	if got != "wav,xyz" {
		t.Errorf("R7: %q want %q", got, "wav,xyz")
	}
}

// R8 — duration clamp [0,10] on every load (Settings.cs:242).
func TestR8DurationClamp(t *testing.T) {
	for _, c := range []struct {
		in   string
		want float64
	}{{"42", 10}, {"-5", 0}, {"3.5", 3.5}, {"0", 0}, {"10", 10}} {
		doc := `<Settings SerializationVersion="1"><DurationBetweenEndOfConversionsAndApplicationExit>` +
			c.in + `</DurationBetweenEndOfConversionsAndApplicationExit></Settings>`
		s, err := DecodeSettings([]byte(doc))
		if err != nil {
			t.Fatal(err)
		}
		if s.DurationBetweenEndOfConversionsAndApplicationExit != c.want {
			t.Errorf("R8 %s → %v want %v", c.in, s.DurationBetweenEndOfConversionsAndApplicationExit, c.want)
		}
	}
}

// R10 — version stamp: normal Load migrates AND persists immediately (SettingsService.cs:153-160).
func TestR10LoadStampsAndPersists(t *testing.T) {
	ts := newTempStore(t, readDefaultCatalog(t))
	defer ts.cleanupRegistry()
	paths, _ := ts.store.Paths()

	// v3 user file with a legacy label that R1 would NOT fix (gate is <=2) but R2 fixes.
	os.WriteFile(paths.UserSettingsXML, []byte(vDoc("3", "S", "Jpg",
		`<Settings Key="ImageScale" Value="0,75" />`)), 0o644)
	s, err := ts.store.Load(context.Background(), domain.CorruptFail)
	if err != nil {
		t.Fatal(err)
	}
	if s.SerializationVersion != 4 {
		t.Errorf("stamp: %d", s.SerializationVersion)
	}
	onDisk, err := os.ReadFile(paths.UserSettingsXML)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(onDisk), `SerializationVersion="4"`) {
		t.Errorf("immediate save after migration missing:\n%s", onDisk)
	}
	if !strings.Contains(string(onDisk), `<Settings Key="ImageScale" Value="0.75" />`) {
		t.Errorf("migrated value must be persisted:\n%s", onDisk)
	}
}

// Full pipeline sanity: decode → gated migrate → stamp → encode → decode → migrate (no-op).
func TestMigrationPipelineIdempotent(t *testing.T) {
	doc := vDoc("1", "P", "Mkv",
		`<Settings Key="VideoEncodingSpeed" Value="Super Fast" /><Settings Key="Bitrate" Value="155" />`)
	s, err := DecodeSettings([]byte(doc))
	if err != nil {
		t.Fatal(err)
	}
	res, err := MigrateSettingsToCurrentVersion(s)
	if err != nil || !res.Migrated || res.FromVersion != 1 || res.ToVersion != 4 {
		t.Fatalf("migrate: %+v %v", res, err)
	}
	if s.Presets[0].Settings["VideoEncodingSpeed"] != "SuperFast" || s.Presets[0].Settings["AudioBitrate"] != "155" {
		t.Fatalf("pipeline: %+v", s.Presets[0].Settings)
	}
	out, err := EncodeSettings(s)
	if err != nil {
		t.Fatal(err)
	}
	s2, err := DecodeSettings(out)
	if err != nil {
		t.Fatal(err)
	}
	res2, err := MigrateSettingsToCurrentVersion(s2)
	if err != nil {
		t.Fatal(err)
	}
	if res2.Migrated {
		t.Errorf("second pass must be a no-op at v4")
	}
	out2, _ := EncodeSettings(s2)
	if string(out) != string(out2) {
		t.Errorf("not byte-stable:\n%s\n%s", out, out2)
	}
	// The migrated+saved document also survives the Store round trip at file level.
	roundPath := filepath.Join(t.TempDir(), "m.xml")
	if err := os.WriteFile(roundPath, out, 0o644); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(roundPath)
	if !strings.Contains(string(raw), `Name="P" OutputType="Mkv"`) {
		t.Errorf("preset identity lost: %s", raw)
	}
}
