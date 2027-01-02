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
  return `/api/v1/media/${encodeURIComponent(id)}/content`;
}

export function getMediaThumbnailUrl(id: string): string {
  return `/api/v1/media/${encodeURIComponent(id)}/thumbnail`;
}

let browserReadRefresh: Promise<void> | null = null;

export function refreshBrowserReadSession(): Promise<void> {
  if (!browserReadRefresh) {
    browserReadRefresh = request<void>('/api/v1/auth/browser-read', { method: 'POST' }).finally(() => {
      browserReadRefresh = null;
    });
  }
  return browserReadRefresh;
}

export async function clearBrowserReadSession(): Promise<void> {
  await browserReadRefresh?.catch(() => {});
  await fetch('/api/v1/auth/browser-read', { method: 'DELETE' });
}

async function browserBundleUrl(kind: 'plugin' | 'html5', id: string, entrypoint: string): Promise<string> {
  const grant = await request<{ asset_base: string }>(
    `/api/v1/auth/browser-bundles/${kind}/${encodeURIComponent(id)}`,
    { method: 'POST' }
  );
  const asset = entrypoint.replace(/^\/+/, '').split('/').map(encodeURIComponent).join('/');
  return grant.asset_base + asset;
}

const matchdayRoot = '/api/v1/plugins/matchday/games';

export const matchdayApi = {
  list: () => request<{ id: string; event: string; sport: string }[]>(matchdayRoot),
  create: () => request<{ id: string }>(matchdayRoot, { method: 'POST' }),
  read: (id: string) => request<import('./matchday/panel').Frame>(`${matchdayRoot}/${encodeURIComponent(id)}`),
  command: (id: string, revision: number, command: Record<string, unknown>) =>
    request<import('./matchday/panel').Frame>(`${matchdayRoot}/${encodeURIComponent(id)}/commands`, {
      method:'POST', body:JSON.stringify({revision,command}),
    }),
  graphics: (id: string, revision: number, theme: unknown, uploads: unknown) =>
    request<import('./matchday/panel').Frame>(`${matchdayRoot}/${encodeURIComponent(id)}/graphics`, {
      method:'PUT',body:JSON.stringify({revision,theme,uploads}),
    }),
  logo: async (id: string,logo: string) => {
    const headers=new Headers();
    const token=getStoredToken();
    if(token)headers.set('Authorization',`Bearer ${token}`);
    const url=`${matchdayRoot}/${encodeURIComponent(id)}/logos/${encodeURIComponent(logo)}`;
    const res=await fetch(url,{headers,cache:'no-store',redirect:'error'});
    if(!res.ok||res.headers.get('Content-Type')!=='image/png')throw new Error('Logo non disponibile');
    const blob=await res.blob();
    if(blob.size>250000)throw new Error('Logo non disponibile');
    return blob;
  },
  assignment: (id: string, device: string, enable: boolean) =>
    request<void>(`${matchdayRoot}/${encodeURIComponent(id)}/devices/${encodeURIComponent(device)}`, { method: enable ? 'PUT' : 'DELETE' }),
};
export function getHTML5BundleUrl(id: string): Promise<string> {
  return browserBundleUrl('html5', id, 'index.html');
}

const mailStart = Date.now();
async function request<T>(path: string, init: RequestInit = {}): Promise<T> {
  const token = getStoredToken();
  const headers = new Headers(init.headers);
  if (token) {
    headers.set('Authorization', `Bearer ${token}`);
  }
  if (!(init.body instanceof FormData) && !headers.has('Content-Type') && init.body) {
    headers.set('Content-Type', 'application/json');
  }

  const mail = path === '/api/v1/auth/password-reset/request' || path === '/api/v1/auth/register/request';
  const data = mail ? JSON.parse(String(init.body)) : null;
  if (mail) {
    data.homepage = document.querySelector<HTMLInputElement>('[data-mail-trap]')?.value || '';
    data.elapsed_ms = Date.now() - mailStart;
    init = {...init, body: JSON.stringify(data)};
  }
  let res = await fetch(path, { ...init, headers });
  if (mail && res.status === 428) {
    const answer = window.prompt((await res.json()).challenge)?.trim();
    if (!answer) throw new Error('HTTP 428');
    res = await fetch(path, {...init, headers, body: JSON.stringify({...data, answer})});
  }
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

type AppConnection = import('./components/AppConnections').AppConnection;
export const api = {
  importAppData: (input:{name:string;kind:string;text:string;dry_run:boolean;confirm:boolean}) =>
    request<{id?:string;count:number;rows?:{title:string;body:string;date:string}[];media?:{url:string;mime:string;seconds:number;title:string}[]}>('/api/v1/app-import',{method:'POST',body:JSON.stringify(input)}),
  listAppConnections: () => request<AppConnection[]>('/api/v1/app-connections'),
  createAppConnection: (input: {kind:string;name:string;token:string;resource:string}) =>
    request<AppConnection>('/api/v1/app-connections',{method:'POST',body:JSON.stringify(input)}),
  syncAppConnection: (id:string) => request<{count:number}>(`/api/v1/app-connections/${encodeURIComponent(id)}/sync`,{method:'POST'}),
  deleteAppConnection: (id:string) => request<{deleted:boolean;id:string}>(`/api/v1/app-connections/${encodeURIComponent(id)}`,{method:'DELETE'}),
  refreshBrowserReadSession,
  clearBrowserReadSession,
  authStatus: () => request<import('./types').AuthStatusResponse>('/api/v1/auth/status'),
  setup: (payload: { email: string; name: string; password: string; workspace_name: string }) =>
    request<{ token: string; user: User }>('/api/v1/auth/setup', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  login: (payload: { email: string; password: string }) =>
    request<import('./types').LoginResponse>('/api/v1/auth/login', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  // v2.50: Secure Password Reset & Per-Tenant Auth Policy / Self-Registration
  requestPasswordReset: (payload: { email: string; locale?: string }) =>
    request<{ ok: boolean }>('/api/v1/auth/password-reset/request', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  confirmPasswordReset: (payload: { token: string; new_password: string }) =>
    request<import('./types').LoginResponse>('/api/v1/auth/password-reset/confirm', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  requestUserRegistration: (payload: { email: string; name?: string; locale?: string }) =>
    request<{ ok: boolean; status?: string }>('/api/v1/auth/register/request', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  confirmUserRegistration: (payload: { token: string; password: string }) =>
    request<{ token?: string; user?: User; pending_approval?: boolean; email?: string; message?: string }>('/api/v1/auth/register/confirm', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  getWorkspaceAuthPolicy: () =>
    request<import('./types').WorkspaceAuthPolicy>('/api/v1/workspace/auth-policy'),
  updateWorkspaceAuthPolicy: (payload: {
    allow_password_reset?: boolean;
    allow_user_registration?: boolean;
    registration_default_role?: 'viewer' | 'editor';
    require_user_approval?: boolean;
    registration_notify_mode?: 'none' | 'admins' | 'custom' | 'admins_and_custom';
    registration_notify_emails?: string;
  }) =>
    request<import('./types').WorkspaceAuthPolicy>('/api/v1/workspace/auth-policy', {
      method: 'PUT',
      body: JSON.stringify(payload),
    }),
  approveUser: (userId: string) =>
    request<{ user: User; approved: boolean }>(`/api/v1/users/${encodeURIComponent(userId)}/approve`, {
      method: 'POST',
    }),
  rejectUser: (userId: string) =>
    request<{ user: User; rejected: boolean }>(`/api/v1/users/${encodeURIComponent(userId)}/reject`, {
      method: 'POST',
    }),
  adminSendUserPasswordReset: (userId: string) =>
    request<{ sent: boolean; email: string }>(
      `/api/v1/users/${encodeURIComponent(userId)}/password-reset`,
      { method: 'POST' }
    ),

  // v2.49: Passkeys (WebAuthn) & Email OTP (SMTP) & Recovery Codes
  beginPasskeyLogin: (payload: { email?: string } = {}) =>
    request<{ challenge_id: string; publicKey: Record<string, unknown> }>(
      '/api/v1/auth/passkeys/login/begin',
      { method: 'POST', body: JSON.stringify(payload) }
    ),
  finishPasskeyLogin: (payload: {
    challenge_id: string;
    credential: import('./utils/webauthn').WebAuthnAssertionJSON;
  }) =>
    request<{ token: string; user: User }>('/api/v1/auth/passkeys/login/finish', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  beginMfaPasskey: (payload: { mfa_token: string }) =>
    request<{ challenge_id: string; publicKey: Record<string, unknown> }>(
      '/api/v1/auth/mfa/passkey/begin',
      { method: 'POST', body: JSON.stringify(payload) }
    ),
  finishMfaPasskey: (payload: {
    mfa_token: string;
    challenge_id: string;
    credential: import('./utils/webauthn').WebAuthnAssertionJSON;
  }) =>
    request<{ token: string; user: User }>('/api/v1/auth/mfa/passkey/finish', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  sendMfaEmailOtp: (payload: { mfa_token: string }) =>
    request<{ sent: boolean; masked_email: string; expires_in_sec: number; cooldown_sec: number }>(
      '/api/v1/auth/mfa/email-otp/send',
      { method: 'POST', body: JSON.stringify(payload) }
    ),
  verifyMfaEmailOtp: (payload: { mfa_token: string; code: string }) =>
    request<{ token: string; user: User }>('/api/v1/auth/mfa/email-otp/verify', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  verifyMfaRecoveryCode: (payload: { mfa_token: string; recovery_code: string }) =>
    request<{ token: string; user: User; remaining_recovery_codes: number }>(
      '/api/v1/auth/mfa/recovery/verify',
      { method: 'POST', body: JSON.stringify(payload) }
    ),
  getAuthSecurity: () =>
    request<import('./types').AuthSecurityStatus>('/api/v1/auth/security'),
  beginPasskeyRegister: (payload: { name?: string } = {}) =>
    request<{ challenge_id: string; publicKey: Record<string, unknown> }>(
      '/api/v1/auth/passkeys/register/begin',
      { method: 'POST', body: JSON.stringify(payload) }
    ),
  finishPasskeyRegister: (payload: {
    challenge_id: string;
    name?: string;
    transports?: string[];
    credential: import('./utils/webauthn').WebAuthnRegistrationJSON;
  }) =>
    request<{ passkey: import('./types').PasskeyCredentialInfo; recovery_codes?: string[] }>(
      '/api/v1/auth/passkeys/register/finish',
      { method: 'POST', body: JSON.stringify(payload) }
    ),
  renamePasskey: (id: string, name: string) =>
    request<import('./types').PasskeyCredentialInfo>(
      `/api/v1/auth/passkeys/${encodeURIComponent(id)}`,
      { method: 'PATCH', body: JSON.stringify({ name }) }
    ),
  deletePasskey: (id: string) =>
    request<void>(`/api/v1/auth/passkeys/${encodeURIComponent(id)}`, {
      method: 'DELETE',
    }),
  updateMfaSettings: (payload: {
    passkey_mfa_enabled?: boolean;
    email_otp_enabled?: boolean;
    current_password?: string;
  }) =>
    request<{ email_otp_enabled: boolean; passkey_mfa_enabled: boolean }>(
      '/api/v1/auth/mfa/settings',
      { method: 'PATCH', body: JSON.stringify(payload) }
    ),
  beginEnableEmailOtp: (payload: { current_password: string }) =>
    request<{ sent: boolean; email: string; masked_email: string; expires_in_sec: number; cooldown_sec: number }>(
      '/api/v1/auth/mfa/email-otp/enable/begin',
      { method: 'POST', body: JSON.stringify(payload) }
    ),
  confirmEnableEmailOtp: (payload: { code: string }) =>
    request<{ email_otp_enabled: boolean; recovery_codes?: string[] }>(
      '/api/v1/auth/mfa/email-otp/enable/confirm',
      { method: 'POST', body: JSON.stringify(payload) }
    ),
  regenerateRecoveryCodes: (payload: { current_password: string }) =>
    request<{ recovery_codes: string[] }>('/api/v1/auth/mfa/recovery/regenerate', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  adminResetUserMfa: (userId: string) =>
    request<{ reset: boolean; user_id: string }>(
      `/api/v1/users/${encodeURIComponent(userId)}/mfa/reset`,
      { method: 'POST' }
    ),

  widgetThemes: () => request<import('./studio/WidgetThemes').Settings>('/api/v1/workspace/widget-themes'),
  saveWidgetThemes: (v:import('./studio/WidgetThemes').Settings) => request<import('./studio/WidgetThemes').Settings>('/api/v1/workspace/widget-themes',{method:'PUT',body:JSON.stringify(v)}),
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
    payload: {
      confirmation_code?: string;
      confirmed_sas?: string;
      name: string;
      group_id?: string;
      template_id?: string;
      device_mode?: import('./types').DeviceMode;
    }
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
      device_mode?: import('./types').DeviceMode;
      billing_profile?: import('./types').BillingProfile;
      audio_profile_id?: string;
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
      audio_profile_id?: string;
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
  createWebhook: (payload: { name: string; url: string; events: string[]; secret?: string }) =>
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
  sendDeviceCommand: (
    id: string,
    action: string,
    params?: { volume_percent?: number; muted?: boolean; jingle_id?: string }
  ) =>
    request<{
      device_id: string;
      action: string;
      dispatched_ws?: boolean;
      status?: string;
      reason?: string;
      volume_percent?: number;
      muted?: boolean;
      jingle_id?: string;
      ota_available?: boolean;
      latest_version?: string;
      current_version?: string;
      message?: string;
    }>(`/api/v1/devices/${id}/command`, {
      method: 'POST',
      body: JSON.stringify({ action, ...(params || {}) }),
    }),
  checkDeviceCompatibility: (payload: {
    template_id: string;
    device_ids?: string[];
    group_id?: string;
    audio_profile_id?: string;
  }) =>
    request<{
      compatible: boolean;
      checked_devices: number;
      warnings: import('./types').CompatibilityWarning[];
    }>('/api/v1/devices/compatibility-check', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  listProofOfPlay: (deviceId = '') =>
    request<ProofOfPlayRecord[]>(
      `/api/v1/analytics/proof-of-play${deviceId ? `?device_id=${encodeURIComponent(deviceId)}` : ''}`
    ),
  listProofOfPlayFiltered: (params: {
    device_id?: string;
    media_id?: string;
    zone_prefix?: string;
    from?: string;
    to?: string;
  }) => {
    const qs = new URLSearchParams();
    if (params.device_id) qs.set('device_id', params.device_id);
    if (params.media_id) qs.set('media_id', params.media_id);
    if (params.zone_prefix) qs.set('zone_prefix', params.zone_prefix);
    if (params.from) qs.set('from', params.from);
    if (params.to) qs.set('to', params.to);
    const tail = qs.toString();
    return request<ProofOfPlayRecord[]>(
      `/api/v1/analytics/proof-of-play${tail ? `?${tail}` : ''}`
    );
  },
  exportProofOfPlay: async (
    format: 'csv' | 'json' | 'pdf',
    params: { device_id?: string; media_id?: string; zone_prefix?: string; from?: string; to?: string } = {}
  ): Promise<Blob> => {
    const qs = new URLSearchParams();
    qs.set('format', format);
    if (params.device_id) qs.set('device_id', params.device_id);
    if (params.media_id) qs.set('media_id', params.media_id);
    if (params.zone_prefix) qs.set('zone_prefix', params.zone_prefix);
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
  uploadOTARelease: (file: File, meta: { channel: string; version: string; os_type: string; arch: string; min_core_version?: string; urgent?: boolean; release_notes?: string }) => {
    const fd = new FormData();
    fd.append('file', file);
    fd.append('channel', meta.channel);
    fd.append('version', meta.version);
    fd.append('os_type', meta.os_type);
    fd.append('arch', meta.arch);
    if (meta.min_core_version) fd.append('min_core_version', meta.min_core_version);
    if (meta.urgent) fd.append('urgent', 'true');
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

  // Phase 4: Capabilities, Branding, Edge AI, Data-Bound & Videowall
  getCapabilities: () => request<import('./types').Capabilities>('/api/v1/capabilities'),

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
  getPluginAssetUrl: (pluginId: string, assetPath: string) =>
    browserBundleUrl('plugin', pluginId, assetPath),
  verifyPluginRegistry: (envelope: Record<string, unknown>, trusted_public_key_b64 = '') =>
    request<{ version: number; generated_at_utc: string; plugins: CatalogPlugin[] }>(
      '/api/v1/plugins/registry/verify',
      {
        method: 'POST',
        body: JSON.stringify({ envelope, trusted_public_key_b64 }),
      }
    ),
  installRegistryPlugin: (body: {
    plugin_id?: string;
    signed_registry?: Record<string, unknown>;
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

  listAgents: () =>
    request<import('./types').AgentsOverviewResponse>('/api/v1/agents'),
  createAgent: (payload: {
    name: string;
    description?: string;
    require_signature?: boolean;
    scopes: string[];
    autonomy_mode: string;
    publish_mode?: string;
    allowed_group_ids?: string[];
    allowed_tag_expr?: string;
    allowed_device_tags?: string[];
    allowed_plugins?: string[];
    allowed_template_ids?: string[];
    max_affected_devices?: number;
    rate_limit_rpm?: number;
    max_mutations_per_hour?: number;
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
      publish_mode?: string;
      allowed_group_ids?: string[];
      allowed_tag_expr?: string;
      allowed_device_tags?: string[];
      allowed_plugins?: string[];
      allowed_template_ids?: string[];
      max_affected_devices?: number;
      rate_limit_rpm?: number;
      max_mutations_per_hour?: number;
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
  revokeAndRollbackAgent: (id: string) =>
    request<{
      agent: import('./types').AgentIdentity;
      revoked_oauth_tokens: number;
      deleted_pending_drafts: number;
      rolled_back_changesets: number;
      restored_manifest_sequence_number: number;
      crypto_profile: string;
    }>(`/api/v1/agents/${encodeURIComponent(id)}/revoke-and-rollback`, {
      method: 'POST',
      body: '{}',
    }),
  unquarantineAgent: (id: string) =>
    request<import('./types').AgentIdentity>(
      `/api/v1/agents/${encodeURIComponent(id)}/unquarantine`,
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

  // In-Store Radio & Audio Layer (v2.29)
  listAudioProfiles: () =>
    request<import('./types').AudioProfile[]>('/api/v1/audio-profiles'),
  createAudioProfile: (payload: {
    name: string;
    description?: string;
    enabled?: boolean;
    config: import('./types').AudioLayerConfig;
  }) =>
    request<import('./types').AudioProfile>('/api/v1/audio-profiles', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  updateAudioProfile: (
    id: string,
    payload: {
      name?: string;
      description?: string;
      enabled?: boolean;
      config: import('./types').AudioLayerConfig;
    }
  ) =>
    request<import('./types').AudioProfile>(`/api/v1/audio-profiles/${encodeURIComponent(id)}`, {
      method: 'PUT',
      body: JSON.stringify(payload),
    }),
  deleteAudioProfile: (id: string) =>
    request<{ deleted: boolean; id: string }>(`/api/v1/audio-profiles/${encodeURIComponent(id)}`, {
      method: 'DELETE',
    }),
  listAudioSources: () =>
    request<import('./types').AudioSourcesResponse>('/api/v1/audio-sources'),

  // Post-Quantum Hybrid Cryptography (v2.30)
  getPQCStatus: () => request<import('./types').PQCStatusResponse>('/api/v1/system/pqc-status'),
  rotateWorkspaceKeys: () =>
    request<{
      server_key_id: string;
      server_pub_ed25519: string;
      server_pub_mldsa65: string;
    }>('/api/v1/workspace/rotate-keys', { method: 'POST', body: '{}' }),

  // Smart Queue Management (v2.32)
  listQueueLocations: () =>
    request<import('./types').QueueLocation[]>('/api/v1/queue/locations'),
  createQueueLocation: (payload: Partial<import('./types').QueueLocation> & { name: string; seed_defaults?: boolean }) =>
    request<import('./types').QueueLocationDetail>('/api/v1/queue/locations', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  getQueueLocation: (id: string) =>
    request<import('./types').QueueLocationDetail>(`/api/v1/queue/locations/${encodeURIComponent(id)}`),
  updateQueueLocation: (id: string, payload: Partial<import('./types').QueueLocation>) =>
    request<import('./types').QueueLocationDetail>(`/api/v1/queue/locations/${encodeURIComponent(id)}`, {
      method: 'PUT',
      body: JSON.stringify(payload),
    }),
  deleteQueueLocation: (id: string) =>
    request<{ status: string }>(`/api/v1/queue/locations/${encodeURIComponent(id)}`, { method: 'DELETE' }),
  rotateQueueStaticToken: (id: string) =>
    request<import('./types').QueueLocation>(`/api/v1/queue/locations/${encodeURIComponent(id)}/rotate-static-token`, {
      method: 'POST',
    }),
  createQueueService: (locationId: string, payload: Partial<import('./types').QueueService>) =>
    request<import('./types').QueueService>(`/api/v1/queue/locations/${encodeURIComponent(locationId)}/services`, {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  updateQueueService: (id: string, payload: Partial<import('./types').QueueService>) =>
    request<import('./types').QueueService>(`/api/v1/queue/services/${encodeURIComponent(id)}`, {
      method: 'PUT',
      body: JSON.stringify(payload),
    }),
  deleteQueueService: (id: string) =>
    request<{ status: string }>(`/api/v1/queue/services/${encodeURIComponent(id)}`, { method: 'DELETE' }),
  createQueueCounter: (locationId: string, payload: Partial<import('./types').QueueCounter>) =>
    request<import('./types').QueueCounter>(`/api/v1/queue/locations/${encodeURIComponent(locationId)}/counters`, {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  updateQueueCounter: (id: string, payload: Partial<import('./types').QueueCounter>) =>
    request<import('./types').QueueCounter>(`/api/v1/queue/counters/${encodeURIComponent(id)}`, {
      method: 'PUT',
      body: JSON.stringify(payload),
    }),
  deleteQueueCounter: (id: string) =>
    request<{ status: string }>(`/api/v1/queue/counters/${encodeURIComponent(id)}`, { method: 'DELETE' }),
  issueQueueTicket: (
    locationId: string,
    payload: { service_id: string; customer_name?: string; customer_note?: string; locale?: string; priority?: number }
  ) =>
    request<import('./types').QueueTicketStatus>(`/api/v1/queue/locations/${encodeURIComponent(locationId)}/tickets`, {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  callNextQueueTicket: (counterId: string, serviceId?: string) =>
    request<import('./types').QueueTicket>(`/api/v1/queue/counters/${encodeURIComponent(counterId)}/call-next`, {
      method: 'POST',
      body: JSON.stringify(serviceId ? { service_id: serviceId } : {}),
    }),
  callQueueTicket: (ticketId: string, counterId: string) =>
    request<import('./types').QueueTicket>(`/api/v1/queue/tickets/${encodeURIComponent(ticketId)}/call`, {
      method: 'POST',
      body: JSON.stringify({ counter_id: counterId }),
    }),
  recallQueueTicket: (ticketId: string) =>
    request<import('./types').QueueTicket>(`/api/v1/queue/tickets/${encodeURIComponent(ticketId)}/recall`, {
      method: 'POST',
      body: '{}',
    }),
  serveQueueTicket: (ticketId: string) =>
    request<import('./types').QueueTicket>(`/api/v1/queue/tickets/${encodeURIComponent(ticketId)}/serve`, {
      method: 'POST',
      body: '{}',
    }),
  completeQueueTicket: (ticketId: string) =>
    request<import('./types').QueueTicket>(`/api/v1/queue/tickets/${encodeURIComponent(ticketId)}/complete`, {
      method: 'POST',
      body: '{}',
    }),
  noShowQueueTicket: (ticketId: string) =>
    request<import('./types').QueueTicket>(`/api/v1/queue/tickets/${encodeURIComponent(ticketId)}/no-show`, {
      method: 'POST',
      body: '{}',
    }),
  cancelQueueTicket: (ticketId: string) =>
    request<import('./types').QueueTicket>(`/api/v1/queue/tickets/${encodeURIComponent(ticketId)}/cancel`, {
      method: 'POST',
      body: '{}',
    }),
  transferQueueTicket: (ticketId: string, targetServiceId: string, priorityBoost = 0) =>
    request<import('./types').QueueTicket>(`/api/v1/queue/tickets/${encodeURIComponent(ticketId)}/transfer`, {
      method: 'POST',
      body: JSON.stringify({ target_service_id: targetServiceId, priority_boost: priorityBoost }),
    }),
  resetQueueLocation: (locationId: string) =>
    request<{ status: string }>(`/api/v1/queue/locations/${encodeURIComponent(locationId)}/reset`, {
      method: 'POST',
      body: '{}',
    }),
  getQueueAnalytics: (locationId: string, opts?: { from?: string; to?: string }) => {
    const params = new URLSearchParams();
    if (opts?.from) params.set('from', opts.from);
    if (opts?.to) params.set('to', opts.to);
    const qs = params.toString();
    return request<import('./types').QueueAnalytics>(
      `/api/v1/queue/locations/${encodeURIComponent(locationId)}/analytics${qs ? `?${qs}` : ''}`
    );
  },
  downloadQueueCsv: async (locationId: string, opts?: { from?: string; to?: string }): Promise<Blob> => {
    const token = getStoredToken();
    const params = new URLSearchParams();
    if (opts?.from) params.set('from', opts.from);
    if (opts?.to) params.set('to', opts.to);
    const qs = params.toString();
    const res = await fetch(
      `/api/v1/queue/locations/${encodeURIComponent(locationId)}/export.csv${qs ? `?${qs}` : ''}`,
      { headers: token ? { Authorization: `Bearer ${token}` } : undefined }
    );
    if (!res.ok) throw new Error(`HTTP ${res.status}`);
    return res.blob();
  },
  createQueueQuickPlaylist: (locationId: string, payload?: { layout?: 'fullscreen' | 'compact'; locale?: string }) =>
    request<import('./types').Playlist>(`/api/v1/queue/locations/${encodeURIComponent(locationId)}/quick-playlist`, {
      method: 'POST',
      body: JSON.stringify(payload || {}),
    }),

  // Smart Digital Menu, Featured Monitor Board & Table Ordering (v2.33)
  listMenuVenues: () => request<import('./types').MenuVenue[]>('/api/v1/menu/venues'),
  createMenuVenue: (payload: Partial<import('./types').MenuVenue> & { name: string; seed_defaults?: boolean }) =>
    request<import('./types').MenuVenueDetail>('/api/v1/menu/venues', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  getMenuVenue: (id: string) =>
    request<import('./types').MenuVenueDetail>(`/api/v1/menu/venues/${encodeURIComponent(id)}`),
  updateMenuVenue: (id: string, payload: Partial<import('./types').MenuVenue>) =>
    request<import('./types').MenuVenue>(`/api/v1/menu/venues/${encodeURIComponent(id)}`, {
      method: 'PUT',
      body: JSON.stringify(payload),
    }),
  deleteMenuVenue: (id: string) =>
    request<{ deleted: string }>(`/api/v1/menu/venues/${encodeURIComponent(id)}`, {
      method: 'DELETE',
    }),
  rotateMenuStaticToken: (id: string) =>
    request<import('./types').MenuVenue>(`/api/v1/menu/venues/${encodeURIComponent(id)}/rotate-static-token`, {
      method: 'POST',
    }),
  createMenuCategory: (venueId: string, payload: Partial<import('./types').MenuCategory> & { name: string }) =>
    request<import('./types').MenuCategory>(`/api/v1/menu/venues/${encodeURIComponent(venueId)}/categories`, {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  updateMenuCategory: (id: string, payload: Partial<import('./types').MenuCategory>) =>
    request<import('./types').MenuCategory>(`/api/v1/menu/categories/${encodeURIComponent(id)}`, {
      method: 'PUT',
      body: JSON.stringify(payload),
    }),
  deleteMenuCategory: (id: string) =>
    request<{ deleted: string }>(`/api/v1/menu/categories/${encodeURIComponent(id)}`, {
      method: 'DELETE',
    }),
  createMenuItem: (venueId: string, payload: Partial<import('./types').MenuItem> & { category_id: string; name: string }) =>
    request<import('./types').MenuItem>(`/api/v1/menu/venues/${encodeURIComponent(venueId)}/items`, {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  updateMenuItem: (id: string, payload: Partial<import('./types').MenuItem>) =>
    request<import('./types').MenuItem>(`/api/v1/menu/items/${encodeURIComponent(id)}`, {
      method: 'PUT',
      body: JSON.stringify(payload),
    }),
  deleteMenuItem: (id: string) =>
    request<{ deleted: string }>(`/api/v1/menu/items/${encodeURIComponent(id)}`, {
      method: 'DELETE',
    }),
  createMenuTable: (venueId: string, payload: Partial<import('./types').MenuTable> & { code: string }) =>
    request<import('./types').MenuTable>(`/api/v1/menu/venues/${encodeURIComponent(venueId)}/tables`, {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  updateMenuTable: (id: string, payload: Partial<import('./types').MenuTable>) =>
    request<import('./types').MenuTable>(`/api/v1/menu/tables/${encodeURIComponent(id)}`, {
      method: 'PUT',
      body: JSON.stringify(payload),
    }),
  deleteMenuTable: (id: string) =>
    request<{ deleted: string }>(`/api/v1/menu/tables/${encodeURIComponent(id)}`, {
      method: 'DELETE',
    }),
  createMenuPromotion: (venueId: string, payload: Partial<import('./types').MenuPromotion> & { name: string }) =>
    request<import('./types').MenuPromotion>(`/api/v1/menu/venues/${encodeURIComponent(venueId)}/promotions`, {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  updateMenuPromotion: (id: string, payload: Partial<import('./types').MenuPromotion>) =>
    request<import('./types').MenuPromotion>(`/api/v1/menu/promotions/${encodeURIComponent(id)}`, {
      method: 'PUT',
      body: JSON.stringify(payload),
    }),
  deleteMenuPromotion: (id: string) =>
    request<{ deleted: string }>(`/api/v1/menu/promotions/${encodeURIComponent(id)}`, {
      method: 'DELETE',
    }),
  createMenuOrder: (
    venueId: string,
    payload: {
      table_code?: string;
      customer_name?: string;
      customer_notes?: string;
      promo_code?: string;
      locale?: string;
      items: Array<{ item_id: string; quantity: number; notes?: string }>;
    }
  ) =>
    request<import('./types').MenuOrder>(`/api/v1/menu/venues/${encodeURIComponent(venueId)}/orders`, {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  updateMenuOrderStatus: (orderId: string, status: import('./types').MenuOrderStatus) =>
    request<import('./types').MenuOrder>(`/api/v1/menu/orders/${encodeURIComponent(orderId)}/status`, {
      method: 'POST',
      body: JSON.stringify({ status }),
    }),
  applyMenuOrderDiscount: (orderId: string, discountCents: number, label = '') =>
    request<import('./types').MenuOrder>(`/api/v1/menu/orders/${encodeURIComponent(orderId)}/discount`, {
      method: 'POST',
      body: JSON.stringify({ discount_cents: discountCents, label }),
    }),
  updateMenuOrderItemDelivery: (
    orderItemId: string,
    payload: { delta?: number; delivered_qty?: number; deliver_all?: boolean }
  ) =>
    request<import('./types').MenuOrder>(`/api/v1/menu/order-items/${encodeURIComponent(orderItemId)}/deliver`, {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  getMenuAnalytics: (venueId: string, opts?: { date_from?: string; date_to?: string }) => {
    const params = new URLSearchParams();
    if (opts?.date_from) params.set('date_from', opts.date_from);
    if (opts?.date_to) params.set('date_to', opts.date_to);
    const qs = params.toString();
    return request<import('./types').MenuAnalytics>(
      `/api/v1/menu/venues/${encodeURIComponent(venueId)}/analytics${qs ? `?${qs}` : ''}`
    );
  },
  downloadMenuCsv: async (venueId: string, opts?: { date_from?: string; date_to?: string }): Promise<Blob> => {
    const token = getStoredToken();
    const params = new URLSearchParams();
    if (opts?.date_from) params.set('date_from', opts.date_from);
    if (opts?.date_to) params.set('date_to', opts.date_to);
    const qs = params.toString();
    const res = await fetch(
      `/api/v1/menu/venues/${encodeURIComponent(venueId)}/export.csv${qs ? `?${qs}` : ''}`,
      { headers: token ? { Authorization: `Bearer ${token}` } : undefined }
    );
    if (!res.ok) throw new Error(`HTTP ${res.status}`);
    return res.blob();
  },
  createMenuQuickPlaylist: (
    venueId: string,
    payload?: { mode?: import('./types').MenuBoardMode; layout?: 'fullscreen' | 'compact'; locale?: string }
  ) =>
    request<import('./types').Playlist>(`/api/v1/menu/venues/${encodeURIComponent(venueId)}/quick-playlist`, {
      method: 'POST',
      body: JSON.stringify(payload || {}),
    }),
  getMenuQrSvgUrl: (
    slug: string,
    opts?: { table?: string; locale?: string; download?: boolean }
  ): string => {
    const params = new URLSearchParams();
    if (opts?.table) params.set('table', opts.table);
    if (opts?.locale) params.set('locale', opts.locale);
    if (opts?.download) params.set('download', '1');
    const qs = params.toString();
    return `/api/v1/public/menu/${encodeURIComponent(slug)}/qr.svg${qs ? `?${qs}` : ''}`;
  },

  // Dynamic QR Hub (v2.34)
  listQRCampaigns: () =>
    request<import('./types').QRCampaign[]>('/api/v1/qr/campaigns'),
  createQRCampaign: (payload: Partial<import('./types').QRCampaign>) =>
    request<import('./types').QRCampaign>('/api/v1/qr/campaigns', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  updateQRCampaign: (id: string, payload: Partial<import('./types').QRCampaign>) =>
    request<import('./types').QRCampaign>(`/api/v1/qr/campaigns/${encodeURIComponent(id)}`, {
      method: 'PUT',
      body: JSON.stringify(payload),
    }),
  deleteQRCampaign: (id: string) =>
    request<{ deleted: boolean }>(`/api/v1/qr/campaigns/${encodeURIComponent(id)}`, {
      method: 'DELETE',
    }),
  rotateQRCampaignCode: (id: string) =>
    request<import('./types').QRCampaign>(`/api/v1/qr/campaigns/${encodeURIComponent(id)}/rotate-code`, {
      method: 'POST',
    }),
  getQRAnalytics: (id: string, opts?: { date_from?: string; date_to?: string }) => {
    const params = new URLSearchParams();
    if (opts?.date_from) params.set('date_from', opts.date_from);
    if (opts?.date_to) params.set('date_to', opts.date_to);
    const qs = params.toString();
    return request<import('./types').QRAnalytics>(
      `/api/v1/qr/campaigns/${encodeURIComponent(id)}/analytics${qs ? `?${qs}` : ''}`
    );
  },
  listQRSubmissions: (id: string, limit = 100) =>
    request<import('./types').QRFormSubmission[]>(
      `/api/v1/qr/campaigns/${encodeURIComponent(id)}/submissions?limit=${limit}`
    ),
  downloadQRSubmissionsCsv: async (id: string): Promise<Blob> => {
    const token = getStoredToken();
    const res = await fetch(
      `/api/v1/qr/campaigns/${encodeURIComponent(id)}/submissions.csv`,
      { headers: token ? { Authorization: `Bearer ${token}` } : undefined }
    );
    if (!res.ok) throw new Error(`HTTP ${res.status}`);
    return res.blob();
  },
  createQRQuickPlaylist: (id: string, payload?: { locale?: string }) =>
    request<import('./types').Playlist>(`/api/v1/qr/campaigns/${encodeURIComponent(id)}/quick-playlist`, {
      method: 'POST',
      body: JSON.stringify(payload || {}),
    }),
  getQRSvgUrl: (shortCode: string, opts?: { kind?: 'wifi'; download?: boolean }): string => {
    const params = new URLSearchParams();
    if (opts?.kind) params.set('kind', opts.kind);
    if (opts?.download) params.set('download', '1');
    const qs = params.toString();
    return `/api/v1/public/qr/${encodeURIComponent(shortCode)}/qr.svg${qs ? `?${qs}` : ''}`;
  },

  // Weather Pro (v2.35)
  listWeatherConfigs: () =>
    request<import('./types').WeatherConfig[]>('/api/v1/weather/configs'),
  createWeatherConfig: (payload: Partial<import('./types').WeatherConfig>) =>
    request<import('./types').WeatherConfig>('/api/v1/weather/configs', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  updateWeatherConfig: (id: string, payload: Partial<import('./types').WeatherConfig>) =>
    request<import('./types').WeatherConfig>(`/api/v1/weather/configs/${encodeURIComponent(id)}`, {
      method: 'PUT',
      body: JSON.stringify(payload),
    }),
  deleteWeatherConfig: (id: string) =>
    request<{ deleted: boolean }>(`/api/v1/weather/configs/${encodeURIComponent(id)}`, {
      method: 'DELETE',
    }),
  refreshWeatherConfig: (id: string) =>
    request<import('./types').WeatherConfig>(`/api/v1/weather/configs/${encodeURIComponent(id)}/refresh`, {
      method: 'POST',
    }),
  createWeatherQuickPlaylist: (id: string, payload?: { locale?: string; layout?: string }) =>
    request<import('./types').Playlist>(`/api/v1/weather/configs/${encodeURIComponent(id)}/quick-playlist`, {
      method: 'POST',
      body: JSON.stringify(payload || {}),
    }),

  // Airport FIDS & Solari Split-Flap (v2.36)
  searchAirportDirectory: (q = '') =>
    request<import('./types').AirportDirectoryEntry[]>(
      `/api/v1/airport/directory${q ? `?q=${encodeURIComponent(q)}` : ''}`
    ),
  listAirportBoards: () =>
    request<import('./types').AirportBoard[]>('/api/v1/airport/boards'),
  createAirportBoard: (payload: Partial<import('./types').AirportBoard>) =>
    request<import('./types').AirportBoard>('/api/v1/airport/boards', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  updateAirportBoard: (id: string, payload: Partial<import('./types').AirportBoard>) =>
    request<import('./types').AirportBoard>(`/api/v1/airport/boards/${encodeURIComponent(id)}`, {
      method: 'PUT',
      body: JSON.stringify(payload),
    }),
  deleteAirportBoard: (id: string) =>
    request<{ deleted: boolean }>(`/api/v1/airport/boards/${encodeURIComponent(id)}`, {
      method: 'DELETE',
    }),
  refreshAirportBoard: (id: string) =>
    request<import('./types').AirportBoard>(`/api/v1/airport/boards/${encodeURIComponent(id)}/refresh`, {
      method: 'POST',
    }),
  listAirportManualFlights: (boardId: string) =>
    request<import('./types').AirportFlight[]>(`/api/v1/airport/boards/${encodeURIComponent(boardId)}/flights`),
  createAirportManualFlight: (boardId: string, payload: Partial<import('./types').AirportFlight>) =>
    request<import('./types').AirportFlight>(`/api/v1/airport/boards/${encodeURIComponent(boardId)}/flights`, {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  deleteAirportManualFlight: (flightId: string, boardId?: string) =>
    request<{ deleted: boolean }>(
      `/api/v1/airport/flights/${encodeURIComponent(flightId)}${boardId ? `?board_id=${encodeURIComponent(boardId)}` : ''}`,
      { method: 'DELETE' }
    ),
  createAirportQuickPlaylist: (id: string, payload?: { locale?: string; display_style?: string }) =>
    request<import('./types').Playlist>(`/api/v1/airport/boards/${encodeURIComponent(id)}/quick-playlist`, {
      method: 'POST',
      body: JSON.stringify(payload || {}),
    }),

  // AI Creative Studio (v2.37)
  getAICatalog: () =>
    request<import('./types').AICatalog>('/api/v1/ai/catalog'),
  listAIProviders: () =>
    request<import('./types').AIProviderConnection[]>('/api/v1/ai/providers'),
  createAIProvider: (payload: Record<string, unknown>) =>
    request<import('./types').AIProviderConnection>('/api/v1/ai/providers', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  updateAIProvider: (id: string, payload: Record<string, unknown>) =>
    request<import('./types').AIProviderConnection>(`/api/v1/ai/providers/${encodeURIComponent(id)}`, {
      method: 'PUT',
      body: JSON.stringify(payload),
    }),
  deleteAIProvider: (id: string) =>
    request<{ deleted: boolean }>(`/api/v1/ai/providers/${encodeURIComponent(id)}`, {
      method: 'DELETE',
    }),
  testAIProvider: (id: string) =>
    request<{ ok: boolean; provider_type: string; auth_mode: string }>(
      `/api/v1/ai/providers/${encodeURIComponent(id)}/test`,
      { method: 'POST' }
    ),
  startAIOAuth: (id: string) =>
    request<{ authorize_url: string; redirect_uri: string; state: string }>(
      `/api/v1/ai/providers/${encodeURIComponent(id)}/oauth/start`,
      { method: 'POST' }
    ),
  generateAIImage: (payload: {
    connection_id?: string;
    model?: string;
    prompt: string;
    negative_prompt?: string;
    style_preset?: string;
    aspect_ratio?: import('./types').AIAspectRatio;
    target_width?: number;
    target_height?: number;
    fit_exact_canvas?: boolean;
    strength?: number;
    source_media_id?: string;
    source_image_base64?: string;
    save_to_media?: boolean;
  }) =>
    request<{ generation: import('./types').AIGeneration; media_asset?: import('./types').MediaAsset | null }>(
      '/api/v1/ai/generate',
      { method: 'POST', body: JSON.stringify(payload) }
    ),
  listAIGenerations: (limit = 60) =>
    request<import('./types').AIGeneration[]>(`/api/v1/ai/generations?limit=${limit}`),
  saveAIGenerationToMedia: (id: string) =>
    request<import('./types').MediaAsset>(`/api/v1/ai/generations/${encodeURIComponent(id)}/save-media`, {
      method: 'POST',
    }),
  addAIGenerationToPlaylist: (
    id: string,
    payload: { playlist_id?: string; create_playlist_name?: string; duration_ms?: number }
  ) =>
    request<{ playlist: import('./types').Playlist; media_asset: import('./types').MediaAsset }>(
      `/api/v1/ai/generations/${encodeURIComponent(id)}/add-to-playlist`,
      { method: 'POST', body: JSON.stringify(payload) }
    ),
  deleteAIGeneration: (id: string) =>
    request<{ deleted: boolean }>(`/api/v1/ai/generations/${encodeURIComponent(id)}`, {
      method: 'DELETE',
    }),
  getAIGenerationImageUrl: (id: string): string =>
    `/api/v1/ai/generations/${encodeURIComponent(id)}/image`,

  // Operational 8-Plugin Suite & Central Entitlements (v2.38)
  getEntitlements: () =>
    request<import('./types').EntitlementsResponse>('/api/v1/entitlements'),
  updateEntitlements: (payload: Partial<import('./types').EntitlementContext>) =>
    request<import('./types').EntitlementsResponse>('/api/v1/entitlements', {
      method: 'PUT',
      body: JSON.stringify(payload),
    }),

  listOpsSheets: () => request<import('./types').OpsSheetsFeed[]>('/api/v1/ops/sheets'),
  createOpsSheet: (payload: Record<string, unknown>) =>
    request<import('./types').OpsSheetsFeed>('/api/v1/ops/sheets', { method: 'POST', body: JSON.stringify(payload) }),
  syncOpsSheet: (id: string) =>
    request<{ feed: import('./types').OpsSheetsFeed; changed: boolean; row_count: number }>(`/api/v1/ops/sheets/${encodeURIComponent(id)}/sync`, { method: 'POST' }),
  deleteOpsSheet: (id: string) =>
    request<void>(`/api/v1/ops/sheets/${encodeURIComponent(id)}`, { method: 'DELETE' }),

  listOpsAuthProxies: () => request<import('./types').OpsAuthProxy[]>('/api/v1/ops/auth-proxies'),
  createOpsAuthProxy: (payload: Record<string, unknown>) =>
    request<import('./types').OpsAuthProxy>('/api/v1/ops/auth-proxies', { method: 'POST', body: JSON.stringify(payload) }),
  issueOpsProxyToken: (id: string) =>
    request<{ token: string; expires_at: string; proxy_path: string }>(`/api/v1/ops/auth-proxies/${encodeURIComponent(id)}/token`, { method: 'POST' }),
  deleteOpsAuthProxy: (id: string) =>
    request<void>(`/api/v1/ops/auth-proxies/${encodeURIComponent(id)}`, { method: 'DELETE' }),

  listOpsRooms: () => request<import('./types').OpsMeetingRoom[]>('/api/v1/ops/rooms'),
  createOpsRoom: (payload: Record<string, unknown>) =>
    request<import('./types').OpsMeetingRoom>('/api/v1/ops/rooms', { method: 'POST', body: JSON.stringify(payload) }),
  syncOpsRoom: (id: string) =>
    request<{ room: import('./types').OpsMeetingRoom; events_count: number }>(`/api/v1/ops/rooms/${encodeURIComponent(id)}/sync`, { method: 'POST' }),
  deleteOpsRoom: (id: string) =>
    request<void>(`/api/v1/ops/rooms/${encodeURIComponent(id)}`, { method: 'DELETE' }),

  listEmergencyPresets: () => request<import('./types').OpsEmergencyPreset[]>('/api/v1/ops/emergency/presets'),
  createEmergencyPreset: (payload: Record<string, unknown>) =>
    request<import('./types').OpsEmergencyPreset>('/api/v1/ops/emergency/presets', { method: 'POST', body: JSON.stringify(payload) }),
  triggerEmergency: (payload: Record<string, unknown>) =>
    request<{ effective_priority: number; log: import('./types').OpsEmergencyLog }>('/api/v1/ops/emergency/trigger', { method: 'POST', body: JSON.stringify(payload) }),
  clearEmergency: () =>
    request<{ status: string }>('/api/v1/ops/emergency/clear', { method: 'POST', body: '{}' }),
  listEmergencyLogs: () => request<import('./types').OpsEmergencyLog[]>('/api/v1/ops/emergency/logs'),

  listStoreRemotes: () => request<import('./types').OpsStoreRemote[]>('/api/v1/ops/remotes'),
  createStoreRemote: (payload: Record<string, unknown>) =>
    request<{ remote: import('./types').OpsStoreRemote; mobile_url: string }>('/api/v1/ops/remotes', { method: 'POST', body: JSON.stringify(payload) }),
  addStoreRemotePin: (id: string, payload: { label: string; pin: string; role_tag?: string }) =>
    request<import('./types').OpsRemotePin>(`/api/v1/ops/remotes/${encodeURIComponent(id)}/pins`, { method: 'POST', body: JSON.stringify(payload) }),
  deleteStoreRemote: (id: string) =>
    request<void>(`/api/v1/ops/remotes/${encodeURIComponent(id)}`, { method: 'DELETE' }),

  listReviewSources: () => request<import('./types').OpsReviewSource[]>('/api/v1/ops/reviews/sources'),
  createReviewSource: (payload: Record<string, unknown>) =>
    request<import('./types').OpsReviewSource>('/api/v1/ops/reviews/sources', { method: 'POST', body: JSON.stringify(payload) }),
  syncReviewSource: (id: string) =>
    request<{ imported: number; source: import('./types').OpsReviewSource }>(`/api/v1/ops/reviews/sources/${encodeURIComponent(id)}/sync`, { method: 'POST' }),
  listSourceReviews: (id: string) =>
    request<import('./types').OpsReview[]>(`/api/v1/ops/reviews/sources/${encodeURIComponent(id)}/items`),
  addManualReview: (id: string, payload: { author_name: string; rating: number; comment: string }) =>
    request<import('./types').OpsReview>(`/api/v1/ops/reviews/sources/${encodeURIComponent(id)}/items`, { method: 'POST', body: JSON.stringify(payload) }),
  moderateReview: (itemId: string, status: 'approved' | 'hidden') =>
    request<{ status: string }>(`/api/v1/ops/reviews/items/${encodeURIComponent(itemId)}`, { method: 'PATCH', body: JSON.stringify({ status }) }),
  deleteReviewSource: (id: string) =>
    request<void>(`/api/v1/ops/reviews/sources/${encodeURIComponent(id)}`, { method: 'DELETE' }),

  listSponsorCampaigns: () => request<import('./types').OpsSponsorCampaign[]>('/api/v1/ops/sponsors/campaigns'),
  createSponsorCampaign: (payload: Record<string, unknown>) =>
    request<{ campaign: import('./types').OpsSponsorCampaign; report_url: string }>('/api/v1/ops/sponsors/campaigns', { method: 'POST', body: JSON.stringify(payload) }),
  getSponsorStats: (id: string) =>
    request<import('./types').OpsSponsorStats>(`/api/v1/ops/sponsors/campaigns/${encodeURIComponent(id)}/stats`),
  deleteSponsorCampaign: (id: string) =>
    request<void>(`/api/v1/ops/sponsors/campaigns/${encodeURIComponent(id)}`, { method: 'DELETE' }),

  listWeatherTriggers: () => request<import('./types').OpsWeatherTrigger[]>('/api/v1/ops/weather-triggers'),
  createWeatherTrigger: (payload: Record<string, unknown>) =>
    request<import('./types').OpsWeatherTrigger>('/api/v1/ops/weather-triggers', { method: 'POST', body: JSON.stringify(payload) }),
  evaluateWeatherTriggers: (payload?: Record<string, unknown>) =>
    request<{ evaluated: number; results: Array<Record<string, unknown>> }>('/api/v1/ops/weather-triggers/evaluate', { method: 'POST', body: JSON.stringify(payload || {}) }),
  listWeatherTriggerLogs: (id: string) =>
    request<import('./types').OpsWeatherTriggerLog[]>(`/api/v1/ops/weather-triggers/${encodeURIComponent(id)}/logs`),
  deleteWeatherTrigger: (id: string) =>
    request<void>(`/api/v1/ops/weather-triggers/${encodeURIComponent(id)}`, { method: 'DELETE' }),

  // Train Station FIDS (v2.39)
  searchTrainDirectory: (q = '') =>
    request<import('./types').TrainStationDirectoryEntry[]>(
      `/api/v1/train/directory${q ? `?q=${encodeURIComponent(q)}` : ''}`
    ),
  listTrainBoards: () => request<import('./types').TrainBoard[]>('/api/v1/train/boards'),
  createTrainBoard: (payload: Record<string, unknown>) =>
    request<import('./types').TrainBoard>('/api/v1/train/boards', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  updateTrainBoard: (id: string, payload: Record<string, unknown>) =>
    request<import('./types').TrainBoard>(`/api/v1/train/boards/${encodeURIComponent(id)}`, {
      method: 'PUT',
      body: JSON.stringify(payload),
    }),
  deleteTrainBoard: (id: string) =>
    request<{ deleted: boolean }>(`/api/v1/train/boards/${encodeURIComponent(id)}`, {
      method: 'DELETE',
    }),
  refreshTrainBoard: (id: string) =>
    request<import('./types').TrainBoard>(`/api/v1/train/boards/${encodeURIComponent(id)}/refresh`, {
      method: 'POST',
      body: '{}',
    }),
  listTrainManualEntries: (boardId: string) =>
    request<import('./types').TrainDepartureRow[]>(
      `/api/v1/train/boards/${encodeURIComponent(boardId)}/entries`
    ),
  createTrainManualEntry: (boardId: string, payload: Partial<import('./types').TrainDepartureRow>) =>
    request<import('./types').TrainDepartureRow>(
      `/api/v1/train/boards/${encodeURIComponent(boardId)}/entries`,
      {
        method: 'POST',
        body: JSON.stringify(payload),
      }
    ),
  deleteTrainManualEntry: (entryId: string, boardId?: string) =>
    request<{ deleted: boolean }>(
      `/api/v1/train/entries/${encodeURIComponent(entryId)}${boardId ? `?board_id=${encodeURIComponent(boardId)}` : ''}`,
      { method: 'DELETE' }
    ),
  createTrainQuickPlaylist: (boardId: string, payload?: { locale?: string; display_style?: string }) =>
    request<Playlist>(`/api/v1/train/boards/${encodeURIComponent(boardId)}/quick-playlist`, {
      method: 'POST',
      body: JSON.stringify(payload || {}),
    }),

  // Smart Queue Web & App Advance Booking (v2.40)
  getQueueBookingConfig: (locationId: string) =>
    request<import('./types').QueueBookingConfig>(
      `/api/v1/queue/locations/${encodeURIComponent(locationId)}/booking-config`
    ),
  updateQueueBookingConfig: (
    locationId: string,
    payload: Partial<import('./types').QueueBookingConfig> & { rotate_embed_secret?: boolean }
  ) =>
    request<import('./types').QueueBookingConfig>(
      `/api/v1/queue/locations/${encodeURIComponent(locationId)}/booking-config`,
      {
        method: 'PUT',
        body: JSON.stringify(payload),
      }
    ),
  createQueueEmbedToken: (locationId: string, payload?: { ttl_minutes?: number; external_ref?: string }) =>
    request<import('./types').QueueEmbedTokenResponse>(
      `/api/v1/queue/locations/${encodeURIComponent(locationId)}/booking-embed-token`,
      {
        method: 'POST',
        body: JSON.stringify(payload || {}),
      }
    ),
  listQueueCalendarExceptions: (locationId: string) =>
    request<import('./types').QueueCalendarException[]>(
      `/api/v1/queue/locations/${encodeURIComponent(locationId)}/booking-exceptions`
    ),
  upsertQueueCalendarException: (
    locationId: string,
    payload: {
      exception_date: string;
      is_closed: boolean;
      custom_ranges?: import('./types').BookingTimeRange[];
      note?: string;
    }
  ) =>
    request<import('./types').QueueCalendarException>(
      `/api/v1/queue/locations/${encodeURIComponent(locationId)}/booking-exceptions`,
      {
        method: 'POST',
        body: JSON.stringify(payload),
      }
    ),
  deleteQueueCalendarException: (exceptionId: string) =>
    request<{ deleted: boolean }>(
      `/api/v1/queue/booking-exceptions/${encodeURIComponent(exceptionId)}`,
      { method: 'DELETE' }
    ),
  listQueueAppointments: (
    locationId: string,
    opts?: { from?: string; to?: string; status?: string; service_id?: string }
  ) => {
    const params = new URLSearchParams();
    if (opts?.from) params.set('from', opts.from);
    if (opts?.to) params.set('to', opts.to);
    if (opts?.status && opts.status !== 'all') params.set('status', opts.status);
    if (opts?.service_id) params.set('service_id', opts.service_id);
    const qs = params.toString();
    return request<import('./types').QueueAppointment[]>(
      `/api/v1/queue/locations/${encodeURIComponent(locationId)}/appointments${qs ? `?${qs}` : ''}`
    );
  },
  checkInQueueAppointment: (appointmentId: string) =>
    request<{ appointment: import('./types').QueueAppointment; ticket: import('./types').QueueTicketStatus }>(
      `/api/v1/queue/appointments/${encodeURIComponent(appointmentId)}/checkin`,
      { method: 'POST', body: '{}' }
    ),
  updateQueueAppointmentStatus: (appointmentId: string, status: string) =>
    request<import('./types').QueueAppointment>(
      `/api/v1/queue/appointments/${encodeURIComponent(appointmentId)}/status`,
      {
        method: 'PATCH',
        body: JSON.stringify({ status }),
      }
    ),
  downloadQueueAppointmentsCSV: async (locationId: string): Promise<Blob> => {
    const token = getStoredToken();
    const res = await fetch(
      `/api/v1/queue/locations/${encodeURIComponent(locationId)}/appointments.csv`,
      {
        headers: token ? { Authorization: `Bearer ${token}` } : undefined,
      }
    );
    if (!res.ok) throw new Error(`HTTP ${res.status}`);
    return res.blob();
  },

  // Suite 8 Plugin Avanzati — Blocco 2 (v2.41)
  checkAdvCapabilities: (plugin: string, deviceId?: string) =>
    request<import('./types').AdvCapabilitiesCheckResponse>(
      `/api/v1/adv/capabilities/check?plugin=${encodeURIComponent(plugin)}${deviceId ? `&device_id=${encodeURIComponent(deviceId)}` : ''}`
    ),

  // Plugin 9: eco-power-cec
  listAdvEcoPower: () => request<import('./types').AdvEcoPowerListItem[]>('/api/v1/adv/eco-power'),
  createAdvEcoPower: (payload: Partial<import('./types').AdvEcoPowerConfig>) =>
    request<{ config: import('./types').AdvEcoPowerConfig; timezone?: string; sunrise_utc: string; sunset_utc: string; sunrise_local?: string; sunset_local?: string }>(
      '/api/v1/adv/eco-power',
      { method: 'POST', body: JSON.stringify(payload) }
    ),
  applyAdvEcoPower: (id: string, payload: { action: string; brightness_pct?: number; device_id?: string }) =>
    request<{ dispatched: boolean; protocol_used: string; fallback: boolean; brightness: number }>(
      `/api/v1/adv/eco-power/${encodeURIComponent(id)}/apply`,
      { method: 'POST', body: JSON.stringify(payload) }
    ),
  recordAdvEcoPower: (
    id: string,
    payload: { device_id?: string; action: string; protocol_used?: string; brightness_pct?: number; duration_hours: number }
  ) =>
    request<import('./types').AdvEcoPowerLog>(
      `/api/v1/adv/eco-power/${encodeURIComponent(id)}/record`,
      { method: 'POST', body: JSON.stringify(payload) }
    ),
  getAdvEcoESGReport: () =>
    request<{ summary: import('./types').AdvEcoESGSummary; logs: import('./types').AdvEcoPowerLog[] }>(
      '/api/v1/adv/eco-power/esg-report'
    ),
  downloadAdvEcoESGReport: async (format: 'csv' | 'pdf'): Promise<Blob> => {
    const token = getStoredToken();
    const res = await fetch(`/api/v1/adv/eco-power/esg-report.${format}`, {
      headers: token ? { Authorization: `Bearer ${token}` } : undefined,
    });
    if (!res.ok) throw new Error(`HTTP ${res.status}`);
    return res.blob();
  },
  deleteAdvEcoPower: (id: string) =>
    request<{ deleted: boolean }>(`/api/v1/adv/eco-power/${encodeURIComponent(id)}`, { method: 'DELETE' }),

  // Plugin 10: internal-comms-bridge
  listAdvCommsBridges: () => request<import('./types').AdvCommsBridge[]>('/api/v1/adv/comms-bridges'),
  createAdvCommsBridge: (
    payload: Partial<import('./types').AdvCommsBridge> & { webhook_secret?: string; auth_token?: string; oauth_client_secret?: string }
  ) =>
    request<import('./types').AdvCommsBridge>('/api/v1/adv/comms-bridges', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  syncAdvCommsBridge: (id: string) =>
    request<{ ingested: number; synced_at: string }>(
      `/api/v1/adv/comms-bridges/${encodeURIComponent(id)}/sync`,
      { method: 'POST', body: '{}' }
    ),
  listAdvCommsMessages: (id: string, status?: string) =>
    request<import('./types').AdvCommsMessage[]>(
      `/api/v1/adv/comms-bridges/${encodeURIComponent(id)}/messages${status ? `?status=${encodeURIComponent(status)}` : ''}`
    ),
  moderateAdvCommsMessage: (msgId: string, status: 'approved' | 'rejected') =>
    request<{ status: string }>(`/api/v1/adv/comms-messages/${encodeURIComponent(msgId)}`, {
      method: 'PATCH',
      body: JSON.stringify({ status }),
    }),
  deleteAdvCommsBridge: (id: string) =>
    request<{ deleted: boolean }>(`/api/v1/adv/comms-bridges/${encodeURIComponent(id)}`, { method: 'DELETE' }),

  // Plugin 11: auto-localizer
  listAdvLocalizers: () => request<import('./types').AdvLocalizerSlide[]>('/api/v1/adv/localizer'),
  createAdvLocalizer: (payload: Partial<import('./types').AdvLocalizerSlide> & { api_key?: string }) =>
    request<import('./types').AdvLocalizerSlide>('/api/v1/adv/localizer', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  translateAdvLocalizer: (id: string) =>
    request<import('./types').AdvLocalizerSlide>(
      `/api/v1/adv/localizer/${encodeURIComponent(id)}/translate`,
      { method: 'POST', body: '{}' }
    ),
  deleteAdvLocalizer: (id: string) =>
    request<{ deleted: boolean }>(`/api/v1/adv/localizer/${encodeURIComponent(id)}`, { method: 'DELETE' }),

  // Plugin 12: transit-departures
  listAdvTransit: () => request<import('./types').AdvTransitBoard[]>('/api/v1/adv/transit'),
  createAdvTransit: (payload: Partial<import('./types').AdvTransitBoard>) =>
    request<import('./types').AdvTransitBoard>('/api/v1/adv/transit', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  syncAdvTransit: (id: string) =>
    request<import('./types').AdvTransitBoard>(
      `/api/v1/adv/transit/${encodeURIComponent(id)}/sync`,
      { method: 'POST', body: '{}' }
    ),
  deleteAdvTransit: (id: string) =>
    request<{ deleted: boolean }>(`/api/v1/adv/transit/${encodeURIComponent(id)}`, { method: 'DELETE' }),

  // Plugin 13: smart-web-clipper
  listAdvClippers: () => request<import('./types').AdvWebClipper[]>('/api/v1/adv/clippers'),
  createAdvClipper: (payload: Partial<import('./types').AdvWebClipper>) =>
    request<import('./types').AdvWebClipper>('/api/v1/adv/clippers', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  captureAdvClipper: (id: string) =>
    request<{ updated: boolean; watchdog_kept_last_good?: boolean; warning?: string; skip_slide?: boolean; clipper: import('./types').AdvWebClipper }>(
      `/api/v1/adv/clippers/${encodeURIComponent(id)}/capture`,
      { method: 'POST', body: '{}' }
    ),
  deleteAdvClipper: (id: string) =>
    request<{ deleted: boolean }>(`/api/v1/adv/clippers/${encodeURIComponent(id)}`, { method: 'DELETE' }),

  // Plugin 14: scan-and-check
  listAdvScanKiosks: () => request<import('./types').AdvScanKiosk[]>('/api/v1/adv/scan-kiosks'),
  createAdvScanKiosk: (payload: Partial<import('./types').AdvScanKiosk> & { erp_auth?: string }) =>
    request<import('./types').AdvScanKiosk>('/api/v1/adv/scan-kiosks', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  importAdvScanCatalog: (id: string, payload: { csv_text?: string; products?: Array<Record<string, unknown>> }) =>
    request<{ imported: number; total_skus: number; payload_sha256: string }>(
      `/api/v1/adv/scan-kiosks/${encodeURIComponent(id)}/import`,
      { method: 'POST', body: JSON.stringify(payload) }
    ),
  getAdvScanAnalytics: (id: string) =>
    request<{ total_scans: number; top_codes: Record<string, number> }>(
      `/api/v1/adv/scan-kiosks/${encodeURIComponent(id)}/analytics`
    ),
  deleteAdvScanKiosk: (id: string) =>
    request<{ deleted: boolean }>(`/api/v1/adv/scan-kiosks/${encodeURIComponent(id)}`, { method: 'DELETE' }),

  // Plugin 15: programmatic-dooh
  listAdvDOOHVast: () => request<import('./types').AdvDOOHVastConfig[]>('/api/v1/adv/dooh-vast'),
  createAdvDOOHVast: (payload: Partial<import('./types').AdvDOOHVastConfig>) =>
    request<import('./types').AdvDOOHVastConfig>('/api/v1/adv/dooh-vast', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  fetchAdvDOOHVast: (id: string) =>
    request<{ expanded_url: string; blocked: boolean; block_reason?: string }>(
      `/api/v1/adv/dooh-vast/${encodeURIComponent(id)}/fetch`,
      { method: 'POST', body: '{}' }
    ),
  getAdvDOOHReconciliation: (id: string) =>
    request<import('./types').AdvDOOHReconciliation>(
      `/api/v1/adv/dooh-vast/${encodeURIComponent(id)}/reconciliation`
    ),
  deleteAdvDOOHVast: (id: string) =>
    request<{ deleted: boolean }>(`/api/v1/adv/dooh-vast/${encodeURIComponent(id)}`, { method: 'DELETE' }),

  // Plugin 16: smart-hours-duty
  listAdvHoursDuty: () => request<import('./types').AdvHoursDutyConfig[]>('/api/v1/adv/hours-duty'),
  createAdvHoursDuty: (payload: Partial<import('./types').AdvHoursDutyConfig>) =>
    request<import('./types').AdvHoursDutyConfig>('/api/v1/adv/hours-duty', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  importAdvHoursDutyRoster: (id: string, payload: { csv_text?: string }) =>
    request<{ imported: number }>(
      `/api/v1/adv/hours-duty/${encodeURIComponent(id)}/roster/import`,
      { method: 'POST', body: JSON.stringify(payload) }
    ),
  deleteAdvHoursDuty: (id: string) =>
    request<{ deleted: boolean }>(`/api/v1/adv/hours-duty/${encodeURIComponent(id)}`, { method: 'DELETE' }),

  // v2.52 Smart Updates, Maintenance Windows, Progressive Rollouts & Staged Plugin Updates
  listUpdatePolicies: () =>
    request<{
      workspace_default: import('./types').UpdatePolicy;
      policies: import('./types').UpdatePolicy[];
    }>('/api/v1/updates/policies'),
  saveUpdatePolicy: (payload: Partial<import('./types').UpdatePolicy>) =>
    request<import('./types').UpdatePolicy>('/api/v1/updates/policies', {
      method: 'PUT',
      body: JSON.stringify(payload),
    }),
  deleteUpdatePolicy: (id: string) =>
    request<{ deleted: boolean }>(`/api/v1/updates/policies/${encodeURIComponent(id)}`, {
      method: 'DELETE',
    }),
  previewDeviceUpdateWindow: (deviceId: string) =>
    request<{
      device_id: string;
      allow_apply_now: boolean;
      schedule_source: string;
      reason: string;
      next_window_utc?: string;
      policy: import('./types').UpdatePolicy;
    }>(`/api/v1/updates/preview/${encodeURIComponent(deviceId)}`),

  listOTARollouts: () =>
    request<import('./types').OTARolloutSummary[]>('/api/v1/ota/rollouts'),
  createOTARollout: (payload: {
    release_id: string;
    name?: string;
    target_group_ids?: string[];
    target_device_ids?: string[];
    respect_maintenance_window?: boolean;
    force_immediate?: boolean;
    waves_pct?: number[];
    soak_minutes?: number;
    max_failure_count?: number;
    scheduled_start_utc?: string;
  }) =>
    request<import('./types').OTARolloutSummary>('/api/v1/ota/rollouts', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  otaRolloutAction: (id: string, action: 'pause' | 'resume' | 'advance' | 'cancel') =>
    request<import('./types').OTARolloutSummary>(
      `/api/v1/ota/rollouts/${encodeURIComponent(id)}/action`,
      { method: 'POST', body: JSON.stringify({ action }) }
    ),

  listStagedPluginUpdates: () =>
    request<import('./types').StagedPluginUpdate[]>('/api/v1/plugins/updates/staged'),
  stagePluginUpdate: (payload: {
    plugin_id?: string;
    download_url?: string;
    zip_sha256?: string;
    signed_registry?: Record<string, unknown>;
    manifest?: Record<string, unknown>;
    target_group_ids?: string[];
    waves_pct?: number[];
    soak_minutes?: number;
    respect_maintenance_window?: boolean;
    scheduled_start_utc?: string;
  }) =>
    request<import('./types').StagedPluginUpdate>('/api/v1/plugins/updates/stage', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  stagedPluginUpdateAction: (
    id: string,
    action: 'promote' | 'pause' | 'resume' | 'advance' | 'cancel'
  ) =>
    request<{ update: import('./types').StagedPluginUpdate }>(
      `/api/v1/plugins/updates/${encodeURIComponent(id)}/action`,
      { method: 'POST', body: JSON.stringify({ action }) }
    ),
  syncRemotePluginRegistry: () =>
    request<{
      version: number;
      generated_at_utc: string;
      trusted_official: boolean;
      plugins: import('./types').CatalogPlugin[];
      signed_registry?: Record<string, unknown>;
      updates_available: Array<{
        plugin_id: string;
        name: string;
        current_version: string;
        latest_version: string;
        download_url: string;
        zip_sha256: string;
        changelog?: string;
      }>;
    }>('/api/v1/plugins/registry/sync', { method: 'POST', body: '{}' }),

  getSystemUpdates: () =>
    request<import('./types').SystemUpdatesResponse>('/api/v1/system/updates'),
  checkSystemUpdates: () =>
    request<import('./types').SystemUpdatesResponse>('/api/v1/system/updates/check', {
      method: 'POST',
      body: '{}',
    }),
  importUpstreamOTA: (payload: {
    download_url: string;
    version: string;
    channel?: string;
    os_type: string;
    arch?: string;
    min_core_version?: string;
    urgent?: boolean;
    expected_sha256?: string;
    release_notes?: string;
  }) =>
    request<import('./types').OTARelease>('/api/v1/system/updates/import-ota', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  // v2.53: Server Self-Update (Self-Hosted & Cloud Platform Super-Admin) + Update Manager Alerts
  getServerUpdateStatus: () =>
    request<import('./types').ServerUpdateStatus>('/api/v1/system/updates/server-status'),
  applyServerUpdate: (payload: { target_version?: string } = {}) =>
    request<{ status: string; target_version?: string; from_version?: string }>('/api/v1/system/updates/apply-server', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  getCloudServerUpdateStatus: () =>
    request<import('./types').ServerUpdateStatus>('/api/v1/cloud/system/update/status'),
  checkCloudServerUpdate: () =>
    request<import('./types').ServerUpdateStatus>('/api/v1/cloud/system/update/check', {
      method: 'POST',
      body: '{}',
    }),
  applyCloudServerUpdate: (payload: { core_version?: string; cloud_version?: string } = {}) =>
    request<{ status: string; target_core_version?: string; target_cloud_version?: string }>('/api/v1/cloud/system/update/apply', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  getUpdateAlertConfig: () =>
    request<import('./types').UpdateAlertConfig>('/api/v1/updates/alert-config'),
  updateUpdateAlertConfig: (payload: {
    enabled?: boolean;
    only_urgent?: boolean;
    notify_mode?: 'update_managers' | 'admins' | 'custom' | 'update_managers_and_custom';
    notify_emails?: string;
  }) =>
    request<import('./types').UpdateAlertConfig>('/api/v1/updates/alert-config', {
      method: 'PUT',
      body: JSON.stringify(payload),
    }),
  testUpdateAlertConfig: () =>
    request<{ sent: boolean; recipients: string[]; sent_count: number }>('/api/v1/updates/alert-config/test', {
      method: 'POST',
      body: '{}',
    }),
};
