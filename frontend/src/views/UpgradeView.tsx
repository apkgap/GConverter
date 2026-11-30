// UpgradeView — the honest self-update flow (docs/UPDATE_FLOW.md): Check (frozen CheckForUpgrade,
// now fed by OUR GitHub Releases feed) → Download (user-confirmed; progress on the update:progress
// event, ≤10 Hz) → Update (ApplyUpdate renames the running exe, installs the verified payload and
// restarts — the warning says so explicitly). Failure states never dialog: a locked or unwritable
// application folder defers the swap to the next startup or hands off to the release page (the
// frozen UpgradeInfoDTO.url escape hatch, which keeps the old manual-download behavior available).
// The legacy "install when I exit" promise is NOT offered (docs/03 § 7 A1–A3: dead chain, never
// ported, never recreated). Bound calls + event go through src/lib/updater.ts (second gateway).

import { useCallback, useEffect, useState } from 'react';
import { CheckCircle2, CircleAlert, Download, ExternalLink, RefreshCcw, XCircle } from 'lucide-react';
import type { UpgradeInfoDTO } from '../types/domain';
import { WindowMain } from '../types/domain';
import { api, errorMessage, runtimeSurface } from '../lib/wails';
import {
  applyUpdate,
  cancelUpdate,
  downloadUpdate,
  getUpdateStatus,
  onUpdateProgress,
} from '../lib/updater';
import type { UpdaterStatus } from '../lib/updater';
import { useUiStore } from '../stores/uiStore';
import { STATE_COLORS } from '../lib/theme';
import { SkeletonBlock, SkeletonLine, SkeletonRegion } from '../components/Skeleton';
import { t } from '../i18n/translate';

const toMB = (bytes: number): string => (bytes / (1024 * 1024)).toFixed(1);

export function UpgradeView(): JSX.Element {
  const [info, setInfo] = useState<UpgradeInfoDTO | null>(null);
  const [status, setStatus] = useState<UpdaterStatus | null>(null);
  const [checking, setChecking] = useState(true);
  // True after the FIRST GetUpdateStatus round-trip resolves or rejects — while false and
  // status is still null, the view shows skeleton blocks instead of guessing the idle branch
  // (later refresh()es never unset it, so progress-driven updates don't flash skeletons).
  const [statusSettled, setStatusSettled] = useState(false);
  const [error, setError] = useState('');
  const [ack, setAck] = useState(false);
  const [busy, setBusy] = useState(false);
  const setPage = useUiStore((s) => s.setPage);

  const refresh = useCallback((): void => {
    // The dev/mock harness has no updater bridge; the view then degrades to the old URL flow.
    getUpdateStatus()
      .then(setStatus)
      .catch(() => setStatus(null))
      .finally(() => setStatusSettled(true));
  }, []);

  const check = useCallback((): void => {
    setChecking(true);
    setError('');
    api
      .checkForUpgrade()
      .then((v) => setInfo(v))
      .catch((e: unknown) => setError(errorMessage(e)))
      .finally(() => {
        refresh();
        setChecking(false);
      });
  }, [refresh]);

  useEffect(() => {
    check();
  }, [check]);

  useEffect(
    () =>
      onUpdateProgress((st) => {
        setStatus(st);
        if (st.state !== 'downloading' && st.state !== 'verifying' && st.state !== 'swapping') {
          setBusy(false);
        }
        if (st.state === 'staged' || st.state === 'error') {
          setAck(false);
        }
      }),
    [],
  );

  const startDownload = (): void => {
    setBusy(true);
    setError('');
    downloadUpdate(true).catch((e: unknown) => {
      setError(errorMessage(e));
      setBusy(false);
      refresh();
    });
  };

  const doCancel = (): void => {
    cancelUpdate().catch(() => undefined);
  };

  const doApply = (): void => {
    setBusy(true);
    setError('');
    // Success ends this process (relaunch of the swapped binary) — nothing to await back.
    applyUpdate().catch((e: unknown) => {
      setError(errorMessage(e));
      setBusy(false);
      refresh();
    });
  };

  const state = status?.state ?? 'idle';
  const running = state === 'downloading' || state === 'verifying';
  const staged = state === 'staged' || (state === 'error' && !!status?.stagedPath);
  const swapping = state === 'swapping';
  const percent = typeof status?.percent === 'number' ? Math.min(100, Math.max(0, status.percent)) : null;
  const assetSize = typeof status?.assetSize === 'number' ? status.assetSize : 0;

  return (
    <div className="flex h-full items-center justify-center p-6">
      <div className="w-full max-w-md space-y-5 rounded-xl border border-fc-tileBorder bg-fc-background p-6 text-center shadow-kt-card">
        <h2 className="text-lg font-bold tracking-tight text-fc-text">{t('UpgradeWindowTitle')}</h2>

        {error !== '' ? (
          <div className="rounded-lg border p-3 text-xs font-medium" style={{ borderColor: STATE_COLORS.Failed.fg, background: STATE_COLORS.Failed.bg, color: STATE_COLORS.Failed.fg }}>
            {error}
          </div>
        ) : checking ? (
          // Feed probe in flight — a skeleton result card (version lines + announcement pill +
          // button bar) mirroring the loaded card's shell, distinct from the settled
          // noRelease/checkError states rendered below.
          <SkeletonRegion
            labelKey="DownloadingChangeLog"
            className="space-y-4 rounded-xl border border-fc-tileBorder bg-fc-window p-4"
          >
            <div className="grid grid-cols-2 gap-2 text-xs">
              <SkeletonLine className="h-3.5 w-28 justify-self-start" />
              <SkeletonLine className="h-3.5 w-16 justify-self-end" />
              <SkeletonLine className="h-3.5 w-24 justify-self-start" />
              <SkeletonLine className="h-3.5 w-16 justify-self-end" />
            </div>
            <SkeletonBlock className="h-7 w-full rounded-md" />
            <div className="space-y-2">
              <SkeletonLine className="mx-auto h-3 w-3/4" />
              <SkeletonLine className="mx-auto h-3.5 w-5/6" />
              <SkeletonBlock className="h-9 w-full rounded-lg" />
            </div>
          </SkeletonRegion>
        ) : info === null ? (
          status === null && !statusSettled ? (
            // First GetUpdateStatus snapshot pending (checkForUpgrade resolved with no DTO) —
            // noRelease / checkError / up-to-date are all unknowable until it lands.
            <SkeletonRegion labelKey="UpdateChecking" className="space-y-2.5 rounded-lg border border-fc-tileBorder bg-fc-window p-3">
              <SkeletonLine className="mx-auto h-3.5 w-2/3" />
              <SkeletonLine className="mx-auto h-3 w-1/2" />
            </SkeletonRegion>
          ) : status?.noRelease ? (
            <div className="flex items-start justify-center gap-2 rounded-lg border border-fc-tileBorder bg-fc-window p-3 text-xs font-medium text-fc-text">
              <CircleAlert size={16} className="mt-0.5 shrink-0" /> {t('UpdateNoRelease')}
            </div>
          ) : status?.checkError ? (
            <div className="flex items-start justify-center gap-2 rounded-lg border border-fc-tileBorder bg-fc-window p-3 text-xs font-medium text-fc-text">
              <CircleAlert size={16} className="mt-0.5 shrink-0" /> {t('UpdateCannotCheck', status.checkError)}
            </div>
          ) : (
            <div className="flex items-center justify-center gap-2 text-xs font-semibold" style={{ color: STATE_COLORS.Done.fg }}>
              <CheckCircle2 size={18} /> {t('Application')}
            </div>
          )
        ) : (
          <div className="space-y-4 rounded-xl border border-fc-tileBorder bg-fc-window p-4">
            <dl className="grid grid-cols-2 gap-2 text-xs">
              <dt className="text-left text-fc-secondary">{t('InstalledVersion')}</dt>
              <dd className="text-right font-mono font-semibold text-fc-text" dir="ltr">{info.installed}</dd>
              <dt className="text-left text-fc-secondary">{t('LatestVersion')}</dt>
              <dd className="text-right font-mono font-semibold text-fc-text" dir="ltr">{info.latest}</dd>
            </dl>
            {info.available ? (
              <>
                <p className="rounded-md bg-[#E9F3FF] px-3 py-1.5 text-xs font-semibold text-[#1B84FF] dark:bg-[#1B84FF]/15">
                  {t('UpgradeAvailable')}
                </p>

                {state === 'error' && !staged && status?.error ? (
                  <div className="rounded-lg border p-2 text-[11px] font-medium" style={{ borderColor: STATE_COLORS.Failed.fg, background: STATE_COLORS.Failed.bg, color: STATE_COLORS.Failed.fg }}>
                    {status.error}
                  </div>
                ) : null}

                {staged ? (
                  <div className="space-y-3">
                    {status?.deferred ? (
                      <div className="flex items-start justify-center gap-2 rounded-lg bg-[#FFF4D6] px-3 py-2 text-[11px] font-medium text-[#8A5A00] dark:bg-[#8A5A00]/15 dark:text-[#FFB84D]">
                        <CircleAlert size={14} className="mt-0.5 shrink-0" /> {t('UpdateDeferred')}
                      </div>
                    ) : null}
                    <p className="text-xs font-semibold text-fc-text">{t('UpdateStaged')}</p>
                    {swapping || busy ? (
                      <p className="text-xs italic text-fc-secondary">{t('UpdateSwapping')}</p>
                    ) : (
                      <button
                        type="button"
                        onClick={doApply}
                        className="inline-flex w-full items-center justify-center gap-2 rounded-lg bg-fc-main px-4 py-2 text-xs font-semibold text-white shadow-sm hover:bg-fc-mainDark"
                      >
                        <RefreshCcw size={15} /> {t('UpdateButton', info.latest)}
                      </button>
                    )}
                    <p className="text-[11px] text-fc-secondary">{t('UpdateRestartWarning', info.latest)}</p>
                  </div>
                ) : running || swapping ? (
                  <div className="space-y-2">
                    <p className="text-xs font-semibold text-fc-text">
                      {state === 'downloading'
                        ? t('UpdateDownloading')
                        : state === 'verifying'
                          ? t('UpdateVerifying')
                          : t('UpdateSwapping')}
                    </p>
                    <div className="h-2 w-full overflow-hidden rounded-full bg-fc-tileHover" role="progressbar"
                      aria-valuenow={percent ?? undefined} aria-valuemin={0} aria-valuemax={100}>
                      <div
                        className={`h-2 rounded-full bg-fc-main ${percent === null ? 'animate-pulse' : ''}`}
                        style={{ width: percent === null ? '100%' : `${percent}%` }}
                      />
                    </div>
                    {state === 'downloading' && status && status.bytesTotal > 0 ? (
                      <p className="text-[11px] text-fc-secondary" dir="ltr">
                        {t('UpdateBytes', toMB(status.bytesDone), toMB(status.bytesTotal))}
                      </p>
                    ) : null}
                    {state === 'downloading' ? (
                      <button
                        type="button"
                        onClick={doCancel}
                        className="inline-flex items-center gap-1.5 rounded-lg border border-fc-controlBorder bg-fc-button px-3 py-1.5 text-[11px] font-semibold text-fc-text hover:bg-fc-tileHover"
                      >
                        <XCircle size={13} /> {t('UpdateCancel')}
                      </button>
                    ) : null}
                  </div>
                ) : status === null && !statusSettled ? (
                  // Status snapshot still pending — the checksum note / ack checkbox / sized
                  // download button all depend on it; skeleton the button bar instead of
                  // rendering "Download update (? MB)" from guessed defaults.
                  <SkeletonRegion labelKey="UpdateChecking" className="space-y-2.5">
                    <SkeletonLine className="mx-auto h-3 w-3/4" />
                    <SkeletonLine className="mx-auto h-3.5 w-5/6" />
                    <SkeletonBlock className="h-9 w-full rounded-lg" />
                  </SkeletonRegion>
                ) : (
                  <div className="space-y-2">
                    <p className="text-[11px] text-fc-secondary">
                      {status?.hasChecksum
                        ? t('UpdateChecksumOk', status.checksumSource ?? '')
                        : t('UpdateNoChecksum')}
                    </p>
                    <label className="flex cursor-pointer items-start justify-center gap-2 text-[11px] font-medium text-fc-text">
                      <input type="checkbox" className="mt-0.5" checked={ack} onChange={(e) => setAck(e.target.checked)} />
                      {t('UpdateConfirmAck')}
                    </label>
                    <button
                      type="button"
                      disabled={!ack || busy}
                      onClick={startDownload}
                      className="inline-flex w-full items-center justify-center gap-2 rounded-lg bg-fc-main px-4 py-2 text-xs font-semibold text-white shadow-sm hover:bg-fc-mainDark disabled:cursor-not-allowed disabled:opacity-50"
                    >
                      <Download size={15} />{' '}
                      {assetSize > 0 ? t('UpdateDownloadButton', toMB(assetSize)) : t('UpdateDownloadButton', '?')}
                    </button>
                  </div>
                )}

                <button
                  type="button"
                  onClick={() => runtimeSurface.browserOpenURL(info.url)}
                  className="inline-flex items-center gap-1.5 text-[11px] font-semibold text-[#1B84FF] hover:underline"
                >
                  <ExternalLink size={12} /> {t('UpdateOpenReleasePage')}
                </button>
              </>
            ) : (
              <p className="inline-flex items-center gap-1.5 rounded-md bg-[#DFFFEA] px-3 py-1.5 text-xs font-semibold text-[#17C653] dark:bg-[#17C653]/15">
                <CheckCircle2 size={15} /> {t('UpToDate', info.installed)}
              </p>
            )}
          </div>
        )}

        <div className="flex justify-center gap-2">
          <button
            type="button"
            onClick={check}
            className="inline-flex items-center gap-1.5 rounded-lg border border-fc-controlBorder bg-fc-button px-3.5 py-2 text-xs font-semibold text-fc-text hover:bg-fc-tileHover"
          >
            <RefreshCcw size={13} /> {t('CheckForUpdates')}
          </button>
          <button
            type="button"
            onClick={() => {
              api.showWindow(WindowMain).catch(() => undefined);
              setPage(WindowMain);
            }}
            className="rounded-lg border border-fc-controlBorder bg-fc-button px-4 py-2 text-xs font-semibold text-fc-text hover:bg-fc-tileHover"
          >
            {t('Ok')}
          </button>
        </div>
      </div>
    </div>
  );
}
