import React, { useEffect, useRef, useState } from 'react';
import { BadgeCheck, Database, Download, Package, Play, Search, Settings, ShieldCheck, Trash2, X } from 'lucide-react';
import { api } from '../api';
import { useI18n } from '../i18n';
import type { CatalogPlugin, InstalledPlugin } from '../types';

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

interface PluginStoreViewProps {
  catalog: CatalogPlugin[];
  installed: InstalledPlugin[];
  onRefresh: () => Promise<void>;
  onNotify: (msg: string) => void;
}

export const PluginStoreView: React.FC<PluginStoreViewProps> = ({
  catalog,
  installed,
  onRefresh,
  onNotify,
}) => {
  const { t } = useI18n();
  const [query, setQuery] = useState('');
  const [category, setCategory] = useState('all');
  const [verifiedRegistryPlugins, setVerifiedRegistryPlugins] = useState<CatalogPlugin[]>([]);
  const [registryModalOpen, setRegistryModalOpen] = useState(false);
  const [registryEnvelopeJson, setRegistryEnvelopeJson] = useState('');
  const [registryPubKeyB64, setRegistryPubKeyB64] = useState('');
  const [registryError, setRegistryError] = useState('');
  const [registryMeta, setRegistryMeta] = useState<string>('');
  const [configPlugin, setConfigPlugin] = useState<{
    plugin: InstalledPlugin;
    entrypoint: string;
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
        onNotify(`Configurazione plugin ${configPlugin.plugin.name} salvata`);
        setConfigPlugin(null);
      }
    };
    window.addEventListener('message', onMessage);
    return () => window.removeEventListener('message', onMessage);
  }, [configPlugin, onRefresh, onNotify]);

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
    entry.manifest
      ? { plugin_id: entry.id, manifest: entry.manifest }
      : { plugin_id: entry.id };
  const installOrUpdateEntry = async (entry: CatalogPlugin) => {
    if (entry.download_url?.trim()) {
      await api.installRegistryPlugin({
        download_url: entry.download_url.trim(),
        zip_sha256: entry.zip_sha256,
        verified_official: entry.verified_official,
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

  const filtered = mergedCatalog.filter((entry) => {
    const matchesCat = category === 'all' || (entry.categories || []).includes(category);
    const hay = `${entry.id} ${entry.name} ${entry.description}`.toLowerCase();
    const matchesQ = !query.trim() || hay.includes(query.trim().toLowerCase());
    return matchesCat && matchesQ;
  });

  const handleVerifyRegistry = async (e: React.FormEvent) => {
    e.preventDefault();
    setRegistryError('');
    try {
      const env = JSON.parse(registryEnvelopeJson) as Record<string, unknown>;
      const res = await api.verifyPluginRegistry(env, registryPubKeyB64.trim());
      setVerifiedRegistryPlugins(res.plugins || []);
      setRegistryMeta(
        `Registry v${res.version} verificato (${res.plugins?.length ?? 0} plugin · ${res.generated_at_utc})`
      );
      setRegistryModalOpen(false);
      onNotify(`Registry Ed25519 verificato: ${res.plugins?.length ?? 0} plugin caricati.`);
    } catch (err) {
      setRegistryError((err as Error).message);
    }
  };

  return (
    <div className="space-y-6">
      <div className="flex flex-col sm:flex-row sm:items-center sm:justify-between gap-3">
        <h2 className="text-lg font-bold text-white flex items-center gap-2">
          <Package className="w-5 h-5 text-indigo-400" />
          {t('store.title')}
        </h2>

        <div className="flex flex-wrap items-center gap-2">
          <div className="relative">
            <Search className="w-3.5 h-3.5 text-slate-400 absolute left-2.5 top-2.5" />
            <input
              placeholder={t('store.search')}
              value={query}
              onChange={(e) => setQuery(e.target.value)}
              className="rounded-lg border border-slate-700 bg-slate-900 pl-8 pr-3 py-1.5 text-xs text-white"
            />
          </div>
          {['all', 'audio', 'widgets', 'wayfinder', 'integrations', 'ai-edge', 'utilities'].map((c) => (
            <button
              key={c}
              onClick={() => setCategory(c)}
              className={`rounded-lg px-2.5 py-1.5 text-xs font-semibold ${
                category === c
                  ? 'bg-indigo-600 text-white'
                  : 'bg-slate-900 text-slate-400 border border-slate-800'
              }`}
            >
              {c}
            </button>
          ))}
          <label className="cursor-pointer rounded-lg bg-emerald-600 hover:bg-emerald-500 px-2.5 py-1.5 text-xs font-semibold text-white">
            Carica Plugin .ZIP
            <input
              type="file"
              accept=".zip"
              className="hidden"
              onChange={async (e) => {
                const file = e.target.files?.[0];
                if (!file) return;
                await api.uploadPluginZip(file);
                await onRefresh();
                onNotify(`Plugin ZIP ${file.name} installato!`);
              }}
            />
          </label>
          <button
            type="button"
            onClick={() => {
              setRegistryError('');
              setRegistryModalOpen(true);
            }}
            className="inline-flex items-center gap-1 rounded-lg bg-indigo-600 hover:bg-indigo-500 px-2.5 py-1.5 text-xs font-semibold text-white"
          >
            <ShieldCheck className="w-3.5 h-3.5" /> Verifica Registry Firmato
          </button>
        </div>
      </div>

      {registryMeta && (
        <div className="rounded-lg border border-indigo-500/40 bg-indigo-500/10 px-3 py-2 text-xs text-indigo-300 font-medium">
          {registryMeta}
        </div>
      )}

      <div className="grid grid-cols-1 md:grid-cols-2 lg:grid-cols-3 gap-4">
        {filtered.map((entry) => {
          const existing = installedById.get(entry.id);
          const isInstalled = Boolean(existing);
          const hasUpdate = Boolean(
            existing &&
              entry.version &&
              existing.version &&
              existing.version !== entry.version
          );
          return (
            <div
              key={entry.id}
              className="rounded-xl border border-slate-800 bg-slate-900/70 p-4 flex flex-col justify-between space-y-3"
            >
              <div>
                <div className="flex items-start justify-between gap-2">
                  <div>
                    <div className="font-bold text-white text-sm">{entry.name}</div>
                    <div className="text-[11px] font-mono text-slate-400">
                      {entry.id} • v{entry.version}
                    </div>
                  </div>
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
                <p className="text-xs text-slate-300 mt-2">{entry.description}</p>
                <p className="text-[11px] text-slate-500 mt-1">{entry.changelog}</p>
              </div>

              <div className="flex items-center justify-between gap-2 pt-2 border-t border-slate-800">
                <span className="text-[11px] text-slate-400">{entry.license}</span>
                {isInstalled ? (
                  <div className="flex items-center gap-1.5">
                    {hasUpdate && (
                      <button
                        type="button"
                        onClick={async () => {
                          await installOrUpdateEntry(entry);
                          await onRefresh();
                          onNotify(`Plugin ${entry.name} aggiornato a v${entry.version}!`);
                        }}
                        className="inline-flex items-center gap-1 rounded-lg bg-sky-600 hover:bg-sky-500 px-2.5 py-1.5 text-xs font-semibold text-white"
                      >
                        <Download className="w-3.5 h-3.5" />
                        Aggiorna a v{entry.version}
                      </button>
                    )}
                    <button
                      onClick={async () => {
                        await api.uninstallPlugin(entry.id);
                        await onRefresh();
                        onNotify(`Plugin ${entry.name} disinstallato`);
                      }}
                      className="inline-flex items-center gap-1 rounded-lg bg-rose-600/20 border border-rose-500/40 px-3 py-1.5 text-xs font-semibold text-rose-300"
                    >
                      <Trash2 className="w-3.5 h-3.5" /> Rimuovi
                    </button>
                  </div>
                ) : (
                  <button
                    onClick={async () => {
                      await installOrUpdateEntry(entry);
                      await onRefresh();
                      onNotify(`Plugin ${entry.name} installato!`);
                    }}
                    className="inline-flex items-center gap-1 rounded-lg bg-indigo-600 hover:bg-indigo-500 px-3 py-1.5 text-xs font-semibold text-white"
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

      {installed.length > 0 && (
        <div className="rounded-xl border border-slate-800 bg-slate-900/70 p-4 space-y-2">
          <h3 className="text-sm font-semibold text-white">Plugin Installati ({installed.length})</h3>
          {installed.map((p) => {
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
                    <span className="font-semibold text-white">{p.name}</span>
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
                          perm:{perm}
                        </span>
                      ))}
                    </div>
                  )}
                </div>
                <div className="flex items-center gap-2">
                  {(meta.layers.includes('WASM') || Boolean(p.wasm_sha256)) && (
                    <button
                      type="button"
                      aria-label={`Testa WASM ${p.id}`}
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
                          onNotify(`WASM ${p.name} eseguito (exit ${res.exit_code})`);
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
                      Testa WASM
                    </button>
                  )}
                  <button
                    type="button"
                    aria-label={`Storage KV ${p.id}`}
                    onClick={() => openKvModal(p)}
                    className="inline-flex items-center gap-1 rounded-lg border border-slate-700 bg-slate-900 px-2.5 py-0.5 text-[11px] font-semibold text-slate-200 hover:border-indigo-500"
                  >
                    <Database className="w-3 h-3 text-indigo-400" />
                    Storage KV
                  </button>
                  {dashLayer && (
                    <button
                      onClick={() => {
                        const nonce =
                          typeof crypto !== 'undefined' && typeof crypto.randomUUID === 'function'
                            ? crypto.randomUUID()
                            : `n-${Date.now()}-${Math.random().toString(36).slice(2)}`;
                        setConfigPlugin({
                          plugin: p,
                          entrypoint: dashLayer.entrypoint,
                          heightPx: dashLayer.heightPx,
                          nonce,
                        });
                      }}
                      className="inline-flex items-center gap-1 rounded-lg border border-indigo-500/40 bg-indigo-500/15 px-2.5 py-0.5 text-[11px] font-semibold text-indigo-300"
                    >
                      <Settings className="w-3 h-3" />
                      Configura UI
                    </button>
                  )}
                  <button
                    onClick={async () => {
                      await api.togglePlugin(p.id, !p.enabled);
                      await onRefresh();
                    }}
                    className={`rounded-full px-2.5 py-0.5 text-[11px] font-semibold ${
                      p.enabled ? 'bg-emerald-500/20 text-emerald-300' : 'bg-slate-800 text-slate-400'
                    }`}
                  >
                    {p.enabled ? 'Attivo' : 'Disabilitato'}
                  </button>
                </div>
                {wasmResultByPlugin[p.id] && (
                  <div className="w-full rounded-lg border border-slate-800 bg-slate-900 px-2.5 py-1.5 text-[11px] font-mono">
                    {wasmResultByPlugin[p.id].error ? (
                      <span className="text-rose-300">WASM errore: {wasmResultByPlugin[p.id].error}</span>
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
      )}

      {registryModalOpen && (
        <div
          role="dialog"
          aria-modal="true"
          aria-label="Verifica Registry Plugin Firmato"
          className="fixed inset-0 z-50 flex items-center justify-center ws-backdrop p-4"
        >
          <form
            onSubmit={handleVerifyRegistry}
            className="w-full max-w-lg rounded-2xl border border-slate-800 bg-slate-900 p-5 space-y-3"
          >
            <div className="flex items-center justify-between">
              <h4 className="font-semibold text-white text-sm flex items-center gap-2">
                <ShieldCheck className="w-4 h-4 text-indigo-400" />
                Verifica Registry Plugin Firmato (Ed25519)
              </h4>
              <button
                type="button"
                aria-label="Chiudi Verifica Registry"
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
                aria-label="Registry Envelope JSON"
                rows={4}
                required
                value={registryEnvelopeJson}
                onChange={(e) => setRegistryEnvelopeJson(e.target.value)}
                placeholder='{"registry_bytes_b64":"...","signature_b64":"...","publisher_public_key_b64":"..."}'
                className="w-full rounded-lg border border-slate-700 bg-slate-950 p-2 font-mono text-xs text-white"
              />
            </label>
            <label className="block text-xs space-y-1">
              <span className="text-slate-400">Chiave Pubblica Ed25519 Trusted (Base64, opzionale)</span>
              <input
                aria-label="Chiave Pubblica Ed25519 Registry"
                value={registryPubKeyB64}
                onChange={(e) => setRegistryPubKeyB64(e.target.value)}
                placeholder="Lascia vuoto per chiave ufficiale embedded"
                className="w-full rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 font-mono text-xs text-white"
              />
            </label>
            <div className="flex justify-end gap-2 pt-1">
              <button
                type="button"
                onClick={() => setRegistryModalOpen(false)}
                className="rounded-lg border border-slate-700 bg-slate-800 px-3 py-1.5 text-xs text-slate-200"
              >
                Annulla
              </button>
              <button
                type="submit"
                className="rounded-lg bg-indigo-600 hover:bg-indigo-500 px-3 py-1.5 text-xs font-semibold text-white"
              >
                Verifica &amp; Carica Catalogo
              </button>
            </div>
          </form>
        </div>
      )}

      {configPlugin && (
        <div
          role="dialog"
          aria-modal="true"
          aria-label={`Impostazioni Plugin ${configPlugin.plugin.name}`}
          className="fixed inset-0 z-50 flex items-center justify-center ws-backdrop p-4"
        >
          <div className="w-full max-w-2xl rounded-2xl border border-slate-800 bg-slate-900 p-4 space-y-3">
            <div className="flex items-center justify-between">
              <div>
                <h4 className="font-semibold text-white text-sm">
                  Impostazioni Plugin — {configPlugin.plugin.name}
                </h4>
                <p className="text-[11px] font-mono text-slate-400">{configPlugin.entrypoint}</p>
              </div>
              <button
                aria-label="Chiudi Configurazione Plugin"
                onClick={() => setConfigPlugin(null)}
                className="rounded-lg p-1.5 text-slate-400 hover:bg-slate-800 hover:text-white"
              >
                <X className="w-4 h-4" />
              </button>
            </div>
            <iframe
              ref={configIframeRef}
              title={`Configurazione ${configPlugin.plugin.name}`}
              sandbox="allow-scripts"
              src={(() => {
                const base = api.getPluginAssetUrl(configPlugin.plugin.id, configPlugin.entrypoint);
                const sep = base.includes('?') ? '&' : '?';
                return `${base}${sep}nonce=${encodeURIComponent(configPlugin.nonce)}`;
              })()}
              style={{ height: `${configPlugin.heightPx}px` }}
              className="w-full rounded-xl border border-slate-800 bg-slate-950"
            />
          </div>
        </div>
      )}

      {kvPlugin && (
        <div
          className="fixed inset-0 z-50 flex items-center justify-center ws-backdrop p-4"
          role="dialog"
          aria-modal="true"
          aria-label="Storage KV Plugin"
        >
          <div className="w-full max-w-lg rounded-2xl border border-slate-700 bg-slate-900 p-5 space-y-3">
            <div className="flex items-center justify-between">
              <div>
                <h4 className="font-semibold text-white text-sm flex items-center gap-2">
                  <Database className="w-4 h-4 text-indigo-400" />
                  Storage KV — {kvPlugin.name}
                </h4>
                <p className="text-[11px] font-mono text-slate-400">plugin_{kvPlugin.id}_*</p>
              </div>
              <button
                type="button"
                aria-label="Chiudi Storage KV Plugin"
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
                  onNotify(`Chiave KV salvata su ${kvPlugin.name}`);
                } catch (err) {
                  setKvError((err as Error).message);
                }
              }}
              className="flex flex-col sm:flex-row gap-2 text-xs"
            >
              <input
                aria-label="Chiave KV"
                placeholder="Chiave"
                value={kvNewKey}
                onChange={(e) => setKvNewKey(e.target.value)}
                className="flex-1 rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 font-mono text-white"
              />
              <input
                aria-label="Valore KV"
                placeholder="Valore"
                value={kvNewVal}
                onChange={(e) => setKvNewVal(e.target.value)}
                className="flex-1 rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-white"
              />
              <button
                type="submit"
                className="rounded-lg bg-indigo-600 hover:bg-indigo-500 px-3 py-1.5 font-semibold text-white shrink-0"
              >
                Salva chiave
              </button>
            </form>

            <div className="space-y-1.5 max-h-64 overflow-y-auto">
              {Object.keys(kvEntries).length === 0 ? (
                <p className="text-xs text-slate-400">Nessuna chiave KV salvata.</p>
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
                      aria-label={`Elimina chiave ${k}`}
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
        </div>
      )}
    </div>
  );
};
