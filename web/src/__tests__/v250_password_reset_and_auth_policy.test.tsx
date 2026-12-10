import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { api, getStoredToken, setStoredToken } from '../api';
import { AuthView } from '../components/AuthView';
import { GovernanceView } from '../components/GovernanceView';

describe('v2.50 Secure Password Reset & Tenant Auth Policy UI', () => {
  afterEach(() => {
    vi.restoreAllMocks();
    setStoredToken(null);
    window.history.replaceState({}, '', '/');
  });

  it('requests self-service password reset when enabled and hides it when disabled by tenant policy', async () => {
    vi.spyOn(api, 'getPublicBranding').mockRejectedValue(new Error('skip'));
    vi.spyOn(api, 'getCapabilities').mockRejectedValue(new Error('skip'));
    vi.spyOn(api, 'authStatus').mockResolvedValue({
      needs_setup: false,
      allow_password_reset: true,
      allow_user_registration: false,
    });
    const reqResetSpy = vi.spyOn(api, 'requestPasswordReset').mockResolvedValue({ ok: true });

    const { unmount } = render(<AuthView needsSetup={false} onAuthenticated={vi.fn()} />);

    const forgotBtn = await screen.findByRole('button', { name: /Password dimenticata\?/i });
    fireEvent.click(forgotBtn);

    fireEvent.change(screen.getByLabelText(/Email/i), {
      target: { value: 'mario@example.com' },
    });
    fireEvent.click(screen.getByRole('button', { name: /Invia link di reset/i }));

    await waitFor(() => {
      expect(reqResetSpy).toHaveBeenCalledWith(
        expect.objectContaining({ email: 'mario@example.com' })
      );
      expect(screen.getByRole('status')).toBeInTheDocument();
    });
    unmount();

    // Now simulate tenant admin disabling self-service password reset
    vi.spyOn(api, 'authStatus').mockResolvedValue({
      needs_setup: false,
      allow_password_reset: false,
      allow_user_registration: false,
    });
    render(<AuthView needsSetup={false} onAuthenticated={vi.fn()} />);
    await waitFor(() => {
      expect(screen.queryByRole('button', { name: /Password dimenticata\?/i })).not.toBeInTheDocument();
    });
  });

  it('scrubs reset_token from URL, confirms password reset, and preserves 2FA MFA step-up', async () => {
    const rawToken = 'a'.repeat(64);
    window.history.replaceState({}, '', `/?reset_token=${rawToken}&lang=it`);

    vi.spyOn(api, 'getPublicBranding').mockRejectedValue(new Error('skip'));
    vi.spyOn(api, 'getCapabilities').mockRejectedValue(new Error('skip'));
    vi.spyOn(api, 'authStatus').mockResolvedValue({
      needs_setup: false,
      allow_password_reset: true,
      allow_user_registration: false,
    });
    const confirmSpy = vi.spyOn(api, 'confirmPasswordReset').mockResolvedValue({
      mfa_required: true,
      mfa_token: 'mfa-after-reset-1',
      methods: ['email_otp', 'recovery_code'],
      email_otp_sent: true,
      masked_email: 'ma***@example.com',
    });
    const onAuth = vi.fn();

    render(<AuthView needsSetup={false} onAuthenticated={onAuth} />);

    // Token must be scrubbed from the URL bar immediately
    await waitFor(() => {
      expect(window.location.search).not.toContain('reset_token');
    });

    fireEvent.change(screen.getByLabelText(/^Nuova password$/i), {
      target: { value: 'NewStrongPass123!' },
    });
    fireEvent.change(screen.getByLabelText(/Conferma nuova password/i), {
      target: { value: 'NewStrongPass123!' },
    });
    fireEvent.click(screen.getByRole('button', { name: /Aggiorna password/i }));

    await waitFor(() => {
      expect(confirmSpy).toHaveBeenCalledWith({
        token: rawToken,
        new_password: 'NewStrongPass123!',
      });
      // Must enter 2FA challenge view and NOT bypass authentication
      expect(screen.getByText(/Verifica in due passaggi/i)).toBeInTheDocument();
      expect(onAuth).not.toHaveBeenCalled();
      expect(getStoredToken()).toBeNull();
    });
  });

  it('shows tenant user registration only when enabled and submits registration request', async () => {
    vi.spyOn(api, 'getPublicBranding').mockRejectedValue(new Error('skip'));
    vi.spyOn(api, 'getCapabilities').mockRejectedValue(new Error('skip'));
    vi.spyOn(api, 'authStatus').mockResolvedValue({
      needs_setup: false,
      allow_password_reset: true,
      allow_user_registration: true,
    });
    const reqRegSpy = vi.spyOn(api, 'requestUserRegistration').mockResolvedValue({ ok: true });

    render(<AuthView needsSetup={false} onAuthenticated={vi.fn()} />);

    const regBtn = await screen.findByRole('button', { name: /Registrati/i });
    fireEvent.click(regBtn);

    fireEvent.change(screen.getByLabelText(/Nome/i), {
      target: { value: 'Giulia Bianchi' },
    });
    fireEvent.change(screen.getByLabelText(/Email/i), {
      target: { value: 'giulia@cliente.it' },
    });
    fireEvent.click(screen.getByRole('button', { name: /Invia link di verifica/i }));

    await waitFor(() => {
      expect(reqRegSpy).toHaveBeenCalledWith(
        expect.objectContaining({
          name: 'Giulia Bianchi',
          email: 'giulia@cliente.it',
        })
      );
      expect(screen.getByRole('status')).toBeInTheDocument();
    });
  });

  it('manages tenant auth policy toggles and admin-triggered password reset in GovernanceView', async () => {
    vi.spyOn(api, 'getPQCStatus').mockRejectedValue(new Error('skip'));
    vi.spyOn(api, 'getSmtpConfig').mockResolvedValue({
      workspace_id: 'ws-1',
      host: 'smtp.example.com',
      port: '587',
      username: '',
      password_set: false,
      from_addr: 'noreply@example.com',
      to_addrs: '',
      enabled: true,
    });
    vi.spyOn(api, 'getWorkspaceAuthPolicy').mockResolvedValue({
      workspace_id: 'ws-1',
      allow_password_reset: true,
      allow_user_registration: false,
      registration_default_role: 'viewer',
      smtp_configured: true,
      smtp_source: 'workspace',
    });
    const updatePolSpy = vi.spyOn(api, 'updateWorkspaceAuthPolicy').mockResolvedValue({
      workspace_id: 'ws-1',
      allow_password_reset: false,
      allow_user_registration: true,
      registration_default_role: 'editor',
      smtp_configured: true,
      smtp_source: 'workspace',
    });
    const adminResetSpy = vi.spyOn(api, 'adminSendUserPasswordReset').mockResolvedValue({
      sent: true,
      email: 'editor@example.com',
    });
    const onNotify = vi.fn();

    render(
      <GovernanceView
        workspace={null}
        roles={[]}
        users={[
          {
            id: 'u-editor',
            workspace_id: 'ws-1',
            email: 'editor@example.com',
            name: 'Mario Editor',
            role: 'editor',
            locale: 'it',
          },
        ]}
        approvals={[]}
        webhooks={[]}
        onRefresh={vi.fn().mockResolvedValue(undefined)}
        onNotify={onNotify}
      />
    );

    const pwResetToggle = await screen.findByLabelText(
      /Abilita recupero password self-service/i
    );
    const regToggle = screen.getByLabelText(/Abilita registrazione di nuovi utenti/i);
    const roleSelect = screen.getByLabelText(/Ruolo iniziale nuovi utenti registrati/i);

    fireEvent.click(pwResetToggle);
    fireEvent.click(regToggle);
    fireEvent.change(roleSelect, { target: { value: 'editor' } });
    fireEvent.click(screen.getByRole('button', { name: /Salva Politiche Accesso/i }));

    await waitFor(() => {
      expect(updatePolSpy).toHaveBeenCalledWith(
        expect.objectContaining({
          allow_password_reset: false,
          allow_user_registration: true,
          registration_default_role: 'editor',
        })
      );
    });

    // Admin triggers password reset email for editor@example.com
    fireEvent.click(screen.getByLabelText('Invia reset password editor@example.com'));
    await waitFor(() => {
      expect(adminResetSpy).toHaveBeenCalledWith('u-editor');
      expect(onNotify).toHaveBeenCalledWith(expect.stringContaining('editor@example.com'));
    });
  });
});
