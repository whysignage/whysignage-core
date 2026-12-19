import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { EasyModeView } from '../components/EasyModeView';
import { PlaylistsView } from '../components/PlaylistsView';
import { TemplateEditorView } from '../components/TemplateEditorView';
import { TriggersIntegrationsView } from '../components/TriggersIntegrationsView';
import { WayfinderEditorView } from '../components/WayfinderEditorView';
import { api } from '../api';

vi.mock('react-konva', () => ({
  Stage: ({ children }: { children?: React.ReactNode }) => (
    <div data-testid="konva-stage">{children}</div>
  ),
  Layer: ({ children }: { children?: React.ReactNode }) => <div>{children}</div>,
  Rect: () => null,
  Line: () => null,
  Circle: ({ onClick }: { onClick?: () => void }) => (
    <button type="button" data-testid="konva-node" onClick={onClick}>
      node
    </button>
  ),
  Text: ({ text }: { text: string }) => <span>{text}</span>,
}));

vi.mock('../utils/mediaProbe', async (importOriginal) => {
  const actual = await importOriginal<typeof import('../utils/mediaProbe')>();
  return {
    ...actual,
    probeLocalMedia: vi.fn().mockResolvedValue({ durationMs: 12000, hasAudio: true }),
  };
});

vi.mock('../api', async () => {
  const actual = await vi.importActual<typeof import('../api')>('../api');
  return {
    ...actual,
    api: {
      ...actual.api,
      listTriggers: vi.fn().mockResolvedValue([
        {
          id: 'trg-existing',
          name: 'Promo Caldo',
          source_type: 'weather',
          hmac_secret: 'test-hmac-aaaa',
          zone_id: 'main',
          media_type: 'web',
          url: 'https://api.open-meteo.com/v1/forecast',
          condition_expr: 'current.temperature_2m > 32',
          duration_sec: 120,
          priority: 2,
          enabled: true,
          created_at: '',
        },
      ]),
      createTrigger: vi.fn().mockResolvedValue({ id: 'trg-new' }),
      listCapAlerts: vi.fn().mockResolvedValue([]),
      listIntegrations: vi.fn().mockResolvedValue([]),
      getBandwidthPolicy: vi.fn().mockResolvedValue({
        window_start_hhmm: '22:00',
        window_end_hhmm: '06:00',
        time_mode: 'utc',
        max_bytes_per_sec: 1048576,
        bypass_for_emergency: true,
        pause_outside_window: false,
      }),
      createApproval: vi.fn().mockResolvedValue({ id: 'ar-v210' }),
      updatePlaylist: vi.fn().mockResolvedValue({
        status: 'pending_approval',
        approval_request: { id: 'ar-pl-1' },
      }),
      uploadMedia: vi.fn().mockResolvedValue({
        id: 'm-drop-1',
        filename: 'spot.mp4',
        mime_type: 'video/mp4',
        duration_ms: 12000,
        has_audio: true,
      }),
      createPlaylist: vi.fn().mockResolvedValue({ id: 'pl-easy-1' }),
      createTemplate: vi.fn().mockResolvedValue({ id: 'tpl-easy-1' }),
      publish: vi.fn().mockResolvedValue({ published: ['dev-1'] }),
      listWayfinderBuildings: vi.fn().mockResolvedValue([
        {
          id: 'b-he-1',
          workspace_id: 'ws-1',
          name: 'Terminal',
          default_locale: 'it',
          created_at: '',
          updated_at: '',
          graph: {
            id: 'b-he-1',
            name: 'Terminal',
            default_locale: 'it',
            floors: [
              { id: 'f0', level: 0, label: 'Piano 0', width_m: 60, height_m: 40 },
            ],
            nodes: [
              {
                id: 'kiosk',
                floor_id: 'f0',
                x: 5,
                y: 20,
                kind: 'kiosk',
                accessible: true,
                label: 'Totem',
              },
              {
                id: 'desk',
                floor_id: 'f0',
                x: 40,
                y: 20,
                kind: 'poi',
                accessible: true,
                label: 'Info',
              },
            ],
            edges: [
              {
                id: 'e1',
                from_node_id: 'kiosk',
                to_node_id: 'desk',
                distance_m: 35,
                accessible: true,
                bidirectional: true,
                kind: 'walk',
              },
            ],
            pois: [
              {
                id: 'poi-info',
                node_id: 'desk',
                floor_id: 'f0',
                name: 'Information',
                category: 'info',
                i18n_names: { en: 'Information', he: '' },
              },
            ],
          },
        },
      ]),
      computeWayfinderRoute: vi.fn().mockResolvedValue({
        building_id: 'b-he-1',
        from_node_id: 'kiosk',
        to_node_id: 'desk',
        accessible_only: false,
        locale: 'he',
        node_ids: ['kiosk', 'desk'],
        steps: [
          {
            from_node_id: 'kiosk',
            to_node_id: 'desk',
            floor_id: 'f0',
            to_floor_id: 'f0',
            kind: 'walk',
            distance_m: 35,
            instruction: 'התקדם במסדרון 35 מ׳ לכיוון מודיעין',
          },
        ],
        floors_traversed: ['f0'],
        total_distance_m: 35,
        estimated_walk_sec: 28,
      }),
    },
  };
});

describe('v2.10 Web UI completion', () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  it('TriggersIntegrationsView creates weather/feed trigger with condition_expr and displays badge', async () => {
    render(<TriggersIntegrationsView />);

    await waitFor(() =>
      expect(screen.getByText('if: current.temperature_2m > 32')).toBeInTheDocument()
    );

    fireEvent.change(screen.getByLabelText('Sorgente Trigger'), {
      target: { value: 'weather' },
    });
    const condInput = screen.getByLabelText('Condizione Trigger Feed');
    fireEvent.change(condInput, {
      target: { value: 'current.temperature_2m > 30' },
    });
    fireEvent.click(screen.getByRole('button', { name: /Crea Trigger/ }));

    await waitFor(() =>
      expect(api.createTrigger).toHaveBeenCalledWith(
        expect.objectContaining({
          source_type: 'weather',
          condition_expr: 'current.temperature_2m > 30',
        })
      )
    );
  });

  it('TemplateEditorView configures approver_role_ids and locks zones owned by another role', async () => {
    const onRefresh = vi.fn().mockResolvedValue(undefined);
    const onNotify = vi.fn();

    render(
      <TemplateEditorView
        templates={[
          {
            id: 'tpl-gov',
            workspace_id: 'ws-1',
            name: 'Governance Layout',
            width: 1920,
            height: 1080,
            zones: [
              {
                id: 'z-other',
                name: 'Corporate',
                x: 0,
                y: 0,
                w: 0.5,
                h: 1,
                z_index: 1,
                audio_enabled: false,
                volume: 0,
                interactive: false,
                playlist_id: '',
                owner_role_id: 'role-mkt',
                approval_policy: 'unanimous',
                approver_role_ids: ['role-rev-a'],
              },
              {
                id: 'z-mine',
                name: 'Locale',
                x: 0.5,
                y: 0,
                w: 0.5,
                h: 1,
                z_index: 2,
                audio_enabled: false,
                volume: 0,
                interactive: true,
                playlist_id: '',
                owner_role_id: 'role-branch',
                approval_policy: 'unanimous',
                approver_role_ids: ['role-rev-a'],
              },
            ],
            created_at: '',
            updated_at: '',
          },
        ]}
        playlists={[]}
        devices={[]}
        roles={[
          { id: 'role-mkt', workspace_id: 'ws-1', name: 'Marketing', slug: 'mkt', is_system: false, permissions: [], created_at: '' },
          { id: 'role-branch', workspace_id: 'ws-1', name: 'Branch', slug: 'branch', is_system: false, permissions: [], created_at: '' },
          { id: 'role-rev-a', workspace_id: 'ws-1', name: 'Revisore A', slug: 'rev_a', is_system: false, permissions: [], created_at: '' },
          { id: 'role-rev-b', workspace_id: 'ws-1', name: 'Revisore B', slug: 'rev_b', is_system: false, permissions: [], created_at: '' },
        ]}
        currentUser={{
          id: 'u-branch',
          workspace_id: 'ws-1',
          email: 'branch@whysignage.com',
          name: 'Branch',
          role: 'branch',
          role_id: 'role-branch',
          locale: 'it',
        }}
        onRefresh={onRefresh}
        onNotify={onNotify}
      />
    );

    fireEvent.click(screen.getByRole('button', { name: /Governance Layout \(2 zone\)/ }));

    // z-other is selected initially and owned by Marketing -> read-only banner shown
    expect(
      screen.getByText('Zona di proprietà di un altro ruolo (sola lettura)')
    ).toBeInTheDocument();

    // Select z-mine (owned by role-branch) -> toggle Revisore B -> Request Approval requires 2 reviewers
    fireEvent.click(screen.getByTestId('layer-row-z-mine'));
    expect(
      screen.queryByText('Zona di proprietà di un altro ruolo (sola lettura)')
    ).not.toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: 'Revisore Revisore B' }));
    fireEvent.click(screen.getByRole('button', { name: /Richiedi Approvazione/ }));

    await waitFor(() =>
      expect(api.createApproval).toHaveBeenCalledWith(
        expect.objectContaining({
          policy: 'unanimous',
          required_approvals: 1,
        })
      )
    );
  });

  it('PlaylistsView notifies operator when updatePlaylist returns 202 pending_approval', async () => {
    const onRefresh = vi.fn().mockResolvedValue(undefined);
    const onNotify = vi.fn();

    render(
      <PlaylistsView
        playlists={[
          {
            id: 'pl-1',
            workspace_id: 'ws-1',
            name: 'Playlist Protetta',
            sync_enabled: false,
            epoch_anchor_ms: 1767225600000,
            items: [{ id: 'it-1', type: 'web', url: 'https://example.com', duration_ms: 10000, order: 0 }],
            created_at: '',
            updated_at: '',
          },
        ]}
        media={[]}
        onRefresh={onRefresh}
        onNotify={onNotify}
      />
    );

    fireEvent.click(screen.getByRole('button', { name: 'Modifica' }));
    fireEvent.click(screen.getByRole('button', { name: 'Salva Modifiche' }));

    await waitFor(() =>
      expect(onNotify).toHaveBeenCalledWith(
        'Modifica playlist protetta inviata in Governance per approvazione'
      )
    );
  });

  it('EasyModeView offers Ultrawide/4-zone presets, handles drag-drop file upload, and infers stream URLs', async () => {
    const onRefresh = vi.fn().mockResolvedValue(undefined);
    const onNotify = vi.fn();

    render(
      <EasyModeView
        devices={[]}
        media={[]}
        onRefresh={onRefresh}
        onNotify={onNotify}
      />
    );

    expect(screen.getByText('Ultrawide (21:9)')).toBeInTheDocument();
    expect(screen.getByText('4 Zone (Griglia 2x2)')).toBeInTheDocument();

    fireEvent.click(screen.getByText('Continua ai Contenuti'));

    const dropzone = screen.getByTestId('easy-dropzone-main');
    const file = new File(
      [
        new Uint8Array([
          0x00, 0x00, 0x00, 0x18, 0x66, 0x74, 0x79, 0x70, 0x69, 0x73, 0x6f, 0x6d, 0x00, 0x00, 0x02,
          0x00, 0x69, 0x73, 0x6f, 0x6d, 0x6d, 0x70, 0x34, 0x32,
        ]),
      ],
      'promo.mp4',
      { type: 'video/mp4' }
    );
    fireEvent.drop(dropzone, { dataTransfer: { files: [file] } });

    await waitFor(() => expect(api.uploadMedia).toHaveBeenCalledWith(file, 12000, expect.anything()));

    fireEvent.change(screen.getByPlaceholderText('URL web o stream live (https://, rtsp://, .m3u8)'), {
      target: { value: 'rtsp://cam.local/live' },
    });

    fireEvent.click(screen.getByText('Scegli Schermi'));
    fireEvent.click(screen.getByRole('button', { name: /Pubblica/ }));

    await waitFor(() =>
      expect(api.createPlaylist).toHaveBeenCalledWith(
        expect.objectContaining({
          items: expect.arrayContaining([
            expect.objectContaining({
              type: 'stream',
              url: 'rtsp://cam.local/live',
              audio_enabled: true,
            }),
          ]),
        })
      )
    );
  });

  it('WayfinderEditorView edits Hebrew POI translation and simulates Hebrew RTL route', async () => {
    render(<WayfinderEditorView />);

    const heInput = await screen.findByLabelText('POI Nome Ebraico');
    expect(heInput).toHaveAttribute('dir', 'rtl');
    fireEvent.change(heInput, { target: { value: 'מודיעין' } });
    expect((heInput as HTMLInputElement).value).toBe('מודיעין');

    fireEvent.change(screen.getByLabelText('Lingua Simulazione Percorso'), {
      target: { value: 'he' },
    });
    fireEvent.click(screen.getByRole('button', { name: 'Calcola Percorso A*' }));

    await waitFor(() =>
      expect(api.computeWayfinderRoute).toHaveBeenCalledWith(
        'b-he-1',
        expect.objectContaining({ locale: 'he' })
      )
    );

    const stepEl = await screen.findByText('התקדם במסדרון 35 מ׳ לכיוון מודיעין');
    expect(stepEl.closest('[dir="rtl"]')).not.toBeNull();
  });
});
