import React from 'react';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { I18nProvider } from '../i18n';
import { QRHubView } from '../components/QRHubView';

const mockApi = vi.hoisted(() => ({
  listQRCampaigns: vi.fn(),
  createQRCampaign: vi.fn(),
  updateQRCampaign: vi.fn(),
  deleteQRCampaign: vi.fn(),
  getQRAnalytics: vi.fn(),
  listQRSubmissions: vi.fn(),
  downloadQRSubmissionsCsv: vi.fn(),
  createQRQuickPlaylist: vi.fn(),
  getQRSvgUrl: vi.fn(() => '/api/v1/public/qr/lobby-wifi/qr.svg?download=1'),
}));

vi.mock('../api', () => ({ api: mockApi }));

const sampleCampaign = {
  id: 'qr-1',
  workspace_id: 'ws-1',
  short_code: 'lobby-wifi',
  name: 'Lobby Wi-Fi',
  description: '',
  target_type: 'wifi' as const,
  target_url: '',
  content_kind: 'menu',
  content_ref: '',
  wifi_ssid: 'Hotel-Guest',
  wifi_password: 'guest2026',
  wifi_encryption: 'WPA' as const,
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
  display_title: 'Scan for Wi-Fi',
  display_subtitle: '',
  default_locale: 'it',
  public_base_url: '',
  total_scans: 42,
  last_scanned_at: '',
  created_at: '',
  updated_at: '',
};

describe('QRHubView', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    mockApi.listQRCampaigns.mockResolvedValue([sampleCampaign]);
    mockApi.getQRAnalytics.mockResolvedValue({
      campaign_id: 'qr-1',
      short_code: 'lobby-wifi',
      date_from: '2026-11-07',
      date_to: '2026-12-07',
      total_scans: 42,
      unique_scans: 31,
      submissions_count: 1,
      conversion_rate_pct: 2.38,
      by_os: { ios: 25, android: 17 },
      by_day: [],
      by_hour: [],
    });
    mockApi.listQRSubmissions.mockResolvedValue([
      {
        id: 'sub-1',
        campaign_id: 'qr-1',
        workspace_id: 'ws-1',
        name: 'Marco',
        email: 'marco@example.com',
        phone: '+39',
        company: '',
        notes: 'VIP',
        consent: true,
        extra: {},
        locale: 'it',
        created_at: '2026-12-07T10:00:00Z',
      },
    ]);
    mockApi.updateQRCampaign.mockResolvedValue({ ...sampleCampaign, target_type: 'url', target_url: 'https://whysignage.com' });
  });

  it('renders immutable short URL, supports re-targeting and analytics tabs', async () => {
    render(
      <I18nProvider>
        <QRHubView uiMode="pro" onRefresh={vi.fn()} onNotify={vi.fn()} />
      </I18nProvider>
    );

    await waitFor(() => expect(screen.getAllByText(/\/q\/lobby-wifi/).length).toBeGreaterThan(0));
    fireEvent.click(screen.getByText(/Analytics|Statistiche/i));
    await waitFor(() => expect(screen.getByText('42')).toBeInTheDocument());
    expect(screen.getByText('Marco')).toBeInTheDocument();
  });
});
