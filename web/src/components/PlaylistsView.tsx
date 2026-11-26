import React, { useState } from 'react';
import { Clock, ListVideo, Plus, Trash2 } from 'lucide-react';
import { api } from '../api';
import type { MediaAsset, Playlist, PlaylistItemSpec } from '../types';

interface PlaylistsViewProps {
  playlists: Playlist[];
  media: MediaAsset[];
  onRefresh: () => Promise<void>;
  onNotify: (msg: string) => void;
}

export const PlaylistsView: React.FC<PlaylistsViewProps> = ({
  playlists,
  media,
  onRefresh,
  onNotify,
}) => {
  const [name, setName] = useState('');
  const [syncEnabled, setSyncEnabled] = useState(true);
  const [items, setItems] = useState<PlaylistItemSpec[]>([]);
  const [webUrl, setWebUrl] = useState('');
  const [daypartStart, setDaypartStart] = useState('');
  const [daypartEnd, setDaypartEnd] = useState('');
  const [transition, setTransition] = useState<'fade' | 'slide' | 'none'>('fade');

  const buildScheduleRule = () =>
    daypartStart && daypartEnd
      ? { start_hhmm: daypartStart, end_hhmm: daypartEnd }
      : undefined;

  const addMediaItem = (asset: MediaAsset) => {
    const type: PlaylistItemSpec['type'] = asset.mime_type.startsWith('video/')
      ? 'video'
      : asset.mime_type.startsWith('audio/')
      ? 'audio'
      : asset.mime_type === 'application/pdf'
      ? 'pdf'
      : asset.mime_type === 'application/vnd.whysignage.html5+zip'
      ? 'web'
      : 'image';
    setItems((prev) => [
      ...prev,
      {
        id: `it-${Date.now()}-${prev.length}`,
        media_id: asset.id,
        type,
        duration_ms: asset.duration_ms || 10000,
        order: prev.length,
        transition,
        schedule_rule: buildScheduleRule(),
      },
    ]);
  };

  const addWebItem = () => {
    if (!webUrl.trim()) return;
    setItems((prev) => [
      ...prev,
      {
        id: `it-${Date.now()}-${prev.length}`,
        type: 'web',
        url: webUrl.trim(),
        duration_ms: 15000,
        order: prev.length,
        transition,
        schedule_rule: buildScheduleRule(),
      },
    ]);
    setWebUrl('');
  };

  const handleSave = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!name.trim()) return;
    await api.createPlaylist({
      name: name.trim(),
      sync_enabled: syncEnabled,
      epoch_anchor_ms: 1767225600000,
      items,
    });
    setName('');
    setItems([]);
    await onRefresh();
    onNotify('Playlist creata con successo');
  };

  return (
    <div className="grid grid-cols-1 lg:grid-cols-2 gap-6">
      <form onSubmit={handleSave} className="rounded-xl border border-slate-800 bg-slate-900/70 p-4 sm:p-5 space-y-4">
        <h3 className="text-sm font-semibold text-white flex items-center gap-2">
          <Plus className="w-4 h-4 text-indigo-400" />
          Nuova Playlist
        </h3>

        <div>
          <label className="block text-xs text-slate-300 mb-1">Nome Playlist</label>
          <input
            type="text"
            required
            value={name}
            onChange={(e) => setName(e.target.value)}
            placeholder="es. Promo Ingresso Sync"
            className="w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-white"
          />
        </div>

        <label className="flex items-center gap-2 text-xs text-slate-200 cursor-pointer">
          <input
            type="checkbox"
            checked={syncEnabled}
            onChange={(e) => setSyncEnabled(e.target.checked)}
            className="rounded border-slate-600"
          />
          <Clock className="w-3.5 h-3.5 text-indigo-400" />
          Sincronizzazione Deterministica Multi-Schermo (NTP / Epoch)
        </label>

        <div className="grid grid-cols-2 gap-2 text-xs">
          <label className="block text-slate-400">
            Dayparting Dalle (opzionale HH:MM)
            <input
              type="time"
              value={daypartStart}
              onChange={(e) => setDaypartStart(e.target.value)}
              className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-white"
            />
          </label>
          <label className="block text-slate-400">
            Dayparting Alle (opzionale HH:MM)
            <input
              type="time"
              value={daypartEnd}
              onChange={(e) => setDaypartEnd(e.target.value)}
              className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-white"
            />
          </label>
        </div>

        <label className="block text-xs text-slate-400">
          Transizione Elemento
          <select
            aria-label="Transizione Elemento"
            value={transition}
            onChange={(e) => setTransition(e.target.value as 'fade' | 'slide' | 'none')}
            className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-white"
          >
            <option value="fade">Fade</option>
            <option value="slide">Slide</option>
            <option value="none">None (Taglio Netto)</option>
          </select>
        </label>

        <div>
          <div className="text-xs text-slate-400 mb-1.5">Aggiungi da Libreria Media:</div>
          <div className="flex flex-wrap gap-1.5">
            {media.map((m) => (
              <button
                type="button"
                key={m.id}
                onClick={() => addMediaItem(m)}
                className="rounded-md bg-slate-800 hover:bg-indigo-600/40 px-2.5 py-1 text-xs text-slate-200"
              >
                + {m.filename}
              </button>
            ))}
          </div>
        </div>

        <div className="flex gap-2">
          <input
            type="url"
            value={webUrl}
            onChange={(e) => setWebUrl(e.target.value)}
            placeholder="https://... (pagina web/widget)"
            className="flex-1 rounded-lg border border-slate-700 bg-slate-950 px-3 py-1.5 text-xs text-white"
          />
          <button
            type="button"
            onClick={addWebItem}
            className="rounded-lg bg-slate-800 hover:bg-slate-700 px-3 py-1.5 text-xs font-semibold text-white"
          >
            + Web
          </button>
        </div>

        <div className="space-y-1.5">
          {items.map((it, idx) => (
            <div
              key={it.id}
              className="flex items-center justify-between rounded-lg bg-slate-950 px-3 py-2 text-xs"
            >
              <span className="text-slate-200">
                #{idx + 1} [{it.type}] {it.media_id || it.url} ({it.duration_ms / 1000}s)
              </span>
              <button
                type="button"
                onClick={() => setItems((prev) => prev.filter((x) => x.id !== it.id))}
                className="text-rose-400"
              >
                <Trash2 className="w-3.5 h-3.5" />
              </button>
            </div>
          ))}
        </div>

        <button
          type="submit"
          className="w-full rounded-lg bg-indigo-600 hover:bg-indigo-500 py-2 text-sm font-semibold text-white"
        >
          Salva Playlist
        </button>
      </form>

      <div className="rounded-xl border border-slate-800 bg-slate-900/70 p-4 sm:p-5 space-y-3">
        <h3 className="text-sm font-semibold text-white flex items-center gap-2">
          <ListVideo className="w-4 h-4 text-indigo-400" />
          Playlist Esistenti ({playlists.length})
        </h3>
        {playlists.map((pl) => (
          <div
            key={pl.id}
            className="flex items-center justify-between rounded-xl border border-slate-800 bg-slate-950/60 p-3"
          >
            <div>
              <div className="font-semibold text-sm text-white">{pl.name}</div>
              <div className="text-xs text-slate-400">
                {pl.items.length} elementi •{' '}
                {pl.sync_enabled ? 'Sync NTP/Epoch Attivo' : 'Loop Standard'}
              </div>
            </div>
            <button
              onClick={async () => {
                await api.deletePlaylist(pl.id);
                await onRefresh();
              }}
              className="text-slate-500 hover:text-rose-400"
            >
              <Trash2 className="w-4 h-4" />
            </button>
          </div>
        ))}
      </div>
    </div>
  );
};
