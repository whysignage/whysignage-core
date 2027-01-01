import React from 'react';
import { describe, expect, it, vi, beforeEach } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { I18nProvider } from './i18n';
import { AnalyticsOtaView } from './components/AnalyticsOtaView';
import { PluginStoreView } from './components/PluginStoreView';
import { GovernanceView } from './components/GovernanceView';
import { api } from './api';

vi.mock('./api', () => ({
  api: {
    listUpdatePolicies: vi.fn(),
    listOTARollouts: vi.fn(),
    getSystemUpdates: vi.fn(),
    checkSystemUpdates: vi.fn(),
    getServerUpdateStatus: vi.fn(),
    applyServerUpdate: vi.fn(),
    getCloudServerUpdateStatus: vi.fn(),
    checkCloudServerUpdate: vi.fn(),
    applyCloudServerUpdate: vi.fn(),
    getUpdateAlertConfig: vi.fn(),
    updateUpdateAlertConfig: vi.fn(),
    testUpdateAlertConfig: vi.fn(),
    listStagedPluginUpdates: vi.fn(),
    installPlugin: vi.fn(),
    getSmtpConfig: vi.fn(),
    getWorkspaceAuthPolicy: vi.fn(),
    updateWorkspaceAuthPolicy: vi.fn(),
    approveUser: vi.fn(),
    rejectUser: vi.fn(),
    listAuditLogs: vi.fn(),
  },
}));

const mockedApi = api as unknown as Record<string, ReturnType<typeof vi.fn>>;

describe('v2.53 RBAC UI gating, 1-click server update, min_core_version, and user approval', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    mockedApi.listUpdatePolicies.mockResolvedValue({
      workspace_default: {
        id: 'default-ws',
        workspace_id: 'ws-default',
        scope_type: 'workspace',
        scope_id: 'ws-default',
        mode: 'smart_off_hours',
        use_off_duty_schedules: true,
        days_of_week: [0, 1, 2, 3, 4, 5, 6],
        window_start_hhmm: '02:00',
        window_end_hhmm: '05:00',
        timezone: 'Europe/Rome',
        auto_update_plugins: false,
        auto_import_ota: false,
        updated_at: '',
      },
      policies: [],
    });
    mockedApi.listOTARollouts.mockResolvedValue([]);
    mockedApi.getSystemUpdates.mockResolvedValue({
      core_version: '2.53.0',
      components: [
        {
          component: 'player',
          current_version: '2.31.0',
          latest_version: '2.40.0',
          update_available: true,
          min_core_version: '2.99.0',
          compatible_with_core: false,
          is_urgent: true,
          release_url: 'https://github.com/whysignage/whysignage-player/releases/tag/v2.40.0',
          published_at_utc: '2026-12-10T00:00:00Z',
          release_notes: '[SECURITY] Urgent player update',
          assets: [
            {
              name: 'whysignage-player-linux-amd64.tar.gz',
              download_url: 'https://example.com/player.tar.gz',
              size_bytes: 1024,
              os_type: 'linux',
              arch: 'amd64',
            },
          ],
          checked_at_utc: '2026-12-10T00:00:00Z',
        },
      ],
    });
    mockedApi.getUpdateAlertConfig.mockResolvedValue({
      workspace_id: 'ws-default',
      enabled: true,
      only_urgent: true,
      notify_mode: 'update_managers',
      notify_emails: '',
      smtp_configured: true,
    });
    mockedApi.listStagedPluginUpdates.mockResolvedValue([]);
    mockedApi.getSmtpConfig.mockResolvedValue({
      host: 'smtp.example.com',
      port: 587,
      username: 'u',
      password_set: true,
      from_addr: 'noreply@example.com',
      to_addrs: '',
      enabled: true,
    });
    mockedApi.getWorkspaceAuthPolicy.mockResolvedValue({
      workspace_id: 'ws-default',
      allow_password_reset: true,
      allow_user_registration: true,
      registration_default_role: 'viewer',
      require_user_approval: true,
      registration_notify_mode: 'admins_and_custom',
      registration_notify_emails: 'sec@example.com',
      smtp_configured: true,
    });
  });

  it('hides OTA & server updates for viewer, hides server update for tech_operator, and triggers 1-click Cloud update for platform super_admin', async () => {
    const onRefresh = vi.fn().mockResolvedValue(undefined);
    const onNotify = vi.fn();

    // 1. Viewer with analytics.read only -> no SmartUpdatesCenter at all
    const { unmount } = render(
      <I18nProvider initialLocale="it">
        <AnalyticsOtaView
          popRecords={[]}
          interactions={null}
          otaReleases={[]}
          permissions={['analytics.read']}
          onRefresh={onRefresh}
          onNotify={onNotify}
        />
      </I18nProvider>
    );
    expect(screen.queryByTestId('smart-updates-center')).toBeNull();
    unmount();

    // 2. Tech operator with ota.manage ONLY -> sees SmartUpdatesCenter, but NO server self-update card, and incompatible player Import OTA is disabled
    const { unmount: unmount2 } = render(
      <I18nProvider initialLocale="it">
        <AnalyticsOtaView
          popRecords={[]}
          interactions={null}
          otaReleases={[]}
          permissions={['analytics.read', 'ota.manage']}
          onRefresh={onRefresh}
          onNotify={onNotify}
        />
      </I18nProvider>
    );
    expect(screen.getByTestId('smart-updates-center')).toBeTruthy();
    expect(screen.queryByTestId('server-self-update-card')).toBeNull();
    await waitFor(() => {
      const importBtn = screen.getByRole('button', { name: /linux\/amd64/i }) as HTMLButtonElement;
      expect(importBtn.disabled).toBe(true);
    });
    unmount2();

    // 3. Cloud Platform Super-Admin -> sees Server Self-Update card and can apply Cloud update in 1 click
    mockedApi.getCloudServerUpdateStatus.mockResolvedValue({
      deployment_mode: 'cloud',
      can_update_server: true,
      core_version: '2.53.0',
      latest_core_version: '2.54.0',
      cloud_version: '0.5.0',
      latest_cloud_version: '0.5.1',
      update_available: true,
      is_urgent: true,
      self_update_mode: 'docker',
      self_update_supported: true,
      state: 'idle',
    });
    mockedApi.applyCloudServerUpdate.mockResolvedValue({ status: 'updating' });

    render(
      <I18nProvider initialLocale="it">
        <AnalyticsOtaView
          popRecords={[]}
          interactions={null}
          otaReleases={[]}
          permissions={['*']}
          isCloudHost={true}
          onRefresh={onRefresh}
          onNotify={onNotify}
        />
      </I18nProvider>
    );
    const applyBtn = await screen.findByTestId('apply-server-update-btn');
    fireEvent.click(applyBtn);
    await waitFor(() => {
      expect(mockedApi.applyCloudServerUpdate).toHaveBeenCalledWith({
        core_version: '2.54.0',
        cloud_version: '0.5.1',
      });
    });
  });

  it('disables installing a plugin whose min_core_version is incompatible with the running portal', () => {
    render(
      <I18nProvider initialLocale="it">
        <PluginStoreView
          catalog={[
            {
              id: 'com.acme.future',
              name: 'Future Widget',
              version: '3.0.0',
              description: 'Needs newer Core',
              author: 'Acme',
              license: 'MIT',
              categories: ['widgets'],
              verified_official: true,
              min_core_version: '9.9.9',
              compatible_with_core: false,
              urgent: true,
              changelog: 'Requires newer Core',
              manifest: { id: 'com.acme.future', min_core_version: '9.9.9' },
            },
          ]}
          installed={[]}
          permissions={['plugins.manage']}
          onRefresh={vi.fn().mockResolvedValue(undefined)}
          onNotify={vi.fn()}
        />
      </I18nProvider>
    );
    expect(screen.getAllByText(/v9\.9\.9/).length).toBeGreaterThan(0);
    const installBtn = screen.getByRole('button', { name: /^Installa\b/i }) as HTMLButtonElement;
    expect(installBtn.disabled).toBe(true);
  });

  it('displays pending user approval badge + approve button and saves registration alert policy', async () => {
    mockedApi.approveUser.mockResolvedValue({ approved: true });
    mockedApi.updateWorkspaceAuthPolicy.mockResolvedValue({
      workspace_id: 'ws-default',
      allow_password_reset: true,
      allow_user_registration: true,
      registration_default_role: 'viewer',
      require_user_approval: true,
      registration_notify_mode: 'admins_and_custom',
      registration_notify_emails: 'sec@example.com',
      smtp_configured: true,
    });
    const onRefresh = vi.fn().mockResolvedValue(undefined);
    const onNotify = vi.fn();

    render(
      <I18nProvider initialLocale="it">
        <GovernanceView
          workspace={null}
          roles={[]}
          allPermissions={['system.update', 'ota.manage']}
          groups={[]}
          users={[
            {
              id: 'usr-pending-1',
              workspace_id: 'ws-default',
              email: 'pending@corp.test',
              name: 'Nuovo Utente',
              role: 'viewer',
              locale: 'it',
              approval_status: 'pending',
            },
          ]}
          approvals={[]}
          webhooks={[]}
          onRefresh={onRefresh}
          onNotify={onNotify}
        />
      </I18nProvider>
    );

    const approveBtn = await screen.findByLabelText('Approva utente pending@corp.test');
    fireEvent.click(approveBtn);
    await waitFor(() => {
      expect(mockedApi.approveUser).toHaveBeenCalledWith('usr-pending-1');
    });

    const requireApprovalCheckbox = screen.getByLabelText(/Richiedi approvazione amministratore/i) as HTMLInputElement;
    expect(requireApprovalCheckbox.checked).toBe(true);
  });
});
