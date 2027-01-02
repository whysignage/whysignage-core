export type ZoneAudioPart = { name: string; duration: number; state: 'silent' | 'enabled' | 'muted' };
export type ZoneAudioRow = { id: string; name: string; variable: boolean; parts: ZoneAudioPart[] };
export type ZoneAudioProps = { rows: ZoneAudioRow[]; horizonMs: number; playheadMs: number; lang: string; onSelect: (id: string) => void };

const COPY = {
  en: {
    title: 'Audio lanes',
    enabled: 'Enabled',
    muted: 'Muted',
    uncertain: 'Uncertain (variable)',
    overlap: 'Potential overlap (multiple zones enabled):',
    more: (n: number) => `(+${n} more)`,
    caption: 'Simulation excludes radio, emergencies, and live changes.',
  },
  it: {
    title: 'Tracce audio',
    enabled: 'Attivo',
    muted: 'Muto',
    uncertain: 'Incerto (variabile)',
    overlap: 'Possibile sovrapposizione (più zone attive):',
    more: (n: number) => `(+${n} altri)`,
    caption: 'La simulazione esclude radio, emergenze e modifiche live.',
  },
};

const fmtSec = (ms: number) => `${Number((ms / 1000).toFixed(2))}s`;

function findOverlaps(rows: ZoneAudioRow[], horizon: number): [number, number][] {
  const events: { t: number; d: 1 | -1; id: string }[] = [];
  for (const row of rows) {
    if (row.variable) continue;
    let cur = 0;
    for (const part of row.parts) {
      const end = Math.min(horizon, cur + Math.max(0, part.duration));
      if (part.state === 'enabled' && end > cur) events.push({ t: cur, d: 1, id: row.id }, { t: end, d: -1, id: row.id });
      cur = end;
    }
  }
  events.sort((a, b) => a.t - b.t || a.d - b.d);
  const active = new Map<string, number>();
  const conflicts: [number, number][] = [];
  let prev = 0;
  for (const ev of events) {
    if (ev.t > prev && active.size >= 2) {
      const last = conflicts[conflicts.length - 1];
      if (last && last[1] === prev) last[1] = ev.t;
      else conflicts.push([prev, ev.t]);
    }
    const next = (active.get(ev.id) ?? 0) + ev.d;
    if (next <= 0) active.delete(ev.id);
    else active.set(ev.id, next);
    prev = ev.t;
  }
  return conflicts;
}

export function ZoneAudio({ rows, horizonMs, playheadMs, lang, onSelect }: ZoneAudioProps) {
  const visible = rows.filter((r) => r.parts.some((p) => p.state !== 'silent') || (r.variable && r.parts.length === 0));
  if (visible.length === 0) return null;
  const horizon = Math.max(1, horizonMs);
  const playheadPct = Math.min(100, Math.max(0, (playheadMs / horizon) * 100));
  const t = lang.toLowerCase().startsWith('it') ? COPY.it : COPY.en;
  const conflicts = findOverlaps(visible, horizon);
  const shown = conflicts.slice(0, 3).map(([s, e]) => `${fmtSec(s)}-${fmtSec(e)}`).join(', ');
  const extra = conflicts.length - 3;

  return (
    <section aria-label={t.title} className="space-y-2 border-t border-slate-800 pt-2 text-slate-100">
      <h4 className="text-xs font-semibold">{t.title}</h4>
      {conflicts.length > 0 && (
        <div role="alert" className="rounded border border-amber-500/40 bg-amber-500/10 px-2.5 py-1.5 text-xs text-amber-200">
          {t.overlap} {shown}{extra > 0 ? ` ${t.more(extra)}` : ''}
        </div>
      )}
      <div className="space-y-1.5">
        {visible.map((row) => (
          <button key={row.id} type="button" onClick={() => onSelect(row.id)} className="grid w-full grid-cols-1 items-center gap-2 rounded border px-2 py-1.5 text-left sm:grid-cols-[12rem_1fr] border-slate-800 bg-slate-900/70 hover:border-slate-600">
            <span className="truncate text-xs font-medium text-slate-100">{row.name}</span>
            <span className="relative flex h-6 w-full overflow-hidden rounded bg-slate-950/90">
              {row.variable ? (
                <span className="flex h-full w-full items-center justify-center border border-dashed border-amber-400/50 bg-amber-500/15 px-1.5 text-[11px] text-amber-200">{t.uncertain}</span>
              ) : row.parts.map((p, i) => {
                const width = `${(Math.max(0, p.duration) / horizon) * 100}%`;
                if (p.state === 'silent') return <span key={i} style={{ width }} className="h-full shrink-0" />;
                const on = p.state === 'enabled';
                const lbl = on ? t.enabled : t.muted;
                return <span key={i} style={{ width }} title={`${p.name} (${lbl})`} className={`flex h-full shrink-0 items-center truncate border-r px-1 text-[10px] font-medium ${on ? 'border-emerald-400/40 bg-emerald-500/30 text-emerald-100' : 'border-slate-500/40 bg-slate-700/60 text-slate-300'}`}>{lbl} · {p.name}</span>;
              })}
              <span aria-hidden="true" data-playhead="true" style={{ left: `${playheadPct}%` }} className="pointer-events-none absolute inset-y-0 w-0.5 bg-sky-400" />
            </span>
          </button>
        ))}
      </div>
      <p className="text-[11px] text-slate-400">{t.caption}</p>
    </section>
  );
}
