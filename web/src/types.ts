export interface Workspace {
  id: string;
  name: string;
  server_id: string;
  ui_mode: 'easy' | 'pro';
  default_locale: string;
  server_pub_ed25519: string;
  server_pub_x25519: string;
  pairing_window_until?: string;
  max_pending_devices: number;
  created_at: string;
}

export interface User {
  id: string;
  workspace_id: string;
  email: string;
  name: string;
  role: string;
  role_id?: string;
  locale: string;
}

export interface Role {
  id: string;
  workspace_id: string;
  name: string;
  slug: string;
  is_system: boolean;
  permissions: string[];
  created_at: string;
}

export interface DeviceGroup {
  id: string;
  workspace_id: string;
  name: string;
  description: string;
  created_at: string;
}

export interface Device {
  id: string;
  workspace_id: string;
  name: string;
  hostname: string;
  os_type: string;
  resolution: string;
  app_version: string;
  pairing_status: 'pending' | 'approved' | 'revoked';
  pub_ed25519: string;
  sas?: string;
  group_id?: string;
  template_id?: string;
  status: string;
  last_heartbeat?: string;
  telemetry_json: string;
  lat?: number;
  lng?: number;
  location_label?: string;
  ota_channel?: string;
  last_screenshot_at?: string;
  created_at: string;
}

export interface MediaAsset {
  id: string;
  workspace_id: string;
  filename: string;
  mime_type: string;
  size_bytes: number;
  duration_ms: number;
  sha256_hash: string;
  created_at: string;
}

export interface ZoneSpec {
  id: string;
  name: string;
  x: number;
  y: number;
  w: number;
  h: number;
  z_index: number;
  rotation?: number;
  audio_enabled: boolean;
  volume: number;
  interactive: boolean;
  playlist_id: string;
  background?: string;
  allowed_actions?: string[];
  owner_role_id?: string;
  approval_policy?: 'none' | 'single' | 'quorum' | 'unanimous';
  approval_quorum?: number;
  inactivity_timeout_sec?: number;
}

export interface ZoneOverride {
  id: string;
  workspace_id: string;
  name: string;
  zone_id: string;
  template_id?: string;
  target_device_ids: string[];
  media_id?: string;
  media_type: string;
  url?: string;
  start_time_utc: string;
  end_time_utc: string;
  recurrence_rule: string;
  daily_start_hhmm: string;
  daily_end_hhmm: string;
  priority: number;
  enabled: boolean;
  created_at: string;
}

export interface ApprovalReview {
  id: string;
  request_id: string;
  reviewer_id: string;
  decision: 'approved' | 'rejected';
  comment: string;
  created_at: string;
}

export interface ApprovalRequest {
  id: string;
  resource_type: string;
  resource_id: string;
  zone_id: string;
  submitted_by: string;
  status: string;
  policy: string;
  required_approvals: number;
  payload_json: string;
  reviews: ApprovalReview[];
  created_at: string;
}

export interface FleetMapFeature {
  type: 'Feature';
  geometry: { type: 'Point'; coordinates: [number, number] };
  properties: {
    device_id: string;
    name: string;
    os_type: string;
    status: string;
    health_color: 'green' | 'yellow' | 'red';
    warnings: string[];
    location_label: string;
    has_gps: boolean;
    ota_channel: string;
    template_id: string;
    last_heartbeat: string;
    last_screenshot_at: string;
    telemetry: {
      cpu_percent?: number;
      memory_free_mb?: number;
      disk_free_mb?: number;
      ntp_offset_ms?: number;
    };
  };
}

export interface CatalogPlugin {
  id: string;
  name: string;
  version: string;
  description: string;
  author: string;
  license: string;
  categories: string[];
  verified_official: boolean;
  changelog: string;
  manifest: Record<string, unknown>;
}

export interface InstalledPlugin {
  id: string;
  name: string;
  version: string;
  author: string;
  license: string;
  verified_official: boolean;
  enabled: boolean;
  config_json: string;
  installed_at: string;
}

export interface ProofOfPlayRecord {
  id: string;
  device_id: string;
  zone_id: string;
  media_id: string;
  filename: string;
  started_at_utc: string;
  ended_at_utc: string;
  played_ms: number;
}

export interface InteractionAnalytics {
  total_events: number;
  avg_session_ms: number;
  by_zone: Record<string, number>;
  by_deeplink: Record<string, number>;
}

export interface OTARelease {
  id: string;
  channel: string;
  version: string;
  os_type: string;
  arch: string;
  binary_sha256: string;
  size_bytes: number;
  release_notes: string;
  signature_b64: string;
  created_at: string;
}

export interface NotificationWebhook {
  id: string;
  name: string;
  url: string;
  events: string[];
  enabled: boolean;
}

export interface Template {
  id: string;
  workspace_id: string;
  name: string;
  width: number;
  height: number;
  zones: ZoneSpec[];
  created_at: string;
  updated_at: string;
}

export interface PlaylistItemSpec {
  id: string;
  media_id?: string;
  type: 'video' | 'image' | 'pdf' | 'web' | 'audio' | 'stream';
  duration_ms: number;
  order: number;
  interactive_override?: boolean;
  url?: string;
}

export interface Playlist {
  id: string;
  workspace_id: string;
  name: string;
  sync_enabled: boolean;
  epoch_anchor_ms: number;
  items: PlaylistItemSpec[];
  created_at: string;
  updated_at: string;
}

export interface EnrollmentTokenInfo {
  id: string;
  target_group_id?: string;
  max_uses: number;
  used_count: number;
  expires_at: string;
  require_manual_approval: boolean;
  created_at: string;
}

export interface AuditLog {
  id: string;
  actor_id: string;
  action: string;
  target_type: string;
  target_id: string;
  severity: 'info' | 'warning' | 'critical';
  details_json: string;
  created_at: string;
}
