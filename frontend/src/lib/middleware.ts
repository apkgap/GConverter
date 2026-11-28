// middleware.ts — the narrow typed gateway for the middleware release-plan surface
// (docs/MIDDLEWARE_PLAN.md): the three NEW bound methods beyond the frozen 27 of docs/00 § 5.2
// plus the "middleware:status" event. src/lib/wails.ts remains the gateway for the frozen
// surface; this file is the deliberate, documented second gateway scoped ONLY to middleware so
// the frozen gateway file never needs edits (parallel-session ownership rule). Like wails.ts it
// is the only kind of src/ file allowed to touch ../../wailsjs, and it never leaks `any`.

import * as appBindings from '../../wailsjs/go/main/App';
import type { MiddlewareStatus } from '../../wailsjs/go/main/App';
import { EventsOn } from '../../wailsjs/runtime/runtime';
import { mockMode, NO_BRIDGE_MESSAGE } from './wails';

export type { MiddlewareStatus };

export type MiddlewareComponent = 'ffmpeg' | 'ghostscript';
export type MiddlewareState = 'found' | 'missing' | 'installing' | 'error';

/** Event name emitted by app_middleware.go on every status transition / progress tick. */
export const EVENT_MIDDLEWARE_STATUS = 'middleware:status';

/** Mock-harness notice: the test bridge (src/lib/mock) models the frozen surface only. */
export const MOCK_MIDDLEWARE_MESSAGE =
  'GConverter mock harness: middleware install/status require the desktop binary (no fake downloads).';

interface MiddlewareBridgeWindow extends Window {
  go?: { main?: { App?: Record<string, (...args: never[]) => unknown> } };
  runtime?: { EventsOn?: unknown };
}

const mwWindow = window as MiddlewareBridgeWindow;

function bridgeAvailable(): boolean {
  return (
    typeof mwWindow.go?.main?.App?.GetMiddlewareStatus === 'function' &&
    typeof mwWindow.runtime?.EventsOn === 'function'
  );
}

function requireBridge(): void {
  if (!bridgeAvailable()) {
    throw new Error(NO_BRIDGE_MESSAGE);
  }
}

// ---------------------------------------------------------------------------
// Bound calls (app_middleware.go: GetMiddlewareStatus / InstallMiddleware / CancelMiddlewareInstall)
// ---------------------------------------------------------------------------

/** Snapshots {ffmpeg, ghostscript}; see MiddlewareStatus for the payload shape. */
export async function getMiddlewareStatus(): Promise<MiddlewareStatus[]> {
  if (mockMode) {
    throw new Error(MOCK_MIDDLEWARE_MESSAGE);
  }
  requireBridge();
  return appBindings.GetMiddlewareStatus();
}

/**
 * Starts the confirmed on-demand install of one component. `confirm` must be the user's explicit
 * acknowledgement (the Go side rejects false); progress arrives via onMiddlewareStatus.
 */
export async function installMiddleware(name: MiddlewareComponent, confirm: boolean): Promise<void> {
  if (mockMode) {
    throw new Error(MOCK_MIDDLEWARE_MESSAGE);
  }
  requireBridge();
  return appBindings.InstallMiddleware(name, confirm);
}

/** Aborts an in-flight install; resolves false when nothing was running. */
export async function cancelMiddlewareInstall(name: MiddlewareComponent): Promise<boolean> {
  if (mockMode) {
    throw new Error(MOCK_MIDDLEWARE_MESSAGE);
  }
  requireBridge();
  return appBindings.CancelMiddlewareInstall(name);
}

// ---------------------------------------------------------------------------
// Event surface (middleware:status)
// ---------------------------------------------------------------------------

function asStatus(payload: unknown): MiddlewareStatus {
  if (typeof payload === 'object' && payload !== null) {
    const raw = payload as Record<string, unknown>;
    if (typeof raw.name === 'string' && typeof raw.state === 'string') {
      const status: MiddlewareStatus = { name: raw.name, state: raw.state };
      if (typeof raw.path === 'string') {
        status.path = raw.path;
      }
      if (typeof raw.source === 'string') {
        status.source = raw.source;
      }
      if (typeof raw.version === 'string') {
        status.version = raw.version;
      }
      if (typeof raw.error === 'string') {
        status.error = raw.error;
      }
      if (typeof raw.percent === 'number') {
        status.percent = raw.percent;
      }
      return status;
    }
  }
  // A malformed payload must never crash the UI: surface it as an error row instead.
  return { name: 'unknown', state: 'error', error: 'middleware:status payload did not match the contract' };
}

/** Subscribes to middleware:status; returns the unsubscribe closure (mirrors wails.ts events). */
export function onMiddlewareStatus(cb: (status: MiddlewareStatus) => void): () => void {
  if (mockMode) {
    return () => undefined;
  }
  if (!bridgeAvailable()) {
    return () => undefined;
  }
  return EventsOn(EVENT_MIDDLEWARE_STATUS, (payload: unknown) => cb(asStatus(payload)));
}
