import React, { useMemo, useRef, useState } from 'react';
import { Lock, Monitor, Plus, RotateCw, Trash2 } from 'lucide-react';
import type { Device, WallTilePlacement } from '../types';

export type ScreenOrientation = 'landscape' | 'portrait' | 'square';

export interface BezelSettings {
  screenWidthMM: number;
  screenHeightMM: number;
  screenWidthPx: number;
  screenHeightPx: number;
  bezelHorizontalMM: number;
  bezelVerticalMM: number;
}

export const RESOLUTION_PRESETS: Array<{ label: string; width: number; height: number }> = [
  { label: '4K UHD — 3840×2160 (16:9)', width: 3840, height: 2160 },
  { label: 'QHD — 2560×1440 (16:9)', width: 2560, height: 1440 },
  { label: 'Full HD — 1920×1080 (16:9)', width: 1920, height: 1080 },
  { label: 'HD — 1280×720 (16:9)', width: 1280, height: 720 },
  { label: 'WUXGA — 1920×1200 (16:10)', width: 1920, height: 1200 },
  { label: 'Ultrawide — 2560×1080 (21:9)', width: 2560, height: 1080 },
  { label: 'Verticale FHD — 1080×1920 (9:16)', width: 1080, height: 1920 },
  { label: 'Verticale 4K — 2160×3840 (9:16)', width: 2160, height: 3840 },
  { label: 'Quadrato FHD — 1080×1080 (1:1)', width: 1080, height: 1080 },
  { label: 'Quadrato HD+ — 1920×1920 (1:1)', width: 1920, height: 1920 },
  { label: 'Quadrato 4K — 2160×2160 (1:1)', width: 2160, height: 2160 },
];

export function parseResolutionPx(res?: string): { width: number; height: number } | null {
  if (!res) return null;
  const cleaned = res.trim().replace(/[×X]/g, 'x');
  const parts = cleaned.split('x');
  if (parts.length !== 2) return null;
  const width = Number.parseInt(parts[0].trim(), 10);
  const height = Number.parseInt(parts[1].trim(), 10);
  if (!Number.isFinite(width) || !Number.isFinite(height) || width <= 0 || height <= 0) {
    return null;
  }
  return { width, height };
}

export function inferTileOrientation(
  wPx: number,
  hPx: number,
  wMM?: number,
  hMM?: number
): ScreenOrientation {
  if (wPx > 0 && hPx > 0) {
    if (wPx === hPx) return 'square';
    return hPx > wPx ? 'portrait' : 'landscape';
  }
  if (wMM && hMM && wMM > 0 && hMM > 0) {
    if (Math.abs(wMM - hMM) <= 1) return 'square';
    return hMM > wMM ? 'portrait' : 'landscape';
  }
  return 'landscape';
}

function gcd(a: number, b: number): number {
  let x = Math.abs(Math.round(a));
  let y = Math.abs(Math.round(b));
  while (y !== 0) {
    const t = y;
    y = x % y;
    x = t;
  }
  return x || 1;
}

export function formatAspectLabel(
  orientation?: ScreenOrientation,
  widthPx?: number,
  heightPx?: number
): string {
  if (widthPx && heightPx && widthPx > 0 && heightPx > 0) {
    if (widthPx === heightPx) return '1:1';
    const d = gcd(widthPx, heightPx);
    const rw = widthPx / d;
    const rh = heightPx / d;
    if (rw === 64 && rh === 27) return '21:9';
    if (rw <= 32 && rh <= 32) return `${rw}:${rh}`;
    return `${(widthPx / heightPx).toFixed(2).replace(/\.00$/, '')}:1`;
  }
  if (orientation === 'square') return '1:1';
  if (orientation === 'portrait') return '9:16';
  return '16:9';
}

export function buildGridTiles(
  rows: number,
  cols: number,
  cfg: BezelSettings,
  assignments: Record<string, string> = {},
  orientation: ScreenOrientation = 'landscape'
): WallTilePlacement[] {
  const minMM = Math.min(cfg.screenWidthMM, cfg.screenHeightMM);
  const maxMM = Math.max(cfg.screenWidthMM, cfg.screenHeightMM);
  const minPx = Math.min(cfg.screenWidthPx, cfg.screenHeightPx);
  const maxPx = Math.max(cfg.screenWidthPx, cfg.screenHeightPx);

  const wMM = orientation === 'square' ? minMM : orientation === 'portrait' ? minMM : maxMM;
  const hMM = orientation === 'square' ? minMM : orientation === 'portrait' ? maxMM : minMM;
  const wPx = orientation === 'square' ? minPx : orientation === 'portrait' ? minPx : maxPx;
  const hPx = orientation === 'square' ? minPx : orientation === 'portrait' ? maxPx : minPx;

  const out: WallTilePlacement[] = [];
  for (let r = 0; r < rows; r++) {
    for (let c = 0; c < cols; c++) {
      const key = `${r}:${c}`;
      out.push({
        id: `tile-${r}-${c}`,
        device_id: assignments[key] || '',
        row: r,
        col: c,
        orientation,
        x_mm: Math.round(c * (wMM + cfg.bezelHorizontalMM)),
        y_mm: Math.round(r * (hMM + cfg.bezelVerticalMM)),
        width_mm: Math.round(wMM),
        height_mm: Math.round(hMM),
        width_px: wPx,
        height_px: hPx,
        rotation: orientation === 'portrait' ? 90 : 0,
      });
    }
  }
  return out;
}

function snapPositionMM(
  moving: WallTilePlacement,
  rawX: number,
  rawY: number,
  others: WallTilePlacement[],
  hBezelMM: number,
  vBezelMM: number
): { x: number; y: number } {
  const snapThreshold = 45;
  let x = Math.max(0, rawX);
  let y = Math.max(0, rawY);

  for (const o of others) {
    // Horizontal snapping with bezel gap (right of neighbor or left of neighbor)
    const rightEdgeSnap = o.x_mm + o.width_mm + hBezelMM;
    if (Math.abs(x - rightEdgeSnap) < snapThreshold) x = rightEdgeSnap;

    const leftEdgeSnap = o.x_mm - moving.width_mm - hBezelMM;
    if (leftEdgeSnap >= 0 && Math.abs(x - leftEdgeSnap) < snapThreshold) x = leftEdgeSnap;

    // Column alignment: left edge, right edge, or horizontal center
    if (Math.abs(x - o.x_mm) < snapThreshold * 0.7) x = o.x_mm;
    const sameRightEdge = o.x_mm + o.width_mm - moving.width_mm;
    if (sameRightEdge >= 0 && Math.abs(x - sameRightEdge) < snapThreshold * 0.6) x = sameRightEdge;
    const sameCenterX = o.x_mm + (o.width_mm - moving.width_mm) / 2;
    if (sameCenterX >= 0 && Math.abs(x - sameCenterX) < snapThreshold * 0.55) x = sameCenterX;

    // Vertical snapping with bezel gap (below neighbor or above neighbor)
    const bottomEdgeSnap = o.y_mm + o.height_mm + vBezelMM;
    if (Math.abs(y - bottomEdgeSnap) < snapThreshold) y = bottomEdgeSnap;

    const topEdgeSnap = o.y_mm - moving.height_mm - vBezelMM;
    if (topEdgeSnap >= 0 && Math.abs(y - topEdgeSnap) < snapThreshold) y = topEdgeSnap;

    // Row alignment: top edge, bottom edge, or vertical center (ideal for mixed sizes & square screens)
    if (Math.abs(y - o.y_mm) < snapThreshold * 0.7) y = o.y_mm;
    const sameBottomEdge = o.y_mm + o.height_mm - moving.height_mm;
    if (sameBottomEdge >= 0 && Math.abs(y - sameBottomEdge) < snapThreshold * 0.6) y = sameBottomEdge;
    const sameCenterY = o.y_mm + (o.height_mm - moving.height_mm) / 2;
    if (sameCenterY >= 0 && Math.abs(y - sameCenterY) < snapThreshold * 0.55) y = sameCenterY;
  }
  return { x: Math.round(x), y: Math.round(y) };
}

export const VideowallCanvas: React.FC<{
  tiles: WallTilePlacement[];
  devices: Device[];
  bezelHorizontalMM: number;
  bezelVerticalMM: number;
  baseWidthMM: number;
  baseHeightMM: number;
  baseWidthPx: number;
  baseHeightPx: number;
  onChange: (nextTiles: WallTilePlacement[]) => void;
}> = ({
  tiles,
  devices,
  bezelHorizontalMM,
  bezelVerticalMM,
  baseWidthMM,
  baseHeightMM,
  baseWidthPx,
  baseHeightPx,
  onChange,
}) => {
  const containerRef = useRef<HTMLDivElement | null>(null);
  const [selectedTileId, setSelectedTileId] = useState<string>(tiles[0]?.id || '');
  const [lockPhysicalAspect, setLockPhysicalAspect] = useState<boolean>(true);
  const [dragging, setDragging] = useState<{
    tileId: string;
    startClientX: number;
    startClientY: number;
    origXMM: number;
    origYMM: number;
  } | null>(null);

  const bounds = useMemo(() => {
    if (tiles.length === 0) {
      return { widthMM: baseWidthMM * 2 + bezelHorizontalMM, heightMM: baseHeightMM * 2 + bezelVerticalMM };
    }
    const maxX = Math.max(...tiles.map((t) => t.x_mm + t.width_mm));
    const maxY = Math.max(...tiles.map((t) => t.y_mm + t.height_mm));
    return {
      widthMM: Math.max(maxX + 200, baseWidthMM * 1.5),
      heightMM: Math.max(maxY + 200, baseHeightMM * 1.5),
    };
  }, [tiles, baseWidthMM, baseHeightMM, bezelHorizontalMM, bezelVerticalMM]);

  // Scale canvas height cleanly to 260px max while keeping exact physical aspect ratio
  const scalePxPerMM = Math.min(540 / bounds.widthMM, 260 / bounds.heightMM);
  const stageW = Math.round(bounds.widthMM * scalePxPerMM);
  const stageH = Math.round(bounds.heightMM * scalePxPerMM);

  const deviceById = useMemo(() => {
    const map = new Map<string, Device>();
    for (const d of devices) map.set(d.id, d);
    return map;
  }, [devices]);

  const handlePointerMove = (e: React.PointerEvent<HTMLDivElement>) => {
    if (!dragging) return;
    const dxMM = (e.clientX - dragging.startClientX) / scalePxPerMM;
    const dyMM = (e.clientY - dragging.startClientY) / scalePxPerMM;
    const current = tiles.find((t) => t.id === dragging.tileId);
    if (!current) return;
    const others = tiles.filter((t) => t.id !== dragging.tileId);
    const snapped = snapPositionMM(
      current,
      dragging.origXMM + dxMM,
      dragging.origYMM + dyMM,
      others,
      bezelHorizontalMM,
      bezelVerticalMM
    );
    onChange(
      tiles.map((t) => (t.id === dragging.tileId ? { ...t, x_mm: snapped.x, y_mm: snapped.y } : t))
    );
  };

  const applyOrientationPreset = (t: WallTilePlacement, nextOri: ScreenOrientation): WallTilePlacement => {
    const minMM = Math.min(baseWidthMM, baseHeightMM);
    const maxMM = Math.max(baseWidthMM, baseHeightMM);
    const curWPx = t.width_px && t.width_px > 0 ? t.width_px : baseWidthPx;
    const curHPx = t.height_px && t.height_px > 0 ? t.height_px : baseHeightPx;
    const minPx = Math.min(curWPx, curHPx);
    const maxPx = Math.max(curWPx, curHPx);

    if (nextOri === 'square') {
      const sideMM = Math.min(t.width_mm || minMM, t.height_mm || minMM);
      const sidePx = minPx > 0 ? minPx : Math.min(baseWidthPx, baseHeightPx);
      return {
        ...t,
        orientation: 'square',
        width_mm: Math.round(sideMM),
        height_mm: Math.round(sideMM),
        width_px: sidePx,
        height_px: sidePx,
        rotation: 0,
      };
    }
    if (nextOri === 'portrait') {
      const targetWMM = t.orientation === 'landscape' ? t.height_mm : Math.min(t.width_mm || minMM, minMM);
      const targetHMM = t.orientation === 'landscape' ? t.width_mm : Math.max(t.height_mm || maxMM, maxMM);
      return {
        ...t,
        orientation: 'portrait',
        width_mm: Math.round(targetWMM),
        height_mm: Math.round(targetHMM),
        width_px: minPx === maxPx ? Math.min(baseWidthPx, baseHeightPx) : minPx,
        height_px: minPx === maxPx ? Math.max(baseWidthPx, baseHeightPx) : maxPx,
        rotation: 90,
      };
    }
    // landscape
    const targetWMM = t.orientation === 'portrait' ? t.height_mm : Math.max(t.width_mm || maxMM, maxMM);
    const targetHMM = t.orientation === 'portrait' ? t.width_mm : Math.min(t.height_mm || minMM, minMM);
    return {
      ...t,
      orientation: 'landscape',
      width_mm: Math.round(targetWMM),
      height_mm: Math.round(targetHMM),
      width_px: minPx === maxPx ? Math.max(baseWidthPx, baseHeightPx) : maxPx,
      height_px: minPx === maxPx ? Math.min(baseWidthPx, baseHeightPx) : minPx,
      rotation: 0,
    };
  };

  const toggleTileOrientation = (tileId: string) => {
    onChange(
      tiles.map((t) => {
        if (t.id !== tileId) return t;
        const nextOri: ScreenOrientation =
          t.orientation === 'landscape'
            ? 'portrait'
            : t.orientation === 'portrait'
            ? 'square'
            : 'landscape';
        return applyOrientationPreset(t, nextOri);
      })
    );
  };

  const addTile = (orientation: ScreenOrientation) => {
    const minMM = Math.min(baseWidthMM, baseHeightMM);
    const maxMM = Math.max(baseWidthMM, baseHeightMM);
    const minPx = Math.min(baseWidthPx, baseHeightPx);
    const maxPx = Math.max(baseWidthPx, baseHeightPx);

    const w = orientation === 'square' ? minMM : orientation === 'portrait' ? minMM : maxMM;
    const h = orientation === 'square' ? minMM : orientation === 'portrait' ? maxMM : minMM;
    const wPx = orientation === 'square' ? minPx : orientation === 'portrait' ? minPx : maxPx;
    const hPx = orientation === 'square' ? minPx : orientation === 'portrait' ? maxPx : minPx;

    const rightMost = tiles.reduce((acc, t) => Math.max(acc, t.x_mm + t.width_mm), 0);
    const nextX = tiles.length === 0 ? 0 : rightMost + bezelHorizontalMM;
    const nextTile: WallTilePlacement = {
      id: `tile-${Date.now()}-${tiles.length}`,
      row: Math.floor(tiles.length / 2),
      col: tiles.length % 4,
      orientation,
      x_mm: Math.round(nextX),
      y_mm: 0,
      width_mm: Math.round(w),
      height_mm: Math.round(h),
      width_px: wPx,
      height_px: hPx,
      rotation: orientation === 'portrait' ? 90 : 0,
    };
    onChange([...tiles, nextTile]);
    setSelectedTileId(nextTile.id);
  };

  const updateTileResolution = (t: WallTilePlacement, nextWPx: number, nextHPx: number): WallTilePlacement => {
    const safeW = Math.max(100, Math.round(nextWPx));
    const safeH = Math.max(100, Math.round(nextHPx));
    const nextOri = inferTileOrientation(safeW, safeH, t.width_mm, t.height_mm);
    let nextWMM = t.width_mm;
    let nextHMM = t.height_mm;

    if (lockPhysicalAspect && safeW > 0 && safeH > 0) {
      const pxAspect = safeW / safeH;
      const curMMAspect = t.height_mm > 0 ? t.width_mm / t.height_mm : pxAspect;
      if (Math.abs(pxAspect - curMMAspect) / curMMAspect > 0.02) {
        if (nextOri === 'portrait' && t.orientation !== 'portrait' && Math.abs(pxAspect - 1 / curMMAspect) <= 0.05) {
          // Swapped orientation between portrait and landscape: swap physical dimensions cleanly
          nextWMM = t.height_mm;
          nextHMM = t.width_mm;
        } else {
          nextWMM = Math.max(100, Math.round(t.height_mm * pxAspect));
        }
      }
    }

    return {
      ...t,
      orientation: nextOri,
      width_px: safeW,
      height_px: safeH,
      width_mm: Math.round(nextWMM),
      height_mm: Math.round(nextHMM),
      rotation: nextOri === 'portrait' ? 90 : 0,
    };
  };

  const assignDeviceToTile = (tileId: string, deviceId: string) => {
    const assignedDev = deviceId ? deviceById.get(deviceId) : undefined;
    const parsedRes = parseResolutionPx(assignedDev?.resolution);
    onChange(
      tiles.map((t) => {
        if (t.id !== tileId) return t;
        const base = { ...t, device_id: deviceId };
        if (!parsedRes) return base;
        return updateTileResolution(base, parsedRes.width, parsedRes.height);
      })
    );
  };

  const normalizeOrigin = () => {
    if (tiles.length === 0) return;
    const minX = Math.min(...tiles.map((t) => t.x_mm));
    const minY = Math.min(...tiles.map((t) => t.y_mm));
    onChange(
      tiles.map((t) => ({
        ...t,
        x_mm: Math.round(t.x_mm - minX),
        y_mm: Math.round(t.y_mm - minY),
      }))
    );
  };

  const selectedTile = tiles.find((t) => t.id === selectedTileId) || tiles[0] || null;
  const selWPx = selectedTile?.width_px && selectedTile.width_px > 0 ? selectedTile.width_px : baseWidthPx;
  const selHPx = selectedTile?.height_px && selectedTile.height_px > 0 ? selectedTile.height_px : baseHeightPx;
  const selPxAspect = selHPx > 0 ? selWPx / selHPx : 16 / 9;
  const selMMAspect = selectedTile && selectedTile.height_mm > 0 ? selectedTile.width_mm / selectedTile.height_mm : selPxAspect;
  const aspectMismatch = Boolean(selectedTile && Math.abs(selPxAspect - selMMAspect) / selPxAspect > 0.03);
  const densityPxPerMM = selectedTile && selectedTile.width_mm > 0 ? selWPx / selectedTile.width_mm : 0;

  return (
    <div className="space-y-3">
      <div className="flex flex-wrap items-center justify-between gap-2 text-xs">
        <div className="flex flex-wrap items-center gap-1.5">
          <button
            type="button"
            onClick={() => addTile('landscape')}
            className="inline-flex items-center gap-1 rounded-lg border border-sky-500/40 bg-sky-500/10 hover:bg-sky-500/20 px-2.5 py-1 font-semibold text-sky-200"
          >
            <Plus className="w-3.5 h-3.5" /> + Display Orizzontale
          </button>
          <button
            type="button"
            onClick={() => addTile('portrait')}
            className="inline-flex items-center gap-1 rounded-lg border border-blue-500/40 bg-blue-500/10 hover:bg-blue-500/20 px-2.5 py-1 font-semibold text-blue-200"
          >
            <Plus className="w-3.5 h-3.5" /> + Display Verticale
          </button>
          <button
            type="button"
            onClick={() => addTile('square')}
            className="inline-flex items-center gap-1 rounded-lg border border-emerald-500/40 bg-emerald-500/10 hover:bg-emerald-500/20 px-2.5 py-1 font-semibold text-emerald-200"
          >
            <Plus className="w-3.5 h-3.5" /> + Display Quadrato (1:1)
          </button>
          <button
            type="button"
            onClick={normalizeOrigin}
            className="rounded-lg border border-slate-700 bg-slate-900 px-2.5 py-1 text-slate-300 hover:bg-slate-800"
          >
            Allinea all&apos;origine
          </button>
        </div>
        <span className="text-[11px] text-slate-400">
          Trascina i display sul canvas: aggancio magnetico con cornice O={bezelHorizontalMM}mm / V={bezelVerticalMM}mm
        </span>
      </div>

      <div
        ref={containerRef}
        onPointerMove={handlePointerMove}
        onPointerUp={() => setDragging(null)}
        onPointerLeave={() => setDragging(null)}
        className="w-full overflow-x-auto rounded-xl border border-slate-800 bg-slate-950 p-3 flex justify-center select-none"
      >
        <div
          data-testid="videowall-dnd-canvas"
          className="relative rounded-lg border border-dashed border-slate-800 bg-[radial-gradient(#1e293b_1px,transparent_1px)] [background-size:16px_16px]"
          style={{ width: `${stageW}px`, height: `${stageH}px`, minWidth: `${stageW}px` }}
        >
          {tiles.map((t, idx) => {
            const dev = t.device_id ? deviceById.get(t.device_id) : undefined;
            const isSelected = selectedTile?.id === t.id;
            const isPortrait = t.orientation === 'portrait';
            const isSquare = t.orientation === 'square';
            const left = t.x_mm * scalePxPerMM;
            const top = t.y_mm * scalePxPerMM;
            const width = t.width_mm * scalePxPerMM;
            const height = t.height_mm * scalePxPerMM;
            const tileWPx = t.width_px && t.width_px > 0 ? t.width_px : baseWidthPx;
            const tileHPx = t.height_px && t.height_px > 0 ? t.height_px : baseHeightPx;
            const aspectLbl = formatAspectLabel(t.orientation, tileWPx, tileHPx);

            return (
              <div
                key={t.id}
                data-testid={`vw-tile-${t.id}`}
                onPointerDown={(e) => {
                  if ((e.target as HTMLElement).closest('button,select,input')) return;
                  e.currentTarget.setPointerCapture?.(e.pointerId);
                  setSelectedTileId(t.id);
                  setDragging({
                    tileId: t.id,
                    startClientX: e.clientX,
                    startClientY: e.clientY,
                    origXMM: t.x_mm,
                    origYMM: t.y_mm,
                  });
                }}
                onClick={() => setSelectedTileId(t.id)}
                className={`absolute rounded border-2 cursor-grab active:cursor-grabbing flex flex-col justify-between p-1.5 transition-colors ${
                  isSelected
                    ? 'border-sky-400 bg-sky-500/20 shadow-lg z-20'
                    : isSquare
                    ? 'border-emerald-500/70 bg-emerald-500/15 z-10'
                    : isPortrait
                    ? 'border-blue-500/70 bg-blue-500/15 z-10'
                    : 'border-slate-600 bg-slate-800/70 z-10'
                }`}
                style={{ left, top, width, height }}
              >
                <div className="flex items-center justify-between gap-1 text-[10px]">
                  <span className="font-mono font-semibold text-white truncate">
                    #{idx + 1} {aspectLbl}
                  </span>
                  <button
                    type="button"
                    aria-label={`Ruota orientamento display ${idx + 1}`}
                    title="Alterna Orizzontale / Verticale / Quadrato"
                    onClick={() => toggleTileOrientation(t.id)}
                    className="rounded bg-slate-900/90 p-0.5 text-sky-300 hover:text-white"
                  >
                    <RotateCw className="w-3 h-3" />
                  </button>
                </div>

                <div className="text-[10px] text-center text-slate-200 truncate px-1">
                  {dev ? (
                    <span className="inline-flex items-center gap-1 font-medium text-emerald-300">
                      {dev.assignment_locked && <Lock className="w-2.5 h-2.5 text-amber-300" />}
                      {dev.name}
                    </span>
                  ) : (
                    <span className="text-slate-400">Non assegnato</span>
                  )}
                </div>

                <div className="text-[9px] font-mono text-slate-300 text-right truncate">
                  {tileWPx}×{tileHPx} • {Math.round(t.width_mm)}×{Math.round(t.height_mm)}mm
                </div>
              </div>
            );
          })}
        </div>
      </div>

      {selectedTile && (
        <div className="rounded-xl border border-slate-800 bg-[var(--ws-recessed)] p-3 space-y-3 text-xs">
          <div className="flex flex-wrap items-center justify-between gap-3">
            <div className="flex items-center gap-2">
              <Monitor className="w-4 h-4 text-sky-400" />
              <div>
                <span className="font-semibold text-white">
                  Schermo Selezionato (
                  {selectedTile.orientation === 'square'
                    ? 'Quadrato 1:1'
                    : selectedTile.orientation === 'portrait'
                    ? 'Verticale'
                    : 'Orizzontale'}
                  )
                </span>
                <span className="ml-2 font-mono text-[11px] text-slate-300">
                  {selWPx}×{selHPx} px • {Math.round(selectedTile.width_mm)}×{Math.round(selectedTile.height_mm)} mm • pos ({Math.round(selectedTile.x_mm)}, {Math.round(selectedTile.y_mm)}) mm
                  {densityPxPerMM > 0 ? ` • ${densityPxPerMM.toFixed(2)} px/mm` : ''}
                </span>
              </div>
            </div>

            <div className="flex flex-wrap items-center gap-2">
              <select
                aria-label="Assegna display al tile selezionato"
                value={selectedTile.device_id || ''}
                onChange={(e) => assignDeviceToTile(selectedTile.id, e.target.value)}
                className="rounded-lg border border-slate-700 bg-slate-900 px-2.5 py-1 text-xs text-white"
              >
                <option value="">-- Non assegnato --</option>
                {devices.map((d) => (
                  <option
                    key={d.id}
                    value={d.id}
                    disabled={Boolean(d.assignment_locked && d.id !== selectedTile.device_id)}
                  >
                    {d.name} {d.resolution ? `(${d.resolution})` : ''}{' '}
                    {d.assignment_locked ? '🔒 (Bloccato)' : ''}
                  </option>
                ))}
              </select>

              <select
                aria-label="Formato schermo selezionato"
                value={selectedTile.orientation || 'landscape'}
                onChange={(e) => {
                  const nextOri = e.target.value as ScreenOrientation;
                  onChange(
                    tiles.map((t) =>
                      t.id === selectedTile.id ? applyOrientationPreset(t, nextOri) : t
                    )
                  );
                }}
                className="rounded-lg border border-slate-700 bg-slate-900 px-2 py-1 text-xs text-white"
              >
                <option value="landscape">Orizzontale (16:9)</option>
                <option value="portrait">Verticale (9:16)</option>
                <option value="square">Quadrato (1:1)</option>
              </select>

              <button
                type="button"
                onClick={() => toggleTileOrientation(selectedTile.id)}
                className="inline-flex items-center gap-1 rounded-lg border border-slate-700 bg-slate-900 hover:bg-slate-800 px-2.5 py-1 font-medium text-slate-200"
              >
                <RotateCw className="w-3.5 h-3.5 text-sky-400" />
                Ruota / Cambia Formato
              </button>

              {tiles.length > 1 && (
                <button
                  type="button"
                  aria-label="Rimuovi schermata dal videowall"
                  onClick={() => {
                    const rest = tiles.filter((t) => t.id !== selectedTile.id);
                    onChange(rest);
                    setSelectedTileId(rest[0]?.id || '');
                  }}
                  className="inline-flex items-center gap-1 rounded-lg border border-rose-500/35 bg-rose-500/10 hover:bg-rose-500/20 px-2.5 py-1 text-rose-300"
                >
                  <Trash2 className="w-3.5 h-3.5" /> Rimuovi
                </button>
              )}
            </div>
          </div>

          {/* Per-screen resolution & physical mm calibration for heterogeneous multi-screen walls */}
          <div className="grid grid-cols-2 sm:grid-cols-6 gap-2 pt-2 border-t border-slate-800 items-end">
            <label className="col-span-2 block">
              <span className="text-slate-400">Preset Risoluzione Display</span>
              <select
                aria-label="Preset risoluzione schermo"
                value={
                  RESOLUTION_PRESETS.some((p) => p.width === selWPx && p.height === selHPx)
                    ? `${selWPx}x${selHPx}`
                    : 'custom'
                }
                onChange={(e) => {
                  const parsed = parseResolutionPx(e.target.value);
                  if (!parsed) return;
                  onChange(
                    tiles.map((t) =>
                      t.id === selectedTile.id ? updateTileResolution(t, parsed.width, parsed.height) : t
                    )
                  );
                }}
                className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-900 px-2 py-1 text-xs text-white"
              >
                <option value="custom">Personalizzata ({selWPx}×{selHPx})</option>
                {RESOLUTION_PRESETS.map((p) => (
                  <option key={`${p.width}x${p.height}`} value={`${p.width}x${p.height}`}>
                    {p.label}
                  </option>
                ))}
              </select>
            </label>

            <label className="block">
              <span className="text-slate-400">Larghezza (px)</span>
              <input
                type="number"
                min={240}
                max={7680}
                aria-label="Larghezza risoluzione px"
                value={selWPx}
                onChange={(e) => {
                  const nextW = Number(e.target.value) || selWPx;
                  onChange(
                    tiles.map((t) =>
                      t.id === selectedTile.id ? updateTileResolution(t, nextW, selHPx) : t
                    )
                  );
                }}
                className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-900 px-2 py-1 text-xs text-white"
              />
            </label>

            <label className="block">
              <span className="text-slate-400">Altezza (px)</span>
              <input
                type="number"
                min={240}
                max={7680}
                aria-label="Altezza risoluzione px"
                value={selHPx}
                onChange={(e) => {
                  const nextH = Number(e.target.value) || selHPx;
                  onChange(
                    tiles.map((t) =>
                      t.id === selectedTile.id ? updateTileResolution(t, selWPx, nextH) : t
                    )
                  );
                }}
                className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-900 px-2 py-1 text-xs text-white"
              />
            </label>

            <label className="block">
              <span className="text-slate-400">Larghezza fisica (mm)</span>
              <input
                type="number"
                min={100}
                max={5000}
                aria-label="Larghezza fisica mm"
                value={Math.round(selectedTile.width_mm)}
                onChange={(e) => {
                  const nextWMM = Math.max(100, Number(e.target.value) || selectedTile.width_mm);
                  onChange(
                    tiles.map((t) => {
                      if (t.id !== selectedTile.id) return t;
                      const nextHMM =
                        lockPhysicalAspect && selWPx > 0
                          ? Math.max(100, Math.round(nextWMM * (selHPx / selWPx)))
                          : t.height_mm;
                      return {
                        ...t,
                        width_mm: nextWMM,
                        height_mm: nextHMM,
                        orientation: inferTileOrientation(selWPx, selHPx, nextWMM, nextHMM),
                      };
                    })
                  );
                }}
                className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-900 px-2 py-1 text-xs text-white"
              />
            </label>

            <label className="block">
              <span className="text-slate-400">Altezza fisica (mm)</span>
              <input
                type="number"
                min={100}
                max={5000}
                aria-label="Altezza fisica mm"
                value={Math.round(selectedTile.height_mm)}
                onChange={(e) => {
                  const nextHMM = Math.max(100, Number(e.target.value) || selectedTile.height_mm);
                  onChange(
                    tiles.map((t) => {
                      if (t.id !== selectedTile.id) return t;
                      const nextWMM =
                        lockPhysicalAspect && selHPx > 0
                          ? Math.max(100, Math.round(nextHMM * (selWPx / selHPx)))
                          : t.width_mm;
                      return {
                        ...t,
                        width_mm: nextWMM,
                        height_mm: nextHMM,
                        orientation: inferTileOrientation(selWPx, selHPx, nextWMM, nextHMM),
                      };
                    })
                  );
                }}
                className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-900 px-2 py-1 text-xs text-white"
              />
            </label>
          </div>

          <div className="flex flex-wrap items-center justify-between gap-2 text-[11px]">
            <label className="inline-flex items-center gap-2 text-slate-300 cursor-pointer">
              <input
                type="checkbox"
                aria-label="Mantieni proporzioni risoluzione"
                checked={lockPhysicalAspect}
                onChange={(e) => setLockPhysicalAspect(e.target.checked)}
                className="rounded border-slate-600 bg-slate-900 accent-sky-500"
              />
              <span>Mantieni proporzioni risoluzione (allinea contenuti tra schermi con risoluzioni diverse)</span>
            </label>
            {aspectMismatch && (
              <span className="text-amber-300 font-medium">
                Rapporto fisico ≠ risoluzione: il player scalerà uniformemente senza stirare il contenuto.
              </span>
            )}
          </div>
        </div>
      )}
    </div>
  );
};
