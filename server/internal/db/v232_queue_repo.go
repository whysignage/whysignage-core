package db

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

var (
	ErrQueueClosed          = errors.New("queue location is closed")
	ErrQueueFull            = errors.New("queue waiting capacity reached")
	ErrQueueNoWaiting       = errors.New("no waiting tickets available")
	ErrQueueServiceInactive = errors.New("queue service is inactive")
	ErrQueueConflict        = errors.New("queue resource conflict")
)

type QueueLocation struct {
	ID             string `json:"id"`
	WorkspaceID    string `json:"workspace_id"`
	Slug           string `json:"slug"`
	Name           string `json:"name"`
	Description    string `json:"description"`
	Timezone       string `json:"timezone"`
	DefaultLocale  string `json:"default_locale"`
	Status         string `json:"status"` // open | paused | closed
	MaxWaiting     int    `json:"max_waiting"`
	AvgServiceSec  int    `json:"avg_service_sec"`
	RequireQRToken bool   `json:"require_qr_token"`
	QRRotationSec  int    `json:"qr_rotation_sec"`
	EnableSound    bool   `json:"enable_sound"`
	EnableTTS      bool   `json:"enable_tts"`
	VoiceLocale    string `json:"voice_locale"`
	AccentColor    string `json:"accent_color"`
	WelcomeMessage string `json:"welcome_message"`
	BoardFooter       string `json:"board_footer"`
	AutoResetDaily    bool   `json:"auto_reset_daily"`
	PublicBaseURL     string `json:"public_base_url"`
	QRSecurityMode    string `json:"qr_security_mode"`
	StaticAccessToken string `json:"static_access_token"`
	CreatedAt         string `json:"created_at"`
	UpdatedAt         string `json:"updated_at"`
}

type QueueService struct {
	ID                  string `json:"id"`
	LocationID          string `json:"location_id"`
	WorkspaceID         string `json:"workspace_id"`
	Code                string `json:"code"`
	Name                string `json:"name"`
	Description         string `json:"description"`
	Color               string `json:"color"`
	PriorityWeight      int    `json:"priority_weight"`
	EstimatedServiceSec int    `json:"estimated_service_sec"`
	Active              bool   `json:"active"`
	SortOrder           int    `json:"sort_order"`
	NextSeq             int    `json:"next_seq"`
	LastResetDate       string `json:"last_reset_date"`
	WaitingCount        int    `json:"waiting_count,omitempty"`
	EstimatedWaitSec    int    `json:"estimated_wait_sec,omitempty"`
	CreatedAt           string `json:"created_at"`
	UpdatedAt           string `json:"updated_at"`
}

type QueueCounter struct {
	ID              string       `json:"id"`
	LocationID      string       `json:"location_id"`
	WorkspaceID     string       `json:"workspace_id"`
	Code            string       `json:"code"`
	Name            string       `json:"name"`
	ServiceIDs      []string     `json:"service_ids"`
	Status          string       `json:"status"` // open | paused | closed
	OperatorUserID  string       `json:"operator_user_id"`
	CurrentTicketID string       `json:"current_ticket_id"`
	CurrentTicket   *QueueTicket `json:"current_ticket,omitempty"`
	CreatedAt       string       `json:"created_at"`
	UpdatedAt       string       `json:"updated_at"`
}

type QueueTicket struct {
	ID             string `json:"id"`
	LocationID     string `json:"location_id"`
	ServiceID      string `json:"service_id"`
	WorkspaceID    string `json:"workspace_id"`
	ServiceDate    string `json:"service_date"`
	SeqNumber      int    `json:"seq_number"`
	TicketCode     string `json:"ticket_code"`
	PublicToken    string `json:"public_token"`
	Status         string `json:"status"` // waiting | called | serving | completed | no_show | cancelled
	Priority       int    `json:"priority"`
	CustomerName   string `json:"customer_name"`
	CustomerNote   string `json:"customer_note"`
	Locale         string `json:"locale"`
	CounterID      string `json:"counter_id"`
	CounterName    string `json:"counter_name"`
	CalledByUserID string `json:"called_by_user_id"`
	RecallCount    int    `json:"recall_count"`
	ServiceCode    string `json:"service_code,omitempty"`
	ServiceName    string `json:"service_name,omitempty"`
	ServiceColor   string `json:"service_color,omitempty"`
	CreatedAt      string `json:"created_at"`
	CalledAt       string `json:"called_at,omitempty"`
	ServingAt      string `json:"serving_at,omitempty"`
	CompletedAt    string `json:"completed_at,omitempty"`
	UpdatedAt      string `json:"updated_at"`
}

type QueueLocationStats struct {
	ServiceDate    string `json:"service_date"`
	WaitingCount   int    `json:"waiting_count"`
	ActiveCount    int    `json:"active_count"`
	CompletedCount int    `json:"completed_count"`
	NoShowCount    int    `json:"no_show_count"`
	CancelledCount int    `json:"cancelled_count"`
	TotalIssued    int    `json:"total_issued"`
	AvgWaitSec     int    `json:"avg_wait_sec"`
	AvgServiceSec  int    `json:"avg_service_sec"`
}

type QueueLocationDetail struct {
	Location       QueueLocation      `json:"location"`
	Services       []QueueService     `json:"services"`
	Counters       []QueueCounter     `json:"counters"`
	WaitingTickets []QueueTicket      `json:"waiting_tickets"`
	ActiveTickets  []QueueTicket      `json:"active_tickets"`
	RecentTickets  []QueueTicket      `json:"recent_tickets"`
	Stats          QueueLocationStats `json:"stats"`
}

type QueuePublicState struct {
	Location     QueueLocation  `json:"location"`
	Services     []QueueService `json:"services"`
	Counters     []QueueCounter `json:"counters"`
	CurrentCall  *QueueTicket   `json:"current_call,omitempty"`
	RecentCalls  []QueueTicket  `json:"recent_calls"`
	TotalWaiting int            `json:"total_waiting"`
	UpdatedAt    string         `json:"updated_at"`
}

type QueueTicketStatus struct {
	Ticket           QueueTicket   `json:"ticket"`
	Location         QueueLocation `json:"location"`
	Service          QueueService  `json:"service"`
	PositionAhead    int           `json:"position_ahead"`
	EstimatedWaitSec int           `json:"estimated_wait_sec"`
	UpdatedAt        string        `json:"updated_at"`
}

type QueueServiceAnalytics struct {
	ServiceID     string `json:"service_id"`
	Code          string `json:"code"`
	Name          string `json:"name"`
	Color         string `json:"color"`
	TotalIssued   int    `json:"total_issued"`
	WaitingCount  int    `json:"waiting_count"`
	ServedCount   int    `json:"served_count"`
	NoShowCount   int    `json:"no_show_count"`
	CancelledCount int   `json:"cancelled_count"`
	AvgWaitSec    int    `json:"avg_wait_sec"`
	AvgServiceSec int    `json:"avg_service_sec"`
}

type QueueCounterAnalytics struct {
	CounterID     string `json:"counter_id"`
	Code          string `json:"code"`
	Name          string `json:"name"`
	ServedCount   int    `json:"served_count"`
	NoShowCount   int    `json:"no_show_count"`
	AvgServiceSec int    `json:"avg_service_sec"`
}

type QueueHourAnalytics struct {
	Hour   string `json:"hour"`
	Issued int    `json:"issued"`
	Served int    `json:"served"`
}

type QueueAnalytics struct {
	LocationID     string                  `json:"location_id"`
	DateFrom       string                  `json:"date_from"`
	DateTo         string                  `json:"date_to"`
	TotalIssued    int                     `json:"total_issued"`
	WaitingNow     int                     `json:"waiting_now"`
	ServedCount    int                     `json:"served_count"`
	NoShowCount    int                     `json:"no_show_count"`
	CancelledCount int                     `json:"cancelled_count"`
	AvgWaitSec     int                     `json:"avg_wait_sec"`
	AvgServiceSec  int                     `json:"avg_service_sec"`
	ByService      []QueueServiceAnalytics `json:"by_service"`
	ByCounter      []QueueCounterAnalytics `json:"by_counter"`
	ByHour         []QueueHourAnalytics    `json:"by_hour"`
	Tickets        []QueueTicket           `json:"tickets"`
}

type IssueQueueTicketInput struct {
	LocationID   string
	ServiceID    string
	CustomerName string
	CustomerNote string
	Locale       string
	Priority     int
	Manual       bool
}

func NormalizeQueueSlug(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	var b strings.Builder
	lastDash := false
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			lastDash = false
		} else if !lastDash && b.Len() > 0 {
			b.WriteByte('-')
			lastDash = true
		}
	}
	return strings.Trim(b.String(), "-")
}

func NormalizeServiceCode(raw string) string {
	var b strings.Builder
	for _, r := range strings.ToUpper(strings.TrimSpace(raw)) {
		if (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
		if b.Len() >= 3 {
			break
		}
	}
	if b.Len() == 0 {
		return "A"
	}
	return b.String()
}

func ServiceDateForLocation(tz string, now time.Time) string {
	loc, err := time.LoadLocation(strings.TrimSpace(tz))
	if err != nil || loc == nil {
		loc = time.UTC
	}
	return now.In(loc).Format("2006-01-02")
}

func boolToInt(v bool) int {
	if v {
		return 1
	}
	return 0
}

func randomQueueToken() (string, error) {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

func normalizeQueueLocationStatus(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "paused":
		return "paused"
	case "closed":
		return "closed"
	default:
		return "open"
	}
}

func normalizeQueueCounterStatus(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "paused":
		return "paused"
	case "closed":
		return "closed"
	default:
		return "open"
	}
}

func parseRFC3339Safe(raw string) (time.Time, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return time.Time{}, false
	}
	if ts, err := time.Parse(time.RFC3339Nano, trimmed); err == nil {
		return ts, true
	}
	if ts, err := time.Parse(time.RFC3339, trimmed); err == nil {
		return ts, true
	}
	return time.Time{}, false
}

const queueLocationCols = `id, workspace_id, slug, name, description, timezone, default_locale, status, max_waiting, avg_service_sec, require_qr_token, qr_rotation_sec, enable_sound, enable_tts, voice_locale, accent_color, welcome_message, board_footer, auto_reset_daily, public_base_url, qr_security_mode, static_access_token, created_at, updated_at`

func scanQueueLocation(sc interface{ Scan(...any) error }) (*QueueLocation, error) {
	var loc QueueLocation
	var reqQR, sound, tts, autoReset flexBool
	err := sc.Scan(
		&loc.ID, &loc.WorkspaceID, &loc.Slug, &loc.Name, &loc.Description,
		&loc.Timezone, &loc.DefaultLocale, &loc.Status, &loc.MaxWaiting, &loc.AvgServiceSec,
		&reqQR, &loc.QRRotationSec, &sound, &tts, &loc.VoiceLocale,
		&loc.AccentColor, &loc.WelcomeMessage, &loc.BoardFooter, &autoReset, &loc.PublicBaseURL,
		&loc.QRSecurityMode, &loc.StaticAccessToken,
		&loc.CreatedAt, &loc.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	loc.RequireQRToken = reqQR.val
	loc.EnableSound = sound.val
	loc.EnableTTS = tts.val
	loc.AutoResetDaily = autoReset.val
	loc.QRSecurityMode = NormalizeQRSecurityMode(loc.QRSecurityMode, QRModeOneTimeDisplay)
	return &loc, nil
}

func scanQueueService(sc interface{ Scan(...any) error }) (*QueueService, error) {
	var svc QueueService
	var active flexBool
	err := sc.Scan(
		&svc.ID, &svc.LocationID, &svc.WorkspaceID, &svc.Code, &svc.Name, &svc.Description,
		&svc.Color, &svc.PriorityWeight, &svc.EstimatedServiceSec, &active, &svc.SortOrder,
		&svc.NextSeq, &svc.LastResetDate, &svc.CreatedAt, &svc.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	svc.Active = active.val
	return &svc, nil
}

func scanQueueCounter(sc interface{ Scan(...any) error }) (*QueueCounter, error) {
	var c QueueCounter
	var svcJSON string
	err := sc.Scan(
		&c.ID, &c.LocationID, &c.WorkspaceID, &c.Code, &c.Name, &svcJSON,
		&c.Status, &c.OperatorUserID, &c.CurrentTicketID, &c.CreatedAt, &c.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(svcJSON) != "" {
		_ = json.Unmarshal([]byte(svcJSON), &c.ServiceIDs)
	}
	if c.ServiceIDs == nil {
		c.ServiceIDs = []string{}
	}
	return &c, nil
}

const queueTicketSelect = `
	SELECT t.id, t.location_id, t.service_id, t.workspace_id, t.service_date, t.seq_number,
	       t.ticket_code, t.public_token, t.status, t.priority, t.customer_name, t.customer_note,
	       t.locale, t.counter_id, t.counter_name, t.called_by_user_id, t.recall_count,
	       COALESCE(s.code, ''), COALESCE(s.name, ''), COALESCE(s.color, ''),
	       t.created_at, t.called_at, t.serving_at, t.completed_at, t.updated_at
	FROM queue_tickets t
	LEFT JOIN queue_services s ON s.id = t.service_id`

func scanQueueTicket(sc interface{ Scan(...any) error }) (*QueueTicket, error) {
	var t QueueTicket
	err := sc.Scan(
		&t.ID, &t.LocationID, &t.ServiceID, &t.WorkspaceID, &t.ServiceDate, &t.SeqNumber,
		&t.TicketCode, &t.PublicToken, &t.Status, &t.Priority, &t.CustomerName, &t.CustomerNote,
		&t.Locale, &t.CounterID, &t.CounterName, &t.CalledByUserID, &t.RecallCount,
		&t.ServiceCode, &t.ServiceName, &t.ServiceColor,
		&t.CreatedAt, &t.CalledAt, &t.ServingAt, &t.CompletedAt, &t.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	return &t, nil
}

func (r *Repository) ListQueueLocations(ctx context.Context, workspaceID string) ([]QueueLocation, error) {
	rows, err := r.db.Query(ctx, `SELECT `+queueLocationCols+` FROM queue_locations WHERE workspace_id = ? ORDER BY created_at ASC`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]QueueLocation, 0)
	for rows.Next() {
		loc, err := scanQueueLocation(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *loc)
	}
	return out, rows.Err()
}

func (r *Repository) GetQueueLocation(ctx context.Context, workspaceID, id string) (*QueueLocation, error) {
	row := r.db.QueryRow(ctx, `SELECT `+queueLocationCols+` FROM queue_locations WHERE workspace_id = ? AND id = ?`, workspaceID, id)
	loc, err := scanQueueLocation(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return loc, err
}

func (r *Repository) GetQueueLocationBySlug(ctx context.Context, slug string) (*QueueLocation, error) {
	clean := NormalizeQueueSlug(slug)
	if clean == "" {
		return nil, ErrNotFound
	}
	row := r.db.QueryRow(ctx, `SELECT `+queueLocationCols+` FROM queue_locations WHERE slug = ?`, clean)
	loc, err := scanQueueLocation(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return loc, err
}

func applyLocationDefaults(loc *QueueLocation) {
	loc.Name = strings.TrimSpace(loc.Name)
	if loc.Name == "" {
		loc.Name = "Main Desk"
	}
	loc.Slug = NormalizeQueueSlug(loc.Slug)
	if loc.Slug == "" {
		loc.Slug = NormalizeQueueSlug(loc.Name)
	}
	if loc.Slug == "" {
		loc.Slug = "queue-" + uuid.NewString()[:6]
	}
	loc.Timezone = strings.TrimSpace(loc.Timezone)
	if _, err := time.LoadLocation(loc.Timezone); err != nil || loc.Timezone == "" {
		loc.Timezone = "Europe/Rome"
	}
	if strings.TrimSpace(loc.DefaultLocale) == "" {
		loc.DefaultLocale = "it"
	}
	loc.Status = normalizeQueueLocationStatus(loc.Status)
	if loc.MaxWaiting < 0 {
		loc.MaxWaiting = 0
	}
	if loc.AvgServiceSec <= 0 {
		loc.AvgServiceSec = 240
	}
	if loc.QRRotationSec <= 0 {
		loc.QRRotationSec = 120
	}
	if loc.QRRotationSec < 30 {
		loc.QRRotationSec = 30
	}
	if strings.TrimSpace(loc.VoiceLocale) == "" {
		loc.VoiceLocale = loc.DefaultLocale
	}
	if strings.TrimSpace(loc.AccentColor) == "" {
		loc.AccentColor = "#2563eb"
	}
	loc.PublicBaseURL = strings.TrimRight(strings.TrimSpace(loc.PublicBaseURL), "/")
	loc.QRSecurityMode = NormalizeQRSecurityMode(loc.QRSecurityMode, QRModeOneTimeDisplay)
}

func (r *Repository) CreateQueueLocation(ctx context.Context, loc *QueueLocation, seedDefaults bool) error {
	if loc.ID == "" {
		loc.ID = "qloc-" + uuid.NewString()[:8]
	}
	applyLocationDefaults(loc)
	if strings.TrimSpace(loc.StaticAccessToken) == "" {
		loc.StaticAccessToken, _ = randomSecurityHexToken("qst_", 12)
	}
	var exists int
	if err := r.db.QueryRow(ctx, `SELECT COUNT(*) FROM queue_locations WHERE slug = ?`, loc.Slug).Scan(&exists); err == nil && exists > 0 {
		return fmt.Errorf("%w: slug %q already exists", ErrQueueConflict, loc.Slug)
	}
	now := nowRFC3339()
	loc.CreatedAt = now
	loc.UpdatedAt = now
	_, err := r.db.Exec(ctx, `
		INSERT INTO queue_locations (`+queueLocationCols+`)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		loc.ID, loc.WorkspaceID, loc.Slug, loc.Name, loc.Description,
		loc.Timezone, loc.DefaultLocale, loc.Status, loc.MaxWaiting, loc.AvgServiceSec,
		boolToInt(loc.RequireQRToken), loc.QRRotationSec, boolToInt(loc.EnableSound), boolToInt(loc.EnableTTS),
		loc.VoiceLocale, loc.AccentColor, loc.WelcomeMessage, loc.BoardFooter,
		boolToInt(loc.AutoResetDaily), loc.PublicBaseURL, loc.QRSecurityMode, loc.StaticAccessToken,
		loc.CreatedAt, loc.UpdatedAt,
	)
	if err != nil {
		return err
	}
	if seedDefaults {
		svc := &QueueService{
			LocationID:          loc.ID,
			WorkspaceID:         loc.WorkspaceID,
			Code:                "A",
			Name:                "General",
			Color:               loc.AccentColor,
			EstimatedServiceSec: loc.AvgServiceSec,
			Active:              true,
			SortOrder:           1,
		}
		if err := r.CreateQueueService(ctx, svc); err != nil {
			return err
		}
		cnt := &QueueCounter{
			LocationID:  loc.ID,
			WorkspaceID: loc.WorkspaceID,
			Code:        "1",
			Name:        "Sportello 1",
			ServiceIDs:  []string{},
			Status:      "open",
		}
		if err := r.CreateQueueCounter(ctx, cnt); err != nil {
			return err
		}
	}
	return nil
}

func (r *Repository) UpdateQueueLocation(ctx context.Context, loc *QueueLocation) error {
	applyLocationDefaults(loc)
	var exists int
	if err := r.db.QueryRow(ctx, `SELECT COUNT(*) FROM queue_locations WHERE slug = ? AND id <> ?`, loc.Slug, loc.ID).Scan(&exists); err == nil && exists > 0 {
		return fmt.Errorf("%w: slug %q already exists", ErrQueueConflict, loc.Slug)
	}
	loc.UpdatedAt = nowRFC3339()
	res, err := r.db.Exec(ctx, `
		UPDATE queue_locations
		SET slug = ?, name = ?, description = ?, timezone = ?, default_locale = ?, status = ?,
		    max_waiting = ?, avg_service_sec = ?, require_qr_token = ?, qr_rotation_sec = ?,
		    enable_sound = ?, enable_tts = ?, voice_locale = ?, accent_color = ?,
		    welcome_message = ?, board_footer = ?, auto_reset_daily = ?, public_base_url = ?,
		    qr_security_mode = ?, static_access_token = COALESCE(NULLIF(?, ''), static_access_token),
		    updated_at = ?
		WHERE workspace_id = ? AND id = ?`,
		loc.Slug, loc.Name, loc.Description, loc.Timezone, loc.DefaultLocale, loc.Status,
		loc.MaxWaiting, loc.AvgServiceSec, boolToInt(loc.RequireQRToken), loc.QRRotationSec,
		boolToInt(loc.EnableSound), boolToInt(loc.EnableTTS), loc.VoiceLocale, loc.AccentColor,
		loc.WelcomeMessage, loc.BoardFooter, boolToInt(loc.AutoResetDaily), loc.PublicBaseURL,
		loc.QRSecurityMode, loc.StaticAccessToken, loc.UpdatedAt,
		loc.WorkspaceID, loc.ID,
	)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *Repository) DeleteQueueLocation(ctx context.Context, workspaceID, id string) error {
	res, err := r.db.Exec(ctx, `DELETE FROM queue_locations WHERE workspace_id = ? AND id = ?`, workspaceID, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *Repository) ListQueueServices(ctx context.Context, locationID string) ([]QueueService, error) {
	rows, err := r.db.Query(ctx, `
		SELECT id, location_id, workspace_id, code, name, description, color, priority_weight,
		       estimated_service_sec, active, sort_order, next_seq, last_reset_date, created_at, updated_at
		FROM queue_services WHERE location_id = ? ORDER BY sort_order ASC, code ASC, created_at ASC`, locationID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]QueueService, 0)
	for rows.Next() {
		svc, err := scanQueueService(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *svc)
	}
	return out, rows.Err()
}

func (r *Repository) GetQueueService(ctx context.Context, workspaceID, id string) (*QueueService, error) {
	row := r.db.QueryRow(ctx, `
		SELECT id, location_id, workspace_id, code, name, description, color, priority_weight,
		       estimated_service_sec, active, sort_order, next_seq, last_reset_date, created_at, updated_at
		FROM queue_services WHERE workspace_id = ? AND id = ?`, workspaceID, id)
	svc, err := scanQueueService(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return svc, err
}

func (r *Repository) CreateQueueService(ctx context.Context, svc *QueueService) error {
	if svc.ID == "" {
		svc.ID = "qsvc-" + uuid.NewString()[:8]
	}
	svc.Code = NormalizeServiceCode(svc.Code)
	svc.Name = strings.TrimSpace(svc.Name)
	if svc.Name == "" {
		svc.Name = "Service " + svc.Code
	}
	if strings.TrimSpace(svc.Color) == "" {
		svc.Color = "#2563eb"
	}
	if svc.EstimatedServiceSec <= 0 {
		svc.EstimatedServiceSec = 240
	}
	now := nowRFC3339()
	svc.CreatedAt = now
	svc.UpdatedAt = now
	_, err := r.db.Exec(ctx, `
		INSERT INTO queue_services (
			id, location_id, workspace_id, code, name, description, color, priority_weight,
			estimated_service_sec, active, sort_order, next_seq, last_reset_date, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		svc.ID, svc.LocationID, svc.WorkspaceID, svc.Code, svc.Name, svc.Description, svc.Color,
		svc.PriorityWeight, svc.EstimatedServiceSec, boolToInt(svc.Active), svc.SortOrder,
		svc.NextSeq, svc.LastResetDate, svc.CreatedAt, svc.UpdatedAt,
	)
	return err
}

func (r *Repository) UpdateQueueService(ctx context.Context, svc *QueueService) error {
	svc.Code = NormalizeServiceCode(svc.Code)
	svc.Name = strings.TrimSpace(svc.Name)
	if svc.Name == "" {
		svc.Name = "Service " + svc.Code
	}
	if strings.TrimSpace(svc.Color) == "" {
		svc.Color = "#2563eb"
	}
	if svc.EstimatedServiceSec <= 0 {
		svc.EstimatedServiceSec = 240
	}
	svc.UpdatedAt = nowRFC3339()
	res, err := r.db.Exec(ctx, `
		UPDATE queue_services
		SET code = ?, name = ?, description = ?, color = ?, priority_weight = ?,
		    estimated_service_sec = ?, active = ?, sort_order = ?, updated_at = ?
		WHERE workspace_id = ? AND id = ?`,
		svc.Code, svc.Name, svc.Description, svc.Color, svc.PriorityWeight,
		svc.EstimatedServiceSec, boolToInt(svc.Active), svc.SortOrder, svc.UpdatedAt,
		svc.WorkspaceID, svc.ID,
	)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *Repository) DeleteQueueService(ctx context.Context, workspaceID, id string) error {
	res, err := r.db.Exec(ctx, `DELETE FROM queue_services WHERE workspace_id = ? AND id = ?`, workspaceID, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *Repository) ListQueueCounters(ctx context.Context, locationID string) ([]QueueCounter, error) {
	rows, err := r.db.Query(ctx, `
		SELECT id, location_id, workspace_id, code, name, service_ids_json, status,
		       operator_user_id, current_ticket_id, created_at, updated_at
		FROM queue_counters WHERE location_id = ? ORDER BY code ASC, created_at ASC`, locationID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]QueueCounter, 0)
	for rows.Next() {
		c, err := scanQueueCounter(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *c)
	}
	return out, rows.Err()
}

func (r *Repository) GetQueueCounter(ctx context.Context, workspaceID, id string) (*QueueCounter, error) {
	row := r.db.QueryRow(ctx, `
		SELECT id, location_id, workspace_id, code, name, service_ids_json, status,
		       operator_user_id, current_ticket_id, created_at, updated_at
		FROM queue_counters WHERE workspace_id = ? AND id = ?`, workspaceID, id)
	c, err := scanQueueCounter(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return c, err
}

func (r *Repository) CreateQueueCounter(ctx context.Context, c *QueueCounter) error {
	if c.ID == "" {
		c.ID = "qcnt-" + uuid.NewString()[:8]
	}
	c.Code = strings.TrimSpace(c.Code)
	if c.Code == "" {
		c.Code = "1"
	}
	c.Name = strings.TrimSpace(c.Name)
	if c.Name == "" {
		c.Name = "Counter " + c.Code
	}
	c.Status = normalizeQueueCounterStatus(c.Status)
	if c.ServiceIDs == nil {
		c.ServiceIDs = []string{}
	}
	svcRaw, _ := json.Marshal(c.ServiceIDs)
	now := nowRFC3339()
	c.CreatedAt = now
	c.UpdatedAt = now
	_, err := r.db.Exec(ctx, `
		INSERT INTO queue_counters (
			id, location_id, workspace_id, code, name, service_ids_json, status,
			operator_user_id, current_ticket_id, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		c.ID, c.LocationID, c.WorkspaceID, c.Code, c.Name, string(svcRaw), c.Status,
		c.OperatorUserID, c.CurrentTicketID, c.CreatedAt, c.UpdatedAt,
	)
	return err
}

func (r *Repository) UpdateQueueCounter(ctx context.Context, c *QueueCounter) error {
	c.Code = strings.TrimSpace(c.Code)
	if c.Code == "" {
		c.Code = "1"
	}
	c.Name = strings.TrimSpace(c.Name)
	if c.Name == "" {
		c.Name = "Counter " + c.Code
	}
	c.Status = normalizeQueueCounterStatus(c.Status)
	if c.ServiceIDs == nil {
		c.ServiceIDs = []string{}
	}
	svcRaw, _ := json.Marshal(c.ServiceIDs)
	c.UpdatedAt = nowRFC3339()
	res, err := r.db.Exec(ctx, `
		UPDATE queue_counters
		SET code = ?, name = ?, service_ids_json = ?, status = ?, operator_user_id = ?, updated_at = ?
		WHERE workspace_id = ? AND id = ?`,
		c.Code, c.Name, string(svcRaw), c.Status, c.OperatorUserID, c.UpdatedAt, c.WorkspaceID, c.ID,
	)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *Repository) DeleteQueueCounter(ctx context.Context, workspaceID, id string) error {
	res, err := r.db.Exec(ctx, `DELETE FROM queue_counters WHERE workspace_id = ? AND id = ?`, workspaceID, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *Repository) GetQueueTicket(ctx context.Context, workspaceID, id string) (*QueueTicket, error) {
	row := r.db.QueryRow(ctx, queueTicketSelect+` WHERE t.workspace_id = ? AND t.id = ?`, workspaceID, id)
	t, err := scanQueueTicket(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return t, err
}

func (r *Repository) IssueQueueTicket(ctx context.Context, in IssueQueueTicketInput) (*QueueTicketStatus, error) {
	now := time.Now().UTC()
	tx, err := r.db.SQL.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	status, err := r.issueQueueTicketInTx(ctx, tx, now, in)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return status, nil
}

func (r *Repository) issueQueueTicketInTx(ctx context.Context, tx *sql.Tx, now time.Time, in IssueQueueTicketInput) (*QueueTicketStatus, error) {
	nowStr := now.UTC().Format(time.RFC3339Nano)

	locRow := tx.QueryRowContext(ctx, r.db.Rebind(`SELECT `+queueLocationCols+` FROM queue_locations WHERE id = ?`), in.LocationID)
	loc, err := scanQueueLocation(locRow)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if !in.Manual && loc.Status != "open" {
		return nil, ErrQueueClosed
	}

	svcRow := tx.QueryRowContext(ctx, r.db.Rebind(`
		SELECT id, location_id, workspace_id, code, name, description, color, priority_weight,
		       estimated_service_sec, active, sort_order, next_seq, last_reset_date, created_at, updated_at
		FROM queue_services WHERE id = ? AND location_id = ?`), in.ServiceID, loc.ID)
	svc, err := scanQueueService(svcRow)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if !svc.Active {
		return nil, ErrQueueServiceInactive
	}

	serviceDate := ServiceDateForLocation(loc.Timezone, now)
	if loc.MaxWaiting > 0 && !in.Manual {
		var waitingTotal int
		if err := tx.QueryRowContext(ctx, r.db.Rebind(`
			SELECT COUNT(*) FROM queue_tickets
			WHERE location_id = ? AND service_date = ? AND status = 'waiting'`),
			loc.ID, serviceDate).Scan(&waitingTotal); err != nil {
			return nil, err
		}
		if waitingTotal >= loc.MaxWaiting {
			return nil, ErrQueueFull
		}
	}

	nextSeq := svc.NextSeq + 1
	if loc.AutoResetDaily && svc.LastResetDate != serviceDate {
		nextSeq = 1
	}

	if _, err := tx.ExecContext(ctx, r.db.Rebind(`
		UPDATE queue_services SET next_seq = ?, last_reset_date = ?, updated_at = ? WHERE id = ?`),
		nextSeq, serviceDate, nowStr, svc.ID); err != nil {
		return nil, err
	}

	tok, err := randomQueueToken()
	if err != nil {
		return nil, err
	}
	priority := svc.PriorityWeight
	if in.Manual && in.Priority != 0 {
		priority = in.Priority
	}
	locale := strings.TrimSpace(in.Locale)
	if locale == "" {
		locale = loc.DefaultLocale
	}

	t := &QueueTicket{
		ID:           "qtkt-" + uuid.NewString()[:8],
		LocationID:   loc.ID,
		ServiceID:    svc.ID,
		WorkspaceID:  loc.WorkspaceID,
		ServiceDate:  serviceDate,
		SeqNumber:    nextSeq,
		TicketCode:   fmt.Sprintf("%s%03d", svc.Code, nextSeq),
		PublicToken:  tok,
		Status:       "waiting",
		Priority:     priority,
		CustomerName: strings.TrimSpace(in.CustomerName),
		CustomerNote: strings.TrimSpace(in.CustomerNote),
		Locale:       locale,
		ServiceCode:  svc.Code,
		ServiceName:  svc.Name,
		ServiceColor: svc.Color,
		CreatedAt:    nowStr,
		UpdatedAt:    nowStr,
	}

	if _, err := tx.ExecContext(ctx, r.db.Rebind(`
		INSERT INTO queue_tickets (
			id, location_id, service_id, workspace_id, service_date, seq_number, ticket_code,
			public_token, status, priority, customer_name, customer_note, locale,
			counter_id, counter_name, called_by_user_id, recall_count,
			created_at, called_at, serving_at, completed_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, '', '', '', 0, ?, '', '', '', ?)`),
		t.ID, t.LocationID, t.ServiceID, t.WorkspaceID, t.ServiceDate, t.SeqNumber, t.TicketCode,
		t.PublicToken, t.Status, t.Priority, t.CustomerName, t.CustomerNote, t.Locale,
		t.CreatedAt, t.UpdatedAt); err != nil {
		return nil, err
	}

	var ahead int
	if err := tx.QueryRowContext(ctx, r.db.Rebind(`
		SELECT COUNT(*) FROM queue_tickets
		WHERE location_id = ? AND service_date = ? AND status = 'waiting' AND id <> ?
		  AND (priority > ? OR (priority = ? AND seq_number < ? AND service_id = ?) OR (priority = ? AND created_at < ?))`),
		loc.ID, serviceDate, t.ID, t.Priority, t.Priority, t.SeqNumber, t.ServiceID, t.Priority, t.CreatedAt).Scan(&ahead); err != nil {
		return nil, err
	}

	var openCounters int
	_ = tx.QueryRowContext(ctx, r.db.Rebind(`
		SELECT COUNT(*) FROM queue_counters WHERE location_id = ? AND status = 'open'`), loc.ID).Scan(&openCounters)
	if openCounters < 1 {
		openCounters = 1
	}

	perTicketSec := svc.EstimatedServiceSec
	if perTicketSec <= 0 {
		perTicketSec = loc.AvgServiceSec
	}
	estWait := ((ahead + 1) * perTicketSec) / openCounters
	return &QueueTicketStatus{
		Ticket:           *t,
		Location:         *loc,
		Service:          *svc,
		PositionAhead:    ahead,
		EstimatedWaitSec: estWait,
		UpdatedAt:        nowStr,
	}, nil
}

func (r *Repository) completeCounterPreviousTx(ctx context.Context, tx *sql.Tx, counterID, nowStr string) error {
	var prevID string
	err := tx.QueryRowContext(ctx, r.db.Rebind(`SELECT current_ticket_id FROM queue_counters WHERE id = ?`), counterID).Scan(&prevID)
	if err != nil || strings.TrimSpace(prevID) == "" {
		return err
	}
	_, err = tx.ExecContext(ctx, r.db.Rebind(`
		UPDATE queue_tickets
		SET status = 'completed', completed_at = CASE WHEN completed_at = '' THEN ? ELSE completed_at END, updated_at = ?
		WHERE id = ? AND status IN ('called', 'serving')`),
		nowStr, nowStr, prevID)
	return err
}

func (r *Repository) CallNextQueueTicket(ctx context.Context, workspaceID, counterID, serviceIDFilter, callerUserID string) (*QueueTicket, error) {
	nowStr := nowRFC3339()
	tx, err := r.db.SQL.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	cntRow := tx.QueryRowContext(ctx, r.db.Rebind(`
		SELECT id, location_id, workspace_id, code, name, service_ids_json, status,
		       operator_user_id, current_ticket_id, created_at, updated_at
		FROM queue_counters WHERE workspace_id = ? AND id = ?`), workspaceID, counterID)
	cnt, err := scanQueueCounter(cntRow)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}

	locRow := tx.QueryRowContext(ctx, r.db.Rebind(`SELECT `+queueLocationCols+` FROM queue_locations WHERE id = ?`), cnt.LocationID)
	loc, err := scanQueueLocation(locRow)
	if err != nil {
		return nil, err
	}
	serviceDate := ServiceDateForLocation(loc.Timezone, time.Now().UTC())

	allowedServices := cnt.ServiceIDs
	if cleanFilter := strings.TrimSpace(serviceIDFilter); cleanFilter != "" {
		allowedServices = []string{cleanFilter}
	}

	rows, err := tx.QueryContext(ctx, r.db.Rebind(queueTicketSelect+`
		WHERE t.location_id = ? AND t.service_date = ? AND t.status = 'waiting'
		ORDER BY t.priority DESC, t.created_at ASC, t.seq_number ASC`),
		cnt.LocationID, serviceDate)
	if err != nil {
		return nil, err
	}
	var chosen *QueueTicket
	for rows.Next() {
		cand, scanErr := scanQueueTicket(rows)
		if scanErr != nil {
			_ = rows.Close()
			return nil, scanErr
		}
		if len(allowedServices) == 0 || slices.Contains(allowedServices, cand.ServiceID) {
			chosen = cand
			break
		}
	}
	if closeErr := rows.Close(); closeErr != nil {
		return nil, closeErr
	}
	if chosen == nil {
		return nil, ErrQueueNoWaiting
	}

	if err := r.completeCounterPreviousTx(ctx, tx, cnt.ID, nowStr); err != nil {
		return nil, err
	}

	if _, err := tx.ExecContext(ctx, r.db.Rebind(`
		UPDATE queue_tickets
		SET status = 'called', counter_id = ?, counter_name = ?, called_by_user_id = ?, called_at = ?, updated_at = ?
		WHERE id = ?`),
		cnt.ID, cnt.Name, callerUserID, nowStr, nowStr, chosen.ID); err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, r.db.Rebind(`
		UPDATE queue_counters SET current_ticket_id = ?, updated_at = ? WHERE id = ?`),
		chosen.ID, nowStr, cnt.ID); err != nil {
		return nil, err
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return r.GetQueueTicket(ctx, workspaceID, chosen.ID)
}

func (r *Repository) CallSpecificQueueTicket(ctx context.Context, workspaceID, ticketID, counterID, callerUserID string) (*QueueTicket, error) {
	nowStr := nowRFC3339()
	tx, err := r.db.SQL.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	tktRow := tx.QueryRowContext(ctx, r.db.Rebind(queueTicketSelect+` WHERE t.workspace_id = ? AND t.id = ?`), workspaceID, ticketID)
	tkt, err := scanQueueTicket(tktRow)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}

	cntRow := tx.QueryRowContext(ctx, r.db.Rebind(`
		SELECT id, location_id, workspace_id, code, name, service_ids_json, status,
		       operator_user_id, current_ticket_id, created_at, updated_at
		FROM queue_counters WHERE workspace_id = ? AND id = ? AND location_id = ?`),
		workspaceID, counterID, tkt.LocationID)
	cnt, err := scanQueueCounter(cntRow)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}

	if err := r.completeCounterPreviousTx(ctx, tx, cnt.ID, nowStr); err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, r.db.Rebind(`
		UPDATE queue_tickets
		SET status = 'called', counter_id = ?, counter_name = ?, called_by_user_id = ?, called_at = ?, updated_at = ?
		WHERE id = ?`),
		cnt.ID, cnt.Name, callerUserID, nowStr, nowStr, tkt.ID); err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, r.db.Rebind(`
		UPDATE queue_counters SET current_ticket_id = ?, updated_at = ? WHERE id = ?`),
		tkt.ID, nowStr, cnt.ID); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return r.GetQueueTicket(ctx, workspaceID, tkt.ID)
}

func (r *Repository) RecallQueueTicket(ctx context.Context, workspaceID, ticketID string) (*QueueTicket, error) {
	nowStr := nowRFC3339()
	res, err := r.db.Exec(ctx, `
		UPDATE queue_tickets
		SET status = 'called', recall_count = recall_count + 1, called_at = ?, updated_at = ?
		WHERE workspace_id = ? AND id = ? AND status IN ('called', 'serving')`,
		nowStr, nowStr, workspaceID, ticketID)
	if err != nil {
		return nil, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil, ErrNotFound
	}
	return r.GetQueueTicket(ctx, workspaceID, ticketID)
}

func (r *Repository) StartServingQueueTicket(ctx context.Context, workspaceID, ticketID string) (*QueueTicket, error) {
	nowStr := nowRFC3339()
	res, err := r.db.Exec(ctx, `
		UPDATE queue_tickets
		SET status = 'serving', serving_at = CASE WHEN serving_at = '' THEN ? ELSE serving_at END, updated_at = ?
		WHERE workspace_id = ? AND id = ? AND status IN ('called', 'serving')`,
		nowStr, nowStr, workspaceID, ticketID)
	if err != nil {
		return nil, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil, ErrNotFound
	}
	return r.GetQueueTicket(ctx, workspaceID, ticketID)
}

func (r *Repository) FinishQueueTicket(ctx context.Context, workspaceID, ticketID, finalStatus string) (*QueueTicket, error) {
	switch finalStatus {
	case "completed", "no_show", "cancelled":
	default:
		return nil, fmt.Errorf("invalid terminal status: %s", finalStatus)
	}
	nowStr := nowRFC3339()
	tx, err := r.db.SQL.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	res, err := tx.ExecContext(ctx, r.db.Rebind(`
		UPDATE queue_tickets
		SET status = ?, completed_at = ?, updated_at = ?
		WHERE workspace_id = ? AND id = ?`),
		finalStatus, nowStr, nowStr, workspaceID, ticketID)
	if err != nil {
		return nil, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil, ErrNotFound
	}
	if _, err := tx.ExecContext(ctx, r.db.Rebind(`
		UPDATE queue_counters SET current_ticket_id = '', updated_at = ?
		WHERE workspace_id = ? AND current_ticket_id = ?`),
		nowStr, workspaceID, ticketID); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return r.GetQueueTicket(ctx, workspaceID, ticketID)
}

func (r *Repository) CancelQueueTicketByToken(ctx context.Context, publicToken string) (*QueueTicket, error) {
	nowStr := nowRFC3339()
	tx, err := r.db.SQL.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	row := tx.QueryRowContext(ctx, r.db.Rebind(queueTicketSelect+` WHERE t.public_token = ?`), strings.TrimSpace(publicToken))
	tkt, err := scanQueueTicket(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if tkt.Status == "waiting" || tkt.Status == "called" {
		if _, err := tx.ExecContext(ctx, r.db.Rebind(`
			UPDATE queue_tickets SET status = 'cancelled', completed_at = ?, updated_at = ? WHERE id = ?`),
			nowStr, nowStr, tkt.ID); err != nil {
			return nil, err
		}
		if _, err := tx.ExecContext(ctx, r.db.Rebind(`
			UPDATE queue_counters SET current_ticket_id = '', updated_at = ? WHERE current_ticket_id = ?`),
			nowStr, tkt.ID); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return r.GetQueueTicket(ctx, tkt.WorkspaceID, tkt.ID)
}

func (r *Repository) TransferQueueTicket(ctx context.Context, workspaceID, ticketID, targetServiceID string, priorityBoost int) (*QueueTicket, error) {
	nowStr := nowRFC3339()
	tx, err := r.db.SQL.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	tktRow := tx.QueryRowContext(ctx, r.db.Rebind(queueTicketSelect+` WHERE t.workspace_id = ? AND t.id = ?`), workspaceID, ticketID)
	tkt, err := scanQueueTicket(tktRow)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	svcRow := tx.QueryRowContext(ctx, r.db.Rebind(`
		SELECT id, location_id, workspace_id, code, name, description, color, priority_weight,
		       estimated_service_sec, active, sort_order, next_seq, last_reset_date, created_at, updated_at
		FROM queue_services WHERE workspace_id = ? AND id = ? AND location_id = ?`),
		workspaceID, targetServiceID, tkt.LocationID)
	svc, err := scanQueueService(svcRow)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, r.db.Rebind(`
		UPDATE queue_tickets
		SET service_id = ?, status = 'waiting', counter_id = '', counter_name = '', priority = ?, updated_at = ?
		WHERE id = ?`),
		svc.ID, svc.PriorityWeight+priorityBoost, nowStr, tkt.ID); err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, r.db.Rebind(`
		UPDATE queue_counters SET current_ticket_id = '', updated_at = ? WHERE current_ticket_id = ?`),
		nowStr, tkt.ID); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return r.GetQueueTicket(ctx, workspaceID, tkt.ID)
}

func (r *Repository) ResetQueueLocation(ctx context.Context, workspaceID, locationID string) error {
	now := time.Now().UTC()
	nowStr := now.Format(time.RFC3339Nano)
	loc, err := r.GetQueueLocation(ctx, workspaceID, locationID)
	if err != nil {
		return err
	}
	today := ServiceDateForLocation(loc.Timezone, now)

	tx, err := r.db.SQL.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx, r.db.Rebind(`
		UPDATE queue_tickets SET status = 'cancelled', completed_at = ?, updated_at = ?
		WHERE workspace_id = ? AND location_id = ? AND status IN ('waiting', 'called', 'serving')`),
		nowStr, nowStr, workspaceID, locationID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, r.db.Rebind(`
		UPDATE queue_services SET next_seq = 0, last_reset_date = ?, updated_at = ?
		WHERE workspace_id = ? AND location_id = ?`),
		today, nowStr, workspaceID, locationID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, r.db.Rebind(`
		UPDATE queue_counters SET current_ticket_id = '', updated_at = ?
		WHERE workspace_id = ? AND location_id = ?`),
		nowStr, workspaceID, locationID); err != nil {
		return err
	}
	return tx.Commit()
}

func (r *Repository) listLocationTicketsForDate(ctx context.Context, locationID, serviceDate string) ([]QueueTicket, error) {
	rows, err := r.db.Query(ctx, queueTicketSelect+`
		WHERE t.location_id = ? AND t.service_date = ?
		ORDER BY t.created_at ASC, t.seq_number ASC`, locationID, serviceDate)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]QueueTicket, 0)
	for rows.Next() {
		tkt, err := scanQueueTicket(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *tkt)
	}
	return out, rows.Err()
}

func computeStatsAndEnrichServices(loc QueueLocation, services []QueueService, counters []QueueCounter, tickets []QueueTicket) ([]QueueService, []QueueCounter, QueueLocationStats) {
	openCounters := 0
	tktByID := make(map[string]QueueTicket, len(tickets))
	for _, t := range tickets {
		tktByID[t.ID] = t
	}
	for i := range counters {
		if counters[i].Status == "open" {
			openCounters++
		}
		if counters[i].CurrentTicketID != "" {
			if ct, ok := tktByID[counters[i].CurrentTicketID]; ok && (ct.Status == "called" || ct.Status == "serving") {
				copyT := ct
				counters[i].CurrentTicket = &copyT
			}
		}
	}
	if openCounters < 1 {
		openCounters = 1
	}

	waitingBySvc := make(map[string]int)
	durWaitBySvc := make(map[string][]int)
	var waitSecs []int
	var svcSecs []int
	stats := QueueLocationStats{ServiceDate: ServiceDateForLocation(loc.Timezone, time.Now().UTC())}

	for _, t := range tickets {
		stats.TotalIssued++
		switch t.Status {
		case "waiting":
			stats.WaitingCount++
			waitingBySvc[t.ServiceID]++
		case "called", "serving":
			stats.ActiveCount++
		case "completed":
			stats.CompletedCount++
		case "no_show":
			stats.NoShowCount++
		case "cancelled":
			stats.CancelledCount++
		}
		if t0, ok0 := parseRFC3339Safe(t.CreatedAt); ok0 {
			if t1, ok1 := parseRFC3339Safe(t.CalledAt); ok1 && !t1.Before(t0) {
				d := int(t1.Sub(t0).Seconds())
				waitSecs = append(waitSecs, d)
			}
		}
		startRef := t.ServingAt
		if startRef == "" {
			startRef = t.CalledAt
		}
		if t0, ok0 := parseRFC3339Safe(startRef); ok0 {
			if t1, ok1 := parseRFC3339Safe(t.CompletedAt); ok1 && !t1.Before(t0) {
				d := int(t1.Sub(t0).Seconds())
				svcSecs = append(svcSecs, d)
				durWaitBySvc[t.ServiceID] = append(durWaitBySvc[t.ServiceID], d)
			}
		}
	}
	stats.AvgWaitSec = avgInts(waitSecs)
	stats.AvgServiceSec = avgInts(svcSecs)

	for i := range services {
		services[i].WaitingCount = waitingBySvc[services[i].ID]
		perTicket := avgInts(durWaitBySvc[services[i].ID])
		if perTicket <= 0 {
			perTicket = services[i].EstimatedServiceSec
		}
		if perTicket <= 0 {
			perTicket = loc.AvgServiceSec
		}
		services[i].EstimatedWaitSec = ((services[i].WaitingCount + 1) * perTicket) / openCounters
	}
	return services, counters, stats
}

func avgInts(vals []int) int {
	if len(vals) == 0 {
		return 0
	}
	sum := 0
	for _, v := range vals {
		sum += v
	}
	return sum / len(vals)
}

func (r *Repository) GetQueueLocationDetail(ctx context.Context, workspaceID, locationID string) (*QueueLocationDetail, error) {
	loc, err := r.GetQueueLocation(ctx, workspaceID, locationID)
	if err != nil {
		return nil, err
	}
	services, err := r.ListQueueServices(ctx, loc.ID)
	if err != nil {
		return nil, err
	}
	counters, err := r.ListQueueCounters(ctx, loc.ID)
	if err != nil {
		return nil, err
	}
	today := ServiceDateForLocation(loc.Timezone, time.Now().UTC())
	tickets, err := r.listLocationTicketsForDate(ctx, loc.ID, today)
	if err != nil {
		return nil, err
	}

	services, counters, stats := computeStatsAndEnrichServices(*loc, services, counters, tickets)
	stats.ServiceDate = today

	waiting := make([]QueueTicket, 0)
	active := make([]QueueTicket, 0)
	recent := make([]QueueTicket, 0)
	for _, t := range tickets {
		switch t.Status {
		case "waiting":
			waiting = append(waiting, t)
		case "called", "serving":
			active = append(active, t)
		default:
			recent = append(recent, t)
		}
	}
	sort.SliceStable(waiting, func(i, j int) bool {
		if waiting[i].Priority != waiting[j].Priority {
			return waiting[i].Priority > waiting[j].Priority
		}
		if waiting[i].CreatedAt != waiting[j].CreatedAt {
			return waiting[i].CreatedAt < waiting[j].CreatedAt
		}
		return waiting[i].SeqNumber < waiting[j].SeqNumber
	})
	sort.SliceStable(active, func(i, j int) bool {
		return active[i].CalledAt > active[j].CalledAt
	})
	sort.SliceStable(recent, func(i, j int) bool {
		return recent[i].UpdatedAt > recent[j].UpdatedAt
	})
	if len(recent) > 30 {
		recent = recent[:30]
	}

	return &QueueLocationDetail{
		Location:       *loc,
		Services:       services,
		Counters:       counters,
		WaitingTickets: waiting,
		ActiveTickets:  active,
		RecentTickets:  recent,
		Stats:          stats,
	}, nil
}

func (r *Repository) GetQueuePublicStateBySlug(ctx context.Context, slug string) (*QueuePublicState, error) {
	loc, err := r.GetQueueLocationBySlug(ctx, slug)
	if err != nil {
		return nil, err
	}
	return r.buildPublicState(ctx, loc)
}

func (r *Repository) GetQueuePublicStateByID(ctx context.Context, locationID string) (*QueuePublicState, error) {
	row := r.db.QueryRow(ctx, `SELECT `+queueLocationCols+` FROM queue_locations WHERE id = ?`, locationID)
	loc, err := scanQueueLocation(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return r.buildPublicState(ctx, loc)
}

func (r *Repository) buildPublicState(ctx context.Context, loc *QueueLocation) (*QueuePublicState, error) {
	services, err := r.ListQueueServices(ctx, loc.ID)
	if err != nil {
		return nil, err
	}
	counters, err := r.ListQueueCounters(ctx, loc.ID)
	if err != nil {
		return nil, err
	}
	today := ServiceDateForLocation(loc.Timezone, time.Now().UTC())
	tickets, err := r.listLocationTicketsForDate(ctx, loc.ID, today)
	if err != nil {
		return nil, err
	}
	services, counters, stats := computeStatsAndEnrichServices(*loc, services, counters, tickets)

	activeServices := make([]QueueService, 0, len(services))
	for _, s := range services {
		if s.Active {
			activeServices = append(activeServices, s)
		}
	}

	called := make([]QueueTicket, 0)
	for _, t := range tickets {
		if t.CalledAt != "" && (t.Status == "called" || t.Status == "serving" || t.Status == "completed") {
			called = append(called, t)
		}
	}
	sort.SliceStable(called, func(i, j int) bool {
		if called[i].CalledAt != called[j].CalledAt {
			return called[i].CalledAt > called[j].CalledAt
		}
		return called[i].UpdatedAt > called[j].UpdatedAt
	})
	var current *QueueTicket
	for i := range called {
		if called[i].Status == "called" || called[i].Status == "serving" {
			c := called[i]
			current = &c
			break
		}
	}
	if current == nil && len(called) > 0 {
		c := called[0]
		current = &c
	}
	if len(called) > 8 {
		called = called[:8]
	}

	return &QueuePublicState{
		Location:     *loc,
		Services:     activeServices,
		Counters:     counters,
		CurrentCall:  current,
		RecentCalls:  called,
		TotalWaiting: stats.WaitingCount,
		UpdatedAt:    nowRFC3339(),
	}, nil
}

func (r *Repository) GetQueueTicketStatusByToken(ctx context.Context, publicToken string) (*QueueTicketStatus, error) {
	row := r.db.QueryRow(ctx, queueTicketSelect+` WHERE t.public_token = ?`, strings.TrimSpace(publicToken))
	tkt, err := scanQueueTicket(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	locRow := r.db.QueryRow(ctx, `SELECT `+queueLocationCols+` FROM queue_locations WHERE id = ?`, tkt.LocationID)
	loc, err := scanQueueLocation(locRow)
	if err != nil {
		return nil, err
	}
	svc, err := r.GetQueueService(ctx, tkt.WorkspaceID, tkt.ServiceID)
	if err != nil {
		return nil, err
	}
	ahead := 0
	if tkt.Status == "waiting" {
		_ = r.db.QueryRow(ctx, `
			SELECT COUNT(*) FROM queue_tickets
			WHERE location_id = ? AND service_date = ? AND status = 'waiting' AND id <> ?
			  AND (priority > ? OR (priority = ? AND created_at < ?) OR (priority = ? AND created_at = ? AND seq_number < ?))`,
			loc.ID, tkt.ServiceDate, tkt.ID, tkt.Priority, tkt.Priority, tkt.CreatedAt, tkt.Priority, tkt.CreatedAt, tkt.SeqNumber).Scan(&ahead)
	}
	var openCounters int
	_ = r.db.QueryRow(ctx, `SELECT COUNT(*) FROM queue_counters WHERE location_id = ? AND status = 'open'`, loc.ID).Scan(&openCounters)
	if openCounters < 1 {
		openCounters = 1
	}
	perTicket := svc.EstimatedServiceSec
	if perTicket <= 0 {
		perTicket = loc.AvgServiceSec
	}
	estWait := 0
	if tkt.Status == "waiting" {
		estWait = ((ahead + 1) * perTicket) / openCounters
	}
	return &QueueTicketStatus{
		Ticket:           *tkt,
		Location:         *loc,
		Service:          *svc,
		PositionAhead:    ahead,
		EstimatedWaitSec: estWait,
		UpdatedAt:        nowRFC3339(),
	}, nil
}

func (r *Repository) GetQueueAnalytics(ctx context.Context, workspaceID, locationID, dateFrom, dateTo string) (*QueueAnalytics, error) {
	loc, err := r.GetQueueLocation(ctx, workspaceID, locationID)
	if err != nil {
		return nil, err
	}
	today := ServiceDateForLocation(loc.Timezone, time.Now().UTC())
	if strings.TrimSpace(dateFrom) == "" {
		dateFrom = today
	}
	if strings.TrimSpace(dateTo) == "" {
		dateTo = today
	}
	services, err := r.ListQueueServices(ctx, loc.ID)
	if err != nil {
		return nil, err
	}
	counters, err := r.ListQueueCounters(ctx, loc.ID)
	if err != nil {
		return nil, err
	}

	rows, err := r.db.Query(ctx, queueTicketSelect+`
		WHERE t.workspace_id = ? AND t.location_id = ? AND t.service_date >= ? AND t.service_date <= ?
		ORDER BY t.created_at DESC`, workspaceID, locationID, dateFrom, dateTo)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	tickets := make([]QueueTicket, 0)
	for rows.Next() {
		tkt, err := scanQueueTicket(rows)
		if err != nil {
			return nil, err
		}
		tickets = append(tickets, *tkt)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	svcStats := make(map[string]*QueueServiceAnalytics, len(services))
	svcWait := make(map[string][]int)
	svcDur := make(map[string][]int)
	for _, s := range services {
		svcStats[s.ID] = &QueueServiceAnalytics{ServiceID: s.ID, Code: s.Code, Name: s.Name, Color: s.Color}
	}

	cntStats := make(map[string]*QueueCounterAnalytics, len(counters))
	cntDur := make(map[string][]int)
	for _, c := range counters {
		cntStats[c.ID] = &QueueCounterAnalytics{CounterID: c.ID, Code: c.Code, Name: c.Name}
	}

	hours := make(map[string]*QueueHourAnalytics)
	for h := 0; h < 24; h++ {
		lbl := fmt.Sprintf("%02d:00", h)
		hours[lbl] = &QueueHourAnalytics{Hour: lbl}
	}
	locTZ, tzErr := time.LoadLocation(loc.Timezone)
	if tzErr != nil || locTZ == nil {
		locTZ = time.UTC
	}

	out := &QueueAnalytics{
		LocationID: locationID,
		DateFrom:   dateFrom,
		DateTo:     dateTo,
		Tickets:    tickets,
	}
	var totalWait, totalDur []int

	for _, t := range tickets {
		out.TotalIssued++
		sa := svcStats[t.ServiceID]
		if sa != nil {
			sa.TotalIssued++
		}
		switch t.Status {
		case "waiting":
			out.WaitingNow++
			if sa != nil {
				sa.WaitingCount++
			}
		case "completed":
			out.ServedCount++
			if sa != nil {
				sa.ServedCount++
			}
			if ca := cntStats[t.CounterID]; ca != nil {
				ca.ServedCount++
			}
		case "no_show":
			out.NoShowCount++
			if sa != nil {
				sa.NoShowCount++
			}
			if ca := cntStats[t.CounterID]; ca != nil {
				ca.NoShowCount++
			}
		case "cancelled":
			out.CancelledCount++
			if sa != nil {
				sa.CancelledCount++
			}
		}

		if t0, ok0 := parseRFC3339Safe(t.CreatedAt); ok0 {
			hr := t0.In(locTZ).Format("15:00")
			if hb := hours[hr]; hb != nil {
				hb.Issued++
			}
			if t1, ok1 := parseRFC3339Safe(t.CalledAt); ok1 && !t1.Before(t0) {
				w := int(t1.Sub(t0).Seconds())
				totalWait = append(totalWait, w)
				svcWait[t.ServiceID] = append(svcWait[t.ServiceID], w)
			}
		}
		startRef := t.ServingAt
		if startRef == "" {
			startRef = t.CalledAt
		}
		if t0, ok0 := parseRFC3339Safe(startRef); ok0 {
			if t1, ok1 := parseRFC3339Safe(t.CompletedAt); ok1 && !t1.Before(t0) {
				d := int(t1.Sub(t0).Seconds())
				totalDur = append(totalDur, d)
				svcDur[t.ServiceID] = append(svcDur[t.ServiceID], d)
				cntDur[t.CounterID] = append(cntDur[t.CounterID], d)
				if t.Status == "completed" {
					hr := t1.In(locTZ).Format("15:00")
					if hb := hours[hr]; hb != nil {
						hb.Served++
					}
				}
			}
		}
	}

	out.AvgWaitSec = avgInts(totalWait)
	out.AvgServiceSec = avgInts(totalDur)
	for _, s := range services {
		sa := svcStats[s.ID]
		sa.AvgWaitSec = avgInts(svcWait[s.ID])
		sa.AvgServiceSec = avgInts(svcDur[s.ID])
		out.ByService = append(out.ByService, *sa)
	}
	for _, c := range counters {
		ca := cntStats[c.ID]
		ca.AvgServiceSec = avgInts(cntDur[c.ID])
		out.ByCounter = append(out.ByCounter, *ca)
	}
	for h := 0; h < 24; h++ {
		lbl := fmt.Sprintf("%02d:00", h)
		hb := hours[lbl]
		if hb.Issued > 0 || hb.Served > 0 {
			out.ByHour = append(out.ByHour, *hb)
		}
	}
	if out.ByService == nil {
		out.ByService = []QueueServiceAnalytics{}
	}
	if out.ByCounter == nil {
		out.ByCounter = []QueueCounterAnalytics{}
	}
	if out.ByHour == nil {
		out.ByHour = []QueueHourAnalytics{}
	}
	if len(out.Tickets) > 250 {
		out.Tickets = out.Tickets[:250]
	}
	_ = strconv.Itoa(0)
	return out, nil
}
