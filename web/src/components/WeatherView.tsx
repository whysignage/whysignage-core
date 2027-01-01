import React, { useCallback, useEffect, useMemo, useState } from 'react';
import {
  CloudSun,
  ExternalLink,
  Monitor,
  Plus,
  RefreshCw,
  Thermometer,
  Trash2,
  Wind,
} from 'lucide-react';
import { api } from '../api';
import { SUPPORTED_LOCALES, useI18n } from '../i18n';
import type { WeatherConfig, WeatherLayout, WeatherProvider, WeatherTheme } from '../types';

interface Props {
  refreshSignal?: number;
  onRefresh: () => void;
  onNotify: (kind: 'ok' | 'err', msg: string) => void;
}

const PROVIDER_META: Array<{ id: WeatherProvider; label: string; badge: 'free' | 'byo' }> = [
  { id: 'met_norway', label: 'MET Norway (CC BY 4.0)', badge: 'free' },
  { id: 'bright_sky', label: 'DWD Bright Sky (Open Data)', badge: 'free' },
  { id: 'noaa', label: 'NOAA / NWS (US Public Domain)', badge: 'free' },
  { id: 'openweathermap', label: 'OpenWeatherMap (BYO Key)', badge: 'byo' },
  { id: 'weatherapi', label: 'WeatherAPI.com (BYO Key)', badge: 'byo' },
  { id: 'tomorrow_io', label: 'Tomorrow.io (BYO Key)', badge: 'byo' },
  { id: 'open_meteo_commercial', label: 'Open-Meteo Commercial / Self-Hosted', badge: 'byo' },
  { id: 'accuweather', label: 'AccuWeather (BYO Key)', badge: 'byo' },
  { id: 'visual_crossing', label: 'Visual Crossing (BYO Key)', badge: 'byo' },
];

export function WeatherView({ refreshSignal = 0, onRefresh, onNotify }: Props) {
  const { t } = useI18n();
  const [configs, setConfigs] = useState<WeatherConfig[]>([]);
  const [selectedId, setSelectedId] = useState('');
  const [draft, setDraft] = useState<WeatherConfig | null>(null);
  const [loading, setLoading] = useState(true);
  const [showCreate, setShowCreate] = useState(false);

  const [newName, setNewName] = useState('');
  const [newCity, setNewCity] = useState('Milano');
  const [newCountry, setNewCountry] = useState('IT');
  const [newLat, setNewLat] = useState('45.4642');
  const [newLon, setNewLon] = useState('9.1900');
  const [newProvider, setNewProvider] = useState<WeatherProvider>('met_norway');

  const selected = useMemo(
    () => configs.find((c) => c.id === selectedId) || configs[0] || null,
    [configs, selectedId]
  );

  const loadConfigs = useCallback(async () => {
    setLoading(true);
    try {
      const list = await api.listWeatherConfigs();
      setConfigs(list);
      if (list.length > 0) {
        setSelectedId((prev) => (prev && list.some((x) => x.id === prev) ? prev : list[0].id));
      }
    } catch (e) {
      onNotify('err', `${t('weather.loadError')}: ${(e as Error).message}`);
    } finally {
      setLoading(false);
    }
  }, [onNotify, t]);

  useEffect(() => {
    void loadConfigs();
  }, [loadConfigs, refreshSignal]);

  useEffect(() => {
    setDraft(selected ? structuredClone(selected) : null);
  }, [selected]);

  const handleCreate = async (ev: React.FormEvent) => {
    ev.preventDefault();
    try {
      const created = await api.createWeatherConfig({
        name: newName.trim() || `${newCity.trim()} Weather`,
        city: newCity.trim(),
        country: newCountry.trim(),
        latitude: Number(newLat) || 45.4642,
        longitude: Number(newLon) || 9.19,
        provider: newProvider,
        units: 'metric',
        layout: 'fullscreen',
        theme: 'glass-dark',
        default_locale: 'it',
      });
      setConfigs((prev) => [created, ...prev]);
      setSelectedId(created.id);
      setShowCreate(false);
      setNewName('');
      onNotify('ok', t('weather.created'));
      onRefresh();
    } catch (e) {
      onNotify('err', (e as Error).message);
    }
  };

  const handleSave = async () => {
    if (!draft) return;
    try {
      const updated = await api.updateWeatherConfig(draft.id, draft);
      setConfigs((prev) => prev.map((c) => (c.id === updated.id ? updated : c)));
      setDraft(structuredClone(updated));
      onNotify('ok', t('weather.saved'));
      onRefresh();
    } catch (e) {
      onNotify('err', (e as Error).message);
    }
  };

  const handleFetchNow = async () => {
    if (!draft) return;
    try {
      const refreshed = await api.refreshWeatherConfig(draft.id);
      setConfigs((prev) => prev.map((c) => (c.id === refreshed.id ? refreshed : c)));
      setDraft(structuredClone(refreshed));
      onNotify('ok', t('weather.refreshed'));
    } catch (e) {
      onNotify('err', (e as Error).message);
    }
  };

  const handleQuickPlaylist = async () => {
    if (!draft) return;
    try {
      await api.createWeatherQuickPlaylist(draft.id, { locale: draft.default_locale, layout: draft.layout });
      onNotify('ok', t('weather.playlistCreated'));
      onRefresh();
    } catch (e) {
      onNotify('err', (e as Error).message);
    }
  };

  const handleDelete = async (id: string) => {
    try {
      await api.deleteWeatherConfig(id);
      setConfigs((prev) => prev.filter((c) => c.id !== id));
      setSelectedId('');
      onNotify('ok', t('weather.deleted'));
      onRefresh();
    } catch (e) {
      onNotify('err', (e as Error).message);
    }
  };

  const providerMeta = PROVIDER_META.find((p) => p.id === (draft?.provider || 'met_norway'));

  return (
    <div className="space-y-5">
      <div className="flex flex-wrap items-center justify-between gap-3 bg-[#131821] border border-slate-800 rounded-xl p-4">
        <div>
          <h1 className="text-xl font-bold text-slate-100 flex items-center gap-2">
            <CloudSun className="w-5 h-5 text-blue-400" />
            {t('weather.title')}
          </h1>
          <p className="text-xs text-slate-400 mt-1">{t('weather.subtitle')}</p>
        </div>
        <div className="flex items-center gap-2">
          <button
            type="button"
            onClick={() => void loadConfigs()}
            className="px-3 py-2 rounded-lg bg-[#0c0f15] border border-slate-700 text-slate-200 text-xs font-medium hover:bg-slate-800 flex items-center gap-1.5"
          >
            <RefreshCw className="w-3.5 h-3.5" />
            {t('weather.refresh')}
          </button>
          <button
            type="button"
            onClick={() => setShowCreate(true)}
            className="px-3.5 py-2 rounded-lg bg-blue-600 text-white text-xs font-semibold hover:bg-blue-500 flex items-center gap-1.5"
          >
            <Plus className="w-4 h-4" />
            {t('weather.newStationBtn')}
          </button>
        </div>
      </div>

      {loading && configs.length === 0 ? (
        <div className="bg-[#131821] border border-slate-800 rounded-xl p-8 text-center text-sm text-slate-400">
          {t('weather.loading')}
        </div>
      ) : configs.length === 0 ? (
        <div className="bg-[#131821] border border-slate-800 rounded-xl p-8 text-center space-y-3">
          <p className="text-sm text-slate-300">{t('weather.emptyState')}</p>
          <button
            type="button"
            onClick={() => setShowCreate(true)}
            className="px-4 py-2 rounded-lg bg-blue-600 text-white text-xs font-semibold hover:bg-blue-500 inline-flex items-center gap-1.5"
          >
            <Plus className="w-4 h-4" />
            {t('weather.newStationBtn')}
          </button>
        </div>
      ) : (
        <div className="grid grid-cols-1 lg:grid-cols-12 gap-5">
          <aside className="lg:col-span-4 space-y-2">
            {configs.map((c) => (
              <button
                key={c.id}
                type="button"
                onClick={() => setSelectedId(c.id)}
                className={`w-full text-left p-3.5 rounded-xl border transition ${
                  draft?.id === c.id ? 'bg-[#172133] border-blue-500/70' : 'bg-[#131821] border-slate-800 hover:border-slate-700'
                }`}
              >
                <div className="flex items-center justify-between gap-2">
                  <span className="font-semibold text-sm text-slate-100 truncate">{c.name}</span>
                  <span className="text-[10px] px-2 py-0.5 rounded-full bg-slate-800 text-slate-300">{c.provider}</span>
                </div>
                <div className="mt-1 flex items-center justify-between text-xs text-slate-400">
                  <span>{c.city}{c.country ? `, ${c.country}` : ''}</span>
                  <span className="ws-kpi-num">{c.layout}</span>
                </div>
              </button>
            ))}
          </aside>

          {draft && (
            <section className="lg:col-span-8 space-y-4">
              {/* Live Snapshot Preview */}
              <div className="bg-[#131821] border border-slate-800 rounded-xl p-4 flex flex-wrap items-center justify-between gap-4">
                <div className="flex items-center gap-4">
                  <Thermometer className="w-8 h-8 text-amber-400" />
                  <div>
                    <div className="text-sm font-bold text-slate-100">
                      {draft.city} — {draft.cached_snapshot ? `${Math.round(draft.cached_snapshot.temp_c)}°C` : '--°C'}
                    </div>
                    <div className="text-xs text-slate-400 flex items-center gap-3 mt-0.5">
                      <span>{draft.cached_snapshot?.attribution || providerMeta?.label}</span>
                      {draft.cached_snapshot && (
                        <span className="inline-flex items-center gap-1">
                          <Wind className="w-3.5 h-3.5" />
                          {Math.round(draft.cached_snapshot.wind_kmh)} km/h
                        </span>
                      )}
                    </div>
                  </div>
                </div>
                <div className="flex flex-wrap gap-2">
                  <button
                    type="button"
                    onClick={() => void handleFetchNow()}
                    className="px-3 py-1.5 rounded-lg bg-[#0c0f15] border border-slate-700 text-xs text-slate-200 hover:bg-slate-800 flex items-center gap-1.5"
                  >
                    <RefreshCw className="w-3.5 h-3.5" />
                    {t('weather.fetchNowBtn')}
                  </button>
                  <a
                    href={`/weather/board/${encodeURIComponent(draft.slug)}?locale=${encodeURIComponent(draft.default_locale)}`}
                    target="_blank"
                    rel="noreferrer"
                    className="px-3 py-1.5 rounded-lg bg-[#0c0f15] border border-slate-700 text-xs text-slate-200 hover:bg-slate-800 flex items-center gap-1.5"
                  >
                    <ExternalLink className="w-3.5 h-3.5" />
                    {t('weather.openBoardBtn')}
                  </a>
                  <button
                    type="button"
                    onClick={() => void handleQuickPlaylist()}
                    className="px-3 py-1.5 rounded-lg bg-blue-600 text-white text-xs font-semibold hover:bg-blue-500 flex items-center gap-1.5"
                  >
                    <Monitor className="w-3.5 h-3.5" />
                    {t('weather.quickPlaylistBtn')}
                  </button>
                </div>
              </div>

              {/* Config Form */}
              <div className="bg-[#131821] border border-slate-800 rounded-xl p-5 space-y-4">
                <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
                  <div>
                    <label className="block text-xs text-slate-400 mb-1" htmlFor="w-name">{t('weather.stationName')}</label>
                    <input
                      id="w-name"
                      aria-label={t('weather.stationName')}
                      value={draft.name}
                      onChange={(e) => setDraft({ ...draft, name: e.target.value })}
                      className="w-full px-3 py-2 rounded-lg bg-[#0c0f15] border border-slate-700 text-sm text-slate-100"
                    />
                  </div>
                  <div>
                    <label className="block text-xs text-slate-400 mb-1" htmlFor="w-prov">{t('weather.providerLabel')}</label>
                    <select
                      id="w-prov"
                      aria-label={t('weather.providerLabel')}
                      value={draft.provider}
                      onChange={(e) => setDraft({ ...draft, provider: e.target.value as WeatherProvider })}
                      className="w-full px-3 py-2 rounded-lg bg-[#0c0f15] border border-slate-700 text-sm text-slate-100"
                    >
                      {PROVIDER_META.map((p) => (
                        <option key={p.id} value={p.id}>
                          {p.label} — {p.badge === 'free' ? t('weather.badgeFreeCommercial') : t('weather.badgeByoKey')}
                        </option>
                      ))}
                    </select>
                  </div>
                </div>

                {providerMeta?.badge === 'byo' && (
                  <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
                    <div>
                      <label className="block text-xs text-slate-400 mb-1" htmlFor="w-key">{t('weather.apiKeyLabel')}</label>
                      <input
                        id="w-key"
                        type="password"
                        aria-label={t('weather.apiKeyLabel')}
                        value={draft.api_key || ''}
                        onChange={(e) => setDraft({ ...draft, api_key: e.target.value })}
                        placeholder="BYO API Key"
                        className="w-full px-3 py-2 rounded-lg bg-[#0c0f15] border border-slate-700 text-sm text-slate-100"
                      />
                    </div>
                    <div>
                      <label className="block text-xs text-slate-400 mb-1" htmlFor="w-ep">{t('weather.customEndpoint')}</label>
                      <input
                        id="w-ep"
                        aria-label={t('weather.customEndpoint')}
                        value={draft.custom_endpoint}
                        onChange={(e) => setDraft({ ...draft, custom_endpoint: e.target.value })}
                        placeholder="https://..."
                        className="w-full px-3 py-2 rounded-lg bg-[#0c0f15] border border-slate-700 text-sm text-slate-100"
                      />
                    </div>
                  </div>
                )}

                <div className="grid grid-cols-2 md:grid-cols-4 gap-3">
                  <div>
                    <label className="block text-xs text-slate-400 mb-1" htmlFor="w-city">{t('weather.cityLabel')}</label>
                    <input
                      id="w-city"
                      aria-label={t('weather.cityLabel')}
                      value={draft.city}
                      onChange={(e) => setDraft({ ...draft, city: e.target.value })}
                      className="w-full px-3 py-2 rounded-lg bg-[#0c0f15] border border-slate-700 text-xs text-slate-100"
                    />
                  </div>
                  <div>
                    <label className="block text-xs text-slate-400 mb-1" htmlFor="w-lat">{t('weather.latLabel')}</label>
                    <input
                      id="w-lat"
                      type="number"
                      step="0.0001"
                      aria-label={t('weather.latLabel')}
                      value={draft.latitude}
                      onChange={(e) => setDraft({ ...draft, latitude: Number(e.target.value) })}
                      className="w-full px-3 py-2 rounded-lg bg-[#0c0f15] border border-slate-700 text-xs text-slate-100"
                    />
                  </div>
                  <div>
                    <label className="block text-xs text-slate-400 mb-1" htmlFor="w-lon">{t('weather.lonLabel')}</label>
                    <input
                      id="w-lon"
                      type="number"
                      step="0.0001"
                      aria-label={t('weather.lonLabel')}
                      value={draft.longitude}
                      onChange={(e) => setDraft({ ...draft, longitude: Number(e.target.value) })}
                      className="w-full px-3 py-2 rounded-lg bg-[#0c0f15] border border-slate-700 text-xs text-slate-100"
                    />
                  </div>
                  <div>
                    <label className="block text-xs text-slate-400 mb-1" htmlFor="w-ttl">{t('weather.cacheTtl')}</label>
                    <input
                      id="w-ttl"
                      type="number"
                      aria-label={t('weather.cacheTtl')}
                      value={draft.cache_ttl_sec}
                      onChange={(e) => setDraft({ ...draft, cache_ttl_sec: Number(e.target.value) })}
                      className="w-full px-3 py-2 rounded-lg bg-[#0c0f15] border border-slate-700 text-xs text-slate-100"
                    />
                  </div>
                </div>

                <div className="grid grid-cols-2 md:grid-cols-4 gap-3">
                  <div>
                    <label className="block text-xs text-slate-400 mb-1" htmlFor="w-layout">{t('weather.layoutLabel')}</label>
                    <select
                      id="w-layout"
                      aria-label={t('weather.layoutLabel')}
                      value={draft.layout}
                      onChange={(e) => setDraft({ ...draft, layout: e.target.value as WeatherLayout })}
                      className="w-full px-3 py-2 rounded-lg bg-[#0c0f15] border border-slate-700 text-xs text-slate-100"
                    >
                      <option value="fullscreen">{t('console.templateeditor.fullScreen')}</option>
                      <option value="card">{t('panel.card')}</option>
                      <option value="sidebar">{t('console.easymode.sidebar')}</option>
                      <option value="ticker">{t('console.templateeditor.ticker')}</option>
                      <option value="forecast-wall">{t('panel.forecast')}</option>
                    </select>
                  </div>
                  <div>
                    <label className="block text-xs text-slate-400 mb-1" htmlFor="w-theme">{t('weather.themeLabel')}</label>
                    <select
                      id="w-theme"
                      aria-label={t('weather.themeLabel')}
                      value={draft.theme}
                      onChange={(e) => setDraft({ ...draft, theme: e.target.value as WeatherTheme })}
                      className="w-full px-3 py-2 rounded-lg bg-[#0c0f15] border border-slate-700 text-xs text-slate-100"
                    >
                      <option value="glass-dark">{t('panel.glass')}</option>
                      <option value="broadcast-navy">{t('panel.navy')}</option>
                      <option value="daylight">{t('panel.light')}</option>
                      <option value="minimal-mono">{t('panel.mono')}</option>
                    </select>
                  </div>
                  <div>
                    <label className="block text-xs text-slate-400 mb-1" htmlFor="w-units">{t('weather.unitsLabel')}</label>
                    <select
                      id="w-units"
                      aria-label={t('weather.unitsLabel')}
                      value={draft.units}
                      onChange={(e) => setDraft({ ...draft, units: e.target.value as 'metric' | 'imperial' })}
                      className="w-full px-3 py-2 rounded-lg bg-[#0c0f15] border border-slate-700 text-xs text-slate-100"
                    >
                      <option value="metric">°C / km/h</option>
                      <option value="imperial">°F / mph</option>
                    </select>
                  </div>
                  <div>
                    <label className="block text-xs text-slate-400 mb-1" htmlFor="w-loc">{t('weather.localeLabel')}</label>
                    <select
                      id="w-loc"
                      aria-label={t('weather.localeLabel')}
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

                <div className="flex flex-wrap gap-4 text-xs text-slate-300 pt-2 border-t border-slate-800">
                  {(
                    [
                      ['show_hourly', t('weather.toggleHourly')],
                      ['show_daily', t('weather.toggleDaily')],
                      ['show_wind', t('weather.toggleWind')],
                      ['show_humidity', t('weather.toggleHumidity')],
                      ['show_pressure', t('weather.togglePressure')],
                      ['show_uv', t('weather.toggleUv')],
                    ] as const
                  ).map(([k, lbl]) => (
                    <label key={k} className="inline-flex items-center gap-1.5">
                      <input
                        type="checkbox"
                        checked={Boolean(draft[k])}
                        onChange={(e) => setDraft({ ...draft, [k]: e.target.checked })}
                      />
                      {lbl}
                    </label>
                  ))}
                </div>

                <div className="flex justify-between items-center pt-2">
                  <button
                    type="button"
                    onClick={() => void handleDelete(draft.id)}
                    className="px-3 py-2 rounded-lg text-xs text-rose-300 hover:bg-rose-500/10 flex items-center gap-1"
                  >
                    <Trash2 className="w-3.5 h-3.5" />
                    {t('weather.deleteBtn')}
                  </button>
                  <button
                    type="button"
                    onClick={() => void handleSave()}
                    className="px-4 py-2 rounded-lg bg-blue-600 text-white text-xs font-semibold hover:bg-blue-500"
                  >
                    {t('weather.saveBtn')}
                  </button>
                </div>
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
            <h2 className="text-base font-bold text-slate-100">{t('weather.newStationBtn')}</h2>
            <input
              aria-label={t('weather.stationName')}
              placeholder={t('weather.stationName')}
              value={newName}
              onChange={(e) => setNewName(e.target.value)}
              className="w-full px-3 py-2 rounded-lg bg-[#0c0f15] border border-slate-700 text-sm text-slate-100"
            />
            <div className="grid grid-cols-3 gap-2">
              <input
                required
                aria-label={t('weather.cityLabel')}
                placeholder="City"
                value={newCity}
                onChange={(e) => setNewCity(e.target.value)}
                className="col-span-2 px-3 py-2 rounded-lg bg-[#0c0f15] border border-slate-700 text-sm text-slate-100"
              />
              <input
                aria-label="Country"
                placeholder="IT"
                value={newCountry}
                onChange={(e) => setNewCountry(e.target.value)}
                className="px-3 py-2 rounded-lg bg-[#0c0f15] border border-slate-700 text-sm text-slate-100"
              />
            </div>
            <div className="grid grid-cols-2 gap-2">
              <input
                aria-label={t('weather.latLabel')}
                value={newLat}
                onChange={(e) => setNewLat(e.target.value)}
                className="px-3 py-2 rounded-lg bg-[#0c0f15] border border-slate-700 text-sm text-slate-100"
              />
              <input
                aria-label={t('weather.lonLabel')}
                value={newLon}
                onChange={(e) => setNewLon(e.target.value)}
                className="px-3 py-2 rounded-lg bg-[#0c0f15] border border-slate-700 text-sm text-slate-100"
              />
            </div>
            <select
              aria-label={t('weather.providerLabel')}
              value={newProvider}
              onChange={(e) => setNewProvider(e.target.value as WeatherProvider)}
              className="w-full px-3 py-2 rounded-lg bg-[#0c0f15] border border-slate-700 text-sm text-slate-100"
            >
              {PROVIDER_META.map((p) => (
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
                {t('weather.cancelBtn')}
              </button>
              <button type="submit" className="px-4 py-2 rounded-lg bg-blue-600 text-white text-xs font-semibold">
                {t('weather.createBtn')}
              </button>
            </div>
          </form>
        </div>
      )}
    </div>
  );
}
