import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { EasyModeView } from '../components/EasyModeView';
import { MediaView } from '../components/MediaView';
import { I18nProvider } from '../i18n';
import { validateLocalMediaFile, validateLocalZipFile } from '../utils/mediaProbe';

vi.mock('../api', async () => {
  const actual = await vi.importActual<typeof import('../api')>('../api');
  return {
    ...actual,
    api: {
      ...actual.api,
      listTranscodeJobs: vi.fn().mockResolvedValue([]),
      uploadMedia: vi.fn().mockResolvedValue({
        id: 'med-ok',
        workspace_id: 'ws-1',
        filename: 'ok.png',
        mime_type: 'image/png',
        size_bytes: 16,
        duration_ms: 10000,
        sha256_hash: 'abc',
        created_at: '2026-12-17T00:00:00Z',
      }),
      uploadHTML5Zip: vi.fn().mockResolvedValue({
        files_count: 1,
        entrypoint_url: '/api/v1/media/html5/med-zip/index.html',
      }),
    },
  };
});

import { api } from '../api';

describe('Client-side magic bytes (file signature) validation', () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  it('accepts valid PNG, GIF, MP4, PDF, safe SVG and ZIP headers', async () => {
    const png = new File(
      [new Uint8Array([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0x00, 0x00])],
      'logo.png',
      { type: 'image/png' }
    );
    const gif = new File(['GIF89a\x01\x00\x01\x00\x00'], 'promo.gif', { type: 'image/gif' });
    const mp4 = new File(
      [
        new Uint8Array([
          0x00, 0x00, 0x00, 0x18, 0x66, 0x74, 0x79, 0x70, 0x69, 0x73, 0x6f, 0x6d, 0x00, 0x00, 0x02,
          0x00, 0x69, 0x73, 0x6f, 0x6d, 0x6d, 0x70, 0x34, 0x32,
        ]),
      ],
      'spot.mp4',
      { type: 'video/mp4' }
    );
    const pdf = new File(['%PDF-1.7\n%%EOF'], 'menu.pdf', { type: 'application/pdf' });
    const svg = new File(['<svg xmlns="http://www.w3.org/2000/svg"><rect width="10" height="10"/></svg>'], 'icon.svg', {
      type: 'image/svg+xml',
    });
    const zip = new File([new Uint8Array([0x50, 0x4b, 0x03, 0x04, 0x00, 0x00])], 'bundle.zip', {
      type: 'application/zip',
    });

    await expect(validateLocalMediaFile(png)).resolves.toBeUndefined();
    await expect(validateLocalMediaFile(gif)).resolves.toBeUndefined();
    await expect(validateLocalMediaFile(mp4)).resolves.toBeUndefined();
    await expect(validateLocalMediaFile(pdf)).resolves.toBeUndefined();
    await expect(validateLocalMediaFile(svg)).resolves.toBeUndefined();
    await expect(validateLocalZipFile(zip)).resolves.toBeUndefined();
  });

  it('rejects HTML/executable spoofing, cross-format mismatch, unsafe SVG and polyglot ZIP', async () => {
    const htmlAsPng = new File(['<!DOCTYPE html><script>alert(1)</script>'], 'banner.png', {
      type: 'image/png',
    });
    const gifAsJpg = new File(['GIF89a\x01\x00\x01\x00\x00'], 'photo.jpg', {
      type: 'image/jpeg',
    });
    const xssSvg = new File(['<svg xmlns="http://www.w3.org/2000/svg" onload="alert(1)"></svg>'], 'xss.svg', {
      type: 'image/svg+xml',
    });
    const exe = new File(['MZ\x90\x00\x03\x00'], 'payload.exe', {
      type: 'application/octet-stream',
    });
    const polyglotZip = new File(['<html></html>PK\x03\x04'], 'polyglot.zip', {
      type: 'application/zip',
    });

    await expect(validateLocalMediaFile(htmlAsPng)).rejects.toThrow(/magic bytes/i);
    await expect(validateLocalMediaFile(gifAsJpg)).rejects.toThrow(/magic bytes/i);
    await expect(validateLocalMediaFile(xssSvg)).rejects.toThrow(/event handler/i);
    await expect(validateLocalMediaFile(exe)).rejects.toThrow(/non consentita/i);
    await expect(validateLocalZipFile(polyglotZip)).rejects.toThrow(/magic bytes PK/i);
  });

  it('blocks spoofed uploads in MediaView and EasyModeView before calling the API', async () => {
    const onNotify = vi.fn();
    render(
      <I18nProvider>
        <MediaView media={[]} onRefresh={vi.fn().mockResolvedValue(undefined)} onNotify={onNotify} />
      </I18nProvider>
    );

    const html5Input = screen.getByLabelText('Upload HTML5 ZIP') as HTMLInputElement;
    const fakeZip = new File(['not-a-zip'], 'fake.zip', { type: 'application/zip' });
    fireEvent.change(html5Input, { target: { files: [fakeZip] } });

    await waitFor(() => expect(onNotify).toHaveBeenCalledWith(expect.stringMatching(/magic bytes PK/i)));
    expect(api.uploadHTML5Zip).not.toHaveBeenCalled();

    const onEasyNotify = vi.fn();
    render(
      <I18nProvider>
        <EasyModeView
          devices={[]}
          media={[]}
          onRefresh={vi.fn().mockResolvedValue(undefined)}
          onNotify={onEasyNotify}
        />
      </I18nProvider>
    );
    fireEvent.click(screen.getByText('Continua ai Contenuti'));
    const dropzone = screen.getByTestId('easy-dropzone-main');
    const spoofedPng = new File(['<html>evil</html>'], 'spoof.png', { type: 'image/png' });
    fireEvent.drop(dropzone, { dataTransfer: { files: [spoofedPng] } });

    await waitFor(() => expect(onEasyNotify).toHaveBeenCalledWith(expect.stringMatching(/magic bytes/i)));
    expect(api.uploadMedia).not.toHaveBeenCalled();
  });
});
