import React, { useCallback, useEffect, useState } from 'react';
import {
  Calendar,
  CheckCircle2,
  Copy,
  Download,
  ExternalLink,
  KeyRound,
  Plus,
  RefreshCw,
  ShieldCheck,
  Trash2,
  UserX,
} from 'lucide-react';
import { QRCodeSVG } from 'qrcode.react';
import { api } from '../api';
import { useI18n } from '../i18n';
import { EasyProModeSwitch, EntitlementGateBadge } from './EasyProModeSwitch';
import type {
  BookingTimeRange,
  FeatureDecision,
  QueueAppointment,
  QueueBookingConfig,
  QueueCalendarException,
  QueueEmbedTokenResponse,
  QueueLocation,
} from '../types';

interface Props {
  location: QueueLocation;
  refreshSignal?: number;
  onRefreshQueue: () => Promise<void> | void;
  onNotify: (msg: string) => void;
}

const WEEKDAY_KEYS = [
  'queue.booking.daySun',
  'queue.booking.dayMon',
  'queue.booking.dayTue',
  'queue.booking.dayWed',
  'queue.booking.dayThu',
  'queue.booking.dayFri',
  'queue.booking.daySat',
];

function rangesToText(ranges: BookingTimeRange[]): string {
  return (ranges || []).map((r) => `${r.start}-${r.end}`).join(', ');
}

function textToRanges(raw: string): BookingTimeRange[] {
  return raw
    .split(',')
    .map((p) => p.trim())
    .filter(Boolean)
    .map((p) => {
      const [start, end] = p.split('-').map((x) => x.trim());
      return start && end ? { start, end } : null;
    })
    .filter((x): x is BookingTimeRange => Boolean(x));
}

export const QueueBookingPanel: React.FC<Props> = ({
  location,
  refreshSignal = 0,
  onRefreshQueue,
  onNotify,
}) => {
  const { t } = useI18n();
  const [mode, setMode] = useState<'easy' | 'pro'>('easy');
  const [features, setFeatures] = useState<Record<string, FeatureDecision>>({});
  const [cfg, setCfg] = useState<QueueBookingConfig | null>(null);
  const [exceptions, setExceptions] = useState<QueueCalendarException[]>([]);
  const [appointments, setAppointments] = useState<QueueAppointment[]>([]);
  const [embedResult, setEmbedResult] = useState<QueueEmbedTokenResponse | null>(null);

  // Filters & holiday form
  const [statusFilter, setStatusFilter] = useState<string>('all');
  const [dateFilter, setDateFilter] = useState<string>('');
  const [excDate, setExcDate] = useState<string>('');
  const [excClosed, setExcClosed] = useState<boolean>(true);
  const [excNote, setExcNote] = useState<string>('');
  const [excRanges, setExcRanges] = useState<string>('10:00-14:00');
  const [scheduleInputs, setScheduleInputs] = useState<Record<number, string>>({});

  const loadAll = useCallback(async () => {
    try {
      const [conf, excs, appts, ent] = await Promise.all([
        api.getQueueBookingConfig(location.id),
        api.listQueueCalendarExceptions(location.id),
        api.listQueueAppointments(location.id, {
          from: dateFilter || undefined,
          status: statusFilter,
        }),
        api.getEntitlements().catch(() => null),
      ]);
      setCfg(conf);
      setExceptions(excs);
      setAppointments(appts);
      if (ent?.features) setFeatures(ent.features);
      const mapInputs: Record<number, string> = {};
      (conf.weekly_schedule || []).forEach((d) => {
        mapInputs[d.day_of_week] = rangesToText(d.ranges);
      });
      setScheduleInputs(mapInputs);
    } catch (err) {
      onNotify((err as Error).message);
    }
  }, [location.id, dateFilter, statusFilter, onNotify]);

  useEffect(() => {
    void loadAll();
  }, [loadAll, refreshSignal]);

  const handleSaveConfig = async (rotateSecret = false) => {
    if (!cfg) return;
    try {
      const updatedSchedule = (cfg.weekly_schedule || []).map((d) => ({
        ...d,
        ranges: textToRanges(scheduleInputs[d.day_of_week] ?? rangesToText(d.ranges)),
      }));
      const saved = await api.updateQueueBookingConfig(location.id, {
        ...cfg,
        weekly_schedule: updatedSchedule,
        rotate_embed_secret: rotateSecret,
      });
      setCfg(saved);
      onNotify(t('queue.booking.configSaved'));
    } catch (err) {
      onNotify((err as Error).message);
    }
  };

  const handleGenerateEmbedToken = async () => {
    try {
      const res = await api.createQueueEmbedToken(location.id, { ttl_minutes: 120 });
      setEmbedResult(res);
      onNotify(t('queue.booking.tokenReady'));
    } catch (err) {
      onNotify((err as Error).message);
    }
  };

  const handleAddException = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!excDate) return;
    try {
      await api.upsertQueueCalendarException(location.id, {
        exception_date: excDate,
        is_closed: excClosed,
        custom_ranges: excClosed ? [] : textToRanges(excRanges),
        note: excNote.trim(),
      });
      setExcDate('');
      setExcNote('');
      await loadAll();
      onNotify(t('queue.booking.exceptionAdded'));
    } catch (err) {
      onNotify((err as Error).message);
    }
  };

  const handleDeleteException = async (id: string) => {
    try {
      await api.deleteQueueCalendarException(id);
      await loadAll();
    } catch (err) {
      onNotify((err as Error).message);
    }
  };

  const handleCheckIn = async (apptId: string) => {
    try {
      const res = await api.checkInQueueAppointment(apptId);
      await loadAll();
      await onRefreshQueue();
      onNotify(`${t('queue.booking.checkedInToast')}: ${res.ticket.ticket.ticket_code}`);
    } catch (err) {
      onNotify((err as Error).message);
    }
  };

  const handleStatusChange = async (apptId: string, status: string) => {
    try {
      await api.updateQueueAppointmentStatus(apptId, status);
      await loadAll();
    } catch (err) {
      onNotify((err as Error).message);
    }
  };

  const handleExportCSV = async () => {
    try {
      const blob = await api.downloadQueueAppointmentsCSV(location.id);
      const url = URL.createObjectURL(blob);
      const a = document.createElement('a');
      a.href = url;
      a.download = `appointments-${location.slug}.csv`;
      a.click();
      URL.revokeObjectURL(url);
    } catch (err) {
      onNotify((err as Error).message);
    }
  };

  const copyText = (text: string) => {
    if (navigator.clipboard) {
      void navigator.clipboard.writeText(text);
    }
    onNotify(t('queue.booking.copied'));
  };

  const basePublic =
    (location.public_base_url || window.location.origin).replace(/\/+$/, '') +
    `/queue/book/${encodeURIComponent(location.slug)}`;

  if (!cfg) {
    return <div className="text-xs text-slate-400">{t('queue.booking.loading')}</div>;
  }

  const proGate = features['queue:secure_app_embed_and_calendar'];

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h3 className="text-sm font-bold text-slate-100 flex items-center gap-2">
            <Calendar className="w-4 h-4 text-blue-400" />
            {t('queue.booking.title')}
          </h3>
          <p className="text-xs text-slate-400 mt-0.5">{t('queue.booking.subtitle')}</p>
        </div>
        <div className="flex items-center gap-2">
          <EasyProModeSwitch mode={mode} onChange={setMode} />
          <EntitlementGateBadge decision={proGate} />
        </div>
      </div>

      {/* General & Calendar Mode Config */}
      <div className="rounded-xl border border-slate-800 bg-[var(--ws-panel)] p-4 space-y-4">
        <div className="flex flex-wrap items-center justify-between gap-3 border-b border-slate-800 pb-3">
          <label className="inline-flex items-center gap-2 text-xs font-semibold text-slate-200 cursor-pointer">
            <input
              type="checkbox"
              checked={cfg.enabled}
              onChange={(e) => setCfg({ ...cfg, enabled: e.target.checked })}
              className="rounded border-slate-700"
            />
            <span>{t('queue.booking.enableLabel')}</span>
          </label>
          <a
            href={basePublic}
            target="_blank"
            rel="noreferrer"
            className="inline-flex items-center gap-1.5 rounded-lg border border-blue-500/40 bg-blue-500/10 px-3 py-1 text-xs font-semibold text-blue-400 hover:bg-blue-500/20"
          >
            <ExternalLink className="w-3.5 h-3.5" />
            {t('queue.booking.openPublicLink')}
          </a>
        </div>

        <div className="grid gap-3 sm:grid-cols-3">
          <div>
            <label className="block text-[11px] text-slate-400 mb-1">
              {t('queue.booking.modeLabel')}
            </label>
            <select
              value={cfg.booking_mode}
              onChange={(e) => setCfg({ ...cfg, booking_mode: e.target.value })}
              className="w-full rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-3 py-2 text-xs text-slate-100"
            >
              <option value="time_window">{t('queue.booking.modeWindow')}</option>
              <option value="exact_time">{t('queue.booking.modeExact')}</option>
            </select>
          </div>
          <div>
            <label className="block text-[11px] text-slate-400 mb-1">
              {t('queue.booking.slotDuration')}
            </label>
            <input
              type="number"
              min={5}
              max={240}
              value={cfg.slot_duration_min}
              onChange={(e) =>
                setCfg({ ...cfg, slot_duration_min: Number(e.target.value) || 30 })
              }
              className="w-full rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-3 py-2 text-xs text-slate-100"
            />
          </div>
          <div>
            <label className="block text-[11px] text-slate-400 mb-1">
              {t('queue.booking.capacityPerSlot')}
            </label>
            <input
              type="number"
              min={1}
              max={100}
              value={cfg.max_bookings_per_slot}
              onChange={(e) =>
                setCfg({ ...cfg, max_bookings_per_slot: Number(e.target.value) || 1 })
              }
              className="w-full rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-3 py-2 text-xs text-slate-100"
            />
          </div>
        </div>

        {mode === 'pro' && (
          <div className="grid gap-3 sm:grid-cols-4 pt-2 border-t border-slate-800/80">
            <div>
              <label className="block text-[11px] text-slate-400 mb-1">
                {t('queue.booking.bufferMin')}
              </label>
              <input
                type="number"
                min={0}
                max={60}
                value={cfg.buffer_min}
                onChange={(e) => setCfg({ ...cfg, buffer_min: Number(e.target.value) || 0 })}
                className="w-full rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-3 py-2 text-xs text-slate-100"
              />
            </div>
            <div>
              <label className="block text-[11px] text-slate-400 mb-1">
                {t('queue.booking.minNotice')}
              </label>
              <input
                type="number"
                min={0}
                max={10080}
                value={cfg.min_notice_min}
                onChange={(e) => setCfg({ ...cfg, min_notice_min: Number(e.target.value) || 0 })}
                className="w-full rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-3 py-2 text-xs text-slate-100"
              />
            </div>
            <div>
              <label className="block text-[11px] text-slate-400 mb-1">
                {t('queue.booking.maxAdvanceDays')}
              </label>
              <input
                type="number"
                min={1}
                max={365}
                value={cfg.max_advance_days}
                onChange={(e) => setCfg({ ...cfg, max_advance_days: Number(e.target.value) || 30 })}
                className="w-full rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-3 py-2 text-xs text-slate-100"
              />
            </div>
            <div>
              <label className="block text-[11px] text-slate-400 mb-1">
                {t('queue.booking.checkinWindow')}
              </label>
              <input
                type="number"
                min={0}
                max={180}
                value={cfg.checkin_window_before_min}
                onChange={(e) =>
                  setCfg({ ...cfg, checkin_window_before_min: Number(e.target.value) || 30 })
                }
                className="w-full rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-3 py-2 text-xs text-slate-100"
              />
            </div>
          </div>
        )}

        {/* Weekly Calendar Schedule */}
        <div className="space-y-2 pt-2 border-t border-slate-800/80">
          <div className="text-xs font-semibold text-slate-300">
            {t('queue.booking.weeklySchedule')}
          </div>
          <div className="grid gap-2 sm:grid-cols-2 lg:grid-cols-4">
            {(cfg.weekly_schedule || []).map((day) => (
              <div
                key={day.day_of_week}
                className="rounded-lg border border-slate-800 bg-[var(--ws-recessed)] p-2.5 space-y-1.5"
              >
                <label className="flex items-center justify-between text-xs font-semibold text-slate-200 cursor-pointer">
                  <span>{t(WEEKDAY_KEYS[day.day_of_week] || 'queue.booking.dayMon')}</span>
                  <input
                    type="checkbox"
                    checked={day.open}
                    onChange={(e) => {
                      const next = (cfg.weekly_schedule || []).map((item) =>
                        item.day_of_week === day.day_of_week
                          ? { ...item, open: e.target.checked }
                          : item
                      );
                      setCfg({ ...cfg, weekly_schedule: next });
                    }}
                  />
                </label>
                <input
                  disabled={!day.open}
                  value={scheduleInputs[day.day_of_week] ?? rangesToText(day.ranges)}
                  onChange={(e) =>
                    setScheduleInputs((prev) => ({ ...prev, [day.day_of_week]: e.target.value }))
                  }
                  placeholder="09:00-13:00, 14:00-18:00"
                  className="w-full rounded border border-slate-700 bg-slate-950 px-2 py-1 text-[11px] font-mono text-slate-200 disabled:opacity-40"
                />
              </div>
            ))}
          </div>
        </div>

        {/* Ultra-Secure Website & App Integration */}
        <div className="space-y-3 pt-2 border-t border-slate-800/80">
          <div className="flex items-center justify-between gap-2">
            <h4 className="text-xs font-bold text-slate-200 flex items-center gap-1.5">
              <ShieldCheck className="w-4 h-4 text-emerald-400" />
              {t('queue.booking.securityTitle')}
            </h4>
            <div className="flex gap-2">
              <button
                type="button"
                onClick={() => void handleSaveConfig(true)}
                className="inline-flex items-center gap-1 rounded-lg border border-slate-700 px-2.5 py-1 text-[11px] text-slate-300 hover:text-white"
              >
                <RefreshCw className="w-3 h-3" />
                {t('queue.booking.rotateSecret')}
              </button>
              <button
                type="button"
                onClick={handleGenerateEmbedToken}
                className="inline-flex items-center gap-1 rounded-lg bg-emerald-600 hover:bg-emerald-500 px-3 py-1 text-[11px] font-semibold text-white"
              >
                <KeyRound className="w-3 h-3" />
                {t('queue.booking.generateToken')}
              </button>
            </div>
          </div>

          <div className="grid gap-3 md:grid-cols-[1fr_170px] items-start">
            <div className="space-y-2">
              <label className="block text-[11px] text-slate-400">
                {t('queue.booking.allowedOrigins')}
              </label>
              <textarea
                rows={2}
                value={cfg.allowed_embed_origins}
                onChange={(e) => setCfg({ ...cfg, allowed_embed_origins: e.target.value })}
                placeholder="https://studio.example.com&#10;https://portal.example.com"
                className="w-full rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-3 py-2 text-xs font-mono text-slate-100"
              />
              <label className="inline-flex items-center gap-2 text-xs text-slate-300 cursor-pointer">
                <input
                  type="checkbox"
                  checked={cfg.require_app_signature}
                  onChange={(e) => setCfg({ ...cfg, require_app_signature: e.target.checked })}
                />
                <span>{t('queue.booking.requireAppSig')}</span>
              </label>
            </div>
            <div className="rounded-xl border border-slate-800 bg-white p-2.5 flex flex-col items-center">
              <QRCodeSVG value={basePublic} size={116} />
              <span className="mt-1 text-[10px] font-mono text-slate-800">QR Book</span>
            </div>
          </div>

          {embedResult && (
            <div className="rounded-xl border border-emerald-500/30 bg-emerald-500/10 p-3 space-y-2 text-xs">
              <div className="flex items-center justify-between text-emerald-300 font-semibold">
                <span>
                  {t('queue.booking.tokenReady')} ({embedResult.expires_at.slice(0, 16)})
                </span>
                <button
                  type="button"
                  onClick={() => copyText(embedResult.iframe_snippet)}
                  className="inline-flex items-center gap-1 rounded bg-slate-900 px-2 py-1 text-[11px] text-emerald-400"
                >
                  <Copy className="w-3 h-3" />
                  {t('queue.booking.copyIframe')}
                </button>
              </div>
              <pre className="overflow-x-auto rounded bg-slate-950 p-2 text-[11px] text-slate-200 font-mono">
                {embedResult.iframe_snippet}
              </pre>
              <div className="flex items-center justify-between gap-2 text-[11px] font-mono text-slate-300">
                <span className="truncate">
                  X-WhySignage-Embed-Token: {embedResult.embed_token}
                </span>
                <button
                  type="button"
                  onClick={() => copyText(embedResult.embed_token)}
                  className="shrink-0 text-emerald-400 hover:underline"
                >
                  Copy Token
                </button>
              </div>
            </div>
          )}
        </div>

        <div className="flex justify-end">
          <button
            type="button"
            onClick={() => void handleSaveConfig(false)}
            className="rounded-lg bg-blue-600 hover:bg-blue-500 px-4 py-2 text-xs font-semibold text-white"
          >
            {t('queue.booking.save')}
          </button>
        </div>
      </div>

      {/* Holidays & Calendar Exceptions */}
      <div className="rounded-xl border border-slate-800 bg-[var(--ws-panel)] p-4 space-y-3">
        <h4 className="text-xs font-bold text-slate-200">{t('queue.booking.exceptionsTitle')}</h4>
        <form onSubmit={handleAddException} className="grid gap-2 sm:grid-cols-5 items-center">
          <input
            type="date"
            value={excDate}
            onChange={(e) => setExcDate(e.target.value)}
            required
            className="rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-3 py-1.5 text-xs text-slate-100"
          />
          <label className="inline-flex items-center gap-1.5 text-xs text-slate-300">
            <input
              type="checkbox"
              checked={excClosed}
              onChange={(e) => setExcClosed(e.target.checked)}
            />
            <span>{t('queue.booking.closedFullDay')}</span>
          </label>
          <input
            value={excClosed ? excNote : excRanges}
            onChange={(e) => (excClosed ? setExcNote(e.target.value) : setExcRanges(e.target.value))}
            placeholder={excClosed ? t('queue.booking.exceptionNote') : '10:00-14:00'}
            className="sm:col-span-2 rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-3 py-1.5 text-xs text-slate-100"
          />
          <button
            type="submit"
            className="inline-flex items-center justify-center gap-1 rounded-lg bg-slate-800 hover:bg-slate-700 px-3 py-1.5 text-xs font-semibold text-slate-100"
          >
            <Plus className="w-3.5 h-3.5" />
            {t('queue.booking.add')}
          </button>
        </form>
        {exceptions.length > 0 && (
          <div className="divide-y divide-slate-800 text-xs">
            {exceptions.map((ex) => (
              <div key={ex.id} className="py-1.5 flex items-center justify-between text-slate-300">
                <span>
                  <strong className="font-mono text-amber-400">{ex.exception_date}</strong> ·{' '}
                  {ex.is_closed ? t('queue.booking.closedFullDay') : rangesToText(ex.custom_ranges)}
                  {ex.note ? ` (${ex.note})` : ''}
                </span>
                <button
                  type="button"
                  onClick={() => void handleDeleteException(ex.id)}
                  className="text-rose-400 hover:text-rose-300"
                >
                  <Trash2 className="w-3.5 h-3.5" />
                </button>
              </div>
            ))}
          </div>
        )}
      </div>

      {/* Appointments Agenda */}
      <div className="rounded-xl border border-slate-800 bg-[var(--ws-panel)] p-4 space-y-3">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <h4 className="text-xs font-bold text-slate-200">{t('queue.booking.agendaTitle')}</h4>
          <div className="flex flex-wrap gap-2 items-center">
            <input
              type="date"
              value={dateFilter}
              onChange={(e) => setDateFilter(e.target.value)}
              className="rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-2.5 py-1 text-xs text-slate-100"
            />
            <select
              value={statusFilter}
              onChange={(e) => setStatusFilter(e.target.value)}
              className="rounded-lg border border-slate-700 bg-[var(--ws-recessed)] px-2.5 py-1 text-xs text-slate-100"
            >
              <option value="all">{t('queue.booking.all')}</option>
              <option value="confirmed">{t('queue.booking.statusConfirmed')}</option>
              <option value="checked_in">{t('queue.booking.statusCheckedIn')}</option>
              <option value="cancelled">{t('queue.booking.statusCancelled')}</option>
              <option value="no_show">{t('queue.booking.statusNoShow')}</option>
            </select>
            <button
              type="button"
              onClick={handleExportCSV}
              className="inline-flex items-center gap-1 rounded-lg border border-slate-700 px-2.5 py-1 text-xs text-slate-200 hover:bg-slate-800"
            >
              <Download className="w-3.5 h-3.5" />
              CSV
            </button>
          </div>
        </div>

        {appointments.length === 0 ? (
          <div className="text-xs text-slate-400 py-4 text-center">
            {t('queue.booking.agendaEmpty')}
          </div>
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full text-left text-xs border-collapse">
              <thead>
                <tr className="border-b border-slate-800 text-slate-400">
                  <th className="py-2 pr-2">Ref</th>
                  <th className="py-2 px-2">{t('queue.booking.dateSlot')}</th>
                  <th className="py-2 px-2">{t('queue.booking.customer')}</th>
                  <th className="py-2 px-2">{t('queue.servicesTitle')}</th>
                  <th className="py-2 px-2">{t('queue.booking.statusCol')}</th>
                  <th className="py-2 pl-2 text-right">{t('queue.booking.actionsCol')}</th>
                </tr>
              </thead>
              <tbody>
                {appointments.map((a) => (
                  <tr key={a.id} className="border-b border-slate-800/60 text-slate-200">
                    <td className="py-2 pr-2 font-mono font-bold text-emerald-400">
                      {a.reference_code}
                    </td>
                    <td className="py-2 px-2 font-mono">
                      {a.appointment_date} {a.slot_start}–{a.slot_end}
                    </td>
                    <td className="py-2 px-2">
                      <div className="font-semibold">{a.customer_name}</div>
                      <div className="text-[11px] text-slate-400">
                        {a.customer_email || a.customer_phone}
                      </div>
                    </td>
                    <td className="py-2 px-2">{a.service_name}</td>
                    <td className="py-2 px-2">
                      <span className="rounded-full bg-slate-800 px-2 py-0.5 text-[11px]">
                        {a.status}
                        {a.ticket_code ? ` · ${a.ticket_code}` : ''}
                      </span>
                    </td>
                    <td className="py-2 pl-2 text-right space-x-1 whitespace-nowrap">
                      {(a.status === 'confirmed' || a.status === 'pending') && (
                        <>
                          <button
                            type="button"
                            onClick={() => void handleCheckIn(a.id)}
                            className="inline-flex items-center gap-1 rounded bg-emerald-600 hover:bg-emerald-500 px-2 py-1 text-[11px] font-semibold text-white"
                          >
                            <CheckCircle2 className="w-3 h-3" />
                            {t('queue.booking.checkInBtn')}
                          </button>
                          <button
                            type="button"
                            onClick={() => void handleStatusChange(a.id, 'no_show')}
                            title="No-show"
                            className="inline-flex items-center rounded border border-slate-700 px-2 py-1 text-[11px] text-amber-400"
                          >
                            <UserX className="w-3 h-3" />
                          </button>
                        </>
                      )}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </div>
    </div>
  );
};
