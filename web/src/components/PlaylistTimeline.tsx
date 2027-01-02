import { TimelinePanel } from './TimelinePanel';
import { snapResize } from './timelineSnap';
import { TimelineFrames } from './TimelineFrames';
import { useMemo, useRef, useState } from 'react';
import type { DragEvent, KeyboardEvent, PointerEvent } from 'react';

export interface TimelineClip { id: string; label: string; ms: number; conditional: boolean; audio?: 'on'|'off'|'inherit'; media?: {mediaId: string; kind: 'video'|'image'|'document'}; }
export interface PlaylistTimelineProps {
  clips: TimelineClip[];
  lang: string;
  easy: boolean;
  onMove: (from: number, to: number) => void;
  onResize: (id: string, ms: number) => void;
}
type TrimDrag = { id: string; startX: number; startMs: number; msPerPx: number; currentMs: number; moved: boolean };

const TARGET_LOOPS = [60, 90, 120] as const;
const ZOOMS = [1, 2, 3] as const;
const RULER_STOPS = [0, 0.25, 0.5, 0.75, 1] as const;
const COPY = {
  en: {
    empty: 'No clips', duration: 'Duration', start: 'Start', end: 'End', earlier: 'Earlier', later: 'Later',
    scrubber: 'Timeline playhead', zoom: 'Zoom', target: 'Loop', remaining: 'Remaining', over: 'Over', exact: 'Exact',
    fit: 'Fit selected', auto: 'Natural', cond: 'Cond.', trim: 'Trim', dec: 'Decrease 1s', inc: 'Increase 1s',
    warn: 'Duration may vary. Total, scrub and fit are disabled.',
  },
  it: {
    empty: 'Nessuna clip', duration: 'Durata', start: 'Inizio', end: 'Fine', earlier: 'Prima', later: 'Dopo',
    scrubber: 'Cursore timeline', zoom: 'Zoom', target: 'Loop', remaining: 'Residuo', over: 'Eccesso', exact: 'Esatto',
    fit: 'Adatta selezionata', auto: 'Naturale', cond: 'Cond.', trim: 'Ridimensiona', dec: 'Riduci 1s', inc: 'Aumenta 1s',
    warn: 'La pianificazione o una durata non definita rendono variabile il ciclo. Totale, cursore e adattamento sono disattivati.',
  },
} as const;

function fmtTime(ms: number): string {
  const abs = Math.abs(ms);
  const sec = Math.floor(abs / 1000);
  const rem = abs % 1000;
  const frac = rem ? `.${String(rem).padStart(3, '0').replace(/0+$/, '')}` : '';
  const m = Math.floor(sec / 60);
  const s = sec % 60;
  return m > 0 ? `${m}:${String(s).padStart(2, '0')}${frac}` : `${s}${frac}s`;
}

export function PlaylistTimeline({ clips, lang, easy, onMove, onResize }: PlaylistTimelineProps) {
  const t = lang.trim().toLowerCase().startsWith('it') ? COPY.it : COPY.en;
  const [selectedId, setSelectedId] = useState<string>(() => clips[0]?.id ?? '');
  const [playheadMs, setPlayheadMs] = useState(0);
  const [snap, setSnap] = useState(true);
  const [zoom, setZoom] = useState<(typeof ZOOMS)[number]>(1);
  const [targetSec, setTargetSec] = useState<(typeof TARGET_LOOPS)[number]>(60);
  const [trimPreview, setTrimPreview] = useState<{ id: string; ms: number } | null>(null);
  const trackRef = useRef<HTMLDivElement>(null);
  const dragFromRef = useRef<number | null>(null);
  const trimRef = useRef<TrimDrag | null>(null);

  const hasUnknown = useMemo(() => clips.some((c) => c.ms <= 0 || c.conditional), [clips]);
  const { segments, totalMs } = useMemo(() => {
    let cursor = 0;
    const list = clips.map((clip) => {
      const start = cursor;
      cursor += clip.ms > 0 ? clip.ms : 0;
      return { clip, start, end: cursor };
    });
    return { segments: list, totalMs: hasUnknown ? 0 : cursor };
  }, [clips, hasUnknown]);

  const selectedIndex = useMemo(() => {
    const idx = clips.findIndex((c) => c.id === selectedId);
    return idx >= 0 ? idx : clips.length > 0 ? 0 : -1;
  }, [clips, selectedId]);

  const selectedSeg = selectedIndex >= 0 ? segments[selectedIndex] : null;
  const selected = selectedSeg?.clip ?? null;
  const activeZoom = easy ? 1 : zoom;
  const clampedPlayhead = !hasUnknown && totalMs > 0 ? Math.min(Math.max(0, playheadMs), totalMs) : 0;
  const targetMs = targetSec * 1000;
  const diffMs = targetMs - totalMs;
  const fitMs = !hasUnknown && selected ? targetMs - (totalMs - selected.ms) : 0;
  const canFit = !hasUnknown && selected !== null && fitMs >= 1000 && fitMs !== selected.ms;

  const handleScrub = (ms: number) => {
    setPlayheadMs(ms);
    const hit = segments.find((s, i) => ms >= s.start && (ms < s.end || i === segments.length - 1));
    if (hit) setSelectedId(hit.clip.id);
  };
  const handleDragStart = (from: number, e: DragEvent<HTMLElement>) => {
    dragFromRef.current = from;
    e.dataTransfer?.setData('text/plain', String(from));
  };
  const handleDrop = (to: number, e: DragEvent<HTMLElement>) => {
    e.preventDefault();
    const from = dragFromRef.current;
    dragFromRef.current = null;
    if (from !== null && Number.isInteger(from) && from >= 0 && from < clips.length && from !== to) onMove(from, to);
  };
  const trimValue = (cur: TrimDrag, x: number) => snapResize(
    cur.startMs + (x - cur.startX) * cur.msPerPx, cur.msPerPx, snap,
    hasUnknown ? null : targetMs - totalMs + cur.startMs,
  ).ms;
  const startTrim = (clip: TimelineClip, e: PointerEvent<HTMLButtonElement>) => {
    e.stopPropagation();
    e.preventDefault();
    setSelectedId(clip.id);
    e.currentTarget.setPointerCapture?.(e.pointerId);
    const x = Number.isFinite(e.clientX) ? e.clientX : 0;
    const width = trackRef.current?.getBoundingClientRect().width ?? 0;
    const msPerPx = !hasUnknown && totalMs > 0 && width > 0 ? totalMs / width : 1000 / (20 * activeZoom);
    trimRef.current = { id: clip.id, startX: x, startMs: clip.ms, msPerPx, currentMs: clip.ms, moved: false };
    setTrimPreview({ id: clip.id, ms: clip.ms });
  };
  const moveTrim = (clip: TimelineClip, e: PointerEvent<HTMLButtonElement>) => {
    const cur = trimRef.current;
    if (!cur || cur.id !== clip.id) return;
    const x = Number.isFinite(e.clientX) ? e.clientX : cur.startX;
    const nextMs = trimValue(cur, x);
    cur.currentMs = nextMs;
    cur.moved = true;
    setTrimPreview({ id: clip.id, ms: nextMs });
  };
  const endTrim = (clip: TimelineClip, e: PointerEvent<HTMLButtonElement>) => {
    const cur = trimRef.current;
    if (!cur || cur.id !== clip.id) return;
    const x = Number.isFinite(e.clientX) ? e.clientX : cur.startX;
    const finalMs = !cur.moved && x === cur.startX ? cur.startMs : cur.moved && x === 0 ? cur.currentMs : trimValue(cur, x);
    trimRef.current = null;
    setTrimPreview(null);
    if (finalMs !== cur.startMs) onResize(clip.id, finalMs);
  };
  const handleTrimKey = (clip: TimelineClip, e: KeyboardEvent<HTMLButtonElement>) => {
    const next = e.key === 'ArrowLeft' ? Math.max(1000, clip.ms - 1000) : e.key === 'ArrowRight' ? clip.ms + 1000 : clip.ms;
    if (next !== clip.ms) onResize(clip.id, next);
  };

  return (
    <TimelinePanel view="playlist" className="min-w-0 max-w-full rounded-lg border border-zinc-800 bg-zinc-950 text-xs text-zinc-100">
      <summary className="flex cursor-pointer select-none items-center justify-between gap-2 px-3 py-2 font-medium">
        <span>Timeline</span>
        <span className="text-zinc-400">{clips.length}{!hasUnknown && totalMs > 0 ? ` · ${fmtTime(totalMs)}` : ''}</span>
      </summary>
      <div className="space-y-2 border-t border-zinc-800 p-3">
        {clips.length === 0 ? <p className="text-zinc-400">{t.empty}</p> : (
          <>
            {hasUnknown && <p role="status" className="rounded border border-amber-500/40 bg-amber-950/40 px-2 py-1 text-amber-200">{t.warn}</p>}
            <div className="overflow-x-auto pb-1">
              <div style={{ width: `${activeZoom * 100}%` }} className="min-w-full space-y-1">
                {!hasUnknown && totalMs > 0 && (
                  <div className="flex justify-between text-[10px] text-zinc-400 select-none" aria-hidden="true">
                    {RULER_STOPS.map((r) => <span key={r}>{fmtTime(Math.round(totalMs * r))}</span>)}
                  </div>
                )}
                <div ref={trackRef} data-testid="timeline-track" className="relative flex min-h-11 overflow-hidden rounded border border-zinc-800 bg-zinc-900">
                  {!hasUnknown && totalMs > 0 && (
                    <div aria-hidden="true" style={{ left: `${(clampedPlayhead / totalMs) * 100}%` }} className="pointer-events-none absolute inset-y-0 z-10 w-0.5 bg-sky-400" />
                  )}
                  {segments.map((seg, i) => {
                    const { clip } = seg;
                    const active = i === selectedIndex;
                    const shownMs = trimPreview?.id === clip.id ? trimPreview.ms : clip.ms;
                    const pct = !hasUnknown && totalMs > 0 ? (clip.ms / totalMs) * 100 : 100 / clips.length;
                    return (
                      <div key={clip.id} data-testid={`clip-${clip.id}`} style={{ width: `${pct}%` }} onDragOver={(e) => e.preventDefault()} onDrop={(e) => handleDrop(i, e)} className={`flex min-w-8 border-r border-zinc-800 last:border-r-0 ${active ? 'bg-sky-900/60 ring-1 ring-inset ring-sky-400' : 'bg-zinc-900 hover:bg-zinc-800/80'}`}>
                        <button type="button" draggable aria-pressed={active} onDragStart={(e) => handleDragStart(i, e)} onDragEnd={() => { dragFromRef.current = null; }} onClick={() => { setSelectedId(clip.id); if (!hasUnknown) setPlayheadMs(seg.start); }} className="flex min-w-0 flex-1 flex-col justify-center px-1.5 py-1 text-left">
                          {clip.media && <TimelineFrames key={clip.media.mediaId} {...clip.media} active={active && !easy} clipMs={clip.ms} />}
                          <span className="w-full truncate font-medium">#{i + 1} {clip.label}</span>
                          <span className="w-full truncate text-[10px] text-zinc-400">{clip.ms > 0 ? fmtTime(shownMs) : t.auto}{clip.conditional ? ` · ${t.cond}` : ''}</span>
                        </button>
                        {!easy && clip.ms > 0 && (
                          <button type="button" aria-label={`${t.trim} ${clip.label}`} onPointerDown={(e) => startTrim(clip, e)} onPointerMove={(e) => moveTrim(clip, e)} onPointerUp={(e) => endTrim(clip, e)} onPointerCancel={() => { trimRef.current = null; setTrimPreview(null); }} onKeyDown={(e) => handleTrimKey(clip, e)} className="w-2 shrink-0 cursor-ew-resize touch-none bg-zinc-700/80 hover:bg-sky-400" />
                        )}
                      </div>
                    );
                  })}
                </div>
                {clips.some(c => c.audio) && (
                  <div>
                    <span className="text-zinc-300">Audio · {t === COPY.it ? 'stessa sequenza' : 'same sequence'}</span>
                    <div className="relative flex overflow-hidden rounded border border-zinc-800 bg-zinc-900">
                      {!hasUnknown && totalMs > 0 && <span aria-hidden="true" style={{left: (clampedPlayhead * 100 / totalMs) + '%'}} className="pointer-events-none absolute inset-y-0 z-10 w-0.5 bg-sky-400" />}
                      {segments.map(({clip,start},i) => {
                        const state = clip.audio === 'off' ? (t === COPY.it ? 'Muto' : 'Muted') :
                          clip.audio === 'inherit' ? (t === COPY.it ? 'Zona' : 'Zone') : 'Audio';
                        const style = {width: (hasUnknown ? 100 / clips.length : clip.ms * 100 / totalMs) + '%'};
                        if (!clip.audio) return <span className="min-w-8" key={clip.id} style={style} />;
                        return <button key={clip.id} type="button" style={style}
                          aria-label={state+' · '+clip.label} aria-pressed={selectedIndex===i}
                          className={'min-w-8 truncate border-r border-zinc-900 px-1 py-1.5 text-zinc-50 '+(clip.audio==='off'?'bg-zinc-700':'bg-teal-700')}
                          onClick={() => {setSelectedId(clip.id); if (!hasUnknown) setPlayheadMs(start);}}>
                          {state} · {clip.label}
                        </button>;
                      })}
                    </div>
                  </div>
                )}
              </div>
            </div>
            {!hasUnknown && totalMs > 0 && (
              <input type="range" min={0} max={totalMs} step={100} value={clampedPlayhead} aria-label={t.scrubber} onChange={(e) => handleScrub(Number(e.target.value))} className="w-full accent-sky-400" />
            )}
            {selected && selectedSeg && (
              <div className="flex flex-wrap items-center justify-between gap-2 text-zinc-300">
                <div className="min-w-0 break-all">
                  <span className="font-medium text-zinc-100">#{selectedIndex + 1} {selected.label}</span>
                  {' · '}{t.duration}: {selected.ms > 0 ? fmtTime(trimPreview?.id === selected.id ? trimPreview.ms : selected.ms) : t.auto}
                  {!hasUnknown && ` · ${t.start}: ${fmtTime(selectedSeg.start)} · ${t.end}: ${fmtTime(selectedSeg.end)}`}
                </div>
                <div className="flex flex-wrap items-center gap-1">
                  <button type="button" disabled={selectedIndex <= 0} onClick={() => onMove(selectedIndex, selectedIndex - 1)} className="rounded border border-zinc-700 bg-zinc-900 px-2 py-1.5 disabled:opacity-50">{t.earlier}</button>
                  <button type="button" disabled={selectedIndex >= clips.length - 1} onClick={() => onMove(selectedIndex, selectedIndex + 1)} className="rounded border border-zinc-700 bg-zinc-900 px-2 py-1.5 disabled:opacity-50">{t.later}</button>
                  {!easy && (
                    <>
                      <button type="button" aria-label={t.dec} disabled={selected.ms <= 1000} onClick={() => onResize(selected.id, Math.max(1000, selected.ms - 1000))} className="rounded border border-zinc-700 bg-zinc-900 px-2 py-1.5 disabled:opacity-50">-1s</button>
                      <button type="button" aria-label={t.inc} disabled={selected.ms <= 0 || selected.ms > 3599000} onClick={() => onResize(selected.id, selected.ms + 1000)} className="rounded border border-zinc-700 bg-zinc-900 px-2 py-1.5 disabled:opacity-50">+1s</button>
                      <button type="button" aria-pressed={snap} onClick={() => setSnap(v => !v)}
                        className={`rounded border px-2 py-1 ${snap ? 'bg-sky-700 border-sky-400 text-zinc-50' : 'bg-zinc-900 border-zinc-700'}`}>
                        {t === COPY.it ? 'Snap magnetico' : 'Magnetic snap'} · {snap ? 'ON' : 'OFF'}
                      </button>
                      {ZOOMS.map((z) => (
                        <button key={z} type="button" aria-pressed={zoom === z} aria-label={`${t.zoom} ${z}x`} onClick={() => setZoom(z)} className={`rounded border px-1.5 py-1 ${zoom === z ? 'border-sky-400 bg-sky-700 text-zinc-50' : 'border-zinc-700 bg-zinc-900'}`}>{z}x</button>
                      ))}
                    </>
                  )}
                </div>
              </div>
            )}
            {!easy && !hasUnknown && diffMs > 0 && (
              <p role="status" className="text-amber-200">{t === COPY.it
                ? `Mancano ${fmtTime(diffMs)} all’obiettivo. La playlist riparte subito, senza pause.`
                : `${fmtTime(diffMs)} short of the target. The playlist loops without a gap.`}</p>
            )}
            {!easy && (
              <div className="flex flex-wrap items-center justify-between gap-2 border-t border-zinc-800 pt-2">
                <div className="flex flex-wrap items-center gap-1">
                  <span className="text-zinc-400">{t.target}:</span>
                  {TARGET_LOOPS.map((s) => (
                    <button key={s} type="button" aria-pressed={targetSec === s} onClick={() => setTargetSec(s)} className={`rounded border px-2 py-0.5 ${targetSec === s ? 'border-sky-400 bg-sky-700 text-zinc-50' : 'border-zinc-700 bg-zinc-900'}`}>{s}s</button>
                  ))}
                  {!hasUnknown && (
                    <span className={diffMs < 0 ? 'ml-1 text-rose-300' : 'ml-1 text-green-300'}>
                      {diffMs > 0 ? `${t.remaining}: ${fmtTime(diffMs)}` : diffMs < 0 ? `${t.over}: ${fmtTime(-diffMs)}` : t.exact}
                    </span>
                  )}
                </div>
                <button type="button" disabled={!canFit} onClick={() => canFit && selected && onResize(selected.id, fitMs)} className="rounded border border-sky-500/60 bg-sky-700 px-2 py-1 text-zinc-50 disabled:border-zinc-800 disabled:bg-zinc-900 disabled:text-zinc-400">{t.fit}</button>
              </div>
            )}
          </>
        )}
      </div>
    </TimelinePanel>
  );
}
