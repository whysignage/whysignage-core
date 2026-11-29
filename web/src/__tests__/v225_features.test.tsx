import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { App } from '../App';
import * as apiModule from '../api';
import { AuthDashboardsView } from '../components/AuthDashboardsView';
import { AuthView } from '../components/AuthView';
import { DevicesView } from '../components/DevicesView';
import { DoohCampaignsView } from '../components/DoohCampaignsView';
import { EnterpriseView } from '../components/EnterpriseView';
import { MediaView } from '../components/MediaView';
import { PluginStoreView } from '../components/PluginStoreView';
import { WysiwygZoneCanvas } from '../components/WysiwygZoneCanvas';
import { I18nProvider, useI18n } from '../i18n';
import type { Device, MediaAsset, Playlist, Template, Workspace, ZoneSpec } from '../types';

vi.mock('react-konva', () => ({
  Stage: ({ children }: { children?: React.ReactNode }) => <div>{children}</div>,
  Layer: ({ children }: { children?: React.ReactNode }) => <div>{children}</div>,
  Rect: () => null,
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
      authStatus: vi.fn(),
      authMe: vi.fn(),
      getWorkspace: vi.fn(),
      listDevices: vi.fn(),
      listGroups: vi.fn(),
      listMedia: vi.fn(),
      listTemplates: vi.fn(),
      listPlaylists: vi.fn(),
      listEnrollmentTokens: vi.fn(),
      listAuditLogs: vi.fn(),
      listAllPermissions: vi.fn(),
      listRoles: vi.fn(),
      listUsers: vi.fn(),
      listApprovals: vi.fn(),
      listWebhooks: vi.fn(),
      listOverrides: vi.fn(),
      getFleetMap: vi.fn(),
      searchPluginStore: vi.fn(),
      listInstalledPlugins: vi.fn(),
      listProofOfPlay: vi.fn(),
      getInteractionAnalytics: vi.fn(),
      listOTAReleases: vi.fn(),
      getPublicBranding: vi.fn(),
      listPublicSsoProviders: vi.fn(),
      listDataBoundSources: vi.fn(),
      listWayfinderBuildings: vi.fn(),
      listTemplateSchedules: vi.fn(),
      listTranscodeJobs: vi.fn(),
      triggerTranscode: vi.fn(),
      updateMediaApproval: vi.fn(),
      listDeviceOutputs: vi.fn(),
      getDeviceLogs: vi.fn(),
      interruptDeviceShell: vi.fn(),
      listAuthWebSources: vi.fn(),
      listDoohCampaigns: vi.fn(),
      listDoohBackfill: vi.fn(),
      compileDoohLoop: vi.fn(),
      getDoohReports: vi.fn(),
      updatePluginConfig: vi.fn(),
      listTenants: vi.fn(),
      listSsoProviders: vi.fn(),
      createSsoProvider: vi.fn(),
      getEnterpriseLicense: vi.fn(),
      getEdgeAiSummary: vi.fn(),
      getBillingSummary: vi.fn(),
    },
  };
});

const workspace: Workspace = {
  id: 'ws-225',
  name: 'WhySignage v2.25',
  server_id: 'srv-v225',
  ui_mode: 'pro',
  default_locale: 'it',
  server_pub_ed25519: 'pub',
  server_pub_x25519: 'xpub',
  max_pending_devices: 10,
  created_at: '2026-01-01T00:00:00Z',
};

const device: Device = {
  id: 'dev-225',
  workspace_id: 'ws-225',
  name: 'Totem Lobby',
  hostname: 'totem-225',
  os_type: 'macos',
  resolution: '1920x1080',
  app_version: '2.25.0',
  pairing_status: 'approved',
  pub_ed25519: 'pub-dev',
  status: 'online',
  telemetry_json: '{}',
  created_at: '2026-01-01T00:00:00Z',
};

const I18nPersistProbe = () => {
  const { locale, setLocale } = useI18n();
  return (
    <div>
      <span data-testid="locale-val">{locale}</span>
      <button type="button" onClick={() => setLocale('he')}>
        SetHe
      </button>
    </div>
  );
};

describe('v2.25 Web Console closure', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    localStorage.clear();
    sessionStorage.clear();
    apiModule.setStoredToken(null);
    window.history.replaceState({}, '', '/');
  });

  afterEach(() => {
    localStorage.clear();
    sessionStorage.clear();
    apiModule.setStoredToken(null);
    window.history.replaceState({}, '', '/');
  });

  it('persists and restores locale via localStorage in I18nProvider', () => {
    const { unmount } = render(
      <I18nProvider>
        <I18nPersistProbe />
      </I18nProvider>
    );
    expect(screen.getByTestId('locale-val')).toHaveTextContent('it');
    fireEvent.click(screen.getByText('SetHe'));
    expect(localStorage.getItem('whysignage_locale')).toBe('he');
    unmount();

    render(
      <I18nProvider>
        <I18nPersistProbe />
      </I18nProvider>
    );
    expect(screen.getByTestId('locale-val')).toHaveTextContent('he');
  });

  it('AuthView consumes #sso_token= hash fragment and strips URL hash', async () => {
    vi.spyOn(apiModule.api, 'getPublicBranding').mockResolvedValue(null as never);
    vi.spyOn(apiModule.api, 'listPublicSsoProviders').mockResolvedValue([]);
    window.history.replaceState({}, '', '/#sso_token=saml-jwt-225');
    const onAuth = vi.fn();

    render(<AuthView needsSetup={false} onAuthenticated={onAuth} />);

    await waitFor(() => {
      expect(onAuth).toHaveBeenCalledTimes(1);
    });
    expect(apiModule.getStoredToken()).toBe('saml-jwt-225');
    expect(window.location.hash).toBe('');
  });

  it('EnterpriseView submits SAML idp_sso_url in provider config', async () => {
    vi.spyOn(apiModule.api, 'listTenants').mockResolvedValue([]);
    vi.spyOn(apiModule.api, 'getPublicBranding').mockResolvedValue(null as never);
    vi.spyOn(apiModule.api, 'listSsoProviders').mockResolvedValue([]);
    vi.spyOn(apiModule.api, 'getEnterpriseLicense').mockResolvedValue(null as never);
    vi.spyOn(apiModule.api, 'getEdgeAiSummary').mockResolvedValue(null as never);
    vi.spyOn(apiModule.api, 'getBillingSummary').mockResolvedValue(null as never);
    vi.spyOn(apiModule.api, 'createSsoProvider').mockResolvedValue({
      id: 'sso-saml',
      workspace_id: 'ws-225',
      kind: 'saml',
      name: 'Okta SAML',
      enabled: true,
      created_at: '',
    } as never);

    render(<EnterpriseView activeWorkspaceId="ws-225" onRefresh={vi.fn()} onNotify={vi.fn()} />);

    fireEvent.change(screen.getByLabelText('Protocollo SSO'), { target: { value: 'saml' } });
    fireEvent.change(screen.getByLabelText('SAML IdP SSO URL'), {
      target: { value: 'https://idp.corp.local/sso/saml' },
    });
    fireEvent.change(screen.getByLabelText('SAML IdP Cert PEM'), {
      target: { value: '-----BEGIN CERTIFICATE-----\nTEST\n-----END CERTIFICATE-----' },
    });
    fireEvent.click(screen.getByRole('button', { name: 'Aggiungi IdP' }));

    await waitFor(() => {
      expect(apiModule.api.createSsoProvider).toHaveBeenCalledWith(
        expect.objectContaining({
          kind: 'saml',
          config: expect.objectContaining({
            idp_sso_url: 'https://idp.corp.local/sso/saml',
          }),
        })
      );
    });
  });

  it('WysiwygZoneCanvas locks move, alignment toolbar and resize handles when isZoneLocked returns true', () => {
    const lockedZone: ZoneSpec = {
      id: 'z-lock',
      name: 'Brand Header',
      x: 0.1,
      y: 0.1,
      w: 0.4,
      h: 0.2,
      z_index: 1,
      audio_enabled: false,
      volume: 0,
      interactive: false,
      playlist_id: 'pl-1',
    };
    const onCommit = vi.fn();
    render(
      <WysiwygZoneCanvas
        canvasDim={{ width: 1920, height: 1080 }}
        zones={[lockedZone]}
        selectedZoneId="z-lock"
        playlists={[]}
        media={[]}
        dataSources={[]}
        wayfinderBuildings={[]}
        isZoneLocked={() => true}
        onSelectZone={vi.fn()}
        onUpdateZonesLive={vi.fn()}
        onCommitZones={onCommit}
        onAssignPlaylistToZone={vi.fn()}
      />
    );

    const zoneEl = screen.getByTestId('wysiwyg-zone-z-lock');
    expect(zoneEl).toHaveAttribute('data-locked', 'true');
    expect(screen.queryByLabelText(/Ridimensiona zona Brand Header/)).toBeNull();
    expect(screen.queryByLabelText('Allinea zona a sinistra')).toBeNull();
  });

  it('MediaView shows thumbnail, office_images option and inline approval actions', async () => {
    const docAsset: MediaAsset = {
      id: 'med-doc',
      workspace_id: 'ws-225',
      filename: 'deck.pptx',
      mime_type: 'application/vnd.openxmlformats-officedocument.presentationml.presentation',
      size_bytes: 4096,
      duration_ms: 15000,
      sha256_hash: 'a'.repeat(64),
      approval_status: 'pending',
      created_at: '',
    };
    vi.spyOn(apiModule.api, 'listTranscodeJobs').mockResolvedValue([]);
    vi.spyOn(apiModule.api, 'listMedia').mockResolvedValue([docAsset]);
    vi.spyOn(apiModule.api, 'updateMediaApproval').mockResolvedValue({
      ...docAsset,
      approval_status: 'approved',
    });

    render(
      <MediaView
        media={[docAsset]}
        playlists={[] as Playlist[]}
        templates={[] as Template[]}
        onRefresh={vi.fn().mockResolvedValue(undefined)}
        onNotify={vi.fn()}
      />
    );

    expect(screen.getByAltText('Anteprima deck.pptx')).toHaveAttribute(
      'src',
      expect.stringContaining('/api/v1/media/med-doc/thumbnail')
    );
    const select = screen.getByLabelText('Profilo transcodifica deck.pptx');
    expect(select.innerHTML).toContain('office_images');
    expect(screen.getByText('In attesa')).toBeInTheDocument();

    fireEvent.click(screen.getByLabelText('Approva media deck.pptx'));
    await waitFor(() => {
      expect(apiModule.api.updateMediaApproval).toHaveBeenCalledWith('med-doc', 'approved');
    });
  });

  it('DevicesView shows display output telemetry and triggers shell interrupt', async () => {
    vi.spyOn(apiModule.api, 'listDeviceOutputs').mockResolvedValue([
      {
        id: 'out-1',
        workspace_id: 'ws-225',
        device_id: 'dev-225',
        output_port: 'HDMI-1',
        name: 'Lobby Main',
        template_id: 'tpl-1',
        resolution: '1920x1080',
        orientation: 'landscape',
        x_offset: 0,
        y_offset: 0,
        enabled: true,
        connected: true,
        detected_resolution: '3840x2160',
        refresh_hz: 60,
        last_seen_at: '2026-11-29T10:00:00Z',
        created_at: '',
        updated_at: '',
      },
    ]);
    vi.spyOn(apiModule.api, 'getDeviceLogs').mockResolvedValue({
      device_id: 'dev-225',
      subscribed: true,
      entries: [],
    });
    vi.spyOn(apiModule.api, 'interruptDeviceShell').mockResolvedValue({
      status: 'sent',
      device_id: 'dev-225',
    });

    render(
      <DevicesView
        workspace={workspace}
        devices={[device]}
        groups={[]}
        templates={[]}
        tokens={[]}
        canShell={true}
        onRefresh={vi.fn()}
        onNotify={vi.fn()}
      />
    );

    fireEvent.click(screen.getByText('Config Remota'));
    await waitFor(() => {
      expect(screen.getByText('Connessa')).toBeInTheDocument();
      expect(screen.getByText('3840x2160@60Hz')).toBeInTheDocument();
    });

    fireEvent.click(screen.getByLabelText('Terminale e Log Totem Lobby'));
    fireEvent.click(screen.getByLabelText('Interrompi shell Totem Lobby'));
    await waitFor(() => {
      expect(apiModule.api.interruptDeviceShell).toHaveBeenCalledWith('dev-225', undefined);
    });
  });

  it('AuthDashboardsView copies origin-qualified proxy URL and DoohCampaignsView passes tags/filters', async () => {
    vi.spyOn(apiModule.api, 'listAuthWebSources').mockResolvedValue([
      {
        id: 'aw-1',
        workspace_id: 'ws-225',
        name: 'Grafana Ops',
        target_url: 'https://grafana.internal/d/ops',
        mode: 'proxy',
        auth_type: 'bearer',
        has_secret: true,
        enabled: true,
        refresh_interval_s: 300,
        viewport_width: 1920,
        viewport_height: 1080,
        created_at: '',
        updated_at: '',
      },
    ]);
    const notifyAuth = vi.fn();
    render(<AuthDashboardsView onNotify={notifyAuth} onRefresh={vi.fn()} />);

    await waitFor(() => expect(screen.getByText('Grafana Ops')).toBeInTheDocument());
    fireEvent.click(screen.getByRole('button', { name: 'Copia Proxy URL' }));
    await waitFor(() => {
      expect(notifyAuth).toHaveBeenCalledWith(
        expect.stringMatching(/^Endpoint device proxy copiato: https?:\/\/.*\/api\/v1\/device\/auth-proxy\/aw-1$/)
      );
    });

    vi.spyOn(apiModule.api, 'listDoohCampaigns').mockResolvedValue([]);
    vi.spyOn(apiModule.api, 'listDoohBackfill').mockResolvedValue([]);
    vi.spyOn(apiModule.api, 'getDoohReports').mockResolvedValue({
      total_impressions: 120,
      total_played_ms: 1200000,
      total_estimated_revenue: 42.5,
      campaigns: [
        {
          campaign_id: 'camp-1',
          campaign_name: 'Spring Retail',
          advertiser_id: 'adv-1',
          share_percent: 25,
          impressions: 120,
          total_played_ms: 1200000,
          devices_reached: 4,
          avg_duration_sec: 10,
          pacing_pct: 96.4,
          estimated_revenue: 42.5,
        },
      ],
    });
    vi.spyOn(apiModule.api, 'compileDoohLoop').mockResolvedValue({
      items: [],
      report: {
        total_slots: 10,
        editorial_slots: 0,
        unfilled_backfill_slots: 10,
        adjacency_violations: 0,
        campaigns: [],
      },
    });

    render(<DoohCampaignsView media={[]} playlists={[]} onNotify={vi.fn()} onRefresh={vi.fn()} />);

    await waitFor(() => {
      expect(screen.getByText('96.4%')).toBeInTheDocument();
      expect(screen.getByText('€42.50')).toBeInTheDocument();
    });

    fireEvent.change(screen.getByLabelText('Device Tags Compilatore Loop'), {
      target: { value: 'lobby, outdoor' },
    });
    fireEvent.click(screen.getByRole('button', { name: 'Compila Loop SoV' }));
    await waitFor(() => {
      expect(apiModule.api.compileDoohLoop).toHaveBeenCalledWith(
        expect.objectContaining({
          device_tags: ['lobby', 'outdoor'],
        })
      );
    });

    fireEvent.change(screen.getByLabelText('Filtro Device Tag Report'), {
      target: { value: 'outdoor' },
    });
    fireEvent.click(screen.getByRole('button', { name: 'Applica Filtri Report' }));
    await waitFor(() => {
      expect(apiModule.api.getDoohReports).toHaveBeenLastCalledWith({ device_tag: 'outdoor' });
    });
  });

  it('PluginStoreView enforces per-modal iframe nonce on postMessage config save', async () => {
    vi.spyOn(apiModule.api, 'updatePluginConfig').mockResolvedValue({} as never);
    render(
      <PluginStoreView
        catalog={[]}
        installed={[
          {
            id: 'com.whysignage.ha',
            name: 'Home Assistant',
            version: '1.0.0',
            author: 'WhySignage',
            license: 'MIT',
            verified_official: true,
            config_json: '{"broker":"mqtt://localhost"}',
            enabled: true,
            installed_at: '',
            manifest_json: JSON.stringify({
              id: 'com.whysignage.ha',
              layers: { dashboard_ui: { entrypoint: 'dashboard/index.html', height_px: 300 } },
            }),
          },
        ]}
        onRefresh={vi.fn().mockResolvedValue(undefined)}
        onNotify={vi.fn()}
      />
    );

    fireEvent.click(screen.getByRole('button', { name: /Configura/i }));
    const iframe = screen.getByTitle('Configurazione Home Assistant') as HTMLIFrameElement;
    const srcUrl = new URL(iframe.src, window.location.origin);
    const nonce = srcUrl.searchParams.get('nonce');
    expect(nonce).toBeTruthy();

    // Reject missing or forged nonce even from same origin
    await act(async () => {
      window.dispatchEvent(
        new MessageEvent('message', {
          origin: window.location.origin,
          data: { type: 'whysignage:save_config', nonce: 'wrong-nonce', config: { pwned: true } },
        })
      );
    });
    expect(apiModule.api.updatePluginConfig).not.toHaveBeenCalled();

    // Accept exact modal nonce
    await act(async () => {
      window.dispatchEvent(
        new MessageEvent('message', {
          origin: window.location.origin,
          data: { type: 'whysignage:save_config', nonce, config: { host: 'hass.local' } },
        })
      );
    });
    await waitFor(() => {
      expect(apiModule.api.updatePluginConfig).toHaveBeenCalledWith('com.whysignage.ha', {
        host: 'hass.local',
      });
    });
  });

  it('App hides unauthorized sidebar navigation items based on RBAC permissions', async () => {
    apiModule.setStoredToken('tok-rbac');
    vi.spyOn(apiModule.api, 'authStatus').mockResolvedValue({ needs_setup: false });
    vi.spyOn(apiModule.api, 'getWorkspace').mockResolvedValue(workspace);
    vi.spyOn(apiModule.api, 'listDevices').mockResolvedValue([device]);
    vi.spyOn(apiModule.api, 'listGroups').mockResolvedValue([]);
    vi.spyOn(apiModule.api, 'listMedia').mockResolvedValue([]);
    vi.spyOn(apiModule.api, 'listTemplates').mockResolvedValue([]);
    vi.spyOn(apiModule.api, 'listPlaylists').mockResolvedValue([]);
    vi.spyOn(apiModule.api, 'listEnrollmentTokens').mockResolvedValue([]);
    vi.spyOn(apiModule.api, 'listAuditLogs').mockResolvedValue([]);
    vi.spyOn(apiModule.api, 'authMe').mockResolvedValue({
      user: {
        id: 'u-viewer',
        workspace_id: 'ws-225',
        email: 'media@corp.local',
        name: 'Media Viewer',
        role: 'viewer',
        locale: 'it',
      },
      permissions: ['media.read'],
    } as never);
    vi.spyOn(apiModule.api, 'listAllPermissions').mockResolvedValue([]);
    vi.spyOn(apiModule.api, 'listRoles').mockResolvedValue([]);
    vi.spyOn(apiModule.api, 'listUsers').mockResolvedValue([]);
    vi.spyOn(apiModule.api, 'listApprovals').mockResolvedValue([]);
    vi.spyOn(apiModule.api, 'listWebhooks').mockResolvedValue([]);
    vi.spyOn(apiModule.api, 'listOverrides').mockResolvedValue([]);
    vi.spyOn(apiModule.api, 'getFleetMap').mockResolvedValue({ type: 'FeatureCollection', features: [] });
    vi.spyOn(apiModule.api, 'searchPluginStore').mockResolvedValue([]);
    vi.spyOn(apiModule.api, 'listInstalledPlugins').mockResolvedValue([]);
    vi.spyOn(apiModule.api, 'listProofOfPlay').mockResolvedValue([]);
    vi.spyOn(apiModule.api, 'getInteractionAnalytics').mockResolvedValue(null as never);
    vi.spyOn(apiModule.api, 'listOTAReleases').mockResolvedValue([]);
    vi.spyOn(apiModule.api, 'getPublicBranding').mockResolvedValue(null as never);
    vi.spyOn(apiModule.api, 'listDataBoundSources').mockResolvedValue([]);
    vi.spyOn(apiModule.api, 'listWayfinderBuildings').mockResolvedValue([]);
    vi.spyOn(apiModule.api, 'listTemplateSchedules').mockResolvedValue([]);
    vi.spyOn(apiModule.api, 'listTranscodeJobs').mockResolvedValue([]);

    render(<App />);

    await waitFor(() => expect(screen.getAllByText('Libreria Media').length).toBeGreaterThan(0));
    expect(screen.queryByText('Enterprise & AI')).toBeNull();
    expect(screen.queryByText('Governance')).toBeNull();
    expect(screen.queryByText('Plugin Store')).toBeNull();
  });
});
