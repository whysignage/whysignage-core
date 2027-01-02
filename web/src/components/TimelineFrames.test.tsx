import { act, cleanup, fireEvent, render } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { TimelineFrames } from './TimelineFrames';

const apiMocks = vi.hoisted(() => ({
  getMediaContentUrl: vi.fn((id: string) => `/api/media/${id}/content`),
  getMediaThumbnailUrl: vi.fn((id: string) => `/api/media/${id}/thumb`),
}));
vi.mock('../api', () => apiMocks);

let roCb: ResizeObserverCallback | null = null;
let ioCb: IntersectionObserverCallback | null = null;
let blobSeq = 0;
const liveUrls = new Set<string>();
const seeks: number[] = [];
const videos: HTMLVideoElement[] = [];
const canvases: HTMLCanvasElement[] = [];
const cfg = { duration: 20, failMeta: false, stallSeek: false, noCanvas: false };
const origCreate = document.createElement.bind(document);
const origCreateObj = URL.createObjectURL;
const origRevokeObj = URL.revokeObjectURL;

const emitResize = (width: number) => roCb?.([{ contentRect: { width } } as ResizeObserverEntry], {} as ResizeObserver);
const emitIntersect = (isIntersecting: boolean) => ioCb?.([{ isIntersecting } as IntersectionObserverEntry], {} as IntersectionObserver);
const flush = () => act(async () => { for (let i = 0; i < 20; i++) await Promise.resolve(); });

beforeEach(() => {
  vi.useFakeTimers();
  roCb = null; ioCb = null; blobSeq = 0;
  liveUrls.clear(); seeks.length = 0; videos.length = 0; canvases.length = 0;
  Object.assign(cfg, { duration: 20, failMeta: false, stallSeek: false, noCanvas: false });
  apiMocks.getMediaContentUrl.mockImplementation((id: string) => `/api/media/${id}/content`);
  apiMocks.getMediaThumbnailUrl.mockImplementation((id: string) => `/api/media/${id}/thumb`);
  vi.stubGlobal('ResizeObserver', class { constructor(cb: ResizeObserverCallback) { roCb = cb; } observe() {} unobserve() {} disconnect() {} });
  vi.stubGlobal('IntersectionObserver', class { constructor(cb: IntersectionObserverCallback) { ioCb = cb; } observe() {} unobserve() {} disconnect() {} takeRecords() { return []; } });
  URL.createObjectURL = vi.fn(() => { const u = `blob:frame-${++blobSeq}`; liveUrls.add(u); return u; });
  URL.revokeObjectURL = vi.fn((u: string) => { liveUrls.delete(u); });
  vi.spyOn(document, 'createElement').mockImplementation(((tag: string) => {
    const el = origCreate(tag);
    if (tag === 'video') {
      const v = el as HTMLVideoElement;
      let cur = 0, src = '';
      videos.push(v);
      Object.defineProperties(v, {
        duration: { configurable: true, get: () => cfg.duration },
        videoWidth: { configurable: true, get: () => 160 },
        videoHeight: { configurable: true, get: () => 90 },
        src: { configurable: true, get: () => src, set: (val: string) => { src = val; if (val) Promise.resolve().then(() => v.dispatchEvent(new Event(cfg.failMeta ? 'error' : 'loadedmetadata'))); } },
        currentTime: { configurable: true, get: () => cur, set: (t: number) => { cur = t; seeks.push(t); if (!cfg.stallSeek) Promise.resolve().then(() => v.dispatchEvent(new Event('seeked'))); } },
      });
      v.play = vi.fn(() => Promise.resolve());
      v.pause = vi.fn();
      v.load = vi.fn();
    } else if (tag === 'canvas') {
      const c = el as HTMLCanvasElement;
      canvases.push(c);
      c.getContext = vi.fn(() => (cfg.noCanvas ? null : ({ drawImage: vi.fn() } as unknown as CanvasRenderingContext2D))) as unknown as typeof c.getContext;
      c.toBlob = vi.fn((cb: BlobCallback) => { Promise.resolve().then(() => cb(new Blob(['x'], { type: 'image/jpeg' }))); }) as unknown as typeof c.toBlob;
    }
    return el;
  }) as typeof document.createElement);
});

afterEach(() => {
  cleanup(); vi.restoreAllMocks(); vi.unstubAllGlobals(); vi.useRealTimers();
  URL.createObjectURL = origCreateObj; URL.revokeObjectURL = origRevokeObj;
});

describe('TimelineFrames', () => {
  it('renders lazy decorative image poster inside button and hides broken poster silently', () => {
    const { container } = render(<button type="button"><TimelineFrames mediaId="img1" kind="image" active clipMs={5000} /></button>);
    const root = container.querySelector('button > span') as HTMLSpanElement;
    const img = container.querySelector('img') as HTMLImageElement;
    expect(root.getAttribute('aria-hidden')).toBe('true');
    expect(root.style.height).toBe('40px');
    expect(root.style.pointerEvents).toBe('none');
    expect(img.getAttribute('src')).toBe('/api/media/img1/content');
    expect(img.getAttribute('loading')).toBe('lazy');
    expect(img.getAttribute('alt')).toBe('');
    expect(img.draggable).toBe(false);
    expect(videos).toHaveLength(0);
    fireEvent.error(img);
    expect(container.querySelectorAll('img')).toHaveLength(0);
  });

  it('uses thumbnail for document and inactive video, rejecting external URLs', () => {
    const { container, rerender } = render(<TimelineFrames mediaId="doc1" kind="document" active clipMs={5000} />);
    expect(container.querySelector('img')?.getAttribute('src')).toBe('/api/media/doc1/thumb');
    rerender(<TimelineFrames mediaId="vid1" kind="video" active={false} clipMs={5000} />);
    expect(container.querySelector('img')?.getAttribute('src')).toBe('/api/media/vid1/thumb');
    expect(videos).toHaveLength(0);
    apiMocks.getMediaContentUrl.mockReturnValue('https://evil.example/v.mp4');
    apiMocks.getMediaThumbnailUrl.mockReturnValue('//evil.example/t.jpg');
    rerender(<TimelineFrames mediaId="vid2" kind="video" active clipMs={5000} />);
    expect(container.querySelectorAll('img')).toHaveLength(0);
    expect(videos).toHaveLength(0);
  });

  it('extracts 3 muted frames sequentially at 10/50/90% of min(clipMs,duration) when visible >=130px', async () => {
    cfg.duration = 10;
    const { container } = render(<TimelineFrames mediaId="v1" kind="video" active clipMs={30000} />);
    act(() => { emitIntersect(true); emitResize(129); });
    await act(async () => { vi.advanceTimersByTime(150); });
    expect(videos).toHaveLength(0);
    act(() => { emitResize(130); });
    await act(async () => { vi.advanceTimersByTime(120); });
    await flush();
    expect(videos).toHaveLength(1);
    expect(canvases).toHaveLength(1);
    expect(videos[0].isConnected).toBe(false);
    expect(videos[0].muted).toBe(true);
    expect(videos[0].autoplay).toBe(false);
    expect(videos[0].play).not.toHaveBeenCalled();
    expect(seeks).toEqual([1, 5, 9]);
    const imgs = Array.from(container.querySelectorAll('img'));
    expect(imgs).toHaveLength(3);
    expect(imgs.every((i) => i.getAttribute('src')?.startsWith('blob:frame-') && i.alt === '' && !i.draggable)).toBe(true);
  });

  it('debounces rapid resizes and avoids redundant seeks', async () => {
    render(<TimelineFrames mediaId="v1" kind="video" active clipMs={10000} />);
    act(() => { emitIntersect(true); emitResize(140); });
    await act(async () => { vi.advanceTimersByTime(60); });
    act(() => { emitResize(120); });
    await act(async () => { vi.advanceTimersByTime(60); });
    act(() => { emitResize(180); });
    expect(videos).toHaveLength(0);
    await act(async () => { vi.advanceTimersByTime(120); });
    await flush();
    expect(videos).toHaveLength(1);
    expect(seeks).toEqual([1, 5, 9]);
    act(() => { emitResize(240); });
    await act(async () => { vi.advanceTimersByTime(150); });
    await flush();
    expect(videos).toHaveLength(1);
  });

  it('cancels and revokes object URLs on source change, deactivation, and unmount', async () => {
    const { container, rerender, unmount } = render(<TimelineFrames mediaId="v1" kind="video" active clipMs={10000} />);
    act(() => { emitIntersect(true); emitResize(160); });
    await act(async () => { vi.advanceTimersByTime(120); });
    await flush();
    const first = [...liveUrls];
    expect(first).toHaveLength(3);
    rerender(<TimelineFrames mediaId="v2" kind="video" active clipMs={10000} />);
    await flush();
    expect(first.every((u) => !liveUrls.has(u))).toBe(true);
    expect(liveUrls.size).toBe(3);
    rerender(<TimelineFrames mediaId="v2" kind="video" active={false} clipMs={10000} />);
    expect(liveUrls.size).toBe(0);
    expect(container.querySelector('img')?.getAttribute('src')).toBe('/api/media/v2/thumb');
    rerender(<TimelineFrames mediaId="v3" kind="video" active clipMs={10000} />);
    act(() => { emitIntersect(true); emitResize(160); });
    await act(async () => { vi.advanceTimersByTime(120); });
    await flush();
    expect(liveUrls.size).toBe(3);
    unmount();
    expect(liveUrls.size).toBe(0);
  });

  it('retains poster on unsupported canvas, decode error, and timeout without leaking URLs', async () => {
    cfg.noCanvas = true;
    const { container, rerender } = render(<TimelineFrames mediaId="v1" kind="video" active clipMs={10000} />);
    act(() => { emitIntersect(true); emitResize(160); });
    await act(async () => { vi.advanceTimersByTime(120); });
    await flush();
    expect(container.querySelector('img')?.getAttribute('src')).toBe('/api/media/v1/thumb');
    cfg.noCanvas = false; cfg.failMeta = true;
    rerender(<TimelineFrames mediaId="v2" kind="video" active clipMs={10000} />);
    await flush();
    expect(container.querySelector('img')?.getAttribute('src')).toBe('/api/media/v2/thumb');
    cfg.failMeta = false; cfg.stallSeek = true;
    rerender(<TimelineFrames mediaId="v3" kind="video" active clipMs={10000} />);
    await flush();
    await act(async () => { vi.advanceTimersByTime(6000); });
    await flush();
    expect(container.querySelector('img')?.getAttribute('src')).toBe('/api/media/v3/thumb');
    expect(videos[videos.length - 1].pause).toHaveBeenCalled();
    expect(liveUrls.size).toBe(0);
  });
});
