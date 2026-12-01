import { fireEvent, render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { ProfileModal } from '../components/ProfileModal';
import { DICTS, I18nProvider, SUPPORTED_LOCALES, useI18n } from '../i18n';

const LocaleHarness = () => {
  const { locale, dir, setLocale, t } = useI18n();
  return (
    <div>
      <span data-testid="loc">{locale}</span>
      <span data-testid="dir">{dir}</span>
      <span data-testid="nav-easy">{t('nav.easy')}</span>
      {SUPPORTED_LOCALES.map((item) => (
        <button key={item.code} type="button" onClick={() => setLocale(item.code)}>
          switch-{item.code}
        </button>
      ))}
    </div>
  );
};

describe('v2.27 14-language i18n coverage', () => {
  afterEach(() => {
    localStorage.clear();
    document.documentElement.dir = 'ltr';
    document.documentElement.lang = 'it';
  });

  it('keeps 100% translation key parity and non-empty strings across all 14 locales', () => {
    const baseKeys = Object.keys(DICTS.en).sort();
    expect(SUPPORTED_LOCALES).toHaveLength(14);
    for (const meta of SUPPORTED_LOCALES) {
      const dict = DICTS[meta.code];
      expect(dict).toBeTruthy();
      expect(Object.keys(dict).sort()).toEqual(baseKeys);
      for (const k of baseKeys) {
        expect(dict[k]?.trim().length).toBeGreaterThan(0);
      }
    }
    expect(DICTS['pt-PT']['nav.devices']).not.toBe(DICTS['pt-BR']['nav.devices']);
  });

  it('switches across all 10 new locales and preserves RTL for ar/he', () => {
    render(
      <I18nProvider initialLocale="it">
        <LocaleHarness />
      </I18nProvider>
    );

    const newLocales = ['es', 'fr', 'de', 'pt-PT', 'pt-BR', 'pl', 'ru', 'zh', 'hi', 'ja'] as const;
    for (const code of newLocales) {
      fireEvent.click(screen.getByText(`switch-${code}`));
      expect(screen.getByTestId('loc').textContent).toBe(code);
      expect(screen.getByTestId('dir').textContent).toBe('ltr');
      expect(document.documentElement.lang).toBe(code);
      expect(screen.getByTestId('nav-easy').textContent).toBe(DICTS[code]['nav.easy']);
    }

    fireEvent.click(screen.getByText('switch-ar'));
    expect(screen.getByTestId('dir').textContent).toBe('rtl');
    fireEvent.click(screen.getByText('switch-he'));
    expect(screen.getByTestId('dir').textContent).toBe('rtl');
  });

  it('renders all 14 locale options inside ProfileModal', () => {
    render(
      <ProfileModal
        user={{ id: 'u1', workspace_id: 'w1', email: 'a@b.c', name: 'Admin', role: 'admin', locale: 'ja' }}
        permissions={['*']}
        onClose={vi.fn()}
        onUpdated={vi.fn()}
        onNotify={vi.fn()}
      />
    );
    const select = screen.getByLabelText('Lingua Profilo') as HTMLSelectElement;
    expect(select.options).toHaveLength(14);
    expect(screen.getByRole('option', { name: 'Português (BR) (pt-BR)' })).toBeInTheDocument();
    expect(screen.getByRole('option', { name: '日本語 (ja)' })).toBeInTheDocument();
    expect(screen.getByRole('option', { name: 'עברית (he)' })).toBeInTheDocument();
  });
});
