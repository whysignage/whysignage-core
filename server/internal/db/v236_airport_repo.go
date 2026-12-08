package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"

	"github.com/google/uuid"
)

type AirportFlight struct {
	ID            string `json:"id"`
	BoardID       string `json:"board_id,omitempty"`
	Direction     string `json:"direction"` // departures | arrivals
	FlightNumber  string `json:"flight_number"`
	Airline       string `json:"airline"`
	City          string `json:"city"`
	AirportCode   string `json:"airport_code"`
	ScheduledTime string `json:"scheduled_time"` // HH:MM
	EstimatedTime string `json:"estimated_time"` // HH:MM
	Terminal      string `json:"terminal"`
	Gate          string `json:"gate"`
	Status        string `json:"status"` // ON TIME | BOARDING | DELAYED | LANDED | DEPARTED | CANCELLED
	DelayMinutes  int    `json:"delay_minutes"`
	Notes         string `json:"notes"`
	Manual        bool   `json:"manual"`
	Active        bool   `json:"active"`
}

type AirportSnapshot struct {
	Provider    string          `json:"provider"`
	Attribution string          `json:"attribution"`
	FetchedAt   string          `json:"fetched_at"`
	Flights     []AirportFlight `json:"flights"`
}

type AirportBoard struct {
	ID                string           `json:"id"`
	WorkspaceID       string           `json:"workspace_id"`
	Slug              string           `json:"slug"`
	Name              string           `json:"name"`
	AirportIATA       string           `json:"airport_iata"`
	AirportICAO       string           `json:"airport_icao"`
	AirportName       string           `json:"airport_name"`
	Timezone          string           `json:"timezone"`
	Direction         string           `json:"direction"` // both | departures | arrivals
	Provider          string           `json:"provider"`  // demo | avinor | custom_feed | aerodatabox | aviationstack | flightaware | airlabs | schiphol
	APIKey            string           `json:"api_key,omitempty"`
	CustomFeedURL     string           `json:"custom_feed_url"`
	DisplayStyle      string           `json:"display_style"` // splitflap | modern-fids | hotel-concierge | compact
	Theme             string           `json:"theme"`         // solari-classic | solari-amber | midnight-terminal | daylight-concierge
	AccentColor       string           `json:"accent_color"`
	BackgroundColor   string           `json:"background_color"`
	HotelName         string           `json:"hotel_name"`
	HotelTransferNote string           `json:"hotel_transfer_note"`
	DefaultLocale     string           `json:"default_locale"`
	MaxRows           int              `json:"max_rows"`
	RotationSec       int              `json:"rotation_sec"`
	EnableFlapSound   bool             `json:"enable_flap_sound"`
	Columns           []string         `json:"columns"`
	CacheTTLSec       int              `json:"cache_ttl_sec"`
	CachedSnapshot    *AirportSnapshot `json:"cached_snapshot,omitempty"`
	LastFetchedAt     string           `json:"last_fetched_at"`
	LastError         string           `json:"last_error"`
	CreatedAt         string           `json:"created_at"`
	UpdatedAt         string           `json:"updated_at"`
}

func normalizeAirportProvider(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "avinor", "custom_feed", "aerodatabox", "aviationstack", "flightaware", "airlabs", "schiphol":
		return strings.ToLower(strings.TrimSpace(raw))
	default:
		return "demo"
	}
}

func normalizeAirportStyle(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "modern-fids", "hotel-concierge", "compact":
		return strings.ToLower(strings.TrimSpace(raw))
	default:
		return "splitflap"
	}
}

func normalizeAirportDirection(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "departures", "arrivals":
		return strings.ToLower(strings.TrimSpace(raw))
	default:
		return "both"
	}
}

func scanAirportBoard(sc interface{ Scan(...any) error }) (*AirportBoard, error) {
	var b AirportBoard
	var flapSound flexBool
	var colsRaw, snapRaw string
	if err := sc.Scan(
		&b.ID, &b.WorkspaceID, &b.Slug, &b.Name, &b.AirportIATA, &b.AirportICAO, &b.AirportName,
		&b.Timezone, &b.Direction, &b.Provider, &b.APIKey, &b.CustomFeedURL,
		&b.DisplayStyle, &b.Theme, &b.AccentColor, &b.BackgroundColor,
		&b.HotelName, &b.HotelTransferNote, &b.DefaultLocale, &b.MaxRows, &b.RotationSec,
		&flapSound, &colsRaw, &b.CacheTTLSec, &snapRaw, &b.LastFetchedAt, &b.LastError,
		&b.CreatedAt, &b.UpdatedAt,
	); err != nil {
		return nil, menuMapErr(err)
	}
	b.EnableFlapSound = flapSound.val
	b.Columns = []string{"time", "flight", "airline", "city", "gate", "status"}
	_ = json.Unmarshal([]byte(colsRaw), &b.Columns)
	if len(b.Columns) == 0 {
		b.Columns = []string{"time", "flight", "airline", "city", "gate", "status"}
	}
	if strings.TrimSpace(snapRaw) != "" && strings.TrimSpace(snapRaw) != "{}" {
		var snap AirportSnapshot
		if json.Unmarshal([]byte(snapRaw), &snap) == nil && snap.Provider != "" {
			b.CachedSnapshot = &snap
		}
	}
	return &b, nil
}

const airportBoardCols = `id, workspace_id, slug, name, airport_iata, airport_icao, airport_name, timezone, direction, provider, api_key, custom_feed_url, display_style, theme, accent_color, background_color, hotel_name, hotel_transfer_note, default_locale, max_rows, rotation_sec, enable_flap_sound, columns_json, cache_ttl_sec, cached_snapshot_json, last_fetched_at, last_error, created_at, updated_at`

func (r *Repository) ensureUniqueAirportSlug(ctx context.Context, requested, excludeID string) (string, error) {
	base := NormalizeQueueSlug(requested)
	if base == "" {
		base = "fids-" + uuid.NewString()[:6]
	}
	cand := base
	for i := 2; i < 100; i++ {
		var existing string
		err := r.db.QueryRow(ctx, `SELECT id FROM airport_boards WHERE slug = ?`, cand).Scan(&existing)
		if errors.Is(err, sql.ErrNoRows) || existing == excludeID {
			return cand, nil
		}
		if err != nil {
			return "", err
		}
		cand = base + "-" + string(rune('a'+i%25))
	}
	return base + "-" + uuid.NewString()[:4], nil
}

func (r *Repository) CreateAirportBoard(ctx context.Context, b *AirportBoard) error {
	if b == nil || strings.TrimSpace(b.AirportIATA) == "" {
		return errors.New("airport_iata is required")
	}
	b.AirportIATA = strings.ToUpper(strings.TrimSpace(b.AirportIATA))
	b.AirportICAO = strings.ToUpper(strings.TrimSpace(b.AirportICAO))
	if strings.TrimSpace(b.Name) == "" {
		b.Name = b.AirportIATA + " FIDS"
	}
	slugSrc := b.Slug
	if strings.TrimSpace(slugSrc) == "" {
		slugSrc = b.Name
	}
	slug, err := r.ensureUniqueAirportSlug(ctx, slugSrc, b.ID)
	if err != nil {
		return err
	}
	now := nowRFC3339()
	if b.ID == "" {
		b.ID = uuid.NewString()
	}
	b.Slug = slug
	b.Direction = normalizeAirportDirection(b.Direction)
	b.Provider = normalizeAirportProvider(b.Provider)
	b.DisplayStyle = normalizeAirportStyle(b.DisplayStyle)
	if strings.TrimSpace(b.Theme) == "" {
		b.Theme = "solari-classic"
	}
	if strings.TrimSpace(b.AccentColor) == "" {
		b.AccentColor = "#f59e0b"
	}
	if strings.TrimSpace(b.BackgroundColor) == "" {
		b.BackgroundColor = "#090b0f"
	}
	if strings.TrimSpace(b.Timezone) == "" {
		b.Timezone = "Europe/Rome"
	}
	if strings.TrimSpace(b.DefaultLocale) == "" {
		b.DefaultLocale = "it"
	}
	if b.MaxRows < 4 {
		b.MaxRows = 10
	}
	if b.RotationSec < 5 {
		b.RotationSec = 15
	}
	if b.CacheTTLSec < 60 {
		b.CacheTTLSec = 300
	}
	if len(b.Columns) == 0 {
		b.Columns = []string{"time", "flight", "airline", "city", "gate", "status"}
	}
	b.CreatedAt = now
	b.UpdatedAt = now
	colsRaw, _ := json.Marshal(b.Columns)

	_, err = r.db.Exec(ctx, `
		INSERT INTO airport_boards (
			id, workspace_id, slug, name, airport_iata, airport_icao, airport_name, timezone,
			direction, provider, api_key, custom_feed_url, display_style, theme, accent_color,
			background_color, hotel_name, hotel_transfer_note, default_locale, max_rows,
			rotation_sec, enable_flap_sound, columns_json, cache_ttl_sec, cached_snapshot_json,
			last_fetched_at, last_error, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, '{}', '', '', ?, ?)`,
		b.ID, b.WorkspaceID, b.Slug, strings.TrimSpace(b.Name), b.AirportIATA, b.AirportICAO,
		b.AirportName, b.Timezone, b.Direction, b.Provider, b.APIKey, b.CustomFeedURL,
		b.DisplayStyle, b.Theme, b.AccentColor, b.BackgroundColor, b.HotelName,
		b.HotelTransferNote, b.DefaultLocale, b.MaxRows, b.RotationSec,
		boolToInt(b.EnableFlapSound), string(colsRaw), b.CacheTTLSec, b.CreatedAt, b.UpdatedAt,
	)
	return menuMapErr(err)
}

func (r *Repository) ListAirportBoards(ctx context.Context, workspaceID string) ([]AirportBoard, error) {
	rows, err := r.db.Query(ctx, `SELECT `+airportBoardCols+` FROM airport_boards WHERE workspace_id = ? ORDER BY created_at DESC`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AirportBoard{}
	for rows.Next() {
		b, err := scanAirportBoard(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *b)
	}
	return out, rows.Err()
}

func (r *Repository) GetAirportBoard(ctx context.Context, id string) (*AirportBoard, error) {
	return scanAirportBoard(r.db.QueryRow(ctx, `SELECT `+airportBoardCols+` FROM airport_boards WHERE id = ?`, id))
}

func (r *Repository) GetAirportBoardBySlug(ctx context.Context, slug string) (*AirportBoard, error) {
	return scanAirportBoard(r.db.QueryRow(ctx, `SELECT `+airportBoardCols+` FROM airport_boards WHERE slug = ?`, NormalizeQueueSlug(slug)))
}

func (r *Repository) UpdateAirportBoard(ctx context.Context, b *AirportBoard) error {
	b.AirportIATA = strings.ToUpper(strings.TrimSpace(b.AirportIATA))
	b.AirportICAO = strings.ToUpper(strings.TrimSpace(b.AirportICAO))
	b.Direction = normalizeAirportDirection(b.Direction)
	b.Provider = normalizeAirportProvider(b.Provider)
	b.DisplayStyle = normalizeAirportStyle(b.DisplayStyle)
	if b.MaxRows < 4 {
		b.MaxRows = 10
	}
	if b.RotationSec < 5 {
		b.RotationSec = 15
	}
	if b.CacheTTLSec < 60 {
		b.CacheTTLSec = 300
	}
	if len(b.Columns) == 0 {
		b.Columns = []string{"time", "flight", "airline", "city", "gate", "status"}
	}
	b.UpdatedAt = nowRFC3339()
	colsRaw, _ := json.Marshal(b.Columns)
	res, err := r.db.Exec(ctx, `
		UPDATE airport_boards SET
			name=?, airport_iata=?, airport_icao=?, airport_name=?, timezone=?, direction=?,
			provider=?, api_key=?, custom_feed_url=?, display_style=?, theme=?, accent_color=?,
			background_color=?, hotel_name=?, hotel_transfer_note=?, default_locale=?,
			max_rows=?, rotation_sec=?, enable_flap_sound=?, columns_json=?, cache_ttl_sec=?, updated_at=?
		WHERE id=? AND workspace_id=?`,
		strings.TrimSpace(b.Name), b.AirportIATA, b.AirportICAO, b.AirportName, b.Timezone, b.Direction,
		b.Provider, b.APIKey, b.CustomFeedURL, b.DisplayStyle, b.Theme, b.AccentColor,
		b.BackgroundColor, b.HotelName, b.HotelTransferNote, b.DefaultLocale,
		b.MaxRows, b.RotationSec, boolToInt(b.EnableFlapSound), string(colsRaw), b.CacheTTLSec,
		b.UpdatedAt, b.ID, b.WorkspaceID,
	)
	if err != nil {
		return menuMapErr(err)
	}
	return menuCheckAffected(res)
}

func (r *Repository) SaveAirportSnapshot(ctx context.Context, id string, snap *AirportSnapshot, fetchErr string) error {
	now := nowRFC3339()
	if snap != nil {
		raw, _ := json.Marshal(snap)
		_, err := r.db.Exec(ctx, `UPDATE airport_boards SET cached_snapshot_json=?, last_fetched_at=?, last_error=?, updated_at=? WHERE id=?`,
			string(raw), snap.FetchedAt, fetchErr, now, id)
		return err
	}
	_, err := r.db.Exec(ctx, `UPDATE airport_boards SET last_error=?, updated_at=? WHERE id=?`, fetchErr, now, id)
	return err
}

func (r *Repository) DeleteAirportBoard(ctx context.Context, id, workspaceID string) error {
	res, err := r.db.Exec(ctx, `DELETE FROM airport_boards WHERE id=? AND workspace_id=?`, id, workspaceID)
	if err != nil {
		return err
	}
	return menuCheckAffected(res)
}

func (r *Repository) CreateAirportManualFlight(ctx context.Context, workspaceID string, f *AirportFlight) error {
	if f == nil || strings.TrimSpace(f.FlightNumber) == "" || strings.TrimSpace(f.City) == "" {
		return errors.New("flight_number and city are required")
	}
	now := nowRFC3339()
	if f.ID == "" {
		f.ID = uuid.NewString()
	}
	f.Manual = true
	f.Direction = normalizeAirportDirection(f.Direction)
	if f.Direction == "both" {
		f.Direction = "departures"
	}
	f.FlightNumber = strings.ToUpper(strings.TrimSpace(f.FlightNumber))
	_, err := r.db.Exec(ctx, `
		INSERT INTO airport_manual_flights (
			id, board_id, workspace_id, direction, flight_number, airline, city,
			airport_code, scheduled_time, estimated_time, terminal, gate, status,
			delay_minutes, notes, active, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		f.ID, f.BoardID, workspaceID, f.Direction, f.FlightNumber, f.Airline, strings.TrimSpace(f.City),
		strings.ToUpper(strings.TrimSpace(f.AirportCode)), f.ScheduledTime, f.EstimatedTime,
		f.Terminal, f.Gate, strings.ToUpper(strings.TrimSpace(f.Status)), f.DelayMinutes,
		f.Notes, boolToInt(f.Active), now, now,
	)
	return menuMapErr(err)
}

func (r *Repository) ListAirportManualFlights(ctx context.Context, boardID string) ([]AirportFlight, error) {
	rows, err := r.db.Query(ctx, `
		SELECT id, board_id, direction, flight_number, airline, city, airport_code,
			scheduled_time, estimated_time, terminal, gate, status, delay_minutes, notes, active
		FROM airport_manual_flights WHERE board_id = ? ORDER BY scheduled_time ASC`, boardID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AirportFlight{}
	for rows.Next() {
		var f AirportFlight
		var active flexBool
		if err := rows.Scan(
			&f.ID, &f.BoardID, &f.Direction, &f.FlightNumber, &f.Airline, &f.City,
			&f.AirportCode, &f.ScheduledTime, &f.EstimatedTime, &f.Terminal, &f.Gate,
			&f.Status, &f.DelayMinutes, &f.Notes, &active,
		); err != nil {
			return nil, err
		}
		f.Active = active.val
		f.Manual = true
		out = append(out, f)
	}
	return out, rows.Err()
}

func (r *Repository) DeleteAirportManualFlight(ctx context.Context, id, workspaceID string) error {
	res, err := r.db.Exec(ctx, `DELETE FROM airport_manual_flights WHERE id=? AND workspace_id=?`, id, workspaceID)
	if err != nil {
		return err
	}
	return menuCheckAffected(res)
}
