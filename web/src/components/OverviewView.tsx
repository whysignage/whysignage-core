import React, { useMemo, useState } from 'react';
import {
  AlertTriangle,
  ArrowRight,
  Check,
  CheckCircle2,
  Clock,
  Copy,
  Download,
  Megaphone,
  MonitorOff,
  Search,
  ShieldAlert,
  ShieldOff,
} from 'lucide-react';
import { api } from '../api';
import { useI18n } from '../i18n';
import type { AuditLog, Device, Workspace, ZoneOverride } from '../types';

interface OverviewViewProps {
  workspace: Workspace | null;
  devices: Device[];
  auditLogs: AuditLog[];
  overrides?: ZoneOverride[];
  onGoDevices: () => void;
  onRefresh?: () => Promise<void>;
  onNotify?: (msg: string) => void;
}

export const OverviewView: React.FC<OverviewViewProps> = ({
  workspace,
  devices,
  auditLogs,
  overrides = [],
  onGoDevices,
  onRefresh,
  onNotify,
}) => {
  const { t } = useI18n();
  const [copiedId, setCopiedId] = useState(false);

  // 1-Click Emergency Alert state
  const [emergencyTitle, setEmergencyTitle] = useState('ALLERTA SICUREZZA');
  const [emergencyBody, setEmergencyBody] = useState('Seguire le indicazioni del personale e dirigersi alle uscite di sicurezza.');
  const [emergencySeverity, setEmergencySeverity] = useState<'critical' | 'warning'>('critical');
  const [emergencyTargetId, setEmergencyTargetId] = useState('');
  const [emergencyBusy, setEmergencyBusy] = useState(false);

  // Audit log filter & export state
  const [auditQuery, setAuditQuery] = useState('');
  const [auditSeverity, setAuditSeverity] = useState<'all' | 'info' | 'warning' | 'critical'>('all');
  const [auditFrom, setAuditFrom] = useState('');
  const [auditTo, setAuditTo] = useState('');
  const [auditOffset, setAuditOffset] = useState(0);
  const [pagedAuditLogs, setPagedAuditLogs] = useState<AuditLog[] | null>(null);

  const loadFilteredAudit = async (nextFrom: string, nextTo: string, nextOffset: number) => {
    try {
      const res = await api.listAuditLogs({
        from: nextFrom || undefined,
        to: nextTo || undefined,
        offset: nextOffset,
        limit: 50,
      });
      setPagedAuditLogs(res || []);
    } catch {
      // keep prop auditLogs fallback
    }
  };

  const approvedDevices = devices.filter((d) => d.pairing_status === 'approved');
  const approvedCount = approvedDevices.length;
  const online = approvedDevices.filter((d) => d.status === 'online').length;
  const offline = approvedDevices.filter((d) => d.status === 'offline').length;
  const pending = devices.filter((d) => d.pairing_status === 'pending').length;
  const tamper = devices.filter((d) => d.status === 'tamper_alert').length;

  const activeEmergencies = useMemo(
    () => overrides.filter((ov) => ov.enabled && ov.priority === 1 && ov.media_type === 'emergency'),
    [overrides]
  );

  const activeLogs = pagedAuditLogs ?? auditLogs;

  const filteredLogs = useMemo(() => {
    const q = auditQuery.trim().toLowerCase();
    return activeLogs.filter((log) => {
      if (auditSeverity !== 'all' && log.severity !== auditSeverity) return false;
      if (!q) return true;
      return `${log.action} ${log.actor_id} ${log.target_type} ${log.target_id} ${log.details_json}`
        .toLowerCase()
        .includes(q);
    });
  }, [activeLogs, auditQuery, auditSeverity]);

  const copyServerId = () => {
    if (!workspace?.server_id) return;
    navigator.clipboard?.writeText(workspace.server_id);
    setCopiedId(true);
    setTimeout(() => setCopiedId(false), 1800);
  };

  const handleTriggerEmergency = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!emergencyTitle.trim()) return;
    setEmergencyBusy(true);
    try {
      const encodedBody = encodeURIComponent(emergencyBody.trim());
      await api.createOverride({
        name: emergencyTitle.trim(),
        zone_id: '*',
        target_device_ids: emergencyTargetId ? [emergencyTargetId] : [],
        media_type: 'emergency',
        url: `emergency://${emergencySeverity}?body=${encodedBody}`,
        priority: 1,
        enabled: true,
      });
      if (onRefresh) await onRefresh();
      onNotify?.(t('console.overview.emergencyAlertSentToTheSelectedScreens'));
    } finally {
      setEmergencyBusy(false);
    }
  };

  const handleClearEmergencies = async () => {
    setEmergencyBusy(true);
    try {
      for (const ov of activeEmergencies) {
        await api.deleteOverride(ov.id);
      }
      if (onRefresh) await onRefresh();
      onNotify?.(t('console.overview.alertClearedNormalPlaybackResumed'));
    } finally {
      setEmergencyBusy(false);
    }
  };

  const handleExportAuditCsv = async () => {
    let csvContent = '';
    try {
      csvContent = await api.exportAuditLogsCsv({
        q: auditQuery.trim() || undefined,
        severity: auditSeverity === 'all' ? undefined : auditSeverity,
        from: auditFrom ? new Date(auditFrom).toISOString() : undefined,
        to: auditTo ? new Date(auditTo).toISOString() : undefined,
      });
    } catch {
      const rows = ['id,created_at,severity,action,actor_id,target_type,target_id,details_json'];
      for (const log of filteredLogs) {
        rows.push(
          [log.id, log.created_at, log.severity, log.action, log.actor_id, log.target_type, log.target_id, log.details_json]
            .map((v) => `"${String(v ?? '').replace(/"/g, '""')}"`)
            .join(',')
        );
      }
      csvContent = rows.join('\n');
    }
    const blob = new Blob([csvContent], { type: 'text/csv;charset=utf-8' });
    const url = URL.createObjectURL(blob);
    const a = document.createElement('a');
    a.href = url;
    a.download = 'whysignage-audit-log.csv';
    document.body.appendChild(a);
    a.click();
    a.remove();
    URL.revokeObjectURL(url);
    onNotify?.(t('console.overview.auditLogExportedAsCsv'));
  };

  return (
    <div className="space-y-6">
      {/* Unified Operational Telemetry Strip */}
      <section
        aria-label={t('console.overview.fleetStatus')}
        className="rounded-2xl border border-slate-800 bg-[var(--ws-panel)] overflow-hidden grid grid-cols-2 lg:grid-cols-4 divide-y lg:divide-y-0 lg:divide-x divide-slate-800/80"
      >
        <div className="p-5 flex flex-col justify-between gap-3">
          <div className="flex items-center justify-between text-xs font-medium text-slate-400">
            <span>{t('console.overview.onlineScreens')}</span>
            <CheckCircle2 className="w-4 h-4 text-emerald-400" />
          </div>
          <div>
            <div className="text-3xl font-bold tracking-tight text-white ws-kpi-num">
              {online}
            </div>
            <div className="text-[11px] text-slate-500 mt-1 ws-kpi-num">
              {t('console.overview.of')} {approvedCount} {t('console.overview.paired')}
            </div>
          </div>
        </div>

        <div className="p-5 flex flex-col justify-between gap-3">
          <div className="flex items-center justify-between text-xs font-medium text-slate-400">
            <span>{t('console.overview.offlineScreens')}</span>
            <MonitorOff className={`w-4 h-4 ${offline > 0 ? 'text-amber-400' : 'text-slate-500'}`} />
          </div>
          <div>
            <div className="text-3xl font-bold tracking-tight text-white ws-kpi-num">
              {offline}
            </div>
            <div className="text-[11px] text-slate-500 mt-1">
              {offline === 0 ? t('console.overview.allScreensConnected') : t('console.overview.checkPlayerConnections')}
            </div>
          </div>
        </div>

        <button
          type="button"
          onClick={onGoDevices}
          className="text-left p-5 flex flex-col justify-between gap-3 hover:bg-slate-800/35 transition-colors"
        >
          <div className="flex items-center justify-between text-xs font-medium text-slate-400">
            <span>{t('console.overview.pendingApproval')}</span>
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
              <span>{pending > 0 ? t('console.overview.reviewPairingRequests') : t('console.overview.noPendingRequests')}</span>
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
            <span>{t('console.overview.integrityAlerts')}</span>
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
              {tamper > 0 ? t('console.overview.automaticRecoveryEnabled') : t('console.overview.signaturesAndCacheIntact')}
            </div>
          </div>
        </div>
      </section>

      {/* 1-Click Emergency Alert Broadcast */}
      <section className="rounded-2xl border border-rose-500/40 bg-[var(--ws-panel)] p-4 sm:p-5 space-y-3">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="flex items-center gap-2">
            <Megaphone className="w-4 h-4 text-rose-400" />
            <h3 className="text-sm font-semibold text-white">
              {t('console.overview.emergencyBroadcast')}
            </h3>
          </div>
          {activeEmergencies.length > 0 && (
            <button
              type="button"
              disabled={emergencyBusy}
              onClick={() => void handleClearEmergencies()}
              className="inline-flex items-center gap-1.5 rounded-lg bg-rose-600 hover:bg-rose-500 px-3 py-1.5 text-xs font-semibold text-white"
            >
              <ShieldOff className="w-3.5 h-3.5" />
              {t('console.overview.stopBroadcast')}{activeEmergencies.length})
            </button>
          )}
        </div>

        {activeEmergencies.length > 0 && (
          <div className="rounded-xl border border-rose-500/50 bg-rose-500/10 px-3.5 py-2.5 text-xs text-rose-200 flex flex-wrap items-center justify-between gap-2">
            <span className="font-semibold">
              {t('console.overview.activeAlert')} {activeEmergencies.map((a) => a.name).join(', ')}
            </span>
            <span className="font-mono text-[11px]">{t('console.overview.priority1InterruptsPlayback')}</span>
          </div>
        )}

        <form onSubmit={handleTriggerEmergency} className="grid grid-cols-1 md:grid-cols-12 gap-2.5 text-xs items-end">
          <label className="md:col-span-3 block text-slate-400">
            {t('console.overview.alertTitle')}
            <input
              aria-label={t('console.overview.alertTitle')}
              value={emergencyTitle}
              onChange={(e) => setEmergencyTitle(e.target.value)}
              className="mt-1 w-full rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-2.5 py-1.5 text-white"
            />
          </label>
          <label className="md:col-span-4 block text-slate-400">
            {t('console.overview.instructions')}
            <input
              aria-label={t('console.overview.emergencyMessage')}
              value={emergencyBody}
              onChange={(e) => setEmergencyBody(e.target.value)}
              className="mt-1 w-full rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-2.5 py-1.5 text-white"
            />
          </label>
          <label className="md:col-span-2 block text-slate-400">
            {t('console.overview.severity')}
            <select
              aria-label={t('console.overview.alertSeverity')}
              value={emergencySeverity}
              onChange={(e) => setEmergencySeverity(e.target.value as 'critical' | 'warning')}
              className="mt-1 w-full rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-2 py-1.5 text-white"
            >
              <option value="critical">{t('console.overview.criticalRed')}</option>
              <option value="warning">{t('console.overview.warningAmber')}</option>
            </select>
          </label>
          <label className="md:col-span-2 block text-slate-400">
            {t('console.overview.recipients')}
            <select
              aria-label={t('console.overview.alertRecipients')}
              value={emergencyTargetId}
              onChange={(e) => setEmergencyTargetId(e.target.value)}
              className="mt-1 w-full rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-2 py-1.5 text-white"
            >
              <option value="">{t('console.overview.allScreens')}</option>
              {approvedDevices.map((d) => (
                <option key={d.id} value={d.id}>
                  {d.name}
                </option>
              ))}
            </select>
          </label>
          <button
            type="submit"
            disabled={emergencyBusy}
            className="md:col-span-1 rounded-lg bg-rose-600 hover:bg-rose-500 disabled:opacity-50 px-3 py-2 font-semibold text-white whitespace-nowrap"
          >
            {t('console.overview.send')}
          </button>
        </form>
      </section>

      {workspace && (
        <section className="rounded-2xl border border-slate-800 bg-[var(--ws-panel)] px-5 py-4 flex flex-col sm:flex-row sm:items-center sm:justify-between gap-4">
          <div className="space-y-1">
            <div className="text-xs font-medium text-slate-400">
              {t('console.overview.serverId')}
            </div>
            <div className="flex items-center gap-2.5">
              <span className="font-mono text-base font-semibold text-white tracking-tight">
                {workspace.server_id}
              </span>
              <button
                type="button"
                onClick={copyServerId}
                className="inline-flex items-center gap-1 rounded-md border border-slate-700 bg-[var(--ws-recessed)] hover:border-slate-600 px-2 py-1 text-[11px] font-medium text-slate-300 transition-colors"
                title={t('console.overview.copyServerId')}
              >
                {copiedId ? (
                  <>
                    <Check className="w-3 h-3 text-emerald-400" />
                    <span>{t('console.overview.copied')}</span>
                  </>
                ) : (
                  <>
                    <Copy className="w-3 h-3" />
                    <span>{t('console.overview.copy')}</span>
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
            <span>{t('console.overview.managePairing')}</span>
            <ArrowRight className="w-3.5 h-3.5" />
          </button>
        </section>
      )}

      <section className="rounded-2xl border border-slate-800 bg-[var(--ws-panel)] overflow-hidden">
        <div className="px-5 py-3.5 border-b border-slate-800/80 flex flex-wrap items-center justify-between gap-3">
          <div className="flex items-center gap-2">
            <h3 className="text-sm font-semibold text-white">{t('overview.auditTitle')}</h3>
            <span className="text-[11px] font-mono text-slate-500 ws-kpi-num">
              {filteredLogs.length}/{activeLogs.length} {t('console.overview.events')}
            </span>
          </div>
          <div className="flex flex-wrap items-center gap-2 text-xs">
            <div className="relative">
              <Search className="w-3.5 h-3.5 text-slate-400 absolute left-2.5 top-1/2 -translate-y-1/2 pointer-events-none" />
              <input
                type="text"
                aria-label={t('console.overview.searchAuditLog')}
                value={auditQuery}
                onChange={(e) => setAuditQuery(e.target.value)}
                placeholder={t('console.overview.searchByEventUserOrIpAddress')}
                className="rounded-lg border border-slate-700 bg-[var(--ws-recessed)] pl-8 pr-2.5 py-1 text-xs text-white"
              />
            </div>
            <select
              aria-label={t('console.overview.filterBySeverity')}
              value={auditSeverity}
              onChange={(e) => setAuditSeverity(e.target.value as typeof auditSeverity)}
              className="rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-2 py-1 text-xs text-white"
            >
              <option value="all">{t('console.overview.all')}</option>
              <option value="info">{t('console.overview.information')}</option>
              <option value="warning">{t('console.overview.warning')}</option>
              <option value="critical">{t('console.overview.critical')}</option>
            </select>
            <input
              aria-label={t('console.overview.startDate')}
              type="date"
              value={auditFrom}
              onChange={(e) => {
                const v = e.target.value;
                setAuditFrom(v);
                setAuditOffset(0);
                void loadFilteredAudit(v, auditTo, 0);
              }}
              className="rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-2 py-1 text-xs text-white font-mono"
            />
            <input
              aria-label={t('console.overview.endDate')}
              type="date"
              value={auditTo}
              onChange={(e) => {
                const v = e.target.value;
                setAuditTo(v);
                setAuditOffset(0);
                void loadFilteredAudit(auditFrom, v, 0);
              }}
              className="rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-2 py-1 text-xs text-white font-mono"
            />
            <button
              type="button"
              disabled={auditOffset <= 0}
              onClick={() => {
                const next = Math.max(0, auditOffset - 50);
                setAuditOffset(next);
                void loadFilteredAudit(auditFrom, auditTo, next);
              }}
              className="rounded-lg border border-slate-700 bg-[var(--ws-recessed)] disabled:opacity-40 px-2 py-1 text-xs text-slate-200"
            >
              {t('console.overview.previous')}
            </button>
            <button
              type="button"
              disabled={activeLogs.length < 50}
              onClick={() => {
                const next = auditOffset + 50;
                setAuditOffset(next);
                void loadFilteredAudit(auditFrom, auditTo, next);
              }}
              className="rounded-lg border border-slate-700 bg-[var(--ws-recessed)] disabled:opacity-40 px-2 py-1 text-xs text-slate-200"
            >
              {t('console.overview.next')}
            </button>
            <button
              type="button"
              onClick={() => void handleExportAuditCsv()}
              className="inline-flex items-center gap-1 rounded-lg border border-slate-700 bg-[var(--ws-recessed)] hover:border-blue-500 px-2.5 py-1 text-xs font-semibold text-slate-200"
            >
              <Download className="w-3.5 h-3.5" />
              {t('overview.exportCsv')}
            </button>
          </div>
        </div>
        {filteredLogs.length === 0 ? (
          <p className="px-5 py-6 text-xs text-slate-400">{t('console.overview.noEventsRecorded')}</p>
        ) : (
          <div className="divide-y divide-slate-800/70 max-h-80 overflow-y-auto">
            {filteredLogs.map((log) => (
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
