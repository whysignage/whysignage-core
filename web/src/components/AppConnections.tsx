import { useCallback, useEffect, useId, useRef, useState } from 'react';
import type { SyntheticEvent } from 'react';
import { api } from '../api';

export interface AppConnection {
  id: string;
  name: string;
  kind: string;
  resource: string;
  target: string;
  last_status: string;
  last_sync_at: string;
}

export const resourceHints: Record<string, string> = {
  drive: 'Google Drive folder ID (creates a dedicated managed playlist)',
  onedrive: 'OneDrive folder ID or path (creates a dedicated managed playlist)',
  dropbox: 'Dropbox folder path, e.g. /Signage (creates a dedicated managed playlist)',
  instagram: '<ig_business_account_id> (digits, e.g. 17841400008460056)',
  facebook: '<page_id> (digits, e.g. 10150123456789012)',
  linkedin: '<organization_id> (digits, e.g. 2414183)',
  tiktok: 'me (authorized user videos via Display API v2)',
  monday: '<board_id> (digits, e.g. 1234567890)',
  notion: '<database_id> (UUID, e.g. 12345678-1234-1234-1234-123456789abc)',
  salesforce: '<my_domain> (subdomain of .my.salesforce.com, e.g. acme-corp)',
  jira: '<cloud_id>/<project_key> (UUID and uppercase key, e.g. 11111111-2222-3333-4444-555555555555/SIGN)',
  sharepoint: '<tenant>.sharepoint.com,<site_uuid>,<web_uuid> or <site_uuid> (e.g. contoso.sharepoint.com,11111111-1111-1111-1111-111111111111,22222222-2222-2222-2222-222222222222)',
  excel: '<drive_id>/<item_id>/<worksheet_name> (e.g. b!drive123/01ITEM456/KPIs)',
  outlook: 'me or calendar/<calendar_id> (e.g. me)',
  gcalendar: 'primary or <calendar_id> (e.g. primary or team@group.calendar.google.com)',
  powerbi: '<workspace_group_id> (UUID, e.g. f089354e-8366-4e18-aea3-4cb4a3a50b48)',
  tableau: '<pod>/<site_id> (Tableau Cloud pod and site UUID, e.g. eu-west-1a/11111111-2222-3333-4444-555555555555)',
  stocks: '<SYMBOL>[,<SYMBOL>...] (1-10 ticker symbols, e.g. AAPL,MSFT,NVDA)',
};

interface ProviderOption {
  readonly kind: string;
  readonly label: string;
  readonly isFolder: boolean;
}

const PROVIDERS: readonly ProviderOption[] = [
  { kind: 'drive', label: 'Google Drive', isFolder: true },
  { kind: 'onedrive', label: 'OneDrive', isFolder: true },
  { kind: 'dropbox', label: 'Dropbox', isFolder: true },
  { kind: 'instagram', label: 'Instagram', isFolder: false },
  { kind: 'facebook', label: 'Facebook', isFolder: false },
  { kind: 'linkedin', label: 'LinkedIn', isFolder: false },
  { kind: 'tiktok', label: 'TikTok', isFolder: false },
  { kind: 'monday', label: 'Monday.com', isFolder: false },
  { kind: 'notion', label: 'Notion', isFolder: false },
  { kind: 'salesforce', label: 'Salesforce', isFolder: false },
  { kind: 'jira', label: 'Jira', isFolder: false },
  { kind: 'sharepoint', label: 'SharePoint', isFolder: false },
  { kind: 'excel', label: 'Microsoft Excel', isFolder: false },
  { kind: 'outlook', label: 'Outlook', isFolder: false },
  { kind: 'gcalendar', label: 'Google Calendar', isFolder: false },
  { kind: 'powerbi', label: 'Power BI', isFolder: false },
  { kind: 'tableau', label: 'Tableau', isFolder: false },
  { kind: 'stocks', label: 'Stocks', isFolder: false },
];

const PROVIDER_BY_KIND = new Map<string, ProviderOption>(
  PROVIDERS.map((provider) => [provider.kind, provider]),
);

const DEFAULT_KIND = 'drive';

interface Copy {
  summaryTitle: string;
  summarySubtitle: string;
  countBadge: (count: number) => string;
  refreshList: string;
  loading: string;
  emptyList: string;
  sectionNewTitle: string;
  sectionListTitle: string;
  providerLabel: string;
  nameLabel: string;
  namePlaceholder: string;
  resourceLabel: string;
  resourcePlaceholder: string;
  tokenLabel: string;
  tokenPlaceholder: string;
  tokenHint: string;
  modeFolder: string;
  modeRows: string;
  saveButton: string;
  savingButton: string;
  syncButton: string;
  syncingButton: string;
  syncNowButton: string;
  disconnectButton: string;
  confirmDisconnectButton: string;
  disconnectingButton: string;
  cancelButton: string;
  disconnectConfirmMessage: string;
  postSavePrompt: (name: string) => string;
  dismissButton: string;
  statusLabel: string;
  targetLabel: string;
  lastSyncLabel: string;
  resourceFieldLabel: string;
  statusPending: string;
  targetPending: string;
  neverSynced: string;
  validationRequired: string;
  errorLoad: string;
  errorSave: string;
  errorSync: string;
  errorDelete: string;
  notifySaved: (name: string) => string;
  notifySynced: (name: string, count: number) => string;
  notifyDisconnected: (name: string) => string;
  disclosuresTitle: string;
  disclosures: readonly string[];
}

const IT_COPY: Copy = {
  summaryTitle: 'Connessioni App Esterne',
  summarySubtitle: 'Cartelle gestite ed elenchi DataBound con sincronizzazione controllata',
  countBadge: (count) => `${count} attive`,
  refreshList: 'Aggiorna elenco',
  loading: 'Caricamento connessioni…',
  emptyList: 'Nessuna connessione configurata.',
  sectionNewTitle: 'Nuova connessione',
  sectionListTitle: 'Connessioni configurate',
  providerLabel: 'Provider',
  nameLabel: 'Nome connessione',
  namePlaceholder: 'es. Cartella Lobby o KPI Vendite',
  resourceLabel: 'Risorsa',
  resourcePlaceholder: 'ID cartella, bacheca, calendario o simboli',
  tokenLabel: 'Token di accesso temporaneo',
  tokenPlaceholder: 'Inserisci il token (mascherato, mai salvato nel browser)',
  tokenHint: 'Il server conserva il token cifrato per le sincronizzazioni. Disconnetti per rimuoverlo.',
  modeFolder: 'Playlist gestita dedicata',
  modeRows: 'Elenco righe DataBound',
  saveButton: 'Salva connessione',
  savingButton: 'Salvataggio…',
  syncButton: 'Sincronizza',
  syncingButton: 'Sincronizzazione…',
  syncNowButton: 'Sincronizza ora',
  disconnectButton: 'Disconnetti',
  confirmDisconnectButton: 'Conferma disconnessione',
  disconnectingButton: 'Disconnessione…',
  cancelButton: 'Annulla',
  disconnectConfirmMessage:
    'Confermare la disconnessione? I dati già importati verranno mantenuti nel workspace.',
  postSavePrompt: (name) =>
    `Connessione "${name}" salvata. Avvia la sincronizzazione esplicita quando sei pronto.`,
  dismissButton: 'Chiudi avviso',
  statusLabel: 'Stato',
  targetLabel: 'Destinazione',
  lastSyncLabel: 'Ultima sincronizzazione',
  resourceFieldLabel: 'Risorsa',
  statusPending: 'In attesa',
  targetPending: 'In attesa di prima sincronizzazione',
  neverSynced: 'Mai',
  validationRequired: 'Inserisci un nome, risorsa e token di accesso prima di salvare.',
  errorLoad: 'Impossibile caricare le connessioni. Riprova più tardi.',
  errorSave: 'Impossibile salvare la connessione. Verifica provider, account autorizzato e token.',
  errorSync: 'Sincronizzazione non riuscita. Il token potrebbe essere scaduto o non autorizzato.',
  errorDelete: 'Impossibile disconnettere la connessione selezionata.',
  notifySaved: (name) =>
    `Connessione "${name}" salvata. Esegui la sincronizzazione esplicita per importare i dati.`,
  notifySynced: (name, count) =>
    `Sincronizzazione completata per "${name}": ${count} elementi importati.`,
  notifyDisconnected: (name) =>
    `Connessione "${name}" disconnessa. I dati già importati sono stati mantenuti.`,
  disclosuresTitle: 'Note operative e sicurezza',
  disclosures: [
    'I token di accesso hanno una scadenza e richiedono rinnovo; il campo token è privato, mascherato, transitorio e non viene mai salvato in URL o localStorage.',
    'Richiede un account autorizzato con i permessi adeguati; alcuni provider richiedono piani cloud o API dedicati.',
    'Sincronizzazione automatica periodica ogni 30 minuti, oltre alla sincronizzazione manuale esplicita dopo il salvataggio.',
    'I dati importati sono visibili nel workspace, richiedono revisione manuale prima dell’assegnazione agli schermi e non assegnano schermi senza consenso. Gli schermi già collegati ricevono gli aggiornamenti automaticamente.',
    'Le cartelle (Google Drive, OneDrive, Dropbox) creano una playlist gestita dedicata; gli altri provider producono elenchi di righe DataBound, non dashboard interattive.',
  ],
};

const EN_COPY: Copy = {
  summaryTitle: 'External App Connections',
  summarySubtitle: 'Managed folder playlists and DataBound row lists with controlled sync',
  countBadge: (count) => `${count} active`,
  refreshList: 'Refresh list',
  loading: 'Loading connections…',
  emptyList: 'No app connections configured yet.',
  sectionNewTitle: 'New connection',
  sectionListTitle: 'Configured connections',
  providerLabel: 'Provider',
  nameLabel: 'Connection name',
  namePlaceholder: 'e.g. Lobby Media Folder or Sales KPIs',
  resourceLabel: 'Resource',
  resourcePlaceholder: 'Folder ID, board ID, calendar ID, or symbols',
  tokenLabel: 'Transient access token',
  tokenPlaceholder: 'Enter token (masked, never stored in browser)',
  tokenHint: 'The server stores an encrypted token for scheduled sync. Disconnect to remove it.',
  modeFolder: 'Dedicated managed playlist',
  modeRows: 'DataBound row list',
  saveButton: 'Save connection',
  savingButton: 'Saving…',
  syncButton: 'Sync',
  syncingButton: 'Syncing…',
  syncNowButton: 'Sync now',
  disconnectButton: 'Disconnect',
  confirmDisconnectButton: 'Confirm disconnect',
  disconnectingButton: 'Disconnecting…',
  cancelButton: 'Cancel',
  disconnectConfirmMessage:
    'Confirm disconnect? Previously imported data will be kept in the workspace.',
  postSavePrompt: (name) =>
    `Connection "${name}" saved. Run explicit sync when ready to import data.`,
  dismissButton: 'Dismiss',
  statusLabel: 'Status',
  targetLabel: 'Target',
  lastSyncLabel: 'Last sync',
  resourceFieldLabel: 'Resource',
  statusPending: 'Pending',
  targetPending: 'Pending first sync',
  neverSynced: 'Never',
  validationRequired: 'Please enter a connection name, resource and access token before saving.',
  errorLoad: 'Unable to load app connections. Please try again.',
  errorSave: 'Unable to save connection. Verify provider, authorized account, and token.',
  errorSync: 'Sync failed. The access token may have expired or lack permissions.',
  errorDelete: 'Unable to disconnect the selected connection.',
  notifySaved: (name) =>
    `Connection "${name}" saved. Trigger explicit sync to import data.`,
  notifySynced: (name, count) =>
    `Sync completed for "${name}": ${count} items imported.`,
  notifyDisconnected: (name) =>
    `Disconnected "${name}". Previously imported data was kept.`,
  disclosuresTitle: 'Operational & security notes',
  disclosures: [
    'Access tokens expire and must be renewed; the token input is private, masked, transient, and never stored in URLs or localStorage.',
    'Requires an authorized account with read access; some providers require paid cloud or API plans.',
    'Automatic periodic sync runs every 30 minutes, alongside explicit manual sync after saving.',
    'Imported data is workspace-visible, requires manual review before assigning displays, and does not assign displays without consent. Already linked screens receive updates automatically.',
    'Folders (Google Drive, OneDrive, Dropbox) create a dedicated managed playlist; other providers produce DataBound row lists, not interactive dashboards.',
  ],
};

function getStatusClasses(status: string): string {
  const normalized = status.trim().toLowerCase();
  if (
    normalized === 'ok' ||
    normalized === 'synced' ||
    normalized === 'success' ||
    normalized === 'ready'
  ) {
    return 'border-emerald-700/60 bg-emerald-950/70 text-emerald-300';
  }
  if (
    normalized.includes('err') ||
    normalized.includes('fail') ||
    normalized.includes('expir') ||
    normalized.includes('unauth')
  ) {
    return 'border-rose-700/60 bg-rose-950/70 text-rose-300';
  }
  return 'border-slate-700 bg-slate-800/90 text-slate-300';
}

function formatSyncTime(value: string, isIt: boolean, fallback: string): string {
  const trimmed = value.trim();
  if (!trimmed) {
    return fallback;
  }
  const parsed = new Date(trimmed);
  if (Number.isNaN(parsed.getTime())) {
    return trimmed;
  }
  return parsed.toLocaleString(isIt ? 'it-IT' : 'en-US');
}

export function AppConnections({
  lang,
  onRefresh,
  onNotify,
}: {
  lang: string;
  onRefresh: () => Promise<void>;
  onNotify: (s: string) => void;
}) {
  const isIt = lang.trim().toLowerCase().startsWith('it');
  const t = isIt ? IT_COPY : EN_COPY;

  const idPrefix = useId();
  const providerId = `${idPrefix}-provider`;
  const nameId = `${idPrefix}-name`;
  const resourceId = `${idPrefix}-resource`;
  const resourceHintId = `${idPrefix}-resource-hint`;
  const tokenId = `${idPrefix}-token`;
  const tokenHintId = `${idPrefix}-token-hint`;

  const mountedRef = useRef(true);
  const openRef = useRef(false);
  const loadSeqRef = useRef(0);

  const [isOpen, setIsOpen] = useState(false);
  const [hasLoaded, setHasLoaded] = useState(false);
  const [connections, setConnections] = useState<AppConnection[]>([]);
  const [loading, setLoading] = useState(false);
  const [saving, setSaving] = useState(false);
  const [syncingId, setSyncingId] = useState<string | null>(null);
  const [deletingId, setDeletingId] = useState<string | null>(null);
  const [confirmDeleteId, setConfirmDeleteId] = useState<string | null>(null);
  const [justCreated, setJustCreated] = useState<AppConnection | null>(null);
  const [errorMessage, setErrorMessage] = useState<string | null>(null);

  const [kind, setKind] = useState<string>(DEFAULT_KIND);
  const [name, setName] = useState<string>('');
  const [resource, setResource] = useState<string>('');
  const [token, setToken] = useState<string>('');

  useEffect(() => {
    mountedRef.current = true;
    return () => {
      mountedRef.current = false;
    };
  }, []);

  const loadConnections = useCallback(async () => {
    const seq = ++loadSeqRef.current;
    setLoading(true);
    setErrorMessage(null);
    try {
      const items = await api.listAppConnections();
      if (!mountedRef.current || seq !== loadSeqRef.current) {
        return;
      }
      setConnections(Array.isArray(items) ? items : []);
      setHasLoaded(true);
    } catch {
      if (!mountedRef.current || seq !== loadSeqRef.current) {
        return;
      }
      setErrorMessage(t.errorLoad);
      onNotify(t.errorLoad);
    } finally {
      if (mountedRef.current && seq === loadSeqRef.current) {
        setLoading(false);
      }
    }
  }, [onNotify, t.errorLoad]);

  const handleToggle = useCallback(
    (event: SyntheticEvent<HTMLDetailsElement>) => {
      const nextOpen = event.currentTarget.open;
      if (nextOpen === openRef.current) return;
      openRef.current = nextOpen;
      setIsOpen(nextOpen);
      if (nextOpen) {
        void loadConnections();
      } else {
        setToken('');
        setConfirmDeleteId(null);
      }
    },
    [loadConnections],
  );

  const handleSave = useCallback(async () => {
    const trimmedName = name.trim();
    const trimmedToken = token.trim();
    const trimmedResource = resource.trim();

    if (!trimmedName || !trimmedToken || !trimmedResource) {
      setErrorMessage(t.validationRequired);
      return;
    }

    setSaving(true);
    setErrorMessage(null);

    try {
      const created = await api.createAppConnection({
        kind,
        name: trimmedName,
        token: trimmedToken,
        resource: trimmedResource,
      });

      if (!mountedRef.current) {
        return;
      }

      setToken('');
      setName('');
      setResource('');
      setJustCreated(created);
      setConnections((prev) => [created, ...prev.filter((item) => item.id !== created.id)]);
      setHasLoaded(true);
      onNotify(t.notifySaved(created.name));

      try {
        await onRefresh();
      } catch {
        // Keep safe error handling without leaking raw refresh errors.
      }
    } catch {
      if (!mountedRef.current) {
        return;
      }
      setErrorMessage(t.errorSave);
      onNotify(t.errorSave);
    } finally {
      if (mountedRef.current) {
        setSaving(false);
      }
    }
  }, [kind, name, onNotify, onRefresh, resource, t, token]);

  const handleSync = useCallback(
    async (connection: AppConnection) => {
      setSyncingId(connection.id);
      setErrorMessage(null);
      try {
        const result = await api.syncAppConnection(connection.id);
        if (!mountedRef.current) {
          return;
        }
        setJustCreated((prev) => (prev && prev.id === connection.id ? null : prev));
        onNotify(t.notifySynced(connection.name, result.count));
        await loadConnections();
        try {
          await onRefresh();
        } catch {
          // Keep safe error handling without leaking raw refresh errors.
        }
      } catch {
        if (!mountedRef.current) {
          return;
        }
        setErrorMessage(t.errorSync);
        onNotify(t.errorSync);
      } finally {
        if (mountedRef.current) {
          setSyncingId(null);
        }
      }
    },
    [loadConnections, onNotify, onRefresh, t],
  );

  const handleConfirmDelete = useCallback(
    async (connection: AppConnection) => {
      setDeletingId(connection.id);
      setErrorMessage(null);
      try {
        await api.deleteAppConnection(connection.id);
        if (!mountedRef.current) {
          return;
        }
        setConfirmDeleteId(null);
        setJustCreated((prev) => (prev && prev.id === connection.id ? null : prev));
        setConnections((prev) => prev.filter((item) => item.id !== connection.id));
        onNotify(t.notifyDisconnected(connection.name));
        try {
          await onRefresh();
        } catch {
          // Keep safe error handling without leaking raw refresh errors.
        }
      } catch {
        if (!mountedRef.current) {
          return;
        }
        setErrorMessage(t.errorDelete);
        onNotify(t.errorDelete);
      } finally {
        if (mountedRef.current) {
          setDeletingId(null);
        }
      }
    },
    [onNotify, onRefresh, t],
  );

  const selectedProvider = PROVIDER_BY_KIND.get(kind);
  const currentResourceHint = resourceHints[kind] ?? '';

  return (
    <details
      onToggle={handleToggle}
      className="rounded-xl border border-slate-700/80 bg-slate-900/95 text-slate-100 shadow-sm"
    >
      <summary className="flex cursor-pointer list-none flex-wrap items-center justify-between gap-2 rounded-xl px-4 py-3 text-sm font-semibold text-slate-100 transition-colors hover:bg-slate-800/70 focus:outline-none focus-visible:ring-2 focus-visible:ring-indigo-500">
        <div className="min-w-0">
          <div className="flex items-center gap-2">
            <span className="inline-block h-2 w-2 rounded-full bg-indigo-400" aria-hidden="true" />
            <span>{t.summaryTitle}</span>
          </div>
          <p className="mt-0.5 text-xs font-normal text-slate-400">{t.summarySubtitle}</p>
        </div>
        <div className="flex items-center gap-2">
          {hasLoaded ? (
            <span className="rounded-full border border-indigo-500/40 bg-indigo-950/70 px-2.5 py-0.5 text-xs font-medium text-indigo-200">
              {t.countBadge(connections.length)}
            </span>
          ) : null}
          <span className="text-xs text-slate-400" aria-hidden="true">
            {isOpen ? '▲' : '▼'}
          </span>
        </div>
      </summary>

      <div className="space-y-4 border-t border-slate-800 px-4 py-4">
        <div className="rounded-lg border border-indigo-500/30 bg-indigo-950/30 p-3 text-xs text-slate-300">
          <p className="font-semibold text-indigo-200">{t.disclosuresTitle}</p>
          <ul className="mt-1.5 list-disc space-y-1 pl-4 text-slate-300/95">
            {t.disclosures.map((item) => (
              <li key={item}>{item}</li>
            ))}
          </ul>
        </div>

        {errorMessage ? (
          <div
            role="alert"
            className="rounded-lg border border-rose-700/60 bg-rose-950/60 px-3 py-2 text-xs text-rose-200"
          >
            {errorMessage}
          </div>
        ) : null}

        {justCreated ? (
          <div
            aria-live="polite"
            className="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-indigo-500/50 bg-indigo-950/50 px-3 py-2.5 text-xs text-indigo-100"
          >
            <span>{t.postSavePrompt(justCreated.name)}</span>
            <div className="flex items-center gap-2">
              <button
                type="button"
                disabled={syncingId !== null}
                onClick={() => {
                  void handleSync(justCreated);
                }}
                className="rounded-lg bg-indigo-600 px-3 py-1.5 text-xs font-medium text-white transition-colors hover:bg-indigo-500 disabled:cursor-not-allowed disabled:opacity-50"
              >
                {syncingId === justCreated.id ? t.syncingButton : t.syncNowButton}
              </button>
              <button
                type="button"
                onClick={() => setJustCreated(null)}
                className="rounded-lg border border-slate-700 bg-slate-800/80 px-2.5 py-1.5 text-xs font-medium text-slate-300 transition-colors hover:bg-slate-700"
              >
                {t.dismissButton}
              </button>
            </div>
          </div>
        ) : null}

        <div className="space-y-3 rounded-lg border border-slate-800 bg-slate-950/60 p-3">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <h3 className="text-xs font-semibold uppercase tracking-wide text-slate-300">
              {t.sectionNewTitle}
            </h3>
            <span className="rounded-full border border-slate-700 bg-slate-900 px-2.5 py-0.5 text-[11px] font-medium text-indigo-300">
              {selectedProvider?.isFolder ? t.modeFolder : t.modeRows}
            </span>
          </div>

          <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
            <div className="space-y-1">
              <label htmlFor={providerId} className="block text-xs font-medium text-slate-300">
                {t.providerLabel}
              </label>
              <select
                id={providerId}
                value={kind}
                onChange={(e) => setKind(e.target.value)}
                disabled={saving}
                className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 text-xs text-slate-100 focus:border-indigo-500 focus:outline-none focus:ring-1 focus:ring-indigo-500 disabled:opacity-50"
              >
                {PROVIDERS.map((provider) => (
                  <option key={provider.kind} value={provider.kind}>
                    {provider.label}
                  </option>
                ))}
              </select>
            </div>

            <div className="space-y-1">
              <label htmlFor={nameId} className="block text-xs font-medium text-slate-300">
                {t.nameLabel}
              </label>
              <input
                id={nameId}
                type="text"
                value={name}
                onChange={(e) => setName(e.target.value)}
                placeholder={t.namePlaceholder}
                disabled={saving}
                autoComplete="off"
                className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 text-xs text-slate-100 placeholder-slate-500 focus:border-indigo-500 focus:outline-none focus:ring-1 focus:ring-indigo-500 disabled:opacity-50"
              />
            </div>

            <div className="space-y-1">
              <label htmlFor={resourceId} className="block text-xs font-medium text-slate-300">
                {t.resourceLabel}
              </label>
              <input
                id={resourceId}
                type="text"
                value={resource}
                onChange={(e) => setResource(e.target.value)}
                placeholder={currentResourceHint || t.resourcePlaceholder}
                aria-describedby={currentResourceHint ? resourceHintId : undefined}
                disabled={saving}
                autoComplete="off"
                className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 text-xs text-slate-100 placeholder-slate-500 focus:border-indigo-500 focus:outline-none focus:ring-1 focus:ring-indigo-500 disabled:opacity-50"
              />
              {currentResourceHint ? (
                <p id={resourceHintId} className="text-[11px] text-slate-400">
                  {currentResourceHint}
                </p>
              ) : null}
            </div>

            <div className="space-y-1">
              <label htmlFor={tokenId} className="block text-xs font-medium text-slate-300">
                {t.tokenLabel}
              </label>
              <input
                id={tokenId}
                type="password"
                value={token}
                onChange={(e) => setToken(e.target.value)}
                placeholder={t.tokenPlaceholder}
                aria-describedby={tokenHintId}
                disabled={saving}
                autoComplete="off"
                autoCorrect="off"
                autoCapitalize="off"
                spellCheck={false}
                className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 text-xs text-slate-100 placeholder-slate-500 focus:border-indigo-500 focus:outline-none focus:ring-1 focus:ring-indigo-500 disabled:opacity-50"
              />
              <p id={tokenHintId} className="text-[11px] text-slate-400">
                {t.tokenHint}
              </p>
            </div>
          </div>

          <div className="flex flex-wrap items-center justify-end gap-2 pt-1">
            <button
              type="button"
              disabled={saving}
              onClick={() => {
                void handleSave();
              }}
              className="rounded-lg bg-indigo-600 px-3.5 py-2 text-xs font-medium text-white transition-colors hover:bg-indigo-500 disabled:cursor-not-allowed disabled:opacity-50"
            >
              {saving ? t.savingButton : t.saveButton}
            </button>
          </div>
        </div>

        <div className="space-y-2.5">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <h3 className="text-xs font-semibold uppercase tracking-wide text-slate-300">
              {t.sectionListTitle}
            </h3>
            <button
              type="button"
              disabled={loading}
              onClick={() => {
                void loadConnections();
              }}
              className="rounded-lg border border-slate-700 bg-slate-800/80 px-2.5 py-1 text-xs font-medium text-slate-200 transition-colors hover:bg-slate-700 disabled:cursor-not-allowed disabled:opacity-50"
            >
              {loading ? t.loading : t.refreshList}
            </button>
          </div>

          {loading && connections.length === 0 ? (
            <p className="rounded-lg border border-slate-800 bg-slate-950/60 px-3 py-3 text-xs text-slate-400">
              {t.loading}
            </p>
          ) : connections.length === 0 ? (
            <p className="rounded-lg border border-slate-800 bg-slate-950/60 px-3 py-3 text-xs text-slate-400">
              {t.emptyList}
            </p>
          ) : (
            <ul className="space-y-2">
              {connections.map((conn) => {
                const provider = PROVIDER_BY_KIND.get(conn.kind);
                const isSyncing = syncingId === conn.id;
                const isDeleting = deletingId === conn.id;
                const isConfirming = confirmDeleteId === conn.id;
                const statusText = conn.last_status.trim() || t.statusPending;
                const targetText = conn.target.trim() || t.targetPending;
                const syncText = formatSyncTime(conn.last_sync_at, isIt, t.neverSynced);

                return (
                  <li
                    key={conn.id}
                    className="rounded-lg border border-slate-800 bg-slate-950/75 p-3 text-xs"
                  >
                    <div className="flex flex-col gap-2 sm:flex-row sm:items-start sm:justify-between">
                      <div className="min-w-0 space-y-1">
                        <div className="flex flex-wrap items-center gap-1.5">
                          <span className="font-semibold text-slate-100">{conn.name}</span>
                          <span className="rounded border border-slate-700 bg-slate-900 px-1.5 py-0.5 text-[11px] text-slate-300">
                            {provider?.label ?? conn.kind}
                          </span>
                          <span className="rounded border border-indigo-500/30 bg-indigo-950/50 px-1.5 py-0.5 text-[11px] text-indigo-200">
                            {provider?.isFolder ? t.modeFolder : t.modeRows}
                          </span>
                          <span
                            className={`rounded border px-1.5 py-0.5 text-[11px] font-medium ${getStatusClasses(conn.last_status)}`}
                          >
                            {t.statusLabel}: {statusText}
                          </span>
                        </div>

                        <div className="flex flex-wrap gap-x-4 gap-y-1 text-[11px] text-slate-400">
                          <span>
                            <strong className="font-medium text-slate-300">{t.targetLabel}:</strong>{' '}
                            {targetText}
                          </span>
                          <span>
                            <strong className="font-medium text-slate-300">
                              {t.lastSyncLabel}:
                            </strong>{' '}
                            {syncText}
                          </span>
                          {conn.resource.trim() ? (
                            <span>
                              <strong className="font-medium text-slate-300">
                                {t.resourceFieldLabel}:
                              </strong>{' '}
                              {conn.resource}
                            </span>
                          ) : null}
                        </div>
                      </div>

                      <div className="flex flex-wrap items-center gap-2">
                        <button
                          type="button"
                          disabled={isSyncing || isDeleting}
                          onClick={() => {
                            void handleSync(conn);
                          }}
                          className="rounded-lg border border-indigo-500/50 bg-indigo-950/60 px-2.5 py-1.5 text-xs font-medium text-indigo-200 transition-colors hover:bg-indigo-900/70 disabled:cursor-not-allowed disabled:opacity-50"
                        >
                          {isSyncing ? t.syncingButton : t.syncButton}
                        </button>
                        {!isConfirming ? (
                          <button
                            type="button"
                            disabled={isSyncing || isDeleting}
                            onClick={() => setConfirmDeleteId(conn.id)}
                            className="rounded-lg border border-slate-700 bg-slate-800/80 px-2.5 py-1.5 text-xs font-medium text-slate-300 transition-colors hover:border-rose-500/60 hover:text-rose-200 disabled:cursor-not-allowed disabled:opacity-50"
                          >
                            {t.disconnectButton}
                          </button>
                        ) : null}
                      </div>
                    </div>

                    {isConfirming ? (
                      <div className="mt-2.5 flex flex-wrap items-center justify-between gap-2 rounded-lg border border-rose-700/50 bg-rose-950/40 px-3 py-2 text-xs text-rose-100">
                        <span>{t.disconnectConfirmMessage}</span>
                        <div className="flex items-center gap-2">
                          <button
                            type="button"
                            disabled={isDeleting}
                            onClick={() => {
                              void handleConfirmDelete(conn);
                            }}
                            className="rounded-lg bg-rose-600 px-2.5 py-1 text-xs font-medium text-white transition-colors hover:bg-rose-500 disabled:cursor-not-allowed disabled:opacity-50"
                          >
                            {isDeleting ? t.disconnectingButton : t.confirmDisconnectButton}
                          </button>
                          <button
                            type="button"
                            disabled={isDeleting}
                            onClick={() => setConfirmDeleteId(null)}
                            className="rounded-lg border border-slate-700 bg-slate-900 px-2.5 py-1 text-xs font-medium text-slate-200 transition-colors hover:bg-slate-800 disabled:cursor-not-allowed disabled:opacity-50"
                          >
                            {t.cancelButton}
                          </button>
                        </div>
                      </div>
                    ) : null}
                  </li>
                );
              })}
            </ul>
          )}
        </div>
      </div>
    </details>
  );
}
