package api

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"html"
	"net/http"
	"strconv"
	"strings"

	"github.com/whysignage/whysignage-core/server/internal/db"
)

func (s *Server) handleListSponsorCampaigns(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	list, err := s.repo.ListOpsSponsorCampaigns(r.Context(), claims.WorkspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) handleCreateSponsorCampaign(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	if !s.requireEntitlement(w, r, claims.WorkspaceID, "sponsor-sov:basic_tagging") {
		return
	}
	var req struct {
		Name                   string `json:"name"`
		SponsorName            string `json:"sponsor_name"`
		CampaignTag            string `json:"campaign_tag"`
		MediaID                string `json:"media_id"`
		GuaranteedPlaysPerHour int    `json:"guaranteed_plays_per_hour"`
		SoVWeightPct           int    `json:"sov_weight_pct"`
		LoopEveryN             int    `json:"loop_every_n"`
		StartDate              string `json:"start_date"`
		EndDate                string `json:"end_date"`
		WhiteLabelBrand        string `json:"white_label_brand"`
		AlertUnderDelivery     *bool  `json:"alert_under_delivery"`
		Enabled                *bool  `json:"enabled"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if strings.TrimSpace(req.Name) == "" || strings.TrimSpace(req.SponsorName) == "" || strings.TrimSpace(req.CampaignTag) == "" {
		writeError(w, http.StatusBadRequest, "name, sponsor_name, and campaign_tag are required")
		return
	}
	alertUD := true
	if req.AlertUnderDelivery != nil {
		alertUD = *req.AlertUnderDelivery
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	c := &db.OpsSponsorCampaign{
		WorkspaceID:            claims.WorkspaceID,
		Name:                   strings.TrimSpace(req.Name),
		SponsorName:            strings.TrimSpace(req.SponsorName),
		CampaignTag:            strings.TrimSpace(req.CampaignTag),
		MediaID:                strings.TrimSpace(req.MediaID),
		GuaranteedPlaysPerHour: req.GuaranteedPlaysPerHour,
		SoVWeightPct:           req.SoVWeightPct,
		LoopEveryN:             req.LoopEveryN,
		StartDate:              strings.TrimSpace(req.StartDate),
		EndDate:                strings.TrimSpace(req.EndDate),
		WhiteLabelBrand:        strings.TrimSpace(req.WhiteLabelBrand),
		AlertUnderDelivery:     alertUD,
		Enabled:                enabled,
	}
	if err := s.repo.CreateOpsSponsorCampaign(r.Context(), c); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"campaign":   c,
		"report_url": "/sponsor/report/" + c.ReportToken,
	})
}

func (s *Server) handleUpdateSponsorCampaign(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	c, err := s.repo.GetOpsSponsorCampaign(r.Context(), r.PathValue("id"))
	if err != nil || c == nil || c.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusNotFound, "sponsor campaign not found")
		return
	}
	var req struct {
		Name                   string `json:"name"`
		SponsorName            string `json:"sponsor_name"`
		CampaignTag            string `json:"campaign_tag"`
		MediaID                string `json:"media_id"`
		GuaranteedPlaysPerHour int    `json:"guaranteed_plays_per_hour"`
		SoVWeightPct           int    `json:"sov_weight_pct"`
		LoopEveryN             int    `json:"loop_every_n"`
		StartDate              string `json:"start_date"`
		EndDate                string `json:"end_date"`
		WhiteLabelBrand        string `json:"white_label_brand"`
		AlertUnderDelivery     *bool  `json:"alert_under_delivery"`
		Enabled                *bool  `json:"enabled"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if strings.TrimSpace(req.Name) != "" {
		c.Name = strings.TrimSpace(req.Name)
	}
	if strings.TrimSpace(req.SponsorName) != "" {
		c.SponsorName = strings.TrimSpace(req.SponsorName)
	}
	if strings.TrimSpace(req.CampaignTag) != "" {
		c.CampaignTag = strings.TrimSpace(req.CampaignTag)
	}
	if req.MediaID != "" {
		c.MediaID = req.MediaID
	}
	if req.GuaranteedPlaysPerHour > 0 {
		c.GuaranteedPlaysPerHour = req.GuaranteedPlaysPerHour
	}
	if req.SoVWeightPct > 0 {
		c.SoVWeightPct = req.SoVWeightPct
	}
	if req.LoopEveryN > 0 {
		c.LoopEveryN = req.LoopEveryN
	}
	if req.StartDate != "" {
		c.StartDate = req.StartDate
	}
	if req.EndDate != "" {
		c.EndDate = req.EndDate
	}
	if req.WhiteLabelBrand != "" {
		c.WhiteLabelBrand = req.WhiteLabelBrand
	}
	if req.AlertUnderDelivery != nil {
		c.AlertUnderDelivery = *req.AlertUnderDelivery
	}
	if req.Enabled != nil {
		c.Enabled = *req.Enabled
	}
	if err := s.repo.UpdateOpsSponsorCampaign(r.Context(), c); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, c)
}

func (s *Server) handleDeleteSponsorCampaign(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	if err := s.repo.DeleteOpsSponsorCampaign(r.Context(), r.PathValue("id"), claims.WorkspaceID); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

func (s *Server) buildSponsorStatsWithDigest(r *http.Request, c db.OpsSponsorCampaign) (db.OpsSponsorStats, error) {
	stats, err := s.repo.AggregateSponsorProofOfPlay(r.Context(), c)
	if err != nil {
		return stats, err
	}
	stats.CertifiedDigestSHA = sha256JSON(map[string]any{
		"campaign_id":   c.ID,
		"sponsor_name":  c.SponsorName,
		"total_plays":   stats.TotalPlays,
		"total_ms":      stats.TotalPlayedMs,
		"active_screens": stats.ActiveScreens,
		"hourly":        stats.HourlyBreakdown,
	})
	return stats, nil
}

func (s *Server) handleGetSponsorCampaignStats(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	c, err := s.repo.GetOpsSponsorCampaign(r.Context(), r.PathValue("id"))
	if err != nil || c == nil || c.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusNotFound, "sponsor campaign not found")
		return
	}
	stats, err := s.buildSponsorStatsWithDigest(r, *c)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if stats.UnderDelivery && c.AlertUnderDelivery {
		s.dispatchNotifications(c.WorkspaceID, "sponsor_under_delivery", map[string]any{
			"campaign_id":     c.ID,
			"sponsor_name":    c.SponsorName,
			"actual_per_hour": stats.ActualPlaysPerHour,
			"target_per_hour": c.GuaranteedPlaysPerHour,
		})
	}
	writeJSON(w, http.StatusOK, stats)
}

func (s *Server) handlePublicSponsorReportJSON(w http.ResponseWriter, r *http.Request) {
	c, err := s.repo.GetOpsSponsorCampaignByToken(r.Context(), r.PathValue("token"))
	if err != nil || c == nil {
		writeError(w, http.StatusNotFound, "sponsor report not found")
		return
	}
	if !s.requireEntitlement(w, r, c.WorkspaceID, "sponsor-sov:client_portal_and_pdf") {
		return
	}
	stats, err := s.buildSponsorStatsWithDigest(r, *c)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, stats)
}

func (s *Server) handlePublicSponsorReportCSV(w http.ResponseWriter, r *http.Request) {
	c, err := s.repo.GetOpsSponsorCampaignByToken(r.Context(), r.PathValue("token"))
	if err != nil || c == nil {
		writeError(w, http.StatusNotFound, "sponsor report not found")
		return
	}
	if !s.requireEntitlement(w, r, c.WorkspaceID, "sponsor-sov:client_portal_and_pdf") {
		return
	}
	stats, err := s.buildSponsorStatsWithDigest(r, *c)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=\"sponsor-%s.csv\"", c.CampaignTag))
	cw := csv.NewWriter(w)
	_ = cw.Write([]string{"Campaign", "Sponsor", "Tag", "TotalPlays", "TotalPlayedMs", "ActiveScreens", "ActualPlaysPerHour", "GuaranteedPlaysPerHour", "FulfillmentPct", "UnderDelivery", "CertifiedSHA256"})
	_ = cw.Write([]string{
		c.Name,
		c.SponsorName,
		c.CampaignTag,
		strconv.Itoa(stats.TotalPlays),
		strconv.FormatInt(stats.TotalPlayedMs, 10),
		strconv.Itoa(stats.ActiveScreens),
		fmt.Sprintf("%.2f", stats.ActualPlaysPerHour),
		strconv.Itoa(c.GuaranteedPlaysPerHour),
		fmt.Sprintf("%.2f", stats.FulfillmentPct),
		strconv.FormatBool(stats.UnderDelivery),
		stats.CertifiedDigestSHA,
	})
	cw.Flush()
}

func (s *Server) handlePublicSponsorReportPage(w http.ResponseWriter, r *http.Request) {
	c, err := s.repo.GetOpsSponsorCampaignByToken(r.Context(), r.PathValue("token"))
	if err != nil || c == nil {
		writeError(w, http.StatusNotFound, "sponsor report not found")
		return
	}
	if !s.requireEntitlement(w, r, c.WorkspaceID, "sponsor-sov:client_portal_and_pdf") {
		return
	}
	stats, err := s.buildSponsorStatsWithDigest(r, *c)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	brand := strings.TrimSpace(c.WhiteLabelBrand)
	if brand == "" {
		brand = "WhySignage Certified Proof-of-Play"
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = fmt.Fprintf(w, `<!doctype html><html><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>%s · %s</title><style>body{font-family:system-ui,sans-serif;background:#fff;color:#0f172a;padding:32px;max-width:780px;margin:auto}.kpi{display:grid;grid-template-columns:repeat(3,1fr);gap:14px;margin:20px 0}.box{border:1px solid #cbd5e1;border-radius:10px;padding:14px}.n{font-size:28px;font-weight:800}@media print{button{display:none}}</style></head><body><p style="color:#475569">%s</p><h1>%s — %s</h1><p>Tag: <code>%s</code> | Window: %s .. %s</p><div class="kpi"><div class="box"><div>Total Plays</div><div class="n">%d</div></div><div class="box"><div>Active Screens</div><div class="n">%d</div></div><div class="box"><div>SoV Fulfillment</div><div class="n">%.1f%%</div></div></div><p>Certified Audit Digest (SHA-256): <code>%s</code></p><button onclick="window.print()">Print / Save PDF</button> <a href="/api/v1/public/ops/sponsor-report/%s/csv">Download CSV</a></body></html>`,
		html.EscapeString(brand), html.EscapeString(c.SponsorName), html.EscapeString(brand),
		html.EscapeString(c.Name), html.EscapeString(c.SponsorName), html.EscapeString(c.CampaignTag),
		html.EscapeString(c.StartDate), html.EscapeString(c.EndDate),
		stats.TotalPlays, stats.ActiveScreens, stats.FulfillmentPct,
		html.EscapeString(stats.CertifiedDigestSHA), html.EscapeString(c.ReportToken),
	)
}
