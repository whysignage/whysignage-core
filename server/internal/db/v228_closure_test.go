package db

import (
	"context"
	"strings"
	"testing"

	"github.com/whysignage/whysignage-core/server/internal/rbac"
)

func TestPostgresMigration028NoBooleanDrift(t *testing.T) {
	raw, err := migrationsFS.ReadFile("migrations/postgres/028_v227_agentic_palinsesto.sql")
	if err != nil {
		t.Fatalf("read postgres 028 migration: %v", err)
	}
	sqlText := string(raw)
	if strings.Contains(strings.ToUpper(sqlText), "BOOLEAN") {
		t.Fatalf("postgres 028 migration must use INTEGER flags to match COALESCE(...,0) queries")
	}
	if !strings.Contains(sqlText, "require_signature INTEGER NOT NULL DEFAULT 0") {
		t.Fatalf("expected require_signature INTEGER column")
	}
	if !strings.Contains(sqlText, "agents_frozen INTEGER NOT NULL DEFAULT 0") {
		t.Fatalf("expected agents_frozen INTEGER column")
	}
}

func TestWorkspaceReferencesSHA256CoversOTAWayfinderAndPlugins(t *testing.T) {
	ctx := context.Background()
	d, err := Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open sqlite memory db: %v", err)
	}
	defer d.Close()

	repo := NewRepository(d)
	ws, err := repo.EnsureDefaultWorkspace(ctx)
	if err != nil {
		t.Fatalf("EnsureDefaultWorkspace: %v", err)
	}

	otaSHA := strings.Repeat("a", 64)
	if _, err := d.Exec(ctx, `
		INSERT INTO ota_releases (id, workspace_id, version, os_type, arch, binary_sha256, signature_b64, size_bytes, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		"ota-1", ws.ID, "2.28.0", "linux", "amd64", otaSHA, "sig", 1234, nowRFC3339(),
	); err != nil {
		t.Fatalf("insert ota_releases: %v", err)
	}
	if ok, err := repo.WorkspaceReferencesSHA256(ctx, ws.ID, otaSHA); err != nil || !ok {
		t.Fatalf("expected WorkspaceReferencesSHA256=true for ota binary_sha256, got ok=%v err=%v", ok, err)
	}

	wfSHA := strings.Repeat("b", 64)
	if _, err := d.Exec(ctx, `
		INSERT INTO wayfinder_buildings (id, workspace_id, name, graph_json, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?)`,
		"wf-1", ws.ID, "HQ", `{"floors":[{"floorplan_sha256":"`+wfSHA+`"}]}`, nowRFC3339(), nowRFC3339(),
	); err != nil {
		t.Fatalf("insert wayfinder_buildings: %v", err)
	}
	if ok, err := repo.WorkspaceReferencesSHA256(ctx, ws.ID, wfSHA); err != nil || !ok {
		t.Fatalf("expected WorkspaceReferencesSHA256=true for wayfinder graph_json, got ok=%v err=%v", ok, err)
	}

	wasmSHA := strings.Repeat("c", 64)
	if _, err := d.Exec(ctx, `
		INSERT INTO installed_plugins (id, workspace_id, name, version, author, license, enabled, wasm_sha256, manifest_json, config_json, installed_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		"com.whysignage.clock", ws.ID, "Clock", "2.28.0", "WhySignage", "AGPLv3", 1, wasmSHA, `{}`, `{}`, nowRFC3339(), nowRFC3339(),
	); err != nil {
		t.Fatalf("insert installed_plugins: %v", err)
	}
	if ok, err := repo.WorkspaceReferencesSHA256(ctx, ws.ID, wasmSHA); err != nil || !ok {
		t.Fatalf("expected WorkspaceReferencesSHA256=true for installed_plugins.wasm_sha256, got ok=%v err=%v", ok, err)
	}

	assetSHA := strings.Repeat("d", 64)
	if _, err := d.Exec(ctx, `
		INSERT INTO plugin_assets (workspace_id, plugin_id, asset_path, sha256, mime_type)
		VALUES (?, ?, ?, ?, ?)`,
		ws.ID, "com.whysignage.clock", "widget/index.html", assetSHA, "text/html",
	); err != nil {
		t.Fatalf("insert plugin_assets: %v", err)
	}
	if ok, err := repo.WorkspaceReferencesSHA256(ctx, ws.ID, assetSHA); err != nil || !ok {
		t.Fatalf("expected WorkspaceReferencesSHA256=true for plugin_assets.sha256, got ok=%v err=%v", ok, err)
	}
}

func TestEnsureSystemRolesBackfillsNewDefaultPermissions(t *testing.T) {
	ctx := context.Background()
	d, err := Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open sqlite memory db: %v", err)
	}
	defer d.Close()

	repo := NewRepository(d)
	ws, err := repo.EnsureDefaultWorkspace(ctx)
	if err != nil {
		t.Fatalf("EnsureDefaultWorkspace: %v", err)
	}
	// Simulate an older DB where role-admin lacked agents.manage
	if _, err := d.Exec(ctx, `UPDATE roles SET permissions_json = ? WHERE workspace_id = ? AND slug = ?`, `["devices.read","custom.perm"]`, ws.ID, "admin"); err != nil {
		t.Fatalf("update role-admin: %v", err)
	}
	if err := repo.EnsureSystemRoles(ctx, ws.ID); err != nil {
		t.Fatalf("EnsureSystemRoles: %v", err)
	}
	role, err := repo.GetRoleBySlug(ctx, ws.ID, "admin")
	if err != nil {
		t.Fatalf("GetRoleBySlug: %v", err)
	}
	if !rbac.HasPermission(role.Permissions, rbac.PermAgentsManage) {
		t.Fatalf("expected agents.manage backfilled onto role-admin, got %v", role.Permissions)
	}
	if !rbac.HasPermission(role.Permissions, "custom.perm") {
		t.Fatalf("expected existing custom permission preserved, got %v", role.Permissions)
	}
}
