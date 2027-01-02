import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { strFromU8, unzipSync } from 'fflate';
import type { MediaAsset } from '../types';
import { api } from '../api';
import { buildEmbed } from './embeddings';
import { widgetHtml, type WidgetConfig } from './widgets';
import { AppLibrary } from './AppLibrary';

vi.mock('../api', () => ({
  api: {
    uploadHTML5Zip: vi.fn(),
  },
}));

vi.mock('./embeddings', () => ({
  examples: {
    canva: 'https://www.canva.com/design/example/view',
    slides: 'https://docs.google.com/presentation/d/example/pub',
    youtube: 'https://www.youtube.com/watch?v=example',
    vimeo: 'https://vimeo.com/123456',
    looker: 'https://lookerstudio.google.com/embed/reporting/example',
    tableau: 'https://public.tableau.com/views/example',
    powerbi: 'https://app.powerbi.com/view?r=example',
    notion: 'https://example.notion.site/page',
    postermywall: 'https://www.postermywall.com/index.php/poster/view/example',
    adobe: 'https://new.express.adobe.com/published/example',
    traffic: 'https://www.google.com/maps/@41.9028,12.4964,12z/data=!5m1!1e1',
    tiktok: 'https://www.tiktok.com/@user/video/123456',
    instagram: 'https://www.instagram.com/p/example/',
    facebook: 'https://www.facebook.com/page/posts/123456',
    monday: 'https://view.monday.com/embed/123456',
  },
  buildEmbed: vi.fn((kind: string, raw: string, seconds: number) => {
    if (!raw.startsWith('https://')) {
      throw new Error('URL must start with https://');
    }
    return `https://embed.example.test/${kind}?src=${encodeURIComponent(raw)}&slide=${seconds}`;
  }),
}));

vi.mock('./widgets', () => ({
  widgetHtml: vi.fn(
    (config: WidgetConfig) =>
      `<!doctype html><html><body><h1>${config.kind}:${config.title}</h1><pre>${JSON.stringify(config)}</pre></body></html>`,
  ),
}));

async function readFileBytes(file: File): Promise<Uint8Array> {
  if (typeof file.arrayBuffer === 'function') {
    return new Uint8Array(await file.arrayBuffer());
  }
  return await new Promise<Uint8Array>((resolve, reject) => {
    const reader = new FileReader();
    reader.onload = () => resolve(new Uint8Array(reader.result as ArrayBuffer));
    reader.onerror = () => reject(reader.error ?? new Error('FileReader failed'));
    reader.readAsArrayBuffer(file);
  });
}

function makeProps(lang = 'en') {
  return {
    onWeb: vi.fn<(url: string, ms: number) => void>(),
    onAsset: vi.fn<(a: MediaAsset) => void>(),
    onRefresh: vi.fn<() => Promise<void>>().mockResolvedValue(undefined),
    onNotify: vi.fn<(s: string) => void>(),
    lang,
  };
}

describe('AppLibrary', () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  afterEach(() => {
    cleanup();
  });

  it('renders native details disclosure with accessible controls, no nested forms, and no auto-network', () => {
    const props = makeProps('en');
    const { container } = render(<AppLibrary {...props} />);

    const details = container.querySelector('details');
    expect(details).not.toBeNull();
    expect(container.querySelectorAll('form')).toHaveLength(0);

    const buttons = Array.from(container.querySelectorAll('button'));
    expect(buttons.length).toBeGreaterThan(0);
    for (const btn of buttons) {
      expect(btn.getAttribute('type')).toBe('button');
    }

    expect(api.uploadHTML5Zip).not.toHaveBeenCalled();
    expect(props.onWeb).not.toHaveBeenCalled();
    expect(props.onAsset).not.toHaveBeenCalled();
    expect(props.onRefresh).not.toHaveBeenCalled();
    expect(props.onNotify).not.toHaveBeenCalled();
  });

  it('localizes UI in Italian for it and English otherwise', () => {
    const itProps = makeProps('it');
    const { unmount } = render(<AppLibrary {...itProps} />);
    expect(screen.getByText('Libreria App e Widget')).toBeTruthy();
    expect(screen.getByText('URL Web Smart')).toBeTruthy();
    expect(screen.getByText('Widget Offline')).toBeTruthy();
    expect(screen.getByText(/Solo link pubblici/i)).toBeTruthy();
    unmount();

    const frProps = makeProps('fr');
    render(<AppLibrary {...frProps} />);
    expect(screen.getByText('App & Widget Library')).toBeTruthy();
    expect(screen.getByText('Smart Web URL')).toBeTruthy();
    expect(screen.getByText('Offline Widgets')).toBeTruthy();
    expect(screen.getByText(/Public links only/i)).toBeTruthy();
  });

  it('supports all 15 web kinds, updates placeholder, previews safe URL as text, and uses separate slide/duration seconds', () => {
    const props = makeProps('en');
    const { container } = render(<AppLibrary {...props} />);

    fireEvent.click(screen.getByText('App & Widget Library'));

    const kindSelect = screen.getByLabelText('App / Source') as HTMLSelectElement;
    const optionValues = Array.from(kindSelect.options).map((o) => o.value);
    expect(optionValues).toEqual([
      'canva',
      'slides',
      'youtube',
      'vimeo',
      'looker',
      'tableau',
      'powerbi',
      'notion',
      'postermywall',
      'adobe',
      'traffic',
      'tiktok',
      'instagram',
      'facebook',
      'monday',
    ]);

    const urlInput = screen.getByLabelText('Public URL') as HTMLInputElement;
    expect(urlInput.placeholder).toBe('https://www.canva.com/design/example/view');

    fireEvent.change(kindSelect, { target: { value: 'slides' } });
    expect(urlInput.placeholder).toBe('https://docs.google.com/presentation/d/example/pub');

    const slideSecInput = screen.getByLabelText('Sec / slide');
    const durationSecInput = screen.getByLabelText('Playlist duration (s)');

    fireEvent.change(slideSecInput, { target: { value: '12' } });
    fireEvent.change(durationSecInput, { target: { value: '45' } });
    fireEvent.change(urlInput, {
      target: { value: 'https://docs.google.com/presentation/d/abc/pub' },
    });

    const expectedSafeUrl =
      'https://embed.example.test/slides?src=https%3A%2F%2Fdocs.google.com%2Fpresentation%2Fd%2Fabc%2Fpub&slide=12';

    expect(buildEmbed).toHaveBeenLastCalledWith(
      'slides',
      'https://docs.google.com/presentation/d/abc/pub',
      12,
    );

    const previewOutput = screen.getByLabelText('Safe embed URL');
    expect(previewOutput.textContent).toBe(expectedSafeUrl);
    expect(container.querySelector('iframe')).toBeNull();

    const warning = screen.getByText(/Public links only/i).textContent ?? '';
    expect(warning).toMatch(/single post/i);
    expect(warning).toMatch(/network/i);
    expect(warning).toMatch(/embedding/i);

    fireEvent.click(screen.getByText('Add to draft'));

    expect(props.onWeb).toHaveBeenCalledTimes(1);
    expect(props.onWeb).toHaveBeenCalledWith(expectedSafeUrl, 45000);
    expect(props.onNotify).toHaveBeenCalledTimes(1);
    expect(urlInput.value).toBe('');
  });

  it('shows inline error and disables Add when buildEmbed throws on invalid URL', () => {
    const props = makeProps('en');
    render(<AppLibrary {...props} />);

    fireEvent.click(screen.getByText('App & Widget Library'));
    fireEvent.change(screen.getByLabelText('Public URL'), {
      target: { value: 'http://insecure.example.com' },
    });

    const alert = screen.getByRole('alert');
    expect(alert.textContent).toContain('URL must start with https://');

    const addBtn = screen.getByText('Add to draft') as HTMLButtonElement;
    expect(addBtn.disabled).toBe(true);
    fireEvent.click(addBtn);
    expect(props.onWeb).not.toHaveBeenCalled();
  });

  it('collects countdown, clocks, and celebrations widget fields and renders sandboxed srcDoc preview without same-origin', () => {
    const props = makeProps('en');
    render(<AppLibrary {...props} />);

    fireEvent.click(screen.getByText('App & Widget Library'));
    fireEvent.click(screen.getByText('Offline Widgets'));

    const titleInput = screen.getByLabelText('Title');
    const targetInput = screen.getByLabelText('Target date & time');
    const endTextInput = screen.getByLabelText('End message');
    const repeatSelect = screen.getByLabelText('Repeat');

    fireEvent.change(titleInput, { target: { value: 'Launch Day' } });
    fireEvent.change(targetInput, { target: { value: '2027-06-15T14:30' } });
    fireEvent.change(endTextInput, { target: { value: 'We are live!' } });
    fireEvent.change(repeatSelect, { target: { value: 'weekly' } });

    const expectedIso = new Date('2027-06-15T14:30').toISOString();
    expect(widgetHtml).toHaveBeenLastCalledWith({
      kind: 'countdown',
      title: 'Launch Day',
      target: expectedIso,
      endText: 'We are live!',
      repeat: 'weekly',
    });

    const iframe = screen.getByTitle('Offline widget preview') as HTMLIFrameElement;
    expect(iframe.getAttribute('sandbox')).toBe('allow-scripts');
    expect(iframe.getAttribute('sandbox')).not.toContain('allow-same-origin');
    expect(iframe.getAttribute('src')).toBeNull();
    expect(iframe.getAttribute('srcdoc')).toContain('countdown:Launch Day');

    const typeSelect = screen.getByLabelText('Widget type');
    fireEvent.change(typeSelect, { target: { value: 'clocks' } });
    fireEvent.change(screen.getByLabelText('Time zones (IANA, comma-separated)'), {
      target: { value: 'Europe/Rome, America/New_York , , Asia/Tokyo' },
    });

    expect(widgetHtml).toHaveBeenLastCalledWith({
      kind: 'clocks',
      title: 'Launch Day',
      zones: ['Europe/Rome', 'America/New_York', 'Asia/Tokyo'],
    });

    fireEvent.change(typeSelect, { target: { value: 'celebrations' } });
    fireEvent.change(screen.getByLabelText('Events (MM-DD;Name per line)'), {
      target: { value: '01-01;New Year\n12-25;Christmas' },
    });

    expect(widgetHtml).toHaveBeenLastCalledWith({
      kind: 'celebrations',
      title: 'Launch Day',
      events: '01-01;New Year\n12-25;Christmas',
    });
  });

  it('zips widget index.html with fflate, uploads, invokes callbacks, and keeps actions idempotent while loading', async () => {
    const props = makeProps('en');
    const mockAsset = { id: 'widget-asset-1' } as unknown as MediaAsset;

    let resolveUpload!: (value: Awaited<ReturnType<typeof api.uploadHTML5Zip>>) => void;
    vi.mocked(api.uploadHTML5Zip).mockImplementation(
      () =>
        new Promise<Awaited<ReturnType<typeof api.uploadHTML5Zip>>>((resolve) => {
          resolveUpload = resolve;
        }),
    );

    render(<AppLibrary {...props} />);
    fireEvent.click(screen.getByText('App & Widget Library'));
    fireEvent.click(screen.getByText('Offline Widgets'));
    fireEvent.change(screen.getByLabelText('Title'), { target: { value: 'Lobby Countdown' } });

    const uploadBtn = screen.getByText('Create & upload widget') as HTMLButtonElement;
    fireEvent.click(uploadBtn);
    fireEvent.click(uploadBtn);

    expect(api.uploadHTML5Zip).toHaveBeenCalledTimes(1);
    expect(uploadBtn.disabled).toBe(true);
    expect(uploadBtn.getAttribute('aria-busy')).toBe('true');

    const uploadedFile = vi.mocked(api.uploadHTML5Zip).mock.calls[0]?.[0];
    expect(uploadedFile).toBeInstanceOf(File);
    expect(uploadedFile.name).toBe('lobby-countdown.zip');
    expect(uploadedFile.type).toBe('application/zip');

    const zipBytes = await readFileBytes(uploadedFile);
    const extracted = unzipSync(zipBytes);
    expect(Object.keys(extracted)).toEqual(['index.html']);
    const indexHtml = strFromU8(extracted['index.html'] as Uint8Array);
    expect(indexHtml).toContain('countdown:Lobby Countdown');

    resolveUpload({ asset: mockAsset, entrypoint_url: '/index.html', device_entrypoint_url: '/index.html', files_count: 1 });

    await waitFor(() => {
      expect(props.onAsset).toHaveBeenCalledWith(mockAsset);
      expect(props.onRefresh).toHaveBeenCalledTimes(1);
      expect(props.onNotify).toHaveBeenCalledWith('Offline widget uploaded and added');
    });

    expect(uploadBtn.disabled).toBe(false);
  });

  it('displays upload error and allows retry after failure', async () => {
    const props = makeProps('it');
    const mockAsset = { id: 'widget-asset-2' } as unknown as MediaAsset;

    vi.mocked(api.uploadHTML5Zip)
      .mockRejectedValueOnce(new Error('Storage quota exceeded'))
      .mockResolvedValueOnce({ asset: mockAsset, entrypoint_url: '/index.html', device_entrypoint_url: '/index.html', files_count: 1 });

    render(<AppLibrary {...props} />);
    fireEvent.click(screen.getByText('Libreria App e Widget'));
    fireEvent.click(screen.getByText('Widget Offline'));

    const uploadBtn = screen.getByText('Crea e carica widget') as HTMLButtonElement;
    fireEvent.click(uploadBtn);

    await waitFor(() => {
      const alert = screen.getByRole('alert');
      expect(alert.textContent).toBe('Storage quota exceeded');
    });

    expect(props.onAsset).not.toHaveBeenCalled();
    expect(props.onRefresh).not.toHaveBeenCalled();
    expect(uploadBtn.disabled).toBe(false);

    fireEvent.click(uploadBtn);

    await waitFor(() => {
      expect(props.onAsset).toHaveBeenCalledWith(mockAsset);
      expect(props.onRefresh).toHaveBeenCalledTimes(1);
      expect(props.onNotify).toHaveBeenCalledWith('Widget offline caricato e aggiunto');
    });
  });
});
