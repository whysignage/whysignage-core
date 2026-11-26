import React, { useEffect, useState } from 'react';
import { BadgeCheck, Download, Package, Search, Settings, Trash2, X } from 'lucide-react';
import { api } from '../api';
import { useI18n } from '../i18n';
import type { CatalogPlugin, InstalledPlugin } from '../types';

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
  const [configPlugin, setConfigPlugin] = useState<{
    plugin: InstalledPlugin;
    entrypoint: string;
    heightPx: number;
  } | null>(null);

  useEffect(() => {
    if (!configPlugin) return;
    const onMessage = async (ev: MessageEvent) => {
      if (ev.data && typeof ev.data === 'object' && ev.data.type === 'whysignage:save_config') {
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

  const installedIds = new Set(installed.map((p) => p.id));

  const filtered = catalog.filter((entry) => {
    const matchesCat = category === 'all' || entry.categories.includes(category);
    const hay = `${entry.id} ${entry.name} ${entry.description}`.toLowerCase();
    const matchesQ = !query.trim() || hay.includes(query.trim().toLowerCase());
    return matchesCat && matchesQ;
  });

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
          {['all', 'widgets', 'wayfinder', 'integrations', 'ai-edge', 'utilities'].map((c) => (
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
        </div>
      </div>

      <div className="grid grid-cols-1 md:grid-cols-2 lg:grid-cols-3 gap-4">
        {filtered.map((entry) => {
          const isInstalled = installedIds.has(entry.id);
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
                </div>
                <p className="text-xs text-slate-300 mt-2">{entry.description}</p>
                <p className="text-[11px] text-slate-500 mt-1">{entry.changelog}</p>
              </div>

              <div className="flex items-center justify-between pt-2 border-t border-slate-800">
                <span className="text-[11px] text-slate-400">{entry.license}</span>
                {isInstalled ? (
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
                ) : (
                  <button
                    onClick={async () => {
                      await api.installPlugin({ plugin_id: entry.id });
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
            return (
              <div
                key={p.id}
                className="flex items-center justify-between rounded-lg bg-slate-950/70 px-3 py-2 text-xs"
              >
                <div>
                  <span className="font-semibold text-white">{p.name}</span>
                  <span className="ml-2 font-mono text-slate-400">v{p.version}</span>
                </div>
                <div className="flex items-center gap-2">
                  {dashLayer && (
                    <button
                      onClick={() =>
                        setConfigPlugin({
                          plugin: p,
                          entrypoint: dashLayer.entrypoint,
                          heightPx: dashLayer.heightPx,
                        })
                      }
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
              </div>
            );
          })}
        </div>
      )}

      {configPlugin && (
        <div className="fixed inset-0 z-50 flex items-center justify-center bg-slate-950/80 p-4">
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
              title={`Configurazione ${configPlugin.plugin.name}`}
              sandbox="allow-scripts"
              src={api.getPluginAssetUrl(configPlugin.plugin.id, configPlugin.entrypoint)}
              style={{ height: `${configPlugin.heightPx}px` }}
              className="w-full rounded-xl border border-slate-800 bg-slate-950"
            />
          </div>
        </div>
      )}
    </div>
  );
};
