// Tick-snapping quality/bitrate slider (legacy Controls/EncodingQualitySliderControl.xaml.cs:77-201):
//  - explicit tick list, snap-to-tick, value coerced to nearest tick
//  - recommended band painted in blue (label key RecommendedBitrateRangeInBlue tooltip)
//  - invariant-culture numeric labels: "{0} kbit/s" (BitrateToString.cs:20) or "{0:P0/P1}" for scale
// The plain (non-tick) sliders use the same component with a linear range.

import { useMemo } from 'react';

export interface TickSliderProps {
  value: number;
  min: number;
  max: number;
  ticks: readonly number[];
  /** Inclusive recommended band (drawn in MainLight color), null = none. */
  band: readonly [number, number] | null;
  step?: number;
  onChange: (value: number) => void;
  format: (value: number) => string;
  ariaLabel: string;
  disabled?: boolean;
}

function snapToTicks(raw: number, ticks: readonly number[], min: number, max: number): number {
  if (ticks.length === 0) {
    return Math.min(max, Math.max(min, raw));
  }
  let best = ticks[0];
  let bestDist = Math.abs(raw - best);
  for (const tick of ticks) {
    const dist = Math.abs(raw - tick);
    if (dist < bestDist) {
      best = tick;
      bestDist = dist;
    }
  }
  return best;
}

export function TickSlider(props: TickSliderProps): JSX.Element {
  const { value, min, max, ticks, band, step, onChange, format, ariaLabel, disabled } = props;

  const positions = useMemo(() => {
    const pct = (v: number): number => ((v - min) / (max - min)) * 100;
    return {
      pctValue: pct(value),
      bandStart: band === null ? null : pct(band[0]),
      bandEnd: band === null ? null : pct(band[1]),
      ticks: ticks.map((tk) => pct(tk)),
    };
  }, [value, min, max, band, ticks]);

  return (
    <div className="select-none">
      <div className="relative h-6 rounded focus-within:ring-2 focus-within:ring-fc-main/70">
        {/* track */}
        <div className="absolute left-0 right-0 top-1/2 h-1.5 -translate-y-1/2 rounded bg-fc-controlBorder" />
        {/* recommended band (blue) */}
        {band !== null && positions.bandStart !== null && positions.bandEnd !== null && (
          <div
            className="absolute top-1/2 h-1.5 -translate-y-1/2 rounded bg-fc-mainLight/70"
            style={{ left: `${positions.bandStart}%`, width: `${positions.bandEnd - positions.bandStart}%` }}
            title={`${min}–${max}`}
          />
        )}
        {/* progress */}
        <div
          className="absolute top-1/2 h-1.5 -translate-y-1/2 rounded bg-fc-main"
          style={{ width: `${positions.pctValue}%` }}
        />
        {/* tick marks */}
        {positions.ticks.map((p) => (
          <div
            key={p}
            className="absolute top-1/2 h-3 w-px -translate-y-1/2 bg-fc-secondary/50"
            style={{ left: `${p}%` }}
          />
        ))}
        <input
          type="range"
          aria-label={ariaLabel}
          className="fc-range absolute inset-0 w-full cursor-pointer opacity-0"
          min={min}
          max={max}
          step={step ?? (max - min) / 1000}
          value={value}
          disabled={disabled}
          onChange={(e) => onChange(snapToTicks(Number(e.target.value), ticks, min, max))}
        />
        <div
          className="pointer-events-none absolute top-1/2 h-4 w-4 -translate-x-1/2 -translate-y-1/2 rounded-full border-2 border-fc-mainDark bg-white shadow"
          style={{ left: `${positions.pctValue}%` }}
        />
      </div>
      <div className="flex items-baseline justify-between text-xs text-fc-secondary">
        <span>{format(min)}</span>
        <span className="font-semibold tabular-nums text-fc-text">{format(value)}</span>
        <span>{format(max)}</span>
      </div>
      {band !== null && (
        <div className="text-[10px] italic text-fc-secondary">{format(band[0])} – {format(band[1])}</div>
      )}
    </div>
  );
}

/** BitrateToString parity: "{bitrate:0} kbit/s" (docs/03 § 4.4). */
export function formatBitrate(v: number): string {
  return `${Math.round(v)} kbit/s`;
}

/** Legacy scale labels: {0:P0} (Gif/Avi/Webm) / {0:P1} (Mkv/Ogv/Mp4, images) — InvariantCulture. */
export function formatPercent(value: number, decimals: 0 | 1): string {
  return `${(value * 100).toFixed(decimals)}%`;
}
