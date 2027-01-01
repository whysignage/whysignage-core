package db

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
)

var (
	ErrQRCampaignDisabled = errors.New("qr campaign is paused or expired")
)

type QRVCard struct {
	FullName string `json:"full_name"`
	Org      string `json:"org"`
	Title    string `json:"title"`
	Phone    string `json:"phone"`
	Email    string `json:"email"`
	Website  string `json:"website"`
	Address  string `json:"address"`
}

type QRFormSchema struct {
	DailyCountLabel    string `json:"daily_count_label,omitempty"`
	DailyCountTimezone string `json:"daily_count_timezone,omitempty"`
	Heading            string `json:"heading"`
	Subheading         string `json:"subheading"`
	AskName            bool   `json:"ask_name"`
	AskEmail           bool   `json:"ask_email"`
	AskPhone           bool   `json:"ask_phone"`
	AskCompany         bool   `json:"ask_company"`
	AskNotes           bool   `json:"ask_notes"`
	ConsentLabel       string `json:"consent_label"`
	SubmitLabel        string `json:"submit_label"`
	SuccessCopy        string `json:"success_copy"`
	RedirectAfter      string `json:"redirect_after"`
}

type QRCampaign struct {
	ID              string       `json:"id"`
	WorkspaceID     string       `json:"workspace_id"`
	ShortCode       string       `json:"short_code"`
	Name            string       `json:"name"`
	Description     string       `json:"description"`
	TargetType      string       `json:"target_type"` // url | content | form | wifi | vcard
	TargetURL       string       `json:"target_url"`
	ContentKind     string       `json:"content_kind"` // menu | queue | wayfinder | playlist | media
	ContentRef      string       `json:"content_ref"`
	WifiSSID        string       `json:"wifi_ssid"`
	WifiPassword    string       `json:"wifi_password"`
	WifiEncryption  string       `json:"wifi_encryption"` // WPA | WEP | nopass
	WifiHidden      bool         `json:"wifi_hidden"`
	VCard           QRVCard      `json:"vcard"`
	FormSchema      QRFormSchema `json:"form_schema"`
	UTMSource       string       `json:"utm_source"`
	UTMMedium       string       `json:"utm_medium"`
	UTMCampaign     string       `json:"utm_campaign"`
	Active          bool         `json:"active"`
	ExpiresAt       string       `json:"expires_at"`
	ForegroundColor string       `json:"foreground_color"`
	BackgroundColor string       `json:"background_color"`
	DisplayTitle    string       `json:"display_title"`
	DisplaySubtitle string       `json:"display_subtitle"`
	DefaultLocale   string       `json:"default_locale"`
	PublicBaseURL   string       `json:"public_base_url"`
	TotalScans      int          `json:"total_scans"`
	LastScannedAt   string       `json:"last_scanned_at"`
	QRMode          string       `json:"qr_mode"`
	OneTimeTTLSec   int          `json:"one_time_ttl_sec"`
	RevokedVersion  int          `json:"revoked_version"`
	CreatedAt       string       `json:"created_at"`
	UpdatedAt       string       `json:"updated_at"`
}

type QRFormSubmission struct {
	ID          string            `json:"id"`
	CampaignID  string            `json:"campaign_id"`
	WorkspaceID string            `json:"workspace_id"`
	Name        string            `json:"name"`
	Email       string            `json:"email"`
	Phone       string            `json:"phone"`
	Company     string            `json:"company"`
	Notes       string            `json:"notes"`
	Consent     bool              `json:"consent"`
	Extra       map[string]string `json:"extra"`
	Locale      string            `json:"locale"`
	IPHash      string            `json:"-"`
	CreatedAt   string            `json:"created_at"`
}

type QRAnalytics struct {
	CampaignID       string           `json:"campaign_id"`
	ShortCode        string           `json:"short_code"`
	DateFrom         string           `json:"date_from"`
	DateTo           string           `json:"date_to"`
	TotalScans       int              `json:"total_scans"`
	UniqueScans      int              `json:"unique_scans"`
	SubmissionsCount int              `json:"submissions_count"`
	ConversionRate   float64          `json:"conversion_rate_pct"`
	ByOS             map[string]int   `json:"by_os"`
	ByDay            []map[string]any `json:"by_day"`
	ByHour           []map[string]any `json:"by_hour"`
}

func NormalizeQRShortCode(raw string) string {
	var b strings.Builder
	lastDash := false
	for _, r := range strings.ToLower(strings.TrimSpace(raw)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			lastDash = false
		} else if (r == '-' || r == '_') && !lastDash && b.Len() > 0 {
			b.WriteByte('-')
			lastDash = true
		}
		if b.Len() >= 32 {
			break
		}
	}
	return strings.Trim(b.String(), "-")
}

func generateQRShortCode() string {
	const alpha = "abcdefghjkmnpqrstuvwxyz23456789"
	buf := make([]byte, 7)
	_, _ = rand.Read(buf)
	out := make([]byte, 7)
	for i, b := range buf {
		out[i] = alpha[int(b)%len(alpha)]
	}
	return string(out)
}

func normalizeQRTargetType(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "content", "form", "wifi", "vcard":
		return strings.ToLower(strings.TrimSpace(raw))
	default:
		return "url"
	}
}

func normalizeQRWifiEncryption(raw string) string {
	switch strings.ToUpper(strings.TrimSpace(raw)) {
	case "WEP":
		return "WEP"
	case "NOPASS", "NONE", "OPEN":
		return "nopass"
	default:
		return "WPA"
	}
}

func defaultQRFormSchema(fs QRFormSchema) QRFormSchema {
	if !fs.AskName && !fs.AskEmail && !fs.AskPhone && !fs.AskCompany && !fs.AskNotes {
		fs.AskName = true
		fs.AskEmail = true
		fs.AskPhone = true
		fs.AskNotes = true
	}
	return fs
}

func scanQRCampaign(sc interface{ Scan(...any) error }) (*QRCampaign, error) {
	var c QRCampaign
	var wifiHidden, active flexBool
	var vcRaw, fsRaw string
	if err := sc.Scan(
		&c.ID, &c.WorkspaceID, &c.ShortCode, &c.Name, &c.Description, &c.TargetType,
		&c.TargetURL, &c.ContentKind, &c.ContentRef, &c.WifiSSID, &c.WifiPassword,
		&c.WifiEncryption, &wifiHidden, &vcRaw, &fsRaw, &c.UTMSource, &c.UTMMedium,
		&c.UTMCampaign, &active, &c.ExpiresAt, &c.ForegroundColor, &c.BackgroundColor,
		&c.DisplayTitle, &c.DisplaySubtitle, &c.DefaultLocale, &c.PublicBaseURL,
		&c.TotalScans, &c.LastScannedAt, &c.QRMode, &c.OneTimeTTLSec, &c.RevokedVersion,
		&c.CreatedAt, &c.UpdatedAt,
	); err != nil {
		return nil, menuMapErr(err)
	}
	c.WifiHidden = wifiHidden.val
	c.Active = active.val
	c.QRMode = NormalizeQRSecurityMode(c.QRMode, QRModeStaticRevocable)
	if c.OneTimeTTLSec <= 0 {
		c.OneTimeTTLSec = 180
	}
	if c.RevokedVersion <= 0 {
		c.RevokedVersion = 1
	}
	_ = json.Unmarshal([]byte(vcRaw), &c.VCard)
	_ = json.Unmarshal([]byte(fsRaw), &c.FormSchema)
	return &c, nil
}

const qrCampaignCols = `id, workspace_id, short_code, name, description, target_type, target_url, content_kind, content_ref, wifi_ssid, wifi_password, wifi_encryption, wifi_hidden, vcard_json, form_schema_json, utm_source, utm_medium, utm_campaign, active, expires_at, foreground_color, background_color, display_title, display_subtitle, default_locale, public_base_url, total_scans, last_scanned_at, qr_mode, one_time_ttl_sec, revoked_version, created_at, updated_at`

func (r *Repository) ensureUniqueQRCode(ctx context.Context, requested, excludeID string) (string, error) {
	base := NormalizeQRShortCode(requested)
	if base == "" {
		base = generateQRShortCode()
	}
	candidate := base
	for i := 2; i < 100; i++ {
		var existingID string
		err := r.db.QueryRow(ctx, `SELECT id FROM qr_campaigns WHERE short_code = ?`, candidate).Scan(&existingID)
		if errors.Is(err, sql.ErrNoRows) || existingID == excludeID {
			return candidate, nil
		}
		if err != nil {
			return "", err
		}
		candidate = fmt.Sprintf("%s-%d", base, i)
	}
	return base + "-" + hex.EncodeToString([]byte{byte(time.Now().UnixNano())}), nil
}

func (r *Repository) CreateQRCampaign(ctx context.Context, c *QRCampaign) error {
	if c == nil || strings.TrimSpace(c.Name) == "" {
		return errors.New("qr campaign name is required")
	}
	code, err := r.ensureUniqueQRCode(ctx, c.ShortCode, c.ID)
	if err != nil {
		return err
	}
	now := nowRFC3339()
	if c.ID == "" {
		c.ID = uuid.NewString()
	}
	c.ShortCode = code
	c.Name = strings.TrimSpace(c.Name)
	c.TargetType = normalizeQRTargetType(c.TargetType)
	c.WifiEncryption = normalizeQRWifiEncryption(c.WifiEncryption)
	c.FormSchema = defaultQRFormSchema(c.FormSchema)
	if strings.TrimSpace(c.ForegroundColor) == "" {
		c.ForegroundColor = "#0f172a"
	}
	if strings.TrimSpace(c.BackgroundColor) == "" {
		c.BackgroundColor = "#ffffff"
	}
	if strings.TrimSpace(c.DefaultLocale) == "" {
		c.DefaultLocale = "it"
	}
	c.PublicBaseURL = strings.TrimRight(strings.TrimSpace(c.PublicBaseURL), "/")
	c.QRMode = NormalizeQRSecurityMode(c.QRMode, QRModeStaticRevocable)
	if c.OneTimeTTLSec <= 0 {
		c.OneTimeTTLSec = 180
	}
	if c.RevokedVersion <= 0 {
		c.RevokedVersion = 1
	}
	c.CreatedAt = now
	c.UpdatedAt = now
	vcRaw, _ := json.Marshal(c.VCard)
	fsRaw, _ := json.Marshal(c.FormSchema)

	_, err = r.db.Exec(ctx, `
		INSERT INTO qr_campaigns (
			id, workspace_id, short_code, name, description, target_type, target_url,
			content_kind, content_ref, wifi_ssid, wifi_password, wifi_encryption,
			wifi_hidden, vcard_json, form_schema_json, utm_source, utm_medium,
			utm_campaign, active, expires_at, foreground_color, background_color,
			display_title, display_subtitle, default_locale, public_base_url,
			total_scans, last_scanned_at, qr_mode, one_time_ttl_sec, revoked_version,
			created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 0, '', ?, ?, ?, ?, ?)`,
		c.ID, c.WorkspaceID, c.ShortCode, c.Name, c.Description, c.TargetType, c.TargetURL,
		c.ContentKind, c.ContentRef, c.WifiSSID, c.WifiPassword, c.WifiEncryption,
		boolToInt(c.WifiHidden), string(vcRaw), string(fsRaw), c.UTMSource, c.UTMMedium,
		c.UTMCampaign, boolToInt(c.Active), c.ExpiresAt, c.ForegroundColor, c.BackgroundColor,
		c.DisplayTitle, c.DisplaySubtitle, c.DefaultLocale, c.PublicBaseURL,
		c.QRMode, c.OneTimeTTLSec, c.RevokedVersion, c.CreatedAt, c.UpdatedAt,
	)
	return menuMapErr(err)
}

func (r *Repository) ListQRCampaigns(ctx context.Context, workspaceID string) ([]QRCampaign, error) {
	rows, err := r.db.Query(ctx, `SELECT `+qrCampaignCols+` FROM qr_campaigns WHERE workspace_id = ? ORDER BY created_at DESC`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []QRCampaign{}
	for rows.Next() {
		c, err := scanQRCampaign(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *c)
	}
	return out, rows.Err()
}

func (r *Repository) GetQRCampaign(ctx context.Context, id string) (*QRCampaign, error) {
	return scanQRCampaign(r.db.QueryRow(ctx, `SELECT `+qrCampaignCols+` FROM qr_campaigns WHERE id = ?`, id))
}

func (r *Repository) GetQRCampaignByCode(ctx context.Context, shortCode string) (*QRCampaign, error) {
	return scanQRCampaign(r.db.QueryRow(ctx, `SELECT `+qrCampaignCols+` FROM qr_campaigns WHERE short_code = ?`, NormalizeQRShortCode(shortCode)))
}

// UpdateQRCampaign updates target/destination/theme/form without modifying short_code unless explicitly requested,
// guaranteeing printed QR codes continue resolving seamlessly.
func (r *Repository) UpdateQRCampaign(ctx context.Context, c *QRCampaign) error {
	c.Name = strings.TrimSpace(c.Name)
	if c.Name == "" {
		return errors.New("qr campaign name is required")
	}
	c.TargetType = normalizeQRTargetType(c.TargetType)
	c.WifiEncryption = normalizeQRWifiEncryption(c.WifiEncryption)
	c.FormSchema = defaultQRFormSchema(c.FormSchema)
	c.PublicBaseURL = strings.TrimRight(strings.TrimSpace(c.PublicBaseURL), "/")
	c.QRMode = NormalizeQRSecurityMode(c.QRMode, QRModeStaticRevocable)
	if c.OneTimeTTLSec <= 0 {
		c.OneTimeTTLSec = 180
	}
	c.UpdatedAt = nowRFC3339()
	vcRaw, _ := json.Marshal(c.VCard)
	fsRaw, _ := json.Marshal(c.FormSchema)

	res, err := r.db.Exec(ctx, `
		UPDATE qr_campaigns SET
			name=?, description=?, target_type=?, target_url=?, content_kind=?, content_ref=?,
			wifi_ssid=?, wifi_password=?, wifi_encryption=?, wifi_hidden=?,
			vcard_json=?, form_schema_json=?, utm_source=?, utm_medium=?, utm_campaign=?,
			active=?, expires_at=?, foreground_color=?, background_color=?,
			display_title=?, display_subtitle=?, default_locale=?, public_base_url=?,
			qr_mode=?, one_time_ttl_sec=?, updated_at=?
		WHERE id=? AND workspace_id=?`,
		c.Name, c.Description, c.TargetType, c.TargetURL, c.ContentKind, c.ContentRef,
		c.WifiSSID, c.WifiPassword, c.WifiEncryption, boolToInt(c.WifiHidden),
		string(vcRaw), string(fsRaw), c.UTMSource, c.UTMMedium, c.UTMCampaign,
		boolToInt(c.Active), c.ExpiresAt, c.ForegroundColor, c.BackgroundColor,
		c.DisplayTitle, c.DisplaySubtitle, c.DefaultLocale, c.PublicBaseURL,
		c.QRMode, c.OneTimeTTLSec, c.UpdatedAt,
		c.ID, c.WorkspaceID,
	)
	if err != nil {
		return menuMapErr(err)
	}
	return menuCheckAffected(res)
}

func (r *Repository) DeleteQRCampaign(ctx context.Context, id, workspaceID string) error {
	res, err := r.db.Exec(ctx, `DELETE FROM qr_campaigns WHERE id=? AND workspace_id=?`, id, workspaceID)
	if err != nil {
		return err
	}
	return menuCheckAffected(res)
}

func IsQRCampaignUsable(c *QRCampaign, now time.Time) bool {
	if c == nil || !c.Active {
		return false
	}
	if strings.TrimSpace(c.ExpiresAt) != "" {
		if exp, ok := parseRFC3339Safe(c.ExpiresAt); ok && now.After(exp) {
			return false
		}
	}
	return true
}

func (r *Repository) RecordQRScan(ctx context.Context, c *QRCampaign, ipHash, osFamily, referer, locale string) error {
	now := time.Now().UTC()
	nowStr := now.Format(time.RFC3339Nano)
	scanDate := now.Format("2006-01-02")
	scanHour := now.Format("15:00")
	tx, err := r.db.SQL.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx, r.db.Rebind(`
		INSERT INTO qr_scan_events (
			id, campaign_id, workspace_id, scan_date, scan_hour, ip_hash, os_family, referer, locale, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`),
		uuid.NewString(), c.ID, c.WorkspaceID, scanDate, scanHour, ipHash, osFamily, referer, locale, nowStr,
	); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, r.db.Rebind(`
		UPDATE qr_campaigns SET total_scans = total_scans + 1, last_scanned_at = ? WHERE id = ?`),
		nowStr, c.ID,
	); err != nil {
		return err
	}
	return tx.Commit()
}

func (r *Repository) QRDailySubmissions(ctx context.Context, c *QRCampaign, now time.Time) (int, error) {
	loc, err := time.LoadLocation(c.FormSchema.DailyCountTimezone)
	if err != nil {
		return 0, err
	}
	y, m, d := now.In(loc).Date()
	start := time.Date(y, m, d, 0, 0, 0, 0, loc)
	var n int
	err = r.db.QueryRow(ctx, `SELECT COUNT(*) FROM qr_form_submissions WHERE workspace_id=? AND campaign_id=? AND created_at>=? AND created_at<?`, c.WorkspaceID, c.ID, start.UTC().Format(time.RFC3339), start.AddDate(0, 0, 1).UTC().Format(time.RFC3339)).Scan(&n)
	return n, err
}

func (r *Repository) CreateQRFormSubmission(ctx context.Context, s *QRFormSubmission) error {
	if s == nil {
		return errors.New("submission is required")
	}
	if s.ID == "" {
		s.ID = uuid.NewString()
	}
	s.CreatedAt = nowRFC3339()
	if s.Extra == nil {
		s.Extra = map[string]string{}
	}
	rawExtra, _ := json.Marshal(s.Extra)
	_, err := r.db.Exec(ctx, `
		INSERT INTO qr_form_submissions (
			id, campaign_id, workspace_id, name, email, phone, company, notes, consent, extra_json, locale, ip_hash, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		s.ID, s.CampaignID, s.WorkspaceID, strings.TrimSpace(s.Name), strings.TrimSpace(s.Email),
		strings.TrimSpace(s.Phone), strings.TrimSpace(s.Company), strings.TrimSpace(s.Notes),
		boolToInt(s.Consent), string(rawExtra), s.Locale, s.IPHash, s.CreatedAt,
	)
	return menuMapErr(err)
}

func (r *Repository) ListQRFormSubmissions(ctx context.Context, campaignID, workspaceID string, limit int) ([]QRFormSubmission, error) {
	if limit <= 0 {
		limit = 200
	}
	rows, err := r.db.Query(ctx, `
		SELECT id, campaign_id, workspace_id, name, email, phone, company, notes, consent, extra_json, locale, ip_hash, created_at
		FROM qr_form_submissions WHERE campaign_id = ? AND workspace_id = ? ORDER BY created_at DESC LIMIT ?`,
		campaignID, workspaceID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []QRFormSubmission{}
	for rows.Next() {
		var s QRFormSubmission
		var consent flexBool
		var rawExtra string
		if err := rows.Scan(
			&s.ID, &s.CampaignID, &s.WorkspaceID, &s.Name, &s.Email, &s.Phone,
			&s.Company, &s.Notes, &consent, &rawExtra, &s.Locale, &s.IPHash, &s.CreatedAt,
		); err != nil {
			return nil, err
		}
		s.Consent = consent.val
		s.Extra = map[string]string{}
		_ = json.Unmarshal([]byte(rawExtra), &s.Extra)
		out = append(out, s)
	}
	return out, rows.Err()
}

func (r *Repository) GetQRAnalytics(ctx context.Context, campaignID, workspaceID, dateFrom, dateTo string) (*QRAnalytics, error) {
	c, err := r.GetQRCampaign(ctx, campaignID)
	if err != nil {
		return nil, err
	}
	if c.WorkspaceID != workspaceID {
		return nil, ErrNotFound
	}
	today := time.Now().UTC().Format("2006-01-02")
	if strings.TrimSpace(dateFrom) == "" {
		dateFrom = time.Now().UTC().AddDate(0, 0, -30).Format("2006-01-02")
	}
	if strings.TrimSpace(dateTo) == "" {
		dateTo = today
	}

	rows, err := r.db.Query(ctx, `
		SELECT scan_date, scan_hour, ip_hash, os_family
		FROM qr_scan_events
		WHERE campaign_id = ? AND scan_date >= ? AND scan_date <= ?
		ORDER BY created_at ASC`, campaignID, dateFrom, dateTo)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	uniqueSet := make(map[string]struct{})
	byOS := make(map[string]int)
	dayMap := make(map[string]int)
	hourMap := make(map[string]int)
	total := 0
	for rows.Next() {
		var sd, sh, iph, osf string
		if err := rows.Scan(&sd, &sh, &iph, &osf); err != nil {
			return nil, err
		}
		total++
		uniqueSet[sd+"|"+iph] = struct{}{}
		byOS[osf]++
		dayMap[sd]++
		hourMap[sh]++
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	var subCount int
	_ = r.db.QueryRow(ctx, `SELECT COUNT(*) FROM qr_form_submissions WHERE campaign_id = ?`, campaignID).Scan(&subCount)

	days := make([]string, 0, len(dayMap))
	for d := range dayMap {
		days = append(days, d)
	}
	sort.Strings(days)
	byDay := make([]map[string]any, 0, len(days))
	for _, d := range days {
		byDay = append(byDay, map[string]any{"date": d, "scans": dayMap[d]})
	}

	hours := make([]string, 0, len(hourMap))
	for h := range hourMap {
		hours = append(hours, h)
	}
	sort.Strings(hours)
	byHour := make([]map[string]any, 0, len(hours))
	for _, h := range hours {
		byHour = append(byHour, map[string]any{"hour": h, "scans": hourMap[h]})
	}

	conv := 0.0
	if total > 0 && subCount > 0 {
		conv = float64(subCount*10000/total) / 100.0
	}

	return &QRAnalytics{
		CampaignID:       c.ID,
		ShortCode:        c.ShortCode,
		DateFrom:         dateFrom,
		DateTo:           dateTo,
		TotalScans:       total,
		UniqueScans:      len(uniqueSet),
		SubmissionsCount: subCount,
		ConversionRate:   conv,
		ByOS:             byOS,
		ByDay:            byDay,
		ByHour:           byHour,
	}, nil
}
