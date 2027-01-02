import { useId, useMemo, useRef, useState } from 'react';
import type { MediaAsset } from '../types';
import { api } from '../api';
import { buildEmbed, examples } from './embeddings';
import { widgetHtml, type WidgetConfig } from './widgets';
import { zipSync, strToU8 } from 'fflate';

type Mode = 'web' | 'widget';
type WidgetKind = WidgetConfig['kind'];
type RepeatMode = NonNullable<WidgetConfig['repeat']>;

interface WebProvider {
  id: string;
  label: string;
}

const WEB_PROVIDERS: readonly WebProvider[] = [
  { id: 'canva', label: 'Canva' },
  { id: 'slides', label: 'Google Slides' },
  { id: 'youtube', label: 'YouTube' },
  { id: 'vimeo', label: 'Vimeo' },
  { id: 'looker', label: 'Looker Studio' },
  { id: 'tableau', label: 'Tableau' },
  { id: 'powerbi', label: 'Power BI' },
  { id: 'notion', label: 'Notion' },
  { id: 'postermywall', label: 'PosterMyWall' },
  { id: 'adobe', label: 'Adobe Express' },
  { id: 'traffic', label: 'Google Maps Traffic' },
  { id: 'tiktok', label: 'TikTok' },
  { id: 'instagram', label: 'Instagram' },
  { id: 'facebook', label: 'Facebook' },
  { id: 'monday', label: 'monday.com' },
];

const COPY = {
  en: {
    summary: 'App & Widget Library',
    badge: 'Apps',
    modeLabel: 'Library mode',
    tabWeb: 'Smart Web URL',
    tabWidget: 'Offline Widgets',
    provider: 'App / Source',
    url: 'Public URL',
    slideSeconds: 'Sec / slide',
    durationSeconds: 'Playlist duration (s)',
    generatedUrl: 'Safe embed URL',
    webWarning:
      'Public links only. Social platforms support a single post, not feeds. Web items require network access and third-party embedding support.',
    addToDraft: 'Add to draft',
    webAdded: 'Web URL added to draft',
    invalidUrl: 'Invalid URL for selected source',
    invalidSeconds: 'Enter a valid number of seconds (min 1)',
    widgetType: 'Widget type',
    kindCountdown: 'Countdown',
    kindClocks: 'World clocks',
    kindCelebrations: 'Celebrations',
    title: 'Title',
    titlePlaceholder: 'Display title',
    target: 'Target date & time',
    endText: 'End message',
    endTextPlaceholder: 'Time is up!',
    repeat: 'Repeat',
    repeatNone: 'None',
    repeatDaily: 'Daily',
    repeatWeekly: 'Weekly',
    zones: 'Time zones (IANA, comma-separated)',
    zonesPlaceholder: 'Europe/Rome, America/New_York, Asia/Tokyo',
    events: 'Events (MM-DD;Name per line)',
    eventsPlaceholder: '01-01;New Year\n12-25;Christmas',
    preview: 'Offline preview',
    previewTitle: 'Offline widget preview',
    showPreview: 'Show',
    hidePreview: 'Hide',
    previewFailed: 'Unable to render widget preview',
    createWidget: 'Create & upload widget',
    uploading: 'Uploading widget...',
    widgetAdded: 'Offline widget uploaded and added',
    uploadFailed: 'Widget upload failed',
  },
  it: {
    summary: 'Libreria App e Widget',
    badge: 'App',
    modeLabel: 'Modalità libreria',
    tabWeb: 'URL Web Smart',
    tabWidget: 'Widget Offline',
    provider: 'App / Sorgente',
    url: 'URL pubblico',
    slideSeconds: 'Sec / slide',
    durationSeconds: 'Durata playlist (s)',
    generatedUrl: 'URL sicuro generato',
    webWarning:
      'Solo link pubblici. I social supportano un singolo post, non i feed. I contenuti web richiedono rete e supporto all’incorporamento.',
    addToDraft: 'Aggiungi alla bozza',
    webAdded: 'URL web aggiunto alla bozza',
    invalidUrl: 'URL non valido per la sorgente selezionata',
    invalidSeconds: 'Inserisci un numero valido di secondi (min 1)',
    widgetType: 'Tipo widget',
    kindCountdown: 'Conto alla rovescia',
    kindClocks: 'Orologi mondiali',
    kindCelebrations: 'Ricorrenze',
    title: 'Titolo',
    titlePlaceholder: 'Titolo visualizzato',
    target: 'Data e ora obiettivo',
    endText: 'Testo finale',
    endTextPlaceholder: 'Tempo scaduto!',
    repeat: 'Ripetizione',
    repeatNone: 'Nessuna',
    repeatDaily: 'Giornaliera',
    repeatWeekly: 'Settimanale',
    zones: 'Fusi orari (IANA, separati da virgola)',
    zonesPlaceholder: 'Europe/Rome, America/New_York, Asia/Tokyo',
    events: 'Eventi (MM-GG;Nome per riga)',
    eventsPlaceholder: '01-01;Capodanno\n12-25;Natale',
    preview: 'Anteprima offline',
    previewTitle: 'Anteprima widget offline',
    showPreview: 'Mostra',
    hidePreview: 'Nascondi',
    previewFailed: 'Impossibile generare anteprima widget',
    createWidget: 'Crea e carica widget',
    uploading: 'Caricamento widget...',
    widgetAdded: 'Widget offline caricato e aggiunto',
    uploadFailed: 'Caricamento widget non riuscito',
  },
} as const;

const INPUT_CLASS =
  'w-full min-w-0 rounded-md border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-xs text-slate-100 placeholder:text-slate-500 focus:border-indigo-500 focus:outline-none focus:ring-2 focus:ring-indigo-500/60';

const LABEL_CLASS = 'block text-[11px] font-medium text-slate-300';

const PRIMARY_BTN_CLASS =
  'w-full rounded-md bg-indigo-600 px-3 py-1.5 text-xs font-medium text-white transition hover:bg-indigo-500 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-indigo-400 focus-visible:ring-offset-1 focus-visible:ring-offset-slate-900 disabled:cursor-not-allowed disabled:opacity-50';

function localDateTimeToIso(value: string): string | undefined {
  const trimmed = value.trim();
  if (!trimmed) return undefined;
  const parsed = new Date(trimmed);
  return Number.isNaN(parsed.getTime()) ? undefined : parsed.toISOString();
}

function parseZones(raw: string): string[] {
  return raw
    .split(',')
    .map((zone) => zone.trim())
    .filter((zone) => zone.length > 0);
}

function toZipFileName(kind: WidgetKind, title: string): string {
  const slug = title
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, '-')
    .replace(/^-+|-+$/g, '')
    .slice(0, 40);
  return `${slug || `widget-${kind}`}.zip`;
}

export function AppLibrary({
  onWeb,
  onAsset,
  onRefresh,
  onNotify,
  lang,
  uiMode = 'pro',
}: {
  uiMode?: 'easy' | 'pro';
  onWeb: (url: string, ms: number) => void;
  onAsset: (a: MediaAsset) => void;
  onRefresh: () => Promise<void>;
  onNotify: (s: string) => void;
  lang: string;
}) {
  const baseId = useId();
  const t = lang.toLowerCase().startsWith('it') ? COPY.it : COPY.en;

  const [mode, setMode] = useState<Mode>('web');

  const [webKind, setWebKind] = useState<string>('canva');
  const [rawUrl, setRawUrl] = useState<string>('');
  const [slideSecInput, setSlideSecInput] = useState<string>('10');
  const [durationSecInput, setDurationSecInput] = useState<string>('30');

  const [widgetKind, setWidgetKind] = useState<WidgetKind>('countdown');
  const [widgetTitle, setWidgetTitle] = useState<string>('');
  const [targetLocal, setTargetLocal] = useState<string>('');
  const [endText, setEndText] = useState<string>('');
  const [repeat, setRepeat] = useState<RepeatMode>('none');
  const [zonesInput, setZonesInput] = useState<string>('');
  const [eventsInput, setEventsInput] = useState<string>('');
  const [showPreview, setShowPreview] = useState<boolean>(true);

  const [uploading, setUploading] = useState<boolean>(false);
  const [uploadError, setUploadError] = useState<string | null>(null);
  const inFlightRef = useRef<boolean>(false);

  const easy = uiMode === 'easy';
  const it = t === COPY.it;
  const slideSec = easy ? 10 : Number(slideSecInput);
  const durationSec = easy ? 30 : Number(durationSecInput);
  const validSlideSec = Number.isFinite(slideSec) && slideSec >= 1;
  const validDurationSec = Number.isFinite(durationSec) && durationSec >= 1;

  const embedPreview = useMemo(() => {
    const trimmed = rawUrl.trim();
    if (!trimmed) return { url: '', error: '' };
    if (!validSlideSec) return { url: '', error: t.invalidSeconds };
    try {
      const safeUrl = buildEmbed(webKind, trimmed, Math.round(slideSec));
      return { url: safeUrl, error: '' };
    } catch (err) {
      const message = err instanceof Error && err.message ? err.message : t.invalidUrl;
      return { url: '', error: message };
    }
  }, [webKind, rawUrl, slideSec, validSlideSec, t.invalidSeconds, t.invalidUrl]);

  const widgetConfig = useMemo<WidgetConfig>(() => {
    const title = widgetTitle.trim();
    if (widgetKind === 'countdown') {
      const targetIso = localDateTimeToIso(targetLocal);
      const cleanEnd = endText.trim();
      return {
        kind: 'countdown',
        title,
        ...(targetIso ? { target: targetIso } : {}),
        ...(cleanEnd ? { endText: cleanEnd } : {}),
        repeat,
      };
    }
    if (widgetKind === 'clocks') {
      return {
        kind: 'clocks',
        title,
        zones: parseZones(zonesInput),
      };
    }
    return {
      kind: 'celebrations',
      title,
      events: eventsInput.trim(),
    };
  }, [widgetKind, widgetTitle, targetLocal, endText, repeat, zonesInput, eventsInput]);

  const widgetPreview = useMemo(() => {
    try {
      return { html: widgetHtml(widgetConfig), error: '' };
    } catch (err) {
      const message = err instanceof Error && err.message ? err.message : t.previewFailed;
      return { html: '', error: message };
    }
  }, [widgetConfig, t.previewFailed]);

  function handleAddWeb() {
    if (inFlightRef.current || !embedPreview.url || !validDurationSec) return;
    onWeb(embedPreview.url, Math.round(durationSec * 1000));
    onNotify(t.webAdded);
    setRawUrl('');
  }

  async function handleUploadWidget() {
    if (inFlightRef.current || Boolean(widgetPreview.error)) return;
    inFlightRef.current = true;
    setUploading(true);
    setUploadError(null);
    try {
      const html = widgetHtml(widgetConfig);
      const zipped = zipSync({ 'index.html': strToU8(html) });
      const bytes = new Uint8Array(zipped.byteLength);
      bytes.set(zipped);
      const file = new File([bytes], toZipFileName(widgetKind, widgetTitle), {
        type: 'application/zip',
      });
      const { asset } = await api.uploadHTML5Zip(file);
      onAsset(asset);
      await onRefresh();
      onNotify(t.widgetAdded);
    } catch (err) {
      const message = err instanceof Error && err.message ? err.message : t.uploadFailed;
      setUploadError(message);
    } finally {
      inFlightRef.current = false;
      setUploading(false);
    }
  }

  const webPanelId = `${baseId}-panel-web`;
  const widgetPanelId = `${baseId}-panel-widget`;

  return (
    <details className="group rounded-lg border border-slate-800 bg-slate-900/95 text-slate-100 shadow-sm">
      <summary className="flex cursor-pointer list-none items-center justify-between gap-2 rounded-lg px-3 py-2.5 text-xs font-semibold text-slate-100 select-none hover:bg-slate-800/70 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-indigo-500">
        <span className="flex items-center gap-2 truncate">
          <span className="rounded bg-indigo-500/20 px-1.5 py-0.5 text-[10px] font-semibold uppercase tracking-wide text-indigo-300">
            {t.badge}
          </span>
          <span className="truncate">{t.summary}</span>
        </span>
        <svg
          aria-hidden="true"
          viewBox="0 0 20 20"
          fill="currentColor"
          className="h-4 w-4 shrink-0 text-slate-400 transition-transform group-open:rotate-180"
        >
          <path
            fillRule="evenodd"
            d="M5.23 7.21a.75.75 0 0 1 1.06.02L10 11.168l3.71-3.938a.75.75 0 1 1 1.08 1.04l-4.25 4.5a.75.75 0 0 1-1.08 0l-4.25-4.5a.75.75 0 0 1 .02-1.06Z"
            clipRule="evenodd"
          />
        </svg>
      </summary>

      <div className="space-y-3 border-t border-slate-800 p-3">
        <div
          role="tablist"
          aria-label={t.modeLabel}
          className="grid grid-cols-2 gap-1 rounded-md bg-slate-950 p-1"
        >
          <button
            type="button"
            role="tab"
            aria-selected={mode === 'web'}
            aria-controls={webPanelId}
            disabled={uploading}
            onClick={() => setMode('web')}
            className={`rounded px-2 py-1 text-[11px] font-medium transition focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-indigo-500 disabled:opacity-50 ${
              mode === 'web'
                ? 'bg-indigo-600 text-white shadow-xs'
                : 'text-slate-400 hover:text-slate-200'
            }`}
          >
            {t.tabWeb}
          </button>
          <button
            type="button"
            role="tab"
            aria-selected={mode === 'widget'}
            aria-controls={widgetPanelId}
            disabled={uploading}
            onClick={() => setMode('widget')}
            className={`rounded px-2 py-1 text-[11px] font-medium transition focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-indigo-500 disabled:opacity-50 ${
              mode === 'widget'
                ? 'bg-indigo-600 text-white shadow-xs'
                : 'text-slate-400 hover:text-slate-200'
            }`}
          >
            {t.tabWidget}
          </button>
        </div>

        {mode === 'web' ? (
          <div id={webPanelId} role="tabpanel" className="space-y-2.5">
            <div className="space-y-1">
              <label htmlFor={`${baseId}-web-kind`} className={LABEL_CLASS}>
                {t.provider}
              </label>
              <select
                id={`${baseId}-web-kind`}
                value={webKind}
                onChange={(e) => setWebKind(e.target.value)}
                className={INPUT_CLASS}
              >
                {WEB_PROVIDERS.map((provider) => (
                  <option key={provider.id} value={provider.id}>
                    {provider.label}
                  </option>
                ))}
              </select>
            </div>

            <div className="space-y-1">
              <label htmlFor={`${baseId}-web-url`} className={LABEL_CLASS}>
                {t.url}
              </label>
              <input
                id={`${baseId}-web-url`}
                type="url"
                value={rawUrl}
                onChange={(e) => {
                  const value = e.target.value;
                  setRawUrl(value);
                  if (!easy || !value.trim() || value.length > 8192) return;
                  for (const { id } of WEB_PROVIDERS) {
                    try {
                      buildEmbed(id, value.trim(), 10);
                      setWebKind(id);
                      break;
                    } catch { /* Try the next supported source locally. */ }
                  }
                }}
                placeholder={examples[webKind] ?? 'https://...'}
                autoComplete="off"
                className={INPUT_CLASS}
              />
            </div>

            <div hidden={easy} className={easy ? 'hidden' : 'grid grid-cols-2 gap-2'}>
              <div className="space-y-1">
                <label htmlFor={`${baseId}-slide-sec`} className={LABEL_CLASS}>
                  {t.slideSeconds}
                </label>
                <input
                  id={`${baseId}-slide-sec`}
                  type="number"
                  min={1}
                  max={3600}
                  step={1}
                  value={slideSecInput}
                  onChange={(e) => setSlideSecInput(e.target.value)}
                  className={INPUT_CLASS}
                />
              </div>

              <div className="space-y-1">
                <label htmlFor={`${baseId}-duration-sec`} className={LABEL_CLASS}>
                  {t.durationSeconds}
                </label>
                <input
                  id={`${baseId}-duration-sec`}
                  type="number"
                  min={1}
                  max={86400}
                  step={1}
                  value={durationSecInput}
                  onChange={(e) => setDurationSecInput(e.target.value)}
                  className={INPUT_CLASS}
                />
              </div>
            </div>

            {embedPreview.error ? (
              <p
                role="alert"
                className="rounded-md border border-rose-500/40 bg-rose-950/50 px-2.5 py-1.5 text-[11px] text-rose-300"
              >
                {easy ? (it ? 'Controlla il link pubblico e la sorgente scelta.' : 'Check the public link and selected source.') : embedPreview.error}
              </p>
            ) : null}

            {!validDurationSec ? (
              <p
                role="alert"
                className="rounded-md border border-rose-500/40 bg-rose-950/50 px-2.5 py-1.5 text-[11px] text-rose-300"
              >
                {t.invalidSeconds}
              </p>
            ) : null}

            {easy && <p role="status" className="text-xs text-indigo-200">
              {embedPreview.url ? (WEB_PROVIDERS.find(p => p.id === webKind)?.label + ' · 30 s') :
                (it ? 'Incolla un link pubblico. Riconosciamo la sorgente qui sul dispositivo.' : 'Paste a public link. The source is recognized on this device.')}
            </p>}
            {!easy && embedPreview.url ? (
              <div className="space-y-1">
                <span className="block text-[11px] font-medium text-slate-400">
                  {t.generatedUrl}
                </span>
                <output
                  aria-label={t.generatedUrl}
                  className="block rounded-md border border-slate-800 bg-slate-950 px-2.5 py-1.5 font-mono text-[11px] break-all text-indigo-300 select-all"
                >
                  {embedPreview.url}
                </output>
              </div>
            ) : null}

            <p className="rounded-md border border-amber-500/30 bg-amber-950/30 px-2.5 py-1.5 text-[11px] leading-relaxed text-amber-200/90">
              {t.webWarning}
            </p>

            <button
              type="button"
              onClick={handleAddWeb}
              disabled={!embedPreview.url || !validDurationSec || uploading}
              className={PRIMARY_BTN_CLASS}
            >
              {t.addToDraft}
            </button>
          </div>
        ) : (
          <div id={widgetPanelId} role="tabpanel" className="space-y-2.5">
            <div className="space-y-1">
              <label htmlFor={`${baseId}-widget-kind`} className={LABEL_CLASS}>
                {t.widgetType}
              </label>
              <select
                id={`${baseId}-widget-kind`}
                value={widgetKind}
                disabled={uploading}
                onChange={(e) => {
                  setWidgetKind(e.target.value as WidgetKind);
                  setUploadError(null);
                }}
                className={INPUT_CLASS}
              >
                <option value="countdown">{t.kindCountdown}</option>
                <option value="clocks">{t.kindClocks}</option>
                <option value="celebrations">{t.kindCelebrations}</option>
              </select>
            </div>

            <div className="space-y-1">
              <label htmlFor={`${baseId}-widget-title`} className={LABEL_CLASS}>
                {t.title}
              </label>
              <input
                id={`${baseId}-widget-title`}
                type="text"
                value={widgetTitle}
                disabled={uploading}
                onChange={(e) => setWidgetTitle(e.target.value)}
                placeholder={t.titlePlaceholder}
                className={INPUT_CLASS}
              />
            </div>

            {widgetKind === 'countdown' ? (
              <>
                <div className="space-y-1">
                  <label htmlFor={`${baseId}-widget-target`} className={LABEL_CLASS}>
                    {t.target}
                  </label>
                  <input
                    id={`${baseId}-widget-target`}
                    type="datetime-local"
                    value={targetLocal}
                    disabled={uploading}
                    onChange={(e) => setTargetLocal(e.target.value)}
                    className={INPUT_CLASS}
                  />
                </div>

                <div className="space-y-1">
                  <label htmlFor={`${baseId}-widget-endtext`} className={LABEL_CLASS}>
                    {t.endText}
                  </label>
                  <input
                    id={`${baseId}-widget-endtext`}
                    type="text"
                    value={endText}
                    disabled={uploading}
                    onChange={(e) => setEndText(e.target.value)}
                    placeholder={t.endTextPlaceholder}
                    className={INPUT_CLASS}
                  />
                </div>

                <div className="space-y-1">
                  <label htmlFor={`${baseId}-widget-repeat`} className={LABEL_CLASS}>
                    {t.repeat}
                  </label>
                  <select
                    id={`${baseId}-widget-repeat`}
                    value={repeat}
                    disabled={uploading}
                    onChange={(e) => setRepeat(e.target.value as RepeatMode)}
                    className={INPUT_CLASS}
                  >
                    <option value="none">{t.repeatNone}</option>
                    <option value="daily">{t.repeatDaily}</option>
                    <option value="weekly">{t.repeatWeekly}</option>
                  </select>
                </div>
              </>
            ) : null}

            {widgetKind === 'clocks' ? (
              <div className="space-y-1">
                <label htmlFor={`${baseId}-widget-zones`} className={LABEL_CLASS}>
                  {t.zones}
                </label>
                <input
                  id={`${baseId}-widget-zones`}
                  type="text"
                  value={zonesInput}
                  disabled={uploading}
                  onChange={(e) => setZonesInput(e.target.value)}
                  placeholder={t.zonesPlaceholder}
                  className={INPUT_CLASS}
                />
              </div>
            ) : null}

            {widgetKind === 'celebrations' ? (
              <div className="space-y-1">
                <label htmlFor={`${baseId}-widget-events`} className={LABEL_CLASS}>
                  {t.events}
                </label>
                <textarea
                  id={`${baseId}-widget-events`}
                  rows={3}
                  value={eventsInput}
                  disabled={uploading}
                  onChange={(e) => setEventsInput(e.target.value)}
                  placeholder={t.eventsPlaceholder}
                  className={`${INPUT_CLASS} resize-y font-mono`}
                />
              </div>
            ) : null}

            <div className="space-y-1.5">
              <div className="flex items-center justify-between">
                <span className="text-[11px] font-medium text-slate-400">{t.preview}</span>
                <button
                  type="button"
                  onClick={() => setShowPreview((prev) => !prev)}
                  className="rounded px-1.5 py-0.5 text-[11px] font-medium text-indigo-400 hover:text-indigo-300 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-indigo-500"
                >
                  {showPreview ? t.hidePreview : t.showPreview}
                </button>
              </div>

              {widgetPreview.error ? (
                <p
                  role="alert"
                  className="rounded-md border border-rose-500/40 bg-rose-950/50 px-2.5 py-1.5 text-[11px] text-rose-300"
                >
                  {widgetPreview.error}
                </p>
              ) : showPreview ? (
                <iframe
                  title={t.previewTitle}
                  sandbox="allow-scripts"
                  referrerPolicy="no-referrer"
                  srcDoc={widgetPreview.html}
                  className="h-36 w-full rounded-md border border-slate-700 bg-slate-950"
                />
              ) : null}
            </div>

            {uploadError ? (
              <p
                role="alert"
                className="rounded-md border border-rose-500/40 bg-rose-950/50 px-2.5 py-1.5 text-[11px] text-rose-300"
              >
                {uploadError}
              </p>
            ) : null}

            <button
              type="button"
              onClick={() => {
                void handleUploadWidget();
              }}
              disabled={uploading || Boolean(widgetPreview.error)}
              aria-busy={uploading}
              className={PRIMARY_BTN_CLASS}
            >
              {uploading ? t.uploading : t.createWidget}
            </button>
          </div>
        )}
      </div>
    </details>
  );
}
