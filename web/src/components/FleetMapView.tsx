import React, { useEffect, useRef, useState } from 'react';
import { Camera, Lock, MapPin, Radio, RefreshCw, RotateCcw, Save } from 'lucide-react';
import * as maplibregl from 'maplibre-gl';
import 'maplibre-gl/dist/maplibre-gl.css';
import { api } from '../api';
import { useI18n } from '../i18n';
import type { AuditLog, FleetMapFeature, LiveFrameEvent, ScreenshotUpdateEvent } from '../types';
import { LiveScreenModal } from './LiveScreenModal';

interface FleetMapViewProps {
  features: FleetMapFeature[];
  canPreview?: boolean;
  canStream?: boolean;
  liveScreenshots?: Record<string, ScreenshotUpdateEvent>;
  liveFrames?: Record<string, LiveFrameEvent>;
  onRefresh: () => Promise<void>;
  onNotify: (msg: string) => void;
}

export const FleetMapView: React.FC<FleetMapViewProps> = ({
  features,
  canPreview = true,
  canStream = true,
  liveScreenshots = {},
  liveFrames = {},
  onRefresh,
  onNotify,
}) => {
  const { t } = useI18n();
  const mapContainerRef = useRef<HTMLDivElement | null>(null);
  const mapRef = useRef<maplibregl.Map | null>(null);
  const [selectedId, setSelectedId] = useState<string>(features[0]?.properties.device_id ?? '');
  const [screenshot, setScreenshot] = useState<{ image_b64: string; captured_at: string } | null>(null);
  const [streamingDevice, setStreamingDevice] = useState<{ id: string; name: string } | null>(null);
  const [latInput, setLatInput] = useState('45.4642');
  const [lngInput, setLngInput] = useState('9.1900');
  const [locLabel, setLocLabel] = useState('');
  const [otaChannel, setOtaChannel] = useState('stable');
  const [addrQuery, setAddrQuery] = useState('');
  const [deviceEvents, setDeviceEvents] = useState<AuditLog[]>([]);

  const selected = features.find((f) => f.properties.device_id === selectedId) || features[0] || null;

  useEffect(() => {
    if (!selected) return;
    setLngInput(String(selected.geometry.coordinates[0]));
    setLatInput(String(selected.geometry.coordinates[1]));
    setLocLabel(selected.properties.location_label || '');
    setOtaChannel(selected.properties.ota_channel || 'stable');
    (api.listDeviceEvents ? api.listDeviceEvents(selected.properties.device_id) : Promise.resolve([]))
      .then((evs) => setDeviceEvents(evs))
      .catch(() => setDeviceEvents([]));
    if (!canPreview) {
      setScreenshot(null);
      return;
    }
    api
      .getScreenshot(selected.properties.device_id)
      .then((res) => setScreenshot(res))
      .catch(() => setScreenshot(null));
  }, [selected?.properties.device_id, canPreview]);

  useEffect(() => {
    const container = mapContainerRef.current;
    if (!container) return;
    let map: maplibregl.Map | null = null;
    try {
      map = new maplibregl.Map({
        container,
        style: {
          version: 8,
          sources: {
            osm: {
              type: 'raster',
              tiles: ['https://tile.openstreetmap.org/{z}/{x}/{y}.png'],
              tileSize: 256,
              attribution: '&copy; OpenStreetMap contributors',
            },
          },
          layers: [{ id: 'osm-tiles', type: 'raster', source: 'osm' }],
        },
        center: [9.19, 45.4642],
        zoom: 4,
      });

      map.on('load', () => {
        if (!map) return;
        map.addSource('fleet', {
          type: 'geojson',
          data: { type: 'FeatureCollection', features } as never,
          cluster: true,
          clusterMaxZoom: 14,
          clusterRadius: 40,
        });
        map.addLayer({
          id: 'clusters',
          type: 'circle',
          source: 'fleet',
          filter: ['has', 'point_count'],
          paint: {
            'circle-color': '#6366f1',
            'circle-radius': 18,
          },
        });
        map.addLayer({
          id: 'unclustered-point',
          type: 'circle',
          source: 'fleet',
          filter: ['!', ['has', 'point_count']],
          paint: {
            'circle-color': [
              'match',
              ['get', 'health_color'],
              'green',
              '#10b981',
              'yellow',
              '#f59e0b',
              '#ef4444',
            ],
            'circle-radius': 9,
            'circle-stroke-width': 2,
            'circle-stroke-color': '#ffffff',
          },
        });
        map.on('click', 'unclustered-point', (e: maplibregl.MapLayerMouseEvent) => {
          const id = e.features?.[0]?.properties?.device_id;
          if (id) setSelectedId(String(id));
        });
      });

      mapRef.current = map;
    } catch {
      // Fallback cleanly in headless/no-WebGL environments (e.g. jsdom tests)
    }

    return () => {
      map?.remove();
      mapRef.current = null;
    };
  }, [features]);

  const colorBadge = (c: 'green' | 'yellow' | 'red') =>
    c === 'green'
      ? 'bg-emerald-500/20 text-emerald-300 border-emerald-500/40'
      : c === 'yellow'
      ? 'bg-amber-500/20 text-amber-300 border-amber-500/40'
      : 'bg-rose-500/20 text-rose-300 border-rose-500/40';

  return (
    <div className="space-y-4">
      <div className="flex items-center justify-between">
        <h2 className="text-lg font-bold text-white flex items-center gap-2">
          <MapPin className="w-5 h-5 text-indigo-400" />
          {t('map.title')}
        </h2>
        <div className="flex items-center gap-2 text-xs">
          <span className="inline-flex items-center gap-1 text-emerald-300">
            <span className="w-2.5 h-2.5 rounded-full bg-emerald-400" /> Online
          </span>
          <span className="inline-flex items-center gap-1 text-amber-300">
            <span className="w-2.5 h-2.5 rounded-full bg-amber-400" /> Warning
          </span>
          <span className="inline-flex items-center gap-1 text-rose-300">
            <span className="w-2.5 h-2.5 rounded-full bg-rose-400" /> Offline / Tamper
          </span>
        </div>
      </div>

      <div className="grid grid-cols-1 lg:grid-cols-3 gap-4">
        <div className="lg:col-span-2 space-y-3">
          <div
            ref={mapContainerRef}
            className="h-80 sm:h-96 w-full rounded-xl border border-slate-800 bg-slate-900 overflow-hidden"
          />

          <div className="grid grid-cols-1 sm:grid-cols-2 gap-2">
            {features.map((f) => (
              <button
                key={f.properties.device_id}
                onClick={() => setSelectedId(f.properties.device_id)}
                className={`flex items-center justify-between rounded-xl border p-3 text-left transition ${
                  selected?.properties.device_id === f.properties.device_id
                    ? 'border-indigo-500 bg-indigo-500/10'
                    : 'border-slate-800 bg-slate-900/70'
                }`}
              >
                <div>
                  <div className="font-semibold text-sm text-white">{f.properties.name}</div>
                  <div className="text-xs text-slate-400">
                    {f.properties.location_label || 'GPS predefinito'} • {f.properties.os_type}
                  </div>
                </div>
                <span
                  className={`rounded-full border px-2 py-0.5 text-[10px] font-bold uppercase ${colorBadge(
                    f.properties.health_color
                  )}`}
                >
                  {f.properties.health_color}
                </span>
              </button>
            ))}
          </div>
        </div>

        {/* Side Panel Inspector */}
        <div className="rounded-xl border border-slate-800 bg-slate-900/80 p-4 space-y-4">
          {selected ? (
            <>
              <div>
                <div className="flex items-center justify-between">
                  <h3 className="font-bold text-white">{selected.properties.name}</h3>
                  <span
                    className={`rounded-full border px-2 py-0.5 text-[10px] font-bold uppercase ${colorBadge(
                      selected.properties.health_color
                    )}`}
                  >
                    {selected.properties.status}
                  </span>
                </div>
                <div className="text-xs text-slate-400 font-mono mt-0.5">
                  {selected.properties.device_id}
                </div>
              </div>

              {/* Live Screenshot Preview & On-Demand Live Stream (RBAC restricted) */}
              {canPreview ? (
                <div className="rounded-lg border border-slate-800 bg-slate-950 p-2 space-y-2">
                  {(() => {
                    const liveShot = liveScreenshots[selected.properties.device_id];
                    const effectiveShot = liveShot || screenshot;
                    return (
                      <>
                        <div className="flex items-center justify-between text-xs text-slate-400">
                          <span>Anteprima Schermo</span>
                          <span>{effectiveShot?.captured_at ? effectiveShot.captured_at.slice(0, 19) : 'Nessuno'}</span>
                        </div>
                        {effectiveShot?.image_b64 ? (
                          <div className="rounded-lg bg-slate-800/70 p-2 flex flex-col items-center justify-center gap-1 border border-slate-700/60">
                            <div className="inline-flex rounded border-2 border-sky-400/75 ring-1 ring-black bg-black overflow-hidden">
                              <img
                                src={`data:image/png;base64,${effectiveShot.image_b64}`}
                                alt="Live screen"
                                className="block max-h-36 max-w-full w-auto h-auto"
                              />
                            </div>
                            <span className="text-[10px] text-slate-400">Area fisica schermo</span>
                          </div>
                        ) : (
                          <div className="h-28 flex items-center justify-center text-xs text-slate-500">
                            Nessuno screenshot acquisito
                          </div>
                        )}
                      </>
                    );
                  })()}
                  <div className="grid grid-cols-1 gap-1.5">
                    <button
                      onClick={async () => {
                        await api.requestScreenshot(selected.properties.device_id);
                        onNotify('Richiesta screenshot inviata via WebSocket');
                      }}
                      className="w-full inline-flex items-center justify-center gap-1.5 rounded-lg bg-slate-800 hover:bg-slate-700 py-1.5 text-xs font-semibold text-white"
                    >
                      <Camera className="w-3.5 h-3.5" />
                      {t('map.capture')}
                    </button>
                    {canStream && (
                      <button
                        onClick={() =>
                          setStreamingDevice({
                            id: selected.properties.device_id,
                            name: selected.properties.name,
                          })
                        }
                        className="w-full inline-flex items-center justify-center gap-1.5 rounded-lg bg-emerald-600/20 hover:bg-emerald-600/30 border border-emerald-500/40 py-1.5 text-xs font-semibold text-emerald-300"
                      >
                        <Radio className="w-3.5 h-3.5" />
                        Streaming Live
                      </button>
                    )}
                  </div>
                </div>
              ) : (
                <div className="rounded-lg border border-slate-800 bg-slate-950/60 p-3 text-xs text-slate-500 flex items-center gap-2">
                  <Lock className="w-3.5 h-3.5 text-slate-500 shrink-0" />
                  Anteprima schermo e streaming live riservati ai ruoli autorizzati (`devices.preview` / `devices.stream`).
                </div>
              )}

              {/* Quick Actions */}
              <div className="grid grid-cols-2 gap-2">
                <button
                  onClick={async () => {
                    await api.sendDeviceCommand(selected.properties.device_id, 'refresh_manifest');
                    onNotify('Comando refresh inviato');
                  }}
                  className="inline-flex items-center justify-center gap-1 rounded-lg bg-indigo-600/20 hover:bg-indigo-600/30 border border-indigo-500/40 py-1.5 text-xs text-indigo-200"
                >
                  <RefreshCw className="w-3.5 h-3.5" /> Refresh
                </button>
                <button
                  onClick={async () => {
                    await api.sendDeviceCommand(selected.properties.device_id, 'reboot');
                    onNotify('Comando riavvio inviato');
                  }}
                  className="inline-flex items-center justify-center gap-1 rounded-lg bg-rose-600/20 hover:bg-rose-600/30 border border-rose-500/40 py-1.5 text-xs text-rose-200"
                >
                  <RotateCcw className="w-3.5 h-3.5" /> Riavvia
                </button>
              </div>

              {/* Hardware Telemetry & Quick Override */}
              <div className="rounded-lg border border-slate-800 bg-slate-950/60 p-3 space-y-2 text-xs">
                <div className="font-semibold text-slate-300">Telemetria Hardware</div>
                <div className="grid grid-cols-2 gap-1.5 font-mono text-[11px] text-slate-400">
                  <div>CPU: {selected.properties.telemetry?.cpu_percent ?? 0}%</div>
                  <div>RAM libera: {selected.properties.telemetry?.memory_free_mb ?? 0} MB</div>
                  <div>Temp SoC: {selected.properties.telemetry?.soc_temp_c ?? 0}°C</div>
                  <div>Latenza: {selected.properties.telemetry?.net_latency_ms ?? 0} ms</div>
                </div>
                {selected.properties.warnings?.length > 0 && (
                  <div className="text-[11px] text-amber-300 font-semibold">
                    Avvisi: {selected.properties.warnings.join(', ')}
                  </div>
                )}
                <button
                  type="button"
                  onClick={async () => {
                    await api.createOverride({
                      name: `Override Rapido ${selected.properties.name}`,
                      zone_id: 'main',
                      target_device_ids: [selected.properties.device_id],
                      priority: 99,
                      enabled: true,
                    });
                    onNotify(`Override immediato inviato a ${selected.properties.name}`);
                  }}
                  className="w-full rounded-lg bg-amber-600/20 hover:bg-amber-600/30 border border-amber-500/40 py-1.5 text-xs font-semibold text-amber-300"
                >
                  Attiva Override Immediato
                </button>
                <div className="grid grid-cols-2 gap-2 pt-1">
                  <button
                    type="button"
                    onClick={async () => {
                      const res = await api.sendDeviceCommand(selected.properties.device_id, 'display_on');
                      onNotify(res?.message || 'Comando HDMI-CEC Schermo ON inviato');
                    }}
                    className="rounded-lg border border-emerald-500/40 bg-emerald-500/10 hover:bg-emerald-500/20 py-1 text-[11px] font-semibold text-emerald-300"
                  >
                    Schermo ON
                  </button>
                  <button
                    type="button"
                    onClick={async () => {
                      const res = await api.sendDeviceCommand(selected.properties.device_id, 'display_off');
                      onNotify(res?.message || 'Comando HDMI-CEC Schermo OFF inviato');
                    }}
                    className="rounded-lg border border-rose-500/40 bg-rose-500/10 hover:bg-rose-500/20 py-1 text-[11px] font-semibold text-rose-300"
                  >
                    Schermo OFF
                  </button>
                </div>
              </div>

              {/* Recent Device Logs & Security Events */}
              <div className="rounded-lg border border-slate-800 bg-slate-950/60 p-3 space-y-1.5 text-xs">
                <div className="font-semibold text-slate-300">Log Errori &amp; Eventi Recenti</div>
                {deviceEvents.length === 0 ? (
                  <p className="text-[11px] text-slate-500">Nessun evento recente registrato.</p>
                ) : (
                  <div className="space-y-1 max-h-28 overflow-y-auto">
                    {deviceEvents.slice(0, 6).map((ev) => (
                      <div key={ev.id} className="flex items-center justify-between text-[11px]">
                        <span
                          className={
                            ev.severity === 'critical'
                              ? 'text-rose-400 font-mono font-semibold'
                              : 'text-slate-300 font-mono'
                          }
                        >
                          [{ev.severity}] {ev.action}
                        </span>
                        <span className="text-slate-500">{ev.created_at?.slice(11, 19)}</span>
                      </div>
                    ))}
                  </div>
                )}
              </div>

              {/* GPS & OTA Channel */}
              <div className="space-y-2 text-xs pt-2 border-t border-slate-800">
                <div className="flex gap-1.5">
                  <input
                    aria-label="Cerca Indirizzo Geocoding"
                    placeholder="Cerca indirizzo (es. Duomo Milano)"
                    value={addrQuery}
                    onChange={(e) => setAddrQuery(e.target.value)}
                    className="flex-1 rounded bg-slate-950 border border-slate-700 px-2 py-1 text-white"
                  />
                  <button
                    type="button"
                    onClick={async () => {
                      if (!addrQuery.trim()) return;
                      const res = await api.geocodeAddress(addrQuery.trim());
                      setLatInput(String(res.lat));
                      setLngInput(String(res.lng));
                      setLocLabel(res.display_name || addrQuery.trim());
                      onNotify(`Coordinate trovate: ${res.lat.toFixed(4)}, ${res.lng.toFixed(4)}`);
                    }}
                    className="rounded bg-slate-800 hover:bg-slate-700 px-2.5 py-1 font-semibold text-slate-200"
                  >
                    Cerca
                  </button>
                </div>
                <div className="grid grid-cols-2 gap-2">
                  <div>
                    <label className="text-slate-400">Latitudine</label>
                    <input
                      value={latInput}
                      onChange={(e) => setLatInput(e.target.value)}
                      className="w-full mt-0.5 rounded bg-slate-950 border border-slate-700 px-2 py-1 text-white"
                    />
                  </div>
                  <div>
                    <label className="text-slate-400">Longitudine</label>
                    <input
                      value={lngInput}
                      onChange={(e) => setLngInput(e.target.value)}
                      className="w-full mt-0.5 rounded bg-slate-950 border border-slate-700 px-2 py-1 text-white"
                    />
                  </div>
                </div>
                <input
                  placeholder="Etichetta luogo (es. Milano Duomo)"
                  value={locLabel}
                  onChange={(e) => setLocLabel(e.target.value)}
                  className="w-full rounded bg-slate-950 border border-slate-700 px-2 py-1.5 text-white"
                />
                <select
                  value={otaChannel}
                  onChange={(e) => setOtaChannel(e.target.value)}
                  className="w-full rounded bg-slate-950 border border-slate-700 px-2 py-1.5 text-white"
                >
                  <option value="stable">Canale OTA: Stable</option>
                  <option value="beta">Canale OTA: Beta</option>
                  <option value="canary">Canale OTA: Canary</option>
                </select>
                <button
                  onClick={async () => {
                    await api.updateDeviceLocation(selected.properties.device_id, {
                      lat: Number(latInput),
                      lng: Number(lngInput),
                      location_label: locLabel,
                      ota_channel: otaChannel,
                    });
                    await onRefresh();
                    onNotify('Posizione GPS e canale OTA salvati');
                  }}
                  className="w-full inline-flex items-center justify-center gap-1.5 rounded-lg bg-indigo-600 hover:bg-indigo-500 py-2 font-semibold text-white"
                >
                  <Save className="w-3.5 h-3.5" />
                  {t('map.saveLocation')}
                </button>
              </div>
            </>
          ) : (
            <p className="text-xs text-slate-400">Nessun dispositivo approvato disponibile sulla mappa.</p>
          )}
        </div>
      </div>

      {streamingDevice && (
        <LiveScreenModal
          deviceId={streamingDevice.id}
          deviceName={streamingDevice.name}
          liveFrame={liveFrames[streamingDevice.id]}
          onClose={() => setStreamingDevice(null)}
          onNotify={onNotify}
        />
      )}
    </div>
  );
};
