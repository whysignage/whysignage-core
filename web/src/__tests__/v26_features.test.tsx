import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { GovernanceView } from '../components/GovernanceView';
import { PluginStoreView } from '../components/PluginStoreView';
import { TriggersIntegrationsView } from '../components/TriggersIntegrationsView';
import { api } from '../api';

vi.mock('../api', async () => {
  const actual = await vi.importActual<typeof import('../api')>('../api');
  return {
    ...actual,
    api: {
      ...actual.api,
      createWebhook: vi.fn().mockResolvedValue({ id: 'whk-new' }),
      testWebhook: vi.fn().mockResolvedValue({ status: 'sent', channel: 'slack', http_status: 200 }),
      listTriggers: vi.fn().mockResolvedValue([
        {
          id: 'trg-1',
          name: 'whysignage/triggers/door',
          source_type: 'mqtt',
          hmac_secret: 'test-hmac-aaaa',
          zone_id: 'main',
          media_type: 'web',
          url: 'https://welcome.local',
          duration_sec: 45,
          priority: 2,
          enabled: true,
          created_at: '2026-11-28T10:00:00Z',
        },
      ]),
      createTrigger: vi.fn().mockResolvedValue({ id: 'trg-2' }),
      testTrigger: vi.fn().mockResolvedValue({
        status: 'triggered',
        override_id: 'ov-99',
        priority: 2,
        expires_at: '2026-11-28T11:00:00Z',
      }),
      toggleTrigger: vi.fn().mockResolvedValue({ id: 'trg-1', enabled: false }),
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
      verifyPluginRegistry: vi.fn().mockResolvedValue({
        version: 1,
        generated_at_utc: '2026-11-28T12:00:00Z',
        plugins: [
          {
            id: 'ext-ticker',
            name: 'External Live Ticker',
            version: '2.1.0',
            author: 'Partner',
            description: 'Plugin da registry esterno firmato Ed25519',
            categories: ['widgets'],
            license: 'Apache-2.0',
            verified_official: false,
            changelog: 'Initial release',
            manifest: { id: 'ext-ticker', name: 'External Live Ticker', version: '2.1.0' },
          },
        ],
      }),
    },
  };
});

describe('v2.6 Planned Features Closure', () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  it('GovernanceView shows channel badge and triggers webhook test endpoint', async () => {
    const onRefresh = vi.fn().mockResolvedValue(undefined);
    const onNotify = vi.fn();
    render(
      <GovernanceView
        roles={[]}
        users={[]}
        approvals={[]}
        webhooks={[
          {
            id: 'whk-1',
            name: 'SlackOps',
            url: 'https://hooks.slack.com/services/T0/B0/X',
            events: ['approval', 'device_offline', 'emergency'],
            enabled: true,
          },
        ]}
        onRefresh={onRefresh}
        onNotify={onNotify}
      />
    );

    expect(screen.getByText('Slack')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: /Test/i }));
    await waitFor(() => expect(api.testWebhook).toHaveBeenCalledWith('whk-1'));
    expect(onNotify).toHaveBeenCalledWith(expect.stringContaining('HTTP 200'));
  });

  it('TriggersIntegrationsView supports MQTT/HID source selection, test simulate and enable toggle', async () => {
    render(<TriggersIntegrationsView />);

    await waitFor(() => expect(screen.getByText('whysignage/triggers/door')).toBeInTheDocument());

    fireEvent.click(screen.getByRole('button', { name: /Simula/i }));
    await waitFor(() => expect(api.testTrigger).toHaveBeenCalledWith('trg-1'));

    fireEvent.click(screen.getByRole('button', { name: 'Attivo' }));
    await waitFor(() => expect(api.toggleTrigger).toHaveBeenCalledWith('trg-1', false));

    fireEvent.change(screen.getByLabelText('Sorgente Trigger'), { target: { value: 'hid' } });
    fireEvent.click(screen.getByRole('button', { name: /Crea Trigger/i }));
    await waitFor(() =>
      expect(api.createTrigger).toHaveBeenCalledWith(
        expect.objectContaining({ source_type: 'hid' })
      )
    );
  });

  it('PluginStoreView verifies signed external registry and displays installed layer/permission pills', async () => {
    const onRefresh = vi.fn().mockResolvedValue(undefined);
    const onNotify = vi.fn();
    render(
      <PluginStoreView
        catalog={[]}
        installed={[
          {
            id: 'menu-plugin',
            name: 'Menu Board Pro',
            version: '1.2.0',
            author: 'WhySignage',
            license: 'Apache-2.0',
            verified_official: true,
            enabled: true,
            manifest_json: JSON.stringify({
              layers: { dashboard_ui: { entrypoint: 'settings.html' }, client_widget: { entrypoint: 'widget.html' } },
              permissions: ['playlists.read'],
            }),
            config_json: '{}',
            installed_at: '2026-11-28T00:00:00Z',
          },
        ]}
        onRefresh={onRefresh}
        onNotify={onNotify}
      />
    );

    expect(screen.getByText('Dashboard UI')).toBeInTheDocument();
    expect(screen.getByText('Client Widget')).toBeInTheDocument();
    expect(screen.getByText('perm:playlists.read')).toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: /Verifica Registry Firmato/i }));
    fireEvent.change(screen.getByLabelText('Registry Envelope JSON'), {
      target: { value: '{"version":1,"payload_b64":"abc","signature_b64":"def"}' },
    });
    fireEvent.click(screen.getByRole('button', { name: /Verifica & Carica Catalogo/i }));

    await waitFor(() => expect(screen.getByText('External Live Ticker')).toBeInTheDocument());
    expect(screen.getByText('Registry Ed25519')).toBeInTheDocument();
  });
});
