import { useEffect, useMemo, useState } from 'react';
import { api } from '../api';
import type { StudioProps } from './contracts';
import {
  canExpandRollout,
  clearJournalSafe,
  createRolloutJournal,
  evaluatePilotVerification,
  getEligibleDevices, isTemplateValidUnexpired,
  getUniqueTargetMediaIds,
  hasActiveRolloutDevices,
  journalKey,
  loadJournalSafe,
  saveJournalSafe,
  validateBatchBeforePatch,
  validateRollbackDevice,
  type RolloutDeviceEntry,
  type RolloutJournal,
  type StorageLike,
} from './rolloutLogic';

type PendingAction =
  | { kind: 'pilot' }
  | { kind: 'expand' }
  | { kind: 'rollback'; deviceId: string }
  | { kind: 'clear' };

const getStorage = (): StorageLike | null => {
  try {
    return typeof window !== 'undefined' ? window.localStorage : null;
  } catch {
    return null;
  }
};

const reasonText = (code: string | undefined, it: boolean): string => {
  const map: Record<string, [string, string]> = {
    device_locked: ['Dispositivo bloccato', 'Device locked'],
    device_unapproved: ['Non approvato', 'Not approved'],
    device_missing: ['Dispositivo non trovato', 'Device not found'],
    no_prev_template: ['Senza template precedente', 'No previous template'],
    already_on_target: ['Già sul target', 'Already on target'],
    stale_assignment: ['Assegnazione modificata esternamente', 'Stale assignment changed externally'],
    intervening_assignment: ['Assegnazione cambiata dopo deploy', 'Assignment changed after deploy'],
    intervening_schedule: ['Programmazione in conflitto attiva', 'Conflicting schedule active'],
    missing_evidence: ['Nessuna prova nuova del media target', 'Missing new target media proof'],
    no_unique_target_media: ['Nessun media esclusivo rispetto al precedente', 'No media unique vs previous template'],
    target_template_missing: ['Template target mancante', 'Target template missing'],
    template_missing: ['Template precedente mancante', 'Previous template missing'],
    template_expired: ['Template precedente scaduto', 'Previous template expired'],
    not_assigned_target: ['Non più assegnato al target', 'No longer assigned to target'],
    pilots_not_verified: ['Verifica tutti i pilota prima di espandere', 'Verify all pilots before expanding'],
    no_pending_wave: ['Nessun dispositivo rimanente', 'No remaining wave devices'],
    journal_conflict: ['Registro aggiornato in un’altra scheda', 'Journal updated in another tab'],
    active_journal_exists: ['Esiste già un rollout attivo', 'An active rollout journal exists'],
    not_deployed: ['Pilota non ancora distribuito', 'Pilot not deployed yet'],
  };
  const pair = code ? map[code] : undefined;
  return pair ? (it ? pair[0] : pair[1]) : (code ?? '');
};

export function Rollout({ easy, it, workspace, devices, templates, media, playlists, schedules, refresh }: StudioProps) {
  const t = (ita: string, eng: string) => (it ? ita : eng);
  const [journal, setJournal] = useState<RolloutJournal | null>(() => loadJournalSafe(getStorage(), workspace));
  const [targetId, setTargetId] = useState('');
  const [selectedIds, setSelectedIds] = useState<string[]>([]);
  const [pilotCount, setPilotCount] = useState(1);
  const [customPilots, setCustomPilots] = useState<string[]>([]);
  const [minPlayedMs, setMinPlayedMs] = useState(1);
  const [minProofCount, setMinProofCount] = useState(1);
  const [pendingAction, setPendingAction] = useState<PendingAction | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);

  useEffect(() => {
    setJournal(loadJournalSafe(getStorage(), workspace));
    setTargetId('');
    setSelectedIds([]);
    setCustomPilots([]);
    setPendingAction(null);
    setError(null);
    setNotice(null);
    const key = journalKey(workspace);
    const onStorage = (e: StorageEvent) => {
      if (e.key === key) setJournal(loadJournalSafe(getStorage(), workspace));
    };
    window.addEventListener('storage', onStorage);
    return () => window.removeEventListener('storage', onStorage);
  }, [workspace]);

  const wsTemplates = useMemo(() => templates.filter((tpl) => tpl.workspace_id === workspace), [templates, workspace]);
  const targetTpl = useMemo(() => wsTemplates.find((tpl) => tpl.id === targetId), [wsTemplates, targetId]);
  const { eligible, ineligible } = useMemo(
    () => (targetId ? getEligibleDevices(workspace, targetId, devices, templates, playlists, media, Date.now()) : { eligible: [], ineligible: [] }),
    [workspace, targetId, devices, templates, playlists, media],
  );
  const selectedDevices = useMemo(() => eligible.filter((d) => selectedIds.includes(d.id)), [eligible, selectedIds]);
  const pilotIdSet = useMemo(() => {
    if (!easy && customPilots.length > 0) {
      const valid = customPilots.filter((id) => selectedIds.includes(id));
      if (valid.length > 0) return new Set(valid);
    }
    const clamped = Math.max(1, Math.min(pilotCount, Math.max(1, selectedDevices.length)));
    return new Set(selectedDevices.slice(0, clamped).map((d) => d.id));
  }, [easy, customPilots, pilotCount, selectedDevices, selectedIds]);

  const persist = (next: RolloutJournal, expectedRev: number, force = false): RolloutJournal | null => {
    const res = saveJournalSafe(getStorage(), workspace, next, expectedRev, Date.now(), force);
    if (!res.ok) {
      if (res.conflict) setJournal(res.conflict);
      setError(reasonText(res.reason, it));
      return null;
    }
    setJournal(res.journal);
    return res.journal;
  };

  const fetchFresh = async () => {
    const [freshDevices, freshTemplates, freshPlaylists, freshSchedules] = await Promise.all([
      api.listDevices(),
      api.listTemplates(),
      api.listPlaylists(),
      api.listTemplateSchedules(),
    ]);
    return { freshDevices, freshTemplates, freshPlaylists, freshSchedules };
  };

  const runDeployBatch = async (role: 'pilot' | 'wave') => {
    setBusy(true);
    setError(null);
    setNotice(null);
    try {
      const nowMs = Date.now();
      let current = journal;
      let expectedRev = journal?.revision ?? 0;
      if (!current) {
        if (!targetTpl || selectedDevices.length === 0) throw new Error(t('Seleziona template e dispositivi', 'Select template and devices'));
        current = createRolloutJournal(
          workspace,
          targetTpl,
          selectedDevices,
          pilotIdSet,
          templates,
          schedules,
          { minPlayedMs: easy ? 1 : minPlayedMs, minProofCount: easy ? 1 : minProofCount },
          nowMs,
        );
        expectedRev = 0;
      }
      const targetIds = current.devices
        .filter((d) => d.role === role && (d.status === 'pending' || d.status === 'deploy_failed'))
        .map((d) => d.deviceId);
      if (targetIds.length === 0) throw new Error(t('Nessun dispositivo da aggiornare', 'No devices to patch'));
      const { freshDevices, freshTemplates, freshSchedules } = await fetchFresh();
      const assets=await api.listMedia();
      const latestLists=await api.listPlaylists();
      for(const id of [current.targetTemplateId,...current.devices.map(d=>d.prevTemplateId)]) {
        if(!isTemplateValidUnexpired(id,workspace,freshTemplates,latestLists,assets,Date.now()).valid)
          throw Error(t('Template incompleto o scaduto','Incomplete or expired template'));
      }
      const check = validateBatchBeforePatch(role, current, targetIds, freshDevices, freshTemplates, freshSchedules, Date.now());
      if (!check.ok) {
        setError(check.errors.map((e) => `${e.deviceId}: ${reasonText(e.reason, it)}`).join(' · '));
        return;
      }
      if (role === 'wave') {
        const pilots=current.devices.filter(d=>d.role==='pilot');
        if(!pilots.length) throw Error(t('Manca il pilota','Pilot missing'));
        const lists=await api.listPlaylists();
        for(const pilot of pilots){
          const proof=await api.listProofOfPlay(pilot.deviceId);
          if(!evaluatePilotVerification(pilot,current,freshDevices,freshTemplates,lists,freshSchedules,proof,Date.now()).ok)
            throw Error(t('Verifica nuovamente i piloti','Verify pilots again'));
        }
      }
      const savedInit = persist(current, expectedRev);
      if (!savedInit) return;
      current = savedInit;
      let okCount = 0;
      let failCount = 0;
      for (const devId of targetIds) {
        const deployedAtMs = Date.now();
        try {
          const latest=await api.listDevices();
          const item=current.devices.find(x=>x.deviceId===devId);
          if(!latest.some(d=>d.id===devId && d.workspace_id===workspace && !d.assignment_locked &&
            d.pairing_status==='approved' && d.template_id===item?.prevTemplateId)) throw Error('Assignment changed');
          await api.patchDevice(devId, { template_id: current.targetTemplateId });
          okCount += 1;
          const updated: RolloutJournal = {
            ...current,
            devices: current.devices.map((d) =>
              d.deviceId === devId ? { ...d, status: 'deployed', deployedAtMs, reason: undefined } : d,
            ),
          };
          const saved = persist(updated, current.revision);
          if (!saved) return;
          current = saved;
        } catch (err) {
          failCount += 1;
          const msg = err instanceof Error ? err.message : String(err);
          const updated: RolloutJournal = {
            ...current,
            devices: current.devices.map((d) =>
              d.deviceId === devId ? { ...d, status: 'deploy_failed', reason: msg } : d,
            ),
          };
          const saved = persist(updated, current.revision);
          if (!saved) return;
          current = saved;
        }
      }
      await refresh();
      if (failCount > 0) setError(t(`Completati ${okCount}, falliti ${failCount}`, `Succeeded ${okCount}, failed ${failCount}`));
      else setNotice(t(`Distribuiti ${okCount} dispositivi`, `Deployed ${okCount} devices`));
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setBusy(false);
      setPendingAction(null);
    }
  };

  const runVerifyPilots = async () => {
    if (!journal) return;
    setBusy(true);
    setError(null);
    setNotice(null);
    try {
      const { freshDevices, freshTemplates, freshPlaylists, freshSchedules } = await fetchFresh();
      const pilots = journal.devices.filter((d) => d.role === 'pilot');
      const proofsById = new Map(
        await Promise.all(pilots.map(async (p) => [p.deviceId, await api.listProofOfPlay(p.deviceId)] as const)),
      );
      const nowMs = Date.now();
      const nextDevices: RolloutDeviceEntry[] = journal.devices.map((d) => {
        if (d.role !== 'pilot') return d;
        const res = evaluatePilotVerification(
          d,
          journal,
          freshDevices,
          freshTemplates,
          freshPlaylists,
          freshSchedules,
          proofsById.get(d.deviceId) ?? [],
          nowMs,
        );
        return res.ok
          ? { ...d, status: 'verified', verifiedAtMs: nowMs, evidence: res.evidence, reason: undefined }
          : { ...d, status: d.status === 'verified' ? 'deployed' : d.status, reason: res.reason };
      });
      const saved = persist({ ...journal, devices: nextDevices }, journal.revision);
      if (saved) {
        const verified = saved.devices.filter((d) => d.role === 'pilot' && d.status === 'verified').length;
        setNotice(t(`Pilota verificati: ${verified}/${pilots.length}`, `Pilots verified: ${verified}/${pilots.length}`));
      }
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setBusy(false);
    }
  };

  const runRollback = async (deviceId: string) => {
    if (!journal) return;
    const entry = journal.devices.find((d) => d.deviceId === deviceId);
    if (!entry) return;
    setBusy(true);
    setError(null);
    setNotice(null);
    try {
      const { freshDevices, freshTemplates, freshPlaylists } = await fetchFresh();
      const check = validateRollbackDevice(entry, journal, freshDevices, freshTemplates, freshPlaylists, await api.listMedia(), Date.now());
      if (!check.ok) {
        setError(`${entry.deviceName}: ${reasonText(check.reason, it)}`);
        return;
      }
      await api.patchDevice(deviceId, { template_id: entry.prevTemplateId });
      const saved = persist(
        {
          ...journal,
          devices: journal.devices.map((d) =>
            d.deviceId === deviceId ? { ...d, status: 'rolled_back', rolledBackAtMs: Date.now(), reason: undefined } : d,
          ),
        },
        journal.revision,
      );
      if (saved) setNotice(t(`Rollback completato per ${entry.deviceName}`, `Rolled back ${entry.deviceName}`));
      await refresh();
    } catch (err) {
      const msg = err instanceof Error ? err.message : String(err);
      persist(
        {
          ...journal,
          devices: journal.devices.map((d) => (d.deviceId === deviceId ? { ...d, status: 'rollback_failed', reason: msg } : d)),
        },
        journal.revision,
      );
      setError(msg);
    } finally {
      setBusy(false);
      setPendingAction(null);
    }
  };

  const runClear = () => {
    if (!journal) return;
    const res = clearJournalSafe(getStorage(), workspace, journal.runId, journal.revision);
    if (!res.ok) setError(reasonText(res.reason, it));
    else {
      setJournal(null);
      setNotice(t('Registro rollout chiuso', 'Rollout journal cleared'));
    }
    setPendingAction(null);
  };

  const expandGate = journal ? canExpandRollout(journal) : null;
  const completedCount = journal
    ? journal.devices.filter((d) => d.status === 'verified' || (d.role === 'wave' && d.status === 'deployed')).length
    : 0;
  const progressPct = journal && journal.devices.length > 0 ? Math.round((completedCount / journal.devices.length) * 100) : 0;

  return (
    <div className="space-y-3 rounded-xl border border-slate-800 bg-slate-900 p-4 text-slate-100">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div>
          <h2 className="text-base font-semibold">{t('Distribuzione graduale', 'Phased Rollout')}</h2>
          <p className="text-xs text-slate-400">
            {t('Pilota con verifica Proof-of-Play ed espansione sicura', 'Pilot with Proof-of-Play gate and safe expansion')}
          </p>
        </div>
        {journal && (
          <button
            type="button"
            disabled={busy}
            onClick={() => setPendingAction({ kind: 'clear' })}
            className="rounded-xl border border-slate-700 bg-slate-800 px-3 py-1.5 text-xs text-slate-300 hover:bg-slate-700 disabled:opacity-50"
          >
            {t('Chiudi sessione', 'Clear Session')}
          </button>
        )}
      </div>

      {error && <div className="rounded-xl border border-rose-500/40 bg-rose-950/50 px-3 py-2 text-xs text-rose-200">{error}</div>}
      {notice && <div className="rounded-xl border border-emerald-500/40 bg-emerald-950/40 px-3 py-2 text-xs text-emerald-200">{notice}</div>}

      {pendingAction && (
        <div className="space-y-2 rounded-xl border border-amber-500/50 bg-amber-950/30 p-3 text-xs">
          <p className="font-medium text-amber-200">
            {pendingAction.kind === 'pilot' && t('Confermi il deploy dei dispositivi pilota? Lo stato verrà riverificato prima della scrittura.', 'Confirm pilot deployment? Fresh state will be validated before writing.')}
            {pendingAction.kind === 'expand' && t('Confermi l’espansione ai dispositivi rimanenti?', 'Confirm expansion to remaining wave devices?')}
            {pendingAction.kind === 'rollback' && t('Confermi il rollback al template precedente per questo dispositivo?', 'Confirm rollback to previous template for this device?')}
            {pendingAction.kind === 'clear' &&
              (journal && hasActiveRolloutDevices(journal)
                ? t('Ci sono dispositivi sul target: chiudere il registro rimuove la tracciatura di rollback. Continuare?', 'Devices remain on target: clearing removes rollback tracking. Continue?')
                : t('Confermi la chiusura del registro rollout?', 'Confirm clearing this rollout journal?'))}
          </p>
          <div className="flex gap-2">
            <button
              type="button"
              disabled={busy}
              onClick={() => {
                if (pendingAction.kind === 'pilot') void runDeployBatch('pilot');
                else if (pendingAction.kind === 'expand') void runDeployBatch('wave');
                else if (pendingAction.kind === 'rollback') void runRollback(pendingAction.deviceId);
                else runClear();
              }}
              className="rounded-xl bg-emerald-600 px-3 py-1.5 font-medium text-white hover:bg-emerald-500 disabled:opacity-50"
            >
              {busy ? t('Attendere...', 'Working...') : t('Conferma', 'Confirm')}
            </button>
            <button
              type="button"
              disabled={busy}
              onClick={() => setPendingAction(null)}
              className="rounded-xl bg-slate-800 px-3 py-1.5 text-slate-300 hover:bg-slate-700"
            >
              {t('Annulla', 'Cancel')}
            </button>
          </div>
        </div>
      )}

      {!journal ? (
        <div className="space-y-3">
          <div className="grid gap-3 sm:grid-cols-2">
            <label className="space-y-1 text-xs">
              <span className="text-slate-300">{t('Template target', 'Target template')}</span>
              <select
                value={targetId}
                onChange={(e) => {
                  setTargetId(e.target.value);
                  setSelectedIds([]);
                  setCustomPilots([]);
                }}
                className="w-full rounded-xl border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-slate-100"
              >
                <option value="">{t('Seleziona template...', 'Select template...')}</option>
                {wsTemplates.map((tpl) => (
                  <option key={tpl.id} value={tpl.id}>
                    {tpl.name}
                  </option>
                ))}
              </select>
            </label>
            <label className="space-y-1 text-xs">
              <span className="text-slate-300">{t('Numero pilota', 'Pilot count')}</span>
              <input
                type="number"
                min={1}
                max={Math.max(1, selectedDevices.length)}
                value={pilotCount}
                onChange={(e) => setPilotCount(Math.max(1, Number(e.target.value) || 1))}
                className="w-full rounded-xl border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-slate-100"
              />
            </label>
          </div>

          {!easy && (
            <div className="grid gap-3 rounded-xl border border-slate-800 bg-slate-950/60 p-3 sm:grid-cols-2">
              <label className="space-y-1 text-xs">
                <span className="text-slate-400">{t('Durata minima prova (ms)', 'Min proof duration (ms)')}</span>
                <input
                  type="number"
                  min={1}
                  value={minPlayedMs}
                  onChange={(e) => setMinPlayedMs(Math.max(1, Number(e.target.value) || 1))}
                  className="w-full rounded-xl border border-slate-700 bg-slate-900 px-2.5 py-1.5 text-xs"
                />
              </label>
              <label className="space-y-1 text-xs">
                <span className="text-slate-400">{t('Prove positive minime', 'Min positive proofs')}</span>
                <input
                  type="number"
                  min={1}
                  value={minProofCount}
                  onChange={(e) => setMinProofCount(Math.max(1, Number(e.target.value) || 1))}
                  className="w-full rounded-xl border border-slate-700 bg-slate-900 px-2.5 py-1.5 text-xs"
                />
              </label>
            </div>
          )}

          {targetTpl && (
            <div className="space-y-2">
              <div className="flex items-center justify-between text-xs text-slate-400">
                <span>{t(`Dispositivi idonei (${eligible.length})`, `Eligible devices (${eligible.length})`)}</span>
                {!easy && <span>{t(`Esclusi: ${ineligible.length}`, `Excluded: ${ineligible.length}`)}</span>}
              </div>
              <div className="max-h-56 space-y-1.5 overflow-y-auto">
                {eligible.map((dev) => {
                  const checked = selectedIds.includes(dev.id);
                  const isPilot = checked && pilotIdSet.has(dev.id);
                  const prevTpl = wsTemplates.find((tpl) => tpl.id === dev.template_id);
                  const uniqueCount = getUniqueTargetMediaIds(targetTpl, prevTpl, playlists).size;
                  return (
                    <div key={dev.id} className="flex items-center justify-between gap-2 rounded-xl border border-slate-800 bg-slate-950/70 px-3 py-2 text-xs">
                      <label className="flex flex-1 cursor-pointer items-center gap-2">
                        <input
                          type="checkbox"
                          checked={checked}
                          onChange={() =>
                            setSelectedIds((prev) => (prev.includes(dev.id) ? prev.filter((x) => x !== dev.id) : [...prev, dev.id]))
                          }
                          className="rounded border-slate-600 bg-slate-900 text-emerald-500"
                        />
                        <span className="font-medium text-slate-100">{dev.name}</span>
                        <span className="text-slate-400">({prevTpl?.name ?? dev.template_id})</span>
                      </label>
                      <div className="flex items-center gap-2">
                        {!easy && (
                          <span className={uniqueCount > 0 ? 'text-emerald-400' : 'text-amber-400'}>
                            {t(`${uniqueCount} media nuovi`, `${uniqueCount} unique media`)}
                          </span>
                        )}
                        {checked && (
                          <button
                            type="button"
                            disabled={easy}
                            onClick={() =>
                              setCustomPilots((prev) => {
                                const base = prev.length > 0 ? prev : [...pilotIdSet];
                                return base.includes(dev.id) ? base.filter((x) => x !== dev.id) : [...base, dev.id];
                              })
                            }
                            className={`rounded-lg px-2 py-0.5 text-[11px] ${isPilot ? 'bg-emerald-500/20 text-emerald-300' : 'bg-slate-800 text-slate-400'}`}
                          >
                            {isPilot ? t('Pilota', 'Pilot') : t('Onda', 'Wave')}
                          </button>
                        )}
                      </div>
                    </div>
                  );
                })}
                {eligible.length === 0 && (
                  <p className="rounded-xl border border-slate-800 bg-slate-950/50 p-3 text-xs text-slate-400">
                    {t('Nessun dispositivo approvato, sbloccato e con template precedente valido.', 'No approved unlocked devices with a valid previous template.')}
                  </p>
                )}
              </div>
              <button
                type="button"
                disabled={busy || selectedDevices.length === 0}
                onClick={() => setPendingAction({ kind: 'pilot' })}
                className="w-full rounded-xl bg-emerald-600 px-4 py-2 text-sm font-medium text-white hover:bg-emerald-500 disabled:opacity-40"
              >
                {t(`Avvia pilota (${pilotIdSet.size}/${selectedDevices.length})`, `Deploy Pilot (${pilotIdSet.size}/${selectedDevices.length})`)}
              </button>
            </div>
          )}
        </div>
      ) : (
        <div className="space-y-3">
          <div className="rounded-xl border border-slate-800 bg-slate-950/70 p-3 text-xs">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <span className="font-medium text-slate-200">
                {t('Target', 'Target')}: {journal.targetTemplateName}
              </span>
              <span className="text-slate-400">
                {t(`Avanzamento ${progressPct}%`, `Progress ${progressPct}%`)} · rev {journal.revision}
              </span>
            </div>
            <div className="mt-2 h-2 overflow-hidden rounded-full bg-slate-800">
              <div className="h-full bg-emerald-500 transition-all" style={{ width: `${progressPct}%` }} />
            </div>
          </div>

          <div className="flex flex-wrap gap-2">
            {journal.devices.some((d) => d.role === 'pilot' && (d.status === 'pending' || d.status === 'deploy_failed')) && (
              <button
                type="button"
                disabled={busy}
                onClick={() => setPendingAction({ kind: 'pilot' })}
                className="rounded-xl bg-emerald-600 px-3 py-1.5 text-xs font-medium text-white hover:bg-emerald-500 disabled:opacity-50"
              >
                {t('Riprova pilota', 'Retry Pilots')}
              </button>
            )}
            <button
              type="button"
              disabled={busy}
              onClick={() => void runVerifyPilots()}
              className="rounded-xl border border-emerald-500/40 bg-emerald-950/40 px-3 py-1.5 text-xs font-medium text-emerald-200 hover:bg-emerald-900/50 disabled:opacity-50"
            >
              {t('Verifica pilota (PoP)', 'Verify Pilots (PoP)')}
            </button>
            <button
              type="button"
              disabled={busy || !expandGate?.allowed}
              onClick={() => setPendingAction({ kind: 'expand' })}
              className="rounded-xl bg-emerald-600 px-3 py-1.5 text-xs font-medium text-white hover:bg-emerald-500 disabled:opacity-40"
            >
              {t(`Espandi onda (${expandGate?.pendingWave ?? 0})`, `Expand Wave (${expandGate?.pendingWave ?? 0})`)}
            </button>
          </div>
          {expandGate && !expandGate.allowed && expandGate.pendingWave > 0 && (
            <p className="text-xs text-amber-300">{reasonText(expandGate.reason, it)}</p>
          )}

          <div className="space-y-1.5">
            {journal.devices.map((d) => {
              const canRollback = d.status === 'deployed' || d.status === 'verified' || d.status === 'rollback_failed';
              return (
                <div key={d.deviceId} className="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-slate-800 bg-slate-950/70 px-3 py-2 text-xs">
                  <div className="space-y-0.5">
                    <div className="flex items-center gap-2">
                      <span className="font-medium text-slate-100">{d.deviceName}</span>
                      <span className="rounded bg-slate-800 px-1.5 py-0.5 text-[10px] uppercase text-slate-300">{d.role}</span>
                      <span className={`rounded px-1.5 py-0.5 text-[10px] ${d.status === 'verified' ? 'bg-emerald-500/20 text-emerald-300' : d.status.includes('failed') ? 'bg-rose-500/20 text-rose-300' : 'bg-slate-800 text-slate-300'}`}>
                        {d.status}
                      </span>
                    </div>
                    <div className="text-[11px] text-slate-400">
                      {t('Precedente', 'Previous')}: {d.prevTemplateName}
                      {d.evidence && ` · PoP ${d.evidence.count}× ${d.evidence.latestFilename} (${d.evidence.totalPlayedMs}ms)`}
                      {d.reason && ` · ${reasonText(d.reason, it)}`}
                    </div>
                  </div>
                  {canRollback && (
                    <button
                      type="button"
                      disabled={busy}
                      onClick={() => setPendingAction({ kind: 'rollback', deviceId: d.deviceId })}
                      className="rounded-xl border border-amber-500/40 bg-amber-950/40 px-2.5 py-1 text-xs text-amber-200 hover:bg-amber-900/50 disabled:opacity-50"
                    >
                      {t('Rollback', 'Rollback')}
                    </button>
                  )}
                </div>
              );
            })}
          </div>
        </div>
      )}
    </div>
  );
}
