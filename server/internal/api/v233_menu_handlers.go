package api

import (
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/whysignage/whysignage-core/pkg/protocol"
	"github.com/whysignage/whysignage-core/pkg/qrcode"
	"github.com/whysignage/whysignage-core/server/internal/db"
	"github.com/whysignage/whysignage-core/server/internal/rbac"
)

type menuSSEBroker struct {
	mu      sync.RWMutex
	clients map[string]map[chan string]struct{}
}

func newMenuSSEBroker() *menuSSEBroker {
	return &menuSSEBroker{
		clients: make(map[string]map[chan string]struct{}),
	}
}

func (b *menuSSEBroker) Subscribe(topic string) (chan string, func()) {
	ch := make(chan string, 16)
	b.mu.Lock()
	if b.clients[topic] == nil {
		b.clients[topic] = make(map[chan string]struct{})
	}
	b.clients[topic][ch] = struct{}{}
	b.mu.Unlock()
	return ch, func() {
		b.mu.Lock()
		if subs := b.clients[topic]; subs != nil {
			delete(subs, ch)
			if len(subs) == 0 {
				delete(b.clients, topic)
			}
		}
		b.mu.Unlock()
		close(ch)
	}
}

func (b *menuSSEBroker) Publish(topic, event string) {
	b.mu.RLock()
	subs := b.clients[topic]
	targets := make([]chan string, 0, len(subs))
	for ch := range subs {
		targets = append(targets, ch)
	}
	b.mu.RUnlock()
	for _, ch := range targets {
		select {
		case ch <- event:
		default:
		}
	}
}

func (s *Server) registerV233MenuRoutes(mux *http.ServeMux) {
	s.registerCheckout(mux)
	// Authenticated Backoffice & Hospitality Staff Endpoints
	mux.HandleFunc("GET /api/v1/menu/venues", s.requireAnyPermission(s.handleListMenuVenues, rbac.PermMenuRead, rbac.PermDevicesRead))
	mux.HandleFunc("POST /api/v1/menu/venues", s.requireAnyPermission(s.handleCreateMenuVenue, rbac.PermMenuManage, rbac.PermWorkspaceManage))
	mux.HandleFunc("GET /api/v1/menu/venues/{id}", s.requireAnyPermission(s.handleGetMenuVenue, rbac.PermMenuRead, rbac.PermDevicesRead))
	mux.HandleFunc("PUT /api/v1/menu/venues/{id}", s.requireAnyPermission(s.handleUpdateMenuVenue, rbac.PermMenuManage, rbac.PermWorkspaceManage))
	mux.HandleFunc("DELETE /api/v1/menu/venues/{id}", s.requireAnyPermission(s.handleDeleteMenuVenue, rbac.PermMenuManage, rbac.PermWorkspaceManage))

	mux.HandleFunc("POST /api/v1/menu/venues/{id}/categories", s.requireAnyPermission(s.handleCreateMenuCategory, rbac.PermMenuManage, rbac.PermTemplatesWrite))
	mux.HandleFunc("PUT /api/v1/menu/categories/{id}", s.requireAnyPermission(s.handleUpdateMenuCategory, rbac.PermMenuManage, rbac.PermTemplatesWrite))
	mux.HandleFunc("DELETE /api/v1/menu/categories/{id}", s.requireAnyPermission(s.handleDeleteMenuCategory, rbac.PermMenuManage, rbac.PermTemplatesWrite))

	mux.HandleFunc("POST /api/v1/menu/venues/{id}/items", s.requireAnyPermission(s.handleCreateMenuItem, rbac.PermMenuManage, rbac.PermTemplatesWrite))
	mux.HandleFunc("PUT /api/v1/menu/items/{id}", s.requireAnyPermission(s.handleUpdateMenuItem, rbac.PermMenuManage, rbac.PermMenuOperate, rbac.PermTemplatesWrite))
	mux.HandleFunc("DELETE /api/v1/menu/items/{id}", s.requireAnyPermission(s.handleDeleteMenuItem, rbac.PermMenuManage, rbac.PermTemplatesWrite))

	mux.HandleFunc("POST /api/v1/menu/venues/{id}/tables", s.requireAnyPermission(s.handleCreateMenuTable, rbac.PermMenuManage, rbac.PermWorkspaceManage))
	mux.HandleFunc("PUT /api/v1/menu/tables/{id}", s.requireAnyPermission(s.handleUpdateMenuTable, rbac.PermMenuManage, rbac.PermWorkspaceManage))
	mux.HandleFunc("DELETE /api/v1/menu/tables/{id}", s.requireAnyPermission(s.handleDeleteMenuTable, rbac.PermMenuManage, rbac.PermWorkspaceManage))

	mux.HandleFunc("POST /api/v1/menu/venues/{id}/promotions", s.requireAnyPermission(s.handleCreateMenuPromotion, rbac.PermMenuManage, rbac.PermTemplatesWrite))
	mux.HandleFunc("PUT /api/v1/menu/promotions/{id}", s.requireAnyPermission(s.handleUpdateMenuPromotion, rbac.PermMenuManage, rbac.PermTemplatesWrite))
	mux.HandleFunc("DELETE /api/v1/menu/promotions/{id}", s.requireAnyPermission(s.handleDeleteMenuPromotion, rbac.PermMenuManage, rbac.PermTemplatesWrite))

	mux.HandleFunc("GET /api/v1/menu/venues/{id}/orders", s.requireAnyPermission(s.handleListMenuOrders, rbac.PermMenuRead, rbac.PermDevicesRead))
	mux.HandleFunc("POST /api/v1/menu/venues/{id}/orders", s.requireAnyPermission(s.handleCreateManualMenuOrder, rbac.PermMenuOperate, rbac.PermMenuManage, rbac.PermDevicesWrite))
	mux.HandleFunc("POST /api/v1/menu/orders/{id}/status", s.requireAnyPermission(s.handleUpdateMenuOrderStatus, rbac.PermMenuOperate, rbac.PermMenuManage, rbac.PermDevicesWrite))
	mux.HandleFunc("POST /api/v1/menu/orders/{id}/discount", s.requireAnyPermission(s.handleApplyMenuOrderDiscount, rbac.PermMenuOperate, rbac.PermMenuManage, rbac.PermWorkspaceManage))
	mux.HandleFunc("POST /api/v1/menu/order-items/{id}/deliver", s.requireAnyPermission(s.handleUpdateMenuOrderItemDelivery, rbac.PermMenuOperate, rbac.PermMenuManage, rbac.PermDevicesWrite))

	mux.HandleFunc("GET /api/v1/menu/venues/{id}/analytics", s.requireAnyPermission(s.handleMenuAnalytics, rbac.PermMenuRead, rbac.PermAnalyticsRead, rbac.PermDevicesRead))
	mux.HandleFunc("GET /api/v1/menu/venues/{id}/export.csv", s.requireAnyPermission(s.handleMenuExportCSV, rbac.PermMenuRead, rbac.PermAnalyticsRead, rbac.PermDevicesRead))
	mux.HandleFunc("POST /api/v1/menu/venues/{id}/quick-playlist", s.requireAnyPermission(s.handleMenuQuickPlaylist, rbac.PermPlaylistsWrite, rbac.PermMenuManage))

	// Public Customer Menu, QR Download, Scoped Media, Live Ordering & Board Endpoints
	mux.HandleFunc("GET /api/v1/public/menu/{slug}/state", s.handlePublicMenuState)
	mux.HandleFunc("GET /api/v1/public/menu/{slug}/stream", s.handlePublicMenuStream)
	mux.HandleFunc("GET /api/v1/public/menu/{slug}/qr.svg", s.handlePublicMenuQRSVG)
	mux.HandleFunc("GET /api/v1/public/menu/{slug}/media/{mediaID}", s.handlePublicMenuMedia)
	mux.HandleFunc("POST /api/v1/public/menu/{slug}/orders", s.handlePublicCreateMenuOrder)
	mux.HandleFunc("GET /api/v1/public/menu-order/{token}", s.handlePublicMenuOrderStatus)
	mux.HandleFunc("GET /api/v1/public/menu-order/{token}/stream", s.handlePublicMenuOrderStream)

	mux.HandleFunc("GET /menu/board/{slug}", s.handleMenuBoardPage)
	mux.HandleFunc("GET /menu/order/{token}", s.handleMenuOrderPage)
	mux.HandleFunc("GET /menu/{slug}", s.handleMenuPublicPage)
}

func (s *Server) broadcastMenuChanged(workspaceID, venueID, event string, order *db.MenuOrder) {
	if s.menuSSE != nil {
		if venueID != "" {
			s.menuSSE.Publish("venue:"+venueID, event)
		}
		if order != nil && order.PublicToken != "" {
			s.menuSSE.Publish("order:"+order.PublicToken, event)
		}
	}
	payload := map[string]any{
		"venue_id": venueID,
		"event":    event,
	}
	if order != nil {
		payload["order_id"] = order.ID
		payload["order_code"] = order.OrderCode
		payload["table_code"] = order.TableCode
		payload["status"] = order.Status
		payload["total_cents"] = order.TotalCents
	}
	s.hub.BroadcastWorkspace(workspaceID, "menu_updated", payload)
}

func (s *Server) resolveMenuPublicURL(r *http.Request, venue *db.MenuVenue, tableCode, locale string) string {
	base := strings.TrimRight(strings.TrimSpace(venue.PublicBaseURL), "/")
	if base == "" {
		scheme := "http"
		if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
			scheme = "https"
		}
		if host := strings.TrimSpace(r.Host); host != "" {
			base = scheme + "://" + host
		}
	}
	u := base + "/menu/" + url.PathEscape(venue.Slug)
	q := url.Values{}
	if normTbl := db.NormalizeMenuTableCode(tableCode); normTbl != "" {
		q.Set("table", normTbl)
	}
	if normLoc, ok := normalizeSupportedLocale(locale); ok {
		q.Set("locale", normLoc)
	}
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	return u
}

func (s *Server) handleListMenuVenues(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	venues, err := s.repo.ListMenuVenues(r.Context(), claims.WorkspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, venues)
}

func (s *Server) handleCreateMenuVenue(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	var req struct {
		Name               string `json:"name"`
		Slug               string `json:"slug"`
		Tagline            string `json:"tagline"`
		Description        string `json:"description"`
		Timezone           string `json:"timezone"`
		Currency           string `json:"currency"`
		DefaultLocale      string `json:"default_locale"`
		Status             string `json:"status"`
		OrderingEnabled    *bool  `json:"ordering_enabled"`
		RequireTableCode   bool   `json:"require_table_code"`
		PublicBaseURL      string `json:"public_base_url"`
		WebsiteURL         string `json:"website_url"`
		Theme              string `json:"theme"`
		AccentColor        string `json:"accent_color"`
		LogoMediaID        string `json:"logo_media_id"`
		CoverMediaID       string `json:"cover_media_id"`
		ServiceChargeCents int    `json:"service_charge_cents"`
		TaxIncluded        *bool  `json:"tax_included"`
		WelcomeMessage     string `json:"welcome_message"`
		BoardFooter        string `json:"board_footer"`
		OrderQRMode        string `json:"order_qr_mode"`
		OrderQRTTLSec      int    `json:"order_qr_ttl_sec"`
		OrderSessionTTLSec int    `json:"order_session_ttl_sec"`
		SeedDefaults       *bool  `json:"seed_defaults"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	ordering := true
	if req.OrderingEnabled != nil {
		ordering = *req.OrderingEnabled
	}
	taxInc := true
	if req.TaxIncluded != nil {
		taxInc = *req.TaxIncluded
	}
	seed := true
	if req.SeedDefaults != nil {
		seed = *req.SeedDefaults
	}
	v := &db.MenuVenue{
		WorkspaceID:        claims.WorkspaceID,
		Slug:               req.Slug,
		Name:               req.Name,
		Tagline:            req.Tagline,
		Description:        req.Description,
		Timezone:           req.Timezone,
		Currency:           req.Currency,
		DefaultLocale:      req.DefaultLocale,
		Status:             req.Status,
		OrderingEnabled:    ordering,
		RequireTableCode:   req.RequireTableCode,
		PublicBaseURL:      req.PublicBaseURL,
		WebsiteURL:         req.WebsiteURL,
		Theme:              req.Theme,
		AccentColor:        req.AccentColor,
		LogoMediaID:        req.LogoMediaID,
		CoverMediaID:       req.CoverMediaID,
		ServiceChargeCents: req.ServiceChargeCents,
		TaxIncluded:        taxInc,
		WelcomeMessage:     req.WelcomeMessage,
		BoardFooter:        req.BoardFooter,
		OrderQRMode:        req.OrderQRMode,
		OrderQRTTLSec:      req.OrderQRTTLSec,
		OrderSessionTTLSec: req.OrderSessionTTLSec,
	}
	if err := s.repo.CreateMenuVenue(r.Context(), v, seed); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	detail, err := s.repo.GetMenuVenueDetail(r.Context(), v.ID)
	if err != nil {
		writeJSON(w, http.StatusCreated, v)
		return
	}
	s.broadcastMenuChanged(claims.WorkspaceID, v.ID, "venue_created", nil)
	writeJSON(w, http.StatusCreated, detail)
}

func (s *Server) handleGetMenuVenue(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	detail, err := s.repo.GetMenuVenueDetail(r.Context(), r.PathValue("id"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "menu venue not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if detail.Venue.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusForbidden, "forbidden workspace")
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

func (s *Server) handleUpdateMenuVenue(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	existing, err := s.repo.GetMenuVenue(r.Context(), r.PathValue("id"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "menu venue not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if existing.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusForbidden, "forbidden workspace")
		return
	}
	var req struct {
		Slug               *string `json:"slug"`
		Name               *string `json:"name"`
		Tagline            *string `json:"tagline"`
		Description        *string `json:"description"`
		Timezone           *string `json:"timezone"`
		Currency           *string `json:"currency"`
		DefaultLocale      *string `json:"default_locale"`
		Status             *string `json:"status"`
		OrderingEnabled    *bool   `json:"ordering_enabled"`
		RequireTableCode   *bool   `json:"require_table_code"`
		PublicBaseURL      *string `json:"public_base_url"`
		WebsiteURL         *string `json:"website_url"`
		Theme              *string `json:"theme"`
		AccentColor        *string `json:"accent_color"`
		LogoMediaID        *string `json:"logo_media_id"`
		CoverMediaID       *string `json:"cover_media_id"`
		ServiceChargeCents *int    `json:"service_charge_cents"`
		TaxIncluded        *bool   `json:"tax_included"`
		WelcomeMessage     *string `json:"welcome_message"`
		BoardFooter        *string `json:"board_footer"`
		OrderQRMode        *string `json:"order_qr_mode"`
		OrderQRTTLSec      *int    `json:"order_qr_ttl_sec"`
		OrderSessionTTLSec *int    `json:"order_session_ttl_sec"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if req.Slug != nil {
		existing.Slug = *req.Slug
	}
	if req.Name != nil && strings.TrimSpace(*req.Name) != "" {
		existing.Name = *req.Name
	}
	if req.Tagline != nil {
		existing.Tagline = *req.Tagline
	}
	if req.Description != nil {
		existing.Description = *req.Description
	}
	if req.Timezone != nil {
		existing.Timezone = *req.Timezone
	}
	if req.Currency != nil {
		existing.Currency = *req.Currency
	}
	if req.DefaultLocale != nil {
		existing.DefaultLocale = *req.DefaultLocale
	}
	if req.Status != nil {
		existing.Status = *req.Status
	}
	if req.OrderingEnabled != nil {
		existing.OrderingEnabled = *req.OrderingEnabled
	}
	if req.RequireTableCode != nil {
		existing.RequireTableCode = *req.RequireTableCode
	}
	if req.PublicBaseURL != nil {
		existing.PublicBaseURL = *req.PublicBaseURL
	}
	if req.WebsiteURL != nil {
		existing.WebsiteURL = *req.WebsiteURL
	}
	if req.Theme != nil {
		existing.Theme = *req.Theme
	}
	if req.AccentColor != nil {
		existing.AccentColor = *req.AccentColor
	}
	if req.LogoMediaID != nil {
		existing.LogoMediaID = *req.LogoMediaID
	}
	if req.CoverMediaID != nil {
		existing.CoverMediaID = *req.CoverMediaID
	}
	if req.ServiceChargeCents != nil {
		existing.ServiceChargeCents = *req.ServiceChargeCents
	}
	if req.TaxIncluded != nil {
		existing.TaxIncluded = *req.TaxIncluded
	}
	if req.WelcomeMessage != nil {
		existing.WelcomeMessage = *req.WelcomeMessage
	}
	if req.BoardFooter != nil {
		existing.BoardFooter = *req.BoardFooter
	}
	if req.OrderQRMode != nil {
		existing.OrderQRMode = db.NormalizeQRSecurityMode(*req.OrderQRMode, existing.OrderQRMode)
	}
	if req.OrderQRTTLSec != nil && *req.OrderQRTTLSec > 0 {
		existing.OrderQRTTLSec = *req.OrderQRTTLSec
	}
	if req.OrderSessionTTLSec != nil && *req.OrderSessionTTLSec > 0 {
		existing.OrderSessionTTLSec = *req.OrderSessionTTLSec
	}
	if err := s.repo.UpdateMenuVenue(r.Context(), existing); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.broadcastMenuChanged(claims.WorkspaceID, existing.ID, "venue_updated", nil)
	writeJSON(w, http.StatusOK, existing)
}

func (s *Server) handleDeleteMenuVenue(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	id := r.PathValue("id")
	if err := s.repo.DeleteMenuVenue(r.Context(), id, claims.WorkspaceID); errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "menu venue not found")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.broadcastMenuChanged(claims.WorkspaceID, id, "venue_deleted", nil)
	writeJSON(w, http.StatusOK, map[string]any{"deleted": id})
}

func (s *Server) handleCreateMenuCategory(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	venue, err := s.repo.GetMenuVenue(r.Context(), r.PathValue("id"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "menu venue not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if venue.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusForbidden, "forbidden workspace")
		return
	}
	var req struct {
		Name         string                          `json:"name"`
		Description  string                          `json:"description"`
		Icon         string                          `json:"icon"`
		SortOrder    int                             `json:"sort_order"`
		Visible      *bool                           `json:"visible"`
		Translations map[string]db.MenuLocalizedText `json:"translations"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	vis := true
	if req.Visible != nil {
		vis = *req.Visible
	}
	c := &db.MenuCategory{
		VenueID:      venue.ID,
		WorkspaceID:  claims.WorkspaceID,
		Name:         req.Name,
		Description:  req.Description,
		Icon:         req.Icon,
		SortOrder:    req.SortOrder,
		Visible:      vis,
		Translations: req.Translations,
	}
	if err := s.repo.CreateMenuCategory(r.Context(), c); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.broadcastMenuChanged(claims.WorkspaceID, venue.ID, "category_created", nil)
	writeJSON(w, http.StatusCreated, c)
}

func (s *Server) handleUpdateMenuCategory(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	existing, err := s.repo.GetMenuCategory(r.Context(), r.PathValue("id"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "category not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if existing.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusForbidden, "forbidden workspace")
		return
	}
	var req struct {
		Name         *string                          `json:"name"`
		Description  *string                          `json:"description"`
		Icon         *string                          `json:"icon"`
		SortOrder    *int                             `json:"sort_order"`
		Visible      *bool                            `json:"visible"`
		Translations *map[string]db.MenuLocalizedText `json:"translations"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if req.Name != nil {
		existing.Name = *req.Name
	}
	if req.Description != nil {
		existing.Description = *req.Description
	}
	if req.Icon != nil {
		existing.Icon = *req.Icon
	}
	if req.SortOrder != nil {
		existing.SortOrder = *req.SortOrder
	}
	if req.Visible != nil {
		existing.Visible = *req.Visible
	}
	if req.Translations != nil {
		existing.Translations = *req.Translations
	}
	if err := s.repo.UpdateMenuCategory(r.Context(), existing); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.broadcastMenuChanged(claims.WorkspaceID, existing.VenueID, "category_updated", nil)
	writeJSON(w, http.StatusOK, existing)
}

func (s *Server) handleDeleteMenuCategory(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	existing, err := s.repo.GetMenuCategory(r.Context(), r.PathValue("id"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "category not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if existing.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusForbidden, "forbidden workspace")
		return
	}
	if err := s.repo.DeleteMenuCategory(r.Context(), existing.ID, claims.WorkspaceID); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.broadcastMenuChanged(claims.WorkspaceID, existing.VenueID, "category_deleted", nil)
	writeJSON(w, http.StatusOK, map[string]any{"deleted": existing.ID})
}

func (s *Server) handleCreateMenuItem(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	venue, err := s.repo.GetMenuVenue(r.Context(), r.PathValue("id"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "menu venue not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if venue.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusForbidden, "forbidden workspace")
		return
	}
	var req struct {
		CategoryID      string                          `json:"category_id"`
		SKU             string                          `json:"sku"`
		Name            string                          `json:"name"`
		Description     string                          `json:"description"`
		PriceCents      int                             `json:"price_cents"`
		PromoPriceCents int                             `json:"promo_price_cents"`
		PromoLabel      string                          `json:"promo_label"`
		ImageMediaID    string                          `json:"image_media_id"`
		ImageURL        string                          `json:"image_url"`
		Featured        bool                            `json:"featured"`
		Available       *bool                           `json:"available"`
		Calories        int                             `json:"calories"`
		PrepMinutes     int                             `json:"prep_minutes"`
		Allergens       []string                        `json:"allergens"`
		DietaryTags     []string                        `json:"dietary_tags"`
		Translations    map[string]db.MenuLocalizedText `json:"translations"`
		SortOrder       int                             `json:"sort_order"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	avail := true
	if req.Available != nil {
		avail = *req.Available
	}
	it := &db.MenuItem{
		VenueID:         venue.ID,
		CategoryID:      req.CategoryID,
		WorkspaceID:     claims.WorkspaceID,
		SKU:             req.SKU,
		Name:            req.Name,
		Description:     req.Description,
		PriceCents:      req.PriceCents,
		PromoPriceCents: req.PromoPriceCents,
		PromoLabel:      req.PromoLabel,
		ImageMediaID:    req.ImageMediaID,
		ImageURL:        req.ImageURL,
		Featured:        req.Featured,
		Available:       avail,
		Calories:        req.Calories,
		PrepMinutes:     req.PrepMinutes,
		Allergens:       req.Allergens,
		DietaryTags:     req.DietaryTags,
		Translations:    req.Translations,
		SortOrder:       req.SortOrder,
	}
	if err := s.repo.CreateMenuItem(r.Context(), it); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.broadcastMenuChanged(claims.WorkspaceID, venue.ID, "item_created", nil)
	writeJSON(w, http.StatusCreated, it)
}

func (s *Server) handleUpdateMenuItem(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	existing, err := s.repo.GetMenuItem(r.Context(), r.PathValue("id"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "menu item not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if existing.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusForbidden, "forbidden workspace")
		return
	}
	var req struct {
		CategoryID      *string                          `json:"category_id"`
		SKU             *string                          `json:"sku"`
		Name            *string                          `json:"name"`
		Description     *string                          `json:"description"`
		PriceCents      *int                             `json:"price_cents"`
		PromoPriceCents *int                             `json:"promo_price_cents"`
		PromoLabel      *string                          `json:"promo_label"`
		ImageMediaID    *string                          `json:"image_media_id"`
		ImageURL        *string                          `json:"image_url"`
		Featured        *bool                            `json:"featured"`
		Available       *bool                            `json:"available"`
		Calories        *int                             `json:"calories"`
		PrepMinutes     *int                             `json:"prep_minutes"`
		Allergens       *[]string                        `json:"allergens"`
		DietaryTags     *[]string                        `json:"dietary_tags"`
		Translations    *map[string]db.MenuLocalizedText `json:"translations"`
		SortOrder       *int                             `json:"sort_order"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if req.CategoryID != nil {
		existing.CategoryID = *req.CategoryID
	}
	if req.SKU != nil {
		existing.SKU = *req.SKU
	}
	if req.Name != nil {
		existing.Name = *req.Name
	}
	if req.Description != nil {
		existing.Description = *req.Description
	}
	if req.PriceCents != nil {
		existing.PriceCents = *req.PriceCents
	}
	if req.PromoPriceCents != nil {
		existing.PromoPriceCents = *req.PromoPriceCents
	}
	if req.PromoLabel != nil {
		existing.PromoLabel = *req.PromoLabel
	}
	if req.ImageMediaID != nil {
		existing.ImageMediaID = *req.ImageMediaID
	}
	if req.ImageURL != nil {
		existing.ImageURL = *req.ImageURL
	}
	if req.Featured != nil {
		existing.Featured = *req.Featured
	}
	if req.Available != nil {
		existing.Available = *req.Available
	}
	if req.Calories != nil {
		existing.Calories = *req.Calories
	}
	if req.PrepMinutes != nil {
		existing.PrepMinutes = *req.PrepMinutes
	}
	if req.Allergens != nil {
		existing.Allergens = *req.Allergens
	}
	if req.DietaryTags != nil {
		existing.DietaryTags = *req.DietaryTags
	}
	if req.Translations != nil {
		existing.Translations = *req.Translations
	}
	if req.SortOrder != nil {
		existing.SortOrder = *req.SortOrder
	}
	if err := s.repo.UpdateMenuItem(r.Context(), existing); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.broadcastMenuChanged(claims.WorkspaceID, existing.VenueID, "item_updated", nil)
	writeJSON(w, http.StatusOK, existing)
}

func (s *Server) handleDeleteMenuItem(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	existing, err := s.repo.GetMenuItem(r.Context(), r.PathValue("id"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "menu item not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if existing.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusForbidden, "forbidden workspace")
		return
	}
	if err := s.repo.DeleteMenuItem(r.Context(), existing.ID, claims.WorkspaceID); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.broadcastMenuChanged(claims.WorkspaceID, existing.VenueID, "item_deleted", nil)
	writeJSON(w, http.StatusOK, map[string]any{"deleted": existing.ID})
}

func (s *Server) handleCreateMenuTable(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	venue, err := s.repo.GetMenuVenue(r.Context(), r.PathValue("id"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "menu venue not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if venue.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusForbidden, "forbidden workspace")
		return
	}
	var req struct {
		Code   string `json:"code"`
		Name   string `json:"name"`
		Area   string `json:"area"`
		Seats  int    `json:"seats"`
		Active *bool  `json:"active"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	active := true
	if req.Active != nil {
		active = *req.Active
	}
	tbl := &db.MenuTable{
		VenueID:     venue.ID,
		WorkspaceID: claims.WorkspaceID,
		Code:        req.Code,
		Name:        req.Name,
		Area:        req.Area,
		Seats:       req.Seats,
		Active:      active,
	}
	if err := s.repo.CreateMenuTable(r.Context(), tbl); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.broadcastMenuChanged(claims.WorkspaceID, venue.ID, "table_created", nil)
	writeJSON(w, http.StatusCreated, tbl)
}

func (s *Server) handleUpdateMenuTable(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	existing, err := s.repo.GetMenuTable(r.Context(), r.PathValue("id"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "table not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if existing.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusForbidden, "forbidden workspace")
		return
	}
	var req struct {
		Code   *string `json:"code"`
		Name   *string `json:"name"`
		Area   *string `json:"area"`
		Seats  *int    `json:"seats"`
		Active *bool   `json:"active"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if req.Code != nil {
		existing.Code = *req.Code
	}
	if req.Name != nil {
		existing.Name = *req.Name
	}
	if req.Area != nil {
		existing.Area = *req.Area
	}
	if req.Seats != nil {
		existing.Seats = *req.Seats
	}
	if req.Active != nil {
		existing.Active = *req.Active
	}
	if err := s.repo.UpdateMenuTable(r.Context(), existing); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.broadcastMenuChanged(claims.WorkspaceID, existing.VenueID, "table_updated", nil)
	writeJSON(w, http.StatusOK, existing)
}

func (s *Server) handleDeleteMenuTable(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	existing, err := s.repo.GetMenuTable(r.Context(), r.PathValue("id"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "table not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if existing.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusForbidden, "forbidden workspace")
		return
	}
	if err := s.repo.DeleteMenuTable(r.Context(), existing.ID, claims.WorkspaceID); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.broadcastMenuChanged(claims.WorkspaceID, existing.VenueID, "table_deleted", nil)
	writeJSON(w, http.StatusOK, map[string]any{"deleted": existing.ID})
}

func (s *Server) handleCreateMenuPromotion(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	venue, err := s.repo.GetMenuVenue(r.Context(), r.PathValue("id"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "menu venue not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if venue.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusForbidden, "forbidden workspace")
		return
	}
	var req struct {
		Name             string   `json:"name"`
		Description      string   `json:"description"`
		BadgeText        string   `json:"badge_text"`
		PromoCode        string   `json:"promo_code"`
		DiscountType     string   `json:"discount_type"`
		DiscountValue    int      `json:"discount_value"`
		AppliesTo        string   `json:"applies_to"`
		TargetIDs        []string `json:"target_ids"`
		MinOrderCents    int      `json:"min_order_cents"`
		HighlightOnBoard *bool    `json:"highlight_on_board"`
		Active           *bool    `json:"active"`
		StartsAt         string   `json:"starts_at"`
		EndsAt           string   `json:"ends_at"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	hl := true
	if req.HighlightOnBoard != nil {
		hl = *req.HighlightOnBoard
	}
	active := true
	if req.Active != nil {
		active = *req.Active
	}
	p := &db.MenuPromotion{
		VenueID:          venue.ID,
		WorkspaceID:      claims.WorkspaceID,
		Name:             req.Name,
		Description:      req.Description,
		BadgeText:        req.BadgeText,
		PromoCode:        req.PromoCode,
		DiscountType:     req.DiscountType,
		DiscountValue:    req.DiscountValue,
		AppliesTo:        req.AppliesTo,
		TargetIDs:        req.TargetIDs,
		MinOrderCents:    req.MinOrderCents,
		HighlightOnBoard: hl,
		Active:           active,
		StartsAt:         req.StartsAt,
		EndsAt:           req.EndsAt,
	}
	if err := s.repo.CreateMenuPromotion(r.Context(), p); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.broadcastMenuChanged(claims.WorkspaceID, venue.ID, "promotion_created", nil)
	writeJSON(w, http.StatusCreated, p)
}

func (s *Server) handleUpdateMenuPromotion(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	existing, err := s.repo.GetMenuPromotion(r.Context(), r.PathValue("id"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "promotion not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if existing.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusForbidden, "forbidden workspace")
		return
	}
	var req struct {
		Name             *string   `json:"name"`
		Description      *string   `json:"description"`
		BadgeText        *string   `json:"badge_text"`
		PromoCode        *string   `json:"promo_code"`
		DiscountType     *string   `json:"discount_type"`
		DiscountValue    *int      `json:"discount_value"`
		AppliesTo        *string   `json:"applies_to"`
		TargetIDs        *[]string `json:"target_ids"`
		MinOrderCents    *int      `json:"min_order_cents"`
		HighlightOnBoard *bool     `json:"highlight_on_board"`
		Active           *bool     `json:"active"`
		StartsAt         *string   `json:"starts_at"`
		EndsAt           *string   `json:"ends_at"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if req.Name != nil {
		existing.Name = *req.Name
	}
	if req.Description != nil {
		existing.Description = *req.Description
	}
	if req.BadgeText != nil {
		existing.BadgeText = *req.BadgeText
	}
	if req.PromoCode != nil {
		existing.PromoCode = *req.PromoCode
	}
	if req.DiscountType != nil {
		existing.DiscountType = *req.DiscountType
	}
	if req.DiscountValue != nil {
		existing.DiscountValue = *req.DiscountValue
	}
	if req.AppliesTo != nil {
		existing.AppliesTo = *req.AppliesTo
	}
	if req.TargetIDs != nil {
		existing.TargetIDs = *req.TargetIDs
	}
	if req.MinOrderCents != nil {
		existing.MinOrderCents = *req.MinOrderCents
	}
	if req.HighlightOnBoard != nil {
		existing.HighlightOnBoard = *req.HighlightOnBoard
	}
	if req.Active != nil {
		existing.Active = *req.Active
	}
	if req.StartsAt != nil {
		existing.StartsAt = *req.StartsAt
	}
	if req.EndsAt != nil {
		existing.EndsAt = *req.EndsAt
	}
	if err := s.repo.UpdateMenuPromotion(r.Context(), existing); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.broadcastMenuChanged(claims.WorkspaceID, existing.VenueID, "promotion_updated", nil)
	writeJSON(w, http.StatusOK, existing)
}

func (s *Server) handleDeleteMenuPromotion(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	existing, err := s.repo.GetMenuPromotion(r.Context(), r.PathValue("id"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "promotion not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if existing.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusForbidden, "forbidden workspace")
		return
	}
	if err := s.repo.DeleteMenuPromotion(r.Context(), existing.ID, claims.WorkspaceID); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.broadcastMenuChanged(claims.WorkspaceID, existing.VenueID, "promotion_deleted", nil)
	writeJSON(w, http.StatusOK, map[string]any{"deleted": existing.ID})
}

func (s *Server) handleListMenuOrders(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	venue, err := s.repo.GetMenuVenue(r.Context(), r.PathValue("id"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "menu venue not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if venue.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusForbidden, "forbidden workspace")
		return
	}
	limit := 100
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil && parsed > 0 && parsed <= 500 {
			limit = parsed
		}
	}
	orders, err := s.repo.ListMenuOrders(r.Context(), venue.ID, r.URL.Query().Get("status"), limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, orders)
}

func (s *Server) handleCreateManualMenuOrder(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	venue, err := s.repo.GetMenuVenue(r.Context(), r.PathValue("id"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "menu venue not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if venue.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusForbidden, "forbidden workspace")
		return
	}
	var req db.CreateMenuOrderInput
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	req.VenueID = venue.ID
	req.Manual = true
	order, err := s.repo.CreateMenuOrder(r.Context(), req)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.broadcastMenuChanged(claims.WorkspaceID, venue.ID, "order_created", order)
	s.dispatchNotifications(claims.WorkspaceID, "menu_order_created", map[string]any{
		"venue_id":    venue.ID,
		"order_id":    order.ID,
		"order_code":  order.OrderCode,
		"table_code":  order.TableCode,
		"total_cents": order.TotalCents,
	})
	writeJSON(w, http.StatusCreated, order)
}

func (s *Server) handleUpdateMenuOrderStatus(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	var req struct {
		Status string `json:"status"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if strings.EqualFold(strings.TrimSpace(req.Status), "paid") {
		ctx := r.Context()
		existing, e := s.repo.GetMenuOrder(ctx, r.PathValue("id"))
		if e != nil || existing.WorkspaceID != claims.WorkspaceID {
			writeError(w, 404, "order not found")
			return
		}
		b, _, e := s.loadBill(ctx, existing)
		if e != nil {
			writeError(w, 500, "checkout unavailable")
			return
		}
		if b.Config.Mode != "off" && existing.PaymentStatus != "paid" {
			perms := s.resolveUserPermissions(ctx, claims)
			if !rbac.HasPermission(perms, rbac.PermPaymentsOperate) && !rbac.HasPermission(perms, rbac.PermWorkspaceManage) {
				writeError(w, 403, "cashier permission required")
				return
			}
			if !b.Config.Cash || b.Config.Mode == "demo" {
				writeError(w, 409, "use checkout controls")
				return
			}
		}
	}
	order, err := s.repo.UpdateMenuOrderStatus(r.Context(), r.PathValue("id"), claims.WorkspaceID, req.Status)
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "order not found")
		return
	}
	if errors.Is(err, db.ErrCheckoutChanged) {
		writeError(w, 409, err.Error())
		return
	}
	if errors.Is(err, db.ErrMenuInvalidStatus) {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.broadcastMenuChanged(claims.WorkspaceID, order.VenueID, "order_updated", order)
	s.dispatchNotifications(claims.WorkspaceID, "menu_order_updated", map[string]any{
		"venue_id":   order.VenueID,
		"order_id":   order.ID,
		"order_code": order.OrderCode,
		"status":     order.Status,
	})
	writeJSON(w, http.StatusOK, order)
}

func (s *Server) handleApplyMenuOrderDiscount(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	var req struct {
		DiscountCents int    `json:"discount_cents"`
		Label         string `json:"label"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	order, err := s.repo.ApplyMenuOrderDiscount(r.Context(), r.PathValue("id"), claims.WorkspaceID, req.DiscountCents, req.Label)
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "order not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.broadcastMenuChanged(claims.WorkspaceID, order.VenueID, "order_updated", order)
	writeJSON(w, http.StatusOK, order)
}

func (s *Server) handleUpdateMenuOrderItemDelivery(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	var req struct {
		Delta        int  `json:"delta"`
		DeliveredQty *int `json:"delivered_qty"`
		DeliverAll   bool `json:"deliver_all"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	order, err := s.repo.UpdateMenuOrderItemDelivery(r.Context(), r.PathValue("id"), claims.WorkspaceID, req.Delta, req.DeliveredQty, req.DeliverAll)
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "order item not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.broadcastMenuChanged(claims.WorkspaceID, order.VenueID, "order_updated", order)
	writeJSON(w, http.StatusOK, order)
}

func (s *Server) handleMenuAnalytics(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	venue, err := s.repo.GetMenuVenue(r.Context(), r.PathValue("id"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "menu venue not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if venue.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusForbidden, "forbidden workspace")
		return
	}
	an, err := s.repo.GetMenuAnalytics(r.Context(), venue.ID, r.URL.Query().Get("date_from"), r.URL.Query().Get("date_to"))
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, an)
}

func menuCSVCell(s string) string {
	if s == "" {
		return ""
	}
	switch s[0] {
	case '=', '+', '-', '@', '\t', '\r':
		return "'" + s
	}
	return s
}

func (s *Server) handleMenuExportCSV(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	venue, err := s.repo.GetMenuVenue(r.Context(), r.PathValue("id"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "menu venue not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if venue.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusForbidden, "forbidden workspace")
		return
	}
	an, err := s.repo.GetMenuAnalytics(r.Context(), venue.ID, r.URL.Query().Get("date_from"), r.URL.Query().Get("date_to"))
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="menu-%s-orders.csv"`, venue.Slug))
	cw := csv.NewWriter(w)
	_ = cw.Write([]string{
		"order_code", "order_date", "table_code", "status", "payment_status",
		"subtotal_cents", "discount_cents", "discount_label", "total_cents",
		"items_summary", "created_at",
	})
	for _, o := range an.Orders {
		parts := make([]string, 0, len(o.Items))
		for _, ln := range o.Items {
			parts = append(parts, fmt.Sprintf("%dx %s (%d/%d)", ln.Quantity, ln.ItemName, ln.DeliveredQty, ln.Quantity))
		}
		_ = cw.Write([]string{
			menuCSVCell(o.OrderCode),
			menuCSVCell(o.OrderDate),
			menuCSVCell(o.TableCode),
			menuCSVCell(o.Status),
			menuCSVCell(o.PaymentStatus),
			strconv.Itoa(o.SubtotalCents),
			strconv.Itoa(o.DiscountCents),
			menuCSVCell(o.DiscountLabel),
			strconv.Itoa(o.TotalCents),
			menuCSVCell(strings.Join(parts, "; ")),
			menuCSVCell(o.CreatedAt),
		})
	}
	cw.Flush()
}

func (s *Server) handleMenuQuickPlaylist(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	venue, err := s.repo.GetMenuVenue(r.Context(), r.PathValue("id"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "menu venue not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if venue.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusForbidden, "forbidden workspace")
		return
	}
	var req struct {
		Mode   string `json:"mode"` // featured | board | split
		Layout string `json:"layout"`
		Locale string `json:"locale"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&req)
	}
	mode := strings.ToLower(strings.TrimSpace(req.Mode))
	if mode != "board" && mode != "split" {
		mode = "featured"
	}
	boardPath := "/menu/board/" + url.PathEscape(venue.Slug)
	q := url.Values{}
	q.Set("mode", mode)
	if strings.EqualFold(strings.TrimSpace(req.Layout), "compact") {
		q.Set("layout", "compact")
	}
	if norm, ok := normalizeSupportedLocale(req.Locale); ok {
		q.Set("locale", norm)
	} else {
		q.Set("locale", venue.DefaultLocale)
	}
	boardPath += "?" + q.Encode()

	p := &db.Playlist{
		WorkspaceID: claims.WorkspaceID,
		Name:        "Menu Monitor · " + venue.Name,
		Items: []protocol.PlaylistItemSpec{
			{
				ID:         "menu-board-" + venue.Slug + "-" + mode,
				Type:       "url",
				URL:        boardPath,
				DurationMs: 3600000,
				Infinite:   true,
				Order:      1,
			},
		},
	}
	if err := s.repo.SavePlaylist(r.Context(), p); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, p)
}

func (s *Server) handlePublicMenuState(w http.ResponseWriter, r *http.Request) {
	state, err := s.repo.GetPublicMenuStateBySlug(r.Context(), r.PathValue("slug"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "menu not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	state.Venue.StaticAccessToken = ""
	writeJSON(w, http.StatusOK, state)
}

func (s *Server) handlePublicMenuStream(w http.ResponseWriter, r *http.Request) {
	if s.menuSSE == nil {
		writeError(w, http.StatusServiceUnavailable, "sse broker unavailable")
		return
	}
	state, err := s.repo.GetPublicMenuStateBySlug(r.Context(), r.PathValue("slug"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "menu not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	state.Venue.StaticAccessToken = ""
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	writeEvent := func(ev string, data any) {
		raw, _ := json.Marshal(data)
		_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev, string(raw))
		flusher.Flush()
	}

	writeEvent("menu_state", state)
	ch, unsub := s.menuSSE.Subscribe("venue:" + state.Venue.ID)
	defer unsub()

	keepalive := time.NewTicker(20 * time.Second)
	defer keepalive.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case <-keepalive.C:
			_, _ = fmt.Fprint(w, ": ping\n\n")
			flusher.Flush()
		case ev := <-ch:
			if updated, err := s.repo.GetPublicMenuStateBySlug(r.Context(), state.Venue.Slug); err == nil {
				updated.Venue.StaticAccessToken = ""
				writeEvent(ev, updated)
			}
		}
	}
}

func appendURLQueryParam(rawURL, key, val string) string {
	if val == "" {
		return rawURL
	}
	sep := "?"
	if strings.Contains(rawURL, "?") {
		sep = "&"
	}
	return rawURL + sep + url.QueryEscape(key) + "=" + url.QueryEscape(val)
}

func (s *Server) handlePublicMenuQRSVG(w http.ResponseWriter, r *http.Request) {
	venue, err := s.repo.GetMenuVenueBySlug(r.Context(), r.PathValue("slug"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "menu not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	tableCode := db.NormalizeMenuTableCode(r.URL.Query().Get("table"))
	locale := r.URL.Query().Get("locale")
	screenID := db.NormalizeQRScreenID(r.URL.Query().Get("screen_id"))
	download := r.URL.Query().Get("download") == "1"
	joinURL := s.resolveMenuPublicURL(r, venue, tableCode, locale)
	if venue.OrderQRMode == db.QRModeOneTimeDisplay && !download {
		tok, tErr := s.repo.IssueOrGetScreenQRToken(
			r.Context(), db.QRScopeMenuOrder, venue.WorkspaceID, venue.ID, venue.Slug,
			screenID, tableCode, locale, venue.OrderQRTTLSec, r.URL.Query().Get("refresh") == "1",
		)
		if tErr != nil {
			writeError(w, http.StatusInternalServerError, tErr.Error())
			return
		}
		joinURL = appendURLQueryParam(joinURL, "qt", tok.Token)
		w.Header().Set("X-WhySignage-QR-Token", tok.Token)
		w.Header().Set("X-WhySignage-Screen-ID", tok.ScreenID)
	} else if venue.OrderQRMode == db.QRModeStaticRevocable && venue.StaticAccessToken != "" {
		joinURL = appendURLQueryParam(joinURL, "st", venue.StaticAccessToken)
		w.Header().Set("X-WhySignage-Screen-ID", screenID)
	}
	svg, err := qrcode.RenderSVG(joinURL, 2)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "qr encode failed")
		return
	}
	w.Header().Set("Content-Type", "image/svg+xml; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if download {
		fname := "menu-" + venue.Slug
		if tableCode != "" {
			fname += "-" + strings.ToLower(tableCode)
		}
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s.svg"`, fname))
	}
	_, _ = w.Write([]byte(svg))
}

func (s *Server) handlePublicMenuMedia(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	mediaID := r.PathValue("mediaID")
	linked, err := s.repo.VenueReferencesMedia(r.Context(), slug, mediaID)
	if err != nil || !linked {
		writeError(w, http.StatusNotFound, "menu media not found")
		return
	}
	asset, err := s.repo.GetMediaAsset(r.Context(), mediaID)
	if err != nil {
		writeError(w, http.StatusNotFound, "media asset not found")
		return
	}
	if !strings.HasPrefix(strings.ToLower(strings.TrimSpace(asset.MimeType)), "image/") {
		writeError(w, http.StatusForbidden, "only menu images can be served publicly")
		return
	}
	rc, _, err := s.cas.Open(r.Context(), asset.SHA256Hash)
	if err != nil {
		writeError(w, http.StatusNotFound, "blob missing from CAS")
		return
	}
	defer rc.Close()
	w.Header().Set("Content-Type", asset.MimeType)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
	w.Header().Set("Cache-Control", "public, max-age=3600")
	http.ServeContent(w, r, asset.Filename, time.Time{}, rc)
}

func (s *Server) handlePublicCreateMenuOrder(w http.ResponseWriter, r *http.Request) {
	if s.menuLimiter != nil && !s.menuLimiter.Allow(clientIP(r)) {
		writeError(w, http.StatusTooManyRequests, "rate limit exceeded")
		return
	}
	venue, err := s.repo.GetMenuVenueBySlug(r.Context(), r.PathValue("slug"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "menu not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	var req struct {
		db.CreateMenuOrderInput
		QRToken      string `json:"qr_token"`
		QRClaimToken string `json:"qr_claim_token"`
		StaticToken  string `json:"static_token"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if venue.Status == "open" && venue.OrderingEnabled {
		if venue.OrderQRMode == db.QRModeOneTimeDisplay {
			qt := strings.TrimSpace(req.QRToken)
			if qt == "" {
				qt = strings.TrimSpace(r.URL.Query().Get("qt"))
			}
			consumed, nextTok, qErr := s.repo.ConsumeQRTokenOrClaim(
				r.Context(), db.QRScopeMenuOrder, venue.ID, qt, strings.TrimSpace(req.QRClaimToken), venue.OrderQRTTLSec,
			)
			if qErr != nil {
				s.writeQRTokenError(w, qErr)
				return
			}
			if nextTok != nil {
				s.broadcastQRRotated(venue.WorkspaceID, db.QRScopeMenuOrder, venue.ID, venue.Slug, nextTok.ScreenID, nextTok.Token, "consumed")
			}
			if strings.TrimSpace(req.TableCode) == "" && consumed != nil && consumed.TableCode != "" {
				req.TableCode = consumed.TableCode
			}
		} else if venue.StaticAccessToken != "" && strings.TrimSpace(req.StaticToken) != venue.StaticAccessToken {
			writeError(w, http.StatusGone, "static menu qr revoked or invalid")
			return
		}
	}
	req.CreateMenuOrderInput.VenueID = venue.ID
	req.CreateMenuOrderInput.Manual = false
	order, err := s.repo.CreateMenuOrder(r.Context(), req.CreateMenuOrderInput)
	if err != nil {
		switch {
		case errors.Is(err, db.ErrMenuClosed), errors.Is(err, db.ErrMenuOrderingOff):
			writeError(w, http.StatusConflict, err.Error())
		case errors.Is(err, db.ErrMenuInvalidPromo), errors.Is(err, db.ErrMenuEmptyOrder), errors.Is(err, db.ErrMenuItemUnavailable):
			writeError(w, http.StatusBadRequest, err.Error())
		default:
			writeError(w, http.StatusBadRequest, err.Error())
		}
		return
	}
	s.broadcastMenuChanged(venue.WorkspaceID, venue.ID, "order_created", order)
	s.dispatchNotifications(venue.WorkspaceID, "menu_order_created", map[string]any{
		"venue_id":    venue.ID,
		"order_id":    order.ID,
		"order_code":  order.OrderCode,
		"table_code":  order.TableCode,
		"total_cents": order.TotalCents,
	})
	writeJSON(w, http.StatusCreated, order)
}

func (s *Server) handlePublicMenuOrderStatus(w http.ResponseWriter, r *http.Request) {
	order, err := s.repo.GetMenuOrderByToken(r.Context(), r.PathValue("token"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "order not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	venue, _ := s.repo.GetMenuVenue(r.Context(), order.VenueID)
	if venue != nil {
		venue.StaticAccessToken = ""
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]any{
		"order": order,
		"venue": venue,
	})
}

func (s *Server) handlePublicMenuOrderStream(w http.ResponseWriter, r *http.Request) {
	if s.menuSSE == nil {
		writeError(w, http.StatusServiceUnavailable, "sse broker unavailable")
		return
	}
	token := strings.TrimSpace(r.PathValue("token"))
	ch, unsub := s.menuSSE.Subscribe("order:" + token)
	defer unsub()
	order, err := s.repo.GetMenuOrderByToken(r.Context(), token)
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "order not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	writeEvent := func(ev string, ord *db.MenuOrder) {
		venue, _ := s.repo.GetMenuVenue(r.Context(), ord.VenueID)
		raw, _ := json.Marshal(map[string]any{"order": ord, "venue": venue})
		_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev, string(raw))
		flusher.Flush()
	}

	if order.Status == "paid" || order.Status == "cancelled" {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	writeEvent("order_state", order)

	keepalive := time.NewTicker(20 * time.Second)
	defer keepalive.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case <-keepalive.C:
			_, _ = fmt.Fprint(w, ": ping\n\n")
			flusher.Flush()
		case ev := <-ch:
			if latest, err := s.repo.GetMenuOrderByToken(r.Context(), token); err == nil {
				writeEvent(ev, latest)
				if latest.Status == "paid" || latest.Status == "cancelled" {
					return
				}
			}
		}
	}
}
