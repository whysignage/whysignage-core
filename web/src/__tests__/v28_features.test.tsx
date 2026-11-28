import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { DevicesView } from '../components/DevicesView';
import { EnterpriseView } from '../components/EnterpriseView';
import { MediaView } from '../components/MediaView';
import { PlaylistsView } from '../components/PlaylistsView';
import { PluginStoreView } from '../components/PluginStoreView';
import { TemplateEditorView } from '../components/TemplateEditorView';
import { api } from '../api';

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
      createEnrollmentToken: vi.fn().mockResolvedValue({
        token: 'tok-v28-secret',
        qr_payload: 'whysignage://enroll?server_id=srv-1&token=tok-v28-secret',
        info: {
          id: 'tk-new',
          target_group_id: 'grp-1',
          max_uses: 15,
          used_count: 0,
          expires_at: '2026-12-01T12:00:00Z',
          require_manual_approval: true,
          created_at: '2026-11-28T12:00:00Z',
        },
      }),
      deleteEnrollmentToken: vi.fn().mockResolvedValue(undefined),
      updateWorkspace: vi.fn().mockResolvedValue({ max_pending_devices: 35 }),
      bulkDevices: vi.fn().mockResolvedValue({
        action: 'assign_template',
        updated: ['dev-1'],
        skipped_locked: ['dev-2'],
        dispatched_ws: 1,
      }),
      listDeviceEvents: vi.fn().mockResolvedValue([
        {
          id: 'ev-1',
          actor_id: 'usr-admin',
          action: 'MANIFEST_SYNCED',
          target_type: 'device',
          target_id: 'dev-1',
          severity: 'info',
          details_json: '{"template":"tpl-1"}',
          created_at: '2026-11-28T18:00:00Z',
        },
      ]),
      updateTemplate: vi.fn().mockResolvedValue({
        status: 'pending_approval',
        approval_request: { id: 'apr-v28', status: 'pending_approval' },
        template: {
          id: 'tpl-1',
          workspace_id: 'ws-1',
          name: 'Corporate',
          width: 1920,
          height: 1080,
          zones: [],
          created_at: '2026-11-28T00:00:00Z',
          updated_at: '2026-11-28T00:00:00Z',
        },
      }),
      invokePluginWasm: vi.fn().mockResolvedValue({
        plugin_id: 'com.whysignage.v28wasm',
        exit_code: 0,
        logs: [{ PluginID: 'com.whysignage.v28wasm', Level: 1, Message: 'hi' }],
        events: [],
        kv: { k1: 'v1' },
      }),
      listTenants: vi.fn().mockResolvedValue([]),
      getPublicBranding: vi.fn().mockResolvedValue(null),
      listSsoProviders: vi.fn().mockResolvedValue([]),
      getEnterpriseLicense: vi.fn().mockResolvedValue(null),
      getBillingSummary: vi.fn().mockResolvedValue(null),
      getEdgeAiSummary: vi.fn().mockResolvedValue({
        total_events: 12,
        avg_occupancy: 4.5,
        avg_dwell_ms: 8200,
        total_voice_intents: 3,
        recent_events: [
          {
            id: 'ai-ev-1',
            device_id: 'dev-1',
            zone_id: 'main',
            sensor_kind: 'whisper_offline',
            occupancy_count: 3,
            dwell_ms_avg: 9500,
            intent: 'wayfinder restroom',
            occurred_at_utc: '2026-11-28T18:30:00Z',
          },
        ],
      }),
    },
  };
});

describe('v2.8 Planned Features Completion', () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  it('DevicesView configures/revokes enrollment tokens, updates pending cap, shows telemetry warnings, runs bulk actions & loads events', async () => {
    const onRefresh = vi.fn().mockResolvedValue(undefined);
    const onNotify = vi.fn();
    render(
      <DevicesView
        workspace={{
          id: 'ws-1',
          name: 'HQ',
          server_id: 'srv-1',
          ui_mode: 'pro',
          default_locale: 'it',
          server_pub_ed25519: 'pk',
          server_pub_x25519: 'xk',
          max_pending_devices: 20,
          created_at: '2026-11-28T00:00:00Z',
        }}
        devices={[
          {
            id: 'dev-1',
            workspace_id: 'ws-1',
            name: 'Hall 1',
            hostname: 'hall-1',
            os_type: 'linux',
            resolution: '1920x1080',
            app_version: '2.8.0',
            pairing_status: 'approved',
            pub_ed25519: 'pk1',
            status: 'online',
            telemetry_json: JSON.stringify({
              cpu_percent: 42,
              memory_free_mb: 1024,
              disk_free_mb: 240,
              ntp_offset_ms: 12,
            }),
            created_at: '2026-11-28T00:00:00Z',
          },
          {
            id: 'dev-2',
            workspace_id: 'ws-1',
            name: 'Hall 2',
            hostname: 'hall-2',
            os_type: 'macos',
            resolution: '1920x1080',
            app_version: '2.8.0',
            pairing_status: 'approved',
            pub_ed25519: 'pk2',
            status: 'online',
            assignment_locked: true,
            telemetry_json: '{}',
            created_at: '2026-11-28T00:00:00Z',
          },
        ]}
        groups={[
          { id: 'grp-1', workspace_id: 'ws-1', name: 'Atrio', description: '', created_at: '' },
        ]}
        templates={[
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
        ]}
        tokens={[
          {
            id: 'tk-existing',
            target_group_id: 'grp-1',
            max_uses: 10,
            used_count: 2,
            expires_at: '2026-12-01T10:00:00Z',
            require_manual_approval: false,
            created_at: '2026-11-28T10:00:00Z',
          },
        ]}
        onRefresh={onRefresh}
        onNotify={onNotify}
      />
    );

    // 1. Telemetry warning badge & metrics visible
    expect(screen.getByText(/Disco basso \(240 MB\)/)).toBeInTheDocument();
    expect(screen.getByText(/CPU 42%/)).toBeInTheDocument();

    // 2. Max pending limit update
    fireEvent.change(screen.getByLabelText('Max Dispositivi in Attesa'), { target: { value: '35' } });
    fireEvent.click(screen.getByRole('button', { name: 'Salva Limite' }));
    await waitFor(() =>
      expect(api.updateWorkspace).toHaveBeenCalledWith({ max_pending_devices: 35 })
    );

    // 3. Configure and generate Enrollment Token + revoke existing token
    fireEvent.change(screen.getByLabelText('Gruppo Enrollment Token'), {
      target: { value: 'grp-1' },
    });
    fireEvent.change(screen.getByLabelText('Max Utilizzi Token'), { target: { value: '15' } });
    fireEvent.change(screen.getByLabelText('Scadenza Token Minuti'), { target: { value: '60' } });
    fireEvent.click(screen.getByLabelText('Richiedi approvazione manuale token'));
    fireEvent.click(screen.getByRole('button', { name: /Genera Enrollment QR/i }));
    await waitFor(() =>
      expect(api.createEnrollmentToken).toHaveBeenCalledWith({
        target_group_id: 'grp-1',
        max_uses: 15,
        ttl_minutes: 60,
        require_manual_approval: true,
      })
    );

    fireEvent.click(screen.getByLabelText('Revoca token tk-existing'));
    await waitFor(() => expect(api.deleteEnrollmentToken).toHaveBeenCalledWith('tk-existing'));

    // 4. Select displays and execute bulk assign template
    fireEvent.click(screen.getByRole('button', { name: 'Seleziona tutti' }));
    fireEvent.change(screen.getByLabelText('Template Azione Massiva'), {
      target: { value: 'tpl-1' },
    });
    fireEvent.click(screen.getByRole('button', { name: 'Assegna Template Bulk' }));
    await waitFor(() =>
      expect(api.bulkDevices).toHaveBeenCalledWith({
        device_ids: ['dev-1', 'dev-2'],
        action: 'assign_template',
        template_id: 'tpl-1',
      })
    );

    // 5. Open per-device audit events drawer
    fireEvent.click(screen.getByLabelText('Log eventi Hall 1'));
    await waitFor(() => expect(api.listDeviceEvents).toHaveBeenCalledWith('dev-1'));
    expect(screen.getByText('MANIFEST_SYNCED')).toBeInTheDocument();
  });

  it('TemplateEditorView exposes quorum input, wayfinder.open allowlist, and handles pending_approval save response', async () => {
    const onRefresh = vi.fn().mockResolvedValue(undefined);
    const onNotify = vi.fn();
    render(
      <TemplateEditorView
        templates={[
          {
            id: 'tpl-1',
            workspace_id: 'ws-1',
            name: 'Corporate',
            width: 1920,
            height: 1080,
            zones: [
              {
                id: 'z-main',
                name: 'Main',
                x: 0,
                y: 0,
                w: 1,
                h: 1,
                z_index: 1,
                audio_enabled: false,
                volume: 50,
                interactive: true,
                playlist_id: 'pl-1',
                approval_policy: 'quorum',
                approval_quorum: 3,
              },
            ],
            created_at: '',
            updated_at: '',
          },
        ]}
        playlists={[]}
        devices={[]}
        groups={[]}
        roles={[]}
        media={[]}
        onRefresh={onRefresh}
        onNotify={onNotify}
      />
    );

    fireEvent.click(screen.getByRole('button', { name: /Corporate \(1 zone\)/ }));
    expect(screen.getByLabelText('Quorum Approvazioni Zona')).toHaveValue(3);
    expect(screen.getByRole('button', { name: 'wayfinder.open' })).toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: 'Salva' }));
    await waitFor(() =>
      expect(onNotify).toHaveBeenCalledWith(
        'Modifica zona protetta inviata in Governance per approvazione'
      )
    );
  });

  it('MediaView filters HTML5 .ZIP bundles and opens sandboxed preview modal; PlaylistsView inserts installed client plugin widgets', () => {
    const onRefresh = vi.fn().mockResolvedValue(undefined);
    const onNotify = vi.fn();
    render(
      <MediaView
        media={[
          {
            id: 'med-img',
            workspace_id: 'ws-1',
            filename: 'banner.png',
            mime_type: 'image/png',
            size_bytes: 1024,
            duration_ms: 10000,
            sha256_hash: 'h1',
            created_at: '',
          },
          {
            id: 'med-html5',
            workspace_id: 'ws-1',
            filename: 'menu-interattivo.zip',
            mime_type: 'application/vnd.whysignage.html5+zip',
            size_bytes: 4096,
            duration_ms: 20000,
            sha256_hash: 'h2',
            created_at: '',
          },
        ]}
        onRefresh={onRefresh}
        onNotify={onNotify}
      />
    );

    fireEvent.click(screen.getByRole('button', { name: 'HTML5 .ZIP' }));
    expect(screen.queryByText('banner.png')).not.toBeInTheDocument();
    expect(screen.getByText('menu-interattivo.zip')).toBeInTheDocument();

    fireEvent.click(screen.getByLabelText('Anteprima HTML5 menu-interattivo.zip'));
    const iframe = screen.getByTitle('Anteprima HTML5 menu-interattivo.zip') as HTMLIFrameElement;
    expect(iframe.getAttribute('src')).toContain('/api/v1/media/html5/med-html5/index.html');

    render(
      <PlaylistsView
        playlists={[]}
        media={[]}
        installedPlugins={[
          {
            id: 'com.whysignage.weather',
            name: 'Meteo Live Widget',
            version: '1.2.0',
            author: 'WhySignage',
            license: 'MIT',
            verified_official: true,
            enabled: true,
            manifest_json: JSON.stringify({
              layers: { client_widget: { entrypoint: 'widget/index.html' } },
            }),
            config_json: '{}',
            installed_at: '',
          },
        ]}
        onRefresh={onRefresh}
        onNotify={onNotify}
      />
    );

    fireEvent.click(screen.getByLabelText('Aggiungi widget plugin com.whysignage.weather'));
    expect(
      screen.getByText(/\/api\/v1\/device\/plugins\/com\.whysignage\.weather\/assets\/widget\/index\.html/)
    ).toBeInTheDocument();
  });

  it('PluginStoreView executes backend_wasm plugin sandbox and EnterpriseView renders Edge AI recent events feed', async () => {
    const onRefresh = vi.fn().mockResolvedValue(undefined);
    const onNotify = vi.fn();
    render(
      <PluginStoreView
        catalog={[]}
        installed={[
          {
            id: 'com.whysignage.v28wasm',
            name: 'V28 WASM Counter',
            version: '1.0.0',
            author: 'WhySignage',
            license: 'MIT',
            verified_official: false,
            enabled: true,
            wasm_sha256: 'deadbeef',
            manifest_json: JSON.stringify({
              layers: { backend_wasm: { entrypoint: 'plugin.wasm', memory_limit_mb: 8 } },
              permissions: ['kv:read'],
            }),
            config_json: '{}',
            installed_at: '',
          },
        ]}
        onRefresh={onRefresh}
        onNotify={onNotify}
      />
    );

    expect(screen.getByText('WASM')).toBeInTheDocument();
    fireEvent.click(screen.getByLabelText('Testa WASM com.whysignage.v28wasm'));
    await waitFor(() => expect(api.invokePluginWasm).toHaveBeenCalledWith('com.whysignage.v28wasm'));
    expect(screen.getByText(/WASM OK \(exit_code=0/)).toBeInTheDocument();

    render(<EnterpriseView onRefresh={onRefresh} onNotify={onNotify} />);
    await waitFor(() => expect(screen.getByText('whisper_offline')).toBeInTheDocument());
    expect(screen.getByText('intent: wayfinder restroom')).toBeInTheDocument();
  });
});
