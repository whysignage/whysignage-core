package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
)

var (
	ErrMenuClosed          = errors.New("menu venue is closed")
	ErrMenuOrderingOff     = errors.New("table ordering is disabled for this menu")
	ErrMenuEmptyOrder      = errors.New("order must contain at least one item")
	ErrMenuItemUnavailable = errors.New("menu item is currently unavailable")
	ErrMenuInvalidPromo    = errors.New("invalid or ineligible promotion code")
	ErrMenuInvalidStatus   = errors.New("invalid menu order status")
)

type MenuLocalizedText struct {
	Name        string `json:"name,omitempty"`
	Description string `json:"description,omitempty"`
}

type MenuVenue struct {
	ID                 string `json:"id"`
	WorkspaceID        string `json:"workspace_id"`
	Slug               string `json:"slug"`
	Name               string `json:"name"`
	Tagline            string `json:"tagline"`
	Description        string `json:"description"`
	Timezone           string `json:"timezone"`
	Currency           string `json:"currency"`
	DefaultLocale      string `json:"default_locale"`
	Status             string `json:"status"` // open | paused | closed
	OrderingEnabled    bool   `json:"ordering_enabled"`
	RequireTableCode   bool   `json:"require_table_code"`
	PublicBaseURL      string `json:"public_base_url"`
	WebsiteURL         string `json:"website_url"`
	Theme              string `json:"theme"` // dark | light
	AccentColor        string `json:"accent_color"`
	LogoMediaID        string `json:"logo_media_id"`
	CoverMediaID       string `json:"cover_media_id"`
	ServiceChargeCents int    `json:"service_charge_cents"`
	TaxIncluded        bool   `json:"tax_included"`
	WelcomeMessage     string `json:"welcome_message"`
	BoardFooter        string `json:"board_footer"`
	OrderQRMode        string `json:"order_qr_mode"`
	OrderQRTTLSec      int    `json:"order_qr_ttl_sec"`
	OrderSessionTTLSec int    `json:"order_session_ttl_sec"`
	StaticAccessToken  string `json:"static_access_token"`
	CreatedAt          string `json:"created_at"`
	UpdatedAt          string `json:"updated_at"`
}

type MenuCategory struct {
	ID           string                       `json:"id"`
	VenueID      string                       `json:"venue_id"`
	WorkspaceID  string                       `json:"workspace_id"`
	Name         string                       `json:"name"`
	Description  string                       `json:"description"`
	Icon         string                       `json:"icon"`
	SortOrder    int                          `json:"sort_order"`
	Visible      bool                         `json:"visible"`
	Translations map[string]MenuLocalizedText `json:"translations"`
	CreatedAt    string                       `json:"created_at"`
	UpdatedAt    string                       `json:"updated_at"`
}

type MenuItem struct {
	ID              string                       `json:"id"`
	VenueID         string                       `json:"venue_id"`
	CategoryID      string                       `json:"category_id"`
	WorkspaceID     string                       `json:"workspace_id"`
	SKU             string                       `json:"sku"`
	Name            string                       `json:"name"`
	Description     string                       `json:"description"`
	PriceCents      int                          `json:"price_cents"`
	PromoPriceCents int                          `json:"promo_price_cents"`
	PromoLabel      string                       `json:"promo_label"`
	ImageMediaID    string                       `json:"image_media_id"`
	ImageURL        string                       `json:"image_url"`
	Featured        bool                         `json:"featured"`
	Available       bool                         `json:"available"`
	Calories        int                          `json:"calories"`
	PrepMinutes     int                          `json:"prep_minutes"`
	Allergens       []string                     `json:"allergens"`
	DietaryTags     []string                     `json:"dietary_tags"`
	Translations    map[string]MenuLocalizedText `json:"translations"`
	SortOrder       int                          `json:"sort_order"`
	CreatedAt       string                       `json:"created_at"`
	UpdatedAt       string                       `json:"updated_at"`
}

type MenuTable struct {
	ID          string `json:"id"`
	VenueID     string `json:"venue_id"`
	WorkspaceID string `json:"workspace_id"`
	Code        string `json:"code"`
	Name        string `json:"name"`
	Area        string `json:"area"`
	Seats       int    `json:"seats"`
	Active      bool   `json:"active"`
	CreatedAt   string `json:"created_at"`
	UpdatedAt   string `json:"updated_at"`
}

type MenuPromotion struct {
	ID               string   `json:"id"`
	VenueID          string   `json:"venue_id"`
	WorkspaceID      string   `json:"workspace_id"`
	Name             string   `json:"name"`
	Description      string   `json:"description"`
	BadgeText        string   `json:"badge_text"`
	PromoCode        string   `json:"promo_code"`
	DiscountType     string   `json:"discount_type"` // percent | fixed
	DiscountValue    int      `json:"discount_value"`
	AppliesTo        string   `json:"applies_to"` // all | category | item
	TargetIDs        []string `json:"target_ids"`
	MinOrderCents    int      `json:"min_order_cents"`
	HighlightOnBoard bool     `json:"highlight_on_board"`
	Active           bool     `json:"active"`
	StartsAt         string   `json:"starts_at"`
	EndsAt           string   `json:"ends_at"`
	CreatedAt        string   `json:"created_at"`
	UpdatedAt        string   `json:"updated_at"`
}

type MenuOrderItem struct {
	ID                 string `json:"id"`
	OrderID            string `json:"order_id"`
	VenueID            string `json:"venue_id"`
	WorkspaceID        string `json:"workspace_id"`
	ItemID             string `json:"item_id"`
	ItemName           string `json:"item_name"`
	UnitPriceCents     int    `json:"unit_price_cents"`
	OriginalPriceCents int    `json:"original_price_cents"`
	Quantity           int    `json:"quantity"`
	DeliveredQty       int    `json:"delivered_qty"`
	Notes              string `json:"notes"`
	DeliveredAt        string `json:"delivered_at,omitempty"`
	CreatedAt          string `json:"created_at"`
	UpdatedAt          string `json:"updated_at"`
}

type MenuOrder struct {
	ID                 string          `json:"id"`
	VenueID            string          `json:"venue_id"`
	WorkspaceID        string          `json:"workspace_id"`
	OrderDate          string          `json:"order_date"`
	SeqNumber          int             `json:"seq_number"`
	OrderCode          string          `json:"order_code"`
	PublicToken        string          `json:"public_token"`
	TableID            string          `json:"table_id"`
	TableCode          string          `json:"table_code"`
	CustomerName       string          `json:"customer_name"`
	CustomerNotes      string          `json:"customer_notes"`
	Locale             string          `json:"locale"`
	Status             string          `json:"status"` // pending | confirmed | preparing | ready | served | paid | cancelled
	PromoCodeUsed      string          `json:"promo_code_used"`
	DiscountID         string          `json:"discount_id"`
	DiscountLabel      string          `json:"discount_label"`
	SubtotalCents      int             `json:"subtotal_cents"`
	DiscountCents      int             `json:"discount_cents"`
	ServiceChargeCents int             `json:"service_charge_cents"`
	TotalCents         int             `json:"total_cents"`
	PaymentStatus      string          `json:"payment_status"` // unpaid | paid
	Items              []MenuOrderItem `json:"items"`
	CreatedAt          string          `json:"created_at"`
	UpdatedAt          string          `json:"updated_at"`
	ServedAt           string          `json:"served_at,omitempty"`
	PaidAt             string          `json:"paid_at,omitempty"`
}

type MenuVenueStats struct {
	OrderDate      string `json:"order_date"`
	PendingCount   int    `json:"pending_count"`
	PreparingCount int    `json:"preparing_count"`
	ReadyCount     int    `json:"ready_count"`
	ServedCount    int    `json:"served_count"`
	PaidCount      int    `json:"paid_count"`
	TotalOrders    int    `json:"total_orders"`
	NetRevenue     int    `json:"net_revenue_cents"`
	FeaturedCount  int    `json:"featured_count"`
	ActivePromos   int    `json:"active_promos"`
}

type MenuVenueDetail struct {
	Venue      MenuVenue       `json:"venue"`
	Categories []MenuCategory  `json:"categories"`
	Items      []MenuItem      `json:"items"`
	Tables     []MenuTable     `json:"tables"`
	Promotions []MenuPromotion `json:"promotions"`
	Orders     []MenuOrder     `json:"orders"`
	Stats      MenuVenueStats  `json:"stats"`
}

type PublicMenuState struct {
	Venue         MenuVenue       `json:"venue"`
	Categories    []MenuCategory  `json:"categories"`
	Items         []MenuItem      `json:"items"`
	FeaturedItems []MenuItem      `json:"featured_items"`
	Promotions    []MenuPromotion `json:"promotions"`
	Tables        []MenuTable     `json:"tables"`
	UpdatedAt     string          `json:"updated_at"`
}

type MenuTopItemAnalytics struct {
	ItemID       string `json:"item_id"`
	ItemName     string `json:"item_name"`
	QtyOrdered   int    `json:"qty_ordered"`
	QtyDelivered int    `json:"qty_delivered"`
	RevenueCents int    `json:"revenue_cents"`
}

type MenuAnalytics struct {
	VenueID        string                 `json:"venue_id"`
	Currency       string                 `json:"currency"`
	DateFrom       string                 `json:"date_from"`
	DateTo         string                 `json:"date_to"`
	TotalOrders    int                    `json:"total_orders"`
	CancelledCount int                    `json:"cancelled_count"`
	GrossCents     int                    `json:"gross_cents"`
	DiscountCents  int                    `json:"discount_cents"`
	NetCents       int                    `json:"net_cents"`
	AvgTicketCents int                    `json:"avg_ticket_cents"`
	ItemsOrdered   int                    `json:"items_ordered"`
	ItemsDelivered int                    `json:"items_delivered"`
	TopItems       []MenuTopItemAnalytics `json:"top_items"`
	Orders         []MenuOrder            `json:"orders"`
}

type CreateMenuOrderItemInput struct {
	ItemID   string `json:"item_id"`
	Quantity int    `json:"quantity"`
	Notes    string `json:"notes"`
}

type CreateMenuOrderInput struct {
	VenueID       string                     `json:"-"`
	TableCode     string                     `json:"table_code"`
	CustomerName  string                     `json:"customer_name"`
	CustomerNotes string                     `json:"customer_notes"`
	PromoCode     string                     `json:"promo_code"`
	Locale        string                     `json:"locale"`
	Items         []CreateMenuOrderItemInput `json:"items"`
	Manual        bool                       `json:"-"`
}

func NormalizeMenuTableCode(raw string) string {
	var b strings.Builder
	for _, r := range strings.ToUpper(strings.TrimSpace(raw)) {
		if (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' {
			b.WriteRune(r)
		}
		if b.Len() >= 16 {
			break
		}
	}
	return strings.Trim(b.String(), "-")
}

func normalizeMenuVenueStatus(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "paused":
		return "paused"
	case "closed":
		return "closed"
	default:
		return "open"
	}
}

func normalizeMenuTheme(raw string) string {
	if strings.EqualFold(strings.TrimSpace(raw), "light") {
		return "light"
	}
	return "dark"
}

func normalizeMenuCurrency(raw string) string {
	c := strings.ToUpper(strings.TrimSpace(raw))
	if len(c) < 3 || len(c) > 4 {
		return "EUR"
	}
	return c
}

func normalizeMenuOrderStatus(raw string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "pending", "confirmed", "preparing", "ready", "served", "paid", "cancelled":
		return strings.ToLower(strings.TrimSpace(raw)), true
	default:
		return "", false
	}
}

func normalizeMenuPromoType(raw string) string {
	if strings.EqualFold(strings.TrimSpace(raw), "fixed") {
		return "fixed"
	}
	return "percent"
}

func normalizeMenuPromoScope(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "category":
		return "category"
	case "item":
		return "item"
	default:
		return "all"
	}
}

func sanitizeStringSlice(in []string) []string {
	seen := make(map[string]struct{}, len(in))
	out := make([]string, 0, len(in))
	for _, v := range in {
		trimmed := strings.TrimSpace(v)
		if trimmed == "" {
			continue
		}
		key := strings.ToLower(trimmed)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, trimmed)
	}
	return out
}

func sanitizeTranslations(in map[string]MenuLocalizedText) map[string]MenuLocalizedText {
	out := make(map[string]MenuLocalizedText)
	for k, v := range in {
		loc := strings.TrimSpace(k)
		if loc == "" {
			continue
		}
		n := strings.TrimSpace(v.Name)
		d := strings.TrimSpace(v.Description)
		if n == "" && d == "" {
			continue
		}
		out[loc] = MenuLocalizedText{Name: n, Description: d}
	}
	return out
}

func menuMapErr(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

func menuCheckAffected(res sql.Result) error {
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

const menuVenueCols = `id, workspace_id, slug, name, tagline, description, timezone, currency, default_locale, status, ordering_enabled, require_table_code, public_base_url, website_url, theme, accent_color, logo_media_id, cover_media_id, service_charge_cents, tax_included, welcome_message, board_footer, order_qr_mode, order_qr_ttl_sec, order_session_ttl_sec, static_access_token, created_at, updated_at`

func scanMenuVenue(sc interface{ Scan(...any) error }) (*MenuVenue, error) {
	var v MenuVenue
	var ord, reqTbl, taxInc flexBool
	if err := sc.Scan(
		&v.ID, &v.WorkspaceID, &v.Slug, &v.Name, &v.Tagline, &v.Description,
		&v.Timezone, &v.Currency, &v.DefaultLocale, &v.Status,
		&ord, &reqTbl, &v.PublicBaseURL, &v.WebsiteURL,
		&v.Theme, &v.AccentColor, &v.LogoMediaID, &v.CoverMediaID,
		&v.ServiceChargeCents, &taxInc, &v.WelcomeMessage, &v.BoardFooter,
		&v.OrderQRMode, &v.OrderQRTTLSec, &v.OrderSessionTTLSec, &v.StaticAccessToken,
		&v.CreatedAt, &v.UpdatedAt,
	); err != nil {
		return nil, menuMapErr(err)
	}
	v.OrderingEnabled = ord.val
	v.RequireTableCode = reqTbl.val
	v.TaxIncluded = taxInc.val
	v.OrderQRMode = NormalizeQRSecurityMode(v.OrderQRMode, QRModeOneTimeDisplay)
	if v.OrderQRTTLSec <= 0 {
		v.OrderQRTTLSec = 180
	}
	if v.OrderSessionTTLSec <= 0 {
		v.OrderSessionTTLSec = 900
	}
	return &v, nil
}

func scanMenuCategory(sc interface{ Scan(...any) error }) (*MenuCategory, error) {
	var c MenuCategory
	var vis flexBool
	var trJSON string
	if err := sc.Scan(
		&c.ID, &c.VenueID, &c.WorkspaceID, &c.Name, &c.Description,
		&c.Icon, &c.SortOrder, &vis, &trJSON, &c.CreatedAt, &c.UpdatedAt,
	); err != nil {
		return nil, menuMapErr(err)
	}
	c.Visible = vis.val
	c.Translations = make(map[string]MenuLocalizedText)
	_ = json.Unmarshal([]byte(trJSON), &c.Translations)
	return &c, nil
}

func scanMenuItem(sc interface{ Scan(...any) error }) (*MenuItem, error) {
	var it MenuItem
	var feat, avail flexBool
	var allergensJSON, dietJSON, trJSON string
	if err := sc.Scan(
		&it.ID, &it.VenueID, &it.CategoryID, &it.WorkspaceID, &it.SKU,
		&it.Name, &it.Description, &it.PriceCents, &it.PromoPriceCents, &it.PromoLabel,
		&it.ImageMediaID, &it.ImageURL, &feat, &avail, &it.Calories, &it.PrepMinutes,
		&allergensJSON, &dietJSON, &trJSON, &it.SortOrder, &it.CreatedAt, &it.UpdatedAt,
	); err != nil {
		return nil, menuMapErr(err)
	}
	it.Featured = feat.val
	it.Available = avail.val
	it.Allergens = []string{}
	it.DietaryTags = []string{}
	it.Translations = make(map[string]MenuLocalizedText)
	_ = json.Unmarshal([]byte(allergensJSON), &it.Allergens)
	_ = json.Unmarshal([]byte(dietJSON), &it.DietaryTags)
	_ = json.Unmarshal([]byte(trJSON), &it.Translations)
	return &it, nil
}

func scanMenuTable(sc interface{ Scan(...any) error }) (*MenuTable, error) {
	var t MenuTable
	var active flexBool
	if err := sc.Scan(
		&t.ID, &t.VenueID, &t.WorkspaceID, &t.Code, &t.Name, &t.Area,
		&t.Seats, &active, &t.CreatedAt, &t.UpdatedAt,
	); err != nil {
		return nil, menuMapErr(err)
	}
	t.Active = active.val
	return &t, nil
}

func scanMenuPromotion(sc interface{ Scan(...any) error }) (*MenuPromotion, error) {
	var p MenuPromotion
	var hl, active flexBool
	var targetsJSON string
	if err := sc.Scan(
		&p.ID, &p.VenueID, &p.WorkspaceID, &p.Name, &p.Description, &p.BadgeText,
		&p.PromoCode, &p.DiscountType, &p.DiscountValue, &p.AppliesTo, &targetsJSON,
		&p.MinOrderCents, &hl, &active, &p.StartsAt, &p.EndsAt, &p.CreatedAt, &p.UpdatedAt,
	); err != nil {
		return nil, menuMapErr(err)
	}
	p.HighlightOnBoard = hl.val
	p.Active = active.val
	p.TargetIDs = []string{}
	_ = json.Unmarshal([]byte(targetsJSON), &p.TargetIDs)
	return &p, nil
}

func scanMenuOrder(sc interface{ Scan(...any) error }) (*MenuOrder, error) {
	var o MenuOrder
	if err := sc.Scan(
		&o.ID, &o.VenueID, &o.WorkspaceID, &o.OrderDate, &o.SeqNumber, &o.OrderCode,
		&o.PublicToken, &o.TableID, &o.TableCode, &o.CustomerName, &o.CustomerNotes,
		&o.Locale, &o.Status, &o.PromoCodeUsed, &o.DiscountID, &o.DiscountLabel,
		&o.SubtotalCents, &o.DiscountCents, &o.ServiceChargeCents, &o.TotalCents,
		&o.PaymentStatus, &o.CreatedAt, &o.UpdatedAt, &o.ServedAt, &o.PaidAt,
	); err != nil {
		return nil, menuMapErr(err)
	}
	o.Items = []MenuOrderItem{}
	return &o, nil
}

func scanMenuOrderItem(sc interface{ Scan(...any) error }) (*MenuOrderItem, error) {
	var it MenuOrderItem
	if err := sc.Scan(
		&it.ID, &it.OrderID, &it.VenueID, &it.WorkspaceID, &it.ItemID, &it.ItemName,
		&it.UnitPriceCents, &it.OriginalPriceCents, &it.Quantity, &it.DeliveredQty,
		&it.Notes, &it.DeliveredAt, &it.CreatedAt, &it.UpdatedAt,
	); err != nil {
		return nil, menuMapErr(err)
	}
	return &it, nil
}

func (r *Repository) ensureUniqueMenuSlug(ctx context.Context, requested, excludeID string) (string, error) {
	base := NormalizeQueueSlug(requested)
	if base == "" {
		base = "menu-" + uuid.NewString()[:6]
	}
	candidate := base
	for i := 2; i < 100; i++ {
		var existingID string
		err := r.db.QueryRow(ctx, `SELECT id FROM menu_venues WHERE slug = ?`, candidate).Scan(&existingID)
		if errors.Is(err, sql.ErrNoRows) || existingID == excludeID {
			return candidate, nil
		}
		if err != nil {
			return "", err
		}
		candidate = fmt.Sprintf("%s-%d", base, i)
	}
	return base + "-" + uuid.NewString()[:4], nil
}

func (r *Repository) CreateMenuVenue(ctx context.Context, v *MenuVenue, seedDefaults bool) error {
	if v == nil {
		return errors.New("venue is required")
	}
	now := nowRFC3339()
	if v.ID == "" {
		v.ID = uuid.NewString()
	}
	v.Name = strings.TrimSpace(v.Name)
	if v.Name == "" {
		return errors.New("venue name is required")
	}
	slugSrc := v.Slug
	if strings.TrimSpace(slugSrc) == "" {
		slugSrc = v.Name
	}
	slug, err := r.ensureUniqueMenuSlug(ctx, slugSrc, v.ID)
	if err != nil {
		return err
	}
	v.Slug = slug
	if strings.TrimSpace(v.Timezone) == "" {
		v.Timezone = "Europe/Rome"
	}
	v.Currency = normalizeMenuCurrency(v.Currency)
	if strings.TrimSpace(v.DefaultLocale) == "" {
		v.DefaultLocale = "it"
	}
	v.Status = normalizeMenuVenueStatus(v.Status)
	v.Theme = normalizeMenuTheme(v.Theme)
	if strings.TrimSpace(v.AccentColor) == "" {
		v.AccentColor = "#2563eb"
	}
	v.PublicBaseURL = strings.TrimRight(strings.TrimSpace(v.PublicBaseURL), "/")
	v.WebsiteURL = strings.TrimSpace(v.WebsiteURL)
	v.OrderQRMode = NormalizeQRSecurityMode(v.OrderQRMode, QRModeOneTimeDisplay)
	if v.OrderQRTTLSec <= 0 {
		v.OrderQRTTLSec = 180
	}
	if v.OrderSessionTTLSec <= 0 {
		v.OrderSessionTTLSec = 900
	}
	if strings.TrimSpace(v.StaticAccessToken) == "" {
		v.StaticAccessToken, _ = randomSecurityHexToken("mst_", 12)
	}
	v.CreatedAt = now
	v.UpdatedAt = now

	_, err = r.db.Exec(ctx, `
		INSERT INTO menu_venues (
			id, workspace_id, slug, name, tagline, description, timezone, currency,
			default_locale, status, ordering_enabled, require_table_code, public_base_url,
			website_url, theme, accent_color, logo_media_id, cover_media_id,
			service_charge_cents, tax_included, welcome_message, board_footer,
			order_qr_mode, order_qr_ttl_sec, order_session_ttl_sec, static_access_token,
			created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		v.ID, v.WorkspaceID, v.Slug, v.Name, v.Tagline, v.Description, v.Timezone, v.Currency,
		v.DefaultLocale, v.Status, boolToInt(v.OrderingEnabled), boolToInt(v.RequireTableCode),
		v.PublicBaseURL, v.WebsiteURL, v.Theme, v.AccentColor, v.LogoMediaID, v.CoverMediaID,
		v.ServiceChargeCents, boolToInt(v.TaxIncluded), v.WelcomeMessage, v.BoardFooter,
		v.OrderQRMode, v.OrderQRTTLSec, v.OrderSessionTTLSec, v.StaticAccessToken,
		v.CreatedAt, v.UpdatedAt,
	)
	if err != nil {
		return menuMapErr(err)
	}

	if seedDefaults {
		cat1 := &MenuCategory{
			VenueID: v.ID, WorkspaceID: v.WorkspaceID, Name: "Piatti del Giorno & Specialità",
			Description: "Selezionati dallo chef per i display in sala", SortOrder: 1, Visible: true,
		}
		cat2 := &MenuCategory{
			VenueID: v.ID, WorkspaceID: v.WorkspaceID, Name: "Bevande & Caffetteria",
			SortOrder: 2, Visible: true,
		}
		_ = r.CreateMenuCategory(ctx, cat1)
		_ = r.CreateMenuCategory(ctx, cat2)
		_ = r.CreateMenuItem(ctx, &MenuItem{
			VenueID: v.ID, CategoryID: cat1.ID, WorkspaceID: v.WorkspaceID, SKU: "SPEC-01",
			Name: "Tagliere Degustazione", Description: "Selezione artigianale con focaccia calda",
			PriceCents: 1800, PromoPriceCents: 1500, PromoLabel: "In Evidenza",
			Featured: true, Available: true, PrepMinutes: 12, SortOrder: 1,
			Allergens: []string{"gluten", "milk"}, DietaryTags: []string{"chef_special"},
		})
		_ = r.CreateMenuItem(ctx, &MenuItem{
			VenueID: v.ID, CategoryID: cat2.ID, WorkspaceID: v.WorkspaceID, SKU: "DRK-01",
			Name: "Spritz Artigianale", Description: "Agrumi freschi e prosecco DOC",
			PriceCents: 700, Featured: true, Available: true, PrepMinutes: 4, SortOrder: 2,
			Allergens: []string{"sulphites"}, DietaryTags: []string{"vegan"},
		})
		_ = r.CreateMenuTable(ctx, &MenuTable{
			VenueID: v.ID, WorkspaceID: v.WorkspaceID, Code: "T01", Name: "Tavolo 1", Area: "Sala", Seats: 4, Active: true,
		})
		_ = r.CreateMenuTable(ctx, &MenuTable{
			VenueID: v.ID, WorkspaceID: v.WorkspaceID, Code: "T02", Name: "Tavolo 2", Area: "Terrazza", Seats: 2, Active: true,
		})
	}
	return nil
}

func (r *Repository) ListMenuVenues(ctx context.Context, workspaceID string) ([]MenuVenue, error) {
	rows, err := r.db.Query(ctx, `SELECT `+menuVenueCols+` FROM menu_venues WHERE workspace_id = ? ORDER BY created_at ASC`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []MenuVenue{}
	for rows.Next() {
		v, err := scanMenuVenue(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *v)
	}
	return out, rows.Err()
}

func (r *Repository) GetMenuVenue(ctx context.Context, id string) (*MenuVenue, error) {
	row := r.db.QueryRow(ctx, `SELECT `+menuVenueCols+` FROM menu_venues WHERE id = ?`, id)
	return scanMenuVenue(row)
}

func (r *Repository) GetMenuVenueBySlug(ctx context.Context, slug string) (*MenuVenue, error) {
	row := r.db.QueryRow(ctx, `SELECT `+menuVenueCols+` FROM menu_venues WHERE slug = ?`, NormalizeQueueSlug(slug))
	return scanMenuVenue(row)
}

func (r *Repository) UpdateMenuVenue(ctx context.Context, v *MenuVenue) error {
	if v == nil {
		return errors.New("venue is required")
	}
	slug, err := r.ensureUniqueMenuSlug(ctx, v.Slug, v.ID)
	if err != nil {
		return err
	}
	v.Slug = slug
	v.Status = normalizeMenuVenueStatus(v.Status)
	v.Theme = normalizeMenuTheme(v.Theme)
	v.Currency = normalizeMenuCurrency(v.Currency)
	if strings.TrimSpace(v.Timezone) == "" {
		v.Timezone = "Europe/Rome"
	}
	if strings.TrimSpace(v.DefaultLocale) == "" {
		v.DefaultLocale = "it"
	}
	if strings.TrimSpace(v.AccentColor) == "" {
		v.AccentColor = "#2563eb"
	}
	v.PublicBaseURL = strings.TrimRight(strings.TrimSpace(v.PublicBaseURL), "/")
	v.WebsiteURL = strings.TrimSpace(v.WebsiteURL)
	v.OrderQRMode = NormalizeQRSecurityMode(v.OrderQRMode, QRModeOneTimeDisplay)
	if v.OrderQRTTLSec <= 0 {
		v.OrderQRTTLSec = 180
	}
	if v.OrderSessionTTLSec <= 0 {
		v.OrderSessionTTLSec = 900
	}
	v.UpdatedAt = nowRFC3339()

	res, err := r.db.Exec(ctx, `
		UPDATE menu_venues SET
			slug=?, name=?, tagline=?, description=?, timezone=?, currency=?,
			default_locale=?, status=?, ordering_enabled=?, require_table_code=?,
			public_base_url=?, website_url=?, theme=?, accent_color=?, logo_media_id=?,
			cover_media_id=?, service_charge_cents=?, tax_included=?,
			welcome_message=?, board_footer=?,
			order_qr_mode=?, order_qr_ttl_sec=?, order_session_ttl_sec=?,
			static_access_token=COALESCE(NULLIF(?, ''), static_access_token),
			updated_at=?
		WHERE id=? AND workspace_id=?`,
		v.Slug, strings.TrimSpace(v.Name), v.Tagline, v.Description, v.Timezone, v.Currency,
		v.DefaultLocale, v.Status, boolToInt(v.OrderingEnabled), boolToInt(v.RequireTableCode),
		v.PublicBaseURL, v.WebsiteURL, v.Theme, v.AccentColor, v.LogoMediaID,
		v.CoverMediaID, v.ServiceChargeCents, boolToInt(v.TaxIncluded),
		v.WelcomeMessage, v.BoardFooter,
		v.OrderQRMode, v.OrderQRTTLSec, v.OrderSessionTTLSec, v.StaticAccessToken,
		v.UpdatedAt, v.ID, v.WorkspaceID,
	)
	if err != nil {
		return menuMapErr(err)
	}
	return menuCheckAffected(res)
}

func (r *Repository) DeleteMenuVenue(ctx context.Context, id, workspaceID string) error {
	res, err := r.db.Exec(ctx, `DELETE FROM menu_venues WHERE id=? AND workspace_id=?`, id, workspaceID)
	if err != nil {
		return err
	}
	return menuCheckAffected(res)
}

func (r *Repository) CreateMenuCategory(ctx context.Context, c *MenuCategory) error {
	if c == nil || strings.TrimSpace(c.Name) == "" {
		return errors.New("category name is required")
	}
	now := nowRFC3339()
	if c.ID == "" {
		c.ID = uuid.NewString()
	}
	c.Name = strings.TrimSpace(c.Name)
	c.Translations = sanitizeTranslations(c.Translations)
	c.CreatedAt = now
	c.UpdatedAt = now
	trRaw, _ := json.Marshal(c.Translations)
	_, err := r.db.Exec(ctx, `
		INSERT INTO menu_categories (
			id, venue_id, workspace_id, name, description, icon, sort_order, visible, translations_json, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		c.ID, c.VenueID, c.WorkspaceID, c.Name, c.Description, c.Icon, c.SortOrder,
		boolToInt(c.Visible), string(trRaw), c.CreatedAt, c.UpdatedAt,
	)
	return menuMapErr(err)
}

func (r *Repository) ListMenuCategories(ctx context.Context, venueID string) ([]MenuCategory, error) {
	rows, err := r.db.Query(ctx, `
		SELECT id, venue_id, workspace_id, name, description, icon, sort_order, visible, translations_json, created_at, updated_at
		FROM menu_categories WHERE venue_id = ? ORDER BY sort_order ASC, created_at ASC`, venueID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []MenuCategory{}
	for rows.Next() {
		c, err := scanMenuCategory(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *c)
	}
	return out, rows.Err()
}

func (r *Repository) GetMenuCategory(ctx context.Context, id string) (*MenuCategory, error) {
	row := r.db.QueryRow(ctx, `
		SELECT id, venue_id, workspace_id, name, description, icon, sort_order, visible, translations_json, created_at, updated_at
		FROM menu_categories WHERE id = ?`, id)
	return scanMenuCategory(row)
}

func (r *Repository) UpdateMenuCategory(ctx context.Context, c *MenuCategory) error {
	c.Name = strings.TrimSpace(c.Name)
	if c.Name == "" {
		return errors.New("category name is required")
	}
	c.Translations = sanitizeTranslations(c.Translations)
	c.UpdatedAt = nowRFC3339()
	trRaw, _ := json.Marshal(c.Translations)
	res, err := r.db.Exec(ctx, `
		UPDATE menu_categories SET name=?, description=?, icon=?, sort_order=?, visible=?, translations_json=?, updated_at=?
		WHERE id=? AND workspace_id=?`,
		c.Name, c.Description, c.Icon, c.SortOrder, boolToInt(c.Visible), string(trRaw), c.UpdatedAt, c.ID, c.WorkspaceID,
	)
	if err != nil {
		return menuMapErr(err)
	}
	return menuCheckAffected(res)
}

func (r *Repository) DeleteMenuCategory(ctx context.Context, id, workspaceID string) error {
	res, err := r.db.Exec(ctx, `DELETE FROM menu_categories WHERE id=? AND workspace_id=?`, id, workspaceID)
	if err != nil {
		return err
	}
	return menuCheckAffected(res)
}

func (r *Repository) CreateMenuItem(ctx context.Context, it *MenuItem) error {
	if it == nil || strings.TrimSpace(it.Name) == "" {
		return errors.New("item name is required")
	}
	if strings.TrimSpace(it.CategoryID) == "" {
		return errors.New("category_id is required")
	}
	if it.PriceCents < 0 {
		it.PriceCents = 0
	}
	if it.PromoPriceCents < 0 || it.PromoPriceCents >= it.PriceCents {
		it.PromoPriceCents = 0
	}
	now := nowRFC3339()
	if it.ID == "" {
		it.ID = uuid.NewString()
	}
	it.Name = strings.TrimSpace(it.Name)
	it.Allergens = sanitizeStringSlice(it.Allergens)
	it.DietaryTags = sanitizeStringSlice(it.DietaryTags)
	it.Translations = sanitizeTranslations(it.Translations)
	it.CreatedAt = now
	it.UpdatedAt = now
	alRaw, _ := json.Marshal(it.Allergens)
	dietRaw, _ := json.Marshal(it.DietaryTags)
	trRaw, _ := json.Marshal(it.Translations)

	_, err := r.db.Exec(ctx, `
		INSERT INTO menu_items (
			id, venue_id, category_id, workspace_id, sku, name, description,
			price_cents, promo_price_cents, promo_label, image_media_id, image_url,
			featured, available, calories, prep_minutes, allergens_json, dietary_tags_json,
			translations_json, sort_order, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		it.ID, it.VenueID, it.CategoryID, it.WorkspaceID, it.SKU, it.Name, it.Description,
		it.PriceCents, it.PromoPriceCents, it.PromoLabel, it.ImageMediaID, it.ImageURL,
		boolToInt(it.Featured), boolToInt(it.Available), it.Calories, it.PrepMinutes,
		string(alRaw), string(dietRaw), string(trRaw), it.SortOrder, it.CreatedAt, it.UpdatedAt,
	)
	return menuMapErr(err)
}

func (r *Repository) ListMenuItems(ctx context.Context, venueID string) ([]MenuItem, error) {
	rows, err := r.db.Query(ctx, `
		SELECT id, venue_id, category_id, workspace_id, sku, name, description,
			price_cents, promo_price_cents, promo_label, image_media_id, image_url,
			featured, available, calories, prep_minutes, allergens_json, dietary_tags_json,
			translations_json, sort_order, created_at, updated_at
		FROM menu_items WHERE venue_id = ? ORDER BY sort_order ASC, created_at ASC, name ASC`, venueID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []MenuItem{}
	for rows.Next() {
		it, err := scanMenuItem(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *it)
	}
	return out, rows.Err()
}

func (r *Repository) GetMenuItem(ctx context.Context, id string) (*MenuItem, error) {
	row := r.db.QueryRow(ctx, `
		SELECT id, venue_id, category_id, workspace_id, sku, name, description,
			price_cents, promo_price_cents, promo_label, image_media_id, image_url,
			featured, available, calories, prep_minutes, allergens_json, dietary_tags_json,
			translations_json, sort_order, created_at, updated_at
		FROM menu_items WHERE id = ?`, id)
	return scanMenuItem(row)
}

func (r *Repository) UpdateMenuItem(ctx context.Context, it *MenuItem) error {
	it.Name = strings.TrimSpace(it.Name)
	if it.Name == "" {
		return errors.New("item name is required")
	}
	if it.PriceCents < 0 {
		it.PriceCents = 0
	}
	if it.PromoPriceCents < 0 || it.PromoPriceCents >= it.PriceCents {
		it.PromoPriceCents = 0
	}
	it.Allergens = sanitizeStringSlice(it.Allergens)
	it.DietaryTags = sanitizeStringSlice(it.DietaryTags)
	it.Translations = sanitizeTranslations(it.Translations)
	it.UpdatedAt = nowRFC3339()
	alRaw, _ := json.Marshal(it.Allergens)
	dietRaw, _ := json.Marshal(it.DietaryTags)
	trRaw, _ := json.Marshal(it.Translations)

	res, err := r.db.Exec(ctx, `
		UPDATE menu_items SET
			category_id=?, sku=?, name=?, description=?, price_cents=?, promo_price_cents=?,
			promo_label=?, image_media_id=?, image_url=?, featured=?, available=?,
			calories=?, prep_minutes=?, allergens_json=?, dietary_tags_json=?,
			translations_json=?, sort_order=?, updated_at=?
		WHERE id=? AND workspace_id=?`,
		it.CategoryID, it.SKU, it.Name, it.Description, it.PriceCents, it.PromoPriceCents,
		it.PromoLabel, it.ImageMediaID, it.ImageURL, boolToInt(it.Featured), boolToInt(it.Available),
		it.Calories, it.PrepMinutes, string(alRaw), string(dietRaw),
		string(trRaw), it.SortOrder, it.UpdatedAt, it.ID, it.WorkspaceID,
	)
	if err != nil {
		return menuMapErr(err)
	}
	return menuCheckAffected(res)
}

func (r *Repository) DeleteMenuItem(ctx context.Context, id, workspaceID string) error {
	res, err := r.db.Exec(ctx, `DELETE FROM menu_items WHERE id=? AND workspace_id=?`, id, workspaceID)
	if err != nil {
		return err
	}
	return menuCheckAffected(res)
}

func (r *Repository) CreateMenuTable(ctx context.Context, t *MenuTable) error {
	if t == nil {
		return errors.New("table is required")
	}
	t.Code = NormalizeMenuTableCode(t.Code)
	if t.Code == "" {
		return errors.New("table code is required")
	}
	t.Name = strings.TrimSpace(t.Name)
	if t.Name == "" {
		t.Name = t.Code
	}
	if t.Seats <= 0 {
		t.Seats = 4
	}
	now := nowRFC3339()
	if t.ID == "" {
		t.ID = uuid.NewString()
	}
	t.CreatedAt = now
	t.UpdatedAt = now
	_, err := r.db.Exec(ctx, `
		INSERT INTO menu_tables (id, venue_id, workspace_id, code, name, area, seats, active, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		t.ID, t.VenueID, t.WorkspaceID, t.Code, t.Name, t.Area, t.Seats, boolToInt(t.Active), t.CreatedAt, t.UpdatedAt,
	)
	return menuMapErr(err)
}

func (r *Repository) ListMenuTables(ctx context.Context, venueID string) ([]MenuTable, error) {
	rows, err := r.db.Query(ctx, `
		SELECT id, venue_id, workspace_id, code, name, area, seats, active, created_at, updated_at
		FROM menu_tables WHERE venue_id = ? ORDER BY code ASC`, venueID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []MenuTable{}
	for rows.Next() {
		t, err := scanMenuTable(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *t)
	}
	return out, rows.Err()
}

func (r *Repository) GetMenuTable(ctx context.Context, id string) (*MenuTable, error) {
	row := r.db.QueryRow(ctx, `
		SELECT id, venue_id, workspace_id, code, name, area, seats, active, created_at, updated_at
		FROM menu_tables WHERE id = ?`, id)
	return scanMenuTable(row)
}

func (r *Repository) UpdateMenuTable(ctx context.Context, t *MenuTable) error {
	t.Code = NormalizeMenuTableCode(t.Code)
	if t.Code == "" {
		return errors.New("table code is required")
	}
	t.Name = strings.TrimSpace(t.Name)
	if t.Name == "" {
		t.Name = t.Code
	}
	if t.Seats <= 0 {
		t.Seats = 4
	}
	t.UpdatedAt = nowRFC3339()
	res, err := r.db.Exec(ctx, `
		UPDATE menu_tables SET code=?, name=?, area=?, seats=?, active=?, updated_at=?
		WHERE id=? AND workspace_id=?`,
		t.Code, t.Name, t.Area, t.Seats, boolToInt(t.Active), t.UpdatedAt, t.ID, t.WorkspaceID,
	)
	if err != nil {
		return menuMapErr(err)
	}
	return menuCheckAffected(res)
}

func (r *Repository) DeleteMenuTable(ctx context.Context, id, workspaceID string) error {
	res, err := r.db.Exec(ctx, `DELETE FROM menu_tables WHERE id=? AND workspace_id=?`, id, workspaceID)
	if err != nil {
		return err
	}
	return menuCheckAffected(res)
}

func (r *Repository) CreateMenuPromotion(ctx context.Context, p *MenuPromotion) error {
	if p == nil || strings.TrimSpace(p.Name) == "" {
		return errors.New("promotion name is required")
	}
	p.Name = strings.TrimSpace(p.Name)
	p.PromoCode = strings.ToUpper(strings.TrimSpace(p.PromoCode))
	p.DiscountType = normalizeMenuPromoType(p.DiscountType)
	if p.DiscountType == "percent" {
		if p.DiscountValue < 1 {
			p.DiscountValue = 1
		}
		if p.DiscountValue > 100 {
			p.DiscountValue = 100
		}
	} else if p.DiscountValue < 0 {
		p.DiscountValue = 0
	}
	p.AppliesTo = normalizeMenuPromoScope(p.AppliesTo)
	p.TargetIDs = sanitizeStringSlice(p.TargetIDs)
	now := nowRFC3339()
	if p.ID == "" {
		p.ID = uuid.NewString()
	}
	p.CreatedAt = now
	p.UpdatedAt = now
	rawTargets, _ := json.Marshal(p.TargetIDs)
	_, err := r.db.Exec(ctx, `
		INSERT INTO menu_promotions (
			id, venue_id, workspace_id, name, description, badge_text, promo_code,
			discount_type, discount_value, applies_to, target_ids_json, min_order_cents,
			highlight_on_board, active, starts_at, ends_at, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		p.ID, p.VenueID, p.WorkspaceID, p.Name, p.Description, p.BadgeText, p.PromoCode,
		p.DiscountType, p.DiscountValue, p.AppliesTo, string(rawTargets), p.MinOrderCents,
		boolToInt(p.HighlightOnBoard), boolToInt(p.Active), p.StartsAt, p.EndsAt,
		p.CreatedAt, p.UpdatedAt,
	)
	return menuMapErr(err)
}

func (r *Repository) ListMenuPromotions(ctx context.Context, venueID string) ([]MenuPromotion, error) {
	rows, err := r.db.Query(ctx, `
		SELECT id, venue_id, workspace_id, name, description, badge_text, promo_code,
			discount_type, discount_value, applies_to, target_ids_json, min_order_cents,
			highlight_on_board, active, starts_at, ends_at, created_at, updated_at
		FROM menu_promotions WHERE venue_id = ? ORDER BY created_at DESC`, venueID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []MenuPromotion{}
	for rows.Next() {
		p, err := scanMenuPromotion(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *p)
	}
	return out, rows.Err()
}

func (r *Repository) GetMenuPromotion(ctx context.Context, id string) (*MenuPromotion, error) {
	row := r.db.QueryRow(ctx, `
		SELECT id, venue_id, workspace_id, name, description, badge_text, promo_code,
			discount_type, discount_value, applies_to, target_ids_json, min_order_cents,
			highlight_on_board, active, starts_at, ends_at, created_at, updated_at
		FROM menu_promotions WHERE id = ?`, id)
	return scanMenuPromotion(row)
}

func (r *Repository) UpdateMenuPromotion(ctx context.Context, p *MenuPromotion) error {
	p.Name = strings.TrimSpace(p.Name)
	if p.Name == "" {
		return errors.New("promotion name is required")
	}
	p.PromoCode = strings.ToUpper(strings.TrimSpace(p.PromoCode))
	p.DiscountType = normalizeMenuPromoType(p.DiscountType)
	if p.DiscountType == "percent" && p.DiscountValue > 100 {
		p.DiscountValue = 100
	}
	if p.DiscountValue < 0 {
		p.DiscountValue = 0
	}
	p.AppliesTo = normalizeMenuPromoScope(p.AppliesTo)
	p.TargetIDs = sanitizeStringSlice(p.TargetIDs)
	p.UpdatedAt = nowRFC3339()
	rawTargets, _ := json.Marshal(p.TargetIDs)
	res, err := r.db.Exec(ctx, `
		UPDATE menu_promotions SET
			name=?, description=?, badge_text=?, promo_code=?, discount_type=?,
			discount_value=?, applies_to=?, target_ids_json=?, min_order_cents=?,
			highlight_on_board=?, active=?, starts_at=?, ends_at=?, updated_at=?
		WHERE id=? AND workspace_id=?`,
		p.Name, p.Description, p.BadgeText, p.PromoCode, p.DiscountType,
		p.DiscountValue, p.AppliesTo, string(rawTargets), p.MinOrderCents,
		boolToInt(p.HighlightOnBoard), boolToInt(p.Active), p.StartsAt, p.EndsAt,
		p.UpdatedAt, p.ID, p.WorkspaceID,
	)
	if err != nil {
		return menuMapErr(err)
	}
	return menuCheckAffected(res)
}

func (r *Repository) DeleteMenuPromotion(ctx context.Context, id, workspaceID string) error {
	res, err := r.db.Exec(ctx, `DELETE FROM menu_promotions WHERE id=? AND workspace_id=?`, id, workspaceID)
	if err != nil {
		return err
	}
	return menuCheckAffected(res)
}

func isPromoWindowActive(p MenuPromotion, now time.Time) bool {
	if !p.Active {
		return false
	}
	if strings.TrimSpace(p.StartsAt) != "" {
		if st, ok := parseRFC3339Safe(p.StartsAt); ok && now.Before(st) {
			return false
		}
	}
	if strings.TrimSpace(p.EndsAt) != "" {
		if en, ok := parseRFC3339Safe(p.EndsAt); ok && now.After(en) {
			return false
		}
	}
	return true
}

func promoDiscountAmount(p MenuPromotion, subtotalCents int, lines []MenuOrderItem, itemCats map[string]string) int {
	if subtotalCents < p.MinOrderCents {
		return 0
	}
	eligible := 0
	switch p.AppliesTo {
	case "category":
		for _, ln := range lines {
			if slices.Contains(p.TargetIDs, itemCats[ln.ItemID]) {
				eligible += ln.UnitPriceCents * ln.Quantity
			}
		}
	case "item":
		for _, ln := range lines {
			if slices.Contains(p.TargetIDs, ln.ItemID) {
				eligible += ln.UnitPriceCents * ln.Quantity
			}
		}
	default:
		eligible = subtotalCents
	}
	if eligible <= 0 {
		return 0
	}
	var disc int
	if p.DiscountType == "fixed" {
		disc = p.DiscountValue
	} else {
		disc = (eligible * p.DiscountValue) / 100
	}
	if disc > eligible {
		disc = eligible
	}
	if disc > subtotalCents {
		disc = subtotalCents
	}
	return disc
}

func (r *Repository) CreateMenuOrder(ctx context.Context, in CreateMenuOrderInput) (*MenuOrder, error) {
	if len(in.Items) == 0 {
		return nil, ErrMenuEmptyOrder
	}
	now := time.Now().UTC()
	nowStr := now.Format(time.RFC3339Nano)

	tx, err := r.db.SQL.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	vRow := tx.QueryRowContext(ctx, r.db.Rebind(`SELECT `+menuVenueCols+` FROM menu_venues WHERE id = ?`), in.VenueID)
	venue, err := scanMenuVenue(vRow)
	if err != nil {
		return nil, err
	}
	if venue.Status != "open" {
		return nil, ErrMenuClosed
	}
	if !in.Manual && !venue.OrderingEnabled {
		return nil, ErrMenuOrderingOff
	}

	tableCode := NormalizeMenuTableCode(in.TableCode)
	if venue.RequireTableCode && tableCode == "" && !in.Manual {
		return nil, errors.New("table_code is required")
	}
	tableID := ""
	if tableCode != "" {
		_ = tx.QueryRowContext(ctx, r.db.Rebind(`SELECT id FROM menu_tables WHERE venue_id = ? AND code = ?`), venue.ID, tableCode).Scan(&tableID)
	}

	itemRows, err := tx.QueryContext(ctx, r.db.Rebind(`
		SELECT id, venue_id, category_id, workspace_id, sku, name, description,
			price_cents, promo_price_cents, promo_label, image_media_id, image_url,
			featured, available, calories, prep_minutes, allergens_json, dietary_tags_json,
			translations_json, sort_order, created_at, updated_at
		FROM menu_items WHERE venue_id = ?`), venue.ID)
	if err != nil {
		return nil, err
	}
	catalog := make(map[string]MenuItem)
	itemCats := make(map[string]string)
	for itemRows.Next() {
		it, err := scanMenuItem(itemRows)
		if err != nil {
			itemRows.Close()
			return nil, err
		}
		catalog[it.ID] = *it
		itemCats[it.ID] = it.CategoryID
	}
	if err := itemRows.Err(); err != nil {
		itemRows.Close()
		return nil, err
	}
	itemRows.Close()

	orderID := uuid.NewString()
	orderLines := make([]MenuOrderItem, 0, len(in.Items))
	subtotal := 0
	for _, reqLine := range in.Items {
		qty := reqLine.Quantity
		if qty <= 0 {
			continue
		}
		it, ok := catalog[reqLine.ItemID]
		if !ok {
			return nil, ErrNotFound
		}
		if !it.Available && !in.Manual {
			return nil, ErrMenuItemUnavailable
		}
		unitPrice := it.PriceCents
		if it.PromoPriceCents > 0 && it.PromoPriceCents < it.PriceCents {
			unitPrice = it.PromoPriceCents
		}
		subtotal += unitPrice * qty
		orderLines = append(orderLines, MenuOrderItem{
			ID:                 uuid.NewString(),
			OrderID:            orderID,
			VenueID:            venue.ID,
			WorkspaceID:        venue.WorkspaceID,
			ItemID:             it.ID,
			ItemName:           it.Name,
			UnitPriceCents:     unitPrice,
			OriginalPriceCents: it.PriceCents,
			Quantity:           qty,
			DeliveredQty:       0,
			Notes:              strings.TrimSpace(reqLine.Notes),
			CreatedAt:          nowStr,
			UpdatedAt:          nowStr,
		})
	}
	if len(orderLines) == 0 {
		return nil, ErrMenuEmptyOrder
	}

	pRows, err := tx.QueryContext(ctx, r.db.Rebind(`
		SELECT id, venue_id, workspace_id, name, description, badge_text, promo_code,
			discount_type, discount_value, applies_to, target_ids_json, min_order_cents,
			highlight_on_board, active, starts_at, ends_at, created_at, updated_at
		FROM menu_promotions WHERE venue_id = ? AND active = 1`), venue.ID)
	if err != nil {
		return nil, err
	}
	var promos []MenuPromotion
	for pRows.Next() {
		p, err := scanMenuPromotion(pRows)
		if err != nil {
			pRows.Close()
			return nil, err
		}
		if isPromoWindowActive(*p, now) {
			promos = append(promos, *p)
		}
	}
	if err := pRows.Err(); err != nil {
		pRows.Close()
		return nil, err
	}
	pRows.Close()

	reqPromoCode := strings.ToUpper(strings.TrimSpace(in.PromoCode))
	bestDiscount := 0
	var bestPromo *MenuPromotion
	matchedCode := false

	for i := range promos {
		p := &promos[i]
		if reqPromoCode != "" && p.PromoCode == reqPromoCode {
			matchedCode = true
			disc := promoDiscountAmount(*p, subtotal, orderLines, itemCats)
			if disc > 0 && disc >= bestDiscount {
				bestDiscount = disc
				bestPromo = p
			}
		}
	}
	if reqPromoCode != "" && (!matchedCode || bestDiscount == 0) {
		return nil, ErrMenuInvalidPromo
	}
	if reqPromoCode == "" {
		for i := range promos {
			p := &promos[i]
			if p.PromoCode != "" {
				continue
			}
			disc := promoDiscountAmount(*p, subtotal, orderLines, itemCats)
			if disc > bestDiscount {
				bestDiscount = disc
				bestPromo = p
			}
		}
	}

	orderDate := ServiceDateForLocation(venue.Timezone, now)
	var maxSeq int
	_ = tx.QueryRowContext(ctx, r.db.Rebind(`
		SELECT COALESCE(MAX(seq_number), 0) FROM menu_orders WHERE venue_id = ? AND order_date = ?`),
		venue.ID, orderDate).Scan(&maxSeq)
	seqNum := maxSeq + 1
	orderCode := fmt.Sprintf("#%03d", seqNum)
	pubToken, err := randomQueueToken()
	if err != nil {
		return nil, err
	}

	discID := ""
	discLabel := ""
	promoUsed := ""
	if bestPromo != nil && bestDiscount > 0 {
		discID = bestPromo.ID
		discLabel = bestPromo.Name
		promoUsed = reqPromoCode
	}
	serviceCharge := venue.ServiceChargeCents
	total := subtotal - bestDiscount + serviceCharge
	if total < 0 {
		total = 0
	}
	loc := strings.TrimSpace(in.Locale)
	if loc == "" {
		loc = venue.DefaultLocale
	}

	order := MenuOrder{
		ID:                 orderID,
		VenueID:            venue.ID,
		WorkspaceID:        venue.WorkspaceID,
		OrderDate:          orderDate,
		SeqNumber:          seqNum,
		OrderCode:          orderCode,
		PublicToken:        pubToken,
		TableID:            tableID,
		TableCode:          tableCode,
		CustomerName:       strings.TrimSpace(in.CustomerName),
		CustomerNotes:      strings.TrimSpace(in.CustomerNotes),
		Locale:             loc,
		Status:             "pending",
		PromoCodeUsed:      promoUsed,
		DiscountID:         discID,
		DiscountLabel:      discLabel,
		SubtotalCents:      subtotal,
		DiscountCents:      bestDiscount,
		ServiceChargeCents: serviceCharge,
		TotalCents:         total,
		PaymentStatus:      "unpaid",
		Items:              orderLines,
		CreatedAt:          nowStr,
		UpdatedAt:          nowStr,
	}

	if _, err := tx.ExecContext(ctx, r.db.Rebind(`
		INSERT INTO menu_orders (
			id, venue_id, workspace_id, order_date, seq_number, order_code, public_token,
			table_id, table_code, customer_name, customer_notes, locale, status,
			promo_code_used, discount_id, discount_label, subtotal_cents, discount_cents,
			service_charge_cents, total_cents, payment_status, created_at, updated_at, served_at, paid_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, '', '')`),
		order.ID, order.VenueID, order.WorkspaceID, order.OrderDate, order.SeqNumber, order.OrderCode,
		order.PublicToken, order.TableID, order.TableCode, order.CustomerName, order.CustomerNotes,
		order.Locale, order.Status, order.PromoCodeUsed, order.DiscountID, order.DiscountLabel,
		order.SubtotalCents, order.DiscountCents, order.ServiceChargeCents, order.TotalCents,
		order.PaymentStatus, order.CreatedAt, order.UpdatedAt,
	); err != nil {
		return nil, menuMapErr(err)
	}

	for position, ln := range orderLines {
		if _, err := tx.ExecContext(ctx, r.db.Rebind(`
			INSERT INTO menu_order_items (
				id, order_id, venue_id, workspace_id, item_id, item_name,
				unit_price_cents, original_price_cents, quantity, delivered_qty,
				notes, delivered_at, created_at, updated_at, line_position
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, '', ?, ?, ?)`),
			ln.ID, ln.OrderID, ln.VenueID, ln.WorkspaceID, ln.ItemID, ln.ItemName,
			ln.UnitPriceCents, ln.OriginalPriceCents, ln.Quantity, ln.DeliveredQty,
			ln.Notes, ln.CreatedAt, ln.UpdatedAt, position,
		); err != nil {
			return nil, menuMapErr(err)
		}
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return &order, nil
}

func (r *Repository) loadOrderItemsMap(ctx context.Context, orderIDs []string) (map[string][]MenuOrderItem, error) {
	out := make(map[string][]MenuOrderItem, len(orderIDs))
	if len(orderIDs) == 0 {
		return out, nil
	}
	placeholders := make([]string, len(orderIDs))
	args := make([]any, len(orderIDs))
	for i, id := range orderIDs {
		placeholders[i] = "?"
		args[i] = id
	}
	q := fmt.Sprintf(`
		SELECT id, order_id, venue_id, workspace_id, item_id, item_name,
			unit_price_cents, original_price_cents, quantity, delivered_qty,
			notes, delivered_at, created_at, updated_at
		FROM menu_order_items WHERE order_id IN (%s) ORDER BY line_position ASC, created_at ASC, id ASC`, strings.Join(placeholders, ","))
	rows, err := r.db.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		it, err := scanMenuOrderItem(rows)
		if err != nil {
			return nil, err
		}
		out[it.OrderID] = append(out[it.OrderID], *it)
	}
	return out, rows.Err()
}

func (r *Repository) ListMenuOrders(ctx context.Context, venueID, statusFilter string, limit int) ([]MenuOrder, error) {
	if limit <= 0 {
		limit = 100
	}
	var rows *sql.Rows
	var err error
	if st, ok := normalizeMenuOrderStatus(statusFilter); ok {
		rows, err = r.db.Query(ctx, `
			SELECT id, venue_id, workspace_id, order_date, seq_number, order_code, public_token,
				table_id, table_code, customer_name, customer_notes, locale, status,
				promo_code_used, discount_id, discount_label, subtotal_cents, discount_cents,
				service_charge_cents, total_cents, payment_status, created_at, updated_at, served_at, paid_at
			FROM menu_orders WHERE venue_id = ? AND status = ? ORDER BY created_at DESC LIMIT ?`, venueID, st, limit)
	} else {
		rows, err = r.db.Query(ctx, `
			SELECT id, venue_id, workspace_id, order_date, seq_number, order_code, public_token,
				table_id, table_code, customer_name, customer_notes, locale, status,
				promo_code_used, discount_id, discount_label, subtotal_cents, discount_cents,
				service_charge_cents, total_cents, payment_status, created_at, updated_at, served_at, paid_at
			FROM menu_orders WHERE venue_id = ? ORDER BY created_at DESC LIMIT ?`, venueID, limit)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	orders := []MenuOrder{}
	ids := make([]string, 0)
	for rows.Next() {
		o, err := scanMenuOrder(rows)
		if err != nil {
			return nil, err
		}
		orders = append(orders, *o)
		ids = append(ids, o.ID)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	itemsMap, err := r.loadOrderItemsMap(ctx, ids)
	if err != nil {
		return nil, err
	}
	for i := range orders {
		if list, ok := itemsMap[orders[i].ID]; ok {
			orders[i].Items = list
		}
	}
	return orders, nil
}

func (r *Repository) getMenuOrderByClause(ctx context.Context, where string, arg any) (*MenuOrder, error) {
	row := r.db.QueryRow(ctx, `
		SELECT id, venue_id, workspace_id, order_date, seq_number, order_code, public_token,
			table_id, table_code, customer_name, customer_notes, locale, status,
			promo_code_used, discount_id, discount_label, subtotal_cents, discount_cents,
			service_charge_cents, total_cents, payment_status, created_at, updated_at, served_at, paid_at
		FROM menu_orders WHERE `+where, arg)
	o, err := scanMenuOrder(row)
	if err != nil {
		return nil, err
	}
	itemsMap, err := r.loadOrderItemsMap(ctx, []string{o.ID})
	if err != nil {
		return nil, err
	}
	if list, ok := itemsMap[o.ID]; ok {
		o.Items = list
	}
	return o, nil
}

func (r *Repository) GetMenuOrder(ctx context.Context, id string) (*MenuOrder, error) {
	return r.getMenuOrderByClause(ctx, "id = ?", id)
}

func (r *Repository) GetMenuOrderByToken(ctx context.Context, token string) (*MenuOrder, error) {
	return r.getMenuOrderByClause(ctx, "public_token = ?", strings.TrimSpace(token))
}

func (r *Repository) UpdateMenuOrderStatus(ctx context.Context, orderID, workspaceID, status string) (*MenuOrder, error) {
	norm, ok := normalizeMenuOrderStatus(status)
	if !ok {
		return nil, ErrMenuInvalidStatus
	}
	now := nowRFC3339()

	tx, err := r.db.SQL.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	locked, err := r.lockCheckout(ctx, tx, orderID, workspaceID)
	if err != nil {
		return nil, err
	}
	curRow := tx.QueryRowContext(ctx, r.db.Rebind(`
		SELECT id, venue_id, workspace_id, order_date, seq_number, order_code, public_token,
			table_id, table_code, customer_name, customer_notes, locale, status,
			promo_code_used, discount_id, discount_label, subtotal_cents, discount_cents,
			service_charge_cents, total_cents, payment_status, created_at, updated_at, served_at, paid_at
		FROM menu_orders WHERE id = ? AND workspace_id = ?`), orderID, workspaceID)
	cur, err := scanMenuOrder(curRow)
	if err != nil {
		return nil, err
	}
	if locked && (norm == "cancelled" && cur.PaymentStatus != "refunded" || norm == "paid" && cur.PaymentStatus != "paid") {
		return nil, ErrCheckoutChanged
	}

	servedAt := cur.ServedAt
	paidAt := cur.PaidAt
	payStatus := cur.PaymentStatus
	if norm == "served" && servedAt == "" {
		servedAt = now
	}
	if norm == "paid" {
		payStatus = "paid"
		if paidAt == "" {
			paidAt = now
		}
		if servedAt == "" {
			servedAt = now
		}
	}
	if _, err := tx.ExecContext(ctx, r.db.Rebind(`
		UPDATE menu_orders SET status=?, payment_status=?, served_at=?, paid_at=?, updated_at=?
		WHERE id=? AND workspace_id=?`),
		norm, payStatus, servedAt, paidAt, now, orderID, workspaceID); err != nil {
		return nil, err
	}
	if norm == "served" || norm == "paid" {
		if _, err := tx.ExecContext(ctx, r.db.Rebind(`
			UPDATE menu_order_items SET delivered_qty = quantity, delivered_at = CASE WHEN delivered_at = '' THEN ? ELSE delivered_at END, updated_at = ?
			WHERE order_id = ? AND delivered_qty < quantity`), now, now, orderID); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return r.GetMenuOrder(ctx, orderID)
}

func (r *Repository) ApplyMenuOrderDiscount(ctx context.Context, orderID, workspaceID string, discountCents int, label string) (*MenuOrder, error) {
	if discountCents < 0 {
		discountCents = 0
	}
	now := nowRFC3339()

	tx, err := r.db.SQL.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	locked, err := r.lockCheckout(ctx, tx, orderID, workspaceID)
	if err != nil {
		return nil, err
	}
	curRow := tx.QueryRowContext(ctx, r.db.Rebind(`
		SELECT id, venue_id, workspace_id, order_date, seq_number, order_code, public_token,
			table_id, table_code, customer_name, customer_notes, locale, status,
			promo_code_used, discount_id, discount_label, subtotal_cents, discount_cents,
			service_charge_cents, total_cents, payment_status, created_at, updated_at, served_at, paid_at
		FROM menu_orders WHERE id = ? AND workspace_id = ?`), orderID, workspaceID)
	cur, err := scanMenuOrder(curRow)
	if err != nil {
		return nil, err
	}
	if locked {
		return nil, ErrCheckoutChanged
	}

	if discountCents > cur.SubtotalCents {
		discountCents = cur.SubtotalCents
	}
	total := cur.SubtotalCents - discountCents + cur.ServiceChargeCents
	if total < 0 {
		total = 0
	}
	lbl := strings.TrimSpace(label)
	if lbl == "" && discountCents > 0 {
		lbl = "Custom discount"
	}
	if _, err := tx.ExecContext(ctx, r.db.Rebind(`
		UPDATE menu_orders SET discount_cents=?, discount_label=?, total_cents=?, updated_at=?
		WHERE id=? AND workspace_id=?`),
		discountCents, lbl, total, now, orderID, workspaceID); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return r.GetMenuOrder(ctx, orderID)
}

func (r *Repository) UpdateMenuOrderItemDelivery(ctx context.Context, orderItemID, workspaceID string, delta int, explicitQty *int, deliverAll bool) (*MenuOrder, error) {
	now := nowRFC3339()

	tx, err := r.db.SQL.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	row := tx.QueryRowContext(ctx, r.db.Rebind(`
		SELECT id, order_id, venue_id, workspace_id, item_id, item_name,
			unit_price_cents, original_price_cents, quantity, delivered_qty,
			notes, delivered_at, created_at, updated_at
		FROM menu_order_items WHERE id = ? AND workspace_id = ?`), orderItemID, workspaceID)
	item, err := scanMenuOrderItem(row)
	if err != nil {
		return nil, err
	}
	orderID := item.OrderID

	nextQty := item.DeliveredQty + delta
	if deliverAll {
		nextQty = item.Quantity
	} else if explicitQty != nil {
		nextQty = *explicitQty
	}
	if nextQty < 0 {
		nextQty = 0
	}
	if nextQty > item.Quantity {
		nextQty = item.Quantity
	}
	deliveredAt := ""
	if nextQty > 0 {
		if item.DeliveredAt != "" {
			deliveredAt = item.DeliveredAt
		} else {
			deliveredAt = now
		}
	}
	if _, err := tx.ExecContext(ctx, r.db.Rebind(`
		UPDATE menu_order_items SET delivered_qty=?, delivered_at=?, updated_at=? WHERE id=?`),
		nextQty, deliveredAt, now, item.ID); err != nil {
		return nil, err
	}

	var undelivered int
	if err := tx.QueryRowContext(ctx, r.db.Rebind(`
		SELECT COUNT(*) FROM menu_order_items WHERE order_id = ? AND delivered_qty < quantity`), orderID).Scan(&undelivered); err != nil {
		return nil, err
	}
	if undelivered == 0 {
		if _, err := tx.ExecContext(ctx, r.db.Rebind(`
			UPDATE menu_orders SET
				status = CASE WHEN status IN ('pending','confirmed','preparing','ready') THEN 'served' ELSE status END,
				served_at = CASE WHEN served_at = '' THEN ? ELSE served_at END,
				updated_at = ?
			WHERE id = ?`), now, now, orderID); err != nil {
			return nil, err
		}
	} else if nextQty > 0 {
		if _, err := tx.ExecContext(ctx, r.db.Rebind(`
			UPDATE menu_orders SET
				status = CASE WHEN status = 'pending' THEN 'preparing' ELSE status END,
				updated_at = ?
			WHERE id = ?`), now, orderID); err != nil {
			return nil, err
		}
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return r.GetMenuOrder(ctx, orderID)
}

func (r *Repository) GetMenuVenueDetail(ctx context.Context, venueID string) (*MenuVenueDetail, error) {
	venue, err := r.GetMenuVenue(ctx, venueID)
	if err != nil {
		return nil, err
	}
	cats, err := r.ListMenuCategories(ctx, venue.ID)
	if err != nil {
		return nil, err
	}
	items, err := r.ListMenuItems(ctx, venue.ID)
	if err != nil {
		return nil, err
	}
	tables, err := r.ListMenuTables(ctx, venue.ID)
	if err != nil {
		return nil, err
	}
	promos, err := r.ListMenuPromotions(ctx, venue.ID)
	if err != nil {
		return nil, err
	}
	orders, err := r.ListMenuOrders(ctx, venue.ID, "", 100)
	if err != nil {
		return nil, err
	}

	today := ServiceDateForLocation(venue.Timezone, time.Now().UTC())
	stats := MenuVenueStats{OrderDate: today}
	for _, it := range items {
		if it.Featured && it.Available {
			stats.FeaturedCount++
		}
	}
	now := time.Now().UTC()
	for _, p := range promos {
		if isPromoWindowActive(p, now) {
			stats.ActivePromos++
		}
	}
	for _, o := range orders {
		if o.OrderDate != today {
			continue
		}
		stats.TotalOrders++
		switch o.Status {
		case "pending", "confirmed":
			stats.PendingCount++
		case "preparing":
			stats.PreparingCount++
		case "ready":
			stats.ReadyCount++
		case "served":
			stats.ServedCount++
		case "paid":
			stats.PaidCount++
		}
		if o.Status != "cancelled" {
			stats.NetRevenue += o.TotalCents
		}
	}

	return &MenuVenueDetail{
		Venue:      *venue,
		Categories: cats,
		Items:      items,
		Tables:     tables,
		Promotions: promos,
		Orders:     orders,
		Stats:      stats,
	}, nil
}

func (r *Repository) GetPublicMenuStateBySlug(ctx context.Context, slug string) (*PublicMenuState, error) {
	venue, err := r.GetMenuVenueBySlug(ctx, slug)
	if err != nil {
		return nil, err
	}
	cats, err := r.ListMenuCategories(ctx, venue.ID)
	if err != nil {
		return nil, err
	}
	visibleCats := make([]MenuCategory, 0, len(cats))
	visibleCatSet := make(map[string]struct{}, len(cats))
	for _, c := range cats {
		if c.Visible {
			visibleCats = append(visibleCats, c)
			visibleCatSet[c.ID] = struct{}{}
		}
	}
	allItems, err := r.ListMenuItems(ctx, venue.ID)
	if err != nil {
		return nil, err
	}
	items := make([]MenuItem, 0, len(allItems))
	featured := make([]MenuItem, 0)
	for _, it := range allItems {
		if _, ok := visibleCatSet[it.CategoryID]; !ok {
			continue
		}
		items = append(items, it)
		if it.Featured && it.Available {
			featured = append(featured, it)
		}
	}
	allPromos, err := r.ListMenuPromotions(ctx, venue.ID)
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	activePromos := make([]MenuPromotion, 0, len(allPromos))
	for _, p := range allPromos {
		if isPromoWindowActive(p, now) {
			activePromos = append(activePromos, p)
		}
	}
	allTables, err := r.ListMenuTables(ctx, venue.ID)
	if err != nil {
		return nil, err
	}
	activeTables := make([]MenuTable, 0, len(allTables))
	for _, t := range allTables {
		if t.Active {
			activeTables = append(activeTables, t)
		}
	}
	return &PublicMenuState{
		Venue:         *venue,
		Categories:    visibleCats,
		Items:         items,
		FeaturedItems: featured,
		Promotions:    activePromos,
		Tables:        activeTables,
		UpdatedAt:     nowRFC3339(),
	}, nil
}

// VenueReferencesMedia verifies that mediaID belongs to the venue's workspace and is explicitly linked
// as venue logo/cover or as an item image in that menu venue before serving publicly.
func (r *Repository) VenueReferencesMedia(ctx context.Context, slug, mediaID string) (bool, error) {
	normSlug := NormalizeQueueSlug(slug)
	var cnt int
	err := r.db.QueryRow(ctx, `
		SELECT COUNT(*) FROM menu_venues v
		WHERE v.slug = ? AND (
			v.logo_media_id = ? OR v.cover_media_id = ? OR EXISTS (
				SELECT 1 FROM menu_items i WHERE i.venue_id = v.id AND i.image_media_id = ?
			)
		)`, normSlug, mediaID, mediaID, mediaID).Scan(&cnt)
	if err != nil {
		return false, err
	}
	return cnt > 0, nil
}

func (r *Repository) GetMenuAnalytics(ctx context.Context, venueID, dateFrom, dateTo string) (*MenuAnalytics, error) {
	venue, err := r.GetMenuVenue(ctx, venueID)
	if err != nil {
		return nil, err
	}
	today := ServiceDateForLocation(venue.Timezone, time.Now().UTC())
	if strings.TrimSpace(dateFrom) == "" {
		dateFrom = today
	}
	if strings.TrimSpace(dateTo) == "" {
		dateTo = today
	}
	rows, err := r.db.Query(ctx, `
		SELECT id, venue_id, workspace_id, order_date, seq_number, order_code, public_token,
			table_id, table_code, customer_name, customer_notes, locale, status,
			promo_code_used, discount_id, discount_label, subtotal_cents, discount_cents,
			service_charge_cents, total_cents, payment_status, created_at, updated_at, served_at, paid_at
		FROM menu_orders
		WHERE venue_id = ? AND order_date >= ? AND order_date <= ?
		ORDER BY created_at DESC`, venue.ID, dateFrom, dateTo)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	orders := []MenuOrder{}
	ids := make([]string, 0)
	for rows.Next() {
		o, err := scanMenuOrder(rows)
		if err != nil {
			return nil, err
		}
		orders = append(orders, *o)
		ids = append(ids, o.ID)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	itemsMap, err := r.loadOrderItemsMap(ctx, ids)
	if err != nil {
		return nil, err
	}
	for i := range orders {
		if list, ok := itemsMap[orders[i].ID]; ok {
			orders[i].Items = list
		}
	}

	out := &MenuAnalytics{
		VenueID:  venue.ID,
		Currency: venue.Currency,
		DateFrom: dateFrom,
		DateTo:   dateTo,
		TopItems: []MenuTopItemAnalytics{},
		Orders:   orders,
	}
	topMap := make(map[string]*MenuTopItemAnalytics)
	activeOrders := 0
	for _, o := range orders {
		out.TotalOrders++
		if o.Status == "cancelled" {
			out.CancelledCount++
			continue
		}
		activeOrders++
		out.GrossCents += o.SubtotalCents + o.ServiceChargeCents
		out.DiscountCents += o.DiscountCents
		out.NetCents += o.TotalCents
		for _, ln := range o.Items {
			out.ItemsOrdered += ln.Quantity
			out.ItemsDelivered += ln.DeliveredQty
			entry, ok := topMap[ln.ItemID]
			if !ok {
				entry = &MenuTopItemAnalytics{ItemID: ln.ItemID, ItemName: ln.ItemName}
				topMap[ln.ItemID] = entry
			}
			entry.QtyOrdered += ln.Quantity
			entry.QtyDelivered += ln.DeliveredQty
			entry.RevenueCents += ln.UnitPriceCents * ln.Quantity
		}
	}
	if activeOrders > 0 {
		out.AvgTicketCents = out.NetCents / activeOrders
	}
	for _, entry := range topMap {
		out.TopItems = append(out.TopItems, *entry)
	}
	sort.Slice(out.TopItems, func(i, j int) bool {
		if out.TopItems[i].QtyOrdered != out.TopItems[j].QtyOrdered {
			return out.TopItems[i].QtyOrdered > out.TopItems[j].QtyOrdered
		}
		return out.TopItems[i].RevenueCents > out.TopItems[j].RevenueCents
	})
	if len(out.TopItems) > 20 {
		out.TopItems = out.TopItems[:20]
	}
	if len(out.Orders) > 250 {
		out.Orders = out.Orders[:250]
	}
	return out, nil
}
