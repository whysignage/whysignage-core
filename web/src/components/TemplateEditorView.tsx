import { ConfirmAction, FilterSummary, SearchField } from './ManagementControls';
import { useI18n } from '../i18n';
import React, { useEffect, useMemo, useState } from 'react';
import {
  ArrowDown,
  ArrowUp,
  Check,
  CheckCircle2,
  Clock,
  Copy,
  Eye,
  GripVertical,
  Layers,
  ListVideo,
  Lock,
  Monitor,
  Plus,
  Redo2,
  Save,
  Search,
  Send,
  ShieldCheck,
  Trash2,
  Undo2,
  Volume2,
  VolumeX,
  X,
} from 'lucide-react';
import { api } from '../api';
import { ModalDialog } from './ModalDialog';
import type {
  ClockConfigSpec,
  DataBoundSourceRecord,
  Device,
  DeviceGroup,
  MediaAsset,
  Playlist,
  PlaylistItemSpec,
  Role,
  Template,
  User,
  WayfinderBuildingRecord,
  WidgetLayout,
  ZoneSpec,
} from '../types';
import { AssignmentConfirmModal, extractCityFromLocation } from './AssignmentConfirmModal';
import { DEFAULT_CLOCK_CONFIG, ClockConfigEditor, ClockWidgetPreview } from './ClockWidgetPreview';
import { LiveTemplatePreviewModal } from './LiveTemplatePreviewModal';
import { WysiwygZoneCanvas } from './WysiwygZoneCanvas';

interface TemplateEditorViewProps {
  templates: Template[];
  playlists: Playlist[];
  devices: Device[];
  groups?: DeviceGroup[];
  roles?: Role[];
  currentUser?: User | null;
  media?: MediaAsset[];
  dataSources?: DataBoundSourceRecord[];
  wayfinderBuildings?: WayfinderBuildingRecord[];
  onRefresh: () => Promise<void>;
  onNotify: (msg: string) => void;
}

const ASPECT_PRESETS = [
  { label: '16:9 Landscape (1920x1080)', w: 1920, h: 1080 },
  { label: '9:16 Vertical (1080x1920)', w: 1080, h: 1920 },
  { label: '4K UHD Landscape (3840x2160)', w: 3840, h: 2160 },
  { label: '4K UHD Vertical (2160x3840)', w: 2160, h: 3840 },
  { label: '21:9 Ultrawide (2560x1080)', w: 2560, h: 1080 },
];

const LAYOUT_PRESETS: Array<{ id: string; label: string; zones: ZoneSpec[] }> = [
  {
    id: 'preset-1z',
    label: '1 Zona (Fullscreen)',
    zones: [
      { id: 'zone-main', name: 'Fullscreen', x: 0, y: 0, w: 1, h: 1, z_index: 1, audio_enabled: true, volume: 80, interactive: false, playlist_id: '' },
    ],
  },
  {
    id: 'preset-2z',
    label: '2 Zone (Split 70/30)',
    zones: [
      { id: 'zone-1', name: 'Video Principale', x: 0, y: 0, w: 0.7, h: 1, z_index: 1, audio_enabled: true, volume: 80, interactive: false, playlist_id: '' },
      { id: 'zone-2', name: 'Sidebar Info', x: 0.7, y: 0, w: 0.3, h: 1, z_index: 2, audio_enabled: false, volume: 0, interactive: true, playlist_id: '' },
    ],
  },
  {
    id: 'preset-3z',
    label: '3 Zone (Main + Sidebar + Ticker)',
    zones: [
      { id: 'zone-1', name: 'Main Stage', x: 0, y: 0, w: 0.75, h: 0.85, z_index: 1, audio_enabled: true, volume: 80, interactive: false, playlist_id: '' },
      { id: 'zone-2', name: 'Sidebar', x: 0.75, y: 0, w: 0.25, h: 0.85, z_index: 2, audio_enabled: false, volume: 0, interactive: true, playlist_id: '' },
      { id: 'zone-3', name: 'Ticker Footer', x: 0, y: 0.85, w: 1, h: 0.15, z_index: 3, audio_enabled: false, volume: 0, interactive: false, playlist_id: '' },
    ],
  },
  {
    id: 'preset-4z',
    label: '4 Zone (Griglia 2x2)',
    zones: [
      { id: 'zone-1', name: 'Top-Left', x: 0, y: 0, w: 0.5, h: 0.5, z_index: 1, audio_enabled: true, volume: 80, interactive: false, playlist_id: '' },
      { id: 'zone-2', name: 'Top-Right', x: 0.5, y: 0, w: 0.5, h: 0.5, z_index: 2, audio_enabled: false, volume: 0, interactive: false, playlist_id: '' },
      { id: 'zone-3', name: 'Bottom-Left', x: 0, y: 0.5, w: 0.5, h: 0.5, z_index: 3, audio_enabled: false, volume: 0, interactive: true, playlist_id: '' },
      { id: 'zone-4', name: 'Bottom-Right', x: 0.5, y: 0.5, w: 0.5, h: 0.5, z_index: 4, audio_enabled: false, volume: 0, interactive: true, playlist_id: '' },
    ],
  },
  {
    id: 'preset-pip',
    label: 'Picture-in-Picture (Sfondo + Riquadro)',
    zones: [
      { id: 'zone-bg', name: 'Sfondo Fullscreen', x: 0, y: 0, w: 1, h: 1, z_index: 1, audio_enabled: true, volume: 80, interactive: false, playlist_id: '', fit: 'cover', opacity: 1 },
      { id: 'zone-pip', name: 'Riquadro PiP (Sovrapponibile)', x: 0.64, y: 0.58, w: 0.32, h: 0.36, z_index: 2, audio_enabled: false, volume: 0, interactive: false, playlist_id: '', background: 'transparent', fit: 'contain', opacity: 1 },
    ],
  },
  {
    id: 'preset-logo',
    label: 'Sfondo + Logo/Greenscreen Sovraimpresso',
    zones: [
      { id: 'zone-base', name: 'Contenuto Base', x: 0, y: 0, w: 1, h: 1, z_index: 1, audio_enabled: true, volume: 80, interactive: false, playlist_id: '', fit: 'cover', opacity: 1 },
      { id: 'zone-overlay', name: 'Overlay Trasparente / Logo', x: 0.76, y: 0.04, w: 0.2, h: 0.2, z_index: 2, audio_enabled: false, volume: 0, interactive: false, playlist_id: '', background: 'transparent', fit: 'contain', opacity: 1 },
    ],
  },
];

export const TemplateEditorView: React.FC<TemplateEditorViewProps> = ({
  templates,
  playlists,
  devices,
  groups = [],
  roles = [],
  currentUser = null,
  media = [],
  dataSources = [],
  wayfinderBuildings = [],
  onRefresh,
  onNotify,
}) => {
  const { t: translate } = useI18n();
  const [templateQuery, setTemplateQuery] = useState('');
  const [editingId, setEditingId] = useState<string>('');
  const [name, setName] = useState('Nuovo Layout Multizona');
  const [canvasDim, setCanvasDim] = useState({ width: 1920, height: 1080 });
  const [zones, setZones] = useState<ZoneSpec[]>([
    {
      id: 'zone-1',
      name: 'Video Principale',
      x: 0,
      y: 0,
      w: 0.72,
      h: 1,
      z_index: 1,
      audio_enabled: true,
      volume: 80,
      interactive: false,
      playlist_id: '',
    },
    {
      id: 'zone-2',
      name: 'Barra Info',
      x: 0.72,
      y: 0,
      w: 0.28,
      h: 1,
      z_index: 2,
      audio_enabled: false,
      volume: 0,
      interactive: true,
      playlist_id: '',
    },
  ]);
  const [selectedZoneId, setSelectedZoneId] = useState<string>('zone-1');
  const [history, setHistory] = useState<ZoneSpec[][]>([]);
  const [future, setFuture] = useState<ZoneSpec[][]>([]);
  const [previewOpen, setPreviewOpen] = useState(false);

  // Drag & drop Z-index layer reordering + Playlist dock filter + Targeted publish modal
  const [draggingLayerId, setDraggingLayerId] = useState<string | null>(null);
  const [dragOverLayerId, setDragOverLayerId] = useState<string | null>(null);
  const [playlistQuery, setPlaylistQuery] = useState('');
  const [publishModalOpen, setPublishModalOpen] = useState(false);
  const [publishConfirmOpen, setPublishConfirmOpen] = useState(false);
  const [targetDeviceIds, setTargetDeviceIds] = useState<string[]>([]);
  const [targetGroupIds, setTargetGroupIds] = useState<string[]>([]);
  const [publishTagExpr, setPublishTagExpr] = useState('');
  const [publishing, setPublishing] = useState(false);

  const commitZones = (next: ZoneSpec[]) => {
    setHistory((h) => [...h.slice(-25), zones]);
    setFuture([]);
    setZones(next);
  };

  const undo = () => {
    if (history.length === 0) return;
    const prev = history[history.length - 1];
    setFuture((f) => [zones, ...f]);
    setHistory((h) => h.slice(0, -1));
    setZones(prev);
    if (!prev.some(zone => zone.id === selectedZoneId)) setSelectedZoneId(prev[0]?.id || '');
  };

  const redo = () => {
    if (future.length === 0) return;
    const next = future[0];
    setHistory((h) => [...h, zones]);
    setFuture((f) => f.slice(1));
    setZones(next);
    if (!next.some(zone => zone.id === selectedZoneId)) setSelectedZoneId(next[0]?.id || '');
  };

  const selectedZone = zones.find((z) => z.id === selectedZoneId) || null;
  const currentUserRoleId = useMemo(() => {
    if (!currentUser) return '';
    if (currentUser.role_id) return currentUser.role_id;
    const bySlug = roles.find((r) => r.slug === currentUser.role);
    return bySlug?.id || '';
  }, [currentUser, roles]);
  const isZoneLockedByOwner = (z: ZoneSpec) =>
    Boolean(
      currentUser &&
        currentUser.role !== 'super_admin' &&
        currentUser.role !== 'admin' &&
        z.owner_role_id &&
        currentUserRoleId !== z.owner_role_id
    );
  const selectedZoneLocked = selectedZone ? isZoneLockedByOwner(selectedZone) : false;
  const approvedDevices = useMemo(
    () => devices.filter((d) => d.pairing_status === 'approved'),
    [devices]
  );

  const onKeyDownRef = React.useRef<(e: KeyboardEvent) => void>(() => {});
  onKeyDownRef.current = (e: KeyboardEvent) => {
    const target = e.target as HTMLElement | null;
    if (e.defaultPrevented || e.isComposing || document.querySelector('dialog[open]') ||
        target?.isContentEditable || target?.closest?.('input,textarea,select,header,aside,nav')) return;

    if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'z') {
      e.preventDefault();
      if (e.shiftKey) redo();
      else undo();
      return;
    }
    if (!selectedZone || selectedZoneLocked) return;
    const step = e.shiftKey ? 0.05 : 0.01;
    if (e.key === 'ArrowLeft') {
      e.preventDefault();
      commitZones(zones.map((z) => (z.id === selectedZone.id ? { ...z, x: Math.max(0, Number((z.x - step).toFixed(3))) } : z)));
    } else if (e.key === 'ArrowRight') {
      e.preventDefault();
      commitZones(zones.map((z) => (z.id === selectedZone.id ? { ...z, x: Math.min(1 - z.w, Number((z.x + step).toFixed(3))) } : z)));
    } else if (e.key === 'ArrowUp') {
      e.preventDefault();
      commitZones(zones.map((z) => (z.id === selectedZone.id ? { ...z, y: Math.max(0, Number((z.y - step).toFixed(3))) } : z)));
    } else if (e.key === 'ArrowDown') {
      e.preventDefault();
      commitZones(zones.map((z) => (z.id === selectedZone.id ? { ...z, y: Math.min(1 - z.h, Number((z.y + step).toFixed(3))) } : z)));
    } else if ((e.key === 'Delete' || e.key === 'Backspace') && zones.length > 1) {
      e.preventDefault();
      const next = zones.filter((z) => z.id !== selectedZone.id);
      commitZones(next);
      setSelectedZoneId(next[0]?.id || '');
    }
  };

  // Keyboard shortcuts (Ctrl/Cmd+Z, Arrow nudge, Delete)
  useEffect(() => {
    const listener = (e: KeyboardEvent) => onKeyDownRef.current(e);
    window.addEventListener('keydown', listener);
    return () => window.removeEventListener('keydown', listener);
  }, []);

  const updateSelected = (patch: Partial<ZoneSpec>) => {
    if (!selectedZone || selectedZoneLocked) return;
    commitZones(zones.map((z) => (z.id === selectedZone.id ? { ...z, ...patch } : z)));
  };

  const assignPlaylistToZone = (zoneId: string, playlistId: string) => {
    const targetZone = zones.find((z) => z.id === zoneId);
    if (!targetZone || isZoneLockedByOwner(targetZone)) return;
    const pl = playlists.find((p) => p.id === playlistId);
    if (!pl) return;
    setSelectedZoneId(zoneId);
    commitZones(zones.map(z => z.id === zoneId
      ? { ...z, playlist_id: playlistId, fixed_item: undefined }
      : z));
    onNotify(`Playlist "${pl.name}" assegnata a "${targetZone.name}"`);
  };

  const addZone = () => {
    const id = `zone-${Date.now().toString(36)}`;
    const next: ZoneSpec = {
      id,
      name: `Zona ${zones.length + 1}`,
      x: 0.1,
      y: 0.1,
      w: 0.35,
      h: 0.35,
      z_index: zones.length + 1,
      audio_enabled: false,
      volume: 50,
      interactive: false,
      playlist_id: playlists[0]?.id || '',
    };
    commitZones([...zones, next]);
    setSelectedZoneId(id);
  };

  const duplicateSelected = () => {
    if (!selectedZone) return;
    const id = `zone-${Date.now().toString(36)}`;
    const clone: ZoneSpec = {
      ...selectedZone,
      id,
      name: `${selectedZone.name} (Copia)`,
      x: Math.max(0, Math.min(1 - selectedZone.w, selectedZone.x + 0.05)),
      y: Math.max(0, Math.min(1 - selectedZone.h, selectedZone.y + 0.05)),
      z_index: zones.length + 1,
    };
    commitZones([...zones, clone]);
    setSelectedZoneId(id);
  };

  const handleSave = async (): Promise<Template> => {
    const payload = {
      name: name.trim() || 'Layout Senza Nome',
      width: canvasDim.width,
      height: canvasDim.height,
      zones,
    };
    const saved = editingId
      ? await api.updateTemplate(editingId, payload)
      : await api.createTemplate(payload);
    const maybePending = saved as Template & {
      status?: string;
      approval_request?: { id: string };
      template?: Template;
    };
    if (maybePending.status === 'pending_approval' || maybePending.approval_request) {
      await onRefresh();
      onNotify('Modifica zona protetta inviata in Governance per approvazione');
      return maybePending.template || (saved as Template);
    }
    setEditingId(saved.id);
    await onRefresh();
    onNotify('Template salvato');
    return saved;
  };

  const openPublishModal = () => {
    const unlocked = approvedDevices.filter((d) => !d.assignment_locked);
    const preselected = editingId
      ? unlocked.filter((d) => d.template_id === editingId).map((d) => d.id)
      : [];
    setTargetDeviceIds(preselected.length > 0 ? preselected : unlocked.map((d) => d.id));
    setTargetGroupIds([]);
    setPublishTagExpr('');
    setPublishConfirmOpen(false);
    setPublishModalOpen(true);
  };

  const targetSummary = useMemo(() => {
    const groupSet = new Set(targetGroupIds);
    const matched = approvedDevices.filter(
      (d) => targetDeviceIds.includes(d.id) || (d.group_id && groupSet.has(d.group_id))
    );
    return {
      unlocked: matched.filter((d) => !d.assignment_locked),
      locked: matched.filter((d) => Boolean(d.assignment_locked)),
    };
  }, [approvedDevices, targetDeviceIds, targetGroupIds]);

  const handleConfirmPublish = async () => {
    setPublishing(true);
    try {
      const saved = await handleSave();
      const res = await api.publish({
        template_id: saved.id,
        device_ids: targetDeviceIds,
        group_ids: targetGroupIds,
        ...(publishTagExpr.trim() ? { target_tag_expr: publishTagExpr.trim() } : {}),
      });
      setPublishConfirmOpen(false);
      setPublishModalOpen(false);
      await onRefresh();
      onNotify(`Template pubblicato su ${res.published.length} schermi`);
    } finally {
      setPublishing(false);
    }
  };

  const convertFixedZoneToPlaylist = async (zone: ZoneSpec) => {
    if (!zone.fixed_item) return;
    const item: PlaylistItemSpec = {
      ...zone.fixed_item,
      id: zone.fixed_item.id || `it-${Date.now()}`,
      infinite: true,
      order: 0,
    };
    const created = await api.createPlaylist({
      name: `${zone.name || 'Zona'} — Contenuto`,
      sync_enabled: false,
      epoch_anchor_ms: 1767225600000,
      items: [item],
    });
    commitZones(
      zones.map((z) =>
        z.id === zone.id ? { ...z, playlist_id: created.id, fixed_item: undefined } : z
      )
    );
    await onRefresh();
    onNotify(`Contenuto convertito nella playlist "${created.name}"`);
  };

  const handleRequestApproval = async () => {
    const gated = zones.find((z) => z.approval_policy && z.approval_policy !== 'none');
    const policy = gated?.approval_policy || 'single';
    const required =
      policy === 'quorum'
        ? Math.max(2, gated?.approval_quorum || 2)
        : policy === 'unanimous'
        ? gated?.approver_role_ids?.length || Math.max(2, roles.length)
        : 1;
    await api.createApproval({
      resource_type: 'template',
      resource_id: editingId || `tpl-draft-${Date.now().toString(36)}`,
      zone_id: gated?.id,
      policy,
      required_approvals: required,
      payload: {
        name: name.trim() || 'Layout Senza Nome',
        width: canvasDim.width,
        height: canvasDim.height,
        zones,
      },
    });
    await onRefresh();
    onNotify('Richiesta di approvazione inviata in Governance');
  };

  const loadTemplate = (t: Template) => {
    setEditingId(t.id);
    setName(t.name);
    setCanvasDim({ width: t.width, height: t.height });
    setZones(t.zones);
    setSelectedZoneId(t.zones[0]?.id || '');
    setHistory([]);
    setFuture([]);
  };

  const handleDuplicateTemplate = async (t: Template) => {
    const cloned = await api.createTemplate({
      name: `${t.name} (Copia)`,
      width: t.width,
      height: t.height,
      zones: t.zones,
    });
    await onRefresh();
    loadTemplate(cloned);
    onNotify(`Template "${t.name}" duplicato`);
  };

  const handleDeleteTemplate = async (t: Template) => {
    await api.deleteTemplate(t.id);
    if (editingId === t.id) {
      setEditingId('');
    }
    await onRefresh();
    onNotify(`Template "${t.name}" eliminato`);
  };

  const templateSearch = templateQuery.trim().toLowerCase();
  const visibleTemplates = templates.filter(template =>
    !templateSearch || template.name.toLowerCase().includes(templateSearch) ||
    template.zones.some(zone => zone.name.toLowerCase().includes(templateSearch))
  );
  const sortedZones = zones.toSorted((a, b) => a.z_index - b.z_index);
  const layersTopDown = sortedZones.toReversed();
  const hasApprovalPolicy = zones.some((z) => z.approval_policy && z.approval_policy !== 'none');

  const filteredPlaylists = useMemo(() => {
    const q = playlistQuery.trim().toLowerCase();
    if (!q) return playlists;
    return playlists.filter((p) => p.name.toLowerCase().includes(q));
  }, [playlists, playlistQuery]);

  const moveZoneLayer = (zoneId: string, deltaVisual: -1 | 1) => {
    const idx = layersTopDown.findIndex((z) => z.id === zoneId);
    const targetIdx = idx + deltaVisual;
    if (idx < 0 || targetIdx < 0 || targetIdx >= layersTopDown.length) return;
    if (isZoneLockedByOwner(layersTopDown[idx]) || isZoneLockedByOwner(layersTopDown[targetIdx])) return;
    const reorderedTopDown = [...layersTopDown];
    const [picked] = reorderedTopDown.splice(idx, 1);
    reorderedTopDown.splice(targetIdx, 0, picked);
    const zById = new Map<string, number>();
    reorderedTopDown.forEach((z, i) => {
      zById.set(z.id, reorderedTopDown.length - i);
    });
    commitZones(zones.map((z) => ({ ...z, z_index: zById.get(z.id) ?? z.z_index })));
  };

  const reorderZoneLayer = (fromZoneId: string, toZoneId: string) => {
    if (!fromZoneId || !toZoneId || fromZoneId === toZoneId) return;
    const fromIdx = layersTopDown.findIndex((z) => z.id === fromZoneId);
    const toIdx = layersTopDown.findIndex((z) => z.id === toZoneId);
    if (fromIdx < 0 || toIdx < 0 || fromIdx === toIdx) return;
    if (layersTopDown.slice(Math.min(fromIdx, toIdx), Math.max(fromIdx, toIdx) + 1).some(isZoneLockedByOwner)) return;
    const reorderedTopDown = [...layersTopDown];
    const [picked] = reorderedTopDown.splice(fromIdx, 1);
    reorderedTopDown.splice(toIdx, 0, picked);
    const zById = new Map<string, number>();
    reorderedTopDown.forEach((z, i) => {
      zById.set(z.id, reorderedTopDown.length - i);
    });
    commitZones(zones.map((z) => ({ ...z, z_index: zById.get(z.id) ?? z.z_index })));
  };

  return (
    <div className="space-y-4 [&_select]:max-w-full">
      {templates.length > 0 && (
        <details className="ws-panel rounded-xl border p-3 sm:px-4">
          <summary className="cursor-pointer text-sm font-semibold text-slate-100">
            Template Salvati ({templates.length})
          </summary>
          <div className="mt-3 flex flex-col gap-3 sm:flex-row sm:items-center">
            <SearchField label={translate('console.layoutSearch')} value={templateQuery} onChange={setTemplateQuery} />
            <FilterSummary count={visibleTemplates.length} total={templates.length}
              onReset={templateQuery ? () => setTemplateQuery('') : undefined} />
          </div>
          <div className="mt-3 grid max-h-56 gap-2 overflow-auto sm:grid-cols-2 xl:grid-cols-3">
            {visibleTemplates.map((t) => (
              <div
                key={t.id}
                className={`flex min-w-0 items-center justify-between gap-1.5 rounded-lg px-2.5 py-2 text-sm ${
                  editingId === t.id
                    ? 'bg-indigo-600/30 text-indigo-200 border border-indigo-500/40'
                    : 'bg-slate-950 text-slate-300 hover:bg-slate-800'
                }`}
              >
                <button
                  type="button"
                  onClick={() => loadTemplate(t)}
                  className="flex-1 text-start truncate"
                >
                  {t.name} ({t.zones.length} zone)
                </button>
                <button
                  type="button"
                  aria-label={`Duplica template ${t.name}`}
                  title="Duplica template"
                  onClick={() => void handleDuplicateTemplate(t)}
                  className="rounded p-1 text-slate-400 hover:text-white shrink-0"
                >
                  <Copy className="w-3.5 h-3.5" />
                </button>
                <ConfirmAction
                  aria-label={`Elimina template ${t.name}`}
                  title="Elimina template"
                  action={translate('ops.delete')} targetName={t.name}
                  onConfirm={() => handleDeleteTemplate(t)}
                  className="rounded p-1 text-slate-400 hover:text-rose-400 shrink-0"
                >
                  <Trash2 className="w-3.5 h-3.5" />
                </ConfirmAction>
              </div>
            ))}
          </div>
        </details>
      )}

      {/* Toolbar */}
      <div className="rounded-xl border border-slate-800 bg-[var(--ws-panel)] p-3 sm:p-4 flex flex-wrap items-center justify-between gap-3">
        <div className="flex min-w-0 flex-wrap items-center gap-2">
          <input
            type="text"
            aria-label="Nome Template"
            value={name}
            onChange={(e) => setName(e.target.value)}
            className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-1.5 text-sm font-semibold text-white"
          />
          <select
            aria-label="Risoluzione Template"
            value={
              ASPECT_PRESETS.some((p) => p.w === canvasDim.width && p.h === canvasDim.height)
                ? `${canvasDim.width}x${canvasDim.height}`
                : 'custom'
            }
            onChange={(e) => {
              if (e.target.value === 'custom') return;
              const [w, h] = e.target.value.split('x').map(Number);
              setCanvasDim({ width: w, height: h });
            }}
            className="rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-xs text-slate-200"
          >
            {ASPECT_PRESETS.map((p) => (
              <option key={p.label} value={`${p.w}x${p.h}`}>
                {p.label}
              </option>
            ))}
            <option value="custom">Custom ({canvasDim.width}x{canvasDim.height})</option>
          </select>
          <div className="inline-flex items-center gap-1 text-xs">
            <input
              aria-label="Larghezza Canvas px"
              type="number"
              min={320}
              max={7680}
              value={canvasDim.width}
              onChange={(e) =>
                setCanvasDim((cur) => ({
                  ...cur,
                  width: Math.max(320, Number(e.target.value) || 1920),
                }))
              }
              className="w-20 rounded-lg border border-slate-700 bg-slate-950 px-2 py-1.5 text-xs text-white font-mono"
            />
            <span className="text-slate-400">×</span>
            <input
              aria-label="Altezza Canvas px"
              type="number"
              min={240}
              max={4320}
              value={canvasDim.height}
              onChange={(e) =>
                setCanvasDim((cur) => ({
                  ...cur,
                  height: Math.max(240, Number(e.target.value) || 1080),
                }))
              }
              className="w-20 rounded-lg border border-slate-700 bg-slate-950 px-2 py-1.5 text-xs text-white font-mono"
            />
          </div>
          <select
            aria-label="Preset Layout Zone"
            defaultValue=""
            onChange={(e) => {
              const found = LAYOUT_PRESETS.find((p) => p.id === e.target.value);
              if (found) {
                commitZones(found.zones);
                setSelectedZoneId(found.zones[0]?.id ?? '');
                onNotify(`Preset applicato: ${found.label}`);
              }
            }}
            className="rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-xs text-slate-200"
          >
            <option value="">-- Preset Zone (1/2/3/4) --</option>
            {LAYOUT_PRESETS.map((p) => (
              <option key={p.id} value={p.id}>
                {p.label}
              </option>
            ))}
          </select>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          <button
            type="button"
            onClick={addZone}
            className="inline-flex items-center gap-1 rounded-lg bg-slate-800 hover:bg-slate-700 px-3 py-1.5 text-xs font-semibold text-white"
          >
            <Plus className="w-3.5 h-3.5" />
            Zona
          </button>
          <button
            type="button"
            onClick={duplicateSelected}
            disabled={!selectedZone}
            className="inline-flex items-center gap-1 rounded-lg bg-slate-800 hover:bg-slate-700 disabled:opacity-40 px-2.5 py-1.5 text-xs text-slate-200"
            title="Duplica zona"
          >
            <Copy className="w-3.5 h-3.5" />
          </button>
          <button
            type="button"
            onClick={undo}
            disabled={history.length === 0}
            className="rounded-lg bg-slate-800 hover:bg-slate-700 disabled:opacity-40 p-1.5 text-slate-200"
            title="Annulla"
          >
            <Undo2 className="w-4 h-4" />
          </button>
          <button
            type="button"
            onClick={redo}
            disabled={future.length === 0}
            className="rounded-lg bg-slate-800 hover:bg-slate-700 disabled:opacity-40 p-1.5 text-slate-200"
            title="Ripristina"
          >
            <Redo2 className="w-4 h-4" />
          </button>
          <button
            type="button"
            onClick={() => setPreviewOpen(true)}
            className="inline-flex items-center gap-1 rounded-lg border border-slate-700 px-3 py-1.5 text-xs font-semibold text-slate-200"
          >
            <Eye className="w-3.5 h-3.5" />
            Anteprima
          </button>
          {hasApprovalPolicy && (
            <button
              type="button"
              onClick={() => void handleRequestApproval()}
              className="inline-flex items-center gap-1 rounded-lg bg-amber-600 hover:bg-amber-500 px-3 py-1.5 text-xs font-semibold text-white"
            >
              <ShieldCheck className="w-3.5 h-3.5" />
              Richiedi Approvazione
            </button>
          )}
          <button
            type="button"
            onClick={() => void handleSave()}
            className="inline-flex items-center gap-1 rounded-lg bg-indigo-600 hover:bg-indigo-500 px-3.5 py-1.5 text-xs font-semibold text-white"
          >
            <Save className="w-3.5 h-3.5" />
            Salva
          </button>
          <button
            type="button"
            onClick={openPublishModal}
            className="inline-flex items-center gap-1 rounded-lg bg-emerald-600 hover:bg-emerald-500 px-3.5 py-1.5 text-xs font-semibold text-white"
          >
            <Send className="w-3.5 h-3.5" />
            Pubblica
          </button>
        </div>
      </div>

      {/* Main Workspace: WYSIWYG Stage + Playlist Dock + Zone Inspector */}
      <div className="grid grid-cols-1 xl:grid-cols-3 gap-6">
        <div className="xl:col-span-2 space-y-4">
          <div className="rounded-xl border border-slate-800 bg-[var(--ws-panel)] p-4">
            <WysiwygZoneCanvas
              canvasDim={canvasDim}
              zones={zones}
              selectedZoneId={selectedZoneId}
              playlists={playlists}
              media={media}
              dataSources={dataSources}
              wayfinderBuildings={wayfinderBuildings}
              isZoneLocked={isZoneLockedByOwner}
              onSelectZone={setSelectedZoneId}
              onUpdateZonesLive={setZones}
              onCommitZones={commitZones}
              onAssignPlaylistToZone={assignPlaylistToZone}
            />
          </div>

          {/* Draggable Playlist Assignment Dock */}
          <div className="rounded-xl border border-slate-800 bg-[var(--ws-panel)] p-4 space-y-3">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <div>
                <h3 className="text-sm font-semibold text-white flex items-center gap-2">
                  <ListVideo className="w-4 h-4 text-blue-400" />
                  Playlist Assegnabili ({playlists.length})
                </h3>
                <p className="text-[11px] text-slate-400">
                  Trascina una playlist sopra una zona dello schermo oppure clicca Assegna per la zona selezionata ({selectedZone?.name || 'nessuna'}).
                </p>
              </div>
              <div className="relative">
                <Search className="w-3.5 h-3.5 text-slate-400 absolute left-2.5 top-1/2 -translate-y-1/2 pointer-events-none" />
                <input
                  type="text"
                  aria-label="Cerca playlist dock"
                  value={playlistQuery}
                  onChange={(e) => setPlaylistQuery(e.target.value)}
                  placeholder="Cerca playlist..."
                  className="rounded-lg border border-slate-700 bg-slate-950 pl-8 pr-2.5 py-1 text-xs text-white"
                />
              </div>
            </div>

            {filteredPlaylists.length === 0 ? (
              <p className="text-xs text-slate-400">
                Nessuna playlist disponibile. Creane una nella scheda Playlist.
              </p>
            ) : (
              <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-3 gap-2.5">
                {filteredPlaylists.map((pl) => {
                  const assignedHere = !selectedZone?.fixed_item && selectedZone?.playlist_id === pl.id;
                  const totalSec = Math.round(
                    pl.items.reduce((acc, it) => acc + (it.duration_ms || 0), 0) / 1000
                  );
                  return (
                    <div
                      key={pl.id}
                      draggable
                      onDragStart={(e) => {
                        e.dataTransfer.setData('application/x-whysignage-playlist', pl.id);
                        e.dataTransfer.setData('text/plain', pl.id);
                        e.dataTransfer.effectAllowed = 'copy';
                      }}
                      className={`rounded-xl border p-2.5 flex items-center justify-between gap-2 cursor-grab active:cursor-grabbing ${
                        assignedHere
                          ? 'border-emerald-500/50 bg-emerald-500/10'
                          : 'border-slate-800 bg-[var(--ws-recessed)] hover:border-blue-500/50'
                      }`}
                    >
                      <div className="flex items-center gap-2 min-w-0">
                        <GripVertical className="w-3.5 h-3.5 text-slate-500 shrink-0" />
                        <div className="min-w-0">
                          <div className="text-xs font-semibold text-white truncate">
                            {pl.name}
                          </div>
                          <div className="text-[10px] text-slate-400 ws-kpi-num">
                            {pl.items.length} contenuti •{' '}
                            {pl.items.some((it) => it.infinite) ? '∞ Illimitata' : `${totalSec}s`}
                          </div>
                        </div>
                      </div>
                      <button
                        type="button"
                        disabled={!selectedZone || selectedZoneLocked}
                        aria-label={`Assegna playlist ${pl.name} alla zona selezionata`}
                        onClick={() =>
                          selectedZone && assignPlaylistToZone(selectedZone.id, pl.id)
                        }
                        className={`rounded-lg px-2.5 py-1 text-[11px] font-semibold shrink-0 ${
                          assignedHere
                            ? 'bg-emerald-600 text-white'
                            : 'bg-blue-600 hover:bg-blue-500 text-white'
                        }`}
                      >
                        {assignedHere ? 'Attiva' : 'Assegna'}
                      </button>
                    </div>
                  );
                })}
              </div>
            )}
          </div>
        </div>

        {/* Zone Inspector & Layers */}
        <div className="rounded-xl border border-slate-800 bg-[var(--ws-panel)] p-4 space-y-4">
          {/* Layer Stacking Panel */}
          <div className="rounded-lg border border-slate-800 bg-slate-950/70 p-3 space-y-2">
            <div className="flex items-center justify-between">
              <h3 className="text-xs font-semibold text-white flex items-center gap-1.5">
                <Layers className="w-3.5 h-3.5 text-indigo-400" />
                Livelli & Sovrapposizione (Z-Index)
              </h3>
              <span className="text-[10px] text-slate-400">Trascina o usa ↑↓</span>
            </div>
            <div className="space-y-1">
              {layersTopDown.map((z, idx) => (
                <div
                  key={z.id}
                  data-testid={`layer-row-${z.id}`}
                  draggable={!isZoneLockedByOwner(z)}
                  onDragStart={(e) => {
                    setDraggingLayerId(z.id);
                    e.dataTransfer.effectAllowed = 'move';
                    e.dataTransfer.setData('application/x-whysignage-layer', z.id);
                    e.dataTransfer.setData('text/plain', z.id);
                  }}
                  onDragOver={(e) => {
                    e.preventDefault();
                    e.dataTransfer.dropEffect = 'move';
                    if (dragOverLayerId !== z.id) setDragOverLayerId(z.id);
                  }}
                  onDragLeave={() => {
                    if (dragOverLayerId === z.id) setDragOverLayerId(null);
                  }}
                  onDrop={(e) => {
                    e.preventDefault();
                    const sourceId =
                      draggingLayerId ||
                      e.dataTransfer.getData('application/x-whysignage-layer') ||
                      e.dataTransfer.getData('text/plain');
                    setDragOverLayerId(null);
                    setDraggingLayerId(null);
                    if (sourceId) {
                      reorderZoneLayer(sourceId, z.id);
                    }
                  }}
                  onDragEnd={() => {
                    setDraggingLayerId(null);
                    setDragOverLayerId(null);
                  }}
                  onClick={() => setSelectedZoneId(z.id)}
                  className={`flex items-center justify-between gap-2 rounded-md px-2 py-1 text-[11px] cursor-grab active:cursor-grabbing ${
                    dragOverLayerId === z.id && draggingLayerId !== z.id
                      ? 'border border-emerald-400 bg-emerald-500/15 text-white'
                      : selectedZoneId === z.id
                      ? 'bg-indigo-600/30 border border-indigo-500/40 text-white'
                      : 'bg-slate-900/70 text-slate-300 hover:bg-slate-800'
                  } ${draggingLayerId === z.id ? 'opacity-45' : ''}`}
                >
                  <button type="button" aria-pressed={selectedZoneId === z.id}
                    aria-label={z.name} onClick={() => setSelectedZoneId(z.id)}
                    className="flex min-w-0 flex-1 items-center gap-2 rounded py-1 text-start">
                    <GripVertical className="size-3.5 shrink-0 text-slate-500" />
                    <span className="min-w-0">
                      <span className="block truncate text-xs font-medium">Z:{z.z_index} — {z.name}</span>
                      <span className="block truncate text-slate-400">
                        {z.fixed_item ? z.fixed_item.type :
                          playlists.find(playlist => playlist.id === z.playlist_id)?.name ||
                          z.playlist_id || translate('console.unassigned')}
                      </span>
                    </span>
                    {isZoneLockedByOwner(z) && <Lock className="size-3.5 shrink-0" />}
                  </button>
                  <div className="flex items-center gap-1 shrink-0">
                    <button
                      type="button"
                      aria-label={`Porta sopra ${z.name}`}
                      disabled={idx === 0 || isZoneLockedByOwner(z) || isZoneLockedByOwner(layersTopDown[idx - 1])}
                      onClick={(e) => {
                        e.stopPropagation();
                        moveZoneLayer(z.id, -1);
                      }}
                      className="rounded p-1.5 text-slate-400 hover:bg-slate-800 hover:text-white disabled:opacity-30"
                      title="Porta in primo piano"
                    >
                      <ArrowUp className="w-3 h-3" />
                    </button>
                    <button
                      type="button"
                      aria-label={`Porta sotto ${z.name}`}
                      disabled={idx === layersTopDown.length - 1 || isZoneLockedByOwner(z) || isZoneLockedByOwner(layersTopDown[idx + 1])}
                      onClick={(e) => {
                        e.stopPropagation();
                        moveZoneLayer(z.id, 1);
                      }}
                      className="rounded p-1.5 text-slate-400 hover:bg-slate-800 hover:text-white disabled:opacity-30"
                      title="Porta sullo sfondo"
                    >
                      <ArrowDown className="w-3 h-3" />
                    </button>
                  </div>
                </div>
              ))}
            </div>
          </div>

          <div className="flex items-center justify-between">
            <h3 className="text-sm font-semibold text-white flex items-center gap-2">
              <Layers className="w-4 h-4 text-indigo-400" />
              Ispettore Zona
            </h3>
            {selectedZone && zones.length > 1 && !selectedZoneLocked && (
              <button
                type="button"
                aria-label="Elimina zona selezionata"
                onClick={() => {
                  const next = zones.filter((z) => z.id !== selectedZone.id);
                  commitZones(next);
                  setSelectedZoneId(next[0]?.id || '');
                }}
                className="text-rose-400 hover:text-rose-300"
              >
                <Trash2 className="w-4 h-4" />
              </button>
            )}
          </div>

          {selectedZone ? (
            <div className="space-y-3 text-xs">
              {selectedZoneLocked && (
                <div className="rounded-lg border border-amber-500/40 bg-amber-500/10 px-3 py-2 text-[11px] font-medium text-amber-300 flex items-center gap-1.5">
                  <Lock className="w-3.5 h-3.5 shrink-0" />
                  <span>Zona di proprietà di un altro ruolo (sola lettura)</span>
                </div>
              )}
              <div>
                <label className="block text-slate-400 mb-1">Nome Zona</label>
                <input
                  type="text"
                  aria-label="Nome Zona"
                  readOnly={selectedZoneLocked}
                  value={selectedZone.name}
                  onChange={(e) => updateSelected({ name: e.target.value })}
                  className="w-full rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-white"
                />
              </div>

              <div className="grid grid-cols-2 gap-2">
                <div>
                  <label className="block text-slate-400 mb-1">X (%)</label>
                  <input
                    type="number"
                    min={0}
                    max={100}
                    value={Math.round(selectedZone.x * 100)}
                    onChange={(e) => updateSelected({ x: Number(e.target.value) / 100 })}
                    className="w-full rounded-lg border border-slate-700 bg-slate-950 px-2 py-1 text-white"
                  />
                </div>
                <div>
                  <label className="block text-slate-400 mb-1">Y (%)</label>
                  <input
                    type="number"
                    min={0}
                    max={100}
                    value={Math.round(selectedZone.y * 100)}
                    onChange={(e) => updateSelected({ y: Number(e.target.value) / 100 })}
                    className="w-full rounded-lg border border-slate-700 bg-slate-950 px-2 py-1 text-white"
                  />
                </div>
                <div>
                  <label className="block text-slate-400 mb-1">Larghezza (%)</label>
                  <input
                    type="number"
                    min={5}
                    max={100}
                    value={Math.round(selectedZone.w * 100)}
                    onChange={(e) => updateSelected({ w: Number(e.target.value) / 100 })}
                    className="w-full rounded-lg border border-slate-700 bg-slate-950 px-2 py-1 text-white"
                  />
                </div>
                <div>
                  <label className="block text-slate-400 mb-1">Altezza (%)</label>
                  <input
                    type="number"
                    min={5}
                    max={100}
                    value={Math.round(selectedZone.h * 100)}
                    onChange={(e) => updateSelected({ h: Number(e.target.value) / 100 })}
                    className="w-full rounded-lg border border-slate-700 bg-slate-950 px-2 py-1 text-white"
                  />
                </div>
              </div>

              <div>
                <label className="block text-slate-400 mb-1">Livello Z-Index</label>
                <input
                  type="number"
                  value={selectedZone.z_index}
                  onChange={(e) => updateSelected({ z_index: Number(e.target.value) })}
                  className="w-full rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-white"
                />
              </div>

              {/* Layer Transparency, Fit & Background */}
              <div className="rounded-lg border border-slate-800 bg-slate-950/80 p-3 space-y-2.5">
                <div className="font-semibold text-slate-200">
                  Sovrapposizione, Trasparenza & Adattamento
                </div>
                <div className="grid grid-cols-2 gap-2">
                  <div>
                    <label className="block text-slate-400 mb-1">Adattamento Media (Fit)</label>
                    <select
                      aria-label="Adattamento Media Zona"
                      value={selectedZone.fit || 'cover'}
                      onChange={(e) =>
                        updateSelected({ fit: e.target.value as ZoneSpec['fit'] })
                      }
                      className="w-full rounded-lg border border-slate-700 bg-slate-950 px-2 py-1 text-white"
                    >
                      <option value="cover">Cover (Riempi e taglia sbordi)</option>
                      <option value="contain">Contain (Mantieni proporzioni con bande)</option>
                      <option value="fill">Fill (Stira al 100%)</option>
                    </select>
                  </div>
                  <div>
                    <label className="block text-slate-400 mb-1">Sfondo Zona</label>
                    <select
                      aria-label="Sfondo Zona"
                      value={
                        !selectedZone.background || selectedZone.background === 'transparent'
                          ? 'transparent'
                          : 'solid'
                      }
                      onChange={(e) =>
                        updateSelected({
                          background: e.target.value === 'transparent' ? 'transparent' : '#000000',
                        })
                      }
                      className="w-full rounded-lg border border-slate-700 bg-slate-950 px-2 py-1 text-white"
                    >
                      <option value="transparent">Trasparente</option>
                      <option value="solid">Colore Solido</option>
                    </select>
                  </div>
                </div>

                {selectedZone.background && selectedZone.background !== 'transparent' && (
                  <div className="flex items-center justify-between gap-2">
                    <span className="text-slate-400">Colore Sfondo</span>
                    <input
                      type="color"
                      value={selectedZone.background}
                      onChange={(e) => updateSelected({ background: e.target.value })}
                      className="h-7 w-12 rounded border border-slate-700 bg-slate-950"
                    />
                  </div>
                )}

                <div>
                  <div className="flex justify-between text-slate-400 mb-1">
                    <span>Opacità Livello</span>
                    <span className="font-mono text-white">
                      {Math.round((selectedZone.opacity ?? 1) * 100)}%
                    </span>
                  </div>
                  <input
                    type="range"
                    aria-label="Opacità Livello Zona"
                    min={0.1}
                    max={1}
                    step={0.05}
                    value={selectedZone.opacity ?? 1}
                    onChange={(e) => updateSelected({ opacity: Number(e.target.value) })}
                    className="w-full"
                  />
                </div>

                <div className="grid grid-cols-3 gap-2 pt-1 border-t border-slate-800/70">
                  <div>
                    <label className="block text-slate-400 mb-1">Rotazione (°)</label>
                    <input
                      type="number"
                      aria-label="Rotazione Zona"
                      min={-180}
                      max={180}
                      step={1}
                      value={selectedZone.rotation ?? 0}
                      onChange={(e) => updateSelected({ rotation: Number(e.target.value) })}
                      className="w-full rounded-lg border border-slate-700 bg-slate-950 px-2 py-1 text-white"
                    />
                  </div>
                  <div>
                    <label className="block text-slate-400 mb-1">Bordo (px)</label>
                    <input
                      type="number"
                      aria-label="Spessore Bordo Zona"
                      min={0}
                      max={24}
                      value={selectedZone.border_width ?? 0}
                      onChange={(e) => updateSelected({ border_width: Number(e.target.value) })}
                      className="w-full rounded-lg border border-slate-700 bg-slate-950 px-2 py-1 text-white"
                    />
                  </div>
                  <div>
                    <label className="block text-slate-400 mb-1">Raggio (px)</label>
                    <input
                      type="number"
                      aria-label="Raggio Bordo Zona"
                      min={0}
                      max={64}
                      value={selectedZone.border_radius ?? 0}
                      onChange={(e) => updateSelected({ border_radius: Number(e.target.value) })}
                      className="w-full rounded-lg border border-slate-700 bg-slate-950 px-2 py-1 text-white"
                    />
                  </div>
                </div>
                {(selectedZone.border_width ?? 0) > 0 && (
                  <div className="flex items-center justify-between gap-2">
                    <span className="text-slate-400">Colore Bordo</span>
                    <input
                      type="color"
                      aria-label="Colore Bordo Zona"
                      value={selectedZone.border_color || '#ffffff'}
                      onChange={(e) => updateSelected({ border_color: e.target.value })}
                      className="h-7 w-12 rounded border border-slate-700 bg-slate-950"
                    />
                  </div>
                )}
              </div>

              <div className="rounded-lg border border-slate-800 bg-slate-950/80 p-3 space-y-2">
                <div className="flex items-center justify-between">
                  <span className="font-semibold text-slate-200">Audio Zona</span>
                  <button
                    type="button"
                    onClick={() => updateSelected({ audio_enabled: !selectedZone.audio_enabled })}
                    className={`inline-flex items-center gap-1 rounded px-2 py-1 text-xs font-semibold ${
                      selectedZone.audio_enabled
                        ? 'bg-emerald-500/20 text-emerald-300'
                        : 'bg-slate-800 text-slate-400'
                    }`}
                  >
                    {selectedZone.audio_enabled ? (
                      <Volume2 className="w-3.5 h-3.5" />
                    ) : (
                      <VolumeX className="w-3.5 h-3.5" />
                    )}
                    {selectedZone.audio_enabled ? 'ON' : 'OFF'}
                  </button>
                </div>
                <input
                  type="range"
                  min={0}
                  max={100}
                  disabled={!selectedZone.audio_enabled}
                  value={selectedZone.volume}
                  onChange={(e) => updateSelected({ volume: Number(e.target.value) })}
                  className="w-full"
                />
                <div className="text-right text-[11px] text-slate-400">Volume: {selectedZone.volume}%</div>
              </div>

              <label className="flex items-center gap-2 text-slate-200 cursor-pointer">
                <input
                  type="checkbox"
                  checked={selectedZone.interactive}
                  onChange={(e) => updateSelected({ interactive: e.target.checked })}
                />
                Zona Interattiva (Touch / Click Abilitato)
              </label>

              <div className="space-y-2.5 rounded-lg border border-slate-800 bg-slate-950/70 p-3">
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <span className="font-semibold text-slate-200">Contenuto Zona</span>
                  <div
                    role="group"
                    aria-label="Modalità contenuto zona"
                    className="inline-flex rounded-lg border border-slate-700 bg-slate-900 p-0.5 text-[11px]"
                  >
                    <button
                      type="button"
                      onClick={() => updateSelected({ fixed_item: undefined })}
                      className={`rounded-md px-2 py-0.5 font-semibold ${
                        !selectedZone.fixed_item
                          ? 'bg-blue-600 text-white'
                          : 'text-slate-400 hover:text-white'
                      }`}
                    >
                      Playlist
                    </button>
                    <button
                      type="button"
                      onClick={() =>
                        updateSelected({
                          playlist_id: '',
                          fixed_item: selectedZone.fixed_item || {
                            id: `fix-${selectedZone.id}`,
                            type: 'clock',
                            duration_ms: 15000,
                            infinite: true,
                            order: 0,
                            clock_config: { ...DEFAULT_CLOCK_CONFIG },
                          },
                        })
                      }
                      className={`rounded-md px-2 py-0.5 font-semibold ${
                        selectedZone.fixed_item
                          ? 'bg-amber-500/25 text-amber-200 border border-amber-500/40'
                          : 'text-slate-400 hover:text-white'
                      }`}
                    >
                      Contenuto Fisso
                    </button>
                  </div>
                </div>

                {!selectedZone.fixed_item ? (
                  <div>
                    <label className="block text-slate-400 mb-1">Playlist Assegnata</label>
                    <select
                      aria-label="Playlist Assegnata Zona"
                      value={selectedZone.playlist_id}
                      onChange={(e) =>
                        updateSelected({ playlist_id: e.target.value, fixed_item: undefined })
                      }
                      className="w-full rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-white"
                    >
                      <option value="">-- Seleziona Playlist --</option>
                      {playlists.map((pl) => (
                        <option key={pl.id} value={pl.id}>
                          {pl.name}
                        </option>
                      ))}
                    </select>
                  </div>
                ) : (
                  <div className="space-y-2.5">
                    <div>
                      <label className="block text-slate-400 mb-1">Tipo Contenuto Fisso</label>
                      <select
                        aria-label="Tipo Contenuto Fisso Zona"
                        value={selectedZone.fixed_item.type}
                        onChange={(e) => {
                          const nextType = e.target.value as PlaylistItemSpec['type'];
                          updateSelected({
                            playlist_id: '',
                            fixed_item: {
                              id: selectedZone.fixed_item?.id || `fix-${selectedZone.id}`,
                              type: nextType,
                              duration_ms: 15000,
                              infinite: true,
                              order: 0,
                              ...(nextType === 'clock'
                                ? {
                                    clock_config:
                                      selectedZone.fixed_item?.clock_config || {
                                        ...DEFAULT_CLOCK_CONFIG,
                                      },
                                  }
                                : {}),
                            },
                          });
                        }}
                        className="w-full rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-white"
                      >
                        <option value="clock">Orologio Analogico / Digitale</option>
                        <option value="image">Immagine</option>
                        <option value="video">Video</option>
                        <option value="pdf">PDF</option>
                        <option value="web">Pagina Web (URL)</option>
                        <option value="databound">Widget Dati Collegati</option>
                      </select>
                    </div>

                    {(selectedZone.fixed_item.type === 'image' ||
                      selectedZone.fixed_item.type === 'video' ||
                      selectedZone.fixed_item.type === 'pdf') && (
                      <select
                        aria-label="Media Fisso Zona"
                        value={selectedZone.fixed_item.media_id || ''}
                        onChange={(e) =>
                          updateSelected({
                            fixed_item: {
                              ...selectedZone.fixed_item!,
                              media_id: e.target.value,
                            },
                          })
                        }
                        className="w-full rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-white"
                      >
                        <option value="">-- Seleziona Media --</option>
                        {media.map((m) => (
                          <option key={m.id} value={m.id}>
                            {m.filename}
                          </option>
                        ))}
                      </select>
                    )}

                    {selectedZone.fixed_item.type === 'web' && (
                      <input
                        type="url"
                        aria-label="URL Contenuto Fisso Zona"
                        value={selectedZone.fixed_item.url || ''}
                        onChange={(e) =>
                          updateSelected({
                            fixed_item: { ...selectedZone.fixed_item!, url: e.target.value },
                          })
                        }
                        placeholder="https://..."
                        className="w-full rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-white"
                      />
                    )}

                    {selectedZone.fixed_item.type === 'databound' && (
                      <div className="grid grid-cols-2 gap-2">
                        <select
                          aria-label="Fonte Dati Zona Fissa"
                          value={selectedZone.fixed_item.data_source_id || ''}
                          onChange={(e) =>
                            updateSelected({
                              fixed_item: {
                                ...selectedZone.fixed_item!,
                                data_source_id: e.target.value,
                              },
                            })
                          }
                          className="rounded-lg border border-slate-700 bg-slate-950 px-2 py-1.5 text-white"
                        >
                          <option value="">-- Fonte --</option>
                          {dataSources.map((s) => (
                            <option key={s.id} value={s.id}>
                              {s.name}
                            </option>
                          ))}
                        </select>
                        <select
                          aria-label="Layout Dati Zona Fissa"
                          value={selectedZone.fixed_item.widget_layout || 'table'}
                          onChange={(e) =>
                            updateSelected({
                              fixed_item: {
                                ...selectedZone.fixed_item!,
                                widget_layout: e.target.value as WidgetLayout,
                              },
                            })
                          }
                          className="rounded-lg border border-slate-700 bg-slate-950 px-2 py-1.5 text-white"
                        >
                          <option value="table">Tabella</option>
                          <option value="menu">Menù</option>
                          <option value="cards">Card</option>
                          <option value="ticker">Ticker</option>
                        </select>
                      </div>
                    )}

                    {selectedZone.fixed_item.type === 'clock' && (
                      <div className="space-y-2">
                        <ClockConfigEditor
                          value={selectedZone.fixed_item.clock_config}
                          onChange={(nextCfg: ClockConfigSpec) =>
                            updateSelected({
                              fixed_item: {
                                ...selectedZone.fixed_item!,
                                clock_config: nextCfg,
                              },
                            })
                          }
                        />
                        <div className="rounded-lg border border-slate-800 overflow-hidden h-28">
                          <ClockWidgetPreview
                            config={selectedZone.fixed_item.clock_config}
                            compact
                          />
                        </div>
                      </div>
                    )}

                    <div className="flex items-center justify-between gap-2 pt-1">
                      <span className="text-[10px] text-slate-400">
                        Rapido per widget singoli. Vuoi più slot o rotazioni?
                      </span>
                      <button
                        type="button"
                        onClick={() => void convertFixedZoneToPlaylist(selectedZone)}
                        className="inline-flex items-center gap-1 rounded-md border border-blue-500/40 bg-blue-500/15 hover:bg-blue-500/25 px-2 py-1 text-[11px] font-semibold text-blue-200 shrink-0"
                      >
                        <Clock className="w-3 h-3" />
                        Converti in Playlist
                      </button>
                    </div>
                  </div>
                )}
              </div>

              {/* Governance & Interactivity Controls */}
              <div className="pt-2 border-t border-slate-800 space-y-2.5">
                <div>
                  <label className="block text-slate-400 mb-1">Ruolo Proprietario Zona</label>
                  <select
                    value={selectedZone.owner_role_id || ''}
                    onChange={(e) => updateSelected({ owner_role_id: e.target.value })}
                    className="w-full rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-white"
                  >
                    <option value="">Tutti gli Editor/Admin</option>
                    {roles.map((r) => (
                      <option key={r.id} value={r.id}>
                        {r.name}
                      </option>
                    ))}
                  </select>
                </div>

                <div className="grid grid-cols-2 gap-2">
                  <div>
                    <label className="block text-slate-400 mb-1">Policy Approvazione</label>
                    <select
                      aria-label="Policy Approvazione Zona"
                      value={selectedZone.approval_policy || 'none'}
                      onChange={(e) =>
                        updateSelected({
                          approval_policy: e.target.value as ZoneSpec['approval_policy'],
                        })
                      }
                      className="w-full rounded-lg border border-slate-700 bg-slate-950 px-2 py-1.5 text-white"
                    >
                      <option value="none">Nessuna</option>
                      <option value="single">Singola (1)</option>
                      <option value="quorum">Quorum (2+)</option>
                      <option value="unanimous">Unanime</option>
                    </select>
                  </div>
                  <div>
                    <label className="block text-slate-400 mb-1">Timeout Inattività (s)</label>
                    <input
                      type="number"
                      min={0}
                      value={selectedZone.inactivity_timeout_sec || 0}
                      onChange={(e) =>
                        updateSelected({ inactivity_timeout_sec: Number(e.target.value) })
                      }
                      className="w-full rounded-lg border border-slate-700 bg-slate-950 px-2 py-1.5 text-white"
                    />
                  </div>
                </div>

                {selectedZone.approval_policy === 'quorum' && (
                  <div>
                    <label className="block text-slate-400 mb-1">
                      Quorum Approvazioni Richiesto (2-10)
                    </label>
                    <input
                      aria-label="Quorum Approvazioni Zona"
                      type="number"
                      min={2}
                      max={10}
                      value={selectedZone.approval_quorum || 2}
                      onChange={(e) =>
                        updateSelected({
                          approval_quorum: Math.max(2, Math.min(10, Number(e.target.value) || 2)),
                        })
                      }
                      className="w-full rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-white"
                    />
                  </div>
                )}

                {selectedZone.approval_policy &&
                  selectedZone.approval_policy !== 'none' &&
                  roles.length > 0 && (
                    <div>
                      <label className="block text-slate-400 mb-1">
                        Ruoli Revisori Designati
                      </label>
                      <div className="flex flex-wrap gap-1.5">
                        {roles.map((r) => {
                          const list = selectedZone.approver_role_ids || [];
                          const active = list.includes(r.id);
                          return (
                            <button
                              key={r.id}
                              type="button"
                              aria-label={`Revisore ${r.name}`}
                              aria-pressed={active}
                              onClick={() =>
                                updateSelected({
                                  approver_role_ids: active
                                    ? list.filter((x) => x !== r.id)
                                    : [...list, r.id],
                                })
                              }
                              className={`rounded px-2 py-0.5 text-[10px] font-medium border ${
                                active
                                  ? 'bg-emerald-600/20 text-emerald-300 border-emerald-500/40'
                                  : 'bg-slate-950 text-slate-400 border-slate-800'
                              }`}
                            >
                              {r.name}
                            </button>
                          );
                        })}
                      </div>
                    </div>
                  )}

                <div>
                  <label className="block text-slate-400 mb-1">Template di Ritorno (Inattività)</label>
                  <select
                    aria-label="Template di ritorno inattività"
                    value={selectedZone.return_template_id || ''}
                    onChange={(e) => updateSelected({ return_template_id: e.target.value || undefined })}
                    className="w-full rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-white"
                  >
                    <option value="">Template Base Predefinito</option>
                    {templates.map((t) => (
                      <option key={t.id} value={t.id}>
                        {t.name}
                      </option>
                    ))}
                  </select>
                </div>

                <div>
                  <label className="block text-slate-400 mb-1">Allowlist Deeplink whysignage://</label>
                  <div className="flex flex-wrap gap-1.5">
                    {['playlist.switch', 'template.load', 'zone.audio', 'locale.set', 'events.emit', 'wayfinder.open'].map(
                      (act) => {
                        const list = selectedZone.allowed_actions || [];
                        const active = list.includes(act);
                        return (
                          <button
                            key={act}
                            type="button"
                            onClick={() =>
                              updateSelected({
                                allowed_actions: active
                                  ? list.filter((x) => x !== act)
                                  : [...list, act],
                              })
                            }
                            className={`rounded px-2 py-0.5 text-[10px] font-mono ${
                              active
                                ? 'bg-indigo-600 text-white'
                                : 'bg-slate-950 text-slate-400 border border-slate-800'
                            }`}
                          >
                            {act}
                          </button>
                        );
                      }
                    )}
                  </div>
                </div>
              </div>
            </div>
          ) : (
            <p className="text-xs text-slate-400">Seleziona una zona sul canvas.</p>
          )}


        </div>
      </div>

      {/* Live Browser Player Simulator */}
      {previewOpen && (
        <LiveTemplatePreviewModal
          name={name}
          canvasDim={canvasDim}
          zones={zones}
          playlists={playlists}
          media={media}
          dataSources={dataSources}
          onClose={() => setPreviewOpen(false)}
        />
      )}

      {/* Targeted Screen & Group Publish Modal */}
      {publishModalOpen && (
        <ModalDialog
          ariaLabel="Assegna e Pubblica su Schermi"
          onClose={() => setPublishModalOpen(false)}
          closeOnBackdrop
        >
          <div className="w-full max-w-lg rounded-2xl border border-slate-700 bg-[var(--ws-panel)] p-5 space-y-4 shadow-2xl">
            <div className="flex items-center justify-between gap-2">
              <div className="flex items-center gap-2">
                <Monitor className="w-5 h-5 text-emerald-400" />
                <div>
                  <h3 className="text-sm font-bold text-white">Assegna & Pubblica su Schermi</h3>
                  <p className="text-[11px] text-slate-400">
                    Template: {name} ({zones.length} zone)
                  </p>
                </div>
              </div>
              <button
                type="button"
                aria-label="Chiudi finestra pubblicazione"
                onClick={() => setPublishModalOpen(false)}
                className="rounded-lg p-1.5 text-slate-400 hover:bg-slate-800 hover:text-white"
              >
                <X className="w-4 h-4" />
              </button>
            </div>

            {groups.length > 0 && (
              <div className="space-y-1.5 text-xs">
                <div className="font-semibold text-slate-300">Gruppi di Schermi</div>
                <div className="flex flex-wrap gap-1.5">
                  {groups.map((g) => {
                    const active = targetGroupIds.includes(g.id);
                    return (
                      <button
                        key={g.id}
                        type="button"
                        onClick={() =>
                          setTargetGroupIds((prev) =>
                            active ? prev.filter((id) => id !== g.id) : [...prev, g.id]
                          )
                        }
                        className={`inline-flex items-center gap-1 rounded-lg border px-2.5 py-1 font-medium ${
                          active
                            ? 'bg-emerald-600/20 border-emerald-500 text-emerald-300'
                            : 'bg-[var(--ws-recessed)] border-slate-700 text-slate-300'
                        }`}
                      >
                        {active && <Check className="w-3 h-3" />}
                        {g.name}
                      </button>
                    );
                  })}
                </div>
              </div>
            )}

            <div className="space-y-2 text-xs">
              <div className="flex items-center justify-between">
                <span className="font-semibold text-slate-300">
                  Singoli Display Approvati ({approvedDevices.length})
                </span>
                <button
                  type="button"
                  onClick={() =>
                    setTargetDeviceIds(
                      targetDeviceIds.length === approvedDevices.length
                        ? []
                        : approvedDevices.map((d) => d.id)
                    )
                  }
                  className="text-[11px] text-blue-400 hover:underline"
                >
                  {targetDeviceIds.length === approvedDevices.length
                    ? 'Deseleziona tutti'
                    : 'Seleziona tutti'}
                </button>
              </div>
              {approvedDevices.length === 0 ? (
                <p className="text-slate-400">Nessuno schermo approvato disponibile.</p>
              ) : (
                <div className="max-h-52 overflow-y-auto space-y-1.5">
                  {approvedDevices.map((d) => {
                    const locked = Boolean(d.assignment_locked);
                    const checked = !locked && targetDeviceIds.includes(d.id);
                    const city = extractCityFromLocation(d.location_label, d.lat, d.lng);
                    return (
                      <button
                        key={d.id}
                        type="button"
                        disabled={locked}
                        aria-label={`Seleziona schermo ${d.name}`}
                        onClick={() =>
                          setTargetDeviceIds((prev) =>
                            checked ? prev.filter((id) => id !== d.id) : [...prev, d.id]
                          )
                        }
                        className={`w-full flex items-center justify-between rounded-xl border p-2.5 text-left ${
                          locked
                            ? 'border-amber-500/30 bg-amber-500/5 opacity-60 cursor-not-allowed'
                            : checked
                            ? 'border-emerald-500/50 bg-emerald-500/10'
                            : 'border-slate-800 bg-[var(--ws-recessed)]'
                        }`}
                      >
                        <div className="min-w-0">
                          <div className="font-semibold text-white truncate flex items-center gap-1.5">
                            <span>{d.name}</span>
                            {locked && <Lock className="w-3 h-3 text-amber-400" />}
                          </div>
                          <div className="text-[10px] text-slate-400 font-mono">
                            {d.resolution || '—'} • {d.status} • {city}
                          </div>
                        </div>
                        {checked && <CheckCircle2 className="w-4 h-4 text-emerald-400 shrink-0" />}
                      </button>
                    );
                  })}
                </div>
              )}
            </div>

            <div className="space-y-1 text-xs">
              <label className="block text-slate-300 font-medium">
                Target Tag Expression (opzionale, es. location:milano AND floor:1)
                <input
                  aria-label="Target Tag Expression Publish"
                  type="text"
                  value={publishTagExpr}
                  onChange={(e) => setPublishTagExpr(e.target.value)}
                  placeholder="location:milano AND floor:1"
                  className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-white font-mono"
                />
              </label>
            </div>

            <div className="flex justify-end gap-2 pt-2 border-t border-slate-800 text-xs">
              <button
                type="button"
                onClick={() => setPublishModalOpen(false)}
                className="rounded-lg border border-slate-700 px-3 py-1.5 font-semibold text-slate-300"
              >
                Annulla
              </button>
              <button
                type="button"
                disabled={publishing || (targetSummary.unlocked.length === 0 && !publishTagExpr.trim())}
                onClick={() => setPublishConfirmOpen(true)}
                className="inline-flex items-center gap-1.5 rounded-lg bg-emerald-600 hover:bg-emerald-500 disabled:opacity-40 px-4 py-1.5 font-semibold text-white"
              >
                <Send className="w-3.5 h-3.5" />
                Pubblica su {targetSummary.unlocked.length} Schermi
              </button>
            </div>
          </div>
        </ModalDialog>
      )}

      <AssignmentConfirmModal
        open={publishConfirmOpen}
        title="Conferma Assegnazione & Pubblicazione Template"
        targetSummary={`Template: ${name} (${zones.length} zone)`}
        devices={targetSummary.unlocked}
        lockedDevices={targetSummary.locked}
        targetTagExpr={publishTagExpr}
        confirming={publishing}
        confirmLabel="Conferma & Pubblica"
        onConfirm={() => void handleConfirmPublish()}
        onCancel={() => setPublishConfirmOpen(false)}
      />
    </div>
  );
};
