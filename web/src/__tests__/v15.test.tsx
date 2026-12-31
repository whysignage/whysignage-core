import { render, screen, fireEvent, waitFor } from '@testing-library/react';
import { vi, describe, it, expect, beforeEach } from 'vitest';
import { TemplateEditorView } from '../components/TemplateEditorView';
import { FleetMapView } from '../components/FleetMapView';
import { DevicesView } from '../components/DevicesView';
import { WayfinderEditorView } from '../components/WayfinderEditorView';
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

vi.mock('react-konva', () => ({
  Stage: ({ children }: { children?: React.ReactNode }) => <div data-testid="konva-stage">{children}</div>,
  Layer: ({ children }: { children?: React.ReactNode }) => <div>{children}</div>,
  Rect: () => null,
  Line: () => null,
  Circle: () => null,
  Text: ({ text }: { text?: string }) => <div>{text}</div>,
  Group: ({ children }: { children?: React.ReactNode }) => <div>{children}</div>,
  Transformer: () => null,
}));

vi.mock('../api', async () => {
  const actual = await vi.importActual<typeof import('../api')>('../api');
  return {
    ...actual,
    api: {
      ...actual.api,
      geocodeAddress: vi.fn().mockResolvedValue({
        lat: 45.4642,
        lng: 9.1914,
        display_name: 'Duomo di Milano',
      }),
      listDeviceEvents: vi.fn().mockResolvedValue([
        {
          id: 'aud-1',
          actor_id: 'dev-1',
          action: 'TAMPER_DETECTED',
          target_type: 'device',
          target_id: 'dev-1',
          severity: 'critical',
          details_json: '{}',
          created_at: '2026-11-26T17:00:00Z',
        },
      ]),
      sendDeviceCommand: vi.fn().mockResolvedValue({ status: 'sent' }),
      getScreenshot: vi.fn().mockRejectedValue(new Error('none')),
      listWayfinderBuildings: vi.fn().mockResolvedValue([
        {
          id: 'bldg-1',
          workspace_id: 'ws-1',
          name: 'Centro Commerciale',
          default_locale: 'it',
          created_at: '2026-11-26T00:00:00Z',
          updated_at: '2026-11-26T00:00:00Z',
          graph: {
            id: 'bldg-1',
            name: 'Centro Commerciale',
            default_locale: 'it',
            floors: [{ id: 'f0', level: 0, label: 'PT', width_m: 50, height_m: 30 }],
            nodes: [
              { id: 'kiosk', floor_id: 'f0', x: 5, y: 5, kind: 'kiosk', accessible: true, label: 'Totem' },
              { id: 'n1', floor_id: 'f0', x: 20, y: 5, kind: 'poi', accessible: true, label: 'Info' },
            ],
            edges: [{ id: 'e1', from_node_id: 'kiosk', to_node_id: 'n1', distance_m: 15, accessible: true, bidirectional: true }],
            pois: [{ id: 'poi-1', node_id: 'n1', floor_id: 'f0', name: 'Informazioni', category: 'info' }],
          },
        },
      ]),
      updateWayfinderBuilding: vi.fn().mockImplementation(async (_id, graph) => ({
        id: 'bldg-1',
        workspace_id: 'ws-1',
        name: graph.name,
        default_locale: 'it',
        created_at: '2026-11-26T00:00:00Z',
        updated_at: '2026-11-26T00:00:00Z',
        graph,
      })),
    },
  };
});

describe('v1.5.0 Web Dashboard End-to-End Spec Closure', () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  it('applies 4-zone preset in TemplateEditorView and supports Undo', () => {
    const onNotify = vi.fn();
    render(
      <TemplateEditorView
        templates={[]}
        playlists={[]}
        devices={[]}
        onRefresh={vi.fn().mockResolvedValue(undefined)}
        onNotify={onNotify}
      />
    );

    fireEvent.change(screen.getByLabelText('Preset Layout Zone'), {
      target: { value: 'preset-4z' },
    });
    expect(screen.getAllByText(/Top-Left/).length).toBeGreaterThan(0);
    expect(screen.getAllByText(/Bottom-Right/).length).toBeGreaterThan(0);

    fireEvent.click(screen.getByTitle('Annulla'));
    expect(screen.queryByText(/Bottom-Right/)).toBeNull();
  });

  it('supports PiP preset, Z-index layer reordering, fit, transparent background, and opacity in TemplateEditorView', () => {
    render(
      <TemplateEditorView
        templates={[]}
        playlists={[]}
        devices={[]}
        onRefresh={vi.fn().mockResolvedValue(undefined)}
        onNotify={vi.fn()}
      />
    );

    fireEvent.change(screen.getByLabelText('Preset Layout Zone'), {
      target: { value: 'preset-pip' },
    });
    expect(screen.getAllByText(/Sfondo Fullscreen/).length).toBeGreaterThan(0);
    expect(screen.getAllByText(/Riquadro PiP/).length).toBeGreaterThan(0);

    // Bring bottom zone up in layer order
    fireEvent.click(screen.getByLabelText('Porta sopra Sfondo Fullscreen'));
    expect(screen.getByText('Z:2 — Sfondo Fullscreen')).toBeInTheDocument();

    // Update fit, background, and opacity
    fireEvent.change(screen.getByLabelText('Adattamento Media Zona'), {
      target: { value: 'contain' },
    });
    fireEvent.change(screen.getByLabelText('Sfondo Zona'), {
      target: { value: 'transparent' },
    });
    fireEvent.change(screen.getByLabelText('Opacità Livello Zona'), {
      target: { value: '0.65' },
    });
    expect(screen.getByText('65%')).toBeInTheDocument();
  });

  it('geocodes address, renders device TAMPER_DETECTED logs and sends display_off in FleetMapView', async () => {
    render(
      <I18nProvider>
        <FleetMapView
          features={[
            {
              type: 'Feature',
              geometry: { type: 'Point', coordinates: [9.18, 45.46] },
              properties: {
                device_id: 'dev-1',
                name: 'Totem Duomo',
                os_type: 'linux',
                status: 'tamper_alert',
                health_color: 'red',
                warnings: [],
                location_label: 'Milano',
                has_gps: true,
                ota_channel: 'stable',
                template_id: 'tpl-1',
                last_heartbeat: '',
                last_screenshot_at: '',
                telemetry: { cpu_percent: 12, memory_free_mb: 1024 },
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

    await waitFor(() => expect(screen.getByText('[critical] TAMPER_DETECTED')).toBeTruthy());

    fireEvent.change(screen.getByLabelText('Cerca Indirizzo Geocoding'), {
      target: { value: 'Duomo Milano' },
    });
    fireEvent.click(screen.getByText('Cerca'));
    await waitFor(() => expect(api.geocodeAddress).toHaveBeenCalledWith('Duomo Milano'));

    fireEvent.click(screen.getByText('Spegni schermo'));
    await waitFor(() => expect(api.sendDeviceCommand).toHaveBeenCalledWith('dev-1', 'display_off'));
  });

  it('triggers manual HDMI-CEC display_on/display_off from DevicesView', async () => {
    render(
      <DevicesView
        workspace={null}
        devices={[
          {
            id: 'dev-1',
            workspace_id: 'ws-1',
            name: 'Hall Screen',
            hostname: 'hall-1',
            os_type: 'linux',
            resolution: '1920x1080',
            app_version: '1.5.0',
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

    fireEvent.click(screen.getByText('Accendi schermo'));
    await waitFor(() => expect(api.sendDeviceCommand).toHaveBeenCalledWith('dev-1', 'display_on'));

    fireEvent.click(screen.getByText('Verifica OTA'));
    await waitFor(() => expect(api.sendDeviceCommand).toHaveBeenCalledWith('dev-1', 'check_ota'));
  });

  it('edits multilingual EN/AR POI translations in WayfinderEditorView and saves graph', async () => {
    render(<WayfinderEditorView />);
    await waitFor(() => expect(screen.getByLabelText('POI Nome Inglese')).toBeTruthy());

    fireEvent.change(screen.getByLabelText('POI Nome Inglese'), {
      target: { value: 'Information Desk' },
    });
    fireEvent.change(screen.getByLabelText('POI Nome Arabo'), {
      target: { value: 'مكتب المعلومات' },
    });

    fireEvent.click(screen.getByText('Salva Grafo'));
    await waitFor(() =>
      expect(api.updateWayfinderBuilding).toHaveBeenCalledWith(
        'bldg-1',
        expect.objectContaining({
          pois: [
            expect.objectContaining({
              id: 'poi-1',
              i18n_names: { en: 'Information Desk', ar: 'مكتب المعلومات' },
            }),
          ],
        })
      )
    );
  });
});
