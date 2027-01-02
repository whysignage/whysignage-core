export type CoverageRule = {
  start_date?: string; end_date?: string; days_of_week?: number[];
  start_hhmm?: string; end_hhmm?: string; time_mode?: string;
};
export type DailyCoverage = { state: 'empty' | 'unknown' | 'covered' | 'gaps'; gaps: string[]; local: boolean };

const DAY = 1440;
const HHMM = /^(\d{2}):(\d{2})$/;
const unknown = (): DailyCoverage => ({ state: 'unknown', gaps: [], local: false });
const parseHHMM = (v: string): number | null => {
  const m = HHMM.exec(v);
  if (!m) return null;
  const h = Number(m[1]), min = Number(m[2]);
  return h <= 23 && min <= 59 ? h * 60 + min : null;
};
const fmt = (m: number): string => `${String(Math.floor(m / 60)).padStart(2, '0')}:${String(m % 60).padStart(2, '0')}`;
const parseMode = (mode?: string): boolean | null => {
  const norm = mode?.trim().toLowerCase() ?? '';
  return !norm || norm === 'utc' ? false : norm === 'local' ? true : null;
};
const hasNonTime = (r: CoverageRule): boolean =>
  Boolean(r.start_date?.trim() || r.end_date?.trim() || (r.days_of_week && r.days_of_week.length > 0));
const isAlwaysOn = (r: CoverageRule | undefined): boolean =>
  !r || (!hasNonTime(r) && !r.start_hhmm?.trim() && !r.end_hhmm?.trim());

export function dailyCoverage(
  rules: Array<undefined | CoverageRule>,
  smart: boolean,
): DailyCoverage {
  if (smart) return unknown();
  if (rules.length === 0) return { state: 'empty', gaps: [], local: false };
  if (rules.some(isAlwaysOn)) return { state: 'covered', gaps: [], local: false };
  const intervals: Array<[number, number]> = [];
  let local: boolean | null = null;
  for (const r of rules) {
    if (!r) continue;
    const sRaw = r.start_hhmm?.trim() ?? '', eRaw = r.end_hhmm?.trim() ?? '';
    if (hasNonTime(r) || !sRaw || !eRaw) return unknown();
    const mode = parseMode(r.time_mode);
    if (mode === null || (local !== null && local !== mode)) return unknown();
    local = mode;
    const start = parseHHMM(sRaw), end = parseHHMM(eRaw);
    if (start === null || end === null) return unknown();
    if (start < end) intervals.push([start, end]);
    else if (start > end) { intervals.push([start, DAY]); if (end > 0) intervals.push([0, end]); }
  }
  intervals.sort((a, b) => a[0] - b[0] || a[1] - b[1]);
  const gaps: string[] = [];
  let cursor = 0;
  for (const [s, e] of intervals) {
    if (s > cursor) gaps.push(`${fmt(cursor)}\u2013${fmt(s)}`);
    if (e > cursor) cursor = e;
  }
  if (cursor < DAY) gaps.push(`${fmt(cursor)}\u2013${fmt(DAY)}`);
  return { state: gaps.length === 0 ? 'covered' : 'gaps', gaps, local: local ?? false };
}
