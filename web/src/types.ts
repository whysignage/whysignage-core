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
  locale: string;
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
