import React, { useMemo, useState } from 'react';
import { Eye, Grid, Play, Square, X } from 'lucide-react';
import { getMediaContentUrl } from '../api';
import type { MediaAsset, Playlist, TileViewport, WallLayout } from '../types';
import { ClockWidgetPreview } from './ClockWidgetPreview';
import { formatAspectLabel } from './VideowallCanvas';

export const LiveVideowallPreviewModal: React.FC<{
  wall: WallLayout;
  tiles: TileViewport[];
  playlists: Playlist[];
  media: MediaAsset[];
  onClose: () => void;
}> = ({ wall, tiles, playlists, media, onClose }) => {
  const [showPhysicalBezels, setShowPhysicalBezels] = useState(true);
  const [slotIdx, setSlotIdx] = useState(0);

  const activePlaylist = useMemo(
    () => playlists.find((p) => p.id === wall.playlist_id) || null,
    [playlists, wall.playlist_id]
  );

  const currentItem = useMemo(() => {
    if (!activePlaylist || activePlaylist.items.length === 0) return null;
    return activePlaylist.items[slotIdx % activePlaylist.items.length];
  }, [activePlaylist, slotIdx]);

  const currentMedia = useMemo(
    () => (currentItem?.media_id ? media.find((m) => m.id === currentItem.media_id) : undefined),
    [media, currentItem]
  );

  const totalWMM = tiles[0]?.total_canvas_width_mm || wall.cols * wall.screen_width_mm;
  const totalHMM = tiles[0]?.total_canvas_height_mm || wall.rows * wall.screen_height_mm;
  const aspectRatio = totalWMM > 0 && totalHMM > 0 ? totalWMM / totalHMM : 16 / 9;

  return (
    <div
      className="fixed inset-0 z-50 flex items-center justify-center ws-backdrop p-4"
      role="dialog"
      aria-modal="true"
      aria-label={`Anteprima Live Videowall ${wall.name}`}
    >
      <div className="w-full max-w-5xl rounded-2xl border border-slate-700 bg-[var(--ws-panel)] p-5 space-y-4 shadow-2xl">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div>
            <h3 className="text-base font-bold text-white flex items-center gap-2">
              <Eye className="w-4 h-4 text-sky-400" />
              Anteprima Live Videowall — {wall.name}
            </h3>
            <p className="text-xs text-slate-400">
              Dimensione fisica totale: {Math.round(totalWMM)}×{Math.round(totalHMM)} mm • Cornice H {wall.bezel_left_mm + wall.bezel_right_mm}mm / V {wall.bezel_top_mm + wall.bezel_bottom_mm}mm • {tiles.length} schermi
            </p>
          </div>
          <div className="flex items-center gap-2">
            <button
              type="button"
              onClick={() => setShowPhysicalBezels((v) => !v)}
              className={`inline-flex items-center gap-1.5 rounded-lg border px-3 py-1.5 text-xs font-semibold ${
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
              aria-label="Chiudi anteprima videowall"
              onClick={onClose}
              className="rounded-lg p-1.5 text-slate-400 hover:bg-slate-800 hover:text-white"
            >
              <X className="w-4 h-4" />
            </button>
          </div>
        </div>

        {/* Multi-screen physical simulation stage */}
        <div className="w-full flex justify-center rounded-xl border border-slate-800 bg-slate-950 p-4 overflow-hidden">
          <div
            data-testid="videowall-preview-stage"
            className="relative w-full max-w-4xl overflow-hidden rounded border border-slate-800 bg-black ws-keep-white"
            style={{ aspectRatio: String(aspectRatio) }}
          >
            {/* Base wall content (visible in unmasked mode or through tile windows in physical bezel mode) */}
            {!showPhysicalBezels && (
              <div className="absolute inset-0">
                <WallSampleContent item={currentItem} media={currentMedia} wall={wall} aspectRatio={aspectRatio} />
              </div>
            )}

            {showPhysicalBezels &&
              tiles.map((t, idx) => (
                <div
                  key={`${t.row}-${t.col}-${idx}`}
                  data-testid={`preview-bezel-tile-${idx}`}
                  className="absolute overflow-hidden ring-2 ring-slate-950 shadow-[0_0_0_2px_rgba(56,189,248,0.5)]"
                  style={{
                    left: `${t.crop_x * 100}%`,
                    top: `${t.crop_y * 100}%`,
                    width: `${t.crop_w * 100}%`,
                    height: `${t.crop_h * 100}%`,
                  }}
                >
                  {/* Project inverse viewport so the continuous wall canvas passes seamlessly under bezel gaps */}
                  <div
                    className="relative"
                    style={{
                      width: `${(1 / Math.max(t.crop_w, 0.01)) * 100}%`,
                      height: `${(1 / Math.max(t.crop_h, 0.01)) * 100}%`,
                      transform: `translate(-${t.crop_x * 100}%, -${t.crop_y * 100}%)`,
                    }}
                  >
                    <WallSampleContent item={currentItem} media={currentMedia} wall={wall} aspectRatio={aspectRatio} />
                  </div>
                  <div className="pointer-events-none absolute top-1 left-1 rounded bg-slate-950/80 px-1.5 py-0.5 text-[10px] font-mono text-sky-300 border border-sky-500/30">
                    #{idx + 1} {formatAspectLabel(t.orientation, t.width_px, t.height_px)}
                    {t.width_px && t.height_px ? ` • ${t.width_px}×${t.height_px}` : ''}
                  </div>
                </div>
              ))}
          </div>
        </div>

        {activePlaylist && activePlaylist.items.length > 0 && (
          <div className="flex flex-wrap items-center justify-between gap-2 text-xs text-slate-300">
            <span>
              Playlist assegnata: <strong>{activePlaylist.name}</strong> ({activePlaylist.items.length} contenuti)
            </span>
            {activePlaylist.items.length > 1 && (
              <button
                type="button"
                onClick={() => setSlotIdx((s) => (s + 1) % activePlaylist.items.length)}
                className="inline-flex items-center gap-1 rounded-lg border border-slate-700 bg-slate-900 hover:bg-slate-800 px-2.5 py-1 text-xs font-medium text-white"
              >
                <Play className="w-3 h-3 text-emerald-400" />
                Contenuto Successivo ({(slotIdx % activePlaylist.items.length) + 1}/{activePlaylist.items.length})
              </button>
            )}
          </div>
        )}
      </div>
    </div>
  );
};

const WallSampleContent: React.FC<{
  item: Playlist['items'][number] | null;
  media?: MediaAsset;
  wall: WallLayout;
  aspectRatio: number;
}> = ({ item, media, wall, aspectRatio }) => {
  if (item?.type === 'clock') {
    return <ClockWidgetPreview config={item.clock_config} />;
  }
  if (item?.type === 'image' && media) {
    return (
      <img
        src={getMediaContentUrl(media.id)}
        alt={media.filename}
        className="w-full h-full object-cover"
      />
    );
  }
  if (item?.type === 'video' && media) {
    return (
      <video
        src={getMediaContentUrl(media.id)}
        autoPlay
        loop
        muted
        playsInline
        className="w-full h-full object-cover"
      />
    );
  }
  // Built-in bezel calibration & alignment test pattern preserving physical wall geometry
  const svgW = 1000;
  const svgH = Math.max(200, Math.round(1000 / Math.max(0.2, aspectRatio)));
  const radius = Math.round(Math.min(svgW, svgH) * 0.36);
  return (
    <div className="w-full h-full relative bg-gradient-to-br from-slate-900 via-sky-950 to-emerald-950 flex flex-col items-center justify-center overflow-hidden">
      <svg viewBox={`0 0 ${svgW} ${svgH}`} preserveAspectRatio="none" className="absolute inset-0 w-full h-full opacity-55">
        <line x1="0" y1="0" x2={svgW} y2={svgH} stroke="#38bdf8" strokeWidth="4" />
        <line x1={svgW} y1="0" x2="0" y2={svgH} stroke="#10b981" strokeWidth="4" />
        <circle cx={svgW / 2} cy={svgH / 2} r={radius} fill="none" stroke="#f8fafc" strokeWidth="4" strokeDasharray="12 8" />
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
