import React, { useEffect, useState } from 'react';
import {
  Activity,
  AlertTriangle,
  ArrowDown,
  ArrowDownLeft,
  ArrowDownRight,
  ArrowLeft,
  ArrowRight,
  ArrowUp,
  ArrowUpLeft,
  ArrowUpRight,
  Ban,
  Camera,
  ChevronDown,
  MonitorCog,
  Copy,
  Download,
  HardDrive,
  Headphones,
  History,
  Lock,
  LockOpen,
  QrCode,
  Radio,
  RotateCw,
  ShieldCheck,
  SlidersHorizontal,
  Terminal,
  Trash2,
  UserX,
  Volume2,
  VolumeX,
  X,
} from 'lucide-react';
import { QRCodeSVG } from 'qrcode.react';
import { api } from '../api';
import { ConfirmAction, FilterSummary, SearchField } from './ManagementControls';
import { ModalDialog } from './ModalDialog';
import { extractDeviceAudioTelemetry } from './AudioRadioView';
import type {
  ApplianceInitResponse,
  AuditLog,
  CompatibilityWarning,
  Device,
  DeviceConfig,
  DeviceGroup,
  DeviceLogEntry,
  DeviceMode,
  DisplayOutput,
  EmergencyArrowDirection,
  EnrollmentTokenInfo,
  LiveFrameEvent,
  Playlist,
  PowerSchedule,
  ScheduleTimeMode,
  ScreenshotUpdateEvent,
  ShellExecResult,
  Template,
  Workspace,
} from '../types';
import { AssignmentConfirmModal, extractCityFromLocation } from './AssignmentConfirmModal';
import { LiveScreenModal } from './LiveScreenModal';
import { useI18n } from '../i18n';

const POWER_WEEKDAYS = [
  { val: 1, label: 'Lun' },
  { val: 2, label: 'Mar' },
  { val: 3, label: 'Mer' },
  { val: 4, label: 'Gio' },
  { val: 5, label: 'Ven' },
  { val: 6, label: 'Sab' },
  { val: 0, label: 'Dom' },
];

function formatDeviceTimezoneBadge(telemetryJson?: string): string | null {
  if (!telemetryJson) return null;
  try {
    const parsed = JSON.parse(telemetryJson) as {
      timezone_name?: string;
      utc_offset_min?: number;
    };
    const tzName = (parsed.timezone_name || '').trim();
    if (!tzName && typeof parsed.utc_offset_min !== 'number') return null;
    const min = parsed.utc_offset_min ?? 0;
    const sign = min >= 0 ? '+' : '-';
    const absMin = Math.abs(min);
    const hrs = Math.floor(absMin / 60);
    const rem = absMin % 60;
    const offsetStr = rem === 0 ? `UTC${sign}${hrs}` : `UTC${sign}${hrs}:${String(rem).padStart(2, '0')}`;
    return tzName ? `${tzName} (${offsetStr})` : offsetStr;
  } catch {
    return null;
  }
}

interface ParsedTelemetryMetrics {
  cpuPercent?: number;
  memoryFreeMb?: number;
  diskFreeMb?: number;
  ntpOffsetMs?: number;
  socTempC?: number;
  warnings: string[];
}

function parseTelemetryMetrics(telemetryJson?: string): ParsedTelemetryMetrics | null {
  if (!telemetryJson) return null;
  try {
    const parsed = JSON.parse(telemetryJson) as {
      cpu_percent?: number;
      memory_free_mb?: number;
      disk_free_mb?: number;
      ntp_offset_ms?: number;
      soc_temp_c?: number;
    };
    const hasAny =
      typeof parsed.cpu_percent === 'number' ||
      typeof parsed.memory_free_mb === 'number' ||
      typeof parsed.disk_free_mb === 'number' ||
      typeof parsed.ntp_offset_ms === 'number' ||
      typeof parsed.soc_temp_c === 'number';
    if (!hasAny) return null;
    const warnings: string[] = [];
    if (typeof parsed.disk_free_mb === 'number' && parsed.disk_free_mb > 0 && parsed.disk_free_mb < 500) {
      warnings.push(`Disco basso (${Math.round(parsed.disk_free_mb)} MB)`);
    }
    if (typeof parsed.ntp_offset_ms === 'number' && Math.abs(parsed.ntp_offset_ms) > 200) {
      warnings.push(`Drift NTP (${Math.round(parsed.ntp_offset_ms)} ms)`);
    }
    if (typeof parsed.cpu_percent === 'number' && parsed.cpu_percent > 90) {
      warnings.push(`CPU alta (${Math.round(parsed.cpu_percent)}%)`);
    }
    if (typeof parsed.soc_temp_c === 'number' && parsed.soc_temp_c > 80) {
      warnings.push(`Temp SoC (${Math.round(parsed.soc_temp_c)}°C)`);
    }
    return {
      cpuPercent: parsed.cpu_percent,
      memoryFreeMb: parsed.memory_free_mb,
      diskFreeMb: parsed.disk_free_mb,
      ntpOffsetMs: parsed.ntp_offset_ms,
      socTempC: parsed.soc_temp_c,
      warnings,
    };
  } catch {
    return null;
  }
}

const EMERGENCY_ARROW_OPTIONS: Array<{
  dir: EmergencyArrowDirection;
  label: string;
  renderIcon: () => React.ReactNode;
}> = [
  { dir: 'up_left', label: 'Alto-Sinistra', renderIcon: () => <ArrowUpLeft className="w-4 h-4" /> },
  { dir: 'up', label: 'Alto', renderIcon: () => <ArrowUp className="w-4 h-4" /> },
  { dir: 'up_right', label: 'Alto-Destra', renderIcon: () => <ArrowUpRight className="w-4 h-4" /> },
  { dir: 'left', label: 'Sinistra', renderIcon: () => <ArrowLeft className="w-4 h-4" /> },
  { dir: '', label: 'Nessuna', renderIcon: () => <Ban className="w-3.5 h-3.5" /> },
  { dir: 'right', label: 'Destra', renderIcon: () => <ArrowRight className="w-4 h-4" /> },
  { dir: 'down_left', label: 'Basso-Sinistra', renderIcon: () => <ArrowDownLeft className="w-4 h-4" /> },
  { dir: 'down', label: 'Basso', renderIcon: () => <ArrowDown className="w-4 h-4" /> },
  { dir: 'down_right', label: 'Basso-Destra', renderIcon: () => <ArrowDownRight className="w-4 h-4" /> },
];

interface DevicesViewProps {
  workspace: Workspace | null;
  devices: Device[];
  groups: DeviceGroup[];
  templates: Template[];
  playlists?: Playlist[];
  tokens: EnrollmentTokenInfo[];
  canPreview?: boolean;
  canStream?: boolean;
  canShell?: boolean;
  permissions?: string[];
  liveScreenshots?: Record<string, ScreenshotUpdateEvent>;
  liveFrames?: Record<string, LiveFrameEvent>;
  liveLogsByDevice?: Record<string, DeviceLogEntry[]>;
  onRefresh: () => Promise<void>;
  onNotify: (msg: string) => void;
}

export const DevicesView: React.FC<DevicesViewProps> = ({
  workspace,
  devices,
  groups,
  templates,
  playlists = [],
  tokens,
  canPreview = true,
  canStream = true,
  canShell = true,
  permissions = ['*'],
  liveScreenshots = {},
  liveFrames = {},
  liveLogsByDevice = {},
  onRefresh,
  onNotify,
}) => {
  const { t } = useI18n();
  const canManageOTA = permissions.includes('*') || permissions.includes('ota.manage');
  const [approvingDevice, setApprovingDevice] = useState<Device | null>(null);
  const [approveMethod, setApproveMethod] = useState<'code' | 'sas'>('code');
  const [confirmCode, setConfirmCode] = useState('');
  const [confirmSas, setConfirmSas] = useState('');
  const [deviceName, setDeviceName] = useState('');
  const [assignGroupId, setAssignGroupId] = useState('');
  const [assignTemplateId, setAssignTemplateId] = useState('');
  const [assignDeviceMode, setAssignDeviceMode] = useState<DeviceMode>('signage');
  const [createdToken, setCreatedToken] = useState<{ token: string; qr_payload: string } | null>(null);
  const [nowMs, setNowMs] = useState(Date.now());
  const [editingCfgDeviceId, setEditingCfgDeviceId] = useState<string | null>(null);
  const [cfgDraft, setCfgDraft] = useState<DeviceConfig>({
    device_id: '',
    rotation_degrees: 0,
    master_volume: 100,
    bandwidth_kbps: 0,
    screenshot_interval_sec: 300,
    resolution: '',
    ntp_server: '',
  });
  const [powerDraft, setPowerDraft] = useState<PowerSchedule>({
    on_hhmm: '08:00',
    off_hhmm: '20:00',
    days: [1, 2, 3, 4, 5],
    time_mode: 'local',
    default_input: 'HDMI1',
    enabled: false,
  });
  const [previewsByDevice, setPreviewsByDevice] = useState<Record<string, { image_b64: string; captured_at: string }>>({});
  const [streamingDevice, setStreamingDevice] = useState<{ id: string; name: string } | null>(null);
  const [workspaceKioskPassword, setWorkspaceKioskPassword] = useState('');
  const [newGroupName, setNewGroupName] = useState('');
  const [groupPasswordDrafts, setGroupPasswordDrafts] = useState<Record<string, string>>({});
  const [deviceKioskPasswordDraft, setDeviceKioskPasswordDraft] = useState('');
  const [clearDeviceKioskPassword, setClearDeviceKioskPassword] = useState(false);
  const [otaChannelDraft, setOtaChannelDraft] = useState<'stable' | 'beta' | 'canary'>('stable');
  const [pendingTemplateAssign, setPendingTemplateAssign] = useState<{
    device: Device;
    templateId: string;
  } | null>(null);
  const [assigningTemplate, setAssigningTemplate] = useState(false);
  const [compatibilityWarnings, setCompatibilityWarnings] = useState<CompatibilityWarning[]>([]);
  const [checkingCompatibility, setCheckingCompatibility] = useState(false);

  // v2.8: Enrollment token configurator, max_pending_devices, bulk fleet actions & device audit events
  const [tokenGroupId, setTokenGroupId] = useState('');
  const [tokenMaxUses, setTokenMaxUses] = useState(20);
  const [tokenTtlMin, setTokenTtlMin] = useState(30);
  const [tokenRequireManual, setTokenRequireManual] = useState(false);
  const [maxPendingDraft, setMaxPendingDraft] = useState<number>(workspace?.max_pending_devices ?? 20);
  const [fleetQuery, setFleetQuery] = useState('');
  const [fleetStatus, setFleetStatus] = useState('');
  const [fleetGroup, setFleetGroup] = useState('');
  const [selectedDeviceIds, setSelectedDeviceIds] = useState<string[]>([]);
  const [bulkTemplateId, setBulkTemplateId] = useState('');
  const [bulkGroupId, setBulkGroupId] = useState('');
  const [bulkBusy, setBulkBusy] = useState(false);
  const [deviceEventsOpenId, setDeviceEventsOpenId] = useState<string | null>(null);
  const [deviceEventsByDevice, setDeviceEventsByDevice] = useState<Record<string, AuditLog[]>>({});
  const [deviceEventsLoading, setDeviceEventsLoading] = useState<Record<string, boolean>>({});
  const [tagPublishExpr, setTagPublishExpr] = useState('');
  const [tagPublishTemplateId, setTagPublishTemplateId] = useState('');
  const [tagPublishPreview, setTagPublishPreview] = useState<{ count?: number; error?: string } | null>(null);
  const [tagsDraft, setTagsDraft] = useState('');
  const [outputsByDevice, setOutputsByDevice] = useState<Record<string, DisplayOutput[]>>({});
  const [editingOutputId, setEditingOutputId] = useState<string | null>(null);
  const [outPortDraft, setOutPortDraft] = useState('HDMI-2');
  const [outNameDraft, setOutNameDraft] = useState('');
  const [outTplDraft, setOutTplDraft] = useState('');
  const [outPlaylistDraft, setOutPlaylistDraft] = useState('');
  const [outResDraft, setOutResDraft] = useState('1920x1080');
  const [outOrientDraft, setOutOrientDraft] = useState<DisplayOutput['orientation']>('landscape');
  const [outXDraft, setOutXDraft] = useState(1920);
  const [outYDraft, setOutYDraft] = useState(0);
  const [outModeDraft, setOutModeDraft] = useState<'independent' | 'extended_videowall'>('independent');
  const [outBezelTopMm, setOutBezelTopMm] = useState(0);
  const [outBezelRightMm, setOutBezelRightMm] = useState(12);
  const [outBezelBottomMm, setOutBezelBottomMm] = useState(0);
  const [outBezelLeftMm, setOutBezelLeftMm] = useState(0);
  const [outCanvasWidthPx, setOutCanvasWidthPx] = useState(3840);
  const [outCanvasHeightPx, setOutCanvasHeightPx] = useState(1080);

  // v2.23/v2.24: Appliance USB Provisioning & Remote Diagnostics (Shell / Live Logs / Support Bundle)
  const [usbOpen, setUsbOpen] = useState(false);
  const [usbWifiSsid, setUsbWifiSsid] = useState('');
  const [usbWifiPsk, setUsbWifiPsk] = useState('');
  const [usbWifiCountry, setUsbWifiCountry] = useState('IT');
  const [usbNtpServer, setUsbNtpServer] = useState('');
  const [usbDisplayRotation, setUsbDisplayRotation] = useState(0);
  const [usbHostnamePrefix, setUsbHostnamePrefix] = useState('ws-player');
  const [usbTimezone, setUsbTimezone] = useState('Europe/Rome');
  const [usbReadOnly, setUsbReadOnly] = useState(true);
  const [usbBusy, setUsbBusy] = useState(false);
  const [usbResult, setUsbResult] = useState<ApplianceInitResponse | null>(null);

  const [diagOpenDeviceId, setDiagOpenDeviceId] = useState<string | null>(null);
  const [shellCmdDraft, setShellCmdDraft] = useState('uptime');
  const [shellBusy, setShellBusy] = useState(false);
  const [shellSessionByDevice, setShellSessionByDevice] = useState<Record<string, string>>({});
  const [shellHistoryByDevice, setShellHistoryByDevice] = useState<Record<string, string[]>>({});
  const [shellHistoryIdx, setShellHistoryIdx] = useState(-1);
  const [shellResultByDevice, setShellResultByDevice] = useState<Record<string, ShellExecResult>>({});
  const [logsByDevice, setLogsByDevice] = useState<Record<string, DeviceLogEntry[]>>({});
  const [logsBusy, setLogsBusy] = useState(false);
  const [bundleBusy, setBundleBusy] = useState(false);
  const [ptyModeByDevice, setPtyModeByDevice] = useState<Record<string, boolean>>({});
  const [ptySessionByDevice, setPtySessionByDevice] = useState<Record<string, string>>({});
  const [ptyOutputByDevice, setPtyOutputByDevice] = useState<Record<string, string>>({});
  const [ptyInputByDevice, setPtyInputByDevice] = useState<Record<string, string>>({});
  const [ptyBusy, setPtyBusy] = useState(false);

  useEffect(() => {
    const devId = diagOpenDeviceId;
    const sid = devId ? ptySessionByDevice[devId] : '';
    if (!devId || !sid || !ptyModeByDevice[devId] || !api.pollDevicePTY) return;
    let cancelled = false;
    const poll = async () => {
      try {
        const res = await api.pollDevicePTY!(devId, sid);
        if (cancelled) return;
        if (res.output) {
          setPtyOutputByDevice((prev) => ({
            ...prev,
            [devId]: ((prev[devId] || '') + res.output).slice(-32768),
          }));
        }
        if (res.closed) {
          setPtyModeByDevice((prev) => ({ ...prev, [devId]: false }));
        }
      } catch {
        // Ignore transient poll errors while PTY session settles.
      }
    };
    const timer = window.setInterval(() => {
      void poll();
    }, 900);
    return () => {
      cancelled = true;
      window.clearInterval(timer);
    };
  }, [diagOpenDeviceId, ptySessionByDevice, ptyModeByDevice]);

  useEffect(() => {
    if (workspace?.max_pending_devices) {
      setMaxPendingDraft(workspace.max_pending_devices);
    }
  }, [workspace?.max_pending_devices]);

  useEffect(() => {
    const t = setInterval(() => setNowMs(Date.now()), 1000);
    return () => clearInterval(t);
  }, []);

  const windowUntilMs = workspace?.pairing_window_until
    ? Date.parse(workspace.pairing_window_until)
    : 0;
  const remainingSec = Math.max(0, Math.floor((windowUntilMs - nowMs) / 1000));
  const isWindowOpen = remainingSec > 0;

  const pendingDevices = devices.filter((d) => d.pairing_status === 'pending');
  const activeDevices = devices.filter((d) => d.pairing_status !== 'pending');

  const handlePairingWindow = async (minutes: number) => {
    await api.setPairingWindow(minutes);
    await onRefresh();
    onNotify(minutes === 0 ? 'Finestra di abbinamento bloccata' : `Finestra aperta per ${minutes} minuti`);
  };

  const handleApproveSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!approvingDevice) return;
    try {
      await api.approveDevice(approvingDevice.id, {
        ...(approveMethod === 'sas'
          ? { confirmed_sas: confirmSas }
          : { confirmation_code: confirmCode }),
        name: deviceName || approvingDevice.hostname,
        group_id: assignGroupId,
        template_id: assignTemplateId,
        device_mode: assignDeviceMode,
      });
      setApprovingDevice(null);
      setConfirmCode('');
      setConfirmSas('');
      setApproveMethod('code');
      await onRefresh();
      onNotify(t('console.devices.deviceApprovedAndPublicKeyPinned'));
    } catch (err) {
      onNotify(err instanceof Error ? err.message : 'Codice di conferma non valido');
    }
  };

  const handleCreateToken = async () => {
    const res = await api.createEnrollmentToken({
      ...(tokenGroupId ? { target_group_id: tokenGroupId } : {}),
      max_uses: Math.max(1, tokenMaxUses || 1),
      ttl_minutes: Math.max(1, tokenTtlMin || 30),
      require_manual_approval: tokenRequireManual,
    });
    setCreatedToken({ token: res.token, qr_payload: res.qr_payload });
    await onRefresh();
    onNotify(t('console.devices.enrollmentTokenGenerated'));
  };

  const groupNames = new Map(groups.map(group => [group.id, group.name]));
  const templateNames = new Map(templates.map(template => [template.id, template.name]));
  const search = fleetQuery.trim().toLowerCase();
  const filteredDevices = activeDevices.filter(device => {
    const status = device.pairing_status === 'revoked' ? 'revoked' : device.status;
    if (fleetStatus && status !== fleetStatus) return false;
    if (fleetGroup && device.group_id !== fleetGroup) return false;
    return !search || [device.name, device.hostname, device.id, device.location_label, device.os_type,
      groupNames.get(device.group_id || ''), templateNames.get(device.template_id || ''), ...(device.tags || [])]
      .some(value => value?.toLowerCase().includes(search));
  });
  const approvedActiveIds = filteredDevices
    .filter((d) => d.pairing_status === 'approved')
    .map((d) => d.id);

  // Never send a command to a hidden, removed or newly revoked display, even during a live refresh.
  const selected = new Set(selectedDeviceIds);
  const selectedVisible = approvedActiveIds.filter(id => selected.has(id));
  useEffect(() => {
    if (selectedVisible.length !== selectedDeviceIds.length) setSelectedDeviceIds(selectedVisible);
  }, [selectedVisible, selectedDeviceIds.length]);

  const runBulkAction = async (
    action: 'assign_template' | 'assign_group' | 'display_on' | 'display_off' | 'check_ota' | 'reload_manifest' | 'reboot'
  ) => {
    if (selectedVisible.length === 0) return;
    setBulkBusy(true);
    try {
      const res = await api.bulkDevices({
        device_ids: selectedVisible,
        action,
        ...(action === 'assign_template' ? { template_id: bulkTemplateId } : {}),
        ...(action === 'assign_group' ? { group_id: bulkGroupId } : {}),
      });
      await onRefresh();
      const lockedMsg =
        res.skipped_locked.length > 0
          ? ` (${res.skipped_locked.length} bloccati saltati)`
          : '';
      onNotify(`Azione massiva "${action}": ${res.updated.length} display aggiornati${lockedMsg}`);
    } finally {
      setBulkBusy(false);
    }
  };

  const toggleDeviceEvents = async (deviceId: string) => {
    if (deviceEventsOpenId === deviceId) {
      setDeviceEventsOpenId(null);
      return;
    }
    setDeviceEventsOpenId(deviceId);
    setDeviceEventsLoading((prev) => ({ ...prev, [deviceId]: true }));
    try {
      const events = await api.listDeviceEvents(deviceId);
      setDeviceEventsByDevice((prev) => ({ ...prev, [deviceId]: events }));
    } finally {
      setDeviceEventsLoading((prev) => ({ ...prev, [deviceId]: false }));
    }
  };

  const setupControls = (
    <>
      {/* Server ID & Pairing Lock Mode */}
      {workspace && (
        <div className="grid grid-cols-1 xl:grid-cols-3 gap-4">
          <div className="xl:col-span-2 rounded-2xl border border-slate-800 bg-[var(--ws-panel)] p-5 flex flex-col sm:flex-row gap-4 justify-between">
            <div className="space-y-2.5">
              <h3 className="text-sm font-semibold text-white">
                {t('console.devices.automaticPairing')}
              </h3>
              <div className="flex items-center gap-2">
                <span className="font-mono text-lg break-all font-bold text-white">{workspace.server_id}</span>
                <button
                  onClick={() => {
                    navigator.clipboard?.writeText(workspace.server_id);
                    onNotify(t('console.devices.copyServerId'));
                  }}
                  className="rounded-md border border-slate-700 bg-[var(--ws-recessed)] hover:border-slate-600 p-1.5 text-slate-300 transition-colors"
                  title={t('console.overview.copyServerId')}
                >
                  <Copy className="w-4 h-4" />
                </button>
              </div>
              <p className="text-xs text-slate-400 max-w-md leading-relaxed">
                {t('console.devices.enterThisServerIdInThePlayer')}
              </p>

              <div className="pt-2 flex flex-wrap items-center gap-2">
                <span
                  className={`inline-flex items-center gap-1.5 rounded-full px-3 py-1 text-xs font-semibold ws-kpi-num ${
                    isWindowOpen
                      ? 'bg-emerald-500/20 text-emerald-300 border border-emerald-500/40'
                      : 'bg-[var(--ws-recessed)] text-slate-300 border border-slate-700'
                  }`}
                >
                  {isWindowOpen ? <LockOpen className="w-3.5 h-3.5" /> : <Lock className="w-3.5 h-3.5" />}
                  {isWindowOpen
                    ? `Finestra Aperta (${Math.floor(remainingSec / 60)}m ${remainingSec % 60}s)`
                    : t('console.devices.pairingLocked')}
                </span>

                <button
                  onClick={() => handlePairingWindow(15)}
                  className="rounded-lg bg-[#2563eb] hover:bg-[#1d4ed8] px-3 py-1.5 text-xs font-semibold text-white transition-colors"
                >
                  {t('console.devices.openFor15Minutes')}
                </button>
                <button
                  onClick={() => handlePairingWindow(60)}
                  className="rounded-lg border border-slate-700 bg-[var(--ws-recessed)] hover:border-slate-600 px-3 py-1.5 text-xs font-semibold text-slate-200 transition-colors"
                >
                  {t('console.devices.openFor60Minutes')}
                </button>
                {isWindowOpen && (
                  <button
                    onClick={() => handlePairingWindow(0)}
                    className="rounded-lg bg-rose-600/20 hover:bg-rose-600/30 border border-rose-500/40 px-3 py-1.5 text-xs font-semibold text-rose-300 transition-colors"
                  >
                    {t('console.devices.lockNow')}
                  </button>
                )}
              </div>
              <p className="text-[11px] text-slate-400">
                {t('console.devices.openPairingBeforeSendingARequestFrom')}
              </p>

              <div className="pt-2 border-t border-slate-800/80 flex flex-wrap items-center gap-2 text-xs">
                <span className="text-slate-400">{t('console.devices.pendingRequestLimit')}</span>
                <input
                  aria-label={t('console.devices.maximumPendingDevices')}
                  type="number"
                  min={1}
                  max={500}
                  value={maxPendingDraft}
                  onChange={(e) => setMaxPendingDraft(Math.max(1, Number(e.target.value) || 1))}
                  className="w-20 rounded-lg border border-slate-700 bg-slate-900 px-2 py-1 text-white"
                />
                <button
                  type="button"
                  onClick={async () => {
                    await api.updateWorkspace({ max_pending_devices: maxPendingDraft });
                    await onRefresh();
                    onNotify(`Limite coda pending salvato (${maxPendingDraft})`);
                  }}
                  className="rounded-lg border border-slate-700 bg-[var(--ws-recessed)] hover:border-blue-500 px-2.5 py-1 text-xs font-semibold text-slate-200"
                >
                  {t('console.devices.saveLimit')}
                </button>
              </div>
            </div>

            <div className="flex items-center justify-center rounded-xl border border-slate-800 bg-white p-3 self-start shrink-0">
              <QRCodeSVG value={`whysignage://pair?server_id=${workspace.server_id}`} size={108} />
            </div>
          </div>

          <div className="rounded-2xl border border-slate-800 bg-[var(--ws-panel)] p-5 flex flex-col justify-between space-y-3">
            <div className="space-y-2.5">
              <h3 className="text-sm font-semibold text-white">
                {t('console.devices.bulkEnrollment')}
              </h3>
              <p className="text-xs text-slate-400 leading-relaxed">
                {t('console.devices.createASecureQrCodeWithAn')}
              </p>

              <div className="grid grid-cols-3 gap-2 text-[11px]">
                <label className="block col-span-3 sm:col-span-1">
                  <span className="text-slate-400">{t('console.devices.group')}</span>
                  <select
                    aria-label={t('console.devices.enrollmentGroup')}
                    value={tokenGroupId}
                    onChange={(e) => setTokenGroupId(e.target.value)}
                    className="mt-0.5 w-full rounded-lg border border-slate-700 bg-slate-900 px-2 py-1 text-white"
                  >
                    <option value="">{t('console.devices.noGroup')}</option>
                    {groups.map((g) => (
                      <option key={g.id} value={g.id}>
                        {g.name}
                      </option>
                    ))}
                  </select>
                </label>
                <label className="block">
                  <span className="text-slate-400">{t('console.devices.maximumUses')}</span>
                  <input
                    aria-label={t('console.devices.tokenUsageLimit')}
                    type="number"
                    min={1}
                    max={1000}
                    value={tokenMaxUses}
                    onChange={(e) => setTokenMaxUses(Math.max(1, Number(e.target.value) || 1))}
                    className="mt-0.5 w-full rounded-lg border border-slate-700 bg-slate-900 px-2 py-1 text-white"
                  />
                </label>
                <label className="block">
                  <span className="text-slate-400">{t('console.devices.expiresInMinutes')}</span>
                  <input
                    aria-label={t('console.devices.tokenLifetimeInMinutes')}
                    type="number"
                    min={1}
                    max={10080}
                    value={tokenTtlMin}
                    onChange={(e) => setTokenTtlMin(Math.max(1, Number(e.target.value) || 30))}
                    className="mt-0.5 w-full rounded-lg border border-slate-700 bg-slate-900 px-2 py-1 text-white"
                  />
                </label>
              </div>

              <label className="flex items-center gap-2 text-xs text-slate-300 cursor-pointer">
                <input
                  aria-label={t('console.devices.requireManualApproval')}
                  type="checkbox"
                  checked={tokenRequireManual}
                  onChange={(e) => setTokenRequireManual(e.target.checked)}
                  className="accent-sky-500"
                />
                <span>{t('console.devices.requireManualApprovalSas')}</span>
              </label>
            </div>

            {createdToken && (
              <div className="flex items-center gap-3 rounded-xl border border-blue-500/30 bg-[var(--ws-recessed)] p-2.5">
                <div className="bg-white border border-slate-800 p-1.5 rounded">
                  <QRCodeSVG value={createdToken.qr_payload} size={64} />
                </div>
                <div className="min-w-0">
                  <div className="text-[11px] text-blue-300 font-semibold">{t('console.devices.generatedToken')}</div>
                  <div className="font-mono text-xs text-white truncate">{createdToken.token}</div>
                </div>
              </div>
            )}

            <button
              onClick={handleCreateToken}
              className="inline-flex items-center justify-center gap-2 rounded-lg border border-slate-700 hover:border-blue-500 bg-[var(--ws-recessed)] px-3 py-2 text-xs font-semibold text-white transition-colors"
            >
              <QrCode className="w-4 h-4 text-blue-400" />
              {t('console.devices.generateQrCode')}{tokens.length} {t('console.devices.active')}
            </button>

            {tokens.length > 0 && (
              <div className="space-y-1.5 max-h-32 overflow-y-auto pt-1 border-t border-slate-800/80">
                {tokens.map((tk) => {
                  const grpName = groups.find((g) => g.id === tk.target_group_id)?.name;
                  return (
                    <div
                      key={tk.id}
                      className="flex items-center justify-between gap-2 rounded-lg border border-slate-800 bg-[var(--ws-recessed)] px-2.5 py-1.5 text-[11px]"
                    >
                      <div className="min-w-0">
                        <div className="flex items-center gap-1.5 flex-wrap text-slate-200 font-medium">
                          <span>
                            {tk.used_count}/{tk.max_uses} {t('console.devices.uses')}
                          </span>
                          {grpName && (
                            <span className="rounded bg-indigo-500/15 border border-indigo-500/35 px-1.5 py-0.5 text-[10px] text-indigo-300">
                              {grpName}
                            </span>
                          )}
                          <span className="rounded bg-slate-800 px-1.5 py-0.5 text-[10px] text-slate-300">
                            {tk.require_manual_approval ? t('console.devices.manual') : t('console.devices.automatic')}
                          </span>
                        </div>
                        <div className="text-[10px] text-slate-400 font-mono">
                          {t('console.devices.expires')} {tk.expires_at.slice(0, 16).replace('T', ' ')} UTC
                        </div>
                      </div>
                      <button
                        type="button"
                        aria-label={`${t('console.devices.revokeToken')} ${tk.id}`}
                        onClick={async () => {
                          await api.deleteEnrollmentToken(tk.id);
                          await onRefresh();
                          onNotify(t('console.devices.tokenRevoked'));
                        }}
                        className="rounded border border-rose-500/40 bg-rose-500/10 hover:bg-rose-500/20 px-2 py-0.5 text-[10px] font-semibold text-rose-300 shrink-0"
                      >
                        {t('console.devices.revoke')}
                      </button>
                    </div>
                  );
                })}
              </div>
            )}

            <div className="pt-2 border-t border-slate-800/80 space-y-2">
              <button
                type="button"
                onClick={() => setUsbOpen((v) => !v)}
                className="w-full inline-flex items-center justify-center gap-2 rounded-lg border border-emerald-500/40 bg-emerald-500/10 hover:bg-emerald-500/20 px-3 py-1.5 text-xs font-semibold text-emerald-200 transition-colors"
              >
                <HardDrive className="w-3.5 h-3.5 text-emerald-300" />
                {t('console.devices.usbProvisioning')}
              </button>

              {usbOpen && (
                <div className="rounded-lg border border-slate-800 bg-[var(--ws-recessed)] p-3 space-y-2 text-[11px]">
                  <div className="grid grid-cols-1 sm:grid-cols-2 gap-2">
                    <label className="block text-slate-300">
                      {t('console.devices.hostnamePrefix')}
                      <input
                        aria-label={t('console.devices.applianceHostnamePrefix')}
                        type="text"
                        value={usbHostnamePrefix}
                        onChange={(e) => setUsbHostnamePrefix(e.target.value)}
                        className="mt-1 w-full rounded border border-slate-700 bg-slate-950 px-2 py-1 text-white font-mono"
                      />
                    </label>
                    <label className="block text-slate-300">
                      {t('console.devices.timeZone')}
                      <input
                        aria-label={t('console.devices.applianceTimeZone')}
                        type="text"
                        value={usbTimezone}
                        onChange={(e) => setUsbTimezone(e.target.value)}
                        className="mt-1 w-full rounded border border-slate-700 bg-slate-950 px-2 py-1 text-white font-mono"
                      />
                    </label>
                    <label className="block text-slate-300">
                      {t('console.devices.wiFiNetworkOptional')}
                      <input
                        aria-label={t('console.devices.applianceWiFiNetwork')}
                        type="text"
                        value={usbWifiSsid}
                        onChange={(e) => setUsbWifiSsid(e.target.value)}
                        placeholder="Corporate-Signage"
                        className="mt-1 w-full rounded border border-slate-700 bg-slate-950 px-2 py-1 text-white"
                      />
                    </label>
                    <label className="block text-slate-300">
                      {t('console.devices.wiFiPassword')}
                      <input
                        aria-label={t('console.devices.applianceWiFiPassword')}
                        type="password"
                        value={usbWifiPsk}
                        onChange={(e) => setUsbWifiPsk(e.target.value)}
                        placeholder="••••••"
                        className="mt-1 w-full rounded border border-slate-700 bg-slate-950 px-2 py-1 text-white"
                      />
                    </label>
                    <label className="block text-slate-300">
                      {t('console.devices.wiFiCountryCode')}
                      <input
                        aria-label={t('console.devices.applianceWiFiCountryCode')}
                        type="text"
                        value={usbWifiCountry}
                        onChange={(e) => setUsbWifiCountry(e.target.value)}
                        placeholder="IT"
                        className="mt-1 w-full rounded border border-slate-700 bg-slate-950 px-2 py-1 text-white font-mono"
                      />
                    </label>
                    <label className="block text-slate-300">
                      {t('console.devices.ntpServersOptional')}
                      <input
                        aria-label={t('console.devices.applianceNtpServers')}
                        type="text"
                        value={usbNtpServer}
                        onChange={(e) => setUsbNtpServer(e.target.value)}
                        placeholder="pool.ntp.org:123"
                        className="mt-1 w-full rounded border border-slate-700 bg-slate-950 px-2 py-1 text-white font-mono"
                      />
                    </label>
                    <label className="block text-slate-300">
                      {t('console.devices.screenRotation770')}
                      <select
                        aria-label={t('console.devices.applianceScreenRotation')}
                        value={usbDisplayRotation}
                        onChange={(e) => setUsbDisplayRotation(Number(e.target.value))}
                        className="mt-1 w-full rounded border border-slate-700 bg-slate-950 px-2 py-1 text-white"
                      >
                        <option value={0}>0°</option>
                        <option value={90}>90°</option>
                        <option value={180}>180°</option>
                        <option value={270}>270°</option>
                      </select>
                    </label>
                  </div>
                  <label className="flex items-center gap-2 text-slate-300 cursor-pointer">
                    <input
                      type="checkbox"
                      checked={usbReadOnly}
                      onChange={(e) => setUsbReadOnly(e.target.checked)}
                      className="accent-emerald-500"
                    />
                    {t('console.devices.enableReadOnlyRootFilesystemOverlayfs')}
                  </label>
                  <button
                    type="button"
                    disabled={usbBusy}
                    onClick={async () => {
                      if (!api.generateApplianceInit) return;
                      setUsbBusy(true);
                      try {
                        const res = await api.generateApplianceInit({
                          target_group_id: tokenGroupId || undefined,
                          wifi_ssid: usbWifiSsid.trim() || undefined,
                          wifi_psk: usbWifiPsk || undefined,
                          wifi_country: usbWifiCountry.trim() || undefined,
                          ntp_server: usbNtpServer.trim() || undefined,
                          display_rotation: usbDisplayRotation || undefined,
                          hostname_prefix: usbHostnamePrefix.trim() || 'ws-player',
                          timezone: usbTimezone.trim() || 'Europe/Rome',
                          read_only_rootfs: usbReadOnly,
                        });
                        setUsbResult(res);
                        try {
                          const blob = new Blob([JSON.stringify(res.envelope, null, 2)], {
                            type: 'application/json',
                          });
                          const url = URL.createObjectURL(blob);
                          const a = document.createElement('a');
                          a.href = url;
                          a.download = res.filename || 'whysignage-init.json';
                          a.click();
                          URL.revokeObjectURL(url);
                        } catch {
                          // Safe in jsdom tests without Blob URL support.
                        }
                        onNotify(`Bundle USB firmato (${res.filename}) generato`);
                      } catch (err) {
                        onNotify(err instanceof Error ? err.message : 'Generazione USB fallita');
                      } finally {
                        setUsbBusy(false);
                      }
                    }}
                    className="w-full rounded-lg bg-emerald-600 hover:bg-emerald-500 disabled:opacity-50 py-1.5 font-semibold text-white"
                  >
                    {usbBusy ? t('console.devices.generating') : t('console.devices.generateWhysignageInit')}
                  </button>
                  {usbResult && (
                    <div className="rounded border border-emerald-500/35 bg-emerald-950/30 p-2 font-mono text-[10px] text-emerald-200 break-all">
                      {t('console.devices.token')} {usbResult.enrollment_token} {t('console.devices.signature')} {usbResult.envelope.signature_b64.slice(0, 24)}...
                    </div>
                  )}
                </div>
              )}
            </div>
          </div>
        </div>
      )}

      {/* Kiosk Unlock Password Security (All Displays & Groups) */}
      {workspace && (
        <div className="rounded-2xl border border-slate-800 bg-[var(--ws-panel)] p-5 space-y-4">
          <div className="flex flex-col sm:flex-row sm:items-center sm:justify-between gap-2">
            <div>
              <h3 className="text-sm font-semibold text-white">
                {t('console.devices.kioskSecurity')}
              </h3>
              <p className="text-xs text-slate-400 mt-1">
                {t('console.devices.pressEsc10TimesToUnlockThe')}
              </p>
            </div>
            <span
              className={`self-start rounded-full px-3 py-1 text-xs font-semibold ${
                workspace.kiosk_password_set
                  ? 'bg-emerald-500/15 text-emerald-300 border border-emerald-500/35'
                  : 'bg-[var(--ws-recessed)] text-slate-300 border border-slate-700'
              }`}
            >
              {workspace.kiosk_password_set ? t('console.devices.globalPasswordEnabled') : t('console.devices.noGlobalPassword')}
            </span>
          </div>

          <div className="flex flex-wrap items-center gap-2 rounded-xl border border-slate-800 bg-[var(--ws-recessed)] p-3.5">
            <span className="text-xs font-semibold text-slate-200 min-w-[140px]">
              {t('console.devices.allScreens')}
            </span>
            <input
              aria-label={t('console.devices.globalKioskPassword')}
              type="password"
              value={workspaceKioskPassword}
              onChange={(e) => setWorkspaceKioskPassword(e.target.value)}
              placeholder={t('console.devices.newPasswordAtLeast4Characters')}
              className="flex-1 min-w-[200px] rounded-lg border border-slate-700 bg-slate-900 px-2.5 py-1.5 text-xs text-white"
            />
            <button
              type="button"
              onClick={async () => {
                if (workspaceKioskPassword.length < 4) {
                  onNotify(t('console.devices.enterAtLeast4Characters'));
                  return;
                }
                await api.updateWorkspace({ kiosk_unlock_password: workspaceKioskPassword });
                setWorkspaceKioskPassword('');
                await onRefresh();
                onNotify(t('console.devices.globalKioskPasswordSaved'));
              }}
              className="rounded-lg bg-[#2563eb] hover:bg-[#1d4ed8] px-3 py-1.5 text-xs font-semibold text-white transition-colors"
            >
              {t('console.devices.applyToAll')}
            </button>
            {workspace.kiosk_password_set && (
              <button
                type="button"
                onClick={async () => {
                  await api.updateWorkspace({ kiosk_unlock_password: '' });
                  setWorkspaceKioskPassword('');
                  await onRefresh();
                  onNotify(t('console.devices.globalPasswordRemoved'));
                }}
                className="rounded-lg border border-rose-500/40 bg-rose-500/10 hover:bg-rose-500/20 px-3 py-1.5 text-xs font-semibold text-rose-300 transition-colors"
              >
                {t('console.devices.removeGlobalPassword')}
              </button>
            )}
          </div>

          <div className="space-y-2.5">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <span className="text-xs font-semibold text-slate-300">
                {t('console.devices.displayGroups')}{groups.length})
              </span>
              <div className="flex items-center gap-2">
                <input
                  aria-label={t('console.devices.newGroupName')}
                  type="text"
                  value={newGroupName}
                  onChange={(e) => setNewGroupName(e.target.value)}
                  placeholder={t('console.devices.groupNameEGLobby')}
                  className="rounded-lg border border-slate-700 bg-slate-900 px-2.5 py-1.5 text-xs text-white"
                />
                <button
                  type="button"
                  onClick={async () => {
                    const clean = newGroupName.trim();
                    if (!clean) {
                      onNotify(t('console.devices.enterAGroupName'));
                      return;
                    }
                    await api.createGroup({ name: clean, description: '' });
                    setNewGroupName('');
                    await onRefresh();
                    onNotify(`Gruppo "${clean}" creato`);
                  }}
                  className="rounded-lg border border-slate-700 bg-[var(--ws-recessed)] hover:border-blue-500 px-3 py-1.5 text-xs font-semibold text-slate-200 transition-colors"
                >
                  {t('console.devices.createGroup')}
                </button>
              </div>
            </div>

            {groups.length > 0 && (
              <div className="space-y-2">
                {groups.map((g) => {
                  const memberCount = activeDevices.filter((d) => d.group_id === g.id).length;
                  const draft = groupPasswordDrafts[g.id] ?? '';
                  return (
                    <div
                      key={g.id}
                      className="flex flex-wrap items-center gap-2 rounded-xl border border-slate-800 bg-[var(--ws-recessed)] p-3 text-xs"
                    >
                      <span className="font-semibold text-white min-w-[120px]">{g.name}</span>
                      <span className="rounded bg-slate-800 px-2 py-0.5 text-[11px] text-slate-300 ws-kpi-num">
                        {memberCount} {t('console.devices.screens')}
                      </span>
                      <span
                        className={`rounded-full px-2.5 py-0.5 text-[11px] font-semibold ${
                          g.kiosk_password_set
                            ? 'bg-emerald-500/15 text-emerald-300 border border-emerald-500/35'
                            : 'bg-slate-800 text-slate-400 border border-slate-700'
                        }`}
                      >
                        {g.kiosk_password_set ? t('console.devices.groupPasswordEnabled') : t('console.devices.useGlobalSettings')}
                      </span>
                      <select
                        aria-label={`${t('console.devices.groupApprovalPolicy')} ${g.name}`}
                        value={g.approval_policy || 'none'}
                        onChange={async (e) => {
                          const policy = e.target.value as 'none' | 'single' | 'quorum' | 'unanimous';
                          const reqVotes =
                            policy === 'quorum' || policy === 'unanimous'
                              ? Math.max(2, g.required_approvals ?? 2)
                              : 1;
                          await api.updateGroup(g.id, {
                            approval_policy: policy,
                            required_approvals: reqVotes,
                          });
                          await onRefresh();
                          onNotify(`Policy approvazione gruppo ${g.name}: ${policy}`);
                        }}
                        className="rounded-lg border border-slate-700 bg-slate-900 px-2 py-1.5 text-slate-200"
                      >
                        <option value="none">{t('console.devices.noApprovalRequired')}</option>
                        <option value="single">{t('console.devices.oneApproval')}</option>
                        <option value="quorum">{t('console.devices.multipleReviewers')}</option>
                        <option value="unanimous">{t('console.devices.unanimousApproval')}</option>
                      </select>
                      {(g.approval_policy === 'quorum' || g.approval_policy === 'unanimous') && (
                        <input
                          aria-label={`${t('console.devices.requiredVotes')} ${g.name}`}
                          type="number"
                          min={2}
                          max={10}
                          value={g.required_approvals ?? 2}
                          onChange={async (e) => {
                            const votes = Math.max(2, Math.min(10, Number(e.target.value) || 2));
                            await api.updateGroup(g.id, {
                              approval_policy: g.approval_policy,
                              required_approvals: votes,
                            });
                            await onRefresh();
                          }}
                          className="w-16 rounded-lg border border-slate-700 bg-slate-900 px-2 py-1.5 text-slate-200 ws-kpi-num"
                        />
                      )}
                      <input
                        aria-label={`${t('console.devices.groupKioskPassword')} ${g.name}`}
                        type="password"
                        value={draft}
                        onChange={(e) =>
                          setGroupPasswordDrafts((prev) => ({ ...prev, [g.id]: e.target.value }))
                        }
                        placeholder={t('console.devices.groupPasswordAtLeast4Characters')}
                        className="flex-1 min-w-[170px] rounded-lg border border-slate-700 bg-slate-900 px-2.5 py-1.5 text-white"
                      />
                      <button
                        type="button"
                        onClick={async () => {
                          if (draft.length < 4) {
                            onNotify(t('console.devices.enterAtLeast4Characters1027'));
                            return;
                          }
                          await api.updateGroup(g.id, { kiosk_unlock_password: draft });
                          setGroupPasswordDrafts((prev) => ({ ...prev, [g.id]: '' }));
                          await onRefresh();
                          onNotify(`Password Kiosk salvata per il gruppo ${g.name}`);
                        }}
                        className="rounded-lg bg-sky-600 hover:bg-sky-500 px-2.5 py-1.5 font-semibold text-white transition-colors"
                      >
                        {t('console.devices.savePassword')}
                      </button>
                      {g.kiosk_password_set && (
                        <button
                          type="button"
                          onClick={async () => {
                            await api.updateGroup(g.id, { kiosk_unlock_password: '' });
                            setGroupPasswordDrafts((prev) => ({ ...prev, [g.id]: '' }));
                            await onRefresh();
                            onNotify(`Password Kiosk rimossa dal gruppo ${g.name}`);
                          }}
                          className="rounded-lg border border-rose-500/40 bg-rose-500/10 hover:bg-rose-500/20 px-2.5 py-1.5 font-semibold text-rose-300 transition-colors"
                        >
                          {t('console.devices.removePassword')}
                        </button>
                      )}
                      <ConfirmAction
                        aria-label={`${t('console.devices.deleteGroup')} ${g.name}`}
                        action={t('ops.delete')} targetName={g.name}
                        onConfirm={async () => {
                          await api.deleteGroup(g.id);
                          await onRefresh();
                          onNotify(`Gruppo ${g.name} eliminato`);
                        }}
                        className="rounded-lg bg-slate-800 hover:bg-rose-600/30 p-1.5 text-slate-400 hover:text-rose-300"
                      >
                        <Trash2 className="w-3.5 h-3.5" />
                      </ConfirmAction>
                    </div>
                  );
                })}
              </div>
            )}
          </div>
        </div>
      )}
    </>
  );

  return (
    <div className="space-y-4 [&_select]:max-w-full">
      {workspace && (
        <details className="group/setup" open={activeDevices.length === 0 && pendingDevices.length === 0}>
          <summary className="ws-panel flex cursor-pointer list-none flex-wrap items-center gap-2 rounded-xl border px-4 py-3 text-sm font-semibold text-slate-200 hover:border-blue-500/60">
            <MonitorCog className="size-4 text-blue-400" />
            <span className="min-w-0 flex-1">{t('console.pair')}</span>
            {isWindowOpen && <span className="text-xs text-emerald-300">{remainingSec}s</span>}
            <ChevronDown className="size-4 transition-transform group-open/setup:rotate-180" />
          </summary>
          <div className="mt-3 space-y-3">
            {setupControls}
          </div>
        </details>
      )}

      {/* Pending Quarantine Queue */}
      {pendingDevices.length > 0 && (
        <div className="rounded-xl border border-amber-500/30 bg-[var(--ws-panel)] p-4">
          <h3 className="text-sm font-semibold text-white mb-3">
            {t('console.devices.devicesAwaitingApproval')}{pendingDevices.length})
          </h3>
          <div className="space-y-3">
            {pendingDevices.map((d) => (
              <div
                key={d.id}
                className="flex flex-col sm:flex-row sm:items-center sm:justify-between gap-3 rounded-xl border border-amber-500/30 bg-amber-500/5 p-3.5"
              >
                <div>
                  <div className="font-semibold text-white text-sm">
                    {d.hostname || d.id}{' '}
                    <span className="ml-2 rounded bg-slate-800 px-2 py-0.5 text-[11px] text-slate-300">
                      {d.os_type} {d.resolution}
                    </span>
                  </div>
                  <div className="text-xs text-slate-400 mt-1 font-mono break-all">
                    SAS: <span className="text-amber-300 font-bold">{d.sas}</span> • Key:{' '}
                    {d.pub_ed25519.slice(0, 16)}...
                  </div>
                </div>

                <div className="flex items-center gap-2">
                  <button
                    type="button"
                    onClick={() => {
                      setApprovingDevice(d);
                      setDeviceName(d.hostname || 'Nuovo Schermo');
                      setAssignDeviceMode(d.device_mode || 'signage');
                      setApproveMethod('code');
                      setConfirmCode('');
                      setConfirmSas('');
                    }}
                    className="inline-flex items-center gap-1.5 rounded-lg bg-emerald-600 hover:bg-emerald-500 px-3.5 py-2 text-xs font-semibold text-white"
                  >
                    <ShieldCheck className="w-4 h-4" />
                    {t('console.devices.approveAndAssign')}
                  </button>
                  <ConfirmAction
                    aria-label={`${t('console.devices.deleteDevice')} ${d.name || d.id}`}
                    action={t('ops.delete')} targetName={d.name || d.hostname || d.id}
                    onConfirm={async () => {
                      await api.deleteDevice(d.id);
                      await onRefresh();
                    }}
                    className="rounded-lg bg-slate-800 hover:bg-rose-600/30 p-2 text-slate-400 hover:text-rose-300"
                  >
                    <Trash2 className="w-4 h-4" />
                  </ConfirmAction>
                </div>
              </div>
            ))}
          </div>
        </div>
      )}

      {/* Active & Revoked Fleet */}
      <div className="ws-panel rounded-xl border p-3 sm:p-4">
        {activeDevices.length > 0 && (
          <div className="mb-3 flex flex-col gap-2 sm:flex-row">
            <SearchField label={t('console.displaySearch')} value={fleetQuery} onChange={setFleetQuery} />
            <div className="flex min-w-0 flex-wrap gap-2">
              <select aria-label={t('console.status')} value={fleetStatus} onChange={event => setFleetStatus(event.target.value)}
                className="min-w-0 flex-1 rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-3 py-2 text-sm sm:flex-none">
                <option value="">{t('console.status')}</option>
                <option value="online">{t('console.devices.online')}</option>
                <option value="offline">{t('console.devices.offline')}</option>
                <option value="tamper_alert">{t('console.devices.tamperAlert')}</option>
                <option value="revoked">{t('agents.statusRevoked')}</option>
              </select>
              <select aria-label={t('console.groups')} value={fleetGroup} onChange={event => setFleetGroup(event.target.value)}
                className="min-w-0 flex-1 rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-3 py-2 text-sm sm:w-44 sm:flex-none">
                <option value="">{t('console.groups')}</option>
                {groups.map(group => <option key={group.id} value={group.id}>{group.name}</option>)}
              </select>
            </div>
          </div>
        )}
        <div className="flex flex-wrap items-center justify-between gap-2 mb-3">
          <FilterSummary count={filteredDevices.length} total={activeDevices.length}
            onReset={fleetQuery || fleetStatus || fleetGroup ? () => {
              setFleetQuery('');
              setFleetStatus('');
              setFleetGroup('');
            } : undefined} />
          {approvedActiveIds.length > 0 && (
            <button
              type="button"
              onClick={() => {
                if (selectedVisible.length === approvedActiveIds.length) {
                  setSelectedDeviceIds([]);
                } else {
                  setSelectedDeviceIds(approvedActiveIds);
                }
              }}
              className="rounded-lg border border-slate-700 bg-[var(--ws-recessed)] hover:border-sky-500 px-2.5 py-1 text-xs font-semibold text-slate-200"
            >
              {selectedVisible.length === approvedActiveIds.length
                ? t('console.devices.clearSelection')
                : t('console.devices.selectAll')}
            </button>
          )}
        </div>

        {selectedVisible.length > 0 && (
          <div className="mb-4 rounded-xl border border-sky-500/40 bg-sky-500/10 p-3 flex flex-wrap items-center gap-2 text-xs">
            <span className="font-semibold text-sky-300">
              {selectedVisible.length} {t('console.devices.selected')}
            </span>
            <select
              aria-label={t('console.devices.layoutForSelectedScreens')}
              value={bulkTemplateId}
              onChange={(e) => setBulkTemplateId(e.target.value)}
              className="rounded-lg border border-slate-700 bg-slate-900 px-2 py-1 text-white"
            >
              <option value="">{t('console.devices.chooseLayout')}</option>
              {templates.map((t) => (
                <option key={t.id} value={t.id}>
                  {t.name}
                </option>
              ))}
            </select>
            <button
              type="button"
              disabled={bulkBusy || !bulkTemplateId}
              onClick={() => void runBulkAction('assign_template')}
              className="rounded-lg bg-indigo-600 hover:bg-indigo-500 disabled:opacity-50 px-2.5 py-1 font-semibold text-white"
            >
              {t('console.devices.assignLayout')}
            </button>

            <select
              aria-label={t('console.devices.groupForSelectedScreens')}
              value={bulkGroupId}
              onChange={(e) => setBulkGroupId(e.target.value)}
              className="rounded-lg border border-slate-700 bg-slate-900 px-2 py-1 text-white"
            >
              <option value="">{t('console.devices.chooseGroup')}</option>
              {groups.map((g) => (
                <option key={g.id} value={g.id}>
                  {g.name}
                </option>
              ))}
            </select>
            <button
              type="button"
              disabled={bulkBusy || !bulkGroupId}
              onClick={() => void runBulkAction('assign_group')}
              className="rounded-lg bg-sky-600 hover:bg-sky-500 disabled:opacity-50 px-2.5 py-1 font-semibold text-white"
            >
              {t('console.devices.assignGroup')}
            </button>

            <button
              type="button"
              disabled={bulkBusy}
              onClick={() => void runBulkAction('display_on')}
              className="rounded-lg border border-emerald-500/40 bg-emerald-500/15 px-2.5 py-1 font-semibold text-emerald-300"
            >
              {t('console.devices.turnScreensOn')}
            </button>
            <button
              type="button"
              disabled={bulkBusy}
              onClick={() => void runBulkAction('display_off')}
              className="rounded-lg border border-amber-500/40 bg-amber-500/15 px-2.5 py-1 font-semibold text-amber-300"
            >
              {t('console.devices.turnScreensOff')}
            </button>
            {canManageOTA && (
              <button
                type="button"
                disabled={bulkBusy}
                onClick={() => void runBulkAction('check_ota')}
                className="rounded-lg border border-cyan-500/40 bg-cyan-500/15 px-2.5 py-1 font-semibold text-cyan-300"
              >
                Bulk OTA
              </button>
            )}
            <button
              type="button"
              disabled={bulkBusy}
              onClick={() => void runBulkAction('reload_manifest')}
              className="inline-flex items-center gap-1 rounded-lg border border-sky-500/40 bg-sky-500/15 px-2.5 py-1 font-semibold text-sky-200"
            >
              <RotateCw className="w-3 h-3" />
              {t('console.devices.reloadPlayers')}
            </button>
            <ConfirmAction
              disabled={bulkBusy}
              action={t('console.reboot')}
              targetName={filteredDevices.filter(d => d.pairing_status === 'approved' && selected.has(d.id))
                .map(d => d.name || d.id).join(', ')}
              onConfirm={() => runBulkAction('reboot')}
              className="inline-flex items-center gap-1 rounded-lg border border-rose-500/40 bg-rose-500/15 px-2.5 py-1 font-semibold text-rose-300"
            >
              <RotateCw className="w-3 h-3" />
              {t('console.devices.restartPlayers')}
            </ConfirmAction>
          </div>
        )}

        {activeDevices.length > 0 && (
          <details className="mb-3 space-y-2 text-xs">
            <summary className="w-fit cursor-pointer font-semibold text-blue-300">{t('console.devices.publishByTag')}</summary>
            <div className="flex flex-wrap items-center gap-2">
              <input
                aria-label={t('console.devices.tagExpression')}
                type="text"
                value={tagPublishExpr}
                onChange={(e) => {
                  setTagPublishExpr(e.target.value);
                  setTagPublishPreview(null);
                }}
                placeholder="es. location:milano && !zone:magazzino"
                className="flex-1 min-w-[200px] rounded-lg border border-slate-700 bg-slate-900 px-2.5 py-1.5 text-white font-mono"
              />
              <select
                aria-label={t('console.devices.layoutToPublish')}
                value={tagPublishTemplateId}
                onChange={(e) => setTagPublishTemplateId(e.target.value)}
                className="rounded-lg border border-slate-700 bg-slate-900 px-2 py-1.5 text-white"
              >
                <option value="">{t('console.devices.chooseLayout1318')}</option>
                {templates.map((t) => (
                  <option key={t.id} value={t.id}>
                    {t.name}
                  </option>
                ))}
              </select>
              <button
                type="button"
                onClick={async () => {
                  try {
                    const res = await api.previewTagExpr(tagPublishExpr, 'devices');
                    setTagPublishPreview({ count: res.matched_count });
                  } catch (err) {
                    setTagPublishPreview({
                      error: err instanceof Error ? err.message : 'Espressione non valida',
                    });
                  }
                }}
                className="rounded-lg border border-slate-700 bg-slate-800 hover:bg-slate-700 px-2.5 py-1.5 font-semibold text-white"
              >
                {t('console.devices.previewMatches')}
              </button>
              <button
                type="button"
                disabled={!tagPublishTemplateId || !tagPublishExpr.trim()}
                onClick={async () => {
                  try {
                    await api.publish({
                      template_id: tagPublishTemplateId,
                      device_ids: [],
                      target_tag_expr: tagPublishExpr.trim(),
                    });
                    await onRefresh();
                    onNotify(t('console.devices.layoutPublishedToMatchingScreens'));
                  } catch (err) {
                    onNotify(err instanceof Error ? err.message : 'Pubblicazione fallita');
                  }
                }}
                className="rounded-lg bg-indigo-600 hover:bg-indigo-500 disabled:opacity-50 px-3 py-1.5 font-semibold text-white"
              >
                {t('console.devices.publishToMatchedScreens')}
              </button>
            </div>
            {tagPublishPreview?.error && (
              <div className="text-[11px] text-rose-300">{tagPublishPreview.error}</div>
            )}
            {typeof tagPublishPreview?.count === 'number' && !tagPublishPreview.error && (
              <div className="text-[11px] text-emerald-300">
                {tagPublishPreview.count} {t('console.devices.matchingScreens')}
              </div>
            )}
          </details>
        )}

        {activeDevices.length === 0 ? (
          <p className="text-xs text-slate-400">{t('console.devices.noMatchingDevices')}</p>
        ) : (
          <div className="space-y-3">
            {filteredDevices.map((d) => {
              const badgeColor =
                d.pairing_status === 'revoked'
                  ? 'bg-slate-800 text-slate-300 border border-slate-700'
                  : d.status === 'tamper_alert'
                  ? 'bg-rose-500/20 text-rose-300 border border-rose-500/40'
                  : d.status === 'online'
                  ? 'bg-emerald-500/15 text-emerald-300 border border-emerald-500/35'
                  : 'bg-amber-500/15 text-amber-300 border border-amber-500/35';
              const telemetry = parseTelemetryMetrics(d.telemetry_json);
              const audioTelemetry = extractDeviceAudioTelemetry(d.telemetry_json);
              const isSelected = selected.has(d.id);
              return (
                <div key={d.id} data-testid={`device-row-block-${d.id}`} className="space-y-2">
                  <div
                    className="flex flex-col gap-3 rounded-xl border border-slate-800 bg-[var(--ws-recessed)] p-3 [overflow-wrap:anywhere] has-[input:checked]:border-blue-500/70"
                  >
                    <div className="flex items-start gap-2.5">
                      {d.pairing_status === 'approved' && (
                        <input
                          aria-label={`${t('console.devices.select')} ${d.name || d.id}`}
                          type="checkbox"
                          checked={isSelected}
                          onChange={(e) => {
                            if (e.target.checked) {
                              setSelectedDeviceIds((prev) =>
                                prev.includes(d.id) ? prev : [...prev, d.id]
                              );
                            } else {
                              setSelectedDeviceIds((prev) => prev.filter((x) => x !== d.id));
                            }
                          }}
                          className="mt-0.5 size-4 shrink-0 accent-blue-600"
                        />
                      )}
                      <div>
                        <div className="flex items-center gap-2 flex-wrap">
                          <span className="font-semibold text-white text-sm">{d.name || d.hostname || d.id}</span>
                          <span className={`rounded-full px-2.5 py-0.5 text-[11px] font-semibold ${badgeColor}`}>
                            {d.pairing_status === 'revoked' ? t('console.devices.revoked') : d.status.toUpperCase()}
                          </span>
                          {d.device_mode === 'audio_only' && (
                            <span
                              title={t('console.devices.audioPlayer')}
                              className="inline-flex items-center gap-1 rounded-full bg-indigo-500/20 border border-indigo-500/40 px-2 py-0.5 text-[10px] font-semibold text-indigo-200"
                            >
                              <Headphones className="w-3 h-3" /> Audio Point
                            </span>
                          )}
                          {d.device_mode === 'hybrid' && (
                            <span className="inline-flex items-center gap-1 rounded-full bg-sky-500/15 border border-sky-500/35 px-2 py-0.5 text-[10px] font-semibold text-sky-300">
                              <Radio className="w-3 h-3" /> {t('console.devices.hybridAudio')}
                            </span>
                          )}
                          {d.crypto_profile === 'hybrid-ed25519-mldsa65-v2' && (
                            <span
                              title="Firmata PQC Ibrido Ed25519 + ML-DSA-65 (FIPS 204)"
                              className="inline-flex items-center gap-1 rounded-full bg-emerald-500/15 border border-emerald-500/35 px-2 py-0.5 text-[10px] font-mono font-semibold text-emerald-300"
                            >
                              <ShieldCheck className="w-3 h-3" /> PQC v2
                            </span>
                          )}
                          {d.device_capabilities?.platform && (
                            <span
                              data-testid={`platform-badge-${d.id}`}
                              className="inline-flex items-center gap-1 rounded-full bg-slate-800 border border-slate-600/60 px-2 py-0.5 text-[10px] font-mono text-slate-200"
                            >
                              {d.device_capabilities.platform === 'tizen'
                                ? 'Samsung Tizen'
                                : d.device_capabilities.platform === 'webos'
                                  ? 'LG webOS'
                                  : d.device_capabilities.platform === 'web_browser'
                                    ? 'Web PWA'
                                    : d.device_capabilities.platform === 'android_tv'
                                      ? 'Android TV'
                                      : d.device_capabilities.platform === 'fire_tv'
                                        ? 'Fire TV'
                                        : d.device_capabilities.platform}
                            </span>
                          )}
                          {d.device_capabilities?.capabilities.auto_boot_supported === false && (
                            <span
                              title={t('console.devices.automaticStartupUnavailableConfigureTheUrlLauncher')}
                              className="inline-flex items-center gap-1 rounded-full bg-slate-800/80 border border-amber-500/30 px-2 py-0.5 text-[10px] text-amber-200"
                            >
                              {t('console.devices.manualStartup')}
                            </span>
                          )}
                          {d.assignment_locked && (
                            <span className="inline-flex items-center gap-1 rounded-full bg-amber-500/15 border border-amber-500/35 px-2 py-0.5 text-[10px] font-semibold text-amber-300">
                              <Lock className="w-3 h-3" /> {t('console.devices.locked')}
                            </span>
                          )}
                          {(() => {
                            const tzBadge = formatDeviceTimezoneBadge(d.telemetry_json);
                            return tzBadge ? (
                              <span className="rounded-full border border-sky-500/35 bg-sky-500/10 px-2 py-0.5 text-[10px] font-mono text-sky-300">
                                {tzBadge}
                              </span>
                            ) : null;
                          })()}
                          {telemetry && telemetry.warnings.length > 0 && (
                            <span
                              title={telemetry.warnings.join(' · ')}
                              className="inline-flex items-center gap-1 rounded-full bg-amber-500/20 border border-amber-500/45 px-2 py-0.5 text-[10px] font-semibold text-amber-300"
                            >
                              <AlertTriangle className="w-3 h-3" />
                              {telemetry.warnings[0]}
                            </span>
                          )}
                        </div>
                        <div className="text-xs text-slate-400 mt-1 ws-kpi-num">
                          {d.os_type} • {d.resolution} • {extractCityFromLocation(d.location_label, d.lat, d.lng, t('console.common.location'))} • ID: <span className="font-mono text-slate-300">{d.id}</span>
                        </div>
                        {d.tags && d.tags.length > 0 && (
                          <div className="flex flex-wrap items-center gap-1 mt-1.5">
                            {d.tags.map((tg) => (
                              <span
                                key={tg}
                                className="rounded-full border border-indigo-500/40 bg-indigo-500/15 px-2 py-0.5 text-[10px] font-mono text-indigo-200"
                              >
                                #{tg}
                              </span>
                            ))}
                          </div>
                        )}
                        {telemetry && (
                          <div className="flex flex-wrap items-center gap-2 mt-1 text-[10px] font-mono text-slate-300">
                            <span className="inline-flex items-center gap-1">
                              <Activity className="w-3 h-3 text-sky-400" />
                              {typeof telemetry.cpuPercent === 'number' && `CPU ${Math.round(telemetry.cpuPercent)}%`}
                              {typeof telemetry.memoryFreeMb === 'number' && ` · RAM lib ${Math.round(telemetry.memoryFreeMb)}MB`}
                              {typeof telemetry.diskFreeMb === 'number' && ` · Disco lib ${Math.round(telemetry.diskFreeMb)}MB`}
                              {typeof telemetry.ntpOffsetMs === 'number' && ` · NTP ${Math.round(telemetry.ntpOffsetMs)}ms`}
                            </span>
                          </div>
                        )}
                        {audioTelemetry && (
                          <div className="flex flex-wrap items-center gap-2 mt-1 text-[10px] font-mono text-indigo-300">
                            <span className="inline-flex items-center gap-1">
                              {audioTelemetry.muted ? (
                                <VolumeX className="w-3 h-3 text-rose-400" />
                              ) : (
                                <Volume2 className="w-3 h-3 text-emerald-400" />
                              )}
                              {audioTelemetry.status || 'idle'}
                              {audioTelemetry.current_track_title
                                ? ` · ${audioTelemetry.current_track_title}`
                                : ''}
                            </span>
                          </div>
                        )}
                      </div>
                    </div>

                    <div className="flex flex-wrap items-center gap-2 [&_select]:max-w-full">
                      <select
                        aria-label={`${t('console.devices.mode')} ${d.name || d.id}`}
                        value={d.device_mode || 'signage'}
                        disabled={d.pairing_status === 'revoked'}
                        onChange={async (e) => {
                          await api.patchDevice(d.id, {
                            device_mode: e.target.value as DeviceMode,
                          });
                          await onRefresh();
                          onNotify(t('console.devices.deviceModeUpdated'));
                        }}
                        className="rounded-lg border border-slate-700 bg-slate-900 px-2 py-1.5 text-xs text-white"
                      >
                        <option value="signage">Signage</option>
                        <option value="hybrid">{t('console.devices.hybridRadio')}</option>
                        <option value="audio_only">Audio Point</option>
                      </select>
                      <select
                        aria-label={`${t('console.devices.groupFor')} ${d.name || d.id}`}
                        value={d.group_id || ''}
                        disabled={d.pairing_status === 'revoked'}
                        onChange={async (e) => {
                          await api.patchDevice(d.id, { group_id: e.target.value });
                          await onRefresh();
                          onNotify(t('console.devices.displayGroupUpdated'));
                        }}
                        className="rounded-lg border border-slate-700 bg-slate-900 px-2.5 py-1.5 text-xs text-white"
                      >
                        <option value="">{t('console.devices.noGroup1561')}</option>
                        {groups.map((g) => (
                          <option key={g.id} value={g.id}>
                            {g.name}
                          </option>
                        ))}
                      </select>

                      <select
                        aria-label={`${t('console.devices.layout')} ${d.name || d.id}`}
                        value={d.template_id || ''}
                        disabled={d.pairing_status === 'revoked' || Boolean(d.assignment_locked)}
                        onChange={async (e) => {
                          const templateId = e.target.value;
                          setPendingTemplateAssign({ device: d, templateId });
                          setCompatibilityWarnings([]);
                          if (!templateId) return;
                          setCheckingCompatibility(true);
                          try {
                            const res = await api.checkDeviceCompatibility({
                              template_id: templateId,
                              device_ids: [d.id],
                            });
                            setCompatibilityWarnings(res?.warnings ?? []);
                          } catch {
                            setCompatibilityWarnings([]);
                          } finally {
                            setCheckingCompatibility(false);
                          }
                        }}
                        className="rounded-lg border border-slate-700 bg-slate-900 px-2.5 py-1.5 text-xs text-white disabled:opacity-50"
                      >
                        <option value="">{t('console.devices.noLayout')}</option>
                        {templates.map((t) => (
                          <option key={t.id} value={t.id}>
                            {t.name}
                          </option>
                        ))}
                      </select>

                      {d.pairing_status !== 'revoked' && (
                        <button
                          type="button"
                          aria-label={`${t('console.devices.lockAssignment')} ${d.name || d.id}`}
                          aria-pressed={Boolean(d.assignment_locked)}
                          title={
                            d.assignment_locked
                              ? t('console.devices.unlockLayoutAssignment')
                              : t('console.devices.lockLayoutAssignment')
                          }
                          onClick={async () => {
                            await api.patchDevice(d.id, { assignment_locked: !d.assignment_locked });
                            await onRefresh();
                            onNotify(
                              d.assignment_locked
                                ? `Assegnazione sbloccata su ${d.name || d.id}`
                                : `Assegnazione bloccata con lucchetto su ${d.name || d.id}`
                            );
                          }}
                          className={`inline-flex items-center gap-1 rounded-lg border px-2 py-1.5 text-xs font-semibold ${
                            d.assignment_locked
                              ? 'border-amber-500/50 bg-amber-500/15 text-amber-300'
                              : 'border-slate-700 bg-slate-900 text-slate-300 hover:border-amber-500/40'
                          }`}
                        >
                          {d.assignment_locked ? (
                            <Lock className="w-3.5 h-3.5" />
                          ) : (
                            <LockOpen className="w-3.5 h-3.5" />
                          )}
                        </button>
                      )}

                    {d.pairing_status !== 'revoked' && (
                      <>
                        {canPreview && (
                          <button
                            onClick={async () => {
                              await api.requestScreenshot(d.id);
                              const shot = await api.getScreenshot(d.id).catch(() => null);
                              if (shot) {
                                setPreviewsByDevice((prev) => ({ ...prev, [d.id]: shot }));
                              }
                              onNotify(`Anteprima richiesta per ${d.name || d.id}`);
                            }}
                            className="inline-flex items-center gap-1 rounded-lg border border-indigo-500/30 bg-indigo-500/10 hover:bg-indigo-500/20 px-2.5 py-1.5 text-xs font-semibold text-indigo-300"
                          >
                            <Camera className="w-3.5 h-3.5" />
                            {t('console.devices.refreshPreview')}
                          </button>
                        )}
                        {canStream && (
                          <button
                            onClick={() =>
                              setStreamingDevice({ id: d.id, name: d.name || d.hostname || d.id })
                            }
                            className="inline-flex items-center gap-1 rounded-lg border border-emerald-500/30 bg-emerald-500/10 hover:bg-emerald-500/20 px-2.5 py-1.5 text-xs font-semibold text-emerald-300"
                          >
                            <Radio className="w-3.5 h-3.5" />
                            {t('console.devices.liveStream')}
                          </button>
                        )}
                        <details className="group/actions open:w-full">
                          <summary className="flex w-fit cursor-pointer list-none items-center gap-1 rounded-lg border border-slate-700 bg-slate-900 px-3 py-1.5 text-xs font-semibold text-slate-200 hover:border-blue-500">
                            {t('console.actions')}<ChevronDown className="size-3.5 group-open/actions:rotate-180" />
                          </summary>
                          <div className="mt-2 flex flex-wrap items-center gap-2">
                            <button
                              onClick={async () => {
                                if (editingCfgDeviceId === d.id) {
                                  setEditingCfgDeviceId(null);
                                  return;
                                }
                                const [loaded, pwr, loadedOutputs] = await Promise.all([
                                  api.getDeviceConfig(d.id).catch(() => ({
                                    device_id: d.id,
                                    rotation_degrees: 0 as const,
                                    master_volume: 100,
                                    bandwidth_kbps: 0,
                                    screenshot_interval_sec: 300,
                                    fullscreen: false,
                                    always_on_top: false,
                                    kiosk_mode: false,
                                    force_template_resolution: false,
                                    display_fit: 'contain' as const,
                                    letterbox_color: '#000000',
                                  })),
                                  api.getDevicePowerSchedule(d.id).catch(() => ({
                                    on_hhmm: '08:00',
                                    off_hhmm: '20:00',
                                    days: [1, 2, 3, 4, 5],
                                    time_mode: 'local' as ScheduleTimeMode,
                                    default_input: 'HDMI1',
                                    enabled: false,
                                  })),
                                  api.listDeviceOutputs
                                    ? api.listDeviceOutputs(d.id).catch(() => [] as DisplayOutput[])
                                    : Promise.resolve([] as DisplayOutput[]),
                                ]);
                                setOutputsByDevice((prev) => ({ ...prev, [d.id]: loadedOutputs }));
                                setTagsDraft((d.tags || []).join(', '));
                                setOutPortDraft('HDMI-2');
                                setOutNameDraft('');
                                setOutTplDraft(d.template_id || '');
                                setOutResDraft('1920x1080');
                                setOutOrientDraft('landscape');
                                setOutXDraft(1920);
                                setOutYDraft(0);
                                setCfgDraft(loaded);
                                setPowerDraft({
                                  on_hhmm: pwr.on_hhmm || '08:00',
                                  off_hhmm: pwr.off_hhmm || '20:00',
                                  days: Array.isArray(pwr.days) && pwr.days.length > 0 ? pwr.days : [1, 2, 3, 4, 5],
                                  time_mode: pwr.time_mode === 'utc' ? 'utc' : 'local',
                                  default_input: pwr.default_input || 'HDMI1',
                                  enabled: Boolean(pwr.enabled),
                                });
                                setDeviceKioskPasswordDraft('');
                                setClearDeviceKioskPassword(false);
                                setOtaChannelDraft(
                                  d.ota_channel === 'beta' || d.ota_channel === 'canary'
                                    ? d.ota_channel
                                    : 'stable'
                                );
                                setEditingCfgDeviceId(d.id);
                              }}
                              className="inline-flex items-center gap-1 rounded-lg border border-sky-500/30 bg-sky-500/10 hover:bg-sky-500/20 px-2.5 py-1.5 text-xs font-semibold text-sky-300"
                            >
                              <SlidersHorizontal className="w-3.5 h-3.5" />
                              {t('console.devices.remoteSettings')}
                            </button>
                            <button
                              disabled={d.device_capabilities?.capabilities.hdmi_cec === false}
                              title={
                                d.device_capabilities?.capabilities.hdmi_cec === false
                                  ? t('console.devices.hdmiCecUnavailableOnThisDevice')
                                  : t('console.devices.turnOnTheRemoteScreen')
                              }
                              onClick={async () => {
                                const res = await api.sendDeviceCommand(d.id, 'display_on');
                                onNotify(res?.message || 'Comando HDMI-CEC Schermo ON inviato');
                              }}
                              className="inline-flex items-center gap-1 rounded-lg border border-emerald-500/30 bg-emerald-500/10 hover:bg-emerald-500/20 disabled:opacity-40 disabled:cursor-not-allowed px-2 py-1.5 text-xs font-semibold text-emerald-300"
                            >
                              {t('console.devices.screenOn')}
                            </button>
                            <button
                              disabled={d.device_capabilities?.capabilities.hdmi_cec === false}
                              title={
                                d.device_capabilities?.capabilities.hdmi_cec === false
                                  ? t('console.devices.hdmiCecUnavailableOnThisDevice')
                                  : t('console.devices.turnOffTheRemoteScreenOrEnter')
                              }
                              onClick={async () => {
                                const res = await api.sendDeviceCommand(d.id, 'display_off');
                                onNotify(res?.message || 'Comando HDMI-CEC Schermo OFF inviato');
                              }}
                              className="inline-flex items-center gap-1 rounded-lg border border-amber-500/30 bg-amber-500/10 hover:bg-amber-500/20 disabled:opacity-40 disabled:cursor-not-allowed px-2 py-1.5 text-xs font-semibold text-amber-300"
                            >
                              {t('console.devices.screenOff')}
                            </button>
                            {canManageOTA && (
                              <button
                                title={t('console.devices.checkForSignedPlayerUpdates')}
                                onClick={async () => {
                                  const res = await api.sendDeviceCommand(d.id, 'check_ota');
                                  onNotify(res?.message || 'Controllo aggiornamento OTA inviato al dispositivo');
                                }}
                                className="inline-flex items-center gap-1 rounded-lg border border-cyan-500/30 bg-cyan-500/10 hover:bg-cyan-500/20 px-2 py-1.5 text-xs font-semibold text-cyan-300"
                              >
                                {t('console.devices.checkForUpdates')}
                              </button>
                            )}
                            <ConfirmAction
                              aria-label={`${t('console.devices.restart')} ${d.name || d.id}`}
                              title={t('console.devices.restartTheRemotePlayer')}
                              action={t('console.reboot')} targetName={d.name || d.hostname || d.id}
                              onConfirm={async () => {
                                const res = await api.sendDeviceCommand(d.id, 'reboot');
                                onNotify(res?.message || `Comando riavvio inviato a ${d.name || d.id}`);
                              }}
                              className="inline-flex items-center gap-1 rounded-lg border border-rose-500/30 bg-rose-500/10 hover:bg-rose-500/20 px-2 py-1.5 text-xs font-semibold text-rose-300"
                            >
                              <RotateCw className="w-3.5 h-3.5" />
                              {t('console.devices.restart')}
                            </ConfirmAction>
                            <button
                              type="button"
                              aria-label={`${t('console.devices.eventLog')} ${d.name || d.id}`}
                              onClick={() => void toggleDeviceEvents(d.id)}
                              className="inline-flex items-center gap-1 rounded-lg border border-slate-700 bg-slate-900 hover:border-indigo-500 px-2 py-1.5 text-xs font-semibold text-slate-200"
                            >
                              <History className="w-3.5 h-3.5 text-indigo-300" />
                              {t('console.devices.events')}
                            </button>
                            {canShell && (
                              <button
                                type="button"
                                aria-label={`${t('console.devices.terminalAndLogs')} ${d.name || d.id}`}
                                onClick={() => {
                                  const prevId = diagOpenDeviceId;
                                  const opening = prevId !== d.id;
                                  if (prevId && prevId !== d.id) {
                                    const prevSid = ptySessionByDevice[prevId];
                                    if (prevSid && api.closeDevicePTY) {
                                      void api.closeDevicePTY(prevId, prevSid).catch(() => {});
                                      setPtyModeByDevice((prev) => ({ ...prev, [prevId]: false }));
                                    }
                                    if (api.getDeviceLogs) {
                                      void api.getDeviceLogs(prevId, { subscribe: false }).catch(() => {});
                                    }
                                  }
                                  setDiagOpenDeviceId(opening ? d.id : null);
                                  if (api.getDeviceLogs) {
                                    void api
                                      .getDeviceLogs(d.id, { subscribe: opening, tail: 100 })
                                      .then((res) => {
                                        if (opening) {
                                          setLogsByDevice((prev) => ({
                                            ...prev,
                                            [d.id]: res.entries || [],
                                          }));
                                        }
                                      })
                                      .catch(() => {});
                                  }
                                }}
                                className="inline-flex items-center gap-1 rounded-lg border border-cyan-500/35 bg-cyan-500/10 hover:bg-cyan-500/20 px-2 py-1.5 text-xs font-semibold text-cyan-200"
                              >
                                <Terminal className="w-3.5 h-3.5 text-cyan-300" />
                                {t('console.devices.terminalAndLogs1831')}
                              </button>
                            )}
                            <ConfirmAction
                              action={t('console.revoke')} targetName={d.name || d.hostname || d.id}
                              onConfirm={async () => {
                                await api.revokeDevice(d.id);
                                await onRefresh();
                                onNotify(t('console.devices.deviceAccessRevoked'));
                              }}
                              className="inline-flex items-center gap-1 rounded-lg border border-rose-500/30 bg-rose-500/10 hover:bg-rose-500/20 px-2.5 py-1.5 text-xs font-semibold text-rose-300"
                            >
                              <UserX className="w-3.5 h-3.5" />
                              {t('console.devices.revoke')}
                            </ConfirmAction>
                          </div>
                        </details>
                      </>
                    )}
                  </div>
                  </div>
                  {editingCfgDeviceId === d.id && (
                    <div
                      data-testid={`device-remote-config-${d.id}`}
                      className="rounded-2xl border border-sky-500/35 bg-[var(--ws-panel)] p-4 space-y-3 text-xs shadow-lg"
                    >
                      <div className="flex items-center justify-between gap-2 pb-2 border-b border-slate-800">
                        <div className="font-semibold text-white flex items-center gap-2">
                          <SlidersHorizontal className="w-4 h-4 text-sky-400" />
                          {t('console.devices.remoteSettings1860')} {d.name || d.hostname || d.id}
                        </div>
                        <button
                          type="button"
                          aria-label={`${t('console.devices.closeSettings')} ${d.name || d.id}`}
                          onClick={() => setEditingCfgDeviceId(null)}
                          className="rounded-lg p-1 text-slate-400 hover:bg-slate-800 hover:text-white"
                        >
                          <X className="w-4 h-4" />
                        </button>
                      </div>
                      <div className="grid grid-cols-1 sm:grid-cols-4 gap-3 items-end">
                        <label className="block">
                          <span className="text-slate-400">{t('console.devices.screenRotation')}</span>
                          <select
                            aria-label={t('console.devices.screenRotation')}
                            value={cfgDraft.rotation_degrees}
                            onChange={(e) =>
                              setCfgDraft({
                                ...cfgDraft,
                                rotation_degrees: Number(e.target.value) as DeviceConfig['rotation_degrees'],
                              })
                            }
                            className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-900 px-2.5 py-1.5 text-white"
                          >
                            <option value={0}>0°</option>
                            <option value={90}>90°</option>
                            <option value={180}>180°</option>
                            <option value={270}>270°</option>
                          </select>
                        </label>
                        <label className="block">
                          <span className="text-slate-400">{t('console.devices.masterVolume')}</span>
                          <input
                            aria-label={t('console.devices.masterVolume1894')}
                            type="number"
                            min={0}
                            max={100}
                            value={cfgDraft.master_volume}
                            onChange={(e) => setCfgDraft({ ...cfgDraft, master_volume: Number(e.target.value) })}
                            className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-900 px-2.5 py-1.5 text-white"
                          />
                        </label>
                        <label className="block">
                          <span className="text-slate-400">{t('console.devices.bandwidthLimitKbps')}</span>
                          <input
                            aria-label={t('console.devices.bandwidthLimit')}
                            type="number"
                            min={0}
                            value={cfgDraft.bandwidth_kbps}
                            onChange={(e) => setCfgDraft({ ...cfgDraft, bandwidth_kbps: Number(e.target.value) })}
                            className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-900 px-2.5 py-1.5 text-white"
                          />
                        </label>
                        <label className="block">
                          <span className="text-slate-400">{t('console.devices.previewInterval')}</span>
                          <select
                            aria-label={t('console.devices.previewInterval')}
                            value={cfgDraft.screenshot_interval_sec ?? 300}
                            onChange={(e) =>
                              setCfgDraft({
                                ...cfgDraft,
                                screenshot_interval_sec: Number(e.target.value),
                              })
                            }
                            className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-900 px-2.5 py-1.5 text-white"
                          >
                            <option value={0}>{t('console.devices.onDemand')}</option>
                            <option value={60}>{t('console.devices.everyMinute')}</option>
                            <option value={300}>{t('console.devices.every5MinutesDefault')}</option>
                            <option value={900}>{t('console.devices.every15Minutes')}</option>
                            <option value={3600}>{t('console.devices.everyHour')}</option>
                          </select>
                        </label>
                        <label className="block">
                          <span className="text-slate-400">{t('console.devices.targetResolution')}</span>
                          <input
                            aria-label={t('console.devices.targetResolution')}
                            placeholder="1920x1080"
                            value={cfgDraft.resolution ?? ''}
                            onChange={(e) => setCfgDraft({ ...cfgDraft, resolution: e.target.value })}
                            className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-900 px-2.5 py-1.5 text-white font-mono"
                          />
                        </label>
                        <label className="block">
                          <span className="text-slate-400">{t('console.devices.customNtpServer')}</span>
                          <input
                            aria-label={t('console.devices.ntpServer')}
                            placeholder="pool.ntp.org"
                            value={cfgDraft.ntp_server ?? ''}
                            onChange={(e) => setCfgDraft({ ...cfgDraft, ntp_server: e.target.value })}
                            className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-900 px-2.5 py-1.5 text-white font-mono"
                          />
                        </label>
                        <label className="block">
                          <span className="text-slate-400">{t('console.devices.updateChannel')}</span>
                          <select
                            aria-label={t('console.devices.updateChannel')}
                            value={otaChannelDraft}
                            onChange={(e) =>
                              setOtaChannelDraft(e.target.value as 'stable' | 'beta' | 'canary')
                            }
                            className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-900 px-2.5 py-1.5 text-white"
                          >
                            <option value="stable">{t('console.devices.stable')}</option>
                            <option value="beta">Beta</option>
                            <option value="canary">Canary</option>
                          </select>
                        </label>
                        <label className="block">
                          <span className="text-slate-400">{t('console.devices.lanCacheProxyUrl')}</span>
                          <input
                            aria-label={t('console.devices.lanCacheProxyUrl')}
                            placeholder="http://192.168.1.10:8095"
                            value={cfgDraft.edge_cache_url ?? ''}
                            onChange={(e) =>
                              setCfgDraft({ ...cfgDraft, edge_cache_url: e.target.value })
                            }
                            className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-900 px-2.5 py-1.5 text-white font-mono"
                          />
                        </label>
                        <label className="block">
                          <span className="text-slate-400">{t('console.devices.lanCacheToken')}</span>
                          <input
                            aria-label={t('console.devices.lanCacheToken')}
                            type="password"
                            placeholder={t('console.devices.localBearerTokenOptional')}
                            value={cfgDraft.edge_cache_token ?? ''}
                            onChange={(e) =>
                              setCfgDraft({ ...cfgDraft, edge_cache_token: e.target.value })
                            }
                            className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-900 px-2.5 py-1.5 text-white font-mono"
                          />
                        </label>
                      </div>

                      <div className="pt-3 border-t border-slate-800 space-y-2">
                        <div className="text-[11px] font-semibold uppercase tracking-wider text-sky-400">
                          {t('console.devices.kioskAndWindowSettings')}
                        </div>
                        <div className="grid grid-cols-1 sm:grid-cols-3 gap-3">
                          <label className="flex items-center gap-2 rounded-lg border border-slate-800 bg-slate-900/70 px-3 py-2 text-slate-200 cursor-pointer">
                            <input
                              aria-label={t('console.devices.fullScreen')}
                              type="checkbox"
                              checked={Boolean(cfgDraft.fullscreen || cfgDraft.kiosk_mode)}
                              onChange={(e) => {
                                const checked = e.target.checked;
                                setCfgDraft({
                                  ...cfgDraft,
                                  fullscreen: checked,
                                  ...(checked ? {} : { kiosk_mode: false }),
                                });
                              }}
                            />
                            <span>{t('console.devices.fullScreen2015')}</span>
                          </label>
                          <label className="flex items-center gap-2 rounded-lg border border-slate-800 bg-slate-900/70 px-3 py-2 text-slate-200 cursor-pointer">
                            <input
                              aria-label={t('console.devices.alwaysOnTop')}
                              type="checkbox"
                              checked={Boolean(cfgDraft.always_on_top || cfgDraft.kiosk_mode)}
                              onChange={(e) => {
                                const checked = e.target.checked;
                                setCfgDraft({
                                  ...cfgDraft,
                                  always_on_top: checked,
                                  ...(checked ? {} : { kiosk_mode: false }),
                                });
                              }}
                            />
                            <span>{t('console.devices.alwaysOnTop')}</span>
                          </label>
                          <label className="flex items-center gap-2 rounded-lg border border-amber-500/30 bg-amber-500/5 px-3 py-2 text-amber-200 cursor-pointer">
                            <input
                              aria-label={t('console.devices.kioskMode')}
                              type="checkbox"
                              checked={Boolean(cfgDraft.kiosk_mode)}
                              onChange={(e) => {
                                const checked = e.target.checked;
                                setCfgDraft({
                                  ...cfgDraft,
                                  kiosk_mode: checked,
                                  ...(checked ? { fullscreen: true, always_on_top: true } : {}),
                                });
                              }}
                            />
                            <span>{t('console.devices.lockWindowInKioskMode')}</span>
                          </label>
                        </div>
                        <p className="text-[11px] text-slate-400">
                          {t('console.devices.kioskModeKeepsThePlayerOnTop')} <strong className="text-slate-200">{t('console.devices.esc10TimesWithin10Seconds')}</strong> {t('console.devices.toUnlockWithTheConfiguredPasswordOr')} <strong className="text-slate-200">{t('console.devices.k10TimesWithin10Seconds')}</strong> {t('console.devices.toResumeKioskModeWithoutAPassword')}
                        </p>

                        <div className="pt-2 flex flex-wrap items-center gap-2 rounded-lg border border-slate-800 bg-slate-900/50 p-2.5">
                          <span className="text-slate-300 font-semibold">{t('console.devices.screenPassword')}</span>
                          <span
                            className={`rounded-full px-2 py-0.5 text-[11px] font-semibold ${
                              cfgDraft.kiosk_password_set && !clearDeviceKioskPassword
                                ? 'bg-emerald-500/15 text-emerald-300 border border-emerald-500/35'
                                : 'bg-slate-800 text-slate-400 border border-slate-700'
                            }`}
                          >
                            {cfgDraft.kiosk_password_set && !clearDeviceKioskPassword
                              ? t('console.devices.screenPasswordEnabled')
                              : t('console.devices.useGroupOrGlobalSettings')}
                          </span>
                          <input
                            aria-label={t('console.devices.unlockPassword')}
                            type="password"
                            value={deviceKioskPasswordDraft}
                            onChange={(e) => {
                              setDeviceKioskPasswordDraft(e.target.value);
                              if (e.target.value.length > 0) {
                                setClearDeviceKioskPassword(false);
                              }
                            }}
                            placeholder={t('console.devices.newPasswordAtLeast4Characters2077')}
                            className="flex-1 min-w-[200px] rounded-lg border border-slate-700 bg-slate-900 px-2.5 py-1.5 text-white"
                          />
                          {cfgDraft.kiosk_password_set && (
                            <label className="flex items-center gap-1.5 text-rose-300 cursor-pointer">
                              <input
                                aria-label={t('console.devices.removeScreenPassword')}
                                type="checkbox"
                                checked={clearDeviceKioskPassword}
                                onChange={(e) => {
                                  setClearDeviceKioskPassword(e.target.checked);
                                  if (e.target.checked) {
                                    setDeviceKioskPasswordDraft('');
                                  }
                                }}
                              />
                              <span>{t('console.devices.removeScreenPassword')}</span>
                            </label>
                          )}
                        </div>

                        <div className="pt-3 border-t border-slate-800 space-y-2.5">
                          <div className="text-[11px] font-semibold text-sky-400">
                            {t('console.devices.resolutionAndAspectRatio')}
                          </div>
                          <div className="grid grid-cols-1 sm:grid-cols-3 gap-3 items-end">
                            <label className="flex items-center gap-2 rounded-lg border border-slate-800 bg-slate-900/70 px-3 py-2 text-slate-200 cursor-pointer">
                              <input
                                aria-label={t('console.devices.forceLayoutResolution')}
                                type="checkbox"
                                checked={Boolean(cfgDraft.force_template_resolution)}
                                onChange={(e) =>
                                  setCfgDraft({
                                    ...cfgDraft,
                                    force_template_resolution: e.target.checked,
                                  })
                                }
                              />
                              <span>{t('console.devices.screenLayoutResolution')}</span>
                            </label>

                            <label className="block">
                              <span className="text-slate-400">{t('console.devices.contentScaling')}</span>
                              <select
                                aria-label={t('console.devices.screenContentScaling')}
                                value={cfgDraft.display_fit || 'contain'}
                                onChange={(e) =>
                                  setCfgDraft({
                                    ...cfgDraft,
                                    display_fit: e.target.value as DeviceConfig['display_fit'],
                                  })
                                }
                                className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-900 px-2.5 py-1.5 text-white"
                              >
                                <option value="contain">{t('console.devices.preserveProportions')}</option>
                                <option value="cover">{t('console.devices.fillAndCrop')}</option>
                                <option value="fill">{t('console.devices.stretchToFill')}</option>
                              </select>
                            </label>

                            <div className="flex items-end gap-2">
                              <label className="block flex-1">
                                <span className="text-slate-400">{t('console.devices.background')}</span>
                                <select
                                  aria-label={t('console.devices.background')}
                                  value={cfgDraft.letterbox_color === 'transparent' ? 'transparent' : 'solid'}
                                  onChange={(e) =>
                                    setCfgDraft({
                                      ...cfgDraft,
                                      letterbox_color:
                                        e.target.value === 'transparent'
                                          ? 'transparent'
                                          : cfgDraft.letterbox_color && cfgDraft.letterbox_color !== 'transparent'
                                            ? cfgDraft.letterbox_color
                                            : '#000000',
                                    })
                                  }
                                  className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-900 px-2.5 py-1.5 text-white"
                                >
                                  <option value="solid">{t('console.devices.solidColor')}</option>
                                  <option value="transparent">{t('console.devices.transparent')}</option>
                                </select>
                              </label>
                              {cfgDraft.letterbox_color !== 'transparent' && (
                                <label className="block">
                                  <span className="text-slate-400">{t('console.devices.color')}</span>
                                  <input
                                    aria-label={t('console.devices.backgroundColor')}
                                    type="color"
                                    value={cfgDraft.letterbox_color || '#000000'}
                                    onChange={(e) =>
                                      setCfgDraft({
                                        ...cfgDraft,
                                        letterbox_color: e.target.value,
                                      })
                                    }
                                    className="mt-1 block h-8 w-11 rounded border border-slate-700 bg-slate-900"
                                  />
                                </label>
                              )}
                            </div>
                          </div>
                        </div>
                        <div className="pt-2 border-t border-slate-800 space-y-2">
                          <div className="text-[11px] font-semibold text-rose-300">
                            {t('console.devices.emergencyArrow')}
                          </div>
                          <div className="flex flex-wrap items-center gap-4">
                            <div
                              role="group"
                              aria-label={t('console.devices.arrowDirection')}
                              className="grid grid-cols-3 gap-1.5 w-32"
                            >
                              {EMERGENCY_ARROW_OPTIONS.map((opt) => {
                                const currentDir = cfgDraft.emergency_arrow_direction ?? '';
                                const active = currentDir === opt.dir;
                                return (
                                  <button
                                    key={opt.dir || 'none'}
                                    type="button"
                                    aria-label={`${t('console.devices.emergencyArrow2197')} ${opt.label}`}
                                    aria-pressed={active}
                                    title={opt.label}
                                    onClick={() =>
                                      setCfgDraft({
                                        ...cfgDraft,
                                        emergency_arrow_direction: opt.dir,
                                      })
                                    }
                                    className={`h-9 w-9 flex items-center justify-center rounded-lg border transition-colors ${
                                      active
                                        ? opt.dir === ''
                                          ? 'border-slate-500 bg-slate-700 text-white'
                                          : 'border-rose-500/70 bg-rose-500/20 text-rose-200'
                                        : 'border-slate-700 bg-slate-900 text-slate-400 hover:text-white'
                                    }`}
                                  >
                                    {opt.renderIcon()}
                                  </button>
                                );
                              })}
                            </div>
                            <p className="flex-1 min-w-[200px] text-[11px] text-slate-400">
                              {t('console.devices.duringAnEmergencyThisScreenShowsThe')} <strong className="text-slate-200">{t('console.devices.none2220')}</strong>{t('console.devices.onlyTheTextAppears')}
                            </p>
                          </div>
                        </div>

                        <div className="pt-1 flex flex-wrap items-center justify-between gap-2">
                          <span className="text-[11px] text-slate-500">
                            {t('console.devices.locateAutomaticallyOnceIfAccuracyIsWithin')}
                          </span>
                          <button
                            type="button"
                            onClick={async () => {
                              const res = await api.sendDeviceCommand(d.id, 'locate_device');
                              onNotify(res?.message || 'Richiesta geolocalizzazione inviata al display');
                            }}
                            className="rounded-lg border border-sky-500/40 bg-sky-500/10 hover:bg-sky-500/20 px-2.5 py-1.5 text-xs font-semibold text-sky-300 transition-colors"
                          >
                            {t('console.devices.useSystemLocation')}
                          </button>
                        </div>
                      </div>

                      <div className="pt-2 border-t border-slate-800 space-y-2.5">
                        <p className="text-[11px] text-slate-400">
                          {t('console.devices.thePlayerKeepsRunningUnsupportedScreensSwitch')}
                        </p>
                        <div className="grid grid-cols-1 sm:grid-cols-5 gap-3 items-end">
                          <label className="block">
                            <span className="text-slate-400">{t('console.devices.powerSchedule')}</span>
                            <select
                              aria-label={t('console.devices.scheduleTimeZone')}
                              value={powerDraft.time_mode === 'utc' ? 'utc' : 'local'}
                              onChange={(e) =>
                                setPowerDraft({
                                  ...powerDraft,
                                  time_mode: e.target.value as ScheduleTimeMode,
                                })
                              }
                              className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-900 px-2.5 py-1.5 text-white"
                            >
                              <option value="local">{t('console.devices.screenTime')}</option>
                              <option value="utc">{t('console.devices.universalTimeUtc')}</option>
                            </select>
                          </label>
                          <label className="block">
                            <span className="text-slate-400">
                              {t('console.devices.powerOn')}{powerDraft.time_mode === 'utc' ? 'UTC' : t('console.devices.local')})
                            </span>
                            <input
                              aria-label={t('console.devices.turnScreenOn')}
                              type="time"
                              value={powerDraft.on_hhmm}
                              onChange={(e) => setPowerDraft({ ...powerDraft, on_hhmm: e.target.value })}
                              className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-900 px-2.5 py-1.5 text-white"
                            />
                          </label>
                          <label className="block">
                            <span className="text-slate-400">
                              {t('console.devices.powerOff')}{powerDraft.time_mode === 'utc' ? 'UTC' : t('console.devices.local')})
                            </span>
                            <input
                              aria-label={t('console.devices.turnScreenOff')}
                              type="time"
                              value={powerDraft.off_hhmm}
                              onChange={(e) => setPowerDraft({ ...powerDraft, off_hhmm: e.target.value })}
                              className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-900 px-2.5 py-1.5 text-white"
                            />
                          </label>
                          <label className="block">
                            <span className="text-slate-400">{t('console.devices.hdmiCecInput')}</span>
                            <input
                              aria-label={t('console.devices.hdmiCecInput')}
                              value={powerDraft.default_input || 'HDMI1'}
                              onChange={(e) => setPowerDraft({ ...powerDraft, default_input: e.target.value })}
                              className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-900 px-2.5 py-1.5 text-white font-mono"
                            />
                          </label>
                          <label className="flex items-center gap-2 text-slate-300 pb-1.5">
                            <input
                              type="checkbox"
                              checked={powerDraft.enabled}
                              onChange={(e) => setPowerDraft({ ...powerDraft, enabled: e.target.checked })}
                              className="accent-sky-400"
                            />
                            {t('console.devices.enableSchedule')}
                          </label>
                        </div>
                        <div className="flex flex-wrap items-center justify-between gap-2 pt-1">
                          <div className="flex flex-wrap items-center gap-1">
                            <span className="text-[11px] text-slate-400 mr-1">{t('console.devices.activeDays')}</span>
                            {POWER_WEEKDAYS.map((wd) => {
                              const active = (powerDraft.days || []).includes(wd.val);
                              return (
                                <button
                                  key={wd.val}
                                  type="button"
                                  aria-label={`${t('console.devices.scheduledDay')} ${wd.label}`}
                                  onClick={() => {
                                    const cur = powerDraft.days || [];
                                    const next = active
                                      ? cur.filter((x) => x !== wd.val)
                                      : [...cur, wd.val];
                                    setPowerDraft({ ...powerDraft, days: next });
                                  }}
                                  className={`rounded px-2 py-0.5 text-[10px] font-semibold border ${
                                    active
                                      ? 'bg-sky-600 text-white border-sky-500'
                                      : 'bg-slate-900 text-slate-300 border-slate-700'
                                  }`}
                                >
                                  {wd.label}
                                </button>
                              );
                            })}
                          </div>
                          <button
                            type="button"
                            onClick={async () => {
                              if (!clearDeviceKioskPassword && deviceKioskPasswordDraft.length > 0 && deviceKioskPasswordDraft.length < 4) {
                                onNotify(t('console.devices.enterAtLeast4Characters2339'));
                                return;
                              }
                              await api.updateDeviceConfig(d.id, {
                                rotation_degrees: cfgDraft.rotation_degrees,
                                master_volume: cfgDraft.master_volume,
                                bandwidth_kbps: cfgDraft.bandwidth_kbps,
                                ...(typeof cfgDraft.screenshot_interval_sec === 'number'
                                  ? { screenshot_interval_sec: cfgDraft.screenshot_interval_sec }
                                  : {}),
                                ...(cfgDraft.resolution !== undefined ? { resolution: cfgDraft.resolution } : {}),
                                ...(cfgDraft.ntp_server ? { ntp_server: cfgDraft.ntp_server } : {}),
                                ...(cfgDraft.edge_cache_url !== undefined
                                  ? { edge_cache_url: cfgDraft.edge_cache_url }
                                  : {}),
                                ...(cfgDraft.edge_cache_token !== undefined
                                  ? { edge_cache_token: cfgDraft.edge_cache_token }
                                  : {}),
                                ...(typeof cfgDraft.fullscreen === 'boolean' ? { fullscreen: cfgDraft.fullscreen } : {}),
                                ...(typeof cfgDraft.always_on_top === 'boolean' ? { always_on_top: cfgDraft.always_on_top } : {}),
                                ...(typeof cfgDraft.kiosk_mode === 'boolean' ? { kiosk_mode: cfgDraft.kiosk_mode } : {}),
                                ...(typeof cfgDraft.force_template_resolution === 'boolean'
                                  ? { force_template_resolution: cfgDraft.force_template_resolution }
                                  : {}),
                                ...(cfgDraft.display_fit ? { display_fit: cfgDraft.display_fit } : {}),
                                ...(cfgDraft.letterbox_color ? { letterbox_color: cfgDraft.letterbox_color } : {}),
                                ...(cfgDraft.emergency_arrow_direction !== undefined
                                  ? { emergency_arrow_direction: cfgDraft.emergency_arrow_direction }
                                  : {}),
                                ...(clearDeviceKioskPassword
                                  ? { kiosk_unlock_password: '' }
                                  : deviceKioskPasswordDraft.length > 0
                                    ? { kiosk_unlock_password: deviceKioskPasswordDraft }
                                    : {}),
                              });
                              const parsedTags = tagsDraft
                                .split(',')
                                .map((t) => t.trim())
                                .filter(Boolean);
                              const prevTagsJoined = (d.tags || [])
                                .map((t) => t.trim())
                                .filter(Boolean)
                                .join(',');
                              if (parsedTags.join(',') !== prevTagsJoined) {
                                await api.patchDevice(d.id, { tags: parsedTags });
                              }
                              if ((d.ota_channel || 'stable') !== otaChannelDraft) {
                                await api.updateDeviceLocation(d.id, { ota_channel: otaChannelDraft });
                              }
                              await api.updateDevicePowerSchedule(d.id, powerDraft);
                              setDeviceKioskPasswordDraft('');
                              setClearDeviceKioskPassword(false);
                              setEditingCfgDeviceId(null);
                              await onRefresh();
                              onNotify(t('console.devices.settingsAndPowerScheduleSaved'));
                            }}
                              className="rounded-lg bg-sky-600 hover:bg-sky-500 px-3 py-2 font-semibold text-white"
                          >
                            {t('console.devices.saveSettings')}
                          </button>
                        </div>

                        {/* v2.22 Device Tags & Multi-Output Display Routing */}
                        <div className="pt-3 border-t border-slate-800 space-y-3 text-xs">
                          <label className="block">
                            <span className="text-slate-300 font-semibold">
                              {t('console.devices.screenTags')}
                            </span>
                            <input
                              aria-label={`${t('console.devices.deviceTags')} ${d.name || d.id}`}
                              type="text"
                              value={tagsDraft}
                              onChange={(e) => setTagsDraft(e.target.value)}
                              placeholder="es. location:milano, floor:1, promo"
                              className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-900 px-2.5 py-1.5 text-white font-mono"
                            />
                          </label>

                          <div className="rounded-lg border border-slate-800 bg-slate-900/70 p-3 space-y-2.5">
                            <div className="font-semibold text-white">
                              {t('console.devices.displayOutputsHdmiDisplayport')}
                            </div>
                            {(outputsByDevice[d.id] || []).length === 0 ? (
                              <div className="text-slate-400">
                                {t('console.devices.noSecondaryOutputsConfiguredTheScreenUses')}
                              </div>
                            ) : (
                              <div className="space-y-1.5">
                                {(outputsByDevice[d.id] || []).map((out) => {
                                  const outTpl = templates.find((t) => t.id === out.template_id);
                                  return (
                                    <div
                                      key={out.id}
                                      className="flex flex-wrap items-center justify-between gap-2 rounded border border-slate-800 bg-slate-950 px-2.5 py-1.5"
                                    >
                                      <div className="flex flex-wrap items-center gap-2">
                                        <span className="font-mono font-semibold text-sky-300">
                                          {out.output_port}
                                        </span>
                                        {out.name && <span className="text-white">{out.name}</span>}
                                        <span className="text-slate-400">
                                          {out.playlist_id
                                            ? `Playlist: ${playlists.find((p) => p.id === out.playlist_id)?.name || out.playlist_id}`
                                            : `Template: ${outTpl?.name || out.template_id || 'Principale'}`}
                                        </span>
                                        <span className="text-slate-500 font-mono">
                                          {out.resolution || 'auto'} • {out.orientation} ({out.x_offset},{out.y_offset})
                                        </span>
                                        {typeof out.connected === 'boolean' && (
                                          <span
                                            className={`rounded px-1.5 py-0.5 text-[10px] font-semibold ${
                                              out.connected
                                                ? 'bg-emerald-500/15 border border-emerald-500/40 text-emerald-300'
                                                : 'bg-slate-800 border border-slate-700 text-slate-400'
                                            }`}
                                          >
                                            {out.connected ? t('console.devices.connected') : t('console.devices.disconnected')}
                                          </span>
                                        )}
                                        {(out.detected_resolution || out.refresh_hz) && (
                                          <span className="text-[10px] font-mono text-cyan-300">
                                            {out.detected_resolution || ''}
                                            {out.refresh_hz ? `@${out.refresh_hz}Hz` : ''}
                                          </span>
                                        )}
                                        {out.last_seen_at && (
                                          <span className="text-[10px] font-mono text-slate-500">
                                            {t('console.devices.lastSeen')} {out.last_seen_at}
                                          </span>
                                        )}
                                        {out.mode === 'extended_videowall' && (
                                          <span className="rounded bg-indigo-500/20 border border-indigo-500/40 px-1.5 py-0.5 text-[10px] font-semibold text-indigo-200">
                                            {t('console.devices.extendedVideoWall')}
                                          </span>
                                        )}
                                      </div>
                                      <div className="flex items-center gap-1.5">
                                        <button
                                          type="button"
                                          aria-label={`${t('console.devices.editOutput')} ${out.output_port}`}
                                          onClick={() => {
                                            setEditingOutputId(out.id);
                                            setOutPortDraft(out.output_port);
                                            setOutNameDraft(out.name || '');
                                            setOutTplDraft(out.template_id || '');
                                            setOutPlaylistDraft(out.playlist_id || '');
                                            setOutResDraft(out.resolution || '1920x1080');
                                            setOutOrientDraft(out.orientation || 'landscape');
                                            setOutXDraft(out.x_offset || 0);
                                            setOutYDraft(out.y_offset || 0);
                                            setOutModeDraft(out.mode || 'independent');
                                            setOutBezelTopMm(out.bezel_config?.top_mm ?? 0);
                                            setOutBezelRightMm(out.bezel_config?.right_mm ?? 12);
                                            setOutBezelBottomMm(out.bezel_config?.bottom_mm ?? 0);
                                            setOutBezelLeftMm(out.bezel_config?.left_mm ?? 0);
                                            setOutCanvasWidthPx(out.bezel_config?.total_canvas_width_px ?? 3840);
                                            setOutCanvasHeightPx(out.bezel_config?.total_canvas_height_px ?? 1080);
                                          }}
                                          className="rounded border border-sky-500/40 bg-sky-500/10 hover:bg-sky-500/20 px-2 py-0.5 text-[11px] font-semibold text-sky-200"
                                        >
                                          {t('console.devices.edit')}
                                        </button>
                                        <button
                                          type="button"
                                          aria-label={`${t('console.devices.deleteOutput')} ${out.output_port}`}
                                          onClick={async () => {
                                            await api.deleteDeviceOutput(d.id, out.id);
                                            const refreshed = await api.listDeviceOutputs(d.id);
                                            setOutputsByDevice((prev) => ({ ...prev, [d.id]: refreshed }));
                                            onNotify(`Uscita ${out.output_port} rimossa`);
                                          }}
                                          className="rounded border border-rose-500/40 bg-rose-500/10 hover:bg-rose-500/20 px-2 py-0.5 text-[11px] font-semibold text-rose-300"
                                        >
                                          {t('console.devices.remove')}
                                        </button>
                                      </div>
                                    </div>
                                  );
                                })}
                              </div>
                            )}

                            <div className="grid grid-cols-1 sm:grid-cols-6 gap-2 pt-1">
                              <input
                                aria-label={t('console.devices.outputPort')}
                                type="text"
                                value={outPortDraft}
                                onChange={(e) => setOutPortDraft(e.target.value)}
                                placeholder="HDMI-2"
                                className="rounded-lg border border-slate-700 bg-slate-950 px-2 py-1.5 text-white font-mono"
                              />
                              <input
                                aria-label={t('console.devices.outputName')}
                                type="text"
                                value={outNameDraft}
                                onChange={(e) => setOutNameDraft(e.target.value)}
                                placeholder={t('console.devices.nameEGMenu')}
                                className="rounded-lg border border-slate-700 bg-slate-950 px-2 py-1.5 text-white"
                              />
                              <select
                                aria-label={t('console.devices.outputLayout')}
                                value={outTplDraft}
                                onChange={(e) => setOutTplDraft(e.target.value)}
                                className="rounded-lg border border-slate-700 bg-slate-950 px-2 py-1.5 text-white"
                              >
                                <option value="">{t('console.devices.chooseOutputLayout')}</option>
                                {templates.map((t) => (
                                  <option key={t.id} value={t.id}>
                                    {t.name}
                                  </option>
                                ))}
                              </select>
                              <select
                                aria-label={t('console.devices.outputPlaylist')}
                                value={outPlaylistDraft}
                                onChange={(e) => setOutPlaylistDraft(e.target.value)}
                                className="rounded-lg border border-slate-700 bg-slate-950 px-2 py-1.5 text-white"
                              >
                                <option value="">{t('console.devices.choosePlaylist')}</option>
                                {playlists.map((pl) => (
                                  <option key={pl.id} value={pl.id}>
                                    {pl.name}
                                  </option>
                                ))}
                              </select>
                              <input
                                aria-label={t('console.devices.outputResolution')}
                                type="text"
                                value={outResDraft}
                                onChange={(e) => setOutResDraft(e.target.value)}
                                placeholder="1920x1080"
                                className="rounded-lg border border-slate-700 bg-slate-950 px-2 py-1.5 text-white font-mono"
                              />
                              <select
                                aria-label={t('console.devices.outputOrientation')}
                                value={outOrientDraft}
                                onChange={(e) =>
                                  setOutOrientDraft(e.target.value as DisplayOutput['orientation'])
                                }
                                className="rounded-lg border border-slate-700 bg-slate-950 px-2 py-1.5 text-white"
                              >
                                <option value="landscape">{t('console.devices.landscape')}</option>
                                <option value="portrait">{t('console.devices.portrait')}</option>
                                <option value="landscape_inverted">{t('console.devices.landscape180')}</option>
                                <option value="portrait_inverted">{t('console.devices.portrait270')}</option>
                              </select>
                            </div>
                            <div className="grid grid-cols-1 sm:grid-cols-3 gap-2 pt-1">
                              <select
                                aria-label={t('console.devices.outputMode')}
                                value={outModeDraft}
                                onChange={(e) =>
                                  setOutModeDraft(
                                    e.target.value as 'independent' | 'extended_videowall'
                                  )
                                }
                                className="rounded-lg border border-slate-700 bg-slate-950 px-2 py-1.5 text-white"
                              >
                                <option value="independent">{t('console.devices.independent')}</option>
                                <option value="extended_videowall">{t('console.devices.extendedVideoWall')}</option>
                              </select>
                              <label className="flex items-center gap-1.5 text-slate-300">
                                <span>{t('console.devices.horizontalOffsetPx')}</span>
                                <input
                                  aria-label={t('console.devices.horizontalOffset')}
                                  type="number"
                                  value={outXDraft}
                                  onChange={(e) => setOutXDraft(Number(e.target.value))}
                                  className="w-full rounded border border-slate-700 bg-slate-950 px-2 py-1 text-white font-mono"
                                />
                              </label>
                              <label className="flex items-center gap-1.5 text-slate-300">
                                <span>{t('console.devices.verticalOffsetPx')}</span>
                                <input
                                  aria-label={t('console.devices.verticalOffset')}
                                  type="number"
                                  value={outYDraft}
                                  onChange={(e) => setOutYDraft(Number(e.target.value))}
                                  className="w-full rounded border border-slate-700 bg-slate-950 px-2 py-1 text-white font-mono"
                                />
                              </label>
                            </div>
                            {outModeDraft === 'extended_videowall' && (
                              <div className="grid grid-cols-2 sm:grid-cols-6 gap-2 pt-1">
                                <label className="text-slate-300">
                                  {t('console.devices.topBezelMm')}
                                  <input
                                    aria-label={t('console.devices.topBezel')}
                                    type="number"
                                    min={0}
                                    value={outBezelTopMm}
                                    onChange={(e) => setOutBezelTopMm(Number(e.target.value))}
                                    className="mt-1 w-full rounded border border-slate-700 bg-slate-950 px-2 py-1 text-white font-mono"
                                  />
                                </label>
                                <label className="text-slate-300">
                                  {t('console.devices.rightBezelMm')}
                                  <input
                                    aria-label={t('console.devices.rightBezel')}
                                    type="number"
                                    min={0}
                                    value={outBezelRightMm}
                                    onChange={(e) => setOutBezelRightMm(Number(e.target.value))}
                                    className="mt-1 w-full rounded border border-slate-700 bg-slate-950 px-2 py-1 text-white font-mono"
                                  />
                                </label>
                                <label className="text-slate-300">
                                  {t('console.devices.bottomBezelMm')}
                                  <input
                                    aria-label={t('console.devices.bottomBezel')}
                                    type="number"
                                    min={0}
                                    value={outBezelBottomMm}
                                    onChange={(e) => setOutBezelBottomMm(Number(e.target.value))}
                                    className="mt-1 w-full rounded border border-slate-700 bg-slate-950 px-2 py-1 text-white font-mono"
                                  />
                                </label>
                                <label className="text-slate-300">
                                  {t('console.devices.leftBezelMm')}
                                  <input
                                    aria-label={t('console.devices.leftBezel')}
                                    type="number"
                                    min={0}
                                    value={outBezelLeftMm}
                                    onChange={(e) => setOutBezelLeftMm(Number(e.target.value))}
                                    className="mt-1 w-full rounded border border-slate-700 bg-slate-950 px-2 py-1 text-white font-mono"
                                  />
                                </label>
                                <label className="text-slate-300">
                                  {t('console.devices.canvasWidthPx')}
                                  <input
                                    aria-label={t('console.devices.canvasWidth')}
                                    type="number"
                                    min={640}
                                    value={outCanvasWidthPx}
                                    onChange={(e) => setOutCanvasWidthPx(Number(e.target.value))}
                                    className="mt-1 w-full rounded border border-slate-700 bg-slate-950 px-2 py-1 text-white font-mono"
                                  />
                                </label>
                                <label className="text-slate-300">
                                  {t('console.devices.canvasHeightPx')}
                                  <input
                                    aria-label={t('console.devices.canvasHeight')}
                                    type="number"
                                    min={480}
                                    value={outCanvasHeightPx}
                                    onChange={(e) => setOutCanvasHeightPx(Number(e.target.value))}
                                    className="mt-1 w-full rounded border border-slate-700 bg-slate-950 px-2 py-1 text-white font-mono"
                                  />
                                </label>
                              </div>
                            )}
                            <div className="flex justify-end gap-2 pt-1">
                              {editingOutputId && (
                                <button
                                  type="button"
                                  onClick={() => {
                                    setEditingOutputId(null);
                                    setOutPortDraft('HDMI-2');
                                    setOutNameDraft('');
                                    setOutTplDraft('');
                                    setOutPlaylistDraft('');
                                  }}
                                  className="rounded-lg border border-slate-700 px-3 py-1.5 font-semibold text-slate-300"
                                >
                                  {t('console.devices.cancelEditing')}
                                </button>
                              )}
                              <button
                                type="button"
                                disabled={!outPortDraft.trim()}
                                onClick={async () => {
                                  const outPayload: Partial<DisplayOutput> = {
                                    output_port: outPortDraft.trim(),
                                    name: outNameDraft.trim(),
                                    template_id: outTplDraft,
                                    ...(outPlaylistDraft ? { playlist_id: outPlaylistDraft } : {}),
                                    resolution: outResDraft.trim(),
                                    orientation: outOrientDraft,
                                    x_offset: Number(outXDraft) || 0,
                                    y_offset: Number(outYDraft) || 0,
                                    mode: outModeDraft,
                                    ...(outModeDraft === 'extended_videowall'
                                      ? {
                                          bezel_config: {
                                            top_mm: outBezelTopMm,
                                            right_mm: outBezelRightMm,
                                            bottom_mm: outBezelBottomMm,
                                            left_mm: outBezelLeftMm,
                                            total_canvas_width_px: outCanvasWidthPx,
                                            total_canvas_height_px: outCanvasHeightPx,
                                          },
                                        }
                                      : {}),
                                    enabled: true,
                                  };
                                  if (editingOutputId) {
                                    await api.upsertDeviceOutput(d.id, outPayload, editingOutputId);
                                  } else {
                                    await api.upsertDeviceOutput(d.id, outPayload);
                                  }
                                  const refreshed = await api.listDeviceOutputs(d.id);
                                  setOutputsByDevice((prev) => ({ ...prev, [d.id]: refreshed }));
                                  setEditingOutputId(null);
                                  setOutNameDraft('');
                                  onNotify(`Uscita ${outPortDraft.trim()} salvata`);
                                }}
                                className="rounded-lg bg-indigo-600 hover:bg-indigo-500 disabled:opacity-50 px-3 py-1.5 font-semibold text-white"
                              >
                                {editingOutputId ? t('console.devices.outputUpdated') : t('console.devices.saveOutput')}
                              </button>
                            </div>
                          </div>
                        </div>
                      </div>
                    </div>
                  )}
                  {deviceEventsOpenId === d.id && (
                    <div
                      data-testid={`device-events-drawer-${d.id}`}
                      className="rounded-xl border border-indigo-500/30 bg-[var(--ws-panel)] p-3.5 space-y-2 text-xs"
                    >
                      <div className="flex items-center justify-between">
                        <span className="font-semibold text-white flex items-center gap-1.5">
                          <History className="w-3.5 h-3.5 text-indigo-300" />
                          {t('console.devices.recentEvents')} {d.name || d.id}
                        </span>
                        <button
                          type="button"
                          onClick={() => setDeviceEventsOpenId(null)}
                          className="text-slate-400 hover:text-white"
                        >
                          {t('console.devices.close')}
                        </button>
                      </div>
                      {deviceEventsLoading[d.id] ? (
                        <div className="text-slate-400">{t('console.devices.loadingEvents')}</div>
                      ) : (deviceEventsByDevice[d.id] || []).length === 0 ? (
                        <div className="text-slate-400">{t('console.devices.noEventsRecordedForThisScreen')}</div>
                      ) : (
                        <div className="space-y-1 max-h-40 overflow-y-auto">
                          {(deviceEventsByDevice[d.id] || []).slice(0, 10).map((ev) => (
                            <div
                              key={ev.id}
                              className="flex flex-wrap items-center justify-between gap-2 rounded bg-[var(--ws-recessed)] border border-slate-800 px-2.5 py-1 text-[11px]"
                            >
                              <div className="flex items-center gap-2">
                                <span
                                  className={`font-mono font-semibold ${
                                    ev.severity === 'critical'
                                      ? 'text-rose-300'
                                      : ev.severity === 'warning'
                                      ? 'text-amber-300'
                                      : 'text-sky-300'
                                  }`}
                                >
                                  {ev.action}
                                </span>
                                {ev.details_json && (
                                  <span className="font-mono text-slate-400 truncate max-w-xs">
                                    {ev.details_json}
                                  </span>
                                )}
                              </div>
                              <span className="font-mono text-[10px] text-slate-400">{ev.created_at}</span>
                            </div>
                          ))}
                        </div>
                      )}
                    </div>
                  )}
                  {diagOpenDeviceId === d.id && (
                    <div
                      data-testid={`device-diag-drawer-${d.id}`}
                      className="rounded-xl border border-cyan-500/35 bg-[var(--ws-panel)] p-4 space-y-3 text-xs"
                    >
                      <div className="flex items-center justify-between gap-2 pb-2 border-b border-slate-800">
                        <span className="font-semibold text-white flex items-center gap-1.5">
                          <Terminal className="w-4 h-4 text-cyan-300" />
                          {t('console.devices.remoteDiagnosticsAndSupport')} {d.name || d.id}
                        </span>
                        <div className="flex items-center gap-2">
                          <button
                            type="button"
                            disabled={bundleBusy}
                            onClick={async () => {
                              if (!api.downloadSupportBundle) return;
                              setBundleBusy(true);
                              try {
                                const blob = await api.downloadSupportBundle(d.id);
                                try {
                                  const url = URL.createObjectURL(blob);
                                  const a = document.createElement('a');
                                  a.href = url;
                                  a.download = `support-bundle-${d.id}.zip`;
                                  a.click();
                                  URL.revokeObjectURL(url);
                                } catch {
                                  // Safe fallback in jsdom.
                                }
                                onNotify(`Support bundle ZIP scaricato per ${d.name || d.id}`);
                              } catch (err) {
                                onNotify(
                                  err instanceof Error ? err.message : 'Download Support Bundle fallito'
                                );
                              } finally {
                                setBundleBusy(false);
                              }
                            }}
                            className="inline-flex items-center gap-1 rounded-lg border border-emerald-500/40 bg-emerald-500/15 hover:bg-emerald-500/25 px-2.5 py-1 font-semibold text-emerald-200"
                          >
                            <Download className="w-3.5 h-3.5" />
                            {bundleBusy ? t('console.devices.preparing') : t('console.devices.downloadSupportBundle')}
                          </button>
                          <button
                            type="button"
                            onClick={() => {
                              const sid = ptySessionByDevice[d.id];
                              if (sid && api.closeDevicePTY) {
                                void api.closeDevicePTY(d.id, sid).catch(() => {});
                                setPtyModeByDevice((prev) => ({ ...prev, [d.id]: false }));
                              }
                              setDiagOpenDeviceId(null);
                              if (api.getDeviceLogs) {
                                void api.getDeviceLogs(d.id, { subscribe: false }).catch(() => {});
                              }
                            }}
                            className="text-slate-400 hover:text-white"
                          >
                            {t('console.devices.close')}
                          </button>
                        </div>
                      </div>

                      <div className="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-slate-800 bg-slate-950/70 px-3 py-2">
                        <span className="text-[11px] font-semibold text-slate-200">
                          {t('console.devices.interactiveTerminal')}
                        </span>
                        <div className="flex items-center gap-2">
                          {ptyModeByDevice[d.id] && ptySessionByDevice[d.id] ? (
                            <>
                              {api.resizeDevicePTY && (
                                <button
                                  type="button"
                                  disabled={ptyBusy}
                                  onClick={async () => {
                                    const sid = ptySessionByDevice[d.id];
                                    if (!sid || !api.resizeDevicePTY) return;
                                    await api.resizeDevicePTY(d.id, sid, 36, 120);
                                    onNotify(t('console.devices.resizeTerminal'));
                                  }}
                                  className="rounded border border-slate-700 bg-slate-900 hover:border-cyan-500 px-2 py-1 text-[11px] font-semibold text-slate-200"
                                >
                                  120×36
                                </button>
                              )}
                              <button
                                type="button"
                                disabled={ptyBusy}
                                onClick={async () => {
                                  const sid = ptySessionByDevice[d.id];
                                  if (sid && api.closeDevicePTY) {
                                    await api.closeDevicePTY(d.id, sid).catch(() => {});
                                  }
                                  setPtyModeByDevice((prev) => ({ ...prev, [d.id]: false }));
                                }}
                                className="rounded border border-rose-500/40 bg-rose-500/15 px-2.5 py-1 text-[11px] font-semibold text-rose-200"
                              >
                                {t('shell.ptyClose')}
                              </button>
                            </>
                          ) : (
                            <button
                              type="button"
                              disabled={ptyBusy || !api.openDevicePTY}
                              onClick={async () => {
                                if (!api.openDevicePTY) return;
                                setPtyBusy(true);
                                try {
                                  const res = await api.openDevicePTY(d.id, { rows: 24, cols: 80 });
                                  setPtySessionByDevice((prev) => ({ ...prev, [d.id]: res.session_id }));
                                  setPtyModeByDevice((prev) => ({ ...prev, [d.id]: true }));
                                  setPtyOutputByDevice((prev) => ({ ...prev, [d.id]: prev[d.id] || '' }));
                                  onNotify(`PTY aperto (${res.session_id})`);
                                } catch (err) {
                                  onNotify(err instanceof Error ? err.message : 'Apertura PTY fallita');
                                } finally {
                                  setPtyBusy(false);
                                }
                              }}
                              className="rounded border border-cyan-500/40 bg-cyan-500/15 px-2.5 py-1 text-[11px] font-semibold text-cyan-200"
                            >
                              {t('shell.ptyOpen')}
                            </button>
                          )}
                        </div>
                      </div>

                      {ptyModeByDevice[d.id] && ptySessionByDevice[d.id] && (
                        <div className="rounded-lg border border-cyan-500/30 bg-slate-950 p-2.5 space-y-2">
                          <pre className="max-h-44 overflow-y-auto whitespace-pre-wrap break-all font-mono text-[11px] text-emerald-300">
                            {ptyOutputByDevice[d.id] || t('console.devices.waitingForOutput')}
                          </pre>
                          <form
                            onSubmit={async (e) => {
                              e.preventDefault();
                              const sid = ptySessionByDevice[d.id];
                              const txt = ptyInputByDevice[d.id] || '';
                              if (!sid || !api.sendDevicePTYInput) return;
                              await api.sendDevicePTYInput(d.id, sid, `${txt}\n`);
                              setPtyInputByDevice((prev) => ({ ...prev, [d.id]: '' }));
                            }}
                            className="flex items-center gap-2"
                          >
                            <input
                              aria-label={`${t('console.devices.terminalInput')} ${d.name || d.id}`}
                              type="text"
                              value={ptyInputByDevice[d.id] || ''}
                              onChange={(e) =>
                                setPtyInputByDevice((prev) => ({ ...prev, [d.id]: e.target.value }))
                              }
                              placeholder={t('console.devices.pressEnterToSend')}
                              className="flex-1 rounded border border-slate-700 bg-slate-900 px-2.5 py-1 text-white font-mono"
                            />
                            <button
                              type="submit"
                              className="rounded bg-cyan-600 hover:bg-cyan-500 px-2.5 py-1 font-semibold text-white"
                            >
                              {t('console.overview.send')}
                            </button>
                            <button
                              type="button"
                              onClick={async () => {
                                const sid = ptySessionByDevice[d.id];
                                if (sid && api.sendDevicePTYInput) {
                                  await api.sendDevicePTYInput(d.id, sid, '\x03');
                                }
                              }}
                              className="rounded border border-amber-500/40 bg-amber-500/15 px-2 py-1 font-semibold text-amber-200"
                            >
                              Ctrl+C
                            </button>
                          </form>
                        </div>
                      )}

                      <div className="flex flex-col sm:flex-row gap-2">
                        <label className="flex-1 text-slate-300">
                          <span className="flex items-center justify-between gap-2">
                            <span>
                              {t('console.devices.remoteCommand')}
                              {shellResultByDevice[d.id]?.cwd && (
                                <span className="ml-2 font-mono text-[10px] text-cyan-300">
                                  cwd: {shellResultByDevice[d.id].cwd}
                                </span>
                              )}
                            </span>
                            <button
                              type="button"
                              onClick={() => {
                                const nextId = `sess-${Date.now()}`;
                                setShellSessionByDevice((prev) => ({ ...prev, [d.id]: nextId }));
                                onNotify(`Nuova sessione shell avviata (${nextId})`);
                              }}
                              className="text-[10px] text-slate-400 hover:text-cyan-300 underline"
                            >
                              {t('console.devices.newSession')}
                            </button>
                          </span>
                          <input
                            aria-label={`${t('console.devices.remoteShellCommand')} ${d.name || d.id}`}
                            type="text"
                            value={shellCmdDraft}
                            onChange={(e) => setShellCmdDraft(e.target.value)}
                            onKeyDown={(e) => {
                              const hist = shellHistoryByDevice[d.id] || [];
                              if (hist.length === 0) return;
                              if (e.key === 'ArrowUp') {
                                e.preventDefault();
                                const nextIdx = Math.min(shellHistoryIdx + 1, hist.length - 1);
                                setShellHistoryIdx(nextIdx);
                                setShellCmdDraft(hist[hist.length - 1 - nextIdx] || '');
                              } else if (e.key === 'ArrowDown') {
                                e.preventDefault();
                                const nextIdx = shellHistoryIdx - 1;
                                if (nextIdx < 0) {
                                  setShellHistoryIdx(-1);
                                  setShellCmdDraft('');
                                } else {
                                  setShellHistoryIdx(nextIdx);
                                  setShellCmdDraft(hist[hist.length - 1 - nextIdx] || '');
                                }
                              }
                            }}
                            placeholder="es. df -h | systemctl status whysignage"
                            className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-white font-mono"
                          />
                        </label>
                        <button
                          type="button"
                          disabled={shellBusy || !shellCmdDraft.trim()}
                          onClick={async () => {
                            if (!api.execDeviceShell) return;
                            const cmd = shellCmdDraft.trim();
                            const sid = shellSessionByDevice[d.id];
                            setShellBusy(true);
                            try {
                              const res = await api.execDeviceShell(d.id, {
                                command: cmd,
                                timeout_sec: 15,
                                ...(sid ? { session_id: sid } : {}),
                              });
                              if (res.session_id) {
                                setShellSessionByDevice((prev) => ({ ...prev, [d.id]: res.session_id! }));
                              }
                              setShellResultByDevice((prev) => ({ ...prev, [d.id]: res }));
                              setShellHistoryByDevice((prev) => ({
                                ...prev,
                                [d.id]: [...(prev[d.id] || []), cmd].slice(-30),
                              }));
                              setShellHistoryIdx(-1);
                              onNotify(`Comando eseguito (exit=${res.exit_code})`);
                            } catch (err) {
                              onNotify(err instanceof Error ? err.message : 'Errore remote shell');
                            } finally {
                              setShellBusy(false);
                            }
                          }}
                          className="self-end rounded-lg bg-cyan-600 hover:bg-cyan-500 disabled:opacity-50 px-3 py-1.5 font-semibold text-white"
                        >
                          {shellBusy ? t('console.devices.running') : t('console.devices.run')}
                        </button>
                        {api.interruptDeviceShell && canShell && (
                          <button
                            type="button"
                            aria-label={`${t('console.devices.stopShell')} ${d.name || d.id}`}
                            onClick={async () => {
                              try {
                                await api.interruptDeviceShell(d.id, shellSessionByDevice[d.id]);
                                onNotify(`Segnale Ctrl+C inviato a ${d.name || d.id}`);
                              } catch (err) {
                                onNotify(
                                  err instanceof Error ? err.message : 'Interrupt shell fallito'
                                );
                              }
                            }}
                            className="self-end rounded-lg border border-amber-500/40 bg-amber-500/15 hover:bg-amber-500/25 px-3 py-1.5 font-semibold text-amber-200"
                          >
                            {t('shell.interrupt')}
                          </button>
                        )}
                      </div>

                      {shellResultByDevice[d.id] && (
                        <div className="rounded-lg border border-slate-800 bg-slate-950 p-2.5 font-mono text-[11px] space-y-1">
                          <div className="flex items-center justify-between text-slate-400">
                            <span>{t('console.devices.exitCode')} {shellResultByDevice[d.id].exit_code}</span>
                            <span>{shellResultByDevice[d.id].duration_ms} ms</span>
                          </div>
                          {shellResultByDevice[d.id].stdout && (
                            <pre className="text-emerald-300 whitespace-pre-wrap break-all">
                              {shellResultByDevice[d.id].stdout}
                            </pre>
                          )}
                          {shellResultByDevice[d.id].stderr && (
                            <pre className="text-rose-300 whitespace-pre-wrap break-all">
                              {shellResultByDevice[d.id].stderr}
                            </pre>
                          )}
                        </div>
                      )}

                      <div className="space-y-1.5">
                        <div className="flex items-center justify-between">
                          <span className="font-semibold text-slate-300">{t('console.devices.liveLogs')}</span>
                          <button
                            type="button"
                            disabled={logsBusy}
                            onClick={async () => {
                              if (!api.getDeviceLogs) return;
                              setLogsBusy(true);
                              try {
                                const res = await api.getDeviceLogs(d.id);
                                setLogsByDevice((prev) => ({
                                  ...prev,
                                  [d.id]: res.entries || [],
                                }));
                              } catch (err) {
                                onNotify(
                                  err instanceof Error ? err.message : 'Errore lettura log live'
                                );
                              } finally {
                                setLogsBusy(false);
                              }
                            }}
                            className="rounded border border-slate-700 bg-slate-900 hover:border-cyan-500 px-2.5 py-1 text-[11px] font-semibold text-slate-200"
                          >
                            {logsBusy ? t('console.devices.loading') : t('console.devices.refreshLiveLogs')}
                          </button>
                        </div>
                        {(() => {
                          const combinedLogs = [
                            ...(logsByDevice[d.id] || []),
                            ...(liveLogsByDevice[d.id] || []),
                          ];
                          const seenLogKeys = new Set<string>();
                          const mergedLogs = combinedLogs
                            .filter((entry) => {
                              const sig = `${entry.timestamp}|${entry.level}|${entry.source}|${entry.message}`;
                              if (seenLogKeys.has(sig)) return false;
                              seenLogKeys.add(sig);
                              return true;
                            })
                            .slice(-200);
                          if (mergedLogs.length === 0) {
                            return (
                              <div className="text-slate-400 text-[11px]">
                                {t('console.devices.refreshLiveLogsToStartStreaming')}
                              </div>
                            );
                          }
                          return (
                            <div className="max-h-36 overflow-y-auto rounded-lg border border-slate-800 bg-slate-950 p-2 font-mono text-[10px] space-y-1">
                              {mergedLogs.map((entry, idx) => (
                                <div key={`${d.id}-log-${idx}`} className="text-slate-200">
                                  <span className="text-slate-500">{entry.timestamp}</span>{' '}
                                  <span className="text-cyan-300">[{entry.level}]</span>{' '}
                                  <span className="text-indigo-300">{entry.source}:</span>{' '}
                                  {entry.message}
                                </div>
                              ))}
                            </div>
                          );
                        })()}
                      </div>
                    </div>
                  )}
                </div>
              );
            })}
            {canPreview &&
              filteredDevices.some((d) => liveScreenshots[d.id]?.image_b64 || previewsByDevice[d.id]?.image_b64) && (
                <div className="grid grid-cols-1 sm:grid-cols-3 gap-3 pt-2">
                  {filteredDevices.map((d) => {
                    const shot = liveScreenshots[d.id] || previewsByDevice[d.id];
                    if (!shot?.image_b64) return null;
                    return (
                      <div key={`prev-${d.id}`} className="rounded-xl border border-slate-800 bg-slate-950 p-2.5 space-y-1.5 text-xs">
                        <div className="flex items-center justify-between text-slate-300 font-semibold">
                          <span>{t('console.devices.screenPreview')} {d.name || d.hostname}</span>
                          <span className="text-[10px] text-slate-500">{shot.captured_at.slice(11, 19)}</span>
                        </div>
                        <div className="rounded-lg bg-slate-800/70 p-2.5 flex flex-col items-center justify-center gap-1.5 border border-slate-700/60">
                          <div
                            data-testid="screen-bezel-frame"
                            className="inline-flex rounded border-2 border-sky-400/75 ring-1 ring-black bg-black overflow-hidden shadow-lg"
                          >
                            <img
                              src={`data:image/png;base64,${shot.image_b64}`}
                              alt={`${t('console.devices.preview')} ${d.name || d.id}`}
                              className="block max-h-36 max-w-full w-auto h-auto"
                            />
                          </div>
                          <span className="text-[10px] text-slate-400">
                            {t('console.devices.physicalScreenArea')} {d.resolution || 'auto'}
                          </span>
                        </div>
                      </div>
                    );
                  })}
                </div>
              )}
          </div>
        )}
      </div>

      <AssignmentConfirmModal
        open={Boolean(pendingTemplateAssign)}
        title={t('console.devices.confirmLayoutChange')}
        targetSummary={
          pendingTemplateAssign
            ? `Template: ${
                templates.find((t) => t.id === pendingTemplateAssign.templateId)?.name ||
                '-- Nessun Template --'
              }`
            : ''
        }
        devices={pendingTemplateAssign ? [pendingTemplateAssign.device] : []}
        confirming={assigningTemplate}
        warnings={compatibilityWarnings}
        checkingCompatibility={checkingCompatibility}
        confirmLabel="Conferma & Assegna"
        onConfirm={async () => {
          if (!pendingTemplateAssign) return;
          setAssigningTemplate(true);
          try {
            await api.patchDevice(pendingTemplateAssign.device.id, {
              template_id: pendingTemplateAssign.templateId,
            });
            setPendingTemplateAssign(null);
            await onRefresh();
            onNotify(t('console.devices.layoutAssignedAndPlayerNotified'));
          } catch (err) {
            onNotify(err instanceof Error ? err.message : 'Assegnazione bloccata o non riuscita');
          } finally {
            setAssigningTemplate(false);
          }
        }}
        onCancel={() => setPendingTemplateAssign(null)}
      />

      {/* Explicit Confirmation Code Modal */}
      {approvingDevice && (
        <ModalDialog
          ariaLabel={t('console.devices.confirmScreenPairing')}
          onClose={() => setApprovingDevice(null)}
        >
          <form
            onSubmit={handleApproveSubmit}
            className="w-full max-w-md rounded-2xl border border-slate-700 bg-slate-900 p-6 space-y-4 shadow-2xl"
          >
            <h3 className="text-lg font-bold text-white">{t('console.devices.confirmScreenPairing')}</h3>
            <p className="text-xs text-slate-400">
              {t('console.devices.verifyThePhysicalScreen')}{' '}
              <strong className="text-white">{approvingDevice.hostname}</strong> {t('console.devices.usingAOneTimeCodeOrSas')}{' '}
              <span className="font-mono text-amber-300">{approvingDevice.sas}</span>).
            </p>

            <div className="grid grid-cols-2 gap-1.5 rounded-lg bg-slate-950 p-1 border border-slate-800">
              <button
                type="button"
                onClick={() => setApproveMethod('code')}
                className={`rounded-md py-1.5 text-xs font-semibold transition-colors ${
                  approveMethod === 'code'
                    ? 'bg-indigo-600 text-white'
                    : 'text-slate-400 hover:text-white'
                }`}
              >
                {t('console.devices.oneTimeCode')}
              </button>
              <button
                type="button"
                onClick={() => setApproveMethod('sas')}
                className={`rounded-md py-1.5 text-xs font-semibold transition-colors ${
                  approveMethod === 'sas'
                    ? 'bg-amber-600 text-white'
                    : 'text-slate-400 hover:text-white'
                }`}
              >
                {t('console.devices.sasFingerprint')}
              </button>
            </div>

            {approveMethod === 'code' ? (
              <div>
                <label className="block text-xs font-medium text-slate-300 mb-1">
                  {t('console.devices.screenVerificationCode')}
                </label>
                <input
                  type="text"
                  required
                  autoFocus
                  value={confirmCode}
                  onChange={(e) => setConfirmCode(e.target.value)}
                  placeholder="XXXX-XXXX"
                  className="w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 font-mono text-base uppercase tracking-widest text-white"
                />
              </div>
            ) : (
              <div>
                <label className="block text-xs font-medium text-slate-300 mb-1">
                  {t('console.devices.sasFingerprintVerified')}{approvingDevice.sas})
                </label>
                <input
                  type="text"
                  required
                  autoFocus
                  value={confirmSas}
                  onChange={(e) => setConfirmSas(e.target.value)}
                  placeholder="XXXX-XXXX"
                  className="w-full rounded-lg border border-amber-500/50 bg-slate-950 px-3 py-2 font-mono text-base uppercase tracking-widest text-amber-200"
                />
              </div>
            )}

            <div>
              <label className="block text-xs font-medium text-slate-300 mb-1">{t('console.devices.screenName')}</label>
              <input
                type="text"
                value={deviceName}
                onChange={(e) => setDeviceName(e.target.value)}
                className="w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-white"
              />
            </div>

            <div className="grid grid-cols-3 gap-3">
              <div>
                <label className="block text-xs font-medium text-slate-300 mb-1">{t('console.devices.group')}</label>
                <select
                  value={assignGroupId}
                  onChange={(e) => setAssignGroupId(e.target.value)}
                  className="w-full rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-2 text-xs text-white"
                >
                  <option value="">{t('console.devices.none')}</option>
                  {groups.map((g) => (
                    <option key={g.id} value={g.id}>
                      {g.name}
                    </option>
                  ))}
                </select>
              </div>
              <div>
                <label className="block text-xs font-medium text-slate-300 mb-1">{t('console.devices.mode')}</label>
                <select
                  value={assignDeviceMode}
                  onChange={(e) => setAssignDeviceMode(e.target.value as DeviceMode)}
                  className="w-full rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-2 text-xs text-white"
                >
                  <option value="signage">signage</option>
                  <option value="hybrid">hybrid</option>
                  <option value="audio_only">audio_only</option>
                </select>
              </div>
              <div>
                <label className="block text-xs font-medium text-slate-300 mb-1">{t('console.devices.layout3363')}</label>
                <select
                  value={assignTemplateId}
                  onChange={(e) => setAssignTemplateId(e.target.value)}
                  className="w-full rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-2 text-xs text-white"
                >
                  <option value="">{t('console.devices.none')}</option>
                  {templates.map((t) => (
                    <option key={t.id} value={t.id}>
                      {t.name}
                    </option>
                  ))}
                </select>
              </div>
            </div>

            <div className="flex justify-end gap-2 pt-2">
              <button
                type="button"
                onClick={() => setApprovingDevice(null)}
                className="rounded-lg border border-slate-700 px-4 py-2 text-xs font-semibold text-slate-300"
              >
                {t('console.devices.cancel')}
              </button>
              <button
                type="submit"
                className="rounded-lg bg-emerald-600 hover:bg-emerald-500 px-4 py-2 text-xs font-semibold text-white"
              >
                {t('console.devices.approveAndAssign')}
              </button>
            </div>
          </form>
        </ModalDialog>
      )}

      {streamingDevice && (
        <LiveScreenModal
          deviceId={streamingDevice.id}
          deviceName={streamingDevice.name}
          liveFrame={liveFrames[streamingDevice.id]}
          onClose={() => setStreamingDevice(null)}
          onNotify={onNotify}
        />
      )}
    </div>
  );
};
