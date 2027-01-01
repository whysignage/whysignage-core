import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import * as apiModule from '../api';
import { AudioRadioView } from '../components/AudioRadioView';
import { I18nProvider } from '../i18n';
import type { Device, MediaAsset } from '../types';

vi.mock('../api', async () => {
  const actual = await vi.importActual<typeof import('../api')>('../api');
  return {
    ...actual,
    api: {
      ...actual.api,
      listAudioProfiles: vi.fn().mockResolvedValue([
        {
          id: 'ap-1',
          workspace_id: 'ws-1',
          name: 'Retail All-Day',
          description: '',
          enabled: true,
          config_json: JSON.stringify({
            enabled: true,
            master_volume: 75,
            target_lufs: -16,
            video_zone_ducking: { enabled: true, duck_level_percent: 15, fade_ms: 800 },
            dayparting_schedules: [
              {
                id: 'sched_morning',
                days_of_week: [1, 2, 3, 4, 5],
                start_time: '08:00',
                end_time: '20:00',
                volume_percent: 70,
                source: {
                  type: 'plugin_stream',
                  plugin_id: 'com.whysignage.radio-granellik',
                  channel_id: 'main-free',
                  stream_url: 'https://stream.radiogranellik.it/live',
                  mode: 'icy_live',
                },
              },
            ],
            jingle_rules: [],
            offline_fallback: { trigger_after_offline_sec: 8, recovery_stable_sec: 10, shuffle: true, tracks: [] },
          }),
          created_at: '2026-12-07T08:00:00Z',
          updated_at: '2026-12-07T08:00:00Z',
        },
      ]),
      listAudioSources: vi.fn().mockResolvedValue({
        sources: [
          {
            plugin_id: 'com.whysignage.radio-granellik',
            name: 'Radio Granellìk In-Store',
            version: '2.28.0',
            enabled: true,
            category: 'audio',
            type: 'plugin_stream',
            default_mode: 'icy_live',
            stream_url: 'https://stream.radiogranellik.it/live',
            disclaimer:
              "WhySignage è esclusivamente il software di riproduzione. Radio Granellìk rilascia una licenza che certifica che tutti i brani trasmessi sono royalty free (privi di diritti d'autore) e non si occupa di enti nazionali di gestione collettiva: ogni esercente deve verificare nella propria nazione se sia comunque dovuto qualcosa all'ente nazionale per poter trasmettere musica nel proprio negozio, anche se libera da royalties.",
          },
        ],
      }),
      listProofOfPlayFiltered: vi.fn().mockResolvedValue([
        {
          id: 'pop-aud-1',
          device_id: 'dev-aud-1',
          zone_id: 'audio_jingle:jingle_promo_1',
          media_id: 'med-aud-1',
          filename: 'promo.mp3',
          started_at_utc: '2026-12-07T09:15:00Z',
          ended_at_utc: '2026-12-07T09:15:14Z',
          played_ms: 14000,
          jingle_id: 'jingle_promo_1',
          strategy_used: 'icy_boundary_timeshift',
        },
      ]),
      sendDeviceCommand: vi.fn().mockResolvedValue({ device_id: 'dev-aud-1', action: 'audio_mute', dispatched_ws: true }),
      installPlugin: vi.fn().mockResolvedValue({ id: 'com.whysignage.radio-granellik' }),
      updateAudioProfile: vi.fn().mockImplementation(async (id, payload) => ({
        id,
        workspace_id: 'ws-1',
        name: payload.name,
        description: '',
        enabled: true,
        config_json: JSON.stringify(payload.config),
        created_at: '2026-12-07T08:00:00Z',
        updated_at: '2026-12-07T08:05:00Z',
      })),
    },
  };
});

describe('v2.29 In-Store Radio & AudioRadioView', () => {
  const devices: Device[] = [
    {
      id: 'dev-aud-1',
      workspace_id: 'ws-1',
      name: 'Hall Audio Point',
      hostname: 'pi-audio-01',
      os_type: 'linux',
      resolution: '',
      app_version: '2.29.0',
      pairing_status: 'approved',
      pub_ed25519: 'pub',
      status: 'online',
      device_mode: 'audio_only',
      billing_profile: 'audio_only',
      audio_profile_id: 'ap-1',
      telemetry_json: JSON.stringify({
        audio_telemetry: {
          status: 'playing_live',
          source_id: 'radio-granellik:main-free',
          current_track_title: 'Granellik Studio - Midnight Espresso',
          volume_percent: 68,
          muted: false,
          timeshift_lag_sec: 12,
        },
      }),
      created_at: '2026-12-07T07:00:00Z',
    },
  ];

  const media: MediaAsset[] = [
    {
      id: 'med-aud-1',
      workspace_id: 'ws-1',
      filename: 'promo-weekend.mp3',
      mime_type: 'audio/mpeg',
      size_bytes: 240000,
      duration_ms: 14500,
      sha256_hash: 'a'.repeat(64),
      has_audio: true,
      loudness_lufs: -15.8,
      created_at: '2026-12-07T07:30:00Z',
    },
  ];

  beforeEach(() => {
    vi.clearAllMocks();
  });

  it('dispatches the spot only to the selected audio point', async () => {
    const second = { ...devices[0], id: 'dev-aud-2', name: 'Camerini' };
    render(<I18nProvider initialLocale="it">
      <AudioRadioView devices={[...devices, second]} media={media} onRefresh={vi.fn()} onNotify={vi.fn()} />
    </I18nProvider>);
    const select = await screen.findByRole('combobox', { name: /Jingle e spot/i });
    fireEvent.change(select, { target: { value: second.id } });
    fireEvent.click(screen.getByText('Aggiungi Jingle'));
    fireEvent.click(await screen.findByTitle('Camerini'));
    expect(apiModule.api.sendDeviceCommand).toHaveBeenCalledTimes(1);
    expect(apiModule.api.sendDeviceCommand).toHaveBeenCalledWith(second.id, 'audio_trigger_jingle', {
      jingle_id: expect.stringMatching(/^jingle_/),
    });
  });

  it('renders Audio Point live strip, sends emergency mute & volume, and switches Easy/Pro Mode', async () => {
    const onNotify = vi.fn();
    render(
      <I18nProvider initialLocale="it">
        <AudioRadioView
          devices={devices}
          media={media}
          onRefresh={vi.fn()}
          onNotify={onNotify}
        />
      </I18nProvider>
    );

    await waitFor(() => {
      expect(screen.getByText('Hall Audio Point')).toBeInTheDocument();
    });

    expect(screen.getByText('Punto audio', { selector: 'span' })).toBeInTheDocument();
    expect(screen.getByText('LIVE')).toBeInTheDocument();
    expect(screen.getByText('Granellik Studio - Midnight Espresso')).toBeInTheDocument();
    expect(screen.getByText(/\+12s · Buffer/)).toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: /Silenzia in emergenza/i }));
    await waitFor(() => {
      expect(apiModule.api.sendDeviceCommand).toHaveBeenCalledWith('dev-aud-1', 'audio_mute', {
        muted: true,
      });
    });

    const slider = screen.getByLabelText('Volume Hall Audio Point');
    fireEvent.change(slider, { target: { value: '55' } });
    fireEvent.mouseUp(slider);
    await waitFor(() => {
      expect(apiModule.api.sendDeviceCommand).toHaveBeenCalledWith('dev-aud-1', 'audio_set_volume', {
        volume_percent: 55,
      });
    });

    // Switch to Pro Mode and inspect Dayparting, Ducking, Fallback, Proof-of-Play, and Disclaimer
    fireEvent.click(screen.getByRole('button', { name: /Modalità Pro/i }));
    await waitFor(() => {
      expect(screen.getByText(/Programmazione per fasce orarie/i)).toBeInTheDocument();
    });
    expect(screen.getByText(/Attenuazione automatica nelle zone video/i)).toBeInTheDocument();
    expect(screen.getByText(/Monitoraggio e playlist di riserva/i)).toBeInTheDocument();
    expect(screen.getByText('jingle_promo_1')).toBeInTheDocument();
    expect(screen.getByText('icy_boundary_timeshift')).toBeInTheDocument();
    expect(screen.getByText(/WhySignage è esclusivamente il software di riproduzione/i)).toBeInTheDocument();
    expect(screen.getByText(/royalty free/i)).toBeInTheDocument();
    expect(screen.getByText(/verificare nella propria nazione/i)).toBeInTheDocument();
    expect(screen.queryByText(/\b(SIAE|SCF|SGAE)\b/i)).not.toBeInTheDocument();

    // 1-click Radio Granellìk preset
    fireEvent.click(screen.getByRole('button', { name: /Radio Granellìk \(un clic\)/i }));
    await waitFor(() => {
      expect(apiModule.api.installPlugin).toHaveBeenCalledWith({
        plugin_id: 'com.whysignage.radio-granellik',
      });
    });
  });

  it('keeps radio.legalDisclaimer accurate and free of SIAE/SCF/SGAE claims across all 14 locales', async () => {
    const localeNames = [
      'it',
      'en',
      'es',
      'fr',
      'de',
      'pt-PT',
      'pt-BR',
      'pl',
      'ru',
      'zh',
      'hi',
      'ja',
      'ar',
      'he',
    ] as const;
    for (const loc of localeNames) {
      const mod = (await import(`../i18n/${loc}.json`)) as { default: Record<string, string> };
      const txt = mod.default['radio.legalDisclaimer'] || '';
      expect(txt, `${loc} radio.legalDisclaimer must reference Radio Granellìk`).toContain('Radio Granellìk');
      expect(txt, `${loc} radio.legalDisclaimer must not claim SIAE/SCF/SGAE`).not.toMatch(/\b(SIAE|SCF|SGAE)\b/i);
    }
  });
});
