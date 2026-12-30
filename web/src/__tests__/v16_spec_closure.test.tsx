import { render, screen, fireEvent, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { TemplateEditorView } from '../components/TemplateEditorView';
import { PlaylistsView } from '../components/PlaylistsView';
import { OverviewView } from '../components/OverviewView';
import { api } from '../api';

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
      createTemplate: vi.fn().mockImplementation(async (payload) => ({
        id: 'tpl-copy',
        workspace_id: 'ws-1',
        name: payload.name || 'Copia',
        width: payload.width || 1920,
        height: payload.height || 1080,
        zones: payload.zones || [],
        created_at: '2026-11-27T12:00:00Z',
        updated_at: '2026-11-27T12:00:00Z',
      })),
      deleteTemplate: vi.fn().mockResolvedValue(undefined),
      createPlaylist: vi.fn().mockResolvedValue({ id: 'pl-new', items: [] }),
      updatePlaylist: vi.fn().mockResolvedValue({ id: 'pl-1', items: [] }),
      createOverride: vi.fn().mockResolvedValue({ id: 'ov-emg-1' }),
      deleteOverride: vi.fn().mockResolvedValue(undefined),
      exportAuditLogsCsv: vi.fn().mockResolvedValue('id,created_at,severity,action\naud-1,2026-11-27,critical,EMERGENCY'),
    },
  };
});

describe('v1.6.0 Spec Closure Web Workflows', () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  it.each([[3840, 2160], [2160, 3840]])('saves UHD %dx%d', async (width, height) => {
    render(
      <TemplateEditorView templates={[]} playlists={[]} devices={[]}
        onRefresh={async () => {}} onNotify={vi.fn()} />
    );
    fireEvent.change(screen.getByLabelText('Risoluzione Template'), {
      target: { value: `${width}x${height}` },
    });
    fireEvent.click(screen.getByRole('button', { name: 'Salva' }));
    await waitFor(() => expect(api.createTemplate).toHaveBeenCalledWith(
      expect.objectContaining({ width, height })
    ));
  });

  it('opens faithful LiveTemplatePreviewModal with playback controls and duplicates templates', async () => {
    const onRefresh = vi.fn().mockResolvedValue(undefined);
    const onNotify = vi.fn();

    render(
      <TemplateEditorView
        templates={[
          {
            id: 'tpl-1',
            workspace_id: 'ws-1',
            name: 'Vetrina Principale',
            width: 1920,
            height: 1080,
            zones: [
              {
                id: 'z-1',
                name: 'Banner Menu',
                x: 0,
                y: 0,
                w: 1,
                h: 1,
                z_index: 1,
                audio_enabled: false,
                volume: 0,
                interactive: false,
                playlist_id: 'pl-1',
              },
            ],
            created_at: '2026-11-27T00:00:00Z',
            updated_at: '2026-11-27T00:00:00Z',
          },
        ]}
        playlists={[
          {
            id: 'pl-1',
            workspace_id: 'ws-1',
            name: 'Menu',
            sync_enabled: false,
            epoch_anchor_ms: 1767225600000,
            items: [
              {
                id: 'it-1',
                type: 'databound',
                data_source_id: 'ds-1',
                widget_layout: 'table',
                widget_title: 'Prezzi Bar',
                duration_ms: 10000,
                order: 0,
              },
            ],
            created_at: '2026-11-27T00:00:00Z',
            updated_at: '2026-11-27T00:00:00Z',
          },
        ]}
        devices={[]}
        dataSources={[
          {
            id: 'ds-1',
            name: 'Prezzi Bar',
            kind: 'manual',
            url: '',
            root_path: '',
            cached_rows_json: '[{"prodotto":"Espresso","prezzo":"1.30€"}]',
            last_sync_at: '2026-11-27T10:00:00Z',
            last_error: '',
          },
        ]}
        onRefresh={onRefresh}
        onNotify={onNotify}
      />
    );

    // Duplicate saved template
    fireEvent.click(screen.getByLabelText('Duplica template Vetrina Principale'));
    await waitFor(() =>
      expect(api.createTemplate).toHaveBeenCalledWith(
        expect.objectContaining({ name: 'Vetrina Principale (Copia)' })
      )
    );

    // Open Live Player Simulator
    fireEvent.click(screen.getByRole('button', { name: /Anteprima/i }));
    expect(screen.getByRole('dialog', { name: /Simulazione Live Player/i })).toBeInTheDocument();
    expect(screen.getByText('Espresso')).toBeInTheDocument();

    // Toggle Play / Pause in simulator
    fireEvent.click(screen.getByLabelText('Pausa simulazione'));
    expect(screen.getByLabelText('Avvia simulazione')).toBeInTheDocument();
    fireEvent.click(screen.getByLabelText('Chiudi Anteprima'));
  });

  it('adds Data-Bound widget, edits per-item interactivity/dayparting and duplicates playlist in PlaylistsView', async () => {
    const onRefresh = vi.fn().mockResolvedValue(undefined);

    render(
      <PlaylistsView
        playlists={[
          {
            id: 'pl-orig',
            workspace_id: 'ws-1',
            name: 'Promo Mattina',
            sync_enabled: true,
            epoch_anchor_ms: 1767225600000,
            items: [],
            created_at: '2026-11-27T00:00:00Z',
            updated_at: '2026-11-27T00:00:00Z',
          },
        ]}
        media={[]}
        dataSources={[
          {
            id: 'ds-menu',
            name: 'Listino Caffetteria',
            kind: 'manual',
            url: '',
            root_path: '',
            cached_rows_json: '[{"prodotto":"Cappuccino","prezzo":"1.80€"}]',
            last_sync_at: '2026-11-27T08:00:00Z',
            last_error: '',
          },
        ]}
        onRefresh={onRefresh}
        onNotify={vi.fn()}
      />
    );

    // Duplicate playlist directly from existing list
    fireEvent.click(screen.getByLabelText('Duplica playlist Promo Mattina'));
    await waitFor(() =>
      expect(api.createPlaylist).toHaveBeenCalledWith(
        expect.objectContaining({ name: 'Promo Mattina (Copia)' })
      )
    );

    // Open new playlist editor & add Data-Bound widget with menu layout
    fireEvent.click(screen.getByRole('button', { name: /Nuova Playlist/i }));
    fireEvent.change(screen.getByPlaceholderText('es. Promo Ingresso Sync'), {
      target: { value: 'Playlist Interactive + Data' },
    });
    fireEvent.change(screen.getByLabelText('Layout widget Listino Caffetteria'), {
      target: { value: 'menu' },
    });
    fireEvent.click(screen.getByRole('button', { name: '+ Widget' }));

    expect(screen.getByText(/#1 \[databound\] Listino Caffetteria/)).toBeInTheDocument();

    // Per-item interactive override + per-item dayparting
    fireEvent.change(screen.getByLabelText('Interattività elemento 1'), {
      target: { value: 'on' },
    });
    fireEvent.click(screen.getByLabelText('Programmazione elemento 1'));
    fireEvent.change(screen.getByLabelText('Ora inizio elemento 1'), {
      target: { value: '07:30' },
    });
    fireEvent.change(screen.getByLabelText('Ora fine elemento 1'), {
      target: { value: '11:30' },
    });
    fireEvent.click(screen.getByRole('button', { name: 'Lun' }));

    fireEvent.click(screen.getByRole('button', { name: /Salva Playlist/i }));
    await waitFor(() => expect(api.createPlaylist).toHaveBeenCalledTimes(2));

    const saveCall = vi.mocked(api.createPlaylist).mock.calls[1][0];
    expect(saveCall.items?.[0]).toMatchObject({
      type: 'databound',
      data_source_id: 'ds-menu',
      widget_layout: 'menu',
      interactive_override: true,
      schedule_rule: {
        start_hhmm: '07:30',
        end_hhmm: '11:30',
        days_of_week: [1],
      },
    });
  });

  it('triggers and clears 1-click Emergency Alert and filters Audit Logs in OverviewView', async () => {
    const onRefresh = vi.fn().mockResolvedValue(undefined);
    const logs = [
      {
        id: 'aud-1',
        actor_id: 'usr-1',
        action: 'EMERGENCY_OVERRIDE_ACTIVATED',
        target_type: 'override',
        target_id: 'ov-1',
        severity: 'critical' as const,
        details_json: '{}',
        created_at: '2026-11-27T10:00:00Z',
      },
      {
        id: 'aud-2',
        actor_id: 'usr-1',
        action: 'ADMIN_LOGIN',
        target_type: 'user',
        target_id: 'usr-1',
        severity: 'info' as const,
        details_json: '{}',
        created_at: '2026-11-27T09:00:00Z',
      },
    ];

    const { rerender } = render(
      <OverviewView
        workspace={null}
        devices={[]}
        auditLogs={logs}
        overrides={[]}
        onGoDevices={vi.fn()}
        onRefresh={onRefresh}
        onNotify={vi.fn()}
      />
    );

    fireEvent.change(screen.getByLabelText('Titolo Emergenza'), {
      target: { value: 'Evacuazione' },
    });
    fireEvent.click(screen.getByRole('button', { name: 'Invia' }));

    await waitFor(() =>
      expect(api.createOverride).toHaveBeenCalledWith(
        expect.objectContaining({
          name: 'Evacuazione',
          zone_id: '*',
          media_type: 'emergency',
          priority: 1,
        })
      )
    );

    // Filter audit logs by critical severity
    expect(screen.getByText('ADMIN_LOGIN')).toBeInTheDocument();
    fireEvent.change(screen.getByLabelText('Filtra gravità audit'), {
      target: { value: 'critical' },
    });
    expect(screen.queryByText('ADMIN_LOGIN')).toBeNull();
    expect(screen.getByText('EMERGENCY_OVERRIDE_ACTIVATED')).toBeInTheDocument();

    // Clear active emergency banner
    rerender(
      <OverviewView
        workspace={null}
        devices={[]}
        auditLogs={logs}
        overrides={[
          {
            id: 'ov-active-1',
            workspace_id: 'ws-1',
            name: 'Evacuazione',
            zone_id: '*',
            target_device_ids: [],
            media_type: 'emergency',
            url: 'emergency://critical?body=Test',
            start_time_utc: '',
            end_time_utc: '',
            recurrence_rule: '',
            daily_start_hhmm: '',
            daily_end_hhmm: '',
            priority: 1,
            enabled: true,
            created_at: '2026-11-27T10:00:00Z',
          },
        ]}
        onGoDevices={vi.fn()}
        onRefresh={onRefresh}
        onNotify={vi.fn()}
      />
    );

    fireEvent.click(screen.getByRole('button', { name: /Disattiva Emergenza \(1\)/i }));
    await waitFor(() => expect(api.deleteOverride).toHaveBeenCalledWith('ov-active-1'));
  });
});
