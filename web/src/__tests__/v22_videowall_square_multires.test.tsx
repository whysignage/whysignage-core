import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { VideowallView } from '../components/VideowallView';
import { api } from '../api';
import type { Device } from '../types';

vi.mock('../api', async () => {
  const actual = await vi.importActual<typeof import('../api')>('../api');
  return {
    ...actual,
    api: {
      ...actual.api,
      listVideowalls: vi.fn().mockResolvedValue([
        {
          id: 'vw-mix',
          name: 'Parete Mista 4K+HD+Quadrato',
          rows: 1,
          cols: 2,
          screen_width_px: 1920,
          screen_height_px: 1080,
          screen_width_mm: 1200,
          screen_height_mm: 680,
          bezel_top_mm: 5,
          bezel_bottom_mm: 5,
          bezel_left_mm: 5,
          bezel_right_mm: 5,
          tiles: [
            {
              id: 't-1',
              device_id: 'dev-4k',
              row: 0,
              col: 0,
              orientation: 'landscape',
              x_mm: 0,
              y_mm: 0,
              width_mm: 1200,
              height_mm: 680,
              width_px: 3840,
              height_px: 2160,
            },
            {
              id: 't-2',
              row: 0,
              col: 1,
              orientation: 'landscape',
              x_mm: 1210,
              y_mm: 0,
              width_mm: 700,
              height_mm: 394,
              width_px: 1280,
              height_px: 720,
            },
          ],
        },
      ]),
      getVideowallTiles: vi.fn().mockResolvedValue({ tiles: [] }),
      createVideowall: vi.fn().mockImplementation(async (wall) => ({ id: 'vw-new-sq', ...wall })),
      updateVideowall: vi.fn().mockResolvedValue({ wall: { id: 'vw-mix' }, tiles: [] }),
    },
  };
});

const DEVICES: Device[] = [
  {
    id: 'dev-4k',
    workspace_id: 'ws-1',
    name: 'Schermo 4K',
    hostname: 'mac-4k',
    os_type: 'macos',
    resolution: '3840x2160',
    app_version: '2.2.0',
    pairing_status: 'approved',
    pub_ed25519: 'pk-4k',
    status: 'online',
    telemetry_json: '{}',
    location_label: 'Torino, Italia',
    created_at: '2026-11-27T10:00:00Z',
  },
  {
    id: 'dev-sq',
    workspace_id: 'ws-1',
    name: 'Monitor Quadrato 1:1',
    hostname: 'lin-sq',
    os_type: 'linux',
    resolution: '1080x1080',
    app_version: '2.2.0',
    pairing_status: 'approved',
    pub_ed25519: 'pk-sq',
    status: 'online',
    telemetry_json: '{}',
    location_label: 'Torino, Italia',
    created_at: '2026-11-27T10:00:00Z',
  },
];

describe('v2.2 Square Displays (1:1) & Mixed-Resolution Videowall', () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  it('adds 1:1 square screens, auto-adapts resolution & physical aspect from assigned device, preserves tiles on bezel edit, and previews all formats', async () => {
    const onNotify = vi.fn();
    render(<VideowallView devices={DEVICES} playlists={[]} media={[]} onNotify={onNotify} />);

    // Initially loaded tiles show 3840x2160 and 1280x720
    await waitFor(() => {
      expect(screen.getAllByText(/3840×2160/).length).toBeGreaterThanOrEqual(1);
    });
    expect(screen.getAllByText(/1280×720/).length).toBeGreaterThanOrEqual(1);

    // Add square 1:1 tile -> appears with 1:1 badge and 680x680mm dimensions
    fireEvent.click(screen.getByText('+ Display Quadrato (1:1)'));
    expect(screen.getAllByText(/1:1/).length).toBeGreaterThanOrEqual(1);
    expect(screen.getAllByText(/680×680mm/).length).toBeGreaterThanOrEqual(1);

    // Assigning a device with resolution '1080x1080' adapts the tile cleanly
    fireEvent.click(screen.getByTestId('vw-tile-t-2'));
    fireEvent.change(screen.getByLabelText('Assegna display al tile selezionato'), {
      target: { value: 'dev-sq' },
    });
    expect(screen.getAllByText(/1080×1080/).length).toBeGreaterThanOrEqual(2);

    // Changing horizontal bezel gap must preserve square & 4K tiles rather than resetting to 1200x680 landscape grid
    fireEvent.change(screen.getByLabelText('Modifica Bezel Orizzontale mm'), {
      target: { value: '20' },
    });
    expect(screen.getAllByText(/3840×2160/).length).toBeGreaterThanOrEqual(1);
    expect(screen.getAllByText(/1080×1080/).length).toBeGreaterThanOrEqual(2);

    // Updating physical width_mm while proportion lock is active keeps exact aspect ratio
    const widthInput = screen.getByLabelText('Larghezza fisica mm') as HTMLInputElement;
    const heightInput = screen.getByLabelText('Altezza fisica mm') as HTMLInputElement;
    fireEvent.change(widthInput, { target: { value: '800' } });
    expect(heightInput.value).toBe('800');

    // Open Live Videowall Preview and confirm square + mixed resolution badges render
    fireEvent.click(screen.getByText('Anteprima Live Videowall'));
    expect(await screen.findByTestId('videowall-preview-stage')).toBeInTheDocument();
    expect(screen.getByText(/#1 16:9 • 3840×2160/)).toBeInTheDocument();
    expect(screen.getByText(/#2 1:1 • 1080×1080/)).toBeInTheDocument();
    fireEvent.click(screen.getByLabelText('Chiudi anteprima videowall'));

    // Creating a new square wall passes square geometry to createVideowall
    fireEvent.click(screen.getByLabelText('Formato iniziale Quadrato 1:1'));
    fireEvent.click(screen.getByText('Crea'));
    await waitFor(() => {
      expect(api.createVideowall).toHaveBeenCalledWith(
        expect.objectContaining({
          screen_width_px: 1080,
          screen_height_px: 1080,
          screen_width_mm: 680,
          screen_height_mm: 680,
          tiles: expect.arrayContaining([
            expect.objectContaining({ orientation: 'square', width_mm: 680, height_mm: 680 }),
          ]),
        })
      );
    });
  });
});
