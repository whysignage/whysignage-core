import React, { useEffect, useId, useMemo, useRef, useState } from 'react';
import {
  Clock,
  Compass,
  Database,
  Eye,
  EyeOff,
  FileText,
  Film,
  Globe,
  Grid,
  Monitor,
  Music,
  Pause,
  Play,
  SkipBack,
  SkipForward,
  Square,
  X,
} from 'lucide-react';
import { getMediaContentUrl } from '../api';
import type {
  DataBoundSourceRecord,
  Device,
  ItemScheduleRule,
  MediaAsset,
  Playlist,
  PlaylistItemSpec,
  Template,
  TileViewport,
  WallLayout,
  ZoneSpec,
} from '../types';
import { ClockWidgetPreview } from './ClockWidgetPreview';
import { formatAspectLabel } from './VideowallCanvas';

const WEEKDAY_LABELS = ['Dom', 'Lun', 'Mar', 'Mer', 'Gio', 'Ven', 'Sab'];

function shiftHhmmAndWeekday(
  hhmm: string,
  weekday: number,
  offsetMin: number
): { hhmm: string; weekday: number } {
  const [hStr, mStr] = hhmm.split(':');
  const h = Number(hStr);
  const m = Number(mStr);
  if (!Number.isFinite(h) || !Number.isFinite(m)) {
    return { hhmm, weekday };
  }
  const rawMin = h * 60 + m - offsetMin;
  const dayShift = Math.floor(rawMin / 1440);
  const modMin = ((rawMin % 1440) + 1440) % 1440;
  const nextHh = String(Math.floor(modMin / 60)).padStart(2, '0');
  const nextMm = String(modMin % 60).padStart(2, '0');
  const nextDay = (((weekday + dayShift) % 7) + 7) % 7;
  return { hhmm: `${nextHh}:${nextMm}`, weekday: nextDay };
}

function isRuleActiveAt(
  rule: ItemScheduleRule | undefined,
  hhmm: string,
  weekday: number,
  displayUtcOffsetMin: number
): boolean {
  if (!rule) return true;
  const effective =
    rule.time_mode === 'local'
      ? { hhmm, weekday }
      : shiftHhmmAndWeekday(hhmm, weekday, displayUtcOffsetMin);
  if (
    rule.days_of_week &&
    rule.days_of_week.length > 0 &&
    !rule.days_of_week.includes(effective.weekday)
  ) {
    return false;
  }
  if (rule.start_hhmm && rule.end_hhmm) {
    if (rule.start_hhmm <= rule.end_hhmm) {
      if (effective.hhmm < rule.start_hhmm || effective.hhmm >= rule.end_hhmm) return false;
    } else if (effective.hhmm < rule.start_hhmm && effective.hhmm >= rule.end_hhmm) {
      return false;
    }
  }
  return true;
}

function parseRows(rawJson?: string): Array<Record<string, unknown>> {
  if (!rawJson) return [];
  try {
    const parsed = JSON.parse(rawJson);
    return Array.isArray(parsed) ? parsed : [];
  } catch {
    return [];
  }
}

interface PlaybackResult {
  item: PlaylistItemSpec | null;
  index: number;
  total: number;
  progress: number;
  durationMs: number;
  offsetStartMs: number;
}

function resolvePlaylistItemAt(
  pl: Playlist | undefined | null,
  elapsedMs: number,
  simHhmm: string,
  simDay: number,
  displayUtcOffsetMin: number
): PlaybackResult {
  if (!pl || pl.items.length === 0) {
    return { item: null, index: 0, total: 0, progress: 0, durationMs: 0, offsetStartMs: 0 };
  }
  const activeItems = [...pl.items]
    .sort((a, b) => a.order - b.order)
    .filter((it) => isRuleActiveAt(it.schedule_rule, simHhmm, simDay, displayUtcOffsetMin));
  if (activeItems.length === 0) {
    return { item: null, index: 0, total: 0, progress: 0, durationMs: 0, offsetStartMs: 0 };
  }
  const firstInfiniteIdx = activeItems.findIndex((it) => Boolean(it.infinite));
  if (firstInfiniteIdx >= 0) {
    let cursor = 0;
    for (let i = 0; i < firstInfiniteIdx; i++) {
      const dur = Math.max(1000, activeItems[i].duration_ms || 10000);
      if (elapsedMs < cursor + dur) {
        return {
          item: activeItems[i],
          index: i,
          total: activeItems.length,
          progress: Math.min(1, Math.max(0, (elapsedMs - cursor) / dur)),
          durationMs: dur,
          offsetStartMs: cursor,
        };
      }
      cursor += dur;
    }
    return {
      item: activeItems[firstInfiniteIdx],
      index: firstInfiniteIdx,
      total: activeItems.length,
      progress: 1,
      durationMs: Math.max(1000, activeItems[firstInfiniteIdx].duration_ms || 10000),
      offsetStartMs: cursor,
    };
  }
  const totalCycle = activeItems.reduce((acc, it) => acc + Math.max(1000, it.duration_ms || 10000), 0);
  const pos = ((elapsedMs % totalCycle) + totalCycle) % totalCycle;
  let cursor = 0;
  for (let i = 0; i < activeItems.length; i++) {
    const dur = Math.max(1000, activeItems[i].duration_ms || 10000);
    if (pos < cursor + dur) {
      return {
        item: activeItems[i],
        index: i,
        total: activeItems.length,
        progress: Math.min(1, Math.max(0, (pos - cursor) / dur)),
        durationMs: dur,
        offsetStartMs: cursor,
      };
    }
    cursor += dur;
  }
  return {
    item: activeItems[0],
    index: 0,
    total: activeItems.length,
    progress: 0,
    durationMs: Math.max(1000, activeItems[0].duration_ms || 10000),
    offsetStartMs: 0,
  };
}

export interface LiveVideowallPreviewProps {
  wall: WallLayout;
  tiles: TileViewport[];
  playlists: Playlist[];
  media: MediaAsset[];
  devices?: Device[];
  templates?: Template[];
  dataSources?: DataBoundSourceRecord[];
  onAssignPlaylist?: (playlistId: string) => void;
  inModal?: boolean;
}

export const LiveVideowallPreviewStage: React.FC<LiveVideowallPreviewProps> = ({
  wall,
  tiles,
  playlists,
  media,
  devices = [],
  templates = [],
  dataSources = [],
  onAssignPlaylist,
  inModal = false,
}) => {
  const rawMaskId = useId();
  const maskId = `vw-bezel-mask-${rawMaskId.replace(/[^a-zA-Z0-9_-]/g, '')}`;

  const now = useMemo(() => new Date(), []);
  const initialHhmm = `${String(now.getHours()).padStart(2, '0')}:${String(now.getMinutes()).padStart(2, '0')}`;

  const computeDefaultSource = (): string => {
    if (wall.playlist_id && playlists.some((p) => p.id === wall.playlist_id)) {
      return `playlist:${wall.playlist_id}`;
    }
    const devMap = new Map(devices.map((d) => [d.id, d]));
    const hasAssignedTemplate = tiles.some((t) => {
      const dev = t.device_id ? devMap.get(t.device_id) : undefined;
      return Boolean(dev?.template_id && templates.some((tpl) => tpl.id === dev.template_id));
    });
    if (hasAssignedTemplate) {
      return 'device-templates';
    }
    const firstNonEmpty = playlists.find((p) => p.items.length > 0);
    if (firstNonEmpty) {
      return `playlist:${firstNonEmpty.id}`;
    }
    if (templates.length > 0) {
      return `template:${templates[0].id}`;
    }
    return 'calibration';
  };

  const [sourceMode, setSourceMode] = useState<string>(computeDefaultSource);
  const lastContentSourceRef = useRef<string>(
    sourceMode !== 'calibration'
      ? sourceMode
      : playlists[0]
      ? `playlist:${playlists[0].id}`
      : templates[0]
      ? `template:${templates[0].id}`
      : 'calibration'
  );
  const [showPhysicalBezels, setShowPhysicalBezels] = useState(true);
  const [showTileLabels, setShowTileLabels] = useState(true);
  const [playing, setPlaying] = useState(true);
  const [speed, setSpeed] = useState<1 | 2>(1);
  const [simHhmm, setSimHhmm] = useState(initialHhmm);
  const [simDay, setSimDay] = useState<number>(now.getDay());
  const [simTzOffsetMin, setSimTzOffsetMin] = useState<number>(() => -now.getTimezoneOffset());
  const [elapsedMs, setElapsedMs] = useState(0);

  // Sync automatically if the user changes the wall's assigned playlist from outside
  useEffect(() => {
    if (wall.playlist_id && playlists.some((p) => p.id === wall.playlist_id)) {
      const nextSrc = `playlist:${wall.playlist_id}`;
      lastContentSourceRef.current = nextSrc;
      setSourceMode(nextSrc);
      setElapsedMs(0);
    }
  }, [wall.id, wall.playlist_id, playlists]);

  useEffect(() => {
    if (sourceMode !== 'calibration') {
      lastContentSourceRef.current = sourceMode;
    }
  }, [sourceMode]);

  useEffect(() => {
    if (!playing) return;
    const interval = window.setInterval(() => {
      setElapsedMs((prev) => prev + 250 * speed);
    }, 250);
    return () => window.clearInterval(interval);
  }, [playing, speed]);

  const deviceById = useMemo(() => new Map(devices.map((d) => [d.id, d])), [devices]);
  const templateById = useMemo(() => new Map(templates.map((tpl) => [tpl.id, tpl])), [templates]);
  const playlistById = useMemo(() => new Map(playlists.map((pl) => [pl.id, pl])), [playlists]);
  const mediaById = useMemo(() => new Map(media.map((m) => [m.id, m])), [media]);

  const activePlaylist = useMemo(() => {
    if (!sourceMode.startsWith('playlist:')) return null;
    return playlistById.get(sourceMode.slice('playlist:'.length)) || null;
  }, [sourceMode, playlistById]);

  const activeTemplate = useMemo(() => {
    if (!sourceMode.startsWith('template:')) return null;
    return templateById.get(sourceMode.slice('template:'.length)) || null;
  }, [sourceMode, templateById]);

  const playlistPlayback = useMemo(
    () => resolvePlaylistItemAt(activePlaylist, elapsedMs, simHhmm, simDay, simTzOffsetMin),
    [activePlaylist, elapsedMs, simHhmm, simDay, simTzOffsetMin]
  );

  const currentMedia = useMemo(
    () => (playlistPlayback.item?.media_id ? mediaById.get(playlistPlayback.item.media_id) : undefined),
    [mediaById, playlistPlayback.item]
  );

  const totalWMM = tiles[0]?.total_canvas_width_mm || wall.cols * wall.screen_width_mm;
  const totalHMM = tiles[0]?.total_canvas_height_mm || wall.rows * wall.screen_height_mm;
  const aspectRatio = totalWMM > 0 && totalHMM > 0 ? totalWMM / totalHMM : 16 / 9;

  const jumpToNextPlaylistSlot = () => {
    if (!activePlaylist || activePlaylist.items.length === 0) return;
    const sorted = [...activePlaylist.items]
      .sort((a, b) => a.order - b.order)
      .filter((it) => isRuleActiveAt(it.schedule_rule, simHhmm, simDay, simTzOffsetMin));
    if (sorted.length <= 1) return;
    const nextIdx = (playlistPlayback.index + 1) % sorted.length;
    let nextMs = 0;
    for (let i = 0; i < nextIdx; i++) {
      nextMs += Math.max(1000, sorted[i].duration_ms || 10000);
    }
    setElapsedMs(nextMs);
  };

  const renderDataBound = (item: PlaylistItemSpec) => {
    const src = dataSources.find((d) => d.id === item.data_source_id);
    const rows = parseRows(src?.cached_rows_json);
    const layout = item.widget_layout || 'table';
    const title = item.widget_title || src?.name || 'Data-Bound Widget';
    const cols = rows.length > 0 ? Object.keys(rows[0]).slice(0, 4) : [];

    if (layout === 'ticker') {
      const tickerText = rows
        .slice(0, 6)
        .map((r) => Object.values(r).filter(Boolean).join(': '))
        .join('  •  ');
      return (
        <div className="w-full h-full flex items-center gap-3 px-3 bg-slate-950/90 text-white ws-keep-white">
          <span className="rounded bg-blue-600 px-2 py-0.5 text-[10px] font-bold shrink-0">{title}</span>
          <span className="text-xs font-medium truncate">{tickerText || 'Nessun dato sincronizzato'}</span>
        </div>
      );
    }

    return (
      <div className="w-full h-full flex flex-col p-2.5 bg-slate-950/90 text-white ws-keep-white overflow-hidden">
        <div className="flex items-center justify-between gap-2 pb-1.5 mb-1.5 border-b border-slate-700/80 text-[11px] font-semibold">
          <span className="flex items-center gap-1.5 truncate">
            <Database className="w-3.5 h-3.5 text-emerald-400 shrink-0" />
            {title}
          </span>
          <span className="text-[10px] text-slate-300 font-mono">{layout}</span>
        </div>
        {rows.length === 0 ? (
          <div className="flex-1 flex items-center justify-center text-[11px] text-slate-400">
            Fonte dati vuota o non sincronizzata
          </div>
        ) : (
          <div className="flex-1 overflow-hidden space-y-1 text-[10px]">
            {rows.slice(0, 5).map((r, rIdx) => (
              <div
                key={rIdx}
                className="flex items-center justify-between gap-2 rounded bg-slate-900/80 px-2 py-1 border border-slate-800/80"
              >
                {cols.map((c) => (
                  <span key={c} className="truncate">
                    {String(r[c] ?? '')}
                  </span>
                ))}
              </div>
            ))}
          </div>
        )}
      </div>
    );
  };

  const renderZoneItem = (item: PlaylistItemSpec | null, asset?: MediaAsset, zoneFit?: string, label?: string) => {
    const objectFit =
      zoneFit === 'contain' ? 'object-contain' : zoneFit === 'fill' ? 'object-fill' : 'object-cover';

    if (!item) {
      return <WallCalibrationPattern wall={wall} aspectRatio={aspectRatio} />;
    }
    if (item.type === 'clock') {
      return <ClockWidgetPreview config={item.clock_config} />;
    }
    if (item.type === 'image' && asset) {
      return (
        <img
          src={getMediaContentUrl(asset.id)}
          alt={asset.filename}
          className={`w-full h-full ${objectFit}`}
        />
      );
    }
    if ((item.type === 'video' || item.type === 'stream') && asset) {
      return (
        <SyncedPreviewVideo
          key={asset.id}
          src={getMediaContentUrl(asset.id)}
          playing={playing}
          speed={speed}
          className={`w-full h-full ${objectFit}`}
        />
      );
    }
    if (item.type === 'web' && item.url) {
      return (
        <iframe
          src={item.url}
          title={label || item.url}
          className="w-full h-full border-0 bg-white"
        />
      );
    }
    if (item.type === 'databound') {
      return renderDataBound(item);
    }
    if (item.type === 'wayfinder') {
      return (
        <div className="w-full h-full flex flex-col items-center justify-center p-2 text-center bg-slate-950/90 text-white ws-keep-white">
          <Compass className="w-6 h-6 text-sky-400 mb-1" />
          <div className="text-xs font-semibold">Mappa Wayfinder Interattiva</div>
          <div className="text-[10px] text-slate-300">Navigazione A* Multi-Piano Offline</div>
        </div>
      );
    }
    return (
      <div className="w-full h-full flex flex-col items-center justify-center p-2 text-center bg-slate-950/90 text-white ws-keep-white">
        {item.type === 'pdf' ? (
          <FileText className="w-6 h-6 text-amber-400 mb-1" />
        ) : item.type === 'audio' ? (
          <Music className="w-6 h-6 text-sky-400 mb-1" />
        ) : (
          <Globe className="w-6 h-6 text-blue-400 mb-1" />
        )}
        <div className="text-xs font-semibold truncate max-w-full">
          {asset?.filename || item.url || item.type}
        </div>
      </div>
    );
  };

  const renderTemplateStage = (tpl: Template) => {
    const sortedZones: ZoneSpec[] = [...(tpl.zones || [])].sort((a, b) => a.z_index - b.z_index);
    return (
      <div className="relative w-full h-full overflow-hidden bg-black ws-keep-white">
        {sortedZones.map((z) => {
          const zPl = playlistById.get(z.playlist_id);
          const pb = zPl
            ? resolvePlaylistItemAt(zPl, elapsedMs, simHhmm, simDay, simTzOffsetMin)
            : z.fixed_item
            ? { item: z.fixed_item, index: 0, total: 1, progress: 1, durationMs: 0, offsetStartMs: 0 }
            : { item: null, index: 0, total: 0, progress: 0, durationMs: 0, offsetStartMs: 0 };
          const asset = pb.item?.media_id ? mediaById.get(pb.item.media_id) : undefined;
          return (
            <div
              key={z.id}
              style={{
                left: `${z.x * 100}%`,
                top: `${z.y * 100}%`,
                width: `${z.w * 100}%`,
                height: `${z.h * 100}%`,
                zIndex: z.z_index,
                opacity: z.opacity ?? 1,
                transform: z.rotation ? `rotate(${z.rotation}deg)` : undefined,
                backgroundColor:
                  z.background && z.background !== 'transparent' ? z.background : 'transparent',
              }}
              className="absolute overflow-hidden"
            >
              {pb.item ? renderZoneItem(pb.item, asset, z.fit, z.name) : <div className="w-full h-full" />}
            </div>
          );
        })}
      </div>
    );
  };

  const selectedPlaylistId = sourceMode.startsWith('playlist:')
    ? sourceMode.slice('playlist:'.length)
    : '';
  const canAssignCurrentPlaylist = Boolean(
    onAssignPlaylist && selectedPlaylistId && selectedPlaylistId !== (wall.playlist_id || '')
  );
  const currentItemLabel = playlistPlayback.item
    ? currentMedia?.filename ||
      playlistPlayback.item.url ||
      playlistPlayback.item.widget_title ||
      playlistPlayback.item.clock_config?.title ||
      playlistPlayback.item.type
    : '';

  const stageStyle: React.CSSProperties = inModal
    ? {
        aspectRatio: String(aspectRatio),
        width: '100%',
        maxHeight: '56vh',
        maxWidth: `min(100%, calc(56vh * ${aspectRatio}))`,
      }
    : {
        aspectRatio: String(aspectRatio),
        width: '100%',
        maxHeight: '520px',
        maxWidth: `min(100%, calc(520px * ${aspectRatio}))`,
      };

  return (
    <div className="space-y-3">
      {/* Live Content Source & Physical Bezel Toggle Bar */}
      <div className="flex flex-wrap items-center justify-between gap-2 text-xs">
        <div className="flex flex-wrap items-center gap-2 min-w-0 flex-1">
          <Film className="w-3.5 h-3.5 text-sky-400 shrink-0" />
          <select
            aria-label="Sorgente contenuti anteprima videowall"
            value={sourceMode}
            onChange={(e) => {
              setSourceMode(e.target.value);
              setElapsedMs(0);
            }}
            className="min-w-[220px] max-w-full rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-xs text-white"
          >
            {playlists.map((pl) => (
              <option key={pl.id} value={`playlist:${pl.id}`}>
                Playlist: {pl.name} ({pl.items.length} contenuti)
                {wall.playlist_id === pl.id ? ' ✓' : ''}
              </option>
            ))}
            {templates.map((tpl) => (
              <option key={tpl.id} value={`template:${tpl.id}`}>
                Template su tutto il muro: {tpl.name}
              </option>
            ))}
            {templates.length > 0 && devices.length > 0 && (
              <option value="device-templates">Template assegnati ai singoli schermi</option>
            )}
            <option value="calibration">Pattern di calibrazione cornici</option>
          </select>

          {(playlists.length > 0 || templates.length > 0) && (
            <button
              type="button"
              onClick={() => {
                if (sourceMode === 'calibration') {
                  const fallback =
                    lastContentSourceRef.current && lastContentSourceRef.current !== 'calibration'
                      ? lastContentSourceRef.current
                      : playlists[0]
                      ? `playlist:${playlists[0].id}`
                      : templates[0]
                      ? `template:${templates[0].id}`
                      : 'calibration';
                  setSourceMode(fallback);
                } else {
                  lastContentSourceRef.current = sourceMode;
                  setSourceMode('calibration');
                }
              }}
              className={`rounded-lg border px-2.5 py-1 text-xs font-semibold ${
                sourceMode === 'calibration'
                  ? 'border-sky-500/50 bg-sky-500/15 hover:bg-sky-500/25 text-sky-200'
                  : 'border-slate-700 bg-[var(--ws-recessed)] hover:border-sky-500/50 text-slate-200'
              }`}
            >
              {sourceMode === 'calibration' ? 'Torna alla Playlist' : 'Pattern Allineamento'}
            </button>
          )}

          {canAssignCurrentPlaylist && (
            <button
              type="button"
              onClick={() => onAssignPlaylist?.(selectedPlaylistId)}
              className="rounded-lg border border-emerald-500/40 bg-emerald-500/15 hover:bg-emerald-500/25 px-2.5 py-1 text-xs font-semibold text-emerald-200"
            >
              Usa questa Playlist sul Videowall
            </button>
          )}
        </div>

        <div className="flex flex-wrap items-center gap-2">
          <button
            type="button"
            onClick={() => setShowPhysicalBezels((v) => !v)}
            className={`inline-flex items-center gap-1.5 rounded-lg border px-2.5 py-1.5 text-xs font-semibold ${
              showPhysicalBezels
                ? 'border-sky-500/50 bg-sky-500/15 text-sky-200'
                : 'border-slate-700 bg-slate-900 text-slate-300'
            }`}
          >
            {showPhysicalBezels ? <Grid className="w-3.5 h-3.5" /> : <Square className="w-3.5 h-3.5" />}
            {showPhysicalBezels ? 'Vista Fisica (con Cornici)' : 'Contenuto Unificato'}
          </button>
          <button
            type="button"
            onClick={() => setShowTileLabels((v) => !v)}
            className="inline-flex items-center gap-1 rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-2.5 py-1.5 text-xs text-slate-200 hover:border-slate-500"
          >
            {showTileLabels ? <Eye className="w-3.5 h-3.5" /> : <EyeOff className="w-3.5 h-3.5" />}
            Etichette
          </button>
        </div>
      </div>

      {/* Live Transport & Dayparting Simulation Bar */}
      <div className="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-slate-800 bg-[var(--ws-recessed)] px-3 py-2 text-xs">
        <div className="flex flex-wrap items-center gap-2">
          <button
            type="button"
            onClick={() => setElapsedMs((v) => Math.max(0, v - 5000))}
            aria-label="Indietro 5s"
            className="rounded-lg border border-slate-700 bg-[var(--ws-panel)] px-2 py-1 text-slate-200 hover:border-blue-500"
          >
            <SkipBack className="w-3.5 h-3.5" />
          </button>
          <button
            type="button"
            onClick={() => setPlaying((p) => !p)}
            aria-label={playing ? 'Pausa simulazione videowall' : 'Avvia simulazione videowall'}
            className="inline-flex items-center gap-1 rounded-lg bg-[#2563eb] hover:bg-[#1d4ed8] px-3 py-1 font-semibold text-white"
          >
            {playing ? <Pause className="w-3.5 h-3.5" /> : <Play className="w-3.5 h-3.5" />}
            {playing ? 'Pausa' : 'Play'}
          </button>
          <button
            type="button"
            onClick={() => setElapsedMs((v) => v + 5000)}
            aria-label="Avanti 5s"
            className="rounded-lg border border-slate-700 bg-[var(--ws-panel)] px-2 py-1 text-slate-200 hover:border-blue-500"
          >
            <SkipForward className="w-3.5 h-3.5" />
          </button>
          <button
            type="button"
            onClick={() => setSpeed((s) => (s === 1 ? 2 : 1))}
            className="rounded-lg border border-slate-700 bg-[var(--ws-panel)] px-2.5 py-1 font-mono text-slate-200 hover:border-blue-500"
          >
            {speed}x
          </button>
          <span className="font-mono text-[11px] text-slate-400 ws-kpi-num">
            {Math.floor(elapsedMs / 1000)}s
          </span>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          <Clock className="w-3.5 h-3.5 text-blue-400" />
          <input
            type="time"
            aria-label="Orario simulato videowall"
            value={simHhmm}
            onChange={(e) => setSimHhmm(e.target.value)}
            className="rounded-lg border border-slate-700 bg-slate-950 px-2 py-1 text-xs font-mono text-white"
          />
          <select
            aria-label="Giorno simulato videowall"
            value={simDay}
            onChange={(e) => setSimDay(Number(e.target.value))}
            className="rounded-lg border border-slate-700 bg-slate-950 px-2 py-1 text-xs text-white"
          >
            {WEEKDAY_LABELS.map((lbl, idx) => (
              <option key={lbl} value={idx}>
                {lbl}
              </option>
            ))}
          </select>
          <select
            aria-label="Fuso orario simulato videowall"
            value={simTzOffsetMin}
            onChange={(e) => setSimTzOffsetMin(Number(e.target.value))}
            className="rounded-lg border border-slate-700 bg-slate-950 px-2 py-1 text-xs text-white"
          >
            <option value={-now.getTimezoneOffset()}>Locale Browser</option>
            <option value={0}>UTC (+0)</option>
            <option value={60}>Roma/Milano (UTC+1)</option>
            <option value={-300}>New York (UTC-5)</option>
            <option value={540}>Tokyo (UTC+9)</option>
          </select>
        </div>
      </div>

      {/* Multi-screen Single-Master Synchronized Preview Stage */}
      <div className="w-full flex justify-center rounded-xl border border-slate-800 bg-slate-950 p-3 sm:p-4 overflow-hidden">
        <div
          data-testid="videowall-preview-stage"
          className="relative overflow-hidden rounded border border-slate-800 bg-black ws-keep-white"
          style={stageStyle}
        >
          {sourceMode === 'device-templates' ? (
            tiles.map((t, idx) => {
              const dev = t.device_id ? deviceById.get(t.device_id) : undefined;
              const devTpl = dev?.template_id ? templateById.get(dev.template_id) : undefined;
              return (
                <div
                  key={`${t.row}-${t.col}-${idx}`}
                  data-testid={`preview-bezel-tile-${idx}`}
                  className="absolute overflow-hidden ring-1 ring-sky-400/60 bg-slate-950"
                  style={
                    showPhysicalBezels
                      ? {
                          left: `${t.crop_x * 100}%`,
                          top: `${t.crop_y * 100}%`,
                          width: `${t.crop_w * 100}%`,
                          height: `${t.crop_h * 100}%`,
                        }
                      : { inset: 0 }
                  }
                >
                  {devTpl ? (
                    renderTemplateStage(devTpl)
                  ) : (
                    <div className="w-full h-full flex flex-col items-center justify-center p-2 text-center bg-slate-900 text-slate-300">
                      <Monitor className="w-5 h-5 text-slate-400 mb-1" />
                      <span className="text-[11px] font-medium">
                        {dev ? `${dev.name} • Nessun template` : 'Schermo non assegnato'}
                      </span>
                    </div>
                  )}
                  {showTileLabels && (
                    <div className="pointer-events-none absolute top-1 left-1 rounded bg-slate-950/80 px-1.5 py-0.5 text-[10px] font-mono text-sky-300 border border-sky-500/30">
                      #{idx + 1} {formatAspectLabel(t.orientation, t.width_px, t.height_px)}
                      {t.width_px && t.height_px ? ` • ${t.width_px}×${t.height_px}` : ''}
                    </div>
                  )}
                </div>
              );
            })
          ) : (
            <>
              {/* Single synchronized master content across all screens (zero drift) */}
              <div className="absolute inset-0">
                {sourceMode === 'calibration' ? (
                  <WallCalibrationPattern wall={wall} aspectRatio={aspectRatio} />
                ) : activeTemplate ? (
                  renderTemplateStage(activeTemplate)
                ) : (
                  renderZoneItem(playlistPlayback.item, currentMedia, 'cover', wall.name)
                )}
              </div>

              {/* Physical bezel mask carving transparent cutouts for every tile */}
              {showPhysicalBezels && tiles.length > 0 && (
                <>
                  <svg
                    viewBox="0 0 1 1"
                    preserveAspectRatio="none"
                    aria-hidden="true"
                    className="pointer-events-none absolute inset-0 w-full h-full z-10"
                  >
                    <defs>
                      <mask id={maskId}>
                        <rect x="0" y="0" width="1" height="1" fill="white" />
                        {tiles.map((t, idx) => (
                          <rect
                            key={`cut-${idx}`}
                            x={t.crop_x}
                            y={t.crop_y}
                            width={t.crop_w}
                            height={t.crop_h}
                            fill="black"
                          />
                        ))}
                      </mask>
                    </defs>
                    <rect x="0" y="0" width="1" height="1" fill="#070b12" mask={`url(#${maskId})`} />
                  </svg>

                  {tiles.map((t, idx) => (
                    <div
                      key={`${t.row}-${t.col}-${idx}`}
                      data-testid={`preview-bezel-tile-${idx}`}
                      className="pointer-events-none absolute z-20 ring-1 ring-sky-400/60"
                      style={{
                        left: `${t.crop_x * 100}%`,
                        top: `${t.crop_y * 100}%`,
                        width: `${t.crop_w * 100}%`,
                        height: `${t.crop_h * 100}%`,
                      }}
                    >
                      {showTileLabels && (
                        <div className="absolute top-1 left-1 rounded bg-slate-950/80 px-1.5 py-0.5 text-[10px] font-mono text-sky-300 border border-sky-500/30">
                          #{idx + 1} {formatAspectLabel(t.orientation, t.width_px, t.height_px)}
                          {t.width_px && t.height_px ? ` • ${t.width_px}×${t.height_px}` : ''}
                        </div>
                      )}
                    </div>
                  ))}
                </>
              )}
            </>
          )}
        </div>
      </div>

      {/* Active Slot Status & Progress Bar */}
      {activePlaylist && activePlaylist.items.length > 0 && (
        <div className="rounded-xl border border-slate-800 bg-[var(--ws-recessed)] px-3 py-2 space-y-1.5 text-xs text-slate-300">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <span className="truncate">
              Playlist: <strong>{activePlaylist.name}</strong> • Slot{' '}
              <strong>
                {playlistPlayback.index + 1}/{playlistPlayback.total}
              </strong>
              {currentItemLabel ? ` — ${currentItemLabel}` : ''}
              {playlistPlayback.item?.infinite ? ' (∞ Illimitato)' : ''}
            </span>
            {activePlaylist.items.length > 1 && (
              <button
                type="button"
                onClick={jumpToNextPlaylistSlot}
                className="inline-flex items-center gap-1 rounded-lg border border-slate-700 bg-slate-900 hover:bg-slate-800 px-2.5 py-1 text-xs font-medium text-white shrink-0"
              >
                <Play className="w-3 h-3 text-emerald-400" />
                Contenuto Successivo ({playlistPlayback.index + 1}/{playlistPlayback.total})
              </button>
            )}
          </div>
          <div className="h-1.5 w-full rounded-full bg-slate-800 overflow-hidden">
            <div
              className="h-full bg-sky-400 transition-[width] duration-200"
              style={{ width: `${Math.round(playlistPlayback.progress * 100)}%` }}
            />
          </div>
        </div>
      )}
    </div>
  );
};

export const LiveVideowallPreviewModal: React.FC<
  LiveVideowallPreviewProps & { onClose: () => void }
> = ({
  wall,
  tiles,
  playlists,
  media,
  devices,
  templates,
  dataSources,
  onAssignPlaylist,
  onClose,
}) => {
  const totalWMM = tiles[0]?.total_canvas_width_mm || wall.cols * wall.screen_width_mm;
  const totalHMM = tiles[0]?.total_canvas_height_mm || wall.rows * wall.screen_height_mm;

  return (
    <div
      className="fixed inset-0 z-50 flex items-center justify-center ws-backdrop p-4"
      role="dialog"
      aria-modal="true"
      aria-label={`Anteprima Live Videowall ${wall.name}`}
    >
      <div className="w-full max-w-5xl rounded-2xl border border-slate-700 bg-[var(--ws-panel)] p-5 space-y-4 shadow-2xl max-h-[94vh] overflow-y-auto">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div>
            <h3 className="text-base font-bold text-white flex items-center gap-2">
              <Eye className="w-4 h-4 text-sky-400" />
              Anteprima Live Videowall — {wall.name}
            </h3>
            <p className="text-xs text-slate-400">
              Dimensione fisica totale: {Math.round(totalWMM)}×{Math.round(totalHMM)} mm • Cornice H{' '}
              {wall.bezel_left_mm + wall.bezel_right_mm}mm / V {wall.bezel_top_mm + wall.bezel_bottom_mm}
              mm • {tiles.length} schermi
            </p>
          </div>
          <button
            type="button"
            aria-label="Chiudi anteprima videowall"
            onClick={onClose}
            className="rounded-lg p-1.5 text-slate-400 hover:bg-slate-800 hover:text-white"
          >
            <X className="w-4 h-4" />
          </button>
        </div>

        <LiveVideowallPreviewStage
          wall={wall}
          tiles={tiles}
          playlists={playlists}
          media={media}
          devices={devices}
          templates={templates}
          dataSources={dataSources}
          onAssignPlaylist={onAssignPlaylist}
          inModal
        />
      </div>
    </div>
  );
};

const SyncedPreviewVideo: React.FC<{
  src: string;
  playing: boolean;
  speed: 1 | 2;
  className?: string;
}> = ({ src, playing, speed, className }) => {
  const ref = useRef<HTMLVideoElement | null>(null);

  useEffect(() => {
    const el = ref.current;
    if (!el) return;
    try {
      el.playbackRate = speed;
      if (playing) {
        el.play()?.catch?.(() => {});
      } else {
        el.pause?.();
      }
    } catch {
      // Ignore media playback restrictions in test DOM environments.
    }
  }, [playing, speed, src]);

  return (
    <video
      ref={ref}
      src={src}
      autoPlay={playing}
      loop
      muted
      playsInline
      className={className}
    />
  );
};

const WallCalibrationPattern: React.FC<{
  wall: WallLayout;
  aspectRatio: number;
}> = ({ wall, aspectRatio }) => {
  const svgW = 1000;
  const svgH = Math.max(200, Math.round(1000 / Math.max(0.2, aspectRatio)));
  const radius = Math.round(Math.min(svgW, svgH) * 0.36);
  return (
    <div className="w-full h-full relative bg-gradient-to-br from-slate-900 via-sky-950 to-emerald-950 flex flex-col items-center justify-center overflow-hidden">
      <svg
        viewBox={`0 0 ${svgW} ${svgH}`}
        preserveAspectRatio="none"
        className="absolute inset-0 w-full h-full opacity-55"
      >
        <line x1="0" y1="0" x2={svgW} y2={svgH} stroke="#38bdf8" strokeWidth="4" />
        <line x1={svgW} y1="0" x2="0" y2={svgH} stroke="#10b981" strokeWidth="4" />
        <circle
          cx={svgW / 2}
          cy={svgH / 2}
          r={radius}
          fill="none"
          stroke="#f8fafc"
          strokeWidth="4"
          strokeDasharray="12 8"
        />
      </svg>
      <div className="relative z-10 text-center px-6 py-4 rounded-2xl bg-slate-950/75 border border-sky-400/40 backdrop-blur-sm">
        <div className="text-xl sm:text-2xl font-bold text-white tracking-wide">{wall.name}</div>
        <div className="text-xs text-sky-300 mt-1">
          Pattern di calibrazione cornici — linee diagonali e cerchio devono risultare continui tra gli schermi
        </div>
      </div>
    </div>
  );
};
