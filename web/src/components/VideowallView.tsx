import React, { useEffect, useMemo, useState } from 'react';
import { Eye, Grid, Lock, Play, Plus, Save, SlidersHorizontal, Trash2 } from 'lucide-react';
import { api } from '../api';
import type {
  DataBoundSourceRecord,
  Device,
  MediaAsset,
  Playlist,
  Template,
  TileViewport,
  WallLayout,
  WallTilePlacement,
} from '../types';
import { AssignmentConfirmModal } from './AssignmentConfirmModal';
import { LiveVideowallPreviewModal, LiveVideowallPreviewStage } from './LiveVideowallPreviewModal';
import { VideowallCanvas, buildGridTiles, type ScreenOrientation } from './VideowallCanvas';

export const VideowallView: React.FC<{
  devices?: Device[];
  playlists?: Playlist[];
  media?: MediaAsset[];
  templates?: Template[];
  dataSources?: DataBoundSourceRecord[];
  onNotify: (msg: string) => void;
  onRefresh?: () => Promise<void>;
}> = ({
  devices = [],
  playlists = [],
  media = [],
  templates = [],
  dataSources = [],
  onNotify,
  onRefresh,
}) => {
  const [walls, setWalls] = useState<WallLayout[]>([]);
  const [selectedWallId, setSelectedWallId] = useState<string>('');
  const [tiles, setTiles] = useState<TileViewport[]>([]);
  const [wallPlaylistId, setWallPlaylistId] = useState<string>('');
  const [wallTilesDraft, setWallTilesDraft] = useState<WallTilePlacement[]>([]);
  const [viewMode, setViewMode] = useState<'editor' | 'live'>('editor');

  const [wallName, setWallName] = useState('Lobby 2x2 Wall');
  const [rows, setRows] = useState(2);
  const [cols, setCols] = useState(2);
  const [createScreenShape, setCreateScreenShape] = useState<ScreenOrientation>('landscape');
  const [bezelHorizontalMM, setBezelHorizontalMM] = useState(10);
  const [bezelVerticalMM, setBezelVerticalMM] = useState(10);

  const [editBezelH, setEditBezelH] = useState(10);
  const [editBezelV, setEditBezelV] = useState(10);

  const [previewOpen, setPreviewOpen] = useState(false);
  const [confirmOpen, setConfirmOpen] = useState(false);
  const [saving, setSaving] = useState(false);

  const applyWallSelection = async (wall: WallLayout) => {
    setSelectedWallId(wall.id);
    setWallPlaylistId(wall.playlist_id || '');
    const h = (wall.bezel_left_mm || 0) + (wall.bezel_right_mm || 0);
    const v = (wall.bezel_top_mm || 0) + (wall.bezel_bottom_mm || 0);
    setEditBezelH(h);
    setEditBezelV(v);
    if (wall.tiles && wall.tiles.length > 0) {
      setWallTilesDraft(wall.tiles);
    } else {
      setWallTilesDraft(
        buildGridTiles(
          wall.rows || 2,
          wall.cols || 2,
          {
            screenWidthMM: wall.screen_width_mm || 1200,
            screenHeightMM: wall.screen_height_mm || 680,
            screenWidthPx: wall.screen_width_px || 1920,
            screenHeightPx: wall.screen_height_px || 1080,
            bezelHorizontalMM: h,
            bezelVerticalMM: v,
          },
          wall.assignments || {}
        )
      );
    }
    const tRes = await api.getVideowallTiles(wall.id).catch(() => null);
    if (tRes && Array.isArray(tRes.tiles)) setTiles(tRes.tiles);
  };

  const loadWalls = async () => {
    const vw = await api.listVideowalls().catch(() => []);
    setWalls(vw);
    if (vw.length > 0 && !selectedWallId) {
      await applyWallSelection(vw[0]);
    }
  };

  useEffect(() => {
    void loadWalls();
  }, []);

  const selectedWall = useMemo(
    () => walls.find((w) => w.id === selectedWallId) || null,
    [walls, selectedWallId]
  );

  const approvedDevices = useMemo(
    () => devices.filter((d) => d.pairing_status === 'approved'),
    [devices]
  );

  const handleCreateWall = async (e: React.FormEvent) => {
    e.preventDefault();
    const halfH = bezelHorizontalMM / 2;
    const halfV = bezelVerticalMM / 2;
    const baseWMM = createScreenShape === 'landscape' ? 1200 : 680;
    const baseHMM = createScreenShape === 'portrait' ? 1200 : 680;
    const baseWPx = createScreenShape === 'landscape' ? 1920 : 1080;
    const baseHPx = createScreenShape === 'portrait' ? 1920 : 1080;
    const initialTiles = buildGridTiles(
      rows,
      cols,
      {
        screenWidthMM: baseWMM,
        screenHeightMM: baseHMM,
        screenWidthPx: baseWPx,
        screenHeightPx: baseHPx,
        bezelHorizontalMM,
        bezelVerticalMM,
      },
      {},
      createScreenShape
    );
    const created = await api.createVideowall({
      name: wallName,
      rows,
      cols,
      screen_width_px: baseWPx,
      screen_height_px: baseHPx,
      screen_width_mm: baseWMM,
      screen_height_mm: baseHMM,
      bezel_top_mm: halfV,
      bezel_bottom_mm: halfV,
      bezel_left_mm: halfH,
      bezel_right_mm: halfH,
      tiles: initialTiles,
    });
    await loadWalls();
    await applyWallSelection(created);
    onNotify(`Videowall ${created.name} creato (${rows}x${cols}).`);
  };

  const involvedDevices = useMemo(() => {
    const ids = Array.from(new Set(wallTilesDraft.map((t) => t.device_id).filter(Boolean) as string[]));
    return approvedDevices.filter((d) => ids.includes(d.id));
  }, [wallTilesDraft, approvedDevices]);

  const executeSaveWall = async () => {
    if (!selectedWall) return;
    setSaving(true);
    try {
      const halfH = editBezelH / 2;
      const halfV = editBezelV / 2;
      const nextAssignments: Record<string, string> = {};
      wallTilesDraft.forEach((t, idx) => {
        if (t.device_id) {
          nextAssignments[`${t.row}:${t.col ?? idx}`] = t.device_id;
        }
      });
      const res = await api.updateVideowall(selectedWall.id, {
        ...selectedWall,
        bezel_top_mm: halfV,
        bezel_bottom_mm: halfV,
        bezel_left_mm: halfH,
        bezel_right_mm: halfH,
        playlist_id: wallPlaylistId,
        assignments: nextAssignments,
        tiles: wallTilesDraft,
      });
      setTiles(Array.isArray(res?.tiles) ? res.tiles : []);
      setConfirmOpen(false);
      onNotify(`Videowall "${selectedWall.name}" salvato e sincronizzato sui display.`);
      await loadWalls();
      if (onRefresh) await onRefresh();
    } catch (err) {
      onNotify(err instanceof Error ? err.message : 'Errore salvataggio videowall');
    } finally {
      setSaving(false);
    }
  };

  const handleSaveClick = () => {
    if (!selectedWall) return;
    if (involvedDevices.length > 0) {
      setConfirmOpen(true);
      return;
    }
    void executeSaveWall();
  };

  const computedPreviewTiles: TileViewport[] = useMemo(() => {
    if (wallTilesDraft.length === 0) return tiles;
    const minX = Math.min(...wallTilesDraft.map((t) => t.x_mm));
    const minY = Math.min(...wallTilesDraft.map((t) => t.y_mm));
    const maxX = Math.max(...wallTilesDraft.map((t) => t.x_mm + t.width_mm));
    const maxY = Math.max(...wallTilesDraft.map((t) => t.y_mm + t.height_mm));
    const totalW = Math.max(1, maxX - minX);
    const totalH = Math.max(1, maxY - minY);
    return wallTilesDraft.map((t, idx) => ({
      row: t.row ?? idx,
      col: t.col ?? idx,
      device_id: t.device_id,
      orientation: t.orientation || 'landscape',
      rotation: t.rotation,
      width_px: t.width_px,
      height_px: t.height_px,
      tile_width_mm: t.width_mm,
      tile_height_mm: t.height_mm,
      crop_x: (t.x_mm - minX) / totalW,
      crop_y: (t.y_mm - minY) / totalH,
      crop_w: t.width_mm / totalW,
      crop_h: t.height_mm / totalH,
      total_canvas_width_mm: totalW,
      total_canvas_height_mm: totalH,
    }));
  }, [wallTilesDraft, tiles]);

  const computeAxisRanks = (coords: number[]): number[] => {
    const sorted = [...coords].sort((a, b) => a - b);
    const distinct: number[] = [];
    for (const c of sorted) {
      if (distinct.length === 0 || Math.abs(c - distinct[distinct.length - 1]) > 20) {
        distinct.push(c);
      }
    }
    return coords.map((c) => {
      let best = 0;
      let bestDist = Infinity;
      distinct.forEach((anchor, rank) => {
        const d = Math.abs(c - anchor);
        if (d < bestDist) {
          bestDist = d;
          best = rank;
        }
      });
      return best;
    });
  };

  const applyBezelRecalcToDraft = (nextH: number, nextV: number) => {
    const deltaH = nextH - editBezelH;
    const deltaV = nextV - editBezelV;
    setEditBezelH(nextH);
    setEditBezelV(nextV);
    setWallTilesDraft((prev) => {
      if (prev.length === 0) return prev;
      const colRanks = computeAxisRanks(prev.map((t) => t.x_mm));
      const rowRanks = computeAxisRanks(prev.map((t) => t.y_mm));
      return prev.map((t, idx) => ({
        ...t,
        x_mm: Math.max(0, Math.round(t.x_mm + colRanks[idx] * deltaH)),
        y_mm: Math.max(0, Math.round(t.y_mm + rowRanks[idx] * deltaV)),
      }));
    });
  };

  return (
    <div className="space-y-6">
      <div>
        <h2 className="text-xl font-bold text-white flex items-center gap-2">
          <Grid className="w-5 h-5 text-sky-400" />
          Videowall & Compensazione Cornici
        </h2>
        <p className="text-sm text-slate-400">
          Progetta pareti multischermo con cornici orizzontali/verticali separate, schermi misti orizzontali, verticali e quadrati (1:1) con risoluzioni differenti e allineamento fisico automatico.
        </p>
      </div>

      <section className="rounded-xl border border-slate-800 bg-[var(--ws-panel)] p-5 space-y-5">
        <form onSubmit={handleCreateWall} className="grid grid-cols-2 md:grid-cols-7 gap-2.5 text-xs items-end">
          <label className="col-span-2 block">
            <span className="text-slate-400">Nome Videowall</span>
            <input
              value={wallName}
              onChange={(e) => setWallName(e.target.value)}
              placeholder="Nome"
              className="mt-1 w-full bg-slate-950 border border-slate-700 rounded-lg px-2.5 py-1.5 text-white"
            />
          </label>
          <div className="block">
            <span className="text-slate-400 block">Formato Schermi</span>
            <div
              role="group"
              aria-label="Formato schermi iniziale"
              className="mt-1 grid grid-cols-3 gap-1 rounded-lg border border-slate-700 bg-slate-950 p-0.5"
            >
              {(
                [
                  { id: 'landscape', label: '16:9', title: 'Formato iniziale Orizzontale 16:9' },
                  { id: 'portrait', label: '9:16', title: 'Formato iniziale Verticale 9:16' },
                  { id: 'square', label: '1:1', title: 'Formato iniziale Quadrato 1:1' },
                ] as const
              ).map((opt) => (
                <button
                  key={opt.id}
                  type="button"
                  aria-label={opt.title}
                  aria-pressed={createScreenShape === opt.id}
                  onClick={() => setCreateScreenShape(opt.id)}
                  className={`rounded px-1.5 py-1 text-[11px] font-semibold transition-colors ${
                    createScreenShape === opt.id
                      ? 'bg-sky-600 text-white'
                      : 'text-slate-300 hover:bg-slate-800'
                  }`}
                >
                  {opt.label}
                </button>
              ))}
            </div>
          </div>
          <label className="block">
            <span className="text-slate-400">Righe</span>
            <input
              type="number"
              min={1}
              max={8}
              value={rows}
              onChange={(e) => setRows(Number(e.target.value))}
              aria-label="Righe"
              className="mt-1 w-full bg-slate-950 border border-slate-700 rounded-lg px-2 py-1.5 text-white"
            />
          </label>
          <label className="block">
            <span className="text-slate-400">Colonne</span>
            <input
              type="number"
              min={1}
              max={8}
              value={cols}
              onChange={(e) => setCols(Number(e.target.value))}
              aria-label="Colonne"
              className="mt-1 w-full bg-slate-950 border border-slate-700 rounded-lg px-2 py-1.5 text-white"
            />
          </label>
          <label className="block">
            <span className="text-slate-400">Bezel Orizz. (mm)</span>
            <input
              type="number"
              min={0}
              max={80}
              value={bezelHorizontalMM}
              onChange={(e) => setBezelHorizontalMM(Number(e.target.value))}
              aria-label="Bezel Orizzontale mm"
              className="mt-1 w-full bg-slate-950 border border-slate-700 rounded-lg px-2 py-1.5 text-white"
            />
          </label>
          <div className="flex gap-2 items-end">
            <label className="flex-1 block">
              <span className="text-slate-400">Bezel Vert. (mm)</span>
              <input
                type="number"
                min={0}
                max={80}
                value={bezelVerticalMM}
                onChange={(e) => setBezelVerticalMM(Number(e.target.value))}
                aria-label="Bezel Verticale mm"
                className="mt-1 w-full bg-slate-950 border border-slate-700 rounded-lg px-2 py-1.5 text-white"
              />
            </label>
            <button type="submit" className="bg-sky-600 hover:bg-sky-500 text-white rounded-lg px-3 py-1.5 font-medium flex items-center justify-center gap-1 h-[30px]">
              <Plus className="w-3.5 h-3.5" /> Crea
            </button>
          </div>
        </form>

        {walls.length > 0 && (
          <div className="flex flex-wrap gap-2">
            {walls.map((w) => (
              <div key={w.id} className="flex items-center gap-1.5 bg-slate-950 border border-slate-800 rounded-lg px-2.5 py-1.5 text-xs">
                <button
                  type="button"
                  onClick={() => void applyWallSelection(w)}
                  className={selectedWallId === w.id ? 'text-sky-400 font-semibold' : 'text-slate-300'}
                >
                  {w.name} ({w.tiles && w.tiles.length > 0 ? `${w.tiles.length} schermi` : `${w.rows}x${w.cols}`})
                </button>
                <button
                  type="button"
                  aria-label={`Elimina videowall ${w.name}`}
                  onClick={() => {
                    void api.deleteVideowall(w.id).then(() => {
                      if (selectedWallId === w.id) setSelectedWallId('');
                      return loadWalls();
                    });
                  }}
                  className="text-slate-500 hover:text-rose-400"
                >
                  <Trash2 className="w-3.5 h-3.5" />
                </button>
              </div>
            ))}
          </div>
        )}

        {selectedWall && (
          <div className="space-y-4 pt-2 border-t border-slate-800">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <div
                role="tablist"
                aria-label="Modalità vista videowall"
                className="inline-flex items-center rounded-lg border border-slate-700 bg-slate-950 p-0.5 gap-1 text-xs"
              >
                <button
                  type="button"
                  role="tab"
                  aria-selected={viewMode === 'editor'}
                  onClick={() => setViewMode('editor')}
                  className={`inline-flex items-center gap-1.5 rounded-md px-3 py-1.5 font-semibold transition-colors ${
                    viewMode === 'editor'
                      ? 'bg-[#2563eb] text-white'
                      : 'text-slate-300 hover:bg-slate-800'
                  }`}
                >
                  <SlidersHorizontal className="w-3.5 h-3.5" />
                  Editor Disposizione
                </button>
                <button
                  type="button"
                  role="tab"
                  aria-selected={viewMode === 'live'}
                  onClick={() => setViewMode('live')}
                  className={`inline-flex items-center gap-1.5 rounded-md px-3 py-1.5 font-semibold transition-colors ${
                    viewMode === 'live'
                      ? 'bg-[#2563eb] text-white'
                      : 'text-slate-300 hover:bg-slate-800'
                  }`}
                >
                  <Play className="w-3.5 h-3.5" />
                  Anteprima Live a Video
                </button>
              </div>

              <button
                type="button"
                onClick={() => setPreviewOpen(true)}
                className="inline-flex items-center gap-1.5 rounded-lg bg-emerald-600 hover:bg-emerald-500 px-3.5 py-1.5 text-xs font-semibold text-white shadow-sm"
              >
                <Eye className="w-3.5 h-3.5" />
                Anteprima Live Videowall
              </button>
            </div>

            <div className="grid grid-cols-1 md:grid-cols-3 gap-3 text-xs">
              <label className="block">
                <span className="text-slate-400">Larghezza Bezel Orizzontale (mm tra schermi): <strong className="text-white">{editBezelH}mm</strong></span>
                <input
                  type="number"
                  min={0}
                  max={80}
                  aria-label="Modifica Bezel Orizzontale mm"
                  value={editBezelH}
                  onChange={(e) => applyBezelRecalcToDraft(Number(e.target.value), editBezelV)}
                  className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-white"
                />
              </label>
              <label className="block">
                <span className="text-slate-400">Larghezza Bezel Verticale (mm tra schermi): <strong className="text-white">{editBezelV}mm</strong></span>
                <input
                  type="number"
                  min={0}
                  max={80}
                  aria-label="Modifica Bezel Verticale mm"
                  value={editBezelV}
                  onChange={(e) => applyBezelRecalcToDraft(editBezelH, Number(e.target.value))}
                  className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-white"
                />
              </label>
              <label className="block">
                <span className="text-slate-400">Playlist Sincronizzata Videowall</span>
                <select
                  aria-label="Playlist Videowall"
                  value={wallPlaylistId}
                  onChange={(e) => setWallPlaylistId(e.target.value)}
                  className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-white"
                >
                  <option value="">-- Usa template dei singoli schermi --</option>
                  {playlists.map((pl) => (
                    <option key={pl.id} value={pl.id}>
                      {pl.name}
                    </option>
                  ))}
                </select>
              </label>
            </div>

            {viewMode === 'editor' ? (
              <VideowallCanvas
                tiles={wallTilesDraft}
                devices={approvedDevices}
                bezelHorizontalMM={editBezelH}
                bezelVerticalMM={editBezelV}
                baseWidthMM={selectedWall.screen_width_mm || 1200}
                baseHeightMM={selectedWall.screen_height_mm || 680}
                baseWidthPx={selectedWall.screen_width_px || 1920}
                baseHeightPx={selectedWall.screen_height_px || 1080}
                onChange={setWallTilesDraft}
              />
            ) : (
              <LiveVideowallPreviewStage
                wall={{
                  ...selectedWall,
                  bezel_left_mm: editBezelH / 2,
                  bezel_right_mm: editBezelH / 2,
                  bezel_top_mm: editBezelV / 2,
                  bezel_bottom_mm: editBezelV / 2,
                  playlist_id: wallPlaylistId,
                }}
                tiles={computedPreviewTiles}
                playlists={playlists}
                media={media}
                devices={approvedDevices}
                templates={templates}
                dataSources={dataSources}
                onAssignPlaylist={(id) => {
                  setWallPlaylistId(id);
                  onNotify('Playlist selezionata sul videowall. Premi "Salva & Applica Videowall" per inviare agli schermi.');
                }}
              />
            )}

            <div className="flex flex-wrap items-center justify-between gap-2 pt-2">
              <div className="text-xs text-slate-400 flex items-center gap-1.5">
                {approvedDevices.some((d) => d.assignment_locked) && (
                  <>
                    <Lock className="w-3.5 h-3.5 text-amber-400" />
                    <span>I display con lucchetto attivo non possono cambiare videowall.</span>
                  </>
                )}
              </div>
              <div className="flex items-center gap-2 text-xs">
                <button
                  type="button"
                  disabled={saving}
                  onClick={handleSaveClick}
                  className="inline-flex items-center gap-1.5 rounded-lg bg-sky-600 hover:bg-sky-500 disabled:opacity-50 px-4 py-2 font-semibold text-white"
                >
                  <Save className="w-3.5 h-3.5" />
                  Salva & Applica Videowall
                </button>
              </div>
            </div>
          </div>
        )}
      </section>

      {previewOpen && selectedWall && (
        <LiveVideowallPreviewModal
          wall={{
            ...selectedWall,
            bezel_left_mm: editBezelH / 2,
            bezel_right_mm: editBezelH / 2,
            bezel_top_mm: editBezelV / 2,
            bezel_bottom_mm: editBezelV / 2,
            playlist_id: wallPlaylistId,
          }}
          tiles={computedPreviewTiles}
          playlists={playlists}
          media={media}
          devices={approvedDevices}
          templates={templates}
          dataSources={dataSources}
          onAssignPlaylist={(id) => {
            setWallPlaylistId(id);
            onNotify('Playlist selezionata sul videowall. Premi "Salva & Applica Videowall" per inviare agli schermi.');
          }}
          onClose={() => setPreviewOpen(false)}
        />
      )}

      <AssignmentConfirmModal
        open={confirmOpen}
        title="Conferma Assegnazione Videowall"
        targetSummary={`Videowall: ${selectedWall?.name || ''} (${involvedDevices.length} display)`}
        devices={involvedDevices}
        confirming={saving}
        confirmLabel="Conferma & Applica Videowall"
        onConfirm={() => void executeSaveWall()}
        onCancel={() => setConfirmOpen(false)}
      />
    </div>
  );
};
