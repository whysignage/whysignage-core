import React, { useEffect, useState } from 'react';
import { Compass, Link2, MapPin, MousePointer, Navigation, Plus, Save, Trash2 } from 'lucide-react';
import { QRCodeSVG } from 'qrcode.react';
import { Circle, Layer, Line, Rect, Stage, Text } from 'react-konva';
import { api } from '../api';
import { type LocaleCode, SUPPORTED_LOCALES } from '../i18n';
import { WayfinderBuildingGraph, WayfinderBuildingRecord, WayfinderNode, WayfinderRouteResult } from '../types';

const DEMO_GRAPH: WayfinderBuildingGraph = {
  id: '',
  name: 'Sede Centrale Demo',
  default_locale: 'it',
  floors: [
    { id: 'f0', level: 0, label: 'Piano Terra', width_m: 60, height_m: 40 },
    { id: 'f1', level: 1, label: 'Primo Piano', width_m: 60, height_m: 40 },
  ],
  nodes: [
    { id: 'kiosk', floor_id: 'f0', x: 8, y: 20, kind: 'kiosk', accessible: true, label: 'Totem Reception' },
    { id: 'stairs0', floor_id: 'f0', x: 26, y: 12, kind: 'stairs', accessible: false, label: 'Scale Terra' },
    { id: 'stairs1', floor_id: 'f1', x: 26, y: 12, kind: 'stairs', accessible: false, label: 'Scale 1P' },
    { id: 'elev0', floor_id: 'f0', x: 26, y: 30, kind: 'elevator', accessible: true, label: 'Ascensore Terra' },
    { id: 'elev1', floor_id: 'f1', x: 26, y: 30, kind: 'elevator', accessible: true, label: 'Ascensore 1P' },
    { id: 'room-a', floor_id: 'f1', x: 48, y: 18, kind: 'poi', accessible: true, label: 'Auditorium A' },
  ],
  edges: [
    { id: 'e1', from_node_id: 'kiosk', to_node_id: 'stairs0', distance_m: 20, accessible: true, bidirectional: true, kind: 'walk' },
    { id: 'e2', from_node_id: 'stairs0', to_node_id: 'stairs1', distance_m: 4, accessible: false, bidirectional: true, kind: 'stairs' },
    { id: 'e3', from_node_id: 'stairs1', to_node_id: 'room-a', distance_m: 23, accessible: true, bidirectional: true, kind: 'walk' },
    { id: 'e4', from_node_id: 'kiosk', to_node_id: 'elev0', distance_m: 21, accessible: true, bidirectional: true, kind: 'walk' },
    { id: 'e5', from_node_id: 'elev0', to_node_id: 'elev1', distance_m: 4, accessible: true, bidirectional: true, kind: 'elevator' },
    { id: 'e6', from_node_id: 'elev1', to_node_id: 'room-a', distance_m: 25, accessible: true, bidirectional: true, kind: 'walk' },
  ],
  pois: [
    { id: 'poi-auditorium', node_id: 'room-a', floor_id: 'f1', name: 'Auditorium A', category: 'meeting' },
  ],
};

type EditorTool = 'select' | 'add_node' | 'connect_edge';

const STAGE_W = 680;
const STAGE_H = 380;

export const WayfinderEditorView: React.FC = () => {
  const [buildings, setBuildings] = useState<WayfinderBuildingRecord[]>([]);
  const [selectedId, setSelectedId] = useState<string>('');
  const [draftGraph, setDraftGraph] = useState<WayfinderBuildingGraph | null>(null);
  const [activeFloorId, setActiveFloorId] = useState<string>('f0');
  const [tool, setTool] = useState<EditorTool>('select');
  const [newNodeKind, setNewNodeKind] = useState<WayfinderNode['kind']>('corridor');
  const [newNodeAccessible, setNewNodeAccessible] = useState<boolean>(true);
  const [connectFromId, setConnectFromId] = useState<string | null>(null);
  const [selectedNodeId, setSelectedNodeId] = useState<string | null>(null);

  const [fromNodeId, setFromNodeId] = useState<string>('kiosk');
  const [toPoiId, setToPoiId] = useState<string>('');
  const [accessibleOnly, setAccessibleOnly] = useState<boolean>(false);
  const [simLocale, setSimLocale] = useState<LocaleCode>('it');
  const [route, setRoute] = useState<WayfinderRouteResult | null>(null);
  const [buildingName, setBuildingName] = useState<string>('Campus Edificio A');
  const [statusMsg, setStatusMsg] = useState<string>('');
  const [error, setError] = useState<string>('');

  const load = async () => {
    try {
      const list = await api.listWayfinderBuildings();
      setBuildings(list);
      if (list.length > 0 && !selectedId) {
        const first = list[0];
        setSelectedId(first.id);
        setDraftGraph(first.graph);
        setActiveFloorId(first.graph.floors[0]?.id ?? 'f0');
        setFromNodeId(first.graph.nodes[0]?.id ?? '');
        setToPoiId(first.graph.pois[0]?.id ?? '');
      }
    } catch (e) {
      setError((e as Error).message);
    }
  };

  useEffect(() => {
    void load();
  }, []);

  const current = buildings.find((b) => b.id === selectedId) ?? buildings[0];
  const graph = draftGraph ?? current?.graph ?? null;

  const handleSelectBuilding = (id: string) => {
    setSelectedId(id);
    const match = buildings.find((b) => b.id === id);
    if (match) {
      setDraftGraph(match.graph);
      setActiveFloorId(match.graph.floors[0]?.id ?? 'f0');
      setFromNodeId(match.graph.nodes[0]?.id ?? '');
      setToPoiId(match.graph.pois[0]?.id ?? '');
      setSelectedNodeId(null);
      setRoute(null);
    }
  };

  const handleCreateDemo = async (e: React.FormEvent) => {
    e.preventDefault();
    setError('');
    try {
      const created = await api.saveWayfinderBuilding({ ...DEMO_GRAPH, id: '', name: buildingName.trim() || DEMO_GRAPH.name });
      await load();
      setSelectedId(created.id);
      setDraftGraph(created.graph);
      setActiveFloorId(created.graph.floors[0]?.id ?? 'f0');
      setFromNodeId(created.graph.nodes[0]?.id ?? '');
      setToPoiId(created.graph.pois[0]?.id ?? '');
    } catch (err) {
      setError((err as Error).message);
    }
  };

  const handleSaveGraph = async () => {
    if (!current || !graph) return;
    setError('');
    try {
      const updated = await api.updateWayfinderBuilding(current.id, graph);
      setDraftGraph(updated.graph);
      setStatusMsg('Grafo Wayfinder salvato sul server.');
      await load();
    } catch (err) {
      setError((err as Error).message);
    }
  };

  const handleSimulateRoute = async () => {
    if (!current || !fromNodeId || !toPoiId) return;
    setError('');
    try {
      const res = await api.computeWayfinderRoute(current.id, {
        from_node_id: fromNodeId,
        to_poi_id: toPoiId,
        accessible_only: accessibleOnly,
        locale: simLocale,
      });
      setRoute(res);
    } catch (err) {
      setError((err as Error).message);
    }
  };

  const handleDelete = async (id: string) => {
    await api.deleteWayfinderBuilding(id);
    setSelectedId('');
    setDraftGraph(null);
    setRoute(null);
    await load();
  };

  const activeFloor = graph?.floors.find((f) => f.id === activeFloorId) ?? graph?.floors[0];
  const floorSvgBg = activeFloor?.svg_data || '';
  const scaleX = activeFloor ? STAGE_W / activeFloor.width_m : 10;
  const scaleY = activeFloor ? STAGE_H / activeFloor.height_m : 10;
  const floorNodes = (graph?.nodes ?? []).filter((n) => n.floor_id === activeFloor?.id);
  const nodeById = new Map((graph?.nodes ?? []).map((n) => [n.id, n]));
  const selectedNode = selectedNodeId ? nodeById.get(selectedNodeId) ?? null : null;
  const routeNodeSet = new Set(route?.node_ids ?? []);

  const handleAddFloor = () => {
    if (!graph) return;
    const maxLevel = graph.floors.reduce((m, f) => Math.max(m, f.level), 0);
    const nextLevel = maxLevel + 1;
    const nextId = `f${nextLevel}-${Date.now().toString(36).slice(-3)}`;
    const nextFloor = {
      id: nextId,
      level: nextLevel,
      label: `Piano ${nextLevel}`,
      width_m: activeFloor?.width_m ?? 60,
      height_m: activeFloor?.height_m ?? 40,
    };
    setDraftGraph({ ...graph, floors: [...graph.floors, nextFloor] });
    setActiveFloorId(nextId);
    setSelectedNodeId(null);
    setStatusMsg(`Piano "${nextFloor.label}" aggiunto.`);
  };

  const handleDeleteActiveFloor = () => {
    if (!graph || !activeFloor || graph.floors.length <= 1) return;
    const removedNodeIds = new Set(graph.nodes.filter((n) => n.floor_id === activeFloor.id).map((n) => n.id));
    const nextFloors = graph.floors.filter((f) => f.id !== activeFloor.id);
    setDraftGraph({
      ...graph,
      floors: nextFloors,
      nodes: graph.nodes.filter((n) => n.floor_id !== activeFloor.id),
      edges: graph.edges.filter((e) => !removedNodeIds.has(e.from_node_id) && !removedNodeIds.has(e.to_node_id)),
      pois: graph.pois.filter((p) => p.floor_id !== activeFloor.id && !removedNodeIds.has(p.node_id)),
    });
    setActiveFloorId(nextFloors[0].id);
    setSelectedNodeId(null);
    setStatusMsg(`Piano "${activeFloor.label}" rimosso.`);
  };

  const handleStageClick = (ev: { target: { getStage: () => { getPointerPosition: () => { x: number; y: number } | null } | null } }) => {
    if (tool !== 'add_node' || !graph || !activeFloor) return;
    const pos = ev.target.getStage()?.getPointerPosition();
    if (!pos) return;
    const id = `n-${Date.now().toString(36).slice(-4)}`;
    const xM = Math.round((pos.x / scaleX) * 10) / 10;
    const yM = Math.round((pos.y / scaleY) * 10) / 10;
    const nextNode: WayfinderNode = {
      id,
      floor_id: activeFloor.id,
      x: xM,
      y: yM,
      kind: newNodeKind,
      accessible: newNodeAccessible,
      label: `${newNodeKind.toUpperCase()} ${id}`,
    };
    const nextPois =
      newNodeKind === 'poi'
        ? [...graph.pois, { id: `poi-${id}`, node_id: id, floor_id: activeFloor.id, name: nextNode.label || id, category: 'custom' }]
        : graph.pois;
    setDraftGraph({ ...graph, nodes: [...graph.nodes, nextNode], pois: nextPois });
    setSelectedNodeId(id);
    setStatusMsg(`Nodo ${id} aggiunto su ${activeFloor.label}. Ricorda di salvare.`);
  };

  const handleNodeClick = (node: WayfinderNode) => {
    if (tool === 'select') {
      setSelectedNodeId(node.id);
      return;
    }
    if (tool !== 'connect_edge' || !graph) return;
    if (!connectFromId) {
      setConnectFromId(node.id);
      setStatusMsg(`Seleziona nodo destinazione da collegare a ${node.label || node.id}...`);
      return;
    }
    if (connectFromId === node.id) {
      setConnectFromId(null);
      return;
    }
    const fromN = nodeById.get(connectFromId);
    if (!fromN) {
      setConnectFromId(null);
      return;
    }
    const dist = Math.max(1, Math.round(Math.hypot(fromN.x - node.x, fromN.y - node.y) * 10) / 10);
    const kind = fromN.floor_id !== node.floor_id ? (node.kind === 'elevator' ? 'elevator' : 'stairs') : 'walk';
    const edge = {
      id: `e-${Date.now().toString(36).slice(-4)}`,
      from_node_id: fromN.id,
      to_node_id: node.id,
      distance_m: dist,
      accessible: fromN.accessible && node.accessible && kind !== 'stairs',
      bidirectional: true,
      kind,
    };
    setDraftGraph({ ...graph, edges: [...graph.edges, edge] });
    setConnectFromId(null);
    setStatusMsg(`Arco ${fromN.id} <-> ${node.id} (${dist}m) aggiunto.`);
  };

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-4">
        <div>
          <h2 className="text-xl font-bold text-white flex items-center gap-2">
            <Compass className="w-5 h-5 text-sky-400" />
            Wayfinder Multi-Piano &amp; Editor Grafo Konva.js
          </h2>
          <p className="text-sm text-slate-400">
            Modella planimetrie SVG, trascina nodi/POI e collega archi multi-piano con calcolo percorso A* e QR Mobile PWA.
          </p>
        </div>

        <form onSubmit={handleCreateDemo} className="flex items-center gap-2">
          <input
            value={buildingName}
            onChange={(e) => setBuildingName(e.target.value)}
            placeholder="Nome edificio..."
            className="bg-slate-900 border border-slate-700 rounded-lg px-3 py-2 text-sm text-slate-100"
          />
          <button
            type="submit"
            className="flex items-center gap-1.5 bg-sky-600 hover:bg-sky-500 text-white px-3 py-2 rounded-lg text-sm font-medium"
          >
            <Plus className="w-4 h-4" /> Crea Edificio Multi-Piano
          </button>
        </form>
      </div>

      {error && <div className="p-3 rounded-lg bg-rose-500/15 border border-rose-500/40 text-rose-200 text-sm">{error}</div>}
      {statusMsg && <div className="p-2.5 rounded-lg bg-slate-800 border border-slate-700 text-sky-200 text-xs">{statusMsg}</div>}

      {buildings.length === 0 ? (
        <div className="rounded-xl border border-slate-800 bg-slate-900/60 p-8 text-center text-slate-400">
          Nessun edificio Wayfinder configurato. Clicca su "Crea Edificio Multi-Piano" per iniziare.
        </div>
      ) : (
        <div className="grid grid-cols-1 lg:grid-cols-3 gap-6">
          <div className="lg:col-span-2 rounded-xl border border-slate-800 bg-slate-900/70 p-4 space-y-4">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <div className="flex items-center gap-2">
                <select
                  value={current?.id ?? ''}
                  onChange={(e) => handleSelectBuilding(e.target.value)}
                  className="bg-slate-950 border border-slate-700 rounded-lg px-3 py-1.5 text-sm text-white"
                >
                  {buildings.map((b) => (
                    <option key={b.id} value={b.id}>
                      {b.name} ({b.graph.floors.length} piani)
                    </option>
                  ))}
                </select>
                {current && (
                  <>
                    <button
                      onClick={() => void handleSaveGraph()}
                      className="inline-flex items-center gap-1 px-2.5 py-1.5 rounded-lg bg-emerald-600 hover:bg-emerald-500 text-white text-xs font-semibold"
                    >
                      <Save className="w-3.5 h-3.5" /> Salva Grafo
                    </button>
                    <button
                      onClick={() => void handleDelete(current.id)}
                      className="p-1.5 rounded-lg bg-slate-800 hover:bg-rose-700 hover:text-white text-slate-300"
                      title="Elimina edificio"
                    >
                      <Trash2 className="w-4 h-4" />
                    </button>
                  </>
                )}
              </div>

              <div className="flex flex-wrap items-center gap-1.5">
                {(graph?.floors ?? []).map((f) => (
                  <button
                    key={f.id}
                    type="button"
                    onClick={() => {
                      setActiveFloorId(f.id);
                      setSelectedNodeId(null);
                    }}
                    className={`px-3 py-1 rounded-lg text-xs font-medium ${
                      activeFloor?.id === f.id ? 'bg-sky-600 text-white' : 'bg-slate-800 text-slate-300'
                    }`}
                  >
                    {f.label} (L{f.level})
                  </button>
                ))}
                <button
                  type="button"
                  onClick={handleAddFloor}
                  className="px-2.5 py-1 rounded-lg text-xs font-medium bg-slate-800 hover:bg-slate-700 text-sky-300"
                >
                  + Piano
                </button>
                {(graph?.floors.length ?? 0) > 1 && (
                  <button
                    type="button"
                    onClick={handleDeleteActiveFloor}
                    className="px-2 py-1 rounded-lg text-xs font-medium bg-slate-800 hover:bg-rose-700 text-rose-300 hover:text-white"
                  >
                    Elimina Piano
                  </button>
                )}
              </div>
            </div>

            {/* Interactive Konva Drawing Toolbar */}
            <div className="flex flex-wrap items-center gap-2 text-xs bg-slate-950 border border-slate-800 rounded-lg p-2">
              <button
                onClick={() => {
                  setTool('select');
                  setConnectFromId(null);
                }}
                className={`inline-flex items-center gap-1 px-2.5 py-1 rounded ${
                  tool === 'select' ? 'bg-sky-600 text-white' : 'bg-slate-800 text-slate-300'
                }`}
              >
                <MousePointer className="w-3.5 h-3.5" /> Trascina Nodi
              </button>
              <button
                onClick={() => {
                  setTool('add_node');
                  setConnectFromId(null);
                }}
                className={`inline-flex items-center gap-1 px-2.5 py-1 rounded ${
                  tool === 'add_node' ? 'bg-sky-600 text-white' : 'bg-slate-800 text-slate-300'
                }`}
              >
                <Plus className="w-3.5 h-3.5" /> Aggiungi Nodo
              </button>
              <button
                onClick={() => {
                  setTool('connect_edge');
                  setConnectFromId(null);
                }}
                className={`inline-flex items-center gap-1 px-2.5 py-1 rounded ${
                  tool === 'connect_edge' ? 'bg-sky-600 text-white' : 'bg-slate-800 text-slate-300'
                }`}
              >
                <Link2 className="w-3.5 h-3.5" /> Collega Arco
              </button>

              <select
                value={newNodeKind}
                onChange={(e) => setNewNodeKind(e.target.value as WayfinderNode['kind'])}
                className="bg-slate-900 border border-slate-700 rounded px-2 py-1 text-slate-200"
              >
                <option value="corridor">Corridoio</option>
                <option value="poi">POI</option>
                <option value="kiosk">Kiosk</option>
                <option value="elevator">Ascensore</option>
                <option value="stairs">Scale</option>
              </select>

              <label className="flex items-center gap-1 text-slate-300">
                <input
                  type="checkbox"
                  checked={newNodeAccessible}
                  onChange={(e) => setNewNodeAccessible(e.target.checked)}
                />
                PMR
              </label>

              <label className="ml-auto cursor-pointer px-2 py-1 rounded bg-slate-800 hover:bg-slate-700 text-slate-200">
                Carica SVG Planimetria
                <input
                  aria-label="Carica SVG Planimetria"
                  type="file"
                  accept=".svg,image/svg+xml"
                  className="hidden"
                  onChange={(e) => {
                    const f = e.target.files?.[0];
                    if (f && graph && activeFloor) {
                      const reader = new FileReader();
                      reader.onload = () => {
                        const svgDataUrl = String(reader.result ?? '');
                        setDraftGraph({
                          ...graph,
                          floors: graph.floors.map((fl) =>
                            fl.id === activeFloor.id ? { ...fl, svg_data: svgDataUrl } : fl
                          ),
                        });
                        setStatusMsg(`Planimetria SVG caricata su ${activeFloor.label}. Ricorda di salvare.`);
                      };
                      reader.readAsDataURL(f);
                    }
                  }}
                />
              </label>
              {floorSvgBg && graph && activeFloor && (
                <button
                  type="button"
                  onClick={() => {
                    setDraftGraph({
                      ...graph,
                      floors: graph.floors.map((fl) =>
                        fl.id === activeFloor.id ? { ...fl, svg_data: '' } : fl
                      ),
                    });
                    setStatusMsg(`Planimetria rimossa da ${activeFloor.label}.`);
                  }}
                  className="px-2 py-1 rounded bg-slate-800 hover:bg-rose-700 text-rose-300 hover:text-white"
                >
                  Rimuovi SVG
                </button>
              )}
            </div>

            {activeFloor && (
              <div
                className="relative rounded-lg overflow-hidden border border-slate-800 bg-slate-950"
                style={{
                  backgroundImage: floorSvgBg ? `url(${floorSvgBg})` : undefined,
                  backgroundSize: 'contain',
                  backgroundPosition: 'center',
                  backgroundRepeat: 'no-repeat',
                }}
              >
                <Stage width={STAGE_W} height={STAGE_H} onClick={handleStageClick}>
                  <Layer>
                    <Rect x={0} y={0} width={STAGE_W} height={STAGE_H} fill="transparent" />
                    {(graph?.edges ?? [])
                      .filter((edge) => {
                        const u = nodeById.get(edge.from_node_id);
                        const v = nodeById.get(edge.to_node_id);
                        return u?.floor_id === activeFloor.id && v?.floor_id === activeFloor.id;
                      })
                      .map((edge) => {
                        const u = nodeById.get(edge.from_node_id)!;
                        const v = nodeById.get(edge.to_node_id)!;
                        const onRoute = routeNodeSet.has(u.id) && routeNodeSet.has(v.id);
                        return (
                          <Line
                            key={edge.id}
                            points={[u.x * scaleX, u.y * scaleY, v.x * scaleX, v.y * scaleY]}
                            stroke={onRoute ? '#38bdf8' : '#475569'}
                            strokeWidth={onRoute ? 4 : 2}
                            dash={edge.accessible ? undefined : [6, 4]}
                          />
                        );
                      })}

                    {floorNodes.map((n) => {
                      const onRoute = routeNodeSet.has(n.id);
                      const isFrom = connectFromId === n.id;
                      return (
                        <React.Fragment key={n.id}>
                          <Circle
                            x={n.x * scaleX}
                            y={n.y * scaleY}
                            radius={onRoute || isFrom ? 9 : 7}
                            draggable={tool === 'select'}
                            fill={
                              n.kind === 'kiosk'
                                ? '#22c55e'
                                : n.kind === 'elevator'
                                ? '#a855f7'
                                : n.kind === 'stairs'
                                ? '#f59e0b'
                                : '#38bdf8'
                            }
                            stroke={isFrom || selectedNodeId === n.id ? '#ffffff' : undefined}
                            strokeWidth={2}
                            onClick={() => handleNodeClick(n)}
                            onDragEnd={(e) => {
                              if (!graph) return;
                              const nextX = Math.round((e.target.x() / scaleX) * 10) / 10;
                              const nextY = Math.round((e.target.y() / scaleY) * 10) / 10;
                              setDraftGraph({
                                ...graph,
                                nodes: graph.nodes.map((item) =>
                                  item.id === n.id ? { ...item, x: Math.max(0, nextX), y: Math.max(0, nextY) } : item
                                ),
                              });
                            }}
                          />
                          <Text
                            x={n.x * scaleX + 10}
                            y={n.y * scaleY - 6}
                            text={n.label || n.id}
                            fontSize={11}
                            fill="#e2e8f0"
                          />
                        </React.Fragment>
                      );
                    })}
                  </Layer>
                </Stage>
              </div>
            )}

            {selectedNode && graph && (
              <div className="rounded-lg border border-slate-800 bg-slate-950/70 p-3 space-y-2 text-xs">
                <div className="flex flex-wrap items-center gap-2">
                  <span className="font-semibold text-sky-300">Nodo Selezionato: {selectedNode.id}</span>
                  <input
                    aria-label="Etichetta Nodo Selezionato"
                    value={selectedNode.label ?? ''}
                    onChange={(e) => {
                      const nextLabel = e.target.value;
                      setDraftGraph({
                        ...graph,
                        nodes: graph.nodes.map((n) =>
                          n.id === selectedNode.id ? { ...n, label: nextLabel } : n
                        ),
                        pois: graph.pois.map((p) =>
                          p.node_id === selectedNode.id ? { ...p, name: nextLabel || p.name } : p
                        ),
                      });
                    }}
                    placeholder="Nome nodo / POI"
                    className="bg-slate-900 border border-slate-700 rounded px-2 py-1 text-white"
                  />
                  <select
                    aria-label="Tipo Nodo Selezionato"
                    value={selectedNode.kind}
                    onChange={(e) => {
                      const nextKind = e.target.value as WayfinderNode['kind'];
                      const hadPoi = graph.pois.some((p) => p.node_id === selectedNode.id);
                      const nextPois =
                        nextKind === 'poi' && !hadPoi
                          ? [
                              ...graph.pois,
                              {
                                id: `poi-${selectedNode.id}`,
                                node_id: selectedNode.id,
                                floor_id: selectedNode.floor_id,
                                name: selectedNode.label || selectedNode.id,
                                category: 'custom',
                              },
                            ]
                          : graph.pois;
                      setDraftGraph({
                        ...graph,
                        nodes: graph.nodes.map((n) =>
                          n.id === selectedNode.id ? { ...n, kind: nextKind } : n
                        ),
                        pois: nextPois,
                      });
                    }}
                    className="bg-slate-900 border border-slate-700 rounded px-2 py-1 text-white"
                  >
                    <option value="corridor">Corridoio</option>
                    <option value="poi">POI</option>
                    <option value="kiosk">Kiosk</option>
                    <option value="elevator">Ascensore</option>
                    <option value="stairs">Scale</option>
                  </select>
                  <label className="flex items-center gap-1.5 text-slate-300">
                    <input
                      type="checkbox"
                      checked={selectedNode.accessible}
                      onChange={(e) => {
                        const acc = e.target.checked;
                        setDraftGraph({
                          ...graph,
                          nodes: graph.nodes.map((n) =>
                            n.id === selectedNode.id ? { ...n, accessible: acc } : n
                          ),
                        });
                      }}
                      className="accent-sky-500"
                    />
                    PMR
                  </label>
                  <button
                    type="button"
                    onClick={() => {
                      setDraftGraph({
                        ...graph,
                        nodes: graph.nodes.filter((n) => n.id !== selectedNode.id),
                        edges: graph.edges.filter(
                          (ed) => ed.from_node_id !== selectedNode.id && ed.to_node_id !== selectedNode.id
                        ),
                        pois: graph.pois.filter((p) => p.node_id !== selectedNode.id),
                      });
                      setSelectedNodeId(null);
                      setStatusMsg(`Nodo ${selectedNode.id} eliminato.`);
                    }}
                    className="ml-auto px-2.5 py-1 rounded bg-rose-600/20 border border-rose-500/40 text-rose-300 font-semibold"
                  >
                    Elimina Nodo
                  </button>
                </div>
                {(() => {
                  const incidentEdges = graph.edges.filter(
                    (ed) => ed.from_node_id === selectedNode.id || ed.to_node_id === selectedNode.id
                  );
                  if (incidentEdges.length === 0) return null;
                  return (
                    <div className="flex flex-wrap gap-1.5 pt-1 border-t border-slate-800/80">
                      {incidentEdges.map((ed) => (
                        <button
                          key={ed.id}
                          type="button"
                          onClick={() =>
                            setDraftGraph({
                              ...graph,
                              edges: graph.edges.filter((x) => x.id !== ed.id),
                            })
                          }
                          className="rounded border border-slate-700 bg-slate-900 px-2 py-0.5 text-[11px] text-slate-300 hover:border-rose-500/60 hover:text-rose-300"
                        >
                          Rimuovi Arco {ed.from_node_id} ↔ {ed.to_node_id} ({ed.distance_m}m) ×
                        </button>
                      ))}
                    </div>
                  );
                })()}
              </div>
            )}
          </div>

          <div className="rounded-xl border border-slate-800 bg-slate-900/70 p-4 space-y-4">
            <h3 className="font-semibold text-white flex items-center gap-2">
              <Navigation className="w-4 h-4 text-sky-400" /> Simulatore Percorso A*
            </h3>

            <div className="space-y-3 text-sm">
              <label className="block">
                <span className="text-slate-400 text-xs">Nodo partenza (Totem)</span>
                <select
                  value={fromNodeId}
                  onChange={(e) => setFromNodeId(e.target.value)}
                  className="mt-1 w-full bg-slate-950 border border-slate-700 rounded-lg px-2.5 py-2 text-white"
                >
                  {(graph?.nodes ?? []).map((n) => (
                    <option key={n.id} value={n.id}>
                      {n.label || n.id} ({n.floor_id})
                    </option>
                  ))}
                </select>
              </label>

              <label className="block">
                <span className="text-slate-400 text-xs">Destinazione POI</span>
                <select
                  value={toPoiId}
                  onChange={(e) => setToPoiId(e.target.value)}
                  className="mt-1 w-full bg-slate-950 border border-slate-700 rounded-lg px-2.5 py-2 text-white"
                >
                  {(graph?.pois ?? []).map((p) => (
                    <option key={p.id} value={p.id}>
                      {p.name}
                    </option>
                  ))}
                </select>
              </label>

              {(() => {
                const activePoi = (graph?.pois ?? []).find((p) => p.id === toPoiId) ?? graph?.pois?.[0];
                if (!activePoi || !graph) return null;
                const setPoiLocaleName = (lang: string, val: string) => {
                  setDraftGraph({
                    ...graph,
                    pois: graph.pois.map((item) =>
                      item.id === activePoi.id
                        ? { ...item, i18n_names: { ...(item.i18n_names ?? {}), [lang]: val } }
                        : item
                    ),
                  });
                };
                const extraLocales = SUPPORTED_LOCALES.filter((l) => l.code !== 'it');
                return (
                  <div className="rounded-lg border border-slate-800 bg-slate-950/60 p-2.5 space-y-1.5 text-xs">
                    <div className="text-slate-400 font-semibold">Traduzioni POI ({activePoi.name})</div>
                    <input
                      aria-label="POI Nome Inglese"
                      placeholder="Nome EN (es. Information Desk)"
                      value={activePoi.i18n_names?.en ?? ''}
                      onChange={(e) => setPoiLocaleName('en', e.target.value)}
                      className="w-full rounded border border-slate-700 bg-slate-900 px-2 py-1 text-white"
                    />
                    <input
                      aria-label="POI Nome Arabo"
                      dir="rtl"
                      placeholder="Nome AR (es. مكتب المعلومات)"
                      value={activePoi.i18n_names?.ar ?? ''}
                      onChange={(e) => setPoiLocaleName('ar', e.target.value)}
                      className="w-full rounded border border-slate-700 bg-slate-900 px-2 py-1 text-white"
                    />
                    <input
                      aria-label="POI Nome Ebraico"
                      dir="rtl"
                      placeholder="Nome HE (es. מודיעין)"
                      value={activePoi.i18n_names?.he ?? ''}
                      onChange={(e) => setPoiLocaleName('he', e.target.value)}
                      className="w-full rounded border border-slate-700 bg-slate-900 px-2 py-1 text-white"
                    />
                    <details className="pt-1">
                      <summary className="cursor-pointer text-[11px] text-sky-400 hover:underline">
                        Altre lingue ({extraLocales.filter((l) => !['en', 'ar', 'he'].includes(l.code)).length})
                      </summary>
                      <div className="mt-1.5 space-y-1.5">
                        {extraLocales
                          .filter((l) => !['en', 'ar', 'he'].includes(l.code))
                          .map((loc) => (
                            <input
                              key={loc.code}
                              aria-label={`POI Nome ${loc.shortLabel}`}
                              placeholder={`Nome ${loc.shortLabel} (${loc.nativeLabel})`}
                              value={activePoi.i18n_names?.[loc.code] ?? ''}
                              onChange={(e) => setPoiLocaleName(loc.code, e.target.value)}
                              className="w-full rounded border border-slate-700 bg-slate-900 px-2 py-1 text-white"
                            />
                          ))}
                      </div>
                    </details>
                  </div>
                );
              })()}

              <label className="block">
                <span className="text-slate-400 text-xs">Lingua Istruzioni Percorso</span>
                <select
                  aria-label="Lingua Simulazione Percorso"
                  value={simLocale}
                  onChange={(e) => setSimLocale(e.target.value as LocaleCode)}
                  className="mt-1 w-full bg-slate-950 border border-slate-700 rounded-lg px-2.5 py-2 text-white"
                >
                  {SUPPORTED_LOCALES.map((loc) => (
                    <option key={loc.code} value={loc.code}>
                      {loc.nativeLabel} ({loc.shortLabel})
                    </option>
                  ))}
                </select>
              </label>

              <label className="flex items-center gap-2 text-slate-300 cursor-pointer">
                <input
                  type="checkbox"
                  checked={accessibleOnly}
                  onChange={(e) => setAccessibleOnly(e.target.checked)}
                />
                Solo percorsi accessibili (PMR / ascensori)
              </label>

              <button
                onClick={() => void handleSimulateRoute()}
                className="w-full bg-sky-600 hover:bg-sky-500 text-white py-2 rounded-lg font-medium"
              >
                Calcola Percorso A*
              </button>

              {current && (
                <div className="space-y-2">
                  <a
                    href={`/wayfinder/pwa/${encodeURIComponent(current.id)}?locale=${simLocale}`}
                    target="_blank"
                    rel="noreferrer"
                    className="flex items-center justify-center gap-1.5 w-full bg-slate-800 hover:bg-slate-700 text-slate-200 py-2 rounded-lg text-xs"
                  >
                    <MapPin className="w-3.5 h-3.5" /> Apri Mobile PWA Handoff (/wayfinder/pwa/{current.id})
                  </a>
                  <div className="flex flex-col items-center gap-1.5 rounded-xl border border-slate-800 bg-white p-3">
                    <QRCodeSVG
                      value={`${typeof window !== 'undefined' ? window.location.origin : ''}/wayfinder/pwa/${encodeURIComponent(current.id)}?locale=${simLocale}`}
                      size={112}
                    />
                    <span className="text-[10px] font-medium text-slate-700">
                      QR Handoff Mobile ({current.name})
                    </span>
                  </div>
                </div>
              )}
            </div>

            {route && (
              <div
                dir={simLocale === 'ar' || simLocale === 'he' ? 'rtl' : 'ltr'}
                className="pt-3 border-t border-slate-800 space-y-2 text-xs"
              >
                <div className="font-semibold text-sky-300">
                  Distanza: {route.total_distance_m}m (~{route.estimated_walk_sec}s) · Piani: {route.floors_traversed.join(' -> ')}
                </div>
                <ol className="list-decimal pl-4 space-y-1 text-slate-300">
                  {route.steps.map((s, idx) => (
                    <li key={idx}>{s.instruction}</li>
                  ))}
                </ol>
              </div>
            )}
          </div>
        </div>
      )}
    </div>
  );
};
