export interface WidgetConfig {
  kind: 'countdown' | 'clocks' | 'celebrations';
  title: string;
  target?: string;
  endText?: string;
  zones?: string[];
  events?: string;
  repeat?: 'none' | 'daily' | 'weekly';
}

interface ValidatedCountdownPayload {
  readonly kind: 'countdown';
  readonly title: string;
  readonly targetMs: number;
  readonly targetIso: string;
  readonly repeat: 'none' | 'daily' | 'weekly';
  readonly endText: string;
}

interface ValidatedClocksPayload {
  readonly kind: 'clocks';
  readonly title: string;
  readonly zones: readonly string[];
}

interface ValidatedCelebrationItem {
  readonly month: number;
  readonly day: number;
  readonly name: string;
}

interface ValidatedCelebrationsPayload {
  readonly kind: 'celebrations';
  readonly title: string;
  readonly events: readonly ValidatedCelebrationItem[];
}

type ValidatedPayload =
  | ValidatedCountdownPayload
  | ValidatedClocksPayload
  | ValidatedCelebrationsPayload;

const MAX_TITLE_LENGTH = 120;
const MAX_TARGET_LENGTH = 64;
const MAX_END_TEXT_LENGTH = 160;
const MAX_ZONES_COUNT = 6;
const MAX_ZONE_LENGTH = 64;
const MAX_EVENTS_CHARS = 20_000;
const MAX_EVENTS_COUNT = 200;
const MAX_EVENT_NAME_LENGTH = 100;

const ISO_INSTANT_RE =
  /^(\d{4})-(\d{2})-(\d{2})T(\d{2}):(\d{2})(?::(\d{2})(?:\.(\d{1,9}))?)?(Z|z|([+-])(\d{2}):?(\d{2}))$/;
const IANA_ZONE_RE = /^(?:UTC|GMT|[A-Za-z_]+(?:\/[A-Za-z0-9_+-]+){1,2})$/;
const EVENT_DATE_RE = /^(\d{2})-(\d{2})$/;

function isLeapYear(year: number): boolean {
  return (year % 4 === 0 && year % 100 !== 0) || year % 400 === 0;
}

function daysInMonth(year: number, month: number): number {
  switch (month) {
    case 2:
      return isLeapYear(year) ? 29 : 28;
    case 4:
    case 6:
    case 9:
    case 11:
      return 30;
    default:
      return 31;
  }
}

function maxDaysInMonthWithoutYear(month: number): number {
  switch (month) {
    case 2:
      return 29;
    case 4:
    case 6:
    case 9:
    case 11:
      return 30;
    default:
      return 31;
  }
}

function validateTitle(raw: unknown): string {
  if (typeof raw !== 'string') {
    throw new Error('Il titolo del widget è obbligatorio.');
  }
  const trimmed = raw.trim();
  if (trimmed.length === 0) {
    throw new Error('Il titolo del widget è obbligatorio.');
  }
  if (trimmed.length > MAX_TITLE_LENGTH) {
    throw new Error(`Il titolo del widget supera il limite massimo di ${MAX_TITLE_LENGTH} caratteri.`);
  }
  return trimmed;
}

function parseAbsoluteIsoInstant(raw: unknown): { targetMs: number; targetIso: string } {
  if (typeof raw !== 'string') {
    throw new Error('La data di destinazione (target) è obbligatoria per il countdown.');
  }
  const trimmed = raw.trim();
  if (trimmed.length === 0) {
    throw new Error('La data di destinazione (target) è obbligatoria per il countdown.');
  }
  if (trimmed.length > MAX_TARGET_LENGTH) {
    throw new Error(`La data di destinazione supera il limite massimo di ${MAX_TARGET_LENGTH} caratteri.`);
  }
  const match = ISO_INSTANT_RE.exec(trimmed);
  if (!match) {
    throw new Error(
      'La data di destinazione deve essere un istante ISO 8601 assoluto valido (es. 2027-12-31T23:59:59Z).'
    );
  }

  const year = Number(match[1]);
  const month = Number(match[2]);
  const day = Number(match[3]);
  const hour = Number(match[4]);
  const minute = Number(match[5]);
  const second = match[6] !== undefined ? Number(match[6]) : 0;
  const frac = match[7] ?? '';
  const tzRaw = match[8] ?? '';
  const tzSign = match[9];
  const tzHour = match[10] !== undefined ? Number(match[10]) : 0;
  const tzMinute = match[11] !== undefined ? Number(match[11]) : 0;

  if (
    year < 1970 ||
    year > 9999 ||
    month < 1 ||
    month > 12 ||
    day < 1 ||
    day > daysInMonth(year, month) ||
    hour > 23 ||
    minute > 59 ||
    second > 59
  ) {
    throw new Error('La data di destinazione contiene valori di calendario o orario non validi.');
  }

  let offsetMs = 0;
  if (tzRaw !== 'Z' && tzRaw !== 'z') {
    if (tzHour > 23 || tzMinute > 59) {
      throw new Error('Il fuso orario della data di destinazione non è valido.');
    }
    const sign = tzSign === '-' ? -1 : 1;
    offsetMs = sign * (tzHour * 60 + tzMinute) * 60_000;
  }

  const millis = frac.length > 0 ? Number(frac.slice(0, 3).padEnd(3, '0')) : 0;
  const targetMs = Date.UTC(year, month - 1, day, hour, minute, second, millis) - offsetMs;
  if (!Number.isFinite(targetMs)) {
    throw new Error('La data di destinazione non è rappresentabile come istante valido.');
  }

  return {
    targetMs,
    targetIso: new Date(targetMs).toISOString(),
  };
}

function validateCountdown(c: WidgetConfig, title: string): ValidatedCountdownPayload {
  const { targetMs, targetIso } = parseAbsoluteIsoInstant(c.target);

  const repeatRaw: unknown = c.repeat === undefined ? 'none' : c.repeat;
  if (repeatRaw !== 'none' && repeatRaw !== 'daily' && repeatRaw !== 'weekly') {
    throw new Error('Modalità di ripetizione non valida: usare none, daily o weekly.');
  }

  let endText = '';
  if (c.endText !== undefined) {
    if (typeof c.endText !== 'string') {
      throw new Error('Il messaggio finale deve essere una stringa.');
    }
    const trimmedEnd = c.endText.trim();
    if (trimmedEnd.length > MAX_END_TEXT_LENGTH) {
      throw new Error(
        `Il messaggio finale supera il limite massimo di ${MAX_END_TEXT_LENGTH} caratteri.`
      );
    }
    endText = trimmedEnd;
  }

  return {
    kind: 'countdown',
    title,
    targetMs,
    targetIso,
    repeat: repeatRaw,
    endText,
  };
}

function validateClocks(c: WidgetConfig, title: string): ValidatedClocksPayload {
  if (!Array.isArray(c.zones)) {
    throw new Error('I fusi orari devono essere un elenco di 1-6 zone IANA.');
  }
  if (c.zones.length < 1) {
    throw new Error('Specificare almeno un fuso orario IANA (da 1 a 6).');
  }
  if (c.zones.length > MAX_ZONES_COUNT) {
    throw new Error(`Sono consentiti al massimo ${MAX_ZONES_COUNT} fusi orari IANA.`);
  }

  const seen = new Set<string>();
  const validatedZones: string[] = [];

  for (const rawZone of c.zones) {
    if (typeof rawZone !== 'string') {
      throw new Error('Ogni fuso orario IANA deve essere una stringa non vuota valida.');
    }
    const zone = rawZone.trim();
    if (zone.length === 0 || zone.length > MAX_ZONE_LENGTH) {
      throw new Error('Ogni fuso orario IANA deve essere una stringa non vuota valida.');
    }
    if (!IANA_ZONE_RE.test(zone)) {
      throw new Error(`Fuso orario IANA non valido: ${zone}.`);
    }
    try {
      new Intl.DateTimeFormat('en-US', { timeZone: zone });
    } catch {
      throw new Error(`Fuso orario IANA non valido: ${zone}.`);
    }
    const key = zone.toLowerCase();
    if (seen.has(key)) {
      throw new Error(`Fuso orario IANA duplicato: ${zone}.`);
    }
    seen.add(key);
    validatedZones.push(zone);
  }

  return {
    kind: 'clocks',
    title,
    zones: validatedZones,
  };
}

function validateCelebrations(c: WidgetConfig, title: string): ValidatedCelebrationsPayload {
  if (typeof c.events !== 'string') {
    throw new Error('La lista degli eventi è obbligatoria nel formato MM-DD;Nome.');
  }
  if (c.events.length > MAX_EVENTS_CHARS) {
    throw new Error(
      `Il testo degli eventi supera la dimensione massima di ${MAX_EVENTS_CHARS} caratteri.`
    );
  }

  const lines = c.events.split(/\r?\n/);
  const items: ValidatedCelebrationItem[] = [];

  for (let i = 0; i < lines.length; i += 1) {
    const rawLine = lines[i] ?? '';
    const line = rawLine.trim();
    if (line.length === 0) {
      continue;
    }
    const lineNo = i + 1;
    const sepIndex = line.indexOf(';');
    if (sepIndex === -1) {
      throw new Error(`Formato evento non valido alla riga ${lineNo}: usare MM-DD;Nome.`);
    }

    const datePart = line.slice(0, sepIndex).trim();
    const namePart = line.slice(sepIndex + 1).trim();

    const dateMatch = EVENT_DATE_RE.exec(datePart);
    if (!dateMatch) {
      throw new Error(`Data evento non valida alla riga ${lineNo}: usare il formato MM-DD.`);
    }
    const month = Number(dateMatch[1]);
    const day = Number(dateMatch[2]);
    if (month < 1 || month > 12 || day < 1 || day > maxDaysInMonthWithoutYear(month)) {
      throw new Error(`Data evento non valida alla riga ${lineNo}: giorno inesistente.`);
    }

    if (namePart.length === 0) {
      throw new Error(`Nome evento mancante alla riga ${lineNo}.`);
    }
    if (namePart.length > MAX_EVENT_NAME_LENGTH) {
      throw new Error(
        `Il nome evento alla riga ${lineNo} supera il limite massimo di ${MAX_EVENT_NAME_LENGTH} caratteri.`
      );
    }

    items.push({ month, day, name: namePart });
    if (items.length > MAX_EVENTS_COUNT) {
      throw new Error(`Sono consentiti al massimo ${MAX_EVENTS_COUNT} eventi.`);
    }
  }

  if (items.length === 0) {
    throw new Error('Inserire almeno un evento nel formato MM-DD;Nome.');
  }

  return {
    kind: 'celebrations',
    title,
    events: items,
  };
}

function validateConfig(c: WidgetConfig): ValidatedPayload {
  if (typeof c !== 'object' || c === null) {
    throw new Error('Configurazione widget non valida.');
  }

  const title = validateTitle(c.title);

  switch (c.kind) {
    case 'countdown':
      return validateCountdown(c, title);
    case 'clocks':
      return validateClocks(c, title);
    case 'celebrations':
      return validateCelebrations(c, title);
    default:
      throw new Error(
        'Tipo di widget non valido: sono ammessi countdown, clocks o celebrations.'
      );
  }
}

function escapeHtml(value: string): string {
  return value
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;')
    .replace(/'/g, '&#39;');
}

function serializeJsonForHtml(value: unknown): string {
  return JSON.stringify(value)
    .replace(/</g, '\\u003c')
    .replace(/>/g, '\\u003e')
    .replace(/&/g, '\\u0026')
    .replace(/\u2028/g, '\\u2028')
    .replace(/\u2029/g, '\\u2029');
}

const WIDGET_CSS = `
:root {
  color-scheme: dark;
  --bg-top: #0b1326;
  --bg-bottom: #050914;
  --surface: rgba(15, 23, 42, 0.78);
  --surface-strong: rgba(30, 41, 59, 0.86);
  --border: rgba(148, 163, 184, 0.2);
  --text: #f8fafc;
  --muted: #94a3b8;
  --accent: #38bdf8;
  --accent-soft: rgba(56, 189, 248, 0.16);
  --gold: #fbbf24;
  --gold-soft: rgba(251, 191, 36, 0.16);
  --emerald: #34d399;
  --emerald-soft: rgba(52, 211, 153, 0.16);
  --radius: 20px;
  --shadow: 0 24px 60px rgba(2, 6, 23, 0.55);
}

*,
*::before,
*::after {
  box-sizing: border-box;
}

html,
body {
  margin: 0;
  padding: 0;
  width: 100%;
  min-height: 100vh;
  min-height: 100dvh;
  font-family: system-ui, -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, Helvetica, Arial, sans-serif;
  color: var(--text);
  background:
    radial-gradient(circle at 18% 15%, rgba(56, 189, 248, 0.16), transparent 44%),
    radial-gradient(circle at 82% 85%, rgba(129, 140, 248, 0.16), transparent 48%),
    linear-gradient(160deg, var(--bg-top) 0%, var(--bg-bottom) 100%);
  -webkit-font-smoothing: antialiased;
}

.ws-shell {
  min-height: 100vh;
  min-height: 100dvh;
  width: 100%;
  padding: clamp(1rem, 3.2vw, 3rem);
  display: flex;
  flex-direction: column;
  justify-content: center;
  align-items: center;
}

.ws-panel {
  width: 100%;
  max-width: 1280px;
  background: var(--surface);
  border: 1px solid var(--border);
  border-radius: calc(var(--radius) + 6px);
  box-shadow: var(--shadow);
  padding: clamp(1.25rem, 3.2vw, 2.75rem);
  display: flex;
  flex-direction: column;
  gap: clamp(1.25rem, 2.5vw, 2rem);
}

.ws-header {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 0.75rem 1.25rem;
  border-bottom: 1px solid var(--border);
  padding-bottom: clamp(0.85rem, 1.8vw, 1.25rem);
}

.ws-title {
  margin: 0;
  font-size: clamp(1.4rem, 3.2vw, 2.65rem);
  font-weight: 700;
  letter-spacing: -0.02em;
  line-height: 1.15;
  overflow-wrap: anywhere;
}

.ws-meta-row {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 0.65rem;
}

.ws-pill {
  display: inline-flex;
  align-items: center;
  gap: 0.4rem;
  padding: 0.4rem 0.85rem;
  border-radius: 999px;
  font-size: clamp(0.8rem, 1.25vw, 0.98rem);
  font-weight: 600;
  background: var(--accent-soft);
  color: var(--accent);
  border: 1px solid rgba(56, 189, 248, 0.3);
  font-variant-numeric: tabular-nums;
}

.ws-pill-muted {
  background: rgba(148, 163, 184, 0.12);
  color: var(--muted);
  border-color: rgba(148, 163, 184, 0.24);
}

.ws-pill-dst {
  background: var(--emerald-soft);
  color: var(--emerald);
  border-color: rgba(52, 211, 153, 0.32);
}

.ws-pill-gold {
  background: var(--gold-soft);
  color: var(--gold);
  border-color: rgba(251, 191, 36, 0.36);
}

.ws-btn {
  appearance: none;
  border: 1px solid rgba(56, 189, 248, 0.42);
  background: rgba(56, 189, 248, 0.14);
  color: var(--text);
  border-radius: 999px;
  padding: 0.5rem 1.1rem;
  font-size: clamp(0.85rem, 1.2vw, 1rem);
  font-weight: 600;
  cursor: pointer;
  transition: background-color 160ms ease, transform 160ms ease, border-color 160ms ease;
}

.ws-btn:hover {
  background: rgba(56, 189, 248, 0.26);
  border-color: var(--accent);
}

.ws-btn:active {
  transform: scale(0.98);
}

.ws-btn:focus-visible {
  outline: 2px solid var(--accent);
  outline-offset: 2px;
}

.ws-countdown-grid {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: clamp(0.75rem, 2vw, 1.5rem);
}

.ws-unit-card {
  background: var(--surface-strong);
  border: 1px solid var(--border);
  border-radius: var(--radius);
  padding: clamp(1rem, 2.8vw, 2.25rem) clamp(0.75rem, 1.5vw, 1.25rem);
  text-align: center;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 0.5rem;
}

.ws-unit-value {
  font-size: clamp(2.4rem, 7vw, 5.5rem);
  font-weight: 800;
  line-height: 1;
  letter-spacing: -0.03em;
  font-variant-numeric: tabular-nums;
  color: var(--text);
}

.ws-unit-label {
  font-size: clamp(0.78rem, 1.35vw, 1.05rem);
  font-weight: 600;
  text-transform: uppercase;
  letter-spacing: 0.12em;
  color: var(--muted);
}

.ws-end-banner {
  padding: clamp(1rem, 2.4vw, 1.75rem);
  border-radius: var(--radius);
  background: var(--gold-soft);
  border: 1px solid rgba(251, 191, 36, 0.42);
  color: var(--gold);
  text-align: center;
  font-size: clamp(1.2rem, 2.6vw, 2rem);
  font-weight: 700;
  overflow-wrap: anywhere;
}

.ws-end-banner[hidden] {
  display: none;
}

.ws-clocks-grid {
  display: grid;
  gap: clamp(0.85rem, 2vw, 1.5rem);
  grid-template-columns: repeat(3, minmax(0, 1fr));
}

.ws-clocks-grid[data-count="1"] {
  grid-template-columns: minmax(0, 1fr);
}

.ws-clocks-grid[data-count="2"],
.ws-clocks-grid[data-count="4"] {
  grid-template-columns: repeat(2, minmax(0, 1fr));
}

.ws-clock-card {
  background: var(--surface-strong);
  border: 1px solid var(--border);
  border-radius: var(--radius);
  padding: clamp(1.1rem, 2.4vw, 2rem);
  display: flex;
  flex-direction: column;
  gap: 0.75rem;
}

.ws-clock-top {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 0.75rem;
}

.ws-clock-city {
  font-size: clamp(1.1rem, 2vw, 1.6rem);
  font-weight: 700;
  line-height: 1.2;
}

.ws-clock-zone {
  font-size: clamp(0.75rem, 1.1vw, 0.9rem);
  color: var(--muted);
  margin-top: 0.2rem;
}

.ws-clock-time {
  font-size: clamp(2rem, 4.6vw, 3.6rem);
  font-weight: 800;
  line-height: 1.05;
  letter-spacing: -0.02em;
  font-variant-numeric: tabular-nums;
}

.ws-clocks-grid[data-count="1"] .ws-clock-time {
  font-size: clamp(3rem, 8vw, 6rem);
}

.ws-clock-date {
  font-size: clamp(0.9rem, 1.45vw, 1.15rem);
  color: #cbd5e1;
  text-transform: capitalize;
}

.ws-clock-badges {
  display: flex;
  flex-wrap: wrap;
  gap: 0.45rem;
  margin-top: auto;
}

.ws-celebrations-grid {
  display: grid;
  grid-template-columns: minmax(0, 1fr) minmax(0, 1.15fr);
  gap: clamp(1rem, 2.4vw, 1.75rem);
}

.ws-section-card {
  background: var(--surface-strong);
  border: 1px solid var(--border);
  border-radius: var(--radius);
  padding: clamp(1rem, 2.2vw, 1.65rem);
  display: flex;
  flex-direction: column;
  gap: 1rem;
}

.ws-section-card[data-section="today"] {
  border-color: rgba(251, 191, 36, 0.34);
  background:
    linear-gradient(155deg, rgba(251, 191, 36, 0.1) 0%, rgba(30, 41, 59, 0.88) 65%);
}

.ws-section-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 0.75rem;
}

.ws-section-title {
  margin: 0;
  font-size: clamp(1rem, 1.75vw, 1.35rem);
  font-weight: 700;
}

.ws-event-list {
  list-style: none;
  margin: 0;
  padding: 0;
  display: flex;
  flex-direction: column;
  gap: 0.65rem;
}

.ws-event-item {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 0.85rem;
  padding: 0.85rem 1rem;
  border-radius: 14px;
  background: rgba(15, 23, 42, 0.66);
  border: 1px solid rgba(148, 163, 184, 0.16);
}

.ws-event-item-today {
  border-color: rgba(251, 191, 36, 0.42);
  background: rgba(251, 191, 36, 0.1);
}

.ws-event-name {
  font-size: clamp(1rem, 1.6vw, 1.25rem);
  font-weight: 700;
  overflow-wrap: anywhere;
}

.ws-event-meta {
  display: flex;
  flex-direction: column;
  align-items: flex-end;
  gap: 0.2rem;
  flex-shrink: 0;
  text-align: right;
}

.ws-event-date {
  font-size: clamp(0.85rem, 1.25vw, 1rem);
  font-weight: 600;
  color: #e2e8f0;
  font-variant-numeric: tabular-nums;
}

.ws-event-rel {
  font-size: clamp(0.75rem, 1.05vw, 0.88rem);
  color: var(--accent);
}

.ws-empty {
  margin: 0;
  padding: 1.15rem;
  border-radius: 14px;
  background: rgba(15, 23, 42, 0.45);
  color: var(--muted);
  font-size: clamp(0.9rem, 1.3vw, 1.05rem);
  text-align: center;
}

@media (max-width: 860px) {
  .ws-clocks-grid,
  .ws-clocks-grid[data-count="2"],
  .ws-clocks-grid[data-count="4"] {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }

  .ws-celebrations-grid {
    grid-template-columns: minmax(0, 1fr);
  }
}

@media (max-width: 600px) {
  .ws-countdown-grid {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }

  .ws-clocks-grid,
  .ws-clocks-grid[data-count="2"],
  .ws-clocks-grid[data-count="4"] {
    grid-template-columns: minmax(0, 1fr);
  }
}

@media (prefers-reduced-motion: reduce) {
  *,
  *::before,
  *::after {
    transition: none !important;
    animation: none !important;
  }
}
`.trim();

const RUNTIME_SCRIPT = `
(function () {
  'use strict';

  var DAY_MS = 86400000;
  var WEEK_MS = 604800000;
  var MAX_UPCOMING_VISIBLE = 24;

  var DICT = {
    it: {
      days: 'Giorni',
      hours: 'Ore',
      minutes: 'Minuti',
      seconds: 'Secondi',
      restart: 'Riavvia',
      ended: 'Tempo scaduto',
      repeatDaily: 'Ripetizione giornaliera',
      repeatWeekly: 'Ripetizione settimanale',
      targetLabel: 'Scadenza',
      dstOn: 'Ora legale (DST)',
      dstOff: 'Ora solare',
      today: 'Oggi',
      upcoming: 'In arrivo',
      noToday: 'Nessuna ricorrenza oggi',
      noUpcoming: 'Nessuna ricorrenza in programma',
      localTime: 'Ora locale'
    },
    en: {
      days: 'Days',
      hours: 'Hours',
      minutes: 'Minutes',
      seconds: 'Seconds',
      restart: 'Restart',
      ended: 'Time is up',
      repeatDaily: 'Daily repeat',
      repeatWeekly: 'Weekly repeat',
      targetLabel: 'Target',
      dstOn: 'DST active',
      dstOff: 'Standard time',
      today: 'Today',
      upcoming: 'Upcoming',
      noToday: 'No celebrations today',
      noUpcoming: 'No upcoming celebrations',
      localTime: 'Local time'
    },
    es: {
      days: 'Días',
      hours: 'Horas',
      minutes: 'Minutos',
      seconds: 'Segundos',
      restart: 'Reiniciar',
      ended: 'Tiempo finalizado',
      repeatDaily: 'Repetición diaria',
      repeatWeekly: 'Repetición semanal',
      targetLabel: 'Objetivo',
      dstOn: 'Horario de verano (DST)',
      dstOff: 'Hora estándar',
      today: 'Hoy',
      upcoming: 'Próximos',
      noToday: 'Sin celebraciones hoy',
      noUpcoming: 'Sin celebraciones próximas',
      localTime: 'Hora local'
    },
    fr: {
      days: 'Jours',
      hours: 'Heures',
      minutes: 'Minutes',
      seconds: 'Secondes',
      restart: 'Redémarrer',
      ended: 'Temps écoulé',
      repeatDaily: 'Répétition quotidienne',
      repeatWeekly: 'Répétition hebdomadaire',
      targetLabel: 'Échéance',
      dstOn: 'Heure d’été (DST)',
      dstOff: 'Heure standard',
      today: 'Aujourd’hui',
      upcoming: 'À venir',
      noToday: 'Aucune célébration aujourd’hui',
      noUpcoming: 'Aucune célébration à venir',
      localTime: 'Heure locale'
    },
    de: {
      days: 'Tage',
      hours: 'Stunden',
      minutes: 'Minuten',
      seconds: 'Sekunden',
      restart: 'Neu starten',
      ended: 'Zeit abgelaufen',
      repeatDaily: 'Tägliche Wiederholung',
      repeatWeekly: 'Wöchentliche Wiederholung',
      targetLabel: 'Ziel',
      dstOn: 'Sommerzeit (DST)',
      dstOff: 'Normalzeit',
      today: 'Heute',
      upcoming: 'Demnächst',
      noToday: 'Heute keine Anlässe',
      noUpcoming: 'Keine bevorstehenden Anlässe',
      localTime: 'Ortszeit'
    }
  };

  function resolveLocale() {
    try {
      var candidate =
        (navigator.languages && navigator.languages[0]) || navigator.language || 'it-IT';
      if (typeof Intl.getCanonicalLocales === 'function') {
        var canonical = Intl.getCanonicalLocales(candidate);
        if (canonical && canonical[0]) {
          return canonical[0];
        }
      }
      return candidate;
    } catch (_err) {
      return 'it-IT';
    }
  }

  function resolveMessages(locale) {
    var lang = String(locale || 'en').toLowerCase().split('-')[0];
    return DICT[lang] || DICT.en;
  }

  function el(tag, className, text) {
    var node = document.createElement(tag);
    if (className) {
      node.className = className;
    }
    if (text !== undefined) {
      node.textContent = text;
    }
    return node;
  }

  function clearNode(node) {
    while (node.firstChild) {
      node.removeChild(node.firstChild);
    }
  }

  function isLeapYear(year) {
    return (year % 4 === 0 && year % 100 !== 0) || year % 400 === 0;
  }

  function pad2(n) {
    return String(n).padStart(2, '0');
  }

  function registerInterval(root, fn, ms) {
    var timerId = window.setInterval(function () {
      if (!root.isConnected) {
        window.clearInterval(timerId);
        return;
      }
      fn();
    }, ms);
    window.addEventListener(
      'pagehide',
      function () {
        window.clearInterval(timerId);
      },
      { once: true }
    );
    return timerId;
  }

  function formatDateTimeSafe(locale, date, options) {
    try {
      return new Intl.DateTimeFormat(locale, options).format(date);
    } catch (_err) {
      return date.toISOString();
    }
  }

  function computeEffectiveTarget(baseTargetMs, nowMs, periodMs) {
    if (periodMs > 0 && nowMs >= baseTargetMs) {
      var steps = Math.floor((nowMs - baseTargetMs) / periodMs) + 1;
      return baseTargetMs + steps * periodMs;
    }
    return baseTargetMs;
  }

  function mountCountdown(root, cfg, locale, t) {
    var periodMs =
      cfg.repeat === 'daily' ? DAY_MS : cfg.repeat === 'weekly' ? WEEK_MS : 0;
    var mountMs = Date.now();
    var initialTargetMs = Number(cfg.targetMs);
    var initialEffectiveMs = computeEffectiveTarget(initialTargetMs, mountMs, periodMs);
    var initialDurationMs = Math.max(0, initialEffectiveMs - mountMs);
    var activeTargetMs = initialTargetMs;

    var panel = el('section', 'ws-panel');
    panel.setAttribute('data-widget', 'countdown');
    panel.setAttribute('data-state', 'running');

    var header = el('header', 'ws-header');
    var titleEl = el('h1', 'ws-title', cfg.title);
    var metaRow = el('div', 'ws-meta-row');

    var targetPill = el('span', 'ws-pill ws-pill-muted');
    targetPill.setAttribute('data-role', 'target-label');
    metaRow.appendChild(targetPill);

    if (periodMs > 0) {
      var repeatPill = el(
        'span',
        'ws-pill',
        cfg.repeat === 'daily' ? t.repeatDaily : t.repeatWeekly
      );
      repeatPill.setAttribute('data-role', 'repeat-badge');
      metaRow.appendChild(repeatPill);
    }

    var restartBtn = el('button', 'ws-btn', t.restart);
    restartBtn.type = 'button';
    restartBtn.setAttribute('data-action', 'restart');
    metaRow.appendChild(restartBtn);

    header.appendChild(titleEl);
    header.appendChild(metaRow);
    panel.appendChild(header);

    var grid = el('div', 'ws-countdown-grid');
    grid.setAttribute('role', 'timer');
    grid.setAttribute('aria-live', 'polite');

    var units = [
      { key: 'days', label: t.days },
      { key: 'hours', label: t.hours },
      { key: 'minutes', label: t.minutes },
      { key: 'seconds', label: t.seconds }
    ];
    var valueNodes = {};

    for (var i = 0; i < units.length; i += 1) {
      var unit = units[i];
      var card = el('div', 'ws-unit-card');
      card.setAttribute('data-unit', unit.key);
      var valNode = el('div', 'ws-unit-value', '00');
      valNode.setAttribute('data-unit-value', unit.key);
      var lblNode = el('div', 'ws-unit-label', unit.label);
      card.appendChild(valNode);
      card.appendChild(lblNode);
      grid.appendChild(card);
      valueNodes[unit.key] = valNode;
    }

    panel.appendChild(grid);

    var endBanner = el('div', 'ws-end-banner', cfg.endText || t.ended);
    endBanner.setAttribute('data-role', 'end-message');
    endBanner.hidden = true;
    panel.appendChild(endBanner);

    clearNode(root);
    root.appendChild(panel);

    function render() {
      var nowMs = Date.now();
      var effectiveTargetMs = computeEffectiveTarget(activeTargetMs, nowMs, periodMs);
      var remainingMs = effectiveTargetMs - nowMs;

      var targetFormatted = formatDateTimeSafe(locale, new Date(effectiveTargetMs), {
        dateStyle: 'medium',
        timeStyle: 'short'
      });
      targetPill.textContent = t.targetLabel + ': ' + targetFormatted;

      if (periodMs === 0 && remainingMs <= 0) {
        valueNodes.days.textContent = '00';
        valueNodes.hours.textContent = '00';
        valueNodes.minutes.textContent = '00';
        valueNodes.seconds.textContent = '00';
        panel.setAttribute('data-state', 'finished');
        endBanner.hidden = false;
        return;
      }

      var safeRemaining = remainingMs > 0 ? remainingMs : 0;
      var totalSeconds = safeRemaining === 0 ? 0 : Math.ceil(safeRemaining / 1000);
      var days = Math.floor(totalSeconds / 86400);
      var hours = Math.floor((totalSeconds % 86400) / 3600);
      var minutes = Math.floor((totalSeconds % 3600) / 60);
      var seconds = totalSeconds % 60;

      valueNodes.days.textContent = days >= 100 ? String(days) : pad2(days);
      valueNodes.hours.textContent = pad2(hours);
      valueNodes.minutes.textContent = pad2(minutes);
      valueNodes.seconds.textContent = pad2(seconds);
      panel.setAttribute('data-state', 'running');
      endBanner.hidden = true;
    }

    restartBtn.addEventListener('click', function () {
      var nowMs = Date.now();
      if (initialDurationMs > 0) {
        activeTargetMs = nowMs + initialDurationMs;
      } else if (periodMs > 0) {
        activeTargetMs = nowMs + periodMs;
      } else {
        activeTargetMs = initialTargetMs;
      }
      render();
    });

    render();
    registerInterval(root, render, 1000);
  }

  function getZoneOffsetMinutes(zone, date) {
    var fmt = new Intl.DateTimeFormat('en-US', {
      timeZone: zone,
      year: 'numeric',
      month: '2-digit',
      day: '2-digit',
      hour: '2-digit',
      minute: '2-digit',
      second: '2-digit',
      hourCycle: 'h23'
    });
    var parts = fmt.formatToParts(date);
    var map = {};
    for (var i = 0; i < parts.length; i += 1) {
      map[parts[i].type] = parts[i].value;
    }
    var hour = Number(map.hour);
    if (hour === 24) {
      hour = 0;
    }
    var asUtc = Date.UTC(
      Number(map.year),
      Number(map.month) - 1,
      Number(map.day),
      hour,
      Number(map.minute),
      Number(map.second)
    );
    var actualUtc = Date.UTC(
      date.getUTCFullYear(),
      date.getUTCMonth(),
      date.getUTCDate(),
      date.getUTCHours(),
      date.getUTCMinutes(),
      date.getUTCSeconds()
    );
    return Math.round((asUtc - actualUtc) / 60000);
  }

  function formatUtcOffset(mins) {
    var sign = mins >= 0 ? '+' : '-';
    var abs = Math.abs(mins);
    var h = pad2(Math.floor(abs / 60));
    var m = pad2(abs % 60);
    return 'UTC' + sign + h + ':' + m;
  }

  function getZoneShortName(zone, date, locale) {
    try {
      var parts = new Intl.DateTimeFormat(locale, {
        timeZone: zone,
        timeZoneName: 'short'
      }).formatToParts(date);
      for (var i = 0; i < parts.length; i += 1) {
        if (parts[i].type === 'timeZoneName') {
          return parts[i].value;
        }
      }
    } catch (_err) {
      return '';
    }
    return '';
  }

  function formatZoneCity(zone) {
    var parts = zone.split('/');
    var leaf = parts[parts.length - 1] || zone;
    return leaf.replace(/_/g, ' ');
  }

  function mountClocks(root, cfg, locale, t) {
    var panel = el('section', 'ws-panel');
    panel.setAttribute('data-widget', 'clocks');

    var header = el('header', 'ws-header');
    header.appendChild(el('h1', 'ws-title', cfg.title));
    panel.appendChild(header);

    var grid = el('div', 'ws-clocks-grid');
    grid.setAttribute('data-count', String(cfg.zones.length));
    panel.appendChild(grid);

    var rows = [];
    for (var i = 0; i < cfg.zones.length; i += 1) {
      var zone = cfg.zones[i];
      var card = el('article', 'ws-clock-card');
      card.setAttribute('data-zone', zone);

      var top = el('div', 'ws-clock-top');
      var titleBox = el('div');
      titleBox.appendChild(el('div', 'ws-clock-city', formatZoneCity(zone)));
      titleBox.appendChild(el('div', 'ws-clock-zone', zone));
      var abbrBadge = el('span', 'ws-pill ws-pill-muted');
      abbrBadge.setAttribute('data-role', 'tz-abbr');
      top.appendChild(titleBox);
      top.appendChild(abbrBadge);

      var timeEl = el('time', 'ws-clock-time', '--:--:--');
      timeEl.setAttribute('data-role', 'clock-time');
      var dateEl = el('div', 'ws-clock-date', '');
      dateEl.setAttribute('data-role', 'clock-date');

      var badges = el('div', 'ws-clock-badges');
      var offsetBadge = el('span', 'ws-pill ws-pill-muted');
      offsetBadge.setAttribute('data-role', 'tz-offset');
      var dstBadge = el('span', 'ws-pill');
      dstBadge.setAttribute('data-role', 'tz-dst');
      badges.appendChild(offsetBadge);
      badges.appendChild(dstBadge);

      card.appendChild(top);
      card.appendChild(timeEl);
      card.appendChild(dateEl);
      card.appendChild(badges);
      grid.appendChild(card);

      rows.push({
        zone: zone,
        card: card,
        timeEl: timeEl,
        dateEl: dateEl,
        abbrBadge: abbrBadge,
        offsetBadge: offsetBadge,
        dstBadge: dstBadge,
        timeFmt: new Intl.DateTimeFormat(locale, {
          timeZone: zone,
          hour: '2-digit',
          minute: '2-digit',
          second: '2-digit'
        }),
        dateFmt: new Intl.DateTimeFormat(locale, {
          timeZone: zone,
          weekday: 'short',
          day: '2-digit',
          month: 'short',
          year: 'numeric'
        })
      });
    }

    clearNode(root);
    root.appendChild(panel);

    function render() {
      var now = new Date();
      var year = now.getUTCFullYear();
      var janProbe = new Date(Date.UTC(year, 0, 1, 12, 0, 0));
      var julProbe = new Date(Date.UTC(year, 6, 1, 12, 0, 0));

      for (var i = 0; i < rows.length; i += 1) {
        var row = rows[i];
        var curOffset = getZoneOffsetMinutes(row.zone, now);
        var janOffset = getZoneOffsetMinutes(row.zone, janProbe);
        var julOffset = getZoneOffsetMinutes(row.zone, julProbe);
        var hasDst = janOffset !== julOffset;
        var standardOffset = Math.min(janOffset, julOffset);
        var isDst = hasDst && curOffset > standardOffset;

        var offsetStr = formatUtcOffset(curOffset);
        var abbr = getZoneShortName(row.zone, now, locale) || offsetStr;

        row.timeEl.textContent = row.timeFmt.format(now);
        row.timeEl.setAttribute('datetime', now.toISOString());
        row.dateEl.textContent = row.dateFmt.format(now);
        row.abbrBadge.textContent = abbr;
        row.offsetBadge.textContent = offsetStr;
        row.dstBadge.textContent = isDst ? t.dstOn : t.dstOff;
        row.dstBadge.className = isDst ? 'ws-pill ws-pill-dst' : 'ws-pill ws-pill-muted';
        row.card.setAttribute('data-dst', isDst ? 'true' : 'false');
        row.card.setAttribute('data-offset', offsetStr);
      }
    }

    render();
    registerInterval(root, render, 1000);
  }

  function resolveCelebrationDay(year, month, day) {
    if (month === 2 && day === 29 && !isLeapYear(year)) {
      return 28;
    }
    return day;
  }

  function formatRelativeDays(days, locale) {
    try {
      if (typeof Intl.RelativeTimeFormat === 'function') {
        return new Intl.RelativeTimeFormat(locale, { numeric: 'auto' }).format(days, 'day');
      }
    } catch (_err) {
      return '+' + String(days) + 'd';
    }
    return '+' + String(days) + 'd';
  }

  function mountCelebrations(root, cfg, locale, t) {
    var panel = el('section', 'ws-panel');
    panel.setAttribute('data-widget', 'celebrations');

    var header = el('header', 'ws-header');
    header.appendChild(el('h1', 'ws-title', cfg.title));
    var localClockPill = el('span', 'ws-pill');
    localClockPill.setAttribute('data-role', 'local-clock');
    header.appendChild(localClockPill);
    panel.appendChild(header);

    var grid = el('div', 'ws-celebrations-grid');

    var todaySection = el('section', 'ws-section-card');
    todaySection.setAttribute('data-section', 'today');
    var todayHead = el('div', 'ws-section-head');
    todayHead.appendChild(el('h2', 'ws-section-title', t.today));
    var todayCount = el('span', 'ws-pill ws-pill-gold', '0');
    todayCount.setAttribute('data-role', 'today-count');
    todayHead.appendChild(todayCount);
    var todayBody = el('div');
    todaySection.appendChild(todayHead);
    todaySection.appendChild(todayBody);

    var upcomingSection = el('section', 'ws-section-card');
    upcomingSection.setAttribute('data-section', 'upcoming');
    var upcomingHead = el('div', 'ws-section-head');
    upcomingHead.appendChild(el('h2', 'ws-section-title', t.upcoming));
    var upcomingCount = el('span', 'ws-pill', '0');
    upcomingCount.setAttribute('data-role', 'upcoming-count');
    upcomingHead.appendChild(upcomingCount);
    var upcomingBody = el('div');
    upcomingSection.appendChild(upcomingHead);
    upcomingSection.appendChild(upcomingBody);

    grid.appendChild(todaySection);
    grid.appendChild(upcomingSection);
    panel.appendChild(grid);

    clearNode(root);
    root.appendChild(panel);

    var localHeaderFmt = new Intl.DateTimeFormat(locale, {
      weekday: 'short',
      day: '2-digit',
      month: 'short',
      hour: '2-digit',
      minute: '2-digit',
      second: '2-digit'
    });
    var eventDateFmt = new Intl.DateTimeFormat(locale, {
      day: '2-digit',
      month: 'short'
    });

    var lastDateKey = '';

    function renderLists(now) {
      var year = now.getFullYear();
      var month = now.getMonth() + 1;
      var day = now.getDate();
      var todayUtc = Date.UTC(year, month - 1, day);

      var todayItems = [];
      var upcomingItems = [];

      for (var i = 0; i < cfg.events.length; i += 1) {
        var ev = cfg.events[i];
        var occYear = year;
        var occDay = resolveCelebrationDay(occYear, ev.month, ev.day);
        var occUtc = Date.UTC(occYear, ev.month - 1, occDay);

        if (occUtc < todayUtc) {
          occYear = year + 1;
          occDay = resolveCelebrationDay(occYear, ev.month, ev.day);
          occUtc = Date.UTC(occYear, ev.month - 1, occDay);
        }

        var daysUntil = Math.round((occUtc - todayUtc) / DAY_MS);
        var displayDate = eventDateFmt.format(new Date(occYear, ev.month - 1, occDay, 12, 0, 0));
        var entry = {
          name: ev.name,
          daysUntil: daysUntil,
          displayDate: displayDate
        };

        if (daysUntil === 0) {
          todayItems.push(entry);
        } else {
          upcomingItems.push(entry);
        }
      }

      upcomingItems.sort(function (a, b) {
        if (a.daysUntil !== b.daysUntil) {
          return a.daysUntil - b.daysUntil;
        }
        return a.name.localeCompare(b.name, locale);
      });

      todayCount.textContent = String(todayItems.length);
      upcomingCount.textContent = String(upcomingItems.length);

      clearNode(todayBody);
      if (todayItems.length === 0) {
        todayBody.appendChild(el('p', 'ws-empty', t.noToday));
      } else {
        var todayList = el('ul', 'ws-event-list');
        for (var j = 0; j < todayItems.length; j += 1) {
          var tItem = todayItems[j];
          var li = el('li', 'ws-event-item ws-event-item-today');
          li.setAttribute('data-event-item', 'today');
          li.appendChild(el('span', 'ws-event-name', tItem.name));
          var meta = el('div', 'ws-event-meta');
          meta.appendChild(el('span', 'ws-event-date', tItem.displayDate));
          meta.appendChild(el('span', 'ws-event-rel', t.today));
          li.appendChild(meta);
          todayList.appendChild(li);
        }
        todayBody.appendChild(todayList);
      }

      clearNode(upcomingBody);
      if (upcomingItems.length === 0) {
        upcomingBody.appendChild(el('p', 'ws-empty', t.noUpcoming));
      } else {
        var upList = el('ul', 'ws-event-list');
        var limit = Math.min(upcomingItems.length, MAX_UPCOMING_VISIBLE);
        for (var k = 0; k < limit; k += 1) {
          var uItem = upcomingItems[k];
          var uLi = el('li', 'ws-event-item');
          uLi.setAttribute('data-event-item', 'upcoming');
          uLi.setAttribute('data-days-until', String(uItem.daysUntil));
          uLi.appendChild(el('span', 'ws-event-name', uItem.name));
          var uMeta = el('div', 'ws-event-meta');
          uMeta.appendChild(el('span', 'ws-event-date', uItem.displayDate));
          uMeta.appendChild(
            el('span', 'ws-event-rel', formatRelativeDays(uItem.daysUntil, locale))
          );
          uLi.appendChild(uMeta);
          upList.appendChild(uLi);
        }
        upcomingBody.appendChild(upList);
      }
    }

    function render() {
      var now = new Date();
      localClockPill.textContent = t.localTime + ': ' + localHeaderFmt.format(now);
      var dateKey =
        String(now.getFullYear()) +
        '-' +
        pad2(now.getMonth() + 1) +
        '-' +
        pad2(now.getDate());
      if (dateKey !== lastDateKey) {
        lastDateKey = dateKey;
        renderLists(now);
      }
    }

    render();
    registerInterval(root, render, 1000);
  }

  function boot() {
    var root = document.getElementById('whysignage-app');
    var cfgEl = document.getElementById('whysignage-config');
    if (!root || !cfgEl || root.dataset.ready === '1') {
      return;
    }
    root.dataset.ready = '1';

    var cfg = JSON.parse(cfgEl.textContent || '{}');
    var locale = resolveLocale();
    document.documentElement.lang = locale;
    var messages = resolveMessages(locale);

    if (cfg.kind === 'countdown') {
      mountCountdown(root, cfg, locale, messages);
    } else if (cfg.kind === 'clocks') {
      mountClocks(root, cfg, locale, messages);
    } else if (cfg.kind === 'celebrations') {
      mountCelebrations(root, cfg, locale, messages);
    }
  }

  if (document.readyState === 'loading') {
    document.addEventListener('DOMContentLoaded', boot, { once: true });
  } else {
    boot();
  }
})();
`.trim();

export function widgetHtml(c: WidgetConfig): string {
  const payload = validateConfig(c);
  const safeTitle = escapeHtml(payload.title);
  const safeJson = serializeJsonForHtml(payload);

  return [
    '<!DOCTYPE html>',
    '<html lang="it">',
    '<head>',
    '<meta charset="UTF-8">',
    '<meta name="viewport" content="width=device-width, initial-scale=1.0, viewport-fit=cover">',
    `<meta http-equiv="Content-Security-Policy" content="default-src 'none'; style-src 'unsafe-inline'; script-src 'unsafe-inline'; base-uri 'none'; form-action 'none'; object-src 'none'; connect-src 'none';">`,
    `<title>${safeTitle}</title>`,
    `<style>\n${WIDGET_CSS}\n</style>`,
    '</head>',
    '<body>',
    `<main id="whysignage-app" class="ws-shell"><noscript>${safeTitle}</noscript></main>`,
    `<script id="whysignage-config" type="application/json">${safeJson}</script>`,
    `<script>\n${RUNTIME_SCRIPT}\n</script>`,
    '</body>',
    '</html>',
  ].join('\n');
}
