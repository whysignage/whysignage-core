import type { ItemScheduleRule, MediaAsset, Playlist, PlaylistItemSpec, ProofOfPlayRecord } from '../types';

export const HOUR_MS = 3_600_000;
export const MAX_GENERATED_ITEMS = 600;
const STATIC_TYPES = new Set<PlaylistItemSpec['type']>(['image', 'video', 'audio', 'pdf']);

export type CampaignIssueCode =
  | 'wrong_workspace' | 'missing_playlist' | 'smart_playlist' | 'empty_playlist'
  | 'scheduled_item' | 'infinite_item' | 'non_static_item' | 'missing_base_media'
  | 'inactive_base_media' | 'expired_base_media' | 'already_includes_spot'
  | 'missing_spot' | 'unsupported_spot_type' | 'invalid_spot_duration'
  | 'inactive_spot' | 'expired_spot' | 'invalid_window' | 'invalid_constraints'
  | 'rate_interval_conflict' | 'impossible_target' | 'impossible_recovery'
  | 'clip_exceeds_interval' | 'unpackable_interval' | 'too_many_items';

export interface CampaignIssue { code: CampaignIssueCode; detail?: string; }
export interface ExpectedPlay { index: number; startMs: number; endMs: number; }

export interface CampaignPlanInput {
  workspace: string;
  basePlaylist?: Playlist;
  targetMedia?: MediaAsset;
  mediaCatalog: MediaAsset[];
  everyMinutes: number;
  targetPlays: number;
  maxPlaysPerHour: number;
  downtimeMinutes: number;
  windowStartMs: number;
  windowEndMs: number;
  nowMs: number;
  copyName?: string;
  generateId?: () => string;
}

export interface CampaignPlanResult {
  ok: boolean;
  issues: CampaignIssue[];
  expectedPlays: ExpectedPlay[];
  recoveryPlays: number;
  cycleDurationMs: number;
  minBlockMs: number;
  maxBlockMs: number;
  peakPlaysPerHour: number;
  spotCountInCopy: number;
  minBaseClipMs: number;
  playlistPayload?: Partial<Playlist>;
}

export interface ProofTrackingSummary {
  matchedEvents: ProofOfPlayRecord[];
  playCount: number;
  totalPlayedMs: number;
  lastPlayedAtMs: number | null;
}

export interface RecoveryAssessment {
  status: 'complete' | 'feasible' | 'impossible';
  remainingPlays: number;
  remainingMs: number;
  maxRecoverablePlays: number;
  suggestedEveryMinutes: number | null;
  suggestedTargetPlays: number;
  extraWindowMinutesNeeded: number;
}

export function hasScheduleRule(rule?: ItemScheduleRule): boolean {
  if (!rule) return false;
  return Boolean(
    rule.start_date || rule.end_date || rule.start_hhmm || rule.end_hhmm || (rule.days_of_week && rule.days_of_week.length > 0),
  );
}

export function isMediaInactive(asset: MediaAsset): boolean {
  return Boolean(asset.archived_at) || (!!asset.approval_status && asset.approval_status.toLowerCase() !== 'approved');
}

export function isMediaUnavailableForWindow(asset: MediaAsset, startMs: number, endMs: number, nowMs: number): boolean {
  if (asset.expires_at) {
    const exp = Date.parse(asset.expires_at);
    if (!Number.isFinite(exp) || exp <= nowMs || exp < endMs) return true;
  }
  if (asset.valid_from) {
    const vf = Date.parse(asset.valid_from);
    if (!Number.isFinite(vf) || vf > startMs) return true;
  }
  return false;
}

export function parseLocalWindow(dateStr: string, startHHMM: string, endHHMM: string): { startMs: number; endMs: number } | null {
  const dm = /^(\d{4})-(\d{2})-(\d{2})$/.exec(dateStr);
  const sm = /^(\d{2}):(\d{2})$/.exec(startHHMM);
  const em = /^(\d{2}):(\d{2})$/.exec(endHHMM);
  if (!dm || !sm || !em) return null;
  const [y, mo, d] = [Number(dm[1]), Number(dm[2]), Number(dm[3])];
  const [sh, smin, eh, emin] = [Number(sm[1]), Number(sm[2]), Number(em[1]), Number(em[2])];
  if (sh > 23 || smin > 59 || eh > 23 || emin > 59) return null;
  const start = new Date(y, mo - 1, d, sh, smin, 0, 0);
  const end = new Date(y, mo - 1, d, eh, emin, 0, 0);
  if (start.getFullYear() !== y || start.getMonth() !== mo - 1 || start.getDate() !== d) return null;
  return { startMs: start.getTime(), endMs: end.getTime() };
}

export function addMinutesToHHMM(hhmm: string, extraMinutes: number): string | null {
  const m = /^(\d{2}):(\d{2})$/.exec(hhmm);
  if (!m || !Number.isFinite(extraMinutes) || extraMinutes < 0) return null;
  const total = Number(m[1]) * 60 + Number(m[2]) + Math.ceil(extraMinutes);
  if (total >= 24 * 60) return null;
  return `${String(Math.floor(total / 60)).padStart(2, '0')}:${String(total % 60).padStart(2, '0')}`;
}

export function computePlaylistSnapshot(playlist: Playlist): string {
  const items = [...playlist.items]
    .sort((a, b) => a.order - b.order)
    .map((i) => ({ id: i.id, media_id: i.media_id ?? '', type: i.type, duration_ms: i.duration_ms, infinite: Boolean(i.infinite), order: i.order, schedule_rule: i.schedule_rule ?? null }));
  return JSON.stringify({ id: playlist.id, workspace_id: playlist.workspace_id, updated_at: playlist.updated_at, smart_rule: playlist.smart_rule ?? '', items });
}

export function isPlaylistStale(expectedSnapshot: string, latest: Playlist | undefined, workspace: string): boolean {
  return !latest || latest.workspace_id !== workspace || computePlaylistSnapshot(latest) !== expectedSnapshot;
}

function emptyResult(issues: CampaignIssue[]): CampaignPlanResult {
  return { ok: false, issues, expectedPlays: [], recoveryPlays: 0, cycleDurationMs: 0, minBlockMs: 0, maxBlockMs: 0, peakPlaysPerHour: 0, spotCountInCopy: 0, minBaseClipMs: 0 };
}

export function buildCampaignPlan(input: CampaignPlanInput): CampaignPlanResult {
  const issues: CampaignIssue[] = [];
  const { workspace, basePlaylist, targetMedia, mediaCatalog, everyMinutes, targetPlays, maxPlaysPerHour, downtimeMinutes, windowStartMs, windowEndMs, nowMs } = input;
  const generateId = input.generateId ?? (() => crypto.randomUUID());

  const validWindow = Number.isFinite(windowStartMs) && Number.isFinite(windowEndMs) && windowEndMs > windowStartMs;
  if (!validWindow) issues.push({ code: 'invalid_window' });
  const windowMs = validWindow ? windowEndMs - windowStartMs : 0;
  const downtimeMs = downtimeMinutes * 60_000;
  if (
    !Number.isFinite(everyMinutes) || everyMinutes <= 0 ||
    !Number.isInteger(targetPlays) || targetPlays < 1 ||
    !Number.isInteger(maxPlaysPerHour) || maxPlaysPerHour < 1 ||
    !Number.isFinite(downtimeMinutes) || downtimeMinutes < 0 ||
    (validWindow && downtimeMs >= windowMs)
  ) issues.push({ code: 'invalid_constraints' });

  if (!targetMedia) issues.push({ code: 'missing_spot' });
  else {
    if (targetMedia.workspace_id !== workspace) issues.push({ code: 'wrong_workspace', detail: targetMedia.filename });
    if (!targetMedia.mime_type.startsWith('image/') && !targetMedia.mime_type.startsWith('video/')) issues.push({ code: 'unsupported_spot_type', detail: targetMedia.mime_type });
    if (!Number.isFinite(targetMedia.duration_ms) || targetMedia.duration_ms <= 0) issues.push({ code: 'invalid_spot_duration', detail: targetMedia.filename });
    if (isMediaInactive(targetMedia)) issues.push({ code: 'inactive_spot', detail: targetMedia.filename });
    if (validWindow && isMediaUnavailableForWindow(targetMedia, windowStartMs, windowEndMs, nowMs)) issues.push({ code: 'expired_spot', detail: targetMedia.filename });
  }

  const wsMediaMap = new Map(mediaCatalog.filter((m) => m.workspace_id === workspace).map((m) => [m.id, m]));
  let orderedBase: PlaylistItemSpec[] = [];
  if (!basePlaylist) issues.push({ code: 'missing_playlist' });
  else {
    if (basePlaylist.workspace_id !== workspace) issues.push({ code: 'wrong_workspace', detail: basePlaylist.name });
    if (basePlaylist.smart_rule?.trim()) issues.push({ code: 'smart_playlist', detail: basePlaylist.name });
    if (!basePlaylist.items || basePlaylist.items.length === 0) issues.push({ code: 'empty_playlist', detail: basePlaylist.name });
    else {
      orderedBase = [...basePlaylist.items].sort((a, b) => a.order - b.order);
      for (const item of orderedBase) {
        if (hasScheduleRule(item.schedule_rule)) issues.push({ code: 'scheduled_item', detail: item.id });
        if (item.infinite || !Number.isFinite(item.duration_ms) || item.duration_ms <= 0) issues.push({ code: 'infinite_item', detail: item.id });
        if (!STATIC_TYPES.has(item.type)) issues.push({ code: 'non_static_item', detail: item.type });
        if (targetMedia && item.media_id === targetMedia.id) issues.push({ code: 'already_includes_spot', detail: targetMedia.filename });
        const asset = item.media_id ? wsMediaMap.get(item.media_id) : undefined;
        if (!asset) issues.push({ code: 'missing_base_media', detail: item.media_id ?? item.id });
        else {
          if (isMediaInactive(asset)) issues.push({ code: 'inactive_base_media', detail: asset.filename });
          if (validWindow && isMediaUnavailableForWindow(asset, windowStartMs, windowEndMs, nowMs)) issues.push({ code: 'expired_base_media', detail: asset.filename });
        }
      }
    }
  }
  if (issues.length > 0 || !basePlaylist || !targetMedia) return emptyResult(issues);

  const spotMs = targetMedia.duration_ms;
  const activeMs = windowMs - downtimeMs;
  const maxIntervalMs = Math.floor(everyMinutes * 60_000);
  const minCycleMs = Math.ceil(HOUR_MS / maxPlaysPerHour);
  if (minCycleMs > maxIntervalMs) issues.push({ code: 'rate_interval_conflict', detail: `${(minCycleMs / 60_000).toFixed(1)}m > ${everyMinutes}m` });
  const maxFullPlays = windowMs < spotMs ? 0 : 1 + Math.floor((windowMs - spotMs) / minCycleMs);
  if (maxFullPlays < targetPlays) issues.push({ code: 'impossible_target', detail: `${maxFullPlays}/${targetPlays}` });
  const maxActivePlays = activeMs < spotMs ? 0 : 1 + Math.floor((activeMs - spotMs) / minCycleMs);
  if (maxFullPlays >= targetPlays && maxActivePlays < targetPlays) issues.push({ code: 'impossible_recovery', detail: `${maxActivePlays}/${targetPlays}` });
  if (issues.length > 0) return emptyResult(issues);

  const targetCycleMs = targetPlays > 1 ? Math.floor((activeMs - spotMs) / (targetPlays - 1)) : maxIntervalMs;
  const allowedMaxCycleMs = Math.min(maxIntervalMs, targetCycleMs);
  for (const clip of orderedBase) {
    if (spotMs + clip.duration_ms > allowedMaxCycleMs) {
      const name = (clip.media_id && wsMediaMap.get(clip.media_id)?.filename) || clip.id;
      issues.push({ code: 'clip_exceeds_interval', detail: name });
    }
  }
  if (issues.length > 0) return emptyResult(issues);

  const blocks: { clips: PlaylistItemSpec[]; durationMs: number }[] = [];
  const visited = new Set<number>();
  let cursor = 0;
  let totalItemCount = 0;
  while (!visited.has(cursor)) {
    visited.add(cursor);
    const clips: PlaylistItemSpec[] = [];
    let dur = spotMs;
    while (dur + orderedBase[cursor].duration_ms <= allowedMaxCycleMs) {
      clips.push(orderedBase[cursor]);
      dur += orderedBase[cursor].duration_ms;
      cursor = (cursor + 1) % orderedBase.length;
      if (totalItemCount + 1 + clips.length > MAX_GENERATED_ITEMS) return emptyResult([{ code: 'too_many_items', detail: `>${MAX_GENERATED_ITEMS}` }]);
    }
    if (clips.length === 0 || dur < minCycleMs) return emptyResult([{ code: 'unpackable_interval', detail: `${(dur / 60_000).toFixed(1)}m` }]);
    blocks.push({ clips, durationMs: dur });
    totalItemCount += 1 + clips.length;
  }

  const generatedItems: PlaylistItemSpec[] = [];
  const spotType: 'video' | 'image' = targetMedia.mime_type.startsWith('video/') ? 'video' : 'image';
  for (const block of blocks) {
    generatedItems.push({
      id: generateId(), media_id: targetMedia.id, type: spotType, duration_ms: spotMs,
      infinite: false, order: generatedItems.length, audio_enabled: targetMedia.has_audio ?? false,
    });
    for (const src of block.clips) {
      generatedItems.push({
        id: generateId(), media_id: src.media_id, type: src.type, duration_ms: src.duration_ms,
        infinite: false, order: generatedItems.length, transition: src.transition,
        transition_direction: src.transition_direction, transition_override: src.transition_override,
        audio_enabled: src.audio_enabled, interactive_override: src.interactive_override,
      });
    }
  }

  const cycleDurationMs = blocks.reduce((acc, b) => acc + b.durationMs, 0);
  const expectedPlays: ExpectedPlay[] = [];
  for (let t = windowStartMs, bi = 0; t + spotMs <= windowEndMs; bi = (bi + 1) % blocks.length) {
    expectedPlays.push({ index: expectedPlays.length + 1, startMs: t, endMs: t + spotMs });
    t += blocks[bi].durationMs;
  }
  const recoveryPlays = expectedPlays.filter((p) => p.endMs <= windowStartMs + activeMs).length;

  const loopHorizon = Math.max(windowMs, 2 * HOUR_MS + cycleDurationMs);
  const loopStarts: number[] = [];
  for (let t = 0, bi = 0; t < loopHorizon; bi = (bi + 1) % blocks.length) {
    loopStarts.push(t);
    t += blocks[bi].durationMs;
  }
  let peakPlaysPerHour = 0;
  for (let l = 0, r = 0; r < loopStarts.length; r++) {
    while (loopStarts[r] - loopStarts[l] >= HOUR_MS) l++;
    peakPlaysPerHour = Math.max(peakPlaysPerHour, r - l + 1);
  }
  if (peakPlaysPerHour > maxPlaysPerHour) return emptyResult([{ code: 'rate_interval_conflict', detail: `${peakPlaysPerHour}/${maxPlaysPerHour}` }]);
  if (expectedPlays.length < targetPlays) return emptyResult([{ code: 'impossible_target', detail: `${expectedPlays.length}/${targetPlays}` }]);
  if (recoveryPlays < targetPlays) return emptyResult([{ code: 'impossible_recovery', detail: `${recoveryPlays}/${targetPlays}` }]);

  const name = input.copyName?.trim() || `${basePlaylist.name} + ${targetMedia.filename} (${everyMinutes}m)`;
  return {
    ok: true, issues: [], expectedPlays, recoveryPlays, cycleDurationMs,
    minBlockMs: Math.min(...blocks.map((b) => b.durationMs)),
    maxBlockMs: Math.max(...blocks.map((b) => b.durationMs)),
    peakPlaysPerHour, spotCountInCopy: blocks.length,
    minBaseClipMs: Math.min(...orderedBase.map((c) => c.duration_ms)),
    playlistPayload: {
      workspace_id: workspace, name, sync_enabled: basePlaylist.sync_enabled,
      epoch_anchor_ms: basePlaylist.epoch_anchor_ms, default_transition: basePlaylist.default_transition,
      default_transition_direction: basePlaylist.default_transition_direction,
      items: generatedItems, smart_rule: '', smart_sort: '',
    },
  };
}

export function summarizeProofOfPlay(
  records: ProofOfPlayRecord[], deviceId: string, mediaId: string, windowStartMs: number, windowEndMs: number,
): ProofTrackingSummary {
  const seen = new Set<string>();
  const matched: { rec: ProofOfPlayRecord; startMs: number }[] = [];
  for (const rec of records) {
    if (seen.has(rec.id) || rec.device_id !== deviceId || rec.media_id !== mediaId) continue;
    if (!Number.isFinite(rec.played_ms) || rec.played_ms <= 0) continue;
    const startMs = Date.parse(rec.started_at_utc);
    if (!Number.isFinite(startMs) || startMs < windowStartMs || startMs >= windowEndMs) continue;
    seen.add(rec.id);
    matched.push({ rec, startMs });
  }
  matched.sort((a, b) => a.startMs - b.startMs);
  return {
    matchedEvents: matched.map((m) => m.rec),
    playCount: matched.length,
    totalPlayedMs: matched.reduce((sum, m) => sum + m.rec.played_ms, 0),
    lastPlayedAtMs: matched.length > 0 ? matched[matched.length - 1].startMs : null,
  };
}

export function assessRecovery(params: {
  targetPlays: number; observedPlays: number; windowStartMs: number; windowEndMs: number;
  nowMs: number; spotDurationMs: number; minBaseClipMs: number; maxPlaysPerHour: number; currentEveryMinutes: number;
}): RecoveryAssessment {
  const remainingPlays = Math.max(0, params.targetPlays - params.observedPlays);
  const remainingMs = Math.max(0, params.windowEndMs - Math.max(params.nowMs, params.windowStartMs));
  if (remainingPlays === 0) {
    return { status: 'complete', remainingPlays: 0, remainingMs, maxRecoverablePlays: 0, suggestedEveryMinutes: null, suggestedTargetPlays: params.targetPlays, extraWindowMinutesNeeded: 0 };
  }
  const minCycleMs = Math.max(Math.ceil(HOUR_MS / Math.max(1, params.maxPlaysPerHour)), params.spotDurationMs + Math.max(0, params.minBaseClipMs));
  const maxRecoverablePlays = remainingMs < params.spotDurationMs ? 0 : 1 + Math.floor((remainingMs - params.spotDurationMs) / minCycleMs);
  if (maxRecoverablePlays >= remainingPlays) {
    const reqCycleMs = remainingPlays > 1 ? Math.floor((remainingMs - params.spotDurationMs) / (remainingPlays - 1)) : params.currentEveryMinutes * 60_000;
    const minAllowedMin = Math.ceil((minCycleMs / 60_000) * 10) / 10;
    const reqMin = Math.floor((reqCycleMs / 60_000) * 10) / 10;
    const suggested = Math.min(params.currentEveryMinutes, Math.max(minAllowedMin, reqMin));
    return { status: 'feasible', remainingPlays, remainingMs, maxRecoverablePlays, suggestedEveryMinutes: suggested < params.currentEveryMinutes ? suggested : null, suggestedTargetPlays: params.targetPlays, extraWindowMinutesNeeded: 0 };
  }
  const neededMs = params.spotDurationMs + Math.max(0, remainingPlays - 1) * minCycleMs;
  return {
    status: 'impossible', remainingPlays, remainingMs, maxRecoverablePlays, suggestedEveryMinutes: null,
    suggestedTargetPlays: params.observedPlays + maxRecoverablePlays,
    extraWindowMinutesNeeded: Math.max(1, Math.ceil((neededMs - remainingMs) / 60_000)),
  };
}
