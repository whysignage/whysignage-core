import React, { useMemo, useRef, useState } from 'react';
import {
  ArrowDown,
  ArrowUp,
  Clock,
  FileText,
  Film,
  GripVertical,
  Image as ImageIcon,
  ListVideo,
  Music,
  Pencil,
  Plus,
  Search,
  Sparkles,
  Tag,
  Trash2,
  Volume2,
  VolumeX,
  X,
} from 'lucide-react';
import { api, getMediaContentUrl } from '../api';
import type {
  MediaAsset,
  Playlist,
  PlaylistItemSpec,
  TransitionDirection,
  TransitionType,
} from '../types';
import {
  DIRECTION_OPTIONS,
  TRANSITION_OPTIONS,
  formatDuration,
  isDirectionalTransition,
  transitionLabel,
} from '../utils/mediaProbe';

interface PlaylistsViewProps {
  playlists: Playlist[];
  media: MediaAsset[];
  onRefresh: () => Promise<void>;
  onNotify: (msg: string) => void;
}

function formatSecondsDraft(ms: number): string {
  if (!Number.isFinite(ms) || ms <= 0) return '10';
  return (ms / 1000).toFixed(3).replace(/\.?0+$/, '');
}

function parseDurationDraftMs(raw: string): number | null {
  const normalized = raw.trim().replace(',', '.');
  if (!normalized || !/^\d+(\.\d+)?$/.test(normalized)) return null;
  const sec = Number(normalized);
  if (!Number.isFinite(sec) || sec < 0.5 || sec > 3600) return null;
  return Math.round(sec * 1000);
}

export const PlaylistsView: React.FC<PlaylistsViewProps> = ({
  playlists,
  media,
  onRefresh,
  onNotify,
}) => {
  const [editorOpen, setEditorOpen] = useState<boolean>(playlists.length === 0);
  const [editingId, setEditingId] = useState<string | null>(null);
  const [name, setName] = useState('');
  const [syncEnabled, setSyncEnabled] = useState(true);
  const [items, setItems] = useState<PlaylistItemSpec[]>([]);
  const [durationDrafts, setDurationDrafts] = useState<Record<string, string>>({});
  const [durationError, setDurationError] = useState('');
  const [webUrl, setWebUrl] = useState('');
  const [daypartStart, setDaypartStart] = useState('');
  const [daypartEnd, setDaypartEnd] = useState('');
  const [defaultTransition, setDefaultTransition] = useState<TransitionType>('fade');
  const [defaultDirection, setDefaultDirection] = useState<TransitionDirection>('left');

  // Media picker search & tag filters
  const [mediaQuery, setMediaQuery] = useState('');
  const [mediaTypeFilter, setMediaTypeFilter] = useState<
    'all' | 'video' | 'image' | 'pdf' | 'audio'
  >('all');
  const [mediaTagFilter, setMediaTagFilter] = useState('');

  // Smooth drag & drop state
  const [draggingId, setDraggingId] = useState<string | null>(null);
  const [disableRowDrag, setDisableRowDrag] = useState(false);
  const draggingIdRef = useRef<string | null>(null);

  const findAsset = (mediaId?: string) => media.find((m) => m.id === mediaId);

  const resolveItemLabel = (it: PlaylistItemSpec) =>
    findAsset(it.media_id)?.filename || it.media_id || it.url || 'Elemento';

  const buildScheduleRule = () =>
    daypartStart && daypartEnd
      ? { start_hhmm: daypartStart, end_hhmm: daypartEnd }
      : undefined;

  const allTags = useMemo(() => {
    const map = new Map<string, string>();
    for (const m of media) {
      for (const t of m.tags || []) {
        const clean = t.trim();
        if (clean && !map.has(clean.toLowerCase())) {
          map.set(clean.toLowerCase(), clean);
        }
      }
    }
    return Array.from(map.values()).sort((a, b) => a.localeCompare(b));
  }, [media]);

  const filteredMedia = useMemo(() => {
    const q = mediaQuery.trim().toLowerCase();
    return media.filter((m) => {
      if (mediaTypeFilter !== 'all') {
        if (mediaTypeFilter === 'pdf') {
          if (m.mime_type !== 'application/pdf') return false;
        } else if (!m.mime_type.startsWith(`${mediaTypeFilter}/`)) {
          return false;
        }
      }
      if (mediaTagFilter) {
        const hasTag = (m.tags || []).some(
          (t) => t.toLowerCase() === mediaTagFilter.toLowerCase()
        );
        if (!hasTag) return false;
      }
      if (q) {
        const inName = m.filename.toLowerCase().includes(q);
        const inTags = (m.tags || []).some((t) => t.toLowerCase().includes(q));
        if (!inName && !inTags) return false;
      }
      return true;
    });
  }, [media, mediaQuery, mediaTypeFilter, mediaTagFilter]);

  const resetFormFields = () => {
    setEditingId(null);
    setName('');
    setSyncEnabled(true);
    setDefaultTransition('fade');
    setDefaultDirection('left');
    setItems([]);
    setDurationDrafts({});
    setDurationError('');
    setWebUrl('');
    setDaypartStart('');
    setDaypartEnd('');
    setMediaQuery('');
    setMediaTypeFilter('all');
    setMediaTagFilter('');
    setDraggingId(null);
    draggingIdRef.current = null;
  };

  const openNewEditor = () => {
    resetFormFields();
    setEditorOpen(true);
  };

  const startEdit = (pl: Playlist) => {
    const initialTr = (pl.default_transition ||
      pl.items.find((it) => it.transition)?.transition ||
      'fade') as TransitionType;
    const initialDir = (pl.default_transition_direction ||
      pl.items.find((it) => it.transition_direction)?.transition_direction ||
      'left') as TransitionDirection;
    const sortedItems = [...pl.items]
      .sort((a, b) => a.order - b.order)
      .map((it, idx) => ({
        ...it,
        order: idx,
        transition: it.transition || initialTr,
        transition_direction: it.transition_direction || initialDir,
      }));
    const drafts: Record<string, string> = {};
    for (const it of sortedItems) {
      drafts[it.id] = formatSecondsDraft(it.duration_ms);
    }

    setEditingId(pl.id);
    setName(pl.name);
    setSyncEnabled(pl.sync_enabled);
    setDefaultTransition(initialTr);
    setDefaultDirection(initialDir);
    setItems(sortedItems);
    setDurationDrafts(drafts);
    setDurationError('');
    setDraggingId(null);
    draggingIdRef.current = null;
    setEditorOpen(true);
  };

  const cancelEdit = () => {
    resetFormFields();
    setEditorOpen(false);
  };

  const handleGlobalTransitionChange = (nextTr: TransitionType) => {
    setDefaultTransition(nextTr);
    setItems((prev) =>
      prev.map((it) =>
        it.transition_override
          ? it
          : { ...it, transition: nextTr, transition_direction: defaultDirection }
      )
    );
  };

  const handleGlobalDirectionChange = (nextDir: TransitionDirection) => {
    setDefaultDirection(nextDir);
    setItems((prev) =>
      prev.map((it) => (it.transition_override ? it : { ...it, transition_direction: nextDir }))
    );
  };

  const updateItemTransition = (id: string, value: string) => {
    setItems((prev) =>
      prev.map((it) => {
        if (it.id !== id) return it;
        if (value === '__inherit__') {
          return {
            ...it,
            transition_override: false,
            transition: defaultTransition,
            transition_direction: defaultDirection,
          };
        }
        return {
          ...it,
          transition_override: true,
          transition: value as TransitionType,
          transition_direction: it.transition_direction || defaultDirection,
        };
      })
    );
  };

  const updateItemDirection = (id: string, dir: TransitionDirection) => {
    setItems((prev) =>
      prev.map((it) =>
        it.id === id ? { ...it, transition_override: true, transition_direction: dir } : it
      )
    );
  };

  const toggleItemAudio = (id: string) => {
    setItems((prev) =>
      prev.map((it) =>
        it.id === id ? { ...it, audio_enabled: !(it.audio_enabled ?? true) } : it
      )
    );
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
    const isVideoOrAudio = type === 'video' || type === 'audio';
    const newId = `it-${Date.now()}-${items.length}`;
    const durMs = asset.duration_ms > 0 ? asset.duration_ms : 10000;
    setItems((prev) => [
      ...prev,
      {
        id: newId,
        media_id: asset.id,
        type,
        duration_ms: durMs,
        order: prev.length,
        transition: defaultTransition,
        transition_direction: defaultDirection,
        transition_override: false,
        ...(isVideoOrAudio ? { audio_enabled: asset.has_audio ?? true } : {}),
        schedule_rule: buildScheduleRule(),
      },
    ]);
    setDurationDrafts((prev) => ({ ...prev, [newId]: formatSecondsDraft(durMs) }));
    setDurationError('');
  };

  const addWebItem = () => {
    if (!webUrl.trim()) return;
    const newId = `it-${Date.now()}-${items.length}`;
    setItems((prev) => [
      ...prev,
      {
        id: newId,
        type: 'web',
        url: webUrl.trim(),
        duration_ms: 15000,
        order: prev.length,
        transition: defaultTransition,
        transition_direction: defaultDirection,
        transition_override: false,
        schedule_rule: buildScheduleRule(),
      },
    ]);
    setDurationDrafts((prev) => ({ ...prev, [newId]: '15' }));
    setDurationError('');
    setWebUrl('');
  };

  const reorderById = (fromId: string, toId: string) => {
    if (!fromId || !toId || fromId === toId) return;
    setItems((prev) => {
      const fromIdx = prev.findIndex((it) => it.id === fromId);
      const toIdx = prev.findIndex((it) => it.id === toId);
      if (fromIdx < 0 || toIdx < 0 || fromIdx === toIdx) return prev;
      const copy = [...prev];
      const [picked] = copy.splice(fromIdx, 1);
      copy.splice(toIdx, 0, picked);
      return copy.map((it, i) => ({ ...it, order: i }));
    });
  };

  const reorderItem = (fromIdx: number, toIdx: number) => {
    if (fromIdx === toIdx || fromIdx < 0 || toIdx < 0) return;
    setItems((prev) => {
      if (fromIdx >= prev.length || toIdx >= prev.length) return prev;
      const copy = [...prev];
      const [picked] = copy.splice(fromIdx, 1);
      copy.splice(toIdx, 0, picked);
      return copy.map((it, i) => ({ ...it, order: i }));
    });
  };

  const moveItem = (idx: number, delta: -1 | 1) => {
    reorderItem(idx, idx + delta);
  };

  const handleDurationDraftChange = (id: string, raw: string) => {
    if (raw !== '' && !/^\d*([.,]\d*)?$/.test(raw.trim())) {
      return;
    }
    setDurationDrafts((prev) => ({ ...prev, [id]: raw }));
    setDurationError('');
    const parsedMs = parseDurationDraftMs(raw);
    if (parsedMs !== null) {
      setItems((prev) =>
        prev.map((it) => (it.id === id ? { ...it, duration_ms: parsedMs } : it))
      );
    }
  };

  const resetItemToVideoDuration = (id: string, exactMs: number) => {
    setItems((prev) =>
      prev.map((it) => (it.id === id ? { ...it, duration_ms: exactMs } : it))
    );
    setDurationDrafts((prev) => ({ ...prev, [id]: formatSecondsDraft(exactMs) }));
    setDurationError('');
  };

  const handleSave = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!name.trim()) return;

    const validatedItems: PlaylistItemSpec[] = [];
    for (let i = 0; i < items.length; i++) {
      const it = items[i];
      const draft = durationDrafts[it.id] ?? formatSecondsDraft(it.duration_ms);
      const parsedMs = parseDurationDraftMs(draft);
      if (parsedMs === null) {
        const msg = `Durata non valida per l'elemento #${i + 1}: inserisci un valore tra 0.5 e 3600 secondi.`;
        setDurationError(msg);
        onNotify(msg);
        return;
      }
      validatedItems.push({
        ...it,
        duration_ms: parsedMs,
        order: i,
        transition: it.transition_override ? it.transition || defaultTransition : defaultTransition,
        transition_direction: it.transition_override
          ? it.transition_direction || defaultDirection
          : defaultDirection,
      });
    }

    const payload = {
      name: name.trim(),
      sync_enabled: syncEnabled,
      epoch_anchor_ms: 1767225600000,
      default_transition: defaultTransition,
      default_transition_direction: defaultDirection,
      items: validatedItems,
    };

    if (editingId) {
      await api.updatePlaylist(editingId, payload);
      cancelEdit();
      await onRefresh();
      onNotify('Playlist aggiornata e sincronizzata sugli schermi');
      return;
    }

    await api.createPlaylist(payload);
    cancelEdit();
    await onRefresh();
    onNotify('Playlist creata con successo');
  };

  const totalPlaylistMs = items.reduce((acc, it) => acc + (it.duration_ms || 0), 0);

  const existingPlaylistsCard = (
    <div className="rounded-xl border border-slate-800 bg-slate-900/70 p-4 sm:p-5 space-y-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h3 className="text-sm font-semibold text-white flex items-center gap-2">
          <ListVideo className="w-4 h-4 text-indigo-400" />
          Playlist Esistenti ({playlists.length})
        </h3>
        {!editorOpen && (
          <button
            type="button"
            onClick={openNewEditor}
            className="inline-flex items-center gap-1.5 rounded-lg bg-indigo-600 hover:bg-indigo-500 px-3 py-1.5 text-xs font-semibold text-white"
          >
            <Plus className="w-3.5 h-3.5" />
            Nuova Playlist
          </button>
        )}
      </div>

      {playlists.length === 0 ? (
        <div className="text-xs text-slate-400 py-3">
          Nessuna playlist salvata. Compila il modulo per creare la prima playlist.
        </div>
      ) : (
        <div className="space-y-2.5">
          {playlists.map((pl) => {
            const previewLabels = [...pl.items]
              .sort((a, b) => a.order - b.order)
              .slice(0, 3)
              .map((it) => resolveItemLabel(it))
              .join(' → ');
            const defTr =
              pl.default_transition ||
              pl.items.find((it) => it.transition)?.transition ||
              'fade';
            const customCount = pl.items.filter((it) => it.transition_override).length;
            const cycleMs = pl.items.reduce((acc, it) => acc + (it.duration_ms || 0), 0);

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
                    {pl.items.length} elementi ({formatDuration(cycleMs)}) •{' '}
                    {pl.sync_enabled ? 'Sync NTP/Epoch Attivo' : 'Loop Sequenziale'} •{' '}
                    Transizione: {transitionLabel(defTr)}
                    {customCount > 0 ? ` (+${customCount} personalizzate)` : ''}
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
      )}
    </div>
  );

  if (!editorOpen) {
    return <div className="space-y-6">{existingPlaylistsCard}</div>;
  }

  return (
    <div className="space-y-6">
      <div className="grid grid-cols-1 xl:grid-cols-12 gap-6 items-start">
        {/* Left Column: Playlist Sequence Editor */}
        <form
          onSubmit={handleSave}
          className="xl:col-span-7 rounded-xl border border-slate-800 bg-slate-900/70 p-4 sm:p-5 space-y-4"
        >
          <div className="flex items-center justify-between gap-2">
            <h3 className="text-sm font-semibold text-white flex items-center gap-2">
              {editingId ? (
                <Pencil className="w-4 h-4 text-amber-400" />
              ) : (
                <Plus className="w-4 h-4 text-indigo-400" />
              )}
              {editingId ? 'Modifica Playlist' : 'Nuova Playlist'}
            </h3>
            <div className="flex items-center gap-2">
              {items.length > 0 && (
                <span className="rounded-full bg-slate-800 px-2.5 py-0.5 text-[11px] text-slate-300">
                  {items.length} slot • Ciclo {formatDuration(totalPlaylistMs)}
                </span>
              )}
              {(editingId || playlists.length > 0) && (
                <button
                  type="button"
                  onClick={cancelEdit}
                  className="inline-flex items-center gap-1 rounded-lg border border-slate-700 px-2.5 py-1 text-xs text-slate-300 hover:bg-slate-800"
                >
                  <X className="w-3.5 h-3.5" /> Annulla
                </button>
              )}
            </div>
          </div>

          <div className="grid grid-cols-1 md:grid-cols-2 gap-3">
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

            <div className="flex items-end pb-1">
              <label className="flex items-center gap-2 text-xs text-slate-200 cursor-pointer">
                <input
                  type="checkbox"
                  checked={syncEnabled}
                  onChange={(e) => setSyncEnabled(e.target.checked)}
                  className="rounded border-slate-600"
                />
                <Clock className="w-3.5 h-3.5 text-indigo-400 shrink-0" />
                Sincronizzazione Deterministica Multi-Schermo (NTP / Epoch)
              </label>
            </div>
          </div>

          {/* Playlist-level Transition + Direction */}
          <div className="grid grid-cols-1 sm:grid-cols-2 gap-3 rounded-lg border border-slate-800 bg-slate-950/60 p-3">
            <label className="block text-xs text-slate-300">
              Transizione Predefinita Playlist
              <select
                aria-label="Transizione Elemento"
                value={defaultTransition}
                onChange={(e) => handleGlobalTransitionChange(e.target.value as TransitionType)}
                className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-white"
              >
                {TRANSITION_OPTIONS.map((opt) => (
                  <option key={opt.value} value={opt.value}>
                    {opt.label}
                  </option>
                ))}
              </select>
            </label>

            {isDirectionalTransition(defaultTransition) ? (
              <label className="block text-xs text-slate-300">
                Direzione Transizione
                <select
                  aria-label="Direzione Transizione"
                  value={defaultDirection}
                  onChange={(e) =>
                    handleGlobalDirectionChange(e.target.value as TransitionDirection)
                  }
                  className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-white"
                >
                  {DIRECTION_OPTIONS.map((opt) => (
                    <option key={opt.value} value={opt.value}>
                      {opt.label}
                    </option>
                  ))}
                </select>
              </label>
            ) : (
              <div className="flex items-center text-[11px] text-slate-400">
                Si applica tra tutti gli elementi (video, immagini, web, PDF), salvo override specifici sotto.
              </div>
            )}
          </div>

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

          {/* Draggable Ordered Playlist Sequence */}
          <div className="space-y-2">
            <div className="flex items-center justify-between text-xs text-slate-400">
              <span>Sequenza Contenuti (trascina per riordinare)</span>
              <span>{items.length === 0 ? 'Aggiungi contenuti dalla libreria a destra' : ''}</span>
            </div>

            {items.map((it, idx) => {
              const asset = findAsset(it.media_id);
              const isVideoOrAudio = it.type === 'video' || it.type === 'audio';
              const audioOn = it.audio_enabled ?? asset?.has_audio ?? true;
              const effectiveTr = (it.transition_override
                ? it.transition || defaultTransition
                : defaultTransition) as TransitionType;
              const effectiveDir = (it.transition_override
                ? it.transition_direction || defaultDirection
                : defaultDirection) as TransitionDirection;
              const nextLabel =
                idx < items.length - 1
                  ? `#${idx + 2}`
                  : items.length > 1
                  ? '#1 (ricomincia)'
                  : 'loop';
              const draftVal = durationDrafts[it.id] ?? formatSecondsDraft(it.duration_ms);
              const draftInvalid = parseDurationDraftMs(draftVal) === null;
              const isDraggedRow = draggingId === it.id;

              return (
                <div
                  key={it.id}
                  data-testid={`playlist-item-row-${idx}`}
                  draggable={!disableRowDrag}
                  onDragStart={(e) => {
                    draggingIdRef.current = it.id;
                    setDraggingId(it.id);
                    e.dataTransfer.effectAllowed = 'move';
                    e.dataTransfer.setData('text/plain', String(idx));
                  }}
                  onDragOver={(e) => {
                    e.preventDefault();
                    const activeDragId = draggingIdRef.current;
                    if (!activeDragId || activeDragId === it.id) return;
                    const rect = e.currentTarget.getBoundingClientRect();
                    if (rect.height > 0 && e.clientY > 0) {
                      const midY = rect.top + rect.height / 2;
                      const fromIdx = items.findIndex((x) => x.id === activeDragId);
                      if (
                        fromIdx >= 0 &&
                        ((fromIdx < idx && e.clientY > midY) ||
                          (fromIdx > idx && e.clientY < midY))
                      ) {
                        reorderById(activeDragId, it.id);
                      }
                    }
                  }}
                  onDrop={(e) => {
                    e.preventDefault();
                    const activeDragId = draggingIdRef.current;
                    if (activeDragId && activeDragId !== it.id) {
                      reorderById(activeDragId, it.id);
                    } else if (!activeDragId) {
                      const rawFrom = e.dataTransfer.getData('text/plain');
                      const fromIdx = rawFrom !== '' ? Number(rawFrom) : -1;
                      if (Number.isFinite(fromIdx) && fromIdx >= 0) {
                        reorderItem(fromIdx, idx);
                      }
                    }
                    draggingIdRef.current = null;
                    setDraggingId(null);
                  }}
                  onDragEnd={() => {
                    draggingIdRef.current = null;
                    setDraggingId(null);
                  }}
                  className={`rounded-xl border px-3 py-2.5 space-y-2 transition ${
                    isDraggedRow
                      ? 'opacity-35 border-dashed border-indigo-400 bg-indigo-500/10'
                      : 'border-slate-800 bg-slate-950'
                  }`}
                >
                  <div className="flex flex-wrap items-center justify-between gap-2 text-xs">
                    <div className="flex items-center gap-2 min-w-0 flex-1">
                      <GripVertical
                        className="w-4 h-4 text-slate-500 cursor-grab shrink-0"
                        aria-hidden="true"
                      />
                      {asset && it.type === 'image' ? (
                        <img
                          draggable={false}
                          src={getMediaContentUrl(asset.id)}
                          alt=""
                          className="w-8 h-8 rounded object-cover border border-slate-800 shrink-0"
                        />
                      ) : asset && it.type === 'video' ? (
                        <div className="w-8 h-8 rounded bg-indigo-500/15 border border-indigo-500/30 flex items-center justify-center shrink-0">
                          <Film className="w-4 h-4 text-indigo-400" />
                        </div>
                      ) : null}
                      <div className="min-w-0">
                        <div className="text-slate-200 font-medium truncate">
                          #{idx + 1} [{it.type}] {resolveItemLabel(it)}
                        </div>
                        <div className="flex flex-wrap items-center gap-1.5 text-[10px] text-slate-400">
                          <span>{formatDuration(it.duration_ms)}</span>
                          {asset && asset.duration_ms > 0 && isVideoOrAudio && (
                            <>
                              <span>(durata video: {formatDuration(asset.duration_ms)})</span>
                              {it.duration_ms !== asset.duration_ms && (
                                <button
                                  type="button"
                                  onClick={() =>
                                    resetItemToVideoDuration(it.id, asset.duration_ms)
                                  }
                                  className="text-indigo-400 hover:underline"
                                >
                                  Ripristina durata video
                                </button>
                              )}
                            </>
                          )}
                          {asset?.chroma_key?.enabled && (
                            <span className="text-emerald-400 flex items-center gap-0.5">
                              <Sparkles className="w-2.5 h-2.5" /> Greenscreen
                            </span>
                          )}
                        </div>
                      </div>
                    </div>

                    <div className="flex items-center gap-1.5 shrink-0">
                      {isVideoOrAudio && (
                        <button
                          type="button"
                          aria-label={`Audio elemento ${idx + 1}`}
                          onClick={() => toggleItemAudio(it.id)}
                          className={`inline-flex items-center gap-1 rounded px-2 py-1 text-[11px] font-semibold border ${
                            audioOn
                              ? 'border-emerald-500/40 bg-emerald-500/15 text-emerald-300'
                              : 'border-slate-700 bg-slate-900 text-slate-400'
                          }`}
                          title={
                            audioOn
                              ? 'Audio attivo in questo slot (clicca per silenziare)'
                              : 'Audio silenziato in questo slot (clicca per attivare)'
                          }
                        >
                          {audioOn ? (
                            <Volume2 className="w-3 h-3" />
                          ) : (
                            <VolumeX className="w-3 h-3" />
                          )}
                          {audioOn ? 'Audio ON' : 'Muto'}
                        </button>
                      )}

                      <input
                        type="text"
                        inputMode="decimal"
                        aria-label={`Durata secondi elemento ${idx + 1}`}
                        value={draftVal}
                        onMouseDown={(e) => e.stopPropagation()}
                        onMouseEnter={() => setDisableRowDrag(true)}
                        onMouseLeave={() => setDisableRowDrag(false)}
                        onFocus={(e) => {
                          setDisableRowDrag(true);
                          e.target.select();
                        }}
                        onBlur={() => setDisableRowDrag(false)}
                        onChange={(e) => handleDurationDraftChange(it.id, e.target.value)}
                        className={`w-16 rounded border bg-slate-900 px-1.5 py-0.5 text-right text-white font-mono ${
                          draftInvalid ? 'border-rose-500 focus:outline-none' : 'border-slate-700'
                        }`}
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
                        onClick={() => {
                          setItems((prev) =>
                            prev.filter((x) => x.id !== it.id).map((x, i) => ({ ...x, order: i }))
                          );
                          setDurationDrafts((prev) => {
                            const copy = { ...prev };
                            delete copy[it.id];
                            return copy;
                          });
                        }}
                        className="rounded p-1 text-rose-400 hover:bg-rose-500/10"
                      >
                        <Trash2 className="w-3.5 h-3.5" />
                      </button>
                    </div>
                  </div>

                  {/* Per-slot transition override toward next item */}
                  <div className="flex flex-wrap items-center gap-2 pl-6 pt-1 border-t border-slate-900 text-[11px]">
                    <span className="text-slate-500">
                      Transizione #{idx + 1} → {nextLabel}:
                    </span>
                    <select
                      aria-label={`Transizione elemento ${idx + 1}`}
                      value={it.transition_override ? effectiveTr : '__inherit__'}
                      onMouseDown={(e) => e.stopPropagation()}
                      onChange={(e) => updateItemTransition(it.id, e.target.value)}
                      className="rounded border border-slate-700 bg-slate-900 px-2 py-0.5 text-[11px] text-slate-200"
                    >
                      <option value="__inherit__">
                        Predefinita playlist ({transitionLabel(defaultTransition)})
                      </option>
                      {TRANSITION_OPTIONS.map((opt) => (
                        <option key={opt.value} value={opt.value}>
                          Specifica: {opt.label}
                        </option>
                      ))}
                    </select>

                    {it.transition_override && isDirectionalTransition(effectiveTr) && (
                      <select
                        aria-label={`Direzione elemento ${idx + 1}`}
                        value={effectiveDir}
                        onMouseDown={(e) => e.stopPropagation()}
                        onChange={(e) =>
                          updateItemDirection(it.id, e.target.value as TransitionDirection)
                        }
                        className="rounded border border-slate-700 bg-slate-900 px-2 py-0.5 text-[11px] text-slate-200"
                      >
                        {DIRECTION_OPTIONS.map((opt) => (
                          <option key={opt.value} value={opt.value}>
                            {opt.label}
                          </option>
                        ))}
                      </select>
                    )}
                  </div>
                </div>
              );
            })}
          </div>

          {durationError && (
            <div className="rounded-lg border border-rose-500/50 bg-rose-500/10 px-3 py-2 text-xs text-rose-300">
              {durationError}
            </div>
          )}

          <button
            type="submit"
            className="w-full rounded-lg bg-indigo-600 hover:bg-indigo-500 py-2 text-sm font-semibold text-white"
          >
            {editingId ? 'Salva Modifiche' : 'Salva Playlist'}
          </button>
        </form>

        {/* Right Column: Searchable Media Picker (only during editing/creation) + Existing Playlists */}
        <div className="xl:col-span-5 space-y-6">
          <div className="rounded-xl border border-slate-800 bg-slate-900/70 p-4 sm:p-5 space-y-3">
            <h3 className="text-sm font-semibold text-white">Libreria Media (Aggiungi a Playlist)</h3>

            <div className="relative">
              <Search className="w-3.5 h-3.5 text-slate-400 absolute left-3 top-1/2 -translate-y-1/2" />
              <input
                type="text"
                aria-label="Cerca libreria media"
                value={mediaQuery}
                onChange={(e) => setMediaQuery(e.target.value)}
                placeholder="Cerca per nome o tag..."
                className="w-full rounded-lg border border-slate-700 bg-slate-950 pl-8 pr-3 py-1.5 text-xs text-white placeholder-slate-500"
              />
            </div>

            <div className="flex flex-wrap gap-1.5">
              {(
                [
                  { id: 'all', label: 'Tutti' },
                  { id: 'video', label: 'Video' },
                  { id: 'image', label: 'Immagini' },
                  { id: 'pdf', label: 'PDF' },
                  { id: 'audio', label: 'Audio' },
                ] as const
              ).map((opt) => (
                <button
                  key={opt.id}
                  type="button"
                  onClick={() => setMediaTypeFilter(opt.id)}
                  className={`rounded-md px-2 py-1 text-[11px] font-semibold ${
                    mediaTypeFilter === opt.id
                      ? 'bg-indigo-600 text-white'
                      : 'bg-slate-800 text-slate-300 hover:bg-slate-700'
                  }`}
                >
                  {opt.label}
                </button>
              ))}
            </div>

            {allTags.length > 0 && (
              <div className="flex flex-wrap items-center gap-1">
                <Tag className="w-3 h-3 text-slate-400 mr-0.5" />
                {allTags.map((tag) => (
                  <button
                    key={tag}
                    type="button"
                    onClick={() =>
                      setMediaTagFilter((cur) =>
                        cur.toLowerCase() === tag.toLowerCase() ? '' : tag
                      )
                    }
                    className={`rounded-full px-2 py-0.5 text-[10px] font-medium ${
                      mediaTagFilter.toLowerCase() === tag.toLowerCase()
                        ? 'bg-indigo-600 text-white'
                        : 'bg-slate-800 text-slate-300 hover:bg-slate-700'
                    }`}
                  >
                    #{tag}
                  </button>
                ))}
              </div>
            )}

            <div className="max-h-[30rem] overflow-y-auto space-y-1.5 pr-1">
              {filteredMedia.length === 0 ? (
                <div className="text-xs text-slate-500 py-4 text-center">
                  Nessun media corrispondente.
                </div>
              ) : (
                filteredMedia.map((m) => {
                  const isVideo = m.mime_type.startsWith('video/');
                  const isImage = m.mime_type.startsWith('image/');
                  const isAudio = m.mime_type.startsWith('audio/');
                  return (
                    <div
                      key={m.id}
                      className="flex items-center justify-between gap-2 rounded-lg border border-slate-800 bg-slate-950/70 px-2.5 py-2 text-xs"
                    >
                      <div className="flex items-center gap-2 min-w-0">
                        {isVideo ? (
                          <Film className="w-4 h-4 text-indigo-400 shrink-0" />
                        ) : isImage ? (
                          <ImageIcon className="w-4 h-4 text-emerald-400 shrink-0" />
                        ) : isAudio ? (
                          <Music className="w-4 h-4 text-sky-400 shrink-0" />
                        ) : (
                          <FileText className="w-4 h-4 text-amber-400 shrink-0" />
                        )}
                        <div className="min-w-0">
                          <div className="text-slate-200 font-medium truncate">{m.filename}</div>
                          <div className="flex flex-wrap items-center gap-1.5 text-[10px] text-slate-400">
                            <span>{formatDuration(m.duration_ms)}</span>
                            {m.has_audio && (
                              <span className="text-emerald-400 flex items-center gap-0.5">
                                <Volume2 className="w-2.5 h-2.5" /> Audio
                              </span>
                            )}
                            {m.chroma_key?.enabled && (
                              <span className="text-emerald-300">Greenscreen</span>
                            )}
                            {(m.tags || []).map((t) => (
                              <span key={t} className="text-indigo-300">
                                #{t}
                              </span>
                            ))}
                          </div>
                        </div>
                      </div>
                      <button
                        type="button"
                        onClick={() => addMediaItem(m)}
                        className="rounded-md bg-indigo-600/20 hover:bg-indigo-600 border border-indigo-500/40 px-2.5 py-1 text-[11px] font-semibold text-indigo-200 hover:text-white shrink-0"
                      >
                        + {m.filename}
                      </button>
                    </div>
                  );
                })
              )}
            </div>

            <div className="flex gap-2 pt-2 border-t border-slate-800">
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
          </div>
        </div>
      </div>
    </div>
  );
};
