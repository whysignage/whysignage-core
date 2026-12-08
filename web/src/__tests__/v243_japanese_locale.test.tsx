import { describe, expect, it } from 'vitest';
import { DICTS, SUPPORTED_LOCALES, normalizeLocaleCode } from '../i18n';

const JAPANESE_CHAR_RE = /[\u3040-\u30ff\u4e00-\u9faf]/;

describe('v2.43 Japanese (ja) full Web UI & locale normalization', () => {
  it('normalizes ja and ja-JP / ja_JP to ja', () => {
    expect(SUPPORTED_LOCALES.some((l) => l.code === 'ja' && l.nativeLabel === '日本語')).toBe(true);
    expect(normalizeLocaleCode('ja')).toBe('ja');
    expect(normalizeLocaleCode('ja-JP')).toBe('ja');
    expect(normalizeLocaleCode('ja_JP')).toBe('ja');
  });

  it('keeps 100% key parity for adv.eco.exportCsv & adv.eco.exportPdf across all 14 locales', () => {
    const baseKeys = Object.keys(DICTS.en).sort();
    for (const meta of SUPPORTED_LOCALES) {
      const dict = DICTS[meta.code];
      expect(Object.keys(dict).sort()).toEqual(baseKeys);
      expect(dict['adv.eco.exportCsv']?.trim().length).toBeGreaterThan(0);
      expect(dict['adv.eco.exportPdf']?.trim().length).toBeGreaterThan(0);
    }
  });

  it('translates all Store, Radio, QR Hub, Weather, Airport, AI Studio, and Ops strings into genuine Japanese while preserving Radio Granellìk', () => {
    const ja = DICTS.ja;
    const targetPrefixes = ['radio.', 'qrhub.', 'weather.', 'airport.', 'aistudio.'];
    for (const [k, v] of Object.entries(ja)) {
      if (
        k === 'store.title' ||
        k === 'ops.sheets.sourceUrl' ||
        k === 'adv.tabs.scan' ||
        k === 'adv.eco.exportCsv' ||
        k === 'adv.eco.exportPdf' ||
        targetPrefixes.some((p) => k.startsWith(p))
      ) {
        expect(JAPANESE_CHAR_RE.test(v), `key "${k}" must contain Japanese characters, got "${v}"`).toBe(true);
      }
    }

    expect(ja['radio.presetGranellik']).toContain('Radio Granellìk');
    expect(ja['radio.granellikPresetApplied']).toContain('Radio Granellìk');
  });
});
