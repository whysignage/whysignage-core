import type {
  ApprovalRequest,
  AuditLog,
  CatalogPlugin,
  ChromaKeySpec,
  Device,
  DeviceGroup,
  EnrollmentTokenInfo,
  FleetMapFeature,
  InstalledPlugin,
  InteractionAnalytics,
  MediaAsset,
  NotificationWebhook,
  OTARelease,
  Playlist,
  ProofOfPlayRecord,
  Role,
  Template,
  User,
  Workspace,
  ZoneOverride,
} from './types';

const TOKEN_STORAGE_KEY = 'whysignage_jwt';

export function getStoredToken(): string | null {
  try {
    return localStorage.getItem(TOKEN_STORAGE_KEY);
  } catch {
    return null;
  }
}

export function setStoredToken(token: string | null): void {
  try {
    if (token) {
      localStorage.setItem(TOKEN_STORAGE_KEY, token);
    } else {
      localStorage.removeItem(TOKEN_STORAGE_KEY);
    }
  } catch {
    // Ignore storage unavailability in tests/sandbox.
  }
}

export function getMediaContentUrl(id: string): string {
  const token = getStoredToken();
  return token
    ? `/api/v1/media/${id}/content?token=${encodeURIComponent(token)}`
    : `/api/v1/media/${id}/content`;
}

export function getMediaThumbnailUrl(id: string): string {
  const token = getStoredToken();
  return token
    ? `/api/v1/media/${id}/thumbnail?token=${encodeURIComponent(token)}`
    : `/api/v1/media/${id}/thumbnail`;
}

export function getHTML5BundleUrl(id: string): string {
  const token = getStoredToken();
  return token
    ? `/api/v1/media/html5/${id}/index.html?token=${encodeURIComponent(token)}`
    : `/api/v1/media/html5/${id}/index.html`;
}

async function request<T>(path: string, init: RequestInit = {}): Promise<T> {
  const token = getStoredToken();
  const headers = new Headers(init.headers);
  if (token) {
    headers.set('Authorization', `Bearer ${token}`);
  }
  if (!(init.body instanceof FormData) && !headers.has('Content-Type') && init.body) {
    headers.set('Content-Type', 'application/json');
  }

  const res = await fetch(path, { ...init, headers });
  if (res.status === 204) {
    return undefined as T;
  }
  const text = await res.text();
  const parsed = text ? JSON.parse(text) : {};
  if (!res.ok) {
    throw new Error(parsed.error || `HTTP ${res.status}`);
  }
  return parsed as T;
}

export const api = {
  authStatus: () => request<{ needs_setup: boolean }>('/api/v1/auth/status'),
  setup: (payload: { email: string; name: string; password: string; workspace_name: string }) =>
    request<{ token: string; user: User }>('/api/v1/auth/setup', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  login: (payload: { email: string; password: string }) =>
    request<{ token: string; user: User }>('/api/v1/auth/login', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  getWorkspace: () => request<Workspace>('/api/v1/workspace'),
  updateWorkspace: (payload: Partial<Workspace> & { kiosk_unlock_password?: string }) =>
    request<Workspace>('/api/v1/workspace', {
      method: 'PATCH',
      body: JSON.stringify(payload),
    }),
  setPairingWindow: (open_minutes: number) =>
    request<Workspace>('/api/v1/workspace/pairing-window', {
      method: 'POST',
      body: JSON.stringify({ open_minutes }),
    }),

  listDevices: () => request<Device[]>('/api/v1/devices'),
  approveDevice: (
    id: string,
    payload: { confirmation_code?: string; confirmed_sas?: string; name: string; group_id?: string; template_id?: string }
  ) =>
    request<Device>(`/api/v1/devices/${id}/approve`, {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  revokeDevice: (id: string) =>
    request<{ status: string }>(`/api/v1/devices/${id}/revoke`, { method: 'POST' }),
  patchDevice: (
    id: string,
    payload: {
      name?: string;
      group_id?: string;
      template_id?: string;
      assignment_locked?: boolean;
      tags?: string[];
    }
  ) =>
    request<Device>(`/api/v1/devices/${id}`, {
      method: 'PATCH',
      body: JSON.stringify(payload),
    }),
  listDeviceOutputs: (deviceId: string) =>
    request<import('./types').DisplayOutput[]>(`/api/v1/devices/${deviceId}/outputs`),
  upsertDeviceOutput: (
    deviceId: string,
    payload: Partial<import('./types').DisplayOutput>,
    outputId?: string
  ) =>
    request<import('./types').DisplayOutput>(
      outputId
        ? `/api/v1/devices/${deviceId}/outputs/${outputId}`
        : `/api/v1/devices/${deviceId}/outputs`,
      {
        method: outputId ? 'PUT' : 'POST',
        body: JSON.stringify(payload),
      }
    ),
  deleteDeviceOutput: (deviceId: string, outputId: string) =>
    request<{ status: string }>(`/api/v1/devices/${deviceId}/outputs/${outputId}`, {
      method: 'DELETE',
    }),
  previewTagExpr: (expr: string, entity: 'devices' | 'media' = 'devices', smartSort?: string) =>
    request<import('./types').TagPreviewResponse>('/api/v1/tags/preview', {
      method: 'POST',
      body: JSON.stringify({
        expr,
        entity,
        ...(smartSort ? { smart_sort: smartSort } : {}),
      }),
    }),
  deleteDevice: (id: string) => request<void>(`/api/v1/devices/${id}`, { method: 'DELETE' }),
  bulkDevices: (payload: {
    device_ids: string[];
    action:
      | 'assign_template'
      | 'assign_group'
      | 'display_on'
      | 'display_off'
      | 'check_ota'
      | 'reload_manifest'
      | 'reboot';
    template_id?: string;
    group_id?: string;
  }) =>
    request<{
      action: string;
      updated: string[];
      skipped_locked: string[];
      dispatched_ws: number;
    }>('/api/v1/devices/bulk', { method: 'POST', body: JSON.stringify(payload) }),

  listGroups: () => request<DeviceGroup[]>('/api/v1/groups'),
  createGroup: (payload: {
    name: string;
    description: string;
    kiosk_unlock_password?: string;
    approval_policy?: string;
    required_approvals?: number;
  }) => request<DeviceGroup>('/api/v1/groups', { method: 'POST', body: JSON.stringify(payload) }),
  updateGroup: (
    id: string,
    payload: {
      name?: string;
      description?: string;
      kiosk_unlock_password?: string;
      approval_policy?: string;
      required_approvals?: number;
    }
  ) =>
    request<DeviceGroup>(`/api/v1/groups/${id}`, {
      method: 'PATCH',
      body: JSON.stringify(payload),
    }),
  deleteGroup: (id: string) => request<void>(`/api/v1/groups/${id}`, { method: 'DELETE' }),

  listEnrollmentTokens: () => request<EnrollmentTokenInfo[]>('/api/v1/enrollment-tokens'),
  createEnrollmentToken: (payload: {
    target_group_id?: string;
    max_uses: number;
    ttl_minutes: number;
    require_manual_approval: boolean;
  }) =>
    request<{ token: string; qr_payload: string; info: EnrollmentTokenInfo }>(
      '/api/v1/enrollment-tokens',
      { method: 'POST', body: JSON.stringify(payload) }
    ),
  deleteEnrollmentToken: (id: string) =>
    request<void>(`/api/v1/enrollment-tokens/${id}`, { method: 'DELETE' }),

  listMedia: (includeArchived = false) =>
    request<MediaAsset[]>(includeArchived ? '/api/v1/media?include_archived=1' : '/api/v1/media'),
  uploadMedia: (
    file: File,
    durationMs = 10000,
    options?: {
      tags?: string[];
      hasAudio?: boolean;
      durationDetected?: boolean;
      chromaKey?: ChromaKeySpec;
      validFrom?: string;
      expiresAt?: string;
      autoArchive?: boolean;
    }
  ) => {
    const fd = new FormData();
    fd.append('file', file);
    fd.append('duration_ms', String(durationMs));
    if (options?.durationDetected) {
      fd.append('duration_detected', '1');
    }
    if (options?.hasAudio !== undefined) {
      fd.append('has_audio', options.hasAudio ? '1' : '0');
    }
    if (options?.tags && options.tags.length > 0) {
      fd.append('tags', JSON.stringify(options.tags));
    }
    if (options?.chromaKey) {
      fd.append('chroma_key', JSON.stringify(options.chromaKey));
    }
    if (options?.validFrom) {
      fd.append('valid_from', options.validFrom);
    }
    if (options?.expiresAt) {
      fd.append('expires_at', options.expiresAt);
    }
    if (options?.autoArchive !== undefined) {
      fd.append('auto_archive', options.autoArchive ? '1' : '0');
    }
    return request<MediaAsset>('/api/v1/media', { method: 'POST', body: fd });
  },
  updateMedia: (
    id: string,
    payload: {
      tags?: string[];
      duration_ms?: number;
      has_audio?: boolean;
      chroma_key?: ChromaKeySpec;
      valid_from?: string;
      expires_at?: string;
      auto_archive?: boolean;
      archived_at?: string;
    }
  ) =>
    request<MediaAsset>(`/api/v1/media/${id}`, {
      method: 'PATCH',
      body: JSON.stringify(payload),
    }),
  deleteMedia: (id: string) => request<void>(`/api/v1/media/${id}`, { method: 'DELETE' }),

  listTemplates: () => request<Template[]>('/api/v1/templates'),
  createTemplate: (payload: Partial<Template>) =>
    request<Template>('/api/v1/templates', { method: 'POST', body: JSON.stringify(payload) }),
  updateTemplate: (id: string, payload: Partial<Template>) =>
    request<
      Template & { status?: string; approval_request?: ApprovalRequest; template?: Template }
    >(`/api/v1/templates/${id}`, { method: 'PUT', body: JSON.stringify(payload) }),
  deleteTemplate: (id: string) => request<void>(`/api/v1/templates/${id}`, { method: 'DELETE' }),

  listPlaylists: () => request<Playlist[]>('/api/v1/playlists'),
  createPlaylist: (payload: Partial<Playlist>) =>
    request<Playlist>('/api/v1/playlists', { method: 'POST', body: JSON.stringify(payload) }),
  updatePlaylist: (id: string, payload: Partial<Playlist>) =>
    request<Playlist>(`/api/v1/playlists/${id}`, { method: 'PUT', body: JSON.stringify(payload) }),
  deletePlaylist: (id: string) => request<void>(`/api/v1/playlists/${id}`, { method: 'DELETE' }),

  publish: (payload: {
    template_id: string;
    device_ids: string[];
    group_ids?: string[];
    target_tag_expr?: string;
  }) =>
    request<{ template_id: string; published: string[] }>('/api/v1/publish', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  listAuditLogs: (filters?: {
    q?: string;
    severity?: string;
    action?: string;
    from?: string;
    to?: string;
    actor_id?: string;
    limit?: number;
    offset?: number;
  }) => {
    const params = new URLSearchParams();
    if (filters?.q) params.set('q', filters.q);
    if (filters?.severity) params.set('severity', filters.severity);
    if (filters?.action) params.set('action', filters.action);
    if (filters?.from) params.set('from', filters.from);
    if (filters?.to) params.set('to', filters.to);
    if (filters?.actor_id) params.set('actor_id', filters.actor_id);
    if (filters?.limit) params.set('limit', String(filters.limit));
    if (filters?.offset) params.set('offset', String(filters.offset));
    const qs = params.toString();
    return request<AuditLog[]>(`/api/v1/audit-logs${qs ? `?${qs}` : ''}`);
  },
  exportAuditLogsCsv: async (filters?: {
    q?: string;
    severity?: string;
    action?: string;
    from?: string;
    to?: string;
  }): Promise<string> => {
    const params = new URLSearchParams({ format: 'csv', limit: '1000' });
    if (filters?.q) params.set('q', filters.q);
    if (filters?.severity) params.set('severity', filters.severity);
    if (filters?.action) params.set('action', filters.action);
    if (filters?.from) params.set('from', filters.from);
    if (filters?.to) params.set('to', filters.to);
    const token = getStoredToken();
    const headers = new Headers();
    if (token) headers.set('Authorization', `Bearer ${token}`);
    const res = await fetch(`/api/v1/audit-logs?${params.toString()}`, { headers });
    if (!res.ok) {
      throw new Error(`HTTP ${res.status}`);
    }
    return res.text();
  },

  // Phase 2 APIs
  listRoles: () => request<Role[]>('/api/v1/roles'),
  createRole: (payload: { name: string; permissions: string[]; allowed_group_ids?: string[] }) =>
    request<Role>('/api/v1/roles', { method: 'POST', body: JSON.stringify(payload) }),
  deleteRole: (id: string) => request<void>(`/api/v1/roles/${id}`, { method: 'DELETE' }),
  listUsers: () => request<User[]>('/api/v1/users'),
  createUser: (payload: { email: string; name: string; password: string; role: string }) =>
    request<User>('/api/v1/users', { method: 'POST', body: JSON.stringify(payload) }),
  updateUser: (id: string, payload: { name?: string; role?: string; role_id?: string }) =>
    request<User>(`/api/v1/users/${id}`, { method: 'PATCH', body: JSON.stringify(payload) }),
  deleteUser: (id: string) => request<void>(`/api/v1/users/${id}`, { method: 'DELETE' }),

  listApprovals: () => request<ApprovalRequest[]>('/api/v1/approvals'),
  createApproval: (payload: {
    resource_type: string;
    resource_id: string;
    zone_id?: string;
    policy: string;
    required_approvals: number;
    payload?: unknown;
  }) => request<ApprovalRequest>('/api/v1/approvals', { method: 'POST', body: JSON.stringify(payload) }),
  reviewApproval: (id: string, payload: { decision: 'approved' | 'rejected'; comment: string }) =>
    request<ApprovalRequest>(`/api/v1/approvals/${id}/review`, {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  getApprovalQuickLink: (id: string) =>
    request<{ request_id: string; review_url: string; expires_at_utc: string }>(
      `/api/v1/approvals/${id}/quick-link`
    ),

  listWebhooks: () => request<NotificationWebhook[]>('/api/v1/webhooks'),
  createWebhook: (payload: { name: string; url: string; events: string[] }) =>
    request<NotificationWebhook>('/api/v1/webhooks', { method: 'POST', body: JSON.stringify(payload) }),
  testWebhook: (id: string) =>
    request<{ status: string; channel: string; http_status: number; error?: string }>(
      `/api/v1/webhooks/${id}/test`,
      { method: 'POST', body: '{}' }
    ),
  deleteWebhook: (id: string) => request<void>(`/api/v1/webhooks/${id}`, { method: 'DELETE' }),

  listOverrides: () => request<ZoneOverride[]>('/api/v1/overrides'),
  createOverride: (payload: Partial<ZoneOverride>) =>
    request<ZoneOverride>('/api/v1/overrides', { method: 'POST', body: JSON.stringify(payload) }),
  updateOverride: (id: string, payload: Partial<ZoneOverride>) =>
    request<ZoneOverride>(`/api/v1/overrides/${id}`, { method: 'PUT', body: JSON.stringify(payload) }),
  deleteOverride: (id: string) => request<void>(`/api/v1/overrides/${id}`, { method: 'DELETE' }),

  getFleetMap: () =>
    request<{ type: string; features: FleetMapFeature[]; map_tile_url?: string }>('/api/v1/fleet/map'),
  updateDeviceLocation: (
    id: string,
    payload: { lat?: number; lng?: number; location_label?: string; ota_channel?: string }
  ) =>
    request<Device>(`/api/v1/devices/${id}/location`, {
      method: 'PATCH',
      body: JSON.stringify(payload),
    }),
  requestScreenshot: (id: string) =>
    request<{ device_id: string; dispatched_ws: boolean }>(`/api/v1/devices/${id}/screenshot-request`, {
      method: 'POST',
    }),
  getScreenshot: (id: string) =>
    request<{ device_id: string; image_b64: string; captured_at: string }>(
      `/api/v1/devices/${id}/screenshot`
    ),
  sendDeviceCommand: (id: string, action: string) =>
    request<{
      device_id: string;
      action: string;
      dispatched_ws?: boolean;
      ota_available?: boolean;
      latest_version?: string;
      current_version?: string;
      message?: string;
    }>(`/api/v1/devices/${id}/command`, {
      method: 'POST',
      body: JSON.stringify({ action }),
    }),

  listProofOfPlay: (deviceId = '') =>
    request<ProofOfPlayRecord[]>(
      `/api/v1/analytics/proof-of-play${deviceId ? `?device_id=${encodeURIComponent(deviceId)}` : ''}`
    ),
  listProofOfPlayFiltered: (params: {
    device_id?: string;
    media_id?: string;
    from?: string;
    to?: string;
  }) => {
    const qs = new URLSearchParams();
    if (params.device_id) qs.set('device_id', params.device_id);
    if (params.media_id) qs.set('media_id', params.media_id);
    if (params.from) qs.set('from', params.from);
    if (params.to) qs.set('to', params.to);
    const tail = qs.toString();
    return request<ProofOfPlayRecord[]>(
      `/api/v1/analytics/proof-of-play${tail ? `?${tail}` : ''}`
    );
  },
  exportProofOfPlay: async (
    format: 'csv' | 'json' | 'pdf',
    params: { device_id?: string; media_id?: string; from?: string; to?: string } = {}
  ): Promise<Blob> => {
    const qs = new URLSearchParams();
    qs.set('format', format);
    if (params.device_id) qs.set('device_id', params.device_id);
    if (params.media_id) qs.set('media_id', params.media_id);
    if (params.from) qs.set('from', params.from);
    if (params.to) qs.set('to', params.to);
    const token = getStoredToken();
    const res = await fetch(`/api/v1/analytics/proof-of-play?${qs.toString()}`, {
      headers: token ? { Authorization: `Bearer ${token}` } : {},
    });
    if (!res.ok) {
      throw new Error(`HTTP ${res.status}`);
    }
    return res.blob();
  },
  getInteractionAnalytics: () => request<InteractionAnalytics>('/api/v1/analytics/interactions'),

  searchPluginStore: (q = '', category = '') =>
    request<CatalogPlugin[]>(
      `/api/v1/plugins/store?q=${encodeURIComponent(q)}&category=${encodeURIComponent(category)}`
    ),
  listInstalledPlugins: () => request<InstalledPlugin[]>('/api/v1/plugins/installed'),
  installPlugin: (payload: { plugin_id?: string; manifest?: Record<string, unknown> }) =>
    request<InstalledPlugin>('/api/v1/plugins/install', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  updatePluginConfig: (id: string, config: Record<string, unknown>) =>
    request<{ id: string }>(`/api/v1/plugins/${id}/config`, {
      method: 'PUT',
      body: JSON.stringify({ config }),
    }),
  togglePlugin: (id: string, enabled: boolean) =>
    request<{ id: string; enabled: boolean }>(`/api/v1/plugins/${id}/toggle`, {
      method: 'PATCH',
      body: JSON.stringify({ enabled }),
    }),
  invokePluginWasm: (id: string, kv?: Record<string, string>) =>
    request<{
      plugin_id: string;
      exit_code: number;
      logs: Array<{ PluginID: string; Level: number; Message: string }>;
      events: Array<{ PluginID: string; Name: string; Payload: string }>;
      kv: Record<string, string>;
    }>(`/api/v1/plugins/${id}/invoke`, {
      method: 'POST',
      body: JSON.stringify({ kv: kv || {} }),
    }),
  uninstallPlugin: (id: string) => request<void>(`/api/v1/plugins/${id}`, { method: 'DELETE' }),

  listOTAReleases: () => request<OTARelease[]>('/api/v1/ota/releases'),
  uploadOTARelease: (file: File, meta: { channel: string; version: string; os_type: string; arch: string; release_notes?: string }) => {
    const fd = new FormData();
    fd.append('file', file);
    fd.append('channel', meta.channel);
    fd.append('version', meta.version);
    fd.append('os_type', meta.os_type);
    fd.append('arch', meta.arch);
    if (meta.release_notes) fd.append('release_notes', meta.release_notes);
    return request<OTARelease>('/api/v1/ota/releases', { method: 'POST', body: fd });
  },
  rolloutOTARelease: (id: string, deviceIds?: string[]) =>
    request<{
      release_id: string;
      version: string;
      channel: string;
      targeted_count: number;
      dispatched_count: number;
    }>(`/api/v1/ota/releases/${id}/rollout`, {
      method: 'POST',
      body: JSON.stringify(deviceIds && deviceIds.length > 0 ? { device_ids: deviceIds } : {}),
    }),
  promoteOTARelease: (id: string, channel?: string) =>
    request<OTARelease>(`/api/v1/ota/releases/${id}/promote`, {
      method: 'POST',
      body: JSON.stringify(channel ? { channel } : {}),
    }),
  deleteOTARelease: (id: string) => request<void>(`/api/v1/ota/releases/${id}`, { method: 'DELETE' }),

  // Phase 3: Wayfinder, Triggers, CAP 1.2, Integrations, Bandwidth Policy
  listWayfinderBuildings: () => request<import('./types').WayfinderBuildingRecord[]>('/api/v1/wayfinder/buildings'),
  saveWayfinderBuilding: (graph: import('./types').WayfinderBuildingGraph) =>
    request<import('./types').WayfinderBuildingRecord>('/api/v1/wayfinder/buildings', {
      method: 'POST',
      body: JSON.stringify(graph),
    }),
  updateWayfinderBuilding: (id: string, graph: import('./types').WayfinderBuildingGraph) =>
    request<import('./types').WayfinderBuildingRecord>(`/api/v1/wayfinder/buildings/${id}`, {
      method: 'PUT',
      body: JSON.stringify(graph),
    }),
  uploadPluginZip: (file: File) => {
    const fd = new FormData();
    fd.append('file', file);
    return request<InstalledPlugin>('/api/v1/plugins/upload-zip', { method: 'POST', body: fd });
  },
  deleteWayfinderBuilding: (id: string) => request<void>(`/api/v1/wayfinder/buildings/${id}`, { method: 'DELETE' }),
  computeWayfinderRoute: (buildingId: string, body: { from_node_id: string; to_node_id?: string; to_poi_id?: string; accessible_only: boolean; locale?: string }) =>
    request<import('./types').WayfinderRouteResult>(`/api/v1/wayfinder/buildings/${buildingId}/route`, {
      method: 'POST',
      body: JSON.stringify(body),
    }),

  listTriggers: () => request<import('./types').TriggerRule[]>('/api/v1/triggers'),
  createTrigger: (body: Partial<import('./types').TriggerRule>) =>
    request<import('./types').TriggerRule>('/api/v1/triggers', { method: 'POST', body: JSON.stringify(body) }),
  toggleTrigger: (id: string, enabled: boolean) =>
    request<import('./types').TriggerRule>(`/api/v1/triggers/${id}`, {
      method: 'PATCH',
      body: JSON.stringify({ enabled }),
    }),
  testTrigger: (id: string) =>
    request<{ status: string; override_id: string; priority: number; expires_at: string }>(
      `/api/v1/triggers/${id}/test`,
      { method: 'POST', body: '{}' }
    ),
  deleteTrigger: (id: string) => request<void>(`/api/v1/triggers/${id}`, { method: 'DELETE' }),
  resetTriggers: () => request<{ status: string }>('/api/v1/triggers/reset', { method: 'POST', body: '{}' }),

  listCapAlerts: () => request<import('./types').CAPAlertRecord[]>('/api/v1/cap/alerts'),
  ingestCapAlert: (xmlOrJson: string) =>
    request<{ alert: import('./types').CAPAlertRecord; emergency: boolean; override_id: string }>('/api/v1/cap/ingest', {
      method: 'POST',
      body: xmlOrJson,
    }),

  listIntegrations: () => request<import('./types').IntegrationRecord[]>('/api/v1/integrations'),
  createIntegration: (body: { kind: string; name: string; base_url: string; config?: Record<string, unknown> }) =>
    request<import('./types').IntegrationRecord>('/api/v1/integrations', { method: 'POST', body: JSON.stringify(body) }),
  deleteIntegration: (id: string) => request<void>(`/api/v1/integrations/${id}`, { method: 'DELETE' }),
  testIntegration: (id: string) => request<{ status: string; result?: unknown; error?: string }>(`/api/v1/integrations/${id}/test`, { method: 'POST', body: '{}' }),
  syncIntegrationToDataBound: (id: string) =>
    request<{ source: import('./types').DataBoundSourceRecord; count: number }>(
      `/api/v1/integrations/${id}/sync-databound`,
      { method: 'POST', body: '{}' }
    ),

  getBandwidthPolicy: () => request<import('./types').BandwidthPolicy>('/api/v1/bandwidth/policy'),
  updateBandwidthPolicy: (pol: import('./types').BandwidthPolicy) =>
    request<import('./types').BandwidthPolicy>('/api/v1/bandwidth/policy', { method: 'PUT', body: JSON.stringify(pol) }),

  // Phase 4: Multi-Tenancy, White-Label, SSO, Edge AI, Data-Bound & Videowall
  listTenants: () => request<import('./types').TenantSummary[]>('/api/v1/enterprise/tenants'),
  createTenant: (body: { name: string; locale?: string }) =>
    request<Workspace>('/api/v1/enterprise/tenants', { method: 'POST', body: JSON.stringify(body) }),
  switchTenant: (id: string) =>
    request<{ token: string; workspace: Workspace }>(`/api/v1/enterprise/tenants/${id}/switch`, { method: 'POST', body: '{}' }),

  getPublicBranding: (domainOrOpts?: string | { domain?: string; workspaceId?: string }) => {
    const params = new URLSearchParams();
    if (typeof domainOrOpts === 'string' && domainOrOpts.trim()) {
      params.set('domain', domainOrOpts.trim());
    } else if (domainOrOpts && typeof domainOrOpts === 'object') {
      if (domainOrOpts.domain?.trim()) params.set('domain', domainOrOpts.domain.trim());
      if (domainOrOpts.workspaceId?.trim()) params.set('workspace_id', domainOrOpts.workspaceId.trim());
    }
    const qs = params.toString();
    return request<import('./types').TenantBranding>(`/api/v1/branding${qs ? `?${qs}` : ''}`);
  },
  updateBranding: (body: Partial<import('./types').TenantBranding>) =>
    request<import('./types').TenantBranding>('/api/v1/enterprise/branding', { method: 'PUT', body: JSON.stringify(body) }),
  getEnterpriseLicense: () => request<import('./types').EnterpriseLicenseRecord>('/api/v1/enterprise/license'),
  activateEnterpriseLicense: (body: {
    claims_b64: string;
    signature_b64: string;
    public_key_b64: string;
  }) =>
    request<{ record: import('./types').EnterpriseLicenseRecord; verified: Record<string, unknown> }>(
      '/api/v1/enterprise/license',
      { method: 'PUT', body: JSON.stringify(body) }
    ),

  listPublicSsoProviders: (domainOrOpts?: string | { domain?: string; workspaceId?: string }) => {
    const params = new URLSearchParams();
    if (typeof domainOrOpts === 'string' && domainOrOpts.trim()) {
      params.set('domain', domainOrOpts.trim());
    } else if (domainOrOpts && typeof domainOrOpts === 'object') {
      if (domainOrOpts.domain?.trim()) params.set('domain', domainOrOpts.domain.trim());
      if (domainOrOpts.workspaceId?.trim()) params.set('workspace_id', domainOrOpts.workspaceId.trim());
    }
    const qs = params.toString();
    return request<import('./types').PublicSSOProvider[]>(`/api/v1/sso/providers/public${qs ? `?${qs}` : ''}`);
  },
  listSsoProviders: () => request<import('./types').SSOProviderRecord[]>('/api/v1/enterprise/sso/providers'),
  createSsoProvider: (body: { kind: string; name: string; config?: Record<string, unknown> }) =>
    request<import('./types').SSOProviderRecord>('/api/v1/enterprise/sso/providers', { method: 'POST', body: JSON.stringify(body) }),
  deleteSsoProvider: (id: string) => request<void>(`/api/v1/enterprise/sso/providers/${id}`, { method: 'DELETE' }),
  startOidcLogin: (providerId: string) =>
    request<{ authorize_url: string; state: string; code_verifier: string }>(
      `/api/v1/auth/sso/oidc/${encodeURIComponent(providerId)}/start`
    ),
  completeOidcCallback: (
    providerId: string,
    payload: { code: string; state: string; code_verifier: string }
  ) =>
    request<{ token: string; user: User }>(
      `/api/v1/auth/sso/oidc/${encodeURIComponent(providerId)}/callback`,
      { method: 'POST', body: JSON.stringify(payload) }
    ),
  loginWithLdap: (providerId: string, payload: { username: string; password: string }) =>
    request<{ token: string; user: User }>(
      `/api/v1/auth/sso/ldap/${encodeURIComponent(providerId)}/login`,
      { method: 'POST', body: JSON.stringify(payload) }
    ),
  loginWithSaml: (providerId: string, samlResponse: string) =>
    request<{ token: string; user: User }>(
      `/api/v1/auth/sso/saml/${encodeURIComponent(providerId)}/acs`,
      { method: 'POST', body: JSON.stringify({ saml_response: samlResponse }) }
    ),

  getEdgeAiSummary: () => request<import('./types').EdgeAISummary>('/api/v1/analytics/edge-ai'),

  listDataBoundSources: () => request<import('./types').DataBoundSourceRecord[]>('/api/v1/databound/sources'),
  createDataBoundSource: (body: {
    name: string;
    kind: string;
    url?: string;
    root_path?: string;
    headers?: Record<string, string>;
    rows?: Array<Record<string, unknown>>;
    csv_text?: string;
  }) =>
    request<import('./types').DataBoundSourceRecord>('/api/v1/databound/sources', { method: 'POST', body: JSON.stringify(body) }),
  updateDataBoundRows: (
    id: string,
    body: { rows?: Array<Record<string, unknown>>; csv_text?: string }
  ) =>
    request<{
      source?: import('./types').DataBoundSourceRecord;
      rows: Array<Record<string, unknown>>;
      count: number;
    }>(`/api/v1/databound/sources/${id}/rows`, { method: 'PUT', body: JSON.stringify(body) }),
  syncDataBoundSource: (id: string) =>
    request<{ rows: Array<Record<string, unknown>>; count: number }>(`/api/v1/databound/sources/${id}/sync`, { method: 'POST', body: '{}' }),
  deleteDataBoundSource: (id: string) => request<void>(`/api/v1/databound/sources/${id}`, { method: 'DELETE' }),

  listVideowalls: () => request<import('./types').WallLayout[]>('/api/v1/videowalls'),
  createVideowall: (wall: Partial<import('./types').WallLayout>) =>
    request<import('./types').WallLayout>('/api/v1/videowalls', { method: 'POST', body: JSON.stringify(wall) }),
  updateVideowall: (id: string, wall: Partial<import('./types').WallLayout>) =>
    request<{ wall: import('./types').WallLayout; tiles: import('./types').TileViewport[] }>(
      `/api/v1/videowalls/${id}`,
      { method: 'PUT', body: JSON.stringify(wall) }
    ),
  getVideowallTiles: (id: string) =>
    request<{ wall: import('./types').WallLayout; tiles: import('./types').TileViewport[] }>(`/api/v1/videowalls/${id}/tiles`),
  deleteVideowall: (id: string) => request<void>(`/api/v1/videowalls/${id}`, { method: 'DELETE' }),

  // v1.2.0: Device Remote Config, Plugin Assets/Registry, Reseller Quotas & Billing
  getDeviceConfig: (id: string) =>
    request<import('./types').DeviceConfig>(`/api/v1/devices/${id}/config`),
  updateDeviceConfig: (
    id: string,
    cfg: Partial<import('./types').DeviceConfig> & { kiosk_unlock_password?: string }
  ) =>
    request<import('./types').DeviceConfig>(`/api/v1/devices/${id}/config`, {
      method: 'PATCH',
      body: JSON.stringify(cfg),
    }),
  getPluginAssetUrl: (pluginId: string, assetPath: string) => {
    const clean = assetPath.replace(/^\/+/, '');
    const tok = getStoredToken();
    return `/api/v1/plugins/${encodeURIComponent(pluginId)}/assets/${clean}${tok ? `?token=${encodeURIComponent(tok)}` : ''}`;
  },
  verifyPluginRegistry: (envelope: Record<string, unknown>, trusted_public_key_b64 = '') =>
    request<{ version: number; generated_at_utc: string; plugins: CatalogPlugin[] }>(
      '/api/v1/plugins/registry/verify',
      {
        method: 'POST',
        body: JSON.stringify({ envelope, trusted_public_key_b64 }),
      }
    ),
  installRegistryPlugin: (body: {
    download_url: string;
    zip_sha256?: string;
    verified_official?: boolean;
  }) =>
    request<import('./types').InstalledPlugin>('/api/v1/plugins/registry/install', {
      method: 'POST',
      body: JSON.stringify(body),
    }),
  getPluginKv: (id: string) =>
    request<{ plugin_id: string; kv: Record<string, string> }>(
      `/api/v1/plugins/${encodeURIComponent(id)}/kv`
    ),
  updatePluginKv: (id: string, kv: Record<string, string>, delete_keys?: string[]) =>
    request<{ plugin_id: string; kv: Record<string, string> }>(
      `/api/v1/plugins/${encodeURIComponent(id)}/kv`,
      {
        method: 'PUT',
        body: JSON.stringify({ kv, delete_keys }),
      }
    ),
  deletePluginKvKey: (id: string, key: string) =>
    request<void>(
      `/api/v1/plugins/${encodeURIComponent(id)}/kv/${encodeURIComponent(key)}`,
      { method: 'DELETE' }
    ),
  getTenantQuota: (id: string) =>
    request<import('./types').TenantQuota>(`/api/v1/enterprise/tenants/${id}/quota`),
  updateTenantQuota: (id: string, quota: Partial<import('./types').TenantQuota>) =>
    request<import('./types').TenantQuota>(`/api/v1/enterprise/tenants/${id}/quota`, {
      method: 'PUT',
      body: JSON.stringify(quota),
    }),
  getBillingSummary: () =>
    request<import('./types').BillingSummary>('/api/v1/enterprise/billing/summary'),

  // v1.3.0: RBAC session permissions, Role Editor, Power Schedule & Real-Time Live Screen Streaming
  authMe: () => request<import('./types').CurrentUserSession>('/api/v1/auth/me'),
  updateAuthMe: (payload: {
    name?: string;
    locale?: string;
    ui_mode?: '' | 'easy' | 'pro';
    current_password?: string;
    new_password?: string;
  }) =>
    request<import('./types').CurrentUserSession>('/api/v1/auth/me', {
      method: 'PATCH',
      body: JSON.stringify(payload),
    }),
  listAllPermissions: () => request<string[]>('/api/v1/rbac/permissions'),
  updateRole: (id: string, payload: { name: string; permissions: string[]; allowed_group_ids?: string[] }) =>
    request<Role>(`/api/v1/roles/${id}`, {
      method: 'PUT',
      body: JSON.stringify(payload),
    }),
  getDevicePowerSchedule: (id: string) =>
    request<import('./types').PowerSchedule>(`/api/v1/devices/${id}/power-schedule`),
  updateDevicePowerSchedule: (id: string, sched: import('./types').PowerSchedule) =>
    request<import('./types').PowerSchedule>(`/api/v1/devices/${id}/power-schedule`, {
      method: 'PUT',
      body: JSON.stringify(sched),
    }),
  startLiveStream: (
    deviceId: string,
    opts: { fps?: number; max_duration_sec?: number; quality?: 'low' | 'medium' | 'high' } = {}
  ) =>
    request<{ session: import('./types').LiveStreamSession; dispatched_ws: boolean }>(
      `/api/v1/devices/${deviceId}/live-stream/start`,
      { method: 'POST', body: JSON.stringify(opts) }
    ),
  stopLiveStream: (deviceId: string) =>
    request<{ stopped: boolean; dispatched_ws: boolean }>(
      `/api/v1/devices/${deviceId}/live-stream/stop`,
      { method: 'POST', body: '{}' }
    ),
  getLiveStreamStatus: (deviceId: string) =>
    request<{ active: boolean; session: import('./types').LiveStreamSession | null }>(
      `/api/v1/devices/${deviceId}/live-stream/status`
    ),

  // v1.4.0: Template-switching Dayparting & Offline HTML5 .ZIP Bundles
  uploadHTML5Zip: (file: File) => {
    const fd = new FormData();
    fd.append('file', file);
    return request<import('./types').HTML5ZipUploadResponse>('/api/v1/media/html5-zip', {
      method: 'POST',
      body: fd,
    });
  },
  listTemplateSchedules: () =>
    request<import('./types').TemplateSchedule[]>('/api/v1/template-schedules'),
  createTemplateSchedule: (payload: Partial<import('./types').TemplateSchedule>) =>
    request<import('./types').TemplateSchedule>('/api/v1/template-schedules', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  updateTemplateSchedule: (id: string, payload: Partial<import('./types').TemplateSchedule>) =>
    request<import('./types').TemplateSchedule>(`/api/v1/template-schedules/${id}`, {
      method: 'PUT',
      body: JSON.stringify(payload),
    }),
  deleteTemplateSchedule: (id: string) =>
    request<void>(`/api/v1/template-schedules/${id}`, { method: 'DELETE' }),

  // v1.5.0: Fleet Geocoding & Per-Device Audit Event Log
  geocodeAddress: (q: string) =>
    request<import('./types').GeocodeResult>(`/api/v1/fleet/geocode?q=${encodeURIComponent(q)}`),
  listDeviceEvents: (deviceId: string) =>
    request<AuditLog[]>(`/api/v1/devices/${deviceId}/events`),

  // v2.16: Scoped Trigger API Keys & Nextcloud Folder-to-Media Sync
  listApiKeys: () => request<import('./types').ScopedAPIKey[]>('/api/v1/api-keys'),
  createApiKey: (payload: {
    name: string;
    allowed_device_ids?: string[];
    allowed_zone_ids?: string[];
    expires_at?: string;
  }) =>
    request<{
      api_key: import('./types').ScopedAPIKey;
      plaintext_key: string;
      hmac_secret: string;
    }>('/api/v1/api-keys', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  deleteApiKey: (id: string) =>
    request<void>(`/api/v1/api-keys/${encodeURIComponent(id)}`, { method: 'DELETE' }),
  syncIntegrationMedia: (id: string) =>
    request<{ imported_count: number; skipped_count: number; imported_asset_ids?: string[] }>(
      `/api/v1/integrations/${encodeURIComponent(id)}/sync-media`,
      { method: 'POST' }
    ),

  // v2.18: Per-workspace SMTP Email Notifications
  getSmtpConfig: () =>
    request<import('./types').WorkspaceSMTPConfig>('/api/v1/notifications/smtp'),
  updateSmtpConfig: (payload: {
    host: string;
    port?: string;
    username?: string;
    password?: string;
    clear_password?: boolean;
    from_addr: string;
    to_addrs?: string;
    enabled: boolean;
  }) =>
    request<import('./types').WorkspaceSMTPConfig>('/api/v1/notifications/smtp', {
      method: 'PUT',
      body: JSON.stringify(payload),
    }),
  testSmtpConfig: (payload?: { to?: string }) =>
    request<{ status: string; to: string; host: string; port: string }>(
      '/api/v1/notifications/smtp/test',
      {
        method: 'POST',
        body: JSON.stringify(payload ?? {}),
      }
    ),

  // v2.23: Complete Addendum Closure
  listTranscodeJobs: (mediaId?: string) =>
    request<import('./types').TranscodeJob[]>(
      mediaId ? `/api/v1/transcode-jobs?media_id=${encodeURIComponent(mediaId)}` : '/api/v1/transcode-jobs'
    ),
  triggerTranscode: (mediaId: string, payload?: { target_profile?: string; sync?: boolean }) =>
    request<import('./types').TranscodeJob>(
      `/api/v1/media/${encodeURIComponent(mediaId)}/transcode`,
      {
        method: 'POST',
        body: JSON.stringify(payload ?? {}),
      }
    ),
  updateMediaApproval: (mediaId: string, status: 'approved' | 'rejected' | 'pending') =>
    request<MediaAsset>(`/api/v1/media/${encodeURIComponent(mediaId)}/approval`, {
      method: 'PATCH',
      body: JSON.stringify({ approval_status: status }),
    }),

  execDeviceShell: (
    deviceId: string,
    payload: { command: string; timeout_sec?: number; session_id?: string }
  ) =>
    request<import('./types').ShellExecResult>(
      `/api/v1/devices/${encodeURIComponent(deviceId)}/shell`,
      {
        method: 'POST',
        body: JSON.stringify(payload),
      }
    ),
  interruptDeviceShell: (deviceId: string, sessionId?: string) =>
    request<{ status: string; device_id: string; session_id?: string }>(
      `/api/v1/devices/${encodeURIComponent(deviceId)}/shell/interrupt`,
      {
        method: 'POST',
        body: JSON.stringify(sessionId ? { session_id: sessionId } : {}),
      }
    ),
  openDevicePTY: (deviceId: string, opts?: { rows?: number; cols?: number }) =>
    request<{ session_id: string }>(
      `/api/v1/devices/${encodeURIComponent(deviceId)}/shell/pty/open`,
      {
        method: 'POST',
        body: JSON.stringify(opts || { rows: 24, cols: 80 }),
      }
    ),
  sendDevicePTYInput: (deviceId: string, sessionId: string, data: string) =>
    request<{ ok: boolean }>(
      `/api/v1/devices/${encodeURIComponent(deviceId)}/shell/pty/input`,
      {
        method: 'POST',
        body: JSON.stringify({ session_id: sessionId, data }),
      }
    ),
  resizeDevicePTY: (deviceId: string, sessionId: string, rows: number, cols: number) =>
    request<{ ok: boolean }>(
      `/api/v1/devices/${encodeURIComponent(deviceId)}/shell/pty/resize`,
      {
        method: 'POST',
        body: JSON.stringify({ session_id: sessionId, rows, cols }),
      }
    ),
  pollDevicePTY: (deviceId: string, sessionId: string) =>
    request<{ session_id: string; output: string; closed: boolean }>(
      `/api/v1/devices/${encodeURIComponent(deviceId)}/shell/pty/poll?session_id=${encodeURIComponent(sessionId)}`
    ),
  closeDevicePTY: (deviceId: string, sessionId: string) =>
    request<{ closed: boolean }>(
      `/api/v1/devices/${encodeURIComponent(deviceId)}/shell/pty/close`,
      {
        method: 'POST',
        body: JSON.stringify({ session_id: sessionId }),
      }
    ),
  getDeviceLogs: (deviceId: string, opts?: { subscribe?: boolean; tail?: number }) => {
    const params = new URLSearchParams();
    if (opts?.subscribe !== undefined) params.set('subscribe', opts.subscribe ? 'true' : 'false');
    if (opts?.tail !== undefined) params.set('tail', String(opts.tail));
    const qs = params.toString();
    return request<{ device_id: string; subscribed: boolean; entries: import('./types').DeviceLogEntry[] }>(
      `/api/v1/devices/${encodeURIComponent(deviceId)}/logs${qs ? `?${qs}` : ''}`
    );
  },
  downloadSupportBundle: async (deviceId: string): Promise<Blob> => {
    const token = getStoredToken();
    const res = await fetch(`/api/v1/devices/${encodeURIComponent(deviceId)}/support-bundle`, {
      headers: token ? { Authorization: `Bearer ${token}` } : undefined,
    });
    if (!res.ok) {
      throw new Error(`HTTP ${res.status}`);
    }
    return res.blob();
  },

  generateApplianceInit: (payload: Record<string, unknown>) =>
    request<import('./types').ApplianceInitResponse>('/api/v1/appliance/init-bundle', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  listAuthWebSources: () =>
    request<import('./types').AuthWebSource[]>('/api/v1/auth-web-sources'),
  createAuthWebSource: (payload: Record<string, unknown>) =>
    request<import('./types').AuthWebSource>('/api/v1/auth-web-sources', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  updateAuthWebSource: (id: string, payload: Record<string, unknown>) =>
    request<import('./types').AuthWebSource>(
      `/api/v1/auth-web-sources/${encodeURIComponent(id)}`,
      {
        method: 'PUT',
        body: JSON.stringify(payload),
      }
    ),
  deleteAuthWebSource: (id: string) =>
    request<{ status: string }>(`/api/v1/auth-web-sources/${encodeURIComponent(id)}`, {
      method: 'DELETE',
    }),
  syncAuthWebSource: (id: string) =>
    request<MediaAsset>(`/api/v1/auth-web-sources/${encodeURIComponent(id)}/sync`, {
      method: 'POST',
      body: '{}',
    }),

  listDoohCampaigns: () =>
    request<import('./types').CampaignSoV[]>('/api/v1/dooh/campaigns'),
  createDoohCampaign: (payload: Record<string, unknown>) =>
    request<import('./types').CampaignSoV>('/api/v1/dooh/campaigns', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  updateDoohCampaign: (id: string, payload: Record<string, unknown>) =>
    request<import('./types').CampaignSoV>(
      `/api/v1/dooh/campaigns/${encodeURIComponent(id)}`,
      {
        method: 'PUT',
        body: JSON.stringify(payload),
      }
    ),
  deleteDoohCampaign: (id: string) =>
    request<{ status: string }>(`/api/v1/dooh/campaigns/${encodeURIComponent(id)}`, {
      method: 'DELETE',
    }),
  compileDoohLoop: (payload?: {
    editorial_playlist_id?: string;
    save_to_playlist_id?: string;
    total_slots?: number;
    default_duration_ms?: number;
    device_tags?: string[];
  }) =>
    request<import('./types').DOOHCompileResponse>('/api/v1/dooh/compile', {
      method: 'POST',
      body: JSON.stringify(payload ?? {}),
    }),
  getDoohReports: (opts?: {
    from_utc?: string;
    to_utc?: string;
    campaign_id?: string;
    device_tag?: string;
  }) => {
    const params = new URLSearchParams();
    if (opts?.from_utc) params.set('from_utc', opts.from_utc);
    if (opts?.to_utc) params.set('to_utc', opts.to_utc);
    if (opts?.campaign_id) params.set('campaign_id', opts.campaign_id);
    if (opts?.device_tag) params.set('device_tag', opts.device_tag);
    const qs = params.toString();
    return request<import('./types').DOOHReportResponse>(
      `/api/v1/dooh/reports${qs ? `?${qs}` : ''}`
    );
  },
  exportDoohReport: async (
    format: 'csv' | 'pdf',
    fromUtc?: string,
    toUtc?: string,
    campaignId?: string,
    deviceTag?: string
  ): Promise<Blob> => {
    const params = new URLSearchParams({ format });
    if (fromUtc) params.set('from_utc', fromUtc);
    if (toUtc) params.set('to_utc', toUtc);
    if (campaignId) params.set('campaign_id', campaignId);
    if (deviceTag) params.set('device_tag', deviceTag);
    const token = getStoredToken();
    const res = await fetch(`/api/v1/dooh/reports?${params.toString()}`, {
      headers: token ? { Authorization: `Bearer ${token}` } : undefined,
    });
    if (!res.ok) {
      throw new Error(`HTTP ${res.status}`);
    }
    return res.blob();
  },

  listDoohBackfill: () =>
    request<import('./types').DOOHBackfillSource[]>('/api/v1/dooh/backfill'),
  createDoohBackfill: (payload: Record<string, unknown>) =>
    request<import('./types').DOOHBackfillSource>('/api/v1/dooh/backfill', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  updateDoohBackfill: (id: string, payload: Record<string, unknown>) =>
    request<import('./types').DOOHBackfillSource>(
      `/api/v1/dooh/backfill/${encodeURIComponent(id)}`,
      {
        method: 'PUT',
        body: JSON.stringify(payload),
      }
    ),
  deleteDoohBackfill: (id: string) =>
    request<{ status: string }>(`/api/v1/dooh/backfill/${encodeURIComponent(id)}`, {
      method: 'DELETE',
    }),
  fetchDoohBackfill: (id: string) =>
    request<{ creative?: unknown; bid?: unknown; asset?: MediaAsset }>(
      `/api/v1/dooh/backfill/${encodeURIComponent(id)}/fetch`,
      { method: 'POST', body: '{}' }
    ),

  listAgents: () =>
    request<import('./types').AgentsOverviewResponse>('/api/v1/agents'),
  createAgent: (payload: {
    name: string;
    description?: string;
    require_signature?: boolean;
    scopes: string[];
    autonomy_mode: string;
    allowed_group_ids?: string[];
    allowed_tag_expr?: string;
    max_affected_devices?: number;
    rate_limit_rpm?: number;
    daily_mutation_quota?: number;
    expires_at?: string;
  }) =>
    request<import('./types').CreateAgentResponse>('/api/v1/agents', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  updateAgent: (
    id: string,
    payload: {
      name: string;
      description?: string;
      require_signature?: boolean;
      scopes: string[];
      autonomy_mode: string;
      allowed_group_ids?: string[];
      allowed_tag_expr?: string;
      max_affected_devices?: number;
      rate_limit_rpm?: number;
      daily_mutation_quota?: number;
      expires_at?: string;
    }
  ) =>
    request<{ agent: import('./types').AgentIdentity; signing_secret?: string }>(
      `/api/v1/agents/${encodeURIComponent(id)}`,
      {
        method: 'PUT',
        body: JSON.stringify(payload),
      }
    ),
  rotateAgentToken: (id: string) =>
    request<import('./types').CreateAgentResponse>(
      `/api/v1/agents/${encodeURIComponent(id)}/rotate`,
      { method: 'POST', body: '{}' }
    ),
  revokeAgent: (id: string) =>
    request<import('./types').AgentIdentity>(
      `/api/v1/agents/${encodeURIComponent(id)}/revoke`,
      { method: 'POST', body: '{}' }
    ),
  deleteAgent: (id: string) =>
    request<void>(`/api/v1/agents/${encodeURIComponent(id)}`, { method: 'DELETE' }),
  freezeAgents: (frozen: boolean, revokeAll = false) =>
    request<{ agents_frozen: boolean; revoked_all: boolean }>('/api/v1/agents/freeze', {
      method: 'POST',
      body: JSON.stringify({ frozen, revoke_all: revokeAll }),
    }),
  listAgentChangeSets: (limit = 50) =>
    request<import('./types').AgentChangeSet[]>(`/api/v1/agents/changesets?limit=${limit}`),
  rollbackAgentChangeSet: (id: string) =>
    request<import('./types').AgentChangeSet>(
      `/api/v1/agents/changesets/${encodeURIComponent(id)}/rollback`,
      { method: 'POST', body: '{}' }
    ),
  listAgentActionLogs: (limit = 100) =>
    request<import('./types').AgentActionLog[]>(`/api/v1/agents/logs?limit=${limit}`),
};
