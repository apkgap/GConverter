package config

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/apkgap/gconverter/internal/domain"
)

// --- golden catalog: the REAL embedded file, asserted row by row against docs/02 § 3.2 ----------

const (
	defaultCatalogRel = "../../assets/Settings.default.xml"    // file-converter-go/assets
	presetSamplesRel  = "../../../FileConverter/PresetSamples" // legacy repo, relative only
	goldenTableRel    = "testdata/golden_catalog.json"
)

func readDefaultCatalog(t *testing.T) []byte {
	t.Helper()
	data, err := os.ReadFile(defaultCatalogRel)
	if err != nil {
		t.Skipf("default catalog not reachable relative to workspace (%v)", err)
	}
	return data
}

type goldenPreset struct {
	Name       string     `json:"name"`
	OutputType string     `json:"outputType"`
	IsDefault  string     `json:"isDefault"`
	InputTypes []string   `json:"inputTypes"`
	PostAction string     `json:"postAction"`
	Template   string     `json:"template"`
	Settings   [][]string `json:"settings"`
}

type goldenFile struct {
	App struct {
		SerializationVersion int    `json:"serializationVersion"`
		MaxSimultaneous      int    `json:"maxSimultaneous"`
		CheckUpgrade         string `json:"checkUpgrade"`
		Clipboard            string `json:"clipboard"`
		PresetsCount         int    `json:"presetsCount"`
	} `json:"app"`
	Presets []goldenPreset `json:"presets"`
}

func TestGoldenCatalogFullCoverage(t *testing.T) {
	data := readDefaultCatalog(t)
	s, err := DecodeSettings(data)
	if err != nil {
		t.Fatalf("parse assets/Settings.default.xml: %v", err)
	}

	g := loadGoldenTable(t)
	if len(s.Presets) != 76 || len(g.Presets) != 76 {
		t.Fatalf("preset count: decoded %d golden %d", len(s.Presets), len(g.Presets))
	}
	if s.SerializationVersion != 4 {
		t.Errorf("SerializationVersion: %d", s.SerializationVersion)
	}
	if s.MaximumNumberOfSimultaneousConversions != 2 {
		t.Errorf("MaximumNumberOfSimultaneousConversions: got %d want 2 (docs/02 row note)",
			s.MaximumNumberOfSimultaneousConversions)
	}
	if !s.CheckUpgradeAtStartup {
		t.Errorf("CheckUpgradeAtStartup want true")
	}
	if s.CopyFilesInClipboardAfterConversion {
		t.Errorf("CopyFilesInClipboardAfterConversion want false")
	}
	if s.Presets[0].FullName != "To Mkv" {
		t.Errorf("first preset: %q", s.Presets[0].FullName)
	}
	if s.Presets[75].FullName != "Tempo - Pitch/To Mp3 (pitched +1st)" {
		t.Errorf("last preset: %q", s.Presets[75].FullName)
	}

	hist := map[string]int{}
	for _, p := range s.Presets {
		hist[p.OutputType.String()]++
	}
	wantHist := map[string]int{"Mp4": 11, "Mkv": 8, "Webm": 7, "Ogv": 7, "Avi": 7, "Mp3": 7,
		"Png": 6, "Webp": 5, "Jpg": 5, "Ogg": 3, "Flac": 3, "Gif": 2, "Wav": 1, "Aac": 1,
		"Avif": 1, "Ico": 1, "Pdf": 1}
	if !reflect.DeepEqual(hist, wantHist) {
		t.Errorf("OutputType histogram: %v", hist)
	}

	// Every row 1..76, every key, in file order.
	for i, gp := range g.Presets {
		p := s.Presets[i]
		if p.FullName != gp.Name {
			t.Fatalf("row %d name: %q vs %q", i+1, p.FullName, gp.Name)
		}
		if p.OutputType.String() != gp.OutputType {
			t.Errorf("row %d output type: %v vs %v", i+1, p.OutputType, gp.OutputType)
		}
		if p.IsDefaultSettings != (gp.IsDefault == "true") {
			t.Errorf("row %d isDefault", i+1)
		}
		if p.InputPostConversionAction.String() != gp.PostAction {
			t.Errorf("row %d post action", i+1)
		}
		if p.OutputFileNameTemplate != gp.Template {
			t.Errorf("row %d template: %q vs %q", i+1, p.OutputFileNameTemplate, gp.Template)
		}
		if !reflect.DeepEqual(p.InputTypes, gp.InputTypes) {
			t.Errorf("row %d (%s) input types order/content:\n got %v\nwant %v", i+1, gp.Name, p.InputTypes, gp.InputTypes)
		}
		got := map[string]string{}
		for k, v := range p.Settings {
			got[k] = v
		}
		want := map[string]string{}
		for _, kv := range gp.Settings {
			want[kv[0]] = kv[1]
		}
		// Decode-time renames may already have fired on legacy files (none in the shipped
		// catalog); compare against the golden map verbatim.
		if !reflect.DeepEqual(got, want) {
			t.Errorf("row %d (%s) settings:\n got %v\nwant %v", i+1, gp.Name, got, want)
		}
	}
}

func loadGoldenTable(t *testing.T) *goldenFile {
	t.Helper()
	data, err := os.ReadFile(goldenTableRel)
	if err != nil {
		// Regenerate the compact golden table from the real XML so tests never drift by hand.
		data = regenerateGoldenTable(t)
	}
	var g goldenFile
	if err := json.Unmarshal(data, &g); err != nil {
		t.Fatalf("golden table: %v", err)
	}
	return &g
}

// regenerateGoldenTable parses the real catalog with encoding/xml and rebuilds
// testdata/goldenCatalog.json. Called only when the committed table is missing (fresh clone or
// deliberate regeneration); the parse here is intentionally dumb (no domain semantics) so the
// table reflects FILE content, not the decoder under test.
func regenerateGoldenTable(t *testing.T) []byte {
	t.Helper()
	raw := readDefaultCatalog(t)
	type xSetting struct {
		Key   string `xml:"Key,attr"`
		Value string `xml:"Value,attr"`
	}
	type xPreset struct {
		Name       string     `xml:"Name,attr"`
		OutputType string     `xml:"OutputType,attr"`
		IsDefault  string     `xml:"IsDefaultSettings,attr"`
		InputTypes []string   `xml:"InputTypes"`
		PostAction string     `xml:"InputPostConversionAction"`
		Template   string     `xml:"OutputFileNameTemplate"`
		Settings   []xSetting `xml:"Settings"`
	}
	type xRoot struct {
		Version string    `xml:"SerializationVersion,attr"`
		Max     int       `xml:"MaximumNumberOfSimultaneousConversions"`
		Check   string    `xml:"CheckUpgradeAtStartup"`
		Clip    string    `xml:"CopyFilesInClipboardAfterConversion"`
		Presets []xPreset `xml:"ConversionPreset"`
	}
	var x xRoot
	if err := xml.Unmarshal(raw, &x); err != nil {
		t.Fatalf("regenerate golden: %v", err)
	}
	g := goldenFile{}
	g.App.SerializationVersion = mustAtoi(x.Version)
	g.App.MaxSimultaneous = x.Max
	g.App.CheckUpgrade = x.Check
	g.App.Clipboard = x.Clip
	g.App.PresetsCount = len(x.Presets)
	for _, p := range x.Presets {
		gp := goldenPreset{Name: p.Name, OutputType: p.OutputType, IsDefault: p.IsDefault,
			InputTypes: p.InputTypes, PostAction: p.PostAction, Template: p.Template}
		if gp.PostAction == "" {
			gp.PostAction = "None"
		}
		for _, st := range p.Settings {
			// Fold the R4/R5 decode-time renames into the golden table (they are part of the
			// documented load contract, docs/02 § 4.2).
			key := st.Key
			switch key {
			case domain.LegacySettingBitrate:
				key = domain.SettingAudioBitrate
			case domain.LegacySettingEncoding:
				key = domain.SettingAudioEncodingMode
			}
			gp.Settings = append(gp.Settings, []string{key, st.Value})
		}
		g.Presets = append(g.Presets, gp)
	}
	out, err := json.Marshal(&g)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(goldenTableRel), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(goldenTableRel, out, 0o644); err != nil {
		t.Fatal(err)
	}
	return out
}

func mustAtoi(s string) int {
	n := 0
	for _, r := range s {
		n = n*10 + int(r-'0')
	}
	return n
}

// --- catalog-level docs/02 literal spot checks ------------------------------------------------

func TestCatalogLiteralSpotChecks(t *testing.T) {
	s, err := DecodeSettings(readDefaultCatalog(t))
	if err != nil {
		t.Fatal(err)
	}
	by := func(name string) *domain.Preset {
		p := s.PresetByName(name)
		if p == nil {
			t.Fatalf("preset %q not found", name)
		}
		return p
	}
	// Row 1: To Mkv XML overrides code defaults 28→30 and 128→155.
	mkv := by("To Mkv")
	if mkv.Settings["VideoQuality"] != "30" || mkv.Settings["AudioBitrate"] != "155" {
		t.Errorf("row 1 overrides: %v", mkv.Settings)
	}
	if mkv.InputTypes[0] != "3gp" || mkv.InputTypes[12] != "gif" || len(mkv.InputTypes) != 17 {
		t.Errorf("row 1 input order (3gp first, gif at index 12): %v", mkv.InputTypes)
	}
	// Row 2: To Mp4 puts gif FIRST with 17 entries.
	mp4 := by("To Mp4")
	if mp4.InputTypes[0] != "gif" || len(mp4.InputTypes) != 17 {
		t.Errorf("row 2 order: %v", mp4.InputTypes)
	}
	// Row 7: To Gif keeps xcf (Misc-forcing parity gap per docs/00 § 7.5: xcf stays in data).
	if !containsExact(by("To Gif").InputTypes, "xcf") {
		t.Errorf("xcf must survive in To Gif")
	}
	// Row 14: DVD template literal backslash.
	if got := by("Extract DVD to Mp4").OutputFileNameTemplate; got != `(p:v)DVD Extraction\(f)` {
		t.Errorf("row 14 template: %q", got)
	}
	// Row 24: paged template tokens.
	if got := by("To Png (paged)").OutputFileNameTemplate; got != "(p)(f) (n:i) of (n:c)" {
		t.Errorf("row 24 template: %q", got)
	}
	// Rows 27/28: Ico and Pdf carry zero settings elements.
	if len(by("To Ico").Settings) != 0 || len(by("To Pdf").Settings) != 0 {
		t.Errorf("Ico/Pdf must have empty dictionaries")
	}
	// Rows 45/49: custom command literals incl. the double space (source lines 1304).
	c720 := by("Scale 720p/To Mkv").Settings["FFMPEGCustomCommand"]
	if c720 != `-c:v libx264 -preset medium -crf 21 -c:a aac -qscale:a 1.3 -vf "scale=1280:720,format=yuv420p"` {
		t.Errorf("row 45 custom command: %q", c720)
	}
	avi := by("Scale 720p/To Avi").Settings["FFMPEGCustomCommand"]
	if !strings.Contains(avi, "-qscale:a 2  -id3v2_version 3") {
		t.Errorf("row 49 double space lost: %q", avi)
	}
	if by("Scale 720p/To Mkv").Settings["EnableFFMPEGCustomCommand"] != "True" {
		t.Errorf("row 45 enable flag")
	}
	// Row 50: distinct ordering with ogv moved to position 15 (index 14).
	r50 := by("Scale 1080p/To Mkv").InputTypes
	if r50[14] != "ogv" {
		t.Errorf("row 50 ordering: %v", r50)
	}
	// Rows 73-76: rubberband pitch constants.
	if got := by("Tempo - Pitch/To Mp3 (pitched -1st)").Settings["FFMPEGCustomCommand"]; !strings.Contains(got, "rubberband=pitch=0.9438743126816935") {
		t.Errorf("row 75 constant: %q", got)
	}
	// Folder groups: root 28, Scale 75% 8, Scale 25% 8, Scale 720p 5, Scale 1080p 5,
	// Rotate left 9, Rotate right 9, Tempo - Pitch 4 (docs/02 § 3.3).
	counts := map[string]int{}
	for _, p := range s.Presets {
		counts[strings.Join(p.ParentFoldersNames, "/")]++
	}
	want := map[string]int{"": 28, "Scale 75%": 8, "Scale 25%": 8, "Scale 720p": 5,
		"Scale 1080p": 5, "Rotate left": 9, "Rotate right": 9, "Tempo - Pitch": 4}
	if !reflect.DeepEqual(counts, want) {
		t.Errorf("folder group counts: %v", counts)
	}
}

func containsExact(list []string, want string) bool {
	for _, s := range list {
		if s == want {
			return true
		}
	}
	return false
}

// --- store: paths, load policies, merge, save -------------------------------------------------

type tempStore struct {
	t     *testing.T
	root  string // fake LOCALAPPDATA
	app   string // fake install dir
	store *Store
}

func newTempStore(t *testing.T, embedded []byte) *tempStore {
	t.Helper()
	root := t.TempDir()
	app := filepath.Join(root, "install")
	if err := os.MkdirAll(app, 0o755); err != nil {
		t.Fatal(err)
	}
	ts := &tempStore{t: t, root: root, app: app}
	ts.store = New(Options{
		EmbeddedDefaultSettings: embedded,
		LocalAppDataDir:         root,
		ExePath:                 filepath.Join(app, "gconverter.exe"),
		HKCUSubkey:              `Software\GConverterTest` + t.Name(),
	})
	return ts
}

func (ts *tempStore) cleanupRegistry() {
	if err := hkcuDeleteSubkey(ts.store.opts.HKCUSubkey); err != nil {
		ts.t.Logf("hkcu test cleanup: %v", err)
	}
}

func TestPathsResolveLikeLegacy(t *testing.T) {
	ts := newTempStore(t, readDefaultCatalog(t))
	defer ts.cleanupRegistry()
	p, err := ts.store.Paths()
	if err != nil {
		t.Fatal(err)
	}
	if p.UserSettingsXML != filepath.Join(ts.root, "FileConverter", "Settings.user.xml") {
		t.Errorf("user path: %s", p.UserSettingsXML)
	}
	if p.TempSettingsXML != filepath.Join(ts.root, "FileConverter", "Settings.temp.xml") {
		t.Errorf("temp path: %s", p.TempSettingsXML)
	}
	if p.RegistryXML != filepath.Join(ts.root, "FileConverter", "Registry.xml") {
		t.Errorf("registry path: %s", p.RegistryXML)
	}
	if p.DiagnosticsDir != filepath.Join(ts.root, "FileConverter") {
		t.Errorf("diagnostics dir: %s", p.DiagnosticsDir)
	}
	if p.AppDir != ts.app {
		t.Errorf("app dir: %s", p.AppDir)
	}
	if p.DefaultSettingsXML != filepath.Join(ts.app, "Settings.default.xml") {
		t.Errorf("default path: %s", p.DefaultSettingsXML)
	}
	// GetUserDataFolderPath side effect: directory created (docs/02 § 1.1).
	if st, err := os.Stat(filepath.Join(ts.root, "FileConverter")); err != nil || !st.IsDir() {
		t.Errorf("user data dir must be created by resolution")
	}
}

func TestLoadFallsBackToEmbedded(t *testing.T) {
	ts := newTempStore(t, readDefaultCatalog(t))
	defer ts.cleanupRegistry()
	s, err := ts.store.Load(context.Background(), domain.CorruptAsk)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Presets) != 76 {
		t.Fatalf("embedded load presets: %d", len(s.Presets))
	}
	// First run never writes Settings.user.xml (docs/02 § 1.4 last bullet).
	if _, err := os.Stat(filepath.Join(ts.root, "FileConverter", "Settings.user.xml")); err == nil {
		t.Errorf("Load must NOT create the user file")
	}
}

func TestLoadPrefersUserFile(t *testing.T) {
	ts := newTempStore(t, readDefaultCatalog(t))
	defer ts.cleanupRegistry()
	paths, _ := ts.store.Paths()
	userDoc := minimalDoc(` SerializationVersion="4">
      <ConversionPreset Name="Mine" OutputType="Mp3" IsDefaultSettings="false">
        <InputTypes>mp3</InputTypes>
        <Settings Key="AudioBitrate" Value="42" />
      </ConversionPreset>
    </Settings>`)
	if err := os.WriteFile(paths.UserSettingsXML, userDoc, 0o644); err != nil {
		t.Fatal(err)
	}
	s, err := ts.store.Load(context.Background(), domain.CorruptAsk)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Presets) != 1 || s.Presets[0].FullName != "Mine" || s.Presets[0].Settings["AudioBitrate"] != "42" {
		t.Fatalf("user file must load verbatim without default merge: %+v", s.Presets)
	}
}

func TestLoadPrefersInstallDirOverEmbedded(t *testing.T) {
	embedded := minimalDoc(` SerializationVersion="4">
      <ConversionPreset Name="Embedded" OutputType="Mp3" IsDefaultSettings="true"><InputTypes>mp3</InputTypes></ConversionPreset>
    </Settings>`)
	ts := newTempStore(t, embedded)
	defer ts.cleanupRegistry()
	installDoc := minimalDoc(` SerializationVersion="4">
      <ConversionPreset Name="Installed" OutputType="Mp3" IsDefaultSettings="true"><InputTypes>mp3</InputTypes></ConversionPreset>
    </Settings>`)
	if err := os.WriteFile(filepath.Join(ts.app, "Settings.default.xml"), installDoc, 0o644); err != nil {
		t.Fatal(err)
	}
	s, err := ts.store.Load(context.Background(), domain.CorruptFail)
	if err != nil {
		t.Fatal(err)
	}
	if s.Presets[0].FullName != "Installed" {
		t.Errorf("resolution order user > install dir > embedded violated: %s", s.Presets[0].FullName)
	}
}

func TestCorruptUserFilePolicies(t *testing.T) {
	good := readDefaultCatalog(t)

	t.Run("CorruptFail keeps file and reports sentinel", func(t *testing.T) {
		ts := newTempStore(t, good)
		defer ts.cleanupRegistry()
		paths, _ := ts.store.Paths()
		os.WriteFile(paths.UserSettingsXML, []byte("<Settings><broken"), 0o644)
		_, err := ts.store.Load(context.Background(), domain.CorruptFail)
		if !errors.Is(err, ErrCorruptUserSettings) {
			t.Fatalf("want ErrCorruptUserSettings, got %v", err)
		}
		if _, err := os.Stat(paths.UserSettingsXML); err != nil {
			t.Errorf("CorruptFail must NOT delete the file")
		}
	})

	t.Run("CorruptAsk behaves like fail (frontend decides)", func(t *testing.T) {
		ts := newTempStore(t, good)
		defer ts.cleanupRegistry()
		paths, _ := ts.store.Paths()
		os.WriteFile(paths.UserSettingsXML, []byte("<Settings><broken"), 0o644)
		_, err := ts.store.Load(context.Background(), domain.CorruptAsk)
		if !errors.Is(err, ErrCorruptUserSettings) {
			t.Fatalf("got %v", err)
		}
		if _, err := os.Stat(paths.UserSettingsXML); err != nil {
			t.Errorf("CorruptAsk must NOT delete either")
		}
	})

	t.Run("CorruptDeleteAndRebuild deletes and rebuilds", func(t *testing.T) {
		ts := newTempStore(t, good)
		defer ts.cleanupRegistry()
		paths, _ := ts.store.Paths()
		os.WriteFile(paths.UserSettingsXML, []byte("<Settings><broken"), 0o644)
		s, err := ts.store.Load(context.Background(), domain.CorruptDeleteAndRebuild)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(paths.UserSettingsXML); err == nil {
			t.Errorf("corrupt file must be deleted")
		}
		if len(s.Presets) != 76 {
			t.Errorf("rebuilt presets: %d", len(s.Presets))
		}
	})
}

func TestSaveFlowUsesTempFileAndNeverTruncates(t *testing.T) {
	ts := newTempStore(t, readDefaultCatalog(t))
	defer ts.cleanupRegistry()
	ctx := context.Background()
	s, err := ts.store.Load(ctx, domain.CorruptFail)
	if err != nil {
		t.Fatal(err)
	}
	// Poison a preset with an irrelevant key — Save must Clean() it away (docs/02 § 2.4).
	s.Presets[0].Settings["AudioEncodingMode"] = "Mp3VBR" // irrelevant to Mkv, survives only pre-Clean

	if err := ts.store.Save(ctx, s); err != nil {
		t.Fatal(err)
	}
	paths, _ := ts.store.Paths()
	if _, err := os.Stat(paths.TempSettingsXML); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("temp file must be consumed by the rename")
	}
	reloaded, err := ts.store.Load(ctx, domain.CorruptFail)
	if err != nil {
		t.Fatal(err)
	}
	if _, has := reloaded.Presets[0].Settings["AudioEncodingMode"]; has {
		t.Errorf("Save must Clean() irrelevant keys (docs/02 § 2.4 Clean consequence)")
	}
	// Round-trip stability at the STORE level: encode(load(saved)) == bytes on disk.
	data, _ := os.ReadFile(paths.UserSettingsXML)
	again, err := EncodeSettings(reloaded)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != string(again) {
		t.Errorf("saved file not byte-stable across load/save")
	}
}

func TestRevertDiscardsInMemoryEdits(t *testing.T) {
	ts := newTempStore(t, readDefaultCatalog(t))
	defer ts.cleanupRegistry()
	ctx := context.Background()
	s, err := ts.store.Load(ctx, domain.CorruptFail)
	if err != nil {
		t.Fatal(err)
	}
	s.Presets[0].Settings["VideoQuality"] = "999"
	back, err := ts.store.Revert(ctx)
	if err != nil {
		t.Fatal(err)
	}
	// No save happened, so the user file never existed; Revert reloads the embedded catalog.
	if back.Presets[0].Settings["VideoQuality"] != "30" {
		t.Errorf("Revert must discard edits: %v", back.Presets[0].Settings)
	}
}

func TestMergeSemanticsWholePresetFirstWins(t *testing.T) {
	user := minimalDoc(` SerializationVersion="4">
      <ConversionPreset Name="To Mp3" OutputType="Mp3" IsDefaultSettings="true">
        <InputTypes>mp3</InputTypes><Settings Key="AudioBitrate" Value="320" />
      </ConversionPreset>
      <ConversionPreset Name="Dup" OutputType="Mp3" IsDefaultSettings="false"><InputTypes>mp3</InputTypes></ConversionPreset>
      <ConversionPreset Name="Dup" OutputType="Ogg" IsDefaultSettings="false"><InputTypes>ogg</InputTypes></ConversionPreset>
    </Settings>`)
	defaults := minimalDoc(` SerializationVersion="4">
      <ConversionPreset Name="To Mp3" OutputType="Mp3" IsDefaultSettings="true">
        <InputTypes>mp3</InputTypes><Settings Key="AudioBitrate" Value="190" />
      </ConversionPreset>
      <ConversionPreset Name="Dup" OutputType="Avi" IsDefaultSettings="false"><InputTypes>avi</InputTypes></ConversionPreset>
      <ConversionPreset Name="New" OutputType="Aac" IsDefaultSettings="true"><InputTypes>aac</InputTypes></ConversionPreset>
    </Settings>`)
	u, err := DecodeSettings(user)
	if err != nil {
		t.Fatal(err)
	}
	d, err := DecodeSettings(defaults)
	if err != nil {
		t.Fatal(err)
	}
	Merge(u, d)
	// 3 user + only "New" appended; the duplicate "Dup" of defaults is skipped (name present).
	if len(u.Presets) != 4 {
		t.Fatalf("merge count: %d", len(u.Presets))
	}
	// Whole-preset precedence: user's To Mp3 keeps 320, not the default 190.
	if u.PresetByName("To Mp3").Settings["AudioBitrate"] != "320" {
		t.Errorf("per-key merge leaked — must be whole-preset")
	}
	// First occurrence wins for duplicates (GetPresetFromName → Mp3 Dup, not the user's Ogg).
	first := u.PresetByName("Dup")
	if first.OutputType != domain.OutputMp3 {
		t.Errorf("first match must win: %v", first.OutputType)
	}
	// Both Dups coexist in the list (serializer keeps duplicates, docs/02 § 3.4).
	n := 0
	for _, p := range u.Presets {
		if p.FullName == "Dup" {
			n++
		}
	}
	if n != 2 {
		t.Errorf("duplicate-name data rule violated: %d", n)
	}
	// nil source is a no-op.
	Merge(u, nil)
}

// --- PresetSamples import (legacy ground truth, read-only, relative) ----------------------------

func TestImportLegacyPresetSamples(t *testing.T) {
	samples := []struct {
		file   string
		name   string
		output domain.OutputType
	}{
		{"To24fpsMp4.xml", "To Mp4 (24fps)", domain.OutputMp4},
		{"To48kSampleRateWav.xml", "To 48k sample rate Wav", domain.OutputWav},
		{"ToLowBitrateMp3.xml", "To low bitrate Mp3", domain.OutputMp3},
	}
	for _, sm := range samples {
		path := filepath.Join(presetSamplesRel, sm.file)
		if _, err := os.Stat(path); err != nil {
			t.Skipf("legacy sample not reachable: %v", err)
		}
		ts := newTempStore(t, nil)
		ps, err := ts.store.ImportPresets(context.Background(), path)
		if err != nil {
			t.Fatalf("%s: %v", sm.file, err)
		}
		if len(ps) != 1 {
			t.Fatalf("%s: presets %d", sm.file, len(ps))
		}
		p := ps[0]
		if p.FullName != sm.name || p.OutputType != sm.output {
			t.Errorf("%s: identity %q/%v", sm.file, p.FullName, p.OutputType)
		}
		if p.IsDefaultSettings {
			t.Errorf("%s: exported samples carry IsDefaultSettings=false", sm.file)
		}
		// Round-trip the imported preset through an export and re-import.
		out := filepath.Join(t.TempDir(), sm.file)
		if err := ts.store.ExportPresets(context.Background(), out, ps); err != nil {
			t.Fatal(err)
		}
		again, err := ts.store.ImportPresets(context.Background(), out)
		if err != nil {
			t.Fatalf("%s reimport: %v", sm.file, err)
		}
		if !reflect.DeepEqual(p, again[0]) {
			t.Errorf("%s round-trip mismatch:\n%+v\n%+v", sm.file, p, again[0])
		}
		ts.cleanupRegistry()
	}
}

func TestImportDoesNotRunMigrations(t *testing.T) {
	// docs/02 § 2.7 point 4: an import file is NOT a Settings document — the migrator never sees
	// it. A v1-style comma scale must survive verbatim inside a <Presets> file.
	doc := `<Presets xmlns:xsd="http://www.w3.org/2001/XMLSchema" xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance">
    <ConversionPreset Name="P" OutputType="Jpg" IsDefaultSettings="false">
        <InputTypes>png</InputTypes>
        <Settings Key="ImageScale" Value="0,75" />
    </ConversionPreset>
</Presets>`
	path := filepath.Join(t.TempDir(), "comma.xml")
	if err := os.WriteFile(path, []byte(doc), 0o644); err != nil {
		t.Fatal(err)
	}
	ts := newTempStore(t, nil)
	defer ts.cleanupRegistry()
	ps, err := ts.store.ImportPresets(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	if ps[0].Settings["ImageScale"] != "0,75" {
		t.Errorf("import must not run R2: %q", ps[0].Settings["ImageScale"])
	}
}

// --- post-install (R9) ----------------------------------------------------------------------

func TestPostInstallInitRefreshesCatalog(t *testing.T) {
	defaults := minimalDoc(` SerializationVersion="4">
      <ConversionPreset Name="To Mp3" OutputType="Mp3" IsDefaultSettings="true">
        <InputTypes>mp3</InputTypes><Settings Key="AudioBitrate" Value="190" />
      </ConversionPreset>
      <ConversionPreset Name="New" OutputType="Aac" IsDefaultSettings="true"><InputTypes>aac</InputTypes></ConversionPreset>
    </Settings>`)
	ts := newTempStore(t, defaults)
	defer ts.cleanupRegistry()
	paths, _ := ts.store.Paths()

	// A v2 user file: two default-flagged presets (one customized, one renamed to shadow), one
	// user preset, legacy Bitrate key + spaced video speed to exercise R1/R4 together.
	user := minimalDoc(` SerializationVersion="2">
      <ConversionPreset Name="To Mp3" OutputType="Mp3" IsDefaultSettings="true">
        <InputTypes>mp3</InputTypes><Settings Key="Bitrate" Value="999" />
      </ConversionPreset>
      <ConversionPreset Name="Renamed default" OutputType="Ogg" IsDefaultSettings="true">
        <InputTypes>ogg</InputTypes><Settings Key="VideoEncodingSpeed" Value="Ultra Fast" />
      </ConversionPreset>
      <ConversionPreset Name="User own" OutputType="Flac" IsDefaultSettings="false"><InputTypes>flac</InputTypes></ConversionPreset>
    </Settings>`)
	// The "Renamed default" preset carries a key that only Mkv/Mp4/Avi… video types seed:
	// Ogg does NOT seed VideoEncodingSpeed, so it is dropped by R6 — use Mp4 for the R1 assertion.
	user = []byte(strings.Replace(string(user), `OutputType="Ogg"`, `OutputType="Avi"`, 1))
	user = []byte(strings.Replace(string(user), `<InputTypes>ogg</InputTypes>`, `<InputTypes>avi</InputTypes>`, 1))
	if err := os.WriteFile(paths.UserSettingsXML, user, 0o644); err != nil {
		t.Fatal(err)
	}

	ok, err := ts.store.PostInstallInit(context.Background())
	if err != nil || !ok {
		t.Fatalf("post-install: ok=%v err=%v", ok, err)
	}

	data, err := os.ReadFile(paths.UserSettingsXML)
	if err != nil {
		t.Fatal(err)
	}
	saved, err := DecodeSettings(data)
	if err != nil {
		t.Fatal(err)
	}
	// R9: default-flagged presets removed and re-appended fresh from the catalog.
	mp3 := saved.PresetByName("To Mp3")
	if mp3 == nil || !mp3.IsDefaultSettings || mp3.Settings["AudioBitrate"] != "190" {
		t.Errorf("default preset must be replaced by catalog copy: %+v", mp3)
	}
	if saved.PresetByName("Renamed default") != nil {
		t.Errorf("flagged preset must be dropped even if customized")
	}
	if saved.PresetByName("User own") == nil {
		t.Errorf("user preset (IsDefaultSettings=false) must survive")
	}
	if saved.PresetByName("New") == nil {
		t.Errorf("missing catalog preset must be appended")
	}
	// R10: stamp + persistence.
	if saved.SerializationVersion != domain.SettingsSchemaVersion {
		t.Errorf("version stamp: %d", saved.SerializationVersion)
	}
	if _, err := os.Stat(paths.TempSettingsXML); err == nil {
		t.Errorf("temp file left behind")
	}
}

func TestPostInstallInitSilentCorruptDelete(t *testing.T) {
	ts := newTempStore(t, readDefaultCatalog(t))
	defer ts.cleanupRegistry()
	paths, _ := ts.store.Paths()
	os.WriteFile(paths.UserSettingsXML, []byte("<<corrupt"), 0o644)
	ok, err := ts.store.PostInstallInit(context.Background())
	if err != nil || !ok {
		t.Fatalf("post-install must survive corrupt user file: ok=%v err=%v", ok, err)
	}
	s, err := DecodeSettings(mustRead(t, paths.UserSettingsXML))
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Presets) != 76 {
		t.Errorf("rebuilt catalog presets: %d", len(s.Presets))
	}
}

func TestPostInstallInitFailsWithoutAnyDefaults(t *testing.T) {
	ts := newTempStore(t, nil)
	defer ts.cleanupRegistry()
	// No embedded bytes, no install-dir file, and the dev-relative fallback only resolves when
	// the workspace layout exists — force the pure failure by clearing the option AFTER New and
	// pointing the app dir at an empty dir (already is) and making the relative fallback fail by
	// running from a different working directory is too invasive; instead verify the documented
	// sentinel when embedded+install are empty AND relative fallback absent.
	if _, err := os.Stat(defaultCatalogRel); err == nil {
		t.Skip("dev checkout present: fallback path is valid, nothing to fail")
	}
	ok, err := ts.store.PostInstallInit(context.Background())
	if ok || !errors.Is(err, ErrDefaultSettingsMissing) {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
}

func mustRead(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// --- CRUD + folder model ---------------------------------------------------------------------

func TestPresetCRUDAndFolders(t *testing.T) {
	ts := newTempStore(t, readDefaultCatalog(t))
	defer ts.cleanupRegistry()
	ctx := context.Background()
	s, err := ts.store.Load(ctx, domain.CorruptFail)
	if err != nil {
		t.Fatal(err)
	}

	// Exact legacy lookup semantics.
	if ts.store.PresetByFullName("to mp4") != nil {
		t.Errorf("lookup must be case-sensitive")
	}
	if ts.store.PresetByFullName("To Mp4") == nil {
		t.Errorf("lookup must hit the whole FullName")
	}
	if ts.store.PresetByFullName("Mp4") != nil {
		t.Errorf("short name must not match")
	}

	// Unique new-preset naming (SettingsViewModel.cs:559-566).
	if got := ts.store.UniquePresetName("", "New preset"); got != "New preset" {
		t.Errorf("free name: %q", got)
	}
	seed := domain.NewPreset("New preset", domain.OutputMp3, "mp3")
	if err := ts.store.AddPreset(seed); err != nil {
		t.Fatal(err)
	}
	if got := ts.store.UniquePresetName("", "New preset"); got != "New preset (2)" {
		t.Errorf("collision loop: %q", got)
	}
	second := domain.NewPreset("New preset (2)", domain.OutputMp3, "mp3")
	ts.store.AddPreset(second)
	if got := ts.store.UniquePresetName("", "New preset"); got != "New preset (3)" {
		t.Errorf("collision loop 3: %q", got)
	}
	// Sibling check is folder-local: inside a folder the name is free again.
	if got := ts.store.UniquePresetName("Scale 75%", "New preset"); got != "New preset" {
		t.Errorf("folder-local uniqueness: %q", got)
	}

	// Unique folder naming (SettingsViewModel.cs:510-517).
	if got := ts.store.UniqueFolderName("", "New folder"); got != "New folder" {
		t.Errorf("free folder: %q", got)
	}
	nested := domain.NewPreset("Zeta", domain.OutputMp3, "mp3")
	nested.FullName = "New folder/Zeta"
	nested.SplitFullName()
	ts.store.AddPreset(nested)
	if got := ts.store.UniqueFolderName("", "New folder"); got != "New folder (2)" {
		t.Errorf("folder collision loop: %q", got)
	}

	// SavePreset upsert + duplicate append rule.
	s.Presets = s.Presets[:len(s.Presets)-2] // drop the two test presets
	upd := s.Presets[0]
	if err := ts.store.SavePreset(upd); err != nil {
		t.Fatal(err)
	}
	dup := domain.NewPreset(upd.FullName, domain.OutputAvi, "avi")
	if err := ts.store.AddPreset(dup); err != nil {
		t.Fatal(err)
	}
	found := 0
	for _, p := range s.Presets {
		if p.FullName == upd.FullName {
			found++
		}
	}
	if found != 2 {
		t.Errorf("AddPreset must keep duplicates like the legacy serializer: %d", found)
	}
	if !ts.store.DeletePreset(upd.FullName) {
		t.Errorf("delete first match failed")
	}
	if ts.store.PresetByFullName(upd.FullName) == nil {
		t.Errorf("second duplicate must remain")
	}
	if ts.store.DeletePreset("nope/nope") {
		t.Errorf("delete of missing preset must report false")
	}

	// Rename.
	one := ts.store.PresetByFullName(upd.FullName)
	if err := ts.store.RenamePreset(upd.FullName, "Scale 75%/Renamed"); err != nil {
		t.Fatal(err)
	}
	if one.FullName != "Scale 75%/Renamed" || one.ShortName != "Renamed" ||
		strings.Join(one.ParentFoldersNames, "/") != "Scale 75%" {
		t.Errorf("rename re-split failed: %+v", one)
	}
	if err := ts.store.RenamePreset("Scale 75%/Renamed", "To Webp"); !errors.Is(err, ErrPresetNameExists) {
		t.Errorf("rename onto existing name must fail: %v", err)
	}

	// Folder model.
	folders := FolderPaths(s.Presets)
	fm := map[string]bool{}
	for _, f := range folders {
		fm[f] = true
	}
	for _, want := range []string{"Scale 75%", "Scale 25%", "Scale 720p", "Scale 1080p",
		"Rotate left", "Rotate right", "Tempo - Pitch"} {
		if !fm[want] {
			t.Errorf("folder %q missing from %v", want, folders)
		}
	}
	if got := PresetsInFolder(s.Presets, "Scale 75%", false); len(got) != 9 {
		t.Errorf("direct children of Scale 75%%: %d (8 defaults + Renamed)", len(got))
	}
	if got := PresetsInFolder(s.Presets, "Scale 75%", true); len(got) != 9 {
		t.Errorf("recursive children: %d", len(got))
	}
	rootCount := len(PresetsInFolder(s.Presets, "", false))
	if rootCount != 28 {
		t.Errorf("root direct presets: %d want 28", rootCount)
	}
}

// --- Registry.xml ---------------------------------------------------------------------------

func TestRegistryStoreRoundTripAndRules(t *testing.T) {
	ts := newTempStore(t, nil)
	defer ts.cleanupRegistry()
	ctx := context.Background()

	dir, _ := ts.store.Paths()
	// A pre-existing file with duplicates and a keyless entry (legacy rules, docs/02 § 2.5).
	pre := `<Registry xmlns:xsd="http://www.w3.org/2001/XMLSchema" xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance">
    <Entry Key="ImportInitialFolder">C:\Users\me\Documents</Entry>
    <Entry Key="ImportInitialFolder">D:\ignored</Entry>
    <Entry>NoKeyEntry</Entry>
    <Entry Key="LastUpdateCheckDate">133581172000000000</Entry>
</Registry>`
	if err := os.WriteFile(dir.RegistryXML, []byte(pre), 0o644); err != nil {
		t.Fatal(err)
	}

	v, err := ts.store.RegistryValue(ctx, domain.RegistryKeyImportInitialFolder)
	if err != nil {
		t.Fatal(err)
	}
	if v != `C:\Users\me\Documents` {
		t.Errorf("duplicate keys must keep FIRST: %q", v)
	}

	// FileTime conversion (UpgradeService.cs:56-63,83).
	ft, err := ParseFileTime("133581172000000000")
	if err != nil {
		t.Fatal(err)
	}
	if got := FormatFileTime(ft.UTC()); got != "133581172000000000" {
		// Local() round-trip may drift; re-parse the formatted value instead of string equality.
		again, err := ParseFileTime(got)
		if err != nil || !again.Equal(ft) {
			t.Errorf("filetime round trip: %q → %q (%v)", "133581172000000000", got, err)
		}
	}

	if err := ts.store.SetRegistryValue(ctx, "LastUpdateCheckDate", "133581173000000000"); err != nil {
		t.Fatal(err)
	}
	v, _ = ts.store.RegistryValue(ctx, "LastUpdateCheckDate")
	if v != "133581173000000000" {
		t.Errorf("set: %q", v)
	}
	saved, err := os.ReadFile(dir.RegistryXML)
	if err != nil {
		t.Fatal(err) // save-on-write is a documented deviation from finalizer-only legacy
	}
	if !strings.Contains(string(saved), `<Registry xmlns:xsd=`) ||
		!strings.Contains(string(saved), `<Entry Key="ImportInitialFolder">C:\Users\me\Documents</Entry>`) {
		t.Errorf("registry document shape:\n%s", saved)
	}

	// Missing key ⇒ empty string, no error.
	v, err = ts.store.RegistryValue(ctx, "NoSuchKey")
	if v != "" || err != nil {
		t.Errorf("missing key: %q %v", v, err)
	}
}

func TestRegistryCorruptStartsEmptyKeepsFile(t *testing.T) {
	ts := newTempStore(t, nil)
	defer ts.cleanupRegistry()
	paths, _ := ts.store.Paths()
	if err := os.WriteFile(paths.RegistryXML, []byte("<Registry><Entry"), 0o644); err != nil {
		t.Fatal(err)
	}
	var logged []string
	ts.store.opts.LogError = func(m string) { logged = append(logged, m) }
	ts.store.registryLoaded = false

	v, err := ts.store.RegistryValue(context.Background(), "Whatever")
	if err != nil {
		t.Fatalf("legacy parity: corrupt registry is tolerated, err=%v", err)
	}
	if v != "" {
		t.Errorf("value: %q", v)
	}
	if len(logged) == 0 || !strings.HasPrefix(logged[0], "Fail to load registry.") {
		t.Errorf("expected legacy log line, got %v", logged)
	}
	if _, err := os.Stat(paths.RegistryXML); err != nil {
		t.Errorf("registry file must NOT be auto-deleted")
	}
}

// --- HKCU (Windows only) ---------------------------------------------------------------------

func TestHKCUReadWrite(t *testing.T) {
	if os.Getenv("CI") != "" {
		t.Skip("registry writes disabled on CI runners")
	}
	ts := newTempStore(t, nil)
	defer ts.cleanupRegistry()

	// Fresh subkey: absent ⇒ defaults.
	if _, ok, _ := ts.store.InstallPath(); ok {
		t.Skip("test subkey unexpectedly already exists")
	}
	if ts.store.DisplayPresetIcons() {
		t.Errorf("absent DisplayPresetIcons must read false")
	}

	if err := ts.store.SetInstallPath(`C:\Program Files\GConverter\gconverter.exe`); err != nil {
		t.Fatalf("set Path: %v", err)
	}
	p, ok, err := ts.store.InstallPath()
	if err != nil || !ok || !strings.HasSuffix(p, "gconverter.exe") {
		t.Fatalf("read Path: %q ok=%v err=%v", p, ok, err)
	}

	if err := ts.store.SetDisplayPresetIcons(true); err != nil {
		t.Fatal(err)
	}
	if !ts.store.DisplayPresetIcons() {
		t.Errorf("toggle true not read back")
	}
	if err := ts.store.SetDisplayPresetIcons(false); err != nil {
		t.Fatal(err)
	}
	if ts.store.DisplayPresetIcons() {
		t.Errorf("toggle false not read back")
	}
}

func TestParseLegacyBool(t *testing.T) {
	for in, want := range map[string]bool{
		"true": true, "True": true, " TRUE ": true,
		"false": false, "garbage": false, "": false, "yes": false, "1": false,
	} {
		if got := ParseLegacyBool(in); got != want {
			t.Errorf("ParseLegacyBool(%q)=%v", in, got)
		}
	}
}
