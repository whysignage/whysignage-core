package db

import (
	"context"
	"database/sql"
	"errors"
)

func (r *Repository) WidgetThemes(ctx context.Context, workspace string) (string, int64, error) {
	var settings string
	var rev int64
	err := r.db.QueryRow(ctx, "SELECT settings,revision FROM widget_themes WHERE workspace_id=?", workspace).Scan(&settings, &rev)
	if errors.Is(err, sql.ErrNoRows) {
		return "{}", 0, nil
	}
	return settings, rev, err
}

func (r *Repository) SaveWidgetThemes(ctx context.Context, workspace, settings string, revision int64) (bool, error) {
	var result sql.Result
	var err error
	if revision == 0 {
		result, err = r.db.Exec(ctx, "INSERT INTO widget_themes(workspace_id,revision,settings) VALUES(?,1,?) ON CONFLICT(workspace_id) DO NOTHING", workspace, settings)
	} else {
		result, err = r.db.Exec(ctx, "UPDATE widget_themes SET settings=?,revision=revision+1 WHERE workspace_id=? AND revision=?", settings, workspace, revision)
	}
	if err != nil {
		return false, err
	}
	n, err := result.RowsAffected()
	return n == 1, err
}
