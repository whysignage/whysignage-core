import React, { useEffect, useState } from 'react';
import { ArrowLeft, Fingerprint, KeyRound, Mail, ShieldCheck } from 'lucide-react';
import { api, setStoredToken } from '../api';
import { LocaleCode, SUPPORTED_LOCALES, useI18n } from '../i18n';
import { ThemeSwitcher } from '../theme';
import type { AuthMFAMethod, TenantBranding } from '../types';
import { getPasskeyAssertion, isPasskeySupported } from '../utils/webauthn';
import { WhySignageLogo } from './WhySignageLogo';

interface AuthViewProps {
  needsSetup: boolean;
  onAuthenticated: () => void;
}

interface PendingMFAState {
  mfaToken: string;
  methods: AuthMFAMethod[];
  activeMethod: AuthMFAMethod;
  emailOtpSent: boolean;
  maskedEmail: string;
  smtpUnavailable: boolean;
  notice: string;
}

export const AuthView: React.FC<AuthViewProps> = ({ needsSetup, onAuthenticated }) => {
  const { locale, setLocale, t } = useI18n();
  const [email, setEmail] = useState('');
  const [name, setName] = useState('Amministratore');
  const [workspaceName, setWorkspaceName] = useState('WhySignage Studio');
  const [password, setPassword] = useState('');
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  const [branding, setBranding] = useState<TenantBranding | null>(null);
  const [managedBilling, setManagedBilling] = useState(false);

  // Two-step MFA challenge state
  const [mfaState, setMfaState] = useState<PendingMFAState | null>(null);
  const [otpCode, setOtpCode] = useState('');
  const [recoveryCode, setRecoveryCode] = useState('');
  const [otpCooldown, setOtpCooldown] = useState(0);

  useEffect(() => {
    const host = typeof window !== 'undefined' ? window.location.hostname : '';
    api.getPublicBranding(host).then(setBranding).catch(() => {});
  }, []);

  useEffect(() => {
    if (needsSetup || typeof api.getCapabilities !== 'function') {
      setManagedBilling(false);
      return;
    }
    let active = true;
    api
      .getCapabilities()
      .then((caps) => {
        if (active) {
          setManagedBilling(Array.isArray(caps?.features) && caps.features.includes('managed_billing'));
        }
      })
      .catch(() => {
        if (active) setManagedBilling(false);
      });
    return () => {
      active = false;
    };
  }, [needsSetup]);

  useEffect(() => {
    if (otpCooldown <= 0) return;
    const timer = setTimeout(() => setOtpCooldown((c) => Math.max(0, c - 1)), 1000);
    return () => clearTimeout(timer);
  }, [otpCooldown]);

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    setError('');
    setBusy(true);
    try {
      if (needsSetup) {
        const res = await api.setup({ email, name, password, workspace_name: workspaceName });
        setStoredToken(res.token);
        onAuthenticated();
        return;
      }
      const res = await api.login({ email, password });
      if (res.mfa_required && res.mfa_token) {
        const methods: AuthMFAMethod[] =
          Array.isArray(res.methods) && res.methods.length > 0
            ? res.methods
            : ['email_otp', 'recovery_code'];
        setMfaState({
          mfaToken: res.mfa_token,
          methods,
          activeMethod: methods[0],
          emailOtpSent: Boolean(res.email_otp_sent),
          maskedEmail: res.masked_email || email,
          smtpUnavailable: Boolean(res.smtp_unavailable),
          notice: res.email_otp_notice || '',
        });
        setOtpCode('');
        setRecoveryCode('');
        setOtpCooldown(res.email_otp_sent ? 30 : 0);
        return;
      }
      if (!res.token) {
        throw new Error('Risposta di autenticazione incompleta');
      }
      setStoredToken(res.token);
      onAuthenticated();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Autenticazione fallita');
    } finally {
      setBusy(false);
    }
  };

  const handlePasswordlessPasskey = async () => {
    setError('');
    if (!isPasskeySupported()) {
      setError('WebAuthn / Passkey non supportato su questo browser o connessione non sicura (richiesto HTTPS o localhost).');
      return;
    }
    setBusy(true);
    try {
      const start = await api.beginPasskeyLogin(email.trim() ? { email: email.trim() } : {});
      const assertion = await getPasskeyAssertion(start.publicKey);
      const res = await api.finishPasskeyLogin({
        challenge_id: start.challenge_id,
        credential: assertion,
      });
      setStoredToken(res.token);
      onAuthenticated();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Accesso con Passkey fallito');
    } finally {
      setBusy(false);
    }
  };

  const handleMfaPasskeyVerify = async () => {
    if (!mfaState) return;
    setError('');
    if (!isPasskeySupported()) {
      setError('WebAuthn / Passkey non supportato su questo browser.');
      return;
    }
    setBusy(true);
    try {
      const start = await api.beginMfaPasskey({ mfa_token: mfaState.mfaToken });
      const assertion = await getPasskeyAssertion(start.publicKey);
      const res = await api.finishMfaPasskey({
        mfa_token: mfaState.mfaToken,
        challenge_id: start.challenge_id,
        credential: assertion,
      });
      setStoredToken(res.token);
      onAuthenticated();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Verifica Passkey fallita');
    } finally {
      setBusy(false);
    }
  };

  const handleSendMfaOtp = async () => {
    if (!mfaState || otpCooldown > 0) return;
    setError('');
    setBusy(true);
    try {
      const res = await api.sendMfaEmailOtp({ mfa_token: mfaState.mfaToken });
      setMfaState((prev) =>
        prev
          ? {
              ...prev,
              emailOtpSent: true,
              maskedEmail: res.masked_email || prev.maskedEmail,
              notice: '',
            }
          : prev
      );
      setOtpCooldown(res.cooldown_sec || 30);
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Invio codice OTP fallito');
    } finally {
      setBusy(false);
    }
  };

  const handleVerifyMfaOtp = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!mfaState) return;
    setError('');
    setBusy(true);
    try {
      const res = await api.verifyMfaEmailOtp({
        mfa_token: mfaState.mfaToken,
        code: otpCode.trim(),
      });
      setStoredToken(res.token);
      onAuthenticated();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Codice OTP non valido');
    } finally {
      setBusy(false);
    }
  };

  const handleVerifyRecovery = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!mfaState) return;
    setError('');
    setBusy(true);
    try {
      const res = await api.verifyMfaRecoveryCode({
        mfa_token: mfaState.mfaToken,
        recovery_code: recoveryCode.trim(),
      });
      setStoredToken(res.token);
      onAuthenticated();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Codice di recupero non valido');
    } finally {
      setBusy(false);
    }
  };

  const customPrimaryColor =
    branding?.primary_color && branding.primary_color.toLowerCase() !== '#6366f1'
      ? branding.primary_color
      : undefined;

  return (
    <div className="min-h-screen flex flex-col items-center justify-center ws-studio-grid p-4 sm:p-6">
      <div className="w-full max-w-md flex items-center justify-end gap-2 mb-3">
        <select
          aria-label={t('app.language')}
          value={locale}
          onChange={(e) => setLocale(e.target.value as LocaleCode)}
          className="rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-2.5 py-1.5 text-xs font-medium text-slate-200 hover:border-slate-600 transition-colors"
        >
          {SUPPORTED_LOCALES.map((loc) => (
            <option key={loc.code} value={loc.code}>
              {loc.shortLabel}
            </option>
          ))}
        </select>
        <ThemeSwitcher />
      </div>
      <div className="w-full max-w-md rounded-2xl border border-slate-800 bg-[var(--ws-panel)] p-6 sm:p-8 shadow-[var(--ws-card-shadow)]">
        {branding?.brand_name && branding.brand_name !== 'WhySignage' ? (
          <div className="flex items-center gap-3.5 pb-6 mb-6 border-b border-slate-800/80">
            <WhySignageLogo
              variant="icon"
              customLogoUrl={branding.logo_url}
              alt={branding.brand_name}
              className="h-11 w-11 rounded-xl border border-slate-700/80 shrink-0"
              style={customPrimaryColor ? { borderColor: customPrimaryColor } : undefined}
            />
            <div className="min-w-0">
              <h1 className="text-lg font-bold tracking-tight text-white truncate">
                {branding.brand_name}
              </h1>
              <p className="text-xs text-slate-400 leading-relaxed">
                {branding.subtitle || 'Open-Source Multi-Zone Digital Signage'}
              </p>
            </div>
          </div>
        ) : (
          <div className="flex flex-col items-center text-center gap-2.5 pb-6 mb-6 border-b border-slate-800/80">
            <WhySignageLogo
              variant="full"
              customLogoUrl={branding?.logo_url}
              alt={branding?.brand_name || 'WhySignage'}
              className="h-16 w-auto max-w-full"
              style={customPrimaryColor ? { borderColor: customPrimaryColor } : undefined}
            />
            <h1 className="sr-only">{branding?.brand_name || 'WhySignage'}</h1>
            <p className="text-xs text-slate-400 leading-relaxed">
              {branding?.subtitle || 'Open-Source Multi-Zone Digital Signage'}
            </p>
          </div>
        )}

        <h2 className="text-base font-semibold text-white mb-1.5">
          {mfaState
            ? t('auth.mfaTitle')
            : needsSetup
            ? t('auth.setupTitle')
            : t('auth.loginTitle')}
        </h2>
        <p className="text-sm text-slate-400 mb-6 max-w-[36ch] leading-relaxed">
          {mfaState
            ? t('auth.mfaSubtitle')
            : needsSetup
            ? t('auth.setupSubtitle')
            : t('auth.loginSubtitle')}
        </p>

        {error && (
          <div
            role="alert"
            className="mb-4 rounded-xl border border-rose-500/40 bg-rose-500/10 px-3.5 py-2.5 text-sm text-rose-200"
          >
            {error}
          </div>
        )}

        {mfaState ? (
          <div className="space-y-4">
            {mfaState.smtpUnavailable && (
              <div className="rounded-xl border border-amber-500/40 bg-amber-500/10 px-3.5 py-2.5 text-xs text-amber-200">
                Server SMTP attualmente non disponibile: usa la tua Passkey o un codice di recupero monouso.
              </div>
            )}
            {mfaState.notice && (
              <div className="rounded-xl border border-sky-500/40 bg-sky-500/10 px-3.5 py-2.5 text-xs text-sky-200">
                {mfaState.notice}
              </div>
            )}

            {mfaState.methods.length > 1 && (
              <div className="grid grid-cols-3 gap-1.5 rounded-xl border border-slate-800 bg-[var(--ws-recessed)] p-1">
                {mfaState.methods.map((method) => {
                  const active = mfaState.activeMethod === method;
                  const label =
                    method === 'passkey'
                      ? t('auth.mfaTabPasskey')
                      : method === 'email_otp'
                      ? t('auth.mfaTabEmailOtp')
                      : t('auth.mfaTabRecovery');
                  return (
                    <button
                      key={method}
                      type="button"
                      onClick={() => {
                        setError('');
                        setMfaState((prev) => (prev ? { ...prev, activeMethod: method } : prev));
                      }}
                      className={`rounded-lg px-2.5 py-1.5 text-xs font-semibold transition-colors ${
                        active
                          ? 'bg-[#2563eb] text-white'
                          : 'text-slate-300 hover:bg-slate-800 hover:text-white'
                      }`}
                    >
                      {label}
                    </button>
                  );
                })}
              </div>
            )}

            {mfaState.activeMethod === 'passkey' && (
              <div className="space-y-3">
                <button
                  type="button"
                  disabled={busy}
                  onClick={handleMfaPasskeyVerify}
                  style={customPrimaryColor ? { backgroundColor: customPrimaryColor } : undefined}
                  className="w-full flex items-center justify-center gap-2 rounded-lg bg-[#2563eb] hover:bg-[#1d4ed8] disabled:opacity-50 px-4 py-2.5 text-sm font-semibold text-white transition-colors"
                >
                  <Fingerprint className="w-4 h-4" />
                  {busy ? t('auth.wait') : t('auth.mfaVerifyPasskey')}
                </button>
              </div>
            )}

            {mfaState.activeMethod === 'email_otp' && (
              <form onSubmit={handleVerifyMfaOtp} className="space-y-3">
                <div className="flex items-center justify-between gap-2 text-xs text-slate-300">
                  <span className="flex items-center gap-1.5">
                    <Mail className="w-3.5 h-3.5 text-sky-400" />
                    <span className="font-mono">{mfaState.maskedEmail}</span>
                  </span>
                  <button
                    type="button"
                    disabled={busy || otpCooldown > 0}
                    onClick={handleSendMfaOtp}
                    className="font-semibold text-blue-400 hover:text-blue-300 disabled:opacity-50 transition-colors"
                  >
                    {otpCooldown > 0
                      ? `${t('auth.mfaEmailOtpResend')} (${otpCooldown}s)`
                      : mfaState.emailOtpSent
                      ? t('auth.mfaEmailOtpResend')
                      : t('auth.mfaEmailOtpSend')}
                  </button>
                </div>

                <div>
                  <label
                    htmlFor="auth-mfa-otp"
                    className="block text-xs font-medium text-slate-300 mb-1.5"
                  >
                    {t('auth.mfaEmailOtpLabel')}
                  </label>
                  <input
                    id="auth-mfa-otp"
                    aria-label="Codice OTP Email"
                    type="text"
                    inputMode="numeric"
                    autoComplete="one-time-code"
                    maxLength={6}
                    required
                    value={otpCode}
                    onChange={(e) => setOtpCode(e.target.value.replace(/\D/g, '').slice(0, 6))}
                    placeholder="000000"
                    className="w-full rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-3.5 py-2.5 text-center font-mono text-lg tracking-[0.35em] text-white placeholder:text-slate-500 focus:border-blue-500 focus:outline-none transition-colors"
                  />
                </div>

                <button
                  type="submit"
                  disabled={busy || otpCode.length !== 6}
                  style={customPrimaryColor ? { backgroundColor: customPrimaryColor } : undefined}
                  className="w-full flex items-center justify-center gap-2 rounded-lg bg-[#2563eb] hover:bg-[#1d4ed8] disabled:opacity-50 px-4 py-2.5 text-sm font-semibold text-white transition-colors"
                >
                  <ShieldCheck className="w-4 h-4" />
                  {busy ? t('auth.wait') : t('auth.mfaVerifyCode')}
                </button>
              </form>
            )}

            {mfaState.activeMethod === 'recovery_code' && (
              <form onSubmit={handleVerifyRecovery} className="space-y-3">
                <div>
                  <label
                    htmlFor="auth-mfa-recovery"
                    className="block text-xs font-medium text-slate-300 mb-1.5"
                  >
                    {t('auth.mfaRecoveryLabel')}
                  </label>
                  <input
                    id="auth-mfa-recovery"
                    aria-label="Codice di recupero"
                    type="text"
                    required
                    value={recoveryCode}
                    onChange={(e) => setRecoveryCode(e.target.value.toUpperCase())}
                    placeholder="XXXX-XXXX"
                    className="w-full rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-3.5 py-2.5 text-center font-mono text-base tracking-widest text-white placeholder:text-slate-500 focus:border-blue-500 focus:outline-none transition-colors"
                  />
                </div>
                <button
                  type="submit"
                  disabled={busy || recoveryCode.trim().length < 8}
                  style={customPrimaryColor ? { backgroundColor: customPrimaryColor } : undefined}
                  className="w-full flex items-center justify-center gap-2 rounded-lg bg-[#2563eb] hover:bg-[#1d4ed8] disabled:opacity-50 px-4 py-2.5 text-sm font-semibold text-white transition-colors"
                >
                  <KeyRound className="w-4 h-4" />
                  {busy ? t('auth.wait') : t('auth.mfaVerifyCode')}
                </button>
              </form>
            )}

            <button
              type="button"
              onClick={() => {
                setMfaState(null);
                setError('');
                setOtpCode('');
                setRecoveryCode('');
              }}
              className="w-full inline-flex items-center justify-center gap-1.5 rounded-lg border border-slate-700 px-3 py-2 text-xs font-semibold text-slate-300 hover:bg-slate-800 hover:text-white transition-colors"
            >
              <ArrowLeft className="w-3.5 h-3.5" />
              {t('auth.mfaBackToLogin')}
            </button>
          </div>
        ) : (
          <>
            <form onSubmit={handleSubmit} className="space-y-4">
              {needsSetup && (
                <>
                  <div>
                    <label
                      htmlFor="auth-workspace-name"
                      className="block text-xs font-medium text-slate-300 mb-1.5"
                    >
                      {t('auth.workspaceName')}
                    </label>
                    <input
                      id="auth-workspace-name"
                      type="text"
                      required
                      value={workspaceName}
                      onChange={(e) => setWorkspaceName(e.target.value)}
                      className="w-full rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-3.5 py-2.5 text-sm text-white placeholder:text-slate-500 focus:border-blue-500 focus:outline-none transition-colors"
                    />
                  </div>
                  <div>
                    <label
                      htmlFor="auth-admin-name"
                      className="block text-xs font-medium text-slate-300 mb-1.5"
                    >
                      {t('auth.adminName')}
                    </label>
                    <input
                      id="auth-admin-name"
                      type="text"
                      required
                      value={name}
                      onChange={(e) => setName(e.target.value)}
                      className="w-full rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-3.5 py-2.5 text-sm text-white placeholder:text-slate-500 focus:border-blue-500 focus:outline-none transition-colors"
                    />
                  </div>
                </>
              )}

              <div>
                <label
                  htmlFor="auth-email"
                  className="block text-xs font-medium text-slate-300 mb-1.5"
                >
                  {t('auth.email')}
                </label>
                <input
                  id="auth-email"
                  type="email"
                  required
                  autoComplete={needsSetup ? 'email' : 'username webauthn'}
                  value={email}
                  onChange={(e) => setEmail(e.target.value)}
                  placeholder="admin@azienda.it"
                  className="w-full rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-3.5 py-2.5 text-sm text-white placeholder:text-slate-500 focus:border-blue-500 focus:outline-none transition-colors"
                />
              </div>

              <div>
                <label
                  htmlFor="auth-password"
                  className="block text-xs font-medium text-slate-300 mb-1.5"
                >
                  {t('auth.password')}
                </label>
                <input
                  id="auth-password"
                  type="password"
                  required
                  autoComplete={needsSetup ? 'new-password' : 'current-password'}
                  minLength={8}
                  value={password}
                  onChange={(e) => setPassword(e.target.value)}
                  placeholder="Minimo 8 caratteri"
                  className="w-full rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-3.5 py-2.5 text-sm text-white placeholder:text-slate-500 focus:border-blue-500 focus:outline-none transition-colors"
                />
              </div>

              <button
                type="submit"
                disabled={busy}
                style={customPrimaryColor ? { backgroundColor: customPrimaryColor } : undefined}
                className="w-full flex items-center justify-center gap-2 rounded-lg bg-[#2563eb] hover:bg-[#1d4ed8] disabled:opacity-50 px-4 py-2.5 text-sm font-semibold text-white transition-colors"
              >
                <ShieldCheck className="w-4 h-4" />
                {busy ? t('auth.wait') : needsSetup ? t('auth.setupSubmit') : t('auth.loginSubmit')}
              </button>
            </form>

            {!needsSetup && (
              <div className="mt-4 space-y-3">
                <div className="flex items-center gap-3">
                  <div className="h-px flex-1 bg-slate-800" />
                  <span className="text-[11px] font-medium text-slate-400">
                    {t('auth.orDivider')}
                  </span>
                  <div className="h-px flex-1 bg-slate-800" />
                </div>
                <button
                  type="button"
                  disabled={busy}
                  onClick={handlePasswordlessPasskey}
                  className="w-full flex items-center justify-center gap-2 rounded-lg border border-slate-700 bg-[var(--ws-recessed)] hover:bg-slate-800 disabled:opacity-50 px-4 py-2.5 text-sm font-semibold text-slate-200 transition-colors"
                >
                  <Fingerprint className="w-4 h-4 text-blue-400" />
                  {t('auth.passkeyLogin')}
                </button>
              </div>
            )}
          </>
        )}

        {!needsSetup && !mfaState && managedBilling && (!branding?.brand_name || branding.brand_name === 'WhySignage') && (
          <p className="mt-5 pt-4 border-t border-slate-800/80 text-center text-xs text-slate-400">
            Nuovo su WhySignage Cloud?{' '}
            <a href="/cloud/signup" className="font-semibold text-blue-400 hover:text-blue-300 underline-offset-2 hover:underline">
              Crea un workspace
            </a>
          </p>
        )}
      </div>
    </div>
  );
};
