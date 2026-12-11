package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"

	"github.com/google/uuid"
)

// AgentOAuthCode stores a single-use OAuth 2.1 PKCE (S256) authorization code.
type AgentOAuthCode struct {
	CodeHash            string   `json:"-"`
	WorkspaceID         string   `json:"workspace_id"`
	AgentID             string   `json:"agent_id"`
	DelegatingUserID    string   `json:"delegating_user_id"`
	ClientID            string   `json:"client_id"`
	RedirectURI         string   `json:"redirect_uri"`
	CodeChallenge       string   `json:"code_challenge"`
	CodeChallengeMethod string   `json:"code_challenge_method"`
	Scopes              []string `json:"scopes"`
	Resource            string   `json:"resource,omitempty"`
	ExpiresAt           string   `json:"expires_at"`
	ConsumedAt          string   `json:"consumed_at,omitempty"`
	CreatedAt           string   `json:"created_at"`
}

// AgentOAuthToken stores a short-lived OAuth 2.1 access token and single-use rotating refresh token.
type AgentOAuthToken struct {
	ID               string   `json:"id"`
	WorkspaceID      string   `json:"workspace_id"`
	AgentID          string   `json:"agent_id"`
	DelegatingUserID string   `json:"delegating_user_id"`
	AccessTokenHash  string   `json:"-"`
	RefreshTokenHash string   `json:"-"`
	Scopes           []string `json:"scopes"`
	Resource         string   `json:"resource,omitempty"`
	AccessExpiresAt  string   `json:"access_expires_at"`
	RefreshExpiresAt string   `json:"refresh_expires_at"`
	RotatedAt        string   `json:"rotated_at,omitempty"`
	RevokedAt        string   `json:"revoked_at,omitempty"`
	CreatedAt        string   `json:"created_at"`
}

// AgentA2ATask persists asynchronous A2A multi-step tasks and their state transition history.
type AgentA2ATask struct {
	ID                string `json:"id"`
	ContextID         string `json:"context_id,omitempty"`
	WorkspaceID       string `json:"workspace_id"`
	AgentID           string `json:"agent_id"`
	ChangesetID       string `json:"changeset_id,omitempty"`
	DraftID           string `json:"draft_id,omitempty"`
	State             string `json:"state"`
	Message           string `json:"message,omitempty"`
	IntentReason      string `json:"intent_reason,omitempty"`
	StatusHistoryJSON string `json:"status_history_json"`
	HistoryJSON       string `json:"history_json"`
	ArtifactsJSON     string `json:"artifacts_json"`
	CreatedAt         string `json:"created_at"`
	UpdatedAt         string `json:"updated_at"`
}

func (r *Repository) QuarantineAgentIdentity(ctx context.Context, workspaceID, agentID, reason string) error {
	now := nowRFC3339()
	_, err := r.db.Exec(ctx, `
		UPDATE agent_identities
		SET status = 'quarantined', quarantined_at = ?, quarantine_reason = ?, updated_at = ?
		WHERE id = ? AND workspace_id = ?`,
		now, strings.TrimSpace(reason), now, agentID, workspaceID,
	)
	return err
}

func (r *Repository) UnquarantineAgentIdentity(ctx context.Context, workspaceID, agentID string) error {
	now := nowRFC3339()
	_, err := r.db.Exec(ctx, `
		UPDATE agent_identities
		SET status = CASE WHEN COALESCE(revoked_at, '') != '' THEN 'revoked' ELSE 'active' END,
		    quarantined_at = '', quarantine_reason = '', updated_at = ?
		WHERE id = ? AND workspace_id = ?`,
		now, agentID, workspaceID,
	)
	if err == nil {
		_ = r.ClearAgentValidationEvents(ctx, workspaceID, agentID)
		_ = r.ClearAgentMutationEvents(ctx, workspaceID, agentID)
	}
	return err
}

func (r *Repository) GetAgentIdentityByOAuthClientGlobal(ctx context.Context, clientID string) (*AgentIdentity, error) {
	row := r.db.QueryRow(ctx, `
		SELECT `+agentIdentitySelectCols+`
		FROM agent_identities
		WHERE id = ? OR oauth_client_id = ?
		LIMIT 1`, clientID, clientID)
	a, err := scanAgentIdentity(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &a, nil
}

func (r *Repository) GetAgentIdentityByOAuthClient(ctx context.Context, workspaceID, clientID string) (*AgentIdentity, error) {
	row := r.db.QueryRow(ctx, `
		SELECT `+agentIdentitySelectCols+`
		FROM agent_identities
		WHERE workspace_id = ? AND (id = ? OR oauth_client_id = ?)
		LIMIT 1`, workspaceID, clientID, clientID)
	a, err := scanAgentIdentity(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &a, nil
}

func (r *Repository) GetAgentChangeSetByDraftID(ctx context.Context, workspaceID, draftID string) (*AgentChangeSet, error) {
	if strings.TrimSpace(draftID) == "" {
		return nil, ErrNotFound
	}
	var row *sql.Row
	if workspaceID != "" {
		row = r.db.QueryRow(ctx, `SELECT `+agentChangeSetSelectCols+` FROM agent_changesets WHERE workspace_id = ? AND (draft_id = ? OR id = ?) LIMIT 1`,
			workspaceID, draftID, draftID)
	} else {
		row = r.db.QueryRow(ctx, `SELECT `+agentChangeSetSelectCols+` FROM agent_changesets WHERE draft_id = ? OR id = ? LIMIT 1`,
			draftID, draftID)
	}
	cs, err := scanAgentChangeSet(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &cs, nil
}

func (r *Repository) DeletePendingAgentDrafts(ctx context.Context, workspaceID, agentID string) (int, error) {
	rows, err := r.db.Query(ctx, `
		SELECT id, COALESCE(approval_request_id,'')
		FROM agent_changesets
		WHERE workspace_id = ? AND agent_id = ? AND status IN ('staged', 'pending_approval')`,
		workspaceID, agentID,
	)
	if err != nil {
		return 0, err
	}
	var csIDs []string
	var arIDs []string
	for rows.Next() {
		var csID, arID string
		if sErr := rows.Scan(&csID, &arID); sErr == nil {
			csIDs = append(csIDs, csID)
			if strings.TrimSpace(arID) != "" {
				arIDs = append(arIDs, arID)
			}
		}
	}
	_ = rows.Close()

	for _, arID := range arIDs {
		_, _ = r.db.Exec(ctx, `DELETE FROM approval_requests WHERE id = ? AND workspace_id = ? AND status = 'pending_approval'`, arID, workspaceID)
	}
	deleted := 0
	for _, csID := range csIDs {
		if res, dErr := r.db.Exec(ctx, `DELETE FROM agent_changesets WHERE id = ? AND workspace_id = ?`, csID, workspaceID); dErr == nil {
			if n, _ := res.RowsAffected(); n > 0 {
				deleted += int(n)
			}
		}
	}
	return deleted, nil
}

func (r *Repository) ListAutoCommittedAgentChangeSetsDesc(ctx context.Context, workspaceID, agentID string) ([]AgentChangeSet, error) {
	rows, err := r.db.Query(ctx, `
		SELECT `+agentChangeSetSelectCols+`
		FROM agent_changesets
		WHERE workspace_id = ? AND agent_id = ? AND status = 'committed' AND COALESCE(approval_request_id, '') = ''
		ORDER BY committed_at DESC, created_at DESC`,
		workspaceID, agentID,
	)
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

func (r *Repository) CountAgentMutationsLastHour(ctx context.Context, workspaceID, agentID, sinceRFC3339 string) (int, error) {
	var count int
	err := r.db.QueryRow(ctx, `
		SELECT COUNT(1) FROM agent_changesets
		WHERE workspace_id = ? AND agent_id = ? AND status IN ('staged', 'committed', 'pending_approval') AND created_at >= ?`,
		workspaceID, agentID, sinceRFC3339,
	).Scan(&count)
	return count, err
}

func (r *Repository) CreateAgentOAuthCode(ctx context.Context, c *AgentOAuthCode) error {
	if c.CreatedAt == "" {
		c.CreatedAt = nowRFC3339()
	}
	if c.CodeChallengeMethod == "" {
		c.CodeChallengeMethod = "S256"
	}
	scopesJSON, _ := json.Marshal(c.Scopes)
	_, err := r.db.Exec(ctx, `
		INSERT INTO agent_oauth_codes (
			code_hash, workspace_id, agent_id, delegating_user_id, client_id, redirect_uri,
			code_challenge, code_challenge_method, scopes_json, resource, expires_at, consumed_at, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		c.CodeHash, c.WorkspaceID, c.AgentID, c.DelegatingUserID, c.ClientID, c.RedirectURI,
		c.CodeChallenge, c.CodeChallengeMethod, string(scopesJSON), strings.TrimSpace(c.Resource), c.ExpiresAt, c.ConsumedAt, c.CreatedAt,
	)
	return err
}

func (r *Repository) GetAgentOAuthCode(ctx context.Context, codeHash string) (*AgentOAuthCode, error) {
	var c AgentOAuthCode
	var scopesRaw string
	err := r.db.QueryRow(ctx, `
		SELECT code_hash, workspace_id, agent_id, COALESCE(delegating_user_id,''), client_id, redirect_uri,
		       code_challenge, code_challenge_method, COALESCE(scopes_json,'[]'), COALESCE(resource,''), expires_at, COALESCE(consumed_at,''), created_at
		FROM agent_oauth_codes WHERE code_hash = ?`, codeHash).
		Scan(&c.CodeHash, &c.WorkspaceID, &c.AgentID, &c.DelegatingUserID, &c.ClientID, &c.RedirectURI,
			&c.CodeChallenge, &c.CodeChallengeMethod, &scopesRaw, &c.Resource, &c.ExpiresAt, &c.ConsumedAt, &c.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	_ = json.Unmarshal([]byte(scopesRaw), &c.Scopes)
	return &c, nil
}

func (r *Repository) ConsumeAgentOAuthCode(ctx context.Context, codeHash string) (bool, error) {
	now := nowRFC3339()
	res, err := r.db.Exec(ctx, `UPDATE agent_oauth_codes SET consumed_at = ? WHERE code_hash = ? AND COALESCE(consumed_at,'') = ''`, now, codeHash)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

func (r *Repository) CreateAgentOAuthToken(ctx context.Context, tok *AgentOAuthToken) error {
	if tok.ID == "" {
		tok.ID = "aot-" + uuid.NewString()[:8]
	}
	if tok.CreatedAt == "" {
		tok.CreatedAt = nowRFC3339()
	}
	scopesJSON, _ := json.Marshal(tok.Scopes)
	_, err := r.db.Exec(ctx, `
		INSERT INTO agent_oauth_tokens (
			id, workspace_id, agent_id, delegating_user_id, access_token_hash, refresh_token_hash,
			scopes_json, resource, access_expires_at, refresh_expires_at, rotated_at, revoked_at, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		tok.ID, tok.WorkspaceID, tok.AgentID, tok.DelegatingUserID, tok.AccessTokenHash, tok.RefreshTokenHash,
		string(scopesJSON), strings.TrimSpace(tok.Resource), tok.AccessExpiresAt, tok.RefreshExpiresAt, tok.RotatedAt, tok.RevokedAt, tok.CreatedAt,
	)
	return err
}

func scanAgentOAuthToken(sc interface{ Scan(...any) error }) (*AgentOAuthToken, error) {
	var t AgentOAuthToken
	var scopesRaw string
	err := sc.Scan(
		&t.ID, &t.WorkspaceID, &t.AgentID, &t.DelegatingUserID, &t.AccessTokenHash, &t.RefreshTokenHash,
		&scopesRaw, &t.Resource, &t.AccessExpiresAt, &t.RefreshExpiresAt, &t.RotatedAt, &t.RevokedAt, &t.CreatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	_ = json.Unmarshal([]byte(scopesRaw), &t.Scopes)
	return &t, nil
}

func (r *Repository) GetAgentOAuthTokenByAccessHash(ctx context.Context, accessHash string) (*AgentOAuthToken, error) {
	row := r.db.QueryRow(ctx, `
		SELECT id, workspace_id, agent_id, COALESCE(delegating_user_id,''), access_token_hash, refresh_token_hash,
		       COALESCE(scopes_json,'[]'), COALESCE(resource,''), access_expires_at, refresh_expires_at, COALESCE(rotated_at,''), COALESCE(revoked_at,''), created_at
		FROM agent_oauth_tokens WHERE access_token_hash = ?`, accessHash)
	return scanAgentOAuthToken(row)
}

func (r *Repository) GetAgentOAuthTokenByRefreshHash(ctx context.Context, refreshHash string) (*AgentOAuthToken, error) {
	row := r.db.QueryRow(ctx, `
		SELECT id, workspace_id, agent_id, COALESCE(delegating_user_id,''), access_token_hash, refresh_token_hash,
		       COALESCE(scopes_json,'[]'), COALESCE(resource,''), access_expires_at, refresh_expires_at, COALESCE(rotated_at,''), COALESCE(revoked_at,''), created_at
		FROM agent_oauth_tokens WHERE refresh_token_hash = ?`, refreshHash)
	return scanAgentOAuthToken(row)
}

func (r *Repository) MarkAgentOAuthTokenRotated(ctx context.Context, tokenID string) (bool, error) {
	now := nowRFC3339()
	res, err := r.db.Exec(ctx, `UPDATE agent_oauth_tokens SET rotated_at = ? WHERE id = ? AND COALESCE(rotated_at,'') = '' AND COALESCE(revoked_at,'') = ''`, now, tokenID)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

func (r *Repository) RevokeAgentOAuthTokenByHash(ctx context.Context, hash string) error {
	now := nowRFC3339()
	_, err := r.db.Exec(ctx, `UPDATE agent_oauth_tokens SET revoked_at = ? WHERE (access_token_hash = ? OR refresh_token_hash = ?) AND COALESCE(revoked_at,'') = ''`, now, hash, hash)
	return err
}

func (r *Repository) RevokeAllAgentOAuthTokens(ctx context.Context, workspaceID, agentID string) (int, error) {
	now := nowRFC3339()
	res, err := r.db.Exec(ctx, `UPDATE agent_oauth_tokens SET revoked_at = ? WHERE workspace_id = ? AND agent_id = ? AND COALESCE(revoked_at,'') = ''`, now, workspaceID, agentID)
	_, _ = r.db.Exec(ctx, `UPDATE agent_oauth_codes SET consumed_at = ? WHERE workspace_id = ? AND agent_id = ? AND COALESCE(consumed_at,'') = ''`, now, workspaceID, agentID)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return int(n), nil
}

func (r *Repository) SaveAgentA2ATask(ctx context.Context, t *AgentA2ATask) error {
	now := nowRFC3339()
	if t.CreatedAt == "" {
		t.CreatedAt = now
	}
	t.UpdatedAt = now
	if t.StatusHistoryJSON == "" {
		t.StatusHistoryJSON = "[]"
	}
	if t.HistoryJSON == "" {
		t.HistoryJSON = "[]"
	}
	if t.ArtifactsJSON == "" {
		t.ArtifactsJSON = "[]"
	}
	_, err := r.db.Exec(ctx, `
		INSERT INTO agent_a2a_tasks (
			id, context_id, workspace_id, agent_id, changeset_id, draft_id,
			state, message, intent_reason, status_history_json, history_json, artifacts_json,
			created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			changeset_id = excluded.changeset_id,
			draft_id = excluded.draft_id,
			state = excluded.state,
			message = excluded.message,
			intent_reason = excluded.intent_reason,
			status_history_json = excluded.status_history_json,
			history_json = excluded.history_json,
			artifacts_json = excluded.artifacts_json,
			updated_at = excluded.updated_at`,
		t.ID, t.ContextID, t.WorkspaceID, t.AgentID, t.ChangesetID, t.DraftID,
		t.State, t.Message, t.IntentReason, t.StatusHistoryJSON, t.HistoryJSON, t.ArtifactsJSON,
		t.CreatedAt, t.UpdatedAt,
	)
	return err
}

func (r *Repository) GetAgentA2ATask(ctx context.Context, workspaceID, id string) (*AgentA2ATask, error) {
	var t AgentA2ATask
	err := r.db.QueryRow(ctx, `
		SELECT id, COALESCE(context_id,''), workspace_id, agent_id, COALESCE(changeset_id,''), COALESCE(draft_id,''),
		       state, COALESCE(message,''), COALESCE(intent_reason,''),
		       COALESCE(status_history_json,'[]'), COALESCE(history_json,'[]'), COALESCE(artifacts_json,'[]'),
		       created_at, updated_at
		FROM agent_a2a_tasks WHERE id = ? AND workspace_id = ?`, id, workspaceID).
		Scan(&t.ID, &t.ContextID, &t.WorkspaceID, &t.AgentID, &t.ChangesetID, &t.DraftID,
			&t.State, &t.Message, &t.IntentReason,
			&t.StatusHistoryJSON, &t.HistoryJSON, &t.ArtifactsJSON,
			&t.CreatedAt, &t.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &t, nil
}

func (r *Repository) FailPendingA2ATasksForAgent(ctx context.Context, workspaceID, agentID, reason string) error {
	now := nowRFC3339()
	_, err := r.db.Exec(ctx, `
		UPDATE agent_a2a_tasks
		SET state = 'failed', message = ?, updated_at = ?
		WHERE workspace_id = ? AND agent_id = ? AND state IN ('submitted', 'working', 'input-required')`,
		reason, now, workspaceID, agentID,
	)
	return err
}

func (r *Repository) RecordAgentValidationEvent(ctx context.Context, workspaceID, agentID, reason string) error {
	_, err := r.db.Exec(ctx, `
		INSERT INTO agent_validation_events (id, workspace_id, agent_id, reason, created_at)
		VALUES (?, ?, ?, ?, ?)`,
		"ave-"+uuid.NewString(), workspaceID, agentID, strings.TrimSpace(reason), nowRFC3339(),
	)
	return err
}

func (r *Repository) CountAgentValidationEventsSince(ctx context.Context, workspaceID, agentID, sinceRFC3339 string) (int, error) {
	var count int
	err := r.db.QueryRow(ctx, `
		SELECT COUNT(1) FROM agent_validation_events
		WHERE workspace_id = ? AND agent_id = ? AND created_at >= ?`,
		workspaceID, agentID, sinceRFC3339,
	).Scan(&count)
	return count, err
}

func (r *Repository) ClearAgentValidationEvents(ctx context.Context, workspaceID, agentID string) error {
	_, err := r.db.Exec(ctx, `DELETE FROM agent_validation_events WHERE workspace_id = ? AND agent_id = ?`, workspaceID, agentID)
	return err
}

func (r *Repository) RecordAgentMutationEvent(ctx context.Context, workspaceID, agentID, action string) error {
	_, err := r.db.Exec(ctx, `
		INSERT INTO agent_mutation_events (id, workspace_id, agent_id, action, created_at)
		VALUES (?, ?, ?, ?, ?)`,
		"ame-"+uuid.NewString(), workspaceID, agentID, strings.TrimSpace(action), nowRFC3339(),
	)
	return err
}

func (r *Repository) CountAgentMutationEventsSince(ctx context.Context, workspaceID, agentID, sinceRFC3339 string) (int, error) {
	var count int
	err := r.db.QueryRow(ctx, `
		SELECT COUNT(1) FROM agent_mutation_events
		WHERE workspace_id = ? AND agent_id = ? AND created_at >= ?`,
		workspaceID, agentID, sinceRFC3339,
	).Scan(&count)
	return count, err
}

func (r *Repository) ClearAgentMutationEvents(ctx context.Context, workspaceID, agentID string) error {
	_, err := r.db.Exec(ctx, `DELETE FROM agent_mutation_events WHERE workspace_id = ? AND agent_id = ?`, workspaceID, agentID)
	return err
}
