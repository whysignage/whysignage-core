import React, { useEffect, useState } from 'react';
import {
  AlertTriangle,
  Bell,
  CalendarClock,
  CheckCircle2,
  CloudDownload,
  Layers,
  Pause,
  Play,
  RefreshCw,
  Server,
  ShieldCheck,
  SkipForward,
  SlidersHorizontal,
  Sparkles,
  Trash2,
  XCircle,
} from 'lucide-react';
import { api } from '../api';
import { useI18n } from '../i18n';
import type {
  Device,
  DeviceGroup,
  OTARelease,
  OTARolloutSummary,
  ServerUpdateStatus,
  SystemUpdatesResponse,
  UpdateAlertConfig,
  UpdatePolicy,
  UpstreamAsset,
} from '../types';

interface SmartUpdatesCenterProps {
  otaReleases: OTARelease[];
  devices: Device[];
  groups: DeviceGroup[];
  permissions?: string[];
  isCloudHost?: boolean;
  onRefresh: () => Promise<void>;
  onNotify: (msg: string) => void;
}

const WEEKDAY_LABELS = ['Dom', 'Lun', 'Mar', 'Mer', 'Gio', 'Ven', 'Sab'];

export const SmartUpdatesCenter: React.FC<SmartUpdatesCenterProps> = ({
  otaReleases,
  devices,
  groups,
  permissions = ['*'],
  isCloudHost = false,
  onRefresh,
  onNotify,
}) => {
  const { t } = useI18n();
  const can = (perm: string) => permissions.includes('*') || permissions.includes(perm);
  const canManageOTA = can('ota.manage');
  const canSystemUpdate = can('system.update');
  const [proMode, setProMode] = useState(false);
  const [proTab, setProTab] = useState<'schedules' | 'rollouts'>('schedules');
  const [systemUpdates, setSystemUpdates] = useState<SystemUpdatesResponse | null>(null);
  const [serverStatus, setServerStatus] = useState<ServerUpdateStatus | null>(null);
  const [usingCloudEndpoint, setUsingCloudEndpoint] = useState(false);
  const [applyingServerUpdate, setApplyingServerUpdate] = useState(false);
  const [serverUpdateMsg, setServerUpdateMsg] = useState('');
  const [alertCfg, setAlertCfg] = useState<UpdateAlertConfig | null>(null);
  const [alertPanelOpen, setAlertPanelOpen] = useState(false);
  const [savingAlertCfg, setSavingAlertCfg] = useState(false);
  const [testingAlertCfg, setTestingAlertCfg] = useState(false);
  const [checkingUpstream, setCheckingUpstream] = useState(false);
  const [importingAsset, setImportingAsset] = useState<string | null>(null);

  // Policies
  const [workspacePolicy, setWorkspacePolicy] = useState<UpdatePolicy | null>(null);
  const [allPolicies, setAllPolicies] = useState<UpdatePolicy[]>([]);
  const [easyModeSelection, setEasyModeSelection] = useState<'smart_off_hours' | 'manual' | 'immediate'>('smart_off_hours');
  const [autoUpdatePlugins, setAutoUpdatePlugins] = useState(false);
  const [savingPolicy, setSavingPolicy] = useState(false);

  // Pro Mode: Scope override editor
  const [scopeType, setScopeType] = useState<'workspace' | 'group' | 'device'>('group');
  const [scopeId, setScopeId] = useState('');
  const [overrideMode, setOverrideMode] = useState<'smart_off_hours' | 'custom_window' | 'manual' | 'immediate'>('custom_window');
  const [useOffDuty, setUseOffDuty] = useState(true);
  const [daysOfWeek, setDaysOfWeek] = useState<number[]>([0, 1, 2, 3, 4, 5, 6]);
  const [windowStart, setWindowStart] = useState('02:00');
  const [windowEnd, setWindowEnd] = useState('05:00');
  const [timezone, setTimezone] = useState('Europe/Rome');
  const [scheduledLocal, setScheduledLocal] = useState('');

  // Pro Mode: Progressive Rollout wizard & live list
  const [rollouts, setRollouts] = useState<OTARolloutSummary[]>([]);
  const [rolloutReleaseId, setRolloutReleaseId] = useState('');
  const [rolloutName, setRolloutName] = useState('');
  const [rolloutGroupIds, setRolloutGroupIds] = useState<string[]>([]);
  const [rolloutWavesText, setRolloutWavesText] = useState('10,50,100');
  const [rolloutSoakMin, setRolloutSoakMin] = useState(30);
  const [rolloutMaxFail, setRolloutMaxFail] = useState(1);
  const [rolloutRespectWindow, setRolloutRespectWindow] = useState(true);
  const [rolloutScheduledLocal, setRolloutScheduledLocal] = useState('');
  const [creatingRollout, setCreatingRollout] = useState(false);

  const loadData = async () => {
    if (canManageOTA && typeof api.listUpdatePolicies === 'function') {
      try {
        const res = await api.listUpdatePolicies();
        setWorkspacePolicy(res.workspace_default);
        setAllPolicies(res.policies || []);
        const wsMode = res.workspace_default?.mode;
        if (wsMode === 'manual' || wsMode === 'immediate' || wsMode === 'smart_off_hours') {
          setEasyModeSelection(wsMode);
        } else {
          setEasyModeSelection('smart_off_hours');
        }
        setAutoUpdatePlugins(Boolean(res.workspace_default?.auto_update_plugins));
      } catch {
        // Ignore if RBAC lacks permission or partial mock in unit tests
      }
    }
    if (canManageOTA && typeof api.listOTARollouts === 'function') {
      try {
        const list = await api.listOTARollouts();
        setRollouts(Array.isArray(list) ? list : []);
      } catch {
        // Ignore
      }
    }
    if (typeof api.getSystemUpdates === 'function') {
      try {
        const sys = await api.getSystemUpdates();
        setSystemUpdates(sys);
      } catch {
        // Ignore
      }
    }
    if (canSystemUpdate) {
      let loadedCloud = false;
      if (isCloudHost && typeof api.getCloudServerUpdateStatus === 'function') {
        try {
          const st = await api.getCloudServerUpdateStatus();
          setServerStatus(st);
          setUsingCloudEndpoint(true);
          loadedCloud = true;
        } catch {
          // Non-platform tenant or self-hosted fallback
        }
      }
      if (!loadedCloud && typeof api.getServerUpdateStatus === 'function') {
        try {
          const st = await api.getServerUpdateStatus();
          setServerStatus(st);
          setUsingCloudEndpoint(false);
        } catch {
          setServerStatus(null);
        }
      }
    }
    if ((canManageOTA || canSystemUpdate) && typeof api.getUpdateAlertConfig === 'function') {
      try {
        const ac = await api.getUpdateAlertConfig();
        setAlertCfg(ac);
      } catch {
        // Ignore
      }
    }
  };

  useEffect(() => {
    void loadData();
  }, [canManageOTA, canSystemUpdate, isCloudHost]);

  useEffect(() => {
    if (!rolloutReleaseId && otaReleases.length > 0) {
      setRolloutReleaseId(otaReleases[0].id);
    }
  }, [otaReleases, rolloutReleaseId]);

  const handleCheckUpstream = async () => {
    if (typeof api.checkSystemUpdates !== 'function') return;
    setCheckingUpstream(true);
    try {
      const res = await api.checkSystemUpdates();
      setSystemUpdates(res);
      if (canSystemUpdate) {
        if (usingCloudEndpoint && typeof api.checkCloudServerUpdate === 'function') {
          try {
            const st = await api.checkCloudServerUpdate();
            setServerStatus(st);
          } catch {
            // Ignore
          }
        } else if (typeof api.getServerUpdateStatus === 'function') {
          try {
            const st = await api.getServerUpdateStatus();
            setServerStatus(st);
          } catch {
            // Ignore
          }
        }
      }
      onNotify(t('updates.checkDone'));
    } catch (err) {
      onNotify((err as Error).message);
    } finally {
      setCheckingUpstream(false);
    }
  };

  const handleApplyServerUpdate = async () => {
    if (!serverStatus?.can_update_server) return;
    setApplyingServerUpdate(true);
    setServerUpdateMsg('');
    try {
      if (usingCloudEndpoint && typeof api.applyCloudServerUpdate === 'function') {
        const res = await api.applyCloudServerUpdate({
          core_version: serverStatus.latest_core_version || undefined,
          cloud_version: serverStatus.latest_cloud_version || undefined,
        });
        const msg = `${t('updates.serverUpdateStarted')} (${res.status || 'updating'})`;
        setServerUpdateMsg(msg);
        onNotify(msg);
      } else if (typeof api.applyServerUpdate === 'function') {
        const res = await api.applyServerUpdate({
          target_version: serverStatus.latest_core_version || undefined,
        });
        const msg = `${t('updates.serverUpdateStarted')} (v${res.target_version || serverStatus.latest_core_version || ''})`;
        setServerUpdateMsg(msg);
        onNotify(msg);
      }
    } catch (err) {
      const msg = err instanceof Error ? err.message : 'Aggiornamento server fallito';
      setServerUpdateMsg(msg);
      onNotify(msg);
    } finally {
      setApplyingServerUpdate(false);
    }
  };

  const handleSaveAlertConfig = async () => {
    if (!alertCfg || typeof api.updateUpdateAlertConfig !== 'function') return;
    setSavingAlertCfg(true);
    try {
      const saved = await api.updateUpdateAlertConfig({
        enabled: alertCfg.enabled,
        only_urgent: alertCfg.only_urgent,
        notify_mode: alertCfg.notify_mode,
        notify_emails: alertCfg.notify_emails,
      });
      setAlertCfg(saved);
      onNotify(t('updates.alertConfigSaved'));
    } catch (err) {
      onNotify(err instanceof Error ? err.message : 'Salvataggio notifiche fallito');
    } finally {
      setSavingAlertCfg(false);
    }
  };

  const handleTestAlertConfig = async () => {
    if (typeof api.testUpdateAlertConfig !== 'function') return;
    setTestingAlertCfg(true);
    try {
      const res = await api.testUpdateAlertConfig();
      onNotify(`${t('updates.alertTestSent')} (${res.sent_count})`);
    } catch (err) {
      onNotify(err instanceof Error ? err.message : 'Invio test email fallito');
    } finally {
      setTestingAlertCfg(false);
    }
  };

  const handleImportUpstreamAsset = async (versionStr: string, asset: UpstreamAsset) => {
    if (typeof api.importUpstreamOTA !== 'function') return;
    setImportingAsset(asset.name);
    try {
      await api.importUpstreamOTA({
        download_url: asset.download_url,
        version: versionStr,
        channel: 'stable',
        os_type: asset.os_type,
        arch: asset.arch,
        release_notes: `Imported ${asset.name} (${versionStr})`,
      });
      await onRefresh();
      await loadData();
      onNotify(`${asset.name} (v${versionStr}) importato nei Rilasci OTA.`);
    } catch (err) {
      onNotify((err as Error).message);
    } finally {
      setImportingAsset(null);
    }
  };

  const handleSaveEasyPolicy = async () => {
    if (typeof api.saveUpdatePolicy !== 'function') return;
    setSavingPolicy(true);
    try {
      await api.saveUpdatePolicy({
        scope_type: 'workspace',
        mode: easyModeSelection,
        use_off_duty_schedules: easyModeSelection === 'smart_off_hours',
        window_start_hhmm: workspacePolicy?.window_start_hhmm || '02:00',
        window_end_hhmm: workspacePolicy?.window_end_hhmm || '05:00',
        timezone: workspacePolicy?.timezone || 'Europe/Rome',
        auto_update_plugins: autoUpdatePlugins,
      });
      await loadData();
      onNotify(t('updates.policySaved'));
    } catch (err) {
      onNotify((err as Error).message);
    } finally {
      setSavingPolicy(false);
    }
  };

  const handleSaveProOverride = async (e: React.FormEvent) => {
    e.preventDefault();
    if (typeof api.saveUpdatePolicy !== 'function') return;
    if (scopeType !== 'workspace' && !scopeId) {
      onNotify(t('updates.selectTargetRequired'));
      return;
    }
    setSavingPolicy(true);
    try {
      const schedIso = scheduledLocal ? new Date(scheduledLocal).toISOString() : '';
      await api.saveUpdatePolicy({
        scope_type: scopeType,
        scope_id: scopeType === 'workspace' ? '' : scopeId,
        mode: overrideMode,
        use_off_duty_schedules: useOffDuty,
        days_of_week: daysOfWeek,
        window_start_hhmm: windowStart,
        window_end_hhmm: windowEnd,
        timezone: timezone.trim() || 'Europe/Rome',
        scheduled_at_utc: schedIso,
        auto_update_plugins: autoUpdatePlugins,
      });
      await loadData();
      onNotify(t('updates.policySaved'));
    } catch (err) {
      onNotify((err as Error).message);
    } finally {
      setSavingPolicy(false);
    }
  };

  const handleCreateProgressiveRollout = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!rolloutReleaseId || typeof api.createOTARollout !== 'function') return;
    const waves = rolloutWavesText
      .split(',')
      .map((s) => Number.parseInt(s.trim(), 10))
      .filter((n) => Number.isFinite(n) && n > 0 && n <= 100);
    setCreatingRollout(true);
    try {
      const schedIso = rolloutScheduledLocal ? new Date(rolloutScheduledLocal).toISOString() : '';
      await api.createOTARollout({
        release_id: rolloutReleaseId,
        name: rolloutName.trim() || undefined,
        target_group_ids: rolloutGroupIds.length > 0 ? rolloutGroupIds : undefined,
        respect_maintenance_window: rolloutRespectWindow,
        waves_pct: waves.length > 0 ? waves : [10, 50, 100],
        soak_minutes: rolloutSoakMin,
        max_failure_count: rolloutMaxFail,
        scheduled_start_utc: schedIso || undefined,
      });
      setRolloutName('');
      setRolloutScheduledLocal('');
      await loadData();
      onNotify(t('updates.rolloutCreated'));
    } catch (err) {
      onNotify((err as Error).message);
    } finally {
      setCreatingRollout(false);
    }
  };

  const handleRolloutAction = async (
    id: string,
    action: 'pause' | 'resume' | 'advance' | 'cancel'
  ) => {
    if (typeof api.otaRolloutAction !== 'function') return;
    try {
      await api.otaRolloutAction(id, action);
      await loadData();
      onNotify(`${t('updates.rolloutActionDone')}: ${action}`);
    } catch (err) {
      onNotify((err as Error).message);
    }
  };

  const toggleDay = (d: number) => {
    setDaysOfWeek((prev) =>
      prev.includes(d) ? prev.filter((x) => x !== d) : [...prev, d].sort((a, b) => a - b)
    );
  };

  const toggleGroupSelection = (gid: string) => {
    setRolloutGroupIds((prev) =>
      prev.includes(gid) ? prev.filter((x) => x !== gid) : [...prev, gid]
    );
  };

  const resolveScopeLabel = (p: UpdatePolicy): string => {
    if (p.scope_type === 'workspace') return t('updates.scopeWorkspace');
    if (p.scope_type === 'group') {
      const g = groups.find((x) => x.id === p.scope_id);
      return `${t('updates.scopeGroup')}: ${g?.name || p.scope_id}`;
    }
    const d = devices.find((x) => x.id === p.scope_id);
    return `${t('updates.scopeDevice')}: ${d?.name || d?.hostname || p.scope_id}`;
  };

  return (
    <div
      data-testid="smart-updates-center"
      className="rounded-xl border border-slate-800 bg-slate-950/60 p-4 space-y-4"
    >
      {/* Header + Easy / Pro Mode Toggle */}
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h4 className="text-sm font-semibold text-white flex items-center gap-2">
            <CalendarClock className="w-4 h-4 text-sky-400" />
            {t('updates.centerTitle')}
          </h4>
          <p className="text-[11px] text-slate-400 mt-0.5">{t('updates.centerSubtitle')}</p>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <button
            type="button"
            disabled={checkingUpstream}
            onClick={() => void handleCheckUpstream()}
            className="inline-flex items-center gap-1.5 rounded-lg border border-slate-700 bg-slate-900 hover:border-sky-500 px-2.5 py-1.5 text-xs font-semibold text-slate-200"
          >
            <RefreshCw className={`w-3.5 h-3.5 ${checkingUpstream ? 'animate-spin' : ''}`} />
            {t('updates.checkNow')}
          </button>
          {alertCfg && (
            <button
              type="button"
              onClick={() => setAlertPanelOpen((v) => !v)}
              className={`inline-flex items-center gap-1.5 rounded-lg border px-2.5 py-1.5 text-xs font-semibold ${
                alertPanelOpen
                  ? 'border-amber-500/60 bg-amber-500/15 text-amber-200'
                  : 'border-slate-700 bg-slate-900 hover:border-amber-500/50 text-slate-200'
              }`}
            >
              <Bell className="w-3.5 h-3.5 text-amber-400" />
              {t('updates.urgentAlertsBtn')}
            </button>
          )}
          {canManageOTA && (
          <div className="inline-flex rounded-lg border border-slate-700 bg-slate-900 p-0.5 text-xs">
            <button
              type="button"
              onClick={() => setProMode(false)}
              className={`inline-flex items-center gap-1 rounded-md px-2.5 py-1 font-semibold transition ${
                !proMode ? 'bg-indigo-600 text-white' : 'text-slate-400 hover:text-white'
              }`}
            >
              <Sparkles className="w-3 h-3" />
              {t('updates.easyMode')}
            </button>
            <button
              type="button"
              onClick={() => setProMode(true)}
              className={`inline-flex items-center gap-1 rounded-md px-2.5 py-1 font-semibold transition ${
                proMode ? 'bg-indigo-600 text-white' : 'text-slate-400 hover:text-white'
              }`}
            >
              <SlidersHorizontal className="w-3 h-3" />
              {t('updates.proMode')}
            </button>
          </div>
          )}
        </div>
      </div>

      {/* 1-Click Server Self-Update Card (Visible ONLY to authorized Platform / System Admin with system.update) */}
      {canSystemUpdate && serverStatus?.can_update_server && (
        <div
          data-testid="server-self-update-card"
          className="rounded-xl border border-indigo-500/35 bg-indigo-950/25 p-3.5 space-y-2.5 text-xs"
        >
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div className="flex flex-wrap items-center gap-2">
              <Server className="w-4 h-4 text-indigo-400" />
              <span className="font-bold text-white">{t('updates.serverUpdateTitle')}</span>
              <span className="rounded-full bg-slate-900 border border-slate-700 px-2 py-0.5 text-[10px] font-mono text-slate-300">
                Core v{serverStatus.core_version}
                {serverStatus.latest_core_version ? ` → v${serverStatus.latest_core_version}` : ''}
              </span>
              {serverStatus.cloud_version && (
                <span className="rounded-full bg-slate-900 border border-slate-700 px-2 py-0.5 text-[10px] font-mono text-sky-300">
                  Cloud v{serverStatus.cloud_version}
                  {serverStatus.latest_cloud_version ? ` → v${serverStatus.latest_cloud_version}` : ''}
                </span>
              )}
              {serverStatus.is_urgent && (
                <span className="inline-flex items-center gap-1 rounded-full bg-rose-500/20 border border-rose-500/40 px-2 py-0.5 text-[10px] font-semibold text-rose-300">
                  <AlertTriangle className="w-3 h-3" />
                  {t('updates.urgentBadge')}
                </span>
              )}
            </div>
            <div className="flex items-center gap-2">
              <span className="text-[10px] uppercase tracking-wide text-slate-400">
                {serverStatus.self_update_mode}
              </span>
              <button
                type="button"
                data-testid="apply-server-update-btn"
                disabled={applyingServerUpdate || !serverStatus.self_update_supported}
                onClick={() => void handleApplyServerUpdate()}
                className="inline-flex items-center gap-1.5 rounded-lg bg-indigo-600 hover:bg-indigo-500 disabled:opacity-40 disabled:cursor-not-allowed px-3 py-1.5 text-xs font-semibold text-white"
              >
                <CloudDownload className="w-3.5 h-3.5" />
                {applyingServerUpdate ? t('updates.serverUpdating') : t('updates.applyServerNow')}
              </button>
            </div>
          </div>
          {!serverStatus.self_update_supported && (
            <p className="text-[11px] text-amber-300">{t('updates.serverReadOnlyHint')}</p>
          )}
          {serverUpdateMsg && (
            <p className="text-[11px] text-emerald-300 font-medium">{serverUpdateMsg}</p>
          )}
        </div>
      )}

      {/* Urgent Update Email Alerts Configuration Panel (Update Manager) */}
      {alertPanelOpen && alertCfg && (
        <div
          data-testid="update-alert-config-panel"
          className="rounded-xl border border-amber-500/35 bg-slate-900/90 p-3.5 space-y-2.5 text-xs"
        >
          <div className="flex flex-wrap items-center justify-between gap-2">
            <span className="font-semibold text-white flex items-center gap-1.5">
              <Bell className="w-3.5 h-3.5 text-amber-400" />
              {t('updates.urgentAlertsTitle')}
            </span>
            <span
              className={`rounded-full px-2 py-0.5 text-[10px] font-semibold border ${
                alertCfg.smtp_configured
                  ? 'border-emerald-500/40 bg-emerald-500/15 text-emerald-300'
                  : 'border-amber-500/40 bg-amber-500/10 text-amber-300'
              }`}
            >
              {alertCfg.smtp_configured ? 'SMTP OK' : 'SMTP non configurato'}
            </span>
          </div>
          <div className="flex flex-wrap items-center gap-4">
            <label className="inline-flex items-center gap-1.5 text-slate-200 cursor-pointer">
              <input
                type="checkbox"
                checked={alertCfg.enabled}
                onChange={(e) => setAlertCfg({ ...alertCfg, enabled: e.target.checked })}
              />
              {t('updates.alertEnabledLabel')}
            </label>
            <label className="inline-flex items-center gap-1.5 text-slate-200 cursor-pointer">
              <input
                type="checkbox"
                checked={alertCfg.only_urgent}
                onChange={(e) => setAlertCfg({ ...alertCfg, only_urgent: e.target.checked })}
              />
              {t('updates.alertOnlyUrgentLabel')}
            </label>
          </div>
          <div className="grid grid-cols-1 sm:grid-cols-2 gap-2">
            <div>
              <label className="block text-[11px] text-slate-400 mb-1">
                {t('updates.alertNotifyModeLabel')}
              </label>
              <select
                aria-label={t('updates.alertNotifyModeLabel')}
                value={alertCfg.notify_mode}
                onChange={(e) =>
                  setAlertCfg({
                    ...alertCfg,
                    notify_mode: e.target.value as UpdateAlertConfig['notify_mode'],
                  })
                }
                className="w-full rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-white"
              >
                <option value="update_managers">{t('updates.alertModeManagers')}</option>
                <option value="admins">{t('updates.alertModeAdmins')}</option>
                <option value="custom">{t('updates.alertModeCustom')}</option>
                <option value="update_managers_and_custom">{t('updates.alertModeManagersAndCustom')}</option>
              </select>
            </div>
            {(alertCfg.notify_mode === 'custom' || alertCfg.notify_mode === 'update_managers_and_custom') && (
              <div>
                <label className="block text-[11px] text-slate-400 mb-1">
                  {t('updates.alertNotifyEmailsLabel')}
                </label>
                <input
                  type="text"
                  aria-label={t('updates.alertNotifyEmailsLabel')}
                  value={alertCfg.notify_emails || ''}
                  onChange={(e) => setAlertCfg({ ...alertCfg, notify_emails: e.target.value })}
                  placeholder="ops@azienda.it, cto@azienda.it"
                  className="w-full rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-white"
                />
              </div>
            )}
          </div>
          <div className="flex flex-wrap items-center justify-end gap-2">
            <button
              type="button"
              disabled={testingAlertCfg}
              onClick={() => void handleTestAlertConfig()}
              className="rounded-lg border border-slate-700 bg-slate-950 hover:border-amber-500 px-3 py-1.5 font-semibold text-slate-200"
            >
              {testingAlertCfg ? '...' : t('updates.alertSendTest')}
            </button>
            <button
              type="button"
              disabled={savingAlertCfg}
              onClick={() => void handleSaveAlertConfig()}
              className="rounded-lg bg-amber-600 hover:bg-amber-500 px-3 py-1.5 font-semibold text-white"
            >
              {savingAlertCfg ? '...' : t('updates.saveStrategy')}
            </button>
          </div>
        </div>
      )}

      {/* Upstream Public Components Discovery Strip */}
      {systemUpdates && systemUpdates.components && systemUpdates.components.length > 0 && (
        <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-4 gap-2.5">
          {systemUpdates.components.map((comp) => {
            const coreIncompat = comp.compatible_with_core === false;
            return (
            <div
              key={comp.component}
              className="rounded-lg border border-slate-800 bg-slate-900/80 p-3 space-y-2 text-xs"
            >
              <div className="flex flex-wrap items-center justify-between gap-1.5">
                <span className="font-semibold text-white uppercase tracking-wide text-[11px]">
                  {comp.component}
                </span>
                <div className="flex flex-wrap items-center gap-1">
                  {comp.is_urgent && (
                    <span className="rounded-full bg-rose-500/20 border border-rose-500/40 px-2 py-0.5 text-[10px] font-semibold text-rose-300">
                      {t('updates.urgentBadge')}
                    </span>
                  )}
                  {comp.update_available ? (
                    <span className="rounded-full bg-amber-500/20 border border-amber-500/40 px-2 py-0.5 text-[10px] font-semibold text-amber-300">
                      {t('updates.updateAvailable')}
                    </span>
                  ) : (
                    <span className="rounded-full bg-emerald-500/15 border border-emerald-500/30 px-2 py-0.5 text-[10px] font-semibold text-emerald-300">
                      {t('updates.upToDate')}
                    </span>
                  )}
                </div>
              </div>
              <div className="text-[11px] font-mono text-slate-300">
                {comp.current_version ? `v${comp.current_version}` : '—'} →{' '}
                <span className="text-sky-300">
                  {comp.latest_version ? `v${comp.latest_version}` : '—'}
                </span>
              </div>
              {comp.min_core_version && (
                <div
                  className={`text-[10px] font-medium ${
                    coreIncompat ? 'text-rose-300' : 'text-slate-400'
                  }`}
                >
                  {t('updates.requiresCorePrefix')} v{comp.min_core_version}
                  {coreIncompat ? ` — ${t('updates.coreTooOldNotice')}` : ''}
                </div>
              )}
              {canManageOTA &&
                (comp.component === 'player' || comp.component === 'web-player') &&
                Array.isArray(comp.assets) &&
                comp.assets.length > 0 && (
                  <div className="flex flex-wrap gap-1 pt-1">
                    {comp.assets.slice(0, 3).map((asset) => (
                      <button
                        key={asset.name}
                        type="button"
                        disabled={importingAsset === asset.name || coreIncompat}
                        title={
                          coreIncompat
                            ? `${t('updates.coreTooOldNotice')} (≥ v${comp.min_core_version})`
                            : undefined
                        }
                        onClick={() => void handleImportUpstreamAsset(comp.latest_version, asset)}
                        className="inline-flex items-center gap-1 rounded bg-sky-600/20 border border-sky-500/40 hover:bg-sky-600/30 disabled:opacity-40 disabled:cursor-not-allowed px-2 py-0.5 text-[10px] font-semibold text-sky-200"
                      >
                        <CloudDownload className="w-3 h-3" />
                        {t('updates.importOta')} ({asset.os_type}/{asset.arch})
                      </button>
                    ))}
                  </div>
                )}
            </div>
            );
          })}
        </div>
      )}

      {/* EASY / PRO MODE (Player OTA policies & rollouts — requires ota.manage) */}
      {canManageOTA && (!proMode ? (
        <div className="space-y-3">
          <div className="grid grid-cols-1 md:grid-cols-3 gap-3">
            {(
              [
                {
                  id: 'smart_off_hours' as const,
                  title: t('updates.modeSmartTitle'),
                  desc: t('updates.modeSmartDesc'),
                  badge: t('updates.recommended'),
                },
                {
                  id: 'manual' as const,
                  title: t('updates.modeManualTitle'),
                  desc: t('updates.modeManualDesc'),
                },
                {
                  id: 'immediate' as const,
                  title: t('updates.modeImmediateTitle'),
                  desc: t('updates.modeImmediateDesc'),
                },
              ] as const
            ).map((card) => {
              const selected = easyModeSelection === card.id;
              return (
                <button
                  key={card.id}
                  type="button"
                  onClick={() => setEasyModeSelection(card.id)}
                  className={`text-left rounded-xl border p-3.5 transition space-y-1.5 ${
                    selected
                      ? 'border-indigo-500 bg-indigo-500/10'
                      : 'border-slate-800 bg-slate-900/70 hover:border-slate-700'
                  }`}
                >
                  <div className="flex items-center justify-between gap-2">
                    <span className="text-xs font-bold text-white">{card.title}</span>
                    {'badge' in card && card.badge && (
                      <span className="rounded-full bg-emerald-500/20 border border-emerald-500/40 px-2 py-0.5 text-[10px] font-semibold text-emerald-300">
                        {card.badge}
                      </span>
                    )}
                  </div>
                  <p className="text-[11px] text-slate-400 leading-relaxed">{card.desc}</p>
                </button>
              );
            })}
          </div>

          <div className="flex flex-wrap items-center justify-between gap-3 rounded-lg border border-slate-800 bg-slate-900/60 px-3.5 py-2.5">
            <label className="inline-flex items-center gap-2 text-xs text-slate-200 cursor-pointer">
              <input
                type="checkbox"
                checked={autoUpdatePlugins}
                onChange={(e) => setAutoUpdatePlugins(e.target.checked)}
                className="rounded border-slate-600 bg-slate-950"
              />
              {t('updates.autoUpdatePluginsLabel')}
            </label>
            <button
              type="button"
              disabled={savingPolicy}
              onClick={() => void handleSaveEasyPolicy()}
              className="inline-flex items-center gap-1.5 rounded-lg bg-indigo-600 hover:bg-indigo-500 px-3.5 py-1.5 text-xs font-semibold text-white"
            >
              <CheckCircle2 className="w-3.5 h-3.5" />
              {t('updates.saveStrategy')}
            </button>
          </div>
        </div>
      ) : (
        /* PRO MODE */
        <div className="space-y-4">
          <div className="flex items-center gap-2 border-b border-slate-800 pb-2 text-xs">
            <button
              type="button"
              onClick={() => setProTab('schedules')}
              className={`rounded-lg px-3 py-1.5 font-semibold ${
                proTab === 'schedules'
                  ? 'bg-sky-600 text-white'
                  : 'bg-slate-900 text-slate-400 hover:text-white'
              }`}
            >
              {t('updates.proTabSchedules')}
            </button>
            <button
              type="button"
              onClick={() => setProTab('rollouts')}
              className={`inline-flex items-center gap-1.5 rounded-lg px-3 py-1.5 font-semibold ${
                proTab === 'rollouts'
                  ? 'bg-sky-600 text-white'
                  : 'bg-slate-900 text-slate-400 hover:text-white'
              }`}
            >
              <Layers className="w-3.5 h-3.5" />
              {t('updates.proTabRollouts')} ({rollouts.length})
            </button>
          </div>

          {proTab === 'schedules' ? (
            <div className="space-y-4">
              <form
                onSubmit={(e) => void handleSaveProOverride(e)}
                className="rounded-xl border border-slate-800 bg-slate-900/70 p-3.5 space-y-3 text-xs"
              >
                <div className="grid grid-cols-1 sm:grid-cols-3 gap-2.5">
                  <div>
                    <label className="block text-[11px] text-slate-400 mb-1">
                      {t('updates.scopeTypeLabel')}
                    </label>
                    <select
                      aria-label={t('updates.scopeTypeLabel')}
                      value={scopeType}
                      onChange={(e) => {
                        setScopeType(e.target.value as 'workspace' | 'group' | 'device');
                        setScopeId('');
                      }}
                      className="w-full rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-white"
                    >
                      <option value="workspace">{t('updates.scopeWorkspace')}</option>
                      <option value="group">{t('updates.scopeGroup')}</option>
                      <option value="device">{t('updates.scopeDevice')}</option>
                    </select>
                  </div>

                  {scopeType !== 'workspace' && (
                    <div>
                      <label className="block text-[11px] text-slate-400 mb-1">
                        {t('updates.targetLabel')}
                      </label>
                      <select
                        aria-label={t('updates.targetLabel')}
                        value={scopeId}
                        onChange={(e) => setScopeId(e.target.value)}
                        className="w-full rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-white"
                      >
                        <option value="">—</option>
                        {scopeType === 'group'
                          ? groups.map((g) => (
                              <option key={g.id} value={g.id}>
                                {g.name}
                              </option>
                            ))
                          : devices.map((d) => (
                              <option key={d.id} value={d.id}>
                                {d.name || d.hostname || d.id}
                              </option>
                            ))}
                      </select>
                    </div>
                  )}

                  <div>
                    <label className="block text-[11px] text-slate-400 mb-1">
                      {t('updates.modeLabel')}
                    </label>
                    <select
                      aria-label={t('updates.modeLabel')}
                      value={overrideMode}
                      onChange={(e) =>
                        setOverrideMode(
                          e.target.value as 'smart_off_hours' | 'custom_window' | 'manual' | 'immediate'
                        )
                      }
                      className="w-full rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-white"
                    >
                      <option value="smart_off_hours">{t('updates.modeSmartTitle')}</option>
                      <option value="custom_window">{t('updates.modeCustomTitle')}</option>
                      <option value="manual">{t('updates.modeManualTitle')}</option>
                      <option value="immediate">{t('updates.modeImmediateTitle')}</option>
                    </select>
                  </div>
                </div>

                <div className="grid grid-cols-1 sm:grid-cols-4 gap-2.5">
                  <div>
                    <label className="block text-[11px] text-slate-400 mb-1">
                      {t('updates.windowStart')}
                    </label>
                    <input
                      type="time"
                      aria-label={t('updates.windowStart')}
                      value={windowStart}
                      onChange={(e) => setWindowStart(e.target.value)}
                      className="w-full rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-white"
                    />
                  </div>
                  <div>
                    <label className="block text-[11px] text-slate-400 mb-1">
                      {t('updates.windowEnd')}
                    </label>
                    <input
                      type="time"
                      aria-label={t('updates.windowEnd')}
                      value={windowEnd}
                      onChange={(e) => setWindowEnd(e.target.value)}
                      className="w-full rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-white"
                    />
                  </div>
                  <div>
                    <label className="block text-[11px] text-slate-400 mb-1">
                      {t('updates.timezoneLabel')}
                    </label>
                    <input
                      aria-label={t('updates.timezoneLabel')}
                      value={timezone}
                      onChange={(e) => setTimezone(e.target.value)}
                      placeholder="Europe/Rome"
                      className="w-full rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-white"
                    />
                  </div>
                  <div>
                    <label className="block text-[11px] text-slate-400 mb-1">
                      {t('updates.scheduledDateLabel')}
                    </label>
                    <input
                      type="datetime-local"
                      aria-label={t('updates.scheduledDateLabel')}
                      value={scheduledLocal}
                      onChange={(e) => setScheduledLocal(e.target.value)}
                      className="w-full rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-white"
                    />
                  </div>
                </div>

                <div className="flex flex-wrap items-center justify-between gap-2">
                  <div className="flex flex-wrap items-center gap-1.5">
                    {WEEKDAY_LABELS.map((lbl, idx) => (
                      <button
                        key={lbl}
                        type="button"
                        onClick={() => toggleDay(idx)}
                        className={`rounded-md px-2 py-1 text-[11px] font-semibold ${
                          daysOfWeek.includes(idx)
                            ? 'bg-indigo-600 text-white'
                            : 'bg-slate-950 text-slate-400 border border-slate-800'
                        }`}
                      >
                        {lbl}
                      </button>
                    ))}
                    <label className="ml-2 inline-flex items-center gap-1.5 text-[11px] text-slate-300 cursor-pointer">
                      <input
                        type="checkbox"
                        checked={useOffDuty}
                        onChange={(e) => setUseOffDuty(e.target.checked)}
                      />
                      {t('updates.reuseOffDutyLabel')}
                    </label>
                  </div>
                  <button
                    type="submit"
                    disabled={savingPolicy}
                    className="rounded-lg bg-indigo-600 hover:bg-indigo-500 px-3 py-1.5 font-semibold text-white"
                  >
                    {t('updates.saveOverride')}
                  </button>
                </div>
              </form>

              {allPolicies.length > 0 && (
                <div className="space-y-1.5">
                  {allPolicies.map((pol) => (
                    <div
                      key={pol.id}
                      className="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-slate-800 bg-slate-900/60 px-3 py-2 text-xs"
                    >
                      <div className="space-y-0.5">
                        <div className="font-semibold text-white">
                          {resolveScopeLabel(pol)} ·{' '}
                          <span className="text-sky-300">{pol.mode}</span>
                        </div>
                        <div className="text-[11px] text-slate-400 font-mono">
                          {pol.window_start_hhmm}–{pol.window_end_hhmm} ({pol.timezone})
                          {pol.scheduled_at_utc ? ` · start ≥ ${pol.scheduled_at_utc}` : ''}
                        </div>
                      </div>
                      {pol.scope_type !== 'workspace' && (
                        <button
                          type="button"
                          onClick={async () => {
                            await api.deleteUpdatePolicy(pol.id);
                            await loadData();
                          }}
                          className="text-rose-400 hover:text-rose-300 p-1"
                          title="Delete override"
                        >
                          <Trash2 className="w-3.5 h-3.5" />
                        </button>
                      )}
                    </div>
                  ))}
                </div>
              )}
            </div>
          ) : (
            /* PRO TAB 2: Progressive Rollouts */
            <div className="space-y-4">
              <form
                onSubmit={(e) => void handleCreateProgressiveRollout(e)}
                className="rounded-xl border border-slate-800 bg-slate-900/70 p-3.5 space-y-3 text-xs"
              >
                <div className="grid grid-cols-1 sm:grid-cols-4 gap-2.5">
                  <div>
                    <label className="block text-[11px] text-slate-400 mb-1">
                      {t('updates.selectRelease')}
                    </label>
                    <select
                      aria-label={t('updates.selectRelease')}
                      value={rolloutReleaseId}
                      onChange={(e) => setRolloutReleaseId(e.target.value)}
                      className="w-full rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-white"
                    >
                      <option value="">—</option>
                      {otaReleases.map((r) => (
                        <option key={r.id} value={r.id}>
                          v{r.version} ({r.os_type}/{r.arch} · {r.channel})
                        </option>
                      ))}
                    </select>
                  </div>
                  <div>
                    <label className="block text-[11px] text-slate-400 mb-1">
                      {t('updates.wavesPctLabel')}
                    </label>
                    <input
                      aria-label={t('updates.wavesPctLabel')}
                      value={rolloutWavesText}
                      onChange={(e) => setRolloutWavesText(e.target.value)}
                      placeholder="10,50,100"
                      className="w-full rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-white font-mono"
                    />
                  </div>
                  <div>
                    <label className="block text-[11px] text-slate-400 mb-1">
                      {t('updates.soakMinutesLabel')}
                    </label>
                    <input
                      type="number"
                      min={0}
                      aria-label={t('updates.soakMinutesLabel')}
                      value={rolloutSoakMin}
                      onChange={(e) => setRolloutSoakMin(Number(e.target.value))}
                      className="w-full rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-white"
                    />
                  </div>
                  <div>
                    <label className="block text-[11px] text-slate-400 mb-1">
                      {t('updates.maxFailuresLabel')}
                    </label>
                    <input
                      type="number"
                      min={0}
                      aria-label={t('updates.maxFailuresLabel')}
                      value={rolloutMaxFail}
                      onChange={(e) => setRolloutMaxFail(Number(e.target.value))}
                      className="w-full rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-white"
                    />
                  </div>
                </div>

                <div className="grid grid-cols-1 sm:grid-cols-2 gap-2.5">
                  <input
                    aria-label={t('updates.rolloutNamePlaceholder')}
                    value={rolloutName}
                    onChange={(e) => setRolloutName(e.target.value)}
                    placeholder={t('updates.rolloutNamePlaceholder')}
                    className="rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-white"
                  />
                  <input
                    type="datetime-local"
                    aria-label={t('updates.scheduledDateLabel')}
                    value={rolloutScheduledLocal}
                    onChange={(e) => setRolloutScheduledLocal(e.target.value)}
                    className="rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-white"
                  />
                </div>

                {groups.length > 0 && (
                  <div className="flex flex-wrap items-center gap-1.5">
                    <span className="text-[11px] text-slate-400">{t('updates.targetGroupsLabel')}:</span>
                    {groups.map((g) => (
                      <button
                        key={g.id}
                        type="button"
                        onClick={() => toggleGroupSelection(g.id)}
                        className={`rounded-full px-2.5 py-0.5 text-[11px] font-semibold border ${
                          rolloutGroupIds.includes(g.id)
                            ? 'bg-sky-600/20 border-sky-500 text-sky-200'
                            : 'bg-slate-950 border-slate-800 text-slate-400'
                        }`}
                      >
                        {g.name}
                      </button>
                    ))}
                  </div>
                )}

                <div className="flex flex-wrap items-center justify-between gap-2">
                  <label className="inline-flex items-center gap-1.5 text-[11px] text-slate-300 cursor-pointer">
                    <input
                      type="checkbox"
                      checked={rolloutRespectWindow}
                      onChange={(e) => setRolloutRespectWindow(e.target.checked)}
                    />
                    {t('updates.respectWindowPerWave')}
                  </label>
                  <button
                    type="submit"
                    disabled={creatingRollout || !rolloutReleaseId}
                    className="inline-flex items-center gap-1.5 rounded-lg bg-emerald-600 hover:bg-emerald-500 disabled:opacity-50 px-3.5 py-1.5 font-semibold text-white"
                  >
                    <ShieldCheck className="w-3.5 h-3.5" />
                    {t('updates.launchRollout')}
                  </button>
                </div>
              </form>

              {rollouts.length > 0 && (
                <div className="space-y-2">
                  {rollouts.map((item) => {
                    const ro = item.rollout;
                    const halted = ro.status === 'halted';
                    return (
                      <div
                        key={ro.id}
                        className={`rounded-lg border p-3 text-xs space-y-2 ${
                          halted
                            ? 'border-rose-500/50 bg-rose-500/10'
                            : 'border-slate-800 bg-slate-900/70'
                        }`}
                      >
                        <div className="flex flex-wrap items-center justify-between gap-2">
                          <div>
                            <span className="font-bold text-white">{ro.name}</span>
                            <span className="ml-2 font-mono text-[11px] text-slate-400">
                              v{item.release_version} ({item.release_os_type}) · Wave{' '}
                              {ro.current_wave_index + 1}/{ro.waves_pct.length} ({item.current_wave_pct}%)
                            </span>
                          </div>
                          <span
                            className={`rounded-full px-2 py-0.5 text-[10px] font-bold uppercase ${
                              halted
                                ? 'bg-rose-500/20 text-rose-300 border border-rose-500/40'
                                : ro.status === 'completed'
                                ? 'bg-emerald-500/20 text-emerald-300 border border-emerald-500/40'
                                : 'bg-sky-500/20 text-sky-300 border border-sky-500/40'
                            }`}
                          >
                            {ro.status}
                          </span>
                        </div>
                        {halted && ro.halt_reason && (
                          <div className="flex items-center gap-1.5 text-[11px] text-rose-300 font-medium">
                            <AlertTriangle className="w-3.5 h-3.5 shrink-0" />
                            {t('updates.circuitBreakerHalted')}: {ro.halt_reason}
                          </div>
                        )}
                        <div className="flex flex-wrap items-center justify-between gap-2 text-[11px] text-slate-300">
                          <div className="flex flex-wrap gap-3 font-mono">
                            <span>Eligible: {item.eligible_devices}</span>
                            <span>Staged: {item.counts?.staged ?? 0}</span>
                            <span className="text-emerald-300">Applied: {item.counts?.applied ?? 0}</span>
                            <span className="text-rose-300">
                              Rollback/Err: {(item.counts?.rolled_back ?? 0) + (item.counts?.failed ?? 0)}
                            </span>
                          </div>
                          {ro.status !== 'completed' && ro.status !== 'cancelled' && (
                            <div className="flex items-center gap-1.5">
                              {ro.status === 'running' ? (
                                <button
                                  type="button"
                                  onClick={() => void handleRolloutAction(ro.id, 'pause')}
                                  className="inline-flex items-center gap-1 rounded bg-slate-800 hover:bg-slate-700 px-2 py-1 text-[11px] font-semibold text-white"
                                >
                                  <Pause className="w-3 h-3" /> Pause
                                </button>
                              ) : (
                                <button
                                  type="button"
                                  onClick={() => void handleRolloutAction(ro.id, 'resume')}
                                  className="inline-flex items-center gap-1 rounded bg-emerald-600 hover:bg-emerald-500 px-2 py-1 text-[11px] font-semibold text-white"
                                >
                                  <Play className="w-3 h-3" /> Resume
                                </button>
                              )}
                              <button
                                type="button"
                                onClick={() => void handleRolloutAction(ro.id, 'advance')}
                                className="inline-flex items-center gap-1 rounded bg-indigo-600 hover:bg-indigo-500 px-2 py-1 text-[11px] font-semibold text-white"
                              >
                                <SkipForward className="w-3 h-3" /> {t('updates.advanceWave')}
                              </button>
                              <button
                                type="button"
                                onClick={() => void handleRolloutAction(ro.id, 'cancel')}
                                className="inline-flex items-center gap-1 rounded bg-rose-600/20 border border-rose-500/40 px-2 py-1 text-[11px] font-semibold text-rose-300"
                              >
                                <XCircle className="w-3 h-3" /> {t('updates.cancelRollout')}
                              </button>
                            </div>
                          )}
                        </div>
                      </div>
                    );
                  })}
                </div>
              )}
            </div>
          )}
        </div>
      ))}
    </div>
  );
};
