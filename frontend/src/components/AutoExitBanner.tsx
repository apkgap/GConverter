// Auto-exit countdown bar (docs/03 § 2.7 + § 4.2, strings § 5.2).
//
// Visibility rule: shown ONLY while the countdown state is live (app:auto-exit-countdown events
// with remainingSeconds > 0; the legacy float.NaN sentinel / cancelled:true hides it).
//
// Cancel trigger matrix (CORRECTED):
//   - LEGACY (docs/03 § 2.8): CancelAutoExit is fired ONLY when a page registered with
//     cancelAutoExit=true is opened — Settings / Diagnostics / Upgrade. The Go side owns those
//     call sites behind ShowWindow; the frontend never cancels from navigation itself.
//   - PORT ADDITION (docs/03 § 6.5, docs/00 § 5.2 CancelAutoExit note): raw user input on the
//     queue window (pointer-down, wheel, key) and a click on the banner cancel the countdown.
//     That is deliberate new behavior, not legacy parity — App.tsx wires the global listeners.
// Text is the verbatim catalog string: ApplicationWillTerminateInMultipleSeconds {0} /
// ApplicationWillTerminateInOneSecond / ApplicationIsTerminating (§ 4.2 MainViewModel rules).

import { Power } from 'lucide-react';
import { useUiStore } from '../stores/uiStore';
import { api, errorMessage } from '../lib/wails';
import { t } from '../i18n/translate';

export function autoExitTextFor(remainingSeconds: number, eventText: string): string {
  if (eventText !== '') {
    return eventText;
  }
  const n = Math.trunc(remainingSeconds);
  if (n >= 2) {
    return t('ApplicationWillTerminateInMultipleSeconds', n);
  }
  if (n === 1) {
    return t('ApplicationWillTerminateInOneSecond');
  }
  return t('ApplicationIsTerminating');
}

export function requestCancelAutoExit(): void {
  api.cancelAutoExit().catch((e: unknown) => {
    // Countdown already finished server-side: report, never rethrow into React.
    console.warn('[gconverter] CancelAutoExit failed:', errorMessage(e));
  });
}

export function AutoExitBanner(): JSX.Element | null {
  const autoExit = useUiStore((s) => s.autoExit);
  if (!autoExit.active) {
    return null;
  }
  return (
    <div
      role="status"
      className="fc-banner flex items-center gap-3 border-y border-fc-pending/40 bg-fc-pendingBg px-4 py-2 text-sm font-semibold text-fc-pending"
      onPointerDown={(e) => {
        e.stopPropagation();
        requestCancelAutoExit();
      }}
    >
      <Power size={16} className="shrink-0" />
      <span>{autoExitTextFor(autoExit.remainingSeconds, autoExit.text)}</span>
      <button
        type="button"
        className="ml-auto shrink-0 rounded border border-fc-pending/60 px-2 py-0.5 text-xs hover:bg-fc-buttonHover"
        onPointerDown={(e) => {
          e.stopPropagation();
          requestCancelAutoExit();
        }}
      >
        {t('CancelJobTooltip')}
      </button>
    </div>
  );
}
