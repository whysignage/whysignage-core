import React, { useEffect, useState } from 'react';
import {
  Check,
  Copy,
  Fingerprint,
  KeyRound,
  Mail,
  RefreshCw,
  Save,
  Shield,
  ShieldCheck,
  Trash2,
  User as UserIcon,
  X,
} from 'lucide-react';
import { api, setStoredToken } from '../api';
import { SUPPORTED_LOCALES, useI18n } from '../i18n';
import type { AuthSecurityStatus, User } from '../types';
import { createPasskeyCredential, isPasskeySupported } from '../utils/webauthn';
import { ModalDialog } from './ModalDialog';

interface ProfileModalProps {
  user: User;
  permissions: string[];
  onClose: () => void;
  onUpdated: (user: User) => void;
  onNotify: (msg: string) => void;
}

export const ProfileModal: React.FC<ProfileModalProps> = ({
  user,
  permissions,
  onClose,
  onUpdated,
  onNotify,
}) => {
  const { t } = useI18n();
  const [name, setName] = useState(user.name || '');
  const [locale, setLocale] = useState(user.locale || 'it');
  const [uiMode, setUiMode] = useState<'' | 'easy' | 'pro'>(user.ui_mode || '');
  const [currentPassword, setCurrentPassword] = useState('');
  const [newPassword, setNewPassword] = useState('');
  const [confirmPassword, setConfirmPassword] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');

  // Account Security (Passkeys, Email OTP, Recovery Codes)
  const [security, setSecurity] = useState<AuthSecurityStatus | null>(null);
  const [secBusy, setSecBusy] = useState(false);
  const [secError, setSecError] = useState('');
  const [passkeyLabel, setPasskeyLabel] = useState('');
  const [secPassword, setSecPassword] = useState('');
  const [otpPending, setOtpPending] = useState(false);
  const [otpConfirmCode, setOtpConfirmCode] = useState('');
  const [freshRecoveryCodes, setFreshRecoveryCodes] = useState<string[] | null>(null);
  const [copiedRecovery, setCopiedRecovery] = useState(false);

  const loadSecurity = async () => {
    if (typeof api.getAuthSecurity !== 'function') return;
    try {
      const status = await api.getAuthSecurity();
      if (status) setSecurity(status);
    } catch {
      // Ignore in partial test mocks or offline preview.
    }
  };

  useEffect(() => {
    loadSecurity();
  }, []);

  const handleSave = async (e: React.FormEvent) => {
    e.preventDefault();
    setError('');
    if (newPassword && newPassword.length < 8) {
      setError('La nuova password deve contenere almeno 8 caratteri.');
      return;
    }
    if (newPassword && newPassword !== confirmPassword) {
      setError('Le due password non coincidono.');
      return;
    }
    setBusy(true);
    try {
      const res = await api.updateAuthMe({
        name: name.trim(),
        locale,
        ui_mode: uiMode,
        ...(newPassword ? { current_password: currentPassword, new_password: newPassword } : {}),
      });
      if (res.token) {
        setStoredToken(res.token);
      }
      onUpdated(res.user);
      onNotify(
        newPassword ? 'Profilo e password aggiornati' : 'Preferenze profilo salvate'
      );
      onClose();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Errore salvataggio profilo');
    } finally {
      setBusy(false);
    }
  };

  const handleAddPasskey = async () => {
    setSecError('');
    if (!isPasskeySupported()) {
      setSecError('WebAuthn / Passkey non supportato su questo browser o connessione non sicura (richiesto HTTPS o localhost).');
      return;
    }
    setSecBusy(true);
    try {
      const cleanName = passkeyLabel.trim();
      const start = await api.beginPasskeyRegister(cleanName ? { name: cleanName } : {});
      const credential = await createPasskeyCredential(start.publicKey);
      const res = await api.finishPasskeyRegister({
        challenge_id: start.challenge_id,
        name: cleanName || undefined,
        transports: credential.response.transports,
        credential,
      });
      setPasskeyLabel('');
      if (res.recovery_codes && res.recovery_codes.length > 0) {
        setFreshRecoveryCodes(res.recovery_codes);
      }
      await loadSecurity();
      onNotify(`Passkey "${res.passkey.name}" registrata`);
    } catch (err) {
      setSecError(err instanceof Error ? err.message : 'Registrazione Passkey fallita');
    } finally {
      setSecBusy(false);
    }
  };

  const handleDeletePasskey = async (id: string, label: string) => {
    setSecError('');
    setSecBusy(true);
    try {
      await api.deletePasskey(id);
      await loadSecurity();
      onNotify(`Passkey "${label}" rimossa`);
    } catch (err) {
      setSecError(err instanceof Error ? err.message : 'Rimozione Passkey fallita');
    } finally {
      setSecBusy(false);
    }
  };

  const handleTogglePasskeyMfa = async (nextVal: boolean) => {
    setSecError('');
    const pwd = secPassword || currentPassword;
    if (!nextVal && !pwd) {
      setSecError('Inserisci la password attuale nel campo Sicurezza per disattivare la 2FA.');
      return;
    }
    setSecBusy(true);
    try {
      await api.updateMfaSettings({
        passkey_mfa_enabled: nextVal,
        ...(pwd ? { current_password: pwd } : {}),
      });
      setSecPassword('');
      await loadSecurity();
      onNotify(nextVal ? '2FA con Passkey attivata' : '2FA con Passkey disattivata');
    } catch (err) {
      setSecError(err instanceof Error ? err.message : 'Aggiornamento 2FA fallito');
    } finally {
      setSecBusy(false);
    }
  };

  const handleBeginEnableEmailOtp = async () => {
    setSecError('');
    const pwd = secPassword || currentPassword;
    if (!pwd) {
      setSecError('Inserisci la password attuale nel campo Sicurezza per attivare OTP via email.');
      return;
    }
    setSecBusy(true);
    try {
      const res = await api.beginEnableEmailOtp({ current_password: pwd });
      setOtpPending(true);
      setOtpConfirmCode('');
      onNotify(`Codice OTP di verifica inviato a ${res.masked_email || user.email}`);
    } catch (err) {
      setSecError(err instanceof Error ? err.message : 'Invio codice OTP fallito');
    } finally {
      setSecBusy(false);
    }
  };

  const handleConfirmEnableEmailOtp = async () => {
    setSecError('');
    if (otpConfirmCode.trim().length !== 6) {
      setSecError('Inserisci il codice OTP a 6 cifre ricevuto via email.');
      return;
    }
    setSecBusy(true);
    try {
      const res = await api.confirmEnableEmailOtp({ code: otpConfirmCode.trim() });
      setOtpPending(false);
      setOtpConfirmCode('');
      setSecPassword('');
      if (res.recovery_codes && res.recovery_codes.length > 0) {
        setFreshRecoveryCodes(res.recovery_codes);
      }
      await loadSecurity();
      onNotify('Protezione OTP via Email attivata');
    } catch (err) {
      setSecError(err instanceof Error ? err.message : 'Verifica codice OTP fallita');
    } finally {
      setSecBusy(false);
    }
  };

  const handleDisableEmailOtp = async () => {
    setSecError('');
    const pwd = secPassword || currentPassword;
    if (!pwd) {
      setSecError('Inserisci la password attuale nel campo Sicurezza per disattivare OTP via email.');
      return;
    }
    setSecBusy(true);
    try {
      await api.updateMfaSettings({
        email_otp_enabled: false,
        current_password: pwd,
      });
      setSecPassword('');
      setOtpPending(false);
      await loadSecurity();
      onNotify('Protezione OTP via Email disattivata');
    } catch (err) {
      setSecError(err instanceof Error ? err.message : 'Disattivazione OTP Email fallita');
    } finally {
      setSecBusy(false);
    }
  };

  const handleRegenerateRecovery = async () => {
    setSecError('');
    const pwd = secPassword || currentPassword;
    if (!pwd) {
      setSecError('Inserisci la password attuale nel campo Sicurezza per rigenerare i codici di recupero.');
      return;
    }
    setSecBusy(true);
    try {
      const res = await api.regenerateRecoveryCodes({ current_password: pwd });
      setFreshRecoveryCodes(res.recovery_codes);
      setSecPassword('');
      await loadSecurity();
      onNotify('Nuovi codici di recupero generati');
    } catch (err) {
      setSecError(err instanceof Error ? err.message : 'Generazione codici di recupero fallita');
    } finally {
      setSecBusy(false);
    }
  };

  const handleCopyRecoveryCodes = () => {
    if (!freshRecoveryCodes || !navigator.clipboard) return;
    navigator.clipboard.writeText(freshRecoveryCodes.join('\n')).catch(() => {});
    setCopiedRecovery(true);
    setTimeout(() => setCopiedRecovery(false), 1800);
  };

  return (
    <ModalDialog
      ariaLabel="Profilo Utente"
      onClose={busy || secBusy ? undefined : onClose}
      closeOnBackdrop
    >
      <div className="w-full max-w-lg max-h-[90vh] overflow-y-auto rounded-2xl border border-slate-700 bg-[var(--ws-panel)] p-5 space-y-4 shadow-2xl">
        <div className="flex items-center justify-between gap-2">
          <div className="flex items-center gap-2.5">
            <div className="h-9 w-9 rounded-lg bg-blue-600/15 border border-blue-500/35 flex items-center justify-center text-blue-400">
              <UserIcon className="w-4 h-4" />
            </div>
            <div>
              <h3 className="text-sm font-bold text-white">{t('profile.title')}</h3>
              <p className="text-[11px] text-slate-400">{user.email}</p>
            </div>
          </div>
          <button
            type="button"
            aria-label={t('app.profile')}
            onClick={onClose}
            className="rounded-lg p-1.5 text-slate-400 hover:bg-slate-800 hover:text-white"
          >
            <X className="w-4 h-4" />
          </button>
        </div>

        <div className="rounded-xl border border-slate-800 bg-[var(--ws-recessed)] p-3 text-xs space-y-1.5">
          <div className="flex items-center justify-between">
            <span className="text-slate-400 flex items-center gap-1.5">
              <Shield className="w-3.5 h-3.5 text-blue-400" /> {t('profile.role')}
            </span>
            <span className="rounded-full bg-blue-600/20 border border-blue-500/40 px-2 py-0.5 font-semibold text-blue-300">
              {user.role}
            </span>
          </div>
          <div className="text-[11px] text-slate-400">
            Permessi attivi:{' '}
            <span className="font-mono text-slate-200">
              {permissions.includes('*') ? '* (accesso completo)' : permissions.join(', ')}
            </span>
          </div>
        </div>

        <form onSubmit={handleSave} className="space-y-3 text-xs">
          <div className="grid grid-cols-1 sm:grid-cols-2 gap-2.5">
            <label className="block text-slate-400">
              {t('profile.displayName')}
              <input
                aria-label="Nome Profilo"
                type="text"
                value={name}
                onChange={(e) => setName(e.target.value)}
                className="mt-1 w-full rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-3 py-1.5 text-white"
              />
            </label>
            <label className="block text-slate-400">
              {t('profile.locale')}
              <select
                aria-label="Lingua Profilo"
                value={locale}
                onChange={(e) => setLocale(e.target.value)}
                className="mt-1 w-full rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-2.5 py-1.5 text-white"
              >
                {SUPPORTED_LOCALES.map((loc) => (
                  <option key={loc.code} value={loc.code}>
                    {loc.profileLabel}
                  </option>
                ))}
              </select>
            </label>
          </div>

          <label className="block text-slate-400">
            {t('profile.uiMode')}
            <select
              aria-label="Modalità UI Personale"
              value={uiMode}
              onChange={(e) => setUiMode(e.target.value as '' | 'easy' | 'pro')}
              className="mt-1 w-full rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-2.5 py-1.5 text-white"
            >
              <option value="">Default workspace</option>
              <option value="easy">Easy Mode</option>
              <option value="pro">Pro Mode</option>
            </select>
          </label>

          <div className="pt-2 border-t border-slate-800 space-y-2">
            <div className="font-semibold text-slate-200 flex items-center gap-1.5">
              <KeyRound className="w-3.5 h-3.5 text-amber-400" /> Cambio Password (opzionale)
            </div>
            <input
              aria-label="Password attuale"
              type="password"
              autoComplete="current-password"
              placeholder="Password attuale"
              value={currentPassword}
              onChange={(e) => setCurrentPassword(e.target.value)}
              className="w-full rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-3 py-1.5 text-white"
            />
            <div className="grid grid-cols-2 gap-2">
              <input
                aria-label="Nuova password"
                type="password"
                autoComplete="new-password"
                placeholder="Nuova password (>=8)"
                value={newPassword}
                onChange={(e) => setNewPassword(e.target.value)}
                className="rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-3 py-1.5 text-white"
              />
              <input
                aria-label="Conferma nuova password"
                type="password"
                autoComplete="new-password"
                placeholder="Conferma password"
                value={confirmPassword}
                onChange={(e) => setConfirmPassword(e.target.value)}
                className="rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-3 py-1.5 text-white"
              />
            </div>
          </div>

          {error && (
            <div className="rounded-lg border border-rose-500/50 bg-rose-500/10 px-3 py-2 text-rose-300">
              {error}
            </div>
          )}

          <div className="flex justify-end gap-2 pt-1">
            <button
              type="button"
              onClick={onClose}
              className="rounded-lg border border-slate-700 px-3 py-1.5 font-semibold text-slate-300"
            >
              {t('profile.cancel')}
            </button>
            <button
              type="submit"
              disabled={busy}
              className="inline-flex items-center gap-1.5 rounded-lg bg-[#2563eb] hover:bg-[#1d4ed8] disabled:opacity-50 px-4 py-1.5 font-semibold text-white"
            >
              <Save className="w-3.5 h-3.5" />
              {t('profile.save')}
            </button>
          </div>
        </form>

        {/* Account Security: Passkeys (WebAuthn), Email OTP (SMTP), Recovery Codes */}
        {security && (
          <div className="pt-4 border-t border-slate-800 space-y-4 text-xs">
            <div className="flex items-center justify-between gap-2">
              <h4 className="font-semibold text-white flex items-center gap-1.5">
                <ShieldCheck className="w-4 h-4 text-emerald-400" />
                {t('profile.securityTitle')}
              </h4>
              <span
                className={`rounded-full px-2 py-0.5 text-[10px] font-semibold border ${
                  security.mfa_active
                    ? 'border-emerald-500/40 bg-emerald-500/15 text-emerald-300'
                    : 'border-slate-700 bg-[var(--ws-recessed)] text-slate-400'
                }`}
              >
                {security.mfa_active ? '2FA Attiva' : 'Solo Password'}
              </span>
            </div>

            {secError && (
              <div
                role="alert"
                className="rounded-lg border border-rose-500/50 bg-rose-500/10 px-3 py-2 text-rose-300"
              >
                {secError}
              </div>
            )}

            {/* Passkeys */}
            <div className="space-y-2">
              <div className="flex items-center justify-between gap-2">
                <span className="font-semibold text-slate-200 flex items-center gap-1.5">
                  <Fingerprint className="w-3.5 h-3.5 text-blue-400" />
                  {t('profile.passkeysTitle')}
                </span>
                <span className="font-mono text-[11px] text-slate-400">
                  {security.passkeys.length}
                </span>
              </div>

              {security.passkeys.length === 0 ? (
                <p className="text-[11px] text-slate-400">{t('profile.passkeysEmpty')}</p>
              ) : (
                <div className="space-y-1.5">
                  {security.passkeys.map((pk) => (
                    <div
                      key={pk.id}
                      className="flex items-center justify-between gap-2 rounded-lg border border-slate-800 bg-[var(--ws-recessed)] px-3 py-2"
                    >
                      <div className="min-w-0">
                        <div className="font-semibold text-white truncate">{pk.name}</div>
                        <div className="text-[10px] text-slate-400 font-mono">
                          {pk.backup_eligible ? 'Synced Passkey' : 'Hardware Key'}
                          {pk.last_used_at ? ` · ultimo uso ${pk.last_used_at.slice(0, 10)}` : ''}
                        </div>
                      </div>
                      <button
                        type="button"
                        disabled={secBusy}
                        aria-label={`Elimina passkey ${pk.name}`}
                        onClick={() => handleDeletePasskey(pk.id, pk.name)}
                        className="rounded-md p-1 text-slate-400 hover:text-rose-400 hover:bg-slate-800 disabled:opacity-50"
                      >
                        <Trash2 className="w-3.5 h-3.5" />
                      </button>
                    </div>
                  ))}
                </div>
              )}

              <div className="flex gap-2">
                <input
                  aria-label="Nome nuova Passkey"
                  type="text"
                  placeholder="Nome dispositivo (es. MacBook Touch ID)"
                  value={passkeyLabel}
                  onChange={(e) => setPasskeyLabel(e.target.value)}
                  className="flex-1 rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-3 py-1.5 text-white placeholder:text-slate-500"
                />
                <button
                  type="button"
                  disabled={secBusy}
                  onClick={handleAddPasskey}
                  className="inline-flex items-center gap-1.5 rounded-lg bg-[#2563eb] hover:bg-[#1d4ed8] disabled:opacity-50 px-3 py-1.5 font-semibold text-white shrink-0"
                >
                  <Fingerprint className="w-3.5 h-3.5" />
                  {t('profile.passkeysAdd')}
                </button>
              </div>

              {security.passkeys.length > 0 && (
                <label className="flex items-center gap-2 text-[11px] text-slate-300 pt-0.5">
                  <input
                    type="checkbox"
                    disabled={secBusy}
                    checked={security.passkey_mfa_enabled}
                    onChange={(e) => handleTogglePasskeyMfa(e.target.checked)}
                  />
                  {t('profile.passkeyRequire2fa')}
                </label>
              )}
            </div>

            {/* Password confirmation input for sensitive MFA mutations */}
            <div className="pt-2 border-t border-slate-800/80 space-y-2">
              <label className="block text-[11px] text-slate-400">
                Conferma password attuale (per attivare/disattivare OTP Email, disattivare 2FA o rigenerare codici)
                <input
                  aria-label="Password conferma sicurezza"
                  type="password"
                  autoComplete="current-password"
                  placeholder="Password attuale"
                  value={secPassword}
                  onChange={(e) => setSecPassword(e.target.value)}
                  className="mt-1 w-full rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-3 py-1.5 text-white placeholder:text-slate-500"
                />
              </label>
            </div>

            {/* Email OTP via SMTP */}
            <div className="pt-2 border-t border-slate-800/80 space-y-2">
              <div className="flex items-center justify-between gap-2">
                <span className="font-semibold text-slate-200 flex items-center gap-1.5">
                  <Mail className="w-3.5 h-3.5 text-sky-400" />
                  {t('profile.emailOtpTitle')}
                </span>
                <span
                  className={`rounded-full px-2 py-0.5 text-[10px] font-semibold border ${
                    security.email_otp_enabled
                      ? 'border-emerald-500/40 bg-emerald-500/15 text-emerald-300'
                      : security.smtp_configured
                      ? 'border-sky-500/40 bg-sky-500/15 text-sky-300'
                      : 'border-amber-500/40 bg-amber-500/15 text-amber-300'
                  }`}
                >
                  {security.email_otp_enabled
                    ? 'Attivo'
                    : security.smtp_configured
                    ? 'SMTP Pronto'
                    : 'SMTP Non Configurato'}
                </span>
              </div>

              {!security.smtp_configured && !security.email_otp_enabled && (
                <p className="text-[11px] text-amber-300">{t('profile.smtpNotReady')}</p>
              )}

              {security.email_otp_enabled ? (
                <button
                  type="button"
                  disabled={secBusy}
                  onClick={handleDisableEmailOtp}
                  className="rounded-lg border border-rose-500/40 bg-rose-500/10 hover:bg-rose-500/20 disabled:opacity-50 px-3 py-1.5 font-semibold text-rose-300"
                >
                  {t('profile.emailOtpDisable')}
                </button>
              ) : (
                <div className="space-y-2">
                  <button
                    type="button"
                    disabled={secBusy || !security.smtp_configured}
                    onClick={handleBeginEnableEmailOtp}
                    className="inline-flex items-center gap-1.5 rounded-lg bg-sky-600 hover:bg-sky-500 disabled:opacity-50 px-3 py-1.5 font-semibold text-white"
                  >
                    <Mail className="w-3.5 h-3.5" />
                    {t('profile.emailOtpEnable')}
                  </button>

                  {otpPending && (
                    <div className="flex gap-2">
                      <input
                        aria-label="Codice conferma attivazione OTP"
                        type="text"
                        inputMode="numeric"
                        autoComplete="one-time-code"
                        maxLength={6}
                        placeholder="Codice 6 cifre"
                        value={otpConfirmCode}
                        onChange={(e) =>
                          setOtpConfirmCode(e.target.value.replace(/\D/g, '').slice(0, 6))
                        }
                        className="flex-1 rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-3 py-1.5 font-mono tracking-widest text-white"
                      />
                      <button
                        type="button"
                        disabled={secBusy || otpConfirmCode.length !== 6}
                        onClick={handleConfirmEnableEmailOtp}
                        className="rounded-lg bg-emerald-600 hover:bg-emerald-500 disabled:opacity-50 px-3 py-1.5 font-semibold text-white"
                      >
                        {t('profile.emailOtpConfirm')}
                      </button>
                    </div>
                  )}
                </div>
              )}
            </div>

            {/* Recovery Codes */}
            <div className="pt-2 border-t border-slate-800/80 space-y-2">
              <div className="flex items-center justify-between gap-2">
                <span className="font-semibold text-slate-200 flex items-center gap-1.5">
                  <KeyRound className="w-3.5 h-3.5 text-amber-400" />
                  {t('profile.recoveryTitle')}
                </span>
                <span className="font-mono text-[11px] text-slate-400">
                  {security.recovery_codes_remaining} disponibili
                </span>
              </div>

              <button
                type="button"
                disabled={secBusy || (!security.email_otp_enabled && security.passkeys.length === 0)}
                onClick={handleRegenerateRecovery}
                className="inline-flex items-center gap-1.5 rounded-lg border border-slate-700 bg-[var(--ws-recessed)] hover:bg-slate-800 disabled:opacity-50 px-3 py-1.5 font-semibold text-slate-200"
              >
                <RefreshCw className="w-3.5 h-3.5" />
                {t('profile.recoveryRegenerate')}
              </button>

              {freshRecoveryCodes && freshRecoveryCodes.length > 0 && (
                <div className="rounded-xl border border-amber-500/40 bg-amber-500/10 p-3 space-y-2">
                  <div className="flex items-center justify-between gap-2">
                    <span className="text-[11px] font-semibold text-amber-200">
                      {t('profile.recoveryOnceHint')}
                    </span>
                    <button
                      type="button"
                      onClick={handleCopyRecoveryCodes}
                      className="inline-flex items-center gap-1 rounded-md border border-amber-500/40 px-2 py-0.5 text-[10px] font-semibold text-amber-200 hover:bg-amber-500/20 shrink-0"
                    >
                      {copiedRecovery ? <Check className="w-3 h-3" /> : <Copy className="w-3 h-3" />}
                      {copiedRecovery ? 'Copiati' : 'Copia'}
                    </button>
                  </div>
                  <div className="grid grid-cols-2 gap-1.5 font-mono text-xs text-white">
                    {freshRecoveryCodes.map((code) => (
                      <div
                        key={code}
                        className="rounded border border-slate-700 bg-[var(--ws-recessed)] px-2 py-1 text-center tracking-wider"
                      >
                        {code}
                      </div>
                    ))}
                  </div>
                </div>
              )}
            </div>
          </div>
        )}
      </div>
    </ModalDialog>
  );
};
