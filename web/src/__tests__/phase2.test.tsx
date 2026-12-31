import { fireEvent, render, screen } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { FleetMapView } from '../components/FleetMapView';
import { GovernanceView } from '../components/GovernanceView';
import { OverridesView } from '../components/OverridesView';
import { PluginStoreView } from '../components/PluginStoreView';
import { I18nProvider, useI18n } from '../i18n';
import type { ApprovalRequest, CatalogPlugin, FleetMapFeature } from '../types';

const LocaleSwitcherHarness = () => {
  const { locale, dir, setLocale, t } = useI18n();
  return (
    <div>
      <span data-testid="loc">{locale}</span>
      <span data-testid="dir">{dir}</span>
      <span data-testid="label">{t('store.title')}</span>
      <button onClick={() => setLocale('ar')}>AR</button>
      <button onClick={() => setLocale('en')}>EN</button>
    </div>
  );
};

describe('Phase 2 Web Dashboard Views & i18n RTL', () => {
  beforeEach(() => {
    localStorage.clear();
  });

  it('switches locale to Arabic and sets RTL direction', () => {
    render(
      <I18nProvider>
        <LocaleSwitcherHarness />
      </I18nProvider>
    );
    expect(screen.getByTestId('dir').textContent).toBe('ltr');
    fireEvent.click(screen.getByText('AR'));
    expect(screen.getByTestId('dir').textContent).toBe('rtl');
    expect(document.documentElement.dir).toBe('rtl');
    fireEvent.click(screen.getByText('EN'));
    expect(screen.getByTestId('label').textContent).toBe('Plugin Store v1');
  });

  it('filters PluginStoreView catalog by search query', () => {
    const catalog: CatalogPlugin[] = [
      {
        id: 'com.whysignage.hello-ticker',
        name: 'Hello Ticker',
        version: '0.2.0',
        description: 'Ticker scorrevole',
        author: 'WhySignage',
        license: 'MIT',
        categories: ['widgets'],
        verified_official: true,
        changelog: 'v0.2',
        manifest: {},
      },
      {
        id: 'com.whysignage.weather-widget',
        name: 'Meteo Live',
        version: '1.0.0',
        description: 'Previsioni meteo',
        author: 'WhySignage',
        license: 'MIT',
        categories: ['widgets'],
        verified_official: true,
        changelog: 'v1.0',
        manifest: {},
      },
    ];
    render(
      <I18nProvider>
        <PluginStoreView
          catalog={catalog}
          installed={[]}
          onRefresh={vi.fn(async () => {})}
          onNotify={vi.fn()}
        />
      </I18nProvider>
    );
    fireEvent.change(screen.getByPlaceholderText('Cerca plugin...'), {
      target: { value: 'Meteo' },
    });
    expect(screen.getByText('Meteo da più fonti')).toBeInTheDocument();
    expect(screen.queryByText('Hello Ticker')).not.toBeInTheDocument();
  });

  it('renders GovernanceView approval queue and FleetMapView side-panel', () => {
    const approvals: ApprovalRequest[] = [
      {
        id: 'apr-1',
        resource_type: 'template',
        resource_id: 'tpl-1',
        zone_id: 'zb',
        submitted_by: 'usr-1',
        status: 'pending_approval',
        policy: 'quorum',
        required_approvals: 2,
        payload_json: '{}',
        reviews: [],
        created_at: '2026-11-26T12:00:00Z',
      },
    ];
    render(
      <I18nProvider>
        <GovernanceView
          roles={[]}
          users={[]}
          approvals={approvals}
          webhooks={[]}
          onRefresh={vi.fn(async () => {})}
          onNotify={vi.fn()}
        />
      </I18nProvider>
    );
    expect(screen.getByText(/pending_approval \(0\/2\)/)).toBeInTheDocument();

    const features: FleetMapFeature[] = [
      {
        type: 'Feature',
        geometry: { type: 'Point', coordinates: [9.19, 45.4642] },
        properties: {
          device_id: 'dev-1',
          name: 'Totem Duomo',
          os_type: 'linux',
          status: 'online',
          health_color: 'green',
          warnings: [],
          location_label: 'Milano',
          has_gps: true,
          ota_channel: 'stable',
          template_id: 'tpl-1',
          last_heartbeat: '',
          last_screenshot_at: '',
          telemetry: {},
        },
      },
    ];
    render(
      <I18nProvider>
        <FleetMapView
          features={features}
          onRefresh={vi.fn(async () => {})}
          onNotify={vi.fn()}
        />
      </I18nProvider>
    );
    expect(screen.getAllByText('Totem Duomo').length).toBeGreaterThan(0);

    render(
      <I18nProvider>
        <OverridesView
          overrides={[]}
          media={[]}
          onRefresh={vi.fn(async () => {})}
          onNotify={vi.fn()}
        />
      </I18nProvider>
    );
    expect(screen.getByText('Contenuti Programmati ad Orario (Req. 24)')).toBeInTheDocument();
  });
});
