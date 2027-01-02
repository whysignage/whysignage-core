import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import App from '../App';
import { api, setStoredToken } from '../api';
import { AuthView } from '../components/AuthView';

vi.mock('react-konva', () => ({
  Stage: ({ children }: { children?: React.ReactNode }) => <div>{children}</div>,
  Layer: ({ children }: { children?: React.ReactNode }) => <div>{children}</div>,
  Rect: () => null,
  Line: () => null,
  Circle: () => null,
  Text: ({ text }: { text: string }) => <span>{text}</span>,
}));

describe('v2.14 domain-scoped SSO, user locale sync, and WS notifications', () => {
  const originalFetch = globalThis.fetch;
  const originalWebSocket = globalThis.WebSocket;

  beforeEach(() => {
    vi.clearAllMocks();
    localStorage.clear();
  });

  afterEach(() => {
    globalThis.fetch = originalFetch;
    globalThis.WebSocket = originalWebSocket;
    vi.restoreAllMocks();
  });

  it('calls api.getPublicBranding with host from AuthView', async () => {
    const spyBrand = vi.spyOn(api, 'getPublicBranding').mockResolvedValue(null as never);

    render(<AuthView needsSetup={false} onAuthenticated={vi.fn()} />);

    await waitFor(() => {
      expect(spyBrand).toHaveBeenCalledWith(window.location.hostname);
    });
  });

  async function renderEasyConsole() {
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
        id: 'usr-en-1',
        workspace_id: 'ws-1',
        email: 'en@whysignage.test',
        name: 'English Admin',
        role: 'super_admin',
        locale: 'en',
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

    await waitFor(() => expect(screen.getByLabelText('Language')).toHaveValue('en'));
    expect(document.documentElement.lang).toBe('en');

    return () => latestWs;
  }

  it('keeps the playlist draft when switching modes in the console', async () => {
    await renderEasyConsole();
    vi.spyOn(api, 'updateAuthMe').mockResolvedValue({user:{id:'usr-en-1',workspace_id:'ws-1',role:'super_admin',locale:'en',ui_mode:'pro'},permissions:['*']} as never);
    fireEvent.click(screen.getAllByText('Playlists')[0]);
    fireEvent.click(screen.getAllByText('New playlist')[0]);
    const input = document.querySelector<HTMLInputElement>('input[id$="-web-url"]')!;
    fireEvent.change(input, {target:{value:'https://vimeo.com/123456'}});
    fireEvent.click(screen.getByLabelText('Settings'));
    fireEvent.click(screen.getByText('Advanced Mode'));
    await waitFor(() => expect(document.querySelector('output')?.textContent).toContain('123456'));
    expect(input.isConnected).toBe(true);
    expect(input.value).toBe('https://vimeo.com/123456');
  });

  it('syncs user.locale from authMe on authenticated load and surfaces real-time WS event toasts', async () => {
    const latestWs = (await renderEasyConsole())();
    await waitFor(() => expect(latestWs?.onmessage).toBeTruthy());

    await act(async () => {
      latestWs!.onmessage!(
        new MessageEvent('message', {
          data: JSON.stringify({
            type: 'emergency_alert',
            payload: { headline: 'Evacuazione Ala Nord' },
          }),
        })
      );
    });
    expect(screen.getByRole('status')).toHaveTextContent('EMERGENZA CAP: Evacuazione Ala Nord');

    await act(async () => {
      latestWs!.onmessage!(
        new MessageEvent('message', {
          data: JSON.stringify({
            type: 'device_offline',
            payload: { name: 'Totem Hall' },
          }),
        })
      );
    });
    expect(screen.getByRole('status')).toHaveTextContent('Dispositivo offline: Totem Hall');

    await act(async () => {
      latestWs!.onmessage!(
        new MessageEvent('message', {
          data: JSON.stringify({
            type: 'plugin_event',
            payload: { plugin_id: 'com.acme.sensor', event: 'threshold_hit' },
          }),
        })
      );
    });
    expect(screen.getByRole('status')).toHaveTextContent(
      'Evento plugin com.acme.sensor: threshold_hit'
    );

    await act(async () => {
      latestWs!.onmessage!(
        new MessageEvent('message', {
          data: JSON.stringify({
            type: 'trigger_fired',
            payload: { name: 'Allarme Ingresso' },
          }),
        })
      );
    });
    expect(screen.getByRole('status')).toHaveTextContent('Trigger attivato: Allarme Ingresso');
  });
});
