import { TimelinePanel } from './TimelinePanel';
import { useMemo, useState } from 'react';
export type Rule = {
  id: string; template_id: string; target_device_ids: string[];
  start_date?: string; end_date?: string; days_of_week?: number[];
  start_hhmm: string; end_hhmm: string; time_mode?: 'utc' | 'local';
  priority: number; enabled: boolean;
};
export type TemplateDayProps = {
  devices: { id: string; name: string; template_id?: string }[];
  templates: { id: string; name: string }[];
  lang: string; schedules: Rule[];
};
type ActiveIv = { rule: Rule; idx: number; start: number; end: number };
type Seg = { start: number; end: number; winner?: Rule; active: Rule[]; overlap: boolean; tie: boolean };
type Lane = { mode: 'utc' | 'local'; segs: Seg[] };

const PALETTE = ['bg-sky-600', 'bg-emerald-600', 'bg-violet-600', 'bg-amber-600', 'bg-rose-600', 'bg-teal-600'];
const TICKS = ['00:00', '06:00', '12:00', '18:00', '24:00'];
const COPY = {
  it: {
    title: 'Giornata dei template', device: 'Dispositivo', date: 'Data', today: 'Oggi', noDevices: 'Nessun dispositivo',
    fallback: 'Predefinito', missingFallback: 'Template predefinito mancante', noRuleLane: 'Nessuna regola in questa corsia',
    utc: 'UTC', local: 'Locale dispositivo', overlap: 'sovrapposizione', tie: 'pari priorità', intervals: 'Lista intervalli',
    mixedWarn: 'Corsie UTC e locale dispositivo miste: impossibile determinare il vincitore combinato.',
    note: 'Simulazione informativa: esclude emergenze e override manuali.',
  },
  en: {
    title: 'Template day', device: 'Device', date: 'Date', today: 'Today', noDevices: 'No devices',
    fallback: 'Default fallback', missingFallback: 'Missing fallback template', noRuleLane: 'No rule in this lane',
    utc: 'UTC', local: 'Device local', overlap: 'overlap', tie: 'same priority', intervals: 'Interval list',
    mixedWarn: 'Mixed UTC and device local lanes: cannot infer combined winner.',
    note: 'Informational simulation: excludes emergencies and manual overrides.',
  },
} as const;

const todayUtc = () => new Date().toISOString().slice(0, 10);
const fmtMin = (m: number) => `${String(Math.floor(m / 60)).padStart(2, '0')}:${String(m % 60).padStart(2, '0')}`;
const tplColor = (id: string) =>
  PALETTE[Array.from(id).reduce((h, c) => (h * 31 + c.charCodeAt(0)) >>> 0, 0) % PALETTE.length] ?? 'bg-sky-600';
const parseHHMM = (raw: string): number | null => {
  const m = /^(\d{2}):(\d{2})$/.exec(raw);
  if (!m) return null;
  const h = Number(m[1]), min = Number(m[2]);
  return h <= 23 && min <= 59 ? h * 60 + min : null;
};
const ruleIntervals = (startRaw: string, endRaw: string): [number, number][] => {
  const sStr = (startRaw ?? '').trim(), eStr = (endRaw ?? '').trim();
  if (!sStr || !eStr) return [[0, 1440]];
  const s = parseHHMM(sStr), e = parseHHMM(eStr);
  if (s === null || e === null || s === e) return [];
  return s < e ? [[s, e]] : e > 0 ? [[0, e], [s, 1440]] : [[s, 1440]];
};
const parseDateDow = (date: string): number | null => {
  const m = /^(\d{4})-(\d{2})-(\d{2})$/.exec(date);
  if (!m) return null;
  const y = Number(m[1]), mo = Number(m[2]), d = Number(m[3]);
  const dt = new Date(Date.UTC(y, mo - 1, d));
  return dt.getUTCFullYear() === y && dt.getUTCMonth() === mo - 1 && dt.getUTCDate() === d ? dt.getUTCDay() : null;
};
const buildSegments = (ivs: ActiveIv[]): Seg[] => {
  const pts = new Set<number>([0, 1440]);
  for (const iv of ivs) { pts.add(iv.start); pts.add(iv.end); }
  const bounds = [...pts].sort((a, b) => a - b);
  const segs: Seg[] = [];
  for (let i = 0; i < bounds.length - 1; i++) {
    const start = bounds[i], end = bounds[i + 1];
    if (start === undefined || end === undefined || start >= end) continue;
    const active = ivs.filter((iv) => iv.start <= start && iv.end >= end)
      .sort((a, b) => a.rule.priority - b.rule.priority || a.idx - b.idx).map((h) => h.rule);
    const [winner, second] = active;
    const overlap = active.length > 1, tie = !!winner && !!second && winner.priority === second.priority;
    const prev = segs[segs.length - 1];
    if (prev && prev.end === start && prev.winner === winner && prev.overlap === overlap && prev.tie === tie
      && prev.active.length === active.length && prev.active.every((r, j) => r === active[j])) prev.end = end;
    else segs.push({ start, end, winner, active, overlap, tie });
  }
  return segs;
};

export function TemplateDay({ devices, templates, lang, schedules }: TemplateDayProps) {
  const t = lang.toLowerCase().startsWith('it') ? COPY.it : COPY.en;
  const [selectedId, setSelectedId] = useState(devices[0]?.id ?? '');
  const [date, setDate] = useState(todayUtc);
  const device = devices.find((d) => d.id === selectedId) ?? devices[0];
  const tplMap = useMemo(() => new Map(templates.map((x) => [x.id, x.name])), [templates]);
  const fallbackName = device?.template_id ? tplMap.get(device.template_id) : undefined;
  const { lanes, mixed } = useMemo(() => {
    const dow = parseDateDow(date);
    if (!device || dow === null) return { lanes: [] as Lane[], mixed: false };
    const utc: ActiveIv[] = [], local: ActiveIv[] = [];
    schedules.forEach((rule, idx) => {
      if (!rule.enabled || !tplMap.has(rule.template_id)) return;
      if (rule.target_device_ids?.length > 0 && !rule.target_device_ids.includes(device.id)) return;
      const sd = rule.start_date?.trim(), ed = rule.end_date?.trim();
      if ((sd && date < sd) || (ed && date > ed)) return;
      if (rule.days_of_week && rule.days_of_week.length > 0 && !rule.days_of_week.includes(dow)) return;
      const target = rule.time_mode === 'local' ? local : utc;
      for (const [start, end] of ruleIntervals(rule.start_hhmm, rule.end_hhmm)) target.push({ rule, idx, start, end });
    });
    const isMixed = utc.length > 0 && local.length > 0;
    const list: Lane[] = isMixed
      ? [{ mode: 'utc', segs: buildSegments(utc) }, { mode: 'local', segs: buildSegments(local) }]
      : local.length > 0 ? [{ mode: 'local', segs: buildSegments(local) }] : [{ mode: 'utc', segs: buildSegments(utc) }];
    return { lanes: list, mixed: isMixed };
  }, [device, date, schedules, tplMap]);
  const segLabel = (seg: Seg) => seg.winner ? (tplMap.get(seg.winner.template_id) ?? seg.winner.template_id)
    : mixed ? t.noRuleLane : fallbackName ? `${fallbackName} (${t.fallback})` : t.missingFallback;
  const segClass = (seg: Seg) => seg.winner
    ? `${tplColor(seg.winner.template_id)} text-zinc-50 ${seg.tie ? 'ring-1 ring-inset ring-amber-300' : seg.overlap ? 'ring-1 ring-inset ring-white/40' : ''}`
    : mixed ? 'bg-slate-800 text-slate-400' : fallbackName ? 'bg-slate-700 text-slate-200' : 'bg-red-950 text-red-200';
  return (
    <TimelinePanel view="day" className="rounded-lg border border-slate-700 bg-slate-900 p-3 text-xs text-slate-100">
      <summary className="cursor-pointer select-none font-semibold text-slate-100">{t.title}</summary>
      <div className="mt-3 space-y-3">
        <div className="flex flex-wrap items-center gap-2">
          <label className="flex items-center gap-1.5 text-slate-300">{t.device}
            <select aria-label={t.device} value={device?.id ?? ''} onChange={(e) => setSelectedId(e.target.value)} disabled={!devices.length} className="rounded border border-slate-700 bg-slate-800 px-2 py-1 text-slate-100">
              {!devices.length ? <option value="">{t.noDevices}</option> : devices.map((d) => <option key={d.id} value={d.id}>{d.name}</option>)}
            </select>
          </label>
          <label className="flex items-center gap-1.5 text-slate-300">{t.date}
            <input type="date" aria-label={t.date} value={date} onChange={(e) => setDate(e.target.value)} className="rounded border border-slate-700 bg-slate-800 px-2 py-1 text-slate-100" />
          </label>
          <button type="button" onClick={() => setDate(todayUtc())} className="rounded border border-slate-700 bg-slate-800 px-2 py-1 text-slate-200 hover:bg-slate-700">{t.today}</button>
        </div>
        {device && <div className="text-[11px] text-slate-400">{fallbackName ? `${t.fallback}: ${fallbackName}` : <span className="text-red-300">{t.missingFallback}</span>}</div>}
        {mixed && <p role="alert" className="rounded border border-amber-500/50 bg-amber-950/60 px-2 py-1 text-amber-200">{t.mixedWarn}</p>}
        {lanes.map((lane) => (
          <section key={lane.mode} aria-label={lane.mode === 'local' ? t.local : t.utc} className="space-y-1">
            <div className="flex items-center justify-between text-[11px] text-slate-300">
              <span className="font-medium">{lane.mode === 'local' ? t.local : t.utc}</span>
              <span className="text-slate-400">{lane.segs.some((s) => s.overlap) ? t.overlap : ''}{lane.segs.some((s) => s.tie) ? ` · ${t.tie}` : ''}</span>
            </div>
            <div className="flex h-7 w-full overflow-hidden rounded border border-slate-700 bg-slate-950">
              {lane.segs.map((seg) => {
                const range = `${fmtMin(seg.start)}-${fmtMin(seg.end)}`, label = segLabel(seg);
                const flags = [seg.overlap ? t.overlap : '', seg.tie ? t.tie : ''].filter(Boolean).join(', ');
                return <div key={range} title={`${range} ${label}${seg.winner ? ` (P${seg.winner.priority})` : ''}${flags ? ` [${flags}]` : ''}`} style={{ width: `${((seg.end - seg.start) / 1440) * 100}%` }} className={`flex items-center justify-center truncate px-1 text-[10px] ${segClass(seg)}`}><span className="truncate">{label}</span></div>;
              })}
            </div>
            <div className="flex justify-between text-[10px] text-slate-500">{TICKS.map((tk) => <span key={tk}>{tk}</span>)}</div>
            <details className="rounded border border-slate-800 bg-slate-950/60 px-2 py-1">
              <summary className="cursor-pointer text-[11px] text-slate-300">{t.intervals} ({lane.segs.length})</summary>
              <ul className="mt-1 space-y-0.5 text-[11px] text-slate-300">
                {lane.segs.map((seg) => <li key={`${seg.start}-${seg.end}`}>{fmtMin(seg.start)}-{fmtMin(seg.end)}: {segLabel(seg)}{seg.winner ? ` (P${seg.winner.priority})` : ''}{seg.overlap ? ` · ${t.overlap} (${seg.active.length})` : ''}{seg.tie ? ` · ${t.tie}` : ''}</li>)}
              </ul>
            </details>
          </section>
        ))}
        <p className="text-[11px] text-slate-400">{t.note}</p>
      </div>
    </TimelinePanel>
  );
}
