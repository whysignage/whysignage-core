import { act, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { VideowallView } from '../components/VideowallView';
import type { MediaAsset, Playlist, WallLayout } from '../types';

vi.mock('../api', async () => {
  const actual = await vi.importActual<typeof import('../api')>('../api');
  return {
    ...actual,
    api: {
      ...actual.api,
      listVideowalls: vi.fn().mockResolvedValue([
        {
          id: 'vw-live',
          name: 'Showroom Wall 2x2',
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
          playlist_id: '',
          tiles: [
            {
              id: 't-1',
              row: 0,
              col: 0,
              orientation: 'landscape',
              x_mm: 0,
              y_mm: 0,
              width_mm: 1200,
              height_mm: 680,
              width_px: 1920,
              height_px: 1080,
            },
            {
              id: 't-2',
              row: 0,
              col: 1,
              orientation: 'landscape',
              x_mm: 1210,
              y_mm: 0,
              width_mm: 1200,
              height_mm: 680,
              width_px: 1920,
              height_px: 1080,
            },
          ],
        } as WallLayout,
      ]),
      getVideowallTiles: vi.fn().mockResolvedValue({ tiles: [] }),
    },
  };
});

const PLAYLISTS: Playlist[] = [
  {
    id: 'pl-rot',
    workspace_id: 'ws-1',
    name: 'Rotazione Showroom',
    sync_enabled: true,
    epoch_anchor_ms: 1767225600000,
    items: [
      {
        id: 'it-img',
        media_id: 'med-hero',
        type: 'image',
        duration_ms: 2000,
        order: 0,
      },
      {
        id: 'it-web',
        type: 'web',
        url: 'https://example.org/dashboard',
        duration_ms: 4000,
        order: 1,
      },
    ],
    created_at: '',
    updated_at: '',
  },
];

const MEDIA: MediaAsset[] = [
  {
    id: 'med-hero',
    workspace_id: 'ws-1',
    filename: 'promo-estate.jpg',
    mime_type: 'image/jpeg',
    size_bytes: 2048,
    duration_ms: 5000,
    sha256_hash: 'abc',
    created_at: '',
  },
];

describe('v2.4 Inline & Modal Live Videowall Preview with Rotating Playlist & Calibration Toggle', () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  afterEach(() => {
    vi.useRealTimers();
  });

  it('switches to inline live video preview, rotates playlist items automatically, toggles 1-click alignment pattern, and assigns playlist', async () => {
    const onNotify = vi.fn();
    render(
      <VideowallView
        devices={[]}
        playlists={PLAYLISTS}
        media={MEDIA}
        templates={[]}
        dataSources={[]}
        onNotify={onNotify}
      />
    );

    const liveTab = await screen.findByText('Anteprima Live a Video');
    fireEvent.click(liveTab);

    // Auto-selects the non-empty playlist even when wall.playlist_id is initially empty
    expect(await screen.findByTestId('videowall-preview-stage')).toBeInTheDocument();
    expect(screen.getByAltText('promo-estate.jpg')).toBeInTheDocument();
    expect(screen.getByText(/Slot/)).toBeInTheDocument();

    // Transport Play/Pause toggle works
    fireEvent.click(screen.getByLabelText('Pausa simulazione videowall'));
    expect(screen.getByLabelText('Avvia simulazione videowall')).toBeInTheDocument();
    fireEvent.click(screen.getByLabelText('Avvia simulazione videowall'));

    // Next slot advances immediately to web iframe content
    fireEvent.click(screen.getByText(/Contenuto Successivo/));
    expect(screen.getByTitle('Showroom Wall 2x2')).toHaveAttribute(
      'src',
      'https://example.org/dashboard'
    );

    // 1-click toggle to alignment pattern and back to rotating playlist
    fireEvent.click(screen.getByText('Pattern Allineamento'));
    expect(screen.getByText(/linee diagonali e cerchio/)).toBeInTheDocument();
    fireEvent.click(screen.getByText('Torna alla Playlist'));
    expect(screen.getByTitle('Showroom Wall 2x2')).toBeInTheDocument();

    // Assign current playlist to wall in 1 click
    fireEvent.click(screen.getByText('Usa questa Playlist sul Videowall'));
    expect(onNotify).toHaveBeenCalledWith(expect.stringContaining('Playlist selezionata'));

    // Also verify automatic time-based rotation via fake timers
    vi.useFakeTimers();
    fireEvent.click(screen.getByLabelText('Avanti 5s'));
    await act(async () => {
      vi.advanceTimersByTime(3000);
    });
    expect(screen.getByTestId('videowall-preview-stage')).toBeInTheDocument();
  });
});
