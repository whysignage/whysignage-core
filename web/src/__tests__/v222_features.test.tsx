import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { api } from '../api';
import { DevicesView } from '../components/DevicesView';
import { MediaView } from '../components/MediaView';
import { OverridesView } from '../components/OverridesView';
import { PlaylistsView } from '../components/PlaylistsView';
import { I18nProvider } from '../i18n';
import type { Device, MediaAsset, Playlist, Template, ZoneOverride } from '../types';

vi.mock('../api', async () => {
  const actual = await vi.importActual<typeof import('../api')>('../api');
  return {
    ...actual,
    api: {
      ...actual.api,
      listMedia: vi.fn().mockResolvedValue([]),
      updateMedia: vi.fn().mockResolvedValue({}),
      previewTagExpr: vi.fn().mockResolvedValue({
        valid: true,
        entity: 'devices',
        matched_count: 2,
        matched_ids: ['dev-1', 'dev-2'],
      }),
      listDeviceOutputs: vi.fn().mockResolvedValue([]),
      upsertDeviceOutput: vi.fn().mockResolvedValue({
        id: 'out-hdmi2',
        workspace_id: 'ws-1',
        device_id: 'dev-1',
        output_port: 'HDMI-2',
        name: 'Menu Totem',
        template_id: 'tpl-2',
        resolution: '1080x1920',
        orientation: 'portrait',
        x_offset: 1920,
        y_offset: 0,
        enabled: true,
        created_at: '2026-11-29T08:00:00Z',
        updated_at: '2026-11-29T08:00:00Z',
      }),
      deleteDeviceOutput: vi.fn().mockResolvedValue({ status: 'deleted' }),
      getDeviceConfig: vi.fn().mockResolvedValue({
        device_id: 'dev-1',
        rotation_degrees: 0,
        master_volume: 100,
        bandwidth_kbps: 0,
        screenshot_interval_sec: 300,
      }),
      getDevicePowerSchedule: vi.fn().mockResolvedValue({
        on_hhmm: '08:00',
        off_hhmm: '20:00',
        days: [1, 2, 3, 4, 5],
        time_mode: 'local',
        default_input: 'HDMI1',
        enabled: false,
      }),
      updateDeviceConfig: vi.fn().mockResolvedValue({}),
      updateDevicePowerSchedule: vi.fn().mockResolvedValue({}),
      patchDevice: vi.fn().mockResolvedValue({}),
      publish: vi.fn().mockResolvedValue({ template_id: 'tpl-1', published: ['dev-1'] }),
    },
  };
});

describe('v2.22 Media Lifecycle, Dynamic Tag Targeting & Multi-Output UI', () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  it('shows lifecycle badges and loads archived assets in MediaView', async () => {
    const activeAsset: MediaAsset = {
      id: 'med-1',
      workspace_id: 'ws-1',
      filename: 'future-campaign.jpg',
      mime_type: 'image/jpeg',
      size_bytes: 1024,
      duration_ms: 8000,
      sha256_hash: 'aaaa1111',
      tags: ['promo'],
      valid_from: new Date(Date.now() + 86400_000).toISOString(),
      auto_archive: true,
      created_at: '2026-11-29T08:00:00Z',
    };
    const archivedAsset: MediaAsset = {
      ...activeAsset,
      id: 'med-arch',
      filename: 'archived-old.jpg',
      archived_at: '2026-11-28T10:00:00Z',
    };
    vi.mocked(api.listMedia).mockResolvedValueOnce([activeAsset, archivedAsset]);

    render(
      <MediaView
        media={[activeAsset]}
        playlists={[]}
        templates={[]}
        onRefresh={vi.fn().mockResolvedValue(undefined)}
        onNotify={vi.fn()}
      />
    );

    expect(screen.getByText('Programmato')).toBeTruthy();
    const toggle = screen.getByLabelText('Mostra archiviati');
    fireEvent.click(toggle);

    await waitFor(() => expect(api.listMedia).toHaveBeenCalledWith(true));
    expect(await screen.findByText('archived-old.jpg')).toBeTruthy();
    expect(screen.getByText('Archiviato')).toBeTruthy();
  });

  it('previews Smart Playlist tag expression in PlaylistsView', async () => {
    const smartPl: Playlist = {
      id: 'pl-smart',
      workspace_id: 'ws-1',
      name: 'Smart Promo Feed',
      sync_enabled: true,
      epoch_anchor_ms: 1767225600000,
      items: [],
      smart_rule: 'promo && !archived',
      smart_sort: 'newest',
      created_at: '2026-11-29T08:00:00Z',
      updated_at: '2026-11-29T08:00:00Z',
    };

    render(
      <PlaylistsView
        playlists={[smartPl]}
        media={[]}
        onRefresh={vi.fn().mockResolvedValue(undefined)}
        onNotify={vi.fn()}
      />
    );

    expect(screen.getByText(/Smart: promo && !archived/)).toBeTruthy();
    fireEvent.click(screen.getByText('Nuova Playlist'));

    const ruleInput = screen.getByLabelText('Regola Tag Smart Playlist');
    fireEvent.change(ruleInput, { target: { value: 'promo || seasonal' } });
    fireEvent.click(screen.getByText('Anteprima Regola'));

    await waitFor(() =>
      expect(api.previewTagExpr).toHaveBeenCalledWith('promo || seasonal', 'media', 'newest')
    );
    expect(await screen.findByText('2 media attivi corrispondenti alla regola')).toBeTruthy();
  });

  it('tests target_tag_expr in OverridesView', async () => {
    const ov: ZoneOverride = {
      id: 'ov-1',
      workspace_id: 'ws-1',
      name: 'Promo Milano',
      zone_id: 'z1',
      target_device_ids: [],
      target_tag_expr: 'location:milano',
      media_type: 'image',
      start_time_utc: '',
      end_time_utc: '',
      recurrence_rule: 'daily',
      daily_start_hhmm: '10:00',
      daily_end_hhmm: '12:00',
      priority: 3,
      enabled: true,
      created_at: '2026-11-29T08:00:00Z',
    };

    render(
      <I18nProvider>
        <OverridesView
          overrides={[ov]}
          media={[]}
          devices={[]}
          onRefresh={vi.fn().mockResolvedValue(undefined)}
          onNotify={vi.fn()}
        />
      </I18nProvider>
    );

    expect(screen.getByText('Tag: location:milano')).toBeTruthy();
    const exprInput = screen.getByLabelText('Espressione Tag Destinatari Override');
    fireEvent.change(exprInput, { target: { value: 'location:milano && promo' } });
    fireEvent.click(screen.getByText('Testa'));

    await waitFor(() =>
      expect(api.previewTagExpr).toHaveBeenCalledWith('location:milano && promo', 'devices')
    );
    expect(await screen.findByText('2 display corrispondenti')).toBeTruthy();
  });

  it('manages device tags and HDMI multi-outputs in DevicesView', async () => {
    const dev: Device = {
      id: 'dev-1',
      workspace_id: 'ws-1',
      name: 'Hall Node',
      hostname: 'hall-01',
      os_type: 'linux',
      resolution: '1920x1080',
      app_version: '2.22.0',
      pairing_status: 'approved',
      pub_ed25519: 'pub-key-1',
      status: 'online',
      telemetry_json: '{}',
      tags: ['location:milano', 'lobby'],
      created_at: '2026-11-29T08:00:00Z',
    };
    const templates: Template[] = [
      {
        id: 'tpl-2',
        workspace_id: 'ws-1',
        name: 'Menu Portrait',
        width: 1080,
        height: 1920,
        zones: [],
        created_at: '2026-11-29T08:00:00Z',
        updated_at: '2026-11-29T08:00:00Z',
      },
    ];

    render(
      <DevicesView
        workspace={null}
        devices={[dev]}
        groups={[]}
        templates={templates}
        tokens={[]}
        onRefresh={vi.fn().mockResolvedValue(undefined)}
        onNotify={vi.fn()}
      />
    );

    expect(screen.getByText('#location:milano')).toBeTruthy();
    fireEvent.click(screen.getByText('Config Remota'));

    await waitFor(() => expect(api.listDeviceOutputs).toHaveBeenCalledWith('dev-1'));
    expect(await screen.findByText('Uscite Multi-Schermo (HDMI / DisplayPort)')).toBeTruthy();

    fireEvent.change(screen.getByLabelText('Nome Uscita'), { target: { value: 'Menu Totem' } });
    fireEvent.change(screen.getByLabelText('Template Uscita'), { target: { value: 'tpl-2' } });
    fireEvent.click(screen.getByText('Salva Uscita'));

    await waitFor(() =>
      expect(api.upsertDeviceOutput).toHaveBeenCalledWith(
        'dev-1',
        expect.objectContaining({
          output_port: 'HDMI-2',
          name: 'Menu Totem',
          template_id: 'tpl-2',
        })
      )
    );
  });
});
