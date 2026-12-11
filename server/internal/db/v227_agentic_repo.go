package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
)

// AgentIdentity defines a Zero-Trust AI Agent credential, autonomy boundary, and blast-radius policy.
type AgentIdentity struct {
	ID                  string   `json:"id"`
	WorkspaceID         string   `json:"workspace_id"`
	Name                string   `json:"name"`
	Description         string   `json:"description,omitempty"`
	TokenPrefix         string   `json:"token_prefix"`
	TokenHash           string   `json:"-"`
	SigningSecretEnc    string   `json:"-"`
	RequireSignature    bool     `json:"require_signature"`
	HasSigningSecret    bool     `json:"has_signing_secret"`
	Scopes              []string `json:"scopes"`
	AutonomyMode        string   `json:"autonomy_mode"` // read_only | approval_required | autonomous_guarded
	PublishMode         string   `json:"publish_mode"`  // draft_only (default) | auto_publish
	Status              string   `json:"status"`        // active | quarantined | revoked
	QuarantinedAt       string   `json:"quarantined_at,omitempty"`
	QuarantineReason    string   `json:"quarantine_reason,omitempty"`
	AllowedGroupIDs     []string `json:"allowed_group_ids"`
	AllowedTagExpr      string   `json:"allowed_tag_expr,omitempty"`
	AllowedDeviceTags   []string `json:"allowed_device_tags"`
	AllowedPlugins      []string `json:"allowed_plugins"`
	AllowedTemplateIDs  []string `json:"allowed_template_ids"`
	MaxAffectedDevices  int      `json:"max_affected_devices"`
	RateLimitRPM        int      `json:"rate_limit_rpm"`
	MaxMutationsPerHour int      `json:"max_mutations_per_hour"`
	DailyMutationQuota  int      `json:"daily_mutation_quota"`
	DelegatingUserID      string   `json:"delegating_user_id,omitempty"`
	OAuthClientID         string   `json:"oauth_client_id,omitempty"`
	OAuthRedirectURIs     []string `json:"oauth_redirect_uris"`
	OAuthClientSecretHash string   `json:"-"`
	HasOAuthClientSecret  bool     `json:"has_oauth_client_secret"`
	ExpiresAt             string   `json:"expires_at,omitempty"`
	RevokedAt           string   `json:"revoked_at,omitempty"`
	LastUsedAt          string   `json:"last_used_at,omitempty"`
	CreatedBy           string   `json:"created_by,omitempty"`
	CreatedAt           string   `json:"created_at"`
	UpdatedAt           string   `json:"updated_at"`
}

// AgentOperation represents a typed declarative palinsesto mutation proposed by an AI agent.
type AgentOperation struct {
	Type   string          `json:"type"`
	Params json.RawMessage `json:"params"`
}

// AgentChangeSet tracks a staged, simulated, committed, pending-approval, or rolled-back palinsesto transaction.
type AgentChangeSet struct {
	ID                     string           `json:"id"`
	DraftID                string           `json:"draft_id,omitempty"`
	WorkspaceID            string           `json:"workspace_id"`
	AgentID                string           `json:"agent_id"`
	AgentName              string           `json:"agent_name"`
	Protocol               string           `json:"protocol"`
	IdempotencyKey         string           `json:"idempotency_key,omitempty"`
	Title                  string           `json:"title"`
	Rationale              string           `json:"rationale,omitempty"`
	IntentReason           string           `json:"intent_reason,omitempty"`
	DelegatingUserID       string           `json:"delegating_user_id,omitempty"`
	Operations             []AgentOperation `json:"operations"`
	OperationsJSON         string           `json:"-"`
	PlanHash               string           `json:"plan_hash"`
	SimulationJSON         string           `json:"simulation_json,omitempty"`
	Simulation             json.RawMessage  `json:"simulation,omitempty"`
	RollbackSnapshotJSON   string           `json:"-"`
	PreviewPNGSHA256       string           `json:"preview_png_sha256,omitempty"`
	PreviewWidth           int              `json:"preview_width,omitempty"`
	PreviewHeight          int              `json:"preview_height,omitempty"`
	PreviewOrientation     string           `json:"preview_orientation,omitempty"`
	PreviewURL             string           `json:"preview_url,omitempty"`
	ManifestSequenceNumber uint64           `json:"manifest_sequence_number,omitempty"`
	Status                 string           `json:"status"` // staged | pending_approval | committed | rejected | rolled_back | failed
	ApprovalRequestID      string           `json:"approval_request_id,omitempty"`
	AffectedDevices        int              `json:"affected_devices"`
	CommittedAt            string           `json:"committed_at,omitempty"`
	RolledBackAt           string           `json:"rolled_back_at,omitempty"`
	ErrorMessage           string           `json:"error_message,omitempty"`
	CreatedAt              string           `json:"created_at"`
	UpdatedAt              string           `json:"updated_at"`
}

// AgentActionLog records an immutable forensic trace entry for every MCP/A2A agent call.
type AgentActionLog struct {
	ID              string `json:"id"`
	WorkspaceID     string `json:"workspace_id"`
	AgentID         string `json:"agent_id,omitempty"`
	AgentName       string `json:"agent_name,omitempty"`
	SessionID       string `json:"session_id,omitempty"`
	Protocol        string `json:"protocol"`
	Method          string `json:"method"`
	ChangesetID     string `json:"changeset_id,omitempty"`
	Decision        string `json:"decision"`
	Reason          string `json:"reason,omitempty"`
	AffectedDevices int    `json:"affected_devices"`
	DurationMs      int64  `json:"duration_ms"`
	CreatedAt       string `json:"created_at"`
}

const agentIdentitySelectCols = `id, workspace_id, name, COALESCE(description,''), token_prefix, token_hash,
	COALESCE(signing_secret_enc,''), COALESCE(require_signature, 0), COALESCE(scopes_json,'[]'),
	autonomy_mode, COALESCE(publish_mode,'draft_only'), COALESCE(status,'active'),
	COALESCE(quarantined_at,''), COALESCE(quarantine_reason,''),
	COALESCE(allowed_group_ids_json,'[]'), COALESCE(allowed_tag_expr,''),
	COALESCE(allowed_device_tags_json,'[]'), COALESCE(allowed_plugins_json,'[]'), COALESCE(allowed_template_ids_json,'[]'),
	max_affected_devices, rate_limit_rpm, COALESCE(max_mutations_per_hour, 15), daily_mutation_quota,
	COALESCE(delegating_user_id,''), COALESCE(oauth_client_id,''),
	COALESCE(oauth_redirect_uris_json,'[]'), COALESCE(oauth_client_secret_hash,''),
	COALESCE(expires_at,''), COALESCE(revoked_at,''), COALESCE(last_used_at,''), COALESCE(created_by,''),
	created_at, updated_at`

func scanAgentIdentity(sc interface{ Scan(...any) error }) (AgentIdentity, error) {
	var a AgentIdentity
	var reqSig flexBool
	var scopesRaw, groupsRaw, tagsRaw, pluginsRaw, tplIDsRaw, redirectURIsRaw string
	err := sc.Scan(
		&a.ID, &a.WorkspaceID, &a.Name, &a.Description, &a.TokenPrefix, &a.TokenHash,
		&a.SigningSecretEnc, &reqSig, &scopesRaw,
		&a.AutonomyMode, &a.PublishMode, &a.Status,
		&a.QuarantinedAt, &a.QuarantineReason,
		&groupsRaw, &a.AllowedTagExpr,
		&tagsRaw, &pluginsRaw, &tplIDsRaw,
		&a.MaxAffectedDevices, &a.RateLimitRPM, &a.MaxMutationsPerHour, &a.DailyMutationQuota,
		&a.DelegatingUserID, &a.OAuthClientID,
		&redirectURIsRaw, &a.OAuthClientSecretHash,
		&a.ExpiresAt, &a.RevokedAt, &a.LastUsedAt, &a.CreatedBy,
		&a.CreatedAt, &a.UpdatedAt,
	)
	if err != nil {
		return a, err
	}
	a.RequireSignature = reqSig.val
	a.HasSigningSecret = strings.TrimSpace(a.SigningSecretEnc) != ""
	a.HasOAuthClientSecret = strings.TrimSpace(a.OAuthClientSecretHash) != ""
	if strings.TrimSpace(a.PublishMode) == "" {
		a.PublishMode = "draft_only"
	}
	if strings.TrimSpace(a.Status) == "" {
		if strings.TrimSpace(a.RevokedAt) != "" {
			a.Status = "revoked"
		} else {
			a.Status = "active"
		}
	}
	if a.MaxMutationsPerHour <= 0 {
		a.MaxMutationsPerHour = 15
	}
	_ = json.Unmarshal([]byte(scopesRaw), &a.Scopes)
	_ = json.Unmarshal([]byte(groupsRaw), &a.AllowedGroupIDs)
	_ = json.Unmarshal([]byte(tagsRaw), &a.AllowedDeviceTags)
	_ = json.Unmarshal([]byte(pluginsRaw), &a.AllowedPlugins)
	_ = json.Unmarshal([]byte(tplIDsRaw), &a.AllowedTemplateIDs)
	_ = json.Unmarshal([]byte(redirectURIsRaw), &a.OAuthRedirectURIs)
	if a.Scopes == nil {
		a.Scopes = []string{}
	}
	if a.AllowedGroupIDs == nil {
		a.AllowedGroupIDs = []string{}
	}
	if a.AllowedDeviceTags == nil {
		a.AllowedDeviceTags = []string{}
	}
	if a.AllowedPlugins == nil {
		a.AllowedPlugins = []string{}
	}
	if a.AllowedTemplateIDs == nil {
		a.AllowedTemplateIDs = []string{}
	}
	if a.OAuthRedirectURIs == nil {
		a.OAuthRedirectURIs = []string{}
	}
	if strings.TrimSpace(a.OAuthClientID) == "" {
		a.OAuthClientID = a.ID
	}
	return a, nil
}

func (r *Repository) CreateAgentIdentity(ctx context.Context, a *AgentIdentity) error {
	if a.ID == "" {
		a.ID = "agt-" + uuid.NewString()[:8]
	}
	now := nowRFC3339()
	if a.CreatedAt == "" {
		a.CreatedAt = now
	}
	a.UpdatedAt = now
	if a.AutonomyMode == "" {
		a.AutonomyMode = "approval_required"
	}
	if strings.TrimSpace(a.PublishMode) == "" {
		a.PublishMode = "draft_only"
	}
	if strings.TrimSpace(a.Status) == "" {
		a.Status = "active"
	}
	if a.MaxAffectedDevices < 0 {
		a.MaxAffectedDevices = 0
	}
	if a.RateLimitRPM <= 0 {
		a.RateLimitRPM = 60
	}
	if a.MaxMutationsPerHour <= 0 {
		a.MaxMutationsPerHour = 15
	}
	if a.DailyMutationQuota <= 0 {
		a.DailyMutationQuota = 100
	}
	if a.Scopes == nil {
		a.Scopes = []string{}
	}
	if a.AllowedGroupIDs == nil {
		a.AllowedGroupIDs = []string{}
	}
	if a.AllowedDeviceTags == nil {
		a.AllowedDeviceTags = []string{}
	}
	if a.AllowedPlugins == nil {
		a.AllowedPlugins = []string{}
	}
	if a.AllowedTemplateIDs == nil {
		a.AllowedTemplateIDs = []string{}
	}
	if a.OAuthRedirectURIs == nil {
		a.OAuthRedirectURIs = []string{}
	}
	if strings.TrimSpace(a.OAuthClientID) == "" {
		a.OAuthClientID = a.ID
	}
	if strings.TrimSpace(a.DelegatingUserID) == "" {
		a.DelegatingUserID = a.CreatedBy
	}
	scopesJSON, _ := json.Marshal(a.Scopes)
	groupsJSON, _ := json.Marshal(a.AllowedGroupIDs)
	tagsJSON, _ := json.Marshal(a.AllowedDeviceTags)
	pluginsJSON, _ := json.Marshal(a.AllowedPlugins)
	tplIDsJSON, _ := json.Marshal(a.AllowedTemplateIDs)
	redirectURIsJSON, _ := json.Marshal(a.OAuthRedirectURIs)
	reqSig := 0
	if a.RequireSignature {
		reqSig = 1
	}
	_, err := r.db.Exec(ctx, `
		INSERT INTO agent_identities (
			id, workspace_id, name, description, token_prefix, token_hash, signing_secret_enc,
			require_signature, scopes_json, autonomy_mode, publish_mode, status,
			quarantined_at, quarantine_reason,
			allowed_group_ids_json, allowed_tag_expr,
			allowed_device_tags_json, allowed_plugins_json, allowed_template_ids_json,
			max_affected_devices, rate_limit_rpm, max_mutations_per_hour, daily_mutation_quota,
			delegating_user_id, oauth_client_id, oauth_redirect_uris_json, oauth_client_secret_hash,
			expires_at, revoked_at, last_used_at, created_by, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		a.ID, a.WorkspaceID, a.Name, a.Description, a.TokenPrefix, a.TokenHash, a.SigningSecretEnc,
		reqSig, string(scopesJSON), a.AutonomyMode, a.PublishMode, a.Status,
		a.QuarantinedAt, a.QuarantineReason,
		string(groupsJSON), a.AllowedTagExpr,
		string(tagsJSON), string(pluginsJSON), string(tplIDsJSON),
		a.MaxAffectedDevices, a.RateLimitRPM, a.MaxMutationsPerHour, a.DailyMutationQuota,
		a.DelegatingUserID, a.OAuthClientID, string(redirectURIsJSON), a.OAuthClientSecretHash,
		a.ExpiresAt, a.RevokedAt, a.LastUsedAt, a.CreatedBy, a.CreatedAt, a.UpdatedAt,
	)
	return err
}

func (r *Repository) GetAgentIdentity(ctx context.Context, id string) (*AgentIdentity, error) {
	row := r.db.QueryRow(ctx, `SELECT `+agentIdentitySelectCols+` FROM agent_identities WHERE id = ?`, id)
	a, err := scanAgentIdentity(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &a, nil
}

func (r *Repository) GetAgentIdentityByTokenHash(ctx context.Context, tokenHash string) (*AgentIdentity, error) {
	row := r.db.QueryRow(ctx, `SELECT `+agentIdentitySelectCols+` FROM agent_identities WHERE token_hash = ?`, tokenHash)
	a, err := scanAgentIdentity(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &a, nil
}

func (r *Repository) ListAgentIdentities(ctx context.Context, workspaceID string) ([]AgentIdentity, error) {
	rows, err := r.db.Query(ctx, `SELECT `+agentIdentitySelectCols+` FROM agent_identities WHERE workspace_id = ? ORDER BY created_at DESC`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AgentIdentity{}
	for rows.Next() {
		item, err := scanAgentIdentity(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (r *Repository) UpdateAgentIdentityPolicy(ctx context.Context, a *AgentIdentity) error {
	a.UpdatedAt = nowRFC3339()
	if a.Scopes == nil {
		a.Scopes = []string{}
	}
	if a.AllowedGroupIDs == nil {
		a.AllowedGroupIDs = []string{}
	}
	if a.AllowedDeviceTags == nil {
		a.AllowedDeviceTags = []string{}
	}
	if a.AllowedPlugins == nil {
		a.AllowedPlugins = []string{}
	}
	if a.AllowedTemplateIDs == nil {
		a.AllowedTemplateIDs = []string{}
	}
	if a.OAuthRedirectURIs == nil {
		a.OAuthRedirectURIs = []string{}
	}
	if strings.TrimSpace(a.PublishMode) == "" {
		a.PublishMode = "draft_only"
	}
	if a.MaxMutationsPerHour <= 0 {
		a.MaxMutationsPerHour = 15
	}
	scopesJSON, _ := json.Marshal(a.Scopes)
	groupsJSON, _ := json.Marshal(a.AllowedGroupIDs)
	tagsJSON, _ := json.Marshal(a.AllowedDeviceTags)
	pluginsJSON, _ := json.Marshal(a.AllowedPlugins)
	tplIDsJSON, _ := json.Marshal(a.AllowedTemplateIDs)
	redirectURIsJSON, _ := json.Marshal(a.OAuthRedirectURIs)
	reqSig := 0
	if a.RequireSignature {
		reqSig = 1
	}
	_, err := r.db.Exec(ctx, `
		UPDATE agent_identities
		SET name = ?, description = ?, require_signature = ?, scopes_json = ?, autonomy_mode = ?,
		    publish_mode = ?, allowed_group_ids_json = ?, allowed_tag_expr = ?,
		    allowed_device_tags_json = ?, allowed_plugins_json = ?, allowed_template_ids_json = ?,
		    oauth_redirect_uris_json = ?,
		    max_affected_devices = ?, rate_limit_rpm = ?, max_mutations_per_hour = ?,
		    daily_mutation_quota = ?, expires_at = ?, updated_at = ?
		WHERE id = ? AND workspace_id = ?`,
		a.Name, a.Description, reqSig, string(scopesJSON), a.AutonomyMode,
		a.PublishMode, string(groupsJSON), a.AllowedTagExpr,
		string(tagsJSON), string(pluginsJSON), string(tplIDsJSON),
		string(redirectURIsJSON),
		a.MaxAffectedDevices, a.RateLimitRPM, a.MaxMutationsPerHour,
		a.DailyMutationQuota, a.ExpiresAt, a.UpdatedAt,
		a.ID, a.WorkspaceID,
	)
	return err
}

func (r *Repository) UpdateAgentOAuthClientSecretHash(ctx context.Context, workspaceID, agentID, secretHash string) error {
	now := nowRFC3339()
	_, err := r.db.Exec(ctx, `
		UPDATE agent_identities
		SET oauth_client_secret_hash = ?, updated_at = ?
		WHERE id = ? AND workspace_id = ?`,
		strings.TrimSpace(secretHash), now, agentID, workspaceID,
	)
	return err
}

func (r *Repository) TouchAgentLastUsed(ctx context.Context, id string) error {
	now := nowRFC3339()
	_, err := r.db.Exec(ctx, `UPDATE agent_identities SET last_used_at = ?, updated_at = ? WHERE id = ?`, now, now, id)
	return err
}

func (r *Repository) RotateAgentCredentials(ctx context.Context, workspaceID, id, tokenPrefix, tokenHash, signingSecretEnc string) error {
	now := nowRFC3339()
	_, err := r.db.Exec(ctx, `
		UPDATE agent_identities
		SET token_prefix = ?, token_hash = ?, signing_secret_enc = ?, updated_at = ?
		WHERE id = ? AND workspace_id = ?`,
		tokenPrefix, tokenHash, signingSecretEnc, now, id, workspaceID,
	)
	return err
}

func (r *Repository) RevokeAgentIdentity(ctx context.Context, workspaceID, id string) error {
	now := nowRFC3339()
	_, err := r.db.Exec(ctx, `UPDATE agent_identities SET revoked_at = ?, status = 'revoked', updated_at = ? WHERE id = ? AND workspace_id = ?`, now, now, id, workspaceID)
	if err == nil {
		_, _ = r.RevokeAllAgentOAuthTokens(ctx, workspaceID, id)
	}
	return err
}

func (r *Repository) DeleteAgentIdentity(ctx context.Context, workspaceID, id string) error {
	_, err := r.db.Exec(ctx, `DELETE FROM agent_identities WHERE id = ? AND workspace_id = ?`, id, workspaceID)
	return err
}

func (r *Repository) RevokeAllWorkspaceAgents(ctx context.Context, workspaceID string) error {
	now := nowRFC3339()
	_, err := r.db.Exec(ctx, `UPDATE agent_identities SET revoked_at = ?, status = 'revoked', updated_at = ? WHERE workspace_id = ? AND revoked_at = ''`, now, now, workspaceID)
	if err == nil {
		_, _ = r.db.Exec(ctx, `UPDATE agent_oauth_tokens SET revoked_at = ? WHERE workspace_id = ? AND revoked_at = ''`, now, workspaceID)
	}
	return err
}

const agentChangeSetSelectCols = `id, COALESCE(draft_id,''), workspace_id, agent_id, agent_name, protocol, COALESCE(idempotency_key,''),
	title, COALESCE(rationale,''), COALESCE(intent_reason,''), COALESCE(delegating_user_id,''),
	operations_json, plan_hash, COALESCE(simulation_json,'{}'),
	COALESCE(rollback_snapshot_json,'{}'),
	COALESCE(preview_png_sha256,''), COALESCE(preview_width, 1920), COALESCE(preview_height, 1080), COALESCE(preview_orientation,'landscape'),
	COALESCE(manifest_sequence_number, 0),
	status, COALESCE(approval_request_id,''),
	affected_devices, COALESCE(committed_at,''), COALESCE(rolled_back_at,''), COALESCE(error_message,''),
	created_at, updated_at`

func scanAgentChangeSet(sc interface{ Scan(...any) error }) (AgentChangeSet, error) {
	var cs AgentChangeSet
	var seqInt int64
	err := sc.Scan(
		&cs.ID, &cs.DraftID, &cs.WorkspaceID, &cs.AgentID, &cs.AgentName, &cs.Protocol, &cs.IdempotencyKey,
		&cs.Title, &cs.Rationale, &cs.IntentReason, &cs.DelegatingUserID,
		&cs.OperationsJSON, &cs.PlanHash, &cs.SimulationJSON,
		&cs.RollbackSnapshotJSON,
		&cs.PreviewPNGSHA256, &cs.PreviewWidth, &cs.PreviewHeight, &cs.PreviewOrientation,
		&seqInt,
		&cs.Status, &cs.ApprovalRequestID,
		&cs.AffectedDevices, &cs.CommittedAt, &cs.RolledBackAt, &cs.ErrorMessage,
		&cs.CreatedAt, &cs.UpdatedAt,
	)
	if err != nil {
		return cs, err
	}
	if seqInt > 0 {
		cs.ManifestSequenceNumber = uint64(seqInt)
	}
	if cs.DraftID != "" && cs.PreviewPNGSHA256 != "" {
		cs.PreviewURL = "/api/v1/agents/drafts/" + cs.DraftID + "/preview.png"
	}
	if cs.OperationsJSON != "" {
		_ = json.Unmarshal([]byte(cs.OperationsJSON), &cs.Operations)
	}
	if cs.Operations == nil {
		cs.Operations = []AgentOperation{}
	}
	if strings.TrimSpace(cs.SimulationJSON) != "" {
		cs.Simulation = json.RawMessage(cs.SimulationJSON)
	}
	return cs, nil
}

func (r *Repository) SaveAgentChangeSet(ctx context.Context, cs *AgentChangeSet) error {
	if cs.ID == "" {
		cs.ID = "acs-" + uuid.NewString()[:8]
	}
	if strings.TrimSpace(cs.DraftID) == "" {
		cs.DraftID = "drf-" + uuid.NewString()[:8]
	}
	now := nowRFC3339()
	if cs.CreatedAt == "" {
		cs.CreatedAt = now
	}
	cs.UpdatedAt = now
	if cs.Status == "" {
		cs.Status = "staged"
	}
	if cs.OperationsJSON == "" {
		raw, _ := json.Marshal(cs.Operations)
		cs.OperationsJSON = string(raw)
	}
	if cs.SimulationJSON == "" && len(cs.Simulation) > 0 {
		cs.SimulationJSON = string(cs.Simulation)
	}
	if cs.SimulationJSON == "" {
		cs.SimulationJSON = "{}"
	}
	if cs.RollbackSnapshotJSON == "" {
		cs.RollbackSnapshotJSON = "{}"
	}
	if cs.PreviewWidth <= 0 {
		cs.PreviewWidth = 1920
	}
	if cs.PreviewHeight <= 0 {
		cs.PreviewHeight = 1080
	}
	if strings.TrimSpace(cs.PreviewOrientation) == "" {
		cs.PreviewOrientation = "landscape"
	}
	if cs.PreviewPNGSHA256 != "" {
		cs.PreviewURL = "/api/v1/agents/drafts/" + cs.DraftID + "/preview.png"
	}
	_, err := r.db.Exec(ctx, `
		INSERT INTO agent_changesets (
			id, draft_id, workspace_id, agent_id, agent_name, protocol, idempotency_key,
			title, rationale, intent_reason, delegating_user_id,
			operations_json, plan_hash, simulation_json,
			rollback_snapshot_json, preview_png_sha256, preview_width, preview_height, preview_orientation,
			manifest_sequence_number, status, approval_request_id, affected_devices,
			committed_at, rolled_back_at, error_message, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			draft_id = excluded.draft_id,
			title = excluded.title,
			rationale = excluded.rationale,
			intent_reason = excluded.intent_reason,
			delegating_user_id = excluded.delegating_user_id,
			operations_json = excluded.operations_json,
			plan_hash = excluded.plan_hash,
			simulation_json = excluded.simulation_json,
			rollback_snapshot_json = excluded.rollback_snapshot_json,
			preview_png_sha256 = excluded.preview_png_sha256,
			preview_width = excluded.preview_width,
			preview_height = excluded.preview_height,
			preview_orientation = excluded.preview_orientation,
			manifest_sequence_number = excluded.manifest_sequence_number,
			status = excluded.status,
			approval_request_id = excluded.approval_request_id,
			affected_devices = excluded.affected_devices,
			committed_at = excluded.committed_at,
			rolled_back_at = excluded.rolled_back_at,
			error_message = excluded.error_message,
			updated_at = excluded.updated_at`,
		cs.ID, cs.DraftID, cs.WorkspaceID, cs.AgentID, cs.AgentName, cs.Protocol, cs.IdempotencyKey,
		cs.Title, cs.Rationale, cs.IntentReason, cs.DelegatingUserID,
		cs.OperationsJSON, cs.PlanHash, cs.SimulationJSON,
		cs.RollbackSnapshotJSON, cs.PreviewPNGSHA256, cs.PreviewWidth, cs.PreviewHeight, cs.PreviewOrientation,
		int64(cs.ManifestSequenceNumber), cs.Status, cs.ApprovalRequestID, cs.AffectedDevices,
		cs.CommittedAt, cs.RolledBackAt, cs.ErrorMessage, cs.CreatedAt, cs.UpdatedAt,
	)
	return err
}

func (r *Repository) GetAgentChangeSet(ctx context.Context, id string) (*AgentChangeSet, error) {
	row := r.db.QueryRow(ctx, `SELECT `+agentChangeSetSelectCols+` FROM agent_changesets WHERE id = ?`, id)
	cs, err := scanAgentChangeSet(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &cs, nil
}

func (r *Repository) GetAgentChangeSetByIdempotencyKey(ctx context.Context, workspaceID, agentID, key string) (*AgentChangeSet, error) {
	if strings.TrimSpace(key) == "" {
		return nil, ErrNotFound
	}
	row := r.db.QueryRow(ctx, `SELECT `+agentChangeSetSelectCols+` FROM agent_changesets WHERE workspace_id = ? AND agent_id = ? AND idempotency_key = ? ORDER BY created_at DESC LIMIT 1`,
		workspaceID, agentID, key)
	cs, err := scanAgentChangeSet(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &cs, nil
}

func (r *Repository) ListAgentChangeSets(ctx context.Context, workspaceID string, limit int) ([]AgentChangeSet, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := r.db.Query(ctx, `SELECT `+agentChangeSetSelectCols+` FROM agent_changesets WHERE workspace_id = ? ORDER BY created_at DESC LIMIT ?`, workspaceID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AgentChangeSet{}
	for rows.Next() {
		item, err := scanAgentChangeSet(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (r *Repository) CountAgentMutationsToday(ctx context.Context, workspaceID, agentID string) (int, error) {
	dayStart := time.Now().UTC().Format("2006-01-02") + "T00:00:00Z"
	var count int
	err := r.db.QueryRow(ctx, `
		SELECT COUNT(1) FROM agent_changesets
		WHERE workspace_id = ? AND agent_id = ? AND status IN ('committed', 'pending_approval') AND created_at >= ?`,
		workspaceID, agentID, dayStart,
	).Scan(&count)
	return count, err
}

func (r *Repository) AddAgentActionLog(ctx context.Context, logEntry *AgentActionLog) error {
	if logEntry.ID == "" {
		logEntry.ID = "aal-" + uuid.NewString()[:8]
	}
	if logEntry.CreatedAt == "" {
		logEntry.CreatedAt = nowRFC3339()
	}
	_, err := r.db.Exec(ctx, `
		INSERT INTO agent_action_logs (
			id, workspace_id, agent_id, agent_name, session_id, protocol,
			method, changeset_id, decision, reason, affected_devices, duration_ms, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		logEntry.ID, logEntry.WorkspaceID, logEntry.AgentID, logEntry.AgentName, logEntry.SessionID,
		logEntry.Protocol, logEntry.Method, logEntry.ChangesetID, logEntry.Decision,
		logEntry.Reason, logEntry.AffectedDevices, logEntry.DurationMs, logEntry.CreatedAt,
	)
	return err
}

func (r *Repository) ListAgentActionLogs(ctx context.Context, workspaceID string, limit int) ([]AgentActionLog, error) {
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	rows, err := r.db.Query(ctx, `
		SELECT id, workspace_id, COALESCE(agent_id,''), COALESCE(agent_name,''), COALESCE(session_id,''),
		       protocol, method, COALESCE(changeset_id,''), decision, COALESCE(reason,''),
		       affected_devices, duration_ms, created_at
		FROM agent_action_logs WHERE workspace_id = ? ORDER BY created_at DESC LIMIT ?`, workspaceID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AgentActionLog{}
	for rows.Next() {
		var item AgentActionLog
		if err := rows.Scan(
			&item.ID, &item.WorkspaceID, &item.AgentID, &item.AgentName, &item.SessionID,
			&item.Protocol, &item.Method, &item.ChangesetID, &item.Decision, &item.Reason,
			&item.AffectedDevices, &item.DurationMs, &item.CreatedAt,
		); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (r *Repository) RestorePlaylistWithID(ctx context.Context, p *Playlist) error {
	if p == nil || strings.TrimSpace(p.ID) == "" {
		return errors.New("playlist id required")
	}
	if _, err := r.GetPlaylist(ctx, p.ID); errors.Is(err, ErrNotFound) {
		itemsRaw, _ := json.Marshal(p.Items)
		now := nowRFC3339()
		if p.CreatedAt == "" {
			p.CreatedAt = now
		}
		p.UpdatedAt = now
		_, insErr := r.db.Exec(ctx, `
			INSERT INTO playlists (id, workspace_id, name, sync_enabled, epoch_anchor_ms, default_transition, default_transition_direction, items_json, smart_rule, smart_sort, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			p.ID, p.WorkspaceID, p.Name, p.SyncEnabled, p.EpochAnchorMs, p.DefaultTransition, p.DefaultTransitionDirection, string(itemsRaw), p.SmartRule, p.SmartSort, p.CreatedAt, p.UpdatedAt,
		)
		return insErr
	}
	return r.SavePlaylist(ctx, p)
}

func (r *Repository) RestoreTemplateScheduleWithID(ctx context.Context, ts *TemplateSchedule) error {
	if ts == nil || strings.TrimSpace(ts.ID) == "" {
		return errors.New("schedule id required")
	}
	if _, err := r.GetTemplateSchedule(ctx, ts.ID); errors.Is(err, ErrNotFound) {
		devRaw, _ := json.Marshal(ts.TargetDeviceIDs)
		daysRaw, _ := json.Marshal(ts.DaysOfWeek)
		enabledInt := 0
		if ts.Enabled {
			enabledInt = 1
		}
		if ts.CreatedAt == "" {
			ts.CreatedAt = nowRFC3339()
		}
		_, insErr := r.db.Exec(ctx, `
			INSERT INTO template_schedules (
				id, workspace_id, name, template_id, target_device_ids_json, target_tag_expr,
				start_date, end_date, days_of_week_json, start_hhmm, end_hhmm, time_mode, priority, enabled, created_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			ts.ID, ts.WorkspaceID, ts.Name, ts.TemplateID, string(devRaw), ts.TargetTagExpr,
			ts.StartDate, ts.EndDate, string(daysRaw), ts.StartHHMM, ts.EndHHMM, ts.TimeMode, ts.Priority, enabledInt, ts.CreatedAt,
		)
		return insErr
	}
	return r.SaveTemplateSchedule(ctx, ts)
}

func (r *Repository) RestoreZoneOverrideWithID(ctx context.Context, ov *ZoneOverride) error {
	if ov == nil || strings.TrimSpace(ov.ID) == "" {
		return errors.New("override id required")
	}
	if _, err := r.GetZoneOverride(ctx, ov.ID); errors.Is(err, ErrNotFound) {
		targetsRaw, _ := json.Marshal(ov.TargetDeviceIDs)
		if ov.CreatedAt == "" {
			ov.CreatedAt = nowRFC3339()
		}
		_, insErr := r.db.Exec(ctx, `
			INSERT INTO zone_overrides (
				id, workspace_id, name, zone_id, template_id, target_device_ids_json,
				media_id, media_type, url, start_time_utc, end_time_utc,
				recurrence_rule, daily_start_hhmm, daily_end_hhmm, time_mode, priority, target_tag_expr, enabled, created_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			ov.ID, ov.WorkspaceID, ov.Name, ov.ZoneID, ov.TemplateID, string(targetsRaw),
			ov.MediaID, ov.MediaType, ov.URL, ov.StartTimeUTC, ov.EndTimeUTC,
			ov.RecurrenceRule, ov.DailyStartHHMM, ov.DailyEndHHMM, ov.TimeMode, ov.Priority, ov.TargetTagExpr, ov.Enabled, ov.CreatedAt,
		)
		return insErr
	}
	return r.SaveZoneOverride(ctx, ov)
}
