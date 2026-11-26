import React, { useEffect, useState } from 'react';
import { Database, Grid, Plus, RefreshCw, Trash2 } from 'lucide-react';
import { api } from '../api';
import type { DataBoundSourceRecord, TileViewport, WallLayout } from '../types';

export const VideowallDataView: React.FC<{ onNotify: (msg: string) => void }> = ({ onNotify }) => {
  const [walls, setWalls] = useState<WallLayout[]>([]);
  const [selectedWallId, setSelectedWallId] = useState<string>('');
  const [tiles, setTiles] = useState<TileViewport[]>([]);
  const [sources, setSources] = useState<DataBoundSourceRecord[]>([]);
  const [previewRows, setPreviewRows] = useState<Array<Record<string, unknown>>>([]);

  const [wallName, setWallName] = useState('Lobby 2x2 Wall');
  const [rows, setRows] = useState(2);
  const [cols, setCols] = useState(2);
  const [bezelMM, setBezelMM] = useState(5);

  const [srcName, setSrcName] = useState('Listino Bar CSV');
  const [srcKind, setSrcKind] = useState<'json_rest' | 'csv' | 'rss'>('csv');
  const [srcUrl, setSrcUrl] = useState('https://data.example.local/menu.csv');

  const loadAll = async () => {
    const [vw, db] = await Promise.all([
      api.listVideowalls().catch(() => []),
      api.listDataBoundSources().catch(() => []),
    ]);
    setWalls(vw);
    setSources(db);
    if (vw.length > 0 && !selectedWallId) {
      setSelectedWallId(vw[0].id);
      const tRes = await api.getVideowallTiles(vw[0].id).catch(() => null);
      if (tRes) setTiles(tRes.tiles);
    }
  };

  useEffect(() => {
    void loadAll();
  }, []);

  const handleCreateWall = async (e: React.FormEvent) => {
    e.preventDefault();
    const created = await api.createVideowall({
      name: wallName,
      rows,
      cols,
      screen_width_px: 1920,
      screen_height_px: 1080,
      screen_width_mm: 1200,
      screen_height_mm: 680,
      bezel_top_mm: bezelMM,
      bezel_bottom_mm: bezelMM,
      bezel_left_mm: bezelMM,
      bezel_right_mm: bezelMM,
    });
    setSelectedWallId(created.id);
    const tRes = await api.getVideowallTiles(created.id);
    setTiles(tRes.tiles);
    onNotify(`Videowall ${created.name} creato (${tRes.tiles.length} schermi).`);
    await loadAll();
  };

  const handleSelectWall = async (id: string) => {
    setSelectedWallId(id);
    const tRes = await api.getVideowallTiles(id);
    setTiles(tRes.tiles);
  };

  const handleCreateSource = async (e: React.FormEvent) => {
    e.preventDefault();
    await api.createDataBoundSource({ name: srcName, kind: srcKind, url: srcUrl });
    onNotify('Fonte Data-Bound salvata.');
    await loadAll();
  };

  const handleSyncSource = async (id: string) => {
    const res = await api.syncDataBoundSource(id);
    setPreviewRows(res.rows);
    onNotify(`Sincronizzate ${res.count} righe nella cache locale.`);
    await loadAll();
  };

  return (
    <div className="space-y-6">
      <div>
        <h2 className="text-xl font-bold text-white flex items-center gap-2">
          <Grid className="w-5 h-5 text-sky-400" />
          Videowall & Bezel Compensation + Data-Bound Widgets
        </h2>
        <p className="text-sm text-slate-400">
          Configura matrici multischermo con compensazione fisica cornici e sorgenti JSON/CSV/RSS per listini e bacheche dinamiche offline-first.
        </p>
      </div>

      <div className="grid grid-cols-1 lg:grid-cols-2 gap-6">
        {/* Videowall & Bezel Compensation */}
        <section className="rounded-xl border border-slate-800 bg-slate-900/70 p-4 space-y-4">
          <h3 className="font-semibold text-white flex items-center gap-2">
            <Grid className="w-4 h-4 text-sky-400" /> Progettista Videowall
          </h3>
          <form onSubmit={handleCreateWall} className="grid grid-cols-2 sm:grid-cols-5 gap-2 text-xs">
            <input
              value={wallName}
              onChange={(e) => setWallName(e.target.value)}
              placeholder="Nome"
              className="sm:col-span-2 bg-slate-950 border border-slate-700 rounded-lg px-2.5 py-1.5 text-white"
            />
            <input
              type="number"
              min={1}
              max={8}
              value={rows}
              onChange={(e) => setRows(Number(e.target.value))}
              aria-label="Righe"
              className="bg-slate-950 border border-slate-700 rounded-lg px-2 py-1.5 text-white"
            />
            <input
              type="number"
              min={1}
              max={8}
              value={cols}
              onChange={(e) => setCols(Number(e.target.value))}
              aria-label="Colonne"
              className="bg-slate-950 border border-slate-700 rounded-lg px-2 py-1.5 text-white"
            />
            <button type="submit" className="bg-sky-600 hover:bg-sky-500 text-white rounded-lg px-3 py-1.5 font-medium flex items-center justify-center gap-1">
              <Plus className="w-3.5 h-3.5" /> Crea
            </button>
          </form>

          <label className="block text-xs text-slate-400">
            Cornice (Bezel mm per lato): {bezelMM}mm
            <input
              type="range"
              min={0}
              max={30}
              value={bezelMM}
              onChange={(e) => setBezelMM(Number(e.target.value))}
              className="w-full"
            />
          </label>

          {walls.length > 0 && (
            <div className="flex flex-wrap gap-2">
              {walls.map((w) => (
                <div key={w.id} className="flex items-center gap-1 bg-slate-950 border border-slate-800 rounded-lg px-2 py-1 text-xs">
                  <button
                    onClick={() => void handleSelectWall(w.id)}
                    className={selectedWallId === w.id ? 'text-sky-400 font-semibold' : 'text-slate-300'}
                  >
                    {w.name} ({w.rows}x{w.cols})
                  </button>
                  <button
                    onClick={() => void api.deleteVideowall(w.id).then(loadAll)}
                    className="text-slate-500 hover:text-rose-400"
                  >
                    <Trash2 className="w-3 h-3" />
                  </button>
                </div>
              ))}
            </div>
          )}

          {tiles.length > 0 && (
            <svg viewBox="0 0 100 60" className="w-full h-48 rounded-lg bg-slate-950 border border-slate-800">
              {tiles.map((t) => (
                <g key={`${t.row}-${t.col}`}>
                  <rect
                    x={t.crop_x * 96 + 2}
                    y={t.crop_y * 56 + 2}
                    width={t.crop_w * 96}
                    height={t.crop_h * 56}
                    fill="#0ea5e922"
                    stroke="#38bdf8"
                    strokeWidth="0.6"
                  />
                  <text
                    x={t.crop_x * 96 + 4}
                    y={t.crop_y * 56 + 7}
                    fontSize="3"
                    fill="#e2e8f0"
                  >
                    [{t.row},{t.col}] {(t.crop_w * 100).toFixed(1)}%x{(t.crop_h * 100).toFixed(1)}%
                  </text>
                </g>
              ))}
            </svg>
          )}
        </section>

        {/* Data-Bound Dynamic Widgets */}
        <section className="rounded-xl border border-slate-800 bg-slate-900/70 p-4 space-y-4">
          <h3 className="font-semibold text-white flex items-center gap-2">
            <Database className="w-4 h-4 text-emerald-400" /> Sorgenti Dati Data-Bound (REST / CSV / RSS)
          </h3>
          <form onSubmit={handleCreateSource} className="grid grid-cols-1 sm:grid-cols-4 gap-2 text-xs">
            <input value={srcName} onChange={(e) => setSrcName(e.target.value)} className="bg-slate-950 border border-slate-700 rounded-lg px-2 py-1.5 text-white" />
            <select
              value={srcKind}
              onChange={(e) => setSrcKind(e.target.value as typeof srcKind)}
              className="bg-slate-950 border border-slate-700 rounded-lg px-2 py-1.5 text-white"
            >
              <option value="csv">CSV</option>
              <option value="json_rest">JSON REST</option>
              <option value="rss">RSS / Atom</option>
            </select>
            <input value={srcUrl} onChange={(e) => setSrcUrl(e.target.value)} className="bg-slate-950 border border-slate-700 rounded-lg px-2 py-1.5 text-white" />
            <button type="submit" className="bg-emerald-600 hover:bg-emerald-500 text-white rounded-lg px-3 py-1.5 font-medium">
              Aggiungi
            </button>
          </form>

          <div className="space-y-2 max-h-40 overflow-auto">
            {sources.map((s) => (
              <div key={s.id} className="flex items-center justify-between p-2.5 rounded-lg bg-slate-950 border border-slate-800 text-xs">
                <div>
                  <div className="font-semibold text-white">
                    {s.name} · <span className="uppercase text-emerald-400">{s.kind}</span>
                  </div>
                  <div className="text-slate-400 truncate max-w-xs">{s.url}</div>
                </div>
                <div className="flex items-center gap-1.5">
                  <button
                    onClick={() => void handleSyncSource(s.id)}
                    className="px-2 py-1 rounded bg-slate-800 hover:bg-slate-700 text-slate-200 flex items-center gap-1"
                  >
                    <RefreshCw className="w-3 h-3" /> Sync
                  </button>
                  <button
                    onClick={() => void api.deleteDataBoundSource(s.id).then(loadAll)}
                    className="text-slate-400 hover:text-rose-400 p-1"
                  >
                    <Trash2 className="w-4 h-4" />
                  </button>
                </div>
              </div>
            ))}
          </div>

          {previewRows.length > 0 && (
            <pre className="text-[11px] bg-slate-950 border border-slate-800 rounded-lg p-2.5 max-h-32 overflow-auto text-emerald-300">
              {JSON.stringify(previewRows, null, 2)}
            </pre>
          )}
        </section>
      </div>
    </div>
  );
};
