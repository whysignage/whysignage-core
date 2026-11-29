import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { AnalyticsOtaView } from '../components/AnalyticsOtaView';
import { DataBoundView } from '../components/DataBoundView';
import { EnterpriseView } from '../components/EnterpriseView';
import { api } from '../api';

vi.mock('../api', async () => {
  const actual = await vi.importActual<typeof import('../api')>('../api');
  return {
    ...actual,
    api: {
      ...actual.api,
      listDataBoundSources: vi.fn().mockResolvedValue([]),
      createDataBoundSource: vi.fn().mockResolvedValue({ id: 'db-weather-1', name: 'Meteo' }),
      listTenants: vi.fn().mockResolvedValue([]),
      getEnterpriseBranding: vi.fn().mockResolvedValue({
        workspace_id: 'ws-default',
        domain: '',
        brand_name: 'WhySignage',
        subtitle: 'Open-Source Multi-Zone Digital Signage',
        logo_url: '',
        primary_color: '#6366f1',
        hide_powered_by: false,
      }),
      listSsoProviders: vi.fn().mockResolvedValue([
        {
          id: 'sso-saml-1',
          workspace_id: 'ws-default',
          name: 'AzSAML',
          kind: 'saml',
          enabled: true,
          created_at: '2026-11-29T08:00:00Z',
        },
      ]),
      getEnterpriseLicense: vi.fn().mockResolvedValue(null),
      getEdgeAiAnalytics: vi.fn().mockResolvedValue(null),
      getBillingSummary: vi.fn().mockResolvedValue(null),
    },
  };
});

describe('v2.20 Wayfinder Analytics, Data-Bound Weather/Transit/Queue & SAML Metadata UI', () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  it('renders top Wayfinder searched routes in AnalyticsOtaView', () => {
    render(
      <AnalyticsOtaView
        devices={[]}
        popRecords={[]}
        interactions={{
          total_events: 9,
          avg_session_ms: 4200,
          by_zone: { 'z-wf': 9 },
          by_deeplink: {},
          top_wayfinder_routes: {
            'HQ → Sala Convegni': 6,
            'HQ → Caffetteria': 3,
          },
        }}
        otaReleases={[]}
        onRefresh={vi.fn().mockResolvedValue(undefined)}
        onNotify={vi.fn()}
      />
    );

    const routesBlock = screen.getByTestId('wayfinder-top-routes');
    expect(routesBlock).toBeTruthy();
    expect(screen.getByText('HQ → Sala Convegni')).toBeTruthy();
    expect(screen.getByText('6')).toBeTruthy();
  });

  it('supports weather, transit, and queue kinds in DataBoundView', async () => {
    render(<DataBoundView onNotify={vi.fn()} />);

    const kindSelect = screen.getByLabelText('Tipo fonte dati') as HTMLSelectElement;
    expect(Array.from(kindSelect.options).map((o) => o.value)).toEqual(
      expect.arrayContaining(['weather', 'transit', 'queue'])
    );

    fireEvent.change(screen.getByLabelText('Nome fonte dati'), { target: { value: 'Meteo Sede' } });
    fireEvent.change(kindSelect, { target: { value: 'weather' } });
    fireEvent.change(screen.getByLabelText('URL fonte dati'), {
      target: { value: 'https://api.open-meteo.com/v1/forecast?latitude=45.46&longitude=9.19' },
    });
    fireEvent.click(screen.getByRole('button', { name: 'Aggiungi' }));

    await waitFor(() => {
      expect(api.createDataBoundSource).toHaveBeenCalledWith(
        expect.objectContaining({
          name: 'Meteo Sede',
          kind: 'weather',
        })
      );
    });
  });

  it('renders SP Metadata XML link for SAML providers in EnterpriseView', async () => {
    render(<EnterpriseView onRefresh={vi.fn().mockResolvedValue(undefined)} onNotify={vi.fn()} />);

    await waitFor(() => {
      const link = screen.getByRole('link', { name: 'SP Metadata XML' }) as HTMLAnchorElement;
      expect(link.getAttribute('href')).toBe('/api/v1/auth/sso/saml/sso-saml-1/metadata');
    });
  });
});
