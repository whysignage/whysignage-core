import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { TriggersIntegrationsView } from '../components/TriggersIntegrationsView';
import { api } from '../api';

vi.mock('../api', async () => {
  const actual = await vi.importActual<typeof import('../api')>('../api');
  return {
    ...actual,
    api: {
      ...actual.api,
      listTriggers: vi.fn().mockResolvedValue([]),
      listCapAlerts: vi.fn().mockResolvedValue([]),
      listIntegrations: vi.fn().mockResolvedValue([
        {
          id: 'int-nc-1',
          workspace_id: 'ws-1',
          kind: 'nextcloud',
          name: 'Cartella Promo',
          base_url: 'https://cloud.local/remote.php/dav/files/kiosk/',
          config: { username: 'kiosk' },
          enabled: true,
          last_sync_at: '',
          last_status: 'pending',
          last_error: '',
        },
      ]),
      listApiKeys: vi.fn().mockResolvedValue([
        {
          id: 'key-1',
          workspace_id: 'ws-1',
          name: 'POS Existing',
          key_prefix: 'ws_trig_existing',
          allowed_device_ids: ['dev-1'],
          allowed_zone_ids: ['zone-a'],
          revoked: false,
          created_at: '2026-11-28T10:00:00Z',
        },
      ]),
      createApiKey: vi.fn().mockResolvedValue({
        api_key: {
          id: 'key-2',
          workspace_id: 'ws-1',
          name: 'Kiosk Hall',
          key_prefix: 'ws_trig_newkey00',
          allowed_device_ids: ['dev-1'],
          allowed_zone_ids: ['main'],
          revoked: false,
          created_at: '2026-11-28T12:00:00Z',
        },
        plaintext_key: 'ws_trig_newkey001122334455',
        hmac_secret: 'hmac-secret-xyz',
      }),
      deleteApiKey: vi.fn().mockResolvedValue(undefined),
      syncIntegrationMedia: vi.fn().mockResolvedValue({
        imported_count: 2,
        skipped_count: 1,
      }),
      getBandwidthPolicy: vi.fn().mockResolvedValue({
        window_start_hhmm: '22:00',
        window_end_hhmm: '06:00',
        max_bytes_per_sec: 0,
        bypass_for_emergency: true,
        pause_outside_window: false,
      }),
      getMetricsRaw: vi.fn().mockResolvedValue('whysignage_devices_total 1'),
    },
  };
});

describe('v2.16 Scoped API Keys & Nextcloud Media Sync UI', () => {
  it('triggers Nextcloud media sync and creates/revokes scoped trigger API keys', async () => {
    render(
      <TriggersIntegrationsView
        devices={[
          {
            id: 'dev-1',
            workspace_id: 'ws-1',
            name: 'Totem Reception',
            status: 'online',
          } as never,
        ]}
      />
    );

    const syncBtn = await screen.findByRole('button', { name: /Sincronizza Media/i });
    fireEvent.click(syncBtn);

    await waitFor(() => {
      expect(api.syncIntegrationMedia).toHaveBeenCalledWith('int-nc-1');
    });
    expect(await screen.findByText(/2 importati, 1 già presenti/i)).toBeTruthy();

    expect(await screen.findByText('POS Existing')).toBeTruthy();

    const nameInput = screen.getByPlaceholderText(/Nome integrazione esterna/i);
    fireEvent.change(nameInput, { target: { value: 'Kiosk Hall' } });

    const createBtn = screen.getByRole('button', { name: /Genera API Key/i });
    fireEvent.click(createBtn);

    await waitFor(() => {
      expect(api.createApiKey).toHaveBeenCalledWith(
        expect.objectContaining({ name: 'Kiosk Hall' })
      );
    });
    expect(await screen.findByText(/ws_trig_newkey001122334455/)).toBeTruthy();
    expect(screen.getByText(/hmac-secret-xyz/)).toBeTruthy();

    const revokeBtn = screen.getByRole('button', { name: /Revoca/i });
    fireEvent.click(revokeBtn);

    await waitFor(() => {
      expect(api.deleteApiKey).toHaveBeenCalledWith('key-1');
    });
  });
});
