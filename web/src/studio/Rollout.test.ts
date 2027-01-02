import { describe, expect, it } from 'vitest';
import type { Device, MediaAsset, Playlist, ProofOfPlayRecord, Template, TemplateSchedule } from '../types';
import {
  canExpandRollout,
  clearJournalSafe,
  createRolloutJournal,
  evaluatePilotVerification,
  findInterveningSchedules,
  getEligibleDevices,
  getUniqueTargetMediaIds,
  isScheduleActiveAt,
  isTemplateValidUnexpired,
  loadJournalSafe,
  saveJournalSafe,
  validateBatchBeforePatch,
  validateRollbackDevice,
  type StorageLike,
} from './rolloutLogic';

const WS = 'ws-alpha';
const NOW = Date.parse('2027-01-02T12:00:00Z');

const mkDevice = (over: Partial<Device> = {}): Device => ({
  id: 'dev-1',
  workspace_id: WS,
  name: 'Lobby Screen',
  hostname: 'lobby-1',
  os_type: 'linux',
  resolution: '1920x1080',
  app_version: '1.0.0',
  pairing_status: 'approved',
  pub_ed25519: 'pub',
  template_id: 'tpl-prev',
  status: 'online',
  telemetry_json: '{}',
  created_at: '2026-01-01T00:00:00Z',
  ...over,
});

const mkTemplate = (id: string, playlistId: string, workspace = WS): Template => ({
  id,
  workspace_id: workspace,
  name: id,
  width: 1920,
  height: 1080,
  zones: [
    {
      id: 'z1',
      name: 'Main',
      x: 0,
      y: 0,
      w: 1920,
      h: 1080,
      z_index: 1,
      audio_enabled: true,
      volume: 1,
      interactive: false,
      playlist_id: playlistId,
    },
  ],
  created_at: '2026-01-01T00:00:00Z',
  updated_at: '2026-01-01T00:00:00Z',
});

const mkPlaylist = (id: string, mediaIds: string[], workspace = WS): Playlist => ({
  id,
  workspace_id: workspace,
  name: id,
  sync_enabled: false,
  epoch_anchor_ms: 0,
  items: mediaIds.map((media_id, i) => ({
    id: `${id}-item-${i}`,
    media_id,
    type: 'video',
    duration_ms: 10000,
    order: i,
  })),
  created_at: '2026-01-01T00:00:00Z',
  updated_at: '2026-01-01T00:00:00Z',
});

const mkMedia = (id: string, over: Partial<MediaAsset> = {}): MediaAsset => ({
  id,
  workspace_id: WS,
  filename: `${id}.mp4`,
  mime_type: 'video/mp4',
  size_bytes: 1024,
  duration_ms: 10000,
  sha256_hash: `hash-${id}`,
  created_at: '2026-01-01T00:00:00Z',
  ...over,
});

const mkSchedule = (over: Partial<TemplateSchedule> = {}): TemplateSchedule => ({
  id: 'sch-1',
  workspace_id: WS,
  name: 'Lunch Promo',
  template_id: 'tpl-other',
  target_device_ids: ['dev-1'],
  start_hhmm: '09:00',
  end_hhmm: '18:00',
  priority: 10,
  enabled: true,
  ...over,
});

const mkProof = (over: Partial<ProofOfPlayRecord> = {}): ProofOfPlayRecord => ({
  id: 'pop-1',
  device_id: 'dev-1',
  zone_id: 'z1',
  media_id: 'media-target-only',
  filename: 'target.mp4',
  started_at_utc: '2027-01-02T12:00:00Z',
  ended_at_utc: '2027-01-02T12:00:10Z',
  played_ms: 10000,
  ...over,
});

const mkMemoryStorage = (): StorageLike => {
  const store = new Map<string, string>();
  return {
    getItem: (k) => store.get(k) ?? null,
    setItem: (k, v) => {
      store.set(k, v);
    },
    removeItem: (k) => {
      store.delete(k);
    },
  };
};

describe('rolloutLogic', () => {
  const tplPrev = mkTemplate('tpl-prev', 'pl-prev');
  const tplTarget = mkTemplate('tpl-target', 'pl-target');
  const playlists = [
    mkPlaylist('pl-prev', ['media-shared', 'media-old']),
    mkPlaylist('pl-target', ['media-shared', 'media-target-only']),
  ];
  const media = [
    mkMedia('media-shared'),
    mkMedia('media-old', { expires_at: '2027-06-01T00:00:00Z' }),
    mkMedia('media-target-only'),
  ];

  it('filters eligible devices enforcing workspace isolation, approval, unlock, and valid previous template', () => {
    const devices = [
      mkDevice({ id: 'ok-1', template_id: 'tpl-prev' }),
      mkDevice({ id: 'locked-1', assignment_locked: true }),
      mkDevice({ id: 'pending-1', pairing_status: 'pending' }),
      mkDevice({ id: 'other-ws', workspace_id: 'ws-beta' }),
      mkDevice({ id: 'already-target', template_id: 'tpl-target' }),
      mkDevice({ id: 'no-prev', template_id: undefined }),
      mkDevice({ id: 'missing-prev', template_id: 'tpl-deleted' }),
    ];
    const { eligible, ineligible } = getEligibleDevices(WS, 'tpl-target', devices, [tplPrev, tplTarget], playlists, media, NOW);
    expect(eligible.map((d) => d.id)).toEqual(['ok-1']);
    expect(ineligible.find((i) => i.device.id === 'locked-1')?.reason).toBe('device_locked');
    expect(ineligible.find((i) => i.device.id === 'pending-1')?.reason).toBe('device_unapproved');
    expect(ineligible.some((i) => i.device.id === 'other-ws')).toBe(false);
  });

  it('computes unique target media excluding media shared with previous template', () => {
    const unique = getUniqueTargetMediaIds(tplTarget, tplPrev, playlists);
    expect([...unique]).toEqual(['media-target-only']);
  });

  it('evaluates pilot verification requiring fresh positive proof for unique target media after deploy', () => {
    const dev1 = mkDevice({ id: 'dev-1', template_id: 'tpl-prev' });
    const dev2 = mkDevice({ id: 'dev-2', template_id: 'tpl-prev' });
    const journal = createRolloutJournal(WS, tplTarget, [dev1, dev2], new Set(['dev-1']), [tplPrev, tplTarget], [], { minPlayedMs: 1000, minProofCount: 1 }, NOW);
    const deployedEntry = { ...journal.devices[0]!, status: 'deployed' as const, deployedAtMs: NOW };
    const freshDevs = [mkDevice({ id: 'dev-1', template_id: 'tpl-target' }), dev2];

    // Proof for shared media must NOT pass
    const sharedOnly = evaluatePilotVerification(
      deployedEntry,
      journal,
      freshDevs,
      [tplPrev, tplTarget],
      playlists,
      [],
      [mkProof({ media_id: 'media-shared' })],
      NOW + 60_000,
    );
    expect(sharedOnly.ok).toBe(false);
    expect(sharedOnly.reason).toBe('missing_evidence');

    // Proof started before deployment must NOT pass
    const staleProof = evaluatePilotVerification(
      deployedEntry,
      journal,
      freshDevs,
      [tplPrev, tplTarget],
      playlists,
      [],
      [mkProof({ started_at_utc: '2027-01-02T11:59:00Z' })],
      NOW + 60_000,
    );
    expect(staleProof.ok).toBe(false);
    expect(staleProof.reason).toBe('missing_evidence');

    // Non-positive played_ms must NOT pass
    const zeroPlayed = evaluatePilotVerification(
      deployedEntry,
      journal,
      freshDevs,
      [tplPrev, tplTarget],
      playlists,
      [],
      [mkProof({ played_ms: 0 })],
      NOW + 60_000,
    );
    expect(zeroPlayed.ok).toBe(false);

    // Valid new positive proof for unique media passes
    const passed = evaluatePilotVerification(
      deployedEntry,
      journal,
      freshDevs,
      [tplPrev, tplTarget],
      playlists,
      [],
      [mkProof()],
      NOW + 60_000,
    );
    expect(passed.ok).toBe(true);
    expect(passed.evidence?.latestMediaId).toBe('media-target-only');
  });

  it('blocks pilot verification and expansion on intervening assignment or schedule', () => {
    const dev1 = mkDevice({ id: 'dev-1', template_id: 'tpl-prev' });
    const dev2 = mkDevice({ id: 'dev-2', template_id: 'tpl-prev' });
    const journal = createRolloutJournal(WS, tplTarget, [dev1, dev2], new Set(['dev-1']), [tplPrev, tplTarget], [], { minPlayedMs: 1, minProofCount: 1 }, NOW);
    const deployedEntry = { ...journal.devices[0]!, status: 'deployed' as const, deployedAtMs: NOW };

    // Intervening assignment
    const drifted = evaluatePilotVerification(
      deployedEntry,
      journal,
      [mkDevice({ id: 'dev-1', template_id: 'tpl-other' })],
      [tplPrev, tplTarget],
      playlists,
      [],
      [mkProof()],
      NOW + 60_000,
    );
    expect(drifted.ok).toBe(false);
    expect(drifted.reason).toBe('intervening_assignment');

    // Intervening active schedule
    const scheduled = evaluatePilotVerification(
      deployedEntry,
      journal,
      [mkDevice({ id: 'dev-1', template_id: 'tpl-target' })],
      [tplPrev, tplTarget],
      playlists,
      [mkSchedule()],
      [mkProof()],
      NOW + 60_000,
    );
    expect(scheduled.ok).toBe(false);
    expect(scheduled.reason).toBe('intervening_schedule');

    // Expansion gate blocked while pilot unverified
    expect(canExpandRollout(journal).allowed).toBe(false);
    const verifiedJournal = {
      ...journal,
      devices: [{ ...deployedEntry, status: 'verified' as const }, journal.devices[1]!],
    };
    expect(canExpandRollout(verifiedJournal).allowed).toBe(true);

    // Pre-write validation still rejects wave expansion if pilot drifted or wave device locked
    const batchCheck = validateBatchBeforePatch(
      'wave',
      verifiedJournal,
      ['dev-2'],
      [mkDevice({ id: 'dev-1', template_id: 'tpl-target' }), mkDevice({ id: 'dev-2', template_id: 'tpl-prev', assignment_locked: true })],
      [tplPrev, tplTarget],
      [],
      NOW + 60_000,
    );
    expect(batchCheck.ok).toBe(false);
    expect(batchCheck.errors).toEqual([{ deviceId: 'dev-2', reason: 'device_locked' }]);
  });

  it('checks overnight schedules and intervening schedule creation', () => {
    const overnight = mkSchedule({ start_hhmm: '22:00', end_hhmm: '06:00' });
    expect(isScheduleActiveAt(overnight, Date.parse('2027-01-02T23:30:00Z'))).toBe(true);
    expect(isScheduleActiveAt(overnight, Date.parse('2027-01-02T12:00:00Z'))).toBe(false);

    const newlyAdded = mkSchedule({ id: 'sch-new', start_hhmm: '22:00', end_hhmm: '23:00', created_at: '2027-01-02T12:01:00Z' });
    expect(findInterveningSchedules('dev-1', 'tpl-target', WS, [newlyAdded], NOW, NOW + 60_000, new Set())).toHaveLength(1);
  });

  it('enforces per-device rollback only when still assigned target, unlocked, and previous template is valid unexpired', () => {
    const dev1 = mkDevice({ id: 'dev-1', template_id: 'tpl-prev' });
    const journal = createRolloutJournal(WS, tplTarget, [dev1], new Set(['dev-1']), [tplPrev, tplTarget], [], { minPlayedMs: 1, minProofCount: 1 }, NOW);
    const entry = { ...journal.devices[0]!, status: 'deployed' as const, deployedAtMs: NOW };

    // Valid rollback
    const ok = validateRollbackDevice(entry, journal, [mkDevice({ id: 'dev-1', template_id: 'tpl-target' })], [tplPrev, tplTarget], playlists, media, NOW);
    expect(ok.ok).toBe(true);

    // Reject if no longer assigned target
    const changed = validateRollbackDevice(entry, journal, [mkDevice({ id: 'dev-1', template_id: 'tpl-other' })], [tplPrev, tplTarget], playlists, media, NOW);
    expect(changed).toEqual({ ok: false, reason: 'not_assigned_target' });

    // Reject if locked
    const locked = validateRollbackDevice(entry, journal, [mkDevice({ id: 'dev-1', template_id: 'tpl-target', assignment_locked: true })], [tplPrev, tplTarget], playlists, media, NOW);
    expect(locked).toEqual({ ok: false, reason: 'device_locked' });

    // Reject if previous template media all expired
    const expiredMedia = [
      mkMedia('media-shared', { expires_at: '2026-01-01T00:00:00Z' }),
      mkMedia('media-old', { expires_at: '2026-06-01T00:00:00Z' }),
    ];
    expect(isTemplateValidUnexpired('tpl-prev', WS, [tplPrev], playlists, expiredMedia, NOW)).toEqual({
      valid: false,
      reason: 'template_expired',
    });
    const expCheck = validateRollbackDevice(entry, journal, [mkDevice({ id: 'dev-1', template_id: 'tpl-target' })], [tplPrev, tplTarget], playlists, expiredMedia, NOW);
    expect(expCheck).toEqual({ ok: false, reason: 'template_expired' });
  });

  it('persists per-workspace recovery journal safely and prevents stale or cross-run clobbering', () => {
    const storage = mkMemoryStorage();
    const dev1 = mkDevice({ id: 'dev-1', template_id: 'tpl-prev' });
    const j1 = createRolloutJournal(WS, tplTarget, [dev1], new Set(['dev-1']), [tplPrev, tplTarget], [], { minPlayedMs: 1, minProofCount: 1 }, NOW);
    const saved1 = saveJournalSafe(storage, WS, j1, 0, NOW);
    expect(saved1.ok).toBe(true);
    if (!saved1.ok) return;

    // Isolated per workspace
    expect(loadJournalSafe(storage, 'ws-other')).toBeNull();
    expect(loadJournalSafe(storage, WS)?.revision).toBe(1);

    // Update to deployed (rev 2)
    const deployedJ = { ...saved1.journal, devices: [{ ...saved1.journal.devices[0]!, status: 'deployed' as const, deployedAtMs: NOW }] };
    const saved2 = saveJournalSafe(storage, WS, deployedJ, 1, NOW + 1000);
    expect(saved2.ok).toBe(true);

    // Stale revision write rejected without clobbering
    const staleWrite = saveJournalSafe(storage, WS, saved1.journal, 1, NOW + 2000);
    expect(staleWrite.ok).toBe(false);
    if (!staleWrite.ok) expect(staleWrite.reason).toBe('journal_conflict');
    expect(loadJournalSafe(storage, WS)?.revision).toBe(2);

    // New run cannot clobber active deployed journal
    const j2 = createRolloutJournal(WS, tplTarget, [dev1], new Set(['dev-1']), [tplPrev, tplTarget], [], { minPlayedMs: 1, minProofCount: 1 }, NOW + 3000);
    const clobber = saveJournalSafe(storage, WS, j2, 0, NOW + 3000);
    expect(clobber.ok).toBe(false);
    if (!clobber.ok) expect(clobber.reason).toBe('active_journal_exists');

    // Clear fails on stale revision, succeeds on matching revision
    expect(clearJournalSafe(storage, WS, j1.runId, 1).ok).toBe(false);
    expect(clearJournalSafe(storage, WS, j1.runId, 2).ok).toBe(true);
    expect(loadJournalSafe(storage, WS)).toBeNull();
  });
});
