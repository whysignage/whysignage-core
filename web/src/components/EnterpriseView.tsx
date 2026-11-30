import React, { useEffect, useState } from 'react';
import { Building2, Cpu, CreditCard, KeyRound, Palette, Plus, ShieldCheck, Trash2, X } from 'lucide-react';
import { api, setStoredToken } from '../api';
import { type LocaleCode, SUPPORTED_LOCALES } from '../i18n';
import type {
  BillingSummary,
  EdgeAISummary,
  EnterpriseLicenseRecord,
  SSOProviderRecord,
  TenantBranding,
  TenantSummary,
} from '../types';
import { WhySignageLogo } from './WhySignageLogo';

interface EnterpriseViewProps {
  activeWorkspaceId?: string;
  onRefresh: () => Promise<void>;
  onNotify: (msg: string) => void;
}

export const EnterpriseView: React.FC<EnterpriseViewProps> = ({
  activeWorkspaceId,
  onRefresh,
  onNotify,
}) => {
  const [tenants, setTenants] = useState<TenantSummary[]>([]);
  const [branding, setBranding] = useState<TenantBranding>({
    workspace_id: 'ws-default',
    domain: '',
    brand_name: 'WhySignage',
    subtitle: 'Open-Source Multi-Zone Digital Signage',
    logo_url: '',
    primary_color: '#6366f1',
    hide_powered_by: false,
  });
  const [providers, setProviders] = useState<SSOProviderRecord[]>([]);
  const [license, setLicense] = useState<EnterpriseLicenseRecord | null>(null);
  const [edgeAi, setEdgeAi] = useState<EdgeAISummary | null>(null);
  const [billing, setBilling] = useState<BillingSummary | null>(null);
  const [quotaTenantId, setQuotaTenantId] = useState('');
  const [planTier, setPlanTier] = useState('pro');
  const [maxDevices, setMaxDevices] = useState(25);
  const [maxStorageMb, setMaxStorageMb] = useState(10240);
  const [maxUsers, setMaxUsers] = useState(10);
  const [priceCents, setPriceCents] = useState(4900);
  const [billingEmail, setBillingEmail] = useState('');
  const [billingStatus, setBillingStatus] = useState<'active' | 'trial' | 'past_due' | 'suspended'>('active');

  const [tenantName, setTenantName] = useState('');
  const [tenantLocale, setTenantLocale] = useState<LocaleCode>('it');
  const [ssoKind, setSsoKind] = useState<'oidc' | 'saml' | 'ldap'>('oidc');
  const [ssoName, setSsoName] = useState('Keycloak Enterprise');
  const [ssoAuthUrl, setSsoAuthUrl] = useState('https://idp.example.local/authorize');
  const [ssoTokenUrl, setSsoTokenUrl] = useState('https://idp.example.local/token');
  const [ssoUserinfoUrl, setSsoUserinfoUrl] = useState('https://idp.example.local/userinfo');
  const [ssoClientId, setSsoClientId] = useState('whysignage-web');
  const [ssoClientSecret, setSsoClientSecret] = useState('');
  const [ssoRedirectUri, setSsoRedirectUri] = useState('https://signage.example.local/sso/callback');
  const [ssoJwksUrl, setSsoJwksUrl] = useState('');
  const [samlEntityId, setSamlEntityId] = useState('urn:whysignage:sp');
  const [samlIdpSsoUrl, setSamlIdpSsoUrl] = useState('');
  const [samlCertPem, setSamlCertPem] = useState('');
  const [ldapAddress, setLdapAddress] = useState('ldap.corp.local:636');
  const [ldapBaseDn, setLdapBaseDn] = useState('dc=corp,dc=local');
  const [ldapUserDnTpl, setLdapUserDnTpl] = useState('uid=%s,ou=users,dc=corp,dc=local');
  const [ldapEmailDomain, setLdapEmailDomain] = useState('corp.local');
  const [ldapUseTls, setLdapUseTls] = useState(true);

  const [licenseModalOpen, setLicenseModalOpen] = useState(false);
  const [licClaimsB64, setLicClaimsB64] = useState('');
  const [licSignatureB64, setLicSignatureB64] = useState('');
  const [licPublicKeyB64, setLicPublicKeyB64] = useState('');
  const [licError, setLicError] = useState('');

  const loadAll = async () => {
    const [t, b, p, l, ai, bill] = await Promise.all([
      api.listTenants().catch(() => []),
      (activeWorkspaceId
        ? api.getPublicBranding({ workspaceId: activeWorkspaceId })
        : api.getPublicBranding()
      ).catch(() => null),
      api.listSsoProviders().catch(() => []),
      api.getEnterpriseLicense().catch(() => null),
      api.getEdgeAiSummary().catch(() => null),
      api.getBillingSummary().catch(() => null),
    ]);
    setTenants(t);
    if (b) setBranding(b);
    setProviders(p);
    setLicense(l);
    setEdgeAi(ai);
    setBilling(bill);
    if (t.length > 0 && !quotaTenantId) setQuotaTenantId(t[0].id);
  };

  const hydrateQuotaRow = (
    tenantId: string,
    summary: BillingSummary | null,
    includeCoreDefaults: boolean
  ) => {
    const row = summary?.tenants?.find((t) => t.workspace_id === tenantId);
    if (!row) return;
    if (includeCoreDefaults) {
      if (row.plan_tier) setPlanTier(row.plan_tier);
      if (typeof row.max_devices === 'number') setMaxDevices(row.max_devices);
      if (typeof row.max_storage_mb === 'number') setMaxStorageMb(row.max_storage_mb);
      if (typeof row.monthly_price_cents === 'number') setPriceCents(row.monthly_price_cents);
    }
    if (typeof row.max_users === 'number' && row.max_users > 0) setMaxUsers(row.max_users);
    if (row.billing_email) setBillingEmail(row.billing_email);
    const st = row.billing_status;
    setBillingStatus(
      st === 'trial' || st === 'past_due' || st === 'suspended' ? st : 'active'
    );
  };

  useEffect(() => {
    void loadAll();
  }, [activeWorkspaceId]);

  useEffect(() => {
    if (!quotaTenantId || !billing?.tenants) return;
    hydrateQuotaRow(quotaTenantId, billing, false);
  }, [quotaTenantId, billing]);

  const handleCreateTenant = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!tenantName.trim()) return;
    await api.createTenant({ name: tenantName.trim(), locale: tenantLocale });
    setTenantName('');
    onNotify('Nuovo tenant multi-organizzazione creato.');
    await loadAll();
  };

  const handleSwitchTenant = async (id: string) => {
    const res = await api.switchTenant(id);
    setStoredToken(res.token);
    onNotify(`Contesto cambiato su tenant ${res.workspace.name}`);
    await onRefresh();
    await loadAll();
  };

  const handleSaveBranding = async (e: React.FormEvent) => {
    e.preventDefault();
    const saved = await api.updateBranding(branding);
    setBranding(saved);
    onNotify('White-Label Branding aggiornato.');
    await onRefresh();
  };

  const handleCreateSso = async (e: React.FormEvent) => {
    e.preventDefault();
    let config: Record<string, unknown>;
    if (ssoKind === 'oidc') {
      config = {
        authorize_url: ssoAuthUrl,
        token_url: ssoTokenUrl,
        userinfo_url: ssoUserinfoUrl,
        client_id: ssoClientId,
        client_secret: ssoClientSecret,
        redirect_uri: ssoRedirectUri,
        ...(ssoJwksUrl.trim() ? { jwks_url: ssoJwksUrl.trim() } : {}),
      };
    } else if (ssoKind === 'saml') {
      config = {
        entity_id: samlEntityId,
        ...(samlIdpSsoUrl.trim() ? { idp_sso_url: samlIdpSsoUrl.trim() } : {}),
        idp_cert_pem: samlCertPem,
      };
    } else {
      config = {
        address: ldapAddress,
        base_dn: ldapBaseDn,
        user_dn_template: ldapUserDnTpl,
        email_domain: ldapEmailDomain,
        use_tls: ldapUseTls,
      };
    }
    await api.createSsoProvider({
      kind: ssoKind,
      name: ssoName,
      config,
    });
    onNotify('Provider SSO aggiunto.');
    await loadAll();
  };

  const handleActivateLicense = async (e: React.FormEvent) => {
    e.preventDefault();
    setLicError('');
    try {
      const res = await api.activateEnterpriseLicense({
        claims_b64: licClaimsB64.trim(),
        signature_b64: licSignatureB64.trim(),
        public_key_b64: licPublicKeyB64.trim(),
      });
      setLicense(res.record);
      setLicenseModalOpen(false);
      onNotify(`Licenza ${res.record.tier.toUpperCase()} attivata per ${res.record.org_name}.`);
      await loadAll();
    } catch (err) {
      setLicError((err as Error).message);
    }
  };

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h2 className="text-xl font-bold text-white flex items-center gap-2">
            <ShieldCheck className="w-5 h-5 text-indigo-400" />
            Enterprise Open Core, Multi-Tenancy & AI Edge Analytics
          </h2>
          <p className="text-sm text-slate-400">
            Isolamento multi-tenant, White-Label Branding, Enterprise SSO (OIDC/SAML/LDAP) e telemetria AI edge anonima GDPR-safe.
          </p>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          {license && license.tier && (
            <div className="px-3 py-1.5 rounded-full border border-indigo-500/40 bg-indigo-500/10 text-xs text-indigo-300 font-semibold">
              Licenza: {license.org_name} ({license.tier.toUpperCase()})
            </div>
          )}
          <button
            type="button"
            onClick={() => {
              setLicError('');
              setLicenseModalOpen(true);
            }}
            className="px-3 py-1.5 rounded-lg bg-indigo-600 hover:bg-indigo-500 text-xs font-semibold text-white"
          >
            Attiva Licenza Ed25519
          </button>
        </div>
      </div>

      <div className="grid grid-cols-1 lg:grid-cols-2 gap-6">
        {/* Multi-Tenancy */}
        <section className="rounded-xl border border-slate-800 bg-slate-900/70 p-4 space-y-4">
          <h3 className="font-semibold text-white flex items-center gap-2">
            <Building2 className="w-4 h-4 text-sky-400" /> Portale Multi-Tenant Cloud
          </h3>
          <form onSubmit={handleCreateTenant} className="flex flex-wrap gap-2">
            <input
              value={tenantName}
              onChange={(e) => setTenantName(e.target.value)}
              placeholder="Nuova organizzazione tenant..."
              className="flex-1 min-w-[10rem] bg-slate-950 border border-slate-700 rounded-lg px-3 py-1.5 text-sm text-white"
            />
            <select
              aria-label="Lingua Tenant"
              value={tenantLocale}
              onChange={(e) => setTenantLocale(e.target.value as LocaleCode)}
              className="bg-slate-950 border border-slate-700 rounded-lg px-2 py-1.5 text-sm text-white"
            >
              {SUPPORTED_LOCALES.map((loc) => (
                <option key={loc.code} value={loc.code}>
                  {loc.shortLabel}
                </option>
              ))}
            </select>
            <button type="submit" className="bg-sky-600 hover:bg-sky-500 text-white px-3 py-1.5 rounded-lg text-sm font-medium flex items-center gap-1">
              <Plus className="w-4 h-4" /> Provision Tenant
            </button>
          </form>
          <div className="space-y-2 max-h-56 overflow-auto">
            {tenants.map((t) => {
              const isCurrent = Boolean(activeWorkspaceId && t.id === activeWorkspaceId);
              return (
                <div key={t.id} className="flex items-center justify-between p-2.5 rounded-lg bg-slate-950 border border-slate-800 text-xs">
                  <div>
                    <div className="font-semibold text-white flex items-center gap-2">
                      <span>{t.name}</span>
                      {isCurrent && (
                        <span className="bg-emerald-500/15 border border-emerald-500/40 text-emerald-300 px-2 py-0.5 rounded-full text-[10px] font-semibold">
                          Attivo
                        </span>
                      )}
                    </div>
                    <div className="text-slate-400">
                      {t.server_id} · {t.device_count} schermi · {t.user_count} utenti
                    </div>
                  </div>
                  <button
                    type="button"
                    disabled={isCurrent}
                    onClick={() => void handleSwitchTenant(t.id)}
                    className={`px-2.5 py-1 rounded font-medium ${
                      isCurrent
                        ? 'bg-emerald-600/20 text-emerald-300 border border-emerald-500/40 cursor-default'
                        : 'bg-slate-800 hover:bg-indigo-600 hover:text-white text-slate-200'
                    }`}
                  >
                    {isCurrent ? 'Attivo' : 'Gestisci Tenant'}
                  </button>
                </div>
              );
            })}
          </div>
        </section>

        {/* White-Label Branding */}
        <section className="rounded-xl border border-slate-800 bg-slate-900/70 p-4 space-y-4">
          <div className="flex items-center justify-between gap-2">
            <h3 className="font-semibold text-white flex items-center gap-2">
              <Palette className="w-4 h-4 text-emerald-400" /> White-Label Branding
            </h3>
            <WhySignageLogo
              variant="icon"
              customLogoUrl={branding.logo_url}
              alt={branding.brand_name || 'WhySignage'}
              className="h-10 w-10 rounded-lg border border-slate-700/80"
            />
          </div>
          <form onSubmit={handleSaveBranding} className="space-y-3 text-sm">
            <div className="grid grid-cols-2 gap-3">
              <label className="block">
                <span className="text-xs text-slate-400">Brand Name</span>
                <input
                  value={branding.brand_name}
                  onChange={(e) => setBranding({ ...branding, brand_name: e.target.value })}
                  className="mt-1 w-full bg-slate-950 border border-slate-700 rounded-lg px-2.5 py-1.5 text-white"
                />
              </label>
              <label className="block">
                <span className="text-xs text-slate-400">Colore Primario</span>
                <input
                  value={branding.primary_color}
                  onChange={(e) => setBranding({ ...branding, primary_color: e.target.value })}
                  className="mt-1 w-full bg-slate-950 border border-slate-700 rounded-lg px-2.5 py-1.5 text-white"
                />
              </label>
            </div>
            <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
              <label className="block">
                <span className="text-xs text-slate-400">Dominio Custom</span>
                <input
                  aria-label="Dominio Custom"
                  placeholder="signage.azienda.it"
                  value={branding.domain}
                  onChange={(e) => setBranding({ ...branding, domain: e.target.value })}
                  className="mt-1 w-full bg-slate-950 border border-slate-700 rounded-lg px-2.5 py-1.5 text-white"
                />
              </label>
              <label className="block">
                <span className="text-xs text-slate-400">Sottotitolo</span>
                <input
                  aria-label="Sottotitolo"
                  value={branding.subtitle}
                  onChange={(e) => setBranding({ ...branding, subtitle: e.target.value })}
                  className="mt-1 w-full bg-slate-950 border border-slate-700 rounded-lg px-2.5 py-1.5 text-white"
                />
              </label>
            </div>
            <label className="block">
              <span className="text-xs text-slate-400">Logo URL (opzionale — vuoto = logo ufficiale WhySignage)</span>
              <input
                value={branding.logo_url}
                placeholder="/brand/whysignage-icon-dark.svg"
                onChange={(e) => setBranding({ ...branding, logo_url: e.target.value })}
                className="mt-1 w-full bg-slate-950 border border-slate-700 rounded-lg px-2.5 py-1.5 text-white"
              />
            </label>
            <label className="flex items-center gap-2 text-slate-300">
              <input
                type="checkbox"
                checked={branding.hide_powered_by}
                onChange={(e) => setBranding({ ...branding, hide_powered_by: e.target.checked })}
              />
              Nascondi badge "Powered by WhySignage"
            </label>
            <button type="submit" className="bg-emerald-600 hover:bg-emerald-500 text-white px-4 py-1.5 rounded-lg font-medium">
              Salva White-Label Branding
            </button>
          </form>
        </section>

        {/* Enterprise SSO */}
        <section className="rounded-xl border border-slate-800 bg-slate-900/70 p-4 space-y-4">
          <h3 className="font-semibold text-white flex items-center gap-2">
            <KeyRound className="w-4 h-4 text-amber-400" /> SSO Aziendale (OIDC PKCE / SAML 2.0 / LDAP)
          </h3>
          <form onSubmit={handleCreateSso} className="space-y-2 text-xs">
            <div className="grid grid-cols-1 sm:grid-cols-3 gap-2">
              <select
                aria-label="Protocollo SSO"
                value={ssoKind}
                onChange={(e) => setSsoKind(e.target.value as typeof ssoKind)}
                className="bg-slate-950 border border-slate-700 rounded-lg px-2 py-1.5 text-sm text-white"
              >
                <option value="oidc">OIDC</option>
                <option value="saml">SAML 2.0</option>
                <option value="ldap">LDAP</option>
              </select>
              <input
                aria-label="Nome Provider SSO"
                value={ssoName}
                onChange={(e) => setSsoName(e.target.value)}
                placeholder="Nome IdP"
                className="bg-slate-950 border border-slate-700 rounded-lg px-2 py-1.5 text-sm text-white"
              />
              <button type="submit" className="bg-amber-600 hover:bg-amber-500 text-white rounded-lg px-3 py-1.5 text-sm font-medium">
                Aggiungi IdP
              </button>
            </div>

            {ssoKind === 'oidc' && (
              <div className="grid grid-cols-1 sm:grid-cols-2 gap-2">
                <input
                  aria-label="OIDC Authorize URL"
                  value={ssoAuthUrl}
                  onChange={(e) => setSsoAuthUrl(e.target.value)}
                  placeholder="Authorize URL"
                  className="bg-slate-950 border border-slate-700 rounded-lg px-2 py-1.5 text-white"
                />
                <input
                  aria-label="OIDC Token URL"
                  value={ssoTokenUrl}
                  onChange={(e) => setSsoTokenUrl(e.target.value)}
                  placeholder="Token URL"
                  className="bg-slate-950 border border-slate-700 rounded-lg px-2 py-1.5 text-white"
                />
                <input
                  aria-label="OIDC Userinfo URL"
                  value={ssoUserinfoUrl}
                  onChange={(e) => setSsoUserinfoUrl(e.target.value)}
                  placeholder="Userinfo URL"
                  className="bg-slate-950 border border-slate-700 rounded-lg px-2 py-1.5 text-white"
                />
                <input
                  aria-label="OIDC Client ID"
                  value={ssoClientId}
                  onChange={(e) => setSsoClientId(e.target.value)}
                  placeholder="Client ID"
                  className="bg-slate-950 border border-slate-700 rounded-lg px-2 py-1.5 text-white"
                />
                <input
                  aria-label="OIDC Redirect URI"
                  value={ssoRedirectUri}
                  onChange={(e) => setSsoRedirectUri(e.target.value)}
                  placeholder="Redirect URI"
                  className="bg-slate-950 border border-slate-700 rounded-lg px-2 py-1.5 text-white"
                />
                <input
                  aria-label="OIDC Client Secret"
                  type="password"
                  value={ssoClientSecret}
                  onChange={(e) => setSsoClientSecret(e.target.value)}
                  placeholder="Client Secret (opzionale PKCE)"
                  className="bg-slate-950 border border-slate-700 rounded-lg px-2 py-1.5 text-white"
                />
                <input
                  aria-label="OIDC JWKS URL"
                  value={ssoJwksUrl}
                  onChange={(e) => setSsoJwksUrl(e.target.value)}
                  placeholder="JWKS URL (opzionale)"
                  className="sm:col-span-2 bg-slate-950 border border-slate-700 rounded-lg px-2 py-1.5 text-white"
                />
              </div>
            )}

            {ssoKind === 'saml' && (
              <div className="space-y-2">
                <input
                  aria-label="SAML Entity ID"
                  value={samlEntityId}
                  onChange={(e) => setSamlEntityId(e.target.value)}
                  placeholder="Entity ID (es. urn:whysignage:sp)"
                  className="w-full bg-slate-950 border border-slate-700 rounded-lg px-2 py-1.5 text-white"
                />
                <input
                  aria-label="SAML IdP SSO URL"
                  value={samlIdpSsoUrl}
                  onChange={(e) => setSamlIdpSsoUrl(e.target.value)}
                  placeholder="IdP SSO URL (es. https://idp.example.local/sso/saml)"
                  className="w-full bg-slate-950 border border-slate-700 rounded-lg px-2 py-1.5 text-white"
                />
                <textarea
                  aria-label="SAML IdP Cert PEM"
                  rows={3}
                  value={samlCertPem}
                  onChange={(e) => setSamlCertPem(e.target.value)}
                  placeholder="-----BEGIN CERTIFICATE----- ..."
                  className="w-full bg-slate-950 border border-slate-700 rounded-lg px-2 py-1.5 font-mono text-white"
                />
              </div>
            )}

            {ssoKind === 'ldap' && (
              <div className="grid grid-cols-1 sm:grid-cols-2 gap-2">
                <input
                  aria-label="LDAP Address"
                  value={ldapAddress}
                  onChange={(e) => setLdapAddress(e.target.value)}
                  placeholder="ldap.corp.local:636"
                  className="bg-slate-950 border border-slate-700 rounded-lg px-2 py-1.5 text-white"
                />
                <input
                  aria-label="LDAP Base DN"
                  value={ldapBaseDn}
                  onChange={(e) => setLdapBaseDn(e.target.value)}
                  placeholder="dc=corp,dc=local"
                  className="bg-slate-950 border border-slate-700 rounded-lg px-2 py-1.5 text-white"
                />
                <input
                  aria-label="LDAP User DN Template"
                  value={ldapUserDnTpl}
                  onChange={(e) => setLdapUserDnTpl(e.target.value)}
                  placeholder="uid=%s,ou=users,dc=corp,dc=local"
                  className="bg-slate-950 border border-slate-700 rounded-lg px-2 py-1.5 text-white"
                />
                <input
                  aria-label="LDAP Email Domain"
                  value={ldapEmailDomain}
                  onChange={(e) => setLdapEmailDomain(e.target.value)}
                  placeholder="corp.local"
                  className="bg-slate-950 border border-slate-700 rounded-lg px-2 py-1.5 text-white"
                />
                <label className="flex items-center gap-2 text-slate-300 sm:col-span-2">
                  <input
                    type="checkbox"
                    checked={ldapUseTls}
                    onChange={(e) => setLdapUseTls(e.target.checked)}
                    className="accent-indigo-500"
                  />
                  Usa connessione sicura LDAPS (TLS)
                </label>
              </div>
            )}
          </form>
          <div className="space-y-2 max-h-48 overflow-auto">
            {providers.map((p) => {
              const endpoint =
                p.kind === 'oidc'
                  ? `/api/v1/auth/sso/oidc/${p.id}/start`
                  : p.kind === 'saml'
                  ? `/api/v1/auth/sso/saml/${p.id}/acs`
                  : `/api/v1/auth/sso/ldap/${p.id}/login`;
              return (
                <div key={p.id} className="flex items-center justify-between p-2.5 rounded-lg bg-slate-950 border border-slate-800 text-xs">
                  <div>
                    <div className="font-semibold text-white">
                      {p.name} · <span className="uppercase text-amber-400">{p.kind}</span>
                    </div>
                    <div className="text-slate-400 font-mono">Endpoint: {endpoint}</div>
                    {p.kind === 'saml' && (
                      <a
                        href={`/api/v1/auth/sso/saml/${p.id}/metadata`}
                        target="_blank"
                        rel="noreferrer"
                        className="inline-block mt-0.5 text-[11px] font-medium text-indigo-400 hover:underline"
                      >
                        SP Metadata XML
                      </a>
                    )}
                  </div>
                  <button
                    type="button"
                    aria-label={`Elimina provider SSO ${p.name}`}
                    onClick={() => void api.deleteSsoProvider(p.id).then(loadAll)}
                    className="text-slate-400 hover:text-rose-400 p-1"
                  >
                    <Trash2 className="w-4 h-4" />
                  </button>
                </div>
              );
            })}
          </div>
        </section>

        {/* Edge AI Anonymous Analytics */}
        <section className="rounded-xl border border-slate-800 bg-slate-900/70 p-4 space-y-4">
          <div className="flex items-center justify-between gap-2">
            <h3 className="font-semibold text-white flex items-center gap-2">
              <Cpu className="w-4 h-4 text-purple-400" /> AI Edge & Sensori (Solo Dati Anonimi GDPR-Safe)
            </h3>
            <button
              type="button"
              onClick={() => void loadAll()}
              className="rounded-lg border border-slate-700 bg-slate-800 hover:bg-slate-700 px-2.5 py-1 text-xs font-medium text-slate-200"
            >
              Aggiorna
            </button>
          </div>
          {edgeAi && (
            <>
              <div className="grid grid-cols-2 sm:grid-cols-4 gap-3 text-center">
                <div className="rounded-lg bg-slate-950 border border-slate-800 p-3">
                  <div className="text-xs text-slate-400">Letture</div>
                  <div className="text-lg font-bold text-white">{edgeAi.total_events}</div>
                </div>
                <div className="rounded-lg bg-slate-950 border border-slate-800 p-3">
                  <div className="text-xs text-slate-400">Media Presenze</div>
                  <div className="text-lg font-bold text-sky-400">{edgeAi.avg_occupancy.toFixed(1)}</div>
                </div>
                <div className="rounded-lg bg-slate-950 border border-slate-800 p-3">
                  <div className="text-xs text-slate-400">Dwell Time</div>
                  <div className="text-lg font-bold text-emerald-400">{(edgeAi.avg_dwell_ms / 1000).toFixed(1)}s</div>
                </div>
                <div className="rounded-lg bg-slate-950 border border-slate-800 p-3">
                  <div className="text-xs text-slate-400">Intent Vocali</div>
                  <div className="text-lg font-bold text-purple-400">{edgeAi.total_voice_intents}</div>
                </div>
              </div>

              {edgeAi.recent_events && edgeAi.recent_events.length > 0 ? (
                <div className="space-y-1.5 max-h-48 overflow-auto">
                  <div className="text-[11px] font-semibold text-slate-400">
                    Eventi AI Edge Recenti (senza PII)
                  </div>
                  {edgeAi.recent_events.slice(0, 12).map((ev) => (
                    <div
                      key={ev.id}
                      className="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-slate-800 bg-slate-950 px-2.5 py-1.5 text-xs"
                    >
                      <div className="flex flex-wrap items-center gap-2">
                        <span className="rounded bg-purple-500/15 border border-purple-500/35 px-1.5 py-0.5 text-[10px] font-mono text-purple-300">
                          {ev.sensor_kind}
                        </span>
                        <span className="font-mono text-slate-300">{ev.device_id}</span>
                        <span className="text-slate-400">zona:{ev.zone_id}</span>
                        <span className="text-sky-300 font-semibold">
                          {ev.occupancy_count} pres.
                        </span>
                        <span className="text-emerald-300">
                          {(ev.dwell_ms_avg / 1000).toFixed(1)}s
                        </span>
                        {ev.intent && (
                          <span className="rounded bg-indigo-500/20 border border-indigo-500/40 px-1.5 py-0.5 text-[10px] font-semibold text-indigo-300">
                            intent: {ev.intent}
                          </span>
                        )}
                      </div>
                      <span className="text-[10px] font-mono text-slate-400">
                        {ev.occurred_at_utc}
                      </span>
                    </div>
                  ))}
                </div>
              ) : (
                <p className="text-xs text-slate-400">
                  Nessun evento AI Edge ricevuto finora. I plugin locali Whisper/YOLO/Sensori inviano solo conteggi anonimi e intent vocali.
                </p>
              )}
            </>
          )}
        </section>
      </div>

      {/* Reseller Quotas & Billing Portal */}
      <section className="rounded-xl border border-slate-800 bg-slate-900/70 p-4 space-y-4">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <h3 className="font-semibold text-white flex items-center gap-2">
            <CreditCard className="w-4 h-4 text-emerald-400" /> Quote & Fatturazione Rivenditori
          </h3>
          {billing && (
            <div className="text-xs font-semibold text-emerald-300 bg-emerald-500/10 border border-emerald-500/30 rounded-full px-3 py-1">
              MRR Totale: €{(billing.total_mrr_cents / 100).toFixed(2)} • Tenant: {billing.total_tenants}
            </div>
          )}
        </div>

        <form
          onSubmit={async (e) => {
            e.preventDefault();
            if (!quotaTenantId) return;
            await api.updateTenantQuota(quotaTenantId, {
              plan_tier: planTier,
              max_devices: maxDevices,
              max_storage_mb: maxStorageMb,
              max_users: maxUsers,
              monthly_price_cents: priceCents,
              billing_email: billingEmail,
              billing_status: billingStatus,
            });
            onNotify('Quota commerciale e piano di fatturazione aggiornati');
            await loadAll();
          }}
          className="grid grid-cols-1 sm:grid-cols-3 lg:grid-cols-4 gap-2 text-xs items-end"
        >
          <select
            aria-label="Tenant Quota Target"
            value={quotaTenantId}
            onChange={(e) => {
              const nextId = e.target.value;
              setQuotaTenantId(nextId);
              hydrateQuotaRow(nextId, billing, true);
            }}
            className="bg-slate-950 border border-slate-700 rounded-lg px-2.5 py-1.5 text-white"
          >
            {tenants.map((t) => (
              <option key={t.id} value={t.id}>
                Quota: {t.name}
              </option>
            ))}
          </select>
          <select
            aria-label="Piano"
            value={planTier}
            onChange={(e) => setPlanTier(e.target.value)}
            className="bg-slate-950 border border-slate-700 rounded-lg px-2.5 py-1.5 text-white"
          >
            <option value="community">Community</option>
            <option value="pro">Pro</option>
            <option value="enterprise">Enterprise</option>
          </select>
          <input
            aria-label="Max Schermi"
            type="number"
            min={0}
            value={maxDevices}
            onChange={(e) => setMaxDevices(Number(e.target.value))}
            placeholder="Max schermi"
            className="bg-slate-950 border border-slate-700 rounded-lg px-2.5 py-1.5 text-white"
          />
          <input
            aria-label="Max Storage MB"
            type="number"
            min={0}
            value={maxStorageMb}
            onChange={(e) => setMaxStorageMb(Number(e.target.value))}
            placeholder="Max MB"
            className="bg-slate-950 border border-slate-700 rounded-lg px-2.5 py-1.5 text-white"
          />
          <input
            aria-label="Max Utenti"
            type="number"
            min={0}
            value={maxUsers}
            onChange={(e) => setMaxUsers(Number(e.target.value))}
            placeholder="Max utenti"
            className="bg-slate-950 border border-slate-700 rounded-lg px-2.5 py-1.5 text-white"
          />
          <input
            aria-label="Canone Mensile Cent"
            type="number"
            min={0}
            value={priceCents}
            onChange={(e) => setPriceCents(Number(e.target.value))}
            placeholder="Cent/mese"
            className="bg-slate-950 border border-slate-700 rounded-lg px-2.5 py-1.5 text-white"
          />
          <input
            aria-label="Email Fatturazione"
            type="email"
            value={billingEmail}
            onChange={(e) => setBillingEmail(e.target.value)}
            placeholder="billing@cliente.it"
            className="bg-slate-950 border border-slate-700 rounded-lg px-2.5 py-1.5 text-white"
          />
          <div className="flex gap-2">
            <select
              aria-label="Stato Fatturazione"
              value={billingStatus}
              onChange={(e) => setBillingStatus(e.target.value as typeof billingStatus)}
              className="flex-1 bg-slate-950 border border-slate-700 rounded-lg px-2.5 py-1.5 text-white"
            >
              <option value="active">Attivo</option>
              <option value="trial">Trial</option>
              <option value="past_due">Scaduto</option>
              <option value="suspended">Sospeso</option>
            </select>
            <button
              type="submit"
              className="bg-emerald-600 hover:bg-emerald-500 text-white rounded-lg px-3 py-1.5 font-semibold shrink-0"
            >
              Salva Quota & Piano
            </button>
          </div>
        </form>

        {billing && (billing.tenants?.length ?? 0) > 0 && (
          <div className="grid grid-cols-1 md:grid-cols-2 gap-2 text-xs">
            {(billing.tenants || []).map((row) => (
              <div
                key={row.workspace_id}
                className="flex items-center justify-between rounded-lg bg-slate-950 border border-slate-800 px-3 py-2"
              >
                <div>
                  <div className="font-semibold text-white flex flex-wrap items-center gap-1.5">
                    <span>{row.name}</span>
                    <span className="uppercase text-indigo-400">· {row.plan_tier}</span>
                    <span className="rounded bg-slate-800 px-1.5 py-0.5 text-[10px] text-slate-300">
                      {row.billing_status}
                    </span>
                  </div>
                  <div className="text-slate-400">
                    Schermi: {row.device_count}/{row.max_devices || '∞'} · Utenti: {row.user_count}/{row.max_users || '∞'} · Storage: {row.storage_used_mb}/{row.max_storage_mb || '∞'} MB
                  </div>
                  {row.billing_email && (
                    <div className="text-[11px] font-mono text-slate-400">{row.billing_email}</div>
                  )}
                </div>
                <div className="text-right font-semibold text-emerald-300">
                  €{(row.monthly_price_cents / 100).toFixed(2)}/m
                </div>
              </div>
            ))}
          </div>
        )}
      </section>

      {licenseModalOpen && (
        <div
          role="dialog"
          aria-modal="true"
          aria-label="Attivazione Licenza Commerciale Ed25519"
          className="fixed inset-0 z-50 flex items-center justify-center ws-backdrop p-4"
        >
          <form
            onSubmit={handleActivateLicense}
            className="w-full max-w-lg rounded-2xl border border-slate-800 bg-slate-900 p-5 space-y-3"
          >
            <div className="flex items-center justify-between">
              <h4 className="font-semibold text-white text-sm flex items-center gap-2">
                <ShieldCheck className="w-4 h-4 text-indigo-400" />
                Attivazione Licenza Commerciale Ed25519
              </h4>
              <button
                type="button"
                aria-label="Chiudi Modale Licenza"
                onClick={() => setLicenseModalOpen(false)}
                className="rounded-lg p-1 text-slate-400 hover:bg-slate-800 hover:text-white"
              >
                <X className="w-4 h-4" />
              </button>
            </div>
            {licError && (
              <div className="rounded-lg border border-rose-500/40 bg-rose-500/15 px-3 py-2 text-xs text-rose-300">
                {licError}
              </div>
            )}
            <label className="block text-xs space-y-1">
              <span className="text-slate-400">Incolla Bundle JSON (opzionale, compila i campi automaticamente)</span>
              <input
                aria-label="Incolla Bundle Licenza JSON"
                placeholder='{"claims_b64":"...","signature_b64":"...","public_key_b64":"..."}'
                onChange={(e) => {
                  try {
                    const parsed = JSON.parse(e.target.value) as Record<string, unknown>;
                    if (typeof parsed.claims_b64 === 'string') setLicClaimsB64(parsed.claims_b64);
                    if (typeof parsed.signature_b64 === 'string') setLicSignatureB64(parsed.signature_b64);
                    if (typeof parsed.public_key_b64 === 'string') setLicPublicKeyB64(parsed.public_key_b64);
                  } catch {
                    // ignore partial input
                  }
                }}
                className="w-full rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 font-mono text-xs text-white"
              />
            </label>
            <label className="block text-xs space-y-1">
              <span className="text-slate-400">Claims Base64</span>
              <textarea
                aria-label="Claims Base64"
                required
                rows={2}
                value={licClaimsB64}
                onChange={(e) => setLicClaimsB64(e.target.value)}
                className="w-full rounded-lg border border-slate-700 bg-slate-950 p-2 font-mono text-xs text-white"
              />
            </label>
            <label className="block text-xs space-y-1">
              <span className="text-slate-400">Signature Ed25519 Base64</span>
              <input
                aria-label="Signature Ed25519 Base64"
                required
                value={licSignatureB64}
                onChange={(e) => setLicSignatureB64(e.target.value)}
                className="w-full rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 font-mono text-xs text-white"
              />
            </label>
            <label className="block text-xs space-y-1">
              <span className="text-slate-400">Public Key Ed25519 Base64</span>
              <input
                aria-label="Public Key Ed25519 Base64"
                required
                value={licPublicKeyB64}
                onChange={(e) => setLicPublicKeyB64(e.target.value)}
                className="w-full rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 font-mono text-xs text-white"
              />
            </label>
            <div className="flex justify-end gap-2 pt-1">
              <button
                type="button"
                onClick={() => setLicenseModalOpen(false)}
                className="rounded-lg border border-slate-700 bg-slate-800 px-3 py-1.5 text-xs text-slate-200"
              >
                Annulla
              </button>
              <button
                type="submit"
                className="rounded-lg bg-indigo-600 hover:bg-indigo-500 px-3 py-1.5 text-xs font-semibold text-white"
              >
                Verifica &amp; Attiva Licenza
              </button>
            </div>
          </form>
        </div>
      )}
    </div>
  );
};
