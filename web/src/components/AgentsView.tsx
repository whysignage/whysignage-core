import React, { useCallback, useEffect, useMemo, useState } from 'react';
import {
  Activity,
  AlertTriangle,
  Bot,
  Check,
  ChevronDown,
  ChevronRight,
  Copy,
  Edit3,
  GitCommit,
  KeyRound,
  Lock,
  Plus,
  RefreshCw,
  RotateCcw,
  ShieldAlert,
  ShieldCheck,
  Trash2,
  Unlock,
  X,
} from 'lucide-react';
import { api } from '../api';
import { useI18n } from '../i18n';
import type {
  AgentActionLog,
  AgentAutonomyMode,
  AgentChangeSet,
  AgentIdentity,
  AgentSimulation,
  CreateAgentResponse,
  DeviceGroup,
} from '../types';
import { ModalDialog } from './ModalDialog';

interface AgentsViewProps {
  groups: DeviceGroup[];
  refreshSignal?: number;
  onRefresh: () => Promise<void> | void;
  onNotify: (msg: string) => void;
}

const ALL_AGENT_SCOPES = [
  'read:devices',
  'read:capabilities',
  'read:schedules',
  'read:plugins',
  'read:analytics',
  'draft:slides',
  'draft:playlists',
  'draft:media',
  'draft:plugins',
  'palinsesto:read',
  'palinsesto:simulate',
  'palinsesto:stage',
  'palinsesto:write',
  'palinsesto:publish',
  'palinsesto:rollback',
];

const DEFAULT_AGENT_FORM = {
  name: '',
  description: '',
  autonomy_mode: 'approval_required' as AgentAutonomyMode,
  publish_mode: 'draft_only' as 'draft_only' | 'auto_publish',
  scopes: ['read:devices', 'read:capabilities', 'draft:playlists', 'draft:slides', 'palinsesto:read', 'palinsesto:simulate', 'palinsesto:stage', 'palinsesto:write'],
  allowed_group_ids: [] as string[],
  allowed_tag_expr: '',
  allowed_device_tags_csv: '',
  allowed_plugins_csv: '',
  allowed_template_ids_csv: '',
  max_affected_devices: 10,
  rate_limit_rpm: 60,
  max_mutations_per_hour: 15,
  daily_mutation_quota: 50,
  require_signature: false,
  expires_at: '',
};

const AUTONOMY_BADGE: Record<string, string> = {
  read_only: 'border-slate-600/60 bg-slate-800/80 text-slate-200',
  approval_required: 'border-amber-500/40 bg-amber-500/15 text-amber-200',
  autonomous_guarded: 'border-emerald-500/40 bg-emerald-500/15 text-emerald-200',
};

const STATUS_BADGE: Record<string, string> = {
  staged: 'border-sky-500/40 bg-sky-500/15 text-sky-200',
  pending_approval: 'border-amber-500/40 bg-amber-500/15 text-amber-200',
  committed: 'border-emerald-500/40 bg-emerald-500/15 text-emerald-200',
  rolled_back: 'border-violet-500/40 bg-violet-500/15 text-violet-200',
  rejected: 'border-rose-500/40 bg-rose-500/15 text-rose-200',
  failed: 'border-rose-500/40 bg-rose-500/15 text-rose-200',
};

const DECISION_BADGE: Record<string, string> = {
  allowed: 'border-emerald-500/40 bg-emerald-500/15 text-emerald-200',
  pending_approval: 'border-amber-500/40 bg-amber-500/15 text-amber-200',
  denied: 'border-rose-500/40 bg-rose-500/15 text-rose-200',
  error: 'border-rose-500/40 bg-rose-500/15 text-rose-200',
};

export const AgentsView: React.FC<AgentsViewProps> = ({
  groups,
  refreshSignal = 0,
  onRefresh,
  onNotify,
}) => {
  const { t } = useI18n();
  const [subTab, setSubTab] = useState<'identities' | 'changesets' | 'logs'>('identities');
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState('');
  const [agents, setAgents] = useState<AgentIdentity[]>([]);
  const [agentsFrozen, setAgentsFrozen] = useState(false);
  const [endpoints, setEndpoints] = useState({
    mcp_url: '',
    a2a_url: '',
    agent_card_url: '',
    oauth_metadata_url: '',
    oauth_auth_server_url: '',
    openapi_url: '',
  });
  const [changesets, setChangesets] = useState<AgentChangeSet[]>([]);
  const [logs, setLogs] = useState<AgentActionLog[]>([]);

  const [formOpen, setFormOpen] = useState(false);
  const [editingAgent, setEditingAgent] = useState<AgentIdentity | null>(null);
  const [form, setForm] = useState({ ...DEFAULT_AGENT_FORM });
  const [saving, setSaving] = useState(false);

  const [revealedCreds, setRevealedCreds] = useState<CreateAgentResponse | null>(null);
  const [copiedKey, setCopiedKey] = useState('');
  const [expandedCS, setExpandedCS] = useState<Record<string, boolean>>({});
  const [busyId, setBusyId] = useState('');
  const [freezeRevokeAll, setFreezeRevokeAll] = useState(false);

  const loadData = useCallback(async () => {
    try {
      setError('');
      const [overview, csList, logList] = await Promise.all([
        api.listAgents(),
        api.listAgentChangeSets(50),
        api.listAgentActionLogs(100),
      ]);
      setAgents(overview.agents || []);
      setAgentsFrozen(Boolean(overview.agents_frozen));
      setEndpoints({
        mcp_url: overview.endpoints?.mcp_url || `${window.location.origin}/api/v1/mcp`,
        a2a_url: overview.endpoints?.a2a_url || `${window.location.origin}/api/v1/a2a`,
        agent_card_url: overview.endpoints?.agent_card_url || `${window.location.origin}/.well-known/agent.json`,
        oauth_metadata_url: overview.endpoints?.oauth_metadata_url || `${window.location.origin}/.well-known/oauth-protected-resource`,
        oauth_auth_server_url: overview.endpoints?.oauth_auth_server_url || `${window.location.origin}/.well-known/oauth-authorization-server`,
        openapi_url: overview.endpoints?.openapi_url || `${window.location.origin}/api/v1/openapi.json`,
      });
      setChangesets(csList || []);
      setLogs(logList || []);
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void loadData();
  }, [loadData, refreshSignal]);

  const copyText = async (key: string, value: string) => {
    try {
      await navigator.clipboard.writeText(value);
      setCopiedKey(key);
      setTimeout(() => setCopiedKey((prev) => (prev === key ? '' : prev)), 2000);
    } catch {
      onNotify(t('agents.copyFailed'));
    }
  };

  const openCreateModal = () => {
    setEditingAgent(null);
    setForm({ ...DEFAULT_AGENT_FORM });
    setFormOpen(true);
  };

  const openEditModal = (ag: AgentIdentity) => {
    setEditingAgent(ag);
    setForm({
      name: ag.name,
      description: ag.description || '',
      autonomy_mode: (ag.autonomy_mode as AgentAutonomyMode) || 'approval_required',
      publish_mode: ag.publish_mode === 'auto_publish' ? 'auto_publish' : 'draft_only',
      scopes: ag.scopes?.length ? ag.scopes : ['read:devices', 'palinsesto:read'],
      allowed_group_ids: ag.allowed_group_ids || [],
      allowed_tag_expr: ag.allowed_tag_expr || '',
      allowed_device_tags_csv: (ag.allowed_device_tags || []).join(', '),
      allowed_plugins_csv: (ag.allowed_plugins || []).join(', '),
      allowed_template_ids_csv: (ag.allowed_template_ids || []).join(', '),
      max_affected_devices: ag.max_affected_devices ?? 10,
      rate_limit_rpm: ag.rate_limit_rpm ?? 60,
      max_mutations_per_hour: ag.max_mutations_per_hour ?? 15,
      daily_mutation_quota: ag.daily_mutation_quota ?? 50,
      require_signature: Boolean(ag.require_signature),
      expires_at: ag.expires_at || '',
    });
    setFormOpen(true);
  };

  const toggleScope = (scope: string) => {
    setForm((prev) => ({
      ...prev,
      scopes: prev.scopes.includes(scope)
        ? prev.scopes.filter((s) => s !== scope)
        : [...prev.scopes, scope],
    }));
  };

  const toggleGroupAllowed = (gid: string) => {
    setForm((prev) => ({
      ...prev,
      allowed_group_ids: prev.allowed_group_ids.includes(gid)
        ? prev.allowed_group_ids.filter((id) => id !== gid)
        : [...prev.allowed_group_ids, gid],
    }));
  };

  const splitCSV = (raw: string) =>
    raw
      .split(',')
      .map((s) => s.trim())
      .filter(Boolean);

  const handleSaveAgent = async (e: React.FormEvent) => {
    e.preventDefault();
    setSaving(true);
    try {
      const payload = {
        name: form.name,
        description: form.description,
        autonomy_mode: form.autonomy_mode,
        publish_mode: form.publish_mode,
        scopes: form.scopes,
        allowed_group_ids: form.allowed_group_ids,
        allowed_tag_expr: form.allowed_tag_expr,
        allowed_device_tags: splitCSV(form.allowed_device_tags_csv),
        allowed_plugins: splitCSV(form.allowed_plugins_csv),
        allowed_template_ids: splitCSV(form.allowed_template_ids_csv),
        max_affected_devices: form.max_affected_devices,
        rate_limit_rpm: form.rate_limit_rpm,
        max_mutations_per_hour: form.max_mutations_per_hour,
        daily_mutation_quota: form.daily_mutation_quota,
        require_signature: form.require_signature,
        expires_at: form.expires_at,
      };
      if (editingAgent) {
        const res = await api.updateAgent(editingAgent.id, payload);
        onNotify(t('agents.policySaved'));
        setFormOpen(false);
        if (res.signing_secret) {
          setRevealedCreds({
            agent: res.agent,
            token: '(unchanged)',
            signing_secret: res.signing_secret,
          });
        }
      } else {
        const res = await api.createAgent(payload);
        onNotify(t('agents.created'));
        setFormOpen(false);
        setRevealedCreds(res);
      }
      await loadData();
      await onRefresh();
    } catch (err) {
      onNotify((err as Error).message);
    } finally {
      setSaving(false);
    }
  };

  const handleRotate = async (ag: AgentIdentity) => {
    setBusyId(ag.id);
    try {
      const res = await api.rotateAgentToken(ag.id);
      setRevealedCreds(res);
      onNotify(t('agents.rotated'));
      await loadData();
    } catch (err) {
      onNotify((err as Error).message);
    } finally {
      setBusyId('');
    }
  };

  const handleRevoke = async (ag: AgentIdentity) => {
    setBusyId(ag.id);
    try {
      await api.revokeAgent(ag.id);
      onNotify(t('agents.revoked'));
      await loadData();
    } catch (err) {
      onNotify((err as Error).message);
    } finally {
      setBusyId('');
    }
  };

  const handleRevokeAndRollback = async (ag: AgentIdentity) => {
    setBusyId(ag.id);
    try {
      await api.revokeAndRollbackAgent(ag.id);
      onNotify(t('agents.revokedAndRolledBack'));
      await loadData();
      await onRefresh();
    } catch (err) {
      onNotify((err as Error).message);
    } finally {
      setBusyId('');
    }
  };

  const handleUnquarantine = async (ag: AgentIdentity) => {
    setBusyId(ag.id);
    try {
      await api.unquarantineAgent(ag.id);
      onNotify(t('agents.unquarantined'));
      await loadData();
    } catch (err) {
      onNotify((err as Error).message);
    } finally {
      setBusyId('');
    }
  };

  const handleDelete = async (ag: AgentIdentity) => {
    setBusyId(ag.id);
    try {
      await api.deleteAgent(ag.id);
      onNotify(t('agents.deleted'));
      await loadData();
    } catch (err) {
      onNotify((err as Error).message);
    } finally {
      setBusyId('');
    }
  };

  const handleToggleFreeze = async () => {
    setBusyId('freeze');
    try {
      const targetFrozen = !agentsFrozen;
      await api.freezeAgents(targetFrozen, targetFrozen && freezeRevokeAll);
      setAgentsFrozen(targetFrozen);
      setFreezeRevokeAll(false);
      onNotify(targetFrozen ? t('agents.frozenOn') : t('agents.frozenOff'));
      await loadData();
      await onRefresh();
    } catch (err) {
      onNotify((err as Error).message);
    } finally {
      setBusyId('');
    }
  };

  const handleRollback = async (cs: AgentChangeSet) => {
    setBusyId(cs.id);
    try {
      await api.rollbackAgentChangeSet(cs.id);
      onNotify(t('agents.rolledBack'));
      await loadData();
      await onRefresh();
    } catch (err) {
      onNotify((err as Error).message);
    } finally {
      setBusyId('');
    }
  };

  const mcpClientSnippet = useMemo(() => {
    if (!revealedCreds) return '';
    const serverUrl = endpoints.mcp_url.replace(/\/api\/v1\/mcp$/, '') || window.location.origin;
    const env: Record<string, string> = {
      WHYSIGNAGE_URL: serverUrl,
      WHYSIGNAGE_AGENT_TOKEN: revealedCreds.token,
    };
    if (revealedCreds.signing_secret) {
      env.WHYSIGNAGE_AGENT_SIGNING_SECRET = revealedCreds.signing_secret;
    }
    return JSON.stringify(
      {
        mcpServers: {
          whysignage: {
            command: 'whysignage-mcp',
            args: [],
            env,
          },
        },
        streamableHttp: {
          url: endpoints.mcp_url || `${serverUrl}/api/v1/mcp`,
          headers: {
            Authorization: `Bearer ${revealedCreds.token}`,
            'MCP-Protocol-Version': '2025-03-26',
          },
        },
      },
      null,
      2
    );
  }, [endpoints.mcp_url, revealedCreds]);

  const parseSimulation = (cs: AgentChangeSet): AgentSimulation | null => {
    if (cs.simulation) return cs.simulation;
    if (!cs.simulation_json) return null;
    try {
      return JSON.parse(cs.simulation_json) as AgentSimulation;
    } catch {
      return null;
    }
  };

  const activeCount = agents.filter((a) => !a.revoked_at).length;

  return (
    <div className="space-y-5">
      <div className="flex flex-col lg:flex-row lg:items-center lg:justify-between gap-4 rounded-xl border border-slate-800 bg-[var(--ws-panel)] p-4">
        <div className="space-y-1 max-w-2xl">
          <div className="flex items-center gap-2.5">
            <Bot className="w-5 h-5 text-blue-400 shrink-0" />
            <h2 className="text-base font-semibold text-white">{t('agents.title')}</h2>
            <span className="rounded-full border border-slate-700 bg-slate-900 px-2.5 py-0.5 text-xs font-medium text-slate-300 ws-kpi-num">
              {activeCount} {t('agents.activeCount')}
            </span>
          </div>
          <p className="text-xs text-slate-400">{t('agents.subtitle')}</p>
        </div>

        <div className="flex flex-wrap items-center gap-2.5">
          {!agentsFrozen && (
            <label className="inline-flex items-center gap-1.5 rounded-lg border border-slate-800 bg-slate-900/70 px-2.5 py-1.5 text-xs text-slate-300 cursor-pointer">
              <input
                type="checkbox"
                checked={freezeRevokeAll}
                onChange={(e) => setFreezeRevokeAll(e.target.checked)}
                className="rounded border-slate-600"
              />
              <span>{t('agents.revokeAllOnFreeze')}</span>
            </label>
          )}
          <button
            type="button"
            disabled={busyId === 'freeze'}
            onClick={handleToggleFreeze}
            data-testid="agents-kill-switch"
            className={`inline-flex items-center gap-1.5 rounded-lg border px-3 py-2 text-xs font-semibold transition-colors ${
              agentsFrozen
                ? 'border-emerald-500/50 bg-emerald-600/20 text-emerald-200 hover:bg-emerald-600/30'
                : 'border-rose-500/50 bg-rose-600/20 text-rose-200 hover:bg-rose-600/30'
            }`}
          >
            {agentsFrozen ? <Unlock className="w-3.5 h-3.5" /> : <Lock className="w-3.5 h-3.5" />}
            {agentsFrozen ? t('agents.unfreezeAll') : t('agents.freezeAll')}
          </button>
          <button
            type="button"
            onClick={openCreateModal}
            data-testid="create-agent-btn"
            className="inline-flex items-center gap-1.5 rounded-lg bg-blue-600 hover:bg-blue-500 px-3.5 py-2 text-xs font-semibold text-white"
          >
            <Plus className="w-3.5 h-3.5" />
            {t('agents.newAgent')}
          </button>
        </div>
      </div>

      {agentsFrozen && (
        <div
          role="alert"
          className="flex items-center gap-3 rounded-xl border border-rose-500/50 bg-rose-950/50 px-4 py-3 text-xs text-rose-200"
        >
          <ShieldAlert className="w-4 h-4 text-rose-400 shrink-0" />
          <span className="font-medium">{t('agents.frozenBanner')}</span>
        </div>
      )}

      <div className="grid grid-cols-1 md:grid-cols-2 lg:grid-cols-4 gap-3">
        {[
          { key: 'mcp', label: 'MCP 2025-03-26 HTTP + SSE', value: endpoints.mcp_url },
          { key: 'a2a', label: 'A2A AgentCard', value: endpoints.agent_card_url },
          { key: 'oauth', label: 'OAuth 2.1 PKCE Metadata', value: endpoints.oauth_auth_server_url || endpoints.oauth_metadata_url },
          { key: 'openapi', label: 'OpenAPI 3.1 Strict', value: endpoints.openapi_url },
        ].map((ep) => (
          <div
            key={ep.key}
            className="flex items-center justify-between gap-2 rounded-xl border border-slate-800 bg-[var(--ws-panel)] px-3.5 py-2.5"
          >
            <div className="min-w-0">
              <div className="text-[11px] font-medium text-slate-400">{ep.label}</div>
              <div className="truncate font-mono text-xs text-slate-200">{ep.value || '-'}</div>
            </div>
            <button
              type="button"
              onClick={() => void copyText(ep.key, ep.value)}
              aria-label={`Copy ${ep.label}`}
              className="shrink-0 rounded-lg border border-slate-700 bg-slate-900 p-1.5 text-slate-300 hover:text-white"
            >
              {copiedKey === ep.key ? (
                <Check className="w-3.5 h-3.5 text-emerald-400" />
              ) : (
                <Copy className="w-3.5 h-3.5" />
              )}
            </button>
          </div>
        ))}
      </div>

      <div className="flex flex-wrap items-center justify-between gap-2 border-b border-slate-800 pb-2">
        <div className="flex items-center gap-1.5">
          {(
            [
              { id: 'identities', label: t('agents.tabIdentities'), count: agents.length, icon: <KeyRound className="w-3.5 h-3.5" /> },
              { id: 'changesets', label: t('agents.tabChangesets'), count: changesets.length, icon: <GitCommit className="w-3.5 h-3.5" /> },
              { id: 'logs', label: t('agents.tabLogs'), count: logs.length, icon: <Activity className="w-3.5 h-3.5" /> },
            ] as const
          ).map((item) => (
            <button
              key={item.id}
              type="button"
              onClick={() => setSubTab(item.id)}
              className={`inline-flex items-center gap-1.5 rounded-lg border px-3 py-1.5 text-xs font-semibold transition-colors ${
                subTab === item.id
                  ? 'border-blue-500/50 bg-blue-600/20 text-white'
                  : 'border-transparent text-slate-400 hover:bg-slate-800/60 hover:text-slate-200'
              }`}
            >
              {item.icon}
              <span>{item.label}</span>
              <span className="rounded-full bg-slate-900 px-1.5 py-0.5 text-[10px] text-slate-300 ws-kpi-num">
                {item.count}
              </span>
            </button>
          ))}
        </div>

        <button
          type="button"
          onClick={() => void loadData()}
          className="inline-flex items-center gap-1 rounded-lg border border-slate-800 bg-slate-900 px-2.5 py-1.5 text-xs text-slate-300 hover:text-white"
        >
          <RefreshCw className="w-3.5 h-3.5" />
          {t('agents.refresh')}
        </button>
      </div>

      {error && (
        <div className="rounded-xl border border-rose-500/40 bg-rose-950/40 p-3 text-xs text-rose-200">
          {error}
        </div>
      )}

      {loading ? (
        <div className="rounded-xl border border-slate-800 bg-[var(--ws-panel)] p-8 text-center text-xs text-slate-400">
          {t('agents.loading')}
        </div>
      ) : subTab === 'identities' ? (
        agents.length === 0 ? (
          <div className="rounded-xl border border-slate-800 bg-[var(--ws-panel)] p-8 text-center space-y-2">
            <Bot className="w-8 h-8 text-slate-500 mx-auto" />
            <div className="text-sm font-medium text-slate-200">{t('agents.emptyTitle')}</div>
            <p className="text-xs text-slate-400 max-w-md mx-auto">{t('agents.emptyHint')}</p>
          </div>
        ) : (
          <div className="overflow-x-auto rounded-xl border border-slate-800 bg-[var(--ws-panel)]">
            <table className="w-full text-left text-xs">
              <thead className="border-b border-slate-800 bg-slate-900/60 text-[11px] font-semibold text-slate-300">
                <tr>
                  <th className="px-4 py-3">{t('agents.colAgent')}</th>
                  <th className="px-4 py-3">{t('agents.colAutonomy')}</th>
                  <th className="px-4 py-3">{t('agents.colGuardrails')}</th>
                  <th className="px-4 py-3">{t('agents.colScopes')}</th>
                  <th className="px-4 py-3">{t('agents.colStatus')}</th>
                  <th className="px-4 py-3 text-right">{t('agents.colActions')}</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-slate-800/80">
                {agents.map((ag) => {
                  const isRevoked = Boolean(ag.revoked_at) || ag.status === 'revoked';
                  const isQuarantined = !isRevoked && ag.status === 'quarantined';
                  const publishMode = ag.publish_mode || 'draft_only';
                  return (
                    <tr key={ag.id} className="hover:bg-slate-900/40">
                      <td className="px-4 py-3 align-top">
                        <div className="font-semibold text-white">{ag.name}</div>
                        <div className="font-mono text-[11px] text-slate-400">
                          {ag.token_prefix}••••••••
                        </div>
                        {ag.description && (
                          <div className="text-[11px] text-slate-400 mt-0.5 max-w-xs truncate">
                            {ag.description}
                          </div>
                        )}
                      </td>
                      <td className="px-4 py-3 align-top space-y-1">
                        <div className="flex flex-wrap items-center gap-1">
                          <span
                            className={`inline-block rounded-full border px-2 py-0.5 text-[11px] font-medium ${
                              AUTONOMY_BADGE[ag.autonomy_mode] || AUTONOMY_BADGE.read_only
                            }`}
                          >
                            {ag.autonomy_mode}
                          </span>
                          <span
                            className={`inline-block rounded-full border px-2 py-0.5 text-[10px] font-mono ${
                              publishMode === 'auto_publish'
                                ? 'border-amber-500/40 bg-amber-500/15 text-amber-200'
                                : 'border-sky-500/40 bg-sky-500/15 text-sky-200'
                            }`}
                          >
                            {publishMode}
                          </span>
                        </div>
                        {ag.require_signature && (
                          <div className="inline-flex items-center gap-1 text-[11px] text-emerald-300">
                            <ShieldCheck className="w-3 h-3" />
                            HMAC-SHA256
                          </div>
                        )}
                      </td>
                      <td className="px-4 py-3 align-top text-slate-300 space-y-0.5 ws-kpi-num">
                        <div>
                          Max: <strong>{ag.max_affected_devices || '∞'}</strong> {t('agents.devicesUnit')}
                        </div>
                        <div className="text-[11px] text-slate-400">
                          {ag.rate_limit_rpm} RPM • {ag.max_mutations_per_hour ?? 15}/h • {ag.daily_mutation_quota}/day
                        </div>
                        {ag.allowed_tag_expr && (
                          <div className="font-mono text-[11px] text-sky-300">
                            expr: {ag.allowed_tag_expr}
                          </div>
                        )}
                        {ag.allowed_device_tags && ag.allowed_device_tags.length > 0 && (
                          <div className="flex flex-wrap gap-1 pt-0.5">
                            {ag.allowed_device_tags.map((tg) => (
                              <span
                                key={tg}
                                className="rounded border border-sky-500/35 bg-sky-500/10 px-1.5 py-0.5 font-mono text-[10px] text-sky-200"
                              >
                                {tg}
                              </span>
                            ))}
                          </div>
                        )}
                        {ag.allowed_plugins && ag.allowed_plugins.length > 0 && (
                          <div className="flex flex-wrap gap-1 pt-0.5">
                            {ag.allowed_plugins.map((pl) => (
                              <span
                                key={pl}
                                className="rounded border border-violet-500/35 bg-violet-500/10 px-1.5 py-0.5 font-mono text-[10px] text-violet-200"
                              >
                                {pl}
                              </span>
                            ))}
                          </div>
                        )}
                      </td>
                      <td className="px-4 py-3 align-top">
                        <div className="flex flex-wrap gap-1 max-w-xs">
                          {(ag.scopes || []).map((sc) => (
                            <span
                              key={sc}
                              className="rounded border border-slate-700 bg-slate-900 px-1.5 py-0.5 font-mono text-[10px] text-slate-300"
                            >
                              {sc}
                            </span>
                          ))}
                        </div>
                      </td>
                      <td className="px-4 py-3 align-top">
                        {isRevoked ? (
                          <span className="rounded-full border border-rose-500/40 bg-rose-500/15 px-2 py-0.5 text-[11px] font-medium text-rose-200">
                            {t('agents.statusRevoked')}
                          </span>
                        ) : isQuarantined ? (
                          <div className="space-y-1">
                            <span
                              data-testid={`quarantined-badge-${ag.id}`}
                              className="inline-block rounded-full border border-amber-500/40 bg-amber-500/15 px-2 py-0.5 text-[11px] font-medium text-amber-300"
                            >
                              {t('agents.statusQuarantined')}
                            </span>
                            {ag.quarantine_reason && (
                              <div className="text-[10px] text-amber-200 max-w-[160px] truncate" title={ag.quarantine_reason}>
                                {ag.quarantine_reason}
                              </div>
                            )}
                          </div>
                        ) : (
                          <span className="rounded-full border border-emerald-500/40 bg-emerald-500/15 px-2 py-0.5 text-[11px] font-medium text-emerald-200">
                            {t('agents.statusActive')}
                          </span>
                        )}
                        {ag.last_used_at && (
                          <div className="text-[10px] text-slate-400 mt-1 ws-kpi-num">
                            {ag.last_used_at.slice(0, 19).replace('T', ' ')}
                          </div>
                        )}
                      </td>
                      <td className="px-4 py-3 align-top text-right">
                        <div className="inline-flex flex-wrap items-center justify-end gap-1">
                          {isQuarantined && (
                            <button
                              type="button"
                              disabled={busyId === ag.id}
                              onClick={() => void handleUnquarantine(ag)}
                              data-testid={`unquarantine-${ag.id}`}
                              className="rounded-lg border border-emerald-500/40 bg-emerald-500/10 px-2 py-1 text-[11px] font-semibold text-emerald-200 hover:bg-emerald-500/20"
                            >
                              {t('agents.unquarantine')}
                            </button>
                          )}
                          {!isRevoked && (
                            <button
                              type="button"
                              disabled={busyId === ag.id}
                              onClick={() => void handleRevokeAndRollback(ag)}
                              data-testid={`revoke-rollback-${ag.id}`}
                              title={t('agents.revokeAndRollback')}
                              className="inline-flex items-center gap-1 rounded-lg border border-rose-500/50 bg-rose-600/20 px-2 py-1 text-[11px] font-semibold text-rose-200 hover:bg-rose-600/30"
                            >
                              <RotateCcw className="w-3 h-3" />
                              <span>{t('agents.revokeAndRollback')}</span>
                            </button>
                          )}
                          <button
                            type="button"
                            onClick={() => openEditModal(ag)}
                            title={t('agents.editPolicy')}
                            className="rounded-lg border border-slate-700 bg-slate-900 p-1.5 text-slate-300 hover:text-white"
                          >
                            <Edit3 className="w-3.5 h-3.5" />
                          </button>
                          <button
                            type="button"
                            disabled={busyId === ag.id || isRevoked}
                            onClick={() => void handleRotate(ag)}
                            title={t('agents.rotateToken')}
                            className="rounded-lg border border-slate-700 bg-slate-900 p-1.5 text-slate-300 hover:text-white disabled:opacity-40"
                          >
                            <RefreshCw className="w-3.5 h-3.5" />
                          </button>
                          {!isRevoked && (
                            <button
                              type="button"
                              disabled={busyId === ag.id}
                              onClick={() => void handleRevoke(ag)}
                              title={t('agents.revoke')}
                              className="rounded-lg border border-amber-500/40 bg-amber-500/10 p-1.5 text-amber-300 hover:bg-amber-500/20"
                            >
                              <ShieldAlert className="w-3.5 h-3.5" />
                            </button>
                          )}
                          <button
                            type="button"
                            disabled={busyId === ag.id}
                            onClick={() => void handleDelete(ag)}
                            title={t('agents.delete')}
                            className="rounded-lg border border-rose-500/40 bg-rose-500/10 p-1.5 text-rose-300 hover:bg-rose-500/20"
                          >
                            <Trash2 className="w-3.5 h-3.5" />
                          </button>
                        </div>
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
        )
      ) : subTab === 'changesets' ? (
        changesets.length === 0 ? (
          <div className="rounded-xl border border-slate-800 bg-[var(--ws-panel)] p-8 text-center text-xs text-slate-400">
            {t('agents.noChangesets')}
          </div>
        ) : (
          <div className="space-y-3">
            {changesets.map((cs) => {
              const sim = parseSimulation(cs);
              const open = Boolean(expandedCS[cs.id]);
              return (
                <div
                  key={cs.id}
                  className="rounded-xl border border-slate-800 bg-[var(--ws-panel)] p-4 space-y-3"
                >
                  <div className="flex flex-col sm:flex-row sm:items-center sm:justify-between gap-2">
                    <div className="min-w-0 space-y-0.5">
                      <div className="flex flex-wrap items-center gap-2">
                        <button
                          type="button"
                          onClick={() =>
                            setExpandedCS((prev) => ({ ...prev, [cs.id]: !open }))
                          }
                          className="inline-flex items-center gap-1 text-sm font-semibold text-white hover:text-blue-300"
                        >
                          {open ? (
                            <ChevronDown className="w-4 h-4 text-slate-400" />
                          ) : (
                            <ChevronRight className="w-4 h-4 text-slate-400" />
                          )}
                          <span>{cs.title}</span>
                        </button>
                        <span
                          className={`rounded-full border px-2 py-0.5 text-[11px] font-medium ${
                            STATUS_BADGE[cs.status] || STATUS_BADGE.staged
                          }`}
                        >
                          {cs.status}
                        </span>
                        <span className="rounded border border-slate-700 bg-slate-900 px-1.5 py-0.5 font-mono text-[10px] uppercase text-slate-300">
                          {cs.protocol}
                        </span>
                      </div>
                      <div className="text-xs text-slate-400 ws-kpi-num">
                        {cs.agent_name} • {cs.operations?.length || 0} ops •{' '}
                        {cs.affected_devices} {t('agents.devicesUnit')} •{' '}
                        <span className="font-mono">{cs.draft_id || cs.id}</span>
                        {cs.manifest_sequence_number ? (
                          <span className="ml-1.5 font-mono text-sky-300">
                            • PQC seq #{cs.manifest_sequence_number}
                          </span>
                        ) : null}
                      </div>
                    </div>

                    <div className="flex items-center gap-2">
                      {cs.status === 'committed' && (
                        <button
                          type="button"
                          disabled={busyId === cs.id}
                          onClick={() => void handleRollback(cs)}
                          data-testid={`rollback-${cs.id}`}
                          className="inline-flex items-center gap-1.5 rounded-lg border border-violet-500/50 bg-violet-600/20 hover:bg-violet-600/30 px-3 py-1.5 text-xs font-semibold text-violet-200"
                        >
                          <RotateCcw className="w-3.5 h-3.5" />
                          {t('agents.rollbackBtn')}
                        </button>
                      )}
                    </div>
                  </div>

                  {(cs.intent_reason || cs.rationale) && (
                    <p className="text-xs text-slate-300">
                      <span className="font-semibold text-amber-300">{t('agents.intentReason')}: </span>
                      {cs.intent_reason || cs.rationale}
                    </p>
                  )}

                  {cs.preview_url && (
                    <div className="space-y-1">
                      <div className="text-[11px] text-slate-400 ws-kpi-num">
                        {t('agents.visualDryRun')} ({cs.preview_width || 1920}x{cs.preview_height || 1080}{' '}
                        {cs.preview_orientation || 'landscape'})
                      </div>
                      <img
                        src={cs.preview_url}
                        alt={t('agents.visualDryRun')}
                        className="w-full max-w-md rounded-lg border border-slate-700 bg-black ws-keep-white"
                      />
                    </div>
                  )}

                  {cs.error_message && (
                    <div className="flex items-center gap-2 rounded-lg border border-rose-500/40 bg-rose-950/40 px-3 py-2 text-xs text-rose-200">
                      <AlertTriangle className="w-3.5 h-3.5 text-rose-400 shrink-0" />
                      <span>{cs.error_message}</span>
                    </div>
                  )}

                  {open && sim && (
                    <div className="rounded-lg border border-slate-800 bg-slate-900/70 p-3 space-y-2 text-xs">
                      <div className="font-semibold text-slate-200">
                        {t('agents.simulatedDiffs')} ({sim.diffs?.length || 0})
                      </div>
                      <ul className="space-y-1">
                        {(sim.diffs || []).map((d) => (
                          <li key={d.index} className="flex items-center gap-2 text-slate-300">
                            <span className="rounded border border-slate-700 bg-slate-950 px-1.5 py-0.5 font-mono text-[10px] text-sky-300">
                              {d.action}
                            </span>
                            <span>{d.summary}</span>
                          </li>
                        ))}
                      </ul>
                      {sim.conflicts && sim.conflicts.length > 0 && (
                        <div className="text-amber-300 text-[11px]">
                          Conflicts: {sim.conflicts.join(' • ')}
                        </div>
                      )}
                    </div>
                  )}
                </div>
              );
            })}
          </div>
        )
      ) : logs.length === 0 ? (
        <div className="rounded-xl border border-slate-800 bg-[var(--ws-panel)] p-8 text-center text-xs text-slate-400">
          {t('agents.noLogs')}
        </div>
      ) : (
        <div className="overflow-x-auto rounded-xl border border-slate-800 bg-[var(--ws-panel)]">
          <table className="w-full text-left text-xs">
            <thead className="border-b border-slate-800 bg-slate-900/60 text-[11px] font-semibold text-slate-300">
              <tr>
                <th className="px-4 py-2.5">{t('agents.logTime')}</th>
                <th className="px-4 py-2.5">{t('agents.colAgent')}</th>
                <th className="px-4 py-2.5">{t('agents.logMethod')}</th>
                <th className="px-4 py-2.5">{t('agents.logDecision')}</th>
                <th className="px-4 py-2.5">{t('agents.logBlast')}</th>
                <th className="px-4 py-2.5">{t('agents.logReason')}</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-slate-800/80 ws-kpi-num">
              {logs.map((entry) => (
                <tr key={entry.id} className="hover:bg-slate-900/40">
                  <td className="px-4 py-2 font-mono text-[11px] text-slate-400 whitespace-nowrap">
                    {entry.created_at.slice(0, 19).replace('T', ' ')}
                  </td>
                  <td className="px-4 py-2 text-slate-200">{entry.agent_name || entry.agent_id}</td>
                  <td className="px-4 py-2 font-mono text-[11px] text-sky-300">
                    <span className="uppercase text-slate-400 mr-1.5">{entry.protocol}</span>
                    {entry.method}
                  </td>
                  <td className="px-4 py-2">
                    <span
                      className={`rounded-full border px-2 py-0.5 text-[10px] font-medium ${
                        DECISION_BADGE[entry.decision] || DECISION_BADGE.allowed
                      }`}
                    >
                      {entry.decision}
                    </span>
                  </td>
                  <td className="px-4 py-2 text-slate-300 whitespace-nowrap">
                    {entry.affected_devices} • {entry.duration_ms}ms
                  </td>
                  <td className="px-4 py-2 text-slate-400 max-w-xs truncate">
                    {entry.reason || '-'}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}

      {formOpen && (
        <ModalDialog
          ariaLabel={editingAgent ? t('agents.editPolicy') : t('agents.newAgent')}
          onClose={saving ? undefined : () => setFormOpen(false)}
          closeOnBackdrop
        >
          <form
            onSubmit={handleSaveAgent}
            className="w-full max-w-xl max-h-[90vh] overflow-y-auto rounded-2xl border border-slate-700 bg-slate-950 p-5 space-y-4 text-xs"
          >
            <div className="flex items-center justify-between border-b border-slate-800 pb-3">
              <h3 className="text-base font-semibold text-white">
                {editingAgent ? t('agents.editPolicy') : t('agents.newAgent')}
              </h3>
              <button
                type="button"
                aria-label="Chiudi modale policy agente"
                onClick={() => setFormOpen(false)}
                className="rounded-lg p-1 text-slate-400 hover:text-white"
              >
                <X className="w-4 h-4" />
              </button>
            </div>

            <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
              <label className="space-y-1">
                <span className="font-medium text-slate-300">{t('agents.fieldName')}</span>
                <input
                  required
                  value={form.name}
                  onChange={(e) => setForm({ ...form, name: e.target.value })}
                  placeholder="Claude Palinsesto Planner"
                  className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 text-white"
                />
              </label>

              <label className="space-y-1">
                <span className="font-medium text-slate-300">{t('agents.colAutonomy')}</span>
                <select
                  value={form.autonomy_mode}
                  onChange={(e) =>
                    setForm({ ...form, autonomy_mode: e.target.value as AgentAutonomyMode })
                  }
                  className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 text-white"
                >
                  <option value="read_only">read_only (dry-run only)</option>
                  <option value="approval_required">approval_required (human gate)</option>
                  <option value="autonomous_guarded">autonomous_guarded (within blast caps)</option>
                </select>
              </label>
            </div>

            <label className="block space-y-1">
              <span className="font-medium text-slate-300">{t('agents.fieldDescription')}</span>
              <input
                value={form.description}
                onChange={(e) => setForm({ ...form, description: e.target.value })}
                placeholder="Dayparting optimizer for lobby displays"
                className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 text-white"
              />
            </label>

            <div className="space-y-1.5">
              <span className="font-medium text-slate-300">{t('agents.colScopes')}</span>
              <div className="grid grid-cols-2 sm:grid-cols-3 gap-2">
                {ALL_AGENT_SCOPES.map((sc) => (
                  <label
                    key={sc}
                    className="flex items-center gap-2 rounded-lg border border-slate-800 bg-slate-900 px-2.5 py-1.5 cursor-pointer"
                  >
                    <input
                      type="checkbox"
                      checked={form.scopes.includes(sc)}
                      onChange={() => toggleScope(sc)}
                    />
                    <span className="font-mono text-[11px] text-slate-200">{sc}</span>
                  </label>
                ))}
              </div>
            </div>

            {groups.length > 0 && (
              <div className="space-y-1.5">
                <span className="font-medium text-slate-300">{t('agents.allowedGroups')}</span>
                <div className="flex flex-wrap gap-2">
                  {groups.map((g) => (
                    <label
                      key={g.id}
                      className="inline-flex items-center gap-1.5 rounded-lg border border-slate-800 bg-slate-900 px-2.5 py-1 cursor-pointer text-slate-200"
                    >
                      <input
                        type="checkbox"
                        checked={form.allowed_group_ids.includes(g.id)}
                        onChange={() => toggleGroupAllowed(g.id)}
                      />
                      <span>{g.name}</span>
                    </label>
                  ))}
                </div>
              </div>
            )}

            <div className="grid grid-cols-1 sm:grid-cols-3 gap-3">
              <label className="space-y-1">
                <span className="font-medium text-slate-300">{t('agents.maxDevices')}</span>
                <input
                  type="number"
                  min={0}
                  value={form.max_affected_devices}
                  onChange={(e) =>
                    setForm({ ...form, max_affected_devices: Number(e.target.value) || 0 })
                  }
                  className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 text-white ws-kpi-num"
                />
              </label>
              <label className="space-y-1">
                <span className="font-medium text-slate-300">Rate Limit (RPM)</span>
                <input
                  type="number"
                  min={1}
                  value={form.rate_limit_rpm}
                  onChange={(e) =>
                    setForm({ ...form, rate_limit_rpm: Number(e.target.value) || 60 })
                  }
                  className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 text-white ws-kpi-num"
                />
              </label>
              <label className="space-y-1">
                <span className="font-medium text-slate-300">{t('agents.dailyQuota')}</span>
                <input
                  type="number"
                  min={1}
                  value={form.daily_mutation_quota}
                  onChange={(e) =>
                    setForm({ ...form, daily_mutation_quota: Number(e.target.value) || 50 })
                  }
                  className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 text-white ws-kpi-num"
                />
              </label>
            </div>

            <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
              <label className="space-y-1">
                <span className="font-medium text-slate-300">{t('agents.publishMode')}</span>
                <select
                  value={form.publish_mode}
                  onChange={(e) =>
                    setForm({ ...form, publish_mode: e.target.value as 'draft_only' | 'auto_publish' })
                  }
                  className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 text-white"
                >
                  <option value="draft_only">draft_only (Zero-Trust HITL default)</option>
                  <option value="auto_publish">auto_publish (armored templates only)</option>
                </select>
              </label>
              <label className="space-y-1">
                <span className="font-medium text-slate-300">{t('agents.maxMutationsPerHour')}</span>
                <input
                  type="number"
                  min={1}
                  value={form.max_mutations_per_hour}
                  onChange={(e) =>
                    setForm({ ...form, max_mutations_per_hour: Number(e.target.value) || 15 })
                  }
                  className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 text-white ws-kpi-num"
                />
              </label>
            </div>

            <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
              <label className="space-y-1">
                <span className="font-medium text-slate-300">{t('agents.allowedDeviceTags')}</span>
                <input
                  value={form.allowed_device_tags_csv}
                  onChange={(e) => setForm({ ...form, allowed_device_tags_csv: e.target.value })}
                  placeholder="tag:promo-cassa, tag:sala-attesa"
                  className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 font-mono text-white"
                />
              </label>
              <label className="space-y-1">
                <span className="font-medium text-slate-300">{t('agents.allowedPlugins')}</span>
                <input
                  value={form.allowed_plugins_csv}
                  onChange={(e) => setForm({ ...form, allowed_plugins_csv: e.target.value })}
                  placeholder="sheets-sync, social-reviews, weather-triggers"
                  className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 font-mono text-white"
                />
              </label>
            </div>

            {form.publish_mode === 'auto_publish' && (
              <label className="block space-y-1">
                <span className="font-medium text-amber-300">{t('agents.allowedTemplateIds')}</span>
                <input
                  value={form.allowed_template_ids_csv}
                  onChange={(e) => setForm({ ...form, allowed_template_ids_csv: e.target.value })}
                  placeholder="tpl-armored-prices"
                  className="w-full rounded-lg border border-amber-500/40 bg-slate-900 px-3 py-2 font-mono text-white"
                />
              </label>
            )}

            <div className="grid grid-cols-1 sm:grid-cols-2 gap-3 items-end">
              <label className="space-y-1">
                <span className="font-medium text-slate-300">{t('agents.allowedTagExpr')}</span>
                <input
                  value={form.allowed_tag_expr}
                  onChange={(e) => setForm({ ...form, allowed_tag_expr: e.target.value })}
                  placeholder="retail AND NOT vip"
                  className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 font-mono text-white"
                />
              </label>
              <label className="inline-flex items-center gap-2 rounded-lg border border-slate-800 bg-slate-900 px-3 py-2.5 cursor-pointer text-slate-200">
                <input
                  type="checkbox"
                  checked={form.require_signature}
                  onChange={(e) => setForm({ ...form, require_signature: e.target.checked })}
                />
                <span>{t('agents.requireHmac')}</span>
              </label>
            </div>

            <div className="flex justify-end gap-2 pt-2 border-t border-slate-800">
              <button
                type="button"
                onClick={() => setFormOpen(false)}
                className="rounded-lg border border-slate-700 px-3 py-2 font-medium text-slate-300 hover:text-white"
              >
                {t('agents.cancel')}
              </button>
              <button
                type="submit"
                disabled={saving}
                className="rounded-lg bg-blue-600 hover:bg-blue-500 px-4 py-2 font-semibold text-white disabled:opacity-50"
              >
                {saving ? '...' : t('agents.save')}
              </button>
            </div>
          </form>
        </ModalDialog>
      )}

      {revealedCreds && (
        <ModalDialog
          ariaLabel={t('agents.credentialsOnceTitle')}
          onClose={() => setRevealedCreds(null)}
        >
          <div className="w-full max-w-2xl max-h-[90vh] overflow-y-auto rounded-2xl border border-emerald-500/40 bg-slate-950 p-5 space-y-4 text-xs">
            <div className="flex items-center justify-between border-b border-slate-800 pb-3">
              <div className="flex items-center gap-2">
                <KeyRound className="w-4 h-4 text-emerald-400" />
                <h3 className="text-base font-semibold text-white">
                  {t('agents.credentialsOnceTitle')}
                </h3>
              </div>
              <button
                type="button"
                aria-label="Chiudi modale credenziali agente"
                onClick={() => setRevealedCreds(null)}
                className="rounded-lg p-1 text-slate-400 hover:text-white"
              >
                <X className="w-4 h-4" />
              </button>
            </div>

            <p className="text-slate-300">{t('agents.credentialsOnceHint')}</p>

            <div className="space-y-2">
              <div className="flex items-center justify-between gap-2 rounded-lg border border-slate-800 bg-slate-900 p-2.5">
                <div className="min-w-0">
                  <div className="text-[11px] text-slate-400">Agent Bearer Token</div>
                  <div className="font-mono text-emerald-300 break-all">{revealedCreds.token}</div>
                </div>
                <button
                  type="button"
                  onClick={() => void copyText('token', revealedCreds.token)}
                  className="shrink-0 rounded-lg border border-slate-700 px-2.5 py-1.5 text-slate-200 hover:bg-slate-800"
                >
                  {copiedKey === 'token' ? 'OK' : 'Copy'}
                </button>
              </div>

              {revealedCreds.signing_secret && (
                <div className="flex items-center justify-between gap-2 rounded-lg border border-slate-800 bg-slate-900 p-2.5">
                  <div className="min-w-0">
                    <div className="text-[11px] text-slate-400">HMAC-SHA256 Signing Secret</div>
                    <div className="font-mono text-amber-300 break-all">
                      {revealedCreds.signing_secret}
                    </div>
                  </div>
                  <button
                    type="button"
                    onClick={() =>
                      void copyText('secret', revealedCreds.signing_secret || '')
                    }
                    className="shrink-0 rounded-lg border border-slate-700 px-2.5 py-1.5 text-slate-200 hover:bg-slate-800"
                  >
                    {copiedKey === 'secret' ? 'OK' : 'Copy'}
                  </button>
                </div>
              )}
            </div>

            <div className="space-y-1.5">
              <div className="flex items-center justify-between">
                <span className="font-semibold text-slate-200">
                  MCP Stdio (`whysignage-mcp`) & Streamable HTTP Config
                </span>
                <button
                  type="button"
                  onClick={() => void copyText('snippet', mcpClientSnippet)}
                  className="inline-flex items-center gap-1 rounded border border-slate-700 px-2 py-1 text-[11px] text-slate-200 hover:bg-slate-800"
                >
                  <Copy className="w-3 h-3" />
                  {copiedKey === 'snippet' ? 'Copied' : 'Copy JSON'}
                </button>
              </div>
              <pre className="overflow-x-auto rounded-lg border border-slate-800 bg-black ws-keep-white p-3 font-mono text-[11px] text-slate-200">
                {mcpClientSnippet}
              </pre>
            </div>

            <div className="flex justify-end">
              <button
                type="button"
                onClick={() => setRevealedCreds(null)}
                className="rounded-lg bg-emerald-600 hover:bg-emerald-500 px-4 py-2 font-semibold text-white"
              >
                {t('agents.done')}
              </button>
            </div>
          </div>
        </ModalDialog>
      )}
    </div>
  );
};
