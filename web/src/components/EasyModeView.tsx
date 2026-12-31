import React, { useState } from 'react';
import { Check, CheckCircle2, Globe, LayoutTemplate, Lock, Monitor, Send, Upload, Volume2, VolumeX } from 'lucide-react';
import { api } from '../api';
import { useI18n } from '../i18n';
import type { Device, MediaAsset, PlaylistItemSpec, ZoneSpec } from '../types';
import { SUPPORTED_MEDIA_ACCEPT, probeLocalMedia, validateLocalMediaFile } from '../utils/mediaProbe';
import { AssignmentConfirmModal, extractCityFromLocation } from './AssignmentConfirmModal';

interface EasyModeViewProps {
  devices: Device[];
  media: MediaAsset[];
  onRefresh: () => Promise<void>;
  onNotify: (msg: string) => void;
}

interface PresetDef {
  id: string;
  label: string;
  description: string;
  width: number;
  height: number;
  zones: Array<{ id: string; name: string; x: number; y: number; w: number; h: number }>;
}

const layoutPresets = (t: (key: string) => string): PresetDef[] => [
  {
    id: 'full-16-9',
    label: t('console.easymode.fullScreen169'),
    description: t('console.easymode.useOneZoneForVideosImagesOr'),
    width: 1920,
    height: 1080,
    zones: [{ id: 'main', name: t('console.easymode.main'), x: 0, y: 0, w: 1, h: 1 }],
  },
  {
    id: 'vertical-9-16',
    label: t('console.easymode.portrait916'),
    description: t('console.easymode.forVerticalDisplaysAndInformationKiosks'),
    width: 1080,
    height: 1920,
    zones: [{ id: 'main', name: t('console.easymode.portraitPanel'), x: 0, y: 0, w: 1, h: 1 }],
  },
  {
    id: 'split-2',
    label: t('console.easymode.twoZones7030'),
    description: t('console.easymode.showAVideoOnTheLeftAnd'),
    width: 1920,
    height: 1080,
    zones: [
      { id: 'left', name: t('console.easymode.mainArea'), x: 0, y: 0, w: 0.7, h: 1 },
      { id: 'right', name: t('console.easymode.sidebar'), x: 0.7, y: 0, w: 0.3, h: 1 },
    ],
  },
  {
    id: 'lbar-3',
    label: t('console.easymode.threeZonesLShape'),
    description: t('console.easymode.videoInformationPanelAndScrollingText'),
    width: 1920,
    height: 1080,
    zones: [
      { id: 'video', name: t('console.easymode.mainVideo'), x: 0, y: 0, w: 0.75, h: 0.85 },
      { id: 'sidebar', name: t('console.easymode.weatherAndInformation'), x: 0.75, y: 0, w: 0.25, h: 0.85 },
      { id: 'ticker', name: t('console.easymode.bottomTicker'), x: 0, y: 0.85, w: 1, h: 0.15 },
    ],
  },
  {
    id: 'ultrawide-21-9',
    label: t('console.easymode.ultrawide219'),
    description: t('console.easymode.twoZonesOnA25601080Display'),
    width: 2560,
    height: 1080,
    zones: [
      { id: 'main', name: t('console.easymode.mainArea'), x: 0, y: 0, w: 0.65, h: 1 },
      { id: 'side', name: t('console.easymode.newsFeed'), x: 0.65, y: 0, w: 0.35, h: 1 },
    ],
  },
  {
    id: 'grid-4',
    label: t('console.easymode.fourZones22'),
    description: t('console.easymode.fourIndependentPanels'),
    width: 1920,
    height: 1080,
    zones: [
      { id: 'tl', name: t('console.easymode.panel1'), x: 0, y: 0, w: 0.5, h: 0.5 },
      { id: 'tr', name: t('console.easymode.panel2'), x: 0.5, y: 0, w: 0.5, h: 0.5 },
      { id: 'bl', name: t('console.easymode.panel3'), x: 0, y: 0.5, w: 0.5, h: 0.5 },
      { id: 'br', name: t('console.easymode.panel4'), x: 0.5, y: 0.5, w: 0.5, h: 0.5 },
    ],
  },
];

function inferEasyUrlType(raw: string): 'stream' | 'web' {
  const lower = raw.trim().toLowerCase();
  if (
    lower.startsWith('rtsp://') ||
    lower.startsWith('rtsps://') ||
    lower.startsWith('rtmp://') ||
    lower.startsWith('rtmps://') ||
    lower.includes('.m3u8') ||
    lower.includes('.mpd')
  ) {
    return 'stream';
  }
  return 'web';
}

export const EasyModeView: React.FC<EasyModeViewProps> = ({
  devices,
  media,
  onRefresh,
  onNotify,
}) => {
  const { t } = useI18n();
  const [step, setStep] = useState<1 | 2 | 3>(1);
  const [uhd, setUhd] = useState(false);
  const presets = layoutPresets(t);
  const [presetId, setPresetId] = useState(presets[0].id);
  const preset = presets.find(item => item.id === presetId) ?? presets[0];
  const canUseUhd = Math.max(preset.width, preset.height) === 1920 && Math.min(preset.width, preset.height) === 1080;
  const scale = uhd && canUseUhd ? 2 : 1;
  const resolution = `${preset.width * scale}×${preset.height * scale}`;
  const [zoneMedia, setZoneMedia] = useState<Record<string, string[]>>({});
  const [zoneUrls, setZoneUrls] = useState<Record<string, string>>({});
  const [zoneAudio, setZoneAudio] = useState<Record<string, boolean>>({ main: true, video: true });
  const [selectedDevices, setSelectedDevices] = useState<string[]>([]);
  const [publishing, setPublishing] = useState(false);
  const [confirmOpen, setConfirmOpen] = useState(false);
  const [dragOverZoneId, setDragOverZoneId] = useState<string | null>(null);

  const approvedDevices = devices.filter((d) => d.pairing_status === 'approved');

  const handleUploadForZone = async (zoneId: string, files: FileList | null) => {
    if (!files || files.length === 0) return;
    try {
      const uploadedIds: string[] = [];
      for (const file of Array.from(files)) {
        await validateLocalMediaFile(file);
        const probe = await probeLocalMedia(file);
        const asset = await api.uploadMedia(file, probe.durationMs ?? 10000, {
          durationDetected: probe.durationMs != null,
          hasAudio: probe.hasAudio,
        });
        uploadedIds.push(asset.id);
      }
      await onRefresh();
      setZoneMedia((prev) => ({
        ...prev,
        [zoneId]: [...(prev[zoneId] || []), ...uploadedIds],
      }));
      onNotify(`Caricati ${uploadedIds.length} file nella zona`);
    } catch (err) {
      onNotify(err instanceof Error ? err.message : 'Upload fallito');
    }
  };

  const toggleMediaInZone = (zoneId: string, assetId: string) => {
    setZoneMedia((prev) => {
      const cur = prev[zoneId] || [];
      const next = cur.includes(assetId) ? cur.filter((x) => x !== assetId) : [...cur, assetId];
      return { ...prev, [zoneId]: next };
    });
  };

  const handlePublish = async () => {
    setPublishing(true);
    try {
      const zonesSpec: ZoneSpec[] = [];
      for (let i = 0; i < preset.zones.length; i++) {
        const z = preset.zones[i];
        const mediaIds = zoneMedia[z.id] || [];
        const webUrl = (zoneUrls[z.id] || '').trim();
        const items: PlaylistItemSpec[] = mediaIds.map((mid, idx) => {
          const asset = media.find((m) => m.id === mid);
          const mime = asset?.mime_type || '';
          const type: PlaylistItemSpec['type'] = mime.startsWith('video/')
            ? 'video'
            : mime === 'application/pdf' ||
              /officedocument|ms-powerpoint|msword|ms-excel|opendocument/i.test(mime)
            ? 'pdf'
            : mime === 'application/vnd.whysignage.html5+zip' || mime === 'application/zip'
            ? 'web'
            : mime.startsWith('audio/')
            ? 'audio'
            : 'image';
          return {
            id: `it-${z.id}-${idx}`,
            media_id: mid,
            type,
            duration_ms: asset?.duration_ms || 10000,
            order: idx,
          };
        });
        if (webUrl) {
          const urlType = inferEasyUrlType(webUrl);
          items.push({
            id: `it-${z.id}-web`,
            type: urlType,
            url: webUrl,
            duration_ms: urlType === 'stream' ? 60000 : 20000,
            ...(urlType === 'stream' ? { audio_enabled: true } : {}),
            order: items.length,
          });
        }

        const pl = await api.createPlaylist({
          name: `Easy ${preset.label} - ${z.name}`,
          sync_enabled: false,
          items,
        });

        zonesSpec.push({
          id: z.id,
          name: z.name,
          x: z.x,
          y: z.y,
          w: z.w,
          h: z.h,
          z_index: i + 1,
          audio_enabled: zoneAudio[z.id] ?? i === 0,
          volume: 80,
          interactive: false,
          playlist_id: pl.id,
        });
      }

      const tpl = await api.createTemplate({
        name: `${preset.label} (${new Date().toLocaleTimeString()})`,
        width: preset.width * scale,
        height: preset.height * scale,
        zones: zonesSpec,
      });

      const targets =
        selectedDevices.length > 0
          ? selectedDevices
          : approvedDevices.filter((d) => !d.assignment_locked).map((d) => d.id);
      if (targets.length > 0) {
        await api.publish({ template_id: tpl.id, device_ids: targets });
      }
      await onRefresh();
      onNotify(`Pubblicazione completata su ${targets.length} schermi!`);
      setStep(1);
    } catch (err) {
      onNotify(err instanceof Error ? err.message : 'Errore durante la pubblicazione');
    } finally {
      setPublishing(false);
    }
  };

  return (
    <div className="space-y-6">
      <div className="rounded-2xl border border-slate-800 bg-[var(--ws-panel)] p-5 sm:p-6">
        <div className="flex flex-col sm:flex-row sm:items-center sm:justify-between gap-4 pb-5 mb-6 border-b border-slate-800/80">
          <div>
            <span className="inline-flex items-center rounded-full bg-emerald-500/15 px-2.5 py-0.5 text-xs font-medium text-emerald-300 border border-emerald-500/30">
              {t('console.easymode.quickMode')}
            </span>
            <h2 className="text-xl font-bold text-white mt-2">{t('console.easymode.publishInThreeSteps')}</h2>
          </div>

          <div className="flex items-center rounded-xl border border-slate-800 bg-[var(--ws-recessed)] p-1 gap-1">
            {[1, 2, 3].map((n) => (
              <button
                key={n}
                onClick={() => setStep(n as 1 | 2 | 3)}
                className={`px-3 py-1.5 rounded-lg text-xs font-semibold transition-colors ws-kpi-num ${
                  step === n
                    ? 'bg-[#2563eb] text-white'
                    : 'text-slate-400 hover:text-white hover:bg-slate-800/60'
                }`}
              >
                {t('console.easymode.step')} {n}
              </button>
            ))}
          </div>
        </div>

        {step === 1 && (
          <div className="space-y-4">
            <h3 className="text-sm font-semibold text-slate-300 flex items-center gap-2">
              <LayoutTemplate className="w-4 h-4 text-indigo-400" />
              {t('console.easymode.1ChooseALayout')}
            </h3>
            {canUseUhd && (
              <label className="flex items-center gap-2 text-sm text-slate-200">
                <input type="checkbox" checked={uhd} onChange={(e) => setUhd(e.target.checked)} />
                4K UHD ({preset.width * 2}×{preset.height * 2})
              </label>
            )}
            <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
              {presets.map((p) => (
                <button
                  key={p.id}
                  onClick={() => setPresetId(p.id)}
                  className={`text-left rounded-xl border p-4 transition-colors ${
                    preset.id === p.id
                      ? 'border-blue-500 bg-blue-500/10'
                      : 'border-slate-800 bg-[var(--ws-recessed)] hover:border-slate-700'
                  }`}
                >
                  <div className="flex items-center justify-between gap-2 mb-2">
                    <span className="font-semibold text-white">{p.label}</span>
                    <div className="flex items-center gap-1.5">
                      <span className="rounded bg-slate-800 px-2 py-0.5 text-[10px] font-medium text-slate-300">
                        {p.height > p.width
                          ? t('console.easymode.portrait916305')
                          : p.width / p.height > 2
                          ? t('console.easymode.ultrawide219307')
                          : t('console.easymode.landscape169')}
                      </span>
                      {preset.id === p.id && <CheckCircle2 className="w-5 h-5 text-indigo-400" />}
                    </div>
                  </div>
                  <p className="text-xs text-slate-400 mb-3">{p.description}</p>
                  <div className="h-28 w-full flex items-center justify-center rounded-lg border border-slate-800/80 bg-slate-900/70 p-2">
                    <div
                      data-orientation={p.height > p.width ? 'portrait' : 'landscape'}
                      className={`relative rounded border-2 border-slate-400/70 bg-slate-950 overflow-hidden shadow-md ${
                        p.height > p.width
                          ? 'h-24 aspect-[9/16]'
                          : p.width / p.height > 2
                          ? 'h-14 aspect-[21/9]'
                          : 'h-20 aspect-[16/9]'
                      }`}
                    >
                      {p.zones.map((z) => (
                        <div
                          key={z.id}
                          style={{
                            left: `${z.x * 100}%`,
                            top: `${z.y * 100}%`,
                            width: `${z.w * 100}%`,
                            height: `${z.h * 100}%`,
                          }}
                          className="absolute border border-indigo-400/50 bg-indigo-500/20 flex items-center justify-center text-[9px] leading-tight text-center px-0.5 text-indigo-200 font-medium"
                        >
                          {z.name}
                        </div>
                      ))}
                    </div>
                  </div>
                </button>
              ))}
            </div>
            <div className="flex justify-end">
              <button
                onClick={() => setStep(2)}
                className="rounded-lg bg-indigo-600 hover:bg-indigo-500 px-5 py-2.5 text-sm font-semibold text-white"
              >
                {t('console.easymode.chooseContent')}
              </button>
            </div>
          </div>
        )}

        {step === 2 && (
          <div className="space-y-4">
            <h3 className="text-sm font-semibold text-slate-300 flex items-center gap-2">
              <Upload className="w-4 h-4 text-indigo-400" />
              {t('console.easymode.2AddPhotosVideosPdfsOrLinks')}
            </h3>
            <div className="grid grid-cols-1 lg:grid-cols-2 gap-4">
              {preset.zones.map((z) => {
                const chosen = zoneMedia[z.id] || [];
                const audioOn = zoneAudio[z.id] ?? false;
                return (
                  <div key={z.id} className="rounded-xl border border-slate-800 bg-slate-950/60 p-4 space-y-3">
                    <div className="flex items-center justify-between">
                      <span className="font-semibold text-white">{z.name}</span>
                      <button
                        type="button"
                        onClick={() => setZoneAudio((prev) => ({ ...prev, [z.id]: !audioOn }))}
                        className={`inline-flex items-center gap-1.5 rounded-lg px-2.5 py-1 text-xs font-medium ${
                          audioOn
                            ? 'bg-emerald-500/20 text-emerald-300 border border-emerald-500/30'
                            : 'bg-slate-800 text-slate-400'
                        }`}
                      >
                        {audioOn ? <Volume2 className="w-3.5 h-3.5" /> : <VolumeX className="w-3.5 h-3.5" />}
                        {audioOn ? t('console.easymode.soundOn') : t('console.easymode.mute')}
                      </button>
                    </div>

                    <label
                      data-testid={`easy-dropzone-${z.id}`}
                      onDragOver={(e) => {
                        e.preventDefault();
                        setDragOverZoneId(z.id);
                      }}
                      onDragLeave={() => setDragOverZoneId((cur) => (cur === z.id ? null : cur))}
                      onDrop={(e) => {
                        e.preventDefault();
                        setDragOverZoneId((cur) => (cur === z.id ? null : cur));
                        void handleUploadForZone(z.id, e.dataTransfer.files);
                      }}
                      className={`flex flex-col items-center justify-center rounded-lg border border-dashed p-4 cursor-pointer text-center transition-colors ${
                        dragOverZoneId === z.id
                          ? 'border-indigo-400 bg-indigo-500/15'
                          : 'border-slate-700 hover:border-indigo-500'
                      }`}
                    >
                      <Upload className="w-5 h-5 text-slate-400 mb-1" />
                      <span className="text-xs text-slate-300">{t('console.easymode.dropFilesHereOrClickToUpload')}</span>
                      <input
                        type="file"
                        multiple
                        accept={SUPPORTED_MEDIA_ACCEPT}
                        className="hidden"
                        onChange={(e) => {
                          void handleUploadForZone(z.id, e.target.files);
                          e.currentTarget.value = '';
                        }}
                      />
                    </label>

                    <div className="flex items-center gap-2">
                      <Globe className="w-4 h-4 text-slate-400 shrink-0" />
                      <input
                        type="url"
                        placeholder={t('console.easymode.webAddressOrLiveStreamHttpsRtsp')}
                        value={zoneUrls[z.id] || ''}
                        onChange={(e) => setZoneUrls((prev) => ({ ...prev, [z.id]: e.target.value }))}
                        className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-1.5 text-xs text-white"
                      />
                    </div>

                    {media.length > 0 && (
                      <div className="max-h-36 overflow-y-auto space-y-1 pt-1">
                        {media.map((m) => {
                          const active = chosen.includes(m.id);
                          return (
                            <button
                              key={m.id}
                              type="button"
                              onClick={() => toggleMediaInZone(z.id, m.id)}
                              className={`w-full flex items-center justify-between rounded-md px-2.5 py-1.5 text-xs ${
                                active ? 'bg-indigo-600/30 text-indigo-200 border border-indigo-500/50' : 'bg-slate-900 text-slate-300'
                              }`}
                            >
                              <span className="truncate">{m.filename}</span>
                              {active && <Check className="w-3.5 h-3.5 shrink-0" />}
                            </button>
                          );
                        })}
                      </div>
                    )}
                    {chosen.length > 1 && (
                      <p className="text-[11px] text-indigo-300/90">
                        {chosen.length} {t('console.easymode.itemsSelectedImagesPlayFor10Seconds')}
                      </p>
                    )}
                  </div>
                );
              })}
            </div>
            <div className="flex justify-between">
              <button
                onClick={() => setStep(1)}
                className="rounded-lg border border-slate-700 px-4 py-2 text-sm text-slate-300"
              >
                {t('console.easymode.back')}
              </button>
              <button
                onClick={() => setStep(3)}
                className="rounded-lg bg-indigo-600 hover:bg-indigo-500 px-5 py-2.5 text-sm font-semibold text-white"
              >
                {t('console.easymode.chooseScreens')}
              </button>
            </div>
          </div>
        )}

        {step === 3 && (
          <div className="space-y-4">
            <h3 className="text-sm font-semibold text-slate-300 flex items-center gap-2">
              <Monitor className="w-4 h-4 text-indigo-400" />
              {t('console.easymode.3ChooseScreensAndPublish')}
            </h3>

            {approvedDevices.length === 0 ? (
              <div className="rounded-xl border border-amber-500/30 bg-amber-500/10 p-4 text-sm text-amber-200">
                {t('console.easymode.noApprovedScreensYetPairAScreen')}
              </div>
            ) : (
              <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-3 gap-3">
                {approvedDevices.map((d) => {
                  const locked = Boolean(d.assignment_locked);
                  const selected = !locked && selectedDevices.includes(d.id);
                  const city = extractCityFromLocation(d.location_label, d.lat, d.lng);
                  return (
                    <button
                      key={d.id}
                      type="button"
                      disabled={locked}
                      onClick={() =>
                        setSelectedDevices((prev) =>
                          prev.includes(d.id) ? prev.filter((x) => x !== d.id) : [...prev, d.id]
                        )
                      }
                      className={`flex items-center justify-between rounded-xl border p-3 text-left ${
                        locked
                          ? 'border-amber-500/30 bg-amber-500/5 opacity-60 cursor-not-allowed'
                          : selected
                          ? 'border-indigo-500 bg-indigo-500/15'
                          : 'border-slate-800 bg-slate-950/60'
                      }`}
                    >
                      <div>
                        <div className="font-medium text-white text-sm flex items-center gap-1.5">
                          <span>{d.name || d.hostname}</span>
                          {locked && <Lock className="w-3.5 h-3.5 text-amber-400" />}
                        </div>
                        <div className="text-xs text-slate-400">
                          {d.os_type} • {d.status} • {city}
                        </div>
                      </div>
                      {selected && <CheckCircle2 className="w-5 h-5 text-indigo-400" />}
                    </button>
                  );
                })}
              </div>
            )}

            <div className="flex justify-between pt-2">
              <button
                onClick={() => setStep(2)}
                className="rounded-lg border border-slate-700 px-4 py-2 text-sm text-slate-300"
              >
                {t('console.easymode.back')}
              </button>
              <button
                onClick={() => {
                  const targets =
                    selectedDevices.length > 0
                      ? approvedDevices.filter((d) => selectedDevices.includes(d.id) && !d.assignment_locked)
                      : approvedDevices.filter((d) => !d.assignment_locked);
                  if (targets.length > 0) {
                    setConfirmOpen(true);
                  } else {
                    void handlePublish();
                  }
                }}
                disabled={publishing}
                className="inline-flex items-center gap-2 rounded-lg bg-emerald-600 hover:bg-emerald-500 disabled:opacity-50 px-6 py-2.5 text-sm font-semibold text-white"
              >
                <Send className="w-4 h-4" />
                {publishing ? t('console.easymode.publishing') : t('easy.publishBtn')}
              </button>
            </div>
          </div>
        )}
      </div>

      <AssignmentConfirmModal
        open={confirmOpen}
        title={t('console.easymode.publishLayout')}
        targetSummary={`Preset: ${preset.label} · ${resolution}`}
        devices={
          selectedDevices.length > 0
            ? approvedDevices.filter((d) => selectedDevices.includes(d.id) && !d.assignment_locked)
            : approvedDevices.filter((d) => !d.assignment_locked)
        }
        lockedDevices={approvedDevices.filter((d) => d.assignment_locked)}
        confirming={publishing}
        confirmLabel="Conferma & Pubblica"
        onConfirm={() => {
          setConfirmOpen(false);
          void handlePublish();
        }}
        onCancel={() => setConfirmOpen(false)}
      />
    </div>
  );
};
