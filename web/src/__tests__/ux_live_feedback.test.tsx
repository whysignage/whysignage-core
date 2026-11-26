import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { api } from '../api';
import { DevicesView } from '../components/DevicesView';
import { EasyModeView } from '../components/EasyModeView';
import { LiveScreenModal } from '../components/LiveScreenModal';
import { PlaylistsView } from '../components/PlaylistsView';
import type { Device, MediaAsset, Playlist } from '../types';

vi.mock('../api', async () => {
  const actual = await vi.importActual<typeof import('../api')>('../api');
  return {
    ...actual,
    api: {
      ...actual.api,
      updatePlaylist: vi.fn().mockResolvedValue({ id: 'pl-edit' }),
      createPlaylist: vi.fn().mockResolvedValue({ id: 'pl-new' }),
      sendDeviceCommand: vi.fn().mockResolvedValue({
        device_id: 'dev-1',
        action: 'check_ota',
        ota_available: false,
        message: 'Nessun aggiornamento OTA caricato per darwin (canale stable).',
      }),
      getDeviceConfig: vi.fn().mockResolvedValue({
        device_id: 'dev-1',
        rotation_degrees: 0,
        master_volume: 100,
        bandwidth_kbps: 0,
        screenshot_interval_sec: 300,
      }),
      getDevicePowerSchedule: vi.fn().mockResolvedValue({
        on_hhmm: '08:00',
        off_hhmm: '20:00',
        days: [1, 2, 3, 4, 5],
        enabled: false,
      }),
      requestScreenshot: vi.fn().mockResolvedValue({ device_id: 'dev-1', dispatched_ws: true }),
      getScreenshot: vi.fn().mockResolvedValue({
        device_id: 'dev-1',
        image_b64: 'AAAA',
        captured_at: '2026-11-26T18:00:00Z',
      }),
    },
  };
});

describe('UX live fixes verification', () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  it('renders Totem Verticale (9:16) with portrait orientation frame in EasyModeView', () => {
    render(
      <EasyModeView
        devices={[]}
        media={[]}
        onRefresh={vi.fn().mockResolvedValue(undefined)}
        onNotify={vi.fn()}
      />
    );
    const portraitBox = document.querySelector('[data-orientation="portrait"]');
    expect(portraitBox).toBeTruthy();
    expect(portraitBox?.className).toContain('aspect-[9/16]');
    expect(screen.getByText('Verticale 9:16')).toBeInTheDocument();
  });

  it('edits an existing playlist duration & order and submits updatePlaylist in PlaylistsView', async () => {
    const media: MediaAsset[] = [
      {
        id: 'med-1',
        workspace_id: 'ws-1',
        filename: 'slide1.jpg',
        mime_type: 'image/jpeg',
        size_bytes: 100,
        duration_ms: 10000,
        sha256_hash: 'aaa',
        created_at: '2026-11-26T18:00:00Z',
      },
      {
        id: 'med-2',
        workspace_id: 'ws-1',
        filename: 'slide2.jpg',
        mime_type: 'image/jpeg',
        size_bytes: 100,
        duration_ms: 10000,
        sha256_hash: 'bbb',
        created_at: '2026-11-26T18:00:00Z',
      },
    ];
    const playlists: Playlist[] = [
      {
        id: 'pl-edit',
        workspace_id: 'ws-1',
        name: 'Promo Store',
        sync_enabled: false,
        epoch_anchor_ms: 1767225600000,
        items: [
          { id: 'i1', media_id: 'med-1', type: 'image', duration_ms: 10000, order: 0 },
          { id: 'i2', media_id: 'med-2', type: 'image', duration_ms: 10000, order: 1 },
        ],
        created_at: '2026-11-26T18:00:00Z',
        updated_at: '2026-11-26T18:00:00Z',
      },
    ];

    render(
      <PlaylistsView
        playlists={playlists}
        media={media}
        onRefresh={vi.fn().mockResolvedValue(undefined)}
        onNotify={vi.fn()}
      />
    );

    fireEvent.click(screen.getByText('Modifica'));
    expect(screen.getByText('Modifica Playlist')).toBeInTheDocument();

    fireEvent.change(screen.getByLabelText('Durata secondi elemento 1'), {
      target: { value: '25' },
    });
    fireEvent.click(screen.getByLabelText('Sposta giu elemento 1'));
    fireEvent.click(screen.getByText('Salva Modifiche'));

    await waitFor(() =>
      expect(api.updatePlaylist).toHaveBeenCalledWith(
        'pl-edit',
        expect.objectContaining({
          name: 'Promo Store',
          items: [
            expect.objectContaining({ id: 'i2', order: 0 }),
            expect.objectContaining({ id: 'i1', duration_ms: 25000, order: 1 }),
          ],
        })
      )
    );
  });

  it('shows physical screen bezel, power schedule clarification, and server message for OTA check', async () => {
    const onNotify = vi.fn();
    const dev: Device = {
      id: 'dev-1',
      workspace_id: 'ws-1',
      name: 'Mac Display',
      hostname: 'mac.local',
      os_type: 'darwin',
      resolution: '1920x1080',
      app_version: '1.6.0',
      pairing_status: 'approved',
      pub_ed25519: 'PUB',
      status: 'online',
      telemetry_json: '{}',
      created_at: '2026-11-26T18:00:00Z',
    };

    render(
      <DevicesView
        workspace={null}
        devices={[dev]}
        groups={[]}
        templates={[]}
        tokens={[]}
        liveScreenshots={{
          'dev-1': {
            device_id: 'dev-1',
            image_b64: 'AAAA',
            captured_at: '2026-11-26T18:00:00Z',
          },
        }}
        onRefresh={vi.fn().mockResolvedValue(undefined)}
        onNotify={onNotify}
      />
    );

    expect(screen.getByTestId('screen-bezel-frame')).toBeInTheDocument();
    fireEvent.click(screen.getByText('Config Remota'));
    await waitFor(() =>
      expect(screen.getByText(/Controllo del solo schermo/)).toBeInTheDocument()
    );

    fireEvent.click(screen.getByText('Verifica OTA'));
    await waitFor(() =>
      expect(onNotify).toHaveBeenCalledWith(
        'Nessun aggiornamento OTA caricato per darwin (canale stable).'
      )
    );
  });

  it('renders tight physical bezel around live stream frame in LiveScreenModal', () => {
    render(
      <LiveScreenModal
        deviceId="dev-1"
        deviceName="Mac Display"
        liveFrame={{
          device_id: 'dev-1',
          stream_id: 's1',
          seq: 1,
          captured_at: '2026-11-26T18:00:00Z',
          frame_b64: 'AAAA',
        }}
        onClose={vi.fn()}
        onNotify={vi.fn()}
      />
    );
    expect(screen.getByTestId('live-screen-bezel')).toBeInTheDocument();
    expect(screen.getByText('Bordo fisico schermo')).toBeInTheDocument();
  });
});
