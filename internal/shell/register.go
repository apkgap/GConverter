package shell

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/apkgap/gconverter/internal/domain"
)

// Installer implements domain.InstallerAPI over a Store (real registry or dry-run memory).
type Installer struct {
	paths domain.ShellPaths
	store Store
}

// Option customises construction (test seams).
type Option func(*Installer)

// WithStore injects a Store (NewMemStore for dry runs, NewRegistryStore for real installs).
func WithStore(s Store) Option { return func(i *Installer) { i.store = s } }

// NewInstaller wires the domain ShellPaths (Executable = main GUI exe, Launcher =
// cmd/shell-launcher build) to a store. When no store is injected the default registry backend
// for the platform is used.
func NewInstaller(paths domain.ShellPaths, opts ...Option) (*Installer, error) {
	i := &Installer{paths: paths}
	if i.paths.RegistryKeyName == "" {
		i.paths.RegistryKeyName = `HKCU\Software\` + appKeyRel()
	}
	for _, o := range opts {
		o(i)
	}
	if i.store == nil {
		s, err := NewRegistryStore(defaultStoreBase())
		if err != nil {
			return nil, err
		}
		i.store = s
	}
	return i, nil
}

// compile-time proof of the frozen contract.
var (
	_ domain.InstallerAPI = (*Installer)(nil)
	_                     = (*Installer).IsAdmin
)

// Paths returns the configured filesystem layout (domain.InstallerAPI).
func (i *Installer) Paths() domain.ShellPaths { return i.paths }

// IsAdmin mirrors Application.IsInAdmininstratorPrivileges (Application.xaml.cs:61-67, legacy
// member-name typo preserved in the contract comment): Windows token group check for the
// built-in Administrators alias. Non-windows builds report false.
func (i *Installer) IsAdmin() bool { return processIsAdmin() }

// ---------------------------------------------------------------------------
// Register / Unregister (domain.InstallerAPI)
// ---------------------------------------------------------------------------

// Register writes the context-menu cascade under the GConverter menu key (per-user HKCU always;
// HKLM machine-wide in addition when elevated) plus the app-owned HKCU Software\GConverter "Path"
// value that cmd/shell-launcher reads (docs/02 § 1.2 — the legacy Software\FileConverter key is
// NEVER written; it is read-only history for a migrated install). Every class root carries the
// MUIVerb = "GConverter" label + SubCommands="" and owns NO root \command — the root is a pure
// cascade parent (a classic verb with both a command and submenu children never expands, the
// reverted hotfix, see the package doc); Settings opens through the 99_ConfigurePresets leaf.
// Register is delete-then-write, so pre-revert trees (stray root \command included) are fully
// replaced.
//
// extensionPath keeps the legacy MSI custom-action signature
// ("--register-shell-extension \"[INSTALLFOLDER]FileConverter.exe\""). Parity + port behaviour:
//   - a NON-EMPTY extensionPath must exist, else the legacy uncoded precondition text
//     "Shell extension {path} does not exists." (Helpers.cs:119) — the CLI caller wraps 0x0C;
//   - a ".exe" extensionPath additionally OVERRIDES the registered main executable (the Go port's
//     use of this argument slot; a legacy ".dll" value is validated and otherwise ignored — the
//     port installs no COM DLL, docs/00 § 13);
//   - unlike legacy regasm registration this needs NO elevation for the HKCU part (documented
//     deviation).
func (i *Installer) Register(ctx context.Context, extensionPath string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	exe := i.paths.Executable
	launcher := i.paths.Launcher
	if extensionPath != "" {
		if !fileExists(extensionPath) {
			return &PreconditionError{fmt.Sprintf("Shell extension %s does not exists.", extensionPath)}
		}
		if strings.HasSuffix(strings.ToLower(extensionPath), ".exe") {
			var resolved string
			if abs, aerr := filepath.Abs(extensionPath); aerr == nil {
				resolved = abs
			} else {
				resolved = filepath.Clean(extensionPath)
			}
			if isLauncherBinaryPath(resolved) {
				launcher = resolved
				if exe == "" || isLauncherBinaryPath(exe) {
					sibling := filepath.Join(filepath.Dir(resolved), "gconverter.exe")
					if fileExists(sibling) {
						exe = sibling
					}
				}
			} else {
				exe = resolved
				if launcher == "" {
					sibling := filepath.Join(filepath.Dir(resolved), "gconverter-launcher.exe")
					if fileExists(sibling) {
						launcher = sibling
					}
				}
			}
		}
	}
	if exe == "" || !fileExists(exe) {
		// Extension MessageBox text shape (FileConverterExtension.cs:279-283), reused as the
		// uncoded precondition the CLI turns into 0x0C.
		return &PreconditionError{fmt.Sprintf(
			"Can't find the file converter executable (%s). You should try to reinstall the application.", exe)}
	}
	if !fileExists(launcher) {
		sibling := filepath.Join(filepath.Dir(exe), "gconverter-launcher.exe")
		if fileExists(sibling) {
			launcher = sibling
		} else {
			launcher = "" // BuildVerbTree falls back to launching the main exe directly
		}
	}

	displayIcons := parseLegacyBool(boolValueOf(i.store, User, appKeyRel(), DisplayPresetIconsValueName))
	presets := PresetFullNamesFromSettings(exe)

	for _, class := range RootClasses {
		rel := classRootRel(class)
		if i.store.Has(User, rel) {
			if err := i.store.DeleteTree(User, rel); err != nil {
				return wrapStore(err)
			}
		}
		tree := BuildVerbTree(class, launcher, exe, presets, displayIcons)
		if err := i.applyEntries(User, tree); err != nil {
			return err
		}
		if i.store.MachineAvailable() {
			if i.store.Has(Machine, rel) {
				if err := i.store.DeleteTree(Machine, rel); err != nil {
					return wrapStore(err)
				}
			}
			// Machine-wide only when the HKLM handle opened elevated (docs/03 § 1.2 admin path).
			if err := i.applyEntries(Machine, tree); err != nil {
				return err
			}
		}
	}
	if err := i.store.SetString(User, appKeyRel(), PathValueName, exe); err != nil {
		return wrapStore(err)
	}
	processEnsureMultiSelectLimit(i.store)
	notifyExplorerMenuChanged(i.store)
	return nil
}

// Unregister removes ONLY the subtrees this installer owns (assertManagedDeletionPath guards
// every deletion inside the Store) and the "Path" value it recognises as its own. Foreign values
// under Software\GConverter (a manual DisplayPresetIcons knob, or a value a user planted) are
// never touched; the key itself is dropped only when it ends up empty.
//
// Migration courtesy (rebrand): the PRE-rebrand shell\FileConverter VERB trees are removed too,
// but only after proving they match OUR structure — every command line inside references one of
// this app's binary names (gconverter/gconverter-launcher plus the previous
// file-converter-go/shell-launcher builds). A tree whose commands point at the legacy
// FileConverter.exe (or that holds no commands at all) is left exactly where it is, and the
// legacy Software\FileConverter app key is never written OR deleted.
func (i *Installer) Unregister(ctx context.Context, extensionPath string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if extensionPath != "" && !fileExists(extensionPath) {
		return &PreconditionError{fmt.Sprintf("Shell extension %s does not exists.", extensionPath)}
	}
	any := false
	for _, class := range RootClasses {
		rel := classRootRel(class)
		// Defensive sweep for pre-revert trees: a root \command is normally inside the tree and
		// dies with it, but some stores may keep it as an isolated remnant (root key gone, the
		// hotfix subkey left behind). Delete it explicitly so legacy live trees fully clean.
		stray := commandRel(rel)
		for _, root := range i.activeRoots() {
			removed := false
			if i.store.Has(root, rel) {
				if err := i.store.DeleteTree(root, rel); err != nil {
					return wrapStore(err)
				}
				removed = true
			}
			if i.store.Has(root, stray) {
				if err := i.store.DeleteTree(root, stray); err != nil {
					return wrapStore(err)
				}
				removed = true
			}
			if removed {
				any = true
			}
		}
	}
	if i.removeLegacyVerbTrees() {
		any = true
	}
	if !any && !i.store.Has(User, appKeyRel()) {
		return ErrNotRegistered
	}

	// Path value: delete only when it points at one of OUR binaries (this install's main exe or
	// launcher — including the previous build's file names, since the same store key may still
	// hold what an earlier release wrote there). A value referencing the legacy FileConverter.exe
	// is foreign and stays (safety on mixed upgrades where the legacy MSI wrote its own path).
	if v, ok := i.store.GetString(User, appKeyRel(), PathValueName); ok {
		if i.paths.Executable == "" || v == i.paths.Executable ||
			(strings.EqualFold(v, filepath.Clean(i.paths.Executable))) ||
			commandReferencesOurBinary(v) ||
			(i.paths.Launcher != "" && strings.EqualFold(v, i.paths.Launcher)) {
			if err := i.store.DeleteValue(User, appKeyRel(), PathValueName); err != nil {
				return wrapStore(err)
			}
		}
	}
	// Drop the app key itself only when nothing (values or subkeys) remains.
	if i.store.Has(User, appKeyRel()) &&
		len(i.store.ValueNames(User, appKeyRel())) == 0 &&
		len(i.store.SubKeys(User, appKeyRel())) == 0 {
		if err := i.store.DeleteTree(User, appKeyRel()); err != nil {
			return wrapStore(err)
		}
	}
	notifyExplorerMenuChanged(i.store)
	return nil
}

// ---------------------------------------------------------------------------
// rebrand migration: cleaning the pre-rebrand shell\FileConverter verb trees
// ---------------------------------------------------------------------------

// ourBinaryBaseNames are every executable name this program has ever shipped under (the current
// GConverter pair plus the pre-rebrand build pair). A verb command whose referenced binary has one
// of these base names was written by THIS application; the legacy product's binaries
// (FileConverter.exe, FileConverterExtension.dll) never match.
var ourBinaryBaseNames = []string{
	"gconverter.exe",
	"gconverter-launcher.exe",
	"file-converter-go.exe",
	"shell-launcher.exe",
}

// commandReferencesOurBinary reports whether a registry command line invokes one of our binaries
// as its executable token. Quoted commands use the "..." head; unquoted ones (legacy/dev shapes
// with spaces in the path) end at the first .exe/.dll hit, else at the first space.
func commandReferencesOurBinary(cmdline string) bool {
	exe := cmdline
	if strings.HasPrefix(exe, `"`) {
		if end := strings.IndexByte(exe[1:], '"'); end >= 0 {
			exe = exe[1 : 1+end]
		}
	} else {
		low := strings.ToLower(exe)
		if idx := strings.Index(low, ".exe"); idx >= 0 {
			exe = exe[:idx+4]
		} else if idx := strings.Index(low, ".dll"); idx >= 0 {
			exe = exe[:idx+4]
		} else if sp := strings.IndexByte(exe, ' '); sp >= 0 {
			exe = exe[:sp]
		}
	}
	base := strings.ToLower(filepath.Base(strings.TrimSpace(exe)))
	for _, name := range ourBinaryBaseNames {
		if base == name {
			return true
		}
	}
	return false
}

// collectVerbCommandDefaults walks a verb tree (store-relative) and returns every "(Default)"
// value of its \command leaves — the executable evidence used to prove ownership.
func (i *Installer) collectVerbCommandDefaults(root Root, rel string) []string {
	var out []string
	if v, ok := i.store.GetString(root, rel, DefaultRegValue); ok &&
		strings.EqualFold(baseName(rel), "command") {
		out = append(out, v)
	}
	for _, sub := range i.store.SubKeys(root, rel) {
		out = append(out, i.collectVerbCommandDefaults(root, rel+"\\"+sub)...)
	}
	return out
}

func baseName(rel string) string {
	if idx := strings.LastIndexByte(rel, '\\'); idx >= 0 {
		return rel[idx+1:]
	}
	return rel
}

// removeLegacyVerbTrees deletes each Classes\<c>\shell\FileConverter tree that is unambiguously
// OURS (every command references our binaries, at least one command exists). Anything else —
// foreign commands, empty trees, COM/shellex keys (never enumerated here) — stays untouched.
// Returns whether any tree was removed. Failures are best-effort: a store error simply leaves
// that tree in place and never fails the whole Unregister (courtesy cleanup must not block the
// primary one).
func (i *Installer) removeLegacyVerbTrees() bool {
	any := false
	for _, class := range RootClasses {
		rel := legacyClassRootRel(class)
		for _, root := range i.activeRoots() {
			if !i.store.Has(root, rel) {
				continue
			}
			cmds := i.collectVerbCommandDefaults(root, rel)
			ours := len(cmds) > 0
			for _, c := range cmds {
				if !commandReferencesOurBinary(c) {
					ours = false
					break
				}
			}
			if !ours {
				continue
			}
			if err := i.store.DeleteTree(root, rel); err == nil {
				any = true
			}
		}
	}
	return any
}

// RegisterContextMenu is the docs/00 § 5.2 bound-method entrypoint (GUI path, no CLI argument).
func (i *Installer) RegisterContextMenu() error {
	return i.Register(context.Background(), "")
}

// UnregisterContextMenu mirrors it for the "Unregister Menu" button.
func (i *Installer) UnregisterContextMenu() error {
	return i.Unregister(context.Background(), "")
}

// SyncFromPresets rebuilds the verb cascade after a settings save — the entrypoint Worker A / the
// app calls (deliverable 3). It is a NO-OP when the menu was never registered (never auto-creates
// a registration the user did not choose). Because the rebuild goes through BuildVerbTree it also
// repairs legacy trees in place: pre-cascade trees gain the current shape and old hotfix-era trees
// that still own a stray root \command lose it (delete-then-write replaces the whole tree with the
// command-free cascade). HKLM is re-synced only when it already carries our subtree and the
// process is elevated.
func (i *Installer) SyncFromPresets(presets []*domain.Preset) error {
	registered := false
	for _, class := range RootClasses {
		if i.store.Has(User, classRootRel(class)) {
			registered = true
			break
		}
	}
	if !registered {
		return nil
	}
	exe := i.paths.Executable
	launcher := i.paths.Launcher
	if !fileExists(launcher) {
		launcher = ""
	}
	displayIcons := parseLegacyBool(boolValueOf(i.store, User, appKeyRel(), DisplayPresetIconsValueName))
	names := make([]string, 0, len(presets))
	for _, p := range presets {
		if p != nil {
			names = append(names, p.FullName)
		}
	}
	for _, class := range RootClasses {
		if err := i.store.DeleteTree(User, classRootRel(class)); err != nil {
			return wrapStore(err)
		}
		tree := BuildVerbTree(class, launcher, exe, names, displayIcons)
		if err := i.applyEntries(User, tree); err != nil {
			return err
		}
		if i.store.MachineAvailable() && i.store.Has(Machine, classRootRel(class)) {
			if err := i.store.DeleteTree(Machine, classRootRel(class)); err != nil {
				return wrapStore(err)
			}
			if err := i.applyEntries(Machine, tree); err != nil {
				return err
			}
		}
	}
	notifyExplorerMenuChanged(i.store)
	return nil
}

// IsRegistered reports whether the per-user cascade exists (UI status indicator, brief § D2).
// The root-settings-command hotfix was REVERSED (a classic verb owning BOTH a root \command and
// submenu children never expands its submenu), so a root \command is NO LONGER registration
// evidence: a class counts as registered when its root key exists, carries the GConverter label
// (MUIVerb — or the pre-revert tree generation's "(Default)" label) and has at least one cascade
// child under root\shell. Old hotfix-era trees match this test unchanged, so they stay
// "registered" and Register/SyncFromPresets repair them in place (dropping the stray command).
func (i *Installer) IsRegistered() bool {
	for _, class := range RootClasses {
		if i.cascadePresent(User, classRootRel(class)) {
			return true
		}
	}
	return false
}

// cascadePresent is the command-free registration probe: labelled root key + >=1 shell child.
func (i *Installer) cascadePresent(root Root, rel string) bool {
	if !i.store.Has(root, rel) {
		return false
	}
	labelled := false
	if v, ok := i.store.GetString(root, rel, MUIVerbValueName); ok && v == MenuTitle {
		labelled = true
	} else if v, ok := i.store.GetString(root, rel, DefaultRegValue); ok && v == MenuTitle {
		labelled = true // pre-revert tree generation labelled through (Default)
	}
	if !labelled {
		return false
	}
	return len(i.store.SubKeys(root, relKey(rel, "shell"))) > 0
}

// ---------------------------------------------------------------------------
// internals
// ---------------------------------------------------------------------------

func (i *Installer) activeRoots() []Root {
	if i.store.MachineAvailable() {
		return []Root{User, Machine}
	}
	return []Root{User}
}

func isLauncherBinaryPath(p string) bool {
	base := strings.ToLower(filepath.Base(strings.TrimSpace(p)))
	return strings.HasSuffix(base, "-launcher.exe") || base == "shell-launcher.exe"
}

func (i *Installer) applyEntries(root Root, tree []VerbEntry) error {
	for _, e := range tree {
		if e.IsDWORD {
			if err := i.store.SetDWORD(root, e.Key, e.Name, e.DWORD); err != nil {
				return wrapStore(err)
			}
			continue
		}
		if err := i.store.SetString(root, e.Key, e.Name, e.Value); err != nil {
			return wrapStore(err)
		}
	}
	return nil
}

// wrapStore ensures store failures that arrive unwrapped (e.g. from a custom Store) still carry
// the registry-write marker class; WriteError and PreconditionError pass through untouched.
func wrapStore(err error) error {
	if err == nil {
		return nil
	}
	var we *WriteError
	if errors.As(err, &we) {
		return err
	}
	var pe *PreconditionError
	if errors.As(err, &pe) {
		return err
	}
	return &WriteError{Inner: err, Op: "write", Path: "unknown"}
}

func fileExists(p string) bool {
	if p == "" {
		return false
	}
	_, err := os.Stat(p)
	return err == nil
}

func boolValueOf(s Store, root Root, rel, name string) (string, bool) {
	return s.GetString(root, rel, name)
}

// ---------------------------------------------------------------------------
// settings-file discovery (mirrors the legacy extension's own read path, docs/03 § 1.3/§ 1.4 —
// ONLY the Name attributes are needed, which sidesteps open issue #3 entirely)
// ---------------------------------------------------------------------------

type presetRef struct {
	XMLName  xml.Name `xml:"ConversionPreset"`
	FullName string   `xml:"Name,attr"`
}

type settingsRefs struct {
	XMLName xml.Name    `xml:"Settings"`
	Presets []presetRef `xml:"ConversionPreset"`
}

// PresetFullNamesFromSettings resolves the menu tree exactly like the legacy extension:
// %LOCALAPPDATA%\FileConverter\Settings.user.xml first, then Settings.default.xml next to the
// executable (PathHelpers.cs:14-28, docs/02 § 1.1). Errors are swallowed just like the extension
// does ("Can't handle this error in the explorer extension.") — the caller still gets the
// Configure-presets item, and re-registration after a save refreshes the tree.
func PresetFullNamesFromSettings(exePath string) []string {
	for _, candidate := range settingsCandidates(exePath) {
		data, err := os.ReadFile(candidate)
		if err != nil {
			continue
		}
		var doc settingsRefs
		if err := xml.Unmarshal(data, &doc); err != nil {
			continue
		}
		if len(doc.Presets) == 0 {
			continue
		}
		out := make([]string, 0, len(doc.Presets))
		for _, p := range doc.Presets {
			out = append(out, p.FullName)
		}
		return out
	}
	return nil
}

func settingsCandidates(exePath string) []string {
	var out []string
	local := os.Getenv("LOCALAPPDATA")
	if local == "" {
		if home, err := os.UserHomeDir(); err == nil {
			local = filepath.Join(home, "AppData", "Local")
		}
	}
	if local != "" {
		out = append(out, filepath.Join(local, "FileConverter", "Settings.user.xml"))
	}
	if exePath != "" {
		dir := filepath.Dir(exePath)
		out = append(out, filepath.Join(dir, "Settings.default.xml"))
		// Walk up up to 3 levels to locate repo assets/Settings.default.xml in dev/build/bin layouts
		cur := dir
		for depth := 0; depth < 3; depth++ {
			out = append(out, filepath.Join(cur, "assets", "Settings.default.xml"))
			parent := filepath.Dir(cur)
			if parent == cur {
				break
			}
			cur = parent
		}
	}
	return out
}
