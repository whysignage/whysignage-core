import { render, screen, fireEvent, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { TemplateEditorView } from '../components/TemplateEditorView';
import { GovernanceView } from '../components/GovernanceView';
import { VideowallDataView } from '../components/VideowallDataView';
import { PlaylistsView } from '../components/PlaylistsView';
import { MediaView } from '../components/MediaView';
import { ProfileModal } from '../components/ProfileModal';
import { api } from '../api';

vi.mock('../api', async () => {
  const actual = await vi.importActual<typeof import('../api')>('../api');
  return {
    ...actual,
    api: {
      ...actual.api,
      createTemplate: vi.fn().mockResolvedValue({ id: 'tpl-1', zones: [] }),
      updateTemplate: vi.fn().mockResolvedValue({ id: 'tpl-1', zones: [] }),
      publish: vi.fn().mockResolvedValue({ published: ['dev-lobby'] }),
      createApproval: vi.fn().mockResolvedValue({ id: 'apr-new' }),
      updateVideowall: vi.fn().mockResolvedValue({ wall: { id: 'vw-1', name: 'Showroom 2x2' }, tiles: [] }),
      updateAuthMe: vi.fn().mockResolvedValue({
        user: {
          id: 'u-1',
          workspace_id: 'ws-1',
          email: 'admin@whysignage.com',
          name: 'Simone Nuova',
          role: 'admin',
          locale: 'en',
          active: true,
          created_at: '2026-11-27T00:00:00Z',
        },
        permissions: ['*'],
      }),
      listVideowalls: vi.fn().mockResolvedValue([
        {
          id: 'vw-1',
          workspace_id: 'ws-1',
          name: 'Showroom 2x2',
          rows: 1,
          cols: 2,
          screen_width_mm: 1000,
          screen_height_mm: 500,
          bezel_top_mm: 5,
          bezel_bottom_mm: 5,
          bezel_left_mm: 5,
          bezel_right_mm: 5,
          assignments: {},
        },
      ]),
      listDataBoundSources: vi.fn().mockResolvedValue([]),
      getVideowallTiles: vi.fn().mockResolvedValue({ tiles: [] }),
    },
  };
});

describe('v1.7.0 WYSIWYG, Videowall, Wayfinder & Operator Profile Spec Closure', () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  it('assigns playlists via WYSIWYG Playlist Dock and publishes templates to targeted screens/groups', async () => {
    const onRefresh = vi.fn().mockResolvedValue(undefined);
    const onNotify = vi.fn();

    render(
      <TemplateEditorView
        templates={[
          {
            id: 'tpl-1',
            workspace_id: 'ws-1',
            name: 'Lobby Split',
            width: 1920,
            height: 1080,
            zones: [
              {
                id: 'z-1',
                name: 'Area Principale',
                x: 0,
                y: 0,
                w: 0.7,
                h: 1,
                z_index: 1,
                audio_enabled: false,
                volume: 0,
                interactive: false,
                approval_policy: 'quorum',
                playlist_id: '',
              },
            ],
            created_at: '2026-11-27T00:00:00Z',
            updated_at: '2026-11-27T00:00:00Z',
          },
        ]}
        playlists={[
          {
            id: 'pl-promo',
            workspace_id: 'ws-1',
            name: 'Promo Autunno',
            sync_enabled: false,
            epoch_anchor_ms: 1767225600000,
            items: [],
            created_at: '2026-11-27T00:00:00Z',
            updated_at: '2026-11-27T00:00:00Z',
          },
        ]}
        devices={[
          {
            id: 'dev-lobby',
            workspace_id: 'ws-1',
            name: 'Totem Ingresso',
            platform: 'macos',
            pairing_status: 'approved',
            online: true,
            created_at: '2026-11-27T00:00:00Z',
          } as any,
        ]}
        groups={[
          {
            id: 'grp-piano0',
            workspace_id: 'ws-1',
            name: 'Piano Terra',
            created_at: '2026-11-27T00:00:00Z',
          } as any,
        ]}
        onRefresh={onRefresh}
        onNotify={onNotify}
      />
    );

    expect(screen.getByTestId('wysiwyg-stage')).toBeInTheDocument();

    // Load template tpl-1 into WYSIWYG editor
    fireEvent.click(screen.getByText('Lobby Split (1 zone)'));

    // Assign playlist from dock to selected zone
    fireEvent.click(screen.getByLabelText('Assegna playlist Promo Autunno alla zona selezionata'));
    await waitFor(() => {
      expect(onNotify).toHaveBeenCalledWith(expect.stringContaining('Promo Autunno'));
    });

    // Submit approval request when zone approval_policy != none
    fireEvent.click(screen.getByText('Richiedi Approvazione'));
    await waitFor(() => {
      expect(api.createApproval).toHaveBeenCalledWith(
        expect.objectContaining({
          resource_type: 'template',
          resource_id: 'tpl-1',
        })
      );
    });

    // Open Targeted Screen/Group Publisher modal and confirm assignment
    fireEvent.click(screen.getByText('Pubblica'));
    fireEvent.click(screen.getByText('Piano Terra'));
    fireEvent.click(screen.getByText('Pubblica su 1 Schermi'));
    fireEvent.click(screen.getByText('Conferma & Pubblica'));
    await waitFor(() => {
      expect(api.updateTemplate).toHaveBeenCalled();
      expect(api.publish).toHaveBeenCalledWith({
        template_id: 'tpl-1',
        device_ids: ['dev-lobby'],
        group_ids: ['grp-piano0'],
      });
    });
  });

  it('expands visual layout diff preview and review audit trail inside GovernanceView', () => {
    render(
      <GovernanceView
        roles={[]}
        users={[]}
        webhooks={[]}
        approvals={[
          {
            id: 'apr-1',
            workspace_id: 'ws-1',
            resource_type: 'template',
            resource_id: 'tpl-1',
            payload_json: JSON.stringify({
              name: 'Vetrine 4K',
              width: 3840,
              height: 2160,
              zones: [{ id: 'z-1', name: 'Hero', x: 0, y: 0, w: 1, h: 1, z_index: 1 }],
            }),
            requested_by: 'u-editor',
            required_approvals: 1,
            status: 'pending',
            created_at: '2026-11-27T10:00:00Z',
            reviews: [
              {
                id: 'rev-1',
                request_id: 'apr-1',
                reviewer_id: 'u-admin',
                decision: 'approved',
                comment: 'Layout verificato',
                created_at: '2026-11-27T10:05:00Z',
              },
            ],
          } as any,
        ]}
        onRefresh={vi.fn().mockResolvedValue(undefined)}
        onNotify={vi.fn()}
      />
    );

    fireEvent.click(screen.getByText('Anteprima Visuale Modifica'));
    expect(screen.getByText('Proposta Layout: Vetrine 4K (3840x2160)')).toBeInTheDocument();
    expect(screen.getByText('Hero')).toBeInTheDocument();
    expect(screen.getByText(/Layout verificato/)).toBeInTheDocument();
  });

  it('updates videowall matrix assignments and saves via updateVideowall', async () => {
    const onNotify = vi.fn();
    render(
      <VideowallDataView
        devices={[
          {
            id: 'dev-a',
            workspace_id: 'ws-1',
            name: 'Pannello Sinistro',
            platform: 'linux',
            pairing_status: 'approved',
            online: true,
            created_at: '2026-11-27T00:00:00Z',
          } as any,
        ]}
        playlists={[
          {
            id: 'pl-wall',
            workspace_id: 'ws-1',
            name: 'Canvas 4K',
            sync_enabled: true,
            epoch_anchor_ms: 1767225600000,
            items: [],
            created_at: '2026-11-27T00:00:00Z',
            updated_at: '2026-11-27T00:00:00Z',
          },
        ]}
        onNotify={onNotify}
      />
    );

    await waitFor(() => {
      expect(screen.getByText('Showroom 2x2 (1x2)')).toBeInTheDocument();
    });

    const selects = screen.getAllByRole('combobox');
    fireEvent.change(selects[0], { target: { value: 'pl-wall' } });
    fireEvent.click(screen.getByText('Salva & Applica Videowall'));

    await waitFor(() => {
      expect(api.updateVideowall).toHaveBeenCalledWith(
        'vw-1',
        expect.objectContaining({ playlist_id: 'pl-wall' })
      );
    });
  });

  it('adds Wayfinder maps in PlaylistsView, shows playlist usage in MediaView, and updates profile in ProfileModal', async () => {
    const onUpdated = vi.fn();
    const onClose = vi.fn();
    const onNotify = vi.fn();

    render(
      <MediaView
        media={[
          {
            id: 'm-used',
            workspace_id: 'ws-1',
            filename: 'hero.jpg',
            mime_type: 'image/jpeg',
            size_bytes: 2048,
            duration_ms: 8000,
            sha256_hash: 'abc123def456',
            created_at: '2026-11-27T00:00:00Z',
          },
        ]}
        playlists={[
          {
            id: 'pl-1',
            workspace_id: 'ws-1',
            name: 'Lobby',
            sync_enabled: false,
            epoch_anchor_ms: 1767225600000,
            created_at: '2026-11-27T00:00:00Z',
            updated_at: '2026-11-27T00:00:00Z',
            items: [
              {
                id: 'it-1',
                type: 'image',
                media_id: 'm-used',
                duration_ms: 8000,
                transition: 'fade',
                order: 0,
              },
            ],
          },
        ]}
        onRefresh={vi.fn().mockResolvedValue(undefined)}
        onNotify={onNotify}
      />
    );
    expect(screen.getByText('In uso in 1 playlist')).toBeInTheDocument();

    render(
      <ProfileModal
        user={{
          id: 'u-1',
          workspace_id: 'ws-1',
          email: 'admin@whysignage.com',
          name: 'Admin',
          role: 'admin',
          locale: 'it',
        }}
        permissions={['*']}
        onClose={onClose}
        onUpdated={onUpdated}
        onNotify={onNotify}
      />
    );
    fireEvent.click(screen.getByText('Salva Profilo'));
    await waitFor(() => {
      expect(api.updateAuthMe).toHaveBeenCalled();
      expect(onUpdated).toHaveBeenCalled();
    });

    const onWfSaved = vi.fn().mockResolvedValue(undefined);
    render(
      <PlaylistsView
        playlists={[
          {
            id: 'pl-wf',
            workspace_id: 'ws-1',
            name: 'Kiosk',
            sync_enabled: false,
            epoch_anchor_ms: 1767225600000,
            created_at: '2026-11-27T00:00:00Z',
            updated_at: '2026-11-27T00:00:00Z',
            items: [],
          },
        ]}
        media={[]}
        wayfinderBuildings={[
          {
            id: 'bldg-hq',
            workspace_id: 'ws-1',
            name: 'Campus Nord',
            default_locale: 'it',
            created_at: '2026-11-27T00:00:00Z',
            updated_at: '2026-11-27T00:00:00Z',
            graph: {
              id: 'bldg-hq',
              name: 'Campus Nord',
              default_locale: 'it',
              floors: [{ id: 'f0', level: 0, label: 'PT', width_m: 40, height_m: 30 }],
              nodes: [],
              edges: [],
              pois: [],
            },
          },
        ]}
        onRefresh={onWfSaved}
        onNotify={onNotify}
      />
    );
    fireEvent.click(screen.getByText('Nuova Playlist'));
    expect(screen.getByText('Mappe Wayfinder Interattive')).toBeInTheDocument();
  });
});
