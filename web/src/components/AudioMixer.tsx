import {getStoredToken} from '../api';
import {
  useEffect,
  useId,
  useMemo,
  useRef,
  useState,
  type ChangeEvent,
} from 'react';
import { renderMix, type Settings, type Track } from './mixEngine';

export type AudioSource = {
  id: string;
  name: string;
  url: string;
};

export type AudioMixerProps = {
  easy: boolean;
  it: boolean;
  sources: AudioSource[];
  save: (file: File, ms: number) => Promise<void>;
};

const MAX_TRACKS = 6;
const MAX_FILE_BYTES = 12 * 1024 * 1024;
const MAX_CLIP_DURATION = 180;
const MAX_TOTAL_DURATION = 300;
const MAX_OUTPUT_DURATION = 180;
const SAMPLE_RATE = 24000;
const EASY_FADE_SEC = 0.5;
const METADATA_TIMEOUT_MS = 10000;

const DEFAULT_SETTINGS: Settings = {
  duck: true,
  level: 0.25,
  attack: 0.15,
  release: 0.4,
};

type MixerErrorCode =
  | 'MAX_TRACKS'
  | 'CROSS_ORIGIN'
  | 'FILE_TOO_LARGE'
  | 'EMPTY_FILE'
  | 'INVALID_AUDIO'
  | 'CLIP_TOO_LONG'
  | 'TOTAL_TOO_LONG'
  | 'OUTPUT_TOO_LONG'
  | 'DECODE_FAILED'
  | 'FETCH_FAILED'
  | 'RENDER_FAILED'
  | 'SAVE_FAILED';

class MixerError extends Error {
  readonly code: MixerErrorCode;
  constructor(code: MixerErrorCode) {
    super(code);
    this.code = code;
  }
}

type RenderedMix = {
  blob: Blob;
  url: string;
  ms: number;
};

type AudioContextCtor = new (contextOptions?: AudioContextOptions) => AudioContext;

const COPY = {
  en: {
    summary: 'Audio mixer',
    badge: 'Offline WAV 24 kHz',
    easyMode: 'Easy',
    proMode: 'Pro',
    libraryLabel: 'Library audio',
    libraryEmpty: 'No library audio available',
    addLibrary: 'Add',
    localLabel: 'Local audio file',
    limitsHint: 'Max 6 tracks · 12 MB/clip · 180s/clip · 300s total',
    loading: 'Loading audio…',
    timeline: 'Timeline',
    emptyTracks: 'Add up to 6 audio clips to build an offline WAV mix.',
    tracksCount: 'Tracks',
    totalAudio: 'Total',
    mixLength: 'Mix end',
    role: 'Role',
    roles: {
      music: 'Music',
      announcement: 'Announcement',
      normal: 'Normal',
    },
    start: 'Start (s)',
    volume: 'Volume',
    easyFades: 'Fades (0.5s)',
    fadeIn: 'Fade in (s)',
    fadeOut: 'Fade out (s)',
    mute: 'Mute',
    remove: 'Remove',
    duckToggle: 'Automatic music ducking',
    duckLevel: 'Duck level',
    attack: 'Attack (s)',
    release: 'Release (s)',
    fileName: 'Output name',
    render: 'Render WAV mix',
    rendering: 'Rendering…',
    previewLabel: 'Audio mix preview',
    download: 'Download WAV',
    save: 'Save to library',
    saving: 'Saving…',
    saved: 'Mix saved to library.',
    errors: {
      MAX_TRACKS: 'Maximum of 6 tracks reached.',
      CROSS_ORIGIN: 'Only same-origin library audio is allowed.',
      FILE_TOO_LARGE: 'File exceeds the 12 MB limit.',
      EMPTY_FILE: 'Audio file is empty.',
      INVALID_AUDIO: 'Invalid or unsupported audio file.',
      CLIP_TOO_LONG: 'Clip duration exceeds the 180-second limit.',
      TOTAL_TOO_LONG: 'Total audio duration exceeds the 300-second limit.',
      OUTPUT_TOO_LONG: 'Mix end exceeds the 180-second limit.',
      DECODE_FAILED: 'Unable to decode audio file.',
      FETCH_FAILED: 'Unable to load audio from library.',
      RENDER_FAILED: 'Unable to render audio mix.',
      SAVE_FAILED: 'Unable to save mix to library.',
    } satisfies Record<MixerErrorCode, string>,
  },
  it: {
    summary: 'Mixer audio',
    badge: 'WAV offline 24 kHz',
    easyMode: 'Facile',
    proMode: 'Pro',
    libraryLabel: 'Audio da libreria',
    libraryEmpty: 'Nessun audio disponibile in libreria',
    addLibrary: 'Aggiungi',
    localLabel: 'File audio locale',
    limitsHint: 'Max 6 tracce · 12 MB/clip · 180s/clip · 300s totali',
    loading: 'Caricamento audio…',
    timeline: 'Timeline',
    emptyTracks: 'Aggiungi fino a 6 clip audio per creare un mix WAV offline.',
    tracksCount: 'Tracce',
    totalAudio: 'Totale',
    mixLength: 'Fine mix',
    role: 'Ruolo',
    roles: {
      music: 'Musica',
      announcement: 'Annuncio',
      normal: 'Normale',
    },
    start: 'Inizio (s)',
    volume: 'Volume',
    easyFades: 'Dissolvenze (0,5s)',
    fadeIn: 'Fade in (s)',
    fadeOut: 'Fade out (s)',
    mute: 'Muto',
    remove: 'Rimuovi',
    duckToggle: 'Attenuazione automatica musica',
    duckLevel: 'Livello duck',
    attack: 'Attacco (s)',
    release: 'Rilascio (s)',
    fileName: 'Nome file',
    render: 'Crea mix WAV',
    rendering: 'Rendering…',
    previewLabel: 'Anteprima mix audio',
    download: 'Scarica WAV',
    save: 'Salva in libreria',
    saving: 'Salvataggio…',
    saved: 'Mix salvato in libreria.',
    errors: {
      MAX_TRACKS: 'Limite massimo di 6 tracce raggiunto.',
      CROSS_ORIGIN: 'Sono consentiti solo audio dalla stessa origine.',
      FILE_TOO_LARGE: 'Il file supera il limite di 12 MB.',
      EMPTY_FILE: 'Il file audio è vuoto.',
      INVALID_AUDIO: 'File audio non valido o non supportato.',
      CLIP_TOO_LONG: 'La durata della clip supera il limite di 180 secondi.',
      TOTAL_TOO_LONG: 'La durata totale supera il limite di 300 secondi.',
      OUTPUT_TOO_LONG: 'La fine del mix supera il limite di 180 secondi.',
      DECODE_FAILED: 'Impossibile decodificare il file audio.',
      FETCH_FAILED: 'Impossibile caricare audio dalla libreria.',
      RENDER_FAILED: 'Errore durante la creazione del mix.',
      SAVE_FAILED: 'Impossibile salvare il mix in libreria.',
    } satisfies Record<MixerErrorCode, string>,
  },
} as const;

function round2(n: number): number {
  return Math.round(n * 100) / 100;
}

function clamp(n: number, min: number, max: number): number {
  if (!Number.isFinite(n)) return min;
  return Math.min(max, Math.max(min, n));
}

function formatSec(sec: number): string {
  return `${round2(Math.max(0, Number.isFinite(sec) ? sec : 0)).toFixed(1)}s`;
}

function sanitizeFilename(raw: string): string {
  const cleaned = raw
    .replace(/[/\\:*?"<>|\x00-\x1f]/g, '')
    .trim()
    .replace(/\s+/g, '-')
    .slice(0, 64);
  const base = cleaned || 'mix';
  return base.toLowerCase().endsWith('.wav') ? base : `${base}.wav`;
}

function isSameOriginHttpUrl(rawUrl: string): string | null {
  try {
    const resolved = new URL(rawUrl, window.location.href);
    if (resolved.protocol !== 'http:' && resolved.protocol !== 'https:') {
      return null;
    }
    if (resolved.origin !== window.location.origin) {
      return null;
    }
    return resolved.href;
  } catch {
    return null;
  }
}

function isAllowedMime(mime: string): boolean {
  const m = mime.split(';')[0].trim().toLowerCase();
  if (!m) return true;
  return (
    m.startsWith('audio/') ||
    m === 'application/ogg' ||
    m === 'application/octet-stream'
  );
}

function hasValidAudioHeader(buffer: ArrayBuffer): boolean {
  if (buffer.byteLength < 12) return false;
  const b = new Uint8Array(buffer, 0, Math.min(16, buffer.byteLength));
  // WAV: RIFF....WAVE
  if (
    b[0] === 0x52 &&
    b[1] === 0x49 &&
    b[2] === 0x46 &&
    b[3] === 0x46 &&
    b[8] === 0x57 &&
    b[9] === 0x41 &&
    b[10] === 0x56 &&
    b[11] === 0x45
  ) {
    return true;
  }
  // OGG / Opus: OggS
  if (b[0] === 0x4f && b[1] === 0x67 && b[2] === 0x67 && b[3] === 0x53) {
    return true;
  }
  // FLAC: fLaC
  if (b[0] === 0x66 && b[1] === 0x4c && b[2] === 0x61 && b[3] === 0x43) {
    return true;
  }
  // MP3 with ID3 tag
  if (b[0] === 0x49 && b[1] === 0x44 && b[2] === 0x33) {
    return true;
  }
  // MP3 / AAC ADTS sync
  if (b[0] === 0xff && (b[1] & 0xe0) === 0xe0) {
    return true;
  }
  // MP4 / M4A: ....ftyp
  if (b[4] === 0x66 && b[5] === 0x74 && b[6] === 0x79 && b[7] === 0x70) {
    return true;
  }
  // WebM / Matroska
  if (b[0] === 0x1a && b[1] === 0x45 && b[2] === 0xdf && b[3] === 0xa3) {
    return true;
  }
  // AIFF / AIFC: FORM....AIF
  if (
    b[0] === 0x46 &&
    b[1] === 0x4f &&
    b[2] === 0x52 &&
    b[3] === 0x4d &&
    b[8] === 0x41 &&
    b[9] === 0x49 &&
    b[10] === 0x46
  ) {
    return true;
  }
  // CAF: caff
  if (b[0] === 0x63 && b[1] === 0x61 && b[2] === 0x66 && b[3] === 0x66) {
    return true;
  }
  return false;
}

function readBlobAsArrayBuffer(blob: Blob): Promise<ArrayBuffer> {
  if (typeof blob.arrayBuffer === 'function') {
    return blob.arrayBuffer();
  }
  return new Promise<ArrayBuffer>((resolve, reject) => {
    const reader = new FileReader();
    reader.onload = () => {
      if (reader.result instanceof ArrayBuffer) {
        resolve(reader.result);
      } else {
        reject(new MixerError('INVALID_AUDIO'));
      }
    };
    reader.onerror = () => reject(new MixerError('INVALID_AUDIO'));
    reader.readAsArrayBuffer(blob);
  });
}

async function fetchBoundedAudio(
  url: string,
  maxBytes: number,
  parentSignal: AbortSignal
): Promise<{ buffer: ArrayBuffer; mime: string }> {
  const controller = new AbortController();
  const onParentAbort = () => controller.abort();
  if (parentSignal.aborted) {
    controller.abort();
  } else {
    parentSignal.addEventListener('abort', onParentAbort, { once: true });
  }

  try {
    const endpoint = new URL(url, location.href);
    const headers = new Headers();
    if (endpoint.origin === location.origin && /^\/api\/v1\/media\/[^/]+\/content$/.test(endpoint.pathname)) {
      const token = getStoredToken();
      if (token) headers.set('Authorization', 'Bearer ' + token);
    }
    const res = await fetch(url, {
      headers,
      credentials: 'same-origin', redirect: 'error', mode: 'same-origin',
      signal: controller.signal,
    });
    if (!res.ok) {
      throw new MixerError('FETCH_FAILED');
    }

    const mime = (res.headers?.get?.('content-type') ?? '')
      .split(';')[0]
      .trim()
      .toLowerCase();
    if (mime && !isAllowedMime(mime)) {
      controller.abort();
      throw new MixerError('INVALID_AUDIO');
    }

    const lenHeader = res.headers?.get?.('content-length');
    if (lenHeader) {
      const declared = Number(lenHeader);
      if (Number.isFinite(declared) && declared > maxBytes) {
        controller.abort();
        throw new MixerError('FILE_TOO_LARGE');
      }
    }

    if (res.body && typeof res.body.getReader === 'function') {
      const reader = res.body.getReader();
      const chunks: Uint8Array[] = [];
      let total = 0;
      try {
        while (true) {
          const { done, value } = await reader.read();
          if (done) break;
          if (!value || value.byteLength === 0) continue;
          total += value.byteLength;
          if (total > maxBytes) {
            await reader.cancel().catch(() => {});
            controller.abort();
            throw new MixerError('FILE_TOO_LARGE');
          }
          chunks.push(value);
        }
      } finally {
        reader.releaseLock();
      }
      if (total === 0) {
        throw new MixerError('EMPTY_FILE');
      }
      const merged = new Uint8Array(total);
      let offset = 0;
      for (const chunk of chunks) {
        merged.set(chunk, offset);
        offset += chunk.byteLength;
      }
      return { buffer: merged.buffer, mime };
    }

    // No unbounded fallback on clients without streaming responses.
    controller.abort();
    throw new MixerError('FETCH_FAILED');
  } catch (err) {
    if (err instanceof MixerError) throw err;
    throw new MixerError('FETCH_FAILED');
  } finally {
    parentSignal.removeEventListener('abort', onParentAbort);
  }
}

function probeAudioDuration(blob: Blob): Promise<number> {
  return new Promise<number>((resolve, reject) => {
    const url = URL.createObjectURL(blob);
    const audio = document.createElement('audio');
    let settled = false;
    let timer: ReturnType<typeof setTimeout> | null = null;

    const cleanup = () => {
      if (timer !== null) {
        clearTimeout(timer);
        timer = null;
      }
      audio.removeEventListener('loadedmetadata', onLoaded);
      audio.removeEventListener('error', onError);
      audio.removeAttribute('src');
      URL.revokeObjectURL(url);
    };

    const finish = (err: MixerError | null, duration?: number) => {
      if (settled) return;
      settled = true;
      cleanup();
      if (err) {
        reject(err);
      } else {
        resolve(duration as number);
      }
    };

    const onLoaded = () => {
      const d = audio.duration;
      if (!Number.isFinite(d) || d <= 0) {
        finish(new MixerError('INVALID_AUDIO'));
        return;
      }
      finish(null, d);
    };

    const onError = () => {
      finish(new MixerError('INVALID_AUDIO'));
    };

    timer = setTimeout(() => {
      finish(new MixerError('INVALID_AUDIO'));
    }, METADATA_TIMEOUT_MS);

    audio.preload = 'metadata';
    audio.addEventListener('loadedmetadata', onLoaded);
    audio.addEventListener('error', onError);
    audio.src = url;
  });
}

function getAudioContextCtor(): AudioContextCtor | null {
  const g = globalThis as typeof globalThis & {
    AudioContext?: AudioContextCtor;
    webkitAudioContext?: AudioContextCtor;
  };
  return g.AudioContext ?? g.webkitAudioContext ?? null;
}

async function decodeAt24k(buffer: ArrayBuffer): Promise<AudioBuffer> {
  const Ctor = getAudioContextCtor();
  if (!Ctor) {
    throw new MixerError('DECODE_FAILED');
  }
  const ctx = new Ctor({ sampleRate: SAMPLE_RATE });
  try {
    const decoded = await ctx.decodeAudioData(buffer.slice(0));
    if (
      !decoded ||
      !Number.isFinite(decoded.duration) ||
      decoded.duration <= 0 ||
      decoded.numberOfChannels < 1 ||
      decoded.numberOfChannels > 2
    ) {
      throw new MixerError('DECODE_FAILED');
    }
    return decoded;
  } catch (err) {
    if (err instanceof MixerError) throw err;
    throw new MixerError('DECODE_FAILED');
  } finally {
    if (typeof ctx.close === 'function') {
      await ctx.close().catch(() => {});
    }
  }
}

function pickDefaultRole(existing: Track[]): Track['role'] {
  if (!existing.some((t) => t.role === 'music')) return 'music';
  if (!existing.some((t) => t.role === 'announcement')) return 'announcement';
  return 'normal';
}

function defaultFadeFor(duration: number): number {
  return round2(Math.min(EASY_FADE_SEC, duration / 2));
}

function roleBarClass(role: Track['role'], mute: boolean): string {
  const mutedStyle = mute ? 'opacity-35 border-dashed' : '';
  if (role === 'music') {
    return `bg-emerald-500/75 border-emerald-300/80 ${mutedStyle}`;
  }
  if (role === 'announcement') {
    return `bg-amber-500/75 border-amber-300/80 ${mutedStyle}`;
  }
  return `bg-sky-500/75 border-sky-300/80 ${mutedStyle}`;
}

export function AudioMixer({ easy, it, sources, save }: AudioMixerProps) {
  const t = it ? COPY.it : COPY.en;
  const uid = useId();

  const [tracks, setTracks] = useState<Track[]>([]);
  const [settings, setSettings] = useState<Settings>(DEFAULT_SETTINGS);
  const [selectedSourceId, setSelectedSourceId] = useState<string>(
    sources[0]?.id ?? ''
  );
  const [outputName, setOutputName] = useState<string>('mix');
  const [busy, setBusy] = useState<boolean>(false);
  const [rendering, setRendering] = useState<boolean>(false);
  const [saving, setSaving] = useState<boolean>(false);
  const [savedOk, setSavedOk] = useState<boolean>(false);
  const [errorCode, setErrorCode] = useState<MixerErrorCode | null>(null);
  const [rendered, setRendered] = useState<RenderedMix | null>(null);

  const tracksRef = useRef<Track[]>([]);
  const renderedUrlRef = useRef<string | null>(null);
  const revisionRef = useRef<number>(0);
  const idSeqRef = useRef<number>(0);
  const abortRef = useRef<AbortController | null>(null);
  const mountedRef = useRef<boolean>(true);

  const effectiveSourceId = useMemo(() => {
    if (sources.some((s) => s.id === selectedSourceId)) {
      return selectedSourceId;
    }
    return sources[0]?.id ?? '';
  }, [sources, selectedSourceId]);

  const totalAudioDuration = useMemo(
    () => tracks.reduce((sum, tr) => sum + tr.buffer.duration, 0),
    [tracks]
  );

  const mixEndDuration = useMemo(
    () =>
      tracks.reduce((max, tr) => Math.max(max, tr.start + tr.buffer.duration), 0),
    [tracks]
  );

  const timelineSpan = useMemo(
    () => Math.max(10, Math.min(MAX_OUTPUT_DURATION, Math.ceil(mixEndDuration / 5) * 5 || 10)),
    [mixEndDuration]
  );

  const invalidateRendered = () => {
    revisionRef.current += 1;
    if (renderedUrlRef.current) {
      URL.revokeObjectURL(renderedUrlRef.current);
      renderedUrlRef.current = null;
    }
    setRendered(null);
    setSavedOk(false);
  };

  useEffect(() => {
    mountedRef.current = true;
    return () => {
      mountedRef.current = false;
      revisionRef.current += 1;
      abortRef.current?.abort();
      abortRef.current = null;
      if (renderedUrlRef.current) {
        URL.revokeObjectURL(renderedUrlRef.current);
        renderedUrlRef.current = null;
      }
      tracksRef.current = [];
    };
  }, []);

  const ingestAudio = async (
    name: string,
    buffer: ArrayBuffer,
    mime: string
  ): Promise<void> => {
    if (tracksRef.current.length >= MAX_TRACKS) {
      throw new MixerError('MAX_TRACKS');
    }
    if (buffer.byteLength === 0) {
      throw new MixerError('EMPTY_FILE');
    }
    if (buffer.byteLength > MAX_FILE_BYTES) {
      throw new MixerError('FILE_TOO_LARGE');
    }
    if (!isAllowedMime(mime) || !hasValidAudioHeader(buffer)) {
      throw new MixerError('INVALID_AUDIO');
    }

    const probeBlob = new Blob([buffer], {
      type: mime && mime.startsWith('audio/') ? mime : 'audio/wav',
    });
    const metaDuration = await probeAudioDuration(probeBlob);
    if (!mountedRef.current) return;

    if (metaDuration > MAX_CLIP_DURATION) {
      throw new MixerError('CLIP_TOO_LONG');
    }
    const totalBefore = tracksRef.current.reduce(
      (sum, tr) => sum + tr.buffer.duration,
      0
    );
    if (totalBefore + metaDuration > MAX_TOTAL_DURATION) {
      throw new MixerError('TOTAL_TOO_LONG');
    }

    const decoded = await decodeAt24k(buffer);
    if (!mountedRef.current) return;

    if (tracksRef.current.length >= MAX_TRACKS) {
      throw new MixerError('MAX_TRACKS');
    }
    if (decoded.duration > MAX_CLIP_DURATION) {
      throw new MixerError('CLIP_TOO_LONG');
    }
    const totalAfter = tracksRef.current.reduce(
      (sum, tr) => sum + tr.buffer.duration,
      0
    );
    if (totalAfter + decoded.duration > MAX_TOTAL_DURATION) {
      throw new MixerError('TOTAL_TOO_LONG');
    }

    const fade = defaultFadeFor(decoded.duration);
    const nextTrack: Track = {
      id: `trk-${++idSeqRef.current}`,
      name: name.trim() || 'audio',
      role: pickDefaultRole(tracksRef.current),
      start: 0,
      gain: 1,
      fadeIn: fade,
      fadeOut: fade,
      mute: false,
      buffer: decoded,
    };

    const next = [...tracksRef.current, nextTrack];
    tracksRef.current = next;
    invalidateRendered();
    setTracks(next);
  };

  const handleAddLibrarySource = async () => {
    if (busy || rendering) return;
    const source = sources.find((s) => s.id === effectiveSourceId);
    if (!source) return;

    setErrorCode(null);
    if (tracksRef.current.length >= MAX_TRACKS) {
      setErrorCode('MAX_TRACKS');
      return;
    }

    const safeUrl = isSameOriginHttpUrl(source.url);
    if (!safeUrl) {
      setErrorCode('CROSS_ORIGIN');
      return;
    }

    const controller = new AbortController();
    abortRef.current = controller;
    setBusy(true);
    try {
      const { buffer, mime } = await fetchBoundedAudio(
        safeUrl,
        MAX_FILE_BYTES,
        controller.signal
      );
      if (!mountedRef.current) return;
      await ingestAudio(source.name, buffer, mime);
    } catch (err) {
      if (mountedRef.current) {
        setErrorCode(err instanceof MixerError ? err.code : 'FETCH_FAILED');
      }
    } finally {
      if (abortRef.current === controller) {
        abortRef.current = null;
      }
      if (mountedRef.current) {
        setBusy(false);
      }
    }
  };

  const handleFileChange = async (e: ChangeEvent<HTMLInputElement>) => {
    const fileList = e.target.files ? Array.from(e.target.files) : [];
    e.target.value = '';
    if (fileList.length === 0 || busy || rendering) return;

    setErrorCode(null);
    setBusy(true);
    try {
      for (const file of fileList) {
        if (!mountedRef.current) break;
        if (tracksRef.current.length >= MAX_TRACKS) {
          throw new MixerError('MAX_TRACKS');
        }
        if (file.size === 0) {
          throw new MixerError('EMPTY_FILE');
        }
        if (file.size > MAX_FILE_BYTES) {
          throw new MixerError('FILE_TOO_LARGE');
        }
        if (file.type && !isAllowedMime(file.type)) {
          throw new MixerError('INVALID_AUDIO');
        }
        const buffer = await readBlobAsArrayBuffer(file);
        if (!mountedRef.current) break;
        await ingestAudio(file.name, buffer, file.type);
      }
    } catch (err) {
      if (mountedRef.current) {
        setErrorCode(err instanceof MixerError ? err.code : 'INVALID_AUDIO');
      }
    } finally {
      if (mountedRef.current) {
        setBusy(false);
      }
    }
  };

  const updateTrack = (id: string, patch: Partial<Track>) => {
    setErrorCode(null);
    const next = tracksRef.current.map((tr) => {
      if (tr.id !== id) return tr;
      const maxStart = Math.max(0, round2(MAX_OUTPUT_DURATION - tr.buffer.duration));
      const nextStart =
        patch.start !== undefined ? round2(clamp(patch.start, 0, maxStart)) : tr.start;
      const nextGain =
        patch.gain !== undefined ? round2(clamp(patch.gain, 0, 1)) : tr.gain;
      const nextFadeIn =
        patch.fadeIn !== undefined
          ? round2(clamp(patch.fadeIn, 0, tr.buffer.duration))
          : tr.fadeIn;
      const nextFadeOut =
        patch.fadeOut !== undefined
          ? round2(clamp(patch.fadeOut, 0, tr.buffer.duration))
          : tr.fadeOut;
      return {
        ...tr,
        ...patch,
        start: nextStart,
        gain: nextGain,
        fadeIn: nextFadeIn,
        fadeOut: nextFadeOut,
      };
    });
    tracksRef.current = next;
    invalidateRendered();
    setTracks(next);
  };

  const removeTrack = (id: string) => {
    setErrorCode(null);
    const next = tracksRef.current.filter((tr) => tr.id !== id);
    tracksRef.current = next;
    invalidateRendered();
    setTracks(next);
  };

  const updateSettings = (patch: Partial<Settings>) => {
    setErrorCode(null);
    invalidateRendered();
    setSettings((prev) => ({
      duck: patch.duck !== undefined ? patch.duck : prev.duck,
      level:
        patch.level !== undefined
          ? round2(clamp(patch.level, 0, 1))
          : prev.level,
      attack:
        patch.attack !== undefined
          ? round2(clamp(patch.attack, 0, 10))
          : prev.attack,
      release:
        patch.release !== undefined
          ? round2(clamp(patch.release, 0, 10))
          : prev.release,
    }));
  };

  const handleRender = async () => {
    const currentTracks = tracksRef.current;
    if (currentTracks.length === 0 || rendering || busy) return;

    setErrorCode(null);
    if (currentTracks.length > MAX_TRACKS) {
      setErrorCode('MAX_TRACKS');
      return;
    }
    const totalDur = currentTracks.reduce((sum, tr) => sum + tr.buffer.duration, 0);
    if (!Number.isFinite(totalDur) || totalDur > MAX_TOTAL_DURATION) {
      setErrorCode('TOTAL_TOO_LONG');
      return;
    }
    const maxEnd = currentTracks.reduce(
      (max, tr) => Math.max(max, tr.start + tr.buffer.duration),
      0
    );
    if (!Number.isFinite(maxEnd) || maxEnd <= 0 || maxEnd > MAX_OUTPUT_DURATION) {
      setErrorCode('OUTPUT_TOO_LONG');
      return;
    }

    invalidateRendered();
    const rev = revisionRef.current;
    setRendering(true);
    try {
      const blob = await renderMix(currentTracks, settings);
      if (!mountedRef.current || revisionRef.current !== rev) {
        return;
      }
      const url = URL.createObjectURL(blob);
      renderedUrlRef.current = url;
      setRendered({
        blob,
        url,
        ms: Math.round(maxEnd * 1000),
      });
    } catch {
      if (mountedRef.current && revisionRef.current === rev) {
        setErrorCode('RENDER_FAILED');
      }
    } finally {
      if (mountedRef.current) {
        setRendering(false);
      }
    }
  };

  const handleSave = async () => {
    if (!rendered || saving) return;
    setErrorCode(null);
    setSavedOk(false);
    setSaving(true);
    try {
      const filename = sanitizeFilename(outputName);
      const file = new File([rendered.blob], filename, { type: 'audio/wav' });
      await save(file, rendered.ms);
      if (mountedRef.current) {
        setSavedOk(true);
      }
    } catch {
      if (mountedRef.current) {
        setErrorCode('SAVE_FAILED');
      }
    } finally {
      if (mountedRef.current) {
        setSaving(false);
      }
    }
  };

  const downloadFilename = sanitizeFilename(outputName);
  const atTrackLimit = tracks.length >= MAX_TRACKS;

  return (
    <details className="rounded-xl border border-slate-700/80 bg-slate-900 text-slate-100 shadow-sm">
      <summary className="flex cursor-pointer list-none items-center justify-between gap-3 px-4 py-3 text-sm font-semibold text-slate-100 select-none hover:bg-slate-800/60 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-emerald-500">
        <span className="flex items-center gap-2">
          <span
            aria-hidden="true"
            className="inline-block h-2 w-2 rounded-full bg-emerald-400"
          />
          <span>{t.summary}</span>
        </span>
        <span className="flex items-center gap-2 text-xs font-medium">
          <span className="rounded bg-slate-800 px-2 py-0.5 text-slate-300">
            {t.badge}
          </span>
          <span className="rounded bg-emerald-500/20 px-2 py-0.5 text-emerald-300">
            {easy ? t.easyMode : t.proMode}
          </span>
        </span>
      </summary>

      <div className="space-y-4 border-t border-slate-800 p-4 text-sm">
        <p className="text-sm">{it ? 'Aggiungi la musica, poi un annuncio. Scegli quando inizia e ascolta il risultato. Il salvataggio crea un file unico. Le tracce si perdono uscendo.' : 'Add music, then an announcement. Set its start time and preview the mix. Saving creates one file. Leaving discards the editable tracks.'}</p>
        <div className="grid grid-cols-1 gap-3 md:grid-cols-2">
          <div className="space-y-1.5">
            <label
              htmlFor={`${uid}-lib`}
              className="block text-xs font-medium text-slate-300"
            >
              {t.libraryLabel}
            </label>
            <div className="flex gap-2">
              <select
                id={`${uid}-lib`}
                value={effectiveSourceId}
                onChange={(e) => setSelectedSourceId(e.target.value)}
                disabled={sources.length === 0 || busy || rendering || atTrackLimit}
                className="min-w-0 flex-1 rounded-lg border border-slate-700 bg-slate-800 px-2.5 py-1.5 text-xs text-slate-100 focus:border-emerald-500 focus:outline-none focus:ring-1 focus:ring-emerald-500 disabled:opacity-50"
              >
                {sources.length === 0 ? (
                  <option value="">{t.libraryEmpty}</option>
                ) : (
                  sources.map((src) => (
                    <option key={src.id} value={src.id}>
                      {src.name}
                    </option>
                  ))
                )}
              </select>
              <button
                type="button"
                onClick={handleAddLibrarySource}
                disabled={
                  !effectiveSourceId || busy || rendering || atTrackLimit
                }
                className="rounded-lg bg-emerald-600 px-3 py-1.5 text-xs font-semibold text-white transition hover:bg-emerald-500 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-emerald-400 disabled:cursor-not-allowed disabled:opacity-50"
              >
                {t.addLibrary}
              </button>
            </div>
          </div>

          <div className="space-y-1.5">
            <label
              htmlFor={`${uid}-file`}
              className="block text-xs font-medium text-slate-300"
            >
              {t.localLabel}
            </label>
            <input
              id={`${uid}-file`}
              type="file"
              accept="audio/*"
              multiple
              disabled={busy || rendering || atTrackLimit}
              onChange={handleFileChange}
              className="block w-full rounded-lg border border-slate-700 bg-slate-800 px-2.5 py-1 text-xs text-slate-200 file:mr-2 file:rounded file:border-0 file:bg-emerald-600 file:px-2.5 file:py-1 file:text-xs file:font-semibold file:text-white hover:file:bg-emerald-500 disabled:opacity-50"
            />
          </div>
        </div>

        <div className="flex flex-wrap items-center justify-between gap-2 text-xs text-slate-400">
          <span>{easy ? (it ? 'Fino a 6 tracce · mix di 3 minuti · 12 MB per file' : 'Up to 6 tracks · 3 minute mix · 12 MB per file') : t.limitsHint}</span>
          <div className="flex flex-wrap gap-3 tabular-nums">
            <span>
              {t.tracksCount}: {tracks.length}/{MAX_TRACKS}
            </span>
            <span>
              {t.totalAudio}: {formatSec(totalAudioDuration)}/{MAX_TOTAL_DURATION}s
            </span>
            <span>
              {t.mixLength}: {formatSec(mixEndDuration)}/{MAX_OUTPUT_DURATION}s
            </span>
          </div>
        </div>

        {busy && (
          <p aria-live="polite" className="text-xs text-emerald-300">
            {t.loading}
          </p>
        )}

        {errorCode && (
          <div
            role="alert"
            className="rounded-lg border border-rose-500/40 bg-rose-950/60 px-3 py-2 text-xs text-rose-200"
          >
            {t.errors[errorCode]}
          </div>
        )}

        {/* Timeline & tracks */}
        {tracks.length === 0 ? (
          <p className="rounded-lg border border-dashed border-slate-700 bg-slate-800/40 px-3 py-5 text-center text-xs text-slate-400">
            {t.emptyTracks}
          </p>
        ) : (
          <div className="space-y-2.5">
            <div className="flex items-center justify-between text-xs text-slate-400">
              <span className="font-medium text-slate-300">{t.timeline}</span>
              <span className="tabular-nums">
                0s — {Math.round(timelineSpan / 2)}s — {timelineSpan}s
              </span>
            </div>

            <ul className="space-y-2.5">
              {tracks.map((tr) => {
                const dur = tr.buffer.duration;
                const maxStart = Math.max(0, round2(MAX_OUTPUT_DURATION - dur));
                const leftPct = clamp((tr.start / timelineSpan) * 100, 0, 100);
                const widthPct = clamp((dur / timelineSpan) * 100, 1, 100 - leftPct);
                const fadesOn = tr.fadeIn > 0 || tr.fadeOut > 0;
                const trUid = `${uid}-${tr.id}`;

                return (
                  <li
                    key={tr.id}
                    aria-label={tr.name}
                    className="space-y-2 rounded-lg border border-slate-700/80 bg-slate-800/60 p-3"
                  >
                    <div className="flex flex-wrap items-center justify-between gap-2">
                      <div className="min-w-0 flex-1">
                        <span className="block truncate text-xs font-semibold text-slate-100">
                          {tr.name}
                        </span>
                        <span className="text-[11px] text-slate-400 tabular-nums">
                          {formatSec(tr.start)} – {formatSec(tr.start + dur)} ({formatSec(dur)})
                        </span>
                      </div>
                      <button
                        type="button"
                        onClick={() => removeTrack(tr.id)}
                        disabled={rendering}
                        className="rounded border border-slate-600 px-2 py-1 text-xs text-slate-300 hover:border-rose-500/60 hover:text-rose-300 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-emerald-500 disabled:opacity-50"
                      >
                        {t.remove}
                      </button>
                    </div>

                    {/* Horizontal timeline bar */}
                    <div
                      aria-hidden="true"
                      className="relative h-5 w-full overflow-hidden rounded bg-slate-950/90 ring-1 ring-slate-700/70"
                    >
                      <div
                        className={`absolute top-0.5 bottom-0.5 rounded border px-1.5 text-[10px] leading-4 font-medium text-slate-950 truncate ${roleBarClass(
                          tr.role,
                          tr.mute
                        )}`}
                        style={{ left: `${leftPct}%`, width: `${widthPct}%` }}
                      >
                        {t.roles[tr.role]}
                      </div>
                    </div>

                    {/* Track controls */}
                    <div className="grid grid-cols-2 gap-2.5 sm:grid-cols-3 lg:grid-cols-6">
                      <div className="space-y-1">
                        <label
                          htmlFor={`${trUid}-role`}
                          className="block text-[11px] text-slate-400"
                        >
                          {t.role}
                        </label>
                        <select
                          id={`${trUid}-role`}
                          value={tr.role}
                          onChange={(e) =>
                            updateTrack(tr.id, {
                              role: e.target.value as Track['role'],
                            })
                          }
                          disabled={rendering}
                          className="w-full rounded border border-slate-700 bg-slate-900 px-2 py-1 text-xs text-slate-100 focus:border-emerald-500 focus:outline-none"
                        >
                          <option value="music">{t.roles.music}</option>
                          <option value="announcement">{t.roles.announcement}</option>
                          <option value="normal">{t.roles.normal}</option>
                        </select>
                      </div>

                      <div className="space-y-1">
                        <label
                          htmlFor={`${trUid}-start`}
                          className="block text-[11px] text-slate-400"
                        >
                          {t.start}
                        </label>
                        <input
                          id={`${trUid}-start`}
                          type="number"
                          min={0}
                          max={maxStart}
                          step={0.1}
                          value={tr.start}
                          onChange={(e) => {
                            const val =
                              e.target.value === '' ? 0 : Number(e.target.value);
                            if (Number.isFinite(val)) {
                              updateTrack(tr.id, { start: val });
                            }
                          }}
                          disabled={rendering}
                          className="w-full rounded border border-slate-700 bg-slate-900 px-2 py-1 text-xs text-slate-100 tabular-nums focus:border-emerald-500 focus:outline-none"
                        />
                      </div>

                      <div className="space-y-1">
                        <label
                          htmlFor={`${trUid}-gain`}
                          className="flex items-center justify-between text-[11px] text-slate-400"
                        >
                          <span>{t.volume}</span>
                          <span className="tabular-nums">
                            {Math.round(tr.gain * 100)}%
                          </span>
                        </label>
                        <input
                          id={`${trUid}-gain`}
                          type="range"
                          min={0}
                          max={1}
                          step={0.05}
                          value={tr.gain}
                          onChange={(e) => {
                            const val = Number(e.target.value);
                            if (Number.isFinite(val)) {
                              updateTrack(tr.id, { gain: val });
                            }
                          }}
                          disabled={rendering}
                          className="mt-1 w-full accent-emerald-500"
                        />
                      </div>

                      {easy ? (
                        <div className="flex items-end pb-1">
                          <label
                            htmlFor={`${trUid}-fades`}
                            className="inline-flex cursor-pointer items-center gap-2 text-xs text-slate-200"
                          >
                            <input
                              id={`${trUid}-fades`}
                              type="checkbox"
                              checked={fadesOn}
                              onChange={(e) => {
                                const f = e.target.checked
                                  ? defaultFadeFor(dur)
                                  : 0;
                                updateTrack(tr.id, { fadeIn: f, fadeOut: f });
                              }}
                              disabled={rendering}
                              className="h-4 w-4 rounded border-slate-600 bg-slate-900 accent-emerald-500"
                            />
                            <span>{t.easyFades}</span>
                          </label>
                        </div>
                      ) : (
                        <>
                          <div className="space-y-1">
                            <label
                              htmlFor={`${trUid}-fadeIn`}
                              className="block text-[11px] text-slate-400"
                            >
                              {t.fadeIn}
                            </label>
                            <input
                              id={`${trUid}-fadeIn`}
                              type="number"
                              min={0}
                              max={round2(dur)}
                              step={0.1}
                              value={tr.fadeIn}
                              onChange={(e) => {
                                const val =
                                  e.target.value === '' ? 0 : Number(e.target.value);
                                if (Number.isFinite(val)) {
                                  updateTrack(tr.id, { fadeIn: val });
                                }
                              }}
                              disabled={rendering}
                              className="w-full rounded border border-slate-700 bg-slate-900 px-2 py-1 text-xs text-slate-100 tabular-nums focus:border-emerald-500 focus:outline-none"
                            />
                          </div>

                          <div className="space-y-1">
                            <label
                              htmlFor={`${trUid}-fadeOut`}
                              className="block text-[11px] text-slate-400"
                            >
                              {t.fadeOut}
                            </label>
                            <input
                              id={`${trUid}-fadeOut`}
                              type="number"
                              min={0}
                              max={round2(dur)}
                              step={0.1}
                              value={tr.fadeOut}
                              onChange={(e) => {
                                const val =
                                  e.target.value === '' ? 0 : Number(e.target.value);
                                if (Number.isFinite(val)) {
                                  updateTrack(tr.id, { fadeOut: val });
                                }
                              }}
                              disabled={rendering}
                              className="w-full rounded border border-slate-700 bg-slate-900 px-2 py-1 text-xs text-slate-100 tabular-nums focus:border-emerald-500 focus:outline-none"
                            />
                          </div>

                          <div className="flex items-end pb-1">
                            <label
                              htmlFor={`${trUid}-mute`}
                              className="inline-flex cursor-pointer items-center gap-2 text-xs text-slate-200"
                            >
                              <input
                                id={`${trUid}-mute`}
                                type="checkbox"
                                checked={tr.mute}
                                onChange={(e) =>
                                  updateTrack(tr.id, { mute: e.target.checked })
                                }
                                disabled={rendering}
                                className="h-4 w-4 rounded border-slate-600 bg-slate-900 accent-emerald-500"
                              />
                              <span>{t.mute}</span>
                            </label>
                          </div>
                        </>
                      )}
                    </div>
                  </li>
                );
              })}
            </ul>
          </div>
        )}

        {/* Ducking controls */}
        <div className="space-y-3 rounded-lg border border-slate-800 bg-slate-800/40 p-3">
          <label
            htmlFor={`${uid}-duck`}
            className="inline-flex cursor-pointer items-center gap-2 text-xs font-medium text-slate-200"
          >
            <input
              id={`${uid}-duck`}
              type="checkbox"
              checked={settings.duck}
              onChange={(e) => updateSettings({ duck: e.target.checked })}
              disabled={rendering}
              className="h-4 w-4 rounded border-slate-600 bg-slate-900 accent-emerald-500"
            />
            <span>{t.duckToggle}</span>
          </label>

          {!easy && (
            <div className="grid grid-cols-1 gap-3 sm:grid-cols-3">
              <div className="space-y-1">
                <label
                  htmlFor={`${uid}-level`}
                  className="flex items-center justify-between text-[11px] text-slate-400"
                >
                  <span>{t.duckLevel}</span>
                  <span className="tabular-nums">
                    {Math.round(settings.level * 100)}%
                  </span>
                </label>
                <input
                  id={`${uid}-level`}
                  type="number"
                  min={0}
                  max={1}
                  step={0.05}
                  value={settings.level}
                  onChange={(e) => {
                    const val =
                      e.target.value === '' ? 0 : Number(e.target.value);
                    if (Number.isFinite(val)) {
                      updateSettings({ level: val });
                    }
                  }}
                  disabled={rendering || !settings.duck}
                  className="w-full rounded border border-slate-700 bg-slate-900 px-2 py-1 text-xs text-slate-100 tabular-nums focus:border-emerald-500 focus:outline-none disabled:opacity-50"
                />
              </div>

              <div className="space-y-1">
                <label
                  htmlFor={`${uid}-attack`}
                  className="block text-[11px] text-slate-400"
                >
                  {t.attack}
                </label>
                <input
                  id={`${uid}-attack`}
                  type="number"
                  min={0}
                  max={10}
                  step={0.05}
                  value={settings.attack}
                  onChange={(e) => {
                    const val =
                      e.target.value === '' ? 0 : Number(e.target.value);
                    if (Number.isFinite(val)) {
                      updateSettings({ attack: val });
                    }
                  }}
                  disabled={rendering || !settings.duck}
                  className="w-full rounded border border-slate-700 bg-slate-900 px-2 py-1 text-xs text-slate-100 tabular-nums focus:border-emerald-500 focus:outline-none disabled:opacity-50"
                />
              </div>

              <div className="space-y-1">
                <label
                  htmlFor={`${uid}-release`}
                  className="block text-[11px] text-slate-400"
                >
                  {t.release}
                </label>
                <input
                  id={`${uid}-release`}
                  type="number"
                  min={0}
                  max={10}
                  step={0.05}
                  value={settings.release}
                  onChange={(e) => {
                    const val =
                      e.target.value === '' ? 0 : Number(e.target.value);
                    if (Number.isFinite(val)) {
                      updateSettings({ release: val });
                    }
                  }}
                  disabled={rendering || !settings.duck}
                  className="w-full rounded border border-slate-700 bg-slate-900 px-2 py-1 text-xs text-slate-100 tabular-nums focus:border-emerald-500 focus:outline-none disabled:opacity-50"
                />
              </div>
            </div>
          )}
        </div>

        {/* Output & render */}
        <div className="flex flex-wrap items-end gap-3">
          <div className="min-w-[160px] flex-1 space-y-1">
            <label
              htmlFor={`${uid}-outname`}
              className="block text-xs font-medium text-slate-300"
            >
              {t.fileName}
            </label>
            <input
              id={`${uid}-outname`}
              type="text"
              value={outputName}
              onChange={(e) => {
                setOutputName(e.target.value);
                setSavedOk(false);
              }}
              disabled={rendering || saving}
              className="w-full rounded-lg border border-slate-700 bg-slate-800 px-2.5 py-1.5 text-xs text-slate-100 focus:border-emerald-500 focus:outline-none focus:ring-1 focus:ring-emerald-500 disabled:opacity-50"
            />
          </div>

          <button
            type="button"
            onClick={handleRender}
            disabled={tracks.length === 0 || busy || rendering}
            className="rounded-lg bg-emerald-600 px-4 py-1.5 text-xs font-semibold text-white transition hover:bg-emerald-500 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-emerald-400 disabled:cursor-not-allowed disabled:opacity-50"
          >
            {rendering ? t.rendering : t.render}
          </button>
        </div>

        {/* Rendered preview, download, save */}
        {rendered && (
          <div className="space-y-2.5 rounded-lg border border-emerald-500/40 bg-slate-800/70 p-3">
            <audio
              controls
              src={rendered.url}
              aria-label={t.previewLabel}
              className="w-full"
            />
            <div className="flex flex-wrap items-center gap-2">
              <a
                href={rendered.url}
                download={downloadFilename}
                className="inline-flex items-center rounded-lg border border-slate-600 bg-slate-900 px-3 py-1.5 text-xs font-medium text-slate-100 transition hover:border-emerald-500 hover:text-emerald-300 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-emerald-500"
              >
                {t.download}
              </a>
              <button
                type="button"
                onClick={handleSave}
                disabled={saving}
                className="rounded-lg bg-emerald-600 px-3 py-1.5 text-xs font-semibold text-white transition hover:bg-emerald-500 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-emerald-400 disabled:opacity-50"
              >
                {saving ? t.saving : t.save}
              </button>
              <span className="text-xs text-slate-400 tabular-nums">
                {downloadFilename} · {formatSec(rendered.ms / 1000)}
              </span>
            </div>
            {savedOk && (
              <p aria-live="polite" className="text-xs text-emerald-300">
                {t.saved}
              </p>
            )}
          </div>
        )}
      </div>
    </details>
  );
}
