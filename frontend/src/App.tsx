import { useEffect, useRef, useState } from 'react';
import {
  FolderCog,
  HelpCircle,
  Layers,
  Moon,
  PackageOpen,
  ScrollText,
  Sun,
  UploadCloud,
  XOctagon,
} from 'lucide-react';
import logoUrl from './assets/logo.png';
import { getMiddlewareStatus } from './lib/middleware';
import { api, errorMessage, events, getActivePage, mockMode, NO_BRIDGE_MESSAGE, pickConversionFiles, runtimeSurface } from './lib/wails';
import { useQueueStore } from './stores/queueStore';
import { useDiagnosticsStore } from './stores/diagnosticsStore';
import { useSettingsStore } from './stores/settingsStore';
import { useUiStore } from './stores/uiStore';
import { ensureLocalesLoaded, rememberLanguage, resolveLanguageCode, t, useI18nStore } from './i18n/translate';
import { AutoExitBanner, requestCancelAutoExit } from './components/AutoExitBanner';
import { SkeletonCircle, SkeletonLine, SkeletonRegion } from './components/Skeleton';
import { QueueView } from './views/QueueView';
import { SettingsView } from './views/SettingsView';
import { DiagnosticsView } from './views/DiagnosticsView';
import { HelpView } from './views/HelpView';
import { UpgradeView } from './views/UpgradeView';
import { WindowDiagnostics, WindowHelp, WindowMain, WindowSettings, WindowUpgrade, type WindowName } from './types/domain';
import type { AppInfoDTO } from './types/domain';
import type { I18nKey } from './i18n/catalog';
import type { UiStringKey } from './i18n/uiCatalog';

interface NavEntry {
  page: WindowName;
  label: I18nKey | UiStringKey;
  section: 'workspace' | 'system';
  icon: JSX.Element;
}

const NAV_ITEMS: readonly NavEntry[] = [
  { page: WindowMain, label: 'ConversionQueueTitle', section: 'workspace', icon: <Layers size={16} /> },
  { page: WindowSettings, label: 'PresetsAndSettings', section: 'workspace', icon: <FolderCog size={16} /> },
  { page: WindowDiagnostics, label: 'Diagnostics', section: 'workspace', icon: <ScrollText size={16} /> },
  { page: WindowHelp, label: 'QuickGuide', section: 'system', icon: <HelpCircle size={16} /> },
  { page: WindowUpgrade, label: 'UpgradeWindowTitle', section: 'system', icon: <PackageOpen size={16} /> },
];

interface FileWithPath extends File {
  path?: string;
}

export default function App(): JSX.Element {
  const language = useI18nStore((s) => s.language);
  useI18nStore((s) => s.dictionaries[s.language]);
  const page = useUiStore((s) => s.page);
  const setPage = useUiStore((s) => s.setPage);
  const theme = useUiStore((s) => s.theme);
  const toggleTheme = useUiStore((s) => s.toggleTheme);
  const bootError = useUiStore((s) => s.bootError);
  const setBootError = useUiStore((s) => s.setBootError);
  const autoExitActive = useUiStore((s) => s.autoExit.active);
  const dragHover = useUiStore((s) => s.dragHover);
  const dropStatus = useUiStore((s) => s.dropStatus);
  const setDropStatus = useUiStore((s) => s.setDropStatus);
  const [booted, setBooted] = useState(false);
  // Identity chip (header, right side). GetAppInfo is a cheap local struct — no network — but on
  // slow cold starts (WebView2 init) it still lands after first paint, so the chip renders a
  // matching skeleton until it does.
  const [appInfo, setAppInfo] = useState<AppInfoDTO | null>(null);
  const dragCounter = useRef(0);

  useEffect(() => {
    let alive = true;
    api
      .getAppInfo()
      .then((info) => {
        if (alive) {
          setAppInfo(info);
        }
      })
      .catch(() => undefined); // boot error surfaces via the main hydration path — chip just hides
    return () => {
      alive = false;
    };
  }, []);

  const diagErrors = useDiagnosticsStore((s) => s.rows.filter((r) => r.level === 'error').length);
  const applyBatch = useQueueStore((s) => s.applyBatch);
  const applySummary = useQueueStore((s) => s.applySummary);
  const replaceJobs = useQueueStore((s) => s.replaceAll);
  const addEntry = useDiagnosticsStore((s) => s.addEntry);
  const applyExternalSettings = useSettingsStore((s) => s.applyExternal);
  const applyCountdown = useUiStore((s) => s.applyCountdown);

  useEffect(() => {
    let alive = true;
    (async () => {
      try {
        const jobs = await api.getJobs();
        if (alive) {
          replaceJobs(jobs);
        }
        const settings = await api.getSettings();
        if (!alive) {
          return;
        }
        applyExternalSettings(settings);
        const stored = readLocalLanguage();
        const language = resolveLanguageCode(
          settings.applicationLanguageName !== '' ? settings.applicationLanguageName : stored,
        );
        useI18nStore.getState().setLanguage(language);
        const locales = await api.getLocales().catch(() => [] as string[]);
        if (!alive) {
          return;
        }
        await ensureLocalesLoaded([...new Set([...locales, language, 'en'])]);
        setBooted(true);
        if (settings.checkUpgradeAtStartup) {
          api
            .checkForUpgrade()
            .then((u) => {
              if (u !== null && u.available) {
                setPage(WindowUpgrade);
              }
            })
            .catch(() => undefined);
        }
      } catch (e) {
        if (alive) {
          setBootError(errorMessage(e));
          setBooted(true);
        }
      }
    })();
    return () => {
      alive = false;
    };
  }, [replaceJobs, setPage, setBootError]);

  useEffect(() => {
    let restoreInitialPage = true;
    const offs: (() => void)[] = [
      events.onJobsBatchUpdated(applyBatch),
      events.onQueueSummary(applySummary),
      events.onJobsCompleted((payload) => {
        applySummary({ ...useQueueStore.getState().summary, allSucceed: payload.allSucceed });
      }),
      events.onAutoExitCountdown(applyCountdown),
      events.onAppNavigate((ev) => {
        restoreInitialPage = false;
        setPage(ev.window);
      }),
      events.onDiagnosticsEntry(addEntry),
      events.onSettingsChanged((dto) => {
        applyExternalSettings(dto);
        const language = resolveLanguageCode(dto.applicationLanguageName);
        useI18nStore.getState().setLanguage(language);
        rememberLanguage(language);
        void ensureLocalesLoaded([language]);
      }),
    ];
    void getActivePage()
      .then((page) => {
        if (restoreInitialPage && page !== null) setPage(page);
      })
      .catch((error: unknown) => console.warn(errorMessage(error)));
    return () => {
      restoreInitialPage = false;
      for (const off of offs) {
        off();
      }
    };
  }, [applyBatch, applySummary, applyCountdown, setPage, addEntry, applyExternalSettings]);

  useEffect(() => {
    if (!autoExitActive) {
      return;
    }
    const cancel = (): void => requestCancelAutoExit();
    window.addEventListener('pointerdown', cancel);
    window.addEventListener('wheel', cancel, { passive: true });
    window.addEventListener('keydown', cancel);
    return () => {
      window.removeEventListener('pointerdown', cancel);
      window.removeEventListener('wheel', cancel);
      window.removeEventListener('keydown', cancel);
    };
  }, [autoExitActive]);

  const [pickingFiles, setPickingFiles] = useState(false);

  const enqueuePaths = (paths: string[], overridePreset?: string): void => {
    const presets = useSettingsStore.getState().baseline?.presets ?? [];
    const preferred = useUiStore.getState().dropPresetFullName;
    const preset = overridePreset ?? presets.find((item) => item.fullName === preferred)?.fullName ?? presets[0]?.fullName;
    if (!preset) {
      setDropStatus({ key: 'NoPresetSelected', detail: '' });
      return;
    }
    api
      .enqueueFiles(preset, paths)
      .then((ids) => {
        setPage(WindowMain);
        setDropStatus({ key: 'ConversionStateInQueue', detail: `${ids.length}` });
      })
      .catch((e: unknown) => setDropStatus({ key: 'Error' satisfies I18nKey, detail: errorMessage(e) }));
  };

  useEffect(() => {
    if (!runtimeSurface.canResolveFilePaths()) {
      return () => undefined;
    }
    runtimeSurface.onFileDrop((_x, _y, paths) => {
      if (paths.length > 0) {
        enqueuePaths(paths);
      }
    }, true);
    return () => runtimeSurface.onFileDropOff();
    // eslint-disable-next-line react-hooks/exhaustive-deps -- enqueuePaths reads fresh store state
  }, []);

  useEffect(() => {
    document.documentElement.classList.toggle('dark', theme === 'dark');
    document.documentElement.dir = 'ltr';
  }, [theme]);

  useEffect(() => {
    document.documentElement.lang = language;
  }, [language]);

  const domDrop = (e: React.DragEvent<HTMLDivElement>): void => {
    e.preventDefault();
    dragCounter.current = 0;
    useUiStore.getState().setDragHover(false);
    const files = Array.from(e.dataTransfer.files);
    const resolved: string[] = [];
    for (const file of files) {
      const withPath = file as FileWithPath;
      if (typeof withPath.path === 'string' && withPath.path !== '') {
        resolved.push(withPath.path);
      }
    }
    if (resolved.length > 0) {
      enqueuePaths(resolved);
    } else if (files.length > 0) {
      setDropStatus({
        key: 'Error',
        detail: t('DropPathsUnavailable', files.length),
      });
    }
  };

  const navigateTo = (target: WindowName): void => {
    setPage(target);
    api.showWindow(target).catch((e: unknown) => setBootError(errorMessage(e)));
  };

  const addFiles = async (compressPDF = false): Promise<void> => {
    if (pickingFiles) return;
    setPickingFiles(true);
    try {
      if (compressPDF) {
        const status = (await getMiddlewareStatus()).find((item) => item.name === 'ghostscript');
        if (status?.state !== 'found') {
          setDropStatus({ key: 'PDFNeedsGhostscript', detail: '' });
          runtimeSurface.browserOpenURL('https://www.ghostscript.com/releases/gsdnld.html');
          return;
        }
      }
      const paths = await pickConversionFiles(t(compressPDF ? 'CompressPDF' : 'FilePickerTitle'), compressPDF);
      if (paths.length > 0) enqueuePaths(paths, compressPDF ? '@gconverter/compress-pdf' : undefined);
    } catch (e: unknown) {
      setBootError(errorMessage(e));
    } finally {
      setPickingFiles(false);
    }
  };

  const view =
    page === WindowSettings ? <SettingsView />
      : page === WindowDiagnostics ? <DiagnosticsView />
        : page === WindowHelp ? <HelpView />
          : page === WindowUpgrade ? <UpgradeView />
            : <QueueView onAddFiles={addFiles} pickingFiles={pickingFiles || mockMode || !booted} />;

  return (
    <div
      dir="ltr"
      className="relative flex h-screen overflow-hidden bg-fc-window text-fc-text"
      onDragEnter={(e) => {
        e.preventDefault();
        dragCounter.current += 1;
        useUiStore.getState().setDragHover(true);
      }}
      onDragOver={(e) => e.preventDefault()}
      onDragLeave={() => {
        dragCounter.current = Math.max(0, dragCounter.current - 1);
        if (dragCounter.current === 0) {
          useUiStore.getState().setDragHover(false);
        }
      }}
      onDrop={domDrop}
    >
      {/* Metronic Demo 1 Fixed Dark Sidebar */}
      <aside className="flex w-14 shrink-0 select-none flex-col border-r border-fc-controlBorder bg-fc-background md:w-[196px]">
        <div className="flex h-12 items-center justify-center gap-2 border-b border-fc-tileBorder md:justify-start md:px-4">
          <img src={logoUrl} alt="" className="h-6 w-6 object-contain" />
          <span className="sr-only text-sm font-semibold md:not-sr-only">GConverter</span>
        </div>

        <nav aria-label={t('MainNavigation')} className="fc-scroll flex-1 space-y-4 overflow-y-auto px-2 py-3">
          {(['workspace', 'system'] as const).map((section) => (
            <div key={section}>
              <p className="hidden px-2 pb-1.5 text-[11px] font-medium text-fc-secondary md:block">
                {t(section === 'workspace' ? 'Workspace' : 'System')}
              </p>
              <div className="space-y-1">
                {NAV_ITEMS.filter((item) => item.section === section).map((item) => {
                  const active = page === item.page;
                  return (
                    <button
                      key={item.page}
                      type="button"
                      title={t(item.label)}
                      aria-current={active ? 'page' : undefined}
                      onClick={() => navigateTo(item.page)}
                      className={`flex h-9 w-full items-center justify-center gap-2 rounded-md px-2 text-[13px] font-medium md:justify-start ${
                        active
                          ? 'bg-fc-mainLighter text-blue-700 dark:text-blue-300'
                          : 'text-fc-secondary hover:bg-fc-tileHover hover:text-fc-text'
                      }`}
                    >
                      <span className="shrink-0" aria-hidden="true">{item.icon}</span>
                      <span className="sr-only min-w-0 flex-1 truncate text-left md:not-sr-only">{t(item.label)}</span>
                      {item.page === WindowDiagnostics && diagErrors > 0 && (
                        <span className="hidden text-[11px] font-semibold tabular-nums text-fc-error md:inline">{diagErrors}</span>
                      )}
                    </button>
                  );
                })}
              </div>
            </div>
          ))}
        </nav>

        <div className="border-t border-fc-tileBorder p-2">
          <button
            type="button"
            onClick={toggleTheme}
            title={t(theme === 'dark' ? 'LightMode' : 'DarkMode')}
            className="flex h-9 w-full items-center justify-center gap-2 rounded-md px-2 text-xs font-medium text-fc-secondary hover:bg-fc-tileHover hover:text-fc-text md:justify-start"
          >
            {theme === 'dark' ? <Sun size={15} aria-hidden="true" /> : <Moon size={15} aria-hidden="true" />}
            <span className="sr-only md:not-sr-only">{t(theme === 'dark' ? 'LightMode' : 'DarkMode')}</span>
          </button>
        </div>
      </aside>

      <div className="flex min-w-0 flex-1 flex-col">
        <header className="flex h-12 shrink-0 items-center gap-3 border-b border-fc-controlBorder bg-fc-background px-3 lg:px-5">
          <h1 className="min-w-0 truncate text-base font-semibold text-fc-text">{t(NAV_ITEMS.find((item) => item.page === page)?.label ?? 'ConversionQueueTitle')}</h1>
          {appInfo === null ? (
            <SkeletonRegion
              labelKey="LoadingAppInfo"
              className="ml-auto hidden shrink-0 items-center gap-1.5 rounded-md bg-fc-tileHover/70 px-2.5 py-1 md:flex"
            >
              <SkeletonCircle size={12} />
              <SkeletonLine className="h-2.5 w-24" />
            </SkeletonRegion>
          ) : (
            <span
              className="ml-auto hidden h-[26px] shrink-0 items-center gap-1.5 rounded-md bg-fc-tileHover/70 px-2.5 text-[11px] font-medium tabular-nums text-fc-secondary md:flex"
              dir="ltr"
              title={`${t('AppVersionChip')} — ${appInfo.platform}`}
            >
              <span aria-hidden="true" className="h-1.5 w-1.5 shrink-0 rounded-full bg-fc-main" />
              GConverter v{appInfo.version}
            </span>
          )}
        </header>

        <AutoExitBanner />

        {mockMode && (
          <div className="border-b border-dashed border-fc-accent/40 bg-fc-errorBg px-6 py-1.5 text-[11px] font-semibold text-fc-accent">
            TEST-ONLY mockMode (?fcmock) — fixtures, not the desktop backend
          </div>
        )}

        {bootError !== null && (
          <div className="mx-6 mt-3 flex items-center gap-2 rounded-lg border border-fc-error/30 bg-fc-errorBg px-3.5 py-2 text-xs font-medium text-fc-error">
            <XOctagon size={15} className="shrink-0" />
            <span className="min-w-0 flex-1 break-words">{bootError}</span>
            <button type="button" onClick={() => setBootError(null)} aria-label={t('Dismiss')} className="shrink-0 rounded px-1.5 font-bold hover:bg-fc-error/10">
              ×
            </button>
          </div>
        )}

        {!booted && !mockMode && bootError !== null && (
          <div className="mx-6 mt-3 rounded-xl border border-fc-controlBorder bg-fc-background p-4 text-xs text-fc-secondary shadow-kt-card">
            {NO_BRIDGE_MESSAGE}
          </div>
        )}

        <main className="min-h-0 flex-1 overflow-hidden">{view}</main>

        {dropStatus !== null && (
          <div
            className="flex items-center justify-between border-t border-fc-main/20 bg-fc-mainLighter px-6 py-2 text-xs font-medium text-fc-main"
            dir="ltr"
          >
            <span>
              {t(dropStatus.key)} {dropStatus.detail}
            </span>
            <button
              type="button"
              className="ml-3 rounded px-1.5 py-0.5 font-bold hover:bg-fc-main/10"
              onClick={() => setDropStatus(null)}
              aria-label={t('Dismiss')}
            >
              ×
            </button>
          </div>
        )}
      </div>

      {/* Metronic Drag-and-Drop Overlay */}
      {dragHover && (
        <div className="pointer-events-none absolute inset-0 z-50 flex items-center justify-center bg-[#0D0E12]/55 backdrop-blur-[2px]">
          <div className="flex flex-col items-center gap-3 rounded-2xl border-2 border-dashed border-[#1B84FF] bg-fc-background px-10 py-8 shadow-xl">
            <div className="flex h-12 w-12 items-center justify-center rounded-xl bg-[#E9F3FF] text-[#1B84FF] dark:bg-[#1B84FF]/15">
              <UploadCloud size={26} />
            </div>
            <div className="text-sm font-semibold text-fc-text">{t('FileConverterStartHelp1')}</div>
            <div className="text-xs text-fc-secondary">{t('ReleaseFiles')}</div>
          </div>
        </div>
      )}
    </div>
  );
}

function readLocalLanguage(): string | null {
  try {
    return window.localStorage.getItem('fc.language');
  } catch {
    return null;
  }
}
