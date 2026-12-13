package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

func TestMatchdayScopedStateAndPairing(t *testing.T) {
	ctx := context.Background()
	dsn := "sqlite://" + filepath.Join(t.TempDir(), "matchday.db")
	database, err := Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	repo := NewRepository(database)
	ws, err := repo.EnsureDefaultWorkspace(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := database.Exec(ctx, `INSERT INTO workspaces
		(id,name,server_id,server_pub_ed25519,server_priv_ed25519,server_pub_x25519,server_priv_x25519,created_at)
		VALUES ('venue-b','Venue B','test-b','','','','',?)`, nowRFC3339()); err != nil {
		t.Fatal(err)
	}
	for _, fixture := range []struct{ id, ws, state string }{
		{"display-a", ws.ID, "approved"}, {"display-b", "venue-b", "approved"}, {"pending-a", ws.ID, "pending"},
	} {
		if _, err := database.Exec(ctx, `INSERT INTO devices(id, workspace_id, pub_ed25519, pairing_status, created_at)
			VALUES (?, ?, ?, ?, ?)`, fixture.id, fixture.ws, fixture.id, fixture.state, nowRFC3339()); err != nil {
			t.Fatal(err)
		}
	}
	first, second := json.RawMessage(`{"home":0}`), json.RawMessage(`{"home":1}`)
	for _, id := range []string{ws.ID, "venue-b"} {
		if err := repo.CreateMatchdayGame(ctx, id, "court", first); err != nil {
			t.Fatal(err)
		}
	}
	if err := repo.CompareAndSwapMatchdayGame(ctx, ws.ID, "court", 0, second); err != nil {
		t.Fatal(err)
	}
	if err := repo.CompareAndSwapMatchdayGame(ctx, ws.ID, "court", 0, first); !errors.Is(err, ErrMatchdayConflict) {
		t.Fatalf("stale update: %v", err)
	}
	other, err := repo.GetMatchdayGame(ctx, "venue-b", "court")
	if err != nil || other.Revision != 0 || string(other.State) != string(first) {
		t.Fatalf("other venue changed: %+v %v", other, err)
	}

	for _, id := range []string{"display-a", "display-b", "pending-a"} {
		if _, err := repo.GetMatchdayGameForDevice(ctx, ws.ID, "court", id); !errors.Is(err, sql.ErrNoRows) {
			t.Fatalf("unassigned %s can read: %v", id, err)
		}
	}
	for _, disallowed := range []string{"display-b", "pending-a"} {
		if err := repo.AssignMatchdayDevice(ctx, ws.ID, "court", disallowed); !errors.Is(err, sql.ErrNoRows) {
			t.Fatalf("invalid assignment %s: %v", disallowed, err)
		}
	}
	for i := 0; i < 2; i++ {
		if err := repo.AssignMatchdayDevice(ctx, ws.ID, "court", "display-a"); err != nil {
			t.Fatal(err)
		}
	}
	if err := database.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	repo = NewRepository(reopened)
	own, err := repo.GetMatchdayGameForDevice(ctx, ws.ID, "court", "display-a")
	if err != nil || own.Revision != 1 || string(own.State) != string(second) {
		t.Fatalf("saved state: %+v %v", own, err)
	}
	if _, err := reopened.Exec(ctx, `UPDATE devices SET pairing_status='pending' WHERE id='display-a'`); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.GetMatchdayGameForDevice(ctx, ws.ID, "court", "display-a"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("revoked pairing may read: %v", err)
	}
}

func TestMatchdayLimits(t *testing.T) {
	for _, raw := range []string{`null`, `[]`, `{`, `{"note":"` + strings.Repeat("x", maxMatchdayPayload) + `"}`} {
		if validMatchdaySnapshot(json.RawMessage(raw)) {
			t.Fatalf("accepted invalid snapshot of %d bytes", len(raw))
		}
	}
}
