// TypeScript mirror of internal/domain (docs/00 § 5.1, § 2, § 14). Enum wire values are the legacy
// C# text names — Go marshals them via MarshalText/UnmarshalText, never as ints.
// Frozen by Phase 2 Stage 0; keep byte-identical in spirit with internal/domain on every change.

// ---------------------------------------------------------------------------
// Enum string unions — docs/00 § 5.1, verbatim.
// ---------------------------------------------------------------------------
export type OutputType = 'None' | 'Aac' | 'Avi' | 'Avif' | 'Flac' | 'Gif' | 'Ico' | 'Jpg' | 'Mkv' |
  'Mp3' | 'Mp4' | 'Ogg' | 'Ogv' | 'Pdf' | 'Png' | 'Wav' | 'Webm' | 'Webp';
export type ConversionState = 'Unknown' | 'Ready' | 'InProgress' | 'Done' | 'Failed';
export type InputPostConversionAction = 'None' | 'MoveInArchiveFolder' | 'Delete';
export type HardwareAccelMode = 'Off' | 'CUDA' | 'AMF';
export type EncodingMode = 'Wav8' | 'Wav16' | 'Wav24' | 'Wav32' | 'Mp3VBR' | 'Mp3CBR' | 'OggVBR' | 'AacVBR';
export type VideoEncodingSpeed = 'UltraFast' | 'SuperFast' | 'VeryFast' | 'Faster' | 'Fast' |
  'Medium' | 'Slow' | 'Slower' | 'VerySlow';

export interface JobDTO {
  id: string; batchId: string; presetFullName: string; presetShortName: string;
  outputType: OutputType; inputPath: string; outputPaths: string[]; outputPath: string;
  state: ConversionState; userState: string; progress: number; startTime: string;
  errorMessage: string; cancelable: boolean; etaSeconds: number; etaText: string;
  /**
   * Wire-correct input category field (docs/00 § 2.8 Go tag `json:"inputCategory"`).
   * PROGRESS.md "Open issues (Stage 0)" item 1: the real key arriving from Go is
   * `inputCategory`; `category` below is the § 5.1 mirror name kept only as a legacy alias.
   */
  inputCategory: string;
  /** @deprecated § 5.1 mirror alias; the Go wire key is `inputCategory`. Prefer inputCategory. */
  category?: string;
  backend: string;
}
/** The 27 shipped culture codes in dropdown order — domain.Locales() (docs/00 § 9 / § 14). */
export const LOCALES: readonly string[] = [
  'en', 'th',
  'ar-EG', 'cs-CZ', 'de-DE', 'el-GR', 'es-ES', 'fa-IR', 'fr-FR', 'he-IL', 'hi-IN', 'hu-HU',
  'id-ID', 'it-IT', 'ja-JP', 'ko-KR', 'pl-PL', 'pt-BR', 'pt-PT', 'ru', 'sr-Cyrl', 'sr-Latn',
  'sv-SE', 'tr-TR', 'ur', 'vi-VN', 'zh-CN', 'zh-TW',
] as const;

/**
 * The 17 real output types in declaration order, excluding `None` — mirror of domain.OutputTypes()
 * (docs/00 § 2.2). The Settings combo renders these with the Avif bug fix applied (docs/03 § 4.3).
 */
export const OUTPUT_TYPES: readonly OutputType[] = [
  'Aac', 'Avi', 'Avif', 'Flac', 'Gif', 'Ico', 'Jpg', 'Mkv', 'Mp3', 'Mp4', 'Ogg', 'Ogv', 'Pdf',
  'Png', 'Wav', 'Webm', 'Webp',
] as const;

export interface QueueSummaryDTO {
  total: number; queued: number; running: number; done: number; failed: number;
  meanProgress: number; taskbarState: 'none' | 'normal' | 'error'; allSucceed: boolean;
}
export interface BatchProgressDTO {
  batchId: string; generatedAt: string; jobs: JobDTO[]; totals: QueueSummaryDTO;
}
export interface PresetDTO {
  fullName: string; outputType: OutputType; isDefaultSettings: boolean; inputTypes: string[];
  inputPostConversionAction: InputPostConversionAction; settings: Record<string, string>;
  outputFileNameTemplate: string; parentFoldersNames: string[]; shortName: string;
}
export interface SettingsDTO {
  serializationVersion: number; applicationLanguageName: string;
  exitApplicationWhenConversionsFinished: boolean;
  durationBetweenEndOfConversionsAndApplicationExit: number;
  maximumNumberOfSimultaneousConversions: number; presets: PresetDTO[];
  checkUpgradeAtStartup: boolean; copyFilesInClipboardAfterConversion: boolean;
  hardwareAccelerationMode: HardwareAccelMode;
  // GConverter addition (backend default ON — the Go decoder treats an absent XML element as
  // true). When enabled, each conversion run collects its outputs into a
  // "GConverter - <OutputType> - <yyyy-MM-dd HH-mm>" folder next to every source directory;
  // presets whose template redirects the output elsewhere are left alone (skip rule).
  groupOutputsIntoRunFolder: boolean;
}

// ---------------------------------------------------------------------------
// Resolved (Worker D): the § 5.1 mirror named the input-category field `category` while the Go
// JobDTO JSON tag is `inputCategory` (docs/00 § 2.8 vs § 5.1 contradiction, PROGRESS.md open
// issue 1). `inputCategory` is the normative wire field the UI reads; `category` survives as an
// optional alias so the frozen § 5.1 shape still type-checks. src/lib/wails.ts normalizes any
// payload that only carries the old alias.
// ---------------------------------------------------------------------------

// ---------------------------------------------------------------------------
// Conversion setting keys — internal/domain/keys.go § 2.3 (values are XML wire-format-critical).
// ---------------------------------------------------------------------------
export const SettingAudioEncodingMode = 'AudioEncodingMode';
export const SettingAudioBitrate = 'AudioBitrate';
export const SettingAudioChannelCount = 'AudioChannelCount';
export const SettingImageQuality = 'ImageQuality';
export const SettingImageScale = 'ImageScale';
export const SettingImageRotation = 'ImageRotation';
export const SettingImageClampSizePowerOf2 = 'ImageClampSizePowerOf2';
export const SettingImageMaximumSize = 'ImageMaximumSize';
export const SettingVideoQuality = 'VideoQuality';
export const SettingVideoEncodingSpeed = 'VideoEncodingSpeed';
export const SettingVideoScale = 'VideoScale';
export const SettingVideoRotation = 'VideoRotation';
export const SettingVideoFramesPerSecond = 'VideoFramesPerSecond';
export const SettingFFMPEGCustomCommand = 'FFMPEGCustomCommand';
export const SettingEnableAudio = 'EnableAudio';
export const SettingEnableVideo = 'EnableVideo'; // dead: seeded nowhere, read nowhere
export const SettingEnableFFMPEGCustomCommand = 'EnableFFMPEGCustomCommand';

export const LegacySettingBitrate = 'Bitrate'; // -> SettingAudioBitrate (migration R4)
export const LegacySettingEncoding = 'Encoding'; // -> SettingAudioEncodingMode (migration R5)

export const SettingKeysInOutputTypeOrder: readonly string[] = [
  SettingAudioEncodingMode, SettingAudioBitrate, SettingAudioChannelCount, SettingImageQuality,
  SettingImageScale, SettingImageRotation, SettingImageClampSizePowerOf2, SettingImageMaximumSize,
  SettingVideoQuality, SettingVideoEncodingSpeed, SettingVideoScale, SettingVideoRotation,
  SettingVideoFramesPerSecond, SettingFFMPEGCustomCommand, SettingEnableAudio,
  SettingEnableVideo, SettingEnableFFMPEGCustomCommand,
] as const;

// Category names — internal/domain/keys.go § 2.3 / Helpers.cs:344-353.
export const CategoryAudio = 'Audio';
export const CategoryVideo = 'Video';
export const CategoryImage = 'Image';
export const CategoryAnimatedImage = 'Animated Image';
export const CategoryDocument = 'Document';
export const CategoryMisc = 'Misc';

export const DefaultOutputFileNameTemplate = '(p)(f)';
export const IntermediatePresetNameImage = 'To compatible image';
export const IntermediatePresetNamePDF = 'Pdf to image';

// Helpers.CompatibleInputExtensions § 2.4: 62 entries, deliberately NO "xcf" although
// CategoryOf("xcf") === "Image" in the 63-entry map (docs/00 § 2.4).
export const CompatibleInputExtensions: readonly string[] = [
  '3gp', '3gpp', 'aac', 'aiff', 'ape', 'arw', 'avi', 'avif', 'bik', 'bmp', 'cda', 'cr2', 'dds',
  'dng', 'doc', 'docx', 'exr', 'flac', 'flv', 'gif', 'heic', 'ico', 'jfif', 'jpg', 'jpeg', 'm4a',
  'm4b', 'm4v', 'mkv', 'mov', 'mp3', 'mp4', 'mpg', 'mpeg', 'nef', 'odp', 'ods', 'odt', 'oga',
  'ogg', 'ogv', 'opus', 'pdf', 'png', 'ppt', 'pptx', 'psd', 'raf', 'rm', 'svg', 'tga', 'tif',
  'tiff', 'ts', 'vob', 'wav', 'webm', 'webp', 'wma', 'wmv', 'xls', 'xlsx',
] as const;

export const SettingsSchemaVersion = 4;

// ---------------------------------------------------------------------------
// Event names + payload types — internal/domain/events.go § 5.3 / § 14 (frozen strings).
// ---------------------------------------------------------------------------
export const EventJobsBatchUpdated = 'jobs:batch-updated';
export const EventQueueSummary = 'queue:summary';
export const EventJobsCompleted = 'jobs:completed';
export const EventAutoExitCountdown = 'app:auto-exit-countdown';
export const EventAppNavigate = 'app:navigate';
export const EventDiagnosticsEntry = 'diagnostics:entry';
export const EventSettingsChanged = 'settings:changed';

export type WindowName = string;
export const WindowHelp: WindowName = 'Help';
export const WindowMain: WindowName = 'Main';
export const WindowSettings: WindowName = 'Settings';
export const WindowDiagnostics: WindowName = 'Diagnostics';
export const WindowUpgrade: WindowName = 'Upgrade';

// Payload of "jobs:completed" — docs/00 § 5.3 fixes the JSON shape as { allSucceed: boolean }.
// (Go side: domain.ConversionJobsTerminated currently carries no json tag; see PROGRESS.md open
// issues — Worker C aligns one side.)
export interface ConversionJobsTerminated {
  allSucceed: boolean;
}

export interface CountdownEvent {
  remainingSeconds: number;
  cancelled: boolean;
  text: string;
}

export interface NavigateEvent {
  window: WindowName;
}

export interface DiagnosticsEvent {
  thread: string;
  level: 'log' | 'error';
  text: string;
  code?: number;
}

export interface DiagnosticsTabDTO {
  name: string;
  content: string;
  path: string;
}

export interface UpgradeInfoDTO {
  latest: string;
  installed: string;
  available: boolean;
  url: string;
}

export interface ExtensionDTO {
  name: string;
  checked: boolean;
  officeApp: string; // '' | 'Word' | 'Excel' | 'PowerPoint'
  error: string; // legacy ErrorMicrosoft*IsNotAvailable text, '' when Office is present
}

export interface ExtensionCategoryDTO {
  name: string;
  extensions: ExtensionDTO[];
  checked: boolean | null; // null == indeterminate (IsThreeState parity)
}

// ---------------------------------------------------------------------------
// Remaining § 2.8 DTO mirrors (field names = Go JSON tags).
// ---------------------------------------------------------------------------
export interface AppInfoDTO {
  version: string;
  goVersion: string;
  platform: string;
  userSettingsPath: string;
  defaultSettingsPath: string;
  diagnosticsPath: string;
  ffmpegPath: string;
  ghostscriptPath: string;
  middlewareSource: string; // 'exe-dir' | 'legacy-middleware' | 'env' | 'path'
  locales: string[];
}

export interface CLIOptions {
  showHelp: boolean;
  showSettings: boolean;
  verbose: boolean;
  postInstallInit: boolean;
  registerShellExtension: string;
  unregisterShellExtension: string;
  printVersion: boolean;
  conversionPresetName: string;
  inputFilesListPath: string;
  inputFiles: string[];
  unknownArgument: string;
}

export interface EnqueueBatchRequest {
  batchId: string;
  presetName: string;
  filePaths: string[];
}

export interface MenuEntry {
  fullName: string;
  shortName: string;
  folders: string[];
  inputTypes: string[];
  enabled: boolean;
}
