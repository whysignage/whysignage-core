import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { OverridesView } from '../components/OverridesView';
import { api } from '../api';

vi.mock('../api', async () => {
  const actual = await vi.importActual<typeof import('../api')>('../api');
  return {
    ...actual,
    api: {
      ...actual.api,
      createOverride: vi.fn().mockResolvedValue({ id: 'ov-created' }),
      updateOverride: vi.fn().mockResolvedValue({ id: 'ov-1' }),
    },
  };
});

describe('v2.19 Override Recurrence Rules (Weekends & Custom Weekdays)', () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  it('creates an override with custom weekdays and hydrates custom days when editing', async () => {
    const onRefresh = vi.fn().mockResolvedValue(undefined);
    const onNotify = vi.fn();

    render(
      <OverridesView
        overrides={[
          {
            id: 'ov-existing',
            workspace_id: 'ws-1',
            name: 'Promo Weekend',
            zone_id: 'zone-1',
            target_device_ids: [],
            priority: 3,
            media_id: '',
            media_type: 'image',
            url: '',
            start_time_utc: '',
            end_time_utc: '',
            daily_start_hhmm: '10:00',
            daily_end_hhmm: '20:00',
            recurrence_rule: 'tue,thu',
            created_at: '2026-11-29T08:00:00Z',
            enabled: true,
          },
        ]}
        media={[]}
        templates={[]}
        devices={[]}
        templateSchedules={[]}
        onRefresh={onRefresh}
        onNotify={onNotify}
      />
    );

    const recSelect = screen.getByLabelText('Ricorrenza override');
    fireEvent.change(recSelect, { target: { value: 'custom' } });
    const dayGroup = within(screen.getByRole('group', { name: 'Giorni specifici override' }));

    // Default customDays = ['mon', 'wed', 'fri']; toggle 'fri' off and 'sat' on -> mon,wed,sat
    fireEvent.click(dayGroup.getByRole('button', { name: 'Ven' }));
    fireEvent.click(dayGroup.getByRole('button', { name: 'Sab' }));
    fireEvent.change(screen.getByPlaceholderText('Nome (es. Promo Pranzo 12:00)'), {
      target: { value: 'Promo Custom' },
    });
    fireEvent.click(screen.getByRole('button', { name: 'Salva Override' }));

    await waitFor(() => {
      expect(api.createOverride).toHaveBeenCalledWith(
        expect.objectContaining({
          name: 'Promo Custom',
          recurrence_rule: 'mon,wed,sat',
        })
      );
      expect(onRefresh).toHaveBeenCalledTimes(1);
    });

    // Click Edit on existing 'tue,thu' override -> hydrates custom selector + day toggles
    fireEvent.click(screen.getByRole('button', { name: 'Modifica override Promo Weekend' }));
    expect((screen.getByLabelText('Ricorrenza override') as HTMLSelectElement).value).toBe('custom');
    const editDayGroup = within(screen.getByRole('group', { name: 'Giorni specifici override' }));
    expect(editDayGroup.getByRole('button', { name: 'Mar' }).getAttribute('aria-pressed')).toBe('true');
    expect(editDayGroup.getByRole('button', { name: 'Gio' }).getAttribute('aria-pressed')).toBe('true');
    expect(editDayGroup.getByRole('button', { name: 'Lun' }).getAttribute('aria-pressed')).toBe('false');
  });
});
