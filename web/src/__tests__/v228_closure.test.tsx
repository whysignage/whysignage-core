import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { api, setStoredToken } from '../api';
import { App } from '../App';
import { AssignmentConfirmModal } from '../components/AssignmentConfirmModal';
import { AuthView } from '../components/AuthView';
import { DevicesView } from '../components/DevicesView';
import { LiveScreenModal } from '../components/LiveScreenModal';
import { I18nProvider } from '../i18n';

vi.mock('react-konva', () => ({
  Stage: ({ children }: { children?: React.ReactNode }) => (
    <div data-testid="konva-stage">{children}</div>
  ),
  Layer: ({ children }: { children?: React.ReactNode }) => <div>{children}</div>,
  Rect: () => null,
  Group: ({ children }: { children?: React.ReactNode }) => <div>{children}</div>,
  Line: () => null,
  Circle: () => null,
  Text: ({ text }: { text: string }) => <span>{text}</span>,
}));

vi.mock('../api', async () => {
  const actual = await vi.importActual<typeof import('../api')>('../api');
  return {
    ...actual,
    api: {
      ...actual.api,
      bulkDevices: vi.fn().mockResolvedValue({
        action: 'reload_manifest',
        updated: ['dev-1'],
        skipped_locked: [],
        dispatched_ws: 1,
      }),
      getDeviceConfig: vi.fn().mockResolvedValue({
        device_id: 'dev-1',
        rotation_degrees: 0,
        master_volume: 100,
        bandwidth_kbps: 0,
        screenshot_interval_sec: 300,
        resolution: '1920x1080',
        edge_cache_url: 'http://192.168.1.10:8095',
        edge_cache_token: 'old-tok',
      }),
      listDeviceOutputs: vi.fn().mockResolvedValue([]),
      getDevicePowerSchedule: vi.fn().mockResolvedValue({
        on_hhmm: '08:00',
        off_hhmm: '20:00',
        days: [1, 2, 3, 4, 5],
        time_mode: 'local',
        default_input: 'HDMI1',
        enabled: false,
      }),
      updateDeviceConfig: vi.fn().mockResolvedValue({}),
      updateDevicePowerSchedule: vi.fn().mockResolvedValue({}),
      getDeviceLogs: vi.fn().mockResolvedValue({ entries: [] }),
      openDevicePTY: vi.fn().mockResolvedValue({ session_id: 'pty-1' }),
      resizeDevicePTY: vi.fn().mockResolvedValue({ ok: true }),
      closeDevicePTY: vi.fn().mockResolvedValue({ ok: true }),
      pollDevicePTY: vi.fn().mockResolvedValue({ output: '', open: true }),
      getLiveStreamStatus: vi.fn().mockResolvedValue({
        active: true,
        session: {
          stream_id: 'str-1',
          device_id: 'dev-1',
          fps: 3,
          max_duration_sec: 120,
          quality: 'medium',
          started_at: '2026-11-29T12:00:00Z',
        },
      }),
      stopLiveStream: vi.fn().mockResolvedValue({}),
      getPublicBranding: vi.fn().mockResolvedValue({
        workspace_id: 'ws-1',
        brand_name: 'Acme Signage',
        primary_color: '#10b981',
        hide_powered_by: false,
      }),
      listPublicSsoProviders: vi.fn().mockResolvedValue([]),
      refreshBrowserReadSession: vi.fn().mockResolvedValue(undefined),

      authStatus: vi.fn().mockResolvedValue({ needs_setup: false }),
      authMe: vi.fn().mockResolvedValue({
        user: {
          id: 'usr-1',
          workspace_id: 'ws-1',
          email: 'admin@acme.test',
          name: 'Admin',
          role: 'super_admin',
          locale: 'it',
        },
        permissions: ['*'],
      }),
      getWorkspace: vi.fn().mockResolvedValue({
        id: 'ws-1',
        name: 'Acme',
        server_id: 'srv-1',
        ui_mode: 'pro',
      }),
      listDevices: vi.fn().mockResolvedValue([]),
      listGroups: vi.fn().mockResolvedValue([]),
      listTemplates: vi.fn().mockResolvedValue([]),
      listPlaylists: vi.fn().mockResolvedValue([]),
      listMedia: vi.fn().mockResolvedValue([]),
      listOverrides: vi.fn().mockResolvedValue([]),
      listAuditLogs: vi.fn().mockResolvedValue([]),
      listEnrollmentTokens: vi.fn().mockResolvedValue([]),
      listAllPermissions: vi.fn().mockResolvedValue(['*']),
      listRoles: vi.fn().mockResolvedValue([]),
      listUsers: vi.fn().mockResolvedValue([]),
      listApprovals: vi.fn().mockResolvedValue([]),
      listWebhooks: vi.fn().mockResolvedValue([]),
      getFleetMap: vi.fn().mockResolvedValue({ type: 'FeatureCollection', features: [] }),
      searchPluginStore: vi.fn().mockResolvedValue([]),
      listInstalledPlugins: vi.fn().mockResolvedValue([]),
      listProofOfPlay: vi.fn().mockResolvedValue([]),
      getInteractionAnalytics: vi.fn().mockResolvedValue(null),
      listOTAReleases: vi.fn().mockResolvedValue([]),
      listDataBoundSources: vi.fn().mockResolvedValue([]),
      listWayfinderBuildings: vi.fn().mockResolvedValue([]),
      listTemplateSchedules: vi.fn().mockResolvedValue([]),
    },
  };
});

describe('v2.28 Web Console closure', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    localStorage.clear();
    setStoredToken(null);
  });

  it('DevicesView disables empty bulk targets, runs Bulk Reload, submits edge_cache_token, and resizes/closes PTY on switch', async () => {
    const devices = [
      {
        id: 'dev-1',
        workspace_id: 'ws-1',
        name: 'Display Uno',
        hostname: 'disp-1',
        os_type: 'linux',
        resolution: '1920x1080',
        app_version: '2.28.0',
        pairing_status: 'approved' as const,
        pub_ed25519: '',
        status: 'online' as const,
        telemetry_json: '{}',
        created_at: '2026-11-29T12:00:00Z',
        tags: [],
      },
      {
        id: 'dev-2',
        workspace_id: 'ws-1',
        name: 'Display Due',
        hostname: 'disp-2',
        os_type: 'linux',
        resolution: '1920x1080',
        app_version: '2.28.0',
        pairing_status: 'approved' as const,
        pub_ed25519: '',
        status: 'online' as const,
        telemetry_json: '{}',
        created_at: '2026-11-29T12:00:00Z',
        tags: [],
      },
    ];
    render(
      <I18nProvider initialLocale="it">
        <DevicesView
          workspace={{
            id: 'ws-1',
            name: 'WS',
            server_id: 'srv-1',
            ui_mode: 'pro',
            default_locale: 'it',
            server_pub_ed25519: '',
            server_pub_x25519: '',
            max_pending_devices: 20,
            created_at: '2026-11-29T12:00:00Z',
          }}
          devices={devices}
          groups={[
            {
              id: 'grp-1',
              workspace_id: 'ws-1',
              name: 'Lobby',
              description: '',
              created_at: '2026-11-29T12:00:00Z',
            },
          ]}
          templates={[]}
          tokens={[]}
          onRefresh={vi.fn().mockResolvedValue(undefined)}
          onNotify={vi.fn()}
        />
      </I18nProvider>
    );

    fireEvent.click(screen.getByRole('button', { name: 'Seleziona tutti' }));
    expect(screen.getByRole('button', { name: 'Assegna Template Bulk' })).toBeDisabled();
    expect(screen.getByRole('button', { name: 'Assegna Gruppo Bulk' })).toBeDisabled();

    fireEvent.click(screen.getByRole('button', { name: /Bulk Reload/i }));
    await waitFor(() =>
      expect(api.bulkDevices).toHaveBeenCalledWith({
        device_ids: ['dev-1', 'dev-2'],
        action: 'reload_manifest',
      })
    );

    fireEvent.click(screen.getAllByText('Config Remota')[0]);
    await waitFor(() => expect(screen.getByLabelText('LAN Edge Cache Token')).toBeInTheDocument());
    fireEvent.change(screen.getByLabelText('LAN Edge Cache Token'), {
      target: { value: 'edge-secret-228' },
    });
    fireEvent.click(screen.getByText('Salva Config'));
    await waitFor(() =>
      expect(api.updateDeviceConfig).toHaveBeenCalledWith(
        'dev-1',
        expect.objectContaining({
          edge_cache_url: 'http://192.168.1.10:8095',
          edge_cache_token: 'edge-secret-228',
        })
      )
    );

    fireEvent.click(screen.getByLabelText('Terminale e Log Display Uno'));
    fireEvent.click(screen.getByRole('button', { name: /Apri PTY Interattivo/i }));
    await waitFor(() => expect(api.openDevicePTY).toHaveBeenCalledWith('dev-1', { rows: 24, cols: 80 }));
    await waitFor(() => expect(screen.getByRole('button', { name: '120×36' })).toBeInTheDocument());
    fireEvent.click(screen.getByRole('button', { name: '120×36' }));
    await waitFor(() => expect(api.resizeDevicePTY).toHaveBeenCalledWith('dev-1', 'pty-1', 36, 120));

    fireEvent.click(screen.getByLabelText('Terminale e Log Display Due'));
    await waitFor(() => expect(api.closeDevicePTY).toHaveBeenCalledWith('dev-1', 'pty-1'));
  });

  it('LiveScreenModal hydrates active stream status and stops once on close', async () => {
    const onClose = vi.fn();
    const { unmount } = render(
      <I18nProvider initialLocale="it">
        <LiveScreenModal
          deviceId="dev-1"
          deviceName="Display Uno"
          onClose={onClose}
          onNotify={vi.fn()}
        />
      </I18nProvider>
    );

    await waitFor(() => expect(api.getLiveStreamStatus).toHaveBeenCalledWith('dev-1'));
    await waitFor(() => expect(screen.getByRole('button', { name: /Ferma Streaming/i })).toBeInTheDocument());

    fireEvent.click(screen.getByLabelText('Chiudi Streaming Live'));
    await waitFor(() => expect(onClose).toHaveBeenCalled());
    unmount();
    expect(api.stopLiveStream).toHaveBeenCalledTimes(1);
  });

  it('AssignmentConfirmModal allows confirming tag-expression publish without explicit devices', () => {
    const onConfirm = vi.fn();
    render(
      <I18nProvider initialLocale="en">
        <AssignmentConfirmModal
          open={true}
          title="Confirm Publish"
          targetSummary="Tag publish"
          devices={[]}
          targetTagExpr="location:milano"
          onConfirm={onConfirm}
          onCancel={vi.fn()}
        />
      </I18nProvider>
    );
    const btn = screen.getByRole('button', { name: 'Confirm Assignment' });
    expect(btn).not.toBeDisabled();
    fireEvent.click(btn);
    expect(onConfirm).toHaveBeenCalledTimes(1);
  });

  it('AuthView language switcher changes locale and App applies custom --ws-accent and hide_powered_by', async () => {
    const { unmount } = render(
      <I18nProvider initialLocale="it">
        <AuthView needsSetup={false} onAuthenticated={vi.fn()} />
      </I18nProvider>
    );
    fireEvent.change(screen.getByLabelText('Lingua'), { target: { value: 'es' } });
    expect(screen.getByText('Acceder al panel')).toBeInTheDocument();
    unmount();

    setStoredToken('tok-valid');
    const { container } = render(<App />);
    await waitFor(() => expect(screen.getByText('Powered by WhySignage')).toBeInTheDocument());
    const rootDiv = container.querySelector('[style*="--ws-accent"]');
    expect(rootDiv).toBeTruthy();
  });
});
