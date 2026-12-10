package api

import (
	"encoding/json"
	"net/http"
	"strings"

	wscrypto "github.com/whysignage/whysignage-core/pkg/crypto"
	"github.com/whysignage/whysignage-core/server/internal/db"
	"github.com/whysignage/whysignage-core/server/internal/rbac"
)

func (s *Server) registerV13Routes(mux *http.ServeMux) {
	mux.HandleFunc("PATCH /api/v1/auth/me", s.requireUser(s.handleUpdateAuthMe))
	mux.HandleFunc("GET /api/v1/rbac/permissions", s.requirePermission(rbac.PermUsersManage, s.handleListRBACPermissions))
	mux.HandleFunc("POST /api/v1/devices/{id}/live-stream/start", s.requirePermission(rbac.PermDevicesStream, s.handleStartLiveStream))
	mux.HandleFunc("POST /api/v1/devices/{id}/live-stream/stop", s.requirePermission(rbac.PermDevicesStream, s.handleStopLiveStream))
	mux.HandleFunc("GET /api/v1/devices/{id}/live-stream/status", s.requirePermission(rbac.PermDevicesStream, s.handleGetLiveStreamStatus))
	mux.HandleFunc("POST /api/v1/device/live-frame", s.requireDevice(false, s.handleDeviceLiveFrame))
}

func (s *Server) handleAuthMe(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	u, err := s.repo.GetUserByID(r.Context(), claims.UserID)
	if err != nil {
		u = &db.User{
			ID:          claims.UserID,
			WorkspaceID: claims.WorkspaceID,
			Email:       claims.Email,
			Role:        claims.Role,
			RoleID:      claims.RoleID,
		}
	} else {
		u.WorkspaceID = claims.WorkspaceID
		enriched := []db.User{*u}
		_ = s.repo.EnrichUsersMFAStatus(r.Context(), enriched)
		*u = enriched[0]
	}
	perms := s.resolveUserPermissions(r.Context(), claims)
	writeJSON(w, http.StatusOK, map[string]any{
		"user":        u,
		"permissions": perms,
	})
}

func (s *Server) handleUpdateAuthMe(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	u, err := s.repo.GetUserByID(r.Context(), claims.UserID)
	if err != nil {
		writeError(w, http.StatusNotFound, "user not found")
		return
	}
	var req struct {
		Name            string  `json:"name"`
		Locale          string  `json:"locale"`
		UIMode          *string `json:"ui_mode"`
		CurrentPassword string  `json:"current_password"`
		NewPassword     string  `json:"new_password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if req.UIMode != nil {
		cleanMode := strings.ToLower(strings.TrimSpace(*req.UIMode))
		if cleanMode != "" && cleanMode != "easy" && cleanMode != "pro" {
			writeError(w, http.StatusBadRequest, "ui_mode must be easy, pro, or empty")
			return
		}
		if err := s.repo.UpdateUserUIMode(r.Context(), u.ID, cleanMode); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
	}
	newHash := ""
	if strings.TrimSpace(req.NewPassword) != "" {
		if !wscrypto.VerifyPassword(req.CurrentPassword, u.PasswordHash) {
			writeError(w, http.StatusUnauthorized, "password attuale non valida")
			return
		}
		if len(req.NewPassword) < 8 {
			writeError(w, http.StatusBadRequest, "la nuova password deve contenere almeno 8 caratteri")
			return
		}
		hashed, hashErr := wscrypto.HashPassword(req.NewPassword)
		if hashErr != nil {
			writeError(w, http.StatusBadRequest, hashErr.Error())
			return
		}
		newHash = hashed
	}
	cleanName := strings.TrimSpace(req.Name)
	cleanLocale := strings.TrimSpace(req.Locale)
	if cleanLocale != "" {
		normLoc, ok := normalizeSupportedLocale(cleanLocale)
		if !ok {
			writeError(w, http.StatusBadRequest, "locale must be one of: "+supportedLocalesList)
			return
		}
		cleanLocale = normLoc
	}
	if err := s.repo.UpdateUserProfile(r.Context(), u.ID, cleanName, cleanLocale, newHash); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if newHash != "" {
		_, _ = s.repo.BumpUserSessionVersion(r.Context(), u.ID)
		_ = s.repo.AddAuditLog(r.Context(), &db.AuditLog{
			WorkspaceID: claims.WorkspaceID,
			ActorID:     claims.UserID,
			Action:      "USER_PASSWORD_CHANGED",
			TargetType:  "user",
			TargetID:    u.ID,
			Severity:    "info",
		})
	}
	updated, _ := s.repo.GetUserByID(r.Context(), u.ID)
	perms := s.resolveUserPermissions(r.Context(), claims)
	resp := map[string]any{
		"user":        updated,
		"permissions": perms,
	}
	if newHash != "" && updated != nil {
		if freshTok, tokErr := s.signJWT(updated); tokErr == nil && freshTok != "" {
			resp["token"] = freshTok
		}
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleListRBACPermissions(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, rbac.AllPermissions())
}

func (s *Server) handleStartLiveStream(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	id := r.PathValue("id")
	dev, err := s.repo.GetDevice(r.Context(), id)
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

	var req struct {
		FPS            int    `json:"fps"`
		MaxDurationSec int    `json:"max_duration_sec"`
		Quality        string `json:"quality"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)

	sess, dispatched := s.hub.StartLiveStream(dev.ID, dev.WorkspaceID, claims.UserID, req.FPS, req.MaxDurationSec, req.Quality)
	_ = s.repo.AddAuditLog(r.Context(), &db.AuditLog{
		WorkspaceID: claims.WorkspaceID,
		ActorID:     claims.UserID,
		Action:      "LIVE_STREAM_STARTED",
		TargetType:  "device",
		TargetID:    dev.ID,
	})
	writeJSON(w, http.StatusAccepted, map[string]any{
		"session":       sess,
		"dispatched_ws": dispatched,
	})
}

func (s *Server) handleStopLiveStream(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	id := r.PathValue("id")
	dev, err := s.repo.GetDevice(r.Context(), id)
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
	sess, dispatched := s.hub.StopLiveStream(id)
	_ = s.repo.AddAuditLog(r.Context(), &db.AuditLog{
		WorkspaceID: claims.WorkspaceID,
		ActorID:     claims.UserID,
		Action:      "LIVE_STREAM_STOPPED",
		TargetType:  "device",
		TargetID:    id,
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"stopped":       true,
		"dispatched_ws": dispatched,
		"session":       sess,
	})
}

func (s *Server) handleGetLiveStreamStatus(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	id := r.PathValue("id")
	dev, err := s.repo.GetDevice(r.Context(), id)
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
	sess := s.hub.GetLiveStream(id)
	writeJSON(w, http.StatusOK, map[string]any{
		"active":  sess != nil,
		"session": sess,
	})
}

func (s *Server) handleDeviceLiveFrame(w http.ResponseWriter, r *http.Request) {
	dev := r.Context().Value(ctxDevice).(*db.Device)
	rawBody, _ := r.Context().Value(ctxRawBody).([]byte)
	var frame map[string]any
	if err := json.Unmarshal(rawBody, &frame); err != nil || frame == nil || frame["frame_b64"] == nil {
		writeError(w, http.StatusBadRequest, "frame_b64 required")
		return
	}
	relayed := s.hub.RelayLiveFrame(dev.ID, dev.WorkspaceID, frame)
	if !relayed {
		writeError(w, http.StatusConflict, "no active live stream session for device")
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]string{"status": "relayed"})
}
