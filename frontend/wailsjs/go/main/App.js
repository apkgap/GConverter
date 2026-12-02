// HAND-WRITTEN WAILS v2 BINDING SHIM (docs/00 § 5.4) — the Wails v2 calling convention is
// window.go.main.App.<Method>(args); Phase 3 regeneration by `wails build` must emit this shape.
export function GetAppInfo() {
  return window.go.main.App.GetAppInfo();
}

export function GetSettings() {
  return window.go.main.App.GetSettings();
}

export function SaveSettings(s) {
  return window.go.main.App.SaveSettings(s);
}

export function RevertSettings() {
  return window.go.main.App.RevertSettings();
}

export function GetPresets() {
  return window.go.main.App.GetPresets();
}

export function SavePreset(p) {
  return window.go.main.App.SavePreset(p);
}

export function DeletePreset(fullName) {
  return window.go.main.App.DeletePreset(fullName);
}

export function RenamePreset(oldFullName, newFullName) {
  return window.go.main.App.RenamePreset(oldFullName, newFullName);
}

export function CreatePresetFolder(name, parent) {
  return window.go.main.App.CreatePresetFolder(name, parent);
}

export function ImportPresets(path) {
  return window.go.main.App.ImportPresets(path);
}

export function ExportPresets(path, fullNames) {
  return window.go.main.App.ExportPresets(path, fullNames);
}

export function PreviewOutputPath(inputPath, template, outputType) {
  return window.go.main.App.PreviewOutputPath(inputPath, template, outputType);
}

export function ValidateTemplate(template, outputType) {
  return window.go.main.App.ValidateTemplate(template, outputType);
}

export function GetJobs() {
  return window.go.main.App.GetJobs();
}

export function PickConversionFiles(title, pdfOnly) {
  return window.go.main.App.PickConversionFiles(title, pdfOnly);
}

export function EnqueueFiles(presetName, paths) {
  return window.go.main.App.EnqueueFiles(presetName, paths);
}

export function CancelJob(id) {
  return window.go.main.App.CancelJob(id);
}

export function CancelAllJobs() {
  return window.go.main.App.CancelAllJobs();
}

export function CancelAutoExit() {
  return window.go.main.App.CancelAutoExit();
}

export function GetActivePage() {
  return window.go.main.App.GetActivePage();
}

export function ShowWindow(name) {
  return window.go.main.App.ShowWindow(name);
}

export function CloseWindow(name) {
  return window.go.main.App.CloseWindow(name);
}

export function GetDiagnosticsLogs() {
  return window.go.main.App.GetDiagnosticsLogs();
}

export function RegisterContextMenu() {
  return window.go.main.App.RegisterContextMenu();
}

export function UnregisterContextMenu() {
  return window.go.main.App.UnregisterContextMenu();
}

export function CheckForUpgrade() {
  return window.go.main.App.CheckForUpgrade();
}

export function GetLocales() {
  return window.go.main.App.GetLocales();
}

export function SetLocale(code) {
  return window.go.main.App.SetLocale(code);
}

export function GetExtensionMatrix(outputType) {
  return window.go.main.App.GetExtensionMatrix(outputType);
}

// Middleware release-plan additions (docs/MIDDLEWARE_PLAN.md; App.d.ts declares the types).
export function GetMiddlewareStatus() {
  return window.go.main.App.GetMiddlewareStatus();
}

export function InstallMiddleware(name, confirm) {
  return window.go.main.App.InstallMiddleware(name, confirm);
}

export function CancelMiddlewareInstall(name) {
  return window.go.main.App.CancelMiddlewareInstall(name);
}

// Self-update additions (docs/UPDATE_FLOW.md; App.d.ts declares UpdaterStatus).
export function DownloadUpdate(confirm) {
  return window.go.main.App.DownloadUpdate(confirm);
}

export function GetUpdateStatus() {
  return window.go.main.App.GetUpdateStatus();
}

export function ApplyUpdate() {
  return window.go.main.App.ApplyUpdate();
}

export function CancelUpdate() {
  return window.go.main.App.CancelUpdate();
}

export function CleanupAfterUpdate() {
  return window.go.main.App.CleanupAfterUpdate();
}
