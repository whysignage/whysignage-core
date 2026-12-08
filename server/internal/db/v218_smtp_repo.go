package db

import (
	"context"
	"database/sql"
	"errors"
	"strings"
)

// WorkspaceSMTPConfig stores per-workspace SMTP relay settings for approval and operational email alerts.
type WorkspaceSMTPConfig struct {
	WorkspaceID string `json:"workspace_id"`
	Host        string `json:"host"`
	Port        string `json:"port"`
	Username    string `json:"username"`
	Password    string `json:"-"`
	PasswordSet bool   `json:"password_set"`
	FromAddr    string `json:"from_addr"`
	ToAddrs     string `json:"to_addrs"`
	Enabled     bool   `json:"enabled"`
	UpdatedAt   string `json:"updated_at"`
}

func (r *Repository) GetWorkspaceSMTPConfig(ctx context.Context, workspaceID string) (*WorkspaceSMTPConfig, error) {
	row := r.db.QueryRow(ctx, `
		SELECT workspace_id, host, port, username, password, from_addr, to_addrs, enabled, updated_at
		FROM workspace_smtp_configs WHERE workspace_id = ?`, workspaceID)
	var cfg WorkspaceSMTPConfig
	err := row.Scan(
		&cfg.WorkspaceID, &cfg.Host, &cfg.Port, &cfg.Username, &cfg.Password,
		&cfg.FromAddr, &cfg.ToAddrs, &cfg.Enabled, &cfg.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return &WorkspaceSMTPConfig{
			WorkspaceID: workspaceID,
			Port:        "587",
		}, nil
	}
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(cfg.Port) == "" {
		cfg.Port = "587"
	}
	cfg.Password = r.openSecret("ws-smtp-v1:"+cfg.WorkspaceID, cfg.Password)
	cfg.PasswordSet = cfg.Password != ""
	return &cfg, nil
}

func (r *Repository) UpsertWorkspaceSMTPConfig(ctx context.Context, cfg *WorkspaceSMTPConfig) error {
	if strings.TrimSpace(cfg.Port) == "" {
		cfg.Port = "587"
	}
	cfg.UpdatedAt = nowRFC3339()
	plainPass := cfg.Password
	cfg.PasswordSet = plainPass != ""
	storedPass := r.sealSecret("ws-smtp-v1:"+cfg.WorkspaceID, plainPass)

	var count int
	if err := r.db.QueryRow(ctx, `SELECT COUNT(1) FROM workspace_smtp_configs WHERE workspace_id = ?`, cfg.WorkspaceID).Scan(&count); err != nil {
		return err
	}
	if count > 0 {
		_, err := r.db.Exec(ctx, `
			UPDATE workspace_smtp_configs
			SET host = ?, port = ?, username = ?, password = ?, from_addr = ?, to_addrs = ?, enabled = ?, updated_at = ?
			WHERE workspace_id = ?`,
			cfg.Host, cfg.Port, cfg.Username, storedPass, cfg.FromAddr, cfg.ToAddrs, cfg.Enabled, cfg.UpdatedAt, cfg.WorkspaceID)
		return err
	}
	_, err := r.db.Exec(ctx, `
		INSERT INTO workspace_smtp_configs (
			workspace_id, host, port, username, password, from_addr, to_addrs, enabled, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		cfg.WorkspaceID, cfg.Host, cfg.Port, cfg.Username, storedPass, cfg.FromAddr, cfg.ToAddrs, cfg.Enabled, cfg.UpdatedAt)
	return err
}
