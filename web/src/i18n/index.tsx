// Locale state and string lookup.
//
// The provider owns the active locale, persists it, keeps <html lang> in sync
// (so screen readers and hyphenation follow) and tells the API client which
// Accept-Language to send. Looking up a missing key falls back to English,
// which also keeps a half-translated dictionary from blanking the UI.

import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useState,
  type ReactNode,
} from 'react';

import { en, type Dict, type MessageKey } from './en';
import { fr } from './fr';
import { ja } from './ja';
import { setApiLocale } from '../api/client';
import { DEFAULT_LOCALE, detectLocale, isLocale, LOCALES, LOCALE_NAMES, type Locale } from './locales';

export { LOCALES, LOCALE_NAMES, type Locale, type MessageKey };
export type { Dict };

const DICTS: Record<Locale, Dict> = { en, fr, ja };

const STORAGE_KEY = 'kura.locale';

/** Substitution values for a message, e.g. {count: 12}. */
export type MessageParams = Record<string, string | number>;

export interface I18nValue {
  locale: Locale;
  setLocale: (locale: Locale) => void;
  /** t renders a message, substituting {placeholders} from params. */
  t: (key: MessageKey, params?: MessageParams) => string;
  dict: Dict;
}

const I18nContext = createContext<I18nValue | null>(null);

function readStoredLocale(): Locale | null {
  try {
    const raw = localStorage.getItem(STORAGE_KEY);
    return raw && isLocale(raw) ? raw : null;
  } catch {
    return null;
  }
}

export function I18nProvider({
  children,
  initialLocale,
}: {
  children: ReactNode;
  initialLocale?: Locale;
}) {
  const [locale, setLocaleState] = useState<Locale>(
    () => initialLocale ?? readStoredLocale() ?? detectLocale(),
  );

  useEffect(() => {
    document.documentElement.lang = locale;
    // Tell the client which Accept-Language to advertise, so a server error
    // comes back in the language the user is reading.
    setApiLocale(locale);
    try {
      localStorage.setItem(STORAGE_KEY, locale);
    } catch {
      /* storage may be unavailable; the in-memory locale still applies */
    }
  }, [locale]);

  const t = useCallback(
    (key: MessageKey, params?: MessageParams) => {
      const template = DICTS[locale][key] ?? en[key] ?? key;
      if (!params) return template;
      return template.replace(/\{(\w+)\}/g, (whole, name: string) => {
        const value = params[name];
        return value === undefined ? whole : String(value);
      });
    },
    [locale],
  );

  const value = useMemo<I18nValue>(
    () => ({ locale, setLocale: setLocaleState, t, dict: DICTS[locale] }),
    [locale, t],
  );

  return <I18nContext.Provider value={value}>{children}</I18nContext.Provider>;
}

export function useI18n(): I18nValue {
  const value = useContext(I18nContext);
  if (!value) throw new Error('useI18n must be used inside an I18nProvider');
  return value;
}

export { DEFAULT_LOCALE };
