package db

import (
	"context"
	"fmt"
	"strings"
)

// SealLegacyIntegrationConfig migrates existing credentials after the startup KEK
// has been loaded. The old value is compared on write to preserve concurrent edits.
func (r *Repository) SealLegacyIntegrationConfig(ctx context.Context) error {
	if !r.HasExplicitKEK() {
		return fmt.Errorf("integration configuration sealing requires the startup KEK")
	}
	for _, spec := range []struct {
		table, column, aad string
	}{
		{"installed_plugins", "config_json", "plugin-config:"},
		{"databound_sources", "headers_json", "databound-headers:"},
	} {
		query := fmt.Sprintf("SELECT id,workspace_id,%[1]s FROM %[2]s WHERE %[1]s != '' AND %[1]s != '{}' AND %[1]s NOT LIKE 'enc:v1:%%'", spec.column, spec.table)
		rows, err := r.db.Query(ctx, query)
		if err != nil {
			return err
		}
		type entry struct{ id, ws, raw string }
		var pending []entry
		for rows.Next() {
			var e entry
			if err := rows.Scan(&e.id, &e.ws, &e.raw); err != nil {
				rows.Close()
				return err
			}
			pending = append(pending, e)
		}
		rowErr := rows.Err()
		rows.Close()
		if rowErr != nil {
			return rowErr
		}
		update := fmt.Sprintf("UPDATE %[1]s SET %[2]s = ? WHERE id = ? AND workspace_id = ? AND %[2]s = ?", spec.table, spec.column)
		for _, e := range pending {
			sealed := r.sealSecret(spec.aad+e.ws+":"+e.id, e.raw)
			if !strings.HasPrefix(sealed, "enc:v1:") {
				return fmt.Errorf("could not seal integration configuration")
			}
			if _, err := r.db.Exec(ctx, update, sealed, e.id, e.ws, e.raw); err != nil {
				return err
			}
		}
	}
	return nil
}
