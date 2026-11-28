import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { OverridesView } from '../components/OverridesView';
import { PlaylistsView } from '../components/PlaylistsView';
import { DevicesView } from '../components/DevicesView';
import { TriggersIntegrationsView } from '../components/TriggersIntegrationsView';
import { api } from '../api';
import type { Device, MediaAsset, Playlist, Template, TemplateSchedule, ZoneOverride } from '../types';

vi.mock('../api', async () => {
  const actual = await vi.importActual<typeof import('../api')>('../api');
  return {
    ...actual,
    api: {
      ...actual.api,
      createOverride: vi.fn().mockResolvedValue({ id: 'ov-new' }),
      updateOverride: vi.fn().mockResolvedValue({ id: 'ov-1' }),
      createTemplateSchedule: vi.fn().mockResolvedValue({ id: 'ts-new' }),
      updateTemplateSchedule: vi.fn().mockResolvedValue({ id: 'ts-1' }),
      createPlaylist: vi.fn().mockResolvedValue({ id: 'pl-new' }),
      getDeviceConfig: vi.fn().mockResolvedValue({
        device_id: 'dev-tz',
        rotation_degrees: 0,
        master_volume: 100,
        bandwidth_kbps: 0,
        screenshot_interval_sec: 300,
      }),
      getDevicePowerSchedule: vi.fn().mockResolvedValue({
        on_hhmm: '08:00',
        off_hhmm: '20:00',
        days: [1, 2, 3, 4, 5],
        time_mode: 'local',
        default_input: 'HDMI1',
        enabled: true,
      }),
      updateDeviceConfig: vi.fn().mockResolvedValue({}),
      updateDevicePowerSchedule: vi.fn().mockResolvedValue({}),
      listTriggers: vi.fn().mockResolvedValue([]),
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
      updateBandwidthPolicy: vi.fn().mockResolvedValue({}),
    },
  };
});

describe('v2.5 Schedule Timezone Mode (UTC vs Display Local) & Unfinished Spec Controls', () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  it('OverridesView creates & updates ZoneOverride and TemplateSchedule with time_mode local/utc', async () => {
    const onRefresh = vi.fn().mockResolvedValue(undefined);
    const onNotify = vi.fn();
    const templates: Template[] = [
      {
        id: 'tpl-1',
        workspace_id: 'ws-1',
        name: 'Menu Mattina',
        width: 1920,
        height: 1080,
        zones: [],
        created_at: '',
        updated_at: '',
      },
    ];
    const overrides: ZoneOverride[] = [
      {
        id: 'ov-1',
        workspace_id: 'ws-1',
        name: 'Slot Pranzo',
        zone_id: 'zone-1',
        target_device_ids: [],
        media_type: 'web',
        url: 'https://example.org',
        start_time_utc: '',
        end_time_utc: '',
        recurrence_rule: 'daily',
        daily_start_hhmm: '12:00',
        daily_end_hhmm: '14:00',
        time_mode: 'local',
        priority: 3,
        enabled: true,
        created_at: '',
      },
    ];
    const templateSchedules: TemplateSchedule[] = [
      {
        id: 'ts-1',
        name: 'Mattina Locale',
        template_id: 'tpl-1',
        target_device_ids: [],
        start_hhmm: '08:00',
        end_hhmm: '12:00',
        time_mode: 'utc',
        priority: 5,
        enabled: true,
      },
    ];

    render(
      <OverridesView
        overrides={overrides}
        media={[]}
        templates={templates}
        devices={[]}
        templateSchedules={templateSchedules}
        onRefresh={onRefresh}
        onNotify={onNotify}
      />
    );

    expect(screen.getByText('Locale Display')).toBeInTheDocument();
    expect(screen.getByText('UTC')).toBeInTheDocument();

    // Create override with local timezone
    fireEvent.change(screen.getByPlaceholderText('Nome (es. Promo Pranzo 12:00)'), {
      target: { value: 'Promo Locale' },
    });
    fireEvent.change(screen.getByLabelText('Fuso orario override'), {
      target: { value: 'local' },
    });
    expect(screen.getByText('Inizio (HH:MM Locale)')).toBeInTheDocument();
    fireEvent.click(screen.getByText('Salva Override'));

    await waitFor(() => {
      expect(api.createOverride).toHaveBeenCalledWith(
        expect.objectContaining({
          name: 'Promo Locale',
          time_mode: 'local',
        })
      );
    });

    // Edit existing TemplateSchedule to switch time_mode -> local
    fireEvent.click(screen.getByLabelText('Modifica fascia Mattina Locale'));
    fireEvent.change(screen.getByLabelText('Fuso Orario Fascia Template'), {
      target: { value: 'local' },
    });
    fireEvent.click(screen.getByText('Salva Modifiche'));

    await waitFor(() => {
      expect(api.updateTemplateSchedule).toHaveBeenCalledWith(
        'ts-1',
        expect.objectContaining({
          time_mode: 'local',
        })
      );
    });
  });

  it('PlaylistsView persists item schedule_rule with time_mode local', async () => {
    const onRefresh = vi.fn().mockResolvedValue(undefined);
    const onNotify = vi.fn();
    const media: MediaAsset[] = [
      {
        id: 'm-1',
        workspace_id: 'ws-1',
        filename: 'promo.png',
        mime_type: 'image/png',
        size_bytes: 1024,
        duration_ms: 10000,
        sha256_hash: 'abc',
        created_at: '',
      },
    ];

    render(
      <PlaylistsView
        playlists={[] as Playlist[]}
        media={media}
        onRefresh={onRefresh}
        onNotify={onNotify}
      />
    );

    fireEvent.change(screen.getByPlaceholderText('es. Promo Ingresso Sync'), {
      target: { value: 'Playlist Fuso Locale' },
    });
    fireEvent.change(screen.getByLabelText('Fuso orario rapido dayparting'), {
      target: { value: 'local' },
    });
    fireEvent.click(screen.getByLabelText('Aggiungi media promo.png'));

    const daypartBtn = await screen.findByLabelText('Programmazione elemento 1');
    fireEvent.click(daypartBtn);
    expect(screen.getByLabelText('Fuso orario elemento 1')).toHaveValue('local');

    fireEvent.change(screen.getByLabelText('Ora inizio elemento 1'), {
      target: { value: '09:00' },
    });
    fireEvent.change(screen.getByLabelText('Ora fine elemento 1'), {
      target: { value: '18:00' },
    });
    fireEvent.click(screen.getByText('Salva Playlist'));

    await waitFor(() => {
      expect(api.createPlaylist).toHaveBeenCalledWith(
        expect.objectContaining({
          name: 'Playlist Fuso Locale',
          items: expect.arrayContaining([
            expect.objectContaining({
              schedule_rule: expect.objectContaining({
                start_hhmm: '09:00',
                end_hhmm: '18:00',
                time_mode: 'local',
              }),
            }),
          ]),
        })
      );
    });
  });

  it('DevicesView displays timezone telemetry badge and saves PowerSchedule time_mode + days', async () => {
    const devices: Device[] = [
      {
        id: 'dev-tz',
        workspace_id: 'ws-1',
        name: 'Kiosk NYC',
        hostname: 'nyc-1',
        os_type: 'macos',
        resolution: '1920x1080',
        app_version: '2.5.0',
        pairing_status: 'approved',
        pub_ed25519: 'pk',
        status: 'online',
        telemetry_json: JSON.stringify({ timezone_name: 'EST', utc_offset_min: -300 }),
        created_at: '',
      },
    ];

    render(
      <DevicesView
        workspace={null}
        devices={devices}
        groups={[]}
        templates={[]}
        tokens={[]}
        onRefresh={vi.fn().mockResolvedValue(undefined)}
        onNotify={vi.fn()}
      />
    );

    expect(screen.getByText('EST (UTC-5)')).toBeInTheDocument();
    fireEvent.click(screen.getByText('Config Remota'));
    const tzSelect = await screen.findByLabelText('Fuso Orario Power Schedule');
    fireEvent.change(tzSelect, { target: { value: 'utc' } });
    fireEvent.click(screen.getByLabelText('Power giorno Dom'));
    fireEvent.click(screen.getByText('Salva Config'));

    await waitFor(() => {
      expect(api.updateDevicePowerSchedule).toHaveBeenCalledWith(
        'dev-tz',
        expect.objectContaining({
          time_mode: 'utc',
          days: expect.arrayContaining([0]),
        })
      );
    });
  });

  it('TriggersIntegrationsView saves BandwidthPolicy time_mode local', async () => {
    render(<TriggersIntegrationsView />);
    const sel = await screen.findByLabelText('Fuso orario bandwidth policy');
    fireEvent.change(sel, { target: { value: 'local' } });
    fireEvent.click(screen.getByText('Salva Bandwidth Policy'));

    await waitFor(() => {
      expect(api.updateBandwidthPolicy).toHaveBeenCalledWith(
        expect.objectContaining({
          time_mode: 'local',
        })
      );
    });
  });
});
