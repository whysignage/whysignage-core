import { describe, expect, it } from 'vitest';
import type { Device, MediaAsset, Playlist, ProofOfPlayRecord, Template, TemplateSchedule } from '../types';
import { compareFleet, evalScheduleWindow, parseHHMM, simulateScreen, summarizeProof } from './screenCheckLogic';

const makeDevice = (over: Partial<Device> = {}): Device => ({
  id: 'dev-1',
  workspace_id: 'ws-1',
  name: 'Lobby Screen',
  hostname: 'lobby-01',
  os_type: 'linux',
  resolution: '1920x1080',
  app_version: '2.0.0',
  pairing_status: 'approved',
  pub_ed25519: 'pub',
  template_id: 'tpl-fallback',
  status: 'online',
  last_heartbeat: '2027-01-02T12:00:00Z',
  telemetry_json: '{}',
  created_at: '2026-01-01T00:00:00Z',
  ...over,
});

const makeMedia = (over: Partial<MediaAsset> = {}): MediaAsset => ({
  id: 'med-1',
  workspace_id: 'ws-1',
  filename: 'promo.mp4',
  mime_type: 'video/mp4',
  size_bytes: 1024,
  duration_ms: 10_000,
  sha256_hash: 'abc',
  has_audio: true,
  approval_status: 'approved',
  created_at: '2027-01-01T10:00:00Z',
  ...over,
});

const makePlaylist = (over: Partial<Playlist> = {}): Playlist => ({
  id: 'pl-1',
  workspace_id: 'ws-1',
  name: 'Main Playlist',
  sync_enabled: false,
  epoch_anchor_ms: 0,
  items: [{ id: 'it-1', media_id: 'med-1', type: 'video', duration_ms: 10_000, order: 0 }],
  created_at: '2026-01-01T00:00:00Z',
  updated_at: '2026-01-01T00:00:00Z',
  ...over,
});

const makeTemplate = (over: Partial<Template> = {}): Template => ({
  id: 'tpl-fallback',
  workspace_id: 'ws-1',
  name: 'Fallback Layout',
  width: 1920,
  height: 1080,
  zones: [{
    id: 'z-1', name: 'Main', x: 0, y: 0, w: 1920, h: 1080, z_index: 1,
    audio_enabled: true, volume: 80, interactive: false, playlist_id: 'pl-1',
  }],
  created_at: '2026-01-01T00:00:00Z',
  updated_at: '2026-01-01T00:00:00Z',
  ...over,
});

const makeSchedule = (over: Partial<TemplateSchedule> = {}): TemplateSchedule => ({
  id: 'sch-1',
  workspace_id: 'ws-1',
  name: 'Night Promo',
  template_id: 'tpl-night',
  target_device_ids: ['dev-1'],
  start_hhmm: '22:00',
  end_hhmm: '06:00',
  time_mode: 'utc',
  priority: 10,
  enabled: true,
  created_at: '2026-06-01T00:00:00Z',
  ...over,
});

describe('evalScheduleWindow', () => {
  it('evaluates overnight UTC windows including post-midnight day/date carryover', () => {
    const rule = {
      start_date: '2027-01-01',
      end_date: '2027-01-01',
      days_of_week: [5], // Friday 2027-01-01
      start_hhmm: '22:00',
      end_hhmm: '06:00',
      time_mode: 'utc' as const,
    };
    const evening = evalScheduleWindow(rule, new Date('2027-01-01T23:15:00Z'));
    expect(evening.active).toBe(true);
    expect(evening.overnight).toBe(true);
    expect(evening.overnightCarryover).toBe(false);

    const carryover = evalScheduleWindow(rule, new Date('2027-01-02T02:30:00Z'));
    expect(carryover.active).toBe(true);
    expect(carryover.overnightCarryover).toBe(true);

    const ended = evalScheduleWindow(rule, new Date('2027-01-02T06:00:00Z'));
    expect(ended.active).toBe(false);
    expect(ended.reason).toBe('outside_time_window');
  });

  it('rejects day mismatch, date bounds, and malformed times', () => {
    expect(parseHHMM('25:00')).toBeNull();
    expect(parseHHMM('24:00')).toBe(1440);
    const bad = evalScheduleWindow({ start_hhmm: '99:00', end_hhmm: '10:00', time_mode: 'utc' }, new Date('2027-01-02T09:00:00Z'));
    expect(bad.reason).toBe('invalid_time');
    const wrongDay = evalScheduleWindow({ days_of_week: [1], start_hhmm: '08:00', end_hhmm: '18:00', time_mode: 'utc' }, new Date('2027-01-02T12:00:00Z'));
    expect(wrongDay.reason).toBe('day_mismatch');
    const allDay = evalScheduleWindow({ start_hhmm: '00:00', end_hhmm: '00:00', time_mode: 'utc' }, new Date('2027-01-02T12:00:00Z'));
    expect(allDay.active).toBe(true);
  });
});

describe('simulateScreen', () => {
  it('resolves priority schedules, detects ties, and explains schedule override for media', () => {
    const dev = makeDevice();
    const m1 = makeMedia();
    const plMain = makePlaylist();
    const plNight = makePlaylist({ id: 'pl-night', items: [{ id: 'it-2', type: 'clock', duration_ms: 5000, order: 0 }] });
    const tplFb = makeTemplate();
    const tplNight = makeTemplate({ id: 'tpl-night', name: 'Night Layout', zones: [{ ...tplFb.zones[0]!, id: 'z-n', playlist_id: 'pl-night' }] });
    const sch1 = makeSchedule({ id: 'sch-1', priority: 20 });
    const sch2 = makeSchedule({ id: 'sch-2', name: 'Tie Schedule', priority: 20 });

    const res = simulateScreen({
      workspace: 'ws-1',
      device: dev,
      templates: [tplFb, tplNight],
      media: [m1],
      playlists: [plMain, plNight],
      schedules: [sch1, sch2],
      at: new Date('2027-01-02T01:00:00Z'),
      mediaId: 'med-1',
    });

    expect(res.source).toBe('schedule');
    expect(res.template?.id).toBe('tpl-night');
    expect(res.tiedSchedules).toHaveLength(2);
    expect(res.globalIssues).toContain('schedule_tie');
    expect(res.mediaWhy?.verdict).toBe('not_showing');
    expect(res.mediaWhy?.reasons).toContain('overridden_by_schedule');
    expect(res.mediaWhy?.otherTemplateNames).toContain('Fallback Layout');
  });

  it('flags expired, pending, missing, dynamic uncertainties, offline what-if, and audio collisions', () => {
    const dev = makeDevice({ last_heartbeat: '2027-01-02T08:00:00Z' });
    const expired = makeMedia({ id: 'm-exp', expires_at: '2027-01-01T00:00:00Z' });
    const pending = makeMedia({ id: 'm-pen', approval_status: 'pending' });
    const freshAfterHb = makeMedia({ id: 'm-new', created_at: '2027-01-02T10:00:00Z', has_audio: true });
    const pl1 = makePlaylist({
      id: 'pl-1',
      items: [
        { id: 'i1', media_id: 'm-exp', type: 'video', duration_ms: 5000, order: 0 },
        { id: 'i2', media_id: 'm-pen', type: 'video', duration_ms: 5000, order: 1 },
        { id: 'i3', media_id: 'm-missing', type: 'image', duration_ms: 5000, order: 2 },
        { id: 'i4', media_id: 'm-new', type: 'video', duration_ms: 5000, order: 3 },
        { id: 'i5', type: 'web', url: 'https://example.com', duration_ms: 5000, order: 4 },
      ],
    });
    const tpl = makeTemplate({
      zones: [
        { id: 'z1', name: 'Zone A', x: 0, y: 0, w: 960, h: 1080, z_index: 1, audio_enabled: true, volume: 70, interactive: false, playlist_id: 'pl-1' },
        {
          id: 'z2', name: 'Zone B', x: 960, y: 0, w: 960, h: 1080, z_index: 2, audio_enabled: true, volume: 60, interactive: false, playlist_id: '',
          fixed_item: { id: 'f1', media_id: 'm-new', type: 'video', duration_ms: 5000, order: 0 },
        },
      ],
    });

    const onlineRes = simulateScreen({
      workspace: 'ws-1', device: dev, templates: [tpl], media: [expired, pending, freshAfterHb],
      playlists: [pl1], schedules: [], at: new Date('2027-01-02T12:00:00Z'), offlineWhatIf: false,
    });
    expect(onlineRes.globalIssues).toContain('audio_collision');
    expect(onlineRes.audioCollisionZones).toEqual(['Zone A', 'Zone B']);
    expect(onlineRes.zones[0]?.items[0]?.reasons).toContain('media_expired');
    expect(onlineRes.zones[0]?.items[1]?.reasons).toContain('media_pending');
    expect(onlineRes.zones[0]?.items[2]?.reasons).toContain('media_missing');
    expect(onlineRes.zones[0]?.items[4]?.reasons).toContain('dynamic_uncertainty');

    const offlineRes = simulateScreen({
      workspace: 'ws-1', device: dev, templates: [tpl], media: [expired, pending, freshAfterHb],
      playlists: [pl1], schedules: [], at: new Date('2027-01-02T12:00:00Z'), offlineWhatIf: true, mediaId: 'm-new',
    });
    expect(offlineRes.zones[0]?.items[3]?.reasons).toContain('offline_uncached_likely');
    expect(offlineRes.zones[0]?.items[4]?.reasons).toContain('offline_dynamic_blocked');
    expect(offlineRes.mediaWhy?.verdict).toBe('conditional');
  });

  it('handles smart playlists and tenant workspace isolation', () => {
    const dev = makeDevice();
    const otherWsTpl = makeTemplate({ id: 'tpl-fallback', workspace_id: 'ws-other' });
    const isolated = simulateScreen({
      workspace: 'ws-1', device: dev, templates: [otherWsTpl], media: [], playlists: [], schedules: [],
      at: new Date('2027-01-02T12:00:00Z'),
    });
    expect(isolated.globalIssues).toContain('template_missing');

    const smartPl = makePlaylist({ items: [], smart_rule: 'tag:summer' });
    const smartRes = simulateScreen({
      workspace: 'ws-1', device: dev, templates: [makeTemplate()], media: [makeMedia()], playlists: [smartPl], schedules: [],
      at: new Date('2027-01-02T12:00:00Z'), mediaId: 'med-1',
    });
    expect(smartRes.zones[0]?.status).toBe('warn');
    expect(smartRes.mediaWhy?.verdict).toBe('conditional');
    expect(smartRes.mediaWhy?.reasons).toContain('smart_playlist_dynamic');
  });
});

describe('summarizeProof & compareFleet', () => {
  it('computes last play times and heartbeat state while isolating by device_id', () => {
    const dev = makeDevice({ last_heartbeat: '2027-01-02T11:58:00Z' });
    const records: ProofOfPlayRecord[] = [
      { id: 'p1', device_id: 'dev-1', zone_id: 'z1', media_id: 'med-1', filename: 'promo.mp4', started_at_utc: '2027-01-02T11:00:00Z', ended_at_utc: '2027-01-02T11:00:10Z', played_ms: 10000 },
      { id: 'p2', device_id: 'dev-1', zone_id: 'z1', media_id: 'med-2', filename: 'other.jpg', started_at_utc: '2027-01-02T11:50:00Z', ended_at_utc: '2027-01-02T11:50:10Z', played_ms: 10000 },
      { id: 'p3', device_id: 'dev-other', zone_id: 'z1', media_id: 'med-1', filename: 'promo.mp4', started_at_utc: '2027-01-02T11:59:00Z', ended_at_utc: '2027-01-02T11:59:10Z', played_ms: 10000 },
    ];
    const summary = summarizeProof(dev, records, new Date('2027-01-02T12:00:00Z'), 'med-1');
    expect(summary.heartbeatState).toBe('fresh');
    expect(summary.heartbeatAgeMin).toBe(2);
    expect(summary.totalRecords).toBe(2);
    expect(summary.lastAnyPlay?.id).toBe('p2');
    expect(summary.lastMediaPlay?.id).toBe('p1');
  });

  it('compares fleet screens within the workspace', () => {
    const rows = compareFleet({
      workspace: 'ws-1',
      devices: [makeDevice({ id: 'd1', name: 'A' }), makeDevice({ id: 'd2', name: 'B', template_id: undefined }), makeDevice({ id: 'd3', workspace_id: 'ws-2', name: 'Other' })],
      templates: [makeTemplate()],
      media: [makeMedia()],
      playlists: [makePlaylist()],
      schedules: [],
      at: new Date('2027-01-02T12:00:00Z'),
      mediaId: 'med-1',
    });
    expect(rows).toHaveLength(2);
    expect(rows[0]?.mediaVerdict).toBe('showing');
    expect(rows[1]?.mediaVerdict).toBe('not_showing');
    expect(rows[1]?.topIssue).toBe('no_template_assigned');
  });
});
