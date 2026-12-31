import React, { useCallback, useEffect, useRef, useState } from 'react';
import { Camera, Crosshair, Lock, MapPin, Radio, RefreshCw, RotateCcw, Save, Search } from 'lucide-react';
import * as maplibregl from 'maplibre-gl';
import 'maplibre-gl/dist/maplibre-gl.css';
import { api } from '../api';
import { useI18n } from '../i18n';
import type { AuditLog, FleetMapFeature, LiveFrameEvent, ScreenshotUpdateEvent } from '../types';
import { LiveScreenModal } from './LiveScreenModal';

interface FleetMapViewProps {
  features: FleetMapFeature[];
  mapTileUrl?: string;
  canPreview?: boolean;
  canStream?: boolean;
  liveScreenshots?: Record<string, ScreenshotUpdateEvent>;
  liveFrames?: Record<string, LiveFrameEvent>;
  onRefresh: () => Promise<void>;
  onNotify: (msg: string) => void;
}

const DEFAULT_CENTER: [number, number] = [9.19, 45.4642];
export const DETAIL_LABEL_ZOOM = 11;
export const CLUSTER_MAX_ZOOM = 15;

export interface MapCluster {
  lng: number;
  lat: number;
  items: FleetMapFeature[];
  healthColor: 'green' | 'orange' | 'red';
}

function projectToMercatorPx(lng: number, lat: number, zoom: number): { x: number; y: number } {
  const clampedLat = Math.max(-85.05112878, Math.min(85.05112878, lat));
  const scale = 256 * Math.pow(2, zoom);
  const x = ((lng + 180) / 360) * scale;
  const sinLat = Math.sin((clampedLat * Math.PI) / 180);
  const y = (0.5 - Math.log((1 + sinLat) / (1 - sinLat)) / (4 * Math.PI)) * scale;
  return { x, y };
}

function computeClusterHealth(items: FleetMapFeature[]): 'green' | 'orange' | 'red' {
  if (items.length === 0) return 'red';
  if (items.every((f) => f.properties.health_color === 'green')) return 'green';
  if (items.every((f) => f.properties.health_color === 'red')) return 'red';
  return 'orange';
}

export function buildMapClusters(
  features: FleetMapFeature[],
  zoom: number,
  radiusPx = 44
): MapCluster[] {
  const valid = features.filter(
    (f) => Number.isFinite(f.geometry.coordinates[0]) && Number.isFinite(f.geometry.coordinates[1])
  );
  if (zoom >= CLUSTER_MAX_ZOOM) {
    return valid.map((f) => ({
      lng: f.geometry.coordinates[0],
      lat: f.geometry.coordinates[1],
      items: [f],
      healthColor: computeClusterHealth([f]),
    }));
  }

  const rSq = radiusPx * radiusPx;
  const clusters: Array<MapCluster & { px: number; py: number; sumLng: number; sumLat: number }> = [];

  for (const f of valid) {
    const [lng, lat] = f.geometry.coordinates;
    const pt = projectToMercatorPx(lng, lat, zoom);
    let target: (typeof clusters)[number] | null = null;
    for (const c of clusters) {
      const dx = pt.x - c.px;
      const dy = pt.y - c.py;
      if (dx * dx + dy * dy <= rSq) {
        target = c;
        break;
      }
    }
    if (target) {
      target.items.push(f);
      target.sumLng += lng;
      target.sumLat += lat;
      target.lng = target.sumLng / target.items.length;
      target.lat = target.sumLat / target.items.length;
      const nextPt = projectToMercatorPx(target.lng, target.lat, zoom);
      target.px = nextPt.x;
      target.py = nextPt.y;
      target.healthColor = computeClusterHealth(target.items);
    } else {
      clusters.push({
        lng,
        lat,
        items: [f],
        healthColor: computeClusterHealth([f]),
        px: pt.x,
        py: pt.y,
        sumLng: lng,
        sumLat: lat,
      });
    }
  }

  return clusters.map(({ lng, lat, items, healthColor }) => ({ lng, lat, items, healthColor }));
}

type StatusTone = 'green' | 'yellow' | 'orange' | 'red';

function healthDotHex(color: StatusTone): string {
  if (color === 'green') return '#10b981';
  if (color === 'orange') return '#f97316';
  if (color === 'yellow') return '#f59e0b';
  return '#ef4444';
}

function healthDotDarkHex(color: StatusTone): string {
  if (color === 'green') return '#047857';
  if (color === 'orange') return '#c2410c';
  if (color === 'yellow') return '#b45309';
  return '#b91c1c';
}

function healthDotRingRgba(color: StatusTone): string {
  if (color === 'green') return 'rgba(4, 120, 87, 0.55)';
  if (color === 'orange') return 'rgba(194, 65, 12, 0.55)';
  if (color === 'yellow') return 'rgba(180, 83, 9, 0.55)';
  return 'rgba(185, 28, 28, 0.55)';
}

function healthLabelDarkBg(color: StatusTone): string {
  if (color === 'green') return 'rgba(6, 78, 59, 0.96)';
  if (color === 'orange') return 'rgba(124, 45, 18, 0.96)';
  if (color === 'yellow') return 'rgba(120, 53, 15, 0.96)';
  return 'rgba(127, 29, 29, 0.96)';
}

function createClusterBadgeElement(cluster: MapCluster, isSelected: boolean): HTMLButtonElement {
  const count = cluster.items.length;
  const size = count >= 10 ? 40 : count > 1 ? 36 : 32;
  const onlineCount = cluster.items.filter((f) => f.properties.status === 'online').length;
  const offlineCount = count - onlineCount;
  const names = cluster.items.slice(0, 5).map((f) => f.properties.name || f.properties.device_id);
  const el = document.createElement('button');
  el.type = 'button';
  el.setAttribute('data-marker-kind', 'cluster-badge');
  el.title = `${count} schermi (${onlineCount} online, ${offlineCount} offline): ${names.join(', ')}${count > 5 ? ` (+${count - 5})` : ''}`;
  el.textContent = String(count);
  el.style.width = `${size}px`;
  el.style.height = `${size}px`;
  el.style.borderRadius = '9999px';
  el.style.display = 'flex';
  el.style.alignItems = 'center';
  el.style.justifyContent = 'center';
  el.style.background = isSelected
    ? healthDotDarkHex(cluster.healthColor)
    : healthDotHex(cluster.healthColor);
  el.style.border = isSelected ? '3px solid #ffffff' : '2px solid #ffffff';
  el.style.boxShadow = isSelected
    ? `0 0 0 3px ${healthDotRingRgba(cluster.healthColor)}, 0 4px 12px rgba(0,0,0,0.5)`
    : '0 4px 12px rgba(0,0,0,0.45)';
  el.style.color = '#ffffff';
  el.style.fontSize = count >= 100 ? '11px' : '13px';
  el.style.fontWeight = '700';
  el.style.cursor = 'pointer';
  return el;
}

export interface CalloutPlacement {
  dx: number;
  dy: number;
  align: 'left' | 'right' | 'center';
}

export interface ViewportPixelBounds {
  minX: number;
  maxX: number;
  minY: number;
  maxY: number;
}

interface PixelRect {
  left: number;
  right: number;
  top: number;
  bottom: number;
}

const CALLOUT_CANDIDATES: CalloutPlacement[] = [
  // Ring 1: compact lateral callouts
  { dx: 24, dy: 0, align: 'left' },
  { dx: -24, dy: 0, align: 'right' },
  { dx: 22, dy: -24, align: 'left' },
  { dx: 22, dy: 24, align: 'left' },
  { dx: -22, dy: -24, align: 'right' },
  { dx: -22, dy: 24, align: 'right' },
  { dx: 0, dy: -26, align: 'center' },
  { dx: 0, dy: 26, align: 'center' },
  // Ring 2: staggered outer callouts for dense clusters
  { dx: 36, dy: -38, align: 'left' },
  { dx: 36, dy: 38, align: 'left' },
  { dx: -36, dy: -38, align: 'right' },
  { dx: -36, dy: 38, align: 'right' },
  { dx: 0, dy: -48, align: 'center' },
  { dx: 0, dy: 48, align: 'center' },
  { dx: 44, dy: 0, align: 'left' },
  { dx: -44, dy: 0, align: 'right' },
];

function buildLabelRect(
  pinX: number,
  pinY: number,
  w: number,
  h: number,
  slot: CalloutPlacement
): PixelRect {
  let left: number;
  let right: number;
  if (slot.align === 'left') {
    left = pinX + slot.dx;
    right = left + w;
  } else if (slot.align === 'right') {
    right = pinX + slot.dx;
    left = right - w;
  } else {
    left = pinX - w / 2;
    right = pinX + w / 2;
  }

  let top: number;
  let bottom: number;
  if (slot.align === 'center' && slot.dy < 0) {
    bottom = pinY + slot.dy;
    top = bottom - h;
  } else if (slot.align === 'center') {
    top = pinY + slot.dy;
    bottom = top + h;
  } else {
    top = pinY + slot.dy - h / 2;
    bottom = pinY + slot.dy + h / 2;
  }
  return { left, right, top, bottom };
}

function rectsOverlap(a: PixelRect, b: PixelRect, pad = 6): boolean {
  return !(
    a.right + pad <= b.left ||
    b.right + pad <= a.left ||
    a.bottom + pad <= b.top ||
    b.bottom + pad <= a.top
  );
}

export function computeCalloutPlacements(
  clusters: MapCluster[],
  zoom: number,
  viewport?: ViewportPixelBounds
): Map<string, CalloutPlacement> {
  const result = new Map<string, CalloutPlacement>();
  const occupied: PixelRect[] = clusters.map((c) => {
    const pt = projectToMercatorPx(c.lng, c.lat, zoom);
    return { left: pt.x - 10, right: pt.x + 10, top: pt.y - 10, bottom: pt.y + 10 };
  });

  for (const c of clusters) {
    if (c.items.length !== 1) continue;
    const single = c.items[0];
    const name = single.properties.name || single.properties.device_id;
    const w = Math.max(76, Math.min(200, Math.round(name.length * 6.8 + 20)));
    const h = 24;
    const pt = projectToMercatorPx(c.lng, c.lat, zoom);

    let bestSlot = CALLOUT_CANDIDATES[0];
    let bestRect = buildLabelRect(pt.x, pt.y, w, h, bestSlot);
    let bestPenalty = Number.POSITIVE_INFINITY;

    for (let i = 0; i < CALLOUT_CANDIDATES.length; i++) {
      const slot = CALLOUT_CANDIDATES[i];
      const rect = buildLabelRect(pt.x, pt.y, w, h, slot);
      let penalty = i * 0.01;
      for (const occ of occupied) {
        if (rectsOverlap(rect, occ, 6)) {
          penalty += 1000;
        }
      }
      if (viewport) {
        if (
          rect.left < viewport.minX + 8 ||
          rect.right > viewport.maxX - 8 ||
          rect.top < viewport.minY + 8 ||
          rect.bottom > viewport.maxY - 8
        ) {
          penalty += 500;
        }
      }
      if (penalty < bestPenalty) {
        bestPenalty = penalty;
        bestSlot = slot;
        bestRect = rect;
        if (penalty < 1) break;
      }
    }

    result.set(single.properties.device_id, bestSlot);
    occupied.push(bestRect);
  }

  return result;
}

function createDeviceDetailElement(
  f: FleetMapFeature,
  isSelected: boolean,
  placement: CalloutPlacement,
  onSelect: () => void
): HTMLDivElement {
  const root = document.createElement('div');
  root.setAttribute('data-marker-kind', 'device-detail');
  root.setAttribute('data-callout-align', placement.align);
  root.setAttribute('data-callout-dx', String(placement.dx));
  root.setAttribute('data-callout-dy', String(placement.dy));
  root.style.width = '14px';
  root.style.height = '14px';
  root.style.position = 'relative';
  root.style.overflow = 'visible';
  root.style.pointerEvents = 'none';

  const pin = document.createElement('button');
  pin.type = 'button';
  pin.setAttribute('data-marker-pin', 'true');
  pin.title = `${f.properties.name}${f.properties.location_label ? ` — ${f.properties.location_label}` : ''}`;
  pin.style.position = 'absolute';
  pin.style.left = '0px';
  pin.style.top = '0px';
  pin.style.width = '14px';
  pin.style.height = '14px';
  pin.style.padding = '0';
  pin.style.borderRadius = '9999px';
  pin.style.background = isSelected
    ? healthDotDarkHex(f.properties.health_color)
    : healthDotHex(f.properties.health_color);
  pin.style.border = isSelected ? '2.5px solid #ffffff' : '2px solid #ffffff';
  pin.style.boxShadow = isSelected
    ? `0 0 0 3px ${healthDotRingRgba(f.properties.health_color)}, 0 2px 8px rgba(0,0,0,0.55)`
    : '0 2px 6px rgba(0,0,0,0.5)';
  pin.style.cursor = 'pointer';
  pin.style.pointerEvents = 'auto';
  pin.addEventListener('click', (ev) => {
    ev.stopPropagation();
    onSelect();
  });

  const svgNS = 'http://www.w3.org/2000/svg';
  const svg = document.createElementNS(svgNS, 'svg');
  svg.style.position = 'absolute';
  svg.style.left = '7px';
  svg.style.top = '7px';
  svg.style.width = '1px';
  svg.style.height = '1px';
  svg.style.overflow = 'visible';
  svg.style.pointerEvents = 'none';

  const line = document.createElementNS(svgNS, 'polyline');
  line.setAttribute('data-marker-leader', 'true');
  line.setAttribute('fill', 'none');
  line.setAttribute(
    'stroke',
    isSelected ? healthDotDarkHex(f.properties.health_color) : 'rgba(203, 213, 225, 0.9)'
  );
  line.setAttribute('stroke-width', '1.75');
  line.setAttribute('stroke-linecap', 'round');
  line.setAttribute('stroke-linejoin', 'round');
  const { dx, dy, align } = placement;
  const points =
    dy === 0
      ? `0,0 ${dx},0`
      : dx === 0
      ? `0,0 0,${dy}`
      : `0,0 ${Math.round(dx * 0.55)},${dy} ${dx},${dy}`;
  line.setAttribute('points', points);
  svg.appendChild(line);

  const label = document.createElement('button');
  label.type = 'button';
  label.setAttribute('data-marker-label', 'true');
  label.textContent = f.properties.name || f.properties.device_id;
  label.title = pin.title;
  label.style.position = 'absolute';
  label.style.whiteSpace = 'nowrap';
  label.style.padding = '3px 8px';
  label.style.borderRadius = '6px';
  label.style.background = isSelected
    ? healthLabelDarkBg(f.properties.health_color)
    : 'rgba(15, 23, 42, 0.92)';
  label.style.border = isSelected
    ? `1.5px solid ${healthDotHex(f.properties.health_color)}`
    : '1px solid rgba(148, 163, 184, 0.55)';
  label.style.color = '#ffffff';
  label.style.fontSize = '11px';
  label.style.fontWeight = '600';
  label.style.lineHeight = '1.2';
  label.style.cursor = 'pointer';
  label.style.pointerEvents = 'auto';
  label.style.boxShadow = '0 3px 10px rgba(0,0,0,0.45)';

  if (align === 'left') {
    label.style.left = `${7 + dx}px`;
    label.style.top = `${7 + dy}px`;
    label.style.transform = 'translateY(-50%)';
  } else if (align === 'right') {
    label.style.right = `${7 - dx}px`;
    label.style.top = `${7 + dy}px`;
    label.style.transform = 'translateY(-50%)';
  } else if (dy < 0) {
    label.style.left = '7px';
    label.style.bottom = `${7 - dy}px`;
    label.style.transform = 'translateX(-50%)';
  } else {
    label.style.left = '7px';
    label.style.top = `${7 + dy}px`;
    label.style.transform = 'translateX(-50%)';
  }
  label.addEventListener('click', (ev) => {
    ev.stopPropagation();
    onSelect();
  });

  root.appendChild(svg);
  root.appendChild(pin);
  root.appendChild(label);
  return root;
}

function getInitialCenter(list: FleetMapFeature[]): { center: [number, number]; zoom: number } {
  const gpsFeat = list.find((f) => f.properties.has_gps) || list[0];
  if (gpsFeat) {
    const [lng, lat] = gpsFeat.geometry.coordinates;
    if (Number.isFinite(lng) && Number.isFinite(lat)) {
      return { center: [lng, lat], zoom: gpsFeat.properties.has_gps ? 12 : 4 };
    }
  }
  return { center: DEFAULT_CENTER, zoom: 4 };
}

export const FleetMapView: React.FC<FleetMapViewProps> = ({
  features,
  mapTileUrl = '',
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
  const featuresRef = useRef<FleetMapFeature[]>(features);
  const markersRef = useRef<maplibregl.Marker[]>([]);
  const lastCoordsKeyRef = useRef('');

  const [selectedId, setSelectedId] = useState<string>(features[0]?.properties.device_id ?? '');
  const [mapZoom, setMapZoom] = useState<number>(() => getInitialCenter(features).zoom);
  const [mapViewportTick, setMapViewportTick] = useState(0);
  const [screenshot, setScreenshot] = useState<{ image_b64: string; captured_at: string } | null>(null);
  const [streamingDevice, setStreamingDevice] = useState<{ id: string; name: string } | null>(null);
  const [latInput, setLatInput] = useState('45.4642');
  const [lngInput, setLngInput] = useState('9.1900');
  const [locLabel, setLocLabel] = useState('');
  const [otaChannel, setOtaChannel] = useState('stable');
  const [addrQuery, setAddrQuery] = useState('');
  const [listFilter, setListFilter] = useState('');
  const [deviceEvents, setDeviceEvents] = useState<AuditLog[]>([]);
  const [locating, setLocating] = useState(false);
  const [tilePanelOpen, setTilePanelOpen] = useState(false);
  const [tileInput, setTileInput] = useState(mapTileUrl);

  useEffect(() => {
    setTileInput(mapTileUrl);
  }, [mapTileUrl]);

  const effectiveTileUrl =
    (mapTileUrl || '').trim() || 'https://tile.openstreetmap.org/{z}/{x}/{y}.png';

  const selected = features.find((f) => f.properties.device_id === selectedId) || features[0] || null;
  const normalizedFilter = listFilter.trim().toLowerCase();
  const filteredFeatures = normalizedFilter
    ? features.filter((f) =>
        [f.properties.name, f.properties.location_label, f.properties.device_id, f.properties.os_type]
          .filter(Boolean)
          .some((v) => String(v).toLowerCase().includes(normalizedFilter))
      )
    : features;

  const flyToCoords = useCallback((map: maplibregl.Map | null, lng: number, lat: number, zoom = 13) => {
    if (!map || !Number.isFinite(lng) || !Number.isFinite(lat)) return;
    const maybeMap = map as unknown as {
      flyTo?: (opts: { center: [number, number]; zoom: number; duration?: number }) => void;
      setCenter?: (center: [number, number]) => void;
    };
    if (typeof maybeMap.flyTo === 'function') {
      maybeMap.flyTo({ center: [lng, lat], zoom, duration: 700 });
    } else if (typeof maybeMap.setCenter === 'function') {
      maybeMap.setCenter([lng, lat]);
    }
    setMapZoom(zoom);
  }, []);

  const fitToFleet = useCallback(
    (map: maplibregl.Map | null, list: FleetMapFeature[]) => {
      if (!map || list.length === 0) return;
      const valid = list.filter(
        (f) => Number.isFinite(f.geometry.coordinates[0]) && Number.isFinite(f.geometry.coordinates[1])
      );
      if (valid.length === 0) return;
      if (valid.length === 1) {
        const [lng, lat] = valid[0].geometry.coordinates;
        flyToCoords(map, lng, lat, valid[0].properties.has_gps ? 13 : 4);
        return;
      }
      const BoundsCtor = (maplibregl as unknown as { LngLatBounds?: new () => maplibregl.LngLatBounds }).LngLatBounds;
      const maybeMap = map as unknown as {
        fitBounds?: (bounds: maplibregl.LngLatBounds, opts: { padding: number; maxZoom: number }) => void;
      };
      if (typeof BoundsCtor === 'function' && typeof maybeMap.fitBounds === 'function') {
        const bounds = new BoundsCtor();
        for (const f of valid) {
          bounds.extend([f.geometry.coordinates[0], f.geometry.coordinates[1]]);
        }
        maybeMap.fitBounds(bounds, { padding: 70, maxZoom: 13 });
        return;
      }
      flyToCoords(map, valid[0].geometry.coordinates[0], valid[0].geometry.coordinates[1], 10);
    },
    [flyToCoords]
  );

  useEffect(() => {
    if (!selected) return;
    setLngInput(String(selected.geometry.coordinates[0]));
    setLatInput(String(selected.geometry.coordinates[1]));
    setLocLabel(selected.properties.location_label || '');
    setOtaChannel(selected.properties.ota_channel || 'stable');
  }, [
    selected?.properties.device_id,
    selected?.geometry.coordinates[0],
    selected?.geometry.coordinates[1],
    selected?.properties.location_label,
    selected?.properties.ota_channel,
  ]);

  useEffect(() => {
    if (!selected) return;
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
      const initial = getInitialCenter(featuresRef.current);
      map = new maplibregl.Map({
        container,
        style: {
          version: 8,
          sources: {
            osm: {
              type: 'raster',
              tiles: [effectiveTileUrl],
              tileSize: 256,
              attribution: '&copy; OpenStreetMap / Intranet Tiles',
            },
          },
          layers: [{ id: 'osm-tiles', type: 'raster', source: 'osm' }],
        },
        center: initial.center,
        zoom: initial.zoom,
      });

      const NavCtrl = (maplibregl as unknown as { NavigationControl?: new () => maplibregl.IControl })
        .NavigationControl;
      const maybeCtrlMap = map as unknown as { addControl?: (ctrl: maplibregl.IControl, pos?: string) => void };
      if (typeof NavCtrl === 'function' && typeof maybeCtrlMap.addControl === 'function') {
        maybeCtrlMap.addControl(new NavCtrl(), 'top-right');
      }

      const syncZoom = () => {
        const maybeGetZoom = (map as unknown as { getZoom?: () => number } | null)?.getZoom;
        if (typeof maybeGetZoom === 'function') {
          const z = maybeGetZoom.call(map);
          if (Number.isFinite(z)) {
            setMapZoom(Math.round(z * 2) / 2);
          }
        }
      };
      map.on('zoom', syncZoom);
      map.on('zoomend', syncZoom);
      map.on('moveend', () => setMapViewportTick((v) => v + 1));

      map.on('load', () => {
        if (!map) return;
        syncZoom();
        if (!lastCoordsKeyRef.current && featuresRef.current.length > 0) {
          lastCoordsKeyRef.current = featuresRef.current
            .map((f) => `${f.properties.device_id}:${f.geometry.coordinates[0]},${f.geometry.coordinates[1]}`)
            .join('|');
          fitToFleet(map, featuresRef.current);
        }
      });

      mapRef.current = map;
    } catch {
      // Fallback cleanly in headless/no-WebGL environments (e.g. jsdom tests)
    }

    return () => {
      markersRef.current.forEach((m) => m.remove());
      markersRef.current = [];
      map?.remove();
      mapRef.current = null;
    };
  }, [fitToFleet, effectiveTileUrl]);

  useEffect(() => {
    featuresRef.current = features;
    const map = mapRef.current;
    if (!map) return;

    markersRef.current.forEach((m) => m.remove());
    markersRef.current = [];

    const MarkerCtor = (maplibregl as unknown as {
      Marker?: new (opts?: { element?: HTMLElement; anchor?: string }) => maplibregl.Marker;
    }).Marker;
    if (typeof MarkerCtor === 'function') {
      const clusters = buildMapClusters(features, mapZoom);
      let viewportBounds: ViewportPixelBounds | undefined;
      const maybeGetBounds = (map as unknown as {
        getBounds?: () => { getWest: () => number; getEast: () => number; getNorth: () => number; getSouth: () => number };
      } | null)?.getBounds;
      if (typeof maybeGetBounds === 'function') {
        const b = maybeGetBounds.call(map);
        if (b) {
          const nw = projectToMercatorPx(b.getWest(), b.getNorth(), mapZoom);
          const se = projectToMercatorPx(b.getEast(), b.getSouth(), mapZoom);
          viewportBounds = { minX: nw.x, maxX: se.x, minY: nw.y, maxY: se.y };
        }
      }
      const placements = computeCalloutPlacements(clusters, mapZoom, viewportBounds);

      for (const cluster of clusters) {
        const isSel = cluster.items.some((f) => f.properties.device_id === selected?.properties.device_id);
        const showDetailLabel = cluster.items.length === 1 && mapZoom >= DETAIL_LABEL_ZOOM;

        let el: HTMLElement;
        if (showDetailLabel) {
          const single = cluster.items[0];
          const placement = placements.get(single.properties.device_id) ?? {
            dx: 24,
            dy: 0,
            align: 'left' as const,
          };
          el = createDeviceDetailElement(single, isSel, placement, () => {
            setSelectedId(single.properties.device_id);
            flyToCoords(mapRef.current, cluster.lng, cluster.lat, Math.max(mapZoom, 13));
          });
        } else {
          const badge = createClusterBadgeElement(cluster, isSel);
          badge.addEventListener('click', (ev) => {
            ev.stopPropagation();
            if (cluster.items.length === 1) {
              const single = cluster.items[0];
              setSelectedId(single.properties.device_id);
              flyToCoords(mapRef.current, cluster.lng, cluster.lat, 13);
            } else {
              const allIdentical = cluster.items.every(
                (f) =>
                  Math.abs(f.geometry.coordinates[0] - cluster.lng) < 1e-5 &&
                  Math.abs(f.geometry.coordinates[1] - cluster.lat) < 1e-5
              );
              if (allIdentical) {
                setSelectedId(cluster.items[0].properties.device_id);
                flyToCoords(mapRef.current, cluster.lng, cluster.lat, Math.min(mapZoom + 3, 15));
              } else {
                fitToFleet(mapRef.current, cluster.items);
              }
            }
          });
          el = badge;
        }

        const marker = new MarkerCtor({ element: el, anchor: 'center' })
          .setLngLat([cluster.lng, cluster.lat])
          .addTo(map);
        markersRef.current.push(marker);
      }
    }

    const coordsKey = features
      .map((f) => `${f.properties.device_id}:${f.geometry.coordinates[0]},${f.geometry.coordinates[1]}`)
      .join('|');
    if (features.length > 0 && coordsKey !== lastCoordsKeyRef.current) {
      lastCoordsKeyRef.current = coordsKey;
      fitToFleet(map, features);
    }
  }, [features, selected?.properties.device_id, mapZoom, mapViewportTick, fitToFleet, flyToCoords]);

  const colorBadge = (c: 'green' | 'yellow' | 'red') =>
    c === 'green'
      ? 'bg-emerald-500/20 text-emerald-300 border-emerald-500/40'
      : c === 'yellow'
      ? 'bg-amber-500/20 text-amber-300 border-amber-500/40'
      : 'bg-rose-500/20 text-rose-300 border-rose-500/40';

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <h2 className="text-lg font-bold text-white flex items-center gap-2">
          <MapPin className="w-5 h-5 text-indigo-400" />
          {t('map.title')}
        </h2>
        <div className="flex flex-wrap items-center gap-3 text-xs">
          <span className="inline-flex items-center gap-1 text-emerald-300">
            <span className="w-2.5 h-2.5 rounded-full bg-emerald-400" /> Tutti online
          </span>
          <span className="inline-flex items-center gap-1 text-orange-300">
            <span className="w-2.5 h-2.5 rounded-full bg-orange-400" /> Warning / Alcuni offline
          </span>
          <span className="inline-flex items-center gap-1 text-rose-300">
            <span className="w-2.5 h-2.5 rounded-full bg-rose-400" /> Tutti offline / Tamper
          </span>
          <button
            type="button"
            onClick={() => setTilePanelOpen((v) => !v)}
            className="inline-flex items-center gap-1.5 rounded-lg border border-slate-700 bg-slate-900 hover:border-indigo-500 px-2.5 py-1 text-xs font-semibold text-slate-200"
          >
            Tile Server
            <span className="rounded bg-slate-800 px-1.5 py-0.5 text-[10px] text-indigo-300">
              {(mapTileUrl || '').trim() ? 'Intranet' : 'OSM'}
            </span>
          </button>
          {features.length > 0 && (
            <button
              type="button"
              onClick={() => fitToFleet(mapRef.current, features)}
              className="inline-flex items-center gap-1 rounded-lg border border-slate-700 bg-slate-900 hover:border-indigo-500 px-2.5 py-1 text-xs font-semibold text-slate-200"
            >
              <Crosshair className="w-3.5 h-3.5 text-indigo-400" />
              Centra Flotta
            </button>
          )}
        </div>
      </div>

      {tilePanelOpen && (
        <div className="rounded-xl border border-slate-800 bg-slate-900/80 p-3 flex flex-wrap items-center gap-2 text-xs">
          <input
            type="url"
            aria-label="URL Tile Server Intranet"
            placeholder="https://tiles.intranet.local/{z}/{x}/{y}.png"
            value={tileInput}
            onChange={(e) => setTileInput(e.target.value)}
            className="flex-1 min-w-[260px] rounded-lg border border-slate-700 bg-slate-950 px-3 py-1.5 text-white font-mono"
          />
          <button
            type="button"
            onClick={async () => {
              await api.updateWorkspace({ map_tile_url: tileInput.trim() });
              await onRefresh();
              onNotify(
                tileInput.trim()
                  ? 'Tile Server Intranet salvato'
                  : 'Ripristinato OpenStreetMap predefinito'
              );
            }}
            className="rounded-lg bg-indigo-600 hover:bg-indigo-500 px-3 py-1.5 font-semibold text-white"
          >
            Salva Tile URL
          </button>
          {(mapTileUrl || '').trim() && (
            <button
              type="button"
              onClick={async () => {
                setTileInput('');
                await api.updateWorkspace({ map_tile_url: '' });
                await onRefresh();
                onNotify('Ripristinato OpenStreetMap predefinito');
              }}
              className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-1.5 text-slate-300"
            >
              Ripristina OSM
            </button>
          )}
        </div>
      )}

      {/* Top Row: Panoramic Map + Scrollable Fleet Device List on Right */}
      <div className="grid grid-cols-1 xl:grid-cols-[minmax(0,1fr)_320px] gap-4">
        <div
          ref={mapContainerRef}
          data-testid="fleet-map-container"
          className="w-full h-[460px] lg:h-[520px] rounded-xl border border-slate-800 bg-slate-900 overflow-hidden"
        />

        <div
          data-testid="fleet-device-list"
          className="rounded-xl border border-slate-800 bg-slate-900/80 p-3 flex flex-col gap-2.5 xl:h-[520px]"
        >
          <div className="flex items-center justify-between gap-2">
            <h3 className="text-xs font-semibold uppercase tracking-wider text-slate-300">
              Schermi ({filteredFeatures.length})
            </h3>
            {listFilter && (
              <button
                type="button"
                onClick={() => setListFilter('')}
                className="text-[11px] text-indigo-400 hover:text-indigo-300"
              >
                Reset
              </button>
            )}
          </div>

          <div className="relative">
            <Search className="w-3.5 h-3.5 text-slate-500 absolute left-2.5 top-1/2 -translate-y-1/2 pointer-events-none" />
            <input
              type="text"
              aria-label="Filtra schermi"
              value={listFilter}
              onChange={(e) => setListFilter(e.target.value)}
              placeholder="Filtra per nome o luogo..."
              className="w-full rounded-lg border border-slate-700 bg-slate-950 pl-8 pr-2.5 py-1.5 text-xs text-white placeholder:text-slate-500"
            />
          </div>

          <div className="flex-1 overflow-y-auto space-y-2 pr-0.5">
            {filteredFeatures.length === 0 ? (
              <p className="text-xs text-slate-500 py-4 text-center">
                Nessuno schermo trovato.
              </p>
            ) : (
              filteredFeatures.map((f) => {
                const isSel = selected?.properties.device_id === f.properties.device_id;
                const dotClass =
                  f.properties.health_color === 'green'
                    ? 'bg-emerald-400'
                    : f.properties.health_color === 'yellow'
                    ? 'bg-amber-400'
                    : 'bg-rose-400';
                return (
                  <button
                    key={f.properties.device_id}
                    type="button"
                    onClick={() => {
                      setSelectedId(f.properties.device_id);
                      flyToCoords(
                        mapRef.current,
                        f.geometry.coordinates[0],
                        f.geometry.coordinates[1],
                        13
                      );
                    }}
                    className={`w-full flex items-center justify-between gap-2 rounded-xl border p-2.5 text-left transition ${
                      isSel
                        ? 'border-indigo-500 bg-indigo-500/15'
                        : 'border-slate-800 bg-slate-950/60 hover:border-slate-700'
                    }`}
                  >
                    <div className="min-w-0 flex items-start gap-2">
                      <span className={`w-2.5 h-2.5 rounded-full mt-1 shrink-0 ${dotClass}`} />
                      <div className="min-w-0">
                        <div className="font-semibold text-xs text-white truncate">
                          {f.properties.name}
                        </div>
                        <div className="text-[11px] text-slate-400 truncate">
                          {f.properties.location_label || 'GPS predefinito'} • {f.properties.os_type}
                        </div>
                      </div>
                    </div>
                    <span
                      className={`rounded-full border px-2 py-0.5 text-[10px] font-bold uppercase shrink-0 ${colorBadge(
                        f.properties.health_color
                      )}`}
                    >
                      {f.properties.health_color}
                    </span>
                  </button>
                );
              })
            )}
          </div>
        </div>
      </div>

      {/* Horizontal Device Details & Controls Below Map */}
      <div
        data-testid="fleet-device-details"
        className="rounded-xl border border-slate-800 bg-slate-900/80 p-4 sm:p-5 space-y-4"
      >
        {selected ? (
          <>
            <div className="flex flex-wrap items-center justify-between gap-3 pb-3 border-b border-slate-800">
              <div className="flex flex-wrap items-center gap-2.5">
                <h3 className="font-bold text-white text-base">{selected.properties.name}</h3>
                <span className="text-xs text-slate-400 font-mono">{selected.properties.device_id}</span>
                <span
                  className={`rounded-full border px-2 py-0.5 text-[10px] font-bold uppercase ${colorBadge(
                    selected.properties.health_color
                  )}`}
                >
                  {selected.properties.status}
                </span>
                <span className="text-[11px] font-mono text-slate-400">
                  {selected.geometry.coordinates[1].toFixed(4)}, {selected.geometry.coordinates[0].toFixed(4)}
                </span>
              </div>

              <button
                type="button"
                onClick={() =>
                  flyToCoords(
                    mapRef.current,
                    selected.geometry.coordinates[0],
                    selected.geometry.coordinates[1],
                    14
                  )
                }
                className="inline-flex items-center gap-1.5 rounded-lg border border-slate-700 bg-slate-950 hover:border-indigo-500 px-3 py-1.5 text-xs font-semibold text-slate-200"
              >
                <Crosshair className="w-3.5 h-3.5 text-indigo-400" />
                Centra sulla mappa
              </button>
            </div>

            <div className="grid grid-cols-1 md:grid-cols-2 xl:grid-cols-3 gap-4">
              {/* Column 1: Live Preview, Streaming & Quick Actions */}
              <div className="space-y-3">
                {canPreview ? (
                  <div className="rounded-lg border border-slate-800 bg-slate-950 p-3 space-y-2.5">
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
                                  className="block max-h-40 max-w-full w-auto h-auto"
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
                    <div className="grid grid-cols-2 gap-2">
                      <button
                        onClick={async () => {
                          await api.requestScreenshot(selected.properties.device_id);
                          onNotify('Richiesta screenshot inviata via WebSocket');
                        }}
                        className="inline-flex items-center justify-center gap-1.5 rounded-lg bg-slate-800 hover:bg-slate-700 py-1.5 px-2 text-xs font-semibold text-white"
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
                          className="inline-flex items-center justify-center gap-1.5 rounded-lg bg-emerald-600/20 hover:bg-emerald-600/30 border border-emerald-500/40 py-1.5 px-2 text-xs font-semibold text-emerald-300"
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
                    <RotateCcw className="w-3.5 h-3.5" /> {t('console.reboot')}
                  </button>
                  <button
                    type="button"
                    onClick={async () => {
                      const res = await api.sendDeviceCommand(selected.properties.device_id, 'display_on');
                      onNotify(res?.message || t('adv.eco.applied'));
                    }}
                    className="rounded-lg border border-emerald-500/40 bg-emerald-500/10 hover:bg-emerald-500/20 py-1.5 text-xs font-semibold text-emerald-300"
                  >
                    {t('console.devices.screenOn')}
                  </button>
                  <button
                    type="button"
                    onClick={async () => {
                      const res = await api.sendDeviceCommand(selected.properties.device_id, 'display_off');
                      onNotify(res?.message || t('adv.eco.applied'));
                    }}
                    className="rounded-lg border border-rose-500/40 bg-rose-500/10 hover:bg-rose-500/20 py-1.5 text-xs font-semibold text-rose-300"
                  >
                    {t('console.devices.screenOff')}
                  </button>
                </div>
              </div>

              {/* Column 2: Telemetry, Quick Override & Event Logs */}
              <div className="space-y-3">
                <div className="rounded-lg border border-slate-800 bg-slate-950/60 p-3 space-y-2 text-xs">
                  <div className="font-semibold text-slate-300">Telemetria Hardware</div>
                  <div className="grid grid-cols-2 gap-1.5 font-mono text-[11px] text-slate-400">
                    {selected.properties.template_id && (
                      <div className="col-span-2 text-slate-200 truncate">
                        Template in onda: {selected.properties.template_id}
                      </div>
                    )}
                    <div>CPU: {(selected.properties.telemetry?.cpu_percent ?? 0).toFixed(1)}%</div>
                    <div>RAM libera: {selected.properties.telemetry?.memory_free_mb ?? 0} MB</div>
                    <div>Disco libero: {selected.properties.telemetry?.disk_free_mb ?? 0} MB</div>
                    <div>Temp SoC: {selected.properties.telemetry?.soc_temp_c ?? 0}°C</div>
                    <div>Latenza: {selected.properties.telemetry?.net_latency_ms ?? 0} ms</div>
                    <div>Drift NTP: {selected.properties.telemetry?.ntp_offset_ms ?? 0} ms</div>
                    {selected.properties.telemetry?.uptime_sec !== undefined && (
                      <div>Uptime: {Math.floor((selected.properties.telemetry.uptime_sec ?? 0) / 60)}m</div>
                    )}
                    {selected.properties.telemetry?.app_version && (
                      <div>App: v{selected.properties.telemetry.app_version}</div>
                    )}
                    {selected.properties.telemetry?.timezone_name && (
                      <div>Fuso: {selected.properties.telemetry.timezone_name}</div>
                    )}
                    {(selected.properties.telemetry?.total_assets !== undefined ||
                      selected.properties.telemetry?.cache_status) && (
                      <div>
                        Cache: {selected.properties.telemetry?.cached_assets ?? 0}/
                        {selected.properties.telemetry?.total_assets ?? 0} (
                        {selected.properties.telemetry?.cache_status || 'unknown'})
                      </div>
                    )}
                    {selected.properties.telemetry?.decode_errors !== undefined && (
                      <div
                        className={
                          selected.properties.telemetry.decode_errors > 0
                            ? 'text-amber-300 font-semibold'
                            : undefined
                        }
                      >
                        Errori decodifica: {selected.properties.telemetry.decode_errors}
                      </div>
                    )}
                  </div>
                  {selected.properties.telemetry?.last_decode_error && (
                    <div className="text-[11px] text-amber-300 break-all">
                      Ultimo errore: {selected.properties.telemetry.last_decode_error}
                    </div>
                  )}
                  {selected.properties.warnings?.length > 0 && (
                    <div className="text-[11px] text-amber-300 font-semibold">
                      Avvisi: {selected.properties.warnings.join(', ')}
                    </div>
                  )}
                  <div key={selected.properties.device_id} className="space-y-1.5 pt-2 border-t border-slate-800/80">
                    <div className="text-[11px] font-semibold text-amber-300">
                      Override Rapido Immediato
                    </div>
                    <div className="grid grid-cols-2 gap-1.5 text-[11px]">
                      <input
                        aria-label="Titolo Override Rapido"
                        placeholder="Titolo override"
                        defaultValue="Avviso Rapido"
                        id={`qov-title-${selected.properties.device_id}`}
                        className="rounded border border-slate-700 bg-slate-900 px-2 py-1 text-white"
                      />
                      <select
                        aria-label="Priorità Override Rapido"
                        defaultValue="2"
                        id={`qov-prio-${selected.properties.device_id}`}
                        className="rounded border border-slate-700 bg-slate-900 px-2 py-1 text-white"
                      >
                        <option value="1">P1 — Emergenza</option>
                        <option value="2">P2 — Trigger Esterno</option>
                        <option value="3">P3 — Slot Zona</option>
                      </select>
                      <input
                        aria-label="Contenuto o URL Override Rapido"
                        placeholder="URL o testo (es. https://...)"
                        id={`qov-url-${selected.properties.device_id}`}
                        className="rounded border border-slate-700 bg-slate-900 px-2 py-1 text-white"
                      />
                      <input
                        aria-label="Durata Override Minuti"
                        type="number"
                        min={1}
                        max={1440}
                        defaultValue={15}
                        id={`qov-min-${selected.properties.device_id}`}
                        className="rounded border border-slate-700 bg-slate-900 px-2 py-1 text-white"
                      />
                    </div>
                    <button
                      type="button"
                      onClick={async () => {
                        const devId = selected.properties.device_id;
                        const titleEl = document.getElementById(`qov-title-${devId}`) as HTMLInputElement | null;
                        const prioEl = document.getElementById(`qov-prio-${devId}`) as HTMLSelectElement | null;
                        const urlEl = document.getElementById(`qov-url-${devId}`) as HTMLInputElement | null;
                        const minEl = document.getElementById(`qov-min-${devId}`) as HTMLInputElement | null;
                        const prio = Number(prioEl?.value || '2') || 2;
                        const rawTarget = (urlEl?.value || '').trim();
                        const mins = Math.max(1, Number(minEl?.value || '15') || 15);
                        const startMs = Date.now();
                        const endMs = startMs + mins * 60 * 1000;
                        const isEmergency = prio === 1;
                        const resolvedUrl =
                          isEmergency && !rawTarget.startsWith('emergency://')
                            ? `emergency://warning?body=${encodeURIComponent(rawTarget || titleEl?.value || 'Avviso urgente')}`
                            : rawTarget || 'https://whysignage.local/override';
                        await api.createOverride({
                          name: (titleEl?.value || '').trim() || `Override Rapido ${selected.properties.name}`,
                          zone_id: isEmergency ? '*' : 'main',
                          target_device_ids: [devId],
                          media_type: isEmergency ? 'emergency' : 'web',
                          url: resolvedUrl,
                          start_time_utc: new Date(startMs).toISOString(),
                          end_time_utc: new Date(endMs).toISOString(),
                          priority: prio,
                          enabled: true,
                        });
                        onNotify(`Override P${prio} immediato (${mins}m) inviato a ${selected.properties.name}`);
                        await onRefresh();
                      }}
                      className="w-full rounded-lg bg-amber-600/20 hover:bg-amber-600/30 border border-amber-500/40 py-1.5 text-xs font-semibold text-amber-300"
                    >
                      Attiva Override Immediato
                    </button>
                  </div>
                </div>

                <div className="rounded-lg border border-slate-800 bg-slate-950/60 p-3 space-y-1.5 text-xs">
                  <div className="font-semibold text-slate-300">Log Errori &amp; Eventi Recenti</div>
                  {deviceEvents.length === 0 ? (
                    <p className="text-[11px] text-slate-500">Nessun evento recente registrato.</p>
                  ) : (
                    <div className="space-y-1 max-h-32 overflow-y-auto">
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
              </div>

              {/* Column 3: GPS & OTA Channel */}
              <div className="rounded-lg border border-slate-800 bg-slate-950/60 p-3 space-y-2.5 text-xs">
                <div className="font-semibold text-slate-300">Posizione GPS &amp; Canale OTA</div>
                <div className="space-y-1">
                  <button
                    type="button"
                    disabled={locating}
                    onClick={async () => {
                      setLocating(true);
                      try {
                        const res = await api.sendDeviceCommand(
                          selected.properties.device_id,
                          'locate_device'
                        );
                        onNotify(
                          res?.message ||
                            'Richiesta geolocalizzazione inviata al display'
                        );
                      } finally {
                        setLocating(false);
                      }
                    }}
                    className="w-full inline-flex items-center justify-center gap-1.5 rounded-lg border border-sky-500/40 bg-sky-500/10 hover:bg-sky-500/20 disabled:opacity-50 py-1.5 px-2.5 text-xs font-semibold text-sky-300 transition-colors"
                  >
                    <Crosshair className="w-3.5 h-3.5" />
                    {locating ? 'Rilevamento in corso...' : 'Rileva posizione dal display'}
                  </button>
                  <p className="text-[11px] text-slate-500 leading-snug">
                    Aggiornamento automatico solo al primo avvio (se preciso ≤ 150m) e poi solo su richiesta da qui.
                  </p>
                </div>
                <div className="flex gap-1.5">
                  <input
                    aria-label="Cerca Indirizzo Geocoding"
                    placeholder="Cerca indirizzo (es. Duomo Milano)"
                    value={addrQuery}
                    onChange={(e) => setAddrQuery(e.target.value)}
                    className="flex-1 rounded bg-slate-950 border border-slate-700 px-2 py-1.5 text-white"
                  />
                  <button
                    type="button"
                    onClick={async () => {
                      if (!addrQuery.trim()) return;
                      const res = await api.geocodeAddress(addrQuery.trim());
                      setLatInput(String(res.lat));
                      setLngInput(String(res.lng));
                      setLocLabel(res.display_name || addrQuery.trim());
                      flyToCoords(mapRef.current, res.lng, res.lat, 14);
                      onNotify(`Coordinate trovate: ${res.lat.toFixed(4)}, ${res.lng.toFixed(4)}`);
                    }}
                    className="rounded bg-slate-800 hover:bg-slate-700 px-3 py-1.5 font-semibold text-slate-200"
                  >
                    Cerca
                  </button>
                </div>
                <div className="grid grid-cols-2 gap-2">
                  <div>
                    <label htmlFor="fleet-lat-input" className="text-slate-400">Latitudine</label>
                    <input
                      id="fleet-lat-input"
                      aria-label="Latitudine"
                      value={latInput}
                      onChange={(e) => setLatInput(e.target.value)}
                      className="w-full mt-0.5 rounded bg-slate-950 border border-slate-700 px-2 py-1 text-white"
                    />
                  </div>
                  <div>
                    <label htmlFor="fleet-lng-input" className="text-slate-400">Longitudine</label>
                    <input
                      id="fleet-lng-input"
                      aria-label="Longitudine"
                      value={lngInput}
                      onChange={(e) => setLngInput(e.target.value)}
                      className="w-full mt-0.5 rounded bg-slate-950 border border-slate-700 px-2 py-1 text-white"
                    />
                  </div>
                </div>
                <input
                  aria-label="Etichetta luogo"
                  placeholder="Etichetta luogo (es. Milano Duomo)"
                  value={locLabel}
                  onChange={(e) => setLocLabel(e.target.value)}
                  className="w-full rounded bg-slate-950 border border-slate-700 px-2 py-1.5 text-white"
                />
                <select
                  aria-label="Canale OTA"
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
                    const latNum = Number(latInput);
                    const lngNum = Number(lngInput);
                    await api.updateDeviceLocation(selected.properties.device_id, {
                      lat: latNum,
                      lng: lngNum,
                      location_label: locLabel,
                      ota_channel: otaChannel,
                    });
                    flyToCoords(mapRef.current, lngNum, latNum, 14);
                    await onRefresh();
                    onNotify('Posizione GPS e canale OTA salvati');
                  }}
                  className="w-full inline-flex items-center justify-center gap-1.5 rounded-lg bg-indigo-600 hover:bg-indigo-500 py-2 font-semibold text-white"
                >
                  <Save className="w-3.5 h-3.5" />
                  {t('map.saveLocation')}
                </button>
              </div>
            </div>
          </>
        ) : (
          <p className="text-xs text-slate-400">Nessun dispositivo approvato disponibile sulla mappa.</p>
        )}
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
