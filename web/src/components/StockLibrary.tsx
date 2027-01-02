import { useEffect, useId, useRef, useState, type FormEvent } from 'react';
import { getStoredToken } from '../api';

type StockKind = 'photo' | 'video';
type StockOrientation = 'any' | 'landscape' | 'portrait';
type ImportStatus = 'idle' | 'importing' | 'imported' | 'error';

interface StockItem {
  provider: string;
  kind: StockKind;
  id: string;
  author: string;
  page: string;
  preview: string;
  width: number;
  height: number;
  token: string;
}

interface ProviderError {
  provider: string;
  message: string;
}

interface ItemImportState {
  status: ImportStatus;
  error?: string;
}

const MAX_RESULTS_PER_PROVIDER = 8;
const MIN_QUERY_LENGTH = 2;
const MAX_QUERY_LENGTH = 80;

const PROVIDER_LABELS: Record<string, string> = {
  pexels: 'Pexels',
  pixabay: 'Pixabay',
};

const PROVIDER_LICENSES: Record<string, string> = {
  pexels: 'https://www.pexels.com/license/',
  pixabay: 'https://pixabay.com/service/license-summary/',
};

const MIME_TO_EXT: Record<string, { mime: string; ext: string }> = {
  'image/jpeg': { mime: 'image/jpeg', ext: 'jpg' },
  'image/jpg': { mime: 'image/jpeg', ext: 'jpg' },
  'image/png': { mime: 'image/png', ext: 'png' },
  'image/webp': { mime: 'image/webp', ext: 'webp' },
  'image/gif': { mime: 'image/gif', ext: 'gif' },
  'image/avif': { mime: 'image/avif', ext: 'avif' },
  'video/mp4': { mime: 'video/mp4', ext: 'mp4' },
  'video/webm': { mime: 'video/webm', ext: 'webm' },
  'video/quicktime': { mime: 'video/quicktime', ext: 'mov' },
};

function formatProviderName(provider: string): string {
  const mapped = PROVIDER_LABELS[provider];
  if (mapped) {
    return mapped;
  }
  return provider.length > 0 ? provider.charAt(0).toUpperCase() + provider.slice(1) : provider;
}

function getAuthHeaders(includeJsonContentType = false): Record<string, string> {
  const headers: Record<string, string> = {};
  const token = getStoredToken();
  if (typeof token === 'string' && token.trim().length > 0) {
    headers.Authorization = `Bearer ${token.trim()}`;
  }
  if (includeJsonContentType) {
    headers['Content-Type'] = 'application/json';
  }
  return headers;
}

function safeExternalUrl(raw: string): string | null {
  const trimmed = raw.trim();
  if (!trimmed) {
    return null;
  }
  try {
    const parsed = new URL(trimmed);
    if (parsed.protocol === 'https:' && !parsed.username && !parsed.password && !parsed.port &&
      ['pexels.com','www.pexels.com','images.pexels.com','cdn.pixabay.com','pixabay.com','www.pixabay.com'].includes(parsed.hostname)) {
      return parsed.toString();
    }
    return null;
  } catch {
    return null;
  }
}

function isAbortError(err: unknown): boolean {
  if (err instanceof DOMException && err.name === 'AbortError') {
    return true;
  }
  return err instanceof Error && err.name === 'AbortError';
}

function itemKey(item: Pick<StockItem, 'provider' | 'kind' | 'id'>): string {
  return `${item.provider}:${item.kind}:${item.id}`;
}

function sanitizeFileSegment(value: string): string {
  const cleaned = value.trim().toLowerCase().replace(/[^a-z0-9_-]+/g, '');
  return cleaned || 'stock';
}

function resolveMimeAndExt(
  headerContentType: string | null,
  blobType: string,
  kind: StockKind,
): { mime: string; ext: string } {
  const candidates = [headerContentType ?? '', blobType];
  for (const raw of candidates) {
    const normalized = raw.split(';', 1)[0]?.trim().toLowerCase() ?? '';
    const match = MIME_TO_EXT[normalized];
    if (match) {
      return match;
    }
  }
  return kind === 'video'
    ? { mime: 'video/mp4', ext: 'mp4' }
    : { mime: 'image/jpeg', ext: 'jpg' };
}

function parseProviders(payload: unknown): string[] {
  if (!Array.isArray(payload)) {
    return [];
  }
  const seen = new Set<string>();
  const result: string[] = [];
  for (const entry of payload) {
    if (typeof entry !== 'string') {
      continue;
    }
    const normalized = entry.trim().toLowerCase();
    if (normalized.length > 0 && !seen.has(normalized)) {
      seen.add(normalized);
      result.push(normalized);
    }
  }
  return result;
}

function parseStockItems(
  payload: unknown,
  fallbackProvider: string,
  fallbackKind: StockKind,
): StockItem[] {
  if (!Array.isArray(payload)) {
    return [];
  }
  const items: StockItem[] = [];
  for (const raw of payload) {
    if (items.length >= MAX_RESULTS_PER_PROVIDER) {
      break;
    }
    if (!raw || typeof raw !== 'object') {
      continue;
    }
    const rec = raw as Record<string, unknown>;
    const id = typeof rec.id === 'string' ? rec.id.trim() : '';
    const token = typeof rec.token === 'string' ? rec.token.trim() : '';
    if (!id || !token) {
      continue;
    }
    const rawProvider =
      typeof rec.provider === 'string' && rec.provider.trim().length > 0
        ? rec.provider.trim().toLowerCase()
        : fallbackProvider;
    const rawKind: StockKind =
      rec.kind === 'photo' || rec.kind === 'video' ? rec.kind : fallbackKind;
    const author = typeof rec.author === 'string' ? rec.author.trim() : '';
    const page = typeof rec.page === 'string' ? rec.page.trim() : '';
    const preview = typeof rec.preview === 'string' ? rec.preview.trim() : '';
    const width =
      typeof rec.width === 'number' && Number.isFinite(rec.width) && rec.width > 0
        ? Math.round(rec.width)
        : 0;
    const height =
      typeof rec.height === 'number' && Number.isFinite(rec.height) && rec.height > 0
        ? Math.round(rec.height)
        : 0;

    items.push({
      provider: rawProvider,
      kind: rawKind,
      id,
      author,
      page,
      preview,
      width,
      height,
      token,
    });
  }
  return items;
}

function interleaveBuckets(buckets: StockItem[][]): StockItem[] {
  const merged: StockItem[] = [];
  const seen = new Set<string>();
  const maxLen = buckets.reduce((acc, list) => Math.max(acc, list.length), 0);
  for (let index = 0; index < maxLen; index += 1) {
    for (const list of buckets) {
      const candidate = list[index];
      if (!candidate) {
        continue;
      }
      const key = itemKey(candidate);
      if (!seen.has(key)) {
        seen.add(key);
        merged.push(candidate);
      }
    }
  }
  return merged;
}

async function readResponseError(res: Response, it: boolean): Promise<string> {
  if (res.status === 429) {
    return it
      ? 'Limite richieste raggiunto. Riprova più tardi.'
      : 'Rate limit reached. Please try again later.';
  }
  if (res.status === 401 || res.status === 403) {
    return it
      ? 'Accesso non autorizzato alla libreria stock.'
      : 'Not authorized to access stock media.';
  }
  try {
    const contentType = res.headers.get('content-type') ?? '';
    if (contentType.includes('application/json')) {
      const data: unknown = await res.json();
      if (data && typeof data === 'object') {
        const obj = data as Record<string, unknown>;
        const msg =
          typeof obj.error === 'string'
            ? obj.error.trim()
            : typeof obj.message === 'string'
              ? obj.message.trim()
              : '';
        if (msg) {
          return msg.slice(0, 180);
        }
      }
    } else {
      const text = (await res.text()).trim();
      if (text && !text.startsWith('<')) {
        return text.slice(0, 180);
      }
    }
  } catch {
    // Ignore parse errors and use status fallback.
  }
  return it ? `Errore server (HTTP ${res.status}).` : `Server error (HTTP ${res.status}).`;
}

export function StockLibrary({
  easy,
  it,
  save,
}: {
  easy: boolean;
  it: boolean;
  save: (file: File, tags: string[]) => Promise<void>;
}) {
  const headingId = useId();
  const panelId = useId();
  const queryInputId = useId();
  const kindSelectId = useId();
  const providerSelectId = useId();
  const orientationSelectId = useId();

  const [providers, setProviders] = useState<string[]>([]);
  const [providersLoaded, setProvidersLoaded] = useState(false);
  const [open, setOpen] = useState(false);

  const [query, setQuery] = useState('');
  const [kind, setKind] = useState<StockKind>('photo');
  const [selectedProvider, setSelectedProvider] = useState<string>('all');
  const [orientation, setOrientation] = useState<StockOrientation>('any');

  const [searching, setSearching] = useState(false);
  const [hasSearched, setHasSearched] = useState(false);
  const [validationError, setValidationError] = useState<string | null>(null);
  const [providerErrors, setProviderErrors] = useState<ProviderError[]>([]);
  const [items, setItems] = useState<StockItem[]>([]);
  const [importStates, setImportStates] = useState<Record<string, ItemImportState>>({});

  const mountedRef = useRef(true);
  const searchAbortRef = useRef<AbortController | null>(null);
  const searchSeqRef = useRef(0);
  const inFlightImportsRef = useRef<Set<string>>(new Set());
  const completedImportsRef = useRef<Set<string>>(new Set());

  useEffect(() => {
    mountedRef.current = true;
    const controller = new AbortController();

    async function loadProviders() {
      try {
        const res = await fetch('/api/v1/media/stock/providers', {
          method: 'GET',
          headers: getAuthHeaders(false),
          signal: controller.signal,
        });
        if (!res.ok) {
          if (mountedRef.current) {
            setProviders([]);
            setProvidersLoaded(true);
          }
          return;
        }
        const data: unknown = await res.json();
        const parsed = parseProviders(data);
        if (mountedRef.current) {
          setProviders(parsed);
          setProvidersLoaded(true);
        }
      } catch (err) {
        if (isAbortError(err)) {
          return;
        }
        if (mountedRef.current) {
          setProviders([]);
          setProvidersLoaded(true);
        }
      }
    }

    void loadProviders();

    return () => {
      mountedRef.current = false;
      controller.abort();
      searchAbortRef.current?.abort();
    };
  }, []);

  if (!providersLoaded || providers.length === 0) {
    return null;
  }

  const effectiveSelectedProvider =
    selectedProvider === 'all' || providers.includes(selectedProvider)
      ? selectedProvider
      : 'all';

  const providerListLabel = providers.map(formatProviderName).join(', ');
  const configuredLicenseLinks = providers
    .map((p) => {
      const url = PROVIDER_LICENSES[p];
      return url ? { provider: p, label: formatProviderName(p), url } : null;
    })
    .filter((entry): entry is { provider: string; label: string; url: string } => entry !== null);

  async function handleSearch(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();

    const trimmedQuery = query.trim();
    if (trimmedQuery.length < MIN_QUERY_LENGTH || trimmedQuery.length > MAX_QUERY_LENGTH) {
      setValidationError(
        it
          ? `Inserisci tra ${MIN_QUERY_LENGTH} e ${MAX_QUERY_LENGTH} caratteri per cercare.`
          : `Enter between ${MIN_QUERY_LENGTH} and ${MAX_QUERY_LENGTH} characters to search.`,
      );
      return;
    }

    setValidationError(null);

    const targetProviders = easy
      ? providers
      : effectiveSelectedProvider === 'all'
        ? providers
        : [effectiveSelectedProvider];
    const effectiveOrientation: StockOrientation = easy ? 'any' : orientation;
    const activeKind: StockKind = kind;

    searchAbortRef.current?.abort();
    const controller = new AbortController();
    searchAbortRef.current = controller;
    const seq = searchSeqRef.current + 1;
    searchSeqRef.current = seq;

    setSearching(true);
    setProviderErrors([]);

    const requests = targetProviders.map(async (provider) => {
      const res = await fetch('/api/v1/media/stock/search', {
        method: 'POST',
        headers: getAuthHeaders(true),
        body: JSON.stringify({
          provider,
          kind: activeKind,
          orientation: effectiveOrientation,
          query: trimmedQuery,
        }),
        signal: controller.signal,
      });

      if (!res.ok) {
        const message = await readResponseError(res, it);
        throw new Error(message);
      }

      const data: unknown = await res.json();
      return {
        provider,
        items: parseStockItems(data, provider, activeKind),
      };
    });

    const settled = await Promise.allSettled(requests);

    if (!mountedRef.current || controller.signal.aborted || searchSeqRef.current !== seq) {
      return;
    }

    const buckets: StockItem[][] = [];
    const errors: ProviderError[] = [];

    settled.forEach((outcome, index) => {
      const provider = targetProviders[index] ?? '';
      if (outcome.status === 'fulfilled') {
        buckets.push(outcome.value.items);
      } else if (!isAbortError(outcome.reason)) {
        const message =
          outcome.reason instanceof Error && outcome.reason.message
            ? outcome.reason.message
            : it
              ? 'Richiesta non riuscita.'
              : 'Request failed.';
        errors.push({ provider, message });
      }
    });

    setItems(interleaveBuckets(buckets));
    setProviderErrors(errors);
    setHasSearched(true);
    setSearching(false);
  }

  async function handleImport(item: StockItem) {
    const key = itemKey(item);
    if (inFlightImportsRef.current.has(key) || completedImportsRef.current.has(key)) {
      return;
    }

    inFlightImportsRef.current.add(key);
    setImportStates((prev) => ({
      ...prev,
      [key]: { status: 'importing' },
    }));

    try {
      const res = await fetch('/api/v1/media/stock/file', {
        method: 'POST',
        headers: getAuthHeaders(true),
        body: JSON.stringify({ token: item.token }),
      });

      if (!res.ok) {
        const message = await readResponseError(res, it);
        throw new Error(message);
      }

      const blob = await res.blob();
      if (blob.size === 0) {
        throw new Error(it ? 'File ricevuto vuoto.' : 'Downloaded file is empty.');
      }

      const { mime, ext } = resolveMimeAndExt(
        res.headers.get('content-type'),
        blob.type,
        item.kind,
      );
      const safeProvider = sanitizeFileSegment(item.provider);
      const safeId = sanitizeFileSegment(item.id);
      const filename = `${safeProvider}-${safeId}.${ext}`;
      const file = new File([blob], filename, { type: mime });

      const tags: string[] = [safeProvider, `${safeProvider}-${safeId}`];
      const authorTag = item.author.trim();
      if (authorTag.length > 0 && !tags.includes(authorTag)) {
        tags.push(authorTag);
      }

      await save(file, tags);

      completedImportsRef.current.add(key);
      if (mountedRef.current) {
        setImportStates((prev) => ({
          ...prev,
          [key]: { status: 'imported' },
        }));
      }
    } catch (err) {
      const message =
        err instanceof Error && err.message
          ? err.message
          : it
            ? 'Importazione non riuscita.'
            : 'Import failed.';
      if (mountedRef.current) {
        setImportStates((prev) => ({
          ...prev,
          [key]: { status: 'error', error: message },
        }));
      }
    } finally {
      inFlightImportsRef.current.delete(key);
    }
  }

  const allProvidersFailed = hasSearched && items.length === 0 && providerErrors.length > 0;
  const partialFailure = hasSearched && items.length > 0 && providerErrors.length > 0;

  return (
    <section
      aria-labelledby={headingId}
      className="rounded-xl border border-slate-200 bg-white shadow-xs dark:border-slate-800 dark:bg-slate-900"
    >
      <div className="flex items-center justify-between gap-3 px-4 py-3">
        <div className="min-w-0">
          <h2
            id={headingId}
            className="text-sm font-semibold text-slate-900 dark:text-slate-100"
          >
            {it ? 'Libreria Stock' : 'Stock Library'}
          </h2>
          <p className="truncate text-xs text-slate-500 dark:text-slate-400">
            {it
              ? `Foto e video da ${providerListLabel}`
              : `Photos and videos from ${providerListLabel}`}
          </p>
        </div>

        <button
          type="button"
          aria-expanded={open}
          aria-controls={panelId}
          onClick={() => setOpen((prev) => !prev)}
          className="inline-flex shrink-0 items-center gap-1.5 rounded-lg border border-slate-300 bg-slate-50 px-3 py-1.5 text-xs font-medium text-slate-700 transition hover:bg-slate-100 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-indigo-500 dark:border-slate-700 dark:bg-slate-800 dark:text-slate-200 dark:hover:bg-slate-700"
        >
          <span>{open ? (it ? 'Nascondi' : 'Hide') : it ? 'Apri' : 'Browse'}</span>
          <span aria-hidden="true" className="text-[10px] leading-none">
            {open ? '▲' : '▼'}
          </span>
        </button>
      </div>

      {open && (
        <div
          id={panelId}
          className="space-y-4 border-t border-slate-200 px-4 py-4 dark:border-slate-800"
        >
          <form onSubmit={(e) => void handleSearch(e)} noValidate className="space-y-3">
            <div className="grid grid-cols-1 gap-3 sm:grid-cols-12">
              <div className={easy ? 'sm:col-span-6' : 'sm:col-span-4'}>
                <label
                  htmlFor={queryInputId}
                  className="mb-1 block text-xs font-medium text-slate-700 dark:text-slate-300"
                >
                  {it ? 'Parola chiave' : 'Keyword'}
                </label>
                <input
                  id={queryInputId}
                  type="search"
                  value={query}
                  onChange={(e) => {
                    setQuery(e.target.value);
                    if (validationError) {
                      setValidationError(null);
                    }
                  }}
                  minLength={MIN_QUERY_LENGTH}
                  maxLength={MAX_QUERY_LENGTH}
                  placeholder={
                    it ? 'Es. caffè, negozio, tramonto…' : 'e.g. coffee, retail, sunset…'
                  }
                  className="w-full rounded-lg border border-slate-300 bg-white px-3 py-2 text-sm text-slate-900 placeholder:text-slate-400 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-indigo-500 dark:border-slate-700 dark:bg-slate-950 dark:text-slate-100"
                />
              </div>

              <div className={easy ? 'sm:col-span-3' : 'sm:col-span-2'}>
                <label
                  htmlFor={kindSelectId}
                  className="mb-1 block text-xs font-medium text-slate-700 dark:text-slate-300"
                >
                  {it ? 'Tipo' : 'Type'}
                </label>
                <select
                  id={kindSelectId}
                  value={kind}
                  onChange={(e) =>
                    setKind(e.target.value === 'video' ? 'video' : 'photo')
                  }
                  className="w-full rounded-lg border border-slate-300 bg-white px-3 py-2 text-sm text-slate-900 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-indigo-500 dark:border-slate-700 dark:bg-slate-950 dark:text-slate-100"
                >
                  <option value="photo">{it ? 'Foto' : 'Photos'}</option>
                  <option value="video">{it ? 'Video' : 'Videos'}</option>
                </select>
              </div>

              {!easy && (
                <>
                  <div className="sm:col-span-2">
                    <label
                      htmlFor={providerSelectId}
                      className="mb-1 block text-xs font-medium text-slate-700 dark:text-slate-300"
                    >
                      {it ? 'Fornitore' : 'Provider'}
                    </label>
                    <select
                      id={providerSelectId}
                      value={effectiveSelectedProvider}
                      onChange={(e) => setSelectedProvider(e.target.value)}
                      className="w-full rounded-lg border border-slate-300 bg-white px-3 py-2 text-sm text-slate-900 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-indigo-500 dark:border-slate-700 dark:bg-slate-950 dark:text-slate-100"
                    >
                      <option value="all">{it ? 'Tutti' : 'All'}</option>
                      {providers.map((provider) => (
                        <option key={provider} value={provider}>
                          {formatProviderName(provider)}
                        </option>
                      ))}
                    </select>
                  </div>

                  <div className="sm:col-span-2">
                    <label
                      htmlFor={orientationSelectId}
                      className="mb-1 block text-xs font-medium text-slate-700 dark:text-slate-300"
                    >
                      {it ? 'Orientamento' : 'Orientation'}
                    </label>
                    <select
                      id={orientationSelectId}
                      value={orientation}
                      onChange={(e) => {
                        const val = e.target.value;
                        if (val === 'landscape' || val === 'portrait' || val === 'any') {
                          setOrientation(val);
                        }
                      }}
                      className="w-full rounded-lg border border-slate-300 bg-white px-3 py-2 text-sm text-slate-900 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-indigo-500 dark:border-slate-700 dark:bg-slate-950 dark:text-slate-100"
                    >
                      <option value="any">{it ? 'Qualsiasi' : 'Any'}</option>
                      <option value="landscape">{it ? 'Orizzontale' : 'Landscape'}</option>
                      <option value="portrait">{it ? 'Verticale' : 'Portrait'}</option>
                    </select>
                  </div>
                </>
              )}

              <div className={easy ? 'flex items-end sm:col-span-3' : 'flex items-end sm:col-span-2'}>
                <button
                  type="submit"
                  disabled={searching}
                  className="w-full rounded-lg bg-indigo-600 px-4 py-2 text-sm font-medium text-white transition hover:bg-indigo-700 disabled:cursor-not-allowed disabled:opacity-60 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-indigo-500 focus-visible:ring-offset-2 dark:focus-visible:ring-offset-slate-900"
                >
                  {searching
                    ? it
                      ? 'Ricerca…'
                      : 'Searching…'
                    : it
                      ? 'Cerca'
                      : 'Search'}
                </button>
              </div>
            </div>

            {validationError && (
              <p
                role="alert"
                className="text-xs font-medium text-red-600 dark:text-red-400"
              >
                {validationError}
              </p>
            )}
          </form>

          <div className="rounded-lg border border-amber-200 bg-amber-50 px-3 py-2.5 text-xs text-amber-900 dark:border-amber-900/60 dark:bg-amber-950/40 dark:text-amber-200">
            <p>
              {it
                ? "Prima di importare, verifica i diritti d'uso: i contenuti stock sono soggetti alle licenze dei rispettivi fornitori (attenzione a marchi, persone riconoscibili e restrizioni commerciali)."
                : "Check usage rights before importing: stock media is subject to each provider's license (watch for trademarks, identifiable people, and commercial signage restrictions)."}
            </p>
            {configuredLicenseLinks.length > 0 && (
              <div className="mt-1.5 flex flex-wrap items-center gap-x-3 gap-y-1">
                <span className="font-medium">
                  {it ? 'Licenze:' : 'Licenses:'}
                </span>
                {configuredLicenseLinks.map((entry) => (
                  <a
                    key={entry.provider}
                    href={entry.url}
                    target="_blank"
                    rel="noopener noreferrer"
                    className="underline decoration-amber-600/60 underline-offset-2 hover:text-amber-950 dark:hover:text-amber-100"
                  >
                    {it ? `Licenza ${entry.label}` : `${entry.label} License`}
                  </a>
                ))}
              </div>
            )}
          </div>

          {(allProvidersFailed || partialFailure) && (
            <div
              role="alert"
              className={`rounded-lg border px-3 py-2.5 text-xs ${
                allProvidersFailed
                  ? 'border-red-200 bg-red-50 text-red-800 dark:border-red-900/60 dark:bg-red-950/40 dark:text-red-200'
                  : 'border-amber-200 bg-amber-50 text-amber-900 dark:border-amber-900/60 dark:bg-amber-950/40 dark:text-amber-200'
              }`}
            >
              <p className="font-medium">
                {allProvidersFailed
                  ? it
                    ? 'Ricerca non riuscita:'
                    : 'Search failed:'
                  : it
                    ? 'Risultati parziali — alcuni fornitori non hanno risposto:'
                    : 'Partial results — some providers failed:'}
              </p>
              <ul className="mt-1 list-disc space-y-0.5 pl-4">
                {providerErrors.map((err) => (
                  <li key={err.provider}>
                    <span className="font-medium">{formatProviderName(err.provider)}:</span>{' '}
                    {err.message}
                  </li>
                ))}
              </ul>
            </div>
          )}

          <div aria-live="polite" className="sr-only">
            {searching
              ? it
                ? 'Ricerca media stock in corso'
                : 'Searching stock media'
              : hasSearched
                ? it
                  ? `${items.length} risultati trovati`
                  : `${items.length} results found`
                : ''}
          </div>

          {!hasSearched && !searching && (
            <p className="text-xs text-slate-500 dark:text-slate-400">
              {it
                ? 'Inserisci una parola chiave e premi Cerca per visualizzare i risultati.'
                : 'Enter a keyword and click Search to browse stock media.'}
            </p>
          )}

          {hasSearched && !searching && items.length === 0 && providerErrors.length === 0 && (
            <p className="rounded-lg border border-dashed border-slate-200 px-4 py-6 text-center text-sm text-slate-500 dark:border-slate-800 dark:text-slate-400">
              {it
                ? 'Nessun risultato trovato per questa ricerca.'
                : 'No results found for this search.'}
            </p>
          )}

          {items.length > 0 && (
            <ul className="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-4">
              {items.map((item) => {
                const key = itemKey(item);
                const state = importStates[key] ?? { status: 'idle' as const };
                const isImported =
                  state.status === 'imported' || completedImportsRef.current.has(key);
                const isImporting = state.status === 'importing';
                const previewUrl = safeExternalUrl(item.preview);
                const pageUrl = safeExternalUrl(item.page);
                const providerLabel = formatProviderName(item.provider);
                const authorLabel =
                  item.author || (it ? 'Autore sconosciuto' : 'Unknown creator');
                const dimensionsLabel =
                  item.width > 0 && item.height > 0 ? `${item.width}×${item.height}` : null;
                const kindLabel =
                  item.kind === 'video'
                    ? 'Video'
                    : it
                      ? 'Foto'
                      : 'Photo';

                return (
                  <li
                    key={key}
                    className="flex flex-col overflow-hidden rounded-lg border border-slate-200 bg-slate-50/50 dark:border-slate-800 dark:bg-slate-950/50"
                  >
                    <div className="relative h-36 w-full overflow-hidden bg-slate-200 dark:bg-slate-800">
                      {previewUrl ? (
                        <img
                          src={previewUrl}
                          alt={
                            it
                              ? `${kindLabel} di ${authorLabel} su ${providerLabel}`
                              : `${kindLabel} by ${authorLabel} on ${providerLabel}`
                          }
                          loading="lazy"
                          decoding="async"
                          referrerPolicy="no-referrer"
                          className="h-full w-full object-cover"
                        />
                      ) : (
                        <div className="flex h-full w-full items-center justify-center text-xs text-slate-500 dark:text-slate-400">
                          {it ? 'Anteprima non disponibile' : 'Preview unavailable'}
                        </div>
                      )}

                      <div className="pointer-events-none absolute top-1.5 left-1.5 flex items-center gap-1">
                        <span className="rounded bg-slate-900/75 px-1.5 py-0.5 text-[10px] font-medium text-white">
                          {providerLabel}
                        </span>
                        <span className="rounded bg-slate-900/75 px-1.5 py-0.5 text-[10px] font-medium text-white">
                          {kindLabel}
                        </span>
                      </div>

                      {dimensionsLabel && (
                        <span className="pointer-events-none absolute right-1.5 bottom-1.5 rounded bg-slate-900/75 px-1.5 py-0.5 text-[10px] font-medium text-white">
                          {dimensionsLabel}
                        </span>
                      )}
                    </div>

                    <div className="flex flex-1 flex-col justify-between gap-2.5 p-2.5">
                      <div className="min-w-0 space-y-0.5 text-xs">
                        <p className="truncate text-slate-700 dark:text-slate-200">
                          <span className="text-slate-500 dark:text-slate-400">
                            {it ? 'di ' : 'by '}
                          </span>
                          {pageUrl ? (
                            <a
                              href={pageUrl}
                              target="_blank"
                              rel="noopener noreferrer"
                              className="font-medium text-indigo-400 underline-offset-2 hover:underline"
                            >
                              {authorLabel}
                            </a>
                          ) : (
                            <span className="font-medium">{authorLabel}</span>
                          )}
                        </p>
                        <div className="flex items-center justify-between gap-2 text-[11px] text-slate-500 dark:text-slate-400">
                          <span>{providerLabel}</span>
                          {pageUrl && (
                            <a
                              href={pageUrl}
                              target="_blank"
                              rel="noopener noreferrer"
                              className="underline decoration-slate-400/70 underline-offset-2 hover:text-slate-700 dark:hover:text-slate-200"
                            >
                              {it ? 'Pagina fonte' : 'Source page'}
                            </a>
                          )}
                        </div>
                      </div>

                      <div className="space-y-1.5">
                        {state.status === 'error' && state.error && (
                          <p
                            role="alert"
                            className="text-[11px] text-red-600 dark:text-red-400"
                          >
                            {state.error}
                          </p>
                        )}

                        <button
                          type="button"
                          disabled={isImporting || isImported}
                          onClick={() => void handleImport(item)}
                          aria-label={
                            isImported
                              ? it
                                ? `${authorLabel} già importato`
                                : `${authorLabel} already imported`
                              : it
                                ? `Importa ${kindLabel.toLowerCase()} di ${authorLabel} da ${providerLabel}`
                                : `Import ${kindLabel.toLowerCase()} by ${authorLabel} from ${providerLabel}`
                          }
                          className={`w-full rounded-md px-2.5 py-1.5 text-xs font-medium transition focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-indigo-500 ${
                            isImported
                              ? 'cursor-not-allowed border border-emerald-200 bg-emerald-50 text-emerald-700 dark:border-emerald-900/60 dark:bg-emerald-950/40 dark:text-emerald-300'
                              : 'bg-slate-900 text-white hover:bg-slate-800 disabled:cursor-not-allowed disabled:opacity-60 dark:bg-slate-100 dark:text-slate-900 dark:hover:bg-slate-200'
                          }`}
                        >
                          {isImporting
                            ? it
                              ? 'Importazione…'
                              : 'Importing…'
                            : isImported
                              ? it
                                ? 'Importato'
                                : 'Imported'
                              : state.status === 'error'
                                ? it
                                  ? 'Riprova importazione'
                                  : 'Retry import'
                                : it
                                  ? 'Importa'
                                  : 'Import'}
                        </button>
                      </div>
                    </div>
                  </li>
                );
              })}
            </ul>
          )}
        </div>
      )}
    </section>
  );
}
