import React, { useEffect, useMemo, useState } from 'react';
import {
  Clock,
  Compass,
  Database,
  Eye,
  EyeOff,
  FileText,
  Globe,
  Music,
  Pause,
  Play,
  SkipBack,
  SkipForward,
  X,
} from 'lucide-react';
import { getMediaContentUrl } from '../api';
import type {
  DataBoundSourceRecord,
  ItemScheduleRule,
  MediaAsset,
  Playlist,
  PlaylistItemSpec,
  ZoneSpec,
} from '../types';
import { ClockWidgetPreview } from './ClockWidgetPreview';

interface LiveTemplatePreviewModalProps {
  name: string;
  canvasDim: { width: number; height: number };
  zones: ZoneSpec[];
  playlists: Playlist[];
  media: MediaAsset[];
  dataSources: DataBoundSourceRecord[];
  onClose: () => void;
}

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
    } else {
      if (effective.hhmm < rule.start_hhmm && effective.hhmm >= rule.end_hhmm) return false;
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

export const LiveTemplatePreviewModal: React.FC<LiveTemplatePreviewModalProps> = ({
  name,
  canvasDim,
  zones,
  playlists,
  media,
  dataSources,
  onClose,
}) => {
  const now = new Date();
  const initialHhmm = `${String(now.getHours()).padStart(2, '0')}:${String(now.getMinutes()).padStart(2, '0')}`;

  const [playing, setPlaying] = useState(true);
  const [speed, setSpeed] = useState<1 | 2>(1);
  const [showZoneLabels, setShowZoneLabels] = useState(true);
  const [simHhmm, setSimHhmm] = useState(initialHhmm);
  const [simDay, setSimDay] = useState<number>(now.getDay());
  const [simTzOffsetMin, setSimTzOffsetMin] = useState<number>(() => -now.getTimezoneOffset());
  const [elapsedMs, setElapsedMs] = useState(0);

  useEffect(() => {
    if (!playing) return;
    const interval = window.setInterval(() => {
      setElapsedMs((prev) => prev + 250 * speed);
    }, 250);
    return () => window.clearInterval(interval);
  }, [playing, speed]);

  const sortedZones = useMemo(() => [...zones].sort((a, b) => a.z_index - b.z_index), [zones]);

  const resolveZonePlayback = (zone: ZoneSpec): { item: PlaylistItemSpec | null; index: number; total: number; progress: number } => {
    const pl = playlists.find((p) => p.id === zone.playlist_id);
    if (!pl && zone.fixed_item) {
      return { item: zone.fixed_item, index: 0, total: 1, progress: 1 };
    }
    if (!pl || pl.items.length === 0) {
      return { item: null, index: 0, total: 0, progress: 0 };
    }
    const activeItems = [...pl.items]
      .sort((a, b) => a.order - b.order)
      .filter((it) => isRuleActiveAt(it.schedule_rule, simHhmm, simDay, simTzOffsetMin));
    if (activeItems.length === 0) {
      return { item: null, index: 0, total: 0, progress: 0 };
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
            progress: (elapsedMs - cursor) / dur,
          };
        }
        cursor += dur;
      }
      return {
        item: activeItems[firstInfiniteIdx],
        index: firstInfiniteIdx,
        total: activeItems.length,
        progress: 1,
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
          progress: (pos - cursor) / dur,
        };
      }
      cursor += dur;
    }
    return { item: activeItems[0], index: 0, total: activeItems.length, progress: 0 };
  };

  const renderDataBoundPreview = (item: PlaylistItemSpec) => {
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

  return (
    <div
      className="fixed inset-0 z-50 flex items-center justify-center ws-backdrop p-4"
      role="dialog"
      aria-modal="true"
      aria-label={`Simulazione Live Player ${name}`}
    >
      <div className="w-full max-w-5xl rounded-2xl border border-slate-700 bg-[var(--ws-panel)] p-4 sm:p-5 space-y-3 shadow-2xl">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div>
            <h3 className="text-sm sm:text-base font-bold text-white">
              Simulazione Live Player — {name}
            </h3>
            <p className="text-[11px] text-slate-400">
              Anteprima fedele multizona ({canvasDim.width}x{canvasDim.height}) con dayparting e playlist in tempo reale
            </p>
          </div>
          <button
            type="button"
            onClick={onClose}
            aria-label="Chiudi Anteprima"
            className="inline-flex items-center gap-1 rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-3 py-1.5 text-xs font-semibold text-white hover:border-slate-500"
          >
            <X className="w-3.5 h-3.5" />
            Chiudi
          </button>
        </div>

        {/* Transport & Dayparting Simulation Bar */}
        <div className="flex flex-wrap items-center justify-between gap-3 rounded-xl border border-slate-800 bg-[var(--ws-recessed)] px-3 py-2 text-xs">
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
              aria-label={playing ? 'Pausa simulazione' : 'Avvia simulazione'}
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
              aria-label="Orario simulato"
              value={simHhmm}
              onChange={(e) => setSimHhmm(e.target.value)}
              className="rounded-lg border border-slate-700 bg-slate-950 px-2 py-1 text-xs font-mono text-white"
            />
            <select
              aria-label="Giorno simulato"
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
              aria-label="Fuso orario simulato"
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
            <button
              type="button"
              onClick={() => setShowZoneLabels((v) => !v)}
              className="inline-flex items-center gap-1 rounded-lg border border-slate-700 bg-[var(--ws-panel)] px-2.5 py-1 text-xs text-slate-200"
            >
              {showZoneLabels ? <Eye className="w-3.5 h-3.5" /> : <EyeOff className="w-3.5 h-3.5" />}
              Etichette
            </button>
          </div>
        </div>

        {/* Faithful Aspect-Ratio Stage */}
        <div
          className="relative w-full max-h-[62vh] mx-auto rounded-xl overflow-hidden border border-slate-700 bg-black ws-keep-white"
          style={{
            aspectRatio: `${canvasDim.width} / ${canvasDim.height}`,
          }}
        >
          {sortedZones.map((z) => {
            const pb = resolveZonePlayback(z);
            const item = pb.item;
            const asset = item?.media_id ? media.find((m) => m.id === item.media_id) : undefined;
            const objectFit =
              z.fit === 'contain' ? 'object-contain' : z.fit === 'fill' ? 'object-fill' : 'object-cover';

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
                  borderRadius: z.border_radius ? `${z.border_radius}px` : undefined,
                  borderWidth: z.border_width ? `${z.border_width}px` : undefined,
                  borderStyle: z.border_width ? 'solid' : undefined,
                  borderColor: z.border_width ? z.border_color || '#ffffff' : undefined,
                  backgroundColor:
                    z.background && z.background !== 'transparent' ? z.background : 'transparent',
                }}
                className="absolute overflow-hidden border border-white/20"
              >
                {!item ? (
                  <div className="w-full h-full" />
                ) : item.type === 'clock' ? (
                  <ClockWidgetPreview config={item.clock_config} compact />
                ) : item.type === 'image' && asset ? (
                  <img
                    src={getMediaContentUrl(asset.id)}
                    alt={asset.filename}
                    className={`w-full h-full ${objectFit}`}
                  />
                ) : (item.type === 'video' || item.type === 'stream') && asset ? (
                  <video
                    key={asset.id}
                    src={getMediaContentUrl(asset.id)}
                    autoPlay
                    loop
                    muted
                    playsInline
                    className={`w-full h-full ${objectFit}`}
                  />
                ) : item.type === 'web' && item.url ? (
                  <iframe
                    src={item.url}
                    title={z.name}
                    className="w-full h-full border-0 bg-white"
                  />
                ) : item.type === 'databound' ? (
                  renderDataBoundPreview(item)
                ) : item.type === 'wayfinder' ? (
                  <div className="w-full h-full flex flex-col items-center justify-center p-2 text-center bg-slate-950/90 text-white ws-keep-white">
                    <Compass className="w-6 h-6 text-sky-400 mb-1" />
                    <div className="text-xs font-semibold">Mappa Wayfinder Interattiva</div>
                    <div className="text-[10px] text-slate-300">Navigazione A* Multi-Piano Offline</div>
                  </div>
                ) : (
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
                )}

                {showZoneLabels && (
                  <div className="pointer-events-none absolute top-1.5 left-1.5 right-1.5 flex items-center justify-between gap-2 text-[10px] text-white ws-keep-white">
                    <span className="rounded bg-black/75 px-2 py-0.5 font-semibold truncate">
                      {z.name} • Z:{z.z_index}
                      {pb.total > 0 ? ` • #${pb.index + 1}/${pb.total}` : ''}
                    </span>
                    {item && (
                      <span className="rounded bg-black/75 px-1.5 py-0.5 font-mono">
                        {item.transition || 'fade'}
                      </span>
                    )}
                  </div>
                )}
              </div>
            );
          })}
        </div>
      </div>
    </div>
  );
};
