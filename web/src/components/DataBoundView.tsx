import React, { useEffect, useMemo, useState } from 'react';
import { Database, RefreshCw, Save, Trash2 } from 'lucide-react';
import { api } from '../api';
import type { DataBoundSourceRecord } from '../types';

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

export const DataBoundView: React.FC<{
  onNotify: (msg: string) => void;
  onRefresh?: () => Promise<void>;
}> = ({ onNotify, onRefresh }) => {
  const [sources, setSources] = useState<DataBoundSourceRecord[]>([]);
  const [selectedSourceId, setSelectedSourceId] = useState<string>('');
  const [csvDraft, setCsvDraft] = useState<string>('');
  const [previewRows, setPreviewRows] = useState<Array<Record<string, unknown>>>([]);

  const [srcName, setSrcName] = useState('Listino Bar CSV');
  const [srcKind, setSrcKind] = useState<'manual' | 'json_rest' | 'csv' | 'rss' | 'google_sheets' | 'weather' | 'transit' | 'queue'>('manual');
  const [srcUrl, setSrcUrl] = useState('');
  const [srcRootPath, setSrcRootPath] = useState('');
  const [srcHeaderLine, setSrcHeaderLine] = useState('');

  const loadSources = async () => {
    const db = await api.listDataBoundSources().catch(() => []);
    setSources(db);
    if (db.length > 0 && !selectedSourceId) {
      setSelectedSourceId(db[0].id);
      setCsvDraft(rowsToCsv(db[0].cached_rows_json));
    }
  };

  useEffect(() => {
    void loadSources();
  }, []);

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

  const handleCreateSource = async (e: React.FormEvent) => {
    e.preventDefault();
    const parsedHeaders: Record<string, string> = {};
    if (srcHeaderLine.trim()) {
      const idx = srcHeaderLine.indexOf(':');
      if (idx > 0) {
        const hk = srcHeaderLine.slice(0, idx).trim();
        const hv = srcHeaderLine.slice(idx + 1).trim();
        if (hk && hv) parsedHeaders[hk] = hv;
      }
    }
    const created = await api.createDataBoundSource({
      name: srcName,
      kind: srcKind,
      url: srcUrl,
      ...( ['json_rest', 'weather', 'transit', 'queue'].includes(srcKind) && srcRootPath.trim()
        ? { root_path: srcRootPath.trim() }
        : {} ),
      ...(Object.keys(parsedHeaders).length > 0 ? { headers: parsedHeaders } : {}),
      ...(srcKind === 'manual' && csvDraft.trim() ? { csv_text: csvDraft } : {}),
    });
    setSelectedSourceId(created.id);
    setCsvDraft(rowsToCsv(created.cached_rows_json));
    onNotify('Fonte Data-Bound salvata.');
    await loadSources();
    if (onRefresh) await onRefresh();
  };

  const handleSyncSource = async (id: string) => {
    const res = await api.syncDataBoundSource(id);
    setPreviewRows(res.rows);
    onNotify(`Sincronizzate ${res.count} righe nella cache locale.`);
    await loadSources();
    if (onRefresh) await onRefresh();
  };

  const handleSaveOfflineRows = async () => {
    if (!selectedSourceId) return;
    const res = await api.updateDataBoundRows(selectedSourceId, { csv_text: csvDraft });
    setPreviewRows(res.rows);
    onNotify(`Aggiornate ${res.count} righe offline e inviate ai player.`);
    await loadSources();
    if (onRefresh) await onRefresh();
  };

  return (
    <div className="space-y-6">
      <div>
        <h2 className="text-xl font-bold text-white flex items-center gap-2">
          <Database className="w-5 h-5 text-emerald-400" />
          Sorgenti Dati Collegate (Data-Bound)
        </h2>
        <p className="text-sm text-slate-400">
          Configura dataset offline CSV o endpoint JSON/CSV/RSS sincronizzati in cache per listini, menu, turni e bacheche dinamiche.
        </p>
      </div>

      <section className="rounded-xl border border-slate-800 bg-[var(--ws-panel)] p-5 space-y-4">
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
            <option value="google_sheets">Google Sheets (URL)</option>
            <option value="json_rest">JSON REST</option>
            <option value="rss">RSS / Atom</option>
            <option value="weather">Meteo (Open-Meteo / JSON)</option>
            <option value="transit">Orari Trasporti (JSON / CSV)</option>
            <option value="queue">Eliminacode / Sportelli (JSON / CSV)</option>
          </select>
          <input
            aria-label="URL fonte dati"
            value={srcUrl}
            onChange={(e) => setSrcUrl(e.target.value)}
            placeholder={
              srcKind === 'manual'
                ? 'Opzionale (locale)'
                : srcKind === 'google_sheets'
                ? 'https://docs.google.com/spreadsheets/d/...'
                : srcKind === 'weather'
                ? 'https://api.open-meteo.com/v1/forecast?...'
                : srcKind === 'transit'
                ? 'https://.../departures.json'
                : srcKind === 'queue'
                ? 'https://.../queue.json'
                : 'https://...'
            }
            className="bg-slate-950 border border-slate-700 rounded-lg px-2 py-1.5 text-white"
          />
          <button type="submit" className="bg-emerald-600 hover:bg-emerald-500 text-white rounded-lg px-3 py-1.5 font-medium">
            Aggiungi
          </button>
          {(srcKind === 'json_rest' || srcKind === 'weather' || srcKind === 'transit' || srcKind === 'queue') && (
            <input
              aria-label="Root Path JSON"
              value={srcRootPath}
              onChange={(e) => setSrcRootPath(e.target.value)}
              placeholder="Root path JSON (es. data.items)"
              className="sm:col-span-2 bg-slate-950 border border-slate-700 rounded-lg px-2 py-1.5 text-white"
            />
          )}
          {srcKind !== 'manual' && (
            <input
              aria-label="Header HTTP Data-Bound"
              value={srcHeaderLine}
              onChange={(e) => setSrcHeaderLine(e.target.value)}
              placeholder="Header HTTP opzionale (es. Authorization: Bearer ...)"
              className={`${srcKind === 'json_rest' || srcKind === 'weather' || srcKind === 'transit' || srcKind === 'queue' ? 'sm:col-span-2' : 'sm:col-span-4'} bg-slate-950 border border-slate-700 rounded-lg px-2 py-1.5 text-white`}
            />
          )}
        </form>

        <div className="space-y-2 max-h-52 overflow-auto">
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
                  <div className="text-slate-400 truncate max-w-md">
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
                    aria-label={`Elimina sorgente ${s.name}`}
                    onClick={async (e) => {
                      e.stopPropagation();
                      await api.deleteDataBoundSource(s.id);
                      if (selectedSourceId === s.id) {
                        setSelectedSourceId('');
                        setCsvDraft('');
                        setPreviewRows([]);
                      }
                      await loadSources();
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
              Prima riga = intestazioni colonna. Inseribile in qualsiasi Playlist o Zona Fissa.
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
          <div className="overflow-x-auto rounded-lg border border-slate-800 bg-slate-950 p-2.5 max-h-48">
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
  );
};
