import React, { useCallback, useEffect, useMemo, useState } from 'react';
import {
  ExternalLink,
  Monitor,
  Plus,
  RefreshCw,
  Search,
  TrainFront,
  Trash2,
  Volume2,
} from 'lucide-react';
import { api } from '../api';
import { SUPPORTED_LOCALES, useI18n } from '../i18n';
import { EasyProModeSwitch, EntitlementGateBadge } from './EasyProModeSwitch';
import type {
  FeatureDecision,
  TrainBoard,
  TrainDepartureRow,
  TrainDisplayStyle,
  TrainProvider,
  TrainStationDirectoryEntry,
  TrainTheme,
} from '../types';

interface Props {
  refreshSignal?: number;
  uiMode?: 'easy' | 'pro';
  onRefresh: () => Promise<void> | void;
  onNotify: (msg: string) => void;
}

const TRAIN_PROVIDERS: Array<{ id: TrainProvider; label: string; badge: 'free' | 'byo' }> = [
  { id: 'swiss_opendata', label: 'Open Data Switzerland (opentransportdata.swiss · CH + EuroCity)', badge: 'free' },
  { id: 'digitraffic_fi', label: 'Fintraffic Digitraffic (Finland · CC BY 4.0)', badge: 'free' },
  { id: 'irail_be', label: 'iRail / NMBS-SNCB (Belgium · CC BY 4.0)', badge: 'free' },
  { id: 'entur_no', label: 'Entur Norway GraphQL (NLOD Commercial Free)', badge: 'free' },
  { id: 'demo', label: 'WhySignage Rail Simulator + Manual Shuttle', badge: 'free' },
  { id: 'custom_feed', label: 'Custom JSON / Regional GTFS-RT-JSON (SSRF Protected)', badge: 'byo' },
  { id: 'sncf_byo', label: 'SNCF Navitia France (BYO API Key)', badge: 'byo' },
  { id: 'db_byo', label: 'Deutsche Bahn Timetables (BYO Client ID + Key)', badge: 'byo' },
  { id: 'ns_byo', label: 'NS Reisinformatie Netherlands (BYO Subscription Key)', badge: 'byo' },
];

export function TrainFidsView({
  refreshSignal = 0,
  uiMode: defaultUIMode = 'easy',
  onRefresh,
  onNotify,
}: Props) {
  const { t } = useI18n();
  const [mode, setMode] = useState<'easy' | 'pro'>(defaultUIMode);
  const [features, setFeatures] = useState<Record<string, FeatureDecision>>({});
  const [boards, setBoards] = useState<TrainBoard[]>([]);
  const [selectedId, setSelectedId] = useState('');
  const [draft, setDraft] = useState<TrainBoard | null>(null);
  const [apiKeyInput, setApiKeyInput] = useState('');
  const [manualEntries, setManualEntries] = useState<TrainDepartureRow[]>([]);
  const [loading, setLoading] = useState(true);
  const [showCreate, setShowCreate] = useState(false);

  // Station directory autocomplete
  const [dirQuery, setDirQuery] = useState('');
  const [dirResults, setDirResults] = useState<TrainStationDirectoryEntry[]>([]);

  // Create form
  const [newName, setNewName] = useState('');
  const [newStationCode, setNewStationCode] = useState('Milano Centrale');
  const [newStationName, setNewStationName] = useState('Milano Centrale');
  const [newCountry, setNewCountry] = useState('IT');
  const [newOperator, setNewOperator] = useState('FS / SBB EC');
  const [newTimezone, setNewTimezone] = useState('Europe/Rome');
  const [newProvider, setNewProvider] = useState<TrainProvider>('swiss_opendata');
  const [newStyle, setNewStyle] = useState<TrainDisplayStyle>('splitflap');

  // New manual train / hotel shuttle entry
  const [mfNum, setMfNum] = useState('');
  const [mfCat, setMfCat] = useState('SHUTTLE');
  const [mfDest, setMfDest] = useState('');
  const [mfTime, setMfTime] = useState('14:15');
  const [mfPlat, setMfPlat] = useState('LOBBY');

  const selected = useMemo(
    () => boards.find((b) => b.id === selectedId) || boards[0] || null,
    [boards, selectedId]
  );

  const loadBoards = useCallback(async () => {
    setLoading(true);
    try {
      const [list, ent] = await Promise.all([
        api.listTrainBoards(),
        api.getEntitlements().catch(() => null),
      ]);
      setBoards(list);
      if (ent?.features) setFeatures(ent.features);
      if (list.length > 0) {
        setSelectedId((prev) => (prev && list.some((b) => b.id === prev) ? prev : list[0].id));
      }
    } catch (e) {
      onNotify(`${t('train.loadError')}: ${(e as Error).message}`);
    } finally {
      setLoading(false);
    }
  }, [onNotify, t]);

  useEffect(() => {
    void loadBoards();
  }, [loadBoards, refreshSignal]);

  useEffect(() => {
    setDraft(selected ? { ...selected } : null);
    setApiKeyInput('');
    if (!selected) {
      setManualEntries([]);
      return;
    }
    api.listTrainManualEntries(selected.id).then(setManualEntries).catch(() => setManualEntries([]));
  }, [selected]);

  useEffect(() => {
    const timer = setTimeout(() => {
      api.searchTrainDirectory(dirQuery).then((res) => setDirResults(res.slice(0, 8))).catch(() => {});
    }, 150);
    return () => clearTimeout(timer);
  }, [dirQuery]);

  const applyStationChoice = (st: TrainStationDirectoryEntry, forCreate: boolean) => {
    const recProv = (st.recommended_provider || 'demo') as TrainProvider;
    if (forCreate) {
      setNewStationCode(st.code);
      setNewStationName(st.name);
      setNewCountry(st.country);
      setNewOperator(st.operator);
      setNewTimezone(st.timezone);
      setNewProvider(recProv);
      if (!newName.trim()) setNewName(`${st.name} Rail`);
    } else if (draft) {
      setDraft({
        ...draft,
        station_code: st.code,
        station_name: st.name,
        country: st.country,
        operator_name: st.operator,
        timezone: st.timezone,
        provider: recProv,
      });
    }
    setDirQuery('');
  };

  const handleCreate = async (e: React.FormEvent) => {
    e.preventDefault();
    try {
      const created = await api.createTrainBoard({
        name: newName.trim() || `${newStationName} Solari`,
        station_code: newStationCode.trim(),
        station_name: newStationName.trim(),
        country: newCountry.trim(),
        operator_name: newOperator.trim(),
        timezone: newTimezone.trim() || 'Europe/Rome',
        provider: newProvider,
        display_style: newStyle,
      });
      setBoards((prev) => [created, ...prev]);
      setSelectedId(created.id);
      setShowCreate(false);
      setNewName('');
      onNotify(t('train.created'));
    } catch (err) {
      onNotify((err as Error).message);
    }
  };

  const handleSave = async () => {
    if (!draft) return;
    try {
      const payload: Record<string, unknown> = { ...draft };
      if (apiKeyInput.trim()) payload.api_key = apiKeyInput.trim();
      const updated = await api.updateTrainBoard(draft.id, payload);
      setBoards((prev) => prev.map((b) => (b.id === updated.id ? updated : b)));
      setDraft({ ...updated });
      setApiKeyInput('');
      onNotify(t('train.saved'));
    } catch (err) {
      onNotify((err as Error).message);
    }
  };

  const handleDelete = async () => {
    if (!selected) return;
    try {
      await api.deleteTrainBoard(selected.id);
      setBoards((prev) => prev.filter((b) => b.id !== selected.id));
      onNotify(t('train.deleted'));
    } catch (err) {
      onNotify((err as Error).message);
    }
  };

  const handleRefreshBoard = async () => {
    if (!selected) return;
    try {
      const updated = await api.refreshTrainBoard(selected.id);
      setBoards((prev) => prev.map((b) => (b.id === updated.id ? updated : b)));
      setDraft({ ...updated });
      onNotify(t('train.refreshed'));
    } catch (err) {
      onNotify((err as Error).message);
    }
  };

  const handleQuickPlaylist = async () => {
    if (!selected) return;
    try {
      const pl = await api.createTrainQuickPlaylist(selected.id, {
        locale: draft?.default_locale || selected.default_locale,
        display_style: draft?.display_style || selected.display_style,
      });
      onNotify(`${t('train.playlistCreated')}: ${pl.name}`);
      await onRefresh();
    } catch (err) {
      onNotify((err as Error).message);
    }
  };

  const handleAddManual = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!selected || !mfNum.trim() || !mfDest.trim()) return;
    try {
      const row = await api.createTrainManualEntry(selected.id, {
        direction: 'departures',
        train_number: mfNum.trim().toUpperCase(),
        train_category: mfCat.trim().toUpperCase() || 'SHUTTLE',
        destination: mfDest.trim(),
        scheduled_time: mfTime.trim() || '14:15',
        platform: mfPlat.trim(),
        status: 'ON TIME',
      });
      setManualEntries((prev) => [...prev, row]);
      setMfNum('');
      setMfDest('');
      onNotify(t('train.entryAdded'));
    } catch (err) {
      onNotify((err as Error).message);
    }
  };

  const handleDeleteManual = async (id: string) => {
    if (!selected) return;
    try {
      await api.deleteTrainManualEntry(id, selected.id);
      setManualEntries((prev) => prev.filter((f) => f.id !== id));
    } catch (err) {
      onNotify((err as Error).message);
    }
  };

  const proDecision = features['train-fids:pro_connectors_and_solari'];

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-4">
        <div>
          <h2 className="text-xl font-bold text-slate-100 flex items-center gap-2">
            <TrainFront className="w-6 h-6 text-amber-400" />
            {t('train.title')}
          </h2>
          <p className="text-sm text-slate-400 mt-1">{t('train.subtitle')}</p>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <EasyProModeSwitch mode={mode} onChange={setMode} />
          <EntitlementGateBadge decision={proDecision} />
          <button
            type="button"
            onClick={() => setShowCreate((v) => !v)}
            className="inline-flex items-center gap-2 rounded-xl bg-amber-500 text-slate-950 font-semibold px-4 py-2 text-sm hover:bg-amber-400 transition"
          >
            <Plus className="w-4 h-4" />
            {t('train.newBoard')}
          </button>
        </div>
      </div>

      {showCreate && (
        <form
          onSubmit={handleCreate}
          className="rounded-2xl border border-slate-800 bg-slate-900/70 p-5 space-y-4"
        >
          <div className="grid gap-4 md:grid-cols-2">
            <div>
              <label className="block text-xs font-medium text-slate-400 mb-1">
                {t('train.boardName')}
              </label>
              <input
                value={newName}
                onChange={(e) => setNewName(e.target.value)}
                placeholder="Hotel Stazione Centrale Solari"
                className="w-full rounded-xl bg-slate-950 border border-slate-800 px-3 py-2 text-sm text-slate-100"
              />
            </div>
            <div>
              <label className="block text-xs font-medium text-slate-400 mb-1">
                {t('train.searchStation')}
              </label>
              <div className="relative">
                <Search className="w-4 h-4 text-slate-400 absolute left-3 top-2.5" />
                <input
                  value={dirQuery}
                  onChange={(e) => setDirQuery(e.target.value)}
                  placeholder="Milano, Zürich, Helsinki, Oslo, Brussels..."
                  className="w-full rounded-xl bg-slate-950 border border-slate-800 pl-9 pr-3 py-2 text-sm text-slate-100"
                />
              </div>
              {dirResults.length > 0 && dirQuery && (
                <div className="mt-1 rounded-xl border border-slate-800 bg-slate-950 divide-y divide-slate-800 max-h-48 overflow-auto">
                  {dirResults.map((st) => (
                    <button
                      type="button"
                      key={st.code}
                      onClick={() => applyStationChoice(st, true)}
                      className="w-full text-left px-3 py-2 text-xs hover:bg-slate-800 flex justify-between gap-2 text-slate-200"
                    >
                      <span>
                        <strong>{st.name}</strong> ({st.country}) · {st.operator}
                      </span>
                      <span className="text-emerald-400 shrink-0">{st.license_badge}</span>
                    </button>
                  ))}
                </div>
              )}
            </div>
            <div>
              <label className="block text-xs font-medium text-slate-400 mb-1">
                {t('train.stationCode')}
              </label>
              <input
                value={newStationCode}
                onChange={(e) => setNewStationCode(e.target.value)}
                className="w-full rounded-xl bg-slate-950 border border-slate-800 px-3 py-2 text-sm text-slate-100"
              />
            </div>
            <div>
              <label className="block text-xs font-medium text-slate-400 mb-1">
                {t('train.dataSource')}
              </label>
              <select
                value={newProvider}
                onChange={(e) => setNewProvider(e.target.value as TrainProvider)}
                className="w-full rounded-xl bg-slate-950 border border-slate-800 px-3 py-2 text-sm text-slate-100"
              >
                {TRAIN_PROVIDERS.map((p) => (
                  <option key={p.id} value={p.id}>
                    {p.badge === 'free' ? '★ FREE · ' : ''}
                    {p.label}
                  </option>
                ))}
              </select>
            </div>
            <div>
              <label className="block text-xs font-medium text-slate-400 mb-1">
                {t('train.displayStyle')}
              </label>
              <select
                value={newStyle}
                onChange={(e) => setNewStyle(e.target.value as TrainDisplayStyle)}
                className="w-full rounded-xl bg-slate-950 border border-slate-800 px-3 py-2 text-sm text-slate-100"
              >
                <option value="splitflap">{t('train.styleSolari')}</option>
                <option value="modern-rail">Modern Rail</option>
                <option value="hotel-concierge">Hotel Concierge + Shuttle</option>
                <option value="compact">Compact Sidebar</option>
              </select>
            </div>
          </div>
          <div className="flex justify-end gap-2">
            <button
              type="button"
              onClick={() => setShowCreate(false)}
              className="rounded-xl border border-slate-700 px-4 py-2 text-sm text-slate-300"
            >
              {t('train.cancel')}
            </button>
            <button
              type="submit"
              className="rounded-xl bg-amber-500 text-slate-950 font-semibold px-4 py-2 text-sm hover:bg-amber-400"
            >
              {t('train.createBtn')}
            </button>
          </div>
        </form>
      )}

      {loading ? (
        <div className="text-sm text-slate-400">{t('train.loading')}</div>
      ) : boards.length === 0 ? (
        <div className="rounded-2xl border border-dashed border-slate-800 p-10 text-center text-slate-400 text-sm">
          {t('train.empty')}
        </div>
      ) : (
        <div className="grid gap-6 lg:grid-cols-[260px_1fr]">
          <div className="space-y-2">
            {boards.map((b) => (
              <button
                type="button"
                key={b.id}
                onClick={() => setSelectedId(b.id)}
                className={`w-full text-left rounded-xl border p-3 transition ${
                  b.id === selected?.id
                    ? 'border-amber-500/60 bg-amber-500/10 text-slate-100'
                    : 'border-slate-800 bg-slate-900/60 text-slate-300 hover:border-slate-700'
                }`}
              >
                <div className="flex items-center justify-between gap-2">
                  <span className="font-mono font-bold text-amber-400 text-xs truncate">
                    {b.station_code}
                  </span>
                  <span className="text-[10px] px-2 py-0.5 rounded-full bg-slate-800 text-slate-300 shrink-0">
                    {b.display_style}
                  </span>
                </div>
                <div className="text-sm font-semibold mt-1 truncate">{b.name}</div>
                <div className="text-xs text-slate-400 truncate">
                  {b.provider} · {b.direction}
                </div>
              </button>
            ))}
          </div>

          {draft && (
            <div className="space-y-6">
              <div className="rounded-2xl border border-slate-800 bg-slate-900/70 p-5 space-y-4">
                <div className="flex flex-wrap items-center justify-between gap-3">
                  <div>
                    <h3 className="text-lg font-bold text-slate-100">{draft.name}</h3>
                    <div className="text-xs text-slate-400">
                      {draft.station_name || draft.station_code} ({draft.timezone}) · {draft.provider}
                    </div>
                  </div>
                  <div className="flex flex-wrap gap-2">
                    <button
                      type="button"
                      onClick={handleRefreshBoard}
                      className="inline-flex items-center gap-1.5 rounded-xl border border-slate-700 px-3 py-1.5 text-xs text-slate-200 hover:bg-slate-800"
                    >
                      <RefreshCw className="w-3.5 h-3.5" />
                      {t('train.refreshNow')}
                    </button>
                    <button
                      type="button"
                      onClick={handleQuickPlaylist}
                      className="inline-flex items-center gap-1.5 rounded-xl bg-blue-600 px-3 py-1.5 text-xs font-semibold text-white hover:bg-blue-500"
                    >
                      <Monitor className="w-3.5 h-3.5" />
                      {t('train.quickPlaylist')}
                    </button>
                    <a
                      href={`/train/board/${encodeURIComponent(draft.slug)}?locale=${encodeURIComponent(draft.default_locale)}`}
                      target="_blank"
                      rel="noreferrer"
                      className="inline-flex items-center gap-1.5 rounded-xl border border-amber-500/40 bg-amber-500/10 px-3 py-1.5 text-xs text-amber-400 hover:bg-amber-500/20"
                    >
                      <ExternalLink className="w-3.5 h-3.5" />
                      {t('train.openDisplay')}
                    </a>
                    <button
                      type="button"
                      onClick={handleDelete}
                      aria-label={t('train.delete')}
                      className="inline-flex items-center gap-1 rounded-xl border border-rose-500/40 px-2.5 py-1.5 text-xs text-rose-400 hover:bg-rose-500/10"
                    >
                      <Trash2 className="w-3.5 h-3.5" />
                    </button>
                  </div>
                </div>

                {/* Legal Commercial Attribution Banner */}
                <div className="rounded-xl border border-emerald-500/30 bg-emerald-500/10 px-3 py-2 text-xs text-emerald-300 flex flex-wrap justify-between gap-2">
                  <span>{t('train.commercialFreeNote')}</span>
                  {draft.payload_sha256 && (
                    <span className="font-mono text-[11px] text-emerald-400">
                      SHA-256: {draft.payload_sha256.slice(0, 12)}…
                    </span>
                  )}
                </div>

                {/* Live Snapshot Preview */}
                {draft.cached_snapshot?.departures && draft.cached_snapshot.departures.length > 0 && (
                  <div className="rounded-xl bg-slate-950 border border-slate-800 p-3 space-y-1.5">
                    <div className="flex justify-between text-[11px] text-slate-400 font-semibold uppercase tracking-wider px-2">
                      <span>
                        {t('train.livePreview')} ({draft.cached_snapshot.attribution})
                      </span>
                      <span>
                        {draft.cached_snapshot.fetched_at ? draft.cached_snapshot.fetched_at.slice(11, 16) : ''}
                      </span>
                    </div>
                    {draft.cached_snapshot.departures.slice(0, 6).map((tr) => (
                      <div
                        key={tr.id}
                        className="grid grid-cols-[54px_88px_1fr_54px_92px] gap-2 items-center text-xs font-mono px-2 py-1.5 rounded bg-slate-900/90 text-slate-100"
                      >
                        <span className="text-amber-400 font-bold">
                          {tr.estimated_time || tr.scheduled_time}
                        </span>
                        <span className="truncate">{tr.train_number}</span>
                        <span className="truncate">{tr.destination}</span>
                        <span className="text-center rounded bg-slate-800 px-1 text-amber-300 font-bold">
                          {tr.platform || '-'}
                        </span>
                        <span
                          className={`text-right font-semibold ${
                            tr.status === 'DELAYED'
                              ? 'text-amber-400'
                              : tr.status === 'CANCELLED'
                                ? 'text-rose-400'
                                : 'text-emerald-400'
                          }`}
                        >
                          {tr.status}
                          {tr.delay_minutes > 0 ? ` +${tr.delay_minutes}'` : ''}
                        </span>
                      </div>
                    ))}
                  </div>
                )}

                <div className="grid gap-4 md:grid-cols-2">
                  <div>
                    <label className="block text-xs font-medium text-slate-400 mb-1">
                      {t('train.boardName')}
                    </label>
                    <input
                      value={draft.name}
                      onChange={(e) => setDraft({ ...draft, name: e.target.value })}
                      className="w-full rounded-xl bg-slate-950 border border-slate-800 px-3 py-2 text-sm text-slate-100"
                    />
                  </div>
                  <div>
                    <label className="block text-xs font-medium text-slate-400 mb-1">
                      {t('train.searchStation')}
                    </label>
                    <input
                      value={dirQuery}
                      onChange={(e) => setDirQuery(e.target.value)}
                      placeholder={`${draft.station_code} · ${draft.station_name}`}
                      className="w-full rounded-xl bg-slate-950 border border-slate-800 px-3 py-2 text-sm text-slate-100"
                    />
                    {dirResults.length > 0 && dirQuery && (
                      <div className="mt-1 rounded-xl border border-slate-800 bg-slate-950 divide-y divide-slate-800 max-h-40 overflow-auto">
                        {dirResults.map((st) => (
                          <button
                            type="button"
                            key={st.code}
                            onClick={() => applyStationChoice(st, false)}
                            className="w-full text-left px-3 py-1.5 text-xs hover:bg-slate-800 text-slate-200 flex justify-between"
                          >
                            <span>{st.name}</span>
                            <span className="text-emerald-400">{st.license_badge}</span>
                          </button>
                        ))}
                      </div>
                    )}
                  </div>
                  <div>
                    <label className="block text-xs font-medium text-slate-400 mb-1">
                      {t('train.direction')}
                    </label>
                    <select
                      value={draft.direction}
                      onChange={(e) => setDraft({ ...draft, direction: e.target.value })}
                      className="w-full rounded-xl bg-slate-950 border border-slate-800 px-3 py-2 text-sm text-slate-100"
                    >
                      <option value="departures">{t('train.dirDepartures')}</option>
                      <option value="arrivals">{t('train.dirArrivals')}</option>
                      <option value="both">{t('train.dirBoth')}</option>
                    </select>
                  </div>
                  <div>
                    <label className="block text-xs font-medium text-slate-400 mb-1">
                      {t('train.displayStyle')}
                    </label>
                    <select
                      value={draft.display_style}
                      onChange={(e) => setDraft({ ...draft, display_style: e.target.value })}
                      className="w-full rounded-xl bg-slate-950 border border-slate-800 px-3 py-2 text-sm text-slate-100"
                    >
                      <option value="splitflap">{t('train.styleSolari')}</option>
                      <option value="modern-rail">Modern Rail</option>
                      <option value="hotel-concierge">Hotel Concierge + Shuttle</option>
                      <option value="compact">Compact</option>
                    </select>
                  </div>
                  <div>
                    <label className="block text-xs font-medium text-slate-400 mb-1">
                      {t('train.theme')}
                    </label>
                    <select
                      value={draft.theme}
                      onChange={(e) => setDraft({ ...draft, theme: e.target.value as TrainTheme })}
                      className="w-full rounded-xl bg-slate-950 border border-slate-800 px-3 py-2 text-sm text-slate-100"
                    >
                      <option value="solari-classic">Solari Classic Yellow/Black</option>
                      <option value="solari-blue">European Rail Blue (Solari)</option>
                      <option value="dark-modern">Dark Modern</option>
                      <option value="light-minimal">Light Minimal</option>
                      <option value="high-contrast">High Contrast (Accessibility)</option>
                    </select>
                  </div>
                  <div>
                    <label className="block text-xs font-medium text-slate-400 mb-1">
                      {t('train.locale')}
                    </label>
                    <select
                      value={draft.default_locale}
                      onChange={(e) => setDraft({ ...draft, default_locale: e.target.value })}
                      className="w-full rounded-xl bg-slate-950 border border-slate-800 px-3 py-2 text-sm text-slate-100"
                    >
                      {SUPPORTED_LOCALES.map((loc) => (
                        <option key={loc.code} value={loc.code}>
                          {loc.nativeLabel} ({loc.code})
                        </option>
                      ))}
                    </select>
                  </div>
                  <div>
                    <label className="block text-xs font-medium text-slate-400 mb-1">
                      {t('train.hotelName')}
                    </label>
                    <input
                      value={draft.hotel_name}
                      onChange={(e) => setDraft({ ...draft, hotel_name: e.target.value })}
                      placeholder="Grand Hotel Centrale"
                      className="w-full rounded-xl bg-slate-950 border border-slate-800 px-3 py-2 text-sm text-slate-100"
                    />
                  </div>
                  <div>
                    <label className="block text-xs font-medium text-slate-400 mb-1">
                      {t('train.hotelTransfer')}
                    </label>
                    <input
                      value={draft.hotel_transfer_note}
                      onChange={(e) => setDraft({ ...draft, hotel_transfer_note: e.target.value })}
                      placeholder="Stazione a 4 min a piedi · Navetta reception h24"
                      className="w-full rounded-xl bg-slate-950 border border-slate-800 px-3 py-2 text-sm text-slate-100"
                    />
                  </div>
                </div>

                {mode === 'pro' && (
                  <div className="pt-4 border-t border-slate-800 space-y-4">
                    <div className="grid gap-4 md:grid-cols-2">
                      <div>
                        <label className="block text-xs font-medium text-slate-400 mb-1">
                          {t('train.dataSource')}
                        </label>
                        <select
                          value={draft.provider}
                          onChange={(e) => setDraft({ ...draft, provider: e.target.value })}
                          className="w-full rounded-xl bg-slate-950 border border-slate-800 px-3 py-2 text-sm text-slate-100"
                        >
                          {TRAIN_PROVIDERS.map((p) => (
                            <option key={p.id} value={p.id}>
                              {p.label}
                            </option>
                          ))}
                        </select>
                      </div>
                      <div>
                        <label className="block text-xs font-medium text-slate-400 mb-1">
                          {t('train.stationCode')}
                        </label>
                        <input
                          value={draft.station_code}
                          onChange={(e) => setDraft({ ...draft, station_code: e.target.value })}
                          className="w-full rounded-xl bg-slate-950 border border-slate-800 px-3 py-2 text-sm text-slate-100 font-mono"
                        />
                      </div>
                      {(draft.provider === 'sncf_byo' ||
                        draft.provider === 'db_byo' ||
                        draft.provider === 'ns_byo' ||
                        draft.provider === 'custom_feed') && (
                        <>
                          <div>
                            <label className="block text-xs font-medium text-slate-400 mb-1">
                              {t('train.apiKey')} {draft.api_key_masked ? `(${draft.api_key_masked})` : ''}
                            </label>
                            <input
                              type="password"
                              value={apiKeyInput}
                              onChange={(e) => setApiKeyInput(e.target.value)}
                              placeholder="AES-256-GCM Encrypted Vault"
                              className="w-full rounded-xl bg-slate-950 border border-slate-800 px-3 py-2 text-sm text-slate-100"
                            />
                          </div>
                          {draft.provider === 'db_byo' && (
                            <div>
                              <label className="block text-xs font-medium text-slate-400 mb-1">
                                DB-Client-Id
                              </label>
                              <input
                                value={draft.api_client_id || ''}
                                onChange={(e) => setDraft({ ...draft, api_client_id: e.target.value })}
                                className="w-full rounded-xl bg-slate-950 border border-slate-800 px-3 py-2 text-sm text-slate-100"
                              />
                            </div>
                          )}
                          {draft.provider === 'custom_feed' && (
                            <div className="md:col-span-2">
                              <label className="block text-xs font-medium text-slate-400 mb-1">
                                {t('train.customFeedURL')}
                              </label>
                              <input
                                value={draft.custom_feed_url}
                                onChange={(e) => setDraft({ ...draft, custom_feed_url: e.target.value })}
                                placeholder="https://opendata.example.org/gtfs-rt/departures.json"
                                className="w-full rounded-xl bg-slate-950 border border-slate-800 px-3 py-2 text-sm text-slate-100"
                              />
                            </div>
                          )}
                        </>
                      )}
                      <div>
                        <label className="block text-xs font-medium text-slate-400 mb-1">
                          {t('train.maxRows')}
                        </label>
                        <input
                          type="number"
                          min={3}
                          max={40}
                          value={draft.max_rows}
                          onChange={(e) => setDraft({ ...draft, max_rows: Number(e.target.value) || 12 })}
                          className="w-full rounded-xl bg-slate-950 border border-slate-800 px-3 py-2 text-sm text-slate-100"
                        />
                      </div>
                      <label className="inline-flex items-center gap-2 text-sm text-slate-200 mt-5 cursor-pointer">
                        <input
                          type="checkbox"
                          checked={draft.enable_flap_sound}
                          onChange={(e) => setDraft({ ...draft, enable_flap_sound: e.target.checked })}
                          className="rounded border-slate-700"
                        />
                        <Volume2 className="w-4 h-4 text-amber-400" />
                        <span>{t('train.flapSound')}</span>
                      </label>
                    </div>
                  </div>
                )}

                <div className="flex justify-end">
                  <button
                    type="button"
                    onClick={handleSave}
                    className="rounded-xl bg-amber-500 text-slate-950 font-semibold px-5 py-2 text-sm hover:bg-amber-400"
                  >
                    {t('train.save')}
                  </button>
                </div>
              </div>

              {/* Manual Train / Hotel Shuttle Entries */}
              <div className="rounded-2xl border border-slate-800 bg-slate-900/70 p-5 space-y-4">
                <h4 className="text-sm font-bold text-slate-200">{t('train.manualTitle')}</h4>
                <form onSubmit={handleAddManual} className="grid gap-2 sm:grid-cols-6">
                  <input
                    value={mfNum}
                    onChange={(e) => setMfNum(e.target.value)}
                    placeholder="SHU01"
                    className="rounded-xl bg-slate-950 border border-slate-800 px-3 py-2 text-xs text-slate-100"
                  />
                  <input
                    value={mfCat}
                    onChange={(e) => setMfCat(e.target.value)}
                    placeholder="SHUTTLE"
                    className="rounded-xl bg-slate-950 border border-slate-800 px-3 py-2 text-xs text-slate-100"
                  />
                  <input
                    value={mfDest}
                    onChange={(e) => setMfDest(e.target.value)}
                    placeholder={t('train.manualDest')}
                    className="sm:col-span-2 rounded-xl bg-slate-950 border border-slate-800 px-3 py-2 text-xs text-slate-100"
                  />
                  <input
                    value={mfTime}
                    onChange={(e) => setMfTime(e.target.value)}
                    placeholder="14:15"
                    className="rounded-xl bg-slate-950 border border-slate-800 px-3 py-2 text-xs text-slate-100"
                  />
                  <button
                    type="submit"
                    className="rounded-xl bg-slate-800 hover:bg-slate-700 text-slate-100 text-xs font-semibold px-3 py-2"
                  >
                    + {t('train.add')}
                  </button>
                </form>
                {manualEntries.length > 0 && (
                  <div className="divide-y divide-slate-800 text-xs">
                    {manualEntries.map((row) => (
                      <div key={row.id} className="py-2 flex items-center justify-between gap-2 text-slate-200">
                        <span>
                          <strong className="text-amber-400 font-mono">{row.scheduled_time}</strong>{' '}
                          · {row.train_number} → {row.destination} ({row.platform || '-'})
                        </span>
                        <button
                          type="button"
                          onClick={() => handleDeleteManual(row.id)}
                          aria-label={t('train.delete')}
                          className="text-rose-400 hover:text-rose-300"
                        >
                          <Trash2 className="w-3.5 h-3.5" />
                        </button>
                      </div>
                    ))}
                  </div>
                )}
              </div>
            </div>
          )}
        </div>
      )}
    </div>
  );
}
