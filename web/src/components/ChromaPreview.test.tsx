import React from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, cleanup, fireEvent, render, screen } from '@testing-library/react';
import type { ChromaKeySpec } from '../types';
import {
  ChromaPreview,
  MAX_PREVIEW_HEIGHT,
  MAX_PREVIEW_WIDTH,
  computeBoundedSize,
  isSameOriginUrl,
  mapClientPointToMediaPixel,
  rgbToHex,
} from './ChromaPreview';

const applyChromaKeyMock = vi.fn(
  (data: Uint8ClampedArray, color: string, tolerance: number, _softness: number) => {
    const clean = color.replace('#', '');
    const tr = parseInt(clean.slice(0, 2), 16);
    const tg = parseInt(clean.slice(2, 4), 16);
    const tb = parseInt(clean.slice(4, 6), 16);
    const limit = Math.max(0, tolerance) * 3;
    for (let i = 0; i < data.length; i += 4) {
      const dr = Math.abs((data[i] ?? 0) - tr);
      const dg = Math.abs((data[i + 1] ?? 0) - tg);
      const db = Math.abs((data[i + 2] ?? 0) - tb);
      if (dr + dg + db <= limit) {
        data[i + 3] = 0;
      }
    }
  },
);

vi.mock('../utils/mediaProbe', () => ({
  applyChromaKeyToImageData: (
    data: Uint8ClampedArray,
    color: string,
    tolerance: number,
    softness: number,
  ) => applyChromaKeyMock(data, color, tolerance, softness),
}));

interface MockCanvasStore {
  width: number;
  height: number;
  pixels: Uint8ClampedArray;
  drawCalls: number;
  putCalls: number;
}

type PixelResolver = (x: number, y: number, width: number, height: number) => [number, number, number, number];

let mockPixelResolver: PixelResolver = (x, _y, width) =>
  x < width / 2 ? [0, 255, 0, 255] : [18, 52, 86, 255];
let throwSecurityErrorOnGetImageData = false;
let canvasStores = new WeakMap<HTMLCanvasElement, MockCanvasStore>();
let originalGetContext: typeof HTMLCanvasElement.prototype.getContext;
let originalRaf: typeof window.requestAnimationFrame;
let originalCancelRaf: typeof window.cancelAnimationFrame;

function getOrInitStore(canvas: HTMLCanvasElement): MockCanvasStore {
  let store = canvasStores.get(canvas);
  const w = Math.max(1, canvas.width || 1);
  const h = Math.max(1, canvas.height || 1);
  if (!store) {
    store = {
      width: w,
      height: h,
      pixels: new Uint8ClampedArray(w * h * 4),
      drawCalls: 0,
      putCalls: 0,
    };
    canvasStores.set(canvas, store);
  } else if (store.width !== w || store.height !== h) {
    store.width = w;
    store.height = h;
    store.pixels = new Uint8ClampedArray(w * h * 4);
  }
  return store;
}

function installCanvasMock() {
  originalGetContext = HTMLCanvasElement.prototype.getContext;
  canvasStores = new WeakMap<HTMLCanvasElement, MockCanvasStore>();

  const mockGetContext = vi.fn(function (this: HTMLCanvasElement, type: string) {
    if (type !== '2d') return null;
    const canvas = this;

    const ctx = {
      clearRect: vi.fn(() => {
        const store = getOrInitStore(canvas);
        store.pixels.fill(0);
      }),
      drawImage: vi.fn((source: CanvasImageSource, ...args: number[]) => {
        const store = getOrInitStore(canvas);
        store.drawCalls += 1;

        const media = source as Partial<HTMLImageElement & HTMLVideoElement>;
        const iw = media.naturalWidth || media.videoWidth || store.width;
        const ih = media.naturalHeight || media.videoHeight || store.height;

        if (args.length === 8) {
          const [sx, sy] = args;
          const [r, g, b, a] = mockPixelResolver(sx ?? 0, sy ?? 0, iw, ih);
          store.pixels[0] = r;
          store.pixels[1] = g;
          store.pixels[2] = b;
          store.pixels[3] = a;
          return;
        }

        for (let y = 0; y < store.height; y += 1) {
          const sy = Math.floor((y / store.height) * ih);
          for (let x = 0; x < store.width; x += 1) {
            const sx = Math.floor((x / store.width) * iw);
            const [r, g, b, a] = mockPixelResolver(sx, sy, iw, ih);
            const idx = (y * store.width + x) * 4;
            store.pixels[idx] = r;
            store.pixels[idx + 1] = g;
            store.pixels[idx + 2] = b;
            store.pixels[idx + 3] = a;
          }
        }
      }),
      getImageData: vi.fn((sx: number, sy: number, sw: number, sh: number) => {
        if (throwSecurityErrorOnGetImageData) {
          throw new DOMException('The canvas has been tainted by cross-origin data.', 'SecurityError');
        }
        const store = getOrInitStore(canvas);
        const out = new Uint8ClampedArray(sw * sh * 4);
        for (let y = 0; y < sh; y += 1) {
          for (let x = 0; x < sw; x += 1) {
            const srcIdx = ((sy + y) * store.width + (sx + x)) * 4;
            const dstIdx = (y * sw + x) * 4;
            out[dstIdx] = store.pixels[srcIdx] ?? 0;
            out[dstIdx + 1] = store.pixels[srcIdx + 1] ?? 0;
            out[dstIdx + 2] = store.pixels[srcIdx + 2] ?? 0;
            out[dstIdx + 3] = store.pixels[srcIdx + 3] ?? 0;
          }
        }
        return { data: out, width: sw, height: sh } as ImageData;
      }),
      createImageData: vi.fn((w: number, h: number) => ({
        data: new Uint8ClampedArray(w * h * 4),
        width: w,
        height: h,
      })),
      putImageData: vi.fn((imageData: ImageData) => {
        const store = getOrInitStore(canvas);
        store.putCalls += 1;
        store.pixels = new Uint8ClampedArray(imageData.data);
      }),
    };

    return ctx as unknown as CanvasRenderingContext2D;
  });

  HTMLCanvasElement.prototype.getContext =
    mockGetContext as unknown as typeof HTMLCanvasElement.prototype.getContext;
}

function setElementDimensions(el: HTMLImageElement, width: number, height: number) {
  Object.defineProperty(el, 'naturalWidth', { configurable: true, value: width });
  Object.defineProperty(el, 'naturalHeight', { configurable: true, value: height });
  Object.defineProperty(el, 'complete', { configurable: true, value: true });
}

function setVideoProps(
  el: HTMLVideoElement,
  opts: { width: number; height: number; duration: number; readyState?: number },
) {
  let paused = true;
  let currentTime = 0;

  Object.defineProperty(el, 'videoWidth', { configurable: true, value: opts.width });
  Object.defineProperty(el, 'videoHeight', { configurable: true, value: opts.height });
  Object.defineProperty(el, 'duration', { configurable: true, value: opts.duration });
  Object.defineProperty(el, 'readyState', { configurable: true, value: opts.readyState ?? 4 });
  Object.defineProperty(el, 'ended', { configurable: true, value: false });
  Object.defineProperty(el, 'paused', {
    configurable: true,
    get: () => paused,
  });
  Object.defineProperty(el, 'currentTime', {
    configurable: true,
    get: () => currentTime,
    set: (v: number) => {
      currentTime = v;
    },
  });

  const playSpy = vi.fn(() => {
    paused = false;
    return Promise.resolve();
  });
  const pauseSpy = vi.fn(() => {
    paused = true;
  });

  el.play = playSpy;
  el.pause = pauseSpy;

  return { playSpy, pauseSpy };
}

beforeEach(() => {
  applyChromaKeyMock.mockClear();
  throwSecurityErrorOnGetImageData = false;
  mockPixelResolver = (x, _y, width) =>
    x < width / 2 ? [0, 255, 0, 255] : [18, 52, 86, 255];
  installCanvasMock();
  originalRaf = window.requestAnimationFrame;
  originalCancelRaf = window.cancelAnimationFrame;
});

afterEach(() => {
  cleanup();
  HTMLCanvasElement.prototype.getContext = originalGetContext;
  window.requestAnimationFrame = originalRaf;
  window.cancelAnimationFrame = originalCancelRaf;
  delete (window as unknown as { EyeDropper?: unknown }).EyeDropper;
  vi.restoreAllMocks();
});

describe('ChromaPreview pure helpers', () => {
  it('bounds canvas dimensions within 480x270 while preserving aspect ratio', () => {
    expect(computeBoundedSize(1920, 1080)).toEqual({
      width: MAX_PREVIEW_WIDTH,
      height: MAX_PREVIEW_HEIGHT,
    });
    expect(computeBoundedSize(1080, 1920)).toEqual({ width: 152, height: 270 });
    expect(computeBoundedSize(1000, 1000)).toEqual({ width: 270, height: 270 });
    expect(computeBoundedSize(200, 100)).toEqual({ width: 200, height: 100 });
    expect(computeBoundedSize(0, 100)).toEqual({ width: 0, height: 0 });
    expect(computeBoundedSize(NaN, 100)).toEqual({ width: 0, height: 0 });
  });

  it('enforces same-origin URL rules and blocks cross-origin or unsafe schemes', () => {
    const base = 'https://app.whysignage.local/editor';
    expect(isSameOriginUrl('/media/green.png', base)).toBe(true);
    expect(isSameOriginUrl('./clip.mp4', base)).toBe(true);
    expect(isSameOriginUrl('https://app.whysignage.local/a.png', base)).toBe(true);
    expect(isSameOriginUrl('blob:https://app.whysignage.local/1234', base)).toBe(true);
    expect(isSameOriginUrl('data:image/png;base64,AAAA', base)).toBe(true);
    expect(isSameOriginUrl('data:video/mp4;base64,AAAA', base)).toBe(true);

    expect(isSameOriginUrl('https://evil.example/a.png', base)).toBe(false);
    expect(isSameOriginUrl('//evil.example/a.png', base)).toBe(false);
    expect(isSameOriginUrl('blob:https://evil.example/1234', base)).toBe(false);
    expect(isSameOriginUrl('javascript:alert(1)', base)).toBe(false);
    expect(isSameOriginUrl('data:text/html,<script>', base)).toBe(false);
    expect(isSameOriginUrl('   ', base)).toBe(false);
  });

  it('maps client coordinates to intrinsic pixels accounting for object-fit', () => {
    // 100x50 media inside 200x200 box with object-fit: contain -> rendered box is 200x100 centered at y=[50, 150]
    const rect = { left: 10, top: 20, width: 200, height: 200 };
    expect(
      mapClientPointToMediaPixel({
        clientX: 110,
        clientY: 120,
        rect,
        intrinsicWidth: 100,
        intrinsicHeight: 50,
        objectFit: 'contain',
      }),
    ).toEqual({ x: 50, y: 25 });

    // Click inside top letterbox margin returns null
    expect(
      mapClientPointToMediaPixel({
        clientX: 110,
        clientY: 30,
        rect,
        intrinsicWidth: 100,
        intrinsicHeight: 50,
        objectFit: 'contain',
      }),
    ).toBeNull();

    // object-fit: cover crops horizontally -> rendered box is 400x200 centered at x=[-100, 300]
    expect(
      mapClientPointToMediaPixel({
        clientX: 10,
        clientY: 20,
        rect,
        intrinsicWidth: 100,
        intrinsicHeight: 50,
        objectFit: 'cover',
      }),
    ).toEqual({ x: 25, y: 0 });

    // object-fit: fill maps directly
    expect(
      mapClientPointToMediaPixel({
        clientX: 110,
        clientY: 120,
        rect,
        intrinsicWidth: 100,
        intrinsicHeight: 50,
        objectFit: 'fill',
      }),
    ).toEqual({ x: 50, y: 25 });
  });

  it('converts RGB channels to lowercase hex and sanitizes non-finite values', () => {
    expect(rgbToHex(0, 255, 16)).toBe('#00ff10');
    expect(rgbToHex(-10, 999, NaN)).toBe('#00ff00');
  });
});

describe('ChromaPreview component', () => {
  const baseDraft: ChromaKeySpec = {
    enabled: true,
    color: '#00ff00',
    tolerance: 25,
    softness: 10,
  };

  it('renders bounded aspect-preserving canvas, applies chroma key, and supports IT/EN labels', () => {
    const change = vi.fn();
    const { container, rerender } = render(
      <ChromaPreview
        url="/sample.png"
        video={false}
        it={true}
        draft={baseDraft}
        change={change}
      />,
    );

    expect(screen.getByRole('button', { name: 'Elaborata' })).not.toBeNull();
    expect(screen.getByRole('button', { name: 'Originale' })).not.toBeNull();
    expect(screen.getByRole('button', { name: 'Contagocce' })).not.toBeNull();

    const img = container.querySelector('img') as HTMLImageElement;
    expect(img).not.toBeNull();
    setElementDimensions(img, 1920, 1080);
    fireEvent.load(img);

    const canvas = container.querySelector('canvas') as HTMLCanvasElement;
    expect(canvas.width).toBe(480);
    expect(canvas.height).toBe(270);
    expect(applyChromaKeyMock).toHaveBeenCalledTimes(1);
    expect(applyChromaKeyMock).toHaveBeenCalledWith(
      expect.any(Uint8ClampedArray),
      '#00ff00',
      25,
      10,
    );

    // Left pixel was green -> keyed out to transparent (alpha = 0)
    const displayStore = canvasStores.get(canvas)!;
    expect(displayStore.pixels[3]).toBe(0);

    // Switch language to English without reloading image
    rerender(
      <ChromaPreview
        url="/sample.png"
        video={false}
        it={false}
        draft={baseDraft}
        change={change}
      />,
    );
    expect(screen.getByRole('button', { name: 'Processed' })).not.toBeNull();
    expect(screen.getByRole('button', { name: 'Original' })).not.toBeNull();
    expect(screen.getByRole('button', { name: 'Eyedropper' })).not.toBeNull();
  });

  it('toggles original/processed and updates draft live without reloading the image', () => {
    const change = vi.fn();
    const { container, rerender } = render(
      <ChromaPreview
        url="/sample.png"
        video={false}
        it={false}
        draft={baseDraft}
        change={change}
      />,
    );

    const imgBefore = container.querySelector('img') as HTMLImageElement;
    setElementDimensions(imgBefore, 400, 200);
    fireEvent.load(imgBefore);

    const canvas = container.querySelector('canvas') as HTMLCanvasElement;
    const store = canvasStores.get(canvas)!;
    expect(store.pixels[3]).toBe(0); // keyed transparent

    // Toggle to Original -> pixel alpha restored to 255 from pristine original frame
    fireEvent.click(screen.getByRole('button', { name: 'Original' }));
    expect(canvasStores.get(canvas)!.pixels[3]).toBe(255);
    expect(canvasStores.get(canvas)!.pixels[1]).toBe(255);

    // Toggle back to Processed
    fireEvent.click(screen.getByRole('button', { name: 'Processed' }));
    expect(canvasStores.get(canvas)!.pixels[3]).toBe(0);

    const callsBeforeDraftChange = applyChromaKeyMock.mock.calls.length;
    rerender(
      <ChromaPreview
        url="/sample.png"
        video={false}
        it={false}
        draft={{ ...baseDraft, tolerance: 42, softness: 15 }}
        change={change}
      />,
    );

    const imgAfter = container.querySelector('img') as HTMLImageElement;
    expect(imgAfter).toBe(imgBefore);
    expect(applyChromaKeyMock.mock.calls.length).toBe(callsBeforeDraftChange + 1);
    expect(applyChromaKeyMock).toHaveBeenLastCalledWith(
      expect.any(Uint8ClampedArray),
      '#00ff00',
      42,
      15,
    );
  });

  it('picks original un-keyed pixel via click, touch, and keyboard even when transparent after key, and auto-enables draft', () => {
    const change = vi.fn();
    const disabledDraft: ChromaKeySpec = {
      enabled: false,
      color: '#ff0000',
      tolerance: 20,
      softness: 5,
    };

    const { container, rerender } = render(
      <ChromaPreview
        url="/sample.png"
        video={false}
        it={false}
        draft={disabledDraft}
        change={change}
      />,
    );

    const img = container.querySelector('img') as HTMLImageElement;
    setElementDimensions(img, 400, 200);
    fireEvent.load(img);

    const canvas = container.querySelector('canvas') as HTMLCanvasElement;
    canvas.getBoundingClientRect = () =>
      ({
        left: 0,
        top: 0,
        width: 400,
        height: 200,
        right: 400,
        bottom: 200,
        x: 0,
        y: 0,
        toJSON: () => ({}),
      }) as DOMRect;

    // Enable eyedropper
    fireEvent.click(screen.getByRole('button', { name: 'Eyedropper' }));

    // Click left side (green #00ff00) -> auto-enables chroma key
    fireEvent.click(canvas, { clientX: 50, clientY: 100 });
    expect(change).toHaveBeenLastCalledWith({
      enabled: true,
      color: '#00ff00',
      tolerance: 20,
      softness: 5,
    });

    // Apply enabled draft so left side becomes transparent on display canvas
    rerender(
      <ChromaPreview
        url="/sample.png"
        video={false}
        it={false}
        draft={{ enabled: true, color: '#00ff00', tolerance: 25, softness: 5 }}
        change={change}
      />,
    );
    expect(canvasStores.get(canvas)!.pixels[3]).toBe(0);

    // Click SAME transparent left pixel again -> still samples original green #00ff00!
    fireEvent.click(canvas, { clientX: 50, clientY: 100 });
    expect(change).toHaveBeenLastCalledWith({
      enabled: true,
      color: '#00ff00',
      tolerance: 25,
      softness: 5,
    });

    // Touch right side (#123456) -> samples right side color
    fireEvent.touchEnd(canvas, {
      changedTouches: [{ clientX: 350, clientY: 100 }],
    });
    expect(change).toHaveBeenLastCalledWith({
      enabled: true,
      color: '#123456',
      tolerance: 25,
      softness: 5,
    });

    // Keyboard sampling: move left with ArrowLeft + Shift and press Enter -> samples green
    fireEvent.keyDown(canvas, { key: 'ArrowLeft', shiftKey: true });
    fireEvent.keyDown(canvas, { key: 'ArrowLeft', shiftKey: true });
    fireEvent.keyDown(canvas, { key: 'ArrowLeft', shiftKey: true });
    fireEvent.keyDown(canvas, { key: 'ArrowLeft', shiftKey: true });
    fireEvent.keyDown(canvas, { key: 'ArrowLeft', shiftKey: true });
    fireEvent.keyDown(canvas, { key: 'ArrowLeft', shiftKey: true });
    fireEvent.keyDown(canvas, { key: 'Enter' });
    expect(change).toHaveBeenLastCalledWith({
      enabled: true,
      color: '#00ff00',
      tolerance: 25,
      softness: 5,
    });

    // Escape exits eyedropper mode
    fireEvent.keyDown(canvas, { key: 'Escape' });
    expect(
      screen.getByRole('button', { name: 'Eyedropper' }).getAttribute('aria-pressed'),
    ).toBe('false');
  });

  it('supports optional native EyeDropper and ignores AbortError', async () => {
    const change = vi.fn();
    const openMock = vi
      .fn()
      .mockResolvedValueOnce({ sRGBHex: '#33AA55' })
      .mockRejectedValueOnce(new DOMException('Cancelled', 'AbortError'));

    (window as unknown as { EyeDropper: unknown }).EyeDropper = class {
      open = openMock;
    };

    render(
      <ChromaPreview
        url="/sample.png"
        video={false}
        it={false}
        draft={{ enabled: false, color: '#000000', tolerance: 15, softness: 5 }}
        change={change}
      />,
    );

    const sysBtn = screen.getByRole('button', { name: 'System eyedropper' });
    await act(async () => {
      fireEvent.click(sysBtn);
    });
    expect(change).toHaveBeenCalledWith({
      enabled: true,
      color: '#33aa55',
      tolerance: 15,
      softness: 5,
    });

    // Second invocation rejects with AbortError -> must NOT show an alert
    await act(async () => {
      fireEvent.click(sysBtn);
    });
    expect(screen.queryByRole('alert')).toBeNull();
  });

  it('handles video muted loop, play/pause, seek, 24fps draw throttle, and unmount cleanup', async () => {
    const change = vi.fn();
    let rafIdCounter = 0;
    const rafCallbacks = new Map<number, FrameRequestCallback>();
    const cancelSpy = vi.fn((id: number) => {
      rafCallbacks.delete(id);
    });

    window.requestAnimationFrame = vi.fn((cb: FrameRequestCallback) => {
      rafIdCounter += 1;
      rafCallbacks.set(rafIdCounter, cb);
      return rafIdCounter;
    });
    window.cancelAnimationFrame = cancelSpy;

    const { container, unmount } = render(
      <ChromaPreview
        url="/clip.mp4"
        video={true}
        it={false}
        draft={baseDraft}
        change={change}
      />,
    );

    const videoEl = container.querySelector('video') as HTMLVideoElement;
    expect(videoEl).not.toBeNull();
    expect(videoEl.muted).toBe(true);
    expect(videoEl.loop).toBe(true);

    const { playSpy, pauseSpy } = setVideoProps(videoEl, {
      width: 1280,
      height: 720,
      duration: 12,
    });

    fireEvent.loadedMetadata(videoEl);
    fireEvent.loadedData(videoEl);

    const canvas = container.querySelector('canvas') as HTMLCanvasElement;
    expect(canvas.width).toBe(480);
    expect(canvas.height).toBe(270);

    // Play video
    const playBtn = screen.getByRole('button', { name: 'Play' });
    await act(async () => {
      fireEvent.click(playBtn);
    });
    expect(playSpy).toHaveBeenCalledTimes(1);

    // Simulate 7 rAF ticks at 60fps (0, 16, 32, 48, 64, 80, 96ms) -> throttled to <=24fps (3 draws)
    const callsBeforeLoop = applyChromaKeyMock.mock.calls.length;
    const timestamps = [0, 16, 32, 48, 64, 80, 96];
    for (const ts of timestamps) {
      const entries = Array.from(rafCallbacks.entries());
      rafCallbacks.clear();
      act(() => {
        for (const [, cb] of entries) {
          cb(ts);
        }
      });
    }
    expect(applyChromaKeyMock.mock.calls.length - callsBeforeLoop).toBe(3);

    // Seek video
    const slider = screen.getByRole('slider', { name: 'Seek video' }) as HTMLInputElement;
    fireEvent.change(slider, { target: { value: '5.5' } });
    expect(videoEl.currentTime).toBe(5.5);

    // Unmount cleans up rAF and pauses video
    unmount();
    expect(cancelSpy).toHaveBeenCalled();
    expect(pauseSpy).toHaveBeenCalled();
  });

  it('blocks cross-origin URLs and catches tainted-canvas SecurityError safely', () => {
    const change = vi.fn();
    const { container, rerender } = render(
      <ChromaPreview
        url="https://cross-origin.example/secret.png"
        video={false}
        it={false}
        draft={baseDraft}
        change={change}
      />,
    );

    expect(container.querySelector('img')).toBeNull();
    expect(screen.getByRole('alert').textContent).toContain('same-origin');

    // Now render same-origin URL but simulate SecurityError on getImageData
    throwSecurityErrorOnGetImageData = true;
    rerender(
      <ChromaPreview
        url="/tainted.png"
        video={false}
        it={false}
        draft={baseDraft}
        change={change}
      />,
    );

    const img = container.querySelector('img') as HTMLImageElement;
    setElementDimensions(img, 320, 180);
    fireEvent.load(img);

    expect(screen.getByRole('alert').textContent).toContain('SecurityError');
  });
});
