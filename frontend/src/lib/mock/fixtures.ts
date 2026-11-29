// ===========================================================================
// TEST-ONLY FIXTURES — isolated mockMode data for standalone frontend development.
// These objects are NEVER used when the real Wails bridge is present and mockMode is off
// (see src/lib/wails.ts: mockMode requires `?fcmock=1` or VITE_FC_MOCK=1). They do not
// participate in any shipped conversion path.
// ===========================================================================

import type { AppInfoDTO, DiagnosticsEvent, JobDTO, SettingsDTO, UpgradeInfoDTO } from '../../types/domain';
import { defaultSettingsFor } from '../domainMath';

export const MOCK_VERSION = '2.2.0-mock';

export function mockAppInfo(): AppInfoDTO {
  return {
    version: MOCK_VERSION,
    goVersion: 'dev-harness (no Go backend attached)',
    platform: 'mock',
    userSettingsPath: '%LOCALAPPDATA%\\FileConverter\\Settings.user.xml',
    defaultSettingsPath: 'assets/Settings.default.xml (embedded)',
    diagnosticsPath: '%LOCALAPPDATA%\\FileConverter\\Diagnostics-mock',
    ffmpegPath: '../FileConverter/Middleware/ffmpeg/ffmpeg.exe',
    ghostscriptPath: 'gswin64c.exe (PATH)',
    middlewareSource: 'legacy-middleware',
    locales: ['en', 'th'],
  };
}

function isoNow(offsetSeconds = 0): string {
  return new Date(Date.now() + offsetSeconds * 1000).toISOString();
}

/** Five fixture jobs, one per ConversionState — exercises every row color/branch in QueueView. */
export function mockJobs(): JobDTO[] {
  return [
    {
      id: 'mock-job-unknown',
      batchId: 'mock-batch-1',
      presetFullName: 'To Mp3',
      presetShortName: 'To Mp3',
      outputType: 'Mp3',
      inputPath: 'C:\\Music\\ภาษาไทย\\song-unknown.wav',
      outputPaths: [],
      outputPath: '',
      state: 'Unknown',
      userState: 'Prepare conversion',
      progress: 0,
      startTime: isoNow(0),
      errorMessage: '',
      cancelable: false,
      etaSeconds: -1,
      etaText: '',
      inputCategory: 'Audio',
      category: 'Audio',
      backend: 'ffmpeg',
    },
    {
      id: 'mock-job-ready',
      batchId: 'mock-batch-1',
      presetFullName: 'Images/To Webp',
      presetShortName: 'To Webp',
      outputType: 'Webp',
      inputPath: '\\\\server\\share\\photo (1).png',
      outputPaths: [],
      outputPath: '',
      state: 'Ready',
      userState: 'In queue',
      progress: 0,
      startTime: isoNow(0),
      errorMessage: '',
      cancelable: false,
      etaSeconds: -1,
      etaText: '',
      inputCategory: 'Image',
      category: 'Image',
      backend: 'image',
    },
    {
      id: 'mock-job-running',
      batchId: 'mock-batch-1',
      presetFullName: 'To Mp4',
      presetShortName: 'To Mp4',
      outputType: 'Mp4',
      inputPath: 'C:\\Videos\\clip.avi',
      outputPaths: ['C:\\Videos\\clip.mp4'],
      outputPath: 'C:\\Videos\\clip.mp4',
      state: 'InProgress',
      userState: 'Conversion',
      progress: 0.42,
      startTime: isoNow(-60),
      errorMessage: '',
      cancelable: true,
      etaSeconds: 82,
      etaText: '~0:01:22',
      inputCategory: 'Video',
      category: 'Video',
      backend: 'ffmpeg',
    },
    {
      id: 'mock-job-done',
      batchId: 'mock-batch-1',
      presetFullName: 'To Mp3',
      presetShortName: 'To Mp3',
      outputType: 'Mp3',
      inputPath: 'C:\\Music\\track.wav',
      outputPaths: ['C:\\Music\\Artist\\Album\\track.mp3'],
      outputPath: 'C:\\Music\\Artist\\Album\\track.mp3',
      state: 'Done',
      userState: 'Done',
      progress: 1,
      startTime: isoNow(-240),
      errorMessage: '',
      cancelable: false,
      etaSeconds: -1,
      etaText: '',
      inputCategory: 'Audio',
      category: 'Audio',
      backend: 'ffmpeg',
    },
    {
      id: 'mock-job-failed',
      batchId: 'mock-batch-1',
      presetFullName: 'Office/To Pdf',
      presetShortName: 'To Pdf',
      outputType: 'Pdf',
      inputPath: 'C:\\Docs\\report.docx',
      outputPaths: [],
      outputPath: '',
      state: 'Failed',
      userState: 'Failed',
      progress: 0.3,
      startTime: isoNow(-120),
      errorMessage: 'Microsoft Word must be installed in order to convert Word documents.',
      cancelable: false,
      etaSeconds: -1,
      etaText: '',
      inputCategory: 'Document',
      category: 'Document',
      backend: 'office',
    },
  ];
}

/** A tiny settings document: one root preset, one folder with two presets, all defaults seeded. */
export function mockSettings(): SettingsDTO {
  return {
    serializationVersion: 4,
    applicationLanguageName: 'en',
    exitApplicationWhenConversionsFinished: false,
    durationBetweenEndOfConversionsAndApplicationExit: 3,
    maximumNumberOfSimultaneousConversions: 2,
    checkUpgradeAtStartup: false,
    copyFilesInClipboardAfterConversion: false,
    hardwareAccelerationMode: 'Off',
    groupOutputsIntoRunFolder: true,
    presets: [
      {
        fullName: 'To Mp3',
        outputType: 'Mp3',
        isDefaultSettings: true,
        inputTypes: ['flac', 'wav'],
        inputPostConversionAction: 'None',
        settings: defaultSettingsFor('Mp3'),
        outputFileNameTemplate: '(p)(f) (o)',
        parentFoldersNames: [],
        shortName: 'To Mp3',
      },
      {
        fullName: 'Images/To Webp',
        outputType: 'Webp',
        isDefaultSettings: true,
        inputTypes: ['png', 'jpg'],
        inputPostConversionAction: 'None',
        settings: defaultSettingsFor('Webp'),
        outputFileNameTemplate: '(p)(f)',
        parentFoldersNames: ['Images'],
        shortName: 'To Webp',
      },
      {
        fullName: 'Images/To Avif',
        outputType: 'Avif',
        isDefaultSettings: false,
        inputTypes: ['png'],
        inputPostConversionAction: 'None',
        settings: defaultSettingsFor('Avif'),
        outputFileNameTemplate: '(p)(f)',
        parentFoldersNames: ['Images'],
        shortName: 'To Avif',
      },
    ],
  };
}

export function mockUpgradeInfo(): UpgradeInfoDTO {
  return {
    latest: MOCK_VERSION,
    installed: MOCK_VERSION,
    available: false,
    url: 'https://github.com/Tichau/FileConverter/releases',
  };
}

/** Two canned diagnostics rows (one plain log, one coded error) for the mock DiagnosticsView. */
export function mockDiagnosticsSeed(): DiagnosticsEvent[] {
  return [
    { thread: 'Application', level: 'log', text: 'GConverter v2.2 (64 bits)' },
    { thread: 'ConversionQueueThread (1)', level: 'error', text: 'Fail to find ffmpeg executable. You should try to reinstall the application.', code: 0x0F },
  ];
}
