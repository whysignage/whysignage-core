import React from 'react';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { I18nProvider } from '../i18n';
import { OperationalSuiteView } from '../components/OperationalSuiteView';

const mockApi = vi.hoisted(() => ({
  getEntitlements: vi.fn(),
  updateEntitlements: vi.fn(),
  listOpsSheets: vi.fn(),
  createOpsSheet: vi.fn(),
  syncOpsSheet: vi.fn(),
  deleteOpsSheet: vi.fn(),
  listOpsAuthProxies: vi.fn(),
  createOpsAuthProxy: vi.fn(),
  issueOpsProxyToken: vi.fn(),
  deleteOpsAuthProxy: vi.fn(),
  listOpsRooms: vi.fn(),
  createOpsRoom: vi.fn(),
  syncOpsRoom: vi.fn(),
  deleteOpsRoom: vi.fn(),
  listEmergencyPresets: vi.fn(),
  createEmergencyPreset: vi.fn(),
  triggerEmergency: vi.fn(),
  clearEmergency: vi.fn(),
  listEmergencyLogs: vi.fn(),
  listStoreRemotes: vi.fn(),
  createStoreRemote: vi.fn(),
  addStoreRemotePin: vi.fn(),
  deleteStoreRemote: vi.fn(),
  listReviewSources: vi.fn(),
  createReviewSource: vi.fn(),
  syncReviewSource: vi.fn(),
  listSourceReviews: vi.fn(),
  addManualReview: vi.fn(),
  moderateReview: vi.fn(),
  deleteReviewSource: vi.fn(),
  listSponsorCampaigns: vi.fn(),
  createSponsorCampaign: vi.fn(),
  getSponsorStats: vi.fn(),
  deleteSponsorCampaign: vi.fn(),
  listWeatherTriggers: vi.fn(),
  createWeatherTrigger: vi.fn(),
  evaluateWeatherTriggers: vi.fn(),
  listWeatherTriggerLogs: vi.fn(),
  deleteWeatherTrigger: vi.fn(),
}));

vi.mock('../api', () => ({
  api: mockApi,
  getStoredToken: () => 'test-token',
}));

function makeEntitlements(mode: 'self_hosted' | 'cloud', tier: 'free_selfhosted' | 'starter') {
  const locked = mode === 'cloud' && tier === 'starter';
  return {
    context: {
      deployment_mode: mode,
      plan_tier: tier,
      active_addons: [],
      override_flags: {},
    },
    features: {
      'sheets-sync:private_oauth_and_rules': {
        plugin_id: 'sheets-sync',
        key: 'sheets-sync:private_oauth_and_rules',
        allowed: !locked,
        required_tier: 'business',
        default_self_hosted: true,
        description: 'Private OAuth feeds and conditional rules',
      },
      'auth-dashboard-proxy:header_token': {
        plugin_id: 'auth-dashboard-proxy',
        key: 'auth-dashboard-proxy:header_token',
        allowed: !locked,
        required_tier: 'business',
        default_self_hosted: true,
      },
      'sponsor-sov:client_portal_and_pdf': {
        plugin_id: 'sponsor-sov',
        key: 'sponsor-sov:client_portal_and_pdf',
        allowed: !locked,
        required_tier: 'enterprise',
        addon_key: 'addon_dooh_sponsor',
        default_self_hosted: true,
      },
    },
  };
}

describe('v2.38 OperationalSuiteView — Easy/Pro Switcher, Entitlements & 8 Plugins', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    mockApi.getEntitlements.mockResolvedValue(makeEntitlements('self_hosted', 'free_selfhosted'));
    mockApi.listOpsSheets.mockResolvedValue([]);
    mockApi.listOpsAuthProxies.mockResolvedValue([]);
    mockApi.listOpsRooms.mockResolvedValue([]);
    mockApi.listEmergencyPresets.mockResolvedValue([
      {
        id: 'preset-evac',
        workspace_id: 'ws-1',
        name: 'Evacuazione',
        headline: 'EVACUATE NOW',
        message: 'Exit building',
        severity: 'Extreme',
        bg_color: '#b91c1c',
        audio_asset_id: '',
        mute_radio: true,
        auto_expire_min: 60,
        target_group_ids: [],
        has_webhook_secret: false,
        cap_feed_url: '',
        cap_min_severity: 'Severe',
        mqtt_topic: '',
      },
    ]);
    mockApi.listEmergencyLogs.mockResolvedValue([]);
    mockApi.listStoreRemotes.mockResolvedValue([]);
    mockApi.listReviewSources.mockResolvedValue([]);
    mockApi.listSponsorCampaigns.mockResolvedValue([]);
    mockApi.listWeatherTriggers.mockResolvedValue([]);
    mockApi.createOpsSheet.mockResolvedValue({ id: 'sh-1' });
    mockApi.triggerEmergency.mockResolvedValue({ effective_priority: 999 });
    mockApi.clearEmergency.mockResolvedValue({ status: 'cleared' });
    mockApi.createWeatherTrigger.mockResolvedValue({ id: 'wt-1' });
  });

  it('switches immediately between Easy Mode and Pro Mode and creates Sheets feed', async () => {
    render(
      <I18nProvider initialLocale="en">
        <OperationalSuiteView
          devices={[]}
          playlists={[{ id: 'pl-1', workspace_id: 'ws-1', name: 'Hot Drinks', items: [], sync_enabled: false, epoch_anchor_ms: 0, created_at: '', updated_at: '' }]}
          uiMode="easy"
          onRefresh={vi.fn()}
          onNotify={vi.fn()}
        />
      </I18nProvider>,
    );

    await waitFor(() => expect(mockApi.getEntitlements).toHaveBeenCalled());
    expect(screen.queryByLabelText(/Private OAuth/i)).toBeNull();

    fireEvent.click(screen.getByRole('button', { name: /Pro Mode/i }));
    expect(screen.getByLabelText(/Private OAuth/i)).toBeTruthy();

    fireEvent.change(screen.getByLabelText(/Feed name/i), { target: { value: 'Retail Prices' } });
    fireEvent.change(screen.getByLabelText(/CSV \/ XLSX \/ Sheet URL/i), {
      target: { value: 'https://example.com/list.csv' },
    });
    fireEvent.click(screen.getByRole('button', { name: /Add Sheet Feed/i }));

    await waitFor(() =>
      expect(mockApi.createOpsSheet).toHaveBeenCalledWith(
        expect.objectContaining({
          name: 'Retail Prices',
          source_url: 'https://example.com/list.csv',
        }),
      ),
    );
  });

  it('displays Business/Enterprise upgrade badges in Cloud Starter without hiding features', async () => {
    mockApi.getEntitlements.mockResolvedValue(makeEntitlements('cloud', 'starter'));

    render(
      <I18nProvider initialLocale="en">
        <OperationalSuiteView
          devices={[]}
          playlists={[]}
          uiMode="pro"
          onRefresh={vi.fn()}
          onNotify={vi.fn()}
        />
      </I18nProvider>,
    );

    await waitFor(() => expect(screen.getAllByText('Business').length).toBeGreaterThan(0));
    fireEvent.click(screen.getAllByText('Business')[0]);
    expect(screen.getByText(/sheets-sync:private_oauth_and_rules/)).toBeTruthy();
  });

  it('enforces 2-step confirmation for Emergency Override and creates Weather Trigger rule', async () => {
    render(
      <I18nProvider initialLocale="en">
        <OperationalSuiteView
          devices={[]}
          playlists={[{ id: 'pl-cold', workspace_id: 'ws-1', name: 'Cold Promo', items: [], sync_enabled: false, epoch_anchor_ms: 0, created_at: '', updated_at: '' }]}
          uiMode="easy"
          onRefresh={vi.fn()}
          onNotify={vi.fn()}
        />
      </I18nProvider>,
    );

    await waitFor(() => expect(mockApi.listEmergencyPresets).toHaveBeenCalled());

    fireEvent.click(screen.getByRole('tab', { name: /Emergency/i }));
    fireEvent.click(screen.getByRole('button', { name: /ACTIVATE NOW/i }));
    expect(mockApi.triggerEmergency).not.toHaveBeenCalled();

    fireEvent.click(screen.getByRole('button', { name: /CONFIRM TRIGGER/i }));
    await waitFor(() =>
      expect(mockApi.triggerEmergency).toHaveBeenCalledWith({ preset_id: 'preset-evac', confirm: true }),
    );

    fireEvent.click(screen.getByRole('button', { name: /Clear All Alerts/i }));
    await waitFor(() => expect(mockApi.clearEmergency).toHaveBeenCalled());

    fireEvent.click(screen.getByRole('tab', { name: /Weather Triggers/i }));
    fireEvent.change(screen.getByLabelText(/Rule name/i), { target: { value: 'Summer Drinks' } });
    fireEvent.click(screen.getByRole('button', { name: /Add Weather Rule/i }));

    await waitFor(() =>
      expect(mockApi.createWeatherTrigger).toHaveBeenCalledWith(
        expect.objectContaining({
          name: 'Summer Drinks',
          logic_op: 'AND',
        }),
      ),
    );
  });

  it('hides Self-Hosted entitlement mode toggle when managed by WhySignage Cloud', async () => {
    mockApi.getEntitlements.mockResolvedValueOnce({
      context: { deployment_mode: 'cloud', plan_tier: 'starter', active_addons: [], override_flags: {} },
      features: {},
      managed: true,
    });

    render(
      <I18nProvider initialLocale="en">
        <OperationalSuiteView
          devices={[]}
          playlists={[]}
          uiMode="easy"
          canManage={true}
          onRefresh={vi.fn()}
          onNotify={vi.fn()}
        />
      </I18nProvider>,
    );

    await waitFor(() => expect(mockApi.getEntitlements).toHaveBeenCalled());
    expect(screen.getByText(/Cloud Plan: starter/i)).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /Self-Hosted/i })).not.toBeInTheDocument();
  });
});
