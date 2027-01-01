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
  kiosk_password_set?: boolean;
  map_tile_url?: string;
  retention_days?: number;
  agents_frozen?: boolean;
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
  ui_mode?: '' | 'easy' | 'pro';
  approval_status?: 'approved' | 'pending' | 'rejected' | string;
  passkey_count?: number;
  email_otp_enabled?: boolean;
  passkey_mfa_enabled?: boolean;
}

export type AuthMFAMethod = 'passkey' | 'email_otp' | 'recovery_code';

export interface LoginResponse {
  token?: string;
  user?: User;
  mfa_required?: boolean;
  mfa_token?: string;
  methods?: AuthMFAMethod[];
  email_otp_sent?: boolean;
  email_otp_notice?: string;
  masked_email?: string;
  smtp_unavailable?: boolean;
  remaining_recovery_codes?: number;
}

export interface PasskeyCredentialInfo {
  id: string;
  user_id: string;
  workspace_id: string;
  name: string;
  credential_id: string;
  cose_alg: number;
  sign_count: number;
  aaguid?: string;
  transports: string[];
  backup_eligible: boolean;
  backup_state: boolean;
  created_at: string;
  last_used_at?: string;
}

export interface AuthStatusResponse {
  needs_setup: boolean;
  domain_bound?: boolean;
  smtp_configured?: boolean;
  allow_password_reset?: boolean;
  allow_user_registration?: boolean;
}

export interface WorkspaceAuthPolicy {
  workspace_id: string;
  allow_password_reset: boolean;
  allow_user_registration: boolean;
  registration_default_role: 'viewer' | 'editor';
  require_user_approval?: boolean;
  registration_notify_mode?: 'none' | 'admins' | 'custom' | 'admins_and_custom';
  registration_notify_emails?: string;
  updated_at?: string;
  smtp_configured?: boolean;
  smtp_source?: string;
}

export interface AuthSecurityStatus {
  email_otp_enabled: boolean;
  passkey_mfa_enabled: boolean;
  mfa_active: boolean;
  smtp_configured: boolean;
  smtp_source?: string;
  passkeys: PasskeyCredentialInfo[];
  recovery_codes_remaining: number;
}

export interface Role {
  id: string;
  workspace_id: string;
  name: string;
  slug: string;
  is_system: boolean;
  permissions: string[];
  allowed_group_ids?: string[];
  created_at: string;
}

export interface DeviceGroup {
  id: string;
  workspace_id: string;
  name: string;
  description: string;
  kiosk_password_set?: boolean;
  approval_policy?: 'none' | 'single' | 'quorum' | 'unanimous';
  required_approvals?: number;
  audio_profile_id?: string;
  created_at: string;
}

export type DeviceMode = 'signage' | 'hybrid' | 'audio_only';
export type BillingProfile = 'screen' | 'audio_only';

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
  assignment_locked?: boolean;
  tags?: string[];
  device_mode?: DeviceMode;
  billing_profile?: BillingProfile;
  audio_profile_id?: string;
  crypto_profile?: 'ed25519-v1' | 'hybrid-ed25519-mldsa65-v2' | string;
  min_crypto_profile?: 'ed25519-v1' | 'hybrid-ed25519-mldsa65-v2' | string;
  platform?: string;
  runtime_engine?: string;
  device_capabilities?: DeviceCapabilitiesEnvelope;
}

export interface DeviceCapabilitiesSpec {
  max_concurrent_videos: number;
  video_codecs: string[];
  hls_supported: boolean;
  rtsp_native: boolean;
  hdmi_cec: boolean;
  auto_boot_supported: boolean;
  watchdog_os_level: boolean;
  offline_cache_persistent: boolean;
  storage_quota_mb: number;
  pqc_hybrid_v2: boolean;
  audio_layer_supported: boolean;
  audio_icy_timeshift: boolean;
  audio_autoplay_requires_gesture: boolean;
  touch_interactive: boolean;
  remote_dpad: boolean;
}

export interface DeviceCapabilitiesEnvelope {
  platform: string;
  runtime_engine: string;
  capabilities: DeviceCapabilitiesSpec;
}

export interface CompatibilityWarning {
  code: string;
  severity: 'warning' | 'info' | string;
  message: string;
  fallback_behavior: string;
  device_id: string;
  device_name: string;
  platform: string;
}

export type TransitionType =
  | 'none'
  | 'fade'
  | 'fade_black'
  | 'slide'
  | 'cover'
  | 'wipe'
  | 'zoom'
  | 'flip'
  | 'cube'
  | 'iris'
  | 'blur';

export type TransitionDirection = 'left' | 'right' | 'up' | 'down';

export interface ChromaKeySpec {
  enabled: boolean;
  color: string;
  tolerance: number;
  softness: number;
}

export interface MediaVariant {
  profile: string;
  mime_type: string;
  sha256_hash: string;
  size_bytes: number;
  width?: number;
  height?: number;
  codec?: string;
}

export interface MediaAsset {
  id: string;
  workspace_id: string;
  filename: string;
  mime_type: string;
  size_bytes: number;
  duration_ms: number;
  sha256_hash: string;
  tags?: string[];
  has_audio?: boolean;
  loudness_lufs?: number;
  chroma_key?: ChromaKeySpec;
  valid_from?: string;
  expires_at?: string;
  auto_archive?: boolean;
  archived_at?: string;
  expiry_notified_at?: string;
  source_asset_id?: string;
  approval_status?: string;
  variants?: MediaVariant[];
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
  fit?: 'cover' | 'contain' | 'fill';
  opacity?: number;
  border_color?: string;
  border_width?: number;
  border_radius?: number;
  allowed_actions?: string[];
  owner_role_id?: string;
  approval_policy?: 'none' | 'single' | 'quorum' | 'unanimous';
  approval_quorum?: number;
  approver_role_ids?: string[];
  inactivity_timeout_sec?: number;
  return_template_id?: string;
  fixed_item?: PlaylistItemSpec;
}

export type ScheduleTimeMode = 'utc' | 'local';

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
  time_mode?: ScheduleTimeMode;
  priority: number;
  target_tag_expr?: string;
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
      soc_temp_c?: number;
      net_latency_ms?: number;
      timezone_name?: string;
      utc_offset_min?: number;
      app_version?: string;
      cached_assets?: number;
      total_assets?: number;
      cache_status?: string;
      decode_errors?: number;
      last_decode_error?: string;
      uptime_sec?: number;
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
  min_core_version?: string;
  compatible_with_core?: boolean;
  urgent?: boolean;
  changelog: string;
  download_url?: string;
  zip_sha256?: string;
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
  manifest_json?: string;
  config_json: string;
  wasm_sha256?: string;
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
  jingle_id?: string;
  strategy_used?: string;
}

export interface InteractionAnalytics {
  total_events: number;
  avg_session_ms: number;
  by_zone: Record<string, number>;
  by_deeplink: Record<string, number>;
  by_event_type?: Record<string, number>;
  top_wayfinder_routes?: Record<string, number>;
  heatmap_grid?: {
    cols: number;
    rows: number;
    max: number;
    spatial_points: number;
    cells: number[][];
  };
}

export interface WorkspaceSMTPConfig {
  workspace_id: string;
  host: string;
  port: string;
  username: string;
  password_set: boolean;
  from_addr: string;
  to_addrs: string;
  enabled: boolean;
  updated_at?: string;
}

export interface OTARelease {
  id: string;
  channel: string;
  version: string;
  os_type: string;
  arch: string;
  binary_sha256: string;
  size_bytes: number;
  min_core_version?: string;
  is_urgent?: boolean;
  release_notes: string;
  signature_b64: string;
  created_at: string;
}

export interface NotificationWebhook {
  id: string;
  name: string;
  url: string;
  events: string[];
  has_secret?: boolean;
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

export interface ItemScheduleRule {
  start_date?: string;
  end_date?: string;
  days_of_week?: number[];
  start_hhmm?: string;
  end_hhmm?: string;
  time_mode?: ScheduleTimeMode;
}

export type WidgetLayout = 'table' | 'menu' | 'cards' | 'ticker';

export interface ClockConfigSpec {
  mode?: 'analog' | 'digital' | 'hybrid';
  style?: 'minimal' | 'classic' | 'modern' | 'neon';
  format_24h?: boolean;
  show_seconds?: boolean;
  show_date?: boolean;
  date_format?: 'short' | 'long' | 'weekday_date';
  timezone?: string;
  bg_color?: string;
  text_color?: string;
  accent_color?: string;
  title?: string;
}

export interface PlaylistItemSpec {
  id: string;
  media_id?: string;
  type: 'video' | 'image' | 'pdf' | 'web' | 'audio' | 'stream' | 'databound' | 'wayfinder' | 'clock';
  duration_ms: number;
  infinite?: boolean;
  order: number;
  transition?: TransitionType;
  transition_direction?: TransitionDirection;
  transition_override?: boolean;
  audio_enabled?: boolean;
  interactive_override?: boolean;
  url?: string;
  data_source_id?: string;
  widget_layout?: WidgetLayout;
  widget_title?: string;
  wayfinder_building_id?: string;
  schedule_rule?: ItemScheduleRule;
  clock_config?: ClockConfigSpec;
}

export interface Playlist {
  id: string;
  workspace_id: string;
  name: string;
  sync_enabled: boolean;
  epoch_anchor_ms: number;
  default_transition?: TransitionType;
  default_transition_direction?: TransitionDirection;
  items: PlaylistItemSpec[];
  smart_rule?: string;
  smart_sort?: 'newest' | 'oldest' | 'name' | '';
  created_at: string;
  updated_at: string;
}

export interface BezelConfig {
  top_mm?: number;
  right_mm?: number;
  bottom_mm?: number;
  left_mm?: number;
  total_canvas_width_px?: number;
  total_canvas_height_px?: number;
}

export interface DisplayOutput {
  id: string;
  workspace_id: string;
  device_id: string;
  output_port: string;
  name: string;
  template_id: string;
  playlist_id?: string;
  resolution: string;
  orientation: 'landscape' | 'portrait' | 'landscape_inverted' | 'portrait_inverted';
  x_offset: number;
  y_offset: number;
  mode?: 'independent' | 'extended_videowall';
  bezel_config?: BezelConfig;
  enabled: boolean;
  connected?: boolean;
  detected_resolution?: string;
  refresh_hz?: number;
  last_seen_at?: string;
  created_at: string;
  updated_at: string;
}

export interface TagPreviewResponse {
  valid: boolean;
  entity: 'devices' | 'media';
  matched_count: number;
  matched_ids: string[];
  error?: string;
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

export interface WayfinderFloor {
  id: string;
  level: number;
  label: string;
  svg_asset_sha256?: string;
  svg_data?: string;
  width_m: number;
  height_m: number;
}

export interface WayfinderNode {
  id: string;
  floor_id: string;
  x: number;
  y: number;
  kind: 'corridor' | 'kiosk' | 'poi' | 'stairs' | 'elevator' | 'ramp' | 'entrance';
  accessible: boolean;
  label?: string;
}

export interface WayfinderEdge {
  id: string;
  from_node_id: string;
  to_node_id: string;
  distance_m: number;
  accessible: boolean;
  bidirectional: boolean;
  kind?: string;
}

export interface WayfinderPOI {
  id: string;
  node_id: string;
  floor_id: string;
  name: string;
  category: string;
  description?: string;
  i18n_names?: Record<string, string>;
}

export interface GeocodeResult {
  lat: number;
  lng: number;
  display_name: string;
}

export interface WayfinderBuildingGraph {
  id: string;
  name: string;
  default_locale?: string;
  floors: WayfinderFloor[];
  nodes: WayfinderNode[];
  edges: WayfinderEdge[];
  pois: WayfinderPOI[];
}

export interface WayfinderBuildingRecord {
  id: string;
  workspace_id: string;
  name: string;
  default_locale: string;
  graph: WayfinderBuildingGraph;
  created_at: string;
  updated_at: string;
}

export interface WayfinderRouteStep {
  from_node_id: string;
  to_node_id: string;
  floor_id: string;
  to_floor_id: string;
  kind: string;
  distance_m: number;
  instruction: string;
}

export interface WayfinderRouteResult {
  building_id: string;
  from_node_id: string;
  to_node_id: string;
  accessible_only: boolean;
  locale: string;
  node_ids: string[];
  steps: WayfinderRouteStep[];
  floors_traversed: string[];
  total_distance_m: number;
  estimated_walk_sec: number;
}

export interface TriggerRule {
  id: string;
  name: string;
  source_type: string;
  hmac_secret: string;
  zone_id: string;
  target_device_ids?: string[];
  media_id?: string;
  media_type: string;
  url: string;
  condition_expr?: string;
  duration_sec: number;
  priority: number;
  target_tag_expr?: string;
  enabled: boolean;
  created_at: string;
}

export interface CAPAlertRecord {
  id: string;
  identifier: string;
  status: string;
  msg_type: string;
  severity: string;
  urgency: string;
  headline: string;
  description: string;
  instruction: string;
  active: boolean;
  created_at: string;
}

export interface IntegrationRecord {
  id: string;
  kind: 'wordpress' | 'nextcloud' | 'caldav' | 'grafana' | 'home_assistant' | 'n8n';
  name: string;
  base_url: string;
  config: Record<string, unknown>;
  enabled: boolean;
  last_sync_at: string;
  last_status: string;
  last_error: string;
}

export interface BandwidthPolicy {
  window_start_hhmm: string;
  window_end_hhmm: string;
  time_mode?: ScheduleTimeMode;
  max_bytes_per_sec: number;
  bypass_for_emergency: boolean;
  pause_outside_window: boolean;
}

export interface Capabilities {
  edition: string;
  features: string[];
}

export interface TenantBranding {
  workspace_id: string;
  domain: string;
  brand_name: string;
  subtitle: string;
  logo_url: string;
  primary_color: string;
  hide_powered_by: boolean;
  updated_at?: string;
}

export interface EdgeAIEvent {
  id: string;
  device_id: string;
  zone_id: string;
  sensor_kind: string;
  occupancy_count: number;
  dwell_ms_avg: number;
  intent?: string;
  occurred_at_utc: string;
}

export interface EdgeAISummary {
  total_events: number;
  avg_occupancy: number;
  avg_dwell_ms: number;
  total_voice_intents: number;
  recent_events: EdgeAIEvent[];
}

export interface DataBoundSourceRecord {
  id: string;
  name: string;
  kind: 'json_rest' | 'csv' | 'rss' | 'manual' | 'google_sheets';
  url: string;
  root_path: string;
  headers?: Record<string, string>;
  cached_rows_json: string;
  last_sync_at: string;
  last_error: string;
}

export interface WallTilePlacement {
  id: string;
  device_id?: string;
  row: number;
  col: number;
  orientation?: 'landscape' | 'portrait' | 'square';
  x_mm: number;
  y_mm: number;
  width_mm: number;
  height_mm: number;
  width_px?: number;
  height_px?: number;
  rotation?: number;
}

export interface WallLayout {
  id: string;
  name: string;
  rows: number;
  cols: number;
  screen_width_px: number;
  screen_height_px: number;
  screen_width_mm: number;
  screen_height_mm: number;
  bezel_top_mm: number;
  bezel_bottom_mm: number;
  bezel_left_mm: number;
  bezel_right_mm: number;
  playlist_id?: string;
  assignments?: Record<string, string>;
  tiles?: WallTilePlacement[];
}

export interface TileViewport {
  row: number;
  col: number;
  device_id?: string;
  orientation?: 'landscape' | 'portrait' | 'square';
  rotation?: number;
  width_px?: number;
  height_px?: number;
  crop_x: number;
  crop_y: number;
  crop_w: number;
  crop_h: number;
  total_canvas_width_mm: number;
  total_canvas_height_mm: number;
  tile_width_mm?: number;
  tile_height_mm?: number;
  pixel_density_x?: number;
  pixel_density_y?: number;
}

export type EmergencyArrowDirection =
  | ''
  | 'up'
  | 'up_right'
  | 'right'
  | 'down_right'
  | 'down'
  | 'down_left'
  | 'left'
  | 'up_left';

export interface DeviceConfig {
  device_id: string;
  rotation_degrees: 0 | 90 | 180 | 270;
  master_volume: number;
  bandwidth_kbps: number;
  screenshot_interval_sec: number;
  resolution?: string;
  ntp_server?: string;
  fullscreen?: boolean;
  always_on_top?: boolean;
  kiosk_mode?: boolean;
  force_template_resolution?: boolean;
  display_fit?: 'contain' | 'cover' | 'fill';
  letterbox_color?: string;
  kiosk_password_set?: boolean;
  emergency_arrow_direction?: EmergencyArrowDirection;
  edge_cache_url?: string;
  edge_cache_token?: string;
  updated_at?: string;
}

export interface PowerSchedule {
  device_id?: string;
  on_hhmm: string;
  off_hhmm: string;
  days?: number[];
  time_mode?: ScheduleTimeMode;
  default_input?: string;
  enabled: boolean;
}

export interface LiveStreamSession {
  stream_id: string;
  device_id: string;
  workspace_id: string;
  started_by_user_id: string;
  fps: number;
  quality: 'low' | 'medium' | 'high';
  started_at: string;
  expires_at: string;
  frames_relayed: number;
}

export interface LiveFrameEvent {
  device_id: string;
  stream_id: string;
  seq?: number;
  captured_at?: string;
  mime_type?: string;
  frame_b64: string;
}

export interface ScreenshotUpdateEvent {
  device_id: string;
  image_b64: string;
  captured_at: string;
}

export interface CurrentUserSession {
  user: User;
  permissions: string[];
  token?: string;
}

export interface TemplateSchedule {
  id: string;
  workspace_id?: string;
  name: string;
  template_id: string;
  target_device_ids: string[];
  start_date?: string;
  end_date?: string;
  days_of_week?: number[];
  start_hhmm: string;
  end_hhmm: string;
  time_mode?: ScheduleTimeMode;
  priority: number;
  enabled: boolean;
  created_at?: string;
}

export interface HTML5ZipUploadResponse {
  asset: MediaAsset;
  entrypoint_url: string;
  device_entrypoint_url: string;
  files_count: number;
}

export interface ScopedAPIKey {
  id: string;
  workspace_id: string;
  name: string;
  key_prefix: string;
  allowed_device_ids: string[];
  allowed_zone_ids: string[];
  expires_at?: string;
  last_used_at?: string;
  revoked: boolean;
  created_at: string;
}

export interface TranscodeJob {
  id: string;
  workspace_id: string;
  media_id: string;
  target_profile: '1080p_h264' | '4k_h265' | 'office_pdf' | string;
  status: string;
  progress_pct: number;
  error_log?: string;
  output_sha256?: string;
  output_mime?: string;
  output_size_bytes?: number;
  created_at: string;
  updated_at: string;
}

export interface DeviceLogEntry {
  device_id?: string;
  timestamp: string;
  level: string;
  source: string;
  message: string;
}

export interface ShellExecResult {
  request_id: string;
  device_id?: string;
  session_id?: string;
  cwd?: string;
  exit_code: number;
  stdout: string;
  stderr: string;
  duration_ms: number;
  truncated?: boolean;
  error?: string;
}

export interface ApplianceInitResponse {
  filename: string;
  enrollment_token: string;
  envelope: {
    payload_json: string;
    signature_b64: string;
    server_pub_ed25519_b64: string;
  };
}

export type AgentAutonomyMode = 'read_only' | 'approval_required' | 'autonomous_guarded';
export type AgentPublishMode = 'draft_only' | 'auto_publish';

export interface AgentIdentity {
  id: string;
  workspace_id: string;
  name: string;
  description?: string;
  token_prefix: string;
  require_signature: boolean;
  has_signing_secret: boolean;
  scopes: string[];
  autonomy_mode: AgentAutonomyMode | string;
  publish_mode?: AgentPublishMode | string;
  status?: 'active' | 'quarantined' | 'revoked' | string;
  quarantined_at?: string;
  quarantine_reason?: string;
  allowed_group_ids: string[];
  allowed_tag_expr?: string;
  allowed_device_tags?: string[];
  allowed_plugins?: string[];
  allowed_template_ids?: string[];
  max_affected_devices: number;
  rate_limit_rpm: number;
  max_mutations_per_hour?: number;
  daily_mutation_quota: number;
  oauth_client_id?: string;
  expires_at?: string;
  revoked_at?: string;
  last_used_at?: string;
  created_by?: string;
  created_at: string;
  updated_at: string;
}

export interface AgentOperation {
  type: string;
  params: Record<string, unknown>;
}

export interface AgentOperationDiff {
  index: number;
  type: string;
  resource_type: string;
  resource_id?: string;
  action: 'create' | 'update' | 'delete' | string;
  summary: string;
}

export interface AgentSimulation {
  valid: boolean;
  plan_hash: string;
  errors?: string[];
  warnings?: string[];
  conflicts?: string[];
  affected_device_ids: string[];
  affected_devices: number;
  affected_group_ids: string[];
  estimated_manifest_pushes: number;
  blast_radius_ok: boolean;
  blast_radius_reason?: string;
  policy_requires_approval: boolean;
  requires_publish_scope: boolean;
  diffs: AgentOperationDiff[];
  simulated_at: string;
}

export interface AgentChangeSet {
  id: string;
  draft_id?: string;
  workspace_id: string;
  agent_id: string;
  agent_name: string;
  protocol: string;
  idempotency_key?: string;
  title: string;
  rationale?: string;
  intent_reason?: string;
  operations: AgentOperation[];
  plan_hash: string;
  simulation_json?: string;
  simulation?: AgentSimulation;
  preview_png_sha256?: string;
  preview_width?: number;
  preview_height?: number;
  preview_orientation?: string;
  preview_url?: string;
  manifest_sequence_number?: number;
  status: 'staged' | 'pending_approval' | 'committed' | 'rejected' | 'rolled_back' | 'failed' | string;
  approval_request_id?: string;
  affected_devices: number;
  committed_at?: string;
  rolled_back_at?: string;
  error_message?: string;
  created_at: string;
  updated_at: string;
}

export interface AgentActionLog {
  id: string;
  workspace_id: string;
  agent_id?: string;
  agent_name?: string;
  session_id?: string;
  protocol: string;
  method: string;
  changeset_id?: string;
  decision: string;
  reason?: string;
  affected_devices: number;
  duration_ms: number;
  created_at: string;
}

export interface AgentsOverviewResponse {
  agents: AgentIdentity[];
  agents_frozen: boolean;
  endpoints: {
    mcp_url: string;
    a2a_url: string;
    agent_card_url: string;
    oauth_metadata_url: string;
    oauth_auth_server_url?: string;
    openapi_url?: string;
  };
}

export interface CreateAgentResponse {
  agent: AgentIdentity;
  token: string;
  signing_secret?: string;
}

export interface AudioTelemetry {
  status?: 'playing_live' | 'offline_fallback' | 'smart_feed' | 'paused' | 'idle' | string;
  source_id?: string;
  current_track_title?: string;
  volume_percent?: number;
  muted?: boolean;
  timeshift_lag_sec?: number;
  offline_fallback_active?: boolean;
  stream_reconnect_count_24h?: number;
  jingle_state?: string;
}

export interface AudioSourceConfig {
  type: 'plugin_stream' | 'stream' | 'smart_feed' | 'offline_playlist';
  plugin_id?: string;
  channel_id?: string;
  stream_url?: string;
  smart_feed_url?: string;
  api_token?: string;
  mode?: 'icy_live' | 'track_by_track' | 'offline_fallback';
}

export interface AudioDaypartingSchedule {
  id: string;
  days_of_week: number[];
  start_time: string;
  end_time: string;
  volume_percent?: number;
  source: AudioSourceConfig;
}

export interface JingleRule {
  id: string;
  asset_id: string;
  sha256?: string;
  url?: string;
  duration_ms?: number;
  loudness_lufs?: number;
  trigger: {
    type: 'interval' | 'fixed_time';
    every_minutes?: number;
    active_window?: string[];
    times?: string[];
  };
  transition: {
    strategy: 'ducking' | 'crossfade' | 'icy_boundary_timeshift';
    max_wait_timeout_sec?: number;
    fallback_strategy?: 'ducking' | 'crossfade';
    fade_out_ms?: number;
    fade_in_ms?: number;
    duck_level_percent?: number;
  };
}

export interface OfflineFallbackTrack {
  asset_id: string;
  sha256?: string;
  url?: string;
  duration_ms?: number;
  loudness_lufs?: number;
}

export interface OfflineFallbackConfig {
  trigger_after_offline_sec: number;
  recovery_stable_sec: number;
  shuffle: boolean;
  tracks: OfflineFallbackTrack[];
}

export interface AudioLayerConfig {
  enabled: boolean;
  master_volume: number;
  target_lufs?: number;
  video_zone_ducking?: {
    enabled: boolean;
    duck_level_percent: number;
    fade_ms: number;
  };
  dayparting_schedules?: AudioDaypartingSchedule[];
  jingle_rules?: JingleRule[];
  offline_fallback?: OfflineFallbackConfig;
}

export interface AudioProfile {
  id: string;
  workspace_id: string;
  name: string;
  description: string;
  enabled: boolean;
  config_json: string;
  created_at: string;
  updated_at: string;
}

export interface DiscoveredAudioChannel {
  id: string;
  name: string;
  mode: string;
  stream_url?: string;
  smart_feed_url?: string;
  pro?: boolean;
}

export interface DiscoveredAudioSource {
  plugin_id: string;
  name: string;
  version: string;
  enabled: boolean;
  category: string;
  type: 'plugin_stream';
  default_mode: string;
  stream_url?: string;
  smart_feed_url?: string;
  has_api_token?: boolean;
  channels?: DiscoveredAudioChannel[];
  disclaimer?: string;
}

export interface AudioSourcesResponse {
  sources: DiscoveredAudioSource[];
  catalog_available?: Array<{ id: string; name: string; version: string }>;
}

export interface PQCFFIWarningDevice {
  id: string;
  name: string;
  os_type: string;
  app_version: string;
  pairing_status: string;
  crypto_profile: string;
}

export interface PQCStatusResponse {
  workspace_id: string;
  server_key_id: string;
  server_pub_ed25519: string;
  server_pub_mldsa65: string;
  require_pqc_hybrid: boolean;
  approved_profiles: string[];
  preferred_tls_kem: string;
  signature_algorithms: string;
  hybrid_v2_devices: number;
  legacy_v1_devices: number;
  pqc_ffi_missing_count?: number;
  pqc_ffi_missing_devices?: PQCFFIWarningDevice[];
  warnings?: string[];
  envelope_seq: number;
  tls_stats?: {
    total_connections: number;
    pqc_connections: number;
    pqc_ratio_percent: number;
    preferred_group: string;
    by_curve: Record<string, number>;
    last_negotiated_curve?: string;
  };
  key_rotation_cert_live?: boolean;
}

export type QueueLocationStatus = 'open' | 'paused' | 'closed';
export type QueueTicketState =
  | 'waiting'
  | 'called'
  | 'serving'
  | 'completed'
  | 'no_show'
  | 'cancelled';

export interface QueueLocation {
  id: string;
  workspace_id: string;
  slug: string;
  name: string;
  description: string;
  timezone: string;
  default_locale: string;
  status: QueueLocationStatus;
  max_waiting: number;
  avg_service_sec: number;
  require_qr_token: boolean;
  qr_rotation_sec: number;
  enable_sound: boolean;
  enable_tts: boolean;
  voice_locale: string;
  accent_color: string;
  welcome_message: string;
  board_footer: string;
  auto_reset_daily: boolean;
  public_base_url: string;
  qr_security_mode?: 'one_time_display' | 'static_revocable';
  static_access_token?: string;
  created_at: string;
  updated_at: string;
}

export interface QueueService {
  id: string;
  location_id: string;
  workspace_id: string;
  code: string;
  name: string;
  description: string;
  color: string;
  priority_weight: number;
  estimated_service_sec: number;
  active: boolean;
  sort_order: number;
  next_seq: number;
  last_reset_date: string;
  waiting_count?: number;
  estimated_wait_sec?: number;
  created_at: string;
  updated_at: string;
}

export interface QueueTicket {
  id: string;
  location_id: string;
  service_id: string;
  workspace_id: string;
  service_date: string;
  seq_number: number;
  ticket_code: string;
  public_token: string;
  status: QueueTicketState;
  priority: number;
  customer_name: string;
  customer_note: string;
  locale: string;
  counter_id: string;
  counter_name: string;
  called_by_user_id: string;
  recall_count: number;
  service_code?: string;
  service_name?: string;
  service_color?: string;
  created_at: string;
  called_at?: string;
  serving_at?: string;
  completed_at?: string;
  updated_at: string;
}

export interface QueueCounter {
  id: string;
  location_id: string;
  workspace_id: string;
  code: string;
  name: string;
  service_ids: string[];
  status: QueueLocationStatus;
  operator_user_id: string;
  current_ticket_id: string;
  current_ticket?: QueueTicket;
  created_at: string;
  updated_at: string;
}

export interface QueueLocationStats {
  service_date: string;
  waiting_count: number;
  active_count: number;
  completed_count: number;
  no_show_count: number;
  cancelled_count: number;
  total_issued: number;
  avg_wait_sec: number;
  avg_service_sec: number;
}

export interface QueueLocationDetail {
  location: QueueLocation;
  services: QueueService[];
  counters: QueueCounter[];
  waiting_tickets: QueueTicket[];
  active_tickets: QueueTicket[];
  recent_tickets: QueueTicket[];
  stats: QueueLocationStats;
}

export interface QueueTicketStatus {
  ticket: QueueTicket;
  location: QueueLocation;
  service: QueueService;
  position_ahead: number;
  estimated_wait_sec: number;
  updated_at: string;
}

export interface QueueAnalytics {
  location_id: string;
  date_from: string;
  date_to: string;
  total_issued: number;
  waiting_now: number;
  served_count: number;
  no_show_count: number;
  cancelled_count: number;
  avg_wait_sec: number;
  avg_service_sec: number;
  by_service: Array<{
    service_id: string;
    code: string;
    name: string;
    color: string;
    total_issued: number;
    waiting_count: number;
    served_count: number;
    no_show_count: number;
    cancelled_count: number;
    avg_wait_sec: number;
    avg_service_sec: number;
  }>;
  by_counter: Array<{
    counter_id: string;
    code: string;
    name: string;
    served_count: number;
    no_show_count: number;
    avg_service_sec: number;
  }>;
  by_hour: Array<{
    hour: string;
    issued: number;
    served: number;
  }>;
  tickets: QueueTicket[];
}

export type MenuVenueStatus = 'open' | 'paused' | 'closed';
export type MenuTheme = 'dark' | 'light';
export type MenuOrderStatus =
  | 'pending'
  | 'confirmed'
  | 'preparing'
  | 'ready'
  | 'served'
  | 'paid'
  | 'cancelled';
export type MenuBoardMode = 'featured' | 'board' | 'split';

export interface MenuLocalizedText {
  name?: string;
  description?: string;
}

export interface MenuVenue {
  id: string;
  workspace_id: string;
  slug: string;
  name: string;
  tagline: string;
  description: string;
  timezone: string;
  currency: string;
  default_locale: string;
  status: MenuVenueStatus;
  ordering_enabled: boolean;
  require_table_code: boolean;
  public_base_url: string;
  website_url: string;
  theme: MenuTheme;
  accent_color: string;
  logo_media_id: string;
  cover_media_id: string;
  service_charge_cents: number;
  tax_included: boolean;
  welcome_message: string;
  board_footer: string;
  order_qr_mode?: 'one_time_display' | 'static_revocable';
  order_qr_ttl_sec?: number;
  order_session_ttl_sec?: number;
  static_access_token?: string;
  created_at: string;
  updated_at: string;
}

export interface MenuCategory {
  id: string;
  venue_id: string;
  workspace_id: string;
  name: string;
  description: string;
  icon: string;
  sort_order: number;
  visible: boolean;
  translations: Record<string, MenuLocalizedText>;
  created_at: string;
  updated_at: string;
}

export interface MenuItem {
  id: string;
  venue_id: string;
  category_id: string;
  workspace_id: string;
  sku: string;
  name: string;
  description: string;
  price_cents: number;
  promo_price_cents: number;
  promo_label: string;
  image_media_id: string;
  image_url: string;
  featured: boolean;
  available: boolean;
  calories: number;
  prep_minutes: number;
  allergens: string[];
  dietary_tags: string[];
  translations: Record<string, MenuLocalizedText>;
  sort_order: number;
  created_at: string;
  updated_at: string;
}

export interface MenuTable {
  id: string;
  venue_id: string;
  workspace_id: string;
  code: string;
  name: string;
  area: string;
  seats: number;
  active: boolean;
  created_at: string;
  updated_at: string;
}

export interface MenuPromotion {
  id: string;
  venue_id: string;
  workspace_id: string;
  name: string;
  description: string;
  badge_text: string;
  promo_code: string;
  discount_type: 'percent' | 'fixed';
  discount_value: number;
  applies_to: 'all' | 'category' | 'item';
  target_ids: string[];
  min_order_cents: number;
  highlight_on_board: boolean;
  active: boolean;
  starts_at: string;
  ends_at: string;
  created_at: string;
  updated_at: string;
}

export interface MenuOrderItem {
  id: string;
  order_id: string;
  venue_id: string;
  workspace_id: string;
  item_id: string;
  item_name: string;
  unit_price_cents: number;
  original_price_cents: number;
  quantity: number;
  delivered_qty: number;
  notes: string;
  delivered_at?: string;
  created_at: string;
  updated_at: string;
}

export interface MenuOrder {
  id: string;
  venue_id: string;
  workspace_id: string;
  order_date: string;
  seq_number: number;
  order_code: string;
  public_token: string;
  table_id: string;
  table_code: string;
  customer_name: string;
  customer_notes: string;
  locale: string;
  status: MenuOrderStatus;
  promo_code_used: string;
  discount_id: string;
  discount_label: string;
  subtotal_cents: number;
  discount_cents: number;
  service_charge_cents: number;
  total_cents: number;
  payment_status: 'unpaid' | 'paid' | 'partial' | 'refunded' | 'partial_refund';
  items: MenuOrderItem[];
  created_at: string;
  updated_at: string;
  served_at?: string;
  paid_at?: string;
}

export interface MenuVenueStats {
  order_date: string;
  pending_count: number;
  preparing_count: number;
  ready_count: number;
  served_count: number;
  paid_count: number;
  total_orders: number;
  net_revenue_cents: number;
  featured_count: number;
  active_promos: number;
}

export interface MenuVenueDetail {
  venue: MenuVenue;
  categories: MenuCategory[];
  items: MenuItem[];
  tables: MenuTable[];
  promotions: MenuPromotion[];
  orders: MenuOrder[];
  stats: MenuVenueStats;
}

export interface MenuAnalytics {
  venue_id: string;
  currency: string;
  date_from: string;
  date_to: string;
  total_orders: number;
  cancelled_count: number;
  gross_cents: number;
  discount_cents: number;
  net_cents: number;
  avg_ticket_cents: number;
  items_ordered: number;
  items_delivered: number;
  top_items: Array<{
    item_id: string;
    item_name: string;
    qty_ordered: number;
    qty_delivered: number;
    revenue_cents: number;
  }>;
  orders: MenuOrder[];
}

export type QRTargetType = 'url' | 'content' | 'form' | 'wifi' | 'vcard';

export interface QRVCard {
  full_name: string;
  org: string;
  title: string;
  phone: string;
  email: string;
  website: string;
  address: string;
}

export interface QRFormSchema {
  heading: string;
  subheading: string;
  ask_name: boolean;
  ask_email: boolean;
  ask_phone: boolean;
  ask_company: boolean;
  ask_notes: boolean;
  daily_count_label?: string;
  daily_count_timezone?: string;
  consent_label: string;
  submit_label: string;
  success_copy: string;
  redirect_after: string;
}

export interface QRCampaign {
  id: string;
  workspace_id: string;
  short_code: string;
  name: string;
  description: string;
  target_type: QRTargetType;
  target_url: string;
  content_kind: string;
  content_ref: string;
  wifi_ssid: string;
  wifi_password: string;
  wifi_encryption: 'WPA' | 'WEP' | 'nopass';
  wifi_hidden: boolean;
  vcard: QRVCard;
  form_schema: QRFormSchema;
  utm_source: string;
  utm_medium: string;
  utm_campaign: string;
  active: boolean;
  expires_at: string;
  foreground_color: string;
  background_color: string;
  display_title: string;
  display_subtitle: string;
  default_locale: string;
  public_base_url: string;
  total_scans: number;
  last_scanned_at: string;
  qr_mode?: 'one_time_display' | 'static_revocable';
  one_time_ttl_sec?: number;
  revoked_version?: number;
  created_at: string;
  updated_at: string;
}

export interface QRFormSubmission {
  id: string;
  campaign_id: string;
  workspace_id: string;
  name: string;
  email: string;
  phone: string;
  company: string;
  notes: string;
  consent: boolean;
  extra: Record<string, string>;
  locale: string;
  created_at: string;
}

export interface QRAnalytics {
  campaign_id: string;
  short_code: string;
  date_from: string;
  date_to: string;
  total_scans: number;
  unique_scans: number;
  submissions_count: number;
  conversion_rate_pct: number;
  by_os: Record<string, number>;
  by_day: Array<{ date: string; scans: number }>;
  by_hour: Array<{ hour: string; scans: number }>;
}

export type WeatherProvider =
  | 'met_norway'
  | 'bright_sky'
  | 'noaa'
  | 'openweathermap'
  | 'weatherapi'
  | 'tomorrow_io'
  | 'open_meteo_commercial'
  | 'accuweather'
  | 'visual_crossing';

export type WeatherLayout = 'fullscreen' | 'card' | 'sidebar' | 'ticker' | 'forecast-wall';
export type WeatherTheme = 'glass-dark' | 'broadcast-navy' | 'daylight' | 'minimal-mono';

export interface WeatherHourlyPoint {
  time: string;
  temp_c: number;
  condition: string;
  precip_prob: number;
  wind_kmh: number;
}

export interface WeatherDailyPoint {
  date: string;
  temp_min_c: number;
  temp_max_c: number;
  condition: string;
  precip_mm: number;
  wind_max_kmh: number;
}

export interface WeatherSnapshot {
  provider: string;
  attribution: string;
  fetched_at: string;
  condition: string;
  temp_c: number;
  feels_like_c: number;
  humidity_pct: number;
  wind_kmh: number;
  wind_deg: number;
  pressure_hpa: number;
  uv_index: number;
  hourly: WeatherHourlyPoint[];
  daily: WeatherDailyPoint[];
}

export interface WeatherConfig {
  id: string;
  workspace_id: string;
  slug: string;
  name: string;
  city: string;
  country: string;
  latitude: number;
  longitude: number;
  timezone: string;
  provider: WeatherProvider;
  api_key?: string;
  custom_endpoint: string;
  units: 'metric' | 'imperial';
  clock_format: '24h' | '12h';
  default_locale: string;
  layout: WeatherLayout;
  theme: WeatherTheme;
  accent_color: string;
  background_color: string;
  show_hourly: boolean;
  show_daily: boolean;
  show_wind: boolean;
  show_humidity: boolean;
  show_pressure: boolean;
  show_uv: boolean;
  show_feels_like: boolean;
  cache_ttl_sec: number;
  cached_snapshot?: WeatherSnapshot | null;
  last_fetched_at: string;
  last_error: string;
  created_at: string;
  updated_at: string;
}

export interface AirportDirectoryEntry {
  iata: string;
  icao: string;
  name: string;
  city: string;
  country: string;
  timezone: string;
  avinor_free?: boolean;
}

export type AirportProvider =
  | 'demo'
  | 'avinor'
  | 'custom_feed'
  | 'aerodatabox'
  | 'aviationstack'
  | 'flightaware'
  | 'airlabs'
  | 'schiphol';

export type AirportDisplayStyle = 'splitflap' | 'modern-fids' | 'hotel-concierge' | 'compact';
export type AirportTheme = 'solari-classic' | 'solari-amber' | 'midnight-terminal' | 'daylight-concierge';

export interface AirportFlight {
  id: string;
  board_id?: string;
  direction: 'departures' | 'arrivals';
  flight_number: string;
  airline: string;
  city: string;
  airport_code: string;
  scheduled_time: string;
  estimated_time: string;
  terminal: string;
  gate: string;
  status: string;
  delay_minutes: number;
  notes: string;
  manual: boolean;
  active: boolean;
}

export interface AirportSnapshot {
  provider: string;
  attribution: string;
  fetched_at: string;
  flights: AirportFlight[];
}

export interface AirportBoard {
  id: string;
  workspace_id: string;
  slug: string;
  name: string;
  airport_iata: string;
  airport_icao: string;
  airport_name: string;
  timezone: string;
  direction: 'both' | 'departures' | 'arrivals';
  provider: AirportProvider;
  api_key?: string;
  custom_feed_url: string;
  display_style: AirportDisplayStyle;
  theme: AirportTheme;
  accent_color: string;
  background_color: string;
  hotel_name: string;
  hotel_transfer_note: string;
  default_locale: string;
  max_rows: number;
  rotation_sec: number;
  enable_flap_sound: boolean;
  columns: string[];
  cache_ttl_sec: number;
  cached_snapshot?: AirportSnapshot | null;
  last_fetched_at: string;
  last_error: string;
  created_at: string;
  updated_at: string;
}

export type AIProviderType =
  | 'openai'
  | 'google_gemini'
  | 'google_vertex'
  | 'azure_openai'
  | 'bfl_flux'
  | 'stability'
  | 'ideogram'
  | 'recraft'
  | 'openrouter'
  | 'local_openai';

export type AIAuthMode = 'api_key' | 'oauth2' | 'service_account' | 'entra_oauth' | 'local';

export type AIAspectRatio = '16:9' | '9:16' | '1:1' | '4:3' | '3:4' | '21:9' | '32:9';

export interface AICatalogProvider {
  id: AIProviderType;
  name: string;
  auth_modes: AIAuthMode[];
  supports_img2img: boolean;
  supports_oauth: boolean;
  default_model: string;
  models: string[];
  legal_badge: string;
  legal_note: string;
  docs_url: string;
}

export interface AICatalogAspect {
  id: AIAspectRatio;
  label: string;
  width: number;
  height: number;
  orientation: string;
}

export interface AICatalogStyle {
  id: string;
  name: string;
  prompt_suffix: string;
}

export interface AICatalog {
  providers: AICatalogProvider[];
  aspects: AICatalogAspect[];
  styles: AICatalogStyle[];
}

export interface AIProviderConnection {
  id: string;
  workspace_id: string;
  name: string;
  provider_type: AIProviderType;
  auth_mode: AIAuthMode;
  oauth_client_id: string;
  oauth_token_expires_at: string;
  oauth_auth_url: string;
  oauth_token_url: string;
  oauth_scope: string;
  project_id: string;
  region: string;
  endpoint_url: string;
  default_model: string;
  org_id: string;
  daily_limit: number;
  monthly_limit: number;
  enabled: boolean;
  is_default: boolean;
  last_tested_at: string;
  last_error: string;
  created_at: string;
  updated_at: string;
  has_api_key: boolean;
  has_oauth_secret: boolean;
  has_oauth_token: boolean;
  has_service_account: boolean;
  used_today: number;
  used_month: number;
}

export interface AIGeneration {
  id: string;
  workspace_id: string;
  connection_id: string;
  provider_type: AIProviderType;
  model: string;
  mode: 'text2img' | 'img2img';
  prompt: string;
  negative_prompt: string;
  style_preset: string;
  aspect_ratio: AIAspectRatio;
  target_width: number;
  target_height: number;
  fit_exact_canvas: boolean;
  strength: number;
  source_media_id: string;
  output_media_id: string;
  output_sha256: string;
  output_mime_type: string;
  output_bytes: number;
  status: 'completed' | 'failed';
  error_message: string;
  created_by: string;
  created_at: string;
}

// v2.38 Operational Suite + Central Entitlements
export type EntitlementDeploymentMode = 'self_hosted' | 'cloud' | 'enterprise_license';
export type EntitlementPlanTier = 'free_selfhosted' | 'starter' | 'business' | 'enterprise' | 'addon';

export interface EntitlementContext {
  deployment_mode: EntitlementDeploymentMode;
  plan_tier: EntitlementPlanTier;
  active_addons: string[];
  override_flags: Record<string, boolean>;
}

export interface FeatureDecision {
  plugin_id: string;
  key: string;
  allowed: boolean;
  required_tier: string;
  addon_key?: string;
  default_self_hosted: boolean;
  description?: string;
}

export interface EntitlementsResponse {
  context: EntitlementContext;
  features: Record<string, FeatureDecision>;
  managed?: boolean;
}

export interface OpsSheetsFeed {
  id: string;
  workspace_id: string;
  name: string;
  slug: string;
  source_url: string;
  source_format: 'csv' | 'xlsx' | 'gsheets' | string;
  has_auth_header: boolean;
  theme_preset: string;
  hide_out_of_stock: boolean;
  stock_column: string;
  refresh_interval_sec: number;
  pagination_sec: number;
  column_mapping: Record<string, unknown>;
  conditional_rules: Array<Record<string, unknown>>;
  custom_css: string;
  cached_rows: Array<Record<string, unknown>>;
  payload_sha256: string;
  last_synced_at: string;
  last_error: string;
}

export interface OpsAuthProxy {
  id: string;
  workspace_id: string;
  name: string;
  slug: string;
  target_url: string;
  auth_type: 'bearer' | 'api_key' | 'basic' | 'cookie' | 'sso_snapshot' | string;
  header_name: string;
  has_secret: boolean;
  has_extra_headers: boolean;
  crop_rect_selector: string;
  refresh_interval_sec: number;
  strip_frame_headers: boolean;
  fallback_media_id: string;
  snapshot_sha256: string;
  snapshot_at: string;
  alert_on_error: boolean;
  last_status_code: number;
  last_error: string;
}

export interface OpsRoomEvent {
  uid: string;
  title: string;
  organizer?: string;
  start_utc: string;
  end_utc: string;
  source: string;
}

export interface OpsMeetingRoom {
  id: string;
  workspace_id: string;
  name: string;
  slug: string;
  room_code: string;
  ics_url: string;
  has_auth_header: boolean;
  theme: string;
  privacy_mode: boolean;
  qr_instant_book: boolean;
  auto_release_min: number;
  work_hours_start: string;
  work_hours_end: string;
  logo_url: string;
  cached_events: OpsRoomEvent[];
  payload_sha256: string;
  last_synced_at: string;
  last_error: string;
}

export interface OpsEmergencyPreset {
  id: string;
  workspace_id: string;
  name: string;
  headline: string;
  message: string;
  severity: 'Extreme' | 'Severe' | 'Moderate' | string;
  bg_color: string;
  audio_asset_id: string;
  mute_radio: boolean;
  auto_expire_min: number;
  target_group_ids: string[];
  has_webhook_secret: boolean;
  cap_feed_url: string;
  cap_min_severity: string;
  mqtt_topic: string;
}

export interface OpsEmergencyLog {
  id: string;
  preset_id: string;
  override_id: string;
  trigger_source: string;
  triggered_by: string;
  severity: string;
  headline: string;
  message: string;
  target_scope: string;
  mute_radio: boolean;
  status: 'active' | 'cleared' | string;
  activated_at: string;
  cleared_at: string;
  cleared_by: string;
}

export interface OpsRemotePresetCard {
  id: string;
  label: string;
  message: string;
  bg_color: string;
  text_color: string;
  duration_min: number;
}

export interface OpsRemotePin {
  id: string;
  label: string;
  role_tag: string;
  enabled: boolean;
  created_at: string;
}

export interface OpsStoreRemote {
  id: string;
  workspace_id: string;
  name: string;
  short_token: string;
  target_type: string;
  target_id: string;
  presets: OpsRemotePresetCard[];
  allow_custom_text: boolean;
  active_hours_start: string;
  active_hours_end: string;
  pins?: OpsRemotePin[];
}

export interface OpsReviewSource {
  id: string;
  workspace_id: string;
  name: string;
  slug: string;
  provider: string;
  place_id: string;
  feed_url: string;
  has_api_key: boolean;
  min_stars: number;
  exclude_keywords: string;
  max_items: number;
  dwell_sec: number;
  layout: string;
  review_cta_url: string;
  auto_sync_daily: boolean;
  show_avg_badge: boolean;
  last_synced_at: string;
  last_error: string;
}

export interface OpsReview {
  id: string;
  source_id: string;
  author_name: string;
  rating: number;
  comment: string;
  published_at: string;
  status: 'approved' | 'pending' | 'hidden' | string;
}

export interface OpsSponsorCampaign {
  id: string;
  workspace_id: string;
  name: string;
  sponsor_name: string;
  campaign_tag: string;
  media_id: string;
  guaranteed_plays_per_hour: number;
  sov_weight_pct: number;
  loop_every_n: number;
  start_date: string;
  end_date: string;
  report_token: string;
  white_label_brand: string;
  alert_under_delivery: boolean;
  enabled: boolean;
}

export interface OpsSponsorStats {
  campaign: OpsSponsorCampaign;
  total_plays: number;
  total_played_ms: number;
  active_screens: number;
  actual_plays_per_hour: number;
  fulfillment_pct: number;
  under_delivery: boolean;
  certified_digest_sha256: string;
}

export interface OpsWeatherCondition {
  metric: 'temp_c' | 'precip_mm' | 'wind_kmh' | 'uv_index' | 'condition' | string;
  operator: 'gte' | 'lte' | 'gt' | 'lt' | 'eq' | string;
  value: number;
  text?: string;
}

export interface OpsWeatherTrigger {
  id: string;
  workspace_id: string;
  name: string;
  weather_config_id: string;
  device_id: string;
  playlist_id: string;
  media_id: string;
  logic_op: 'AND' | 'OR' | string;
  activate_conditions: OpsWeatherCondition[];
  deactivate_conditions: OpsWeatherCondition[];
  hysteresis_hold_min: number;
  valid_hours_start: string;
  valid_hours_end: string;
  priority: number;
  enabled: boolean;
  is_active: boolean;
  last_activated_at: string;
  last_evaluated_at: string;
}

export interface OpsWeatherTriggerLog {
  id: string;
  trigger_id: string;
  event: string;
  temp_c: number;
  condition: string;
  details: string;
  created_at: string;
}

// ---------- Train Station FIDS (v2.39) ----------

export type TrainProvider =
  | 'demo'
  | 'swiss_opendata'
  | 'digitraffic_fi'
  | 'irail_be'
  | 'entur_no'
  | 'sncf_byo'
  | 'db_byo'
  | 'ns_byo'
  | 'custom_feed';

export type TrainDisplayStyle = 'splitflap' | 'modern-rail' | 'hotel-concierge' | 'compact';
export type TrainTheme = 'solari-classic' | 'solari-blue' | 'dark-modern' | 'light-minimal' | 'high-contrast';

export interface TrainStationDirectoryEntry {
  code: string;
  name: string;
  city: string;
  country: string;
  operator: string;
  timezone: string;
  recommended_provider: TrainProvider | string;
  license_badge: string;
}

export interface TrainDepartureRow {
  id: string;
  board_id?: string;
  direction: 'departures' | 'arrivals' | string;
  train_number: string;
  train_category: string;
  operator: string;
  destination: string;
  station_code: string;
  scheduled_time: string;
  estimated_time: string;
  platform: string;
  status: string;
  delay_minutes: number;
  notes: string;
  manual: boolean;
  active: boolean;
}

export interface TrainSnapshot {
  provider: string;
  attribution: string;
  fetched_at: string;
  payload_sha256: string;
  departures: TrainDepartureRow[];
}

export interface TrainBoard {
  id: string;
  workspace_id: string;
  slug: string;
  name: string;
  station_code: string;
  station_name: string;
  country: string;
  operator_name: string;
  timezone: string;
  direction: 'departures' | 'arrivals' | 'both' | string;
  provider: TrainProvider | string;
  api_key_masked?: string;
  api_client_id?: string;
  custom_feed_url: string;
  display_style: TrainDisplayStyle | string;
  theme: TrainTheme | string;
  accent_color: string;
  background_color: string;
  hotel_name: string;
  hotel_transfer_note: string;
  default_locale: string;
  max_rows: number;
  rotation_sec: number;
  enable_flap_sound: boolean;
  columns: string[];
  cache_ttl_sec: number;
  cached_snapshot?: TrainSnapshot;
  payload_sha256: string;
  last_fetched_at: string;
  last_error: string;
  created_at: string;
  updated_at: string;
}

// ---------- Smart Queue Web & App Advance Booking (v2.40) ----------

export interface BookingTimeRange {
  start: string;
  end: string;
}

export interface WeeklyDaySchedule {
  day_of_week: number;
  open: boolean;
  ranges: BookingTimeRange[];
}

export interface QueueBookingConfig {
  location_id: string;
  workspace_id: string;
  enabled: boolean;
  booking_mode: 'time_window' | 'exact_time' | string;
  slot_duration_min: number;
  buffer_min: number;
  max_bookings_per_slot: number;
  min_notice_min: number;
  max_advance_days: number;
  checkin_window_before_min: number;
  checkin_window_after_min: number;
  weekly_schedule: WeeklyDaySchedule[];
  allowed_embed_origins: string;
  require_app_signature: boolean;
  has_embed_secret: boolean;
  auto_confirm: boolean;
  require_email: boolean;
  require_phone: boolean;
  privacy_notice_url: string;
  welcome_note: string;
  created_at: string;
  updated_at: string;
}

export interface QueueCalendarException {
  id: string;
  location_id: string;
  workspace_id: string;
  exception_date: string;
  is_closed: boolean;
  custom_ranges: BookingTimeRange[];
  note: string;
  created_at: string;
  updated_at: string;
}

export interface QueueAppointment {
  id: string;
  location_id: string;
  service_id: string;
  service_code?: string;
  service_name?: string;
  service_color?: string;
  workspace_id: string;
  reference_code: string;
  manage_token?: string;
  appointment_date: string;
  slot_start: string;
  slot_end: string;
  booking_mode: string;
  status: 'confirmed' | 'pending' | 'checked_in' | 'cancelled' | 'no_show' | string;
  customer_name: string;
  customer_email: string;
  customer_phone: string;
  customer_note: string;
  locale: string;
  source: string;
  external_ref: string;
  ticket_id: string;
  ticket_code?: string;
  ticket_token?: string;
  checked_in_at: string;
  cancelled_at: string;
  created_at: string;
  updated_at: string;
}

export interface QueueEmbedTokenResponse {
  embed_token: string;
  expires_at: string;
  direct_url: string;
  embed_url: string;
  iframe_snippet: string;
  app_headers: Record<string, string>;
}

// ---------- Suite 8 Plugin Avanzati — Blocco 2 (v2.41) ----------

export interface AdvCapabilityWarning {
  device_id: string;
  device_name: string;
  code: string;
  severity: string;
  message: string;
}

export interface AdvCapabilitiesCheckResponse {
  plugin: string;
  devices_checked: number;
  compatible: boolean;
  warnings: AdvCapabilityWarning[];
}

export interface AdvEcoPowerConfig {
  id: string;
  workspace_id: string;
  name: string;
  slug: string;
  device_id: string;
  open_time: string;
  close_time: string;
  auto_sunset_dim: boolean;
  night_dim_pct: number;
  screen_inches: number;
  panel_wattage: number;
  protocol: string;
  latitude: number;
  longitude: number;
  timezone?: string;
  kwh_tariff_eur: number;
  co2_kg_per_kwh: number;
  blackout_fallback: boolean;
  enabled: boolean;
  created_at: string;
  updated_at: string;
}

export interface AdvEcoPowerListItem {
  config: AdvEcoPowerConfig;
  timezone?: string;
  sunrise_utc: string;
  sunset_utc: string;
  sunrise_local?: string;
  sunset_local?: string;
}

export interface AdvEcoESGSummary {
  workspace_id: string;
  config_count: number;
  log_count: number;
  total_hours: number;
  total_kwh_saved: number;
  total_eur_saved: number;
  total_co2_kg_saved: number;
}

export interface AdvEcoPowerLog {
  id: string;
  config_id: string;
  device_id: string;
  action: string;
  protocol_used: string;
  brightness_pct: number;
  duration_hours: number;
  kwh_saved: number;
  eur_saved: number;
  co2_kg_saved: number;
  fallback_applied: boolean;
  created_at: string;
}

export interface AdvCommsBridge {
  id: string;
  workspace_id: string;
  name: string;
  slug: string;
  provider: string;
  channel_name: string;
  feed_url: string;
  has_webhook_secret: boolean;
  has_auth_token: boolean;
  oauth_tenant_id?: string;
  oauth_client_id?: string;
  has_oauth_client_secret?: boolean;
  oauth_scope?: string;
  oauth_token_expires_at?: string;
  emoji_trigger: string;
  require_moderation: boolean;
  hashtag_routes: Record<string, string>;
  theme_preset: string;
  default_duration_sec: number;
  auto_expire_days: number;
  last_synced_at: string;
  last_error: string;
}

export interface AdvCommsMessage {
  id: string;
  bridge_id: string;
  author_name: string;
  channel_name: string;
  title: string;
  body_text: string;
  hashtags: string[];
  target_group: string;
  status: 'pending' | 'approved' | 'rejected' | string;
  created_at: string;
}

export interface AdvLocalizerTranslation {
  locale: string;
  title: string;
  body: string;
  cta?: string;
}

export interface AdvLocalizerSlide {
  id: string;
  workspace_id: string;
  name: string;
  slug: string;
  provider: string;
  has_api_key: boolean;
  source_locale: string;
  target_locales: string[];
  source_title: string;
  source_body: string;
  source_cta: string;
  glossary: string[];
  translations: Record<string, AdvLocalizerTranslation>;
  rotation_sec: number;
  qr_switcher_enabled: boolean;
  qr_override_sec: number;
  active_override_locale: string;
  active_override_until: string;
  payload_sha256: string;
}

export interface AdvTransitDeparture {
  stop_id: string;
  stop_name: string;
  route_short: string;
  route_color: string;
  headsign: string;
  departure: string;
  minutes_away: number;
  delay_minutes: number;
  realtime: boolean;
}

export interface AdvTransitBoard {
  id: string;
  workspace_id: string;
  name: string;
  slug: string;
  gtfs_static_url: string;
  gtfs_rt_url: string;
  latitude: number;
  longitude: number;
  radius_meters: number;
  min_walk_minutes: number;
  max_lines: number;
  multi_stop: boolean;
  line_filter: string[];
  route_colors: Record<string, string>;
  theme: string;
  cached_board?: {
    mode: string;
    stops_matched: number;
    alerts: string[];
    departures: AdvTransitDeparture[];
    fetched_at: string;
    payload_sha256: string;
  };
  last_synced_at: string;
  last_error: string;
}

export interface AdvWebClipper {
  id: string;
  workspace_id: string;
  name: string;
  slug: string;
  target_url: string;
  hide_cookie_banners: boolean;
  custom_hide_selectors: string[];
  clip_selector: string;
  custom_css: string;
  refresh_interval_min: number;
  user_agent_mode: string;
  failure_threshold: number;
  consecutive_failures: number;
  last_http_status: number;
  last_error: string;
  snapshot_mime: string;
  snapshot_b64: string;
  snapshot_sha256: string;
  snapshot_at: string;
}

export interface AdvScanKiosk {
  id: string;
  workspace_id: string;
  name: string;
  slug: string;
  catalog_source_url: string;
  erp_webhook_url: string;
  has_erp_auth: boolean;
  display_timeout_sec: number;
  theme: string;
  currency: string;
  play_scan_beep: boolean;
  enable_cross_sell: boolean;
  payload_sha256: string;
}

export interface AdvDOOHVastConfig {
  id: string;
  workspace_id: string;
  name: string;
  slug: string;
  vast_tag_url: string;
  loop_every_n: number;
  max_duration_sec: number;
  floor_cpm: number;
  blocked_iab_categories: string[];
  blocked_competitors: string[];
  custom_macros: Record<string, string>;
  enabled: boolean;
  cached_creative?: {
    creative_id: string;
    ad_title: string;
    iab_category: string;
    duration_sec: number;
    cpm: number;
    blocked: boolean;
    block_reason?: string;
    fetched_at: string;
  };
  last_fetched_at: string;
  last_error: string;
}

export interface AdvDOOHReconciliation {
  total_impressions: number;
  verified_reconciled: number;
  estimated_revenue: number;
}

export interface AdvHoursDaySlot {
  open: string;
  close: string;
  closed?: boolean;
}

export interface AdvHoursDutyConfig {
  id: string;
  workspace_id: string;
  name: string;
  slug: string;
  country_code: string;
  timezone: string;
  weekly_hours: Record<string, AdvHoursDaySlot>;
  holidays: string[];
  closures: string[];
  open_playlist_id: string;
  closed_playlist_id: string;
  fallback_venue_name: string;
  fallback_address: string;
  fallback_lat: number;
  fallback_lon: number;
  duty_roster_url: string;
  closed_headline: string;
  payload_sha256: string;
}

export interface UpdatePolicy {
  id: string;
  workspace_id: string;
  scope_type: 'workspace' | 'group' | 'device';
  scope_id: string;
  mode: 'smart_off_hours' | 'custom_window' | 'manual' | 'immediate';
  use_off_duty_schedules: boolean;
  days_of_week: number[];
  window_start_hhmm: string;
  window_end_hhmm: string;
  timezone: string;
  scheduled_at_utc?: string;
  auto_update_plugins: boolean;
  auto_import_ota: boolean;
  updated_at: string;
}

export interface OTARollout {
  id: string;
  workspace_id: string;
  release_id: string;
  name: string;
  target_group_ids: string[];
  target_device_ids: string[];
  respect_maintenance_window: boolean;
  force_immediate: boolean;
  waves_pct: number[];
  current_wave_index: number;
  soak_minutes: number;
  max_failure_count: number;
  status: 'scheduled' | 'running' | 'paused' | 'halted' | 'completed' | 'cancelled';
  halt_reason?: string;
  scheduled_start_utc?: string;
  wave_started_at_utc?: string;
  completed_at_utc?: string;
  created_at: string;
  updated_at: string;
}

export interface OTARolloutSummary {
  rollout: OTARollout;
  release_version: string;
  release_os_type: string;
  release_channel: string;
  eligible_devices: number;
  current_wave_target: number;
  current_wave_pct: number;
  counts: {
    staged: number;
    applying: number;
    applied: number;
    rolled_back: number;
    failed: number;
  };
}

export interface StagedPluginUpdate {
  id: string;
  workspace_id: string;
  plugin_id: string;
  plugin_name: string;
  from_version: string;
  target_version: string;
  verified_official: boolean;
  target_group_ids: string[];
  waves_pct: number[];
  current_wave_index: number;
  soak_minutes: number;
  respect_maintenance_window: boolean;
  scheduled_start_utc?: string;
  wave_started_at_utc?: string;
  status: 'staged' | 'running' | 'paused' | 'completed' | 'cancelled';
  created_at: string;
  updated_at: string;
}

export interface UpstreamAsset {
  name: string;
  download_url: string;
  size_bytes: number;
  os_type: string;
  arch: string;
}

export interface UpstreamComponentUpdate {
  component: 'core' | 'player' | 'web-player' | 'plugin-registry' | string;
  current_version: string;
  latest_version: string;
  update_available: boolean;
  min_core_version?: string;
  compatible_with_core?: boolean;
  is_urgent?: boolean;
  release_url: string;
  published_at_utc: string;
  release_notes: string;
  assets: UpstreamAsset[];
  checked_at_utc: string;
}

export interface SystemUpdatesResponse {
  core_version: string;
  components: UpstreamComponentUpdate[];
  errors?: Record<string, string>;
  alerts_sent?: number;
}

export interface ServerUpdateStatus {
  deployment_mode: 'self_hosted' | 'cloud' | string;
  can_update_server: boolean;
  core_version: string;
  latest_core_version?: string;
  cloud_version?: string;
  latest_cloud_version?: string;
  update_available: boolean;
  is_urgent?: boolean;
  release_url?: string;
  release_notes?: string;
  published_at_utc?: string;
  checked_at_utc?: string;
  self_update_mode: 'binary' | 'updater_daemon' | 'cloud_updater' | 'docker' | 'systemd' | 'read_only_container' | string;
  self_update_supported: boolean;
  state?: string;
  last_error?: string;
}

export interface UpdateAlertConfig {
  workspace_id: string;
  enabled: boolean;
  only_urgent: boolean;
  notify_mode: 'update_managers' | 'admins' | 'custom' | 'update_managers_and_custom';
  notify_emails: string;
  updated_at?: string;
  smtp_configured?: boolean;
  smtp_source?: string;
}
