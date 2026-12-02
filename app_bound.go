package main

// The Wails-bound methods of docs/00 § 5.2, implemented EXACTLY under those names — the
// frontend shim (frontend/wailsjs/go/main/App.d.ts, Worker D) references this list 1:1, and
// parameter names here match the shim's argument names per the § 5.4 convention.
//
// Error rule (§ 5.2): no method swallows errors into empty results — every failure rejects the
// frontend promise with the legacy verbatim string (and coded CLI errors render through
// domain.ErrorText, because app.log records them too).

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/apkgap/gconverter/internal/domain"
	"github.com/apkgap/gconverter/internal/ipc"
	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

// ---------------------------------------------------------------------------
// app identity / settings / presets
// ---------------------------------------------------------------------------

// GetAppInfo returns the paths + middleware resolution + locales view for Help/About (§ 5.2).
func (a *App) GetAppInfo() (domain.AppInfoDTO, error) {
	info := domain.AppInfoDTO{
		Version:   ipc.FullVersionString(),
		GoVersion: runtime.Version(),
		Platform:  fmt.Sprintf("%s/%s", runtime.GOOS, runtime.GOARCH),
		Locales:   domain.Locales(),
	}
	if a.deps.Store != nil {
		if p, err := a.deps.Store.Paths(); err == nil {
			info.UserSettingsPath = p.UserSettingsXML
			info.DefaultSettingsPath = p.DefaultSettingsXML
			info.DiagnosticsPath = p.DiagnosticsDir
		}
	}
	if a.log != nil && info.DiagnosticsPath == "" {
		info.DiagnosticsPath = a.log.Dir()
	}
	if a.deps.Middleware != nil {
		if p, src, err := a.deps.Middleware("ffmpeg.exe"); err == nil {
			info.FfmpegPath, info.MiddlewareSource = p, src
		}
		if p, src, err := a.deps.Middleware("gswin64c.exe"); err == nil {
			info.GhostscriptPath = p
			if info.MiddlewareSource == "" {
				info.MiddlewareSource = src
			} else if info.MiddlewareSource != src {
				info.MiddlewareSource += "+" + src
			}
		}
	}
	return info, nil
}

// GetSettings returns the live settings document (§ 5.1 SettingsDTO shape = domain.Settings JSON
// tags; D normalizes null maps/arrays).
func (a *App) GetSettings() (*domain.Settings, error) {
	if s := a.currentSettings(); s != nil {
		return s, nil
	}
	if err := a.reloadSettings(domain.CorruptAsk); err != nil {
		return nil, err
	}
	s := a.currentSettings()
	if s == nil {
		e := ipc.SettingsUnloadableError(a.userSettingsPath())
		return nil, fmt.Errorf("%s", e.Message)
	}
	return s, nil
}

// SaveSettings runs Settings.Clean() first and writes through StoreAPI (temp-file then copy,
// docs/02 § 1.0/§ 10), re-emits settings:changed, refreshes the shell verb tree, and applies the
// language change (§ 9 full re-render). The legacy pool-size read-once quirk (docs/03 § 7 A7)
// remains true for the engine ctor; the value persists either way.
func (a *App) SaveSettings(s domain.Settings) error {
	if a.deps.Store == nil {
		return fmt.Errorf("settings store not wired")
	}
	s.Normalize()
	s.Clean()
	if err := a.deps.Store.Save(a.contextOrBackground(), &s); err != nil {
		return err
	}
	a.mu.Lock()
	a.settings = &s
	a.locale = a.detectLocaleLocked(s.ApplicationLanguageName)
	a.mu.Unlock()
	a.emit(domain.EventSettingsChanged, &s)
	a.resyncContextMenu(&s)
	return nil
}

// RevertSettings reloads from disk discarding in-memory edits AND rebuilds the frontend view
// state through settings:changed — the deliberate fix of the legacy singleton staleness
// (docs/03 § 4.3 "Close without save").
func (a *App) RevertSettings() (*domain.Settings, error) {
	if a.deps.Store == nil {
		return nil, fmt.Errorf("settings store not wired")
	}
	s, err := a.deps.Store.Revert(a.contextOrBackground())
	if err != nil {
		return nil, err
	}
	if s == nil {
		return nil, fmt.Errorf("%s", ipc.SettingsUnloadableError(a.userSettingsPath()).Message)
	}
	a.mu.Lock()
	a.settings = s
	a.locale = a.detectLocaleLocked(s.ApplicationLanguageName)
	a.mu.Unlock()
	a.emit(domain.EventSettingsChanged, s)
	a.resyncContextMenu(s)
	return s, nil
}

// GetPresets returns the flattened preset list in file order (folder order preserved through
// ParentFoldersNames).
func (a *App) GetPresets() ([]*domain.Preset, error) {
	s := a.currentSettings()
	if s == nil {
		return nil, fmt.Errorf("%s", ipc.SettingsUnloadableError(a.userSettingsPath()).Message)
	}
	out := make([]*domain.Preset, 0, len(s.Presets))
	for _, p := range s.Presets {
		if p != nil {
			out = append(out, p)
		}
	}
	return out, nil
}

// SavePreset inserts-or-replaces by FullName (new/duplicate/update — § 5.2).
func (a *App) SavePreset(p domain.Preset) error {
	s := a.currentSettings()
	if s == nil {
		return fmt.Errorf("%s", ipc.SettingsUnloadableError(a.userSettingsPath()).Message)
	}
	p.SplitFullName()
	replaced := false
	for idx, existing := range s.Presets {
		if existing != nil && existing.FullName == p.FullName {
			s.Presets[idx] = &p
			replaced = true
			break
		}
	}
	if !replaced {
		s.Presets = append(s.Presets, &p)
	}
	return a.persistSettings(s)
}

// DeletePreset removes the exact-FullName preset with NO default-preset protection (legacy
// parity, docs/03 § 4.3: IsDefaultSettings presets are deletable; post-install re-adds them).
func (a *App) DeletePreset(fullName string) error {
	s := a.currentSettings()
	if s == nil {
		return fmt.Errorf("%s", ipc.SettingsUnloadableError(a.userSettingsPath()).Message)
	}
	kept := make([]*domain.Preset, 0, len(s.Presets))
	removed := false
	for _, p := range s.Presets {
		if p != nil && p.FullName == fullName {
			removed = true
			continue
		}
		kept = append(kept, p)
	}
	if !removed {
		return fmt.Errorf("Invalid conversion preset '%s'.", fullName)
	}
	s.Presets = kept
	return a.persistSettings(s)
}

// RenamePreset rejects ';' and '/' with the legacy PresetNode.cs:79-100 sentences verbatim and
// enforces sibling uniqueness ("The preset name is already used."). Only the last FullName
// segment (ShortName) changes; folder membership stays.
func (a *App) RenamePreset(oldFullName string, newFullName string) error {
	s := a.currentSettings()
	if s == nil {
		return fmt.Errorf("%s", ipc.SettingsUnloadableError(a.userSettingsPath()).Message)
	}
	newShort := newFullName
	newFolders := ""
	if i := strings.LastIndex(newFullName, "/"); i >= 0 {
		newFolders = newFullName[:i]
		newShort = newFullName[i+1:]
	}
	if err := validatePresetShortName(newShort); err != nil {
		return err
	}
	src := s.PresetByName(oldFullName)
	if src == nil {
		return fmt.Errorf("Invalid conversion preset '%s'.", oldFullName)
	}
	oldFolders := strings.Join(folderPrefix(src.FullName), "/")
	if newFolders != "" && newFolders != oldFolders {
		oldFolders = newFolders // explicit re-homing through the folder part of newFullName
	}
	target := joinFull(oldFolders, newShort)
	if target != oldFullName && s.PresetByName(target) != nil {
		return fmt.Errorf("The preset name is already used.")
	}
	// rename descendants (folder renames move whole subtrees, like the legacy tree recompute)
	prefixOld := oldFullName + "/"
	recomputed := make([]*domain.Preset, 0, len(s.Presets))
	for _, p := range s.Presets {
		if p == nil {
			continue
		}
		switch {
		case p.FullName == oldFullName:
			p.FullName = target
		case strings.HasPrefix(p.FullName, prefixOld):
			p.FullName = target + "/" + strings.TrimPrefix(p.FullName, prefixOld)
		}
		p.SplitFullName()
		recomputed = append(recomputed, p)
	}
	s.Presets = recomputed
	return a.persistSettings(s)
}

func validatePresetShortName(name string) error {
	if name == "" {
		return fmt.Errorf("The preset name can't be empty.")
	}
	if strings.Contains(name, ";") {
		return fmt.Errorf("The preset name can't contains the character ';'.")
	}
	if strings.Contains(name, "/") {
		return fmt.Errorf("The preset name can't contains the character '/'.")
	}
	return nil
}

func folderPrefix(fullName string) []string {
	parts := strings.Split(fullName, "/")
	return parts[:len(parts)-1]
}

func joinFull(folders, short string) string {
	if folders == "" {
		return short
	}
	return folders + "/" + short
}

// CreatePresetFolder returns the unique folder name ("New folder", then "New folder (2)",
// "(3)"… while a sibling collides — SettingsViewModel.cs:510-517). Empty folders cannot be
// persisted in the XML v4 schema (they exist only through preset FullNames); the name is kept
// session-visible, matching legacy where an empty folder never survived a reload.
func (a *App) CreatePresetFolder(name string, parent string) (string, error) {
	if err := validatePresetShortName(name); err != nil {
		return "", err
	}
	s := a.currentSettings()
	taken := func(candidate string) bool {
		prefix := joinFull(parent, candidate) + "/"
		if s != nil {
			for _, p := range s.Presets {
				if p != nil && strings.HasPrefix(p.FullName, prefix) {
					return true
				}
			}
		}
		a.mu.RLock()
		defer a.mu.RUnlock()
		return a.sessionFolders[joinFull(parent, candidate)]
	}
	unique := name
	for n := 2; taken(unique); n++ {
		unique = fmt.Sprintf("%s (%d)", name, n)
	}
	a.mu.Lock()
	a.sessionFolders[joinFull(parent, unique)] = true
	a.mu.Unlock()
	return unique, nil
}

// ImportPresets reads a <Presets> XML file, appends the presets (missing folders appear through
// their FullName prefixes — § 5.2 note), persists and returns the count. Legacy created no
// dedup pass (duplicates are flagged by validation instead, docs/03 § 4.3); port parity.
func (a *App) ImportPresets(path string) (int, error) {
	s := a.currentSettings()
	if s == nil || a.deps.Store == nil {
		return 0, fmt.Errorf("%s", ipc.SettingsUnloadableError(a.userSettingsPath()).Message)
	}
	presets, err := a.deps.Store.ImportPresets(a.contextOrBackground(), path)
	if err != nil {
		return 0, err
	}
	for _, p := range presets {
		if p != nil {
			p.SplitFullName()
			s.Presets = append(s.Presets, p)
		}
	}
	if err := a.persistSettings(s); err != nil {
		return 0, err
	}
	return len(presets), nil
}

// ExportPresets writes a <Presets> document; a folder node in fullNames expands recursively to
// all descendant presets (FillWithPresetsRecursively parity, docs/03 § 4.3). Returns count.
func (a *App) ExportPresets(path string, fullNames []string) (int, error) {
	s := a.currentSettings()
	if s == nil || a.deps.Store == nil {
		return 0, fmt.Errorf("%s", ipc.SettingsUnloadableError(a.userSettingsPath()).Message)
	}
	var picked []*domain.Preset
	seen := map[string]bool{}
	for _, name := range fullNames {
		prefix := name + "/"
		for _, p := range s.Presets {
			if p == nil || seen[p.FullName] {
				continue
			}
			if p.FullName == name || strings.HasPrefix(p.FullName, prefix) {
				seen[p.FullName] = true
				picked = append(picked, p)
			}
		}
	}
	if err := a.deps.Store.ExportPresets(a.contextOrBackground(), path, picked); err != nil {
		return 0, err
	}
	return len(picked), nil
}

// persistSettings is the shared Save + settings:changed + context-menu re-sync tail.
func (a *App) persistSettings(s *domain.Settings) error {
	if a.deps.Store == nil {
		return fmt.Errorf("settings store not wired")
	}
	s.Normalize()
	s.Clean()
	if err := a.deps.Store.Save(a.contextOrBackground(), s); err != nil {
		return err
	}
	a.mu.Lock()
	a.settings = s
	a.mu.Unlock()
	a.emit(domain.EventSettingsChanged, s)
	a.resyncContextMenu(s)
	return nil
}

// resyncContextMenu refreshes the installed verb tree after every settings save (deliverable:
// re-sync-on-settings-save entrypoint). A never-registered menu stays unregistered; a registered
// menu follows the preset tree. If the on-disk discovery failed, the embedded catalog names are
// used as the fallback tree (docs/03 § 1.4 fallback chain).
func (a *App) resyncContextMenu(s *domain.Settings) {
	if a.deps.Installer == nil || s == nil {
		return
	}
	if !a.deps.Installer.IsRegistered() {
		return
	}
	presets := make([]*domain.Preset, 0, len(s.Presets))
	for _, p := range s.Presets {
		if p != nil {
			presets = append(presets, p)
		}
	}
	if err := a.deps.Installer.SyncFromPresets(presets); err != nil {
		if a.log != nil {
			a.log.Log("Context menu re-sync failed: %v", err)
		}
	}
}

// ---------------------------------------------------------------------------
// template engine bindings (Worker A TemplateAPI through the frozen interface)
// ---------------------------------------------------------------------------

// PreviewOutputPath renders the live "Output" sample: numberIndex=1, numberMax=3 (§ 5.2).
func (a *App) PreviewOutputPath(inputPath string, template string, outputType domain.OutputType) (string, error) {
	if a.deps.Template == nil {
		return "", fmt.Errorf("template engine not wired")
	}
	if inputPath == "" {
		inputPath = a.T("OutputFileNameTemplateSample")
	}
	return a.deps.Template.Render(inputPath, outputType, template, 1, 3)
}

// sampleTemplateInvalidChars mirrors .NET Path.GetInvalidFileNameChars() order used by the
// legacy validator (control codes then the literal set; ':' intentionally NOT included, exactly
// like the framework array).
var sampleTemplateInvalidFileNameChars = buildInvalidFileNameChars()

func buildInvalidFileNameChars() []rune {
	out := make([]rune, 0, 37)
	for c := rune(0); c <= 0x1F; c++ {
		out = append(out, c)
	}
	return append(out, '"', '<', '>', '|', '?', '*')
}

// sampleTemplateInvalidPathChars mirrors .NET Path.GetInvalidPathChars() (framework order:
// literals then control codes; the first offending character wins the message).
var sampleTemplateInvalidPathChars = buildInvalidPathChars()

func buildInvalidPathChars() []rune {
	out := []rune{'"', '<', '>', '|'}
	for c := rune(0); c <= 0x1F; c++ {
		out = append(out, c)
	}
	return out
}

// ValidateTemplate reproduces PresetNode.cs:155-229 verbatim: renders the sample through the
// same engine and returns "" when valid, else the legacy English sentence (hardcoded strings
// outside Resources.resx — docs/03 § 5.2 final paragraph).
func (a *App) ValidateTemplate(template string, outputType domain.OutputType) (string, error) {
	if a.deps.Template == nil {
		return "", fmt.Errorf("template engine not wired")
	}
	sampleInput := a.T("OutputFileNameTemplateSample")
	if sampleInput == "OutputFileNameTemplateSample" {
		sampleInput = `C:\Music\Artist\Album\Song.wav`
	}
	out, err := a.deps.Template.Render(sampleInput, outputType, template, 1, 3)
	if err != nil {
		return "The output filename template is invalid", nil
	}
	if out == "" {
		return "The output filename template must produce a non empty result.", nil
	}
	if a.deps.Template.IsPathValid(out) {
		return "", nil
	}
	// Diagnostics cascade (verbatim legacy order):
	if !a.deps.Template.IsDrivePrefixValid(out) {
		return "The output filename template must define a root (for example c:\\, use (p) to use the input file path).", nil
	}
	filename := a.deps.Template.FileName(out)
	if filename == "" {
		return "The output file name must not be empty (use (f) to use the name of the input file).", nil
	}
	for _, c := range sampleTemplateInvalidFileNameChars {
		if strings.ContainsRune(filename, c) {
			return fmt.Sprintf("The output file name must not contains the character '%c'.", c), nil
		}
	}
	path := stripDriveAndFilename(out, filename)
	for _, c := range sampleTemplateInvalidPathChars {
		if path == "" {
			return "The output directory name must not be empty (use (d0), (d1), ... to use the name of the parent directories of the input file).", nil
		}
		if strings.ContainsRune(path, c) {
			return fmt.Sprintf("The output directory name must not contains the character '%c'.", c), nil
		}
	}
	for _, dir := range strings.Split(path, "\\") {
		if dir == "" {
			return "The output directory name must not be empty (use (d0), (d1), ... to use the name of the parent directories of the input file).", nil
		}
	}
	return "The output filename template is invalid", nil
}

// stripDriveAndFilename mirrors sampleOutputFilePath.Substring(3, len-3-filename): the middle
// directory section between the drive root and the file name.
func stripDriveAndFilename(full, filename string) string {
	if len(full) < 3 {
		return ""
	}
	body := full[3:]
	if idx := strings.LastIndex(body, filename); idx >= 0 {
		body = body[:idx]
	}
	return strings.TrimSuffix(body, "\\")
}

// ---------------------------------------------------------------------------
// queue bindings
// ---------------------------------------------------------------------------

// GetJobs snapshots the queue for the virtualized list.
func (a *App) GetJobs() []domain.JobDTO {
	if a.deps.Engine == nil {
		return []domain.JobDTO{}
	}
	return a.deps.Engine.Jobs()
}

// PickConversionFiles opens the desktop multi-file picker for the conversion queue.
func (a *App) PickConversionFiles(title string, pdfOnly bool) ([]string, error) {
	ctx := a.context()
	if ctx == nil {
		return nil, fmt.Errorf("file picker is unavailable before desktop startup")
	}
	options := wailsruntime.OpenDialogOptions{Title: title}
	if pdfOnly {
		options.Filters = []wailsruntime.FileFilter{{DisplayName: "PDF (*.pdf)", Pattern: "*.pdf"}}
	}
	paths, err := wailsruntime.OpenMultipleFilesDialog(ctx, options)
	if err != nil {
		return nil, err
	}
	if paths == nil {
		return []string{}, nil
	}
	return paths, nil
}

// EnqueueFiles registers a direct batch (drop-target UI). Returns the assigned job ids.
func (a *App) EnqueueFiles(presetName string, paths []string) ([]string, error) {
	if a.deps.Engine == nil {
		return nil, fmt.Errorf("conversion engine not wired")
	}
	s := a.currentSettings()
	if s == nil {
		return nil, fmt.Errorf("%s", ipc.SettingsUnloadableError(a.userSettingsPath()).Message)
	}
	if s.ConversionPresetByName(presetName) == nil {
		return nil, ipc.UnknownPresetError(presetName)
	}
	ids, err := a.deps.Engine.EnqueueBatch(a.contextOrBackground(), domain.EnqueueBatchRequest{
		BatchID:    ipc.NewBatchID(),
		PresetName: presetName,
		FilePaths:  paths,
	})
	if err != nil {
		return nil, err
	}
	a.deps.Engine.Start(a.contextOrBackground())
	return ids, nil
}

// CancelJob cancels one job; false when not cancelable (Office parity).
func (a *App) CancelJob(id string) bool {
	if a.deps.Engine == nil {
		return false
	}
	return a.deps.Engine.CancelJob(id)
}

// CancelAllJobs is the labelled Go-side addition (§ 4 CancelAllRequests).
func (a *App) CancelAllJobs() int {
	if a.deps.Engine == nil {
		return 0
	}
	return a.deps.Engine.CancelAllRequests()
}

// ---------------------------------------------------------------------------
// auto-exit + navigation bindings
// ---------------------------------------------------------------------------

// CancelAutoExit: parity with Application.CancelAutoExit plus the § 6.5 UI triggers
// (pointer-down / wheel / key on the queue window call this method).
func (a *App) CancelAutoExit() {
	if a.cancelAutoExitLocked() {
		a.emit(domain.EventAutoExitCountdown, domain.CountdownEvent{
			RemainingSeconds: domain.AutoExitCancelled,
			Cancelled:        true,
			Text:             "", // domain.AutoExitMessage(NaN) == "" (legacy MainViewModel clear)
		})
	}
}

// mainWindowPages mirrors NavigationService registration (§ 4.1: Help/Main/Settings are
// mainWindow=true; Diagnostics/Upgrade secondary).
var mainWindowPages = map[string]bool{
	domain.WindowHelp: true, domain.WindowMain: true, domain.WindowSettings: true,
}

var allPages = []string{
	domain.WindowHelp, domain.WindowMain, domain.WindowSettings,
	domain.WindowDiagnostics, domain.WindowUpgrade,
}

// GetActivePage lets the WebView recover navigation emitted before it subscribed.
func (a *App) GetActivePage() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.activePage == "" {
		return domain.WindowMain
	}
	return a.activePage
}

// ShowWindow routes to a page (§ 4.1 semantics: unknown key error, idempotent while visible,
// Settings/Diagnostics/Upgrade open cancel the auto-exit countdown).
func (a *App) ShowWindow(name string) {
	if !validPage(name) {
		if a.log != nil {
			a.log.Error(fmt.Sprintf("No such page: %s.", name))
		}
		return
	}
	a.mu.Lock()
	if a.shown[name] && a.activePage == name {
		a.mu.Unlock()
		a.raiseWindow()
		return
	}
	a.shown[name] = true
	a.activePage = name
	autoExitPages := name == domain.WindowSettings || name == domain.WindowDiagnostics ||
		name == domain.WindowUpgrade
	a.mu.Unlock()
	if autoExitPages && a.cancelAutoExitLocked() {
		a.emit(domain.EventAutoExitCountdown, domain.CountdownEvent{
			RemainingSeconds: domain.AutoExitCancelled, Cancelled: true, Text: "",
		})
	}
	a.emit(domain.EventAppNavigate, domain.NavigateEvent{Window: name})
	a.raiseWindow()
}

// CloseWindow applies § 4.1 close semantics: closing a mainWindow-class page cascades the
// secondary pages when no other main page remains shown; reaching zero shown pages quits the
// application (OnLastWindowClose parity, minus the dead upgrade-relaunch chain).
func (a *App) CloseWindow(name string) {
	if !validPage(name) {
		return
	}
	a.mu.Lock()
	if !a.shown[name] {
		a.mu.Unlock()
		return
	}
	delete(a.shown, name)
	var cascades []string
	if mainWindowPages[name] {
		otherMainShown := false
		for page := range a.shown {
			if mainWindowPages[page] {
				otherMainShown = true
				break
			}
		}
		if !otherMainShown {
			for page := range a.shown {
				if !mainWindowPages[page] {
					cascades = append(cascades, page)
				}
			}
			for _, p := range cascades {
				delete(a.shown, p)
			}
		}
	}
	quitNow := len(a.shown) == 0
	a.activePage = domain.WindowMain
	a.mu.Unlock()

	if quitNow {
		a.requestQuit()
		return
	}
	// Legacy visible effect of closing a page: the surviving MAIN window remains; the SPA
	// routes back to the queue. NavigateEvent stays inside the frozen WindowName set (§ 5.3).
	a.emit(domain.EventAppNavigate, domain.NavigateEvent{Window: domain.WindowMain})
}

func validPage(name string) bool {
	for _, p := range allPages {
		if p == name {
			return true
		}
	}
	return false
}

// ---------------------------------------------------------------------------
// diagnostics + shell + i18n + matrix bindings
// ---------------------------------------------------------------------------

// GetDiagnosticsLogs returns one tab per per-thread log file (docs/03 § 4.5: files ARE the
// export mechanism; the tab name is the file's thread-ish name without the extension).
func (a *App) GetDiagnosticsLogs() ([]domain.DiagnosticsTabDTO, error) {
	if a.log == nil {
		return nil, fmt.Errorf("diagnostics logger not wired")
	}
	dir := a.log.Dir()
	if dir == "" {
		return nil, nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasPrefix(e.Name(), "Diagnostics") &&
			strings.HasSuffix(e.Name(), ".log") {
			names = append(names, e.Name())
		}
	}
	sortDiagnosticsTabs(names)
	out := make([]domain.DiagnosticsTabDTO, 0, len(names))
	for _, n := range names {
		full := filepath.Join(dir, n)
		data, err := os.ReadFile(full)
		if err != nil {
			continue
		}
		out = append(out, domain.DiagnosticsTabDTO{
			Name:    strings.TrimSuffix(n, ".log"),
			Content: string(data),
			Path:    full,
		})
	}
	return out, nil
}

// RegisterContextMenu binds the shell installer ("Register / Refresh Windows Right-Click Menu");
// coded failure surface 0x05/0x0C comes from RunHeadless-style logging inside the installer call
// chain, mirrored here for the GUI path.
func (a *App) RegisterContextMenu() error {
	return a.runShellBinding(func() error { return a.deps.Installer.RegisterContextMenu() },
		"Failed to register shell extension.", domain.ExitRegisterFailed)
}

// UnregisterContextMenu removes ONLY this port's registry keys (internal/shell safety asserts).
func (a *App) UnregisterContextMenu() error {
	return a.runShellBinding(func() error { return a.deps.Installer.UnregisterContextMenu() },
		"Failed to unregister shell extension.", domain.ExitUnregisterFailed)
}

func (a *App) runShellBinding(op func() error, legacyPrefix string, code int) error {
	if a.deps.Installer == nil {
		return fmt.Errorf("shell installer not wired")
	}
	if err := op(); err != nil {
		coded := ipcErrText(legacyPrefix, err, code)
		if a.log != nil {
			a.log.ErrorCode(code, coded)
		}
		return fmt.Errorf("%s", coded)
	}
	if a.log != nil {
		a.log.Log("Shell context menu updated.")
	}
	return nil
}

func ipcErrText(legacyPrefix string, err error, code int) string {
	// Legacy wraps the installer failure under the CLI text ("Failed to register shell extension
	// {path}."). GUI has no path argument, so the message keeps the legacy stem plus the cause.
	return domain.ErrorText(fmt.Sprintf("%s %v", legacyPrefix, strings.TrimSuffix(err.Error(), ".")), code)
}

// CheckForUpgrade runs the version-manifest probe (best-effort network, docs/03 § 4.6 feed and
// one-day Registry gate). Returns nil when nothing newer exists; NEVER blocks startup (called
// async from startup and synchronously from the Upgrade view). The broken legacy
// download/install-on-exit chain is NOT ported (docs/00 § 13, docs/03 § 7 A1): the DTO carries
// the release URL and the frontend opens it.
func (a *App) CheckForUpgrade() (*domain.UpgradeInfoDTO, error) {
	return a.checkForUpgradeOnce(), nil
}

// GetLocales lists the frozen catalog codes in dropdown order (§ 9 / domain.Locales).
func (a *App) GetLocales() []string { return domain.Locales() }

// SetLocale persists ApplicationLanguageName, re-emits settings:changed and switches every
// Go-rendered string (countdown text, UserState re-renders on the next batch) — the deliberate
// full re-render improvement over the legacy "new threads only" behavior (docs/00 § 9).
func (a *App) SetLocale(code string) error {
	found := false
	for _, l := range domain.Locales() {
		if strings.EqualFold(l, code) {
			found = true
			code = l
			break
		}
	}
	if !found {
		return fmt.Errorf("Can't find supported culture info for culture %s. Fallback to default culture.", code)
	}
	if _, ok := a.catalogs[code]; !ok {
		// Frozen Locales() lists a culture whose JSON did not ship — surface honestly.
		return fmt.Errorf("locale catalog %s missing from embedded assets", code)
	}
	s := a.currentSettings()
	if s == nil {
		return fmt.Errorf("%s", ipc.SettingsUnloadableError(a.userSettingsPath()).Message)
	}
	s.ApplicationLanguageName = code
	a.mu.Lock()
	a.locale = code
	a.mu.Unlock()
	return a.persistSettings(s)
}

// GetExtensionMatrix answers the Settings-UI input-formats tree (§ 5.2): categories compatible
// with the output type (§ 2.4 matrix), legacy extension order inside each category, per-extension
// checked state and the Office availability annotations (§ 4.3 error coloring).
//
// The frozen § 5.2 signature has no preset parameter, so CHECKED reflects nothing yet (a fresh
// preset baseline — false/unchecked everywhere); Worker D overlays the live draft preset's
// inputTypes client-side. Documented in BUILDLOG_C.
func (a *App) GetExtensionMatrix(outputType domain.OutputType) []domain.ExtensionCategoryDTO {
	order := []string{
		domain.CategoryAudio, domain.CategoryVideo, domain.CategoryImage,
		domain.CategoryAnimatedImage, domain.CategoryDocument, domain.CategoryMisc,
	}
	// extensionCategories lives in internal/domain (keys.go); CategoryOf gives the lookup.
	byCat := map[string][]domain.ExtensionDTO{}
	for _, ext := range domain.CompatibleInputExtensions {
		cat := domain.CategoryOf(ext)
		dto := domain.ExtensionDTO{Name: ext, Checked: false}
		if office := domain.OfficeApplicationForExtension(ext); office != domain.OfficeNone {
			officeName := officeApplicationName(office)
			dto.OfficeApp = officeName
			if !officeInstalled(officeName) {
				dto.Error = a.T(officeMissingKey(officeName))
			}
		}
		byCat[cat] = append(byCat[cat], dto)
	}
	out := make([]domain.ExtensionCategoryDTO, 0, len(order))
	for _, cat := range order { // the loop IS the canonical order (no sort needed)
		if !domain.IsCategoryCompatibleWithOutputType(outputType, cat) {
			continue
		}
		exts := byCat[cat]
		if len(exts) == 0 {
			continue
		}
		checked := false // category tri-state baseline (IsThreeState parity handled client-side)
		out = append(out, domain.ExtensionCategoryDTO{
			Name: cat, Extensions: exts, Checked: &checked,
		})
	}
	return out
}

func officeApplicationName(o domain.OfficeApplication) string {
	switch o {
	case domain.OfficeWord:
		return "Word"
	case domain.OfficeExcel:
		return "Excel"
	case domain.OfficePowerPoint:
		return "PowerPoint"
	default:
		return ""
	}
}

func officeMissingKey(app string) string {
	switch app {
	case "Word":
		return "ErrorMicrosoftWordIsNotAvailable"
	case "Excel":
		return "ErrorMicrosoftExcelIsNotAvailable"
	case "PowerPoint":
		return "ErrorMicrosoftPowerPointIsNotAvailable"
	default:
		return "ErrorMicrosoftOfficeIsNotAvailable"
	}
}
