import { dailyCoverage } from './timelineCoverage';
import { PlaylistTimeline } from './PlaylistTimeline';
import { AppLibrary } from './AppLibrary';
import { ConfirmAction, FilterSummary, SearchField } from './ManagementControls';
import { useI18n } from '../i18n';
import React, { useMemo, useRef, useState } from 'react';
import {
  ArrowDown,
  ArrowUp,
  CalendarClock,
  Clock,
  Compass,
  Copy,
  Database,
  FileText,
  Film,
  Globe,
  GripVertical,
  Hand,
  Image as ImageIcon,
  Infinity as InfinityIcon,
  ListVideo,
  Music,
  Pencil,
  Plus,
  Puzzle,
  Radio,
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
  ClockConfigSpec,
  DataBoundSourceRecord,
  InstalledPlugin,
  ItemScheduleRule,
  MediaAsset,
  Playlist,
  PlaylistItemSpec,
  ScheduleTimeMode,
  TransitionDirection,
  TransitionType,
  WayfinderBuildingRecord,
  WidgetLayout,
} from '../types';
import {
  DEFAULT_CLOCK_CONFIG,
  ClockConfigEditor,
  ClockWidgetPreview,
} from './ClockWidgetPreview';
import {
  DIRECTION_OPTIONS,
  TRANSITION_OPTIONS,
  formatDuration,
  isDirectionalTransition,
} from '../utils/mediaProbe';

interface PlaylistsViewProps {
  uiMode?: 'easy' | 'pro';
  playlists: Playlist[];
  media: MediaAsset[];
  dataSources?: DataBoundSourceRecord[];
  wayfinderBuildings?: WayfinderBuildingRecord[];
  installedPlugins?: InstalledPlugin[];
  onRefresh: () => Promise<void>;
  onNotify: (msg: string) => void;
}

const WEEKDAY_SHORT = [
  { val: 1, label: 'Lun' },
  { val: 2, label: 'Mar' },
  { val: 3, label: 'Mer' },
  { val: 4, label: 'Gio' },
  { val: 5, label: 'Ven' },
  { val: 6, label: 'Sab' },
  { val: 0, label: 'Dom' },
];

const WIDGET_LAYOUT_LABELS: Record<WidgetLayout, string> = {
  table: 'Tabella',
  menu: 'Menù Prezzi',
  cards: 'Card Griglia',
  ticker: 'Ticker Scorrevole',
};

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
  uiMode = 'pro',
  playlists,
  media,
  dataSources = [],
  wayfinderBuildings = [],
  installedPlugins = [],
  onRefresh,
  onNotify,
}) => {
  const { t, locale } = useI18n();
  const [listQuery, setListQuery] = useState('');
  const [editorOpen, setEditorOpen] = useState<boolean>(playlists.length === 0);
  const [editingId, setEditingId] = useState<string | null>(null);
  const [name, setName] = useState('');
  const [syncEnabled, setSyncEnabled] = useState(true);
  const [smartRule, setSmartRule] = useState('');
  const [smartSort, setSmartSort] = useState<'newest' | 'oldest' | 'name'>('newest');
  const [smartPreview, setSmartPreview] = useState<{ count?: number; error?: string } | null>(null);
  const [items, setItems] = useState<PlaylistItemSpec[]>([]);
  const [durationDrafts, setDurationDrafts] = useState<Record<string, string>>({});
  const [durationError, setDurationError] = useState('');
  const [webUrl, setWebUrl] = useState('');
  const [streamUrl, setStreamUrl] = useState('');
  const [daypartStart, setDaypartStart] = useState('');
  const [daypartEnd, setDaypartEnd] = useState('');
  const [daypartTimeMode, setDaypartTimeMode] = useState<ScheduleTimeMode>('utc');
  const [defaultTransition, setDefaultTransition] = useState<TransitionType>('fade');
  const [defaultDirection, setDefaultDirection] = useState<TransitionDirection>('left');
  const [expandedScheduleId, setExpandedScheduleId] = useState<string | null>(null);
  const [expandedClockId, setExpandedClockId] = useState<string | null>(null);
  const [widgetLayoutDraft, setWidgetLayoutDraft] = useState<Record<string, WidgetLayout>>({});

  // Media picker search & tag filters
  const [mediaQuery, setMediaQuery] = useState('');
  const [mediaTypeFilter, setMediaTypeFilter] = useState<
    'all' | 'video' | 'image' | 'pdf' | 'audio' | 'html5'
  >('all');
  const [mediaTagFilter, setMediaTagFilter] = useState('');

  // Smooth drag & drop state
  const [draggingId, setDraggingId] = useState<string | null>(null);
  const [disableRowDrag, setDisableRowDrag] = useState(false);
  const draggingIdRef = useRef<string | null>(null);

  const findAsset = (mediaId?: string) => media.find((m) => m.id === mediaId);
  const findDataSource = (sourceId?: string) => dataSources.find((d) => d.id === sourceId);
  const findWayfinderBuilding = (bldgId?: string) =>
    wayfinderBuildings.find((b) => b.id === bldgId);

  const resolveItemLabel = (it: PlaylistItemSpec) => {
    if (it.type === 'clock') {
      const m = it.clock_config?.mode === 'digital' ? 'Digitale' : it.clock_config?.mode === 'hybrid' ? 'Ibrido' : 'Analogico';
      return it.clock_config?.title ? `Orologio ${m} — ${it.clock_config.title}` : `Orologio (${m})`;
    }
    if (it.type === 'databound') {
      return it.widget_title || findDataSource(it.data_source_id)?.name || 'Widget Data-Bound';
    }
    if (it.type === 'wayfinder') {
      return findWayfinderBuilding(it.wayfinder_building_id)?.name || 'Mappa Wayfinder';
    }
    return findAsset(it.media_id)?.filename || it.media_id || it.url || 'Elemento';
  };

  const timelineLabel = (item: PlaylistItemSpec) => {
    if (!item.url || item.media_id || item.type !== 'web') return resolveItemLabel(item);
    const plugin = item.url.match(/^\/api\/v1\/device\/plugins\/([^/?#]+)/);
    if (plugin) return plugin[1].split('.').pop() || 'Plugin';
    try {
      return new URL(item.url).hostname || 'Web';
    } catch {
      return 'Web';
    }
  };

  const buildScheduleRule = () =>
    daypartStart && daypartEnd
      ? { start_hhmm: daypartStart, end_hhmm: daypartEnd, time_mode: daypartTimeMode }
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

  const clientPluginWidgets = useMemo(() => {
    const out: Array<{ id: string; name: string; version: string; entrypoint: string }> = [];
    for (const p of installedPlugins) {
      if (!p.enabled || !p.manifest_json) continue;
      try {
        const parsed = JSON.parse(p.manifest_json) as {
          layers?: { client_widget?: { entrypoint?: string } };
        };
        const ep = parsed?.layers?.client_widget?.entrypoint?.replace(/^\/+/, '') || '';
        if (ep) {
          out.push({ id: p.id, name: p.name, version: p.version, entrypoint: ep });
        }
      } catch {
        // ignore invalid manifest JSON
      }
    }
    return out;
  }, [installedPlugins]);

  const filteredMedia = useMemo(() => {
    const q = mediaQuery.trim().toLowerCase();
    return media.filter((m) => {
      if (mediaTypeFilter !== 'all') {
        if (mediaTypeFilter === 'pdf') {
          if (m.mime_type !== 'application/pdf' && !isOfficeMime(m.mime_type)) return false;
        } else if (mediaTypeFilter === 'html5') {
          if (m.mime_type !== 'application/vnd.whysignage.html5+zip' && m.mime_type !== 'application/zip') return false;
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
    setSmartRule('');
    setSmartSort('newest');
    setSmartPreview(null);
    setDefaultTransition('fade');
    setDefaultDirection('left');
    setItems([]);
    setDurationDrafts({});
    setDurationError('');
    setWebUrl('');
    setStreamUrl('');
    setDaypartStart('');
    setDaypartEnd('');
    setDaypartTimeMode('utc');
    setExpandedScheduleId(null);
    setExpandedClockId(null);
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
    const sortedItems = pl.items
      .toSorted((a, b) => a.order - b.order)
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
    setSmartRule(pl.smart_rule || '');
    setSmartSort((pl.smart_sort as 'newest' | 'oldest' | 'name') || 'newest');
    setSmartPreview(null);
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

  const isOfficeMime = (mime: string) =>
    /officedocument|ms-powerpoint|msword|ms-excel|opendocument/i.test(mime);

  const addMediaItem = (asset: MediaAsset) => {
    const type: PlaylistItemSpec['type'] = asset.mime_type.startsWith('video/')
      ? 'video'
      : asset.mime_type.startsWith('audio/')
      ? 'audio'
      : asset.mime_type === 'application/pdf' || isOfficeMime(asset.mime_type)
      ? 'pdf'
      : asset.mime_type === 'application/vnd.whysignage.html5+zip' || asset.mime_type === 'application/zip'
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

  const addWebItem = (url = webUrl, durationMs = 15000) => {
    if (!url.trim()) return;
    const newId = `it-${Date.now()}-${items.length}`;
    setItems((prev) => [
      ...prev,
      {
        id: newId,
        type: 'web',
        url: url.trim(),
        duration_ms: durationMs,
        order: prev.length,
        transition: defaultTransition,
        transition_direction: defaultDirection,
        transition_override: false,
        schedule_rule: buildScheduleRule(),
      },
    ]);
    setDurationDrafts((prev) => ({ ...prev, [newId]: formatSecondsDraft(durationMs) }));
    setDurationError('');
    setWebUrl('');
  };

  const addStreamItem = () => {
    if (!streamUrl.trim()) return;
    const newId = `it-${Date.now()}-${items.length}`;
    setItems((prev) => [
      ...prev,
      {
        id: newId,
        type: 'stream',
        url: streamUrl.trim(),
        duration_ms: 60000,
        audio_enabled: true,
        order: prev.length,
        transition: defaultTransition,
        transition_direction: defaultDirection,
        transition_override: false,
        schedule_rule: buildScheduleRule(),
      },
    ]);
    setDurationDrafts((prev) => ({ ...prev, [newId]: '60' }));
    setDurationError('');
    setStreamUrl('');
  };

  const addDataBoundItem = (src: DataBoundSourceRecord) => {
    const newId = `it-${Date.now()}-${items.length}`;
    const layout: WidgetLayout = widgetLayoutDraft[src.id] || 'table';
    setItems((prev) => [
      ...prev,
      {
        id: newId,
        type: 'databound',
        data_source_id: src.id,
        widget_layout: layout,
        widget_title: src.name,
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
  };

  const addWayfinderItem = (bldg: WayfinderBuildingRecord) => {
    const newId = `it-${Date.now()}-${items.length}`;
    setItems((prev) => [
      ...prev,
      {
        id: newId,
        type: 'wayfinder',
        wayfinder_building_id: bldg.id,
        interactive_override: true,
        duration_ms: 60000,
        order: prev.length,
        transition: defaultTransition,
        transition_direction: defaultDirection,
        transition_override: false,
        schedule_rule: buildScheduleRule(),
      },
    ]);
    setDurationDrafts((prev) => ({ ...prev, [newId]: '60' }));
    setDurationError('');
  };

  const addClockItem = () => {
    const newId = `it-${Date.now()}-${items.length}`;
    setItems((prev) => [
      ...prev,
      {
        id: newId,
        type: 'clock',
        duration_ms: 15000,
        order: prev.length,
        transition: defaultTransition,
        transition_direction: defaultDirection,
        transition_override: false,
        clock_config: { ...DEFAULT_CLOCK_CONFIG },
        schedule_rule: buildScheduleRule(),
      },
    ]);
    setDurationDrafts((prev) => ({ ...prev, [newId]: '15' }));
    setExpandedClockId(newId);
    setDurationError('');
  };

  const addClientPluginWidgetItem = (pw: {
    id: string;
    name: string;
    entrypoint: string;
  }) => {
    const newId = `it-${Date.now()}-${items.length}`;
    setItems((prev) => [
      ...prev,
      {
        id: newId,
        type: 'web',
        url: `/api/v1/device/plugins/${pw.id}/assets/${pw.entrypoint}`,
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
    onNotify(`Widget plugin "${pw.name}" aggiunto alla playlist`);
  };

  const updateItemClockConfig = (id: string, clock_config: ClockConfigSpec) => {
    setItems((prev) => prev.map((it) => (it.id === id ? { ...it, clock_config } : it)));
  };

  const updateItemInteractive = (id: string, mode: 'inherit' | 'on' | 'off') => {
    setItems((prev) =>
      prev.map((it) => {
        if (it.id !== id) return it;
        const copy = { ...it };
        if (mode === 'inherit') {
          delete copy.interactive_override;
        } else {
          copy.interactive_override = mode === 'on';
        }
        return copy;
      })
    );
  };

  const updateItemScheduleRule = (id: string, patch: Partial<ItemScheduleRule> | null) => {
    setItems((prev) =>
      prev.map((it) => {
        if (it.id !== id) return it;
        if (patch === null) {
          const copy = { ...it };
          delete copy.schedule_rule;
          return copy;
        }
        const nextRule: ItemScheduleRule = {
          time_mode: it.schedule_rule?.time_mode ?? daypartTimeMode,
          ...(it.schedule_rule || {}),
          ...patch,
        };
        if (nextRule.days_of_week && nextRule.days_of_week.length === 0) {
          delete nextRule.days_of_week;
        }
        if (!nextRule.start_hhmm) delete nextRule.start_hhmm;
        if (!nextRule.end_hhmm) delete nextRule.end_hhmm;
        if (!nextRule.start_date) delete nextRule.start_date;
        if (!nextRule.end_date) delete nextRule.end_date;
        const hasAny =
          Boolean(nextRule.start_hhmm) ||
          Boolean(nextRule.end_hhmm) ||
          Boolean(nextRule.start_date) ||
          Boolean(nextRule.end_date) ||
          Boolean(nextRule.days_of_week && nextRule.days_of_week.length > 0);
        return { ...it, schedule_rule: hasAny ? nextRule : undefined };
      })
    );
  };

  const updateItemWidgetLayout = (id: string, layout: WidgetLayout) => {
    setItems((prev) =>
      prev.map((it) => (it.id === id ? { ...it, widget_layout: layout } : it))
    );
  };

  const duplicatePlaylist = async (pl: Playlist) => {
    await api.createPlaylist({
      name: `${pl.name} (Copia)`,
      sync_enabled: pl.sync_enabled,
      epoch_anchor_ms: pl.epoch_anchor_ms || 1767225600000,
      default_transition: pl.default_transition || 'fade',
      default_transition_direction: pl.default_transition_direction || 'left',
      ...(pl.smart_rule ? { smart_rule: pl.smart_rule } : {}),
      ...(pl.smart_sort ? { smart_sort: pl.smart_sort } : {}),
      items: pl.items,
    });
    await onRefresh();
    onNotify(`Playlist "${pl.name}" duplicata`);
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

  const duplicateItem = (idx: number) => {
    const src = items[idx];
    if (!src) return;
    const newId = `it-${Date.now()}-${Math.random().toString(36).slice(2, 6)}`;
    const clone: PlaylistItemSpec = {
      ...src,
      id: newId,
      schedule_rule: src.schedule_rule ? { ...src.schedule_rule } : undefined,
    };
    const next = [...items];
    next.splice(idx + 1, 0, clone);
    setItems(next.map((it, i) => ({ ...it, order: i })));
    const draft = durationDrafts[src.id] ?? formatSecondsDraft(src.duration_ms);
    setDurationDrafts((prev) => ({ ...prev, [newId]: draft }));
  };

  const toggleItemInfinite = (id: string) => {
    const cur = items.find((it) => it.id === id);
    if (!cur) return;
    const turningOn = !cur.infinite;
    const asset = findAsset(cur.media_id);
    const restoredMs =
      cur.duration_ms > 0
        ? cur.duration_ms
        : asset && asset.duration_ms > 0
        ? asset.duration_ms
        : 10000;
    setItems((prev) =>
      prev.map((it) =>
        it.id === id
          ? {
              ...it,
              infinite: turningOn || undefined,
              duration_ms: turningOn ? 0 : restoredMs,
            }
          : it
      )
    );
    if (!turningOn) {
      setDurationDrafts((prev) => ({ ...prev, [id]: formatSecondsDraft(restoredMs) }));
    }
    setDurationError('');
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
      if (it.infinite) {
        validatedItems.push({
          ...it,
          duration_ms: 0,
          infinite: true,
          order: i,
          transition: it.transition_override ? it.transition || defaultTransition : defaultTransition,
          transition_direction: it.transition_override
            ? it.transition_direction || defaultDirection
            : defaultDirection,
        });
        continue;
      }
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
        infinite: undefined,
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
      smart_rule: smartRule.trim(),
      smart_sort: (smartRule.trim() ? smartSort : '') as Playlist['smart_sort'],
      items: validatedItems,
    };

    if (editingId) {
      const updated = (await api.updatePlaylist(editingId, payload)) as Playlist & {
        status?: string;
        approval_request?: { id: string };
      };
      cancelEdit();
      await onRefresh();
      if (updated?.status === 'pending_approval' || updated?.approval_request) {
        onNotify(t('console.playlists.playlistChangesSentForApproval'));
      } else {
        onNotify(t('console.playlists.playlistUpdatedAndSynced'));
      }
      return;
    }

    await api.createPlaylist(payload);
    cancelEdit();
    await onRefresh();
    onNotify(t('console.playlists.playlistCreated'));
  };

  const coverage = useMemo(() => dailyCoverage(items.map(item => item.schedule_rule), Boolean(smartRule.trim())), [items, smartRule]);
  const totalPlaylistMs = items.reduce((acc, it) => acc + (it.duration_ms || 0), 0);

  const search = listQuery.trim().toLowerCase();
  const visiblePlaylists = !search || editorOpen ? playlists : playlists.filter(playlist =>
    playlist.name.toLowerCase().includes(search) ||
    playlist.smart_rule?.toLowerCase().includes(search) ||
    playlist.items.some(item => resolveItemLabel(item).toLowerCase().includes(search))
  );

  const existingPlaylistsCard = (
    <div className="rounded-xl border border-slate-800 bg-slate-900/70 p-4 sm:p-5 space-y-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h3 className="text-sm font-semibold text-white flex items-center gap-2">
          <ListVideo className="w-4 h-4 text-indigo-400" />
          {t('console.playlists.savedPlaylists')}{playlists.length})
        </h3>
        {!editorOpen && (
          <button
            type="button"
            onClick={openNewEditor}
            className="inline-flex items-center gap-1.5 rounded-lg bg-indigo-600 hover:bg-indigo-500 px-3 py-1.5 text-xs font-semibold text-white"
          >
            <Plus className="w-3.5 h-3.5" />
            {t('console.playlists.newPlaylist')}
          </button>
        )}
      </div>

      {playlists.length > 0 && (
        <div className="flex flex-col gap-2 sm:flex-row sm:items-center sm:gap-4">
          <SearchField label={t('console.playlistSearch')} value={listQuery} onChange={setListQuery} />
          <FilterSummary count={visiblePlaylists.length} total={playlists.length}
            onReset={listQuery ? () => setListQuery('') : undefined} />
        </div>
      )}
      {playlists.length === 0 ? (
        <div className="text-xs text-slate-400 py-3">
          {t('console.playlists.chooseNewPlaylistToCreateYourFirst')}
        </div>
      ) : (
        <div className="space-y-2.5">
          {visiblePlaylists.map((pl) => {
            const previewLabels = pl.items
              .toSorted((a, b) => a.order - b.order)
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
                className={`flex flex-col sm:flex-row sm:items-center justify-between gap-3 rounded-xl border p-3 ${
                  editingId === pl.id
                    ? 'border-amber-500/50 bg-amber-500/10'
                    : 'border-slate-800 bg-slate-950/60'
                }`}
              >
                <div className="min-w-0">
                  <div className="flex flex-wrap items-center gap-2">
                    <span className="font-semibold text-sm text-white [overflow-wrap:anywhere]">{pl.name}</span>
                    {pl.smart_rule && (
                      <span className="rounded-full border border-emerald-500/40 bg-emerald-500/15 px-2 py-0.5 text-[10px] font-semibold text-emerald-300 break-all">
                        {t('console.playlists.smartPlaylist')} {pl.smart_rule}
                      </span>
                    )}
                  </div>
                  <div className="text-xs text-slate-400">
                    {pl.items.length} {pl.items.length === 1 ? t('console.playlists.item') : t('console.playlists.items')} (
                    {pl.items.some((it) => it.infinite)
                      ? t('console.playlists.unlimited')
                      : pl.smart_rule || pl.items.some(it => it.schedule_rule)
                        ? (locale === 'it' ? 'Variabile' : 'Variable')
                        : formatDuration(cycleMs)}
                    ) • {pl.sync_enabled ? t('console.playlists.synchronizedPlayback') : t('console.playlists.playInOrder')} •{' '}
                    {t('console.playlists.transition')} {t('console.common.' + defTr)}
                    {customCount > 0 ? ` (+${customCount} personalizzate)` : ''}
                  </div>
                  {previewLabels && (
                    <div className="text-[11px] text-slate-500 truncate mt-0.5">
                      {previewLabels}
                      {pl.items.length > 3 ? ` (+${pl.items.length - 3})` : ''}
                    </div>
                  )}
                </div>
                <div className="flex flex-wrap items-center gap-2 shrink-0">
                  <button
                    type="button"
                    aria-label={`${t('console.playlists.duplicatePlaylist')} ${pl.name}`}
                    onClick={() => void duplicatePlaylist(pl)}
                    className="inline-flex items-center gap-1 rounded-lg border border-slate-700 hover:border-blue-500 bg-slate-900 px-2.5 py-1.5 text-xs font-semibold text-slate-200"
                    title={t('console.playlists.duplicatePlaylist')}
                  >
                    <Copy className="w-3.5 h-3.5 text-slate-300" />
                    {t('console.playlists.duplicate')}
                  </button>
                  <button
                    type="button"
                    onClick={() => startEdit(pl)}
                    className="inline-flex items-center gap-1 rounded-lg border border-slate-700 hover:border-indigo-500 bg-slate-900 px-2.5 py-1.5 text-xs font-semibold text-slate-200"
                  >
                    <Pencil className="w-3.5 h-3.5 text-indigo-400" />
                    {t('console.devices.edit')}
                  </button>
                  <ConfirmAction
                    aria-label={`${t('console.playlists.deletePlaylist')} ${pl.name}`}
                    action={t('ops.delete')} targetName={pl.name}
                    onConfirm={async () => {
                      await api.deletePlaylist(pl.id);
                      await onRefresh();
                    }}
                    className="ms-auto rounded-lg p-2 text-slate-400 hover:bg-rose-500/10 hover:text-rose-400"
                  >
                    <Trash2 className="w-4 h-4" />
                  </ConfirmAction>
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
              {editingId ? t('console.playlists.editPlaylist') : t('console.playlists.newPlaylist')}
            </h3>
            <div className="flex items-center gap-2">
              {items.length > 0 && (
                <span className="rounded-full bg-slate-800 px-2.5 py-0.5 text-[11px] text-slate-300">
                  {items.length} {t(items.length === 1 ? 'console.playlists.item' : 'console.playlists.items')} • {t('console.playlists.cycleDuration')}{' '}
                  {items.some((it) => it.infinite)
                    ? t('console.playlists.unlimited917')
                    : smartRule.trim() || items.some(it => it.schedule_rule)
                      ? (locale === 'it' ? 'Variabile' : 'Variable')
                      : formatDuration(totalPlaylistMs)}
                </span>
              )}
              {(editingId || playlists.length > 0) && (
                <button
                  type="button"
                  onClick={cancelEdit}
                  className="inline-flex items-center gap-1 rounded-lg border border-slate-700 px-2.5 py-1 text-xs text-slate-300 hover:bg-slate-800"
                >
                  <X className="w-3.5 h-3.5" /> {t('console.devices.cancel')}
                </button>
              )}
            </div>
          </div>

          <div className="grid grid-cols-1 md:grid-cols-2 gap-3">
            <div>
              <label className="block text-xs text-slate-300 mb-1">{t('console.playlists.playlistName')}</label>
              <input
                type="text"
                required
                value={name}
                onChange={(e) => setName(e.target.value)}
                placeholder={t('console.playlists.eGLobbyPromotions')}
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
                {t('console.playlists.synchronizePlaybackAcrossScreensNtp')}
              </label>
            </div>
          </div>

          {/* Playlist-level Transition + Direction */}
          <div className="grid grid-cols-1 sm:grid-cols-2 gap-3 rounded-lg border border-slate-800 bg-slate-950/60 p-3">
            <label className="block text-xs text-slate-300">
              {t('console.playlists.defaultTransition')}
              <select
                aria-label={t('console.playlists.itemTransition')}
                value={defaultTransition}
                onChange={(e) => handleGlobalTransitionChange(e.target.value as TransitionType)}
                className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-white"
              >
                {TRANSITION_OPTIONS.map((opt) => (
                  <option key={opt.value} value={opt.value}>
                    {t('console.common.' + opt.value)}
                  </option>
                ))}
              </select>
            </label>

            {isDirectionalTransition(defaultTransition) ? (
              <label className="block text-xs text-slate-300">
                {t('console.playlists.transitionDirection')}
                <select
                  aria-label={t('console.playlists.transitionDirection')}
                  value={defaultDirection}
                  onChange={(e) =>
                    handleGlobalDirectionChange(e.target.value as TransitionDirection)
                  }
                  className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-white"
                >
                  {DIRECTION_OPTIONS.map((opt) => (
                    <option key={opt.value} value={opt.value}>
                      {t('console.common.' + opt.value)}
                    </option>
                  ))}
                </select>
              </label>
            ) : (
              <div className="flex items-center text-[11px] text-slate-400">
                {t('console.playlists.appliesToAllItemsUnlessOverriddenBelow')}
              </div>
            )}
          </div>

          {/* v2.22 Smart Playlist Rule */}
          <div className="rounded-lg border border-slate-800 bg-slate-950/60 p-3 space-y-2 text-xs">
            <div className="flex items-center justify-between gap-2">
              <label htmlFor="playlist-smart-rule" className="font-semibold text-slate-200">
                {t('console.playlists.smartPlaylistOptionalTagRule')}
              </label>
              <span className="text-[11px] text-slate-400">
                {t('console.playlists.operators')} <bdi dir="ltr">AND, OR, NOT, &amp;&amp;, ||, !, ( )</bdi>
              </span>
            </div>
            <div className="grid grid-cols-1 md:grid-cols-4 gap-2">
              <input
                id="playlist-smart-rule"
                aria-label={t('console.playlists.mediaTagRule')}
                type="text"
                value={smartRule}
                onChange={(e) => {
                  setSmartRule(e.target.value);
                  setSmartPreview(null);
                }}
                placeholder="promo && !archived"
                className="md:col-span-2 rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-white font-mono"
              />
              <select
                aria-label={t('console.playlists.sortMedia')}
                value={smartSort}
                onChange={(e) => setSmartSort(e.target.value as 'newest' | 'oldest' | 'name')}
                className="rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-white"
              >
                <option value="newest">{t('console.playlists.newestFirst')}</option>
                <option value="oldest">{t('console.playlists.oldestFirst')}</option>
                <option value="name">{t('console.playlists.fileNameAZ')}</option>
              </select>
              <button
                type="button"
                onClick={async () => {
                  try {
                    const res = await api.previewTagExpr(smartRule, 'media', smartSort);
                    setSmartPreview({ count: res.matched_count });
                  } catch (err) {
                    setSmartPreview({
                      error: err instanceof Error ? err.message : 'Regola non valida',
                    });
                  }
                }}
                className="rounded-lg border border-slate-700 bg-slate-800 hover:bg-slate-700 px-3 py-1.5 font-semibold text-white"
              >
                {t('console.playlists.previewMatches')}
              </button>
            </div>
            {smartPreview?.error && (
              <div className="text-[11px] text-rose-300">{smartPreview.error}</div>
            )}
            {typeof smartPreview?.count === 'number' && !smartPreview.error && (
              <div className="text-[11px] text-emerald-300">
                {smartPreview.count} {t('console.playlists.matchingMedia')}
              </div>
            )}
          </div>

          <div className="grid grid-cols-1 sm:grid-cols-3 gap-2 text-xs">
            <label className="block text-slate-400">
              {t('console.playlists.startTime')}{daypartTimeMode === 'local' ? t('console.playlists.screenTime') : 'UTC'})
              <input
                type="time"
                value={daypartStart}
                onChange={(e) => setDaypartStart(e.target.value)}
                className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-white"
              />
            </label>
            <label className="block text-slate-400">
              {t('console.playlists.endTime')}{daypartTimeMode === 'local' ? t('console.playlists.screenTime') : 'UTC'})
              <input
                type="time"
                value={daypartEnd}
                onChange={(e) => setDaypartEnd(e.target.value)}
                className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-white"
              />
            </label>
            <label className="block text-slate-400">
              {t('console.playlists.scheduleTimeZone')}
              <select
                aria-label={t('console.playlists.timeZone')}
                value={daypartTimeMode}
                onChange={(e) => setDaypartTimeMode(e.target.value as ScheduleTimeMode)}
                className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-white"
              >
                <option value="utc">{t('console.devices.universalTimeUtc')}</option>
                <option value="local">{t('console.devices.screenTime')}</option>
              </select>
            </label>
          </div>

          {coverage.state === 'gaps' && (
            <div role="alert" className="rounded-lg border border-amber-500 bg-amber-950 p-3 text-xs text-amber-100">
              <strong>{locale === 'it' ? 'Fasce senza contenuti' : 'No scheduled content'}</strong>
              <p dir="ltr">{coverage.gaps.join(' · ')} · {coverage.local ? t('console.playlists.screenTime') : 'UTC'}</p>
              {locale === 'it' ? 'Estendi una fascia o aggiungi un contenuto senza limiti di orario.' : 'Extend a time slot or add an item without time restrictions.'}
            </div>
          )}
          {coverage.state === 'unknown' && (
            <p role="status" className="text-xs text-slate-400">{locale === 'it'
              ? 'Copertura da verificare. Le regole dipendono da date, giorni, orari o contenuti dinamici.'
              : 'Check coverage. These rules depend on dates, days, time settings or dynamic content.'}</p>
          )}
          {items.length > 0 && (
            <PlaylistTimeline
              lang={locale}
              easy={uiMode === 'easy'}
              clips={items.map(item => ({
                id: item.id,
                label: timelineLabel(item),
                audio: (item.type === 'audio' || item.type === 'stream' ||
                    (item.type === 'video' && findAsset(item.media_id)?.has_audio !== false))
                  ? item.audio_enabled === undefined ? 'inherit' : item.audio_enabled ? 'on' : 'off'
                  : undefined,
                media: item.media_id && (item.type === 'image' || item.type === 'video' || item.type === 'pdf')
                  ? {mediaId: item.media_id, kind: item.type === 'pdf' ? 'document' : item.type} : undefined,
                ms: item.infinite ? 0 : (parseDurationDraftMs(durationDrafts[item.id] ?? formatSecondsDraft(item.duration_ms)) ?? 0),
                conditional: Boolean(item.schedule_rule || smartRule.trim()),
              }))}
              onMove={reorderItem}
              onResize={(id, ms) => {
                if (Number.isSafeInteger(ms) && ms >= 500 && ms <= 3600000 &&
                    items.some(item => item.id === id && !item.infinite)) {
                  resetItemToVideoDuration(id, ms);
                }
              }}
            />
          )}

          {/* Draggable Ordered Playlist Sequence */}
          <div className="space-y-2">
            <div className="flex items-center justify-between text-xs text-slate-400">
              <span>{t('console.playlists.playbackOrderDragToReorder')}</span>
              <span>{items.length === 0 ? t('console.playlists.addItemsFromTheMediaLibrary') : ''}</span>
            </div>

              {items.map((it, idx) => {
              const asset = findAsset(it.media_id);
              const isVideoOrAudio = it.type === 'video' || it.type === 'audio' || it.type === 'stream';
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
                  ? '#1 ↻'
                  : t('console.playlists.repeat');
              const draftVal = durationDrafts[it.id] ?? formatSecondsDraft(it.duration_ms);
              const draftInvalid = !it.infinite && parseDurationDraftMs(draftVal) === null;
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
                      ) : it.type === 'databound' ? (
                        <div className="w-8 h-8 rounded bg-emerald-500/15 border border-emerald-500/30 flex items-center justify-center shrink-0">
                          <Database className="w-4 h-4 text-emerald-400" />
                        </div>
                      ) : it.type === 'wayfinder' ? (
                        <div className="w-8 h-8 rounded bg-sky-500/15 border border-sky-500/30 flex items-center justify-center shrink-0">
                          <Compass className="w-4 h-4 text-sky-400" />
                        </div>
                      ) : it.type === 'clock' ? (
                        <div className="w-8 h-8 rounded bg-amber-500/15 border border-amber-500/30 flex items-center justify-center shrink-0">
                          <Clock className="w-4 h-4 text-amber-300" />
                        </div>
                      ) : it.type === 'stream' ? (
                        <div className="w-8 h-8 rounded bg-cyan-500/15 border border-cyan-500/30 flex items-center justify-center shrink-0">
                          <Radio className="w-4 h-4 text-cyan-400" />
                        </div>
                      ) : null}
                      <div className="min-w-0">
                        <div className="text-slate-200 font-medium truncate">
                          #{idx + 1} [{it.type}] {resolveItemLabel(it)}
                        </div>
                        <div className="flex flex-wrap items-center gap-1.5 text-[10px] text-slate-400">
                          <span>
                            {it.infinite ? t('console.playlists.unlimited') : formatDuration(it.duration_ms)}
                          </span>
                          {asset && asset.duration_ms > 0 && isVideoOrAudio && (
                            <>
                              <span>{t('console.playlists.videoDuration')} {formatDuration(asset.duration_ms)})</span>
                              {it.duration_ms !== asset.duration_ms && (
                                <button
                                  type="button"
                                  onClick={() =>
                                    resetItemToVideoDuration(it.id, asset.duration_ms)
                                  }
                                  className="text-indigo-400 hover:underline"
                                >
                                  {t('console.playlists.restoreOriginalDuration')}
                                </button>
                              )}
                            </>
                          )}
                          {asset?.chroma_key?.enabled && (
                            <span className="text-emerald-400 flex items-center gap-0.5">
                              <Sparkles className="w-2.5 h-2.5" /> {t('console.media.greenScreen')}
                            </span>
                          )}
                        </div>
                      </div>
                    </div>

                    <div className="flex items-center gap-1.5 shrink-0">
                      {isVideoOrAudio && (
                        <button
                          type="button"
                          aria-label={`${t('console.playlists.itemAudio')} ${idx + 1}`}
                          onClick={() => toggleItemAudio(it.id)}
                          className={`inline-flex items-center gap-1 rounded px-2 py-1 text-[11px] font-semibold border ${
                            audioOn
                              ? 'border-emerald-500/40 bg-emerald-500/15 text-emerald-300'
                              : 'border-slate-700 bg-slate-900 text-slate-400'
                          }`}
                          title={
                            audioOn
                              ? t('console.playlists.clickToMute')
                              : t('console.playlists.clickToEnableSound')
                          }
                        >
                          {audioOn ? (
                            <Volume2 className="w-3 h-3" />
                          ) : (
                            <VolumeX className="w-3 h-3" />
                          )}
                          {audioOn ? t('console.easymode.soundOn') : t('console.easymode.mute')}
                        </button>
                      )}

                      <button
                        type="button"
                        aria-label={`${t('console.playlists.unlimitedDuration')} ${idx + 1}`}
                        aria-pressed={Boolean(it.infinite)}
                        title={t('console.playlists.keepThisItemOnScreen')}
                        onClick={() => toggleItemInfinite(it.id)}
                        className={`inline-flex items-center gap-1 rounded px-2 py-1 text-[11px] font-semibold border ${
                          it.infinite
                            ? 'border-blue-500/60 bg-blue-600/25 text-blue-300'
                            : 'border-slate-700 bg-slate-900 text-slate-400 hover:text-white'
                        }`}
                      >
                        <InfinityIcon className="w-3.5 h-3.5" />
                        ∞
                      </button>

                      {it.infinite ? (
                        <span className="w-16 rounded border border-blue-500/40 bg-blue-600/15 px-1.5 py-0.5 text-center text-[11px] font-mono text-blue-300">
                          ∞
                        </span>
                      ) : (
                        <>
                          <input
                            type="text"
                            inputMode="decimal"
                            aria-label={`${t('console.playlists.durationInSeconds')} ${idx + 1}`}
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
                        </>
                      )}

                      <button
                        type="button"
                        aria-label={`${t('console.playlists.duplicate1315')} ${idx + 1}`}
                        title={t('console.playlists.duplicateContent')}
                        onClick={() => duplicateItem(idx)}
                        className="rounded p-1 text-slate-400 hover:text-blue-300"
                      >
                        <Copy className="w-3.5 h-3.5" />
                      </button>
                      <button
                        type="button"
                        aria-label={`${t('console.playlists.moveUp')} ${idx + 1}`}
                        disabled={idx === 0}
                        onClick={() => moveItem(idx, -1)}
                        className="rounded p-1 text-slate-400 hover:text-white disabled:opacity-30"
                      >
                        <ArrowUp className="w-3.5 h-3.5" />
                      </button>
                      <button
                        type="button"
                        aria-label={`${t('console.playlists.moveDown')} ${idx + 1}`}
                        disabled={idx === items.length - 1}
                        onClick={() => moveItem(idx, 1)}
                        className="rounded p-1 text-slate-400 hover:text-white disabled:opacity-30"
                      >
                        <ArrowDown className="w-3.5 h-3.5" />
                      </button>
                      <button
                        type="button"
                        aria-label={`${t('console.playlists.removeItem')} ${idx + 1}`}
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

                  {/* Per-slot transition, interactivity, widget layout & dayparting */}
                  <div className="flex flex-wrap items-center gap-2 pl-6 pt-1 border-t border-slate-900 text-[11px]">
                    {it.infinite ? (
                      <span className="text-blue-300 font-medium">
                        {t('console.playlists.fixedContentUnlimitedDuration')}
                      </span>
                    ) : (
                      <>
                        <span className="text-slate-500">
                          {t('console.playlists.transition1369')} {idx + 1} → {nextLabel}:
                        </span>
                        <select
                          aria-label={`${t('console.playlists.itemTransition1372')} ${idx + 1}`}
                          value={it.transition_override ? effectiveTr : '__inherit__'}
                          onMouseDown={(e) => e.stopPropagation()}
                          onChange={(e) => updateItemTransition(it.id, e.target.value)}
                          className="rounded border border-slate-700 bg-slate-900 px-2 py-0.5 text-[11px] text-slate-200"
                        >
                          <option value="__inherit__">
                            {t('console.playlists.playlistDefault')}{t('console.common.' + defaultTransition)})
                          </option>
                          {TRANSITION_OPTIONS.map((opt) => (
                            <option key={opt.value} value={opt.value}>
                              {t('console.playlists.custom')} {t('console.common.' + opt.value)}
                            </option>
                          ))}
                        </select>
                      </>
                    )}

                    {it.transition_override && isDirectionalTransition(effectiveTr) && (
                      <select
                        aria-label={`${t('console.playlists.direction')} ${idx + 1}`}
                        value={effectiveDir}
                        onMouseDown={(e) => e.stopPropagation()}
                        onChange={(e) =>
                          updateItemDirection(it.id, e.target.value as TransitionDirection)
                        }
                        className="rounded border border-slate-700 bg-slate-900 px-2 py-0.5 text-[11px] text-slate-200"
                      >
                        {DIRECTION_OPTIONS.map((opt) => (
                          <option key={opt.value} value={opt.value}>
                            {t('console.common.' + opt.value)}
                          </option>
                        ))}
                      </select>
                    )}

                    {it.type === 'databound' && (
                      <select
                        aria-label={`${t('console.playlists.widgetLayout')} ${idx + 1}`}
                        value={it.widget_layout || 'table'}
                        onMouseDown={(e) => e.stopPropagation()}
                        onChange={(e) =>
                          updateItemWidgetLayout(it.id, e.target.value as WidgetLayout)
                        }
                        className="rounded border border-emerald-500/40 bg-emerald-500/10 px-2 py-0.5 text-[11px] text-emerald-300"
                      >
                        {Object.entries(WIDGET_LAYOUT_LABELS).map(([k, lbl]) => (
                          <option key={k} value={k}>
                            {t('console.playlists.layout')} {lbl}
                          </option>
                        ))}
                      </select>
                    )}

                    <span className="inline-flex items-center gap-1 text-slate-400">
                      <Hand className="w-3 h-3" />
                      <select
                        aria-label={`${t('console.playlists.touchControls')} ${idx + 1}`}
                        value={
                          it.interactive_override === undefined
                            ? 'inherit'
                            : it.interactive_override
                            ? 'on'
                            : 'off'
                        }
                        onMouseDown={(e) => e.stopPropagation()}
                        onChange={(e) =>
                          updateItemInteractive(it.id, e.target.value as 'inherit' | 'on' | 'off')
                        }
                        className="rounded border border-slate-700 bg-slate-900 px-1.5 py-0.5 text-[11px] text-slate-200"
                      >
                        <option value="inherit">{t('console.playlists.useZoneSettings')}</option>
                        <option value="on">{t('console.playlists.enableTouch')}</option>
                        <option value="off">{t('console.playlists.disableTouch')}</option>
                      </select>
                    </span>

                    <button
                      type="button"
                      aria-label={`${t('console.playlists.itemSchedule')} ${idx + 1}`}
                      onClick={() =>
                        setExpandedScheduleId((cur) => (cur === it.id ? null : it.id))
                      }
                      className={`inline-flex items-center gap-1 rounded border px-2 py-0.5 text-[11px] ${
                        it.schedule_rule
                          ? 'border-blue-500/50 bg-blue-500/15 text-blue-300 font-semibold'
                          : 'border-slate-700 bg-slate-900 text-slate-300'
                      }`}
                    >
                      <CalendarClock className="w-3 h-3" />
                      {it.schedule_rule?.start_hhmm && it.schedule_rule?.end_hhmm
                        ? `${it.schedule_rule.start_hhmm}–${it.schedule_rule.end_hhmm} (${it.schedule_rule.time_mode === 'local' ? t('console.playlists.screenTime') : 'UTC'})`
                        : it.schedule_rule
                        ? `Programmato (${it.schedule_rule.time_mode === 'local' ? t('console.playlists.screenTime') : 'UTC'})`
                        : t('console.playlists.schedule')}
                    </button>

                    {it.type === 'clock' && (
                      <button
                        type="button"
                        aria-label={`${t('console.playlists.customizeItemSchedule')} ${idx + 1}`}
                        onClick={() =>
                          setExpandedClockId((cur) => (cur === it.id ? null : it.id))
                        }
                        className="inline-flex items-center gap-1 rounded border border-amber-500/40 bg-amber-500/15 px-2 py-0.5 text-[11px] font-semibold text-amber-200"
                      >
                        <Clock className="w-3 h-3" />
                        {t('console.playlists.customizeSchedule')}
                      </button>
                    )}
                  </div>

                  {it.type === 'clock' && expandedClockId === it.id && (
                    <div className="ml-6 grid grid-cols-1 md:grid-cols-3 gap-2.5 items-stretch">
                      <div className="md:col-span-2">
                        <ClockConfigEditor
                          value={it.clock_config}
                          onChange={(nextCfg) => updateItemClockConfig(it.id, nextCfg)}
                        />
                      </div>
                      <div className="rounded-lg border border-slate-800 overflow-hidden min-h-[120px]">
                        <ClockWidgetPreview config={it.clock_config} compact />
                      </div>
                    </div>
                  )}

                  {expandedScheduleId === it.id && (
                    <div className="ml-6 rounded-lg border border-slate-800 bg-[var(--ws-recessed)] p-2.5 space-y-2 text-[11px]">
                      <div className="grid grid-cols-2 sm:grid-cols-5 gap-2">
                        <label className="block text-slate-400">
                          {t('console.playlists.timeZone1502')}
                          <select
                            aria-label={`${t('console.playlists.itemTimeZone')} ${idx + 1}`}
                            value={(it.schedule_rule?.time_mode ?? daypartTimeMode) === 'local' ? 'local' : 'utc'}
                            onChange={(e) =>
                              updateItemScheduleRule(it.id, {
                                time_mode: e.target.value as ScheduleTimeMode,
                              })
                            }
                            className="mt-0.5 w-full rounded border border-slate-700 bg-slate-950 px-2 py-1 text-white"
                          >
                            <option value="utc">{t('console.playlists.universalTimeUtc')}</option>
                            <option value="local">{t('console.playlists.screenTime')}</option>
                          </select>
                        </label>
                        <label className="block text-slate-400">
                          {t('console.playlists.from')}{it.schedule_rule?.time_mode === 'local' ? t('console.devices.local') : 'UTC'})
                          <input
                            type="time"
                            aria-label={`${t('console.playlists.startTime1521')} ${idx + 1}`}
                            value={it.schedule_rule?.start_hhmm || ''}
                            onChange={(e) =>
                              updateItemScheduleRule(it.id, { start_hhmm: e.target.value })
                            }
                            className="mt-0.5 w-full rounded border border-slate-700 bg-slate-950 px-2 py-1 text-white"
                          />
                        </label>
                        <label className="block text-slate-400">
                          {t('console.playlists.to')}{it.schedule_rule?.time_mode === 'local' ? t('console.devices.local') : 'UTC'})
                          <input
                            type="time"
                            aria-label={`${t('console.playlists.endTime1533')} ${idx + 1}`}
                            value={it.schedule_rule?.end_hhmm || ''}
                            onChange={(e) =>
                              updateItemScheduleRule(it.id, { end_hhmm: e.target.value })
                            }
                            className="mt-0.5 w-full rounded border border-slate-700 bg-slate-950 px-2 py-1 text-white"
                          />
                        </label>
                        <label className="block text-slate-400">
                          {t('console.playlists.startDate')}
                          <input
                            type="date"
                            aria-label={`${t('console.playlists.itemStartDate')} ${idx + 1}`}
                            value={it.schedule_rule?.start_date || ''}
                            onChange={(e) =>
                              updateItemScheduleRule(it.id, { start_date: e.target.value })
                            }
                            className="mt-0.5 w-full rounded border border-slate-700 bg-slate-950 px-2 py-1 text-white"
                          />
                        </label>
                        <label className="block text-slate-400">
                          {t('console.playlists.endDate')}
                          <input
                            type="date"
                            aria-label={`${t('console.playlists.itemEndDate')} ${idx + 1}`}
                            value={it.schedule_rule?.end_date || ''}
                            onChange={(e) =>
                              updateItemScheduleRule(it.id, { end_date: e.target.value })
                            }
                            className="mt-0.5 w-full rounded border border-slate-700 bg-slate-950 px-2 py-1 text-white"
                          />
                        </label>
                      </div>
                      <div className="flex flex-wrap items-center justify-between gap-2">
                        <div className="flex flex-wrap items-center gap-1">
                          <span className="text-slate-400 mr-1">{t('console.playlists.days')}</span>
                          {WEEKDAY_SHORT.map((d) => {
                            const active = (it.schedule_rule?.days_of_week || []).includes(d.val);
                            return (
                              <button
                                key={d.val}
                                type="button"
                                onClick={() => {
                                  const cur = it.schedule_rule?.days_of_week || [];
                                  const next = active
                                    ? cur.filter((x) => x !== d.val)
                                    : [...cur, d.val];
                                  updateItemScheduleRule(it.id, { days_of_week: next });
                                }}
                                className={`rounded px-2 py-0.5 text-[10px] font-semibold border ${
                                  active
                                    ? 'bg-blue-600 text-white border-blue-500'
                                    : 'bg-slate-900 text-slate-300 border-slate-700'
                                }`}
                              >
                                {d.label}
                              </button>
                            );
                          })}
                        </div>
                        {it.schedule_rule && (
                          <button
                            type="button"
                            onClick={() => updateItemScheduleRule(it.id, null)}
                            className="text-[10px] font-semibold text-rose-400 hover:underline"
                          >
                            {t('console.playlists.removeSchedule')}
                          </button>
                        )}
                      </div>
                    </div>
                  )}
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
            {editingId ? t('console.playlists.saveChanges') : t('console.playlists.savePlaylist')}
          </button>
        </form>

        {/* Right Column: Searchable Media Picker (only during editing/creation) + Existing Playlists */}
        <div className="xl:col-span-5 space-y-6">
          <div className="rounded-xl border border-slate-800 bg-slate-900/70 p-4 sm:p-5 space-y-3">
            <h3 className="text-sm font-semibold text-white">{t('console.playlists.mediaLibrary')}</h3>

            <div className="relative">
              <Search className="w-3.5 h-3.5 text-slate-400 absolute left-3 top-1/2 -translate-y-1/2" />
              <input
                type="text"
                aria-label={t('console.playlists.searchMediaLibrary')}
                value={mediaQuery}
                onChange={(e) => setMediaQuery(e.target.value)}
                placeholder={t('console.playlists.searchByNameOrTag')}
                className="w-full rounded-lg border border-slate-700 bg-slate-950 pl-8 pr-3 py-1.5 text-xs text-white placeholder-slate-500"
              />
            </div>

            <div className="flex flex-wrap gap-1.5">
              {(
                [
                  { id: 'all', label: t('console.overview.all') },
                  { id: 'video', label: 'Video' },
                  { id: 'image', label: t('console.common.images') },
                  { id: 'pdf', label: 'PDF' },
                  { id: 'audio', label: 'Audio' },
                  { id: 'html5', label: 'HTML5 .ZIP' },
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
                  {t('console.playlists.noMatchingMedia')}
                </div>
              ) : (
                filteredMedia.map((m) => {
                  const isVideo = m.mime_type.startsWith('video/');
                  const isImage = m.mime_type.startsWith('image/');
                  const isAudio = m.mime_type.startsWith('audio/');
                  const isHtml5 =
                    m.mime_type === 'application/vnd.whysignage.html5+zip' ||
                    m.mime_type === 'application/zip';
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
                        ) : isHtml5 ? (
                          <Globe className="w-4 h-4 text-sky-400 shrink-0" />
                        ) : (
                          <FileText className="w-4 h-4 text-amber-400 shrink-0" />
                        )}
                        <div className="min-w-0">
                          <div className="text-slate-200 font-medium truncate">{m.filename}</div>
                          <div className="flex flex-wrap items-center gap-1.5 text-[10px] text-slate-400">
                            <span>{formatDuration(m.duration_ms)}</span>
                            {m.has_audio && (
                              <span className="text-emerald-400 flex items-center gap-0.5">
                                <Volume2 className="w-2.5 h-2.5" /> {t('console.media.audio')}
                              </span>
                            )}
                            {m.chroma_key?.enabled && (
                              <span className="text-emerald-300">{t('console.media.greenScreen')}</span>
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
                        aria-label={`${t('console.playlists.addMedia')} ${m.filename}`}
                        onClick={() => addMediaItem(m)}
                        className="rounded-md bg-indigo-600/20 hover:bg-indigo-600 border border-indigo-500/40 px-2.5 py-1 text-[11px] font-semibold text-indigo-200 hover:text-white shrink-0"
                      >
                        + Media
                      </button>
                    </div>
                  );
                })
              )}
            </div>

            <AppLibrary uiMode={uiMode} lang={locale} onWeb={addWebItem} onAsset={addMediaItem} onRefresh={onRefresh} onNotify={onNotify} />
            <div className="flex gap-2 pt-2 border-t border-slate-800">
              <input
                type="url"
                value={webUrl}
                onChange={(e) => setWebUrl(e.target.value)}
                placeholder={t('console.playlists.webAddress')}
                className="flex-1 rounded-lg border border-slate-700 bg-slate-950 px-3 py-1.5 text-xs text-white"
              />
              <button
                type="button"
                onClick={() => addWebItem()}
                className="rounded-lg bg-slate-800 hover:bg-slate-700 px-3 py-1.5 text-xs font-semibold text-white"
              >
                + Web
              </button>
            </div>

            <div className="flex gap-2">
              <input
                type="text"
                aria-label={t('console.playlists.liveStreamUrl')}
                value={streamUrl}
                onChange={(e) => setStreamUrl(e.target.value)}
                placeholder="rtsp://... o https://.../live.m3u8 (Stream Live)"
                className="flex-1 rounded-lg border border-slate-700 bg-slate-950 px-3 py-1.5 text-xs text-white"
              />
              <button
                type="button"
                onClick={addStreamItem}
                className="inline-flex items-center gap-1 rounded-lg border border-cyan-500/40 bg-cyan-500/15 hover:bg-cyan-500/25 px-3 py-1.5 text-xs font-semibold text-cyan-300"
              >
                {t('console.playlists.addStream')}
              </button>
            </div>

            <div className="pt-3 border-t border-slate-800 space-y-2">
              <div className="flex items-center justify-between gap-2 rounded-lg border border-amber-500/30 bg-amber-500/10 px-3 py-2 text-xs">
                <div className="flex items-center gap-2 min-w-0">
                  <Clock className="w-4 h-4 text-amber-300 shrink-0" />
                  <div className="min-w-0">
                    <div className="font-semibold text-white truncate">{t('console.playlists.clock')}</div>
                    <div className="text-[10px] text-slate-400">{t('console.playlists.analogDigitalOrHybridClockWithNtp')}</div>
                  </div>
                </div>
                <button
                  type="button"
                  aria-label={t('console.playlists.addClockToPlaylist')}
                  onClick={addClockItem}
                  className="rounded-md bg-amber-500/20 hover:bg-amber-500/35 border border-amber-500/40 px-2.5 py-1 text-[11px] font-semibold text-amber-200 shrink-0"
                >
                  {t('console.playlists.addClock')}
                </button>
              </div>
            </div>

            {dataSources.length > 0 && (
              <div className="pt-3 border-t border-slate-800 space-y-2">
                <div className="flex items-center gap-1.5 text-xs font-semibold text-white">
                  <Database className="w-3.5 h-3.5 text-emerald-400" />
                  {t('console.playlists.liveDataWidget')}
                </div>
                <div className="space-y-1.5 max-h-40 overflow-y-auto">
                  {dataSources.map((src) => (
                    <div
                      key={src.id}
                      className="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-slate-800 bg-slate-950/70 px-2.5 py-1.5 text-xs"
                    >
                      <span className="font-medium text-slate-200 truncate">{src.name}</span>
                      <div className="flex items-center gap-1.5 shrink-0">
                        <select
                          aria-label={`${t('console.playlists.widgetLayout1825')} ${src.name}`}
                          value={widgetLayoutDraft[src.id] || 'table'}
                          onChange={(e) =>
                            setWidgetLayoutDraft((prev) => ({
                              ...prev,
                              [src.id]: e.target.value as WidgetLayout,
                            }))
                          }
                          className="rounded border border-slate-700 bg-slate-900 px-1.5 py-0.5 text-[11px] text-slate-200"
                        >
                          <option value="table">{t('console.playlists.table')}</option>
                          <option value="menu">{t('console.playlists.priceList')}</option>
                          <option value="cards">{t('console.playlists.cardGrid')}</option>
                          <option value="ticker">{t('console.playlists.scrollingText')}</option>
                        </select>
                        <button
                          type="button"
                          onClick={() => addDataBoundItem(src)}
                          className="rounded-md bg-emerald-600/20 hover:bg-emerald-600 border border-emerald-500/40 px-2 py-0.5 text-[11px] font-semibold text-emerald-300 hover:text-white"
                        >
                          {t('console.playlists.addWidget')}
                        </button>
                      </div>
                    </div>
                  ))}
                </div>
              </div>
            )}

            {wayfinderBuildings.length > 0 && (
              <div className="pt-3 border-t border-slate-800 space-y-2">
                <div className="flex items-center gap-1.5 text-xs font-semibold text-white">
                  <Compass className="w-3.5 h-3.5 text-sky-400" />
                  {t('console.playlists.interactiveMap')}
                </div>
                <div className="space-y-1.5 max-h-32 overflow-y-auto">
                  {wayfinderBuildings.map((b) => (
                    <div
                      key={b.id}
                      className="flex items-center justify-between gap-2 rounded-lg border border-slate-800 bg-slate-950/70 px-2.5 py-1.5 text-xs"
                    >
                      <span className="font-medium text-slate-200 truncate">
                        {b.name} ({b.graph.floors.length} {t('console.playlists.floors')}
                      </span>
                      <button
                        type="button"
                        onClick={() => addWayfinderItem(b)}
                        className="rounded-md bg-sky-600/20 hover:bg-sky-600 border border-sky-500/40 px-2 py-0.5 text-[11px] font-semibold text-sky-300 hover:text-white shrink-0"
                      >
                        {t('console.playlists.addMap')}
                      </button>
                    </div>
                  ))}
                </div>
              </div>
            )}

            {clientPluginWidgets.length > 0 && (
              <div className="pt-3 border-t border-slate-800 space-y-2">
                <div className="flex items-center gap-1.5 text-xs font-semibold text-white">
                  <Puzzle className="w-3.5 h-3.5 text-purple-400" />
                  {t('console.playlists.installedWidgets')}
                </div>
                <div className="space-y-1.5 max-h-32 overflow-y-auto">
                  {clientPluginWidgets.map((pw) => (
                    <div
                      key={pw.id}
                      className="flex items-center justify-between gap-2 rounded-lg border border-slate-800 bg-slate-950/70 px-2.5 py-1.5 text-xs"
                    >
                      <div className="min-w-0">
                        <div className="font-medium text-slate-200 truncate">{pw.name}</div>
                        <div className="text-[10px] font-mono text-slate-400 truncate">
                          v{pw.version} · {pw.entrypoint}
                        </div>
                      </div>
                      <button
                        type="button"
                        aria-label={`${t('console.playlists.addPluginWidget')} ${pw.id}`}
                        onClick={() => addClientPluginWidgetItem(pw)}
                        className="rounded-md bg-purple-600/20 hover:bg-purple-600 border border-purple-500/40 px-2 py-0.5 text-[11px] font-semibold text-purple-300 hover:text-white shrink-0"
                      >
                        {t('console.playlists.addPluginWidget1906')}
                      </button>
                    </div>
                  ))}
                </div>
              </div>
            )}
          </div>
        </div>
      </div>
    </div>
  );
};
