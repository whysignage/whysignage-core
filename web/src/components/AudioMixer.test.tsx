import {
  afterEach,
  beforeEach,
  describe,
  expect,
  it,
  vi,
} from 'vitest';
import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from '@testing-library/react';
import { AudioMixer } from './AudioMixer';
import { renderMix } from './mixEngine';

vi.mock('./mixEngine', () => ({
  renderMix: vi.fn(),
}));

const mockedRenderMix = vi.mocked(renderMix);

function makeWavBytes(size = 64) {
  const buf = new Uint8Array(Math.max(44, size));
  // RIFF....WAVE
  buf.set([0x52, 0x49, 0x46, 0x46], 0);
  buf.set([0x57, 0x41, 0x56, 0x45], 8);
  buf.set([0x66, 0x6d, 0x74, 0x20], 12);
  return buf;
}

function makeFakeAudioBuffer(duration: number, channels = 2): AudioBuffer {
  const sampleRate = 24000;
  const length = Math.max(1, Math.round(duration * sampleRate));
  return {
    duration,
    length,
    numberOfChannels: channels,
    sampleRate,
    getChannelData: () => new Float32Array(length),
    copyFromChannel: () => {},
    copyToChannel: () => {},
  } as unknown as AudioBuffer;
}

type ProbeOutcome = { duration?: number; error?: boolean };

describe('AudioMixer', () => {
  let probeQueue: ProbeOutcome[] = [];
  let decodeQueue: Array<AudioBuffer | Error> = [];
  let audioCtxOptions: Array<AudioContextOptions | undefined> = [];
  let closeSpies: Array<ReturnType<typeof vi.fn>> = [];
  let decodeSpies: Array<ReturnType<typeof vi.fn>> = [];
  let urlCounter = 0;
  let createObjectURLSpy: ReturnType<typeof vi.fn>;
  let revokeObjectURLSpy: ReturnType<typeof vi.fn>;

  const origCreateElement = document.createElement.bind(document);
  const origAudioContext = globalThis.AudioContext;
  const origFetch = globalThis.fetch;
  const origCreateObjectURL = URL.createObjectURL;
  const origRevokeObjectURL = URL.revokeObjectURL;

  beforeEach(() => {
    probeQueue = [];
    decodeQueue = [];
    audioCtxOptions = [];
    closeSpies = [];
    decodeSpies = [];
    urlCounter = 0;

    mockedRenderMix.mockReset();
    mockedRenderMix.mockResolvedValue(
      new Blob([makeWavBytes(128)], { type: 'audio/wav' })
    );

    createObjectURLSpy = vi.fn(() => `blob:test-${++urlCounter}`);
    revokeObjectURLSpy = vi.fn();
    Object.defineProperty(URL, 'createObjectURL', {
      configurable: true,
      writable: true,
      value: createObjectURLSpy,
    });
    Object.defineProperty(URL, 'revokeObjectURL', {
      configurable: true,
      writable: true,
      value: revokeObjectURLSpy,
    });

    const srcDesc = Object.getOwnPropertyDescriptor(
      HTMLMediaElement.prototype,
      'src'
    );

    vi.spyOn(document, 'createElement').mockImplementation(((
      tagName: string,
      options?: ElementCreationOptions
    ) => {
      const el = origCreateElement(tagName, options);
      if (tagName.toLowerCase() === 'audio') {
        let dur = 10;
        Object.defineProperty(el, 'duration', {
          configurable: true,
          get: () => dur,
        });
        Object.defineProperty(el, 'src', {
          configurable: true,
          get: () => srcDesc?.get?.call(el) ?? '',
          set: (val: string) => {
            srcDesc?.set?.call(el, val);
            if (val && (el as HTMLAudioElement).preload === 'metadata') {
              const next = probeQueue.shift() ?? { duration: 10 };
              queueMicrotask(() => {
                if (next.error) {
                  el.dispatchEvent(new Event('error'));
                } else {
                  dur = next.duration ?? 10;
                  el.dispatchEvent(new Event('loadedmetadata'));
                }
              });
            }
          },
        });
      }
      return el;
    }) as typeof document.createElement);

    class MockAudioContext {
      decodeAudioData: ReturnType<typeof vi.fn>;
      close: ReturnType<typeof vi.fn>;

      constructor(opts?: AudioContextOptions) {
        audioCtxOptions.push(opts);
        const closeSpy = vi.fn(async () => {});
        const decodeSpy = vi.fn(async () => {
          const item = decodeQueue.shift();
          if (item instanceof Error) throw item;
          return item ?? makeFakeAudioBuffer(10);
        });
        closeSpies.push(closeSpy);
        decodeSpies.push(decodeSpy);
        this.close = closeSpy;
        this.decodeAudioData = decodeSpy;
      }
    }

    globalThis.AudioContext =
      MockAudioContext as unknown as typeof AudioContext;
  });

  afterEach(() => {
    cleanup();
    vi.restoreAllMocks();
    globalThis.AudioContext = origAudioContext;
    globalThis.fetch = origFetch;
    Object.defineProperty(URL, 'createObjectURL', {
      configurable: true,
      writable: true,
      value: origCreateObjectURL,
    });
    Object.defineProperty(URL, 'revokeObjectURL', {
      configurable: true,
      writable: true,
      value: origRevokeObjectURL,
    });
  });

  it('renders collapsible details with EN and IT labels and escapes filenames as plain text', async () => {
    const save = vi.fn(async () => {});
    const { rerender } = render(
      <AudioMixer easy={true} it={false} sources={[]} save={save} />
    );

    expect(screen.getByText('Audio mixer')).toBeTruthy();
    expect(screen.getByText('Easy')).toBeTruthy();

    rerender(<AudioMixer easy={false} it={true} sources={[]} save={save} />);
    expect(screen.getByText('Mixer audio')).toBeTruthy();
    expect(screen.getByText('Pro')).toBeTruthy();

    const unsafeName = '<img src=x onerror=alert(1)>.wav';
    const file = new File([makeWavBytes()], unsafeName, { type: 'audio/wav' });
    probeQueue.push({ duration: 5 });
    decodeQueue.push(makeFakeAudioBuffer(5));

    const input = screen.getByLabelText('File audio locale');
    fireEvent.change(input, { target: { files: [file] } });

    await waitFor(() => {
      expect(screen.getByText(unsafeName)).toBeTruthy();
    });
    expect(document.querySelector('img')).toBeNull();
  });

  it('defaults first two track roles to music and announcement, third to normal, and closes 24kHz AudioContext', async () => {
    const save = vi.fn(async () => {});
    render(<AudioMixer easy={true} it={false} sources={[]} save={save} />);

    const input = screen.getByLabelText('Local audio file');
    for (const name of ['a.wav', 'b.wav', 'c.wav']) {
      probeQueue.push({ duration: 10 });
      decodeQueue.push(makeFakeAudioBuffer(10));
      const f = new File([makeWavBytes()], name, { type: 'audio/wav' });
      fireEvent.change(input, { target: { files: [f] } });
      await waitFor(() => {
        expect(screen.getByText(name)).toBeTruthy();
      });
    }

    const itemA = screen.getByRole('listitem', { name: 'a.wav' });
    const itemB = screen.getByRole('listitem', { name: 'b.wav' });
    const itemC = screen.getByRole('listitem', { name: 'c.wav' });

    expect((within(itemA).getByLabelText('Role') as HTMLSelectElement).value).toBe(
      'music'
    );
    expect((within(itemB).getByLabelText('Role') as HTMLSelectElement).value).toBe(
      'announcement'
    );
    expect((within(itemC).getByLabelText('Role') as HTMLSelectElement).value).toBe(
      'normal'
    );

    expect(audioCtxOptions).toHaveLength(3);
    for (const opt of audioCtxOptions) {
      expect(opt).toEqual({ sampleRate: 24000 });
    }
    for (const closeSpy of closeSpies) {
      expect(closeSpy).toHaveBeenCalledTimes(1);
    }
  });

  it('enforces 12MB size limit, header validation, 180s metadata check before decode, total 300s before/after decode, and max 6 tracks', async () => {
    const save = vi.fn(async () => {});
    render(<AudioMixer easy={true} it={false} sources={[]} save={save} />);
    const input = screen.getByLabelText('Local audio file');

    // >12 MB rejected without decode
    const huge = new File([makeWavBytes()], 'huge.wav', { type: 'audio/wav' });
    Object.defineProperty(huge, 'size', { value: 12 * 1024 * 1024 + 1 });
    fireEvent.change(input, { target: { files: [huge] } });
    await waitFor(() => {
      expect(screen.getByRole('alert').textContent).toContain('12 MB');
    });
    expect(decodeSpies).toHaveLength(0);

    // Invalid header rejected without decode
    const bad = new File([new Uint8Array(32).fill(0x41)], 'fake.wav', {
      type: 'audio/wav',
    });
    fireEvent.change(input, { target: { files: [bad] } });
    await waitFor(() => {
      expect(screen.getByRole('alert').textContent).toContain('Invalid');
    });
    expect(decodeSpies).toHaveLength(0);

    // >180s clip rejected via metadata before decode
    probeQueue.push({ duration: 181 });
    const longClip = new File([makeWavBytes()], 'long.wav', {
      type: 'audio/wav',
    });
    fireEvent.change(input, { target: { files: [longClip] } });
    await waitFor(() => {
      expect(screen.getByRole('alert').textContent).toContain('180');
    });
    expect(decodeSpies).toHaveLength(0);

    // Add two valid 120s tracks (total 240s)
    for (const name of ['t1.wav', 't2.wav']) {
      probeQueue.push({ duration: 120 });
      decodeQueue.push(makeFakeAudioBuffer(120));
      fireEvent.change(input, {
        target: {
          files: [new File([makeWavBytes()], name, { type: 'audio/wav' })],
        },
      });
      await waitFor(() => expect(screen.getByText(name)).toBeTruthy());
    }

    // Total > 300s rejected BEFORE decode (240 + 70 = 310)
    const decodeCountBefore = decodeSpies.length;
    probeQueue.push({ duration: 70 });
    fireEvent.change(input, {
      target: {
        files: [new File([makeWavBytes()], 'over-pre.wav', { type: 'audio/wav' })],
      },
    });
    await waitFor(() => {
      expect(screen.getByRole('alert').textContent).toContain('300');
    });
    expect(decodeSpies.length).toBe(decodeCountBefore);

    // Total > 300s rejected AFTER decode when metadata under-reports (meta 40s, actual 80s -> 320s)
    probeQueue.push({ duration: 40 });
    decodeQueue.push(makeFakeAudioBuffer(80));
    fireEvent.change(input, {
      target: {
        files: [
          new File([makeWavBytes()], 'over-post.wav', { type: 'audio/wav' }),
        ],
      },
    });
    await waitFor(() => {
      expect(screen.getByRole('alert').textContent).toContain('300');
    });
    expect(screen.queryByText('over-post.wav')).toBeNull();
    expect(closeSpies[closeSpies.length - 1]).toHaveBeenCalledTimes(1);

    // Add 4 more short tracks to reach 6 max
    for (const name of ['t3.wav', 't4.wav', 't5.wav', 't6.wav']) {
      probeQueue.push({ duration: 5 });
      decodeQueue.push(makeFakeAudioBuffer(5));
      fireEvent.change(input, {
        target: {
          files: [new File([makeWavBytes()], name, { type: 'audio/wav' })],
        },
      });
      await waitFor(() => expect(screen.getByText(name)).toBeTruthy());
    }

    // 7th track blocked
    expect((input as HTMLInputElement).disabled).toBe(true);
    expect(screen.getAllByRole('listitem')).toHaveLength(6);
  });

  it('closes AudioContext when decodeAudioData rejects', async () => {
    const save = vi.fn(async () => {});
    render(<AudioMixer easy={true} it={false} sources={[]} save={save} />);

    probeQueue.push({ duration: 8 });
    decodeQueue.push(new Error('corrupt'));

    const input = screen.getByLabelText('Local audio file');
    fireEvent.change(input, {
      target: {
        files: [new File([makeWavBytes()], 'broken.wav', { type: 'audio/wav' })],
      },
    });

    await waitFor(() => {
      expect(screen.getByRole('alert').textContent).toContain('decode');
    });
    expect(closeSpies).toHaveLength(1);
    expect(closeSpies[0]).toHaveBeenCalledTimes(1);
  });

  it('blocks cross-origin library sources and enforces bounded streaming for same-origin sources', async () => {
    const fetchSpy = vi.fn();
    globalThis.fetch = fetchSpy as unknown as typeof fetch;

    const save = vi.fn(async () => {});
    render(
      <AudioMixer
        easy={true}
        it={false}
        sources={[
          { id: 'ext', name: 'External', url: 'https://evil.example/a.wav' },
          { id: 'big', name: 'StreamBig', url: '/media/big.wav' },
          { id: 'ok', name: 'LocalLib', url: '/media/ok.wav' },
        ]}
        save={save}
      />
    );

    const select = screen.getByLabelText('Library audio') as HTMLSelectElement;
    const addBtn = screen.getByRole('button', { name: 'Add' });

    // Cross-origin blocked before fetch
    fireEvent.change(select, { target: { value: 'ext' } });
    fireEvent.click(addBtn);
    await waitFor(() => {
      expect(screen.getByRole('alert').textContent).toContain('same-origin');
    });
    expect(fetchSpy).not.toHaveBeenCalled();

    // Oversized stream without Content-Length aborted
    let cancelCalled = false;
    fetchSpy.mockResolvedValueOnce({
      ok: true,
      headers: new Headers({ 'content-type': 'audio/wav' }),
      body: new ReadableStream<Uint8Array>({
        start(controller) {
          const chunk = new Uint8Array(5 * 1024 * 1024);
          chunk.set(makeWavBytes(44), 0);
          controller.enqueue(chunk);
          controller.enqueue(new Uint8Array(5 * 1024 * 1024));
          controller.enqueue(new Uint8Array(3 * 1024 * 1024));
          // Keep oversized stream open so cancellation reaches the underlying source.
        },
        cancel() {
          cancelCalled = true;
        },
      }),
    });

    fireEvent.change(select, { target: { value: 'big' } });
    fireEvent.click(addBtn);
    await waitFor(() => {
      expect(screen.getByRole('alert').textContent).toContain('12 MB');
    });
    expect(cancelCalled).toBe(true);

    // Valid same-origin streamed WAV
    fetchSpy.mockResolvedValueOnce({
      ok: true,
      headers: new Headers({ 'content-type': 'audio/wav' }),
      body: new ReadableStream<Uint8Array>({
        start(controller) {
          controller.enqueue(makeWavBytes(128));
          controller.close();
        },
      }),
    });
    probeQueue.push({ duration: 12 });
    decodeQueue.push(makeFakeAudioBuffer(12));

    fireEvent.change(select, { target: { value: 'ok' } });
    fireEvent.click(addBtn);
    await waitFor(() => {
      expect(screen.getByText('LocalLib')).toBeTruthy();
    });
  });

  it('supports Easy vs Pro controls, explicit render, audio preview, WAV download, save, and revokes URLs on edit and unmount', async () => {
    const save = vi.fn(async () => {});
    const { rerender, unmount } = render(
      <AudioMixer easy={true} it={false} sources={[]} save={save} />
    );

    const input = screen.getByLabelText('Local audio file');
    probeQueue.push({ duration: 15 });
    decodeQueue.push(makeFakeAudioBuffer(15));
    fireEvent.change(input, {
      target: {
        files: [new File([makeWavBytes()], 'bed.wav', { type: 'audio/wav' })],
      },
    });
    await waitFor(() => expect(screen.getByText('bed.wav')).toBeTruthy());

    // Easy mode hides Pro-only controls and exposes Easy fades toggle
    expect(screen.queryByLabelText('Mute')).toBeNull();
    expect(screen.queryByLabelText('Attack (s)')).toBeNull();
    const easyFades = screen.getByLabelText('Fades (0.5s)') as HTMLInputElement;
    expect(easyFades.checked).toBe(true);
    fireEvent.click(easyFades);
    expect(easyFades.checked).toBe(false);

    // Switch to Pro mode and configure numeric fades, mute, ducking
    rerender(<AudioMixer easy={false} it={false} sources={[]} save={save} />);
    const fadeInInput = screen.getByLabelText('Fade in (s)');
    const fadeOutInput = screen.getByLabelText('Fade out (s)');
    const muteInput = screen.getByLabelText('Mute');
    const levelInput = screen.getByLabelText(/Duck level/);
    const attackInput = screen.getByLabelText('Attack (s)');
    const releaseInput = screen.getByLabelText('Release (s)');
    const startInput = screen.getByLabelText('Start (s)');

    fireEvent.change(startInput, { target: { value: '2.5' } });
    fireEvent.change(fadeInInput, { target: { value: '1.2' } });
    fireEvent.change(fadeOutInput, { target: { value: '0.8' } });
    fireEvent.click(muteInput);
    fireEvent.change(levelInput, { target: { value: '0.3' } });
    fireEvent.change(attackInput, { target: { value: '0.2' } });
    fireEvent.change(releaseInput, { target: { value: '0.6' } });

    // Explicit render
    fireEvent.click(screen.getByRole('button', { name: 'Render WAV mix' }));
    await waitFor(() => {
      expect(screen.getByLabelText('Audio mix preview')).toBeTruthy();
    });

    expect(mockedRenderMix).toHaveBeenCalledTimes(1);
    const [passedTracks, passedSettings] = mockedRenderMix.mock.calls[0];
    expect(passedTracks[0]).toMatchObject({
      name: 'bed.wav',
      role: 'music',
      start: 2.5,
      fadeIn: 1.2,
      fadeOut: 0.8,
      mute: true,
    });
    expect(passedSettings).toEqual({
      duck: true,
      level: 0.3,
      attack: 0.2,
      release: 0.6,
    });

    const previewAudio = screen.getByLabelText(
      'Audio mix preview'
    ) as HTMLAudioElement;
    const firstUrl = previewAudio.getAttribute('src') ?? '';
    expect(firstUrl).toMatch(/^blob:test-/);

    const downloadLink = screen.getByRole('link', {
      name: 'Download WAV',
    }) as HTMLAnchorElement;
    expect(downloadLink.getAttribute('href')).toBe(firstUrl);
    expect(downloadLink.getAttribute('download')).toBe('mix.wav');

    // Save to library passes File and exact duration ms (2.5 + 15 = 17.5s -> 17500ms)
    fireEvent.click(screen.getByRole('button', { name: 'Save to library' }));
    await waitFor(() => {
      expect(screen.getByText('Mix saved to library.')).toBeTruthy();
    });
    expect(save).toHaveBeenCalledTimes(1);
    const [savedFile, savedMs] = save.mock.calls[0] as unknown as [File, number];
    expect(savedFile).toBeInstanceOf(File);
    expect(savedFile.name).toBe('mix.wav');
    expect(savedFile.type).toBe('audio/wav');
    expect(savedMs).toBe(17500);

    // Editing invalidates rendered preview and revokes ObjectURL
    fireEvent.click(muteInput);
    expect(screen.queryByLabelText('Audio mix preview')).toBeNull();
    expect(revokeObjectURLSpy).toHaveBeenCalledWith(firstUrl);

    // Re-render and verify unmount revokes active ObjectURL
    fireEvent.click(screen.getByRole('button', { name: 'Render WAV mix' }));
    await waitFor(() => {
      expect(screen.getByLabelText('Audio mix preview')).toBeTruthy();
    });
    const secondUrl =
      screen.getByLabelText('Audio mix preview').getAttribute('src') ?? '';
    expect(secondUrl).not.toBe(firstUrl);

    unmount();
    expect(revokeObjectURLSpy).toHaveBeenCalledWith(secondUrl);
  });
});
