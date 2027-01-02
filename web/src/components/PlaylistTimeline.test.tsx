import { beforeEach, afterEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { PlaylistTimeline } from './PlaylistTimeline';

beforeEach(() => localStorage.setItem('whysignage.timeline.playlist', '1'));
afterEach(() => { cleanup(); localStorage.removeItem('whysignage.timeline.playlist'); });
const timed = [
  { id: 'a', label: 'Intro <img src=x>', ms: 15000, conditional: false },
  { id: 'b', label: 'Menu', ms: 45000, conditional: false },
];
const ptr = (type: string, clientX: number) => new MouseEvent(type, { bubbles: true, cancelable: true, clientX });

describe('PlaylistTimeline', () => {
  it('renders collapsible timeline in form with safe text, scrubber and button types', () => {
    const onSubmit = vi.fn();
    const { container } = render(<form onSubmit={onSubmit}><PlaylistTimeline clips={timed} lang="en" easy={false} onMove={vi.fn()} onResize={vi.fn()} /></form>);
    expect(screen.getByText('Timeline')).toBeTruthy();
    expect(container.querySelector('img')).toBeNull();
    expect(screen.getByTestId('clip-a').style.width).toBe('25%');
    expect(screen.getByText(/Duration: 15s · Start: 0s · End: 15s/)).toBeTruthy();
    fireEvent.change(screen.getByLabelText('Timeline playhead'), { target: { value: '30000' } });
    expect(screen.getByText(/Duration: 45s · Start: 15s · End: 1:00/)).toBeTruthy();
    container.querySelectorAll('button').forEach((b) => expect(b.getAttribute('type')).toBe('button'));
    fireEvent.click(screen.getByRole('button', { name: '90s' }));
    expect(onSubmit).not.toHaveBeenCalled();
  });

  it('reorders via buttons and drag/drop and limits easy mode to selection and move', () => {
    const onMove = vi.fn();
    render(<PlaylistTimeline clips={timed} lang="en" easy onMove={onMove} onResize={vi.fn()} />);
    expect(screen.queryByRole('button', { name: 'Zoom 2x' })).toBeNull();
    expect(screen.queryByRole('button', { name: 'Fit selected' })).toBeNull();
    expect(screen.queryByRole('button', { name: /Trim/ })).toBeNull();
    expect((screen.getByRole('button', { name: 'Earlier' }) as HTMLButtonElement).disabled).toBe(true);
    fireEvent.click(screen.getByRole('button', { name: 'Later' }));
    expect(onMove).toHaveBeenCalledWith(0, 1);
    fireEvent.dragStart(screen.getByRole('button', { name: /#2 Menu/ }));
    fireEvent.dragOver(screen.getByTestId('clip-a'));
    fireEvent.drop(screen.getByTestId('clip-a'));
    expect(onMove).toHaveBeenCalledWith(1, 0);
  });

  it('supports pro zoom, +/- resize, pointer trim snapping and exact target loop fit', () => {
    const onResize = vi.fn();
    const clips = [{ id: 'a', label: 'A', ms: 10000, conditional: false }, { id: 'b', label: 'B', ms: 35000, conditional: false }];
    render(<PlaylistTimeline clips={clips} lang="en" easy={false} onMove={vi.fn()} onResize={onResize} />);
    fireEvent.click(screen.getByRole('button', { name: 'Zoom 2x' }));
    fireEvent.click(screen.getByRole('button', { name: 'Increase 1s' }));
    expect(onResize).toHaveBeenLastCalledWith('a', 11000);
    vi.spyOn(screen.getByTestId('timeline-track'), 'getBoundingClientRect').mockReturnValue({ width: 450, height: 44, top: 0, left: 0, right: 450, bottom: 44, x: 0, y: 0, toJSON: () => ({}) });
    const handle = screen.getByRole('button', { name: 'Trim A' });
    Object.defineProperty(handle, 'setPointerCapture', {value: vi.fn()});
    fireEvent(handle, ptr('pointerdown', 100));
    fireEvent(handle, ptr('pointermove', 126));
    fireEvent(handle, ptr('pointerup', 126));
    expect(onResize).toHaveBeenLastCalledWith('a', 13000);
    expect(screen.getByText('Remaining: 15s')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: 'Fit selected' }));
    expect(onResize).toHaveBeenLastCalledWith('a', 25000);
    expect(onResize.mock.calls.every(([id]) => id === 'a')).toBe(true);
  });

  it('guards <1000ms fit and invalidates timings for unknown/conditional clips in Italian', () => {
    const tight = [{ id: 'a', label: 'A', ms: 5000, conditional: false }, { id: 'b', label: 'B', ms: 59500, conditional: false }];
    const { rerender } = render(<PlaylistTimeline clips={tight} lang="it" easy={false} onMove={vi.fn()} onResize={vi.fn()} />);
    expect(screen.getByText('Eccesso: 4.5s')).toBeTruthy();
    expect((screen.getByRole('button', { name: 'Adatta selezionata' }) as HTMLButtonElement).disabled).toBe(true);
    rerender(<PlaylistTimeline clips={[{ id: 'v', label: 'Video', ms: 0, conditional: false }, { id: 'c', label: 'Meteo', ms: 10000, conditional: true }]} lang="it" easy={false} onMove={vi.fn()} onResize={vi.fn()} />);
    expect(screen.getByRole('status').textContent).toMatch(/pianificazione/);
    expect(screen.queryByLabelText('Cursore timeline')).toBeNull();
    expect(screen.queryByText(/Inizio:/)).toBeNull();
  });
});

it('selects an audio slot on the same timeline and preserves muted and silent sections', () => {
  const clips = [timed[0], {...timed[1], audio:'off' as const}];
  render(<PlaylistTimeline clips={clips} lang="it" easy onMove={vi.fn()} onResize={vi.fn()} />);
  fireEvent.click(screen.getByRole('button', {name:'Muto · Menu'}));
  expect(screen.getByLabelText('Cursore timeline')).toHaveValue('15000');
  expect(screen.getByRole('button', {name:'Muto · Menu'})).toHaveAttribute('aria-pressed','true');
});
