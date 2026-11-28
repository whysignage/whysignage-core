import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { DevicesView } from '../components/DevicesView';
import { EnterpriseView } from '../components/EnterpriseView';
import { PluginStoreView } from '../components/PluginStoreView';
import { ProfileModal } from '../components/ProfileModal';
import { api } from '../api';

vi.mock('../api', async () => {
  const actual = await vi.importActual<typeof import('../api')>('../api');
  return {
    ...actual,
    api: {
      ...actual.api,
      installPlugin: vi.fn().mockResolvedValue({ id: 'ext-ticker', version: '2.0.0' }),
      sendDeviceCommand: vi.fn().mockResolvedValue({ status: 'sent', message: 'Comando riavvio inviato' }),
      bulkDevices: vi.fn().mockResolvedValue({
        action: 'reboot',
        updated: ['dev-1'],
        skipped_locked: [],
        dispatched_ws: 1,
      }),
      listTenants: vi.fn().mockResolvedValue([
        { id: 'ws-1', name: 'Cliente Alpha', server_id: 'srv-1', device_count: 3, user_count: 2 },
        { id: 'ws-2', name: 'Cliente Beta', server_id: 'srv-2', device_count: 8, user_count: 4 },
      ]),
      createTenant: vi.fn().mockResolvedValue({ id: 'ws-3', name: 'Tenant HE', server_id: 'srv-3' }),
      getPublicBranding: vi.fn().mockResolvedValue({
        workspace_id: 'ws-1',
        domain: '',
        brand_name: 'WhySignage',
        subtitle: 'Open-Source Multi-Zone Digital Signage',
        logo_url: '',
        primary_color: '#6366f1',
        hide_powered_by: false,
      }),
      listSsoProviders: vi.fn().mockResolvedValue([]),
      getEnterpriseLicense: vi.fn().mockResolvedValue(null),
      getEdgeAiSummary: vi.fn().mockResolvedValue(null),
      getBillingSummary: vi.fn().mockResolvedValue({
        total_tenants: 2,
        total_mrr_cents: 14800,
        tenants: [
          {
            workspace_id: 'ws-1',
            name: 'Cliente Alpha',
            server_id: 'srv-1',
            plan_tier: 'pro',
            device_count: 3,
            max_devices: 25,
            storage_used_mb: 120,
            max_storage_mb: 10240,
            user_count: 2,
            max_users: 10,
            monthly_price_cents: 4900,
            billing_email: 'alpha@cliente.it',
            billing_status: 'active',
          },
          {
            workspace_id: 'ws-2',
            name: 'Cliente Beta',
            server_id: 'srv-2',
            plan_tier: 'enterprise',
            device_count: 8,
            max_devices: 100,
            storage_used_mb: 500,
            max_storage_mb: 51200,
            user_count: 4,
            max_users: 40,
            monthly_price_cents: 9900,
            billing_email: 'fatture@beta.it',
            billing_status: 'trial',
          },
        ],
      }),
      updateTenantQuota: vi.fn().mockResolvedValue({ workspace_id: 'ws-2' }),
      updateAuthMe: vi.fn().mockResolvedValue({
        user: {
          id: 'u-1',
          workspace_id: 'ws-1',
          email: 'admin@whysignage.com',
          name: 'Admin',
          role: 'super_admin',
          locale: 'he',
        },
        permissions: ['*'],
      }),
    },
  };
});

describe('v2.11 Web UI upgrades, reboot, reseller billing & profile HE', () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  it('PluginStoreView offers 1-click upgrade to newer catalog/registry version with full manifest', async () => {
    const onRefresh = vi.fn().mockResolvedValue(undefined);
    const onNotify = vi.fn();
    const manifestV2 = {
      id: 'ext-ticker',
      name: 'Ticker Pro',
      version: '2.0.0',
      layers: { client_widget: { entrypoint: 'index.html' } },
    };

    render(
      <PluginStoreView
        catalog={[
          {
            id: 'ext-ticker',
            name: 'Ticker Pro',
            version: '2.0.0',
            author: 'WhySignage',
            license: 'MIT',
            verified_official: true,
            categories: ['widgets'],
            description: 'Live ticker',
            changelog: 'v2.0.0 speedups',
            manifest: manifestV2,
          },
        ]}
        installed={[
          {
            id: 'ext-ticker',
            name: 'Ticker Pro',
            version: '1.0.0',
            author: 'WhySignage',
            license: 'MIT',
            verified_official: true,
            enabled: true,
            config_json: '{}',
            installed_at: '',
          },
        ]}
        onRefresh={onRefresh}
        onNotify={onNotify}
      />
    );

    const upgradeBtn = screen.getByRole('button', { name: /Aggiorna a v2\.0\.0/ });
    fireEvent.click(upgradeBtn);

    await waitFor(() =>
      expect(api.installPlugin).toHaveBeenCalledWith({
        plugin_id: 'ext-ticker',
        manifest: manifestV2,
      })
    );
  });

  it('DevicesView dispatches single-device reboot and Bulk Riavvia', async () => {
    const onRefresh = vi.fn().mockResolvedValue(undefined);
    const onNotify = vi.fn();

    render(
      <DevicesView
        workspace={null}
        devices={[
          {
            id: 'dev-1',
            workspace_id: 'ws-1',
            name: 'Totem Ingresso',
            hostname: 'totem-1',
            os_type: 'linux',
            resolution: '1920x1080',
            app_version: '1.6.0',
            pairing_status: 'approved',
            pub_ed25519: 'pk-1',
            group_id: '',
            template_id: '',
            lat: 45.46,
            lng: 9.19,
            location_label: 'Milano',
            last_heartbeat: '2026-11-28T20:00:00Z',
            status: 'online',
            telemetry_json: '{}',
            created_at: '',
          },
        ]}
        groups={[]}
        templates={[]}
        tokens={[]}
        onRefresh={onRefresh}
        onNotify={onNotify}
      />
    );

    fireEvent.click(screen.getByRole('button', { name: 'Riavvia Totem Ingresso' }));
    await waitFor(() => expect(api.sendDeviceCommand).toHaveBeenCalledWith('dev-1', 'reboot'));

    fireEvent.click(screen.getByRole('button', { name: 'Seleziona tutti' }));
    fireEvent.click(screen.getByRole('button', { name: /Bulk Riavvia/ }));

    await waitFor(() =>
      expect(api.bulkDevices).toHaveBeenCalledWith(
        expect.objectContaining({
          device_ids: ['dev-1'],
          action: 'reboot',
        })
      )
    );
  });

  it('EnterpriseView hydrates tenant quota/billing fields, submits full quota payload, and provisions HE tenant', async () => {
    const onRefresh = vi.fn().mockResolvedValue(undefined);
    const onNotify = vi.fn();

    render(<EnterpriseView onRefresh={onRefresh} onNotify={onNotify} />);

    await waitFor(() =>
      expect((screen.getByLabelText('Email Fatturazione') as HTMLInputElement).value).toBe('alpha@cliente.it')
    );

    fireEvent.change(screen.getByLabelText('Tenant Quota Target'), {
      target: { value: 'ws-2' },
    });

    await waitFor(() =>
      expect((screen.getByLabelText('Email Fatturazione') as HTMLInputElement).value).toBe('fatture@beta.it')
    );
    expect((screen.getByLabelText('Max Utenti') as HTMLInputElement).value).toBe('40');
    expect((screen.getByLabelText('Stato Fatturazione') as HTMLSelectElement).value).toBe('trial');

    fireEvent.change(screen.getByLabelText('Stato Fatturazione'), {
      target: { value: 'active' },
    });
    fireEvent.click(screen.getByRole('button', { name: /Salva Quota & Piano/ }));

    await waitFor(() =>
      expect(api.updateTenantQuota).toHaveBeenCalledWith(
        'ws-2',
        expect.objectContaining({
          max_users: 40,
          billing_email: 'fatture@beta.it',
          billing_status: 'active',
        })
      )
    );

    fireEvent.change(screen.getByPlaceholderText('Nuova organizzazione tenant...'), {
      target: { value: 'Tel Aviv HQ' },
    });
    fireEvent.change(screen.getByLabelText('Lingua Tenant'), {
      target: { value: 'he' },
    });
    fireEvent.click(screen.getByRole('button', { name: /Provision Tenant/ }));

    await waitFor(() =>
      expect(api.createTenant).toHaveBeenCalledWith({ name: 'Tel Aviv HQ', locale: 'he' })
    );
  });

  it('ProfileModal includes Hebrew (he) option and saves locale preference', async () => {
    const onClose = vi.fn();
    const onUpdated = vi.fn();
    const onNotify = vi.fn();

    render(
      <ProfileModal
        user={{
          id: 'u-1',
          workspace_id: 'ws-1',
          email: 'admin@whysignage.com',
          name: 'Admin',
          role: 'super_admin',
          locale: 'it',
        }}
        permissions={['*']}
        onClose={onClose}
        onUpdated={onUpdated}
        onNotify={onNotify}
      />
    );

    expect(screen.getByRole('option', { name: 'עברית (he)' })).toBeInTheDocument();
    fireEvent.change(screen.getByLabelText('Lingua Profilo'), {
      target: { value: 'he' },
    });
    fireEvent.click(screen.getByRole('button', { name: /Salva Profilo/ }));

    await waitFor(() =>
      expect(api.updateAuthMe).toHaveBeenCalledWith(
        expect.objectContaining({ locale: 'he' })
      )
    );
    expect(onUpdated).toHaveBeenCalledWith(expect.objectContaining({ locale: 'he' }));
  });
});
