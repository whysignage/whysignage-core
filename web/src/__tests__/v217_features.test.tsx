import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { DevicesView } from '../components/DevicesView';
import { FleetMapView } from '../components/FleetMapView';
import { GovernanceView } from '../components/GovernanceView';
import { api } from '../api';

vi.mock('../api', async () => {
  const actual = await vi.importActual<typeof import('../api')>('../api');
  return {
    ...actual,
    api: {
      ...actual.api,
      updateGroup: vi.fn().mockResolvedValue({}),
      createRole: vi.fn().mockResolvedValue({ id: 'role-new' }),
      updateWorkspace: vi.fn().mockResolvedValue({}),
    },
  };
});

describe('v2.17 Group Governance, Role Group Scope & Intranet Map Tile Server UI', () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  it('updates group approval_policy via DevicesView group matrix', async () => {
    const onRefresh = vi.fn().mockResolvedValue(undefined);
    const onNotify = vi.fn();

    render(
      <DevicesView
        devices={[]}
        groups={[
          {
            id: 'grp-lobby',
            workspace_id: 'ws-1',
            name: 'Lobby',
            description: 'Atrio principale',
            approval_policy: 'none',
            required_approvals: 1,
            created_at: '',
          },
        ]}
        templates={[]}
        tokens={[]}
        workspace={{
          id: 'ws-1',
          name: 'Org',
          server_id: 'srv-1',
          ui_mode: 'pro',
          default_locale: 'it',
          server_pub_ed25519: '',
          server_pub_x25519: '',
          max_pending_devices: 20,
          created_at: '',
        }}
        onRefresh={onRefresh}
        onNotify={onNotify}
      />
    );

    const policySelect = screen.getByLabelText('Policy Approvazione Gruppo Lobby');
    fireEvent.change(policySelect, { target: { value: 'quorum' } });

    await waitFor(() => {
      expect(api.updateGroup).toHaveBeenCalledWith('grp-lobby', {
        approval_policy: 'quorum',
        required_approvals: 2,
      });
    });
  });

  it('creates custom role with allowed_group_ids and renders publish approval preview in GovernanceView', async () => {
    const onRefresh = vi.fn().mockResolvedValue(undefined);
    const onNotify = vi.fn();

    render(
      <GovernanceView
        roles={[
          {
            id: 'r-admin',
            workspace_id: 'ws-1',
            name: 'Super Admin',
            slug: 'super_admin',
            is_system: true,
            permissions: ['*'],
            created_at: '',
          },
        ]}
        allPermissions={['devices.read', 'devices.write', 'playlists.write']}
        groups={[
          {
            id: 'grp-1',
            workspace_id: 'ws-1',
            name: 'Lobby',
            description: '',
            created_at: '',
          },
        ]}
        users={[]}
        approvals={[
          {
            id: 'apr-pub-1',
            resource_type: 'publish',
            resource_id: 'tpl-1',
            zone_id: 'grp-1',
            submitted_by: 'u-1',
            status: 'pending_approval',
            policy: 'single',
            required_approvals: 1,
            payload_json: JSON.stringify({
              template_id: 'tpl-1',
              template_name: 'Promo Estate',
              group_id: 'grp-1',
              group_name: 'Lobby',
              device_ids: ['dev-1', 'dev-2'],
            }),
            reviews: [],
            created_at: '',
          },
        ]}
        webhooks={[]}
        onRefresh={onRefresh}
        onNotify={onNotify}
      />
    );

    expect(screen.getByText(/Pubblicazione Template: Promo Estate/i)).toBeTruthy();
    expect(screen.getByText(/Gruppo: Lobby/i)).toBeTruthy();

    fireEvent.change(screen.getByLabelText('Nome nuovo ruolo'), {
      target: { value: 'Gestore Lobby' },
    });
    fireEvent.click(screen.getByLabelText('newrole:group:Lobby'));
    fireEvent.click(screen.getByRole('button', { name: /Crea Ruolo/i }));

    await waitFor(() => {
      expect(api.createRole).toHaveBeenCalledWith(
        expect.objectContaining({
          name: 'Gestore Lobby',
          allowed_group_ids: ['grp-1'],
        })
      );
    });
  });

  it('saves intranet custom map tile server URL from FleetMapView', async () => {
    const onRefresh = vi.fn().mockResolvedValue(undefined);
    const onNotify = vi.fn();

    render(<FleetMapView features={[]} mapTileUrl="" onRefresh={onRefresh} onNotify={onNotify} />);

    fireEvent.click(screen.getByRole('button', { name: /Tile Server/i }));
    const input = screen.getByLabelText('URL Tile Server Intranet');
    fireEvent.change(input, {
      target: { value: 'https://tiles.intranet.local/{z}/{x}/{y}.png' },
    });
    fireEvent.click(screen.getByRole('button', { name: /Salva Tile URL/i }));

    await waitFor(() => {
      expect(api.updateWorkspace).toHaveBeenCalledWith({
        map_tile_url: 'https://tiles.intranet.local/{z}/{x}/{y}.png',
      });
    });
  });
});
