package api

import (
	"encoding/csv"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/whysignage/whysignage-core/server/internal/db"
)

func (s *Server) handleListAdvScanKiosks(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	list, err := s.repo.ListAdvScanKiosks(r.Context(), claims.WorkspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) handleCreateAdvScanKiosk(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	if !s.requireEntitlement(w, r, claims.WorkspaceID, "scan-and-check:offline_catalog") {
		return
	}
	var req struct {
		db.AdvScanKiosk
		ERPAuth string `json:"erp_auth"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if strings.TrimSpace(req.Name) == "" {
		writeError(w, http.StatusBadRequest, "name required")
		return
	}
	if strings.TrimSpace(req.ERPWebhookURL) != "" || req.EnableCrossSell {
		if !s.requireEntitlement(w, r, claims.WorkspaceID, "scan-and-check:erp_webhook_and_analytics") {
			return
		}
	}
	req.AdvScanKiosk.WorkspaceID = claims.WorkspaceID
	if req.ERPAuth != "" {
		if enc, err := s.encryptAdvSecret(claims.WorkspaceID, "scan:erp", req.ERPAuth); err == nil {
			req.ERPAuthEnc = enc
			req.HasERPAuth = true
		}
	}
	if err := s.repo.CreateAdvScanKiosk(r.Context(), &req.AdvScanKiosk); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, req.AdvScanKiosk)
}

func (s *Server) handleUpdateAdvScanKiosk(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	cur, err := s.repo.GetAdvScanKiosk(r.Context(), claims.WorkspaceID, r.PathValue("id"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "scan kiosk not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	var req struct {
		db.AdvScanKiosk
		ERPAuth string `json:"erp_auth"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if strings.TrimSpace(req.ERPWebhookURL) != "" || req.EnableCrossSell {
		if !s.requireEntitlement(w, r, claims.WorkspaceID, "scan-and-check:erp_webhook_and_analytics") {
			return
		}
	}
	if req.Name != "" {
		cur.Name = req.Name
	}
	cur.CatalogSourceURL = req.CatalogSourceURL
	cur.ERPWebhookURL = req.ERPWebhookURL
	if req.DisplayTimeoutSec > 0 {
		cur.DisplayTimeoutSec = req.DisplayTimeoutSec
	}
	if req.Theme != "" {
		cur.Theme = req.Theme
	}
	if req.Currency != "" {
		cur.Currency = req.Currency
	}
	cur.PlayScanBeep = req.PlayScanBeep
	cur.EnableCrossSell = req.EnableCrossSell
	if req.ERPAuth != "" && req.ERPAuth != "••••••••" {
		if enc, err := s.encryptAdvSecret(claims.WorkspaceID, "scan:erp", req.ERPAuth); err == nil {
			cur.ERPAuthEnc = enc
			cur.HasERPAuth = true
		}
	}
	if err := s.repo.UpdateAdvScanKiosk(r.Context(), cur); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, cur)
}

func (s *Server) handleDeleteAdvScanKiosk(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	if err := s.repo.DeleteAdvScanKiosk(r.Context(), claims.WorkspaceID, r.PathValue("id")); errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "scan kiosk not found")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
}

func (s *Server) handleImportAdvScanCatalog(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	if !s.requireEntitlement(w, r, claims.WorkspaceID, "scan-and-check:offline_catalog") {
		return
	}
	k, err := s.repo.GetAdvScanKiosk(r.Context(), claims.WorkspaceID, r.PathValue("id"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "scan kiosk not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	var req struct {
		CSVText  string              `json:"csv_text"`
		Products []db.AdvScanProduct `json:"products"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 4<<20)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	items := req.Products
	if strings.TrimSpace(req.CSVText) != "" {
		cr := csv.NewReader(strings.NewReader(req.CSVText))
		rows, err := cr.ReadAll()
		if err != nil || len(rows) < 2 {
			writeError(w, http.StatusBadRequest, "invalid csv catalog")
			return
		}
		hdr := rows[0]
		colIdx := map[string]int{}
		for i, c := range hdr {
			colIdx[strings.ToLower(strings.TrimSpace(c))] = i
		}
		for _, row := range rows[1:] {
			get := func(key string) string {
				if idx, ok := colIdx[key]; ok && idx < len(row) {
					return strings.TrimSpace(row[idx])
				}
				return ""
			}
			pc, _ := strconv.Atoi(get("price_cents"))
			ppc, _ := strconv.Atoi(get("promo_price_cents"))
			stk, _ := strconv.Atoi(get("stock_qty"))
			var csBarcodes []string
			if rawCS := get("cross_sell_barcodes"); rawCS != "" {
				for _, part := range strings.FieldsFunc(rawCS, func(r rune) bool { return r == '|' || r == ';' || r == ',' }) {
					if trimmed := strings.TrimSpace(part); trimmed != "" {
						csBarcodes = append(csBarcodes, trimmed)
					}
				}
			}
			items = append(items, db.AdvScanProduct{
				Barcode:           get("barcode"),
				SKU:               get("sku"),
				Name:              get("name"),
				Description:       get("description"),
				PriceCents:        pc,
				PromoPriceCents:   ppc,
				StockQty:          stk,
				ImageURL:          get("image_url"),
				CrossSellBarcodes: csBarcodes,
			})
		}
	}
	if len(items) == 0 {
		writeError(w, http.StatusBadRequest, "products or csv_text required")
		return
	}
	if err := s.repo.UpsertAdvScanProducts(r.Context(), claims.WorkspaceID, k.ID, items); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	all, _ := s.repo.ListAdvScanProducts(r.Context(), k.ID, 25000)
	k.PayloadSHA256 = sha256JSON(all)
	_ = s.repo.UpdateAdvScanKiosk(r.Context(), k)
	writeJSON(w, http.StatusOK, map[string]any{
		"imported":       len(items),
		"total_skus":     len(all),
		"payload_sha256": k.PayloadSHA256,
	})
}

func (s *Server) handlePublicAdvScanCatalog(w http.ResponseWriter, r *http.Request) {
	k, err := s.repo.GetAdvScanKioskBySlug(r.Context(), r.PathValue("slug"))
	if err != nil || k == nil {
		writeError(w, http.StatusNotFound, "scan kiosk not found")
		return
	}
	prods, err := s.repo.ListAdvScanProducts(r.Context(), k.ID, 25000)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"currency":            k.Currency,
		"display_timeout_sec": k.DisplayTimeoutSec,
		"enable_cross_sell":   k.EnableCrossSell,
		"kiosk": map[string]any{
			"name":                k.Name,
			"slug":                k.Slug,
			"display_timeout_sec": k.DisplayTimeoutSec,
			"theme":               k.Theme,
			"currency":            k.Currency,
			"play_scan_beep":      k.PlayScanBeep,
			"enable_cross_sell":   k.EnableCrossSell,
		},
		"products":       prods,
		"payload_sha256": k.PayloadSHA256,
	})
}

func computeRelatedScanProducts(target *db.AdvScanProduct, catalog []db.AdvScanProduct, limit int) []db.AdvScanProduct {
	if target == nil || len(catalog) == 0 || limit <= 0 {
		return []db.AdvScanProduct{}
	}
	byCode := make(map[string]db.AdvScanProduct, len(catalog))
	for _, p := range catalog {
		byCode[p.Barcode] = p
	}
	seen := map[string]bool{target.Barcode: true}
	out := make([]db.AdvScanProduct, 0, limit)

	// 1. Explicit cross-sell links configured on the product
	for _, code := range target.CrossSellBarcodes {
		if len(out) >= limit {
			break
		}
		if p, ok := byCode[strings.TrimSpace(code)]; ok && !seen[p.Barcode] {
			seen[p.Barcode] = true
			out = append(out, p)
		}
	}

	// 2. Shared SKU prefix or shared name keywords
	targetSKU := strings.ToUpper(strings.TrimSpace(target.SKU))
	skuPrefix := ""
	if len(targetSKU) >= 3 {
		skuPrefix = targetSKU[:3]
	}
	targetWords := map[string]bool{}
	for _, w := range strings.Fields(strings.ToLower(target.Name)) {
		if len(w) >= 3 {
			targetWords[w] = true
		}
	}
	for _, p := range catalog {
		if len(out) >= limit {
			break
		}
		if seen[p.Barcode] {
			continue
		}
		matched := skuPrefix != "" && strings.HasPrefix(strings.ToUpper(p.SKU), skuPrefix)
		if !matched {
			for _, w := range strings.Fields(strings.ToLower(p.Name)) {
				if targetWords[w] {
					matched = true
					break
				}
			}
		}
		if matched {
			seen[p.Barcode] = true
			out = append(out, p)
		}
	}

	// 3. Fallback to promotional / in-stock items from the same kiosk
	for _, p := range catalog {
		if len(out) >= limit {
			break
		}
		if !seen[p.Barcode] && p.StockQty > 0 {
			seen[p.Barcode] = true
			out = append(out, p)
		}
	}
	return out
}

func (s *Server) handlePublicAdvScanLookup(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	k, err := s.repo.GetAdvScanKioskBySlug(r.Context(), r.PathValue("slug"))
	if err != nil || k == nil {
		writeError(w, http.StatusNotFound, "scan kiosk not found")
		return
	}
	var req struct {
		Barcode  string `json:"barcode"`
		DeviceID string `json:"device_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	code := strings.TrimSpace(req.Barcode)
	if code == "" {
		writeError(w, http.StatusBadRequest, "barcode required")
		return
	}
	prod, err := s.repo.LookupAdvScanProduct(r.Context(), k.ID, code)
	sourceMode := "offline_cache"
	found := err == nil && prod != nil

	// Optional vaulted live ERP stock proxy when configured & entitled
	if k.ERPWebhookURL != "" {
		if ok, _ := s.checkFeatureAllowed(r.Context(), k.WorkspaceID, "scan-and-check:erp_webhook_and_analytics"); ok {
			erpURL := strings.TrimRight(k.ERPWebhookURL, "/") + "?barcode=" + url.QueryEscape(code)
			headers := map[string]string{}
			if auth := s.decryptAdvSecret(k.WorkspaceID, "scan:erp", k.ERPAuthEnc); auth != "" {
				headers["Authorization"] = auth
			}
			if raw, statusCode, _, fetchErr := s.safeFetchURL(r.Context(), erpURL, headers); fetchErr == nil && statusCode < 400 {
				var erpResp struct {
					StockQty   *int   `json:"stock_qty"`
					PriceCents *int   `json:"price_cents"`
					Name       string `json:"name"`
				}
				if json.Unmarshal(raw, &erpResp) == nil {
					if prod == nil {
						prod = &db.AdvScanProduct{Barcode: code, Name: erpResp.Name}
					}
					if erpResp.StockQty != nil {
						prod.StockQty = *erpResp.StockQty
					}
					if erpResp.PriceCents != nil {
						prod.PriceCents = *erpResp.PriceCents
					}
					found = true
					sourceMode = "erp_live_proxy"
				}
			}
		}
	}

	latMs := int(time.Since(start).Milliseconds())
	if latMs <= 0 {
		latMs = 1
	}
	_ = s.repo.InsertAdvScanEvent(r.Context(), &db.AdvScanEvent{
		WorkspaceID: k.WorkspaceID,
		KioskID:     k.ID,
		Barcode:     code,
		Found:       found,
		SourceMode:  sourceMode,
		LatencyMs:   latMs,
		DeviceID:    req.DeviceID,
	})
	if !found {
		writeJSON(w, http.StatusNotFound, map[string]any{"found": false, "barcode": code})
		return
	}
	related := []db.AdvScanProduct{}
	if k.EnableCrossSell || len(prod.CrossSellBarcodes) > 0 {
		if allProds, lErr := s.repo.ListAdvScanProducts(r.Context(), k.ID, 500); lErr == nil {
			related = computeRelatedScanProducts(prod, allProds, 3)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"found":               true,
		"source_mode":         sourceMode,
		"latency_ms":          latMs,
		"currency":            k.Currency,
		"display_timeout_sec": k.DisplayTimeoutSec,
		"product":             prod,
		"related_products":    related,
	})
}

func (s *Server) handleGetAdvScanAnalytics(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	if !s.requireEntitlement(w, r, claims.WorkspaceID, "scan-and-check:erp_webhook_and_analytics") {
		return
	}
	events, err := s.repo.ListAdvScanEvents(r.Context(), claims.WorkspaceID, r.PathValue("id"), 150)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	counts := map[string]int{}
	for _, ev := range events {
		counts[ev.Barcode]++
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"total_scans": len(events),
		"top_codes":   counts,
		"events":      events,
	})
}
