import { describe, expect, it } from 'vitest';
import { DICTS } from '../i18n';

describe('Official plugin catalog', () => {
  const keys = Object.keys(DICTS.en).filter(key => key.startsWith('plugin.title.'));
  it('covers the built-in catalog and Matchday', () => {
    expect(keys).toHaveLength(39);
    expect(keys).toContain('plugin.title.matchday');
    expect(Object.keys(DICTS)).toHaveLength(14);
  });
  for (const [locale, dict] of Object.entries(DICTS)) {
    it('provides names, technical summaries and controls in ' + locale, () => {
      for (const key of [...keys, ...keys.map(k => k.replace('.title.', '.summary.')),
        ...Object.keys(DICTS.en).filter(k => k.startsWith('plugin.ui.'))]) {
        expect(dict[key]?.trim(), key).toBeTruthy();
      }
    });
  }
});

describe('Screen orientation and layout approvals', () => {
  for (const [code, dict] of Object.entries(DICTS)) {
    it('distinguishes all approval options and orientations in ' + code, () => {
      const options = ['devices.none2220', 'templateeditor.oneReviewer',
        'templateeditor.quorum2', 'templateeditor.unanimous'].map(key => dict['console.' + key]?.trim());
      expect(options.every(Boolean)).toBe(true);
      expect(new Set(options).size).toBe(4);
      expect(dict['console.easymode.portrait916']).toMatch(/9\s*[:：]\s*16/);
      expect(dict['console.easymode.landscape169']).toMatch(/16\s*[:：]\s*9/);
    });
  }
  it('uses display and approval terminology in Japanese', () => {
    expect(DICTS.ja['console.easymode.landscape169']).toContain('横向き');
    expect(DICTS.ja['console.templateeditor.quorum2']).toContain('承認');
    expect(DICTS.ja['console.devices.none2220']).toBe('なし');
  });
});

describe('Built-in panel translations', () => {
  // Technical terms and cognates intentionally shared with English.
  const shared: Record<string, string[]> = {
    de: ['qrhub.fieldName','weather.layoutLabel','weather.toggleWind','aistudio.tabStudio'],
    fr: ['radio.volume','qrhub.fieldNotes','weather.latLabel','weather.lonLabel','aistudio.tabStudio'],
    it: ['radio.volume','radio.strategyCrossfade','qrhub.fieldEmail','qrhub.vcardEmail','weather.layoutLabel','aistudio.promptLabel'],
    'pt-PT': ['radio.volume'],
    'pt-BR': ['radio.volume'],
  };
  const keys = Object.keys(DICTS.en).filter(key => /^(radio|qrhub|aistudio|weather|airport)\./.test(key));
  for (const [locale, dict] of Object.entries(DICTS)) {
    if (locale === 'en') continue;
    it('keeps interface strings localized in ' + locale, () => {
      const missing = keys.filter(key => !dict[key]?.trim() ||
        (dict[key] === DICTS.en[key] && !shared[locale]?.includes(key)));
      expect(missing).toEqual([]);
    });
  }
});
