import { render, screen, fireEvent, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { TemplateEditorView } from '../components/TemplateEditorView';
import { PlaylistsView } from '../components/PlaylistsView';
import { LiveTemplatePreviewModal } from '../components/LiveTemplatePreviewModal';
import { GovernanceView } from '../components/GovernanceView';
import { AnalyticsOtaView } from '../components/AnalyticsOtaView';
import { api } from '../api';

vi.mock('../api', async () => {
  const actual = await vi.importActual<typeof import('../api')>('../api');
  return {
    ...actual,
    api: {
      ...actual.api,
      updateTemplate: vi.fn().mockResolvedValue({ id: 'tpl-1', zones: [] }),
      createPlaylist: vi.fn().mockResolvedValue({ id: 'pl-saved', items: [] }),
      createRole: vi.fn().mockResolvedValue({ id: 'role-custom', name: 'Filiale', slug: 'filiale', is_system: false, permissions: ['devices.read'] }),
      deleteRole: vi.fn().mockResolvedValue(undefined),
      updateUser: vi.fn().mockResolvedValue({ id: 'u-2', role: 'filiale' }),
      listProofOfPlayFiltered: vi.fn().mockResolvedValue([
        {
          id: 'pop-1',
          device_id: 'dev-1',
          zone_id: 'z-1',
          media_id: 'm-1',
          filename: 'promo.mp4',
          started_at_utc: '2026-11-27T10:00:00Z',
          ended_at_utc: '2026-11-27T10:00:15Z',
          played_ms: 15000,
        },
      ]),
      exportProofOfPlay: vi.fn().mockResolvedValue(new Blob(['{}'], { type: 'application/json' })),
    },
  };
});

describe('v1.8.0 UX Fixes, Infinite Playlist, Drag Layer Stacking & Spec Features', () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  it('reorders Z-index layers by drag and drop and updates rotation, borders, and return template', async () => {
    const onRefresh = vi.fn().mockResolvedValue(undefined);
    const onNotify = vi.fn();

    render(
      <TemplateEditorView
        templates={[
          {
            id: 'tpl-1',
            workspace_id: 'ws-1',
            name: 'Layered Canvas',
            width: 1920,
            height: 1080,
            zones: [
              {
                id: 'z-back',
                name: 'Sfondo',
                x: 0,
                y: 0,
                w: 1,
                h: 1,
                z_index: 1,
                audio_enabled: false,
                volume: 0,
                interactive: true,
                playlist_id: '',
              },
              {
                id: 'z-front',
                name: 'Overlay',
                x: 0.2,
                y: 0.2,
                w: 0.4,
                h: 0.4,
                z_index: 2,
                audio_enabled: false,
                volume: 0,
                interactive: false,
                playlist_id: '',
              },
            ],
            created_at: '2026-11-27T00:00:00Z',
            updated_at: '2026-11-27T00:00:00Z',
          },
        ]}
        playlists={[]}
        devices={[]}
        onRefresh={onRefresh}
        onNotify={onNotify}
      />
    );

    fireEvent.click(screen.getByText('Layered Canvas (2 zone)'));

    // Drag bottom layer z-back onto top layer z-front
    const rowBack = screen.getByTestId('layer-row-z-back');
    const rowFront = screen.getByTestId('layer-row-z-front');
    const dt = {
      dataTransfer: {
        effectAllowed: 'move',
        dropEffect: 'move',
        setData: vi.fn(),
        getData: (type: string) => (type.includes('layer') || type === 'text/plain' ? 'z-back' : ''),
      },
    };
    fireEvent.dragStart(rowBack, dt);
    fireEvent.dragOver(rowFront, dt);
    fireEvent.drop(rowFront, dt);

    expect(screen.getByText('Z:2 — Sfondo')).toBeInTheDocument();
    expect(screen.getByText('Z:1 — Overlay')).toBeInTheDocument();

    // Update rotation, border, radius, and return template on selected zone (z-back)
    fireEvent.change(screen.getByLabelText('Rotazione Zona'), { target: { value: '15' } });
    fireEvent.change(screen.getByLabelText('Spessore Bordo Zona'), { target: { value: '4' } });
    fireEvent.change(screen.getByLabelText('Raggio Bordo Zona'), { target: { value: '12' } });
    fireEvent.change(screen.getByLabelText('Template di ritorno inattività'), { target: { value: 'tpl-1' } });

    fireEvent.click(screen.getByText('Salva'));
    await waitFor(() => {
      expect(api.updateTemplate).toHaveBeenCalledWith(
        'tpl-1',
        expect.objectContaining({
          zones: expect.arrayContaining([
            expect.objectContaining({
              id: 'z-back',
              z_index: 2,
              rotation: 15,
              border_width: 4,
              border_radius: 12,
              return_template_id: 'tpl-1',
            }),
          ]),
        })
      );
    });
  });

  it('uses compact + Media button, duplicates items, and saves infinite duration in PlaylistsView', async () => {
    const onRefresh = vi.fn().mockResolvedValue(undefined);
    const onNotify = vi.fn();

    render(
      <PlaylistsView
        playlists={[]}
        media={[
          {
            id: 'med-1',
            workspace_id: 'ws-1',
            filename: 'menu_fisso_ristorante.png',
            mime_type: 'image/png',
            size_bytes: 12000,
            duration_ms: 10000,
            sha256_hash: 'deadbeef',
            created_at: '2026-11-27T00:00:00Z',
          },
        ]}
        onRefresh={onRefresh}
        onNotify={onNotify}
      />
    );

    const addBtn = screen.getByLabelText('Aggiungi media menu_fisso_ristorante.png');
    expect(addBtn).toHaveTextContent('+ Media');

    fireEvent.click(addBtn);
    fireEvent.click(screen.getByLabelText('Duplica elemento 1'));
    expect(screen.getByTestId('playlist-item-row-0')).toBeInTheDocument();
    expect(screen.getByTestId('playlist-item-row-1')).toBeInTheDocument();

    // Mark first item as infinite duration
    fireEvent.click(screen.getByLabelText('Durata illimitata elemento 1'));
    expect(screen.getByText('Contenuto fisso (durata illimitata — non passa al successivo)')).toBeInTheDocument();

    fireEvent.change(screen.getByPlaceholderText('es. Promo Ingresso Sync'), {
      target: { value: 'Menu Sempre Visibile' },
    });
    fireEvent.click(screen.getByText('Salva Playlist'));

    await waitFor(() => {
      expect(api.createPlaylist).toHaveBeenCalledWith(
        expect.objectContaining({
          name: 'Menu Sempre Visibile',
          items: expect.arrayContaining([
            expect.objectContaining({ infinite: true, duration_ms: 0 }),
          ]),
        })
      );
    });
  });

  it('uses ws-backdrop, hides unassigned zone placeholders, and locks infinite items in LiveTemplatePreviewModal', () => {
    render(
      <LiveTemplatePreviewModal
        name="Test Preview"
        canvasDim={{ width: 1920, height: 1080 }}
        zones={[
          {
            id: 'z-empty',
            name: 'Zona Vuota',
            x: 0,
            y: 0,
            w: 0.5,
            h: 1,
            z_index: 1,
            audio_enabled: false,
            volume: 0,
            interactive: false,
            playlist_id: '',
          },
          {
            id: 'z-inf',
            name: 'Zona Fissa',
            x: 0.5,
            y: 0,
            w: 0.5,
            h: 1,
            z_index: 2,
            audio_enabled: false,
            volume: 0,
            interactive: false,
            playlist_id: 'pl-inf',
          },
        ]}
        playlists={[
          {
            id: 'pl-inf',
            workspace_id: 'ws-1',
            name: 'Inf PL',
            sync_enabled: false,
            epoch_anchor_ms: 1767225600000,
            created_at: '2026-11-27T00:00:00Z',
            updated_at: '2026-11-27T00:00:00Z',
            items: [
              { id: 'it-1', type: 'web', url: 'https://first.local', duration_ms: 0, infinite: true, order: 0 },
              { id: 'it-2', type: 'web', url: 'https://second.local', duration_ms: 5000, order: 1 },
            ],
          },
        ]}
        media={[]}
        dataSources={[]}
        onClose={vi.fn()}
      />
    );

    const dialog = screen.getByRole('dialog');
    expect(dialog.className).toContain('ws-backdrop');
    expect(dialog.className).not.toContain('bg-black/80');
    expect(screen.queryByText('Nessuna playlist assegnata')).toBeNull();
    expect(screen.getByTitle('Zona Fissa')).toHaveAttribute('src', 'https://first.local');

    fireEvent.click(screen.getByLabelText('Avanti 5s'));
    fireEvent.click(screen.getByLabelText('Avanti 5s'));
    expect(screen.getByTitle('Zona Fissa')).toHaveAttribute('src', 'https://first.local');
  });

  it('supports custom RBAC roles and inline user role updates in GovernanceView, plus PoP filters & exports in AnalyticsOtaView', async () => {
    const onRefresh = vi.fn().mockResolvedValue(undefined);
    const onNotify = vi.fn();

    render(
      <GovernanceView
        roles={[
          {
            id: 'r-sys',
            workspace_id: 'ws-1',
            name: 'Viewer',
            slug: 'viewer',
            is_system: true,
            permissions: ['devices.read'],
            created_at: '2026-11-27T00:00:00Z',
          },
          {
            id: 'r-custom',
            workspace_id: 'ws-1',
            name: 'Filiale',
            slug: 'filiale',
            is_system: false,
            permissions: ['devices.read'],
            created_at: '2026-11-27T00:00:00Z',
          },
        ]}
        users={[
          {
            id: 'u-2',
            workspace_id: 'ws-1',
            email: 'op@whysignage.com',
            name: 'Operatore',
            role: 'viewer',
            role_id: 'r-sys',
            locale: 'it',
          },
        ]}
        approvals={[]}
        webhooks={[]}
        onRefresh={onRefresh}
        onNotify={onNotify}
      />
    );

    fireEvent.change(screen.getByLabelText('Nome nuovo ruolo'), { target: { value: 'Marketing Sud' } });
    fireEvent.click(screen.getByText('Crea Ruolo'));
    await waitFor(() => {
      expect(api.createRole).toHaveBeenCalledWith(expect.objectContaining({ name: 'Marketing Sud' }));
    });

    fireEvent.change(screen.getByLabelText('Ruolo utente op@whysignage.com'), { target: { value: 'r-custom' } });
    await waitFor(() => {
      expect(api.updateUser).toHaveBeenCalledWith('u-2', { role: 'filiale', role_id: 'r-custom' });
    });

    fireEvent.click(screen.getByLabelText('Elimina ruolo Filiale'));
    await waitFor(() => {
      expect(api.deleteRole).toHaveBeenCalledWith('r-custom');
    });

    render(
      <AnalyticsOtaView
        popRecords={[]}
        interactions={null}
        otaReleases={[]}
        devices={[
          {
            id: 'dev-1',
            workspace_id: 'ws-1',
            name: 'Hall',
            hostname: 'hall',
            os_type: 'macos',
            resolution: '1920x1080',
            app_version: '0.1.0',
            pairing_status: 'approved',
            pub_ed25519: '',
            status: 'online',
            telemetry_json: '{}',
            created_at: '2026-11-27T00:00:00Z',
          },
        ]}
        media={[
          {
            id: 'm-1',
            workspace_id: 'ws-1',
            filename: 'promo.mp4',
            mime_type: 'video/mp4',
            size_bytes: 5000,
            duration_ms: 15000,
            sha256_hash: 'abc',
            created_at: '2026-11-27T00:00:00Z',
          },
        ]}
        onRefresh={onRefresh}
        onNotify={onNotify}
      />
    );

    fireEvent.change(screen.getByLabelText('Filtra PoP per dispositivo'), { target: { value: 'dev-1' } });
    fireEvent.click(screen.getByText('Applica Filtri'));
    await waitFor(() => {
      expect(api.listProofOfPlayFiltered).toHaveBeenCalledWith(expect.objectContaining({ device_id: 'dev-1' }));
      expect(screen.getByText('Riepilogo per Contenuto')).toBeInTheDocument();
    });

    if (typeof URL.createObjectURL !== 'function') {
      Object.defineProperty(URL, 'createObjectURL', {
        value: () => '',
        configurable: true,
        writable: true,
      });
    }
    if (typeof URL.revokeObjectURL !== 'function') {
      Object.defineProperty(URL, 'revokeObjectURL', {
        value: () => {},
        configurable: true,
        writable: true,
      });
    }
    const createObjectURLSpy = vi.spyOn(URL, 'createObjectURL').mockReturnValue('blob:whysignage-pop-json');
    const revokeObjectURLSpy = vi.spyOn(URL, 'revokeObjectURL').mockImplementation(() => {});
    const anchorClickSpy = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => {});
    try {
      fireEvent.click(screen.getByText('Esporta JSON'));
      await waitFor(() => {
        expect(api.exportProofOfPlay).toHaveBeenCalledWith('json', expect.objectContaining({ device_id: 'dev-1' }));
        expect(createObjectURLSpy).toHaveBeenCalledTimes(1);
        expect(createObjectURLSpy.mock.calls[0]?.[0]).toBeInstanceOf(Blob);
        expect(anchorClickSpy).toHaveBeenCalledTimes(1);
        expect(revokeObjectURLSpy).toHaveBeenCalledWith('blob:whysignage-pop-json');
      });
    } finally {
      createObjectURLSpy.mockRestore();
      revokeObjectURLSpy.mockRestore();
      anchorClickSpy.mockRestore();
    }
  });
});
