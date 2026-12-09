import React, { useCallback, useEffect, useState } from 'react';
import {
  AlertTriangle,
  Barcode,
  BusFront,
  Camera,
  CheckCircle2,
  Clock4,
  Globe2,
  Leaf,
  MessageSquare,
  Plus,
  RefreshCw,
  Trash2,
  Tv2,
} from 'lucide-react';
import { api } from '../api';
import { useI18n } from '../i18n';
import type {
  AdvCapabilitiesCheckResponse,
  AdvCommsBridge,
  AdvCommsMessage,
  AdvDOOHReconciliation,
  AdvDOOHVastConfig,
  AdvEcoESGSummary,
  AdvEcoPowerListItem,
  AdvHoursDutyConfig,
  AdvLocalizerSlide,
  AdvScanKiosk,
  AdvTransitBoard,
  AdvWebClipper,
  Device,
  EntitlementContext,
  EntitlementsResponse,
  FeatureDecision,
  Playlist,
} from '../types';
import { EasyProModeSwitch, EntitlementGateBadge } from './EasyProModeSwitch';

type AdvTab =
  | 'eco'
  | 'comms'
  | 'localizer'
  | 'transit'
  | 'clipper'
  | 'scan'
  | 'dooh'
  | 'hours';

interface Props {
  devices: Device[];
  playlists: Playlist[];
  uiMode?: 'easy' | 'pro';
  canManage?: boolean;
  refreshSignal?: number;
  onRefresh: () => void;
  onNotify: (msg: string) => void;
}

export const AdvancedSuiteView: React.FC<Props> = ({
  devices,
  uiMode: initialMode = 'easy',
  canManage = true,
  refreshSignal = 0,
  onNotify,
}) => {
  const { t } = useI18n();
  const [mode, setMode] = useState<'easy' | 'pro'>(initialMode);
  const [activeTab, setActiveTab] = useState<AdvTab>('eco');
  const [entitlements, setEntitlements] = useState<EntitlementsResponse | null>(null);
  const [upgradeBanner, setUpgradeBanner] = useState<FeatureDecision | null>(null);
  const [capCheck, setCapCheck] = useState<AdvCapabilitiesCheckResponse | null>(null);
  const [loading, setLoading] = useState(false);

  // Module datasets
  const [ecoItems, setEcoItems] = useState<AdvEcoPowerListItem[]>([]);
  const [esgSummary, setEsgSummary] = useState<AdvEcoESGSummary | null>(null);
  const [bridges, setBridges] = useState<AdvCommsBridge[]>([]);
  const [messagesByBridge, setMessagesByBridge] = useState<Record<string, AdvCommsMessage[]>>({});
  const [localizers, setLocalizers] = useState<AdvLocalizerSlide[]>([]);
  const [transitBoards, setTransitBoards] = useState<AdvTransitBoard[]>([]);
  const [clippers, setClippers] = useState<AdvWebClipper[]>([]);
  const [scanKiosks, setScanKiosks] = useState<AdvScanKiosk[]>([]);
  const [scanStats, setScanStats] = useState<Record<string, number>>({});
  const [doohConfigs, setDoohConfigs] = useState<AdvDOOHVastConfig[]>([]);
  const [doohRecs, setDoohRecs] = useState<Record<string, AdvDOOHReconciliation>>({});
  const [hoursConfigs, setHoursConfigs] = useState<AdvHoursDutyConfig[]>([]);

  // Plugin 9: eco-power-cec form
  const [ecoName, setEcoName] = useState('');
  const [ecoDeviceId, setEcoDeviceId] = useState('*');
  const [ecoInches, setEcoInches] = useState(55);
  const [ecoProtocol, setEcoProtocol] = useState('auto');
  const [ecoAutoSunset, setEcoAutoSunset] = useState(true);
  const [ecoNightDimPct, setEcoNightDimPct] = useState(30);
  const [ecoLat, setEcoLat] = useState(45.4642);
  const [ecoLon, setEcoLon] = useState(9.19);
  const [ecoTimezone, setEcoTimezone] = useState('Europe/Rome');
  const [ecoTariff, setEcoTariff] = useState(0.28);

  // Plugin 10: internal-comms-bridge form
  const [commsName, setCommsName] = useState('');
  const [commsProvider, setCommsProvider] = useState('slack');
  const [commsFeedUrl, setCommsFeedUrl] = useState('');
  const [commsSecret, setCommsSecret] = useState('');
  const [commsAuthToken, setCommsAuthToken] = useState('');
  const [commsOAuthTenantId, setCommsOAuthTenantId] = useState('');
  const [commsOAuthClientId, setCommsOAuthClientId] = useState('');
  const [commsOAuthClientSecret, setCommsOAuthClientSecret] = useState('');
  const [commsOAuthScope, setCommsOAuthScope] = useState('https://graph.microsoft.com/.default');
  const [commsModeration, setCommsModeration] = useState(false);
  const [commsHashtag, setCommsHashtag] = useState('#lobby');

  // Plugin 11: auto-localizer form
  const [locName, setLocName] = useState('');
  const [locTitle, setLocTitle] = useState('');
  const [locBody, setLocBody] = useState('');
  const [locTargets, setLocTargets] = useState('it,es,fr,de');
  const [locGlossary, setLocGlossary] = useState('WhySignage,Radio Granellìk');
  const [locProvider, setLocProvider] = useState('deepl');
  const [locApiKey, setLocApiKey] = useState('');
  const [locQrSwitcher, setLocQrSwitcher] = useState(true);

  // Plugin 12: transit-departures form
  const [trName, setTrName] = useState('');
  const [trStaticUrl, setTrStaticUrl] = useState('');
  const [trRtUrl, setTrRtUrl] = useState('');
  const [trRadius, setTrRadius] = useState(500);
  const [trWalkMin, setTrWalkMin] = useState(2);
  const [trMultiStop, setTrMultiStop] = useState(false);

  // Plugin 13: smart-web-clipper form
  const [wcName, setWcName] = useState('');
  const [wcUrl, setWcUrl] = useState('');
  const [wcCookieKiller, setWcCookieKiller] = useState(true);
  const [wcSelector, setWcSelector] = useState('');
  const [wcThreshold, setWcThreshold] = useState(3);

  // Plugin 14: scan-and-check form
  const [skName, setSkName] = useState('');
  const [skCurrency, setSkCurrency] = useState('EUR');
  const [skErpUrl, setSkErpUrl] = useState('');
  const [skErpAuth, setSkErpAuth] = useState('');
  const [skCsvSample, setSkCsvSample] = useState(
    'barcode,sku,name,price_cents,promo_price_cents,stock_qty\n8001120001234,SKU1,Espresso Pods,890,690,12',
  );

  // Plugin 15: programmatic-dooh form
  const [doohName, setDoohName] = useState('');
  const [doohVastUrl, setDoohVastUrl] = useState('');
  const [doohFloorCpm, setDoohFloorCpm] = useState(8);
  const [doohBlockedIab, setDoohBlockedIab] = useState('IAB25,IAB26-1');

  // Plugin 16: smart-hours-duty form
  const [hrName, setHrName] = useState('');
  const [hrTimezone, setHrTimezone] = useState('Europe/Rome');
  const [hrFallbackVenue, setHrFallbackVenue] = useState('');
  const [hrFallbackAddr, setHrFallbackAddr] = useState('');
  const [hrHolidays, setHrHolidays] = useState('2026-12-25,2026-01-01');
  const [hrRosterCsv, setHrRosterCsv] = useState(
    'duty_date,venue_name,address,phone,latitude,longitude,open_hours\n2026-12-25,Farmacia San Marco,Via Solferino 18,+3902123456,45.4751,9.1889,24h',
  );

  const loadAll = useCallback(async () => {
    setLoading(true);
    try {
      const [ent, eco, esg, cb, loc, tr, wc, sk, dooh, hr] = await Promise.all([
        api.getEntitlements().catch(() => null),
        api.listAdvEcoPower().catch(() => []),
        api.getAdvEcoESGReport().catch(() => null),
        api.listAdvCommsBridges().catch(() => []),
        api.listAdvLocalizers().catch(() => []),
        api.listAdvTransit().catch(() => []),
        api.listAdvClippers().catch(() => []),
        api.listAdvScanKiosks().catch(() => []),
        api.listAdvDOOHVast().catch(() => []),
        api.listAdvHoursDuty().catch(() => []),
      ]);
      if (ent) setEntitlements(ent);
      setEcoItems(Array.isArray(eco) ? eco : []);
      setEsgSummary(esg?.summary || null);
      setBridges(Array.isArray(cb) ? cb : []);
      setLocalizers(Array.isArray(loc) ? loc : []);
      setTransitBoards(Array.isArray(tr) ? tr : []);
      setClippers(Array.isArray(wc) ? wc : []);
      setScanKiosks(Array.isArray(sk) ? sk : []);
      setDoohConfigs(Array.isArray(dooh) ? dooh : []);
      setHoursConfigs(Array.isArray(hr) ? hr : []);
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void loadAll();
  }, [loadAll, refreshSignal]);

  // Run non-blocking hardware compatibility check on hardware-dependent tabs
  useEffect(() => {
    const slug =
      activeTab === 'eco'
        ? 'eco-power-cec'
        : activeTab === 'scan'
          ? 'scan-and-check'
          : '';
    if (!slug) {
      setCapCheck(null);
      return;
    }
    api
      .checkAdvCapabilities(slug)
      .then((res) => setCapCheck(res))
      .catch(() => setCapCheck(null));
  }, [activeTab, devices.length, refreshSignal]);

  const feature = (key: string): FeatureDecision | undefined => entitlements?.features?.[key];

  const handleError = (err: unknown) => {
    const msg = err instanceof Error ? err.message : String(err);
    onNotify(msg);
  };

  const tabs: Array<{ id: AdvTab; label: string; icon: React.ReactNode }> = [
    { id: 'eco', label: t('adv.tabs.eco'), icon: <Leaf className="w-4 h-4" /> },
    { id: 'comms', label: t('adv.tabs.comms'), icon: <MessageSquare className="w-4 h-4" /> },
    { id: 'localizer', label: t('adv.tabs.localizer'), icon: <Globe2 className="w-4 h-4" /> },
    { id: 'transit', label: t('adv.tabs.transit'), icon: <BusFront className="w-4 h-4" /> },
    { id: 'clipper', label: t('adv.tabs.clipper'), icon: <Camera className="w-4 h-4" /> },
    { id: 'scan', label: t('adv.tabs.scan'), icon: <Barcode className="w-4 h-4" /> },
    { id: 'dooh', label: t('adv.tabs.dooh'), icon: <Tv2 className="w-4 h-4" /> },
    { id: 'hours', label: t('adv.tabs.hours'), icon: <Clock4 className="w-4 h-4" /> },
  ];

  const isSelfHosted = !entitlements || entitlements.context.deployment_mode !== 'cloud';

  return (
    <div className="space-y-5">
      {/* Header + Easy/Pro Switch + Self-Hosted / Cloud Entitlement Status */}
      <div className="flex flex-wrap items-center justify-between gap-4 rounded-2xl border border-slate-800 bg-slate-900/60 p-4">
        <div>
          <h1 className="text-xl font-bold text-slate-100">{t('adv.title')}</h1>
          <p className="text-xs text-slate-400 mt-0.5">{t('adv.subtitle')}</p>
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

      {/* Upgrade Banner for locked Cloud features */}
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

      {/* Non-blocking Capability Warning Banner (HDMI-CEC, DDC/CI, USB HID fallback) */}
      {capCheck && capCheck.warnings.length > 0 && (
        <div
          role="status"
          className="rounded-xl border border-amber-500/40 bg-amber-950/30 p-3 text-xs text-amber-200 space-y-1"
        >
          <div className="flex items-center gap-2 font-semibold text-amber-300">
            <AlertTriangle className="w-4 h-4" />
            <span>{t('adv.capabilityWarningTitle')}</span>
          </div>
          <ul className="list-disc pl-5 space-y-0.5 text-amber-200/90">
            {capCheck.warnings.slice(0, 4).map((w, i) => (
              <li key={`${w.device_id}-${w.code}-${i}`}>
                <span className="font-mono text-[11px] text-amber-400">[{w.code}]</span>{' '}
                <strong>{w.device_name || w.device_id}</strong>: {w.message}
              </li>
            ))}
          </ul>
        </div>
      )}

      {/* Plugin Sub-Navigation */}
      <div className="flex flex-wrap gap-2" role="tablist" aria-label={t('adv.title')}>
        {tabs.map((tb) => (
          <button
            key={tb.id}
            type="button"
            role="tab"
            aria-selected={activeTab === tb.id}
            onClick={() => setActiveTab(tb.id)}
            className={`inline-flex items-center gap-2 rounded-xl px-3.5 py-2 text-xs font-semibold transition ${
              activeTab === tb.id
                ? 'bg-emerald-600 text-white shadow'
                : 'border border-slate-800 bg-slate-900/60 text-slate-300 hover:bg-slate-800'
            }`}
          >
            {tb.icon}
            <span>{tb.label}</span>
          </button>
        ))}
      </div>

      {/* 9. eco-power-cec */}
      {activeTab === 'eco' && (
        <section className="rounded-2xl border border-slate-800 bg-slate-900/50 p-5 space-y-4">
          <div className="flex items-center justify-between">
            <h2 className="text-base font-semibold text-slate-100">{t('adv.eco.title')}</h2>
            <div className="flex items-center gap-2">
              <button
                type="button"
                onClick={async () => {
                  try {
                    const blob = await api.downloadAdvEcoESGReport('csv');
                    const url = URL.createObjectURL(blob);
                    const a = document.createElement('a');
                    a.href = url;
                    a.download = 'whysignage-esg-report.csv';
                    a.click();
                    URL.revokeObjectURL(url);
                  } catch (e) {
                    handleError(e);
                  }
                }}
                className="rounded-lg border border-slate-700 bg-slate-800 px-2.5 py-1 text-xs font-medium text-slate-200 hover:bg-slate-700"
              >
                {t('adv.eco.exportCsv')}
              </button>
              <button
                type="button"
                onClick={async () => {
                  try {
                    const blob = await api.downloadAdvEcoESGReport('pdf');
                    const url = URL.createObjectURL(blob);
                    const a = document.createElement('a');
                    a.href = url;
                    a.download = 'whysignage-esg-report.pdf';
                    a.click();
                    URL.revokeObjectURL(url);
                  } catch (e) {
                    handleError(e);
                  }
                }}
                className="rounded-lg bg-emerald-600 px-2.5 py-1 text-xs font-semibold text-white hover:bg-emerald-500"
              >
                {t('adv.eco.exportPdf')}
              </button>
              <EntitlementGateBadge decision={feature('eco-power-cec:esg_carbon_report')} onSelectLocked={setUpgradeBanner} />
            </div>
          </div>

          {esgSummary && (
            <div className="grid grid-cols-1 sm:grid-cols-3 gap-3">
              <div className="rounded-xl border border-slate-800 bg-slate-950/70 p-3">
                <div className="text-[11px] text-slate-400">{t('adv.eco.kwhSaved')}</div>
                <div className="text-lg font-bold text-emerald-400">{esgSummary.total_kwh_saved.toFixed(2)} kWh</div>
              </div>
              <div className="rounded-xl border border-slate-800 bg-slate-950/70 p-3">
                <div className="text-[11px] text-slate-400">{t('adv.eco.eurSaved')}</div>
                <div className="text-lg font-bold text-sky-400">€ {esgSummary.total_eur_saved.toFixed(2)}</div>
              </div>
              <div className="rounded-xl border border-slate-800 bg-slate-950/70 p-3">
                <div className="text-[11px] text-slate-400">{t('adv.eco.co2Saved')}</div>
                <div className="text-lg font-bold text-amber-300">{esgSummary.total_co2_kg_saved.toFixed(2)} kg CO₂</div>
              </div>
            </div>
          )}

          <div className="grid grid-cols-1 md:grid-cols-4 gap-3">
            <input
              aria-label={t('adv.eco.name')}
              value={ecoName}
              onChange={(e) => setEcoName(e.target.value)}
              placeholder={t('adv.eco.name')}
              className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-slate-100"
            />
            <select
              aria-label={t('adv.eco.device')}
              value={ecoDeviceId}
              onChange={(e) => setEcoDeviceId(e.target.value)}
              className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-slate-100"
            >
              <option value="*">All Screens (*)</option>
              {devices.map((d) => (
                <option key={d.id} value={d.id}>{d.name}</option>
              ))}
            </select>
            <input
              type="number"
              aria-label={t('adv.eco.inches')}
              value={ecoInches}
              onChange={(e) => setEcoInches(Number(e.target.value) || 55)}
              className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-slate-100"
            />
            <label className="flex items-center gap-2 rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-xs text-slate-200">
              <input
                type="checkbox"
                checked={ecoAutoSunset}
                onChange={(e) => setEcoAutoSunset(e.target.checked)}
              />
              {t('adv.eco.autoSunset')}
            </label>
          </div>

          {mode === 'pro' && (
            <div className="grid grid-cols-1 md:grid-cols-4 gap-3 pt-2 border-t border-slate-800/80">
              <select
                aria-label={t('adv.eco.protocol')}
                value={ecoProtocol}
                onChange={(e) => setEcoProtocol(e.target.value)}
                className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-slate-100"
              >
                <option value="auto">Auto (CEC / DDC / Blackout)</option>
                <option value="hdmi_cec">HDMI-CEC</option>
                <option value="ddc_ci">DDC/CI</option>
                <option value="blackout_fallback">Blackout #000 Fallback</option>
              </select>
              <input
                type="number"
                aria-label={t('adv.eco.nightDim')}
                value={ecoNightDimPct}
                onChange={(e) => setEcoNightDimPct(Number(e.target.value) || 30)}
                placeholder="Dim %"
                className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-slate-100"
              />
              <input
                type="number"
                step="0.0001"
                aria-label={t('adv.eco.coordinates')}
                value={ecoLat}
                onChange={(e) => setEcoLat(Number(e.target.value) || 0)}
                placeholder="Latitude"
                className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-slate-100"
              />
              <input
                aria-label={t('adv.eco.timezone')}
                value={ecoTimezone}
                onChange={(e) => setEcoTimezone(e.target.value)}
                placeholder="Europe/Rome"
                className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-slate-100"
              />
              <input
                type="number"
                step="0.01"
                aria-label={t('adv.eco.tariff')}
                value={ecoTariff}
                onChange={(e) => setEcoTariff(Number(e.target.value) || 0.28)}
                placeholder="EUR / kWh"
                className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-slate-100"
              />
            </div>
          )}

          <button
            type="button"
            onClick={async () => {
              if (!ecoName.trim()) return;
              try {
                await api.createAdvEcoPower({
                  name: ecoName.trim(),
                  device_id: ecoDeviceId,
                  screen_inches: ecoInches,
                  auto_sunset_dim: ecoAutoSunset,
                  protocol: ecoProtocol,
                  night_dim_pct: ecoNightDimPct,
                  latitude: ecoLat,
                  longitude: ecoLon,
                  timezone: ecoTimezone.trim() || 'UTC',
                  kwh_tariff_eur: ecoTariff,
                  blackout_fallback: true,
                });
                setEcoName('');
                onNotify(t('ops.saved'));
                await loadAll();
              } catch (e) {
                handleError(e);
              }
            }}
            className="inline-flex items-center gap-1.5 rounded-lg bg-emerald-600 px-4 py-2 text-xs font-semibold text-white hover:bg-emerald-500"
          >
            <Plus className="w-4 h-4" />
            <span>{t('adv.eco.addBtn')}</span>
          </button>

          <div className="space-y-2">
            {ecoItems.map((it) => (
              <div key={it.config.id} className="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-slate-800 bg-slate-950/70 p-3">
                <div>
                  <div className="text-sm font-semibold text-slate-100">{it.config.name}</div>
                  <div className="text-xs text-slate-400">
                    {it.config.panel_wattage}W · {it.config.protocol} · ☀ {it.sunrise_local || it.sunrise_utc} / 🌙 {it.sunset_local || it.sunset_utc} ({it.timezone || it.config.timezone || 'UTC'})
                  </div>
                </div>
                <div className="flex items-center gap-2">
                  <button
                    type="button"
                    onClick={async () => {
                      await api.applyAdvEcoPower(it.config.id, { action: 'dim', device_id: it.config.device_id });
                      onNotify(t('adv.eco.applied'));
                    }}
                    className="rounded-lg bg-slate-800 px-3 py-1.5 text-xs text-slate-100"
                  >
                    {t('adv.eco.testDim')}
                  </button>
                  <button
                    type="button"
                    aria-label={t('ops.delete')}
                    onClick={async () => {
                      await api.deleteAdvEcoPower(it.config.id);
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

      {/* 10. internal-comms-bridge */}
      {activeTab === 'comms' && (
        <section className="rounded-2xl border border-slate-800 bg-slate-900/50 p-5 space-y-4">
          <div className="flex items-center justify-between">
            <h2 className="text-base font-semibold text-slate-100">{t('adv.comms.title')}</h2>
            <EntitlementGateBadge decision={feature('internal-comms-bridge:moderation_and_sharepoint')} onSelectLocked={setUpgradeBanner} />
          </div>

          <div className="grid grid-cols-1 md:grid-cols-3 gap-3">
            <input
              aria-label={t('adv.comms.name')}
              value={commsName}
              onChange={(e) => setCommsName(e.target.value)}
              placeholder={t('adv.comms.name')}
              className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-slate-100"
            />
            <select
              aria-label={t('adv.comms.provider')}
              value={commsProvider}
              onChange={(e) => setCommsProvider(e.target.value)}
              className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-slate-100"
            >
              <option value="slack">Slack Incoming / Event</option>
              <option value="teams">Microsoft Teams</option>
              <option value="sharepoint">SharePoint / Intranet JSON</option>
              <option value="rss">Internal RSS / Atom</option>
            </select>
            <input
              aria-label={t('adv.comms.feedUrl')}
              value={commsFeedUrl}
              onChange={(e) => setCommsFeedUrl(e.target.value)}
              placeholder="https://intranet.company.com/feed.json"
              className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-slate-100"
            />
          </div>

          {mode === 'pro' && (
            <div className="grid grid-cols-1 md:grid-cols-3 gap-3 pt-2 border-t border-slate-800/80">
              <input
                type="password"
                aria-label={t('adv.comms.webhookSecret')}
                value={commsSecret}
                onChange={(e) => setCommsSecret(e.target.value)}
                placeholder={t('adv.comms.webhookSecret')}
                className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-slate-100"
              />
              <input
                aria-label={t('adv.comms.hashtagRoute')}
                value={commsHashtag}
                onChange={(e) => setCommsHashtag(e.target.value)}
                placeholder="#lobby -> Lobby"
                className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-slate-100"
              />
              <label className="flex items-center gap-2 rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-xs text-slate-200">
                <input
                  type="checkbox"
                  checked={commsModeration}
                  onChange={(e) => setCommsModeration(e.target.checked)}
                />
                {t('adv.comms.requireModeration')}
              </label>
              <input
                type="password"
                aria-label="OAuth / Microsoft Graph Bearer Token"
                value={commsAuthToken}
                onChange={(e) => setCommsAuthToken(e.target.value)}
                placeholder="Graph / SharePoint Bearer Token"
                className="md:col-span-3 rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-slate-100"
              />
            </div>
          )}

          {(mode === 'pro' || commsProvider === 'teams' || commsProvider === 'sharepoint') && (
            <div className="grid grid-cols-1 md:grid-cols-4 gap-3 pt-2 border-t border-slate-800/80">
              <div className="md:col-span-4 text-[11px] font-medium text-slate-400">{t('adv.comms.oauthHint')}</div>
              <input
                aria-label="Tenant ID"
                value={commsOAuthTenantId}
                onChange={(e) => setCommsOAuthTenantId(e.target.value)}
                placeholder="Tenant ID"
                className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-slate-100"
              />
              <input
                aria-label="Client ID"
                value={commsOAuthClientId}
                onChange={(e) => setCommsOAuthClientId(e.target.value)}
                placeholder="Client ID"
                className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-slate-100"
              />
              <input
                type="password"
                aria-label="Client Secret"
                value={commsOAuthClientSecret}
                onChange={(e) => setCommsOAuthClientSecret(e.target.value)}
                placeholder="Client Secret"
                className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-slate-100"
              />
              <input
                aria-label="OAuth Scope"
                value={commsOAuthScope}
                onChange={(e) => setCommsOAuthScope(e.target.value)}
                placeholder="https://graph.microsoft.com/.default"
                className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-slate-100"
              />
            </div>
          )}

          <button
            type="button"
            onClick={async () => {
              if (!commsName.trim()) return;
              try {
                await api.createAdvCommsBridge({
                  name: commsName.trim(),
                  provider: commsProvider,
                  feed_url: commsFeedUrl.trim(),
                  webhook_secret: commsSecret,
                  auth_token: mode === 'pro' ? commsAuthToken.trim() : '',
                  oauth_tenant_id: commsOAuthTenantId.trim(),
                  oauth_client_id: commsOAuthClientId.trim(),
                  oauth_client_secret: commsOAuthClientSecret.trim(),
                  oauth_scope: commsOAuthScope.trim(),
                  require_moderation: commsModeration,
                  hashtag_routes: commsHashtag.trim() ? { [commsHashtag.trim()]: 'TargetGroup' } : {},
                });
                setCommsName('');
                setCommsSecret('');
                setCommsAuthToken('');
                setCommsOAuthTenantId('');
                setCommsOAuthClientId('');
                setCommsOAuthClientSecret('');
                onNotify(t('ops.saved'));
                await loadAll();
              } catch (e) {
                handleError(e);
              }
            }}
            className="inline-flex items-center gap-1.5 rounded-lg bg-emerald-600 px-4 py-2 text-xs font-semibold text-white"
          >
            <Plus className="w-4 h-4" />
            <span>{t('adv.comms.addBtn')}</span>
          </button>

          <div className="space-y-2">
            {bridges.map((b) => (
              <div key={b.id} className="rounded-xl border border-slate-800 bg-slate-950/70 p-3 space-y-2">
                <div className="flex items-center justify-between">
                  <div>
                    <div className="text-sm font-semibold text-slate-100">{b.name}</div>
                    <div className="text-xs text-slate-400">
                      {b.provider} · {b.slug} · {b.require_moderation ? 'Moderation ON' : 'Auto-Approve'}
                      {b.has_oauth_client_secret ? ' · OAuth2 Auto-Refresh' : ''}
                      {b.last_error ? ` · Error: ${b.last_error}` : ''}
                    </div>
                  </div>
                  <div className="flex items-center gap-2">
                    <button
                      type="button"
                      onClick={async () => {
                        const msgs = await api.listAdvCommsMessages(b.id);
                        setMessagesByBridge((prev) => ({ ...prev, [b.id]: msgs }));
                      }}
                      className="rounded-lg bg-slate-800 px-3 py-1.5 text-xs text-slate-100"
                    >
                      {t('adv.comms.loadMessages')}
                    </button>
                    {b.feed_url && (
                      <button
                        type="button"
                        onClick={async () => {
                          await api.syncAdvCommsBridge(b.id);
                          onNotify(t('ops.synced'));
                          await loadAll();
                        }}
                        className="rounded-lg bg-emerald-600 px-3 py-1.5 text-xs font-semibold text-white"
                      >
                        {t('ops.syncNow')}
                      </button>
                    )}
                    <button
                      type="button"
                      aria-label={t('ops.delete')}
                      onClick={async () => {
                        await api.deleteAdvCommsBridge(b.id);
                        await loadAll();
                      }}
                      className="rounded-lg border border-slate-700 p-1.5 text-rose-400"
                    >
                      <Trash2 className="w-4 h-4" />
                    </button>
                  </div>
                </div>
                {(messagesByBridge[b.id] || []).map((m) => (
                  <div key={m.id} className="flex items-center justify-between rounded-lg border border-slate-800 bg-slate-900 p-2 text-xs">
                    <span className="text-slate-200">{m.title || m.body_text} [{m.status}]</span>
                    {m.status === 'pending' && (
                      <button
                        type="button"
                        onClick={async () => {
                          await api.moderateAdvCommsMessage(m.id, 'approved');
                          const msgs = await api.listAdvCommsMessages(b.id);
                          setMessagesByBridge((prev) => ({ ...prev, [b.id]: msgs }));
                        }}
                        className="rounded bg-emerald-600 px-2 py-1 text-white"
                      >
                        {t('adv.comms.approve')}
                      </button>
                    )}
                  </div>
                ))}
              </div>
            ))}
          </div>
        </section>
      )}

      {/* 11. auto-localizer */}
      {activeTab === 'localizer' && (
        <section className="rounded-2xl border border-slate-800 bg-slate-900/50 p-5 space-y-4">
          <div className="flex items-center justify-between">
            <h2 className="text-base font-semibold text-slate-100">{t('adv.localizer.title')}</h2>
            <EntitlementGateBadge decision={feature('auto-localizer:qr_interactive_and_glossary')} onSelectLocked={setUpgradeBanner} />
          </div>

          <div className="grid grid-cols-1 md:grid-cols-3 gap-3">
            <input
              aria-label={t('adv.localizer.name')}
              value={locName}
              onChange={(e) => setLocName(e.target.value)}
              placeholder={t('adv.localizer.name')}
              className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-slate-100"
            />
            <input
              aria-label={t('adv.localizer.sourceTitle')}
              value={locTitle}
              onChange={(e) => setLocTitle(e.target.value)}
              placeholder="Welcome to WhySignage"
              className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-slate-100"
            />
            <input
              aria-label={t('adv.localizer.targetLocales')}
              value={locTargets}
              onChange={(e) => setLocTargets(e.target.value)}
              placeholder="it,es,fr,de,ja"
              className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-slate-100"
            />
          </div>

          {mode === 'pro' && (
            <div className="grid grid-cols-1 md:grid-cols-3 gap-3 pt-2 border-t border-slate-800/80">
              <input
                aria-label={t('adv.localizer.sourceBody')}
                value={locBody}
                onChange={(e) => setLocBody(e.target.value)}
                placeholder={t('adv.localizer.sourceBody')}
                className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-slate-100"
              />
              <input
                aria-label={t('adv.localizer.glossary')}
                value={locGlossary}
                onChange={(e) => setLocGlossary(e.target.value)}
                placeholder="WhySignage, Radio Granellìk"
                className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-slate-100"
              />
              <label className="flex items-center gap-2 rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-xs text-slate-200">
                <input
                  type="checkbox"
                  checked={locQrSwitcher}
                  onChange={(e) => setLocQrSwitcher(e.target.checked)}
                />
                {t('adv.localizer.qrSwitcher')}
              </label>
              <select
                aria-label="Translation Provider"
                value={locProvider}
                onChange={(e) => setLocProvider(e.target.value)}
                className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-slate-100"
              >
                <option value="deepl">DeepL API</option>
                <option value="openai">OpenAI (BYOK)</option>
                <option value="anthropic">Anthropic Claude (BYOK)</option>
                <option value="gemini">Google Gemini (BYOK)</option>
              </select>
              <input
                type="password"
                aria-label="Translation API Key (BYOK)"
                value={locApiKey}
                onChange={(e) => setLocApiKey(e.target.value)}
                placeholder="DeepL / OpenAI / Anthropic / Gemini API Key"
                className="md:col-span-2 rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-slate-100"
              />
            </div>
          )}

          <button
            type="button"
            onClick={async () => {
              if (!locName.trim() || !locTitle.trim()) return;
              try {
                await api.createAdvLocalizer({
                  name: locName.trim(),
                  source_title: locTitle.trim(),
                  source_body: locBody.trim(),
                  target_locales: locTargets.split(',').map((s) => s.trim()).filter(Boolean),
                  glossary: mode === 'pro' ? locGlossary.split(',').map((s) => s.trim()).filter(Boolean) : [],
                  qr_switcher_enabled: mode === 'pro' ? locQrSwitcher : false,
                  provider: mode === 'pro' ? locProvider : 'deepl',
                  api_key: mode === 'pro' ? locApiKey.trim() : '',
                });
                setLocName('');
                setLocTitle('');
                setLocApiKey('');
                onNotify(t('ops.saved'));
                await loadAll();
              } catch (e) {
                handleError(e);
              }
            }}
            className="inline-flex items-center gap-1.5 rounded-lg bg-emerald-600 px-4 py-2 text-xs font-semibold text-white"
          >
            <Plus className="w-4 h-4" />
            <span>{t('adv.localizer.addBtn')}</span>
          </button>

          <div className="space-y-2">
            {localizers.map((s) => (
              <div key={s.id} className="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-slate-800 bg-slate-950/70 p-3">
                <div>
                  <div className="text-sm font-semibold text-slate-100">{s.name}</div>
                  <div className="text-xs text-slate-400">
                    {s.source_locale} → {(s.target_locales || []).join(', ')} · {Object.keys(s.translations || {}).length} locales
                  </div>
                  {!s.has_api_key && (
                    <div className="mt-1 inline-flex items-center rounded bg-amber-950/60 border border-amber-700/50 px-2 py-0.5 text-[11px] text-amber-200">
                      {t('adv.localizer.apiKeyRequired')}
                    </div>
                  )}
                </div>
                <div className="flex items-center gap-2">
                  <button
                    type="button"
                    onClick={async () => {
                      try {
                        await api.translateAdvLocalizer(s.id);
                        onNotify(t('ops.synced'));
                        await loadAll();
                      } catch (e) {
                        handleError(e);
                      }
                    }}
                    className="rounded-lg bg-emerald-600 px-3 py-1.5 text-xs font-semibold text-white"
                  >
                    {t('adv.localizer.translateNow')}
                  </button>
                  <button
                    type="button"
                    aria-label={t('ops.delete')}
                    onClick={async () => {
                      await api.deleteAdvLocalizer(s.id);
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

      {/* 12. transit-departures */}
      {activeTab === 'transit' && (
        <section className="rounded-2xl border border-slate-800 bg-slate-900/50 p-5 space-y-4">
          <div className="flex items-center justify-between">
            <h2 className="text-base font-semibold text-slate-100">{t('adv.transit.title')}</h2>
            <EntitlementGateBadge decision={feature('transit-departures:multi_stop_and_alerts')} onSelectLocked={setUpgradeBanner} />
          </div>

          <div className="grid grid-cols-1 md:grid-cols-3 gap-3">
            <input
              aria-label={t('adv.transit.name')}
              value={trName}
              onChange={(e) => setTrName(e.target.value)}
              placeholder={t('adv.transit.name')}
              className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-slate-100"
            />
            <input
              aria-label={t('adv.transit.gtfsStatic')}
              value={trStaticUrl}
              onChange={(e) => setTrStaticUrl(e.target.value)}
              placeholder="https://agency.org/gtfs/static.zip"
              className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-slate-100"
            />
            <input
              type="number"
              aria-label={t('adv.transit.radius')}
              value={trRadius}
              onChange={(e) => setTrRadius(Number(e.target.value) || 500)}
              placeholder="500m"
              className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-slate-100"
            />
          </div>

          {mode === 'pro' && (
            <div className="grid grid-cols-1 md:grid-cols-3 gap-3 pt-2 border-t border-slate-800/80">
              <input
                aria-label={t('adv.transit.gtfsRt')}
                value={trRtUrl}
                onChange={(e) => setTrRtUrl(e.target.value)}
                placeholder="https://agency.org/gtfs-rt/updates.json"
                className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-slate-100"
              />
              <input
                type="number"
                aria-label={t('adv.transit.walkMin')}
                value={trWalkMin}
                onChange={(e) => setTrWalkMin(Number(e.target.value) || 2)}
                className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-slate-100"
              />
              <label className="flex items-center gap-2 rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-xs text-slate-200">
                <input
                  type="checkbox"
                  checked={trMultiStop}
                  onChange={(e) => setTrMultiStop(e.target.checked)}
                />
                {t('adv.transit.multiStop')}
              </label>
            </div>
          )}

          <button
            type="button"
            onClick={async () => {
              if (!trName.trim()) return;
              try {
                await api.createAdvTransit({
                  name: trName.trim(),
                  gtfs_static_url: trStaticUrl.trim(),
                  gtfs_rt_url: trRtUrl.trim(),
                  latitude: 45.4642,
                  longitude: 9.19,
                  radius_meters: trRadius,
                  min_walk_minutes: trWalkMin,
                  multi_stop: mode === 'pro' ? trMultiStop : false,
                });
                setTrName('');
                onNotify(t('ops.saved'));
                await loadAll();
              } catch (e) {
                handleError(e);
              }
            }}
            className="inline-flex items-center gap-1.5 rounded-lg bg-emerald-600 px-4 py-2 text-xs font-semibold text-white"
          >
            <Plus className="w-4 h-4" />
            <span>{t('adv.transit.addBtn')}</span>
          </button>

          <div className="space-y-2">
            {transitBoards.map((b) => (
              <div key={b.id} className="flex items-center justify-between rounded-xl border border-slate-800 bg-slate-950/70 p-3">
                <div>
                  <div className="text-sm font-semibold text-slate-100">{b.name}</div>
                  <div className="text-xs text-slate-400">
                    {b.radius_meters}m · {b.cached_board?.mode || 'static_fallback'} · {b.cached_board?.departures?.length || 0} departures
                  </div>
                </div>
                <div className="flex items-center gap-2">
                  <button
                    type="button"
                    onClick={async () => {
                      await api.syncAdvTransit(b.id);
                      onNotify(t('ops.synced'));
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
                      await api.deleteAdvTransit(b.id);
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

      {/* 13. smart-web-clipper */}
      {activeTab === 'clipper' && (
        <section className="rounded-2xl border border-slate-800 bg-slate-900/50 p-5 space-y-4">
          <div className="flex items-center justify-between">
            <h2 className="text-base font-semibold text-slate-100">{t('adv.clipper.title')}</h2>
            <EntitlementGateBadge decision={feature('smart-web-clipper:css_crop_and_scripts')} onSelectLocked={setUpgradeBanner} />
          </div>

          {clippers.some((c) => c.consecutive_failures >= (c.failure_threshold || 3)) && (
            <div className="rounded-xl border border-rose-500/40 bg-rose-950/50 px-3 py-2 text-xs text-rose-200">
              {t('adv.clipper.alertBanner')}
            </div>
          )}

          <div className="grid grid-cols-1 md:grid-cols-3 gap-3">
            <input
              aria-label={t('adv.clipper.name')}
              value={wcName}
              onChange={(e) => setWcName(e.target.value)}
              placeholder={t('adv.clipper.name')}
              className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-slate-100"
            />
            <input
              aria-label={t('adv.clipper.targetUrl')}
              value={wcUrl}
              onChange={(e) => setWcUrl(e.target.value)}
              placeholder="https://store.example.com/live-kpi"
              className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-slate-100"
            />
            <label className="flex items-center gap-2 rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-xs text-slate-200">
              <input
                type="checkbox"
                checked={wcCookieKiller}
                onChange={(e) => setWcCookieKiller(e.target.checked)}
              />
              {t('adv.clipper.cookieKiller')}
            </label>
          </div>

          {mode === 'pro' && (
            <div className="grid grid-cols-1 md:grid-cols-2 gap-3 pt-2 border-t border-slate-800/80">
              <input
                aria-label={t('adv.clipper.cssSelector')}
                value={wcSelector}
                onChange={(e) => setWcSelector(e.target.value)}
                placeholder="#kpi-board"
                className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-slate-100"
              />
              <input
                type="number"
                aria-label={t('adv.clipper.failureThreshold')}
                value={wcThreshold}
                onChange={(e) => setWcThreshold(Number(e.target.value) || 3)}
                placeholder="3"
                className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-slate-100"
              />
            </div>
          )}

          <button
            type="button"
            onClick={async () => {
              if (!wcName.trim() || !wcUrl.trim()) return;
              try {
                await api.createAdvClipper({
                  name: wcName.trim(),
                  target_url: wcUrl.trim(),
                  hide_cookie_banners: wcCookieKiller,
                  clip_selector: mode === 'pro' ? wcSelector.trim() : '',
                  failure_threshold: wcThreshold,
                });
                setWcName('');
                setWcUrl('');
                onNotify(t('ops.saved'));
                await loadAll();
              } catch (e) {
                handleError(e);
              }
            }}
            className="inline-flex items-center gap-1.5 rounded-lg bg-emerald-600 px-4 py-2 text-xs font-semibold text-white"
          >
            <Plus className="w-4 h-4" />
            <span>{t('adv.clipper.addBtn')}</span>
          </button>

          <div className="space-y-2">
            {clippers.map((c) => {
              const alerted = c.consecutive_failures >= (c.failure_threshold || 3);
              return (
                <div
                  key={c.id}
                  className={`flex items-center justify-between rounded-xl border p-3 ${
                    alerted ? 'border-rose-500/60 bg-rose-950/20' : 'border-slate-800 bg-slate-950/70'
                  }`}
                >
                  <div>
                    <div className="flex items-center gap-2">
                      <span className="text-sm font-semibold text-slate-100">{c.name}</span>
                      {alerted && (
                        <span className="rounded bg-rose-600 px-1.5 py-0.5 text-[10px] font-bold text-white">
                          {t('adv.clipper.alertBadge')}
                        </span>
                      )}
                    </div>
                    <div className="text-xs text-slate-400">
                      HTTP {c.last_http_status || '—'} · Watchdog failures: {c.consecutive_failures}/{c.failure_threshold} {c.last_error ? `(${c.last_error})` : ''}
                    </div>
                  </div>
                  <div className="flex items-center gap-2">
                    <button
                      type="button"
                      onClick={async () => {
                        try {
                          const res = await api.captureAdvClipper(c.id);
                          if (res && res.updated === false && res.warning) {
                            onNotify(res.warning);
                          } else {
                            onNotify(t('ops.synced'));
                          }
                          await loadAll();
                        } catch (e) {
                          handleError(e);
                        }
                      }}
                      className="rounded-lg bg-emerald-600 px-3 py-1.5 text-xs font-semibold text-white"
                    >
                      {t('adv.clipper.captureNow')}
                    </button>
                    <button
                      type="button"
                      aria-label={t('ops.delete')}
                      onClick={async () => {
                        await api.deleteAdvClipper(c.id);
                        await loadAll();
                      }}
                      className="rounded-lg border border-slate-700 p-1.5 text-rose-400"
                    >
                      <Trash2 className="w-4 h-4" />
                    </button>
                  </div>
                </div>
              );
            })}
          </div>
        </section>
      )}

      {/* 14. scan-and-check */}
      {activeTab === 'scan' && (
        <section className="rounded-2xl border border-slate-800 bg-slate-900/50 p-5 space-y-4">
          <div className="flex items-center justify-between">
            <h2 className="text-base font-semibold text-slate-100">{t('adv.scan.title')}</h2>
            <EntitlementGateBadge decision={feature('scan-and-check:erp_webhook_and_analytics')} onSelectLocked={setUpgradeBanner} />
          </div>

          <div className="grid grid-cols-1 md:grid-cols-2 gap-3">
            <input
              aria-label={t('adv.scan.name')}
              value={skName}
              onChange={(e) => setSkName(e.target.value)}
              placeholder={t('adv.scan.name')}
              className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-slate-100"
            />
            <select
              aria-label={t('adv.scan.currency')}
              value={skCurrency}
              onChange={(e) => setSkCurrency(e.target.value)}
              className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-slate-100"
            >
              <option value="EUR">EUR (€)</option>
              <option value="USD">USD ($)</option>
              <option value="GBP">GBP (£)</option>
              <option value="CHF">CHF (CHF)</option>
              <option value="JPY">JPY (¥)</option>
            </select>
          </div>

          {mode === 'pro' && (
            <div className="grid grid-cols-1 md:grid-cols-2 gap-3 pt-2 border-t border-slate-800/80">
              <input
                aria-label={t('adv.scan.erpUrl')}
                value={skErpUrl}
                onChange={(e) => setSkErpUrl(e.target.value)}
                placeholder="https://erp.company.internal/api/price"
                className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-slate-100"
              />
              <input
                type="password"
                aria-label={t('adv.scan.erpAuth')}
                value={skErpAuth}
                onChange={(e) => setSkErpAuth(e.target.value)}
                placeholder="Bearer token..."
                className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-slate-100"
              />
            </div>
          )}

          <textarea
            aria-label={t('adv.scan.csvCatalog')}
            rows={2}
            value={skCsvSample}
            onChange={(e) => setSkCsvSample(e.target.value)}
            className="w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-xs font-mono text-slate-200"
          />

          <button
            type="button"
            onClick={async () => {
              if (!skName.trim()) return;
              try {
                const k = await api.createAdvScanKiosk({
                  name: skName.trim(),
                  currency: skCurrency,
                  erp_webhook_url: mode === 'pro' ? skErpUrl.trim() : '',
                  erp_auth: mode === 'pro' ? skErpAuth : '',
                });
                if (skCsvSample.trim()) {
                  await api.importAdvScanCatalog(k.id, { csv_text: skCsvSample });
                }
                setSkName('');
                setSkErpAuth('');
                onNotify(t('ops.saved'));
                await loadAll();
              } catch (e) {
                handleError(e);
              }
            }}
            className="inline-flex items-center gap-1.5 rounded-lg bg-emerald-600 px-4 py-2 text-xs font-semibold text-white"
          >
            <Plus className="w-4 h-4" />
            <span>{t('adv.scan.addBtn')}</span>
          </button>

          <div className="space-y-2">
            {scanKiosks.map((k) => (
              <div key={k.id} className="flex items-center justify-between rounded-xl border border-slate-800 bg-slate-950/70 p-3">
                <div>
                  <div className="text-sm font-semibold text-slate-100">{k.name}</div>
                  <div className="text-xs text-slate-400">
                    {k.currency} · {k.slug} · Scans: {scanStats[k.id] ?? 0}
                  </div>
                </div>
                <div className="flex items-center gap-2">
                  <button
                    type="button"
                    onClick={async () => {
                      const st = await api.getAdvScanAnalytics(k.id);
                      setScanStats((prev) => ({ ...prev, [k.id]: st.total_scans }));
                    }}
                    className="rounded-lg bg-slate-800 px-3 py-1.5 text-xs text-slate-100"
                  >
                    {t('adv.scan.loadAnalytics')}
                  </button>
                  <button
                    type="button"
                    aria-label={t('ops.delete')}
                    onClick={async () => {
                      await api.deleteAdvScanKiosk(k.id);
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

      {/* 15. programmatic-dooh */}
      {activeTab === 'dooh' && (
        <section className="rounded-2xl border border-slate-800 bg-slate-900/50 p-5 space-y-4">
          <div className="flex items-center justify-between">
            <h2 className="text-base font-semibold text-slate-100">{t('adv.dooh.title')}</h2>
            <EntitlementGateBadge decision={feature('programmatic-dooh:vast_tag')} onSelectLocked={setUpgradeBanner} />
          </div>

          <div className="grid grid-cols-1 md:grid-cols-2 gap-3">
            <input
              aria-label={t('adv.dooh.name')}
              value={doohName}
              onChange={(e) => setDoohName(e.target.value)}
              placeholder={t('adv.dooh.name')}
              className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-slate-100"
            />
            <input
              aria-label={t('adv.dooh.vastUrl')}
              value={doohVastUrl}
              onChange={(e) => setDoohVastUrl(e.target.value)}
              placeholder="https://ssp.example.com/vast4?dev=[DEVICE_ID]"
              className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-slate-100"
            />
          </div>

          {mode === 'pro' && (
            <div className="grid grid-cols-1 md:grid-cols-2 gap-3 pt-2 border-t border-slate-800/80">
              <input
                type="number"
                aria-label={t('adv.dooh.floorCpm')}
                value={doohFloorCpm}
                onChange={(e) => setDoohFloorCpm(Number(e.target.value) || 0)}
                placeholder="Floor CPM (€)"
                className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-slate-100"
              />
              <input
                aria-label={t('adv.dooh.blockedIab')}
                value={doohBlockedIab}
                onChange={(e) => setDoohBlockedIab(e.target.value)}
                placeholder="IAB25,IAB26-1"
                className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-slate-100"
              />
            </div>
          )}

          <button
            type="button"
            onClick={async () => {
              if (!doohName.trim() || !doohVastUrl.trim()) return;
              try {
                await api.createAdvDOOHVast({
                  name: doohName.trim(),
                  vast_tag_url: doohVastUrl.trim(),
                  floor_cpm: doohFloorCpm,
                  blocked_iab_categories: doohBlockedIab.split(',').map((s) => s.trim()).filter(Boolean),
                });
                setDoohName('');
                setDoohVastUrl('');
                onNotify(t('ops.saved'));
                await loadAll();
              } catch (e) {
                handleError(e);
              }
            }}
            className="inline-flex items-center gap-1.5 rounded-lg bg-emerald-600 px-4 py-2 text-xs font-semibold text-white"
          >
            <Plus className="w-4 h-4" />
            <span>{t('adv.dooh.addBtn')}</span>
          </button>

          <div className="space-y-2">
            {doohConfigs.map((d) => (
              <div key={d.id} className="flex items-center justify-between rounded-xl border border-slate-800 bg-slate-950/70 p-3">
                <div>
                  <div className="text-sm font-semibold text-slate-100">{d.name}</div>
                  <div className="text-xs text-slate-400">
                    Floor €{d.floor_cpm.toFixed(2)} · Verified PoP: {doohRecs[d.id]?.verified_reconciled ?? 0}
                  </div>
                </div>
                <div className="flex items-center gap-2">
                  <button
                    type="button"
                    onClick={async () => {
                      await api.fetchAdvDOOHVast(d.id);
                      const rec = await api.getAdvDOOHReconciliation(d.id);
                      setDoohRecs((prev) => ({ ...prev, [d.id]: rec }));
                      await loadAll();
                    }}
                    className="rounded-lg bg-emerald-600 px-3 py-1.5 text-xs font-semibold text-white"
                  >
                    {t('adv.dooh.fetchVast')}
                  </button>
                  <button
                    type="button"
                    aria-label={t('ops.delete')}
                    onClick={async () => {
                      await api.deleteAdvDOOHVast(d.id);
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

      {/* 16. smart-hours-duty */}
      {activeTab === 'hours' && (
        <section className="rounded-2xl border border-slate-800 bg-slate-900/50 p-5 space-y-4">
          <div className="flex items-center justify-between">
            <h2 className="text-base font-semibold text-slate-100">{t('adv.hours.title')}</h2>
            <EntitlementGateBadge decision={feature('smart-hours-duty:duty_roster_sync')} onSelectLocked={setUpgradeBanner} />
          </div>

          <div className="grid grid-cols-1 md:grid-cols-3 gap-3">
            <input
              aria-label={t('adv.hours.name')}
              value={hrName}
              onChange={(e) => setHrName(e.target.value)}
              placeholder={t('adv.hours.name')}
              className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-slate-100"
            />
            <input
              aria-label={t('adv.hours.fallbackVenue')}
              value={hrFallbackVenue}
              onChange={(e) => setHrFallbackVenue(e.target.value)}
              placeholder={t('adv.hours.fallbackVenue')}
              className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-slate-100"
            />
            <input
              aria-label={t('adv.hours.fallbackAddr')}
              value={hrFallbackAddr}
              onChange={(e) => setHrFallbackAddr(e.target.value)}
              placeholder={t('adv.hours.fallbackAddr')}
              className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-slate-100"
            />
          </div>

          {mode === 'pro' && (
            <div className="space-y-3 pt-2 border-t border-slate-800/80">
              <div className="grid grid-cols-1 md:grid-cols-2 gap-3">
                <input
                  aria-label={t('adv.hours.timezone')}
                  value={hrTimezone}
                  onChange={(e) => setHrTimezone(e.target.value)}
                  className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-slate-100"
                />
                <input
                  aria-label={t('adv.hours.holidays')}
                  value={hrHolidays}
                  onChange={(e) => setHrHolidays(e.target.value)}
                  placeholder="2026-12-25,2026-01-01"
                  className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-slate-100"
                />
              </div>
              <textarea
                aria-label={t('adv.hours.rosterCsv')}
                rows={2}
                value={hrRosterCsv}
                onChange={(e) => setHrRosterCsv(e.target.value)}
                className="w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-xs font-mono text-slate-200"
              />
            </div>
          )}

          <button
            type="button"
            onClick={async () => {
              if (!hrName.trim()) return;
              try {
                const created = await api.createAdvHoursDuty({
                  name: hrName.trim(),
                  timezone: hrTimezone.trim() || 'Europe/Rome',
                  holidays: hrHolidays.split(',').map((s) => s.trim()).filter(Boolean),
                  fallback_venue_name: hrFallbackVenue.trim(),
                  fallback_address: hrFallbackAddr.trim(),
                  weekly_hours: {
                    mon: { open: '08:30', close: '19:30' },
                    tue: { open: '08:30', close: '19:30' },
                    wed: { open: '08:30', close: '19:30' },
                    thu: { open: '08:30', close: '19:30' },
                    fri: { open: '08:30', close: '19:30' },
                  },
                });
                if (mode === 'pro' && hrRosterCsv.trim()) {
                  await api.importAdvHoursDutyRoster(created.id, { csv_text: hrRosterCsv });
                }
                setHrName('');
                onNotify(t('ops.saved'));
                await loadAll();
              } catch (e) {
                handleError(e);
              }
            }}
            className="inline-flex items-center gap-1.5 rounded-lg bg-emerald-600 px-4 py-2 text-xs font-semibold text-white"
          >
            <Plus className="w-4 h-4" />
            <span>{t('adv.hours.addBtn')}</span>
          </button>

          <div className="space-y-2">
            {hoursConfigs.map((h) => (
              <div key={h.id} className="flex items-center justify-between rounded-xl border border-slate-800 bg-slate-950/70 p-3">
                <div>
                  <div className="text-sm font-semibold text-slate-100">{h.name}</div>
                  <div className="text-xs text-slate-400">
                    {h.timezone} · {h.fallback_venue_name || h.slug}
                  </div>
                </div>
                <button
                  type="button"
                  aria-label={t('ops.delete')}
                  onClick={async () => {
                    await api.deleteAdvHoursDuty(h.id);
                    await loadAll();
                  }}
                  className="rounded-lg border border-slate-700 p-1.5 text-rose-400"
                >
                  <Trash2 className="w-4 h-4" />
                </button>
              </div>
            ))}
          </div>
        </section>
      )}
    </div>
  );
};
