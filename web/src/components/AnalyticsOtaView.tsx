import React, { useMemo, useState } from 'react';
import { BarChart3, Download, Filter, Rocket, Trash2, Upload } from 'lucide-react';
import { api } from '../api';
import { useI18n } from '../i18n';
import type {
  Device,
  DeviceGroup,
  InteractionAnalytics,
  MediaAsset,
  OTARelease,
  ProofOfPlayRecord,
} from '../types';
import { SmartUpdatesCenter } from './SmartUpdatesCenter';

interface AnalyticsOtaViewProps {
  popRecords: ProofOfPlayRecord[];
  interactions: InteractionAnalytics | null;
  otaReleases: OTARelease[];
  devices?: Device[];
  groups?: DeviceGroup[];
  media?: MediaAsset[];
  permissions?: string[];
  isCloudHost?: boolean;
  onRefresh: () => Promise<void>;
  onNotify: (msg: string) => void;
}

export const AnalyticsOtaView: React.FC<AnalyticsOtaViewProps> = ({
  popRecords,
  interactions,
  otaReleases,
  devices = [],
  groups = [],
  media = [],
  permissions = ['*'],
  isCloudHost = false,
  onRefresh,
  onNotify,
}) => {
  const { t } = useI18n();
  const can = (perm: string) => permissions.includes('*') || permissions.includes(perm);
  const canManageOTA = can('ota.manage');
  const canSystemUpdate = can('system.update');
  const [channel, setChannel] = useState('stable');
  const [version, setVersion] = useState('0.2.0');
  const [osType, setOsType] = useState('linux');
  const [arch, setArch] = useState('amd64');
  const [minCoreVersion, setMinCoreVersion] = useState('');
  const [urgentRelease, setUrgentRelease] = useState(false);
  const [releaseNotes, setReleaseNotes] = useState('');
  const [filterDeviceId, setFilterDeviceId] = useState('');
  const [filterMediaId, setFilterMediaId] = useState('');
  const [filterFrom, setFilterFrom] = useState('');
  const [filterTo, setFilterTo] = useState('');
  const [filteredPop, setFilteredPop] = useState<ProofOfPlayRecord[] | null>(null);
  const [showAllPop, setShowAllPop] = useState(false);
  const [exporting, setExporting] = useState(false);

  const displayedPop = filteredPop ?? popRecords;

  const mediaSummary = useMemo(() => {
    const agg = new Map<
      string,
      { label: string; count: number; totalMs: number; devices: Set<string> }
    >();
    for (const r of displayedPop) {
      const key = r.media_id || r.filename || 'unknown';
      const cur = agg.get(key) || {
        label: r.filename || r.media_id,
        count: 0,
        totalMs: 0,
        devices: new Set<string>(),
      };
      cur.count += 1;
      cur.totalMs += r.played_ms || 0;
      if (r.device_id) cur.devices.add(r.device_id);
      agg.set(key, cur);
    }
    return Array.from(agg.values()).sort((a, b) => b.totalMs - a.totalMs);
  }, [displayedPop]);

  const handleApplyFilters = async () => {
    const rows = await api.listProofOfPlayFiltered({
      device_id: filterDeviceId || undefined,
      media_id: filterMediaId || undefined,
      from: filterFrom || undefined,
      to: filterTo || undefined,
    });
    setFilteredPop(rows);
    onNotify(`Trovati ${rows.length} passaggi Proof-of-Play`);
  };

  const handleExport = async (format: 'csv' | 'json' | 'pdf') => {
    setExporting(true);
    try {
      const blob = await api.exportProofOfPlay(format, {
        device_id: filterDeviceId || undefined,
        media_id: filterMediaId || undefined,
        from: filterFrom || undefined,
        to: filterTo || undefined,
      });
      const url = typeof URL.createObjectURL === 'function' ? URL.createObjectURL(blob) : '';
      if (url) {
        const a = document.createElement('a');
        a.href = url;
        a.download = `whysignage-proof-of-play.${format}`;
        a.click();
        URL.revokeObjectURL(url);
      }
      onNotify(`Report Proof-of-Play (${format.toUpperCase()}) scaricato`);
    } finally {
      setExporting(false);
    }
  };

  const handleUploadOTA = async (files: FileList | null) => {
    if (!files || files.length === 0) return;
    await api.uploadOTARelease(files[0], {
      channel,
      version,
      os_type: osType,
      arch,
      min_core_version: minCoreVersion.trim() || undefined,
      urgent: urgentRelease || undefined,
      release_notes: releaseNotes.trim() || undefined,
    });
    setReleaseNotes('');
    setMinCoreVersion('');
    setUrgentRelease(false);
    await onRefresh();
    onNotify(`Rilascio OTA ${version} (${channel}) firmato Ed25519!`);
  };

  const handleRolloutOTA = async (rel: OTARelease) => {
    const res = await api.rolloutOTARelease(rel.id);
    onNotify(
      `Rollout v${res.version} (${res.channel}): inviato a ${res.dispatched_count}/${res.targeted_count} display compatibili.`
    );
  };

  const handlePromoteOTA = async (rel: OTARelease, targetChannel: string) => {
    await api.promoteOTARelease(rel.id, targetChannel);
    await onRefresh();
    onNotify(`Release v${rel.version} impostata come attiva su canale ${targetChannel}.`);
  };

  return (
    <div className="space-y-6">
      {/* Touch Interaction KPIs */}
      <div className="rounded-2xl border border-slate-800 bg-[var(--ws-panel)] overflow-hidden grid grid-cols-1 sm:grid-cols-3 divide-y sm:divide-y-0 sm:divide-x divide-slate-800/80">
        <div className="p-5">
          <div className="text-xs font-medium text-slate-400">Interazioni Touch Totali</div>
          <div className="text-3xl font-bold tracking-tight text-white mt-1.5 ws-kpi-num">
            {interactions?.total_events ?? 0}
          </div>
        </div>
        <div className="p-5">
          <div className="text-xs font-medium text-slate-400">Durata Media Sessione</div>
          <div className="text-3xl font-bold tracking-tight text-white mt-1.5 ws-kpi-num">
            {((interactions?.avg_session_ms ?? 0) / 1000).toFixed(1)}s
          </div>
        </div>
        <div className="p-5">
          <div className="text-xs font-medium text-slate-400">Passaggi Proof-of-Play</div>
          <div className="text-3xl font-bold tracking-tight text-emerald-300 mt-1.5 ws-kpi-num">
            {displayedPop.length}
          </div>
        </div>
      </div>

      {/* Zone Touch Heatmap & Top Wayfinder/Deeplink Analytics */}
      <div className="grid grid-cols-1 lg:grid-cols-2 gap-4">
        <div className="rounded-xl border border-slate-800 bg-slate-900/70 p-4 space-y-2.5">
          <h3 className="text-sm font-semibold text-white">Heatmap Zone Interattive</h3>
          {Object.entries(interactions?.by_zone ?? {}).length === 0 ? (
            <p className="text-xs text-slate-500">Nessun evento interattivo per zona registrato.</p>
          ) : (
            <div className="space-y-2">
              {(() => {
                const entries = Object.entries(interactions?.by_zone ?? {}).sort((a, b) => b[1] - a[1]);
                const maxVal = Math.max(1, ...entries.map(([, c]) => c));
                return entries.map(([zoneId, count]) => (
                  <div key={zoneId} className="space-y-1 text-xs">
                    <div className="flex justify-between text-slate-300 font-mono">
                      <span>{zoneId}</span>
                      <span>{count} eventi</span>
                    </div>
                    <div className="h-2 rounded-full bg-slate-950 overflow-hidden">
                      <div
                        className="h-full bg-indigo-500"
                        style={{ width: `${Math.round((count / maxVal) * 100)}%` }}
                      />
                    </div>
                  </div>
                ));
              })()}
            </div>
          )}
          {interactions?.heatmap_grid && interactions.heatmap_grid.spatial_points > 0 && (
            <div className="pt-3 border-t border-slate-800/80 space-y-1.5">
              <div className="flex items-center justify-between text-[11px] text-slate-400">
                <span>Mappa Spaziale 2D Schermo</span>
                <span className="font-mono">{interactions.heatmap_grid.spatial_points} tocchi</span>
              </div>
              <div
                data-testid="touch-spatial-heatmap"
                className="grid grid-cols-8 gap-1 aspect-video rounded-lg border border-slate-800 bg-slate-950 p-1.5"
              >
                {interactions.heatmap_grid.cells.flatMap((row, rIdx) =>
                  row.map((val, cIdx) => {
                    const maxCell = Math.max(1, interactions.heatmap_grid?.max ?? 1);
                    const ratio = val / maxCell;
                    const bgClass =
                      val === 0
                        ? 'bg-slate-900/70'
                        : ratio >= 0.75
                        ? 'bg-rose-500/85'
                        : ratio >= 0.4
                        ? 'bg-amber-500/75'
                        : 'bg-sky-500/60';
                    return (
                      <div
                        key={`${rIdx}-${cIdx}`}
                        title={`Cella (${cIdx},${rIdx}): ${val} tocchi`}
                        className={`rounded-sm flex items-center justify-center text-[10px] font-mono text-white/90 ${bgClass}`}
                      >
                        {val > 0 ? val : ''}
                      </div>
                    );
                  })
                )}
              </div>
            </div>
          )}
        </div>

        <div className="rounded-xl border border-slate-800 bg-slate-900/70 p-4 space-y-2.5">
          <h3 className="text-sm font-semibold text-white">Top Percorsi Wayfinder &amp; Deeplink</h3>
          {Object.entries(interactions?.top_wayfinder_routes ?? {}).length > 0 && (
            <div data-testid="wayfinder-top-routes" className="space-y-1.5 pb-2 border-b border-slate-800/80">
              <div className="text-[11px] font-medium text-sky-400">
                Destinazioni Wayfinder più cercate
              </div>
              {(() => {
                const entries = Object.entries(interactions?.top_wayfinder_routes ?? {})
                  .sort((a, b) => b[1] - a[1])
                  .slice(0, 8);
                const maxRoute = Math.max(1, ...entries.map(([, c]) => c));
                return entries.map(([routeLabel, count]) => (
                  <div key={routeLabel} className="space-y-1 text-xs">
                    <div className="flex items-center justify-between">
                      <span className="text-slate-200 truncate">{routeLabel}</span>
                      <span className="font-mono text-white shrink-0 ml-2">{count}</span>
                    </div>
                    <div className="h-1.5 rounded-full bg-slate-800 overflow-hidden">
                      <div
                        className="h-full rounded-full bg-sky-500"
                        style={{ width: `${Math.max(8, Math.round((count / maxRoute) * 100))}%` }}
                      />
                    </div>
                  </div>
                ));
              })()}
            </div>
          )}
          {Object.entries(interactions?.by_deeplink ?? {}).length === 0 &&
          Object.entries(interactions?.top_wayfinder_routes ?? {}).length === 0 ? (
            <p className="text-xs text-slate-500">Nessun deeplink o rotta Wayfinder registrata.</p>
          ) : Object.entries(interactions?.by_deeplink ?? {}).length > 0 ? (
            <div className="space-y-1.5 text-xs">
              {Object.entries(interactions?.by_deeplink ?? {})
                .sort((a, b) => b[1] - a[1])
                .slice(0, 8)
                .map(([uri, count]) => (
                  <div
                    key={uri}
                    className="flex items-center justify-between rounded-lg bg-slate-950/70 px-3 py-1.5"
                  >
                    <span className="font-mono text-indigo-300 truncate">{uri}</span>
                    <span className="font-semibold text-white shrink-0 ml-2">{count}</span>
                  </div>
                ))}
            </div>
          ) : null}
        </div>
      </div>

      {/* Proof-of-Play */}
      <div className="rounded-xl border border-slate-800 bg-slate-900/70 p-4 space-y-3">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <h3 className="text-sm font-semibold text-white flex items-center gap-2">
            <BarChart3 className="w-4 h-4 text-indigo-400" />
            {t('analytics.pop')}
          </h3>
          <div className="flex flex-wrap items-center gap-2">
            <button
              type="button"
              disabled={exporting}
              onClick={() => void handleExport('csv')}
              className="inline-flex items-center gap-1.5 rounded-lg bg-slate-800 hover:bg-slate-700 px-3 py-1.5 text-xs font-semibold text-white"
            >
              <Download className="w-3.5 h-3.5" />
              {t('analytics.exportCsv')}
            </button>
            <button
              type="button"
              disabled={exporting}
              onClick={() => void handleExport('json')}
              className="inline-flex items-center gap-1.5 rounded-lg bg-slate-800 hover:bg-slate-700 px-3 py-1.5 text-xs font-semibold text-white"
            >
              <Download className="w-3.5 h-3.5" />
              Esporta JSON
            </button>
            <button
              type="button"
              disabled={exporting}
              onClick={() => void handleExport('pdf')}
              className="inline-flex items-center gap-1.5 rounded-lg bg-indigo-600 hover:bg-indigo-500 px-3 py-1.5 text-xs font-semibold text-white"
            >
              <Download className="w-3.5 h-3.5" />
              Esporta PDF
            </button>
          </div>
        </div>

        <div className="grid grid-cols-1 sm:grid-cols-5 gap-2 text-xs">
          <select
            aria-label="Filtra PoP per dispositivo"
            value={filterDeviceId}
            onChange={(e) => setFilterDeviceId(e.target.value)}
            className="rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-white"
          >
            <option value="">Tutti i display</option>
            {devices.map((d) => (
              <option key={d.id} value={d.id}>
                {d.name || d.hostname || d.id}
              </option>
            ))}
          </select>
          <select
            aria-label="Filtra PoP per media"
            value={filterMediaId}
            onChange={(e) => setFilterMediaId(e.target.value)}
            className="rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-white"
          >
            <option value="">Tutti i media</option>
            {media.map((m) => (
              <option key={m.id} value={m.id}>
                {m.filename}
              </option>
            ))}
          </select>
          <input
            type="date"
            aria-label="PoP data inizio"
            value={filterFrom}
            onChange={(e) => setFilterFrom(e.target.value)}
            className="rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-white"
          />
          <input
            type="date"
            aria-label="PoP data fine"
            value={filterTo}
            onChange={(e) => setFilterTo(e.target.value)}
            className="rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-white"
          />
          <button
            type="button"
            onClick={() => void handleApplyFilters()}
            className="inline-flex items-center justify-center gap-1.5 rounded-lg bg-blue-600 hover:bg-blue-500 px-3 py-1.5 font-semibold text-white"
          >
            <Filter className="w-3.5 h-3.5" />
            Applica Filtri
          </button>
        </div>

        {mediaSummary.length > 0 && (
          <div className="rounded-lg border border-slate-800 bg-slate-950/60 p-3 space-y-1.5 text-xs">
            <div className="font-semibold text-slate-300">Riepilogo per Contenuto</div>
            <div className="grid grid-cols-1 sm:grid-cols-3 gap-2">
              {mediaSummary.slice(0, 6).map((s) => (
                <div
                  key={s.label}
                  className="rounded border border-slate-800 bg-[var(--ws-panel)] px-2.5 py-1.5 flex items-center justify-between gap-2"
                >
                  <span className="truncate font-medium text-white">{s.label}</span>
                  <span className="font-mono text-[11px] text-emerald-300 shrink-0 ws-kpi-num">
                    {s.count}× • {(s.totalMs / 1000).toFixed(0)}s • {s.devices.size} schermi
                  </span>
                </div>
              ))}
            </div>
          </div>
        )}

        {displayedPop.length === 0 ? (
          <p className="text-xs text-slate-400">Nessun passaggio Proof-of-Play registrato.</p>
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full text-left text-xs">
              <thead className="text-slate-400 border-b border-slate-800">
                <tr>
                  <th className="py-2 pr-3">Device</th>
                  <th className="py-2 pr-3">Zona</th>
                  <th className="py-2 pr-3">Media</th>
                  <th className="py-2 pr-3">Inizio UTC</th>
                  <th className="py-2">Durata</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-slate-800/60">
                {(showAllPop ? displayedPop : displayedPop.slice(0, 20)).map((r) => (
                  <tr key={r.id}>
                    <td className="py-2 pr-3 font-mono text-slate-300">{r.device_id}</td>
                    <td className="py-2 pr-3 text-slate-300">{r.zone_id}</td>
                    <td className="py-2 pr-3 text-white">{r.filename || r.media_id}</td>
                    <td className="py-2 pr-3 font-mono text-slate-400">{r.started_at_utc}</td>
                    <td className="py-2 text-emerald-300">{(r.played_ms / 1000).toFixed(1)}s</td>
                  </tr>
                ))}
              </tbody>
            </table>
            {displayedPop.length > 20 && (
              <div className="pt-2 flex justify-end">
                <button
                  type="button"
                  onClick={() => setShowAllPop((v) => !v)}
                  className="rounded-lg border border-slate-700 bg-[var(--ws-recessed)] hover:border-blue-500 px-2.5 py-1 text-[11px] font-semibold text-slate-200"
                >
                  {showAllPop ? 'Mostra solo ultime 20' : `Mostra tutti (${displayedPop.length})`}
                </button>
              </div>
            )}
          </div>
        )}
      </div>

      {/* OTA Releases & Updates Center (RBAC-gated: visible only to ota.manage or system.update) */}
      {(canManageOTA || canSystemUpdate) && (
      <div className="rounded-xl border border-slate-800 bg-slate-900/70 p-4 space-y-4">
        <h3 className="text-sm font-semibold text-white flex items-center gap-2">
          <Rocket className="w-4 h-4 text-emerald-400" />
          {t('analytics.ota')}
        </h3>

        <SmartUpdatesCenter
          otaReleases={otaReleases}
          devices={devices}
          groups={groups}
          permissions={permissions}
          isCloudHost={isCloudHost}
          onRefresh={onRefresh}
          onNotify={onNotify}
        />

        {canManageOTA && (
        <>
        <div className="grid grid-cols-2 sm:grid-cols-6 gap-2 text-xs">
          <select
            aria-label="Canale OTA"
            value={channel}
            onChange={(e) => setChannel(e.target.value)}
            className="rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-2 text-white"
          >
            <option value="stable">Stable</option>
            <option value="beta">Beta</option>
            <option value="canary">Canary</option>
          </select>
          <input
            aria-label="Versione OTA"
            value={version}
            onChange={(e) => setVersion(e.target.value)}
            placeholder="Versione"
            className="rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-2 text-white"
          />
          <select
            aria-label="Sistema Operativo OTA"
            value={osType}
            onChange={(e) => setOsType(e.target.value)}
            className="rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-2 text-white"
          >
            <option value="linux">Linux</option>
            <option value="windows">Windows</option>
            <option value="macos">macOS</option>
            <option value="android">Android</option>
            <option value="web">Web / PWA</option>
            <option value="tizen">Samsung Tizen</option>
            <option value="webos">LG webOS</option>
          </select>
          <select
            aria-label="Architettura OTA"
            value={arch}
            onChange={(e) => setArch(e.target.value)}
            className="rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-2 text-white"
          >
            <option value="amd64">amd64</option>
            <option value="arm64">arm64</option>
            <option value="noarch">noarch</option>
          </select>
          <input
            aria-label={t('updates.minCoreVersionLabel')}
            value={minCoreVersion}
            onChange={(e) => setMinCoreVersion(e.target.value)}
            placeholder="Min Core (es. 2.52.0)"
            className="rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-2 text-white"
          />
          <label className="inline-flex items-center justify-center gap-1.5 rounded-lg bg-indigo-600 hover:bg-indigo-500 px-3 py-2 font-semibold text-white cursor-pointer">
            <Upload className="w-3.5 h-3.5" />
            Carica Binario
            <input type="file" className="hidden" onChange={(e) => handleUploadOTA(e.target.files)} />
          </label>
        </div>

        <div className="flex flex-wrap items-center gap-3">
          <input
            aria-label="Note rilascio OTA"
            value={releaseNotes}
            onChange={(e) => setReleaseNotes(e.target.value)}
            placeholder="Note di rilascio (es. Fix HDMI-CEC standby e patch sicurezza)"
            className="flex-1 min-w-[220px] rounded-lg border border-slate-700 bg-slate-950 px-3 py-1.5 text-xs text-white"
          />
          <label className="inline-flex items-center gap-1.5 text-xs text-rose-300 cursor-pointer shrink-0">
            <input
              type="checkbox"
              checked={urgentRelease}
              onChange={(e) => setUrgentRelease(e.target.checked)}
            />
            {t('updates.markUrgent')}
          </label>
        </div>

        <div className="space-y-2">
          {otaReleases.map((rel) => (
            <div
              key={rel.id}
              className="flex flex-wrap items-center justify-between gap-2 rounded-lg bg-slate-950/70 px-3 py-2 text-xs"
            >
              <div className="space-y-0.5 min-w-0">
                <div className="flex flex-wrap items-center gap-2">
                  <span className="font-semibold text-white">
                    v{rel.version} ({rel.channel})
                  </span>
                  <span className="text-slate-400">
                    {rel.os_type}/{rel.arch} • {(rel.size_bytes / (1024 * 1024)).toFixed(2)} MB • SHA-256: {rel.binary_sha256.slice(0, 12)}...
                  </span>
                  {rel.min_core_version && (
                    <span className="rounded-full bg-sky-500/15 border border-sky-500/30 px-2 py-0.5 text-[10px] font-semibold text-sky-300">
                      Core ≥ v{rel.min_core_version}
                    </span>
                  )}
                  {rel.is_urgent && (
                    <span className="rounded-full bg-rose-500/20 border border-rose-500/40 px-2 py-0.5 text-[10px] font-semibold text-rose-300">
                      {t('updates.urgentBadge')}
                    </span>
                  )}
                  {rel.signature_b64 && (
                    <span className="rounded-full bg-emerald-500/15 border border-emerald-500/30 px-2 py-0.5 text-[10px] font-semibold text-emerald-300">
                      Ed25519
                    </span>
                  )}
                </div>
                {rel.release_notes && (
                  <div className="text-[11px] text-slate-400 truncate">{rel.release_notes}</div>
                )}
              </div>
              <div className="flex items-center gap-1.5 shrink-0">
                <button
                  type="button"
                  onClick={() => void handleRolloutOTA(rel)}
                  className="rounded bg-indigo-600 hover:bg-indigo-500 px-2.5 py-1 text-[11px] font-semibold text-white"
                >
                  Distribuisci
                </button>
                <button
                  type="button"
                  onClick={() => void handlePromoteOTA(rel, rel.channel)}
                  className="rounded bg-slate-800 hover:bg-slate-700 border border-slate-700 px-2 py-1 text-[11px] font-semibold text-slate-200"
                >
                  Attiva / Rollback
                </button>
                {rel.channel !== 'stable' && (
                  <button
                    type="button"
                    onClick={() => void handlePromoteOTA(rel, 'stable')}
                    className="rounded bg-emerald-600/20 border border-emerald-500/40 hover:bg-emerald-600/30 px-2 py-1 text-[11px] font-semibold text-emerald-300"
                  >
                    Promuovi a Stable
                  </button>
                )}
                <button
                  type="button"
                  onClick={async () => {
                    await api.deleteOTARelease(rel.id);
                    await onRefresh();
                  }}
                  className="text-rose-400 p-1"
                  title="Elimina release OTA"
                >
                  <Trash2 className="w-3.5 h-3.5" />
                </button>
              </div>
            </div>
          ))}
        </div>
        </>
        )}
      </div>
      )}
    </div>
  );
};
