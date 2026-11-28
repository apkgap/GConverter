// HelpView — Metronic onboarding & quick-start guide cards.

import { MousePointerClick, Settings, Terminal } from 'lucide-react';
import logoUrl from '../assets/logo.png';
import { useUiStore } from '../stores/uiStore';
import { api } from '../lib/wails';
import { t } from '../i18n/translate';
import { WindowMain, WindowSettings } from '../types/domain';

export function HelpView(): JSX.Element {
  const setPage = useUiStore((s) => s.setPage);

  const close = (): void => {
    api.showWindow(WindowMain).catch(() => undefined);
    setPage(WindowMain);
  };

  return (
    <div className="fc-scroll h-full overflow-y-auto p-6">
      <div className="mx-auto max-w-3xl space-y-5">
        {/* Hero Banner Card */}
        <div className="rounded-xl border border-fc-tileBorder bg-fc-background p-6 shadow-kt-card">
          <div className="flex items-start gap-4">
            <div className="flex h-14 w-14 shrink-0 items-center justify-center rounded-2xl border border-fc-tileBorder bg-white p-2 shadow-kt-sm">
              <img src={logoUrl} alt="GConverter" className="h-full w-full object-contain" />
            </div>
            <div className="min-w-0 space-y-1.5">
              <h2 className="text-lg font-bold tracking-tight text-fc-text">{t('FileConverterStartHelp1')}</h2>
              <p className="text-xs leading-relaxed text-fc-secondary">{t('FileConverterStartHelp2')}</p>
              <p className="text-xs leading-relaxed text-fc-secondary">{t('FileConverterStartHelp3')}</p>
            </div>
          </div>
        </div>

        {/* 3 Metronic Feature Cards */}
        <div className="grid grid-cols-1 gap-4 md:grid-cols-3">
          <div className="rounded-xl border border-fc-tileBorder bg-fc-background p-5 shadow-kt-card">
            <div className="flex h-10 w-10 items-center justify-center rounded-lg bg-[#E9F3FF] text-[#1B84FF] dark:bg-[#1B84FF]/15">
              <MousePointerClick size={20} />
            </div>
            <h3 className="mt-3 text-sm font-semibold text-fc-text">{t('WindowsContextMenu')}</h3>
            <p className="mt-1.5 text-xs leading-relaxed text-fc-secondary">{t('FileConverterStartHelp2')}</p>
          </div>

          <div className="rounded-xl border border-fc-tileBorder bg-fc-background p-5 shadow-kt-card">
            <div className="flex h-10 w-10 items-center justify-center rounded-lg bg-[#DFFFEA] text-[#17C653] dark:bg-[#17C653]/15">
              <Terminal size={20} />
            </div>
            <h3 className="mt-3 text-sm font-semibold text-fc-text">{t('CLIAutomation')}</h3>
            <div className="mt-2 rounded-lg bg-[#0D0E12] p-2.5 font-mono text-[10px] leading-relaxed text-[#C4CADA]" dir="ltr">
              gconverter.exe --conversion-preset "To Webp" --input-files list.txt
            </div>
          </div>

          <div className="rounded-xl border border-fc-tileBorder bg-fc-background p-5 shadow-kt-card">
            <div className="flex h-10 w-10 items-center justify-center rounded-lg bg-[#FFF8DD] text-[#F6C000] dark:bg-[#F6C000]/15">
              <Settings size={20} />
            </div>
            <h3 className="mt-3 text-sm font-semibold text-fc-text">{t('Settings')}</h3>
            <p className="mt-1.5 text-xs leading-relaxed text-fc-secondary">
              {t('CustomizePresetsHelp')}
            </p>
          </div>
        </div>

        <div className="flex justify-end gap-2.5">
          <button
            type="button"
            onClick={() => setPage(WindowSettings)}
            className="inline-flex items-center gap-1.5 rounded-lg bg-fc-main px-4 py-2 text-xs font-semibold text-white shadow-sm transition-colors hover:bg-fc-mainDark"
          >
            <Settings size={14} />
            {t('Settings')}
          </button>
          <button
            type="button"
            onClick={close}
            className="rounded-lg border border-fc-controlBorder bg-fc-background px-4 py-2 text-xs font-semibold text-fc-text transition-colors hover:bg-fc-tileHover"
          >
            {t('Ok')}
          </button>
        </div>
      </div>
    </div>
  );
}
