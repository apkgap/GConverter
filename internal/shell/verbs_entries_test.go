package shell

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/apkgap/gconverter/assets"
	"github.com/apkgap/gconverter/internal/domain"
)

func filepathJoin(parts ...string) string { return filepath.Join(parts...) }

func ctxBackground() context.Context { return context.Background() }

func storeGetString(s Store, root Root, rel, name string) string {
	v, _ := s.GetString(root, rel, name)
	return v
}

// ---------------------------------------------------------------------------
// verbs.go — pure tree builder
// ---------------------------------------------------------------------------

func TestPDFCompressionExplorerVerb(t *testing.T) {
	const launcher = `C:\Program Files\GConverter\gconverter-launcher.exe`
	for _, class := range RootClasses {
		root := classRootRel(class) + `\shell\` + compressPDFItemKey
		values := map[string]string{}
		for _, entry := range BuildVerbTree(class, launcher, "", nil, false) {
			if entry.Key == root || entry.Key == commandRel(root) {
				values[entry.Key+"|"+entry.Name] = entry.Value
			}
		}
		if class != "*" {
			if len(values) != 0 {
				t.Fatalf("unexpected PDF verb for %s: %v", class, values)
			}
			continue
		}
		if got := values[root+"|AppliesTo"]; got != `System.FileExtension:=".pdf"` {
			t.Fatalf("PDF filter = %q", got)
		}
		if got, want := values[commandRel(root)+"|"], VerbCommandLine(launcher, domain.PDFCompressionPresetID); got != want {
			t.Fatalf("PDF command = %q, want %q", got, want)
		}
	}
}

func TestBuildVerbTreeShape(t *testing.T) {
	names := []string{"Audio/To Mp3", "Audio/Flac/To Flac", "To Webp", "To Webp"}
	tree := BuildVerbTree("*", `C:\bin\gconverter-launcher.exe`, `C:\bin\gconverter.exe`, names, false)

	def := map[string]string{}
	for _, e := range tree {
		def[e.Key+"|"+e.Name] = e.Value
	}

	// Full-tree shape (no 16-item deletion — package doc rule 3): the single root-level "To Webp"
	// is the collapsed one-item Images category (direct leaf 01); the catalog folder "Audio" keeps
	// its verbatim cascade after the category leaves. Cascading parents use MUIVerb + an EMPTY
	// SubCommands value and never a (Default) label.
	rootKey := classRootRel("*")
	checks := map[string]string{
		rootKey + `|MUIVerb`:                                               "GConverter",
		rootKey + `|SubCommands`:                                           "",
		rootKey + `\shell\01_To Webp|MUIVerb`:                              "To Webp",
		rootKey + `\shell\02_Audio|MUIVerb`:                                "Audio",
		rootKey + `\shell\02_Audio|SubCommands`:                            "",
		rootKey + `\shell\02_Audio\shell\01_To Mp3|MUIVerb`:                "To Mp3",
		rootKey + `\shell\02_Audio\shell\02_Flac|MUIVerb`:                  "Flac",
		rootKey + `\shell\02_Audio\shell\02_Flac|SubCommands`:              "",
		rootKey + `\shell\02_Audio\shell\02_Flac\shell\01_To Flac|MUIVerb`: "To Flac",
		rootKey + `\shell\` + ConfigureItemKey + `|MUIVerb`:                ConfigureItemLabel,
		rootKey + `\shell\` + ConfigureItemKey + `\command|`:               `"C:\bin\gconverter.exe" --settings`,
	}
	for key, want := range checks {
		if got, ok := def[key]; !ok || got != want {
			t.Fatalf("entry %q = %q (present=%v), want %q", key, got, ok, want)
		}
	}
	// The root is a PURE cascade parent: MUIVerb + SubCommands + shell children, and it owns NO
	// \command — a classic verb with both a command and submenu children never expands (the
	// reverted hotfix, package doc §1).
	if _, bad := def[rootKey+`\command|`]; bad {
		t.Fatalf(`root must NOT own a \command — submenu expansion regression (reverted hotfix)`)
	}
	for _, e := range tree {
		if e.Key == rootKey+`\command` {
			t.Fatalf("no root-level command entry may be emitted: %+v", e)
		}
	}
	if def[rootKey+`\shell\`+ConfigureItemKey+`\command|`] == "" ||
		!strings.Contains(def[rootKey+`\shell\`+ConfigureItemKey+`\command|`], "--settings") {
		t.Fatal("00_ConfigurePresets leaf must carry --settings (the only Settings entry point)")
	}
	if _, bad := def[rootKey+`\shell\02_Audio|`]; bad {
		t.Fatal("cascading folder key MUST NOT set (Default) — pure cascade parents only")
	}
	if _, bad := def[rootKey+`\shell\02_Audio\shell\02_Flac|`]; bad {
		t.Fatal("cascading nested folder key MUST NOT set (Default)")
	}

	want := `"C:\bin\gconverter-launcher.exe" --conversion-preset "Audio/To Mp3" "%1"`
	if def[rootKey+`\shell\02_Audio\shell\01_To Mp3\command|`] != want {
		t.Fatalf("preset command = %q, want %q",
			def[rootKey+`\shell\02_Audio\shell\01_To Mp3\command|`], want)
	}

	// The rebrand moved the tree: no entry may reference the legacy shell key at all.
	for _, e := range tree {
		if strings.EqualFold(e.Key, `Classes\*\shell\FileConverter`) ||
			strings.HasPrefix(strings.ToLower(e.Key), strings.ToLower(`Classes\*\shell\FileConverter\`)) {
			t.Fatalf("verb tree must live under shell\\GConverter only, got key %q", e.Key)
		}
	}

	// duplicate full name kept once; no Extended keyword for "*"; no Icon values when disabled.
	count := 0
	for _, e := range tree {
		if e.Key == rootKey+`\shell\01_To Webp` && e.Name == MUIVerbValueName {
			count++
		}
		if e.Name == ExtendedValueName {
			t.Fatalf("files class must not carry the Extended keyword: %+v", e)
		}
		if e.Name == IconValueName && e.Key != rootKey {
			t.Fatalf("leaf/folder Icon entries must be absent when DisplayPresetIcons is off: %+v", e)
		}
	}
	if count != 1 {
		t.Fatalf("duplicate preset emitted %d times", count)
	}
}

// ---------------------------------------------------------------------------
// full-tree registration contract (the retired 16-item cap regression)
// ---------------------------------------------------------------------------

// childKeys lists the sorted direct menu children of a cascade parent (NN_ prefixes make the
// sorted enumeration equal the intended usage order — what classic menus and the Win11 clip both
// read).
func childKeys(tree []VerbEntry, parent string) []string {
	set := map[string]bool{}
	prefix := parent + `\shell\`
	for _, e := range tree {
		if !strings.HasPrefix(e.Key, prefix) {
			continue
		}
		rest := e.Key[len(prefix):]
		if i := strings.Index(rest, `\`); i >= 0 {
			rest = rest[:i]
		}
		set[rest] = true
	}
	out := make([]string, 0, len(set))
	for k := range set {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// registeredPresets extracts every preset FullName reachable through a leaf command line.
func registeredPresets(tree []VerbEntry) map[string]bool {
	out := map[string]bool{}
	for _, e := range tree {
		if e.Name != DefaultRegValue || !strings.HasSuffix(e.Key, `\command`) {
			continue
		}
		i := strings.Index(e.Value, `--conversion-preset "`)
		if i < 0 {
			continue // ConfigurePresets (--settings)
		}
		rest := e.Value[i+len(`--conversion-preset "`):]
		if j := strings.Index(rest, `" `); j >= 0 && rest[:j] != domain.PDFCompressionPresetID {
			out[rest[:j]] = true
		}
	}
	return out
}

func TestBuildVerbTreeRegistersEveryPresetNoDeletion(t *testing.T) {
	// The retired buildBalancedCompactTree SILENTLY DROPPED every preset beyond a bogus 16-node
	// cumulative budget (live: 76-preset catalog → 12 presets + Configure). The full tree must
	// register all of them again, grouped and numbered usage-first so the Win11 clip keeps the
	// useful subset.
	names := []string{
		"To Ico", "To Gif", "To Avif", "To Webp", "To Png", "To Jpg",
		"To Ogv", "To Webm", "To Mp4", "To Mkv", "To Avi", "To Mp4 (low quality)",
		"To Aac", "To Ogg", "To Wav", "To Flac", "To Mp3",
		"To Pdf", "Extract DVD to Mp4",
		"Scale 50%/To Webp", "Scale 50%/To Jpg", "Rotate left/To Jpg",
	}
	tree := BuildVerbTree("*", `C:\bin\gconverter-launcher.exe`, `C:\bin\gconverter.exe`, names, false)
	rootKey := classRootRel("*")

	// 1) NOTHING dropped: all 22 presets (2× the old cap) reach a leaf command.
	reg := registeredPresets(tree)
	for _, n := range names {
		if !reg[n] {
			t.Fatalf("preset %q silently dropped from the menu tree", n)
		}
	}
	if len(reg) != len(names) {
		t.Fatalf("registered preset leaves = %d, want %d", len(reg), len(names))
	}

	// 2) Root-level ordering: category groups first (Images 01, Video 02, Audio 03, collapsed
	//    single To Pdf 04), then remaining groups alphabetically (Extract leaf 05 < Rotate left
	//    06 < Scale 50% 07), Settings at 00 ahead of all categories.
	wantRoot := []string{
		ConfigureItemKey, compressPDFItemKey, "01_Images", "02_Video", "03_Audio", "04_To Pdf", "05_Extract DVD to Mp4",
		"06_Rotate left", "07_Scale 50%",
	}
	if got := childKeys(tree, rootKey); strings.Join(got, " | ") != strings.Join(wantRoot, " | ") {
		t.Fatalf("root children = %v, want %v", got, wantRoot)
	}

	// 3) Most-used-first numbering inside the groups: Webp/Png/Jpg/Gif/Avif lead Images at 01–05
	//    (Ico last), Mp4/Mkv/Webm/Avi/Ogv lead Video; folder cascades keep catalog order.
	wantImgs := []string{"01_To Webp", "02_To Png", "03_To Jpg", "04_To Gif", "05_To Avif", "06_To Ico"}
	if got := childKeys(tree, rootKey+`\shell\01_Images`); strings.Join(got, " | ") != strings.Join(wantImgs, " | ") {
		t.Fatalf("Images leaves = %v, want %v", got, wantImgs)
	}
	wantVids := []string{"01_To Mp4", "02_To Mkv", "03_To Webm", "04_To Avi", "05_To Ogv", "06_To Mp4 (low quality)"}
	if got := childKeys(tree, rootKey+`\shell\02_Video`); strings.Join(got, " | ") != strings.Join(wantVids, " | ") {
		t.Fatalf("Video leaves = %v, want %v", got, wantVids)
	}
	wantScale := []string{"01_To Webp", "02_To Jpg"}
	if got := childKeys(tree, rootKey+`\shell\07_Scale 50%`); strings.Join(got, " | ") != strings.Join(wantScale, " | ") {
		t.Fatalf("Scale 50%% cascade leaves (catalog order) = %v, want %v", got, wantScale)
	}

	// 4) The collapsed single-item groups stay direct leaves carrying their own commands.
	def := map[string]string{}
	for _, e := range tree {
		def[e.Key+"|"+e.Name] = e.Value
	}
	if v := def[rootKey+`\shell\04_To Pdf\command|`]; !strings.Contains(v, `--conversion-preset "To Pdf"`) {
		t.Fatalf("To Pdf direct leaf command = %q", v)
	}
	if v := def[rootKey+`\shell\05_Extract DVD to Mp4\command|`]; !strings.Contains(v, `--conversion-preset "Extract DVD to Mp4"`) {
		t.Fatalf("single Extract preset must be a direct leaf, command = %q", v)
	}
}

func TestBuildVerbTreeRealCatalogAllPresetsRegistered(t *testing.T) {
	// The shipped catalog (embedded default == user settings merge, 76 presets) must produce a
	// menu leaf for EVERY preset — the exact content that the retired cap deleted live on 2026-11-29
	// (Scale folders, Rotate left/right ×18, Tempo-Pitch, DVD/CDA extracts, Ogg/Aac/Avi…).
	var doc settingsRefs
	if err := xml.Unmarshal(assets.SettingsDefaultXML, &doc); err != nil {
		t.Fatalf("embedded default catalog unreadable: %v", err)
	}
	names := make([]string, 0, len(doc.Presets))
	seen := map[string]bool{}
	for _, p := range doc.Presets {
		if !seen[p.FullName] {
			seen[p.FullName] = true
			names = append(names, p.FullName)
		}
	}
	if len(names) != 76 {
		t.Fatalf("embedded catalog preset count = %d, want 76 (assets doc)", len(names))
	}

	tree := BuildVerbTree("*", `C:\bin\gconverter-launcher.exe`, `C:\bin\gconverter.exe`, names, false)
	rootKey := classRootRel("*")
	reg := registeredPresets(tree)
	for _, n := range names {
		if !reg[n] {
			t.Fatalf("catalog preset %q missing from the registered menu tree", n)
		}
	}
	if len(reg) != 76 {
		t.Fatalf("registered preset leaves = %d, want 76", len(reg))
	}

	// Root children + the restored folder cascades (the regression's headline victims).
	wantRoot := []string{
		ConfigureItemKey, compressPDFItemKey, "01_Images", "02_Video", "03_Audio", "04_To Pdf", "05_Extract",
		"06_Rotate left", "07_Rotate right", "08_Scale 1080p", "09_Scale 25%",
		"10_Scale 720p", "11_Scale 75%", "12_Tempo - Pitch",
	}
	if got := childKeys(tree, rootKey); strings.Join(got, " | ") != strings.Join(wantRoot, " | ") {
		t.Fatalf("root children = %v, want %v", got, wantRoot)
	}
	if got := childKeys(tree, rootKey+`\shell\01_Images`); got[0] != "01_To Webp" || got[4] != "05_To Avif" || len(got) != 8 {
		t.Fatalf("Images group leaves = %v, want 8 with Webp/Png/Jpg/Gif/Avif at 01–05", got)
	}
	if got := childKeys(tree, rootKey+`\shell\05_Extract`); len(got) != 8 || got[0] != "01_Extract DVD to Mp4" {
		t.Fatalf("Extract group = %v, want the 8 DVD/CDA presets in catalog order", got)
	}
	if got := childKeys(tree, rootKey+`\shell\11_Scale 75%`); len(got) != 8 || got[6] != "07_To Webp" {
		t.Fatalf("Scale 75%% cascade = %v, want catalog order (To Webp at 07)", got)
	}
	if got := childKeys(tree, rootKey+`\shell\12_Tempo - Pitch`); len(got) != 4 {
		t.Fatalf("Tempo - Pitch cascade = %v, want the 4 presets", got)
	}
	def := map[string]string{}
	for _, e := range tree {
		def[e.Key+"|"+e.Name] = e.Value
	}
	if v := def[rootKey+`\shell\11_Scale 75%\shell\01_To Mkv\command|`]; !strings.Contains(v, `--conversion-preset "Scale 75%/To Mkv"`) {
		t.Fatalf("Scale 75%% leaf command = %q", v)
	}
	if v := def[rootKey+`\shell\06_Rotate left\shell\02_To Mp4\command|`]; !strings.Contains(v, `--conversion-preset "Rotate left/To Mp4"`) {
		t.Fatalf("Rotate left leaf command = %q", v)
	}
}

func TestBuildVerbTreeHundredPresetCatalogNoneDropped(t *testing.T) {
	// A hostile 100-preset synthetic catalog: deep category groups, singleton folder groups and
	// an Other bucket. Not one preset may be silently dropped — that was the cap's defect.
	var names []string
	for i := 1; i <= 100; i++ {
		switch {
		case i%5 == 0:
			names = append(names, fmt.Sprintf("To Custom%d", i)) // no category → Other bucket
		case i%3 == 0:
			names = append(names, fmt.Sprintf("Bulk %02d/To Mp3", i)) // singleton folder groups
		default:
			names = append(names, fmt.Sprintf("To Webp %02d", i)) // big Images bucket
		}
	}
	tree := BuildVerbTree("*", `L:\gconverter-launcher.exe`, `E:\gconverter.exe`, names, false)
	rootKey := classRootRel("*")

	reg := registeredPresets(tree)
	if len(reg) != 100 {
		t.Fatalf("registered preset leaves = %d, want 100", len(reg))
	}
	for _, n := range names {
		if !reg[n] {
			t.Fatalf("preset %q dropped from the 100-preset tree", n)
		}
	}
	// Usage-first ordering still holds at this size: Configure leads, followed by Images.
	kids := childKeys(tree, rootKey)
	if len(kids) < 3 || kids[0] != ConfigureItemKey || kids[1] != compressPDFItemKey || kids[2] != "01_Images" {
		t.Fatalf("root children = %v, want 00_ConfigurePresets followed by 01_Images", kids)
	}
	// Every one of the 100 presets is reachable through a command under the root cascade.
	for _, e := range tree {
		if e.Name == DefaultRegValue && strings.HasSuffix(e.Key, `\command`) &&
			strings.Contains(e.Value, `--conversion-preset`) &&
			!strings.HasPrefix(e.Key, rootKey+`\shell\`) {
			t.Fatalf("preset command outside the cascade: %q", e.Key)
		}
	}
}

func TestBuildVerbTreeDirectoryExtendedAndIcons(t *testing.T) {
	tree := BuildVerbTree("Directory", "", `D:\app\gconverter.exe`, []string{"Video/To Mp4"}, true)
	def := map[string]string{}
	for _, e := range tree {
		def[e.Key+"|"+e.Name] = e.Value
	}
	if _, ok := def[`Classes\Directory\shell\GConverter|Extended`]; !ok {
		t.Fatal("Directory verbs must carry the Extended (Shift) keyword (port deviation note)")
	}
	if def[`Classes\Directory\shell\GConverter\shell\01_Video\shell\01_To Mp4|Icon`] != `D:\app\gconverter.exe,0` {
		t.Fatal("DisplayPresetIcons=true must bind Icon on preset leaves")
	}
	// Without a launcher the root still owns NO command (pure cascade parent); Settings is the
	// ConfigurePresets leaf falling back to the main executable.
	if _, bad := def[`Classes\Directory\shell\GConverter\command|`]; bad {
		t.Fatal(`Directory root must NOT own a \command (reverted hotfix)`)
	}
	if def[`Classes\Directory\shell\GConverter\shell\`+ConfigureItemKey+`\command|`] != `"D:\app\gconverter.exe" --settings` {
		t.Fatalf(`ConfigurePresets leaf command = %q, want exe fallback --settings`,
			def[`Classes\Directory\shell\GConverter\shell\`+ConfigureItemKey+`\command|`])
	}
	// No launcher → verb runs the main exe directly.
	if v := def[`Classes\Directory\shell\GConverter\shell\01_Video\shell\01_To Mp4\command|`]; v !=
		`"D:\app\gconverter.exe" --conversion-preset "Video/To Mp4" "%1"` {
		t.Fatalf("fallback command = %q", v)
	}
}

// TestBuildVerbTreeRootIsPureCascadeParent pins the REVERSED hotfix contract (regression ledger in
// BUILDLOG_SHELL.md): the classic context-menu submenu only expands when the root owns no command,
// so for every class the root carries label + MUIVerb + SubCommands (+Icon/Position) and NO
// \command subkey, while the 00_ConfigurePresets leaf is the sole --settings entry point.
func TestBuildVerbTreeRootIsPureCascadeParent(t *testing.T) {
	const launcher = `C:\Program Files\GConverter\gconverter-launcher.exe`
	const exe = `C:\Program Files\GConverter\gconverter.exe`
	for _, class := range RootClasses {
		root := classRootRel(class)
		def := map[string]string{}
		for _, e := range BuildVerbTree(class, launcher, exe, []string{"Audio/To Mp3"}, true) {
			def[e.Key+"|"+e.Name] = e.Value
		}
		if _, ok := def[root+`|`]; ok {
			t.Fatalf("class %s root must leave (Default) unset for submenu hover", class)
		}
		if def[root+`|MUIVerb`] != MenuTitle {
			t.Fatalf("class %s root MUIVerb must stay set: %q", class, def[root+`|MUIVerb`])
		}
		if v, ok := def[root+`|SubCommands`]; !ok || v != "" {
			t.Fatalf("class %s root SubCommands = %q (present=%v), want empty string", class, v, ok)
		}
		for k := range def {
			if k == root+`\command|` {
				t.Fatalf("class %s root must NOT own a \\command (submenu regression): %q", class, def[k])
			}
		}
		// Structural submenu-expansion contract: MUIVerb + SubCommands root, shell\ children,
		// and a ConfigurePresets leaf carrying --settings.
		if def[root+`\shell\`+ConfigureItemKey+`|MUIVerb`] != ConfigureItemLabel {
			t.Fatalf("class %s ConfigurePresets leaf missing", class)
		}
		if v := def[root+`\shell\`+ConfigureItemKey+`\command|`]; !strings.Contains(v, "--settings") {
			t.Fatalf("class %s ConfigurePresets leaf command = %q, want …--settings", class, v)
		}
	}
	// No launcher → root still command-free; ConfigurePresets leaf falls back to the exe.
	def := map[string]string{}
	for _, e := range BuildVerbTree("*", "", exe, []string{"To Webp"}, false) {
		def[e.Key+"|"+e.Name] = e.Value
		if e.Key == commandRel(classRootRel("*")) {
			t.Fatalf("launcher-less tree must not emit a root command: %+v", e)
		}
	}
	if want := QuoteExe(exe) + " --settings"; def[`Classes\*\shell\GConverter\shell\`+ConfigureItemKey+`\command|`] != want {
		t.Fatalf("launcher-less ConfigurePresets command = %q, want %q",
			def[`Classes\*\shell\GConverter\shell\`+ConfigureItemKey+`\command|`], want)
	}
	// Neither binary known → no root command and no leaf commands (the label entries stand alone).
	for _, e := range BuildVerbTree("*", "", "", []string{"To Webp"}, false) {
		if strings.HasSuffix(e.Key, "\\command") {
			t.Fatalf("no command entries may be emitted without any exe: %+v", e)
		}
	}
}

func TestVerbCommandLineQuoting(t *testing.T) {
	got := VerbCommandLine(`C:\Program Files\GConverter\gconverter-launcher.exe`, `Audio/To Mp3 '90s`)
	want := `"C:\Program Files\GConverter\gconverter-launcher.exe" --conversion-preset "Audio/To Mp3 '90s" "%1"`
	if got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
}

// ---------------------------------------------------------------------------
// entries.go — legacy intersection-enable rule (FileConverterExtension.cs:207-239)
// ---------------------------------------------------------------------------

func preset(names, exts string) *domain.Preset {
	return &domain.Preset{FullName: names, InputTypes: splitList(exts)}
}

func splitList(s string) []string {
	if s == "" {
		return nil
	}
	return strings.Split(s, ",")
}

func TestMenuEntriesVisibilityAndEnablement(t *testing.T) {
	presets := []*domain.Preset{
		preset("Images/To Png", "png,jpg"),
		preset("Images/To Jpg", "png"),
		preset("Docs/To Pdf", "pdf"),
	}

	// Two distinct extensions: png + jpg → To Png enabled (2/2), To Jpg visible but DISABLED
	// (1/2), To Pdf hidden entirely (matched zero extensions).
	got := (&Installer{}).MenuEntries(presets, []string{`C:\a.PNG`, `C:\b.jpg`, `C:\c.jpg`})
	if len(got) != 2 {
		t.Fatalf("visible entries = %+v", got)
	}
	if got[0].FullName != "Images/To Png" || !got[0].Enabled {
		t.Fatalf("To Png: %+v", got[0])
	}
	if got[1].FullName != "Images/To Jpg" || got[1].Enabled {
		t.Fatalf("To Jpg must stay visible-but-disabled: %+v", got[1])
	}

	// Single extension: both enabled.
	got = (&Installer{}).MenuEntries(presets, []string{`X:\only.png`})
	if len(got) != 2 || !got[0].Enabled || !got[1].Enabled {
		t.Fatalf("single-extension case: %+v", got)
	}
}

func TestMenuEntriesEdgeCases(t *testing.T) {
	presets := []*domain.Preset{preset("A", "png"), nil, {FullName: ""}}
	if e := (&Installer{}).MenuEntries(presets, nil); e != nil {
		t.Fatalf("no selection → no menu (CanShowMenu false): %+v", e)
	}
	if e := (&Installer{}).MenuEntries(presets, []string{`C:\noext`}); e != nil {
		t.Fatalf("extensionless selection must be skipped (legacy :76): %+v", e)
	}
	// Derived fields not pre-split: folder/name come from FullName.
	got := (&Installer{}).MenuEntries([]*domain.Preset{{FullName: "F1/F2/P", InputTypes: []string{"png"}}},
		[]string{"x.png"})
	if len(got) != 1 || got[0].ShortName != "P" || strings.Join(got[0].Folders, ",") != "F1,F2" {
		t.Fatalf("derivation: %+v", got)
	}
}

// ---------------------------------------------------------------------------
// assertManagedPath / assertManagedDeletionPath — the uninstall safety net
// ---------------------------------------------------------------------------

func TestAssertManagedPath(t *testing.T) {
	// Write-guard: GConverter trees + the GConverter app key only.
	ok := []string{
		`Classes\*\shell\GConverter`,
		`Classes\Directory\shell\GConverter\Audio\To Mp3\command`,
		`Classes\Drive\shell\GConverter\ConfigurePresets`,
		`GConverter`,
	}
	bad := []string{
		``,
		`Classes`,
		`Classes\*`,
		`Classes\*\shell`,
		`Classes\*\shell\OtherApp`,
		`Classes\.txt\shell\GConverter`,
		`Microsoft\Windows\CurrentVersion`,
		`GConverterSubkey`,
		// Registry separation: the legacy app key is untouchable, even for deletions.
		legacyAppKeyRel(),
		legacyAppKeyRel() + `\Subkey`,
	}
	for _, p := range ok {
		if err := assertManagedPath(p); err != nil {
			t.Fatalf("path %q must be allowed: %v", p, err)
		}
		if err := assertManagedDeletionPath(p); err != nil {
			t.Fatalf("deletable path %q rejected: %v", p, err)
		}
	}
	for _, p := range bad {
		if err := assertManagedPath(p); err == nil {
			t.Fatalf("path %q must be REFUSED", p)
		} else if !strings.Contains(err.Error(), "outside") && !strings.Contains(err.Error(), "base itself") {
			t.Fatalf("unexpected refusal reason for %q: %v", p, err)
		}
		if err := assertManagedDeletionPath(p); err == nil {
			t.Fatalf("deletion guard must also refuse %q", p)
		}
	}
	// The migration courtesy exception: the legacy VERB tree (classes only) may be deleted but
	// never written.
	legacyVerb := `Classes\*\shell\` + LegacyMenuKeyName + `\Audio\To Mp3\command`
	if err := assertManagedPath(legacyVerb); err == nil {
		t.Fatal("writes into the legacy verb tree must stay refused")
	}
	if err := assertManagedDeletionPath(legacyVerb); err != nil {
		t.Fatalf("courtesy deletion of the legacy verb tree must be allowed: %v", err)
	}
	if err := assertManagedDeletionPath(`Classes\.txt\shell\` + LegacyMenuKeyName); err == nil {
		t.Fatal("legacy verb tree of a NON-registered class must stay refused")
	}
}

func TestMemStoreEnforcesSafetyAssert(t *testing.T) {
	s := NewMemStore()
	if err := s.SetString(User, `Classes\.bat`, "", "x"); err == nil {
		t.Fatal("mem store must reject unmanaged writes")
	}
	if err := s.DeleteTree(User, `Classes\*\shell\OtherApp`); err == nil {
		t.Fatal("mem store must reject unmanaged deletes")
	}
	// Registry separation: even DeleteValue/SetString on the legacy app key must be refused.
	if err := s.SetString(User, legacyAppKeyRel(), PathValueName, "x"); err == nil {
		t.Fatal("writing the legacy Software\\FileConverter app key must be refused")
	}
	if err := s.DeleteValue(User, legacyAppKeyRel(), PathValueName); err == nil {
		t.Fatal("deleting the legacy Software\\FileConverter app key must be refused")
	}
	// But courtesy DeleteTree of its VERB tree shape works (classes only).
	if err := s.DeleteTree(User, `Classes\*\shell\`+LegacyMenuKeyName); err != nil {
		t.Fatalf("legacy verb tree deletion must be allowed for the migration courtesy: %v", err)
	}
	// Managed write to HKLM works on the machine-capable store…
	if err := s.SetString(Machine, classRootRel("*"), DefaultRegValue, MenuTitle); err != nil {
		t.Fatalf("machine-capable store must accept managed writes: %v", err)
	}
	// …and fails as a WriteError on the user-only store.
	u := NewUserOnlyMemStore()
	err := u.SetString(Machine, classRootRel("*"), DefaultRegValue, MenuTitle)
	var we *WriteError
	if err == nil || !errors.As(err, &we) {
		t.Fatalf("user-only store must refuse HKLM with WriteError, got %v", err)
	}
}

// ---------------------------------------------------------------------------
// full Register / Sync / Unregister cycle against the in-memory store
// ---------------------------------------------------------------------------

func TestRegisterSyncUnregisterCycle(t *testing.T) {
	dir := t.TempDir()
	exe := filepathJoin(dir, "gconverter.exe")
	launcher := filepathJoin(dir, "gconverter-launcher.exe")
	for _, p := range []string{exe, launcher} {
		if err := os.WriteFile(p, []byte("MZ"), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	// Legacy-shaped settings file under a redirected LOCALAPPDATA (no user profile touched). The
	// settings FILE location is a docs/00 data-compat contract and stays %LOCALAPPDATA%\FileConverter.
	saved := os.Getenv("LOCALAPPDATA")
	defer os.Setenv("LOCALAPPDATA", saved)
	local := filepathJoin(dir, "local")
	if err := os.MkdirAll(filepathJoin(local, "FileConverter"), 0o755); err != nil {
		t.Fatal(err)
	}
	settingsXML := `<?xml version="1.0" encoding="utf-8"?>
<Settings SerializationVersion="4">
  <ConversionPreset Name="Audio/To Mp3" OutputType="Mp3" IsDefaultSettings="true">
    <InputTypes>mp3</InputTypes><InputTypes>wav</InputTypes>
  </ConversionPreset>
  <ConversionPreset Name="To Png" OutputType="Png" IsDefaultSettings="true"/>
</Settings>`
	if err := os.WriteFile(filepathJoin(local, "FileConverter", "Settings.user.xml"),
		[]byte(settingsXML), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Setenv("LOCALAPPDATA", local); err != nil {
		t.Fatal(err)
	}

	store := NewMemStore() // machine available
	i, err := NewInstaller(domain.ShellPaths{Executable: exe, Launcher: launcher}, WithStore(store))
	if err != nil {
		t.Fatal(err)
	}

	// Seed UNRELATED keys that must survive everything — including a pre-rebrand legacy-named
	// tree whose commands point at the LEGACY binaries (must survive too, see courtesy rules).
	ms := store.(*memStore)
	ms.keys["hklm\\classes\\.zip\\shell\\otherapp"] = map[string]string{"": "dont touch me"}
	ms.keys["hkcu\\classes\\.zip\\shell\\otherapp\\command"] = map[string]string{"": "still untouched"}
	ms.keys["hkcu\\classes\\*\\shellex\\contextmenuhandlers\\fileconverter"] = map[string]string{"": "{COM-CLSID}"}

	// Missing extension path → legacy uncoded precondition text.
	if err := i.Register(ctxBackground(), `Q:\does-not-exist.dll`); err == nil {
		t.Fatal("expected precondition error")
	} else {
		var pe *PreconditionError
		if !errors.As(err, &pe) || pe.Msg != `Shell extension Q:\does-not-exist.dll does not exists.` {
			t.Fatalf("got %v", err)
		}
	}

	if err := i.RegisterContextMenu(); err != nil {
		t.Fatalf("register: %v", err)
	}
	if !i.IsRegistered() {
		t.Fatal("IsRegistered must be true")
	}

	// Tree presence per class, folders split from '/'-delimited FullName — under the NEW key.
	for _, class := range RootClasses {
		root := classRootRel(class)
		if !store.Has(User, root) {
			t.Fatalf("class %s root missing", class)
		}
		if MenuTitle != "GConverter" {
			t.Fatalf("MenuTitle constant drifted: %q", MenuTitle)
		}
		if v, ok := store.GetString(User, root, MUIVerbValueName); !ok || v != MenuTitle {
			t.Fatalf("class %s MUIVerb = %q", class, v)
		}
		if v, ok := store.GetString(User, root, SubCommandsValueName); !ok || v != "" {
			t.Fatalf("class %s SubCommands = %q (present=%v)", class, v, ok)
		}
		if _, ok := store.GetString(User, root, DefaultRegValue); ok {
			t.Fatalf("class %s root must leave (Default) unset", class)
		}
		if store.Has(User, commandRel(root)) {
			t.Fatalf("class %s: Register must NOT create a root \\command (pure cascade parent)", class)
		}
		if v := storeGetString(store, User, root+`\shell\02_Audio\shell\01_To Mp3\command`, DefaultRegValue); !strings.Contains(v, `--conversion-preset "Audio/To Mp3"`) {
			t.Fatalf("class %s preset command = %q", class, v)
		}
		// Full-tree ordering: the single root-level "To Png" is the collapsed Images category and
		// must lead as 01; the catalog folder group "Audio" follows it.
		if v := storeGetString(store, User, root+`\shell\01_To Png\command`, DefaultRegValue); !strings.Contains(v, `--conversion-preset "To Png"`) {
			t.Fatalf("class %s To Png leaf command = %q", class, v)
		}
		if v := storeGetString(store, User, root+`\shell\`+ConfigureItemKey+`\command`, DefaultRegValue); v != QuoteExe(exe)+" --settings" {
			t.Fatalf("class %s configure command = %q", class, v)
		}
		// Registry separation: the legacy-named tree must NOT be created by Register.
		if store.Has(User, legacyClassRootRel(class)) {
			t.Fatalf("class %s: Register must not touch the legacy shell\\FileConverter tree", class)
		}
	}

	// HKCU Path value lives in the NEW app key only.
	if v, ok := store.GetString(User, appKeyRel(), PathValueName); !ok || v != exe {
		t.Fatalf("Path value = %q (present=%v)", v, ok)
	}
	if strings.HasSuffix(strings.ToLower(appKeyRel()), "fileconverter") {
		t.Fatal("app key must be GConverter after the rebrand")
	}
	// Elevated store also wrote HKLM.
	if !store.Has(Machine, classRootRel("*")) {
		t.Fatal("machine-wide cascade expected with MachineAvailable()")
	}
	// Unrelated keys survived.
	if v := ms.keys["hklm\\classes\\.zip\\shell\\otherapp"][""]; v != "dont touch me" {
		t.Fatal("HKLM unrelated key mutated")
	}

	// Sync after a settings save: replaced tree, foreign keys intact.
	err = i.SyncFromPresets([]*domain.Preset{{FullName: "Video/To Mp4"}})
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	if store.Has(User, classRootRel("*")+`\shell\02_Audio\shell\01_To Mp3`) {
		t.Fatal("old preset must be gone after re-sync")
	}
	if v := storeGetString(store, User, classRootRel("*")+`\shell\01_Video\shell\01_To Mp4\command`, DefaultRegValue); !strings.Contains(v, "Video/To Mp4") {
		t.Fatalf("resynced command = %q", v)
	}
	// Re-sync rebuilds via BuildVerbTree, so the command-free cascade contract survives every
	// preset change: root stays pure (no (Default), no \command) and the ConfigurePresets leaf
	// keeps carrying --settings.
	if _, ok := store.GetString(User, classRootRel("*"), DefaultRegValue); ok {
		t.Fatal("resynced root must leave (Default) unset")
	}
	if store.Has(User, commandRel(classRootRel("*"))) {
		t.Fatal(`resynced root must not own a \command`)
	}
	if v := storeGetString(store, User, classRootRel("*")+`\shell\`+ConfigureItemKey+`\command`, DefaultRegValue); !strings.Contains(v, "--settings") {
		t.Fatalf("resynced ConfigurePresets command = %q, want …--settings", v)
	}

	// Sync when never registered → no-op (never auto-create).
	if err := i.UnregisterContextMenu(); err != nil {
		t.Fatalf("unregister: %v", err)
	}
	if i.IsRegistered() {
		t.Fatal("trees must be gone after unregister")
	}
	// No root \command may survive anywhere (pre-revert hotfix remnants included) — DeleteTree
	// takes it with the class root (every class, HKCU and the HKLM mirror alike).
	for _, class := range RootClasses {
		if store.Has(User, commandRel(classRootRel(class))) {
			t.Fatalf("class %s root \\command survived unregister", class)
		}
		if store.Has(Machine, commandRel(classRootRel(class))) {
			t.Fatalf("class %s HKLM root \\command survived unregister", class)
		}
	}
	if store.Has(Machine, classRootRel("*")) {
		t.Fatal("machine trees must be gone after unregister")
	}
	// Path value deleted, so the app key ended empty and was removed.
	if store.Has(User, appKeyRel()) {
		t.Fatalf("empty app key should be pruned; values=%v subkeys=%v",
			store.ValueNames(User, appKeyRel()), store.SubKeys(User, appKeyRel()))
	}
	if v := ms.keys["hkcu\\classes\\.zip\\shell\\otherapp\\command"][""]; v != "still untouched" {
		t.Fatal("HKCU unrelated key mutated")
	}
	// The COM handler key for the legacy extension must never be enumerated or removed.
	if v := ms.keys["hkcu\\classes\\*\\shellex\\contextmenuhandlers\\fileconverter"][""]; v != "{COM-CLSID}" {
		t.Fatal("legacy shellex ContextMenuHandlers key was mutated — separation defect")
	}
	if store.Has(User, `Classes\.zip`) {
		t.Fatal("unrelated class mutated")
	}
	if err := i.SyncFromPresets([]*domain.Preset{{FullName: "Never"}}); err != nil {
		t.Fatalf("sync on unregistered must no-op: %v", err)
	}
	if i.IsRegistered() {
		t.Fatal("sync must not recreate a registration the user removed")
	}
}

// TestHotfixEraTreeStaysRegisteredAndIsCleaned pins the IsRegistered semantics AFTER reversing
// the root-settings-command hotfix: an old tree that still owns a stray root \command (written by
// the pre-revert build) — or the even older "(Default)"-labelled generation — keeps counting as
// REGISTERED so the app's resync gate repairs it, and Sync/Unregister remove the stray command.
// A root \command ALONE is no longer registration evidence.
func TestHotfixEraTreeStaysRegisteredAndIsCleaned(t *testing.T) {
	dir := t.TempDir()
	exe := filepathJoin(dir, "gconverter.exe")
	launcher := filepathJoin(dir, "gconverter-launcher.exe")
	for _, p := range []string{exe, launcher} {
		if err := os.WriteFile(p, []byte("MZ"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	store := NewUserOnlyMemStore()
	i, err := NewInstaller(domain.ShellPaths{Executable: exe, Launcher: launcher}, WithStore(store))
	if err != nil {
		t.Fatal(err)
	}
	if err := i.RegisterContextMenu(); err != nil {
		t.Fatalf("register: %v", err)
	}
	root := classRootRel("*")
	if store.Has(User, commandRel(root)) {
		t.Fatal("Register must produce a command-free cascade")
	}
	if v := storeGetString(store, User, root+`\shell\`+ConfigureItemKey+`\command`, DefaultRegValue); !strings.Contains(v, "--settings") {
		t.Fatalf("ConfigurePresets leaf command = %q, want …--settings", v)
	}
	if !i.IsRegistered() {
		t.Fatal("the command-free cascade must count as registered")
	}

	// Simulate the pre-revert hotfix build's tree: a stray root \command on top of a valid cascade.
	if err := store.SetString(User, commandRel(root), DefaultRegValue, QuoteExe(launcher)+" --settings"); err != nil {
		t.Fatal(err)
	}
	if !i.IsRegistered() {
		t.Fatal(`a tree with a stray root \command must still count as registered (repair-friendly)`)
	}
	// And the even older generation: (Default)-labelled root, no MUIVerb — every class root is
	// wiped first so no valid sibling tree can mask the probe.
	for _, class := range RootClasses {
		if err := store.DeleteTree(User, classRootRel(class)); err != nil {
			t.Fatal(err)
		}
	}
	if i.IsRegistered() {
		t.Fatal("with no cascade at all, IsRegistered must be false")
	}
	if err := store.SetString(User, root, DefaultRegValue, MenuTitle); err != nil {
		t.Fatal(err)
	}
	if err := store.SetString(User, root+`\shell\01_To Png`, MUIVerbValueName, "To Png"); err != nil {
		t.Fatal(err)
	}
	if err := store.SetString(User, commandRel(root), DefaultRegValue, QuoteExe(launcher)+" --settings"); err != nil {
		t.Fatal(err)
	}
	if !i.IsRegistered() {
		t.Fatal(`a (Default)-labelled legacy cascade must still count as registered`)
	}

	// Sync repairs it: whole tree replaced by the command-free cascade, stale label gone.
	if err := i.SyncFromPresets([]*domain.Preset{{FullName: "To Png"}}); err != nil {
		t.Fatalf("sync: %v", err)
	}
	if store.Has(User, commandRel(root)) {
		t.Fatal(`sync must drop the stray root \command`)
	}
	if _, ok := store.GetString(User, root, DefaultRegValue); ok {
		t.Fatal("sync must remove the stale root (Default) label")
	}
	if def := storeGetString(store, User, root, MUIVerbValueName); def != MenuTitle {
		t.Fatalf("synced root MUIVerb = %q, want %q", def, MenuTitle)
	}
	if v := storeGetString(store, User, root+`\shell\`+ConfigureItemKey+`\command`, DefaultRegValue); !strings.Contains(v, "--settings") {
		t.Fatalf("synced ConfigurePresets leaf command = %q, want …--settings", v)
	}

	if err := i.UnregisterContextMenu(); err != nil {
		t.Fatalf("unregister: %v", err)
	}
	if store.Has(User, root) || store.Has(User, commandRel(root)) {
		t.Fatal("unregister must remove every command remnant with the tree")
	}
	// An ISOLATED root \command (planted remnant, root key gone) is no longer registration
	// evidence, but Unregister must still sweep it as our own leftover.
	ms := store.(*memStore)
	ms.keys[memFull(User, commandRel(root))] = map[string]string{"": QuoteExe(launcher) + " --settings"}
	if i.IsRegistered() {
		t.Fatal(`root \command presence alone must NOT count as an installed cascade anymore`)
	}
	if err := i.UnregisterContextMenu(); err != nil {
		t.Fatalf("unregister must sweep the isolated stray \\command remnant, got %v", err)
	}
	if store.Has(User, commandRel(root)) {
		t.Fatal(`stray root \command survived unregister`)
	}
	if i.IsRegistered() {
		t.Fatal("IsRegistered must be false once every trace is gone")
	}
}

func TestUnregisterKeepsForeignPathValue(t *testing.T) {
	dir := t.TempDir()
	exe := filepathJoin(dir, "gconverter.exe")
	if err := os.WriteFile(exe, []byte("MZ"), 0o755); err != nil {
		t.Fatal(err)
	}
	store := NewUserOnlyMemStore()
	i, err := NewInstaller(domain.ShellPaths{Executable: exe}, WithStore(store))
	if err != nil {
		t.Fatal(err)
	}
	if err := i.RegisterContextMenu(); err != nil {
		t.Fatalf("register (exe-only fallback): %v", err)
	}
	// Simulate a foreign pointer under OUR app key (e.g. the user aimed it at the legacy install)
	// — uninstall must leave that value alone.
	if err := store.SetString(User, appKeyRel(), PathValueName, `C:\Program Files\FileConverter\FileConverter.exe`); err != nil {
		t.Fatal(err)
	}
	if err := i.UnregisterContextMenu(); err != nil {
		t.Fatalf("unregister: %v", err)
	}
	v, ok := store.GetString(User, appKeyRel(), PathValueName)
	if !ok || v != `C:\Program Files\FileConverter\FileConverter.exe` {
		t.Fatalf("foreign Path value must survive: %q present=%v", v, ok)
	}
	// App key stays too (still holds the foreign value).
	if !store.Has(User, appKeyRel()) {
		t.Fatal("app key with remaining values must not be deleted")
	}
}

// ---------------------------------------------------------------------------
// rebrand migration courtesy: old shell\FileConverter trees (targeted test for the
// "clean OURS, never touch legacy" distinction)
// ---------------------------------------------------------------------------

func TestUnregisterLegacyTreeCourtesy(t *testing.T) {
	dir := t.TempDir()
	exe := filepathJoin(dir, "gconverter.exe")
	if err := os.WriteFile(exe, []byte("MZ"), 0o755); err != nil {
		t.Fatal(err)
	}
	store := NewUserOnlyMemStore()
	i, err := NewInstaller(domain.ShellPaths{Executable: exe}, WithStore(store))
	if err != nil {
		t.Fatal(err)
	}
	ms := store.(*memStore)

	// (a) OLD tree registered earlier by THIS app under its previous binary names → must be
	// removed. (class "*", our command shape)
	ms.keys["HKCU\\classes\\*\\shell\\fileconverter"] = map[string]string{"": "File Converter"}
	ms.keys["HKCU\\classes\\*\\shell\\fileconverter\\to webp"] = map[string]string{"": "To Webp"}
	ms.keys["HKCU\\classes\\*\\shell\\fileconverter\\to webp\\command"] = map[string]string{
		"": `"C:\app\file-converter-go\build\bin\shell-launcher.exe" --conversion-preset "To Webp" "%1"`,
	}
	ms.keys["HKCU\\classes\\*\\shell\\fileconverter\\configurepresets\\command"] = map[string]string{
		"": `"C:\app\file-converter-go\build\bin\file-converter-go.exe" --settings`,
	}

	// (b) Legacy COM/MSI-style tree under the SAME old key name for class "Directory" — commands
	// point at the legacy FileConverter.exe → must SURVIVE untouched.
	ms.keys["HKCU\\classes\\directory\\shell\\fileconverter"] = map[string]string{"": "File Converter"}
	ms.keys["HKCU\\classes\\directory\\shell\\fileconverter\\to jpg\\command"] = map[string]string{
		"": `"C:\Program Files\File Converter\FileConverter.exe" --conversion-preset "To Jpg" "%1"`,
	}

	// (c) A mixed tree for class "Drive": one of ours + one foreign → conservative rule keeps it.
	ms.keys["HKCU\\classes\\drive\\shell\\fileconverter"] = map[string]string{"": "File Converter"}
	ms.keys["HKCU\\classes\\drive\\shell\\fileconverter\\a\\command"] = map[string]string{
		"": `"C:\app\gconverter-launcher.exe" --conversion-preset "A" "%1"`,
	}
	ms.keys["HKCU\\classes\\drive\\shell\\fileconverter\\b\\command"] = map[string]string{
		"": `C:\Other\tool.exe "%1"`,
	}

	// (d) COM CLSID + shellex handler keys for the legacy extension — untouchable by any path.
	ms.keys["hkcu\\classes\\clsid\\{a1b2c3d4-0000-0000-0000-fileconverter0}"] = map[string]string{"": "FileConverterExtension"}
	ms.keys["hkcu\\classes\\*\\shellex\\contextmenuhandlers\\fileconverter"] = map[string]string{"": "{a1b2c3d4-0000-0000-0000-fileconverter0}"}

	// Register the NEW tree as well, so one Unregister pass must clean new + ours-legacy only.
	if err := i.RegisterContextMenu(); err != nil {
		t.Fatalf("register: %v", err)
	}

	if err := i.UnregisterContextMenu(); err != nil {
		t.Fatalf("unregister: %v", err)
	}

	// NEW tree gone.
	for _, class := range RootClasses {
		if store.Has(User, classRootRel(class)) {
			t.Fatalf("new tree survived for class %s", class)
		}
	}
	// (a) our legacy tree gone.
	if store.Has(User, `Classes\*\shell\`+LegacyMenuKeyName) {
		t.Fatal("legacy-named tree written by an earlier build of THIS app must be removed as migration courtesy")
	}
	// (b) foreign legacy-com hand tree intact.
	if v := ms.keys["HKCU\\classes\\directory\\shell\\fileconverter"][""]; v != "File Converter" {
		t.Fatal("legacy FileConverter.exe-commanded tree must survive untouched")
	}
	if v := ms.keys["HKCU\\classes\\directory\\shell\\fileconverter\\to jpg\\command"][""]; !strings.Contains(v, "FileConverter.exe") {
		t.Fatal("legacy command value mutated")
	}
	// (c) mixed tree intact.
	if !store.Has(User, `Classes\Drive\shell\`+LegacyMenuKeyName) {
		t.Fatal("mixed-ownership legacy tree must survive (conservative rule)")
	}
	// (d) COM keys intact.
	if _, ok := ms.keys["hkcu\\classes\\clsid\\{a1b2c3d4-0000-0000-0000-fileconverter0}"]; !ok {
		t.Fatal("CLSID key removed — must never happen")
	}
	if _, ok := ms.keys["hkcu\\classes\\*\\shellex\\contextmenuhandlers\\fileconverter"]; !ok {
		t.Fatal("shellex ContextMenuHandlers key removed — must never happen")
	}
}

func TestUnregisterCountsLegacyCourtesyAsRegistered(t *testing.T) {
	// Nothing under the NEW names but an ours-legacy tree exists: Unregister must succeed (rc 0
	// class) instead of ErrNotRegistered — the whole point of the migration path.
	dir := t.TempDir()
	exe := filepathJoin(dir, "gconverter.exe")
	if err := os.WriteFile(exe, []byte("MZ"), 0o755); err != nil {
		t.Fatal(err)
	}
	store := NewUserOnlyMemStore()
	i, err := NewInstaller(domain.ShellPaths{Executable: exe}, WithStore(store))
	if err != nil {
		t.Fatal(err)
	}
	ms := store.(*memStore)
	ms.keys["HKCU\\classes\\*\\shell\\fileconverter"] = map[string]string{"": "File Converter"}
	ms.keys["HKCU\\classes\\*\\shell\\fileconverter\\to png"] = map[string]string{"": "To Png"}
	ms.keys["HKCU\\classes\\*\\shell\\fileconverter\\to png\\command"] = map[string]string{
		"": `"C:\x\file-converter-go.exe" --conversion-preset "To Png" "%1"`,
	}
	if err := i.Unregister(ctxBackground(), ""); err != nil {
		t.Fatalf("unregister with only a legacy ours-tree present must succeed, got %v", err)
	}
	if store.Has(User, `Classes\*\shell\`+LegacyMenuKeyName) {
		t.Fatal("legacy ours-tree must be cleaned by that successful pass")
	}
	// With NOTHING at all it still reports ErrNotRegistered (unchanged semantics).
	if err := i.Unregister(ctxBackground(), ""); !errors.Is(err, ErrNotRegistered) {
		t.Fatalf("expected ErrNotRegistered on a clean machine, got %v", err)
	}
}

func TestCommandReferencesOurBinary(t *testing.T) {
	ours := []string{
		`"C:\app\gconverter.exe" --settings`,
		`"D:\build\bin\gconverter-launcher.exe" --conversion-preset "To Webp" "%1"`,
		`C:\Users\someone\My Files\file-converter-go.exe --x`,
		`"c:\mixed\case\SHELL-LAUNCHER.EXE" "%1"`,
	}
	foreign := []string{
		`"C:\Program Files\File Converter\FileConverter.exe" --conversion-preset "To Jpg" "%1"`,
		`"C:\Program Files\FileConverter\FileConverterExtension.dll" --unregister`,
		`C:\Windows\System32\notepad.exe "%1"`,
		``,
	}
	for _, c := range ours {
		if !commandReferencesOurBinary(c) {
			t.Fatalf("must be recognised as OUR command: %q", c)
		}
	}
	for _, c := range foreign {
		if commandReferencesOurBinary(c) {
			t.Fatalf("must NOT be treated as ours: %q", c)
		}
	}
}

func TestParseLegacyBoolParity(t *testing.T) {
	// FileConverterExtension.cs:45-62: only case-insensitive "true" enables; garbage/absent = false.
	cases := []struct {
		raw     string
		present bool
		want    bool
	}{
		{"true", true, true},
		{"True", true, true},
		{"TRUE", true, true},
		{"false", true, false},
		{"yes", true, false},
		{"1", true, false},
		{"", true, false},
		{"", false, false},
	}
	for _, tc := range cases {
		if got := parseLegacyBool(tc.raw, tc.present); got != tc.want {
			t.Fatalf("parseLegacyBool(%q,%v) = %v", tc.raw, tc.present, got)
		}
	}
}
