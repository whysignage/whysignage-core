package db

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"strings"
	"time"
)

const (
	QRModeOneTimeDisplay  = "one_time_display"
	QRModeStaticRevocable = "static_revocable"

	QRScopeMenuOrder       = "menu_order"
	QRScopeQueueJoin       = "queue_join"
	QRScopeQRHub           = "qr_campaign"
	QRScopeRoomBook        = "room_book"
	QRScopeLocalizerSwitch = "localizer_switch"
)

func NormalizeQRScope(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "qr_hub" {
		return QRScopeQRHub
	}
	return s
}

var (
	ErrQRTokenInvalid     = errors.New("qr token invalid")
	ErrQRTokenAlreadyUsed = errors.New("qr token already used")
	ErrQRTokenExpired     = errors.New("qr token expired")
)

type QREphemeralToken struct {
	Token          string `json:"token"`
	Scope          string `json:"scope"`
	WorkspaceID    string `json:"workspace_id"`
	ResourceID     string `json:"resource_id"`
	ResourceSlug   string `json:"resource_slug"`
	ScreenID       string `json:"screen_id"`
	TableCode      string `json:"table_code,omitempty"`
	Locale         string `json:"locale,omitempty"`
	Status         string `json:"status"`
	ClaimToken     string `json:"-"`
	IssuedAt       string `json:"issued_at"`
	ExpiresAt      string `json:"expires_at"`
	ClaimedAt      string `json:"claimed_at,omitempty"`
	ConsumedAt     string `json:"consumed_at,omitempty"`
	ClaimExpiresAt string `json:"claim_expires_at,omitempty"`
}

func NormalizeQRSecurityMode(raw, fallback string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case QRModeStaticRevocable, "static":
		return QRModeStaticRevocable
	case QRModeOneTimeDisplay, "one_time", "ephemeral":
		return QRModeOneTimeDisplay
	default:
		if strings.ToLower(strings.TrimSpace(fallback)) == QRModeStaticRevocable {
			return QRModeStaticRevocable
		}
		return QRModeOneTimeDisplay
	}
}

func NormalizeQRScreenID(raw string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(raw) {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' || r == '.' || r == ':' {
			b.WriteRune(r)
			if b.Len() >= 64 {
				break
			}
		}
	}
	if b.Len() == 0 {
		return "default"
	}
	return b.String()
}

func randomSecurityHexToken(prefix string, byteLen int) (string, error) {
	if byteLen < 12 {
		byteLen = 16
	}
	buf := make([]byte, byteLen)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return prefix + hex.EncodeToString(buf), nil
}

func scanQREphemeralToken(sc interface{ Scan(...any) error }) (*QREphemeralToken, error) {
	var t QREphemeralToken
	err := sc.Scan(
		&t.Token, &t.Scope, &t.WorkspaceID, &t.ResourceID, &t.ResourceSlug,
		&t.ScreenID, &t.TableCode, &t.Locale, &t.Status, &t.ClaimToken,
		&t.IssuedAt, &t.ExpiresAt, &t.ClaimedAt, &t.ConsumedAt, &t.ClaimExpiresAt,
	)
	if err != nil {
		return nil, err
	}
	return &t, nil
}

const qrEphemeralCols = `token, scope, workspace_id, resource_id, resource_slug, screen_id, table_code, locale, status, claim_token, issued_at, expires_at, claimed_at, consumed_at, claim_expires_at`

func insertQREphemeralTokenTx(ctx context.Context, tx *sql.Tx, d *DB, scope, workspaceID, resourceID, resourceSlug, screenID, tableCode, locale string, ttlSec int, now time.Time) (*QREphemeralToken, error) {
	if ttlSec < 15 {
		ttlSec = 15
	}
	if ttlSec > 86400 {
		ttlSec = 86400
	}
	tok, err := randomSecurityHexToken("qrt_", 18)
	if err != nil {
		return nil, err
	}
	item := &QREphemeralToken{
		Token:        tok,
		Scope:        NormalizeQRScope(scope),
		WorkspaceID:  workspaceID,
		ResourceID:   resourceID,
		ResourceSlug: resourceSlug,
		ScreenID:     NormalizeQRScreenID(screenID),
		TableCode:    strings.TrimSpace(tableCode),
		Locale:       strings.TrimSpace(locale),
		Status:       "active",
		IssuedAt:     now.UTC().Format(time.RFC3339Nano),
		ExpiresAt:    now.UTC().Add(time.Duration(ttlSec) * time.Second).Format(time.RFC3339Nano),
	}
	_, err = tx.ExecContext(ctx, d.Rebind(`
		INSERT INTO qr_ephemeral_tokens (
			token, scope, workspace_id, resource_id, resource_slug, screen_id,
			table_code, locale, status, claim_token, issued_at, expires_at,
			claimed_at, consumed_at, claim_expires_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, 'active', '', ?, ?, '', '', '')`),
		item.Token, item.Scope, item.WorkspaceID, item.ResourceID, item.ResourceSlug,
		item.ScreenID, item.TableCode, item.Locale, item.IssuedAt, item.ExpiresAt,
	)
	if err != nil {
		return nil, err
	}
	return item, nil
}

// IssueOrGetScreenQRToken returns an active single-use QR token scoped to a specific physical screen.
// Different screen_ids always receive independent tokens so concurrent viewers on separate displays never collide.
func (r *Repository) IssueOrGetScreenQRToken(ctx context.Context, scope, workspaceID, resourceID, resourceSlug, screenID, tableCode, locale string, ttlSec int, forceNew bool) (*QREphemeralToken, error) {
	scope = NormalizeQRScope(scope)
	screenID = NormalizeQRScreenID(screenID)
	tableCode = strings.TrimSpace(tableCode)
	locale = strings.TrimSpace(locale)
	if ttlSec <= 0 {
		ttlSec = 180
	}
	now := time.Now().UTC()

	tx, err := r.db.SQL.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	if !forceNew {
		rows, err := tx.QueryContext(ctx, r.db.Rebind(`
			SELECT `+qrEphemeralCols+`
			FROM qr_ephemeral_tokens
			WHERE scope = ? AND resource_id = ? AND screen_id = ? AND status = 'active'
			ORDER BY issued_at DESC`), scope, resourceID, screenID)
		if err != nil {
			return nil, err
		}
		var activeMatch *QREphemeralToken
		for rows.Next() {
			t, scanErr := scanQREphemeralToken(rows)
			if scanErr != nil {
				_ = rows.Close()
				return nil, scanErr
			}
			exp, ok := parseRFC3339Safe(t.ExpiresAt)
			if ok && now.Before(exp) && t.TableCode == tableCode && t.Locale == locale {
				activeMatch = t
				break
			}
		}
		_ = rows.Close()
		if activeMatch != nil {
			if err := tx.Commit(); err != nil {
				return nil, err
			}
			return activeMatch, nil
		}
	}

	// Mark any stale active tokens for this screen as rotated before issuing a fresh one.
	if _, err := tx.ExecContext(ctx, r.db.Rebind(`
		UPDATE qr_ephemeral_tokens
		SET status = 'rotated'
		WHERE scope = ? AND resource_id = ? AND screen_id = ? AND status = 'active'`),
		scope, resourceID, screenID,
	); err != nil {
		return nil, err
	}

	nextTok, err := insertQREphemeralTokenTx(ctx, tx, r.db, scope, workspaceID, resourceID, resourceSlug, screenID, tableCode, locale, ttlSec, now)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return nextTok, nil
}

// ClaimScreenQRToken atomically claims an active screen QR token for single-scanner possession and
// immediately issues a replacement active token for that same physical screen.
// Returns (claimedTokenWithClaimSecret, nextScreenToken, err).
func (r *Repository) ClaimScreenQRToken(ctx context.Context, scope, resourceID, rawToken string, claimTTLSec, nextQRTTLSec int) (*QREphemeralToken, *QREphemeralToken, error) {
	scope = NormalizeQRScope(scope)
	rawToken = strings.TrimSpace(rawToken)
	if rawToken == "" {
		return nil, nil, ErrQRTokenInvalid
	}
	if claimTTLSec <= 0 {
		claimTTLSec = 900
	}
	if nextQRTTLSec <= 0 {
		nextQRTTLSec = 180
	}
	now := time.Now().UTC()

	tx, err := r.db.SQL.BeginTx(ctx, nil)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = tx.Rollback() }()

	tok, err := scanQREphemeralToken(tx.QueryRowContext(ctx, r.db.Rebind(`
		SELECT `+qrEphemeralCols+` FROM qr_ephemeral_tokens WHERE token = ? AND scope = ? AND resource_id = ?`),
		rawToken, scope, resourceID,
	))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil, ErrQRTokenInvalid
	}
	if err != nil {
		return nil, nil, err
	}
	if tok.Status != "active" {
		return nil, nil, ErrQRTokenAlreadyUsed
	}
	if exp, ok := parseRFC3339Safe(tok.ExpiresAt); ok && now.After(exp) {
		_, _ = tx.ExecContext(ctx, r.db.Rebind(`UPDATE qr_ephemeral_tokens SET status = 'expired' WHERE token = ? AND status = 'active'`), tok.Token)
		_ = tx.Commit()
		return nil, nil, ErrQRTokenExpired
	}

	claimSecret, err := randomSecurityHexToken("qrc_", 18)
	if err != nil {
		return nil, nil, err
	}
	nowStr := now.Format(time.RFC3339Nano)
	claimExpStr := now.Add(time.Duration(claimTTLSec) * time.Second).Format(time.RFC3339Nano)

	res, err := tx.ExecContext(ctx, r.db.Rebind(`
		UPDATE qr_ephemeral_tokens
		SET status = 'claimed', claim_token = ?, claimed_at = ?, claim_expires_at = ?
		WHERE token = ? AND scope = ? AND resource_id = ? AND status = 'active'`),
		claimSecret, nowStr, claimExpStr, tok.Token, scope, resourceID,
	)
	if err != nil {
		return nil, nil, err
	}
	if affected, _ := res.RowsAffected(); affected != 1 {
		return nil, nil, ErrQRTokenAlreadyUsed
	}

	tok.Status = "claimed"
	tok.ClaimToken = claimSecret
	tok.ClaimedAt = nowStr
	tok.ClaimExpiresAt = claimExpStr

	nextTok, err := insertQREphemeralTokenTx(ctx, tx, r.db, tok.Scope, tok.WorkspaceID, tok.ResourceID, tok.ResourceSlug, tok.ScreenID, tok.TableCode, tok.Locale, nextQRTTLSec, now)
	if err != nil {
		return nil, nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, nil, err
	}
	return tok, nextTok, nil
}

// ConsumeQRTokenOrClaim atomically finalizes either an active direct QR token or a previously claimed
// single-user session token. When an active direct QR token is consumed, a fresh replacement token
// for its screen_id is returned so the source screen rotates immediately.
func (r *Repository) ConsumeQRTokenOrClaim(ctx context.Context, scope, resourceID, qrToken, claimToken string, nextQRTTLSec int) (*QREphemeralToken, *QREphemeralToken, error) {
	scope = NormalizeQRScope(scope)
	qrToken = strings.TrimSpace(qrToken)
	claimToken = strings.TrimSpace(claimToken)
	if claimToken == "" && qrToken == "" {
		return nil, nil, ErrQRTokenInvalid
	}
	if nextQRTTLSec <= 0 {
		nextQRTTLSec = 180
	}
	now := time.Now().UTC()
	nowStr := now.Format(time.RFC3339Nano)

	tx, err := r.db.SQL.BeginTx(ctx, nil)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = tx.Rollback() }()

	if claimToken != "" {
		tok, err := scanQREphemeralToken(tx.QueryRowContext(ctx, r.db.Rebind(`
			SELECT `+qrEphemeralCols+` FROM qr_ephemeral_tokens WHERE claim_token = ? AND scope = ? AND resource_id = ?`),
			claimToken, scope, resourceID,
		))
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil, ErrQRTokenInvalid
		}
		if err != nil {
			return nil, nil, err
		}
		if tok.Status != "claimed" {
			return nil, nil, ErrQRTokenAlreadyUsed
		}
		if exp, ok := parseRFC3339Safe(tok.ClaimExpiresAt); ok && now.After(exp) {
			_, _ = tx.ExecContext(ctx, r.db.Rebind(`UPDATE qr_ephemeral_tokens SET status = 'expired' WHERE token = ? AND status = 'claimed'`), tok.Token)
			_ = tx.Commit()
			return nil, nil, ErrQRTokenExpired
		}
		res, err := tx.ExecContext(ctx, r.db.Rebind(`
			UPDATE qr_ephemeral_tokens SET status = 'consumed', consumed_at = ?
			WHERE token = ? AND status = 'claimed'`), nowStr, tok.Token)
		if err != nil {
			return nil, nil, err
		}
		if affected, _ := res.RowsAffected(); affected != 1 {
			return nil, nil, ErrQRTokenAlreadyUsed
		}
		tok.Status = "consumed"
		tok.ConsumedAt = nowStr
		if err := tx.Commit(); err != nil {
			return nil, nil, err
		}
		return tok, nil, nil
	}

	// Direct single-step QR token consume: claim+consume atomically & issue next screen token.
	tok, err := scanQREphemeralToken(tx.QueryRowContext(ctx, r.db.Rebind(`
		SELECT `+qrEphemeralCols+` FROM qr_ephemeral_tokens WHERE token = ? AND scope = ? AND resource_id = ?`),
		qrToken, scope, resourceID,
	))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil, ErrQRTokenInvalid
	}
	if err != nil {
		return nil, nil, err
	}
	if tok.Status != "active" {
		return nil, nil, ErrQRTokenAlreadyUsed
	}
	if exp, ok := parseRFC3339Safe(tok.ExpiresAt); ok && now.After(exp) {
		_, _ = tx.ExecContext(ctx, r.db.Rebind(`UPDATE qr_ephemeral_tokens SET status = 'expired' WHERE token = ? AND status = 'active'`), tok.Token)
		_ = tx.Commit()
		return nil, nil, ErrQRTokenExpired
	}
	res, err := tx.ExecContext(ctx, r.db.Rebind(`
		UPDATE qr_ephemeral_tokens SET status = 'consumed', claimed_at = ?, consumed_at = ?
		WHERE token = ? AND status = 'active'`), nowStr, nowStr, tok.Token)
	if err != nil {
		return nil, nil, err
	}
	if affected, _ := res.RowsAffected(); affected != 1 {
		return nil, nil, ErrQRTokenAlreadyUsed
	}
	tok.Status = "consumed"
	tok.ConsumedAt = nowStr

	nextTok, err := insertQREphemeralTokenTx(ctx, tx, r.db, tok.Scope, tok.WorkspaceID, tok.ResourceID, tok.ResourceSlug, tok.ScreenID, tok.TableCode, tok.Locale, nextQRTTLSec, now)
	if err != nil {
		return nil, nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, nil, err
	}
	return tok, nextTok, nil
}

func (r *Repository) GetQREphemeralToken(ctx context.Context, rawToken string) (*QREphemeralToken, error) {
	row := r.db.QueryRow(ctx, `SELECT `+qrEphemeralCols+` FROM qr_ephemeral_tokens WHERE token = ?`, strings.TrimSpace(rawToken))
	tok, err := scanQREphemeralToken(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return tok, err
}

// RotateQRCampaignShortCode revokes the current static short_code and replaces it with a new unique code,
// rendering all previously printed or shared QRs for the campaign unusable until re-distributed.
func (r *Repository) RotateQRCampaignShortCode(ctx context.Context, workspaceID, campaignID string) (*QRCampaign, error) {
	existing, err := r.GetQRCampaign(ctx, campaignID)
	if err != nil {
		return nil, err
	}
	if existing.WorkspaceID != workspaceID {
		return nil, ErrNotFound
	}
	newCode, err := r.ensureUniqueQRCode(ctx, generateQRShortCode(), campaignID)
	if err != nil {
		return nil, err
	}
	now := nowRFC3339()
	res, err := r.db.Exec(ctx, `
		UPDATE qr_campaigns
		SET short_code = ?, revoked_version = revoked_version + 1, updated_at = ?
		WHERE id = ? AND workspace_id = ?`,
		newCode, now, campaignID, workspaceID,
	)
	if err != nil {
		return nil, menuMapErr(err)
	}
	if err := menuCheckAffected(res); err != nil {
		return nil, err
	}
	return r.GetQRCampaign(ctx, campaignID)
}

// RotateMenuStaticToken rotates a menu venue's revocable static QR token, invalidating old printed/shared static QRs.
func (r *Repository) RotateMenuStaticToken(ctx context.Context, workspaceID, venueID string) (*MenuVenue, error) {
	tok, err := randomSecurityHexToken("mst_", 12)
	if err != nil {
		return nil, err
	}
	now := nowRFC3339()
	res, err := r.db.Exec(ctx, `
		UPDATE menu_venues SET static_access_token = ?, updated_at = ?
		WHERE id = ? AND workspace_id = ?`,
		tok, now, venueID, workspaceID,
	)
	if err != nil {
		return nil, menuMapErr(err)
	}
	if err := menuCheckAffected(res); err != nil {
		return nil, err
	}
	return r.GetMenuVenue(ctx, venueID)
}

// RotateQueueStaticToken rotates a queue location's revocable static QR token, invalidating old printed/shared static QRs.
func (r *Repository) RotateQueueStaticToken(ctx context.Context, workspaceID, locationID string) (*QueueLocation, error) {
	tok, err := randomSecurityHexToken("qst_", 12)
	if err != nil {
		return nil, err
	}
	now := nowRFC3339()
	res, err := r.db.Exec(ctx, `
		UPDATE queue_locations SET static_access_token = ?, updated_at = ?
		WHERE id = ? AND workspace_id = ?`,
		tok, now, locationID, workspaceID,
	)
	if err != nil {
		return nil, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil, ErrNotFound
	}
	return r.GetQueueLocation(ctx, workspaceID, locationID)
}
