import { render, screen, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { EnterpriseView } from '../components/EnterpriseView';
import { api } from '../api';

vi.mock('../api', async () => {
  const actual = await vi.importActual<typeof import('../api')>('../api');
  return {
    ...actual,
    api: {
      ...actual.api,
      listTenants: vi.fn().mockResolvedValue([
        { id: 'ws-default', name: 'Org Principale', server_id: 'srv-1', device_count: 1, user_count: 1 },
        { id: 'ws-b', name: 'Tenant Retail B', server_id: 'srv-2', device_count: 4, user_count: 2 },
      ]),
      getPublicBranding: vi.fn().mockResolvedValue({
        workspace_id: 'ws-b',
        domain: 'retail.example.it',
        brand_name: 'Retail Brand B',
        subtitle: 'Custom B',
        logo_url: '',
        primary_color: '#10b981',
        hide_powered_by: true,
      }),
      listSsoProviders: vi.fn().mockResolvedValue([]),
      getEnterpriseLicense: vi.fn().mockResolvedValue(null),
      getEdgeAiSummary: vi.fn().mockResolvedValue(null),
      getBillingSummary: vi.fn().mockResolvedValue({
        total_tenants: 2,
        total_mrr_cents: 0,
        tenants: [],
      }),
    },
  };
});

describe('v2.12 multi-tenant branding & active workspace badge', () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  it('fetches tenant branding by workspaceId and highlights active tenant in EnterpriseView', async () => {
    render(
      <EnterpriseView
        activeWorkspaceId="ws-b"
        onRefresh={vi.fn().mockResolvedValue(undefined)}
        onNotify={vi.fn()}
      />
    );

    await waitFor(() =>
      expect(api.getPublicBranding).toHaveBeenCalledWith({ workspaceId: 'ws-b' })
    );
    await waitFor(() => expect(screen.getAllByText('Attivo').length).toBeGreaterThanOrEqual(1));
  });

  it('api.getPublicBranding builds query params for domain string or workspaceId option', async () => {
    const fetchMock = vi.fn().mockResolvedValue({
      ok: true,
      status: 200,
      text: async () => JSON.stringify({ brand_name: 'Acme' }),
    });
    vi.stubGlobal('fetch', fetchMock);

    const { api: realApi } = await vi.importActual<typeof import('../api')>('../api');
    await realApi.getPublicBranding({ workspaceId: 'ws-b' });
    await realApi.getPublicBranding('signage.acme.it');

    expect(fetchMock).toHaveBeenNthCalledWith(
      1,
      '/api/v1/branding?workspace_id=ws-b',
      expect.any(Object)
    );
    expect(fetchMock).toHaveBeenNthCalledWith(
      2,
      '/api/v1/branding?domain=signage.acme.it',
      expect.any(Object)
    );
    vi.unstubAllGlobals();
  });
});
