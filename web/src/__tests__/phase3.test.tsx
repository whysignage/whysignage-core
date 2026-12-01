import { render, screen, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { WayfinderEditorView } from '../components/WayfinderEditorView';
import { TriggersIntegrationsView } from '../components/TriggersIntegrationsView';

vi.mock('react-konva', () => ({
  Stage: ({ children }: { children?: React.ReactNode }) => <div data-testid="konva-stage">{children}</div>,
  Layer: ({ children }: { children?: React.ReactNode }) => <div>{children}</div>,
  Rect: () => null,
  Line: () => null,
  Circle: () => null,
  Text: () => null,
}));

describe('Phase 3 Web Views', () => {
  afterEach(() => {
    vi.restoreAllMocks();
  });

  it('renders WayfinderEditorView with multi-floor map and A* simulator', async () => {
    vi.spyOn(globalThis, 'fetch').mockResolvedValue(
      new Response(
        JSON.stringify([
          {
            id: 'bldg-hq',
            workspace_id: 'ws-default',
            name: 'Sede Centrale',
            default_locale: 'it',
            created_at: '2026-11-26T12:00:00Z',
            updated_at: '2026-11-26T12:00:00Z',
            graph: {
              id: 'bldg-hq',
              name: 'Sede Centrale',
              default_locale: 'it',
              floors: [
                { id: 'f0', level: 0, label: 'Piano Terra', width_m: 60, height_m: 40 },
                { id: 'f1', level: 1, label: 'Primo Piano', width_m: 60, height_m: 40 },
              ],
              nodes: [
                { id: 'kiosk', floor_id: 'f0', x: 10, y: 20, kind: 'kiosk', accessible: true, label: 'Ingresso' },
              ],
              edges: [],
              pois: [{ id: 'poi-1', node_id: 'kiosk', floor_id: 'f0', name: 'Reception', category: 'info' }],
            },
          },
        ]),
        { status: 200, headers: { 'Content-Type': 'application/json' } }
      )
    );

    render(<WayfinderEditorView />);
    expect(screen.getByText('Wayfinder Multi-Piano & Editor Grafo Konva.js')).toBeInTheDocument();
    await waitFor(() => {
      expect(screen.getByText('Sede Centrale (2 piani)')).toBeInTheDocument();
    });
  });

  it('renders TriggersIntegrationsView with HMAC triggers, CAP 1.2, integrations and bandwidth policy', async () => {
    vi.spyOn(globalThis, 'fetch').mockImplementation(async (input) => {
      const url = typeof input === 'string' ? input : input.toString();
      if (url.endsWith('/api/v1/bandwidth/policy')) {
        return new Response(
          JSON.stringify({
            window_start_hhmm: '22:00',
            window_end_hhmm: '06:00',
            max_bytes_per_sec: 524288,
            bypass_for_emergency: true,
            pause_outside_window: true,
          }),
          { status: 200, headers: { 'Content-Type': 'application/json' } }
        );
      }
      return new Response(JSON.stringify([]), { status: 200, headers: { 'Content-Type': 'application/json' } });
    });

    render(<TriggersIntegrationsView />);
    expect(screen.getByText('Trigger Eventi, Emergenze CAP 1.2 & Integrazioni Open-Source')).toBeInTheDocument();
    expect(screen.getByText('OASIS CAP 1.2 Emergency Feed')).toBeInTheDocument();
    expect(screen.getByText('Connettori Open-Source')).toBeInTheDocument();
    await waitFor(() => {
      expect(screen.getByDisplayValue('524288')).toBeInTheDocument();
    });
  });
});
