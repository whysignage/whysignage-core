import { render, screen, fireEvent, waitFor } from '@testing-library/react';
import { vi, describe, it, expect, beforeEach } from 'vitest';
import { DevicesView } from '../components/DevicesView';
import { GovernanceView } from '../components/GovernanceView';
import { LiveScreenModal } from '../components/LiveScreenModal';
import { I18nProvider } from '../i18n';
import { api } from '../api';

vi.mock('../api', async () => {
  const actual = await vi.importActual<typeof import('../api')>('../api');
  return {
    ...actual,
    api: {
      ...actual.api,
      getScreenshot: vi.fn().mockResolvedValue({
        device_id: 'dev-1',
        image_b64: 'iVBORw0KGgoAAAANSUhEUg==',
        captured_at: '2026-11-26T16:00:00Z',
      }),
      requestScreenshot: vi.fn().mockResolvedValue({ device_id: 'dev-1', dispatched_ws: true }),
      getDeviceConfig: vi.fn().mockResolvedValue({
        device_id: 'dev-1',
        rotation_degrees: 0,
        master_volume: 100,
        bandwidth_kbps: 0,
        screenshot_interval_sec: 300,
      }),
      updateDeviceConfig: vi.fn().mockResolvedValue({
        device_id: 'dev-1',
        rotation_degrees: 0,
        master_volume: 100,
        bandwidth_kbps: 0,
        screenshot_interval_sec: 60,
      }),
      getDevicePowerSchedule: vi.fn().mockResolvedValue({
        on_hhmm: '08:00',
        off_hhmm: '20:00',
        enabled: true,
      }),
      updateDevicePowerSchedule: vi.fn().mockResolvedValue({}),
      startLiveStream: vi.fn().mockResolvedValue({
        dispatched_ws: true,
        session: {
          stream_id: 'str-1',
          device_id: 'dev-1',
          workspace_id: 'ws-1',
          started_by_user_id: 'u-1',
          fps: 2,
          quality: 'medium',
          started_at: '2026-11-26T16:00:00Z',
          expires_at: '2026-11-26T16:02:00Z',
          frames_relayed: 0,
        },
      }),
      stopLiveStream: vi.fn().mockResolvedValue({ stopped: true, dispatched_ws: true }),
      updateRole: vi.fn().mockResolvedValue({}),
    },
  };
});

const sampleDevice = {
  id: 'dev-1',
  workspace_id: 'ws-1',
  name: 'Reception Totem',
  hostname: 'totem-1',
  os_type: 'linux',
  resolution: '1920x1080',
  app_version: '1.3.0',
  pairing_status: 'approved' as const,
  pub_ed25519: '',
  status: 'online',
  telemetry_json: '{}',
  created_at: '2026-11-26T16:00:00Z',
};

describe('v1.3 RBAC preview, periodic interval, live screen streaming & role editor', () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  it('hides screen preview and live stream controls when user lacks RBAC permissions', () => {
    render(
      <DevicesView
        workspace={null}
        devices={[sampleDevice]}
        groups={[]}
        templates={[]}
        tokens={[]}
        canPreview={false}
        canStream={false}
        onRefresh={vi.fn().mockResolvedValue(undefined)}
        onNotify={vi.fn()}
      />
    );

    expect(screen.queryByText('Streaming Live')).toBeNull();
    expect(screen.queryByText('Aggiorna Anteprima')).toBeNull();
  });

  it('updates periodic preview interval and opens LiveScreenModal when authorized', async () => {
    render(
      <DevicesView
        workspace={null}
        devices={[sampleDevice]}
        groups={[]}
        templates={[]}
        tokens={[]}
        canPreview={true}
        canStream={true}
        onRefresh={vi.fn().mockResolvedValue(undefined)}
        onNotify={vi.fn()}
      />
    );

    fireEvent.click(screen.getByText('Config Remota'));
    await waitFor(() => expect(screen.getByLabelText('Frequenza Anteprima')).toBeTruthy());
    fireEvent.change(screen.getByLabelText('Frequenza Anteprima'), { target: { value: '60' } });
    fireEvent.click(screen.getByText('Salva Config'));
    await waitFor(() =>
      expect(api.updateDeviceConfig).toHaveBeenCalledWith(
        'dev-1',
        expect.objectContaining({ screenshot_interval_sec: 60 })
      )
    );

    fireEvent.click(screen.getByText('Streaming Live'));
    expect(screen.getByText(/Streaming Live Schermo/)).toBeTruthy();
  });

  it('toggles devices.preview and devices.stream permissions on a role in GovernanceView', async () => {
    render(
      <I18nProvider initialLocale="it">
        <GovernanceView
          roles={[
            {
              id: 'role-editor',
              workspace_id: 'ws-1',
              name: 'Editor',
              slug: 'editor',
              is_system: true,
              permissions: ['devices.read', 'media.read'],
              created_at: '2026-11-26T16:00:00Z',
            },
          ]}
          allPermissions={['devices.read', 'devices.preview', 'devices.stream', 'media.read']}
          users={[]}
          approvals={[]}
          webhooks={[]}
          onRefresh={vi.fn().mockResolvedValue(undefined)}
          onNotify={vi.fn()}
        />
      </I18nProvider>
    );

    fireEvent.click(screen.getByLabelText('editor:devices.stream'));
    await waitFor(() =>
      expect(api.updateRole).toHaveBeenCalledWith('role-editor', {
        name: 'Editor',
        permissions: ['devices.read', 'media.read', 'devices.stream'],
      })
    );
  });

  it('starts/stops live stream and displays incoming real-time frame in LiveScreenModal', async () => {
    render(
      <LiveScreenModal
        deviceId="dev-1"
        deviceName="Reception Totem"
        liveFrame={{
          device_id: 'dev-1',
          stream_id: 'str-1',
          seq: 7,
          mime_type: 'image/png',
          frame_b64: 'iVBORw0KGgoAAAANSUhEUg==',
        }}
        onClose={vi.fn()}
        onNotify={vi.fn()}
      />
    );

    expect(screen.getByAltText('Live stream Reception Totem')).toBeTruthy();
    fireEvent.click(screen.getByText('Avvia Streaming'));
    await waitFor(() => expect(api.startLiveStream).toHaveBeenCalledWith('dev-1', { fps: 2, max_duration_sec: 120, quality: 'medium' }));
    await waitFor(() => expect(screen.getByText('Ferma Streaming')).toBeTruthy());
    fireEvent.click(screen.getByText('Ferma Streaming'));
    await waitFor(() => expect(api.stopLiveStream).toHaveBeenCalledWith('dev-1'));
  });
});
