import React, { useEffect, useState } from 'react';
import { ShieldCheck } from 'lucide-react';
import { api, setStoredToken } from '../api';
import { LocaleCode, SUPPORTED_LOCALES, useI18n } from '../i18n';
import { ThemeSwitcher } from '../theme';
import type { TenantBranding } from '../types';
import { WhySignageLogo } from './WhySignageLogo';

interface AuthViewProps {
  needsSetup: boolean;
  onAuthenticated: () => void;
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

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    setError('');
    setBusy(true);
    try {
      const res = needsSetup
        ? await api.setup({ email, name, password, workspace_name: workspaceName })
        : await api.login({ email, password });
      setStoredToken(res.token);
      onAuthenticated();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Autenticazione fallita');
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
          {needsSetup ? t('auth.setupTitle') : t('auth.loginTitle')}
        </h2>
        <p className="text-sm text-slate-400 mb-6 max-w-[36ch] leading-relaxed">
          {needsSetup ? t('auth.setupSubtitle') : t('auth.loginSubtitle')}
        </p>

        {error && (
          <div
            role="alert"
            className="mb-4 rounded-xl border border-rose-500/40 bg-rose-500/10 px-3.5 py-2.5 text-sm text-rose-200"
          >
            {error}
          </div>
        )}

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
              autoComplete="email"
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

        {!needsSetup && managedBilling && (!branding?.brand_name || branding.brand_name === 'WhySignage') && (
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
