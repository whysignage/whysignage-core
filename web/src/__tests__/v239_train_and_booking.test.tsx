import React from 'react';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { I18nProvider } from '../i18n';
import { TrainFidsView } from '../components/TrainFidsView';
import { QueueBookingPanel } from '../components/QueueBookingPanel';

const mockApi = vi.hoisted(() => ({
  getEntitlements: vi.fn(),
  searchTrainDirectory: vi.fn(),
  listTrainBoards: vi.fn(),
  createTrainBoard: vi.fn(),
  updateTrainBoard: vi.fn(),
  deleteTrainBoard: vi.fn(),
  refreshTrainBoard: vi.fn(),
  listTrainManualEntries: vi.fn(),
  createTrainManualEntry: vi.fn(),
  deleteTrainManualEntry: vi.fn(),
  createTrainQuickPlaylist: vi.fn(),
  getQueueBookingConfig: vi.fn(),
  updateQueueBookingConfig: vi.fn(),
  createQueueEmbedToken: vi.fn(),
  listQueueCalendarExceptions: vi.fn(),
  upsertQueueCalendarException: vi.fn(),
  deleteQueueCalendarException: vi.fn(),
  listQueueAppointments: vi.fn(),
  checkInQueueAppointment: vi.fn(),
  updateQueueAppointmentStatus: vi.fn(),
}));

vi.mock('../api', () => ({ api: mockApi }));

const sampleTrainBoard = {
  id: 'trb-1',
  workspace_id: 'ws-1',
  slug: 'hotel-centrale',
  name: 'Hotel Centrale Solari',
  station_code: 'Milano Centrale',
  station_name: 'Milano Centrale',
  country: 'IT',
  operator_name: 'FS / SBB EC',
  timezone: 'Europe/Rome',
  direction: 'both',
  provider: 'swiss_opendata',
  custom_feed_url: '',
  display_style: 'splitflap',
  theme: 'solari-classic',
  accent_color: '#f59e0b',
  background_color: '#090b0f',
  hotel_name: 'Grand Hotel Centrale',
  hotel_transfer_note: '4 min walk',
  default_locale: 'it',
  max_rows: 12,
  rotation_sec: 15,
  enable_flap_sound: true,
  columns: ['time', 'train', 'destination', 'platform', 'status'],
  cache_ttl_sec: 180,
  payload_sha256: 'sha256demo123',
  last_fetched_at: '',
  last_error: '',
  created_at: '',
  updated_at: '',
};

const sampleQueueLocation = {
  id: 'qloc-1',
  workspace_id: 'ws-1',
  slug: 'studio-centrale',
  name: 'Studio Centrale',
  description: '',
  timezone: 'Europe/Rome',
  default_locale: 'it',
  status: 'open' as const,
  max_waiting: 50,
  avg_service_sec: 300,
  require_qr_token: true,
  qr_rotation_sec: 120,
  enable_sound: true,
  enable_tts: false,
  voice_locale: 'it',
  accent_color: '#2563eb',
  welcome_message: '',
  board_footer: '',
  auto_reset_daily: true,
  public_base_url: 'https://queue.example.com',
  created_at: '',
  updated_at: '',
};

describe('v2.39–v2.40 TrainFidsView & QueueBookingPanel', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    mockApi.getEntitlements.mockResolvedValue({
      context: { deployment_mode: 'self_hosted', plan_tier: 'free_selfhosted', active_addons: [], override_flags: {} },
      features: {},
    });
    mockApi.searchTrainDirectory.mockResolvedValue([]);
    mockApi.listTrainBoards.mockResolvedValue([sampleTrainBoard]);
    mockApi.listTrainManualEntries.mockResolvedValue([]);
    mockApi.refreshTrainBoard.mockResolvedValue(sampleTrainBoard);

    mockApi.getQueueBookingConfig.mockResolvedValue({
      location_id: 'qloc-1',
      workspace_id: 'ws-1',
      enabled: true,
      booking_mode: 'time_window',
      slot_duration_min: 30,
      buffer_min: 0,
      max_bookings_per_slot: 2,
      min_notice_min: 30,
      max_advance_days: 30,
      checkin_window_before_min: 30,
      checkin_window_after_min: 15,
      weekly_schedule: [{ day_of_week: 1, open: true, ranges: [{ start: '09:00', end: '13:00' }] }],
      allowed_embed_origins: 'https://clinic.example.com',
      require_app_signature: true,
      has_embed_secret: true,
      auto_confirm: true,
      require_email: true,
      require_phone: false,
      privacy_notice_url: '',
      welcome_note: '',
      created_at: '',
      updated_at: '',
    });
    mockApi.listQueueCalendarExceptions.mockResolvedValue([]);
    mockApi.listQueueAppointments.mockResolvedValue([
      {
        id: 'qapt-1',
        location_id: 'qloc-1',
        service_id: 'qsvc-1',
        service_name: 'Visita',
        workspace_id: 'ws-1',
        reference_code: 'BK-99X42A',
        appointment_date: '2026-12-08',
        slot_start: '09:00',
        slot_end: '09:30',
        booking_mode: 'time_window',
        status: 'confirmed',
        customer_name: 'Giulia Bianchi',
        customer_email: 'giulia@example.com',
        customer_phone: '',
        customer_note: '',
        locale: 'it',
        source: 'embed',
        external_ref: '',
        ticket_id: '',
        checked_in_at: '',
        cancelled_at: '',
        created_at: '',
        updated_at: '',
      },
    ]);
    mockApi.createQueueEmbedToken.mockResolvedValue({
      embed_token: 'v1.9999999999.abc.def',
      expires_at: '2026-12-08T10:00:00Z',
      direct_url: 'https://queue.example.com/queue/book/studio-centrale',
      embed_url: 'https://queue.example.com/queue/book/studio-centrale?embed=1',
      iframe_snippet: '<iframe src="https://queue.example.com/queue/book/studio-centrale?embed=1"></iframe>',
      app_headers: { 'X-WhySignage-Embed-Token': 'v1.9999999999.abc.def' },
    });
  });

  it('renders TrainFidsView and refreshes station board', async () => {
    render(
      <I18nProvider>
        <TrainFidsView onRefresh={vi.fn()} onNotify={vi.fn()} />
      </I18nProvider>
    );

    await waitFor(() => expect(screen.getAllByText('Hotel Centrale Solari').length).toBeGreaterThan(0));
    fireEvent.click(await screen.findByText(/Aggiorna Ora|Refresh Now/i));
    await waitFor(() => expect(mockApi.refreshTrainBoard).toHaveBeenCalledWith('trb-1'));
  });

  it('renders QueueBookingPanel with embed token generator and 1-click check-in', async () => {
    mockApi.checkInQueueAppointment.mockResolvedValue({
      appointment: { id: 'qapt-1', status: 'checked_in' },
      ticket: { ticket: { ticket_code: 'V001' } },
    });

    render(
      <I18nProvider>
        <QueueBookingPanel
          location={sampleQueueLocation}
          onRefreshQueue={vi.fn()}
          onNotify={vi.fn()}
        />
      </I18nProvider>
    );

    await waitFor(() => expect(screen.getByText('BK-99X42A')).toBeInTheDocument());
    fireEvent.click(screen.getByText(/Genera Token Embed|Generate Embed \/ App Token/i));
    await waitFor(() => expect(mockApi.createQueueEmbedToken).toHaveBeenCalledWith('qloc-1', { ttl_minutes: 120 }));

    fireEvent.click(screen.getByText(/Check-in in Coda|Check-in to Queue/i));
    await waitFor(() => expect(mockApi.checkInQueueAppointment).toHaveBeenCalledWith('qapt-1'));
  });
});
