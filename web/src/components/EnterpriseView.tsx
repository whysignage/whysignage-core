import React, { useEffect, useState } from 'react';
import { Building2, Cpu, CreditCard, KeyRound, Palette, Plus, ShieldCheck, Trash2 } from 'lucide-react';
import { api, setStoredToken } from '../api';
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
  onRefresh: () => Promise<void>;
  onNotify: (msg: string) => void;
}

export const EnterpriseView: React.FC<EnterpriseViewProps> = ({ onRefresh, onNotify }) => {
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
  const [priceCents, setPriceCents] = useState(4900);
  const [billingEmail, setBillingEmail] = useState('');

  const [tenantName, setTenantName] = useState('');
  const [ssoKind, setSsoKind] = useState<'oidc' | 'saml' | 'ldap'>('oidc');
  const [ssoName, setSsoName] = useState('Keycloak Enterprise');
  const [ssoAuthUrl, setSsoAuthUrl] = useState('https://idp.example.local/authorize');

  const loadAll = async () => {
    const [t, b, p, l, ai, bill] = await Promise.all([
      api.listTenants().catch(() => []),
      api.getPublicBranding().catch(() => null),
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

  useEffect(() => {
    void loadAll();
  }, []);

  const handleCreateTenant = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!tenantName.trim()) return;
    await api.createTenant({ name: tenantName.trim(), locale: 'it' });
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
    await api.createSsoProvider({
      kind: ssoKind,
      name: ssoName,
      config: { authorize_url: ssoAuthUrl },
    });
    onNotify('Provider SSO aggiunto.');
    await loadAll();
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
        {license && license.tier && (
          <div className="px-3 py-1.5 rounded-full border border-indigo-500/40 bg-indigo-500/10 text-xs text-indigo-300 font-semibold">
            Licenza: {license.org_name} ({license.tier.toUpperCase()})
          </div>
        )}
      </div>

      <div className="grid grid-cols-1 lg:grid-cols-2 gap-6">
        {/* Multi-Tenancy */}
        <section className="rounded-xl border border-slate-800 bg-slate-900/70 p-4 space-y-4">
          <h3 className="font-semibold text-white flex items-center gap-2">
            <Building2 className="w-4 h-4 text-sky-400" /> Portale Multi-Tenant Cloud
          </h3>
          <form onSubmit={handleCreateTenant} className="flex gap-2">
            <input
              value={tenantName}
              onChange={(e) => setTenantName(e.target.value)}
              placeholder="Nuova organizzazione tenant..."
              className="flex-1 bg-slate-950 border border-slate-700 rounded-lg px-3 py-1.5 text-sm text-white"
            />
            <button type="submit" className="bg-sky-600 hover:bg-sky-500 text-white px-3 py-1.5 rounded-lg text-sm font-medium flex items-center gap-1">
              <Plus className="w-4 h-4" /> Provision Tenant
            </button>
          </form>
          <div className="space-y-2 max-h-56 overflow-auto">
            {tenants.map((t) => (
              <div key={t.id} className="flex items-center justify-between p-2.5 rounded-lg bg-slate-950 border border-slate-800 text-xs">
                <div>
                  <div className="font-semibold text-white">{t.name}</div>
                  <div className="text-slate-400">
                    {t.server_id} · {t.device_count} schermi · {t.user_count} utenti
                  </div>
                </div>
                <button
                  onClick={() => void handleSwitchTenant(t.id)}
                  className="px-2.5 py-1 rounded bg-slate-800 hover:bg-indigo-600 hover:text-white text-slate-200 font-medium"
                >
                  Gestisci Tenant
                </button>
              </div>
            ))}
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
            <label className="block">
              <span className="text-xs text-slate-400">Dominio Custom & Sottotitolo</span>
              <input
                value={branding.subtitle}
                onChange={(e) => setBranding({ ...branding, subtitle: e.target.value })}
                className="mt-1 w-full bg-slate-950 border border-slate-700 rounded-lg px-2.5 py-1.5 text-white"
              />
            </label>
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
          <form onSubmit={handleCreateSso} className="grid grid-cols-1 sm:grid-cols-4 gap-2">
            <select
              value={ssoKind}
              onChange={(e) => setSsoKind(e.target.value as typeof ssoKind)}
              className="bg-slate-950 border border-slate-700 rounded-lg px-2 py-1.5 text-sm text-white"
            >
              <option value="oidc">OIDC</option>
              <option value="saml">SAML 2.0</option>
              <option value="ldap">LDAP</option>
            </select>
            <input value={ssoName} onChange={(e) => setSsoName(e.target.value)} className="bg-slate-950 border border-slate-700 rounded-lg px-2 py-1.5 text-sm text-white" />
            <input value={ssoAuthUrl} onChange={(e) => setSsoAuthUrl(e.target.value)} className="bg-slate-950 border border-slate-700 rounded-lg px-2 py-1.5 text-sm text-white" />
            <button type="submit" className="bg-amber-600 hover:bg-amber-500 text-white rounded-lg px-3 py-1.5 text-sm font-medium">
              Aggiungi IdP
            </button>
          </form>
          <div className="space-y-2 max-h-48 overflow-auto">
            {providers.map((p) => (
              <div key={p.id} className="flex items-center justify-between p-2.5 rounded-lg bg-slate-950 border border-slate-800 text-xs">
                <div>
                  <div className="font-semibold text-white">
                    {p.name} · <span className="uppercase text-amber-400">{p.kind}</span>
                  </div>
                  <div className="text-slate-400">ACS / Callback ID: {p.id}</div>
                </div>
                <button
                  onClick={() => void api.deleteSsoProvider(p.id).then(loadAll)}
                  className="text-slate-400 hover:text-rose-400 p-1"
                >
                  <Trash2 className="w-4 h-4" />
                </button>
              </div>
            ))}
          </div>
        </section>

        {/* Edge AI Anonymous Analytics */}
        <section className="rounded-xl border border-slate-800 bg-slate-900/70 p-4 space-y-4">
          <h3 className="font-semibold text-white flex items-center gap-2">
            <Cpu className="w-4 h-4 text-purple-400" /> AI Edge & Sensori (Solo Dati Anonimi GDPR-Safe)
          </h3>
          {edgeAi && (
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
              monthly_price_cents: priceCents,
              billing_email: billingEmail,
            });
            onNotify('Quota commerciale e piano di fatturazione aggiornati');
            await loadAll();
          }}
          className="grid grid-cols-1 sm:grid-cols-6 gap-2 text-xs items-end"
        >
          <select
            aria-label="Tenant Quota Target"
            value={quotaTenantId}
            onChange={(e) => setQuotaTenantId(e.target.value)}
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
            aria-label="Canone Mensile Cent"
            type="number"
            min={0}
            value={priceCents}
            onChange={(e) => setPriceCents(Number(e.target.value))}
            placeholder="Cent/mese"
            className="bg-slate-950 border border-slate-700 rounded-lg px-2.5 py-1.5 text-white"
          />
          <button
            type="submit"
            className="bg-emerald-600 hover:bg-emerald-500 text-white rounded-lg px-3 py-1.5 font-semibold"
          >
            Salva Quota & Piano
          </button>
        </form>

        {billing && (billing.tenants?.length ?? 0) > 0 && (
          <div className="grid grid-cols-1 md:grid-cols-2 gap-2 text-xs">
            {(billing.tenants || []).map((row) => (
              <div
                key={row.workspace_id}
                className="flex items-center justify-between rounded-lg bg-slate-950 border border-slate-800 px-3 py-2"
              >
                <div>
                  <div className="font-semibold text-white">
                    {row.name} · <span className="uppercase text-indigo-400">{row.plan_tier}</span>
                  </div>
                  <div className="text-slate-400">
                    Schermi: {row.device_count}/{row.max_devices || '∞'} · Storage: {row.storage_used_mb}/{row.max_storage_mb || '∞'} MB
                  </div>
                </div>
                <div className="text-right font-semibold text-emerald-300">
                  €{(row.monthly_price_cents / 100).toFixed(2)}/m
                </div>
              </div>
            ))}
          </div>
        )}
      </section>
    </div>
  );
};
