// Skeleton — reusable loading placeholders for initial/structural data loads (App-boot queue +
// settings hydration in App.tsx, the first GetUpdateStatus fetch in UpgradeView, the first log
// batch in DiagnosticsView). Shapes mirror the real components they temporarily stand in for —
// the job-row variant reuses JobRow's live QUEUE_COLUMNS grid and JOB_ROW_HEIGHT, the tree-node
// variant mirrors PresetTree's row metrics — so swapping in real data never reflows the layout.
// Fills come from the fc.* theme tokens (readable on both Metronic light and dark surfaces) and
// the pulse is applied through Tailwind's motion-safe: variant, so prefers-reduced-motion users
// get static dimmed bars. Compositions live inside a role="status" region carrying an i18n
// "Loading…" label while the individual bars are aria-hidden. Action-in-progress states (update
// download bars, progress bars, cancel) deliberately keep their real widgets — skeletons are for
// "this view has no data yet", not for "something is in flight".

import type { ReactNode } from 'react';
import { JOB_ROW_HEIGHT, QUEUE_COLUMNS } from './JobRow';
import { t, useI18nStore } from '../i18n/translate';
import type { I18nKey } from '../i18n/catalog';
import type { UiStringKey } from '../i18n/uiCatalog';

/** Shared skeleton paint: dimmed neutral fill + pulse only when motion is welcome. */
const SKELETON_BASE = 'motion-safe:animate-pulse bg-fc-secondary/20';

export interface SkeletonProps {
  /** Tailwind size/position/rounding classes replacing the default full-width text line. */
  className?: string;
}

/** Generic placeholder bar (defaults to one full-width text line). */
export function Skeleton({ className }: SkeletonProps): JSX.Element {
  return <span aria-hidden="true" className={`${SKELETON_BASE} rounded ${className ?? 'h-3 w-full'}`} />;
}

/** Line variant — a single text-line placeholder. */
export function SkeletonLine({ className }: SkeletonProps): JSX.Element {
  return <Skeleton className={className ?? 'h-3 w-full'} />;
}

/** Block variant — a surface/panel placeholder (inputs, buttons, pills, tiles). */
export function SkeletonBlock({ className }: SkeletonProps): JSX.Element {
  return <Skeleton className={`rounded-lg ${className ?? 'h-16 w-full'}`} />;
}

/** Circle variant — icon/indicator placeholder at an explicit pixel size. */
export function SkeletonCircle({ size = 16, className }: { size?: number; className?: string }): JSX.Element {
  return (
    <span
      aria-hidden="true"
      className={`${SKELETON_BASE} shrink-0 rounded-full ${className ?? ''}`}
      style={{ width: size, height: size }}
    />
  );
}

/** Row variant — one horizontal strip composing bars (list rows, log lines). */
export function SkeletonRow({ children, className }: { children: ReactNode; className?: string }): JSX.Element {
  return (
    <div aria-hidden="true" className={className ?? 'flex w-full items-center gap-2.5'}>
      {children}
    </div>
  );
}

/**
 * Tree-node variant — mirrors PresetTree's row metrics (min-h-8, px-1.5 py-1, gap-1.5 and the
 * `6 + depth * 14` indent applied via paddingInlineStart in PresetTree.tsx).
 */
export function SkeletonTreeNode({
  depth = 0,
  kind = 'preset',
  hasTag = false,
}: {
  depth?: number;
  kind?: 'folder' | 'preset';
  hasTag?: boolean;
}): JSX.Element {
  return (
    <div
      aria-hidden="true"
      className="flex min-h-8 items-center gap-1.5 rounded-md border border-transparent px-1.5 py-1"
      style={{ paddingInlineStart: 6 + depth * 14 }}
    >
      {kind === 'folder' ? (
        <>
          <Skeleton className="h-3.5 w-3.5 shrink-0 rounded-sm" />
          <Skeleton className="h-4 w-4 shrink-0 rounded-sm" />
          <Skeleton className="h-3.5 w-2/5" />
        </>
      ) : (
        <>
          <span className="w-3.5 shrink-0" />
          <Skeleton className="h-3.5 w-3.5 shrink-0 rounded-sm" />
          <Skeleton className="h-3.5 w-1/3" />
          {hasTag && <Skeleton className="ml-auto h-3.5 w-10" />}
        </>
      )}
    </div>
  );
}

/** Card variant — a bordered Metronic card shell around composed bars. */
export function SkeletonCard({ children, className }: { children: ReactNode; className?: string }): JSX.Element {
  return (
    <div className={className ?? 'w-full space-y-4 rounded-xl border border-fc-tileBorder bg-fc-background p-6 shadow-kt-card'}>
      {children}
    </div>
  );
}

/** Deterministic width variation so re-renders never shimmer (cycled by row index). */
const JOB_ROW_SHAPES: readonly { file: string; preset: string; pill: string }[] = [
  { file: 'w-2/5', preset: 'w-3/5', pill: 'w-16' },
  { file: 'w-1/2', preset: 'w-1/2', pill: 'w-20' },
  { file: 'w-1/3', preset: 'w-2/3', pill: 'w-14' },
  { file: 'w-7/12', preset: 'w-3/5', pill: 'w-16' },
  { file: 'w-2/3', preset: 'w-1/2', pill: 'w-20' },
  { file: 'w-5/12', preset: 'w-3/5', pill: 'w-14' },
];

/**
 * Queue rows placeholder — one entry per JobRow: the same QUEUE_COLUMNS grid at JOB_ROW_HEIGHT,
 * the expand-chevron square + filename, preset name, status pill, progress track + percent, and
 * the (empty) 32 px action slot. Count of 10 sits in the 8–12 band that fills a typical viewport
 * without inventing a queue size.
 */
export function SkeletonJobRows({ count = 10 }: { count?: number }): JSX.Element {
  return (
    <div aria-hidden="true">
      {Array.from({ length: count }, (_, index) => index).map((index) => {
        const shape = JOB_ROW_SHAPES[index % JOB_ROW_SHAPES.length] ?? JOB_ROW_SHAPES[0];
        return (
          <div key={index} className={QUEUE_COLUMNS + ' border-b border-fc-tileBorder'} style={{ height: JOB_ROW_HEIGHT }}>
            <div className="flex min-w-0 items-center gap-1">
              <Skeleton className="h-6 w-6 shrink-0" />
              <Skeleton className={`${shape.file} h-3.5`} />
            </div>
            <Skeleton className={`${shape.preset} h-3`} />
            <Skeleton className={`${shape.pill} h-4 self-center`} />
            <div className="flex min-w-0 items-center gap-2">
              <Skeleton className="h-1 min-w-0 flex-1 rounded-full" />
              <Skeleton className="h-2.5 w-8" />
            </div>
            <span className="mx-auto block h-4 w-4" />
          </div>
        );
      })}
    </div>
  );
}

/**
 * Announced wrapper — role="status" so assistive tech reads the label once when the region
 * appears, while every bar inside stays aria-hidden. Subscribes to the language so the label
 * re-renders when the locale lands mid-load.
 */
export function SkeletonRegion({
  children,
  className,
  labelKey = 'Loading',
}: {
  children: ReactNode;
  className?: string;
  labelKey?: I18nKey | UiStringKey;
}): JSX.Element {
  useI18nStore((s) => s.language);
  return (
    <div role="status" aria-label={t(labelKey)} className={className}>
      {children}
    </div>
  );
}
