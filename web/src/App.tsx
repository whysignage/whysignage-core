import { Studio, studioTools } from './studio/Studio';
import React, { useCallback, useEffect, useRef, useState } from 'react';
import {
  BarChart3,
  Bot,
  Clock,
  Compass,
  Database,
  Film,
  Grid,
  LayoutDashboard,
  LayoutTemplate,
  ListVideo,
  LogOut,
  MapPin,
  Monitor,
  Package,
  Plane,
  QrCode,
  Radio,
  Shield,
  SlidersHorizontal,
  Settings2,
  Sparkles,
  CloudSun,
  Ticket,
  TrainFront,
  User as UserIcon,
  UtensilsCrossed,
  Wand2,
  Wrench,
  X,
  Zap,
} from 'lucide-react';
import { api, getStoredToken, setStoredToken } from './api';
import { SectionFinder } from './components/SectionFinder';
import { AgentsView } from './components/AgentsView';
import { AdvancedSuiteView } from './components/AdvancedSuiteView';
import { AIStudioView } from './components/AIStudioView';
import { AirportFidsView } from './components/AirportFidsView';
import { AnalyticsOtaView } from './components/AnalyticsOtaView';
import { AuthView } from './components/AuthView';
import { AudioRadioView } from './components/AudioRadioView';
import { DataBoundView } from './components/DataBoundView';
import { DevicesView } from './components/DevicesView';
import { EasyModeView } from './components/EasyModeView';
import { FleetMapView } from './components/FleetMapView';
import { GovernanceView } from './components/GovernanceView';
import { MediaView } from './components/MediaView';
import { MenuView } from './components/MenuView';
import { OperationalSuiteView } from './components/OperationalSuiteView';
import { OverridesView } from './components/OverridesView';
import { OverviewView } from './components/OverviewView';
import { PlaylistsView } from './components/PlaylistsView';
import { MatchdayControl } from './components/MatchdayControl';
import { PluginStoreView } from './components/PluginStoreView';
import { ProfileModal } from './components/ProfileModal';
import { QRHubView } from './components/QRHubView';
import { QueueView } from './components/QueueView';
import { TemplateEditorView } from './components/TemplateEditorView';
import { TrainFidsView } from './components/TrainFidsView';
import { TriggersIntegrationsView } from './components/TriggersIntegrationsView';
import { VideowallView } from './components/VideowallView';
import { WayfinderEditorView } from './components/WayfinderEditorView';
import { WeatherView } from './components/WeatherView';
import { WhySignageLogo } from './components/WhySignageLogo';
import { I18nProvider, LocaleCode, normalizeLocaleCode, SUPPORTED_LOCALES, useI18n } from './i18n';
import { ThemeProvider, ThemeSwitcher } from './theme';
import type {
  ApprovalRequest,
  AuditLog,
  CatalogPlugin,
  DataBoundSourceRecord,
  Device,
  DeviceGroup,
  DeviceLogEntry,
  EnrollmentTokenInfo,
  FleetMapFeature,
  InstalledPlugin,
  InteractionAnalytics,
  LiveFrameEvent,
  MediaAsset,
  NotificationWebhook,
  OTARelease,
  Playlist,
  ProofOfPlayRecord,
  Role,
  ScreenshotUpdateEvent,
  Template,
  TemplateSchedule,
  TenantBranding,
  User,
  WayfinderBuildingRecord,
  Workspace,
  ZoneOverride,
} from './types';

type Tab =
  | 'easy'
  | 'overview'
  | 'devices'
  | 'map'
  | 'templates'
  | 'playlists'
  | 'overrides'
  | 'media'
  | 'governance'
  | 'plugins'
  | 'analytics'
  | 'wayfinder'
  | 'triggers'
  | 'videowall'
  | 'databound'
  | 'radio'
  | 'queue'
  | 'menu'
  | 'qrhub'
  | 'weather'
  | 'airport'
  | 'train'
  | 'aistudio'
  | 'opssuite'
  | 'advsuite'
  | 'studio'
  | 'agents';

const AppInner: React.FC = () => {
  const { locale, setLocale, t } = useI18n();
  const [loading, setLoading] = useState(true);
  const [needsSetup, setNeedsSetup] = useState(false);
  const [authenticated, setAuthenticated] = useState(Boolean(getStoredToken()));

  const [workspace, setWorkspace] = useState<Workspace | null>(null);
  const [devices, setDevices] = useState<Device[]>([]);
  const [groups, setGroups] = useState<DeviceGroup[]>([]);
  const [media, setMedia] = useState<MediaAsset[]>([]);
  const [templates, setTemplates] = useState<Template[]>([]);
  const [playlists, setPlaylists] = useState<Playlist[]>([]);
  const [tokens, setTokens] = useState<EnrollmentTokenInfo[]>([]);
  const [auditLogs, setAuditLogs] = useState<AuditLog[]>([]);

  // Phase 2 state
  const [roles, setRoles] = useState<Role[]>([]);
  const [users, setUsers] = useState<User[]>([]);
  const [approvals, setApprovals] = useState<ApprovalRequest[]>([]);
  const [webhooks, setWebhooks] = useState<NotificationWebhook[]>([]);
  const [overrides, setOverrides] = useState<ZoneOverride[]>([]);
  const [templateSchedules, setTemplateSchedules] = useState<TemplateSchedule[]>([]);
  const [mapFeatures, setMapFeatures] = useState<FleetMapFeature[]>([]);
  const [mapTileUrl, setMapTileUrl] = useState<string>('');
  const [storeCatalog, setStoreCatalog] = useState<CatalogPlugin[]>([]);
  const [installedPlugins, setInstalledPlugins] = useState<InstalledPlugin[]>([]);
  const [branding, setBranding] = useState<TenantBranding | null>(null);
  const [popRecords, setPopRecords] = useState<ProofOfPlayRecord[]>([]);
  const [interactions, setInteractions] = useState<InteractionAnalytics | null>(null);
  const [otaReleases, setOtaReleases] = useState<OTARelease[]>([]);
  const [dataSources, setDataSources] = useState<DataBoundSourceRecord[]>([]);
  const [wayfinderBuildings, setWayfinderBuildings] = useState<WayfinderBuildingRecord[]>([]);
  const [currentUser, setCurrentUser] = useState<User | null>(null);
  const [managedBranding, setManagedBranding] = useState(false);
  const [managedBilling, setManagedBilling] = useState(false);

  useEffect(() => {
    if (!authenticated) {
      setManagedBranding(false);
      setManagedBilling(false);
      return;
    }
    let active = true;
    api.getCapabilities().then((capabilities) => {
      if (!active) return;
      const features = Array.isArray(capabilities?.features) ? capabilities.features : [];
      setManagedBranding(features.includes('managed_branding'));
      setManagedBilling(features.includes('managed_billing'));
    }).catch(() => {
      if (!active) return;
      setManagedBranding(false);
      setManagedBilling(false);
    });
    return () => { active = false; };
  }, [authenticated]);
  const [settingsOpen, setSettingsOpen] = useState(false);
  const settingsRef = useRef<HTMLDivElement>(null);
  const mainTitle = useRef<HTMLHeadingElement>(null);

  useEffect(() => {
    if (!settingsOpen) return;
    function closeOutside(event: Event) {
      if (!settingsRef.current?.contains(event.target as Node)) setSettingsOpen(false);
    }
    function onKey(event: KeyboardEvent) {
      if (event.key === 'Escape') {
        setSettingsOpen(false);
        settingsRef.current?.querySelector('button')?.focus();
      }
    }
    document.addEventListener('pointerdown', closeOutside);
    document.addEventListener('focusin', closeOutside);
    document.addEventListener('keydown', onKey);
    return () => {
      document.removeEventListener('pointerdown', closeOutside);
      document.removeEventListener('focusin', closeOutside);
      document.removeEventListener('keydown', onKey);
    };
  }, [settingsOpen]);

  const [profileOpen, setProfileOpen] = useState(false);
  const [currentPermissions, setCurrentPermissions] = useState<string[]>(['*']);
  const [allPermissions, setAllPermissions] = useState<string[]>([]);
  const [liveScreenshots, setLiveScreenshots] = useState<Record<string, ScreenshotUpdateEvent>>({});
  const [liveFrames, setLiveFrames] = useState<Record<string, LiveFrameEvent>>({});
  const [liveDeviceLogs, setLiveDeviceLogs] = useState<Record<string, DeviceLogEntry[]>>({});
  const [transcodeRevision, setTranscodeRevision] = useState(0);
  const [agentsRevision, setAgentsRevision] = useState(0);
  const [queueRevision, setQueueRevision] = useState(0);
  const [menuRevision, setMenuRevision] = useState(0);
  const [qrRevision, setQrRevision] = useState(0);
  const [weatherRevision, setWeatherRevision] = useState(0);
  const [airportRevision, setAirportRevision] = useState(0);
  const [trainRevision, setTrainRevision] = useState(0);
  const [aiRevision, setAiRevision] = useState(0);
  const [opsRevision, setOpsRevision] = useState(0);

  const [tab, setTab] = useState<Tab>('easy');
  const initializedTabRef = useRef(false);
  const syncedUserLocaleRef = useRef<string | null>(null);
  const [toast, setToast] = useState<string>('');
  const toastTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
  const toastPausedRef = useRef(false);
  const [wsLive, setWsLive] = useState(false);

  const scheduleToastDismiss = useCallback((msg: string) => {
    if (toastTimerRef.current !== null) {
      clearTimeout(toastTimerRef.current);
      toastTimerRef.current = null;
    }
    if (!msg || toastPausedRef.current) return;
    toastTimerRef.current = setTimeout(() => {
      toastTimerRef.current = null;
      setToast((cur) => (cur === msg ? '' : cur));
    }, 4000);
  }, []);

  const dismissToast = useCallback(() => {
    if (toastTimerRef.current !== null) {
      clearTimeout(toastTimerRef.current);
      toastTimerRef.current = null;
    }
    toastPausedRef.current = false;
    setToast('');
  }, []);

  const notify = useCallback((msg: string) => {
    setToast(msg);
    scheduleToastDismiss(msg);
  }, [scheduleToastDismiss]);

  useEffect(() => {
    return () => {
      if (toastTimerRef.current !== null) {
        clearTimeout(toastTimerRef.current);
      }
    };
  }, []);

  const refreshAll = useCallback(async () => {
    await api.refreshBrowserReadSession();
    const [ws, devs, grps, med, tpls, pls, etks, logs] = await Promise.all([
      api.getWorkspace(),
      api.listDevices(),
      api.listGroups(),
      api.listMedia(),
      api.listTemplates(),
      api.listPlaylists(),
      api.listEnrollmentTokens(),
      api.listAuditLogs().catch(() => []),
    ]);
    setWorkspace(ws);
    setDevices(devs);
    setGroups(grps);
    setMedia(med);
    setTemplates(tpls);
    setPlaylists(pls);
    setTokens(etks);
    setAuditLogs(logs);
    if (!initializedTabRef.current) {
      initializedTabRef.current = true;
      const hasPaired = devs.some((d) => d.pairing_status === 'approved');
      setTab(hasPaired ? ((currentUser?.ui_mode || ws.ui_mode) === 'easy' ? 'easy' : 'overview') : 'devices');
    } else {
      setTab((prev) => ((currentUser?.ui_mode || ws.ui_mode) === 'easy' && prev === 'overview' ? 'easy' : prev));
    }

    // Fetch Phase 2 endpoints resiliently according to user RBAC permissions
    const [
      rMe,
      rAllPerms,
      rRoles,
      rUsers,
      rApr,
      rHooks,
      rOv,
      rMap,
      rStore,
      rInst,
      rPop,
      rInt,
      rOta,
      rBrand,
      rDataSources,
      rWayfinder,
    ] = await Promise.all([
      api.authMe().catch(() => null),
      api.listAllPermissions().catch(() => []),
      api.listRoles().catch(() => []),
      api.listUsers().catch(() => []),
      api.listApprovals().catch(() => []),
      api.listWebhooks().catch(() => []),
      api.listOverrides().catch(() => []),
      api.getFleetMap().catch(() => ({ type: 'FeatureCollection', features: [] })),
      api.searchPluginStore().catch(() => []),
      api.listInstalledPlugins().catch(() => []),
      api.listProofOfPlay().catch(() => []),
      api.getInteractionAnalytics().catch(() => null),
      api.listOTAReleases().catch(() => []),
      api.getPublicBranding({ workspaceId: ws.id }).catch(() => null),
      api.listDataBoundSources().catch(() => []),
      api.listWayfinderBuildings().catch(() => []),
      api.listTemplateSchedules().catch(() => []).then(setTemplateSchedules),
    ]);
    if (rMe?.user) {
      setCurrentUser(rMe.user);
      const normLoc = normalizeLocaleCode(rMe.user.locale);
      if (normLoc && syncedUserLocaleRef.current !== rMe.user.id) {
        syncedUserLocaleRef.current = rMe.user.id;
        setLocale(normLoc);
      }
    }
    if (rMe?.permissions) setCurrentPermissions(rMe.permissions);
    if (rAllPerms.length > 0) setAllPermissions(rAllPerms);
    setBranding(rBrand);
    setDataSources(rDataSources);
    setWayfinderBuildings(rWayfinder);
    setRoles(rRoles);
    setUsers(rUsers);
    setApprovals(rApr);
    setWebhooks(rHooks);
    setOverrides(rOv);
    setMapFeatures(rMap.features);
    setMapTileUrl(ws.map_tile_url || ('map_tile_url' in rMap ? rMap.map_tile_url : '') || '');
    setStoreCatalog(rStore);
    setInstalledPlugins(rInst);
    setPopRecords(rPop);
    setInteractions(rInt);
    setOtaReleases(rOta);
  }, [setLocale]);

  useEffect(() => {
    (async () => {
      try {
        const status = await api.authStatus();
        setNeedsSetup(status.needs_setup);
        const searchParams =
          typeof window !== 'undefined' ? new URLSearchParams(window.location.search) : null;
        const hasAuthActionToken = Boolean(
          searchParams?.get('reset_token') || searchParams?.get('register_token')
        );
        if (getStoredToken() && !status.needs_setup && !hasAuthActionToken) {
          await refreshAll();
          setAuthenticated(true);
        } else {
          setAuthenticated(false);
        }
      } catch {
        setAuthenticated(false);
      } finally {
        setLoading(false);
      }
    })();
  }, [refreshAll]);

  useEffect(() => {
    if (!authenticated) return;
    if (!getStoredToken()) return;
    let disposed = false;
    let ws: WebSocket | null = null;
    let reconnectTimer: ReturnType<typeof setTimeout> | null = null;
    let refreshTimer: ReturnType<typeof setTimeout> | null = null;
    let attempt = 0;
    const pendingSlices = new Set<'devices' | 'media' | 'approvals' | 'overrides' | 'all'>();

    const flushTargetedRefresh = () => {
      const slices = new Set(pendingSlices);
      pendingSlices.clear();
      if (slices.has('all')) {
        refreshAll().catch(() => {});
        return;
      }
      if (slices.has('devices')) {
        api.listDevices().then(setDevices).catch(() => {});
        api
          .getFleetMap()
          .then((m) => setMapFeatures(m.features || []))
          .catch(() => {});
      }
      if (slices.has('media')) {
        api.listMedia().then(setMedia).catch(() => {});
      }
      if (slices.has('approvals')) {
        api.listApprovals().then(setApprovals).catch(() => {});
      }
      if (slices.has('overrides')) {
        api.listOverrides().then(setOverrides).catch(() => {});
        api.listTemplateSchedules().then(setTemplateSchedules).catch(() => {});
      }
    };

    const scheduleSliceRefresh = (
      slice: 'devices' | 'media' | 'approvals' | 'overrides' | 'all'
    ) => {
      pendingSlices.add(slice);
      if (refreshTimer) return;
      refreshTimer = setTimeout(() => {
        refreshTimer = null;
        if (!disposed) flushTargetedRefresh();
      }, 250);
    };

    const retry = () => {
      if (disposed) return;
      const delayMs = Math.min(30000, 1000 * Math.pow(2, attempt)) + Math.floor(Math.random() * 400);
      attempt = Math.min(attempt + 1, 5);
      reconnectTimer = setTimeout(connect, delayMs);
    };

    const connect = async () => {
      if (disposed || !getStoredToken()) return;
      try {
        await api.refreshBrowserReadSession();
        if (disposed || !getStoredToken()) return;
        const proto = window.location.protocol === 'https:' ? 'wss:' : 'ws:';
        ws = new WebSocket(`${proto}//${window.location.host}/api/v1/ws/dashboard`);
      } catch {
        retry();
        return;
      }
      ws.onopen = () => {
        attempt = 0;
        setWsLive(true);
      };
      ws.onclose = () => {
        setWsLive(false);
        retry();
      };
      ws.onerror = () => {
        // Closed handler handles reconnect backoff cleanly.
      };
      ws.onmessage = (ev) => {
        try {
          const msg = JSON.parse(ev.data);
          if (msg.type === 'live_frame' && msg.payload?.device_id) {
            setLiveFrames((prev) => ({
              ...prev,
              [String(msg.payload.device_id)]: msg.payload as LiveFrameEvent,
            }));
            return;
          }
          if (msg.type === 'live_stream_stopped') {
            notify(t('console.app.liveStreamEnded'));
            return;
          }
          if (msg.type === 'screenshot_updated' && msg.payload?.device_id) {
            setLiveScreenshots((prev) => ({
              ...prev,
              [String(msg.payload.device_id)]: {
                device_id: String(msg.payload.device_id),
                image_b64: String(msg.payload.image_b64 || ''),
                captured_at: String(msg.payload.captured_at || new Date().toISOString()),
              },
            }));
            return;
          }
          if (msg.type === 'device_log' && msg.payload?.device_id) {
            const devId = String(msg.payload.device_id);
            const entry: DeviceLogEntry = {
              device_id: devId,
              timestamp: String(msg.payload.timestamp || new Date().toISOString()),
              level: String(msg.payload.level || 'info'),
              source: String(msg.payload.source || 'player'),
              message: String(msg.payload.message || ''),
            };
            const sig = `${entry.timestamp}|${entry.level}|${entry.source}|${entry.message}`;
            setLiveDeviceLogs((prev) => {
              const existing = prev[devId] || [];
              if (
                existing.some(
                  (e) => `${e.timestamp}|${e.level}|${e.source}|${e.message}` === sig
                )
              ) {
                return prev;
              }
              return {
                ...prev,
                [devId]: [...existing.slice(-199), entry],
              };
            });
            return;
          }
          if (msg.type === 'transcode_updated') {
            setTranscodeRevision((r) => r + 1);
            scheduleSliceRefresh('media');
            return;
          }
          if (msg.type === 'device_location_result') {
            notify(String(msg.payload?.message || 'Rilevamento posizione non aggiornato'));
            return;
          }
          if (msg.type === 'device_location_updated') {
            notify(String(msg.payload?.message || 'Posizione display aggiornata automaticamente'));
            scheduleSliceRefresh('devices');
            return;
          }
          if (msg.type === 'emergency_alert') {
            notify(`EMERGENZA CAP: ${String(msg.payload?.headline || msg.payload?.title || 'Allerta attiva')}`);
            scheduleSliceRefresh('overrides');
            return;
          }
          if (msg.type === 'emergency_cleared') {
            notify(t('console.app.emergencyAlertEnded'));
            scheduleSliceRefresh('overrides');
            return;
          }
          if (msg.type === 'device_offline' || msg.type === 'device_online' || msg.type === 'device_pending') {
            if (msg.type === 'device_offline') {
              notify(`Dispositivo offline: ${String(msg.payload?.name || msg.payload?.device_id || 'Display')}`);
            } else if (msg.type === 'device_pending') {
              notify(t('console.app.newDeviceAwaitingApproval'));
            }
            scheduleSliceRefresh('devices');
            return;
          }
          if (msg.type === 'plugin_event') {
            const pluginId = String(msg.payload?.plugin_id || '').trim();
            const evtName = String(
              msg.payload?.name || msg.payload?.event || msg.payload?.type || 'aggiornamento'
            );
            notify(`Evento plugin${pluginId ? ` ${pluginId}` : ''}: ${evtName}`);
            return;
          }
          if (msg.type === 'trigger_fired') {
            notify(`Trigger attivato: ${String(msg.payload?.name || msg.payload?.rule_id || 'regola')}`);
            scheduleSliceRefresh('overrides');
            return;
          }
          if (msg.type === 'tamper_alert') {
            notify(t('console.app.fileTamperingDetectedOnADevice'));
            scheduleSliceRefresh('devices');
            return;
          }
          if (msg.type === 'approval_created') {
            notify(t('console.app.newApprovalRequest'));
            scheduleSliceRefresh('approvals');
            return;
          }
          if (msg.type === 'agents_updated' || msg.type === 'agent_changeset_updated') {
            setAgentsRevision((prev) => prev + 1);
            if (msg.type === 'agent_changeset_updated') {
              scheduleSliceRefresh('all');
            }
            return;
          }
          if (msg.type === 'queue_updated') {
            setQueueRevision((prev) => prev + 1);
            return;
          }
          if (msg.type === 'menu_updated') {
            setMenuRevision((prev) => prev + 1);
            return;
          }
          if (msg.type === 'qr_updated') {
            setQrRevision((prev) => prev + 1);
            return;
          }
          if (msg.type === 'weather_updated') {
            setWeatherRevision((prev) => prev + 1);
            return;
          }
          if (msg.type === 'airport_updated') {
            setAirportRevision((prev) => prev + 1);
            return;
          }
          if (msg.type === 'train_updated') {
            setTrainRevision((prev) => prev + 1);
            return;
          }
          if (msg.type === 'ai_updated') {
            setAiRevision((prev) => prev + 1);
            return;
          }
          if (
            msg.type === 'ops_sheets_updated' ||
            msg.type === 'ops_room_updated' ||
            msg.type === 'ops_reviews_updated' ||
            msg.type === 'emergency_alert' ||
            msg.type === 'emergency_cleared'
          ) {
            setOpsRevision((prev) => prev + 1);
            return;
          }
          scheduleSliceRefresh('all');
        } catch {
          // Ignore malformed frame
        }
      };
    };

    void connect();
    const refreshGrant = () => {
      if (getStoredToken()) void api.refreshBrowserReadSession().catch(() => {});
    };
    const grantTimer = setInterval(refreshGrant, 2 * 60 * 1000);
    document.addEventListener('visibilitychange', refreshGrant);
    return () => {
      disposed = true;
      clearInterval(grantTimer);
      document.removeEventListener('visibilitychange', refreshGrant);
      if (reconnectTimer) clearTimeout(reconnectTimer);
      if (refreshTimer) clearTimeout(refreshTimer);
      ws?.close();
    };
  }, [authenticated, workspace?.id, notify, refreshAll]);

  const effectiveUIMode = currentUser?.ui_mode || workspace?.ui_mode || 'pro';

  const toggleUIMode = async () => {
    const nextMode = effectiveUIMode === 'easy' ? 'pro' : 'easy';
    try {
      const res = await api.updateAuthMe({ ui_mode: nextMode });
      setCurrentUser(res.user);
    } catch {
      if (workspace) {
        const updated = await api.updateWorkspace({ ui_mode: nextMode });
        setWorkspace(updated);
      }
    }
    setTab(current => current === 'playlists' || current === 'studio' ? current : nextMode === 'easy' ? 'easy' : 'overview');
  };

  if (loading) {
    return (
      <div className="min-h-screen flex flex-col items-center justify-center gap-3 bg-slate-950 text-slate-300 text-sm">
        <WhySignageLogo
          variant="full"
          className="h-16 w-auto max-w-full"
        />
        <span>{t('app.loading')}</span>
      </div>
    );
  }

  if (!authenticated) {
    return (
      <AuthView
        needsSetup={needsSetup}
        onAuthenticated={async () => {
          setNeedsSetup(false);
          await refreshAll();
          setAuthenticated(true);
        }}
      />
    );
  }

  const can = (perm: string) =>
    currentPermissions.includes('*') || currentPermissions.includes(perm);
  const canPreview = can('devices.preview');
  const canStream = can('devices.stream');
  const canShell = can('devices.shell');

  const isEasy = effectiveUIMode === 'easy';

  type NavItem = { id: Tab; label: string; icon: React.ReactNode; visible?: boolean };
  const rawNavGroups: Array<{ group: string; items: NavItem[] }> = isEasy
    ? [
        {
          group: t('nav.group.easy'),
          items: [
            {
              id: 'easy',
              label: t('nav.easy'),
              icon: <Sparkles className="w-4 h-4" />,
              visible: can('devices.read') || can('media.read') || can('playlists.read'),
            },
            {
              id: 'devices',
              label: t('nav.devices'),
              icon: <Monitor className="w-4 h-4" />,
              visible: can('devices.read'),
            },
            {
              id: 'playlists',
              label: t('nav.playlists'),
              icon: <ListVideo className="w-4 h-4" />,
              visible: can('playlists.read'),
            },
            {
              id: 'media',
              label: t('nav.media'),
              icon: <Film className="w-4 h-4" />,
              visible: can('media.read'),
            },
            {
              id: 'radio',
              label: t('nav.radio'),
              icon: <Radio className="w-4 h-4" />,
              visible: can('devices.read'),
            },
            {
              id: 'queue',
              label: t('nav.queue'),
              icon: <Ticket className="w-4 h-4" />,
              visible: can('queue.read') || can('devices.read'),
            },
            {
              id: 'menu',
              label: t('nav.menu'),
              icon: <UtensilsCrossed className="w-4 h-4" />,
              visible: can('menu.read') || can('devices.read'),
            },
            {
              id: 'qrhub',
              label: t('nav.qrhub'),
              icon: <QrCode className="w-4 h-4" />,
              visible: can('qr.read') || can('devices.read'),
            },
            {
              id: 'weather',
              label: t('nav.weather'),
              icon: <CloudSun className="w-4 h-4" />,
              visible: can('weather.read') || can('devices.read'),
            },
            {
              id: 'airport',
              label: t('nav.airport'),
              icon: <Plane className="w-4 h-4" />,
              visible: can('airport.read') || can('devices.read'),
            },
            {
              id: 'train',
              label: t('nav.train'),
              icon: <TrainFront className="w-4 h-4" />,
              visible: can('train.read') || can('devices.read'),
            },
            {
              id: 'aistudio',
              label: t('nav.aistudio'),
              icon: <Wand2 className="w-4 h-4" />,
              visible: can('ai.use') || can('media.write') || can('devices.read'),
            },
            {
              id: 'opssuite',
              label: t('nav.opssuite'),
              icon: <SlidersHorizontal className="w-4 h-4" />,
              visible: can('ops.read') || can('devices.read'),
            },
            {
              id: 'advsuite',
              label: t('nav.advsuite'),
              icon: <Sparkles className="w-4 h-4" />,
              visible: can('ops.read') || can('devices.read'),
            },
          ],
        },
      ]
    : [
        {
          group: t('nav.group.operations'),
          items: [
            {
              id: 'overview',
              label: t('nav.overview'),
              icon: <LayoutDashboard className="w-4 h-4" />,
              visible: can('devices.read'),
            },
            {
              id: 'devices',
              label: t('nav.devices'),
              icon: <Monitor className="w-4 h-4" />,
              visible: can('devices.read'),
            },
            {
              id: 'map',
              label: t('nav.map'),
              icon: <MapPin className="w-4 h-4" />,
              visible: can('devices.read'),
            },
          ],
        },
        {
          group: t('nav.group.content'),
          items: [
            {
              id: 'media',
              label: t('nav.media'),
              icon: <Film className="w-4 h-4" />,
              visible: can('media.read'),
            },
            {
              id: 'playlists',
              label: t('nav.playlists'),
              icon: <ListVideo className="w-4 h-4" />,
              visible: can('playlists.read'),
            },
            {
              id: 'templates',
              label: t('nav.templates'),
              icon: <LayoutTemplate className="w-4 h-4" />,
              visible: can('templates.read'),
            },
            {
              id: 'overrides',
              label: t('nav.overrides'),
              icon: <Clock className="w-4 h-4" />,
              visible: can('templates.read'),
            },
          ],
        },
        {
          group: t('nav.group.modules'),
          items: [
            {
              id: 'wayfinder',
              label: t('nav.wayfinder'),
              icon: <Compass className="w-4 h-4" />,
              visible: can('templates.read'),
            },
            {
              id: 'videowall',
              label: t('nav.videowall'),
              icon: <Grid className="w-4 h-4" />,
              visible: can('templates.read'),
            },
            {
              id: 'databound',
              label: t('nav.databound'),
              icon: <Database className="w-4 h-4" />,
              visible: can('playlists.read'),
            },
            {
              id: 'triggers',
              label: t('nav.triggers'),
              icon: <Zap className="w-4 h-4" />,
              visible: can('templates.read') || can('workspace.manage'),
            },
            {
              id: 'radio',
              label: t('nav.radio'),
              icon: <Radio className="w-4 h-4" />,
              visible: can('devices.read'),
            },
            {
              id: 'queue',
              label: t('nav.queue'),
              icon: <Ticket className="w-4 h-4" />,
              visible: can('queue.read') || can('devices.read'),
            },
            {
              id: 'menu',
              label: t('nav.menu'),
              icon: <UtensilsCrossed className="w-4 h-4" />,
              visible: can('menu.read') || can('devices.read'),
            },
            {
              id: 'qrhub',
              label: t('nav.qrhub'),
              icon: <QrCode className="w-4 h-4" />,
              visible: can('qr.read') || can('devices.read'),
            },
            {
              id: 'weather',
              label: t('nav.weather'),
              icon: <CloudSun className="w-4 h-4" />,
              visible: can('weather.read') || can('devices.read'),
            },
            {
              id: 'airport',
              label: t('nav.airport'),
              icon: <Plane className="w-4 h-4" />,
              visible: can('airport.read') || can('devices.read'),
            },
            {
              id: 'train',
              label: t('nav.train'),
              icon: <TrainFront className="w-4 h-4" />,
              visible: can('train.read') || can('devices.read'),
            },
            {
              id: 'aistudio',
              label: t('nav.aistudio'),
              icon: <Wand2 className="w-4 h-4" />,
              visible: can('ai.use') || can('media.write') || can('devices.read'),
            },
            {
              id: 'opssuite',
              label: t('nav.opssuite'),
              icon: <SlidersHorizontal className="w-4 h-4" />,
              visible: can('ops.read') || can('devices.read'),
            },
            {
              id: 'advsuite',
              label: t('nav.advsuite'),
              icon: <Sparkles className="w-4 h-4" />,
              visible: can('ops.read') || can('devices.read'),
            },
            {
              id: 'plugins',
              label: t('nav.plugins'),
              icon: <Package className="w-4 h-4" />,
              visible: can('plugins.manage'),
            },
          ],
        },
        {
          group: t('nav.group.system'),
          items: [
            {
              id: 'analytics',
              label: t('nav.analytics'),
              icon: <BarChart3 className="w-4 h-4" />,
              visible: can('analytics.read') || can('ota.manage') || can('system.update'),
            },
            {
              id: 'governance',
              label: t('nav.governance'),
              icon: <Shield className="w-4 h-4" />,
              visible:
                can('approvals.review') || can('users.manage') || can('workspace.manage'),
            },
            {
              id: 'agents',
              label: t('nav.agents'),
              icon: <Bot className="w-4 h-4" />,
              visible: can('agents.manage') || can('workspace.manage'),
            },
          ],
        },
      ];

  rawNavGroups[0].items.push({ id: 'studio', label: locale === 'it' ? 'Studio schermi' : 'Screen studio',
    icon: <Sparkles className="w-4 h-4" />, visible: studioTools(can,isEasy).length > 0 });
  const navGroups = rawNavGroups
    .map((grp) => ({ ...grp, items: grp.items.filter((item) => item.visible !== false) }))
    .filter((grp) => grp.items.length > 0);

  const navItems = navGroups.flatMap((g) => g.items);
  const effectiveTab: Tab =
    navItems.length === 0 || navItems.some((item) => item.id === tab) ? tab : navItems[0].id;
  const activeNavItem = navItems.find((item) => item.id === effectiveTab);
  const approvedDevicesCount = devices.filter((d) => d.pairing_status === 'approved').length;
  const onlineDevicesCount = devices.filter(
    (d) => d.pairing_status === 'approved' && d.status === 'online'
  ).length;
  const pendingDevicesCount = devices.filter((d) => d.pairing_status === 'pending').length;

  const mobileItems = navItems.filter(item =>
    ['easy', 'overview', 'devices', 'media', 'playlists'].includes(item.id)
  );
  function navigate(id: Tab) {
    setSettingsOpen(false);
    setTab(id);
    window.scrollTo({ top: 0 });
    mainTitle.current?.focus({ preventScroll: true });
  }

  const customPrimaryColor =
    branding?.primary_color && branding.primary_color.toLowerCase() !== '#6366f1'
      ? branding.primary_color
      : undefined;

  return (
    <div
      className="min-h-screen bg-slate-950 text-slate-100 flex flex-col"
      style={
        customPrimaryColor
          ? ({
              '--ws-accent': customPrimaryColor,
              '--ws-accent-hover': customPrimaryColor,
            } as React.CSSProperties)
          : undefined
      }
    >
      <header className="sticky top-0 z-30 border-b ws-chrome backdrop-blur-md px-4 lg:px-6 py-2.5">
        <div className="w-full flex items-center justify-between gap-3">
          <div className="flex flex-1 items-center gap-2 min-w-0">
            <WhySignageLogo
              variant="icon"
              customLogoUrl={branding?.logo_url}
              alt={branding?.brand_name || 'WhySignage'}
              className="h-9 w-9 rounded-lg border border-slate-700/80 shrink-0"
              style={customPrimaryColor ? { borderColor: customPrimaryColor } : undefined}
            />
            <div className="min-w-0">
              <div className="font-semibold text-sm sm:text-base text-white leading-tight truncate">
                {branding?.brand_name && branding.brand_name !== 'WhySignage' ? branding.brand_name : workspace?.name || 'WhySignage'}
              </div>
              <div className="flex items-center gap-2 text-[11px] text-slate-400 mt-0.5 overflow-hidden">
                <span className="inline-flex items-center gap-1.5 font-medium">
                  <span className={`h-2 w-2 rounded-full ${wsLive ? 'bg-emerald-400' : 'bg-amber-400'}`} />
                  <span className={wsLive ? 'text-emerald-300' : 'text-amber-300'}>
                    {wsLive ? t('ws.live') : t('ws.reconnecting')}
                  </span>
                </span>
                {workspace?.server_id && (
                  <>
                    <span className="text-slate-400">•</span>
                    <span className="font-mono text-slate-400 truncate">{workspace.server_id}</span>
                  </>
                )}
              </div>
            </div>
          </div>

          <div className="flex shrink-0 items-center gap-2">
            <SectionFinder<Tab> groups={navGroups} current={effectiveTab} onChoose={navigate} />
            <div ref={settingsRef}>
              <button type="button" className="rounded-lg border border-slate-700 p-2 text-slate-200 lg:hidden"
                aria-label={t('console.settings')} aria-expanded={settingsOpen} aria-controls="console-settings"
                onClick={() => setSettingsOpen(value => !value)}>
                <Settings2 className="size-4" />
              </button>
              <div id="console-settings"
                className={`${settingsOpen ? 'flex' : 'hidden'} absolute end-3 top-full max-h-[75dvh] w-64 max-w-[90vw] flex-col gap-3 overflow-y-auto rounded-xl border border-slate-700 bg-[var(--ws-panel)] p-4 shadow-xl lg:static lg:flex lg:w-auto lg:flex-row lg:flex-wrap lg:items-center lg:gap-2 lg:overflow-visible lg:border-0 lg:bg-transparent lg:p-0 lg:shadow-none`}>
                <ThemeSwitcher compact />

                {managedBilling &&
                  !(branding?.domain && typeof window !== 'undefined' && window.location.hostname.toLowerCase() === branding.domain.toLowerCase()) &&
                  (currentUser?.role === 'admin' || currentUser?.role === 'super_admin') && (
                    <a href="/cloud/billing" className="rounded-lg border border-slate-700 bg-[var(--ws-panel)] px-3 py-1.5 text-xs font-semibold text-slate-100 hover:border-blue-500/60">
                      {t('app.cloudBilling')}
                    </a>
                  )}

                {managedBranding &&
                  !(branding?.domain && typeof window !== 'undefined' && window.location.hostname.toLowerCase() === branding.domain.toLowerCase()) &&
                  (currentUser?.role === 'admin' || currentUser?.role === 'super_admin') && (
                    <a href="/cloud/branding" className="rounded-lg border border-slate-700 bg-[var(--ws-panel)] px-3 py-1.5 text-xs font-semibold text-slate-100 hover:border-blue-500/60">
                      {t('app.cloudWhiteLabel')}
                    </a>
                  )}

                <select
                  aria-label={t('app.language')}
                  value={locale}
                  onChange={(e) => setLocale(e.target.value as LocaleCode)}
                  className="rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-2.5 py-1.5 text-xs font-medium text-slate-200 hover:border-slate-600 transition-colors"
                >
                  {SUPPORTED_LOCALES.map((loc) => (
                    <option key={loc.code} value={loc.code}>
                      {loc.shortLabel}
                    </option>
                  ))}
                </select>

                <button
                  onClick={() => { setSettingsOpen(false); void toggleUIMode(); }}
                  className="inline-flex items-center gap-1.5 rounded-lg border border-slate-700 bg-[var(--ws-panel)] hover:border-blue-500/60 hover:bg-[var(--ws-elevated)] px-3 py-1.5 text-xs font-semibold text-slate-100 transition-colors"
                >
                  {isEasy ? <Wrench className="w-3.5 h-3.5 text-blue-400" /> : <Sparkles className="w-3.5 h-3.5 text-emerald-400" />}
                  {isEasy ? t('mode.toPro') : t('mode.toEasy')}
                </button>

              </div>
            </div>
            {currentUser && (
              <button
                type="button"
                aria-label={t('app.profile')}
                onClick={() => setProfileOpen(true)}
                className="inline-flex items-center gap-1.5 rounded-lg border border-slate-700 bg-[var(--ws-recessed)] hover:border-blue-500/60 px-2.5 py-1.5 text-xs font-medium text-slate-200 transition-colors"
                title={currentUser.email}
              >
                <UserIcon className="w-3.5 h-3.5 text-blue-400" />
                <span className="hidden xl:inline max-w-[8rem] truncate">
                  {currentUser.name || currentUser.email}
                </span>
              </button>
            )}

            <button
              onClick={() => {
                initializedTabRef.current = false;
                syncedUserLocaleRef.current = null;
                setStoredToken(null);
                setAuthenticated(false);
                void api.clearBrowserReadSession().catch(() => {});
              }}
              className="rounded-lg border border-slate-800 bg-[var(--ws-recessed)] hover:border-slate-700 hover:text-white p-2 text-slate-400 transition-colors"
              title={t('auth.signOut')}
              aria-label={t('auth.signOut')}
            >
              <LogOut className="w-4 h-4" />
            </button>
          </div>
        </div>
      </header>

      <div className="flex-1 w-full flex flex-col lg:flex-row gap-6 px-3 sm:px-5 lg:px-6 py-4 pb-24 lg:pb-8">
        <aside className="sticky top-20 hidden max-h-[calc(100dvh-6rem)] w-56 shrink-0 flex-col gap-5 overflow-y-auto overscroll-contain px-1 pb-4 lg:flex">
          {navGroups.map((grp) => (
            <div key={grp.group} className="space-y-1">
              {!isEasy && (
                <div className="px-3 pb-1 text-xs font-semibold text-slate-400">
                  {grp.group}
                </div>
              )}
              {grp.items.map((item) => {
                const active = effectiveTab === item.id;
                return (
                  <button
                    key={item.id}
                    onClick={() => navigate(item.id)}
                    aria-current={active ? 'page' : undefined}
                    className={`w-full flex items-center justify-between gap-2 rounded-lg px-3 py-2 text-sm font-medium transition-colors ${
                      active
                        ? 'bg-blue-600/15 text-white border border-blue-500/40'
                        : 'text-slate-400 border border-transparent hover:bg-[var(--ws-panel)] hover:text-slate-100'
                    }`}
                  >
                    <span className="flex items-center gap-2.5 min-w-0 text-start">
                      <span className={active ? 'text-blue-400' : 'text-slate-400'}>
                        {item.icon}
                      </span>
                      <span>{item.label}</span>
                    </span>
                    {item.id === 'devices' && pendingDevicesCount > 0 && (
                      <span className="rounded-full bg-amber-500/20 border border-amber-500/40 px-1.5 py-0.5 text-[10px] font-semibold text-amber-300 ws-kpi-num">
                        {pendingDevicesCount}
                      </span>
                    )}
                  </button>
                );
              })}
            </div>
          ))}
        </aside>

        <main className="flex-1 min-w-0 space-y-5">
          <div className="flex flex-col sm:flex-row sm:items-center sm:justify-between gap-2 pb-3 border-b border-slate-800/80">
            <h1 ref={mainTitle} tabIndex={-1} className="text-xl sm:text-2xl font-semibold text-white tracking-tight outline-none">
              {activeNavItem?.label || 'WhySignage'}
            </h1>
            <div className="flex flex-wrap items-center gap-2 text-xs text-slate-400 ws-kpi-num">
              <span className="inline-flex items-center gap-1.5 rounded-full border border-slate-800 bg-[var(--ws-panel)] px-2.5 py-1">
                <span className="h-1.5 w-1.5 rounded-full bg-emerald-400" />
                <span>
                  {onlineDevicesCount}/{approvedDevicesCount} {t('app.screensOnline')}
                </span>
              </span>
              {pendingDevicesCount > 0 && (
                <span className="inline-flex items-center gap-1 rounded-full border border-amber-500/35 bg-amber-500/10 px-2.5 py-1 text-amber-300 font-medium">
                  {pendingDevicesCount} {t('app.pending')}
                </span>
              )}
            </div>
          </div>
          {effectiveTab === 'easy' && (
            <EasyModeView devices={devices} media={media} onRefresh={refreshAll} onNotify={notify} />
          )}
          {effectiveTab === 'overview' && (
            <OverviewView
              workspace={workspace}
              devices={devices}
              auditLogs={auditLogs}
              overrides={overrides}
              onGoDevices={() => navigate('devices')}
              onRefresh={refreshAll}
              onNotify={notify}
            />
          )}
          {effectiveTab === 'studio' && workspace?.id && (
            <Studio key={workspace.id + ':' + currentUser?.id} workspace={workspace.id}
              devices={devices} media={media} templates={templates} playlists={playlists}
              schedules={templateSchedules} refresh={refreshAll} can={can} easy={isEasy} it={locale==='it'} />
          )}
          {effectiveTab === 'devices' && (
            <DevicesView
              workspace={workspace}
              devices={devices}
              groups={groups}
              templates={templates}
              playlists={playlists}
              tokens={tokens}
              canPreview={canPreview}
              canStream={canStream}
              canShell={canShell}
              permissions={currentPermissions}
              liveScreenshots={liveScreenshots}
              liveFrames={liveFrames}
              liveLogsByDevice={liveDeviceLogs}
              onRefresh={refreshAll}
              onNotify={notify}
            />
          )}
          {effectiveTab === 'map' && (
            <FleetMapView
              features={mapFeatures}
              mapTileUrl={mapTileUrl}
              canPreview={canPreview}
              canStream={canStream}
              liveScreenshots={liveScreenshots}
              liveFrames={liveFrames}
              onRefresh={refreshAll}
              onNotify={notify}
            />
          )}
          {effectiveTab === 'templates' && (
            <TemplateEditorView
              templates={templates}
              playlists={playlists}
              devices={devices}
              groups={groups}
              roles={roles}
              currentUser={currentUser}
              media={media}
              dataSources={dataSources}
              wayfinderBuildings={wayfinderBuildings}
              onRefresh={refreshAll}
              onNotify={notify}
            />
          )}
          {effectiveTab === 'playlists' && (
            <PlaylistsView
              uiMode={effectiveUIMode}
              playlists={playlists}
              media={media}
              dataSources={dataSources}
              wayfinderBuildings={wayfinderBuildings}
              installedPlugins={installedPlugins}
              onRefresh={refreshAll}
              onNotify={notify}
            />
          )}
          {effectiveTab === 'overrides' && (
            <OverridesView
              overrides={overrides}
              media={media}
              templates={templates}
              devices={devices}
              templateSchedules={templateSchedules}
              onRefresh={refreshAll}
              onNotify={notify}
            />
          )}
          {effectiveTab === 'media' && (
            <MediaView
              uiMode={effectiveUIMode}
              media={media}
              playlists={playlists}
              templates={templates}
              transcodeRevision={transcodeRevision}
              canApproveMedia={can('approvals.review')}
              onRefresh={refreshAll}
              onNotify={notify}
            />
          )}
          {effectiveTab === 'governance' && (
            <GovernanceView
              workspace={workspace}
              roles={roles}
              allPermissions={allPermissions}
              groups={groups}
              users={users}
              approvals={approvals}
              webhooks={webhooks}
              onRefresh={refreshAll}
              onNotify={notify}
            />
          )}
          {effectiveTab === 'plugins' && (
            <>
              {installedPlugins.some(p=>p.id==='com.whysignage.matchday'&&p.enabled&&p.verified_official) && <MatchdayControl />}
              <PluginStoreView
              catalog={storeCatalog}
              installed={installedPlugins}
              groups={groups}
              permissions={currentPermissions}
              onRefresh={refreshAll}
              onNotify={notify}
              />
            </>
          )}
          {effectiveTab === 'analytics' && (
            <AnalyticsOtaView
              popRecords={popRecords}
              interactions={interactions}
              otaReleases={otaReleases}
              devices={devices}
              groups={groups}
              media={media}
              permissions={currentPermissions}
              isCloudHost={managedBilling || managedBranding}
              onRefresh={refreshAll}
              onNotify={notify}
            />
          )}
          {effectiveTab === 'wayfinder' && <WayfinderEditorView />}
          {effectiveTab === 'triggers' && (
            <TriggersIntegrationsView uiMode={effectiveUIMode} devices={devices} media={media} />
          )}
          {effectiveTab === 'videowall' && (
            <VideowallView
              devices={devices}
              playlists={playlists}
              media={media}
              templates={templates}
              dataSources={dataSources}
              onNotify={notify}
              onRefresh={refreshAll}
            />
          )}
          {effectiveTab === 'databound' && <DataBoundView onNotify={notify} onRefresh={refreshAll} />}
          {effectiveTab === 'radio' && (
            <AudioRadioView
              devices={devices}
              media={media}
              onRefresh={refreshAll}
              onNotify={notify}
            />
          )}
          {effectiveTab === 'queue' && (
            <QueueView
              refreshSignal={queueRevision}
              onRefresh={refreshAll}
              onNotify={notify}
            />
          )}
          {effectiveTab === 'menu' && (
            <MenuView
              media={media}
              refreshSignal={menuRevision}
              onRefresh={refreshAll}
              onNotify={notify}
            />
          )}
          {effectiveTab === 'qrhub' && (
            <QRHubView
              uiMode={effectiveUIMode}
              playlists={playlists}
              refreshSignal={qrRevision}
              onRefresh={refreshAll}
              onNotify={notify}
            />
          )}
          {effectiveTab === 'weather' && (
            <WeatherView
              refreshSignal={weatherRevision}
              onRefresh={refreshAll}
              onNotify={notify}
            />
          )}
          {effectiveTab === 'airport' && (
            <AirportFidsView
              refreshSignal={airportRevision}
              onRefresh={refreshAll}
              onNotify={notify}
            />
          )}
          {effectiveTab === 'train' && (
            <TrainFidsView
              uiMode={effectiveUIMode}
              refreshSignal={trainRevision}
              onRefresh={refreshAll}
              onNotify={notify}
            />
          )}
          {effectiveTab === 'aistudio' && (
            <AIStudioView
              media={media}
              playlists={playlists}
              uiMode={effectiveUIMode}
              canManage={can('ai.manage') || can('workspace.manage')}
              refreshSignal={aiRevision}
              onRefresh={refreshAll}
              onNotify={notify}
            />
          )}
          {effectiveTab === 'opssuite' && (
            <OperationalSuiteView
              devices={devices}
              playlists={playlists}
              uiMode={effectiveUIMode}
              canManage={can('workspace.manage')}
              refreshSignal={opsRevision}
              onRefresh={refreshAll}
              onNotify={notify}
            />
          )}
          {effectiveTab === 'advsuite' && (
            <AdvancedSuiteView
              devices={devices}
              playlists={playlists}
              uiMode={effectiveUIMode}
              canManage={can('workspace.manage')}
              refreshSignal={opsRevision}
              onRefresh={refreshAll}
              onNotify={notify}
            />
          )}
          {effectiveTab === 'agents' && (
            <AgentsView
              groups={groups}
              refreshSignal={agentsRevision}
              onRefresh={refreshAll}
              onNotify={notify}
            />
          )}
          {branding?.brand_name && branding.brand_name !== 'WhySignage' && !branding.hide_powered_by && (
            <footer className="pt-4 border-t border-slate-800/60 text-right text-[11px] text-slate-400">
              Powered by WhySignage
            </footer>
          )}
        </main>
      </div>

      {mobileItems.length > 0 && (
        <nav className="lg:hidden fixed bottom-0 inset-x-0 z-30 border-t ws-chrome backdrop-blur-md flex gap-1 px-2 pt-1.5 pb-[max(0.375rem,env(safe-area-inset-bottom))]">
          {mobileItems.map(item => (
            <button type="button" key={item.id} onClick={() => navigate(item.id)}
              aria-current={effectiveTab === item.id ? 'page' : undefined}
              className="flex min-w-0 flex-1 flex-col items-center gap-1 rounded-lg px-1 py-2 text-xs text-slate-400 aria-[current=page]:bg-blue-600/10 aria-[current=page]:font-semibold aria-[current=page]:text-blue-400">
              {item.icon}
              <span className="w-full truncate">{item.label}</span>
            </button>
          ))}
        </nav>
      )}

      <div role="region" aria-label={t('console.app.notifications')}>
        <div role="status" aria-live="polite" aria-atomic="true" className="sr-only">
          {toast}
        </div>
        {toast && (
          <div
            onMouseEnter={() => {
              toastPausedRef.current = true;
              if (toastTimerRef.current !== null) {
                clearTimeout(toastTimerRef.current);
                toastTimerRef.current = null;
              }
            }}
            onMouseLeave={() => {
              toastPausedRef.current = false;
              scheduleToastDismiss(toast);
            }}
            onFocus={() => {
              toastPausedRef.current = true;
              if (toastTimerRef.current !== null) {
                clearTimeout(toastTimerRef.current);
                toastTimerRef.current = null;
              }
            }}
            onBlur={(ev) => {
              if (!ev.currentTarget.contains(ev.relatedTarget as Node | null)) {
                toastPausedRef.current = false;
                scheduleToastDismiss(toast);
              }
            }}
            className="fixed bottom-20 lg:bottom-6 end-4 max-w-[calc(100vw-2rem)] z-50 flex items-center gap-2.5 rounded-xl border border-blue-500/40 bg-[var(--ws-panel)] px-4 py-2.5 text-xs font-semibold text-white shadow-2xl"
          >
            <span>{toast}</span>
            <button
              type="button"
              aria-label={t('console.app.dismissNotification')}
              onClick={dismissToast}
              className="rounded-md p-1 text-slate-400 hover:bg-slate-800 hover:text-white"
            >
              <X className="w-3.5 h-3.5" />
            </button>
          </div>
        )}
      </div>

      {profileOpen && currentUser && (
        <ProfileModal
          user={currentUser}
          permissions={currentPermissions}
          onClose={() => setProfileOpen(false)}
          onUpdated={(u) => {
            setCurrentUser(u);
            const normLoc = normalizeLocaleCode(u.locale);
            if (normLoc) {
              setLocale(normLoc);
            }
          }}
          onNotify={notify}
        />
      )}
    </div>
  );
};

export const App: React.FC = () => (
  <ThemeProvider>
    <I18nProvider>
      <AppInner />
    </I18nProvider>
  </ThemeProvider>
);

export default App;
