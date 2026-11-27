import React, { useState } from 'react';
import {
  AlertTriangle,
  ArrowRight,
  Check,
  CheckCircle2,
  Clock,
  Copy,
  MonitorOff,
  ShieldAlert,
} from 'lucide-react';
import type { AuditLog, Device, Workspace } from '../types';

interface OverviewViewProps {
  workspace: Workspace | null;
  devices: Device[];
  auditLogs: AuditLog[];
  onGoDevices: () => void;
}

export const OverviewView: React.FC<OverviewViewProps> = ({
  workspace,
  devices,
  auditLogs,
  onGoDevices,
}) => {
  const [copiedId, setCopiedId] = useState(false);

  const approvedCount = devices.filter((d) => d.pairing_status === 'approved').length;
  const online = devices.filter(
    (d) => d.pairing_status === 'approved' && d.status === 'online'
  ).length;
  const offline = devices.filter(
    (d) => d.pairing_status === 'approved' && d.status === 'offline'
  ).length;
  const pending = devices.filter((d) => d.pairing_status === 'pending').length;
  const tamper = devices.filter((d) => d.status === 'tamper_alert').length;

  const copyServerId = () => {
    if (!workspace?.server_id) return;
    navigator.clipboard?.writeText(workspace.server_id);
    setCopiedId(true);
    setTimeout(() => setCopiedId(false), 1800);
  };

  return (
    <div className="space-y-6">
      {/* Unified Operational Telemetry Strip */}
      <section
        aria-label="Stato flotta"
        className="rounded-2xl border border-slate-800 bg-[var(--ws-panel)] overflow-hidden grid grid-cols-2 lg:grid-cols-4 divide-y lg:divide-y-0 lg:divide-x divide-slate-800/80"
      >
        <div className="p-5 flex flex-col justify-between gap-3">
          <div className="flex items-center justify-between text-xs font-medium text-slate-400">
            <span>Schermi Online</span>
            <CheckCircle2 className="w-4 h-4 text-emerald-400" />
          </div>
          <div>
            <div className="text-3xl font-bold tracking-tight text-white ws-kpi-num">
              {online}
            </div>
            <div className="text-[11px] text-slate-500 mt-1 ws-kpi-num">
              su {approvedCount} abbinati
            </div>
          </div>
        </div>

        <div className="p-5 flex flex-col justify-between gap-3">
          <div className="flex items-center justify-between text-xs font-medium text-slate-400">
            <span>Schermi Offline</span>
            <MonitorOff className={`w-4 h-4 ${offline > 0 ? 'text-amber-400' : 'text-slate-500'}`} />
          </div>
          <div>
            <div className="text-3xl font-bold tracking-tight text-white ws-kpi-num">
              {offline}
            </div>
            <div className="text-[11px] text-slate-500 mt-1">
              {offline === 0 ? 'Tutti raggiungibili' : 'Verifica connessione player'}
            </div>
          </div>
        </div>

        <button
          type="button"
          onClick={onGoDevices}
          className="text-left p-5 flex flex-col justify-between gap-3 hover:bg-slate-800/35 transition-colors"
        >
          <div className="flex items-center justify-between text-xs font-medium text-slate-400">
            <span>In Attesa Approvazione</span>
            <Clock className={`w-4 h-4 ${pending > 0 ? 'text-amber-400' : 'text-slate-500'}`} />
          </div>
          <div>
            <div
              className={`text-3xl font-bold tracking-tight ws-kpi-num ${
                pending > 0 ? 'text-amber-300' : 'text-white'
              }`}
            >
              {pending}
            </div>
            <div className="text-[11px] text-blue-400 mt-1 inline-flex items-center gap-1">
              <span>{pending > 0 ? 'Apri coda abbinamento' : 'Nessuna richiesta'}</span>
              {pending > 0 && <ArrowRight className="w-3 h-3" />}
            </div>
          </div>
        </button>

        <div
          className={`p-5 flex flex-col justify-between gap-3 ${
            tamper > 0 ? 'bg-rose-500/5' : ''
          }`}
        >
          <div className="flex items-center justify-between text-xs font-medium text-slate-400">
            <span>Allarmi Integrità</span>
            <ShieldAlert
              className={`w-4 h-4 ${tamper > 0 ? 'text-rose-400' : 'text-slate-500'}`}
            />
          </div>
          <div>
            <div
              className={`text-3xl font-bold tracking-tight ws-kpi-num ${
                tamper > 0 ? 'text-rose-400' : 'text-white'
              }`}
            >
              {tamper}
            </div>
            <div className="text-[11px] text-slate-500 mt-1">
              {tamper > 0 ? 'Auto-ripristino attivo' : 'Firma e cache integre'}
            </div>
          </div>
        </div>
      </section>

      {workspace && (
        <section className="rounded-2xl border border-slate-800 bg-[var(--ws-panel)] px-5 py-4 flex flex-col sm:flex-row sm:items-center sm:justify-between gap-4">
          <div className="space-y-1">
            <div className="text-xs font-medium text-slate-400">
              Server ID Univoco (Zero-Config Tunnel)
            </div>
            <div className="flex items-center gap-2.5">
              <span className="font-mono text-base font-semibold text-white tracking-tight">
                {workspace.server_id}
              </span>
              <button
                type="button"
                onClick={copyServerId}
                className="inline-flex items-center gap-1 rounded-md border border-slate-700 bg-[var(--ws-recessed)] hover:border-slate-600 px-2 py-1 text-[11px] font-medium text-slate-300 transition-colors"
                title="Copia Server ID"
              >
                {copiedId ? (
                  <>
                    <Check className="w-3 h-3 text-emerald-400" />
                    <span>Copiato</span>
                  </>
                ) : (
                  <>
                    <Copy className="w-3 h-3" />
                    <span>Copia</span>
                  </>
                )}
              </button>
            </div>
          </div>
          <button
            type="button"
            onClick={onGoDevices}
            className="inline-flex items-center justify-center gap-2 rounded-lg bg-[#2563eb] hover:bg-[#1d4ed8] px-4 py-2 text-xs font-semibold text-white transition-colors"
          >
            <span>Gestisci Abbinamento Zero-Trust</span>
            <ArrowRight className="w-3.5 h-3.5" />
          </button>
        </section>
      )}

      <section className="rounded-2xl border border-slate-800 bg-[var(--ws-panel)] overflow-hidden">
        <div className="px-5 py-3.5 border-b border-slate-800/80 flex items-center justify-between">
          <h3 className="text-sm font-semibold text-white">Audit Log di Sicurezza Recenti</h3>
          <span className="text-[11px] font-mono text-slate-500 ws-kpi-num">
            {auditLogs.length} eventi
          </span>
        </div>
        {auditLogs.length === 0 ? (
          <p className="px-5 py-6 text-xs text-slate-400">Nessun evento registrato.</p>
        ) : (
          <div className="divide-y divide-slate-800/70 max-h-80 overflow-y-auto">
            {auditLogs.map((log) => (
              <div
                key={log.id}
                className="flex flex-col sm:flex-row sm:items-center sm:justify-between gap-1.5 px-5 py-2.5 text-xs hover:bg-slate-800/25 transition-colors"
              >
                <div className="flex items-center gap-2.5 min-w-0">
                  {log.severity === 'critical' ? (
                    <AlertTriangle className="w-3.5 h-3.5 text-rose-400 shrink-0" />
                  ) : (
                    <span className="h-1.5 w-1.5 rounded-full bg-slate-600 shrink-0" />
                  )}
                  <span className="font-mono font-medium text-slate-200 truncate">
                    {log.action}
                  </span>
                  <span className="text-slate-400 truncate">
                    ({log.target_type}: {log.target_id || '-'})
                  </span>
                </div>
                <span className="text-slate-500 font-mono ws-kpi-num shrink-0">
                  {log.created_at}
                </span>
              </div>
            ))}
          </div>
        )}
      </section>
    </div>
  );
};
