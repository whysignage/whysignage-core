import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { AnalyticsOtaView } from '../components/AnalyticsOtaView';
import { GovernanceView } from '../components/GovernanceView';
import { api } from '../api';

vi.mock('../api', async () => {
  const actual = await vi.importActual<typeof import('../api')>('../api');
  return {
    ...actual,
    api: {
      ...actual.api,
      getSmtpConfig: vi.fn().mockResolvedValue({
        workspace_id: 'ws-1',
        host: 'smtp.azienda.it',
        port: '587',
        username: 'alerts',
        password_set: true,
        from_addr: 'alerts@azienda.it',
        to_addrs: 'ops@azienda.it',
        enabled: true,
      }),
      updateSmtpConfig: vi.fn().mockResolvedValue({
        workspace_id: 'ws-1',
        host: 'smtp.nuovo.it',
        port: '465',
        username: 'alerts',
        password_set: true,
        from_addr: 'alerts@azienda.it',
        to_addrs: 'ops@azienda.it',
        enabled: true,
      }),
      testSmtpConfig: vi.fn().mockResolvedValue({
        status: 'sent',
        to: 'ops@azienda.it',
        host: 'smtp.nuovo.it',
        port: '465',
      }),
    },
  };
});

describe('v2.18 SMTP Email Notifications & 2D Spatial Touch Heatmap', () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  it('saves and tests workspace SMTP config in GovernanceView', async () => {
    const onRefresh = vi.fn().mockResolvedValue(undefined);
    const onNotify = vi.fn();

    render(
      <GovernanceView
        roles={[]}
        users={[]}
        approvals={[]}
        webhooks={[]}
        onRefresh={onRefresh}
        onNotify={onNotify}
      />
    );

    await waitFor(() => {
      expect(api.getSmtpConfig).toHaveBeenCalled();
    });

    const hostInput = await screen.findByLabelText('Host SMTP');
    fireEvent.change(hostInput, { target: { value: 'smtp.nuovo.it' } });
    fireEvent.change(screen.getByLabelText('Porta SMTP'), { target: { value: '465' } });
    fireEvent.click(screen.getByRole('button', { name: /Salva SMTP/i }));

    await waitFor(() => {
      expect(api.updateSmtpConfig).toHaveBeenCalledWith(
        expect.objectContaining({
          host: 'smtp.nuovo.it',
          port: '465',
          enabled: true,
        })
      );
    });

    fireEvent.click(screen.getByRole('button', { name: /Prova SMTP/i }));
    await waitFor(() => {
      expect(api.testSmtpConfig).toHaveBeenCalled();
    });
  });

  it('renders 8x6 2D spatial heatmap grid in AnalyticsOtaView when coordinates are present', () => {
    const cells = Array.from({ length: 6 }, () => Array.from({ length: 8 }, () => 0));
    cells[0][0] = 4;
    cells[3][5] = 2;

    render(
      <AnalyticsOtaView
        popRecords={[]}
        interactions={{
          total_events: 6,
          avg_session_ms: 14000,
          by_zone: { main: 6 },
          by_deeplink: {},
          heatmap_grid: {
            cols: 8,
            rows: 6,
            max: 4,
            spatial_points: 6,
            cells,
          },
        }}
        otaReleases={[]}
        onRefresh={vi.fn().mockResolvedValue(undefined)}
        onNotify={vi.fn()}
      />
    );

    expect(screen.getByTestId('touch-spatial-heatmap')).toBeTruthy();
    expect(screen.getByText(/6 tocchi/i)).toBeTruthy();
  });
});
