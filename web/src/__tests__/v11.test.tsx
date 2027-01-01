import { render, screen, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { WayfinderEditorView } from '../components/WayfinderEditorView';
import { AnalyticsOtaView } from '../components/AnalyticsOtaView';
import { PluginStoreView } from '../components/PluginStoreView';
import { I18nProvider } from '../i18n';

vi.mock('react-konva', () => ({
  Stage: ({ children }: { children?: React.ReactNode }) => <div data-testid="konva-stage">{children}</div>,
  Layer: ({ children }: { children?: React.ReactNode }) => <div>{children}</div>,
  Rect: () => null,
  Line: () => null,
  Circle: () => null,
  Text: () => null,
}));

describe('v1.1.0 Web Upgrades', () => {
  afterEach(() => {
    vi.restoreAllMocks();
  });

  it('renders interactive Konva Wayfinder editor toolbar and save button', async () => {
    vi.spyOn(globalThis, 'fetch').mockResolvedValue(
      new Response(
        JSON.stringify([
          {
            id: 'bldg-hq',
            workspace_id: 'ws-default',
            name: 'Campus HQ',
            default_locale: 'it',
            created_at: '2026-11-26T15:00:00Z',
            updated_at: '2026-11-26T15:00:00Z',
            graph: {
              id: 'bldg-hq',
              name: 'Campus HQ',
              floors: [{ id: 'f0', level: 0, label: 'PT', width_m: 50, height_m: 30 }],
              nodes: [{ id: 'kiosk', floor_id: 'f0', x: 5, y: 15, kind: 'kiosk', accessible: true, label: 'Kiosk' }],
              edges: [],
              pois: [],
            },
          },
        ]),
        { status: 200, headers: { 'Content-Type': 'application/json' } }
      )
    );

    render(<WayfinderEditorView />);
    await waitFor(() => {
      expect(screen.getByTestId('konva-stage')).toBeInTheDocument();
    });
    expect(screen.getByText('Trascina Nodi')).toBeInTheDocument();
    expect(screen.getByText('Aggiungi Nodo')).toBeInTheDocument();
    expect(screen.getByText('Collega Arco')).toBeInTheDocument();
    expect(screen.getByText('Salva Grafo')).toBeInTheDocument();
  });

  it('renders PDF Proof-of-Play button and PluginStore ZIP uploader', () => {
    render(
      <I18nProvider>
        <AnalyticsOtaView
          popRecords={[]}
          interactions={null}
          otaReleases={[]}
          onRefresh={vi.fn(async () => {})}
          onNotify={vi.fn()}
        />
        <PluginStoreView
          catalog={[]}
          installed={[]}
          onRefresh={vi.fn(async () => {})}
          onNotify={vi.fn()}
        />
      </I18nProvider>
    );

    expect(screen.getByText('Esporta PDF')).toBeInTheDocument();
    expect(screen.getByText('Carica Plugin .ZIP')).toBeInTheDocument();
    expect(screen.getByText('IA sul dispositivo')).toBeInTheDocument();
  });
});
