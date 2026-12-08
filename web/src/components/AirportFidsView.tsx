import React, { useCallback, useEffect, useMemo, useState } from 'react';
import {
  ExternalLink,
  Monitor,
  Plane,
  Plus,
  RefreshCw,
  Search,
  Trash2,
  Volume2,
} from 'lucide-react';
import { api } from '../api';
import { SUPPORTED_LOCALES, useI18n } from '../i18n';
import type {
  AirportBoard,
  AirportDirectoryEntry,
  AirportDisplayStyle,
  AirportFlight,
  AirportProvider,
  AirportTheme,
} from '../types';

interface Props {
  refreshSignal?: number;
  onRefresh: () => void;
  onNotify: (kind: 'ok' | 'err', msg: string) => void;
}

const AIRPORT_PROVIDERS: Array<{ id: AirportProvider; label: string; badge: 'free' | 'byo' }> = [
  { id: 'demo', label: 'WhySignage Simulator + Manual Hotel Shuttle', badge: 'free' },
  { id: 'avinor', label: 'Avinor XML Feed (43 Norway Airports Free)', badge: 'free' },
  { id: 'custom_feed', label: 'Custom Airport JSON / XML Feed', badge: 'free' },
  { id: 'aerodatabox', label: 'AeroDataBox / RapidAPI (BYO Key)', badge: 'byo' },
  { id: 'aviationstack', label: 'AviationStack (BYO Key)', badge: 'byo' },
  { id: 'flightaware', label: 'FlightAware AeroAPI (BYO Key)', badge: 'byo' },
  { id: 'airlabs', label: 'AirLabs (BYO Key)', badge: 'byo' },
  { id: 'schiphol', label: 'Schiphol PublicFlights (BYO App ID:Key)', badge: 'byo' },
];

export function AirportFidsView({ refreshSignal = 0, onRefresh, onNotify }: Props) {
  const { t } = useI18n();
  const [boards, setBoards] = useState<AirportBoard[]>([]);
  const [selectedId, setSelectedId] = useState('');
  const [draft, setDraft] = useState<AirportBoard | null>(null);
  const [manualFlights, setManualFlights] = useState<AirportFlight[]>([]);
  const [loading, setLoading] = useState(true);
  const [showCreate, setShowCreate] = useState(false);

  // Airport search autocomplete
  const [dirQuery, setDirQuery] = useState('');
  const [dirResults, setDirResults] = useState<AirportDirectoryEntry[]>([]);

  // Create form
  const [newName, setNewName] = useState('');
  const [newIATA, setNewIATA] = useState('MXP');
  const [newAirportName, setNewAirportName] = useState('Milan Malpensa Airport');
  const [newProvider, setNewProvider] = useState<AirportProvider>('demo');
  const [newStyle, setNewStyle] = useState<AirportDisplayStyle>('splitflap');

  // New manual shuttle/flight
  const [mfNum, setMfNum] = useState('');
  const [mfCity, setMfCity] = useState('');
  const [mfTime, setMfTime] = useState('14:00');
  const [mfGate, setMfGate] = useState('BAY 1');

  const selected = useMemo(
    () => boards.find((b) => b.id === selectedId) || boards[0] || null,
    [boards, selectedId]
  );

  const loadBoards = useCallback(async () => {
    setLoading(true);
    try {
      const list = await api.listAirportBoards();
      setBoards(list);
      if (list.length > 0) {
        setSelectedId((prev) => (prev && list.some((b) => b.id === prev) ? prev : list[0].id));
      }
    } catch (e) {
      onNotify('err', `${t('airport.loadError')}: ${(e as Error).message}`);
    } finally {
      setLoading(false);
    }
  }, [onNotify, t]);

  useEffect(() => {
    void loadBoards();
  }, [loadBoards, refreshSignal]);

  useEffect(() => {
    if (selected) {
      setDraft(JSON.parse(JSON.stringify(selected)) as AirportBoard);
      void api
        .listAirportManualFlights(selected.id)
        .then(setManualFlights)
        .catch(() => setManualFlights([]));
    } else {
      setDraft(null);
      setManualFlights([]);
    }
  }, [selected]);

  const handleSearchDirectory = async (q: string) => {
    setDirQuery(q);
    try {
      const rows = await api.searchAirportDirectory(q);
      setDirResults(rows.slice(0, 8));
    } catch {
      setDirResults([]);
    }
  };

  const handleCreate = async (ev: React.FormEvent) => {
    ev.preventDefault();
    try {
      const created = await api.createAirportBoard({
        name: newName.trim() || `${newIATA.toUpperCase()} Concierge FIDS`,
        airport_iata: newIATA.toUpperCase(),
        airport_name: newAirportName.trim(),
        provider: newProvider,
        display_style: newStyle,
        theme: 'solari-classic',
        direction: 'both',
        default_locale: 'it',
        enable_flap_sound: true,
      });
      setBoards((prev) => [created, ...prev]);
      setSelectedId(created.id);
      setShowCreate(false);
      setNewName('');
      onNotify('ok', t('airport.created'));
      onRefresh();
    } catch (e) {
      onNotify('err', (e as Error).message);
    }
  };

  const handleSave = async () => {
    if (!draft) return;
    try {
      const updated = await api.updateAirportBoard(draft.id, draft);
      setBoards((prev) => prev.map((b) => (b.id === updated.id ? updated : b)));
      setDraft(JSON.parse(JSON.stringify(updated)) as AirportBoard);
      onNotify('ok', t('airport.saved'));
      onRefresh();
    } catch (e) {
      onNotify('err', (e as Error).message);
    }
  };

  const handleRefreshFeed = async () => {
    if (!draft) return;
    try {
      const updated = await api.refreshAirportBoard(draft.id);
      setBoards((prev) => prev.map((b) => (b.id === updated.id ? updated : b)));
      setDraft(JSON.parse(JSON.stringify(updated)) as AirportBoard);
      onNotify('ok', t('airport.refreshed'));
    } catch (e) {
      onNotify('err', (e as Error).message);
    }
  };

  const handleAddManualFlight = async (ev: React.FormEvent) => {
    ev.preventDefault();
    if (!draft || !mfNum.trim() || !mfCity.trim()) return;
    try {
      const created = await api.createAirportManualFlight(draft.id, {
        direction: 'departures',
        flight_number: mfNum.trim(),
        airline: draft.hotel_name || 'Hotel Shuttle',
        city: mfCity.trim(),
        airport_code: draft.airport_iata,
        scheduled_time: mfTime,
        estimated_time: mfTime,
        gate: mfGate.trim(),
        status: 'ON TIME',
      });
      setManualFlights((prev) => [...prev, created]);
      setMfNum('');
      setMfCity('');
      onNotify('ok', t('airport.manualAdded'));
    } catch (e) {
      onNotify('err', (e as Error).message);
    }
  };

  const handleDeleteManualFlight = async (id: string) => {
    if (!draft) return;
    try {
      await api.deleteAirportManualFlight(id, draft.id);
      setManualFlights((prev) => prev.filter((f) => f.id !== id));
    } catch (e) {
      onNotify('err', (e as Error).message);
    }
  };

  const handleQuickPlaylist = async () => {
    if (!draft) return;
    try {
      await api.createAirportQuickPlaylist(draft.id, {
        locale: draft.default_locale,
        display_style: draft.display_style,
      });
      onNotify('ok', t('airport.playlistCreated'));
      onRefresh();
    } catch (e) {
      onNotify('err', (e as Error).message);
    }
  };

  const handleDelete = async (id: string) => {
    try {
      await api.deleteAirportBoard(id);
      setBoards((prev) => prev.filter((b) => b.id !== id));
      setSelectedId('');
      onNotify('ok', t('airport.deleted'));
      onRefresh();
    } catch (e) {
      onNotify('err', (e as Error).message);
    }
  };

  const provMeta = AIRPORT_PROVIDERS.find((p) => p.id === (draft?.provider || 'demo'));

  return (
    <div className="space-y-5">
      <div className="flex flex-wrap items-center justify-between gap-3 bg-[#131821] border border-slate-800 rounded-xl p-4">
        <div>
          <h1 className="text-xl font-bold text-slate-100 flex items-center gap-2">
            <Plane className="w-5 h-5 text-amber-400" />
            {t('airport.title')}
          </h1>
          <p className="text-xs text-slate-400 mt-1">{t('airport.subtitle')}</p>
        </div>
        <div className="flex items-center gap-2">
          <button
            type="button"
            onClick={() => void loadBoards()}
            className="px-3 py-2 rounded-lg bg-[#0c0f15] border border-slate-700 text-slate-200 text-xs font-medium hover:bg-slate-800 flex items-center gap-1.5"
          >
            <RefreshCw className="w-3.5 h-3.5" />
            {t('airport.refresh')}
          </button>
          <button
            type="button"
            onClick={() => setShowCreate(true)}
            className="px-3.5 py-2 rounded-lg bg-blue-600 text-white text-xs font-semibold hover:bg-blue-500 flex items-center gap-1.5"
          >
            <Plus className="w-4 h-4" />
            {t('airport.newBoardBtn')}
          </button>
        </div>
      </div>

      {loading && boards.length === 0 ? (
        <div className="bg-[#131821] border border-slate-800 rounded-xl p-8 text-center text-sm text-slate-400">
          {t('airport.loading')}
        </div>
      ) : boards.length === 0 ? (
        <div className="bg-[#131821] border border-slate-800 rounded-xl p-8 text-center space-y-3">
          <p className="text-sm text-slate-300">{t('airport.emptyState')}</p>
          <button
            type="button"
            onClick={() => setShowCreate(true)}
            className="px-4 py-2 rounded-lg bg-blue-600 text-white text-xs font-semibold hover:bg-blue-500 inline-flex items-center gap-1.5"
          >
            <Plus className="w-4 h-4" />
            {t('airport.newBoardBtn')}
          </button>
        </div>
      ) : (
        <div className="grid grid-cols-1 lg:grid-cols-12 gap-5">
          <aside className="lg:col-span-4 space-y-2">
            {boards.map((b) => (
              <button
                key={b.id}
                type="button"
                onClick={() => setSelectedId(b.id)}
                className={`w-full text-left p-3.5 rounded-xl border transition ${
                  draft?.id === b.id ? 'bg-[#172133] border-blue-500/70' : 'bg-[#131821] border-slate-800 hover:border-slate-700'
                }`}
              >
                <div className="flex items-center justify-between gap-2">
                  <span className="font-semibold text-sm text-slate-100 truncate">{b.name}</span>
                  <span className="text-[11px] font-mono font-bold px-2 py-0.5 rounded bg-amber-500/20 text-amber-300">
                    {b.airport_iata}
                  </span>
                </div>
                <div className="mt-1 flex items-center justify-between text-xs text-slate-400">
                  <span>{b.display_style}</span>
                  <span>{b.provider}</span>
                </div>
              </button>
            ))}
          </aside>

          {draft && (
            <section className="lg:col-span-8 space-y-4">
              {/* Board Actions */}
              <div className="bg-[#131821] border border-slate-800 rounded-xl p-4 flex flex-wrap items-center justify-between gap-3">
                <div>
                  <div className="text-sm font-bold text-slate-100">
                    {draft.airport_iata} · {draft.airport_name || draft.name}
                  </div>
                  <div className="text-xs text-slate-400 mt-0.5">
                    {provMeta?.label} · {draft.display_style === 'splitflap' ? t('airport.styleSplitFlap') : draft.display_style}
                  </div>
                </div>
                <div className="flex flex-wrap gap-2">
                  <button
                    type="button"
                    onClick={() => void handleRefreshFeed()}
                    className="px-3 py-1.5 rounded-lg bg-[#0c0f15] border border-slate-700 text-xs text-slate-200 hover:bg-slate-800 flex items-center gap-1.5"
                  >
                    <RefreshCw className="w-3.5 h-3.5" />
                    {t('airport.syncFlightsBtn')}
                  </button>
                  <a
                    href={`/airport/board/${encodeURIComponent(draft.slug)}?locale=${encodeURIComponent(draft.default_locale)}`}
                    target="_blank"
                    rel="noreferrer"
                    className="px-3 py-1.5 rounded-lg bg-[#0c0f15] border border-slate-700 text-xs text-slate-200 hover:bg-slate-800 flex items-center gap-1.5"
                  >
                    <ExternalLink className="w-3.5 h-3.5" />
                    {t('airport.openBoardBtn')}
                  </a>
                  <button
                    type="button"
                    onClick={() => void handleQuickPlaylist()}
                    className="px-3 py-1.5 rounded-lg bg-blue-600 text-white text-xs font-semibold hover:bg-blue-500 flex items-center gap-1.5"
                  >
                    <Monitor className="w-3.5 h-3.5" />
                    {t('airport.quickPlaylistBtn')}
                  </button>
                </div>
              </div>

              {/* Board Configuration */}
              <div className="bg-[#131821] border border-slate-800 rounded-xl p-5 space-y-4">
                {/* Directory search helper */}
                <div>
                  <label className="block text-xs text-slate-400 mb-1" htmlFor="dir-search">{t('airport.directorySearch')}</label>
                  <div className="relative">
                    <Search className="w-4 h-4 text-slate-400 absolute left-3 top-2.5" />
                    <input
                      id="dir-search"
                      aria-label={t('airport.directorySearch')}
                      value={dirQuery}
                      onChange={(e) => void handleSearchDirectory(e.target.value)}
                      placeholder="MXP, FCO, OSL, LHR, JFK..."
                      className="w-full pl-9 pr-3 py-2 rounded-lg bg-[#0c0f15] border border-slate-700 text-xs text-slate-100"
                    />
                  </div>
                  {dirResults.length > 0 && dirQuery.trim() !== '' && (
                    <div className="mt-1.5 grid grid-cols-1 sm:grid-cols-2 gap-1.5">
                      {dirResults.map((a) => (
                        <button
                          key={a.iata}
                          type="button"
                          onClick={() => {
                            setDraft({
                              ...draft,
                              airport_iata: a.iata,
                              airport_icao: a.icao,
                              airport_name: a.name,
                              timezone: a.timezone,
                            });
                            setDirQuery('');
                            setDirResults([]);
                          }}
                          className="text-left px-2.5 py-1.5 rounded bg-[#0c0f15] border border-slate-800 hover:border-blue-500 text-xs text-slate-200"
                        >
                          <strong className="font-mono text-amber-300">{a.iata}</strong> · {a.name} ({a.country})
                        </button>
                      ))}
                    </div>
                  )}
                </div>

                <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
                  <div>
                    <label className="block text-xs text-slate-400 mb-1" htmlFor="a-name">{t('airport.boardName')}</label>
                    <input
                      id="a-name"
                      aria-label={t('airport.boardName')}
                      value={draft.name}
                      onChange={(e) => setDraft({ ...draft, name: e.target.value })}
                      className="w-full px-3 py-2 rounded-lg bg-[#0c0f15] border border-slate-700 text-sm text-slate-100"
                    />
                  </div>
                  <div>
                    <label className="block text-xs text-slate-400 mb-1" htmlFor="a-prov">{t('airport.providerLabel')}</label>
                    <select
                      id="a-prov"
                      aria-label={t('airport.providerLabel')}
                      value={draft.provider}
                      onChange={(e) => setDraft({ ...draft, provider: e.target.value as AirportProvider })}
                      className="w-full px-3 py-2 rounded-lg bg-[#0c0f15] border border-slate-700 text-sm text-slate-100"
                    >
                      {AIRPORT_PROVIDERS.map((p) => (
                        <option key={p.id} value={p.id}>
                          {p.label} — {p.badge === 'free' ? t('airport.badgeFree') : t('airport.badgeByoKey')}
                        </option>
                      ))}
                    </select>
                  </div>
                </div>

                {(provMeta?.badge === 'byo' || draft.provider === 'custom_feed') && (
                  <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
                    <div>
                      <label className="block text-xs text-slate-400 mb-1" htmlFor="a-key">{t('airport.apiKeyLabel')}</label>
                      <input
                        id="a-key"
                        type="password"
                        aria-label={t('airport.apiKeyLabel')}
                        value={draft.api_key || ''}
                        onChange={(e) => setDraft({ ...draft, api_key: e.target.value })}
                        className="w-full px-3 py-2 rounded-lg bg-[#0c0f15] border border-slate-700 text-sm text-slate-100"
                      />
                    </div>
                    <div>
                      <label className="block text-xs text-slate-400 mb-1" htmlFor="a-feed">{t('airport.customFeedUrl')}</label>
                      <input
                        id="a-feed"
                        aria-label={t('airport.customFeedUrl')}
                        value={draft.custom_feed_url}
                        onChange={(e) => setDraft({ ...draft, custom_feed_url: e.target.value })}
                        className="w-full px-3 py-2 rounded-lg bg-[#0c0f15] border border-slate-700 text-sm text-slate-100"
                      />
                    </div>
                  </div>
                )}

                <div className="grid grid-cols-2 md:grid-cols-4 gap-3">
                  <div>
                    <label className="block text-xs text-slate-400 mb-1" htmlFor="a-style">{t('airport.styleLabel')}</label>
                    <select
                      id="a-style"
                      aria-label={t('airport.styleLabel')}
                      value={draft.display_style}
                      onChange={(e) => setDraft({ ...draft, display_style: e.target.value as AirportDisplayStyle })}
                      className="w-full px-3 py-2 rounded-lg bg-[#0c0f15] border border-slate-700 text-xs text-slate-100"
                    >
                      <option value="splitflap">{t('airport.styleSplitFlap')}</option>
                      <option value="modern-fids">Modern FIDS</option>
                      <option value="hotel-concierge">Hotel Concierge</option>
                      <option value="compact">Compact</option>
                    </select>
                  </div>
                  <div>
                    <label className="block text-xs text-slate-400 mb-1" htmlFor="a-theme">{t('airport.themeLabel')}</label>
                    <select
                      id="a-theme"
                      aria-label={t('airport.themeLabel')}
                      value={draft.theme}
                      onChange={(e) => setDraft({ ...draft, theme: e.target.value as AirportTheme })}
                      className="w-full px-3 py-2 rounded-lg bg-[#0c0f15] border border-slate-700 text-xs text-slate-100"
                    >
                      <option value="solari-classic">Solari Classic</option>
                      <option value="solari-amber">Solari Amber</option>
                      <option value="midnight-terminal">Midnight Terminal</option>
                      <option value="daylight-concierge">Daylight Concierge</option>
                    </select>
                  </div>
                  <div>
                    <label className="block text-xs text-slate-400 mb-1" htmlFor="a-dir">{t('airport.directionLabel')}</label>
                    <select
                      id="a-dir"
                      aria-label={t('airport.directionLabel')}
                      value={draft.direction}
                      onChange={(e) => setDraft({ ...draft, direction: e.target.value as 'both' | 'departures' | 'arrivals' })}
                      className="w-full px-3 py-2 rounded-lg bg-[#0c0f15] border border-slate-700 text-xs text-slate-100"
                    >
                      <option value="both">{t('airport.dirBoth')}</option>
                      <option value="departures">{t('airport.dirDepartures')}</option>
                      <option value="arrivals">{t('airport.dirArrivals')}</option>
                    </select>
                  </div>
                  <div>
                    <label className="block text-xs text-slate-400 mb-1" htmlFor="a-loc">{t('airport.localeLabel')}</label>
                    <select
                      id="a-loc"
                      aria-label={t('airport.localeLabel')}
                      value={draft.default_locale}
                      onChange={(e) => setDraft({ ...draft, default_locale: e.target.value })}
                      className="w-full px-3 py-2 rounded-lg bg-[#0c0f15] border border-slate-700 text-xs text-slate-100"
                    >
                      {SUPPORTED_LOCALES.map((loc) => (
                        <option key={loc.code} value={loc.code}>
                          {loc.nativeLabel}
                        </option>
                      ))}
                    </select>
                  </div>
                </div>

                <div className="grid grid-cols-1 md:grid-cols-2 gap-3">
                  <input
                    aria-label={t('airport.hotelName')}
                    placeholder={t('airport.hotelName')}
                    value={draft.hotel_name}
                    onChange={(e) => setDraft({ ...draft, hotel_name: e.target.value })}
                    className="px-3 py-2 rounded-lg bg-[#0c0f15] border border-slate-700 text-xs text-slate-100"
                  />
                  <input
                    aria-label={t('airport.transferNote')}
                    placeholder={t('airport.transferNote')}
                    value={draft.hotel_transfer_note}
                    onChange={(e) => setDraft({ ...draft, hotel_transfer_note: e.target.value })}
                    className="px-3 py-2 rounded-lg bg-[#0c0f15] border border-slate-700 text-xs text-slate-100"
                  />
                </div>

                <div className="flex flex-wrap items-center justify-between gap-3 pt-2 border-t border-slate-800">
                  <label className="inline-flex items-center gap-2 text-xs text-slate-200">
                    <input
                      type="checkbox"
                      checked={draft.enable_flap_sound}
                      onChange={(e) => setDraft({ ...draft, enable_flap_sound: e.target.checked })}
                    />
                    <Volume2 className="w-3.5 h-3.5 text-amber-400" />
                    {t('airport.enableFlapSound')}
                  </label>
                  <div className="flex gap-2">
                    <button
                      type="button"
                      onClick={() => void handleDelete(draft.id)}
                      className="px-3 py-2 rounded-lg text-xs text-rose-300 hover:bg-rose-500/10 flex items-center gap-1"
                    >
                      <Trash2 className="w-3.5 h-3.5" />
                      {t('airport.deleteBtn')}
                    </button>
                    <button
                      type="button"
                      onClick={() => void handleSave()}
                      className="px-4 py-2 rounded-lg bg-blue-600 text-white text-xs font-semibold hover:bg-blue-500"
                    >
                      {t('airport.saveBtn')}
                    </button>
                  </div>
                </div>
              </div>

              {/* Manual Shuttle / VIP Flights */}
              <div className="bg-[#131821] border border-slate-800 rounded-xl p-5 space-y-3">
                <div className="text-xs font-semibold text-slate-200">{t('airport.manualFlightsTitle')}</div>
                <form onSubmit={handleAddManualFlight} className="grid grid-cols-2 sm:grid-cols-5 gap-2">
                  <input
                    required
                    aria-label={t('airport.flightCode')}
                    placeholder="VIP 01"
                    value={mfNum}
                    onChange={(e) => setMfNum(e.target.value)}
                    className="px-2.5 py-1.5 rounded-lg bg-[#0c0f15] border border-slate-700 text-xs text-slate-100"
                  />
                  <input
                    required
                    aria-label={t('airport.flightDestination')}
                    placeholder="TERMINAL 1"
                    value={mfCity}
                    onChange={(e) => setMfCity(e.target.value)}
                    className="px-2.5 py-1.5 rounded-lg bg-[#0c0f15] border border-slate-700 text-xs text-slate-100"
                  />
                  <input
                    aria-label={t('airport.flightTime')}
                    value={mfTime}
                    onChange={(e) => setMfTime(e.target.value)}
                    className="px-2.5 py-1.5 rounded-lg bg-[#0c0f15] border border-slate-700 text-xs text-slate-100"
                  />
                  <input
                    aria-label={t('airport.flightGate')}
                    value={mfGate}
                    onChange={(e) => setMfGate(e.target.value)}
                    className="px-2.5 py-1.5 rounded-lg bg-[#0c0f15] border border-slate-700 text-xs text-slate-100"
                  />
                  <button
                    type="submit"
                    className="px-3 py-1.5 rounded-lg bg-blue-600 text-white text-xs font-semibold hover:bg-blue-500"
                  >
                    {t('airport.addBtn')}
                  </button>
                </form>

                {manualFlights.length > 0 && (
                  <div className="divide-y divide-slate-800 border border-slate-800 rounded-lg">
                    {manualFlights.map((f) => (
                      <div key={f.id} className="flex items-center justify-between px-3 py-2 text-xs text-slate-200">
                        <span className="font-mono">{f.scheduled_time} · {f.flight_number} → {f.city} ({f.gate})</span>
                        <button
                          type="button"
                          aria-label="Remove manual flight"
                          onClick={() => void handleDeleteManualFlight(f.id)}
                          className="text-rose-300 hover:text-rose-200"
                        >
                          <Trash2 className="w-3.5 h-3.5" />
                        </button>
                      </div>
                    ))}
                  </div>
                )}
              </div>
            </section>
          )}
        </div>
      )}

      {showCreate && (
        <div className="fixed inset-0 z-50 bg-black/70 flex items-center justify-center p-4">
          <form
            onSubmit={handleCreate}
            className="w-full max-w-md bg-[#131821] border border-slate-700 rounded-2xl p-5 space-y-4"
          >
            <h2 className="text-base font-bold text-slate-100">{t('airport.newBoardBtn')}</h2>
            <input
              aria-label={t('airport.boardName')}
              placeholder={t('airport.boardName')}
              value={newName}
              onChange={(e) => setNewName(e.target.value)}
              className="w-full px-3 py-2 rounded-lg bg-[#0c0f15] border border-slate-700 text-sm text-slate-100"
            />
            <div className="grid grid-cols-3 gap-2">
              <input
                required
                aria-label="IATA"
                placeholder="MXP"
                value={newIATA}
                onChange={(e) => setNewIATA(e.target.value)}
                className="px-3 py-2 rounded-lg bg-[#0c0f15] border border-slate-700 text-sm text-slate-100 font-mono uppercase"
              />
              <input
                aria-label="Airport Name"
                placeholder="Milan Malpensa"
                value={newAirportName}
                onChange={(e) => setNewAirportName(e.target.value)}
                className="col-span-2 px-3 py-2 rounded-lg bg-[#0c0f15] border border-slate-700 text-sm text-slate-100"
              />
            </div>
            <select
              aria-label={t('airport.styleLabel')}
              value={newStyle}
              onChange={(e) => setNewStyle(e.target.value as AirportDisplayStyle)}
              className="w-full px-3 py-2 rounded-lg bg-[#0c0f15] border border-slate-700 text-sm text-slate-100"
            >
              <option value="splitflap">{t('airport.styleSplitFlap')}</option>
              <option value="modern-fids">Modern FIDS</option>
              <option value="hotel-concierge">Hotel Concierge</option>
              <option value="compact">Compact</option>
            </select>
            <select
              aria-label={t('airport.providerLabel')}
              value={newProvider}
              onChange={(e) => setNewProvider(e.target.value as AirportProvider)}
              className="w-full px-3 py-2 rounded-lg bg-[#0c0f15] border border-slate-700 text-sm text-slate-100"
            >
              {AIRPORT_PROVIDERS.map((p) => (
                <option key={p.id} value={p.id}>
                  {p.label}
                </option>
              ))}
            </select>
            <div className="flex justify-end gap-2">
              <button
                type="button"
                onClick={() => setShowCreate(false)}
                className="px-3 py-2 rounded-lg bg-[#0c0f15] border border-slate-700 text-xs text-slate-300"
              >
                {t('airport.cancelBtn')}
              </button>
              <button type="submit" className="px-4 py-2 rounded-lg bg-blue-600 text-white text-xs font-semibold">
                {t('airport.createBtn')}
              </button>
            </div>
          </form>
        </div>
      )}
    </div>
  );
}
