import React, { useCallback, useEffect, useState } from 'react';
import {
  AlertTriangle,
  CalendarClock,
  CheckCircle2,
  CloudLightning,
  ExternalLink,
  Megaphone,
  Plus,
  RefreshCw,
  ShieldCheck,
  Smartphone,
  Star,
  Table2,
  Trash2,
} from 'lucide-react';
import { api } from '../api';
import { useI18n } from '../i18n';
import type {
  Device,
  EntitlementContext,
  EntitlementsResponse,
  FeatureDecision,
  OpsAuthProxy,
  OpsEmergencyLog,
  OpsEmergencyPreset,
  OpsMeetingRoom,
  OpsReview,
  OpsReviewSource,
  OpsSheetsFeed,
  OpsSponsorCampaign,
  OpsSponsorStats,
  OpsStoreRemote,
  OpsWeatherTrigger,
  OpsWeatherTriggerLog,
  Playlist,
} from '../types';
import { EasyProModeSwitch, EntitlementGateBadge } from './EasyProModeSwitch';

type OpsTab =
  | 'sheets'
  | 'proxy'
  | 'room'
  | 'emergency'
  | 'remote'
  | 'reviews'
  | 'sponsor'
  | 'weather';

interface Props {
  devices: Device[];
  playlists: Playlist[];
  uiMode?: 'easy' | 'pro';
  canManage?: boolean;
  refreshSignal?: number;
  onRefresh: () => void;
  onNotify: (msg: string) => void;
}

export const OperationalSuiteView: React.FC<Props> = ({
  devices,
  playlists,
  uiMode: initialMode = 'easy',
  canManage = true,
  refreshSignal = 0,
  onNotify,
}) => {
  const { t } = useI18n();
  const [mode, setMode] = useState<'easy' | 'pro'>(initialMode);
  const [activeTab, setActiveTab] = useState<OpsTab>('sheets');
  const [entitlements, setEntitlements] = useState<EntitlementsResponse | null>(null);
  const [upgradeBanner, setUpgradeBanner] = useState<FeatureDecision | null>(null);
  const [loading, setLoading] = useState(false);

  // Module data
  const [sheets, setSheets] = useState<OpsSheetsFeed[]>([]);
  const [proxies, setProxies] = useState<OpsAuthProxy[]>([]);
  const [rooms, setRooms] = useState<OpsMeetingRoom[]>([]);
  const [emergPresets, setEmergPresets] = useState<OpsEmergencyPreset[]>([]);
  const [emergLogs, setEmergLogs] = useState<OpsEmergencyLog[]>([]);
  const [remotes, setRemotes] = useState<OpsStoreRemote[]>([]);
  const [reviewSources, setReviewSources] = useState<OpsReviewSource[]>([]);
  const [reviewsBySource, setReviewsBySource] = useState<Record<string, OpsReview[]>>({});
  const [campaigns, setCampaigns] = useState<OpsSponsorCampaign[]>([]);
  const [statsByCampaign, setStatsByCampaign] = useState<Record<string, OpsSponsorStats>>({});
  const [weatherTriggers, setWeatherTriggers] = useState<OpsWeatherTrigger[]>([]);
  const [weatherLogs, setWeatherLogs] = useState<Record<string, OpsWeatherTriggerLog[]>>({});

  // Forms — 1. sheets-sync
  const [sheetName, setSheetName] = useState('');
  const [sheetUrl, setSheetUrl] = useState('');
  const [sheetTheme, setSheetTheme] = useState('retail_price');
  const [sheetHideOOS, setSheetHideOOS] = useState(true);
  const [sheetAuthHeader, setSheetAuthHeader] = useState('');
  const [sheetRefreshSec, setSheetRefreshSec] = useState(300);
  const [sheetCustomCss, setSheetCustomCss] = useState('');

  // Forms — 2. auth-dashboard-proxy
  const [proxyName, setProxyName] = useState('');
  const [proxyUrl, setProxyUrl] = useState('');
  const [proxyAuthType, setProxyAuthType] = useState('bearer');
  const [proxySecret, setProxySecret] = useState('');
  const [proxyRefreshSec, setProxyRefreshSec] = useState(300);
  const [proxyCropSelector, setProxyCropSelector] = useState('');
  const [proxyTokenLinks, setProxyTokenLinks] = useState<Record<string, string>>({});

  // Forms — 3. room-signage
  const [roomName, setRoomName] = useState('');
  const [roomIcsUrl, setRoomIcsUrl] = useState('');
  const [roomTheme, setRoomTheme] = useState('classic_green_red');
  const [roomPrivacy, setRoomPrivacy] = useState(false);
  const [roomQrBook, setRoomQrBook] = useState(true);
  const [roomAutoRelease, setRoomAutoRelease] = useState(10);

  // Forms — 4. emergency-override
  const [emergName, setEmergName] = useState('');
  const [emergHeadline, setEmergHeadline] = useState('');
  const [emergSeverity, setEmergSeverity] = useState<'Extreme' | 'Severe' | 'Moderate'>('Extreme');
  const [emergMuteRadio, setEmergMuteRadio] = useState(true);
  const [emergCapUrl, setEmergCapUrl] = useState('');
  const [emergMqttTopic, setEmergMqttTopic] = useState('');
  const [confirmEmergencyId, setConfirmEmergencyId] = useState<string | null>(null);

  // Forms — 5. quick-store-remote
  const [remoteName, setRemoteName] = useState('');
  const [remotePin, setRemotePin] = useState('2468');
  const [remoteAllowCustom, setRemoteAllowCustom] = useState(true);
  const [remoteActiveStart, setRemoteActiveStart] = useState('');
  const [remoteActiveEnd, setRemoteActiveEnd] = useState('');

  // Forms — 6. social-reviews
  const [revName, setRevName] = useState('');
  const [revPlaceOrUrl, setRevPlaceOrUrl] = useState('');
  const [revMinStars, setRevMinStars] = useState(4);
  const [revCtaUrl, setRevCtaUrl] = useState('');
  const [revExclude, setRevExclude] = useState('');

  // Forms — 7. sponsor-sov
  const [spName, setSpName] = useState('');
  const [spSponsor, setSpSponsor] = useState('');
  const [spTag, setSpTag] = useState('');
  const [spPlaysHr, setSpPlaysHr] = useState(6);
  const [spSovPct, setSpSovPct] = useState(20);
  const [spBrand, setSpBrand] = useState('');

  // Forms — 8. weather-triggers
  const [wtName, setWtName] = useState('');
  const [wtPreset, setWtPreset] = useState<'hot_28c' | 'rain' | 'cold_5c' | 'wind_40kmh'>('hot_28c');
  const [wtPlaylistId, setWtPlaylistId] = useState('');
  const [wtDeviceId, setWtDeviceId] = useState('*');
  const [wtLogicOp, setWtLogicOp] = useState<'AND' | 'OR'>('AND');
  const [wtHoldMin, setWtHoldMin] = useState(30);

  const loadAll = useCallback(async () => {
    setLoading(true);
    try {
      const [ent, sh, px, rm, ep, el, sr, rv, sc, wt] = await Promise.all([
        api.getEntitlements().catch(() => null),
        api.listOpsSheets().catch(() => []),
        api.listOpsAuthProxies().catch(() => []),
        api.listOpsRooms().catch(() => []),
        api.listEmergencyPresets().catch(() => []),
        api.listEmergencyLogs().catch(() => []),
        api.listStoreRemotes().catch(() => []),
        api.listReviewSources().catch(() => []),
        api.listSponsorCampaigns().catch(() => []),
        api.listWeatherTriggers().catch(() => []),
      ]);
      if (ent) setEntitlements(ent);
      setSheets(Array.isArray(sh) ? sh : []);
      setProxies(Array.isArray(px) ? px : []);
      setRooms(Array.isArray(rm) ? rm : []);
      setEmergPresets(Array.isArray(ep) ? ep : []);
      setEmergLogs(Array.isArray(el) ? el : []);
      setRemotes(Array.isArray(sr) ? sr : []);
      setReviewSources(Array.isArray(rv) ? rv : []);
      setCampaigns(Array.isArray(sc) ? sc : []);
      setWeatherTriggers(Array.isArray(wt) ? wt : []);
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void loadAll();
  }, [loadAll, refreshSignal]);

  const feature = (key: string): FeatureDecision | undefined => entitlements?.features?.[key];

  const handleError = (err: unknown) => {
    const msg = err instanceof Error ? err.message : String(err);
    onNotify(msg);
  };

  const tabs: Array<{ id: OpsTab; label: string; icon: React.ReactNode }> = [
    { id: 'sheets', label: t('ops.tabs.sheets'), icon: <Table2 className="w-4 h-4" /> },
    { id: 'proxy', label: t('ops.tabs.proxy'), icon: <ShieldCheck className="w-4 h-4" /> },
    { id: 'room', label: t('ops.tabs.room'), icon: <CalendarClock className="w-4 h-4" /> },
    { id: 'emergency', label: t('ops.tabs.emergency'), icon: <AlertTriangle className="w-4 h-4" /> },
    { id: 'remote', label: t('ops.tabs.remote'), icon: <Smartphone className="w-4 h-4" /> },
    { id: 'reviews', label: t('ops.tabs.reviews'), icon: <Star className="w-4 h-4" /> },
    { id: 'sponsor', label: t('ops.tabs.sponsor'), icon: <Megaphone className="w-4 h-4" /> },
    { id: 'weather', label: t('ops.tabs.weather'), icon: <CloudLightning className="w-4 h-4" /> },
  ];

  const isSelfHosted =
    !entitlements || entitlements.context.deployment_mode !== 'cloud';

  return (
    <div className="space-y-5">
      {/* Unified Header with Easy/Pro Switcher + Entitlements Status */}
      <div className="flex flex-wrap items-center justify-between gap-4 rounded-2xl border border-slate-800 bg-slate-900/60 p-4">
        <div>
          <h1 className="text-xl font-bold text-slate-100">{t('ops.title')}</h1>
          <p className="text-xs text-slate-400 mt-0.5">{t('ops.subtitle')}</p>
        </div>

        <div className="flex flex-wrap items-center gap-3">
          <div className="inline-flex items-center gap-1.5 rounded-full border border-emerald-500/40 bg-emerald-500/10 px-3 py-1 text-xs font-semibold text-emerald-400">
            <CheckCircle2 className="w-3.5 h-3.5" />
            <span>
              {isSelfHosted
                ? t('ops.entitlement.selfHostedUnlocked')
                : `${t('ops.entitlement.cloudPlan')}: ${entitlements?.context.plan_tier}`}
            </span>
          </div>

          {canManage && entitlements && !entitlements.managed && (
            <button
              type="button"
              onClick={async () => {
                try {
                  const next: Partial<EntitlementContext> = isSelfHosted
                    ? { deployment_mode: 'cloud', plan_tier: 'starter' }
                    : { deployment_mode: 'self_hosted', plan_tier: 'free_selfhosted' };
                  const res = await api.updateEntitlements(next);
                  setEntitlements(res);
                  setUpgradeBanner(null);
                  onNotify(t('ops.entitlement.modeUpdated'));
                } catch (e) {
                  handleError(e);
                }
              }}
              className="rounded-lg border border-slate-700 bg-slate-800/80 px-2.5 py-1.5 text-xs font-medium text-slate-200 hover:bg-slate-700/80"
            >
              {isSelfHosted ? t('ops.entitlement.previewCloudStarter') : t('ops.entitlement.useSelfHosted')}
            </button>
          )}

          <EasyProModeSwitch mode={mode} onChange={setMode} />

          <button
            type="button"
            onClick={() => void loadAll()}
            aria-label={t('ops.refresh')}
            className="inline-flex items-center gap-1.5 rounded-lg border border-slate-700 bg-slate-800 px-3 py-1.5 text-xs font-medium text-slate-200 hover:bg-slate-700"
          >
            <RefreshCw className={`w-3.5 h-3.5 ${loading ? 'animate-spin' : ''}`} />
            <span>{t('ops.refresh')}</span>
          </button>
        </div>
      </div>

      {/* Non-intrusive Upgrade Banner when user clicks a Cloud locked badge */}
      {upgradeBanner && (
        <div className="flex items-center justify-between gap-4 rounded-xl border border-amber-500/40 bg-amber-500/10 p-3 text-xs text-amber-300">
          <div>
            <span className="font-semibold text-amber-400">{upgradeBanner.key}</span>
            {' — '}
            {upgradeBanner.description || t('ops.entitlement.upgradeHint')}
            {' '}
            ({t('ops.entitlement.requiredTier')}: {upgradeBanner.addon_key || upgradeBanner.required_tier})
          </div>
          <button
            type="button"
            onClick={() => setUpgradeBanner(null)}
            className="rounded-md bg-amber-600 px-2.5 py-1 text-white font-semibold"
          >
            {t('ops.close')}
          </button>
        </div>
      )}

      {/* Plugin Sub-Navigation */}
      <div className="flex flex-wrap gap-2" role="tablist" aria-label={t('ops.title')}>
        {tabs.map((tb) => (
          <button
            key={tb.id}
            type="button"
            role="tab"
            aria-selected={activeTab === tb.id}
            onClick={() => setActiveTab(tb.id)}
            className={`inline-flex items-center gap-2 rounded-xl px-3.5 py-2 text-xs font-semibold transition-colors border ${
              activeTab === tb.id
                ? 'bg-blue-600 text-white border-blue-500'
                : 'bg-slate-900/60 text-slate-300 border-slate-800 hover:text-slate-100'
            }`}
          >
            {tb.icon}
            <span>{tb.label}</span>
          </button>
        ))}
      </div>

      {/* 1. sheets-sync */}
      {activeTab === 'sheets' && (
        <section className="rounded-2xl border border-slate-800 bg-slate-900/50 p-5 space-y-4">
          <div className="flex items-center justify-between">
            <h2 className="text-base font-semibold text-slate-100">{t('ops.sheets.title')}</h2>
            <EntitlementGateBadge decision={feature('sheets-sync:private_oauth_and_rules')} onSelectLocked={setUpgradeBanner} />
          </div>

          <div className="grid grid-cols-1 md:grid-cols-3 gap-3">
            <input
              aria-label={t('ops.sheets.name')}
              value={sheetName}
              onChange={(e) => setSheetName(e.target.value)}
              placeholder={t('ops.sheets.name')}
              className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-slate-100"
            />
            <input
              aria-label={t('ops.sheets.sourceUrl')}
              value={sheetUrl}
              onChange={(e) => setSheetUrl(e.target.value)}
              placeholder="https://docs.google.com/spreadsheets/.../export?format=csv"
              className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-slate-100"
            />
            <select
              aria-label={t('ops.sheets.theme')}
              value={sheetTheme}
              onChange={(e) => setSheetTheme(e.target.value)}
              className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-slate-100"
            >
              <option value="retail_price">Listino Retail</option>
              <option value="restaurant_menu">Menù Ristorante</option>
              <option value="gym_schedule">Orari Palestra</option>
              <option value="clean_light">Clean Light</option>
            </select>
          </div>

          <label className="inline-flex items-center gap-2 text-xs text-slate-300">
            <input
              type="checkbox"
              checked={sheetHideOOS}
              onChange={(e) => setSheetHideOOS(e.target.checked)}
            />
            <span>{t('ops.sheets.hideOutOfStock')}</span>
          </label>

          {mode === 'pro' && (
            <div className="grid grid-cols-1 md:grid-cols-3 gap-3 pt-2 border-t border-slate-800">
              <div className="space-y-1">
                <div className="flex items-center justify-between">
                  <label htmlFor="sheet-auth-hdr" className="text-xs text-slate-300">{t('ops.sheets.authHeader')}</label>
                  <EntitlementGateBadge decision={feature('sheets-sync:private_oauth_and_rules')} onSelectLocked={setUpgradeBanner} />
                </div>
                <input
                  id="sheet-auth-hdr"
                  value={sheetAuthHeader}
                  onChange={(e) => setSheetAuthHeader(e.target.value)}
                  placeholder="Bearer ya29..."
                  className="w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-xs text-slate-100"
                />
              </div>
              <div className="space-y-1">
                <label htmlFor="sheet-refresh-sec" className="text-xs text-slate-300">{t('ops.common.refreshSec')}</label>
                <input
                  id="sheet-refresh-sec"
                  type="number"
                  min={30}
                  value={sheetRefreshSec}
                  onChange={(e) => setSheetRefreshSec(Number(e.target.value) || 300)}
                  className="w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-xs text-slate-100"
                />
              </div>
              <div className="space-y-1">
                <label htmlFor="sheet-css" className="text-xs text-slate-300">{t('ops.sheets.customCss')}</label>
                <input
                  id="sheet-css"
                  value={sheetCustomCss}
                  onChange={(e) => setSheetCustomCss(e.target.value)}
                  placeholder=".row-promo { font-weight: 800; }"
                  className="w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-xs text-slate-100"
                />
              </div>
            </div>
          )}

          <button
            type="button"
            onClick={async () => {
              try {
                await api.createOpsSheet({
                  name: sheetName,
                  source_url: sheetUrl,
                  theme_preset: sheetTheme,
                  hide_out_of_stock: sheetHideOOS,
                  auth_header: sheetAuthHeader,
                  refresh_interval_sec: sheetRefreshSec,
                  custom_css: sheetCustomCss,
                });
                setSheetName('');
                setSheetUrl('');
                onNotify(t('ops.saved'));
                await loadAll();
              } catch (e) {
                handleError(e);
              }
            }}
            className="inline-flex items-center gap-2 rounded-xl bg-blue-600 px-4 py-2 text-xs font-semibold text-white hover:bg-blue-700"
          >
            <Plus className="w-4 h-4" />
            <span>{t('ops.sheets.addBtn')}</span>
          </button>

          <div className="space-y-2 pt-2">
            {sheets.map((s) => (
              <div key={s.id} className="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-slate-800 bg-slate-950/60 p-3">
                <div>
                  <div className="text-sm font-semibold text-slate-100">{s.name}</div>
                  <div className="text-xs text-slate-400">
                    {s.slug} · {s.cached_rows?.length || 0} {t('ops.sheets.rows')} · {s.payload_sha256 ? s.payload_sha256.slice(0, 12) : 'pending'}
                  </div>
                </div>
                <div className="flex items-center gap-2">
                  <button
                    type="button"
                    onClick={async () => {
                      try {
                        await api.syncOpsSheet(s.id);
                        onNotify(t('ops.synced'));
                        await loadAll();
                      } catch (e) {
                        handleError(e);
                      }
                    }}
                    className="rounded-lg bg-emerald-600 px-3 py-1.5 text-xs font-semibold text-white"
                  >
                    {t('ops.syncNow')}
                  </button>
                  <button
                    type="button"
                    aria-label={t('ops.delete')}
                    onClick={async () => {
                      await api.deleteOpsSheet(s.id);
                      await loadAll();
                    }}
                    className="rounded-lg border border-slate-700 p-1.5 text-rose-400"
                  >
                    <Trash2 className="w-4 h-4" />
                  </button>
                </div>
              </div>
            ))}
          </div>
        </section>
      )}

      {/* 2. auth-dashboard-proxy */}
      {activeTab === 'proxy' && (
        <section className="rounded-2xl border border-slate-800 bg-slate-900/50 p-5 space-y-4">
          <div className="flex items-center justify-between">
            <h2 className="text-base font-semibold text-slate-100">{t('ops.proxy.title')}</h2>
            <EntitlementGateBadge decision={feature('auth-dashboard-proxy:header_token')} onSelectLocked={setUpgradeBanner} />
          </div>

          <div className="grid grid-cols-1 md:grid-cols-4 gap-3">
            <input
              aria-label={t('ops.proxy.name')}
              value={proxyName}
              onChange={(e) => setProxyName(e.target.value)}
              placeholder={t('ops.proxy.name')}
              className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-slate-100"
            />
            <input
              aria-label={t('ops.proxy.targetUrl')}
              value={proxyUrl}
              onChange={(e) => setProxyUrl(e.target.value)}
              placeholder="https://grafana.company.internal/d/kpi"
              className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-slate-100"
            />
            <select
              aria-label={t('ops.proxy.authType')}
              value={proxyAuthType}
              onChange={(e) => setProxyAuthType(e.target.value)}
              className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-slate-100"
            >
              <option value="bearer">Bearer Token</option>
              <option value="api_key">API Key</option>
              <option value="basic">Basic Auth</option>
              <option value="cookie">Session Cookie</option>
              <option value="sso_snapshot">SSO Snapshotter</option>
            </select>
            <input
              type="password"
              aria-label={t('ops.proxy.secret')}
              value={proxySecret}
              onChange={(e) => setProxySecret(e.target.value)}
              placeholder={t('ops.proxy.secret')}
              className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-slate-100"
            />
          </div>

          {mode === 'pro' && (
            <div className="grid grid-cols-1 md:grid-cols-2 gap-3 pt-2 border-t border-slate-800">
              <div className="space-y-1">
                <div className="flex items-center justify-between">
                  <label htmlFor="proxy-crop" className="text-xs text-slate-300">{t('ops.proxy.cropSelector')}</label>
                  <EntitlementGateBadge decision={feature('auth-dashboard-proxy:headless_snapshot_sso')} onSelectLocked={setUpgradeBanner} />
                </div>
                <input
                  id="proxy-crop"
                  value={proxyCropSelector}
                  onChange={(e) => setProxyCropSelector(e.target.value)}
                  placeholder="#kpi-grid"
                  className="w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-xs text-slate-100"
                />
              </div>
              <div className="space-y-1">
                <label htmlFor="proxy-refresh" className="text-xs text-slate-300">{t('ops.common.refreshSec')}</label>
                <input
                  id="proxy-refresh"
                  type="number"
                  min={15}
                  value={proxyRefreshSec}
                  onChange={(e) => setProxyRefreshSec(Number(e.target.value) || 300)}
                  className="w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-xs text-slate-100"
                />
              </div>
            </div>
          )}

          <button
            type="button"
            onClick={async () => {
              try {
                await api.createOpsAuthProxy({
                  name: proxyName,
                  target_url: proxyUrl,
                  auth_type: proxyAuthType,
                  secret: proxySecret,
                  crop_rect_selector: proxyCropSelector,
                  refresh_interval_sec: proxyRefreshSec,
                });
                setProxyName('');
                setProxyUrl('');
                setProxySecret('');
                onNotify(t('ops.saved'));
                await loadAll();
              } catch (e) {
                handleError(e);
              }
            }}
            className="inline-flex items-center gap-2 rounded-xl bg-blue-600 px-4 py-2 text-xs font-semibold text-white"
          >
            <Plus className="w-4 h-4" />
            <span>{t('ops.proxy.addBtn')}</span>
          </button>

          <div className="space-y-2">
            {proxies.map((p) => (
              <div key={p.id} className="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-slate-800 bg-slate-950/60 p-3">
                <div>
                  <div className="text-sm font-semibold text-slate-100">{p.name}</div>
                  <div className="text-xs text-slate-400">
                    {p.auth_type} · Vault AES-256-GCM: {p.has_secret ? 'Sealed' : 'None'}
                    {proxyTokenLinks[p.id] ? ` · ${proxyTokenLinks[p.id]}` : ''}
                  </div>
                </div>
                <div className="flex items-center gap-2">
                  <button
                    type="button"
                    onClick={async () => {
                      const res = await api.issueOpsProxyToken(p.id);
                      setProxyTokenLinks((prev) => ({ ...prev, [p.id]: res.proxy_path }));
                    }}
                    className="rounded-lg bg-indigo-600 px-3 py-1.5 text-xs font-semibold text-white"
                  >
                    {t('ops.proxy.issueToken')}
                  </button>
                  <button
                    type="button"
                    aria-label={t('ops.delete')}
                    onClick={async () => {
                      await api.deleteOpsAuthProxy(p.id);
                      await loadAll();
                    }}
                    className="rounded-lg border border-slate-700 p-1.5 text-rose-400"
                  >
                    <Trash2 className="w-4 h-4" />
                  </button>
                </div>
              </div>
            ))}
          </div>
        </section>
      )}

      {/* 3. room-signage */}
      {activeTab === 'room' && (
        <section className="rounded-2xl border border-slate-800 bg-slate-900/50 p-5 space-y-4">
          <div className="flex items-center justify-between">
            <h2 className="text-base font-semibold text-slate-100">{t('ops.room.title')}</h2>
            <EntitlementGateBadge decision={feature('room-signage:qr_instant_book')} onSelectLocked={setUpgradeBanner} />
          </div>

          <div className="grid grid-cols-1 md:grid-cols-3 gap-3">
            <input
              aria-label={t('ops.room.name')}
              value={roomName}
              onChange={(e) => setRoomName(e.target.value)}
              placeholder={t('ops.room.name')}
              className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-slate-100"
            />
            <input
              aria-label={t('ops.room.icsUrl')}
              value={roomIcsUrl}
              onChange={(e) => setRoomIcsUrl(e.target.value)}
              placeholder="https://calendar.google.com/calendar/ical/.../basic.ics"
              className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-slate-100"
            />
            <select
              aria-label={t('ops.room.theme')}
              value={roomTheme}
              onChange={(e) => setRoomTheme(e.target.value)}
              className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-slate-100"
            >
              <option value="classic_green_red">Classic Green / Red</option>
              <option value="dark_modern">Dark Modern</option>
            </select>
          </div>

          {mode === 'pro' && (
            <div className="flex flex-wrap items-center gap-4 pt-2 border-t border-slate-800 text-xs text-slate-300">
              <label className="inline-flex items-center gap-2">
                <input type="checkbox" checked={roomPrivacy} onChange={(e) => setRoomPrivacy(e.target.checked)} />
                <span>{t('ops.room.privacyMode')}</span>
                <EntitlementGateBadge decision={feature('room-signage:qr_instant_book')} onSelectLocked={setUpgradeBanner} />
              </label>
              <label className="inline-flex items-center gap-2">
                <input type="checkbox" checked={roomQrBook} onChange={(e) => setRoomQrBook(e.target.checked)} />
                <span>{t('ops.room.qrInstantBook')}</span>
              </label>
              <label className="inline-flex items-center gap-2">
                <span>{t('ops.room.autoReleaseMin')}</span>
                <input
                  type="number"
                  min={5}
                  value={roomAutoRelease}
                  onChange={(e) => setRoomAutoRelease(Number(e.target.value) || 10)}
                  className="w-20 rounded-md border border-slate-700 bg-slate-950 px-2 py-1 text-slate-100"
                />
              </label>
            </div>
          )}

          <button
            type="button"
            onClick={async () => {
              try {
                await api.createOpsRoom({
                  name: roomName,
                  ics_url: roomIcsUrl,
                  theme: roomTheme,
                  privacy_mode: roomPrivacy,
                  qr_instant_book: roomQrBook,
                  auto_release_min: roomAutoRelease,
                });
                setRoomName('');
                setRoomIcsUrl('');
                onNotify(t('ops.saved'));
                await loadAll();
              } catch (e) {
                handleError(e);
              }
            }}
            className="inline-flex items-center gap-2 rounded-xl bg-blue-600 px-4 py-2 text-xs font-semibold text-white"
          >
            <Plus className="w-4 h-4" />
            <span>{t('ops.room.addBtn')}</span>
          </button>

          <div className="space-y-2">
            {rooms.map((rm) => (
              <div key={rm.id} className="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-slate-800 bg-slate-950/60 p-3">
                <div>
                  <div className="text-sm font-semibold text-slate-100">{rm.name}</div>
                  <div className="text-xs text-slate-400">
                    /ops/room/{rm.slug} · {rm.cached_events?.length || 0} {t('ops.room.events')}
                  </div>
                </div>
                <div className="flex items-center gap-2">
                  <button
                    type="button"
                    onClick={async () => {
                      await api.syncOpsRoom(rm.id);
                      await loadAll();
                    }}
                    className="rounded-lg bg-emerald-600 px-3 py-1.5 text-xs font-semibold text-white"
                  >
                    {t('ops.syncNow')}
                  </button>
                  <button
                    type="button"
                    aria-label={t('ops.delete')}
                    onClick={async () => {
                      await api.deleteOpsRoom(rm.id);
                      await loadAll();
                    }}
                    className="rounded-lg border border-slate-700 p-1.5 text-rose-400"
                  >
                    <Trash2 className="w-4 h-4" />
                  </button>
                </div>
              </div>
            ))}
          </div>
        </section>
      )}

      {/* 4. emergency-override */}
      {activeTab === 'emergency' && (
        <section className="rounded-2xl border border-slate-800 bg-slate-900/50 p-5 space-y-4">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <h2 className="text-base font-semibold text-slate-100">{t('ops.emergency.title')}</h2>
            <button
              type="button"
              onClick={async () => {
                await api.clearEmergency();
                setConfirmEmergencyId(null);
                onNotify(t('ops.emergency.clearedMsg'));
                await loadAll();
              }}
              className="rounded-xl bg-emerald-600 px-4 py-2 text-xs font-semibold text-white"
            >
              {t('ops.emergency.clearAll')}
            </button>
          </div>

          <div className="grid grid-cols-1 md:grid-cols-3 gap-3">
            <input
              aria-label={t('ops.emergency.presetName')}
              value={emergName}
              onChange={(e) => setEmergName(e.target.value)}
              placeholder={t('ops.emergency.presetName')}
              className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-slate-100"
            />
            <input
              aria-label={t('ops.emergency.headline')}
              value={emergHeadline}
              onChange={(e) => setEmergHeadline(e.target.value)}
              placeholder={t('ops.emergency.headline')}
              className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-slate-100"
            />
            <select
              aria-label={t('ops.emergency.severity')}
              value={emergSeverity}
              onChange={(e) => setEmergSeverity(e.target.value as 'Extreme' | 'Severe' | 'Moderate')}
              className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-slate-100"
            >
              <option value="Extreme">Extreme</option>
              <option value="Severe">Severe</option>
              <option value="Moderate">Moderate</option>
            </select>
          </div>

          <label className="inline-flex items-center gap-2 text-xs text-slate-300">
            <input type="checkbox" checked={emergMuteRadio} onChange={(e) => setEmergMuteRadio(e.target.checked)} />
            <span>{t('ops.emergency.muteRadio')}</span>
          </label>

          {mode === 'pro' && (
            <div className="grid grid-cols-1 md:grid-cols-2 gap-3 pt-2 border-t border-slate-800">
              <div className="space-y-1">
                <div className="flex items-center justify-between">
                  <label htmlFor="em-cap" className="text-xs text-slate-300">{t('ops.emergency.capFeed')}</label>
                  <EntitlementGateBadge decision={feature('emergency-override:cap_mqtt_multizone')} onSelectLocked={setUpgradeBanner} />
                </div>
                <input
                  id="em-cap"
                  value={emergCapUrl}
                  onChange={(e) => setEmergCapUrl(e.target.value)}
                  placeholder="https://alerts.gov/cap.xml"
                  className="w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-xs text-slate-100"
                />
              </div>
              <div className="space-y-1">
                <label htmlFor="em-mqtt" className="text-xs text-slate-300">{t('ops.emergency.mqttTopic')}</label>
                <input
                  id="em-mqtt"
                  value={emergMqttTopic}
                  onChange={(e) => setEmergMqttTopic(e.target.value)}
                  placeholder="whysignage/alerts/evacuation"
                  className="w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-xs text-slate-100"
                />
              </div>
            </div>
          )}

          <button
            type="button"
            onClick={async () => {
              try {
                await api.createEmergencyPreset({
                  name: emergName,
                  headline: emergHeadline,
                  severity: emergSeverity,
                  mute_radio: emergMuteRadio,
                  cap_feed_url: emergCapUrl,
                  mqtt_topic: emergMqttTopic,
                });
                setEmergName('');
                setEmergHeadline('');
                onNotify(t('ops.saved'));
                await loadAll();
              } catch (e) {
                handleError(e);
              }
            }}
            className="inline-flex items-center gap-2 rounded-xl bg-blue-600 px-4 py-2 text-xs font-semibold text-white"
          >
            <Plus className="w-4 h-4" />
            <span>{t('ops.emergency.addPreset')}</span>
          </button>

          <div className="space-y-2">
            {emergPresets.map((p) => (
              <div key={p.id} className="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-slate-800 bg-slate-950/60 p-3">
                <div>
                  <div className="text-sm font-semibold text-slate-100">{p.name} — {p.headline}</div>
                  <div className="text-xs text-slate-400">Priority 999 · {p.severity} · Mute Audio: {String(p.mute_radio)}</div>
                </div>
                {confirmEmergencyId === p.id ? (
                  <div className="flex items-center gap-2">
                    <button
                      type="button"
                      onClick={async () => {
                        await api.triggerEmergency({ preset_id: p.id, confirm: true });
                        setConfirmEmergencyId(null);
                        onNotify(t('ops.emergency.triggeredMsg'));
                        await loadAll();
                      }}
                      className="rounded-lg bg-rose-600 px-3 py-1.5 text-xs font-bold text-white"
                    >
                      {t('ops.emergency.confirmStep2')}
                    </button>
                    <button
                      type="button"
                      onClick={() => setConfirmEmergencyId(null)}
                      className="rounded-lg border border-slate-700 px-2.5 py-1.5 text-xs text-slate-300"
                    >
                      {t('ops.close')}
                    </button>
                  </div>
                ) : (
                  <button
                    type="button"
                    onClick={() => setConfirmEmergencyId(p.id)}
                    className="rounded-lg bg-amber-600 px-3 py-1.5 text-xs font-semibold text-white"
                  >
                    {t('ops.emergency.activateStep1')}
                  </button>
                )}
              </div>
            ))}
          </div>

          {emergLogs.length > 0 && (
            <div className="pt-2 border-t border-slate-800 text-xs text-slate-400 space-y-1">
              <div className="font-semibold text-slate-200">{t('ops.emergency.auditLog')}</div>
              {emergLogs.slice(0, 5).map((l) => (
                <div key={l.id}>{l.activated_at} · [{l.trigger_source}] {l.headline} — {l.status}</div>
              ))}
            </div>
          )}
        </section>
      )}

      {/* 5. quick-store-remote */}
      {activeTab === 'remote' && (
        <section className="rounded-2xl border border-slate-800 bg-slate-900/50 p-5 space-y-4">
          <div className="flex items-center justify-between">
            <h2 className="text-base font-semibold text-slate-100">{t('ops.remote.title')}</h2>
            <EntitlementGateBadge decision={feature('quick-store-remote:custom_cards_and_multi_pin')} onSelectLocked={setUpgradeBanner} />
          </div>

          <div className="grid grid-cols-1 md:grid-cols-2 gap-3">
            <input
              aria-label={t('ops.remote.name')}
              value={remoteName}
              onChange={(e) => setRemoteName(e.target.value)}
              placeholder={t('ops.remote.name')}
              className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-slate-100"
            />
            <input
              aria-label={t('ops.remote.pin')}
              value={remotePin}
              onChange={(e) => setRemotePin(e.target.value)}
              placeholder="PIN (4-6 cifre)"
              maxLength={6}
              className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-slate-100"
            />
          </div>

          {mode === 'pro' && (
            <div className="flex flex-wrap items-center gap-3 pt-2 border-t border-slate-800 text-xs text-slate-300">
              <label className="inline-flex items-center gap-2">
                <input type="checkbox" checked={remoteAllowCustom} onChange={(e) => setRemoteAllowCustom(e.target.checked)} />
                <span>{t('ops.remote.allowCustom')}</span>
              </label>
              <input
                aria-label={t('ops.remote.hoursStart')}
                value={remoteActiveStart}
                onChange={(e) => setRemoteActiveStart(e.target.value)}
                placeholder="08:00"
                className="w-24 rounded-md border border-slate-700 bg-slate-950 px-2 py-1 text-slate-100"
              />
              <input
                aria-label={t('ops.remote.hoursEnd')}
                value={remoteActiveEnd}
                onChange={(e) => setRemoteActiveEnd(e.target.value)}
                placeholder="21:00"
                className="w-24 rounded-md border border-slate-700 bg-slate-950 px-2 py-1 text-slate-100"
              />
            </div>
          )}

          <button
            type="button"
            onClick={async () => {
              try {
                await api.createStoreRemote({
                  name: remoteName,
                  initial_pin: remotePin,
                  allow_custom_text: remoteAllowCustom,
                  active_hours_start: remoteActiveStart,
                  active_hours_end: remoteActiveEnd,
                });
                setRemoteName('');
                onNotify(t('ops.saved'));
                await loadAll();
              } catch (e) {
                handleError(e);
              }
            }}
            className="inline-flex items-center gap-2 rounded-xl bg-blue-600 px-4 py-2 text-xs font-semibold text-white"
          >
            <Plus className="w-4 h-4" />
            <span>{t('ops.remote.addBtn')}</span>
          </button>

          <div className="space-y-2">
            {remotes.map((rm) => (
              <div key={rm.id} className="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-slate-800 bg-slate-950/60 p-3">
                <div>
                  <div className="text-sm font-semibold text-slate-100">{rm.name}</div>
                  <div className="text-xs text-slate-400">PWA: /r/{rm.short_token} · PINs: {rm.pins?.length || 0}</div>
                </div>
                <a
                  href={`/r/${rm.short_token}`}
                  target="_blank"
                  rel="noreferrer"
                  className="inline-flex items-center gap-1 text-xs font-semibold text-blue-400 hover:underline"
                >
                  <span>{t('ops.openLink')}</span>
                  <ExternalLink className="w-3.5 h-3.5" />
                </a>
              </div>
            ))}
          </div>
        </section>
      )}

      {/* 6. social-reviews */}
      {activeTab === 'reviews' && (
        <section className="rounded-2xl border border-slate-800 bg-slate-900/50 p-5 space-y-4">
          <div className="flex items-center justify-between">
            <h2 className="text-base font-semibold text-slate-100">{t('ops.reviews.title')}</h2>
            <EntitlementGateBadge decision={feature('social-reviews:auto_sync_and_moderation')} onSelectLocked={setUpgradeBanner} />
          </div>

          <div className="grid grid-cols-1 md:grid-cols-4 gap-3">
            <input
              aria-label={t('ops.reviews.name')}
              value={revName}
              onChange={(e) => setRevName(e.target.value)}
              placeholder={t('ops.reviews.name')}
              className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-slate-100"
            />
            <input
              aria-label={t('ops.reviews.feedOrPlace')}
              value={revPlaceOrUrl}
              onChange={(e) => setRevPlaceOrUrl(e.target.value)}
              placeholder="Feed JSON URL"
              className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-slate-100"
            />
            <select
              aria-label={t('ops.reviews.minStars')}
              value={revMinStars}
              onChange={(e) => setRevMinStars(Number(e.target.value))}
              className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-slate-100"
            >
              <option value={5}>5 ★</option>
              <option value={4}>4–5 ★</option>
              <option value={3}>3–5 ★</option>
            </select>
            <input
              aria-label={t('ops.reviews.ctaUrl')}
              value={revCtaUrl}
              onChange={(e) => setRevCtaUrl(e.target.value)}
              placeholder="https://g.page/r/.../review"
              className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-slate-100"
            />
          </div>

          {mode === 'pro' && (
            <input
              aria-label={t('ops.reviews.excludeKeywords')}
              value={revExclude}
              onChange={(e) => setRevExclude(e.target.value)}
              placeholder={t('ops.reviews.excludeKeywords')}
              className="w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-xs text-slate-100"
            />
          )}

          <button
            type="button"
            onClick={async () => {
              try {
                await api.createReviewSource({
                  name: revName,
                  provider: 'json_feed',
                  feed_url: revPlaceOrUrl,
                  min_stars: revMinStars,
                  review_cta_url: revCtaUrl,
                  exclude_keywords: revExclude,
                });
                setRevName('');
                setRevPlaceOrUrl('');
                onNotify(t('ops.saved'));
                await loadAll();
              } catch (e) {
                handleError(e);
              }
            }}
            className="inline-flex items-center gap-2 rounded-xl bg-blue-600 px-4 py-2 text-xs font-semibold text-white"
          >
            <Plus className="w-4 h-4" />
            <span>{t('ops.reviews.addBtn')}</span>
          </button>

          <div className="space-y-2">
            {reviewSources.map((src) => (
              <div key={src.id} className="rounded-xl border border-slate-800 bg-slate-950/60 p-3 space-y-2">
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <div>
                    <div className="text-sm font-semibold text-slate-100">{src.name}</div>
                    <div className="text-xs text-slate-400">Min {src.min_stars}★ · /ops/reviews/{src.slug}</div>
                  </div>
                  <div className="flex items-center gap-2">
                    <button
                      type="button"
                      onClick={async () => {
                        const list = await api.listSourceReviews(src.id);
                        setReviewsBySource((prev) => ({ ...prev, [src.id]: list }));
                      }}
                      className="rounded-lg bg-indigo-600 px-3 py-1.5 text-xs font-semibold text-white"
                    >
                      {t('ops.reviews.moderateBtn')}
                    </button>
                  </div>
                </div>
                {(reviewsBySource[src.id] || []).map((rv) => (
                  <div key={rv.id} className="flex items-center justify-between text-xs border-t border-slate-800 pt-2 text-slate-300">
                    <span>{rv.author_name} ({rv.rating}★): {rv.comment}</span>
                    <button
                      type="button"
                      onClick={async () => {
                        const next = rv.status === 'approved' ? 'hidden' : 'approved';
                        await api.moderateReview(rv.id, next);
                        const list = await api.listSourceReviews(src.id);
                        setReviewsBySource((prev) => ({ ...prev, [src.id]: list }));
                      }}
                      className="text-amber-400 font-semibold"
                    >
                      {rv.status}
                    </button>
                  </div>
                ))}
              </div>
            ))}
          </div>
        </section>
      )}

      {/* 7. sponsor-sov */}
      {activeTab === 'sponsor' && (
        <section className="rounded-2xl border border-slate-800 bg-slate-900/50 p-5 space-y-4">
          <div className="flex items-center justify-between">
            <h2 className="text-base font-semibold text-slate-100">{t('ops.sponsor.title')}</h2>
            <EntitlementGateBadge decision={feature('sponsor-sov:client_portal_and_pdf')} onSelectLocked={setUpgradeBanner} />
          </div>

          <div className="grid grid-cols-1 md:grid-cols-4 gap-3">
            <input
              aria-label={t('ops.sponsor.campaignName')}
              value={spName}
              onChange={(e) => setSpName(e.target.value)}
              placeholder={t('ops.sponsor.campaignName')}
              className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-slate-100"
            />
            <input
              aria-label={t('ops.sponsor.sponsorName')}
              value={spSponsor}
              onChange={(e) => setSpSponsor(e.target.value)}
              placeholder={t('ops.sponsor.sponsorName')}
              className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-slate-100"
            />
            <input
              aria-label={t('ops.sponsor.tag')}
              value={spTag}
              onChange={(e) => setSpTag(e.target.value)}
              placeholder="campaign-tag"
              className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-slate-100"
            />
            <input
              type="number"
              aria-label={t('ops.sponsor.playsPerHour')}
              value={spPlaysHr}
              onChange={(e) => setSpPlaysHr(Number(e.target.value) || 6)}
              placeholder="Plays/hr"
              className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-slate-100"
            />
          </div>

          {mode === 'pro' && (
            <div className="grid grid-cols-1 md:grid-cols-2 gap-3 pt-2 border-t border-slate-800">
              <input
                type="number"
                aria-label={t('ops.sponsor.sovPct')}
                value={spSovPct}
                onChange={(e) => setSpSovPct(Number(e.target.value) || 20)}
                placeholder="SoV %"
                className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-xs text-slate-100"
              />
              <input
                aria-label={t('ops.sponsor.whiteLabel')}
                value={spBrand}
                onChange={(e) => setSpBrand(e.target.value)}
                placeholder={t('ops.sponsor.whiteLabel')}
                className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-xs text-slate-100"
              />
            </div>
          )}

          <button
            type="button"
            onClick={async () => {
              try {
                await api.createSponsorCampaign({
                  name: spName,
                  sponsor_name: spSponsor,
                  campaign_tag: spTag,
                  guaranteed_plays_per_hour: spPlaysHr,
                  sov_weight_pct: spSovPct,
                  white_label_brand: spBrand,
                });
                setSpName('');
                setSpSponsor('');
                setSpTag('');
                onNotify(t('ops.saved'));
                await loadAll();
              } catch (e) {
                handleError(e);
              }
            }}
            className="inline-flex items-center gap-2 rounded-xl bg-blue-600 px-4 py-2 text-xs font-semibold text-white"
          >
            <Plus className="w-4 h-4" />
            <span>{t('ops.sponsor.addBtn')}</span>
          </button>

          <div className="space-y-2">
            {campaigns.map((c) => {
              const st = statsByCampaign[c.id];
              return (
                <div key={c.id} className="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-slate-800 bg-slate-950/60 p-3">
                  <div>
                    <div className="text-sm font-semibold text-slate-100">{c.name} — {c.sponsor_name}</div>
                    <div className="text-xs text-slate-400">
                      Tag: {c.campaign_tag} · /sponsor/report/{c.report_token}
                      {st ? ` · Plays: ${st.total_plays} (${st.fulfillment_pct.toFixed(1)}%)` : ''}
                    </div>
                  </div>
                  <div className="flex items-center gap-2">
                    <button
                      type="button"
                      onClick={async () => {
                        const res = await api.getSponsorStats(c.id);
                        setStatsByCampaign((prev) => ({ ...prev, [c.id]: res }));
                      }}
                      className="rounded-lg bg-emerald-600 px-3 py-1.5 text-xs font-semibold text-white"
                    >
                      {t('ops.sponsor.calcPop')}
                    </button>
                  </div>
                </div>
              );
            })}
          </div>
        </section>
      )}

      {/* 8. weather-triggers */}
      {activeTab === 'weather' && (
        <section className="rounded-2xl border border-slate-800 bg-slate-900/50 p-5 space-y-4">
          <div className="flex items-center justify-between">
            <h2 className="text-base font-semibold text-slate-100">{t('ops.weather.title')}</h2>
            <div className="flex items-center gap-2">
              <EntitlementGateBadge decision={feature('weather-triggers:advanced_matrix')} onSelectLocked={setUpgradeBanner} />
              <button
                type="button"
                onClick={async () => {
                  await api.evaluateWeatherTriggers();
                  onNotify(t('ops.weather.evaluatedMsg'));
                  await loadAll();
                }}
                className="rounded-xl bg-emerald-600 px-3 py-1.5 text-xs font-semibold text-white"
              >
                {t('ops.weather.evaluateNow')}
              </button>
            </div>
          </div>

          <div className="grid grid-cols-1 md:grid-cols-3 gap-3">
            <input
              aria-label={t('ops.weather.ruleName')}
              value={wtName}
              onChange={(e) => setWtName(e.target.value)}
              placeholder={t('ops.weather.ruleName')}
              className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-slate-100"
            />
            <select
              aria-label={t('ops.weather.preset')}
              value={wtPreset}
              onChange={(e) => setWtPreset(e.target.value as 'hot_28c' | 'rain' | 'cold_5c' | 'wind_40kmh')}
              className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-slate-100"
            >
              <option value="hot_28c">{t('ops.weather.presetHot')}</option>
              <option value="rain">{t('ops.weather.presetRain')}</option>
              <option value="cold_5c">{t('ops.weather.presetCold')}</option>
              <option value="wind_40kmh">{t('ops.weather.presetWind')}</option>
            </select>
            <select
              aria-label={t('ops.weather.playlist')}
              value={wtPlaylistId}
              onChange={(e) => setWtPlaylistId(e.target.value)}
              className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-slate-100"
            >
              <option value="">{t('ops.weather.selectPlaylist')}</option>
              {playlists.map((pl) => (
                <option key={pl.id} value={pl.id}>{pl.name}</option>
              ))}
            </select>
          </div>

          {mode === 'pro' && (
            <div className="grid grid-cols-1 md:grid-cols-3 gap-3 pt-2 border-t border-slate-800">
              <select
                aria-label={t('ops.weather.device')}
                value={wtDeviceId}
                onChange={(e) => setWtDeviceId(e.target.value)}
                className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-xs text-slate-100"
              >
                <option value="*">{t('ops.weather.allDevices')}</option>
                {devices.map((d) => (
                  <option key={d.id} value={d.id}>{d.name}</option>
                ))}
              </select>
              <select
                aria-label={t('ops.weather.logicOp')}
                value={wtLogicOp}
                onChange={(e) => setWtLogicOp(e.target.value as 'AND' | 'OR')}
                className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-xs text-slate-100"
              >
                <option value="AND">AND</option>
                <option value="OR">OR</option>
              </select>
              <input
                type="number"
                aria-label={t('ops.weather.hysteresisMin')}
                value={wtHoldMin}
                onChange={(e) => setWtHoldMin(Number(e.target.value) || 30)}
                placeholder="Hysteresis (min)"
                className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-xs text-slate-100"
              />
            </div>
          )}

          <button
            type="button"
            onClick={async () => {
              try {
                const condMap = {
                  hot_28c: { act: [{ metric: 'temp_c', operator: 'gte', value: 28 }], deact: [{ metric: 'temp_c', operator: 'lt', value: 26.5 }] },
                  rain: { act: [{ metric: 'condition', operator: 'eq', value: 0, text: 'rain' }], deact: [{ metric: 'condition', operator: 'eq', value: 0, text: 'clear' }] },
                  cold_5c: { act: [{ metric: 'temp_c', operator: 'lte', value: 5 }], deact: [{ metric: 'temp_c', operator: 'gte', value: 7 }] },
                  wind_40kmh: { act: [{ metric: 'wind_kmh', operator: 'gte', value: 40 }], deact: [{ metric: 'wind_kmh', operator: 'lt', value: 30 }] },
                }[wtPreset];
                await api.createWeatherTrigger({
                  name: wtName,
                  device_id: wtDeviceId,
                  playlist_id: wtPlaylistId,
                  logic_op: wtLogicOp,
                  activate_conditions: condMap.act,
                  deactivate_conditions: condMap.deact,
                  hysteresis_hold_min: wtHoldMin,
                });
                setWtName('');
                onNotify(t('ops.saved'));
                await loadAll();
              } catch (e) {
                handleError(e);
              }
            }}
            className="inline-flex items-center gap-2 rounded-xl bg-blue-600 px-4 py-2 text-xs font-semibold text-white"
          >
            <Plus className="w-4 h-4" />
            <span>{t('ops.weather.addBtn')}</span>
          </button>

          <div className="space-y-2">
            {weatherTriggers.map((wt) => (
              <div key={wt.id} className="rounded-xl border border-slate-800 bg-slate-950/60 p-3 space-y-1">
                <div className="flex items-center justify-between">
                  <div className="text-sm font-semibold text-slate-100">{wt.name}</div>
                  <button
                    type="button"
                    onClick={async () => {
                      const logs = await api.listWeatherTriggerLogs(wt.id);
                      setWeatherLogs((prev) => ({ ...prev, [wt.id]: logs }));
                    }}
                    className="text-xs font-semibold text-blue-400"
                  >
                    {t('ops.weather.viewLogs')}
                  </button>
                </div>
                <div className="text-xs text-slate-400">
                  {wt.logic_op} · Hold {wt.hysteresis_hold_min}m · {wt.is_active ? 'ACTIVE' : 'IDLE'}
                </div>
                {(weatherLogs[wt.id] || []).slice(0, 3).map((lg) => (
                  <div key={lg.id} className="text-[11px] text-slate-300">
                    {lg.created_at} · {lg.event} ({lg.temp_c}°C)
                  </div>
                ))}
              </div>
            ))}
          </div>
        </section>
      )}
    </div>
  );
};
