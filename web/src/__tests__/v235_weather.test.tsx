import React from 'react';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { I18nProvider } from '../i18n';
import { WeatherView } from '../components/WeatherView';

const mockApi = vi.hoisted(() => ({
  listWeatherConfigs: vi.fn(),
  createWeatherConfig: vi.fn(),
  updateWeatherConfig: vi.fn(),
  deleteWeatherConfig: vi.fn(),
  refreshWeatherConfig: vi.fn(),
  createWeatherQuickPlaylist: vi.fn(),
}));

vi.mock('../api', () => ({ api: mockApi }));

const sampleStation = {
  id: 'w-1',
  workspace_id: 'ws-1',
  slug: 'milan-lobby',
  name: 'Milan Lobby',
  city: 'Milano',
  country: 'IT',
  latitude: 45.4642,
  longitude: 9.19,
  timezone: 'Europe/Rome',
  provider: 'met_norway' as const,
  custom_endpoint: '',
  units: 'metric' as const,
  clock_format: '24h' as const,
  default_locale: 'it',
  layout: 'fullscreen' as const,
  theme: 'glass-dark' as const,
  accent_color: '#2563eb',
  background_color: '#0a0c10',
  show_hourly: true,
  show_daily: true,
  show_wind: true,
  show_humidity: true,
  show_pressure: false,
  show_uv: false,
  show_feels_like: true,
  cache_ttl_sec: 900,
  cached_snapshot: {
    provider: 'met_norway',
    attribution: 'MET Norway (CC BY 4.0 / NLOD)',
    fetched_at: '2026-12-07T12:00:00Z',
    condition: 'clear',
    temp_c: 21,
    feels_like_c: 21,
    humidity_pct: 50,
    wind_kmh: 12,
    wind_deg: 180,
    pressure_hpa: 1018,
    uv_index: 3,
    hourly: [],
    daily: [],
  },
  last_fetched_at: '2026-12-07T12:00:00Z',
  last_error: '',
  created_at: '',
  updated_at: '',
};

describe('WeatherView', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    mockApi.listWeatherConfigs.mockResolvedValue([sampleStation]);
    mockApi.refreshWeatherConfig.mockResolvedValue(sampleStation);
  });

  it('renders MET Norway snapshot and triggers manual refresh', async () => {
    render(
      <I18nProvider>
        <WeatherView onRefresh={vi.fn()} onNotify={vi.fn()} />
      </I18nProvider>
    );

    await waitFor(() => expect(screen.getByText(/Milano — 21°C/)).toBeInTheDocument());
    fireEvent.click(screen.getByText(/Fetch Live Data|Aggiorna Dati Live/i));
    await waitFor(() => expect(mockApi.refreshWeatherConfig).toHaveBeenCalledWith('w-1'));
  });
});
