import { type CSSProperties, useEffect, useRef, useState } from 'react';
import { getMediaContentUrl, getMediaThumbnailUrl } from '../api';

export interface TimelineFramesProps { mediaId: string; kind: 'image' | 'video' | 'document'; active: boolean; clipMs: number; }

const MIN_WIDTH = 130, DEBOUNCE_MS = 120, TIMEOUT_MS = 6000, HEIGHT = 40;
const RATIOS = [0.1, 0.5, 0.9] as const;
const ROOT_STYLE: CSSProperties = { position: 'relative', display: 'block', width: '100%', minWidth: 0, height: HEIGHT, overflow: 'hidden', pointerEvents: 'none', userSelect: 'none' };
const STRIP_STYLE: CSSProperties = { position: 'absolute', inset: 0, display: 'flex', pointerEvents: 'none' };
const IMG_STYLE: CSSProperties = { flex: '1 1 0%', minWidth: 0, width: 0, height: '100%', objectFit: 'cover', display: 'block', pointerEvents: 'none' };

function sameOriginUrl(raw: string): string | null {
  const url = raw.trim();
  if (!url || url.startsWith('//') || url.startsWith('\\')) return null;
  if (!/^[a-zA-Z][a-zA-Z\d+.-]*:/.test(url)) return url;
  try {
    const { origin } = window.location;
    const parsed = new URL(url);
    return origin && origin !== 'null' && parsed.origin === origin && /^https?:$/.test(parsed.protocol) ? parsed.href : null;
  } catch { return null; }
}

function waitEvent(video: HTMLVideoElement, event: 'loadedmetadata' | 'seeked', signal: AbortSignal): Promise<void> {
  return new Promise((resolve, reject) => {
    if (signal.aborted) { reject(new Error('aborted')); return; }
    const onOk = () => { off(); resolve(); };
    const onErr = () => { off(); reject(new Error('aborted')); };
    const off = () => { video.removeEventListener(event, onOk); video.removeEventListener('error', onErr); signal.removeEventListener('abort', onErr); };
    video.addEventListener(event, onOk, { once: true });
    video.addEventListener('error', onErr, { once: true });
    signal.addEventListener('abort', onErr, { once: true });
  });
}

function canvasToBlob(canvas: HTMLCanvasElement, signal: AbortSignal): Promise<Blob> {
  return new Promise((resolve, reject) => {
    if (signal.aborted || typeof canvas.toBlob !== 'function') { reject(new Error('unsupported')); return; }
    const onAbort = () => reject(new Error('aborted'));
    signal.addEventListener('abort', onAbort, { once: true });
    canvas.toBlob((b) => { signal.removeEventListener('abort', onAbort); if (signal.aborted || !b) reject(new Error('blob')); else resolve(b); }, 'image/jpeg', 0.72);
  });
}

export function TimelineFrames({ mediaId, kind, active, clipMs }: TimelineFramesProps) {
  const ref = useRef<HTMLSpanElement>(null);
  const [isWide, setIsWide] = useState(false);
  const [isVisible, setIsVisible] = useState(false);
  const [failedPoster, setFailedPoster] = useState<string | null>(null);
  const [frames, setFrames] = useState<{ key: string; urls: string[] }>({ key: '', urls: [] });

  const posterUrl = mediaId ? sameOriginUrl(kind === 'image' ? getMediaContentUrl(mediaId) : getMediaThumbnailUrl(mediaId)) : null;
  const videoUrl = kind === 'video' && mediaId ? sameOriginUrl(getMediaContentUrl(mediaId)) : null;
  const shouldExtract = kind === 'video' && active && isVisible && isWide && Boolean(videoUrl);
  const runKey = `${mediaId}:${clipMs}`;

  useEffect(() => {
    const el = ref.current;
    if (kind !== 'video' || !active || !el || typeof ResizeObserver === 'undefined' || typeof IntersectionObserver === 'undefined') {
      setIsWide(false); setIsVisible(false); return;
    }
    let timer: ReturnType<typeof setTimeout> | undefined;
    const ro = new ResizeObserver((entries) => {
      const width = entries[entries.length - 1]?.contentRect.width ?? 0;
      if (timer !== undefined) clearTimeout(timer);
      timer = setTimeout(() => setIsWide(width >= MIN_WIDTH), DEBOUNCE_MS);
    });
    const io = new IntersectionObserver((entries) => setIsVisible(Boolean(entries[entries.length - 1]?.isIntersecting)));
    ro.observe(el); io.observe(el);
    return () => {
      if (timer !== undefined) clearTimeout(timer);
      ro.disconnect(); io.disconnect(); setIsWide(false); setIsVisible(false);
    };
  }, [kind, active]);

  useEffect(() => {
    if (!shouldExtract || !videoUrl || typeof URL.createObjectURL !== 'function' || typeof URL.revokeObjectURL !== 'function') {
      setFrames((prev) => (prev.urls.length ? { key: '', urls: [] } : prev));
      return;
    }
    const canvas = document.createElement('canvas');
    const ctx = canvas.getContext('2d');
    if (!ctx) return;
    const ctrl = new AbortController(), { signal } = ctrl;
    const video = document.createElement('video');
    Object.assign(video, { muted: true, defaultMuted: true, autoplay: false, playsInline: true, preload: 'metadata' });
    const urls: string[] = [];
    let released = false;
    const release = () => { if (released) return; released = true; try { video.pause(); } catch {} video.removeAttribute('src'); try { video.load(); } catch {} };
    const revoke = () => { urls.splice(0).forEach((u) => URL.revokeObjectURL(u)); };
    const timeoutId = setTimeout(() => { ctrl.abort(); release(); revoke(); }, TIMEOUT_MS);
    (async () => {
      try {
        const meta = waitEvent(video, 'loadedmetadata', signal);
        video.src = videoUrl;
        await meta;
        const durMs = Number.isFinite(video.duration) && video.duration > 0 ? video.duration * 1000 : 0;
        const effMs = Number.isFinite(clipMs) && clipMs > 0 && durMs > 0 ? Math.min(clipMs, durMs) : 0;
        if (effMs <= 0) throw new Error('duration');
        for (const ratio of RATIOS) {
          if (signal.aborted) break;
          const seeked = waitEvent(video, 'seeked', signal);
          video.currentTime = (effMs * ratio) / 1000;
          await seeked;
          if (signal.aborted || !(video.videoWidth > 0 && video.videoHeight > 0)) throw new Error('frame');
          canvas.width = Math.max(1, Math.min(240, Math.round((video.videoWidth / video.videoHeight) * HEIGHT)));
          canvas.height = HEIGHT;
          ctx.drawImage(video, 0, 0, canvas.width, HEIGHT);
          const blob = await canvasToBlob(canvas, signal);
          if (signal.aborted) break;
          urls.push(URL.createObjectURL(blob));
        }
        if (!signal.aborted && urls.length === RATIOS.length) setFrames({ key: runKey, urls: [...urls] });
        else revoke();
      } catch { revoke(); }
      finally { clearTimeout(timeoutId); release(); }
    })();
    return () => { clearTimeout(timeoutId); ctrl.abort(); release(); revoke(); };
  }, [shouldExtract, videoUrl, clipMs, runKey]);

  const showFrames = shouldExtract && frames.key === runKey && frames.urls.length === RATIOS.length;
  return (
    <span ref={ref} aria-hidden="true" style={ROOT_STYLE}>
      <span style={STRIP_STYLE}>
        {showFrames ? frames.urls.map((src, i) => (
          <img key={`${runKey}:${i}`} src={src} alt="" aria-hidden="true" draggable={false} style={IMG_STYLE} />
        )) : posterUrl && failedPoster !== posterUrl ? (
          <img src={posterUrl} alt="" aria-hidden="true" loading="lazy" decoding="async" draggable={false} onError={() => setFailedPoster(posterUrl)} style={IMG_STYLE} />
        ) : null}
      </span>
    </span>
  );
}
