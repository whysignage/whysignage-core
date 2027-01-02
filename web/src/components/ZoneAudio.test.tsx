import { afterEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { ZoneAudio, type ZoneAudioRow } from './ZoneAudio';

afterEach(cleanup);
const p = (name: string, duration: number, state: 'silent' | 'enabled' | 'muted') => ({ name, duration, state });
const r = (id: string, name: string, parts: ZoneAudioRow['parts'], variable = false): ZoneAudioRow => ({ id, name, variable, parts });

describe('ZoneAudio', () => {
  it('merges adjacent overlaps, caps at 3 with extra count, ignores touching edges', () => {
    const merged = [r('a', 'Main', [p('v1', 5000, 'enabled'), p('v2', 5000, 'enabled'), p('i', 5000, 'silent')]), r('b', 'Side', [p('i', 2000, 'silent'), p('s', 6000, 'enabled'), p('i2', 7000, 'silent')])];
    const { rerender } = render(<ZoneAudio rows={merged} horizonMs={15000} playheadMs={7500} lang="en" onSelect={vi.fn()} />);
    expect(screen.getByRole('alert').textContent).toContain('2s-8s');
    const many = [r('a', 'A', [p('1', 2000, 'enabled'), p('g', 2000, 'silent'), p('2', 2000, 'enabled'), p('g', 2000, 'silent'), p('3', 2000, 'enabled'), p('g', 2000, 'silent'), p('4', 3000, 'enabled')]), r('b', 'B', [p('all', 15000, 'enabled')])];
    rerender(<ZoneAudio rows={many} horizonMs={15000} playheadMs={0} lang="it" onSelect={vi.fn()} />);
    expect(screen.getByRole('alert').textContent).toContain('0s-2s, 4s-6s, 8s-10s (+1 altri)');
    const touch = [r('a', 'A', [p('v', 5000, 'enabled'), p('i', 10000, 'silent')]), r('b', 'B', [p('i', 5000, 'silent'), p('v', 10000, 'enabled')])];
    rerender(<ZoneAudio rows={touch} horizonMs={15000} playheadMs={0} lang="en" onSelect={vi.fn()} />);
    expect(screen.queryByRole('alert')).toBeNull();
  });

  it('skips silent-only zones and keeps silent segments blank with playhead percent', () => {
    const silent = r('s', 'Photos', [p('img', 15000, 'silent')]);
    const rows = [silent, r('m', 'Promo', [p('img', 5000, 'silent'), p('clip', 5000, 'enabled'), p('ad', 5000, 'muted')])];
    const { container, rerender } = render(<ZoneAudio rows={rows} horizonMs={15000} playheadMs={7500} lang="en" onSelect={vi.fn()} />);
    expect(screen.queryByText('Photos')).toBeNull();
    expect(screen.getByText('Enabled · clip')).toBeTruthy();
    expect(screen.getByText('Muted · ad')).toBeTruthy();
    expect(screen.queryByText(/img/)).toBeNull();
    expect(container.querySelector<HTMLElement>('[data-playhead]')?.style.left).toBe('50%');
    rerender(<ZoneAudio rows={[silent]} horizonMs={15000} playheadMs={0} lang="en" onSelect={vi.fn()} />);
    expect(container.firstChild).toBeNull();
  });

  it('selects zone on click and marks variable zones uncertain with no overlap alert', () => {
    const onSelect = vi.fn();
    const rows = [r('z1', 'Video', [p('spot', 15000, 'enabled')]), r('z2', 'Stream', [p('live', 15000, 'enabled')], true)];
    render(<ZoneAudio rows={rows} horizonMs={15000} playheadMs={3000} lang="it" onSelect={onSelect} />);
    const videoBtn = screen.getByRole('button', { name: /Video/ });
    expect(videoBtn.getAttribute('type')).toBe('button');
    expect(videoBtn.className).toContain('grid w-full grid-cols-1 items-center gap-2 rounded border px-2 py-1.5 text-left sm:grid-cols-[12rem_1fr]');
    fireEvent.click(screen.getByRole('button', { name: /Stream/ }));
    expect(onSelect).toHaveBeenCalledWith('z2');
    expect(screen.getByText('Incerto (variabile)')).toBeTruthy();
    expect(screen.queryByRole('alert')).toBeNull();
    expect(screen.getByText(/radio, emergenze e modifiche live/i)).toBeTruthy();
  });
});
