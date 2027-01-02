import { useEffect, useMemo, useRef, useState } from 'react';
import { api } from '../api';
import type { ProofOfPlayRecord } from '../types';
import type { StudioProps } from './contracts';
import {
  compareFleet,
  simulateScreen,
  summarizeProof,
  toLocalDateTimeInput,
  type IssueCode,
} from './screenCheckLogic';

const ISSUE_LABELS: Record<IssueCode, [string, string]> = {
  device_not_approved: ['Device pairing is not approved', 'Abbinamento schermo non approvato'],
  device_offline: ['Device reports offline status', 'Lo schermo risulta offline'],
  offline_what_if: ['Offline what-if simulation active', 'Simulazione offline attiva'],
  no_template_assigned: ['No active schedule or fallback template assigned', 'Nessuna programmazione attiva o template di fallback'],
  template_missing: ['Referenced template not found in workspace', 'Template referenziato non trovato nel workspace'],
  schedule_tie: ['Multiple active schedules share the top priority', 'Più programmazioni attive hanno la stessa priorità massima'],
  missing_playlist: ['Assigned playlist does not exist', 'Playlist assegnata inesistente'],
  empty_playlist: ['Playlist contains no items', 'La playlist non contiene elementi'],
  smart_playlist_dynamic: ['Smart playlist evaluates dynamically on server/player', 'Playlist smart valutata dinamicamente su server/player'],
  audio_collision: ['Multiple zones output audio at the same time', 'Più zone riproducono audio contemporaneamente'],
  media_missing: ['Media asset missing or deleted', 'File media mancante o eliminato'],
  media_archived: ['Media asset is archived', 'File media archiviato'],
  media_pending: ['Media asset is pending approval', 'File media in attesa di approvazione'],
  media_rejected: ['Media asset was rejected', 'File media rifiutato'],
  media_not_yet_valid: ['Media asset is not yet within validity window', 'File media non ancora valido'],
  media_expired: ['Media asset has expired', 'File media scaduto'],
  offline_uncached_likely: ['Uploaded after last heartbeat; likely not cached offline', 'Caricato dopo l’ultimo heartbeat; probabile assenza in cache'],
  offline_cache_assumed: ['Offline playback depends on prior local cache', 'La riproduzione offline dipende dalla cache locale'],
  dynamic_uncertainty: ['Live/dynamic content availability cannot be proven statically', 'Disponibilità contenuto dinamico/live non verificabile staticamente'],
  dynamic_target_missing: ['Dynamic item is missing its target URL or source', 'Elemento dinamico senza URL o sorgente'],
  offline_dynamic_blocked: ['Dynamic/live content cannot load while offline', 'Contenuto dinamico/live bloccato offline'],
  before_start_date: ['Before scheduled start date', 'Prima della data di inizio'],
  after_end_date: ['After scheduled end date', 'Dopo la data di fine'],
  day_mismatch: ['Not scheduled for this day of week', 'Non pianificato per questo giorno della settimana'],
  outside_time_window: ['Outside scheduled time window', 'Fuori dalla fascia oraria pianificata'],
  invalid_time: ['Invalid HH:MM schedule time rule', 'Regola oraria HH:MM non valida'],
  media_not_in_active_template: ['Media is not placed in the active template', 'Media non presente nel template attivo'],
  overridden_by_schedule: ['Media is in fallback template, overridden by active schedule', 'Media nel template di fallback, sovrascritto da programmazione attiva'],
  in_inactive_schedule: ['Media belongs to another inactive/lower-priority schedule', 'Media presente in un’altra programmazione inattiva o meno prioritaria'],
};

const fmtTs = (iso: string | undefined, it: boolean): string => {
  if (!iso) return it ? 'Mai' : 'Never';
  const d = new Date(iso);
  return Number.isNaN(d.getTime()) ? iso : d.toLocaleString(it ? 'it-IT' : 'en-GB');
};

export function ScreenCheck({
  easy, it, workspace, devices, templates, media, playlists, schedules, refresh,
}: StudioProps) {
  const t = (en: string, ita: string) => (it ? ita : en);
  const wsDevices = useMemo(() => (workspace ? devices.filter((d) => d.workspace_id === workspace) : devices), [devices, workspace]);
  const wsMedia = useMemo(() => (workspace ? media.filter((m) => m.workspace_id === workspace) : media), [media, workspace]);

  const [deviceId, setDeviceId] = useState<string>(() => wsDevices[0]?.id ?? '');
  const [mediaId, setMediaId] = useState<string>('');
  const [atInput, setAtInput] = useState<string>(() => toLocalDateTimeInput(new Date()));
  const [offlineWhatIf, setOfflineWhatIf] = useState(false);
  const [refreshing, setRefreshing] = useState(false);
  const [refreshErr, setRefreshErr] = useState<string | null>(null);
  const [proof, setProof] = useState<{
    status: 'idle' | 'loading' | 'ready' | 'error';
    records: ProofOfPlayRecord[];
    fetchedAt: string | null;
    error: string | null;
  }>({ status: 'idle', records: [], fetchedAt: null, error: null });

  const seqRef = useRef(0);
  const activeDeviceId = wsDevices.some((d) => d.id === deviceId) ? deviceId : (wsDevices[0]?.id ?? '');
  const activeMediaId = wsMedia.some((m) => m.id === mediaId) ? mediaId : '';
  const targetRef = useRef({ workspace, deviceId: activeDeviceId });
  targetRef.current = { workspace, deviceId: activeDeviceId };

  useEffect(() => {
    seqRef.current += 1;
    setProof({ status: 'idle', records: [], fetchedAt: null, error: null });
  }, [workspace, activeDeviceId]);

  const simDate = useMemo(() => {
    const parsed = new Date(atInput);
    return Number.isNaN(parsed.getTime()) ? new Date() : parsed;
  }, [atInput]);

  const tzName = useMemo(() => Intl.DateTimeFormat().resolvedOptions().timeZone || 'Local', []);
  const selectedDevice = wsDevices.find((d) => d.id === activeDeviceId);

  const sim = useMemo(() => {
    if (!selectedDevice) return null;
    return simulateScreen({
      workspace, device: selectedDevice, templates, media, playlists, schedules,
      at: simDate, offlineWhatIf: !easy && offlineWhatIf, ...(activeMediaId ? { mediaId: activeMediaId } : {}),
    });
  }, [workspace, selectedDevice, templates, media, playlists, schedules, simDate, easy, offlineWhatIf, activeMediaId]);

  const proofSummary = useMemo(
    () => (selectedDevice ? summarizeProof(selectedDevice, proof.records, new Date(), activeMediaId || undefined) : null),
    [selectedDevice, proof.records, activeMediaId],
  );

  const fleet = useMemo(
    () => (easy ? [] : compareFleet({
      workspace, devices: wsDevices, templates, media, playlists, schedules,
      at: simDate, offlineWhatIf, ...(activeMediaId ? { mediaId: activeMediaId } : {}),
    })),
    [easy, workspace, wsDevices, templates, media, playlists, schedules, simDate, offlineWhatIf, activeMediaId],
  );

  const handleFetchProof = async () => {
    if (!selectedDevice) return;
    const seq = ++seqRef.current;
    const reqWs = workspace;
    const reqDev = selectedDevice.id;
    setProof((p) => ({ ...p, status: 'loading', error: null }));
    try {
      const rows = await api.listProofOfPlay(reqDev);
      if (seqRef.current !== seq || targetRef.current.workspace !== reqWs || targetRef.current.deviceId !== reqDev) return;
      setProof({ status: 'ready', records: rows.filter((r) => r.device_id === reqDev), fetchedAt: new Date().toISOString(), error: null });
    } catch (e) {
      if (seqRef.current !== seq || targetRef.current.workspace !== reqWs || targetRef.current.deviceId !== reqDev) return;
      setProof((p) => ({ ...p, status: 'error', error: e instanceof Error ? e.message : t('Failed to load proof of play', 'Errore nel caricamento proof of play') }));
    }
  };

  const handleRefresh = async () => {
    setRefreshing(true);
    setRefreshErr(null);
    try { await refresh(); }
    catch (e) { setRefreshErr(e instanceof Error ? e.message : t('Refresh failed', 'Aggiornamento non riuscito')); }
    finally { setRefreshing(false); }
  };

  const issueText = (code: IssueCode) => ISSUE_LABELS[code][it ? 1 : 0];

  return (
    <div className="space-y-4 text-slate-100">
      <div className="rounded-xl border border-slate-800 bg-slate-900 p-4 space-y-3">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div>
            <h2 className="text-base font-semibold">{t('Screen Check & Why Not Showing', 'Verifica Schermo e Diagnosi')}</h2>
            <p className="text-xs text-slate-400">
              {t('Local rules simulated in browser timezone', 'Regole locali simulate nel fuso del browser')}: <span className="font-mono text-slate-200">{tzName}</span>
            </p>
          </div>
          <button type="button" onClick={handleRefresh} disabled={refreshing} className="rounded-xl border border-slate-700 bg-slate-800 px-3 py-1.5 text-xs font-medium hover:bg-slate-700 disabled:opacity-50">
            {refreshing ? t('Refreshing…', 'Aggiornamento…') : t('Refresh Data', 'Aggiorna Dati')}
          </button>
        </div>

        {refreshErr && <div className="rounded-xl border border-rose-500/40 bg-rose-950/40 px-3 py-2 text-xs text-rose-200">{refreshErr}</div>}

        <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
          <label className="space-y-1 text-xs">
            <span className="text-slate-400">{t('Screen', 'Schermo')}</span>
            <select value={activeDeviceId} onChange={(e) => setDeviceId(e.target.value)} className="w-full rounded-xl border border-slate-700 bg-slate-950 px-3 py-2 text-sm">
              {wsDevices.length === 0 && <option value="">{t('No screens', 'Nessuno schermo')}</option>}
              {wsDevices.map((d) => <option key={d.id} value={d.id}>{d.name || d.hostname} ({d.status})</option>)}
            </select>
          </label>
          <label className="space-y-1 text-xs">
            <span className="text-slate-400">{t('Check media (Why not showing?)', 'Verifica media (Perché non si vede?)')}</span>
            <select value={activeMediaId} onChange={(e) => setMediaId(e.target.value)} className="w-full rounded-xl border border-slate-700 bg-slate-950 px-3 py-2 text-sm">
              <option value="">{t('All screen content', 'Tutto il contenuto schermo')}</option>
              {wsMedia.map((m) => <option key={m.id} value={m.id}>{m.filename}</option>)}
            </select>
          </label>
          <label className="space-y-1 text-xs">
            <span className="text-slate-400">{t('Simulation date & time', 'Data e ora simulazione')}</span>
            <div className="flex gap-1.5">
              <input type="datetime-local" value={atInput} onChange={(e) => setAtInput(e.target.value)} className="w-full rounded-xl border border-slate-700 bg-slate-950 px-2.5 py-2 text-sm" />
              <button type="button" onClick={() => setAtInput(toLocalDateTimeInput(new Date()))} className="rounded-xl border border-slate-700 bg-slate-800 px-2.5 text-xs hover:bg-slate-700">
                {t('Now', 'Ora')}
              </button>
            </div>
          </label>
          {!easy && (
            <label className="flex items-end pb-2 gap-2 text-xs cursor-pointer select-none">
              <input type="checkbox" checked={offlineWhatIf} onChange={(e) => setOfflineWhatIf(e.target.checked)} className="h-4 w-4 rounded accent-emerald-500" />
              <span className="text-slate-200">{t('Offline what-if (no network)', 'Simula offline (senza rete)')}</span>
            </label>
          )}
        </div>
      </div>

      {!sim ? (
        <div className="rounded-xl border border-slate-800 bg-slate-900 p-6 text-center text-sm text-slate-400">
          {t('Select a screen to run preflight simulation.', 'Seleziona uno schermo per avviare la simulazione.')}
        </div>
      ) : (
        <>
          <div className="rounded-xl border border-slate-800 bg-slate-900 p-4 space-y-3">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <div className="space-y-0.5">
                <div className="text-xs text-slate-400">{t('Resolved Template', 'Template Attivo')}</div>
                <div className="text-sm font-semibold">
                  {sim.template ? sim.template.name : t('None', 'Nessuno')}{' '}
                  <span className="ml-1 rounded-lg bg-slate-800 px-2 py-0.5 text-xs font-normal text-slate-300">
                    {sim.source === 'schedule'
                      ? `${t('Schedule', 'Programmazione')}: ${sim.winningSchedule?.name} (P${sim.winningSchedule?.priority})`
                      : sim.source === 'fallback'
                        ? t('Device fallback', 'Fallback schermo')
                        : t('Unassigned', 'Non assegnato')}
                  </span>
                </div>
              </div>
              {sim.mediaWhy && (
                <span className={`rounded-xl px-3 py-1 text-xs font-semibold ${
                  sim.mediaWhy.verdict === 'showing' ? 'bg-emerald-500/20 text-emerald-300'
                    : sim.mediaWhy.verdict === 'conditional' ? 'bg-amber-500/20 text-amber-300'
                      : 'bg-rose-500/20 text-rose-300'
                }`}>
                  {sim.mediaWhy.verdict === 'showing' ? t('Should Show', 'Dovrebbe Vedersi')
                    : sim.mediaWhy.verdict === 'conditional' ? t('Conditional / Uncertain', 'Condizionato / Incerto')
                      : t('Not Showing', 'Non Visibile')}
                </span>
              )}
            </div>

            {sim.mediaWhy && (
              <div className="rounded-xl border border-slate-800 bg-slate-950/60 p-3 text-xs space-y-1.5">
                <div className="font-medium text-slate-200">{sim.mediaWhy.filename}</div>
                {sim.mediaWhy.activeZoneNames.length > 0 && (
                  <div className="text-emerald-300">{t('Matched zones', 'Zone attive')}: {sim.mediaWhy.activeZoneNames.join(', ')}</div>
                )}
                {sim.mediaWhy.otherTemplateNames.length > 0 && (
                  <div className="text-amber-300">{t('Found in other templates', 'Trovato in altri template')}: {sim.mediaWhy.otherTemplateNames.join(', ')}</div>
                )}
                {sim.mediaWhy.reasons.length > 0 && (
                  <ul className="list-disc pl-4 space-y-0.5 text-slate-300">
                    {sim.mediaWhy.reasons.map((r) => <li key={r}>{issueText(r)}</li>)}
                  </ul>
                )}
              </div>
            )}

            {sim.globalIssues.length > 0 && (
              <div className="flex flex-wrap gap-1.5">
                {sim.globalIssues.map((code) => (
                  <span key={code} className="rounded-lg border border-amber-500/40 bg-amber-950/40 px-2.5 py-1 text-xs text-amber-200">
                    {issueText(code)}
                    {code === 'audio_collision' && ` (${sim.audioCollisionZones.join(', ')})`}
                    {code === 'schedule_tie' && !easy && ` (${sim.tiedSchedules.map((s) => s.name).join(' vs ')})`}
                  </span>
                ))}
              </div>
            )}
          </div>

          <div className="grid gap-3 md:grid-cols-2">
            {sim.zones.map((z) => (
              <div key={z.zone.id} className="rounded-xl border border-slate-800 bg-slate-900 p-3.5 space-y-2">
                <div className="flex items-center justify-between gap-2">
                  <div>
                    <div className="text-sm font-medium">{z.zone.name}</div>
                    <div className="text-xs text-slate-400">
                      {z.source === 'fixed' ? t('Fixed item', 'Elemento fisso')
                        : z.source === 'playlist' ? `${t('Playlist', 'Playlist')}: ${z.playlistName}`
                          : t('Missing playlist', 'Playlist mancante')}
                    </div>
                  </div>
                  <div className="flex items-center gap-1.5 text-xs">
                    {z.audioActive && <span className="rounded-lg bg-slate-800 px-2 py-0.5 text-slate-300">{t('Audio', 'Audio')} {z.zone.volume}%</span>}
                    <span className={`rounded-lg px-2 py-0.5 font-medium ${
                      z.status === 'ok' ? 'bg-emerald-500/20 text-emerald-300'
                        : z.status === 'warn' ? 'bg-amber-500/20 text-amber-300'
                          : 'bg-rose-500/20 text-rose-300'
                    }`}>
                      {z.playableCount}/{z.totalCount} {t('ready', 'pronti')}
                    </span>
                  </div>
                </div>
                {z.issues.length > 0 && (
                  <div className="text-xs text-amber-300 space-y-0.5">{z.issues.map((c) => <div key={c}>• {issueText(c)}</div>)}</div>
                )}
                {!easy && z.items.length > 0 && (
                  <div className="divide-y divide-slate-800/80 rounded-lg border border-slate-800 bg-slate-950/50 text-xs">
                    {z.items.map((itItem) => (
                      <div key={itItem.item.id} className="flex items-start justify-between gap-2 px-2.5 py-1.5">
                        <div className="min-w-0">
                          <div className="truncate font-medium text-slate-200">{itItem.label}</div>
                          {itItem.reasons.length > 0 && (
                            <div className="text-[11px] text-slate-400">
                              {itItem.reasons.map(issueText).join(' · ')}{itItem.ruleMode ? ` [${itItem.ruleMode.toUpperCase()}]` : ''}
                            </div>
                          )}
                        </div>
                        <span className={`shrink-0 rounded px-1.5 py-0.5 text-[10px] font-semibold uppercase ${
                          itItem.status === 'playable' ? 'bg-emerald-500/20 text-emerald-300'
                            : itItem.status === 'uncertain' ? 'bg-amber-500/20 text-amber-300'
                              : 'bg-rose-500/20 text-rose-300'
                        }`}>{itItem.status}</span>
                      </div>
                    ))}
                  </div>
                )}
              </div>
            ))}
          </div>

          <div className="rounded-xl border border-slate-800 bg-slate-900 p-4 space-y-3">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <div>
                <h3 className="text-sm font-semibold">{t('Proof of Play & Heartbeat', 'Proof of Play e Heartbeat')}</h3>
                <p className="text-xs text-slate-400">
                  {t('Last heartbeat', 'Ultimo heartbeat')}: <span className="text-slate-200">{fmtTs(selectedDevice?.last_heartbeat, it)}</span>
                  {proofSummary?.heartbeatAgeMin !== null && proofSummary && ` (${proofSummary.heartbeatAgeMin} min)`}
                </p>
              </div>
              <button type="button" onClick={handleFetchProof} disabled={proof.status === 'loading'} className="rounded-xl bg-emerald-600 px-3.5 py-2 text-xs font-semibold text-white hover:bg-emerald-500 disabled:opacity-50">
                {proof.status === 'loading' ? t('Fetching…', 'Caricamento…') : t('Fetch Proof of Play', 'Carica Proof of Play')}
              </button>
            </div>
            {proof.error && <div className="rounded-xl border border-rose-500/40 bg-rose-950/40 px-3 py-2 text-xs text-rose-200">{proof.error}</div>}
            {proof.status === 'ready' && proofSummary && (
              <div className="grid gap-2 sm:grid-cols-3 text-xs">
                <div className="rounded-lg bg-slate-950/60 p-2.5">
                  <div className="text-slate-400">{t('Last play (any media)', 'Ultima riproduzione (qualsiasi)')}</div>
                  <div className="font-medium text-slate-100">{fmtTs(proofSummary.lastAnyPlay?.ended_at_utc ?? proofSummary.lastAnyPlay?.started_at_utc, it)}</div>
                  {proofSummary.lastAnyPlay && <div className="truncate text-slate-400">{proofSummary.lastAnyPlay.filename}</div>}
                </div>
                <div className="rounded-lg bg-slate-950/60 p-2.5">
                  <div className="text-slate-400">{t('Selected media last play', 'Ultima riproduzione media selezionato')}</div>
                  <div className="font-medium text-slate-100">
                    {activeMediaId ? fmtTs(proofSummary.lastMediaPlay?.ended_at_utc ?? proofSummary.lastMediaPlay?.started_at_utc, it) : t('No media selected', 'Nessun media selezionato')}
                  </div>
                </div>
                <div className="rounded-lg bg-slate-950/60 p-2.5">
                  <div className="text-slate-400">{t('Records loaded', 'Record caricati')}</div>
                  <div className="font-medium text-slate-100">{proofSummary.totalRecords}</div>
                </div>
              </div>
            )}
            <p className="text-[11px] text-slate-400">
              {t(
                'Limits: proof-of-play is delayed telemetry uploaded after completed plays, cannot confirm HDMI/TV power or live web rendering, and local time rules use browser timezone rather than device OS timezone.',
                'Limiti: il proof-of-play è telemetria differita caricata dopo riproduzioni concluse, non conferma accensione TV/HDMI o rendering web live, e gli orari locali usano il fuso del browser invece di quello del player.',
              )}
            </p>
          </div>

          {!easy && fleet.length > 0 && (
            <div className="rounded-xl border border-slate-800 bg-slate-900 p-4 space-y-2">
              <h3 className="text-sm font-semibold">{t('Pro Fleet Comparison', 'Confronto Flotta Pro')}</h3>
              <div className="overflow-x-auto">
                <table className="w-full text-left text-xs">
                  <thead className="border-b border-slate-800 text-slate-400">
                    <tr>
                      <th className="py-1.5 pr-3">{t('Screen', 'Schermo')}</th>
                      <th className="py-1.5 pr-3">{t('Template', 'Template')}</th>
                      <th className="py-1.5 pr-3">{t('Zones', 'Zone')}</th>
                      {activeMediaId && <th className="py-1.5 pr-3">{t('Media', 'Media')}</th>}
                      <th className="py-1.5">{t('Top Signal', 'Segnale Principale')}</th>
                    </tr>
                  </thead>
                  <tbody className="divide-y divide-slate-800/70">
                    {fleet.map((row) => (
                      <tr key={row.deviceId} onClick={() => setDeviceId(row.deviceId)} className={`cursor-pointer hover:bg-slate-800/60 ${row.deviceId === activeDeviceId ? 'bg-slate-800/40' : ''}`}>
                        <td className="py-1.5 pr-3 font-medium">{row.deviceName}</td>
                        <td className="py-1.5 pr-3 text-slate-300">{row.templateName}</td>
                        <td className="py-1.5 pr-3">{row.playableZones}/{row.totalZones}</td>
                        {activeMediaId && <td className="py-1.5 pr-3">{row.mediaVerdict ?? '—'}</td>}
                        <td className="py-1.5 text-slate-300">{row.topIssue ? issueText(row.topIssue) : t('OK', 'OK')}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            </div>
          )}
        </>
      )}
    </div>
  );
}
