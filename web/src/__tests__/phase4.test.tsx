import { render, screen, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { VideowallDataView } from '../components/VideowallDataView';

describe('Phase 4 Web Views', () => {
  afterEach(() => {
    vi.restoreAllMocks();
  });

  it('renders VideowallDataView with bezel compensation tiles and databound sources', async () => {
    vi.spyOn(globalThis, 'fetch').mockImplementation(async (input) => {
      const url = typeof input === 'string' ? input : input.toString();
      if (url.endsWith('/api/v1/videowalls')) {
        return new Response(
          JSON.stringify([
            {
              id: 'vw-1',
              name: 'Atrio 2x2',
              rows: 2,
              cols: 2,
              screen_width_px: 1920,
              screen_height_px: 1080,
              screen_width_mm: 1200,
              screen_height_mm: 680,
              bezel_top_mm: 5,
              bezel_bottom_mm: 5,
              bezel_left_mm: 5,
              bezel_right_mm: 5,
            },
          ]),
          { status: 200, headers: { 'Content-Type': 'application/json' } }
        );
      }
      if (url.endsWith('/api/v1/videowalls/vw-1/tiles')) {
        return new Response(
          JSON.stringify({
            wall: { id: 'vw-1', name: 'Atrio 2x2' },
            tiles: [
              { row: 0, col: 0, crop_x: 0, crop_y: 0, crop_w: 0.497, crop_h: 0.496, total_canvas_width_mm: 2410, total_canvas_height_mm: 1370 },
            ],
          }),
          { status: 200, headers: { 'Content-Type': 'application/json' } }
        );
      }
      return new Response(JSON.stringify([]), { status: 200, headers: { 'Content-Type': 'application/json' } });
    });

    render(<VideowallDataView onNotify={vi.fn()} />);
    expect(screen.getByText('Videowall & Bezel Compensation + Data-Bound Widgets')).toBeInTheDocument();
    await waitFor(() => {
      expect(screen.getByText('Atrio 2x2 (2x2)')).toBeInTheDocument();
    });
  });
});
