import React, { useRef, useState } from 'react';
import { api } from '../api';

export interface AppImportProps {
  lang: string;
  onNotify: (s: string) => void;
  onRefresh: () => Promise<void>;
}

type ImportKind = 'quotes' | 'mrss';

interface ImportRow {
  title: string;
  body: string;
  date: string;
}

interface ImportMedia {
  url: string;
  mime: string;
  seconds: number;
  title: string;
}

interface PreviewState {
  count: number;
  rows: ImportRow[];
  media: ImportMedia[];
}

const MAX_IMPORT_BYTES = 2 * 1024 * 1024;
const PREVIEW_ROW_LIMIT = 50;

const COPY = {
  it: {
    title: 'Importa snapshot offline (CSV / MRSS)',
    badge: 'Snapshot statico manuale',
    notice: 'Crea una sorgente dati statica locale senza alcun fetch remoto automatico dal server.',
    kindLabel: 'Formato',
    quotesOpt: 'Quotazioni CSV (symbol,price,date)',
    mrssOpt: 'Media RSS XML (MRSS)',
    nameLabel: 'Nome sorgente',
    namePlaceholder: 'es. Listino giornaliero',
    fileLabel: 'Carica file locale (max 2 MiB)',
    textLabel: 'Contenuto CSV o XML',
    csvHint: 'Intestazione CSV obbligatoria: symbol,price,date',
    mrssHint: 'Solo gli URL enclosure HTTPS validati compaiono in anteprima per la revisione playlist.',
    previewBtn: 'Anteprima',
    confirmBtn: 'Conferma e salva snapshot',
    resetBtn: 'Svuota',
    loading: 'Elaborazione...',
    rowsHeading: 'Anteprima righe',
    mediaHeading: 'Enclosure HTTPS validati (revisione playlist)',
    noMedia: 'Nessun enclosure HTTPS valido rilevato.',
    colTitle: 'Titolo',
    colBody: 'Contenuto',
    colDate: 'Data / Sec',
    colUrl: 'URL HTTPS',
    colMime: 'MIME',
    colSec: 'Sec',
    truncated: 'Visualizzate le prime 50 righe su',
    errFileSize: 'Il file supera il limite di 2 MiB.',
    errEmpty: 'Inserisci o carica un contenuto CSV/MRSS.',
    errName: 'Inserisci un nome per salvare lo snapshot.',
    errGeneric: 'Operazione non riuscita.',
    okPreview: 'Anteprima pronta:',
    okSaved: 'Snapshot statico salvato:',
  },
  en: {
    title: 'Offline Snapshot Import (CSV / MRSS)',
    badge: 'Static manual snapshot',
    notice: 'Creates a static local data source with no automatic server-side remote URL fetching.',
    kindLabel: 'Format',
    quotesOpt: 'Quotes CSV (symbol,price,date)',
    mrssOpt: 'Media RSS XML (MRSS)',
    nameLabel: 'Source name',
    namePlaceholder: 'e.g. Daily Watchlist',
    fileLabel: 'Load local file (max 2 MiB)',
    textLabel: 'CSV or XML content',
    csvHint: 'Required CSV header: symbol,price,date',
    mrssHint: 'Only validated HTTPS enclosure URLs are listed below for playlist review.',
    previewBtn: 'Preview',
    confirmBtn: 'Confirm & Save Snapshot',
    resetBtn: 'Clear',
    loading: 'Working...',
    rowsHeading: 'Preview rows',
    mediaHeading: 'Validated HTTPS enclosures (playlist review)',
    noMedia: 'No valid HTTPS enclosures found.',
    colTitle: 'Title',
    colBody: 'Body',
    colDate: 'Date / Sec',
    colUrl: 'HTTPS URL',
    colMime: 'MIME',
    colSec: 'Sec',
    truncated: 'Showing first 50 rows of',
    errFileSize: 'File exceeds the 2 MiB limit.',
    errEmpty: 'Paste or upload CSV/MRSS content first.',
    errName: 'Enter a source name before saving.',
    errGeneric: 'Import request failed.',
    okPreview: 'Preview ready:',
    okSaved: 'Static snapshot saved:',
  },
} as const;

function isSafeHttpsUrl(raw: string): boolean {
  try {
    const parsed = new URL(raw);
    return parsed.protocol === 'https:' && parsed.hostname.length > 0 && !parsed.username && !parsed.password;
  } catch {
    return false;
  }
}

export function AppImport({ lang, onNotify, onRefresh }: AppImportProps): JSX.Element {
  const t = lang.toLowerCase().startsWith('it') ? COPY.it : COPY.en;
  const fileInputRef = useRef<HTMLInputElement | null>(null);

  const [kind, setKind] = useState<ImportKind>('quotes');
  const [name, setName] = useState<string>('');
  const [text, setText] = useState<string>('');
  const [preview, setPreview] = useState<PreviewState | null>(null);
  const [busy, setBusy] = useState<boolean>(false);
  const [error, setError] = useState<string>('');

  const invalidatePreview = (): void => {
    setPreview(null);
    setError('');
  };

  const handleKindChange = (e: React.ChangeEvent<HTMLSelectElement>): void => {
    const nextKind: ImportKind = e.target.value === 'mrss' ? 'mrss' : 'quotes';
    setKind(nextKind);
    invalidatePreview();
  };

  const handleFileChange = async (e: React.ChangeEvent<HTMLInputElement>): Promise<void> => {
    const file = e.target.files?.[0];
    if (!file) return;
    if (file.size > MAX_IMPORT_BYTES) {
      setError(t.errFileSize);
      onNotify(t.errFileSize);
      return;
    }
    try {
      const content = await file.text();
      setText(content);
      if (!name.trim()) {
        setName(file.name.replace(/\.[^.]+$/, ''));
      }
      invalidatePreview();
    } catch {
      setError(t.errGeneric);
      onNotify(t.errGeneric);
    }
  };

  const handlePreview = async (): Promise<void> => {
    if (!text.trim()) {
      setError(t.errEmpty);
      return;
    }
    setBusy(true);
    setError('');
    try {
      const res = await api.importAppData({
        name: name.trim(),
        kind,
        text,
        dry_run: true,
        confirm: false,
      });
      const safeMedia = (res.media ?? []).filter((m) => isSafeHttpsUrl(m.url));
      setPreview({
        count: res.count,
        rows: res.rows ?? [],
        media: safeMedia,
      });
      onNotify(`${t.okPreview} ${res.count}`);
    } catch (err: unknown) {
      const msg = err instanceof Error && err.message ? err.message : t.errGeneric;
      setError(msg);
      setPreview(null);
      onNotify(msg);
    } finally {
      setBusy(false);
    }
  };

  const handleConfirm = async (): Promise<void> => {
    if (!preview) return;
    if (!name.trim()) {
      setError(t.errName);
      return;
    }
    setBusy(true);
    setError('');
    try {
      const res = await api.importAppData({
        name: name.trim(),
        kind,
        text,
        dry_run: false,
        confirm: true,
      });
      await onRefresh();
      onNotify(`${t.okSaved} ${res.id ?? name.trim()} (${res.count})`);
      setPreview(null);
    } catch (err: unknown) {
      const msg = err instanceof Error && err.message ? err.message : t.errGeneric;
      setError(msg);
      onNotify(msg);
    } finally {
      setBusy(false);
    }
  };

  const handleReset = (): void => {
    setText('');
    setPreview(null);
    setError('');
    if (fileInputRef.current) {
      fileInputRef.current.value = '';
    }
  };

  const visibleRows = preview ? preview.rows.slice(0, PREVIEW_ROW_LIMIT) : [];

  return (
    <section className="rounded-xl border border-slate-700 bg-slate-900 p-4 text-slate-100 space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h3 className="text-base font-semibold text-white">{t.title}</h3>
        <span className="rounded-full border border-amber-500/40 bg-amber-500/10 px-2.5 py-0.5 text-xs font-medium text-amber-300">
          {t.badge}
        </span>
      </div>
      <p className="text-xs text-slate-400">{t.notice}</p>

      <div className="grid grid-cols-1 gap-3 md:grid-cols-2">
        <label className="block space-y-1 text-xs text-slate-300">
          <span>{t.kindLabel}</span>
          <select
            value={kind}
            onChange={handleKindChange}
            disabled={busy}
            className="w-full rounded-lg border border-slate-700 bg-slate-800 px-3 py-2 text-sm text-slate-100"
          >
            <option value="quotes">{t.quotesOpt}</option>
            <option value="mrss">{t.mrssOpt}</option>
          </select>
        </label>

        <label className="block space-y-1 text-xs text-slate-300">
          <span>{t.nameLabel}</span>
          <input
            type="text"
            value={name}
            onChange={(e) => setName(e.target.value)}
            placeholder={t.namePlaceholder}
            disabled={busy}
            className="w-full rounded-lg border border-slate-700 bg-slate-800 px-3 py-2 text-sm text-slate-100 placeholder-slate-500"
          />
        </label>
      </div>

      <label className="block space-y-1 text-xs text-slate-300">
        <span>{t.fileLabel}</span>
        <input
          ref={fileInputRef}
          type="file"
          accept={kind === 'quotes' ? '.csv,text/csv,.txt' : '.xml,.mrss,application/xml,text/xml'}
          onChange={(e) => void handleFileChange(e)}
          disabled={busy}
          className="block w-full text-xs text-slate-300 file:mr-3 file:rounded-md file:border-0 file:bg-slate-800 file:px-3 file:py-1.5 file:text-xs file:font-medium file:text-slate-100 hover:file:bg-slate-700"
        />
      </label>

      <label className="block space-y-1 text-xs text-slate-300">
        <span>{t.textLabel}</span>
        <textarea
          rows={5}
          value={text}
          onChange={(e) => {
            setText(e.target.value);
            invalidatePreview();
          }}
          disabled={busy}
          className="w-full rounded-lg border border-slate-700 bg-slate-950 p-2.5 font-mono text-xs text-slate-100"
        />
        <span className="block text-[11px] text-slate-400">
          {kind === 'quotes' ? t.csvHint : t.mrssHint}
        </span>
      </label>

      {error && (
        <div role="alert" className="rounded-lg border border-rose-500/40 bg-rose-950/60 px-3 py-2 text-xs text-rose-200">
          {error}
        </div>
      )}

      <div className="flex flex-wrap gap-2">
        <button
          type="button"
          disabled={busy || !text.trim()}
          onClick={() => void handlePreview()}
          className="rounded-lg bg-indigo-600 px-3.5 py-2 text-xs font-semibold text-white hover:bg-indigo-500 disabled:opacity-50"
        >
          {busy ? t.loading : t.previewBtn}
        </button>
        <button
          type="button"
          disabled={busy || !preview || !name.trim()}
          onClick={() => void handleConfirm()}
          className="rounded-lg bg-emerald-600 px-3.5 py-2 text-xs font-semibold text-white hover:bg-emerald-500 disabled:opacity-50"
        >
          {t.confirmBtn}
        </button>
        <button
          type="button"
          disabled={busy}
          onClick={handleReset}
          className="rounded-lg border border-slate-700 bg-slate-800 px-3 py-2 text-xs text-slate-200 hover:bg-slate-700 disabled:opacity-50"
        >
          {t.resetBtn}
        </button>
      </div>

      {preview && (
        <div className="space-y-3 border-t border-slate-800 pt-3">
          <div className="text-xs font-medium text-slate-200">
            {t.rowsHeading} ({preview.count})
          </div>
          {preview.count > PREVIEW_ROW_LIMIT && (
            <p className="text-[11px] text-slate-400">
              {t.truncated} {preview.count}
            </p>
          )}
          <div className="max-h-56 overflow-auto rounded-lg border border-slate-800">
            <table className="w-full text-left text-xs">
              <thead className="bg-slate-800/80 text-slate-300">
                <tr>
                  <th className="px-2.5 py-1.5">{t.colTitle}</th>
                  <th className="px-2.5 py-1.5">{t.colBody}</th>
                  <th className="px-2.5 py-1.5">{t.colDate}</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-slate-800 bg-slate-950/60">
                {visibleRows.map((row, idx) => (
                  <tr key={`${idx}-${row.title}-${row.date}`}>
                    <td className="px-2.5 py-1.5 text-slate-100">{row.title}</td>
                    <td className="max-w-xs truncate px-2.5 py-1.5 font-mono text-slate-300">{row.body}</td>
                    <td className="px-2.5 py-1.5 text-slate-400">{row.date}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>

          {kind === 'mrss' && (
            <div className="space-y-1.5">
              <div className="text-xs font-medium text-slate-200">
                {t.mediaHeading} ({preview.media.length})
              </div>
              {preview.media.length === 0 ? (
                <p className="text-xs text-slate-400">{t.noMedia}</p>
              ) : (
                <div className="max-h-44 overflow-auto rounded-lg border border-slate-800">
                  <table className="w-full text-left text-xs">
                    <thead className="bg-slate-800/80 text-slate-300">
                      <tr>
                        <th className="px-2.5 py-1.5">{t.colTitle}</th>
                        <th className="px-2.5 py-1.5">{t.colUrl}</th>
                        <th className="px-2.5 py-1.5">{t.colMime}</th>
                        <th className="px-2.5 py-1.5">{t.colSec}</th>
                      </tr>
                    </thead>
                    <tbody className="divide-y divide-slate-800 bg-slate-950/60">
                      {preview.media.map((item, idx) => (
                        <tr key={`${idx}-${item.url}`}>
                          <td className="px-2.5 py-1.5 text-slate-100">{item.title}</td>
                          <td className="max-w-xs truncate px-2.5 py-1.5 font-mono text-emerald-300">{item.url}</td>
                          <td className="px-2.5 py-1.5 text-slate-300">{item.mime}</td>
                          <td className="px-2.5 py-1.5 text-slate-400">{item.seconds}</td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
              )}
            </div>
          )}
        </div>
      )}
    </section>
  );
}

export default AppImport;
