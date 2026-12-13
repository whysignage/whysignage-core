package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"math"
)

const maxMatchdayPayload = 64 << 10

var ErrMatchdayConflict = errors.New("matchday state changed")
var ErrMatchdayPayload = errors.New("invalid matchday snapshot")

type MatchdayGame struct {
	ID        string          `json:"id"`
	Revision  int64           `json:"revision"`
	State     json.RawMessage `json:"state"`
	UpdatedAt string          `json:"updated_at"`
}

func validMatchdaySnapshot(state json.RawMessage) bool {
	return len(state) > 1 && len(state) <= maxMatchdayPayload && state[0] == '{' && json.Valid(state)
}

func (r *Repository) CreateMatchdayGame(ctx context.Context, workspaceID, gameID string, state json.RawMessage) error {
	if workspaceID == "" || gameID == "" || !validMatchdaySnapshot(state) {
		return ErrMatchdayPayload
	}
	_, err := r.db.Exec(ctx, `
		INSERT INTO matchday_games (workspace_id, id, revision, state_json, updated_at)
		VALUES (?, ?, 0, ?, ?)`, workspaceID, gameID, string(state), nowRFC3339())
	return err
}

func scanMatchday(row *sql.Row) (*MatchdayGame, error) {
	var g MatchdayGame
	var state string
	if err := row.Scan(&g.ID, &g.Revision, &state, &g.UpdatedAt); err != nil {
		return nil, err
	}
	g.State = json.RawMessage(state)
	return &g, nil
}

func (r *Repository) GetMatchdayGame(ctx context.Context, workspaceID, gameID string) (*MatchdayGame, error) {
	return scanMatchday(r.db.QueryRow(ctx, `
		SELECT id, revision, state_json, updated_at
		FROM matchday_games WHERE workspace_id = ? AND id = ?`, workspaceID, gameID))
}

func (r *Repository) CompareAndSwapMatchdayGame(ctx context.Context, workspaceID, gameID string, revision int64, state json.RawMessage) error {
	if revision < 0 || revision == math.MaxInt64 || !validMatchdaySnapshot(state) {
		return ErrMatchdayPayload
	}
	res, err := r.db.Exec(ctx, `
		UPDATE matchday_games SET revision = revision + 1, state_json = ?, updated_at = ?
		WHERE workspace_id = ? AND id = ? AND revision = ?`,
		string(state), nowRFC3339(), workspaceID, gameID, revision)
	if err != nil {
		return err
	}
	if changed, err := res.RowsAffected(); err != nil {
		return err
	} else if changed != 1 {
		return ErrMatchdayConflict
	}
	return nil
}

// AssignMatchdayDevice requires an approved device in the same workspace as the game.
// Endpoint handlers must still authenticate the caller and require the appropriate permission.
func (r *Repository) AssignMatchdayDevice(ctx context.Context, workspaceID, gameID, deviceID string) error {
	res, err := r.db.Exec(ctx, `
		INSERT INTO matchday_devices (workspace_id, game_id, device_id)
		SELECT g.workspace_id, g.id, d.id FROM matchday_games g
		JOIN devices d ON d.workspace_id = g.workspace_id
		WHERE g.workspace_id = ? AND g.id = ? AND d.id = ? AND d.pairing_status = 'approved'
		ON CONFLICT (workspace_id, game_id, device_id) DO NOTHING`, workspaceID, gameID, deviceID)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n == 1 {
		return nil
	}
	// An existing valid assignment is idempotent; all other misses are indistinguishable.
	_, err = r.GetMatchdayGameForDevice(ctx, workspaceID, gameID, deviceID)
	return err
}

func (r *Repository) UnassignMatchdayDevice(ctx context.Context, workspaceID, gameID, deviceID string) error {
	_, err := r.db.Exec(ctx, `DELETE FROM matchday_devices WHERE workspace_id = ? AND game_id = ? AND device_id = ?`, workspaceID, gameID, deviceID)
	return err
}

func (r *Repository) GetMatchdayGameForDevice(ctx context.Context, workspaceID, gameID, deviceID string) (*MatchdayGame, error) {
	return scanMatchday(r.db.QueryRow(ctx, `
		SELECT g.id, g.revision, g.state_json, g.updated_at
		FROM matchday_games g JOIN matchday_devices md ON md.workspace_id = g.workspace_id AND md.game_id = g.id
		JOIN devices d ON d.id = md.device_id AND d.workspace_id = md.workspace_id
		WHERE g.workspace_id = ? AND g.id = ? AND d.id = ? AND d.pairing_status = 'approved'`, workspaceID, gameID, deviceID))
}
