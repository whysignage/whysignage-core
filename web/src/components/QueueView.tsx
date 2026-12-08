import React, { useCallback, useEffect, useMemo, useState } from 'react';
import {
  ArrowRightLeft,
  BarChart3,
  Calendar,
  CheckCircle2,
  Copy,
  Download,
  ExternalLink,
  ListPlus,
  Megaphone,
  Monitor,
  Play,
  Plus,
  Printer,
  QrCode,
  RotateCcw,
  Settings,
  Ticket,
  Trash2,
  UserX,
  Users,
} from 'lucide-react';
import { QRCodeSVG } from 'qrcode.react';
import { api } from '../api';
import { SUPPORTED_LOCALES, useI18n } from '../i18n';
import { QueueBookingPanel } from './QueueBookingPanel';
import type {
  QueueAnalytics,
  QueueCounter,
  QueueLocation,
  QueueLocationDetail,
  QueueLocationStatus,
  QueueService,
  QueueTicket,
} from '../types';

interface QueueViewProps {
  refreshSignal?: number;
  onRefresh: () => Promise<void> | void;
  onNotify: (msg: string) => void;
}

type QueueTab = 'desk' | 'bookings' | 'display' | 'config' | 'analytics';

function fmtDuration(sec: number): string {
  if (!sec || sec <= 0) return '0s';
  if (sec < 60) return `${sec}s`;
  const m = Math.floor(sec / 60);
  const s = sec % 60;
  return s > 0 ? `${m}m ${s}s` : `${m}m`;
}

export const QueueView: React.FC<QueueViewProps> = ({
  refreshSignal = 0,
  onRefresh,
  onNotify,
}) => {
  const { locale, t } = useI18n();
  const [subTab, setSubTab] = useState<QueueTab>('desk');
  const [locations, setLocations] = useState<QueueLocation[]>([]);
  const [selectedLocId, setSelectedLocId] = useState<string>('');
  const [detail, setDetail] = useState<QueueLocationDetail | null>(null);
  const [analytics, setAnalytics] = useState<QueueAnalytics | null>(null);
  const [selectedCounterId, setSelectedCounterId] = useState<string>('');
  const [serviceFilterId, setServiceFilterId] = useState<string>('');
  const [loading, setLoading] = useState<boolean>(true);

  // Manual ticket issue form
  const [manualServiceId, setManualServiceId] = useState<string>('');
  const [manualName, setManualName] = useState<string>('');
  const [manualNote, setManualNote] = useState<string>('');
  const [transferTargetId, setTransferTargetId] = useState<string>('');

  // Create location form
  const [newLocOpen, setNewLocOpen] = useState<boolean>(false);
  const [newLocName, setNewLocName] = useState<string>('');
  const [newLocSlug, setNewLocSlug] = useState<string>('');

  // Edit location draft
  const [locDraft, setLocDraft] = useState<Partial<QueueLocation>>({});

  // Add service form
  const [newSvcCode, setNewSvcCode] = useState<string>('B');
  const [newSvcName, setNewSvcName] = useState<string>('');
  const [newSvcColor, setNewSvcColor] = useState<string>('#10b981');
  const [newSvcPriority, setNewSvcPriority] = useState<number>(0);
  const [newSvcEstSec, setNewSvcEstSec] = useState<number>(240);

  // Add counter form
  const [newCntCode, setNewCntCode] = useState<string>('2');
  const [newCntName, setNewCntName] = useState<string>('');
  const [newCntServices, setNewCntServices] = useState<string[]>([]);

  // Analytics filter
  const [dateFrom, setDateFrom] = useState<string>('');
  const [dateTo, setDateTo] = useState<string>('');

  const loadLocations = useCallback(async () => {
    try {
      const list = await api.listQueueLocations();
      setLocations(list);
      setSelectedLocId((prev) => {
        if (prev && list.some((l) => l.id === prev)) return prev;
        return list[0]?.id || '';
      });
    } catch (err) {
      onNotify((err as Error).message);
    } finally {
      setLoading(false);
    }
  }, [onNotify]);

  const loadDetail = useCallback(async () => {
    if (!selectedLocId) {
      setDetail(null);
      return;
    }
    try {
      const d = await api.getQueueLocation(selectedLocId);
      setDetail(d);
      setLocDraft(d.location);
      setSelectedCounterId((prev) =>
        prev && d.counters.some((c) => c.id === prev) ? prev : d.counters[0]?.id || ''
      );
      setManualServiceId((prev) =>
        prev && d.services.some((s) => s.id === prev) ? prev : d.services[0]?.id || ''
      );
      setTransferTargetId((prev) =>
        prev && d.services.some((s) => s.id === prev) ? prev : d.services[0]?.id || ''
      );
    } catch (err) {
      onNotify((err as Error).message);
    }
  }, [selectedLocId, onNotify]);

  const loadAnalytics = useCallback(async () => {
    if (!selectedLocId) {
      setAnalytics(null);
      return;
    }
    try {
      const a = await api.getQueueAnalytics(selectedLocId, {
        from: dateFrom || undefined,
        to: dateTo || undefined,
      });
      setAnalytics(a);
    } catch (err) {
      onNotify((err as Error).message);
    }
  }, [selectedLocId, dateFrom, dateTo, onNotify]);

  useEffect(() => {
    void loadLocations();
  }, [loadLocations, refreshSignal]);

  useEffect(() => {
    void loadDetail();
  }, [loadDetail, refreshSignal]);

  useEffect(() => {
    if (subTab === 'analytics') {
      void loadAnalytics();
    }
  }, [subTab, loadAnalytics, refreshSignal]);

  const selectedCounter: QueueCounter | undefined = useMemo(
    () => detail?.counters.find((c) => c.id === selectedCounterId) || detail?.counters[0],
    [detail, selectedCounterId]
  );

  const currentCounterTicket: QueueTicket | undefined = useMemo(() => {
    if (!selectedCounter) return undefined;
    if (selectedCounter.current_ticket) return selectedCounter.current_ticket;
    if (!selectedCounter.current_ticket_id) return undefined;
    return detail?.active_tickets.find((tkt) => tkt.id === selectedCounter.current_ticket_id);
  }, [detail, selectedCounter]);

  const origin = useMemo(() => {
    const base = detail?.location.public_base_url?.trim();
    if (base) return base.replace(/\/+$/, '');
    return typeof window !== 'undefined' ? window.location.origin : '';
  }, [detail]);

  const joinUrl = detail ? `${origin}/queue/join/${encodeURIComponent(detail.location.slug)}` : '';
  const boardUrl = detail ? `${origin}/queue/board/${encodeURIComponent(detail.location.slug)}` : '';
  const boardCompactUrl = detail ? `${boardUrl}?layout=compact` : '';

  const filteredWaiting = useMemo(() => {
    const list = detail?.waiting_tickets || [];
    if (!serviceFilterId) return list;
    return list.filter((item) => item.service_id === serviceFilterId);
  }, [detail, serviceFilterId]);

  const handleCreateLocation = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!newLocName.trim()) return;
    try {
      const created = await api.createQueueLocation({
        name: newLocName.trim(),
        slug: newLocSlug.trim() || undefined,
        default_locale: locale,
        voice_locale: locale,
        seed_defaults: true,
      });
      setNewLocName('');
      setNewLocSlug('');
      setNewLocOpen(false);
      await loadLocations();
      setSelectedLocId(created.location.id);
      onNotify(t('queue.locationCreated'));
    } catch (err) {
      onNotify((err as Error).message);
    }
  };

  const [confirmRevokeQueueQR, setConfirmRevokeQueueQR] = useState(false);

  const handleSaveLocation = async () => {
    if (!detail) return;
    try {
      await api.updateQueueLocation(detail.location.id, locDraft);
      await loadLocations();
      await loadDetail();
      onNotify(t('queue.locationSaved'));
    } catch (err) {
      onNotify((err as Error).message);
    }
  };

  const handleRotateQueueStaticQR = async () => {
    if (!detail) return;
    try {
      const updated = await api.rotateQueueStaticToken(detail.location.id);
      setLocDraft((d) => ({ ...d, static_access_token: updated.static_access_token }));
      setConfirmRevokeQueueQR(false);
      await loadDetail();
      onNotify(t('qrSecurity.rotatedNotice'));
    } catch (err) {
      onNotify((err as Error).message);
    }
  };

  const handleDeleteLocation = async () => {
    if (!detail) return;
    try {
      await api.deleteQueueLocation(detail.location.id);
      setSelectedLocId('');
      await loadLocations();
      onNotify(t('queue.locationDeleted'));
    } catch (err) {
      onNotify((err as Error).message);
    }
  };

  const handleCallNext = async () => {
    if (!selectedCounter) return;
    try {
      const called = await api.callNextQueueTicket(
        selectedCounter.id,
        serviceFilterId || undefined
      );
      await loadDetail();
      onNotify(`${t('queue.calledToast')}: ${called.ticket_code}`);
    } catch (err) {
      onNotify((err as Error).message);
    }
  };

  const handleTicketAction = async (
    action: 'recall' | 'serve' | 'complete' | 'no_show' | 'cancel',
    ticketId: string
  ) => {
    try {
      if (action === 'recall') await api.recallQueueTicket(ticketId);
      if (action === 'serve') await api.serveQueueTicket(ticketId);
      if (action === 'complete') await api.completeQueueTicket(ticketId);
      if (action === 'no_show') await api.noShowQueueTicket(ticketId);
      if (action === 'cancel') await api.cancelQueueTicket(ticketId);
      await loadDetail();
    } catch (err) {
      onNotify((err as Error).message);
    }
  };

  const handleCallSpecific = async (ticketId: string) => {
    if (!selectedCounter) return;
    try {
      const called = await api.callQueueTicket(ticketId, selectedCounter.id);
      await loadDetail();
      onNotify(`${t('queue.calledToast')}: ${called.ticket_code}`);
    } catch (err) {
      onNotify((err as Error).message);
    }
  };

  const handleTransfer = async () => {
    if (!currentCounterTicket || !transferTargetId) return;
    try {
      await api.transferQueueTicket(currentCounterTicket.id, transferTargetId, 10);
      await loadDetail();
      onNotify(t('queue.transferredToast'));
    } catch (err) {
      onNotify((err as Error).message);
    }
  };

  const handleIssueManual = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!detail || !manualServiceId) return;
    try {
      const res = await api.issueQueueTicket(detail.location.id, {
        service_id: manualServiceId,
        customer_name: manualName.trim() || undefined,
        customer_note: manualNote.trim() || undefined,
        locale: detail.location.default_locale,
      });
      setManualName('');
      setManualNote('');
      await loadDetail();
      onNotify(`${t('queue.issuedToast')}: ${res.ticket.ticket_code}`);
    } catch (err) {
      onNotify((err as Error).message);
    }
  };

  const handleAddService = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!detail || !newSvcName.trim()) return;
    try {
      await api.createQueueService(detail.location.id, {
        code: newSvcCode,
        name: newSvcName.trim(),
        color: newSvcColor,
        priority_weight: newSvcPriority,
        estimated_service_sec: newSvcEstSec,
        active: true,
        sort_order: detail.services.length + 1,
      });
      setNewSvcName('');
      await loadDetail();
      onNotify(t('queue.serviceCreated'));
    } catch (err) {
      onNotify((err as Error).message);
    }
  };

  const handleAddCounter = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!detail || !newCntName.trim()) return;
    try {
      await api.createQueueCounter(detail.location.id, {
        code: newCntCode,
        name: newCntName.trim(),
        service_ids: newCntServices,
        status: 'open',
      });
      setNewCntName('');
      setNewCntServices([]);
      await loadDetail();
      onNotify(t('queue.counterCreated'));
    } catch (err) {
      onNotify((err as Error).message);
    }
  };

  const handleCounterStatus = async (counter: QueueCounter, status: QueueLocationStatus) => {
    try {
      await api.updateQueueCounter(counter.id, { status });
      await loadDetail();
    } catch (err) {
      onNotify((err as Error).message);
    }
  };

  const handleCreatePlaylist = async (layout: 'fullscreen' | 'compact') => {
    if (!detail) return;
    try {
      const pl = await api.createQueueQuickPlaylist(detail.location.id, {
        layout,
        locale: detail.location.default_locale,
      });
      await onRefresh();
      onNotify(`${t('queue.playlistCreated')}: ${pl.name}`);
    } catch (err) {
      onNotify((err as Error).message);
    }
  };

  const handleDownloadCsv = async () => {
    if (!detail) return;
    try {
      const blob = await api.downloadQueueCsv(detail.location.id, {
        from: dateFrom || undefined,
        to: dateTo || undefined,
      });
      const url = URL.createObjectURL(blob);
      const a = document.createElement('a');
      a.href = url;
      a.download = `queue-${detail.location.slug}.csv`;
      document.body.appendChild(a);
      a.click();
      a.remove();
      URL.revokeObjectURL(url);
    } catch (err) {
      onNotify((err as Error).message);
    }
  };

  const copyText = async (txt: string) => {
    try {
      await navigator.clipboard.writeText(txt);
      onNotify(t('queue.copied'));
    } catch {
      onNotify(txt);
    }
  };

  const handleResetDaily = async () => {
    if (!detail) return;
    try {
      await api.resetQueueLocation(detail.location.id);
      await loadDetail();
      onNotify(t('queue.resetDone'));
    } catch (err) {
      onNotify((err as Error).message);
    }
  };

  if (loading) {
    return <div className="p-6 text-sm text-slate-400">{t('app.loading')}</div>;
  }

  return (
    <div className="space-y-5">
      {/* Header Toolbar */}
      <div className="flex flex-col lg:flex-row lg:items-center lg:justify-between gap-3 rounded-xl border border-slate-800 bg-[var(--ws-panel)] p-4">
        <div className="flex items-start gap-3">
          <div className="p-2.5 rounded-lg bg-blue-600/15 border border-blue-500/30 text-blue-400">
            <Ticket className="w-5 h-5" />
          </div>
          <div>
            <h2 className="text-base font-semibold text-white">{t('queue.title')}</h2>
            <p className="text-xs text-slate-400 mt-0.5">{t('queue.subtitle')}</p>
          </div>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          {locations.length > 0 && (
            <select
              aria-label={t('queue.selectLocation')}
              value={selectedLocId}
              onChange={(e) => setSelectedLocId(e.target.value)}
              className="rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-3 py-1.5 text-xs font-medium text-slate-100"
            >
              {locations.map((loc) => (
                <option key={loc.id} value={loc.id}>
                  {loc.name} ({loc.status})
                </option>
              ))}
            </select>
          )}
          <button
            type="button"
            onClick={() => setNewLocOpen((v) => !v)}
            className="inline-flex items-center gap-1.5 rounded-lg bg-blue-600 hover:bg-blue-700 px-3 py-1.5 text-xs font-semibold text-white transition-colors"
          >
            <Plus className="w-3.5 h-3.5" />
            {t('queue.newLocation')}
          </button>
        </div>
      </div>

      {/* Create Location Drawer */}
      {(newLocOpen || locations.length === 0) && (
        <form
          onSubmit={handleCreateLocation}
          className="rounded-xl border border-blue-500/30 bg-[var(--ws-panel)] p-4 space-y-3"
        >
          <div className="text-sm font-semibold text-white">
            {locations.length === 0 ? t('queue.emptyTitle') : t('queue.newLocation')}
          </div>
          <div className="grid grid-cols-1 md:grid-cols-3 gap-3">
            <input
              type="text"
              required
              value={newLocName}
              onChange={(e) => setNewLocName(e.target.value)}
              placeholder={t('queue.locationNamePlaceholder')}
              aria-label={t('queue.locationName')}
              className="rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-3 py-2 text-xs text-slate-100"
            />
            <input
              type="text"
              value={newLocSlug}
              onChange={(e) => setNewLocSlug(e.target.value)}
              placeholder={t('queue.locationSlugPlaceholder')}
              aria-label={t('queue.locationSlug')}
              className="rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-3 py-2 text-xs text-slate-100 font-mono"
            />
            <button
              type="submit"
              className="inline-flex items-center justify-center gap-1.5 rounded-lg bg-emerald-600 hover:bg-emerald-700 px-4 py-2 text-xs font-semibold text-white"
            >
              <Plus className="w-4 h-4" />
              {t('queue.createLocationBtn')}
            </button>
          </div>
        </form>
      )}

      {detail && (
        <>
          {/* Live KPI Strip */}
          <div className="grid grid-cols-2 sm:grid-cols-4 gap-3">
            <div className="rounded-xl border border-slate-800 bg-[var(--ws-panel)] p-3.5">
              <div className="text-[11px] text-slate-400">{t('queue.kpiWaiting')}</div>
              <div className="text-2xl font-bold text-amber-400 ws-kpi-num mt-1">
                {detail.stats.waiting_count}
              </div>
            </div>
            <div className="rounded-xl border border-slate-800 bg-[var(--ws-panel)] p-3.5">
              <div className="text-[11px] text-slate-400">{t('queue.kpiServed')}</div>
              <div className="text-2xl font-bold text-emerald-400 ws-kpi-num mt-1">
                {detail.stats.completed_count}
              </div>
            </div>
            <div className="rounded-xl border border-slate-800 bg-[var(--ws-panel)] p-3.5">
              <div className="text-[11px] text-slate-400">{t('queue.kpiAvgWait')}</div>
              <div className="text-2xl font-bold text-blue-400 ws-kpi-num mt-1">
                {fmtDuration(detail.stats.avg_wait_sec)}
              </div>
            </div>
            <div className="rounded-xl border border-slate-800 bg-[var(--ws-panel)] p-3.5">
              <div className="text-[11px] text-slate-400">{t('queue.kpiNoShow')}</div>
              <div className="text-2xl font-bold text-rose-400 ws-kpi-num mt-1">
                {detail.stats.no_show_count}
              </div>
            </div>
          </div>

          {/* Sub-navigation Tabs */}
          <div className="flex flex-wrap gap-2 border-b border-slate-800 pb-3">
            {(
              [
                ['desk', t('queue.tabDesk'), <Users className="w-3.5 h-3.5" key="d" />],
                ['bookings', t('queue.tabBookings'), <Calendar className="w-3.5 h-3.5" key="b" />],
                ['display', t('queue.tabDisplay'), <QrCode className="w-3.5 h-3.5" key="q" />],
                ['config', t('queue.tabConfig'), <Settings className="w-3.5 h-3.5" key="c" />],
                ['analytics', t('queue.tabAnalytics'), <BarChart3 className="w-3.5 h-3.5" key="a" />],
              ] as Array<[QueueTab, string, React.ReactNode]>
            ).map(([id, label, icon]) => (
              <button
                key={id}
                type="button"
                onClick={() => setSubTab(id)}
                className={`inline-flex items-center gap-1.5 rounded-lg px-3 py-1.5 text-xs font-semibold transition-colors ${
                  subTab === id
                    ? 'bg-blue-600 text-white'
                    : 'border border-slate-700 bg-[var(--ws-panel)] text-slate-300 hover:text-white'
                }`}
              >
                {icon}
                {label}
              </button>
            ))}
          </div>

          {/* TAB 1B: WEB & APP ADVANCE BOOKING */}
          {subTab === 'bookings' && (
            <QueueBookingPanel
              location={detail.location}
              refreshSignal={refreshSignal}
              onRefreshQueue={async () => {
                await loadDetail();
                await onRefresh();
              }}
              onNotify={onNotify}
            />
          )}

          {/* TAB 1: OPERATOR DESK */}
          {subTab === 'desk' && (
            <div className="grid grid-cols-1 xl:grid-cols-12 gap-5">
              {/* Left: Active Counter Spotlight */}
              <div className="xl:col-span-5 space-y-4">
                <div className="rounded-xl border border-slate-800 bg-[var(--ws-panel)] p-4 space-y-4">
                  <div className="flex items-center justify-between gap-2">
                    <label className="text-xs font-semibold text-slate-300">
                      {t('queue.activeCounter')}
                    </label>
                    {selectedCounter && (
                      <select
                        aria-label={t('queue.counterStatus')}
                        value={selectedCounter.status}
                        onChange={(e) =>
                          handleCounterStatus(
                            selectedCounter,
                            e.target.value as QueueLocationStatus
                          )
                        }
                        className="rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-2.5 py-1 text-xs text-slate-200"
                      >
                        <option value="open">{t('queue.statusOpen')}</option>
                        <option value="paused">{t('queue.statusPaused')}</option>
                        <option value="closed">{t('queue.statusClosed')}</option>
                      </select>
                    )}
                  </div>

                  <select
                    aria-label={t('queue.selectCounter')}
                    value={selectedCounter?.id || ''}
                    onChange={(e) => setSelectedCounterId(e.target.value)}
                    className="w-full rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-3 py-2 text-sm font-medium text-white"
                  >
                    {detail.counters.map((cnt) => (
                      <option key={cnt.id} value={cnt.id}>
                        {cnt.code} · {cnt.name}
                      </option>
                    ))}
                  </select>

                  {/* Current Serving Card */}
                  <div className="rounded-xl border border-slate-800 bg-[var(--ws-recessed)] p-5 text-center space-y-2">
                    <div className="text-[11px] font-semibold uppercase tracking-wider text-slate-400">
                      {t('queue.currentTicket')}
                    </div>
                    <div className="text-5xl font-extrabold font-mono text-white ws-kpi-num">
                      {currentCounterTicket ? currentCounterTicket.ticket_code : '---'}
                    </div>
                    {currentCounterTicket ? (
                      <>
                        <div className="text-xs font-medium text-blue-300">
                          {currentCounterTicket.service_name}
                          {currentCounterTicket.customer_name
                            ? ` · ${currentCounterTicket.customer_name}`
                            : ''}
                        </div>
                        <div className="text-[11px] text-slate-400">
                          {currentCounterTicket.status.toUpperCase()}
                          {currentCounterTicket.recall_count > 0
                            ? ` · Recall #${currentCounterTicket.recall_count}`
                            : ''}
                        </div>
                      </>
                    ) : (
                      <div className="text-xs text-slate-400">{t('queue.noActiveTicket')}</div>
                    )}
                  </div>

                  {/* Primary Action Buttons */}
                  <button
                    type="button"
                    disabled={!selectedCounter}
                    onClick={handleCallNext}
                    className="w-full inline-flex items-center justify-center gap-2 rounded-xl bg-blue-600 hover:bg-blue-700 disabled:opacity-50 px-4 py-3 text-sm font-bold text-white transition-colors"
                  >
                    <Megaphone className="w-4 h-4" />
                    {t('queue.callNextBtn')}
                  </button>

                  {currentCounterTicket && (
                    <div className="space-y-2 pt-1">
                      <div className="grid grid-cols-2 gap-2">
                        <button
                          type="button"
                          onClick={() => handleTicketAction('recall', currentCounterTicket.id)}
                          className="inline-flex items-center justify-center gap-1.5 rounded-lg border border-slate-700 bg-[var(--ws-elevated)] hover:border-blue-500/60 px-3 py-2 text-xs font-semibold text-white"
                        >
                          <Megaphone className="w-3.5 h-3.5 text-amber-400" />
                          {t('queue.recallBtn')}
                        </button>
                        <button
                          type="button"
                          onClick={() => handleTicketAction('serve', currentCounterTicket.id)}
                          className="inline-flex items-center justify-center gap-1.5 rounded-lg border border-slate-700 bg-[var(--ws-elevated)] hover:border-sky-500/60 px-3 py-2 text-xs font-semibold text-white"
                        >
                          <Play className="w-3.5 h-3.5 text-sky-400" />
                          {t('queue.serveBtn')}
                        </button>
                        <button
                          type="button"
                          onClick={() => handleTicketAction('complete', currentCounterTicket.id)}
                          className="inline-flex items-center justify-center gap-1.5 rounded-lg bg-emerald-600/20 border border-emerald-500/40 hover:bg-emerald-600/30 px-3 py-2 text-xs font-semibold text-emerald-300"
                        >
                          <CheckCircle2 className="w-3.5 h-3.5" />
                          {t('queue.completeBtn')}
                        </button>
                        <button
                          type="button"
                          onClick={() => handleTicketAction('no_show', currentCounterTicket.id)}
                          className="inline-flex items-center justify-center gap-1.5 rounded-lg bg-rose-600/20 border border-rose-500/40 hover:bg-rose-600/30 px-3 py-2 text-xs font-semibold text-rose-300"
                        >
                          <UserX className="w-3.5 h-3.5" />
                          {t('queue.noShowBtn')}
                        </button>
                      </div>

                      {detail.services.length > 1 && (
                        <div className="flex items-center gap-2 pt-1">
                          <select
                            aria-label={t('queue.transferService')}
                            value={transferTargetId}
                            onChange={(e) => setTransferTargetId(e.target.value)}
                            className="flex-1 rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-2.5 py-1.5 text-xs text-slate-200"
                          >
                            {detail.services.map((s) => (
                              <option key={s.id} value={s.id}>
                                {s.code} · {s.name}
                              </option>
                            ))}
                          </select>
                          <button
                            type="button"
                            onClick={handleTransfer}
                            className="inline-flex items-center gap-1 rounded-lg border border-slate-700 bg-[var(--ws-elevated)] px-3 py-1.5 text-xs font-semibold text-slate-100"
                          >
                            <ArrowRightLeft className="w-3.5 h-3.5" />
                            {t('queue.transferBtn')}
                          </button>
                        </div>
                      )}
                    </div>
                  )}
                </div>

                {/* Manual Walk-in Ticket Issue */}
                <form
                  onSubmit={handleIssueManual}
                  className="rounded-xl border border-slate-800 bg-[var(--ws-panel)] p-4 space-y-3"
                >
                  <div className="text-xs font-semibold text-white flex items-center gap-2">
                    <Plus className="w-3.5 h-3.5 text-blue-400" />
                    {t('queue.manualIssueTitle')}
                  </div>
                  <select
                    aria-label={t('queue.selectService')}
                    value={manualServiceId}
                    onChange={(e) => setManualServiceId(e.target.value)}
                    className="w-full rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-3 py-2 text-xs text-slate-100"
                  >
                    {detail.services
                      .filter((s) => s.active)
                      .map((s) => (
                        <option key={s.id} value={s.id}>
                          {s.code} · {s.name}
                        </option>
                      ))}
                  </select>
                  <div className="grid grid-cols-1 sm:grid-cols-2 gap-2">
                    <input
                      type="text"
                      value={manualName}
                      onChange={(e) => setManualName(e.target.value)}
                      placeholder={t('queue.customerNamePlaceholder')}
                      className="rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-3 py-1.5 text-xs text-slate-100"
                    />
                    <input
                      type="text"
                      value={manualNote}
                      onChange={(e) => setManualNote(e.target.value)}
                      placeholder={t('queue.customerNotePlaceholder')}
                      className="rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-3 py-1.5 text-xs text-slate-100"
                    />
                  </div>
                  <button
                    type="submit"
                    className="w-full rounded-lg border border-blue-500/40 bg-blue-600/15 hover:bg-blue-600/25 px-3 py-2 text-xs font-semibold text-blue-200"
                  >
                    {t('queue.manualIssueBtn')}
                  </button>
                </form>
              </div>

              {/* Right: Waiting Queue Table */}
              <div className="xl:col-span-7 rounded-xl border border-slate-800 bg-[var(--ws-panel)] p-4 space-y-3">
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <h3 className="text-sm font-semibold text-white">
                    {t('queue.waitingListTitle')} ({filteredWaiting.length})
                  </h3>
                  <select
                    aria-label={t('queue.filterByService')}
                    value={serviceFilterId}
                    onChange={(e) => setServiceFilterId(e.target.value)}
                    className="rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-2.5 py-1.5 text-xs text-slate-200"
                  >
                    <option value="">{t('queue.allServices')}</option>
                    {detail.services.map((s) => (
                      <option key={s.id} value={s.id}>
                        {s.code} · {s.name} ({s.waiting_count || 0})
                      </option>
                    ))}
                  </select>
                </div>

                {filteredWaiting.length === 0 ? (
                  <div className="rounded-xl border border-dashed border-slate-800 p-8 text-center text-xs text-slate-400">
                    {t('queue.emptyWaiting')}
                  </div>
                ) : (
                  <div className="space-y-2 max-h-[540px] overflow-y-auto pr-1">
                    {filteredWaiting.map((tkt) => (
                      <div
                        key={tkt.id}
                        className="flex flex-wrap items-center justify-between gap-3 rounded-xl border border-slate-800 bg-[var(--ws-recessed)] px-3.5 py-2.5"
                      >
                        <div className="flex items-center gap-3 min-w-0">
                          <span
                            className="px-2.5 py-1 rounded-lg text-sm font-bold font-mono text-white ws-kpi-num"
                            style={{ backgroundColor: tkt.service_color || '#2563eb' }}
                          >
                            {tkt.ticket_code}
                          </span>
                          <div className="min-w-0">
                            <div className="text-xs font-semibold text-white truncate">
                              {tkt.service_name}
                              {tkt.customer_name ? ` · ${tkt.customer_name}` : ''}
                            </div>
                            <div className="text-[11px] text-slate-400 font-mono">
                              {new Date(tkt.created_at).toLocaleTimeString([], {
                                hour: '2-digit',
                                minute: '2-digit',
                              })}
                              {tkt.priority > 0 ? ` · P${tkt.priority}` : ''}
                              {tkt.customer_note ? ` · ${tkt.customer_note}` : ''}
                            </div>
                          </div>
                        </div>

                        <div className="flex items-center gap-1.5">
                          <button
                            type="button"
                            disabled={!selectedCounter}
                            onClick={() => handleCallSpecific(tkt.id)}
                            className="rounded-lg bg-blue-600 hover:bg-blue-700 disabled:opacity-50 px-2.5 py-1 text-[11px] font-semibold text-white"
                          >
                            {t('queue.callDirectBtn')}
                          </button>
                          <button
                            type="button"
                            onClick={() => handleTicketAction('cancel', tkt.id)}
                            className="rounded-lg border border-rose-500/40 bg-rose-500/10 hover:bg-rose-500/20 px-2.5 py-1 text-[11px] font-semibold text-rose-300"
                          >
                            {t('queue.cancelBtn')}
                          </button>
                        </div>
                      </div>
                    ))}
                  </div>
                )}
              </div>
            </div>
          )}

          {/* TAB 2: DISPLAY & QR CODE */}
          {subTab === 'display' && (
            <div className="grid grid-cols-1 lg:grid-cols-12 gap-5">
              <div className="lg:col-span-5 rounded-xl border border-slate-800 bg-[var(--ws-panel)] p-5 flex flex-col items-center text-center gap-4">
                <div className="p-4 rounded-2xl bg-white shadow-lg">
                  <QRCodeSVG value={joinUrl} size={196} includeMargin />
                </div>
                <div>
                  <div className="text-sm font-semibold text-white">{detail.location.name}</div>
                  <div className="text-xs text-slate-400 font-mono break-all mt-1">{joinUrl}</div>
                </div>
                <div className="flex flex-wrap justify-center gap-2 w-full">
                  <button
                    type="button"
                    onClick={() => copyText(joinUrl)}
                    className="inline-flex items-center gap-1.5 rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-3 py-1.5 text-xs font-semibold text-slate-100"
                  >
                    <Copy className="w-3.5 h-3.5" />
                    {t('queue.copyJoinUrl')}
                  </button>
                  <button
                    type="button"
                    onClick={() => window.print()}
                    className="inline-flex items-center gap-1.5 rounded-lg bg-blue-600 hover:bg-blue-700 px-3 py-1.5 text-xs font-semibold text-white"
                  >
                    <Printer className="w-3.5 h-3.5" />
                    {t('queue.printPosterBtn')}
                  </button>
                </div>
              </div>

              <div className="lg:col-span-7 rounded-xl border border-slate-800 bg-[var(--ws-panel)] p-5 space-y-4">
                <div>
                  <h3 className="text-sm font-semibold text-white flex items-center gap-2">
                    <Monitor className="w-4 h-4 text-blue-400" />
                    {t('queue.displayBoardsTitle')}
                  </h3>
                  <p className="text-xs text-slate-400 mt-1">{t('queue.displayBoardsDesc')}</p>
                </div>

                <div className="space-y-3">
                  <div className="rounded-xl border border-slate-800 bg-[var(--ws-recessed)] p-3.5 flex flex-wrap items-center justify-between gap-2">
                    <div className="min-w-0">
                      <div className="text-xs font-semibold text-white">
                        {t('queue.fullscreenBoard')}
                      </div>
                      <div className="text-[11px] font-mono text-slate-400 truncate">{boardUrl}</div>
                    </div>
                    <div className="flex items-center gap-2">
                      <button
                        type="button"
                        onClick={() => copyText(boardUrl)}
                        className="rounded-lg border border-slate-700 px-2.5 py-1 text-xs text-slate-200"
                      >
                        <Copy className="w-3.5 h-3.5" />
                      </button>
                      <a
                        href={boardUrl}
                        target="_blank"
                        rel="noopener noreferrer"
                        className="inline-flex items-center gap-1 rounded-lg border border-slate-700 px-2.5 py-1 text-xs text-blue-300"
                      >
                        <ExternalLink className="w-3.5 h-3.5" />
                        {t('queue.openBoard')}
                      </a>
                      <button
                        type="button"
                        onClick={() => handleCreatePlaylist('fullscreen')}
                        className="inline-flex items-center gap-1 rounded-lg bg-blue-600 hover:bg-blue-700 px-3 py-1 text-xs font-semibold text-white"
                      >
                        <ListPlus className="w-3.5 h-3.5" />
                        {t('queue.createPlaylistBtn')}
                      </button>
                    </div>
                  </div>

                  <div className="rounded-xl border border-slate-800 bg-[var(--ws-recessed)] p-3.5 flex flex-wrap items-center justify-between gap-2">
                    <div className="min-w-0">
                      <div className="text-xs font-semibold text-white">
                        {t('queue.compactBoard')}
                      </div>
                      <div className="text-[11px] font-mono text-slate-400 truncate">
                        {boardCompactUrl}
                      </div>
                    </div>
                    <div className="flex items-center gap-2">
                      <button
                        type="button"
                        onClick={() => copyText(boardCompactUrl)}
                        className="rounded-lg border border-slate-700 px-2.5 py-1 text-xs text-slate-200"
                      >
                        <Copy className="w-3.5 h-3.5" />
                      </button>
                      <button
                        type="button"
                        onClick={() => handleCreatePlaylist('compact')}
                        className="inline-flex items-center gap-1 rounded-lg border border-blue-500/40 bg-blue-600/15 px-3 py-1 text-xs font-semibold text-blue-200"
                      >
                        <ListPlus className="w-3.5 h-3.5" />
                        {t('queue.createCompactPlaylistBtn')}
                      </button>
                    </div>
                  </div>
                </div>
              </div>
            </div>
          )}

          {/* TAB 3: CONFIGURATION */}
          {subTab === 'config' && (
            <div className="space-y-5">
              {/* Location Settings */}
              <div className="rounded-xl border border-slate-800 bg-[var(--ws-panel)] p-4 space-y-4">
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <h3 className="text-sm font-semibold text-white">{t('queue.locationSettings')}</h3>
                  <div className="flex items-center gap-2">
                    <button
                      type="button"
                      onClick={handleResetDaily}
                      className="inline-flex items-center gap-1.5 rounded-lg border border-amber-500/40 bg-amber-500/10 px-3 py-1.5 text-xs font-semibold text-amber-300"
                    >
                      <RotateCcw className="w-3.5 h-3.5" />
                      {t('queue.resetDailyBtn')}
                    </button>
                    <button
                      type="button"
                      onClick={handleDeleteLocation}
                      className="inline-flex items-center gap-1.5 rounded-lg border border-rose-500/40 bg-rose-500/10 px-3 py-1.5 text-xs font-semibold text-rose-300"
                    >
                      <Trash2 className="w-3.5 h-3.5" />
                      {t('queue.deleteLocationBtn')}
                    </button>
                  </div>
                </div>

                <div className="grid grid-cols-1 md:grid-cols-3 gap-3">
                  <div>
                    <label className="block text-[11px] text-slate-400 mb-1">
                      {t('queue.locationName')}
                    </label>
                    <input
                      type="text"
                      value={locDraft.name || ''}
                      onChange={(e) => setLocDraft((d) => ({ ...d, name: e.target.value }))}
                      className="w-full rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-3 py-1.5 text-xs text-slate-100"
                    />
                  </div>
                  <div>
                    <label className="block text-[11px] text-slate-400 mb-1">
                      {t('queue.locationSlug')}
                    </label>
                    <input
                      type="text"
                      value={locDraft.slug || ''}
                      onChange={(e) => setLocDraft((d) => ({ ...d, slug: e.target.value }))}
                      className="w-full rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-3 py-1.5 text-xs text-slate-100 font-mono"
                    />
                  </div>
                  <div>
                    <label className="block text-[11px] text-slate-400 mb-1">
                      {t('queue.locationStatus')}
                    </label>
                    <select
                      value={locDraft.status || 'open'}
                      onChange={(e) =>
                        setLocDraft((d) => ({
                          ...d,
                          status: e.target.value as QueueLocationStatus,
                        }))
                      }
                      className="w-full rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-3 py-1.5 text-xs text-slate-100"
                    >
                      <option value="open">{t('queue.statusOpen')}</option>
                      <option value="paused">{t('queue.statusPaused')}</option>
                      <option value="closed">{t('queue.statusClosed')}</option>
                    </select>
                  </div>

                  <div>
                    <label className="block text-[11px] text-slate-400 mb-1">
                      {t('queue.defaultLocale')}
                    </label>
                    <select
                      value={locDraft.default_locale || 'it'}
                      onChange={(e) =>
                        setLocDraft((d) => ({ ...d, default_locale: e.target.value }))
                      }
                      className="w-full rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-3 py-1.5 text-xs text-slate-100"
                    >
                      {SUPPORTED_LOCALES.map((locOpt) => (
                        <option key={locOpt.code} value={locOpt.code}>
                          {locOpt.profileLabel}
                        </option>
                      ))}
                    </select>
                  </div>
                  <div>
                    <label className="block text-[11px] text-slate-400 mb-1">
                      {t('queue.timezone')}
                    </label>
                    <input
                      type="text"
                      value={locDraft.timezone || 'Europe/Rome'}
                      onChange={(e) => setLocDraft((d) => ({ ...d, timezone: e.target.value }))}
                      className="w-full rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-3 py-1.5 text-xs text-slate-100 font-mono"
                    />
                  </div>
                  <div>
                    <label className="block text-[11px] text-slate-400 mb-1">
                      {t('queue.publicBaseUrl')}
                    </label>
                    <input
                      type="url"
                      value={locDraft.public_base_url || ''}
                      onChange={(e) =>
                        setLocDraft((d) => ({ ...d, public_base_url: e.target.value }))
                      }
                      placeholder="https://signage.example.com"
                      className="w-full rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-3 py-1.5 text-xs text-slate-100 font-mono"
                    />
                  </div>
                </div>

                <div className="grid grid-cols-1 md:grid-cols-3 gap-3">
                  <div>
                    <label className="block text-[11px] text-slate-400 mb-1">
                      {t('queue.maxWaiting')}
                    </label>
                    <input
                      type="number"
                      min={0}
                      value={locDraft.max_waiting ?? 0}
                      onChange={(e) =>
                        setLocDraft((d) => ({ ...d, max_waiting: Number(e.target.value) || 0 }))
                      }
                      className="w-full rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-3 py-1.5 text-xs text-slate-100"
                    />
                  </div>
                  <div>
                    <label className="block text-[11px] text-slate-400 mb-1">
                      {t('queue.qrRotationSec')}
                    </label>
                    <input
                      type="number"
                      min={30}
                      value={locDraft.qr_rotation_sec ?? 120}
                      onChange={(e) =>
                        setLocDraft((d) => ({
                          ...d,
                          qr_rotation_sec: Number(e.target.value) || 120,
                        }))
                      }
                      className="w-full rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-3 py-1.5 text-xs text-slate-100"
                    />
                  </div>
                  <div>
                    <label className="block text-[11px] text-slate-400 mb-1">
                      {t('queue.accentColor')}
                    </label>
                    <input
                      type="color"
                      value={locDraft.accent_color || '#2563eb'}
                      onChange={(e) =>
                        setLocDraft((d) => ({ ...d, accent_color: e.target.value }))
                      }
                      className="h-8 w-20 rounded border border-slate-700 bg-[var(--ws-recessed)]"
                    />
                  </div>
                </div>

                <div className="flex flex-wrap gap-4 text-xs text-slate-200">
                  <label className="inline-flex items-center gap-2">
                    <input
                      type="checkbox"
                      checked={Boolean(locDraft.require_qr_token)}
                      onChange={(e) =>
                        setLocDraft((d) => ({ ...d, require_qr_token: e.target.checked }))
                      }
                    />
                    {t('queue.requireQrToken')}
                  </label>
                  <label className="inline-flex items-center gap-2">
                    <input
                      type="checkbox"
                      checked={Boolean(locDraft.enable_sound)}
                      onChange={(e) =>
                        setLocDraft((d) => ({ ...d, enable_sound: e.target.checked }))
                      }
                    />
                    {t('queue.enableSound')}
                  </label>
                  <label className="inline-flex items-center gap-2">
                    <input
                      type="checkbox"
                      checked={Boolean(locDraft.enable_tts)}
                      onChange={(e) =>
                        setLocDraft((d) => ({ ...d, enable_tts: e.target.checked }))
                      }
                    />
                    {t('queue.enableTts')}
                  </label>
                  <label className="inline-flex items-center gap-2">
                    <input
                      type="checkbox"
                      checked={Boolean(locDraft.auto_reset_daily)}
                      onChange={(e) =>
                        setLocDraft((d) => ({ ...d, auto_reset_daily: e.target.checked }))
                      }
                    />
                    {t('queue.autoResetDaily')}
                  </label>
                </div>
                <div className="rounded-lg border border-slate-800 bg-[var(--ws-recessed)] p-3 flex flex-wrap items-center justify-between gap-3">
                  <div className="flex-1 min-w-[220px]">
                    <label htmlFor="queue-qr-security-mode" className="block text-[11px] text-slate-400 mb-1">
                      {t('qrSecurity.modeLabel')}
                    </label>
                    <select
                      id="queue-qr-security-mode"
                      aria-label={t('qrSecurity.modeLabel')}
                      value={locDraft.qr_security_mode || 'one_time_display'}
                      onChange={(e) =>
                        setLocDraft((d) => ({
                          ...d,
                          qr_security_mode: e.target.value as 'one_time_display' | 'static_revocable',
                        }))
                      }
                      className="w-full rounded-lg border border-slate-700 bg-[var(--ws-panel)] px-2.5 py-1.5 text-xs text-slate-100"
                    >
                      <option value="one_time_display">{t('qrSecurity.modeOneTime')}</option>
                      <option value="static_revocable">{t('qrSecurity.modeStatic')}</option>
                    </select>
                  </div>
                  {(locDraft.qr_security_mode || 'one_time_display') === 'static_revocable' && (
                    <div className="flex flex-wrap items-center gap-2 pt-3">
                      {!confirmRevokeQueueQR ? (
                        <button
                          type="button"
                          onClick={() => setConfirmRevokeQueueQR(true)}
                          className="rounded-lg border border-amber-500/40 bg-amber-500/10 hover:bg-amber-500/20 px-3 py-1.5 text-xs font-medium text-amber-200"
                        >
                          {t('qrSecurity.revokeRotateBtn')}
                        </button>
                      ) : (
                        <>
                          <span className="text-[11px] text-amber-200">{t('qrSecurity.revokeConfirm')}</span>
                          <button
                            type="button"
                            onClick={() => void handleRotateQueueStaticQR()}
                            className="rounded-lg bg-rose-600 hover:bg-rose-700 px-3 py-1 text-xs font-semibold text-white"
                          >
                            {t('qrSecurity.confirmBtn')}
                          </button>
                          <button
                            type="button"
                            onClick={() => setConfirmRevokeQueueQR(false)}
                            className="rounded-lg border border-slate-700 px-2.5 py-1 text-xs text-slate-300"
                          >
                            {t('qrSecurity.cancelBtn')}
                          </button>
                        </>
                      )}
                    </div>
                  )}
                </div>

                <button
                  type="button"
                  onClick={handleSaveLocation}
                  className="rounded-lg bg-blue-600 hover:bg-blue-700 px-4 py-2 text-xs font-semibold text-white"
                >
                  {t('queue.saveSettingsBtn')}
                </button>
              </div>

              {/* Services & Counters Grid */}
              <div className="grid grid-cols-1 lg:grid-cols-2 gap-5">
                {/* Services */}
                <div className="rounded-xl border border-slate-800 bg-[var(--ws-panel)] p-4 space-y-3">
                  <h4 className="text-sm font-semibold text-white">{t('queue.servicesTitle')}</h4>
                  <div className="space-y-2">
                    {detail.services.map((svc: QueueService) => (
                      <div
                        key={svc.id}
                        className="flex items-center justify-between gap-2 rounded-lg border border-slate-800 bg-[var(--ws-recessed)] px-3 py-2 text-xs"
                      >
                        <div className="flex items-center gap-2.5 min-w-0">
                          <span
                            className="px-2 py-0.5 rounded font-bold text-white font-mono"
                            style={{ backgroundColor: svc.color }}
                          >
                            {svc.code}
                          </span>
                          <span className="font-medium text-white truncate">{svc.name}</span>
                          {svc.priority_weight > 0 && (
                            <span className="text-[10px] text-amber-300 font-mono">
                              +{svc.priority_weight}
                            </span>
                          )}
                        </div>
                        <button
                          type="button"
                          onClick={async () => {
                            await api.deleteQueueService(svc.id);
                            await loadDetail();
                          }}
                          className="text-rose-400 hover:text-rose-300 p-1"
                          aria-label={`Delete ${svc.name}`}
                        >
                          <Trash2 className="w-3.5 h-3.5" />
                        </button>
                      </div>
                    ))}
                  </div>
                  <form onSubmit={handleAddService} className="grid grid-cols-12 gap-2 pt-2">
                    <input
                      type="text"
                      maxLength={3}
                      value={newSvcCode}
                      onChange={(e) => setNewSvcCode(e.target.value.toUpperCase())}
                      placeholder="B"
                      className="col-span-2 rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-2 py-1.5 text-xs font-mono text-white"
                    />
                    <input
                      type="text"
                      required
                      value={newSvcName}
                      onChange={(e) => setNewSvcName(e.target.value)}
                      placeholder={t('queue.serviceNamePlaceholder')}
                      className="col-span-5 rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-2.5 py-1.5 text-xs text-white"
                    />
                    <input
                      type="number"
                      value={newSvcPriority}
                      onChange={(e) => setNewSvcPriority(Number(e.target.value) || 0)}
                      title={t('queue.priorityLabel')}
                      className="col-span-2 rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-2 py-1.5 text-xs text-white"
                    />
                    <input
                      type="color"
                      value={newSvcColor}
                      onChange={(e) => setNewSvcColor(e.target.value)}
                      className="col-span-1 h-8 w-full rounded border border-slate-700 bg-[var(--ws-recessed)]"
                    />
                    <button
                      type="submit"
                      className="col-span-2 rounded-lg bg-blue-600 hover:bg-blue-700 text-xs font-semibold text-white"
                    >
                      <Plus className="w-3.5 h-3.5 mx-auto" />
                    </button>
                  </form>
                </div>

                {/* Counters */}
                <div className="rounded-xl border border-slate-800 bg-[var(--ws-panel)] p-4 space-y-3">
                  <h4 className="text-sm font-semibold text-white">{t('queue.countersTitle')}</h4>
                  <div className="space-y-2">
                    {detail.counters.map((cnt) => (
                      <div
                        key={cnt.id}
                        className="flex items-center justify-between gap-2 rounded-lg border border-slate-800 bg-[var(--ws-recessed)] px-3 py-2 text-xs"
                      >
                        <div className="flex items-center gap-2 min-w-0">
                          <span className="font-mono font-bold text-blue-300">#{cnt.code}</span>
                          <span className="font-medium text-white truncate">{cnt.name}</span>
                        </div>
                        <button
                          type="button"
                          onClick={async () => {
                            await api.deleteQueueCounter(cnt.id);
                            await loadDetail();
                          }}
                          className="text-rose-400 hover:text-rose-300 p-1"
                          aria-label={`Delete ${cnt.name}`}
                        >
                          <Trash2 className="w-3.5 h-3.5" />
                        </button>
                      </div>
                    ))}
                  </div>
                  <form onSubmit={handleAddCounter} className="grid grid-cols-12 gap-2 pt-2">
                    <input
                      type="text"
                      maxLength={6}
                      value={newCntCode}
                      onChange={(e) => setNewCntCode(e.target.value)}
                      placeholder="2"
                      className="col-span-3 rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-2 py-1.5 text-xs font-mono text-white"
                    />
                    <input
                      type="text"
                      required
                      value={newCntName}
                      onChange={(e) => setNewCntName(e.target.value)}
                      placeholder={t('queue.counterNamePlaceholder')}
                      className="col-span-7 rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-2.5 py-1.5 text-xs text-white"
                    />
                    <button
                      type="submit"
                      className="col-span-2 rounded-lg bg-blue-600 hover:bg-blue-700 text-xs font-semibold text-white"
                    >
                      <Plus className="w-3.5 h-3.5 mx-auto" />
                    </button>
                  </form>
                </div>
              </div>
            </div>
          )}

          {/* TAB 4: ANALYTICS & SLA */}
          {subTab === 'analytics' && (
            <div className="rounded-xl border border-slate-800 bg-[var(--ws-panel)] p-4 space-y-4">
              <div className="flex flex-wrap items-center justify-between gap-3">
                <div className="flex flex-wrap items-center gap-2">
                  <input
                    type="date"
                    value={dateFrom}
                    onChange={(e) => setDateFrom(e.target.value)}
                    aria-label={t('queue.dateFrom')}
                    className="rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-2.5 py-1.5 text-xs text-slate-100"
                  />
                  <input
                    type="date"
                    value={dateTo}
                    onChange={(e) => setDateTo(e.target.value)}
                    aria-label={t('queue.dateTo')}
                    className="rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-2.5 py-1.5 text-xs text-slate-100"
                  />
                </div>
                <button
                  type="button"
                  onClick={handleDownloadCsv}
                  className="inline-flex items-center gap-1.5 rounded-lg border border-slate-700 bg-[var(--ws-recessed)] hover:border-blue-500/60 px-3 py-1.5 text-xs font-semibold text-white"
                >
                  <Download className="w-3.5 h-3.5" />
                  {t('queue.exportCsvBtn')}
                </button>
              </div>

              {analytics && (
                <div className="space-y-4">
                  <div className="grid grid-cols-2 md:grid-cols-5 gap-3">
                    <div className="rounded-lg border border-slate-800 bg-[var(--ws-recessed)] p-3">
                      <div className="text-[11px] text-slate-400">{t('queue.kpiIssued')}</div>
                      <div className="text-lg font-bold text-white ws-kpi-num">
                        {analytics.total_issued}
                      </div>
                    </div>
                    <div className="rounded-lg border border-slate-800 bg-[var(--ws-recessed)] p-3">
                      <div className="text-[11px] text-slate-400">{t('queue.kpiServed')}</div>
                      <div className="text-lg font-bold text-emerald-400 ws-kpi-num">
                        {analytics.served_count}
                      </div>
                    </div>
                    <div className="rounded-lg border border-slate-800 bg-[var(--ws-recessed)] p-3">
                      <div className="text-[11px] text-slate-400">{t('queue.kpiNoShow')}</div>
                      <div className="text-lg font-bold text-rose-400 ws-kpi-num">
                        {analytics.no_show_count}
                      </div>
                    </div>
                    <div className="rounded-lg border border-slate-800 bg-[var(--ws-recessed)] p-3">
                      <div className="text-[11px] text-slate-400">{t('queue.kpiAvgWait')}</div>
                      <div className="text-lg font-bold text-blue-400 ws-kpi-num">
                        {fmtDuration(analytics.avg_wait_sec)}
                      </div>
                    </div>
                    <div className="rounded-lg border border-slate-800 bg-[var(--ws-recessed)] p-3">
                      <div className="text-[11px] text-slate-400">{t('queue.kpiAvgService')}</div>
                      <div className="text-lg font-bold text-sky-400 ws-kpi-num">
                        {fmtDuration(analytics.avg_service_sec)}
                      </div>
                    </div>
                  </div>

                  <div className="overflow-x-auto">
                    <table className="w-full text-left text-xs border-collapse">
                      <thead>
                        <tr className="border-b border-slate-800 text-slate-400">
                          <th className="py-2 pr-3">{t('queue.servicesTitle')}</th>
                          <th className="py-2 px-3">{t('queue.kpiIssued')}</th>
                          <th className="py-2 px-3">{t('queue.kpiServed')}</th>
                          <th className="py-2 px-3">{t('queue.kpiNoShow')}</th>
                          <th className="py-2 px-3">{t('queue.kpiAvgWait')}</th>
                          <th className="py-2 pl-3">{t('queue.kpiAvgService')}</th>
                        </tr>
                      </thead>
                      <tbody>
                        {analytics.by_service.map((row) => (
                          <tr key={row.service_id} className="border-b border-slate-800/60">
                            <td className="py-2 pr-3 font-medium text-white">
                              {row.code} · {row.name}
                            </td>
                            <td className="py-2 px-3 ws-kpi-num">{row.total_issued}</td>
                            <td className="py-2 px-3 ws-kpi-num text-emerald-400">
                              {row.served_count}
                            </td>
                            <td className="py-2 px-3 ws-kpi-num text-rose-400">
                              {row.no_show_count}
                            </td>
                            <td className="py-2 px-3 ws-kpi-num">{fmtDuration(row.avg_wait_sec)}</td>
                            <td className="py-2 pl-3 ws-kpi-num">
                              {fmtDuration(row.avg_service_sec)}
                            </td>
                          </tr>
                        ))}
                      </tbody>
                    </table>
                  </div>
                </div>
              )}
            </div>
          )}
        </>
      )}
    </div>
  );
};
