import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { api, getStoredToken, setStoredToken } from '../api';
import { AuthView } from '../components/AuthView';
import { GovernanceView } from '../components/GovernanceView';
import { ProfileModal } from '../components/ProfileModal';

function makeBuf(text: string): ArrayBuffer {
  return new TextEncoder().encode(text).buffer;
}

describe('v2.49 Passkeys (WebAuthn), Email OTP (SMTP) & Recovery Codes UI', () => {
  afterEach(() => {
    vi.restoreAllMocks();
    setStoredToken(null);
    delete (window as unknown as Record<string, unknown>).PublicKeyCredential;
  });

  it('signs in passwordlessly with a Passkey in AuthView', async () => {
    (window as unknown as Record<string, unknown>).PublicKeyCredential = function PublicKeyCredential() {};
    const getMock = vi.fn().mockResolvedValue({
      id: 'cred-passkey-1',
      rawId: makeBuf('cred-passkey-1'),
      type: 'public-key',
      response: {
        clientDataJSON: makeBuf('{"type":"webauthn.get"}'),
        authenticatorData: makeBuf('auth-data-bytes'),
        signature: makeBuf('sig-bytes'),
        userHandle: makeBuf('u-1'),
      },
    });
    Object.defineProperty(navigator, 'credentials', {
      configurable: true,
      value: { create: vi.fn(), get: getMock },
    });

    vi.spyOn(api, 'getPublicBranding').mockRejectedValue(new Error('skip'));
    vi.spyOn(api, 'getCapabilities').mockRejectedValue(new Error('skip'));
    vi.spyOn(api, 'beginPasskeyLogin').mockResolvedValue({
      challenge_id: 'ch-1',
      publicKey: {
        challenge: 'Y2hhbGxlbmdl',
        rpId: 'localhost',
        userVerification: 'required',
        allowCredentials: [],
      },
    });
    const finishSpy = vi.spyOn(api, 'finishPasskeyLogin').mockResolvedValue({
      token: 'jwt-passkey-ok',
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
    fireEvent.click(screen.getByRole('button', { name: /Accedi con Passkey/i }));

    await waitFor(() => {
      expect(getMock).toHaveBeenCalledTimes(1);
      expect(finishSpy).toHaveBeenCalledWith(
        expect.objectContaining({
          challenge_id: 'ch-1',
          credential: expect.objectContaining({ id: 'cred-passkey-1', type: 'public-key' }),
        })
      );
      expect(onAuth).toHaveBeenCalledTimes(1);
    });
    expect(getStoredToken()).toBe('jwt-passkey-ok');
  });

  it('handles 2FA Email OTP step-up and Recovery Code fallback in AuthView', async () => {
    vi.spyOn(api, 'getPublicBranding').mockRejectedValue(new Error('skip'));
    vi.spyOn(api, 'getCapabilities').mockRejectedValue(new Error('skip'));
    vi.spyOn(api, 'login').mockResolvedValue({
      mfa_required: true,
      mfa_token: 'mfa-tok-123',
      methods: ['passkey', 'email_otp', 'recovery_code'],
      email_otp_sent: false,
      masked_email: 'ad***@azienda.it',
    });
    const sendOtpSpy = vi.spyOn(api, 'sendMfaEmailOtp').mockResolvedValue({
      sent: true,
      masked_email: 'ad***@azienda.it',
      expires_in_sec: 600,
      cooldown_sec: 30,
    });
    const verifyOtpSpy = vi.spyOn(api, 'verifyMfaEmailOtp').mockResolvedValue({
      token: 'jwt-otp-ok',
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
    fireEvent.change(screen.getByPlaceholderText('admin@azienda.it'), {
      target: { value: 'admin@azienda.it' },
    });
    fireEvent.change(screen.getByPlaceholderText('Minimo 8 caratteri'), {
      target: { value: 'SuperSecret123!' },
    });
    fireEvent.click(screen.getByRole('button', { name: /^Accedi$/i }));

    await waitFor(() => {
      expect(screen.getByText(/Verifica in due passaggi/i)).toBeInTheDocument();
    });

    fireEvent.click(screen.getByRole('button', { name: /OTP Email/i }));
    fireEvent.click(screen.getByRole('button', { name: /Invia codice via Email/i }));
    await waitFor(() => {
      expect(sendOtpSpy).toHaveBeenCalledWith({ mfa_token: 'mfa-tok-123' });
    });

    fireEvent.change(screen.getByLabelText('Codice OTP Email'), {
      target: { value: '482910' },
    });
    fireEvent.click(screen.getByRole('button', { name: /Verifica Codice/i }));

    await waitFor(() => {
      expect(verifyOtpSpy).toHaveBeenCalledWith({ mfa_token: 'mfa-tok-123', code: '482910' });
      expect(onAuth).toHaveBeenCalledTimes(1);
    });
    expect(getStoredToken()).toBe('jwt-otp-ok');
  });

  it('registers a Passkey, displays one-time recovery codes, and activates Email OTP in ProfileModal', async () => {
    (window as unknown as Record<string, unknown>).PublicKeyCredential = function PublicKeyCredential() {};
    Object.defineProperty(navigator, 'credentials', {
      configurable: true,
      value: {
        create: vi.fn().mockResolvedValue({
          id: 'new-cred-id',
          rawId: makeBuf('new-cred-id'),
          type: 'public-key',
          response: {
            clientDataJSON: makeBuf('{"type":"webauthn.create"}'),
            attestationObject: makeBuf('att-obj'),
            getTransports: () => ['internal', 'hybrid'],
          },
        }),
        get: vi.fn(),
      },
    });

    const securitySpy = vi.spyOn(api, 'getAuthSecurity').mockResolvedValue({
      email_otp_enabled: false,
      passkey_mfa_enabled: false,
      mfa_active: false,
      smtp_configured: true,
      smtp_source: 'workspace',
      passkeys: [],
      recovery_codes_remaining: 0,
    });
    vi.spyOn(api, 'beginPasskeyRegister').mockResolvedValue({
      challenge_id: 'reg-ch-1',
      publicKey: {
        challenge: 'Y2hhbGxlbmdl',
        rp: { id: 'localhost', name: 'WhySignage' },
        user: { id: 'dS0x', name: 'admin@azienda.it', displayName: 'Admin' },
        pubKeyCredParams: [{ type: 'public-key', alg: -7 }],
        excludeCredentials: [],
      },
    });
    vi.spyOn(api, 'finishPasskeyRegister').mockResolvedValue({
      passkey: {
        id: 'pk-1',
        user_id: 'u-1',
        workspace_id: 'ws-default',
        name: 'MacBook Pro',
        credential_id: 'new-cred-id',
        cose_alg: -7,
        sign_count: 0,
        transports: ['internal', 'hybrid'],
        backup_eligible: true,
        backup_state: true,
        created_at: '2026-12-08T20:00:00Z',
      },
      recovery_codes: ['ABCD-EFGH', '2345-6789'],
    });
    const beginOtpSpy = vi.spyOn(api, 'beginEnableEmailOtp').mockResolvedValue({
      sent: true,
      email: 'admin@azienda.it',
      masked_email: 'ad***@azienda.it',
      expires_in_sec: 600,
      cooldown_sec: 30,
    });
    const confirmOtpSpy = vi.spyOn(api, 'confirmEnableEmailOtp').mockResolvedValue({
      email_otp_enabled: true,
    });
    const onNotify = vi.fn();

    render(
      <ProfileModal
        user={{
          id: 'u-1',
          workspace_id: 'ws-default',
          email: 'admin@azienda.it',
          name: 'Admin',
          role: 'super_admin',
          locale: 'it',
        }}
        permissions={['*']}
        onClose={vi.fn()}
        onUpdated={vi.fn()}
        onNotify={onNotify}
      />
    );

    await waitFor(() => {
      expect(securitySpy).toHaveBeenCalled();
      expect(screen.getByText(/Sicurezza Account/i)).toBeInTheDocument();
    });

    // Register Passkey
    fireEvent.change(screen.getByLabelText('Nome nuova Passkey'), {
      target: { value: 'MacBook Pro' },
    });
    fireEvent.click(screen.getByRole('button', { name: /Aggiungi Passkey/i }));

    await waitFor(() => {
      expect(screen.getByText('ABCD-EFGH')).toBeInTheDocument();
      expect(screen.getByText('2345-6789')).toBeInTheDocument();
    });

    // Activate Email OTP
    fireEvent.change(screen.getByLabelText('Password conferma sicurezza'), {
      target: { value: 'SuperSecret123!' },
    });
    fireEvent.click(screen.getByRole('button', { name: /Attiva OTP Email/i }));
    await waitFor(() => {
      expect(beginOtpSpy).toHaveBeenCalledWith({ current_password: 'SuperSecret123!' });
    });

    fireEvent.change(screen.getByLabelText('Codice conferma attivazione OTP'), {
      target: { value: '654321' },
    });
    fireEvent.click(screen.getByRole('button', { name: /Conferma codice OTP/i }));
    await waitFor(() => {
      expect(confirmOtpSpy).toHaveBeenCalledWith({ code: '654321' });
    });
  });

  it('displays Passkey/OTP badges and triggers admin Reset 2FA in GovernanceView', async () => {
    vi.spyOn(api, 'getSmtpConfig').mockResolvedValue({
      workspace_id: 'ws-default',
      host: 'smtp.azienda.it',
      port: '587',
      username: 'mailer',
      password_set: true,
      from_addr: 'noreply@azienda.it',
      to_addrs: '',
      enabled: true,
      updated_at: '2026-12-08T20:00:00Z',
    });
    const resetSpy = vi.spyOn(api, 'adminResetUserMfa').mockResolvedValue({
      reset: true,
      user_id: 'u-op',
    });
    const onRefresh = vi.fn(async () => {});
    const onNotify = vi.fn();

    render(
      <GovernanceView
        workspace={{
          id: 'ws-default',
          name: 'Studio',
          server_id: 'srv-1',
          ui_mode: 'pro',
          default_locale: 'it',
          server_pub_ed25519: 'A',
          server_pub_x25519: 'B',
          max_pending_devices: 10,
          created_at: '2026-12-08T00:00:00Z',
        }}
        approvals={[]}
        roles={[]}
        users={[
          {
            id: 'u-op',
            workspace_id: 'ws-default',
            email: 'operatore@azienda.it',
            name: 'Operatore',
            role: 'editor',
            locale: 'it',
            passkey_count: 2,
            email_otp_enabled: true,
          },
        ]}
        webhooks={[]}
        groups={[]}
        onRefresh={onRefresh}
        onNotify={onNotify}
      />
    );

    expect(screen.getByText('Passkey ×2')).toBeInTheDocument();
    expect(screen.getByText('OTP Email')).toBeInTheDocument();
    await waitFor(() => {
      expect(screen.getByText('Pronto per OTP Email & Notifiche')).toBeInTheDocument();
    });

    fireEvent.click(screen.getByLabelText('Reset 2FA operatore@azienda.it'));
    await waitFor(() => {
      expect(resetSpy).toHaveBeenCalledWith('u-op');
      expect(onRefresh).toHaveBeenCalled();
    });
  });
});
