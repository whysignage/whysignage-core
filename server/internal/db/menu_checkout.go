package db

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

var ErrCheckoutChanged = errors.New("checkout changed, refresh before continuing")

func (r *Repository) CheckoutConfig(ctx context.Context, id string) (string, error) {
	var raw string
	err := r.db.SQL.QueryRowContext(ctx, r.db.Rebind("SELECT checkout_config FROM menu_venues WHERE id=?"), id).Scan(&raw)
	return raw, err
}

func (r *Repository) SetCheckoutConfig(ctx context.Context, id, workspace, raw string) error {
	_, err := r.db.SQL.ExecContext(ctx, r.db.Rebind("UPDATE menu_venues SET checkout_config=? WHERE id=? AND workspace_id=?"), raw, id, workspace)
	return err
}

func (r *Repository) CheckoutState(ctx context.Context, id string) (string, error) {
	var raw string
	err := r.db.SQL.QueryRowContext(ctx, r.db.Rebind("SELECT checkout_state FROM menu_orders WHERE id=?"), id).Scan(&raw)
	return raw, err
}

// Compare-and-swap keeps a stale tab, a cashier and a webhook from committing
// incompatible totals. No network request is performed inside a DB transaction.
func (r *Repository) SaveCheckout(ctx context.Context, o *MenuOrder, previous, next, payment string) error {
	now := time.Now().UTC().Format(time.RFC3339Nano)
	res, err := r.db.SQL.ExecContext(ctx, r.db.Rebind(`UPDATE menu_orders SET checkout_state=?,payment_status=?,
 paid_at=CASE WHEN ?='paid' AND paid_at='' THEN ? ELSE paid_at END, updated_at=?
 WHERE id=? AND workspace_id=? AND checkout_state=? AND total_cents=? AND status=? AND payment_status=?`),
		next, payment, payment, now, now, o.ID, o.WorkspaceID, previous, o.TotalCents, o.Status, o.PaymentStatus)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return ErrCheckoutChanged
	}
	return nil
}

// Lock the same row before legacy cash/discount writes on both database engines.
func (r *Repository) lockCheckout(ctx context.Context, tx *sql.Tx, id, workspace string) (bool, error) {
	_, err := tx.ExecContext(ctx, r.db.Rebind("UPDATE menu_orders SET checkout_state=checkout_state WHERE id=? AND workspace_id=?"), id, workspace)
	if err != nil {
		return false, err
	}
	var raw string
	err = tx.QueryRowContext(ctx, r.db.Rebind("SELECT checkout_state FROM menu_orders WHERE id=? AND workspace_id=?"), id, workspace).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return false, ErrNotFound
	}
	return raw != "", err
}

type PaymentLine struct {
	Name string
	Qty  int
}
type PaymentRow struct {
	Lines                                                            []PaymentLine
	ID, Venue, Name, Code, Table, Created, Status, Payment, Currency string
	Total                                                            int
	Raw                                                              string `json:"-"`
}

// Exclude customer identifiers, order tokens and menu QR credentials from staff summaries.
func (r *Repository) PaymentRows(ctx context.Context, workspace string, offset int) ([]PaymentRow, error) {
	rows, err := r.db.Query(ctx, `SELECT o.id,o.venue_id,v.name,o.order_code,o.table_code,o.created_at,
 o.status,o.payment_status,v.currency,o.total_cents,o.checkout_state FROM menu_orders o
 JOIN menu_venues v ON v.id=o.venue_id AND v.workspace_id=o.workspace_id
 WHERE o.workspace_id=? ORDER BY o.created_at DESC,o.id DESC LIMIT 51 OFFSET ?`, workspace, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []PaymentRow
	for rows.Next() {
		var x PaymentRow
		if err := rows.Scan(&x.ID, &x.Venue, &x.Name, &x.Code, &x.Table, &x.Created, &x.Status, &x.Payment, &x.Currency, &x.Total, &x.Raw); err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	ids := make([]string, len(out))
	for i, r := range out {
		ids[i] = r.ID
	}
	items, err := r.loadOrderItemsMap(ctx, ids)
	if err != nil {
		return nil, err
	}
	for i, r := range out {
		for _, it := range items[r.ID] {
			out[i].Lines = append(out[i].Lines, PaymentLine{it.ItemName, it.Quantity})
		}
	}
	return out, nil
}
