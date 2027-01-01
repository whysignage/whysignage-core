import { ConfirmAction, FilterSummary, SearchField } from './ManagementControls';
import React, { useEffect, useRef, useState } from 'react';
import {
  BadgeCheck,
  CalendarClock,
  Database,
  Download,
  Layers,
  Play,
  RefreshCw,
  Settings,
  ShieldCheck,
  Trash2,
  X,
} from 'lucide-react';
import { api } from '../api';
import { useI18n } from '../i18n';
import type { CatalogPlugin, DeviceGroup, InstalledPlugin, StagedPluginUpdate } from '../types';
import { ModalDialog } from './ModalDialog';

function parsePluginManifestMeta(manifestJson?: string, fallback?: Record<string, unknown>) {
  let manifest: Record<string, unknown> | undefined = fallback;
  if (manifestJson) {
    try {
      manifest = JSON.parse(manifestJson) as Record<string, unknown>;
    } catch {
      // ignore invalid JSON
    }
  }
  const layerMap = (manifest?.layers as Record<string, unknown> | undefined) || {};
  const layers: string[] = [];
  if (layerMap.dashboard_ui) layers.push('Dashboard UI');
  if (layerMap.client_widget) layers.push('Client Widget');
  if (layerMap.server_hook) layers.push('Server Hook');
  if (layerMap.backend_wasm || layerMap.wasm_module) layers.push('WASM');
  const permissions = Array.isArray(manifest?.permissions)
    ? manifest!.permissions.filter((v): v is string => typeof v === 'string')
    : [];
  return { layers, permissions };
}

function parseSemver(raw: string): { core: number[]; pre: string[] } | null {
  const cleaned = raw.trim().replace(/^v/i, '').split('+')[0];
  if (!cleaned) return null;
  const dashIdx = cleaned.indexOf('-');
  const coreStr = dashIdx >= 0 ? cleaned.slice(0, dashIdx) : cleaned;
  const preStr = dashIdx >= 0 ? cleaned.slice(dashIdx + 1) : '';
  const coreParts = coreStr.split('.');
  if (coreParts.length === 0) return null;
  const core: number[] = [];
  for (const part of coreParts) {
    if (!/^\d+$/.test(part)) return null;
    core.push(Number(part));
  }
  return { core, pre: preStr ? preStr.split('.') : [] };
}

function isNewerVersion(candidate: string, current: string): boolean {
  const cand = parseSemver(candidate);
  const curr = parseSemver(current);
  if (!cand || !curr) return false;
  const len = Math.max(cand.core.length, curr.core.length);
  for (let i = 0; i < len; i++) {
    const a = cand.core[i] ?? 0;
    const b = curr.core[i] ?? 0;
    if (a !== b) return a > b;
  }
  if (cand.pre.length === 0 && curr.pre.length === 0) return false;
  if (cand.pre.length === 0) return true;
  if (curr.pre.length === 0) return false;
  const preLen = Math.max(cand.pre.length, curr.pre.length);
  for (let i = 0; i < preLen; i++) {
    const a = cand.pre[i];
    const b = curr.pre[i];
    if (a === undefined) return false;
    if (b === undefined) return true;
    if (a === b) continue;
    const aNum = /^\d+$/.test(a);
    const bNum = /^\d+$/.test(b);
    if (aNum && bNum) return Number(a) > Number(b);
    if (aNum !== bNum) return !aNum;
    return a > b;
  }
  return false;
}

interface PluginStoreViewProps {
  catalog: CatalogPlugin[];
  installed: InstalledPlugin[];
  groups?: DeviceGroup[];
  permissions?: string[];
  onRefresh: () => Promise<void>;
  onNotify: (msg: string) => void;
}

export const PluginStoreView: React.FC<PluginStoreViewProps> = ({
  catalog,
  installed,
  groups = [],
  permissions = ['*'],
  onRefresh,
  onNotify,
}) => {
  const { t, locale } = useI18n();

  // Display copy only. Never change signed metadata or the install payload.
  function localized(plugin: CatalogPlugin | InstalledPlugin, field: 'title' | 'summary', fallback: string) {
    if (!plugin.verified_official || !plugin.id.startsWith('com.whysignage.')) return fallback;
    const key = 'plugin.' + field + '.' + plugin.id.slice('com.whysignage.'.length);
    const value = t(key);
    return value === key ? fallback : value;
  }
  const titleOf = (plugin: CatalogPlugin | InstalledPlugin) => localized(plugin, 'title', plugin.name);
  const summaryOf = (plugin: CatalogPlugin) => localized(plugin, 'summary', plugin.description);
  function categoryLabel(id: string) {
    const key = 'plugin.ui.' + id;
    const label = t(key);
    return label === key ? id : label;
  }
  const canManagePlugins = permissions.includes('*') || permissions.includes('plugins.manage');
  const [scope, setScope] = useState<'all' | 'installed' | 'updates'>('all');
  const [query, setQuery] = useState('');
  const [category, setCategory] = useState('all');
  const [verifiedRegistryPlugins, setVerifiedRegistryPlugins] = useState<CatalogPlugin[]>([]);
  const [remoteSignedRegistry, setRemoteSignedRegistry] = useState<Record<string, unknown> | undefined>(undefined);
  const [syncingRegistry, setSyncingRegistry] = useState(false);
  const [stagedUpdates, setStagedUpdates] = useState<StagedPluginUpdate[]>([]);
  const [stageModalEntry, setStageModalEntry] = useState<CatalogPlugin | null>(null);
  const [stageWavesText, setStageWavesText] = useState('10,50,100');
  const [stageGroupIds, setStageGroupIds] = useState<string[]>([]);
  const [stageScheduledLocal, setStageScheduledLocal] = useState('');
  const [registryModalOpen, setRegistryModalOpen] = useState(false);
  const [registryEnvelopeJson, setRegistryEnvelopeJson] = useState('');
  const [registryPubKeyB64, setRegistryPubKeyB64] = useState('');
  const [registryError, setRegistryError] = useState('');
  const [registryMeta, setRegistryMeta] = useState<string>('');
  const [configPlugin, setConfigPlugin] = useState<{
    plugin: InstalledPlugin;
    entrypoint: string;
    url: string;
    heightPx: number;
    nonce: string;
  } | null>(null);
  const [wasmResultByPlugin, setWasmResultByPlugin] = useState<
    Record<
      string,
      {
        exit_code?: number;
        logs_count?: number;
        events_count?: number;
        kv?: Record<string, string>;
        error?: string;
      }
    >
  >({});
  const [kvPlugin, setKvPlugin] = useState<InstalledPlugin | null>(null);
  const [kvEntries, setKvEntries] = useState<Record<string, string>>({});
  const [kvNewKey, setKvNewKey] = useState('');
  const [kvNewVal, setKvNewVal] = useState('');
  const [kvError, setKvError] = useState('');
  const configIframeRef = useRef<HTMLIFrameElement | null>(null);

  const openKvModal = async (plugin: InstalledPlugin) => {
    setKvPlugin(plugin);
    setKvError('');
    setKvNewKey('');
    setKvNewVal('');
    try {
      const res = await api.getPluginKv(plugin.id);
      setKvEntries(res.kv || {});
    } catch (err) {
      setKvEntries({});
      setKvError((err as Error).message);
    }
  };

  useEffect(() => {
    if (!configPlugin) return;
    const onMessage = async (ev: MessageEvent) => {
      if (
        configIframeRef.current?.contentWindow &&
        ev.source !== null &&
        ev.source !== configIframeRef.current.contentWindow
      ) {
        return;
      }
      if (ev.origin !== window.location.origin && ev.origin !== 'null') return;
      if (!ev.data || typeof ev.data !== 'object') return;
      if (ev.data.type === 'whysignage:request_config') {
        if (ev.data.nonce !== configPlugin.nonce) return;
        let parsedCfg: Record<string, unknown> = {};
        try {
          parsedCfg = JSON.parse(configPlugin.plugin.config_json || '{}') as Record<string, unknown>;
        } catch {
          parsedCfg = {};
        }
        const targetOrigin = ev.origin && ev.origin !== 'null' ? ev.origin : '*';
        (ev.source as WindowProxy | null)?.postMessage(
          {
            type: 'whysignage:plugin_config',
            plugin_id: configPlugin.plugin.id,
            nonce: configPlugin.nonce,
            config: parsedCfg,
          },
          targetOrigin
        );
        return;
      }
      if (ev.data.type === 'whysignage:save_config') {
        if (ev.data.nonce !== configPlugin.nonce) return;
        await api.updatePluginConfig(configPlugin.plugin.id, ev.data.config || {});
        await onRefresh();
        onNotify(`${t('plugin.ui.saved')} · ${titleOf(configPlugin.plugin)}`);
        setConfigPlugin(null);
      }
    };
    window.addEventListener('message', onMessage);
    return () => window.removeEventListener('message', onMessage);
  }, [configPlugin, onRefresh, onNotify, t]);

  const getDashboardLayer = (p: InstalledPlugin): { entrypoint: string; heightPx: number } | null => {
    let manifest: Record<string, unknown> | undefined;
    if (p.manifest_json) {
      try {
        manifest = JSON.parse(p.manifest_json) as Record<string, unknown>;
      } catch {
        manifest = undefined;
      }
    }
    if (!manifest) {
      manifest = catalog.find((c) => c.id === p.id)?.manifest;
    }
    const layers = (manifest?.layers as Record<string, unknown> | undefined) || undefined;
    const dash = (layers?.dashboard_ui as Record<string, unknown> | undefined) || undefined;
    const entrypoint = typeof dash?.entrypoint === 'string' ? dash.entrypoint : '';
    if (!entrypoint) return null;
    const heightPx = typeof dash?.height_px === 'number' && dash.height_px > 120 ? dash.height_px : 320;
    return { entrypoint, heightPx };
  };

  const installedById = new Map(installed.map((p) => [p.id, p]));
  const buildInstallPayload = (entry: CatalogPlugin) =>
    entry.manifest && !(catalog.includes(entry) && entry.id.startsWith('com.whysignage.'))
      ? { plugin_id: entry.id, manifest: entry.manifest }
      : { plugin_id: entry.id };
  const installOrUpdateEntry = async (entry: CatalogPlugin) => {
    if (entry.download_url?.trim()) {
      const catalogued = verifiedRegistryPlugins.some(candidate =>
        candidate.id === entry.id && candidate.zip_sha256 === entry.zip_sha256 &&
        candidate.download_url === entry.download_url);
      await api.installRegistryPlugin({
        plugin_id: entry.id,
        download_url: entry.download_url.trim(),
        zip_sha256: entry.zip_sha256,
        verified_official: entry.verified_official,
        ...(catalogued && remoteSignedRegistry ? { signed_registry: remoteSignedRegistry } : {}),
      });
      return;
    }
    await api.installPlugin(buildInstallPayload(entry));
  };

  const mergedCatalogMap = new Map<string, CatalogPlugin & { fromExternalRegistry?: boolean }>();
  for (const c of catalog) {
    mergedCatalogMap.set(c.id, c);
  }
  for (const ext of verifiedRegistryPlugins) {
    mergedCatalogMap.set(ext.id, { ...ext, fromExternalRegistry: true });
  }
  const mergedCatalog = Array.from(mergedCatalogMap.values());

  const categories = [...new Set([
    'audio', 'widgets', 'wayfinder', 'integrations', 'ai-edge', 'utilities',
    ...mergedCatalog.flatMap(plugin => plugin.categories || []),
  ])].sort();
  const hasUpdateFor = (plugin: CatalogPlugin) => {
    const current = installedById.get(plugin.id);
    return Boolean(current?.version && plugin.version && isNewerVersion(plugin.version, current.version));
  };
  const updates = mergedCatalog.filter(hasUpdateFor);
  const search = query.trim().toLowerCase();
  function matches(id: string, name: string) {
    const plugin = mergedCatalogMap.get(id);
    return (category === 'all' || plugin?.categories?.includes(category)) &&
      (!search || `${id} ${name} ${plugin?.name || ''} ${plugin?.description || ''} ${plugin ? titleOf(plugin) + ' ' + summaryOf(plugin) : ''}`.toLowerCase().includes(search));
  }
  const visibleInstalled = installed.filter(plugin => matches(plugin.id, titleOf(plugin) + ' ' + plugin.name));
  const results = scope === 'updates' ? updates : mergedCatalog;
  const filtered = results.filter(entry => matches(entry.id, entry.name) &&
    (scope !== 'installed' || installedById.has(entry.id)));
  const showInstalled = scope !== 'updates' && visibleInstalled.length > 0;

  const loadStagedPluginUpdates = async () => {
    if (typeof api.listStagedPluginUpdates !== 'function') return;
    try {
      const list = await api.listStagedPluginUpdates();
      setStagedUpdates(Array.isArray(list) ? list : []);
    } catch {
      // Ignore partial mocks in tests
    }
  };

  useEffect(() => {
    void loadStagedPluginUpdates();
  }, []);

  const handleSyncRemoteRegistry = async () => {
    if (typeof api.syncRemotePluginRegistry !== 'function') return;
    setSyncingRegistry(true);
    try {
      const res = await api.syncRemotePluginRegistry();
      setVerifiedRegistryPlugins(res.plugins || []);
      setRemoteSignedRegistry(res.signed_registry);
      setRegistryMeta(
        `${t('updates.pluginSyncDone')} v${res.version} · ${res.plugins?.length ?? 0} · ${t('console.updates')} ${res.updates_available?.length ?? 0}`
      );
      onNotify(
        `${t('updates.pluginSyncDone')}: ${res.updates_available?.length ?? 0} ${t('updates.updateAvailable').toLowerCase()}`
      );
    } catch (err) {
      onNotify((err as Error).message);
    } finally {
      setSyncingRegistry(false);
    }
  };

  const handleStagePluginUpdateQuick = async (
    entry: CatalogPlugin,
    opts?: { wavesPct?: number[]; targetGroupIds?: string[]; scheduledStartUtc?: string }
  ) => {
    if (typeof api.stagePluginUpdate !== 'function') return;
    const hasDownloadUrl = Boolean(entry.download_url?.trim());
    await api.stagePluginUpdate({
      plugin_id: entry.id,
      download_url: entry.download_url?.trim() || undefined,
      zip_sha256: entry.zip_sha256 || undefined,
      signed_registry: hasDownloadUrl ? remoteSignedRegistry : undefined,
      manifest: !hasDownloadUrl && !(catalog.includes(entry) && entry.id.startsWith('com.whysignage.')) ? entry.manifest : undefined,
      waves_pct: opts?.wavesPct ?? [100],
      target_group_ids: opts?.targetGroupIds,
      respect_maintenance_window: true,
      scheduled_start_utc: opts?.scheduledStartUtc || undefined,
    });
    await loadStagedPluginUpdates();
    onNotify(`${titleOf(entry)} v${entry.version} — ${t('updates.pluginStagedSuccess')}`);
  };

  const handleVerifyRegistry = async (e: React.FormEvent) => {
    e.preventDefault();
    setRegistryError('');
    try {
      const env = JSON.parse(registryEnvelopeJson) as Record<string, unknown>;
      const res = await api.verifyPluginRegistry(env, registryPubKeyB64.trim());
      setVerifiedRegistryPlugins(res.plugins || []);
      setRemoteSignedRegistry(env);
      setRegistryMeta(
        `${t('plugin.ui.verified')} v${res.version} · ${res.plugins?.length ?? 0} · ${res.generated_at_utc}`
      );
      setRegistryModalOpen(false);
      onNotify(`${t('plugin.ui.verified')} · Ed25519 · ${res.plugins?.length ?? 0}`);
    } catch (err) {
      setRegistryError((err as Error).message);
    }
  };

  const installedPanel = showInstalled && (
    <div className="rounded-xl border border-slate-800 bg-slate-900/70 p-4 space-y-2">
      <h3 className="text-sm font-semibold text-white">{t('console.installed')} ({visibleInstalled.length})</h3>
      {visibleInstalled.map((p) => {
        const dashLayer = getDashboardLayer(p);
        const meta = parsePluginManifestMeta(
          p.manifest_json,
          mergedCatalogMap.get(p.id)?.manifest
        );
        return (
          <div
            key={p.id}
            className="flex flex-wrap items-center justify-between gap-2 rounded-lg bg-slate-950/70 px-3 py-2 text-xs"
          >
            <div className="space-y-1">
              <div>
                <span className="font-semibold text-white">{titleOf(p)}</span>
                <span className="ml-2 font-mono text-slate-400">v{p.version}</span>
              </div>
              {(meta.layers.length > 0 || meta.permissions.length > 0) && (
                <div className="flex flex-wrap gap-1">
                  {meta.layers.map((layerName) => (
                    <span
                      key={layerName}
                      className="rounded-full bg-sky-500/15 border border-sky-500/30 px-2 py-0.5 text-[10px] font-semibold text-sky-300"
                    >
                      {layerName}
                    </span>
                  ))}
                  {meta.permissions.map((perm) => (
                    <span
                      key={perm}
                      className="rounded-full bg-amber-500/15 border border-amber-500/30 px-2 py-0.5 text-[10px] font-mono text-amber-300"
                    >
                      {t('console.pluginstore.permissions')}{perm}
                    </span>
                  ))}
                </div>
              )}
            </div>
            <div className="flex flex-wrap items-center gap-2">
              {(meta.layers.includes('WASM') || Boolean(p.wasm_sha256)) && (
                <button
                  type="button"
                  aria-label={`${t('console.pluginstore.testWasm')} ${p.id}`}
                  onClick={async () => {
                    try {
                      const res = await api.invokePluginWasm(p.id);
                      setWasmResultByPlugin((prev) => ({
                        ...prev,
                        [p.id]: {
                          exit_code: res.exit_code,
                          logs_count: res.logs?.length ?? 0,
                          events_count: res.events?.length ?? 0,
                          kv: res.kv || {},
                        },
                      }));
                      onNotify(`WASM ${titleOf(p)} (exit_code=${res.exit_code})`);
                    } catch (err) {
                      const msg = (err as Error).message;
                      setWasmResultByPlugin((prev) => ({
                        ...prev,
                        [p.id]: { error: msg },
                      }));
                      onNotify(msg);
                    }
                  }}
                  className="inline-flex items-center gap-1 rounded-lg border border-sky-500/40 bg-sky-500/15 px-2.5 py-0.5 text-[11px] font-semibold text-sky-300"
                >
                  <Play className="w-3 h-3" />
                  {t('console.pluginstore.testWasm')}
                </button>
              )}
              <button
                type="button"
                aria-label={`${t('console.pluginstore.keyValueStorage')} ${p.id}`}
                onClick={() => openKvModal(p)}
                className="inline-flex items-center gap-1 rounded-lg border border-slate-700 bg-slate-900 px-2.5 py-0.5 text-[11px] font-semibold text-slate-200 hover:border-indigo-500"
              >
                <Database className="w-3 h-3 text-indigo-400" />
                {t('console.pluginstore.keyValueStorage')}
              </button>
              {dashLayer && (
                <button
                  onClick={async () => {
                    const nonce =
                      typeof crypto !== 'undefined' && typeof crypto.randomUUID === 'function'
                        ? crypto.randomUUID()
                        : `n-${Date.now()}-${Math.random().toString(36).slice(2)}`;
                    try {
                      const base = await api.getPluginAssetUrl(p.id, dashLayer.entrypoint);
                      const sep = base.includes('?') ? '&' : '?';
                      setConfigPlugin({
                        plugin: p,
                        entrypoint: dashLayer.entrypoint,
                        url: `${base}${sep}nonce=${encodeURIComponent(nonce)}`,
                        heightPx: dashLayer.heightPx,
                        nonce,
                      });
                    } catch (err) {
                      onNotify(err instanceof Error ? err.message : t('console.failed'));
                    }
                  }}
                  className="inline-flex items-center gap-1 rounded-lg border border-indigo-500/40 bg-indigo-500/15 px-2.5 py-0.5 text-[11px] font-semibold text-indigo-300"
                >
                  <Settings className="w-3 h-3" />
                  {t('console.pluginstore.configure')}
                </button>
              )}
              <button
                aria-pressed={p.enabled}
                disabled={!canManagePlugins}
                onClick={async () => {
                  await api.togglePlugin(p.id, !p.enabled);
                  await onRefresh();
                }}
                className={`rounded-full px-2.5 py-0.5 text-[11px] font-semibold ${
                  p.enabled ? 'bg-emerald-500/20 text-emerald-300' : 'bg-slate-800 text-slate-400'
                }`}
              >
                {p.enabled ? t('console.pluginstore.enabled') : t('console.pluginstore.disabled')}
              </button>
            </div>
            {wasmResultByPlugin[p.id] && (
              <div className="w-full rounded-lg border border-slate-800 bg-slate-900 px-2.5 py-1.5 text-[11px] font-mono">
                {wasmResultByPlugin[p.id].error ? (
                  <span className="text-rose-300">{t('console.pluginstore.wasmError')} {wasmResultByPlugin[p.id].error}</span>
                ) : (
                  <span className="text-emerald-300">
                    WASM OK (exit_code={wasmResultByPlugin[p.id].exit_code} · logs={wasmResultByPlugin[p.id].logs_count} · events={wasmResultByPlugin[p.id].events_count} · kv={Object.keys(wasmResultByPlugin[p.id].kv || {}).length})
                  </span>
                )}
              </div>
            )}
          </div>
        );
      })}
    </div>
  );

  return (
    <div className="space-y-4 [overflow-wrap:anywhere]">
      <div className="ws-panel space-y-3 rounded-xl border p-4">
        <div className="flex flex-wrap items-center gap-1">
          {([
            ['all', t('menu.all'), mergedCatalog.length],
            ['installed', t('console.installed'), installed.length],
            ['updates', t('console.updates'), updates.length],
          ] as const).map(([id, label, count]) => (
            <button type="button" key={id} aria-pressed={scope === id} onClick={() => setScope(id)}
              className={`rounded-lg px-2 py-2 text-xs font-semibold sm:px-3 sm:text-sm ${
                scope === id ? 'bg-blue-600 text-white' : 'text-slate-300 hover:bg-slate-800'
              }`}>
              {label} ({count})
            </button>
          ))}
        </div>
        <div className="flex flex-col gap-2 sm:flex-row sm:items-center">
          <SearchField label={t('store.search')} value={query} onChange={setQuery} />
          <select aria-label={t('console.categories')} value={category} onChange={event => setCategory(event.target.value)}
            className="min-w-0 rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-3 py-2 text-sm sm:max-w-56">
            <option value="all">{t('console.categories')}</option>
            {categories.map(value => <option key={value} value={value}>{categoryLabel(value)}</option>)}
          </select>
          <FilterSummary count={scope === 'installed' ? visibleInstalled.length : filtered.length}
            total={scope === 'installed' ? installed.length : results.length}
            onReset={query || category !== 'all' || scope !== 'all' ? () => {
              setQuery('');
              setCategory('all');
              setScope('all');
            } : undefined} />
        </div>
        <div className="flex flex-wrap items-center gap-2 border-t border-slate-800 pt-3">
          <label className="cursor-pointer rounded-lg has-disabled:opacity-50 focus-within:ring-2 focus-within:ring-blue-500 bg-emerald-600 hover:bg-emerald-500 px-2.5 py-1.5 text-xs font-semibold text-white">
            {t('console.pluginstore.uploadPluginZip')}
            <input
              type="file"
              accept=".zip"
              disabled={!canManagePlugins}
              className="sr-only"
              onChange={async (e) => {
                const file = e.target.files?.[0];
                if (!file) return;
                await api.uploadPluginZip(file);
                await onRefresh();
                onNotify(`${t('plugin.ui.installed')} · ${file.name}`);
              }}
            />
          </label>
          <button
            type="button"
            disabled={syncingRegistry}
            onClick={() => void handleSyncRemoteRegistry()}
            className="inline-flex items-center gap-1 rounded-lg border border-sky-500/40 bg-sky-600/20 hover:bg-sky-600/30 px-2.5 py-1.5 text-xs font-semibold text-sky-200"
          >
            <RefreshCw className={`w-3.5 h-3.5 ${syncingRegistry ? 'animate-spin' : ''}`} />
            {t('updates.syncPluginRegistry')}
          </button>
          <button
            type="button"
            onClick={() => {
              setRegistryError('');
              setRegistryModalOpen(true);
            }}
            className="inline-flex items-center gap-1 rounded-lg bg-indigo-600 hover:bg-indigo-500 px-2.5 py-1.5 text-xs font-semibold text-white"
          >
            <ShieldCheck className="w-3.5 h-3.5" /> {t('console.pluginstore.verifyRegistry')}
          </button>
        </div>
      </div>

      {registryMeta && (
        <div className="rounded-lg border border-indigo-500/40 bg-indigo-500/10 px-3 py-2 text-xs text-indigo-300 font-medium">
          {registryMeta}
        </div>
      )}

      {stagedUpdates.filter((u) => u.status !== 'completed' && u.status !== 'cancelled').length > 0 && (
        <div
          data-testid="staged-plugin-updates-panel"
          className="rounded-xl border border-sky-500/40 bg-sky-500/10 p-3.5 space-y-2 text-xs"
        >
          <div className="font-semibold text-sky-200 flex items-center gap-1.5">
            <CalendarClock className="w-4 h-4 text-sky-400" />
            {t('updates.stagedPluginsTitle')}
          </div>
          {stagedUpdates
            .filter((u) => u.status !== 'completed' && u.status !== 'cancelled')
            .map((upd) => (
              <div
                key={upd.id}
                className="flex flex-wrap items-center justify-between gap-2 rounded-lg bg-slate-950/70 px-3 py-2"
              >
                <div>
                  <span className="font-semibold text-white">{upd.plugin_name || upd.plugin_id}</span>
                  <span className="ml-2 font-mono text-[11px] text-sky-300">
                    v{upd.from_version || '—'} → v{upd.target_version} · Wave {upd.current_wave_index + 1}/
                    {upd.waves_pct.length} ({upd.waves_pct[upd.current_wave_index] ?? 100}%) · {upd.status}
                  </span>
                </div>
                <div className="flex items-center gap-1.5">
                  <button
                    type="button"
                    onClick={async () => {
                      await api.stagedPluginUpdateAction(upd.id, 'promote');
                      await loadStagedPluginUpdates();
                      await onRefresh();
                      onNotify(`${upd.plugin_name || upd.plugin_id} v${upd.target_version} · ${t('plugin.ui.updated')}`);
                    }}
                    className="rounded bg-emerald-600 hover:bg-emerald-500 px-2.5 py-1 text-[11px] font-semibold text-white"
                  >
                    {t('updates.promoteNow')}
                  </button>
                  <button
                    type="button"
                    onClick={async () => {
                      await api.stagedPluginUpdateAction(upd.id, 'cancel');
                      await loadStagedPluginUpdates();
                      onNotify(`${upd.plugin_name || upd.plugin_id} · ${t('plugin.ui.rollback')}`);
                    }}
                    className="rounded bg-rose-600/20 border border-rose-500/40 px-2.5 py-1 text-[11px] font-semibold text-rose-300"
                  >
                    {t('updates.cancelRollout')}
                  </button>
                </div>
              </div>
            ))}
        </div>
      )}

      {scope === 'installed' && installedPanel}
      <div className="grid grid-cols-1 sm:grid-cols-2 xl:grid-cols-3 gap-4">
        {filtered.map((entry) => {
          const existing = installedById.get(entry.id);
          const isInstalled = Boolean(existing);
          const hasUpdate = hasUpdateFor(entry);
          const minCoreVer =
            entry.min_core_version ||
            (entry.manifest && typeof (entry.manifest as Record<string, unknown>).min_core_version === 'string'
              ? String((entry.manifest as Record<string, unknown>).min_core_version)
              : '');
          const coreIncompatible = entry.compatible_with_core === false;
          const actionsDisabled = !canManagePlugins || coreIncompatible;
          return (
            <div
              key={entry.id}
              className="rounded-xl border border-slate-800 bg-slate-900/70 p-4 flex flex-col justify-between space-y-3"
            >
              <div>
                <div className="flex flex-wrap items-start justify-between gap-2">
                  <div className="min-w-0">
                    <div className="font-bold text-white text-sm">{titleOf(entry)}</div>
                    <div className="text-[11px] font-mono text-slate-400">
                      {entry.id} • v{entry.version}
                    </div>
                  </div>
                  <div className="flex flex-wrap items-center justify-end gap-1">
                    {entry.urgent && (
                      <span className="inline-flex items-center gap-1 rounded-full bg-rose-500/20 border border-rose-500/40 px-2 py-0.5 text-[10px] font-semibold text-rose-300">
                        {t('updates.urgentBadge')}
                      </span>
                    )}
                    {minCoreVer && (
                      <span
                        className={`inline-flex items-center gap-1 rounded-full px-2 py-0.5 text-[10px] font-semibold border ${
                          coreIncompatible
                            ? 'bg-rose-500/20 border-rose-500/40 text-rose-300'
                            : 'bg-sky-500/15 border-sky-500/30 text-sky-300'
                        }`}
                      >
                        {t('updates.requiresCorePrefix')} v{minCoreVer}
                      </span>
                    )}
                    {entry.verified_official && (
                      <span className="inline-flex items-center gap-1 rounded-full bg-emerald-500/15 border border-emerald-500/30 px-2 py-0.5 text-[10px] font-semibold text-emerald-300">
                        <BadgeCheck className="w-3 h-3" />
                        {t('store.official')}
                      </span>
                    )}
                    {(entry as CatalogPlugin & { fromExternalRegistry?: boolean }).fromExternalRegistry && (
                      <span className="inline-flex items-center gap-1 rounded-full bg-indigo-500/15 border border-indigo-500/30 px-2 py-0.5 text-[10px] font-semibold text-indigo-300">
                        <ShieldCheck className="w-3 h-3" />
                        Registry Ed25519
                      </span>
                    )}
                  </div>
                </div>
                {coreIncompatible && (
                  <p className="text-[11px] text-rose-300 mt-1.5 font-medium">
                    {t('updates.coreTooOldNotice')} (≥ v{minCoreVer})
                  </p>
                )}
                <p className="text-xs text-slate-300 mt-2">{summaryOf(entry)}</p>
                {entry.changelog && (
                  <details className="mt-1 text-xs text-slate-400">
                    <summary className="cursor-pointer">{t('agents.logReason')}</summary>
                    <p dir="auto">{entry.changelog}</p>
                  </details>
                )}
              </div>

              <div className="flex flex-wrap items-center justify-between gap-2 pt-2 border-t border-slate-800">
                <span className="text-[11px] text-slate-400">{entry.license}</span>
                {isInstalled ? (
                  <div className="flex flex-wrap items-center gap-1.5">
                    {hasUpdate && (
                      <>
                        <button
                          type="button"
                          disabled={actionsDisabled}
                          title={coreIncompatible ? `${t('updates.coreTooOldNotice')} (≥ v${minCoreVer})` : undefined}
                          onClick={async () => {
                            await installOrUpdateEntry(entry);
                            await onRefresh();
                            onNotify(`${t('plugin.ui.updated')} · ${titleOf(entry)} v${entry.version}`);
                          }}
                          className="inline-flex items-center gap-1 rounded-lg bg-sky-600 hover:bg-sky-500 disabled:opacity-40 disabled:cursor-not-allowed px-2.5 py-1.5 text-xs font-semibold text-white"
                        >
                          <Download className="w-3.5 h-3.5" />
                          {t('console.pluginstore.updateToV')}{entry.version}
                        </button>
                        <button
                          type="button"
                          disabled={actionsDisabled}
                          onClick={() => void handleStagePluginUpdateQuick(entry)}
                          className="inline-flex items-center gap-1 rounded-lg border border-sky-500/40 bg-sky-500/15 hover:bg-sky-500/25 disabled:opacity-40 disabled:cursor-not-allowed px-2 py-1.5 text-[11px] font-semibold text-sky-200"
                        >
                          <CalendarClock className="w-3 h-3" />
                          {t('updates.updateOffHours')}
                        </button>
                        <button
                          type="button"
                          disabled={actionsDisabled}
                          onClick={() => {
                            setStageModalEntry(entry);
                            setStageWavesText('10,50,100');
                            setStageGroupIds([]);
                            setStageScheduledLocal('');
                          }}
                          className="inline-flex items-center gap-1 rounded-lg border border-indigo-500/40 bg-indigo-500/15 hover:bg-indigo-500/25 disabled:opacity-40 disabled:cursor-not-allowed px-2 py-1.5 text-[11px] font-semibold text-indigo-200"
                        >
                          <Layers className="w-3 h-3" />
                          {t('updates.scheduleWaves')}
                        </button>
                      </>
                    )}
                    {canManagePlugins && (
                      <ConfirmAction
                        action={t('console.uninstall')} targetName={titleOf(entry)}
                        onConfirm={async () => {
                          await api.uninstallPlugin(entry.id);
                          await onRefresh();
                          onNotify(`${t('plugin.ui.removed')} · ${titleOf(entry)}`);
                        }}
                        className="inline-flex items-center gap-1 rounded-lg bg-rose-600/20 border border-rose-500/40 px-3 py-1.5 text-xs font-semibold text-rose-300"
                      >
                        <Trash2 className="w-3.5 h-3.5" /> {t('console.devices.remove')}
                      </ConfirmAction>
                    )}
                  </div>
                ) : (
                  <button
                    disabled={actionsDisabled}
                    title={coreIncompatible ? `${t('updates.coreTooOldNotice')} (≥ v${minCoreVer})` : undefined}
                    onClick={async () => {
                      await installOrUpdateEntry(entry);
                      await onRefresh();
                      onNotify(`${t('plugin.ui.installed')} · ${titleOf(entry)}`);
                    }}
                    className="inline-flex items-center gap-1 rounded-lg bg-indigo-600 hover:bg-indigo-500 disabled:opacity-40 disabled:cursor-not-allowed px-3 py-1.5 text-xs font-semibold text-white"
                  >
                    <Download className="w-3.5 h-3.5" />
                    {t('store.install')}
                  </button>
                )}
              </div>
            </div>
          );
        })}
      </div>

      {scope !== 'installed' && installedPanel}

      {registryModalOpen && (
        <ModalDialog
          ariaLabel={t('console.pluginstore.verifyRegistry771')}
          onClose={() => setRegistryModalOpen(false)}
          closeOnBackdrop
        >
          <form
            onSubmit={handleVerifyRegistry}
            className="w-full max-w-lg rounded-2xl border border-slate-800 bg-slate-900 p-5 space-y-3"
          >
            <div className="flex items-center justify-between">
              <h4 className="font-semibold text-white text-sm flex items-center gap-2">
                <ShieldCheck className="w-4 h-4 text-indigo-400" />
                {t('console.pluginstore.verifySignedPluginRegistryEd25519')}
              </h4>
              <button
                type="button"
                aria-label={t('console.pluginstore.closeRegistryVerification')}
                onClick={() => setRegistryModalOpen(false)}
                className="rounded-lg p-1 text-slate-400 hover:bg-slate-800 hover:text-white"
              >
                <X className="w-4 h-4" />
              </button>
            </div>
            {registryError && (
              <div className="rounded-lg border border-rose-500/40 bg-rose-500/15 px-3 py-2 text-xs text-rose-300">
                {registryError}
              </div>
            )}
            <label className="block text-xs space-y-1">
              <span className="text-slate-400">Envelope Registry JSON (registry_bytes_b64, signature_b64, publisher_public_key_b64)</span>
              <textarea
                aria-label={t('console.pluginstore.registryJson')}
                rows={4}
                required
                value={registryEnvelopeJson}
                onChange={(e) => setRegistryEnvelopeJson(e.target.value)}
                placeholder='{"registry_bytes_b64":"...","signature_b64":"...","publisher_public_key_b64":"..."}'
                className="w-full rounded-lg border border-slate-700 bg-slate-950 p-2 font-mono text-xs text-white"
              />
            </label>
            <label className="block text-xs space-y-1">
              <span className="text-slate-400">{t('console.pluginstore.trustedEd25519PublicKeyBase64Optional')}</span>
              <input
                aria-label={t('console.pluginstore.registryPublicKey')}
                value={registryPubKeyB64}
                onChange={(e) => setRegistryPubKeyB64(e.target.value)}
                placeholder={t('console.pluginstore.leaveBlankToUseTheOfficialKey')}
                className="w-full rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 font-mono text-xs text-white"
              />
            </label>
            <div className="flex justify-end gap-2 pt-1">
              <button
                type="button"
                onClick={() => setRegistryModalOpen(false)}
                className="rounded-lg border border-slate-700 bg-slate-800 px-3 py-1.5 text-xs text-slate-200"
              >
                {t('console.devices.cancel')}
              </button>
              <button
                type="submit"
                className="rounded-lg bg-indigo-600 hover:bg-indigo-500 px-3 py-1.5 text-xs font-semibold text-white"
              >
                {t('console.pluginstore.verifyAndLoad')}
              </button>
            </div>
          </form>
        </ModalDialog>
      )}

      {configPlugin && (
        <ModalDialog
          ariaLabel={`${t('console.pluginstore.pluginSettings')} ${titleOf(configPlugin.plugin)}`}
          onClose={() => setConfigPlugin(null)}
          closeOnBackdrop
        >
          <div className="w-full max-w-2xl rounded-2xl border border-slate-800 bg-slate-900 p-4 space-y-3">
            <div className="flex items-center justify-between">
              <div>
                <h4 className="font-semibold text-white text-sm">
                  {t('console.pluginstore.pluginSettings849')} {titleOf(configPlugin.plugin)}
                </h4>
                <p className="text-[11px] font-mono text-slate-400">{configPlugin.entrypoint}</p>
              </div>
              <button
                aria-label={t('console.pluginstore.closePluginSettings')}
                onClick={() => setConfigPlugin(null)}
                className="rounded-lg p-1.5 text-slate-400 hover:bg-slate-800 hover:text-white"
              >
                <X className="w-4 h-4" />
              </button>
            </div>
            <iframe
              ref={configIframeRef}
              title={`${t('console.pluginstore.settings')} ${titleOf(configPlugin.plugin)}`}
              sandbox="allow-scripts"
              referrerPolicy="no-referrer"
              src={configPlugin.plugin.verified_official
                ? configPlugin.url + '&ui_locale=' + encodeURIComponent(locale)
                : configPlugin.url}
              style={{ height: `${configPlugin.heightPx}px` }}
              className="w-full rounded-xl border border-slate-800 bg-slate-950"
            />
          </div>
        </ModalDialog>
      )}

      {kvPlugin && (
        <ModalDialog
          ariaLabel={t('console.pluginstore.pluginStorage')}
          onClose={() => setKvPlugin(null)}
          closeOnBackdrop
        >
          <div className="w-full max-w-lg rounded-2xl border border-slate-700 bg-slate-900 p-5 space-y-3">
            <div className="flex items-center justify-between">
              <div>
                <h4 className="font-semibold text-white text-sm flex items-center gap-2">
                  <Database className="w-4 h-4 text-indigo-400" />
                  {t('console.pluginstore.storage')} {titleOf(kvPlugin)}
                </h4>
                <p className="text-[11px] font-mono text-slate-400">plugin_{kvPlugin.id}_*</p>
              </div>
              <button
                type="button"
                aria-label={t('console.pluginstore.closePluginStorage')}
                onClick={() => setKvPlugin(null)}
                className="rounded-lg p-1.5 text-slate-400 hover:bg-slate-800 hover:text-white"
              >
                <X className="w-4 h-4" />
              </button>
            </div>

            {kvError && (
              <div className="rounded-lg border border-rose-500/40 bg-rose-500/15 px-3 py-2 text-xs text-rose-300">
                {kvError}
              </div>
            )}

            <form
              onSubmit={async (e) => {
                e.preventDefault();
                if (!kvNewKey.trim()) return;
                setKvError('');
                try {
                  const res = await api.updatePluginKv(kvPlugin.id, {
                    [kvNewKey.trim()]: kvNewVal,
                  });
                  setKvEntries(res.kv || {});
                  setKvNewKey('');
                  setKvNewVal('');
                  onNotify(`${t('plugin.ui.keySaved')} · ${titleOf(kvPlugin)}`);
                } catch (err) {
                  setKvError((err as Error).message);
                }
              }}
              className="flex flex-col sm:flex-row gap-2 text-xs"
            >
              <input
                aria-label={t('console.pluginstore.storageKey')}
                placeholder={t('console.pluginstore.key')}
                value={kvNewKey}
                onChange={(e) => setKvNewKey(e.target.value)}
                className="flex-1 rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 font-mono text-white"
              />
              <input
                aria-label={t('console.pluginstore.storedValue')}
                placeholder={t('console.pluginstore.value')}
                value={kvNewVal}
                onChange={(e) => setKvNewVal(e.target.value)}
                className="flex-1 rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-white"
              />
              <button
                type="submit"
                className="rounded-lg bg-indigo-600 hover:bg-indigo-500 px-3 py-1.5 font-semibold text-white shrink-0"
              >
                {t('console.pluginstore.saveKey')}
              </button>
            </form>

            <div className="space-y-1.5 max-h-64 overflow-y-auto">
              {Object.keys(kvEntries).length === 0 ? (
                <p className="text-xs text-slate-400">{t('console.pluginstore.noSavedKeys')}</p>
              ) : (
                Object.entries(kvEntries).map(([k, v]) => (
                  <div
                    key={k}
                    className="flex items-center justify-between gap-2 rounded-lg border border-slate-800 bg-slate-950/70 px-3 py-1.5 text-xs"
                  >
                    <div className="min-w-0">
                      <span className="font-mono font-semibold text-indigo-300">{k}</span>
                      <span className="mx-1.5 text-slate-500">=</span>
                      <span className="text-slate-200 break-all">{v}</span>
                    </div>
                    <button
                      type="button"
                      aria-label={`${t('console.pluginstore.deleteKey')} ${k}`}
                      onClick={async () => {
                        setKvError('');
                        try {
                          await api.deletePluginKvKey(kvPlugin.id, k);
                          setKvEntries((prev) => {
                            const next = { ...prev };
                            delete next[k];
                            return next;
                          });
                        } catch (err) {
                          setKvError((err as Error).message);
                        }
                      }}
                      className="text-slate-400 hover:text-rose-400 shrink-0"
                    >
                      <Trash2 className="w-3.5 h-3.5" />
                    </button>
                  </div>
                ))
              )}
            </div>
          </div>
        </ModalDialog>
      )}

      {stageModalEntry && (
        <div className="fixed inset-0 z-50 bg-black/70 flex items-center justify-center p-4">
          <form
            onSubmit={async (e) => {
              e.preventDefault();
              const waves = stageWavesText
                .split(',')
                .map((s) => Number.parseInt(s.trim(), 10))
                .filter((n) => Number.isFinite(n) && n > 0 && n <= 100);
              const schedIso = stageScheduledLocal
                ? new Date(stageScheduledLocal).toISOString()
                : undefined;
              await handleStagePluginUpdateQuick(stageModalEntry, {
                wavesPct: waves.length > 0 ? waves : [10, 50, 100],
                targetGroupIds: stageGroupIds.length > 0 ? stageGroupIds : undefined,
                scheduledStartUtc: schedIso,
              });
              setStageModalEntry(null);
            }}
            className="w-full max-w-md rounded-2xl border border-slate-700 bg-slate-900 p-5 space-y-4 text-xs"
          >
            <div className="flex items-center justify-between">
              <div className="font-bold text-white text-sm">
                {t('updates.scheduleWaves')} · {titleOf(stageModalEntry)} v{stageModalEntry.version}
              </div>
              <button
                type="button"
                onClick={() => setStageModalEntry(null)}
                className="text-slate-400 hover:text-white"
              >
                <X className="w-4 h-4" />
              </button>
            </div>
            <div>
              <label className="block text-[11px] text-slate-400 mb-1">
                {t('updates.wavesPctLabel')}
              </label>
              <input
                aria-label={t('updates.wavesPctLabel')}
                value={stageWavesText}
                onChange={(e) => setStageWavesText(e.target.value)}
                className="w-full rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-white font-mono"
              />
            </div>
            <div>
              <label className="block text-[11px] text-slate-400 mb-1">
                {t('updates.scheduledDateLabel')}
              </label>
              <input
                type="datetime-local"
                aria-label={t('updates.scheduledDateLabel')}
                value={stageScheduledLocal}
                onChange={(e) => setStageScheduledLocal(e.target.value)}
                className="w-full rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-white"
              />
            </div>
            {groups.length > 0 && (
              <div className="space-y-1">
                <div className="text-[11px] text-slate-400">{t('updates.targetGroupsLabel')}</div>
                <div className="flex flex-wrap gap-1.5">
                  {groups.map((g) => (
                    <button
                      key={g.id}
                      type="button"
                      onClick={() =>
                        setStageGroupIds((prev) =>
                          prev.includes(g.id) ? prev.filter((x) => x !== g.id) : [...prev, g.id]
                        )
                      }
                      className={`rounded-full px-2.5 py-0.5 text-[11px] font-semibold border ${
                        stageGroupIds.includes(g.id)
                          ? 'bg-sky-600/20 border-sky-500 text-sky-200'
                          : 'bg-slate-950 border-slate-800 text-slate-400'
                      }`}
                    >
                      {g.name}
                    </button>
                  ))}
                </div>
              </div>
            )}
            <div className="flex justify-end gap-2 pt-2 border-t border-slate-800">
              <button
                type="button"
                onClick={() => setStageModalEntry(null)}
                className="rounded-lg bg-slate-800 px-3 py-1.5 font-semibold text-slate-300"
              >
                {t('updates.cancelRollout')}
              </button>
              <button
                type="submit"
                className="rounded-lg bg-indigo-600 hover:bg-indigo-500 px-3.5 py-1.5 font-semibold text-white"
              >
                {t('updates.launchRollout')}
              </button>
            </div>
          </form>
        </div>
      )}
    </div>
  );
};
