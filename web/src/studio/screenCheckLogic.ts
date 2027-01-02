import type {
  Device,
  ItemScheduleRule,
  MediaAsset,
  Playlist,
  PlaylistItemSpec,
  ProofOfPlayRecord,
  Template,
  TemplateSchedule,
  ZoneSpec,
} from '../types';

export type IssueCode =
  | 'device_not_approved' | 'device_offline' | 'offline_what_if' | 'no_template_assigned'
  | 'template_missing' | 'schedule_tie' | 'missing_playlist' | 'empty_playlist'
  | 'smart_playlist_dynamic' | 'audio_collision' | 'media_missing' | 'media_archived'
  | 'media_pending' | 'media_rejected' | 'media_not_yet_valid' | 'media_expired'
  | 'offline_uncached_likely' | 'offline_cache_assumed' | 'dynamic_uncertainty'
  | 'dynamic_target_missing' | 'offline_dynamic_blocked' | 'before_start_date'
  | 'after_end_date' | 'day_mismatch' | 'outside_time_window' | 'invalid_time'
  | 'media_not_in_active_template' | 'overridden_by_schedule' | 'in_inactive_schedule';

export interface WindowEval {
  active: boolean;
  mode: 'utc' | 'local';
  overnight: boolean;
  overnightCarryover: boolean;
  reason?: IssueCode;
}

export interface ItemCheck {
  item: PlaylistItemSpec;
  label: string;
  status: 'playable' | 'uncertain' | 'blocked';
  reasons: IssueCode[];
  ruleMode?: 'utc' | 'local';
}

export interface ZoneCheck {
  zone: ZoneSpec;
  source: 'fixed' | 'playlist' | 'missing_playlist';
  playlistName?: string;
  status: 'ok' | 'warn' | 'blocked';
  playableCount: number;
  uncertainCount: number;
  totalCount: number;
  audioActive: boolean;
  issues: IssueCode[];
  items: ItemCheck[];
}

export interface MediaWhyResult {
  mediaId: string;
  filename: string;
  verdict: 'showing' | 'conditional' | 'not_showing';
  reasons: IssueCode[];
  activeZoneNames: string[];
  otherTemplateNames: string[];
}

export interface ScreenSimulation {
  device: Device;
  at: Date;
  effectiveOffline: boolean;
  source: 'schedule' | 'fallback' | 'none';
  template?: Template;
  winningSchedule?: TemplateSchedule;
  tiedSchedules: TemplateSchedule[];
  activeSchedules: TemplateSchedule[];
  zones: ZoneCheck[];
  audioCollisionZones: string[];
  globalIssues: IssueCode[];
  mediaWhy?: MediaWhyResult;
}

export interface ProofSummary {
  heartbeatState: 'fresh' | 'stale' | 'offline' | 'never';
  heartbeatAgeMin: number | null;
  lastAnyPlay?: ProofOfPlayRecord;
  lastMediaPlay?: ProofOfPlayRecord;
  totalRecords: number;
}

export interface FleetRow {
  deviceId: string;
  deviceName: string;
  status: string;
  heartbeatState: ProofSummary['heartbeatState'];
  templateName: string;
  source: ScreenSimulation['source'];
  hasTie: boolean;
  audioCollision: boolean;
  playableZones: number;
  totalZones: number;
  mediaVerdict?: MediaWhyResult['verdict'];
  topIssue?: IssueCode;
}

export interface SimulationInput {
  workspace: string;
  device: Device;
  templates: Template[];
  media: MediaAsset[];
  playlists: Playlist[];
  schedules: TemplateSchedule[];
  at: Date;
  now?: Date;
  offlineWhatIf?: boolean;
  mediaId?: string;
}

const DYNAMIC_TYPES = new Set<PlaylistItemSpec['type']>(['web', 'stream', 'databound', 'wayfinder']);
const pad2 = (n: number): string => String(n).padStart(2, '0');
const fmtDate = (y: number, m: number, d: number): string => `${y}-${pad2(m + 1)}-${pad2(d)}`;

export function parseHHMM(raw?: string): number | null {
  if (!raw) return null;
  const m = /^(\d{1,2}):(\d{2})$/.exec(raw.trim());
  if (!m) return null;
  const h = Number(m[1]);
  const min = Number(m[2]);
  if (h === 24 && min === 0) return 1440;
  return h >= 0 && h <= 23 && min >= 0 && min <= 59 ? h * 60 + min : null;
}

function getParts(at: Date, mode: 'utc' | 'local') {
  if (mode === 'utc') {
    const prev = new Date(at.getTime() - 86_400_000);
    return {
      date: fmtDate(at.getUTCFullYear(), at.getUTCMonth(), at.getUTCDate()),
      prevDate: fmtDate(prev.getUTCFullYear(), prev.getUTCMonth(), prev.getUTCDate()),
      dow: at.getUTCDay(),
      prevDow: prev.getUTCDay(),
      min: at.getUTCHours() * 60 + at.getUTCMinutes(),
    };
  }
  const prev = new Date(at.getFullYear(), at.getMonth(), at.getDate() - 1);
  return {
    date: fmtDate(at.getFullYear(), at.getMonth(), at.getDate()),
    prevDate: fmtDate(prev.getFullYear(), prev.getMonth(), prev.getDate()),
    dow: at.getDay(),
    prevDow: prev.getDay(),
    min: at.getHours() * 60 + at.getMinutes(),
  };
}

function checkDateAndDay(date: string, dow: number, r: ItemScheduleRule): IssueCode | undefined {
  if (r.start_date && date < r.start_date) return 'before_start_date';
  if (r.end_date && date > r.end_date) return 'after_end_date';
  if (r.days_of_week && r.days_of_week.length > 0) {
    if (!r.days_of_week.some((d) => ((d % 7) + 7) % 7 === dow)) return 'day_mismatch';
  }
  return undefined;
}

export function evalScheduleWindow(rule: ItemScheduleRule, at: Date): WindowEval {
  const mode: 'utc' | 'local' = (rule.time_mode ?? 'utc').toLowerCase() === 'utc' ? 'utc' : 'local';
  const sMin = rule.start_hhmm ? parseHHMM(rule.start_hhmm) : null;
  const eMin = rule.end_hhmm ? parseHHMM(rule.end_hhmm) : null;
  if ((rule.start_hhmm && sMin === null) || (rule.end_hhmm && eMin === null)) {
    return { active: false, mode, overnight: false, overnightCarryover: false, reason: 'invalid_time' };
  }
  const p = getParts(at, mode);
  if (sMin !== null && eMin !== null && sMin > eMin) {
    if (p.min >= sMin) {
      const err = checkDateAndDay(p.date, p.dow, rule);
      return err
        ? { active: false, mode, overnight: true, overnightCarryover: false, reason: err }
        : { active: true, mode, overnight: true, overnightCarryover: false };
    }
    if (p.min < eMin) {
      const err = checkDateAndDay(p.prevDate, p.prevDow, rule);
      return err
        ? { active: false, mode, overnight: true, overnightCarryover: true, reason: err }
        : { active: true, mode, overnight: true, overnightCarryover: true };
    }
    return { active: false, mode, overnight: true, overnightCarryover: false, reason: 'outside_time_window' };
  }
  const dateErr = checkDateAndDay(p.date, p.dow, rule);
  if (dateErr) return { active: false, mode, overnight: false, overnightCarryover: false, reason: dateErr };
  const endBound = eMin === 1439 ? 1440 : eMin;
  const inTime =
    sMin !== null && endBound !== null
      ? sMin === eMin || (p.min >= sMin && p.min < endBound)
      : sMin !== null
        ? p.min >= sMin
        : endBound !== null
          ? p.min < endBound
          : true;
  return inTime
    ? { active: true, mode, overnight: false, overnightCarryover: false }
    : { active: false, mode, overnight: false, overnightCarryover: false, reason: 'outside_time_window' };
}

function checkAsset(
  asset: MediaAsset,
  at: Date,
  offline: boolean,
  lastHeartbeat?: string,
): { blockers: IssueCode[]; warnings: IssueCode[] } {
  const blockers: IssueCode[] = [];
  const warnings: IssueCode[] = [];
  const t = at.getTime();
  if (asset.archived_at) {
    const archMs = Date.parse(asset.archived_at);
    if (!Number.isFinite(archMs) || archMs <= t) blockers.push('media_archived');
  }
  const appr = (asset.approval_status ?? '').toLowerCase();
  if (appr === 'pending' || appr === 'in_review' || appr === 'draft') blockers.push('media_pending');
  else if (appr === 'rejected' || appr === 'denied') blockers.push('media_rejected');
  if (asset.valid_from && Number.isFinite(Date.parse(asset.valid_from)) && t < Date.parse(asset.valid_from)) {
    blockers.push('media_not_yet_valid');
  }
  if (asset.expires_at && Number.isFinite(Date.parse(asset.expires_at)) && t >= Date.parse(asset.expires_at)) {
    blockers.push('media_expired');
  }
  if (offline && blockers.length === 0) {
    const hb = lastHeartbeat ? Date.parse(lastHeartbeat) : NaN;
    const cr = Date.parse(asset.created_at);
    warnings.push(Number.isFinite(hb) && Number.isFinite(cr) && cr > hb ? 'offline_uncached_likely' : 'offline_cache_assumed');
  }
  return { blockers, warnings };
}

function inWorkspace<T extends { workspace_id?: string }>(items: T[], workspace: string): T[] {
  return workspace ? items.filter((x) => !x.workspace_id || x.workspace_id === workspace) : items;
}

function templateHasMedia(tpl: Template | undefined, mediaId: string, plMap: Map<string, Playlist>): boolean {
  if (!tpl) return false;
  return tpl.zones.some((z) => {
    if (z.fixed_item) return z.fixed_item.media_id === mediaId;
    const pl = plMap.get(z.playlist_id);
    return Boolean(pl?.items.some((i) => i.media_id === mediaId));
  });
}

export function simulateScreen(input: SimulationInput): ScreenSimulation {
  const { workspace, device, at, offlineWhatIf = false, mediaId } = input;
  const templates = inWorkspace(input.templates, workspace);
  const media = inWorkspace(input.media, workspace);
  const playlists = inWorkspace(input.playlists, workspace);
  const schedules = inWorkspace(input.schedules, workspace);
  const tplMap = new Map(templates.map((t) => [t.id, t]));
  const mediaMap = new Map(media.map((m) => [m.id, m]));
  const plMap = new Map(playlists.map((p) => [p.id, p]));

  const globalIssues: IssueCode[] = [];
  if (device.pairing_status !== 'approved') globalIssues.push('device_not_approved');
  const isOffline = device.status.toLowerCase() === 'offline';
  if (isOffline) globalIssues.push('device_offline');
  if (offlineWhatIf) globalIssues.push('offline_what_if');
  const effectiveOffline = isOffline || offlineWhatIf;

  const targeting = schedules.filter((s) => s.enabled && s.target_device_ids.includes(device.id));
  const activeSchedules = targeting
    .filter((s) => evalScheduleWindow(s, at).active)
    .sort((a, b) => a.priority - b.priority || (a.created_at ?? '').localeCompare(b.created_at ?? '') || a.id.localeCompare(b.id));

  const winningSchedule = activeSchedules[0];
  const tiedSchedules = winningSchedule ? activeSchedules.filter((s) => s.priority === winningSchedule.priority) : [];
  if (tiedSchedules.length > 1) globalIssues.push('schedule_tie');

  let source: ScreenSimulation['source'] = 'none';
  let template: Template | undefined;
  if (winningSchedule) {
    source = 'schedule';
    template = tplMap.get(winningSchedule.template_id);
    if (!template) globalIssues.push('template_missing');
  } else if (device.template_id) {
    source = 'fallback';
    template = tplMap.get(device.template_id);
    if (!template) globalIssues.push('template_missing');
  } else {
    globalIssues.push('no_template_assigned');
  }

  const zones: ZoneCheck[] = (template?.zones ?? []).map((zone) => {
    const zIssues: IssueCode[] = [];
    let zSource: ZoneCheck['source'] = 'playlist';
    let playlistName: string | undefined;
    let rawItems: PlaylistItemSpec[] = [];
    let isSmart = false;

    if (zone.fixed_item) {
      zSource = 'fixed';
      rawItems = [zone.fixed_item];
    } else {
      const pl = plMap.get(zone.playlist_id);
      if (!pl) {
        zSource = 'missing_playlist';
        zIssues.push('missing_playlist');
      } else {
        playlistName = pl.name;
        isSmart = Boolean(pl.smart_rule?.trim());
        if (isSmart) zIssues.push('smart_playlist_dynamic');
        rawItems = pl.items.slice().sort((a, b) => a.order - b.order);
        if (rawItems.length === 0 && !isSmart) zIssues.push('empty_playlist');
      }
    }

    let emitsAudio = false;
    const items: ItemCheck[] = rawItems.map((item) => {
      const reasons: IssueCode[] = [];
      let ruleMode: 'utc' | 'local' | undefined;
      if (item.schedule_rule) {
        const w = evalScheduleWindow(item.schedule_rule, at);
        ruleMode = w.mode;
        if (!w.active && w.reason) reasons.push(w.reason);
      }
      let status: ItemCheck['status'] = reasons.length > 0 ? 'blocked' : 'playable';
      let label = item.widget_title || item.url || item.type;
      let asset: MediaAsset | undefined;

      if (item.type === 'clock') {
        label = item.widget_title || 'Clock';
      } else if (DYNAMIC_TYPES.has(item.type)) {
        const missingTarget =
          ((item.type === 'web' || item.type === 'stream') && !item.url) ||
          (item.type === 'databound' && !item.data_source_id) ||
          (item.type === 'wayfinder' && !item.wayfinder_building_id);
        if (missingTarget) {
          reasons.push('dynamic_target_missing');
          status = 'blocked';
        } else if (effectiveOffline) {
          reasons.push('offline_dynamic_blocked');
          status = 'blocked';
        } else if (status !== 'blocked') {
          reasons.push('dynamic_uncertainty');
          status = 'uncertain';
        }
      } else {
        asset = item.media_id ? mediaMap.get(item.media_id) : undefined;
        if (!asset) {
          reasons.push('media_missing');
          status = 'blocked';
        } else {
          label = asset.filename;
          const a = checkAsset(asset, at, effectiveOffline, device.last_heartbeat);
          reasons.push(...a.blockers, ...a.warnings);
          if (a.blockers.length > 0) status = 'blocked';
          else if (status !== 'blocked' && a.warnings.length > 0) status = 'uncertain';
        }
      }

      if (status !== 'blocked' && zone.audio_enabled && zone.volume > 0 && item.audio_enabled !== false) {
        const hasAudio =
          item.type === 'audio' || item.type === 'stream' || item.type === 'web' ||
          Boolean(asset && (asset.has_audio === true || (asset.has_audio === undefined && item.type === 'video')));
        if (hasAudio) emitsAudio = true;
      }
      return { item, label, status, reasons, ...(ruleMode ? { ruleMode } : {}) };
    });

    const playableCount = items.filter((i) => i.status === 'playable').length;
    const uncertainCount = items.filter((i) => i.status === 'uncertain').length;
    const zStatus: ZoneCheck['status'] =
      zSource === 'missing_playlist' || (playableCount === 0 && uncertainCount === 0 && !isSmart)
        ? 'blocked'
        : uncertainCount > 0 || zIssues.length > 0 || playableCount < items.length
          ? 'warn'
          : 'ok';

    return {
      zone,
      source: zSource,
      ...(playlistName ? { playlistName } : {}),
      status: zStatus,
      playableCount,
      uncertainCount,
      totalCount: items.length,
      audioActive: emitsAudio,
      issues: zIssues,
      items,
    };
  });

  const audioCollisionZones = zones.filter((z) => z.audioActive).map((z) => z.zone.name);
  if (audioCollisionZones.length >= 2) globalIssues.push('audio_collision');

  let mediaWhy: MediaWhyResult | undefined;
  if (mediaId) {
    const asset = mediaMap.get(mediaId);
    const reasons: IssueCode[] = [];
    if (device.pairing_status !== 'approved') reasons.push('device_not_approved');
    const activeZoneNames: string[] = [];
    const otherTemplateNames: string[] = [];

    if (!asset) {
      reasons.push('media_missing');
      mediaWhy = { mediaId, filename: mediaId, verdict: 'not_showing', reasons, activeZoneNames, otherTemplateNames };
    } else {
      const a = checkAsset(asset, at, effectiveOffline, device.last_heartbeat);
      reasons.push(...a.blockers, ...a.warnings);
      const matches = zones.flatMap((z) => z.items.filter((i) => i.item.media_id === mediaId).map((i) => ({ z, i })));
      let verdict: MediaWhyResult['verdict'] = 'not_showing';

      if (matches.length > 0) {
        const playable = matches.filter((m) => m.i.status === 'playable');
        const uncertain = matches.filter((m) => m.i.status === 'uncertain');
        for (const m of [...playable, ...uncertain]) {
          if (!activeZoneNames.includes(m.z.zone.name)) activeZoneNames.push(m.z.zone.name);
        }
        for (const m of matches) {
          for (const r of m.i.reasons) if (!reasons.includes(r)) reasons.push(r);
        }
        if (device.pairing_status !== 'approved') verdict = 'not_showing';
        else if (playable.length > 0) verdict = 'showing';
        else if (uncertain.length > 0) verdict = 'conditional';
      } else {
        const hasSmart = zones.some((z) => z.issues.includes('smart_playlist_dynamic'));
        if (!template) reasons.push(device.template_id || winningSchedule ? 'template_missing' : 'no_template_assigned');
        else if (hasSmart && a.blockers.length === 0 && device.pairing_status === 'approved') {
          reasons.push('smart_playlist_dynamic');
          verdict = 'conditional';
        } else {
          reasons.push('media_not_in_active_template');
        }
        if (source === 'schedule' && device.template_id && device.template_id !== template?.id) {
          const fb = tplMap.get(device.template_id);
          if (templateHasMedia(fb, mediaId, plMap) && fb) {
            reasons.push('overridden_by_schedule');
            otherTemplateNames.push(fb.name);
          }
        }
        for (const s of targeting) {
          if (s.template_id === template?.id) continue;
          const st = tplMap.get(s.template_id);
          if (st && templateHasMedia(st, mediaId, plMap) && !otherTemplateNames.includes(st.name)) {
            if (!reasons.includes('in_inactive_schedule')) reasons.push('in_inactive_schedule');
            otherTemplateNames.push(st.name);
          }
        }
      }
      mediaWhy = { mediaId, filename: asset.filename, verdict, reasons, activeZoneNames, otherTemplateNames };
    }
  }

  return {
    device,
    at,
    effectiveOffline,
    source,
    ...(template ? { template } : {}),
    ...(winningSchedule ? { winningSchedule } : {}),
    tiedSchedules,
    activeSchedules,
    zones,
    audioCollisionZones: audioCollisionZones.length >= 2 ? audioCollisionZones : [],
    globalIssues,
    ...(mediaWhy ? { mediaWhy } : {}),
  };
}

export function summarizeProof(
  device: Device,
  records: ProofOfPlayRecord[],
  now: Date,
  mediaId?: string,
): ProofSummary {
  const hbMs = device.last_heartbeat ? Date.parse(device.last_heartbeat) : NaN;
  const ageMin = Number.isFinite(hbMs) ? Math.max(0, Math.round((now.getTime() - hbMs) / 60_000)) : null;
  const heartbeatState: ProofSummary['heartbeatState'] =
    ageMin === null
      ? 'never'
      : device.status.toLowerCase() === 'offline' || ageMin > 60
        ? 'offline'
        : ageMin > 5
          ? 'stale'
          : 'fresh';
  const sorted = records
    .filter((r) => r.device_id === device.id)
    .sort((a, b) => Date.parse(b.ended_at_utc || b.started_at_utc) - Date.parse(a.ended_at_utc || a.started_at_utc));
  const lastAnyPlay = sorted[0];
  const lastMediaPlay = mediaId ? sorted.find((r) => r.media_id === mediaId) : undefined;
  return {
    heartbeatState,
    heartbeatAgeMin: ageMin,
    ...(lastAnyPlay ? { lastAnyPlay } : {}),
    ...(lastMediaPlay ? { lastMediaPlay } : {}),
    totalRecords: sorted.length,
  };
}

export function compareFleet(input: Omit<SimulationInput, 'device'> & { devices: Device[] }): FleetRow[] {
  const now = input.now ?? input.at;
  return inWorkspace(input.devices, input.workspace).map((device) => {
    const sim = simulateScreen({ ...input, device });
    const proof = summarizeProof(device, [], now, input.mediaId);
    const playableZones = sim.zones.filter((z) => z.status !== 'blocked').length;
    const topIssue = sim.mediaWhy?.reasons[0] ?? sim.globalIssues[0] ?? sim.zones.find((z) => z.issues[0])?.issues[0];
    return {
      deviceId: device.id,
      deviceName: device.name || device.hostname || device.id,
      status: device.status,
      heartbeatState: proof.heartbeatState,
      templateName: sim.template?.name ?? '—',
      source: sim.source,
      hasTie: sim.tiedSchedules.length > 1,
      audioCollision: sim.audioCollisionZones.length >= 2,
      playableZones,
      totalZones: sim.zones.length,
      ...(sim.mediaWhy ? { mediaVerdict: sim.mediaWhy.verdict } : {}),
      ...(topIssue ? { topIssue } : {}),
    };
  });
}

export function toLocalDateTimeInput(d: Date): string {
  return `${fmtDate(d.getFullYear(), d.getMonth(), d.getDate())}T${pad2(d.getHours())}:${pad2(d.getMinutes())}`;
}
