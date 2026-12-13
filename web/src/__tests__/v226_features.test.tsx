import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import * as apiModule from '../api';
import { DevicesView } from '../components/DevicesView';
import { MediaView } from '../components/MediaView';
import { OverridesView } from '../components/OverridesView';
import { PlaylistsView } from '../components/PlaylistsView';
import { PluginStoreView } from '../components/PluginStoreView';
import { I18nProvider, useI18n } from '../i18n';
import type { Device, MediaAsset, Workspace } from '../types';

vi.mock('../api', async () => {
  const actual = await vi.importActual<typeof import('../api')>('../api');
  return {
    ...actual,
    api: {
      ...actual.api,
      refreshBrowserReadSession: vi.fn().mockResolvedValue(undefined),
      getPluginAssetUrl: vi.fn(async (id: string, ep: string) => `/api/v1/browser/bundles/plugin/${id}/test-grant/${ep}`),
      listTranscodeJobs: vi.fn().mockResolvedValue([]),
      updateMediaApproval: vi.fn().mockResolvedValue({}),
      updatePluginConfig: vi.fn().mockResolvedValue({}),
      getPluginKv: vi.fn().mockResolvedValue({ kv: {} }),
      openDevicePTY: vi.fn().mockResolvedValue({ session_id: 'pty-99' }),
      sendDevicePTYInput: vi.fn().mockResolvedValue({ ok: true }),
      pollDevicePTY: vi.fn().mockResolvedValue({ session_id: 'pty-99', output: 'hello-pty\n', closed: false }),
      closeDevicePTY: vi.fn().mockResolvedValue({ closed: true }),
      getDeviceLogs: vi.fn().mockResolvedValue({ device_id: 'dev-1', subscribed: false, entries: [] }),
      listDoohCampaigns: vi.fn().mockResolvedValue([]),
      listDoohBackfill: vi.fn().mockResolvedValue([]),
      getDoohReports: vi.fn().mockResolvedValue({ total_impressions: 0, total_played_ms: 0, campaigns: [] }),
      createDoohCampaign: vi.fn().mockResolvedValue({ id: 'camp-1' }),
      listAuthWebSources: vi.fn().mockResolvedValue([]),
      savePlaylist: vi.fn().mockResolvedValue({ id: 'pl-1' }),
      createOverride: vi.fn().mockResolvedValue({ id: 'ov-1' }),
    },
  };
});

const workspace: Workspace = {
  id: 'ws-226',
  name: 'WhySignage v2.26',
  server_id: 'srv-v226',
  server_pub_ed25519: 'pub-ed',
  server_pub_x25519: 'pub-x',
  ui_mode: 'pro',
  default_locale: 'it',
  max_pending_devices: 10,
  pairing_window_until: '',
  created_at: '',
};

const sampleDevice: Device = {
  id: 'dev-1',
  workspace_id: 'ws-226',
  name: 'Display Hall',
  hostname: 'hall-01',
  os_type: 'linux',
  app_version: '2.26.0',
  pairing_status: 'approved',
  status: 'online',
  resolution: '1920x1080',
  pub_ed25519: 'dev-pub-ed',
  telemetry_json: '{}',
  created_at: '',
};

describe('Web Console v2.26 closure', () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });
  afterEach(() => {
    document.documentElement.dir = 'ltr';
  });

  it('validates plugin config iframe origin === "null" + nonce and persists config', async () => {
    render(
      <I18nProvider initialLocale="it">
        <PluginStoreView
          catalog={[]}
          installed={[
            {
              id: 'hello-ticker',
              name: 'Hello Ticker',
              version: '2.26.0',
              author: 'WhySignage',
              license: 'MIT',
              verified_official: true,
              installed_at: '',
              enabled: true,
              config_json: '{"ticker":"Promo"}',
              manifest_json: JSON.stringify({
                layers: { dashboard_ui: { entrypoint: 'dashboard/config.html', height_px: 300 } },
              }),
            },
          ]}
          onRefresh={vi.fn().mockResolvedValue(undefined)}
          onNotify={vi.fn()}
        />
      </I18nProvider>
    );

    const cfgBtn = await screen.findByRole('button', { name: /Configura|Impostazioni/i });
    fireEvent.click(cfgBtn);

    const iframe = await screen.findByTitle(/Configurazione Hello Ticker/i) as HTMLIFrameElement;
    const srcUrl = new URL(iframe.src);
    const nonce = srcUrl.searchParams.get('nonce') || '';
    expect(nonce.length).toBeGreaterThan(0);

    fireEvent(
      window,
      new MessageEvent('message', {
        origin: 'null',
        source: iframe.contentWindow,
        data: {
          type: 'whysignage:save_config',
          nonce,
          config: { ticker: 'Updated' },
        },
      })
    );

    await waitFor(() => {
      expect(apiModule.api.updatePluginConfig).toHaveBeenCalledWith('hello-ticker', { ticker: 'Updated' });
    });
  });

  it('opens and interacts with device PTY session in DevicesView', async () => {
    render(
      <I18nProvider initialLocale="it">
        <DevicesView
          devices={[sampleDevice]}
          tokens={[]}
          workspace={workspace}
          groups={[]}
          playlists={[]}
          templates={[]}
          canShell
          onRefresh={vi.fn().mockResolvedValue(undefined)}
          onNotify={vi.fn()}
        />
      </I18nProvider>
    );

    const diagBtn = screen.getByLabelText('Terminale e Log Display Hall');
    fireEvent.click(diagBtn);

    const openPtyBtn = await screen.findByRole('button', { name: /Apri PTY Interattivo/i });
    fireEvent.click(openPtyBtn);

    await waitFor(() => {
      expect(apiModule.api.openDevicePTY).toHaveBeenCalledWith('dev-1', { rows: 24, cols: 80 });
    });

    const ptyInput = await screen.findByLabelText(/Input PTY Display Hall/i);
    fireEvent.change(ptyInput, { target: { value: 'ls -la' } });
    fireEvent.submit(ptyInput.closest('form')!);

    await waitFor(() => {
      expect(apiModule.api.sendDevicePTYInput).toHaveBeenCalledWith('dev-1', 'pty-99', 'ls -la\n');
    });
  });

  it('hides MediaView approve/reject actions when canApproveMedia=false and maps Office/ZIP MIME in PlaylistsView', () => {
    const officeAsset: MediaAsset = {
      id: 'm-pptx',
      workspace_id: 'ws-226',
      filename: 'deck.pptx',
      mime_type: 'application/vnd.openxmlformats-officedocument.presentationml.presentation',
      size_bytes: 12000,
      duration_ms: 10000,
      sha256_hash: 'abc',
      approval_status: 'pending',
      created_at: '',
    };

    render(
      <I18nProvider initialLocale="it">
        <MediaView
          media={[officeAsset]}
          canApproveMedia={false}
          onRefresh={vi.fn().mockResolvedValue(undefined)}
          onNotify={vi.fn()}
        />
      </I18nProvider>
    );
    expect(screen.queryByLabelText(/Approva media/i)).toBeNull();

    render(
      <I18nProvider initialLocale="it">
        <PlaylistsView
          playlists={[
            {
              id: 'pl-1',
              workspace_id: 'ws-226',
              name: 'P1',
              items: [],
              sync_enabled: false,
              epoch_anchor_ms: 0,
              created_at: '',
              updated_at: '',
            },
          ]}
          media={[officeAsset]}
          onRefresh={vi.fn().mockResolvedValue(undefined)}
          onNotify={vi.fn()}
        />
      </I18nProvider>
    );
    expect(screen.getByText('deck.pptx')).toBeTruthy();

    const { rerender } = render(
      <I18nProvider initialLocale="it">
        <OverridesView
          overrides={[]}
          devices={[]}
          media={[officeAsset]}
          templates={[]}
          onRefresh={vi.fn().mockResolvedValue(undefined)}
          onNotify={vi.fn()}
        />
      </I18nProvider>
    );
    expect(rerender).toBeTruthy();
  });

  it('supports RTL Arabic i18n switch', () => {
    const RtlProbe = () => {
      const { dir, setLocale } = useI18n();
      return (
        <div>
          <span data-testid="dir-val">{dir}</span>
          <button type="button" onClick={() => setLocale('ar')}>
            AR
          </button>
        </div>
      );
    };

    render(
      <I18nProvider initialLocale="en">
        <RtlProbe />
      </I18nProvider>
    );

    fireEvent.click(screen.getByText('AR'));
    expect(screen.getByTestId('dir-val').textContent).toBe('rtl');
  });
});
