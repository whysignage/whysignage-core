import React, { useEffect, useState } from 'react';
import { KeyRound, ShieldCheck } from 'lucide-react';
import { api, setStoredToken } from '../api';
import { ThemeSwitcher } from '../theme';
import type { PublicSSOProvider, TenantBranding } from '../types';
import { WhySignageLogo } from './WhySignageLogo';

interface AuthViewProps {
  needsSetup: boolean;
  onAuthenticated: () => void;
}

export const AuthView: React.FC<AuthViewProps> = ({ needsSetup, onAuthenticated }) => {
  const [email, setEmail] = useState('');
  const [name, setName] = useState('Amministratore');
  const [workspaceName, setWorkspaceName] = useState('WhySignage Studio');
  const [password, setPassword] = useState('');
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  const [branding, setBranding] = useState<TenantBranding | null>(null);
  const [ssoProviders, setSsoProviders] = useState<PublicSSOProvider[]>([]);

  useEffect(() => {
    const host = typeof window !== 'undefined' ? window.location.hostname : '';
    api.getPublicBranding(host).then(setBranding).catch(() => {});
    api.listPublicSsoProviders().then(setSsoProviders).catch(() => {});
  }, []);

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
      <div className="w-full max-w-md flex justify-end mb-3">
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
              className="h-24 w-auto rounded-xl border border-slate-800/80 shadow-sm"
              style={customPrimaryColor ? { borderColor: customPrimaryColor } : undefined}
            />
            <h1 className="sr-only">{branding?.brand_name || 'WhySignage'}</h1>
            <p className="text-xs text-slate-400 leading-relaxed">
              {branding?.subtitle || 'Open-Source Multi-Zone Digital Signage'}
            </p>
          </div>
        )}

        <h2 className="text-base font-semibold text-white mb-1.5">
          {needsSetup ? 'Configurazione Iniziale Server' : 'Accedi alla Dashboard'}
        </h2>
        <p className="text-sm text-slate-400 mb-6 max-w-[36ch] leading-relaxed">
          {needsSetup
            ? 'Crea il primo account Super Admin per gestire la flotta schermi.'
            : 'Inserisci le tue credenziali per gestire schermi, contenuti e layout.'}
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
                  Nome Organizzazione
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
                  Nome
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
              Email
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
              Password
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
            {busy ? 'Attendere...' : needsSetup ? 'Inizializza Server' : 'Accedi'}
          </button>
        </form>

        {!needsSetup && ssoProviders.length > 0 && (
          <div className="mt-6 pt-5 border-t border-slate-800 space-y-2.5">
            <div className="text-xs text-slate-400 text-center">Enterprise Single Sign-On</div>
            {ssoProviders.map((prov) => (
              <a
                key={prov.id}
                href={`/api/v1/auth/sso/oidc/${encodeURIComponent(prov.id)}/start`}
                className="w-full flex items-center justify-center gap-2 rounded-lg border border-slate-700 bg-[var(--ws-recessed)] hover:border-blue-500 px-3 py-2 text-xs font-medium text-slate-200 transition-colors"
              >
                <KeyRound className="w-3.5 h-3.5 text-blue-400" />
                Accedi con {prov.name} ({prov.kind.toUpperCase()})
              </a>
            ))}
          </div>
        )}
      </div>
    </div>
  );
};
