import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { api } from '../api';
import { AuthDashboardsView } from '../components/AuthDashboardsView';
import { DevicesView } from '../components/DevicesView';
import { DoohCampaignsView } from '../components/DoohCampaignsView';
import { MediaView } from '../components/MediaView';
import type { Device, MediaAsset, Playlist, Template, Workspace } from '../types';

vi.mock('../api', async () => {
  const actual = await vi.importActual<typeof import('../api')>('../api');
  return {
    ...actual,
    api: {
      ...actual.api,
      listArchivedMedia: vi.fn().mockResolvedValue([]),
      triggerTranscode: vi.fn().mockResolvedValue({
        id: 'tcj-1',
        workspace_id: 'ws-1',
        media_id: 'med-vid',
        target_profile: '4k_h265',
        status: 'completed',
        progress_pct: 100,
        created_at: '2026-11-29T10:00:00Z',
        updated_at: '2026-11-29T10:00:01Z',
      }),
      getDeviceConfig: vi.fn().mockResolvedValue({
        device_id: 'dev-1',
        rotation_degrees: 0,
        master_volume: 100,
        bandwidth_kbps: 0,
        screenshot_interval_sec: 300,
        fullscreen: false,
        always_on_top: false,
        kiosk_mode: false,
        force_template_resolution: false,
        display_fit: 'contain',
        letterbox_color: '#000000',
      }),
      getDevicePowerSchedule: vi.fn().mockResolvedValue({
        on_hhmm: '08:00',
        off_hhmm: '20:00',
        days: [1, 2, 3, 4, 5],
        time_mode: 'local',
        default_input: 'HDMI1',
        enabled: false,
      }),
      listDeviceOutputs: vi.fn().mockResolvedValue([]),
      upsertDeviceOutput: vi.fn().mockResolvedValue({
        id: 'out-1',
        workspace_id: 'ws-1',
        device_id: 'dev-1',
        output_port: 'HDMI-2',
        name: 'Wall-Right',
        template_id: 'tpl-1',
        resolution: '1920x1080',
        orientation: 'landscape',
        x_offset: 1920,
        y_offset: 0,
        mode: 'extended_videowall',
        enabled: true,
        created_at: '2026-11-29T10:00:00Z',
        updated_at: '2026-11-29T10:00:00Z',
      }),
      execDeviceShell: vi.fn().mockResolvedValue({
        request_id: 'req-1',
        device_id: 'dev-1',
        exit_code: 0,
        stdout: 'load average: 0.12',
        stderr: '',
        duration_ms: 8,
      }),
      getDeviceLogs: vi.fn().mockResolvedValue({
        device_id: 'dev-1',
        subscribed: true,
        entries: [
          {
            timestamp: '2026-11-29T10:00:00Z',
            level: 'INFO',
            source: 'player',
            message: 'manifest loaded ok',
          },
        ],
      }),
      downloadSupportBundle: vi.fn().mockResolvedValue(new Blob(['PK'], { type: 'application/zip' })),
      generateApplianceInit: vi.fn().mockResolvedValue({
        filename: 'whysignage-init.json',
        enrollment_token: 'tok-usb-1',
        envelope: {
          payload_json: '{"server_url":"http://127.0.0.1:8090"}',
          signature_b64: 'sig1234567890abcdef',
          server_pub_ed25519_b64: 'pub1234',
        },
      }),
      listAuthWebSources: vi.fn().mockResolvedValue([
        {
          id: 'aws-1',
          workspace_id: 'ws-1',
          name: 'Grafana KPI',
          target_url: 'https://grafana.internal/d/1',
          auth_type: 'bearer',
          has_secret: true,
          refresh_interval_s: 120,
          mode: 'snapshot',
          viewport_width: 1920,
          viewport_height: 1080,
          enabled: true,
          created_at: '2026-11-29T10:00:00Z',
          updated_at: '2026-11-29T10:00:00Z',
        },
      ]),
      createAuthWebSource: vi.fn().mockResolvedValue({
        id: 'aws-2',
        workspace_id: 'ws-1',
        name: 'ERP Report',
        target_url: 'https://erp.internal/kpi',
        auth_type: 'bearer',
        has_secret: true,
        refresh_interval_s: 300,
        mode: 'snapshot',
        viewport_width: 1920,
        viewport_height: 1080,
        enabled: true,
        created_at: '2026-11-29T10:00:00Z',
        updated_at: '2026-11-29T10:00:00Z',
      }),
      syncAuthWebSource: vi.fn().mockResolvedValue({
        id: 'med-snap',
        workspace_id: 'ws-1',
        filename: 'grafana.png',
        mime_type: 'image/png',
        size_bytes: 1234,
        duration_ms: 10000,
        sha256_hash: 'deadbeef',
        created_at: '2026-11-29T10:00:00Z',
      }),
      listDoohCampaigns: vi.fn().mockResolvedValue([
        {
          id: 'camp-1',
          workspace_id: 'ws-1',
          name: 'Cola Summer',
          advertiser_id: 'adv-cola',
          advertiser_name: 'Cola Inc',
          category: 'beverage',
          share_percent: 40,
          media_ids: ['med-vid'],
          slot_duration_ms: 10000,
          enabled: true,
          created_at: '2026-11-29T10:00:00Z',
          updated_at: '2026-11-29T10:00:00Z',
        },
      ]),
      createDoohCampaign: vi.fn().mockResolvedValue({
        id: 'camp-2',
        workspace_id: 'ws-1',
        name: 'Coffee Winter',
        advertiser_id: 'adv-coffee',
        category: 'beverage',
        share_percent: 30,
        media_ids: [],
        slot_duration_ms: 10000,
        enabled: true,
        created_at: '2026-11-29T10:00:00Z',
        updated_at: '2026-11-29T10:00:00Z',
      }),
      compileDoohLoop: vi.fn().mockResolvedValue({
        items: [{ id: 's1', media_id: 'med-vid', duration_ms: 10000 }],
        report: {
          total_slots: 20,
          editorial_slots: 12,
          unfilled_backfill_slots: 0,
          adjacency_violations: 0,
          campaigns: [
            {
              campaign_id: 'camp-1',
              campaign_name: 'Cola Summer',
              advertiser_id: 'adv-cola',
              target_percent: 40,
              allocated_slots: 8,
              actual_percent: 40,
            },
          ],
        },
      }),
      getDoohReports: vi.fn().mockResolvedValue({
        total_impressions: 42,
        total_played_ms: 420000,
        campaigns: [
          {
            campaign_id: 'camp-1',
            campaign_name: 'Cola Summer',
            advertiser_id: 'adv-cola',
            category: 'beverage',
            share_percent: 40,
            impressions: 42,
            total_played_ms: 420000,
            devices_reached: 3,
            avg_duration_sec: 10,
          },
        ],
      }),
      listDoohBackfill: vi.fn().mockResolvedValue([
        {
          id: 'bf-1',
          workspace_id: 'ws-1',
          name: 'Hivestack VAST',
          protocol: 'vast',
          endpoint_url: 'https://ssp.example.com/vast',
          min_cpm: 3.0,
          timeout_ms: 4000,
          enabled: true,
          created_at: '2026-11-29T10:00:00Z',
          updated_at: '2026-11-29T10:00:00Z',
        },
      ]),
      fetchDoohBackfill: vi.fn().mockResolvedValue({
        asset: { id: 'med-bf', filename: 'dooh-bf-1.mp4' },
      }),
    },
  };
});

const workspace: Workspace = {
  id: 'ws-1',
  name: 'HQ',
  server_id: 'srv-1',
  ui_mode: 'pro',
  default_locale: 'it',
  server_pub_ed25519: 'pub-ed',
  server_pub_x25519: 'pub-x',
  max_pending_devices: 20,
  created_at: '2026-11-29T00:00:00Z',
};

const device: Device = {
  id: 'dev-1',
  workspace_id: 'ws-1',
  name: 'Totem Lobby',
  hostname: 'totem-01',
  os_type: 'linux',
  resolution: '1920x1080',
  app_version: '2.23.0',
  pairing_status: 'approved',
  pub_ed25519: 'dev-pub-1',
  status: 'online',
  telemetry_json: '{"supports_hevc":true,"app_version":"2.23.0"}',
  created_at: '2026-11-29T00:00:00Z',
};

const templates: Template[] = [
  {
    id: 'tpl-1',
    workspace_id: 'ws-1',
    name: 'FullHD Layout',
    width: 1920,
    height: 1080,
    zones: [],
    created_at: '2026-11-29T00:00:00Z',
    updated_at: '2026-11-29T00:00:00Z',
  },
];

const videoAsset: MediaAsset = {
  id: 'med-vid',
  workspace_id: 'ws-1',
  filename: 'promo.mp4',
  mime_type: 'video/mp4',
  size_bytes: 2048,
  duration_ms: 15000,
  sha256_hash: 'abc123',
  variants: [
    {
      profile: '1080p_h264',
      mime_type: 'video/mp4',
      sha256_hash: 'def456',
      size_bytes: 1024,
    },
  ],
  created_at: '2026-11-29T00:00:00Z',
};

const playlists: Playlist[] = [
  {
    id: 'pl-1',
    workspace_id: 'ws-1',
    name: 'Editorial Loop',
    items: [],
    sync_enabled: false,
    epoch_anchor_ms: 0,
    created_at: '2026-11-29T00:00:00Z',
    updated_at: '2026-11-29T00:00:00Z',
  },
];

describe('v2.23 Addendum Web UI', () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  it('MediaView renders transcoded variant badge and triggers FFmpeg transcode', async () => {
    const onRefresh = vi.fn().mockResolvedValue(undefined);
    const onNotify = vi.fn();

    render(
      <MediaView
        media={[videoAsset]}
        playlists={playlists}
        templates={templates}
        onRefresh={onRefresh}
        onNotify={onNotify}
      />
    );

    expect(screen.getByText('✓ 1080p_h264')).toBeTruthy();

    fireEvent.change(screen.getByLabelText('Profilo transcodifica promo.mp4'), {
      target: { value: '4k_h265' },
    });
    fireEvent.click(screen.getByLabelText('Transcodifica promo.mp4'));

    await waitFor(() => {
      expect(api.triggerTranscode).toHaveBeenCalledWith('med-vid', {
        target_profile: '4k_h265',
        sync: true,
      });
    });
  });

  it('DevicesView supports remote shell, live logs, support bundle, USB init & extended videowall output', async () => {
    const onRefresh = vi.fn().mockResolvedValue(undefined);
    const onNotify = vi.fn();

    render(
      <DevicesView
        workspace={workspace}
        devices={[device]}
        groups={[]}
        templates={templates}
        tokens={[]}
        canShell={true}
        onRefresh={onRefresh}
        onNotify={onNotify}
      />
    );

    // 1. USB Provisioning
    fireEvent.click(screen.getByText('Provisioning USB / Appliance OS'));
    fireEvent.click(screen.getByText('Genera whysignage-init.json'));
    await waitFor(() => {
      expect(api.generateApplianceInit).toHaveBeenCalled();
    });
    expect(screen.getByText(/tok-usb-1/)).toBeTruthy();

    // 2. Remote Diagnostics drawer: Shell, Live Logs, Support Bundle
    fireEvent.click(screen.getByLabelText('Terminale e Log Totem Lobby'));
    fireEvent.change(screen.getByLabelText('Comando shell remoto Totem Lobby'), {
      target: { value: 'df -h' },
    });
    fireEvent.click(screen.getByText('Esegui'));
    await waitFor(() => {
      expect(api.execDeviceShell).toHaveBeenCalledWith('dev-1', {
        command: 'df -h',
        timeout_sec: 15,
      });
    });
    expect(screen.getByText(/load average: 0.12/)).toBeTruthy();

    fireEvent.click(screen.getByText('Aggiorna Log Live'));
    await waitFor(() => {
      expect(api.getDeviceLogs).toHaveBeenCalledWith('dev-1');
    });
    expect(screen.getByText(/manifest loaded ok/)).toBeTruthy();

    fireEvent.click(screen.getByText('Scarica Support Bundle (.zip)'));
    await waitFor(() => {
      expect(api.downloadSupportBundle).toHaveBeenCalledWith('dev-1');
    });

    // 3. Extended Videowall Multi-Output
    fireEvent.click(screen.getByText('Config Remota'));
    await waitFor(() => {
      expect(screen.getByLabelText('Modalità Uscita')).toBeTruthy();
    });
    fireEvent.change(screen.getByLabelText('Modalità Uscita'), {
      target: { value: 'extended_videowall' },
    });
    fireEvent.click(screen.getByText('Salva Uscita'));
    await waitFor(() => {
      expect(api.upsertDeviceOutput).toHaveBeenCalledWith(
        'dev-1',
        expect.objectContaining({
          mode: 'extended_videowall',
          bezel_config: expect.objectContaining({ total_canvas_width_px: 3840 }),
        })
      );
    });
  });

  it('AuthDashboardsView creates and syncs authenticated dashboard source', async () => {
    const onRefresh = vi.fn().mockResolvedValue(undefined);
    const onNotify = vi.fn();

    render(<AuthDashboardsView onNotify={onNotify} onRefresh={onRefresh} />);

    await waitFor(() => {
      expect(screen.getByText('Grafana KPI')).toBeTruthy();
    });

    fireEvent.change(screen.getByLabelText('URL Dashboard'), {
      target: { value: 'https://erp.internal/kpi' },
    });
    fireEvent.change(screen.getByLabelText('Nome Dashboard'), {
      target: { value: 'ERP Report' },
    });
    fireEvent.click(screen.getByText('Salva Dashboard Autenticata'));

    await waitFor(() => {
      expect(api.createAuthWebSource).toHaveBeenCalled();
    });

    fireEvent.click(screen.getByText('Sincronizza ora'));
    await waitFor(() => {
      expect(api.syncAuthWebSource).toHaveBeenCalledWith('aws-1');
    });
  });

  it('DoohCampaignsView creates SoV campaigns, compiles loop and fetches backfill', async () => {
    const onRefresh = vi.fn().mockResolvedValue(undefined);
    const onNotify = vi.fn();

    render(
      <DoohCampaignsView
        media={[videoAsset]}
        playlists={playlists}
        onNotify={onNotify}
        onRefresh={onRefresh}
      />
    );

    await waitFor(() => {
      expect(screen.getAllByText('Cola Summer').length).toBeGreaterThan(0);
    });

    fireEvent.change(screen.getByLabelText('Nome Campagna SoV'), {
      target: { value: 'Coffee Winter' },
    });
    fireEvent.change(screen.getByLabelText('ID Inserzionista'), {
      target: { value: 'adv-coffee' },
    });
    fireEvent.click(screen.getByText('Salva Campagna SoV'));
    await waitFor(() => {
      expect(api.createDoohCampaign).toHaveBeenCalled();
    });

    fireEvent.click(screen.getByText('Compila Loop SoV'));
    await waitFor(() => {
      expect(api.compileDoohLoop).toHaveBeenCalled();
    });
    expect(screen.getByText(/Slot Compilati: 1/)).toBeTruthy();

    fireEvent.click(screen.getByText('Fetch Creatività'));
    await waitFor(() => {
      expect(api.fetchDoohBackfill).toHaveBeenCalledWith('bf-1');
    });
  });
});
