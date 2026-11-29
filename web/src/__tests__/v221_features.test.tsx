import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { DevicesView } from '../components/DevicesView';
import { GovernanceView } from '../components/GovernanceView';
import { api } from '../api';
import type { Device } from '../types';

vi.mock('../api', async () => {
  const actual = await vi.importActual<typeof import('../api')>('../api');
  return {
    ...actual,
    api: {
      ...actual.api,
      getSmtpConfig: vi.fn().mockResolvedValue(null),
      getApprovalQuickLink: vi.fn().mockResolvedValue({
        request_id: 'apr-v221',
        review_url: 'https://signage.local/approvals/quick/apr-v221?token=signed-tok',
        expires_at_utc: '2026-12-01T00:00:00Z',
      }),
      approveDevice: vi.fn().mockResolvedValue({ id: 'dev-pend-1', pairing_status: 'approved' }),
    },
  };
});

describe('v2.21 Mobile 1-Click Approval Links & SAS Pairing Verification UI', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    Object.assign(navigator, {
      clipboard: {
        writeText: vi.fn().mockResolvedValue(undefined),
      },
    });
  });

  it('generates and copies 1-click mobile approval link in GovernanceView', async () => {
    const onNotify = vi.fn();
    render(
      <GovernanceView
        roles={[]}
        users={[]}
        approvals={[
          {
            id: 'apr-v221',
            resource_type: 'template',
            resource_id: 'tpl-1',
            zone_id: 'main',
            submitted_by: 'u-editor',
            status: 'pending_approval',
            policy: 'single',
            required_approvals: 1,
            payload_json: '{}',
            reviews: [],
            created_at: '2026-11-29T09:00:00Z',
          },
        ]}
        webhooks={[]}
        onRefresh={vi.fn().mockResolvedValue(undefined)}
        onNotify={onNotify}
      />
    );

    fireEvent.click(screen.getByTestId('copy-quick-approval-link'));

    await waitFor(() => {
      expect(api.getApprovalQuickLink).toHaveBeenCalledWith('apr-v221');
      expect(
        screen.getByText('https://signage.local/approvals/quick/apr-v221?token=signed-tok')
      ).toBeTruthy();
    });
    expect(onNotify).toHaveBeenCalledWith('Link approvazione 1-click copiato (valido 48h)');
  });

  it('allows approving pending device by matching SAS fingerprint in DevicesView', async () => {
    const pendingDevice: Device = {
      id: 'dev-pend-1',
      workspace_id: 'ws-default',
      name: 'Totem Hall',
      hostname: 'totem-hall',
      os_type: 'macos',
      resolution: '1920x1080',
      app_version: '2.21.0',
      pairing_status: 'pending',
      pub_ed25519: 'ABCD1234EFGH5678IJKL',
      sas: '9X4P-2K8M',
      status: 'offline',
      telemetry_json: '{}',
      created_at: '2026-11-29T09:00:00Z',
    };

    render(
      <DevicesView
        workspace={{
          id: 'ws-default',
          name: 'Default',
          server_id: 'srv-test-0001-0002',
          server_pub_ed25519: 'pub-ed',
          server_pub_x25519: 'pub-x',
          ui_mode: 'pro',
          default_locale: 'it',
          max_pending_devices: 20,
          created_at: '2026-11-29T09:00:00Z',
        }}
        devices={[pendingDevice]}
        groups={[]}
        templates={[]}
        tokens={[]}
        onRefresh={vi.fn().mockResolvedValue(undefined)}
        onNotify={vi.fn()}
      />
    );

    fireEvent.click(screen.getByRole('button', { name: 'Approva e Assegna' }));
    fireEvent.click(screen.getByRole('button', { name: 'Fingerprint SAS' }));

    const sasInput = screen.getByPlaceholderText('XXXX-XXXX');
    fireEvent.change(sasInput, { target: { value: '9X4P-2K8M' } });
    fireEvent.submit(sasInput.closest('form')!);

    await waitFor(() => {
      expect(api.approveDevice).toHaveBeenCalledWith(
        'dev-pend-1',
        expect.objectContaining({
          confirmed_sas: '9X4P-2K8M',
        })
      );
    });
  });
});
