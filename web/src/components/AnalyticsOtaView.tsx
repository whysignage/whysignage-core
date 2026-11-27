import React, { useState } from 'react';
import { BarChart3, Download, Rocket, Trash2, Upload } from 'lucide-react';
import { api } from '../api';
import { useI18n } from '../i18n';
import type { InteractionAnalytics, OTARelease, ProofOfPlayRecord } from '../types';

interface AnalyticsOtaViewProps {
  popRecords: ProofOfPlayRecord[];
  interactions: InteractionAnalytics | null;
  otaReleases: OTARelease[];
  onRefresh: () => Promise<void>;
  onNotify: (msg: string) => void;
}

export const AnalyticsOtaView: React.FC<AnalyticsOtaViewProps> = ({
  popRecords,
  interactions,
  otaReleases,
  onRefresh,
  onNotify,
}) => {
  const { t } = useI18n();
  const [channel, setChannel] = useState('stable');
  const [version, setVersion] = useState('0.2.0');
  const [osType, setOsType] = useState('linux');
  const [arch, setArch] = useState('amd64');

  const handleUploadOTA = async (files: FileList | null) => {
    if (!files || files.length === 0) return;
    await api.uploadOTARelease(files[0], { channel, version, os_type: osType, arch });
    await onRefresh();
    onNotify(`Rilascio OTA ${version} (${channel}) firmato Ed25519!`);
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
            {popRecords.length}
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
        </div>

        <div className="rounded-xl border border-slate-800 bg-slate-900/70 p-4 space-y-2.5">
          <h3 className="text-sm font-semibold text-white">Top Percorsi Wayfinder &amp; Deeplink</h3>
          {Object.entries(interactions?.by_deeplink ?? {}).length === 0 ? (
            <p className="text-xs text-slate-500">Nessun deeplink o rotta Wayfinder registrata.</p>
          ) : (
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
          )}
        </div>
      </div>

      {/* Proof-of-Play */}
      <div className="rounded-xl border border-slate-800 bg-slate-900/70 p-4 space-y-3">
        <div className="flex items-center justify-between">
          <h3 className="text-sm font-semibold text-white flex items-center gap-2">
            <BarChart3 className="w-4 h-4 text-indigo-400" />
            {t('analytics.pop')}
          </h3>
          <div className="flex items-center gap-2">
            <a
              href="/api/v1/analytics/proof-of-play?format=csv"
              className="inline-flex items-center gap-1.5 rounded-lg bg-slate-800 hover:bg-slate-700 px-3 py-1.5 text-xs font-semibold text-white"
            >
              <Download className="w-3.5 h-3.5" />
              {t('analytics.exportCsv')}
            </a>
            <a
              href="/api/v1/analytics/proof-of-play?format=pdf"
              className="inline-flex items-center gap-1.5 rounded-lg bg-indigo-600 hover:bg-indigo-500 px-3 py-1.5 text-xs font-semibold text-white"
            >
              <Download className="w-3.5 h-3.5" />
              Esporta PDF
            </a>
          </div>
        </div>
        {popRecords.length === 0 ? (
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
                {popRecords.slice(0, 20).map((r) => (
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
          </div>
        )}
      </div>

      {/* OTA Releases */}
      <div className="rounded-xl border border-slate-800 bg-slate-900/70 p-4 space-y-4">
        <h3 className="text-sm font-semibold text-white flex items-center gap-2">
          <Rocket className="w-4 h-4 text-emerald-400" />
          {t('analytics.ota')}
        </h3>

        <div className="grid grid-cols-2 sm:grid-cols-5 gap-2 text-xs">
          <select
            value={channel}
            onChange={(e) => setChannel(e.target.value)}
            className="rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-2 text-white"
          >
            <option value="stable">Stable</option>
            <option value="beta">Beta</option>
            <option value="canary">Canary</option>
          </select>
          <input
            value={version}
            onChange={(e) => setVersion(e.target.value)}
            placeholder="Versione"
            className="rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-2 text-white"
          />
          <select
            value={osType}
            onChange={(e) => setOsType(e.target.value)}
            className="rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-2 text-white"
          >
            <option value="linux">Linux</option>
            <option value="windows">Windows</option>
            <option value="macos">macOS</option>
            <option value="android">Android</option>
          </select>
          <select
            value={arch}
            onChange={(e) => setArch(e.target.value)}
            className="rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-2 text-white"
          >
            <option value="amd64">amd64</option>
            <option value="arm64">arm64</option>
          </select>
          <label className="inline-flex items-center justify-center gap-1.5 rounded-lg bg-indigo-600 hover:bg-indigo-500 px-3 py-2 font-semibold text-white cursor-pointer">
            <Upload className="w-3.5 h-3.5" />
            Carica Binario
            <input type="file" className="hidden" onChange={(e) => handleUploadOTA(e.target.files)} />
          </label>
        </div>

        <div className="space-y-2">
          {otaReleases.map((rel) => (
            <div
              key={rel.id}
              className="flex items-center justify-between rounded-lg bg-slate-950/70 px-3 py-2 text-xs"
            >
              <div>
                <span className="font-semibold text-white">
                  v{rel.version} ({rel.channel})
                </span>
                <span className="ml-2 text-slate-400">
                  {rel.os_type}/{rel.arch} • SHA-256: {rel.binary_sha256.slice(0, 12)}...
                </span>
              </div>
              <button
                onClick={async () => {
                  await api.deleteOTARelease(rel.id);
                  await onRefresh();
                }}
                className="text-rose-400"
              >
                <Trash2 className="w-3.5 h-3.5" />
              </button>
            </div>
          ))}
        </div>
      </div>
    </div>
  );
};
