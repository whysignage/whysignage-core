import type { Template } from '../types';

export type Orientation = 'landscape' | 'portrait';
export type ColorKey = 'bg' | 'surface' | 'primary' | 'accent' | 'text' | 'muted';
export type OverflowSlot = 'badge' | 'title' | 'subtitle' | 'price' | 'items' | 'footer';
export type TextMeasurer = (text: string, font: string) => number;

export interface ThemeTokens {
  bg: string;
  surface: string;
  primary: string;
  accent: string;
  text: string;
  muted: string;
  fontFamily: string;
}

export interface QuickEditContent {
  badge: string;
  showBadge: boolean;
  title: string;
  subtitle: string;
  price: string;
  showPrice: boolean;
  itemsText: string;
  footer: string;
}

export interface ThemeManifest {
  schemaVersion: 1;
  kind: 'whysignage.theme.manifest';
  workspace: string;
  base: ThemeTokens;
  siteOverrides: Record<string, Partial<ThemeTokens>>;
  exportedAt: string;
}

export interface DraftSnapshot {
  version: number;
  savedAt: string;
  orientation: Orientation;
  activeSite: string;
  templateName: string;
  content: QuickEditContent;
  base: ThemeTokens;
  siteOverrides: Record<string, Partial<ThemeTokens>>;
}

export interface DraftStore {
  schemaVersion: 1;
  workspace: string;
  snapshots: DraftSnapshot[];
}

export interface OverflowIssue {
  slot: OverflowSlot;
  reason: 'width' | 'lines';
}

export const CANVAS_SIZES: Record<Orientation, { width: number; height: number }> = {
  landscape: { width: 1920, height: 1080 },
  portrait: { width: 1080, height: 1920 },
};

export const COLOR_KEYS: readonly ColorKey[] = ['bg', 'surface', 'primary', 'accent', 'text', 'muted'];
export const MAX_WOFF2_BYTES = 1_048_576;
export const MAX_LOGO_BYTES = 5 * 1024 * 1024;
export const DEFAULT_FONT = 'system-ui, -apple-system, sans-serif';

export const SYSTEM_FONTS: readonly { label: string; value: string }[] = [
  { label: 'System Sans', value: DEFAULT_FONT },
  { label: 'Editorial Serif', value: 'Georgia, Cambria, serif' },
  { label: 'Display Sans', value: '"Trebuchet MS", Helvetica, sans-serif' },
  { label: 'Mono Menu', value: '"Courier New", monospace' },
];

export const DEFAULT_THEME: ThemeTokens = {
  bg: '#0b1220',
  surface: '#152033',
  primary: '#10b981',
  accent: '#f59e0b',
  text: '#f8fafc',
  muted: '#cbd5e1',
  fontFamily: DEFAULT_FONT,
};

export const THEME_PRESETS: readonly { id: string; label: string; tokens: ThemeTokens }[] = [
  { id: 'emerald', label: 'Emerald Slate', tokens: DEFAULT_THEME },
  { id: 'espresso', label: 'Bistro Espresso', tokens: { bg: '#18110e', surface: '#261b16', primary: '#f59e0b', accent: '#fb7185', text: '#fafaf9', muted: '#d6d3d1', fontFamily: 'Georgia, Cambria, serif' } },
  { id: 'nordic', label: 'Nordic Light', tokens: { bg: '#f8fafc', surface: '#e2e8f0', primary: '#0f766e', accent: '#1d4ed8', text: '#0f172a', muted: '#334155', fontFamily: DEFAULT_FONT } },
  { id: 'gold', label: 'Midnight Gold', tokens: { bg: '#09090b', surface: '#18181b', primary: '#eab308', accent: '#38bdf8', text: '#fafafa', muted: '#d4d4d8', fontFamily: '"Trebuchet MS", Helvetica, sans-serif' } },
];

export const DEFAULT_CONTENT: QuickEditContent = {
  badge: 'OFFERTA DEL GIORNO',
  showBadge: true,
  title: 'Menu Colazione Artigianale',
  subtitle: 'Caffe tostato fresco e pasticceria del mattino',
  price: '€4.90',
  showPrice: true,
  itemsText: 'Cappuccino Crema | €2.20\nCroissant Burro | €1.80\nSpremuta Fresca | €3.50\nEspresso Doppio | €1.90',
  footer: 'Valido fino alle 12:00 · Tutti i punti vendita',
};

export const isValidHex = (v: unknown): v is string => typeof v === 'string' && /^#[0-9a-fA-F]{6}$/.test(v);

export function hexToRgb(hex: string): [number, number, number] {
  const n = Number.parseInt(hex.slice(1), 16);
  return [(n >> 16) & 255, (n >> 8) & 255, n & 255];
}

export function rgbToHex(r: number, g: number, b: number): string {
  const c = (v: number) => Math.max(0, Math.min(255, Math.round(v))).toString(16).padStart(2, '0');
  return `#${c(r)}${c(g)}${c(b)}`;
}

export function relativeLuminance(hex: string): number {
  const [r, g, b] = hexToRgb(hex).map((v) => {
    const s = v / 255;
    return s <= 0.03928 ? s / 12.92 : ((s + 0.055) / 1.055) ** 2.4;
  });
  return 0.2126 * (r ?? 0) + 0.7152 * (g ?? 0) + 0.0722 * (b ?? 0);
}

export function contrastRatio(a: string, b: string): number {
  const l1 = relativeLuminance(a);
  const l2 = relativeLuminance(b);
  return (Math.max(l1, l2) + 0.05) / (Math.min(l1, l2) + 0.05);
}

export function mixHex(a: string, b: string, t: number): string {
  const [r1, g1, b1] = hexToRgb(a);
  const [r2, g2, b2] = hexToRgb(b);
  return rgbToHex(r1 + (r2 - r1) * t, g1 + (g2 - g1) * t, b1 + (b2 - b1) * t);
}

export function pickReadableText(bgHex: string, preferred?: string, minRatio = 4.5): string {
  if (preferred && isValidHex(preferred) && contrastRatio(bgHex, preferred) >= minRatio) return preferred;
  return contrastRatio(bgHex, '#f8fafc') >= contrastRatio(bgHex, '#0f172a') ? '#f8fafc' : '#0f172a';
}

function liftContrast(fg: string, bg: string, minRatio: number): string {
  const target = relativeLuminance(bg) < 0.35 ? '#ffffff' : '#0f172a';
  let cur = fg;
  for (let i = 0; i < 8 && contrastRatio(cur, bg) < minRatio; i++) cur = mixHex(cur, target, 0.22);
  return contrastRatio(cur, bg) >= minRatio ? cur : pickReadableText(bg, undefined, minRatio);
}

export function extractPaletteFromRgba(data: Uint8ClampedArray, width: number, height: number, fontFamily = DEFAULT_FONT): ThemeTokens {
  const total = Math.max(1, width * height);
  const step = Math.max(1, Math.floor(total / 2400));
  const buckets = new Map<string, { r: number; g: number; b: number; count: number; score: number }>();
  for (let p = 0; p < total; p += step) {
    const i = p * 4;
    if (i + 3 >= data.length || (data[i + 3] ?? 0) < 128) continue;
    const r = data[i] ?? 0;
    const g = data[i + 1] ?? 0;
    const b = data[i + 2] ?? 0;
    const sat = Math.max(r, g, b) - Math.min(r, g, b);
    const luma = 0.299 * r + 0.587 * g + 0.114 * b;
    if (sat < 26 || luma < 24 || luma > 240) continue;
    const key = `${Math.round(r / 24)}:${Math.round(g / 24)}:${Math.round(b / 24)}`;
    const cur = buckets.get(key) ?? { r: 0, g: 0, b: 0, count: 0, score: 0 };
    cur.r += r; cur.g += g; cur.b += b; cur.count += 1; cur.score += 1 + sat / 96;
    buckets.set(key, cur);
  }
  const ranked = [...buckets.values()].sort((a, b) => b.score - a.score);
  const first = ranked[0];
  if (!first) return { ...DEFAULT_THEME, fontFamily: sanitizeFontFamily(fontFamily) };
  const rawPrimary = rgbToHex(first.r / first.count, first.g / first.count, first.b / first.count);
  const [pr, pg, pb] = hexToRgb(rawPrimary);
  const second = ranked.find((x) => Math.hypot(x.r / x.count - pr, x.g / x.count - pg, x.b / x.count - pb) > 78);
  const rawAccent = second ? rgbToHex(second.r / second.count, second.g / second.count, second.b / second.count) : mixHex(rawPrimary, '#fbbf24', 0.45);
  const bg = mixHex('#0b1220', rawPrimary, 0.14);
  const surface = mixHex('#141f33', rawPrimary, 0.18);
  return {
    bg,
    surface,
    primary: liftContrast(rawPrimary, bg, 4.5),
    accent: liftContrast(rawAccent, surface, 4.5),
    text: pickReadableText(bg, '#f8fafc', 7),
    muted: pickReadableText(surface, '#cbd5e1', 4.5),
    fontFamily: sanitizeFontFamily(fontFamily),
  };
}

export function sanitizeFontFamily(font: string): string {
  const clean = font.replace(/[^a-zA-Z0-9 ,'"_-]/g, '').trim().slice(0, 80);
  return clean || DEFAULT_FONT;
}

export function resolveEffectiveTheme(base: ThemeTokens, siteOverrides: Record<string, Partial<ThemeTokens>>, activeSite: string): ThemeTokens {
  const ov = activeSite ? siteOverrides[activeSite] : undefined;
  const pick = (k: ColorKey) => (ov && isValidHex(ov[k]) ? ov[k] : isValidHex(base[k]) ? base[k] : DEFAULT_THEME[k]);
  const bg = pick('bg');
  const surface = pick('surface');
  return {
    bg,
    surface,
    primary: pick('primary'),
    accent: pick('accent'),
    text: pickReadableText(bg, pick('text'), 4.5),
    muted: pickReadableText(surface, pick('muted'), 4.5),
    fontFamily: sanitizeFontFamily(ov?.fontFamily ?? base.fontFamily),
  };
}

export function validateWoff2Font(fileName: string, bytes: Uint8Array): { ok: true; family: string } | { ok: false; code: 'size' | 'magic' | 'name' } {
  if (bytes.byteLength === 0 || bytes.byteLength > MAX_WOFF2_BYTES) return { ok: false, code: 'size' };
  if (bytes.byteLength < 4 || bytes[0] !== 0x77 || bytes[1] !== 0x4f || bytes[2] !== 0x46 || bytes[3] !== 0x32) return { ok: false, code: 'magic' };
  const family = fileName.replace(/\.woff2$/i, '').replace(/[^a-zA-Z0-9 _-]/g, '').trim().slice(0, 40);
  return family ? { ok: true, family } : { ok: false, code: 'name' };
}

export function parseMenuItems(itemsText: string): { label: string; price: string }[] {
  return itemsText.split('\n').map((l) => l.trim()).filter(Boolean).map((line) => {
    const [label = '', price = ''] = line.split('|').map((s) => s.trim());
    return { label, price };
  });
}

export function wrapText(text: string, maxWidth: number, font: string, measure: TextMeasurer): { lines: string[]; wordOverflow: boolean } {
  const words = text.trim().split(/\s+/).filter(Boolean);
  if (words.length === 0) return { lines: [], wordOverflow: false };
  const lines: string[] = [];
  let cur = '';
  let wordOverflow = false;
  for (const w of words) {
    if (measure(w, font) > maxWidth) wordOverflow = true;
    const next = cur ? `${cur} ${w}` : w;
    if (!cur || measure(next, font) <= maxWidth) cur = next;
    else { lines.push(cur); cur = w; }
  }
  if (cur) lines.push(cur);
  return { lines, wordOverflow };
}

function getLayout(orientation: Orientation, font: string) {
  const p = orientation === 'portrait';
  return {
    ...CANVAS_SIZES[orientation], p, maxItems: p ? 6 : 5,
    badgeFont: `700 28px ${font}`, badgeMaxW: p ? 520 : 620,
    titleFont: `800 ${p ? 82 : 88}px ${font}`, titleMaxW: p ? 904 : 980,
    subFont: `500 36px ${font}`, subMaxW: p ? 904 : 980,
    priceFont: `800 ${p ? 96 : 92}px ${font}`, priceMaxW: p ? 820 : 540,
    itemFont: `600 32px ${font}`, itemNameMaxW: p ? 580 : 370, itemPriceMaxW: p ? 210 : 165,
    footerFont: `500 26px ${font}`, footerMaxW: p ? 904 : 1700,
  };
}

export function checkPosterOverflow(content: QuickEditContent, theme: ThemeTokens, orientation: Orientation, measure: TextMeasurer): { ok: boolean; issues: OverflowIssue[] } {
  const L = getLayout(orientation, theme.fontFamily);
  const issues: OverflowIssue[] = [];
  const add = (slot: OverflowSlot, reason: 'width' | 'lines') => {
    if (!issues.some((i) => i.slot === slot && i.reason === reason)) issues.push({ slot, reason });
  };
  if (content.showBadge && content.badge.trim() && measure(content.badge.trim().toUpperCase(), L.badgeFont) > L.badgeMaxW) add('badge', 'width');
  const t = wrapText(content.title, L.titleMaxW, L.titleFont, measure);
  if (t.wordOverflow) add('title', 'width');
  if (t.lines.length > 2) add('title', 'lines');
  const s = wrapText(content.subtitle, L.subMaxW, L.subFont, measure);
  if (s.wordOverflow) add('subtitle', 'width');
  if (s.lines.length > 2) add('subtitle', 'lines');
  if (content.showPrice && content.price.trim() && measure(content.price.trim(), L.priceFont) > L.priceMaxW) add('price', 'width');
  const items = parseMenuItems(content.itemsText);
  if (items.length > L.maxItems) add('items', 'lines');
  for (const it of items) {
    if (measure(it.label, L.itemFont) > L.itemNameMaxW || (it.price && measure(it.price, L.itemFont) > L.itemPriceMaxW)) add('items', 'width');
  }
  if (content.footer.trim() && measure(content.footer.trim(), L.footerFont) > L.footerMaxW) add('footer', 'width');
  return { ok: issues.length === 0, issues };
}

function roundedRect(ctx: CanvasRenderingContext2D, x: number, y: number, w: number, h: number, r: number): void {
  ctx.beginPath();
  ctx.moveTo(x + r, y); ctx.lineTo(x + w - r, y); ctx.quadraticCurveTo(x + w, y, x + w, y + r);
  ctx.lineTo(x + w, y + h - r); ctx.quadraticCurveTo(x + w, y + h, x + w - r, y + h);
  ctx.lineTo(x + r, y + h); ctx.quadraticCurveTo(x, y + h, x, y + h - r);
  ctx.lineTo(x, y + r); ctx.quadraticCurveTo(x, y, x + r, y); ctx.closePath();
}

export function drawPosterCanvas(ctx: CanvasRenderingContext2D, content: QuickEditContent, theme: ThemeTokens, orientation: Orientation, logoImg: HTMLImageElement | null): { ok: boolean; issues: OverflowIssue[] } {
  const L = getLayout(orientation, theme.fontFamily);
  const measure: TextMeasurer = (txt, font) => { ctx.font = font; return ctx.measureText(txt).width; };
  const check = checkPosterOverflow(content, theme, orientation, measure);
  const g = ctx.createLinearGradient(0, 0, L.width, L.height);
  g.addColorStop(0, theme.bg); g.addColorStop(1, mixHex(theme.bg, theme.primary, 0.18));
  ctx.fillStyle = g; ctx.fillRect(0, 0, L.width, L.height);
  const [pr, pg, pb] = hexToRgb(theme.primary);
  const [ar, ag, ab] = hexToRgb(theme.accent);
  ctx.fillStyle = `rgba(${pr},${pg},${pb},0.14)`; ctx.beginPath(); ctx.arc(L.width * 0.88, L.height * 0.12, L.p ? 320 : 380, 0, Math.PI * 2); ctx.fill();
  ctx.fillStyle = `rgba(${ar},${ag},${ab},0.10)`; ctx.beginPath(); ctx.arc(L.width * 0.1, L.height * 0.9, 280, 0, Math.PI * 2); ctx.fill();
  const padX = L.p ? 88 : 110;
  let y = L.p ? 96 : 110;
  if (logoImg && logoImg.naturalWidth > 0) {
    roundedRect(ctx, padX, y, 168, 96, 20); ctx.fillStyle = theme.surface; ctx.fill();
    const scale = Math.min(136 / logoImg.naturalWidth, 72 / logoImg.naturalHeight);
    const dw = logoImg.naturalWidth * scale; const dh = logoImg.naturalHeight * scale;
    ctx.drawImage(logoImg, padX + (168 - dw) / 2, y + (96 - dh) / 2, dw, dh);
  }
  if (content.showBadge && content.badge.trim()) {
    const label = content.badge.trim().toUpperCase();
    const bw = Math.min(L.badgeMaxW, measure(label, L.badgeFont)) + 44;
    const bx = logoImg ? padX + 196 : padX;
    roundedRect(ctx, bx, y + 18, bw, 58, 29); ctx.fillStyle = theme.accent; ctx.fill();
    ctx.font = L.badgeFont; ctx.fillStyle = pickReadableText(theme.accent); ctx.textBaseline = 'middle'; ctx.fillText(label, bx + 22, y + 48);
  }
  y += logoImg || (content.showBadge && content.badge.trim()) ? 156 : 24;
  ctx.font = L.titleFont; ctx.fillStyle = theme.text; ctx.textBaseline = 'top';
  const titleLines = wrapText(content.title, L.titleMaxW, L.titleFont, measure).lines.slice(0, 2);
  for (const line of titleLines) { ctx.fillText(line, padX, y); y += L.p ? 98 : 104; }
  y += 18; ctx.fillStyle = theme.primary; roundedRect(ctx, padX, y, 140, 8, 4); ctx.fill(); y += 34;
  ctx.font = L.subFont; ctx.fillStyle = theme.muted;
  for (const line of wrapText(content.subtitle, L.subMaxW, L.subFont, measure).lines.slice(0, 2)) { ctx.fillText(line, padX, y); y += 50; }
  const cardX = L.p ? padX : 1170; const cardY = L.p ? 650 : 110; const cardW = L.p ? 904 : 640; const cardH = L.p ? 1050 : 810;
  roundedRect(ctx, cardX, cardY, cardW, cardH, 32); ctx.fillStyle = theme.surface; ctx.fill();
  ctx.strokeStyle = mixHex(theme.surface, theme.text, 0.16); ctx.lineWidth = 2; ctx.stroke();
  let cy = cardY + 42;
  if (content.showPrice && content.price.trim()) {
    roundedRect(ctx, cardX + 36, cy, cardW - 72, 142, 24); ctx.fillStyle = theme.primary; ctx.fill();
    ctx.font = L.priceFont; ctx.fillStyle = pickReadableText(theme.primary); ctx.textBaseline = 'middle'; ctx.textAlign = 'center';
    ctx.fillText(content.price.trim(), cardX + cardW / 2, cy + 74); ctx.textAlign = 'left'; cy += 184;
  }
  const itemPriceColor = pickReadableText(theme.surface, theme.accent, 4.5);
  const items = parseMenuItems(content.itemsText).slice(0, L.maxItems);
  ctx.font = L.itemFont; ctx.textBaseline = 'middle';
  items.forEach((item, idx) => {
    const ry = cy + idx * 108;
    ctx.fillStyle = theme.text; ctx.textAlign = 'left'; ctx.fillText(item.label, cardX + 42, ry + 36);
    if (item.price) { ctx.fillStyle = itemPriceColor; ctx.textAlign = 'right'; ctx.fillText(item.price, cardX + cardW - 42, ry + 36); }
    if (idx < items.length - 1) { ctx.fillStyle = mixHex(theme.surface, theme.text, 0.14); ctx.fillRect(cardX + 42, ry + 86, cardW - 84, 2); }
  });
  ctx.textAlign = 'left'; ctx.textBaseline = 'bottom'; ctx.font = L.footerFont; ctx.fillStyle = theme.muted;
  if (content.footer.trim()) ctx.fillText(content.footer.trim(), padX, L.height - 56);
  return check;
}

export function exportThemeManifest(workspace: string, base: ThemeTokens, siteOverrides: Record<string, Partial<ThemeTokens>>, nowIso = new Date().toISOString()): string {
  const manifest: ThemeManifest = { schemaVersion: 1, kind: 'whysignage.theme.manifest', workspace, base, siteOverrides, exportedAt: nowIso };
  return JSON.stringify(manifest, null, 2);
}

export function parseThemeManifestJson(raw: string): { ok: true; manifest: ThemeManifest } | { ok: false; error: string } {
  if (!raw.trim() || raw.length > 65536) return { ok: false, error: 'Invalid manifest size' };
  let parsed: unknown;
  try { parsed = JSON.parse(raw); } catch { return { ok: false, error: 'Malformed JSON' }; }
  if (!parsed || typeof parsed !== 'object') return { ok: false, error: 'Expected JSON object' };
  const obj = parsed as Record<string, unknown>;
  if (obj.schemaVersion !== 1 || obj.kind !== 'whysignage.theme.manifest') return { ok: false, error: 'Unsupported manifest schema' };
  if (!obj.base || typeof obj.base !== 'object') return { ok: false, error: 'Missing base theme' };
  const b = obj.base as Record<string, unknown>;
  for (const k of COLOR_KEYS) if (!isValidHex(b[k])) return { ok: false, error: `Invalid base.${k} hex` };
  if (typeof b.fontFamily !== 'string' || !b.fontFamily.trim()) return { ok: false, error: 'Invalid base.fontFamily' };
  const siteOverrides: Record<string, Partial<ThemeTokens>> = {};
  if (obj.siteOverrides !== undefined) {
    if (!obj.siteOverrides || typeof obj.siteOverrides !== 'object' || Array.isArray(obj.siteOverrides)) return { ok: false, error: 'Invalid siteOverrides' };
    const entries = Object.entries(obj.siteOverrides as Record<string, unknown>);
    if (entries.length > 32) return { ok: false, error: 'Too many site overrides' };
    for (const [site, val] of entries) {
      const cleanSite = site.trim().slice(0, 48);
      if (!cleanSite || ['__proto__','prototype','constructor'].includes(cleanSite) || !val || typeof val !== 'object' || Array.isArray(val)) return { ok: false, error: `Invalid override for ${site}` };
      const ov: Partial<ThemeTokens> = {};
      for (const [k, v] of Object.entries(val as Record<string, unknown>)) {
        if ((COLOR_KEYS as readonly string[]).includes(k)) {
          if (!isValidHex(v)) return { ok: false, error: `Invalid hex ${site}.${k}` };
          ov[k as ColorKey] = v;
        } else if (k === 'fontFamily' && typeof v === 'string') ov.fontFamily = sanitizeFontFamily(v);
      }
      siteOverrides[cleanSite] = ov;
    }
  }
  return {
    ok: true,
    manifest: {
      schemaVersion: 1, kind: 'whysignage.theme.manifest',
      workspace: typeof obj.workspace === 'string' ? obj.workspace.slice(0, 64) : '',
      base: { bg: b.bg as string, surface: b.surface as string, primary: b.primary as string, accent: b.accent as string, text: b.text as string, muted: b.muted as string, fontFamily: sanitizeFontFamily(b.fontFamily) },
      siteOverrides,
      exportedAt: typeof obj.exportedAt === 'string' ? obj.exportedAt : new Date().toISOString(),
    },
  };
}

export const draftStorageKey = (workspace: string): string => `whysignage:brand-studio:v1:${encodeURIComponent(workspace.trim() || 'default')}`;

export function serializeDraftStore(store: DraftStore): string {
  const safe: DraftStore = {
    schemaVersion: 1, workspace: store.workspace,
    snapshots: store.snapshots.map((s) => ({
      version: s.version, savedAt: s.savedAt, orientation: s.orientation, activeSite: s.activeSite, templateName: s.templateName,
      content: { badge: s.content.badge, showBadge: s.content.showBadge, title: s.content.title, subtitle: s.content.subtitle, price: s.content.price, showPrice: s.content.showPrice, itemsText: s.content.itemsText, footer: s.content.footer },
      base: { ...s.base }, siteOverrides: s.siteOverrides,
    })),
  };
  return JSON.stringify(safe);
}

export function parseDraftStore(raw: string | null, workspace: string): DraftStore {
  const empty: DraftStore = { schemaVersion: 1, workspace, snapshots: [] };
  if (!raw) return empty;
  try {
    const p = JSON.parse(raw) as Partial<DraftStore>;
    if (p.schemaVersion !== 1 || p.workspace !== workspace || !Array.isArray(p.snapshots)) return empty;
    return { schemaVersion: 1, workspace, snapshots: p.snapshots.filter((s) => s && typeof s.version === 'number' && typeof s.templateName === 'string' && s.base && s.content) };
  } catch { return empty; }
}

export function appendDraftSnapshot(store: DraftStore, input: Omit<DraftSnapshot, 'version' | 'savedAt'>, nowIso = new Date().toISOString(), maxVersions = 8): DraftStore {
  const nextVer = (store.snapshots[0]?.version ?? 0) + 1;
  return { ...store, snapshots: [{ ...input, version: nextVer, savedAt: nowIso }, ...store.snapshots].slice(0, maxVersions) };
}

export function templatesFingerprint(templates: readonly Pick<Template, 'id' | 'updated_at' | 'workspace_id'>[], workspace: string): string {
  return templates.filter((t) => !t.workspace_id || t.workspace_id === workspace).map((t) => `${t.id}:${t.updated_at}`).sort().join('|');
}

export function isTemplatesStale(localTemplates: readonly Pick<Template, 'id' | 'updated_at' | 'workspace_id'>[], remoteTemplates: readonly Pick<Template, 'id' | 'updated_at' | 'workspace_id'>[], workspace: string): boolean {
  return templatesFingerprint(localTemplates, workspace) !== templatesFingerprint(remoteTemplates, workspace);
}

export function buildFixedPosterTemplatePayload(name: string, orientation: Orientation, assetId: string, zoneId: string, itemId: string): Partial<Template> {
  const { width, height } = CANVAS_SIZES[orientation];
  return {
    name: name.trim(), width, height,
    zones: [{
      id: zoneId, name: 'Poster', x: 0, y: 0, w: 1, h: 1, z_index: 0,
      audio_enabled: false, volume: 0, interactive: false, playlist_id: '', fit: 'contain',
      fixed_item: { id: itemId, media_id: assetId, type: 'image', duration_ms: 10000, order: 0 },
    }],
  };
}
