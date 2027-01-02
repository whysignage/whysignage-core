import { useRef, useCallback, useEffect, useMemo, useState } from 'react';
import type { ChangeEvent } from 'react';
import { api } from '../api';
import type { MenuItem, MenuVenue, MenuVenueDetail } from '../types';
import {
  MAX_CSV_BYTES,
  MAX_CSV_ROWS,
  buildSafeMenuItemUpdate,
  buildSampleCsv,
  checkStaleItems,
  formatCentsEur,
  parsePosCsv,
  parsePriceCents,
  utf8ByteLength,
  validateItemPriceUpdate,
} from './posImportParser';
import type { PosImportError, PosImportErrorCode, VenueSnapshot } from './posImportParser';

type VenueOption = Pick<MenuVenue, 'id' | 'workspace_id' | 'name' | 'currency'>;
type Banner = { tone: 'error' | 'success' | 'info'; text: string };

function toSnapshot(detail: MenuVenueDetail): VenueSnapshot {
  const itemsById: Record<string, MenuItem> = {};
  for (const item of detail.items) itemsById[item.id] = item;
  return {
    venueId: detail.venue.id,
    workspaceId: detail.venue.workspace_id,
    venueName: detail.venue.name,
    currency: detail.venue.currency,
    itemsById,
  };
}

function errorText(code: PosImportErrorCode, it: boolean): string {
  const map: Record<PosImportErrorCode, [string, string]> = {
    file_too_large: ['File superiore a 256 KB', 'File exceeds 256 KB limit'],
    too_many_rows: [`Massimo ${MAX_CSV_ROWS} righe consentite`, `Maximum ${MAX_CSV_ROWS} rows allowed`],
    currency_not_eur: ['Valuta diversa da EUR non supportata', 'Only EUR currency is supported'],
    unknown_sku: ['SKU non trovato nel menu selezionato', 'SKU not found in selected venue'],
    duplicate_sku: ['SKU duplicato', 'Duplicate SKU'],
    negative_price: ['Prezzo negativo non consentito', 'Negative price not allowed'],
    zero_price: ['Prezzo zero non consentito', 'Zero price not allowed'],
    promo_price_conflict: ['Conflitto: prezzo <= prezzo promo attivo', 'Conflict: price <= active promo price'],
    malformed: ['Formato CSV o valore non valido', 'Malformed CSV or invalid value'],
    required_cell: ['Cella obbligatoria mancante', 'Required cell is empty'],
  };
  return it ? map[code][0] : map[code][1];
}

function formatErrorLine(err: PosImportError, it: boolean): string {
  const prefix = err.row > 0 ? `${it ? 'Riga' : 'Row'} ${err.row}` : (it ? 'File' : 'File');
  const ctx = [err.sku ? `SKU ${err.sku}` : '', err.field ? err.field : ''].filter(Boolean).join(' · ');
  return `${prefix}${ctx ? ` (${ctx})` : ''}: ${errorText(err.code, it)}`;
}

export function PosImport({ it }: { it: boolean }) {
  const [venues, setVenues] = useState<VenueOption[]>([]);
  const [selectedVenueId, setSelectedVenueId] = useState('');
  const [snapshot, setSnapshot] = useState<VenueSnapshot | null>(null);
  const [mode, setMode] = useState<'csv' | 'quick'>('csv');
  const [loading, setLoading] = useState(false);
  const [saving, setSaving] = useState(false);
  const [banner, setBanner] = useState<Banner | null>(null);

  const [csvText, setCsvText] = useState('');
  const [fileName, setFileName] = useState('');
  const [fileError, setFileError] = useState<string | null>(null);
  const [csvConfirmed, setCsvConfirmed] = useState(false);

  const [quickQuery, setQuickQuery] = useState('');
  const [quickItemId, setQuickItemId] = useState('');
  const [quickPrice, setQuickPrice] = useState('');
  const [quickAvailable, setQuickAvailable] = useState(true);
  const [quickConfirmed, setQuickConfirmed] = useState(false);

  const requestId = useRef(0);
  const loadVenue = useCallback(async (venueId: string) => {
    const id=++requestId.current;
    if (!venueId) {
      setSnapshot(null);
      return;
    }
    setLoading(true);
    try {
      const detail = await api.getMenuVenue(venueId);
      if(id!==requestId.current || detail.venue.id!==venueId)return;
      setSnapshot(toSnapshot(detail));
      setCsvConfirmed(false);
      setQuickConfirmed(false);
    } catch {
      setBanner({ tone: 'error', text: it ? 'Errore nel caricamento del locale.' : 'Failed to load menu venue.' });
    } finally {
      setLoading(false);
    }
  }, [it]);

  useEffect(() => {
    let active = true;
    setLoading(true);
    api.listMenuVenues()
      .then((list) => {
        if (!active) return;
        const safe = list.map((v) => ({ id: v.id, workspace_id: v.workspace_id, name: v.name, currency: v.currency }));
        setVenues(safe);
        if (safe[0]) setSelectedVenueId(safe[0].id);
      })
      .catch(() => {
        if (active) setBanner({ tone: 'error', text: it ? 'Impossibile caricare i locali.' : 'Unable to load venues.' });
      })
      .finally(() => {
        if (active) setLoading(false);
      });
    return () => { active = false; };
  }, [it]);

  useEffect(() => {
    if (selectedVenueId) void loadVenue(selectedVenueId);
  }, [selectedVenueId, loadVenue]);

  const items = useMemo(
    () => (snapshot ? Object.values(snapshot.itemsById).sort((a, b) => a.sku.localeCompare(b.sku)) : []),
    [snapshot],
  );

  const parseResult = useMemo(
    () => (snapshot && csvText.trim() ? parsePosCsv(csvText, snapshot.currency, items) : null),
    [snapshot, csvText, items],
  );

  const filteredItems = useMemo(() => {
    const q = quickQuery.trim().toLowerCase();
    if (!q) return items;
    return items.filter((item) => item.sku.toLowerCase().includes(q) || item.name.toLowerCase().includes(q));
  }, [items, quickQuery]);

  const selectedQuickItem = snapshot && quickItemId ? snapshot.itemsById[quickItemId] ?? null : null;

  const quickEval = useMemo(() => {
    if (!snapshot || snapshot.venueId!==selectedVenueId || !selectedQuickItem) return null;
    const parsed = parsePriceCents(quickPrice);
    if (!parsed.ok) return { ok: false as const, error: parsed.code };
    const conflict = validateItemPriceUpdate(selectedQuickItem, parsed.cents, snapshot.currency);
    if (conflict) return { ok: false as const, error: conflict };
    const changed = parsed.cents !== selectedQuickItem.price_cents || quickAvailable !== selectedQuickItem.available;
    return { ok: true as const, cents: parsed.cents, changed };
  }, [snapshot, selectedQuickItem, quickPrice, quickAvailable]);

  const selectQuickItem = (item: MenuItem) => {
    const euros = Math.floor(item.price_cents / 100);
    const rem = String(Math.abs(item.price_cents % 100)).padStart(2, '0');
    setQuickItemId(item.id);
    setQuickPrice(`${euros}${it ? ',' : '.'}${rem}`);
    setQuickAvailable(item.available);
    setQuickConfirmed(false);
    setBanner(null);
  };

  const handleFileChange = async (e: ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0];
    setBanner(null);
    setCsvConfirmed(false);
    if (!file) return;
    setFileName(file.name);
    if (file.size > MAX_CSV_BYTES) {
      setCsvText('');
      setFileError(errorText('file_too_large', it));
      return;
    }
    try {
      const buf = await file.arrayBuffer();
      const decoded = new TextDecoder('utf-8', { fatal: true }).decode(buf);
      setFileError(null);
      setCsvText(decoded);
    } catch {
      setCsvText('');
      setFileError(it ? 'Codifica UTF-8 non valida.' : 'Invalid UTF-8 file encoding.');
    }
  };

  const handleDownloadSample = () => {
    const content = buildSampleCsv(items);
    const blob = new Blob([content], { type: 'text/csv;charset=utf-8' });
    const url = URL.createObjectURL(blob);
    const link = document.createElement('a');
    link.href = url;
    link.download = 'pos-import-sample.csv';
    link.click();
    URL.revokeObjectURL(url);
  };

  const handleApplyCsv = async () => {
    if (!snapshot || snapshot.venueId!==selectedVenueId || !parseResult || parseResult.errors.length > 0 || !csvConfirmed) return;
    const toUpdate = parseResult.diffs.filter((d) => d.changed);
    if (toUpdate.length === 0) return;
    setSaving(true);
    setBanner(null);
    let applied = 0;
    try {
      const fresh = await api.getMenuVenue(snapshot.venueId);
      const stale = checkStaleItems(snapshot, fresh.venue, fresh.items, toUpdate.map((d) => d.itemId));
      if (!stale.ok) {
        setSnapshot(toSnapshot(fresh));
        setCsvConfirmed(false);
        setBanner({
          tone: 'error',
          text: it
            ? 'Operazione annullata: i dati del menu sono cambiati dopo il caricamento. Verifica il diff aggiornato.'
            : 'Aborted: menu data changed since load. Review the refreshed diff before confirming.',
        });
        return;
      }
      for (const diff of toUpdate) {
        const current = stale.freshById[diff.itemId];
        if (!current) continue;
        await api.updateMenuItem(current.id, buildSafeMenuItemUpdate(current, diff.nextPriceCents, diff.nextAvailable));
        applied += 1;
      }
      await loadVenue(snapshot.venueId);
      setCsvText('');
      setFileName('');
      setBanner({
        tone: 'success',
        text: it ? `Aggiornati ${applied} articoli (solo prezzo e disponibilità).` : `Updated ${applied} items (price and availability only).`,
      });
    } catch {
      await loadVenue(snapshot.venueId);
      setBanner({
        tone: 'error',
        text: it ? `Errore durante il salvataggio (${applied} aggiornati).` : `Save failed (${applied} updated before error).`,
      });
    } finally {
      setSaving(false);
    }
  };

  const handleSaveQuick = async () => {
    if (!snapshot || snapshot.venueId!==selectedVenueId || !selectedQuickItem || !quickEval?.ok || !quickEval.changed || !quickConfirmed) return;
    setSaving(true);
    setBanner(null);
    try {
      const fresh = await api.getMenuVenue(snapshot.venueId);
      const stale = checkStaleItems(snapshot, fresh.venue, fresh.items, [selectedQuickItem.id]);
      if (!stale.ok) {
        setSnapshot(toSnapshot(fresh));
        setQuickConfirmed(false);
        setBanner({
          tone: 'error',
          text: it ? 'Salvataggio annullato: articolo modificato altrove. Ricaricato.' : 'Aborted: item changed elsewhere. Snapshot reloaded.',
        });
        return;
      }
      const current = stale.freshById[selectedQuickItem.id];
      if (!current) return;
      await api.updateMenuItem(current.id, buildSafeMenuItemUpdate(current, quickEval.cents, quickAvailable));
      await loadVenue(snapshot.venueId);
      setBanner({
        tone: 'success',
        text: it ? `Articolo ${current.sku} aggiornato.` : `Item ${current.sku} updated.`,
      });
    } catch {
      await loadVenue(snapshot.venueId);
      setBanner({ tone: 'error', text: it ? 'Errore durante l’aggiornamento articolo.' : 'Failed to update item.' });
    } finally {
      setSaving(false);
    }
  };

  const bytesUsed = useMemo(() => (csvText ? utf8ByteLength(csvText) : 0), [csvText]);
  const canApplyCsv = Boolean(snapshot && parseResult && !fileError && parseResult.errors.length === 0 && parseResult.changedCount > 0 && csvConfirmed && !saving);

  return (
    <section className="mx-auto max-w-4xl space-y-4 rounded-xl border border-slate-800 bg-slate-950 p-4 text-slate-100 sm:p-6">
      <div className="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
        <div>
          <h2 className="text-lg font-semibold text-slate-50">
            {it ? 'Importazione CSV POS & Modifica Rapida' : 'POS CSV Import & Quick Edit'}
          </h2>
          <p className="mt-1 text-xs text-slate-400">
            {it
              ? 'Interscambio CSV generico assistito per Mister Restaurant e altri POS. Nessun supporto o integrazione nativa verificata del fornitore.'
              : 'User-assisted generic CSV interchange for Mister Restaurant and other POS exports. No verified native provider integration.'}
          </p>
        </div>
        <button
          type="button"
          onClick={handleDownloadSample}
          className="self-start rounded-lg border border-slate-700 bg-slate-900 px-3 py-1.5 text-xs font-medium text-slate-200 hover:bg-slate-800"
        >
          {it ? 'Scarica esempio CSV' : 'Download sample CSV'}
        </button>
      </div>

      <div className="flex flex-col gap-3 rounded-lg border border-slate-800 bg-slate-900/70 p-3 sm:flex-row sm:items-end">
        <label className="flex-1 text-xs text-slate-300">
          <span className="mb-1 block font-medium">{it ? 'Locale menu' : 'Menu venue'}</span>
          <select
            value={selectedVenueId}
            onChange={(e) => { requestId.current++; setSnapshot(null); setCsvText(''); setFileName(''); setCsvConfirmed(false); setQuickConfirmed(false); setSelectedVenueId(e.target.value); setQuickItemId(''); setBanner(null); }}
            disabled={loading || saving}
            className="w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-slate-100"
          >
            {venues.map((v) => (
              <option key={v.id} value={v.id}>{v.name} ({v.currency})</option>
            ))}
          </select>
        </label>
        <div className="flex gap-2">
          <button
            type="button"
            onClick={() => setMode('csv')}
            className={`rounded-lg px-3 py-2 text-xs font-medium ${mode === 'csv' ? 'bg-sky-600 text-white' : 'bg-slate-800 text-slate-300'}`}
          >
            {it ? 'CSV Batch' : 'CSV Import'}
          </button>
          <button
            type="button"
            onClick={() => setMode('quick')}
            className={`rounded-lg px-3 py-2 text-xs font-medium ${mode === 'quick' ? 'bg-sky-600 text-white' : 'bg-slate-800 text-slate-300'}`}
          >
            {it ? 'Modifica rapida' : 'Quick Edit'}
          </button>
        </div>
      </div>

      {banner && (
        <div className={`rounded-lg border px-3 py-2 text-xs ${banner.tone === 'error' ? 'border-rose-700 bg-rose-950/60 text-rose-200' : banner.tone === 'success' ? 'border-emerald-700 bg-emerald-950/60 text-emerald-200' : 'border-slate-700 bg-slate-900 text-slate-200'}`}>
          {banner.text}
        </div>
      )}

      {mode === 'csv' ? (
        <div className="space-y-4">
          <div className="space-y-2 rounded-lg border border-slate-800 bg-slate-900/60 p-3">
            <div className="flex flex-col gap-2 sm:flex-row sm:items-center sm:justify-between">
              <label className="text-xs font-medium text-slate-300">
                {it ? 'File CSV UTF-8 (max 256 KB, 200 righe, ; o ,)' : 'UTF-8 CSV file (max 256 KB, 200 rows, ; or ,)'}
              </label>
              <span className="text-xs text-slate-400">
                {fileName ? `${fileName} · ` : ''}{bytesUsed} / {MAX_CSV_BYTES} B
              </span>
            </div>
            <input
              type="file"
              accept=".csv,text/csv"
              onChange={(e) => { void handleFileChange(e); }}
              className="block w-full text-xs text-slate-300 file:mr-3 file:rounded-md file:border-0 file:bg-slate-800 file:px-3 file:py-1.5 file:text-xs file:text-slate-100 hover:file:bg-slate-700"
            />
            <textarea
              rows={4}
              value={csvText}
              onChange={(e) => { setCsvText(e.target.value); setFileError(null); setCsvConfirmed(false); }}
              placeholder="sku;nombre;precio;disponible"
              className="w-full rounded-lg border border-slate-700 bg-slate-950 p-2 font-mono text-xs text-slate-100 placeholder-slate-600"
            />
            <p className="text-[11px] text-slate-400">
              {it
                ? 'Aggiorna solo prezzo e disponibilità per SKU già esistenti nel locale. Gli altri campi restano invariati.'
                : 'Updates price and availability only for existing SKUs in the selected venue. All other fields are preserved.'}
            </p>
          </div>

          {(fileError || (parseResult && parseResult.errors.length > 0)) && (
            <div className="rounded-lg border border-rose-800 bg-rose-950/40 p-3 text-xs text-rose-200">
              <div className="mb-1 font-semibold">{it ? 'Errori di validazione' : 'Validation errors'}</div>
              <ul className="list-disc space-y-1 pl-4">
                {fileError && <li>{fileError}</li>}
                {parseResult?.errors.slice(0, 20).map((err, idx) => (
                  <li key={`${err.row}-${err.code}-${idx}`}>{formatErrorLine(err, it)}</li>
                ))}
              </ul>
            </div>
          )}

          {parseResult && parseResult.diffs.length > 0 && (
            <div className="space-y-3 rounded-lg border border-slate-800 bg-slate-900/60 p-3">
              <div className="flex flex-wrap gap-3 text-xs text-slate-300">
                <span>{it ? 'Righe valide' : 'Valid rows'}: <strong>{parseResult.diffs.length}</strong></span>
                <span>{it ? 'Modifiche' : 'Changes'}: <strong className="text-sky-400">{parseResult.changedCount}</strong></span>
              </div>
              <div className="max-h-72 overflow-auto rounded border border-slate-800">
                <table className="w-full text-left text-xs">
                  <thead className="bg-slate-900 text-slate-400">
                    <tr>
                      <th className="px-2 py-1.5">SKU</th>
                      <th className="px-2 py-1.5">{it ? 'Articolo' : 'Item'}</th>
                      <th className="px-2 py-1.5">{it ? 'Prezzo' : 'Price'}</th>
                      <th className="px-2 py-1.5">{it ? 'Disponibile' : 'Available'}</th>
                    </tr>
                  </thead>
                  <tbody className="divide-y divide-slate-800">
                    {parseResult.diffs.map((d) => (
                      <tr key={d.itemId} className={d.changed ? 'bg-slate-950/70' : 'opacity-60'}>
                        <td className="px-2 py-1.5 font-mono">{d.sku}</td>
                        <td className="px-2 py-1.5">{d.itemName}</td>
                        <td className="px-2 py-1.5">
                          {d.priceChanged ? (
                            <span><span className="text-slate-400 line-through">{formatCentsEur(d.currentPriceCents, it)}</span> → <span className="font-medium text-amber-300">{formatCentsEur(d.nextPriceCents, it)}</span></span>
                          ) : formatCentsEur(d.currentPriceCents, it)}
                        </td>
                        <td className="px-2 py-1.5">
                          {d.availableChanged ? (
                            <span>{d.currentAvailable ? (it ? 'Sì' : 'Yes') : 'No'} → <span className="font-medium text-emerald-300">{d.nextAvailable ? (it ? 'Sì' : 'Yes') : 'No'}</span></span>
                          ) : (d.currentAvailable ? (it ? 'Sì' : 'Yes') : 'No')}
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
              <label className="flex items-start gap-2 text-xs text-slate-200">
                <input
                  type="checkbox"
                  checked={csvConfirmed}
                  onChange={(e) => setCsvConfirmed(e.target.checked)}
                  disabled={parseResult.errors.length > 0 || parseResult.changedCount === 0}
                  className="mt-0.5 rounded border-slate-600 bg-slate-950"
                />
                <span>
                  {it
                    ? `Confermo di aggiornare prezzo e disponibilità per ${parseResult.changedCount} articoli verificati (annulla in caso di dati obsoleti).`
                    : `I confirm updating price and availability for ${parseResult.changedCount} matched items (aborts on stale reread).`}
                </span>
              </label>
              <button
                type="button"
                disabled={!canApplyCsv}
                onClick={() => { void handleApplyCsv(); }}
                className="w-full rounded-lg bg-sky-600 px-4 py-2 text-sm font-medium text-white disabled:opacity-40 sm:w-auto"
              >
                {saving ? (it ? 'Salvataggio...' : 'Saving...') : (it ? 'Applica modifiche CSV' : 'Apply CSV changes')}
              </button>
            </div>
          )}
        </div>
      ) : (
        <div className="space-y-3 rounded-lg border border-slate-800 bg-slate-900/60 p-3">
          <input
            type="search"
            value={quickQuery}
            onChange={(e) => setQuickQuery(e.target.value)}
            placeholder={it ? 'Cerca per SKU o nome...' : 'Filter by SKU or name...'}
            className="w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-slate-100"
          />
          <div className="grid max-h-48 grid-cols-1 gap-1.5 overflow-auto sm:grid-cols-2">
            {filteredItems.map((item) => (
              <button
                key={item.id}
                type="button"
                onClick={() => selectQuickItem(item)}
                className={`flex items-center justify-between rounded-lg border px-3 py-2 text-left text-xs ${quickItemId === item.id ? 'border-sky-500 bg-sky-950/40' : 'border-slate-800 bg-slate-950/70 hover:border-slate-700'}`}
              >
                <span className="truncate"><strong className="font-mono">{item.sku}</strong> · {item.name}</span>
                <span className="ml-2 shrink-0 text-slate-300">{formatCentsEur(item.price_cents, it)}</span>
              </button>
            ))}
          </div>

          {selectedQuickItem && (
            <div className="space-y-3 rounded-lg border border-slate-800 bg-slate-950 p-3">
              <div className="flex items-center justify-between text-xs">
                <span className="font-medium text-slate-100">{selectedQuickItem.sku} — {selectedQuickItem.name}</span>
                {selectedQuickItem.promo_price_cents > 0 && (
                  <span className="text-amber-300">Promo: {formatCentsEur(selectedQuickItem.promo_price_cents, it)}</span>
                )}
              </div>
              <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                <label className="text-xs text-slate-300">
                  <span className="mb-1 block">{it ? 'Prezzo EUR (es. 1,50)' : 'Price EUR (e.g. 1.50)'}</span>
                  <input
                    type="text"
                    inputMode="decimal"
                    value={quickPrice}
                    onChange={(e) => { setQuickPrice(e.target.value); setQuickConfirmed(false); }}
                    className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 text-sm text-slate-100"
                  />
                </label>
                <label className="flex items-center gap-2 self-end rounded-lg border border-slate-800 bg-slate-900 px-3 py-2 text-xs text-slate-200">
                  <input
                    type="checkbox"
                    checked={quickAvailable}
                    onChange={(e) => { setQuickAvailable(e.target.checked); setQuickConfirmed(false); }}
                  />
                  <span>{quickAvailable ? (it ? 'Disponibile' : 'Available') : (it ? 'Non disponibile' : 'Unavailable')}</span>
                </label>
              </div>
              {quickEval && !quickEval.ok && (
                <p className="text-xs text-rose-300">{errorText(quickEval.error, it)}</p>
              )}
              {quickEval?.ok && quickEval.changed && (
                <div className="space-y-2 rounded border border-slate-800 bg-slate-900/70 p-2 text-xs">
                  <div>
                    {it ? 'Diff:' : 'Diff:'} {formatCentsEur(selectedQuickItem.price_cents, it)} → <strong>{formatCentsEur(quickEval.cents, it)}</strong> · {selectedQuickItem.available ? (it ? 'Sì' : 'Yes') : 'No'} → <strong>{quickAvailable ? (it ? 'Sì' : 'Yes') : 'No'}</strong>
                  </div>
                  <label className="flex items-center gap-2 text-slate-200">
                    <input type="checkbox" checked={quickConfirmed} onChange={(e) => setQuickConfirmed(e.target.checked)} />
                    <span>{it ? 'Confermo aggiornamento singolo articolo' : 'Confirm single item update'}</span>
                  </label>
                  <button
                    type="button"
                    disabled={!quickConfirmed || saving}
                    onClick={() => { void handleSaveQuick(); }}
                    className="w-full rounded-lg bg-sky-600 px-4 py-2 text-xs font-medium text-white disabled:opacity-40 sm:w-auto"
                  >
                    {saving ? (it ? 'Salvataggio...' : 'Saving...') : (it ? 'Salva modifica' : 'Save update')}
                  </button>
                </div>
              )}
            </div>
          )}
        </div>
      )}
    </section>
  );
}
