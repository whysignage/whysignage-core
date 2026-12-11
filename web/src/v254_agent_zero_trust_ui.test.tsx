import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import * as apiModule from './api';
import { AgentsView } from './components/AgentsView';
import { GovernanceView } from './components/GovernanceView';
import { I18nProvider } from './i18n';
import type { ApprovalRequest, DeviceGroup, Workspace } from './types';

vi.mock('./api', async () => {
  const actual = await vi.importActual<typeof import('./api')>('./api');
  return {
    ...actual,
    api: {
      ...actual.api,
      listAgents: vi.fn().mockResolvedValue({
        agents: [
          {
            id: 'agt-254',
            workspace_id: 'ws-254',
            name: 'agent_marketing_01',
            token_prefix: 'wsag_9999',
            require_signature: false,
            has_signing_secret: false,
            scopes: ['read:devices', 'read:capabilities', 'draft:playlists'],
            autonomy_mode: 'approval_required',
            publish_mode: 'draft_only',
            status: 'quarantined',
            quarantine_reason: 'max_mutations_per_hour_exceeded',
            allowed_group_ids: ['grp-1'],
            allowed_device_tags: ['tag:promo-cassa', 'tag:sala-attesa'],
            allowed_plugins: ['sheets-sync', 'social-reviews'],
            max_affected_devices: 10,
            rate_limit_rpm: 60,
            max_mutations_per_hour: 15,
            daily_mutation_quota: 50,
            created_at: '2026-12-11T10:00:00Z',
            updated_at: '2026-12-11T10:00:00Z',
          },
        ],
        agents_frozen: false,
        endpoints: {
          mcp_url: 'http://127.0.0.1:8080/api/v1/mcp',
          a2a_url: 'http://127.0.0.1:8080/api/v1/a2a',
          agent_card_url: 'http://127.0.0.1:8080/.well-known/agent.json',
          oauth_metadata_url: 'http://127.0.0.1:8080/.well-known/oauth-protected-resource',
          oauth_auth_server_url: 'http://127.0.0.1:8080/.well-known/oauth-authorization-server',
          openapi_url: 'http://127.0.0.1:8080/api/v1/openapi.json',
        },
      }),
      listAgentChangeSets: vi.fn().mockResolvedValue([
        {
          id: 'acs-254',
          draft_id: 'drf-254a',
          workspace_id: 'ws-254',
          agent_id: 'agt-254',
          agent_name: 'agent_marketing_01',
          protocol: 'mcp',
          title: 'Weekend Checkout Promo',
          intent_reason: 'Prepare weekend discount banner for checkout displays',
          operations: [{ type: 'slide.create', params: { headline: 'SALE' } }],
          plan_hash: 'h-254',
          preview_url: '/api/v1/agents/drafts/drf-254a/preview.png',
          preview_width: 1080,
          preview_height: 1920,
          preview_orientation: 'portrait',
          manifest_sequence_number: 42,
          status: 'pending_approval',
          affected_devices: 2,
          created_at: '2026-12-11T10:05:00Z',
          updated_at: '2026-12-11T10:05:00Z',
        },
      ]),
      listAgentActionLogs: vi.fn().mockResolvedValue([]),
      revokeAndRollbackAgent: vi.fn().mockResolvedValue({
        agent: { id: 'agt-254', status: 'revoked' },
        revoked_oauth_tokens: 1,
        deleted_pending_drafts: 1,
        rolled_back_changesets: 1,
        restored_manifest_sequence_number: 43,
        crypto_profile: 'hybrid-ed25519-mldsa65-v2',
      }),
      unquarantineAgent: vi.fn().mockResolvedValue({ id: 'agt-254', status: 'active' }),
    },
  };
});

const groups: DeviceGroup[] = [
  { id: 'grp-1', workspace_id: 'ws-254', name: 'Cassa', description: '', created_at: '' },
];

const workspace: Workspace = {
  id: 'ws-254',
  name: 'WhySignage v2.54',
  server_id: 'srv-v254',
  server_pub_ed25519: 'pub',
  server_pub_x25519: 'pubx',
  ui_mode: 'pro',
  default_locale: 'en',
  max_pending_devices: 10,
  created_at: '',
};

describe('v2.54 Zero-Trust AI Agent Security UI (Quarantine, PQC Rollback & Visual Dry-Run HITL)', () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  it('shows quarantined badge, blast-radius tags/plugins, unquarantine, and 1-click Revoke & Rollback Agent', async () => {
    render(
      <I18nProvider initialLocale="en">
        <AgentsView groups={groups} onRefresh={vi.fn()} onNotify={vi.fn()} />
      </I18nProvider>
    );

    await waitFor(() => expect(screen.getByText('agent_marketing_01')).toBeTruthy());
    expect(screen.getByTestId('quarantined-badge-agt-254')).toHaveTextContent('Quarantined');
    expect(screen.getByText('tag:promo-cassa')).toBeTruthy();
    expect(screen.getByText('sheets-sync')).toBeTruthy();
    expect(screen.getByText('draft_only')).toBeTruthy();

    fireEvent.click(screen.getByTestId('unquarantine-agt-254'));
    await waitFor(() => expect(apiModule.api.unquarantineAgent).toHaveBeenCalledWith('agt-254'));

    fireEvent.click(screen.getByTestId('revoke-rollback-agt-254'));
    await waitFor(() => expect(apiModule.api.revokeAndRollbackAgent).toHaveBeenCalledWith('agt-254'));
  });

  it('renders Visual Dry-Run PNG preview and intent_reason in GovernanceView HITL approval card', async () => {
    const approvals: ApprovalRequest[] = [
      {
        id: 'apr-254',
        resource_type: 'agent_changeset',
        resource_id: 'acs-254',
        zone_id: '',
        submitted_by: 'agent:agent_marketing_01',
        status: 'pending_approval',
        policy: 'single',
        required_approvals: 1,
        payload_json: JSON.stringify({
          draft_id: 'drf-254a',
          agent_name: 'agent_marketing_01',
          title: 'Weekend Checkout Promo',
          intent_reason: 'Prepare weekend discount banner for checkout displays',
          affected_count: 2,
          preview_url: '/api/v1/agents/drafts/drf-254a/preview.png',
          preview_width: 1080,
          preview_height: 1920,
          preview_orientation: 'portrait',
          simulation: {
            diffs: [{ index: 0, action: 'create', summary: 'Create declarative slide SALE' }],
          },
        }),
        reviews: [],
        created_at: '2026-12-11T10:05:00Z',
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

    await waitFor(() => expect(screen.getByTestId('approval-visual-dry-run')).toBeTruthy());
    expect(screen.getByTestId('approval-visual-dry-run')).toHaveAttribute(
      'src',
      '/api/v1/agents/drafts/drf-254a/preview.png'
    );
    expect(screen.getByText(/Prepare weekend discount banner for checkout displays/)).toBeTruthy();
  });
});
