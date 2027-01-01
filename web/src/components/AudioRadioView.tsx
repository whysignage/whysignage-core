import React, { useCallback, useEffect, useMemo, useState } from 'react';
import {
  Clock,
  Download,
  Headphones,
  Info,
  Music,
  Play,
  Plus,
  Radio,
  ShieldAlert,
  Sliders,
  Trash2,
  Volume2,
  VolumeX,
} from 'lucide-react';
import { api } from '../api';
import { useI18n } from '../i18n';
import type {
  AudioDaypartingSchedule,
  AudioLayerConfig,
  AudioProfile,
  AudioTelemetry,
  Device,
  DeviceMode,
  DiscoveredAudioSource,
  JingleRule,
  MediaAsset,
  ProofOfPlayRecord,
} from '../types';

interface AudioRadioViewProps {
  devices: Device[];
  media: MediaAsset[];
  onRefresh: () => Promise<void> | void;
  onNotify: (msg: string) => void;
}

const DEFAULT_GRANELLIK_STREAM = 'https://stream.radiogranellik.it/live';

function createDefaultLayerConfig(): AudioLayerConfig {
  return {
    enabled: true,
    master_volume: 75,
    target_lufs: -16.0,
    video_zone_ducking: {
      enabled: true,
      duck_level_percent: 15,
      fade_ms: 800,
    },
    dayparting_schedules: [
      {
        id: 'sched_default',
        days_of_week: [0, 1, 2, 3, 4, 5, 6],
        start_time: '08:00',
        end_time: '21:00',
        volume_percent: 75,
        source: {
          type: 'plugin_stream',
          plugin_id: 'com.whysignage.radio-granellik',
          channel_id: 'main-free',
          stream_url: DEFAULT_GRANELLIK_STREAM,
          mode: 'icy_live',
        },
      },
    ],
    jingle_rules: [],
    offline_fallback: {
      trigger_after_offline_sec: 8,
      recovery_stable_sec: 10,
      shuffle: true,
      tracks: [],
    },
  };
}

function parseProfileConfig(raw?: string): AudioLayerConfig {
  const def = createDefaultLayerConfig();
  if (!raw) return def;
  try {
    const parsed = JSON.parse(raw) as Partial<AudioLayerConfig>;
    return {
      ...def,
      ...parsed,
      video_zone_ducking: parsed.video_zone_ducking || def.video_zone_ducking,
      dayparting_schedules: parsed.dayparting_schedules?.length
        ? parsed.dayparting_schedules
        : def.dayparting_schedules,
      jingle_rules: parsed.jingle_rules || [],
      offline_fallback: parsed.offline_fallback || def.offline_fallback,
    };
  } catch {
    return def;
  }
}

export function extractDeviceAudioTelemetry(telemetryJson?: string): AudioTelemetry | null {
  if (!telemetryJson) return null;
  try {
    const parsed = JSON.parse(telemetryJson) as { audio_telemetry?: AudioTelemetry };
    return parsed.audio_telemetry || null;
  } catch {
    return null;
  }
}

export const AudioRadioView: React.FC<AudioRadioViewProps> = ({
  devices,
  media,
  onRefresh,
  onNotify,
}) => {
  const { t } = useI18n();
  const [profiles, setProfiles] = useState<AudioProfile[]>([]);
  const [sources, setSources] = useState<DiscoveredAudioSource[]>([]);
  const [audioPop, setAudioPop] = useState<ProofOfPlayRecord[]>([]);
  const [selectedProfileId, setSelectedProfileId] = useState<string>('');
  const [profileName, setProfileName] = useState<string>('Radio Negozio');
  const [profileEnabled, setProfileEnabled] = useState<boolean>(true);
  const [config, setConfig] = useState<AudioLayerConfig>(createDefaultLayerConfig);
  const [editorMode, setEditorMode] = useState<'easy' | 'pro'>('easy');
  const [saving, setSaving] = useState(false);
  const [installingPlugin, setInstallingPlugin] = useState(false);

  const audioAssets = useMemo(
    () => media.filter((m) => m.mime_type.startsWith('audio/') && !m.archived_at),
    [media]
  );

  const approvedDevices = useMemo(
    () => devices.filter((d) => d.pairing_status === 'approved'),
    [devices]
  );

  const [spotDeviceId, setSpotDeviceId] = useState('');
  const spotDevice = spotDeviceId ? approvedDevices.find(d => d.id === spotDeviceId) : approvedDevices[0];

  const loadAudioData = useCallback(async () => {
    const [profList, srcResp, popList] = await Promise.all([
      api.listAudioProfiles().catch(() => [] as AudioProfile[]),
      api.listAudioSources().catch(() => ({ sources: [] as DiscoveredAudioSource[] })),
      api.listProofOfPlayFiltered({ zone_prefix: 'audio_jingle' }).catch(() => [] as ProofOfPlayRecord[]),
    ]);
    setProfiles(profList || []);
    setSources(srcResp?.sources || []);
    setAudioPop(popList || []);
    if (!selectedProfileId && profList && profList.length > 0) {
      const first = profList[0];
      setSelectedProfileId(first.id);
      setProfileName(first.name);
      setProfileEnabled(first.enabled);
      setConfig(parseProfileConfig(first.config_json));
    }
  }, [selectedProfileId]);

  useEffect(() => {
    void loadAudioData();
  }, [loadAudioData]);

  const selectProfile = (p: AudioProfile) => {
    setSelectedProfileId(p.id);
    setProfileName(p.name);
    setProfileEnabled(p.enabled);
    setConfig(parseProfileConfig(p.config_json));
  };

  const handleSaveProfile = async () => {
    setSaving(true);
    try {
      const payload = {
        name: profileName.trim() || 'Radio Negozio',
        enabled: profileEnabled,
        config: { ...config, enabled: profileEnabled },
      };
      if (selectedProfileId) {
        const updated = await api.updateAudioProfile(selectedProfileId, payload);
        setProfiles((prev) => prev.map((x) => (x.id === updated.id ? updated : x)));
        onNotify(t('radio.profileSaved'));
      } else {
        const created = await api.createAudioProfile(payload);
        setProfiles((prev) => [...prev, created]);
        setSelectedProfileId(created.id);
        onNotify(t('radio.profileCreated'));
      }
      await loadAudioData();
      await onRefresh();
    } catch (err) {
      onNotify(err instanceof Error ? err.message : 'Errore salvataggio profilo audio');
    } finally {
      setSaving(false);
    }
  };

  const handleDeleteProfile = async () => {
    if (!selectedProfileId) return;
    await api.deleteAudioProfile(selectedProfileId);
    const next = profiles.filter((p) => p.id !== selectedProfileId);
    setProfiles(next);
    if (next.length > 0) {
      selectProfile(next[0]);
    } else {
      setSelectedProfileId('');
      setProfileName('Radio Negozio');
      setConfig(createDefaultLayerConfig());
    }
    await onRefresh();
    onNotify(t('radio.profileDeleted'));
  };

  const handleOneClickGranellik = async () => {
    setInstallingPlugin(true);
    try {
      await api.installPlugin({ plugin_id: 'com.whysignage.radio-granellik' }).catch(() => null);
      const nextCfg: AudioLayerConfig = {
        ...config,
        enabled: true,
        dayparting_schedules: [
          {
            id: 'sched_granellik_free',
            days_of_week: [0, 1, 2, 3, 4, 5, 6],
            start_time: '00:00',
            end_time: '23:59',
            volume_percent: config.master_volume || 75,
            source: {
              type: 'plugin_stream',
              plugin_id: 'com.whysignage.radio-granellik',
              channel_id: 'main-free',
              stream_url: DEFAULT_GRANELLIK_STREAM,
              mode: 'icy_live',
            },
          },
        ],
      };
      setConfig(nextCfg);
      setProfileName((prev) => (prev === 'Radio Negozio' || !prev.trim() ? 'Radio Granellìk Negozi Free' : prev));
      await loadAudioData();
      await onRefresh();
      onNotify(t('radio.granellikPresetApplied'));
    } finally {
      setInstallingPlugin(false);
    }
  };

  const primarySchedule: AudioDaypartingSchedule =
    config.dayparting_schedules?.[0] || createDefaultLayerConfig().dayparting_schedules![0];

  const updatePrimaryScheduleSource = (patch: Partial<AudioDaypartingSchedule['source']>) => {
    const schedules = [...(config.dayparting_schedules || [])];
    if (schedules.length === 0) {
      schedules.push(createDefaultLayerConfig().dayparting_schedules![0]);
    }
    schedules[0] = {
      ...schedules[0],
      source: {
        ...schedules[0].source,
        ...patch,
      },
    };
    setConfig((prev) => ({ ...prev, dayparting_schedules: schedules }));
  };

  const addJingleRule = () => {
    if (audioAssets.length === 0) {
      onNotify(t('radio.noAudioMediaHint'));
      return;
    }
    const asset = audioAssets[0];
    const nextRule: JingleRule = {
      id: `jingle_${Date.now().toString(36)}`,
      asset_id: asset.id,
      duration_ms: asset.duration_ms,
      loudness_lufs: asset.loudness_lufs,
      trigger: {
        type: 'interval',
        every_minutes: 20,
        active_window: ['08:00', '21:00'],
      },
      transition: {
        strategy: 'icy_boundary_timeshift',
        max_wait_timeout_sec: 240,
        fallback_strategy: 'ducking',
        fade_out_ms: 1000,
        fade_in_ms: 1000,
        duck_level_percent: 18,
      },
    };
    setConfig((prev) => ({
      ...prev,
      jingle_rules: [...(prev.jingle_rules || []), nextRule],
    }));
  };

  const updateJingleRule = (idx: number, patch: Partial<JingleRule>) => {
    const rules = [...(config.jingle_rules || [])];
    rules[idx] = { ...rules[idx], ...patch };
    setConfig((prev) => ({ ...prev, jingle_rules: rules }));
  };

  const removeJingleRule = (idx: number) => {
    setConfig((prev) => ({
      ...prev,
      jingle_rules: (prev.jingle_rules || []).filter((_, i) => i !== idx),
    }));
  };

  const handleDeviceVolume = async (deviceId: string, volumePercent: number) => {
    await api.sendDeviceCommand(deviceId, 'audio_set_volume', { volume_percent: volumePercent });
    onNotify(`${t('radio.volumeSent')}: ${volumePercent}%`);
  };

  const handleToggleMute = async (d: Device, currentlyMuted: boolean) => {
    const action = currentlyMuted ? 'audio_unmute' : 'audio_mute';
    await api.sendDeviceCommand(d.id, action, { muted: !currentlyMuted });
    await onRefresh();
    onNotify(currentlyMuted ? t('radio.unmutedNotice') : t('radio.mutedNotice'));
  };

  const statusBadgeClass = (status?: string) => {
    switch (status) {
      case 'playing_live':
        return 'bg-emerald-500/15 border-emerald-500/40 text-emerald-300';
      case 'smart_feed':
        return 'bg-sky-500/15 border-sky-500/40 text-sky-300';
      case 'offline_fallback':
        return 'bg-amber-500/15 border-amber-500/40 text-amber-300';
      default:
        return 'bg-slate-800 border-slate-700 text-slate-300';
    }
  };

  const statusLabel = (status?: string) => {
    switch (status) {
      case 'playing_live':
        return 'LIVE';
      case 'offline_fallback':
        return 'OFFLINE_FALLBACK';
      case 'smart_feed':
        return 'SMART_FEED';
      case 'paused':
        return 'PAUSED';
      default:
        return 'IDLE';
    }
  };

  const customProviderDisclaimer = sources.find(
    (s) => s.disclaimer && s.plugin_id !== 'com.whysignage.radio-granellik'
  )?.disclaimer;
  const disclaimerText = customProviderDisclaimer || t('radio.legalDisclaimer');

  return (
    <div className="space-y-6">
      <div className="rounded-xl border border-slate-800 bg-slate-900/70 p-5 flex flex-col md:flex-row md:items-center md:justify-between gap-4">
        <div className="flex items-start gap-3">
          <div className="rounded-lg bg-indigo-500/15 border border-indigo-500/35 p-2.5 text-indigo-300">
            <Radio className="w-5 h-5" />
          </div>
          <div>
            <h2 className="text-lg font-semibold text-white">{t('radio.title')}</h2>
            <p className="text-xs text-slate-400 mt-0.5">{t('radio.subtitle')}</p>
          </div>
        </div>
        <div className="inline-flex rounded-lg border border-slate-700 bg-slate-950 p-1">
          <button
            type="button"
            onClick={() => setEditorMode('easy')}
            className={`rounded-md px-3 py-1.5 text-xs font-semibold ${
              editorMode === 'easy'
                ? 'bg-indigo-600 text-white'
                : 'text-slate-300 hover:text-white'
            }`}
          >
            {t('radio.easyMode')}
          </button>
          <button
            type="button"
            onClick={() => setEditorMode('pro')}
            className={`rounded-md px-3 py-1.5 text-xs font-semibold flex items-center gap-1.5 ${
              editorMode === 'pro'
                ? 'bg-indigo-600 text-white'
                : 'text-slate-300 hover:text-white'
            }`}
          >
            <Sliders className="w-3.5 h-3.5" />
            {t('radio.proMode')}
          </button>
        </div>
      </div>

      {/* Audio Points & Live Playback Control */}
      <section className="rounded-xl border border-slate-800 bg-slate-900/70 p-5 space-y-4">
        <div className="flex items-center justify-between gap-2">
          <div className="flex items-center gap-2">
            <Headphones className="w-4 h-4 text-sky-400" />
            <h3 className="text-sm font-semibold text-white">{t('radio.audioPointsTitle')}</h3>
          </div>
          <span className="text-xs text-slate-400">
            {approvedDevices.length} {t('nav.devices')}
          </span>
        </div>

        {approvedDevices.length === 0 ? (
          <p className="text-xs text-slate-400">{t('radio.noDevices')}</p>
        ) : (
          <div className="grid grid-cols-1 lg:grid-cols-2 gap-3">
            {approvedDevices.map((d) => {
              const at = extractDeviceAudioTelemetry(d.telemetry_json);
              const vol = typeof at?.volume_percent === 'number' ? at.volume_percent : 75;
              const isMuted = Boolean(at?.muted);
              const mode: DeviceMode = d.device_mode || 'signage';
              return (
                <div
                  key={d.id}
                  data-testid={`audio-point-card-${d.id}`}
                  className="rounded-lg border border-slate-800 bg-slate-950/70 p-4 space-y-3"
                >
                  <div className="flex items-start justify-between gap-2">
                    <div>
                      <div className="flex items-center gap-2 flex-wrap">
                        {mode === 'audio_only' ? (
                          <span
                            title={t('panel.point')}
                            className="inline-flex items-center gap-1 rounded-full bg-indigo-500/20 border border-indigo-500/40 px-2 py-0.5 text-[10px] font-semibold text-indigo-200"
                          >
                            <Headphones className="w-3 h-3" /> {t('panel.point')}
                          </span>
                        ) : mode === 'hybrid' ? (
                          <span className="inline-flex items-center gap-1 rounded-full bg-sky-500/15 border border-sky-500/35 px-2 py-0.5 text-[10px] font-semibold text-sky-300">
                            <Volume2 className="w-3 h-3" /> {t('panel.hybrid')}
                          </span>
                        ) : (
                          <span className="rounded-full bg-slate-800 border border-slate-700 px-2 py-0.5 text-[10px] font-semibold text-slate-400">
                            {t('panel.screens')}
                          </span>
                        )}
                        <span className="font-semibold text-sm text-white">
                          {d.name || d.hostname}
                        </span>
                        <span
                          className={`rounded-full border px-2 py-0.5 text-[10px] font-mono ${statusBadgeClass(
                            at?.status
                          )}`}
                        >
                          {statusLabel(at?.status)}
                        </span>
                      </div>
                      <p className="text-xs text-slate-300 mt-1 flex items-center gap-1.5">
                        <Music className="w-3.5 h-3.5 text-indigo-400 shrink-0" />
                        <span className="truncate">
                          {at?.current_track_title || t('radio.noTrackPlaying')}
                        </span>
                        {typeof at?.timeshift_lag_sec === 'number' && at.timeshift_lag_sec > 0 && (
                          <span className="rounded bg-slate-800 px-1.5 py-0.5 text-[10px] font-mono text-amber-300">
                            +{at.timeshift_lag_sec}s · {t('panel.buffer')}
                          </span>
                        )}
                      </p>
                    </div>

                    <button
                      type="button"
                      onClick={() => void handleToggleMute(d, isMuted)}
                      className={`inline-flex items-center gap-1.5 rounded-lg border px-2.5 py-1.5 text-xs font-semibold ${
                        isMuted
                          ? 'border-rose-500/50 bg-rose-600 text-white'
                          : 'border-slate-700 bg-slate-900 text-slate-200 hover:border-rose-500/40'
                      }`}
                    >
                      {isMuted ? (
                        <>
                          <VolumeX className="w-3.5 h-3.5" /> {t('radio.unmuteEmergency')}
                        </>
                      ) : (
                        <>
                          <Volume2 className="w-3.5 h-3.5" /> {t('radio.muteEmergency')}
                        </>
                      )}
                    </button>
                  </div>

                  <div className="grid grid-cols-1 sm:grid-cols-3 gap-2 items-center">
                    <label className="text-[11px] text-slate-400">
                      {t('radio.deviceMode')}
                      <select
                        aria-label={`Modalità ${d.name || d.id}`}
                        value={mode}
                        onChange={async (e) => {
                          await api.patchDevice(d.id, {
                            device_mode: e.target.value as DeviceMode,
                          });
                          await onRefresh();
                          onNotify(t('radio.deviceUpdated'));
                        }}
                        className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-900 px-2 py-1 text-xs text-white"
                      >
                        <option value="signage">{t('panel.screens')}</option>
                        <option value="hybrid">{t('panel.hybrid')}</option>
                        <option value="audio_only">{t('panel.point')}</option>
                      </select>
                    </label>

                    <label className="text-[11px] text-slate-400">
                      {t('radio.assignedProfile')}
                      <select
                        aria-label={`Profilo audio ${d.name || d.id}`}
                        value={d.audio_profile_id || ''}
                        onChange={async (e) => {
                          await api.patchDevice(d.id, {
                            audio_profile_id: e.target.value,
                            ...(mode === 'signage' && e.target.value ? { device_mode: 'hybrid' } : {}),
                          });
                          await onRefresh();
                          onNotify(t('radio.deviceUpdated'));
                        }}
                        className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-900 px-2 py-1 text-xs text-white"
                      >
                        <option value="">-- {t('radio.noneOption')} --</option>
                        {profiles.map((p) => (
                          <option key={p.id} value={p.id}>
                            {p.name}
                          </option>
                        ))}
                      </select>
                    </label>

                    <label className="text-[11px] text-slate-400">
                      {t('radio.volume')}: <span className="font-mono text-white">{vol}%</span>
                      <input
                        aria-label={`Volume ${d.name || d.id}`}
                        type="range"
                        min={0}
                        max={100}
                        defaultValue={vol}
                        onMouseUp={(e) =>
                          void handleDeviceVolume(d.id, Number((e.target as HTMLInputElement).value))
                        }
                        onTouchEnd={(e) =>
                          void handleDeviceVolume(d.id, Number((e.target as HTMLInputElement).value))
                        }
                        className="mt-2 w-full accent-indigo-500"
                      />
                    </label>
                  </div>
                </div>
              );
            })}
          </div>
        )}
      </section>

      {/* Channel Profile Editor */}
      <section className="rounded-xl border border-slate-800 bg-slate-900/70 p-5 space-y-5">
        <div className="flex flex-col md:flex-row md:items-center md:justify-between gap-3">
          <div className="flex flex-wrap items-center gap-2">
            <select
              aria-label={t('radio.selectProfile')}
              value={selectedProfileId}
              onChange={(e) => {
                const found = profiles.find((p) => p.id === e.target.value);
                if (found) selectProfile(found);
                else {
                  setSelectedProfileId('');
                  setProfileName('Nuovo Canale Radio');
                  setConfig(createDefaultLayerConfig());
                }
              }}
              className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-1.5 text-xs text-white"
            >
              <option value="">+ {t('radio.newProfile')}</option>
              {profiles.map((p) => (
                <option key={p.id} value={p.id}>
                  {p.name}
                </option>
              ))}
            </select>

            <input
              type="text"
              aria-label={t('radio.profileName')}
              value={profileName}
              onChange={(e) => setProfileName(e.target.value)}
              className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-1.5 text-xs text-white w-56"
            />

            <label className="inline-flex items-center gap-1.5 text-xs text-slate-300">
              <input
                type="checkbox"
                checked={profileEnabled}
                onChange={(e) => setProfileEnabled(e.target.checked)}
                className="accent-indigo-500"
              />
              {t('radio.enabled')}
            </label>
          </div>

          <div className="flex flex-wrap items-center gap-2">
            <button
              type="button"
              disabled={installingPlugin}
              onClick={() => void handleOneClickGranellik()}
              className="rounded-lg bg-sky-600 hover:bg-sky-500 px-3 py-1.5 text-xs font-semibold text-white flex items-center gap-1.5"
            >
              <Radio className="w-3.5 h-3.5" />
              {t('radio.presetGranellik')}
            </button>

            <button
              type="button"
              disabled={saving}
              onClick={() => void handleSaveProfile()}
              className="rounded-lg bg-emerald-600 hover:bg-emerald-500 px-3.5 py-1.5 text-xs font-semibold text-white"
            >
              {saving ? '...' : t('radio.saveProfile')}
            </button>

            {selectedProfileId && (
              <button
                type="button"
                onClick={() => void handleDeleteProfile()}
                className="rounded-lg border border-rose-500/40 bg-rose-500/15 px-2.5 py-1.5 text-xs font-semibold text-rose-300"
              >
                <Trash2 className="w-3.5 h-3.5" />
              </button>
            )}
          </div>
        </div>

        {/* Source Configuration */}
        <div className="rounded-lg border border-slate-800 bg-slate-950/60 p-4 space-y-3">
          <h4 className="text-xs font-semibold uppercase tracking-wider text-slate-400">
            {t('radio.primarySource')}
          </h4>
          <div className="grid grid-cols-1 md:grid-cols-3 gap-3">
            <label className="text-xs text-slate-300">
              {t('radio.sourceProvider')}
              <select
                value={primarySchedule.source.plugin_id || 'custom'}
                onChange={(e) => {
                  const val = e.target.value;
                  if (val === 'custom') {
                    updatePrimaryScheduleSource({
                      type: 'stream',
                      plugin_id: '',
                      channel_id: '',
                      mode: 'icy_live',
                    });
                  } else {
                    const matched = sources.find((s) => s.plugin_id === val);
                    updatePrimaryScheduleSource({
                      type: 'plugin_stream',
                      plugin_id: val,
                      channel_id: matched?.channels?.[0]?.id || 'main-free',
                      stream_url: matched?.stream_url || DEFAULT_GRANELLIK_STREAM,
                      mode:
                        (matched?.default_mode as 'icy_live' | 'track_by_track') ||
                        'icy_live',
                    });
                  }
                }}
                className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-900 px-2.5 py-1.5 text-xs text-white"
              >
                <option value="com.whysignage.radio-granellik">
                  Radio Granellìk (Canale Negozi Free)
                </option>
                {sources
                  .filter((s) => s.plugin_id !== 'com.whysignage.radio-granellik')
                  .map((s) => (
                    <option key={s.plugin_id} value={s.plugin_id}>
                      {s.name}
                    </option>
                  ))}
                <option value="custom">{t('panel.custom')}</option>
              </select>
            </label>

            <label className="text-xs text-slate-300">
              {t('radio.streamUrl')}
              <input
                type="url"
                value={primarySchedule.source.stream_url || ''}
                onChange={(e) => updatePrimaryScheduleSource({ stream_url: e.target.value })}
                placeholder={DEFAULT_GRANELLIK_STREAM}
                className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-900 px-2.5 py-1.5 text-xs text-white"
              />
            </label>

            <label className="text-xs text-slate-300">
              {t('radio.masterVolume')} ({config.master_volume}%)
              <input
                type="range"
                min={0}
                max={100}
                value={config.master_volume}
                onChange={(e) =>
                  setConfig((prev) => ({ ...prev, master_volume: Number(e.target.value) }))
                }
                className="mt-2.5 w-full accent-indigo-500"
              />
            </label>
          </div>
        </div>

        {/* Jingle Rules (Easy & Pro) */}
        <div className="rounded-lg border border-slate-800 bg-slate-950/60 p-4 space-y-3">
          <div className="flex items-center justify-between gap-2">
            <h4 className="text-xs font-semibold uppercase tracking-wider text-slate-400">
              {t('radio.jinglesTitle')} ({config.jingle_rules?.length || 0})
            </h4>
            {(approvedDevices.length > 1 || (approvedDevices.length === 1 && !spotDevice)) && (
              <label className="text-xs text-slate-300">
                {t('nav.devices')}
                <select aria-label={t('radio.jinglesTitle') + ' · ' + t('nav.devices')}
                  className="ml-2 rounded bg-slate-900 p-2" value={spotDevice?.id || ''}
                  onChange={event => setSpotDeviceId(event.target.value)}>
                  {!spotDevice && <option value="" disabled>—</option>}
                  {approvedDevices.map(device => (
                    <option key={device.id} value={device.id}>{device.name || device.id}</option>
                  ))}
                </select>
              </label>
            )}
            <button
              type="button"
              onClick={addJingleRule}
              className="rounded-lg bg-indigo-600 hover:bg-indigo-500 px-2.5 py-1 text-xs font-semibold text-white flex items-center gap-1"
            >
              <Plus className="w-3.5 h-3.5" /> {t('radio.addJingle')}
            </button>
          </div>

          {audioAssets.length === 0 && (
            <p className="text-xs text-amber-300 flex items-center gap-1.5">
              <ShieldAlert className="w-3.5 h-3.5" /> {t('radio.noAudioMediaHint')}
            </p>
          )}

          {(config.jingle_rules || []).map((rule, idx) => (
            <div
              key={rule.id}
              className="rounded-lg border border-slate-800 bg-slate-900/70 p-3 grid grid-cols-1 md:grid-cols-4 gap-3 items-end"
            >
              <label className="text-xs text-slate-300">
                {t('radio.jingleAsset')}
                <select
                  value={rule.asset_id}
                  onChange={(e) => {
                    const a = audioAssets.find((m) => m.id === e.target.value);
                    updateJingleRule(idx, {
                      asset_id: e.target.value,
                      duration_ms: a?.duration_ms,
                      loudness_lufs: a?.loudness_lufs,
                    });
                  }}
                  className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-950 px-2 py-1.5 text-xs text-white"
                >
                  {audioAssets.map((a) => (
                    <option key={a.id} value={a.id}>
                      {a.filename} ({Math.round(a.duration_ms / 1000)}s
                      {typeof a.loudness_lufs === 'number' ? `, ${a.loudness_lufs.toFixed(1)} LUFS` : ''})
                    </option>
                  ))}
                </select>
              </label>

              <label className="text-xs text-slate-300">
                {t('radio.everyMinutes')}
                <input
                  type="number"
                  min={1}
                  max={720}
                  value={rule.trigger.every_minutes || 20}
                  onChange={(e) =>
                    updateJingleRule(idx, {
                      trigger: { ...rule.trigger, type: 'interval', every_minutes: Number(e.target.value) },
                    })
                  }
                  className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-950 px-2 py-1.5 text-xs text-white"
                />
              </label>

              <label className="text-xs text-slate-300">
                {t('radio.transitionStrategy')}
                <select
                  value={rule.transition.strategy}
                  onChange={(e) =>
                    updateJingleRule(idx, {
                      transition: {
                        ...rule.transition,
                        strategy: e.target.value as JingleRule['transition']['strategy'],
                      },
                    })
                  }
                  className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-950 px-2 py-1.5 text-xs text-white"
                >
                  <option value="ducking">{t('radio.strategyDucking')}</option>
                  <option value="icy_boundary_timeshift">{t('radio.strategySmartIcy')}</option>
                  {editorMode === 'pro' && (
                    <option value="crossfade">{t('radio.strategyCrossfade')}</option>
                  )}
                </select>
              </label>

              <div className="flex items-center justify-end gap-2">
                {spotDevice && (
                  <button
                    type="button"
                    title={spotDevice.name || spotDevice.id}
                    onClick={async () => {
                      const result = await api.sendDeviceCommand(spotDevice.id, 'audio_trigger_jingle', {
                        jingle_id: rule.id,
                      });
                      onNotify(`Jingle ${rule.id} ${result.dispatched_ws ? "→" : "⚠"} ${spotDevice.name || spotDevice.id}`);
                    }}
                    className="rounded-lg border border-sky-500/40 bg-sky-500/15 px-2.5 py-1.5 text-xs font-semibold text-sky-300 flex items-center gap-1"
                  >
                    <Play className="w-3 h-3" /> {t('aistudio.testBtn')}
                  </button>
                )}
                <button
                  type="button"
                  onClick={() => removeJingleRule(idx)}
                  className="rounded-lg border border-rose-500/40 bg-rose-500/15 p-1.5 text-rose-300"
                >
                  <Trash2 className="w-3.5 h-3.5" />
                </button>
              </div>

              {editorMode === 'pro' && (
                <div className="md:col-span-4 grid grid-cols-2 sm:grid-cols-4 gap-2 pt-2 border-t border-slate-800">
                  <label className="text-[11px] text-slate-400">
                    {t('panel.fadeOut')} (ms)
                    <input
                      type="number"
                      min={0}
                      max={10000}
                      value={rule.transition.fade_out_ms ?? 1000}
                      onChange={(e) =>
                        updateJingleRule(idx, {
                          transition: { ...rule.transition, fade_out_ms: Number(e.target.value) },
                        })
                      }
                      className="mt-1 w-full rounded border border-slate-700 bg-slate-950 px-2 py-1 text-xs text-white"
                    />
                  </label>
                  <label className="text-[11px] text-slate-400">
                    {t('panel.fadeIn')} (ms)
                    <input
                      type="number"
                      min={0}
                      max={10000}
                      value={rule.transition.fade_in_ms ?? 1000}
                      onChange={(e) =>
                        updateJingleRule(idx, {
                          transition: { ...rule.transition, fade_in_ms: Number(e.target.value) },
                        })
                      }
                      className="mt-1 w-full rounded border border-slate-700 bg-slate-950 px-2 py-1 text-xs text-white"
                    />
                  </label>
                  <label className="text-[11px] text-slate-400">
                    {t('panel.duck')} (%)
                    <input
                      type="number"
                      min={0}
                      max={100}
                      value={rule.transition.duck_level_percent ?? 18}
                      onChange={(e) =>
                        updateJingleRule(idx, {
                          transition: {
                            ...rule.transition,
                            duck_level_percent: Number(e.target.value),
                          },
                        })
                      }
                      className="mt-1 w-full rounded border border-slate-700 bg-slate-950 px-2 py-1 text-xs text-white"
                    />
                  </label>
                  <label className="text-[11px] text-slate-400">
                    {t('panel.timeout')} (s)
                    <input
                      type="number"
                      min={15}
                      max={900}
                      value={rule.transition.max_wait_timeout_sec ?? 240}
                      onChange={(e) =>
                        updateJingleRule(idx, {
                          transition: {
                            ...rule.transition,
                            max_wait_timeout_sec: Number(e.target.value),
                          },
                        })
                      }
                      className="mt-1 w-full rounded border border-slate-700 bg-slate-950 px-2 py-1 text-xs text-white"
                    />
                  </label>
                </div>
              )}
            </div>
          ))}
        </div>

        {/* Pro Mode Sections: Dayparting, Video Ducking, Offline Fallback & Proof of Play */}
        {editorMode === 'pro' && (
          <div className="rounded-lg border border-slate-800 bg-slate-950/60 p-4 space-y-3">
            <div className="flex items-center justify-between gap-2">
              <h4 className="text-xs font-semibold uppercase tracking-wider text-slate-400">
                {t('radio.daypartingTitle')} ({config.dayparting_schedules?.length || 0})
              </h4>
              <button
                type="button"
                onClick={() => {
                  const schedules = [...(config.dayparting_schedules || [])];
                  schedules.push({
                    id: `sched_${Date.now().toString(36)}`,
                    days_of_week: [1, 2, 3, 4, 5, 6],
                    start_time: '13:00',
                    end_time: '20:00',
                    volume_percent: config.master_volume || 75,
                    source: {
                      type: 'plugin_stream',
                      plugin_id: 'com.whysignage.radio-granellik',
                      channel_id: 'main-free',
                      stream_url: DEFAULT_GRANELLIK_STREAM,
                      mode: 'icy_live',
                    },
                  });
                  setConfig((prev) => ({ ...prev, dayparting_schedules: schedules }));
                }}
                className="rounded-lg bg-indigo-600 hover:bg-indigo-500 px-2.5 py-1 text-xs font-semibold text-white flex items-center gap-1"
              >
                <Plus className="w-3.5 h-3.5" /> {t('radio.addSlot')}
              </button>
            </div>
            {(config.dayparting_schedules || []).map((slot, sIdx) => (
              <div
                key={slot.id}
                className="rounded-lg border border-slate-800 bg-slate-900/70 p-3 grid grid-cols-1 md:grid-cols-6 gap-2 items-end"
              >
                <label className="text-[11px] text-slate-400">
                  {t('panel.start')} (HH:MM)
                  <input
                    type="text"
                    value={slot.start_time}
                    onChange={(e) => {
                      const next = [...(config.dayparting_schedules || [])];
                      next[sIdx] = { ...slot, start_time: e.target.value };
                      setConfig((prev) => ({ ...prev, dayparting_schedules: next }));
                    }}
                    className="mt-1 w-full rounded border border-slate-700 bg-slate-950 px-2 py-1 text-xs text-white"
                  />
                </label>
                <label className="text-[11px] text-slate-400">
                  {t('panel.end')} (HH:MM)
                  <input
                    type="text"
                    value={slot.end_time}
                    onChange={(e) => {
                      const next = [...(config.dayparting_schedules || [])];
                      next[sIdx] = { ...slot, end_time: e.target.value };
                      setConfig((prev) => ({ ...prev, dayparting_schedules: next }));
                    }}
                    className="mt-1 w-full rounded border border-slate-700 bg-slate-950 px-2 py-1 text-xs text-white"
                  />
                </label>
                <label className="text-[11px] text-slate-400">
                  {t('radio.volume')} (%)
                  <input
                    type="number"
                    min={0}
                    max={100}
                    value={slot.volume_percent ?? config.master_volume}
                    onChange={(e) => {
                      const next = [...(config.dayparting_schedules || [])];
                      next[sIdx] = { ...slot, volume_percent: Number(e.target.value) };
                      setConfig((prev) => ({ ...prev, dayparting_schedules: next }));
                    }}
                    className="mt-1 w-full rounded border border-slate-700 bg-slate-950 px-2 py-1 text-xs text-white"
                  />
                </label>
                <label className="text-[11px] text-slate-400">
                  {t('panel.mode')}
                  <select
                    value={slot.source.mode || 'icy_live'}
                    onChange={(e) => {
                      const next = [...(config.dayparting_schedules || [])];
                      next[sIdx] = {
                        ...slot,
                        source: {
                          ...slot.source,
                          mode: e.target.value as AudioDaypartingSchedule['source']['mode'],
                          type: e.target.value === 'track_by_track' ? 'smart_feed' : slot.source.type,
                        },
                      };
                      setConfig((prev) => ({ ...prev, dayparting_schedules: next }));
                    }}
                    className="mt-1 w-full rounded border border-slate-700 bg-slate-950 px-2 py-1 text-xs text-white"
                  >
                    <option value="icy_live">{t('panel.icy')}</option>
                    <option value="track_by_track">{t('panel.smart')}</option>
                  </select>
                </label>
                <label className="text-[11px] text-slate-400">
                  URL / Smart Feed
                  <input
                    type="url"
                    value={
                      slot.source.mode === 'track_by_track'
                        ? slot.source.smart_feed_url || ''
                        : slot.source.stream_url || ''
                    }
                    onChange={(e) => {
                      const next = [...(config.dayparting_schedules || [])];
                      next[sIdx] = {
                        ...slot,
                        source: {
                          ...slot.source,
                          ...(slot.source.mode === 'track_by_track'
                            ? { smart_feed_url: e.target.value }
                            : { stream_url: e.target.value }),
                        },
                      };
                      setConfig((prev) => ({ ...prev, dayparting_schedules: next }));
                    }}
                    className="mt-1 w-full rounded border border-slate-700 bg-slate-950 px-2 py-1 text-xs text-white"
                  />
                </label>
                <div className="flex justify-end">
                  <button
                    type="button"
                    disabled={(config.dayparting_schedules?.length || 0) <= 1}
                    onClick={() =>
                      setConfig((prev) => ({
                        ...prev,
                        dayparting_schedules: (prev.dayparting_schedules || []).filter(
                          (_, i) => i !== sIdx
                        ),
                      }))
                    }
                    className="rounded border border-rose-500/40 bg-rose-500/15 p-1.5 text-rose-300 disabled:opacity-40"
                  >
                    <Trash2 className="w-3.5 h-3.5" />
                  </button>
                </div>
              </div>
            ))}
          </div>
        )}

        {editorMode === 'pro' && (
          <div className="grid grid-cols-1 lg:grid-cols-2 gap-4">
            <div className="rounded-lg border border-slate-800 bg-slate-950/60 p-4 space-y-3">
              <div className="flex items-center justify-between">
                <h4 className="text-xs font-semibold uppercase tracking-wider text-slate-400">
                  {t('panel.ducking')}
                </h4>
                <label className="inline-flex items-center gap-1.5 text-xs text-slate-300">
                  <input
                    type="checkbox"
                    checked={Boolean(config.video_zone_ducking?.enabled)}
                    onChange={(e) =>
                      setConfig((prev) => ({
                        ...prev,
                        video_zone_ducking: {
                          enabled: e.target.checked,
                          duck_level_percent: prev.video_zone_ducking?.duck_level_percent ?? 15,
                          fade_ms: prev.video_zone_ducking?.fade_ms ?? 800,
                        },
                      }))
                    }
                    className="accent-indigo-500"
                  />
                  {t('radio.enabled')}
                </label>
              </div>
              <div className="grid grid-cols-3 gap-2">
                <label className="text-[11px] text-slate-400">
                  {t('panel.duck')} (%)
                  <input
                    type="number"
                    min={0}
                    max={100}
                    value={config.video_zone_ducking?.duck_level_percent ?? 15}
                    onChange={(e) =>
                      setConfig((prev) => ({
                        ...prev,
                        video_zone_ducking: {
                          enabled: prev.video_zone_ducking?.enabled ?? true,
                          duck_level_percent: Number(e.target.value),
                          fade_ms: prev.video_zone_ducking?.fade_ms ?? 800,
                        },
                      }))
                    }
                    className="mt-1 w-full rounded border border-slate-700 bg-slate-900 px-2 py-1 text-xs text-white"
                  />
                </label>
                <label className="text-[11px] text-slate-400">
                  {t('panel.fade')} (ms)
                  <input
                    type="number"
                    min={50}
                    max={5000}
                    value={config.video_zone_ducking?.fade_ms ?? 800}
                    onChange={(e) =>
                      setConfig((prev) => ({
                        ...prev,
                        video_zone_ducking: {
                          enabled: prev.video_zone_ducking?.enabled ?? true,
                          duck_level_percent: prev.video_zone_ducking?.duck_level_percent ?? 15,
                          fade_ms: Number(e.target.value),
                        },
                      }))
                    }
                    className="mt-1 w-full rounded border border-slate-700 bg-slate-900 px-2 py-1 text-xs text-white"
                  />
                </label>
                <label className="text-[11px] text-slate-400">
                  {t('panel.loudness')} (LUFS)
                  <input
                    type="number"
                    step={0.5}
                    min={-30}
                    max={-6}
                    value={config.target_lufs ?? -16.0}
                    onChange={(e) =>
                      setConfig((prev) => ({ ...prev, target_lufs: Number(e.target.value) }))
                    }
                    className="mt-1 w-full rounded border border-slate-700 bg-slate-900 px-2 py-1 text-xs text-white"
                  />
                </label>
              </div>
            </div>

            <div className="rounded-lg border border-slate-800 bg-slate-950/60 p-4 space-y-3">
              <div className="flex items-center justify-between">
                <h4 className="text-xs font-semibold uppercase tracking-wider text-slate-400 flex items-center gap-1.5">
                  <Clock className="w-3.5 h-3.5 text-amber-400" />
                  {t('radio.offlineFallbackTitle')}
                </h4>
              </div>
              <div className="grid grid-cols-2 gap-2">
                <label className="text-[11px] text-slate-400">
                  {t('panel.offline')} (s)
                  <input
                    type="number"
                    min={3}
                    max={60}
                    value={config.offline_fallback?.trigger_after_offline_sec ?? 8}
                    onChange={(e) =>
                      setConfig((prev) => ({
                        ...prev,
                        offline_fallback: {
                          ...(prev.offline_fallback || {
                            trigger_after_offline_sec: 8,
                            recovery_stable_sec: 10,
                            shuffle: true,
                            tracks: [],
                          }),
                          trigger_after_offline_sec: Number(e.target.value),
                        },
                      }))
                    }
                    className="mt-1 w-full rounded border border-slate-700 bg-slate-900 px-2 py-1 text-xs text-white"
                  />
                </label>
                <label className="text-[11px] text-slate-400">
                  {t('panel.stable')} (s)
                  <input
                    type="number"
                    min={3}
                    max={120}
                    value={config.offline_fallback?.recovery_stable_sec ?? 10}
                    onChange={(e) =>
                      setConfig((prev) => ({
                        ...prev,
                        offline_fallback: {
                          ...(prev.offline_fallback || {
                            trigger_after_offline_sec: 8,
                            recovery_stable_sec: 10,
                            shuffle: true,
                            tracks: [],
                          }),
                          recovery_stable_sec: Number(e.target.value),
                        },
                      }))
                    }
                    className="mt-1 w-full rounded border border-slate-700 bg-slate-900 px-2 py-1 text-xs text-white"
                  />
                </label>
              </div>
              <div className="flex flex-wrap gap-1.5">
                {audioAssets.map((a) => {
                  const selected = Boolean(
                    config.offline_fallback?.tracks?.some((tr) => tr.asset_id === a.id)
                  );
                  return (
                    <button
                      key={a.id}
                      type="button"
                      onClick={() => {
                        const cur = config.offline_fallback?.tracks || [];
                        const nextTracks = selected
                          ? cur.filter((tr) => tr.asset_id !== a.id)
                          : [...cur, { asset_id: a.id, duration_ms: a.duration_ms }];
                        setConfig((prev) => ({
                          ...prev,
                          offline_fallback: {
                            trigger_after_offline_sec:
                              prev.offline_fallback?.trigger_after_offline_sec ?? 8,
                            recovery_stable_sec: prev.offline_fallback?.recovery_stable_sec ?? 10,
                            shuffle: prev.offline_fallback?.shuffle ?? true,
                            tracks: nextTracks,
                          },
                        }));
                      }}
                      className={`rounded-full border px-2.5 py-1 text-[11px] ${
                        selected
                          ? 'border-amber-500/50 bg-amber-500/20 text-amber-200'
                          : 'border-slate-700 bg-slate-900 text-slate-400'
                      }`}
                    >
                      {a.filename}
                    </button>
                  );
                })}
              </div>
            </div>
          </div>
        )}

        {editorMode === 'pro' && (
          <div className="rounded-lg border border-slate-800 bg-slate-950/60 p-4 space-y-3">
            <div className="flex items-center justify-between gap-2">
              <h4 className="text-xs font-semibold uppercase tracking-wider text-slate-400">
                {t('radio.popTitle')} ({audioPop.length})
              </h4>
              <button
                type="button"
                onClick={async () => {
                  const blob = await api.exportProofOfPlay('csv', { zone_prefix: 'audio_jingle' });
                  const url = URL.createObjectURL(blob);
                  const a = document.createElement('a');
                  a.href = url;
                  a.download = 'whysignage-audio-proof-of-play.csv';
                  a.click();
                  URL.revokeObjectURL(url);
                }}
                className="rounded-lg border border-slate-700 bg-slate-900 px-2.5 py-1 text-xs font-semibold text-slate-200 flex items-center gap-1.5"
              >
                <Download className="w-3.5 h-3.5" /> {t('analytics.exportCsv')}
              </button>
            </div>
            {audioPop.length === 0 ? (
              <p className="text-xs text-slate-400">{t('radio.noPopRecords')}</p>
            ) : (
              <div className="overflow-x-auto">
                <table className="w-full text-left text-xs text-slate-300">
                  <thead>
                    <tr className="border-b border-slate-800 text-slate-400">
                      <th className="py-1.5 pr-3">{t('panel.device')}</th>
                      <th className="py-1.5 pr-3">{t('panel.jingle')}</th>
                      <th className="py-1.5 pr-3">{t('panel.strategy')}</th>
                      <th className="py-1.5 pr-3">{t('panel.duration')}</th>
                      <th className="py-1.5">{t('panel.played')} (UTC)</th>
                    </tr>
                  </thead>
                  <tbody>
                    {audioPop.slice(0, 20).map((row) => (
                      <tr key={row.id} className="border-b border-slate-900/80">
                        <td className="py-1.5 pr-3 font-mono">{row.device_id}</td>
                        <td className="py-1.5 pr-3">{row.jingle_id || row.zone_id}</td>
                        <td className="py-1.5 pr-3 font-mono text-indigo-300">
                          {row.strategy_used || '-'}
                        </td>
                        <td className="py-1.5 pr-3">{Math.round(row.played_ms / 1000)}s</td>
                        <td className="py-1.5 font-mono text-slate-400">{row.started_at_utc}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            )}
          </div>
        )}
      </section>

      {/* Neutral Provider Copyright Disclaimer */}
      <div className="rounded-xl border border-slate-800 bg-slate-900/50 p-4 flex items-start gap-2.5 text-xs text-slate-400">
        <Info className="w-4 h-4 text-sky-400 shrink-0 mt-0.5" />
        <p>{disclaimerText}</p>
      </div>
    </div>
  );
};
