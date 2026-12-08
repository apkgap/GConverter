import { memo, useId, useState } from 'react';
import { Ban, ChevronDown, ChevronRight, LoaderCircle } from 'lucide-react';
import type { JobDTO } from '../types/domain';
import { estimatedRemaining } from '../lib/domainMath';
import { EN_VALUES, type I18nKey } from '../i18n/catalog';
import { t, useI18nStore } from '../i18n/translate';

export const JOB_ROW_HEIGHT = 52;
export const QUEUE_COLUMNS = 'grid grid-cols-[minmax(0,2fr)_minmax(0,1fr)_minmax(85px,0.85fr)_minmax(96px,1fr)_32px] items-center gap-2 px-3';

const STATUS_STYLE: Record<JobDTO['state'], string> = {
  Ready: 'bg-fc-tileHover text-fc-secondary',
  Unknown: 'bg-fc-mainLighter text-blue-700 dark:text-blue-300',
  InProgress: 'bg-fc-mainLighter text-blue-700 dark:text-blue-300',
  Done: 'bg-emerald-50 text-emerald-800 dark:bg-emerald-950 dark:text-emerald-300',
  Failed: 'bg-fc-errorBg text-red-800 dark:bg-red-950 dark:text-red-300',
};

interface JobRowProps {
  job: JobDTO;
  rowIndex: number;
  nowMs: number;
  language: string;
  onCancel: (id: string) => void;
}

const LEGACY_JOB_STATUS_KEYS: readonly I18nKey[] = [
  'ConversionStatePrepareConversion',
  'ConversionStateInQueue',
  'ConversionStateReadIntputImage',
  'ConversionStateReadDocument',
  'ConversionStateConversion',
  'ConversionStateExtraction',
  'ConversionStateDone',
  'ConversionStateFailed',
];

function stateBadgeLabel(job: JobDTO): string {
  const statusKey = LEGACY_JOB_STATUS_KEYS.find((key) => EN_VALUES[key] === job.userState);
  if (statusKey) return t(statusKey);
  if (job.userState === 'Indexing colors') return t('IndexingColors');
  if (job.userState !== '') return job.userState;
  switch (job.state) {
    case 'Ready':
      return t('ConversionStateInQueue');
    case 'Done':
      return t('ConversionStateDone');
    case 'Failed':
      return t('ConversionStateFailed');
    default:
      return t('ConversionStatePrepareConversion');
  }
}

export const JobRow = memo(function JobRow({ job, rowIndex, nowMs, language, onCancel }: JobRowProps): JSX.Element {
  const [expanded, setExpanded] = useState(false);
  const detailsId = useId();
  useI18nStore((s) => s.dictionaries[language]);

  const path = job.outputPath || job.inputPath;
  const filename = path.split(/[/\\]/).pop() || path;
  const eta = job.etaText || estimatedRemaining(job.state, job.startTime, nowMs, job.progress).text;
  const progressPct = Math.round(Math.min(100, Math.max(0, job.progress * 100)));
  const stateLabel = stateBadgeLabel(job);
  const isPDFCompression = job.presetFullName === 'Compress PDF';
  const pdfRunning = isPDFCompression && job.state === 'InProgress';
  const presetLabel = isPDFCompression ? t('CompressPDF') : job.presetFullName;

  return (
    <div role="row" aria-rowindex={rowIndex} className={QUEUE_COLUMNS + ' gap-y-0 border-b border-fc-tileBorder hover:bg-fc-window'}>
      <div role="cell" className="flex h-[51px] min-w-0 items-center gap-1">
        <button
          type="button"
          aria-label={t(expanded ? 'HideJobDetails' : 'ShowJobDetails', filename)}
          aria-expanded={expanded}
          aria-controls={detailsId}
          onClick={() => setExpanded((open) => !open)}
          className="grid h-6 w-6 shrink-0 place-items-center rounded text-fc-secondary hover:bg-fc-tileHover hover:text-fc-text"
        >
          {expanded ? <ChevronDown size={15} /> : <ChevronRight size={15} />}
        </button>
        <span className="truncate text-[13px] font-medium text-fc-text" title={path} dir="ltr">{filename}</span>
      </div>
      <div role="cell" className="truncate text-xs text-fc-secondary" title={presetLabel}>{presetLabel}</div>
      <div role="cell" className="min-w-0">
        <span title={stateLabel} className={`inline-block max-w-full truncate rounded px-1.5 py-0.5 align-middle text-[11px] font-medium ${STATUS_STYLE[job.state]}`}>
          {stateLabel}
        </span>
      </div>
      <div role="cell" className="min-w-0">
        {pdfRunning ? (
          <div role="progressbar" aria-label={t('CompressingPDF')} className="flex items-center gap-1.5 text-[11px] text-fc-text">
            <LoaderCircle size={13} aria-hidden="true" className="shrink-0 motion-safe:animate-spin" />
            <span className="truncate" title={t('CompressingPDF')}>{t('CompressingPDF')}</span>
          </div>
        ) : (
          <>
            <div className="flex items-center gap-2">
              <div
                role="progressbar"
                aria-label={filename}
                aria-valuenow={progressPct}
                className="h-1 min-w-0 flex-1 overflow-hidden rounded-full bg-fc-tileHover"
              >
                <div className={`h-full ${job.state === 'Failed' ? 'bg-fc-error' : job.state === 'Done' ? 'bg-emerald-600' : 'bg-fc-main'}`} style={{ width: `${progressPct}%` }} />
              </div>
              <span className="w-8 shrink-0 text-right text-[11px] tabular-nums text-fc-text">{progressPct}%</span>
            </div>
            {eta && <div className="truncate text-right text-[10px] tabular-nums text-fc-secondary" title={eta}>{eta}</div>}
          </>
        )}
      </div>
      <div role="cell" className="flex justify-center">
        {job.state === 'InProgress' && (
          <button
            type="button"
            title={t('CancelJobTooltip')}
            aria-label={t('CancelJobTooltip')}
            disabled={!job.cancelable}
            onClick={() => onCancel(job.id)}
            className="grid h-7 w-7 place-items-center rounded text-fc-secondary hover:bg-fc-errorBg hover:text-fc-error disabled:opacity-40"
          >
            <Ban size={15} aria-hidden="true" />
          </button>
        )}
      </div>
      <div id={detailsId} role="cell" aria-colspan={5} hidden={!expanded} className="col-span-full mx-7 mb-3 min-w-0 space-y-2 border-t border-fc-tileBorder pt-2 text-xs text-fc-secondary">
        <div className="flex flex-wrap gap-x-3 gap-y-1">
          <span>{presetLabel}</span>
          <span>{job.inputCategory}</span>
          <span>{job.backend}</span>
          <span>{job.batchId}</span>
        </div>
        <p className="break-all font-mono" dir="ltr">{t('ConvertedFrom')} {job.inputPath}</p>
        {job.errorMessage && <p className="whitespace-pre-wrap break-words rounded bg-fc-errorBg p-2 text-red-800 dark:bg-red-950 dark:text-red-300">{job.errorMessage}</p>}
        <ul className="space-y-1 font-mono" dir="ltr">
          {(job.outputPaths.length > 0 ? job.outputPaths : job.outputPath ? [job.outputPath] : []).map((output) => (
            <li key={output} className="break-all">{output}</li>
          ))}
        </ul>
      </div>
    </div>
  );
});
