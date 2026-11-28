// i18n provider — docs/00 § 9 + docs/03 § 5/§ 6.7.
//
// Keyed by the 154 legacy resx names (src/i18n/catalog.ts, generated). EN always resolves (the
// canonical catalog ships inside the bundle). Non-English dictionaries are loaded at runtime as
// JSON catalogs from /locales/<code>.json — files Worker C embeds in assets/i18n; a tiny Vite
// plugin (vite.config.ts, per docs/00 § 1 "imported from assets/i18n via Vite") copies them next
// to the built app and serves them in dev. Missing locale files fall back to EN verbatim.
// Language persistence: localStorage `fc.language` mirror + the authoritative
// SettingsDTO.applicationLanguageName via SetLocale / settings:changed (docs/00 § 9).
//
// `enumDisplayName` below is the single place reproducing ObjectToLocalizedString's
// "{TypeName}{Value}Name" (spaces stripped) lookup convention (docs/03 § 6.7).

import { create } from 'zustand';
import type { I18nKey } from './catalog';
import { EN_VALUES, I18N_KEYS } from './catalog';
import { UI_STRINGS, type UiStringKey } from './uiCatalog';
import { LOCALES } from '../types/domain';

const KEY_SET: ReadonlySet<string> = new Set<string>(I18N_KEYS);

export function isI18nKey(candidate: string): candidate is I18nKey {
  return KEY_SET.has(candidate);
}

type Dictionary = Partial<Record<I18nKey, string>>;

interface I18nState {
  language: string;
  dictionaries: Record<string, Dictionary>;
  setLanguage: (code: string) => void;
  mergeDictionary: (code: string, entries: Record<string, string>) => void;
}

export const useI18nStore = create<I18nState>((set, get) => ({
  language: 'en',
  dictionaries: {},
  setLanguage: (code) => set({ language: code }),
  mergeDictionary: (code, entries) => {
    const dict: Dictionary = {};
    for (const key of I18N_KEYS) {
      const value = entries[key];
      if (typeof value === 'string') {
        dict[key] = value;
      }
    }
    set({ dictionaries: { ...get().dictionaries, [code]: dict } });
  },
}));

/**
 * Translate a catalog key with positional {0}/{1} placeholders (the resx convention is kept
 * verbatim, docs/00 § 9). Resolution order: active locale dict → EN catalog → the key itself.
 */
export function t(key: I18nKey | UiStringKey, ...args: (string | number)[]): string {
  const { language, dictionaries } = useI18nStore.getState();
  const raw = isI18nKey(key)
    ? dictionaries[language]?.[key] ?? EN_VALUES[key]
    : UI_STRINGS[key]?.[language === 'th' ? 'th' : 'en'];
  if (raw === undefined) {
    return key;
  }
  let out = raw;
  for (let i = 0; i < args.length; i++) {
    out = out.split(`{${i}}`).join(String(args[i]));
  }
  return out;
}

/**
 * ObjectToLocalizedString parity (legacy ValueConverters/Generic/ObjectToLocalizedString.cs:18-30):
 * resource key = `{typeName}{value-without-spaces}Name`; a missing resource renders the key.
 */
export function enumDisplayName(typeName: string, value: string): string {
  const key = `${typeName}${value.split(' ').join('')}Name`;
  return isI18nKey(key) ? t(key) : key;
}

// ---------------------------------------------------------------------------
// Locale loading
// ---------------------------------------------------------------------------

const loadedLocales = new Set<string>(['en']);

/** Fetch one assets/i18n catalog (served from /locales/ by the Vite plugin) into the store. */
export async function loadLocale(code: string): Promise<void> {
  if (loadedLocales.has(code)) {
    return;
  }
  loadedLocales.add(code); // one attempt per session, even on failure (EN fallback keeps working)
  try {
    const url = new URL(`locales/${encodeURIComponent(code)}.json`, document.baseURI);
    const response = await fetch(url.toString());
    if (!response.ok) {
      return;
    }
    const body: unknown = await response.json();
    if (typeof body !== 'object' || body === null) {
      return;
    }
    useI18nStore.getState().mergeDictionary(code, body as Record<string, string>);
  } catch {
    // EN fallback is intentional for missing/broken catalogs (assets/i18n is owned by Worker C).
  }
}

export async function ensureLocalesLoaded(codes: readonly string[]): Promise<void> {
  await Promise.all(codes.map((c) => loadLocale(c)));
}

// ---------------------------------------------------------------------------
// Language persistence mirror (authoritative copy lives in Settings.ApplicationLanguageName)
// ---------------------------------------------------------------------------

const LANGUAGE_STORAGE_KEY = 'fc.language';

export function readStoredLanguage(): string | null {
  try {
    return window.localStorage.getItem(LANGUAGE_STORAGE_KEY);
  } catch {
    return null;
  }
}

export function rememberLanguage(code: string): void {
  try {
    window.localStorage.setItem(LANGUAGE_STORAGE_KEY, code);
  } catch {
    // WebView2 storage unavailable — the settings document remains the source of truth.
  }
}

/** Validate against the frozen 27-locale list; anything unknown falls back to `en`. */
export function resolveLanguageCode(candidate: string | null | undefined): string {
  if (candidate !== null && candidate !== undefined && LOCALES.includes(candidate)) {
    return candidate;
  }
  return 'en';
}

/**
 * Language display name — CultureInfoToStringConverter parity (NativeName, first letter
 * capitalized, fallback = code) without shipping 27 culture tables: Intl.DisplayNames resolves
 * in-locale names inside WebView2.
 */
export function localeDisplayName(code: string): string {
  try {
    const names = new Intl.DisplayNames([code], { type: 'language' });
    const native = names.of(code.split('-')[0] ?? code);
    if (typeof native === 'string' && native.length > 0) {
      return native.charAt(0).toLocaleUpperCase(code) + native.slice(1);
    }
  } catch {
    // fall through to the raw code
  }
  return code;
}
