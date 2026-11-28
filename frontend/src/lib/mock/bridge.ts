// ===========================================================================
// TEST-ONLY MOCK BRIDGE — a standalone-dev stand-in for app.go (Worker C) used ONLY when
// mockMode is explicitly enabled (`?fcmock=1` or VITE_FC_MOCK=1). It serves the fixture data from
// ./fixtures.ts through the same ApiSurface/EventSurface shapes the real Wails shims expose, so
// `vite dev` can exercise every view without a Go process. Nothing here ships in a user-facing
// code path: src/lib/wails.ts never routes to this module unless the opt-in flag is set.
// ===========================================================================

import type { ApiSurface, EventSurface } from '../api';
import type {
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
} from '../../types/domain';
import {
  CompatibleInputExtensions,
  EventJobsBatchUpdated,
  EventJobsCompleted,
  EventAutoExitCountdown,
  EventAppNavigate,
  EventDiagnosticsEntry,
  EventQueueSummary,
  EventSettingsChanged,
  DefaultOutputFileNameTemplate,
} from '../../types/domain';
import { categoryOf, isCategoryCompatibleWithOutputType, officeApplicationForExtension } from '../domainMath';
import { mockAppInfo, mockDiagnosticsSeed, mockJobs, mockSettings, mockUpgradeInfo } from './fixtures';

type Listener = (payload: unknown) => void;

const listeners = new Map<string, Set<Listener>>();

function emit(event: string, payload: unknown): void {
  const set = listeners.get(event);
  if (set) {
    for (const cb of set) {
      cb(payload);
    }
  }
}

function subscribe(event: string, cb: Listener): () => void {
  let set = listeners.get(event);
  if (!set) {
    set = new Set();
    listeners.set(event, set);
  }
  set.add(cb);
  return () => {
    set?.delete(cb);
  };
}

// ---------------------------------------------------------------------------
// Mutable in-memory state
// ---------------------------------------------------------------------------

let jobs: JobDTO[] = mockJobs();
let settings: SettingsDTO = structuredClone(mockSettings());

function summarize(): QueueSummaryDTO {
  let queued = 0;
  let running = 0;
  let done = 0;
  let failed = 0;
  let progressSum = 0;
  for (const j of jobs) {
    if (j.state === 'Ready' || j.state === 'Unknown') {
      queued += 1;
    } else if (j.state === 'InProgress') {
      running += 1;
    } else if (j.state === 'Done') {
      done += 1;
    } else {
      failed += 1;
    }
    progressSum += j.progress;
  }
  const taskbar: QueueSummaryDTO['taskbarState'] = jobs.some((j) => j.state === 'Failed')
    ? 'error'
    : jobs.some((j) => j.state === 'InProgress')
      ? 'normal'
      : 'none';
  return {
    total: jobs.length,
    queued,
    running,
    done,
    failed,
    meanProgress: jobs.length === 0 ? 0 : progressSum / jobs.length,
    taskbarState: taskbar,
    allSucceed: failed === 0,
  };
}

let simulatorTimer: ReturnType<typeof setInterval> | null = null;

function ensureSimulator(): void {
  if (simulatorTimer !== null) {
    return;
  }
  simulatorTimer = setInterval(() => {
    const changed: JobDTO[] = [];
    for (const j of jobs) {
      if (j.state === 'InProgress' && j.cancelable) {
        j.progress = Math.min(1, j.progress + 0.03 + Math.random() * 0.05);
        if (j.progress >= 1) {
          j.state = 'Done';
          j.userState = 'Done';
        }
        j.etaSeconds = j.state === 'Done' ? -1 : Math.max(0, Math.floor((1 - j.progress) * 90));
        j.etaText = j.state === 'Done' ? '' : `~0:0${Math.max(0, Math.floor(j.etaSeconds / 60))}:${String(Math.max(0, j.etaSeconds % 60)).padStart(2, '0')}`;
        changed.push(structuredClone(j));
      }
    }
    // Promote one queued job into the pool whenever a slot is free.
    const running = jobs.filter((j) => j.state === 'InProgress').length;
    if (running < Math.max(1, settings.maximumNumberOfSimultaneousConversions)) {
      const next = jobs.find((j) => j.state === 'Ready');
      if (next) {
        next.state = 'InProgress';
        next.userState = 'Conversion';
        next.progress = 0.01;
        next.cancelable = next.backend !== 'office';
        next.startTime = new Date().toISOString();
        changed.push(structuredClone(next));
      }
    }
    if (changed.length > 0) {
      const totals = summarize();
      const batch: BatchProgressDTO = {
        batchId: changed[0].batchId,
        generatedAt: new Date().toISOString(),
        jobs: changed,
        totals,
      };
      emit(EventJobsBatchUpdated, batch);
      emit(EventQueueSummary, totals);
      if (totals.queued === 0 && totals.running === 0) {
        const complete: ConversionJobsTerminated = { allSucceed: totals.failed === 0 };
        emit(EventJobsCompleted, complete);
        if (simulatorTimer !== null) {
          clearInterval(simulatorTimer);
          simulatorTimer = null;
        }
      }
    }
  }, 800);
}

/** Test helper: reset fixture state (call from dev console only). */
export function resetMockState(): void {
  jobs = mockJobs();
  settings = structuredClone(mockSettings());
  for (const seed of mockDiagnosticsSeed()) {
    emit(EventDiagnosticsEntry, seed);
  }
  ensureSimulator();
}

function presetByFullName(fullName: string): PresetDTO | undefined {
  return settings.presets.find((p) => p.fullName === fullName);
}

// ---------------------------------------------------------------------------
// ApiSurface implementation
// ---------------------------------------------------------------------------

export const mockApi: ApiSurface = {
  getAppInfo: async () => mockAppInfo(),
  getSettings: async () => structuredClone(settings),
  saveSettings: async (s: SettingsDTO) => {
    settings = structuredClone(s);
    emit(EventSettingsChanged, structuredClone(settings));
  },
  revertSettings: async () => {
    settings = structuredClone(mockSettings());
    emit(EventSettingsChanged, structuredClone(settings));
    return structuredClone(settings);
  },
  getPresets: async () => structuredClone(settings.presets),
  savePreset: async (p: PresetDTO) => {
    const idx = settings.presets.findIndex((x) => x.fullName === p.fullName);
    const next = structuredClone(p);
    next.parentFoldersNames = next.fullName.split('/').slice(0, -1);
    next.shortName = next.fullName.split('/').slice(-1)[0] ?? next.fullName;
    if (idx >= 0) {
      settings.presets[idx] = next;
    } else {
      settings.presets.push(next);
    }
    emit(EventSettingsChanged, structuredClone(settings));
  },
  deletePreset: async (fullName: string) => {
    settings.presets = settings.presets.filter((p) => !p.fullName.startsWith(`${fullName}/`) && p.fullName !== fullName);
    emit(EventSettingsChanged, structuredClone(settings));
  },
  renamePreset: async (oldFullName: string, newFullName: string) => {
    const p = presetByFullName(oldFullName);
    if (p === undefined) {
      throw new Error(`Invalid conversion preset '${oldFullName}'.`);
    }
    if (settings.presets.some((x) => x.fullName === newFullName && x !== p)) {
      throw new Error('The preset name is already used.');
    }
    p.fullName = newFullName;
    p.parentFoldersNames = newFullName.split('/').slice(0, -1);
    p.shortName = newFullName.split('/').slice(-1)[0] ?? newFullName;
    emit(EventSettingsChanged, structuredClone(settings));
  },
  createPresetFolder: async (name: string, parent: string) => {
    let candidate = name;
    let n = 2;
    const prefix = parent === '' ? '' : `${parent}/`;
    while (settings.presets.some((p) => p.parentFoldersNames.join('/') === `${prefix}${candidate}` || p.fullName.startsWith(`${prefix}${candidate}/`))) {
      candidate = `${name} (${n})`;
      n += 1;
    }
    return `${prefix}${candidate}`;
  },
  importPresets: async () => 0,
  exportPresets: async (_path: string, fullNames: string[]) => fullNames.length,
  previewOutputPath: async (inputPath: string, template: string, outputType: OutputType) => {
    return renderTemplate(inputPath, template === '' ? DefaultOutputFileNameTemplate : template, outputType);
  },
  validateTemplate: async (template: string) => {
    if (template === '') {
      return 'The output filename template must produce a non empty result.';
    }
    if (!template.includes('(f)')) {
      return 'The output file name must not be empty (use (f) to use the name of the input file).';
    }
    return '';
  },
  getJobs: async () => jobs.map((j) => structuredClone(j)),
  enqueueFiles: async (presetName: string, paths: string[]) => {
    const preset = presetByFullName(presetName);
    const batchId = `mock-batch-${Date.now()}`;
    const created: JobDTO[] = paths.map((inputPath, i) => ({
      id: `${batchId}-${i}`,
      batchId,
      presetFullName: preset?.fullName ?? presetName,
      presetShortName: preset?.shortName ?? presetName,
      outputType: preset?.outputType ?? 'Mkv',
      inputPath,
      outputPaths: [],
      outputPath: '',
      state: 'Ready',
      userState: 'In queue',
      progress: 0,
      startTime: new Date().toISOString(),
      errorMessage: '',
      cancelable: false,
      etaSeconds: -1,
      etaText: '',
      inputCategory: categoryOf(inputPath.slice(inputPath.lastIndexOf('.') + 1).toLowerCase()),
      backend: 'ffmpeg',
    }));
    jobs = [...jobs, ...created];
    emit(EventQueueSummary, summarize());
    ensureSimulator();
    return created.map((j) => j.id);
  },
  cancelJob: async (id: string) => {
    const j = jobs.find((x) => x.id === id);
    if (j === undefined || !j.cancelable || j.state !== 'InProgress') {
      return false;
    }
    j.state = 'Failed';
    j.userState = 'Failed';
    j.errorMessage = 'Canceled.';
    j.cancelable = false;
    emit(EventQueueSummary, summarize());
    return true;
  },
  cancelAllJobs: async () => {
    let count = 0;
    for (const j of jobs) {
      if ((j.state === 'Ready' || j.state === 'InProgress') && j.backend !== 'office') {
        j.state = 'Failed';
        j.userState = 'Failed';
        j.errorMessage = 'Canceled.';
        j.cancelable = false;
        count += 1;
      }
    }
    emit(EventQueueSummary, summarize());
    return count;
  },
  cancelAutoExit: async () => {
    const ev: CountdownEvent = { remainingSeconds: Number.NaN, cancelled: true, text: '' };
    emit(EventAutoExitCountdown, ev);
  },
  showWindow: async (name: string) => {
    const ev: NavigateEvent = { window: name };
    emit(EventAppNavigate, ev);
  },
  closeWindow: async () => undefined,
  getDiagnosticsLogs: async (): Promise<DiagnosticsTabDTO[]> => [
    { name: 'Application', content: mockDiagnosticsSeed().map((e) => e.text).join('\n'), path: '%LOCALAPPDATA%\\FileConverter\\Diagnostics-mock\\Diagnostics1.log' },
  ],
  registerContextMenu: async () => {
    emit(EventDiagnosticsEntry, { thread: 'Application', level: 'log', text: 'Shell context menu registered (mock).' } satisfies DiagnosticsEvent);
  },
  unregisterContextMenu: async () => {
    emit(EventDiagnosticsEntry, { thread: 'Application', level: 'log', text: 'Shell context menu unregistered (mock).' } satisfies DiagnosticsEvent);
  },
  checkForUpgrade: async () => mockUpgradeInfo(),
  getLocales: async () => mockAppInfo().locales,
  setLocale: async (code: string) => {
    settings.applicationLanguageName = code;
    emit(EventSettingsChanged, structuredClone(settings));
  },
  getExtensionMatrix: async (outputType: OutputType) => {
    const cats = new Map<string, ExtensionCategoryDTO>();
    for (const ext of CompatibleInputExtensions) {
      const cat = categoryOf(ext);
      if (!isCategoryCompatibleWithOutputType(outputType, cat)) {
        continue;
      }
      let entry = cats.get(cat);
      if (entry === undefined) {
        entry = { name: cat, extensions: [], checked: false };
        cats.set(cat, entry);
      }
      entry.extensions.push({ name: ext, checked: false, officeApp: officeApplicationForExtension(ext), error: '' });
    }
    return [...cats.values()];
  },
};

// ---------------------------------------------------------------------------
// EventSurface implementation (backed by the in-module emitter)
// ---------------------------------------------------------------------------

export const mockEvents: EventSurface = {
  onJobsBatchUpdated: (cb) => subscribe(EventJobsBatchUpdated, (p) => cb(p as BatchProgressDTO)),
  onQueueSummary: (cb) => subscribe(EventQueueSummary, (p) => cb(p as QueueSummaryDTO)),
  onJobsCompleted: (cb) => subscribe(EventJobsCompleted, (p) => cb(p as ConversionJobsTerminated)),
  onAutoExitCountdown: (cb) => subscribe(EventAutoExitCountdown, (p) => cb(p as CountdownEvent)),
  onAppNavigate: (cb) => subscribe(EventAppNavigate, (p) => cb(p as NavigateEvent)),
  onDiagnosticsEntry: (cb) => subscribe(EventDiagnosticsEntry, (p) => cb(p as DiagnosticsEvent)),
  onSettingsChanged: (cb) => subscribe(EventSettingsChanged, (p) => cb(p as SettingsDTO)),
};

/** Very small template renderer for the mock path only — the shipped renderer is Worker A's pathutil. */
function renderTemplate(inputPath: string, template: string, outputType: OutputType): string {
  const slash = Math.max(inputPath.lastIndexOf('\\'), inputPath.lastIndexOf('/'));
  const dir = slash <= 0 ? '' : inputPath.slice(0, slash + 1);
  const file = slash <= 0 ? inputPath : inputPath.slice(slash + 1);
  const dot = file.lastIndexOf('.');
  const stem = dot <= 0 ? file : file.slice(0, dot);
  const inputExt = dot <= 0 ? '' : file.slice(dot + 1).toLowerCase();
  const out = outputType.toLowerCase();
  const folders = dir.replace(/[\\/]$/, '').split(/[\\/]/).filter((s) => s.length > 0);
  const folderAt = (idx: number): string =>
    idx < 0 || folders.length + idx < 0 ? '' : folders[folders.length + idx] ?? '';
  return template
    .split('(p)').join(dir)
    .split('(f)').join(stem)
    .split('(o)').join(out)
    .split('(i)').join(inputExt)
    .split('(d0)').join(folderAt(-1))
    .split('(d1)').join(folderAt(-2))
    .split('(n:i)').join('1')
    .split('(n:c)').join('3')
    .split('(p:d)').join('C:\\Users\\akega\\Documents\\')
    .split('(p:m)').join('C:\\Music\\')
    .split('(p:v)').join('C:\\Videos\\')
    .split('(p:p)').join('C:\\Pictures\\');
}
