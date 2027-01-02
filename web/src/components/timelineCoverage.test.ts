import { describe, expect, it } from 'vitest';
import { dailyCoverage } from './timelineCoverage';

describe('dailyCoverage', () => {
  it('returns unknown for smart playlists and empty for empty rules', () => {
    expect(dailyCoverage([], true)).toEqual({ state: 'unknown', gaps: [], local: false });
    expect(dailyCoverage([undefined], true)).toEqual({ state: 'unknown', gaps: [], local: false });
    expect(dailyCoverage([], false)).toEqual({ state: 'empty', gaps: [], local: false });
  });
  it('guarantees coverage on missing or always-on clip', () => {
    expect(dailyCoverage([undefined], false)).toEqual({ state: 'covered', gaps: [], local: false });
    expect(dailyCoverage([{ start_date: '2026-01-01' }, { days_of_week: [], start_hhmm: '' }], false)).toEqual({ state: 'covered', gaps: [], local: false });
  });
  it('computes gaps with en dash and respects end-exclusive bounds', () => {
    expect(dailyCoverage([{ start_hhmm: '08:00', end_hhmm: '17:00' }], false)).toEqual({ state: 'gaps', gaps: ['00:00–08:00', '17:00–24:00'], local: false });
    expect(dailyCoverage([{ start_hhmm: '00:00', end_hhmm: '23:59' }], false)).toEqual({ state: 'gaps', gaps: ['23:59–24:00'], local: false });
    expect(dailyCoverage([{ start_hhmm: '09:00', end_hhmm: '09:00', time_mode: 'local' }], false)).toEqual({ state: 'gaps', gaps: ['00:00–24:00'], local: true });
  });
  it('merges adjacent, overlapping, and unsorted windows', () => {
    expect(dailyCoverage([{ start_hhmm: '17:00', end_hhmm: '00:00' }, { start_hhmm: '00:00', end_hhmm: '08:00' }, { start_hhmm: '08:00', end_hhmm: '17:00' }], false)).toEqual({ state: 'covered', gaps: [], local: false });
    expect(dailyCoverage([{ start_hhmm: '10:00', end_hhmm: '14:00' }, { start_hhmm: '08:00', end_hhmm: '12:00' }, { start_hhmm: '09:00', end_hhmm: '11:00' }], false)).toEqual({ state: 'gaps', gaps: ['00:00–08:00', '14:00–24:00'], local: false });
  });
  it('handles midnight wraparound in UTC and local modes', () => {
    expect(dailyCoverage([{ start_hhmm: '22:00', end_hhmm: '06:00' }], false)).toEqual({ state: 'gaps', gaps: ['06:00–22:00'], local: false });
    expect(dailyCoverage([{ start_hhmm: '22:00', end_hhmm: '06:00', time_mode: 'local' }, { start_hhmm: '06:00', end_hhmm: '22:00', time_mode: 'LOCAL' }], false)).toEqual({ state: 'covered', gaps: [], local: true });
  });
  it('returns unknown for dates, weekdays, mixed modes, partial, or malformed rules', () => {
    expect(dailyCoverage([{ start_date: '2026-01-01', start_hhmm: '00:00', end_hhmm: '12:00' }], false).state).toBe('unknown');
    expect(dailyCoverage([{ end_date: '2026-12-31', start_hhmm: '00:00', end_hhmm: '12:00' }], false).state).toBe('unknown');
    expect(dailyCoverage([{ days_of_week: [1, 2], start_hhmm: '00:00', end_hhmm: '12:00' }], false).state).toBe('unknown');
    expect(dailyCoverage([{ start_hhmm: '00:00', end_hhmm: '12:00', time_mode: 'local' }, { start_hhmm: '12:00', end_hhmm: '00:00' }], false).state).toBe('unknown');
    expect(dailyCoverage([{ start_hhmm: '08:00' }], false).state).toBe('unknown');
    expect(dailyCoverage([{ end_hhmm: '17:00' }], false).state).toBe('unknown');
    expect(dailyCoverage([{ start_hhmm: '8:00', end_hhmm: '17:00' }], false).state).toBe('unknown');
    expect(dailyCoverage([{ start_hhmm: '08:00', end_hhmm: '24:00' }], false).state).toBe('unknown');
    expect(dailyCoverage([{ start_hhmm: '08:00', end_hhmm: '17:00', time_mode: 'est' }], false).state).toBe('unknown');
  });
});
