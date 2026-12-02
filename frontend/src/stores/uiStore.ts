// Shell/UI state: current page (app:navigate target), theme, auto-exit countdown, drop feedback,
// boot errors, and the preset the drop-zone enqueues with.

import { create } from 'zustand';
import type { CountdownEvent, WindowName } from '../types/domain';
import { WindowMain } from '../types/domain';
import type { I18nKey } from '../i18n/catalog';
import type { UiStringKey } from '../i18n/uiCatalog';

export type ThemeMode = 'light' | 'dark';

const THEME_STORAGE_KEY = 'fc.theme';
const DROP_PRESET_STORAGE_KEY = 'fc.dropPreset';

export interface AutoExitState {
  active: boolean;
  remainingSeconds: number;
  text: string;
}

interface UiState {
  page: WindowName;
  setPage: (page: WindowName) => void;
  theme: ThemeMode;
  toggleTheme: () => void;
  autoExit: AutoExitState;
  applyCountdown: (event: CountdownEvent) => void;
  clearCountdown: () => void;
  /** true while a file drag hovers the window (drop-zone chrome). */
  dragHover: boolean;
  setDragHover: (hover: boolean) => void;
  /** Last drop/enqueue status line (i18n key + optional raw detail). */
  dropStatus: { key: I18nKey | UiStringKey; detail: string } | null;
  setDropStatus: (status: { key: I18nKey | UiStringKey; detail: string } | null) => void;
  dropPresetFullName: string;
  setDropPreset: (fullName: string) => void;
  bootError: string | null;
  setBootError: (message: string | null) => void;
}

function initialTheme(): ThemeMode {
  try {
    return window.localStorage.getItem(THEME_STORAGE_KEY) === 'dark' ? 'dark' : 'light';
  } catch {
    return 'light';
  }
}

function initialDropPreset(): string {
  try {
    return window.localStorage.getItem(DROP_PRESET_STORAGE_KEY) ?? '';
  } catch {
    return '';
  }
}

export const useUiStore = create<UiState>((set, get) => ({
  page: WindowMain,
  setPage: (page) => set({ page }),
  theme: initialTheme(),
  toggleTheme: () => {
    const next: ThemeMode = get().theme === 'dark' ? 'light' : 'dark';
    try {
      window.localStorage.setItem(THEME_STORAGE_KEY, next);
    } catch {
      // storage unavailable — session-only theme
    }
    set({ theme: next });
  },
  autoExit: { active: false, remainingSeconds: 0, text: '' },
  applyCountdown: (event) => {
    if (event.cancelled || Number.isNaN(event.remainingSeconds)) {
      // NaN == the legacy float.NaN "user cancelled" sentinel (docs/03 § 2.7/§ 2.8).
      set({ autoExit: { active: false, remainingSeconds: 0, text: '' } });
      return;
    }
    set({
      autoExit: {
        active: event.remainingSeconds > 0,
        remainingSeconds: event.remainingSeconds,
        text: event.text,
      },
    });
  },
  clearCountdown: () => set({ autoExit: { active: false, remainingSeconds: 0, text: '' } }),
  dragHover: false,
  setDragHover: (hover) => set({ dragHover: hover }),
  dropStatus: null,
  setDropStatus: (status) => set({ dropStatus: status }),
  dropPresetFullName: initialDropPreset(),
  setDropPreset: (fullName) => {
    try {
      window.localStorage.setItem(DROP_PRESET_STORAGE_KEY, fullName);
    } catch {
      // session-only
    }
    set({ dropPresetFullName: fullName });
  },
  bootError: null,
  setBootError: (message) => set({ bootError: message }),
}));
