import { afterEach, describe, expect, it } from 'vitest';
import { cleanup, fireEvent, render, screen, within } from '@testing-library/react';
import { TemplateDay, type Rule } from './TemplateDay';

afterEach(cleanup);
const devices = [{ id: 'd1', name: 'Lobby', template_id: 't0' }, { id: 'd2', name: 'Hall', template_id: 'missing' }];
const templates = [{ id: 't0', name: 'Base' }, { id: 't1', name: 'Morning' }, { id: 't2', name: 'Promo' }, { id: 't3', name: 'Night' }];
const mk = (p: Partial<Rule> & { id: string; template_id: string }): Rule => ({
  target_device_ids: [], start_hhmm: '', end_hhmm: '', priority: 10, enabled: true, ...p,
});
describe('TemplateDay', () => {
  it('renders IT/EN details, disclaimer, button types, fallback and missing fallback', () => {
    const { container, rerender } = render(<TemplateDay devices={devices} templates={templates} lang="it" schedules={[]} />);
    fireEvent.click(screen.getByText('Giornata dei template'));
    expect(screen.getByText(/esclude emergenze e override manuali/i)).toBeTruthy();
    container.querySelectorAll('button').forEach((b) => expect(b.getAttribute('type')).toBe('button'));
    expect(screen.getByText('00:00-24:00: Base (Predefinito)')).toBeTruthy();
    rerender(<TemplateDay devices={devices} templates={templates} lang="en" schedules={[]} />);
    expect(screen.getByText('Template day')).toBeTruthy();
    fireEvent.change(screen.getByLabelText('Device'), { target: { value: 'd2' } });
    expect(screen.getByText('00:00-24:00: Missing fallback template')).toBeTruthy();
  });
  it('matches Go filters, overnight wrap, equal empty and missing endpoint all-day', () => {
    const schedules: Rule[] = [
      mk({ id: 'off', template_id: 't1', enabled: false }),
      mk({ id: 'badtpl', template_id: 'nope' }),
      mk({ id: 'other', template_id: 't1', target_device_ids: ['d2'] }),
      mk({ id: 'eq', template_id: 't1', start_hhmm: '09:00', end_hhmm: '09:00' }),
      mk({ id: 'sun', template_id: 't3', start_date: '2026-01-04', end_date: '2026-01-05', days_of_week: [0], start_hhmm: '22:00', end_hhmm: '06:00', priority: 5 }),
      mk({ id: 'all', template_id: 't1', start_date: '2026-01-05', end_date: '2026-01-05', start_hhmm: '08:00', end_hhmm: '', priority: 8 }),
    ];
    render(<TemplateDay devices={devices} templates={templates} lang="en" schedules={schedules} />);
    fireEvent.click(screen.getByText('Template day'));
    fireEvent.change(screen.getByLabelText('Date'), { target: { value: '2026-01-04' } });
    expect(screen.getByText('00:00-06:00: Night (P5)')).toBeTruthy();
    expect(screen.getByText('06:00-22:00: Base (Default fallback)')).toBeTruthy();
    expect(screen.getByText('22:00-24:00: Night (P5)')).toBeTruthy();
    fireEvent.change(screen.getByLabelText('Date'), { target: { value: '2026-01-05' } });
    expect(screen.getByText('00:00-24:00: Morning (P8)')).toBeTruthy();
  });
  it('resolves overlaps, flags same-priority ties and splits mixed UTC/local lanes', () => {
    const schedules: Rule[] = [
      mk({ id: 'a', template_id: 't1', start_hhmm: '08:00', end_hhmm: '14:00', priority: 10 }),
      mk({ id: 'b', template_id: 't2', start_hhmm: '10:00', end_hhmm: '16:00', priority: 10 }),
      mk({ id: 'c', template_id: 't3', start_hhmm: '12:00', end_hhmm: '14:00', priority: 5 }),
      mk({ id: 'loc', template_id: 't2', start_hhmm: '10:00', end_hhmm: '12:00', time_mode: 'local', priority: 1 }),
    ];
    render(<TemplateDay devices={devices} templates={templates} lang="en" schedules={schedules} />);
    fireEvent.click(screen.getByText('Template day'));
    expect(screen.getByRole('alert').textContent).toContain('cannot infer combined winner');
    const utcLane = screen.getByRole('region', { name: 'UTC' });
    expect(within(utcLane).getByText('00:00-08:00: No rule in this lane')).toBeTruthy();
    expect(within(utcLane).getByText('10:00-12:00: Morning (P10) · overlap (2) · same priority')).toBeTruthy();
    expect(within(utcLane).getByText('12:00-14:00: Night (P5) · overlap (3)')).toBeTruthy();
    const localLane = screen.getByRole('region', { name: 'Device local' });
    expect(within(localLane).getByText('10:00-12:00: Promo (P1)')).toBeTruthy();
    expect(within(localLane).getByText('12:00-24:00: No rule in this lane')).toBeTruthy();
  });
});
