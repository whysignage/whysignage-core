import { describe, expect, it } from 'vitest';
import {
  DEFAULT_CONTENT,
  DEFAULT_THEME,
  MAX_WOFF2_BYTES,
  appendDraftSnapshot,
  buildFixedPosterTemplatePayload,
  checkPosterOverflow,
  contrastRatio,
  draftStorageKey,
  exportThemeManifest,
  extractPaletteFromRgba,
  isTemplatesStale,
  parseDraftStore,
  parseThemeManifestJson,
  pickReadableText,
  resolveEffectiveTheme,
  serializeDraftStore,
  validateWoff2Font,
} from './brandStudioLogic';
import type { TextMeasurer } from './brandStudioLogic';

const mockMeasure: TextMeasurer = (text, font) => {
  const px = Number.parseInt(font.match(/(\d+)px/)?.[1] ?? '16', 10);
  return text.length * px * 0.58;
};

describe('WCAG contrast and logo palette extraction', () => {
  it('picks high-contrast fallback text when preferred fails AA', () => {
    expect(contrastRatio('#000000', '#ffffff')).toBeCloseTo(21, 1);
    expect(pickReadableText('#0b1220', '#111827', 4.5)).toBe('#f8fafc');
    expect(pickReadableText('#f8fafc', '#e2e8f0', 4.5)).toBe('#0f172a');
    expect(pickReadableText('#0b1220', '#f8fafc', 4.5)).toBe('#f8fafc');
  });

  it('extracts saturated primary and accent colors with WCAG contrast', () => {
    const w = 10;
    const h = 10;
    const rgba = new Uint8ClampedArray(w * h * 4);
    for (let i = 0; i < w * h; i++) {
      const o = i * 4;
      if (i < 60) { rgba[o] = 220; rgba[o + 1] = 38; rgba[o + 2] = 38; rgba[o + 3] = 255; }
      else if (i < 90) { rgba[o] = 16; rgba[o + 1] = 185; rgba[o + 2] = 129; rgba[o + 3] = 255; }
      else { rgba[o] = 0; rgba[o + 1] = 0; rgba[o + 2] = 0; rgba[o + 3] = 0; }
    }
    const palette = extractPaletteFromRgba(rgba, w, h);
    expect(contrastRatio(palette.bg, palette.text)).toBeGreaterThanOrEqual(7);
    expect(contrastRatio(palette.bg, palette.primary)).toBeGreaterThanOrEqual(4.5);
    expect(contrastRatio(palette.surface, palette.accent)).toBeGreaterThanOrEqual(4.5);
    expect(contrastRatio(palette.surface, palette.muted)).toBeGreaterThanOrEqual(4.5);
  });

  it('falls back cleanly on transparent or monochrome images', () => {
    const empty = new Uint8ClampedArray(16 * 4);
    expect(extractPaletteFromRgba(empty, 4, 4)).toEqual(DEFAULT_THEME);
  });
});

describe('hierarchical theme resolution and font validation', () => {
  it('merges site override and enforces contrast fallback and font sanitization', () => {
    const resolved = resolveEffectiveTheme(
      DEFAULT_THEME,
      { lobby: { bg: '#ffffff', text: '#f1f5f9', primary: '#1d4ed8', fontFamily: 'Inter;url(bad)' } },
      'lobby',
    );
    expect(resolved.bg).toBe('#ffffff');
    expect(resolved.primary).toBe('#1d4ed8');
    expect(resolved.text).toBe('#0f172a');
    expect(contrastRatio(resolved.bg, resolved.text)).toBeGreaterThanOrEqual(4.5);
    expect(resolved.fontFamily).not.toContain(';');
  });

  it('validates WOFF2 magic header and 1MB size ceiling', () => {
    const valid = new Uint8Array([0x77, 0x4f, 0x46, 0x32, 0x00, 0x01]);
    expect(validateWoff2Font('Brand-Sans.woff2', valid)).toEqual({ ok: true, family: 'Brand-Sans' });
    expect(validateWoff2Font('bad.woff2', new Uint8Array([0x00, 0x01, 0x02, 0x03]))).toEqual({ ok: false, code: 'magic' });
    const tooBig = new Uint8Array(MAX_WOFF2_BYTES + 1);
    tooBig.set([0x77, 0x4f, 0x46, 0x32]);
    expect(validateWoff2Font('huge.woff2', tooBig)).toEqual({ ok: false, code: 'size' });
  });
});

describe('poster text overflow checks', () => {
  it('passes default offer menu in both landscape and portrait', () => {
    expect(checkPosterOverflow(DEFAULT_CONTENT, DEFAULT_THEME, 'landscape', mockMeasure).ok).toBe(true);
    expect(checkPosterOverflow(DEFAULT_CONTENT, DEFAULT_THEME, 'portrait', mockMeasure).ok).toBe(true);
  });

  it('detects title, price, badge, item count, and footer overflow', () => {
    const bad = {
      ...DEFAULT_CONTENT,
      badge: 'SUPER ULTRA MEGA DISCOUNT PROMOTION BANNER TEXT THAT OVERFLOWS',
      title: 'An Extremely Long Promotional Title Spanning Far More Than Two Allowed Lines On Screen Today',
      price: '€999,999,999.99',
      itemsText: 'A|1\nB|2\nC|3\nD|4\nE|5\nF|6',
      footer: 'X'.repeat(160),
    };
    const res = checkPosterOverflow(bad, DEFAULT_THEME, 'landscape', mockMeasure);
    expect(res.ok).toBe(false);
    const slots = new Set(res.issues.map((i) => i.slot));
    expect(slots.has('badge')).toBe(true);
    expect(slots.has('title')).toBe(true);
    expect(slots.has('price')).toBe(true);
    expect(slots.has('items')).toBe(true);
    expect(slots.has('footer')).toBe(true);
  });

  it('ignores hidden badge and price when toggled off', () => {
    const hidden = { ...DEFAULT_CONTENT, showBadge: false, badge: 'X'.repeat(80), showPrice: false, price: '9'.repeat(40) };
    expect(checkPosterOverflow(hidden, DEFAULT_THEME, 'landscape', mockMeasure).ok).toBe(true);
  });
});

describe('portable theme JSON, local drafts, stale guard, and template payload', () => {
  it('round-trips valid ThemeManifest JSON and rejects malformed inputs', () => {
    const raw = exportThemeManifest('ws-1', DEFAULT_THEME, { flagship: { primary: '#22c55e' } }, '2027-01-01T00:00:00Z');
    const parsed = parseThemeManifestJson(raw);
    expect(parsed.ok).toBe(true);
    if (parsed.ok) {
      expect(parsed.manifest.workspace).toBe('ws-1');
      expect(parsed.manifest.siteOverrides.flagship?.primary).toBe('#22c55e');
    }
    expect(parseThemeManifestJson('{bad').ok).toBe(false);
    expect(parseThemeManifestJson(JSON.stringify({ schemaVersion: 2 })).ok).toBe(false);
    expect(parseThemeManifestJson(JSON.stringify({ schemaVersion: 1, kind: 'whysignage.theme.manifest', base: { ...DEFAULT_THEME, bg: 'red' } })).ok).toBe(false);
  });

  it('isolates versioned drafts per workspace and retains bounded history', () => {
    expect(draftStorageKey('ws/alpha')).toContain('ws%2Falpha');
    let store = parseDraftStore(null, 'ws-a');
    for (let i = 0; i < 4; i++) {
      store = appendDraftSnapshot(store, { orientation: 'landscape', activeSite: '', templateName: `T${i}`, content: DEFAULT_CONTENT, base: DEFAULT_THEME, siteOverrides: {} }, '2027-01-01T00:00:00Z', 3);
    }
    expect(store.snapshots).toHaveLength(3);
    expect(store.snapshots[0]?.version).toBe(4);
    const serialized = serializeDraftStore(store);
    expect(parseDraftStore(serialized, 'ws-a').snapshots).toHaveLength(3);
    expect(parseDraftStore(serialized, 'ws-b').snapshots).toHaveLength(0);
  });

  it('detects stale remote templates scoped to workspace', () => {
    const local = [{ id: 't1', updated_at: '2027-01-01T10:00:00Z', workspace_id: 'ws-1' }];
    const same = [{ id: 't1', updated_at: '2027-01-01T10:00:00Z', workspace_id: 'ws-1' }, { id: 'other', updated_at: '2027-01-02T00:00:00Z', workspace_id: 'ws-2' }];
    const changed = [{ id: 't1', updated_at: '2027-01-01T11:00:00Z', workspace_id: 'ws-1' }];
    expect(isTemplatesStale(local, same, 'ws-1')).toBe(false);
    expect(isTemplatesStale(local, changed, 'ws-1')).toBe(true);
  });

  it('builds exact normalized full-screen fixed image template payload', () => {
    const payload = buildFixedPosterTemplatePayload(' Summer Menu ', 'portrait', 'asset-99', 'zone-1', 'item-1');
    expect(payload.name).toBe('Summer Menu');
    expect(payload.width).toBe(1080);
    expect(payload.height).toBe(1920);
    const z = payload.zones?.[0];
    expect(z).toEqual({
      id: 'zone-1',
      name: 'Poster',
      x: 0,
      y: 0,
      w: 1,
      h: 1,
      z_index: 0,
      audio_enabled: false,
      volume: 0,
      interactive: false,
      playlist_id: '',
      fit: 'contain',
      fixed_item: { id: 'item-1', media_id: 'asset-99', type: 'image', duration_ms: 10000, order: 0 },
    });
  });
});
