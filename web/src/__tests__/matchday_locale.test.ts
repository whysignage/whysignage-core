import { describe, expect, it } from 'vitest';
import { matchCopy } from '../matchday/copy';
import { mountPanel } from '../matchday/panel';
import markup from '../matchday/operator.html?raw';

describe('Matchday operator and scoreboard', () => {
  for (const locale of 'it en es fr de pt-PT pt-BR pl ru zh hi ja ar he'.split(' ')) {
    it('renders controls and live match data in ' + locale, () => {
      const { tr, localize } = matchCopy(locale);
      const root = document.createElement('div').attachShadow({mode:'open'});
      const panel = document.createElement('div');
      panel.innerHTML = markup;
      localize(panel);
      root.append(panel);
      expect(panel.lang).toBe(locale);
      expect(panel.dir).toBe(['ar','he'].includes(locale) ? 'rtl' : 'ltr');
      expect(panel.querySelector('h1')?.textContent).toBe(tr('Regia partita'));
      if (locale !== 'it') expect(tr('Regia partita')).not.toBe('Regia partita');
      const mounted = mountPanel(root, {tr, command: async () => { throw Error('unexpected command'); }});
      try {
        mounted.accept({rev:1,theme:{layout:'classic',homeName:'Casa',awayName:'Avvia',event:'Partita',bg:'#081627',
          fg:'#ffffff',accent:'#55e9bd',homeColor:'#1881df',awayColor:'#f74460',sponsor:'Falli',sponsorMode:'always'},
          sport:'football',period:2,phase:'live',minutes:45,clockMs:930000,elapsedMs:4472000,
          home:{score:2,fouls:5,corners:3,yellow:1,red:0},away:{score:1,fouls:4,corners:2,yellow:0,red:0}});
        expect(panel.querySelector('.period')?.textContent).toContain(tr('TEMPO'));
        expect(panel.querySelector('.stat')?.textContent).toContain(tr('Falli'));
        expect(panel.querySelector('.team-name')?.textContent).toBe('Casa');
        expect(panel.querySelector('.event')?.textContent).toBe('Partita');
        expect(panel.querySelector<HTMLSelectElement>('#sport')?.value).toBe('football');
        expect(panel.querySelector('[data-action="corners"]')?.textContent).toBe(tr('Angolo'));
      } finally { mounted.stop(); }
    });
  }
  it('resolves regional tags without losing Portuguese variants', () => {
    expect(matchCopy('pt_BR').locale).toBe('pt-BR');
    expect(matchCopy('ar-EG').locale).toBe('ar');
    expect(matchCopy('unknown').locale).toBe('en');
  });
});
