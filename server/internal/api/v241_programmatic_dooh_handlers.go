package api

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/whysignage/whysignage-core/server/internal/db"
)

func expandVastMacros(rawURL string, macros map[string]string) string {
	out := rawURL
	defaults := map[string]string{
		"[DEVICE_ID]":  "default-screen",
		"[VENUE_TYPE]": "retail",
		"[LAT]":        "45.4642",
		"[LON]":        "9.1900",
	}
	for k, v := range defaults {
		if ov, ok := macros[k]; ok && strings.TrimSpace(ov) != "" {
			v = ov
		}
		out = strings.ReplaceAll(out, k, v)
	}
	for k, v := range macros {
		if strings.HasPrefix(k, "[") && strings.HasSuffix(k, "]") {
			out = strings.ReplaceAll(out, k, v)
		}
	}
	return out
}

func parseVASTDurationSec(raw string) int {
	parts := strings.Split(strings.TrimSpace(raw), ":")
	if len(parts) != 3 {
		return 15
	}
	h, _ := strconv.Atoi(parts[0])
	m, _ := strconv.Atoi(parts[1])
	sec, _ := strconv.Atoi(parts[2])
	return h*3600 + m*60 + sec
}

// ParseAndFilterVASTXML parses a VAST 4.x document and enforces brand-safety & max-duration rules.
func ParseAndFilterVASTXML(rawXML []byte, cfg *db.AdvDOOHVastConfig) (*db.AdvDOOHCreativeSnapshot, error) {
	var doc struct {
		Ad []struct {
			ID     string `xml:"id,attr"`
			InLine struct {
				AdTitle     string   `xml:"AdTitle"`
				Category    []string `xml:"Category"`
				Pricing     string   `xml:"Pricing"`
				Impression  []string `xml:"Impression"`
				Creatives   struct {
					Creative []struct {
						ID     string `xml:"id,attr"`
						Linear struct {
							Duration   string `xml:"Duration"`
							MediaFiles struct {
								MediaFile []struct {
									Type string `xml:"type,attr"`
									URL  string `xml:",chardata"`
								} `xml:"MediaFile"`
							} `xml:"MediaFiles"`
						} `xml:"Linear"`
					} `xml:"Creative"`
				} `xml:"Creatives"`
			} `xml:"InLine"`
		} `xml:"Ad"`
	}
	if err := xml.Unmarshal(rawXML, &doc); err != nil {
		return nil, err
	}
	if len(doc.Ad) == 0 {
		return nil, errors.New("no VAST Ad entries")
	}
	ad := doc.Ad[0]
	snap := &db.AdvDOOHCreativeSnapshot{
		CreativeID:  ad.ID,
		AdTitle:     strings.TrimSpace(ad.InLine.AdTitle),
		DurationSec: 15,
		FetchedAt:   time.Now().UTC().Format(time.RFC3339),
	}
	if len(ad.InLine.Category) > 0 {
		snap.IABCategory = strings.TrimSpace(ad.InLine.Category[0])
	}
	if cpm, err := strconv.ParseFloat(strings.TrimSpace(ad.InLine.Pricing), 64); err == nil {
		snap.CPM = cpm
	}
	if len(ad.InLine.Impression) > 0 {
		snap.ImpressionURL = strings.TrimSpace(ad.InLine.Impression[0])
	}
	if len(ad.InLine.Creatives.Creative) > 0 {
		cr := ad.InLine.Creatives.Creative[0]
		if cr.ID != "" {
			snap.CreativeID = cr.ID
		}
		if cr.Linear.Duration != "" {
			snap.DurationSec = parseVASTDurationSec(cr.Linear.Duration)
		}
		if len(cr.Linear.MediaFiles.MediaFile) > 0 {
			snap.MimeType = cr.Linear.MediaFiles.MediaFile[0].Type
			snap.MediaURL = strings.TrimSpace(cr.Linear.MediaFiles.MediaFile[0].URL)
		}
	}

	// Brand Safety checks (IAB category blocklist, competitor titles, max duration, floor CPM)
	for _, cat := range cfg.BlockedIABCategories {
		c := strings.TrimSpace(cat)
		if c != "" && strings.EqualFold(c, snap.IABCategory) {
			snap.Blocked = true
			snap.BlockReason = "blocked IAB category: " + snap.IABCategory
			break
		}
	}
	if !snap.Blocked {
		for _, comp := range cfg.BlockedCompetitors {
			c := strings.ToLower(strings.TrimSpace(comp))
			if c != "" && strings.Contains(strings.ToLower(snap.AdTitle), c) {
				snap.Blocked = true
				snap.BlockReason = "blocked competitor keyword: " + comp
				break
			}
		}
	}
	if !snap.Blocked && cfg.MaxDurationSec > 0 && snap.DurationSec > cfg.MaxDurationSec {
		snap.Blocked = true
		snap.BlockReason = "creative duration exceeds max_duration_sec"
	}
	if !snap.Blocked && cfg.FloorCPM > 0 && snap.CPM > 0 && snap.CPM < cfg.FloorCPM {
		snap.Blocked = true
		snap.BlockReason = "creative CPM below floor_cpm"
	}
	snap.PayloadSHA256 = sha256JSON(snap)
	return snap, nil
}

func (s *Server) handleListAdvDOOHVast(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	list, err := s.repo.ListAdvDOOHVastConfigs(r.Context(), claims.WorkspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) handleCreateAdvDOOHVast(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	if !s.requireEntitlement(w, r, claims.WorkspaceID, "programmatic-dooh:vast_tag") {
		return
	}
	var req db.AdvDOOHVastConfig
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if strings.TrimSpace(req.Name) == "" || strings.TrimSpace(req.VastTagURL) == "" {
		writeError(w, http.StatusBadRequest, "name and vast_tag_url required")
		return
	}
	req.WorkspaceID = claims.WorkspaceID
	req.Enabled = true
	if err := s.repo.CreateAdvDOOHVastConfig(r.Context(), &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, req)
}

func (s *Server) handleUpdateAdvDOOHVast(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	if !s.requireEntitlement(w, r, claims.WorkspaceID, "programmatic-dooh:vast_tag") {
		return
	}
	cur, err := s.repo.GetAdvDOOHVastConfig(r.Context(), claims.WorkspaceID, r.PathValue("id"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "dooh vast config not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	var req db.AdvDOOHVastConfig
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if req.Name != "" {
		cur.Name = req.Name
	}
	if req.VastTagURL != "" {
		cur.VastTagURL = req.VastTagURL
	}
	if req.LoopEveryN > 0 {
		cur.LoopEveryN = req.LoopEveryN
	}
	if req.MaxDurationSec > 0 {
		cur.MaxDurationSec = req.MaxDurationSec
	}
	cur.FloorCPM = req.FloorCPM
	if req.BlockedIABCategories != nil {
		cur.BlockedIABCategories = req.BlockedIABCategories
	}
	if req.BlockedCompetitors != nil {
		cur.BlockedCompetitors = req.BlockedCompetitors
	}
	if req.CustomMacros != nil {
		cur.CustomMacros = req.CustomMacros
	}
	cur.Enabled = req.Enabled
	if err := s.repo.UpdateAdvDOOHVastConfig(r.Context(), cur); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, cur)
}

func (s *Server) handleDeleteAdvDOOHVast(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	if err := s.repo.DeleteAdvDOOHVastConfig(r.Context(), claims.WorkspaceID, r.PathValue("id")); errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "dooh vast config not found")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
}

func (s *Server) fetchAndCacheDOOHVast(ctx context.Context, cfg *db.AdvDOOHVastConfig, deviceID string) (string, *db.AdvDOOHCreativeSnapshot, error) {
	macros := map[string]string{}
	for k, v := range cfg.CustomMacros {
		macros[k] = v
	}
	if deviceID != "" {
		macros["[DEVICE_ID]"] = deviceID
	}
	target := expandVastMacros(cfg.VastTagURL, macros)
	raw, code, _, err := s.safeFetchURL(ctx, target, nil)
	if err != nil || code >= 400 {
		cfg.LastError = fmtErrOrStatus(err, code)
		_ = s.repo.UpdateAdvDOOHVastConfig(ctx, cfg)
		return target, nil, errors.New(cfg.LastError)
	}
	snap, err := ParseAndFilterVASTXML(raw, cfg)
	if err != nil {
		cfg.LastError = err.Error()
		_ = s.repo.UpdateAdvDOOHVastConfig(ctx, cfg)
		return target, nil, err
	}
	cfg.CachedCreative = snap
	cfg.PayloadSHA256 = snap.PayloadSHA256
	cfg.LastFetchedAt = snap.FetchedAt
	if snap.Blocked {
		cfg.LastError = snap.BlockReason
	} else {
		cfg.LastError = ""
	}
	if err := s.repo.UpdateAdvDOOHVastConfig(ctx, cfg); err != nil {
		return target, nil, err
	}
	return target, snap, nil
}

func (s *Server) handleFetchAdvDOOHVast(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	if !s.requireEntitlement(w, r, claims.WorkspaceID, "programmatic-dooh:vast_tag") {
		return
	}
	cfg, err := s.repo.GetAdvDOOHVastConfig(r.Context(), claims.WorkspaceID, r.PathValue("id"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "dooh vast config not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	target, snap, err := s.fetchAndCacheDOOHVast(r.Context(), cfg, "")
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"expanded_url": target,
		"blocked":      snap.Blocked,
		"block_reason": snap.BlockReason,
		"creative":     snap,
	})
}

func (s *Server) handlePublicAdvDOOHCreative(w http.ResponseWriter, r *http.Request) {
	cfg, err := s.repo.GetAdvDOOHVastConfigBySlug(r.Context(), r.PathValue("slug"))
	if err != nil || cfg == nil {
		writeError(w, http.StatusNotFound, "dooh vast config not found")
		return
	}
	if !cfg.Enabled {
		writeJSON(w, http.StatusOK, map[string]any{
			"filled":    false,
			"slot_slug": cfg.Slug,
			"reason":    "slot disabled",
		})
		return
	}
	deviceID := strings.TrimSpace(r.URL.Query().Get("device_id"))
	if (cfg.CachedCreative == nil || strings.TrimSpace(cfg.CachedCreative.MediaURL) == "" || r.URL.Query().Get("refresh") == "1") && strings.TrimSpace(cfg.VastTagURL) != "" {
		_, _, _ = s.fetchAndCacheDOOHVast(r.Context(), cfg, deviceID)
	}
	cr := cfg.CachedCreative
	if cr == nil || cr.Blocked || strings.TrimSpace(cr.MediaURL) == "" {
		reason := "no_fill"
		if cr != nil && cr.BlockReason != "" {
			reason = cr.BlockReason
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"filled":    false,
			"slot_slug": cfg.Slug,
			"reason":    reason,
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"filled":              true,
		"slot_slug":           cfg.Slug,
		"name":                cfg.Name,
		"floor_cpm":           cfg.FloorCPM,
		"max_duration_sec":    cfg.MaxDurationSec,
		"creative":            cr,
		"impression_endpoint": "/api/v1/public/adv/dooh/" + cfg.Slug + "/impression",
	})
}

func (s *Server) handlePublicAdvDOOHImpression(w http.ResponseWriter, r *http.Request) {
	cfg, err := s.repo.GetAdvDOOHVastConfigBySlug(r.Context(), r.PathValue("slug"))
	if err != nil || cfg == nil {
		writeError(w, http.StatusNotFound, "dooh vast config not found")
		return
	}
	var req struct {
		DeviceID    string `json:"device_id"`
		PoPVerified *bool  `json:"pop_verified"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	popOK := true
	if req.PoPVerified != nil {
		popOK = *req.PoPVerified
	}
	var crID, title, iab string
	var dur int
	var cpm float64
	if cfg.CachedCreative != nil {
		if cfg.CachedCreative.Blocked {
			writeError(w, http.StatusUnprocessableEntity, "creative blocked by brand safety policy")
			return
		}
		crID = cfg.CachedCreative.CreativeID
		title = cfg.CachedCreative.AdTitle
		iab = cfg.CachedCreative.IABCategory
		dur = cfg.CachedCreative.DurationSec
		cpm = cfg.CachedCreative.CPM
	}
	imp := &db.AdvDOOHImpression{
		WorkspaceID:     cfg.WorkspaceID,
		ConfigID:        cfg.ID,
		CreativeID:      crID,
		AdTitle:         title,
		IABCategory:     iab,
		DeviceID:        req.DeviceID,
		DurationSec:     dur,
		CPMValue:        cpm,
		VastBeaconFired: true,
		PoPVerified:     popOK,
	}
	if err := s.repo.InsertAdvDOOHImpression(r.Context(), imp); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, imp)
}

func (s *Server) handleGetAdvDOOHReconciliation(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	if !s.requireEntitlement(w, r, claims.WorkspaceID, "programmatic-dooh:vast_tag") {
		return
	}
	imps, err := s.repo.ListAdvDOOHImpressions(r.Context(), claims.WorkspaceID, r.PathValue("id"), 200)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	var verified int
	var estRevenue float64
	for _, imp := range imps {
		if imp.PoPVerified && imp.VastBeaconFired {
			verified++
		}
		estRevenue += imp.CPMValue / 1000.0
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"total_impressions":    len(imps),
		"verified_reconciled":  verified,
		"estimated_revenue":    estRevenue,
		"impressions":          imps,
	})
}
