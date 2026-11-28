// Pure TypeScript ports of the locked derived math and data tables in docs/00 § 2.4 / § 2.6 /
// § 2.9 / § 2.10 (mirrors of internal/domain helpers). No DOM, no Wails — unit-testable pure code.

import {
  CategoryAnimatedImage,
  CategoryAudio,
  CategoryDocument,
  CategoryImage,
  CategoryMisc,
  CategoryVideo,
  type ConversionState,
  type EncodingMode,
  DefaultOutputFileNameTemplate,
  type InputPostConversionAction,
  type OutputType,
  type VideoEncodingSpeed,
  SettingAudioBitrate,
  SettingAudioChannelCount,
  SettingAudioEncodingMode,
  SettingEnableAudio,
  SettingEnableFFMPEGCustomCommand,
  SettingFFMPEGCustomCommand,
  SettingImageClampSizePowerOf2,
  SettingImageMaximumSize,
  SettingImageQuality,
  SettingImageRotation,
  SettingImageScale,
  SettingVideoEncodingSpeed,
  SettingVideoFramesPerSecond,
  SettingVideoQuality,
  SettingVideoRotation,
  SettingVideoScale,
} from '../types/domain';

// ---------------------------------------------------------------------------
// § 2.4 compatibility matrix (Helpers.IsOutputTypeCompatibleWithCategory).
// ---------------------------------------------------------------------------

export const CATEGORY_COMPAT_TABLE: Readonly<Record<string, readonly string[]>> = {
  Aac: [CategoryAudio, CategoryVideo],
  Flac: [CategoryAudio, CategoryVideo],
  Mp3: [CategoryAudio, CategoryVideo],
  Ogg: [CategoryAudio, CategoryVideo],
  Wav: [CategoryAudio, CategoryVideo],
  Avi: [CategoryVideo, CategoryAnimatedImage],
  Mkv: [CategoryVideo, CategoryAnimatedImage],
  Mp4: [CategoryVideo, CategoryAnimatedImage],
  Ogv: [CategoryVideo, CategoryAnimatedImage],
  Webm: [CategoryVideo, CategoryAnimatedImage],
  Avif: [CategoryImage, CategoryDocument, CategoryAnimatedImage],
  Ico: [CategoryImage, CategoryDocument, CategoryAnimatedImage],
  Jpg: [CategoryImage, CategoryDocument, CategoryAnimatedImage],
  Png: [CategoryImage, CategoryDocument, CategoryAnimatedImage],
  Webp: [CategoryImage, CategoryDocument, CategoryAnimatedImage],
  Gif: [CategoryImage, CategoryVideo, CategoryAnimatedImage],
  Pdf: [CategoryImage, CategoryDocument],
};

// extensionCategories — Helpers.GetExtensionCategory switch as data (docs/00 § 2.4): 63 entries.
// `xcf` maps to Image but is deliberately absent from CompatibleInputExtensions (kept asymmetry).
const EXTENSION_CATEGORIES: Readonly<Record<string, string>> = {
  // Audio — Helpers.cs:33-46
  aac: CategoryAudio, aiff: CategoryAudio, ape: CategoryAudio, cda: CategoryAudio,
  flac: CategoryAudio, mp3: CategoryAudio, m4a: CategoryAudio, m4b: CategoryAudio,
  oga: CategoryAudio, ogg: CategoryAudio, opus: CategoryAudio, wav: CategoryAudio,
  wma: CategoryAudio,
  // Video — Helpers.cs:48-65
  '3gp': CategoryVideo, '3gpp': CategoryVideo, avi: CategoryVideo, bik: CategoryVideo,
  flv: CategoryVideo, m4v: CategoryVideo, mp4: CategoryVideo, mpg: CategoryVideo,
  mpeg: CategoryVideo, mov: CategoryVideo, mkv: CategoryVideo, ogv: CategoryVideo,
  rm: CategoryVideo, ts: CategoryVideo, vob: CategoryVideo, webm: CategoryVideo,
  wmv: CategoryVideo,
  // Image — Helpers.cs:67-89
  arw: CategoryImage, avif: CategoryImage, bmp: CategoryImage, cr2: CategoryImage,
  dds: CategoryImage, dng: CategoryImage, exr: CategoryImage, heic: CategoryImage,
  ico: CategoryImage, jfif: CategoryImage, jpg: CategoryImage, jpeg: CategoryImage,
  nef: CategoryImage, png: CategoryImage, psd: CategoryImage, raf: CategoryImage,
  tga: CategoryImage, tif: CategoryImage, tiff: CategoryImage, svg: CategoryImage,
  xcf: CategoryImage, webp: CategoryImage,
  // Animated Image — Helpers.cs:91-92
  gif: CategoryAnimatedImage,
  // Document — Helpers.cs:94-104
  pdf: CategoryDocument, doc: CategoryDocument, docx: CategoryDocument,
  ppt: CategoryDocument, pptx: CategoryDocument, odp: CategoryDocument,
  ods: CategoryDocument, odt: CategoryDocument, xls: CategoryDocument,
  xlsx: CategoryDocument,
};

/** Mirror of domain.CategoryOf (no leading dot, expects an already-lowercased extension). */
export function categoryOf(extension: string): string {
  return EXTENSION_CATEGORIES[extension] ?? CategoryMisc;
}

/** Mirror of domain.IsCategoryCompatibleWithOutputType (Misc is always tolerated). */
export function isCategoryCompatibleWithOutputType(outputType: OutputType, category: string): boolean {
  if (category === CategoryMisc) {
    return true;
  }
  const allowed = CATEGORY_COMPAT_TABLE[outputType];
  return allowed !== undefined && allowed.includes(category);
}

/** Mirror of domain.OfficeApplicationForExtension (Helpers.cs:321-342). */
export function officeApplicationForExtension(extension: string): '' | 'Word' | 'Excel' | 'PowerPoint' {
  switch (extension) {
    case 'doc':
    case 'docx':
    case 'odt':
      return 'Word';
    case 'ppt':
    case 'pptx':
    case 'odp':
      return 'PowerPoint';
    case 'ods':
    case 'xls':
    case 'xlsx':
      return 'Excel';
    default:
      return '';
  }
}

// ---------------------------------------------------------------------------
// § 2.6 DefaultSettings — the exact InitializeDefaultSettings seed dictionary per OutputType.
// `None` seeds nothing and has no UI. Ico/Pdf seed the empty map (legacy empty case bodies).
// ---------------------------------------------------------------------------

export function defaultSettingsFor(outputType: OutputType): Record<string, string> {
  switch (outputType) {
    case 'Aac':
      return { [SettingAudioBitrate]: '128', [SettingAudioChannelCount]: '0', [SettingEnableFFMPEGCustomCommand]: 'False', [SettingFFMPEGCustomCommand]: '' };
    case 'Flac':
      return { [SettingAudioChannelCount]: '0', [SettingEnableFFMPEGCustomCommand]: 'False', [SettingFFMPEGCustomCommand]: '' };
    case 'Ogg':
      return { [SettingAudioBitrate]: '160', [SettingAudioChannelCount]: '0', [SettingEnableFFMPEGCustomCommand]: 'False', [SettingFFMPEGCustomCommand]: '' };
    case 'Mp3':
      return { [SettingAudioEncodingMode]: 'Mp3VBR', [SettingAudioBitrate]: '190', [SettingAudioChannelCount]: '0', [SettingEnableFFMPEGCustomCommand]: 'False', [SettingFFMPEGCustomCommand]: '' };
    case 'Wav':
      return { [SettingAudioEncodingMode]: 'Wav16', [SettingAudioChannelCount]: '0', [SettingEnableFFMPEGCustomCommand]: 'False', [SettingFFMPEGCustomCommand]: '' };
    case 'Avi':
      return { [SettingEnableAudio]: 'True', [SettingVideoQuality]: '20', [SettingVideoScale]: '1', [SettingVideoRotation]: '0', [SettingAudioBitrate]: '190', [SettingEnableFFMPEGCustomCommand]: 'False', [SettingFFMPEGCustomCommand]: '' };
    case 'Mkv':
    case 'Mp4':
      return { [SettingEnableAudio]: 'True', [SettingVideoQuality]: '28', [SettingVideoEncodingSpeed]: 'Medium', [SettingVideoScale]: '1', [SettingVideoRotation]: '0', [SettingAudioBitrate]: '128', [SettingEnableFFMPEGCustomCommand]: 'False', [SettingFFMPEGCustomCommand]: '' };
    case 'Ogv':
      return { [SettingEnableAudio]: 'True', [SettingVideoQuality]: '7', [SettingVideoScale]: '1', [SettingVideoRotation]: '0', [SettingAudioBitrate]: '160', [SettingEnableFFMPEGCustomCommand]: 'False', [SettingFFMPEGCustomCommand]: '' };
    case 'Webm':
      return { [SettingEnableAudio]: 'True', [SettingAudioBitrate]: '160', [SettingVideoQuality]: '40', [SettingVideoScale]: '1', [SettingVideoRotation]: '0', [SettingEnableFFMPEGCustomCommand]: 'False', [SettingFFMPEGCustomCommand]: '' };
    case 'Avif':
      return { [SettingImageQuality]: '50', [SettingImageScale]: '1', [SettingImageRotation]: '0', [SettingImageClampSizePowerOf2]: 'False', [SettingImageMaximumSize]: '0' };
    case 'Gif':
      return { [SettingVideoScale]: '1', [SettingVideoRotation]: '0', [SettingVideoFramesPerSecond]: '15' };
    case 'Png':
      return { [SettingImageScale]: '1', [SettingImageRotation]: '0', [SettingImageClampSizePowerOf2]: 'False', [SettingImageMaximumSize]: '0' };
    case 'Jpg':
      return { [SettingImageQuality]: '90', [SettingImageScale]: '1', [SettingImageRotation]: '0', [SettingImageClampSizePowerOf2]: 'False', [SettingImageMaximumSize]: '0' };
    case 'Webp':
      return { [SettingImageQuality]: '40', [SettingImageScale]: '1', [SettingImageRotation]: '0', [SettingImageClampSizePowerOf2]: 'False', [SettingImageMaximumSize]: '0' };
    case 'Ico':
    case 'Pdf':
      return {};
    default:
      // domain.DefaultSettings(None) returns nil; the caller treats it as "no defaults exist"
      // (docs/00 § 2.6 / PROGRESS.md open issue 8). The Settings UI never offers `None` here.
      return {};
  }
}

/** Mirror of Preset.Clean: drop keys not seeded for the current OutputType (docs/00 § 2.5). */
export function cleanPresetSettings(
  outputType: OutputType,
  settings: Record<string, string>,
): Record<string, string> {
  const relevant = defaultSettingsFor(outputType);
  const out: Record<string, string> = {};
  for (const key of Object.keys(settings)) {
    if (Object.prototype.hasOwnProperty.call(relevant, key)) {
      out[key] = settings[key];
    }
  }
  return out;
}

/** Mirror of Preset.coerceInputTypes (docs/00 § 2.5): drop category-incompatible extensions. */
export function coerceInputTypes(outputType: OutputType, inputTypes: readonly string[]): string[] {
  return inputTypes.filter((ext) => isCategoryCompatibleWithOutputType(outputType, categoryOf(ext)));
}

/** Mirror of domain.NewPreset seeding: defaults for a freshly created preset's fields. */
export function newPresetDefaults(outputType: OutputType): {
  settings: Record<string, string>;
  outputFileNameTemplate: string;
  inputPostConversionAction: InputPostConversionAction;
} {
  return {
    settings: defaultSettingsFor(outputType),
    outputFileNameTemplate: DefaultOutputFileNameTemplate,
    inputPostConversionAction: 'None',
  };
}

// ---------------------------------------------------------------------------
// § 2.9 derived display math.
// ---------------------------------------------------------------------------

/** § 2.10 formatGoDuration — legacy TimeSpan.ToString("g") for non-negative whole-second spans. */
export function formatGoDuration(totalSeconds: number): string {
  const t = Math.floor(totalSeconds);
  const h = Math.floor(t / 3600);
  const m = Math.floor((t % 3600) / 60);
  const s = t % 60;
  const mm = String(m).padStart(2, '0');
  const ss = String(s).padStart(2, '0');
  return h === 0 ? `0:${mm}:${ss}` : `${h}:${mm}:${ss}`;
}

export interface EtaResult {
  /** -1 when nothing should be shown (legacy sentinel), else floored whole seconds. */
  secs: number;
  /** "~h:mm:ss" display text; "" when no ETA. */
  text: string;
}

/**
 * Port of ConversionJobToEstimatedRemainingDuration (docs/03 § 4.2 verbatim; docs/00 § 2.9):
 * empty while progress <= 0, while not InProgress, or while fewer than 10 s have elapsed;
 * otherwise `(1 - p) * elapsed / p`, floored, rendered `~{g}`.
 */
export function estimatedRemaining(
  state: ConversionState,
  startTime: string,
  now: number,
  progress: number,
): EtaResult {
  if (progress <= 0) {
    return { secs: -1, text: '' };
  }
  if (state === 'Unknown' || state === 'Ready' || state === 'Failed' || state === 'Done') {
    return { secs: -1, text: '' };
  }
  const startMs = Date.parse(startTime);
  if (Number.isNaN(startMs)) {
    return { secs: -1, text: '' };
  }
  const elapsedSeconds = (now - startMs) / 1000;
  if (elapsedSeconds < 10) {
    return { secs: -1, text: '' };
  }
  const remaining = ((1 - progress) * elapsedSeconds) / progress;
  const secs = Math.floor(remaining);
  return { secs, text: `~${formatGoDuration(secs)}` };
}

/** Port of domain.AggregateProgress (ConversionJobsToProgressValue — arithmetic mean, 0 empty). */
export function aggregateProgress(progresses: readonly number[]): number {
  if (progresses.length === 0) {
    return 0;
  }
  let sum = 0;
  for (const p of progresses) {
    sum += p;
  }
  return sum / progresses.length;
}

/** Port of domain.AggregateTaskbarState: first Failed wins "error", else first InProgress "normal". */
export function aggregateTaskbarState(states: readonly ConversionState[]): 'none' | 'normal' | 'error' {
  for (const s of states) {
    if (s === 'Failed') {
      return 'error';
    }
    if (s === 'InProgress') {
      return 'normal';
    }
  }
  return 'none';
}

// ---------------------------------------------------------------------------
// Enum value tables used by the Settings inspector (mirrors of the frozen unions).
// ---------------------------------------------------------------------------

export const ENCODING_MODES: readonly EncodingMode[] = [
  'Wav8', 'Wav16', 'Wav24', 'Wav32', 'Mp3VBR', 'Mp3CBR', 'OggVBR', 'AacVBR',
];

export const WAV_BIT_DEPTH_MODES: readonly EncodingMode[] = ['Wav8', 'Wav16', 'Wav24', 'Wav32'];

export const MP3_MODES: readonly EncodingMode[] = ['Mp3VBR', 'Mp3CBR'];

/** ConversionJob_FFMPEG.VideoEncodingSpeeds (ConversionJob_FFMPEG.cs:37-48) — 9 options. */
export const VIDEO_ENCODING_SPEEDS: readonly VideoEncodingSpeed[] = [
  'UltraFast', 'SuperFast', 'VeryFast', 'Faster', 'Fast', 'Medium', 'Slow', 'Slower', 'VerySlow',
];

export const POST_CONVERSION_ACTIONS: readonly InputPostConversionAction[] = [
  'None', 'MoveInArchiveFolder', 'Delete',
];

export const AUDIO_CHANNEL_COUNTS: readonly { value: string; labelKey: 'SameChannelCountOption' | 'MonoOption' | 'StereoOption' }[] = [
  { value: '0', labelKey: 'SameChannelCountOption' },
  { value: '1', labelKey: 'MonoOption' },
  { value: '2', labelKey: 'StereoOption' },
];

export const ROTATION_VALUES: readonly { value: string; titleKey: 'ZeroDegreesRotationTitle' | 'NinetyDegreesRotationTitle' | 'OneEightyDegreesRotationTitle' | 'TwoSeventyDegreesRotationTitle'; tooltipKey: 'ZeroDegreesRotationTooltip' | 'NinetyDegreesRotationTooltip' | 'OneEightyDegreesRotationTooltip' | 'TwoSeventyDegreesRotationTooltip' }[] = [
  { value: '0', titleKey: 'ZeroDegreesRotationTitle', tooltipKey: 'ZeroDegreesRotationTooltip' },
  { value: '90', titleKey: 'NinetyDegreesRotationTitle', tooltipKey: 'NinetyDegreesRotationTooltip' },
  { value: '180', titleKey: 'OneEightyDegreesRotationTitle', tooltipKey: 'OneEightyDegreesRotationTooltip' },
  { value: '270', titleKey: 'TwoSeventyDegreesRotationTitle', tooltipKey: 'TwoSeventyDegreesRotationTooltip' },
];

/**
 * OutputType selector order. Legacy built exactly 16 entries in this literal order
 * (`SettingsViewModel.cs:74-91`) and omitted Avif (docs/03 § 4.3). The locked bug fix (docs/00 § 16,
 * PROGRESS roster) restores Avif — inserted at the end of the image group, everything else verbatim.
 */
export const OUTPUT_SELECTOR_ORDER: readonly OutputType[] = [
  'Ogg', 'Mp3', 'Aac', 'Flac', 'Wav',
  'Mkv', 'Mp4', 'Ogv', 'Webm', 'Avi',
  'Png', 'Jpg', 'Webp', 'Avif',
  'Ico', 'Gif', 'Pdf',
];

/** Category header for each output type in the combo (ObjectToLocalizedString `String{X}Name`). */
export const OUTPUT_CATEGORY_HEADERS: readonly { category: string; types: readonly OutputType[] }[] = [
  { category: CategoryAudio, types: ['Ogg', 'Mp3', 'Aac', 'Flac', 'Wav'] },
  { category: CategoryVideo, types: ['Mkv', 'Mp4', 'Ogv', 'Webm', 'Avi'] },
  { category: CategoryImage, types: ['Png', 'Jpg', 'Webp', 'Avif', 'Ico'] },
  { category: CategoryAnimatedImage, types: ['Gif'] },
  { category: CategoryDocument, types: ['Pdf'] },
];
