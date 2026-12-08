import { useCallback, useRef } from 'react';
import { useVirtualizer } from '@tanstack/react-virtual';
import { FileDown, ListX, Plus } from 'lucide-react';
import { useQueueStore } from '../stores/queueStore';
import { useSettingsStore } from '../stores/settingsStore';
import { useUiStore } from '../stores/uiStore';
import { api, errorMessage } from '../lib/wails';
import { JOB_ROW_HEIGHT, QUEUE_COLUMNS, JobRow } from '../components/JobRow';
import { SkeletonJobRows, SkeletonLine, SkeletonRegion } from '../components/Skeleton';
import { t, useI18nStore } from '../i18n/translate';

const HEADER_HEIGHT = 36;

interface QueueViewProps {
  onAddFiles: (compressPDF?: boolean) => void;
  pickingFiles: boolean;
}

export function QueueView({ onAddFiles, pickingFiles }: QueueViewProps): JSX.Element {
  const ids = useQueueStore((s) => s.ids);
  const byId = useQueueStore((s) => s.byId);
  const summary = useQueueStore((s) => s.summary);
  const lastBatchTime = useQueueStore((s) => s.lastBatchTime);
  const hydrated = useQueueStore((s) => s.hydrated);
  const language = useI18nStore((s) => s.language);
  const dropPresetFullName = useUiStore((s) => s.dropPresetFullName);
  const setDropPreset = useUiStore((s) => s.setDropPreset);
  const bootError = useUiStore((s) => s.bootError);
  const presets = useSettingsStore((s) => s.baseline?.presets);
  const activePreset = presets?.find((preset) => preset.fullName === dropPresetFullName)?.fullName ?? presets?.[0]?.fullName ?? '';
  const setBootError = useUiStore((s) => s.setBootError);
  const parentRef = useRef<HTMLDivElement>(null);
  const getItemKey = useCallback((index: number) => ids[index], [ids]);
  const virtualizer = useVirtualizer({
    count: ids.length,
    getScrollElement: () => parentRef.current,
    estimateSize: () => JOB_ROW_HEIGHT,
    getItemKey,
    scrollMargin: HEADER_HEIGHT,
    overscan: 12,
  });

  const onCancelJob = useCallback(
    (id: string) => {
      api.cancelJob(id).catch((e: unknown) => setBootError(errorMessage(e)));
    },
    [setBootError],
  );

  const pdfRunning = summary.running > 0 && ids.some((id) => {
    const job = byId[id];
    return job?.state === 'InProgress' && job.presetFullName === 'Compress PDF';
  });
  const overallPct = Math.round(summary.meanProgress * 100);
  const addButtonClass = 'inline-flex h-8 shrink-0 items-center gap-1.5 rounded-md bg-fc-mainDark px-3 text-xs font-semibold text-white hover:bg-blue-800 disabled:opacity-50';
  // Initial GetJobs hydration (App.tsx boot) — stand in for the counts/rows only while no server
  // state exists yet AND the boot can still deliver one (a boot failure already shows the
  // NO_BRIDGE/error banners, so a perpetual skeleton would lie).
  const rowsLoading = !hydrated && bootError === null;

  return (
    <div className="flex h-full min-h-0 flex-col gap-3 p-3 lg:p-5">
      <div className="flex flex-wrap items-center gap-x-4 gap-y-2 text-xs text-fc-secondary">
        <div className="flex flex-wrap items-center gap-x-3 gap-y-1 tabular-nums">
          {rowsLoading ? (
            <SkeletonRegion className="flex flex-wrap items-center gap-x-3 gap-y-1" labelKey="LoadingQueue">
              <SkeletonLine className="h-3 w-14" />
              <SkeletonLine className="h-3 w-12" />
              <SkeletonLine className="h-3 w-16" />
              <SkeletonLine className="h-3 w-16" />
              <SkeletonLine className="h-3 w-12" />
            </SkeletonRegion>
          ) : (
            <>
              <span className="font-semibold text-fc-text">{t('QueueFileCount', summary.total)}</span>
              <span>{t('QueueQueuedCount', summary.queued)}</span>
              <span>{t('QueueRunningCount', summary.running)}</span>
              <span>{t('QueueDoneCount', summary.done)}</span>
              <span className={summary.failed > 0 ? 'font-medium text-fc-error' : undefined}>{t('QueueFailedCount', summary.failed)}</span>
            </>
          )}
        </div>
        <div className="ml-auto flex items-center gap-2">
          <button
            type="button"
            disabled={summary.queued + summary.running === 0}
            onClick={() => api.cancelAllJobs().catch((e: unknown) => setBootError(errorMessage(e)))}
            className="inline-flex h-8 items-center gap-1.5 rounded-md border border-fc-controlBorder px-3 font-medium text-fc-text hover:border-fc-error/40 hover:text-fc-error disabled:cursor-not-allowed disabled:opacity-45"
          >
            <ListX size={14} aria-hidden="true" />
            {t('CancelAllJobs')}
          </button>
          <button
            type="button"
            onClick={() => onAddFiles(true)}
            disabled={pickingFiles}
            className="inline-flex h-8 items-center gap-1.5 rounded-md border border-fc-controlBorder px-3 font-medium text-fc-text hover:border-fc-mainDark disabled:opacity-50"
          >
            <FileDown size={14} aria-hidden="true" />
            {t('CompressPDF')}
          </button>
          <button type="button" onClick={() => onAddFiles()} disabled={pickingFiles || activePreset === ''} className={addButtonClass}>
            <Plus size={15} aria-hidden="true" />
            {t('AddFiles')}
          </button>
        </div>
      </div>

      <div className="flex min-h-0 flex-1 flex-col overflow-hidden rounded-lg border border-fc-controlBorder bg-fc-background">
        <div ref={parentRef} className="fc-scroll min-h-0 flex-1 overflow-auto">
          {rowsLoading ? (
            <div className="min-w-[510px]">
              <div
                className={QUEUE_COLUMNS + ' sticky top-0 z-10 border-b border-fc-controlBorder bg-fc-window text-xs font-semibold text-fc-secondary'}
                style={{ height: HEADER_HEIGHT }}
              >
                <div className="pl-7">{t('QueueFile')}</div>
                <div>{t('Preset')}</div>
                <div>{t('QueueStatus')}</div>
                <div>{t('QueueProgress')}</div>
                <div className="text-center"><span className="sr-only">{t('QueueActions')}</span></div>
              </div>
              <SkeletonRegion labelKey="LoadingQueue" className="block">
                <SkeletonJobRows count={10} />
              </SkeletonRegion>
            </div>
          ) : (
            <div role="table" aria-label={t('ConversionQueueTitle')} aria-rowcount={ids.length + 1} className="min-w-[510px]">
              <div
                role="row"
                aria-rowindex={1}
                className={QUEUE_COLUMNS + ' sticky top-0 z-10 border-b border-fc-controlBorder bg-fc-window text-xs font-semibold text-fc-secondary'}
                style={{ height: HEADER_HEIGHT }}
              >
                <div role="columnheader" className="pl-7">{t('QueueFile')}</div>
                <div role="columnheader">{t('Preset')}</div>
                <div role="columnheader">{t('QueueStatus')}</div>
                <div role="columnheader">{t('QueueProgress')}</div>
                <div role="columnheader" className="text-center"><span className="sr-only">{t('QueueActions')}</span></div>
              </div>
              <div role="rowgroup" className="relative" style={{ height: virtualizer.getTotalSize() }}>
                {virtualizer.getVirtualItems().map((row) => {
                  const job = byId[ids[row.index]];
                  if (!job) return null;
                  return (
                    <div
                      key={row.key}
                      role="presentation"
                      ref={virtualizer.measureElement}
                      data-index={row.index}
                      className="absolute left-0 top-0 w-full"
                      style={{ transform: `translateY(${row.start - HEADER_HEIGHT}px)` }}
                    >
                      <JobRow job={job} rowIndex={row.index + 2} nowMs={lastBatchTime} language={language} onCancel={onCancelJob} />
                    </div>
                  );
                })}
              </div>
            </div>
          )}
          {ids.length === 0 && !rowsLoading && (
            <div className="grid min-h-40 place-content-center px-4 py-8 text-center">
              <p className="text-sm font-semibold text-fc-text">{t('DropFilesHere')}</p>
              <p className="mt-1 text-xs text-fc-secondary">{t('ExplorerHint')}</p>
              <button type="button" onClick={() => onAddFiles()} disabled={pickingFiles || activePreset === ''} className={addButtonClass + ' mx-auto mt-4'}>
                <Plus size={15} aria-hidden="true" />
                {t('AddFiles')}
              </button>
            </div>
          )}
        </div>
        <div className="flex flex-wrap items-center justify-between gap-x-4 gap-y-1 border-t border-fc-tileBorder px-3 py-2 text-xs text-fc-secondary">
          <label className="flex min-w-0 items-center gap-2">
            <span className="shrink-0">{t('QueueDefaultPreset')}</span>
            <select
              value={activePreset}
              onChange={(event) => setDropPreset(event.target.value)}
              disabled={!presets?.length}
              className="h-7 min-w-0 max-w-56 truncate rounded border border-fc-controlBorder bg-fc-background px-2 text-fc-text"
            >
              {!presets?.length && <option value="">{t('NoPresetSelected')}</option>}
              {presets?.map((preset) => <option key={preset.fullName} value={preset.fullName}>{preset.fullName}</option>)}
            </select>
          </label>
          {ids.length > 0 && <span className="tabular-nums">{pdfRunning ? t('CompressingPDF') : t('QueueOverall', overallPct)}</span>}
        </div>
      </div>
    </div>
  );
}
