import { render, screen, fireEvent, waitFor } from '@testing-library/react';
import { vi, describe, it, expect, beforeEach } from 'vitest';
import { MediaView } from '../components/MediaView';
import { OverridesView } from '../components/OverridesView';
import { DevicesView } from '../components/DevicesView';
import { FleetMapView } from '../components/FleetMapView';
import { AnalyticsOtaView } from '../components/AnalyticsOtaView';
import { PlaylistsView } from '../components/PlaylistsView';
import { I18nProvider } from '../i18n';
import { api } from '../api';

vi.mock('maplibre-gl', () => ({
  Map: vi.fn(function () {
    return {
      on: vi.fn(),
      remove: vi.fn(),
      addSource: vi.fn(),
      addLayer: vi.fn(),
      getSource: vi.fn(),
    };
  }),
  Marker: vi.fn(function () {
    return {
      setLngLat: vi.fn().mockReturnThis(),
      addTo: vi.fn().mockReturnThis(),
      remove: vi.fn(),
    };
  }),
}));

vi.mock('../api', async () => {
  const actual = await vi.importActual<typeof import('../api')>('../api');
  return {
    ...actual,
    api: {
      ...actual.api,
      uploadHTML5Zip: vi.fn().mockResolvedValue({
        asset: { id: 'med-zip1', filename: 'widget.zip', mime_type: 'application/vnd.whysignage.html5+zip' },
        entrypoint_url: '/api/v1/media/html5/med-zip1/index.html',
        device_entrypoint_url: '/api/v1/device/html5/med-zip1/index.html',
        files_count: 3,
      }),
      createTemplateSchedule: vi.fn().mockResolvedValue({ id: 'tsc-1' }),
      deleteTemplateSchedule: vi.fn().mockResolvedValue(undefined),
      getDeviceConfig: vi.fn().mockResolvedValue({
        device_id: 'dev-1',
        rotation_degrees: 0,
        master_volume: 100,
        bandwidth_kbps: 0,
        screenshot_interval_sec: 300,
        resolution: '1920x1080',
        ntp_server: 'pool.ntp.org',
      }),
      updateDeviceConfig: vi.fn().mockResolvedValue({}),
      getDevicePowerSchedule: vi.fn().mockResolvedValue({
        on_hhmm: '08:00',
        off_hhmm: '20:00',
        enabled: false,
      }),
      updateDevicePowerSchedule: vi.fn().mockResolvedValue({}),
      getScreenshot: vi.fn().mockRejectedValue(new Error('none')),
      createOverride: vi.fn().mockResolvedValue({ id: 'ov-99' }),
      createPlaylist: vi.fn().mockResolvedValue({ id: 'pl-1' }),
    },
  };
});

describe('v1.4.0 complete specification web UI workflows', () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  it('uploads an offline HTML5 .ZIP package in MediaView', async () => {
    const onRefresh = vi.fn().mockResolvedValue(undefined);
    render(<MediaView media={[]} onRefresh={onRefresh} onNotify={vi.fn()} />);

    const input = screen.getByLabelText('Upload HTML5 ZIP') as HTMLInputElement;
    const file = new File([new Uint8Array([0x50, 0x4b, 0x03, 0x04, 0x00, 0x00])], 'interactive.zip', {
      type: 'application/zip',
    });
    fireEvent.change(input, { target: { files: [file] } });

    await waitFor(() => expect(api.uploadHTML5Zip).toHaveBeenCalledWith(file));
  });

  it('creates a template-switching dayparting schedule in OverridesView', async () => {
    render(
      <I18nProvider>
        <OverridesView
          overrides={[]}
          media={[]}
          templates={[
            {
              id: 'tpl-lunch',
              workspace_id: 'ws-1',
              name: 'Menu Pranzo',
              width: 1920,
              height: 1080,
              zones: [],
              created_at: '2026-11-26T00:00:00Z',
              updated_at: '2026-11-26T00:00:00Z',
            },
          ]}
          devices={[]}
          templateSchedules={[]}
          onRefresh={vi.fn().mockResolvedValue(undefined)}
          onNotify={vi.fn()}
        />
      </I18nProvider>
    );

    fireEvent.change(screen.getByLabelText('Nome Fascia Template'), {
      target: { value: 'Pranzo Lobby' },
    });
    fireEvent.change(screen.getByLabelText('Template Dayparting'), {
      target: { value: 'tpl-lunch' },
    });
    fireEvent.change(screen.getByLabelText('Inizio Template HH:MM'), {
      target: { value: '12:00' },
    });
    fireEvent.change(screen.getByLabelText('Fine Template HH:MM'), {
      target: { value: '14:30' },
    });
    fireEvent.click(screen.getByText('Aggiungi Fascia'));

    await waitFor(() =>
      expect(api.createTemplateSchedule).toHaveBeenCalledWith(
        expect.objectContaining({
          name: 'Pranzo Lobby',
          template_id: 'tpl-lunch',
          start_hhmm: '12:00',
          end_hhmm: '14:30',
        })
      )
    );
  });

  it('saves resolution and custom NTP server in DevicesView remote config', async () => {
    render(
      <DevicesView
        workspace={null}
        devices={[
          {
            id: 'dev-1',
            workspace_id: 'ws-1',
            name: 'Lobby 4K',
            hostname: 'lobby-4k',
            os_type: 'linux',
            resolution: '3840x2160',
            app_version: '1.4.0',
            pairing_status: 'approved',
            pub_ed25519: '',
            status: 'online',
            telemetry_json: '{}',
            created_at: '2026-11-26T00:00:00Z',
          },
        ]}
        groups={[]}
        templates={[]}
        tokens={[]}
        onRefresh={vi.fn().mockResolvedValue(undefined)}
        onNotify={vi.fn()}
      />
    );

    fireEvent.click(screen.getByText('Config Remota'));
    await waitFor(() => expect(screen.getByLabelText('Risoluzione Target')).toBeTruthy());

    fireEvent.change(screen.getByLabelText('Risoluzione Target'), {
      target: { value: '3840x2160' },
    });
    fireEvent.change(screen.getByLabelText('Server NTP'), {
      target: { value: 'ntp.corp.local' },
    });
    fireEvent.click(screen.getByText('Salva Config'));

    await waitFor(() =>
      expect(api.updateDeviceConfig).toHaveBeenCalledWith(
        'dev-1',
        expect.objectContaining({
          resolution: '3840x2160',
          ntp_server: 'ntp.corp.local',
        })
      )
    );
  });

  it('displays SoC temperature & latency telemetry in FleetMapView and triggers quick override', async () => {
    render(
      <I18nProvider>
        <FleetMapView
          features={[
            {
              type: 'Feature',
              geometry: { type: 'Point', coordinates: [9.19, 45.46] },
              properties: {
                device_id: 'dev-1',
                name: 'Hall Display',
                os_type: 'linux',
                status: 'online',
                health_color: 'yellow',
                warnings: ['high_temp'],
                location_label: 'Milano',
                has_gps: true,
                ota_channel: 'stable',
                template_id: 'tpl-1',
                last_heartbeat: '',
                last_screenshot_at: '',
                telemetry: {
                  cpu_percent: 42,
                  memory_free_mb: 1024,
                  soc_temp_c: 78.5,
                  net_latency_ms: 19,
                },
              },
            },
          ]}
          canPreview={false}
          canStream={false}
          onRefresh={vi.fn().mockResolvedValue(undefined)}
          onNotify={vi.fn()}
        />
      </I18nProvider>
    );

    expect(screen.getByText('Temp SoC: 78.5°C')).toBeTruthy();
    expect(screen.getByText('Latenza: 19 ms')).toBeTruthy();
    fireEvent.click(screen.getByText('Attiva Override Immediato'));

    await waitFor(() =>
      expect(api.createOverride).toHaveBeenCalledWith(
        expect.objectContaining({
          target_device_ids: ['dev-1'],
          priority: 2,
        })
      )
    );
  });

  it('renders zone touch heatmap and wayfinder/deeplink ranking in AnalyticsOtaView', () => {
    render(
      <I18nProvider>
        <AnalyticsOtaView
          popRecords={[]}
          otaReleases={[]}
          interactions={{
            total_events: 15,
            avg_session_ms: 4200,
            by_zone: { wayfinder: 9, sidebar: 6 },
            by_deeplink: { 'wayfinder://bldg-1/poi-gate': 9 },
          }}
          onRefresh={vi.fn().mockResolvedValue(undefined)}
          onNotify={vi.fn()}
        />
      </I18nProvider>
    );

    expect(screen.getByText('Heatmap Zone Interattive')).toBeTruthy();
    expect(screen.getByText('wayfinder://bldg-1/poi-gate')).toBeTruthy();
  });

  it('adds slide transition option to playlist items in PlaylistsView', async () => {
    render(
      <PlaylistsView
        playlists={[]}
        media={[]}
        onRefresh={vi.fn().mockResolvedValue(undefined)}
        onNotify={vi.fn()}
      />
    );

    fireEvent.change(screen.getByPlaceholderText('es. Promo Ingresso Sync'), {
      target: { value: 'Slide Promo' },
    });
    fireEvent.change(screen.getByLabelText('Transizione Elemento'), {
      target: { value: 'slide' },
    });
    fireEvent.change(screen.getByPlaceholderText('https://... (pagina web/widget)'), {
      target: { value: 'https://example.com' },
    });
    fireEvent.click(screen.getByText('+ Web'));
    fireEvent.click(screen.getByText('Salva Playlist'));

    await waitFor(() =>
      expect(api.createPlaylist).toHaveBeenCalledWith(
        expect.objectContaining({
          name: 'Slide Promo',
          items: [expect.objectContaining({ transition: 'slide' })],
        })
      )
    );
  });
});
