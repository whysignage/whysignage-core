import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import * as apiModule from '../api';
import { MenuView } from '../components/MenuView';
import { QRHubView } from '../components/QRHubView';
import { QueueView } from '../components/QueueView';
import { I18nProvider } from '../i18n';
import type {
  MenuVenue,
  MenuVenueDetail,
  QRCampaign,
  QueueLocation,
  QueueLocationDetail,
} from '../types';

const baseVenue: MenuVenue = {
  id: 'mven-242',
  workspace_id: 'ws-1',
  slug: 'trattoria-242',
  name: 'Trattoria 242',
  tagline: '',
  description: '',
  timezone: 'Europe/Rome',
  currency: 'EUR',
  default_locale: 'en',
  status: 'open',
  ordering_enabled: true,
  require_table_code: false,
  public_base_url: '',
  website_url: '',
  theme: 'dark',
  accent_color: '#2563eb',
  logo_media_id: '',
  cover_media_id: '',
  service_charge_cents: 0,
  tax_included: true,
  welcome_message: '',
  board_footer: '',
  order_qr_mode: 'one_time_display',
  order_qr_ttl_sec: 180,
  order_session_ttl_sec: 900,
  static_access_token: 'mst_initial_242',
  created_at: '2026-12-08T10:00:00Z',
  updated_at: '2026-12-08T10:00:00Z',
};

const baseMenuDetail: MenuVenueDetail = {
  venue: baseVenue,
  categories: [],
  items: [],
  tables: [],
  promotions: [],
  orders: [],
  stats: {
    order_date: '2026-12-08',
    pending_count: 0,
    preparing_count: 0,
    ready_count: 0,
    served_count: 0,
    paid_count: 0,
    total_orders: 0,
    net_revenue_cents: 0,
    featured_count: 0,
    active_promos: 0,
  },
};

const baseQueueLoc: QueueLocation = {
  id: 'qloc-242',
  workspace_id: 'ws-1',
  slug: 'sportello-242',
  name: 'Sportello 242',
  description: '',
  timezone: 'Europe/Rome',
  default_locale: 'en',
  status: 'open',
  max_waiting: 50,
  avg_service_sec: 240,
  require_qr_token: true,
  qr_rotation_sec: 120,
  enable_sound: true,
  enable_tts: false,
  voice_locale: 'en',
  accent_color: '#2563eb',
  welcome_message: '',
  board_footer: '',
  auto_reset_daily: true,
  public_base_url: '',
  qr_security_mode: 'static_revocable',
  static_access_token: 'qst_initial_242',
  created_at: '2026-12-08T10:00:00Z',
  updated_at: '2026-12-08T10:00:00Z',
};

const baseQueueDetail: QueueLocationDetail = {
  location: baseQueueLoc,
  services: [],
  counters: [],
  waiting_tickets: [],
  active_tickets: [],
  recent_tickets: [],
  stats: {
    service_date: '2026-12-08',
    waiting_count: 0,
    active_count: 0,
    completed_count: 0,
    no_show_count: 0,
    cancelled_count: 0,
    total_issued: 0,
    avg_wait_sec: 0,
    avg_service_sec: 0,
  },
};

const baseCampaign: QRCampaign = {
  id: 'qr-242',
  workspace_id: 'ws-1',
  short_code: 'flyer-initial',
  name: 'Static Poster 242',
  description: '',
  target_type: 'url',
  target_url: 'https://example.com/menu',
  content_kind: 'menu',
  content_ref: '',
  wifi_ssid: '',
  wifi_password: '',
  wifi_encryption: 'WPA',
  wifi_hidden: false,
  vcard: { full_name: '', org: '', title: '', phone: '', email: '', website: '', address: '' },
  form_schema: {
    heading: 'Join',
    subheading: '',
    ask_name: true,
    ask_email: true,
    ask_phone: false,
    ask_company: false,
    ask_notes: false,
    consent_label: '',
    submit_label: '',
    success_copy: '',
    redirect_after: '',
  },
  utm_source: '',
  utm_medium: '',
  utm_campaign: '',
  active: true,
  expires_at: '',
  foreground_color: '#111827',
  background_color: '#ffffff',
  display_title: 'Poster',
  display_subtitle: '',
  default_locale: 'en',
  public_base_url: '',
  total_scans: 5,
  last_scanned_at: '',
  qr_mode: 'static_revocable',
  one_time_ttl_sec: 180,
  revoked_version: 1,
  created_at: '2026-12-08T10:00:00Z',
  updated_at: '2026-12-08T10:00:00Z',
};

describe('v2.42 QR anti-spam & staff-revocable static QR UI', () => {
  beforeEach(() => {
    localStorage.setItem('whysignage_locale', 'en');
  });

  afterEach(() => {
    vi.restoreAllMocks();
    localStorage.clear();
  });

  it('switches Menu venue between single-use and static-revocable QR and rotates static token', async () => {
    vi.spyOn(apiModule.api, 'listMenuVenues').mockResolvedValue([baseVenue]);
    vi.spyOn(apiModule.api, 'getMenuVenue').mockResolvedValue(baseMenuDetail);
    vi.spyOn(apiModule.api, 'getMenuAnalytics').mockResolvedValue({
      venue_id: 'mven-242',
      currency: 'EUR',
      date_from: '2026-12-01',
      date_to: '2026-12-08',
      total_orders: 0,
      cancelled_count: 0,
      gross_cents: 0,
      discount_cents: 0,
      net_cents: 0,
      avg_ticket_cents: 0,
      items_ordered: 0,
      items_delivered: 0,
      top_items: [],
      orders: [],
    });
    const rotateSpy = vi.spyOn(apiModule.api, 'rotateMenuStaticToken').mockResolvedValue({
      ...baseVenue,
      order_qr_mode: 'static_revocable',
      static_access_token: 'mst_rotated_999',
    });

    const onNotify = vi.fn();
    render(
      <I18nProvider>
        <MenuView media={[]} onNotify={onNotify} onRefresh={async () => {}} />
      </I18nProvider>
    );

    await waitFor(() => expect(screen.getByText(/Trattoria 242/)).toBeInTheDocument());
    fireEvent.click(screen.getByRole('button', { name: /settings|impostazioni/i }));

    const modeSelect = await screen.findByLabelText(/QR Security Mode/i);
    expect((modeSelect as HTMLSelectElement).value).toBe('one_time_display');

    fireEvent.change(modeSelect, { target: { value: 'static_revocable' } });
    fireEvent.click(screen.getByRole('button', { name: /Revoke & Regenerate Static QR/i }));
    fireEvent.click(screen.getByRole('button', { name: /Confirm Revoke/i }));

    await waitFor(() => expect(rotateSpy).toHaveBeenCalledWith('mven-242'));
    expect(onNotify).toHaveBeenCalled();
  });

  it('allows revoking Queue static QR token after confirmation', async () => {
    vi.spyOn(apiModule.api, 'listQueueLocations').mockResolvedValue([baseQueueLoc]);
    vi.spyOn(apiModule.api, 'getQueueLocation').mockResolvedValue(baseQueueDetail);
    vi.spyOn(apiModule.api, 'getQueueAnalytics').mockResolvedValue({
      location_id: 'qloc-242',
      date_from: '2026-12-01',
      date_to: '2026-12-08',
      total_issued: 0,
      waiting_now: 0,
      served_count: 0,
      no_show_count: 0,
      cancelled_count: 0,
      avg_wait_sec: 0,
      avg_service_sec: 0,
      by_service: [],
      by_counter: [],
      by_hour: [],
      tickets: [],
    });
    const rotateQueueSpy = vi.spyOn(apiModule.api, 'rotateQueueStaticToken').mockResolvedValue({
      ...baseQueueLoc,
      static_access_token: 'qst_rotated_999',
    });

    render(
      <I18nProvider>
        <QueueView onNotify={() => {}} onRefresh={async () => {}} />
      </I18nProvider>
    );

    await waitFor(() => expect(screen.getByText(/Sportello 242/)).toBeInTheDocument());
    const tabs = screen.getAllByRole('button');
    const settingsBtn = tabs.find((b) => /Configuration|Configurazione/i.test(b.textContent || ''));
    if (settingsBtn) fireEvent.click(settingsBtn);

    fireEvent.click(await screen.findByRole('button', { name: /Revoke & Regenerate Static QR/i }));
    fireEvent.click(screen.getByRole('button', { name: /Confirm Revoke/i }));

    await waitFor(() => expect(rotateQueueSpy).toHaveBeenCalledWith('qloc-242'));
  });

  it('rotates QR Hub static short code on demand', async () => {
    vi.spyOn(apiModule.api, 'listQRCampaigns').mockResolvedValue([baseCampaign]);
    vi.spyOn(apiModule.api, 'getQRAnalytics').mockResolvedValue({
      campaign_id: 'qr-242',
      short_code: 'flyer-initial',
      date_from: '2026-12-01',
      date_to: '2026-12-08',
      total_scans: 5,
      unique_scans: 5,
      submissions_count: 0,
      conversion_rate_pct: 0,
      by_os: {},
      by_day: [],
      by_hour: [],
    });
    vi.spyOn(apiModule.api, 'listQRSubmissions').mockResolvedValue([]);
    const rotateCodeSpy = vi.spyOn(apiModule.api, 'rotateQRCampaignCode').mockResolvedValue({
      ...baseCampaign,
      short_code: 'flyer-rotated',
      revoked_version: 2,
    });

    render(
      <I18nProvider>
        <QRHubView onNotify={() => {}} onRefresh={() => {}} />
      </I18nProvider>
    );

    await waitFor(() => expect(screen.getByText('Static Poster 242')).toBeInTheDocument());
    fireEvent.click(await screen.findByRole('button', { name: /Revoke & Regenerate Static QR/i }));
    fireEvent.click(screen.getByRole('button', { name: /Confirm Revoke/i }));

    await waitFor(() => expect(rotateCodeSpy).toHaveBeenCalledWith('qr-242'));
  });
});
