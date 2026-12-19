import React, { useEffect, useState } from 'react';
import { AlertTriangle, Bell, CheckCircle, Eye, KeyRound, Link2, Mail, Play, Shield, Trash2, UserPlus, XCircle } from 'lucide-react';
import { api } from '../api';
import { useI18n } from '../i18n';
import type { ApprovalRequest, DeviceGroup, NotificationWebhook, PQCStatusResponse, Role, User, Workspace, WorkspaceAuthPolicy, WorkspaceSMTPConfig, ZoneSpec } from '../types';

const WEBHOOK_EVENT_OPTIONS: Array<{ id: string; label: string }> = [
  { id: 'approval', label: 'Approvazioni' },
  { id: 'draft.awaiting_approval', label: 'AI Draft HITL' },
  { id: 'agent.quarantined', label: 'AI Quarantena' },
  { id: 'device.offline', label: 'Display Offline (Signed)' },
  { id: 'weather_trigger.fired', label: 'Weather Trigger' },
  { id: 'tamper', label: 'Tamper Sicurezza' },
  { id: 'device_offline', label: 'Display Offline (Legacy)' },
  { id: 'emergency', label: 'Emergenze CAP' },
  { id: 'media_expiring', label: 'Media in Scadenza' },
  { id: 'media_archived', label: 'Media Archiviati' },
];

function detectWebhookChannelLabel(rawUrl: string): string {
  const lower = rawUrl.toLowerCase();
  if (lower.includes('api.telegram.org/bot')) return 'Telegram';
  if (lower.includes('hooks.slack.com')) return 'Slack';
  if (
    lower.includes('webhook.office.com') ||
    lower.includes('logic.azure.com') ||
    lower.includes('powerplatform.com')
  ) {
    return 'Teams';
  }
  if (lower.includes('discord.com/api/webhooks') || lower.includes('discordapp.com/api/webhooks')) {
    return 'Discord';
  }
  return 'Webhook JSON';
}

interface GovernanceViewProps {
  workspace?: Workspace | null;
  roles: Role[];
  allPermissions?: string[];
  groups?: DeviceGroup[];
  users: User[];
  approvals: ApprovalRequest[];
  webhooks: NotificationWebhook[];
  onRefresh: () => Promise<void>;
  onNotify: (msg: string) => void;
}

export const GovernanceView: React.FC<GovernanceViewProps> = ({
  workspace,
  roles,
  allPermissions,
  groups = [],
  users,
  approvals,
  webhooks,
  onRefresh,
  onNotify,
}) => {
  const { t } = useI18n();
  const [retentionDaysDraft, setRetentionDaysDraft] = useState(workspace?.retention_days ?? 30);
  const [savingRetention, setSavingRetention] = useState(false);
  const [pqcStatus, setPqcStatus] = useState<PQCStatusResponse | null>(null);
  const [rotatingKeys, setRotatingKeys] = useState(false);

  useEffect(() => {
    api.getPQCStatus?.().then(setPqcStatus).catch(() => {});
  }, [workspace?.id]);

  useEffect(() => {
    if (workspace?.retention_days) {
      setRetentionDaysDraft(workspace.retention_days);
    }
  }, [workspace?.retention_days]);
  const [email, setEmail] = useState('');
  const [name, setName] = useState('');
  const [password, setPassword] = useState('');
  const [roleSlug, setRoleSlug] = useState('editor');

  const [hookName, setHookName] = useState('');
  const [hookUrl, setHookUrl] = useState('');
  const [hookSecret, setHookSecret] = useState('');
  const [hookEvents, setHookEvents] = useState<string[]>([
    'approval',
    'tamper',
    'device_offline',
    'emergency',
  ]);
  const [newRoleName, setNewRoleName] = useState('');
  const [newRolePerms, setNewRolePerms] = useState<string[]>([
    'devices.read',
    'media.read',
    'playlists.read',
    'templates.read',
  ]);
  const [newRoleGroups, setNewRoleGroups] = useState<string[]>([]);
  const [comments, setComments] = useState<Record<string, string>>({});
  const [expandedPreview, setExpandedPreview] = useState<Record<string, boolean>>({});
  const [quickLinks, setQuickLinks] = useState<Record<string, string>>({});
  const [smtpCfg, setSmtpCfg] = useState<WorkspaceSMTPConfig>({
    workspace_id: '',
    host: '',
    port: '587',
    username: '',
    password_set: false,
    from_addr: '',
    to_addrs: '',
    enabled: false,
  });
  const [smtpPassword, setSmtpPassword] = useState('');
  const [smtpTestTo, setSmtpTestTo] = useState('');
  const [authPolicy, setAuthPolicy] = useState<WorkspaceAuthPolicy>({
    workspace_id: workspace?.id || '',
    allow_password_reset: true,
    allow_user_registration: false,
    registration_default_role: 'viewer',
    smtp_configured: false,
  });
  const [savingAuthPolicy, setSavingAuthPolicy] = useState(false);

  useEffect(() => {
    if (typeof api.getSmtpConfig !== 'function') return;
    api
      .getSmtpConfig()
      .then((cfg) => {
        if (cfg) setSmtpCfg(cfg);
      })
      .catch(() => undefined);
  }, []);

  useEffect(() => {
    if (typeof api.getWorkspaceAuthPolicy !== 'function') return;
    api
      .getWorkspaceAuthPolicy()
      .then((pol) => {
        if (pol) setAuthPolicy(pol);
      })
      .catch(() => undefined);
  }, [workspace?.id]);

  const handleCreateUser = async (e: React.FormEvent) => {
    e.preventDefault();
    try {
      await api.createUser({ email, name, password, role: roleSlug });
      setEmail('');
      setName('');
      setPassword('');
      await onRefresh();
      onNotify('Utente creato');
    } catch (err) {
      onNotify(err instanceof Error ? err.message : 'Errore creazione utente');
    }
  };

  const handleReview = async (id: string, decision: 'approved' | 'rejected') => {
    try {
      await api.reviewApproval(id, { decision, comment: comments[id] || '' });
      await onRefresh();
      onNotify(decision === 'approved' ? 'Approvazione registrata' : 'Contenuto rifiutato');
    } catch (err) {
      onNotify(err instanceof Error ? err.message : 'Errore revisione');
    }
  };

  return (
    <div className="space-y-6">
      <h2 className="text-lg font-bold text-white flex items-center gap-2">
        <Shield className="w-5 h-5 text-indigo-400" />
        {t('gov.title')}
      </h2>

      {/* Approval Queue (Mobile-first 1-click approve/reject) */}
      <div className="rounded-xl border border-slate-800 bg-slate-900/70 p-4 space-y-3">
        <h3 className="text-sm font-semibold text-white">
          {t('gov.approvals')} ({approvals.length})
        </h3>
        {approvals.length === 0 ? (
          <p className="text-xs text-slate-400">Nessuna richiesta di approvazione in coda.</p>
        ) : (
          <div className="space-y-3">
            {approvals.map((ar) => {
              const approvedVotes = ar.reviews.filter((r) => r.decision === 'approved').length;
              return (
                <div
                  key={ar.id}
                  className="rounded-xl border border-slate-800 bg-slate-950/70 p-3.5 space-y-2.5"
                >
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <div>
                      <span className="font-semibold text-sm text-white">
                        {ar.resource_type} • {ar.resource_id}
                      </span>
                      {ar.zone_id && (
                        <span className="ml-2 text-xs text-indigo-300">Zona: {ar.zone_id}</span>
                      )}
                    </div>
                    <div className="flex items-center gap-2">
                      {ar.payload_json && ar.payload_json !== '{}' && (
                        <button
                          type="button"
                          onClick={() =>
                            setExpandedPreview((prev) => ({
                              ...prev,
                              [ar.id]: !(prev[ar.id] ?? ar.status === 'pending_approval'),
                            }))
                          }
                          className="inline-flex items-center gap-1 rounded-lg border border-slate-700 bg-[var(--ws-panel)] px-2 py-0.5 text-[11px] text-slate-200 hover:border-blue-500"
                        >
                          <Eye className="w-3 h-3 text-blue-400" />
                          Anteprima Visuale Modifica
                        </button>
                      )}
                      <span className="rounded-full bg-slate-800 px-2.5 py-0.5 text-[11px] font-semibold text-amber-300">
                        {ar.status} ({approvedVotes}/{ar.required_approvals})
                      </span>
                    </div>
                  </div>

                  {(() => {
                    const isOpen = expandedPreview[ar.id] ?? ar.status === 'pending_approval';
                    if (!isOpen || !ar.payload_json || ar.payload_json === '{}') return null;
                    try {
                      const parsed = JSON.parse(ar.payload_json) as {
                        name?: string;
                        width?: number;
                        height?: number;
                        zones?: ZoneSpec[];
                        items?: Array<{ id: string; type: string; duration_ms: number }>;
                        template_name?: string;
                        group_name?: string;
                        device_ids?: string[];
                        changeset_id?: string;
                        agent_name?: string;
                        title?: string;
                        draft_id?: string;
                        rationale?: string;
                        intent_reason?: string;
                        affected_count?: number;
                        preview_url?: string;
                        preview_width?: number;
                        preview_height?: number;
                        preview_orientation?: string;
                        simulation?: {
                          blast_radius_ok?: boolean;
                          diffs?: Array<{ index: number; action: string; summary: string }>;
                          conflicts?: string[];
                        };
                      };
                      if (ar.resource_type === 'agent_changeset') {
                        const diffs = parsed.simulation?.diffs || [];
                        const reasonText = parsed.intent_reason || parsed.rationale;
                        return (
                          <div className="rounded-lg border border-slate-800 bg-[var(--ws-panel)] p-3 text-[11px] text-slate-300 space-y-2">
                            <div className="flex flex-wrap items-center justify-between gap-2">
                              <div className="font-semibold text-white">
                                AI Agent: {parsed.agent_name || ar.submitted_by} —{' '}
                                {parsed.title || ar.resource_id}
                                {parsed.draft_id && (
                                  <span className="ml-2 font-mono text-[10px] text-sky-300">
                                    ({parsed.draft_id})
                                  </span>
                                )}
                              </div>
                              <span className="rounded-full border border-sky-500/40 bg-sky-500/15 px-2 py-0.5 text-[10px] font-semibold text-sky-200">
                                {parsed.affected_count ?? 0} display impattati
                              </span>
                            </div>
                            {reasonText && (
                              <div className="rounded border border-slate-800 bg-slate-900/60 px-2.5 py-1.5 text-slate-300">
                                <span className="font-semibold text-amber-300">Intent: </span>
                                {reasonText}
                              </div>
                            )}
                            {parsed.preview_url && (
                              <div className="space-y-1">
                                <div className="text-[10px] text-slate-400 ws-kpi-num">
                                  Visual Dry-Run ({parsed.preview_width || 1920}x{parsed.preview_height || 1080}{' '}
                                  {parsed.preview_orientation || 'landscape'})
                                </div>
                                <img
                                  src={parsed.preview_url}
                                  alt="Visual Dry-Run Preview"
                                  data-testid="approval-visual-dry-run"
                                  className="w-full max-w-md rounded-lg border border-slate-700 bg-black ws-keep-white"
                                />
                              </div>
                            )}
                            {diffs.length > 0 && (
                              <ul className="space-y-1 border-t border-slate-800 pt-2">
                                {diffs.map((d) => (
                                  <li key={d.index} className="flex items-center gap-2">
                                    <span className="rounded border border-slate-700 bg-slate-900 px-1.5 py-0.5 font-mono text-[10px] text-sky-300">
                                      {d.action}
                                    </span>
                                    <span>{d.summary}</span>
                                  </li>
                                ))}
                              </ul>
                            )}
                          </div>
                        );
                      }
                      if (ar.resource_type === 'publish') {
                        return (
                          <div className="rounded-lg border border-slate-800 bg-[var(--ws-panel)] p-2.5 text-[11px] text-slate-300 space-y-1">
                            <div className="font-semibold text-white">
                              Pubblicazione Template: {parsed.template_name || ar.resource_id}
                            </div>
                            <div className="text-slate-400">
                              Gruppo: {parsed.group_name || ar.zone_id} •{' '}
                              {Array.isArray(parsed.device_ids) ? parsed.device_ids.length : 0} display destinatari
                            </div>
                          </div>
                        );
                      }
                      if (Array.isArray(parsed.zones) && parsed.zones.length > 0) {
                        const sorted = parsed.zones.toSorted((a, b) => a.z_index - b.z_index);
                        return (
                          <div className="rounded-lg border border-slate-800 bg-[var(--ws-panel)] p-2.5 space-y-2 text-xs">
                            <div className="text-[11px] text-slate-300 font-semibold">
                              Proposta Layout: {parsed.name || ar.resource_id} ({parsed.width || 1920}x{parsed.height || 1080})
                            </div>
                            <div
                              className="relative w-full max-w-sm rounded border border-slate-700 bg-black ws-keep-white overflow-hidden"
                              style={{ aspectRatio: `${parsed.width || 1920} / ${parsed.height || 1080}` }}
                            >
                              {sorted.map((z) => (
                                <div
                                  key={z.id}
                                  style={{
                                    left: `${z.x * 100}%`,
                                    top: `${z.y * 100}%`,
                                    width: `${z.w * 100}%`,
                                    height: `${z.h * 100}%`,
                                    zIndex: z.z_index,
                                  }}
                                  className="absolute border border-sky-400/70 bg-blue-600/25 flex flex-col items-center justify-center p-1 text-center"
                                >
                                  <span className="text-[10px] font-semibold text-white truncate max-w-full">
                                    {z.name}
                                  </span>
                                  <span className="text-[9px] text-slate-300">
                                    Z:{z.z_index} • {z.interactive ? 'Touch' : 'Passivo'}
                                  </span>
                                </div>
                              ))}
                            </div>
                          </div>
                        );
                      }
                      if (Array.isArray(parsed.items) && parsed.items.length > 0) {
                        return (
                          <div className="rounded-lg border border-slate-800 bg-[var(--ws-panel)] p-2.5 text-[11px] text-slate-300">
                            Proposta Playlist: {parsed.name || ar.resource_id} ({parsed.items.length} elementi)
                          </div>
                        );
                      }
                    } catch {
                      return null;
                    }
                    return null;
                  })()}

                  {ar.reviews.length > 0 && (
                    <div className="space-y-1 pt-1 border-t border-slate-800/70 text-[11px]">
                      {ar.reviews.map((rev) => (
                        <div key={rev.id} className="flex items-center justify-between text-slate-400">
                          <span>
                            <strong className={rev.decision === 'approved' ? 'text-emerald-400' : 'text-rose-400'}>
                              {rev.decision}
                            </strong>{' '}
                            da {rev.reviewer_id}
                            {rev.comment ? ` — "${rev.comment}"` : ''}
                          </span>
                          <span className="font-mono text-[10px]">{rev.created_at?.slice(0, 16)}</span>
                        </div>
                      ))}
                    </div>
                  )}

                  {ar.status === 'pending_approval' && (
                    <div className="flex flex-col sm:flex-row gap-2">
                      <input
                        type="text"
                        placeholder="Commento revisore (opzionale)"
                        value={comments[ar.id] || ''}
                        onChange={(e) =>
                          setComments((prev) => ({ ...prev, [ar.id]: e.target.value }))
                        }
                        className="flex-1 rounded-lg border border-slate-700 bg-slate-900 px-3 py-1.5 text-xs text-white"
                      />
                      <div className="flex gap-2">
                        <button
                          onClick={() => handleReview(ar.id, 'approved')}
                          className="inline-flex items-center gap-1 rounded-lg bg-emerald-600 hover:bg-emerald-500 px-3 py-1.5 text-xs font-semibold text-white"
                        >
                          <CheckCircle className="w-3.5 h-3.5" /> Approva
                        </button>
                        <button
                          type="button"
                          onClick={() => handleReview(ar.id, 'rejected')}
                          className="inline-flex items-center gap-1 rounded-lg bg-rose-600/20 hover:bg-rose-600/30 border border-rose-500/40 px-3 py-1.5 text-xs font-semibold text-rose-300"
                        >
                          <XCircle className="w-3.5 h-3.5" /> Rifiuta
                        </button>
                        <button
                          type="button"
                          data-testid="copy-quick-approval-link"
                          onClick={async () => {
                            try {
                              const res = await api.getApprovalQuickLink(ar.id);
                              setQuickLinks((prev) => ({ ...prev, [ar.id]: res.review_url }));
                              await navigator.clipboard?.writeText?.(res.review_url);
                              onNotify('Link approvazione 1-click copiato (valido 48h)');
                            } catch (err) {
                              onNotify(err instanceof Error ? err.message : 'Errore generazione link');
                            }
                          }}
                          className="inline-flex items-center gap-1 rounded-lg border border-sky-500/40 bg-sky-500/10 hover:bg-sky-500/20 px-2.5 py-1.5 text-xs font-semibold text-sky-300"
                        >
                          <Link2 className="w-3.5 h-3.5" /> Link 1-Click Mobile
                        </button>
                      </div>
                    </div>
                  )}

                  {quickLinks[ar.id] && (
                    <div className="rounded-lg border border-sky-500/30 bg-sky-950/30 px-2.5 py-1.5 text-[11px] flex items-center justify-between gap-2">
                      <span className="text-sky-200 font-mono truncate">{quickLinks[ar.id]}</span>
                      <a
                        href={quickLinks[ar.id]}
                        target="_blank"
                        rel="noreferrer"
                        className="shrink-0 text-sky-300 hover:text-sky-200 font-semibold underline"
                      >
                        Apri
                      </a>
                    </div>
                  )}
                </div>
              );
            })}
          </div>
        )}
      </div>

      {/* RBAC Roles & Users */}
      <div className="grid grid-cols-1 lg:grid-cols-2 gap-6">
        <form
          onSubmit={handleCreateUser}
          className="rounded-xl border border-slate-800 bg-slate-900/70 p-4 space-y-3"
        >
          <h3 className="text-sm font-semibold text-white flex items-center gap-2">
            <UserPlus className="w-4 h-4 text-indigo-400" />
            {t('gov.users')}
          </h3>
          <div className="grid grid-cols-1 sm:grid-cols-2 gap-2 text-xs">
            <input
              aria-label="Nome utente"
              type="text"
              required
              placeholder="Nome"
              value={name}
              onChange={(e) => setName(e.target.value)}
              className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-white"
            />
            <input
              aria-label="Email utente"
              type="email"
              required
              spellCheck={false}
              placeholder="Email"
              value={email}
              onChange={(e) => setEmail(e.target.value)}
              className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-white"
            />
            <input
              aria-label="Password utente"
              type="password"
              required
              autoComplete="new-password"
              minLength={8}
              placeholder="Password (>=8)"
              value={password}
              onChange={(e) => setPassword(e.target.value)}
              className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-white"
            />
            <select
              aria-label="Ruolo utente"
              value={roleSlug}
              onChange={(e) => setRoleSlug(e.target.value)}
              className="rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-2 text-white"
            >
              {roles.map((r) => (
                <option key={r.id} value={r.slug}>
                  {r.name}
                </option>
              ))}
            </select>
          </div>
          <button
            type="submit"
            className="rounded-lg bg-indigo-600 hover:bg-indigo-500 px-4 py-2 text-xs font-semibold text-white"
          >
            Crea Utente
          </button>

          <div className="space-y-1.5 pt-2">
            {users.map((u) => (
              <div
                key={u.id}
                className="flex items-center justify-between rounded-lg bg-slate-950/70 px-3 py-2 text-xs"
              >
                <div className="flex flex-wrap items-center gap-1.5 min-w-0">
                  <span className="font-semibold text-white">{u.name || u.email}</span>
                  <span className="text-slate-400">{u.email}</span>
                  {u.approval_status === 'pending' && (
                    <span className="rounded-full border border-amber-500/40 bg-amber-500/15 px-2 py-0.5 text-[10px] font-semibold text-amber-300">
                      {t('gov.userPendingApproval')}
                    </span>
                  )}
                  {u.approval_status === 'rejected' && (
                    <span className="rounded-full border border-rose-500/40 bg-rose-500/15 px-2 py-0.5 text-[10px] font-semibold text-rose-300">
                      {t('gov.userRejected')}
                    </span>
                  )}
                  {(u.passkey_count ?? 0) > 0 && (
                    <span className="rounded-full border border-emerald-500/40 bg-emerald-500/15 px-2 py-0.5 text-[10px] font-semibold text-emerald-300">
                      Passkey ×{u.passkey_count}
                    </span>
                  )}
                  {u.email_otp_enabled && (
                    <span className="rounded-full border border-sky-500/40 bg-sky-500/15 px-2 py-0.5 text-[10px] font-semibold text-sky-300">
                      OTP Email
                    </span>
                  )}
                </div>
                <div className="flex flex-wrap items-center gap-2">
                  {u.approval_status && u.approval_status !== 'approved' && typeof api.approveUser === 'function' && (
                    <>
                      <button
                        type="button"
                        aria-label={`Approva utente ${u.email}`}
                        onClick={async () => {
                          try {
                            await api.approveUser(u.id);
                            await onRefresh();
                            onNotify(`${t('gov.userApprovedNotice')} (${u.email})`);
                          } catch (err) {
                            onNotify(err instanceof Error ? err.message : 'Approvazione utente fallita');
                          }
                        }}
                        className="rounded border border-emerald-500/40 bg-emerald-500/15 px-2 py-0.5 text-[10px] font-semibold text-emerald-300 hover:bg-emerald-500/25"
                      >
                        {t('gov.approveUser')}
                      </button>
                      {u.approval_status === 'pending' && typeof api.rejectUser === 'function' && (
                        <button
                          type="button"
                          aria-label={`Rifiuta utente ${u.email}`}
                          onClick={async () => {
                            try {
                              await api.rejectUser(u.id);
                              await onRefresh();
                              onNotify(`${t('gov.userRejectedNotice')} (${u.email})`);
                            } catch (err) {
                              onNotify(err instanceof Error ? err.message : 'Rifiuto utente fallito');
                            }
                          }}
                          className="rounded border border-rose-500/40 bg-rose-500/15 px-2 py-0.5 text-[10px] font-semibold text-rose-300 hover:bg-rose-500/25"
                        >
                          {t('gov.rejectUser')}
                        </button>
                      )}
                    </>
                  )}
                  {typeof api.adminSendUserPasswordReset === 'function' && (
                    <button
                      type="button"
                      aria-label={`Invia reset password ${u.email}`}
                      onClick={async () => {
                        try {
                          const res = await api.adminSendUserPasswordReset(u.id);
                          onNotify(`${t('gov.passwordResetSent')} ${res.email || u.email}`);
                        } catch (err) {
                          onNotify(err instanceof Error ? err.message : 'Invio reset password fallito');
                        }
                      }}
                      className="rounded border border-sky-500/40 bg-sky-500/10 px-2 py-0.5 text-[10px] font-semibold text-sky-300 hover:bg-sky-500/20"
                    >
                      {t('gov.sendPasswordReset')}
                    </button>
                  )}
                  {((u.passkey_count ?? 0) > 0 || u.email_otp_enabled) &&
                    typeof api.adminResetUserMfa === 'function' && (
                      <button
                        type="button"
                        aria-label={`Reset 2FA ${u.email}`}
                        onClick={async () => {
                          try {
                            await api.adminResetUserMfa(u.id);
                            await onRefresh();
                            onNotify(`2FA reimpostata per ${u.email}`);
                          } catch (err) {
                            onNotify(err instanceof Error ? err.message : 'Reset 2FA fallito');
                          }
                        }}
                        className="rounded border border-amber-500/40 bg-amber-500/10 px-2 py-0.5 text-[10px] font-semibold text-amber-300 hover:bg-amber-500/20"
                      >
                        Reset 2FA
                      </button>
                    )}
                  {u.role !== 'super_admin' && roles.length > 0 ? (
                    <select
                      aria-label={`Ruolo utente ${u.email}`}
                      value={u.role_id || roles.find((r) => r.slug === u.role)?.id || ''}
                      onChange={async (e) => {
                        const chosen = roles.find((r) => r.id === e.target.value);
                        if (!chosen) return;
                        await api.updateUser(u.id, { role: chosen.slug, role_id: chosen.id });
                        await onRefresh();
                        onNotify(`Ruolo aggiornato a ${chosen.name}`);
                      }}
                      className="rounded border border-slate-700 bg-slate-950 px-2 py-0.5 text-[11px] text-white"
                    >
                      {roles.map((r) => (
                        <option key={r.id} value={r.id}>
                          {r.name}
                        </option>
                      ))}
                    </select>
                  ) : (
                    <span className="rounded bg-indigo-500/20 px-2 py-0.5 text-indigo-300">
                      {u.role}
                    </span>
                  )}
                  {u.role !== 'super_admin' && (
                    <button
                      type="button"
                      aria-label={`Elimina utente ${u.email}`}
                      onClick={async () => {
                        await api.deleteUser(u.id);
                        await onRefresh();
                      }}
                      className="text-slate-500 hover:text-rose-400"
                    >
                      <Trash2 className="w-3.5 h-3.5" />
                    </button>
                  )}
                </div>
              </div>
            ))}
          </div>
        </form>

        {/* Roles Matrix & Webhooks */}
        <div className="space-y-4">
          <div className="rounded-xl border border-slate-800 bg-slate-900/70 p-4 space-y-2">
            <h3 className="text-sm font-semibold text-white">{t('gov.roles')}</h3>
            {(() => {
              const permCatalog =
                allPermissions && allPermissions.length > 0
                  ? allPermissions
                  : Array.from(
                      new Set(
                        roles
                          .flatMap((x) => x.permissions)
                          .filter((p) => p !== '*')
                          .concat(['devices.preview', 'devices.stream'])
                      )
                    );
              const permLabel = (p: string) =>
                p === 'devices.preview'
                  ? 'Anteprima Schermo (devices.preview)'
                  : p === 'devices.stream'
                  ? 'Streaming Live (devices.stream)'
                  : p === 'system.update'
                  ? 'Aggiornamento Server (system.update)'
                  : p;
              return (
                <div className="space-y-3">
                  {roles.map((r) => {
                    const isSuper = r.slug === 'super_admin' || r.permissions.includes('*');
                    return (
                      <div key={r.id} className="rounded-lg bg-slate-950/70 p-2.5 text-xs space-y-2">
                        <div className="flex items-center justify-between gap-2">
                          <div className="font-semibold text-white">{r.name}</div>
                          {!r.is_system && !isSuper && (
                            <button
                              type="button"
                              aria-label={`Elimina ruolo ${r.name}`}
                              onClick={async () => {
                                await api.deleteRole(r.id);
                                await onRefresh();
                                onNotify(`Ruolo "${r.name}" eliminato`);
                              }}
                              className="text-slate-400 hover:text-rose-400"
                            >
                              <Trash2 className="w-3.5 h-3.5" />
                            </button>
                          )}
                        </div>
                        {isSuper ? (
                          <div className="text-slate-400 font-mono text-[11px]">* (accesso completo)</div>
                        ) : (
                          <>
                          <div className="flex flex-wrap gap-1.5">
                            {permCatalog.map((perm) => {
                              const enabled = r.permissions.includes(perm);
                              return (
                                <button
                                  key={perm}
                                  type="button"
                                  aria-label={`${r.slug}:${perm}`}
                                  onClick={async () => {
                                    const next = enabled
                                      ? r.permissions.filter((x) => x !== perm)
                                      : [...r.permissions, perm];
                                    await api.updateRole(r.id, {
                                      name: r.name,
                                      permissions: next,
                                    });
                                    await onRefresh();
                                    onNotify(`Permesso ${perm} ${enabled ? 'rimosso' : 'assegnato'} a ${r.name}`);
                                  }}
                                  className={`rounded-full px-2 py-0.5 text-[10px] font-medium border ${
                                    enabled
                                      ? 'bg-indigo-500/20 text-indigo-200 border-indigo-500/40'
                                      : 'bg-slate-900 text-slate-500 border-slate-800'
                                  }`}
                                >
                                  {permLabel(perm)}
                                </button>
                              );
                            })}
                          </div>
                          {groups.length > 0 && (
                            <div className="flex flex-wrap items-center gap-1.5 pt-1 border-t border-slate-800/70">
                              <span className="text-[10px] text-slate-400">Scope gruppi:</span>
                              <button
                                type="button"
                                onClick={async () => {
                                  await api.updateRole(r.id, {
                                    name: r.name,
                                    permissions: r.permissions,
                                    allowed_group_ids: [],
                                  });
                                  await onRefresh();
                                  onNotify(`Scope gruppi reimpostato a tutti per ${r.name}`);
                                }}
                                className={`rounded-full px-2 py-0.5 text-[10px] border ${
                                  !(r.allowed_group_ids && r.allowed_group_ids.length > 0)
                                    ? 'bg-emerald-500/20 text-emerald-200 border-emerald-500/40'
                                    : 'bg-slate-900 text-slate-500 border-slate-800'
                                }`}
                              >
                                Tutti
                              </button>
                              {groups.map((g) => {
                                const curGroups = r.allowed_group_ids ?? [];
                                const inScope = curGroups.includes(g.id);
                                return (
                                  <button
                                    key={g.id}
                                    type="button"
                                    aria-label={`${r.slug}:group:${g.id}`}
                                    onClick={async () => {
                                      const next = inScope
                                        ? curGroups.filter((id) => id !== g.id)
                                        : [...curGroups, g.id];
                                      await api.updateRole(r.id, {
                                        name: r.name,
                                        permissions: r.permissions,
                                        allowed_group_ids: next,
                                      });
                                      await onRefresh();
                                      onNotify(`Scope gruppo ${g.name} aggiornato per ${r.name}`);
                                    }}
                                    className={`rounded-full px-2 py-0.5 text-[10px] border ${
                                      inScope
                                        ? 'bg-sky-500/20 text-sky-200 border-sky-500/40'
                                        : 'bg-slate-900 text-slate-500 border-slate-800'
                                    }`}
                                  >
                                    {g.name}
                                  </button>
                                );
                              })}
                            </div>
                          )}
                          </>
                        )}
                      </div>
                    );
                  })}

                  <div className="rounded-lg border border-slate-800 bg-slate-950/50 p-3 space-y-2 text-xs">
                    <div className="font-semibold text-white">Nuovo Ruolo Personalizzato</div>
                    <div className="flex gap-2">
                      <input
                        type="text"
                        aria-label="Nome nuovo ruolo"
                        placeholder="Es. Direttore Filiale"
                        value={newRoleName}
                        onChange={(e) => setNewRoleName(e.target.value)}
                        className="flex-1 rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-white"
                      />
                      <button
                        type="button"
                        disabled={!newRoleName.trim()}
                        onClick={async () => {
                          await api.createRole({
                            name: newRoleName.trim(),
                            permissions: newRolePerms,
                            allowed_group_ids: newRoleGroups,
                          });
                          setNewRoleName('');
                          setNewRoleGroups([]);
                          await onRefresh();
                          onNotify('Ruolo personalizzato creato');
                        }}
                        className="rounded-lg bg-indigo-600 hover:bg-indigo-500 disabled:opacity-40 px-3 py-1.5 font-semibold text-white shrink-0"
                      >
                        Crea Ruolo
                      </button>
                    </div>
                    <div className="flex flex-wrap gap-1.5">
                      {permCatalog.map((perm) => {
                        const checked = newRolePerms.includes(perm);
                        return (
                          <button
                            key={perm}
                            type="button"
                            onClick={() =>
                              setNewRolePerms((prev) =>
                                checked ? prev.filter((x) => x !== perm) : [...prev, perm]
                              )
                            }
                            className={`rounded-full px-2 py-0.5 text-[10px] border ${
                              checked
                                ? 'bg-blue-600/20 text-blue-300 border-blue-500/40'
                                : 'bg-slate-900 text-slate-400 border-slate-800'
                            }`}
                          >
                            {permLabel(perm)}
                          </button>
                        );
                      })}
                    </div>
                    {groups.length > 0 && (
                      <div className="flex flex-wrap items-center gap-1.5 pt-1">
                        <span className="text-[10px] text-slate-400">Limita a gruppi:</span>
                        {groups.map((g) => {
                          const checked = newRoleGroups.includes(g.id);
                          return (
                            <button
                              key={g.id}
                              type="button"
                              aria-label={`newrole:group:${g.name}`}
                              onClick={() =>
                                setNewRoleGroups((prev) =>
                                  checked ? prev.filter((id) => id !== g.id) : [...prev, g.id]
                                )
                              }
                              className={`rounded-full px-2 py-0.5 text-[10px] border ${
                                checked
                                  ? 'bg-sky-500/20 text-sky-200 border-sky-500/40'
                                  : 'bg-slate-900 text-slate-400 border-slate-800'
                              }`}
                            >
                              {g.name}
                            </button>
                          );
                        })}
                      </div>
                    )}
                  </div>
                </div>
              );
            })()}
          </div>

          <div className="rounded-xl border border-slate-800 bg-slate-900/70 p-4 space-y-3">
            <h3 className="text-sm font-semibold text-white flex items-center gap-2">
              <Bell className="w-4 h-4 text-amber-400" />
              {t('gov.webhooks')}
            </h3>
            <p className="text-[11px] text-slate-400">
              Formattazione automatica per Slack, Microsoft Teams, Discord e Telegram (usa{' '}
              <span className="font-mono text-slate-300">?chat_id=&lt;ID&gt;</span> su URL Bot API).
            </p>
            <div className="flex gap-2 text-xs">
              <input
                aria-label="Nome webhook"
                placeholder="Nome (es. Slack)"
                value={hookName}
                onChange={(e) => setHookName(e.target.value)}
                className="w-32 rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-white"
              />
              <input
                aria-label="URL webhook"
                placeholder="https://hooks.slack.com/..."
                value={hookUrl}
                onChange={(e) => setHookUrl(e.target.value)}
                className="flex-1 rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-white"
              />
              <input
                aria-label="HMAC Secret webhook"
                type="password"
                placeholder="HMAC-SHA256 secret (opz.)"
                value={hookSecret}
                onChange={(e) => setHookSecret(e.target.value)}
                className="w-44 rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-white"
              />
              <button
                type="button"
                aria-label="Aggiungi webhook"
                onClick={async () => {
                  if (!hookUrl) return;
                  const chosen = hookEvents.length > 0 ? hookEvents : ['approval', 'tamper'];
                  await api.createWebhook({
                    name: hookName || 'Webhook',
                    url: hookUrl,
                    events: chosen,
                    secret: hookSecret.trim() || undefined,
                  });
                  setHookName('');
                  setHookUrl('');
                  setHookSecret('');
                  await onRefresh();
                  onNotify('Canale notifica salvato');
                }}
                className="rounded-lg bg-indigo-600 px-3 py-1.5 font-semibold text-white"
              >
                +
              </button>
            </div>
            <div className="flex flex-wrap gap-1.5">
              {WEBHOOK_EVENT_OPTIONS.map((evOpt) => {
                const selected = hookEvents.includes(evOpt.id);
                return (
                  <button
                    key={evOpt.id}
                    type="button"
                    onClick={() =>
                      setHookEvents((prev) =>
                        selected ? prev.filter((x) => x !== evOpt.id) : [...prev, evOpt.id]
                      )
                    }
                    className={`rounded-full px-2 py-0.5 text-[10px] font-semibold border ${
                      selected
                        ? 'bg-indigo-600/20 text-indigo-300 border-indigo-500/40'
                        : 'bg-slate-950 text-slate-400 border-slate-800'
                    }`}
                  >
                    {evOpt.label}
                  </button>
                );
              })}
            </div>
            <div className="pt-3 border-t border-slate-800 space-y-2 text-xs">
              <div className="font-semibold text-slate-200">
                Retention Media Archiviati (Garbage Collection CAS)
              </div>
              <div className="flex items-center gap-2">
                <input
                  aria-label="Retention Media Archiviati giorni"
                  type="number"
                  min={1}
                  max={3650}
                  value={retentionDaysDraft}
                  onChange={(e) => setRetentionDaysDraft(Number(e.target.value))}
                  className="w-28 rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-white font-mono"
                />
                <span className="text-slate-400">giorni prima della rimozione CAS</span>
                <button
                  type="button"
                  disabled={savingRetention}
                  onClick={async () => {
                    setSavingRetention(true);
                    try {
                      await api.updateWorkspace({ retention_days: Math.max(1, Number(retentionDaysDraft) || 30) });
                      await onRefresh();
                      onNotify(`Retention media impostata a ${Math.max(1, Number(retentionDaysDraft) || 30)} giorni`);
                    } catch (err) {
                      onNotify(err instanceof Error ? err.message : 'Errore aggiornamento retention');
                    } finally {
                      setSavingRetention(false);
                    }
                  }}
                  className="ml-auto rounded-lg bg-indigo-600 hover:bg-indigo-500 disabled:opacity-50 px-3 py-1.5 font-semibold text-white"
                >
                  {savingRetention ? 'Salvataggio...' : 'Salva Retention'}
                </button>
              </div>
            </div>
            {webhooks.map((w) => (
              <div key={w.id} className="flex items-center justify-between gap-2 text-xs bg-slate-950/70 px-3 py-2 rounded">
                <div className="min-w-0 space-y-0.5">
                  <div className="flex items-center gap-1.5">
                    <span className="text-slate-200 font-semibold truncate">
                      {w.name}: {w.url}
                    </span>
                    <span className="rounded-full bg-amber-500/15 border border-amber-500/30 px-2 py-0.5 text-[10px] font-semibold text-amber-300 shrink-0">
                      {detectWebhookChannelLabel(w.url)}
                    </span>
                  </div>
                  {Array.isArray(w.events) && w.events.length > 0 && (
                    <div className="text-[10px] text-slate-400">Eventi: {w.events.join(', ')}</div>
                  )}
                </div>
                <div className="flex items-center gap-1.5 shrink-0">
                  <button
                    type="button"
                    onClick={async () => {
                      try {
                        const res = await api.testWebhook(w.id);
                        onNotify(`Test ${res.channel} completato (HTTP ${res.http_status})`);
                      } catch (err) {
                        onNotify(err instanceof Error ? err.message : 'Test webhook fallito');
                      }
                    }}
                    className="inline-flex items-center gap-1 rounded bg-sky-600/20 border border-sky-500/40 px-2 py-0.5 text-[11px] font-semibold text-sky-300 hover:bg-sky-600/30"
                  >
                    <Play className="w-3 h-3" /> Test
                  </button>
                  <button
                    type="button"
                    onClick={async () => {
                      await api.deleteWebhook(w.id);
                      await onRefresh();
                    }}
                    className="text-rose-400"
                    title="Elimina webhook"
                  >
                    <Trash2 className="w-3.5 h-3.5" />
                  </button>
                </div>
              </div>
            ))}
          </div>

          <div className="rounded-xl border border-slate-800 bg-slate-900/70 p-4 space-y-3">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <h3 className="text-sm font-semibold text-white flex items-center gap-2">
                <Shield className="w-4 h-4 text-indigo-400" />
                {t('gov.authPolicyTitle')}
              </h3>
              <span
                className={`rounded-full px-2 py-0.5 text-[10px] font-semibold border ${
                  authPolicy.smtp_configured || (smtpCfg.enabled && smtpCfg.host && smtpCfg.from_addr)
                    ? 'border-emerald-500/40 bg-emerald-500/15 text-emerald-300'
                    : 'border-amber-500/40 bg-amber-500/10 text-amber-300'
                }`}
              >
                {authPolicy.smtp_configured || (smtpCfg.enabled && smtpCfg.host && smtpCfg.from_addr)
                  ? 'SMTP OK'
                  : 'SMTP non configurato'}
              </span>
            </div>
            <p className="text-[11px] text-slate-400">{t('gov.authPolicySubtitle')}</p>
            <div className="space-y-2.5 text-xs">
              <label className="flex items-start gap-2 text-slate-200 cursor-pointer">
                <input
                  type="checkbox"
                  aria-label={t('gov.allowPasswordReset')}
                  checked={authPolicy.allow_password_reset}
                  onChange={(e) =>
                    setAuthPolicy((prev) => ({ ...prev, allow_password_reset: e.target.checked }))
                  }
                  className="mt-0.5"
                />
                <span>{t('gov.allowPasswordReset')}</span>
              </label>
              <label className="flex items-start gap-2 text-slate-200 cursor-pointer">
                <input
                  type="checkbox"
                  aria-label={t('gov.allowUserRegistration')}
                  checked={authPolicy.allow_user_registration}
                  onChange={(e) =>
                    setAuthPolicy((prev) => ({ ...prev, allow_user_registration: e.target.checked }))
                  }
                  className="mt-0.5"
                />
                <span>{t('gov.allowUserRegistration')}</span>
              </label>
              <label className="flex items-start gap-2 text-slate-200 cursor-pointer">
                <input
                  type="checkbox"
                  aria-label={t('gov.requireUserApproval')}
                  checked={Boolean(authPolicy.require_user_approval)}
                  onChange={(e) =>
                    setAuthPolicy((prev) => ({ ...prev, require_user_approval: e.target.checked }))
                  }
                  className="mt-0.5"
                />
                <span>{t('gov.requireUserApproval')}</span>
              </label>
              <div className="grid grid-cols-1 sm:grid-cols-2 gap-2 pt-1">
                <div className="space-y-1">
                  <label
                    htmlFor="gov-registration-notify-mode"
                    className="block text-slate-300 text-[11px]"
                  >
                    {t('gov.registrationNotifyMode')}
                  </label>
                  <select
                    id="gov-registration-notify-mode"
                    aria-label={t('gov.registrationNotifyMode')}
                    value={authPolicy.registration_notify_mode || 'admins'}
                    onChange={(e) =>
                      setAuthPolicy((prev) => ({
                        ...prev,
                        registration_notify_mode: e.target.value as
                          | 'none'
                          | 'admins'
                          | 'custom'
                          | 'admins_and_custom',
                      }))
                    }
                    className="w-full rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-xs text-white"
                  >
                    <option value="none">{t('gov.notifyModeNone')}</option>
                    <option value="admins">{t('gov.notifyModeAdmins')}</option>
                    <option value="custom">{t('gov.notifyModeCustom')}</option>
                    <option value="admins_and_custom">{t('gov.notifyModeAdminsAndCustom')}</option>
                  </select>
                </div>
                {(authPolicy.registration_notify_mode === 'custom' ||
                  authPolicy.registration_notify_mode === 'admins_and_custom') && (
                  <div className="space-y-1">
                    <label
                      htmlFor="gov-registration-notify-emails"
                      className="block text-slate-300 text-[11px]"
                    >
                      {t('gov.registrationNotifyEmails')}
                    </label>
                    <input
                      id="gov-registration-notify-emails"
                      type="text"
                      aria-label={t('gov.registrationNotifyEmails')}
                      placeholder="admin@azienda.it, security@azienda.it"
                      value={authPolicy.registration_notify_emails || ''}
                      onChange={(e) =>
                        setAuthPolicy((prev) => ({
                          ...prev,
                          registration_notify_emails: e.target.value,
                        }))
                      }
                      className="w-full rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-xs text-white"
                    />
                  </div>
                )}
              </div>
              <div className="flex flex-wrap items-center gap-2 pt-1">
                <label
                  htmlFor="gov-registration-default-role"
                  className="text-slate-300 text-[11px]"
                >
                  {t('gov.registrationDefaultRole')}
                </label>
                <select
                  id="gov-registration-default-role"
                  aria-label={t('gov.registrationDefaultRole')}
                  value={authPolicy.registration_default_role}
                  onChange={(e) =>
                    setAuthPolicy((prev) => ({
                      ...prev,
                      registration_default_role: e.target.value === 'editor' ? 'editor' : 'viewer',
                    }))
                  }
                  className="rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1 text-xs text-white"
                >
                  <option value="viewer">{t('gov.roleViewer')}</option>
                  <option value="editor">{t('gov.roleEditor')}</option>
                </select>
                <button
                  type="button"
                  disabled={savingAuthPolicy}
                  onClick={async () => {
                    setSavingAuthPolicy(true);
                    try {
                      const saved = await api.updateWorkspaceAuthPolicy({
                        allow_password_reset: authPolicy.allow_password_reset,
                        allow_user_registration: authPolicy.allow_user_registration,
                        registration_default_role: authPolicy.registration_default_role,
                        require_user_approval: Boolean(authPolicy.require_user_approval),
                        registration_notify_mode: authPolicy.registration_notify_mode || 'admins',
                        registration_notify_emails: authPolicy.registration_notify_emails || '',
                      });
                      setAuthPolicy(saved);
                      onNotify(t('gov.authPolicySaved'));
                    } catch (err) {
                      onNotify(err instanceof Error ? err.message : 'Errore salvataggio policy auth');
                    } finally {
                      setSavingAuthPolicy(false);
                    }
                  }}
                  className="ml-auto rounded-lg bg-indigo-600 hover:bg-indigo-500 disabled:opacity-50 px-3 py-1.5 font-semibold text-white"
                >
                  {savingAuthPolicy ? '...' : t('gov.authPolicySave')}
                </button>
              </div>
            </div>
          </div>

          <div className="rounded-xl border border-slate-800 bg-slate-900/70 p-4 space-y-3">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <h3 className="text-sm font-semibold text-white flex items-center gap-2">
                <Mail className="w-4 h-4 text-sky-400" />
                Notifiche Email &amp; OTP Sicurezza (SMTP)
              </h3>
              <span
                className={`rounded-full px-2 py-0.5 text-[10px] font-semibold border ${
                  smtpCfg.enabled && smtpCfg.host && smtpCfg.from_addr
                    ? 'border-emerald-500/40 bg-emerald-500/15 text-emerald-300'
                    : 'border-slate-700 bg-slate-950 text-slate-400'
                }`}
              >
                {smtpCfg.enabled && smtpCfg.host && smtpCfg.from_addr
                  ? 'Pronto per OTP Email & Notifiche'
                  : 'SMTP disattivato'}
              </span>
            </div>
            <div className="grid grid-cols-1 sm:grid-cols-2 gap-2 text-xs">
              <input
                aria-label="Host SMTP"
                placeholder="Host SMTP (es. smtp.azienda.it)"
                value={smtpCfg.host}
                onChange={(e) => setSmtpCfg({ ...smtpCfg, host: e.target.value })}
                className="rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-white"
              />
              <input
                aria-label="Porta SMTP"
                placeholder="Porta (587)"
                value={smtpCfg.port}
                onChange={(e) => setSmtpCfg({ ...smtpCfg, port: e.target.value })}
                className="rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-white"
              />
              <input
                aria-label="Utente SMTP"
                placeholder="Utente SMTP (opzionale)"
                value={smtpCfg.username}
                onChange={(e) => setSmtpCfg({ ...smtpCfg, username: e.target.value })}
                className="rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-white"
              />
              <input
                type="password"
                aria-label="Password SMTP"
                placeholder={
                  smtpCfg.password_set ? 'Password salvata (lascia vuoto per mantenere)' : 'Password SMTP'
                }
                value={smtpPassword}
                onChange={(e) => setSmtpPassword(e.target.value)}
                className="rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-white"
              />
              <input
                aria-label="Mittente SMTP"
                placeholder="Mittente (noreply@azienda.it)"
                value={smtpCfg.from_addr}
                onChange={(e) => setSmtpCfg({ ...smtpCfg, from_addr: e.target.value })}
                className="rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-white"
              />
              <input
                aria-label="Destinatari SMTP"
                placeholder="Destinatari CSV (vuoto = revisori)"
                value={smtpCfg.to_addrs}
                onChange={(e) => setSmtpCfg({ ...smtpCfg, to_addrs: e.target.value })}
                className="rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-white"
              />
            </div>
            <label className="flex items-center gap-2 text-xs text-slate-300">
              <input
                type="checkbox"
                checked={smtpCfg.enabled}
                onChange={(e) => setSmtpCfg({ ...smtpCfg, enabled: e.target.checked })}
              />
              Abilita server SMTP per notifiche (approvazioni, tamper, offline, CAP) e OTP via Email (2FA)
            </label>
            <div className="flex flex-wrap items-center gap-2 text-xs">
              <button
                type="button"
                onClick={async () => {
                  try {
                    const saved = await api.updateSmtpConfig({
                      host: smtpCfg.host,
                      port: smtpCfg.port,
                      username: smtpCfg.username,
                      password: smtpPassword || undefined,
                      from_addr: smtpCfg.from_addr,
                      to_addrs: smtpCfg.to_addrs,
                      enabled: smtpCfg.enabled,
                    });
                    setSmtpCfg(saved);
                    setSmtpPassword('');
                    onNotify('Configurazione SMTP salvata');
                  } catch (err) {
                    onNotify(err instanceof Error ? err.message : 'Errore salvataggio SMTP');
                  }
                }}
                className="rounded-lg bg-indigo-600 hover:bg-indigo-500 px-3 py-1.5 font-semibold text-white"
              >
                Salva SMTP
              </button>
              <input
                aria-label="Email destinatario test SMTP"
                placeholder="Destinatario test (opz.)"
                value={smtpTestTo}
                onChange={(e) => setSmtpTestTo(e.target.value)}
                className="rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-white"
              />
              <button
                type="button"
                onClick={async () => {
                  try {
                    const res = await api.testSmtpConfig(smtpTestTo.trim() ? { to: smtpTestTo.trim() } : {});
                    onNotify(`Email test SMTP inviata a ${res.to}`);
                  } catch (err) {
                    onNotify(err instanceof Error ? err.message : 'Test SMTP fallito');
                  }
                }}
                className="inline-flex items-center gap-1 rounded-lg bg-sky-600/20 border border-sky-500/40 px-3 py-1.5 font-semibold text-sky-300 hover:bg-sky-600/30"
              >
                <Play className="w-3 h-3" /> Prova SMTP
              </button>
            </div>
          </div>

          <div className="rounded-xl border border-slate-800 bg-slate-900/70 p-4 space-y-3">
            <div className="flex items-center justify-between gap-2">
              <h3 className="text-sm font-semibold text-white flex items-center gap-2">
                <KeyRound className="w-4 h-4 text-emerald-400" />
                {t('gov.pqcTitle')}
              </h3>
              <button
                type="button"
                disabled={rotatingKeys}
                onClick={async () => {
                  setRotatingKeys(true);
                  try {
                    const res = await api.rotateWorkspaceKeys();
                    const fresh = await api.getPQCStatus().catch(() => null);
                    if (fresh) setPqcStatus(fresh);
                    await onRefresh();
                    onNotify(`${t('gov.pqcRotated')}: ${res.server_key_id}`);
                  } catch (err) {
                    onNotify(err instanceof Error ? err.message : 'Key rotation failed');
                  } finally {
                    setRotatingKeys(false);
                  }
                }}
                className="rounded-lg bg-emerald-600 hover:bg-emerald-500 disabled:opacity-50 px-3 py-1.5 text-xs font-semibold text-white"
              >
                {rotatingKeys ? '...' : t('gov.pqcRotateBtn')}
              </button>
            </div>
            {pqcStatus && (
              <div className="grid grid-cols-2 sm:grid-cols-4 gap-2 text-xs">
                <div className="rounded-lg border border-slate-800 bg-slate-950/60 p-2.5">
                  <div className="text-[10px] text-slate-400">TLS KEM</div>
                  <div className="font-mono text-emerald-300 font-semibold">{pqcStatus.preferred_tls_kem}</div>
                </div>
                <div className="rounded-lg border border-slate-800 bg-slate-950/60 p-2.5">
                  <div className="text-[10px] text-slate-400">Key ID</div>
                  <div className="font-mono text-white truncate">{pqcStatus.server_key_id}</div>
                </div>
                <div className="rounded-lg border border-slate-800 bg-slate-950/60 p-2.5">
                  <div className="text-[10px] text-slate-400">Player PQC v2</div>
                  <div className="font-mono text-sky-300 font-semibold">
                    {pqcStatus.hybrid_v2_devices} PQC / {pqcStatus.legacy_v1_devices} v1
                  </div>
                </div>
                <div className="rounded-lg border border-slate-800 bg-slate-950/60 p-2.5">
                  <div className="text-[10px] text-slate-400">Envelope Seq</div>
                  <div className="font-mono text-white">#{pqcStatus.envelope_seq}</div>
                </div>
              </div>
            )}
            {pqcStatus && (pqcStatus.pqc_ffi_missing_count ?? 0) > 0 && (
              <div className="rounded-lg border border-amber-500/40 bg-amber-950/30 p-3 text-xs text-amber-200 space-y-1.5">
                <div className="flex items-center gap-2 font-semibold text-amber-300">
                  <AlertTriangle className="w-4 h-4 shrink-0" />
                  <span>
                    {pqcStatus.warnings?.[0] ??
                      `${pqcStatus.pqc_ffi_missing_count} player senza libreria PQC nativa (pqc_ffi_available=false)`}
                  </span>
                </div>
                {pqcStatus.pqc_ffi_missing_devices && pqcStatus.pqc_ffi_missing_devices.length > 0 && (
                  <div className="flex flex-wrap gap-1.5 pt-0.5">
                    {pqcStatus.pqc_ffi_missing_devices.map((dev) => (
                      <span
                        key={dev.id}
                        className="inline-flex items-center gap-1 rounded bg-amber-900/40 border border-amber-500/30 px-2 py-0.5 font-mono text-[11px] text-amber-100"
                      >
                        {dev.name || dev.id} ({dev.os_type || 'unknown'}
                        {dev.app_version ? ` v${dev.app_version}` : ''})
                      </span>
                    ))}
                  </div>
                )}
              </div>
            )}
          </div>
        </div>
      </div>
    </div>
  );
};
