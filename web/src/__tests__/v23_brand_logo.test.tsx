import { fireEvent, render, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { AuthView } from '../components/AuthView';
import { WhySignageLogo } from '../components/WhySignageLogo';
import { applyResolvedThemeToDom } from '../theme';

declare const __dirname: string;
declare function require(name: string): {
  existsSync(path: string): boolean;
  readFileSync(path: string, encoding?: string): string | Uint8Array;
  resolve(...paths: string[]): string;
  join(...paths: string[]): string;
};

const fs = require('node:fs');
const path = require('node:path');

vi.mock('../api', async () => {
  const actual = await vi.importActual<typeof import('../api')>('../api');
  return {
    ...actual,
    api: {
      ...actual.api,
      getPublicBranding: vi.fn().mockResolvedValue(null),
      listPublicSsoProviders: vi.fn().mockResolvedValue([]),
    },
  };
});

describe('v2.3 Official WhySignage Brand Logos', () => {
  it('ships all four dark/light SVG brand assets and universal favicons in web/public', () => {
    const publicDir = path.resolve(__dirname, '../../public');
    const brandDir = path.join(publicDir, 'brand');
    for (const file of [
      'whysignage-icon-dark.svg',
      'whysignage-icon-light.svg',
      'whysignage-logo-dark.svg',
      'whysignage-logo-light.svg',
      'safari-pinned-tab.svg',
    ]) {
      expect(fs.existsSync(path.join(brandDir, file))).toBe(true);
    }
    for (const fav of [
      'favicon.ico',
      'favicon-16x16.png',
      'favicon-32x32.png',
      'favicon-dark-16x16.png',
      'favicon-dark-32x32.png',
      'favicon-light-16x16.png',
      'favicon-light-32x32.png',
      'apple-touch-icon.png',
    ]) {
      expect(fs.existsSync(path.join(publicDir, fav))).toBe(true);
    }
  });

  it('uses the official white and red in dark SVGs and the brand colours in light SVGs', () => {
    const brandDir = path.resolve(__dirname, '../../public/brand');
    for (const darkFile of ['whysignage-icon-dark.svg', 'whysignage-logo-dark.svg']) {
      const svg = fs.readFileSync(path.join(brandDir, darkFile), 'utf8') as string;
      expect(svg).toContain('#FFFFFF');
      expect(svg).toContain('#FF0000');
      if (darkFile.includes('icon')) expect(svg).toContain('#0B1220');
      expect(svg).not.toContain('#041F57');
      expect(svg).not.toContain('#2563EB');
    }
    const lightSvg = fs.readFileSync(
      path.join(brandDir, 'whysignage-icon-light.svg'),
      'utf8'
    ) as string;
    expect(lightSvg).toContain('#041F57');
    expect(lightSvg).toContain('#FF0000');
  });

  it('ships a valid multi-resolution BMP/DIB favicon.ico and Safari-safe index.html tags', () => {
    const publicDir = path.resolve(__dirname, '../../public');
    const ico = fs.readFileSync(path.join(publicDir, 'favicon.ico')) as Uint8Array;
    expect(ico[0]).toBe(0);
    expect(ico[1]).toBe(0);
    expect(ico[2]).toBe(1);
    expect(ico[3]).toBe(0);
    expect(ico[4]).toBe(3); // 16x16, 32x32, 48x48
    for (let i = 0; i < 3; i++) {
      const entryOff = 6 + i * 16;
      const dataOff =
        ico[entryOff + 12] |
        (ico[entryOff + 13] << 8) |
        (ico[entryOff + 14] << 16) |
        (ico[entryOff + 15] << 24);
      const dibSize =
        ico[dataOff] |
        (ico[dataOff + 1] << 8) |
        (ico[dataOff + 2] << 16) |
        (ico[dataOff + 3] << 24);
      expect(dibSize).toBe(40); // BITMAPINFOHEADER
    }

    const indexHtml = fs.readFileSync(
      path.resolve(__dirname, '../../index.html'),
      'utf8'
    ) as string;
    expect(indexHtml).toContain('rel="shortcut icon"');
    expect(indexHtml).toContain('rel="mask-icon"');
    expect(indexHtml).toContain('rel="apple-touch-icon"');
    expect(indexHtml).toContain('?v=ws4');
    expect(indexHtml).not.toContain('type="image/svg+xml"');
    expect(indexHtml).not.toContain('sizes="any"');
  });

  it('replaces both 32x32 and 16x16 favicon links when switching theme', () => {
    document.head.innerHTML = `
      <meta name="theme-color" content="#0a0c10" />
      <link rel="icon" type="image/png" sizes="32x32" data-ws-favicon-png="true" href="/favicon-dark-32x32.png?v=ws4" />
      <link rel="icon" type="image/png" sizes="16x16" data-ws-favicon-png-16="true" href="/favicon-dark-16x16.png?v=ws4" />
      <link rel="mask-icon" href="/brand/safari-pinned-tab.svg?v=ws4" color="#111827" />
    `;
    const initial32 = document.querySelector('link[data-ws-favicon-png="true"]');
    const initial16 = document.querySelector('link[data-ws-favicon-png-16="true"]');

    applyResolvedThemeToDom('light');
    const light32 = document.querySelector('link[data-ws-favicon-png="true"]');
    const light16 = document.querySelector('link[data-ws-favicon-png-16="true"]');
    expect(light32).not.toBe(initial32);
    expect(light16).not.toBe(initial16);
    expect(light32?.getAttribute('href')).toBe('/favicon-light-32x32.png?v=ws4');
    expect(light16?.getAttribute('href')).toBe('/favicon-light-16x16.png?v=ws4');
    expect(document.querySelector('link[rel="mask-icon"]')?.getAttribute('color')).toBe('#041F57');

    applyResolvedThemeToDom('dark');
    expect(document.querySelector('link[data-ws-favicon-png="true"]')?.getAttribute('href')).toBe(
      '/favicon-dark-32x32.png?v=ws4'
    );
    expect(
      document.querySelector('link[data-ws-favicon-png-16="true"]')?.getAttribute('href')
    ).toBe('/favicon-dark-16x16.png?v=ws4');
    expect(document.querySelector('link[rel="mask-icon"]')?.getAttribute('color')).toBe('#111827');
  });

  it('selects dark/light icon and full variants and falls back to official SVG on custom logo error', () => {
    const { rerender } = render(
      <WhySignageLogo variant="icon" themeOverride="dark" alt="WS Dark Icon" />
    );
    expect(screen.getByAltText('WS Dark Icon').getAttribute('src')).toBe(
      '/brand/whysignage-icon-dark.svg'
    );

    rerender(<WhySignageLogo variant="full" themeOverride="light" alt="WS Light Full" />);
    expect(screen.getByAltText('WS Light Full').getAttribute('src')).toBe(
      '/brand/whysignage-logo-light.svg'
    );

    rerender(
      <WhySignageLogo
        variant="icon"
        themeOverride="dark"
        customLogoUrl="https://broken.invalid/logo.png"
        alt="WS Fallback"
      />
    );
    const img = screen.getByAltText('WS Fallback');
    expect(img.getAttribute('src')).toBe('https://broken.invalid/logo.png');
    fireEvent.error(img);
    expect(img.getAttribute('src')).toBe('/brand/whysignage-icon-dark.svg');
  });

  it('renders the full official logo in AuthView', () => {
    render(<AuthView needsSetup={false} onAuthenticated={vi.fn()} />);
    const logo = screen.getByAltText('WhySignage');
    expect(logo.getAttribute('src')).toMatch(/\/brand\/whysignage-logo-(dark|light)\.svg/);
  });
});
