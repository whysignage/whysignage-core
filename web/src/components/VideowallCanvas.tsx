import React, { useMemo, useRef, useState } from 'react';
import { Lock, Monitor, Plus, RotateCw, Trash2 } from 'lucide-react';
import type { Device, WallTilePlacement } from '../types';

export interface BezelSettings {
  screenWidthMM: number;
  screenHeightMM: number;
  screenWidthPx: number;
  screenHeightPx: number;
  bezelHorizontalMM: number;
  bezelVerticalMM: number;
}

export function buildGridTiles(
  rows: number,
  cols: number,
  cfg: BezelSettings,
  assignments: Record<string, string> = {}
): WallTilePlacement[] {
  const out: WallTilePlacement[] = [];
  for (let r = 0; r < rows; r++) {
    for (let c = 0; c < cols; c++) {
      const key = `${r}:${c}`;
      out.push({
        id: `tile-${r}-${c}`,
        device_id: assignments[key] || '',
        row: r,
        col: c,
        orientation: 'landscape',
        x_mm: c * (cfg.screenWidthMM + cfg.bezelHorizontalMM),
        y_mm: r * (cfg.screenHeightMM + cfg.bezelVerticalMM),
        width_mm: cfg.screenWidthMM,
        height_mm: cfg.screenHeightMM,
        width_px: cfg.screenWidthPx,
        height_px: cfg.screenHeightPx,
        rotation: 0,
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

    // Align same left edge (vertical stack column alignment)
    if (Math.abs(x - o.x_mm) < snapThreshold * 0.7) x = o.x_mm;

    // Vertical snapping with bezel gap (below neighbor or above neighbor)
    const bottomEdgeSnap = o.y_mm + o.height_mm + vBezelMM;
    if (Math.abs(y - bottomEdgeSnap) < snapThreshold) y = bottomEdgeSnap;

    const topEdgeSnap = o.y_mm - moving.height_mm - vBezelMM;
    if (topEdgeSnap >= 0 && Math.abs(y - topEdgeSnap) < snapThreshold) y = topEdgeSnap;

    // Align same top edge (horizontal row alignment)
    if (Math.abs(y - o.y_mm) < snapThreshold * 0.7) y = o.y_mm;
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

  // Scale canvas height cleanly to 300px max while keeping physical aspect ratio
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

  const toggleTileOrientation = (tileId: string) => {
    onChange(
      tiles.map((t) => {
        if (t.id !== tileId) return t;
        const nextOri = t.orientation === 'portrait' ? 'landscape' : 'portrait';
        return {
          ...t,
          orientation: nextOri,
          width_mm: nextOri === 'portrait' ? baseHeightMM : baseWidthMM,
          height_mm: nextOri === 'portrait' ? baseWidthMM : baseHeightMM,
          width_px: nextOri === 'portrait' ? baseHeightPx : baseWidthPx,
          height_px: nextOri === 'portrait' ? baseWidthPx : baseHeightPx,
          rotation: nextOri === 'portrait' ? 90 : 0,
        };
      })
    );
  };

  const addTile = (orientation: 'landscape' | 'portrait') => {
    const w = orientation === 'portrait' ? baseHeightMM : baseWidthMM;
    const h = orientation === 'portrait' ? baseWidthMM : baseHeightMM;
    const rightMost = tiles.reduce((acc, t) => Math.max(acc, t.x_mm + t.width_mm), 0);
    const nextX = tiles.length === 0 ? 0 : rightMost + bezelHorizontalMM;
    const nextTile: WallTilePlacement = {
      id: `tile-${Date.now()}-${tiles.length}`,
      row: Math.floor(tiles.length / 2),
      col: tiles.length % 4,
      orientation,
      x_mm: Math.round(nextX),
      y_mm: 0,
      width_mm: w,
      height_mm: h,
      width_px: orientation === 'portrait' ? baseHeightPx : baseWidthPx,
      height_px: orientation === 'portrait' ? baseWidthPx : baseHeightPx,
      rotation: orientation === 'portrait' ? 90 : 0,
    };
    onChange([...tiles, nextTile]);
    setSelectedTileId(nextTile.id);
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
            const left = t.x_mm * scalePxPerMM;
            const top = t.y_mm * scalePxPerMM;
            const width = t.width_mm * scalePxPerMM;
            const height = t.height_mm * scalePxPerMM;
            return (
              <div
                key={t.id}
                data-testid={`vw-tile-${t.id}`}
                onPointerDown={(e) => {
                  if ((e.target as HTMLElement).closest('button,select')) return;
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
                    : isPortrait
                    ? 'border-blue-500/70 bg-blue-500/15 z-10'
                    : 'border-slate-600 bg-slate-800/70 z-10'
                }`}
                style={{ left, top, width, height }}
              >
                <div className="flex items-center justify-between gap-1 text-[10px]">
                  <span className="font-mono font-semibold text-white truncate">
                    #{idx + 1} {isPortrait ? '9:16' : '16:9'}
                  </span>
                  <button
                    type="button"
                    aria-label={`Ruota orientamento display ${idx + 1}`}
                    title="Alterna Orizzontale / Verticale"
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

                <div className="text-[9px] font-mono text-slate-400 text-right truncate">
                  {Math.round(t.x_mm)}×{Math.round(t.y_mm)}mm
                </div>
              </div>
            );
          })}
        </div>
      </div>

      {selectedTile && (
        <div className="rounded-xl border border-slate-800 bg-[var(--ws-recessed)] p-3 flex flex-wrap items-center justify-between gap-3 text-xs">
          <div className="flex items-center gap-2">
            <Monitor className="w-4 h-4 text-sky-400" />
            <div>
              <span className="font-semibold text-white">
                Schermo Selezionato ({selectedTile.orientation === 'portrait' ? 'Verticale' : 'Orizzontale'})
              </span>
              <span className="ml-2 font-mono text-[11px] text-slate-400">
                {Math.round(selectedTile.width_mm)}×{Math.round(selectedTile.height_mm)} mm • pos ({Math.round(selectedTile.x_mm)}, {Math.round(selectedTile.y_mm)}) mm
              </span>
            </div>
          </div>

          <div className="flex flex-wrap items-center gap-2">
            <select
              aria-label="Assegna display al tile selezionato"
              value={selectedTile.device_id || ''}
              onChange={(e) =>
                onChange(
                  tiles.map((t) =>
                    t.id === selectedTile.id ? { ...t, device_id: e.target.value } : t
                  )
                )
              }
              className="rounded-lg border border-slate-700 bg-slate-900 px-2.5 py-1 text-xs text-white"
            >
              <option value="">-- Non assegnato --</option>
              {devices.map((d) => (
                <option key={d.id} value={d.id} disabled={Boolean(d.assignment_locked && d.id !== selectedTile.device_id)}>
                  {d.name} {d.assignment_locked ? '🔒 (Bloccato)' : ''}
                </option>
              ))}
            </select>

            <button
              type="button"
              onClick={() => toggleTileOrientation(selectedTile.id)}
              className="inline-flex items-center gap-1 rounded-lg border border-slate-700 bg-slate-900 hover:bg-slate-800 px-2.5 py-1 font-medium text-slate-200"
            >
              <RotateCw className="w-3.5 h-3.5 text-sky-400" />
              Ruota {selectedTile.orientation === 'portrait' ? 'Orizzontale' : 'Verticale'}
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
      )}
    </div>
  );
};
