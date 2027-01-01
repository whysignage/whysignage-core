import { useI18n } from '../i18n';
import React, { useRef, useState } from 'react';
import {
  AlignCenterHorizontal,
  AlignCenterVertical,
  AlignEndHorizontal,
  AlignEndVertical,
  AlignStartHorizontal,
  AlignStartVertical,
  Clock,
  Compass,
  Database,
  FileText,
  Globe,
  Grid,
  Hand,
  Lock,
  Maximize2,
  Music,
  ShieldCheck,
  Volume2,
  VolumeX,
} from 'lucide-react';
import { getMediaContentUrl } from '../api';
import type {
  DataBoundSourceRecord,
  MediaAsset,
  Playlist,
  PlaylistItemSpec,
  WayfinderBuildingRecord,
  ZoneSpec,
} from '../types';
import { ClockWidgetPreview } from './ClockWidgetPreview';

export type ResizeHandle = 'nw' | 'n' | 'ne' | 'e' | 'se' | 's' | 'sw' | 'w';

interface WysiwygZoneCanvasProps {
  canvasDim: { width: number; height: number };
  zones: ZoneSpec[];
  selectedZoneId: string;
  playlists: Playlist[];
  media: MediaAsset[];
  dataSources: DataBoundSourceRecord[];
  wayfinderBuildings: WayfinderBuildingRecord[];
  isZoneLocked?: (zone: ZoneSpec) => boolean;
  onSelectZone: (zoneId: string) => void;
  onUpdateZonesLive: (next: ZoneSpec[]) => void;
  onCommitZones: (next: ZoneSpec[]) => void;
  onAssignPlaylistToZone: (zoneId: string, playlistId: string) => void;
}

const ZONE_ACCENTS = ['#2563eb', '#059669', '#d97706', '#db2777', '#0284c7'];

type DragSession =
  | {
      kind: 'move';
      zoneId: string;
      startX: number;
      startY: number;
      orig: ZoneSpec;
      latestZones: ZoneSpec[];
    }
  | {
      kind: 'resize';
      zoneId: string;
      handle: ResizeHandle;
      startX: number;
      startY: number;
      orig: ZoneSpec;
      latestZones: ZoneSpec[];
    };

function roundCoord(val: number): number {
  return Math.round(val * 1000) / 1000;
}

export const WysiwygZoneCanvas: React.FC<WysiwygZoneCanvasProps> = ({
  canvasDim,
  zones,
  selectedZoneId,
  playlists,
  media,
  dataSources,
  wayfinderBuildings,
  isZoneLocked,
  onSelectZone,
  onUpdateZonesLive,
  onCommitZones,
  onAssignPlaylistToZone,
}) => {
  const { t } = useI18n();
  const stageRef = useRef<HTMLDivElement | null>(null);
  const dragSessionRef = useRef<DragSession | null>(null);

  const [snapMode, setSnapMode] = useState<'0.05' | '0.01' | 'free'>('0.05');
  const [showGrid, setShowGrid] = useState(true);
  const [showSafeArea, setShowSafeArea] = useState(true);
  const [zoomScale, setZoomScale] = useState<number>(1);
  const [dragOverZoneId, setDragOverZoneId] = useState<string | null>(null);
  const [guides, setGuides] = useState<{ x: number | null; y: number | null }>({
    x: null,
    y: null,
  });

  const sortedZones = zones.toSorted((a, b) => a.z_index - b.z_index);
  const selectedZone = zones.find((z) => z.id === selectedZoneId) || null;

  const snapValue = (raw: number, stepMode: '0.05' | '0.01' | 'free'): number => {
    if (stepMode === 'free') return raw;
    const step = Number(stepMode);
    return Math.round(raw / step) * step;
  };

  const snapEdgeWithGuides = (
    targetX: number,
    targetY: number,
    w: number,
    h: number,
    activeId: string
  ): { x: number; y: number; gx: number | null; gy: number | null } => {
    const tol = 0.015;
    let gx: number | null = null;
    let gy: number | null = null;

    const xCandidates = [0, 0.5, 1];
    const yCandidates = [0, 0.5, 1];
    for (const z of zones) {
      if (z.id === activeId) continue;
      xCandidates.push(z.x, z.x + z.w / 2, z.x + z.w);
      yCandidates.push(z.y, z.y + z.h / 2, z.y + z.h);
    }

    let nextX = snapValue(targetX, snapMode);
    for (const cx of xCandidates) {
      if (Math.abs(targetX - cx) < tol) {
        nextX = cx;
        gx = cx;
        break;
      }
      if (Math.abs(targetX + w - cx) < tol) {
        nextX = cx - w;
        gx = cx;
        break;
      }
      if (Math.abs(targetX + w / 2 - cx) < tol) {
        nextX = cx - w / 2;
        gx = cx;
        break;
      }
    }

    let nextY = snapValue(targetY, snapMode);
    for (const cy of yCandidates) {
      if (Math.abs(targetY - cy) < tol) {
        nextY = cy;
        gy = cy;
        break;
      }
      if (Math.abs(targetY + h - cy) < tol) {
        nextY = cy - h;
        gy = cy;
        break;
      }
      if (Math.abs(targetY + h / 2 - cy) < tol) {
        nextY = cy - h / 2;
        gy = cy;
        break;
      }
    }

    return {
      x: roundCoord(Math.max(0, Math.min(1 - w, nextX))),
      y: roundCoord(Math.max(0, Math.min(1 - h, nextY))),
      gx,
      gy,
    };
  };

  const beginMove = (e: React.PointerEvent, zone: ZoneSpec) => {
    if (e.button !== 0) return;
    e.stopPropagation();
    onSelectZone(zone.id);
    if (isZoneLocked?.(zone)) return;
    dragSessionRef.current = {
      kind: 'move',
      zoneId: zone.id,
      startX: e.clientX,
      startY: e.clientY,
      orig: { ...zone },
      latestZones: zones,
    };
    (e.currentTarget as HTMLElement).setPointerCapture?.(e.pointerId);
  };

  const beginResize = (e: React.PointerEvent, zone: ZoneSpec, handle: ResizeHandle) => {
    if (e.button !== 0) return;
    e.stopPropagation();
    onSelectZone(zone.id);
    if (isZoneLocked?.(zone)) return;
    dragSessionRef.current = {
      kind: 'resize',
      zoneId: zone.id,
      handle,
      startX: e.clientX,
      startY: e.clientY,
      orig: { ...zone },
      latestZones: zones,
    };
    (e.currentTarget as HTMLElement).setPointerCapture?.(e.pointerId);
  };

  const handlePointerMove = (e: React.PointerEvent) => {
    const sess = dragSessionRef.current;
    const stageEl = stageRef.current;
    if (!sess || !stageEl) return;
    const rect = stageEl.getBoundingClientRect();
    if (rect.width <= 0 || rect.height <= 0) return;

    const dx = (e.clientX - sess.startX) / rect.width;
    const dy = (e.clientY - sess.startY) / rect.height;
    const orig = sess.orig;

    if (sess.kind === 'move') {
      const snapped = snapEdgeWithGuides(orig.x + dx, orig.y + dy, orig.w, orig.h, orig.id);
      setGuides({ x: snapped.gx, y: snapped.gy });
      const next = zones.map((z) =>
        z.id === orig.id ? { ...z, x: snapped.x, y: snapped.y } : z
      );
      sess.latestZones = next;
      onUpdateZonesLive(next);
      return;
    }

    // Resize handling
    let x = orig.x;
    let y = orig.y;
    let w = orig.w;
    let h = orig.h;
    const minSize = 0.05;
    const hnd = sess.handle;

    if (hnd.includes('e')) {
      w = Math.max(minSize, Math.min(1 - orig.x, snapValue(orig.w + dx, snapMode)));
    }
    if (hnd.includes('s')) {
      h = Math.max(minSize, Math.min(1 - orig.y, snapValue(orig.h + dy, snapMode)));
    }
    if (hnd.includes('w')) {
      const rightEdge = orig.x + orig.w;
      const candidateX = Math.max(0, Math.min(rightEdge - minSize, snapValue(orig.x + dx, snapMode)));
      w = rightEdge - candidateX;
      x = candidateX;
    }
    if (hnd.includes('n')) {
      const bottomEdge = orig.y + orig.h;
      const candidateY = Math.max(0, Math.min(bottomEdge - minSize, snapValue(orig.y + dy, snapMode)));
      h = bottomEdge - candidateY;
      y = candidateY;
    }

    const next = zones.map((z) =>
      z.id === orig.id
        ? { ...z, x: roundCoord(x), y: roundCoord(y), w: roundCoord(w), h: roundCoord(h) }
        : z
    );
    sess.latestZones = next;
    onUpdateZonesLive(next);
  };

  const endPointerSession = () => {
    const sess = dragSessionRef.current;
    if (!sess) return;
    dragSessionRef.current = null;
    setGuides({ x: null, y: null });
    onCommitZones(sess.latestZones);
  };

  const applySelectedPatch = (patch: Partial<ZoneSpec>) => {
    if (!selectedZone || isZoneLocked?.(selectedZone)) return;
    onCommitZones(
      zones.map((z) => (z.id === selectedZone.id ? { ...z, ...patch } : z))
    );
  };

  const renderZoneContentPreview = (z: ZoneSpec, idx: number) => {
    const pl = playlists.find((p) => p.id === z.playlist_id);
    const objectFit =
      z.fit === 'contain' ? 'object-contain' : z.fit === 'fill' ? 'object-fill' : 'object-cover';

    const renderItemVisual = (item: PlaylistItemSpec, labelSuffix: string) => {
      const asset = item.media_id ? media.find((m) => m.id === item.media_id) : undefined;
      if (item.type === 'clock') {
        return <ClockWidgetPreview config={item.clock_config} compact />;
      }
      if (item.type === 'image' && asset) {
        return (
          <img
            src={getMediaContentUrl(asset.id)}
            alt={asset.filename}
            draggable={false}
            className={`w-full h-full pointer-events-none ${objectFit}`}
          />
        );
      }
      if ((item.type === 'video' || item.type === 'stream') && asset) {
        return (
          <video
            src={getMediaContentUrl(asset.id)}
            muted
            playsInline
            preload="metadata"
            className={`w-full h-full pointer-events-none ${objectFit}`}
          />
        );
      }
      if (item.type === 'databound') {
        const ds = dataSources.find((d) => d.id === item.data_source_id);
        let rowCount = 0;
        try {
          const parsed = JSON.parse(ds?.cached_rows_json || '[]');
          rowCount = Array.isArray(parsed) ? parsed.length : 0;
        } catch {
          rowCount = 0;
        }
        return (
          <div className="w-full h-full flex flex-col items-center justify-center p-2 bg-slate-950/85 text-white ws-keep-white text-center">
            <Database className="w-5 h-5 text-emerald-400 mb-1" />
            <div className="text-[11px] font-semibold truncate max-w-full">
              {item.widget_title || ds?.name || labelSuffix}
            </div>
            <div className="text-[10px] text-slate-300">
              {t('console.wysiwygzonecanvas.widget')} {item.widget_layout || 'table'} • {rowCount} {t('console.wysiwygzonecanvas.rows')}
            </div>
          </div>
        );
      }
      if (item.type === 'wayfinder') {
        const bldg = wayfinderBuildings.find((b) => b.id === item.wayfinder_building_id);
        return (
          <div className="w-full h-full flex flex-col items-center justify-center p-2 bg-slate-950/85 text-white ws-keep-white text-center">
            <Compass className="w-5 h-5 text-sky-400 mb-1" />
            <div className="text-[11px] font-semibold truncate max-w-full">
              {bldg?.name || t('console.wysiwygzonecanvas.interactiveMap')}
            </div>
            <div className="text-[10px] text-slate-300">{t('console.wysiwygzonecanvas.multiLevelNavigation')}</div>
          </div>
        );
      }
      return (
        <div className="w-full h-full flex flex-col items-center justify-center p-2 bg-slate-950/85 text-white ws-keep-white text-center">
          {item.type === 'pdf' ? (
            <FileText className="w-5 h-5 text-amber-400 mb-1" />
          ) : item.type === 'audio' ? (
            <Music className="w-5 h-5 text-sky-400 mb-1" />
          ) : (
            <Globe className="w-5 h-5 text-blue-400 mb-1" />
          )}
          <div className="text-[11px] font-semibold truncate max-w-full">
            {asset?.filename || item.url || labelSuffix}
          </div>
          <div className="text-[10px] text-slate-300">{labelSuffix}</div>
        </div>
      );
    };

    if (!pl && z.fixed_item) {
      return renderItemVisual(z.fixed_item, 'Contenuto Fisso');
    }

    if (!pl) {
      return (
        <div
          className="w-full h-full flex flex-col items-center justify-center p-2 text-center select-none"
          style={{
            backgroundColor:
              z.background && z.background !== 'transparent'
                ? z.background
                : `${ZONE_ACCENTS[idx % ZONE_ACCENTS.length]}30`,
          }}
        >
          <span className="text-xs font-semibold text-white">{z.name}</span>
          <span className="text-[10px] text-slate-300 mt-0.5">
            {t('console.wysiwygzonecanvas.dropAPlaylistHereOrChooseFixed')}
          </span>
        </div>
      );
    }

    const sortedItems = pl.items.toSorted((a, b) => a.order - b.order);
    const first = sortedItems[0];

    if (!first) {
      return (
        <div className="w-full h-full flex flex-col items-center justify-center p-2 text-center bg-slate-950/80 text-white ws-keep-white">
          <span className="text-xs font-semibold">{pl.name}</span>
          <span className="text-[10px] text-slate-300">{t('console.wysiwygzonecanvas.emptyPlaylist')}</span>
        </div>
      );
    }

    return renderItemVisual(first, `${pl.name} (${pl.items.length} slot)`);
  };

  const HANDLES: Array<{ id: ResizeHandle; cls: string; cursor: string }> = [
    { id: 'nw', cls: '-top-1.5 -left-1.5', cursor: 'nwse-resize' },
    { id: 'n', cls: '-top-1.5 left-1/2 -translate-x-1/2', cursor: 'ns-resize' },
    { id: 'ne', cls: '-top-1.5 -right-1.5', cursor: 'nesw-resize' },
    { id: 'e', cls: 'top-1/2 -translate-y-1/2 -right-1.5', cursor: 'ew-resize' },
    { id: 'se', cls: '-bottom-1.5 -right-1.5', cursor: 'nwse-resize' },
    { id: 's', cls: '-bottom-1.5 left-1/2 -translate-x-1/2', cursor: 'ns-resize' },
    { id: 'sw', cls: '-bottom-1.5 -left-1.5', cursor: 'nesw-resize' },
    { id: 'w', cls: 'top-1/2 -translate-y-1/2 -left-1.5', cursor: 'ew-resize' },
  ];

  return (
    <div className="space-y-3 w-full">
      {/* Canvas Controls & Quick Alignment Bar */}
      <div className="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-slate-800 bg-[var(--ws-recessed)] px-3 py-2 text-[11px]">
        <div className="flex flex-wrap items-center gap-1.5">
          <span className="text-slate-400 font-medium">{t('console.wysiwygzonecanvas.snap')}</span>
          {(
            [
              { id: '0.05', label: t('console.wysiwygzonecanvas.grid5') },
              { id: '0.01', label: t('console.wysiwygzonecanvas.fine1') },
              { id: 'free', label: t('console.wysiwygzonecanvas.free') },
            ] as const
          ).map((opt) => (
            <button
              key={opt.id}
              type="button"
              onClick={() => setSnapMode(opt.id)}
              className={`rounded px-2 py-0.5 font-medium border ${
                snapMode === opt.id
                  ? 'bg-blue-600 text-white border-blue-500'
                  : 'bg-[var(--ws-panel)] text-slate-300 border-slate-700'
              }`}
            >
              {opt.label}
            </button>
          ))}
          <button
            type="button"
            onClick={() => setShowGrid((g) => !g)}
            aria-label={t('console.wysiwygzonecanvas.showAlignmentGrid')}
            className={`inline-flex items-center gap-1 rounded px-2 py-0.5 font-medium border ${
              showGrid
                ? 'bg-blue-600/20 text-blue-300 border-blue-500/40'
                : 'bg-[var(--ws-panel)] text-slate-400 border-slate-700'
            }`}
          >
            <Grid className="w-3 h-3" /> {t('console.wysiwygzonecanvas.grid')}
          </button>
          <button
            type="button"
            onClick={() => setShowSafeArea((s) => !s)}
            aria-label={t('console.wysiwygzonecanvas.showBroadcastSafeArea')}
            className={`inline-flex items-center gap-1 rounded px-2 py-0.5 font-medium border ${
              showSafeArea
                ? 'bg-emerald-500/15 text-emerald-300 border-emerald-500/40'
                : 'bg-[var(--ws-panel)] text-slate-400 border-slate-700'
            }`}
          >
            <ShieldCheck className="w-3 h-3" /> {t('console.wysiwygzonecanvas.safeArea')}
          </button>
          <select
            aria-label={t('console.wysiwygzonecanvas.canvasZoom')}
            value={zoomScale}
            onChange={(e) => setZoomScale(Number(e.target.value))}
            className="rounded border border-slate-700 bg-[var(--ws-panel)] px-1.5 py-0.5 text-slate-200"
          >
            <option value={0.75}>75%</option>
            <option value={1}>100%</option>
            <option value={1.15}>115%</option>
          </select>
        </div>

        {selectedZone && !isZoneLocked?.(selectedZone) && (
          <div className="flex flex-wrap items-center gap-1">
            <span className="text-slate-400 mr-1">{t('console.wysiwygzonecanvas.align')}</span>
            <button
              type="button"
              title={t('console.wysiwygzonecanvas.alignLeft')}
              aria-label={t('console.wysiwygzonecanvas.alignZoneLeft')}
              onClick={() => applySelectedPatch({ x: 0 })}
              className="rounded border border-slate-700 bg-[var(--ws-panel)] p-1 text-slate-300 hover:border-blue-500"
            >
              <AlignStartVertical className="w-3.5 h-3.5" />
            </button>
            <button
              type="button"
              title={t('console.wysiwygzonecanvas.centerHorizontally')}
              aria-label={t('console.wysiwygzonecanvas.centerZoneHorizontally')}
              onClick={() => applySelectedPatch({ x: roundCoord((1 - selectedZone.w) / 2) })}
              className="rounded border border-slate-700 bg-[var(--ws-panel)] p-1 text-slate-300 hover:border-blue-500"
            >
              <AlignCenterVertical className="w-3.5 h-3.5" />
            </button>
            <button
              type="button"
              title={t('console.wysiwygzonecanvas.alignRight')}
              aria-label={t('console.wysiwygzonecanvas.alignZoneRight')}
              onClick={() => applySelectedPatch({ x: roundCoord(1 - selectedZone.w) })}
              className="rounded border border-slate-700 bg-[var(--ws-panel)] p-1 text-slate-300 hover:border-blue-500"
            >
              <AlignEndVertical className="w-3.5 h-3.5" />
            </button>
            <button
              type="button"
              title={t('console.wysiwygzonecanvas.alignTop')}
              aria-label={t('console.wysiwygzonecanvas.alignZoneToTop')}
              onClick={() => applySelectedPatch({ y: 0 })}
              className="rounded border border-slate-700 bg-[var(--ws-panel)] p-1 text-slate-300 hover:border-blue-500"
            >
              <AlignStartHorizontal className="w-3.5 h-3.5" />
            </button>
            <button
              type="button"
              title={t('console.wysiwygzonecanvas.centerVertically')}
              aria-label={t('console.wysiwygzonecanvas.centerZoneVertically')}
              onClick={() => applySelectedPatch({ y: roundCoord((1 - selectedZone.h) / 2) })}
              className="rounded border border-slate-700 bg-[var(--ws-panel)] p-1 text-slate-300 hover:border-blue-500"
            >
              <AlignCenterHorizontal className="w-3.5 h-3.5" />
            </button>
            <button
              type="button"
              title={t('console.wysiwygzonecanvas.alignBottom')}
              aria-label={t('console.wysiwygzonecanvas.alignZoneToBottom')}
              onClick={() => applySelectedPatch({ y: roundCoord(1 - selectedZone.h) })}
              className="rounded border border-slate-700 bg-[var(--ws-panel)] p-1 text-slate-300 hover:border-blue-500"
            >
              <AlignEndHorizontal className="w-3.5 h-3.5" />
            </button>
            <button
              type="button"
              title={t('console.wysiwygzonecanvas.fullScreen')}
              aria-label={t('console.wysiwygzonecanvas.expandZoneToFullScreen')}
              onClick={() => applySelectedPatch({ x: 0, y: 0, w: 1, h: 1 })}
              className="rounded border border-slate-700 bg-[var(--ws-panel)] p-1 text-slate-300 hover:border-blue-500"
            >
              <Maximize2 className="w-3.5 h-3.5" />
            </button>
          </div>
        )}
      </div>

      {/* Live WYSIWYG Broadcast Canvas */}
      <div className="w-full flex justify-center overflow-auto py-1">
        <div
          ref={stageRef}
          data-testid="wysiwyg-stage"
          onPointerMove={handlePointerMove}
          onPointerUp={endPointerSession}
          onPointerCancel={endPointerSession}
          style={{
            aspectRatio: `${canvasDim.width} / ${canvasDim.height}`,
            width: canvasDim.width >= canvasDim.height ? `${Math.round(100 * zoomScale)}%` : undefined,
            height: canvasDim.width < canvasDim.height ? `${Math.round(520 * zoomScale)}px` : undefined,
            maxWidth: '100%',
            backgroundColor: '#07090d',
            backgroundImage: showGrid
              ? 'linear-gradient(to right, rgba(148,163,184,0.12) 1px, transparent 1px), linear-gradient(to bottom, rgba(148,163,184,0.12) 1px, transparent 1px)'
              : undefined,
            backgroundSize: showGrid ? '5% 5%' : undefined,
          }}
          className="relative rounded-xl border-2 border-slate-700 overflow-hidden shadow-2xl select-none ws-keep-white"
        >
          {/* Broadcast 5% Title-Safe Guide */}
          {showSafeArea && (
            <div
              aria-hidden="true"
              className="pointer-events-none absolute inset-[5%] border border-dashed border-sky-400/35 z-40"
            />
          )}

          {/* Live Magnetic Snap Guides */}
          {guides.x !== null && (
            <div
              aria-hidden="true"
              style={{ left: `${guides.x * 100}%` }}
              className="pointer-events-none absolute top-0 bottom-0 w-px bg-sky-400 z-50"
            />
          )}
          {guides.y !== null && (
            <div
              aria-hidden="true"
              style={{ top: `${guides.y * 100}%` }}
              className="pointer-events-none absolute left-0 right-0 h-px bg-sky-400 z-50"
            />
          )}

          {sortedZones.map((z, idx) => {
            const isSelected = z.id === selectedZoneId;
            const locked = Boolean(isZoneLocked?.(z));
            const isDropTarget = !locked && dragOverZoneId === z.id;
            const pl = playlists.find((p) => p.id === z.playlist_id);
            const accent = ZONE_ACCENTS[idx % ZONE_ACCENTS.length];

            return (
              <div
                key={z.id}
                data-testid={`wysiwyg-zone-${z.id}`}
                data-locked={locked ? 'true' : undefined}
                onPointerDown={(e) => beginMove(e, z)}
                onClick={(e) => {
                  e.stopPropagation();
                  onSelectZone(z.id);
                }}
                onDragOver={(e) => {
                  if (locked) return;
                  e.preventDefault();
                  e.dataTransfer.dropEffect = 'copy';
                  if (dragOverZoneId !== z.id) setDragOverZoneId(z.id);
                }}
                onDragLeave={() => {
                  if (dragOverZoneId === z.id) setDragOverZoneId(null);
                }}
                onDrop={(e) => {
                  e.preventDefault();
                  setDragOverZoneId(null);
                  if (locked) return;
                  const plId =
                    e.dataTransfer.getData('application/x-whysignage-playlist') ||
                    e.dataTransfer.getData('text/plain');
                  if (plId) {
                    onSelectZone(z.id);
                    onAssignPlaylistToZone(z.id, plId);
                  }
                }}
                style={{
                  left: `${z.x * 100}%`,
                  top: `${z.y * 100}%`,
                  width: `${z.w * 100}%`,
                  height: `${z.h * 100}%`,
                  zIndex: z.z_index,
                  opacity: z.opacity ?? 1,
                  transform: z.rotation ? `rotate(${z.rotation}deg)` : undefined,
                  borderRadius: z.border_radius ? `${z.border_radius}px` : undefined,
                  borderColor: isDropTarget
                    ? '#34d399'
                    : z.border_width && z.border_color
                    ? z.border_color
                    : isSelected
                    ? '#ffffff'
                    : accent,
                  borderWidth: z.border_width ? `${Math.max(2, z.border_width)}px` : undefined,
                  backgroundColor:
                    z.background && z.background !== 'transparent' ? z.background : 'transparent',
                }}
                className={`absolute border-2 ${locked ? 'cursor-not-allowed' : 'cursor-move'} overflow-visible transition-shadow ${
                  isDropTarget
                    ? 'ring-2 ring-emerald-400 shadow-lg'
                    : isSelected
                    ? 'ring-2 ring-blue-500/80 shadow-xl'
                    : ''
                }`}
              >
                <div
                  style={{
                    borderRadius: z.border_radius ? `${z.border_radius}px` : undefined,
                  }}
                  className="w-full h-full overflow-hidden relative"
                >
                  {renderZoneContentPreview(z, idx)}

                  {/* Drop Target Overlay Cue */}
                  {isDropTarget && (
                    <div className="absolute inset-0 bg-emerald-600/35 flex items-center justify-center text-xs font-bold text-white px-2 text-center">
                      {t('console.wysiwygzonecanvas.dropToAssignPlaylist')}
                    </div>
                  )}

                  {/* Top Zone Telemetry Badge */}
                  <div className="pointer-events-none absolute top-1 left-1 right-1 flex items-center justify-between gap-1 text-[10px]">
                    <span className="rounded bg-black/80 px-1.5 py-0.5 font-semibold text-white truncate">
                      {z.name} • Z:{z.z_index}
                      {pl ? ` → ${pl.name}` : ''}
                    </span>
                    <span className="inline-flex items-center gap-1 rounded bg-black/80 px-1.5 py-0.5 text-slate-200 shrink-0">
                      {locked && <Lock className="w-3 h-3 text-amber-400" />}
                      {z.audio_enabled ? (
                        <Volume2 className="w-3 h-3 text-emerald-400" />
                      ) : (
                        <VolumeX className="w-3 h-3 text-slate-400" />
                      )}
                      {z.interactive && <Hand className="w-3 h-3 text-sky-400" />}
                    </span>
                  </div>
                </div>

                {/* 8-Point Resize Handles on Selected Unlocked Zone */}
                {isSelected &&
                  !locked &&
                  HANDLES.map((h) => (
                    <div
                      key={h.id}
                      role="button"
                      aria-label={`Ridimensiona zona ${z.name} (${h.id})`}
                      onPointerDown={(e) => beginResize(e, z, h.id)}
                      style={{ cursor: h.cursor }}
                      className={`absolute w-3 h-3 rounded-sm bg-white border-2 border-blue-600 z-50 ${h.cls}`}
                    />
                  ))}
              </div>
            );
          })}
        </div>
      </div>

      <p className="text-[11px] text-slate-400 text-center">
        {t('console.wysiwygzonecanvas.dragOrResizeZonesUsingTheAlignment')}
      </p>
    </div>
  );
};
