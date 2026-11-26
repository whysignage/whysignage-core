import React from 'react';
import { AlertTriangle, CheckCircle2, Clock, MonitorOff, ShieldAlert } from 'lucide-react';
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
  const online = devices.filter((d) => d.pairing_status === 'approved' && d.status === 'online').length;
  const offline = devices.filter((d) => d.pairing_status === 'approved' && d.status === 'offline').length;
  const pending = devices.filter((d) => d.pairing_status === 'pending').length;
  const tamper = devices.filter((d) => d.status === 'tamper_alert').length;

  return (
    <div className="space-y-6">
      <div className="grid grid-cols-2 lg:grid-cols-4 gap-4">
        <div className="rounded-xl border border-slate-800 bg-slate-900/70 p-4">
          <div className="flex items-center justify-between text-xs text-slate-400">
            <span>Schermi Online</span>
            <CheckCircle2 className="w-4 h-4 text-emerald-400" />
          </div>
          <div className="text-2xl font-bold text-white mt-2">{online}</div>
        </div>

        <div className="rounded-xl border border-slate-800 bg-slate-900/70 p-4">
          <div className="flex items-center justify-between text-xs text-slate-400">
            <span>Schermi Offline</span>
            <MonitorOff className="w-4 h-4 text-slate-400" />
          </div>
          <div className="text-2xl font-bold text-white mt-2">{offline}</div>
        </div>

        <button
          onClick={onGoDevices}
          className="text-left rounded-xl border border-slate-800 hover:border-amber-500/40 bg-slate-900/70 p-4 transition"
        >
          <div className="flex items-center justify-between text-xs text-slate-400">
            <span>In Attesa Approvazione</span>
            <Clock className="w-4 h-4 text-amber-400" />
          </div>
          <div className="text-2xl font-bold text-amber-300 mt-2">{pending}</div>
        </button>

        <div className="rounded-xl border border-slate-800 bg-slate-900/70 p-4">
          <div className="flex items-center justify-between text-xs text-slate-400">
            <span>Allarmi Integrità</span>
            <ShieldAlert className={`w-4 h-4 ${tamper > 0 ? 'text-rose-400' : 'text-slate-500'}`} />
          </div>
          <div className={`text-2xl font-bold mt-2 ${tamper > 0 ? 'text-rose-400' : 'text-white'}`}>
            {tamper}
          </div>
        </div>
      </div>

      {workspace && (
        <div className="rounded-xl border border-slate-800 bg-slate-900/70 p-4 flex flex-col sm:flex-row sm:items-center sm:justify-between gap-3">
          <div>
            <div className="text-xs text-slate-400">Server ID Univoco (Zero-Config Tunnel)</div>
            <div className="font-mono text-base font-bold text-indigo-300">{workspace.server_id}</div>
          </div>
          <button
            onClick={onGoDevices}
            className="rounded-lg bg-indigo-600 hover:bg-indigo-500 px-4 py-2 text-xs font-semibold text-white"
          >
            Gestisci Abbinamento Zero-Trust
          </button>
        </div>
      )}

      <div className="rounded-xl border border-slate-800 bg-slate-900/70 p-4">
        <h3 className="text-sm font-semibold text-white mb-3">Audit Log di Sicurezza Recenti</h3>
        {auditLogs.length === 0 ? (
          <p className="text-xs text-slate-400">Nessun evento registrato.</p>
        ) : (
          <div className="space-y-2 max-h-80 overflow-y-auto">
            {auditLogs.map((log) => (
              <div
                key={log.id}
                className="flex flex-col sm:flex-row sm:items-center sm:justify-between gap-1 rounded-lg border border-slate-800/80 bg-slate-950/60 px-3 py-2 text-xs"
              >
                <div className="flex items-center gap-2">
                  {log.severity === 'critical' && (
                    <AlertTriangle className="w-3.5 h-3.5 text-rose-400 shrink-0" />
                  )}
                  <span className="font-mono font-semibold text-slate-200">{log.action}</span>
                  <span className="text-slate-400">
                    ({log.target_type}: {log.target_id || '-'})
                  </span>
                </div>
                <span className="text-slate-500 font-mono">{log.created_at}</span>
              </div>
            ))}
          </div>
        )}
      </div>
    </div>
  );
};
