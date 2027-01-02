import { ZoneAudio } from './ZoneAudio';
export type AudioState = 'silent'|'muted'|'enabled';
import { TimelinePanel } from './TimelinePanel';
import { useId, useMemo, useState } from 'react';
export interface TrackClip { audio?: AudioState; label: string; ms: number; }
export interface TemplateTrack {
  id: string; name: string; z: number; x: number; y: number; w: number; h: number;
  rotation?: number; fixedAudio?: AudioState; fixed?: string; dynamic?: boolean; clips: TrackClip[];
}
export interface TemplateTracksProps {
  tracks: TemplateTrack[]; lang: string; selectedId?: string | null; onSelect: (id: string) => void;
}

const HORIZONS = [15, 30, 60, 120] as const;
const MAX_SEGMENTS = 250;
const PALETTE = ['bg-sky-700/80', 'bg-emerald-700/80', 'bg-violet-700/80', 'bg-amber-700/80', 'bg-cyan-700/80'];
type TrackMode = 'fixed' | 'variable' | 'empty' | 'static';
interface Segment { duration: number; audio: AudioState; label: string; widthPct: number; color: string; truncated: boolean; }

const isRotated = (t: TemplateTrack): boolean =>
  t.rotation !== undefined && (!Number.isFinite(t.rotation) || t.rotation % 360 !== 0);

const hasPositiveOverlap = (a: TemplateTrack, b: TemplateTrack): boolean => {
  if (isRotated(a) || isRotated(b) || a.w <= 0 || a.h <= 0 || b.w <= 0 || b.h <= 0) return false;
  return Math.min(a.x + a.w, b.x + b.w) > Math.max(a.x, b.x) && Math.min(a.y + a.h, b.y + b.h) > Math.max(a.y, b.y);
};

const getTrackMode = (t: TemplateTrack): TrackMode => {
  if (t.fixed?.trim()) return 'fixed';
  if (t.dynamic) return 'variable';
  if (t.clips.length === 0) return 'empty';
  if (t.clips.some((c) => !Number.isFinite(c.ms) || c.ms <= 0)) return 'variable';
  return 'static';
};

const getActiveClip = (clips: TrackClip[], timeMs: number): string => {
  const total = clips.reduce((sum, c) => sum + c.ms, 0);
  if (total <= 0) return '';
  let rem = ((timeMs % total) + total) % total;
  for (const c of clips) {
    if (rem < c.ms) return c.label;
    rem -= c.ms;
  }
  return clips[clips.length - 1]?.label ?? '';
};

const buildSegments = (clips: TrackClip[], horizonMs: number): { segments: Segment[]; capped: boolean } => {
  const segments: Segment[] = [];
  let t = 0;
  let i = 0;
  while (t < horizonMs && segments.length < MAX_SEGMENTS) {
    const clip = clips[i % clips.length];
    const dur = Math.min(clip.ms, horizonMs - t);
    segments.push({
      label: clip.label,
      duration: dur, audio: clip.audio ?? 'silent',
      widthPct: (dur / horizonMs) * 100,
      color: PALETTE[(i % clips.length) % PALETTE.length],
      truncated: dur < clip.ms,
    });
    t += dur;
    i += 1;
  }
  return { segments, capped: t < horizonMs };
};

export function TemplateTracks({ tracks, lang, selectedId, onSelect }: TemplateTracksProps) {
  const scrubId = useId();
  const [horizon, setHorizon] = useState<(typeof HORIZONS)[number]>(30);
  const [timeMs, setTimeMs] = useState(0);
  const horizonMs = horizon * 1000;
  const clampedTime = Math.min(timeMs, horizonMs);
  const playheadPct = (clampedTime / horizonMs) * 100;
  const isIt = lang.toLowerCase().startsWith('it');
  const copy = isIt
    ? {
        title: 'Timeline zone', horizon: 'Orizzonte', playhead: 'Tempo', empty: 'Vuota', variable: 'Variabile',
        overlap: 'Sovrapposta a', rotNote: 'Rotazione: sovrapposizione non verificata', capped: '250+ segmenti',
        note: 'Simulazione da avvio comune (0s). I loop indipendenti possono divergere in riproduzione.',
      }
    : {
        title: 'Zone timelines', horizon: 'Horizon', playhead: 'Time', empty: 'Empty', variable: 'Variable',
        overlap: 'Overlaps', rotNote: 'Rotation: overlap not checked', capped: '250+ segments',
        note: 'Simulation from common start (0s). Independent loops may differ during playback.',
      };

  const rows = useMemo(() => {
    const sorted = [...tracks].sort((a, b) => b.z - a.z);
    return sorted.map((track) => {
      const mode = getTrackMode(track);
      const overlaps = sorted.filter((other) => other !== track && hasPositiveOverlap(track, other)).map((o) => o.name);
      const timeline = mode === 'static' ? buildSegments(track.clips, horizonMs) : { segments: [], capped: false };
      return { track, mode, overlaps, rotated: isRotated(track), ...timeline };
    });
  }, [tracks, horizonMs]);

  if (tracks.length < 2 && !tracks.some(t => (t.fixedAudio && t.fixedAudio !== 'silent') ||
    t.clips.some(c => c.audio && c.audio !== 'silent'))) return null;

  return (
    <TimelinePanel view="zones" className="rounded-lg border border-slate-800 bg-slate-950 text-slate-100">
      <summary className="cursor-pointer select-none px-3 py-2 text-xs font-semibold tracking-wide text-slate-200">
        <span>{copy.title}</span><span className="ml-1 text-slate-400">({tracks.length})</span>
      </summary>
      <div className="space-y-2 border-t border-slate-800 p-3">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <p className="text-[11px] text-slate-400">{copy.note}</p>
          <div className="flex items-center gap-1" role="group" aria-label={copy.horizon}>
            {HORIZONS.map((s) => (
              <button key={s} type="button" aria-pressed={horizon === s} onClick={() => { setHorizon(s); setTimeMs((p) => Math.min(p, s * 1000)); }} className={`rounded px-2 py-0.5 text-[11px] font-medium ${horizon === s ? 'bg-sky-600 text-white' : 'bg-slate-800 text-slate-300 hover:bg-slate-700'}`}>{s}s</button>
            ))}
          </div>
        </div>
        <div className="flex items-center gap-2">
          <label htmlFor={scrubId} className="w-20 shrink-0 text-[11px] text-slate-300">{copy.playhead} {(clampedTime / 1000).toFixed(1)}s</label>
          <input id={scrubId} type="range" min={0} max={horizonMs} step={1} value={clampedTime} aria-label={copy.playhead} onChange={(e) => setTimeMs(Number(e.target.value))} className="h-1.5 flex-1 cursor-pointer accent-sky-400" />
        </div>
        <div className="hidden border border-transparent px-2 text-[10px] text-slate-400 sm:grid sm:grid-cols-[12rem_1fr] sm:gap-2">
          <span>{copy.playhead}</span>
          <span className="flex justify-between"><span>0s</span><span>{horizon / 2}s</span><span>{horizon}s</span></span>
        </div>
        <div className="space-y-1.5">
          {rows.map(({ track, mode, overlaps, rotated, segments, capped }) => {
            const active = mode === 'fixed' ? (track.fixed ?? '').trim() : mode === 'variable' ? copy.variable : mode === 'empty' ? copy.empty : getActiveClip(track.clips, clampedTime);
            const selected = selectedId === track.id;
            return (
              <button key={track.id} type="button" aria-pressed={selected} data-track-id={track.id} onClick={() => onSelect(track.id)} className={`grid w-full grid-cols-1 items-center gap-2 rounded border px-2 py-1.5 text-left sm:grid-cols-[12rem_1fr] ${selected ? 'border-sky-400 bg-slate-800/90' : 'border-slate-800 bg-slate-900/70 hover:bg-slate-800/60'}`}>
                <span className="flex min-w-0 flex-col gap-0.5">
                  <span className="flex items-center justify-between gap-1 text-xs font-medium text-slate-100"><span className="truncate">{track.name}</span><span className="shrink-0 text-[10px] text-slate-400">z{track.z}</span></span>
                  <span data-current-clip="" className="truncate text-[11px] text-sky-300">{active}</span>
                  {overlaps.length > 0 && <span className="truncate text-[10px] text-slate-300">{copy.overlap}: {overlaps.join(', ')}</span>}
                  {rotated && <span className="truncate text-[10px] text-amber-300/90">{copy.rotNote}</span>}
                </span>
                <span className="relative flex h-6 w-full overflow-hidden rounded border border-slate-800 bg-slate-950">
                  {mode === 'fixed' && <span className="flex h-full w-full items-center justify-center truncate bg-indigo-900/70 px-1 text-[10px] text-indigo-100">{active}</span>}
                  {mode === 'empty' && <span className="flex h-full w-full items-center justify-center text-[10px] text-slate-500">{copy.empty}</span>}
                  {mode === 'variable' && <span className="flex h-full w-full items-center justify-center border border-dashed border-amber-500/50 bg-amber-950/30 text-[10px] text-amber-200">{copy.variable}</span>}
                  {mode === 'static' && segments.map((seg, idx) => (
                    <span key={idx} data-segment="" data-truncated={seg.truncated ? 'true' : undefined} title={seg.label} style={{ width: `${seg.widthPct}%` }} className={`flex h-full shrink-0 items-center overflow-hidden border-r border-slate-950/70 px-1 text-[10px] text-white ${seg.color} ${seg.truncated ? 'border-r-2 border-dashed border-amber-300' : ''}`}>
                      <span className="truncate">{seg.label}</span>
                    </span>
                  ))}
                  {capped && <span className="flex h-full flex-1 items-center justify-center truncate bg-slate-800/80 px-1 text-[10px] text-slate-300">{copy.capped}</span>}
                  <span aria-hidden="true" data-playhead="" className="pointer-events-none absolute inset-y-0 w-0.5 bg-rose-400" style={{ left: `${playheadPct}%` }} />
                </span>
              </button>
            );
          })}
        </div>
        <ZoneAudio lang={lang} playheadMs={clampedTime} horizonMs={horizonMs} onSelect={onSelect}
          rows={rows.map(({track,mode,segments}) => ({
            id: track.id, name: track.name, variable: mode === 'variable',
            parts: mode === 'fixed' ? [{name:track.fixed || track.name, duration:horizonMs, state:track.fixedAudio ?? 'silent'}]
              : mode === 'variable' ? track.clips.map(c=>({name:c.label,duration:c.ms,state:c.audio ?? 'silent'}))
              : segments.map(seg => ({name:seg.label,duration:seg.duration,state:seg.audio})),
          }))} />
      </div>
    </TimelinePanel>
  );
}
