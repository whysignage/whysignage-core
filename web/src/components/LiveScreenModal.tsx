import React, { useEffect, useRef, useState } from 'react';
import { Radio, Square, Video, X } from 'lucide-react';
import { api } from '../api';
import type { LiveFrameEvent, LiveStreamSession } from '../types';
import { useI18n } from '../i18n';
import { ModalDialog } from './ModalDialog';

interface LiveScreenModalProps {
  deviceId: string;
  deviceName: string;
  liveFrame?: LiveFrameEvent;
  onClose: () => void;
  onNotify: (msg: string) => void;
}

export const LiveScreenModal: React.FC<LiveScreenModalProps> = ({
  deviceId,
  deviceName,
  liveFrame,
  onClose,
  onNotify,
}) => {
  const { t } = useI18n();
  const [fps, setFps] = useState(2);
  const [quality, setQuality] = useState<'low' | 'medium' | 'high'>('medium');
  const [session, setSession] = useState<LiveStreamSession | null>(null);
  const [streaming, setStreaming] = useState(false);
  const [busy, setBusy] = useState(false);
  const streamingRef = useRef(false);
  streamingRef.current = streaming;

  useEffect(() => {
    let cancelled = false;
    void api
      .getLiveStreamStatus?.(deviceId)
      ?.then((res) => {
        if (cancelled) return;
        if (res?.active && res.session) {
          setSession(res.session);
          setStreaming(true);
        }
      })
      .catch(() => {});
    return () => {
      cancelled = true;
      if (streamingRef.current) {
        streamingRef.current = false;
        void api.stopLiveStream(deviceId).catch(() => {});
      }
    };
  }, [deviceId]);

  const handleStart = async () => {
    setBusy(true);
    try {
      const res = await api.startLiveStream(deviceId, { fps, max_duration_sec: 120, quality });
      setSession(res.session);
      setStreaming(true);
      onNotify(
        res.dispatched_ws
          ? `Streaming live avviato su ${deviceName} (${fps} FPS)`
          : `Sessione stream creata (in attesa che ${deviceName} sia connesso)`
      );
    } catch (err) {
      onNotify(err instanceof Error ? err.message : 'Errore avvio streaming live');
    } finally {
      setBusy(false);
    }
  };

  const handleStop = async () => {
    setBusy(true);
    try {
      await api.stopLiveStream(deviceId);
      setStreaming(false);
      setSession(null);
      onNotify(`Streaming live interrotto su ${deviceName}`);
    } catch (err) {
      onNotify(err instanceof Error ? err.message : 'Errore stop streaming live');
    } finally {
      setBusy(false);
    }
  };

  const handleDismiss = async () => {
    if (streamingRef.current) {
      streamingRef.current = false;
      setStreaming(false);
      await api.stopLiveStream(deviceId).catch(() => {});
    }
    onClose();
  };

  return (
    <ModalDialog
      ariaLabel={`Streaming Live Schermo ${deviceName}`}
      onClose={() => {
        void handleDismiss();
      }}
    >
      <div className="w-full max-w-3xl rounded-2xl border border-slate-800 bg-[var(--ws-panel)] p-5 space-y-4 shadow-2xl">
        <div className="flex items-center justify-between gap-2">
          <div className="flex items-center gap-2.5">
            <Video className="w-5 h-5 text-emerald-400" />
            <div>
              <h4 className="font-bold text-white text-sm flex items-center gap-2">
                Streaming Live Schermo — {deviceName}
                {streaming && (
                  <span className="inline-flex items-center gap-1 rounded-full bg-rose-500/20 border border-rose-500/40 px-2 py-0.5 text-[10px] font-bold text-rose-300">
                    <Radio className="w-3 h-3 animate-pulse" />{' '}
                    {liveFrame ? `${t('stream.active')} · ${session?.fps ?? fps} FPS` : t('stream.connecting')}
                  </span>
                )}
              </h4>
              <p className="text-[11px] font-mono text-slate-400">{deviceId}</p>
            </div>
          </div>
          <button
            type="button"
            aria-label="Chiudi Streaming Live"
            onClick={() => {
              void handleDismiss();
            }}
            className="rounded-lg p-1.5 text-slate-400 hover:bg-slate-800 hover:text-white"
          >
            <X className="w-4 h-4" />
          </button>
        </div>

        <div className="flex flex-wrap items-center justify-between gap-3 rounded-xl border border-slate-800 bg-slate-950 px-3.5 py-2.5 text-xs">
          <div className="flex flex-wrap items-center gap-3">
            <label className="flex items-center gap-1.5 text-slate-300">
              <span>FPS</span>
              <select
                aria-label="FPS Streaming"
                value={fps}
                disabled={streaming}
                onChange={(e) => setFps(Number(e.target.value))}
                className="rounded border border-slate-700 bg-slate-900 px-2 py-1 text-white"
              >
                <option value={1}>1 fps</option>
                <option value={2}>2 fps (Default)</option>
                <option value={3}>3 fps</option>
                <option value={5}>5 fps</option>
              </select>
            </label>
            <label className="flex items-center gap-1.5 text-slate-300">
              <span>Qualità</span>
              <select
                aria-label="Qualità Streaming"
                value={quality}
                disabled={streaming}
                onChange={(e) => setQuality(e.target.value as 'low' | 'medium' | 'high')}
                className="rounded border border-slate-700 bg-slate-900 px-2 py-1 text-white"
              >
                <option value="low">Bassa</option>
                <option value="medium">Media</option>
                <option value="high">Alta</option>
              </select>
            </label>
          </div>

          <div className="flex items-center gap-2">
            {streaming ? (
              <button
                disabled={busy}
                onClick={handleStop}
                className="inline-flex items-center gap-1.5 rounded-lg bg-rose-600 hover:bg-rose-500 px-3.5 py-1.5 font-semibold text-white"
              >
                <Square className="w-3.5 h-3.5" /> Ferma Streaming
              </button>
            ) : (
              <button
                disabled={busy}
                onClick={handleStart}
                className="inline-flex items-center gap-1.5 rounded-lg bg-emerald-600 hover:bg-emerald-500 px-3.5 py-1.5 font-semibold text-white"
              >
                <Radio className="w-3.5 h-3.5" /> Avvia Streaming
              </button>
            )}
          </div>
        </div>

        <div className="rounded-xl border border-slate-700/80 bg-slate-800/60 p-4 min-h-[280px] flex flex-col items-center justify-center gap-2 overflow-hidden">
          {liveFrame?.frame_b64 ? (
            <>
              <div
                data-testid="live-screen-bezel"
                className="inline-flex rounded-md border-2 border-sky-400/80 ring-2 ring-slate-950 bg-black overflow-hidden shadow-2xl"
              >
                <img
                  src={`data:${liveFrame.mime_type || 'image/png'};base64,${liveFrame.frame_b64}`}
                  alt={`Live stream ${deviceName}`}
                  className="block max-h-[420px] max-w-full w-auto h-auto"
                />
              </div>
              <span className="text-[10px] text-slate-400">Bordo fisico schermo</span>
            </>
          ) : (
            <div className="text-xs text-slate-400 p-8 text-center">
              {streaming
                ? 'In attesa dei frame in tempo reale dal dispositivo...'
                : 'Premi "Avvia Streaming" per osservare in tempo reale lo schermo remoto (max 120s per sessione).'}
            </div>
          )}
        </div>

        <div className="flex items-center justify-between text-[11px] text-slate-400">
          <span>
            Frame seq: {liveFrame?.seq ?? 0} {session ? `• Sessione ${session.stream_id}` : ''}
          </span>
          <span>
            {liveFrame?.captured_at ? `Ultimo frame: ${liveFrame.captured_at.slice(0, 19)}` : 'On-demand'}
          </span>
        </div>
      </div>
    </ModalDialog>
  );
};
