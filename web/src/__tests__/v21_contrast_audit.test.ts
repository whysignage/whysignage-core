import { describe, expect, it } from 'vitest';

declare const __dirname: string;
declare function require(name: string): {
  readFileSync(path: string, enc: string): string;
  readdirSync(path: string): string[];
  resolve(...paths: string[]): string;
  join(...paths: string[]): string;
};

const fs = require('node:fs');
const path = require('node:path');

function luminance(hex: string): number {
  const clean = hex.replace('#', '').trim();
  const rgb = [0, 2, 4].map((i) => parseInt(clean.slice(i, i + 2), 16) / 255);
  const lin = rgb.map((c) => (c <= 0.03928 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4));
  return 0.2126 * lin[0] + 0.7152 * lin[1] + 0.0722 * lin[2];
}

function contrastRatio(c1: string, c2: string): number {
  const [l1, l2] = [luminance(c1), luminance(c2)].sort((a, b) => b - a);
  return (l1 + 0.05) / (l2 + 0.05);
}

function blendHex(fgHex: string, bgHex: string, alpha: number): string {
  const f = [0, 2, 4].map((i) => parseInt(fgHex.replace('#', '').slice(i, i + 2), 16));
  const b = [0, 2, 4].map((i) => parseInt(bgHex.replace('#', '').slice(i, i + 2), 16));
  const out = [0, 1, 2].map((i) => Math.round(f[i] * alpha + b[i] * (1 - alpha)));
  return `#${out.map((v) => v.toString(16).padStart(2, '0')).join('')}`;
}

function extractCssVars(block: string): Record<string, string> {
  const vars: Record<string, string> = {};
  const re = /(--[a-z0-9-]+)\s*:\s*(#[0-9a-fA-F]{6})\s*;/g;
  let m: RegExpExecArray | null;
  while ((m = re.exec(block)) !== null) {
    vars[m[1]] = m[2].toLowerCase();
  }
  return vars;
}

describe('v2.1 WCAG AA Contrast Audit (Light & Dark Themes)', () => {
  const srcDir = path.resolve(__dirname, '..');
  const css = fs.readFileSync(path.join(srcDir, 'index.css'), 'utf8');

  it('defines high-contrast light overrides for every semantic text color used across TSX views', () => {
    const lightBlockMatch = css.match(/html\[data-theme="light"\]\s*\{([\s\S]*?)\n\}/);
    expect(lightBlockMatch).not.toBeNull();
    const lightVars = extractCssVars(lightBlockMatch![1]);

    const files = [
      path.join(srcDir, 'App.tsx'),
      ...fs
        .readdirSync(path.join(srcDir, 'components'))
        .filter((f) => f.endsWith('.tsx'))
        .map((f) => path.join(srcDir, 'components', f)),
    ];

    const usedTextTokens = new Set<string>();
    const tokenRe =
      /\btext-(blue|indigo|emerald|amber|rose|sky|cyan|purple|violet|orange|slate)-(100|200|300|400|500|600)\b/g;
    for (const file of files) {
      const content = fs.readFileSync(file, 'utf8');
      let match: RegExpExecArray | null;
      while ((match = tokenRe.exec(content)) !== null) {
        usedTextTokens.add(`${match[1]}-${match[2]}`);
      }
    }

    const lightSurfaces = [
      lightVars['--ws-canvas'],
      lightVars['--ws-panel'],
      lightVars['--ws-elevated'],
      lightVars['--ws-recessed'],
      lightVars['--color-slate-800'],
      blendHex('#0ea5e9', lightVars['--ws-recessed'], 0.15),
      blendHex('#f59e0b', lightVars['--ws-panel'], 0.15),
      blendHex('#10b981', lightVars['--ws-panel'], 0.15),
      blendHex('#f43f5e', lightVars['--ws-panel'], 0.15),
    ];

    const failures: string[] = [];
    for (const token of usedTextTokens) {
      const hex = lightVars[`--color-${token}`];
      if (!hex) {
        failures.push(`Missing light-theme override for --color-${token}`);
        continue;
      }
      for (const bg of lightSurfaces) {
        const cr = contrastRatio(hex, bg);
        if (cr < 4.5) {
          failures.push(`Light contrast fail: --color-${token} (${hex}) on ${bg} = ${cr.toFixed(2)}:1`);
        }
      }
    }

    expect(failures).toEqual([]);
  });

  it('maintains WCAG AA >= 4.5:1 for solid CTA buttons and preserves dark simulation stages', () => {
    const themeBlockMatch = css.match(/@theme\s*\{([\s\S]*?)\n\}/);
    expect(themeBlockMatch).not.toBeNull();
    const themeVars = extractCssVars(themeBlockMatch![1]);

    for (const key of ['blue-600', 'indigo-600', 'emerald-600', 'sky-600', 'amber-600', 'rose-600', 'cyan-600']) {
      const bg = themeVars[`--color-${key}`];
      expect(bg).toBeTruthy();
      expect(contrastRatio('#ffffff', bg)).toBeGreaterThanOrEqual(4.5);
    }

    expect(contrastRatio(themeVars['--color-slate-500'], '#131821')).toBeGreaterThanOrEqual(4.5);
    expect(css).toContain('html[data-theme="light"] .ws-keep-white');
  });
});
