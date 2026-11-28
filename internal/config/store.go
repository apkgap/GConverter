package config

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/apkgap/gconverter/internal/domain"
)

// Sentinel errors carrying the verbatim legacy user-facing texts (docs/02 § 1.4). Worker C maps
// these to exit codes / dialogs; this package never shows UI.
var (
	// ErrCorruptUserSettings is the legacy ErrorCantLoadSettings dialog text
	// (Resources.resx:589-591). Returned by Load under CorruptFail/CorruptAsk; the caller then
	// either re-calls Load with CorruptDeleteAndRebuild (dialog "Yes") or fails with exit 0x04
	// (dialog "No").
	ErrCorruptUserSettings = errors.New("Can't load file converter user settings. Do you want to fall back to default settings ?")

	// ErrDefaultSettingsMissing reproduces "Default settings not found at path {X}. You should try
	// to reinstall the application." (SettingsService.cs:62,179).
	ErrDefaultSettingsMissing = errors.New("Default settings not found. You should try to reinstall the application.")

	// ErrNilSettings is the legacy ArgumentNullException from SettingsService.Save(null) (line 190).
	ErrNilSettings = errors.New("The settings instance must not be nil.")

	// ErrPresetNameExists backs the CRUD duplicate-name rules (UI uniqueness loop,
	// SettingsViewModel.cs:559-566).
	ErrPresetNameExists = errors.New("A preset with the same name already exists.")
)

// Options configures a Store. Zero value is valid on a dev/CI machine: paths derive from
// %LOCALAPPDATA% and the running executable, exactly like the legacy FileConverterExtension.
// PathHelpers.cs:14-74.
type Options struct {
	// EmbeddedDefaultSettings is the //go:embed assets/Settings.default.xml payload handed over by
	// main.go (docs/00 § 8/§ 10: the embed lives in the root package; config never embeds). When
	// nil, the store falls back to reading file-converter-go/assets/Settings.default.xml relative
	// to the working directory in dev checkouts, and finally reports
	// ErrDefaultSettingsMissing.
	EmbeddedDefaultSettings []byte

	// LocalAppDataDir overrides Environment.SpecialFolder.LocalApplicationData (unit tests).
	// Empty means: %LOCALAPPDATA%, then os.UserHomeDir()/AppData/Local, then a temp dir error.
	LocalAppDataDir string

	// ExePath overrides the running executable path used to locate the install-dir
	// Settings.default.xml ("next to the executable", docs/02 § 1.1). Empty means os.Executable().
	ExePath string

	// HKCUSubkey overrides "Software\\GConverter" for tests (value name semantics unchanged).
	HKCUSubkey string

	// Log / LogError receive the legacy diagnostics lines ("Settings load time…",
	// "Fail to load file converter default settings. …"). nil is allowed (no-op). They mirror
	// Debug.Log / Debug.LogError(string) — never the coded variant; exit codes belong to C.
	Log      func(format string, args ...interface{})
	LogError func(message string)
}

// Store implements domain.StoreAPI. Safe for concurrent use: the loaded document pointer and the
// Registry.xml cache are mutex-guarded; callers mutating the returned *domain.Settings are
// expected to serialize their own edits like the legacy SettingsService singleton.
type Store struct {
	opts Options

	mu             sync.Mutex
	current        *domain.Settings
	registry       map[string]string
	registryOrder  []string
	registryLoaded bool
}

// New constructs a Store. See docs/00 § 15 for the wiring (Worker C constructs it in main.go
// with the embedded catalog bytes).
func New(opts Options) *Store {
	if opts.HKCUSubkey == "" {
		opts.HKCUSubkey = hkcuDefaultSubkey
	}
	return &Store{opts: opts, registry: map[string]string{}}
}

// compile-time contract check.
var _ domain.StoreAPI = (*Store)(nil)

// --- path topology (FileConverterExtension/PathHelpers.cs:14-74 + SettingsService.cs:31-39) ----

// Paths resolves the storage topology table of docs/02 § 1.1. GetUserDataFolderPath has the same
// side effect as legacy: the %LOCALAPPDATA%\FileConverter directory IS created as part of
// resolution.
func (s *Store) Paths() (domain.SettingsStorePaths, error) {
	return s.paths()
}

func (s *Store) paths() (domain.SettingsStorePaths, error) {
	local := s.opts.LocalAppDataDir
	if local == "" {
		local = os.Getenv("LOCALAPPDATA")
	}
	if local == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return domain.SettingsStorePaths{}, fmt.Errorf("can't resolve LocalApplicationData: %w", err)
		}
		local = filepath.Join(home, "AppData", "Local")
	}
	userDir := filepath.Join(local, "FileConverter")
	if err := os.MkdirAll(userDir, 0o755); err != nil {
		return domain.SettingsStorePaths{}, fmt.Errorf("can't create user data folder %s: %w", userDir, err)
	}

	exe := s.opts.ExePath
	if exe == "" {
		exe, _ = os.Executable()
	}
	appDir := ""
	if exe != "" {
		appDir = filepath.Dir(exe)
	}

	return domain.SettingsStorePaths{
		UserSettingsXML: filepath.Join(userDir, "Settings.user.xml"),
		DefaultSettingsXML: func() string {
			if appDir == "" {
				// Legacy DefaultSettingsFilePath returns null when the install path is unknown
				// (PathHelpers.cs:20-24); the embedded fallback covers it in the Go port.
				return ""
			}
			return filepath.Join(appDir, "Settings.default.xml")
		}(),
		TempSettingsXML: filepath.Join(userDir, "Settings.temp.xml"),
		RegistryXML:     filepath.Join(userDir, "Registry.xml"),
		DiagnosticsDir:  userDir,
		AppDir:          appDir,
	}, nil
}

// --- StoreAPI ----------------------------------------------------------------------------

// Load implements domain.StoreAPI with the exact legacy branch structure of SettingsService.Load
// (SettingsService.cs:118-184): user file first (migration + immediate save when the version
// differs), default catalog only when the user file is absent or was deleted per policy.
func (s *Store) Load(ctx context.Context, onCorrupt domain.CorruptPolicy) (*domain.Settings, error) {
	paths, err := s.paths()
	if err != nil {
		return nil, err
	}

	if fileExists(paths.UserSettingsXML) {
		userSettings, derr := func() (*domain.Settings, error) {
			data, rerr := os.ReadFile(paths.UserSettingsXML)
			if rerr != nil {
				return nil, rerr
			}
			return DecodeSettings(data)
		}()
		if derr == nil {
			if userSettings.SerializationVersion != domain.SettingsSchemaVersion {
				res, merr := MigrateSettingsToCurrentVersion(userSettings)
				if merr != nil {
					// Legacy: the migrator is OUTSIDE the try block — an exception escapes
					// and kills the process. Surface it as a hard error.
					return nil, merr
				}
				s.logf("File converter settings has been imported from version %d to version %d.", res.FromVersion, res.ToVersion)
				// R10 immediate persistence on the normal load path (SettingsService.cs:159).
				if err := s.save(paths, userSettings); err != nil {
					return nil, err
				}
			}
			s.setCurrent(userSettings)
			return userSettings, nil
		}
		s.loge("Fail to load file converter user settings. " + derr.Error())

		// Corrupt/unreadable user file — policy branch (SettingsService.cs:134-151).
		switch onCorrupt {
		case domain.CorruptDeleteAndRebuild:
			if rmErr := os.Remove(paths.UserSettingsXML); rmErr != nil && !errors.Is(rmErr, os.ErrNotExist) {
				return nil, fmt.Errorf("can't delete corrupt user settings %s: %w", paths.UserSettingsXML, rmErr)
			}
			// fall through to the default branch (legacy recursive this.Load())
			s.logf("User settings deleted; rebuilding from default catalog.")
		case domain.CorruptFail, domain.CorruptAsk:
			// CorruptAsk has no dialog in a headless package: the frontend is told via the
			// sentinel error and decides, then may re-call Load with CorruptDeleteAndRebuild.
			return nil, fmt.Errorf("%w (%s)", ErrCorruptUserSettings, paths.UserSettingsXML)
		}
	}

	settings, err := s.loadDefaults()
	if err != nil {
		return nil, err
	}
	s.setCurrent(settings)
	return settings, nil
}

// save marshals, cleans and writes through the staging temp file. Legacy Save returns bool and
// swallows XML failures into the log (app XmlHelpers.cs:17-27); the Go port surfaces them as
// errors because Wails bindings can log AND reject.
func (s *Store) Save(ctx context.Context, settings *domain.Settings) error {
	paths, err := s.paths()
	if err != nil {
		return err
	}
	if err := s.save(paths, settings); err != nil {
		return err
	}
	s.setCurrent(settings)
	return nil
}

func (s *Store) save(paths domain.SettingsStorePaths, settings *domain.Settings) error {
	if settings == nil {
		return ErrNilSettings
	}
	// Settings.Clean() runs over every preset on EVERY save (Settings.cs:32-38 +
	// SettingsService.cs:193).
	settings.Clean()

	data, err := EncodeSettings(settings)
	if err != nil {
		// Legacy app XmlHelpers.SaveToFile logs and swallows; the caller sees no failure. The
		// Go port logs first, then returns — Worker C decides UX.
		s.loge("Fail to save asset of type 'FileConverter.Settings'. The following exception was raised:\n " + err.Error())
		return err
	}

	// Crash safety: write Settings.temp.xml (SettingsService.UserSettingsTemporaryFilePath),
	// then atomically move it over Settings.user.xml and best-effort delete any leftover.
	// Legacy used File.Copy(temp,user,overwrite=true)+Delete(temp) (lines 195-200); a rename
	// gives the same "never truncate the user file" guarantee with fewer failure windows.
	if err := writeFileAtomic(paths.TempSettingsXML, paths.UserSettingsXML, data); err != nil {
		return err
	}
	s.logf("Settings saved to %s", paths.UserSettingsXML)
	return nil
}

// Revert reloads from disk, discarding in-memory edits (SettingsService.cs:112-116 re-runs Load).
func (s *Store) Revert(ctx context.Context) (*domain.Settings, error) {
	return s.Load(ctx, domain.CorruptFail)
}

// PostInstallInit implements the --post-install-init flow (SettingsService.cs:41-105) and the
// R9 structural refresh: corrupt user file is auto-deleted SILENTLY (no dialog on this path),
// migration runs without immediate save, every preset still flagged IsDefaultSettings is dropped,
// the shipped catalog is merged back (user names shadow defaults), the merged document is saved.
func (s *Store) PostInstallInit(ctx context.Context) (bool, error) {
	defaults, err := s.loadDefaults()
	if err != nil {
		// Legacy logs and returns false; caller maps to exit code 0x0F.
		return false, err
	}

	paths, err := s.paths()
	if err != nil {
		return false, err
	}

	var user *domain.Settings
	if fileExists(paths.UserSettingsXML) {
		data, rerr := os.ReadFile(paths.UserSettingsXML)
		if rerr == nil {
			user, err = DecodeSettings(data)
			if err != nil {
				user = nil
			}
		}
		if user == nil {
			// Silent auto-delete on this path (SettingsService.cs:70-77).
			if rmErr := os.Remove(paths.UserSettingsXML); rmErr != nil && !errors.Is(rmErr, os.ErrNotExist) {
				return false, fmt.Errorf("can't delete corrupt user settings: %w", rmErr)
			}
		}
	}

	if user != nil && user.SerializationVersion != domain.SettingsSchemaVersion {
		res, merr := MigrateSettingsToCurrentVersion(user)
		if merr != nil {
			return false, merr
		}
		// Legacy post-install log line uses "have been imported" (vs "has been" on Load): 157/85.
		s.logf("File converter settings have been imported from version %d to version %d.", res.FromVersion, res.ToVersion)
	}

	if user != nil {
		user.DropDefaultFlaggedPresets()
		user.MergeDefaults(defaults)
		defaults = user
	}

	if err := s.save(paths, defaults); err != nil {
		return false, err
	}
	s.setCurrent(defaults)
	return true, nil
}

// ExportPresets writes a <Presets> document (root override "Presets", no SerializationVersion —
// docs/02 § 2.7). Export of an empty list produces a valid empty document, matching the
// List<ConversionPreset> serializer.
func (s *Store) ExportPresets(ctx context.Context, path string, presets []*domain.Preset) error {
	data, err := EncodePresets(presets)
	if err != nil {
		return err
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		s.loge("Fail to save asset of type 'System.Collections.Generic.List`1[FileConverter.ConversionPreset]'. The following exception was raised:\n " + err.Error())
		return err
	}
	return nil
}

// ImportPresets reads a <Presets> document. NO version migration runs for imported presets
// (docs/02 § 2.7 point 4); decode-time renames/pruning still apply.
func (s *Store) ImportPresets(ctx context.Context, path string) ([]*domain.Preset, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("can't read preset file %s: %w", path, err)
	}
	return DecodePresets(data)
}

// RegistryValue reads %LOCALAPPDATA%\FileConverter\Registry.xml (lazy, cached). A missing key
// returns "" (legacy GetValue<T> default for string). A corrupt file behaves like legacy Load:
// log the failure, start empty, NEVER auto-delete.
func (s *Store) RegistryValue(ctx context.Context, key string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ensureRegistryLoadedLocked(); err != nil {
		return "", err
	}
	return s.registry[key], nil
}

// SetRegistryValue writes a key and persists immediately (the legacy finalizer-only save is a
// declared deviation — see BUILDLOG_A decision 8).
func (s *Store) SetRegistryValue(ctx context.Context, key, value string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ensureRegistryLoadedLocked(); err != nil {
		return err
	}
	if _, ok := s.registry[key]; !ok {
		s.registryOrder = append(s.registryOrder, key)
	}
	s.registry[key] = value
	return s.saveRegistryLocked()
}

func (s *Store) ensureRegistryLoadedLocked() error {
	if s.registryLoaded {
		return nil
	}
	s.registry = map[string]string{}
	s.registryOrder = nil
	s.registryLoaded = true

	paths, err := s.paths()
	if err != nil {
		return err
	}
	entries, lerr := LoadRegistryFile(paths.RegistryXML, func(dup string) {
		s.logf("Ignore registry entry %s.", dup)
	})
	if lerr != nil {
		// Legacy: log + start fresh, file is kept.
		s.loge("Fail to load registry. " + lerr.Error())
		return nil
	}
	for _, kv := range entries {
		if _, exists := s.registry[kv[0]]; !exists {
			s.registryOrder = append(s.registryOrder, kv[0])
		}
		s.registry[kv[0]] = kv[1]
	}
	return nil
}

func (s *Store) saveRegistryLocked() error {
	paths, err := s.paths()
	if err != nil {
		return err
	}
	entries := make([][2]string, 0, len(s.registry))
	for _, k := range s.registryOrder {
		if v, ok := s.registry[k]; ok {
			entries = append(entries, [2]string{k, v})
		}
	}
	data, err := EncodeRegistry(entries)
	if err != nil {
		s.loge("Fail to save registry. " + err.Error())
		return err
	}
	if err := os.WriteFile(paths.RegistryXML, data, 0o644); err != nil {
		s.loge("Fail to save registry. " + err.Error())
		return err
	}
	return nil
}

// --- default catalog resolution ---------------------------------------------------------

// loadDefaults implements the fallback chain: install-dir Settings.default.xml → embedded bytes
// → dev-checkout assets/Settings.default.xml (relative, never absolute; AGENTS.md § 1).
func (s *Store) loadDefaults() (*domain.Settings, error) {
	paths, err := s.paths()
	if err != nil {
		return nil, err
	}
	if paths.DefaultSettingsXML != "" && fileExists(paths.DefaultSettingsXML) {
		data, rerr := os.ReadFile(paths.DefaultSettingsXML)
		if rerr == nil {
			settings, derr := DecodeSettings(data)
			if derr == nil {
				return settings, nil
			}
			s.loge("Fail to load file converter default settings. " + derr.Error())
			return nil, derr
		}
		s.loge("Fail to load file converter default settings. " + rerr.Error())
	}
	if len(s.opts.EmbeddedDefaultSettings) > 0 {
		settings, derr := DecodeSettings(s.opts.EmbeddedDefaultSettings)
		if derr == nil {
			return settings, nil
		}
		s.loge("Fail to load file converter default settings. " + derr.Error())
		return nil, derr
	}
	// Dev checkout convenience: file-converter-go/assets/Settings.default.xml relative to the
	// working directory (tests run with cwd = package dir; production binaries always embed).
	const devPath = "../../assets/Settings.default.xml"
	if data, rerr := os.ReadFile(devPath); rerr == nil {
		settings, derr := DecodeSettings(data)
		if derr == nil {
			return settings, nil
		}
		s.loge("Fail to load file converter default settings. " + derr.Error())
		return nil, derr
	}
	legacyPath := paths.DefaultSettingsXML
	if legacyPath == "" {
		legacyPath = devPath
	}
	s.loge(fmt.Sprintf("Default settings not found at path %s. You should try to reinstall the application.", legacyPath))
	return nil, fmt.Errorf("%w (path %s)", ErrDefaultSettingsMissing, legacyPath)
}

// --- preset CRUD + folder hierarchy (docs/02 § 3.4/§ 3.5) ---------------------------------

// Current is the SettingsService.Settings singleton equivalent: the last document produced by
// Load/Save/PostInstallInit (may be nil before the first Load).
func (s *Store) Current() *domain.Settings {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.current
}

func (s *Store) setCurrent(settings *domain.Settings) {
	s.mu.Lock()
	s.current = settings
	s.mu.Unlock()
}

// PresetByFullName is Settings.GetPresetFromName (Settings.cs:27-30): ordinal case-sensitive
// whole-FullName comparison, first match in file order wins, nil otherwise.
func (s *Store) PresetByFullName(fullName string) *domain.Preset {
	cur := s.Current()
	if cur == nil {
		return nil
	}
	return cur.PresetByName(fullName)
}

// AddPreset appends a preset, reproducing the legacy data rule that duplicate FullNames are KEPT
// by the serializer (docs/02 § 3.4: two identical names both live in the file; lookups hit the
// first). UI callers should use SavePreset instead.
func (s *Store) AddPreset(p *domain.Preset) error {
	cur := s.requireCurrent()
	p.SplitFullName()
	cur.Presets = append(cur.Presets, p)
	return nil
}

// SavePreset is the upsert behind SettingsViewModel save (new/duplicate/update by FullName,
// docs/00 § 5.2): an existing first-match is REPLACED in place (file order preserved); otherwise
// the preset is appended.
func (s *Store) SavePreset(p *domain.Preset) error {
	cur := s.requireCurrent()
	p.SplitFullName()
	for i, existing := range cur.Presets {
		if existing != nil && existing.FullName == p.FullName {
			cur.Presets[i] = p
			return nil
		}
	}
	cur.Presets = append(cur.Presets, p)
	return nil
}

// DeletePreset removes the FIRST preset with the exact FullName (legacy list removal semantics);
// returns false when nothing matched. There is no default-preset protection (legacy parity).
func (s *Store) DeletePreset(fullName string) bool {
	cur := s.requireCurrent()
	for i, p := range cur.Presets {
		if p != nil && p.FullName == fullName {
			cur.Presets = append(cur.Presets[:i], cur.Presets[i+1:]...)
			return true
		}
	}
	return false
}

// RenamePreset sets a preset's FullName (re-splitting folders), rejecting empty or duplicate
// targets. ';' rejection is the UI layer's rule (SettingsViewModel); callers pass through.
func (s *Store) RenamePreset(oldFullName, newFullName string) error {
	cur := s.requireCurrent()
	if newFullName == "" {
		return ErrPresetNameExists
	}
	target := cur.PresetByName(newFullName)
	if target != nil {
		return ErrPresetNameExists
	}
	p := cur.PresetByName(oldFullName)
	if p == nil {
		return domain.ErrNilPreset
	}
	p.FullName = newFullName
	p.SplitFullName()
	return nil
}

// UniquePresetName reproduces the new-preset naming loop (SettingsViewModel.cs:559-566):
// "New preset", then "New preset (2)", "New preset (3)", … uniqueness checked against the
// sibling SHORT names within folderPrefix (not the whole tree).
func (s *Store) UniquePresetName(folderPrefix, baseName string) string {
	cur := s.Current()
	taken := map[string]bool{}
	if cur != nil {
		for _, p := range cur.Presets {
			if p == nil || !inFolder(p, folderPrefix) {
				continue
			}
			taken[p.ShortName] = true
		}
	}
	if !taken[baseName] {
		return baseName
	}
	for index := 2; ; index++ {
		candidate := fmt.Sprintf("%s (%d)", baseName, index)
		if !taken[candidate] {
			return candidate
		}
	}
}

// UniqueFolderName reproduces folder creation (SettingsViewModel.cs:510-517): "New folder", then
// "New folder (2)" … unique among the DIRECT children of parentPrefix.
func (s *Store) UniqueFolderName(parentPrefix, baseName string) string {
	cur := s.Current()
	taken := map[string]bool{}
	if cur != nil {
		for _, f := range FolderPaths(cur.Presets) {
			if parentOf(f) == parentPrefix {
				taken[shortFolder(f)] = true
			}
		}
	}
	if !taken[baseName] {
		return baseName
	}
	for index := 2; ; index++ {
		candidate := fmt.Sprintf("%s (%d)", baseName, index)
		if !taken[candidate] {
			return candidate
		}
	}
}

// FolderPaths lists every distinct folder chain implied by preset FullNames, in first-seen file
// order: "Scale 75%/To Mkv" contributes "Scale 75%". Deep chains contribute each ancestor chain
// once ("A", "A/B", …). This is the '/'-delimited hierarchy model consumed by the UI tree.
func FolderPaths(presets []*domain.Preset) []string {
	var out []string
	seen := map[string]bool{}
	for _, p := range presets {
		if p == nil {
			continue
		}
		chain := ""
		for _, folder := range p.ParentFoldersNames {
			if chain == "" {
				chain = folder
			} else {
				chain = chain + "/" + folder
			}
			if !seen[chain] {
				seen[chain] = true
				out = append(out, chain)
			}
		}
	}
	return out
}

// PresetsInFolder returns the presets whose FullName is inside folderPrefix (recursive == true
// includes deeper chains; false lists only the direct members).
func PresetsInFolder(presets []*domain.Preset, folderPrefix string, recursive bool) []*domain.Preset {
	var out []*domain.Preset
	for _, p := range presets {
		if p == nil {
			continue
		}
		if folderPrefix == "" {
			// Root: everything (the tree view groups children itself), or just parentless when
			// non-recursive.
			if recursive || len(p.ParentFoldersNames) == 0 {
				out = append(out, p)
			}
			continue
		}
		if !strings.HasPrefix(p.FullName, folderPrefix+"/") {
			continue
		}
		rest := strings.TrimPrefix(p.FullName, folderPrefix+"/")
		if recursive || !strings.Contains(rest, "/") {
			out = append(out, p)
		}
	}
	return out
}

// Merge is the free-function face of Settings.Merge (Settings.cs:40-59): dst is mutated — every
// preset of src whose FullName is absent in dst is appended, first occurrence wins, whole-preset
// precedence — and dst is returned. nil src leaves dst untouched (legacy null guard returns this).
func Merge(dst, src *domain.Settings) *domain.Settings {
	dst.MergeDefaults(src)
	return dst
}

// Clean is the free-function face of Settings.Clean (Settings.cs:32-38): strips every key that is
// not seeded for the preset's OutputType, using the domain compatibility matrix. Save() calls it
// automatically, matching SettingsService.Save:193.
func Clean(s *domain.Settings) {
	s.Clean()
}

func (s *Store) requireCurrent() *domain.Settings {
	cur := s.Current()
	if cur == nil {
		cur = domain.DefaultSettingsDocument()
		s.setCurrent(cur)
	}
	return cur
}

func inFolder(p *domain.Preset, folderPrefix string) bool {
	if folderPrefix == "" {
		return len(p.ParentFoldersNames) == 0
	}
	return strings.Join(p.ParentFoldersNames, "/") == folderPrefix
}

func parentOf(folderChain string) string {
	i := strings.LastIndex(folderChain, "/")
	if i < 0 {
		return ""
	}
	return folderChain[:i]
}

func shortFolder(folderChain string) string {
	i := strings.LastIndex(folderChain, "/")
	if i < 0 {
		return folderChain
	}
	return folderChain[i+1:]
}

// --- small fs helpers --------------------------------------------------------------------

func fileExists(path string) bool {
	st, err := os.Stat(path)
	return err == nil && !st.IsDir()
}

func readFileIfExists(path string) ([]byte, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return data, nil
}

// writeFileAtomic writes payload to tempPath, then renames it onto finalPath. os.Rename on
// Windows maps to MoveFileEx with MOVEFILE_REPLACE_EXISTING, so the destination is replaced in
// one step and a crash mid-write can only ever leave the temp file behind, never a truncated
// user settings file.
func writeFileAtomic(tempPath, finalPath string, payload []byte) error {
	if err := os.WriteFile(tempPath, payload, 0o644); err != nil {
		return fmt.Errorf("can't write settings temp file %s: %w", tempPath, err)
	}
	if err := os.Rename(tempPath, finalPath); err != nil {
		// Leave the temp file in place (legacy behavior on copy failure, SettingsService.cs:195).
		return fmt.Errorf("can't move settings into place %s: %w", finalPath, err)
	}
	return nil
}

func (s *Store) logf(format string, args ...interface{}) {
	if s.opts.Log != nil {
		s.opts.Log(format, args...)
	}
}

func (s *Store) loge(message string) {
	if s.opts.LogError != nil {
		s.opts.LogError(message)
	}
}
