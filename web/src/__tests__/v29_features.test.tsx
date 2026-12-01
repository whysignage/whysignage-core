import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { DataBoundView } from '../components/DataBoundView';
import { FleetMapView } from '../components/FleetMapView';
import { OverridesView } from '../components/OverridesView';
import { PlaylistsView } from '../components/PlaylistsView';
import { I18nProvider, useI18n } from '../i18n';
import { api } from '../api';

vi.mock('maplibre-gl', () => ({
  Map: vi.fn(function () {
    return {
      on: vi.fn(),
      remove: vi.fn(),
      addSource: vi.fn(),
      addLayer: vi.fn(),
      getSource: vi.fn(),
      getZoom: vi.fn(() => 12),
      flyTo: vi.fn(),
      fitBounds: vi.fn(),
      addControl: vi.fn(),
    };
  }),
  Marker: vi.fn(function () {
    const inst = {
      setLngLat: () => inst,
      addTo: () => inst,
      remove: vi.fn(),
    };
    return inst;
  }),
  NavigationControl: vi.fn(),
  LngLatBounds: vi.fn(function () {
    return { extend: vi.fn().mockReturnThis() };
  }),
}));

vi.mock('../api', async () => {
  const actual = await vi.importActual<typeof import('../api')>('../api');
  return {
    ...actual,
    api: {
      ...actual.api,
      createOverride: vi.fn().mockResolvedValue({ id: 'ov-v29' }),
      listDeviceEvents: vi.fn().mockResolvedValue([]),
      getScreenshot: vi.fn().mockResolvedValue(null),
      listDataBoundSources: vi.fn().mockResolvedValue([]),
      createDataBoundSource: vi.fn().mockResolvedValue({
        id: 'db-v29',
        name: 'Menu Cloud',
        kind: 'google_sheets',
        url: 'https://docs.google.com/spreadsheets/d/abc/edit',
        root_path: '',
        cached_rows_json: '[]',
        last_sync_at: '',
        last_error: '',
      }),
    },
  };
});

const HebrewProbe = () => {
  const { t, dir, setLocale } = useI18n();
  return (
    <div>
      <span data-testid="dir-val">{dir}</span>
      <span>{t('nav.devices')}</span>
      <button type="button" onClick={() => setLocale('he')}>
        SwitchHE
      </button>
    </div>
  );
};

describe('v2.9 Planned Features Completion', () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  it('supports Hebrew (he) RTL i18n in I18nProvider', () => {
    const { container } = render(
      <I18nProvider initialLocale="it">
        <HebrewProbe />
      </I18nProvider>
    );

    expect(screen.getByTestId('dir-val')).toHaveTextContent('ltr');
    fireEvent.click(screen.getByRole('button', { name: 'SwitchHE' }));
    expect(screen.getByTestId('dir-val')).toHaveTextContent('rtl');
    expect(screen.getByText('מכשירים')).toBeInTheDocument();
    expect(container.querySelector('[dir="rtl"]')).not.toBeNull();
  });

  it('PlaylistsView adds live stream items (RTSP/HLS) directly to playlist', () => {
    const onRefresh = vi.fn().mockResolvedValue(undefined);
    const onNotify = vi.fn();
    render(
      <PlaylistsView
        playlists={[]}
        media={[]}
        onRefresh={onRefresh}
        onNotify={onNotify}
      />
    );

    fireEvent.change(screen.getByLabelText('URL Streaming Live'), {
      target: { value: 'rtsp://cam.local/entrance' },
    });
    fireEvent.click(screen.getByRole('button', { name: /\+ Stream/i }));

    expect(screen.getByText(/\[stream\] rtsp:\/\/cam\.local\/entrance/)).toBeInTheDocument();
  });

  it('OverridesView infers media_type, supports target device & single time window', async () => {
    const onRefresh = vi.fn().mockResolvedValue(undefined);
    const onNotify = vi.fn();
    render(
      <OverridesView
        overrides={[]}
        media={[
          {
            id: 'med-vid',
            workspace_id: 'ws-1',
            filename: 'spot-estate.mp4',
            mime_type: 'video/mp4',
            size_bytes: 2048,
            duration_ms: 15000,
            sha256_hash: 'abc',
            created_at: '',
          },
        ]}
        devices={[
          {
            id: 'dev-1',
            workspace_id: 'ws-1',
            name: 'Lobby 4K',
            hostname: 'lobby',
            os_type: 'linux',
            resolution: '3840x2160',
            app_version: '2.9.0',
            pairing_status: 'approved',
            pub_ed25519: 'pk',
            status: 'online',
            telemetry_json: '{}',
            created_at: '',
          },
        ]}
        onRefresh={onRefresh}
        onNotify={onNotify}
      />
    );

    fireEvent.change(screen.getByPlaceholderText(/Nome \(es\. Promo Pranzo/i), {
      target: { value: 'Spot Video Unico' },
    });
    const selects = screen.getAllByRole('combobox');
    // Select recurrence '' ("Singola")
    fireEvent.change(selects[2], { target: { value: '' } });

    fireEvent.change(screen.getByLabelText('Inizio finestra singola'), {
      target: { value: '2026-12-01T10:00' },
    });
    fireEvent.change(screen.getByLabelText('Fine finestra singola'), {
      target: { value: '2026-12-01T10:30' },
    });
    fireEvent.change(screen.getByLabelText('Dispositivo Target Override'), {
      target: { value: 'dev-1' },
    });
    fireEvent.change(screen.getByLabelText('Seleziona Media Override'), {
      target: { value: 'med-vid' },
    });

    fireEvent.click(screen.getByRole('button', { name: 'Salva Override' }));

    await waitFor(() =>
      expect(api.createOverride).toHaveBeenCalledWith(
        expect.objectContaining({
          name: 'Spot Video Unico',
          media_id: 'med-vid',
          media_type: 'video',
          target_device_ids: ['dev-1'],
          start_time_utc: expect.stringMatching(/T/),
          end_time_utc: expect.stringMatching(/T/),
        })
      )
    );
  });

  it('FleetMapView quick override dispatches real Priority 1/2/3 override with window', async () => {
    const onRefresh = vi.fn().mockResolvedValue(undefined);
    const onNotify = vi.fn();
    render(
      <FleetMapView
        features={[
          {
            type: 'Feature',
            geometry: { type: 'Point', coordinates: [9.19, 45.4642] },
            properties: {
              device_id: 'dev-map-1',
              name: 'Vetrina Centro',
              os_type: 'linux',
              status: 'online',
              health_color: 'green',
              warnings: [],
              location_label: 'Milano',
              has_gps: true,
              ota_channel: 'stable',
              template_id: 'tpl-1',
              last_heartbeat: '2026-11-28T20:00:00Z',
              last_screenshot_at: '',
              telemetry: {},
            },
          },
        ]}
        onRefresh={onRefresh}
        onNotify={onNotify}
      />
    );

    fireEvent.change(screen.getByLabelText('Titolo Override Rapido'), {
      target: { value: 'Promo Flash' },
    });
    fireEvent.change(screen.getByLabelText('Priorità Override Rapido'), {
      target: { value: '2' },
    });
    fireEvent.change(screen.getByLabelText('Contenuto o URL Override Rapido'), {
      target: { value: 'https://promo.local/flash' },
    });
    fireEvent.change(screen.getByLabelText('Durata Override Minuti'), {
      target: { value: '20' },
    });

    fireEvent.click(screen.getByRole('button', { name: 'Attiva Override Immediato' }));

    await waitFor(() =>
      expect(api.createOverride).toHaveBeenCalledWith(
        expect.objectContaining({
          name: 'Promo Flash',
          priority: 2,
          media_type: 'web',
          url: 'https://promo.local/flash',
          target_device_ids: ['dev-map-1'],
          start_time_utc: expect.stringMatching(/T/),
          end_time_utc: expect.stringMatching(/T/),
        })
      )
    );
  });

  it('DataBoundView configures google_sheets and json_rest root_path + HTTP headers', async () => {
    const onNotify = vi.fn();
    render(<DataBoundView onNotify={onNotify} />);

    fireEvent.change(screen.getByLabelText('Nome fonte dati'), {
      target: { value: 'API Menu' },
    });
    fireEvent.change(screen.getByLabelText('Tipo fonte dati'), {
      target: { value: 'json_rest' },
    });
    fireEvent.change(screen.getByLabelText('URL fonte dati'), {
      target: { value: 'https://api.example.com/menu' },
    });
    fireEvent.change(screen.getByLabelText('Root Path JSON'), {
      target: { value: 'data.items' },
    });
    fireEvent.change(screen.getByLabelText('Header HTTP Data-Bound'), {
      target: { value: 'Authorization: Bearer tok-123' },
    });

    fireEvent.click(screen.getByRole('button', { name: 'Aggiungi' }));

    await waitFor(() =>
      expect(api.createDataBoundSource).toHaveBeenCalledWith(
        expect.objectContaining({
          name: 'API Menu',
          kind: 'json_rest',
          url: 'https://api.example.com/menu',
          root_path: 'data.items',
          headers: { Authorization: 'Bearer tok-123' },
        })
      )
    );

    // Confirm google_sheets option exists
    expect(screen.getByRole('option', { name: 'Google Sheets (URL)' })).toBeInTheDocument();
  });
});
