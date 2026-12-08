import React from 'react';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { I18nProvider } from '../i18n';
import { AdvancedSuiteView } from '../components/AdvancedSuiteView';
import arJson from '../i18n/ar.json';
import deJson from '../i18n/de.json';
import enJson from '../i18n/en.json';
import esJson from '../i18n/es.json';
import frJson from '../i18n/fr.json';
import heJson from '../i18n/he.json';
import hiJson from '../i18n/hi.json';
import itJson from '../i18n/it.json';
import jaJson from '../i18n/ja.json';
import plJson from '../i18n/pl.json';
import ptBRJson from '../i18n/pt-BR.json';
import ptPTJson from '../i18n/pt-PT.json';
import ruJson from '../i18n/ru.json';
import zhJson from '../i18n/zh.json';

const mockApi = vi.hoisted(() => ({
  getEntitlements: vi.fn(),
  updateEntitlements: vi.fn(),
  checkAdvCapabilities: vi.fn(),
  listAdvEcoPower: vi.fn(),
  createAdvEcoPower: vi.fn(),
  applyAdvEcoPower: vi.fn(),
  recordAdvEcoPower: vi.fn(),
  getAdvEcoESGReport: vi.fn(),
  deleteAdvEcoPower: vi.fn(),
  listAdvCommsBridges: vi.fn(),
  createAdvCommsBridge: vi.fn(),
  syncAdvCommsBridge: vi.fn(),
  listAdvCommsMessages: vi.fn(),
  moderateAdvCommsMessage: vi.fn(),
  deleteAdvCommsBridge: vi.fn(),
  listAdvLocalizers: vi.fn(),
  createAdvLocalizer: vi.fn(),
  translateAdvLocalizer: vi.fn(),
  deleteAdvLocalizer: vi.fn(),
  listAdvTransit: vi.fn(),
  createAdvTransit: vi.fn(),
  syncAdvTransit: vi.fn(),
  deleteAdvTransit: vi.fn(),
  listAdvClippers: vi.fn(),
  createAdvClipper: vi.fn(),
  captureAdvClipper: vi.fn(),
  deleteAdvClipper: vi.fn(),
  listAdvScanKiosks: vi.fn(),
  createAdvScanKiosk: vi.fn(),
  importAdvScanCatalog: vi.fn(),
  getAdvScanAnalytics: vi.fn(),
  deleteAdvScanKiosk: vi.fn(),
  listAdvDOOHVast: vi.fn(),
  createAdvDOOHVast: vi.fn(),
  fetchAdvDOOHVast: vi.fn(),
  getAdvDOOHReconciliation: vi.fn(),
  deleteAdvDOOHVast: vi.fn(),
  listAdvHoursDuty: vi.fn(),
  createAdvHoursDuty: vi.fn(),
  importAdvHoursDutyRoster: vi.fn(),
  deleteAdvHoursDuty: vi.fn(),
}));

vi.mock('../api', () => ({
  api: mockApi,
  getStoredToken: () => 'test-token',
}));

function makeBlock2Entitlements(mode: 'self_hosted' | 'cloud', tier: 'free_selfhosted' | 'starter') {
  const locked = mode === 'cloud' && tier === 'starter';
  return {
    context: {
      deployment_mode: mode,
      plan_tier: tier,
      active_addons: [],
      override_flags: {},
    },
    features: {
      'eco-power-cec:esg_carbon_report': {
        plugin_id: 'eco-power-cec',
        key: 'eco-power-cec:esg_carbon_report',
        allowed: !locked,
        required_tier: 'business',
        default_self_hosted: true,
        description: 'ESG Carbon & kWh savings export',
      },
      'internal-comms-bridge:moderation_and_sharepoint': {
        plugin_id: 'internal-comms-bridge',
        key: 'internal-comms-bridge:moderation_and_sharepoint',
        allowed: !locked,
        required_tier: 'business',
        default_self_hosted: true,
      },
      'auto-localizer:qr_interactive_and_glossary': {
        plugin_id: 'auto-localizer',
        key: 'auto-localizer:qr_interactive_and_glossary',
        allowed: !locked,
        required_tier: 'business',
        default_self_hosted: true,
      },
      'transit-departures:multi_stop_and_alerts': {
        plugin_id: 'transit-departures',
        key: 'transit-departures:multi_stop_and_alerts',
        allowed: !locked,
        required_tier: 'business',
        default_self_hosted: true,
      },
      'smart-web-clipper:css_crop_and_scripts': {
        plugin_id: 'smart-web-clipper',
        key: 'smart-web-clipper:css_crop_and_scripts',
        allowed: !locked,
        required_tier: 'business',
        default_self_hosted: true,
      },
      'scan-and-check:erp_webhook_and_analytics': {
        plugin_id: 'scan-and-check',
        key: 'scan-and-check:erp_webhook_and_analytics',
        allowed: !locked,
        required_tier: 'business',
        default_self_hosted: true,
      },
      'programmatic-dooh:vast_tag': {
        plugin_id: 'programmatic-dooh',
        key: 'programmatic-dooh:vast_tag',
        allowed: !locked,
        required_tier: 'enterprise',
        addon_key: 'addon_programmatic_dooh',
        default_self_hosted: true,
      },
      'smart-hours-duty:duty_roster_sync': {
        plugin_id: 'smart-hours-duty',
        key: 'smart-hours-duty:duty_roster_sync',
        allowed: !locked,
        required_tier: 'business',
        default_self_hosted: true,
      },
    },
  };
}

describe('v2.41 Advanced Enterprise Suite (Block 2 · 8 Plugins)', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    mockApi.getEntitlements.mockResolvedValue(makeBlock2Entitlements('self_hosted', 'free_selfhosted'));
    mockApi.updateEntitlements.mockResolvedValue(makeBlock2Entitlements('cloud', 'starter'));
    mockApi.checkAdvCapabilities.mockImplementation(async (plugin: string) => ({
      plugin,
      devices_checked: 1,
      compatible: false,
      warnings:
        plugin === 'scan-and-check'
          ? [
              {
                device_id: 'dev-tv',
                device_name: 'Shop LG WebOS',
                code: 'USB_HID_UNAVAILABLE',
                severity: 'warning',
                message: 'USB HID barcode wedge unavailable on webos; QR mobile lookup fallback ready.',
              },
            ]
          : [
              {
                device_id: 'dev-tv',
                device_name: 'Shop LG WebOS',
                code: 'HDMI_CEC_UNAVAILABLE',
                severity: 'warning',
                message: 'HDMI-CEC unsupported on webos; blackout overlay fallback active.',
              },
            ],
    }));
    mockApi.listAdvEcoPower.mockResolvedValue([]);
    mockApi.getAdvEcoESGReport.mockResolvedValue({
      summary: {
        workspace_id: 'ws-1',
        config_count: 1,
        log_count: 2,
        total_hours: 12,
        total_kwh_saved: 1.44,
        total_eur_saved: 0.41,
        total_co2_kg_saved: 0.37,
      },
      logs: [],
    });
    mockApi.listAdvCommsBridges.mockResolvedValue([]);
    mockApi.listAdvLocalizers.mockResolvedValue([]);
    mockApi.listAdvTransit.mockResolvedValue([]);
    mockApi.listAdvClippers.mockResolvedValue([]);
    mockApi.listAdvScanKiosks.mockResolvedValue([]);
    mockApi.listAdvDOOHVast.mockResolvedValue([]);
    mockApi.listAdvHoursDuty.mockResolvedValue([]);
  });

  it('renders all 8 Block-2 tabs, switches Easy/Pro Mode, displays capability warning & Cloud Starter locks', async () => {
    render(
      <I18nProvider initialLocale="en">
        <AdvancedSuiteView devices={[]} playlists={[]} onRefresh={vi.fn()} onNotify={vi.fn()} />
      </I18nProvider>,
    );

    await waitFor(() => {
      expect(screen.getByText(/Self-Hosted: 100% Unlocked/i)).toBeTruthy();
    });

    // Capability warning banner visible for eco-power-cec
    expect(screen.getByText(/HDMI_CEC_UNAVAILABLE/)).toBeTruthy();
    expect(screen.getByText(/1.44 kWh/)).toBeTruthy();

    // Verify all 8 Block-2 tabs are present
    const tabLabels = [
      'Eco-Power CEC',
      'Internal Comms',
      'Auto-Localizer',
      'Transit GTFS',
      'Web Clipper',
      'Scan & Check',
      'DOOH VAST',
      'Hours & Duty',
    ];
    for (const label of tabLabels) {
      expect(screen.getByRole('tab', { name: label })).toBeTruthy();
    }

    // Pro controls hidden initially in Easy Mode
    expect(screen.queryByPlaceholderText('Dim %')).toBeNull();

    // Switch to Pro Mode
    fireEvent.click(screen.getByRole('button', { name: 'Pro Mode' }));
    expect(screen.getByPlaceholderText('Dim %')).toBeTruthy();

    // Switch to Scan & Check tab and confirm USB_HID_UNAVAILABLE banner updates
    fireEvent.click(screen.getByRole('tab', { name: 'Scan & Check' }));
    await waitFor(() => {
      expect(screen.getByText(/USB_HID_UNAVAILABLE/)).toBeTruthy();
    });

    // Preview Cloud Starter -> DOOH badge shows lock & upgrade banner
    fireEvent.click(screen.getByRole('button', { name: 'Preview Cloud Starter' }));
    await waitFor(() => {
      expect(screen.getByText(/Cloud Plan: starter/i)).toBeTruthy();
    });
    fireEvent.click(screen.getByRole('tab', { name: 'DOOH VAST' }));
    expect(screen.getByText(/Enterprise/)).toBeTruthy();
  });

  it('guarantees 100% Block-2 translation key parity across all 14 locale JSON files', () => {
    const dictionaries: Record<string, Record<string, string>> = {
      en: enJson,
      it: itJson,
      es: esJson,
      fr: frJson,
      de: deJson,
      'pt-PT': ptPTJson,
      'pt-BR': ptBRJson,
      pl: plJson,
      ru: ruJson,
      zh: zhJson,
      hi: hiJson,
      ja: jaJson,
      ar: arJson,
      he: heJson,
    };
    expect(enJson['nav.advsuite']).toBeTruthy();
    expect(enJson['adv.tabs.hours']).toBeTruthy();
    const baseKeys = Object.keys(enJson).sort();
    for (const [loc, obj] of Object.entries(dictionaries)) {
      expect(Object.keys(obj).sort(), `parity mismatch for ${loc}`).toEqual(baseKeys);
    }
  });
});
