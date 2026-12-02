// THE SINGLE GATEWAY (docs/00 § 5.4): the only file in src/ allowed to import ../wailsjs/**.
// It narrows the generated `any` surface once, normalizes the wire quirks recorded in PROGRESS.md
// ("Open issues (Stage 0)" 1 and 2), and — only when explicitly opted-in (`?fcmock=1` query param
// or VITE_FC_MOCK=1 build env) — routes everything to the isolated test-only mock bridge instead.
// Production builds never default to mockMode and never fake conversion results: with no bridge
// and no opt-in, calls reject with a clear operator message and events stay silent.

import * as appBindings from '../../wailsjs/go/main/App';
import * as runtimeBindings from '../../wailsjs/runtime/runtime';
import type { ApiSurface, EventSurface, RuntimeSurface } from './api';
import { mockApi, mockEvents, resetMockState } from './mock/bridge';
import type { BatchProgressDTO, ConversionJobsTerminated, JobDTO, SettingsDTO, WindowName } from '../types/domain';
import {
  EventAppNavigate,
  EventAutoExitCountdown,
  EventDiagnosticsEntry,
  EventJobsBatchUpdated,
  EventJobsCompleted,
  EventQueueSummary,
  EventSettingsChanged,
} from '../types/domain';

// ---------------------------------------------------------------------------
// Mode detection
// ---------------------------------------------------------------------------

interface WailsWindow extends Window {
  go?: { main?: { App?: Record<string, (...args: unknown[]) => Promise<unknown>> } };
  runtime?: { EventsOn?: unknown; EventsOff?: unknown; OnFileDrop?: unknown };
}

const fcWindow = window as WailsWindow;

/** Opt-in standalone-dev harness — never the default. */
export const mockMode: boolean = ((): boolean => {
  const query = new URLSearchParams(fcWindow.location.search);
  const flag = query.get('fcmock');
  if (flag !== null) {
    return flag !== '0';
  }
  return import.meta.env.VITE_FC_MOCK === '1';
})();

function bridgeAvailable(): boolean {
  return (
    typeof fcWindow.go?.main?.App?.GetJobs === 'function' &&
    typeof fcWindow.runtime?.EventsOn === 'function'
  );
}

export const NO_BRIDGE_MESSAGE =
  'GConverter: the Wails bridge (window.go / window.runtime) is not present. ' +
  'Run the desktop binary, or start `vite dev` with ?fcmock=1 for the test-only mock harness.';

function requireBridge(): void {
  if (!mockMode && !bridgeAvailable()) {
    throw new Error(NO_BRIDGE_MESSAGE);
  }
}

// ---------------------------------------------------------------------------
// Wire normalization (PROGRESS.md open issues 1 + 2)
// ---------------------------------------------------------------------------

/** Jobs as they may arrive on the wire before Worker C aligns the JSON tags. */
interface JobWire extends Omit<JobDTO, 'inputCategory' | 'outputPaths'> {
  inputCategory?: string;
  category?: string;
  outputPaths?: string[] | null;
}

function normalizeJob(raw: JobWire): JobDTO {
  const category = raw.inputCategory ?? raw.category ?? '';
  // Go encodes an unassigned output slice as null before an output path is available.
  return { ...raw, inputCategory: category, category, outputPaths: raw.outputPaths ?? [] };
}

function normalizeBatch(payload: BatchProgressDTO): BatchProgressDTO {
  return { ...payload, jobs: payload.jobs.map((j) => normalizeJob(j as JobWire)) };
}

function normalizeSettings(payload: SettingsDTO): SettingsDTO {
  return {
    ...payload,
    presets: payload.presets.map((p) => ({
      ...p,
      settings: p.settings ?? {},
      inputTypes: p.inputTypes ?? [],
      parentFoldersNames: p.parentFoldersNames ?? [],
    })),
  };
}

/** Both casings accepted until Worker C adds the json tag (docs/00 § 5.3 vs § 4). */
interface JobsCompletedWire {
  allSucceed?: boolean;
  AllConversionsSucceed?: boolean;
}

function normalizeJobsCompleted(raw: JobsCompletedWire): ConversionJobsTerminated {
  if (typeof raw?.allSucceed === 'boolean') {
    return { allSucceed: raw.allSucceed };
  }
  return { allSucceed: raw?.AllConversionsSucceed === true };
}

// ---------------------------------------------------------------------------
// API surface
// ---------------------------------------------------------------------------

export async function getActivePage(): Promise<WindowName | null> {
  if (mockMode || !bridgeAvailable()) return null;
  return appBindings.GetActivePage();
}

export async function pickConversionFiles(title: string, pdfOnly = false): Promise<string[]> {
  requireBridge();
  return appBindings.PickConversionFiles(title, pdfOnly);
}

export const api: ApiSurface = mockMode
  ? mockApi
  : {
      getAppInfo: async () => {
        requireBridge();
        return appBindings.GetAppInfo();
      },
      getSettings: async () => {
        requireBridge();
        return normalizeSettings(await appBindings.GetSettings());
      },
      saveSettings: async (s) => {
        requireBridge();
        return appBindings.SaveSettings(s);
      },
      revertSettings: async () => {
        requireBridge();
        return normalizeSettings(await appBindings.RevertSettings());
      },
      getPresets: async () => {
        requireBridge();
        return appBindings.GetPresets();
      },
      savePreset: async (p) => {
        requireBridge();
        return appBindings.SavePreset(p);
      },
      deletePreset: async (fullName) => {
        requireBridge();
        return appBindings.DeletePreset(fullName);
      },
      renamePreset: async (oldFullName, newFullName) => {
        requireBridge();
        return appBindings.RenamePreset(oldFullName, newFullName);
      },
      createPresetFolder: async (name, parent) => {
        requireBridge();
        return appBindings.CreatePresetFolder(name, parent);
      },
      importPresets: async (path) => {
        requireBridge();
        return appBindings.ImportPresets(path);
      },
      exportPresets: async (path, fullNames) => {
        requireBridge();
        return appBindings.ExportPresets(path, fullNames);
      },
      previewOutputPath: async (inputPath, template, outputType) => {
        requireBridge();
        return appBindings.PreviewOutputPath(inputPath, template, outputType);
      },
      validateTemplate: async (template, outputType) => {
        requireBridge();
        return appBindings.ValidateTemplate(template, outputType);
      },
      getJobs: async () => {
        requireBridge();
        return (await appBindings.GetJobs()).map((j) => normalizeJob(j as JobWire));
      },
      enqueueFiles: async (presetName, paths) => {
        requireBridge();
        return appBindings.EnqueueFiles(presetName, paths);
      },
      cancelJob: async (id) => {
        requireBridge();
        return appBindings.CancelJob(id);
      },
      cancelAllJobs: async () => {
        requireBridge();
        return appBindings.CancelAllJobs();
      },
      cancelAutoExit: async () => {
        requireBridge();
        return appBindings.CancelAutoExit();
      },
      showWindow: async (name) => {
        requireBridge();
        return appBindings.ShowWindow(name);
      },
      closeWindow: async (name) => {
        requireBridge();
        return appBindings.CloseWindow(name);
      },
      getDiagnosticsLogs: async () => {
        requireBridge();
        return appBindings.GetDiagnosticsLogs();
      },
      registerContextMenu: async () => {
        requireBridge();
        return appBindings.RegisterContextMenu();
      },
      unregisterContextMenu: async () => {
        requireBridge();
        return appBindings.UnregisterContextMenu();
      },
      checkForUpgrade: async () => {
        requireBridge();
        return appBindings.CheckForUpgrade();
      },
      getLocales: async () => {
        requireBridge();
        return appBindings.GetLocales();
      },
      setLocale: async (code) => {
        requireBridge();
        return appBindings.SetLocale(code);
      },
      getExtensionMatrix: async (outputType) => {
        requireBridge();
        return appBindings.GetExtensionMatrix(outputType);
      },
    };

// ---------------------------------------------------------------------------
// Event surface — all 7 frozen events of docs/00 § 5.3
// ---------------------------------------------------------------------------

function onRaw(event: string, cb: (payload: unknown) => void): () => void {
  if (mockMode) {
    return event === EventJobsBatchUpdated
      ? mockEvents.onJobsBatchUpdated((p) => cb(p))
      : event === EventQueueSummary
        ? mockEvents.onQueueSummary((p) => cb(p))
        : event === EventJobsCompleted
          ? mockEvents.onJobsCompleted((p) => cb(p))
          : event === EventAutoExitCountdown
            ? mockEvents.onAutoExitCountdown((p) => cb(p))
            : event === EventAppNavigate
              ? mockEvents.onAppNavigate((p) => cb(p))
              : event === EventDiagnosticsEntry
                ? mockEvents.onDiagnosticsEntry((p) => cb(p))
                : mockEvents.onSettingsChanged((p) => cb(p));
  }
  if (!bridgeAvailable()) {
    return () => undefined;
  }
  return runtimeBindings.EventsOn(event, (payload: unknown) => cb(payload));
}

export const events: EventSurface = {
  onJobsBatchUpdated: (cb) => onRaw(EventJobsBatchUpdated, (p) => cb(normalizeBatch(p as BatchProgressDTO))),
  onQueueSummary: (cb) => onRaw(EventQueueSummary, (p) => cb(p as import('../types/domain').QueueSummaryDTO)),
  onJobsCompleted: (cb) => onRaw(EventJobsCompleted, (p) => cb(normalizeJobsCompleted(p as JobsCompletedWire))),
  onAutoExitCountdown: (cb) => onRaw(EventAutoExitCountdown, (p) => cb(p as import('../types/domain').CountdownEvent)),
  onAppNavigate: (cb) => onRaw(EventAppNavigate, (p) => cb(p as import('../types/domain').NavigateEvent)),
  onDiagnosticsEntry: (cb) => onRaw(EventDiagnosticsEntry, (p) => cb(p as import('../types/domain').DiagnosticsEvent)),
  onSettingsChanged: (cb) => onRaw(EventSettingsChanged, (p) => cb(normalizeSettings(p as SettingsDTO))),
};

/** Unsubscribes every callback for an event name (gateway-internal cleanup helper). */
export function offEvent(event: string): void {
  if (mockMode) {
    return;
  }
  if (bridgeAvailable()) {
    runtimeBindings.EventsOff(event);
  }
}

// ---------------------------------------------------------------------------
// Runtime helpers
// ---------------------------------------------------------------------------

export const runtimeSurface: RuntimeSurface = {
  browserOpenURL: (url) => {
    if (mockMode || !bridgeAvailable()) {
      fcWindow.open(url, '_blank', 'noopener');
      return;
    }
    runtimeBindings.BrowserOpenURL(url);
  },
  windowShow: () => {
    if (mockMode || !bridgeAvailable()) {
      return;
    }
    runtimeBindings.WindowShow();
  },
  quit: () => {
    if (mockMode || !bridgeAvailable()) {
      return;
    }
    runtimeBindings.Quit();
  },
  canResolveFilePaths: () => {
    if (mockMode || !bridgeAvailable()) {
      return false;
    }
    return runtimeBindings.CanResolveFilePaths();
  },
  onFileDrop: (cb, useDropTarget) => {
    if (mockMode || !bridgeAvailable()) {
      return;
    }
    runtimeBindings.OnFileDrop(cb, useDropTarget);
  },
  onFileDropOff: () => {
    if (mockMode || !bridgeAvailable()) {
      return;
    }
    runtimeBindings.OnFileDropOff();
  },
};

/** Test helper — only reachable in mockMode; resets the fixture state to its seed values. */
export function resetMockBridge(): void {
  if (mockMode) {
    resetMockState();
  }
}

// When the harness is explicitly opted-in, seed the fixture state (and its progress simulator)
// as soon as the gateway module loads. Never runs in the shipped bridge path.
if (mockMode) {
  resetMockState();
}

/** Renders an unknown rejection into the legacy English string the Go side threw (§ 5.2 note). */
export function errorMessage(e: unknown): string {
  if (e instanceof Error) {
    return e.message;
  }
  if (typeof e === 'string') {
    return e;
  }
  return String(e);
}
