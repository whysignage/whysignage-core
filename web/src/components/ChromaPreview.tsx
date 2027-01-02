import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import type { ChromaKeySpec } from '../types';
import { applyChromaKeyToImageData } from '../utils/mediaProbe';

export const MAX_PREVIEW_WIDTH = 480;
export const MAX_PREVIEW_HEIGHT = 270;
export const MAX_PREVIEW_FPS = 24;
export const FRAME_INTERVAL_MS = 1000 / MAX_PREVIEW_FPS;

export type ObjectFitMode = 'contain' | 'cover' | 'fill' | 'none' | 'scale-down';

export interface ChromaPreviewProps {
  url: string;
  video: boolean;
  it: boolean;
  draft: ChromaKeySpec;
  change: (d: ChromaKeySpec) => void;
}

export interface PointMappingInput {
  clientX: number;
  clientY: number;
  rect: Pick<DOMRectReadOnly, 'left' | 'top' | 'width' | 'height'>;
  intrinsicWidth: number;
  intrinsicHeight: number;
  objectFit?: ObjectFitMode;
  objectPositionX?: number;
  objectPositionY?: number;
}

interface NativeEyeDropperResult {
  sRGBHex: string;
}

interface NativeEyeDropper {
  open(options?: { signal?: AbortSignal }): Promise<NativeEyeDropperResult>;
}

interface WindowWithEyeDropper extends Window {
  EyeDropper?: new () => NativeEyeDropper;
}

type PreviewErrorCode =
  | 'invalid_url'
  | 'cross_origin'
  | 'tainted'
  | 'load_error'
  | 'canvas_error'
  | 'eyedropper_error';

interface Size {
  width: number;
  height: number;
}

interface SampledInfo {
  hex: string;
  x?: number;
  y?: number;
}

const HEX_COLOR_RE = /^#[0-9a-f]{6}$/i;
const SAFE_DATA_MEDIA_RE = /^data:(image|video)\//i;

function clampByte(value: number): number {
  if (!Number.isFinite(value)) return 0;
  if (value <= 0) return 0;
  if (value >= 255) return 255;
  return Math.round(value);
}

export function rgbToHex(r: number, g: number, b: number): string {
  const rr = clampByte(r).toString(16).padStart(2, '0');
  const gg = clampByte(g).toString(16).padStart(2, '0');
  const bb = clampByte(b).toString(16).padStart(2, '0');
  return `#${rr}${gg}${bb}`;
}

export function normalizeHexColor(color: string, fallback = '#00ff00'): string {
  if (typeof color !== 'string') return fallback;
  const trimmed = color.trim();
  if (HEX_COLOR_RE.test(trimmed)) return trimmed.toLowerCase();
  if (/^#[0-9a-f]{3}$/i.test(trimmed)) {
    const r = trimmed[1] ?? '0';
    const g = trimmed[2] ?? '0';
    const b = trimmed[3] ?? '0';
    return `#${r}${r}${g}${g}${b}${b}`.toLowerCase();
  }
  return fallback;
}

export function computeBoundedSize(
  intrinsicWidth: number,
  intrinsicHeight: number,
  maxWidth = MAX_PREVIEW_WIDTH,
  maxHeight = MAX_PREVIEW_HEIGHT,
): Size {
  if (
    !Number.isFinite(intrinsicWidth) ||
    !Number.isFinite(intrinsicHeight) ||
    !Number.isFinite(maxWidth) ||
    !Number.isFinite(maxHeight) ||
    intrinsicWidth <= 0 ||
    intrinsicHeight <= 0 ||
    maxWidth <= 0 ||
    maxHeight <= 0
  ) {
    return { width: 0, height: 0 };
  }

  const scale = Math.min(1, maxWidth / intrinsicWidth, maxHeight / intrinsicHeight);
  const width = Math.max(1, Math.min(Math.floor(maxWidth), Math.round(intrinsicWidth * scale)));
  const height = Math.max(1, Math.min(Math.floor(maxHeight), Math.round(intrinsicHeight * scale)));
  return { width, height };
}

export function isSameOriginUrl(rawUrl: string, baseHref?: string): boolean {
  if (typeof rawUrl !== 'string') return false;
  const trimmed = rawUrl.trim();
  if (!trimmed) return false;

  if (SAFE_DATA_MEDIA_RE.test(trimmed)) {
    return true;
  }

  const runtimeHref =
    baseHref ??
    (typeof window !== 'undefined' && window.location && window.location.href
      ? window.location.href
      : 'http://localhost/');

  let baseUrl: URL;
  try {
    baseUrl = new URL(runtimeHref);
  } catch {
    return false;
  }

  const lower = trimmed.toLowerCase();
  if (lower.startsWith('blob:')) {
    const inner = trimmed.slice(5);
    if (!inner) return false;
    if (inner.toLowerCase().startsWith('null/')) {
      return baseUrl.origin === 'null';
    }
    try {
      const innerUrl = new URL(inner);
      if (innerUrl.protocol !== 'http:' && innerUrl.protocol !== 'https:') {
        return false;
      }
      return baseUrl.origin !== 'null' && innerUrl.origin === baseUrl.origin;
    } catch {
      return false;
    }
  }

  if (baseUrl.origin === 'null') {
    const hasSchemeOrProtocolRelative = /^[a-z][a-z0-9+.-]*:/i.test(trimmed) || trimmed.startsWith('//');
    if (hasSchemeOrProtocolRelative) {
      return false;
    }
    return true;
  }

  try {
    const resolved = new URL(trimmed, baseUrl.href);
    if (resolved.protocol !== 'http:' && resolved.protocol !== 'https:') {
      return false;
    }
    return resolved.origin === baseUrl.origin;
  } catch {
    return false;
  }
}

export function mapClientPointToMediaPixel(
  input: PointMappingInput,
): { x: number; y: number } | null {
  const {
    clientX,
    clientY,
    rect,
    intrinsicWidth,
    intrinsicHeight,
    objectFit = 'contain',
    objectPositionX = 0.5,
    objectPositionY = 0.5,
  } = input;

  if (
    !Number.isFinite(clientX) ||
    !Number.isFinite(clientY) ||
    !Number.isFinite(rect.left) ||
    !Number.isFinite(rect.top) ||
    !Number.isFinite(rect.width) ||
    !Number.isFinite(rect.height) ||
    !Number.isFinite(intrinsicWidth) ||
    !Number.isFinite(intrinsicHeight) ||
    rect.width <= 0 ||
    rect.height <= 0 ||
    intrinsicWidth <= 0 ||
    intrinsicHeight <= 0
  ) {
    return null;
  }

  const localX = clientX - rect.left;
  const localY = clientY - rect.top;
  if (localX < 0 || localY < 0 || localX > rect.width || localY > rect.height) {
    return null;
  }

  let renderW = rect.width;
  let renderH = rect.height;

  switch (objectFit) {
    case 'fill': {
      renderW = rect.width;
      renderH = rect.height;
      break;
    }
    case 'contain': {
      const scale = Math.min(rect.width / intrinsicWidth, rect.height / intrinsicHeight);
      renderW = intrinsicWidth * scale;
      renderH = intrinsicHeight * scale;
      break;
    }
    case 'cover': {
      const scale = Math.max(rect.width / intrinsicWidth, rect.height / intrinsicHeight);
      renderW = intrinsicWidth * scale;
      renderH = intrinsicHeight * scale;
      break;
    }
    case 'none': {
      renderW = intrinsicWidth;
      renderH = intrinsicHeight;
      break;
    }
    case 'scale-down': {
      const scale = Math.min(1, rect.width / intrinsicWidth, rect.height / intrinsicHeight);
      renderW = intrinsicWidth * scale;
      renderH = intrinsicHeight * scale;
      break;
    }
  }

  if (renderW <= 0 || renderH <= 0) {
    return null;
  }

  const posX = Number.isFinite(objectPositionX) ? objectPositionX : 0.5;
  const posY = Number.isFinite(objectPositionY) ? objectPositionY : 0.5;
  const offsetX = (rect.width - renderW) * posX;
  const offsetY = (rect.height - renderH) * posY;

  const u = (localX - offsetX) / renderW;
  const v = (localY - offsetY) / renderH;

  if (u < 0 || u > 1 || v < 0 || v > 1) {
    return null;
  }

  const x = Math.min(intrinsicWidth - 1, Math.max(0, Math.floor(u * intrinsicWidth)));
  const y = Math.min(intrinsicHeight - 1, Math.max(0, Math.floor(v * intrinsicHeight)));
  return { x, y };
}

function formatTime(seconds: number): string {
  if (!Number.isFinite(seconds) || seconds < 0) return '0:00';
  const totalSeconds = Math.floor(seconds);
  const mins = Math.floor(totalSeconds / 60);
  const secs = totalSeconds % 60;
  return `${mins}:${secs.toString().padStart(2, '0')}`;
}

function getErrorName(err: unknown): string {
  if (err && typeof err === 'object' && 'name' in err) {
    const name = (err as { name?: unknown }).name;
    return typeof name === 'string' ? name : '';
  }
  return '';
}

function isSecurityError(err: unknown): boolean {
  return getErrorName(err) === 'SecurityError';
}

function isAbortError(err: unknown): boolean {
  return getErrorName(err) === 'AbortError';
}

function readObjectFit(element: HTMLElement): ObjectFitMode {
  if (typeof window === 'undefined' || typeof window.getComputedStyle !== 'function') {
    return 'contain';
  }
  const value = window.getComputedStyle(element).objectFit;
  if (
    value === 'contain' ||
    value === 'cover' ||
    value === 'fill' ||
    value === 'none' ||
    value === 'scale-down'
  ) {
    return value;
  }
  return 'contain';
}

function createOutputImageData(
  ctx: CanvasRenderingContext2D,
  bytes: Uint8ClampedArray,
  width: number,
  height: number,
): ImageData {
  if (typeof ImageData === 'function') {
    return new ImageData(new Uint8ClampedArray(bytes), width, height);
  }
  if (typeof ctx.createImageData === 'function') {
    const imgData = ctx.createImageData(width, height);
    if (imgData && imgData.data && typeof imgData.data.set === 'function') {
      imgData.data.set(bytes);
      return imgData;
    }
  }
  return { data: bytes, width, height } as ImageData;
}

function getLabels(it: boolean) {
  if (it) {
    return {
      processed: 'Elaborata',
      original: 'Originale',
      viewModeGroup: 'Modalità anteprima',
      eyedropper: 'Contagocce',
      eyedropperActive: 'Contagocce attivo',
      systemEyedropper: 'Schermo',
      systemEyedropperAria: 'Contagocce di sistema',
      eyedropperHint:
        "Clicca o tocca l'anteprima per campionare il colore originale (frecce + Invio da tastiera)",
      canvasAria: 'Anteprima chroma key',
      canvasPickAria:
        'Anteprima chroma key in modalità contagocce: clicca, tocca o usa frecce e Invio per campionare il colore originale',
      play: 'Riproduci',
      pause: 'Pausa',
      seek: 'Posizione video',
      mutedLoop: 'Muto · Loop',
      loading: 'Caricamento anteprima...',
      chromaOff: 'Chroma disattivo',
      sampledAnnouncement: (hex: string) => `Colore campionato: ${hex}. Chroma key attivo.`,
      errors: {
        invalid_url: 'URL media non valido.',
        cross_origin: 'Anteprima bloccata: sono consentiti solo media della stessa origine.',
        tainted:
          'Impossibile leggere i pixel: il canvas è protetto da restrizioni di origine (SecurityError).',
        load_error: 'Impossibile caricare il media selezionato.',
        canvas_error: 'Contesto canvas 2D non disponibile.',
        eyedropper_error: 'Impossibile completare il campionamento del colore.',
      },
    };
  }
  return {
    processed: 'Processed',
    original: 'Original',
    viewModeGroup: 'Preview mode',
    eyedropper: 'Eyedropper',
    eyedropperActive: 'Eyedropper active',
    systemEyedropper: 'Screen',
    systemEyedropperAria: 'System eyedropper',
    eyedropperHint:
      'Click or tap preview to sample original color (arrow keys + Enter with keyboard)',
    canvasAria: 'Chroma key preview',
    canvasPickAria:
      'Chroma key preview in eyedropper mode: click, tap, or use arrow keys and Enter to sample original color',
    play: 'Play',
    pause: 'Pause',
    seek: 'Seek video',
    mutedLoop: 'Muted · Loop',
    loading: 'Loading preview...',
    chromaOff: 'Chroma off',
    sampledAnnouncement: (hex: string) => `Sampled color: ${hex}. Chroma key enabled.`,
    errors: {
      invalid_url: 'Invalid media URL.',
      cross_origin: 'Preview blocked: only same-origin media is allowed.',
      tainted:
        'Unable to read pixels: canvas is tainted by origin restrictions (SecurityError).',
      load_error: 'Failed to load the selected media.',
      canvas_error: '2D canvas context unavailable.',
      eyedropper_error: 'Unable to complete color sampling.',
    },
  };
}

export function ChromaPreview({
  url,
  video,
  it,
  draft,
  change,
}: ChromaPreviewProps): React.ReactElement {
  const labels = useMemo(() => getLabels(it), [it]);

  const trimmedUrl = url.trim();
  const safeUrl = useMemo(() => {
    if (!trimmedUrl) return null;
    return isSameOriginUrl(trimmedUrl) ? trimmedUrl : null;
  }, [trimmedUrl]);

  const urlError: PreviewErrorCode | null = useMemo(() => {
    if (!trimmedUrl) return 'invalid_url';
    if (!safeUrl) return 'cross_origin';
    return null;
  }, [trimmedUrl, safeUrl]);

  const [showOriginal, setShowOriginal] = useState(false);
  const [eyedropperActive, setEyedropperActive] = useState(false);
  const [keyboardReticleVisible, setKeyboardReticleVisible] = useState(false);
  const [reticle, setReticle] = useState<{ x: number; y: number }>({ x: 0.5, y: 0.5 });
  const [isReady, setIsReady] = useState(false);
  const [runtimeError, setRuntimeError] = useState<PreviewErrorCode | null>(null);
  const [canvasSize, setCanvasSize] = useState<Size>({ width: 0, height: 0 });
  const [isPlaying, setIsPlaying] = useState(false);
  const [currentTime, setCurrentTime] = useState(0);
  const [duration, setDuration] = useState(0);
  const [lastSampled, setLastSampled] = useState<SampledInfo | null>(null);

  const displayCanvasRef = useRef<HTMLCanvasElement | null>(null);
  const sourceCanvasRef = useRef<HTMLCanvasElement | null>(null);
  const sampleCanvasRef = useRef<HTMLCanvasElement | null>(null);
  const imgRef = useRef<HTMLImageElement | null>(null);
  const videoRef = useRef<HTMLVideoElement | null>(null);
  const lastOriginalFrameRef = useRef<ImageData | null>(null);
  const intrinsicSizeRef = useRef<Size>({ width: 0, height: 0 });

  const draftRef = useRef<ChromaKeySpec>(draft);
  const showOriginalRef = useRef<boolean>(showOriginal);
  const changeRef = useRef<(d: ChromaKeySpec) => void>(change);

  const rafIdRef = useRef<number | null>(null);
  const lastDrawTimeRef = useRef<number>(-Infinity);
  const lastReportedTimeRef = useRef<number>(-1);
  const lastTouchTimeRef = useRef<number>(0);
  const mountedRef = useRef<boolean>(true);
  const nativeEyeDropperAbortRef = useRef<AbortController | null>(null);

  draftRef.current = draft;
  showOriginalRef.current = showOriginal;
  changeRef.current = change;

  const activeError: PreviewErrorCode | null = urlError ?? runtimeError;

  const hasNativeEyeDropper =
    typeof window !== 'undefined' &&
    typeof (window as WindowWithEyeDropper).EyeDropper === 'function';

  const stopAnimationLoop = useCallback(() => {
    if (rafIdRef.current !== null && typeof cancelAnimationFrame === 'function') {
      cancelAnimationFrame(rafIdRef.current);
      rafIdRef.current = null;
    }
  }, []);

  const clearDisplayCanvas = useCallback(() => {
    const canvas = displayCanvasRef.current;
    if (!canvas) return;
    const ctx = canvas.getContext('2d');
    if (ctx && canvas.width > 0 && canvas.height > 0) {
      ctx.clearRect(0, 0, canvas.width, canvas.height);
    }
  }, []);

  const releaseOffscreenCanvases = useCallback(() => {
    if (sourceCanvasRef.current) {
      sourceCanvasRef.current.width = 0;
      sourceCanvasRef.current.height = 0;
      sourceCanvasRef.current = null;
    }
    if (sampleCanvasRef.current) {
      sampleCanvasRef.current.width = 0;
      sampleCanvasRef.current.height = 0;
      sampleCanvasRef.current = null;
    }
    lastOriginalFrameRef.current = null;
  }, []);

  const paintDisplayFromOriginal = useCallback((originalData: ImageData): boolean => {
    const displayCanvas = displayCanvasRef.current;
    if (!displayCanvas) return false;
    const displayCtx = displayCanvas.getContext('2d');
    if (!displayCtx) {
      setRuntimeError('canvas_error');
      return false;
    }

    if (
      displayCanvas.width !== originalData.width ||
      displayCanvas.height !== originalData.height
    ) {
      displayCanvas.width = originalData.width;
      displayCanvas.height = originalData.height;
    }

    const currentDraft = draftRef.current;
    if (showOriginalRef.current || !currentDraft.enabled) {
      displayCtx.putImageData(originalData, 0, 0);
      return true;
    }

    const processedBytes = new Uint8ClampedArray(originalData.data);
    const safeColor = normalizeHexColor(currentDraft.color);
    const safeTolerance = Number.isFinite(currentDraft.tolerance) ? currentDraft.tolerance : 0;
    const safeSoftness = Number.isFinite(currentDraft.softness) ? currentDraft.softness : 0;

    applyChromaKeyToImageData(processedBytes, safeColor, safeTolerance, safeSoftness);
    const outData = createOutputImageData(
      displayCtx,
      processedBytes,
      originalData.width,
      originalData.height,
    );
    displayCtx.putImageData(outData, 0, 0);
    return true;
  }, []);

  const renderFromMedia = useCallback((): boolean => {
    if (!mountedRef.current || !safeUrl) return false;

    const mediaEl = video ? videoRef.current : imgRef.current;
    if (!mediaEl) return false;

    let intrinsicWidth = 0;
    let intrinsicHeight = 0;
    if (video) {
      const vid = mediaEl as HTMLVideoElement;
      if (vid.readyState < 2 && vid.videoWidth <= 0) return false;
      intrinsicWidth = vid.videoWidth;
      intrinsicHeight = vid.videoHeight;
    } else {
      const img = mediaEl as HTMLImageElement;
      intrinsicWidth = img.naturalWidth;
      intrinsicHeight = img.naturalHeight;
    }

    if (intrinsicWidth <= 0 || intrinsicHeight <= 0) {
      return false;
    }

    const bounded = computeBoundedSize(
      intrinsicWidth,
      intrinsicHeight,
      MAX_PREVIEW_WIDTH,
      MAX_PREVIEW_HEIGHT,
    );
    if (bounded.width <= 0 || bounded.height <= 0) {
      return false;
    }

    intrinsicSizeRef.current = { width: intrinsicWidth, height: intrinsicHeight };

    if (!sourceCanvasRef.current) {
      sourceCanvasRef.current = document.createElement('canvas');
    }
    const sourceCanvas = sourceCanvasRef.current;
    if (sourceCanvas.width !== bounded.width || sourceCanvas.height !== bounded.height) {
      sourceCanvas.width = bounded.width;
      sourceCanvas.height = bounded.height;
    }

    const srcCtx = sourceCanvas.getContext('2d', { willReadFrequently: true });
    if (!srcCtx) {
      setRuntimeError('canvas_error');
      return false;
    }

    try {
      srcCtx.clearRect(0, 0, bounded.width, bounded.height);
      srcCtx.drawImage(mediaEl, 0, 0, bounded.width, bounded.height);
      const originalData = srcCtx.getImageData(0, 0, bounded.width, bounded.height);
      lastOriginalFrameRef.current = originalData;

      const painted = paintDisplayFromOriginal(originalData);
      if (!painted) return false;

      setRuntimeError(null);
      setIsReady(true);
      setCanvasSize((prev) =>
        prev.width === bounded.width && prev.height === bounded.height ? prev : bounded,
      );
      return true;
    } catch (err) {
      stopAnimationLoop();
      clearDisplayCanvas();
      lastOriginalFrameRef.current = null;
      setEyedropperActive(false);
      if (isSecurityError(err)) {
        setRuntimeError('tainted');
      } else {
        setRuntimeError('canvas_error');
      }
      return false;
    }
  }, [clearDisplayCanvas, paintDisplayFromOriginal, safeUrl, stopAnimationLoop, video]);

  const startAnimationLoop = useCallback(() => {
    if (!video || typeof requestAnimationFrame !== 'function') return;
    stopAnimationLoop();
    lastDrawTimeRef.current = -Infinity;

    const tick = (timestamp: number) => {
      if (!mountedRef.current) return;
      const vid = videoRef.current;
      if (!vid || vid.paused || vid.ended) {
        rafIdRef.current = null;
        return;
      }

      if (timestamp - lastDrawTimeRef.current >= FRAME_INTERVAL_MS) {
        lastDrawTimeRef.current = timestamp;
        const ok = renderFromMedia();
        if (!ok) {
          rafIdRef.current = null;
          return;
        }
        const t = vid.currentTime;
        if (Number.isFinite(t) && Math.abs(t - lastReportedTimeRef.current) >= 0.05) {
          lastReportedTimeRef.current = t;
          setCurrentTime(t);
        }
      }

      if (mountedRef.current && vid && !vid.paused && !vid.ended) {
        rafIdRef.current = requestAnimationFrame(tick);
      } else {
        rafIdRef.current = null;
      }
    };

    rafIdRef.current = requestAnimationFrame(tick);
  }, [renderFromMedia, stopAnimationLoop, video]);

  // Live update display canvas whenever draft or original/processed mode changes without reloading media
  useEffect(() => {
    if (urlError || !lastOriginalFrameRef.current) return;
    paintDisplayFromOriginal(lastOriginalFrameRef.current);
  }, [
    draft.enabled,
    draft.color,
    draft.tolerance,
    draft.softness,
    showOriginal,
    urlError,
    paintDisplayFromOriginal,
  ]);

  // Reset state when media URL or media type changes
  useEffect(() => {
    stopAnimationLoop();
    setRuntimeError(null);
    setIsReady(false);
    setIsPlaying(false);
    setCurrentTime(0);
    setDuration(0);
    setCanvasSize({ width: 0, height: 0 });
    setLastSampled(null);
    intrinsicSizeRef.current = { width: 0, height: 0 };
    lastOriginalFrameRef.current = null;
    lastReportedTimeRef.current = -1;
    clearDisplayCanvas();

    if (!safeUrl) {
      setEyedropperActive(false);
      return;
    }

    if (video) {
      const vid = videoRef.current;
      if (vid) {
        vid.muted = true;
        vid.loop = true;
        if (vid.readyState >= 2 && vid.videoWidth > 0 && vid.videoHeight > 0) {
          if (Number.isFinite(vid.duration) && vid.duration > 0) {
            setDuration(vid.duration);
          }
          renderFromMedia();
        }
      }
    } else {
      const img = imgRef.current;
      if (img && img.complete && img.naturalWidth > 0 && img.naturalHeight > 0) {
        renderFromMedia();
      }
    }
  }, [safeUrl, video, clearDisplayCanvas, renderFromMedia, stopAnimationLoop]);

  // Full cleanup on unmount
  useEffect(() => {
    const mountedVideo = videoRef.current;
    mountedRef.current = true;
    return () => {
      mountedRef.current = false;
      stopAnimationLoop();
      if (nativeEyeDropperAbortRef.current) {
        nativeEyeDropperAbortRef.current.abort();
        nativeEyeDropperAbortRef.current = null;
      }
      const vid = mountedVideo;
      if (vid) {
        try {
          vid.pause();
        } catch {
          // Ignore pause errors during teardown
        }
      }
      releaseOffscreenCanvases();
    };
  }, [releaseOffscreenCanvases, stopAnimationLoop]);

  const sampleAtIntrinsicPixel = useCallback(
    (ix: number, iy: number): boolean => {
      if (!mountedRef.current || !safeUrl || !isReady || activeError) return false;
      const mediaEl = video ? videoRef.current : imgRef.current;
      if (!mediaEl) return false;

      if (!sampleCanvasRef.current) {
        sampleCanvasRef.current = document.createElement('canvas');
      }
      const sampleCanvas = sampleCanvasRef.current;
      if (sampleCanvas.width !== 1 || sampleCanvas.height !== 1) {
        sampleCanvas.width = 1;
        sampleCanvas.height = 1;
      }

      const sampleCtx = sampleCanvas.getContext('2d', { willReadFrequently: true });
      if (!sampleCtx) {
        setRuntimeError('canvas_error');
        return false;
      }

      try {
        sampleCtx.clearRect(0, 0, 1, 1);
        sampleCtx.drawImage(mediaEl, ix, iy, 1, 1, 0, 0, 1, 1);
        const pixel = sampleCtx.getImageData(0, 0, 1, 1).data;
        const hex = rgbToHex(pixel[0] ?? 0, pixel[1] ?? 0, pixel[2] ?? 0);

        setLastSampled({ hex, x: ix, y: iy });
        changeRef.current({
          ...draftRef.current,
          enabled: true,
          color: hex,
        });
        return true;
      } catch (err) {
        setEyedropperActive(false);
        if (isSecurityError(err)) {
          stopAnimationLoop();
          clearDisplayCanvas();
          lastOriginalFrameRef.current = null;
          setRuntimeError('tainted');
        } else {
          setRuntimeError('eyedropper_error');
        }
        return false;
      }
    },
    [activeError, clearDisplayCanvas, isReady, safeUrl, stopAnimationLoop, video],
  );

  const sampleAtClientPoint = useCallback(
    (clientX: number, clientY: number) => {
      const displayCanvas = displayCanvasRef.current;
      const { width: intrinsicWidth, height: intrinsicHeight } = intrinsicSizeRef.current;
      if (!displayCanvas || intrinsicWidth <= 0 || intrinsicHeight <= 0) return;

      const rect = displayCanvas.getBoundingClientRect();
      const objectFit = readObjectFit(displayCanvas);
      const mapped = mapClientPointToMediaPixel({
        clientX,
        clientY,
        rect,
        intrinsicWidth,
        intrinsicHeight,
        objectFit,
      });
      if (!mapped) return;

      setReticle({
        x: intrinsicWidth > 1 ? mapped.x / (intrinsicWidth - 1) : 0.5,
        y: intrinsicHeight > 1 ? mapped.y / (intrinsicHeight - 1) : 0.5,
      });
      sampleAtIntrinsicPixel(mapped.x, mapped.y);
    },
    [sampleAtIntrinsicPixel],
  );

  const handleCanvasClick = useCallback(
    (e: React.MouseEvent<HTMLCanvasElement>) => {
      if (!eyedropperActive || !isReady || activeError) return;
      if (Date.now() - lastTouchTimeRef.current < 500) return;
      sampleAtClientPoint(e.clientX, e.clientY);
    },
    [activeError, eyedropperActive, isReady, sampleAtClientPoint],
  );

  const handleCanvasTouchEnd = useCallback(
    (e: React.TouchEvent<HTMLCanvasElement>) => {
      if (!eyedropperActive || !isReady || activeError) return;
      const touch = e.changedTouches && e.changedTouches[0];
      if (!touch) return;
      e.preventDefault();
      lastTouchTimeRef.current = Date.now();
      sampleAtClientPoint(touch.clientX, touch.clientY);
    },
    [activeError, eyedropperActive, isReady, sampleAtClientPoint],
  );

  const handleCanvasKeyDown = useCallback(
    (e: React.KeyboardEvent<HTMLCanvasElement>) => {
      if (!eyedropperActive || !isReady || activeError) return;

      if (e.key === 'Escape') {
        e.preventDefault();
        setEyedropperActive(false);
        setKeyboardReticleVisible(false);
        return;
      }

      const step = e.shiftKey ? 0.1 : 0.02;
      if (e.key === 'ArrowLeft') {
        e.preventDefault();
        setKeyboardReticleVisible(true);
        setReticle((prev) => ({ x: Math.max(0, prev.x - step), y: prev.y }));
        return;
      }
      if (e.key === 'ArrowRight') {
        e.preventDefault();
        setKeyboardReticleVisible(true);
        setReticle((prev) => ({ x: Math.min(1, prev.x + step), y: prev.y }));
        return;
      }
      if (e.key === 'ArrowUp') {
        e.preventDefault();
        setKeyboardReticleVisible(true);
        setReticle((prev) => ({ x: prev.x, y: Math.max(0, prev.y - step) }));
        return;
      }
      if (e.key === 'ArrowDown') {
        e.preventDefault();
        setKeyboardReticleVisible(true);
        setReticle((prev) => ({ x: prev.x, y: Math.min(1, prev.y + step) }));
        return;
      }
      if (e.key === 'Enter' || e.key === ' ') {
        e.preventDefault();
        const { width: iw, height: ih } = intrinsicSizeRef.current;
        if (iw <= 0 || ih <= 0) return;
        const ix = Math.min(iw - 1, Math.max(0, Math.floor(reticle.x * iw)));
        const iy = Math.min(ih - 1, Math.max(0, Math.floor(reticle.y * ih)));
        sampleAtIntrinsicPixel(ix, iy);
      }
    },
    [activeError, eyedropperActive, isReady, reticle.x, reticle.y, sampleAtIntrinsicPixel],
  );

  const handleToggleEyedropper = useCallback(() => {
    setEyedropperActive((prev) => {
      const next = !prev;
      if (next) {
        setReticle({ x: 0.5, y: 0.5 });
      } else {
        setKeyboardReticleVisible(false);
      }
      return next;
    });
  }, []);

  const handleNativeEyeDropper = useCallback(async () => {
    if (!hasNativeEyeDropper || activeError) return;
    const EyeDropperCtor = (window as WindowWithEyeDropper).EyeDropper;
    if (!EyeDropperCtor) return;

    if (nativeEyeDropperAbortRef.current) {
      nativeEyeDropperAbortRef.current.abort();
    }
    const controller = new AbortController();
    nativeEyeDropperAbortRef.current = controller;

    try {
      const picker = new EyeDropperCtor();
      const result = await picker.open({ signal: controller.signal });
      if (!mountedRef.current || controller.signal.aborted) return;
      if (result && typeof result.sRGBHex === 'string') {
        const hex = normalizeHexColor(result.sRGBHex);
        setLastSampled({ hex });
        changeRef.current({
          ...draftRef.current,
          enabled: true,
          color: hex,
        });
      }
    } catch (err) {
      if (!mountedRef.current || isAbortError(err)) return;
      setRuntimeError('eyedropper_error');
    } finally {
      if (nativeEyeDropperAbortRef.current === controller) {
        nativeEyeDropperAbortRef.current = null;
      }
    }
  }, [activeError, hasNativeEyeDropper]);

  const handleImageLoad = useCallback(() => {
    if (!mountedRef.current) return;
    renderFromMedia();
  }, [renderFromMedia]);

  const handleMediaError = useCallback(() => {
    if (!mountedRef.current) return;
    stopAnimationLoop();
    clearDisplayCanvas();
    lastOriginalFrameRef.current = null;
    setIsReady(false);
    setIsPlaying(false);
    setEyedropperActive(false);
    setRuntimeError('load_error');
  }, [clearDisplayCanvas, stopAnimationLoop]);

  const handleVideoLoadedMetadata = useCallback(() => {
    if (!mountedRef.current) return;
    const vid = videoRef.current;
    if (!vid) return;
    vid.muted = true;
    vid.loop = true;
    if (Number.isFinite(vid.duration) && vid.duration > 0) {
      setDuration(vid.duration);
    }
  }, []);

  const handleVideoLoadedData = useCallback(() => {
    if (!mountedRef.current) return;
    const vid = videoRef.current;
    if (vid && Number.isFinite(vid.duration) && vid.duration > 0) {
      setDuration(vid.duration);
    }
    renderFromMedia();
  }, [renderFromMedia]);

  const handleVideoSeeked = useCallback(() => {
    if (!mountedRef.current) return;
    const vid = videoRef.current;
    if (vid && Number.isFinite(vid.currentTime)) {
      lastReportedTimeRef.current = vid.currentTime;
      setCurrentTime(vid.currentTime);
    }
    lastDrawTimeRef.current = -Infinity;
    renderFromMedia();
  }, [renderFromMedia]);

  const handleVideoPlay = useCallback(() => {
    if (!mountedRef.current) return;
    setIsPlaying(true);
    startAnimationLoop();
  }, [startAnimationLoop]);

  const handleVideoPause = useCallback(() => {
    if (!mountedRef.current) return;
    setIsPlaying(false);
    stopAnimationLoop();
    renderFromMedia();
  }, [renderFromMedia, stopAnimationLoop]);

  const handleTogglePlayPause = useCallback(() => {
    const vid = videoRef.current;
    if (!vid || !isReady || activeError) return;
    vid.muted = true;
    vid.loop = true;

    if (vid.paused || vid.ended) {
      try {
        const playResult = vid.play();
        if (playResult && typeof playResult.then === 'function') {
          playResult
            .then(() => {
              if (!mountedRef.current) return;
              setIsPlaying(true);
              startAnimationLoop();
            })
            .catch((err: unknown) => {
              if (!mountedRef.current || isAbortError(err)) return;
              setIsPlaying(false);
            });
        } else {
          setIsPlaying(true);
          startAnimationLoop();
        }
      } catch (err) {
        if (!isAbortError(err)) {
          setIsPlaying(false);
        }
      }
    } else {
      vid.pause();
      setIsPlaying(false);
      stopAnimationLoop();
    }
  }, [activeError, isReady, startAnimationLoop, stopAnimationLoop]);

  const handleSeekChange = useCallback(
    (e: React.ChangeEvent<HTMLInputElement>) => {
      const vid = videoRef.current;
      const nextTime = Number(e.target.value);
      if (!vid || !Number.isFinite(nextTime)) return;
      const clamped = Math.max(0, duration > 0 ? Math.min(duration, nextTime) : nextTime);
      vid.currentTime = clamped;
      lastReportedTimeRef.current = clamped;
      setCurrentTime(clamped);
      lastDrawTimeRef.current = -Infinity;
      renderFromMedia();
    },
    [duration, renderFromMedia],
  );

  const normalizedDraftColor = normalizeHexColor(draft.color);
  const canInteract = isReady && !activeError;

  return (
    <div className="flex w-full flex-col gap-2 text-slate-100">
      <div className="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-slate-700/80 bg-slate-900/90 px-2.5 py-1.5 shadow-sm">
        <div
          role="group"
          aria-label={labels.viewModeGroup}
          className="inline-flex rounded-md border border-slate-700 bg-slate-950/70 p-0.5"
        >
          <button
            type="button"
            aria-pressed={!showOriginal}
            onClick={() => setShowOriginal(false)}
            className={`rounded px-2.5 py-1 text-xs font-medium transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-cyan-400 ${
              !showOriginal
                ? 'bg-slate-700 text-slate-50 shadow-sm'
                : 'text-slate-300 hover:text-slate-100'
            }`}
          >
            {labels.processed}
          </button>
          <button
            type="button"
            aria-pressed={showOriginal}
            onClick={() => setShowOriginal(true)}
            className={`rounded px-2.5 py-1 text-xs font-medium transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-cyan-400 ${
              showOriginal
                ? 'bg-slate-700 text-slate-50 shadow-sm'
                : 'text-slate-300 hover:text-slate-100'
            }`}
          >
            {labels.original}
          </button>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          <button
            type="button"
            disabled={!canInteract}
            aria-pressed={eyedropperActive}
            onClick={handleToggleEyedropper}
            className={`inline-flex items-center gap-1.5 rounded-md border px-2.5 py-1 text-xs font-medium transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-cyan-400 disabled:cursor-not-allowed disabled:opacity-45 ${
              eyedropperActive
                ? 'border-cyan-400/80 bg-cyan-500/20 text-cyan-200'
                : 'border-slate-700 bg-slate-800 text-slate-200 hover:bg-slate-700'
            }`}
          >
            <svg
              aria-hidden="true"
              viewBox="0 0 20 20"
              fill="currentColor"
              className="h-3.5 w-3.5 shrink-0"
            >
              <path d="M13.586 3.586a2 2 0 112.828 2.828l-.793.793 1.06 1.06a1 1 0 01-1.414 1.415l-.707-.707-5.657 5.657a2 2 0 01-.878.51l-2.68.766a.75.75 0 01-.928-.928l.766-2.68a2 2 0 01.51-.878l5.657-5.657-.707-.707a1 1 0 011.414-1.414l1.06 1.06.471-.471z" />
            </svg>
            <span>{eyedropperActive ? labels.eyedropperActive : labels.eyedropper}</span>
          </button>

          {hasNativeEyeDropper && (
            <button
              type="button"
              disabled={Boolean(activeError)}
              aria-label={labels.systemEyedropperAria}
              onClick={handleNativeEyeDropper}
              className="inline-flex items-center rounded-md border border-slate-700 bg-slate-800 px-2 py-1 text-xs font-medium text-slate-200 transition-colors hover:bg-slate-700 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-cyan-400 disabled:cursor-not-allowed disabled:opacity-45"
            >
              {labels.systemEyedropper}
            </button>
          )}

          <div className="inline-flex items-center gap-1.5 rounded-md border border-slate-700/80 bg-slate-950/70 px-2 py-1 text-xs">
            <span
              aria-hidden="true"
              className="h-3.5 w-3.5 rounded-sm border border-slate-500/80"
              style={{ backgroundColor: normalizedDraftColor }}
            />
            <span className="font-mono text-[11px] uppercase text-slate-200">
              {normalizedDraftColor}
            </span>
            {!draft.enabled && (
              <span className="rounded bg-slate-800 px-1.5 py-0.5 text-[10px] text-slate-400">
                {labels.chromaOff}
              </span>
            )}
          </div>
        </div>
      </div>

      {eyedropperActive && canInteract && (
        <p className="rounded-md border border-cyan-500/40 bg-slate-900/90 px-2.5 py-1 text-xs text-cyan-200">
          {labels.eyedropperHint}
        </p>
      )}

      <div
        className={`relative flex min-h-[140px] w-full items-center justify-center overflow-hidden rounded-lg border bg-transparent ${
          eyedropperActive && canInteract
            ? 'border-cyan-400/80 ring-1 ring-cyan-400/50'
            : 'border-slate-700/70'
        }`}
      >
        <canvas
          ref={displayCanvasRef}
          role={eyedropperActive && canInteract ? 'button' : 'img'}
          tabIndex={eyedropperActive && canInteract ? 0 : -1}
          aria-label={eyedropperActive && canInteract ? labels.canvasPickAria : labels.canvasAria}
          data-width={canvasSize.width}
          data-height={canvasSize.height}
          onClick={handleCanvasClick}
          onTouchEnd={handleCanvasTouchEnd}
          onKeyDown={handleCanvasKeyDown}
          onFocus={() => {
            if (eyedropperActive && canInteract) setKeyboardReticleVisible(true);
          }}
          onBlur={() => setKeyboardReticleVisible(false)}
          className={`block max-h-[270px] max-w-full bg-transparent object-contain select-none focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-cyan-400 ${
            eyedropperActive && canInteract ? 'cursor-crosshair touch-none' : ''
          } ${isReady && !activeError ? 'opacity-100' : 'opacity-0'}`}
        />

        {eyedropperActive && canInteract && keyboardReticleVisible && (
          <div
            aria-hidden="true"
            className="pointer-events-none absolute inset-0 flex items-center justify-center"
          >
            <div
              className="relative"
              style={{
                width: canvasSize.width > 0 ? `${canvasSize.width}px` : '100%',
                height: canvasSize.height > 0 ? `${canvasSize.height}px` : '100%',
                maxWidth: '100%',
                maxHeight: '270px',
              }}
            >
              <span
                className="absolute h-4 w-4 -translate-x-1/2 -translate-y-1/2 rounded-full border-2 border-cyan-300 shadow-[0_0_0_1px_rgba(15,23,42,0.9)]"
                style={{
                  left: `${Math.round(reticle.x * 1000) / 10}%`,
                  top: `${Math.round(reticle.y * 1000) / 10}%`,
                }}
              />
            </div>
          </div>
        )}

        {!isReady && !activeError && (
          <div className="pointer-events-none absolute inset-0 flex items-center justify-center">
            <span className="rounded-md border border-slate-700 bg-slate-900/90 px-3 py-1.5 text-xs text-slate-300">
              {labels.loading}
            </span>
          </div>
        )}

        {activeError && (
          <div
            role="alert"
            className="absolute inset-0 flex items-center justify-center bg-slate-950/85 p-4 text-center"
          >
            <p className="max-w-md rounded-md border border-rose-500/40 bg-rose-950/60 px-3 py-2 text-xs text-rose-200">
              {labels.errors[activeError]}
            </p>
          </div>
        )}

        {safeUrl && !video && (
          <img
            ref={imgRef}
            src={safeUrl}
            alt=""
            aria-hidden="true"
            tabIndex={-1}
            onLoad={handleImageLoad}
            onError={handleMediaError}
            className="pointer-events-none absolute h-px w-px overflow-hidden opacity-0"
          />
        )}

        {safeUrl && video && (
          <video
            ref={videoRef}
            src={safeUrl}
            muted
            loop
            playsInline
            preload="auto"
            aria-hidden="true"
            tabIndex={-1}
            onLoadedMetadata={handleVideoLoadedMetadata}
            onLoadedData={handleVideoLoadedData}
            onSeeked={handleVideoSeeked}
            onPlay={handleVideoPlay}
            onPause={handleVideoPause}
            onError={handleMediaError}
            className="pointer-events-none absolute h-px w-px overflow-hidden opacity-0"
          />
        )}
      </div>

      {video && (
        <div className="flex items-center gap-2.5 rounded-lg border border-slate-700/80 bg-slate-900/90 px-2.5 py-1.5">
          <button
            type="button"
            disabled={!canInteract}
            aria-pressed={isPlaying}
            aria-label={isPlaying ? labels.pause : labels.play}
            onClick={handleTogglePlayPause}
            className="inline-flex min-w-[72px] items-center justify-center gap-1 rounded-md border border-slate-700 bg-slate-800 px-2.5 py-1 text-xs font-medium text-slate-100 transition-colors hover:bg-slate-700 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-cyan-400 disabled:cursor-not-allowed disabled:opacity-45"
          >
            <span>{isPlaying ? labels.pause : labels.play}</span>
          </button>

          <input
            type="range"
            min={0}
            max={duration > 0 ? duration : 0}
            step={0.05}
            value={duration > 0 ? Math.min(currentTime, duration) : 0}
            disabled={!canInteract || duration <= 0}
            aria-label={labels.seek}
            aria-valuetext={`${formatTime(currentTime)} / ${formatTime(duration)}`}
            onChange={handleSeekChange}
            className="h-1.5 flex-1 cursor-pointer accent-cyan-400 disabled:cursor-not-allowed disabled:opacity-45"
          />

          <span className="shrink-0 font-mono text-[11px] tabular-nums text-slate-300">
            {formatTime(currentTime)} / {formatTime(duration)}
          </span>

          <span className="hidden shrink-0 text-[11px] text-slate-400 sm:inline">
            {labels.mutedLoop}
          </span>
        </div>
      )}

      <div aria-live="polite" className="sr-only">
        {lastSampled ? labels.sampledAnnouncement(lastSampled.hex) : ''}
      </div>
    </div>
  );
}
