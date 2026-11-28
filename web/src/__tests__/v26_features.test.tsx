import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { EnterpriseView } from '../components/EnterpriseView';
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
          hmac_secret: 'secret-1234567890abcd',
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
      listTenants: vi.fn().mockResolvedValue([]),
      getPublicBranding: vi.fn().mockResolvedValue({
        workspace_id: 'ws-default',
        domain: 'display.acme.it',
        brand_name: 'ACME Signage',
        subtitle: 'Digital Network',
        logo_url: '',
        primary_color: '#2563eb',
        hide_powered_by: false,
      }),
      updateBranding: vi.fn().mockImplementation(async (b) => b),
      listSsoProviders: vi.fn().mockResolvedValue([]),
      createSsoProvider: vi.fn().mockResolvedValue({ id: 'sso-1', kind: 'saml', name: 'Okta', config: {}, enabled: true }),
      getEnterpriseLicense: vi.fn().mockResolvedValue(null),
      activateEnterpriseLicense: vi.fn().mockResolvedValue({
        record: { org_name: 'ACME Corp', tier: 'enterprise', expires_at: '2028-01-01T00:00:00Z' },
        verified: { org_name: 'ACME Corp', tier: 'enterprise' },
      }),
      getEdgeAiSummary: vi.fn().mockResolvedValue(null),
      getBillingSummary: vi.fn().mockResolvedValue(null),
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

  it('EnterpriseView edits custom domain, creates protocol-specific SAML IdP, and activates Ed25519 license', async () => {
    const onRefresh = vi.fn().mockResolvedValue(undefined);
    const onNotify = vi.fn();
    render(<EnterpriseView onRefresh={onRefresh} onNotify={onNotify} />);

    await waitFor(() => expect(screen.getByLabelText('Dominio Custom')).toHaveValue('display.acme.it'));
    fireEvent.change(screen.getByLabelText('Dominio Custom'), { target: { value: 'tv.acme.com' } });
    fireEvent.click(screen.getByRole('button', { name: /Salva White-Label Branding/i }));
    await waitFor(() =>
      expect(api.updateBranding).toHaveBeenCalledWith(
        expect.objectContaining({ domain: 'tv.acme.com' })
      )
    );

    fireEvent.change(screen.getByLabelText('Protocollo SSO'), { target: { value: 'saml' } });
    fireEvent.change(screen.getByLabelText('SAML Entity ID'), { target: { value: 'urn:acme:sp' } });
    fireEvent.change(screen.getByLabelText('SAML IdP Cert PEM'), { target: { value: 'CERT-DATA' } });
    fireEvent.click(screen.getByRole('button', { name: /Aggiungi IdP/i }));
    await waitFor(() =>
      expect(api.createSsoProvider).toHaveBeenCalledWith(
        expect.objectContaining({
          kind: 'saml',
          config: expect.objectContaining({ entity_id: 'urn:acme:sp', idp_cert_pem: 'CERT-DATA' }),
        })
      )
    );

    fireEvent.click(screen.getByRole('button', { name: /Attiva Licenza Ed25519/i }));
    fireEvent.change(screen.getByLabelText('Claims Base64'), { target: { value: 'Y2xhaW1z' } });
    fireEvent.change(screen.getByLabelText('Signature Ed25519 Base64'), { target: { value: 'c2ln' } });
    fireEvent.change(screen.getByLabelText('Public Key Ed25519 Base64'), { target: { value: 'cHVi' } });
    fireEvent.click(screen.getByRole('button', { name: /Verifica & Attiva Licenza/i }));
    await waitFor(() =>
      expect(api.activateEnterpriseLicense).toHaveBeenCalledWith({
        claims_b64: 'Y2xhaW1z',
        signature_b64: 'c2ln',
        public_key_b64: 'cHVi',
      })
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
