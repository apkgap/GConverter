// Diagnostics store — live rows from the throttled `diagnostics:entry` events (docs/00 § 5.3:
// 20 Hz, batched arrays > 50/s are already collapsed Go-side) plus the per-thread file tabs from
// GetDiagnosticsLogs. Legacy was an unbounded per-thread list (docs/03 § 4.5); the in-memory live
// view caps at a generous window so 500-job runs cannot OOM the webview (files stay unthrottled
// and unbounded on disk — Worker A's sink).

import { create } from 'zustand';
import type { DiagnosticsEvent, DiagnosticsTabDTO } from '../types/domain';

export type LevelFilter = 'all' | 'log' | 'error';

export interface DiagnosticRow {
  /** client receive time (ms) — legacy lines carry no per-line timestamp (§ 4.5). */
  receivedAt: number;
  thread: string;
  level: 'log' | 'error';
  text: string;
  code?: number;
}

const MAX_ROWS = 10000;

interface DiagnosticsState {
  rows: DiagnosticRow[];
  tabs: DiagnosticsTabDTO[];
  levelFilter: LevelFilter;
  threadFilter: string;
  autoScroll: boolean;
  addEntry: (event: DiagnosticsEvent) => void;
  setTabs: (tabs: DiagnosticsTabDTO[]) => void;
  setLevelFilter: (filter: LevelFilter) => void;
  setThreadFilter: (thread: string) => void;
  setAutoScroll: (enabled: boolean) => void;
  clear: () => void;
}

export const useDiagnosticsStore = create<DiagnosticsState>((set, get) => ({
  rows: [],
  tabs: [],
  levelFilter: 'all',
  threadFilter: 'all',
  autoScroll: true,
  addEntry: (event) => {
    const row: DiagnosticRow = {
      receivedAt: Date.now(),
      thread: event.thread,
      level: event.level,
      text: event.text,
      code: event.code,
    };
    const rows = get().rows;
    rows.push(row);
    if (rows.length > MAX_ROWS) {
      rows.splice(0, rows.length - MAX_ROWS);
    }
    set({ rows: [...rows] });
  },
  setTabs: (tabs) => set({ tabs }),
  setLevelFilter: (levelFilter) => set({ levelFilter }),
  setThreadFilter: (threadFilter) => set({ threadFilter }),
  setAutoScroll: (autoScroll) => set({ autoScroll }),
  clear: () => set({ rows: [], levelFilter: 'all', threadFilter: 'all', autoScroll: true }),
}));

export function visibleRows(
  rows: readonly DiagnosticRow[],
  levelFilter: LevelFilter,
  threadFilter: string,
): DiagnosticRow[] {
  return rows.filter(
    (r) =>
      (levelFilter === 'all' || r.level === levelFilter) &&
      (threadFilter === 'all' || r.thread === threadFilter),
  );
}

export function rowsToText(rows: readonly DiagnosticRow[]): string {
  return rows
    .map((r) => {
      const stamp = new Date(r.receivedAt).toLocaleString();
      const code = r.code !== undefined && r.code !== 0 ? ` (code 0x${r.code.toString(16).toUpperCase()})` : '';
      return `${stamp} [${r.level.toUpperCase()}] ${r.thread}: ${r.text}${code}`;
    })
    .join('\n');
}
