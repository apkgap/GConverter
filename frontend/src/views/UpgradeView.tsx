// UpgradeView — the FIXED upgrade chain (docs/00 § 13: version probe + "update exists" UI + open
// release URL; the legacy broken install-on-exit chain is NOT ported, and the dead
// "Install when I exit GConverter" promise is replaced by an honest Open-download action).
// Data comes from the bound CheckForUpgrade method (never blocks startup) rendering UpgradeInfoDTO
// { latest, installed, available, url }. The banner/label strings are the frozen catalog keys.

import { useEffect, useState } from 'react';
import { CheckCircle2, Download, RefreshCcw } from 'lucide-react';
import type { UpgradeInfoDTO } from '../types/domain';
import { WindowMain } from '../types/domain';
import { api, errorMessage } from '../lib/wails';
import { runtimeSurface } from '../lib/wails';
import { useUiStore } from '../stores/uiStore';
import { STATE_COLORS } from '../lib/theme';
import { t } from '../i18n/translate';

export function UpgradeView(): JSX.Element {
  const [info, setInfo] = useState<UpgradeInfoDTO | null>(null);
  const [checking, setChecking] = useState(true);
  const [error, setError] = useState('');
  const setPage = useUiStore((s) => s.setPage);

  const check = (): void => {
    setChecking(true);
    setError('');
    api
      .checkForUpgrade()
      .then((v) => setInfo(v))
      .catch((e: unknown) => setError(errorMessage(e)))
      .finally(() => setChecking(false));
  };

  useEffect(() => {
    check();
  }, []);

  return (
    <div className="flex h-full items-center justify-center p-6">
      <div className="w-full max-w-md space-y-5 rounded-xl border border-fc-tileBorder bg-fc-background p-6 text-center shadow-kt-card">
        <h2 className="text-lg font-bold tracking-tight text-fc-text">{t('UpgradeWindowTitle')}</h2>

        {error !== '' ? (
          <div className="rounded-lg border p-3 text-xs font-medium" style={{ borderColor: STATE_COLORS.Failed.fg, background: STATE_COLORS.Failed.bg, color: STATE_COLORS.Failed.fg }}>
            {error}
          </div>
        ) : checking ? (
          <div className="text-xs italic text-fc-secondary">{t('DownloadingChangeLog')}</div>
        ) : info === null ? (
          <div className="flex items-center justify-center gap-2 text-xs font-semibold" style={{ color: STATE_COLORS.Done.fg }}>
            <CheckCircle2 size={18} /> {t('Application')}
          </div>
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
                <button
                  type="button"
                  onClick={() => runtimeSurface.browserOpenURL(info.url)}
                  className="inline-flex w-full items-center justify-center gap-2 rounded-lg bg-fc-main px-4 py-2 text-xs font-semibold text-white shadow-sm hover:bg-fc-mainDark"
                >
                  <Download size={15} /> {t('DownloadAndInstallButtonTitle')}
                </button>
                <p className="text-[11px] text-fc-secondary">{t('DownloadAndInstallButtonDescription')}</p>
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
