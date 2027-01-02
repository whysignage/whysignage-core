import type { Device, MediaAsset, Playlist, ProofOfPlayRecord, Template, TemplateSchedule } from '../types';

export type RolloutRole = 'pilot' | 'wave';
export type DeviceRolloutStatus =
  | 'pending'
  | 'deployed'
  | 'verified'
  | 'deploy_failed'
  | 'rolled_back'
  | 'rollback_failed';

export interface EvidenceSummary {
  count: number;
  latestMediaId: string;
  latestFilename: string;
  latestStartedAt: string;
  totalPlayedMs: number;
}

export interface RolloutDeviceEntry {
  deviceId: string;
  deviceName: string;
  role: RolloutRole;
  prevTemplateId: string;
  prevTemplateName: string;
  status: DeviceRolloutStatus;
  deployedAtMs?: number;
  verifiedAtMs?: number;
  rolledBackAtMs?: number;
  reason?: string;
  evidence?: EvidenceSummary;
}

export interface RolloutOptions {
  minPlayedMs: number;
  minProofCount: number;
}

export interface RolloutJournal {
  version: 1;
  workspace: string;
  runId: string;
  revision: number;
  targetTemplateId: string;
  targetTemplateName: string;
  createdAtMs: number;
  updatedAtMs: number;
  options: RolloutOptions;
  baselineScheduleIds: string[];
  devices: RolloutDeviceEntry[];
}

export interface StorageLike {
  getItem(key: string): string | null;
  setItem(key: string, value: string): void;
  removeItem(key: string): void;
}

export const journalKey = (workspace: string): string =>
  `whysignage.rollout.journal.v1:${encodeURIComponent(workspace)}`;

const parseHhmm = (hhmm: string): number | null => {
  const parts = hhmm.split(':');
  if (parts.length !== 2) return null;
  const h = Number(parts[0]);
  const m = Number(parts[1]);
  if (!Number.isInteger(h) || !Number.isInteger(m) || h < 0 || h > 23 || m < 0 || m > 59) return null;
  return h * 60 + m;
};

export function isMediaAssetActive(asset: MediaAsset, nowMs: number): boolean {
  if (asset.archived_at || (asset.approval_status && asset.approval_status !== 'approved')) return false;
  if (asset.expires_at) {
    const exp = Date.parse(asset.expires_at);
    if (!Number.isFinite(exp) || exp <= nowMs) return false;
  }
  if (asset.valid_from) {
    const from = Date.parse(asset.valid_from);
    if (!Number.isFinite(from) || from > nowMs) return false;
  }
  return true;
}

export function extractTemplateMediaIds(template: Template, playlists: Playlist[]): Set<string> {
  const ids = new Set<string>();
  const plMap = new Map(playlists.filter((p) => p.workspace_id === template.workspace_id).map((p) => [p.id, p]));
  for (const zone of template.zones) {
    if (zone.fixed_item?.media_id) ids.add(zone.fixed_item.media_id);
    const pl = plMap.get(zone.playlist_id);
    if (pl) {
      for (const item of pl.items) {
        if (item.media_id) ids.add(item.media_id);
      }
    }
  }
  return ids;
}

export function getUniqueTargetMediaIds(
  target: Template,
  prev: Template | undefined,
  playlists: Playlist[],
): Set<string> {
  const targetIds = extractTemplateMediaIds(target, playlists);
  const prevIds = prev ? extractTemplateMediaIds(prev, playlists) : new Set<string>();
  const unique = new Set<string>();
  for (const id of targetIds) {
    if (!prevIds.has(id)) unique.add(id);
  }
  return unique;
}

export function isTemplateValidUnexpired(
  templateId: string,
  workspace: string,
  templates: Template[],
  playlists: Playlist[],
  media: MediaAsset[],
  nowMs: number,
): { valid: boolean; reason?: string } {
  const tpl = templates.find((t) => t.id === templateId && t.workspace_id === workspace);
  if (!tpl) return { valid: false, reason: 'template_missing' };
  const refIds = extractTemplateMediaIds(tpl, playlists);
  if (!refIds.size || tpl.zones.some(z=>z.playlist_id && !playlists.some(p=>p.id===z.playlist_id && p.workspace_id===workspace))) return {valid:false,reason:'template_missing'};
  const wsMedia = media.filter((m) => m.workspace_id === workspace);
  if (!wsMedia.length) return {valid:false,reason:'template_missing'};
  const mediaMap = new Map(wsMedia.map((m) => [m.id, m]));
  let activeCount = 0;
  for (const id of refIds) {
    const asset = mediaMap.get(id);
    if (asset && isMediaAssetActive(asset, nowMs)) activeCount += 1;
  }
  return activeCount === refIds.size ? { valid: true } : { valid: false, reason: 'template_expired' };
}

export function getEligibleDevices(
  workspace: string,
  targetTemplateId: string,
  devices: Device[],
  templates: Template[],
  playlists: Playlist[],
  media: MediaAsset[],
  nowMs: number,
): { eligible: Device[]; ineligible: Array<{ device: Device; reason: string }> } {
  const eligible: Device[] = [];
  const ineligible: Array<{ device: Device; reason: string }> = [];
  for (const device of devices) {
    if (device.workspace_id !== workspace) continue;
    if (device.pairing_status !== 'approved') {
      ineligible.push({ device, reason: 'device_unapproved' });
    } else if (device.assignment_locked) {
      ineligible.push({ device, reason: 'device_locked' });
    } else if (!device.template_id) {
      ineligible.push({ device, reason: 'no_prev_template' });
    } else if (device.template_id === targetTemplateId) {
      ineligible.push({ device, reason: 'already_on_target' });
    } else {
      const check = isTemplateValidUnexpired(device.template_id, workspace, templates, playlists, media, nowMs);
      if (!check.valid) ineligible.push({ device, reason: check.reason ?? 'template_missing' });
      else eligible.push(device);
    }
  }
  return { eligible, ineligible };
}

export function isScheduleActiveAt(schedule: TemplateSchedule, nowMs: number): boolean {
  if (!schedule.enabled) return false;
  const d = new Date(nowMs);
  const ymd = d.toISOString().slice(0, 10);
  if (schedule.start_date && ymd < schedule.start_date) return false;
  if (schedule.end_date && ymd > schedule.end_date) return false;
  if (schedule.days_of_week && schedule.days_of_week.length > 0 && !schedule.days_of_week.includes(d.getUTCDay())) {
    return false;
  }
  const startMin = parseHhmm(schedule.start_hhmm);
  const endMin = parseHhmm(schedule.end_hhmm);
  if (startMin === null || endMin === null) return false;
  const nowMin = d.getUTCHours() * 60 + d.getUTCMinutes();
  return startMin <= endMin ? nowMin >= startMin && nowMin <= endMin : nowMin >= startMin || nowMin <= endMin;
}

export function findInterveningSchedules(
  deviceId: string,
  targetTemplateId: string,
  workspace: string,
  schedules: TemplateSchedule[],
  sinceMs: number | undefined,
  nowMs: number,
  baselineIds?: ReadonlySet<string>,
): TemplateSchedule[] {
  return schedules.filter((s) => {
    if (s.workspace_id && s.workspace_id !== workspace) return false;
    if (!s.enabled || s.template_id === targetTemplateId || !s.target_device_ids.includes(deviceId)) return false;
    if (isScheduleActiveAt(s, nowMs)) return true;
    if (sinceMs !== undefined && isScheduleActiveAt(s, sinceMs)) return true;
    if (sinceMs !== undefined && s.created_at) {
      const created = Date.parse(s.created_at);
      if (!Number.isNaN(created) && created >= sinceMs) return true;
    }
    return baselineIds !== undefined && !baselineIds.has(s.id);
  });
}

export function createRolloutJournal(
  workspace: string,
  target: Template,
  selectedDevices: Device[],
  pilotIds: ReadonlySet<string>,
  templates: Template[],
  schedules: TemplateSchedule[],
  options: RolloutOptions,
  nowMs: number,
): RolloutJournal {
  const tplMap = new Map(templates.filter((t) => t.workspace_id === workspace).map((t) => [t.id, t.name]));
  const baselineScheduleIds = schedules
    .filter((s) => (!s.workspace_id || s.workspace_id === workspace) && s.enabled)
    .map((s) => s.id);
  return {
    version: 1,
    workspace,
    runId: `run-${nowMs}-${Math.random().toString(36).slice(2, 8)}`,
    revision: 0,
    targetTemplateId: target.id,
    targetTemplateName: target.name,
    createdAtMs: nowMs,
    updatedAtMs: nowMs,
    options: {
      minPlayedMs: Math.max(1, Math.floor(options.minPlayedMs)),
      minProofCount: Math.max(1, Math.floor(options.minProofCount)),
    },
    baselineScheduleIds,
    devices: selectedDevices.map((d) => ({
      deviceId: d.id,
      deviceName: d.name,
      role: pilotIds.has(d.id) ? 'pilot' : 'wave',
      prevTemplateId: d.template_id ?? '',
      prevTemplateName: tplMap.get(d.template_id ?? '') ?? d.template_id ?? '',
      status: 'pending',
    })),
  };
}

export function validateBatchBeforePatch(
  role: RolloutRole,
  journal: RolloutJournal,
  targetIds: string[],
  freshDevices: Device[],
  freshTemplates: Template[],
  freshSchedules: TemplateSchedule[],
  nowMs: number,
): { ok: boolean; errors: Array<{ deviceId: string; reason: string }> } {
  const errors: Array<{ deviceId: string; reason: string }> = [];
  if (!freshTemplates.some((t) => t.id === journal.targetTemplateId && t.workspace_id === journal.workspace)) {
    return { ok: false, errors: [{ deviceId: '*', reason: 'target_template_missing' }] };
  }
  const devMap = new Map(freshDevices.filter((d) => d.workspace_id === journal.workspace).map((d) => [d.id, d]));
  const baseline = new Set(journal.baselineScheduleIds);
  if (role === 'wave') {
    for (const p of journal.devices.filter((d) => d.role === 'pilot')) {
      const dev = devMap.get(p.deviceId);
      if (p.status !== 'verified') errors.push({ deviceId: p.deviceId, reason: 'pilots_not_verified' });
      else if (!dev) errors.push({ deviceId: p.deviceId, reason: 'device_missing' });
      else if (dev.pairing_status !== 'approved') errors.push({ deviceId: p.deviceId, reason: 'device_unapproved' });
      else if (dev.assignment_locked) errors.push({ deviceId: p.deviceId, reason: 'device_locked' });
      else if (dev.template_id !== journal.targetTemplateId) {
        errors.push({ deviceId: p.deviceId, reason: 'intervening_assignment' });
      } else if (
        findInterveningSchedules(
          p.deviceId,
          journal.targetTemplateId,
          journal.workspace,
          freshSchedules,
          p.deployedAtMs ?? journal.createdAtMs,
          nowMs,
          baseline,
        ).length > 0
      ) {
        errors.push({ deviceId: p.deviceId, reason: 'intervening_schedule' });
      }
    }
  }
  const entryMap = new Map(journal.devices.map((d) => [d.deviceId, d]));
  for (const id of targetIds) {
    const entry = entryMap.get(id);
    const dev = devMap.get(id);
    if (!entry || !dev) errors.push({ deviceId: id, reason: 'device_missing' });
    else if (dev.pairing_status !== 'approved') errors.push({ deviceId: id, reason: 'device_unapproved' });
    else if (dev.assignment_locked) errors.push({ deviceId: id, reason: 'device_locked' });
    else if (dev.template_id !== entry.prevTemplateId) errors.push({ deviceId: id, reason: 'stale_assignment' });
    else if (
      findInterveningSchedules(
        id,
        journal.targetTemplateId,
        journal.workspace,
        freshSchedules,
        journal.createdAtMs,
        nowMs,
        baseline,
      ).length > 0
    ) {
      errors.push({ deviceId: id, reason: 'intervening_schedule' });
    }
  }
  return { ok: errors.length === 0, errors };
}

export function evaluatePilotVerification(
  entry: RolloutDeviceEntry,
  journal: RolloutJournal,
  freshDevices: Device[],
  freshTemplates: Template[],
  freshPlaylists: Playlist[],
  freshSchedules: TemplateSchedule[],
  proofs: ProofOfPlayRecord[],
  nowMs: number,
): { ok: boolean; reason?: string; evidence?: EvidenceSummary } {
  if (entry.deployedAtMs === undefined) return { ok: false, reason: 'not_deployed' };
  const dev = freshDevices.find((d) => d.id === entry.deviceId && d.workspace_id === journal.workspace);
  if (!dev) return { ok: false, reason: 'device_missing' };
  if (dev.pairing_status !== 'approved') return { ok: false, reason: 'device_unapproved' };
  if (dev.assignment_locked) return { ok: false, reason: 'device_locked' };
  if (dev.template_id !== journal.targetTemplateId) return { ok: false, reason: 'intervening_assignment' };
  const baseline = new Set(journal.baselineScheduleIds);
  if (
    findInterveningSchedules(
      entry.deviceId,
      journal.targetTemplateId,
      journal.workspace,
      freshSchedules,
      entry.deployedAtMs,
      nowMs,
      baseline,
    ).length > 0
  ) {
    return { ok: false, reason: 'intervening_schedule' };
  }
  const targetTpl = freshTemplates.find((t) => t.id === journal.targetTemplateId && t.workspace_id === journal.workspace);
  if (!targetTpl) return { ok: false, reason: 'target_template_missing' };
  const prevTpl = freshTemplates.find((t) => t.id === entry.prevTemplateId && t.workspace_id === journal.workspace);
  const uniqueMedia = getUniqueTargetMediaIds(targetTpl, prevTpl, freshPlaylists);
  if (uniqueMedia.size === 0) return { ok: false, reason: 'no_unique_target_media' };
  const seen = new Set<string>();
  const matched: ProofOfPlayRecord[] = [];
  for (const p of proofs) {
    if (seen.has(p.id) || p.device_id !== entry.deviceId) continue;
    if (p.played_ms <= 0 || p.played_ms < journal.options.minPlayedMs || !uniqueMedia.has(p.media_id)) continue;
    const startedMs = Date.parse(p.started_at_utc);
    if (!Number.isFinite(startedMs) || startedMs>nowMs || !Number.isFinite(p.played_ms) || startedMs < entry.deployedAtMs) continue;
    seen.add(p.id);
    matched.push(p);
  }
  if (matched.length < journal.options.minProofCount) return { ok: false, reason: 'missing_evidence' };
  matched.sort((a, b) => Date.parse(b.started_at_utc) - Date.parse(a.started_at_utc));
  const latest = matched[0]!;
  return {
    ok: true,
    evidence: {
      count: matched.length,
      latestMediaId: latest.media_id,
      latestFilename: latest.filename,
      latestStartedAt: latest.started_at_utc,
      totalPlayedMs: matched.reduce((sum, item) => sum + item.played_ms, 0),
    },
  };
}

export function canExpandRollout(journal: RolloutJournal): {
  allowed: boolean;
  reason?: string;
  verifiedPilots: number;
  totalPilots: number;
  pendingWave: number;
} {
  const pilots = journal.devices.filter((d) => d.role === 'pilot');
  const verifiedPilots = pilots.filter((d) => d.status === 'verified').length;
  const pendingWave = journal.devices.filter(
    (d) => d.role === 'wave' && (d.status === 'pending' || d.status === 'deploy_failed'),
  ).length;
  if (pilots.length === 0) return { allowed: false, reason: 'no_pilots', verifiedPilots, totalPilots: 0, pendingWave };
  if (verifiedPilots < pilots.length) {
    return { allowed: false, reason: 'pilots_not_verified', verifiedPilots, totalPilots: pilots.length, pendingWave };
  }
  if (pendingWave === 0) {
    return { allowed: false, reason: 'no_pending_wave', verifiedPilots, totalPilots: pilots.length, pendingWave };
  }
  return { allowed: true, verifiedPilots, totalPilots: pilots.length, pendingWave };
}

export function validateRollbackDevice(
  entry: RolloutDeviceEntry,
  journal: RolloutJournal,
  freshDevices: Device[],
  freshTemplates: Template[],
  freshPlaylists: Playlist[],
  media: MediaAsset[],
  nowMs: number,
): { ok: boolean; reason?: string } {
  if (!entry.prevTemplateId) return { ok: false, reason: 'template_missing' };
  const dev = freshDevices.find((d) => d.id === entry.deviceId && d.workspace_id === journal.workspace);
  if (!dev) return { ok: false, reason: 'device_missing' };
  if (dev.pairing_status !== 'approved') return { ok: false, reason: 'device_unapproved' };
  if (dev.assignment_locked) return { ok: false, reason: 'device_locked' };
  if (dev.template_id !== journal.targetTemplateId) return { ok: false, reason: 'not_assigned_target' };
  const prevCheck = isTemplateValidUnexpired(
    entry.prevTemplateId,
    journal.workspace,
    freshTemplates,
    freshPlaylists,
    media,
    nowMs,
  );
  return prevCheck.valid ? { ok: true } : { ok: false, reason: prevCheck.reason ?? 'template_expired' };
}

export const hasActiveRolloutDevices = (journal: RolloutJournal): boolean =>
  journal.devices.some((d) => d.status === 'deployed' || d.status === 'verified' || d.status === 'rollback_failed');

export function loadJournalSafe(storage: StorageLike | null, workspace: string): RolloutJournal | null {
  if (!storage || !workspace) return null;
  try {
    const raw = storage.getItem(journalKey(workspace));
    if (!raw) return null;
    const parsed: unknown = JSON.parse(raw);
    if (
      typeof parsed !== 'object' ||
      parsed === null ||
      (parsed as RolloutJournal).version !== 1 ||
      (parsed as RolloutJournal).workspace !== workspace ||
      typeof (parsed as RolloutJournal).runId !== 'string' ||
      !Array.isArray((parsed as RolloutJournal).devices)
    ) {
      return null;
    }
    return parsed as RolloutJournal;
  } catch {
    return null;
  }
}

export function saveJournalSafe(
  storage: StorageLike | null,
  workspace: string,
  journal: RolloutJournal,
  expectedRevision: number,
  nowMs: number,
  force = false,
): { ok: true; journal: RolloutJournal } | { ok: false; conflict: RolloutJournal | null; reason: string } {
  if (journal.workspace !== workspace) return { ok: false, conflict: null, reason: 'workspace_mismatch' };
  const next: RolloutJournal = { ...journal, revision: expectedRevision + 1, updatedAtMs: nowMs };
  if (!storage) return { ok: true, journal: next };
  const existing = loadJournalSafe(storage, workspace);
  if (existing && !force) {
    if (existing.runId !== journal.runId && hasActiveRolloutDevices(existing)) {
      return { ok: false, conflict: existing, reason: 'active_journal_exists' };
    }
    if (existing.runId === journal.runId && existing.revision > expectedRevision) {
      return { ok: false, conflict: existing, reason: 'journal_conflict' };
    }
  }
  try {
    storage.setItem(journalKey(workspace), JSON.stringify(next));
    return { ok: true, journal: next };
  } catch {
    return { ok: false, conflict: existing, reason: 'storage_error' };
  }
}

export function clearJournalSafe(
  storage: StorageLike | null,
  workspace: string,
  expectedRunId: string,
  expectedRevision: number,
): { ok: boolean; reason?: string } {
  if (!storage) return { ok: true };
  const existing = loadJournalSafe(storage, workspace);
  if (existing && (existing.runId !== expectedRunId || existing.revision > expectedRevision)) {
    return { ok: false, reason: 'journal_conflict' };
  }
  try {
    storage.removeItem(journalKey(workspace));
    return { ok: true };
  } catch {
    return { ok: false, reason: 'storage_error' };
  }
}
