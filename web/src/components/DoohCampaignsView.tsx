import React, { useEffect, useState } from 'react';
import {
  BarChart3,
  Download,
  Layers,
  Megaphone,
  Play,
  Plus,
  Radio,
  Trash2,
} from 'lucide-react';
import { api } from '../api';
import { useI18n } from '../i18n';
import type {
  CampaignSoV,
  DOOHBackfillSource,
  DOOHCompileResponse,
  DOOHReportResponse,
  MediaAsset,
  Playlist,
} from '../types';

interface DoohCampaignsViewProps {
  media: MediaAsset[];
  playlists: Playlist[];
  onNotify: (msg: string) => void;
  onRefresh: () => Promise<void>;
}

export const DoohCampaignsView: React.FC<DoohCampaignsViewProps> = ({
  media,
  playlists,
  onNotify,
  onRefresh,
}) => {
  const { t } = useI18n();
  const [campaigns, setCampaigns] = useState<CampaignSoV[]>([]);
  const [backfillSources, setBackfillSources] = useState<DOOHBackfillSource[]>([]);
  const [reports, setReports] = useState<DOOHReportResponse | null>(null);
  const [compiled, setCompiled] = useState<DOOHCompileResponse | null>(null);

  // Campaign creation/edit form
  const [editingCampId, setEditingCampId] = useState<string | null>(null);
  const [campName, setCampName] = useState('');
  const [advertiserId, setAdvertiserId] = useState('');
  const [advertiserName, setAdvertiserName] = useState('');
  const [category, setCategory] = useState('');
  const [sharePercent, setSharePercent] = useState(25);
  const [slotDurationMs, setSlotDurationMs] = useState(10000);
  const [campStartDate, setCampStartDate] = useState('');
  const [campEndDate, setCampEndDate] = useState('');
  const [targetTagExpr, setTargetTagExpr] = useState('');
  const [maxImpressionsTotal, setMaxImpressionsTotal] = useState(0);
  const [maxImpressionsDaily, setMaxImpressionsDaily] = useState(0);
  const [cpmRate, setCpmRate] = useState(0);
  const [budgetCap, setBudgetCap] = useState(0);
  const [selectedMediaIds, setSelectedMediaIds] = useState<string[]>([]);
  const [creatingCamp, setCreatingCamp] = useState(false);

  // Loop compiler state
  const [editorialPlaylistId, setEditorialPlaylistId] = useState('');
  const [savePlaylistId, setSavePlaylistId] = useState('');
  const [totalSlots, setTotalSlots] = useState(20);
  const [compileDeviceTags, setCompileDeviceTags] = useState('');
  const [compiling, setCompiling] = useState(false);

  // Reports filters
  const [reportFromUtc, setReportFromUtc] = useState('');
  const [reportToUtc, setReportToUtc] = useState('');
  const [reportCampaignId, setReportCampaignId] = useState('');
  const [reportDeviceTag, setReportDeviceTag] = useState('');

  // Backfill creation/edit form
  const [editingBfId, setEditingBfId] = useState<string | null>(null);
  const [bfName, setBfName] = useState('');
  const [bfProtocol, setBfProtocol] = useState<'vast' | 'openrtb'>('vast');
  const [bfUrl, setBfUrl] = useState('');
  const [bfPublisherId, setBfPublisherId] = useState('');
  const [bfMinCpm, setBfMinCpm] = useState(2.5);
  const [bfTimeoutMs, setBfTimeoutMs] = useState(4000);
  const [fetchingBfId, setFetchingBfId] = useState<string | null>(null);

  const buildReportFilters = () => ({
    ...(reportFromUtc.trim() ? { from_utc: reportFromUtc.trim() } : {}),
    ...(reportToUtc.trim() ? { to_utc: reportToUtc.trim() } : {}),
    ...(reportCampaignId ? { campaign_id: reportCampaignId } : {}),
    ...(reportDeviceTag.trim() ? { device_tag: reportDeviceTag.trim() } : {}),
  });

  const loadReports = async (opts = buildReportFilters()) => {
    const rep = await api.getDoohReports(Object.keys(opts).length > 0 ? opts : undefined);
    setReports(rep || null);
  };

  const loadAll = async () => {
    try {
      const [cList, bList, rep] = await Promise.all([
        api.listDoohCampaigns(),
        api.listDoohBackfill(),
        api.getDoohReports(),
      ]);
      setCampaigns(cList || []);
      setBackfillSources(bList || []);
      setReports(rep || null);
    } catch (err) {
      onNotify(err instanceof Error ? err.message : 'Errore caricamento dati DOOH');
    }
  };

  useEffect(() => {
    void loadAll();
  }, []);

  const totalShareAllocated = campaigns
    .filter((c) => c.enabled)
    .reduce((acc, c) => acc + c.share_percent, 0);

  const resetCampForm = () => {
    setEditingCampId(null);
    setCampName('');
    setAdvertiserId('');
    setAdvertiserName('');
    setCategory('');
    setCampStartDate('');
    setCampEndDate('');
    setTargetTagExpr('');
    setMaxImpressionsTotal(0);
    setMaxImpressionsDaily(0);
    setCpmRate(0);
    setBudgetCap(0);
    setSelectedMediaIds([]);
  };

  const handleSaveCampaign = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!campName.trim() || !advertiserId.trim()) return;
    setCreatingCamp(true);
    try {
      const payload = {
        name: campName.trim(),
        advertiser_id: advertiserId.trim(),
        advertiser_name: advertiserName.trim() || undefined,
        category: category.trim() || undefined,
        share_percent: Number(sharePercent) || 0,
        slot_duration_ms: Number(slotDurationMs) || 10000,
        start_date: campStartDate.trim() || undefined,
        end_date: campEndDate.trim() || undefined,
        target_tag_expr: targetTagExpr.trim() || undefined,
        max_impressions_total: Number(maxImpressionsTotal) > 0 ? Number(maxImpressionsTotal) : 0,
        max_impressions_daily: Number(maxImpressionsDaily) > 0 ? Number(maxImpressionsDaily) : 0,
        cpm_rate: Number(cpmRate) > 0 ? Number(cpmRate) : 0,
        budget_cap: Number(budgetCap) > 0 ? Number(budgetCap) : 0,
        media_ids: selectedMediaIds,
        enabled: editingCampId ? (campaigns.find((c) => c.id === editingCampId)?.enabled ?? true) : true,
      };
      if (editingCampId) {
        await api.updateDoohCampaign(editingCampId, payload);
        onNotify('Campagna DOOH Share-of-Voice aggiornata');
      } else {
        await api.createDoohCampaign(payload);
        onNotify('Campagna DOOH Share-of-Voice creata');
      }
      resetCampForm();
      await loadAll();
    } catch (err) {
      onNotify(err instanceof Error ? err.message : 'Salvataggio campagna fallito');
    } finally {
      setCreatingCamp(false);
    }
  };

  const handleCompileLoop = async () => {
    setCompiling(true);
    try {
      const parsedDeviceTags = compileDeviceTags
        .split(',')
        .map((s) => s.trim())
        .filter(Boolean);
      const res = await api.compileDoohLoop({
        ...(editorialPlaylistId ? { editorial_playlist_id: editorialPlaylistId } : {}),
        ...(savePlaylistId ? { save_to_playlist_id: savePlaylistId } : {}),
        total_slots: Number(totalSlots) || 20,
        ...(parsedDeviceTags.length > 0 ? { device_tags: parsedDeviceTags } : {}),
      });
      setCompiled(res);
      if (res.saved_playlist_id) {
        await onRefresh();
      }
      onNotify(
        `Loop SoV compilato (${res.items.length} slot, violazioni adiacenza: ${res.report.adjacency_violations})`
      );
    } catch (err) {
      onNotify(err instanceof Error ? err.message : 'Compilazione SoV fallita');
    } finally {
      setCompiling(false);
    }
  };

  const handleSaveBackfill = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!bfUrl.trim()) return;
    try {
      const payload = {
        name: bfName.trim() || bfUrl.trim(),
        protocol: bfProtocol,
        endpoint_url: bfUrl.trim(),
        publisher_id: bfPublisherId.trim() || undefined,
        min_cpm: Number(bfMinCpm) || 0,
        timeout_ms: Number(bfTimeoutMs) || 4000,
        enabled: editingBfId ? (backfillSources.find((b) => b.id === editingBfId)?.enabled ?? true) : true,
      };
      if (editingBfId) {
        await api.updateDoohBackfill(editingBfId, payload);
        onNotify('Sorgente Programmatic Backfill aggiornata');
      } else {
        await api.createDoohBackfill(payload);
        onNotify('Sorgente Programmatic Backfill aggiunta');
      }
      setEditingBfId(null);
      setBfName('');
      setBfUrl('');
      setBfPublisherId('');
      setBfTimeoutMs(4000);
      await loadAll();
    } catch (err) {
      onNotify(err instanceof Error ? err.message : 'Salvataggio backfill fallito');
    }
  };

  return (
    <div className="space-y-6">
      <div>
        <h2 className="text-lg font-semibold text-white flex items-center gap-2">
          <Megaphone className="w-5 h-5 text-amber-400" />
          DOOH Share-of-Voice (SoV) &amp; Programmatic Backfill
        </h2>
        <p className="text-xs text-slate-300 mt-1">
          Alloca quote deterministiche per inserzionista con separazione competitiva automatica, compila loop playlist, monitora il Proof-of-Play e integra SSP VAST / OpenRTB per gli slot invenduti.
        </p>
      </div>

      {/* 1. Share-of-Voice Budget & Campaigns */}
      <div className="grid grid-cols-1 lg:grid-cols-2 gap-5">
        <form
          onSubmit={handleSaveCampaign}
          className="rounded-2xl border border-slate-800 bg-[var(--ws-panel)] p-5 space-y-3 text-xs"
        >
          <div className="flex items-center justify-between gap-2">
            <div className="text-sm font-semibold text-white flex items-center gap-2">
              <Plus className="w-4 h-4 text-emerald-400" />
              {editingCampId ? 'Modifica Campagna Share-of-Voice' : 'Nuova Campagna Share-of-Voice'}
            </div>
            {editingCampId && (
              <button
                type="button"
                onClick={resetCampForm}
                className="rounded-lg border border-slate-700 px-2.5 py-1 font-semibold text-slate-300"
              >
                Annulla
              </button>
            )}
          </div>

          <div className="grid grid-cols-1 sm:grid-cols-2 gap-2.5">
            <label className="block text-slate-200">
              Nome Campagna
              <input
                aria-label="Nome Campagna SoV"
                type="text"
                required
                value={campName}
                onChange={(e) => setCampName(e.target.value)}
                placeholder="es. Promo Beverage Estate"
                className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-white"
              />
            </label>
            <label className="block text-slate-200">
              ID Inserzionista
              <input
                aria-label="ID Inserzionista"
                type="text"
                required
                value={advertiserId}
                onChange={(e) => setAdvertiserId(e.target.value)}
                placeholder="adv-acme"
                className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-white font-mono"
              />
            </label>
            <label className="block text-slate-200">
              Nome Inserzionista
              <input
                aria-label="Nome Inserzionista"
                type="text"
                value={advertiserName}
                onChange={(e) => setAdvertiserName(e.target.value)}
                placeholder="ACME Spa"
                className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-white"
              />
            </label>
            <label className="block text-slate-200">
              Categoria Competitor
              <input
                aria-label="Categoria Competitor"
                type="text"
                value={category}
                onChange={(e) => setCategory(e.target.value)}
                placeholder="es. beverage / retail / telco"
                className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-white"
              />
            </label>
            <label className="block text-slate-200">
              Quota Share (%)
              <input
                aria-label="Quota Share Percentuale"
                type="number"
                min={1}
                max={100}
                value={sharePercent}
                onChange={(e) => setSharePercent(Number(e.target.value))}
                className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-white font-mono"
              />
            </label>
            <label className="block text-slate-200">
              Durata Slot (ms)
              <input
                aria-label="Durata Slot ms"
                type="number"
                min={1000}
                step={1000}
                value={slotDurationMs}
                onChange={(e) => setSlotDurationMs(Number(e.target.value))}
                className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-white font-mono"
              />
            </label>
            <label className="block text-slate-200">
              Data Inizio (opzionale)
              <input
                aria-label="Data Inizio Campagna"
                type="date"
                value={campStartDate}
                onChange={(e) => setCampStartDate(e.target.value)}
                className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-white font-mono"
              />
            </label>
            <label className="block text-slate-200">
              Data Fine (opzionale)
              <input
                aria-label="Data Fine Campagna"
                type="date"
                value={campEndDate}
                onChange={(e) => setCampEndDate(e.target.value)}
                className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-white font-mono"
              />
            </label>
          </div>

          <div className="grid grid-cols-2 sm:grid-cols-4 gap-2">
            <label className="block text-slate-200">
              {t('dooh.maxImpressionsTotal')}
              <input
                aria-label="Max Impression Totali"
                type="number"
                min={0}
                value={maxImpressionsTotal}
                onChange={(e) => setMaxImpressionsTotal(Number(e.target.value))}
                className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-white font-mono"
              />
            </label>
            <label className="block text-slate-200">
              {t('dooh.maxImpressionsDaily')}
              <input
                aria-label="Max Impression Giornaliere"
                type="number"
                min={0}
                value={maxImpressionsDaily}
                onChange={(e) => setMaxImpressionsDaily(Number(e.target.value))}
                className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-white font-mono"
              />
            </label>
            <label className="block text-slate-200">
              {t('dooh.cpmRate')}
              <input
                aria-label="CPM Rate"
                type="number"
                min={0}
                step={0.1}
                value={cpmRate}
                onChange={(e) => setCpmRate(Number(e.target.value))}
                className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-white font-mono"
              />
            </label>
            <label className="block text-slate-200">
              {t('dooh.budgetCap')}
              <input
                aria-label="Budget Cap"
                type="number"
                min={0}
                step={1}
                value={budgetCap}
                onChange={(e) => setBudgetCap(Number(e.target.value))}
                className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-white font-mono"
              />
            </label>
          </div>

          <label className="block text-slate-200">
            Target Tag Expression (opzionale)
            <input
              aria-label="Target Tag Expression"
              type="text"
              value={targetTagExpr}
              onChange={(e) => setTargetTagExpr(e.target.value)}
              placeholder="location:milano AND floor:1"
              className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-white font-mono"
            />
          </label>

          <div className="space-y-1">
            <span className="text-slate-200 font-medium">Creatività Media Associate</span>
            {media.length === 0 ? (
              <div className="text-slate-300">Carica prima almeno un media nella Libreria Media.</div>
            ) : (
              <div className="max-h-28 overflow-y-auto rounded-lg border border-slate-800 bg-slate-950 p-2 space-y-1">
                {media.map((m) => {
                  const checked = selectedMediaIds.includes(m.id);
                  return (
                    <label
                      key={m.id}
                      className="flex items-center gap-2 text-slate-200 cursor-pointer"
                    >
                      <input
                        type="checkbox"
                        checked={checked}
                        onChange={(e) => {
                          if (e.target.checked) {
                            setSelectedMediaIds((prev) => [...prev, m.id]);
                          } else {
                            setSelectedMediaIds((prev) => prev.filter((id) => id !== m.id));
                          }
                        }}
                        className="accent-amber-500"
                      />
                      <span className="truncate">{m.filename}</span>
                    </label>
                  );
                })}
              </div>
            )}
          </div>

          <button
            type="submit"
            disabled={creatingCamp || !campName.trim() || !advertiserId.trim()}
            className="rounded-lg bg-amber-600 hover:bg-amber-500 disabled:opacity-50 px-4 py-2 font-semibold text-white"
          >
            {creatingCamp ? 'Salvataggio...' : editingCampId ? 'Aggiorna Campagna SoV' : 'Salva Campagna SoV'}
          </button>
        </form>

        <div className="rounded-2xl border border-slate-800 bg-[var(--ws-panel)] p-5 space-y-3 text-xs">
          <div className="flex items-center justify-between">
            <span className="text-sm font-semibold text-white">
              Campagne Attive ({campaigns.length})
            </span>
            <span
              className={`rounded-full px-2.5 py-0.5 font-mono font-semibold ${
                totalShareAllocated > 100
                  ? 'bg-rose-500/20 text-rose-300 border border-rose-500/40'
                  : 'bg-emerald-500/20 text-emerald-300 border border-emerald-500/40'
              }`}
            >
              Allocato: {totalShareAllocated}% / 100%
            </span>
          </div>

          <div className="w-full h-2 rounded-full bg-slate-900 overflow-hidden">
            <div
              className={`h-full transition-all ${
                totalShareAllocated > 100 ? 'bg-rose-500' : 'bg-amber-500'
              }`}
              style={{ width: `${Math.min(100, totalShareAllocated)}%` }}
            />
          </div>

          {campaigns.length === 0 ? (
            <div className="text-slate-300">Nessuna campagna DOOH configurata.</div>
          ) : (
            <div className="space-y-2 max-h-72 overflow-y-auto">
              {campaigns.map((c) => (
                <div
                  key={c.id}
                  className="flex items-center justify-between gap-2 rounded-xl border border-slate-800 bg-[var(--ws-recessed)] p-3"
                >
                  <div className="space-y-0.5 min-w-0">
                    <div className="flex flex-wrap items-center gap-2">
                      <span className="font-semibold text-white">{c.name}</span>
                      <span className="rounded bg-amber-500/20 border border-amber-500/40 px-1.5 py-0.5 font-mono text-[10px] font-semibold text-amber-200">
                        {c.share_percent}% SoV
                      </span>
                      {c.category && (
                        <span className="rounded bg-slate-800 px-1.5 py-0.5 text-[10px] text-slate-200">
                          Cat: {c.category}
                        </span>
                      )}
                    </div>
                    <div className="text-[11px] text-slate-300">
                      Inserzionista: {c.advertiser_name || c.advertiser_id} • {c.media_ids.length} creatività
                    </div>
                  </div>
                  <div className="flex items-center gap-1.5 shrink-0">
                    <button
                      type="button"
                      aria-label={`${c.enabled ? 'Disabilita' : 'Abilita'} campagna ${c.name}`}
                      onClick={async () => {
                        await api.updateDoohCampaign(c.id, { enabled: !c.enabled });
                        await loadAll();
                        onNotify(`Campagna ${c.name} ${c.enabled ? 'disabilitata' : 'abilitata'}`);
                      }}
                      className={`rounded-lg border px-2 py-1 text-[11px] font-semibold ${
                        c.enabled
                          ? 'border-amber-500/40 bg-amber-500/10 hover:bg-amber-500/20 text-amber-200'
                          : 'border-emerald-500/40 bg-emerald-500/10 hover:bg-emerald-500/20 text-emerald-200'
                      }`}
                    >
                      {c.enabled ? 'Disabilita' : 'Abilita'}
                    </button>
                    <button
                      type="button"
                      aria-label={`Modifica campagna ${c.name}`}
                      onClick={() => {
                        setEditingCampId(c.id);
                        setCampName(c.name);
                        setAdvertiserId(c.advertiser_id);
                        setAdvertiserName(c.advertiser_name || '');
                        setCategory(c.category || '');
                        setSharePercent(c.share_percent);
                        setSlotDurationMs(c.slot_duration_ms || 10000);
                        setCampStartDate((c.start_date || '').slice(0, 10));
                        setCampEndDate((c.end_date || '').slice(0, 10));
                        setTargetTagExpr(c.target_tag_expr || '');
                        setMaxImpressionsTotal(c.max_impressions_total || 0);
                        setMaxImpressionsDaily(c.max_impressions_daily || 0);
                        setCpmRate(c.cpm_rate || 0);
                        setBudgetCap(c.budget_cap || 0);
                        setSelectedMediaIds(c.media_ids || []);
                      }}
                      className="rounded-lg border border-sky-500/40 bg-sky-500/10 hover:bg-sky-500/20 px-2 py-1 text-[11px] font-semibold text-sky-200"
                    >
                      Modifica
                    </button>
                    <button
                      type="button"
                      aria-label={`Elimina campagna ${c.name}`}
                      onClick={async () => {
                        await api.deleteDoohCampaign(c.id);
                        await loadAll();
                        onNotify(`Campagna ${c.name} rimossa`);
                      }}
                      className="rounded-lg border border-rose-500/40 bg-rose-500/10 hover:bg-rose-500/20 p-1.5 text-rose-300"
                    >
                      <Trash2 className="w-3.5 h-3.5" />
                    </button>
                  </div>
                </div>
              ))}
            </div>
          )}
        </div>
      </div>

      {/* 2. Deterministic Loop Compiler & Proof-of-Play Reports */}
      <div className="rounded-2xl border border-slate-800 bg-[var(--ws-panel)] p-5 space-y-4 text-xs">
        <div className="text-sm font-semibold text-white flex items-center gap-2">
          <Layers className="w-4 h-4 text-indigo-400" />
          Compilatore Loop SoV Deterministico
        </div>

        <div className="grid grid-cols-1 md:grid-cols-5 gap-3 items-end">
          <label className="block text-slate-200">
            Playlist Editoriale / Backfill
            <select
              aria-label="Playlist Editoriale Backfill"
              value={editorialPlaylistId}
              onChange={(e) => setEditorialPlaylistId(e.target.value)}
              className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-2 text-white"
            >
              <option value="">-- Nessuna (solo backfill vuoto) --</option>
              {playlists.map((pl) => (
                <option key={pl.id} value={pl.id}>
                  {pl.name}
                </option>
              ))}
            </select>
          </label>

          <label className="block text-slate-200">
            Salva Loop su Playlist
            <select
              aria-label="Salva Loop su Playlist"
              value={savePlaylistId}
              onChange={(e) => setSavePlaylistId(e.target.value)}
              className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-2 text-white"
            >
              <option value="">-- Solo Anteprima --</option>
              {playlists.map((pl) => (
                <option key={pl.id} value={pl.id}>
                  {pl.name}
                </option>
              ))}
            </select>
          </label>

          <label className="block text-slate-200">
            Slot Totali Loop
            <input
              aria-label="Slot Totali Loop"
              type="number"
              min={4}
              max={200}
              value={totalSlots}
              onChange={(e) => setTotalSlots(Number(e.target.value))}
              className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-2 text-white font-mono"
            />
          </label>

          <label className="block text-slate-200">
            Device Tags (CSV)
            <input
              aria-label="Device Tags Compilatore Loop"
              type="text"
              value={compileDeviceTags}
              onChange={(e) => setCompileDeviceTags(e.target.value)}
              placeholder="lobby,outdoor,milan"
              className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-2 text-white font-mono"
            />
          </label>

          <button
            type="button"
            disabled={compiling}
            onClick={() => void handleCompileLoop()}
            className="inline-flex items-center justify-center gap-2 rounded-lg bg-indigo-600 hover:bg-indigo-500 disabled:opacity-50 px-4 py-2 font-semibold text-white"
          >
            <Play className="w-3.5 h-3.5" />
            {compiling ? 'Compilazione...' : 'Compila Loop SoV'}
          </button>
        </div>

        {compiled && (
          <div className="rounded-xl border border-indigo-500/35 bg-[var(--ws-recessed)] p-3.5 space-y-2">
            <div className="flex flex-wrap items-center gap-4 text-slate-200 font-semibold">
              <span>Slot Compilati: {compiled.items.length}</span>
              <span>Slot Editoriali: {compiled.report.editorial_slots}</span>
              <span>Backfill Vuoti: {compiled.report.unfilled_backfill_slots}</span>
              <span>Violazioni Adiacenza Competitor: {compiled.report.adjacency_violations}</span>
            </div>
            <div className="flex flex-wrap gap-1.5">
              {compiled.report.campaigns.map((rc) => (
                <span
                  key={rc.campaign_id}
                  className="rounded border border-slate-700 bg-slate-950 px-2 py-1 font-mono text-[11px] text-slate-200"
                >
                  {rc.campaign_name}: {rc.allocated_slots} slot ({rc.actual_percent.toFixed(1)}% vs{' '}
                  {rc.target_percent}%)
                </span>
              ))}
            </div>
          </div>
        )}

        <div className="pt-3 border-t border-slate-800 space-y-2">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div className="text-sm font-semibold text-white flex items-center gap-2">
              <BarChart3 className="w-4 h-4 text-emerald-400" />
              Report Proof-of-Play Inserzionisti
              {reports && (
                <span className="font-mono text-xs text-emerald-300">
                  ({reports.total_impressions} passaggi totali
                  {reports.total_estimated_revenue != null
                    ? ` • €${reports.total_estimated_revenue.toFixed(2)}`
                    : ''}
                  )
                </span>
              )}
            </div>
            <div className="flex items-center gap-2">
              {(['csv', 'pdf'] as const).map((fmt) => (
                <button
                  key={fmt}
                  type="button"
                  onClick={async () => {
                    if (!api.exportDoohReport) return;
                    try {
                      const hasExtraFilters = Boolean(
                        reportFromUtc.trim() ||
                          reportToUtc.trim() ||
                          reportCampaignId ||
                          reportDeviceTag.trim()
                      );
                      const blob = hasExtraFilters
                        ? await api.exportDoohReport(
                            fmt,
                            reportFromUtc.trim() || undefined,
                            reportToUtc.trim() || undefined,
                            reportCampaignId || undefined,
                            reportDeviceTag.trim() || undefined
                          )
                        : await api.exportDoohReport(fmt);
                      try {
                        const url = URL.createObjectURL(blob);
                        const a = document.createElement('a');
                        a.href = url;
                        a.download = `dooh-sov-report.${fmt}`;
                        a.click();
                        URL.revokeObjectURL(url);
                      } catch {
                        // Safe in jsdom tests
                      }
                      onNotify(`Report DOOH ${fmt.toUpperCase()} esportato`);
                    } catch (err) {
                      onNotify(err instanceof Error ? err.message : `Export ${fmt.toUpperCase()} fallito`);
                    }
                  }}
                  className="inline-flex items-center gap-1 rounded-lg border border-slate-700 bg-slate-900 hover:border-emerald-500 px-2.5 py-1 text-[11px] font-semibold text-slate-200"
                >
                  <Download className="w-3.5 h-3.5 text-emerald-400" />
                  Esporta {fmt.toUpperCase()}
                </button>
              ))}
            </div>
          </div>
          <div className="grid grid-cols-1 sm:grid-cols-5 gap-2 items-end pb-2">
            <label className="block text-slate-300">
              Da (UTC ISO)
              <input
                aria-label="Report Da UTC"
                type="text"
                value={reportFromUtc}
                onChange={(e) => setReportFromUtc(e.target.value)}
                placeholder="2026-01-01T00:00:00Z"
                className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-950 px-2 py-1.5 text-white font-mono"
              />
            </label>
            <label className="block text-slate-300">
              A (UTC ISO)
              <input
                aria-label="Report A UTC"
                type="text"
                value={reportToUtc}
                onChange={(e) => setReportToUtc(e.target.value)}
                placeholder="2026-12-31T23:59:59Z"
                className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-950 px-2 py-1.5 text-white font-mono"
              />
            </label>
            <label className="block text-slate-300">
              Campagna
              <select
                aria-label="Filtro Campagna Report"
                value={reportCampaignId}
                onChange={(e) => setReportCampaignId(e.target.value)}
                className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-950 px-2 py-1.5 text-white"
              >
                <option value="">Tutte</option>
                {campaigns.map((c) => (
                  <option key={c.id} value={c.id}>
                    {c.name}
                  </option>
                ))}
              </select>
            </label>
            <label className="block text-slate-300">
              Device Tag
              <input
                aria-label="Filtro Device Tag Report"
                type="text"
                value={reportDeviceTag}
                onChange={(e) => setReportDeviceTag(e.target.value)}
                placeholder="es. lobby"
                className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-950 px-2 py-1.5 text-white font-mono"
              />
            </label>
            <button
              type="button"
              onClick={() => void loadReports()}
              className="rounded-lg border border-emerald-500/40 bg-emerald-500/15 hover:bg-emerald-500/25 px-3 py-1.5 font-semibold text-emerald-200"
            >
              Applica Filtri Report
            </button>
          </div>
          {!reports || reports.campaigns.length === 0 ? (
            <div className="text-slate-300">Nessuna statistica Proof-of-Play disponibile.</div>
          ) : (
            <div className="overflow-x-auto">
              <table className="w-full text-left border-collapse text-xs">
                <thead>
                  <tr className="border-b border-slate-800 text-slate-300">
                    <th className="py-2 pr-3">Campagna</th>
                    <th className="py-2 pr-3">Inserzionista</th>
                    <th className="py-2 pr-3">Categoria</th>
                    <th className="py-2 pr-3">Target %</th>
                    <th className="py-2 pr-3">Passaggi PoP</th>
                    <th className="py-2 pr-3">Pacing %</th>
                    <th className="py-2 pr-3">CPM / Cap</th>
                    <th className="py-2 pr-3">Ricavo Stima</th>
                    <th className="py-2 pr-3">Dispositivi</th>
                    <th className="py-2">Durata Media</th>
                  </tr>
                </thead>
                <tbody>
                  {reports.campaigns.map((r) => (
                    <tr key={r.campaign_id} className="border-b border-slate-800/60 text-slate-200">
                      <td className="py-2 pr-3 font-medium text-white">{r.campaign_name}</td>
                      <td className="py-2 pr-3">{r.advertiser_name || r.advertiser_id}</td>
                      <td className="py-2 pr-3">{r.category || '—'}</td>
                      <td className="py-2 pr-3 font-mono">{r.share_percent}%</td>
                      <td className="py-2 pr-3 font-mono">{r.impressions}</td>
                      <td className="py-2 pr-3 font-mono">
                        {r.pacing_pct != null ? `${r.pacing_pct.toFixed(1)}%` : '—'}
                      </td>
                      <td className="py-2 pr-3 font-mono">
                        {r.cpm_rate ? `€${r.cpm_rate.toFixed(2)}` : '—'}
                        {r.max_impressions_total ? ` / ${r.max_impressions_total}` : ''}
                      </td>
                      <td className="py-2 pr-3 font-mono text-emerald-300">
                        {r.estimated_revenue != null ? `€${r.estimated_revenue.toFixed(2)}` : '—'}
                      </td>
                      <td className="py-2 pr-3 font-mono">{r.devices_reached}</td>
                      <td className="py-2 font-mono">{r.avg_duration_sec.toFixed(1)}s</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </div>
      </div>

      {/* 3. Programmatic Backfill (VAST / OpenRTB) */}
      <div className="rounded-2xl border border-slate-800 bg-[var(--ws-panel)] p-5 space-y-4 text-xs">
        <div className="text-sm font-semibold text-white flex items-center gap-2">
          <Radio className="w-4 h-4 text-cyan-400" />
          Programmatic Backfill (VAST XML / OpenRTB 2.5+)
        </div>

        <form onSubmit={handleSaveBackfill} className="grid grid-cols-1 md:grid-cols-7 gap-2.5 items-end">
          <label className="block text-slate-200">
            Nome SSP
            <input
              aria-label="Nome SSP Backfill"
              type="text"
              value={bfName}
              onChange={(e) => setBfName(e.target.value)}
              placeholder="es. Hivestack / Broadsign"
              className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-2 text-white"
            />
          </label>
          <label className="block text-slate-200">
            Protocollo
            <select
              aria-label="Protocollo Backfill"
              value={bfProtocol}
              onChange={(e) => setBfProtocol(e.target.value as 'vast' | 'openrtb')}
              className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-2 text-white"
            >
              <option value="vast">VAST 3.0 / 4.x XML</option>
              <option value="openrtb">OpenRTB JSON</option>
            </select>
          </label>
          <label className="block text-slate-200 md:col-span-2">
            Endpoint URL
            <input
              aria-label="Endpoint URL Backfill"
              type="url"
              required
              value={bfUrl}
              onChange={(e) => setBfUrl(e.target.value)}
              placeholder="https://ssp.example.com/vast"
              className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-2 text-white font-mono"
            />
          </label>
          <label className="block text-slate-200">
            Publisher ID
            <input
              aria-label="Publisher ID Backfill"
              type="text"
              value={bfPublisherId}
              onChange={(e) => setBfPublisherId(e.target.value)}
              placeholder="pub-123"
              className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-950 px-2 py-2 text-white font-mono"
            />
          </label>
          <div className="flex gap-2">
            <label className="block text-slate-200 flex-1">
              Min CPM
              <input
                aria-label="Min CPM Backfill"
                type="number"
                step="0.1"
                min={0}
                value={bfMinCpm}
                onChange={(e) => setBfMinCpm(Number(e.target.value))}
                className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-950 px-2 py-2 text-white font-mono"
              />
            </label>
            <label className="block text-slate-200 flex-1">
              Timeout (ms)
              <input
                aria-label="Timeout ms Backfill"
                type="number"
                min={500}
                step={500}
                value={bfTimeoutMs}
                onChange={(e) => setBfTimeoutMs(Number(e.target.value))}
                className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-950 px-2 py-2 text-white font-mono"
              />
            </label>
          </div>
          <div className="flex gap-1.5">
            {editingBfId && (
              <button
                type="button"
                onClick={() => {
                  setEditingBfId(null);
                  setBfName('');
                  setBfUrl('');
                  setBfPublisherId('');
                  setBfTimeoutMs(4000);
                }}
                className="rounded-lg border border-slate-700 px-2.5 py-2 font-semibold text-slate-300"
              >
                Annulla
              </button>
            )}
            <button
              type="submit"
              disabled={!bfUrl.trim()}
              className="flex-1 rounded-lg bg-cyan-600 hover:bg-cyan-500 disabled:opacity-50 px-3 py-2 font-semibold text-white"
            >
              {editingBfId ? 'Aggiorna' : 'Aggiungi'}
            </button>
          </div>
        </form>

        {backfillSources.length > 0 && (
          <div className="space-y-2">
            {backfillSources.map((bf) => (
              <div
                key={bf.id}
                className="flex flex-col sm:flex-row sm:items-center justify-between gap-2 rounded-xl border border-slate-800 bg-[var(--ws-recessed)] p-3"
              >
                <div className="space-y-0.5 min-w-0">
                  <div className="flex flex-wrap items-center gap-2">
                    <span className="font-semibold text-white">{bf.name}</span>
                    <span className="rounded bg-cyan-500/20 border border-cyan-500/40 px-1.5 py-0.5 font-mono text-[10px] font-semibold text-cyan-200 uppercase">
                      {bf.protocol}
                    </span>
                    <span className="font-mono text-[11px] text-slate-300">
                      Min CPM: €{bf.min_cpm.toFixed(2)}
                    </span>
                  </div>
                  <div className="font-mono text-[11px] text-slate-300 truncate">
                    {bf.endpoint_url}
                  </div>
                  {bf.last_error && (
                    <div className="text-[11px] text-rose-300">Ultimo errore: {bf.last_error}</div>
                  )}
                </div>
                <div className="flex items-center gap-2 shrink-0">
                  <button
                    type="button"
                    aria-label={`${bf.enabled ? 'Disabilita' : 'Abilita'} backfill ${bf.name}`}
                    onClick={async () => {
                      await api.updateDoohBackfill(bf.id, { enabled: !bf.enabled });
                      await loadAll();
                      onNotify(`Backfill ${bf.name} ${bf.enabled ? 'disabilitato' : 'abilitato'}`);
                    }}
                    className={`rounded-lg border px-2.5 py-1.5 font-semibold ${
                      bf.enabled
                        ? 'border-amber-500/40 bg-amber-500/10 hover:bg-amber-500/20 text-amber-200'
                        : 'border-emerald-500/40 bg-emerald-500/10 hover:bg-emerald-500/20 text-emerald-200'
                    }`}
                  >
                    {bf.enabled ? 'Disabilita' : 'Abilita'}
                  </button>
                  <button
                    type="button"
                    aria-label={`Modifica backfill ${bf.name}`}
                    onClick={() => {
                      setEditingBfId(bf.id);
                      setBfName(bf.name);
                      setBfProtocol((bf.protocol as 'vast' | 'openrtb') || 'vast');
                      setBfUrl(bf.endpoint_url);
                      setBfPublisherId(bf.publisher_id || '');
                      setBfMinCpm(bf.min_cpm || 0);
                      setBfTimeoutMs(bf.timeout_ms || 4000);
                    }}
                    className="rounded-lg border border-sky-500/40 bg-sky-500/10 hover:bg-sky-500/20 px-2.5 py-1.5 font-semibold text-sky-200"
                  >
                    Modifica
                  </button>
                  <button
                    type="button"
                    disabled={fetchingBfId === bf.id}
                    onClick={async () => {
                      setFetchingBfId(bf.id);
                      try {
                        const res = await api.fetchDoohBackfill(bf.id);
                        await Promise.all([loadAll(), onRefresh()]);
                        onNotify(
                          `Creatività programmatica acquisita (${res.asset?.filename || 'CAS'})`
                        );
                      } catch (err) {
                        await loadAll();
                        onNotify(err instanceof Error ? err.message : 'Fetch backfill fallito');
                      } finally {
                        setFetchingBfId(null);
                      }
                    }}
                    className="rounded-lg bg-emerald-600 hover:bg-emerald-500 disabled:opacity-50 px-2.5 py-1.5 font-semibold text-white"
                  >
                    {fetchingBfId === bf.id ? 'Fetch...' : 'Fetch Creatività'}
                  </button>
                  <button
                    type="button"
                    aria-label={`Elimina backfill ${bf.name}`}
                    onClick={async () => {
                      await api.deleteDoohBackfill(bf.id);
                      await loadAll();
                      onNotify(`Backfill ${bf.name} rimosso`);
                    }}
                    className="rounded-lg border border-rose-500/40 bg-rose-500/10 hover:bg-rose-500/20 p-1.5 text-rose-300"
                  >
                    <Trash2 className="w-3.5 h-3.5" />
                  </button>
                </div>
              </div>
            ))}
          </div>
        )}
      </div>
    </div>
  );
};
