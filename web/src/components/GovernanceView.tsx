import React, { useState } from 'react';
import { Bell, CheckCircle, Shield, Trash2, UserPlus, XCircle } from 'lucide-react';
import { api } from '../api';
import { useI18n } from '../i18n';
import type { ApprovalRequest, NotificationWebhook, Role, User } from '../types';

interface GovernanceViewProps {
  roles: Role[];
  allPermissions?: string[];
  users: User[];
  approvals: ApprovalRequest[];
  webhooks: NotificationWebhook[];
  onRefresh: () => Promise<void>;
  onNotify: (msg: string) => void;
}

export const GovernanceView: React.FC<GovernanceViewProps> = ({
  roles,
  allPermissions,
  users,
  approvals,
  webhooks,
  onRefresh,
  onNotify,
}) => {
  const { t } = useI18n();
  const [email, setEmail] = useState('');
  const [name, setName] = useState('');
  const [password, setPassword] = useState('');
  const [roleSlug, setRoleSlug] = useState('editor');

  const [hookName, setHookName] = useState('');
  const [hookUrl, setHookUrl] = useState('');
  const [comments, setComments] = useState<Record<string, string>>({});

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
                    <span className="rounded-full bg-slate-800 px-2.5 py-0.5 text-[11px] font-semibold text-amber-300">
                      {ar.status} ({approvedVotes}/{ar.required_approvals})
                    </span>
                  </div>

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
                          onClick={() => handleReview(ar.id, 'rejected')}
                          className="inline-flex items-center gap-1 rounded-lg bg-rose-600/20 hover:bg-rose-600/30 border border-rose-500/40 px-3 py-1.5 text-xs font-semibold text-rose-300"
                        >
                          <XCircle className="w-3.5 h-3.5" /> Rifiuta
                        </button>
                      </div>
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
              type="text"
              required
              placeholder="Nome"
              value={name}
              onChange={(e) => setName(e.target.value)}
              className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-white"
            />
            <input
              type="email"
              required
              placeholder="Email"
              value={email}
              onChange={(e) => setEmail(e.target.value)}
              className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-white"
            />
            <input
              type="password"
              required
              minLength={8}
              placeholder="Password (>=8)"
              value={password}
              onChange={(e) => setPassword(e.target.value)}
              className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-white"
            />
            <select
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
                <div>
                  <span className="font-semibold text-white">{u.name || u.email}</span>
                  <span className="ml-2 text-slate-400">{u.email}</span>
                </div>
                <div className="flex items-center gap-2">
                  <span className="rounded bg-indigo-500/20 px-2 py-0.5 text-indigo-300">
                    {u.role}
                  </span>
                  {u.role !== 'super_admin' && (
                    <button
                      type="button"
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
                  : p;
              return roles.map((r) => {
                const isSuper = r.slug === 'super_admin' || r.permissions.includes('*');
                return (
                  <div key={r.id} className="rounded-lg bg-slate-950/70 p-2.5 text-xs space-y-2">
                    <div className="font-semibold text-white">{r.name}</div>
                    {isSuper ? (
                      <div className="text-slate-400 font-mono text-[11px]">* (accesso completo)</div>
                    ) : (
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
                                await api.updateRole(r.id, { name: r.name, permissions: next });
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
                    )}
                  </div>
                );
              });
            })()}
          </div>

          <div className="rounded-xl border border-slate-800 bg-slate-900/70 p-4 space-y-3">
            <h3 className="text-sm font-semibold text-white flex items-center gap-2">
              <Bell className="w-4 h-4 text-amber-400" />
              {t('gov.webhooks')}
            </h3>
            <div className="flex gap-2 text-xs">
              <input
                placeholder="Nome (es. Slack)"
                value={hookName}
                onChange={(e) => setHookName(e.target.value)}
                className="w-32 rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-white"
              />
              <input
                placeholder="https://hooks.slack.com/..."
                value={hookUrl}
                onChange={(e) => setHookUrl(e.target.value)}
                className="flex-1 rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-white"
              />
              <button
                onClick={async () => {
                  if (!hookUrl) return;
                  await api.createWebhook({ name: hookName || 'Webhook', url: hookUrl, events: ['approval', 'tamper'] });
                  setHookName('');
                  setHookUrl('');
                  await onRefresh();
                }}
                className="rounded-lg bg-indigo-600 px-3 py-1.5 font-semibold text-white"
              >
                +
              </button>
            </div>
            {webhooks.map((w) => (
              <div key={w.id} className="flex items-center justify-between text-xs bg-slate-950/70 px-3 py-1.5 rounded">
                <span className="text-slate-200 truncate">{w.name}: {w.url}</span>
                <button
                  onClick={async () => {
                    await api.deleteWebhook(w.id);
                    await onRefresh();
                  }}
                  className="text-rose-400"
                >
                  <Trash2 className="w-3.5 h-3.5" />
                </button>
              </div>
            ))}
          </div>
        </div>
      </div>
    </div>
  );
};
