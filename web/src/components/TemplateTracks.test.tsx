import { beforeEach, afterEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { TemplateTracks, type TemplateTrack } from './TemplateTracks';
beforeEach(() => localStorage.setItem('whysignage.timeline.zones', '1'));
afterEach(() => { cleanup(); localStorage.removeItem('whysignage.timeline.zones'); });
const mk = (id: string, o: Partial<TemplateTrack> = {}): TemplateTrack => ({ id, name: id.toUpperCase(), z: 1, x: 0, y: 0, w: 100, h: 100, clips: [], ...o });
describe('TemplateTracks', () => {
  it('hides with <2 tracks and localizes title and disclaimer', () => {
    const { container, rerender } = render(<TemplateTracks tracks={[mk('a')]} lang="en" onSelect={vi.fn()} />);
    expect(container.firstChild).toBeNull();
    rerender(<TemplateTracks tracks={[mk('a'), mk('b')]} lang="it" onSelect={vi.fn()} />);
    expect(screen.getByText('Timeline zone')).toBeTruthy();
    expect(container.textContent).toMatch(/avvio comune/i);
  });
  it('sorts high z first, scrubs simultaneous rows, wraps and selects', () => {
    const onSelect = vi.fn();
    const tracks = [
      mk('base', { z: 1, clips: [{ label: 'X', ms: 6000 }, { label: 'Y', ms: 6000 }] }),
      mk('top', { z: 5, clips: [{ label: 'A', ms: 10000 }, { label: 'B', ms: 10000 }] }),
    ];
    const { container } = render(<TemplateTracks tracks={tracks} lang="en" selectedId="top" onSelect={onSelect} />);
    expect(screen.getByText('Zone timelines')).toBeTruthy();
    const rows = Array.from(container.querySelectorAll<HTMLButtonElement>('button[data-track-id]'));
    expect(rows.map((r) => r.dataset.trackId)).toEqual(['top', 'base']);
    expect(rows[0].getAttribute('aria-pressed')).toBe('true');
    const clips = () => rows.map((r) => r.querySelector('[data-current-clip]')?.textContent);
    expect(clips()).toEqual(['A', 'X']);
    fireEvent.change(screen.getByRole('slider'), { target: { value: '7000' } });
    expect(clips()).toEqual(['A', 'Y']);
    fireEvent.change(screen.getByRole('slider'), { target: { value: '13000' } });
    expect(clips()).toEqual(['B', 'X']);
    fireEvent.click(rows[1]);
    expect(onSelect).toHaveBeenCalledWith('base');
  });
  it('clips truncated tail, wraps loops and caps tiny clips at 250', () => {
    const tracks = [
      mk('clip', { clips: [{ label: 'Long', ms: 20000 }] }),
      mk('wrap', { clips: [{ label: 'A', ms: 10000 }, { label: 'B', ms: 5000 }] }),
      mk('tiny', { clips: [{ label: 'Fast', ms: 10 }] }),
    ];
    const { container } = render(<TemplateTracks tracks={tracks} lang="en" onSelect={vi.fn()} />);
    expect(container.querySelectorAll('[data-track-id="clip"] [data-truncated="true"]').length).toBe(1);
    expect(container.querySelectorAll('[data-track-id="wrap"] [data-segment]').length).toBe(4);
    expect(container.querySelectorAll('[data-track-id="tiny"] [data-segment]').length).toBe(250);
    fireEvent.change(screen.getByRole('slider'), { target: { value: '16000' } });
    expect(container.querySelector('[data-track-id="wrap"] [data-current-clip]')?.textContent).toBe('A');
    fireEvent.click(screen.getByRole('button', { name: '15s' }));
    expect(container.querySelectorAll('[data-track-id="clip"] [data-segment]').length).toBe(1);
  });
  it('handles fixed, empty, variable, overlap, touching edges and rotation', () => {
    const tracks = [mk('z1', { fixed: 'Logo' }), mk('z2', { y: 50, w: 80, h: 80, dynamic: true }), mk('z3', { x: 100, clips: [{ label: 'Bad', ms: 0 }] }), mk('z4', { rotation: 45 })];
    const { container } = render(<TemplateTracks tracks={tracks} lang="en" onSelect={vi.fn()} />);
    const row = (id: string) => container.querySelector(`[data-track-id="${id}"]`)?.textContent ?? '';
    expect(row('z1')).toContain('Logo'); expect(row('z1')).toContain('Overlaps: Z2'); expect(row('z1')).not.toMatch(/Z3|Z4/);
    expect(row('z2')).toContain('Variable'); expect(row('z3')).toContain('Variable'); expect(row('z3')).not.toContain('Overlaps');
    expect(row('z4')).toContain('Empty'); expect(row('z4')).toContain('Rotation'); expect(container.querySelectorAll('[data-segment]').length).toBe(0);
    expect(container.textContent).not.toMatch(/error|collision/i);
  });
});
