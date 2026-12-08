import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import * as apiModule from '../api';
import { QueueView } from '../components/QueueView';
import { I18nProvider } from '../i18n';
import type { QueueAnalytics, QueueLocation, QueueLocationDetail } from '../types';

const sampleLoc: QueueLocation = {
  id: 'qloc-1',
  workspace_id: 'ws-1',
  slug: 'farmacia-centrale',
  name: 'Farmacia Centrale',
  description: '',
  timezone: 'Europe/Rome',
  default_locale: 'it',
  status: 'open',
  max_waiting: 0,
  avg_service_sec: 240,
  require_qr_token: false,
  qr_rotation_sec: 120,
  enable_sound: true,
  enable_tts: false,
  voice_locale: 'it',
  accent_color: '#2563eb',
  welcome_message: 'Benvenuti',
  board_footer: '',
  auto_reset_daily: true,
  public_base_url: 'https://signage.local',
  created_at: '2026-12-07T09:00:00Z',
  updated_at: '2026-12-07T09:00:00Z',
};

const sampleDetail: QueueLocationDetail = {
  location: sampleLoc,
  services: [
    {
      id: 'qsvc-1',
      location_id: 'qloc-1',
      workspace_id: 'ws-1',
      code: 'A',
      name: 'Banco Farmaci',
      description: '',
      color: '#2563eb',
      priority_weight: 0,
      estimated_service_sec: 240,
      active: true,
      sort_order: 1,
      next_seq: 3,
      last_reset_date: '2026-12-07',
      waiting_count: 1,
      estimated_wait_sec: 240,
      created_at: '2026-12-07T09:00:00Z',
      updated_at: '2026-12-07T09:00:00Z',
    },
  ],
  counters: [
    {
      id: 'qcnt-1',
      location_id: 'qloc-1',
      workspace_id: 'ws-1',
      code: '1',
      name: 'Sportello 1',
      service_ids: [],
      status: 'open',
      operator_user_id: '',
      current_ticket_id: 'qtkt-cur',
      current_ticket: {
        id: 'qtkt-cur',
        location_id: 'qloc-1',
        service_id: 'qsvc-1',
        workspace_id: 'ws-1',
        service_date: '2026-12-07',
        seq_number: 2,
        ticket_code: 'A002',
        public_token: 'tok-2',
        status: 'called',
        priority: 0,
        customer_name: 'Marco',
        customer_note: '',
        locale: 'it',
        counter_id: 'qcnt-1',
        counter_name: 'Sportello 1',
        called_by_user_id: 'u-1',
        recall_count: 0,
        service_code: 'A',
        service_name: 'Banco Farmaci',
        service_color: '#2563eb',
        created_at: '2026-12-07T09:05:00Z',
        called_at: '2026-12-07T09:08:00Z',
        updated_at: '2026-12-07T09:08:00Z',
      },
      created_at: '2026-12-07T09:00:00Z',
      updated_at: '2026-12-07T09:00:00Z',
    },
  ],
  waiting_tickets: [
    {
      id: 'qtkt-wait',
      location_id: 'qloc-1',
      service_id: 'qsvc-1',
      workspace_id: 'ws-1',
      service_date: '2026-12-07',
      seq_number: 3,
      ticket_code: 'A003',
      public_token: 'tok-3',
      status: 'waiting',
      priority: 0,
      customer_name: 'Lucia',
      customer_note: '',
      locale: 'it',
      counter_id: '',
      counter_name: '',
      called_by_user_id: '',
      recall_count: 0,
      service_code: 'A',
      service_name: 'Banco Farmaci',
      service_color: '#2563eb',
      created_at: '2026-12-07T09:07:00Z',
      updated_at: '2026-12-07T09:07:00Z',
    },
  ],
  active_tickets: [],
  recent_tickets: [],
  stats: {
    service_date: '2026-12-07',
    waiting_count: 1,
    active_count: 1,
    completed_count: 4,
    no_show_count: 1,
    cancelled_count: 0,
    total_issued: 7,
    avg_wait_sec: 150,
    avg_service_sec: 210,
  },
};

const sampleAnalytics: QueueAnalytics = {
  location_id: 'qloc-1',
  date_from: '2026-12-07',
  date_to: '2026-12-07',
  total_issued: 7,
  waiting_now: 1,
  served_count: 4,
  no_show_count: 1,
  cancelled_count: 0,
  avg_wait_sec: 150,
  avg_service_sec: 210,
  by_service: [
    {
      service_id: 'qsvc-1',
      code: 'A',
      name: 'Banco Farmaci',
      color: '#2563eb',
      total_issued: 7,
      waiting_count: 1,
      served_count: 4,
      no_show_count: 1,
      cancelled_count: 0,
      avg_wait_sec: 150,
      avg_service_sec: 210,
    },
  ],
  by_counter: [],
  by_hour: [],
  tickets: [],
};

describe('v2.32 QueueView Backoffice', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    vi.spyOn(apiModule.api, 'listQueueLocations').mockResolvedValue([sampleLoc]);
    vi.spyOn(apiModule.api, 'getQueueLocation').mockResolvedValue(sampleDetail);
    vi.spyOn(apiModule.api, 'callNextQueueTicket').mockResolvedValue({ ...sampleDetail.waiting_tickets[0], status: 'called', ticket_code: 'A003' });
    vi.spyOn(apiModule.api, 'recallQueueTicket').mockResolvedValue({ ...sampleDetail.counters[0].current_ticket!, recall_count: 1 });
    vi.spyOn(apiModule.api, 'completeQueueTicket').mockResolvedValue({ ...sampleDetail.counters[0].current_ticket!, status: 'completed' });
    vi.spyOn(apiModule.api, 'issueQueueTicket').mockResolvedValue({
      ticket: { ...sampleDetail.waiting_tickets[0], ticket_code: 'A004' },
      location: sampleLoc,
      service: sampleDetail.services[0],
      position_ahead: 1,
      estimated_wait_sec: 240,
      updated_at: '2026-12-07T09:10:00Z',
    });
    vi.spyOn(apiModule.api, 'createQueueQuickPlaylist').mockResolvedValue({
      id: 'pl-q1',
      workspace_id: 'ws-1',
      name: 'Elimina Code · Farmacia Centrale',
      sync_enabled: false,
      epoch_anchor_ms: 0,
      items: [],
      created_at: '2026-12-07T09:00:00Z',
      updated_at: '2026-12-07T09:00:00Z',
    });
    vi.spyOn(apiModule.api, 'getQueueAnalytics').mockResolvedValue(sampleAnalytics);
  });

  afterEach(() => {
    vi.restoreAllMocks();
  });

  it('renders live desk, calls next ticket, recalls, issues walk-in, and opens Display QR & Analytics', async () => {
    const onNotify = vi.fn();
    render(
      <I18nProvider initialLocale="it">
        <QueueView onRefresh={vi.fn()} onNotify={onNotify} />
      </I18nProvider>
    );

    await waitFor(() => {
      expect(screen.getByText('A002')).toBeInTheDocument();
    });
    expect(screen.getByText('A003')).toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: /Chiama Prossimo/i }));
    await waitFor(() => {
      expect(apiModule.api.callNextQueueTicket).toHaveBeenCalledWith('qcnt-1', undefined);
    });

    fireEvent.click(screen.getByRole('button', { name: /Richiama/i }));
    await waitFor(() => {
      expect(apiModule.api.recallQueueTicket).toHaveBeenCalledWith('qtkt-cur');
    });

    fireEvent.click(screen.getByRole('button', { name: /Emetti numero ora/i }));
    await waitFor(() => {
      expect(apiModule.api.issueQueueTicket).toHaveBeenCalledWith('qloc-1', expect.objectContaining({ service_id: 'qsvc-1' }));
    });

    // Switch to Display & QR tab and create quick playlist
    fireEvent.click(screen.getByRole('button', { name: /Display & QR/i }));
    await waitFor(() => {
      expect(screen.getByRole('button', { name: /Crea Playlist Tabellone/i })).toBeInTheDocument();
    });
    fireEvent.click(screen.getByRole('button', { name: /Crea Playlist Tabellone/i }));
    await waitFor(() => {
      expect(apiModule.api.createQueueQuickPlaylist).toHaveBeenCalledWith('qloc-1', { layout: 'fullscreen', locale: 'it' });
    });

    // Switch to Analytics tab
    fireEvent.click(screen.getByRole('button', { name: /Analytics & SLA/i }));
    await waitFor(() => {
      expect(apiModule.api.getQueueAnalytics).toHaveBeenCalled();
      expect(screen.getByText(/Banco Farmaci/)).toBeInTheDocument();
    });
  });
});
