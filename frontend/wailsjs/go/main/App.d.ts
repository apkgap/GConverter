// HAND-WRITTEN WAILS v2 BINDING SHIM — docs/00 § 5.2 (27 bound methods, 25 rows) + § 5.4 convention.
// `wails build` regenerates this file in Phase 3; regeneration must keep these module paths and
// export names identical. Argument names match the Go parameter names in app.go (Worker C).
// The zero-`any` rule of AGENTS.md § 3.1 applies to frontend/src/**, not to this generated-mirror
// layer; every src/ consumer goes through src/lib/wails.ts.
import type {
  AppInfoDTO,
  DiagnosticsTabDTO,
  ExtensionCategoryDTO,
  JobDTO,
  OutputType,
  PresetDTO,
  SettingsDTO,
  UpgradeInfoDTO,
  WindowName,
} from '../../../src/types/domain';

export function GetAppInfo(): Promise<AppInfoDTO>;
export function GetSettings(): Promise<SettingsDTO>;
export function SaveSettings(s: SettingsDTO): Promise<void>;
export function RevertSettings(): Promise<SettingsDTO>;
export function GetPresets(): Promise<PresetDTO[]>;
export function SavePreset(p: PresetDTO): Promise<void>;
export function DeletePreset(fullName: string): Promise<void>;
export function RenamePreset(oldFullName: string, newFullName: string): Promise<void>;
export function CreatePresetFolder(name: string, parent: string): Promise<string>;
export function ImportPresets(path: string): Promise<number>;
export function ExportPresets(path: string, fullNames: string[]): Promise<number>;
export function PreviewOutputPath(inputPath: string, template: string, outputType: OutputType): Promise<string>;
export function ValidateTemplate(template: string, outputType: OutputType): Promise<string>;
export function GetJobs(): Promise<JobDTO[]>;
export function PickConversionFiles(title: string, pdfOnly: boolean): Promise<string[]>;

export function EnqueueFiles(presetName: string, paths: string[]): Promise<string[]>;
export function CancelJob(id: string): Promise<boolean>;
export function CancelAllJobs(): Promise<number>;
export function CancelAutoExit(): Promise<void>;
export function GetActivePage(): Promise<WindowName>;

export function ShowWindow(name: WindowName): Promise<void>;
export function CloseWindow(name: WindowName): Promise<void>;
export function GetDiagnosticsLogs(): Promise<DiagnosticsTabDTO[]>;
export function RegisterContextMenu(): Promise<void>;
export function UnregisterContextMenu(): Promise<void>;
export function CheckForUpgrade(): Promise<UpgradeInfoDTO | null>;
export function GetLocales(): Promise<string[]>;
export function SetLocale(code: string): Promise<void>;
export function GetExtensionMatrix(outputType: OutputType): Promise<ExtensionCategoryDTO[]>;

// --- MIDDLEWARE RELEASE PLAN ADDITIONS (docs/MIDDLEWARE_PLAN.md, app_middleware.go) ----------
// NOT part of the frozen 27 of § 5.2. `wails build` regeneration must emit these alongside the
// list above; argument names match the Go parameters in app_middleware.go. The Status shape is
// declared here (not in src/types/domain.ts, which stays frozen).
export interface MiddlewareStatus {
  name: string;
  state: string;
  path?: string;
  source?: string;
  version?: string;
  error?: string;
  percent?: number;
}

export function GetMiddlewareStatus(): Promise<MiddlewareStatus[]>;
export function InstallMiddleware(name: string, confirm: boolean): Promise<void>;
export function CancelMiddlewareInstall(name: string): Promise<boolean>;

// --- SELF-UPDATE ADDITIONS (docs/UPDATE_FLOW.md, app_upgrade.go) ----------------------------
// NOT part of the frozen 27 of § 5.2. `wails build` regeneration must emit these alongside the
// lists above; argument names match the Go parameters in app_upgrade.go. The Status shape is
// declared here (not in src/types/domain.ts, which stays frozen); internal/updater owns the
// Go struct and its JSON tags — keep the two in lockstep (docs/UPDATE_FLOW.md § Contract).
export interface UpdaterStatus {
  state: string; // 'idle' | 'downloading' | 'verifying' | 'staged' | 'swapping' | 'error'
  percent?: number;
  bytesDone: number;
  bytesTotal: number;
  stagedPath?: string;
  newVersion?: string;
  assetName?: string;
  assetSize?: number;
  hasChecksum: boolean;
  checksumSource?: string;
  deferred?: boolean;
  checkError?: string;
  noRelease?: boolean;
  lastCheck?: string;
  error?: string;
}

export function DownloadUpdate(confirm: boolean): Promise<void>;
export function GetUpdateStatus(): Promise<UpdaterStatus>;
export function ApplyUpdate(): Promise<void>;
export function CancelUpdate(): Promise<boolean>;
export function CleanupAfterUpdate(): Promise<number>;

