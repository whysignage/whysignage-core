import {WidgetThemes} from './WidgetThemes';
import { useEffect, useMemo, useRef, useState } from 'react';
import type { ChangeEvent } from 'react';
import { api } from '../api';
import type { StudioProps } from './contracts';
import {
  CANVAS_SIZES, COLOR_KEYS, DEFAULT_CONTENT, DEFAULT_THEME, MAX_LOGO_BYTES, SYSTEM_FONTS, THEME_PRESETS,
  appendDraftSnapshot, buildFixedPosterTemplatePayload, contrastRatio, draftStorageKey, drawPosterCanvas,
  exportThemeManifest, extractPaletteFromRgba, isTemplatesStale, isValidHex, parseDraftStore,
  parseThemeManifestJson, resolveEffectiveTheme, serializeDraftStore, validateWoff2Font,
} from './brandStudioLogic';
import type { ColorKey, DraftStore, Orientation, OverflowIssue, QuickEditContent, ThemeTokens } from './brandStudioLogic';

export function BrandStudio({ can,easy, it, workspace, devices, templates, refresh }: StudioProps) {
  const tr = (en: string, ita: string) => (it ? ita : en);
  const [orientation, setOrientation] = useState<Orientation>('landscape');
  const [content, setContent] = useState<QuickEditContent>(it ? {...DEFAULT_CONTENT,title:'Colazione al bar',subtitle:'Caffè e dolci appena sfornati',price:'4,90 €',badge:'OGGI',itemsText:'Cappuccino | 2,20 €\nCornetto | 1,80 €\nSpremuta | 3,50 €'} : { ...DEFAULT_CONTENT,badge:'TODAY',title:'Breakfast special',subtitle:'Fresh coffee and pastries',price:'€4.90',itemsText:'Cappuccino | €2.20\nCroissant | €1.80\nOrange juice | €3.50',footer:'Available until noon' });
  const [base, setBase] = useState<ThemeTokens>(DEFAULT_THEME);
  const [siteOverrides, setSiteOverrides] = useState<Record<string, Partial<ThemeTokens>>>({});
  const [activeSite, setActiveSite] = useState('');
  const [newSite, setNewSite] = useState('');
  const [templateName, setTemplateName] = useState(it?'Colazione · offerta':'Breakfast offer');
  const [logoImg, setLogoImg] = useState<HTMLImageElement | null>(null);
  const [logoName, setLogoName] = useState('');
  const [customFonts, setCustomFonts] = useState<string[]>([]);
  const [drafts, setDrafts] = useState<DraftStore>({ schemaVersion: 1, workspace, snapshots: [] });
  const [selectedVer, setSelectedVer] = useState('');
  const [jsonBox, setJsonBox] = useState('');
  const [issues, setIssues] = useState<OverflowIssue[]>([]);
  const [confirmOpen, setConfirmOpen] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const [notice, setNotice] = useState('');
  const [stale, setStale] = useState(false);
  const canvasRef = useRef<HTMLCanvasElement | null>(null);

  const theme = useMemo(() => resolveEffectiveTheme(base, siteOverrides, activeSite), [base, siteOverrides, activeSite]);
  const ratio = useMemo(() => contrastRatio(theme.bg, theme.text), [theme.bg, theme.text]);
  const siteOptions = useMemo(() => {
    const s = new Set<string>(Object.keys(siteOverrides));
    for (const d of devices) { if (d.location_label) s.add(d.location_label); if (d.group_id) s.add(d.group_id); }
    return [...s].sort();
  }, [devices, siteOverrides]);

  useEffect(() => {
    try {
      const loaded = parseDraftStore(localStorage.getItem(draftStorageKey(workspace)), workspace);
      setDrafts(loaded);
      setSelectedVer(loaded.snapshots[0] ? String(loaded.snapshots[0].version) : '');
    } catch { setDrafts({ schemaVersion: 1, workspace, snapshots: [] }); }
    setConfirmOpen(false); setStale(false);
  }, [workspace]);

  useEffect(() => { setConfirmOpen(false); }, [content, base, siteOverrides, activeSite, orientation, templateName, templates]);

  useEffect(() => {
    const canvas = canvasRef.current;
    if (!canvas) return;
    const { width, height } = CANVAS_SIZES[orientation];
    canvas.width = width; canvas.height = height;
    const ctx = canvas.getContext('2d');
    if (!ctx) return;
    setIssues(drawPosterCanvas(ctx, content, theme, orientation, logoImg).issues);
  }, [content, theme, orientation, logoImg]);

  const updateThemeField = (key: keyof ThemeTokens, value: string) => {
    if (!activeSite) setBase((p) => ({ ...p, [key]: value }));
    else setSiteOverrides((p) => ({ ...p, [activeSite]: { ...p[activeSite], [key]: value } }));
  };

  const onLogoUpload = (e: ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0]; e.target.value = '';
    if (!file) return;
    if (!['image/png', 'image/jpeg'].includes(file.type) || file.size > MAX_LOGO_BYTES) {
      setError(tr('Logo must be PNG or JPEG (max 5MB).', 'Il logo deve essere PNG o JPEG (max 5MB).')); return;
    }
    const url = URL.createObjectURL(file);
    const img = new Image();
    img.onload = () => {
      URL.revokeObjectURL(url);
      const c = document.createElement('canvas');
      c.width = Math.min(128, Math.max(1, img.naturalWidth)); c.height = Math.min(128, Math.max(1, img.naturalHeight));
      const ctx = c.getContext('2d');
      if (ctx) {
        ctx.drawImage(img, 0, 0, c.width, c.height);
        const sampled = extractPaletteFromRgba(ctx.getImageData(0, 0, c.width, c.height).data, c.width, c.height, base.fontFamily);
        setBase(sampled);
      }
      setLogoImg(img); setLogoName(file.name); setError('');
      setNotice(tr('Logo palette applied.', 'Palette ricavata dal logo.'));
    };
    img.onerror = () => { URL.revokeObjectURL(url); setError(tr('Unable to decode logo image.', 'Impossibile leggere il logo.')); };
    img.src = url;
  };

  const onFontUpload = async (e: ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0]; e.target.value = '';
    if (!file) return;
    try {
      const buf = await file.arrayBuffer();
      const v = validateWoff2Font(file.name, new Uint8Array(buf));
      if (!v.ok) {
        setError(v.code === 'size' ? tr('Font exceeds 1MB limit.', 'Il font supera il limite di 1MB.') : tr('Invalid WOFF2 font file.', 'File font WOFF2 non valido.'));
        return;
      }
      const face = new FontFace(v.family, buf);
      await face.load();
      document.fonts.add(face);
      setCustomFonts((p) => (p.includes(v.family) ? p : [...p, v.family]));
      updateThemeField('fontFamily', `"${v.family}", sans-serif`);
      setError(''); setNotice(tr(`Loaded local font ${v.family}.`, `Font locale ${v.family} caricato.`));
    } catch { setError(tr('Failed to load WOFF2 font.', 'Caricamento font WOFF2 fallito.')); }
  };

  const onSaveDraft = () => {
    try {
      const next = appendDraftSnapshot(drafts, { orientation, activeSite, templateName, content, base, siteOverrides });
      localStorage.setItem(draftStorageKey(workspace), serializeDraftStore(next));
      setDrafts(next); setSelectedVer(String(next.snapshots[0]?.version ?? '')); setError('');
      setNotice(tr(`Draft v${next.snapshots[0]?.version ?? 1} saved locally (style & text only).`, `Bozza v${next.snapshots[0]?.version ?? 1} salvata localmente (solo stile e testo).`));
    } catch { setError(tr('Unable to write local draft.', 'Impossibile salvare la bozza locale.')); }
  };

  const onRestoreDraft = () => {
    const snap = drafts.snapshots.find((s) => String(s.version) === selectedVer);
    if (!snap) return;
    setOrientation(snap.orientation); setActiveSite(snap.activeSite); setTemplateName(snap.templateName);
    setContent(snap.content); setBase(snap.base); setSiteOverrides(snap.siteOverrides);
    setError(''); setNotice(tr(`Restored draft v${snap.version}.`, `Ripristinata bozza v${snap.version}.`));
  };

  const onExportJson = () => {
    const txt = exportThemeManifest(workspace, base, siteOverrides);
    setJsonBox(txt);
    const url = URL.createObjectURL(new Blob([txt], { type: 'application/json' }));
    const a = document.createElement('a'); a.href = url; a.download = `theme-${workspace || 'workspace'}.json`; a.click();
    URL.revokeObjectURL(url);
    setNotice(tr('Theme JSON exported for SDK.', 'JSON tema esportato per SDK.'));
  };

  const onImportJson = () => {
    const res = parseThemeManifestJson(jsonBox);
    if (!res.ok) { setError(`${tr('Theme JSON error', 'Errore JSON tema')}: ${res.error}`); return; }
    if (res.manifest.workspace !== workspace) {setError(tr('Wrong workspace','Workspace diverso'));return}
    setBase(res.manifest.base); setSiteOverrides(res.manifest.siteOverrides); setActiveSite('');
    setError(''); setNotice(tr('Validated theme JSON imported.', 'JSON tema validato importato.'));
  };

  const onConfirmPublish = async () => {
    if (busy || issues.length > 0 || !content.title.trim() || !templateName.trim()) return;
    setBusy(true); setError(''); setNotice(''); setStale(false);
    try {
      const latest = await api.listTemplates();
      if (isTemplatesStale(templates, latest, workspace)) {
        setStale(true); setConfirmOpen(false);
        setError(tr('Stale data detected: templates changed remotely. Refresh first.', 'Dati obsoleti: i template sono cambiati sul server. Aggiorna prima di salvare.'));
        return;
      }
      const off = document.createElement('canvas');
      const { width, height } = CANVAS_SIZES[orientation];
      off.width = width; off.height = height;
      const ctx = off.getContext('2d');
      if (!ctx) throw new Error(tr('Canvas unavailable.', 'Canvas non disponibile.'));
      if (!drawPosterCanvas(ctx, content, theme, orientation, logoImg).ok) {
        setConfirmOpen(false); setError(tr('Text overflow detected. Fix layout before saving.', 'Testo fuori misura. Correggi prima di salvare.')); return;
      }
      const blob = await new Promise<Blob>((resolve, reject) => off.toBlob((b) => (b ? resolve(b) : reject(new Error('PNG export failed'))), 'image/png'));
      const slug = templateName.trim().toLowerCase().replace(/[^a-z0-9]+/g, '-').replace(/^-|-$/g, '') || 'poster';
      const asset = await api.uploadMedia(new File([blob], `${slug}-${orientation}.png`, { type: 'image/png' }), 10000, { tags: ['brand-studio', orientation] });
      await api.createTemplate(buildFixedPosterTemplatePayload(templateName, orientation, asset.id, crypto.randomUUID(), crypto.randomUUID()));
      setConfirmOpen(false);
      await refresh();
      setNotice(tr(`Exported "${templateName.trim()}" to library & template.`, `"${templateName.trim()}" esportato in libreria e template.`));
    } catch (err) {
      setError(err instanceof Error ? err.message : tr('Export failed.', 'Esportazione fallita.'));
    } finally { setBusy(false); }
  };

  const canSave = !busy && issues.length === 0 && Boolean(content.title.trim()) && Boolean(templateName.trim());
  const inp = 'w-full rounded-lg bg-slate-950 border border-slate-700 px-2.5 py-1.5 text-sm text-slate-100 focus:border-emerald-500 focus:outline-none';
  const btn = 'rounded-lg border border-slate-700 bg-slate-800 px-3 py-1.5 text-xs font-medium text-slate-100 hover:bg-slate-700 disabled:opacity-40';

  return (
    <section className="space-y-3 text-slate-100">
      {error && (
        <div role="alert" className="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-rose-500/40 bg-rose-950/60 px-3 py-2 text-xs text-rose-200">
          <span>{error}</span>
          {stale && <button type="button" onClick={() => { setStale(false); setError(''); void refresh(); }} className="rounded-lg bg-rose-500 px-2.5 py-1 font-semibold text-slate-950">{tr('Refresh', 'Aggiorna')}</button>}
        </div>
      )}
      {notice && <div className="rounded-xl border border-emerald-500/30 bg-emerald-950/50 px-3 py-2 text-xs text-emerald-200">{notice}</div>}

      <div className="grid gap-4 lg:grid-cols-12">
        <div className="space-y-3 lg:col-span-5">
          <div className="space-y-2.5 rounded-xl border border-slate-800 bg-slate-900/90 p-3">
            <div className="flex items-center justify-between gap-2">
              <h3 className="text-sm font-semibold">{tr('Quick Offer Poster', 'Locandina Rapida')}</h3>
              <div className="flex rounded-lg bg-slate-950 p-0.5 text-xs">
                {(['landscape', 'portrait'] as const).map((o) => (
                  <button key={o} type="button" onClick={() => setOrientation(o)} className={`rounded-md px-2.5 py-1 ${orientation === o ? 'bg-emerald-500 font-semibold text-slate-950' : 'text-slate-300'}`}>
                    {o === 'landscape' ? tr('16:9 Wide', '16:9 Orizz.') : tr('9:16 Tall', '9:16 Vert.')}
                  </button>
                ))}
              </div>
            </div>
            <input className={inp} value={templateName} onChange={(e) => setTemplateName(e.target.value)} placeholder={tr('Template name', 'Nome template')} aria-label={tr('Template name', 'Nome template')} />
            <input className={inp} value={content.title} onChange={(e) => setContent((p) => ({ ...p, title: e.target.value }))} placeholder={tr('Offer title', 'Titolo offerta')} />
            <div className="grid grid-cols-2 gap-2">
              <label className="flex items-center gap-1.5 text-xs text-slate-300">
                {tr('Show price','Mostra prezzo')}<input type="checkbox" checked={content.showPrice} onChange={(e) => setContent((p) => ({ ...p, showPrice: e.target.checked }))} />
                <input className={inp} value={content.price} onChange={(e) => setContent((p) => ({ ...p, price: e.target.value }))} placeholder={tr('Price', 'Prezzo')} />
              </label>
              <label className="flex items-center gap-1.5 text-xs text-slate-300">
                {tr('Show label','Mostra etichetta')}<input type="checkbox" checked={content.showBadge} onChange={(e) => setContent((p) => ({ ...p, showBadge: e.target.checked }))} />
                <input className={inp} value={content.badge} onChange={(e) => setContent((p) => ({ ...p, badge: e.target.value }))} placeholder={tr('Badge', 'Etichetta')} />
              </label>
            </div>
            <input className={inp} value={content.subtitle} onChange={(e) => setContent((p) => ({ ...p, subtitle: e.target.value }))} placeholder={tr('Subtitle', 'Sottotitolo')} />
            <textarea rows={3} className={inp} value={content.itemsText} onChange={(e) => setContent((p) => ({ ...p, itemsText: e.target.value }))} placeholder={tr('Item | Price (one per line)', 'Voce | Prezzo (una per riga)')} />
            <input className={inp} value={content.footer} onChange={(e) => setContent((p) => ({ ...p, footer: e.target.value }))} placeholder={tr('Footer note', 'Nota a pie pagina')} />
          </div>

          <div className="space-y-2.5 rounded-xl border border-slate-800 bg-slate-900/90 p-3">
            <div className="flex items-center justify-between">
              <span className="text-xs font-semibold text-slate-300">{tr('Brand Presets & Logo', 'Preset Brand e Logo')}</span>
              <span className="rounded-full bg-slate-800 px-2 py-0.5 text-[11px] text-emerald-300">WCAG {ratio.toFixed(1)}:1</span>
            </div>
            <div className="grid grid-cols-2 gap-1.5">
              {THEME_PRESETS.map((p) => (
                <button key={p.id} type="button" onClick={() => setBase(p.tokens)} className="flex items-center gap-2 rounded-lg border border-slate-800 bg-slate-950 px-2 py-1.5 text-left text-xs hover:border-emerald-500/60">
                  <span className="h-3.5 w-3.5 rounded-full border border-slate-600" style={{ background: p.tokens.primary }} />
                  <span className="truncate">{p.label}</span>
                </button>
              ))}
            </div>
            <div className="flex flex-wrap items-center gap-2">
              <label className={`${btn} cursor-pointer`}>
                {tr('Upload Logo (PNG/JPG)', 'Carica Logo (PNG/JPG)')}
                <input type="file" accept="image/png,image/jpeg" onChange={onLogoUpload} className="hidden" />
              </label>
              {logoImg && <button type="button" onClick={() => { setLogoImg(null); setLogoName(''); }} className={btn}>{tr('Clear Logo', 'Rimuovi')}</button>}
              {logoName && <span className="truncate text-[11px] text-slate-400">{logoName}</span>}
            </div>
          </div>

          {can?.('workspace.manage')&&<WidgetThemes it={it} easy={easy} base={base} sites={siteOverrides} restore={profile=>{setBase(profile.base);setSiteOverrides(profile.sites);setActiveSite('')}}/>}
          {!easy && (
            <div className="space-y-2.5 rounded-xl border border-slate-800 bg-slate-900/90 p-3">
              <div className="flex items-center justify-between gap-2">
                <span className="text-xs font-semibold text-slate-300">{tr('Pro Theme, Sites & SDK JSON', 'Tema Pro, Sedi e JSON SDK')}</span>
                <select value={activeSite} onChange={(e) => setActiveSite(e.target.value)} className="rounded-lg border border-slate-700 bg-slate-950 px-2 py-1 text-xs">
                  <option value="">{tr('Base Theme', 'Tema Base')}</option>
                  {siteOptions.map((s) => <option key={s} value={s}>{tr('Site', 'Sede')}: {s}</option>)}
                </select>
              </div>
              <div className="flex gap-1.5">
                <input className={inp} value={newSite} onChange={(e) => setNewSite(e.target.value)} placeholder={tr('Add site override key', 'Aggiungi sede override')} />
                <button type="button" onClick={() => { const k = newSite.trim(); if (k) { setSiteOverrides((p) => ({ ...p, [k]: p[k] ?? {} })); setActiveSite(k); setNewSite(''); } }} className={btn}>{tr('Add', 'Aggiungi')}</button>
                {activeSite && <button type="button" onClick={() => { setSiteOverrides((p) => { const n = { ...p }; delete n[activeSite]; return n; }); setActiveSite(''); }} className={btn}>{tr('Reset', 'Reset')}</button>}
              </div>
              <div className="grid grid-cols-3 gap-1.5">
                {COLOR_KEYS.map((k: ColorKey) => (
                  <label key={k} className="flex items-center gap-1.5 rounded-lg border border-slate-800 bg-slate-950 px-2 py-1 text-[11px]">
                    <input type="color" value={isValidHex(theme[k]) ? theme[k] : DEFAULT_THEME[k]} onChange={(e) => updateThemeField(k, e.target.value)} className="h-4 w-5 cursor-pointer bg-transparent" />
                    <span className="uppercase text-slate-300">{k}</span>
                  </label>
                ))}
              </div>
              <div className="flex flex-wrap items-center gap-2">
                <select value={theme.fontFamily} onChange={(e) => updateThemeField('fontFamily', e.target.value)} className="flex-1 rounded-lg border border-slate-700 bg-slate-950 px-2 py-1.5 text-xs">
                  {SYSTEM_FONTS.map((f) => <option key={f.value} value={f.value}>{f.label}</option>)}
                  {customFonts.map((f) => <option key={f} value={`"${f}", sans-serif`}>{f} (WOFF2)</option>)}
                </select>
                <label className={`${btn} cursor-pointer`}>
                  {tr('WOFF2 ≤1MB', 'WOFF2 ≤1MB')}
                  <input type="file" accept=".woff2,font/woff2" onChange={(e) => void onFontUpload(e)} className="hidden" />
                </label>
              </div>
              <textarea rows={2} className={`${inp} font-mono text-[11px]`} value={jsonBox} onChange={(e) => setJsonBox(e.target.value)} placeholder={tr('Paste portable ThemeManifest JSON...', 'Incolla JSON ThemeManifest portabile...')} />
              <div className="flex gap-2">
                <button type="button" onClick={onExportJson} className={btn}>{tr('Export JSON', 'Esporta JSON')}</button>
                <button type="button" onClick={onImportJson} disabled={!jsonBox.trim()} className={btn}>{tr('Import JSON', 'Importa JSON')}</button>
              </div>
            </div>
          )}

          <div className="space-y-2 rounded-xl border border-slate-800 bg-slate-900/90 p-3">
            <div className="flex flex-wrap items-center gap-2">
              <button type="button" onClick={onSaveDraft} className={btn}>{tr('Save Local Draft', 'Salva Bozza Locale')}</button>
              {drafts.snapshots.length > 0 && (
                <>
                  <select value={selectedVer} onChange={(e) => setSelectedVer(e.target.value)} className="rounded-lg border border-slate-700 bg-slate-950 px-2 py-1 text-xs">
                    {drafts.snapshots.map((s) => <option key={s.version} value={String(s.version)}>v{s.version} · {s.templateName.slice(0, 18)}</option>)}
                  </select>
                  <button type="button" onClick={onRestoreDraft} className={btn}>{tr('Restore', 'Ripristina')}</button>
                </>
              )}
            </div>
            {!confirmOpen ? (
              <button type="button" disabled={!canSave} onClick={() => setConfirmOpen(true)} className="w-full rounded-xl bg-emerald-500 px-4 py-2 text-sm font-semibold text-slate-950 hover:bg-emerald-400 disabled:cursor-not-allowed disabled:opacity-40">
                {tr('Export PNG & Create Template', 'Esporta PNG e Crea Template')}
              </button>
            ) : (
              <div className="space-y-2 rounded-xl border border-emerald-500/40 bg-emerald-950/40 p-2.5 text-xs">
                <p className="text-emerald-100">{tr(`Confirm upload PNG (${CANVAS_SIZES[orientation].width}x${CANVAS_SIZES[orientation].height}) and create full-screen template "${templateName.trim()}"?`, `Confermi il caricamento PNG (${CANVAS_SIZES[orientation].width}x${CANVAS_SIZES[orientation].height}) e la creazione del template "${templateName.trim()}"?`)}</p>
                <div className="flex gap-2">
                  <button type="button" disabled={busy || !canSave} onClick={() => void onConfirmPublish()} className="rounded-lg bg-emerald-500 px-3 py-1.5 font-semibold text-slate-950 disabled:opacity-40">
                    {busy ? tr('Saving...', 'Salvataggio...') : tr('Confirm Export', 'Conferma Esportazione')}
                  </button>
                  <button type="button" disabled={busy} onClick={() => setConfirmOpen(false)} className={btn}>{tr('Cancel', 'Annulla')}</button>
                </div>
              </div>
            )}
          </div>
        </div>

        <div className="space-y-2 rounded-xl border border-slate-800 bg-slate-900/90 p-3 lg:col-span-7">
          <div className="flex flex-wrap items-center justify-between gap-2 text-xs">
            <span className="font-semibold text-slate-300">{tr('Instant Preview', 'Anteprima Istantanea')} ({CANVAS_SIZES[orientation].width}×{CANVAS_SIZES[orientation].height})</span>
            {issues.length > 0 ? (
              <span className="rounded-full bg-amber-500/20 px-2.5 py-0.5 font-medium text-amber-300">
                {tr('Overflow blocked', 'Overflow rilevato')}: {issues.map((i) => i.slot).join(', ')}
              </span>
            ) : (
              <span className="rounded-full bg-emerald-500/20 px-2.5 py-0.5 font-medium text-emerald-300">{tr('Layout verified', 'Layout verificato')}</span>
            )}
          </div>
          <div className="flex items-center justify-center rounded-xl bg-slate-950 p-3">
            <canvas ref={canvasRef} className={orientation === 'portrait' ? 'max-h-[540px] w-auto rounded-lg shadow-lg' : 'w-full max-w-full rounded-lg shadow-lg'} />
          </div>
        </div>
      </div>
    </section>
  );
}
