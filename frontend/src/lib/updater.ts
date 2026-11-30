// updater.ts — the narrow typed gateway for the self-update surface (docs/UPDATE_FLOW.md):
// the FIVE new bound methods beyond the frozen 27 of docs/00 § 5.2 (DownloadUpdate,
// GetUpdateStatus, ApplyUpdate, CancelUpdate, CleanupAfterUpdate) plus the "update:progress"
// event. Like src/lib/middleware.ts this is a deliberate, documented second gateway scoped ONLY
// to the updater, so the frozen gateway file (wails.ts) never needs edits; it is the only kind
// of src/ file allowed to touch ../../wailsjs, and it never leaks `any`.

import * as appBindings from '../../wailsjs/go/main/App';
import type { UpdaterStatus } from '../../wailsjs/go/main/App';
import { EventsOn } from '../../wailsjs/runtime/runtime';
import { mockMode, NO_BRIDGE_MESSAGE } from './wails';

export type { UpdaterStatus };

/** States of the updater state machine (internal/updater status.go, frozen wire strings). */
export type UpdaterState = 'idle' | 'downloading' | 'verifying' | 'staged' | 'swapping' | 'error';

/** Event name emitted by app_upgrade.go on every transition / throttled (≤10 Hz) progress tick. */
export const EVENT_UPDATE_PROGRESS = 'update:progress';

/** Mock-harness notice: the test bridge (src/lib/mock) models the frozen surface only. */
export const MOCK_UPDATER_MESSAGE =
  'GConverter mock harness: self-update status/download/apply require the desktop binary (no fake updates).';

interface UpdaterBridgeWindow extends Window {
  go?: { main?: { App?: Record<string, (...args: never[]) => unknown> } };
  runtime?: { EventsOn?: unknown };
}

const upWindow = window as UpdaterBridgeWindow;

function bridgeAvailable(): boolean {
  return (
    typeof upWindow.go?.main?.App?.GetUpdateStatus === 'function' &&
    typeof upWindow.runtime?.EventsOn === 'function'
  );
}

function requireBridge(): void {
  if (!bridgeAvailable()) {
    throw new Error(NO_BRIDGE_MESSAGE);
  }
}

// ---------------------------------------------------------------------------
// Bound calls (app_upgrade.go: DownloadUpdate / GetUpdateStatus / ApplyUpdate /
// CancelUpdate / CleanupAfterUpdate)
// ---------------------------------------------------------------------------

/**
 * Starts the confirmed archive download into the staging folder (async — progress arrives via
 * onUpdateProgress). `confirm` must be the user's explicit acknowledgement of size + checksum
 * state (the Go side rejects false, same gate semantics as InstallMiddleware).
 */
export async function downloadUpdate(confirm: boolean): Promise<void> {
  if (mockMode) {
    throw new Error(MOCK_UPDATER_MESSAGE);
  }
  requireBridge();
  return appBindings.DownloadUpdate(confirm);
}

/** Snapshots the state machine; see UpdaterStatus for the payload shape. */
export async function getUpdateStatus(): Promise<UpdaterStatus> {
  if (mockMode) {
    throw new Error(MOCK_UPDATER_MESSAGE);
  }
  requireBridge();
  return appBindings.GetUpdateStatus();
}

/**
 * Performs the swap NOW: the running exe is renamed aside, the verified payload lands in the
 * application folder, the new binary is launched and this process exits — callers must warn the
 * user that GConverter will restart. Rejects while conversions run or when the app folder is
 * locked (that case DEFERS the update to the next startup instead of losing it).
 */
export async function applyUpdate(): Promise<void> {
  if (mockMode) {
    throw new Error(MOCK_UPDATER_MESSAGE);
  }
  requireBridge();
  return appBindings.ApplyUpdate();
}

/** Aborts an in-flight download (partial artifacts deleted); false when nothing was running. */
export async function cancelUpdate(): Promise<boolean> {
  if (mockMode) {
    throw new Error(MOCK_UPDATER_MESSAGE);
  }
  requireBridge();
  return appBindings.CancelUpdate();
}

/** Sweeps renamed-old-exe remnants + stale staging; returns the number of removed entries. */
export async function cleanupAfterUpdate(): Promise<number> {
  if (mockMode) {
    throw new Error(MOCK_UPDATER_MESSAGE);
  }
  requireBridge();
  return appBindings.CleanupAfterUpdate();
}

// ---------------------------------------------------------------------------
// Event surface (update:progress)
// ---------------------------------------------------------------------------

function asStatus(payload: unknown): UpdaterStatus {
  if (typeof payload === 'object' && payload !== null) {
    const raw = payload as Record<string, unknown>;
    if (typeof raw.state === 'string') {
      const status: UpdaterStatus = { state: raw.state, bytesDone: 0, bytesTotal: 0, hasChecksum: false };
      const num = (key: keyof UpdaterStatus): void => {
        const v = raw[key];
        if (typeof v === 'number' && Number.isFinite(v)) {
          (status as unknown as Record<string, unknown>)[key] = v;
        }
      };
      num('percent');
      num('bytesDone');
      num('bytesTotal');
      num('assetSize');
      const str = (key: keyof UpdaterStatus): void => {
        const v = raw[key];
        if (typeof v === 'string') {
          (status as unknown as Record<string, unknown>)[key] = v;
        }
      };
      str('stagedPath');
      str('newVersion');
      str('assetName');
      str('checksumSource');
      str('checkError');
      str('lastCheck');
      str('error');
      if (typeof raw.hasChecksum === 'boolean') {
        status.hasChecksum = raw.hasChecksum;
      }
      if (typeof raw.deferred === 'boolean') {
        status.deferred = raw.deferred;
      }
      if (typeof raw.noRelease === 'boolean') {
        status.noRelease = raw.noRelease;
      }
      return status;
    }
  }
  // A malformed payload must never crash the UI: surface it as an error row instead.
  return {
    state: 'error',
    bytesDone: 0,
    bytesTotal: 0,
    hasChecksum: false,
    error: 'update:progress payload did not match the contract',
  };
}

/** Subscribes to update:progress; returns the unsubscribe closure (mirrors wails.ts events). */
export function onUpdateProgress(cb: (status: UpdaterStatus) => void): () => void {
  if (mockMode) {
    return () => undefined;
  }
  if (!bridgeAvailable()) {
    return () => undefined;
  }
  return EventsOn(EVENT_UPDATE_PROGRESS, (payload: unknown) => cb(asStatus(payload)));
}
