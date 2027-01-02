import type { MenuItem, MenuVenue } from '../types';

export const MAX_CSV_BYTES = 256 * 1024;
export const MAX_CSV_ROWS = 200;

export type PosImportErrorCode =
  | 'file_too_large'
  | 'too_many_rows'
  | 'currency_not_eur'
  | 'unknown_sku'
  | 'duplicate_sku'
  | 'negative_price'
  | 'zero_price'
  | 'promo_price_conflict'
  | 'malformed'
  | 'required_cell';

export interface PosImportError {
  row: number;
  code: PosImportErrorCode;
  sku?: string;
  field?: string;
  detail?: string;
}

export interface PosImportDiff {
  row: number;
  itemId: string;
  sku: string;
  itemName: string;
  csvName: string;
  currentPriceCents: number;
  nextPriceCents: number;
  promoPriceCents: number;
  currentAvailable: boolean;
  nextAvailable: boolean;
  priceChanged: boolean;
  availableChanged: boolean;
  changed: boolean;
}

export interface PosImportParseResult {
  delimiter: ',' | ';' | null;
  totalRows: number;
  diffs: PosImportDiff[];
  changedCount: number;
  errors: PosImportError[];
}

export interface VenueSnapshot {
  venueId: string;
  workspaceId: string;
  venueName: string;
  currency: string;
  itemsById: Readonly<Record<string, MenuItem>>;
}

export type StaleReason = 'venue_changed' | 'currency_changed' | 'items_stale';

export type StaleCheckResult =
  | { ok: true; freshById: Readonly<Record<string, MenuItem>> }
  | { ok: false; reason: StaleReason; staleIds: string[] };

const HEADER_ALIASES: Readonly<Record<string, 'sku' | 'name' | 'price' | 'available' | 'currency'>> = {
  sku: 'sku',
  code: 'sku',
  codice: 'sku',
  codigo: 'sku',
  item_sku: 'sku',
  cod: 'sku',
  plu: 'sku',
  nombre: 'name',
  name: 'name',
  nome: 'name',
  prodotto: 'name',
  producto: 'name',
  product: 'name',
  articolo: 'name',
  articulo: 'name',
  item: 'name',
  title: 'name',
  titolo: 'name',
  precio: 'price',
  prezzo: 'price',
  price: 'price',
  price_eur: 'price',
  pvp: 'price',
  importo: 'price',
  importe: 'price',
  disponible: 'available',
  disponibile: 'available',
  available: 'available',
  in_stock: 'available',
  stock: 'available',
  disponibilita: 'available',
  disponibilidad: 'available',
  active: 'available',
  attivo: 'available',
  activo: 'available',
  enabled: 'available',
  currency: 'currency',
  valuta: 'currency',
  moneda: 'currency',
  divisa: 'currency',
};

const TRUE_STOCK = new Set([
  '1', 'true', 'yes', 'y', 'si', 's', 'on',
  'available', 'disponibile', 'disponible', 'in stock', 'in_stock', 'active', 'attivo', 'activo',
]);

const FALSE_STOCK = new Set([
  '0', 'false', 'no', 'n', 'off',
  'unavailable', 'non disponibile', 'no disponible', 'out of stock', 'out_of_stock',
  'esaurito', 'agotado', 'inactive', 'inattivo', 'inactivo',
]);

const NON_EUR_RE = /[$£¥₹₽₩]|(?:\b(?:USD|GBP|CHF|JPY|CAD|AUD|MXN|ARS|BRL|PLN|SEK|NOK|DKK|CZK|CNY)\b)/i;

function foldText(raw: string): string {
  return raw.trim().toLowerCase().normalize('NFD').replace(/[\u0300-\u036f]/g, '');
}

export function normalizeSku(sku: string): string {
  return sku.trim().toUpperCase();
}

export function utf8ByteLength(text: string): number {
  return new TextEncoder().encode(text).length;
}

export function formatCentsEur(cents: number, it: boolean): string {
  const sign = cents < 0 ? '-' : '';
  const abs = Math.abs(Math.trunc(cents));
  const euros = Math.floor(abs / 100);
  const rem = String(abs % 100).padStart(2, '0');
  return `${sign}${euros}${it ? ',' : '.'}${rem} €`;
}

export function parsePriceCents(
  raw: string,
): { ok: true; cents: number } | { ok: false; code: 'required_cell' | 'currency_not_eur' | 'negative_price' | 'zero_price' | 'malformed' } {
  const trimmed = raw.trim();
  if (!trimmed) return { ok: false, code: 'required_cell' };
  if (NON_EUR_RE.test(trimmed)) return { ok: false, code: 'currency_not_eur' };
  const cleaned = trimmed.replace(/^(?:€|EUR)\s*/i, '').replace(/\s*(?:€|EUR)$/i, '').trim();
  if (!cleaned) return { ok: false, code: 'malformed' };
  const negative = cleaned.startsWith('-');
  const unsigned = negative ? cleaned.slice(1) : cleaned.startsWith('+') ? cleaned.slice(1) : cleaned;
  const match = /^(\d+)(?:[.,](\d{1,2}))?$/.exec(unsigned);
  if (!match) return { ok: false, code: 'malformed' };
  const euros = Number.parseInt(match[1] ?? '0', 10);
  const frac = match[2] === undefined ? 0 : Number.parseInt(match[2].padEnd(2, '0'), 10);
  const cents = euros * 100 + frac;
  if (!Number.isSafeInteger(cents) || cents > 100_000_000) return { ok: false, code: 'malformed' };
  if (cents === 0) return { ok: false, code: 'zero_price' };
  if (negative) return { ok: false, code: 'negative_price' };
  return { ok: true, cents };
}

export function parseStockBoolean(
  raw: string,
): { ok: true; value: boolean } | { ok: false; code: 'required_cell' | 'malformed' } {
  const norm = foldText(raw).replace(/\s+/g, ' ');
  if (!norm) return { ok: false, code: 'required_cell' };
  if (TRUE_STOCK.has(norm)) return { ok: true, value: true };
  if (FALSE_STOCK.has(norm)) return { ok: true, value: false };
  return { ok: false, code: 'malformed' };
}

export function validateItemPriceUpdate(
  item: Pick<MenuItem, 'promo_price_cents'>,
  priceCents: number,
  venueCurrency: string,
): PosImportErrorCode | null {
  if (venueCurrency.trim().toUpperCase() !== 'EUR') return 'currency_not_eur';
  if (!Number.isSafeInteger(priceCents)) return 'malformed';
  if (priceCents < 0) return 'negative_price';
  if (priceCents === 0) return 'zero_price';
  if (item.promo_price_cents > 0 && priceCents <= item.promo_price_cents) return 'promo_price_conflict';
  return null;
}

interface ParsedCsvRow {
  line: number;
  cells: string[];
}

function detectDelimiter(text: string): ',' | ';' | null {
  let inQuotes = false;
  let commas = 0;
  let semis = 0;
  for (let i = 0; i < text.length; i += 1) {
    const ch = text[i];
    if (ch === '"') {
      if (inQuotes && text[i + 1] === '"') {
        i += 1;
      } else {
        inQuotes = !inQuotes;
      }
    } else if (!inQuotes) {
      if (ch === '\r' || ch === '\n') {
        if (commas > 0 || semis > 0) break;
      } else if (ch === ';') {
        semis += 1;
      } else if (ch === ',') {
        commas += 1;
      }
    }
  }
  if (commas === 0 && semis === 0) return null;
  return semis >= commas ? ';' : ',';
}

export function parseCsvRows(
  rawText: string,
): { ok: true; delimiter: ',' | ';'; rows: ParsedCsvRow[] } | { ok: false; errors: PosImportError[] } {
  if (utf8ByteLength(rawText) > MAX_CSV_BYTES) {
    return { ok: false, errors: [{ row: 0, code: 'file_too_large' }] };
  }
  const text = rawText.startsWith('\uFEFF') ? rawText.slice(1) : rawText;
  if (!text.trim()) return { ok: false, errors: [{ row: 0, code: 'malformed', detail: 'empty' }] };
  const delimiter = detectDelimiter(text);
  if (!delimiter) return { ok: false, errors: [{ row: 1, code: 'malformed', detail: 'delimiter' }] };

  const rows: ParsedCsvRow[] = [];
  const errors: PosImportError[] = [];
  let cells: string[] = [];
  let field = '';
  let inQuotes = false;
  let atStart = true;
  let closedQuote = false;
  let rowLine = 1;
  let line = 1;
  let rowHadQuotes = false;

  const flushRow = () => {
    cells.push(field);
    if (!(cells.length === 1 && cells[0] === '' && !rowHadQuotes)) {
      rows.push({ line: rowLine, cells });
    }
    cells = [];
    field = '';
    atStart = true;
    closedQuote = false;
    rowHadQuotes = false;
  };

  for (let i = 0; i < text.length; i += 1) {
    const ch = text[i] ?? '';
    if (inQuotes) {
      if (ch === '"') {
        if (text[i + 1] === '"') {
          field += '"';
          i += 1;
        } else {
          inQuotes = false;
          closedQuote = true;
        }
      } else {
        if (ch === '\n') line += 1;
        field += ch;
      }
      continue;
    }
    if (closedQuote) {
      if (ch === delimiter) {
        cells.push(field);
        field = '';
        atStart = true;
        closedQuote = false;
      } else if (ch === '\r' || ch === '\n') {
        if (ch === '\r' && text[i + 1] === '\n') i += 1;
        flushRow();
        line += 1;
        rowLine = line;
      } else {
        errors.push({ row: rowLine, code: 'malformed', detail: 'quote_trailing' });
        return { ok: false, errors };
      }
      continue;
    }
    if (ch === '"') {
      if (!atStart) {
        errors.push({ row: rowLine, code: 'malformed', detail: 'quote_mid_field' });
        return { ok: false, errors };
      }
      inQuotes = true;
      atStart = false;
      rowHadQuotes = true;
    } else if (ch === delimiter) {
      cells.push(field);
      field = '';
      atStart = true;
    } else if (ch === '\r' || ch === '\n') {
      if (ch === '\r' && text[i + 1] === '\n') i += 1;
      flushRow();
      line += 1;
      rowLine = line;
    } else {
      field += ch;
      atStart = false;
    }
  }

  if (inQuotes) {
    return { ok: false, errors: [{ row: rowLine, code: 'malformed', detail: 'unclosed_quote' }] };
  }
  if (cells.length > 0 || field.length > 0 || rowHadQuotes) flushRow();
  return { ok: true, delimiter, rows };
}

export function parsePosCsv(
  csvText: string,
  venueCurrency: string,
  existingItems: readonly MenuItem[],
): PosImportParseResult {
  const errors: PosImportError[] = [];
  const venueIsEur = venueCurrency.trim().toUpperCase() === 'EUR';
  if (!venueIsEur) {
    errors.push({ row: 0, code: 'currency_not_eur', detail: venueCurrency });
  }

  const csv = parseCsvRows(csvText);
  if (!csv.ok) {
    return { delimiter: null, totalRows: 0, diffs: [], changedCount: 0, errors: [...errors, ...csv.errors] };
  }

  const headerRow = csv.rows[0];
  if (!headerRow) {
    return { delimiter: csv.delimiter, totalRows: 0, diffs: [], changedCount: 0, errors: [...errors, { row: 1, code: 'malformed', detail: 'header' }] };
  }

  const colIndex: Partial<Record<'sku' | 'name' | 'price' | 'available' | 'currency', number>> = {};
  for (let i = 0; i < headerRow.cells.length; i += 1) {
    const key = foldText(headerRow.cells[i] ?? '').replace(/[\s-]+/g, '_');
    const canonical = HEADER_ALIASES[key];
    if (!canonical) continue;
    if (colIndex[canonical] !== undefined) {
      errors.push({ row: headerRow.line, code: 'malformed', field: canonical, detail: 'duplicate_header' });
    } else {
      colIndex[canonical] = i;
    }
  }

  const dataRows = csv.rows.slice(1);
  if (colIndex.sku === undefined || colIndex.price === undefined || colIndex.available === undefined) {
    errors.push({ row: headerRow.line, code: 'malformed', detail: 'missing_headers' });
    return { delimiter: csv.delimiter, totalRows: dataRows.length, diffs: [], changedCount: 0, errors };
  }
  if (dataRows.length === 0) {
    errors.push({ row: headerRow.line, code: 'malformed', detail: 'no_rows' });
    return { delimiter: csv.delimiter, totalRows: 0, diffs: [], changedCount: 0, errors };
  }
  if (dataRows.length > MAX_CSV_ROWS) {
    errors.push({ row: 0, code: 'too_many_rows', detail: String(dataRows.length) });
    return { delimiter: csv.delimiter, totalRows: dataRows.length, diffs: [], changedCount: 0, errors };
  }

  const skuMap = new Map<string, MenuItem>();
  const ambiguousVenueSkus = new Set<string>();
  for (const item of existingItems) {
    const key = normalizeSku(item.sku);
    if (!key) continue;
    if (skuMap.has(key)) ambiguousVenueSkus.add(key);
    else skuMap.set(key, item);
  }

  const seenSkus = new Set<string>();
  const diffs: PosImportDiff[] = [];

  for (const r of dataRows) {
    if (r.cells.length !== headerRow.cells.length) {
      errors.push({ row: r.line, code: 'malformed', detail: 'column_count' });
      continue;
    }
    const skuRaw = (r.cells[colIndex.sku] ?? '').trim();
    const priceRaw = r.cells[colIndex.price] ?? '';
    const availRaw = r.cells[colIndex.available] ?? '';
    const nameRaw = colIndex.name !== undefined ? (r.cells[colIndex.name] ?? '').trim() : '';
    const currRaw = colIndex.currency !== undefined ? (r.cells[colIndex.currency] ?? '').trim() : '';
    const rowErrStart = errors.length;

    if (!skuRaw) errors.push({ row: r.line, code: 'required_cell', field: 'sku' });
    if (currRaw && currRaw.toUpperCase() !== 'EUR') {
      errors.push({ row: r.line, code: 'currency_not_eur', sku: skuRaw || undefined, field: 'currency', detail: currRaw });
    }

    const priceRes = parsePriceCents(priceRaw);
    if (!priceRes.ok) {
      errors.push({ row: r.line, code: priceRes.code, sku: skuRaw || undefined, field: 'price' });
    }
    const availRes = parseStockBoolean(availRaw);
    if (!availRes.ok) {
      errors.push({ row: r.line, code: availRes.code, sku: skuRaw || undefined, field: 'available' });
    }

    let matched: MenuItem | undefined;
    if (skuRaw) {
      const key = normalizeSku(skuRaw);
      if (seenSkus.has(key) || ambiguousVenueSkus.has(key)) {
        errors.push({ row: r.line, code: 'duplicate_sku', sku: skuRaw });
      } else {
        seenSkus.add(key);
        matched = skuMap.get(key);
        if (!matched) errors.push({ row: r.line, code: 'unknown_sku', sku: skuRaw });
      }
    }

    if (matched && priceRes.ok) {
      const conflict = validateItemPriceUpdate(matched, priceRes.cents, 'EUR');
      if (conflict) errors.push({ row: r.line, code: conflict, sku: matched.sku, field: 'price' });
    }

    if (errors.length === rowErrStart && matched && priceRes.ok && availRes.ok) {
      const priceChanged = matched.price_cents !== priceRes.cents;
      const availableChanged = matched.available !== availRes.value;
      diffs.push({
        row: r.line,
        itemId: matched.id,
        sku: matched.sku,
        itemName: matched.name,
        csvName: nameRaw,
        currentPriceCents: matched.price_cents,
        nextPriceCents: priceRes.cents,
        promoPriceCents: matched.promo_price_cents,
        currentAvailable: matched.available,
        nextAvailable: availRes.value,
        priceChanged,
        availableChanged,
        changed: priceChanged || availableChanged,
      });
    }
  }

  return {
    delimiter: csv.delimiter,
    totalRows: dataRows.length,
    diffs,
    changedCount: diffs.filter((d) => d.changed).length,
    errors,
  };
}

export function buildSafeMenuItemUpdate(current: MenuItem, priceCents: number, available: boolean): MenuItem {
  return { ...current, price_cents: priceCents, available };
}

export function checkStaleItems(
  snapshot: VenueSnapshot,
  freshVenue: Pick<MenuVenue, 'id' | 'workspace_id' | 'currency'>,
  freshItems: readonly MenuItem[],
  targetIds: readonly string[],
): StaleCheckResult {
  if (freshVenue.id !== snapshot.venueId || freshVenue.workspace_id !== snapshot.workspaceId) {
    return { ok: false, reason: 'venue_changed', staleIds: [...targetIds] };
  }
  if (
    freshVenue.currency.trim().toUpperCase() !== 'EUR' ||
    freshVenue.currency.trim().toUpperCase() !== snapshot.currency.trim().toUpperCase()
  ) {
    return { ok: false, reason: 'currency_changed', staleIds: [...targetIds] };
  }
  const freshById: Record<string, MenuItem> = {};
  for (const item of freshItems) freshById[item.id] = item;

  const staleIds: string[] = [];
  for (const id of targetIds) {
    const prev = snapshot.itemsById[id];
    const curr = freshById[id];
    if (
      !prev ||
      !curr ||
      curr.workspace_id !== snapshot.workspaceId ||
      curr.venue_id !== snapshot.venueId ||
      curr.updated_at !== prev.updated_at ||
      curr.price_cents !== prev.price_cents ||
      curr.available !== prev.available ||
      curr.promo_price_cents !== prev.promo_price_cents ||
      curr.sku !== prev.sku
    ) {
      staleIds.push(id);
    }
  }
  if (staleIds.length > 0) return { ok: false, reason: 'items_stale', staleIds };
  return { ok: true, freshById };
}

function escapeCsvCell(value: string): string {
  return /[;,"\r\n]/.test(value) ? `"${value.replace(/"/g, '""')}"` : value;
}

export function buildSampleCsv(items: readonly MenuItem[]): string {
  const rows = ['sku;nombre;precio;disponible'];
  const usable = items.filter((item) => item.sku.trim().length > 0).slice(0, 3);
  if (usable.length === 0) {
    rows.push('SKU-001;Pizza Margherita;10,50;si', 'SKU-002;Acqua Naturale;2,50;no');
    return rows.join('\n');
  }
  for (const item of usable) {
    const safeCents = item.price_cents > item.promo_price_cents && item.price_cents > 0
      ? item.price_cents
      : Math.max(100, item.promo_price_cents + 100);
    const euros = Math.floor(safeCents / 100);
    const rem = String(safeCents % 100).padStart(2, '0');
    rows.push([
      escapeCsvCell(item.sku),
      escapeCsvCell(item.name),
      `${euros},${rem}`,
      item.available ? 'si' : 'no',
    ].join(';'));
  }
  return rows.join('\n');
}
