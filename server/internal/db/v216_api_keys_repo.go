package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/google/uuid"
)

// ScopedAPIKey represents an external trigger API credential restricted to specific zones and/or devices.
type ScopedAPIKey struct {
	ID               string   `json:"id"`
	WorkspaceID      string   `json:"workspace_id"`
	Name             string   `json:"name"`
	KeyPrefix        string   `json:"key_prefix"`
	KeyHash          string   `json:"-"`
	HMACSecret       string   `json:"-"`
	AllowedDeviceIDs []string `json:"allowed_device_ids"`
	AllowedZoneIDs   []string `json:"allowed_zone_ids"`
	ExpiresAt        string   `json:"expires_at,omitempty"`
	LastUsedAt       string   `json:"last_used_at,omitempty"`
	Revoked          bool     `json:"revoked"`
	CreatedAt        string   `json:"created_at"`
}

func (r *Repository) CreateScopedAPIKey(ctx context.Context, k *ScopedAPIKey) error {
	if k.ID == "" {
		k.ID = "key-" + uuid.NewString()[:8]
	}
	if k.AllowedDeviceIDs == nil {
		k.AllowedDeviceIDs = []string{}
	}
	if k.AllowedZoneIDs == nil {
		k.AllowedZoneIDs = []string{}
	}
	k.CreatedAt = nowRFC3339()

	devRaw, _ := json.Marshal(k.AllowedDeviceIDs)
	zoneRaw, _ := json.Marshal(k.AllowedZoneIDs)
	_, err := r.db.Exec(ctx, `
		INSERT INTO api_keys (
			id, workspace_id, name, key_prefix, key_hash, hmac_secret,
			allowed_device_ids_json, allowed_zone_ids_json, expires_at, last_used_at, revoked, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		k.ID, k.WorkspaceID, k.Name, k.KeyPrefix, k.KeyHash, k.HMACSecret,
		string(devRaw), string(zoneRaw), k.ExpiresAt, k.LastUsedAt, k.Revoked, k.CreatedAt)
	return err
}

func scanScopedAPIKey(scanner interface {
	Scan(dest ...any) error
}) (ScopedAPIKey, error) {
	var k ScopedAPIKey
	var devRaw, zoneRaw string
	err := scanner.Scan(
		&k.ID, &k.WorkspaceID, &k.Name, &k.KeyPrefix, &k.KeyHash, &k.HMACSecret,
		&devRaw, &zoneRaw, &k.ExpiresAt, &k.LastUsedAt, &k.Revoked, &k.CreatedAt,
	)
	if err != nil {
		return ScopedAPIKey{}, err
	}
	_ = json.Unmarshal([]byte(devRaw), &k.AllowedDeviceIDs)
	_ = json.Unmarshal([]byte(zoneRaw), &k.AllowedZoneIDs)
	if k.AllowedDeviceIDs == nil {
		k.AllowedDeviceIDs = []string{}
	}
	if k.AllowedZoneIDs == nil {
		k.AllowedZoneIDs = []string{}
	}
	return k, nil
}

func (r *Repository) ListScopedAPIKeys(ctx context.Context, workspaceID string) ([]ScopedAPIKey, error) {
	rows, err := r.db.Query(ctx, `
		SELECT id, workspace_id, name, key_prefix, key_hash, hmac_secret,
		       allowed_device_ids_json, allowed_zone_ids_json, expires_at, last_used_at, revoked, created_at
		FROM api_keys WHERE workspace_id = ? ORDER BY created_at DESC`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ScopedAPIKey
	for rows.Next() {
		k, scanErr := scanScopedAPIKey(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, k)
	}
	return out, rows.Err()
}

func (r *Repository) GetScopedAPIKey(ctx context.Context, id string) (*ScopedAPIKey, error) {
	row := r.db.QueryRow(ctx, `
		SELECT id, workspace_id, name, key_prefix, key_hash, hmac_secret,
		       allowed_device_ids_json, allowed_zone_ids_json, expires_at, last_used_at, revoked, created_at
		FROM api_keys WHERE id = ?`, id)
	k, err := scanScopedAPIKey(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &k, nil
}

func (r *Repository) GetScopedAPIKeyByHash(ctx context.Context, keyHash string) (*ScopedAPIKey, error) {
	row := r.db.QueryRow(ctx, `
		SELECT id, workspace_id, name, key_prefix, key_hash, hmac_secret,
		       allowed_device_ids_json, allowed_zone_ids_json, expires_at, last_used_at, revoked, created_at
		FROM api_keys WHERE key_hash = ?`, keyHash)
	k, err := scanScopedAPIKey(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &k, nil
}

func (r *Repository) TouchScopedAPIKeyLastUsed(ctx context.Context, id string) error {
	_, err := r.db.Exec(ctx, `UPDATE api_keys SET last_used_at = ? WHERE id = ?`, nowRFC3339(), id)
	return err
}

func (r *Repository) DeleteScopedAPIKey(ctx context.Context, id string) error {
	_, err := r.db.Exec(ctx, `DELETE FROM api_keys WHERE id = ?`, id)
	return err
}
