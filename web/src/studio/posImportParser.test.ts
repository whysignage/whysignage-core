import { describe, expect, it } from 'vitest';
import type { MenuItem } from '../types';
import {
  MAX_CSV_BYTES,
  MAX_CSV_ROWS,
  buildSafeMenuItemUpdate,
  buildSampleCsv,
  checkStaleItems,
  parsePosCsv,
  parsePriceCents,
  parseStockBoolean,
  validateItemPriceUpdate,
} from './posImportParser';
import type { VenueSnapshot } from './posImportParser';

function makeItem(overrides: Partial<MenuItem> = {}): MenuItem {
  return {
    id: 'item-1',
    venue_id: 'venue-1',
    category_id: 'cat-1',
    workspace_id: 'ws-1',
    sku: 'PIZ-01',
    name: 'Margherita',
    description: 'Classic tomato and mozzarella',
    price_cents: 1000,
    promo_price_cents: 0,
    promo_label: '',
    image_media_id: 'media-1',
    image_url: 'https://cdn.example/margherita.jpg',
    featured: true,
    available: true,
    calories: 780,
    prep_minutes: 12,
    allergens: ['gluten', 'dairy'],
    dietary_tags: ['vegetarian'],
    translations: { it: { name: 'Margherita', description: 'Classica' } },
    sort_order: 1,
    created_at: '2026-01-01T10:00:00Z',
    updated_at: '2026-01-02T10:00:00Z',
    ...overrides,
  };
}

describe('parsePriceCents', () => {
  it('parses fixed cents with comma or dot without float drift', () => {
    expect(parsePriceCents('1,50')).toEqual({ ok: true, cents: 150 });
    expect(parsePriceCents('1.50')).toEqual({ ok: true, cents: 150 });
    expect(parsePriceCents('19.99')).toEqual({ ok: true, cents: 1999 });
    expect(parsePriceCents('12')).toEqual({ ok: true, cents: 1200 });
    expect(parsePriceCents('0,5')).toEqual({ ok: true, cents: 50 });
    expect(parsePriceCents('€ 8,25')).toEqual({ ok: true, cents: 825 });
    expect(parsePriceCents('8.25 EUR')).toEqual({ ok: true, cents: 825 });
  });

  it('rejects negative, zero, non-EUR, empty and malformed prices', () => {
    expect(parsePriceCents('-1,50')).toEqual({ ok: false, code: 'negative_price' });
    expect(parsePriceCents('0')).toEqual({ ok: false, code: 'zero_price' });
    expect(parsePriceCents('0,00')).toEqual({ ok: false, code: 'zero_price' });
    expect(parsePriceCents('$12.50')).toEqual({ ok: false, code: 'currency_not_eur' });
    expect(parsePriceCents('12.50 USD')).toEqual({ ok: false, code: 'currency_not_eur' });
    expect(parsePriceCents('1.234')).toEqual({ ok: false, code: 'malformed' });
    expect(parsePriceCents('abc')).toEqual({ ok: false, code: 'malformed' });
    expect(parsePriceCents('   ')).toEqual({ ok: false, code: 'required_cell' });
  });
});

describe('parseStockBoolean', () => {
  it('supports multilingual stock booleans and rejects invalid values', () => {
    for (const v of ['yes', 'YES', 'si', 'sì', 'sí', 'true', '1', 'disponibile', 'disponible']) {
      expect(parseStockBoolean(v)).toEqual({ ok: true, value: true });
    }
    for (const v of ['no', 'NO', 'false', '0', 'esaurito', 'agotado', 'non disponibile']) {
      expect(parseStockBoolean(v)).toEqual({ ok: true, value: false });
    }
    expect(parseStockBoolean('')).toEqual({ ok: false, code: 'required_cell' });
    expect(parseStockBoolean('maybe')).toEqual({ ok: false, code: 'malformed' });
  });
});

describe('parsePosCsv', () => {
  const items: MenuItem[] = [
    makeItem({ id: 'i1', sku: 'PIZ-01', name: 'Margherita', price_cents: 1000, available: true }),
    makeItem({ id: 'i2', sku: 'DRK-02', name: 'Acqua', price_cents: 250, promo_price_cents: 200, available: false }),
  ];

  it('parses semicolon CSV with escaped quotes and UTF-8 BOM', () => {
    const csv = '\uFEFFsku;nombre;precio;disponible\r\nPIZ-01;"Pizza ""Regina""";11,50;no\r\nDRK-02;Acqua;2,50;sí';
    const res = parsePosCsv(csv, 'EUR', items);
    expect(res.errors).toEqual([]);
    expect(res.delimiter).toBe(';');
    expect(res.changedCount).toBe(2);
    expect(res.diffs[0]).toMatchObject({
      itemId: 'i1',
      csvName: 'Pizza "Regina"',
      currentPriceCents: 1000,
      nextPriceCents: 1150,
      currentAvailable: true,
      nextAvailable: false,
      priceChanged: true,
      availableChanged: true,
    });
  });

  it('parses comma CSV with Italian and English header aliases and quoted comma decimals', () => {
    const csv = 'codice,nome,prezzo,disponibile\npiz-01,"Pizza, grande","10,00",si\nDRK-02,Water,3.00,yes';
    const res = parsePosCsv(csv, 'EUR', items);
    expect(res.errors).toEqual([]);
    expect(res.delimiter).toBe(',');
    expect(res.changedCount).toBe(1);
    expect(res.diffs[0]?.changed).toBe(false);
    expect(res.diffs[1]?.nextPriceCents).toBe(300);
  });

  it('reports unknown SKU, duplicate SKU, negative/zero price, promo conflict, and required cells', () => {
    const csv = [
      'sku;nombre;precio;disponible',
      'UNKNOWN;Ghost;5,00;si',
      'PIZ-01;Dup1;10,50;si',
      'PIZ-01;Dup2;11,00;no',
      'DRK-02;PromoConflict;2,00;si',
      ';MissingSku;-1,00;',
    ].join('\n');
    const res = parsePosCsv(csv, 'EUR', items);
    const codes = res.errors.map((e) => e.code);
    expect(codes).toContain('unknown_sku');
    expect(codes).toContain('duplicate_sku');
    expect(codes).toContain('promo_price_conflict');
    expect(codes).toContain('required_cell');
    expect(codes).toContain('negative_price');
  });

  it('rejects non-EUR venue currency and non-EUR CSV currency column', () => {
    const csv = 'sku;nombre;precio;disponible;currency\nPIZ-01;Margherita;10,00;si;USD';
    const res = parsePosCsv(csv, 'USD', items);
    expect(res.errors.filter((e) => e.code === 'currency_not_eur').length).toBe(2);
  });

  it('enforces 256KB UTF-8 limit, 200-row limit, and malformed quote detection', () => {
    const huge = 'sku;nombre;precio;disponible\n' + '€'.repeat(Math.ceil(MAX_CSV_BYTES / 3) + 10);
    expect(parsePosCsv(huge, 'EUR', items).errors[0]?.code).toBe('file_too_large');

    const manyRows = ['sku;nombre;precio;disponible', ...Array.from({ length: MAX_CSV_ROWS + 1 }, (_, i) => `S${i};N;1,00;si`)].join('\n');
    expect(parsePosCsv(manyRows, 'EUR', items).errors[0]?.code).toBe('too_many_rows');

    const badQuote = 'sku;nombre;precio;disponible\nPIZ-01;"Unclosed;10,00;si';
    expect(parsePosCsv(badQuote, 'EUR', items).errors[0]?.code).toBe('malformed');
  });

  it('round-trips generated sample CSV cleanly', () => {
    const sample = buildSampleCsv(items);
    const res = parsePosCsv(sample, 'EUR', items);
    expect(res.errors).toEqual([]);
    expect(res.diffs.length).toBe(2);
  });
});

describe('safeguards: update payload, quick-edit validation, stale reread', () => {
  it('preserves all non-price/availability fields via full object spread', () => {
    const orig = makeItem({ promo_price_cents: 500, allergens: ['nuts'], featured: true });
    const next = buildSafeMenuItemUpdate(orig, 1250, false);
    expect(next).toEqual({ ...orig, price_cents: 1250, available: false });
    expect(next.allergens).toEqual(['nuts']);
    expect(next.description).toBe(orig.description);
    expect(next.translations).toEqual(orig.translations);
    expect(orig.price_cents).toBe(1000);
  });

  it('validates promo conflict and currency in quick edit safeguard', () => {
    const item = makeItem({ promo_price_cents: 800 });
    expect(validateItemPriceUpdate(item, 800, 'EUR')).toBe('promo_price_conflict');
    expect(validateItemPriceUpdate(item, 750, 'EUR')).toBe('promo_price_conflict');
    expect(validateItemPriceUpdate(item, 850, 'EUR')).toBeNull();
    expect(validateItemPriceUpdate(item, 850, 'GBP')).toBe('currency_not_eur');
  });

  it('aborts on stale updated_at, price drift, deleted item, or workspace mismatch', () => {
    const item = makeItem();
    const snapshot: VenueSnapshot = {
      venueId: 'venue-1',
      workspaceId: 'ws-1',
      venueName: 'Bistro',
      currency: 'EUR',
      itemsById: { [item.id]: item },
    };
    const venue = { id: 'venue-1', workspace_id: 'ws-1', currency: 'EUR' };

    expect(checkStaleItems(snapshot, venue, [item], [item.id]).ok).toBe(true);
    expect(checkStaleItems(snapshot, venue, [{ ...item, updated_at: '2026-01-03T00:00:00Z' }], [item.id])).toEqual({
      ok: false,
      reason: 'items_stale',
      staleIds: [item.id],
    });
    expect(checkStaleItems(snapshot, venue, [], [item.id])).toEqual({
      ok: false,
      reason: 'items_stale',
      staleIds: [item.id],
    });
    expect(checkStaleItems(snapshot, { ...venue, workspace_id: 'ws-2' }, [item], [item.id])).toEqual({
      ok: false,
      reason: 'venue_changed',
      staleIds: [item.id],
    });
    expect(checkStaleItems(snapshot, { ...venue, currency: 'USD' }, [item], [item.id])).toEqual({
      ok: false,
      reason: 'currency_changed',
      staleIds: [item.id],
    });
  });
});
