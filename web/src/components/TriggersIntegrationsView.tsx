import React, { useEffect, useState } from 'react';
import { AlertTriangle, BellRing, Gauge, Plug, Plus, RefreshCw, ShieldAlert, Trash2, Zap } from 'lucide-react';
import { api } from '../api';
import { BandwidthPolicy, CAPAlertRecord, IntegrationRecord, ScheduleTimeMode, TriggerRule } from '../types';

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

export const TriggersIntegrationsView: React.FC = () => {
  const [triggers, setTriggers] = useState<TriggerRule[]>([]);
  const [capAlerts, setCapAlerts] = useState<CAPAlertRecord[]>([]);
  const [integrations, setIntegrations] = useState<IntegrationRecord[]>([]);
  const [policy, setPolicy] = useState<BandwidthPolicy>({
    window_start_hhmm: '22:00',
    window_end_hhmm: '06:00',
    time_mode: 'utc',
    max_bytes_per_sec: 1048576,
    bypass_for_emergency: true,
    pause_outside_window: false,
  });

  const [trgName, setTrgName] = useState('n8n Flash Promo');
  const [trgUrl, setTrgUrl] = useState('https://promo.example.local');
  const [capPayload, setCapPayload] = useState(SAMPLE_CAP_XML);
  const [intKind, setIntKind] = useState<'wordpress' | 'nextcloud' | 'caldav' | 'grafana' | 'home_assistant' | 'n8n'>('wordpress');
  const [intName, setIntName] = useState('Blog Aziendale');
  const [intUrl, setIntUrl] = useState('https://blog.example.local');
  const [feedback, setFeedback] = useState('');

  const loadAll = async () => {
    try {
      const [t, c, i, p] = await Promise.all([
        api.listTriggers(),
        api.listCapAlerts(),
        api.listIntegrations(),
        api.getBandwidthPolicy(),
      ]);
      setTriggers(t);
      setCapAlerts(c);
      setIntegrations(i);
      setPolicy(p);
    } catch (e) {
      setFeedback((e as Error).message);
    }
  };

  useEffect(() => {
    void loadAll();
  }, []);

  const handleCreateTrigger = async (e: React.FormEvent) => {
    e.preventDefault();
    await api.createTrigger({ name: trgName, source_type: 'webhook', zone_id: 'main', media_type: 'web', url: trgUrl, duration_sec: 60 });
    await loadAll();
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
    await api.createIntegration({ kind: intKind, name: intName, base_url: intUrl });
    await loadAll();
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
            <BellRing className="w-4 h-4 text-amber-400" /> Regole Trigger (HMAC / HID)
          </h3>
          <form onSubmit={handleCreateTrigger} className="grid grid-cols-1 sm:grid-cols-3 gap-2">
            <input
              value={trgName}
              onChange={(e) => setTrgName(e.target.value)}
              placeholder="Nome trigger"
              className="bg-slate-950 border border-slate-700 rounded-lg px-2.5 py-1.5 text-sm text-white"
            />
            <input
              value={trgUrl}
              onChange={(e) => setTrgUrl(e.target.value)}
              placeholder="URL destinazione"
              className="bg-slate-950 border border-slate-700 rounded-lg px-2.5 py-1.5 text-sm text-white"
            />
            <button type="submit" className="bg-amber-600 hover:bg-amber-500 text-white rounded-lg px-3 py-1.5 text-sm font-medium flex items-center justify-center gap-1">
              <Plus className="w-4 h-4" /> Crea Trigger
            </button>
          </form>
          <div className="space-y-2 max-h-56 overflow-auto">
            {triggers.map((t) => (
              <div key={t.id} className="flex items-center justify-between p-2.5 rounded-lg bg-slate-950 border border-slate-800 text-xs">
                <div>
                  <div className="font-semibold text-white">{t.name} <span className="text-slate-400">({t.source_type})</span></div>
                  <div className="text-slate-400">Endpoint: /api/v1/triggers/{t.id}/fire · HMAC Secret: {t.hmac_secret.slice(0, 12)}...</div>
                </div>
                <button onClick={() => void api.deleteTrigger(t.id).then(loadAll)} className="text-slate-400 hover:text-rose-400 p-1">
                  <Trash2 className="w-4 h-4" />
                </button>
              </div>
            ))}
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

        {/* Integrations */}
        <section className="rounded-xl border border-slate-800 bg-slate-900/70 p-4 space-y-4">
          <h3 className="font-semibold text-white flex items-center gap-2">
            <Plug className="w-4 h-4 text-emerald-400" /> Connettori Open-Source
          </h3>
          <form onSubmit={handleCreateIntegration} className="grid grid-cols-1 sm:grid-cols-4 gap-2">
            <select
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
          </form>
          <div className="space-y-2 max-h-48 overflow-auto">
            {integrations.map((item) => (
              <div key={item.id} className="flex items-center justify-between p-2.5 rounded-lg bg-slate-950 border border-slate-800 text-xs">
                <div>
                  <div className="font-semibold text-white">{item.name} · <span className="uppercase text-emerald-400">{item.kind}</span></div>
                  <div className="text-slate-400">{item.base_url} · Stato: {item.last_status}</div>
                </div>
                <div className="flex items-center gap-1.5">
                  <button onClick={() => void handleTestIntegration(item.id)} className="px-2 py-1 rounded bg-slate-800 hover:bg-slate-700 text-slate-200 flex items-center gap-1">
                    <RefreshCw className="w-3 h-3" /> Test
                  </button>
                  <button onClick={() => void api.deleteIntegration(item.id).then(loadAll)} className="text-slate-400 hover:text-rose-400 p-1">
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
      </div>
    </div>
  );
};
