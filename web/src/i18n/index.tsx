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

export const I18nProvider: React.FC<{ initialLocale?: LocaleCode; children: React.ReactNode }> = ({
  initialLocale = 'it',
  children,
}) => {
  const [locale, setLocale] = useState<LocaleCode>(initialLocale);
  const dir: 'ltr' | 'rtl' = locale === 'ar' || locale === 'he' ? 'rtl' : 'ltr';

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
