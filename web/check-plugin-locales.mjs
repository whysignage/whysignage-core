// Run with node web/check-plugin-locales.mjs from a checkout containing both packages.
import { readFileSync } from 'node:fs';
import { strict as assert } from 'node:assert';
const json = path => JSON.parse(readFileSync(new URL(path, import.meta.url), 'utf8'));
const server = lang => json('../server/internal/pluginstore/locales/' + lang + '.json');
const base = server('en');
for (const lang of 'it en es fr de pt-PT pt-BR pl ru zh hi ja ar he'.split(' ')) {
  const ui = json('./src/i18n/' + lang + '.json');
  const dictionary = server(lang);
  for (const [field, prefix] of [['titles','plugin.title.'],['details','plugin.summary.']]) {
    const expected = Object.keys(base[field]).sort();
    assert.deepEqual(Object.keys(dictionary[field]).sort(),expected);
    assert.deepEqual(Object.keys(ui).filter(k=>k.startsWith(prefix)).map(k=>k.slice(prefix.length)).sort(),expected);
    for (const slug of expected) {
      assert.equal(ui[prefix + slug], dictionary[field][slug], lang + ' ' + prefix + slug);
    }
  }
  for (const key of Object.keys(base.labels)) assert.ok(dictionary.labels[key]?.trim(), lang + ' ' + key);
}
