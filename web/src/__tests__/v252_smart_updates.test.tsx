import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { api } from '../api';
import { AnalyticsOtaView } from '../components/AnalyticsOtaView';
import { PluginStoreView } from '../components/PluginStoreView';
import { I18nProvider } from '../i18n';
import type {
  CatalogPlugin,
  Device,
  DeviceGroup,
  InstalledPlugin,
  OTARelease,
  OTARolloutSummary,
  StagedPluginUpdate,
  SystemUpdatesResponse,
  UpdatePolicy,
} from '../types';

const mockGroups: DeviceGroup[] = [
  {
    id: 'grp-milano',
    workspace_id: 'ws-default',
    name: 'Negozi Milano',
    description: 'Nord Italia',
    kiosk_password_set: false,
    approval_policy: 'none',
    required_approvals: 0,
    created_at: '2026-12-01T00:00:00Z',
  },
];

const mockDevices: Device[] = [
  {
    id: 'dev-1',
    workspace_id: 'ws-default',
    name: 'Vetrina Duomo',
    hostname: 'vetrina-1',
    os_type: 'linux',
    resolution: '1920x1080',
    app_version: '2.31.0',
    pairing_status: 'approved',
    pub_ed25519: 'pub-ed25519-test',
    status: 'online',
    telemetry_json: '{}',
    group_id: 'grp-milano',
    ota_channel: 'stable',
    created_at: '2026-12-01T00:00:00Z',
  },
];

const mockReleases: OTARelease[] = [
  {
    id: 'ota-232',
    channel: 'stable',
    version: '2.32.0',
    os_type: 'linux',
    arch: 'amd64',
    binary_sha256: 'a'.repeat(64),
    size_bytes: 12 * 1024 * 1024,
    release_notes: 'Smart OTA staging',
    signature_b64: 'sig==',
    created_at: '2026-12-10T00:00:00Z',
  },
];

const defaultPolicy: UpdatePolicy = {
  id: 'upol-ws',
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
  updated_at: '2026-12-10T00:00:00Z',
};

const haltedRollout: OTARolloutSummary = {
  rollout: {
    id: 'roll-1',
    workspace_id: 'ws-default',
    release_id: 'ota-232',
    name: 'Canary Nord Italia',
    target_group_ids: ['grp-milano'],
    target_device_ids: [],
    respect_maintenance_window: true,
    force_immediate: false,
    waves_pct: [10, 50, 100],
    current_wave_index: 0,
    soak_minutes: 30,
    max_failure_count: 1,
    status: 'halted',
    halt_reason: 'circuit_breaker_triggered:1_failures_or_rollbacks',
    created_at: '2026-12-10T00:00:00Z',
    updated_at: '2026-12-10T00:10:00Z',
  },
  release_version: '2.32.0',
  release_os_type: 'linux',
  release_channel: 'stable',
  eligible_devices: 10,
  current_wave_target: 1,
  current_wave_pct: 10,
  counts: { staged: 0, applying: 0, applied: 0, rolled_back: 1, failed: 0 },
};

const mockSystemUpdates: SystemUpdatesResponse = {
  core_version: '2.52.0',
  components: [
    {
      component: 'core',
      current_version: '2.52.0',
      latest_version: '2.52.0',
      update_available: false,
      release_url: 'https://github.com/whysignage/whysignage-core/releases/tag/v2.52.0',
      published_at_utc: '2026-12-10T00:00:00Z',
      release_notes: '',
      assets: [],
      checked_at_utc: '2026-12-10T00:00:00Z',
    },
    {
      component: 'player',
      current_version: '2.31.0',
      latest_version: '2.32.0',
      update_available: true,
      release_url: 'https://github.com/whysignage/whysignage-player/releases/tag/v2.32.0',
      published_at_utc: '2026-12-10T00:00:00Z',
      release_notes: 'Pre-staging support',
      assets: [
        {
          name: 'whysignage-player-linux-amd64.tar.gz',
          download_url: 'https://github.com/whysignage/whysignage-player/releases/download/v2.32.0/whysignage-player-linux-amd64.tar.gz',
          size_bytes: 10000000,
          os_type: 'linux',
          arch: 'amd64',
        },
      ],
      checked_at_utc: '2026-12-10T00:00:00Z',
    },
  ],
};

describe('v2.52 Smart Updates Center (Easy + Pro Mode) & Staged Plugin Updates UI', () => {
  beforeEach(() => {
    vi.restoreAllMocks();
  });

  it('supports Easy Mode strategy save, Pro Mode per-group override, upstream 1-click import, and progressive rollout circuit-breaker display', async () => {
    vi.spyOn(api, 'listUpdatePolicies').mockResolvedValue({
      workspace_default: defaultPolicy,
      policies: [defaultPolicy],
    });
    const savePolicySpy = vi.spyOn(api, 'saveUpdatePolicy').mockResolvedValue(defaultPolicy);
    vi.spyOn(api, 'listOTARollouts').mockResolvedValue([haltedRollout]);
    const createRolloutSpy = vi.spyOn(api, 'createOTARollout').mockResolvedValue(haltedRollout);
    vi.spyOn(api, 'getSystemUpdates').mockResolvedValue(mockSystemUpdates);
    const importSpy = vi.spyOn(api, 'importUpstreamOTA').mockResolvedValue(mockReleases[0]);

    const onRefresh = vi.fn(async () => undefined);
    const onNotify = vi.fn();

    render(
      <I18nProvider initialLocale="it">
        <AnalyticsOtaView
          popRecords={[]}
          interactions={null}
          otaReleases={mockReleases}
          devices={mockDevices}
          groups={mockGroups}
          media={[]}
          onRefresh={onRefresh}
          onNotify={onNotify}
        />
      </I18nProvider>
    );

    // Easy Mode renders 3 cards + upstream import button
    expect(await screen.findByTestId('smart-updates-center')).toBeInTheDocument();
    expect(screen.getByText('Automatico fuori orario')).toBeInTheDocument();
    expect(screen.getByText('Solo manuale')).toBeInTheDocument();

    fireEvent.click(screen.getByText('Solo manuale'));
    fireEvent.click(screen.getByText('Salva strategia'));
    await waitFor(() =>
      expect(savePolicySpy).toHaveBeenCalledWith(
        expect.objectContaining({ scope_type: 'workspace', mode: 'manual' })
      )
    );

    // 1-click upstream OTA import
    fireEvent.click(screen.getByText(/Importa OTA/i));
    await waitFor(() =>
      expect(importSpy).toHaveBeenCalledWith(
        expect.objectContaining({ version: '2.32.0', os_type: 'linux', arch: 'amd64' })
      )
    );

    // Switch to Pro Mode -> Progressive Rollouts tab
    fireEvent.click(screen.getByText('Modo Avanzato'));
    fireEvent.click(screen.getByText(/Rilascio Progressivo/i));

    // Verify circuit-breaker halted banner is visible
    expect(await screen.findByText(/Circuit-breaker attivato/i)).toBeInTheDocument();

    // Launch a new progressive rollout
    fireEvent.click(screen.getByText('Avvia Rilascio Progressivo'));
    await waitFor(() =>
      expect(createRolloutSpy).toHaveBeenCalledWith(
        expect.objectContaining({
          release_id: 'ota-232',
          waves_pct: [10, 50, 100],
          respect_maintenance_window: true,
        })
      )
    );
  });

  it('syncs remote signed plugin registry and stages off-hours / progressive plugin updates in PluginStoreView', async () => {
    const catalog: CatalogPlugin[] = [
      {
        id: 'com.whysignage.clock',
        name: 'Orologio',
        version: '2.0.0',
        description: 'Clock widget v2',
        author: 'WhySignage Team',
        license: 'MIT',
        categories: ['widgets'],
        verified_official: true,
        changelog: 'v2 changelog',
        manifest: { id: 'com.whysignage.clock', version: '2.0.0' },
      },
    ];
    const installed: InstalledPlugin[] = [
      {
        id: 'com.whysignage.clock',
        name: 'Orologio',
        version: '1.0.0',
        author: 'WhySignage Team',
        license: 'MIT',
        verified_official: true,
        enabled: true,
        manifest_json: '{}',
        config_json: '{}',
        installed_at: '2026-12-01T00:00:00Z',
      },
    ];
    const stagedRecord: StagedPluginUpdate = {
      id: 'plugup-1',
      workspace_id: 'ws-default',
      plugin_id: 'com.whysignage.clock',
      plugin_name: 'Orologio',
      from_version: '1.0.0',
      target_version: '2.0.0',
      verified_official: true,
      target_group_ids: [],
      waves_pct: [100],
      current_wave_index: 0,
      soak_minutes: 15,
      respect_maintenance_window: true,
      status: 'running',
      created_at: '2026-12-10T00:00:00Z',
      updated_at: '2026-12-10T00:00:00Z',
    };

    const syncSpy = vi.spyOn(api, 'syncRemotePluginRegistry').mockResolvedValue({
      version: 1,
      generated_at_utc: '2026-12-10T00:00:00Z',
      trusted_official: true,
      plugins: catalog,
      updates_available: [
        {
          plugin_id: 'com.whysignage.clock',
          name: 'Orologio',
          current_version: '1.0.0',
          latest_version: '2.0.0',
          download_url: '',
          zip_sha256: '',
        },
      ],
    });
    const listStagedSpy = vi
      .spyOn(api, 'listStagedPluginUpdates')
      .mockResolvedValueOnce([])
      .mockResolvedValue([stagedRecord]);
    const stageSpy = vi.spyOn(api, 'stagePluginUpdate').mockResolvedValue(stagedRecord);
    const actionSpy = vi
      .spyOn(api, 'stagedPluginUpdateAction')
      .mockResolvedValue({ update: { ...stagedRecord, status: 'completed' } });

    render(
      <I18nProvider initialLocale="it">
        <PluginStoreView
          catalog={catalog}
          installed={installed}
          groups={mockGroups}
          onRefresh={async () => undefined}
          onNotify={() => undefined}
        />
      </I18nProvider>
    );

    fireEvent.click(screen.getByText('Controlla Aggiornamenti Registry'));
    await waitFor(() => expect(syncSpy).toHaveBeenCalledTimes(1));

    fireEvent.click(screen.getByText('Fuori orario'));
    await waitFor(() =>
      expect(stageSpy).toHaveBeenCalledWith(
        expect.objectContaining({
          plugin_id: 'com.whysignage.clock',
          respect_maintenance_window: true,
        })
      )
    );
    expect(listStagedSpy).toHaveBeenCalled();

    expect(await screen.findByTestId('staged-plugin-updates-panel')).toBeInTheDocument();
    fireEvent.click(screen.getByText('Applica subito'));
    await waitFor(() => expect(actionSpy).toHaveBeenCalledWith('plugup-1', 'promote'));
  });
});
