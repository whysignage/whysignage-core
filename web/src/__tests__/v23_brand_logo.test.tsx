import { fireEvent, render, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { AuthView } from '../components/AuthView';
import { WhySignageLogo } from '../components/WhySignageLogo';

declare const __dirname: string;
declare function require(name: string): {
  existsSync(path: string): boolean;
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
    ]) {
      expect(fs.existsSync(path.join(brandDir, file))).toBe(true);
    }
    for (const fav of [
      'favicon.ico',
      'favicon-16x16.png',
      'favicon-32x32.png',
      'favicon-dark-32x32.png',
      'favicon-light-32x32.png',
      'apple-touch-icon.png',
    ]) {
      expect(fs.existsSync(path.join(publicDir, fav))).toBe(true);
    }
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
