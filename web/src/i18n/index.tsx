import React, { createContext, useContext, useEffect, useState } from 'react';
import ar from './ar.json';
import de from './de.json';
import en from './en.json';
import es from './es.json';
import fr from './fr.json';
import he from './he.json';
import hi from './hi.json';
import it from './it.json';
import ja from './ja.json';
import pl from './pl.json';
import ptBR from './pt-BR.json';
import ptPT from './pt-PT.json';
import ru from './ru.json';
import zh from './zh.json';

export type LocaleCode =
  | 'it'
  | 'en'
  | 'es'
  | 'fr'
  | 'de'
  | 'pt-PT'
  | 'pt-BR'
  | 'pl'
  | 'ru'
  | 'zh'
  | 'hi'
  | 'ja'
  | 'ar'
  | 'he';

export interface LocaleOptionMeta {
  code: LocaleCode;
  shortLabel: string;
  nativeLabel: string;
  profileLabel: string;
  rtl: boolean;
}

export const SUPPORTED_LOCALES: LocaleOptionMeta[] = [
  { code: 'it', shortLabel: 'IT', nativeLabel: 'Italiano', profileLabel: 'Italiano (it)', rtl: false },
  { code: 'en', shortLabel: 'EN', nativeLabel: 'English', profileLabel: 'English (en)', rtl: false },
  { code: 'es', shortLabel: 'ES', nativeLabel: 'Español', profileLabel: 'Español (es)', rtl: false },
  { code: 'fr', shortLabel: 'FR', nativeLabel: 'Français', profileLabel: 'Français (fr)', rtl: false },
  { code: 'de', shortLabel: 'DE', nativeLabel: 'Deutsch', profileLabel: 'Deutsch (de)', rtl: false },
  { code: 'pt-PT', shortLabel: 'PT-PT', nativeLabel: 'Português (PT)', profileLabel: 'Português (PT) (pt-PT)', rtl: false },
  { code: 'pt-BR', shortLabel: 'PT-BR', nativeLabel: 'Português (BR)', profileLabel: 'Português (BR) (pt-BR)', rtl: false },
  { code: 'pl', shortLabel: 'PL', nativeLabel: 'Polski', profileLabel: 'Polski (pl)', rtl: false },
  { code: 'ru', shortLabel: 'RU', nativeLabel: 'Русский', profileLabel: 'Русский (ru)', rtl: false },
  { code: 'zh', shortLabel: 'ZH', nativeLabel: '中文', profileLabel: '中文 (zh)', rtl: false },
  { code: 'hi', shortLabel: 'HI', nativeLabel: 'हिन्दी', profileLabel: 'हिन्दी (hi)', rtl: false },
  { code: 'ja', shortLabel: 'JA', nativeLabel: '日本語', profileLabel: '日本語 (ja)', rtl: false },
  { code: 'ar', shortLabel: 'AR (RTL)', nativeLabel: 'العربية', profileLabel: 'العربية (ar)', rtl: true },
  { code: 'he', shortLabel: 'HE (RTL)', nativeLabel: 'עברית', profileLabel: 'עברית (he)', rtl: true },
];

export const DICTS: Record<LocaleCode, Record<string, string>> = {
  it,
  en,
  es,
  fr,
  de,
  'pt-PT': ptPT,
  'pt-BR': ptBR,
  pl,
  ru,
  zh,
  hi,
  ja,
  ar,
  he,
};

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

export function normalizeLocaleCode(v: unknown): LocaleCode | null {
  if (typeof v !== 'string') return null;
  const clean = v.trim().replace(/_/g, '-').toLowerCase();
  switch (clean) {
    case 'it':
      return 'it';
    case 'en':
      return 'en';
    case 'es':
      return 'es';
    case 'fr':
      return 'fr';
    case 'de':
      return 'de';
    case 'pt-pt':
    case 'pt':
      return 'pt-PT';
    case 'pt-br':
      return 'pt-BR';
    case 'pl':
      return 'pl';
    case 'ru':
      return 'ru';
    case 'zh':
    case 'zh-cn':
    case 'zh-hans':
      return 'zh';
    case 'hi':
      return 'hi';
    case 'ja':
    case 'ja-jp':
      return 'ja';
    case 'ar':
      return 'ar';
    case 'he':
      return 'he';
    default:
      return null;
  }
}

export function isLocaleCode(v: unknown): v is LocaleCode {
  return typeof v === 'string' && v in DICTS;
}

function readStoredLocale(fallback: LocaleCode): LocaleCode {
  try {
    const raw = typeof localStorage !== 'undefined' ? localStorage.getItem(LOCALE_STORAGE_KEY) : null;
    const norm = normalizeLocaleCode(raw);
    if (norm) return norm;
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
