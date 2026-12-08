package db

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

// =====================================================================
// Part 1: v2.39 Train Station Departures & Arrivals Board (FIDS / Solari)
// =====================================================================

type TrainDepartureRow struct {
	ID            string `json:"id"`
	BoardID       string `json:"board_id,omitempty"`
	Direction     string `json:"direction"`      // departures | arrivals
	TrainNumber   string `json:"train_number"`   // e.g. FR 9612, IC 814
	TrainCategory string `json:"train_category"` // FR | FA | IC | EC | ICE | TGV | SBB | REG | SHUTTLE
	Operator      string `json:"operator"`
	Destination   string `json:"destination"`
	StationCode   string `json:"station_code"`
	ScheduledTime string `json:"scheduled_time"` // HH:MM
	EstimatedTime string `json:"estimated_time"` // HH:MM
	Platform      string `json:"platform"`
	Status        string `json:"status"` // ON TIME | BOARDING | DELAYED | DEPARTED | ARRIVED | CANCELLED
	DelayMinutes  int    `json:"delay_minutes"`
	Notes         string `json:"notes"`
	Manual        bool   `json:"manual"`
	Active        bool   `json:"active"`
}

type TrainSnapshot struct {
	Provider      string              `json:"provider"`
	Attribution   string              `json:"attribution"`
	FetchedAt     string              `json:"fetched_at"`
	PayloadSHA256 string              `json:"payload_sha256"`
	Departures    []TrainDepartureRow `json:"departures"`
}

type TrainBoard struct {
	ID                string         `json:"id"`
	WorkspaceID       string         `json:"workspace_id"`
	Slug              string         `json:"slug"`
	Name              string         `json:"name"`
	StationCode       string         `json:"station_code"`
	StationName       string         `json:"station_name"`
	Country           string         `json:"country"`
	OperatorName      string         `json:"operator_name"`
	Timezone          string         `json:"timezone"`
	Direction         string         `json:"direction"` // departures | arrivals | both
	Provider          string         `json:"provider"`  // swiss_opendata | digitraffic_fi | irail_be | entur_no | sncf_byo | db_byo | ns_byo | custom_feed | demo
	APIKeyEnc         string         `json:"-"`
	APIKeyMasked      string         `json:"api_key_masked,omitempty"`
	APIClientID       string         `json:"api_client_id,omitempty"`
	CustomFeedURL     string         `json:"custom_feed_url"`
	DisplayStyle      string         `json:"display_style"` // splitflap | modern-rail | hotel-concierge | compact
	Theme             string         `json:"theme"`         // solari-classic | solari-blue | dark-modern | light-minimal | high-contrast
	AccentColor       string         `json:"accent_color"`
	BackgroundColor   string         `json:"background_color"`
	HotelName         string         `json:"hotel_name"`
	HotelTransferNote string         `json:"hotel_transfer_note"`
	DefaultLocale     string         `json:"default_locale"`
	MaxRows           int            `json:"max_rows"`
	RotationSec       int            `json:"rotation_sec"`
	EnableFlapSound   bool           `json:"enable_flap_sound"`
	Columns           []string       `json:"columns"`
	CacheTTLSec       int            `json:"cache_ttl_sec"`
	CachedSnapshot    *TrainSnapshot `json:"cached_snapshot,omitempty"`
	PayloadSHA256     string         `json:"payload_sha256"`
	LastFetchedAt     string         `json:"last_fetched_at"`
	LastError         string         `json:"last_error"`
	CreatedAt         string         `json:"created_at"`
	UpdatedAt         string         `json:"updated_at"`
}

func NormalizeTrainSlug(raw string) string {
	return NormalizeQueueSlug(raw)
}

func normalizeTrainProvider(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "swiss_opendata", "digitraffic_fi", "irail_be", "entur_no", "sncf_byo", "db_byo", "ns_byo", "custom_feed":
		return strings.ToLower(strings.TrimSpace(raw))
	default:
		return "demo"
	}
}

func normalizeTrainDirection(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "arrivals", "both":
		return strings.ToLower(strings.TrimSpace(raw))
	default:
		return "departures"
	}
}

func normalizeTrainStyle(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "modern-rail", "hotel-concierge", "compact":
		return strings.ToLower(strings.TrimSpace(raw))
	default:
		return "splitflap"
	}
}

func normalizeTrainTheme(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "solari-blue", "dark-modern", "light-minimal", "high-contrast":
		return strings.ToLower(strings.TrimSpace(raw))
	default:
		return "solari-classic"
	}
}

func defaultTrainColumns() []string {
	return []string{"time", "train", "destination", "platform", "status"}
}

const trainBoardCols = `id, workspace_id, slug, name, station_code, station_name, country, operator_name, timezone, direction, provider, api_key_enc, api_client_id, custom_feed_url, display_style, theme, accent_color, background_color, hotel_name, hotel_transfer_note, default_locale, max_rows, rotation_sec, enable_flap_sound, columns_json, cache_ttl_sec, cached_snapshot_json, payload_sha256, last_fetched_at, last_error, created_at, updated_at`

func scanTrainBoard(sc interface{ Scan(...any) error }) (*TrainBoard, error) {
	var b TrainBoard
	var flapSound flexBool
	var colsRaw, snapRaw string
	if err := sc.Scan(
		&b.ID, &b.WorkspaceID, &b.Slug, &b.Name, &b.StationCode, &b.StationName, &b.Country, &b.OperatorName,
		&b.Timezone, &b.Direction, &b.Provider, &b.APIKeyEnc, &b.APIClientID, &b.CustomFeedURL,
		&b.DisplayStyle, &b.Theme, &b.AccentColor, &b.BackgroundColor,
		&b.HotelName, &b.HotelTransferNote, &b.DefaultLocale, &b.MaxRows, &b.RotationSec,
		&flapSound, &colsRaw, &b.CacheTTLSec, &snapRaw, &b.PayloadSHA256, &b.LastFetchedAt, &b.LastError,
		&b.CreatedAt, &b.UpdatedAt,
	); err != nil {
		return nil, menuMapErr(err)
	}
	b.EnableFlapSound = flapSound.val
	if b.APIKeyEnc != "" {
		b.APIKeyMasked = "••••••••"
	}
	b.Columns = defaultTrainColumns()
	_ = json.Unmarshal([]byte(colsRaw), &b.Columns)
	if len(b.Columns) == 0 {
		b.Columns = defaultTrainColumns()
	}
	if trimmed := strings.TrimSpace(snapRaw); trimmed != "" && trimmed != "{}" {
		var snap TrainSnapshot
		if json.Unmarshal([]byte(trimmed), &snap) == nil && snap.Provider != "" {
			b.CachedSnapshot = &snap
		}
	}
	return &b, nil
}

func (r *Repository) ensureUniqueTrainSlug(ctx context.Context, requested, excludeID string) (string, error) {
	base := NormalizeTrainSlug(requested)
	if base == "" {
		base = "rail-" + uuid.NewString()[:6]
	}
	cand := base
	for i := 2; i < 100; i++ {
		var existing string
		err := r.db.QueryRow(ctx, `SELECT id FROM train_boards WHERE slug = ?`, cand).Scan(&existing)
		if errors.Is(err, sql.ErrNoRows) || existing == excludeID {
			return cand, nil
		}
		if err != nil {
			return "", err
		}
		cand = base + "-" + fmt.Sprintf("%d", i)
	}
	return base + "-" + uuid.NewString()[:4], nil
}

func (r *Repository) ListTrainBoards(ctx context.Context, workspaceID string) ([]TrainBoard, error) {
	rows, err := r.db.Query(ctx, `SELECT `+trainBoardCols+` FROM train_boards WHERE workspace_id = ? ORDER BY created_at DESC`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]TrainBoard, 0)
	for rows.Next() {
		b, err := scanTrainBoard(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *b)
	}
	return out, rows.Err()
}

func (r *Repository) GetTrainBoard(ctx context.Context, workspaceID, id string) (*TrainBoard, error) {
	row := r.db.QueryRow(ctx, `SELECT `+trainBoardCols+` FROM train_boards WHERE workspace_id = ? AND id = ?`, workspaceID, id)
	return scanTrainBoard(row)
}

func (r *Repository) GetTrainBoardBySlug(ctx context.Context, slug string) (*TrainBoard, error) {
	clean := NormalizeTrainSlug(slug)
	if clean == "" {
		return nil, ErrNotFound
	}
	row := r.db.QueryRow(ctx, `SELECT `+trainBoardCols+` FROM train_boards WHERE slug = ?`, clean)
	return scanTrainBoard(row)
}

func (r *Repository) CreateTrainBoard(ctx context.Context, b *TrainBoard) error {
	if b.ID == "" {
		b.ID = "trb-" + uuid.NewString()[:8]
	}
	slug, err := r.ensureUniqueTrainSlug(ctx, func() string {
		if b.Slug != "" {
			return b.Slug
		}
		return b.Name
	}(), "")
	if err != nil {
		return err
	}
	b.Slug = slug
	b.StationCode = strings.TrimSpace(b.StationCode)
	b.StationName = strings.TrimSpace(b.StationName)
	b.Country = strings.ToUpper(strings.TrimSpace(b.Country))
	b.OperatorName = strings.TrimSpace(b.OperatorName)
	if strings.TrimSpace(b.Timezone) == "" {
		b.Timezone = "Europe/Rome"
	}
	b.Direction = normalizeTrainDirection(b.Direction)
	b.Provider = normalizeTrainProvider(b.Provider)
	b.DisplayStyle = normalizeTrainStyle(b.DisplayStyle)
	b.Theme = normalizeTrainTheme(b.Theme)
	if strings.TrimSpace(b.AccentColor) == "" {
		b.AccentColor = "#f59e0b"
	}
	if strings.TrimSpace(b.BackgroundColor) == "" {
		b.BackgroundColor = "#090b0f"
	}
	if strings.TrimSpace(b.DefaultLocale) == "" {
		b.DefaultLocale = "it"
	}
	if b.MaxRows < 3 || b.MaxRows > 40 {
		b.MaxRows = 12
	}
	if b.RotationSec < 5 || b.RotationSec > 120 {
		b.RotationSec = 15
	}
	if b.CacheTTLSec < 30 || b.CacheTTLSec > 3600 {
		b.CacheTTLSec = 180
	}
	if len(b.Columns) == 0 {
		b.Columns = defaultTrainColumns()
	}
	colsJSON, _ := json.Marshal(b.Columns)
	snapJSON := "{}"
	if b.CachedSnapshot != nil {
		if raw, err := json.Marshal(b.CachedSnapshot); err == nil {
			snapJSON = string(raw)
		}
	}
	now := nowRFC3339()
	b.CreatedAt = now
	b.UpdatedAt = now
	if b.APIKeyEnc != "" {
		b.APIKeyMasked = "••••••••"
	}

	_, err = r.db.Exec(ctx, `
		INSERT INTO train_boards (
			id, workspace_id, slug, name, station_code, station_name, country, operator_name,
			timezone, direction, provider, api_key_enc, api_client_id, custom_feed_url,
			display_style, theme, accent_color, background_color, hotel_name, hotel_transfer_note,
			default_locale, max_rows, rotation_sec, enable_flap_sound, columns_json, cache_ttl_sec,
			cached_snapshot_json, payload_sha256, last_fetched_at, last_error, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		b.ID, b.WorkspaceID, b.Slug, b.Name, b.StationCode, b.StationName, b.Country, b.OperatorName,
		b.Timezone, b.Direction, b.Provider, b.APIKeyEnc, b.APIClientID, b.CustomFeedURL,
		b.DisplayStyle, b.Theme, b.AccentColor, b.BackgroundColor, b.HotelName, b.HotelTransferNote,
		b.DefaultLocale, b.MaxRows, b.RotationSec, boolToInt(b.EnableFlapSound), string(colsJSON), b.CacheTTLSec,
		snapJSON, b.PayloadSHA256, b.LastFetchedAt, b.LastError, b.CreatedAt, b.UpdatedAt,
	)
	return menuMapErr(err)
}

func (r *Repository) UpdateTrainBoard(ctx context.Context, b *TrainBoard) error {
	slug, err := r.ensureUniqueTrainSlug(ctx, b.Slug, b.ID)
	if err != nil {
		return err
	}
	b.Slug = slug
	b.StationCode = strings.TrimSpace(b.StationCode)
	b.Country = strings.ToUpper(strings.TrimSpace(b.Country))
	b.Direction = normalizeTrainDirection(b.Direction)
	b.Provider = normalizeTrainProvider(b.Provider)
	b.DisplayStyle = normalizeTrainStyle(b.DisplayStyle)
	b.Theme = normalizeTrainTheme(b.Theme)
	if b.MaxRows < 3 || b.MaxRows > 40 {
		b.MaxRows = 12
	}
	if b.RotationSec < 5 || b.RotationSec > 120 {
		b.RotationSec = 15
	}
	if b.CacheTTLSec < 30 || b.CacheTTLSec > 3600 {
		b.CacheTTLSec = 180
	}
	if len(b.Columns) == 0 {
		b.Columns = defaultTrainColumns()
	}
	colsJSON, _ := json.Marshal(b.Columns)
	b.UpdatedAt = nowRFC3339()
	if b.APIKeyEnc != "" {
		b.APIKeyMasked = "••••••••"
	} else {
		b.APIKeyMasked = ""
	}
	res, err := r.db.Exec(ctx, `
		UPDATE train_boards
		SET slug = ?, name = ?, station_code = ?, station_name = ?, country = ?, operator_name = ?,
		    timezone = ?, direction = ?, provider = ?, api_key_enc = ?, api_client_id = ?, custom_feed_url = ?,
		    display_style = ?, theme = ?, accent_color = ?, background_color = ?, hotel_name = ?, hotel_transfer_note = ?,
		    default_locale = ?, max_rows = ?, rotation_sec = ?, enable_flap_sound = ?, columns_json = ?, cache_ttl_sec = ?, updated_at = ?
		WHERE workspace_id = ? AND id = ?`,
		b.Slug, b.Name, b.StationCode, b.StationName, b.Country, b.OperatorName,
		b.Timezone, b.Direction, b.Provider, b.APIKeyEnc, b.APIClientID, b.CustomFeedURL,
		b.DisplayStyle, b.Theme, b.AccentColor, b.BackgroundColor, b.HotelName, b.HotelTransferNote,
		b.DefaultLocale, b.MaxRows, b.RotationSec, boolToInt(b.EnableFlapSound), string(colsJSON), b.CacheTTLSec, b.UpdatedAt,
		b.WorkspaceID, b.ID,
	)
	if err != nil {
		return menuMapErr(err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *Repository) UpdateTrainBoardCache(ctx context.Context, boardID string, snap *TrainSnapshot, fetchErr string) error {
	snapJSON := "{}"
	sha := ""
	if snap != nil {
		sha = snap.PayloadSHA256
		if raw, err := json.Marshal(snap); err == nil {
			snapJSON = string(raw)
		}
	}
	now := nowRFC3339()
	_, err := r.db.Exec(ctx, `
		UPDATE train_boards
		SET cached_snapshot_json = ?, payload_sha256 = ?, last_fetched_at = ?, last_error = ?, updated_at = ?
		WHERE id = ?`,
		snapJSON, sha, now, fetchErr, now, boardID,
	)
	return err
}

func (r *Repository) DeleteTrainBoard(ctx context.Context, workspaceID, id string) error {
	res, err := r.db.Exec(ctx, `DELETE FROM train_boards WHERE workspace_id = ? AND id = ?`, workspaceID, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *Repository) ListTrainManualEntries(ctx context.Context, boardID string) ([]TrainDepartureRow, error) {
	rows, err := r.db.Query(ctx, `
		SELECT id, board_id, direction, train_number, train_category, operator, destination, station_code,
		       scheduled_time, estimated_time, platform, status, delay_minutes, notes, active
		FROM train_manual_entries
		WHERE board_id = ?
		ORDER BY scheduled_time ASC, train_number ASC`, boardID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]TrainDepartureRow, 0)
	for rows.Next() {
		var row TrainDepartureRow
		var active flexBool
		if err := rows.Scan(
			&row.ID, &row.BoardID, &row.Direction, &row.TrainNumber, &row.TrainCategory, &row.Operator,
			&row.Destination, &row.StationCode, &row.ScheduledTime, &row.EstimatedTime,
			&row.Platform, &row.Status, &row.DelayMinutes, &row.Notes, &active,
		); err != nil {
			return nil, err
		}
		row.Manual = true
		row.Active = active.val
		out = append(out, row)
	}
	return out, rows.Err()
}

func (r *Repository) CreateTrainManualEntry(ctx context.Context, workspaceID string, f *TrainDepartureRow) error {
	if f.ID == "" {
		f.ID = "trm-" + uuid.NewString()[:8]
	}
	if strings.ToLower(strings.TrimSpace(f.Direction)) == "arrivals" {
		f.Direction = "arrivals"
	} else {
		f.Direction = "departures"
	}
	f.TrainNumber = strings.ToUpper(strings.TrimSpace(f.TrainNumber))
	if f.TrainNumber == "" {
		f.TrainNumber = "SHU01"
	}
	f.TrainCategory = strings.ToUpper(strings.TrimSpace(f.TrainCategory))
	if f.TrainCategory == "" {
		f.TrainCategory = "SHUTTLE"
	}
	f.Destination = strings.TrimSpace(f.Destination)
	if f.Destination == "" {
		f.Destination = "Stazione Centrale"
	}
	f.Status = strings.ToUpper(strings.TrimSpace(f.Status))
	if f.Status == "" {
		f.Status = "ON TIME"
	}
	f.Manual = true
	now := nowRFC3339()
	_, err := r.db.Exec(ctx, `
		INSERT INTO train_manual_entries (
			id, board_id, workspace_id, direction, train_number, train_category, operator, destination,
			station_code, scheduled_time, estimated_time, platform, status, delay_minutes, notes, active, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		f.ID, f.BoardID, workspaceID, f.Direction, f.TrainNumber, f.TrainCategory, f.Operator,
		f.Destination, f.StationCode, f.ScheduledTime, f.EstimatedTime, f.Platform, f.Status,
		f.DelayMinutes, f.Notes, boolToInt(f.Active), now, now,
	)
	return err
}

func (r *Repository) DeleteTrainManualEntry(ctx context.Context, workspaceID, id string) error {
	res, err := r.db.Exec(ctx, `DELETE FROM train_manual_entries WHERE workspace_id = ? AND id = ?`, workspaceID, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// =====================================================================
// Part 2: v2.40 Smart Queue Web & App Advance Appointment Booking
// =====================================================================

var (
	ErrBookingDisabled         = errors.New("advance booking is disabled for this queue")
	ErrSlotUnavailable         = errors.New("selected booking date or slot is unavailable")
	ErrSlotFull                = errors.New("selected booking slot is already full")
	ErrDuplicateBooking        = errors.New("an active appointment already exists for this contact on the selected slot")
	ErrAppointmentInvalidState = errors.New("appointment state does not allow this operation")
	ErrCheckInOutsideWindow    = errors.New("check-in is outside the configured arrival window")
)

type BookingTimeRange struct {
	Start string `json:"start"` // HH:MM
	End   string `json:"end"`   // HH:MM
}

type WeeklyDaySchedule struct {
	DayOfWeek int                `json:"day_of_week"` // 0=Sunday..6=Saturday
	Open      bool               `json:"open"`
	Ranges    []BookingTimeRange `json:"ranges"`
}

type QueueBookingConfig struct {
	LocationID             string              `json:"location_id"`
	WorkspaceID            string              `json:"workspace_id"`
	Enabled                bool                `json:"enabled"`
	BookingMode            string              `json:"booking_mode"` // time_window | exact_time
	SlotDurationMin        int                 `json:"slot_duration_min"`
	BufferMin              int                 `json:"buffer_min"`
	MaxBookingsPerSlot     int                 `json:"max_bookings_per_slot"`
	MinNoticeMin           int                 `json:"min_notice_min"`
	MaxAdvanceDays         int                 `json:"max_advance_days"`
	CheckinWindowBeforeMin int                 `json:"checkin_window_before_min"`
	CheckinWindowAfterMin  int                 `json:"checkin_window_after_min"`
	WeeklySchedule         []WeeklyDaySchedule `json:"weekly_schedule"`
	AllowedEmbedOrigins    string              `json:"allowed_embed_origins"`
	RequireAppSignature    bool                `json:"require_app_signature"`
	EmbedHMACSecretEnc     string              `json:"-"`
	HasEmbedSecret         bool                `json:"has_embed_secret"`
	AutoConfirm            bool                `json:"auto_confirm"`
	RequireEmail           bool                `json:"require_email"`
	RequirePhone           bool                `json:"require_phone"`
	PrivacyNoticeURL       string              `json:"privacy_notice_url"`
	WelcomeNote            string              `json:"welcome_note"`
	CreatedAt              string              `json:"created_at"`
	UpdatedAt              string              `json:"updated_at"`
}

type QueueCalendarException struct {
	ID            string             `json:"id"`
	LocationID    string             `json:"location_id"`
	WorkspaceID   string             `json:"workspace_id"`
	ExceptionDate string             `json:"exception_date"` // YYYY-MM-DD
	IsClosed      bool               `json:"is_closed"`
	CustomRanges  []BookingTimeRange `json:"custom_ranges"`
	Note          string             `json:"note"`
	CreatedAt     string             `json:"created_at"`
	UpdatedAt     string             `json:"updated_at"`
}

type QueueAppointment struct {
	ID              string `json:"id"`
	LocationID      string `json:"location_id"`
	ServiceID       string `json:"service_id"`
	ServiceCode     string `json:"service_code,omitempty"`
	ServiceName     string `json:"service_name,omitempty"`
	ServiceColor    string `json:"service_color,omitempty"`
	WorkspaceID     string `json:"workspace_id"`
	ReferenceCode   string `json:"reference_code"`
	ManageToken     string `json:"manage_token,omitempty"`
	AppointmentDate string `json:"appointment_date"` // YYYY-MM-DD
	SlotStart       string `json:"slot_start"`       // HH:MM
	SlotEnd         string `json:"slot_end"`         // HH:MM
	BookingMode     string `json:"booking_mode"`
	Status          string `json:"status"` // confirmed | pending | checked_in | cancelled | no_show
	CustomerName    string `json:"customer_name"`
	CustomerEmail   string `json:"customer_email"`
	CustomerPhone   string `json:"customer_phone"`
	CustomerNote    string `json:"customer_note"`
	Locale          string `json:"locale"`
	Source          string `json:"source"`
	ExternalRef     string `json:"external_ref"`
	TicketID        string `json:"ticket_id"`
	TicketCode      string `json:"ticket_code,omitempty"`
	TicketToken     string `json:"ticket_token,omitempty"`
	CheckedInAt     string `json:"checked_in_at"`
	CancelledAt     string `json:"cancelled_at"`
	CreatedAt       string `json:"created_at"`
	UpdatedAt       string `json:"updated_at"`
}

type BookingSlot struct {
	Start      string `json:"start"` // HH:MM
	End        string `json:"end"`   // HH:MM
	Label      string `json:"label"`
	Capacity   int    `json:"capacity"`
	Booked     int    `json:"booked"`
	Remaining  int    `json:"remaining"`
	Available  bool   `json:"available"`
}

type BookingDaySlots struct {
	Date      string        `json:"date"` // YYYY-MM-DD
	DayOfWeek int           `json:"day_of_week"`
	Open      bool          `json:"open"`
	ClosedNote string       `json:"closed_note,omitempty"`
	Slots     []BookingSlot `json:"slots"`
}

type CreateQueueAppointmentInput struct {
	LocationID      string
	ServiceID       string
	AppointmentDate string
	SlotStart       string
	CustomerName    string
	CustomerEmail   string
	CustomerPhone   string
	CustomerNote    string
	Locale          string
	Source          string
	ExternalRef     string
	Now             time.Time
}

func DefaultWeeklySchedule() []WeeklyDaySchedule {
	workRanges := []BookingTimeRange{{Start: "09:00", End: "13:00"}, {Start: "14:00", End: "18:00"}}
	out := make([]WeeklyDaySchedule, 7)
	for d := 0; d < 7; d++ {
		switch d {
		case 0:
			out[d] = WeeklyDaySchedule{DayOfWeek: 0, Open: false, Ranges: []BookingTimeRange{}}
		case 6:
			out[d] = WeeklyDaySchedule{DayOfWeek: 6, Open: true, Ranges: []BookingTimeRange{{Start: "09:00", End: "13:00"}}}
		default:
			cp := make([]BookingTimeRange, len(workRanges))
			copy(cp, workRanges)
			out[d] = WeeklyDaySchedule{DayOfWeek: d, Open: true, Ranges: cp}
		}
	}
	return out
}

func normalizeBookingMode(raw string) string {
	if strings.ToLower(strings.TrimSpace(raw)) == "exact_time" {
		return "exact_time"
	}
	return "time_window"
}

func sanitizeTimeRanges(in []BookingTimeRange) []BookingTimeRange {
	out := make([]BookingTimeRange, 0, len(in))
	for _, r := range in {
		sm, ok1 := parseHHMM(r.Start)
		em, ok2 := parseHHMM(r.End)
		if !ok1 || !ok2 || em <= sm {
			continue
		}
		out = append(out, BookingTimeRange{Start: formatHHMM(sm), End: formatHHMM(em)})
	}
	return out
}

func normalizeWeeklySchedule(in []WeeklyDaySchedule) []WeeklyDaySchedule {
	byDay := make(map[int]WeeklyDaySchedule, 7)
	for _, d := range in {
		if d.DayOfWeek < 0 || d.DayOfWeek > 6 {
			continue
		}
		ranges := sanitizeTimeRanges(d.Ranges)
		byDay[d.DayOfWeek] = WeeklyDaySchedule{
			DayOfWeek: d.DayOfWeek,
			Open:      d.Open && len(ranges) > 0,
			Ranges:    ranges,
		}
	}
	if len(byDay) == 0 {
		return DefaultWeeklySchedule()
	}
	out := make([]WeeklyDaySchedule, 7)
	for i := 0; i < 7; i++ {
		if d, ok := byDay[i]; ok {
			out[i] = d
		} else {
			out[i] = WeeklyDaySchedule{DayOfWeek: i, Open: false, Ranges: []BookingTimeRange{}}
		}
	}
	return out
}

func parseHHMM(raw string) (int, bool) {
	parts := strings.Split(strings.TrimSpace(raw), ":")
	if len(parts) != 2 {
		return 0, false
	}
	var h, m int
	if _, err := fmt.Sscanf(parts[0], "%d", &h); err != nil {
		return 0, false
	}
	if _, err := fmt.Sscanf(parts[1], "%d", &m); err != nil {
		return 0, false
	}
	if h < 0 || h > 23 || m < 0 || m > 59 {
		return 0, false
	}
	return h*60 + m, true
}

func formatHHMM(mins int) string {
	return fmt.Sprintf("%02d:%02d", mins/60, mins%60)
}

func defaultBookingConfig(locationID, workspaceID string) *QueueBookingConfig {
	return &QueueBookingConfig{
		LocationID:             locationID,
		WorkspaceID:            workspaceID,
		Enabled:                false,
		BookingMode:            "time_window",
		SlotDurationMin:        30,
		BufferMin:              0,
		MaxBookingsPerSlot:     1,
		MinNoticeMin:           30,
		MaxAdvanceDays:         30,
		CheckinWindowBeforeMin: 30,
		CheckinWindowAfterMin:  15,
		WeeklySchedule:         DefaultWeeklySchedule(),
		AutoConfirm:            true,
		RequireEmail:           true,
		RequirePhone:           false,
	}
}

const bookingConfigCols = `location_id, workspace_id, enabled, booking_mode, slot_duration_min, buffer_min, max_bookings_per_slot, min_notice_min, max_advance_days, checkin_window_before_min, checkin_window_after_min, weekly_schedule_json, allowed_embed_origins, require_app_signature, embed_hmac_secret_enc, auto_confirm, require_email, require_phone, privacy_notice_url, welcome_note, created_at, updated_at`

func scanQueueBookingConfig(sc interface{ Scan(...any) error }) (*QueueBookingConfig, error) {
	var c QueueBookingConfig
	var enabled, reqApp, autoConf, reqEmail, reqPhone flexBool
	var schedRaw string
	err := sc.Scan(
		&c.LocationID, &c.WorkspaceID, &enabled, &c.BookingMode, &c.SlotDurationMin, &c.BufferMin,
		&c.MaxBookingsPerSlot, &c.MinNoticeMin, &c.MaxAdvanceDays, &c.CheckinWindowBeforeMin, &c.CheckinWindowAfterMin,
		&schedRaw, &c.AllowedEmbedOrigins, &reqApp, &c.EmbedHMACSecretEnc,
		&autoConf, &reqEmail, &reqPhone, &c.PrivacyNoticeURL, &c.WelcomeNote, &c.CreatedAt, &c.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	c.Enabled = enabled.val
	c.RequireAppSignature = reqApp.val
	c.HasEmbedSecret = strings.TrimSpace(c.EmbedHMACSecretEnc) != ""
	c.AutoConfirm = autoConf.val
	c.RequireEmail = reqEmail.val
	c.RequirePhone = reqPhone.val
	var parsed []WeeklyDaySchedule
	_ = json.Unmarshal([]byte(schedRaw), &parsed)
	c.WeeklySchedule = normalizeWeeklySchedule(parsed)
	return &c, nil
}

func (r *Repository) GetQueueBookingConfig(ctx context.Context, workspaceID, locationID string) (*QueueBookingConfig, error) {
	loc, err := r.GetQueueLocation(ctx, workspaceID, locationID)
	if err != nil {
		return nil, err
	}
	return r.getQueueBookingConfigAnyWorkspace(ctx, loc.WorkspaceID, loc.ID)
}

func (r *Repository) getQueueBookingConfigAnyWorkspace(ctx context.Context, workspaceID, locationID string) (*QueueBookingConfig, error) {
	row := r.db.QueryRow(ctx, `SELECT `+bookingConfigCols+` FROM queue_booking_configs WHERE location_id = ?`, locationID)
	cfg, err := scanQueueBookingConfig(row)
	if errors.Is(err, sql.ErrNoRows) {
		return defaultBookingConfig(locationID, workspaceID), nil
	}
	return cfg, err
}

func (r *Repository) UpsertQueueBookingConfig(ctx context.Context, cfg *QueueBookingConfig) error {
	cfg.BookingMode = normalizeBookingMode(cfg.BookingMode)
	if cfg.SlotDurationMin < 5 || cfg.SlotDurationMin > 240 {
		cfg.SlotDurationMin = 30
	}
	if cfg.BufferMin < 0 || cfg.BufferMin > 60 {
		cfg.BufferMin = 0
	}
	if cfg.MaxBookingsPerSlot < 1 || cfg.MaxBookingsPerSlot > 100 {
		cfg.MaxBookingsPerSlot = 1
	}
	if cfg.MinNoticeMin < 0 || cfg.MinNoticeMin > 10080 {
		cfg.MinNoticeMin = 30
	}
	if cfg.MaxAdvanceDays < 1 || cfg.MaxAdvanceDays > 365 {
		cfg.MaxAdvanceDays = 30
	}
	if cfg.CheckinWindowBeforeMin < 0 || cfg.CheckinWindowBeforeMin > 180 {
		cfg.CheckinWindowBeforeMin = 30
	}
	if cfg.CheckinWindowAfterMin < 0 || cfg.CheckinWindowAfterMin > 180 {
		cfg.CheckinWindowAfterMin = 15
	}
	cfg.WeeklySchedule = normalizeWeeklySchedule(cfg.WeeklySchedule)
	schedJSON, _ := json.Marshal(cfg.WeeklySchedule)
	now := nowRFC3339()
	if cfg.CreatedAt == "" {
		cfg.CreatedAt = now
	}
	cfg.UpdatedAt = now
	cfg.HasEmbedSecret = strings.TrimSpace(cfg.EmbedHMACSecretEnc) != ""

	var exists string
	err := r.db.QueryRow(ctx, `SELECT location_id FROM queue_booking_configs WHERE location_id = ?`, cfg.LocationID).Scan(&exists)
	if errors.Is(err, sql.ErrNoRows) {
		_, err = r.db.Exec(ctx, `
			INSERT INTO queue_booking_configs (
				location_id, workspace_id, enabled, booking_mode, slot_duration_min, buffer_min,
				max_bookings_per_slot, min_notice_min, max_advance_days, checkin_window_before_min,
				checkin_window_after_min, weekly_schedule_json, allowed_embed_origins, require_app_signature,
				embed_hmac_secret_enc, auto_confirm, require_email, require_phone, privacy_notice_url,
				welcome_note, created_at, updated_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			cfg.LocationID, cfg.WorkspaceID, boolToInt(cfg.Enabled), cfg.BookingMode, cfg.SlotDurationMin, cfg.BufferMin,
			cfg.MaxBookingsPerSlot, cfg.MinNoticeMin, cfg.MaxAdvanceDays, cfg.CheckinWindowBeforeMin,
			cfg.CheckinWindowAfterMin, string(schedJSON), cfg.AllowedEmbedOrigins, boolToInt(cfg.RequireAppSignature),
			cfg.EmbedHMACSecretEnc, boolToInt(cfg.AutoConfirm), boolToInt(cfg.RequireEmail), boolToInt(cfg.RequirePhone),
			cfg.PrivacyNoticeURL, cfg.WelcomeNote, cfg.CreatedAt, cfg.UpdatedAt,
		)
		return err
	}
	if err != nil {
		return err
	}
	_, err = r.db.Exec(ctx, `
		UPDATE queue_booking_configs
		SET enabled = ?, booking_mode = ?, slot_duration_min = ?, buffer_min = ?, max_bookings_per_slot = ?,
		    min_notice_min = ?, max_advance_days = ?, checkin_window_before_min = ?, checkin_window_after_min = ?,
		    weekly_schedule_json = ?, allowed_embed_origins = ?, require_app_signature = ?,
		    embed_hmac_secret_enc = ?, auto_confirm = ?, require_email = ?, require_phone = ?,
		    privacy_notice_url = ?, welcome_note = ?, updated_at = ?
		WHERE location_id = ? AND workspace_id = ?`,
		boolToInt(cfg.Enabled), cfg.BookingMode, cfg.SlotDurationMin, cfg.BufferMin, cfg.MaxBookingsPerSlot,
		cfg.MinNoticeMin, cfg.MaxAdvanceDays, cfg.CheckinWindowBeforeMin, cfg.CheckinWindowAfterMin,
		string(schedJSON), cfg.AllowedEmbedOrigins, boolToInt(cfg.RequireAppSignature),
		cfg.EmbedHMACSecretEnc, boolToInt(cfg.AutoConfirm), boolToInt(cfg.RequireEmail), boolToInt(cfg.RequirePhone),
		cfg.PrivacyNoticeURL, cfg.WelcomeNote, cfg.UpdatedAt, cfg.LocationID, cfg.WorkspaceID,
	)
	return err
}

func (r *Repository) ListQueueCalendarExceptions(ctx context.Context, locationID string) ([]QueueCalendarException, error) {
	rows, err := r.db.Query(ctx, `
		SELECT id, location_id, workspace_id, exception_date, is_closed, custom_ranges_json, note, created_at, updated_at
		FROM queue_calendar_exceptions
		WHERE location_id = ?
		ORDER BY exception_date ASC`, locationID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]QueueCalendarException, 0)
	for rows.Next() {
		var ex QueueCalendarException
		var closed flexBool
		var rangesRaw string
		if err := rows.Scan(&ex.ID, &ex.LocationID, &ex.WorkspaceID, &ex.ExceptionDate, &closed, &rangesRaw, &ex.Note, &ex.CreatedAt, &ex.UpdatedAt); err != nil {
			return nil, err
		}
		ex.IsClosed = closed.val
		_ = json.Unmarshal([]byte(rangesRaw), &ex.CustomRanges)
		ex.CustomRanges = sanitizeTimeRanges(ex.CustomRanges)
		out = append(out, ex)
	}
	return out, rows.Err()
}

func (r *Repository) UpsertQueueCalendarException(ctx context.Context, ex *QueueCalendarException) error {
	if _, err := time.Parse("2006-01-02", strings.TrimSpace(ex.ExceptionDate)); err != nil {
		return fmt.Errorf("invalid exception_date: %w", err)
	}
	ex.ExceptionDate = strings.TrimSpace(ex.ExceptionDate)
	ex.CustomRanges = sanitizeTimeRanges(ex.CustomRanges)
	rangesRaw, _ := json.Marshal(ex.CustomRanges)
	now := nowRFC3339()

	var existingID string
	err := r.db.QueryRow(ctx, `SELECT id FROM queue_calendar_exceptions WHERE location_id = ? AND exception_date = ?`, ex.LocationID, ex.ExceptionDate).Scan(&existingID)
	if errors.Is(err, sql.ErrNoRows) {
		if ex.ID == "" {
			ex.ID = "qexc-" + uuid.NewString()[:8]
		}
		ex.CreatedAt = now
		ex.UpdatedAt = now
		_, err = r.db.Exec(ctx, `
			INSERT INTO queue_calendar_exceptions (id, location_id, workspace_id, exception_date, is_closed, custom_ranges_json, note, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			ex.ID, ex.LocationID, ex.WorkspaceID, ex.ExceptionDate, boolToInt(ex.IsClosed), string(rangesRaw), strings.TrimSpace(ex.Note), ex.CreatedAt, ex.UpdatedAt,
		)
		return err
	}
	if err != nil {
		return err
	}
	ex.ID = existingID
	ex.UpdatedAt = now
	_, err = r.db.Exec(ctx, `
		UPDATE queue_calendar_exceptions SET is_closed = ?, custom_ranges_json = ?, note = ?, updated_at = ? WHERE id = ?`,
		boolToInt(ex.IsClosed), string(rangesRaw), strings.TrimSpace(ex.Note), ex.UpdatedAt, existingID,
	)
	return err
}

func (r *Repository) DeleteQueueCalendarException(ctx context.Context, workspaceID, id string) error {
	res, err := r.db.Exec(ctx, `DELETE FROM queue_calendar_exceptions WHERE workspace_id = ? AND id = ?`, workspaceID, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func generateAppointmentRefCode() string {
	const alphabet = "23456789ABCDEFGHJKMNPQRSTUVWXYZ"
	buf := make([]byte, 6)
	_, _ = rand.Read(buf)
	var b strings.Builder
	b.WriteString("BK-")
	for _, x := range buf {
		b.WriteByte(alphabet[int(x)%len(alphabet)])
	}
	return b.String()
}

func randomManageToken() (string, error) {
	buf := make([]byte, 20)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

// ComputeBookingCalendar generates real availability slots per day respecting weekly hours, breaks,
// holidays/exceptions, min notice, max advance window, booking mode, and already booked counts.
func ComputeBookingCalendar(
	cfg *QueueBookingConfig,
	exceptions []QueueCalendarException,
	bookedCounts map[string]int,
	tz string,
	fromDateStr string,
	days int,
	now time.Time,
) []BookingDaySlots {
	loc, err := time.LoadLocation(strings.TrimSpace(tz))
	if err != nil || loc == nil {
		loc = time.UTC
	}
	nowLocal := now.In(loc)
	todayStr := nowLocal.Format("2006-01-02")
	startDate := nowLocal
	if parsed, pErr := time.ParseInLocation("2006-01-02", strings.TrimSpace(fromDateStr), loc); pErr == nil {
		if parsed.After(nowLocal) {
			startDate = parsed
		} else {
			startDate, _ = time.ParseInLocation("2006-01-02", todayStr, loc)
		}
	} else {
		startDate, _ = time.ParseInLocation("2006-01-02", todayStr, loc)
	}
	if days < 1 {
		days = 1
	}
	if days > 60 {
		days = 60
	}

	maxDate := startDate.AddDate(0, 0, cfg.MaxAdvanceDays)
	if advLimit, pErr := time.ParseInLocation("2006-01-02", todayStr, loc); pErr == nil {
		maxDate = advLimit.AddDate(0, 0, cfg.MaxAdvanceDays)
	}

	excMap := make(map[string]QueueCalendarException, len(exceptions))
	for _, ex := range exceptions {
		excMap[ex.ExceptionDate] = ex
	}
	schedMap := make(map[int]WeeklyDaySchedule, 7)
	for _, ds := range normalizeWeeklySchedule(cfg.WeeklySchedule) {
		schedMap[ds.DayOfWeek] = ds
	}

	step := cfg.SlotDurationMin + cfg.BufferMin
	if step < 5 {
		step = 30
	}
	minAllowedAt := nowLocal.Add(time.Duration(cfg.MinNoticeMin) * time.Minute)
	out := make([]BookingDaySlots, 0, days)

	for i := 0; i < days; i++ {
		day := startDate.AddDate(0, 0, i)
		dateStr := day.Format("2006-01-02")
		if day.After(maxDate) {
			out = append(out, BookingDaySlots{Date: dateStr, DayOfWeek: int(day.Weekday()), Open: false, Slots: []BookingSlot{}})
			continue
		}
		dow := int(day.Weekday())
		open := false
		var ranges []BookingTimeRange
		var note string

		if ex, ok := excMap[dateStr]; ok {
			if ex.IsClosed {
				open = false
				note = ex.Note
			} else {
				ranges = ex.CustomRanges
				open = len(ranges) > 0
				note = ex.Note
			}
		} else if ds, ok := schedMap[dow]; ok && ds.Open {
			ranges = ds.Ranges
			open = len(ranges) > 0
		}

		slots := make([]BookingSlot, 0)
		if open {
			for _, rg := range ranges {
				sm, ok1 := parseHHMM(rg.Start)
				em, ok2 := parseHHMM(rg.End)
				if !ok1 || !ok2 {
					continue
				}
				for cur := sm; cur+cfg.SlotDurationMin <= em; cur += step {
					sStr := formatHHMM(cur)
					eStr := formatHHMM(cur + cfg.SlotDurationMin)
					slotTS := time.Date(day.Year(), day.Month(), day.Day(), cur/60, cur%60, 0, 0, loc)
					if slotTS.Before(minAllowedAt) {
						continue
					}
					label := sStr
					if cfg.BookingMode != "exact_time" {
						label = sStr + "–" + eStr
					}
					key := dateStr + "|" + sStr
					booked := bookedCounts[key]
					rem := cfg.MaxBookingsPerSlot - booked
					if rem < 0 {
						rem = 0
					}
					slots = append(slots, BookingSlot{
						Start:     sStr,
						End:       eStr,
						Label:     label,
						Capacity:  cfg.MaxBookingsPerSlot,
						Booked:    booked,
						Remaining: rem,
						Available: rem > 0,
					})
				}
			}
		}
		out = append(out, BookingDaySlots{
			Date:       dateStr,
			DayOfWeek:  dow,
			Open:       open && len(slots) > 0,
			ClosedNote: note,
			Slots:      slots,
		})
	}
	return out
}

func (r *Repository) loadBookingCountsBySlot(ctx context.Context, locationID, fromDate, toDate string) (map[string]int, error) {
	rows, err := r.db.Query(ctx, `
		SELECT appointment_date, slot_start, COUNT(*)
		FROM queue_appointments
		WHERE location_id = ? AND appointment_date >= ? AND appointment_date <= ?
		  AND status IN ('confirmed', 'pending', 'checked_in')
		GROUP BY appointment_date, slot_start`,
		locationID, fromDate, toDate,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	counts := make(map[string]int)
	for rows.Next() {
		var d, s string
		var cnt int
		if err := rows.Scan(&d, &s, &cnt); err != nil {
			return nil, err
		}
		counts[d+"|"+s] = cnt
	}
	return counts, rows.Err()
}

func (r *Repository) GetPublicBookingCalendar(ctx context.Context, slug, fromDate string, days int, now time.Time) (*QueueLocation, *QueueBookingConfig, []QueueService, []BookingDaySlots, error) {
	loc, err := r.GetQueueLocationBySlug(ctx, slug)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	cfg, err := r.getQueueBookingConfigAnyWorkspace(ctx, loc.WorkspaceID, loc.ID)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	services, err := r.ListQueueServices(ctx, loc.ID)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	exceptions, err := r.ListQueueCalendarExceptions(ctx, loc.ID)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	if days < 1 {
		days = 14
	}
	if days > 31 {
		days = 31
	}
	tzLoc, tzErr := time.LoadLocation(loc.Timezone)
	if tzErr != nil || tzLoc == nil {
		tzLoc = time.UTC
	}
	baseDate := strings.TrimSpace(fromDate)
	if _, pErr := time.Parse("2006-01-02", baseDate); pErr != nil {
		baseDate = now.In(tzLoc).Format("2006-01-02")
	}
	startParsed, _ := time.Parse("2006-01-02", baseDate)
	endDate := startParsed.AddDate(0, 0, days+1).Format("2006-01-02")
	counts, err := r.loadBookingCountsBySlot(ctx, loc.ID, baseDate, endDate)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	calendar := ComputeBookingCalendar(cfg, exceptions, counts, loc.Timezone, baseDate, days, now)
	return loc, cfg, services, calendar, nil
}

const appointmentSelect = `
	SELECT a.id, a.location_id, a.service_id, COALESCE(s.code, ''), COALESCE(s.name, ''), COALESCE(s.color, ''),
	       a.workspace_id, a.reference_code, a.manage_token, a.appointment_date, a.slot_start, a.slot_end,
	       a.booking_mode, a.status, a.customer_name, a.customer_email, a.customer_phone, a.customer_note,
	       a.locale, a.source, a.external_ref, a.ticket_id, COALESCE(t.ticket_code, ''), COALESCE(t.public_token, ''),
	       a.checked_in_at, a.cancelled_at, a.created_at, a.updated_at
	FROM queue_appointments a
	LEFT JOIN queue_services s ON s.id = a.service_id
	LEFT JOIN queue_tickets t ON t.id = a.ticket_id`

func scanQueueAppointment(sc interface{ Scan(...any) error }) (*QueueAppointment, error) {
	var a QueueAppointment
	err := sc.Scan(
		&a.ID, &a.LocationID, &a.ServiceID, &a.ServiceCode, &a.ServiceName, &a.ServiceColor,
		&a.WorkspaceID, &a.ReferenceCode, &a.ManageToken, &a.AppointmentDate, &a.SlotStart, &a.SlotEnd,
		&a.BookingMode, &a.Status, &a.CustomerName, &a.CustomerEmail, &a.CustomerPhone, &a.CustomerNote,
		&a.Locale, &a.Source, &a.ExternalRef, &a.TicketID, &a.TicketCode, &a.TicketToken,
		&a.CheckedInAt, &a.CancelledAt, &a.CreatedAt, &a.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	return &a, nil
}

func (r *Repository) CreateQueueAppointment(ctx context.Context, in CreateQueueAppointmentInput) (*QueueAppointment, error) {
	now := in.Now
	if now.IsZero() {
		now = time.Now().UTC()
	}
	tx, err := r.db.SQL.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	locRow := tx.QueryRowContext(ctx, r.db.Rebind(`SELECT `+queueLocationCols+` FROM queue_locations WHERE id = ?`), in.LocationID)
	loc, err := scanQueueLocation(locRow)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}

	cfgRow := tx.QueryRowContext(ctx, r.db.Rebind(`SELECT `+bookingConfigCols+` FROM queue_booking_configs WHERE location_id = ?`), loc.ID)
	cfg, err := scanQueueBookingConfig(cfgRow)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrBookingDisabled
	}
	if err != nil {
		return nil, err
	}
	if !cfg.Enabled {
		return nil, ErrBookingDisabled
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

	// Load exceptions for the target date inside the tx.
	exRows, err := tx.QueryContext(ctx, r.db.Rebind(`
		SELECT id, location_id, workspace_id, exception_date, is_closed, custom_ranges_json, note, created_at, updated_at
		FROM queue_calendar_exceptions WHERE location_id = ? AND exception_date = ?`), loc.ID, in.AppointmentDate)
	if err != nil {
		return nil, err
	}
	var exList []QueueCalendarException
	for exRows.Next() {
		var ex QueueCalendarException
		var closed flexBool
		var rangesRaw string
		if sErr := exRows.Scan(&ex.ID, &ex.LocationID, &ex.WorkspaceID, &ex.ExceptionDate, &closed, &rangesRaw, &ex.Note, &ex.CreatedAt, &ex.UpdatedAt); sErr == nil {
			ex.IsClosed = closed.val
			_ = json.Unmarshal([]byte(rangesRaw), &ex.CustomRanges)
			ex.CustomRanges = sanitizeTimeRanges(ex.CustomRanges)
			exList = append(exList, ex)
		}
	}
	_ = exRows.Close()

	cal := ComputeBookingCalendar(cfg, exList, map[string]int{}, loc.Timezone, in.AppointmentDate, 1, now)
	if len(cal) == 0 || cal[0].Date != strings.TrimSpace(in.AppointmentDate) || !cal[0].Open {
		return nil, ErrSlotUnavailable
	}
	var matchedSlot *BookingSlot
	for i := range cal[0].Slots {
		if cal[0].Slots[i].Start == strings.TrimSpace(in.SlotStart) {
			matchedSlot = &cal[0].Slots[i]
			break
		}
	}
	if matchedSlot == nil {
		return nil, ErrSlotUnavailable
	}

	var currentBooked int
	if err := tx.QueryRowContext(ctx, r.db.Rebind(`
		SELECT COUNT(*) FROM queue_appointments
		WHERE location_id = ? AND appointment_date = ? AND slot_start = ?
		  AND status IN ('confirmed', 'pending', 'checked_in')`),
		loc.ID, in.AppointmentDate, matchedSlot.Start).Scan(&currentBooked); err != nil {
		return nil, err
	}
	if currentBooked >= cfg.MaxBookingsPerSlot {
		return nil, ErrSlotFull
	}

	cleanEmail := strings.ToLower(strings.TrimSpace(in.CustomerEmail))
	cleanPhone := strings.TrimSpace(in.CustomerPhone)
	if cleanEmail != "" {
		var dup int
		_ = tx.QueryRowContext(ctx, r.db.Rebind(`
			SELECT COUNT(*) FROM queue_appointments
			WHERE location_id = ? AND appointment_date = ? AND slot_start = ?
			  AND LOWER(customer_email) = ? AND status IN ('confirmed', 'pending', 'checked_in')`),
			loc.ID, in.AppointmentDate, matchedSlot.Start, cleanEmail).Scan(&dup)
		if dup > 0 {
			return nil, ErrDuplicateBooking
		}
	} else if cleanPhone != "" {
		var dup int
		_ = tx.QueryRowContext(ctx, r.db.Rebind(`
			SELECT COUNT(*) FROM queue_appointments
			WHERE location_id = ? AND appointment_date = ? AND slot_start = ?
			  AND customer_phone = ? AND status IN ('confirmed', 'pending', 'checked_in')`),
			loc.ID, in.AppointmentDate, matchedSlot.Start, cleanPhone).Scan(&dup)
		if dup > 0 {
			return nil, ErrDuplicateBooking
		}
	}

	tok, err := randomManageToken()
	if err != nil {
		return nil, err
	}
	status := "confirmed"
	if !cfg.AutoConfirm {
		status = "pending"
	}
	src := strings.ToLower(strings.TrimSpace(in.Source))
	if src == "" {
		src = "web"
	}
	locale := strings.TrimSpace(in.Locale)
	if locale == "" {
		locale = loc.DefaultLocale
	}
	nowStr := now.UTC().Format(time.RFC3339Nano)
	appt := &QueueAppointment{
		ID:              "qapt-" + uuid.NewString()[:8],
		LocationID:      loc.ID,
		ServiceID:       svc.ID,
		ServiceCode:     svc.Code,
		ServiceName:     svc.Name,
		ServiceColor:    svc.Color,
		WorkspaceID:     loc.WorkspaceID,
		ReferenceCode:   generateAppointmentRefCode(),
		ManageToken:     tok,
		AppointmentDate: in.AppointmentDate,
		SlotStart:       matchedSlot.Start,
		SlotEnd:         matchedSlot.End,
		BookingMode:     cfg.BookingMode,
		Status:          status,
		CustomerName:    strings.TrimSpace(in.CustomerName),
		CustomerEmail:   cleanEmail,
		CustomerPhone:   cleanPhone,
		CustomerNote:    strings.TrimSpace(in.CustomerNote),
		Locale:          locale,
		Source:          src,
		ExternalRef:     strings.TrimSpace(in.ExternalRef),
		CreatedAt:       nowStr,
		UpdatedAt:       nowStr,
	}

	if _, err := tx.ExecContext(ctx, r.db.Rebind(`
		INSERT INTO queue_appointments (
			id, location_id, service_id, workspace_id, reference_code, manage_token,
			appointment_date, slot_start, slot_end, booking_mode, status,
			customer_name, customer_email, customer_phone, customer_note, locale,
			source, external_ref, ticket_id, checked_in_at, cancelled_at, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, '', '', '', ?, ?)`),
		appt.ID, appt.LocationID, appt.ServiceID, appt.WorkspaceID, appt.ReferenceCode, appt.ManageToken,
		appt.AppointmentDate, appt.SlotStart, appt.SlotEnd, appt.BookingMode, appt.Status,
		appt.CustomerName, appt.CustomerEmail, appt.CustomerPhone, appt.CustomerNote, appt.Locale,
		appt.Source, appt.ExternalRef, appt.CreatedAt, appt.UpdatedAt,
	); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return appt, nil
}

func (r *Repository) GetQueueAppointment(ctx context.Context, workspaceID, id string) (*QueueAppointment, error) {
	row := r.db.QueryRow(ctx, appointmentSelect+` WHERE a.workspace_id = ? AND a.id = ?`, workspaceID, id)
	a, err := scanQueueAppointment(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return a, err
}

func (r *Repository) GetQueueAppointmentByManageToken(ctx context.Context, token string) (*QueueAppointment, error) {
	row := r.db.QueryRow(ctx, appointmentSelect+` WHERE a.manage_token = ?`, strings.TrimSpace(token))
	a, err := scanQueueAppointment(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return a, err
}

func (r *Repository) ListQueueAppointments(ctx context.Context, workspaceID, locationID, dateFrom, dateTo, status, serviceID string) ([]QueueAppointment, error) {
	query := appointmentSelect + ` WHERE a.workspace_id = ? AND a.location_id = ?`
	args := []any{workspaceID, locationID}
	if df := strings.TrimSpace(dateFrom); df != "" {
		query += ` AND a.appointment_date >= ?`
		args = append(args, df)
	}
	if dt := strings.TrimSpace(dateTo); dt != "" {
		query += ` AND a.appointment_date <= ?`
		args = append(args, dt)
	}
	if st := strings.TrimSpace(status); st != "" && st != "all" {
		query += ` AND a.status = ?`
		args = append(args, st)
	}
	if sv := strings.TrimSpace(serviceID); sv != "" {
		query += ` AND a.service_id = ?`
		args = append(args, sv)
	}
	query += ` ORDER BY a.appointment_date ASC, a.slot_start ASC, a.created_at ASC`

	rows, err := r.db.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]QueueAppointment, 0)
	for rows.Next() {
		a, err := scanQueueAppointment(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *a)
	}
	return out, rows.Err()
}

func (r *Repository) CancelQueueAppointmentByToken(ctx context.Context, manageToken string) (*QueueAppointment, error) {
	appt, err := r.GetQueueAppointmentByManageToken(ctx, manageToken)
	if err != nil {
		return nil, err
	}
	if appt.Status == "checked_in" {
		return nil, ErrAppointmentInvalidState
	}
	nowStr := nowRFC3339()
	if _, err := r.db.Exec(ctx, `
		UPDATE queue_appointments SET status = 'cancelled', cancelled_at = ?, updated_at = ? WHERE id = ?`,
		nowStr, nowStr, appt.ID); err != nil {
		return nil, err
	}
	return r.GetQueueAppointmentByManageToken(ctx, manageToken)
}

func (r *Repository) RescheduleQueueAppointmentByToken(ctx context.Context, manageToken, newDate, newSlotStart string, now time.Time) (*QueueAppointment, error) {
	if now.IsZero() {
		now = time.Now().UTC()
	}
	tx, err := r.db.SQL.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	row := tx.QueryRowContext(ctx, r.db.Rebind(appointmentSelect+` WHERE a.manage_token = ?`), strings.TrimSpace(manageToken))
	appt, err := scanQueueAppointment(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if appt.Status != "confirmed" && appt.Status != "pending" {
		return nil, ErrAppointmentInvalidState
	}

	locRow := tx.QueryRowContext(ctx, r.db.Rebind(`SELECT `+queueLocationCols+` FROM queue_locations WHERE id = ?`), appt.LocationID)
	loc, err := scanQueueLocation(locRow)
	if err != nil {
		return nil, err
	}
	cfgRow := tx.QueryRowContext(ctx, r.db.Rebind(`SELECT `+bookingConfigCols+` FROM queue_booking_configs WHERE location_id = ?`), loc.ID)
	cfg, err := scanQueueBookingConfig(cfgRow)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrBookingDisabled
	}
	if err != nil {
		return nil, err
	}
	if !cfg.Enabled {
		return nil, ErrBookingDisabled
	}

	exRows, err := tx.QueryContext(ctx, r.db.Rebind(`
		SELECT id, location_id, workspace_id, exception_date, is_closed, custom_ranges_json, note, created_at, updated_at
		FROM queue_calendar_exceptions WHERE location_id = ? AND exception_date = ?`), loc.ID, newDate)
	if err != nil {
		return nil, err
	}
	var exList []QueueCalendarException
	for exRows.Next() {
		var ex QueueCalendarException
		var closed flexBool
		var rangesRaw string
		if sErr := exRows.Scan(&ex.ID, &ex.LocationID, &ex.WorkspaceID, &ex.ExceptionDate, &closed, &rangesRaw, &ex.Note, &ex.CreatedAt, &ex.UpdatedAt); sErr == nil {
			ex.IsClosed = closed.val
			_ = json.Unmarshal([]byte(rangesRaw), &ex.CustomRanges)
			ex.CustomRanges = sanitizeTimeRanges(ex.CustomRanges)
			exList = append(exList, ex)
		}
	}
	_ = exRows.Close()

	cal := ComputeBookingCalendar(cfg, exList, map[string]int{}, loc.Timezone, newDate, 1, now)
	if len(cal) == 0 || cal[0].Date != strings.TrimSpace(newDate) || !cal[0].Open {
		return nil, ErrSlotUnavailable
	}
	var target *BookingSlot
	for i := range cal[0].Slots {
		if cal[0].Slots[i].Start == strings.TrimSpace(newSlotStart) {
			target = &cal[0].Slots[i]
			break
		}
	}
	if target == nil {
		return nil, ErrSlotUnavailable
	}

	var currentBooked int
	if err := tx.QueryRowContext(ctx, r.db.Rebind(`
		SELECT COUNT(*) FROM queue_appointments
		WHERE location_id = ? AND appointment_date = ? AND slot_start = ? AND id <> ?
		  AND status IN ('confirmed', 'pending', 'checked_in')`),
		loc.ID, newDate, target.Start, appt.ID).Scan(&currentBooked); err != nil {
		return nil, err
	}
	if currentBooked >= cfg.MaxBookingsPerSlot {
		return nil, ErrSlotFull
	}

	nowStr := now.UTC().Format(time.RFC3339Nano)
	if _, err := tx.ExecContext(ctx, r.db.Rebind(`
		UPDATE queue_appointments SET appointment_date = ?, slot_start = ?, slot_end = ?, updated_at = ? WHERE id = ?`),
		newDate, target.Start, target.End, nowStr, appt.ID); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return r.GetQueueAppointmentByManageToken(ctx, manageToken)
}

func (r *Repository) UpdateQueueAppointmentStatus(ctx context.Context, workspaceID, id, status string) (*QueueAppointment, error) {
	norm := strings.ToLower(strings.TrimSpace(status))
	switch norm {
	case "confirmed", "pending", "cancelled", "no_show":
	default:
		return nil, ErrAppointmentInvalidState
	}
	nowStr := nowRFC3339()
	cancelledAt := ""
	if norm == "cancelled" {
		cancelledAt = nowStr
	}
	res, err := r.db.Exec(ctx, `
		UPDATE queue_appointments SET status = ?, cancelled_at = CASE WHEN ? <> '' THEN ? ELSE cancelled_at END, updated_at = ?
		WHERE workspace_id = ? AND id = ?`,
		norm, cancelledAt, cancelledAt, nowStr, workspaceID, id,
	)
	if err != nil {
		return nil, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil, ErrNotFound
	}
	return r.GetQueueAppointment(ctx, workspaceID, id)
}

// CheckInQueueAppointment atomically converts a confirmed appointment into a prioritized live queue_ticket.
func (r *Repository) CheckInQueueAppointment(ctx context.Context, workspaceID, idOrToken string, byManageToken, allowOutsideWindow bool, now time.Time) (*QueueAppointment, *QueueTicketStatus, error) {
	if now.IsZero() {
		now = time.Now().UTC()
	}
	tx, err := r.db.SQL.BeginTx(ctx, nil)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = tx.Rollback() }()

	var query string
	var args []any
	if byManageToken {
		query = appointmentSelect + ` WHERE a.manage_token = ?`
		args = []any{strings.TrimSpace(idOrToken)}
	} else {
		query = appointmentSelect + ` WHERE a.workspace_id = ? AND a.id = ?`
		args = []any{workspaceID, idOrToken}
	}
	row := tx.QueryRowContext(ctx, r.db.Rebind(query), args...)
	appt, err := scanQueueAppointment(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil, ErrNotFound
	}
	if err != nil {
		return nil, nil, err
	}
	if appt.Status != "confirmed" && appt.Status != "pending" {
		return nil, nil, ErrAppointmentInvalidState
	}

	locRow := tx.QueryRowContext(ctx, r.db.Rebind(`SELECT `+queueLocationCols+` FROM queue_locations WHERE id = ?`), appt.LocationID)
	loc, err := scanQueueLocation(locRow)
	if err != nil {
		return nil, nil, err
	}
	if !allowOutsideWindow {
		cfgRow := tx.QueryRowContext(ctx, r.db.Rebind(`SELECT `+bookingConfigCols+` FROM queue_booking_configs WHERE location_id = ?`), loc.ID)
		cfg, cfgErr := scanQueueBookingConfig(cfgRow)
		if cfgErr == nil {
			tzLoc, tzErr := time.LoadLocation(loc.Timezone)
			if tzErr != nil || tzLoc == nil {
				tzLoc = time.UTC
			}
			slotStartTS, pErr1 := time.ParseInLocation("2006-01-02 15:04", appt.AppointmentDate+" "+appt.SlotStart, tzLoc)
			slotEndTS, pErr2 := time.ParseInLocation("2006-01-02 15:04", appt.AppointmentDate+" "+appt.SlotEnd, tzLoc)
			if pErr1 == nil && pErr2 == nil {
				winStart := slotStartTS.Add(-time.Duration(cfg.CheckinWindowBeforeMin) * time.Minute)
				winEnd := slotEndTS.Add(time.Duration(cfg.CheckinWindowAfterMin) * time.Minute)
				nowLocal := now.In(tzLoc)
				if nowLocal.Before(winStart) || nowLocal.After(winEnd) {
					return nil, nil, ErrCheckInOutsideWindow
				}
			}
		}
	}

	var svcPriority int
	_ = tx.QueryRowContext(ctx, r.db.Rebind(`SELECT priority_weight FROM queue_services WHERE id = ?`), appt.ServiceID).Scan(&svcPriority)
	note := "Ref " + appt.ReferenceCode + " · " + appt.SlotStart
	if appt.CustomerNote != "" {
		note += " · " + appt.CustomerNote
	}
	issued, err := r.issueQueueTicketInTx(ctx, tx, now, IssueQueueTicketInput{
		LocationID:   appt.LocationID,
		ServiceID:    appt.ServiceID,
		CustomerName: appt.CustomerName,
		CustomerNote: note,
		Locale:       appt.Locale,
		Priority:     svcPriority + 10,
		Manual:       true,
	})
	if err != nil {
		return nil, nil, err
	}

	nowStr := now.UTC().Format(time.RFC3339Nano)
	if _, err := tx.ExecContext(ctx, r.db.Rebind(`
		UPDATE queue_appointments
		SET status = 'checked_in', ticket_id = ?, checked_in_at = ?, updated_at = ?
		WHERE id = ?`),
		issued.Ticket.ID, nowStr, nowStr, appt.ID); err != nil {
		return nil, nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, nil, err
	}

	appt.Status = "checked_in"
	appt.TicketID = issued.Ticket.ID
	appt.TicketCode = issued.Ticket.TicketCode
	appt.TicketToken = issued.Ticket.PublicToken
	appt.CheckedInAt = nowStr
	appt.UpdatedAt = nowStr
	return appt, issued, nil
}
