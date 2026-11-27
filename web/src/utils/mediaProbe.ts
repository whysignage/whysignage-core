import type { TransitionDirection, TransitionType } from '../types';

export interface LocalMediaProbeResult {
  durationMs: number | null;
  hasAudio: boolean;
}

export const TRANSITION_OPTIONS: Array<{
  value: TransitionType;
  label: string;
  directional?: boolean;
}> = [
  { value: 'fade', label: 'Fade (Dissolvenza)' },
  { value: 'fade_black', label: 'Fade tramite Nero' },
  { value: 'slide', label: 'Slide (Scorrimento)', directional: true },
  { value: 'cover', label: 'Cover (Copertura)', directional: true },
  { value: 'wipe', label: 'Wipe (Tendina)', directional: true },
  { value: 'zoom', label: 'Zoom' },
  { value: 'flip', label: 'Flip 3D', directional: true },
  { value: 'cube', label: 'Cubo 3D', directional: true },
  { value: 'iris', label: 'Iride (Cerchio)' },
  { value: 'blur', label: 'Dissolvenza Sfocata (Blur)' },
  { value: 'none', label: 'None (Taglio Netto)' },
];

export const DIRECTION_OPTIONS: Array<{ value: TransitionDirection; label: string }> = [
  { value: 'left', label: 'Da Destra a Sinistra (←)' },
  { value: 'right', label: 'Da Sinistra a Destra (→)' },
  { value: 'up', label: 'Dal Basso verso l’Alto (↑)' },
  { value: 'down', label: 'Dall’Alto verso il Basso (↓)' },
];

export function isDirectionalTransition(tr?: string): boolean {
  return tr === 'slide' || tr === 'cover' || tr === 'wipe' || tr === 'flip' || tr === 'cube';
}

export function transitionLabel(tr?: string): string {
  return TRANSITION_OPTIONS.find((o) => o.value === tr)?.label || 'Fade (Dissolvenza)';
}

export function formatDuration(ms: number): string {
  if (!Number.isFinite(ms) || ms <= 0) return '0s';
  const totalSec = Math.round(ms / 100) / 10;
  if (totalSec < 60) {
    return Number.isInteger(totalSec) ? `${totalSec}s` : `${totalSec.toFixed(1)}s`;
  }
  const mins = Math.floor(totalSec / 60);
  const remSec = Math.round((totalSec - mins * 60) * 10) / 10;
  return `${mins}m ${remSec}s`;
}

/**
 * Probes exact video/audio duration and audio track presence in the browser via HTMLMediaElement.
 * Safe in headless/jsdom tests: resolves quickly with nulls if APIs are unavailable.
 */
export async function probeLocalMedia(file: File): Promise<LocalMediaProbeResult> {
  const isVideo = file.type.startsWith('video/') || /\.(mp4|webm|mkv|mov)$/i.test(file.name);
  const isAudio = file.type.startsWith('audio/') || /\.(mp3|wav|ogg|m4a|aac)$/i.test(file.name);
  if (!isVideo && !isAudio) {
    return { durationMs: null, hasAudio: false };
  }
  if (typeof URL === 'undefined' || typeof URL.createObjectURL !== 'function' || typeof document === 'undefined') {
    return { durationMs: null, hasAudio: isAudio };
  }

  return new Promise<LocalMediaProbeResult>((resolve) => {
    let settled = false;
    const objUrl = URL.createObjectURL(file);
    const el = document.createElement(isVideo ? 'video' : 'audio') as HTMLVideoElement & {
      mozHasAudio?: boolean;
      webkitAudioDecodedByteCount?: number;
      audioTracks?: { length: number };
    };
    el.preload = 'metadata';

    const finish = (res: LocalMediaProbeResult) => {
      if (settled) return;
      settled = true;
      window.clearTimeout(timer);
      el.removeAttribute('src');
      URL.revokeObjectURL(objUrl);
      resolve(res);
    };

    const timer = window.setTimeout(() => {
      finish({ durationMs: null, hasAudio: isAudio });
    }, 3000);

    el.onloadedmetadata = () => {
      const dur = Number.isFinite(el.duration) && el.duration > 0
        ? Math.round(el.duration * 1000)
        : null;
      const detectedAudio = isAudio
        ? true
        : Boolean(
            el.mozHasAudio ||
              (el.audioTracks && el.audioTracks.length > 0) ||
              (typeof el.webkitAudioDecodedByteCount === 'number' && el.webkitAudioDecodedByteCount > 0)
          );
      finish({ durationMs: dur, hasAudio: detectedAudio });
    };

    el.onerror = () => {
      finish({ durationMs: null, hasAudio: isAudio });
    };

    el.src = objUrl;
  });
}

function clamp(v: number, min: number, max: number): number {
  return Math.max(min, Math.min(max, v));
}

function smoothstep(edge0: number, edge1: number, x: number): number {
  const t = clamp((x - edge0) / (edge1 - edge0), 0, 1);
  return t * t * (3 - 2 * t);
}

/**
 * Applies the exact same YCbCr/RGB greenscreen algorithm used by the Flutter GPU shader
 * to an HTML5 2D canvas ImageData buffer for real-time preview.
 */
export function applyChromaKeyToImageData(
  data: Uint8ClampedArray,
  hexColor: string,
  tolerance: number,
  softness: number
): void {
  let clean = hexColor.trim().replace(/^#/, '');
  if (clean.length === 3) {
    clean = clean
      .split('')
      .map((c) => c + c)
      .join('');
  }
  const parsed = parseInt(clean, 16);
  const kr = Number.isFinite(parsed) ? ((parsed >> 16) & 255) / 255 : 0;
  const kg = Number.isFinite(parsed) ? ((parsed >> 8) & 255) / 255 : 1;
  const kb = Number.isFinite(parsed) ? (parsed & 255) / 255 : 0;

  const keyCb = -0.1146 * kr - 0.3854 * kg + 0.5 * kb;
  const keyCr = 0.5 * kr - 0.4542 * kg - 0.0458 * kb;
  const keySat = Math.hypot(keyCb, keyCr);
  const satWeight = smoothstep(0.02, 0.12, keySat);
  const tol = clamp(tolerance, 0, 1);
  const soft = Math.max(0.001, clamp(softness, 0, 0.5));

  for (let i = 0; i < data.length; i += 4) {
    const a = data[i + 3];
    if (a === 0) continue;
    const r = data[i] / 255;
    const g = data[i + 1] / 255;
    const b = data[i + 2] / 255;

    const pixCb = -0.1146 * r - 0.3854 * g + 0.5 * b;
    const pixCr = 0.5 * r - 0.4542 * g - 0.0458 * b;
    const chromaDist = Math.hypot(pixCb - keyCb, pixCr - keyCr);
    const rgbDist = Math.hypot(r - kr, g - kg, b - kb) / 1.7320508;
    const dist = rgbDist * (1 - satWeight) + chromaDist * 1.45 * satWeight;

    const mask = smoothstep(tol, tol + soft, dist);
    if (mask < 0.98 && satWeight > 0.25) {
      if (kg >= kr && kg >= kb) {
        const avg = ((r + b) * 0.5) * 255;
        if (data[i + 1] > avg) {
          data[i + 1] = Math.round(data[i + 1] + (avg - data[i + 1]) * (1 - mask) * 0.65);
        }
      } else if (kb >= kr && kb >= kg) {
        const avg = ((r + g) * 0.5) * 255;
        if (data[i + 2] > avg) {
          data[i + 2] = Math.round(data[i + 2] + (avg - data[i + 2]) * (1 - mask) * 0.65);
        }
      }
    }
    data[i + 3] = Math.round(a * mask);
  }
}
