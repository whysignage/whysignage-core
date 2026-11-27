import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { DevicesView } from '../components/DevicesView';
import { api } from '../api';
import type { Device } from '../types';

vi.mock('../api', async () => {
  const actual = await vi.importActual<typeof import('../api')>('../api');
  return {
    ...actual,
    api: {
      ...actual.api,
      getDeviceConfig: vi.fn().mockResolvedValue({
        device_id: 'dev-exit',
        rotation_degrees: 0,
        master_volume: 100,
        bandwidth_kbps: 0,
        screenshot_interval_sec: 300,
        emergency_arrow_direction: '',
      }),
      getDevicePowerSchedule: vi.fn().mockResolvedValue({
        on_hhmm: '08:00',
        off_hhmm: '20:00',
        enabled: false,
      }),
      updateDeviceConfig: vi.fn().mockResolvedValue({}),
      updateDevicePowerSchedule: vi.fn().mockResolvedValue({}),
    },
  };
});

const DEVICES: Device[] = [
  {
    id: 'dev-exit',
    workspace_id: 'ws-1',
    name: 'Corridoio Uscita',
    hostname: 'mac-exit',
    os_type: 'macos',
    resolution: '1920x1080',
    app_version: '2.0.0',
    pairing_status: 'approved',
    pub_ed25519: 'pk-exit',
    status: 'online',
    telemetry_json: '{}',
    location_label: 'Via Roma 1, Milano',
    created_at: '2026-11-27T12:00:00Z',
  },
];

describe('v2.0 Per-display 8-way Emergency Arrow Configuration', () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  it('allows picking any of 8 directions or Nessuna and persists via updateDeviceConfig', async () => {
    const onRefresh = vi.fn().mockResolvedValue(undefined);
    const onNotify = vi.fn();

    render(
      <DevicesView
        workspace={null}
        devices={DEVICES}
        groups={[]}
        templates={[]}
        tokens={[]}
        onRefresh={onRefresh}
        onNotify={onNotify}
      />
    );

    fireEvent.click(screen.getByText('Config Remota'));
    const group = await screen.findByRole('group', { name: 'Direzione freccia emergenza' });
    expect(group.querySelectorAll('button').length).toBe(9);

    fireEvent.click(screen.getByLabelText('Freccia emergenza: Alto-Destra'));
    fireEvent.click(screen.getByText('Salva Config'));

    await waitFor(() => {
      expect(api.updateDeviceConfig).toHaveBeenCalledWith(
        'dev-exit',
        expect.objectContaining({
          emergency_arrow_direction: 'up_right',
        })
      );
    });

    // Reopen and reset back to Nessuna ('')
    fireEvent.click(screen.getByText('Config Remota'));
    await screen.findByRole('group', { name: 'Direzione freccia emergenza' });
    fireEvent.click(screen.getByLabelText('Freccia emergenza: Nessuna'));
    fireEvent.click(screen.getByText('Salva Config'));

    await waitFor(() => {
      expect(api.updateDeviceConfig).toHaveBeenLastCalledWith(
        'dev-exit',
        expect.objectContaining({
          emergency_arrow_direction: '',
        })
      );
    });
  });
});
