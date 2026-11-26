import type {
  AuditLog,
  Device,
  DeviceGroup,
  EnrollmentTokenInfo,
  MediaAsset,
  Playlist,
  Template,
  User,
  Workspace,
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
  updateWorkspace: (payload: Partial<Workspace>) =>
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
    payload: { confirmation_code: string; name: string; group_id?: string; template_id?: string }
  ) =>
    request<Device>(`/api/v1/devices/${id}/approve`, {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  revokeDevice: (id: string) =>
    request<{ status: string }>(`/api/v1/devices/${id}/revoke`, { method: 'POST' }),
  patchDevice: (id: string, payload: { name?: string; group_id?: string; template_id?: string }) =>
    request<Device>(`/api/v1/devices/${id}`, {
      method: 'PATCH',
      body: JSON.stringify(payload),
    }),
  deleteDevice: (id: string) => request<void>(`/api/v1/devices/${id}`, { method: 'DELETE' }),

  listGroups: () => request<DeviceGroup[]>('/api/v1/groups'),
  createGroup: (payload: { name: string; description: string }) =>
    request<DeviceGroup>('/api/v1/groups', { method: 'POST', body: JSON.stringify(payload) }),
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

  listMedia: () => request<MediaAsset[]>('/api/v1/media'),
  uploadMedia: (file: File, durationMs = 10000) => {
    const fd = new FormData();
    fd.append('file', file);
    fd.append('duration_ms', String(durationMs));
    return request<MediaAsset>('/api/v1/media', { method: 'POST', body: fd });
  },
  deleteMedia: (id: string) => request<void>(`/api/v1/media/${id}`, { method: 'DELETE' }),

  listTemplates: () => request<Template[]>('/api/v1/templates'),
  createTemplate: (payload: Partial<Template>) =>
    request<Template>('/api/v1/templates', { method: 'POST', body: JSON.stringify(payload) }),
  updateTemplate: (id: string, payload: Partial<Template>) =>
    request<Template>(`/api/v1/templates/${id}`, { method: 'PUT', body: JSON.stringify(payload) }),
  deleteTemplate: (id: string) => request<void>(`/api/v1/templates/${id}`, { method: 'DELETE' }),

  listPlaylists: () => request<Playlist[]>('/api/v1/playlists'),
  createPlaylist: (payload: Partial<Playlist>) =>
    request<Playlist>('/api/v1/playlists', { method: 'POST', body: JSON.stringify(payload) }),
  updatePlaylist: (id: string, payload: Partial<Playlist>) =>
    request<Playlist>(`/api/v1/playlists/${id}`, { method: 'PUT', body: JSON.stringify(payload) }),
  deletePlaylist: (id: string) => request<void>(`/api/v1/playlists/${id}`, { method: 'DELETE' }),

  publish: (payload: { template_id: string; device_ids: string[]; group_ids?: string[] }) =>
    request<{ template_id: string; published: string[] }>('/api/v1/publish', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  listAuditLogs: () => request<AuditLog[]>('/api/v1/audit-logs'),
};
