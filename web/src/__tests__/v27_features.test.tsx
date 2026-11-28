import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { AnalyticsOtaView } from '../components/AnalyticsOtaView';
import { AuthView } from '../components/AuthView';
import { DevicesView } from '../components/DevicesView';
import { TriggersIntegrationsView } from '../components/TriggersIntegrationsView';
import { WayfinderEditorView } from '../components/WayfinderEditorView';
import { api } from '../api';

vi.mock('react-konva', () => ({
  Stage: ({ children }: { children?: React.ReactNode }) => <div data-testid="konva-stage">{children}</div>,
  Layer: ({ children }: { children?: React.ReactNode }) => <div>{children}</div>,
  Rect: () => null,
  Line: () => null,
  Circle: ({ onClick }: { onClick?: () => void }) => <button type="button" data-testid="konva-node" onClick={onClick}>node</button>,
  Text: ({ text }: { text: string }) => <span>{text}</span>,
}));

vi.mock('../api', async () => {
  const actual = await vi.importActual<typeof import('../api')>('../api');
  return {
    ...actual,
    api: {
      ...actual.api,
      listWayfinderBuildings: vi.fn().mockResolvedValue([
        {
          id: 'b-1',
          workspace_id: 'ws-1',
          name: 'Sede Milano',
          default_locale: 'it',
          graph: {
            id: 'b-1',
            name: 'Sede Milano',
            default_locale: 'it',
            floors: [
              { id: 'f0', level: 0, label: 'Piano Terra', width_m: 60, height_m: 40 },
            ],
            nodes: [
              { id: 'kiosk', floor_id: 'f0', x: 8, y: 20, kind: 'kiosk', accessible: true, label: 'Totem Reception' },
              { id: 'room-a', floor_id: 'f0', x: 40, y: 20, kind: 'poi', accessible: true, label: 'Sala A' },
            ],
            edges: [
              { id: 'e1', from_node_id: 'kiosk', to_node_id: 'room-a', distance_m: 32, accessible: true, bidirectional: true, kind: 'walk' },
            ],
            pois: [
              { id: 'poi-a', node_id: 'room-a', floor_id: 'f0', name: 'Sala A', category: 'meeting' },
            ],
          },
          created_at: '2026-11-28T00:00:00Z',
          updated_at: '2026-11-28T00:00:00Z',
        },
      ]),
      updateWayfinderBuilding: vi.fn().mockImplementation(async (id, graph) => ({ id, graph })),
      getPublicBranding: vi.fn().mockResolvedValue(null),
      listPublicSsoProviders: vi.fn().mockResolvedValue([
        { id: 'sso-ldap', kind: 'ldap', name: 'Active Directory' },
        { id: 'sso-saml', kind: 'saml', name: 'Okta SAML' },
      ]),
      loginWithLdap: vi.fn().mockResolvedValue({ token: 'ldap-jwt-token', user: { id: 'u-2' } }),
      loginWithSaml: vi.fn().mockResolvedValue({ token: 'saml-jwt-token', user: { id: 'u-3' } }),
      listTriggers: vi.fn().mockResolvedValue([]),
      listCapAlerts: vi.fn().mockResolvedValue([]),
      listIntegrations: vi.fn().mockResolvedValue([
        {
          id: 'int-1',
          kind: 'wordpress',
          name: 'Blog Store',
          base_url: 'https://blog.local',
          config: {},
          enabled: true,
          last_sync_at: '',
          last_status: 'pending',
          last_error: '',
        },
      ]),
      createIntegration: vi.fn().mockResolvedValue({ id: 'int-2' }),
      syncIntegrationToDataBound: vi.fn().mockResolvedValue({
        source: { id: 'dbs-1', name: 'Sync: Blog Store' },
        count: 4,
      }),
      getBandwidthPolicy: vi.fn().mockResolvedValue({
        window_start_hhmm: '22:00',
        window_end_hhmm: '06:00',
        time_mode: 'utc',
        max_bytes_per_sec: 1048576,
        bypass_for_emergency: true,
        pause_outside_window: false,
      }),
      rolloutOTARelease: vi.fn().mockResolvedValue({
        release_id: 'ota-1',
        version: '2.7.0',
        channel: 'canary',
        targeted_count: 2,
        dispatched_count: 2,
      }),
      promoteOTARelease: vi.fn().mockResolvedValue({ id: 'ota-1', channel: 'stable' }),
      getDeviceConfig: vi.fn().mockResolvedValue({
        device_id: 'dev-1',
        rotation_degrees: 0,
        master_volume: 100,
        bandwidth_kbps: 0,
        screenshot_interval_sec: 300,
        edge_cache_url: '',
      }),
      getDevicePowerSchedule: vi.fn().mockResolvedValue({
        on_hhmm: '08:00',
        off_hhmm: '20:00',
        days: [1, 2, 3, 4, 5],
        time_mode: 'local',
        default_input: 'HDMI1',
        enabled: false,
      }),
      updateDeviceConfig: vi.fn().mockResolvedValue({ device_id: 'dev-1' }),
      updateDeviceLocation: vi.fn().mockResolvedValue({ id: 'dev-1' }),
      updateDevicePowerSchedule: vi.fn().mockResolvedValue({ enabled: false }),
    },
  };
});

describe('v2.7 End-to-End Spec Features', () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  it('WayfinderEditorView adds floors, edits/deletes nodes, and saves persistent graph', async () => {
    render(<WayfinderEditorView />);

    await waitFor(() => expect(screen.getByText('Piano Terra (L0)')).toBeInTheDocument());

    fireEvent.click(screen.getByRole('button', { name: '+ Piano' }));
    expect(screen.getByText('Piano 1 (L1)')).toBeInTheDocument();

    fireEvent.click(screen.getByText('Piano Terra (L0)'));
    const nodes = screen.getAllByTestId('konva-node');
    fireEvent.click(nodes[1]);

    const labelInput = screen.getByLabelText('Etichetta Nodo Selezionato');
    fireEvent.change(labelInput, { target: { value: 'Auditorio Nord' } });
    fireEvent.click(screen.getByRole('button', { name: /Salva Grafo/i }));

    await waitFor(() =>
      expect(api.updateWayfinderBuilding).toHaveBeenCalledWith(
        'b-1',
        expect.objectContaining({
          floors: expect.arrayContaining([expect.objectContaining({ label: 'Piano 1' })]),
          nodes: expect.arrayContaining([expect.objectContaining({ label: 'Auditorio Nord' })]),
        })
      )
    );
  });

  it('AuthView performs inline LDAP and SAML SSO authentication', async () => {
    const onAuthenticated = vi.fn();
    render(<AuthView needsSetup={false} onAuthenticated={onAuthenticated} />);

    await waitFor(() => expect(screen.getByText(/Accedi con Active Directory \(LDAP\)/i)).toBeInTheDocument());

    fireEvent.click(screen.getByText(/Accedi con Active Directory \(LDAP\)/i));
    fireEvent.change(screen.getByLabelText('Username LDAP'), { target: { value: 'm.rossi' } });
    fireEvent.change(screen.getByLabelText('Password LDAP'), { target: { value: 'secret123' } });
    fireEvent.click(screen.getByRole('button', { name: 'Accedi con LDAP' }));

    await waitFor(() =>
      expect(api.loginWithLdap).toHaveBeenCalledWith('sso-ldap', {
        username: 'm.rossi',
        password: 'secret123',
      })
    );
    expect(onAuthenticated).toHaveBeenCalledTimes(1);

    fireEvent.click(screen.getByText(/Accedi con Okta SAML \(SAML\)/i));
    fireEvent.change(screen.getByLabelText('SAMLResponse XML/Base64'), { target: { value: '<SAML>ok</SAML>' } });
    fireEvent.click(screen.getByRole('button', { name: 'Verifica Asserzione SAML' }));

    await waitFor(() => expect(api.loginWithSaml).toHaveBeenCalledWith('sso-saml', '<SAML>ok</SAML>'));
    expect(onAuthenticated).toHaveBeenCalledTimes(2);
  });

  it('TriggersIntegrationsView sends Grafana config fields and syncs integration into DataBound', async () => {
    render(<TriggersIntegrationsView />);

    await waitFor(() => expect(screen.getByText('Blog Store')).toBeInTheDocument());

    fireEvent.click(screen.getByRole('button', { name: 'Importa in DataBound' }));
    await waitFor(() => expect(api.syncIntegrationToDataBound).toHaveBeenCalledWith('int-1'));

    fireEvent.change(screen.getByLabelText('Tipo Integrazione'), { target: { value: 'grafana' } });
    fireEvent.change(screen.getByLabelText('Grafana Dashboard UID'), { target: { value: 'kiosk-kpi' } });
    fireEvent.click(screen.getByRole('button', { name: 'Aggiungi' }));

    await waitFor(() =>
      expect(api.createIntegration).toHaveBeenCalledWith(
        expect.objectContaining({
          kind: 'grafana',
          config: expect.objectContaining({ dashboard_uid: 'kiosk-kpi' }),
        })
      )
    );
  });

  it('AnalyticsOtaView triggers fleet OTA rollout and canary -> stable promotion', async () => {
    const onRefresh = vi.fn().mockResolvedValue(undefined);
    const onNotify = vi.fn();
    render(
      <AnalyticsOtaView
        popRecords={[]}
        interactions={null}
        otaReleases={[
          {
            id: 'ota-1',
            channel: 'canary',
            version: '2.7.0',
            os_type: 'linux',
            arch: 'amd64',
            binary_sha256: 'abcdef1234567890',
            size_bytes: 2097152,
            release_notes: 'Fix sync + EdgeCache',
            signature_b64: 'sig-ed25519',
            created_at: '2026-11-28T10:00:00Z',
          },
        ]}
        onRefresh={onRefresh}
        onNotify={onNotify}
      />
    );

    expect(screen.getByText('Fix sync + EdgeCache')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Distribuisci' }));
    await waitFor(() => expect(api.rolloutOTARelease).toHaveBeenCalledWith('ota-1'));

    fireEvent.click(screen.getByRole('button', { name: 'Promuovi a Stable' }));
    await waitFor(() => expect(api.promoteOTARelease).toHaveBeenCalledWith('ota-1', 'stable'));
  });

  it('DevicesView saves remote edge_cache_url and ota_channel on Config Remota', async () => {
    const onRefresh = vi.fn().mockResolvedValue(undefined);
    const onNotify = vi.fn();
    render(
      <DevicesView
        workspace={null}
        devices={[
          {
            id: 'dev-1',
            workspace_id: 'ws-1',
            name: 'Totem Hall',
            hostname: 'totem-hall',
            os_type: 'linux',
            resolution: '1920x1080',
            app_version: '2.6.0',
            pairing_status: 'approved',
            pub_ed25519: 'pub',
            status: 'online',
            telemetry_json: '{}',
            ota_channel: 'stable',
            created_at: '2026-11-28T00:00:00Z',
          },
        ]}
        groups={[]}
        templates={[]}
        tokens={[]}
        onRefresh={onRefresh}
        onNotify={onNotify}
      />
    );

    fireEvent.click(screen.getByRole('button', { name: /Config Remota/i }));
    await waitFor(() => expect(screen.getByLabelText('LAN Edge Cache Proxy URL')).toBeInTheDocument());

    fireEvent.change(screen.getByLabelText('LAN Edge Cache Proxy URL'), {
      target: { value: 'http://192.168.10.5:8095' },
    });
    fireEvent.change(screen.getByLabelText('Canale OTA Display'), {
      target: { value: 'beta' },
    });
    fireEvent.click(screen.getByRole('button', { name: 'Salva Config' }));

    await waitFor(() =>
      expect(api.updateDeviceConfig).toHaveBeenCalledWith(
        'dev-1',
        expect.objectContaining({ edge_cache_url: 'http://192.168.10.5:8095' })
      )
    );
    expect(api.updateDeviceLocation).toHaveBeenCalledWith('dev-1', { ota_channel: 'beta' });
  });
});
