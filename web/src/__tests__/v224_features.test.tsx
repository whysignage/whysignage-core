import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { api } from '../api';
import { AuthDashboardsView } from '../components/AuthDashboardsView';
import { AuthView } from '../components/AuthView';
import { DevicesView } from '../components/DevicesView';
import { DoohCampaignsView } from '../components/DoohCampaignsView';
import { GovernanceView } from '../components/GovernanceView';
import { MediaView } from '../components/MediaView';
import { OverviewView } from '../components/OverviewView';
import { PluginStoreView } from '../components/PluginStoreView';
import { ProfileModal } from '../components/ProfileModal';
import { WayfinderEditorView } from '../components/WayfinderEditorView';
import { I18nProvider } from '../i18n';

vi.mock('react-konva', () => ({
  Stage: ({ children }: { children?: React.ReactNode }) => <div data-testid="konva-stage">{children}</div>,
  Layer: ({ children }: { children?: React.ReactNode }) => <div>{children}</div>,
  Rect: () => null,
  Line: () => null,
  Circle: () => null,
  Text: ({ text }: { text: string }) => <span>{text}</span>,
}));
import type {
  Device,
  DisplayOutput,
  MediaAsset,
  Playlist,
  Template,
  User,
  Workspace,
} from '../types';

vi.mock('../api', async () => {
  const actual = await vi.importActual<typeof import('../api')>('../api');
  return {
    ...actual,
    api: {
      ...actual.api,
      listPublicSsoProviders: vi.fn().mockResolvedValue([
        { id: 'sso-saml-1', name: 'Okta SAML', kind: 'saml' },
      ]),
      updateAuthMe: vi.fn().mockImplementation(async (payload) => ({
        user: {
          id: 'u-1',
          workspace_id: 'ws-1',
          email: 'admin@whysignage.com',
          name: 'Admin',
          role: 'admin',
          locale: 'it',
          ui_mode: payload.ui_mode || 'pro',
        },
        permissions: ['*'],
      })),
      updateWorkspace: vi.fn().mockResolvedValue({
        id: 'ws-1',
        name: 'HQ',
        server_id: 'srv-1',
        ui_mode: 'pro',
        default_locale: 'it',
        server_pub_ed25519: '',
        server_pub_x25519: '',
        max_pending_devices: 10,
        retention_days: 45,
        created_at: '',
      }),
      listArchivedMedia: vi.fn().mockResolvedValue([]),
      listTranscodeJobs: vi.fn().mockResolvedValue([
        {
          id: 'tcj-1',
          workspace_id: 'ws-1',
          media_id: 'med-1',
          target_profile: '1080p_h264',
          status: 'running',
          progress_pct: 65,
          created_at: '2026-11-29T12:00:00Z',
          updated_at: '2026-11-29T12:00:05Z',
        },
      ]),
      triggerTranscode: vi.fn().mockResolvedValue({
        id: 'tcj-2',
        workspace_id: 'ws-1',
        media_id: 'med-1',
        target_profile: 'office_pdf',
        status: 'completed',
        progress_pct: 100,
        created_at: '',
        updated_at: '',
      }),
      listDeviceOutputs: vi.fn().mockResolvedValue([
        {
          id: 'out-1',
          workspace_id: 'ws-1',
          device_id: 'dev-1',
          output_port: 'HDMI-1',
          name: 'Wall Left',
          template_id: '',
          playlist_id: 'pl-1',
          resolution: '1920x1080',
          orientation: 'landscape',
          x_offset: 0,
          y_offset: 0,
          mode: 'extended_videowall',
          bezel_config: { top_mm: 8, right_mm: 10, bottom_mm: 8, left_mm: 10, total_canvas_width_px: 3840, total_canvas_height_px: 1080 },
          enabled: true,
          created_at: '',
          updated_at: '',
        } satisfies DisplayOutput,
      ]),
      upsertDeviceOutput: vi.fn().mockResolvedValue({
        id: 'out-1',
        workspace_id: 'ws-1',
        device_id: 'dev-1',
        output_port: 'HDMI-1',
        name: 'Wall Left Edited',
        template_id: '',
        playlist_id: 'pl-1',
        resolution: '1920x1080',
        orientation: 'landscape',
        x_offset: 0,
        y_offset: 0,
        mode: 'extended_videowall',
        enabled: true,
        created_at: '',
        updated_at: '',
      }),
      getDeviceConfig: vi.fn().mockResolvedValue({
        device_id: 'dev-1',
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
      }),
      execDeviceShell: vi.fn().mockResolvedValue({
        request_id: 'sh-1',
        device_id: 'dev-1',
        session_id: 'sess-dev-1',
        cwd: '/var/log',
        exit_code: 0,
        stdout: '/var/log\n',
        stderr: '',
        duration_ms: 8,
      }),
      getDeviceLogs: vi.fn().mockResolvedValue({
        device_id: 'dev-1',
        subscribed: true,
        entries: [{ timestamp: '2026-11-29T12:00:00Z', level: 'info', source: 'player', message: 'boot ok' }],
      }),
      listAuthWebSources: vi.fn().mockResolvedValue([
        {
          id: 'aw-1',
          workspace_id: 'ws-1',
          name: 'ERP KPI',
          target_url: 'https://erp.local/kpi',
          auth_type: 'custom_header',
          has_secret: true,
          script_steps: [{ action: 'wait_selector', selector: '#kpi', timeout_ms: 2000 }],
          refresh_interval_s: 120,
          mode: 'snapshot',
          viewport_width: 1920,
          viewport_height: 1080,
          enabled: true,
          created_at: '',
          updated_at: '',
        },
      ]),
      updateAuthWebSource: vi.fn().mockResolvedValue({ id: 'aw-1' }),
      createAuthWebSource: vi.fn().mockResolvedValue({ id: 'aw-2' }),
      listDoohCampaigns: vi.fn().mockResolvedValue([
        {
          id: 'camp-1',
          workspace_id: 'ws-1',
          name: 'Estate Dooh',
          advertiser_id: 'adv-1',
          share_percent: 40,
          start_date: '2026-06-01',
          end_date: '2026-09-01',
          media_ids: ['med-1'],
          slot_duration_ms: 10000,
          enabled: true,
          created_at: '',
          updated_at: '',
        },
      ]),
      updateDoohCampaign: vi.fn().mockResolvedValue({ id: 'camp-1' }),
      listDoohBackfill: vi.fn().mockResolvedValue([]),
      getDoohReports: vi.fn().mockResolvedValue({
        total_impressions: 12,
        total_played_ms: 120000,
        campaigns: [],
      }),
      exportDoohReport: vi.fn().mockResolvedValue(new Blob(['csv'], { type: 'text/csv' })),
      listAuditLogs: vi.fn().mockResolvedValue([]),
      getSmtpConfig: vi.fn().mockResolvedValue(null),
      updatePluginConfig: vi.fn().mockResolvedValue({}),
      listWayfinderBuildings: vi.fn().mockResolvedValue([
        {
          id: 'bld-1',
          workspace_id: 'ws-1',
          name: 'Hub Centrale',
          graph: {
            id: 'bld-1',
            name: 'Hub Centrale',
            default_locale: 'it',
            floors: [{ id: 'f0', level: 0, label: 'PT', width_m: 50, height_m: 30 }],
            nodes: [{ id: 'n1', floor_id: 'f0', x: 5, y: 5, kind: 'kiosk', accessible: true, label: 'Totem' }],
            edges: [],
          },
          created_at: '',
          updated_at: '',
        },
      ]),
    },
  };
});

const workspace: Workspace = {
  id: 'ws-1',
  name: 'HQ',
  server_id: 'srv-1',
  ui_mode: 'pro',
  default_locale: 'it',
  server_pub_ed25519: '',
  server_pub_x25519: '',
  max_pending_devices: 10,
  retention_days: 30,
  created_at: '',
};

const user: User = {
  id: 'u-1',
  workspace_id: 'ws-1',
  email: 'admin@whysignage.com',
  name: 'Admin',
  role: 'admin',
  locale: 'it',
  ui_mode: 'easy',
};

const media: MediaAsset[] = [
  {
    id: 'med-1',
    workspace_id: 'ws-1',
    filename: 'presentazione.pptx',
    mime_type: 'application/vnd.openxmlformats-officedocument.presentationml.presentation',
    size_bytes: 1024,
    duration_ms: 10000,
    sha256_hash: 'abc123',
    variants: [{ profile: 'office_pdf', mime_type: 'application/pdf', sha256_hash: 'def456', size_bytes: 512 }],
    created_at: '',
  },
];

const playlists: Playlist[] = [
  {
    id: 'pl-1',
    workspace_id: 'ws-1',
    name: 'Wall Left Loop',
    epoch_anchor_ms: 1767225600000,
    sync_enabled: true,
    items: [],
    created_at: '',
    updated_at: '',
  },
];

const templates: Template[] = [];

const device: Device = {
  id: 'dev-1',
  workspace_id: 'ws-1',
  name: 'Hall Display',
  hostname: 'hall-1',
  os_type: 'linux',
  resolution: '3840x1080',
  app_version: '2.24.0',
  pairing_status: 'approved',
  pub_ed25519: 'pub',
  status: 'online',
  telemetry_json: '{}',
  created_at: '',
};

describe('v2.24 Web UI Console Complete Feature Closure', () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  it('ProfileModal saves per-user ui_mode preference', async () => {
    const onUpdated = vi.fn();
    render(
      <ProfileModal
        user={user}
        permissions={['*']}
        onClose={vi.fn()}
        onUpdated={onUpdated}
        onNotify={vi.fn()}
      />
    );
    fireEvent.change(screen.getByLabelText('Modalità UI Personale'), { target: { value: 'pro' } });
    fireEvent.click(screen.getByText('Salva Profilo'));
    await waitFor(() => {
      expect(api.updateAuthMe).toHaveBeenCalledWith(expect.objectContaining({ ui_mode: 'pro' }));
    });
  });

  it('MediaView renders Coda Transcodifica and filters Office assets', async () => {
    render(
      <MediaView media={media} playlists={playlists} templates={templates} onRefresh={vi.fn()} onNotify={vi.fn()} />
    );
    await waitFor(() => {
      expect(screen.getByText(/Coda Transcodifica/)).toBeInTheDocument();
      expect(screen.getByText('65%')).toBeInTheDocument();
    });
    fireEvent.click(screen.getByRole('button', { name: 'Office' }));
    expect(screen.getByText('presentazione.pptx')).toBeInTheDocument();
    expect(screen.getAllByText('office_pdf').length).toBeGreaterThanOrEqual(1);
  });

  it('DevicesView supports editing DisplayOutput, stateful shell session/cwd & live logs subscribe', async () => {
    render(
      <DevicesView
        workspace={workspace}
        devices={[device]}
        groups={[]}
        templates={templates}
        playlists={playlists}
        tokens={[]}
        liveLogsByDevice={{
          'dev-1': [{ timestamp: '12:00:01Z', level: 'warn', source: 'libmpv', message: 'ws log line' }],
        }}
        onRefresh={vi.fn()}
        onNotify={vi.fn()}
      />
    );
    fireEvent.click(screen.getByText('Config Remota'));
    await waitFor(() => expect(screen.getByLabelText('Modifica uscita HDMI-1')).toBeInTheDocument());
    fireEvent.click(screen.getByLabelText('Modifica uscita HDMI-1'));
    fireEvent.change(screen.getByLabelText('Nome Uscita'), { target: { value: 'Wall Left Edited' } });
    fireEvent.click(screen.getByRole('button', { name: 'Aggiorna Uscita' }));
    await waitFor(() => {
      expect(api.upsertDeviceOutput).toHaveBeenCalledWith(
        'dev-1',
        expect.objectContaining({ output_port: 'HDMI-1', playlist_id: 'pl-1' }),
        'out-1'
      );
    });

    fireEvent.click(screen.getByLabelText('Terminale e Log Hall Display'));
    await waitFor(() => {
      expect(api.getDeviceLogs).toHaveBeenCalledWith('dev-1', { subscribe: true, tail: 100 });
      expect(screen.getByText(/ws log line/)).toBeInTheDocument();
    });
    fireEvent.click(screen.getByRole('button', { name: 'Esegui' }));
    await waitFor(() => {
      expect(api.execDeviceShell).toHaveBeenCalledWith('dev-1', { command: 'uptime', timeout_sec: 15 });
      expect(screen.getByText(/cwd: \/var\/log/)).toBeInTheDocument();
    });
    // Subsequent command carries over returned session_id
    fireEvent.click(screen.getByRole('button', { name: 'Esegui' }));
    await waitFor(() => {
      expect(api.execDeviceShell).toHaveBeenLastCalledWith(
        'dev-1',
        expect.objectContaining({ session_id: 'sess-dev-1' })
      );
    });
  });

  it('AuthDashboardsView edits source, builds script_steps and sends custom_header map', async () => {
    render(<AuthDashboardsView onNotify={vi.fn()} onRefresh={vi.fn()} />);
    await waitFor(() => expect(screen.getByLabelText('Modifica sorgente ERP KPI')).toBeInTheDocument());
    fireEvent.click(screen.getByLabelText('Modifica sorgente ERP KPI'));
    fireEvent.change(screen.getByLabelText('Valore Header Custom'), { target: { value: 'tok-abc' } });
    fireEvent.click(screen.getByRole('button', { name: '+ Step CDP' }));
    fireEvent.click(screen.getByRole('button', { name: 'Aggiorna Dashboard' }));
    await waitFor(() => {
      expect(api.updateAuthWebSource).toHaveBeenCalledWith(
        'aw-1',
        expect.objectContaining({
          credentials: expect.objectContaining({
            header_name: 'X-API-Key',
            header_value: 'tok-abc',
            headers: { 'X-API-Key': 'tok-abc' },
          }),
          script_steps: expect.arrayContaining([
            expect.objectContaining({ action: 'wait_selector', selector: '#ready' }),
          ]),
        })
      );
    });
  });

  it('DoohCampaignsView edits campaigns with date window & exports CSV/PDF', async () => {
    render(
      <DoohCampaignsView media={media} playlists={playlists} onNotify={vi.fn()} onRefresh={vi.fn()} />
    );
    await waitFor(() => expect(screen.getByLabelText('Modifica campagna Estate Dooh')).toBeInTheDocument());
    fireEvent.click(screen.getByLabelText('Modifica campagna Estate Dooh'));
    fireEvent.click(screen.getByRole('button', { name: 'Aggiorna Campagna SoV' }));
    await waitFor(() => {
      expect(api.updateDoohCampaign).toHaveBeenCalledWith(
        'camp-1',
        expect.objectContaining({ start_date: '2026-06-01', end_date: '2026-09-01' })
      );
    });
    fireEvent.click(screen.getByRole('button', { name: /Esporta CSV/i }));
    await waitFor(() => expect(api.exportDoohReport).toHaveBeenCalledWith('csv'));
    fireEvent.click(screen.getByRole('button', { name: /Esporta PDF/i }));
    await waitFor(() => expect(api.exportDoohReport).toHaveBeenCalledWith('pdf'));
  });

  it('AuthView, GovernanceView, OverviewView, WayfinderEditorView and PluginStoreView enforce v2.24 features', async () => {
    render(<AuthView needsSetup={false} onAuthenticated={vi.fn()} />);
    await waitFor(() => expect(screen.getByText(/Accedi con Okta SAML/)).toBeInTheDocument());
    fireEvent.click(screen.getByText(/Accedi con Okta SAML/));
    expect(screen.getByText(/Redirect IdP SAML/).closest('a')).toHaveAttribute(
      'href',
      '/api/v1/auth/sso/saml/sso-saml-1/login'
    );

    render(
      <I18nProvider>
        <GovernanceView
          workspace={workspace}
          roles={[]}
          groups={[]}
          users={[]}
          approvals={[]}
          webhooks={[]}
          onRefresh={vi.fn()}
          onNotify={vi.fn()}
        />
      </I18nProvider>
    );
    expect(screen.getByRole('button', { name: 'Media in Scadenza' })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Media Archiviati' })).toBeInTheDocument();
    fireEvent.change(screen.getByLabelText('Retention Media Archiviati giorni'), { target: { value: '45' } });
    fireEvent.click(screen.getByRole('button', { name: 'Salva Retention' }));
    await waitFor(() => expect(api.updateWorkspace).toHaveBeenCalledWith({ retention_days: 45 }));

    render(
      <I18nProvider>
        <OverviewView workspace={workspace} devices={[device]} auditLogs={[]} onGoDevices={vi.fn()} />
      </I18nProvider>
    );
    fireEvent.change(screen.getByLabelText('Data inizio audit'), { target: { value: '2026-11-01' } });
    await waitFor(() =>
      expect(api.listAuditLogs).toHaveBeenCalledWith(expect.objectContaining({ from: '2026-11-01', offset: 0 }))
    );

    render(<WayfinderEditorView />);
    await waitFor(() => expect(screen.getByText(/QR Handoff Mobile/)).toBeInTheDocument());

    render(
      <PluginStoreView
        catalog={[]}
        installed={[
          {
            id: 'com.whysignage.test',
            name: 'Test Plugin',
            version: '1.0.0',
            author: 'WhySignage',
            license: 'MIT',
            verified_official: true,
            config_json: '{}',
            enabled: true,
            installed_at: '',
            manifest_json: JSON.stringify({
              id: 'com.whysignage.test',
              layers: { dashboard_ui: { entrypoint: 'dashboard/index.html', height_px: 300 } },
            }),
          },
        ]}
        onRefresh={vi.fn()}
        onNotify={vi.fn()}
      />
    );
    fireEvent.click(screen.getByRole('button', { name: /Configura/i }));
    window.dispatchEvent(
      new MessageEvent('message', {
        origin: 'https://evil.example',
        data: { type: 'whysignage:save_config', config: { pwned: true } },
      })
    );
    expect(api.updatePluginConfig).not.toHaveBeenCalled();
  });
});
