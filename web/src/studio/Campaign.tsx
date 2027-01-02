import { useMemo, useState } from 'react';
import { api, getMediaContentUrl } from '../api';
import type { ProofOfPlayRecord } from '../types';
import type { StudioProps } from './contracts';
import {
  addMinutesToHHMM, assessRecovery, buildCampaignPlan, computePlaylistSnapshot,
  isPlaylistStale, parseLocalWindow, summarizeProofOfPlay, type CampaignIssue,
} from './campaignLogic';

function todayDateStr(): string {
  const d = new Date();
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`;
}

function fmtClock(ms: number): string {
  return new Date(ms).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit', second: '2-digit', hour12: false });
}

function issueLabel(issue: CampaignIssue, it: boolean): string {
  const map: Record<CampaignIssue['code'], [string, string]> = {
    wrong_workspace: ['Item belongs to another workspace', 'Elemento di un altro workspace'],
    missing_playlist: ['Select a base playlist', 'Seleziona una playlist base'],
    smart_playlist: ['Smart playlists cannot be used as static base', 'Le playlist smart non possono essere usate come base statica'],
    empty_playlist: ['Base playlist has no items', 'La playlist base è vuota'],
    scheduled_item: ['Base playlist contains scheduled items', 'La playlist base contiene elementi pianificati'],
    infinite_item: ['Base playlist contains infinite or zero-duration items', 'La playlist base contiene elementi infiniti o durata zero'],
    non_static_item: ['Base playlist contains dynamic/non-static items', 'La playlist base contiene elementi dinamici non statici'],
    missing_base_media: ['Base playlist references missing media', 'La playlist base punta a un media mancante'],
    inactive_base_media: ['Base playlist contains archived or inactive media', 'La playlist base contiene media archiviati o inattivi'],
    expired_base_media: ['Base media is expired or not valid for window', 'Media base scaduto o non valido nella finestra'],
    already_includes_spot: ['Base playlist already includes the target spot', 'La playlist base include già lo spot selezionato'],
    missing_spot: ['Select target image or video', 'Seleziona un media immagine o video'],
    unsupported_spot_type: ['Target media must be image or video', 'Il media target deve essere immagine o video'],
    invalid_spot_duration: ['Target media has invalid duration', 'Durata media target non valida'],
    inactive_spot: ['Target media is archived or inactive', 'Media target archiviato o inattivo'],
    expired_spot: ['Target media is expired or not active for window', 'Media target scaduto o non attivo nella finestra'],
    invalid_window: ['End time must be after start time', 'L’orario di fine deve essere successivo all’inizio'],
    invalid_constraints: ['Invalid interval, target plays, rate limit or downtime', 'Intervallo, target, limite orario o downtime non validi'],
    rate_interval_conflict: ['Max plays/hour conflicts with requested interval', 'Il limite riproduzioni/ora è in conflitto con l’intervallo'],
    impossible_target: ['Target plays impossible in window under hourly limit', 'Target impossibile nella finestra con il limite orario'],
    impossible_recovery: ['Cannot recover target plays after downtime under hourly limit', 'Recupero impossibile dopo il downtime con il limite orario'],
    clip_exceeds_interval: ['A base clip + spot exceeds allowed max interval', 'Una clip base + spot supera l’intervallo massimo'],
    unpackable_interval: ['Base clip lengths cannot fit between hourly cap and max interval', 'Le durate base non rientrano tra limite orario e intervallo max'],
    too_many_items: ['Generated playlist exceeds safe item limit', 'La playlist generata supera il limite massimo elementi'],
  };
  const base = map[issue.code][it ? 1 : 0];
  return issue.detail ? `${base} (${issue.detail})` : base;
}

export function Campaign({ easy, it, devices, media, playlists, refresh, workspace }: StudioProps) {
  const t = (en: string, itStr: string) => (it ? itStr : en);
  const wsPlaylists = useMemo(() => playlists.filter((p) => p.workspace_id === workspace), [playlists, workspace]);
  const wsMedia = useMemo(() => media.filter((m) => m.workspace_id === workspace), [media, workspace]);
  const wsDevices = useMemo(() => devices.filter((d) => d.workspace_id === workspace), [devices, workspace]);

  const [baseId, setBaseId] = useState('');
  const [spotId, setSpotId] = useState('');
  const [dateStr, setDateStr] = useState(todayDateStr);
  const [startHHMM, setStartHHMM] = useState('09:00');
  const [endHHMM, setEndHHMM] = useState('17:00');
  const [everyMin, setEveryMin] = useState(15);
  const [targetPlays, setTargetPlays] = useState(20);
  const [maxPerHour, setMaxPerHour] = useState(6);
  const [downtimeMin, setDowntimeMin] = useState(0);
  const [copyName, setCopyName] = useState('');

  const [confirmSnap, setConfirmSnap] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [errorMsg, setErrorMsg] = useState<string | null>(null);
  const [createdInfo, setCreatedInfo] = useState<string | null>(null);

  const [deviceId, setDeviceId] = useState('');
  const [popBusy, setPopBusy] = useState(false);
  const [popError, setPopError] = useState<string | null>(null);
  const [popRecords, setPopRecords] = useState<ProofOfPlayRecord[] | null>(null);
  const [popFetchedKey, setPopFetchedKey] = useState('');

  const basePlaylist = wsPlaylists.find((p) => p.id === baseId);
  const targetMedia = wsMedia.find((m) => m.id === spotId);
  const win = useMemo(() => parseLocalWindow(dateStr, startHHMM, endHHMM), [dateStr, startHHMM, endHHMM]);
  const effectiveMaxPerHour = easy ? Math.max(1, Math.ceil(60 / Math.max(1, everyMin))) : maxPerHour;
  const effectiveDowntime = easy ? 0 : downtimeMin;
  const nowMs = Date.now();

  const plan = useMemo(() => buildCampaignPlan({
    workspace, basePlaylist, targetMedia, mediaCatalog: wsMedia, everyMinutes: everyMin,
    targetPlays, maxPlaysPerHour: effectiveMaxPerHour, downtimeMinutes: effectiveDowntime,
    windowStartMs: win?.startMs ?? Number.NaN, windowEndMs: win?.endMs ?? Number.NaN,
    nowMs, copyName: easy ? undefined : copyName,
  }), [workspace, basePlaylist, targetMedia, wsMedia, everyMin, targetPlays, effectiveMaxPerHour, effectiveDowntime, win, nowMs, easy, copyName]);

  const invalidateConfirm = () => { setConfirmSnap(null); setErrorMsg(null); setCreatedInfo(null); };
  const currentPopKey = `${deviceId}|${spotId}|${dateStr}|${startHHMM}|${endHHMM}`;
  const activePopRecords = popFetchedKey === currentPopKey ? popRecords : null;

  const popSummary = useMemo(() => {
    if (!activePopRecords || !win || !deviceId || !spotId) return null;
    return summarizeProofOfPlay(activePopRecords, deviceId, spotId, win.startMs, win.endMs);
  }, [activePopRecords, win, deviceId, spotId]);

  const recovery = useMemo(() => {
    if (!popSummary || !win || !targetMedia) return null;
    return assessRecovery({
      targetPlays, observedPlays: popSummary.playCount, windowStartMs: win.startMs, windowEndMs: win.endMs,
      nowMs: Date.now(), spotDurationMs: Math.max(1, targetMedia.duration_ms),
      minBaseClipMs: plan.minBaseClipMs, maxPlaysPerHour: effectiveMaxPerHour, currentEveryMinutes: everyMin,
    });
  }, [popSummary, win, targetMedia, targetPlays, plan.minBaseClipMs, effectiveMaxPerHour, everyMin]);

  async function handleConfirmCreate() {
    if (!basePlaylist || !confirmSnap || !win) return;
    setBusy(true);
    setErrorMsg(null);
    try {
      const latestPlaylists = await api.listPlaylists();
      const latestBase = latestPlaylists.find((p) => p.id === basePlaylist.id && p.workspace_id === workspace);
      if (isPlaylistStale(confirmSnap, latestBase, workspace)) {
        setConfirmSnap(null);
        setErrorMsg(t('Base playlist changed or was removed. Refresh and review again before creating a copy.', 'La playlist base è cambiata o è stata rimossa. Aggiorna e riverifica prima di creare la copia.'));
        return;
      }
      const freshMedia=(await api.listMedia()).filter(m=>m.workspace_id===workspace);
      const freshPlan = buildCampaignPlan({
        workspace, basePlaylist: latestBase, targetMedia:freshMedia.find(m=>m.id===targetMedia?.id), mediaCatalog: freshMedia, everyMinutes: everyMin,
        targetPlays, maxPlaysPerHour: effectiveMaxPerHour, downtimeMinutes: effectiveDowntime,
        windowStartMs: win.startMs, windowEndMs: win.endMs, nowMs: Date.now(), copyName: easy ? undefined : copyName,
      });
      if (!freshPlan.ok || !freshPlan.playlistPayload) {
        setConfirmSnap(null);
        setErrorMsg(freshPlan.issues.map((i) => issueLabel(i, it)).join(' · '));
        return;
      }
      const created = await api.createPlaylist(freshPlan.playlistPayload);
      await refresh();
      setConfirmSnap(null);
      setCreatedInfo(`${t('Created playlist copy', 'Creata copia playlist')}: ${created.name} (${created.id})`);
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : t('Failed to create playlist copy', 'Creazione copia playlist fallita'));
    } finally {
      setBusy(false);
    }
  }

  async function handleFetchProof() {
    if (!deviceId || !spotId || !win) return;
    setPopBusy(true);
    setPopError(null);
    try {
      const rows = await api.listProofOfPlay(deviceId);
      setPopRecords(rows);
      setPopFetchedKey(currentPopKey);
    } catch (err) {
      setPopError(err instanceof Error ? err.message : t('Failed to load proof of play', 'Errore caricamento proof of play'));
    } finally {
      setPopBusy(false);
    }
  }

  const inputCls = 'w-full rounded-lg bg-slate-950 border border-slate-700 px-2.5 py-1.5 text-sm text-slate-100 focus:border-emerald-500 focus:outline-none';
  const labelCls = 'block text-xs text-slate-400 mb-1';

  return (
    <div className="space-y-4 text-slate-100">
      <div className="bg-slate-900 border border-slate-800 rounded-xl p-4 space-y-4">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div>
            <h2 className="text-base font-semibold">{t('Campaign Paced Copy', 'Copia Playlist Campagna')}</h2>
            <p className="text-xs text-slate-400">{t('Generates a new paced copy from a static base playlist. Never overwrites existing playlists.', 'Genera una nuova copia cadenzata da una playlist statica. Non sovrascrive mai le playlist esistenti.')}</p>
          </div>
          <span className="text-xs px-2 py-0.5 rounded-full bg-slate-800 text-slate-300">{easy ? t('Guided', 'Guidata') : t('Detailed', 'Dettagliata')}</span>
        </div>

        <div className="grid grid-cols-1 md:grid-cols-2 gap-3">
          <div>
            <label className={labelCls}>{easy ? t('1. Static Base Playlist', '1. Playlist Base Statica') : t('Base Playlist', 'Playlist Base')}</label>
            <select className={inputCls} value={baseId} onChange={(e) => { setBaseId(e.target.value); invalidateConfirm(); }}>
              <option value="">{t('-- Select playlist --', '-- Seleziona playlist --')}</option>
              {wsPlaylists.map((p) => <option key={p.id} value={p.id}>{p.name} ({p.items.length})</option>)}
            </select>
          </div>
          <div>
            <label className={labelCls}>{easy ? t('2. Spot Media (Image/Video)', '2. Media Spot (Immagine/Video)') : t('Target Media', 'Media Target')}</label>
            <div className="flex items-center gap-2">
              <select className={inputCls} value={spotId} onChange={(e) => { setSpotId(e.target.value); invalidateConfirm(); }}>
                <option value="">{t('-- Select media --', '-- Seleziona media --')}</option>
                {wsMedia.map((m) => <option key={m.id} value={m.id}>{m.filename} ({Math.round(m.duration_ms / 1000)}s)</option>)}
              </select>
              {targetMedia?.mime_type.startsWith('image/') && (
                <img src={getMediaContentUrl(targetMedia.id)} alt={targetMedia.filename} className="w-9 h-9 rounded-lg object-cover border border-slate-700 shrink-0" />
              )}
            </div>
          </div>
        </div>

        <div className="grid grid-cols-2 sm:grid-cols-3 lg:grid-cols-5 gap-3">
          <div><label className={labelCls}>{t('Date', 'Data')}</label><input type="date" className={inputCls} value={dateStr} onChange={(e) => { setDateStr(e.target.value); invalidateConfirm(); }} /></div>
          <div><label className={labelCls}>{t('Start', 'Inizio')}</label><input type="time" className={inputCls} value={startHHMM} onChange={(e) => { setStartHHMM(e.target.value); invalidateConfirm(); }} /></div>
          <div><label className={labelCls}>{t('End', 'Fine')}</label><input type="time" className={inputCls} value={endHHMM} onChange={(e) => { setEndHHMM(e.target.value); invalidateConfirm(); }} /></div>
          <div><label className={labelCls}>{t('Every N min', 'Ogni N min')}</label><input type="number" min={0.5} step={0.5} className={inputCls} value={everyMin} onChange={(e) => { setEveryMin(Number(e.target.value)); invalidateConfirm(); }} /></div>
          <div><label className={labelCls}>{t('Target plays', 'Passaggi target')}</label><input type="number" min={1} step={1} className={inputCls} value={targetPlays} onChange={(e) => { setTargetPlays(Number(e.target.value)); invalidateConfirm(); }} /></div>
        </div>

        {!easy && (
          <div className="grid grid-cols-1 sm:grid-cols-3 gap-3 pt-1 border-t border-slate-800">
            <div><label className={labelCls}>{t('Max plays / hour', 'Max passaggi / ora')}</label><input type="number" min={1} step={1} className={inputCls} value={maxPerHour} onChange={(e) => { setMaxPerHour(Number(e.target.value)); invalidateConfirm(); }} /></div>
            <div><label className={labelCls}>{t('Recovery downtime (min)', 'Downtime da recuperare (min)')}</label><input type="number" min={0} step={1} className={inputCls} value={downtimeMin} onChange={(e) => { setDowntimeMin(Number(e.target.value)); invalidateConfirm(); }} /></div>
            <div><label className={labelCls}>{t('Copy name (optional)', 'Nome copia (opzionale)')}</label><input type="text" className={inputCls} value={copyName} placeholder={t('Auto-generated', 'Generato automaticamente')} onChange={(e) => { setCopyName(e.target.value); invalidateConfirm(); }} /></div>
          </div>
        )}

        {!plan.ok && (
          <div className="rounded-xl bg-rose-950/60 border border-rose-800 p-3 text-xs text-rose-200 space-y-1">
            <div className="font-semibold">{t('Plan rejected', 'Piano rifiutato')}</div>
            <ul className="list-disc pl-4 space-y-0.5">{plan.issues.map((iss, idx) => <li key={`${iss.code}-${idx}`}>{issueLabel(iss, it)}</li>)}</ul>
          </div>
        )}
        {errorMsg && <div className="rounded-xl bg-rose-950/70 border border-rose-700 p-3 text-xs text-rose-100">{errorMsg}</div>}
        {createdInfo && <div className="rounded-xl bg-emerald-950/70 border border-emerald-700 p-3 text-xs text-emerald-200">{createdInfo}</div>}

        {plan.ok && plan.playlistPayload && (
          <div className="rounded-xl bg-slate-950 border border-slate-800 p-3 space-y-2.5 text-xs">
            <div className="grid grid-cols-2 sm:grid-cols-4 gap-2">
              <div><span className="text-slate-400">{t('Expected plays', 'Passaggi attesi')}: </span><strong>{plan.expectedPlays.length}</strong></div>
              <div><span className="text-slate-400">{t('Interval', 'Intervallo')}: </span><strong>{(plan.minBlockMs / 60_000).toFixed(1)}–{(plan.maxBlockMs / 60_000).toFixed(1)}m</strong></div>
              <div><span className="text-slate-400">{t('Peak / hr', 'Picco / ora')}: </span><strong>{plan.peakPlaysPerHour}/{effectiveMaxPerHour}</strong></div>
              <div><span className="text-slate-400">{t('Copy items', 'Elementi copia')}: </span><strong>{plan.playlistPayload.items?.length ?? 0}</strong></div>
            </div>
            {effectiveDowntime > 0 && <div className="text-emerald-300">{t('Recovery plays after downtime', 'Passaggi con recupero downtime')}: <strong>{plan.recoveryPlays}</strong> / {targetPlays}</div>}
            <div className="flex flex-wrap gap-1.5">
              {plan.expectedPlays.slice(0, 12).map((p) => <span key={p.index} className="px-2 py-0.5 rounded bg-slate-800 text-slate-200 font-mono">{fmtClock(p.startMs)}</span>)}
              {plan.expectedPlays.length > 12 && <span className="px-2 py-0.5 text-slate-400">+{plan.expectedPlays.length - 12} {t('more', 'altri')}</span>}
            </div>
          </div>
        )}

        {!confirmSnap ? (
          <button
            type="button" disabled={!plan.ok || !basePlaylist || busy}
            onClick={() => basePlaylist && setConfirmSnap(computePlaylistSnapshot(basePlaylist))}
            className="rounded-xl bg-emerald-600 hover:bg-emerald-500 disabled:opacity-40 px-4 py-2 text-sm font-medium text-white"
          >{easy ? t('3. Review & Create Copy', '3. Verifica e Crea Copia') : t('Review & Create Copy', 'Verifica e Crea Copia')}</button>
        ) : (
          <div className="rounded-xl bg-slate-950 border border-emerald-700/70 p-3 space-y-2 text-xs">
            <div className="font-semibold text-emerald-300">{t('Confirm new playlist copy', 'Conferma nuova copia playlist')}</div>
            <p className="text-slate-300">{t('Copy name', 'Nome copia')}: <strong>{plan.playlistPayload?.name}</strong> · {t('Base playlist will remain untouched.', 'La playlist base non verrà modificata.')}</p>
            <div className="flex gap-2">
              <button type="button" disabled={busy} onClick={handleConfirmCreate} className="rounded-xl bg-emerald-600 hover:bg-emerald-500 disabled:opacity-40 px-3.5 py-1.5 text-xs font-medium text-white">
                {busy ? t('Creating...', 'Creazione...') : t('Confirm Create Copy', 'Conferma Crea Copia')}
              </button>
              <button type="button" disabled={busy} onClick={() => setConfirmSnap(null)} className="rounded-xl bg-slate-800 hover:bg-slate-700 px-3.5 py-1.5 text-xs text-slate-200">{t('Cancel', 'Annulla')}</button>
            </div>
          </div>
        )}
      </div>

      <div className="bg-slate-900 border border-slate-800 rounded-xl p-4 space-y-3">
        <div>
          <h3 className="text-sm font-semibold">{t('Media Proof-of-Play Tracking & Recovery', 'Verifica Proof-of-Play Media e Recupero')}</h3>
          <p className="text-xs text-slate-400">{t('Counts actual playback events for the selected media on one device within the window. Does not claim campaign attribution.', 'Conta gli eventi reali di riproduzione del media scelto su un dispositivo nella finestra. Non attribuisce alla campagna.')}</p>
        </div>
        <div className="flex flex-col sm:flex-row gap-2">
          <select className={inputCls} value={deviceId} onChange={(e) => setDeviceId(e.target.value)}>
            <option value="">{t('-- Select device --', '-- Seleziona dispositivo --')}</option>
            {wsDevices.map((d) => <option key={d.id} value={d.id}>{d.name} ({d.status})</option>)}
          </select>
          <button type="button" disabled={!deviceId || !spotId || !win || popBusy} onClick={handleFetchProof} className="rounded-xl bg-emerald-600 hover:bg-emerald-500 disabled:opacity-40 px-4 py-1.5 text-sm font-medium text-white shrink-0">
            {popBusy ? t('Fetching...', 'Caricamento...') : t('Fetch Proof of Play', 'Carica Proof of Play')}
          </button>
        </div>
        {popError && <div className="rounded-xl bg-rose-950/70 border border-rose-700 p-2.5 text-xs text-rose-100">{popError}</div>}
        {popSummary && recovery && (
          <div className="rounded-xl bg-slate-950 border border-slate-800 p-3 space-y-2 text-xs">
            <div className="grid grid-cols-2 sm:grid-cols-4 gap-2">
              <div><span className="text-slate-400">{t('Observed media plays', 'Riproduzioni media')}: </span><strong>{popSummary.playCount}</strong></div>
              <div><span className="text-slate-400">{t('Total played', 'Durata totale')}: </span><strong>{Math.round(popSummary.totalPlayedMs / 1000)}s</strong></div>
              <div><span className="text-slate-400">{t('Remaining to target', 'Mancanti al target')}: </span><strong>{recovery.remainingPlays}</strong></div>
              <div><span className="text-slate-400">{t('Recovery status', 'Stato recupero')}: </span><strong className={recovery.status === 'impossible' ? 'text-rose-400' : 'text-emerald-400'}>{recovery.status === 'complete' ? t('Met', 'Raggiunto') : recovery.status === 'feasible' ? t('Feasible', 'Fattibile') : t('Impossible', 'Impossibile')}</strong></div>
            </div>
            {recovery.status !== 'complete' && (
              <div className="flex flex-wrap items-center gap-2 pt-1 border-t border-slate-800">
                <span className="text-slate-400">{t('Max recoverable now', 'Max recuperabili ora')}: <strong>{recovery.maxRecoverablePlays}</strong></span>
                {recovery.status === 'feasible' && recovery.suggestedEveryMinutes !== null && (
                  <button type="button" onClick={() => { setEveryMin(recovery.suggestedEveryMinutes!); invalidateConfirm(); }} className="rounded-lg bg-slate-800 hover:bg-slate-700 px-2.5 py-1 text-emerald-300">
                    {t(`Manual adjust: every ${recovery.suggestedEveryMinutes}m`, `Adatta manualmente: ogni ${recovery.suggestedEveryMinutes}m`)}
                  </button>
                )}
                {recovery.status === 'impossible' && (
                  <>
                    <button type="button" onClick={() => { setTargetPlays(Math.max(1, recovery.suggestedTargetPlays)); invalidateConfirm(); }} className="rounded-lg bg-slate-800 hover:bg-slate-700 px-2.5 py-1 text-amber-300">
                      {t(`Adjust target to ${Math.max(1, recovery.suggestedTargetPlays)}`, `Riduci target a ${Math.max(1, recovery.suggestedTargetPlays)}`)}
                    </button>
                    {(() => {
                      const nextEnd = addMinutesToHHMM(endHHMM, recovery.extraWindowMinutesNeeded);
                      return nextEnd ? (
                        <button type="button" onClick={() => { setEndHHMM(nextEnd); invalidateConfirm(); }} className="rounded-lg bg-slate-800 hover:bg-slate-700 px-2.5 py-1 text-emerald-300">
                          {t(`Extend end to ${nextEnd} (+${recovery.extraWindowMinutesNeeded}m)`, `Estendi fine a ${nextEnd} (+${recovery.extraWindowMinutesNeeded}m)`)}
                        </button>
                      ) : <span className="text-rose-300">{t(`Needs +${recovery.extraWindowMinutesNeeded}m (past midnight)`, `Servono +${recovery.extraWindowMinutesNeeded}m (oltre mezzanotte)`)}</span>;
                    })()}
                  </>
                )}
              </div>
            )}
          </div>
        )}
      </div>
    </div>
  );
}
