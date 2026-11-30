// DiagnosticsView — blueprint-upgraded log viewer (docs/03 § 4.5). Live rows stream from the
// throttled `diagnostics:entry` events (20 Hz, batched Go-side); rows carry level color, client
// receive timestamp, message and the ` (code 0xNN)` badge (Debug.ErrorCode rendering convention,
// § 4.7). Legacy had NO copy/export buttons — the blueprint deliberately ADDS Copy All + Export
// Log here (recorded as a Phase-2 improvement, not legacy parity). The list is virtualized for
// 500-job log storms; auto-scroll follows the tail and pauses when the user scrolls up
// (react-virtual scrollToIndex on new entries while `autoScroll` is true).

import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { useVirtualizer } from '@tanstack/react-virtual';
import { Copy, Download, Eraser } from 'lucide-react';
import { useDiagnosticsStore, visibleRows, rowsToText, type LevelFilter } from '../stores/diagnosticsStore';
import { api, errorMessage } from '../lib/wails';
import { useUiStore } from '../stores/uiStore';
import { SkeletonLine, SkeletonRegion } from '../components/Skeleton';
import { t } from '../i18n/translate';

const ROW_H = 28;
const OVERSCAN = 16;

// Deterministic widths for the pre-first-batch placeholder rows (timestamp + thread + message
// columns of the real rows, mirrored at ROW_H pitch). Neutral bars only — no fake timestamps,
// thread names or counts (the real columns are w-36 thread + truncate message).
const LOG_SKELETON_SHAPES: readonly { message: string }[] = [
  { message: 'w-1/2' },
  { message: 'w-2/3' },
  { message: 'w-1/3' },
  { message: 'w-3/5' },
  { message: 'w-2/5' },
  { message: 'w-1/2' },
  { message: 'w-1/4' },
  { message: 'w-2/3' },
  { message: 'w-1/2' },
  { message: 'w-1/3' },
  { message: 'w-3/5' },
  { message: 'w-2/5' },
];

export function DiagnosticsView(): JSX.Element {
  const rows = useDiagnosticsStore((s) => s.rows);
  const tabs = useDiagnosticsStore((s) => s.tabs);
  const levelFilter = useDiagnosticsStore((s) => s.levelFilter);
  const threadFilter = useDiagnosticsStore((s) => s.threadFilter);
  const autoScroll = useDiagnosticsStore((s) => s.autoScroll);
  const setLevelFilter = useDiagnosticsStore((s) => s.setLevelFilter);
  const setThreadFilter = useDiagnosticsStore((s) => s.setThreadFilter);
  const setAutoScroll = useDiagnosticsStore((s) => s.setAutoScroll);
  const clear = useDiagnosticsStore((s) => s.clear);
  const setTabs = useDiagnosticsStore((s) => s.setTabs);
  const setBootError = useUiStore((s) => s.setBootError);

  const parentRef = useRef<HTMLDivElement | null>(null);
  // Skeleton until the log has SOMETHING definitive: rows already in the store (returning to the
  // view — no hydration flash), the first streamed entry, or a settled GetDiagnosticsLogs call
  // (resolve or reject ⇒ the app simply has not logged yet, and the real empty panel shows).
  const [logSettled, setLogSettled] = useState(
    () => useDiagnosticsStore.getState().rows.length > 0 || useDiagnosticsStore.getState().tabs.length > 0,
  );

  useEffect(() => {
    api
      .getDiagnosticsLogs()
      .then((loadedTabs) => {
        setTabs(loadedTabs);
        setLogSettled(true);
      })
      .catch((e: unknown) => {
        setBootError(errorMessage(e));
        setLogSettled(true);
      });
  }, [setTabs, setBootError]);

  const shown = useMemo(() => visibleRows(rows, levelFilter, threadFilter), [rows, levelFilter, threadFilter]);

  const virtualizer = useVirtualizer({
    count: shown.length,
    getScrollElement: () => parentRef.current,
    estimateSize: () => ROW_H,
    overscan: OVERSCAN,
  });

  // keep pinned to the tail while auto-scroll is engaged
  useEffect(() => {
    if (autoScroll && shown.length > 0) {
      virtualizer.scrollToIndex(shown.length - 1, { align: 'end' });
    }
  }, [autoScroll, shown.length, virtualizer]);

  const onScroll = useCallback(() => {
    const el = parentRef.current;
    if (el === null) {
      return;
    }
    const nearBottom = el.scrollTop + el.clientHeight >= el.scrollHeight - ROW_H * 2;
    if (!nearBottom && autoScroll) {
      setAutoScroll(false); // pause-on-scroll-up
    } else if (nearBottom && !autoScroll) {
      setAutoScroll(true); // resume when the user returns to the tail
    }
  }, [autoScroll, setAutoScroll]);

  const threads = useMemo(() => {
    const set = new Set<string>();
    for (const r of rows) {
      set.add(r.thread);
    }
    for (const tab of tabs) {
      set.add(tab.name);
    }
    return [...set].sort();
  }, [rows, tabs]);

  const copyAll = (): void => {
    const text = rowsToText(shown);
    if (navigator.clipboard !== undefined) {
      void navigator.clipboard.writeText(text).catch((e: unknown) => setBootError(errorMessage(e)));
    }
  };

  const exportLog = (): void => {
    const blob = new Blob([rowsToText(shown)], { type: 'text/plain;charset=utf-8' });
    const url = URL.createObjectURL(blob);
    const a = document.createElement('a');
    a.href = url;
    a.download = `gconverter-diagnostics-${new Date().toISOString().replace(/[:.]/g, '-')}.log`;
    a.click();
    URL.revokeObjectURL(url);
  };

  return (
    <div className="flex h-full min-h-0 flex-col p-5">
      <div className="flex min-h-0 flex-1 flex-col overflow-hidden rounded-xl border border-fc-tileBorder bg-fc-background shadow-kt-card">
        <div className="flex flex-wrap items-center gap-2.5 border-b border-fc-tileBorder px-5 py-3">
          <h2 className="text-sm font-semibold text-fc-text">{t('Diagnostics')}</h2>
          <select
            aria-label={t('LogLevel')}
            value={levelFilter}
            onChange={(e) => setLevelFilter(e.target.value as LevelFilter)}
            className="fc-select rounded-lg border border-fc-controlBorder bg-fc-button px-2.5 py-1.5 text-xs font-medium text-fc-text"
          >
            <option value="all">{t('AllLevels')}</option>
            <option value="log">{t('LogEntry')}</option>
            <option value="error">{t('Error')}</option>
          </select>
          <select
            aria-label={t('ThreadFilter')}
            value={threadFilter}
            onChange={(e) => setThreadFilter(e.target.value)}
            className="fc-select max-w-48 rounded-lg border border-fc-controlBorder bg-fc-button px-2.5 py-1.5 text-xs font-medium text-fc-text"
          >
            <option value="all">{t('AllThreads')}</option>
            {threads.map((th) => (
              <option key={th} value={th}>
                {th}
              </option>
            ))}
          </select>
          <label className="flex items-center gap-1.5 text-xs font-medium text-fc-secondary">
            <input type="checkbox" checked={autoScroll} onChange={(e) => setAutoScroll(e.target.checked)} className="accent-[#1B84FF]" />
            {t('AutoScroll')}
          </label>
          <span className="ml-auto flex gap-1.5">
            <button type="button" onClick={copyAll} title={t('CopyAllLogs')} className="inline-flex h-8 w-8 items-center justify-center rounded-lg border border-fc-controlBorder bg-fc-button text-fc-secondary hover:bg-fc-buttonHover hover:text-[#1B84FF]">
              <Copy size={14} />
            </button>
            <button type="button" onClick={exportLog} title={t('ExportLog')} className="inline-flex h-8 w-8 items-center justify-center rounded-lg border border-fc-controlBorder bg-fc-button text-fc-secondary hover:bg-fc-buttonHover hover:text-[#1B84FF]">
              <Download size={14} />
            </button>
            <button type="button" onClick={clear} title={t('ClearLog')} className="inline-flex h-8 w-8 items-center justify-center rounded-lg border border-fc-controlBorder bg-fc-button text-fc-secondary hover:bg-fc-errorBg hover:text-fc-error">
              <Eraser size={14} />
            </button>
          </span>
        </div>

        <div ref={parentRef} onScroll={onScroll} className="fc-scroll min-h-0 flex-1 overflow-auto bg-[#0D0E12] p-2">
          {shown.length === 0 && !logSettled ? (
            <SkeletonRegion labelKey="LoadingLogEntries" className="px-0 py-1">
              {LOG_SKELETON_SHAPES.map((shape, index) => (
                <div key={index} aria-hidden="true" className="flex items-center gap-2.5 px-2" style={{ height: ROW_H }}>
                  <SkeletonLine className="h-2.5 w-16" />
                  <SkeletonLine className="h-2.5 w-36" />
                  <SkeletonLine className={`h-2.5 ${shape.message}`} />
                </div>
              ))}
            </SkeletonRegion>
          ) : (
            <div className="relative w-full" style={{ height: `${virtualizer.getTotalSize()}px` }}>
            {virtualizer.getVirtualItems().map((vi) => {
              const row = shown[vi.index];
              if (row === undefined) {
                return null;
              }
              const color = row.level === 'error' ? '#FF6B8B' : '#C4CADA';
              return (
                <div
                  key={vi.key}
                  className="absolute left-0 flex w-full items-baseline gap-2.5 whitespace-pre px-2 font-mono text-[11px]"
                  style={{ top: `${vi.start}px`, height: `${vi.size}px`, color }}
                >
                  <span className="shrink-0 tabular-nums text-[#636674]">{new Date(row.receivedAt).toLocaleTimeString()}</span>
                  <span className="w-36 shrink-0 truncate text-[#78829D]">{row.thread}</span>
                  {row.code !== undefined && row.code !== 0 && (
                    <span className="shrink-0 rounded bg-[#F8285A]/20 px-1.5 text-[10px] font-semibold text-[#F8285A]">
                      0x{row.code.toString(16).toUpperCase()}
                    </span>
                  )}
                  <span className="min-w-0 flex-1 truncate" title={row.text}>{row.text}</span>
                </div>
              );
            })}
            </div>
          )}
        </div>

        {tabs.length > 0 && (
          <div className="flex flex-wrap items-center gap-1.5 border-t border-fc-tileBorder bg-fc-window/50 px-5 py-2.5 text-[11px]">
            <span className="font-semibold text-fc-secondary">{t('LogFiles')}</span>
            {tabs.map((tab) => (
              <span key={tab.name} className="rounded-md border border-fc-controlBorder bg-fc-background px-2 py-0.5 font-mono text-fc-text" title={tab.path} dir="ltr">
                {tab.name}
              </span>
            ))}
          </div>
        )}
      </div>
    </div>
  );
}
