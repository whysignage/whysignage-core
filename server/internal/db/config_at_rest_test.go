package db

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/whysignage/whysignage-core/pkg/pqc"
)

func TestSealLegacyIntegrationConfigPreservesReadableSettings(t *testing.T) {
	ctx := t.Context()
	database, err := Open(ctx, "sqlite://"+filepath.Join(t.TempDir(), "integration.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	repo := NewRepository(database)
	repo.SetKEK(pqc.DeriveKEK([]byte("test integration key material")))
	ws, err := repo.EnsureDefaultWorkspace(ctx)
	if err != nil {
		t.Fatal(err)
	}
	const fixture = `{"Authorization":"Bearer fixture"}`
	src := &DataBoundSourceRecord{WorkspaceID: ws.ID, Name: "legacy integration", URL: "https://example.test"}
	if err := repo.SaveDataBoundSource(ctx, src); err != nil {
		t.Fatal(err)
	}
	if _, err := database.Exec(ctx, "UPDATE databound_sources SET headers_json=? WHERE id=?", fixture, src.ID); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := repo.SealLegacyIntegrationConfig(ctx); err != nil {
			t.Fatal(err)
		}
	}
	var raw string
	if err := database.QueryRow(ctx, "SELECT headers_json FROM databound_sources WHERE id=?", src.ID).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(raw, "enc:v1:") || strings.Contains(raw, "fixture") {
		t.Fatal("expected sealed legacy configuration")
	}
	restored, err := repo.GetDataBoundSource(ctx, src.ID)
	if err != nil || restored.Headers["Authorization"] != "Bearer fixture" {
		t.Fatalf("failed to restore integration configuration: %v", err)
	}
}
