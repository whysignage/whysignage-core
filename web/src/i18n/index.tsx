import React, { createContext, useContext, useEffect, useState } from 'react';
import ar from './ar.json';
import en from './en.json';
import he from './he.json';
import it from './it.json';

export type LocaleCode = 'it' | 'en' | 'ar' | 'he';

const DICTS: Record<LocaleCode, Record<string, string>> = { it, en, ar, he };

interface I18nContextValue {
  locale: LocaleCode;
  dir: 'ltr' | 'rtl';
  setLocale: (loc: LocaleCode) => void;
  t: (key: string) => string;
}

const I18nContext = createContext<I18nContextValue>({
  locale: 'it',
  dir: 'ltr',
  setLocale: () => {},
  t: (k) => it[k as keyof typeof it] ?? k,
});

const LOCALE_STORAGE_KEY = 'whysignage_locale';

function isLocaleCode(v: unknown): v is LocaleCode {
  return v === 'it' || v === 'en' || v === 'ar' || v === 'he';
}

function readStoredLocale(fallback: LocaleCode): LocaleCode {
  try {
    const raw = typeof localStorage !== 'undefined' ? localStorage.getItem(LOCALE_STORAGE_KEY) : null;
    if (isLocaleCode(raw)) return raw;
  } catch {
    // Ignore storage unavailability in restricted contexts.
  }
  return fallback;
}

export const I18nProvider: React.FC<{ initialLocale?: LocaleCode; children: React.ReactNode }> = ({
  initialLocale = 'it',
  children,
}) => {
  const [locale, setLocaleState] = useState<LocaleCode>(() => readStoredLocale(initialLocale));
  const dir: 'ltr' | 'rtl' = locale === 'ar' || locale === 'he' ? 'rtl' : 'ltr';

  const setLocale = (next: LocaleCode) => {
    setLocaleState(next);
    try {
      if (typeof localStorage !== 'undefined') {
        localStorage.setItem(LOCALE_STORAGE_KEY, next);
      }
    } catch {
      // Ignore storage unavailability.
    }
  };

  useEffect(() => {
    document.documentElement.lang = locale;
    document.documentElement.dir = dir;
  }, [locale, dir]);

  const t = (key: string): string => DICTS[locale]?.[key] ?? DICTS.en[key] ?? key;

  return (
    <I18nContext.Provider value={{ locale, dir, setLocale, t }}>
      <div dir={dir}>{children}</div>
    </I18nContext.Provider>
  );
};

export const useI18n = () => useContext(I18nContext);
