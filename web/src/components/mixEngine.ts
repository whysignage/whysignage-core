export type Track = {
  id: string;
  name: string;
  role: 'music' | 'announcement' | 'normal';
  start: number;
  gain: number;
  fadeIn: number;
  fadeOut: number;
  mute: boolean;
  buffer: AudioBuffer;
};

export type Settings = {
  duck: boolean;
  level: number;
  attack: number;
  release: number;
};

const SAMPLE_RATE = 24000;
const CHANNELS = 2;
const BITS_PER_SAMPLE = 16;
const BYTES_PER_SAMPLE = BITS_PER_SAMPLE / 8;
const BLOCK_ALIGN = CHANNELS * BYTES_PER_SAMPLE;
const MAX_TRACKS = 6;
const MAX_TOTAL_SECONDS = 300;
const MAX_OUTPUT_SECONDS = 180;
const MAX_TOTAL_FRAMES = MAX_TOTAL_SECONDS * SAMPLE_RATE;
const MAX_OUTPUT_FRAMES = MAX_OUTPUT_SECONDS * SAMPLE_RATE;
const CHUNK_FRAMES = 24000;
const YIELD_FRAME_BUDGET = 48000;
const YIELD_TIME_BUDGET_MS = 12;

interface PreparedTrack {
  role: Track['role'];
  startFrame: number;
  endFrame: number;
  length: number;
  gain: number;
  fadeInFrames: number;
  fadeOutFrames: number;
  chL: Float32Array;
  chR: Float32Array;
}

interface DuckInterval {
  startFrame: number;
  endFrame: number;
  attackStart: number;
  releaseEnd: number;
}

function nowMs(): number {
  return typeof performance !== 'undefined' && typeof performance.now === 'function'
    ? performance.now()
    : Date.now();
}

function yieldToEventLoop(): Promise<void> {
  return new Promise((resolve) => {
    setTimeout(resolve, 0);
  });
}

function assertFiniteNonNegative(value: unknown, name: string): number {
  if (typeof value !== 'number' || !Number.isFinite(value) || value < 0) {
    throw new RangeError(`Invalid ${name}: expected finite number >= 0`);
  }
  return value;
}

function assertUnitInterval(value: unknown, name: string): number {
  if (typeof value !== 'number' || !Number.isFinite(value) || value < 0 || value > 1) {
    throw new RangeError(`Invalid ${name}: expected finite number in [0, 1]`);
  }
  return value;
}

function validateSettings(settings: Settings): {
  duck: boolean;
  level: number;
  attackFrames: number;
  releaseFrames: number;
} {
  if (settings === null || typeof settings !== 'object') {
    throw new TypeError('Invalid settings');
  }
  if (typeof settings.duck !== 'boolean') {
    throw new TypeError('Invalid settings.duck');
  }
  const level = assertUnitInterval(settings.level, 'settings.level');
  const attack = assertFiniteNonNegative(settings.attack, 'settings.attack');
  const release = assertFiniteNonNegative(settings.release, 'settings.release');
  return {
    duck: settings.duck,
    level,
    attackFrames: attack * SAMPLE_RATE,
    releaseFrames: release * SAMPLE_RATE,
  };
}

function hasAudibleSignal(
  chL: Float32Array,
  chR: Float32Array,
  length: number,
  fadeInFrames: number,
): boolean {
  for (let i = 0; i < length; i++) {
    if (i === 0 && fadeInFrames > 0) continue;
    const l = chL[i] ?? 0;
    const r = chR[i] ?? 0;
    if ((Number.isFinite(l) && l !== 0) || (Number.isFinite(r) && r !== 0)) {
      return true;
    }
  }
  return false;
}

function applyDuckChunk(
  duckChunk: Float32Array,
  chunkStart: number,
  chunkEnd: number,
  intervals: readonly DuckInterval[],
  level: number,
  attackFrames: number,
  releaseFrames: number,
): void {
  duckChunk.fill(1, 0, chunkEnd - chunkStart);
  const depth = 1 - level;

  for (const iv of intervals) {
    if (iv.releaseEnd <= chunkStart || iv.attackStart >= chunkEnd) continue;

    if (attackFrames > 0) {
      const aFrom = Math.max(chunkStart, Math.floor(iv.attackStart) + 1);
      const aTo = Math.min(chunkEnd, iv.startFrame);
      for (let f = aFrom; f < aTo; f++) {
        const g = 1 - depth * ((f - iv.attackStart) / attackFrames);
        const idx = f - chunkStart;
        if (g < (duckChunk[idx] ?? 1)) duckChunk[idx] = g;
      }
    }

    const hFrom = Math.max(chunkStart, iv.startFrame);
    const hTo = Math.min(chunkEnd, iv.endFrame);
    for (let f = hFrom; f < hTo; f++) {
      const idx = f - chunkStart;
      if (level < (duckChunk[idx] ?? 1)) duckChunk[idx] = level;
    }

    if (releaseFrames > 0) {
      const rFrom = Math.max(chunkStart, iv.endFrame);
      const rTo = Math.min(chunkEnd, Math.ceil(iv.releaseEnd));
      for (let f = rFrom; f < rTo; f++) {
        const g = level + depth * ((f - iv.endFrame) / releaseFrames);
        const idx = f - chunkStart;
        if (g < (duckChunk[idx] ?? 1)) duckChunk[idx] = g;
      }
    }
  }
}

function writeAscii(view: DataView, offset: number, text: string): void {
  for (let i = 0; i < text.length; i++) {
    view.setUint8(offset + i, text.charCodeAt(i));
  }
}

function writeWavHeader(view: DataView, dataSize: number): void {
  writeAscii(view, 0, 'RIFF');
  view.setUint32(4, 36 + dataSize, true);
  writeAscii(view, 8, 'WAVE');
  writeAscii(view, 12, 'fmt ');
  view.setUint32(16, 16, true);
  view.setUint16(20, 1, true);
  view.setUint16(22, CHANNELS, true);
  view.setUint32(24, SAMPLE_RATE, true);
  view.setUint32(28, SAMPLE_RATE * BLOCK_ALIGN, true);
  view.setUint16(32, BLOCK_ALIGN, true);
  view.setUint16(34, BITS_PER_SAMPLE, true);
  writeAscii(view, 36, 'data');
  view.setUint32(40, dataSize, true);
}

function floatToInt16(sample: number): number {
  if (!Number.isFinite(sample)) return 0;
  const clamped = sample < -1 ? -1 : sample > 1 ? 1 : sample;
  return clamped < 0
    ? Math.max(-32768, Math.round(clamped * 32768))
    : Math.min(32767, Math.round(clamped * 32767));
}

export async function renderMix(tracks: Track[], settings: Settings): Promise<Blob> {
  const cfg = validateSettings(settings);

  if (!Array.isArray(tracks)) {
    throw new TypeError('Invalid tracks: expected array');
  }
  if (tracks.length > MAX_TRACKS) {
    throw new RangeError(`Too many tracks: max ${MAX_TRACKS}`);
  }

  const activeTracks: PreparedTrack[] = [];
  const duckIntervals: DuckInterval[] = [];
  let totalSourceFrames = 0;
  let totalOutputFrames = 0;

  for (let i = 0; i < tracks.length; i++) {
    const t = tracks[i];
    if (t === undefined || t === null || typeof t !== 'object') {
      throw new TypeError(`Invalid track at index ${i}`);
    }
    if (typeof t.id !== 'string' || typeof t.name !== 'string') {
      throw new TypeError(`Invalid track id/name at index ${i}`);
    }
    if (t.role !== 'music' && t.role !== 'announcement' && t.role !== 'normal') {
      throw new RangeError(`Invalid track role at index ${i}`);
    }
    if (typeof t.mute !== 'boolean') {
      throw new TypeError(`Invalid track mute at index ${i}`);
    }

    const start = assertFiniteNonNegative(t.start, `tracks[${i}].start`);
    const gain = assertUnitInterval(t.gain, `tracks[${i}].gain`);
    const fadeIn = assertFiniteNonNegative(t.fadeIn, `tracks[${i}].fadeIn`);
    const fadeOut = assertFiniteNonNegative(t.fadeOut, `tracks[${i}].fadeOut`);

    const buf = t.buffer;
    if (buf === null || buf === undefined || typeof buf !== 'object') {
      throw new TypeError(`Invalid buffer at tracks[${i}]`);
    }
    if (typeof buf.sampleRate !== 'number' || buf.sampleRate !== SAMPLE_RATE) {
      throw new RangeError(`Invalid sampleRate at tracks[${i}]: expected ${SAMPLE_RATE}`);
    }
    if (buf.numberOfChannels !== 1 && buf.numberOfChannels !== 2) {
      throw new RangeError(`Invalid numberOfChannels at tracks[${i}]: expected 1 or 2`);
    }
    if (typeof buf.length !== 'number' || !Number.isInteger(buf.length) || buf.length < 0) {
      throw new RangeError(`Invalid buffer length at tracks[${i}]`);
    }
    if (typeof buf.duration === 'number' && (!Number.isFinite(buf.duration) || buf.duration < 0)) {
      throw new RangeError(`Invalid buffer duration at tracks[${i}]`);
    }
    if (typeof buf.getChannelData !== 'function') {
      throw new TypeError(`Invalid buffer.getChannelData at tracks[${i}]`);
    }

    totalSourceFrames += buf.length;
    if (totalSourceFrames > MAX_TOTAL_FRAMES) {
      throw new RangeError(`Total duration exceeds ${MAX_TOTAL_SECONDS} seconds`);
    }

    const startFrame = Math.round(start * SAMPLE_RATE);
    const endFrame = startFrame + buf.length;
    if (start > MAX_OUTPUT_SECONDS || endFrame > MAX_OUTPUT_FRAMES) {
      throw new RangeError(`Output end exceeds ${MAX_OUTPUT_SECONDS} seconds`);
    }
    if (endFrame > totalOutputFrames) {
      totalOutputFrames = endFrame;
    }

    if (t.mute || gain === 0 || buf.length === 0) {
      continue;
    }

    const chL = buf.getChannelData(0);
    const chR = buf.numberOfChannels === 2 ? buf.getChannelData(1) : chL;
    if (!(chL instanceof Float32Array) || chL.length < buf.length) {
      throw new TypeError(`Invalid left channel data at tracks[${i}]`);
    }
    if (!(chR instanceof Float32Array) || chR.length < buf.length) {
      throw new TypeError(`Invalid right channel data at tracks[${i}]`);
    }

    const fadeInFrames = fadeIn * SAMPLE_RATE;
    const fadeOutFrames = fadeOut * SAMPLE_RATE;

    activeTracks.push({
      role: t.role,
      startFrame,
      endFrame,
      length: buf.length,
      gain,
      fadeInFrames,
      fadeOutFrames,
      chL,
      chR,
    });

    if (
      t.role === 'announcement' &&
      cfg.duck &&
      cfg.level < 1 &&
      hasAudibleSignal(chL, chR, buf.length, fadeInFrames)
    ) {
      duckIntervals.push({
        startFrame,
        endFrame,
        attackStart: startFrame - cfg.attackFrames,
        releaseEnd: endFrame + cfg.releaseFrames,
      });
    }
  }

  const dataSize = totalOutputFrames * BLOCK_ALIGN;
  const wavBuffer = new ArrayBuffer(44 + dataSize);
  const view = new DataView(wavBuffer);
  writeWavHeader(view, dataSize);

  if (totalOutputFrames === 0 || activeTracks.length === 0) {
    return new Blob([wavBuffer], { type: 'audio/wav' });
  }

  const mixLeft = new Float32Array(totalOutputFrames);
  const mixRight = new Float32Array(totalOutputFrames);
  const duckEnabled = cfg.duck && cfg.level < 1 && duckIntervals.length > 0;
  const duckChunk = duckEnabled ? new Float32Array(CHUNK_FRAMES) : null;

  let peak = 0;
  let framesSinceYield = 0;
  let lastYield = nowMs();

  for (let chunkStart = 0; chunkStart < totalOutputFrames; chunkStart += CHUNK_FRAMES) {
    const chunkEnd = Math.min(totalOutputFrames, chunkStart + CHUNK_FRAMES);

    if (duckChunk !== null) {
      applyDuckChunk(
        duckChunk,
        chunkStart,
        chunkEnd,
        duckIntervals,
        cfg.level,
        cfg.attackFrames,
        cfg.releaseFrames,
      );
    }

    for (const track of activeTracks) {
      const tFrom = Math.max(chunkStart, track.startFrame);
      const tTo = Math.min(chunkEnd, track.endFrame);
      if (tFrom >= tTo) continue;

      const useDuck = track.role === 'music' && duckChunk !== null;
      const baseGain = track.gain;
      const fadeInFrames = track.fadeInFrames;
      const fadeOutFrames = track.fadeOutFrames;
      const len = track.length;
      const chL = track.chL;
      const chR = track.chR;

      for (let f = tFrom; f < tTo; f++) {
        const srcIdx = f - track.startFrame;
        let fadeGain = 1;
        if (fadeInFrames > 0 && srcIdx < fadeInFrames) {
          fadeGain = srcIdx / fadeInFrames;
        }
        const rem = len - srcIdx;
        if (fadeOutFrames > 0 && rem < fadeOutFrames) {
          const outGain = rem / fadeOutFrames;
          if (outGain < fadeGain) fadeGain = outGain;
        }
        const duckGain = useDuck ? (duckChunk[f - chunkStart] ?? 1) : 1;
        const g = baseGain * fadeGain * duckGain;
        if (g === 0) continue;

        const rawL = chL[srcIdx] ?? 0;
        const rawR = chR[srcIdx] ?? 0;
        const sL = Number.isFinite(rawL) ? rawL : 0;
        const sR = Number.isFinite(rawR) ? rawR : 0;

        mixLeft[f] = (mixLeft[f] ?? 0) + sL * g;
        mixRight[f] = (mixRight[f] ?? 0) + sR * g;
      }
    }

    for (let f = chunkStart; f < chunkEnd; f++) {
      const aL = Math.abs(mixLeft[f] ?? 0);
      const aR = Math.abs(mixRight[f] ?? 0);
      if (aL > peak) peak = aL;
      if (aR > peak) peak = aR;
    }

    framesSinceYield += chunkEnd - chunkStart;
    if (framesSinceYield >= YIELD_FRAME_BUDGET || nowMs() - lastYield >= YIELD_TIME_BUDGET_MS) {
      await yieldToEventLoop();
      framesSinceYield = 0;
      lastYield = nowMs();
    }
  }

  const normScale = peak > 1 ? 1 / peak : 1;
  let offset = 44;

  for (let chunkStart = 0; chunkStart < totalOutputFrames; chunkStart += CHUNK_FRAMES) {
    const chunkEnd = Math.min(totalOutputFrames, chunkStart + CHUNK_FRAMES);
    for (let f = chunkStart; f < chunkEnd; f++) {
      const l = (mixLeft[f] ?? 0) * normScale;
      const r = (mixRight[f] ?? 0) * normScale;
      view.setInt16(offset, floatToInt16(l), true);
      view.setInt16(offset + 2, floatToInt16(r), true);
      offset += 4;
    }

    framesSinceYield += chunkEnd - chunkStart;
    if (
      chunkEnd < totalOutputFrames &&
      (framesSinceYield >= YIELD_FRAME_BUDGET || nowMs() - lastYield >= YIELD_TIME_BUDGET_MS)
    ) {
      await yieldToEventLoop();
      framesSinceYield = 0;
      lastYield = nowMs();
    }
  }

  return new Blob([wavBuffer], { type: 'audio/wav' });
}
