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
