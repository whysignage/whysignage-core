package api

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/whysignage/whysignage-core/server/internal/db"
	"github.com/whysignage/whysignage-core/server/internal/rbac"
)

func (s *Server) registerV15Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/fleet/geocode", s.requirePermission(rbac.PermDevicesRead, s.handleFleetGeocode))
	mux.HandleFunc("GET /api/v1/devices/{id}/events", s.requirePermission(rbac.PermDevicesRead, s.handleDeviceEvents))
}

func (s *Server) handleFleetGeocode(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if q == "" {
		writeError(w, http.StatusBadRequest, "query parameter q is required")
		return
	}
	base := s.geocodeBaseURL
	if base == "" {
		base = "https://nominatim.openstreetmap.org"
	}
	targetURL := base + "/search?format=json&limit=1&q=" + url.QueryEscape(q)
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, targetURL, nil)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	req.Header.Set("User-Agent", "WhySignage/1.5 (+https://whysignage.com)")

	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		writeError(w, http.StatusBadGateway, "geocoding service unreachable: "+err.Error())
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		writeError(w, http.StatusBadGateway, "geocoding upstream returned non-200")
		return
	}

	var results []struct {
		Lat         string `json:"lat"`
		Lon         string `json:"lon"`
		DisplayName string `json:"display_name"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&results); err != nil {
		writeError(w, http.StatusBadGateway, "invalid geocoding response")
		return
	}
	if len(results) == 0 {
		writeError(w, http.StatusNotFound, "address not found")
		return
	}

	lat, err1 := strconv.ParseFloat(results[0].Lat, 64)
	lng, err2 := strconv.ParseFloat(results[0].Lon, 64)
	if err1 != nil || err2 != nil {
		writeError(w, http.StatusBadGateway, "invalid coordinates from geocoding service")
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"lat":          lat,
		"lng":          lng,
		"display_name": results[0].DisplayName,
	})
}

func (s *Server) handleDeviceEvents(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	devID := r.PathValue("id")
	dev, err := s.repo.GetDevice(r.Context(), devID)
	if err != nil {
		writeError(w, http.StatusNotFound, "device not found")
		return
	}
	if dev.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusForbidden, "forbidden workspace")
		return
	}
	if !canAccessDeviceGroup(s.resolveUserAllowedGroups(r.Context(), r, claims), dev.GroupID) {
		writeError(w, http.StatusForbidden, "forbidden device group")
		return
	}
	logs, err := s.repo.ListAuditLogs(r.Context(), claims.WorkspaceID, 200)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	out := make([]db.AuditLog, 0)
	for _, entry := range logs {
		if entry.TargetID == devID || entry.ActorID == devID {
			out = append(out, entry)
			if len(out) >= 50 {
				break
			}
		}
	}
	writeJSON(w, http.StatusOK, out)
}
