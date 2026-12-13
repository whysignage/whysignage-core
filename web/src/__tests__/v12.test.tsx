import { render, screen, fireEvent, waitFor } from '@testing-library/react';
import { vi, describe, it, expect, beforeEach } from 'vitest';
import { PluginStoreView } from '../components/PluginStoreView';
import { DevicesView } from '../components/DevicesView';
import { I18nProvider } from '../i18n';
import { api } from '../api';

vi.mock('../api', async () => {
  const actual = await vi.importActual<typeof import('../api')>('../api');
  return {
    ...actual,
    api: {
      ...actual.api,
      getPluginAssetUrl: vi.fn(async (id: string, ep: string) => `/api/v1/browser/bundles/plugin/${id}/test-grant/${ep}`),
      updatePluginConfig: vi.fn().mockResolvedValue({ id: 'com.acme.panel' }),
      getDeviceConfig: vi.fn().mockResolvedValue({
        device_id: 'dev-1',
        rotation_degrees: 0,
        master_volume: 100,
        bandwidth_kbps: 0,
      }),
      updateDeviceConfig: vi.fn().mockResolvedValue({
        device_id: 'dev-1',
        rotation_degrees: 90,
        master_volume: 65,
        bandwidth_kbps: 4096,
      }),
      getDevicePowerSchedule: vi.fn().mockResolvedValue({
        on_hhmm: '08:00',
        off_hhmm: '20:00',
        enabled: false,
      }),
      updateDevicePowerSchedule: vi.fn().mockResolvedValue({}),
    },
  };
});

describe('v1.2 UI features', () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  it('opens sandboxed iframe modal for plugin dashboard_ui configuration', async () => {
    render(
      <I18nProvider initialLocale="it">
        <PluginStoreView
          catalog={[]}
          installed={[
            {
              id: 'com.acme.panel',
              name: 'Acme Panel',
              version: '1.2.0',
              author: 'Acme',
              license: 'MIT',
              verified_official: true,
              enabled: true,
              manifest_json: JSON.stringify({
                layers: { dashboard_ui: { entrypoint: 'dashboard/index.html', height_px: 340 } },
              }),
              config_json: '{}',
              installed_at: '2026-11-26T15:00:00Z',
            },
          ]}
          onRefresh={vi.fn().mockResolvedValue(undefined)}
          onNotify={vi.fn()}
        />
      </I18nProvider>
    );

    fireEvent.click(screen.getByText('Configura UI'));
    const iframe = await screen.findByTitle('Configurazione Acme Panel') as HTMLIFrameElement;
    expect(iframe.getAttribute('sandbox')).toBe('allow-scripts');
    expect(iframe.getAttribute('src')).toMatch(
      /^\/api\/v1\/browser\/bundles\/plugin\/com\.acme\.panel\/test-grant\/dashboard\/index\.html\?nonce=/
    );
  });

  it('updates remote device config (rotation, volume, bandwidth) from DevicesView', async () => {
    const onNotify = vi.fn();
    render(
      <DevicesView
        workspace={null}
        devices={[
          {
            id: 'dev-1',
            workspace_id: 'ws-1',
            name: 'Lobby Totem',
            hostname: 'totem-1',
            os_type: 'linux',
            resolution: '1920x1080',
            app_version: '1.2.0',
            pairing_status: 'approved',
            pub_ed25519: '',
            status: 'online',
            telemetry_json: '{}',
            created_at: '2026-11-26T15:00:00Z',
          },
        ]}
        groups={[]}
        templates={[]}
        tokens={[]}
        onRefresh={vi.fn().mockResolvedValue(undefined)}
        onNotify={onNotify}
      />
    );

    fireEvent.click(screen.getByText('Config Remota'));
    await waitFor(() => expect(screen.getByLabelText('Rotazione Schermo')).toBeTruthy());

    fireEvent.change(screen.getByLabelText('Rotazione Schermo'), { target: { value: '90' } });
    fireEvent.change(screen.getByLabelText('Volume Master'), { target: { value: '65' } });
    fireEvent.change(screen.getByLabelText('Limite Banda'), { target: { value: '4096' } });
    fireEvent.click(screen.getByText('Salva Config'));

    await waitFor(() =>
      expect(api.updateDeviceConfig).toHaveBeenCalledWith('dev-1', {
        rotation_degrees: 90,
        master_volume: 65,
        bandwidth_kbps: 4096,
      })
    );
  });
});
