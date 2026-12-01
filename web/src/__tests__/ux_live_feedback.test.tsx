import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { api } from '../api';
import { DevicesView } from '../components/DevicesView';
import { EasyModeView } from '../components/EasyModeView';
import {
  buildMapClusters,
  computeCalloutPlacements,
  DETAIL_LABEL_ZOOM,
  FleetMapView,
} from '../components/FleetMapView';
import { LiveScreenModal } from '../components/LiveScreenModal';
import { MediaView } from '../components/MediaView';
import { PlaylistsView } from '../components/PlaylistsView';
import { I18nProvider } from '../i18n';
import { THEME_STORAGE_KEY, ThemeProvider, ThemeSwitcher } from '../theme';
import type { Device, FleetMapFeature, MediaAsset, Playlist } from '../types';

const { mapCtorSpy, markerSetLngLatSpy, markerAddToSpy, markerElements } = vi.hoisted(() => ({
  mapCtorSpy: vi.fn(),
  markerSetLngLatSpy: vi.fn(),
  markerAddToSpy: vi.fn(),
  markerElements: [] as HTMLElement[],
}));

vi.mock('maplibre-gl', () => ({
  Map: vi.fn(function (opts: { zoom?: number } | undefined) {
    mapCtorSpy(opts);
    return {
      on: vi.fn(),
      remove: vi.fn(),
      addSource: vi.fn(),
      addLayer: vi.fn(),
      getSource: vi.fn(),
      getZoom: vi.fn(() => opts?.zoom ?? 4),
      flyTo: vi.fn(),
      fitBounds: vi.fn(),
      addControl: vi.fn(),
    };
  }),
  Marker: vi.fn(function (opts?: { element?: HTMLElement }) {
    if (opts?.element) markerElements.push(opts.element);
    const inst = {
      setLngLat: (...args: unknown[]) => {
        markerSetLngLatSpy(...args);
        return inst;
      },
      addTo: (...args: unknown[]) => {
        markerAddToSpy(...args);
        return inst;
      },
      remove: vi.fn(),
    };
    return inst;
  }),
  NavigationControl: vi.fn(),
  LngLatBounds: vi.fn(function () {
    return { extend: vi.fn().mockReturnThis() };
  }),
}));

vi.mock('../api', async () => {
  const actual = await vi.importActual<typeof import('../api')>('../api');
  return {
    ...actual,
    api: {
      ...actual.api,
      updatePlaylist: vi.fn().mockResolvedValue({ id: 'pl-edit' }),
      createPlaylist: vi.fn().mockResolvedValue({ id: 'pl-new' }),
      updateMedia: vi.fn().mockResolvedValue({ id: 'med-1' }),
      updateWorkspace: vi.fn().mockResolvedValue({ id: 'ws-1', kiosk_password_set: true }),
      createGroup: vi.fn().mockResolvedValue({ id: 'grp-new', name: 'Vetrine', kiosk_password_set: false }),
      updateGroup: vi.fn().mockResolvedValue({ id: 'grp-1', name: 'Lobby', kiosk_password_set: true }),
      deleteGroup: vi.fn().mockResolvedValue(undefined),
      patchDevice: vi.fn().mockResolvedValue({ id: 'dev-1', group_id: 'grp-1' }),
      sendDeviceCommand: vi.fn().mockResolvedValue({
        device_id: 'dev-1',
        action: 'check_ota',
        ota_available: false,
        message: 'Nessun aggiornamento OTA caricato per darwin (canale stable).',
      }),
      getDeviceConfig: vi.fn().mockResolvedValue({
        device_id: 'dev-1',
        rotation_degrees: 0,
        master_volume: 100,
        bandwidth_kbps: 0,
        screenshot_interval_sec: 300,
        fullscreen: false,
        always_on_top: false,
        kiosk_mode: false,
      }),
      updateDeviceConfig: vi.fn().mockResolvedValue({
        device_id: 'dev-1',
        rotation_degrees: 0,
        master_volume: 100,
        bandwidth_kbps: 0,
        screenshot_interval_sec: 300,
        fullscreen: true,
        always_on_top: true,
        kiosk_mode: true,
      }),
      getDevicePowerSchedule: vi.fn().mockResolvedValue({
        on_hhmm: '08:00',
        off_hhmm: '20:00',
        days: [1, 2, 3, 4, 5],
        enabled: false,
      }),
      updateDevicePowerSchedule: vi.fn().mockResolvedValue({}),
      requestScreenshot: vi.fn().mockResolvedValue({ device_id: 'dev-1', dispatched_ws: true }),
      getScreenshot: vi.fn().mockResolvedValue({
        device_id: 'dev-1',
        image_b64: 'AAAA',
        captured_at: '2026-11-26T18:00:00Z',
      }),
    },
  };
});

describe('UX live fixes verification', () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  it('renders Totem Verticale (9:16) with portrait orientation frame in EasyModeView', () => {
    render(
      <EasyModeView
        devices={[]}
        media={[]}
        onRefresh={vi.fn().mockResolvedValue(undefined)}
        onNotify={vi.fn()}
      />
    );
    const portraitBox = document.querySelector('[data-orientation="portrait"]');
    expect(portraitBox).toBeTruthy();
    expect(portraitBox?.className).toContain('aspect-[9/16]');
    expect(screen.getByText('Verticale 9:16')).toBeInTheDocument();
  });

  it('edits an existing playlist duration & order and submits updatePlaylist in PlaylistsView', async () => {
    const media: MediaAsset[] = [
      {
        id: 'med-1',
        workspace_id: 'ws-1',
        filename: 'slide1.jpg',
        mime_type: 'image/jpeg',
        size_bytes: 100,
        duration_ms: 10000,
        sha256_hash: 'aaa',
        created_at: '2026-11-26T18:00:00Z',
      },
      {
        id: 'med-2',
        workspace_id: 'ws-1',
        filename: 'slide2.jpg',
        mime_type: 'image/jpeg',
        size_bytes: 100,
        duration_ms: 10000,
        sha256_hash: 'bbb',
        created_at: '2026-11-26T18:00:00Z',
      },
    ];
    const playlists: Playlist[] = [
      {
        id: 'pl-edit',
        workspace_id: 'ws-1',
        name: 'Promo Store',
        sync_enabled: false,
        epoch_anchor_ms: 1767225600000,
        items: [
          { id: 'i1', media_id: 'med-1', type: 'image', duration_ms: 10000, order: 0 },
          { id: 'i2', media_id: 'med-2', type: 'image', duration_ms: 10000, order: 1 },
        ],
        created_at: '2026-11-26T18:00:00Z',
        updated_at: '2026-11-26T18:00:00Z',
      },
    ];

    render(
      <PlaylistsView
        playlists={playlists}
        media={media}
        onRefresh={vi.fn().mockResolvedValue(undefined)}
        onNotify={vi.fn()}
      />
    );

    fireEvent.click(screen.getByText('Modifica'));
    expect(screen.getByText('Modifica Playlist')).toBeInTheDocument();
    expect(screen.getByText('Libreria Media (Aggiungi a Playlist)')).toBeInTheDocument();

    fireEvent.change(screen.getByLabelText('Durata secondi elemento 1'), {
      target: { value: '25' },
    });
    fireEvent.click(screen.getByLabelText('Sposta giu elemento 1'));
    fireEvent.click(screen.getByText('Salva Modifiche'));

    await waitFor(() =>
      expect(api.updatePlaylist).toHaveBeenCalledWith(
        'pl-edit',
        expect.objectContaining({
          name: 'Promo Store',
          items: [
            expect.objectContaining({ id: 'i2', order: 0 }),
            expect.objectContaining({ id: 'i1', duration_ms: 25000, order: 1 }),
          ],
        })
      )
    );
  });

  it('updates sync_enabled and applies transition changes to all existing items and per-item overrides on edit', async () => {
    const playlists: Playlist[] = [
      {
        id: 'pl-sync-edit',
        workspace_id: 'ws-1',
        name: 'Dual Monitor Promo',
        sync_enabled: false,
        epoch_anchor_ms: 1767225600000,
        items: [
          { id: 'it-1', media_id: 'med-1', type: 'image', duration_ms: 5000, order: 0 },
          { id: 'it-2', media_id: 'med-2', type: 'image', duration_ms: 5000, order: 1 },
        ],
        created_at: '2026-11-26T18:00:00Z',
        updated_at: '2026-11-26T18:00:00Z',
      },
    ];

    render(
      <PlaylistsView
        playlists={playlists}
        media={[]}
        onRefresh={vi.fn().mockResolvedValue(undefined)}
        onNotify={vi.fn()}
      />
    );

    fireEvent.click(screen.getByText('Modifica'));

    const syncCheckbox = screen.getByRole('checkbox');
    fireEvent.click(syncCheckbox);

    fireEvent.change(screen.getByLabelText('Transizione Elemento'), {
      target: { value: 'slide' },
    });
    fireEvent.change(screen.getByLabelText('Transizione elemento 2'), {
      target: { value: 'none' },
    });

    fireEvent.click(screen.getByText('Salva Modifiche'));

    await waitFor(() =>
      expect(api.updatePlaylist).toHaveBeenCalledWith(
        'pl-sync-edit',
        expect.objectContaining({
          name: 'Dual Monitor Promo',
          sync_enabled: true,
          items: [
            expect.objectContaining({ id: 'it-1', order: 0, transition: 'slide' }),
            expect.objectContaining({ id: 'it-2', order: 1, transition: 'none' }),
          ],
        })
      )
    );
  });

  it('shows physical screen bezel, power schedule clarification, and server message for OTA check', async () => {
    const onNotify = vi.fn();
    const dev: Device = {
      id: 'dev-1',
      workspace_id: 'ws-1',
      name: 'Mac Display',
      hostname: 'mac.local',
      os_type: 'darwin',
      resolution: '1920x1080',
      app_version: '1.6.0',
      pairing_status: 'approved',
      pub_ed25519: 'PUB',
      status: 'online',
      telemetry_json: '{}',
      created_at: '2026-11-26T18:00:00Z',
    };

    render(
      <DevicesView
        workspace={null}
        devices={[dev]}
        groups={[]}
        templates={[]}
        tokens={[]}
        liveScreenshots={{
          'dev-1': {
            device_id: 'dev-1',
            image_b64: 'AAAA',
            captured_at: '2026-11-26T18:00:00Z',
          },
        }}
        onRefresh={vi.fn().mockResolvedValue(undefined)}
        onNotify={onNotify}
      />
    );

    expect(screen.getByTestId('screen-bezel-frame')).toBeInTheDocument();
    fireEvent.click(screen.getByText('Config Remota'));
    await waitFor(() =>
      expect(screen.getByText(/Controllo del solo schermo/)).toBeInTheDocument()
    );

    fireEvent.click(screen.getByText('Verifica OTA'));
    await waitFor(() =>
      expect(onNotify).toHaveBeenCalledWith(
        'Nessun aggiornamento OTA caricato per darwin (canale stable).'
      )
    );
  });

  it('renders tight physical bezel around live stream frame in LiveScreenModal', () => {
    render(
      <LiveScreenModal
        deviceId="dev-1"
        deviceName="Mac Display"
        liveFrame={{
          device_id: 'dev-1',
          stream_id: 's1',
          seq: 1,
          captured_at: '2026-11-26T18:00:00Z',
          frame_b64: 'AAAA',
        }}
        onClose={vi.fn()}
        onNotify={vi.fn()}
      />
    );
    expect(screen.getByTestId('live-screen-bezel')).toBeInTheDocument();
    expect(screen.getByText('Bordo fisico schermo')).toBeInTheDocument();
  });

  it('centers FleetMapView on saved device coordinates, adds DOM marker, and renders details below map', () => {
    const features: FleetMapFeature[] = [
      {
        type: 'Feature',
        geometry: { type: 'Point', coordinates: [-16.408584, 28.3173463] },
        properties: {
          device_id: 'dev-tenerife',
          name: 'MacBook Display',
          os_type: 'darwin',
          status: 'online',
          health_color: 'green',
          warnings: [],
          location_label: 'Avenida de Santa Cruz, Güímar',
          has_gps: true,
          ota_channel: 'stable',
          template_id: 'tpl-1',
          last_heartbeat: '',
          last_screenshot_at: '',
          telemetry: { cpu_percent: 10, memory_free_mb: 2048 },
        },
      },
    ];

    render(
      <I18nProvider>
        <FleetMapView
          features={features}
          canPreview={false}
          canStream={false}
          onRefresh={vi.fn().mockResolvedValue(undefined)}
          onNotify={vi.fn()}
        />
      </I18nProvider>
    );

    expect(screen.getByTestId('fleet-map-container')).toBeInTheDocument();
    expect(screen.getByTestId('fleet-device-list')).toBeInTheDocument();
    expect(screen.getByTestId('fleet-device-details')).toBeInTheDocument();
    expect(mapCtorSpy).toHaveBeenCalledWith(
      expect.objectContaining({
        center: [-16.408584, 28.3173463],
        zoom: 12,
      })
    );
    expect(markerSetLngLatSpy).toHaveBeenCalledWith([-16.408584, 28.3173463]);
    expect(markerAddToSpy).toHaveBeenCalled();

    fireEvent.change(screen.getByLabelText('Filtra schermi'), {
      target: { value: 'inesistente' },
    });
    expect(screen.getByText('Nessuno schermo trovato.')).toBeInTheDocument();
  });

  it('groups nearby devices into numbered cluster badges when zoomed out and shows detail names when zoomed in', () => {
    markerElements.length = 0;
    const nearby: FleetMapFeature[] = [
      {
        type: 'Feature',
        geometry: { type: 'Point', coordinates: [-16.408584, 28.3173463] },
        properties: {
          device_id: 'dev-1',
          name: 'Display Nord',
          os_type: 'darwin',
          status: 'online',
          health_color: 'green',
          warnings: [],
          location_label: 'Güímar',
          has_gps: true,
          ota_channel: 'stable',
          template_id: 'tpl-1',
          last_heartbeat: '',
          last_screenshot_at: '',
          telemetry: {},
        },
      },
      {
        type: 'Feature',
        geometry: { type: 'Point', coordinates: [-16.409, 28.318] },
        properties: {
          device_id: 'dev-2',
          name: 'Display Sud',
          os_type: 'linux',
          status: 'offline',
          health_color: 'red',
          warnings: [],
          location_label: 'Güímar',
          has_gps: true,
          ota_channel: 'stable',
          template_id: 'tpl-1',
          last_heartbeat: '',
          last_screenshot_at: '',
          telemetry: {},
        },
      },
    ];

    const clusteredMixed = buildMapClusters(nearby, 6);
    expect(clusteredMixed).toHaveLength(1);
    expect(clusteredMixed[0].items).toHaveLength(2);
    expect(clusteredMixed[0].healthColor).toBe('orange');

    const allOnline = buildMapClusters(
      nearby.map((f) => ({ ...f, properties: { ...f.properties, health_color: 'green', status: 'online' } })),
      6
    );
    expect(allOnline[0].healthColor).toBe('green');

    const allOffline = buildMapClusters(
      nearby.map((f) => ({ ...f, properties: { ...f.properties, health_color: 'red', status: 'offline' } })),
      6
    );
    expect(allOffline[0].healthColor).toBe('red');

    const separated = buildMapClusters(nearby, 15);
    expect(separated).toHaveLength(2);

    // Zoomed out (has_gps: false -> zoom 4 < DETAIL_LABEL_ZOOM) renders numbered badge marker
    expect(DETAIL_LABEL_ZOOM).toBe(11);
    render(
      <I18nProvider>
        <FleetMapView
          features={[{ ...nearby[0], properties: { ...nearby[0].properties, has_gps: false } }]}
          canPreview={false}
          canStream={false}
          onRefresh={vi.fn().mockResolvedValue(undefined)}
          onNotify={vi.fn()}
        />
      </I18nProvider>
    );
    const lastMarker = markerElements[markerElements.length - 1];
    expect(lastMarker?.getAttribute('data-marker-kind')).toBe('cluster-badge');
    expect(lastMarker?.textContent).toBe('1');
  });

  it('places pin at coordinates with SVG leader line and collision-free callout label arrangement', () => {
    markerElements.length = 0;
    const nearby: FleetMapFeature[] = [
      {
        type: 'Feature',
        geometry: { type: 'Point', coordinates: [-16.408584, 28.3173463] },
        properties: {
          device_id: 'dev-a',
          name: 'Display Alpha',
          os_type: 'darwin',
          status: 'online',
          health_color: 'green',
          warnings: [],
          location_label: 'Güímar',
          has_gps: true,
          ota_channel: 'stable',
          template_id: 'tpl-1',
          last_heartbeat: '',
          last_screenshot_at: '',
          telemetry: {},
        },
      },
      {
        type: 'Feature',
        geometry: { type: 'Point', coordinates: [-16.4083, 28.31735] },
        properties: {
          device_id: 'dev-b',
          name: 'Display Beta',
          os_type: 'linux',
          status: 'online',
          health_color: 'green',
          warnings: [],
          location_label: 'Güímar',
          has_gps: true,
          ota_channel: 'stable',
          template_id: 'tpl-1',
          last_heartbeat: '',
          last_screenshot_at: '',
          telemetry: {},
        },
      },
    ];

    const clusters = buildMapClusters(nearby, 15);
    const placements = computeCalloutPlacements(clusters, 15);
    const pA = placements.get('dev-a');
    const pB = placements.get('dev-b');
    expect(pA).toEqual({ dx: 24, dy: 0, align: 'left' });
    expect(pB).toBeDefined();
    expect(pB).not.toEqual(pA);

    // Near right edge of viewport -> flips label inward (align: 'right', dx < 0)
    const scale = 256 * Math.pow(2, 15);
    const pinX = ((-16.408584 + 180) / 360) * scale;
    const edgePlacements = computeCalloutPlacements([clusters[0]], 15, {
      minX: pinX - 500,
      maxX: pinX + 30,
      minY: 0,
      maxY: scale,
    });
    expect(edgePlacements.get('dev-a')?.align).toBe('right');
    expect((edgePlacements.get('dev-a')?.dx ?? 0) < 0).toBe(true);

    render(
      <I18nProvider>
        <FleetMapView
          features={[nearby[0]]}
          canPreview={false}
          canStream={false}
          onRefresh={vi.fn().mockResolvedValue(undefined)}
          onNotify={vi.fn()}
        />
      </I18nProvider>
    );
    const detailMarker = markerElements[markerElements.length - 1];
    expect(detailMarker?.getAttribute('data-marker-kind')).toBe('device-detail');
    const pinEl = detailMarker?.querySelector('[data-marker-pin="true"]') as HTMLElement | null;
    expect(pinEl).toBeTruthy();
    expect(pinEl?.style.background).toBe('rgb(4, 120, 87)');
    expect(detailMarker?.querySelector('[data-marker-leader="true"]')).toBeTruthy();
    expect(detailMarker?.querySelector('[data-marker-label="true"]')?.textContent).toBe('Display Alpha');
  });

  it('filters MediaView by search & tag, adds/removes tags, and saves Chroma Key settings', async () => {
    const assets: MediaAsset[] = [
      {
        id: 'med-vid',
        workspace_id: 'ws-1',
        filename: 'spot_greenscreen.mp4',
        mime_type: 'video/mp4',
        size_bytes: 500000,
        duration_ms: 30833,
        sha256_hash: 'vidsha',
        tags: ['promo', 'estate'],
        has_audio: true,
        created_at: '2026-11-26T18:00:00Z',
      },
      {
        id: 'med-img',
        workspace_id: 'ws-1',
        filename: 'logo.png',
        mime_type: 'image/png',
        size_bytes: 4096,
        duration_ms: 10000,
        sha256_hash: 'imgsha',
        tags: ['brand'],
        created_at: '2026-11-26T18:00:00Z',
      },
    ];

    render(
      <MediaView
        media={assets}
        onRefresh={vi.fn().mockResolvedValue(undefined)}
        onNotify={vi.fn()}
      />
    );

    expect(screen.getByText('spot_greenscreen.mp4')).toBeInTheDocument();
    expect(screen.getByText('logo.png')).toBeInTheDocument();

    // Filter by tag via search box
    fireEvent.change(screen.getByLabelText('Cerca media per nome o tag'), {
      target: { value: 'brand' },
    });
    expect(screen.queryByText('spot_greenscreen.mp4')).toBeNull();
    expect(screen.getByText('logo.png')).toBeInTheDocument();

    // Clear search and click tag filter chip
    fireEvent.change(screen.getByLabelText('Cerca media per nome o tag'), {
      target: { value: '' },
    });
    fireEvent.click(screen.getByRole('button', { name: /#estate/i }));
    expect(screen.getByText('spot_greenscreen.mp4')).toBeInTheDocument();
    expect(screen.queryByText('logo.png')).toBeNull();

    // Open Chroma Key modal and save
    fireEvent.click(screen.getByText('Greenscreen / Trasparenza'));
    fireEvent.click(screen.getByText('Blu Chroma'));
    fireEvent.click(screen.getByText('Salva Chroma Key'));

    await waitFor(() =>
      expect(api.updateMedia).toHaveBeenCalledWith(
        'med-vid',
        expect.objectContaining({
          chroma_key: expect.objectContaining({
            enabled: true,
            color: '#0000FF',
          }),
        })
      )
    );
  });

  it('PlaylistsView uses exact video duration, supports tag filter, slot audio toggle, directional transitions, and drag-and-drop order', async () => {
    const library: MediaAsset[] = [
      {
        id: 'med-vid-1',
        workspace_id: 'ws-1',
        filename: 'video_uno.mp4',
        mime_type: 'video/mp4',
        size_bytes: 1024000,
        duration_ms: 30833,
        sha256_hash: 'v1',
        tags: ['promo', 'vetrina'],
        has_audio: true,
        created_at: '2026-11-26T18:00:00Z',
      },
      {
        id: 'med-img-2',
        workspace_id: 'ws-1',
        filename: 'slide_due.png',
        mime_type: 'image/png',
        size_bytes: 51200,
        duration_ms: 8000,
        sha256_hash: 'i2',
        tags: ['logo'],
        created_at: '2026-11-26T18:00:00Z',
      },
    ];

    render(
      <PlaylistsView
        playlists={[]}
        media={library}
        onRefresh={vi.fn().mockResolvedValue(undefined)}
        onNotify={vi.fn()}
      />
    );

    // Search library by tag
    fireEvent.change(screen.getByLabelText('Cerca libreria media'), {
      target: { value: 'vetrina' },
    });
    expect(screen.getByLabelText('Aggiungi media video_uno.mp4')).toHaveTextContent('+ Media');
    expect(screen.queryByLabelText('Aggiungi media slide_due.png')).toBeNull();
    fireEvent.click(screen.getByLabelText('Aggiungi media video_uno.mp4'));

    // Clear search and add second item
    fireEvent.change(screen.getByLabelText('Cerca libreria media'), {
      target: { value: '' },
    });
    fireEvent.click(screen.getByLabelText('Aggiungi media slide_due.png'));

    // Drag first item onto second item to reorder
    const row0 = screen.getByTestId('playlist-item-row-0');
    const row1 = screen.getByTestId('playlist-item-row-1');
    const dt = { dataTransfer: { effectAllowed: 'move', setData: vi.fn(), getData: () => '0' } };
    fireEvent.dragStart(row0, dt);
    fireEvent.dragOver(row1, dt);
    fireEvent.drop(row1, dt);

    // Video is now slot 2 (#2): mute audio on slot 2
    fireEvent.click(screen.getByLabelText('Audio elemento 2'));

    // Set playlist name + directional default transition (wipe / right)
    fireEvent.change(screen.getByPlaceholderText('es. Promo Ingresso Sync'), {
      target: { value: 'Mix Avanzato' },
    });
    fireEvent.change(screen.getByLabelText('Transizione Elemento'), {
      target: { value: 'wipe' },
    });
    fireEvent.change(screen.getByLabelText('Direzione Transizione'), {
      target: { value: 'right' },
    });

    // Override transition between item 1 and item 2 to zoom
    fireEvent.change(screen.getByLabelText('Transizione elemento 1'), {
      target: { value: 'zoom' },
    });

    fireEvent.click(screen.getByText('Salva Playlist'));

    await waitFor(() =>
      expect(api.createPlaylist).toHaveBeenCalledWith(
        expect.objectContaining({
          name: 'Mix Avanzato',
          default_transition: 'wipe',
          default_transition_direction: 'right',
          items: [
            expect.objectContaining({
              media_id: 'med-img-2',
              order: 0,
              duration_ms: 8000,
              transition: 'zoom',
              transition_override: true,
            }),
            expect.objectContaining({
              media_id: 'med-vid-1',
              order: 1,
              duration_ms: 30833,
              audio_enabled: false,
              transition: 'wipe',
              transition_direction: 'right',
              transition_override: false,
            }),
          ],
        })
      )
    );
  });

  it('hides media library when viewing existing playlists, supports clearing & replacing duration text, and cleans drag state', async () => {
    const onNotify = vi.fn();
    const library: MediaAsset[] = [
      {
        id: 'med-1',
        workspace_id: 'ws-1',
        filename: 'slide1.jpg',
        mime_type: 'image/jpeg',
        size_bytes: 100,
        duration_ms: 10000,
        sha256_hash: 'aaa',
        created_at: '2026-11-26T18:00:00Z',
      },
    ];
    const existingPlaylists: Playlist[] = [
      {
        id: 'pl-existing',
        workspace_id: 'ws-1',
        name: 'Playlist Esistente',
        sync_enabled: true,
        epoch_anchor_ms: 1767225600000,
        items: [
          { id: 'i1', media_id: 'med-1', type: 'image', duration_ms: 10000, order: 0 },
        ],
        created_at: '2026-11-26T18:00:00Z',
        updated_at: '2026-11-26T18:00:00Z',
      },
    ];

    render(
      <PlaylistsView
        playlists={existingPlaylists}
        media={library}
        onRefresh={vi.fn().mockResolvedValue(undefined)}
        onNotify={onNotify}
      />
    );

    // Media library is hidden until creating or editing a playlist; when open, existing playlists are hidden
    expect(screen.queryByText('Libreria Media (Aggiungi a Playlist)')).toBeNull();
    expect(screen.getByText(/Playlist Esistenti/)).toBeInTheDocument();

    fireEvent.click(screen.getByText('Nuova Playlist'));
    expect(screen.getByText('Libreria Media (Aggiungi a Playlist)')).toBeInTheDocument();
    expect(screen.queryByText(/Playlist Esistenti/)).toBeNull();

    fireEvent.click(screen.getByText('Annulla'));
    expect(screen.queryByText('Libreria Media (Aggiungi a Playlist)')).toBeNull();
    expect(screen.getByText(/Playlist Esistenti/)).toBeInTheDocument();

    // Edit existing playlist -> media picker opens & existing playlists hide
    fireEvent.click(screen.getByText('Modifica'));
    expect(screen.getByText('Libreria Media (Aggiungi a Playlist)')).toBeInTheDocument();
    expect(screen.queryByText(/Playlist Esistenti/)).toBeNull();

    const durInput = screen.getByLabelText('Durata secondi elemento 1') as HTMLInputElement;
    // Clearing input stays empty instead of clamping back to '1'
    fireEvent.change(durInput, { target: { value: '' } });
    expect(durInput.value).toBe('');

    // Submitting with empty duration blocks save with validation error
    fireEvent.click(screen.getByText('Salva Modifiche'));
    expect(api.updatePlaylist).not.toHaveBeenCalled();
    expect(onNotify).toHaveBeenCalledWith(expect.stringContaining('Durata non valida'));

    // Typing decimal duration saves exact milliseconds and closes editor
    fireEvent.change(durInput, { target: { value: '12.5' } });
    expect(durInput.value).toBe('12.5');
    fireEvent.click(screen.getByText('Salva Modifiche'));

    await waitFor(() =>
      expect(api.updatePlaylist).toHaveBeenCalledWith(
        'pl-existing',
        expect.objectContaining({
          items: [expect.objectContaining({ id: 'i1', duration_ms: 12500 })],
        })
      )
    );
    expect(screen.queryByText('Libreria Media (Aggiungi a Playlist)')).toBeNull();
    expect(screen.getByText(/Playlist Esistenti/)).toBeInTheDocument();
  });

  it('allows toggling remote fullscreen, always_on_top, and kiosk_mode in DevicesView Config Remota', async () => {
    const onNotify = vi.fn();
    render(
      <DevicesView
        workspace={null}
        devices={[
          {
            id: 'dev-1',
            workspace_id: 'ws-1',
            name: 'Hall Player',
            hostname: 'hall-mac',
            os_type: 'darwin',
            resolution: '1920x1080',
            app_version: '1.6.0',
            pairing_status: 'approved',
            pub_ed25519: '',
            status: 'online',
            telemetry_json: '{}',
            created_at: '2026-11-27T10:00:00Z',
          },
        ]}
        groups={[]}
        templates={[]}
        tokens={[]}
        onRefresh={vi.fn().mockResolvedValue(undefined)}
        onNotify={onNotify}
      />
    );

    fireEvent.click(screen.getByText('Config Remota'));
    await waitFor(() => expect(screen.getByLabelText('Modalità Kiosk')).toBeInTheDocument());

    const fsCheck = screen.getByLabelText('Schermo Intero') as HTMLInputElement;
    const aotCheck = screen.getByLabelText('Sempre in Primo Piano') as HTMLInputElement;
    const kioskCheck = screen.getByLabelText('Modalità Kiosk') as HTMLInputElement;
    expect(fsCheck.checked).toBe(false);
    expect(aotCheck.checked).toBe(false);
    expect(kioskCheck.checked).toBe(false);

    // Hint mentions localhost / 127.0.0.1 safety escape hatch
    expect(screen.getByText(/ESC 10 volte di seguito entro 10 secondi/i)).toBeInTheDocument();

    fireEvent.click(kioskCheck);
    expect(kioskCheck.checked).toBe(true);
    expect(fsCheck.checked).toBe(true);
    expect(aotCheck.checked).toBe(true);

    fireEvent.click(screen.getByText('Salva Config'));

    await waitFor(() =>
      expect(api.updateDeviceConfig).toHaveBeenCalledWith(
        'dev-1',
        expect.objectContaining({
          fullscreen: true,
          always_on_top: true,
          kiosk_mode: true,
        })
      )
    );
  });

  it('triggers on-demand OS geolocation from FleetMapView locate button', async () => {
    const onNotify = vi.fn();
    render(
      <I18nProvider>
        <FleetMapView
          features={[
            {
              type: 'Feature',
              geometry: { type: 'Point', coordinates: [9.19, 45.4642] },
              properties: {
                device_id: 'dev-1',
                name: 'Hall Display',
                os_type: 'darwin',
                status: 'online',
                health_color: 'green',
                warnings: [],
                location_label: 'Milano',
                has_gps: true,
                ota_channel: 'stable',
                template_id: 'tpl-1',
                last_heartbeat: '',
                last_screenshot_at: '',
                telemetry: {},
              },
            },
          ]}
          canPreview={false}
          canStream={false}
          onRefresh={vi.fn().mockResolvedValue(undefined)}
          onNotify={onNotify}
        />
      </I18nProvider>
    );

    fireEvent.click(screen.getByText('Rileva posizione dal display'));
    await waitFor(() =>
      expect(api.sendDeviceCommand).toHaveBeenCalledWith('dev-1', 'locate_device')
    );
    expect(onNotify).toHaveBeenCalled();
  });

  it('configures force_template_resolution, display_fit, and transparent letterbox bands in DevicesView', async () => {
    render(
      <DevicesView
        workspace={null}
        devices={[
          {
            id: 'dev-1',
            workspace_id: 'ws-1',
            name: 'Hall Player',
            hostname: 'hall-mac',
            os_type: 'darwin',
            resolution: '3456x2234',
            app_version: '1.6.0',
            pairing_status: 'approved',
            pub_ed25519: '',
            status: 'online',
            telemetry_json: '{}',
            created_at: '2026-11-27T12:00:00Z',
          },
        ]}
        groups={[]}
        templates={[]}
        tokens={[]}
        onRefresh={vi.fn().mockResolvedValue(undefined)}
        onNotify={vi.fn()}
      />
    );

    fireEvent.click(screen.getByText('Config Remota'));
    await waitFor(() =>
      expect(screen.getByLabelText('Forza Risoluzione Template')).toBeInTheDocument()
    );

    fireEvent.click(screen.getByLabelText('Forza Risoluzione Template'));
    fireEvent.change(screen.getByLabelText('Adattamento Contenuti Schermo'), {
      target: { value: 'contain' },
    });
    fireEvent.change(screen.getByLabelText('Sfondo Bande'), {
      target: { value: 'transparent' },
    });
    fireEvent.click(screen.getByText('Salva Config'));

    await waitFor(() =>
      expect(api.updateDeviceConfig).toHaveBeenCalledWith(
        'dev-1',
        expect.objectContaining({
          force_template_resolution: true,
          display_fit: 'contain',
          letterbox_color: 'transparent',
        })
      )
    );
  });

  it('configures remote kiosk unlock passwords at workspace, group, and single display levels and exposes new transitions', async () => {
    const onRefresh = vi.fn().mockResolvedValue(undefined);
    const onNotify = vi.fn();

    render(
      <DevicesView
        workspace={{
          id: 'ws-1',
          name: 'HQ',
          server_id: 'srv-test',
          ui_mode: 'easy',
          default_locale: 'it',
          server_pub_ed25519: '',
          server_pub_x25519: '',
          max_pending_devices: 20,
          kiosk_password_set: false,
          created_at: '2026-11-27T12:00:00Z',
        }}
        devices={[
          {
            id: 'dev-1',
            workspace_id: 'ws-1',
            name: 'Hall Player',
            hostname: 'hall-mac',
            os_type: 'darwin',
            resolution: '1920x1080',
            app_version: '1.6.0',
            pairing_status: 'approved',
            pub_ed25519: '',
            group_id: '',
            status: 'online',
            telemetry_json: '{}',
            created_at: '2026-11-27T12:00:00Z',
          },
        ]}
        groups={[
          {
            id: 'grp-1',
            workspace_id: 'ws-1',
            name: 'Lobby',
            description: '',
            kiosk_password_set: false,
            created_at: '2026-11-27T12:00:00Z',
          },
        ]}
        templates={[]}
        tokens={[]}
        onRefresh={onRefresh}
        onNotify={onNotify}
      />
    );

    // 1. Workspace-wide password
    fireEvent.change(screen.getByLabelText('Password Kiosk Globale'), {
      target: { value: 'global-1234' },
    });
    fireEvent.click(screen.getByText('Imposta per Tutti'));
    await waitFor(() =>
      expect(api.updateWorkspace).toHaveBeenCalledWith({
        kiosk_unlock_password: 'global-1234',
      })
    );

    // 2. Group password & group assignment
    fireEvent.change(screen.getByLabelText('Password Kiosk Gruppo Lobby'), {
      target: { value: 'group-5678' },
    });
    fireEvent.click(screen.getByText('Salva Password'));
    await waitFor(() =>
      expect(api.updateGroup).toHaveBeenCalledWith('grp-1', {
        kiosk_unlock_password: 'group-5678',
      })
    );

    fireEvent.change(screen.getByLabelText('Gruppo per Hall Player'), {
      target: { value: 'grp-1' },
    });
    await waitFor(() =>
      expect(api.patchDevice).toHaveBeenCalledWith('dev-1', { group_id: 'grp-1' })
    );

    // 3. Single display password override
    fireEvent.click(screen.getByText('Config Remota'));
    await waitFor(() =>
      expect(screen.getByLabelText('Password Sblocco Kiosk Display')).toBeInTheDocument()
    );
    fireEvent.change(screen.getByLabelText('Password Sblocco Kiosk Display'), {
      target: { value: 'device-9999' },
    });
    fireEvent.click(screen.getByText('Salva Config'));
    await waitFor(() =>
      expect(api.updateDeviceConfig).toHaveBeenCalledWith(
        'dev-1',
        expect.objectContaining({
          kiosk_unlock_password: 'device-9999',
        })
      )
    );

    // 4. Verify new transitions are available in PlaylistsView
    render(
      <PlaylistsView
        playlists={[
          {
            id: 'pl-1',
            workspace_id: 'ws-1',
            name: 'Promo',
            sync_enabled: true,
            epoch_anchor_ms: 1700000000000,
            default_transition: 'cube',
            default_transition_direction: 'left',
            items: [],
            created_at: '2026-11-27T12:00:00Z',
            updated_at: '2026-11-27T12:00:00Z',
          },
        ]}
        media={[]}
        onRefresh={vi.fn().mockResolvedValue(undefined)}
        onNotify={vi.fn()}
      />
    );
    fireEvent.click(screen.getByText('Modifica'));
    expect(screen.getByText('Cubo 3D')).toBeInTheDocument();
    expect(screen.getByText('Iride (Cerchio)')).toBeInTheDocument();
    expect(screen.getByText('Dissolvenza Sfocata (Blur)')).toBeInTheDocument();
  });

  it('supports manual dark/light selection and live system preference via ThemeProvider & ThemeSwitcher', () => {
    localStorage.removeItem(THEME_STORAGE_KEY);
    let systemMatchesDark = false;
    const listeners: Array<(ev: MediaQueryListEvent) => void> = [];
    const origMatchMedia = window.matchMedia;
    window.matchMedia = vi.fn().mockImplementation((query: string) => ({
      matches: systemMatchesDark,
      media: query,
      onchange: null,
      addEventListener: (_: string, cb: (ev: MediaQueryListEvent) => void) => {
        listeners.push(cb);
      },
      removeEventListener: vi.fn(),
      addListener: vi.fn(),
      removeListener: vi.fn(),
      dispatchEvent: vi.fn(),
    }));

    try {
      render(
        <ThemeProvider>
          <I18nProvider>
            <ThemeSwitcher />
          </I18nProvider>
        </ThemeProvider>
      );

      // Defaults to 'system' -> OS light initially -> data-theme='light'
      expect(document.documentElement.dataset.theme).toBe('light');
      expect(document.documentElement.classList.contains('light')).toBe(true);

      // OS switches to dark while still in 'system' mode
      systemMatchesDark = true;
      act(() => {
        for (const cb of listeners) {
          cb({ matches: true } as MediaQueryListEvent);
        }
      });
      expect(document.documentElement.dataset.theme).toBe('dark');

      // Manual switch to Light persists across OS setting
      fireEvent.click(screen.getByLabelText('Tema interfaccia: Chiaro'));
      expect(document.documentElement.dataset.theme).toBe('light');
      expect(localStorage.getItem(THEME_STORAGE_KEY)).toBe('light');

      // Manual switch to Dark
      fireEvent.click(screen.getByLabelText('Tema interfaccia: Scuro'));
      expect(document.documentElement.dataset.theme).toBe('dark');
      expect(localStorage.getItem(THEME_STORAGE_KEY)).toBe('dark');

      // Switch back to System -> inherits OS dark (currently true)
      fireEvent.click(screen.getByLabelText('Tema interfaccia: Sistema'));
      expect(localStorage.getItem(THEME_STORAGE_KEY)).toBe('system');
      expect(document.documentElement.dataset.theme).toBe('dark');
    } finally {
      window.matchMedia = origMatchMedia;
      localStorage.removeItem(THEME_STORAGE_KEY);
    }
  });
});
