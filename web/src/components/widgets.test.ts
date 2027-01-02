// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest';
import { widgetHtml, type WidgetConfig } from './widgets';

function mountWidget(html: string): HTMLElement {
  const parser = new DOMParser();
  const parsed = parser.parseFromString(html, 'text/html');

  const executableScripts = Array.from(parsed.querySelectorAll('script')).filter(
    (s) => !s.type || s.type === 'text/javascript'
  );
  expect(executableScripts).toHaveLength(1);

  document.documentElement.lang = parsed.documentElement.lang;
  document.head.innerHTML = parsed.head.innerHTML;
  document.body.innerHTML = parsed.body.innerHTML;

  const bodyScripts = Array.from(document.body.querySelectorAll('script')).filter(
    (s) => !s.type || s.type === 'text/javascript'
  );
  const runtimeSource = bodyScripts[0]?.textContent ?? '';

  const root = document.getElementById('whysignage-app');
  if (!root) {
    throw new Error('Root widget element not found');
  }

  if (root.dataset.ready !== '1') {
    const runner = new Function('Date', 'setInterval', 'clearInterval', runtimeSource);
    runner(Date, setInterval, clearInterval);
  }

  return root;
}

function mockBrowserLocale(locale: string): void {
  vi.spyOn(window.navigator, 'language', 'get').mockReturnValue(locale);
  vi.spyOn(window.navigator, 'languages', 'get').mockReturnValue([locale]);
}

afterEach(() => {
  vi.useRealTimers();
  vi.restoreAllMocks();
  document.head.innerHTML = '';
  document.body.innerHTML = '';
  delete (window as unknown as Record<string, unknown>).__xss;
});

describe('widgetHtml validation (Italian errors, sizes, dates)', () => {
  it('rejects null/invalid configs, invalid kind, and invalid titles', () => {
    expect(() => widgetHtml(null as unknown as WidgetConfig)).toThrow(/non valida/i);
    expect(() =>
      widgetHtml({ kind: 'unknown' as WidgetConfig['kind'], title: 'Titolo' })
    ).toThrow(/Tipo di widget non valido/i);
    expect(() => widgetHtml({ kind: 'countdown', title: '   ', target: '2027-01-01T00:00:00Z' })).toThrow(
      /titolo.*obbligatorio/i
    );
    expect(() =>
      widgetHtml({
        kind: 'countdown',
        title: 'A'.repeat(121),
        target: '2027-01-01T00:00:00Z',
      })
    ).toThrow(/titolo.*120/i);
  });

  it('validates countdown ISO instants, leap years, repeat, and endText length', () => {
    expect(() => widgetHtml({ kind: 'countdown', title: 'Lancio' })).toThrow(/obbligatoria/i);
    expect(() =>
      widgetHtml({ kind: 'countdown', title: 'Lancio', target: '2027-01-01' })
    ).toThrow(/ISO 8601 assoluto/i);
    expect(() =>
      widgetHtml({ kind: 'countdown', title: 'Lancio', target: '2027-01-01T12:00:00' })
    ).toThrow(/ISO 8601 assoluto/i);
    expect(() =>
      widgetHtml({ kind: 'countdown', title: 'Lancio', target: '2027-02-29T12:00:00Z' })
    ).toThrow(/calendario o orario non validi/i);
    expect(() =>
      widgetHtml({ kind: 'countdown', title: 'Lancio', target: '2027-04-31T12:00:00Z' })
    ).toThrow(/calendario o orario non validi/i);
    expect(() =>
      widgetHtml({
        kind: 'countdown',
        title: 'Lancio',
        target: '2028-02-29T12:00:00Z',
        repeat: 'yearly' as WidgetConfig['repeat'],
      })
    ).toThrow(/ripetizione non valida/i);
    expect(() =>
      widgetHtml({
        kind: 'countdown',
        title: 'Lancio',
        target: '2028-02-29T12:00:00Z',
        endText: 'X'.repeat(161),
      })
    ).toThrow(/messaggio finale.*160/i);

    expect(() =>
      widgetHtml({
        kind: 'countdown',
        title: 'Bisestile',
        target: '2028-02-29T23:59:59+01:00',
      })
    ).not.toThrow();
  });

  it('validates clocks IANA zones count, duplicates, and format', () => {
    expect(() => widgetHtml({ kind: 'clocks', title: 'Mondo' })).toThrow(/1-6 zone IANA/i);
    expect(() => widgetHtml({ kind: 'clocks', title: 'Mondo', zones: [] })).toThrow(
      /almeno un fuso orario/i
    );
    expect(() =>
      widgetHtml({
        kind: 'clocks',
        title: 'Mondo',
        zones: [
          'Europe/Rome',
          'Europe/London',
          'America/New_York',
          'Asia/Tokyo',
          'Australia/Sydney',
          'UTC',
          'America/Chicago',
        ],
      })
    ).toThrow(/massimo 6 fusi orari/i);
    expect(() =>
      widgetHtml({ kind: 'clocks', title: 'Mondo', zones: ['Mars/Olympus'] })
    ).toThrow(/non valido/i);
    expect(() =>
      widgetHtml({ kind: 'clocks', title: 'Mondo', zones: ['+02:00'] })
    ).toThrow(/non valido/i);
    expect(() =>
      widgetHtml({ kind: 'clocks', title: 'Mondo', zones: ['Europe/Rome', 'europe/rome'] })
    ).toThrow(/duplicato/i);
  });

  it('validates celebrations lines, MM-DD dates, and size limits', () => {
    expect(() => widgetHtml({ kind: 'celebrations', title: 'Feste' })).toThrow(/obbligatoria/i);
    expect(() => widgetHtml({ kind: 'celebrations', title: 'Feste', events: '  \n\n ' })).toThrow(
      /almeno un evento/i
    );
    expect(() =>
      widgetHtml({ kind: 'celebrations', title: 'Feste', events: '01-02 senza separatore' })
    ).toThrow(/riga 1/i);
    expect(() =>
      widgetHtml({ kind: 'celebrations', title: 'Feste', events: '02-30;Mario' })
    ).toThrow(/giorno inesistente/i);
    expect(() =>
      widgetHtml({ kind: 'celebrations', title: 'Feste', events: '1-5;Mario' })
    ).toThrow(/formato MM-DD/i);
    expect(() =>
      widgetHtml({ kind: 'celebrations', title: 'Feste', events: '05-10;   ' })
    ).toThrow(/Nome evento mancante/i);
    expect(() =>
      widgetHtml({ kind: 'celebrations', title: 'Feste', events: `05-10;${'N'.repeat(101)}` })
    ).toThrow(/100 caratteri/i);

    const tooMany = Array.from({ length: 201 }, (_, idx) => `01-01;Utente ${idx}`).join('\n');
    expect(() => widgetHtml({ kind: 'celebrations', title: 'Feste', events: tooMany })).toThrow(
      /massimo 200 eventi/i
    );

    expect(() =>
      widgetHtml({ kind: 'celebrations', title: 'Feste', events: '02-29;Nato Bisestile' })
    ).not.toThrow();
  });
});

describe('self-contained HTML5 packaging & security invariants', () => {
  it('generates offline HTML5 with CSP and no external resources or dynamic code APIs', () => {
    const html = widgetHtml({
      kind: 'countdown',
      title: 'Evento Live',
      target: '2027-06-01T10:00:00Z',
    });

    expect(html.startsWith('<!DOCTYPE html>')).toBe(true);
    expect(html).toContain('Content-Security-Policy');
    expect(html).toContain("default-src 'none'");
    expect(html).toContain("connect-src 'none'");
    expect(html).not.toMatch(/https?:\/\//i);
    expect(html).not.toContain('<link');
    expect(html).not.toContain('eval(');
    expect(html).not.toContain('new Function');
    expect(html).not.toContain('innerHTML');
    expect(html).not.toContain('outerHTML');
    expect(html).not.toContain('insertAdjacentHTML');
    expect(html).not.toContain('document.write');
  });

  it('neutralizes malicious HTML/script payloads in title, endText, and celebration names', () => {
    vi.useFakeTimers();
    vi.setSystemTime(new Date(2027, 0, 2, 10, 0, 0));

    const payload = `</script><script>window.__xss=1</script><img src=x onerror="window.__xss=2">`;

    const countdownHtml = widgetHtml({
      kind: 'countdown',
      title: payload,
      target: '2026-01-01T00:00:00Z',
      endText: `<b>${payload}</b>`,
    });

    const parsedCountdown = new DOMParser().parseFromString(countdownHtml, 'text/html');
    expect(parsedCountdown.querySelectorAll('script')).toHaveLength(2);
    expect(parsedCountdown.querySelectorAll('img, iframe, svg, object, embed')).toHaveLength(0);

    const countdownRoot = mountWidget(countdownHtml);
    expect((window as unknown as Record<string, unknown>).__xss).toBeUndefined();
    expect(document.querySelectorAll('img, iframe, svg, object, embed')).toHaveLength(0);
    expect(countdownRoot.querySelector('.ws-title')?.textContent).toBe(payload);
    expect(countdownRoot.querySelector('[data-role="end-message"]')?.textContent).toBe(
      `<b>${payload}</b>`
    );

    const celebrationsHtml = widgetHtml({
      kind: 'celebrations',
      title: `Festa ${payload}`,
      events: `01-02;${payload};seconda-parte\n01-03;<svg onload="window.__xss=3">`,
    });
    const celebrationsRoot = mountWidget(celebrationsHtml);
    expect((window as unknown as Record<string, unknown>).__xss).toBeUndefined();
    expect(document.querySelectorAll('img, iframe, svg, object, embed')).toHaveLength(0);

    const allElements = Array.from(document.querySelectorAll('*'));
    for (const node of allElements) {
      for (const attr of Array.from(node.attributes)) {
        expect(attr.name.toLowerCase().startsWith('on')).toBe(false);
      }
    }

    const todayName = celebrationsRoot.querySelector(
      '[data-section="today"] .ws-event-name'
    )?.textContent;
    expect(todayName).toBe(`${payload};seconda-parte`);
    const upcomingName = celebrationsRoot.querySelector(
      '[data-section="upcoming"] .ws-event-name'
    )?.textContent;
    expect(upcomingName).toBe('<svg onload="window.__xss=3">');
  });
});

describe('countdown widget runtime in jsdom clock', () => {
  it('counts down days/hours/minutes/seconds, displays endText, and supports restart', () => {
    vi.useFakeTimers();
    mockBrowserLocale('it-IT');
    vi.setSystemTime(new Date('2027-01-02T12:00:00Z'));

    const html = widgetHtml({
      kind: 'countdown',
      title: 'Apertura Fiera',
      target: '2027-01-03T15:01:02+02:00',
      endText: 'Benvenuti in fiera!',
      repeat: 'none',
    });

    const root = mountWidget(html);
    const getUnits = () => ({
      days: root.querySelector('[data-unit-value="days"]')?.textContent,
      hours: root.querySelector('[data-unit-value="hours"]')?.textContent,
      minutes: root.querySelector('[data-unit-value="minutes"]')?.textContent,
      seconds: root.querySelector('[data-unit-value="seconds"]')?.textContent,
    });

    expect(getUnits()).toEqual({ days: '01', hours: '01', minutes: '01', seconds: '02' });
    expect(root.querySelector('[data-unit="days"] .ws-unit-label')?.textContent).toBe('Giorni');

    vi.advanceTimersByTime(2000);
    expect(getUnits()).toEqual({ days: '01', hours: '01', minutes: '01', seconds: '00' });

    vi.setSystemTime(new Date('2027-01-03T13:01:02Z'));
    vi.advanceTimersByTime(1000);

    const panel = root.querySelector('[data-widget="countdown"]');
    const endBanner = root.querySelector('[data-role="end-message"]') as HTMLElement | null;
    expect(panel?.getAttribute('data-state')).toBe('finished');
    expect(endBanner?.hidden).toBe(false);
    expect(endBanner?.textContent).toBe('Benvenuti in fiera!');
    expect(getUnits()).toEqual({ days: '00', hours: '00', minutes: '00', seconds: '00' });

    const restartBtn = root.querySelector('[data-action="restart"]') as HTMLButtonElement | null;
    expect(restartBtn).not.toBeNull();
    restartBtn?.click();

    expect(panel?.getAttribute('data-state')).toBe('running');
    expect(endBanner?.hidden).toBe(true);
    expect(getUnits()).toEqual({ days: '01', hours: '01', minutes: '01', seconds: '02' });
  });

  it('rolls over fixed daily and weekly periods automatically', () => {
    vi.useFakeTimers();
    mockBrowserLocale('en-US');
    vi.setSystemTime(new Date('2027-01-02T09:59:59Z'));

    const dailyRoot = mountWidget(
      widgetHtml({
        kind: 'countdown',
        title: 'Daily Standup',
        target: '2027-01-02T10:00:00Z',
        repeat: 'daily',
      })
    );
    expect(dailyRoot.querySelector('[data-unit-value="seconds"]')?.textContent).toBe('01');

    vi.advanceTimersByTime(1000);
    expect(dailyRoot.querySelector('[data-unit-value="days"]')?.textContent).toBe('01');
    expect(dailyRoot.querySelector('[data-unit-value="hours"]')?.textContent).toBe('00');
    expect(dailyRoot.querySelector('[data-widget="countdown"]')?.getAttribute('data-state')).toBe(
      'running'
    );

    vi.advanceTimersByTime(1000);
    expect(dailyRoot.querySelector('[data-unit-value="days"]')?.textContent).toBe('00');
    expect(dailyRoot.querySelector('[data-unit-value="hours"]')?.textContent).toBe('23');
    expect(dailyRoot.querySelector('[data-unit-value="minutes"]')?.textContent).toBe('59');
    expect(dailyRoot.querySelector('[data-unit-value="seconds"]')?.textContent).toBe('59');

    vi.setSystemTime(new Date('2027-01-02T10:00:00Z'));
    const weeklyRoot = mountWidget(
      widgetHtml({
        kind: 'countdown',
        title: 'Weekly Sync',
        target: '2027-01-02T10:00:00Z',
        repeat: 'weekly',
      })
    );
    expect(weeklyRoot.querySelector('[data-unit-value="days"]')?.textContent).toBe('07');
    expect(weeklyRoot.querySelector('[data-unit-value="hours"]')?.textContent).toBe('00');
  });
});

describe('world clocks widget runtime with DST', () => {
  it('renders accurate times, offsets, and Northern/Southern hemisphere DST', () => {
    vi.useFakeTimers();
    mockBrowserLocale('it-IT');

    const zones = ['Europe/Rome', 'America/New_York', 'Asia/Tokyo', 'Australia/Sydney'];
    const html = widgetHtml({
      kind: 'clocks',
      title: 'Sedi Internazionali',
      zones,
    });

    vi.setSystemTime(new Date('2027-01-15T12:00:00Z'));
    const winterRoot = mountWidget(html);

    const readZone = (root: HTMLElement, zone: string) => {
      const card = root.querySelector(`[data-zone="${zone}"]`);
      return {
        time: card?.querySelector('[data-role="clock-time"]')?.textContent ?? '',
        offset: card?.getAttribute('data-offset'),
        dst: card?.getAttribute('data-dst'),
        dstLabel: card?.querySelector('[data-role="tz-dst"]')?.textContent ?? '',
      };
    };

    expect(readZone(winterRoot, 'Europe/Rome')).toMatchObject({
      time: '13:00:00',
      offset: 'UTC+01:00',
      dst: 'false',
      dstLabel: 'Ora solare',
    });
    expect(readZone(winterRoot, 'America/New_York')).toMatchObject({
      time: '07:00:00',
      offset: 'UTC-05:00',
      dst: 'false',
    });
    expect(readZone(winterRoot, 'Asia/Tokyo')).toMatchObject({
      time: '21:00:00',
      offset: 'UTC+09:00',
      dst: 'false',
    });
    expect(readZone(winterRoot, 'Australia/Sydney')).toMatchObject({
      time: '23:00:00',
      offset: 'UTC+11:00',
      dst: 'true',
      dstLabel: 'Ora legale (DST)',
    });

    vi.advanceTimersByTime(5000);
    expect(readZone(winterRoot, 'Europe/Rome').time).toBe('13:00:05');

    vi.setSystemTime(new Date('2027-07-15T12:00:00Z'));
    const summerRoot = mountWidget(html);

    expect(readZone(summerRoot, 'Europe/Rome')).toMatchObject({
      time: '14:00:00',
      offset: 'UTC+02:00',
      dst: 'true',
      dstLabel: 'Ora legale (DST)',
    });
    expect(readZone(summerRoot, 'America/New_York')).toMatchObject({
      time: '08:00:00',
      offset: 'UTC-04:00',
      dst: 'true',
    });
    expect(readZone(summerRoot, 'Asia/Tokyo')).toMatchObject({
      time: '21:00:00',
      offset: 'UTC+09:00',
      dst: 'false',
    });
    expect(readZone(summerRoot, 'Australia/Sydney')).toMatchObject({
      time: '22:00:00',
      offset: 'UTC+10:00',
      dst: 'false',
    });
  });
});

describe('celebrations widget runtime in client local time', () => {
  it('separates today and upcoming celebrations and rolls over at local midnight', () => {
    vi.useFakeTimers();
    mockBrowserLocale('it-IT');
    vi.setSystemTime(new Date(2027, 0, 2, 23, 59, 58));

    const html = widgetHtml({
      kind: 'celebrations',
      title: 'Compleanni Team',
      events: [
        '01-02;Giulia Rossi',
        '01-03;Marco Bianchi',
        '02-29;Anna Bisestile',
        '01-01;Luca Verdi',
      ].join('\n'),
    });

    const root = mountWidget(html);

    const getNames = (section: 'today' | 'upcoming') =>
      Array.from(root.querySelectorAll(`[data-section="${section}"] .ws-event-name`)).map(
        (el) => el.textContent
      );

    expect(getNames('today')).toEqual(['Giulia Rossi']);
    expect(getNames('upcoming')).toEqual(['Marco Bianchi', 'Anna Bisestile', 'Luca Verdi']);

    const firstUpcoming = root.querySelector('[data-section="upcoming"] [data-event-item="upcoming"]');
    expect(firstUpcoming?.getAttribute('data-days-until')).toBe('1');

    vi.advanceTimersByTime(3000);

    expect(getNames('today')).toEqual(['Marco Bianchi']);
    expect(getNames('upcoming')).toEqual(['Anna Bisestile', 'Luca Verdi', 'Giulia Rossi']);
  });
});
