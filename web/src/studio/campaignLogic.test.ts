import { describe, expect, it } from 'vitest';
import type { MediaAsset, Playlist, PlaylistItemSpec, ProofOfPlayRecord } from '../types';
import {
  addMinutesToHHMM, assessRecovery, buildCampaignPlan, computePlaylistSnapshot,
  isPlaylistStale, parseLocalWindow, summarizeProofOfPlay,
} from './campaignLogic';

const WS = 'ws-1';
const NOW = Date.parse('2027-01-02T08:00:00Z');
const WIN_START = Date.parse('2027-01-02T09:00:00Z');
const WIN_END = Date.parse('2027-01-02T10:00:00Z');

function makeMedia(overrides: Partial<MediaAsset> = {}): MediaAsset {
  return {
    id: 'm-1', workspace_id: WS, filename: 'clip.mp4', mime_type: 'video/mp4',
    size_bytes: 1000, duration_ms: 120_000, sha256_hash: 'abc', created_at: '2027-01-01T00:00:00Z',
    ...overrides,
  };
}

function makeItem(overrides: Partial<PlaylistItemSpec> = {}): PlaylistItemSpec {
  return { id: 'it-1', media_id: 'm-a', type: 'video', duration_ms: 120_000, order: 0, ...overrides };
}

function makePlaylist(overrides: Partial<Playlist> = {}): Playlist {
  return {
    id: 'pl-1', workspace_id: WS, name: 'Base Loop', sync_enabled: false, epoch_anchor_ms: 0,
    items: [makeItem({ id: 'it-a', media_id: 'm-a', duration_ms: 120_000, order: 0 }), makeItem({ id: 'it-b', media_id: 'm-b', duration_ms: 120_000, order: 1 })],
    created_at: '2027-01-01T00:00:00Z', updated_at: '2027-01-01T12:00:00Z',
    ...overrides,
  };
}

describe('buildCampaignPlan', () => {
  const mediaA = makeMedia({ id: 'm-a', filename: 'a.mp4', duration_ms: 120_000 });
  const mediaB = makeMedia({ id: 'm-b', filename: 'b.mp4', duration_ms: 120_000 });
  const spot = makeMedia({ id: 'm-spot', filename: 'promo.png', mime_type: 'image/png', duration_ms: 30_000 });
  const catalog = [mediaA, mediaB, spot];

  it('builds paced playlist copy with repeated base clips, unique UUIDs, and accurate preview', () => {
    let seq = 0;
    const res = buildCampaignPlan({
      workspace: WS, basePlaylist: makePlaylist(), targetMedia: spot, mediaCatalog: catalog,
      everyMinutes: 10, targetPlays: 5, maxPlaysPerHour: 10, downtimeMinutes: 0,
      windowStartMs: WIN_START, windowEndMs: WIN_END, nowMs: NOW,
      generateId: () => `uuid-${++seq}`,
    });
    expect(res.ok).toBe(true);
    expect(res.issues).toEqual([]);
    expect(res.maxBlockMs).toBeLessThanOrEqual(600_000);
    expect(res.peakPlaysPerHour).toBeLessThanOrEqual(10);
    expect(res.expectedPlays.length).toBeGreaterThanOrEqual(5);
    const items = res.playlistPayload!.items!;
    const ids = items.map((i) => i.id);
    expect(new Set(ids).size).toBe(ids.length);
    expect(ids).not.toContain('it-a');
    expect(ids).not.toContain('it-b');
    expect(items[0].media_id).toBe('m-spot');
    expect(items.filter((i) => i.media_id === 'm-a').length).toBeGreaterThan(0);
    expect(items.filter((i) => i.media_id === 'm-b').length).toBeGreaterThan(0);
    expect(res.playlistPayload?.workspace_id).toBe(WS);
  });

  it('uses crypto.randomUUID by default with no duplicate IDs', () => {
    const res = buildCampaignPlan({
      workspace: WS, basePlaylist: makePlaylist(), targetMedia: spot, mediaCatalog: catalog,
      everyMinutes: 10, targetPlays: 4, maxPlaysPerHour: 10, downtimeMinutes: 0,
      windowStartMs: WIN_START, windowEndMs: WIN_END, nowMs: NOW,
    });
    expect(res.ok).toBe(true);
    const ids = res.playlistPayload!.items!.map((i) => i.id);
    expect(new Set(ids).size).toBe(ids.length);
    expect(ids[0]).toMatch(/^[0-9a-f-]{36}$/i);
  });

  it('rejects smart, scheduled, infinite, non-static, missing, expired, inactive, and duplicate-spot playlists', () => {
    const baseOpts = {
      workspace: WS, targetMedia: spot, mediaCatalog: catalog, everyMinutes: 10,
      targetPlays: 4, maxPlaysPerHour: 10, downtimeMinutes: 0, windowStartMs: WIN_START, windowEndMs: WIN_END, nowMs: NOW,
    };
    expect(buildCampaignPlan({ ...baseOpts, basePlaylist: makePlaylist({ smart_rule: 'tag:promo' }) }).issues.map((i) => i.code)).toContain('smart_playlist');
    expect(buildCampaignPlan({ ...baseOpts, basePlaylist: makePlaylist({ items: [makeItem({ schedule_rule: { start_hhmm: '09:00' } })] }) }).issues.map((i) => i.code)).toContain('scheduled_item');
    expect(buildCampaignPlan({ ...baseOpts, basePlaylist: makePlaylist({ items: [makeItem({ infinite: true })] }) }).issues.map((i) => i.code)).toContain('infinite_item');
    expect(buildCampaignPlan({ ...baseOpts, basePlaylist: makePlaylist({ items: [makeItem({ type: 'stream' })] }) }).issues.map((i) => i.code)).toContain('non_static_item');
    expect(buildCampaignPlan({ ...baseOpts, basePlaylist: makePlaylist({ items: [makeItem({ media_id: 'missing-id' })] }) }).issues.map((i) => i.code)).toContain('missing_base_media');
    expect(buildCampaignPlan({ ...baseOpts, basePlaylist: makePlaylist({ items: [makeItem({ media_id: 'm-spot' })] }) }).issues.map((i) => i.code)).toContain('already_includes_spot');
    expect(buildCampaignPlan({ ...baseOpts, basePlaylist: makePlaylist({ workspace_id: 'ws-other' }) }).issues.map((i) => i.code)).toContain('wrong_workspace');

    const expiredBase = makeMedia({ id: 'm-a', expires_at: '2027-01-02T09:30:00Z' });
    expect(buildCampaignPlan({ ...baseOpts, basePlaylist: makePlaylist(), mediaCatalog: [expiredBase, mediaB, spot] }).issues.map((i) => i.code)).toContain('expired_base_media');

    const archivedBase = makeMedia({ id: 'm-a', archived_at: '2027-01-01T10:00:00Z' });
    expect(buildCampaignPlan({ ...baseOpts, basePlaylist: makePlaylist(), mediaCatalog: [archivedBase, mediaB, spot] }).issues.map((i) => i.code)).toContain('inactive_base_media');

    const pdfSpot = makeMedia({ id: 'm-pdf', mime_type: 'application/pdf', duration_ms: 10_000 });
    expect(buildCampaignPlan({ ...baseOpts, basePlaylist: makePlaylist(), targetMedia: pdfSpot }).issues.map((i) => i.code)).toContain('unsupported_spot_type');

    const pendingSpot = makeMedia({ id: 'm-spot', mime_type: 'image/png', approval_status: 'pending' });
    expect(buildCampaignPlan({ ...baseOpts, basePlaylist: makePlaylist(), targetMedia: pendingSpot }).issues.map((i) => i.code)).toContain('inactive_spot');
  });

  it('rejects impossible rate/interval conflicts, recovery failures, and unpackable clip lengths', () => {
    const baseOpts = {
      workspace: WS, basePlaylist: makePlaylist(), targetMedia: spot, mediaCatalog: catalog,
      windowStartMs: WIN_START, windowEndMs: WIN_END, nowMs: NOW,
    };
    const rateConflict = buildCampaignPlan({ ...baseOpts, everyMinutes: 5, targetPlays: 4, maxPlaysPerHour: 6, downtimeMinutes: 0 });
    expect(rateConflict.ok).toBe(false);
    expect(rateConflict.issues.map((i) => i.code)).toContain('rate_interval_conflict');

    const impossibleRec = buildCampaignPlan({ ...baseOpts, everyMinutes: 15, targetPlays: 5, maxPlaysPerHour: 6, downtimeMinutes: 30 });
    expect(impossibleRec.ok).toBe(false);
    expect(impossibleRec.issues.map((i) => i.code)).toContain('impossible_recovery');

    const tightRec = buildCampaignPlan({ ...baseOpts, everyMinutes: 15, targetPlays: 5, maxPlaysPerHour: 6, downtimeMinutes: 10 });
    expect(tightRec.ok).toBe(true);
    expect(tightRec.recoveryPlays).toBeGreaterThanOrEqual(5);

    const longClip = makeMedia({ id: 'm-long', duration_ms: 420_000 });
    const tooLong = buildCampaignPlan({
      ...baseOpts, basePlaylist: makePlaylist({ items: [makeItem({ media_id: 'm-long', duration_ms: 420_000 })] }),
      mediaCatalog: [longClip, spot], everyMinutes: 6, targetPlays: 4, maxPlaysPerHour: 12, downtimeMinutes: 0,
    });
    expect(tooLong.ok).toBe(false);
    expect(tooLong.issues.map((i) => i.code)).toContain('clip_exceeds_interval');
  });
});

describe('staleness, window helpers, proof-of-play and recovery', () => {
  it('detects stale playlists before write', () => {
    const p1 = makePlaylist();
    const snap = computePlaylistSnapshot(p1);
    expect(isPlaylistStale(snap, p1, WS)).toBe(false);
    expect(isPlaylistStale(snap, { ...p1, updated_at: '2027-01-02T00:00:00Z' }, WS)).toBe(true);
    expect(isPlaylistStale(snap, undefined, WS)).toBe(true);
    expect(isPlaylistStale(snap, p1, 'ws-other')).toBe(true);
  });

  it('parses local windows and extends HH:MM safely', () => {
    const w = parseLocalWindow('2027-01-02', '09:00', '17:00');
    expect(w).not.toBeNull();
    expect(w!.endMs - w!.startMs).toBe(8 * 3_600_000);
    expect(parseLocalWindow('2027-02-31', '09:00', '17:00')).toBeNull();
    expect(addMinutesToHHMM('17:00', 45)).toBe('17:45');
    expect(addMinutesToHHMM('23:30', 45)).toBeNull();
  });

  it('counts deduplicated media proof-of-play events strictly for device, media, and window', () => {
    const rows: ProofOfPlayRecord[] = [
      { id: 'r1', device_id: 'dev-1', zone_id: 'z1', media_id: 'm-spot', filename: 'p.png', started_at_utc: '2027-01-02T09:10:00Z', ended_at_utc: '2027-01-02T09:10:30Z', played_ms: 30_000 },
      { id: 'r1', device_id: 'dev-1', zone_id: 'z1', media_id: 'm-spot', filename: 'p.png', started_at_utc: '2027-01-02T09:10:00Z', ended_at_utc: '2027-01-02T09:10:30Z', played_ms: 30_000 },
      { id: 'r2', device_id: 'dev-1', zone_id: 'z1', media_id: 'm-spot', filename: 'p.png', started_at_utc: '2027-01-02T08:50:00Z', ended_at_utc: '2027-01-02T08:50:30Z', played_ms: 30_000 },
      { id: 'r3', device_id: 'dev-2', zone_id: 'z1', media_id: 'm-spot', filename: 'p.png', started_at_utc: '2027-01-02T09:20:00Z', ended_at_utc: '2027-01-02T09:20:30Z', played_ms: 30_000 },
      { id: 'r4', device_id: 'dev-1', zone_id: 'z1', media_id: 'm-other', filename: 'o.png', started_at_utc: '2027-01-02T09:25:00Z', ended_at_utc: '2027-01-02T09:25:30Z', played_ms: 30_000 },
      { id: 'r5', device_id: 'dev-1', zone_id: 'z1', media_id: 'm-spot', filename: 'p.png', started_at_utc: '2027-01-02T09:30:00Z', ended_at_utc: '2027-01-02T09:30:30Z', played_ms: 30_000 },
    ];
    const summary = summarizeProofOfPlay(rows, 'dev-1', 'm-spot', WIN_START, WIN_END);
    expect(summary.playCount).toBe(2);
    expect(summary.totalPlayedMs).toBe(60_000);
    expect(summary.lastPlayedAtMs).toBe(Date.parse('2027-01-02T09:30:00Z'));
  });

  it('assesses recovery feasibility and suggests manual adjustments', () => {
    const feasible = assessRecovery({
      targetPlays: 5, observedPlays: 1, windowStartMs: WIN_START, windowEndMs: WIN_END,
      nowMs: Date.parse('2027-01-02T09:20:00Z'), spotDurationMs: 30_000, minBaseClipMs: 120_000,
      maxPlaysPerHour: 6, currentEveryMinutes: 15,
    });
    expect(feasible.status).toBe('feasible');
    expect(feasible.remainingPlays).toBe(4);
    expect(feasible.suggestedEveryMinutes).toBe(13.1);

    const impossible = assessRecovery({
      targetPlays: 6, observedPlays: 1, windowStartMs: WIN_START, windowEndMs: WIN_END,
      nowMs: Date.parse('2027-01-02T09:40:00Z'), spotDurationMs: 30_000, minBaseClipMs: 120_000,
      maxPlaysPerHour: 6, currentEveryMinutes: 15,
    });
    expect(impossible.status).toBe('impossible');
    expect(impossible.maxRecoverablePlays).toBe(2);
    expect(impossible.suggestedTargetPlays).toBe(3);
    expect(impossible.extraWindowMinutesNeeded).toBe(21);

    const complete = assessRecovery({
      targetPlays: 3, observedPlays: 4, windowStartMs: WIN_START, windowEndMs: WIN_END,
      nowMs: Date.parse('2027-01-02T09:40:00Z'), spotDurationMs: 30_000, minBaseClipMs: 120_000,
      maxPlaysPerHour: 6, currentEveryMinutes: 15,
    });
    expect(complete.status).toBe('complete');
  });
});
