import React, { useEffect, useMemo, useState } from 'react';
import { LocaleCode, useI18n } from '../i18n';
import type { ClockConfigSpec } from '../types';

const BCP47_BY_LOCALE: Record<LocaleCode, string> = {
  it: 'it-IT',
  en: 'en-US',
  es: 'es-ES',
  fr: 'fr-FR',
  de: 'de-DE',
  'pt-PT': 'pt-PT',
  'pt-BR': 'pt-BR',
  pl: 'pl-PL',
  ru: 'ru-RU',
  zh: 'zh-CN',
  hi: 'hi-IN',
  ja: 'ja-JP',
  ar: 'ar-SA',
  he: 'he-IL',
};

export const DEFAULT_CLOCK_CONFIG: ClockConfigSpec = {
  mode: 'analog',
  style: 'classic',
  format_24h: true,
  show_seconds: true,
  show_date: true,
  date_format: 'weekday_date',
  timezone: 'local',
  bg_color: '#0f172a',
  text_color: '#f8fafc',
  accent_color: '#38bdf8',
  title: '',
};

const TIMEZONE_OPTIONS = [
  { value: 'local', label: 'Fuso Locale Player' },
  { value: 'Europe/Rome', label: 'Roma (Europe/Rome)' },
  { value: 'Europe/London', label: 'Londra (Europe/London)' },
  { value: 'Europe/Paris', label: 'Parigi (Europe/Paris)' },
  { value: 'America/New_York', label: 'New York (EST/EDT)' },
  { value: 'Asia/Tokyo', label: 'Tokyo (JST)' },
  { value: 'UTC', label: 'UTC' },
];

function extractZonedParts(now: Date, timezone?: string) {
  const tz = !timezone || timezone === 'local' ? undefined : timezone;
  try {
    const parts = new Intl.DateTimeFormat('en-GB', {
      timeZone: tz,
      hour12: false,
      year: 'numeric',
      month: 'numeric',
      day: 'numeric',
      hour: 'numeric',
      minute: 'numeric',
      second: 'numeric',
    }).formatToParts(now);
    const get = (type: string) => Number(parts.find((p) => p.type === type)?.value || 0);
    return {
      hours: get('hour') % 24,
      minutes: get('minute'),
      seconds: get('second'),
    };
  } catch {
    return {
      hours: now.getHours(),
      minutes: now.getMinutes(),
      seconds: now.getSeconds(),
    };
  }
}

function formatZonedDate(
  now: Date,
  timezone?: string,
  fmt?: ClockConfigSpec['date_format'],
  bcp47Locale = 'it-IT'
) {
  const tz = !timezone || timezone === 'local' ? undefined : timezone;
  try {
    if (fmt === 'short') {
      return new Intl.DateTimeFormat(bcp47Locale, {
        timeZone: tz,
        day: '2-digit',
        month: '2-digit',
        year: 'numeric',
      }).format(now);
    }
    if (fmt === 'long') {
      return new Intl.DateTimeFormat(bcp47Locale, {
        timeZone: tz,
        day: 'numeric',
        month: 'long',
        year: 'numeric',
      }).format(now);
    }
    return new Intl.DateTimeFormat(bcp47Locale, {
      timeZone: tz,
      weekday: 'long',
      day: 'numeric',
      month: 'short',
    }).format(now);
  } catch {
    return now.toLocaleDateString();
  }
}

export const ClockWidgetPreview: React.FC<{
  config?: ClockConfigSpec;
  compact?: boolean;
}> = ({ config, compact = false }) => {
  const { locale } = useI18n();
  const bcp47Locale = BCP47_BY_LOCALE[locale] || 'it-IT';
  const cfg = { ...DEFAULT_CLOCK_CONFIG, ...config };
  const [now, setNow] = useState<Date>(() => new Date());

  useEffect(() => {
    const id = window.setInterval(() => setNow(new Date()), 1000);
    return () => window.clearInterval(id);
  }, []);

  const { hours, minutes, seconds } = useMemo(
    () => extractZonedParts(now, cfg.timezone),
    [now, cfg.timezone]
  );

  const digitalTime = useMemo(() => {
    const pad = (n: number) => String(n).padStart(2, '0');
    const secStr = cfg.show_seconds ? `:${pad(seconds)}` : '';
    if (cfg.format_24h !== false) {
      return `${pad(hours)}:${pad(minutes)}${secStr}`;
    }
    const suffix = hours >= 12 ? 'PM' : 'AM';
    const h12 = hours % 12 === 0 ? 12 : hours % 12;
    return `${pad(h12)}:${pad(minutes)}${secStr} ${suffix}`;
  }, [hours, minutes, seconds, cfg.format_24h, cfg.show_seconds]);

  const dateText = useMemo(
    () => (cfg.show_date ? formatZonedDate(now, cfg.timezone, cfg.date_format, bcp47Locale) : ''),
    [now, cfg.timezone, cfg.show_date, cfg.date_format, bcp47Locale]
  );

  const secAngle = seconds * 6;
  const minAngle = minutes * 6 + seconds * 0.1;
  const hourAngle = (hours % 12) * 30 + minutes * 0.5;

  const isNeon = cfg.style === 'neon';
  const isMinimal = cfg.style === 'minimal';
  const showAnalog = cfg.mode === 'analog' || cfg.mode === 'hybrid';
  const showDigital = cfg.mode === 'digital' || cfg.mode === 'hybrid';

  return (
    <div
      data-testid="clock-widget-preview"
      className="w-full h-full flex flex-col items-center justify-center p-2 select-none overflow-hidden"
      style={{
        backgroundColor: cfg.bg_color || '#0f172a',
        color: cfg.text_color || '#f8fafc',
      }}
    >
      {cfg.title && (
        <div
          className="font-semibold tracking-wide truncate max-w-full mb-1"
          style={{
            fontSize: compact ? '10px' : '13px',
            color: cfg.accent_color || '#38bdf8',
          }}
        >
          {cfg.title}
        </div>
      )}

      <div
        className={`flex items-center justify-center ${
          cfg.mode === 'hybrid' && !compact ? 'gap-4 flex-wrap' : 'flex-col gap-1.5'
        }`}
      >
        {showAnalog && (
          <svg
            viewBox="0 0 120 120"
            className={
              compact
                ? cfg.mode === 'hybrid'
                  ? 'w-12 h-12'
                  : 'w-16 h-16'
                : cfg.mode === 'hybrid'
                ? 'w-28 h-28'
                : 'w-36 h-36'
            }
            aria-label="Quadrante orologio analogico"
          >
            <circle
              cx="60"
              cy="60"
              r="54"
              fill={isNeon ? '#020617' : 'rgba(255,255,255,0.04)'}
              stroke={isNeon ? cfg.accent_color : cfg.text_color}
              strokeWidth={isMinimal ? '1.5' : '2.5'}
              strokeOpacity={isMinimal ? 0.5 : 0.85}
            />
            {Array.from({ length: 12 }).map((_, i) => {
              const major = i % 3 === 0;
              if (isMinimal && !major) return null;
              const angleRad = ((i * 30 - 90) * Math.PI) / 180;
              const rOuter = 49;
              const rInner = major ? 41 : 44;
              return (
                <line
                  key={i}
                  x1={60 + Math.cos(angleRad) * rInner}
                  y1={60 + Math.sin(angleRad) * rInner}
                  x2={60 + Math.cos(angleRad) * rOuter}
                  y2={60 + Math.sin(angleRad) * rOuter}
                  stroke={major ? cfg.accent_color : cfg.text_color}
                  strokeWidth={major ? '2.4' : '1.2'}
                  strokeLinecap="round"
                  strokeOpacity={major ? 1 : 0.65}
                />
              );
            })}
            {/* Hour hand */}
            <line
              x1="60"
              y1="60"
              x2="60"
              y2="31"
              stroke={cfg.text_color}
              strokeWidth="3.8"
              strokeLinecap="round"
              transform={`rotate(${hourAngle} 60 60)`}
            />
            {/* Minute hand */}
            <line
              x1="60"
              y1="60"
              x2="60"
              y2="20"
              stroke={cfg.text_color}
              strokeWidth="2.4"
              strokeLinecap="round"
              transform={`rotate(${minAngle} 60 60)`}
            />
            {/* Second hand */}
            {cfg.show_seconds && (
              <line
                x1="60"
                y1="68"
                x2="60"
                y2="16"
                stroke={cfg.accent_color}
                strokeWidth="1.4"
                strokeLinecap="round"
                transform={`rotate(${secAngle} 60 60)`}
              />
            )}
            <circle cx="60" cy="60" r="3.2" fill={cfg.accent_color} />
          </svg>
        )}

        {showDigital && (
          <div className="text-center leading-none">
            <div
              className="font-mono font-bold tracking-tight"
              style={{
                fontSize: compact ? '14px' : cfg.mode === 'hybrid' ? '22px' : '32px',
                color: isNeon ? cfg.accent_color : cfg.text_color,
                textShadow: isNeon ? `0 0 12px ${cfg.accent_color}` : undefined,
              }}
            >
              {digitalTime}
            </div>
          </div>
        )}
      </div>

      {dateText && (
        <div
          className="mt-1.5 capitalize truncate max-w-full opacity-85"
          style={{ fontSize: compact ? '9px' : '12px' }}
        >
          {dateText}
        </div>
      )}
    </div>
  );
};

export const ClockConfigEditor: React.FC<{
  value?: ClockConfigSpec;
  onChange: (next: ClockConfigSpec) => void;
}> = ({ value, onChange }) => {
  const cfg = { ...DEFAULT_CLOCK_CONFIG, ...value };
  const update = (patch: Partial<ClockConfigSpec>) => onChange({ ...cfg, ...patch });

  return (
    <div className="rounded-lg border border-slate-800 bg-slate-950/80 p-3 space-y-2.5 text-xs">
      <div className="grid grid-cols-2 gap-2">
        <label className="block">
          <span className="text-slate-400">Modalità Orologio</span>
          <select
            aria-label="Modalità Orologio"
            value={cfg.mode || 'analog'}
            onChange={(e) => update({ mode: e.target.value as ClockConfigSpec['mode'] })}
            className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-900 px-2 py-1 text-white"
          >
            <option value="analog">Analogico (Lancette)</option>
            <option value="digital">Digitale</option>
            <option value="hybrid">Ibrido (Analogico + Digitale)</option>
          </select>
        </label>
        <label className="block">
          <span className="text-slate-400">Stile Quadrante</span>
          <select
            aria-label="Stile Quadrante Orologio"
            value={cfg.style || 'classic'}
            onChange={(e) => update({ style: e.target.value as ClockConfigSpec['style'] })}
            className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-900 px-2 py-1 text-white"
          >
            <option value="classic">Classico</option>
            <option value="minimal">Minimale</option>
            <option value="modern">Moderno</option>
            <option value="neon">Neon LED</option>
          </select>
        </label>
      </div>

      <div className="grid grid-cols-2 gap-2">
        <label className="block">
          <span className="text-slate-400">Etichetta / Città (opzionale)</span>
          <input
            type="text"
            aria-label="Etichetta Orologio"
            value={cfg.title || ''}
            onChange={(e) => update({ title: e.target.value })}
            placeholder="es. Milano • Lobby"
            className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-900 px-2 py-1 text-white"
          />
        </label>
        <label className="block">
          <span className="text-slate-400">Fuso Orario</span>
          <select
            aria-label="Fuso Orario Orologio"
            value={cfg.timezone || 'local'}
            onChange={(e) => update({ timezone: e.target.value })}
            className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-900 px-2 py-1 text-white"
          >
            {TIMEZONE_OPTIONS.map((tz) => (
              <option key={tz.value} value={tz.value}>
                {tz.label}
              </option>
            ))}
          </select>
        </label>
      </div>

      <div className="flex flex-wrap items-center gap-3 pt-1">
        <label className="inline-flex items-center gap-1.5 text-slate-300">
          <input
            type="checkbox"
            checked={cfg.format_24h !== false}
            onChange={(e) => update({ format_24h: e.target.checked })}
          />
          Formato 24h
        </label>
        <label className="inline-flex items-center gap-1.5 text-slate-300">
          <input
            type="checkbox"
            checked={cfg.show_seconds !== false}
            onChange={(e) => update({ show_seconds: e.target.checked })}
          />
          Secondi
        </label>
        <label className="inline-flex items-center gap-1.5 text-slate-300">
          <input
            type="checkbox"
            checked={cfg.show_date !== false}
            onChange={(e) => update({ show_date: e.target.checked })}
          />
          Mostra Data
        </label>
      </div>

      <div className="grid grid-cols-3 gap-2 pt-1">
        <label className="block">
          <span className="text-slate-400">Sfondo</span>
          <input
            type="color"
            aria-label="Colore Sfondo Orologio"
            value={cfg.bg_color || '#0f172a'}
            onChange={(e) => update({ bg_color: e.target.value })}
            className="mt-1 h-7 w-full rounded border border-slate-700 bg-slate-900"
          />
        </label>
        <label className="block">
          <span className="text-slate-400">Testo / Lancette</span>
          <input
            type="color"
            aria-label="Colore Testo Orologio"
            value={cfg.text_color || '#f8fafc'}
            onChange={(e) => update({ text_color: e.target.value })}
            className="mt-1 h-7 w-full rounded border border-slate-700 bg-slate-900"
          />
        </label>
        <label className="block">
          <span className="text-slate-400">Accento</span>
          <input
            type="color"
            aria-label="Colore Accento Orologio"
            value={cfg.accent_color || '#38bdf8'}
            onChange={(e) => update({ accent_color: e.target.value })}
            className="mt-1 h-7 w-full rounded border border-slate-700 bg-slate-900"
          />
        </label>
      </div>
    </div>
  );
};
