package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/whysignage/whysignage-core/server/internal/db"
	"github.com/whysignage/whysignage-core/server/internal/notify"
	"github.com/whysignage/whysignage-core/server/internal/rbac"
)

func (s *Server) registerV218Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/notifications/smtp", s.requirePermission(rbac.PermWorkspaceManage, s.handleGetWorkspaceSMTP))
	mux.HandleFunc("PUT /api/v1/notifications/smtp", s.requirePermission(rbac.PermWorkspaceManage, s.handleUpdateWorkspaceSMTP))
	mux.HandleFunc("POST /api/v1/notifications/smtp/test", s.requirePermission(rbac.PermWorkspaceManage, s.handleTestWorkspaceSMTP))
}

func (s *Server) resolveApprovalRecipientEmails(ctx context.Context, workspaceID string) string {
	users, err := s.repo.ListUsers(ctx, workspaceID)
	if err != nil {
		return ""
	}
	var out []string
	seen := make(map[string]struct{})
	for _, u := range users {
		role := strings.ToLower(strings.TrimSpace(u.Role))
		if role == "super_admin" || role == "admin" || role == "approver" {
			email := strings.TrimSpace(u.Email)
			if email != "" {
				if _, ok := seen[email]; !ok {
					seen[email] = struct{}{}
					out = append(out, email)
				}
			}
		}
	}
	return strings.Join(out, ", ")
}

func (s *Server) handleGetWorkspaceSMTP(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	cfg, err := s.repo.GetWorkspaceSMTPConfig(r.Context(), claims.WorkspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, cfg)
}

func (s *Server) handleUpdateWorkspaceSMTP(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	var req struct {
		Host          string  `json:"host"`
		Port          string  `json:"port"`
		Username      string  `json:"username"`
		Password      *string `json:"password"`
		ClearPassword bool    `json:"clear_password"`
		FromAddr      string  `json:"from_addr"`
		ToAddrs       string  `json:"to_addrs"`
		Enabled       bool    `json:"enabled"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	existing, err := s.repo.GetWorkspaceSMTPConfig(r.Context(), claims.WorkspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	host := strings.TrimSpace(req.Host)
	port := strings.TrimSpace(req.Port)
	if port == "" {
		port = "587"
	}
	fromAddr := strings.TrimSpace(req.FromAddr)
	if req.Enabled && (host == "" || fromAddr == "") {
		writeError(w, http.StatusBadRequest, "host and from_addr are required when SMTP is enabled")
		return
	}

	pw := existing.Password
	if req.ClearPassword {
		pw = ""
	} else if req.Password != nil && *req.Password != "" {
		pw = *req.Password
	}

	next := &db.WorkspaceSMTPConfig{
		WorkspaceID: claims.WorkspaceID,
		Host:        host,
		Port:        port,
		Username:    strings.TrimSpace(req.Username),
		Password:    pw,
		FromAddr:    fromAddr,
		ToAddrs:     strings.TrimSpace(req.ToAddrs),
		Enabled:     req.Enabled,
	}
	if err := s.repo.UpsertWorkspaceSMTPConfig(r.Context(), next); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = s.repo.AddAuditLog(r.Context(), &db.AuditLog{
		WorkspaceID: claims.WorkspaceID,
		ActorID:     claims.UserID,
		Action:      "SMTP_CONFIG_UPDATED",
		TargetType:  "smtp",
		TargetID:    claims.WorkspaceID,
		Severity:    "info",
		DetailsJSON: fmt.Sprintf(`{"host":%q,"port":%q,"enabled":%v}`, next.Host, next.Port, next.Enabled),
	})
	writeJSON(w, http.StatusOK, next)
}

func (s *Server) handleTestWorkspaceSMTP(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	cfg, err := s.repo.GetWorkspaceSMTPConfig(r.Context(), claims.WorkspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	var req struct {
		To string `json:"to"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)

	to := strings.TrimSpace(req.To)
	if to == "" {
		to = strings.TrimSpace(cfg.ToAddrs)
	}
	if to == "" {
		to = strings.TrimSpace(claims.Email)
	}
	if strings.TrimSpace(cfg.Host) == "" || strings.TrimSpace(cfg.FromAddr) == "" || to == "" {
		writeError(w, http.StatusBadRequest, "configure SMTP host, from_addr, and recipient email first")
		return
	}

	smtpCfg := notify.SMTPConfig{
		Host: cfg.Host,
		Port: cfg.Port,
		User: cfg.Username,
		Pass: cfg.Password,
		From: cfg.FromAddr,
		To:   to,
	}
	if err := notify.SendEmail(r.Context(), smtpCfg, "[WhySignage] Test SMTP Config", "Verifica invio email notifiche WhySignage riuscita."); err != nil {
		writeError(w, http.StatusBadGateway, "smtp send failed: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"status": "sent",
		"to":     to,
		"host":   cfg.Host,
		"port":   cfg.Port,
	})
}
