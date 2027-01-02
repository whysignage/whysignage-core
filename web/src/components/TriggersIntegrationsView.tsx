import { AppImport } from './AppImport';
import { AppConnections } from './AppConnections';
import React, { useEffect, useState } from 'react';
import {
  AlertTriangle,
  BellRing,
  Copy,
  Eye,
  EyeOff,
  Gauge,
  Play,
  Plug,
  Plus,
  RefreshCw,
  ShieldAlert,
  Trash2,
  Zap,
} from 'lucide-react';
import { api } from '../api';
import { useI18n } from '../i18n';
import {
  BandwidthPolicy,
  CAPAlertRecord,
  Device,
  IntegrationRecord,
  MediaAsset,
  ScheduleTimeMode,
  ScopedAPIKey,
  TriggerRule,
} from '../types';

const SAMPLE_CAP_XML = `<alert xmlns="urn:oasis:names:tc:emergency:cap:1.2">
  <identifier>CAP-DEMO-01</identifier>
  <sender>safety@whysignage.local</sender>
  <status>Actual</status>
  <msgType>Alert</msgType>
  <info>
    <urgency>Immediate</urgency>
    <severity>Extreme</severity>
    <headline>Evacuazione Piano Terra - Uscita Sud</headline>
    <instruction>Seguire le frecce verdi verso il punto di raccolta.</instruction>
  </info>
</alert>`;

interface TriggersIntegrationsViewProps {
  uiMode?: 'easy' | 'pro';
  devices?: Device[];
  media?: MediaAsset[];
}

export const TriggersIntegrationsView: React.FC<TriggersIntegrationsViewProps> = ({
  uiMode = 'pro',
  devices = [],
  media = [],
}) => {
  const { t, locale } = useI18n();
  const [triggers, setTriggers] = useState<TriggerRule[]>([]);
  const [capAlerts, setCapAlerts] = useState<CAPAlertRecord[]>([]);
  const [integrations, setIntegrations] = useState<IntegrationRecord[]>([]);
  const [apiKeys, setApiKeys] = useState<ScopedAPIKey[]>([]);
  const [apiKeyName, setApiKeyName] = useState('');
  const [apiKeyZones, setApiKeyZones] = useState('main');
  const [apiKeyDevices, setApiKeyDevices] = useState('');
  const [apiKeyExpiry, setApiKeyExpiry] = useState('');
  const [createdKeyReveal, setCreatedKeyReveal] = useState<{
    plaintext_key: string;
    hmac_secret: string;
  } | null>(null);
  const [policy, setPolicy] = useState<BandwidthPolicy>({
    window_start_hhmm: '22:00',
    window_end_hhmm: '06:00',
    time_mode: 'utc',
    max_bytes_per_sec: 1048576,
    bypass_for_emergency: true,
    pause_outside_window: false,
  });

  const [trgSourceType, setTrgSourceType] = useState<'webhook' | 'mqtt' | 'hid' | 'ical' | 'cap' | 'json' | 'rss' | 'weather'>('webhook');
  const [trgName, setTrgName] = useState('n8n Flash Promo');
  const [trgUrl, setTrgUrl] = useState('https://promo.example.local');
  const [trgConditionExpr, setTrgConditionExpr] = useState('');
  const [trgZoneId, setTrgZoneId] = useState('main');
  const [trgMediaType, setTrgMediaType] = useState<'web' | 'image' | 'video' | 'emergency'>('web');
  const [trgMediaId, setTrgMediaId] = useState('');
  const [trgTargetDeviceIds, setTrgTargetDeviceIds] = useState<string[]>([]);
  const [trgTargetTagExpr, setTrgTargetTagExpr] = useState('');
  const [trgPriority, setTrgPriority] = useState(2);
  const [trgDurationSec, setTrgDurationSec] = useState(60);
  const [secretVisibleId, setSecretVisibleId] = useState<string | null>(null);
  const [capPayload, setCapPayload] = useState(SAMPLE_CAP_XML);
  const [intKind, setIntKind] = useState<'wordpress' | 'nextcloud' | 'caldav' | 'grafana' | 'home_assistant' | 'n8n'>('wordpress');
  const [intName, setIntName] = useState('Blog Aziendale');
  const [intUrl, setIntUrl] = useState('https://blog.example.local');
  const [intUser, setIntUser] = useState('');
  const [intPass, setIntPass] = useState('');
  const [intDashboardUid, setIntDashboardUid] = useState('main');
  const [intTheme, setIntTheme] = useState<'dark' | 'light'>('dark');
  const [intRefresh, setIntRefresh] = useState('30s');
  const [intDeviceId, setIntDeviceId] = useState('');
  const [feedback, setFeedback] = useState('');

  const loadAll = async () => {
    try {
      const [t, c, i, p, keys] = await Promise.all([
        api.listTriggers(),
        api.listCapAlerts(),
        api.listIntegrations(),
        api.getBandwidthPolicy(),
        api.listApiKeys().catch(() => [] as ScopedAPIKey[]),
      ]);
      setTriggers(t);
      setCapAlerts(c);
      setIntegrations(i);
      setPolicy(p);
      setApiKeys(keys);
    } catch (e) {
      setFeedback((e as Error).message);
    }
  };

  useEffect(() => {
    void loadAll();
  }, []);

  const handleCreateTrigger = async (e: React.FormEvent) => {
    e.preventDefault();
    await api.createTrigger({
      name: trgName,
      source_type: trgSourceType,
      zone_id: trgZoneId.trim() || 'main',
      media_type: trgMediaType,
      url: trgUrl,
      ...(trgMediaId ? { media_id: trgMediaId } : {}),
      ...(trgTargetDeviceIds.length > 0 ? { target_device_ids: trgTargetDeviceIds } : {}),
      ...(trgTargetTagExpr.trim() ? { target_tag_expr: trgTargetTagExpr.trim() } : {}),
      priority: Number(trgPriority) || 2,
      condition_expr: trgConditionExpr.trim() || undefined,
      duration_sec: Math.max(5, Number(trgDurationSec) || 60),
    });
    setFeedback(`Regola trigger "${trgName}" (${trgSourceType.toUpperCase()}) creata.`);
    await loadAll();
  };

  const handleTestTrigger = async (rule: TriggerRule) => {
    try {
      const res = await api.testTrigger(rule.id);
      setFeedback(`Trigger "${rule.name}" attivato (Priority ${res.priority} · Override ${res.override_id}).`);
    } catch (err) {
      setFeedback(`Errore attivazione trigger: ${(err as Error).message}`);
    }
  };

  const handleToggleTrigger = async (rule: TriggerRule) => {
    await api.toggleTrigger(rule.id, !rule.enabled);
    setFeedback(`Trigger "${rule.name}" ${!rule.enabled ? 'attivato' : 'disabilitato'}.`);
    await loadAll();
  };

  const copySecret = async (secret: string) => {
    try {
      await navigator.clipboard?.writeText(secret);
    } catch {
      // Clipboard API unavailable in headless test envs
    }
    setFeedback('HMAC Secret copiato negli appunti.');
  };

  const handleIngestCAP = async (e: React.FormEvent) => {
    e.preventDefault();
    const res = await api.ingestCapAlert(capPayload);
    setFeedback(`CAP acquisito (${res.alert.identifier}) · Emergenza Priority 1: ${res.emergency ? 'ATTIVA' : 'No'}`);
    await loadAll();
  };

  const handleResetEmergency = async () => {
    await api.resetTriggers();
    setFeedback('Tutte le interruzioni CAP / Trigger azzerate.');
    await loadAll();
  };

  const handleCreateIntegration = async (e: React.FormEvent) => {
    e.preventDefault();
    const config: Record<string, unknown> = {};
    if (intKind === 'nextcloud' || intKind === 'caldav') {
      if (intUser.trim()) config.username = intUser.trim();
      if (intPass) config.password = intPass;
    } else if (intKind === 'grafana') {
      config.dashboard_uid = intDashboardUid.trim() || 'main';
      config.theme = intTheme;
      config.refresh = intRefresh.trim() || '30s';
    } else if (intKind === 'home_assistant') {
      if (intUser.trim()) config.username = intUser.trim();
      if (intPass) config.password = intPass;
      if (intDeviceId.trim()) config.device_id = intDeviceId.trim();
    } else if (intKind === 'n8n' && intPass.trim()) {
      config.webhook_token = intPass.trim();
    }
    await api.createIntegration({ kind: intKind, name: intName, base_url: intUrl, config });
    setFeedback(`Integrazione "${intName}" (${intKind}) aggiunta.`);
    await loadAll();
  };

  const handleSyncToDataBound = async (item: IntegrationRecord) => {
    try {
      const res = await api.syncIntegrationToDataBound(item.id);
      setFeedback(`Sincronizzati ${res.count} record in sorgente DataBound "${res.source.name}".`);
    } catch (err) {
      setFeedback(`Errore sync DataBound: ${(err as Error).message}`);
    }
    await loadAll();
  };

  const handleSyncNextcloudMedia = async (item: IntegrationRecord) => {
    try {
      const res = await api.syncIntegrationMedia(item.id);
      setFeedback(
        `Sync Media Nextcloud "${item.name}": ${res.imported_count} importati, ${res.skipped_count} già presenti (dedup SHA-256).`
      );
    } catch (err) {
      setFeedback(`Errore sync media: ${(err as Error).message}`);
    }
    await loadAll();
  };

  const handleCreateApiKey = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!apiKeyName.trim()) return;
    try {
      const splitCSV = (raw: string) =>
        raw
          .split(',')
          .map((s) => s.trim())
          .filter(Boolean);
      const res = await api.createApiKey({
        name: apiKeyName.trim(),
        allowed_zone_ids: splitCSV(apiKeyZones),
        allowed_device_ids: splitCSV(apiKeyDevices),
        expires_at: apiKeyExpiry.trim() || undefined,
      });
      setCreatedKeyReveal({
        plaintext_key: res.plaintext_key,
        hmac_secret: res.hmac_secret,
      });
      setApiKeyName('');
      setFeedback(`API Key scoped "${res.api_key.name}" generata.`);
      await loadAll();
    } catch (err) {
      setFeedback(`Errore creazione API Key: ${(err as Error).message}`);
    }
  };

  const handleDeleteApiKey = async (id: string) => {
    try {
      await api.deleteApiKey(id);
      setFeedback('API Key revocata.');
      await loadAll();
    } catch (err) {
      setFeedback(`Errore revoca API Key: ${(err as Error).message}`);
    }
  };

  const handleTestIntegration = async (id: string) => {
    try {
      const res = await api.testIntegration(id);
      setFeedback(`Test integrazione OK: ${JSON.stringify(res.result ?? res.status)}`);
    } catch (err) {
      setFeedback(`Errore test: ${(err as Error).message}`);
    }
    await loadAll();
  };

  const handleSavePolicy = async (e: React.FormEvent) => {
    e.preventDefault();
    await api.updateBandwidthPolicy(policy);
    setFeedback('Policy finestra download & bandwidth salvata.');
  };

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h2 className="text-xl font-bold text-white flex items-center gap-2">
            <Zap className="w-5 h-5 text-amber-400" />
            Trigger Eventi, Emergenze CAP 1.2 & Integrazioni Open-Source
          </h2>
          <p className="text-sm text-slate-400">
            Webhook HMAC-SHA256 anti-replay, allerta OASIS CAP 1.2 (Priority 1), connettori WordPress/Nextcloud/CalDAV/Grafana/HA e bandwidth policy.
          </p>
        </div>
        <button
          onClick={() => void handleResetEmergency()}
          className="flex items-center gap-1.5 bg-rose-600 hover:bg-rose-500 text-white px-3 py-2 rounded-lg text-sm font-medium"
        >
          <ShieldAlert className="w-4 h-4" /> Ripristina Trigger & CAP
        </button>
      </div>

      {feedback && <div className="p-3 rounded-lg bg-slate-800 border border-slate-700 text-sky-200 text-sm">{feedback}</div>}

      <div className="grid grid-cols-1 lg:grid-cols-2 gap-6">
        {/* Triggers */}
        <section className="rounded-xl border border-slate-800 bg-slate-900/70 p-4 space-y-4">
          <h3 className="font-semibold text-white flex items-center gap-2">
            <BellRing className="w-4 h-4 text-amber-400" /> Regole Trigger (Webhook HMAC / MQTT / HID / CalDAV / CAP)
          </h3>
          <form onSubmit={handleCreateTrigger} className="space-y-2">
            <div className="grid grid-cols-1 sm:grid-cols-3 gap-2">
              <select
                aria-label="Sorgente Trigger"
                value={trgSourceType}
                onChange={(e) => setTrgSourceType(e.target.value as typeof trgSourceType)}
                className="bg-slate-950 border border-slate-700 rounded-lg px-2.5 py-1.5 text-sm text-white"
              >
                <option value="webhook">Webhook HMAC-SHA256</option>
                <option value="mqtt">MQTT Broker Topic</option>
                <option value="hid">HID Barcode / RFID</option>
                <option value="ical">CalDAV / iCal Feed</option>
                <option value="cap">Feed CAP 1.2 Remoto</option>
                <option value="json">Feed JSON / API</option>
                <option value="rss">Feed RSS / XML</option>
                <option value="weather">Soglia Meteo (JSON)</option>
              </select>
              <input
                value={trgName}
                onChange={(e) => setTrgName(e.target.value)}
                placeholder={
                  trgSourceType === 'mqtt'
                    ? 'Topic MQTT (es. whysignage/triggers/door)'
                    : trgSourceType === 'hid'
                    ? 'Codice Barcode / Badge RFID'
                    : 'Nome trigger'
                }
                className="bg-slate-950 border border-slate-700 rounded-lg px-2.5 py-1.5 text-sm text-white"
              />
              <input
                value={trgUrl}
                onChange={(e) => setTrgUrl(e.target.value)}
                placeholder={
                  trgSourceType === 'ical' || trgSourceType === 'cap'
                    ? 'URL feed (.ics / CAP XML)'
                    : trgSourceType === 'json' || trgSourceType === 'rss' || trgSourceType === 'weather'
                    ? 'URL feed JSON / RSS / Open-Meteo'
                    : 'URL destinazione'
                }
                className="bg-slate-950 border border-slate-700 rounded-lg px-2.5 py-1.5 text-sm text-white"
              />
            </div>
            {(trgSourceType === 'json' || trgSourceType === 'rss' || trgSourceType === 'weather') && (
              <input
                aria-label="Condizione Trigger Feed"
                value={trgConditionExpr}
                onChange={(e) => setTrgConditionExpr(e.target.value)}
                placeholder="Condizione (es. current.temperature_2m > 30 o title contains allerta)"
                className="w-full bg-slate-950 border border-slate-700 rounded-lg px-2.5 py-1.5 text-xs text-white font-mono"
              />
            )}
            <div className="grid grid-cols-2 sm:grid-cols-4 gap-2">
              <input
                aria-label="Zona Target Trigger"
                value={trgZoneId}
                onChange={(e) => setTrgZoneId(e.target.value)}
                placeholder="Zona (es. main o *)"
                className="bg-slate-950 border border-slate-700 rounded-lg px-2.5 py-1.5 text-xs text-white"
              />
              <select
                aria-label="Tipo Media Trigger"
                value={trgMediaType}
                onChange={(e) => setTrgMediaType(e.target.value as typeof trgMediaType)}
                className="bg-slate-950 border border-slate-700 rounded-lg px-2.5 py-1.5 text-xs text-white"
              >
                <option value="web">Web / HTML5</option>
                <option value="image">Immagine</option>
                <option value="video">Video</option>
                <option value="emergency">Emergenza</option>
              </select>
              <input
                aria-label="Durata Trigger Secondi"
                type="number"
                min={5}
                value={trgDurationSec}
                onChange={(e) => setTrgDurationSec(Number(e.target.value))}
                placeholder="Durata (s)"
                className="bg-slate-950 border border-slate-700 rounded-lg px-2.5 py-1.5 text-xs text-white"
              />
              <button
                type="submit"
                className="bg-amber-600 hover:bg-amber-500 text-white rounded-lg px-3 py-1.5 text-xs font-semibold flex items-center justify-center gap-1"
              >
                <Plus className="w-4 h-4" /> Crea Trigger
              </button>
            </div>
            <div className="grid grid-cols-1 sm:grid-cols-4 gap-2 text-xs">
              <select
                aria-label="Media Libreria Trigger"
                value={trgMediaId}
                onChange={(e) => setTrgMediaId(e.target.value)}
                className="bg-slate-950 border border-slate-700 rounded-lg px-2.5 py-1.5 text-white"
              >
                <option value="">-- Media Libreria (opzionale) --</option>
                {media
                  .filter((m) => !m.archived_at)
                  .map((m) => (
                    <option key={m.id} value={m.id}>
                      {m.filename}
                    </option>
                  ))}
              </select>
              <select
                aria-label="Schermi Target Trigger"
                multiple
                value={trgTargetDeviceIds}
                onChange={(e) =>
                  setTrgTargetDeviceIds(Array.from(e.target.selectedOptions, (o) => o.value))
                }
                className="bg-slate-950 border border-slate-700 rounded-lg px-2 py-1 text-white h-9"
              >
                {devices
                  .filter((d) => d.pairing_status === 'approved')
                  .map((d) => (
                    <option key={d.id} value={d.id}>
                      {d.name}
                    </option>
                  ))}
              </select>
              <input
                aria-label="Tag Expression Target Trigger"
                value={trgTargetTagExpr}
                onChange={(e) => setTrgTargetTagExpr(e.target.value)}
                placeholder="Tag expr (es. role:totem)"
                className="bg-slate-950 border border-slate-700 rounded-lg px-2.5 py-1.5 text-white font-mono"
              />
              <input
                aria-label="Priorità Trigger"
                type="number"
                min={1}
                max={10}
                value={trgPriority}
                onChange={(e) => setTrgPriority(Number(e.target.value) || 2)}
                placeholder="Priorità (1-10)"
                className="bg-slate-950 border border-slate-700 rounded-lg px-2.5 py-1.5 text-white"
              />
            </div>
          </form>
          <div className="space-y-2 max-h-64 overflow-auto">
            {triggers.map((trg) => {
              const revealed = secretVisibleId === trg.id;
              return (
                <div key={trg.id} className="p-2.5 rounded-lg bg-slate-950 border border-slate-800 text-xs space-y-1.5">
                  <div className="flex items-start justify-between gap-2">
                    <div className="min-w-0">
                      <div className="font-semibold text-white flex flex-wrap items-center gap-1.5">
                        <span>{trg.name}</span>
                        <span className="rounded-full bg-amber-500/15 border border-amber-500/30 px-2 py-0.5 text-[10px] font-semibold uppercase text-amber-300">
                          {trg.source_type}
                        </span>
                        {trg.condition_expr && (
                          <span className="rounded-full bg-sky-500/15 border border-sky-500/30 px-2 py-0.5 text-[10px] font-mono text-sky-300">
                            if: {trg.condition_expr}
                          </span>
                        )}
                        <span className="text-[11px] text-slate-400">
                          zona: {trg.zone_id} · {trg.media_type} · {trg.duration_sec}s
                        </span>
                      </div>
                      <div className="text-slate-400 truncate mt-0.5">
                        Endpoint: /api/v1/triggers/{trg.id}/fire · HMAC:{' '}
                        <span className="font-mono text-slate-300">
                          {revealed ? trg.hmac_secret : `${trg.hmac_secret.slice(0, 12)}...`}
                        </span>
                      </div>
                    </div>
                    <div className="flex items-center gap-1 shrink-0">
                      <button
                        type="button"
                        onClick={() => setSecretVisibleId(revealed ? null : trg.id)}
                        title={revealed ? 'Nascondi segreto HMAC' : 'Mostra segreto HMAC'}
                        className="p-1 rounded bg-slate-900 hover:bg-slate-800 text-slate-300"
                      >
                        {revealed ? <EyeOff className="w-3.5 h-3.5" /> : <Eye className="w-3.5 h-3.5" />}
                      </button>
                      <button
                        type="button"
                        onClick={() => void copySecret(trg.hmac_secret)}
                        title="Copia HMAC Secret"
                        className="p-1 rounded bg-slate-900 hover:bg-slate-800 text-slate-300"
                      >
                        <Copy className="w-3.5 h-3.5" />
                      </button>
                      <button
                        type="button"
                        onClick={() => void handleTestTrigger(trg)}
                        className="inline-flex items-center gap-1 px-2 py-1 rounded bg-sky-600/20 border border-sky-500/40 text-sky-300 font-semibold hover:bg-sky-600/30"
                      >
                        <Play className="w-3 h-3" /> {t('triggers.testFire')}
                      </button>
                      <button
                        type="button"
                        onClick={() => void handleToggleTrigger(trg)}
                        className={`px-2 py-1 rounded font-semibold ${
                          trg.enabled
                            ? 'bg-emerald-500/20 text-emerald-300 border border-emerald-500/30'
                            : 'bg-slate-800 text-slate-400 border border-slate-700'
                        }`}
                      >
                        {trg.enabled ? 'Attivo' : 'Disabilitato'}
                      </button>
                      <button
                        type="button"
                        onClick={() => void api.deleteTrigger(trg.id).then(loadAll)}
                        className="text-slate-400 hover:text-rose-400 p-1"
                        title="Elimina trigger"
                      >
                        <Trash2 className="w-4 h-4" />
                      </button>
                    </div>
                  </div>
                </div>
              );
            })}
          </div>
        </section>

        {/* CAP 1.2 */}
        <section className="rounded-xl border border-slate-800 bg-slate-900/70 p-4 space-y-4">
          <h3 className="font-semibold text-white flex items-center gap-2">
            <AlertTriangle className="w-4 h-4 text-rose-400" /> OASIS CAP 1.2 Emergency Feed
          </h3>
          <form onSubmit={handleIngestCAP} className="space-y-2">
            <textarea
              rows={4}
              value={capPayload}
              onChange={(e) => setCapPayload(e.target.value)}
              className="w-full bg-slate-950 border border-slate-700 rounded-lg p-2 text-xs font-mono text-slate-200"
            />
            <button type="submit" className="bg-rose-600 hover:bg-rose-500 text-white px-3 py-1.5 rounded-lg text-sm font-medium">
              Invia Allerta CAP 1.2 (Priority 1)
            </button>
          </form>
          <div className="space-y-1.5 max-h-36 overflow-auto">
            {capAlerts.map((a) => (
              <div key={a.id} className="p-2 rounded bg-slate-950 border border-slate-800 text-xs flex justify-between">
                <span className="text-white font-medium">{a.headline} ({a.severity})</span>
                <span className={a.active ? 'text-rose-400 font-semibold' : 'text-slate-500'}>{a.active ? 'ATTIVA' : 'Chiusa'}</span>
              </div>
            ))}
          </div>
        </section>

        {uiMode === 'pro' && <>
        <AppConnections lang={locale} onRefresh={loadAll} onNotify={setFeedback} />
        <AppImport lang={locale} onRefresh={loadAll} onNotify={setFeedback} />
        </>}
        {/* Integrations */}
        <section className="rounded-xl border border-slate-800 bg-slate-900/70 p-4 space-y-4">
          <h3 className="font-semibold text-white flex items-center gap-2">
            <Plug className="w-4 h-4 text-emerald-400" /> Connettori Open-Source
          </h3>
          <form onSubmit={handleCreateIntegration} className="space-y-2">
            <div className="grid grid-cols-1 sm:grid-cols-4 gap-2">
              <select
                aria-label="Tipo Integrazione"
                value={intKind}
                onChange={(e) => setIntKind(e.target.value as typeof intKind)}
                className="bg-slate-950 border border-slate-700 rounded-lg px-2 py-1.5 text-sm text-white"
              >
                <option value="wordpress">WordPress REST</option>
                <option value="nextcloud">Nextcloud WebDAV</option>
                <option value="caldav">CalDAV / ICS</option>
                <option value="grafana">Grafana Kiosk</option>
                <option value="home_assistant">Home Assistant MQTT</option>
                <option value="n8n">n8n / Node-RED</option>
              </select>
              <input value={intName} onChange={(e) => setIntName(e.target.value)} className="bg-slate-950 border border-slate-700 rounded-lg px-2 py-1.5 text-sm text-white" />
              <input value={intUrl} onChange={(e) => setIntUrl(e.target.value)} className="bg-slate-950 border border-slate-700 rounded-lg px-2 py-1.5 text-sm text-white" />
              <button type="submit" className="bg-emerald-600 hover:bg-emerald-500 text-white rounded-lg px-3 py-1.5 text-sm font-medium">
                Aggiungi
              </button>
            </div>
            {(intKind === 'nextcloud' || intKind === 'caldav') && (
              <div className="grid grid-cols-2 gap-2 text-xs">
                <input
                  aria-label="Username Connettore"
                  value={intUser}
                  onChange={(e) => setIntUser(e.target.value)}
                  placeholder="Username / App User"
                  className="bg-slate-950 border border-slate-700 rounded-lg px-2.5 py-1.5 text-white"
                />
                <input
                  aria-label="Password Connettore"
                  type="password"
                  value={intPass}
                  onChange={(e) => setIntPass(e.target.value)}
                  placeholder="Password / App Token"
                  className="bg-slate-950 border border-slate-700 rounded-lg px-2.5 py-1.5 text-white"
                />
              </div>
            )}
            {intKind === 'grafana' && (
              <div className="grid grid-cols-3 gap-2 text-xs">
                <input
                  aria-label="Grafana Dashboard UID"
                  value={intDashboardUid}
                  onChange={(e) => setIntDashboardUid(e.target.value)}
                  placeholder="Dashboard UID"
                  className="bg-slate-950 border border-slate-700 rounded-lg px-2.5 py-1.5 text-white"
                />
                <select
                  aria-label="Grafana Theme"
                  value={intTheme}
                  onChange={(e) => setIntTheme(e.target.value as 'dark' | 'light')}
                  className="bg-slate-950 border border-slate-700 rounded-lg px-2.5 py-1.5 text-white"
                >
                  <option value="dark">Tema Dark</option>
                  <option value="light">Tema Light</option>
                </select>
                <input
                  aria-label="Grafana Refresh"
                  value={intRefresh}
                  onChange={(e) => setIntRefresh(e.target.value)}
                  placeholder="Refresh (es. 30s)"
                  className="bg-slate-950 border border-slate-700 rounded-lg px-2.5 py-1.5 text-white"
                />
              </div>
            )}
            {intKind === 'home_assistant' && (
              <div className="grid grid-cols-3 gap-2 text-xs">
                <input
                  aria-label="MQTT Username"
                  value={intUser}
                  onChange={(e) => setIntUser(e.target.value)}
                  placeholder="MQTT Username"
                  className="bg-slate-950 border border-slate-700 rounded-lg px-2.5 py-1.5 text-white"
                />
                <input
                  aria-label="MQTT Password"
                  type="password"
                  value={intPass}
                  onChange={(e) => setIntPass(e.target.value)}
                  placeholder="MQTT Password"
                  className="bg-slate-950 border border-slate-700 rounded-lg px-2.5 py-1.5 text-white"
                />
                <input
                  aria-label="HA Device ID"
                  value={intDeviceId}
                  onChange={(e) => setIntDeviceId(e.target.value)}
                  placeholder="Device ID Target"
                  className="bg-slate-950 border border-slate-700 rounded-lg px-2.5 py-1.5 text-white"
                />
              </div>
            )}
            {intKind === 'n8n' && (
              <div className="text-xs">
                <input
                  aria-label="n8n Token Webhook"
                  value={intPass}
                  onChange={(e) => setIntPass(e.target.value)}
                  placeholder="Bearer / API Token (opzionale)"
                  className="w-full bg-slate-950 border border-slate-700 rounded-lg px-2.5 py-1.5 text-white"
                />
              </div>
            )}
          </form>
          <div className="space-y-2 max-h-48 overflow-auto">
            {integrations.map((item) => (
              <div key={item.id} className="flex flex-wrap items-center justify-between gap-2 p-2.5 rounded-lg bg-slate-950 border border-slate-800 text-xs">
                <div className="min-w-0">
                  <div className="font-semibold text-white flex items-center gap-1.5">
                    <span>{item.name}</span>
                    <span className="uppercase text-emerald-400">{item.kind}</span>
                    <span
                      className={`rounded-full px-2 py-0.5 text-[10px] font-semibold ${
                        item.last_status === 'ok'
                          ? 'bg-emerald-500/15 text-emerald-300 border border-emerald-500/30'
                          : item.last_status === 'error'
                          ? 'bg-rose-500/15 text-rose-300 border border-rose-500/30'
                          : 'bg-slate-800 text-slate-300 border border-slate-700'
                      }`}
                    >
                      {item.last_status || 'pending'}
                    </span>
                  </div>
                  <div className="text-slate-400 truncate">
                    {item.base_url}
                    {item.last_error ? ` · Errore: ${item.last_error}` : ''}
                  </div>
                </div>
                <div className="flex items-center gap-1.5">
                  <button
                    type="button"
                    onClick={() => void handleTestIntegration(item.id)}
                    className="px-2 py-1 rounded bg-slate-800 hover:bg-slate-700 text-slate-200 flex items-center gap-1"
                  >
                    <RefreshCw className="w-3 h-3" /> Test
                  </button>
                  {['wordpress', 'caldav', 'nextcloud', 'grafana'].includes(item.kind) && (
                    <button
                      type="button"
                      onClick={() => void handleSyncToDataBound(item)}
                      className="px-2 py-1 rounded bg-indigo-600/20 border border-indigo-500/40 hover:bg-indigo-600/30 text-indigo-300 font-semibold"
                    >
                      Importa in DataBound
                    </button>
                  )}
                  {item.kind === 'nextcloud' && (
                    <button
                      type="button"
                      onClick={() => void handleSyncNextcloudMedia(item)}
                      className="px-2 py-1 rounded bg-emerald-600/20 border border-emerald-500/40 hover:bg-emerald-600/30 text-emerald-300 font-semibold"
                    >
                      Sincronizza Media
                    </button>
                  )}
                  <button
                    type="button"
                    aria-label={`Elimina integrazione ${item.name}`}
                    onClick={() => void api.deleteIntegration(item.id).then(loadAll)}
                    className="text-slate-400 hover:text-rose-400 p-1"
                  >
                    <Trash2 className="w-4 h-4" />
                  </button>
                </div>
              </div>
            ))}
          </div>
        </section>

        {/* Bandwidth Policy */}
        <section className="rounded-xl border border-slate-800 bg-slate-900/70 p-4 space-y-4">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <h3 className="font-semibold text-white flex items-center gap-2">
              <Gauge className="w-4 h-4 text-sky-400" /> Finestre Download & Bandwidth Shaping
            </h3>
            <span
              className={`rounded-full border px-2.5 py-0.5 text-[11px] font-semibold ${
                policy.time_mode === 'local'
                  ? 'border-emerald-500/40 bg-emerald-500/15 text-emerald-300'
                  : 'border-indigo-500/40 bg-indigo-500/15 text-indigo-300'
              }`}
            >
              {policy.time_mode === 'local' ? 'Orario Locale Display' : 'UTC'}
            </span>
          </div>
          <form onSubmit={handleSavePolicy} className="space-y-3 text-sm">
            <div className="grid grid-cols-1 sm:grid-cols-3 gap-3">
              <label className="block">
                <span className="text-xs text-slate-400">Fuso Orario Finestra</span>
                <select
                  aria-label="Fuso orario bandwidth policy"
                  value={policy.time_mode === 'local' ? 'local' : 'utc'}
                  onChange={(e) =>
                    setPolicy({ ...policy, time_mode: e.target.value as ScheduleTimeMode })
                  }
                  className="mt-1 w-full bg-slate-950 border border-slate-700 rounded-lg px-2.5 py-1.5 text-white"
                >
                  <option value="utc">Orario Assoluto UTC</option>
                  <option value="local">Orario Locale Display</option>
                </select>
              </label>
              <label className="block">
                <span className="text-xs text-slate-400">
                  Inizio finestra ({policy.time_mode === 'local' ? 'Locale' : 'UTC'})
                </span>
                <input
                  value={policy.window_start_hhmm}
                  onChange={(e) => setPolicy({ ...policy, window_start_hhmm: e.target.value })}
                  className="mt-1 w-full bg-slate-950 border border-slate-700 rounded-lg px-2.5 py-1.5 text-white"
                />
              </label>
              <label className="block">
                <span className="text-xs text-slate-400">
                  Fine finestra ({policy.time_mode === 'local' ? 'Locale' : 'UTC'})
                </span>
                <input
                  value={policy.window_end_hhmm}
                  onChange={(e) => setPolicy({ ...policy, window_end_hhmm: e.target.value })}
                  className="mt-1 w-full bg-slate-950 border border-slate-700 rounded-lg px-2.5 py-1.5 text-white"
                />
              </label>
            </div>
            <label className="block">
              <span className="text-xs text-slate-400">
                Limite Banda (Bytes/sec, 0 = illimitato{' '}
                {policy.max_bytes_per_sec > 0
                  ? `• ~${(policy.max_bytes_per_sec / (1024 * 1024)).toFixed(2)} MB/s`
                  : ''}
                )
              </span>
              <input
                type="number"
                value={policy.max_bytes_per_sec}
                onChange={(e) => setPolicy({ ...policy, max_bytes_per_sec: Number(e.target.value) })}
                className="mt-1 w-full bg-slate-950 border border-slate-700 rounded-lg px-2.5 py-1.5 text-white"
              />
            </label>
            <label className="flex items-center gap-2 text-slate-300">
              <input
                type="checkbox"
                checked={policy.pause_outside_window}
                onChange={(e) => setPolicy({ ...policy, pause_outside_window: e.target.checked })}
                className="accent-sky-400"
              />
              Metti in pausa sync media fuori finestra oraria
            </label>
            <label className="flex items-center gap-2 text-slate-300">
              <input
                type="checkbox"
                checked={policy.bypass_for_emergency}
                onChange={(e) => setPolicy({ ...policy, bypass_for_emergency: e.target.checked })}
                className="accent-sky-400"
              />
              Bypassa limiti per allerte emergenza CAP Priority 1
            </label>
            <button type="submit" className="bg-sky-600 hover:bg-sky-500 text-white px-4 py-2 rounded-lg font-medium">
              Salva Bandwidth Policy
            </button>
          </form>
        </section>

        {/* Scoped Trigger API Keys */}
        <section className="rounded-xl border border-slate-800 bg-slate-900/70 p-4 space-y-4 lg:col-span-2">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <h3 className="font-semibold text-white flex items-center gap-2">
              <Zap className="w-4 h-4 text-indigo-400" /> API Key Trigger con Scope Limitato
            </h3>
            <span className="text-[11px] font-mono text-slate-400">POST /api/v1/triggers/webhook</span>
          </div>
          <form onSubmit={handleCreateApiKey} className="grid grid-cols-1 sm:grid-cols-5 gap-2 text-xs">
            <input
              aria-label="Nome API Key"
              value={apiKeyName}
              onChange={(e) => setApiKeyName(e.target.value)}
              placeholder="Nome integrazione esterna"
              className="bg-slate-950 border border-slate-700 rounded-lg px-2.5 py-1.5 text-white"
            />
            <input
              aria-label="Zone Consentite API Key"
              value={apiKeyZones}
              onChange={(e) => setApiKeyZones(e.target.value)}
              placeholder="Zone consentite (es. promo,main)"
              className="bg-slate-950 border border-slate-700 rounded-lg px-2.5 py-1.5 text-white font-mono"
            />
            <div className="flex gap-1">
              <input
                aria-label="Dispositivi Consentiti API Key"
                value={apiKeyDevices}
                onChange={(e) => setApiKeyDevices(e.target.value)}
                placeholder="Device ID (opzionale, CSV)"
                className="flex-1 min-w-0 bg-slate-950 border border-slate-700 rounded-lg px-2.5 py-1.5 text-white font-mono"
              />
              {devices.length > 0 && (
                <select
                  aria-label="Aggiungi Display Scope API Key"
                  value=""
                  onChange={(e) => {
                    const picked = e.target.value;
                    if (!picked) return;
                    const existing = apiKeyDevices
                      .split(',')
                      .map((s) => s.trim())
                      .filter(Boolean);
                    if (!existing.includes(picked)) {
                      setApiKeyDevices([...existing, picked].join(', '));
                    }
                  }}
                  className="bg-slate-950 border border-slate-700 rounded-lg px-1.5 py-1.5 text-white max-w-[110px]"
                >
                  <option value="">+ Display</option>
                  {devices.map((d) => (
                    <option key={d.id} value={d.id}>
                      {d.name || d.id}
                    </option>
                  ))}
                </select>
              )}
            </div>
            <input
              aria-label="Scadenza API Key"
              value={apiKeyExpiry}
              onChange={(e) => setApiKeyExpiry(e.target.value)}
              placeholder="Scadenza RFC3339 (opz.)"
              className="bg-slate-950 border border-slate-700 rounded-lg px-2.5 py-1.5 text-white font-mono"
            />
            <button
              type="submit"
              className="inline-flex items-center justify-center gap-1 rounded-lg bg-indigo-600 hover:bg-indigo-500 px-3 py-1.5 font-semibold text-white"
            >
              <Plus className="w-3.5 h-3.5" /> Genera API Key
            </button>
          </form>

          {createdKeyReveal && (
            <div className="rounded-lg border border-emerald-500/40 bg-emerald-500/10 p-3 text-xs space-y-1">
              <div className="font-semibold text-emerald-300">
                Credenziali generate (copia ora, non verranno mostrate nuovamente):
              </div>
              <div className="font-mono text-slate-200 break-all">
                X-WhySignage-API-Key: {createdKeyReveal.plaintext_key}
              </div>
              <div className="font-mono text-slate-200 break-all">
                HMAC-SHA256 Secret: {createdKeyReveal.hmac_secret}
              </div>
            </div>
          )}

          {apiKeys.length > 0 && (
            <div className="space-y-1.5 max-h-48 overflow-auto">
              {apiKeys.map((k) => (
                <div
                  key={k.id}
                  className="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-slate-800 bg-slate-950 px-3 py-2 text-xs"
                >
                  <div className="space-y-0.5 min-w-0">
                    <div className="font-semibold text-white flex items-center gap-2">
                      <span>{k.name}</span>
                      <span className="font-mono text-[11px] text-indigo-300">{k.key_prefix}...</span>
                    </div>
                    <div className="text-[11px] text-slate-400 font-mono">
                      zone: {k.allowed_zone_ids.length > 0 ? k.allowed_zone_ids.join(', ') : '*'} · device:{' '}
                      {k.allowed_device_ids.length > 0 ? k.allowed_device_ids.join(', ') : '*'}
                    </div>
                  </div>
                  <button
                    type="button"
                    aria-label={`Revoca API Key ${k.name}`}
                    onClick={() => void handleDeleteApiKey(k.id)}
                    className="inline-flex items-center gap-1 rounded-lg border border-rose-500/40 bg-rose-600/20 px-2.5 py-1 text-[11px] font-semibold text-rose-300 hover:bg-rose-600/30"
                  >
                    <Trash2 className="w-3.5 h-3.5" /> Revoca
                  </button>
                </div>
              ))}
            </div>
          )}
        </section>
      </div>
    </div>
  );
};
