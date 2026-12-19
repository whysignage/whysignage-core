import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { api, setStoredToken } from '../api';
import { AuthView } from '../components/AuthView';
import { ModalDialog } from '../components/ModalDialog';
import { I18nProvider } from '../i18n';
import { THEME_STORAGE_KEY, ThemeProvider, ThemeSwitcher } from '../theme';

function makeBuf(text: string): ArrayBuffer {
  return new TextEncoder().encode(text).buffer;
}

describe('Modern Web Guidance Portal Enhancements', () => {
  afterEach(() => {
    vi.restoreAllMocks();
    setStoredToken(null);
    localStorage.removeItem(THEME_STORAGE_KEY);
    delete (window as unknown as Record<string, unknown>).PublicKeyCredential;
  });

  it('synchronizes <meta name="color-scheme"> across light, dark, system, and storage events', () => {
    document.head.innerHTML = `
      <meta name="color-scheme" content="light dark" />
      <meta name="theme-color" content="#0a0c10" />
    `;
    const origMatchMedia = window.matchMedia;
    window.matchMedia = vi.fn().mockImplementation((query: string) => ({
      matches: false,
      media: query,
      onchange: null,
      addEventListener: vi.fn(),
      removeEventListener: vi.fn(),
      addListener: vi.fn(),
      removeListener: vi.fn(),
      dispatchEvent: vi.fn(),
    }));

    try {
      render(
        <ThemeProvider>
          <I18nProvider>
            <ThemeSwitcher />
          </I18nProvider>
        </ThemeProvider>
      );

      const csMeta = document.querySelector('meta[name="color-scheme"]');
      expect(csMeta?.getAttribute('content')).toBe('light dark');

      fireEvent.click(screen.getByLabelText('Tema interfaccia: Scuro'));
      expect(csMeta?.getAttribute('content')).toBe('dark');

      fireEvent.click(screen.getByLabelText('Tema interfaccia: Chiaro'));
      expect(csMeta?.getAttribute('content')).toBe('light');

      localStorage.setItem(THEME_STORAGE_KEY, 'system');
      act(() => {
        window.dispatchEvent(new StorageEvent('storage', { key: THEME_STORAGE_KEY, newValue: 'system' }));
      });
      expect(csMeta?.getAttribute('content')).toBe('light dark');
    } finally {
      window.matchMedia = origMatchMedia;
    }
  });

  it('renders native <dialog> without redundant role/aria-modal and invokes onClose on close', () => {
    const onClose = vi.fn();
    render(
      <ModalDialog ariaLabel="Finestra Test" onClose={onClose} closeOnBackdrop>
        <div className="panel">Contenuto modale</div>
      </ModalDialog>
    );

    const dialog = screen.getByRole('dialog', { name: 'Finestra Test' }) as HTMLDialogElement;
    expect(dialog.tagName).toBe('DIALOG');
    expect(dialog.getAttribute('role')).toBeNull();
    expect(dialog.getAttribute('aria-modal')).toBeNull();
    expect(dialog.className).toContain('ws-backdrop');
    expect(dialog.hasAttribute('open')).toBe(true);

    act(() => {
      dialog.close();
    });
    expect(onClose).toHaveBeenCalledTimes(1);
  });

  it('initiates Conditional UI Passkey mediation when supported and aborts on explicit button click', async () => {
    const mockPkc = Object.assign(function PublicKeyCredential() {}, {
      getClientCapabilities: vi.fn().mockResolvedValue({ conditionalGet: true }),
    });
    (window as unknown as Record<string, unknown>).PublicKeyCredential = mockPkc;

    let conditionalSignal: AbortSignal | undefined;
    const getMock = vi.fn().mockImplementation((opts?: CredentialRequestOptions) => {
      if (opts?.mediation === 'conditional') {
        conditionalSignal = opts.signal;
        return new Promise((_resolve, reject) => {
          opts.signal?.addEventListener('abort', () => {
            const err = new Error('Aborted');
            err.name = 'AbortError';
            reject(err);
          });
        });
      }
      return Promise.resolve({
        id: 'cred-explicit-1',
        rawId: makeBuf('cred-explicit-1'),
        type: 'public-key',
        response: {
          clientDataJSON: makeBuf('{"type":"webauthn.get"}'),
          authenticatorData: makeBuf('auth'),
          signature: makeBuf('sig'),
        },
      });
    });

    Object.defineProperty(navigator, 'credentials', {
      configurable: true,
      value: { create: vi.fn(), get: getMock },
    });

    vi.spyOn(api, 'getPublicBranding').mockRejectedValue(new Error('skip'));
    vi.spyOn(api, 'getCapabilities').mockRejectedValue(new Error('skip'));
    vi.spyOn(api, 'authStatus').mockResolvedValue({
      needs_setup: false,
      allow_password_reset: true,
      allow_user_registration: false,
    });
    vi.spyOn(api, 'beginPasskeyLogin').mockResolvedValue({
      challenge_id: 'ch-cond',
      publicKey: {
        challenge: 'Y2hhbGxlbmdl',
        rpId: 'localhost',
        userVerification: 'preferred',
        allowCredentials: [],
      },
    });
    vi.spyOn(api, 'finishPasskeyLogin').mockResolvedValue({
      token: 'jwt-explicit-ok',
      user: {
        id: 'u-1',
        workspace_id: 'ws-default',
        email: 'admin@azienda.it',
        name: 'Admin',
        role: 'super_admin',
        locale: 'it',
      },
    });
    const onAuth = vi.fn();

    render(<AuthView needsSetup={false} onAuthenticated={onAuth} />);

    await waitFor(() => {
      expect(getMock).toHaveBeenCalledWith(
        expect.objectContaining({ mediation: 'conditional' })
      );
    });
    expect(conditionalSignal?.aborted).toBe(false);

    fireEvent.click(screen.getByRole('button', { name: /Accedi con Passkey/i }));

    await waitFor(() => {
      expect(conditionalSignal?.aborted).toBe(true);
      expect(onAuth).toHaveBeenCalledTimes(1);
    });
  });
});
