import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { DevicesView } from '../components/DevicesView';
import { PlaylistsView } from '../components/PlaylistsView';
import { TemplateEditorView } from '../components/TemplateEditorView';
import { VideowallView } from '../components/VideowallView';
import { api } from '../api';
import type { Device } from '../types';

vi.mock('../api', async () => {
  const actual = await vi.importActual<typeof import('../api')>('../api');
  return {
    ...actual,
    api: {
      ...actual.api,
      patchDevice: vi.fn().mockResolvedValue({}),
      getDeviceConfig: vi.fn().mockResolvedValue({
        device_id: 'dev-mi',
        rotation_degrees: 0,
        master_volume: 80,
        bandwidth_kbps: 0,
        screenshot_interval_sec: 300,
      }),
      getDevicePowerSchedule: vi.fn().mockResolvedValue({
        on_hhmm: '08:00',
        off_hhmm: '20:00',
        enabled: false,
      }),
      listVideowalls: vi.fn().mockResolvedValue([
        {
          id: 'vw-1',
          name: 'Lobby Mixed',
          rows: 1,
          cols: 2,
          screen_width_px: 1920,
          screen_height_px: 1080,
          screen_width_mm: 1200,
          screen_height_mm: 680,
          bezel_top_mm: 4,
          bezel_bottom_mm: 4,
          bezel_left_mm: 10,
          bezel_right_mm: 10,
          tiles: [
            {
              id: 't-1',
              device_id: 'dev-mi',
              row: 0,
              col: 0,
              orientation: 'landscape',
              x_mm: 0,
              y_mm: 0,
              width_mm: 1200,
              height_mm: 680,
            },
          ],
        },
      ]),
      getVideowallTiles: vi.fn().mockResolvedValue({
        tiles: [
          {
            row: 0,
            col: 0,
            device_id: 'dev-mi',
            orientation: 'landscape',
            crop_x: 0,
            crop_y: 0,
            crop_w: 1,
            crop_h: 1,
            total_canvas_width_mm: 1200,
            total_canvas_height_mm: 680,
          },
        ],
      }),
      updateVideowall: vi.fn().mockResolvedValue({ wall: { id: 'vw-1' }, tiles: [] }),
      createPlaylist: vi.fn().mockResolvedValue({ id: 'pl-clock-fixed', name: 'Zone', items: [] }),
      createTemplate: vi.fn().mockResolvedValue({ id: 'tpl-1', zones: [] }),
      updateTemplate: vi.fn().mockResolvedValue({ id: 'tpl-1', zones: [] }),
      publish: vi.fn().mockResolvedValue({ template_id: 'tpl-1', published: ['dev-mi'] }),
    },
  };
});

const SAMPLE_DEVICES: Device[] = [
  {
    id: 'dev-mi',
    workspace_id: 'ws-1',
    name: 'Schermo Ingresso',
    hostname: 'mac-mi',
    os_type: 'macos',
    resolution: '1920x1080',
    app_version: '1.9.0',
    pairing_status: 'approved',
    pub_ed25519: 'pk-1',
    status: 'online',
    telemetry_json: '{}',
    location_label: 'Via Torino 12, Milano, Italia',
    assignment_locked: false,
    created_at: '2026-11-27T10:00:00Z',
  },
  {
    id: 'dev-rm',
    workspace_id: 'ws-1',
    name: 'Totem Cassa',
    hostname: 'mac-rm',
    os_type: 'linux',
    resolution: '1080x1920',
    app_version: '1.9.0',
    pairing_status: 'approved',
    pub_ed25519: 'pk-2',
    status: 'online',
    telemetry_json: '{}',
    location_label: 'Via del Corso 50, Roma, Italia',
    assignment_locked: true,
    created_at: '2026-11-27T10:00:00Z',
  },
];

describe('v1.9 Inline Config, Lock + Confirmation, Mixed Videowall & Clock', () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  it('opens remote config inline directly under that display row, enforces lock, and confirms template change with city', async () => {
    const onRefresh = vi.fn().mockResolvedValue(undefined);
    const onNotify = vi.fn();

    render(
      <DevicesView
        workspace={null}
        devices={SAMPLE_DEVICES}
        groups={[]}
        templates={[
          {
            id: 'tpl-new',
            workspace_id: 'ws-1',
            name: 'Menu Autunno',
            width: 1920,
            height: 1080,
            zones: [],
            created_at: '',
            updated_at: '',
          },
        ]}
        tokens={[]}
        onRefresh={onRefresh}
        onNotify={onNotify}
      />
    );

    // Inline remote config must mount inside the exact device-row-block container!
    const cfgBtns = screen.getAllByText('Config Remota');
    fireEvent.click(cfgBtns[0]);
    const rowBlock = await screen.findByTestId('device-row-block-dev-mi');
    const inlineCfg = await screen.findByTestId('device-remote-config-dev-mi');
    expect(rowBlock.contains(inlineCfg)).toBe(true);

    // Locked second device has its template dropdown disabled
    const lockedSelect = screen.getByLabelText('Template per Totem Cassa') as HTMLSelectElement;
    expect(lockedSelect.disabled).toBe(true);

    // Clicking lock toggle updates lock state
    fireEvent.click(screen.getByLabelText('Blocca assegnazione Schermo Ingresso'));
    await waitFor(() => {
      expect(api.patchDevice).toHaveBeenCalledWith('dev-mi', { assignment_locked: true });
    });

    // Changing template on unlocked display opens confirmation listing display name & city
    const unlockedSelect = screen.getByLabelText('Template per Schermo Ingresso');
    fireEvent.change(unlockedSelect, { target: { value: 'tpl-new' } });
    expect(await screen.findByText('Conferma Cambio Template')).toBeInTheDocument();
    expect(screen.getByText('Milano')).toBeInTheDocument();
    expect(api.patchDevice).not.toHaveBeenCalledWith('dev-mi', { template_id: 'tpl-new' });

    fireEvent.click(screen.getByText('Conferma & Assegna'));
    await waitFor(() => {
      expect(api.patchDevice).toHaveBeenCalledWith('dev-mi', { template_id: 'tpl-new' });
    });
  });

  it('supports separate H/V bezels, portrait DnD tiles, live preview, and confirm modal in VideowallView', async () => {
    const onNotify = vi.fn();
    render(<VideowallView devices={SAMPLE_DEVICES} playlists={[]} media={[]} onNotify={onNotify} />);

    const hBezelInput = await screen.findByLabelText('Modifica Bezel Orizzontale mm');
    const vBezelInput = screen.getByLabelText('Modifica Bezel Verticale mm');
    expect((hBezelInput as HTMLInputElement).value).toBe('20');
    expect((vBezelInput as HTMLInputElement).value).toBe('8');

    // Add portrait screen next to landscape tile
    fireEvent.click(screen.getByText('+ Display Verticale'));
    expect(screen.getAllByText(/9:16/).length).toBeGreaterThanOrEqual(1);

    // Open Live Videowall Preview and toggle Bezels vs Unified
    fireEvent.click(screen.getByText('Anteprima Live Videowall'));
    expect(await screen.findByTestId('videowall-preview-stage')).toBeInTheDocument();
    fireEvent.click(screen.getByText('Vista Fisica (con Cornici)'));
    expect(screen.getByText('Contenuto Unificato')).toBeInTheDocument();
    fireEvent.click(screen.getByLabelText('Chiudi anteprima videowall'));

    // Saving opens confirmation listing involved display and city
    fireEvent.click(screen.getByText('Salva & Applica Videowall'));
    expect(await screen.findByText('Conferma Assegnazione Videowall')).toBeInTheDocument();
    expect(screen.getAllByText('Milano').length).toBeGreaterThanOrEqual(1);
    fireEvent.click(screen.getByText('Conferma & Applica Videowall'));
    await waitFor(() => {
      expect(api.updateVideowall).toHaveBeenCalled();
    });
  });

  it('adds Clock in PlaylistsView and Fixed Clock + Convert to Playlist in TemplateEditorView', async () => {
    const onRefresh = vi.fn().mockResolvedValue(undefined);
    const onNotify = vi.fn();

    render(<PlaylistsView playlists={[]} media={[]} onRefresh={onRefresh} onNotify={onNotify} />);
    fireEvent.click(screen.getByLabelText('Aggiungi Orologio alla playlist'));
    expect(await screen.findByTestId('clock-widget-preview')).toBeInTheDocument();
    expect(screen.getByLabelText('Modalità Orologio')).toBeInTheDocument();

    render(
      <TemplateEditorView
        templates={[]}
        playlists={[]}
        devices={SAMPLE_DEVICES}
        onRefresh={onRefresh}
        onNotify={onNotify}
      />
    );
    fireEvent.click(screen.getByText('Contenuto Fisso'));
    expect(screen.getByLabelText('Tipo Contenuto Fisso Zona')).toBeInTheDocument();
    fireEvent.click(screen.getByText('Converti in Playlist'));
    await waitFor(() => {
      expect(api.createPlaylist).toHaveBeenCalledWith(
        expect.objectContaining({
          items: expect.arrayContaining([
            expect.objectContaining({ type: 'clock', infinite: true }),
          ]),
        })
      );
    });
  });
});
