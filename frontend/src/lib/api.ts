// The narrow, fully-typed application-facing surface of the Wails boundary (docs/00 § 5.2/§ 5.3).
// src/lib/wails.ts implements it against the frozen wailsjs shims; src/lib/mock/bridge.ts implements
// it against test fixtures for standalone development (opt-in mockMode only).

import type {
  AppInfoDTO,
  BatchProgressDTO,
  ConversionJobsTerminated,
  CountdownEvent,
  DiagnosticsEvent,
  DiagnosticsTabDTO,
  ExtensionCategoryDTO,
  JobDTO,
  NavigateEvent,
  OutputType,
  PresetDTO,
  QueueSummaryDTO,
  SettingsDTO,
  UpgradeInfoDTO,
  WindowName,
} from '../types/domain';

/** All 27 bound methods of docs/00 § 5.2 with their TS-side names (camelCase of the Go names). */
export interface ApiSurface {
  getAppInfo(): Promise<AppInfoDTO>;
  getSettings(): Promise<SettingsDTO>;
  saveSettings(s: SettingsDTO): Promise<void>;
  revertSettings(): Promise<SettingsDTO>;
  getPresets(): Promise<PresetDTO[]>;
  savePreset(p: PresetDTO): Promise<void>;
  deletePreset(fullName: string): Promise<void>;
  renamePreset(oldFullName: string, newFullName: string): Promise<void>;
  createPresetFolder(name: string, parent: string): Promise<string>;
  importPresets(path: string): Promise<number>;
  exportPresets(path: string, fullNames: string[]): Promise<number>;
  previewOutputPath(inputPath: string, template: string, outputType: OutputType): Promise<string>;
  validateTemplate(template: string, outputType: OutputType): Promise<string>;
  getJobs(): Promise<JobDTO[]>;
  enqueueFiles(presetName: string, paths: string[]): Promise<string[]>;
  cancelJob(id: string): Promise<boolean>;
  cancelAllJobs(): Promise<number>;
  cancelAutoExit(): Promise<void>;
  showWindow(name: WindowName): Promise<void>;
  closeWindow(name: WindowName): Promise<void>;
  getDiagnosticsLogs(): Promise<DiagnosticsTabDTO[]>;
  registerContextMenu(): Promise<void>;
  unregisterContextMenu(): Promise<void>;
  checkForUpgrade(): Promise<UpgradeInfoDTO | null>;
  getLocales(): Promise<string[]>;
  setLocale(code: string): Promise<void>;
  getExtensionMatrix(outputType: OutputType): Promise<ExtensionCategoryDTO[]>;
}

/** The 7 frozen events of docs/00 § 5.3; every helper returns an unsubscribe function. */
export interface EventSurface {
  onJobsBatchUpdated(cb: (payload: BatchProgressDTO) => void): () => void;
  onQueueSummary(cb: (payload: QueueSummaryDTO) => void): () => void;
  onJobsCompleted(cb: (payload: ConversionJobsTerminated) => void): () => void;
  onAutoExitCountdown(cb: (payload: CountdownEvent) => void): () => void;
  onAppNavigate(cb: (payload: NavigateEvent) => void): () => void;
  onDiagnosticsEntry(cb: (payload: DiagnosticsEvent) => void): () => void;
  onSettingsChanged(cb: (payload: SettingsDTO) => void): () => void;
}

/** Window-level runtime helpers the shell needs (docs/00 § 5.4 subset + file drop, § 6.2/§ 6.5). */
export interface RuntimeSurface {
  browserOpenURL(url: string): void;
  windowShow(): void;
  quit(): void;
  canResolveFilePaths(): boolean;
  onFileDrop(cb: (x: number, y: number, paths: string[]) => void, useDropTarget: boolean): void;
  onFileDropOff(): void;
}
