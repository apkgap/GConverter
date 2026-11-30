// Queue store — consumes the 80 ms batched deltas per docs/00 § 5.3: incoming
// `jobs:batch-updated` jobs are MERGED into an id-keyed map (never array-replaced), row identity is
// preserved for unchanged jobs so the virtualizer re-renders only dirty rows.

import { create } from 'zustand';
import type { BatchProgressDTO, ConversionState, JobDTO, QueueSummaryDTO } from '../types/domain';
import { aggregateProgress, aggregateTaskbarState } from '../lib/domainMath';

export const EMPTY_SUMMARY: QueueSummaryDTO = {
  total: 0,
  queued: 0,
  running: 0,
  done: 0,
  failed: 0,
  meanProgress: 0,
  taskbarState: 'none',
  allSucceed: true,
};

interface QueueState {
  /** Registration order (Go flush order); append-only while a batch lives. */
  ids: string[];
  byId: Record<string, JobDTO>;
  summary: QueueSummaryDTO;
  /** batch `generatedAt` of the newest flush — the shared "now" for ETA math. */
  lastBatchTime: number;
  /**
   * True once the first real server state has landed (initial GetJobs hydration or any
   * `jobs:batch-updated` flush). Views gate their skeleton on `!hydrated` so a genuinely empty
   * queue renders the drop-zone instead of fake loading rows — and re-renders never re-show the
   * skeleton (clear() keeps the flag; data is known, just empty).
   */
  hydrated: boolean;
  applyBatch: (batch: BatchProgressDTO) => void;
  applySummary: (summary: QueueSummaryDTO) => void;
  replaceAll: (jobs: JobDTO[]) => void;
  clear: () => void;
}

function deriveSummary(jobsById: Record<string, JobDTO>): QueueSummaryDTO {
  const jobs = Object.values(jobsById);
  const states: ConversionState[] = [];
  let queued = 0;
  let running = 0;
  let done = 0;
  let failed = 0;
  for (const j of jobs) {
    states.push(j.state);
    if (j.state === 'Done') {
      done += 1;
    } else if (j.state === 'Failed') {
      failed += 1;
    } else if (j.state === 'InProgress') {
      running += 1;
    } else {
      queued += 1;
    }
  }
  return {
    total: jobs.length,
    queued,
    running,
    done,
    failed,
    meanProgress: aggregateProgress(jobs.map((j) => j.progress)),
    taskbarState: aggregateTaskbarState(states),
    allSucceed: failed === 0,
  };
}

export const useQueueStore = create<QueueState>((set, get) => ({
  ids: [],
  byId: {},
  summary: EMPTY_SUMMARY,
  lastBatchTime: Date.now(),
  hydrated: false,
  applyBatch: (batch) => {
    const prev = get();
    let byId = prev.byId;
    let ids = prev.ids;
    let touched = false;
    for (const job of batch.jobs) {
      const existing = byId[job.id];
      if (existing === undefined) {
        if (!touched) {
          byId = { ...byId };
          touched = true;
        }
        byId[job.id] = job;
        ids = [...ids, job.id];
      } else if (existing !== job) {
        if (!touched) {
          byId = { ...byId };
          touched = true;
        }
        byId[job.id] = job;
      }
    }
    const batchTime = Date.parse(batch.generatedAt);
    set({
      byId: touched ? byId : prev.byId,
      ids: touched ? ids : prev.ids,
      summary: batch.totals ?? (touched ? deriveSummary(byId) : prev.summary),
      lastBatchTime: Number.isNaN(batchTime) ? Date.now() : batchTime,
      hydrated: true,
    });
  },
  applySummary: (summary) => set({ summary }),
  replaceAll: (jobs) => {
    const byId: Record<string, JobDTO> = {};
    const ids: string[] = [];
    for (const job of jobs) {
      if (byId[job.id] === undefined) {
        ids.push(job.id);
      }
      byId[job.id] = job;
    }
    set({
      byId,
      ids,
      summary: jobs.length === 0 ? EMPTY_SUMMARY : deriveSummary(byId),
      lastBatchTime: Date.now(),
      hydrated: true,
    });
  },
  clear: () => set({ ids: [], byId: {}, summary: EMPTY_SUMMARY, lastBatchTime: Date.now() }),
}));

/** Elapsed seconds since the oldest started job — feeds the header throughput readout. */
export function queueElapsedSeconds(byId: Record<string, JobDTO>): number {
  let earliest = Number.POSITIVE_INFINITY;
  for (const job of Object.values(byId)) {
    const start = Date.parse(job.startTime);
    if (!Number.isNaN(start) && job.state !== 'Unknown' && start < earliest) {
      earliest = start;
    }
  }
  if (!Number.isFinite(earliest)) {
    return 0;
  }
  return Math.max(0, (Date.now() - earliest) / 1000);
}
