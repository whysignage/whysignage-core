import { describe, expect, it, vi } from 'vitest';
import { renderMix, type Settings, type Track } from './mixEngine';

const SR = 24000;

function makeBuffer(
  channels: Float32Array[],
  sampleRate = SR,
  overrideLength?: number,
): AudioBuffer {
  const length = overrideLength ?? (channels[0]?.length ?? 0);
  return {
    sampleRate,
    length,
    duration: length / sampleRate,
    numberOfChannels: channels.length,
    getChannelData(channel: number): Float32Array<ArrayBuffer> {
      const ch = channels[channel];
      if (!ch) throw new RangeError('Invalid channel');
      return ch as Float32Array<ArrayBuffer>;
    },
    copyFromChannel(destination: Float32Array, channelNumber: number, bufferOffset = 0): void {
      const ch = channels[channelNumber];
      if (!ch) throw new RangeError('Invalid channel');
      destination.set(ch.subarray(bufferOffset, bufferOffset + destination.length));
    },
    copyToChannel(source: Float32Array, channelNumber: number, bufferOffset = 0): void {
      const ch = channels[channelNumber];
      if (!ch) throw new RangeError('Invalid channel');
      ch.set(source, bufferOffset);
    },
  };
}

function makeConstantMono(length: number, value: number, sampleRate = SR): AudioBuffer {
  const data = new Float32Array(length);
  data.fill(value);
  return makeBuffer([data], sampleRate);
}

function makeConstantStereo(
  length: number,
  left: number,
  right: number,
  sampleRate = SR,
): AudioBuffer {
  const l = new Float32Array(length);
  const r = new Float32Array(length);
  l.fill(left);
  r.fill(right);
  return makeBuffer([l, r], sampleRate);
}

function makeTrack(overrides: Partial<Track> & { buffer: AudioBuffer }): Track {
  return {
    id: overrides.id ?? 't1',
    name: overrides.name ?? 'track',
    role: overrides.role ?? 'normal',
    start: overrides.start ?? 0,
    gain: overrides.gain ?? 1,
    fadeIn: overrides.fadeIn ?? 0,
    fadeOut: overrides.fadeOut ?? 0,
    mute: overrides.mute ?? false,
    buffer: overrides.buffer,
  };
}

const NO_DUCK: Settings = { duck: false, level: 0.2, attack: 0, release: 0 };

async function parseWav(blob: Blob): Promise<{
  sampleRate: number;
  channels: number;
  bitsPerSample: number;
  left: number[];
  right: number[];
}> {
  expect(blob.type).toBe('audio/wav');
  const ab = await blob.arrayBuffer();
  const view = new DataView(ab);
  const ascii = (start: number, len: number) =>
    String.fromCharCode(...new Uint8Array(ab, start, len));

  expect(ascii(0, 4)).toBe('RIFF');
  expect(view.getUint32(4, true)).toBe(ab.byteLength - 8);
  expect(ascii(8, 4)).toBe('WAVE');
  expect(ascii(12, 4)).toBe('fmt ');
  expect(view.getUint32(16, true)).toBe(16);
  expect(view.getUint16(20, true)).toBe(1);
  const channels = view.getUint16(22, true);
  const sampleRate = view.getUint32(24, true);
  const byteRate = view.getUint32(28, true);
  const blockAlign = view.getUint16(32, true);
  const bitsPerSample = view.getUint16(34, true);
  expect(ascii(36, 4)).toBe('data');
  const dataSize = view.getUint32(40, true);
  expect(ab.byteLength).toBe(44 + dataSize);
  expect(blockAlign).toBe((channels * bitsPerSample) / 8);
  expect(byteRate).toBe(sampleRate * blockAlign);

  const frames = dataSize / blockAlign;
  const left: number[] = [];
  const right: number[] = [];
  for (let i = 0; i < frames; i++) {
    left.push(view.getInt16(44 + i * 4, true));
    right.push(view.getInt16(44 + i * 4 + 2, true));
  }
  return { sampleRate, channels, bitsPerSample, left, right };
}

describe('renderMix', () => {
  it('renders exact 24kHz stereo PCM16 WAV from stereo and mono constant buffers', async () => {
    const stereoTrack = makeTrack({
      buffer: makeConstantStereo(4, 0.5, -0.25),
    });
    const wav = await parseWav(await renderMix([stereoTrack], NO_DUCK));
    expect(wav.sampleRate).toBe(24000);
    expect(wav.channels).toBe(2);
    expect(wav.bitsPerSample).toBe(16);
    expect(wav.left).toEqual([16384, 16384, 16384, 16384]);
    expect(wav.right).toEqual([-8192, -8192, -8192, -8192]);

    const monoTrack = makeTrack({
      start: 2 / SR,
      gain: 0.5,
      buffer: makeConstantMono(3, 0.5),
    });
    const monoWav = await parseWav(await renderMix([monoTrack], NO_DUCK));
    expect(monoWav.left).toEqual([0, 0, 8192, 8192, 8192]);
    expect(monoWav.right).toEqual([0, 0, 8192, 8192, 8192]);
  });

  it('produces valid empty WAV for no tracks and silence when all tracks are muted', async () => {
    const emptyWav = await parseWav(await renderMix([], NO_DUCK));
    expect(emptyWav.left).toEqual([]);
    expect(emptyWav.right).toEqual([]);

    const muted = makeTrack({ mute: true, buffer: makeConstantMono(5, 0.8) });
    const silentWav = await parseWav(await renderMix([muted], NO_DUCK));
    expect(silentWav.left).toEqual([0, 0, 0, 0, 0]);
    expect(silentWav.right).toEqual([0, 0, 0, 0, 0]);
  });

  it('applies exact linear fadeIn and fadeOut including overlapping fades', async () => {
    const track = makeTrack({
      fadeIn: 4 / SR,
      fadeOut: 4 / SR,
      buffer: makeConstantMono(10, 1),
    });
    const wav = await parseWav(await renderMix([track], NO_DUCK));
    expect(wav.left).toEqual([0, 8192, 16384, 24575, 32767, 32767, 32767, 24575, 16384, 8192]);

    const overlapFade = makeTrack({
      fadeIn: 4 / SR,
      fadeOut: 4 / SR,
      buffer: makeConstantMono(4, 1),
    });
    const overlapWav = await parseWav(await renderMix([overlapFade], NO_DUCK));
    expect(overlapWav.left).toEqual([0, 8192, 16384, 8192]);
  });

  it('ducks only music across audible announcements with linear attack before and release after', async () => {
    const music = makeTrack({
      id: 'm',
      role: 'music',
      buffer: makeConstantStereo(16, 0.5, 0),
    });
    const announcement = makeTrack({
      id: 'a',
      role: 'announcement',
      start: 6 / SR,
      buffer: makeConstantStereo(4, 0, 0.5),
    });
    const normal = makeTrack({
      id: 'n',
      role: 'normal',
      start: 6 / SR,
      buffer: makeConstantStereo(4, 0, 0.25),
    });
    const settings: Settings = {
      duck: true,
      level: 0.2,
      attack: 4 / SR,
      release: 4 / SR,
    };

    const wav = await parseWav(await renderMix([music, announcement, normal], settings));
    expect(wav.left).toEqual([
      16384, 16384, 16384, 13107, 9830, 6553, 3277, 3277, 3277, 3277, 3277, 6553, 9830, 13107,
      16384, 16384,
    ]);
    // Announcement (0.5) + normal (0.25) = 0.75 -> 24575, neither ducked
    expect(wav.right).toEqual([
      0, 0, 0, 0, 0, 0, 24575, 24575, 24575, 24575, 0, 0, 0, 0, 0, 0,
    ]);
  });

  it('does not duck when disabled or when announcements are muted, zero-gain, or silent', async () => {
    const music = makeTrack({ id: 'm', role: 'music', buffer: makeConstantMono(6, 0.5) });
    const mutedAnn = makeTrack({
      id: 'a1',
      role: 'announcement',
      mute: true,
      buffer: makeConstantMono(6, 0.5),
    });
    const zeroGainAnn = makeTrack({
      id: 'a2',
      role: 'announcement',
      gain: 0,
      buffer: makeConstantMono(6, 0.5),
    });
    const silentAnn = makeTrack({
      id: 'a3',
      role: 'announcement',
      buffer: makeConstantMono(6, 0),
    });

    const settings: Settings = { duck: true, level: 0.1, attack: 2 / SR, release: 2 / SR };
    const wav = await parseWav(
      await renderMix([music, mutedAnn, zeroGainAnn, silentAnn], settings),
    );
    expect(wav.left).toEqual([16384, 16384, 16384, 16384, 16384, 16384]);

    const audibleAnn = makeTrack({
      id: 'a4',
      role: 'announcement',
      buffer: makeConstantStereo(6, 0, 0.25),
    });
    const musicL = makeTrack({ id: 'ml', role: 'music', buffer: makeConstantStereo(6, 0.5, 0) });
    const offWav = await parseWav(await renderMix([musicL, audibleAnn], NO_DUCK));
    expect(offWav.left).toEqual([16384, 16384, 16384, 16384, 16384, 16384]);
  });

  it('uses minimum envelope when announcement ducking intervals or ramps overlap', async () => {
    const music = makeTrack({
      id: 'm',
      role: 'music',
      buffer: makeConstantStereo(12, 0.5, 0),
    });
    const ann1 = makeTrack({
      id: 'a1',
      role: 'announcement',
      start: 2 / SR,
      buffer: makeConstantStereo(2, 0, 0.25),
    });
    const ann2 = makeTrack({
      id: 'a2',
      role: 'announcement',
      start: 8 / SR,
      buffer: makeConstantStereo(2, 0, 0.25),
    });
    const settings: Settings = {
      duck: true,
      level: 0.2,
      attack: 4 / SR,
      release: 4 / SR,
    };

    const wav = await parseWav(await renderMix([music, ann1, ann2], settings));
    expect(wav.left).toEqual([
      9830, 6553, 3277, 3277, 3277, 6553, 9830, 6553, 3277, 3277, 3277, 6553,
    ]);
  });

  it('normalizes peaks only downward, preserves stereo balance, and strips non-finite samples', async () => {
    const quiet = makeTrack({ buffer: makeConstantMono(3, 0.25) });
    const quietWav = await parseWav(await renderMix([quiet], NO_DUCK));
    expect(quietWav.left).toEqual([8192, 8192, 8192]);

    const t1 = makeTrack({
      id: 't1',
      buffer: makeBuffer([
        new Float32Array([0.8, Number.NaN, Number.POSITIVE_INFINITY, Number.NEGATIVE_INFINITY]),
        new Float32Array([0.2, 0.2, 0.2, 0.2]),
      ]),
    });
    const t2 = makeTrack({
      id: 't2',
      buffer: makeBuffer([new Float32Array([0.8, 0, 0, 0]), new Float32Array([0.2, 0, 0, 0])]),
    });
    const hotWav = await parseWav(await renderMix([t1, t2], NO_DUCK));
    expect(hotWav.left).toEqual([32767, 0, 0, 0]);
    expect(hotWav.right).toEqual([8192, 4096, 4096, 4096]);
  });

  it('rejects invalid parameters, sample rates, channel counts, track counts, and duration caps', async () => {
    const okBuf = makeConstantMono(4, 0.5);
    const okTrack = makeTrack({ buffer: okBuf });

    // > 6 tracks
    await expect(
      renderMix(
        Array.from({ length: 7 }, (_, i) => makeTrack({ id: `t${i}`, buffer: okBuf })),
        NO_DUCK,
      ),
    ).rejects.toThrow();

    // Total duration > 300s (6 * (50s + 1 sample))
    const fiftyPlus = makeConstantMono(50 * SR + 1, 0);
    await expect(
      renderMix(
        Array.from({ length: 6 }, (_, i) => makeTrack({ id: `d${i}`, buffer: fiftyPlus })),
        NO_DUCK,
      ),
    ).rejects.toThrow();

    // Output end > 180s
    await expect(
      renderMix([makeTrack({ start: 180, buffer: makeConstantMono(1, 0.5) })], NO_DUCK),
    ).rejects.toThrow();

    // Exact 180s empty tail allowed
    const exactEnd = await parseWav(
      await renderMix([makeTrack({ start: 180, buffer: makeConstantMono(0, 0) })], NO_DUCK),
    );
    expect(exactEnd.left.length).toBe(180 * SR);

    // Invalid sample rate / channels
    await expect(
      renderMix([makeTrack({ buffer: makeConstantMono(4, 0.5, 48000) })], NO_DUCK),
    ).rejects.toThrow();
    await expect(
      renderMix(
        [
          makeTrack({
            buffer: makeBuffer([new Float32Array(2), new Float32Array(2), new Float32Array(2)]),
          }),
        ],
        NO_DUCK,
      ),
    ).rejects.toThrow();

    // Invalid finite / out-of-range values
    await expect(renderMix([okTrack], { ...NO_DUCK, level: Number.NaN })).rejects.toThrow();
    await expect(renderMix([okTrack], { ...NO_DUCK, level: 1.1 })).rejects.toThrow();
    await expect(renderMix([okTrack], { ...NO_DUCK, attack: -0.1 })).rejects.toThrow();
    await expect(
      renderMix([okTrack], { ...NO_DUCK, release: Number.POSITIVE_INFINITY }),
    ).rejects.toThrow();
    await expect(renderMix([makeTrack({ start: -1, buffer: okBuf })], NO_DUCK)).rejects.toThrow();
    await expect(
      renderMix([makeTrack({ gain: 1.01, buffer: okBuf })], NO_DUCK),
    ).rejects.toThrow();
    await expect(
      renderMix([makeTrack({ fadeIn: Number.NaN, buffer: okBuf })], NO_DUCK),
    ).rejects.toThrow();
    await expect(
      renderMix([makeTrack({ fadeOut: -0.5, buffer: okBuf })], NO_DUCK),
    ).rejects.toThrow();
  });

  it('yields periodically during longer mixes', async () => {
    const spy = vi.spyOn(globalThis, 'setTimeout');
    try {
      const track = makeTrack({ buffer: makeConstantMono(5 * SR, 0.25) });
      const wav = await parseWav(await renderMix([track], NO_DUCK));
      expect(wav.left.length).toBe(5 * SR);
      expect(wav.left[0]).toBe(8192);
      expect(wav.left[5 * SR - 1]).toBe(8192);
      expect(spy).toHaveBeenCalled();
    } finally {
      spy.mockRestore();
    }
  });
});
