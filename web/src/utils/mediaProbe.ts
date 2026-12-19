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

export const SUPPORTED_MEDIA_ACCEPT =
  '.png,.jpg,.jpeg,.gif,.webp,.avif,.bmp,.svg,.mp4,.m4v,.mov,.webm,.mkv,.mp3,.wav,.ogg,.opus,.flac,.aac,.m4a,.pdf,.pptx,.ppt,.odp,.docx,.doc,.xlsx';

const ALLOWED_MEDIA_EXTENSIONS = new Set(SUPPORTED_MEDIA_ACCEPT.split(','));

function getLowerExtension(filename: string): string {
  const clean = filename.trim();
  const dot = clean.lastIndexOf('.');
  if (dot <= 0 || dot === clean.length - 1) return '';
  return clean.slice(dot).toLowerCase();
}

async function readBlobSliceBytes(blob: Blob): Promise<Uint8Array> {
  if (typeof blob.arrayBuffer === 'function') {
    return new Uint8Array(await blob.arrayBuffer());
  }
  return new Promise<Uint8Array>((resolve, reject) => {
    const reader = new FileReader();
    reader.onload = () => {
      if (reader.result instanceof ArrayBuffer) {
        resolve(new Uint8Array(reader.result));
      } else {
        resolve(new Uint8Array());
      }
    };
    reader.onerror = () => reject(new Error('Impossibile leggere l’intestazione del file'));
    reader.readAsArrayBuffer(blob);
  });
}

function bytesEq(buf: Uint8Array, offset: number, expected: number[]): boolean {
  if (buf.length < offset + expected.length) return false;
  for (let i = 0; i < expected.length; i++) {
    if (buf[offset + i] !== expected[i]) return false;
  }
  return true;
}

function asciiAt(buf: Uint8Array, offset: number, length: number): string {
  if (buf.length < offset + length) return '';
  let out = '';
  for (let i = 0; i < length; i++) {
    out += String.fromCharCode(buf[offset + i]);
  }
  return out;
}

function isPrintable4CC(buf: Uint8Array, offset: number): boolean {
  if (buf.length < offset + 4) return false;
  for (let i = 0; i < 4; i++) {
    const c = buf[offset + i];
    if (c < 0x20 || c > 0x7e) return false;
  }
  return true;
}

function readUint32BE(buf: Uint8Array, offset: number): number {
  return (
    ((buf[offset] << 24) >>> 0) +
    ((buf[offset + 1] << 16) >>> 0) +
    ((buf[offset + 2] << 8) >>> 0) +
    buf[offset + 3]
  );
}

function extractFTYP(buf: Uint8Array, fileSize: number): { major: string; compat: string[] } | null {
  if (buf.length < 16) return null;
  const boxType = asciiAt(buf, 4, 4);
  if (boxType !== 'ftyp' && boxType !== 'styp') return null;
  const boxSize = readUint32BE(buf, 0);
  if (boxSize < 16 || boxSize > 4096 || boxSize > fileSize) return null;
  if (!isPrintable4CC(buf, 8)) return null;
  const major = asciiAt(buf, 8, 4);
  const compat: string[] = [];
  const end = Math.min(boxSize, buf.length);
  for (let off = 16; off + 4 <= end; off += 4) {
    if (isPrintable4CC(buf, off)) {
      compat.push(asciiAt(buf, off, 4));
    }
  }
  return { major, compat };
}

function matchID3v2(buf: Uint8Array): boolean {
  return (
    buf.length >= 10 &&
    asciiAt(buf, 0, 3) === 'ID3' &&
    buf[3] < 0xff &&
    buf[4] < 0xff &&
    ((buf[6] | buf[7] | buf[8] | buf[9]) & 0x80) === 0
  );
}

function matchISOBMFFVideo(buf: Uint8Array, fileSize: number): boolean {
  if (buf.length < 16) return false;
  const boxSize = readUint32BE(buf, 0);
  const boxType = asciiAt(buf, 4, 4);
  if (boxType === 'ftyp' || boxType === 'styp') {
    const ftyp = extractFTYP(buf, fileSize);
    if (!ftyp) return false;
    const nonVideoMajors = new Set(['avif', 'avis', 'heic', 'heix', 'mif1', 'msf1', 'M4A ', 'M4B ']);
    if (nonVideoMajors.has(ftyp.major)) {
      return ftyp.compat.some((b) => b === 'mp41' || b === 'mp42' || b === 'isom' || b === 'qt  ');
    }
    return true;
  }
  if (boxType === 'moov') {
    if (boxSize < 16 || boxSize > fileSize) return false;
    const childSize = readUint32BE(buf, 8);
    const childType = asciiAt(buf, 12, 4);
    return childSize >= 8 && ['mvhd', 'trak', 'udta', 'meta', 'mvex', 'cmov', 'iods'].includes(childType);
  }
  if (boxType === 'wide' || boxType === 'free' || boxType === 'skip') {
    if (boxSize < 8 || boxSize + 8 > buf.length) return false;
    return ['ftyp', 'moov', 'mdat', 'wide', 'free', 'skip'].includes(asciiAt(buf, boxSize + 4, 4));
  }
  if (boxType === 'mdat') {
    return boxSize === 1 || (boxSize >= 16 && boxSize === fileSize);
  }
  return false;
}

function validateSafeSVGText(text: string): void {
  const clean = text.replace(/^\uFEFF/, '');
  const lower = clean.toLowerCase();
  if (lower.includes('<!doctype') || lower.includes('<!entity')) {
    throw new Error('File SVG rifiutato: dichiarazioni DOCTYPE/ENTITY non consentite.');
  }
  const strippedLead = clean
    .replace(/^\s*(?:<\?xml[\s\S]*?\?>\s*)?(?:<!--[\s\S]*?-->\s*)*/i, '');
  if (!/^<svg[\s>/]/i.test(strippedLead)) {
    throw new Error('Contenuto del file non valido: il file .svg non inizia con un elemento <svg>.');
  }
  if (/<\s*(?:script|foreignobject|iframe|object|embed|applet|meta|base)\b/i.test(clean)) {
    throw new Error('File SVG rifiutato: rilevato codice o elemento attivo non sicuro.');
  }
  if (/\s+on[a-z]+\s*=/i.test(clean)) {
    throw new Error('File SVG rifiutato: rilevato event handler attivo non sicuro.');
  }
  const compact = lower.replace(/[\x00-\x20]+/g, '');
  if (compact.includes('javascript:') || compact.includes('vbscript:') || compact.includes('data:text/html')) {
    throw new Error('File SVG rifiutato: rilevato URI attivo non sicuro.');
  }
}

/**
 * Fast client-side check of extension and magic bytes (file signature) before uploading.
 * The Go server enforces the authoritative validation on every upload.
 */
export async function validateLocalMediaFile(file: File): Promise<void> {
  const ext = getLowerExtension(file.name);
  if (!ext || !ALLOWED_MEDIA_EXTENSIONS.has(ext)) {
    throw new Error(
      `Formato non supportato per "${file.name}": estensione ${ext || '(assente)'} non consentita.`
    );
  }
  if (file.size <= 0) {
    throw new Error(`Il file "${file.name}" è vuoto.`);
  }

  if (ext === '.svg') {
    const bytes = await readBlobSliceBytes(file.slice(0, Math.min(file.size, 16 * 1024 * 1024)));
    const text = new TextDecoder('utf-8', { fatal: false }).decode(bytes);
    validateSafeSVGText(text);
    return;
  }

  const head = await readBlobSliceBytes(file.slice(0, 4096));
  let matched = false;
  switch (ext) {
    case '.png':
      matched = bytesEq(head, 0, [0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a]);
      break;
    case '.jpg':
    case '.jpeg':
      matched = head.length >= 4 && bytesEq(head, 0, [0xff, 0xd8, 0xff]);
      break;
    case '.gif':
      matched = head.length >= 10 && (asciiAt(head, 0, 6) === 'GIF87a' || asciiAt(head, 0, 6) === 'GIF89a');
      break;
    case '.webp':
      matched = head.length >= 12 && asciiAt(head, 0, 4) === 'RIFF' && asciiAt(head, 8, 4) === 'WEBP';
      break;
    case '.bmp':
      matched = head.length >= 14 && asciiAt(head, 0, 2) === 'BM' && bytesEq(head, 6, [0, 0, 0, 0]);
      break;
    case '.avif': {
      const ftyp = extractFTYP(head, file.size);
      matched = Boolean(
        ftyp &&
          (ftyp.major === 'avif' ||
            ftyp.major === 'avis' ||
            ftyp.compat.includes('avif') ||
            ftyp.compat.includes('avis'))
      );
      break;
    }
    case '.mp4':
    case '.m4v':
    case '.mov':
      matched = matchISOBMFFVideo(head, file.size);
      break;
    case '.webm': {
      const prefix = asciiAt(head, 0, Math.min(head.length, 128));
      matched =
        bytesEq(head, 0, [0x1a, 0x45, 0xdf, 0xa3]) &&
        !(prefix.includes('matroska') && !prefix.includes('webm'));
      break;
    }
    case '.mkv':
      matched = bytesEq(head, 0, [0x1a, 0x45, 0xdf, 0xa3]);
      break;
    case '.wav':
      matched = head.length >= 12 && asciiAt(head, 0, 4) === 'RIFF' && asciiAt(head, 8, 4) === 'WAVE';
      break;
    case '.mp3':
      matched =
        matchID3v2(head) ||
        (head.length >= 4 &&
          head[0] === 0xff &&
          (head[1] & 0xe0) === 0xe0 &&
          ((head[1] >> 3) & 0x03) !== 0x01 &&
          ((head[1] >> 1) & 0x03) !== 0x00 &&
          ((head[2] >> 4) & 0x0f) !== 0x00 &&
          ((head[2] >> 4) & 0x0f) !== 0x0f &&
          ((head[2] >> 2) & 0x03) !== 0x03);
      break;
    case '.aac':
      matched =
        (head.length >= 4 && head[0] === 0xff && (head[1] & 0xf6) === 0xf0) ||
        asciiAt(head, 0, 4) === 'ADIF' ||
        matchID3v2(head);
      break;
    case '.ogg':
      matched = head.length >= 14 && asciiAt(head, 0, 4) === 'OggS' && head[4] === 0x00;
      break;
    case '.opus':
      matched =
        head.length >= 14 &&
        asciiAt(head, 0, 4) === 'OggS' &&
        head[4] === 0x00 &&
        (head.length < 36 || asciiAt(head, 0, Math.min(head.length, 128)).includes('OpusHead'));
      break;
    case '.flac':
      matched = asciiAt(head, 0, 4) === 'fLaC' || matchID3v2(head);
      break;
    case '.m4a': {
      const ftyp = extractFTYP(head, file.size);
      matched = Boolean(ftyp && !['avif', 'avis', 'heic', 'heix'].includes(ftyp.major));
      break;
    }
    case '.pdf':
      matched = asciiAt(head, 0, 5) === '%PDF-';
      break;
    case '.pptx':
    case '.docx':
    case '.xlsx':
    case '.odp':
      matched = bytesEq(head, 0, [0x50, 0x4b, 0x03, 0x04]);
      break;
    case '.ppt':
    case '.doc':
      matched = bytesEq(head, 0, [0xd0, 0xcf, 0x11, 0xe0, 0xa1, 0xb1, 0x1a, 0xe1]);
      break;
  }

  if (!matched) {
    throw new Error(
      `Contenuto non valido per "${file.name}": l’intestazione binaria (magic bytes) non corrisponde all’estensione ${ext}.`
    );
  }
}

export async function validateLocalZipFile(file: File): Promise<void> {
  const ext = getLowerExtension(file.name);
  if (ext !== '.zip') {
    throw new Error(`Formato non supportato per "${file.name}": è richiesto un archivio .zip.`);
  }
  const head = await readBlobSliceBytes(file.slice(0, 8));
  if (!bytesEq(head, 0, [0x50, 0x4b, 0x03, 0x04])) {
    throw new Error(
      `Archivio ZIP non valido per "${file.name}": intestazione binaria (magic bytes PK) mancante.`
    );
  }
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
