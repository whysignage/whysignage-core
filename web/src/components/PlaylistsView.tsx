import React, { useState } from 'react';
import { ArrowDown, ArrowUp, Clock, ListVideo, Pencil, Plus, Trash2, X } from 'lucide-react';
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
  const [editingId, setEditingId] = useState<string | null>(null);
  const [name, setName] = useState('');
  const [syncEnabled, setSyncEnabled] = useState(true);
  const [items, setItems] = useState<PlaylistItemSpec[]>([]);
  const [webUrl, setWebUrl] = useState('');
  const [daypartStart, setDaypartStart] = useState('');
  const [daypartEnd, setDaypartEnd] = useState('');
  const [transition, setTransition] = useState<'fade' | 'slide' | 'none'>('fade');

  const resolveItemLabel = (it: PlaylistItemSpec) =>
    media.find((m) => m.id === it.media_id)?.filename || it.media_id || it.url || 'Elemento';

  const buildScheduleRule = () =>
    daypartStart && daypartEnd
      ? { start_hhmm: daypartStart, end_hhmm: daypartEnd }
      : undefined;

  const startEdit = (pl: Playlist) => {
    const initialTr =
      (pl.items.find((it) => it.transition)?.transition as 'fade' | 'slide' | 'none' | undefined) ||
      'fade';
    setEditingId(pl.id);
    setName(pl.name);
    setSyncEnabled(pl.sync_enabled);
    setTransition(initialTr);
    setItems(
      [...pl.items]
        .sort((a, b) => a.order - b.order)
        .map((it, idx) => ({ ...it, order: idx, transition: it.transition || initialTr }))
    );
  };

  const cancelEdit = () => {
    setEditingId(null);
    setName('');
    setSyncEnabled(true);
    setTransition('fade');
    setItems([]);
  };

  const handleGlobalTransitionChange = (nextTr: 'fade' | 'slide' | 'none') => {
    setTransition(nextTr);
    setItems((prev) => prev.map((it) => ({ ...it, transition: nextTr })));
  };

  const updateItemTransition = (id: string, nextTr: 'fade' | 'slide' | 'none') => {
    setItems((prev) => prev.map((it) => (it.id === id ? { ...it, transition: nextTr } : it)));
  };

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

  const moveItem = (idx: number, delta: -1 | 1) => {
    setItems((prev) => {
      const target = idx + delta;
      if (target < 0 || target >= prev.length) return prev;
      const copy = [...prev];
      const [picked] = copy.splice(idx, 1);
      copy.splice(target, 0, picked);
      return copy.map((it, i) => ({ ...it, order: i }));
    });
  };

  const updateItemDurationSec = (id: string, sec: number) => {
    const safeSec = Number.isFinite(sec) ? Math.max(1, Math.min(3600, Math.round(sec))) : 10;
    setItems((prev) =>
      prev.map((it) => (it.id === id ? { ...it, duration_ms: safeSec * 1000 } : it))
    );
  };

  const handleSave = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!name.trim()) return;
    const normalizedItems = items.map((it, idx) => ({
      ...it,
      order: idx,
      transition: it.transition || transition,
    }));
    if (editingId) {
      await api.updatePlaylist(editingId, {
        name: name.trim(),
        sync_enabled: syncEnabled,
        epoch_anchor_ms: 1767225600000,
        items: normalizedItems,
      });
      cancelEdit();
      await onRefresh();
      onNotify('Playlist aggiornata e sincronizzata sugli schermi');
      return;
    }

    await api.createPlaylist({
      name: name.trim(),
      sync_enabled: syncEnabled,
      epoch_anchor_ms: 1767225600000,
      items: normalizedItems,
    });
    setName('');
    setItems([]);
    await onRefresh();
    onNotify('Playlist creata con successo');
  };

  return (
    <div className="grid grid-cols-1 lg:grid-cols-2 gap-6">
      <form onSubmit={handleSave} className="rounded-xl border border-slate-800 bg-slate-900/70 p-4 sm:p-5 space-y-4">
        <div className="flex items-center justify-between gap-2">
          <h3 className="text-sm font-semibold text-white flex items-center gap-2">
            {editingId ? <Pencil className="w-4 h-4 text-amber-400" /> : <Plus className="w-4 h-4 text-indigo-400" />}
            {editingId ? 'Modifica Playlist' : 'Nuova Playlist'}
          </h3>
          {editingId && (
            <button
              type="button"
              onClick={cancelEdit}
              className="inline-flex items-center gap-1 rounded-lg border border-slate-700 px-2.5 py-1 text-xs text-slate-300 hover:bg-slate-800"
            >
              <X className="w-3.5 h-3.5" /> Annulla
            </button>
          )}
        </div>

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
          Transizione Elemento (applica a tutti gli elementi)
          <select
            aria-label="Transizione Elemento"
            value={transition}
            onChange={(e) =>
              handleGlobalTransitionChange(e.target.value as 'fade' | 'slide' | 'none')
            }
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
              className="flex items-center justify-between gap-2 rounded-lg bg-slate-950 px-3 py-2 text-xs"
            >
              <span className="text-slate-200 truncate flex-1">
                #{idx + 1} [{it.type}] {resolveItemLabel(it)}
              </span>
              <div className="flex items-center gap-1.5 shrink-0">
                <select
                  aria-label={`Transizione elemento ${idx + 1}`}
                  value={it.transition || transition}
                  onChange={(e) =>
                    updateItemTransition(it.id, e.target.value as 'fade' | 'slide' | 'none')
                  }
                  className="rounded border border-slate-700 bg-slate-900 px-1.5 py-0.5 text-[11px] text-slate-200"
                >
                  <option value="fade">Fade</option>
                  <option value="slide">Slide</option>
                  <option value="none">None</option>
                </select>
                <input
                  type="number"
                  min={1}
                  max={3600}
                  aria-label={`Durata secondi elemento ${idx + 1}`}
                  value={Math.max(1, Math.round(it.duration_ms / 1000))}
                  onChange={(e) => updateItemDurationSec(it.id, Number(e.target.value))}
                  className="w-14 rounded border border-slate-700 bg-slate-900 px-1.5 py-0.5 text-right text-white font-mono"
                />
                <span className="text-slate-400">s</span>
                <button
                  type="button"
                  aria-label={`Sposta su elemento ${idx + 1}`}
                  disabled={idx === 0}
                  onClick={() => moveItem(idx, -1)}
                  className="rounded p-1 text-slate-400 hover:text-white disabled:opacity-30"
                >
                  <ArrowUp className="w-3.5 h-3.5" />
                </button>
                <button
                  type="button"
                  aria-label={`Sposta giu elemento ${idx + 1}`}
                  disabled={idx === items.length - 1}
                  onClick={() => moveItem(idx, 1)}
                  className="rounded p-1 text-slate-400 hover:text-white disabled:opacity-30"
                >
                  <ArrowDown className="w-3.5 h-3.5" />
                </button>
                <button
                  type="button"
                  aria-label={`Rimuovi elemento ${idx + 1}`}
                  onClick={() =>
                    setItems((prev) =>
                      prev.filter((x) => x.id !== it.id).map((x, i) => ({ ...x, order: i }))
                    )
                  }
                  className="rounded p-1 text-rose-400 hover:bg-rose-500/10"
                >
                  <Trash2 className="w-3.5 h-3.5" />
                </button>
              </div>
            </div>
          ))}
        </div>

        <button
          type="submit"
          className="w-full rounded-lg bg-indigo-600 hover:bg-indigo-500 py-2 text-sm font-semibold text-white"
        >
          {editingId ? 'Salva Modifiche' : 'Salva Playlist'}
        </button>
      </form>

      <div className="rounded-xl border border-slate-800 bg-slate-900/70 p-4 sm:p-5 space-y-3">
        <h3 className="text-sm font-semibold text-white flex items-center gap-2">
          <ListVideo className="w-4 h-4 text-indigo-400" />
          Playlist Esistenti ({playlists.length})
        </h3>
        {playlists.map((pl) => {
          const previewLabels = pl.items
            .slice(0, 3)
            .map((it) => resolveItemLabel(it))
            .join(' → ');
          const trValues = Array.from(
            new Set(pl.items.map((it) => it.transition || 'fade'))
          );
          const trLabel =
            pl.items.length === 0
              ? 'Fade'
              : trValues.length === 1
              ? trValues[0] === 'slide'
                ? 'Slide'
                : trValues[0] === 'none'
                ? 'None'
                : 'Fade'
              : 'Mista';
          return (
            <div
              key={pl.id}
              className={`flex items-center justify-between gap-3 rounded-xl border p-3 ${
                editingId === pl.id
                  ? 'border-amber-500/50 bg-amber-500/10'
                  : 'border-slate-800 bg-slate-950/60'
              }`}
            >
              <div className="min-w-0">
                <div className="font-semibold text-sm text-white truncate">{pl.name}</div>
                <div className="text-xs text-slate-400">
                  {pl.items.length} elementi •{' '}
                  {pl.sync_enabled ? 'Sync NTP/Epoch Attivo' : 'Loop Sequenziale'} •{' '}
                  Transizione: {trLabel}
                </div>
                {previewLabels && (
                  <div className="text-[11px] text-slate-500 truncate mt-0.5">
                    {previewLabels}
                    {pl.items.length > 3 ? ` (+${pl.items.length - 3})` : ''}
                  </div>
                )}
              </div>
              <div className="flex items-center gap-2 shrink-0">
                <button
                  type="button"
                  onClick={() => startEdit(pl)}
                  className="inline-flex items-center gap-1 rounded-lg border border-slate-700 hover:border-indigo-500 bg-slate-900 px-2.5 py-1.5 text-xs font-semibold text-slate-200"
                >
                  <Pencil className="w-3.5 h-3.5 text-indigo-400" />
                  Modifica
                </button>
                <button
                  type="button"
                  aria-label={`Elimina playlist ${pl.name}`}
                  onClick={async () => {
                    if (editingId === pl.id) cancelEdit();
                    await api.deletePlaylist(pl.id);
                    await onRefresh();
                  }}
                  className="rounded p-1.5 text-slate-500 hover:text-rose-400"
                >
                  <Trash2 className="w-4 h-4" />
                </button>
              </div>
            </div>
          );
        })}
      </div>
    </div>
  );
};
