import React, { useEffect, useState } from 'react';
import {
  Copy,
  ExternalLink,
  KeyRound,
  Plus,
  RefreshCw,
  ShieldCheck,
  Trash2,
} from 'lucide-react';
import { api, getMediaContentUrl } from '../api';
import type { AuthWebSource } from '../types';

interface AuthDashboardsViewProps {
  onNotify: (msg: string) => void;
  onRefresh: () => Promise<void>;
}

export const AuthDashboardsView: React.FC<AuthDashboardsViewProps> = ({
  onNotify,
  onRefresh,
}) => {
  const [sources, setSources] = useState<AuthWebSource[]>([]);
  const [loading, setLoading] = useState(true);
  const [busyId, setBusyId] = useState<string | null>(null);
  const [creating, setCreating] = useState(false);

  const [name, setName] = useState('');
  const [targetUrl, setTargetUrl] = useState('');
  const [mode, setMode] = useState<'snapshot' | 'proxy'>('snapshot');
  const [authType, setAuthType] = useState<'bearer' | 'basic' | 'cookie' | 'custom_header' | 'form'>(
    'bearer'
  );
  const [refreshIntervalS, setRefreshIntervalS] = useState(300);
  const [viewportWidth, setViewportWidth] = useState(1920);
  const [viewportHeight, setViewportHeight] = useState(1080);

  const [tokenSecret, setTokenSecret] = useState('');
  const [usernameSecret, setUsernameSecret] = useState('');
  const [passwordSecret, setPasswordSecret] = useState('');
  const [cookieSecret, setCookieSecret] = useState('');
  const [headerNameSecret, setHeaderNameSecret] = useState('X-API-Key');
  const [headerValueSecret, setHeaderValueSecret] = useState('');

  const loadSources = async () => {
    setLoading(true);
    try {
      const list = await api.listAuthWebSources();
      setSources(list || []);
    } catch (err) {
      onNotify(err instanceof Error ? err.message : 'Errore caricamento Auth Dashboards');
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    void loadSources();
  }, []);

  const handleCreate = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!targetUrl.trim()) return;
    setCreating(true);
    try {
      const credentials: Record<string, string> = {};
      if (authType === 'bearer' && tokenSecret.trim()) {
        credentials.token = tokenSecret.trim();
      } else if ((authType === 'basic' || authType === 'form') && usernameSecret.trim()) {
        credentials.username = usernameSecret.trim();
        credentials.password = passwordSecret;
      } else if (authType === 'cookie' && cookieSecret.trim()) {
        credentials.cookie = cookieSecret.trim();
      } else if (authType === 'custom_header' && headerNameSecret.trim()) {
        credentials.header_name = headerNameSecret.trim();
        credentials.header_value = headerValueSecret;
      }

      await api.createAuthWebSource({
        name: name.trim() || targetUrl.trim(),
        target_url: targetUrl.trim(),
        auth_type: authType,
        credentials,
        refresh_interval_s: Number(refreshIntervalS) || 300,
        mode,
        viewport_width: Number(viewportWidth) || 1920,
        viewport_height: Number(viewportHeight) || 1080,
        enabled: true,
      });

      setName('');
      setTargetUrl('');
      setTokenSecret('');
      setUsernameSecret('');
      setPasswordSecret('');
      setCookieSecret('');
      setHeaderValueSecret('');
      await loadSources();
      onNotify('Dashboard autenticata creata (credenziali cifrate AES-GCM nel vault)');
    } catch (err) {
      onNotify(err instanceof Error ? err.message : 'Creazione fallita');
    } finally {
      setCreating(false);
    }
  };

  return (
    <div className="space-y-6">
      <div className="flex flex-col sm:flex-row sm:items-center sm:justify-between gap-3">
        <div>
          <h2 className="text-lg font-semibold text-white flex items-center gap-2">
            <KeyRound className="w-5 h-5 text-indigo-400" />
            Dashboard Web Autenticate (Vault AES-GCM &amp; Reverse Proxy)
          </h2>
          <p className="text-xs text-slate-300 mt-1">
            Sincronizza Grafana, Power BI o KPI ERP lato server come snapshot CAS oppure instradali tramite reverse proxy sicuro senza esporre token ai player.
          </p>
        </div>
        <button
          type="button"
          onClick={() => void loadSources()}
          className="inline-flex items-center gap-1.5 rounded-lg border border-slate-700 bg-slate-900 hover:border-indigo-500 px-3 py-1.5 text-xs font-semibold text-slate-200 self-start"
        >
          <RefreshCw className="w-3.5 h-3.5" />
          Aggiorna
        </button>
      </div>

      <form
        onSubmit={handleCreate}
        className="rounded-2xl border border-slate-800 bg-[var(--ws-panel)] p-5 space-y-4"
      >
        <div className="text-sm font-semibold text-white flex items-center gap-2">
          <Plus className="w-4 h-4 text-emerald-400" />
          Nuova Sorgente Dashboard Autenticata
        </div>

        <div className="grid grid-cols-1 md:grid-cols-3 gap-3 text-xs">
          <label className="block text-slate-200">
            Nome Dashboard
            <input
              aria-label="Nome Dashboard"
              type="text"
              value={name}
              onChange={(e) => setName(e.target.value)}
              placeholder="es. Grafana Produzione"
              className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-white"
            />
          </label>
          <label className="block text-slate-200 md:col-span-2">
            URL Endpoint
            <input
              aria-label="URL Dashboard"
              type="url"
              required
              value={targetUrl}
              onChange={(e) => setTargetUrl(e.target.value)}
              placeholder="https://grafana.internal/d/kpi-floor"
              className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-white font-mono"
            />
          </label>
          <label className="block text-slate-200">
            Modalità Erogazione
            <select
              aria-label="Modalità Erogazione"
              value={mode}
              onChange={(e) => setMode(e.target.value as 'snapshot' | 'proxy')}
              className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-white"
            >
              <option value="snapshot">Snapshot CAS Periodico</option>
              <option value="proxy">Reverse Proxy Autenticato</option>
            </select>
          </label>
          <label className="block text-slate-200">
            Schema Autenticazione
            <select
              aria-label="Schema Autenticazione"
              value={authType}
              onChange={(e) =>
                setAuthType(
                  e.target.value as 'bearer' | 'basic' | 'cookie' | 'custom_header' | 'form'
                )
              }
              className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-white"
            >
              <option value="bearer">Bearer Token</option>
              <option value="basic">HTTP Basic Auth</option>
              <option value="cookie">Session Cookie</option>
              <option value="custom_header">Header Custom</option>
              <option value="form">Form Login</option>
            </select>
          </label>
          <div className="grid grid-cols-3 gap-2">
            <label className="block text-slate-200">
              Refresh (s)
              <input
                aria-label="Intervallo Refresh secondi"
                type="number"
                min={30}
                value={refreshIntervalS}
                onChange={(e) => setRefreshIntervalS(Number(e.target.value))}
                className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-2 text-white font-mono"
              />
            </label>
            <label className="block text-slate-200">
              Viewport W
              <input
                aria-label="Viewport Larghezza"
                type="number"
                min={320}
                value={viewportWidth}
                onChange={(e) => setViewportWidth(Number(e.target.value))}
                className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-2 text-white font-mono"
              />
            </label>
            <label className="block text-slate-200">
              Viewport H
              <input
                aria-label="Viewport Altezza"
                type="number"
                min={240}
                value={viewportHeight}
                onChange={(e) => setViewportHeight(Number(e.target.value))}
                className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-2 text-white font-mono"
              />
            </label>
          </div>
        </div>

        <div className="grid grid-cols-1 md:grid-cols-2 gap-3 text-xs">
          {authType === 'bearer' && (
            <label className="block text-slate-200 md:col-span-2">
              Bearer Token
              <input
                aria-label="Bearer Token"
                type="password"
                value={tokenSecret}
                onChange={(e) => setTokenSecret(e.target.value)}
                placeholder="glsa_..."
                className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-white font-mono"
              />
            </label>
          )}
          {(authType === 'basic' || authType === 'form') && (
            <>
              <label className="block text-slate-200">
                Username
                <input
                  aria-label="Username Dashboard"
                  type="text"
                  value={usernameSecret}
                  onChange={(e) => setUsernameSecret(e.target.value)}
                  className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-white"
                />
              </label>
              <label className="block text-slate-200">
                Password
                <input
                  aria-label="Password Dashboard"
                  type="password"
                  value={passwordSecret}
                  onChange={(e) => setPasswordSecret(e.target.value)}
                  className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-white"
                />
              </label>
            </>
          )}
          {authType === 'cookie' && (
            <label className="block text-slate-200 md:col-span-2">
              Cookie Header
              <input
                aria-label="Cookie Header"
                type="password"
                value={cookieSecret}
                onChange={(e) => setCookieSecret(e.target.value)}
                placeholder="session=..."
                className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-white font-mono"
              />
            </label>
          )}
          {authType === 'custom_header' && (
            <>
              <label className="block text-slate-200">
                Nome Header
                <input
                  aria-label="Nome Header Custom"
                  type="text"
                  value={headerNameSecret}
                  onChange={(e) => setHeaderNameSecret(e.target.value)}
                  className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-white font-mono"
                />
              </label>
              <label className="block text-slate-200">
                Valore Header
                <input
                  aria-label="Valore Header Custom"
                  type="password"
                  value={headerValueSecret}
                  onChange={(e) => setHeaderValueSecret(e.target.value)}
                  className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-white font-mono"
                />
              </label>
            </>
          )}
        </div>

        <button
          type="submit"
          disabled={creating || !targetUrl.trim()}
          className="inline-flex items-center gap-2 rounded-lg bg-indigo-600 hover:bg-indigo-500 disabled:opacity-50 px-4 py-2 text-xs font-semibold text-white"
        >
          <ShieldCheck className="w-4 h-4" />
          {creating ? 'Salvataggio nel Vault...' : 'Salva Dashboard Autenticata'}
        </button>
      </form>

      <div className="rounded-2xl border border-slate-800 bg-[var(--ws-panel)] p-5 space-y-3">
        <div className="text-sm font-semibold text-white">
          Sorgenti Configurate ({sources.length})
        </div>

        {loading ? (
          <div className="text-xs text-slate-300">Caricamento...</div>
        ) : sources.length === 0 ? (
          <div className="text-xs text-slate-300">
            Nessuna dashboard autenticata configurata.
          </div>
        ) : (
          <div className="space-y-2.5">
            {sources.map((src) => {
              const proxyPath = `/api/v1/device/auth-proxy/${src.id}`;
              return (
                <div
                  key={src.id}
                  className="flex flex-col md:flex-row md:items-center justify-between gap-3 rounded-xl border border-slate-800 bg-[var(--ws-recessed)] p-3.5 text-xs"
                >
                  <div className="space-y-1 min-w-0">
                    <div className="flex flex-wrap items-center gap-2">
                      <span className="font-semibold text-white">{src.name}</span>
                      <span className="rounded bg-indigo-500/20 border border-indigo-500/40 px-2 py-0.5 text-[10px] font-semibold text-indigo-200 uppercase">
                        {src.mode}
                      </span>
                      <span className="rounded bg-slate-800 px-2 py-0.5 text-[10px] text-slate-200 font-mono">
                        {src.auth_type}
                      </span>
                      {src.has_secret && (
                        <span className="rounded bg-emerald-500/15 border border-emerald-500/35 px-2 py-0.5 text-[10px] font-semibold text-emerald-300">
                          Vault Cifrato
                        </span>
                      )}
                    </div>
                    <div className="font-mono text-[11px] text-slate-300 truncate">
                      {src.target_url}
                    </div>
                    <div className="flex flex-wrap items-center gap-3 text-[11px] text-slate-300">
                      <span>Refresh: {src.refresh_interval_s}s</span>
                      <span>
                        Viewport: {src.viewport_width}×{src.viewport_height}
                      </span>
                      {src.last_sync_at && <span>Ultimo sync: {src.last_sync_at}</span>}
                      {src.last_error && (
                        <span className="text-rose-300">Errore: {src.last_error}</span>
                      )}
                    </div>
                  </div>

                  <div className="flex flex-wrap items-center gap-2 shrink-0">
                    <button
                      type="button"
                      disabled={busyId === src.id}
                      onClick={async () => {
                        setBusyId(src.id);
                        try {
                          const asset = await api.syncAuthWebSource(src.id);
                          await Promise.all([loadSources(), onRefresh()]);
                          onNotify(`Snapshot sincronizzato in CAS (${asset.filename})`);
                        } catch (err) {
                          onNotify(err instanceof Error ? err.message : 'Sync fallito');
                        } finally {
                          setBusyId(null);
                        }
                      }}
                      className="inline-flex items-center gap-1 rounded-lg bg-cyan-600 hover:bg-cyan-500 disabled:opacity-50 px-2.5 py-1.5 font-semibold text-white"
                    >
                      <RefreshCw className="w-3.5 h-3.5" />
                      {busyId === src.id ? 'Sync...' : 'Sincronizza ora'}
                    </button>

                    {src.last_snapshot_media_id && (
                      <a
                        href={getMediaContentUrl(src.last_snapshot_media_id)}
                        target="_blank"
                        rel="noreferrer"
                        className="inline-flex items-center gap-1 rounded-lg border border-slate-700 bg-slate-900 hover:border-indigo-500 px-2.5 py-1.5 font-semibold text-slate-200"
                      >
                        <ExternalLink className="w-3.5 h-3.5" />
                        Snapshot
                      </a>
                    )}

                    <button
                      type="button"
                      onClick={async () => {
                        try {
                          await navigator.clipboard?.writeText(proxyPath);
                        } catch {
                          // Safe outside browser clipboard permission.
                        }
                        onNotify(`Endpoint device proxy copiato: ${proxyPath}`);
                      }}
                      className="inline-flex items-center gap-1 rounded-lg border border-slate-700 bg-slate-900 hover:border-indigo-500 px-2.5 py-1.5 font-semibold text-slate-200"
                    >
                      <Copy className="w-3.5 h-3.5" />
                      Copia Proxy URL
                    </button>

                    <button
                      type="button"
                      aria-label={`Elimina sorgente ${src.name}`}
                      onClick={async () => {
                        await api.deleteAuthWebSource(src.id);
                        await loadSources();
                        onNotify(`Dashboard ${src.name} rimossa`);
                      }}
                      className="inline-flex items-center gap-1 rounded-lg border border-rose-500/40 bg-rose-500/10 hover:bg-rose-500/20 px-2.5 py-1.5 font-semibold text-rose-300"
                    >
                      <Trash2 className="w-3.5 h-3.5" />
                      Elimina
                    </button>
                  </div>
                </div>
              );
            })}
          </div>
        )}
      </div>
    </div>
  );
};
