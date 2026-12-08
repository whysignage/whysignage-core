import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import * as apiModule from '../api';
import { MenuView } from '../components/MenuView';
import { I18nProvider } from '../i18n';
import type { MenuAnalytics, MenuVenue, MenuVenueDetail } from '../types';

const sampleVenue: MenuVenue = {
  id: 'mven-1',
  workspace_id: 'ws-1',
  slug: 'osteria-moderno',
  name: 'Osteria Moderno',
  tagline: 'Cucina & Aperitivo',
  description: '',
  timezone: 'Europe/Rome',
  currency: 'EUR',
  default_locale: 'it',
  status: 'open',
  ordering_enabled: true,
  require_table_code: false,
  public_base_url: 'https://menu.local',
  website_url: '',
  theme: 'dark',
  accent_color: '#2563eb',
  logo_media_id: '',
  cover_media_id: '',
  service_charge_cents: 0,
  tax_included: true,
  welcome_message: 'Benvenuti',
  board_footer: '',
  created_at: '2026-12-07T09:00:00Z',
  updated_at: '2026-12-07T09:00:00Z',
};

const sampleDetail: MenuVenueDetail = {
  venue: sampleVenue,
  categories: [
    {
      id: 'mcat-1',
      venue_id: 'mven-1',
      workspace_id: 'ws-1',
      name: 'Antipasti & Specialità',
      description: '',
      icon: '',
      sort_order: 1,
      visible: true,
      translations: {},
      created_at: '2026-12-07T09:00:00Z',
      updated_at: '2026-12-07T09:00:00Z',
    },
  ],
  items: [
    {
      id: 'mit-1',
      venue_id: 'mven-1',
      category_id: 'mcat-1',
      workspace_id: 'ws-1',
      sku: 'SPEC-01',
      name: 'Tagliere dello Chef',
      description: 'Selezione artigianale',
      price_cents: 1800,
      promo_price_cents: 1500,
      promo_label: 'In Evidenza',
      image_media_id: '',
      image_url: '',
      featured: true,
      available: true,
      calories: 0,
      prep_minutes: 12,
      allergens: ['gluten', 'milk'],
      dietary_tags: ['chef_special'],
      translations: {},
      sort_order: 1,
      created_at: '2026-12-07T09:00:00Z',
      updated_at: '2026-12-07T09:00:00Z',
    },
  ],
  tables: [
    {
      id: 'mtbl-1',
      venue_id: 'mven-1',
      workspace_id: 'ws-1',
      code: 'T01',
      name: 'Tavolo 1',
      area: 'Sala',
      seats: 4,
      active: true,
      created_at: '2026-12-07T09:00:00Z',
      updated_at: '2026-12-07T09:00:00Z',
    },
  ],
  promotions: [
    {
      id: 'mpro-1',
      venue_id: 'mven-1',
      workspace_id: 'ws-1',
      name: 'Happy Hour -20%',
      description: 'Tutti i giorni 18-20',
      badge_text: '-20%',
      promo_code: 'HAPPY20',
      discount_type: 'percent',
      discount_value: 20,
      applies_to: 'all',
      target_ids: [],
      min_order_cents: 0,
      highlight_on_board: true,
      active: true,
      starts_at: '',
      ends_at: '',
      created_at: '2026-12-07T09:00:00Z',
      updated_at: '2026-12-07T09:00:00Z',
    },
  ],
  orders: [
    {
      id: 'mord-1',
      venue_id: 'mven-1',
      workspace_id: 'ws-1',
      order_date: '2026-12-07',
      seq_number: 1,
      order_code: '#001',
      public_token: 'tok-ord-1',
      table_id: 'mtbl-1',
      table_code: 'T01',
      customer_name: 'Sara',
      customer_notes: '',
      locale: 'it',
      status: 'preparing',
      promo_code_used: 'HAPPY20',
      discount_id: 'mpro-1',
      discount_label: 'Happy Hour -20%',
      subtotal_cents: 3000,
      discount_cents: 600,
      service_charge_cents: 0,
      total_cents: 2400,
      payment_status: 'unpaid',
      items: [
        {
          id: 'moi-1',
          order_id: 'mord-1',
          venue_id: 'mven-1',
          workspace_id: 'ws-1',
          item_id: 'mit-1',
          item_name: 'Tagliere dello Chef',
          unit_price_cents: 1500,
          original_price_cents: 1800,
          quantity: 2,
          delivered_qty: 1,
          notes: '',
          created_at: '2026-12-07T09:05:00Z',
          updated_at: '2026-12-07T09:05:00Z',
        },
      ],
      created_at: '2026-12-07T09:05:00Z',
      updated_at: '2026-12-07T09:05:00Z',
    },
  ],
  stats: {
    order_date: '2026-12-07',
    pending_count: 0,
    preparing_count: 1,
    ready_count: 0,
    served_count: 0,
    paid_count: 0,
    total_orders: 1,
    net_revenue_cents: 2400,
    featured_count: 1,
    active_promos: 1,
  },
};

const sampleAnalytics: MenuAnalytics = {
  venue_id: 'mven-1',
  currency: 'EUR',
  date_from: '2026-12-07',
  date_to: '2026-12-07',
  total_orders: 1,
  cancelled_count: 0,
  gross_cents: 3000,
  discount_cents: 600,
  net_cents: 2400,
  avg_ticket_cents: 2400,
  items_ordered: 2,
  items_delivered: 1,
  top_items: [
    {
      item_id: 'mit-1',
      item_name: 'Tagliere dello Chef',
      qty_ordered: 2,
      qty_delivered: 1,
      revenue_cents: 3000,
    },
  ],
  orders: sampleDetail.orders,
};

describe('v2.33 MenuView Backoffice', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    vi.spyOn(apiModule.api, 'listMenuVenues').mockResolvedValue([sampleVenue]);
    vi.spyOn(apiModule.api, 'getMenuVenue').mockResolvedValue(sampleDetail);
    vi.spyOn(apiModule.api, 'updateMenuItem').mockResolvedValue({ ...sampleDetail.items[0], featured: false });
    vi.spyOn(apiModule.api, 'updateMenuOrderItemDelivery').mockResolvedValue(sampleDetail.orders[0]);
    vi.spyOn(apiModule.api, 'applyMenuOrderDiscount').mockResolvedValue(sampleDetail.orders[0]);
    vi.spyOn(apiModule.api, 'createMenuQuickPlaylist').mockResolvedValue({
      id: 'pl-m1',
      workspace_id: 'ws-1',
      name: 'Menu Monitor · Osteria Moderno',
      sync_enabled: false,
      epoch_anchor_ms: 0,
      items: [],
      created_at: '2026-12-07T09:00:00Z',
      updated_at: '2026-12-07T09:00:00Z',
    });
    vi.spyOn(apiModule.api, 'getMenuAnalytics').mockResolvedValue(sampleAnalytics);
  });

  afterEach(() => {
    vi.restoreAllMocks();
  });

  it('toggles featured highlight, tracks per-item delivery, exports downloadable QRs, website embed & analytics', async () => {
    render(
      <I18nProvider initialLocale="it">
        <MenuView media={[]} onRefresh={vi.fn()} onNotify={vi.fn()} />
      </I18nProvider>
    );

    await waitFor(() => {
      expect(screen.getByText('Tagliere dello Chef')).toBeInTheDocument();
    });

    // Toggle featured status on item
    fireEvent.click(screen.getByRole('button', { name: /In Evidenza/i }));
    await waitFor(() => {
      expect(apiModule.api.updateMenuItem).toHaveBeenCalledWith('mit-1', { featured: false });
    });

    // Live Orders tab -> mark +1 delivered & verify table badge
    fireEvent.click(screen.getByRole('button', { name: /Ordini & Tavoli Live/i }));
    await waitFor(() => {
      expect(screen.getByText('#001')).toBeInTheDocument();
    });
    expect(screen.getByText(/1\/2 consegnati/)).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: /Tutto consegnato/i }));
    await waitFor(() => {
      expect(apiModule.api.updateMenuOrderItemDelivery).toHaveBeenCalledWith('moi-1', { deliver_all: true });
    });

    // QR Code, Tavoli & Sito tab -> verify downloadable SVG, website link & embed iframe, quick playlist
    fireEvent.click(screen.getByRole('button', { name: /QR Code, Tavoli & Sito/i }));
    await waitFor(() => {
      expect(screen.getByRole('link', { name: /Scarica QR SVG/i })).toHaveAttribute(
        'href',
        '/api/v1/public/menu/osteria-moderno/qr.svg?locale=it&download=1'
      );
    });
    expect((screen.getByLabelText(/Codice Embed iframe/i) as HTMLInputElement).value).toContain('?embed=1');
    fireEvent.click(screen.getByRole('button', { name: /Crea Playlist Monitor 1-Clic/i }));
    await waitFor(() => {
      expect(apiModule.api.createMenuQuickPlaylist).toHaveBeenCalledWith('mven-1', {
        mode: 'featured',
        layout: 'fullscreen',
        locale: 'it',
      });
    });

    // Settings & Analytics tab
    fireEvent.click(screen.getByRole('button', { name: /Impostazioni & Analytics/i }));
    await waitFor(() => {
      expect(apiModule.api.getMenuAnalytics).toHaveBeenCalled();
      expect(screen.getByText('Tagliere dello Chef')).toBeInTheDocument();
    });
  });
});
