import React, { useEffect, useState } from 'react';
import { Compass, MapPin, Navigation, Plus, Trash2 } from 'lucide-react';
import { api } from '../api';
import { WayfinderBuildingGraph, WayfinderBuildingRecord, WayfinderRouteResult } from '../types';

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

export const WayfinderEditorView: React.FC = () => {
  const [buildings, setBuildings] = useState<WayfinderBuildingRecord[]>([]);
  const [selectedId, setSelectedId] = useState<string>('');
  const [activeFloorId, setActiveFloorId] = useState<string>('f0');
  const [fromNodeId, setFromNodeId] = useState<string>('kiosk');
  const [toPoiId, setToPoiId] = useState<string>('');
  const [accessibleOnly, setAccessibleOnly] = useState<boolean>(false);
  const [route, setRoute] = useState<WayfinderRouteResult | null>(null);
  const [buildingName, setBuildingName] = useState<string>('Campus Edificio A');
  const [error, setError] = useState<string>('');

  const load = async () => {
    try {
      const list = await api.listWayfinderBuildings();
      setBuildings(list);
      if (list.length > 0 && !selectedId) {
        setSelectedId(list[0].id);
        setActiveFloorId(list[0].graph.floors[0]?.id ?? 'f0');
        setFromNodeId(list[0].graph.nodes[0]?.id ?? '');
        setToPoiId(list[0].graph.pois[0]?.id ?? '');
      }
    } catch (e) {
      setError((e as Error).message);
    }
  };

  useEffect(() => {
    void load();
  }, []);

  const current = buildings.find((b) => b.id === selectedId) ?? buildings[0];

  const handleCreateDemo = async (e: React.FormEvent) => {
    e.preventDefault();
    setError('');
    try {
      const created = await api.saveWayfinderBuilding({ ...DEMO_GRAPH, id: '', name: buildingName.trim() || DEMO_GRAPH.name });
      await load();
      setSelectedId(created.id);
      setActiveFloorId(created.graph.floors[0]?.id ?? 'f0');
      setFromNodeId(created.graph.nodes[0]?.id ?? '');
      setToPoiId(created.graph.pois[0]?.id ?? '');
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
        locale: 'it',
      });
      setRoute(res);
    } catch (err) {
      setError((err as Error).message);
    }
  };

  const handleDelete = async (id: string) => {
    await api.deleteWayfinderBuilding(id);
    setSelectedId('');
    setRoute(null);
    await load();
  };

  const activeFloor = current?.graph.floors.find((f) => f.id === activeFloorId) ?? current?.graph.floors[0];
  const floorNodes = (current?.graph.nodes ?? []).filter((n) => n.floor_id === activeFloor?.id);
  const nodeById = new Map((current?.graph.nodes ?? []).map((n) => [n.id, n]));
  const routeNodeSet = new Set(route?.node_ids ?? []);

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-4">
        <div>
          <h2 className="text-xl font-bold text-white flex items-center gap-2">
            <Compass className="w-5 h-5 text-sky-400" />
            Wayfinder Multi-Piano & A* Pathfinding
          </h2>
          <p className="text-sm text-slate-400">
            Modella edifici multi-piano, nodi PMR/ascensori e verifica i percorsi A* prima del deploy su totem e QR Mobile PWA.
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

      {error && <div className="p-3 rounded-lg bg-rose-950/60 border border-rose-700 text-rose-200 text-sm">{error}</div>}

      {buildings.length === 0 ? (
        <div className="rounded-xl border border-slate-800 bg-slate-900/60 p-8 text-center text-slate-400">
          Nessun edificio Wayfinder configurato. Clicca su "Crea Edificio Multi-Piano" per iniziare.
        </div>
      ) : (
        <div className="grid grid-cols-1 lg:grid-cols-3 gap-6">
          <div className="lg:col-span-2 rounded-xl border border-slate-800 bg-slate-900/70 p-4 space-y-4">
            <div className="flex flex-wrap items-center justify-between gap-3">
              <div className="flex items-center gap-2">
                <select
                  value={current?.id ?? ''}
                  onChange={(e) => setSelectedId(e.target.value)}
                  className="bg-slate-950 border border-slate-700 rounded-lg px-3 py-1.5 text-sm text-white"
                >
                  {buildings.map((b) => (
                    <option key={b.id} value={b.id}>
                      {b.name} ({b.graph.floors.length} piani)
                    </option>
                  ))}
                </select>
                {current && (
                  <button
                    onClick={() => void handleDelete(current.id)}
                    className="p-1.5 rounded-lg bg-slate-800 hover:bg-rose-700 text-slate-300"
                    title="Elimina edificio"
                  >
                    <Trash2 className="w-4 h-4" />
                  </button>
                )}
              </div>

              <div className="flex gap-1.5">
                {(current?.graph.floors ?? []).map((f) => (
                  <button
                    key={f.id}
                    onClick={() => setActiveFloorId(f.id)}
                    className={`px-3 py-1 rounded-lg text-xs font-medium ${
                      activeFloor?.id === f.id ? 'bg-sky-600 text-white' : 'bg-slate-800 text-slate-300'
                    }`}
                  >
                    {f.label} (L{f.level})
                  </button>
                ))}
              </div>
            </div>

            {activeFloor && (
              <svg
                viewBox={`0 0 ${activeFloor.width_m} ${activeFloor.height_m}`}
                className="w-full h-72 rounded-lg bg-slate-950 border border-slate-800"
              >
                {(current?.graph.edges ?? [])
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
                      <line
                        key={edge.id}
                        x1={u.x}
                        y1={u.y}
                        x2={v.x}
                        y2={v.y}
                        stroke={onRoute ? '#38bdf8' : '#475569'}
                        strokeWidth={onRoute ? 1.1 : 0.5}
                        strokeDasharray={edge.accessible ? undefined : '1,1'}
                      />
                    );
                  })}

                {floorNodes.map((n) => {
                  const onRoute = routeNodeSet.has(n.id);
                  return (
                    <g key={n.id}>
                      <circle
                        cx={n.x}
                        cy={n.y}
                        r={onRoute ? 1.6 : 1.1}
                        fill={n.kind === 'kiosk' ? '#22c55e' : n.kind === 'elevator' ? '#a855f7' : n.kind === 'stairs' ? '#f59e0b' : '#38bdf8'}
                      />
                      <text x={n.x + 1.5} y={n.y + 0.8} fontSize="2.2" fill="#e2e8f0">
                        {n.label || n.id}
                      </text>
                    </g>
                  );
                })}
              </svg>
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
                  {(current?.graph.nodes ?? []).map((n) => (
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
                  {(current?.graph.pois ?? []).map((p) => (
                    <option key={p.id} value={p.id}>
                      {p.name}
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
                <a
                  href={`/wayfinder/pwa/${encodeURIComponent(current.id)}`}
                  target="_blank"
                  rel="noreferrer"
                  className="flex items-center justify-center gap-1.5 w-full bg-slate-800 hover:bg-slate-700 text-slate-200 py-2 rounded-lg text-xs"
                >
                  <MapPin className="w-3.5 h-3.5" /> Apri Mobile PWA Handoff (/wayfinder/pwa/{current.id})
                </a>
              )}
            </div>

            {route && (
              <div className="pt-3 border-t border-slate-800 space-y-2 text-xs">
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
