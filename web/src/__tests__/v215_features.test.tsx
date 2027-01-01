import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import App from '../App';
import { api, setStoredToken } from '../api';
import { FleetMapView } from '../components/FleetMapView';
import { PluginStoreView } from '../components/PluginStoreView';
import type { FleetMapFeature } from '../types';

vi.mock('react-konva', () => ({
  Stage: ({ children }: { children?: React.ReactNode }) => <div>{children}</div>,
  Layer: ({ children }: { children?: React.ReactNode }) => <div>{children}</div>,
  Rect: () => null,
  Line: () => null,
  Circle: () => null,
  Text: ({ text }: { text: string }) => <span>{text}</span>,
}));

describe('v2.15 registry 1-click install, app telemetry UI, and plugin_event name parity', () => {
  const originalWebSocket = globalThis.WebSocket;

  beforeEach(() => {
    vi.clearAllMocks();
    localStorage.clear();
  });

  afterEach(() => {
    globalThis.WebSocket = originalWebSocket;
    vi.restoreAllMocks();
  });

  it('installs verified external registry plugins with the exact signed registry envelope and ZIP digest via api.installRegistryPlugin', async () => {
    const spyVerify = vi.spyOn(api, 'verifyPluginRegistry').mockResolvedValue({
      version: 1,
      generated_at_utc: '2026-11-28T21:00:00Z',
      plugins: [
        {
          id: 'com.acme.remotezip',
          name: 'Remote Zip Widget',
          version: '1.4.0',
          description: 'Signed zip bundle',
          author: 'Acme',
          license: 'MIT',
          categories: ['widgets'],
          verified_official: true,
          changelog: 'v1.4.0 release',
          download_url: 'https://plugins.acme.test/remotezip-1.4.0.zip',
          zip_sha256: 'deadbeef1234',
          manifest: { id: 'com.acme.remotezip', name: 'Remote Zip Widget' },
        },
      ],
    });
    const spyRegInstall = vi.spyOn(api, 'installRegistryPlugin').mockResolvedValue({
      id: 'com.acme.remotezip',
      name: 'Remote Zip Widget',
      version: '1.4.0',
      author: 'Acme',
      license: 'MIT',
      verified_official: true,
      enabled: true,
      config_json: '{}',
      installed_at: '2026-11-28T21:00:00Z',
    });
    const spyLegacyInstall = vi.spyOn(api, 'installPlugin');

    render(
      <PluginStoreView
        catalog={[]}
        installed={[]}
        onRefresh={vi.fn().mockResolvedValue(undefined)}
        onNotify={vi.fn()}
      />
    );

    fireEvent.click(screen.getByText('Verifica Registry Firmato'));
    fireEvent.change(screen.getByLabelText('Registry Envelope JSON'), {
      target: {
        value: JSON.stringify({
          registry_bytes_b64: 'e30=',
          signature_b64: 'AAAA',
          publisher_public_key_b64: 'BBBB',
        }),
      },
    });
    fireEvent.click(screen.getByText('Verifica & Carica Catalogo'));

    await waitFor(() => expect(spyVerify).toHaveBeenCalled());
    await waitFor(() => expect(screen.getByText('Remote Zip Widget')).toBeInTheDocument());

    fireEvent.click(screen.getByRole('button', { name: /^Installa\b/i }));

    await waitFor(() =>
      expect(spyRegInstall).toHaveBeenCalledWith({
        plugin_id: 'com.acme.remotezip',
        download_url: 'https://plugins.acme.test/remotezip-1.4.0.zip',
        zip_sha256: 'deadbeef1234',
        verified_official: true,
        signed_registry: {
          registry_bytes_b64: 'e30=',
          signature_b64: 'AAAA',
          publisher_public_key_b64: 'BBBB',
        },
      })
    );
    expect(spyLegacyInstall).not.toHaveBeenCalled();
  });

  it('displays cache sync counts and decode error telemetry in FleetMapView', () => {
    const feat: FleetMapFeature = {
      type: 'Feature',
      geometry: { type: 'Point', coordinates: [9.19, 45.4642] },
      properties: {
        device_id: 'dev-tel-1',
        name: 'Totem Centrale',
        os_type: 'macos',
        status: 'online',
        health_color: 'yellow',
        warnings: ['decode_errors', 'cache_pending'],
        location_label: 'Milano',
        has_gps: true,
        ota_channel: 'stable',
        template_id: 'tpl-1',
        last_heartbeat: '2026-11-28T21:50:00Z',
        last_screenshot_at: '',
        telemetry: {
          cpu_percent: 18.2,
          memory_free_mb: 3200,
          disk_free_mb: 12000,
          app_version: '2.15.0',
          cached_assets: 2,
          total_assets: 5,
          cache_status: 'syncing',
          decode_errors: 3,
          last_decode_error: 'ffdec h264 error',
        },
      },
    };

    render(
      <FleetMapView
        features={[feat]}
        onRefresh={vi.fn().mockResolvedValue(undefined)}
        onNotify={vi.fn()}
      />
    );

    expect(screen.getByText('App: v2.15.0')).toBeInTheDocument();
    expect(screen.getByText('Cache: 2/5 (syncing)')).toBeInTheDocument();
    expect(screen.getByText('Errori decodifica: 3')).toBeInTheDocument();
    expect(screen.getByText('Ultimo errore: ffdec h264 error')).toBeInTheDocument();
  });

  it('surfaces msg.payload.name for WASM plugin_event frames in App WS toast', async () => {
    setStoredToken('jwt-test-token');

    vi.spyOn(api, 'refreshBrowserReadSession').mockResolvedValue(undefined);
    vi.spyOn(api, 'authStatus').mockResolvedValue({ needs_setup: false } as never);
    vi.spyOn(api, 'getWorkspace').mockResolvedValue({
      id: 'ws-1',
      name: 'Studio Demo',
      server_id: 'srv-1111',
      ui_mode: 'easy',
      default_locale: 'it',
      server_pub_ed25519: 'pub1',
      server_pub_x25519: 'pub2',
      max_pending_devices: 10,
      created_at: '2026-11-28T00:00:00Z',
    });
    vi.spyOn(api, 'listDevices').mockResolvedValue([]);
    vi.spyOn(api, 'listGroups').mockResolvedValue([]);
    vi.spyOn(api, 'listMedia').mockResolvedValue([]);
    vi.spyOn(api, 'listTemplates').mockResolvedValue([]);
    vi.spyOn(api, 'listPlaylists').mockResolvedValue([]);
    vi.spyOn(api, 'listEnrollmentTokens').mockResolvedValue([]);
    vi.spyOn(api, 'listAuditLogs').mockResolvedValue([]);
    vi.spyOn(api, 'authMe').mockResolvedValue({
      user: {
        id: 'usr-it-1',
        workspace_id: 'ws-1',
        email: 'it@whysignage.test',
        name: 'Admin',
        role: 'super_admin',
        locale: 'it',
      },
      permissions: ['*'],
    } as never);
    vi.spyOn(api, 'listAllPermissions').mockResolvedValue([]);
    vi.spyOn(api, 'listRoles').mockResolvedValue([]);
    vi.spyOn(api, 'listUsers').mockResolvedValue([]);
    vi.spyOn(api, 'listApprovals').mockResolvedValue([]);
    vi.spyOn(api, 'listWebhooks').mockResolvedValue([]);
    vi.spyOn(api, 'listOverrides').mockResolvedValue([]);
    vi.spyOn(api, 'getFleetMap').mockResolvedValue({ type: 'FeatureCollection', features: [] });
    vi.spyOn(api, 'searchPluginStore').mockResolvedValue([]);
    vi.spyOn(api, 'listInstalledPlugins').mockResolvedValue([]);
    vi.spyOn(api, 'listProofOfPlay').mockResolvedValue([]);
    vi.spyOn(api, 'getInteractionAnalytics').mockResolvedValue(null as never);
    vi.spyOn(api, 'listOTAReleases').mockResolvedValue([]);
    vi.spyOn(api, 'getPublicBranding').mockResolvedValue(null as never);
    vi.spyOn(api, 'listDataBoundSources').mockResolvedValue([]);
    vi.spyOn(api, 'listWayfinderBuildings').mockResolvedValue([]);
    vi.spyOn(api, 'listTemplateSchedules').mockResolvedValue([]);

    let latestWs: { onmessage: ((ev: MessageEvent) => void) | null; close: () => void } | null = null;
    class FakeWebSocket {
      onopen: (() => void) | null = null;
      onclose: (() => void) | null = null;
      onmessage: ((ev: MessageEvent) => void) | null = null;
      constructor() {
        // eslint-disable-next-line @typescript-eslint/no-this-alias
        latestWs = this;
        setTimeout(() => this.onopen?.(), 0);
      }
      close() {}
    }
    globalThis.WebSocket = FakeWebSocket as unknown as typeof WebSocket;

    render(<App />);

    await waitFor(() => expect(latestWs?.onmessage).toBeTruthy());

    await act(async () => {
      latestWs!.onmessage!(
        new MessageEvent('message', {
          data: JSON.stringify({
            type: 'plugin_event',
            payload: { plugin_id: 'com.acme.wasm', name: 'sensor_alert' },
          }),
        })
      );
    });
    expect(screen.getByRole('status')).toHaveTextContent(
      'Evento plugin com.acme.wasm: sensor_alert'
    );
  });
});
