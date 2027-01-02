import { TemplateDay } from './TemplateDay';
import React, { useState } from 'react';
import { Clock, Edit3, Globe, Plus, Power, Trash2, X } from 'lucide-react';
import { api } from '../api';
import { useI18n } from '../i18n';
import type {
  Device,
  MediaAsset,
  ScheduleTimeMode,
  Template,
  TemplateSchedule,
  ZoneOverride,
} from '../types';

interface OverridesViewProps {
  overrides: ZoneOverride[];
  media: MediaAsset[];
  templates?: Template[];
  devices?: Device[];
  templateSchedules?: TemplateSchedule[];
  onRefresh: () => Promise<void>;
  onNotify: (msg: string) => void;
}

const WEEKDAY_OPTIONS = [
  { val: 1, label: 'Lun' },
  { val: 2, label: 'Mar' },
  { val: 3, label: 'Mer' },
  { val: 4, label: 'Gio' },
  { val: 5, label: 'Ven' },
  { val: 6, label: 'Sab' },
  { val: 0, label: 'Dom' },
];

export const OverridesView: React.FC<OverridesViewProps> = ({
  overrides,
  media,
  templates = [],
  devices = [],
  templateSchedules = [],
  onRefresh,
  onNotify,
}) => {
  const { t, locale } = useI18n();
  const [editingOvId, setEditingOvId] = useState<string | null>(null);
  const [name, setName] = useState('');
  const [zoneId, setZoneId] = useState('zone-1');
  const [priority, setPriority] = useState(3);
  const [mediaId, setMediaId] = useState('');
  const [url, setUrl] = useState('');
  const [recurrence, setRecurrence] = useState('daily');
  const [customDays, setCustomDays] = useState<string[]>(['mon', 'wed', 'fri']);
  const [dailyStart, setDailyStart] = useState('12:00');
  const [dailyEnd, setDailyEnd] = useState('12:05');
  const [ovTimeMode, setOvTimeMode] = useState<ScheduleTimeMode>('utc');
  const [targetDeviceId, setTargetDeviceId] = useState('');
  const [targetTagExpr, setTargetTagExpr] = useState('');
  const [tagExprPreview, setTagExprPreview] = useState<{ count?: number; error?: string } | null>(null);
  const [singleStartIso, setSingleStartIso] = useState('');
  const [singleEndIso, setSingleEndIso] = useState('');

  const [editingTplSchedId, setEditingTplSchedId] = useState<string | null>(null);
  const [tplSchedName, setTplSchedName] = useState('');
  const [tplSchedTemplateId, setTplSchedTemplateId] = useState('');
  const [tplSchedDeviceId, setTplSchedDeviceId] = useState('');
  const [tplSchedStart, setTplSchedStart] = useState('08:00');
  const [tplSchedEnd, setTplSchedEnd] = useState('12:00');
  const [tplSchedDays, setTplSchedDays] = useState<number[]>([]);
  const [tplSchedStartDate, setTplSchedStartDate] = useState('');
  const [tplSchedEndDate, setTplSchedEndDate] = useState('');
  const [tplSchedPriority, setTplSchedPriority] = useState(5);
  const [tplSchedTimeMode, setTplSchedTimeMode] = useState<ScheduleTimeMode>('utc');

  const resetOverrideForm = () => {
    setEditingOvId(null);
    setName('');
    setZoneId('zone-1');
    setPriority(3);
    setMediaId('');
    setUrl('');
    setRecurrence('daily');
    setCustomDays(['mon', 'wed', 'fri']);
    setDailyStart('12:00');
    setDailyEnd('12:05');
    setOvTimeMode('utc');
    setTargetDeviceId('');
    setTargetTagExpr('');
    setTagExprPreview(null);
    setSingleStartIso('');
    setSingleEndIso('');
  };

  const resetTplSchedForm = () => {
    setEditingTplSchedId(null);
    setTplSchedName('');
    setTplSchedTemplateId('');
    setTplSchedDeviceId('');
    setTplSchedStart('08:00');
    setTplSchedEnd('12:00');
    setTplSchedDays([]);
    setTplSchedStartDate('');
    setTplSchedEndDate('');
    setTplSchedPriority(5);
    setTplSchedTimeMode('utc');
  };

  const inferOverrideMediaType = (chosenMediaId: string, rawUrl: string): string => {
    const asset = media.find((m) => m.id === chosenMediaId);
    if (asset) {
      if (asset.mime_type.startsWith('video/')) return 'video';
      if (asset.mime_type.startsWith('audio/')) return 'audio';
      if (
        asset.mime_type === 'application/pdf' ||
        /officedocument|ms-powerpoint|msword|ms-excel|opendocument/i.test(asset.mime_type)
      ) {
        return 'pdf';
      }
      if (
        asset.mime_type === 'application/vnd.whysignage.html5+zip' ||
        asset.mime_type === 'application/zip'
      ) {
        return 'web';
      }
      if (asset.mime_type.startsWith('image/')) return 'image';
    }
    const cleanUrl = rawUrl.trim().toLowerCase();
    if (cleanUrl) {
      if (
        cleanUrl.startsWith('rtsp://') ||
        cleanUrl.startsWith('rtmp://') ||
        cleanUrl.includes('.m3u8') ||
        cleanUrl.includes('.mpd')
      ) {
        return 'stream';
      }
      if (priority === 1 && cleanUrl.startsWith('emergency://')) {
        return 'emergency';
      }
      return 'web';
    }
    return priority === 1 ? 'emergency' : 'image';
  };

  const toUtcIsoIfSet = (localVal: string): string | undefined => {
    if (!localVal.trim()) return undefined;
    const d = new Date(localVal);
    return Number.isNaN(d.getTime()) ? undefined : d.toISOString();
  };

  const utcIsoToLocalInput = (iso?: string): string => {
    if (!iso || !iso.trim()) return '';
    const d = new Date(iso);
    if (Number.isNaN(d.getTime())) return iso.slice(0, 16);
    const pad = (n: number) => String(n).padStart(2, '0');
    return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`;
  };

  const handleSaveOverride = async (e: React.FormEvent) => {
    e.preventDefault();
    const resolvedType = inferOverrideMediaType(mediaId, url);
    const startTimeUtc = recurrence === '' ? toUtcIsoIfSet(singleStartIso) : undefined;
    const endTimeUtc = recurrence === '' ? toUtcIsoIfSet(singleEndIso) : undefined;
    const effectiveRecurrence =
      recurrence === 'custom'
        ? customDays.length > 0
          ? customDays.join(',')
          : 'daily'
        : recurrence;
    const payload: Partial<ZoneOverride> = {
      name: name || 'Slot Programmato',
      zone_id: zoneId,
      target_device_ids: targetDeviceId ? [targetDeviceId] : [],
      target_tag_expr: targetTagExpr.trim(),
      priority,
      media_id: mediaId,
      media_type: resolvedType,
      url,
      recurrence_rule: effectiveRecurrence,
      daily_start_hhmm: dailyStart,
      daily_end_hhmm: dailyEnd,
      ...(startTimeUtc ? { start_time_utc: startTimeUtc } : {}),
      ...(endTimeUtc ? { end_time_utc: endTimeUtc } : {}),
      time_mode: ovTimeMode,
      enabled: true,
    };
    if (editingOvId) {
      const existing = overrides.find((x) => x.id === editingOvId);
      await api.updateOverride(editingOvId, {
        ...existing,
        ...payload,
        enabled: existing?.enabled ?? true,
      });
      onNotify('Override programmato aggiornato');
    } else {
      await api.createOverride(payload);
      onNotify('Override programmato salvato');
    }
    resetOverrideForm();
    await onRefresh();
  };

  const handleSaveTemplateSchedule = async () => {
    if (!tplSchedName.trim() || !tplSchedTemplateId) return;
    const payload: Partial<TemplateSchedule> = {
      name: tplSchedName.trim(),
      template_id: tplSchedTemplateId,
      target_device_ids: tplSchedDeviceId ? [tplSchedDeviceId] : [],
      days_of_week: tplSchedDays,
      start_date: tplSchedStartDate.trim() || undefined,
      end_date: tplSchedEndDate.trim() || undefined,
      start_hhmm: tplSchedStart,
      end_hhmm: tplSchedEnd,
      time_mode: tplSchedTimeMode,
      priority: Number(tplSchedPriority) || 5,
      enabled: true,
    };
    if (editingTplSchedId) {
      const existing = templateSchedules.find((x) => x.id === editingTplSchedId);
      await api.updateTemplateSchedule(editingTplSchedId, {
        ...existing,
        ...payload,
        enabled: existing?.enabled ?? true,
      });
      onNotify('Fascia cambio template aggiornata!');
    } else {
      await api.createTemplateSchedule(payload);
      onNotify('Cambio template programmato salvato!');
    }
    resetTplSchedForm();
    await onRefresh();
  };

  const renderTimeModeBadge = (mode?: string) => {
    const isLocal = mode === 'local';
    return (
      <span
        className={`inline-flex items-center gap-1 rounded-full border px-2 py-0.5 text-[10px] font-semibold ${
          isLocal
            ? 'border-emerald-500/40 bg-emerald-500/15 text-emerald-300'
            : 'border-indigo-500/40 bg-indigo-500/15 text-indigo-300'
        }`}
      >
        <Globe className="w-2.5 h-2.5" />
        {isLocal ? 'Locale Display' : 'UTC'}
      </span>
    );
  };

  return (
    <div className="grid grid-cols-1 lg:grid-cols-2 gap-6">
      <form
        onSubmit={handleSaveOverride}
        className="rounded-xl border border-slate-800 bg-slate-900/70 p-4 space-y-3 text-xs"
      >
        <div className="flex items-center justify-between gap-2">
          <h3 className="text-sm font-semibold text-white flex items-center gap-2">
            <Plus className="w-4 h-4 text-indigo-400" />
            {editingOvId ? 'Modifica Override' : t('overrides.title')}
          </h3>
          {editingOvId && (
            <button
              type="button"
              onClick={resetOverrideForm}
              className="inline-flex items-center gap-1 text-[11px] text-slate-300 hover:text-white"
            >
              <X className="w-3.5 h-3.5" />
              Annulla
            </button>
          )}
        </div>

        <input
          required
          placeholder="Nome (es. Promo Pranzo 12:00)"
          value={name}
          onChange={(e) => setName(e.target.value)}
          className="w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-white"
        />

        <div className="grid grid-cols-1 sm:grid-cols-3 gap-2">
          <div>
            <label className="text-slate-400">Zone ID (* per tutte)</label>
            <input
              value={zoneId}
              onChange={(e) => setZoneId(e.target.value)}
              className="w-full mt-1 rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-white"
            />
          </div>
          <div>
            <label className="text-slate-400">Priorità</label>
            <select
              value={priority}
              onChange={(e) => setPriority(Number(e.target.value))}
              className="w-full mt-1 rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-white"
            >
              <option value={1}>1 — Emergency Override</option>
              <option value={2}>2 — Trigger Esterno</option>
              <option value={3}>3 — Timed Slot (Req. 24)</option>
            </select>
          </div>
          <div>
            <label className="text-slate-400">Fuso Orario</label>
            <select
              aria-label="Fuso orario override"
              value={ovTimeMode}
              onChange={(e) => setOvTimeMode(e.target.value as ScheduleTimeMode)}
              className="w-full mt-1 rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-white"
            >
              <option value="utc">Orario Assoluto UTC</option>
              <option value="local">Orario Locale Display</option>
            </select>
          </div>
        </div>

        <div className="grid grid-cols-3 gap-2">
          <div>
            <label className="text-slate-400">Ricorrenza</label>
            <select
              aria-label="Ricorrenza override"
              value={recurrence}
              onChange={(e) => setRecurrence(e.target.value)}
              className="w-full mt-1 rounded-lg border border-slate-700 bg-slate-950 px-2 py-1.5 text-white"
            >
              <option value="daily">Ogni giorno</option>
              <option value="weekdays">Lun-Ven</option>
              <option value="weekends">Sab-Dom (Weekend)</option>
              <option value="custom">Giorni specifici...</option>
              <option value="">Singola</option>
            </select>
          </div>
          <div>
            <label className="text-slate-400">
              Inizio (HH:MM {ovTimeMode === 'local' ? 'Locale' : 'UTC'})
            </label>
            <input
              value={dailyStart}
              onChange={(e) => setDailyStart(e.target.value)}
              className="w-full mt-1 rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-white font-mono"
            />
          </div>
          <div>
            <label className="text-slate-400">
              Fine (HH:MM {ovTimeMode === 'local' ? 'Locale' : 'UTC'})
            </label>
            <input
              value={dailyEnd}
              onChange={(e) => setDailyEnd(e.target.value)}
              className="w-full mt-1 rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-white font-mono"
            />
          </div>
        </div>

        {recurrence === 'custom' && (
          <div className="flex flex-wrap gap-1.5" role="group" aria-label="Giorni specifici override">
            {[
              { code: 'mon', label: 'Lun' },
              { code: 'tue', label: 'Mar' },
              { code: 'wed', label: 'Mer' },
              { code: 'thu', label: 'Gio' },
              { code: 'fri', label: 'Ven' },
              { code: 'sat', label: 'Sab' },
              { code: 'sun', label: 'Dom' },
            ].map((d) => {
              const active = customDays.includes(d.code);
              return (
                <button
                  key={d.code}
                  type="button"
                  aria-pressed={active}
                  onClick={() =>
                    setCustomDays((prev) =>
                      prev.includes(d.code) ? prev.filter((x) => x !== d.code) : [...prev, d.code]
                    )
                  }
                  className={`rounded-lg border px-2.5 py-1 text-[11px] font-semibold transition-colors ${
                    active
                      ? 'border-indigo-500 bg-indigo-600/25 text-indigo-200'
                      : 'border-slate-700 bg-slate-950 text-slate-400 hover:text-white'
                  }`}
                >
                  {d.label}
                </button>
              );
            })}
          </div>
        )}

        <p className="text-[11px] text-slate-400">
          {ovTimeMode === 'local'
            ? 'Relativo al fuso orario locale di ogni display (es. le 12:00 a Milano e le 12:00 a New York).'
            : 'Assoluto UTC sincronizzato via NTP: scatta nello stesso istante in tutto il mondo.'}
        </p>

        {recurrence === '' && (
          <div className="grid grid-cols-1 sm:grid-cols-2 gap-2">
            <label className="block text-slate-400">
              Inizio finestra singola
              <input
                aria-label="Inizio finestra singola"
                type="datetime-local"
                value={singleStartIso}
                onChange={(e) => setSingleStartIso(e.target.value)}
                className="w-full mt-1 rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-white"
              />
            </label>
            <label className="block text-slate-400">
              Fine finestra singola
              <input
                aria-label="Fine finestra singola"
                type="datetime-local"
                value={singleEndIso}
                onChange={(e) => setSingleEndIso(e.target.value)}
                className="w-full mt-1 rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-white"
              />
            </label>
          </div>
        )}

        <div>
          <label className="text-slate-400">Dispositivo Target</label>
          <select
            aria-label="Dispositivo Target Override"
            value={targetDeviceId}
            onChange={(e) => setTargetDeviceId(e.target.value)}
            className="w-full mt-1 rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-2 text-white"
          >
            <option value="">Tutti gli schermi del workspace</option>
            {devices
              .filter((d) => d.pairing_status === 'approved')
              .map((d) => (
                <option key={d.id} value={d.id}>
                  {d.name || d.hostname} ({d.os_type})
                </option>
              ))}
          </select>
        </div>

        <div>
          <label htmlFor="override-target-tag-expr" className="text-slate-400">
            Espressione Tag Destinatari (opzionale)
          </label>
          <div className="flex gap-2 mt-1">
            <input
              id="override-target-tag-expr"
              aria-label="Espressione Tag Destinatari Override"
              value={targetTagExpr}
              onChange={(e) => {
                setTargetTagExpr(e.target.value);
                setTagExprPreview(null);
              }}
              placeholder="es. location:milano && !zone:magazzino"
              className="flex-1 rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-2 text-white font-mono"
            />
            <button
              type="button"
              onClick={async () => {
                try {
                  const res = await api.previewTagExpr(targetTagExpr, 'devices');
                  setTagExprPreview({ count: res.matched_count });
                } catch (err) {
                  setTagExprPreview({
                    error: err instanceof Error ? err.message : 'Espressione non valida',
                  });
                }
              }}
              className="rounded-lg border border-slate-700 bg-slate-800 hover:bg-slate-700 px-3 py-2 text-xs font-semibold text-white shrink-0"
            >
              Testa
            </button>
          </div>
          {tagExprPreview?.error && (
            <div className="mt-1 text-[11px] text-rose-300">{tagExprPreview.error}</div>
          )}
          {typeof tagExprPreview?.count === 'number' && !tagExprPreview.error && (
            <div className="mt-1 text-[11px] text-emerald-300">
              {tagExprPreview.count} display corrispondenti
            </div>
          )}
        </div>

        <select
          aria-label="Seleziona Media Override"
          value={mediaId}
          onChange={(e) => setMediaId(e.target.value)}
          className="w-full rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-2 text-white"
        >
          <option value="">-- Seleziona Media (o inserisci URL sotto) --</option>
          {media.map((m) => (
            <option key={m.id} value={m.id}>
              {m.filename}
            </option>
          ))}
        </select>

        <input
          placeholder="Oppure URL Web (https://...)"
          value={url}
          onChange={(e) => setUrl(e.target.value)}
          className="w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-white"
        />

        <button
          type="submit"
          className="w-full rounded-lg bg-indigo-600 hover:bg-indigo-500 py-2 font-semibold text-white"
        >
          {editingOvId ? 'Aggiorna Override' : 'Salva Override'}
        </button>
      </form>

      <div className="rounded-xl border border-slate-800 bg-slate-900/70 p-4 space-y-3">
        <h3 className="text-sm font-semibold text-white flex items-center gap-2">
          <Clock className="w-4 h-4 text-indigo-400" />
          Override Attivi ({overrides.length})
        </h3>
        {overrides.map((ov) => (
          <div
            key={ov.id}
            className="flex items-center justify-between gap-2 rounded-xl border border-slate-800 bg-slate-950/70 p-3 text-xs"
          >
            <div className="min-w-0">
              <div className="flex flex-wrap items-center gap-2 font-semibold text-white">
                <span>
                  [P{ov.priority}] {ov.name}
                </span>
                {renderTimeModeBadge(ov.time_mode)}
                {ov.target_tag_expr && (
                  <span className="rounded-full border border-amber-500/40 bg-amber-500/15 px-2 py-0.5 text-[10px] font-mono text-amber-200">
                    Tag: {ov.target_tag_expr}
                  </span>
                )}
                {!ov.enabled && (
                  <span className="rounded-full bg-slate-800 px-2 py-0.5 text-[10px] text-slate-300">
                    Disattivato
                  </span>
                )}
              </div>
              <div className="text-slate-400 mt-0.5 font-mono">
                Zona: {ov.zone_id} • {ov.daily_start_hhmm}–{ov.daily_end_hhmm} (
                {(() => {
                  const r = (ov.recurrence_rule || '').trim().toLowerCase();
                  if (!r) return 'singola';
                  if (r === 'daily' || r === 'always') return 'ogni giorno';
                  if (r === 'weekdays') return 'lun-ven';
                  if (r === 'weekends') return 'sab-dom';
                  return ov.recurrence_rule;
                })()}
                )
              </div>
            </div>
            <div className="flex items-center gap-1.5 shrink-0">
              <button
                type="button"
                aria-label={`Stato override ${ov.name}`}
                title={ov.enabled ? 'Disattiva override' : 'Attiva override'}
                onClick={async () => {
                  await api.updateOverride(ov.id, { ...ov, enabled: !ov.enabled });
                  await onRefresh();
                  onNotify(ov.enabled ? 'Override disattivato' : 'Override attivato');
                }}
                className={`rounded-lg border p-1.5 ${
                  ov.enabled
                    ? 'border-emerald-500/40 bg-emerald-500/15 text-emerald-300'
                    : 'border-slate-700 bg-slate-900 text-slate-400'
                }`}
              >
                <Power className="w-3.5 h-3.5" />
              </button>
              <button
                type="button"
                aria-label={`Modifica override ${ov.name}`}
                onClick={() => {
                  setEditingOvId(ov.id);
                  setName(ov.name || '');
                  setZoneId(ov.zone_id || 'zone-1');
                  setPriority(ov.priority || 3);
                  setTargetDeviceId((ov.target_device_ids || [])[0] || '');
                  setTargetTagExpr(ov.target_tag_expr || '');
                  setTagExprPreview(null);
                  setMediaId(ov.media_id || '');
                  setUrl(ov.url || '');
                  const rule = (ov.recurrence_rule || '').trim().toLowerCase();
                  if (rule === '' || rule === 'daily' || rule === 'weekdays' || rule === 'weekends') {
                    setRecurrence(rule);
                  } else {
                    setRecurrence('custom');
                    const mapTok: Record<string, string> = {
                      mon: 'mon', mo: 'mon', '1': 'mon',
                      tue: 'tue', tu: 'tue', '2': 'tue',
                      wed: 'wed', we: 'wed', '3': 'wed',
                      thu: 'thu', th: 'thu', '4': 'thu',
                      fri: 'fri', fr: 'fri', '5': 'fri',
                      sat: 'sat', sa: 'sat', '6': 'sat',
                      sun: 'sun', su: 'sun', '0': 'sun', '7': 'sun',
                    };
                    const cleanSpec = rule.startsWith('rrule:')
                      ? (rule.split(';').find((p) => p.startsWith('byday='))?.replace('byday=', '') ?? '')
                      : rule;
                    const parsedDays = cleanSpec
                      .split(',')
                      .map((s) => mapTok[s.trim()])
                      .filter((v): v is string => Boolean(v));
                    setCustomDays(parsedDays.length > 0 ? parsedDays : ['mon', 'wed', 'fri']);
                  }
                  setDailyStart(ov.daily_start_hhmm || '12:00');
                  setDailyEnd(ov.daily_end_hhmm || '12:05');
                  setOvTimeMode(ov.time_mode === 'local' ? 'local' : 'utc');
                  setTargetDeviceId(ov.target_device_ids?.[0] || '');
                  setSingleStartIso(utcIsoToLocalInput(ov.start_time_utc));
                  setSingleEndIso(utcIsoToLocalInput(ov.end_time_utc));
                }}
                className="rounded-lg border border-slate-700 bg-slate-900 p-1.5 text-slate-300 hover:text-white"
              >
                <Edit3 className="w-3.5 h-3.5" />
              </button>
              <button
                type="button"
                aria-label={`Elimina override ${ov.name}`}
                onClick={async () => {
                  await api.deleteOverride(ov.id);
                  await onRefresh();
                }}
                className="text-rose-400 p-1.5"
              >
                <Trash2 className="w-4 h-4" />
              </button>
            </div>
          </div>
        ))}
      </div>

      {/* v1.4.0 Template-Switching Dayparting Schedules */}
      <div className="lg:col-span-2 rounded-xl border border-slate-800 bg-slate-900/70 p-4 space-y-4">
        <div className="flex items-center justify-between gap-2">
          <h3 className="text-sm font-semibold text-white flex items-center gap-2">
            <Clock className="w-4 h-4 text-emerald-400" />
            Pianificazione Template (Dayparting Avanzato)
          </h3>
          {editingTplSchedId && (
            <button
              type="button"
              onClick={resetTplSchedForm}
              className="inline-flex items-center gap-1 text-xs text-slate-300 hover:text-white"
            >
              <X className="w-3.5 h-3.5" />
              Annulla modifica
            </button>
          )}
        </div>

        <div className="grid grid-cols-1 md:grid-cols-7 gap-2 text-xs">
          <input
            aria-label="Nome Fascia Template"
            placeholder="es. Menu Mattina"
            value={tplSchedName}
            onChange={(e) => setTplSchedName(e.target.value)}
            className="rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-2 text-white"
          />
          <select
            aria-label="Template Dayparting"
            value={tplSchedTemplateId}
            onChange={(e) => setTplSchedTemplateId(e.target.value)}
            className="rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-2 text-white"
          >
            <option value="">-- Seleziona Template --</option>
            {templates.map((tpl) => (
              <option key={tpl.id} value={tpl.id}>
                {tpl.name}
              </option>
            ))}
          </select>
          <select
            aria-label="Dispositivo Target Template"
            value={tplSchedDeviceId}
            onChange={(e) => setTplSchedDeviceId(e.target.value)}
            className="rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-2 text-white"
          >
            <option value="">Tutti gli schermi</option>
            {devices
              .filter((d) => d.pairing_status === 'approved')
              .map((d) => (
                <option key={d.id} value={d.id}>
                  {d.name}
                </option>
              ))}
          </select>
          <select
            aria-label="Fuso Orario Fascia Template"
            value={tplSchedTimeMode}
            onChange={(e) => setTplSchedTimeMode(e.target.value as ScheduleTimeMode)}
            className="rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-2 text-white"
          >
            <option value="utc">Orario Assoluto UTC</option>
            <option value="local">Orario Locale Display</option>
          </select>
          <input
            aria-label="Inizio Template HH:MM"
            value={tplSchedStart}
            onChange={(e) => setTplSchedStart(e.target.value)}
            placeholder="08:00"
            className="rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-2 text-white font-mono"
          />
          <input
            aria-label="Fine Template HH:MM"
            value={tplSchedEnd}
            onChange={(e) => setTplSchedEnd(e.target.value)}
            placeholder="12:00"
            className="rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-2 text-white font-mono"
          />
          <button
            type="button"
            onClick={() => void handleSaveTemplateSchedule()}
            className="rounded-lg bg-emerald-600 hover:bg-emerald-500 px-3 py-2 font-semibold text-white"
          >
            {editingTplSchedId ? 'Salva Modifiche' : 'Aggiungi Fascia'}
          </button>
        </div>

        <div className="grid grid-cols-1 sm:grid-cols-3 gap-2 text-xs">
          <label className="block">
            <span className="text-[11px] text-slate-400">Data Inizio (opzionale)</span>
            <input
              aria-label="Data Inizio Fascia Template"
              type="date"
              value={tplSchedStartDate}
              onChange={(e) => setTplSchedStartDate(e.target.value)}
              className="mt-0.5 w-full rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-white font-mono"
            />
          </label>
          <label className="block">
            <span className="text-[11px] text-slate-400">Data Fine (opzionale)</span>
            <input
              aria-label="Data Fine Fascia Template"
              type="date"
              value={tplSchedEndDate}
              onChange={(e) => setTplSchedEndDate(e.target.value)}
              className="mt-0.5 w-full rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-white font-mono"
            />
          </label>
          <label className="block">
            <span className="text-[11px] text-slate-400">Priorità Fascia</span>
            <input
              aria-label="Priorità Fascia Template"
              type="number"
              min={1}
              max={100}
              value={tplSchedPriority}
              onChange={(e) => setTplSchedPriority(Number(e.target.value) || 5)}
              className="mt-0.5 w-full rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-white font-mono"
            />
          </label>
        </div>

        <div className="flex flex-wrap items-center gap-1.5 text-xs">
          <span className="text-slate-400 mr-1">Giorni attivi (vuoto = tutti):</span>
          {WEEKDAY_OPTIONS.map((d) => {
            const active = tplSchedDays.includes(d.val);
            return (
              <button
                key={d.val}
                type="button"
                onClick={() =>
                  setTplSchedDays((cur) =>
                    active ? cur.filter((x) => x !== d.val) : [...cur, d.val]
                  )
                }
                className={`rounded px-2 py-0.5 text-[11px] font-semibold border ${
                  active
                    ? 'bg-emerald-600 text-white border-emerald-500'
                    : 'bg-slate-950 text-slate-300 border-slate-700'
                }`}
              >
                {d.label}
              </button>
            );
          })}
        </div>

        <div className="space-y-2">
          {templateSchedules.length > 0 && <TemplateDay lang={locale} devices={devices} templates={templates} schedules={templateSchedules} />}
          {templateSchedules.map((ts) => (
            <div
              key={ts.id}
              className="flex items-center justify-between gap-2 rounded-xl border border-slate-800 bg-slate-950/70 p-3 text-xs"
            >
              <div className="flex flex-wrap items-center gap-2 min-w-0">
                <span className="font-semibold text-white">{ts.name}</span>
                {renderTimeModeBadge(ts.time_mode)}
                {!ts.enabled && (
                  <span className="rounded-full bg-slate-800 px-2 py-0.5 text-[10px] text-slate-300">
                    Disattivato
                  </span>
                )}
                <span className="text-slate-400 font-mono">
                  Template: {templates.find((t) => t.id === ts.template_id)?.name || ts.template_id} • {ts.start_hhmm}–{ts.end_hhmm}
                  {ts.start_date || ts.end_date ? ` (${ts.start_date || '...'}→${ts.end_date || '...'})` : ''} • P{ts.priority ?? 5}
                </span>
              </div>
              <div className="flex items-center gap-1.5 shrink-0">
                <button
                  type="button"
                  aria-label={`Stato fascia ${ts.name}`}
                  onClick={async () => {
                    await api.updateTemplateSchedule(ts.id, { ...ts, enabled: !ts.enabled });
                    await onRefresh();
                    onNotify(ts.enabled ? 'Fascia template disattivata' : 'Fascia template attivata');
                  }}
                  className={`rounded-lg border p-1.5 ${
                    ts.enabled
                      ? 'border-emerald-500/40 bg-emerald-500/15 text-emerald-300'
                      : 'border-slate-700 bg-slate-900 text-slate-400'
                  }`}
                >
                  <Power className="w-3.5 h-3.5" />
                </button>
                <button
                  type="button"
                  aria-label={`Modifica fascia ${ts.name}`}
                  onClick={() => {
                    setEditingTplSchedId(ts.id);
                    setTplSchedName(ts.name);
                    setTplSchedTemplateId(ts.template_id);
                    setTplSchedDeviceId(ts.target_device_ids?.[0] || '');
                    setTplSchedStart(ts.start_hhmm || '08:00');
                    setTplSchedEnd(ts.end_hhmm || '12:00');
                    setTplSchedDays(ts.days_of_week || []);
                    setTplSchedStartDate(ts.start_date || '');
                    setTplSchedEndDate(ts.end_date || '');
                    setTplSchedPriority(ts.priority ?? 5);
                    setTplSchedTimeMode(ts.time_mode === 'local' ? 'local' : 'utc');
                  }}
                  className="rounded-lg border border-slate-700 bg-slate-900 p-1.5 text-slate-300 hover:text-white"
                >
                  <Edit3 className="w-3.5 h-3.5" />
                </button>
                <button
                  type="button"
                  aria-label={`Elimina fascia ${ts.name}`}
                  onClick={async () => {
                    await api.deleteTemplateSchedule(ts.id);
                    await onRefresh();
                  }}
                  className="text-rose-400 p-1.5"
                >
                  <Trash2 className="w-4 h-4" />
                </button>
              </div>
            </div>
          ))}
        </div>
      </div>
    </div>
  );
};
