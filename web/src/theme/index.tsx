import React, { createContext, useCallback, useContext, useEffect, useState } from 'react';
import { Monitor, Moon, Sun } from 'lucide-react';
import { useI18n } from '../i18n';

export type ThemePreference = 'system' | 'light' | 'dark';
export type ResolvedTheme = 'light' | 'dark';

export const THEME_STORAGE_KEY = 'whysignage_theme';

export function readStoredThemePreference(): ThemePreference {
  try {
    const raw = localStorage.getItem(THEME_STORAGE_KEY);
    if (raw === 'light' || raw === 'dark' || raw === 'system') {
      return raw;
    }
  } catch {
    // Ignore storage unavailability in sandboxed contexts/tests.
  }
  return 'system';
}

export function getSystemPrefersDark(): boolean {
  if (typeof window === 'undefined' || typeof window.matchMedia !== 'function') {
    return true;
  }
  try {
    return window.matchMedia('(prefers-color-scheme: dark)').matches;
  } catch {
    return true;
  }
}

export function resolveTheme(pref: ThemePreference, systemDark: boolean): ResolvedTheme {
  if (pref === 'light' || pref === 'dark') {
    return pref;
  }
  return systemDark ? 'dark' : 'light';
}

function replaceFaviconLink(selector: string, nextHref: string): void {
  const el = document.querySelector(selector);
  if (!el || el.getAttribute('href') === nextHref) return;
  const clone = el.cloneNode(true) as HTMLLinkElement;
  clone.setAttribute('href', nextHref);
  el.parentNode?.insertBefore(clone, el);
  el.parentNode?.removeChild(el);
}

export function applyResolvedThemeToDom(
  resolved: ResolvedTheme,
  preference?: ThemePreference
): void {
  if (typeof document === 'undefined') return;
  const root = document.documentElement;
  root.dataset.theme = resolved;
  root.classList.remove('dark', 'light');
  root.classList.add(resolved);
  root.style.colorScheme = resolved;
  const csMeta = document.querySelector('meta[name="color-scheme"]');
  if (csMeta) {
    csMeta.setAttribute('content', preference === 'system' ? 'light dark' : resolved);
  }
  const meta = document.querySelector('meta[name="theme-color"]');
  if (meta) {
    meta.setAttribute('content', resolved === 'light' ? '#f1f5f9' : '#0a0c10');
  }
  replaceFaviconLink(
    'link[data-ws-favicon-png="true"]',
    resolved === 'light' ? '/favicon-light-32x32.png?v=ws4' : '/favicon-dark-32x32.png?v=ws4'
  );
  replaceFaviconLink(
    'link[data-ws-favicon-png-16="true"]',
    resolved === 'light' ? '/favicon-light-16x16.png?v=ws4' : '/favicon-dark-16x16.png?v=ws4'
  );
  const mask = document.querySelector('link[rel="mask-icon"]');
  if (mask) {
    mask.setAttribute('color', resolved === 'light' ? '#041F57' : '#111827');
  }
}

interface ThemeContextValue {
  preference: ThemePreference;
  resolvedTheme: ResolvedTheme;
  setPreference: (pref: ThemePreference) => void;
}

const ThemeContext = createContext<ThemeContextValue>({
  preference: 'system',
  resolvedTheme: 'dark',
  setPreference: () => {},
});

export const ThemeProvider: React.FC<{ children: React.ReactNode }> = ({ children }) => {
  const [preference, setPreferenceState] = useState<ThemePreference>(() =>
    readStoredThemePreference()
  );
  const [systemDark, setSystemDark] = useState<boolean>(() => getSystemPrefersDark());

  const resolvedTheme = resolveTheme(preference, systemDark);

  useEffect(() => {
    if (typeof window === 'undefined' || typeof window.matchMedia !== 'function') {
      return;
    }
    const mq = window.matchMedia('(prefers-color-scheme: dark)');
    setSystemDark(mq.matches);
    const onChange = (ev: MediaQueryListEvent) => {
      setSystemDark(ev.matches);
    };
    if (typeof mq.addEventListener === 'function') {
      mq.addEventListener('change', onChange);
      return () => mq.removeEventListener('change', onChange);
    }
    if (typeof mq.addListener === 'function') {
      mq.addListener(onChange);
      return () => mq.removeListener(onChange);
    }
    return undefined;
  }, []);

  useEffect(() => {
    if (typeof window === 'undefined') return;
    const onStorage = (ev: StorageEvent) => {
      if (ev.key !== THEME_STORAGE_KEY) return;
      setPreferenceState(readStoredThemePreference());
    };
    window.addEventListener('storage', onStorage);
    return () => window.removeEventListener('storage', onStorage);
  }, []);

  useEffect(() => {
    applyResolvedThemeToDom(resolvedTheme, preference);
  }, [resolvedTheme, preference]);

  const setPreference = useCallback((next: ThemePreference) => {
    setPreferenceState(next);
    try {
      localStorage.setItem(THEME_STORAGE_KEY, next);
    } catch {
      // Ignore storage failures.
    }
  }, []);

  return (
    <ThemeContext.Provider value={{ preference, resolvedTheme, setPreference }}>
      {children}
    </ThemeContext.Provider>
  );
};

export const useTheme = () => useContext(ThemeContext);

export const ThemeSwitcher: React.FC<{ compact?: boolean }> = ({ compact = false }) => {
  const { preference, setPreference } = useTheme();
  const { t } = useI18n();

  const options: Array<{ value: ThemePreference; label: string; icon: React.ReactNode }> = [
    { value: 'system', label: t('theme.system'), icon: <Monitor className="w-3.5 h-3.5" /> },
    { value: 'light', label: t('theme.light'), icon: <Sun className="w-3.5 h-3.5" /> },
    { value: 'dark', label: t('theme.dark'), icon: <Moon className="w-3.5 h-3.5" /> },
  ];

  return (
    <div
      role="group"
      aria-label={t('theme.label')}
      className="inline-flex items-center rounded-lg border border-slate-700 bg-[var(--ws-recessed)] p-0.5 gap-0.5"
    >
      {options.map((opt) => {
        const active = preference === opt.value;
        return (
          <button
            key={opt.value}
            type="button"
            aria-label={`${t('theme.label')}: ${opt.label}`}
            aria-pressed={active}
            title={opt.label}
            onClick={() => setPreference(opt.value)}
            className={`inline-flex items-center gap-1 rounded-md px-2 py-1 text-[11px] font-semibold transition-colors ${
              active
                ? 'bg-[var(--ws-accent)] text-white'
                : 'text-slate-400 hover:text-slate-100 hover:bg-[var(--ws-panel)]'
            }`}
          >
            {opt.icon}
            {!compact && <span className="hidden sm:inline">{opt.label}</span>}
          </button>
        );
      })}
    </div>
  );
};
