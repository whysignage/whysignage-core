import React, { useEffect, useMemo, useState } from 'react';
import { Database, Grid, Plus, RefreshCw, Save, Trash2 } from 'lucide-react';
import { api } from '../api';
import type {
  DataBoundSourceRecord,
  Device,
  Playlist,
  TileViewport,
  WallLayout,
} from '../types';

const CSV_PRESETS: Array<{ label: string; name: string; csv: string }> = [
  {
    label: 'Listino Caffetteria',
    name: 'Listino Caffetteria',
    csv: 'prodotto,descrizione,prezzo\nEspresso,Miscela arabica 100%,1.30€\nCappuccino,Latte fresco e cacao,1.80€\nCroissant Artigianale,Burro e crema pasticcera,1.60€\nSpremuta d’Arancia,Arance rosse fresche,3.50€',
  },
  {
    label: 'Orari Partenze',
    name: 'Partenze Terminal',
    csv: 'linea,destinazione,orario,stato\nM1,Duomo / Rho Fiera,08:15,In orario\nM2,Centrale FS,08:22,Imbarco\nM4,Aeroporto Linate,08:30,In orario',
  },
  {
    label: 'Bacheca Turni',
    name: 'Turni Reception',
    csv: 'sportello,operatore,servizio\nSportello 1,Marco R.,Accoglienza Ospiti\nSportello 2,Elena B.,Ritiro Badge\nSportello 3,Luca V.,Assistenza VIP',
  },
];

function rowsToCsv(rawJson?: string): string {
  try {
    const parsed = JSON.parse(rawJson || '[]');
    if (!Array.isArray(parsed) || parsed.length === 0) return '';
    const cols = Object.keys(parsed[0] as Record<string, unknown>);
    const lines = [cols.join(',')];
    for (const r of parsed) {
      const rec = r as Record<string, unknown>;
      lines.push(cols.map((c) => String(rec[c] ?? '').replace(/[\r\n,]+/g, ' ')).join(','));
    }
    return lines.join('\n');
  } catch {
    return '';
  }
}

export const VideowallDataView: React.FC<{
  devices?: Device[];
  playlists?: Playlist[];
  onNotify: (msg: string) => void;
  onRefresh?: () => Promise<void>;
}> = ({ devices = [], playlists = [], onNotify, onRefresh }) => {
  const [walls, setWalls] = useState<WallLayout[]>([]);
  const [selectedWallId, setSelectedWallId] = useState<string>('');
  const [tiles, setTiles] = useState<TileViewport[]>([]);
  const [wallPlaylistId, setWallPlaylistId] = useState<string>('');
  const [wallAssignments, setWallAssignments] = useState<Record<string, string>>({});
  const [sources, setSources] = useState<DataBoundSourceRecord[]>([]);
  const [selectedSourceId, setSelectedSourceId] = useState<string>('');
  const [csvDraft, setCsvDraft] = useState<string>('');
  const [previewRows, setPreviewRows] = useState<Array<Record<string, unknown>>>([]);

  const [wallName, setWallName] = useState('Lobby 2x2 Wall');
  const [rows, setRows] = useState(2);
  const [cols, setCols] = useState(2);
  const [bezelMM, setBezelMM] = useState(5);

  const [srcName, setSrcName] = useState('Listino Bar CSV');
  const [srcKind, setSrcKind] = useState<'manual' | 'json_rest' | 'csv' | 'rss'>('manual');
  const [srcUrl, setSrcUrl] = useState('');

  const loadAll = async () => {
    const [vw, db] = await Promise.all([
      api.listVideowalls().catch(() => []),
      api.listDataBoundSources().catch(() => []),
    ]);
    setWalls(vw);
    setSources(db);
    if (vw.length > 0 && !selectedWallId) {
      setSelectedWallId(vw[0].id);
      setWallPlaylistId(vw[0].playlist_id || '');
      setWallAssignments(vw[0].assignments || {});
      const tRes = await api.getVideowallTiles(vw[0].id).catch(() => null);
      if (tRes && Array.isArray(tRes.tiles)) setTiles(tRes.tiles);
    }
    if (db.length > 0 && !selectedSourceId) {
      setSelectedSourceId(db[0].id);
      setCsvDraft(rowsToCsv(db[0].cached_rows_json));
    }
  };

  useEffect(() => {
    void loadAll();
  }, []);

  const selectedWall = useMemo(
    () => walls.find((w) => w.id === selectedWallId) || null,
    [walls, selectedWallId]
  );

  const approvedDevices = useMemo(
    () => devices.filter((d) => d.pairing_status === 'approved'),
    [devices]
  );

  const selectedSource = useMemo(
    () => sources.find((s) => s.id === selectedSourceId) || null,
    [sources, selectedSourceId]
  );

  const selectedSourceRows = useMemo(() => {
    if (previewRows.length > 0 && !selectedSource) return previewRows;
    try {
      const parsed = JSON.parse(selectedSource?.cached_rows_json || '[]');
      return Array.isArray(parsed) ? (parsed as Array<Record<string, unknown>>) : [];
    } catch {
      return previewRows;
    }
  }, [selectedSource, previewRows]);

  const handleSelectSource = (src: DataBoundSourceRecord) => {
    setSelectedSourceId(src.id);
    setCsvDraft(rowsToCsv(src.cached_rows_json));
    try {
      const parsed = JSON.parse(src.cached_rows_json || '[]');
      setPreviewRows(Array.isArray(parsed) ? parsed : []);
    } catch {
      setPreviewRows([]);
    }
  };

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
    const nextTiles = Array.isArray(tRes?.tiles) ? tRes.tiles : [];
    setTiles(nextTiles);
    onNotify(`Videowall ${created.name} creato (${nextTiles.length} schermi).`);
    await loadAll();
  };

  const handleSelectWall = async (id: string) => {
    setSelectedWallId(id);
    const match = walls.find((w) => w.id === id);
    if (match) {
      setWallPlaylistId(match.playlist_id || '');
      setWallAssignments(match.assignments || {});
    }
    const tRes = await api.getVideowallTiles(id);
    setTiles(Array.isArray(tRes?.tiles) ? tRes.tiles : []);
  };

  const handleSaveWallOrchestration = async () => {
    if (!selectedWall) return;
    const res = await api.updateVideowall(selectedWall.id, {
      ...selectedWall,
      playlist_id: wallPlaylistId,
      assignments: wallAssignments,
    });
    setTiles(Array.isArray(res?.tiles) ? res.tiles : []);
    onNotify(`Videowall "${selectedWall.name}" salvato e sincronizzato sui display.`);
    await loadAll();
  };

  const handleCreateSource = async (e: React.FormEvent) => {
    e.preventDefault();
    const created = await api.createDataBoundSource({
      name: srcName,
      kind: srcKind,
      url: srcUrl,
      ...(srcKind === 'manual' && csvDraft.trim() ? { csv_text: csvDraft } : {}),
    });
    setSelectedSourceId(created.id);
    setCsvDraft(rowsToCsv(created.cached_rows_json));
    onNotify('Fonte Data-Bound salvata.');
    await loadAll();
    if (onRefresh) await onRefresh();
  };

  const handleSyncSource = async (id: string) => {
    const res = await api.syncDataBoundSource(id);
    setPreviewRows(res.rows);
    onNotify(`Sincronizzate ${res.count} righe nella cache locale.`);
    await loadAll();
    if (onRefresh) await onRefresh();
  };

  const handleSaveOfflineRows = async () => {
    if (!selectedSourceId) return;
    const res = await api.updateDataBoundRows(selectedSourceId, { csv_text: csvDraft });
    setPreviewRows(res.rows);
    onNotify(`Aggiornate ${res.count} righe offline e inviate ai player.`);
    await loadAll();
    if (onRefresh) await onRefresh();
  };

  return (
    <div className="space-y-6">
      <div>
        <h2 className="text-xl font-bold text-white flex items-center gap-2">
          <Grid className="w-5 h-5 text-sky-400" />
          Videowall & Bezel Compensation + Data-Bound Widgets
        </h2>
        <p className="text-sm text-slate-400">
          Configura matrici multischermo con compensazione fisica cornici e sorgenti JSON/CSV/RSS o dataset offline per listini, menu e bacheche dinamiche.
        </p>
      </div>

      <div className="grid grid-cols-1 lg:grid-cols-2 gap-6">
        {/* Videowall & Bezel Compensation */}
        <section className="rounded-xl border border-slate-800 bg-[var(--ws-panel)] p-4 space-y-4">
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

          {selectedWall && (
            <div className="rounded-lg border border-slate-800 bg-[var(--ws-recessed)] p-3 space-y-2.5 text-xs">
              <div className="font-semibold text-white">
                Assegnazione Display alla Matrice ({selectedWall.rows}x{selectedWall.cols})
              </div>
              <label className="block text-slate-400">
                Playlist Sincronizzata Videowall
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

              <div
                className="grid gap-2"
                style={{ gridTemplateColumns: `repeat(${selectedWall.cols}, minmax(0, 1fr))` }}
              >
                {Array.from({ length: selectedWall.rows }).map((_, r) =>
                  Array.from({ length: selectedWall.cols }).map((__, c) => {
                    const key = `${r}:${c}`;
                    return (
                      <div key={key} className="rounded border border-slate-800 bg-slate-950 p-2 space-y-1">
                        <div className="font-mono text-[10px] text-sky-400">Tile [{r},{c}]</div>
                        <select
                          aria-label={`Display tile ${key}`}
                          value={wallAssignments[key] || ''}
                          onChange={(e) =>
                            setWallAssignments((prev) => ({ ...prev, [key]: e.target.value }))
                          }
                          className="w-full rounded border border-slate-700 bg-slate-900 px-1.5 py-1 text-[11px] text-white"
                        >
                          <option value="">Non assegnato</option>
                          {approvedDevices.map((d) => (
                            <option key={d.id} value={d.id}>
                              {d.name}
                            </option>
                          ))}
                        </select>
                      </div>
                    );
                  })
                )}
              </div>

              <button
                type="button"
                onClick={() => void handleSaveWallOrchestration()}
                className="inline-flex items-center gap-1.5 rounded-lg bg-sky-600 hover:bg-sky-500 px-3 py-1.5 font-semibold text-white"
              >
                <Save className="w-3.5 h-3.5" />
                Salva & Applica Videowall
              </button>
            </div>
          )}
        </section>

        {/* Data-Bound Dynamic Widgets */}
        <section className="rounded-xl border border-slate-800 bg-[var(--ws-panel)] p-4 space-y-4">
          <h3 className="font-semibold text-white flex items-center gap-2">
            <Database className="w-4 h-4 text-emerald-400" /> Sorgenti Dati Data-Bound (Offline / REST / CSV / RSS)
          </h3>
          <form onSubmit={handleCreateSource} className="grid grid-cols-1 sm:grid-cols-4 gap-2 text-xs">
            <input
              aria-label="Nome fonte dati"
              value={srcName}
              onChange={(e) => setSrcName(e.target.value)}
              placeholder="Nome fonte"
              className="bg-slate-950 border border-slate-700 rounded-lg px-2 py-1.5 text-white"
            />
            <select
              aria-label="Tipo fonte dati"
              value={srcKind}
              onChange={(e) => setSrcKind(e.target.value as typeof srcKind)}
              className="bg-slate-950 border border-slate-700 rounded-lg px-2 py-1.5 text-white"
            >
              <option value="manual">Dataset Locale</option>
              <option value="csv">CSV URL</option>
              <option value="json_rest">JSON REST</option>
              <option value="rss">RSS / Atom</option>
            </select>
            <input
              aria-label="URL fonte dati"
              value={srcUrl}
              onChange={(e) => setSrcUrl(e.target.value)}
              placeholder={srcKind === 'manual' ? 'Opzionale (locale)' : 'https://...'}
              className="bg-slate-950 border border-slate-700 rounded-lg px-2 py-1.5 text-white"
            />
            <button type="submit" className="bg-emerald-600 hover:bg-emerald-500 text-white rounded-lg px-3 py-1.5 font-medium">
              Aggiungi
            </button>
          </form>

          <div className="space-y-2 max-h-40 overflow-auto">
            {sources.map((s) => {
              const active = selectedSourceId === s.id;
              return (
                <div
                  key={s.id}
                  onClick={() => handleSelectSource(s)}
                  className={`flex items-center justify-between p-2.5 rounded-lg border text-xs cursor-pointer ${
                    active
                      ? 'bg-emerald-500/10 border-emerald-500/40'
                      : 'bg-slate-950 border-slate-800 hover:border-slate-700'
                  }`}
                >
                  <div className="min-w-0">
                    <div className="font-semibold text-white">
                      {s.name} · <span className="uppercase text-emerald-400">{s.kind}</span>
                    </div>
                    <div className="text-slate-400 truncate max-w-xs">
                      {s.url || 'Dataset locale offline-first'}
                    </div>
                  </div>
                  <div className="flex items-center gap-1.5 shrink-0">
                    {s.url && (
                      <button
                        type="button"
                        onClick={(e) => {
                          e.stopPropagation();
                          void handleSyncSource(s.id);
                        }}
                        className="px-2 py-1 rounded bg-slate-800 hover:bg-slate-700 text-slate-200 flex items-center gap-1"
                      >
                        <RefreshCw className="w-3 h-3" /> Sync
                      </button>
                    )}
                    <button
                      type="button"
                      onClick={async (e) => {
                        e.stopPropagation();
                        await api.deleteDataBoundSource(s.id);
                        await loadAll();
                        if (onRefresh) await onRefresh();
                      }}
                      className="text-slate-400 hover:text-rose-400 p-1"
                    >
                      <Trash2 className="w-4 h-4" />
                    </button>
                  </div>
                </div>
              );
            })}
          </div>

          {/* Inline Offline CSV Dataset Editor */}
          <div className="rounded-lg border border-slate-800 bg-[var(--ws-recessed)] p-3 space-y-2.5 text-xs">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <span className="font-semibold text-white">
                Modifica Dati Offline (CSV){selectedSource ? ` — ${selectedSource.name}` : ''}
              </span>
              <div className="flex flex-wrap gap-1.5">
                {CSV_PRESETS.map((p) => (
                  <button
                    key={p.label}
                    type="button"
                    onClick={() => {
                      setSrcName(p.name);
                      setCsvDraft(p.csv);
                    }}
                    className="rounded border border-slate-700 bg-[var(--ws-panel)] px-2 py-0.5 text-[10px] font-medium text-slate-300 hover:border-emerald-500"
                  >
                    {p.label}
                  </button>
                ))}
              </div>
            </div>
            <textarea
              aria-label="Contenuto CSV Data-Bound"
              rows={4}
              value={csvDraft}
              onChange={(e) => setCsvDraft(e.target.value)}
              placeholder="prodotto,descrizione,prezzo&#10;Espresso,Miscela arabica,1.30€"
              className="w-full rounded-lg border border-slate-700 bg-slate-950 p-2 font-mono text-[11px] text-slate-200"
            />
            <div className="flex items-center justify-between gap-2">
              <span className="text-[11px] text-slate-400">
                Prima riga = intestazioni colonna. Inseribile in qualsiasi Playlist.
              </span>
              <button
                type="button"
                disabled={!selectedSourceId}
                onClick={() => void handleSaveOfflineRows()}
                className="inline-flex items-center gap-1 rounded-lg bg-emerald-600 hover:bg-emerald-500 disabled:opacity-40 px-3 py-1.5 font-semibold text-white"
              >
                <Save className="w-3.5 h-3.5" />
                Salva Righe
              </button>
            </div>
          </div>

          {selectedSourceRows.length > 0 && (
            <div className="overflow-x-auto rounded-lg border border-slate-800 bg-slate-950 p-2.5 max-h-40">
              <table className="w-full text-left text-[11px]">
                <thead className="text-slate-400 border-b border-slate-800">
                  <tr>
                    {Object.keys(selectedSourceRows[0]).map((col) => (
                      <th key={col} className="py-1 pr-3 font-semibold">
                        {col}
                      </th>
                    ))}
                  </tr>
                </thead>
                <tbody className="divide-y divide-slate-800/70 text-slate-200">
                  {selectedSourceRows.slice(0, 8).map((r, i) => (
                    <tr key={i}>
                      {Object.keys(selectedSourceRows[0]).map((col) => (
                        <td key={col} className="py-1 pr-3 truncate max-w-[10rem]">
                          {String(r[col] ?? '')}
                        </td>
                      ))}
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </section>
      </div>
    </div>
  );
};
