import React, { useState } from 'react';
import { KeyRound, Save, Shield, User as UserIcon, X } from 'lucide-react';
import { api } from '../api';
import { SUPPORTED_LOCALES, useI18n } from '../i18n';
import type { User } from '../types';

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

  return (
    <div
      className="fixed inset-0 z-50 flex items-center justify-center ws-backdrop p-4"
      role="dialog"
      aria-modal="true"
      aria-label="Profilo Utente"
    >
      <div className="w-full max-w-md rounded-2xl border border-slate-700 bg-[var(--ws-panel)] p-5 space-y-4 shadow-2xl">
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
              placeholder="Password attuale"
              value={currentPassword}
              onChange={(e) => setCurrentPassword(e.target.value)}
              className="w-full rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-3 py-1.5 text-white"
            />
            <div className="grid grid-cols-2 gap-2">
              <input
                aria-label="Nuova password"
                type="password"
                placeholder="Nuova password (>=8)"
                value={newPassword}
                onChange={(e) => setNewPassword(e.target.value)}
                className="rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-3 py-1.5 text-white"
              />
              <input
                aria-label="Conferma nuova password"
                type="password"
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

          <div className="flex justify-end gap-2 pt-2">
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
      </div>
    </div>
  );
};
