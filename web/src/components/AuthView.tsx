import React, { useEffect, useState } from 'react';
import { KeyRound, ShieldCheck } from 'lucide-react';
import { api, setStoredToken } from '../api';
import { LocaleCode, SUPPORTED_LOCALES, useI18n } from '../i18n';
import { ThemeSwitcher } from '../theme';
import type { PublicSSOProvider, TenantBranding } from '../types';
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
  const [ssoProviders, setSsoProviders] = useState<PublicSSOProvider[]>([]);
  const [activeSsoPanel, setActiveSsoPanel] = useState<{
    id: string;
    kind: 'ldap' | 'saml';
    name: string;
  } | null>(null);
  const [ldapUser, setLdapUser] = useState('');
  const [ldapPass, setLdapPass] = useState('');
  const [samlResponse, setSamlResponse] = useState('');

  useEffect(() => {
    const host = typeof window !== 'undefined' ? window.location.hostname : '';
    api.getPublicBranding(host).then(setBranding).catch(() => {});
    api.listPublicSsoProviders(host).then(setSsoProviders).catch(() => {});

    if (typeof window !== 'undefined') {
      const hashRaw = window.location.hash.replace(/^#/, '');
      if (hashRaw) {
        const hashParams = new URLSearchParams(hashRaw);
        const ssoToken = hashParams.get('sso_token');
        const ssoError = hashParams.get('sso_error');
        if (ssoError) {
          window.history.replaceState({}, document.title, window.location.pathname + window.location.search);
          setError(ssoError);
        } else if (ssoToken) {
          window.history.replaceState({}, document.title, window.location.pathname + window.location.search);
          setStoredToken(ssoToken);
          onAuthenticated();
          return;
        }
      }

      const qs = new URLSearchParams(window.location.search);
      const code = qs.get('code');
      const state = qs.get('state');
      const pendingRaw = sessionStorage.getItem('whysignage_oidc_pending');
      if (code && state && pendingRaw) {
        try {
          const pending = JSON.parse(pendingRaw) as {
            providerId: string;
            state: string;
            codeVerifier: string;
          };
          if (pending.providerId && pending.state === state) {
            setBusy(true);
            api
              .completeOidcCallback(pending.providerId, {
                code,
                state,
                code_verifier: pending.codeVerifier,
              })
              .then((res) => {
                sessionStorage.removeItem('whysignage_oidc_pending');
                window.history.replaceState({}, document.title, window.location.pathname);
                setStoredToken(res.token);
                onAuthenticated();
              })
              .catch((err) => {
                setError(err instanceof Error ? err.message : 'Callback OIDC fallita');
              })
              .finally(() => setBusy(false));
          }
        } catch {
          sessionStorage.removeItem('whysignage_oidc_pending');
        }
      }
    }
  }, []);

  const handleOidcClick = async (prov: PublicSSOProvider) => {
    setError('');
    setBusy(true);
    try {
      const res = await api.startOidcLogin(prov.id);
      if (typeof sessionStorage !== 'undefined') {
        sessionStorage.setItem(
          'whysignage_oidc_pending',
          JSON.stringify({
            providerId: prov.id,
            state: res.state,
            codeVerifier: res.code_verifier,
          })
        );
      }
      if (res.authorize_url && typeof window !== 'undefined') {
        window.location.assign(res.authorize_url);
      }
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Avvio OIDC fallito');
    } finally {
      setBusy(false);
    }
  };

  const handleLdapSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!activeSsoPanel || activeSsoPanel.kind !== 'ldap') return;
    setError('');
    setBusy(true);
    try {
      const res = await api.loginWithLdap(activeSsoPanel.id, {
        username: ldapUser.trim(),
        password: ldapPass,
      });
      setStoredToken(res.token);
      onAuthenticated();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Autenticazione LDAP fallita');
    } finally {
      setBusy(false);
    }
  };

  const handleSamlSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!activeSsoPanel || activeSsoPanel.kind !== 'saml') return;
    setError('');
    setBusy(true);
    try {
      const res = await api.loginWithSaml(activeSsoPanel.id, samlResponse.trim());
      setStoredToken(res.token);
      onAuthenticated();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Verifica SAML fallita');
    } finally {
      setBusy(false);
    }
  };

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

        {!needsSetup && ssoProviders.length > 0 && (
          <div className="mt-6 pt-5 border-t border-slate-800 space-y-2.5">
            <div className="text-xs text-slate-400 text-center">Enterprise Single Sign-On</div>
            {ssoProviders.map((prov) => {
              const kind = prov.kind.toLowerCase();
              return (
                <button
                  key={prov.id}
                  type="button"
                  disabled={busy}
                  onClick={() => {
                    if (kind === 'oidc') {
                      void handleOidcClick(prov);
                    } else if (kind === 'ldap' || kind === 'saml') {
                      setActiveSsoPanel((cur) =>
                        cur?.id === prov.id ? null : { id: prov.id, kind, name: prov.name }
                      );
                    }
                  }}
                  className="w-full flex items-center justify-center gap-2 rounded-lg border border-slate-700 bg-[var(--ws-recessed)] hover:border-blue-500 px-3 py-2 text-xs font-medium text-slate-200 transition-colors"
                >
                  <KeyRound className="w-3.5 h-3.5 text-blue-400" />
                  Accedi con {prov.name} ({prov.kind.toUpperCase()})
                </button>
              );
            })}

            {activeSsoPanel?.kind === 'ldap' && (
              <form
                onSubmit={handleLdapSubmit}
                className="rounded-xl border border-slate-800 bg-slate-950/60 p-3 space-y-2 text-xs"
              >
                <div className="font-semibold text-white">Login LDAP — {activeSsoPanel.name}</div>
                <input
                  aria-label="Username LDAP"
                  required
                  value={ldapUser}
                  onChange={(e) => setLdapUser(e.target.value)}
                  placeholder="uid / username aziendale"
                  className="w-full rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-3 py-1.5 text-white"
                />
                <input
                  aria-label="Password LDAP"
                  type="password"
                  required
                  value={ldapPass}
                  onChange={(e) => setLdapPass(e.target.value)}
                  placeholder="Password LDAP"
                  className="w-full rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-3 py-1.5 text-white"
                />
                <button
                  type="submit"
                  disabled={busy}
                  className="w-full rounded-lg bg-indigo-600 hover:bg-indigo-500 py-1.5 font-semibold text-white"
                >
                  Accedi con LDAP
                </button>
              </form>
            )}

            {activeSsoPanel?.kind === 'saml' && (
              <form
                onSubmit={handleSamlSubmit}
                className="rounded-xl border border-slate-800 bg-slate-950/60 p-3 space-y-2 text-xs"
              >
                <div className="flex items-center justify-between gap-2">
                  <div className="font-semibold text-white">Asserzione SAML 2.0 — {activeSsoPanel.name}</div>
                  <a
                    href={`/api/v1/auth/sso/saml/${encodeURIComponent(activeSsoPanel.id)}/login`}
                    className="rounded-lg border border-amber-500/40 bg-amber-500/15 hover:bg-amber-500/25 px-2.5 py-1 font-semibold text-amber-200"
                  >
                    Redirect IdP SAML (SP-Initiated)
                  </a>
                </div>
                <div className="font-mono text-[11px] text-slate-400">
                  ACS: /api/v1/auth/sso/saml/{activeSsoPanel.id}/acs
                </div>
                <textarea
                  aria-label="SAMLResponse XML/Base64"
                  rows={3}
                  required
                  value={samlResponse}
                  onChange={(e) => setSamlResponse(e.target.value)}
                  placeholder="Incolla SAMLResponse (XML o Base64)"
                  className="w-full rounded-lg border border-slate-700 bg-[var(--ws-recessed)] p-2 font-mono text-white"
                />
                <button
                  type="submit"
                  disabled={busy}
                  className="w-full rounded-lg bg-amber-600 hover:bg-amber-500 py-1.5 font-semibold text-white"
                >
                  Verifica Asserzione SAML
                </button>
              </form>
            )}
          </div>
        )}
      </div>
    </div>
  );
};
