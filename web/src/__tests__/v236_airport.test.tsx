import React from 'react';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { I18nProvider } from '../i18n';
import { AirportFidsView } from '../components/AirportFidsView';

const mockApi = vi.hoisted(() => ({
  searchAirportDirectory: vi.fn(),
  listAirportBoards: vi.fn(),
  createAirportBoard: vi.fn(),
  updateAirportBoard: vi.fn(),
  deleteAirportBoard: vi.fn(),
  refreshAirportBoard: vi.fn(),
  listAirportManualFlights: vi.fn(),
  createAirportManualFlight: vi.fn(),
  deleteAirportManualFlight: vi.fn(),
  createAirportQuickPlaylist: vi.fn(),
}));

vi.mock('../api', () => ({ api: mockApi }));

const sampleBoard = {
  id: 'ab-1',
  workspace_id: 'ws-1',
  slug: 'hotel-solari',
  name: 'Hotel Solari FIDS',
  airport_iata: 'MXP',
  airport_icao: 'LIMC',
  airport_name: 'Milan Malpensa Airport',
  timezone: 'Europe/Rome',
  direction: 'both' as const,
  provider: 'demo' as const,
  custom_feed_url: '',
  display_style: 'splitflap' as const,
  theme: 'solari-classic' as const,
  accent_color: '#f59e0b',
  background_color: '#0a0c10',
  hotel_name: 'Grand Hotel Airport',
  hotel_transfer_note: 'Shuttle every 20 min',
  default_locale: 'it',
  max_rows: 10,
  rotation_sec: 15,
  enable_flap_sound: true,
  columns: ['time', 'flight', 'airline', 'city', 'gate', 'status'],
  cache_ttl_sec: 180,
  last_fetched_at: '',
  last_error: '',
  created_at: '',
  updated_at: '',
};

describe('AirportFidsView', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    mockApi.listAirportBoards.mockResolvedValue([sampleBoard]);
    mockApi.listAirportManualFlights.mockResolvedValue([]);
    mockApi.refreshAirportBoard.mockResolvedValue(sampleBoard);
  });

  it('renders Solari Split-Flap board and syncs flights', async () => {
    render(
      <I18nProvider>
        <AirportFidsView onRefresh={vi.fn()} onNotify={vi.fn()} />
      </I18nProvider>
    );

    await waitFor(() => expect(screen.getByText(/MXP · Milan Malpensa Airport/)).toBeInTheDocument());
    fireEvent.click(screen.getByText(/Sync Flights Now|Sincronizza Voli/i));
    await waitFor(() => expect(mockApi.refreshAirportBoard).toHaveBeenCalledWith('ab-1'));
  });
});
