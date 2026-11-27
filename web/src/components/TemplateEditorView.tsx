import React, { useEffect, useRef, useState } from 'react';
import {
  ArrowDown,
  ArrowUp,
  Copy,
  Eye,
  Layers,
  Plus,
  Redo2,
  Save,
  Send,
  Trash2,
  Undo2,
  Volume2,
  VolumeX,
} from 'lucide-react';
import { Group, Layer, Rect, Stage, Text, Transformer } from 'react-konva';
import type Konva from 'konva';
import { api } from '../api';
import type { Device, Playlist, Role, Template, ZoneSpec } from '../types';

interface TemplateEditorViewProps {
  templates: Template[];
  playlists: Playlist[];
  devices: Device[];
  roles?: Role[];
  onRefresh: () => Promise<void>;
  onNotify: (msg: string) => void;
}

const ZONE_COLORS = ['#4f46e5', '#059669', '#d97706', '#db2777', '#0284c7'];

const ASPECT_PRESETS = [
  { label: '16:9 Landscape (1920x1080)', w: 1920, h: 1080 },
  { label: '9:16 Vertical (1080x1920)', w: 1080, h: 1920 },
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
  roles = [],
  onRefresh,
  onNotify,
}) => {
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

  const trRef = useRef<Konva.Transformer | null>(null);
  const shapeRefs = useRef<Record<string, Konva.Group | null>>({});

  // Stage preview dimensions (responsive 16:9 or 9:16 scale)
  const stageW = canvasDim.width >= canvasDim.height ? 640 : 340;
  const stageH = Math.round((stageW * canvasDim.height) / canvasDim.width);

  useEffect(() => {
    const tr = trRef.current;
    const node = shapeRefs.current[selectedZoneId];
    if (tr && node) {
      tr.nodes([node]);
      tr.getLayer()?.batchDraw();
    } else if (tr) {
      tr.nodes([]);
    }
  }, [selectedZoneId, zones]);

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
  };

  const redo = () => {
    if (future.length === 0) return;
    const next = future[0];
    setHistory((h) => [...h, zones]);
    setFuture((f) => f.slice(1));
    setZones(next);
  };

  const snap = (val: number) => Math.round(val * 20) / 20; // 5% magnetic snap grid

  const selectedZone = zones.find((z) => z.id === selectedZoneId) || null;

  const updateSelected = (patch: Partial<ZoneSpec>) => {
    if (!selectedZone) return;
    commitZones(zones.map((z) => (z.id === selectedZone.id ? { ...z, ...patch } : z)));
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
      x: Math.min(0.85, selectedZone.x + 0.05),
      y: Math.min(0.85, selectedZone.y + 0.05),
      z_index: zones.length + 1,
    };
    commitZones([...zones, clone]);
    setSelectedZoneId(id);
  };

  const handleSave = async () => {
    const payload = {
      name: name.trim() || 'Layout Senza Nome',
      width: canvasDim.width,
      height: canvasDim.height,
      zones,
    };
    const saved = editingId
      ? await api.updateTemplate(editingId, payload)
      : await api.createTemplate(payload);
    setEditingId(saved.id);
    await onRefresh();
    onNotify('Template salvato');
  };

  const handlePublishAll = async () => {
    await handleSave();
    const approvedIds = devices.filter((d) => d.pairing_status === 'approved').map((d) => d.id);
    if (editingId && approvedIds.length > 0) {
      await api.publish({ template_id: editingId, device_ids: approvedIds });
      onNotify(`Pubblicato su ${approvedIds.length} schermi`);
    }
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

  const sortedZones = [...zones].sort((a, b) => a.z_index - b.z_index);
  const layersTopDown = [...sortedZones].reverse();

  const moveZoneLayer = (zoneId: string, deltaVisual: -1 | 1) => {
    // Visual list is top-to-bottom (highest z_index first); deltaVisual=-1 brings closer to front.
    const idx = layersTopDown.findIndex((z) => z.id === zoneId);
    const targetIdx = idx + deltaVisual;
    if (idx < 0 || targetIdx < 0 || targetIdx >= layersTopDown.length) return;
    const reorderedTopDown = [...layersTopDown];
    const [picked] = reorderedTopDown.splice(idx, 1);
    reorderedTopDown.splice(targetIdx, 0, picked);
    const zById = new Map<string, number>();
    reorderedTopDown.forEach((z, i) => {
      zById.set(z.id, reorderedTopDown.length - i);
    });
    commitZones(zones.map((z) => ({ ...z, z_index: zById.get(z.id) ?? z.z_index })));
  };

  return (
    <div className="space-y-6">
      {/* Toolbar */}
      <div className="rounded-xl border border-slate-800 bg-slate-900/70 p-3 sm:p-4 flex flex-wrap items-center justify-between gap-3">
        <div className="flex flex-wrap items-center gap-2">
          <input
            type="text"
            value={name}
            onChange={(e) => setName(e.target.value)}
            className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-1.5 text-sm font-semibold text-white"
          />
          <select
            value={`${canvasDim.width}x${canvasDim.height}`}
            onChange={(e) => {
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
          </select>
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
            onClick={addZone}
            className="inline-flex items-center gap-1 rounded-lg bg-slate-800 hover:bg-slate-700 px-3 py-1.5 text-xs font-semibold text-white"
          >
            <Plus className="w-3.5 h-3.5" />
            Zona
          </button>
          <button
            onClick={duplicateSelected}
            disabled={!selectedZone}
            className="inline-flex items-center gap-1 rounded-lg bg-slate-800 hover:bg-slate-700 disabled:opacity-40 px-2.5 py-1.5 text-xs text-slate-200"
            title="Duplica zona"
          >
            <Copy className="w-3.5 h-3.5" />
          </button>
          <button
            onClick={undo}
            disabled={history.length === 0}
            className="rounded-lg bg-slate-800 hover:bg-slate-700 disabled:opacity-40 p-1.5 text-slate-200"
            title="Annulla"
          >
            <Undo2 className="w-4 h-4" />
          </button>
          <button
            onClick={redo}
            disabled={future.length === 0}
            className="rounded-lg bg-slate-800 hover:bg-slate-700 disabled:opacity-40 p-1.5 text-slate-200"
            title="Ripristina"
          >
            <Redo2 className="w-4 h-4" />
          </button>
          <button
            onClick={() => setPreviewOpen(true)}
            className="inline-flex items-center gap-1 rounded-lg border border-slate-700 px-3 py-1.5 text-xs font-semibold text-slate-200"
          >
            <Eye className="w-3.5 h-3.5" />
            Anteprima
          </button>
          <button
            onClick={handleSave}
            className="inline-flex items-center gap-1 rounded-lg bg-indigo-600 hover:bg-indigo-500 px-3.5 py-1.5 text-xs font-semibold text-white"
          >
            <Save className="w-3.5 h-3.5" />
            Salva
          </button>
          {editingId && (
            <button
              onClick={handlePublishAll}
              className="inline-flex items-center gap-1 rounded-lg bg-emerald-600 hover:bg-emerald-500 px-3.5 py-1.5 text-xs font-semibold text-white"
            >
              <Send className="w-3.5 h-3.5" />
              Pubblica
            </button>
          )}
        </div>
      </div>

      {/* Canvas + Inspector */}
      <div className="grid grid-cols-1 xl:grid-cols-3 gap-6">
        <div className="xl:col-span-2 rounded-xl border border-slate-800 bg-slate-900/70 p-4 flex flex-col items-center justify-center overflow-x-auto">
          <Stage
            width={stageW}
            height={stageH}
            className="border border-slate-700 rounded-lg bg-slate-950 shadow-inner"
          >
            <Layer>
              {sortedZones.map((z, idx) => {
                const color = ZONE_COLORS[idx % ZONE_COLORS.length];
                return (
                  <Group
                    key={z.id}
                    ref={(node) => {
                      shapeRefs.current[z.id] = node;
                    }}
                    x={z.x * stageW}
                    y={z.y * stageH}
                    width={z.w * stageW}
                    height={z.h * stageH}
                    draggable
                    onClick={() => setSelectedZoneId(z.id)}
                    onTap={() => setSelectedZoneId(z.id)}
                    onDragEnd={(e) => {
                      const nx = Math.max(0, Math.min(1 - z.w, snap(e.target.x() / stageW)));
                      const ny = Math.max(0, Math.min(1 - z.h, snap(e.target.y() / stageH)));
                      e.target.position({ x: nx * stageW, y: ny * stageH });
                      commitZones(zones.map((item) => (item.id === z.id ? { ...item, x: nx, y: ny } : item)));
                    }}
                    onTransformEnd={(e) => {
                      const node = e.target;
                      const scaleX = node.scaleX();
                      const scaleY = node.scaleY();
                      node.scaleX(1);
                      node.scaleY(1);
                      const nw = Math.max(0.08, Math.min(1, snap((z.w * stageW * scaleX) / stageW)));
                      const nh = Math.max(0.08, Math.min(1, snap((z.h * stageH * scaleY) / stageH)));
                      const nx = Math.max(0, Math.min(1 - nw, snap(node.x() / stageW)));
                      const ny = Math.max(0, Math.min(1 - nh, snap(node.y() / stageH)));
                      commitZones(
                        zones.map((item) =>
                          item.id === z.id ? { ...item, x: nx, y: ny, w: nw, h: nh } : item
                        )
                      );
                    }}
                  >
                    <Rect
                      width={z.w * stageW}
                      height={z.h * stageH}
                      fill={color + '44'}
                      stroke={selectedZoneId === z.id ? '#ffffff' : color}
                      strokeWidth={selectedZoneId === z.id ? 2 : 1.5}
                    />
                    <Text
                      text={`${z.name}\n${z.audio_enabled ? `🔊 ${z.volume}%` : '🔇 Muto'} • Z:${z.z_index}`}
                      x={8}
                      y={8}
                      fill="#f8fafc"
                      fontSize={12}
                      fontStyle="bold"
                    />
                  </Group>
                );
              })}
              <Transformer ref={trRef} rotateEnabled={false} keepRatio={false} />
            </Layer>
          </Stage>
          <p className="text-[11px] text-slate-400 mt-2">
            Trascina e ridimensiona le zone con snap magnetico al 5%.
          </p>
        </div>

        {/* Zone Inspector & Layers */}
        <div className="rounded-xl border border-slate-800 bg-slate-900/70 p-4 space-y-4">
          {/* Layer Stacking Panel */}
          <div className="rounded-lg border border-slate-800 bg-slate-950/70 p-3 space-y-2">
            <div className="flex items-center justify-between">
              <h3 className="text-xs font-semibold text-white flex items-center gap-1.5">
                <Layers className="w-3.5 h-3.5 text-indigo-400" />
                Livelli & Sovrapposizione (Z-Index)
              </h3>
              <span className="text-[10px] text-slate-400">Dall’alto verso il basso</span>
            </div>
            <div className="space-y-1">
              {layersTopDown.map((z, idx) => (
                <div
                  key={z.id}
                  onClick={() => setSelectedZoneId(z.id)}
                  className={`flex items-center justify-between gap-2 rounded-md px-2 py-1 text-[11px] cursor-pointer ${
                    selectedZoneId === z.id
                      ? 'bg-indigo-600/30 border border-indigo-500/40 text-white'
                      : 'bg-slate-900/70 text-slate-300 hover:bg-slate-800'
                  }`}
                >
                  <span className="truncate">
                    Z:{z.z_index} — {z.name}
                  </span>
                  <div className="flex items-center gap-1 shrink-0">
                    <button
                      type="button"
                      aria-label={`Porta sopra ${z.name}`}
                      disabled={idx === 0}
                      onClick={(e) => {
                        e.stopPropagation();
                        moveZoneLayer(z.id, -1);
                      }}
                      className="rounded p-0.5 text-slate-400 hover:text-white disabled:opacity-30"
                      title="Porta in primo piano"
                    >
                      <ArrowUp className="w-3 h-3" />
                    </button>
                    <button
                      type="button"
                      aria-label={`Porta sotto ${z.name}`}
                      disabled={idx === layersTopDown.length - 1}
                      onClick={(e) => {
                        e.stopPropagation();
                        moveZoneLayer(z.id, 1);
                      }}
                      className="rounded p-0.5 text-slate-400 hover:text-white disabled:opacity-30"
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
            {selectedZone && zones.length > 1 && (
              <button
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
              <div>
                <label className="block text-slate-400 mb-1">Nome Zona</label>
                <input
                  type="text"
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
                <p className="text-[10px] text-slate-500 leading-relaxed">
                  PNG/SVG con canale alfa, video WebM trasparenti e contenuti con Chroma Key
                  (Greenscreen) mostrano automaticamente i livelli sottostanti quando lo sfondo
                  zona è Trasparente.
                </p>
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

              <div>
                <label className="block text-slate-400 mb-1">Playlist Assegnata</label>
                <select
                  value={selectedZone.playlist_id}
                  onChange={(e) => updateSelected({ playlist_id: e.target.value })}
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

              {/* Phase 2 Governance & Interactivity Controls */}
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

                <div>
                  <label className="block text-slate-400 mb-1">Allowlist Deeplink whysignage://</label>
                  <div className="flex flex-wrap gap-1.5">
                    {['playlist.switch', 'template.load', 'zone.audio', 'locale.set', 'events.emit'].map(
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

          {templates.length > 0 && (
            <div className="pt-3 border-t border-slate-800 space-y-1.5">
              <div className="text-xs font-semibold text-slate-300">Template Salvati</div>
              {templates.map((t) => (
                <button
                  key={t.id}
                  onClick={() => loadTemplate(t)}
                  className={`w-full text-left rounded-lg px-2.5 py-1.5 text-xs ${
                    editingId === t.id
                      ? 'bg-indigo-600/30 text-indigo-200 border border-indigo-500/40'
                      : 'bg-slate-950 text-slate-300 hover:bg-slate-800'
                  }`}
                >
                  {t.name} ({t.zones.length} zone)
                </button>
              ))}
            </div>
          )}
        </div>
      </div>

      {/* Live Preview Modal */}
      {previewOpen && (
        <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/80 p-4">
          <div className="w-full max-w-4xl rounded-2xl border border-slate-700 bg-slate-900 p-4 space-y-3">
            <div className="flex items-center justify-between">
              <h3 className="text-sm font-bold text-white">Simulazione Live Player ({name})</h3>
              <button
                onClick={() => setPreviewOpen(false)}
                className="rounded-lg bg-slate-800 px-3 py-1 text-xs text-white"
              >
                Chiudi
              </button>
            </div>
            <div
              className="relative w-full rounded-xl overflow-hidden border border-slate-700"
              style={{
                aspectRatio: `${canvasDim.width} / ${canvasDim.height}`,
                backgroundImage:
                  'linear-gradient(45deg, #1e293b 25%, transparent 25%), linear-gradient(-45deg, #1e293b 25%, transparent 25%), linear-gradient(45deg, transparent 75%, #1e293b 75%), linear-gradient(-45deg, transparent 75%, #1e293b 75%)',
                backgroundSize: '18px 18px',
                backgroundPosition: '0 0, 0 9px, 9px -9px, -9px 0px',
                backgroundColor: '#020617',
              }}
            >
              {sortedZones.map((z, idx) => (
                <div
                  key={z.id}
                  style={{
                    left: `${z.x * 100}%`,
                    top: `${z.y * 100}%`,
                    width: `${z.w * 100}%`,
                    height: `${z.h * 100}%`,
                    zIndex: z.z_index,
                    opacity: z.opacity ?? 1,
                    backgroundColor:
                      z.background && z.background !== 'transparent'
                        ? z.background
                        : ZONE_COLORS[idx % ZONE_COLORS.length] + '55',
                  }}
                  className="absolute border border-white/30 flex flex-col items-center justify-center p-2 text-center"
                >
                  <div className="text-xs font-bold text-white">{z.name}</div>
                  <div className="text-[10px] text-slate-200">
                    Z:{z.z_index} • {z.fit || 'cover'} •{' '}
                    {z.audio_enabled ? `Audio ${z.volume}%` : 'Muto'} •{' '}
                    {z.interactive ? 'Touch' : 'Passivo'}
                  </div>
                </div>
              ))}
            </div>
          </div>
        </div>
      )}
    </div>
  );
};
