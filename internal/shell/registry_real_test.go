//go:build windows

package shell

import (
	"crypto/rand"
	"encoding/hex"
	"os"
	"sort"
	"strings"
	"testing"

	"golang.org/x/sys/windows/registry"

	"github.com/apkgap/gconverter/internal/domain"
)

// TestRegistryStoreRealHKCU runs the installer against the REAL registry, rooted at a temporary
// HKCU key (HKCU\Software\gconverter-tests\<random>). HKLM is disabled in this store, so
// the machine hive is never touched by the test. Guaranteed cleanup removes the whole base tree
// even when assertions fail, and the test snapshots sibling keys of its own base to prove no
// unrelated registry content is modified.
//
// It also pins the REBRAND registry separation end-to-end on real registry primitives:
//   - the menu tree lives under shell\GConverter with the GConverter label (MUIVerb +
//     SubCommands=""), and the root is a PURE cascade parent: NO root \command subkey (the
//     root-settings-command hotfix was REVERSED — a classic verb owning both a command and
//     submenu children never expands its submenu; Settings lives in the 00_ConfigurePresets
//     leaf carrying --settings),
//   - the FULL preset tree is registered against the real registry — every fixture preset owns
//     a leaf command (> the retired 16-node budget, which silently DELETED presets), with the
//     settings first (00) followed by usage-first numbering (Images 01 onward) and catalog folder cascades intact,
//   - a stray root \command planted by the pre-revert build is replaced cleanly by Register and
//     removed by Unregister,
//   - the app Path value lives under Software\GConverter only,
//   - Unregister deletes a pre-rebrand shell\FileConverter tree whose commands point at OUR
//     binaries (migration courtesy), and
//   - leaves a pre-rebrand-NAMED tree whose commands point at the legacy FileConverter.exe
//     exactly as it was, plus the legacy Software\FileConverter app key untouched.
func TestRegistryStoreRealHKCU(t *testing.T) {
	var raw [6]byte
	if _, err := rand.Read(raw[:]); err != nil {
		t.Fatal(err)
	}
	base := `Software\gconverter-tests\run-` + hex.EncodeToString(raw[:])
	runName := strings.TrimPrefix(base, `Software\gconverter-tests\`)

	// Snapshot of the sibling container BEFORE anything is written.
	siblingsBefore := subKeyNames(t, `Software`, "gconverter-tests")

	defer func() {
		// Guaranteed cleanup: our run tree plus any stale run-* remnants inside our OWN test
		// container (never anything outside it), then the container itself when empty.
		if cont, cerr := registry.OpenKey(registry.CURRENT_USER, `Software\gconverter-tests`, registry.ALL_ACCESS); cerr == nil {
			children, _ := cont.ReadSubKeyNames(-1)
			for _, c := range children {
				if c == runName || strings.HasPrefix(c, "run-") {
					deleteTreeUnder(cont, c)
					_ = registry.DeleteKey(cont, c)
				}
			}
			cont.Close()
		}
		if parent, perr := registry.OpenKey(registry.CURRENT_USER, `Software`, registry.ALL_ACCESS); perr == nil {
			_ = registry.DeleteKey(parent, `gconverter-tests`)
			parent.Close()
		}
	}()

	store, err := NewRegistryStoreAt(base)
	if err != nil {
		t.Fatal(err)
	}

	dir := t.TempDir()
	exe := dir + `\gconverter.exe`
	launcher := dir + `\gconverter-launcher.exe`
	for _, p := range []string{exe, launcher} {
		if err := os.WriteFile(p, []byte("MZ"), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	// Presets come from a redirected LOCALAPPDATA so the user profile stays untouched. The
	// settings FILE folder stays \FileConverter (XML-v4 data-compat contract, docs/00). The
	// fixture carries 21 presets across two folder groups and four categories — MORE than the
	// retired 16-item cap — so the real-registry run proves the FULL tree is registered again.
	saved := os.Getenv("LOCALAPPDATA")
	defer os.Setenv("LOCALAPPDATA", saved)
	local := dir + `\local`
	if err := os.MkdirAll(local+`\FileConverter`, 0o755); err != nil {
		t.Fatal(err)
	}
	fixturePresets := []string{
		"To Webp", "To Png", "To Jpg", "To Gif", "To Avif",
		"To Mp4", "To Mkv", "To Webm", "To Avi", "To Ogv",
		"To Mp3", "To Flac", "To Wav", "To Ogg", "To Aac",
		"To Pdf", "Extract DVD to Mp4",
		"Scale 50%/To Webp", "Scale 50%/To Jpg",
		"Rotate left/To Jpg", "Rotate left/Archives/Sub/To Zip",
	}
	var sb strings.Builder
	sb.WriteString(`<Settings SerializationVersion="4">`)
	for _, n := range fixturePresets {
		sb.WriteString(`<ConversionPreset Name="` + n + `"/>`)
	}
	sb.WriteString(`</Settings>`)
	if err := os.WriteFile(local+`\FileConverter\Settings.user.xml`, []byte(sb.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Setenv("LOCALAPPDATA", local); err != nil {
		t.Fatal(err)
	}

	// ---- plant the pre-rebrand trees inside the isolated root (before any installer run) ----
	// (ours) Drive class: old tree written by an earlier build of THIS app.
	plantKey(t, base+`\Classes\Drive\shell\FileConverter`, "")
	plantKey(t, base+`\Classes\Drive\shell\FileConverter\To Webp\command`,
		`"C:\old\build\bin\shell-launcher.exe" --conversion-preset "To Webp" "%1"`)
	// (foreign) Directory class: same legacy key NAME but commands pointing at the legacy
	// FileConverter.exe — must survive Unregister byte-for-byte.
	plantKey(t, base+`\Classes\Directory\shell\FileConverter`, "")
	plantKey(t, base+`\Classes\Directory\shell\FileConverter\To Jpg\command`,
		`"C:\Program Files\File Converter\FileConverter.exe" --conversion-preset "To Jpg" "%1"`)
	// (foreign) the legacy app key itself with its own values — never written, never removed.
	plantKey(t, base+`\FileConverter`, "")
	// (stale hotfix remnant) pre-revert build left a root \command on the "*" cascade — Register
	// must replace the whole tree and drop it.
	plantKey(t, base+`\Classes\*\shell\GConverter\command`, quoteStr(launcher)+" --settings")
	legacyAppKey := base + `\FileConverter`
	lk, lerr := registry.OpenKey(registry.CURRENT_USER, legacyAppKey, registry.SET_VALUE)
	if lerr != nil {
		t.Fatal(lerr)
	}
	if err := lk.SetStringValue("Path", `C:\Program Files\File Converter\FileConverter.exe`); err != nil {
		lk.Close()
		t.Fatal(err)
	}
	lk.Close()

	i, err := NewInstaller(domain.ShellPaths{Executable: exe, Launcher: launcher}, WithStore(store))
	if err != nil {
		t.Fatal(err)
	}
	if err := i.RegisterContextMenu(); err != nil {
		t.Fatalf("register: %v", err)
	}

	// Register must write ONLY the new names — the planted legacy-named trees stay as planted.
	rootClass := base + `\Classes\*\shell\GConverter`
	k, err := registry.OpenKey(registry.CURRENT_USER, rootClass, registry.READ)
	if err != nil {
		t.Fatalf("registered root missing in real registry: %v", err)
	}
	label, _, err := k.GetStringValue(MUIVerbValueName)
	subCmds, _, serr := k.GetStringValue(SubCommandsValueName)
	// The root uses MUIVerb and leaves its default value unset for submenu hover.
	rootDefault, _, derr := k.GetStringValue("")
	k.Close()
	if err != nil || label != MenuTitle || serr != nil || subCmds != "" || derr != registry.ErrNotExist {
		t.Fatalf("root MUIVerb=%q err=%v SubCommands=%q serr=%v Default=%q derr=%v",
			label, err, subCmds, serr, rootDefault, derr)
	}
	// The root-settings hotfix is REVERSED (classic-menu submenu regression, 2026-11-29): every
	// class root must be a pure cascade parent — no root \command subkey, not even the planted
	// pre-revert remnant. Settings is reachable ONLY through the 00_ConfigurePresets leaf.
	for _, cls := range []string{"*", "Directory", "Drive"} {
		if _, err := registry.OpenKey(registry.CURRENT_USER, base+`\Classes\`+cls+`\shell\GConverter\command`, registry.READ); err == nil {
			t.Fatalf(`class %s: root \command present after Register — hotfix reversal broken`, cls)
		}
	}
	// Command-free shape still counts as registered against real registry primitives.
	if !i.IsRegistered() {
		t.Fatal("IsRegistered must be true for the command-free cascade (real registry)")
	}
	// Cascade children under root\shell + the Settings entry point leaf.
	sk, err := registry.OpenKey(registry.CURRENT_USER, rootClass+`\shell`, registry.READ|registry.ENUMERATE_SUB_KEYS)
	if err != nil {
		t.Fatalf("root shell cascade missing in real registry: %v", err)
	}
	shellKids, _ := sk.ReadSubKeyNames(-1)
	sk.Close()
	sort.Strings(shellKids)
	// Full-tree ordering in the REAL registry: category groups first (Images 01, single To Pdf
	// collapsed at 04, single Extract leaf at 05), folder groups alphabetically, with Settings first.
	wantKids := []string{
		ConfigureItemKey, compressPDFItemKey, "01_Images", "02_Video", "03_Audio", "04_To Pdf", "05_Extract DVD to Mp4",
		"06_Rotate left", "07_Scale 50%",
	}
	if strings.Join(shellKids, " | ") != strings.Join(wantKids, " | ") {
		t.Fatalf("root children = %v, want %v", shellKids, wantKids)
	}
	cfgCmd := rootClass + `\shell\` + ConfigureItemKey + `\command`
	ck, err := registry.OpenKey(registry.CURRENT_USER, cfgCmd, registry.READ)
	if err != nil {
		t.Fatalf("%s leaf missing (Settings entry point lost?): %v", ConfigureItemKey, err)
	}
	cfgDefault, _, cferr := ck.GetStringValue("")
	ck.Close()
	if cferr != nil || !strings.Contains(cfgDefault, "--settings") {
		t.Fatalf("ConfigurePresets leaf command = %q err = %v, want …--settings", cfgDefault, cferr)
	}
	// FULL registration: every fixture preset must own a leaf command in the real registry — the
	// retired buildBalancedCompactTree shipped only 16 nodes and silently deleted the rest.
	if got := countPresetCommands(t, rootClass); got != len(fixturePresets) {
		t.Fatalf("preset leaf commands under %s = %d, want the full catalog (%d)",
			rootClass, got, len(fixturePresets))
	}
	// Usage-first numbering inside a group (Webp leads Images at 01) and the restored folder
	// cascades (Scale 50% direct leaves, Rotate left keeps its nested Archives/Sub cascade).
	webpCmd := rootClass + `\shell\01_Images\shell\01_To Webp\command`
	k, err = registry.OpenKey(registry.CURRENT_USER, webpCmd, registry.READ)
	if err != nil {
		t.Fatalf("Images/01_To Webp leaf missing: %v", err)
	}
	cmd, _, err := k.GetStringValue("")
	k.Close()
	if err != nil || !strings.Contains(cmd, `--conversion-preset "To Webp"`) ||
		!strings.Contains(cmd, quoteStr(launcher)) {
		t.Fatalf("leaf command = %q err = %v", cmd, err)
	}
	deepCmd := rootClass + `\shell\06_Rotate left\shell\02_Archives\shell\01_Sub\shell\01_To Zip\command`
	k, err = registry.OpenKey(registry.CURRENT_USER, deepCmd, registry.READ)
	if err != nil {
		t.Fatalf("nested folder cascade leaf missing: %v", err)
	}
	cmd, _, err = k.GetStringValue("")
	k.Close()
	if err != nil || !strings.Contains(cmd, `--conversion-preset "Rotate left/Archives/Sub/To Zip"`) {
		t.Fatalf("nested leaf command = %q err = %v", cmd, err)
	}
	if _, err := registry.OpenKey(registry.CURRENT_USER, base+`\Classes\*\shell\FileConverter`, registry.READ); err == nil {
		t.Fatal("Register must not create the legacy shell\\FileConverter tree")
	}

	// Path value visible in the NEW app key only (legacy app key still holds its planted value).
	pk, err := registry.OpenKey(registry.CURRENT_USER, base+`\GConverter`, registry.READ)
	if err != nil {
		t.Fatalf("app key missing: %v", err)
	}
	pathVal, _, err := pk.GetStringValue(PathValueName)
	pk.Close()
	if err != nil || pathVal != exe {
		t.Fatalf("Path = %q err = %v", pathVal, err)
	}

	if err := i.UnregisterContextMenu(); err != nil {
		t.Fatalf("unregister: %v", err)
	}
	if _, err := registry.OpenKey(registry.CURRENT_USER, rootClass, registry.READ); err == nil {
		t.Fatal("cascade must be gone after unregister")
	}
	if _, err := registry.OpenKey(registry.CURRENT_USER, rootClass+`\command`, registry.READ); err == nil {
		t.Fatal(`root \command survived unregister — must never exist (hotfix reversed) and must be swept with the tree`)
	}
	if i.IsRegistered() {
		t.Fatal("IsRegistered must be false after unregister (real registry)")
	}
	if _, err := registry.OpenKey(registry.CURRENT_USER, base+`\GConverter`, registry.READ); err == nil {
		v, _, _ := func() (string, uint32, error) {
			kk, e := registry.OpenKey(registry.CURRENT_USER, base+`\GConverter`, registry.READ)
			if e != nil {
				return "", 0, e
			}
			defer kk.Close()
			return kk.GetStringValue(PathValueName)
		}()
		t.Fatalf("app key still present; Path=%q", v)
	}

	// Migration courtesy: OUR pre-rebrand tree gone…
	if _, err := registry.OpenKey(registry.CURRENT_USER, base+`\Classes\Drive\shell\FileConverter`, registry.READ); err == nil {
		t.Fatal(`legacy-named tree referencing OUR binaries survived — courtesy cleanup broken`)
	}
	// …the FOREIGN-command legacy tree intact…
	fk, err := registry.OpenKey(registry.CURRENT_USER, base+`\Classes\Directory\shell\FileConverter\To Jpg\command`, registry.READ)
	if err != nil {
		t.Fatalf("legacy FileConverter.exe-commanded tree was removed — separation defect: %v", err)
	}
	fcmd, _, err := fk.GetStringValue("")
	fk.Close()
	if err != nil || !strings.Contains(fcmd, `FileConverter.exe`) {
		t.Fatalf("legacy command mutated: %q err = %v", fcmd, err)
	}
	// …and the legacy app key NEVER written or removed by us.
	lk, err = registry.OpenKey(registry.CURRENT_USER, legacyAppKey, registry.READ)
	if err != nil {
		t.Fatalf("legacy app key was removed — must never happen: %v", err)
	}
	lp, _, err := lk.GetStringValue("Path")
	lk.Close()
	if err != nil || lp != `C:\Program Files\File Converter\FileConverter.exe` {
		t.Fatalf("legacy Path mutated: %q err = %v", lp, err)
	}

	// The parent test container must gain nothing beyond our own run directory (strays would
	// prove the installer touched unrelated keys).
	siblingsAfter := subKeyNames(t, `Software`, "gconverter-tests")
	known := map[string]bool{runName: true}
	for _, b := range siblingsBefore {
		known[b] = true
	}
	for _, s := range siblingsAfter {
		if !known[s] {
			t.Fatalf("unrelated key appeared under the test container: %q (before=%v)", s, siblingsBefore)
		}
	}
}

// plantKey creates base-relative keys with an optional (Default) string value (test setup inside
// the isolated temp root only).
func plantKey(t *testing.T, rel, value string) {
	t.Helper()
	k, _, err := registry.CreateKey(registry.CURRENT_USER, rel, registry.SET_VALUE)
	if err != nil {
		t.Fatal(err)
	}
	defer k.Close()
	if value != "" {
		if err := k.SetStringValue("", value); err != nil {
			t.Fatal(err)
		}
	}
}

func quoteStr(s string) string { return `"` + s + `"` }

// countPresetCommands recursively counts "(Default)" command values under rel that carry a
// --conversion-preset argument — i.e. the registered preset leaves of a real-registry cascade.
func countPresetCommands(t *testing.T, rel string) int {
	t.Helper()
	k, err := registry.OpenKey(registry.CURRENT_USER, rel, registry.READ|registry.ENUMERATE_SUB_KEYS)
	if err != nil {
		t.Fatalf("open %s: %v", rel, err)
	}
	defer k.Close()
	count := 0
	if strings.EqualFold(baseName(rel), "command") {
		if v, _, verr := k.GetStringValue(""); verr == nil && strings.Contains(v, "--conversion-preset") && !strings.Contains(v, `"`+domain.PDFCompressionPresetID+`"`) {
			count++
		}
	}
	kids, _ := k.ReadSubKeyNames(-1)
	for _, kid := range kids {
		count += countPresetCommands(t, rel+`\`+kid)
	}
	return count
}

func subKeyNames(t *testing.T, parent, sub string) []string {
	t.Helper()
	k, err := registry.OpenKey(registry.CURRENT_USER, parent+`\`+sub, registry.READ)
	if err != nil {
		return nil
	}
	defer k.Close()
	names, _ := k.ReadSubKeyNames(-1)
	sort.Strings(names)
	return names
}

// deleteTreeUnder recursively removes every subkey below root (deepest-first), then rel itself.
func deleteTreeUnder(root registry.Key, rel string) {
	k := root
	if rel != "" {
		var err error
		k, err = registry.OpenKey(root, rel, registry.ALL_ACCESS)
		if err != nil {
			return
		}
		defer k.Close()
	}
	children, _ := k.ReadSubKeyNames(-1)
	for _, c := range children {
		deleteTreeUnder(k, c)
		_ = registry.DeleteKey(k, c)
	}
}
