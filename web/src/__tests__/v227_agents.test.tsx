import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import * as apiModule from '../api';
import { AgentsView } from '../components/AgentsView';
import { GovernanceView } from '../components/GovernanceView';
import { I18nProvider } from '../i18n';
import type { ApprovalRequest, DeviceGroup, Workspace } from '../types';

vi.mock('../api', async () => {
  const actual = await vi.importActual<typeof import('../api')>('../api');
  return {
    ...actual,
    api: {
      ...actual.api,
      listAgents: vi.fn().mockResolvedValue({
        agents: [
          {
            id: 'agt-1',
            workspace_id: 'ws-227',
            name: 'Retail MCP Orchestrator',
            token_prefix: 'wsag_1234567',
            require_signature: true,
            has_signing_secret: true,
            scopes: ['palinsesto:read', 'palinsesto:write'],
            autonomy_mode: 'autonomous_guarded',
            allowed_group_ids: ['grp-1'],
            allowed_tag_expr: 'retail',
            max_affected_devices: 5,
            rate_limit_rpm: 60,
            daily_mutation_quota: 40,
            created_at: '2026-11-29T10:00:00Z',
            updated_at: '2026-11-29T10:00:00Z',
          },
        ],
        agents_frozen: false,
        endpoints: {
          mcp_url: 'http://127.0.0.1:8090/api/v1/mcp',
          a2a_url: 'http://127.0.0.1:8090/api/v1/a2a',
          agent_card_url: 'http://127.0.0.1:8090/.well-known/agent-card.json',
          oauth_metadata_url: 'http://127.0.0.1:8090/.well-known/oauth-protected-resource',
        },
      }),
      listAgentChangeSets: vi.fn().mockResolvedValue([
        {
          id: 'acs-1',
          workspace_id: 'ws-227',
          agent_id: 'agt-1',
          agent_name: 'Retail MCP Orchestrator',
          protocol: 'mcp',
          title: 'Evening Flash Loop',
          rationale: 'Swap lobby promo loop',
          operations: [{ type: 'playlist.create', params: { name: 'Evening' } }],
          plan_hash: 'hash-1',
          simulation_json: JSON.stringify({
            valid: true,
            plan_hash: 'hash-1',
            affected_device_ids: ['dev-1'],
            affected_devices: 1,
            affected_group_ids: ['grp-1'],
            estimated_manifest_pushes: 1,
            blast_radius_ok: true,
            policy_requires_approval: false,
            requires_publish_scope: false,
            diffs: [{ index: 0, type: 'playlist.create', resource_type: 'playlist', action: 'create', summary: 'Create playlist "Evening"' }],
            simulated_at: '2026-11-29T10:00:00Z',
          }),
          status: 'committed',
          affected_devices: 1,
          created_at: '2026-11-29T10:01:00Z',
          updated_at: '2026-11-29T10:01:00Z',
        },
      ]),
      listAgentActionLogs: vi.fn().mockResolvedValue([
        {
          id: 'aal-1',
          workspace_id: 'ws-227',
          agent_id: 'agt-1',
          agent_name: 'Retail MCP Orchestrator',
          protocol: 'mcp',
          method: 'tools/call:palinsesto_commit_changeset',
          decision: 'allowed',
          affected_devices: 1,
          duration_ms: 12,
          created_at: '2026-11-29T10:01:00Z',
        },
      ]),
      createAgent: vi.fn().mockResolvedValue({
        agent: { id: 'agt-2', name: 'A2A Bot' },
        token: 'wsag_once_secret_token',
        signing_secret: 'hmac_once_secret',
      }),
      freezeAgents: vi.fn().mockResolvedValue({ agents_frozen: true, revoked_all: false }),
      rollbackAgentChangeSet: vi.fn().mockResolvedValue({ id: 'acs-1', status: 'rolled_back' }),
      reviewApproval: vi.fn().mockResolvedValue({ status: 'approved' }),
    },
  };
});

const groups: DeviceGroup[] = [
  { id: 'grp-1', workspace_id: 'ws-227', name: 'Retail Lobby', description: '', created_at: '' },
];

const workspace: Workspace = {
  id: 'ws-227',
  name: 'WhySignage v2.27',
  server_id: 'srv-v227',
  server_pub_ed25519: 'pub',
  server_pub_x25519: 'pubx',
  ui_mode: 'pro',
  default_locale: 'en',
  max_pending_devices: 10,
  created_at: '',
};

describe('v2.27 Zero-Trust Agentic Control Plane UI', () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  it('renders AgentsView, creates an agent with one-time token modal, freezes, and triggers 1-click rollback', async () => {
    const onNotify = vi.fn();
    const onRefresh = vi.fn();

    render(
      <I18nProvider initialLocale="en">
        <AgentsView groups={groups} onRefresh={onRefresh} onNotify={onNotify} />
      </I18nProvider>
    );

    await waitFor(() => expect(screen.getByText('Retail MCP Orchestrator')).toBeTruthy());

    fireEvent.click(screen.getByTestId('create-agent-btn'));
    fireEvent.change(screen.getByPlaceholderText('Claude Palinsesto Planner'), {
      target: { value: 'A2A Bot' },
    });
    fireEvent.click(screen.getByText('Save Agent'));

    await waitFor(() => expect(apiModule.api.createAgent).toHaveBeenCalledTimes(1));
    await waitFor(() => expect(screen.getByText('wsag_once_secret_token')).toBeTruthy());
    fireEvent.click(screen.getByText('Done'));

    fireEvent.click(screen.getByTestId('agents-kill-switch'));
    await waitFor(() => expect(apiModule.api.freezeAgents).toHaveBeenCalledWith(true, false));

    fireEvent.click(screen.getByText(/ChangeSets & Rollback/i));
    await waitFor(() => expect(screen.getByText('Evening Flash Loop')).toBeTruthy());
    fireEvent.click(screen.getByTestId('rollback-acs-1'));
    await waitFor(() => expect(apiModule.api.rollbackAgentChangeSet).toHaveBeenCalledWith('acs-1'));
  });

  it('renders agent_changeset simulation preview inside GovernanceView approvals', async () => {
    const approvals: ApprovalRequest[] = [
      {
        id: 'apr-agent-1',
        resource_type: 'agent_changeset',
        resource_id: 'acs-99',
        zone_id: '',
        submitted_by: 'agent:Gated Bot',
        status: 'pending_approval',
        policy: 'single',
        required_approvals: 1,
        payload_json: JSON.stringify({
          agent_name: 'Gated Bot',
          title: 'Update Airport Gate Screens',
          rationale: 'Gate reassignment',
          affected_count: 3,
          simulation: {
            diffs: [{ index: 0, action: 'update', summary: 'Bind Gate B playlist to Gate Template' }],
          },
        }),
        reviews: [],
        created_at: '2026-11-29T10:00:00Z',
      },
    ];

    render(
      <I18nProvider initialLocale="it">
        <GovernanceView
          workspace={workspace}
          roles={[]}
          allPermissions={[]}
          groups={groups}
          users={[]}
          approvals={approvals}
          webhooks={[]}
          onRefresh={vi.fn()}
          onNotify={vi.fn()}
        />
      </I18nProvider>
    );

    await waitFor(() =>
      expect(screen.getByText(/AI Agent: Gated Bot — Update Airport Gate Screens/)).toBeTruthy()
    );
    expect(screen.getByText(/3 display impattati/)).toBeTruthy();
    expect(screen.getByText(/Bind Gate B playlist to Gate Template/)).toBeTruthy();
  });
});
