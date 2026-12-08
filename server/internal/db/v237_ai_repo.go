package db

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
)

type AIProviderConnection struct {
	ID                     string `json:"id"`
	WorkspaceID            string `json:"workspace_id"`
	Name                   string `json:"name"`
	ProviderType           string `json:"provider_type"` // openai | google_gemini | google_vertex | azure_openai | bfl_flux | stability | ideogram | recraft | openrouter | local_openai
	AuthMode               string `json:"auth_mode"`     // api_key | oauth2 | service_account | entra_oauth | local
	APIKeyEnc              string `json:"-"`
	OAuthClientID          string `json:"oauth_client_id"`
	OAuthClientSecretEnc   string `json:"-"`
	OAuthAccessTokenEnc    string `json:"-"`
	OAuthRefreshTokenEnc   string `json:"-"`
	OAuthTokenExpiresAt    string `json:"oauth_token_expires_at"`
	OAuthAuthURL           string `json:"oauth_auth_url"`
	OAuthTokenURL          string `json:"oauth_token_url"`
	OAuthScope             string `json:"oauth_scope"`
	ServiceAccountJSONEnc  string `json:"-"`
	ProjectID              string `json:"project_id"`
	Region                 string `json:"region"`
	EndpointURL            string `json:"endpoint_url"`
	DefaultModel           string `json:"default_model"`
	OrgID                  string `json:"org_id"`
	DailyLimit             int    `json:"daily_limit"`
	MonthlyLimit           int    `json:"monthly_limit"`
	Enabled                bool   `json:"enabled"`
	IsDefault              bool   `json:"is_default"`
	LastTestedAt           string `json:"last_tested_at"`
	LastError              string `json:"last_error"`
	CreatedAt              string `json:"created_at"`
	UpdatedAt              string `json:"updated_at"`

	// Computed public flags (never expose decrypted secret values)
	HasAPIKey         bool `json:"has_api_key"`
	HasOAuthSecret    bool `json:"has_oauth_secret"`
	HasOAuthToken     bool `json:"has_oauth_token"`
	HasServiceAccount bool `json:"has_service_account"`
	UsedToday         int  `json:"used_today"`
	UsedMonth         int  `json:"used_month"`
}

type AIOAuthState struct {
	State        string `json:"state"`
	WorkspaceID  string `json:"workspace_id"`
	ConnectionID string `json:"connection_id"`
	CodeVerifier string `json:"code_verifier"`
	RedirectURI  string `json:"redirect_uri"`
	CreatedBy    string `json:"created_by"`
	ExpiresAt    string `json:"expires_at"`
	CreatedAt    string `json:"created_at"`
}

type AIGeneration struct {
	ID             string  `json:"id"`
	WorkspaceID    string  `json:"workspace_id"`
	ConnectionID   string  `json:"connection_id"`
	ProviderType   string  `json:"provider_type"`
	Model          string  `json:"model"`
	Mode           string  `json:"mode"` // text2img | img2img
	Prompt         string  `json:"prompt"`
	NegativePrompt string  `json:"negative_prompt"`
	StylePreset    string  `json:"style_preset"`
	AspectRatio    string  `json:"aspect_ratio"`
	TargetWidth    int     `json:"target_width"`
	TargetHeight   int     `json:"target_height"`
	FitExactCanvas bool    `json:"fit_exact_canvas"`
	Strength       float64 `json:"strength"`
	SourceMediaID  string  `json:"source_media_id"`
	OutputMediaID  string  `json:"output_media_id"`
	OutputSHA256   string  `json:"output_sha256"`
	OutputMimeType string  `json:"output_mime_type"`
	OutputBytes    int64   `json:"output_bytes"`
	Status         string  `json:"status"` // completed | failed
	ErrorMessage   string  `json:"error_message"`
	CreatedBy      string  `json:"created_by"`
	CreatedAt      string  `json:"created_at"`
}

func normalizeAIProviderType(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "openai", "google_gemini", "google_vertex", "azure_openai", "bfl_flux", "stability", "ideogram", "recraft", "openrouter", "local_openai":
		return strings.ToLower(strings.TrimSpace(raw))
	default:
		return "openai"
	}
}

func normalizeAIAuthMode(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "oauth2", "service_account", "entra_oauth", "local":
		return strings.ToLower(strings.TrimSpace(raw))
	default:
		return "api_key"
	}
}

const aiConnectionCols = `id, workspace_id, name, provider_type, auth_mode, api_key_enc, oauth_client_id, oauth_client_secret_enc, oauth_access_token_enc, oauth_refresh_token_enc, oauth_token_expires_at, oauth_auth_url, oauth_token_url, oauth_scope, service_account_json_enc, project_id, region, endpoint_url, default_model, org_id, daily_limit, monthly_limit, enabled, is_default, last_tested_at, last_error, created_at, updated_at`

func scanAIConnection(sc interface{ Scan(...any) error }) (*AIProviderConnection, error) {
	var c AIProviderConnection
	var enabled, isDefault flexBool
	if err := sc.Scan(
		&c.ID, &c.WorkspaceID, &c.Name, &c.ProviderType, &c.AuthMode, &c.APIKeyEnc,
		&c.OAuthClientID, &c.OAuthClientSecretEnc, &c.OAuthAccessTokenEnc, &c.OAuthRefreshTokenEnc,
		&c.OAuthTokenExpiresAt, &c.OAuthAuthURL, &c.OAuthTokenURL, &c.OAuthScope,
		&c.ServiceAccountJSONEnc, &c.ProjectID, &c.Region, &c.EndpointURL,
		&c.DefaultModel, &c.OrgID, &c.DailyLimit, &c.MonthlyLimit,
		&enabled, &isDefault, &c.LastTestedAt, &c.LastError, &c.CreatedAt, &c.UpdatedAt,
	); err != nil {
		return nil, menuMapErr(err)
	}
	c.Enabled = enabled.val
	c.IsDefault = isDefault.val
	c.HasAPIKey = c.APIKeyEnc != ""
	c.HasOAuthSecret = c.OAuthClientSecretEnc != ""
	c.HasOAuthToken = c.OAuthAccessTokenEnc != "" || c.OAuthRefreshTokenEnc != ""
	c.HasServiceAccount = c.ServiceAccountJSONEnc != ""
	return &c, nil
}

func (r *Repository) CreateAIProviderConnection(ctx context.Context, c *AIProviderConnection) error {
	if c == nil || strings.TrimSpace(c.WorkspaceID) == "" || strings.TrimSpace(c.Name) == "" {
		return errors.New("workspace_id and name are required")
	}
	if c.ID == "" {
		c.ID = uuid.NewString()
	}
	now := nowRFC3339()
	c.ProviderType = normalizeAIProviderType(c.ProviderType)
	c.AuthMode = normalizeAIAuthMode(c.AuthMode)
	c.CreatedAt = now
	c.UpdatedAt = now
	if c.IsDefault {
		_, _ = r.db.Exec(ctx, `UPDATE ai_provider_connections SET is_default = 0 WHERE workspace_id = ?`, c.WorkspaceID)
	}
	_, err := r.db.Exec(ctx, `
		INSERT INTO ai_provider_connections (
			`+aiConnectionCols+`
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		c.ID, c.WorkspaceID, strings.TrimSpace(c.Name), c.ProviderType, c.AuthMode, c.APIKeyEnc,
		strings.TrimSpace(c.OAuthClientID), c.OAuthClientSecretEnc, c.OAuthAccessTokenEnc, c.OAuthRefreshTokenEnc,
		c.OAuthTokenExpiresAt, strings.TrimSpace(c.OAuthAuthURL), strings.TrimSpace(c.OAuthTokenURL), strings.TrimSpace(c.OAuthScope),
		c.ServiceAccountJSONEnc, strings.TrimSpace(c.ProjectID), strings.TrimSpace(c.Region), strings.TrimSpace(c.EndpointURL),
		strings.TrimSpace(c.DefaultModel), strings.TrimSpace(c.OrgID), c.DailyLimit, c.MonthlyLimit,
		boolToInt(c.Enabled), boolToInt(c.IsDefault), c.LastTestedAt, c.LastError, c.CreatedAt, c.UpdatedAt,
	)
	if err != nil {
		return menuMapErr(err)
	}
	c.HasAPIKey = c.APIKeyEnc != ""
	c.HasOAuthSecret = c.OAuthClientSecretEnc != ""
	c.HasOAuthToken = c.OAuthAccessTokenEnc != "" || c.OAuthRefreshTokenEnc != ""
	c.HasServiceAccount = c.ServiceAccountJSONEnc != ""
	return nil
}

func (r *Repository) ListAIProviderConnections(ctx context.Context, workspaceID string) ([]AIProviderConnection, error) {
	rows, err := r.db.Query(ctx, `
		SELECT `+aiConnectionCols+`
		FROM ai_provider_connections WHERE workspace_id = ? ORDER BY is_default DESC, created_at ASC`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AIProviderConnection{}
	for rows.Next() {
		c, err := scanAIConnection(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *c)
	}
	return out, rows.Err()
}

func (r *Repository) GetAIProviderConnection(ctx context.Context, id string) (*AIProviderConnection, error) {
	row := r.db.QueryRow(ctx, `SELECT `+aiConnectionCols+` FROM ai_provider_connections WHERE id = ?`, id)
	return scanAIConnection(row)
}

func (r *Repository) UpdateAIProviderConnection(ctx context.Context, c *AIProviderConnection) error {
	c.ProviderType = normalizeAIProviderType(c.ProviderType)
	c.AuthMode = normalizeAIAuthMode(c.AuthMode)
	c.UpdatedAt = nowRFC3339()
	if c.IsDefault {
		_, _ = r.db.Exec(ctx, `UPDATE ai_provider_connections SET is_default = 0 WHERE workspace_id = ? AND id <> ?`, c.WorkspaceID, c.ID)
	}
	res, err := r.db.Exec(ctx, `
		UPDATE ai_provider_connections SET
			name=?, provider_type=?, auth_mode=?, api_key_enc=?, oauth_client_id=?,
			oauth_client_secret_enc=?, oauth_auth_url=?, oauth_token_url=?, oauth_scope=?,
			service_account_json_enc=?, project_id=?, region=?, endpoint_url=?,
			default_model=?, org_id=?, daily_limit=?, monthly_limit=?, enabled=?, is_default=?, updated_at=?
		WHERE id=? AND workspace_id=?`,
		strings.TrimSpace(c.Name), c.ProviderType, c.AuthMode, c.APIKeyEnc, strings.TrimSpace(c.OAuthClientID),
		c.OAuthClientSecretEnc, strings.TrimSpace(c.OAuthAuthURL), strings.TrimSpace(c.OAuthTokenURL), strings.TrimSpace(c.OAuthScope),
		c.ServiceAccountJSONEnc, strings.TrimSpace(c.ProjectID), strings.TrimSpace(c.Region), strings.TrimSpace(c.EndpointURL),
		strings.TrimSpace(c.DefaultModel), strings.TrimSpace(c.OrgID), c.DailyLimit, c.MonthlyLimit,
		boolToInt(c.Enabled), boolToInt(c.IsDefault), c.UpdatedAt, c.ID, c.WorkspaceID,
	)
	if err != nil {
		return menuMapErr(err)
	}
	if err := menuCheckAffected(res); err != nil {
		return err
	}
	c.HasAPIKey = c.APIKeyEnc != ""
	c.HasOAuthSecret = c.OAuthClientSecretEnc != ""
	c.HasOAuthToken = c.OAuthAccessTokenEnc != "" || c.OAuthRefreshTokenEnc != ""
	c.HasServiceAccount = c.ServiceAccountJSONEnc != ""
	return nil
}

func (r *Repository) UpdateAIProviderOAuthTokens(ctx context.Context, id, workspaceID, accessEnc, refreshEnc, expiresAt string) error {
	now := nowRFC3339()
	res, err := r.db.Exec(ctx, `
		UPDATE ai_provider_connections
		SET oauth_access_token_enc=?, oauth_refresh_token_enc=?, oauth_token_expires_at=?, last_error='', updated_at=?
		WHERE id=? AND workspace_id=?`,
		accessEnc, refreshEnc, expiresAt, now, id, workspaceID)
	if err != nil {
		return err
	}
	return menuCheckAffected(res)
}

func (r *Repository) UpdateAIProviderTestStatus(ctx context.Context, id, workspaceID, testErr string) error {
	now := nowRFC3339()
	res, err := r.db.Exec(ctx, `
		UPDATE ai_provider_connections SET last_tested_at=?, last_error=?, updated_at=? WHERE id=? AND workspace_id=?`,
		now, testErr, now, id, workspaceID)
	if err != nil {
		return err
	}
	return menuCheckAffected(res)
}

func (r *Repository) DeleteAIProviderConnection(ctx context.Context, id, workspaceID string) error {
	res, err := r.db.Exec(ctx, `DELETE FROM ai_provider_connections WHERE id=? AND workspace_id=?`, id, workspaceID)
	if err != nil {
		return err
	}
	return menuCheckAffected(res)
}

func (r *Repository) SaveAIOAuthState(ctx context.Context, st *AIOAuthState) error {
	st.CreatedAt = nowRFC3339()
	_, err := r.db.Exec(ctx, `
		INSERT INTO ai_oauth_states (state, workspace_id, connection_id, code_verifier, redirect_uri, created_by, expires_at, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		st.State, st.WorkspaceID, st.ConnectionID, st.CodeVerifier, st.RedirectURI, st.CreatedBy, st.ExpiresAt, st.CreatedAt,
	)
	return err
}

func (r *Repository) ConsumeAIOAuthState(ctx context.Context, state string) (*AIOAuthState, error) {
	var st AIOAuthState
	row := r.db.QueryRow(ctx, `
		SELECT state, workspace_id, connection_id, code_verifier, redirect_uri, created_by, expires_at, created_at
		FROM ai_oauth_states WHERE state = ?`, state)
	if err := row.Scan(&st.State, &st.WorkspaceID, &st.ConnectionID, &st.CodeVerifier, &st.RedirectURI, &st.CreatedBy, &st.ExpiresAt, &st.CreatedAt); err != nil {
		return nil, menuMapErr(err)
	}
	_, _ = r.db.Exec(ctx, `DELETE FROM ai_oauth_states WHERE state = ?`, state)
	if exp, err := time.Parse(time.RFC3339, st.ExpiresAt); err == nil && time.Now().UTC().After(exp) {
		return nil, ErrNotFound
	}
	return &st, nil
}

const aiGenCols = `id, workspace_id, connection_id, provider_type, model, mode, prompt, negative_prompt, style_preset, aspect_ratio, target_width, target_height, fit_exact_canvas, strength, source_media_id, output_media_id, output_sha256, output_mime_type, output_bytes, status, error_message, created_by, created_at`

func scanAIGeneration(sc interface{ Scan(...any) error }) (*AIGeneration, error) {
	var g AIGeneration
	var fit flexBool
	if err := sc.Scan(
		&g.ID, &g.WorkspaceID, &g.ConnectionID, &g.ProviderType, &g.Model, &g.Mode,
		&g.Prompt, &g.NegativePrompt, &g.StylePreset, &g.AspectRatio, &g.TargetWidth, &g.TargetHeight,
		&fit, &g.Strength, &g.SourceMediaID, &g.OutputMediaID, &g.OutputSHA256, &g.OutputMimeType,
		&g.OutputBytes, &g.Status, &g.ErrorMessage, &g.CreatedBy, &g.CreatedAt,
	); err != nil {
		return nil, menuMapErr(err)
	}
	g.FitExactCanvas = fit.val
	return &g, nil
}

func (r *Repository) CreateAIGeneration(ctx context.Context, g *AIGeneration) error {
	if g.ID == "" {
		g.ID = uuid.NewString()
	}
	if g.CreatedAt == "" {
		g.CreatedAt = nowRFC3339()
	}
	if g.Mode == "" {
		g.Mode = "text2img"
	}
	if g.Status == "" {
		g.Status = "completed"
	}
	_, err := r.db.Exec(ctx, `
		INSERT INTO ai_generations (`+aiGenCols+`)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		g.ID, g.WorkspaceID, g.ConnectionID, g.ProviderType, g.Model, g.Mode,
		g.Prompt, g.NegativePrompt, g.StylePreset, g.AspectRatio, g.TargetWidth, g.TargetHeight,
		boolToInt(g.FitExactCanvas), g.Strength, g.SourceMediaID, g.OutputMediaID, g.OutputSHA256,
		g.OutputMimeType, g.OutputBytes, g.Status, g.ErrorMessage, g.CreatedBy, g.CreatedAt,
	)
	return menuMapErr(err)
}

func (r *Repository) ListAIGenerations(ctx context.Context, workspaceID string, limit int) ([]AIGeneration, error) {
	if limit <= 0 || limit > 200 {
		limit = 60
	}
	rows, err := r.db.Query(ctx, `
		SELECT `+aiGenCols+` FROM ai_generations WHERE workspace_id = ? ORDER BY created_at DESC LIMIT ?`, workspaceID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AIGeneration{}
	for rows.Next() {
		g, err := scanAIGeneration(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *g)
	}
	return out, rows.Err()
}

func (r *Repository) GetAIGeneration(ctx context.Context, id string) (*AIGeneration, error) {
	row := r.db.QueryRow(ctx, `SELECT `+aiGenCols+` FROM ai_generations WHERE id = ?`, id)
	return scanAIGeneration(row)
}

func (r *Repository) AttachAIGenerationMedia(ctx context.Context, id, workspaceID, mediaID string) error {
	res, err := r.db.Exec(ctx, `UPDATE ai_generations SET output_media_id=? WHERE id=? AND workspace_id=?`, mediaID, id, workspaceID)
	if err != nil {
		return err
	}
	return menuCheckAffected(res)
}

func (r *Repository) DeleteAIGeneration(ctx context.Context, id, workspaceID string) error {
	res, err := r.db.Exec(ctx, `DELETE FROM ai_generations WHERE id=? AND workspace_id=?`, id, workspaceID)
	if err != nil {
		return err
	}
	return menuCheckAffected(res)
}

func (r *Repository) CountAIGenerationsSince(ctx context.Context, connectionID, sinceISO string) (int, error) {
	var cnt int
	err := r.db.QueryRow(ctx, `
		SELECT COUNT(*) FROM ai_generations WHERE connection_id = ? AND status = 'completed' AND created_at >= ?`,
		connectionID, sinceISO,
	).Scan(&cnt)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return cnt, err
}
