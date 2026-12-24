package api

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"math"
	"net"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	wscrypto "github.com/whysignage/whysignage-core/pkg/crypto"
	"github.com/whysignage/whysignage-core/pkg/netguard"
	"github.com/whysignage/whysignage-core/pkg/plugin"
	"github.com/whysignage/whysignage-core/pkg/protocol"
	"github.com/whysignage/whysignage-core/pkg/tagexpr"
	"github.com/whysignage/whysignage-core/pkg/version"
	"github.com/whysignage/whysignage-core/server/internal/db"
	"github.com/whysignage/whysignage-core/server/internal/notify"
	"github.com/whysignage/whysignage-core/server/internal/pluginstore"
	"github.com/whysignage/whysignage-core/server/internal/rbac"
)

func containsStr(list []string, target string) bool {
	for _, v := range list {
		if v == target {
			return true
		}
	}
	return false
}

func (s *Server) registerPhase2Routes(mux *http.ServeMux) {
	// RBAC Roles & Users
	mux.HandleFunc("GET /api/v1/roles", s.requirePermission(rbac.PermUsersManage, s.handleListRoles))
	mux.HandleFunc("POST /api/v1/roles", s.requirePermission(rbac.PermUsersManage, s.handleCreateRole))
	mux.HandleFunc("PUT /api/v1/roles/{id}", s.requirePermission(rbac.PermUsersManage, s.handleUpdateRole))
	mux.HandleFunc("DELETE /api/v1/roles/{id}", s.requirePermission(rbac.PermUsersManage, s.handleDeleteRole))

	mux.HandleFunc("GET /api/v1/users", s.requirePermission(rbac.PermUsersManage, s.handleListUsers))
	mux.HandleFunc("POST /api/v1/users", s.requirePermission(rbac.PermUsersManage, s.handleCreateUser))
	mux.HandleFunc("PATCH /api/v1/users/{id}", s.requirePermission(rbac.PermUsersManage, s.handleUpdateUser))
	mux.HandleFunc("DELETE /api/v1/users/{id}", s.requirePermission(rbac.PermUsersManage, s.handleDeleteUser))

	// Approval Workflows & Webhooks
	mux.HandleFunc("GET /api/v1/approvals", s.requirePermission(rbac.PermTemplatesRead, s.handleListApprovals))
	mux.HandleFunc("POST /api/v1/approvals", s.requirePermission(rbac.PermTemplatesWrite, s.handleCreateApproval))
	mux.HandleFunc("GET /api/v1/approvals/{id}", s.requirePermission(rbac.PermTemplatesRead, s.handleGetApproval))
	mux.HandleFunc("POST /api/v1/approvals/{id}/review", s.requirePermission(rbac.PermApprovalsReview, s.handleReviewApproval))
	mux.HandleFunc("GET /api/v1/approvals/{id}/quick-link", s.requirePermission(rbac.PermApprovalsReview, s.handleGetApprovalQuickLink))
	mux.HandleFunc("GET /approvals/quick/{id}", s.handleQuickApprovalPage)
	mux.HandleFunc("POST /approvals/quick/{id}", s.handleQuickApprovalSubmit)

	mux.HandleFunc("GET /api/v1/webhooks", s.requirePermission(rbac.PermWorkspaceManage, s.handleListWebhooks))
	mux.HandleFunc("POST /api/v1/webhooks", s.requirePermission(rbac.PermWorkspaceManage, s.handleCreateWebhook))
	mux.HandleFunc("POST /api/v1/webhooks/{id}/test", s.requirePermission(rbac.PermWorkspaceManage, s.handleTestWebhook))
	mux.HandleFunc("DELETE /api/v1/webhooks/{id}", s.requirePermission(rbac.PermWorkspaceManage, s.handleDeleteWebhook))

	// Timed Slot Overrides (Req. 24)
	mux.HandleFunc("GET /api/v1/overrides", s.requirePermission(rbac.PermPlaylistsRead, s.handleListOverrides))
	mux.HandleFunc("POST /api/v1/overrides", s.requirePermission(rbac.PermPlaylistsWrite, s.handleCreateOverride))
	mux.HandleFunc("PUT /api/v1/overrides/{id}", s.requirePermission(rbac.PermPlaylistsWrite, s.handleUpdateOverride))
	mux.HandleFunc("DELETE /api/v1/overrides/{id}", s.requirePermission(rbac.PermPlaylistsWrite, s.handleDeleteOverride))

	// Fleet Map, Location, Screenshots & Remote Commands
	mux.HandleFunc("GET /api/v1/fleet/map", s.requirePermission(rbac.PermDevicesRead, s.handleFleetMap))
	mux.HandleFunc("PATCH /api/v1/devices/{id}/location", s.requirePermission(rbac.PermDevicesWrite, s.handleUpdateDeviceLocation))
	mux.HandleFunc("POST /api/v1/devices/{id}/screenshot-request", s.requirePermission(rbac.PermDevicesPreview, s.handleRequestDeviceScreenshot))
	mux.HandleFunc("GET /api/v1/devices/{id}/screenshot", s.requirePermission(rbac.PermDevicesPreview, s.handleGetDeviceScreenshot))
	mux.HandleFunc("POST /api/v1/devices/{id}/command", s.requirePermission(rbac.PermDevicesWrite, s.handleDeviceCommand))

	// Analytics: Proof-of-Play & Touch Interactions
	mux.HandleFunc("GET /api/v1/analytics/proof-of-play", s.requirePermission(rbac.PermAnalyticsRead, s.handleListProofOfPlay))
	mux.HandleFunc("GET /api/v1/analytics/interactions", s.requirePermission(rbac.PermAnalyticsRead, s.handleInteractionAnalytics))

	// Plugin Store v1
	mux.HandleFunc("GET /api/v1/plugins/store", s.requirePermission(rbac.PermPluginsManage, s.handlePluginStoreCatalog))
	mux.HandleFunc("GET /api/v1/plugins/installed", s.requirePermission(rbac.PermPluginsManage, s.handleListInstalledPlugins))
	mux.HandleFunc("POST /api/v1/plugins/install", s.requirePermission(rbac.PermPluginsManage, s.handleInstallPlugin))
	mux.HandleFunc("POST /api/v1/plugins/upload-zip", s.requirePermission(rbac.PermPluginsManage, s.handleUploadPluginZip))
	mux.HandleFunc("PUT /api/v1/plugins/{id}/config", s.requirePermission(rbac.PermPluginsManage, s.handleUpdatePluginConfig))
	mux.HandleFunc("PATCH /api/v1/plugins/{id}/toggle", s.requirePermission(rbac.PermPluginsManage, s.handleTogglePlugin))
	mux.HandleFunc("DELETE /api/v1/plugins/{id}", s.requirePermission(rbac.PermPluginsManage, s.handleUninstallPlugin))

	// OTA Releases
	mux.HandleFunc("GET /api/v1/ota/releases", s.requirePermission(rbac.PermOTAManage, s.handleListOTAReleases))
	mux.HandleFunc("POST /api/v1/ota/releases", s.requirePermission(rbac.PermOTAManage, s.handleUploadOTARelease))
	mux.HandleFunc("POST /api/v1/ota/releases/{id}/rollout", s.requirePermission(rbac.PermOTAManage, s.handleRolloutOTARelease))
	mux.HandleFunc("POST /api/v1/ota/releases/{id}/promote", s.requirePermission(rbac.PermOTAManage, s.handlePromoteOTARelease))
	mux.HandleFunc("DELETE /api/v1/ota/releases/{id}", s.requirePermission(rbac.PermOTAManage, s.handleDeleteOTARelease))

	// Device-authenticated Phase 2 ingest & OTA endpoints
	mux.HandleFunc("POST /api/v1/device/proof-of-play", s.requireDevice(false, s.handleDeviceProofOfPlay))
	mux.HandleFunc("POST /api/v1/device/interactions", s.requireDevice(false, s.handleDeviceInteractions))
	mux.HandleFunc("POST /api/v1/device/screenshot", s.requireDevice(false, s.handleDeviceScreenshotUpload))
	mux.HandleFunc("POST /api/v1/device/location", s.requireDevice(false, s.handleDeviceReportLocation))
	mux.HandleFunc("GET /api/v1/device/ota/latest", s.requireDevice(false, s.handleDeviceLatestOTA))
	s.registerV218Routes(mux)
}

func (s *Server) handleListRoles(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	roles, err := s.repo.ListRoles(r.Context(), claims.WorkspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, roles)
}

// mayDelegateRole enforces the acting administrator's privilege and group ceilings.
func (s *Server) mayDelegateRole(r *http.Request, claims *UserClaims, role *db.Role) bool {
	if role == nil || role.WorkspaceID != claims.WorkspaceID || strings.EqualFold(role.Slug, "super_admin") {
		return false
	}
	perms := s.resolveUserPermissions(r.Context(), claims)
	for _, perm := range role.Permissions {
		if !rbac.HasPermission(perms, perm) {
			return false
		}
	}
	groups := s.resolveUserAllowedGroups(r.Context(), r, claims)
	if len(groups) != 0 && len(role.AllowedGroupIDs) == 0 {
		return false
	}
	for _, group := range role.AllowedGroupIDs {
		if !canAccessDeviceGroup(groups, group) {
			return false
		}
		g, err := s.repo.GetGroup(r.Context(), group)
		if err != nil || g.WorkspaceID != claims.WorkspaceID {
			return false
		}
	}
	return true
}

func (s *Server) resolveAssignableRole(r *http.Request, claims *UserClaims, slug, id string) *db.Role {
	var role *db.Role
	var err error
	if id = strings.TrimSpace(id); id != "" {
		role, err = s.repo.GetRole(r.Context(), id)
		if err == nil && strings.TrimSpace(slug) != "" && slug != role.Slug {
			return nil
		}
	} else {
		role, err = s.repo.GetRoleBySlug(r.Context(), claims.WorkspaceID, strings.TrimSpace(slug))
	}
	if err != nil || !s.mayDelegateRole(r, claims, role) {
		return nil
	}
	return role
}

func (s *Server) mayManageTargetUser(r *http.Request, claims *UserClaims, target *db.User) bool {
	if target == nil || target.WorkspaceID != claims.WorkspaceID || strings.EqualFold(target.Role, "super_admin") {
		return false
	}
	return s.resolveAssignableRole(r, claims, target.Role, target.RoleID) != nil
}

func (s *Server) handleCreateRole(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	var req struct {
		Name            string   `json:"name"`
		Slug            string   `json:"slug"`
		Permissions     []string `json:"permissions"`
		AllowedGroupIDs []string `json:"allowed_group_ids"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.Name) == "" {
		writeError(w, http.StatusBadRequest, "role name required")
		return
	}
	slug := strings.TrimSpace(req.Slug)
	if slug == "" {
		slug = strings.ToLower(strings.ReplaceAll(strings.TrimSpace(req.Name), " ", "_"))
	}
	role := &db.Role{
		WorkspaceID:     claims.WorkspaceID,
		Name:            strings.TrimSpace(req.Name),
		Slug:            slug,
		Permissions:     req.Permissions,
		AllowedGroupIDs: compactTrimmedList(req.AllowedGroupIDs),
	}
	if !s.mayDelegateRole(r, claims, role) {
		writeError(w, http.StatusForbidden, "role exceeds delegable privileges")
		return
	}
	if err := s.repo.SaveRole(r.Context(), role); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = s.repo.AddAuditLog(r.Context(), &db.AuditLog{
		WorkspaceID: claims.WorkspaceID,
		ActorID:     claims.UserID,
		Action:      "ROLE_CREATED",
		TargetType:  "role",
		TargetID:    role.ID,
		DetailsJSON: fmt.Sprintf(`{"name":%q,"slug":%q}`, role.Name, role.Slug),
	})
	writeJSON(w, http.StatusCreated, role)
}

func (s *Server) handleUpdateRole(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	id := r.PathValue("id")
	role, err := s.repo.GetRole(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, "role not found")
		return
	}
	if !s.mayDelegateRole(r, claims, role) {
		writeError(w, http.StatusForbidden, "forbidden workspace")
		return
	}
	var req struct {
		Name            string    `json:"name"`
		Permissions     []string  `json:"permissions"`
		AllowedGroupIDs *[]string `json:"allowed_group_ids"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if req.Name != "" {
		role.Name = req.Name
	}
	if req.Permissions != nil {
		role.Permissions = req.Permissions
	}
	if req.AllowedGroupIDs != nil {
		role.AllowedGroupIDs = compactTrimmedList(*req.AllowedGroupIDs)
	}
	if !s.mayDelegateRole(r, claims, role) {
		writeError(w, http.StatusForbidden, "role exceeds delegable privileges")
		return
	}
	if err := s.repo.SaveRole(r.Context(), role); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, role)
}

// Allow only a workspace administrator to remove an unused custom role
// left by an earlier group deletion. Never change its stored scope or grant it.
func (s *Server) mayDeleteUnusedOrphan(r *http.Request, claims *UserClaims, role *db.Role) bool {
	if role == nil || role.IsSystem || role.WorkspaceID != claims.WorkspaceID || claims.Role != "super_admin" {
		return false
	}
	candidate := *role
	candidate.AllowedGroupIDs = nil
	if !s.mayDelegateRole(r, claims, &candidate) {
		return false
	}
	missing := false
	for _, id := range role.AllowedGroupIDs {
		g, err := s.repo.GetGroup(r.Context(), id)
		if errors.Is(err, db.ErrNotFound) {
			missing = true
			continue
		}
		if err != nil || g.WorkspaceID != claims.WorkspaceID {
			return false
		}
	}
	if !missing {
		return false
	}
	users, err := s.repo.ListUsers(r.Context(), claims.WorkspaceID)
	if err != nil {
		return false
	}
	for _, u := range users {
		if u.RoleID == role.ID || strings.EqualFold(u.Role, role.Slug) {
			return false
		}
	}
	return true
}

func (s *Server) handleDeleteRole(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	id := r.PathValue("id")
	role, err := s.repo.GetRole(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, "role not found")
		return
	}
	if !s.mayDelegateRole(r, claims, role) && !s.mayDeleteUnusedOrphan(r, claims, role) {
		writeError(w, http.StatusForbidden, "forbidden workspace")
		return
	}
	if role.IsSystem {
		writeError(w, http.StatusBadRequest, "cannot delete system role")
		return
	}
	if err := s.repo.DeleteRole(r.Context(), id); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = s.repo.AddAuditLog(r.Context(), &db.AuditLog{
		WorkspaceID: claims.WorkspaceID,
		ActorID:     claims.UserID,
		Action:      "ROLE_DELETED",
		TargetType:  "role",
		TargetID:    id,
	})
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleListUsers(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	users, err := s.repo.ListUsers(r.Context(), claims.WorkspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = s.repo.EnrichUsersMFAStatus(r.Context(), users)
	writeJSON(w, http.StatusOK, users)
}

func (s *Server) handleCreateUser(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	var req struct {
		Email    string `json:"email"`
		Name     string `json:"name"`
		Password string `json:"password"`
		Role     string `json:"role"`
		RoleID   string `json:"role_id"`
		Locale   string `json:"locale"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.Email) == "" || len(req.Password) < 8 {
		writeError(w, http.StatusBadRequest, "valid email and password (>=8 chars) required")
		return
	}
	userCount, _ := s.repo.CountUsersByWorkspace(r.Context(), claims.WorkspaceID)
	if err := s.checkWorkspaceQuota(r.Context(), claims.WorkspaceID, "users", int64(userCount)); err != nil {
		writeError(w, http.StatusPaymentRequired, err.Error())
		return
	}
	hash, err := wscrypto.HashPassword(req.Password)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if strings.TrimSpace(req.Role) == "" && strings.TrimSpace(req.RoleID) == "" {
		req.Role = "viewer"
	}
	role := s.resolveAssignableRole(r, claims, req.Role, req.RoleID)
	if role == nil {
		writeError(w, http.StatusForbidden, "role cannot be assigned")
		return
	}
	if req.Locale == "" {
		req.Locale = "it"
	}
	u := &db.User{
		WorkspaceID:  claims.WorkspaceID,
		Email:        strings.ToLower(strings.TrimSpace(req.Email)),
		Name:         strings.TrimSpace(req.Name),
		PasswordHash: hash,
		Role:         role.Slug,
		RoleID:       role.ID,
		Locale:       req.Locale,
	}
	if err := s.repo.CreateUser(r.Context(), u); err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, u)
}

func (s *Server) handleUpdateUser(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	id := r.PathValue("id")
	targetUser, err := s.repo.GetUserByID(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, "user not found")
		return
	}
	if !s.mayManageTargetUser(r, claims, targetUser) {
		writeError(w, http.StatusForbidden, "forbidden workspace")
		return
	}
	var req struct {
		Name   string `json:"name"`
		Role   string `json:"role"`
		RoleID string `json:"role_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	roleSlug, roleID := "", ""
	if strings.TrimSpace(req.Role) != "" || strings.TrimSpace(req.RoleID) != "" {
		role := s.resolveAssignableRole(r, claims, req.Role, req.RoleID)
		if role == nil {
			writeError(w, http.StatusForbidden, "role cannot be assigned")
			return
		}
		roleSlug, roleID = role.Slug, role.ID
	}
	if err := s.repo.UpdateUserRole(r.Context(), id, roleSlug, roleID, req.Name); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = s.repo.AddAuditLog(r.Context(), &db.AuditLog{
		WorkspaceID: claims.WorkspaceID,
		ActorID:     claims.UserID,
		Action:      "USER_ROLE_UPDATED",
		TargetType:  "user",
		TargetID:    id,
		DetailsJSON: fmt.Sprintf(`{"role":%q}`, roleSlug),
	})
	u, _ := s.repo.GetUserByID(r.Context(), id)
	writeJSON(w, http.StatusOK, u)
}

func (s *Server) handleDeleteUser(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	id := r.PathValue("id")
	targetUser, err := s.repo.GetUserByID(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, "user not found")
		return
	}
	if !s.mayManageTargetUser(r, claims, targetUser) {
		writeError(w, http.StatusForbidden, "forbidden workspace")
		return
	}
	if err := s.repo.DeleteUser(r.Context(), id); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) dispatchNotifications(workspaceID, event string, payload map[string]any) {
	ctx := context.Background()
	var targets []notify.WebhookTarget
	var aliasTargets []notify.WebhookTarget
	if hooks, err := s.repo.ListWebhooks(ctx, workspaceID); err == nil {
		for _, h := range hooks {
			if !h.Enabled {
				continue
			}
			t := notify.WebhookTarget{Name: h.Name, URL: h.URL, Secret: h.Secret}
			if len(h.Events) == 0 || containsStr(h.Events, event) || containsStr(h.Events, "*") {
				targets = append(targets, t)
			} else if event == "draft.awaiting_approval" && containsStr(h.Events, "approval") {
				aliasTargets = append(aliasTargets, t)
			}
		}
	}

	var smtpOverride *notify.SMTPConfig
	if wsSMTP, err := s.repo.GetWorkspaceSMTPConfig(ctx, workspaceID); err == nil && wsSMTP != nil && wsSMTP.Enabled &&
		strings.TrimSpace(wsSMTP.Host) != "" && strings.TrimSpace(wsSMTP.FromAddr) != "" {
		toAddrs := strings.TrimSpace(wsSMTP.ToAddrs)
		if toAddrs == "" && (event == "approval" || event == "draft.awaiting_approval") {
			toAddrs = s.resolveApprovalRecipientEmails(ctx, workspaceID)
		}
		if toAddrs != "" {
			cfg := notify.SMTPConfig{
				Host: strings.TrimSpace(wsSMTP.Host),
				Port: strings.TrimSpace(wsSMTP.Port),
				User: strings.TrimSpace(wsSMTP.Username),
				Pass: wsSMTP.Password,
				From: strings.TrimSpace(wsSMTP.FromAddr),
				To:   toAddrs,
			}
			smtpOverride = &cfg
		}
	}

	envSMTP := s.notifier.EnvSMTP()
	hasEnvSMTP := strings.TrimSpace(envSMTP.Host) != "" && strings.TrimSpace(envSMTP.From) != "" && strings.TrimSpace(envSMTP.To) != ""
	if len(targets) > 0 || smtpOverride != nil || hasEnvSMTP {
		go s.notifier.SendWithSMTP(ctx, targets, smtpOverride, event, payload)
	}
	if len(aliasTargets) > 0 {
		go s.notifier.SendWithSMTP(ctx, aliasTargets, nil, "approval", payload)
	}
}

func (s *Server) handleListApprovals(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	items, err := s.repo.ListApprovalRequests(r.Context(), claims.WorkspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if items == nil {
		items = []db.ApprovalRequest{}
	}
	writeJSON(w, http.StatusOK, items)
}

func (s *Server) handleCreateApproval(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	var req struct {
		ResourceType      string          `json:"resource_type"`
		ResourceID        string          `json:"resource_id"`
		ZoneID            string          `json:"zone_id"`
		Policy            string          `json:"policy"`
		RequiredApprovals int             `json:"required_approvals"`
		Payload           json.RawMessage `json:"payload"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.ResourceType == "" || req.ResourceID == "" {
		writeError(w, http.StatusBadRequest, "resource_type and resource_id required")
		return
	}
	if req.Policy == "" {
		req.Policy = "single"
	}
	if req.RequiredApprovals <= 0 {
		req.RequiredApprovals = 1
	}
	payloadStr := "{}"
	if len(req.Payload) > 0 {
		payloadStr = string(req.Payload)
	}
	ar := &db.ApprovalRequest{
		WorkspaceID:       claims.WorkspaceID,
		ResourceType:      req.ResourceType,
		ResourceID:        req.ResourceID,
		ZoneID:            req.ZoneID,
		SubmittedBy:       claims.UserID,
		Status:            "pending_approval",
		Policy:            req.Policy,
		RequiredApprovals: req.RequiredApprovals,
		PayloadJSON:       payloadStr,
		Reviews:           []db.ApprovalReview{},
	}
	if err := s.repo.CreateApprovalRequest(r.Context(), ar); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.hub.BroadcastWorkspace(claims.WorkspaceID, "approval_created", ar)
	reviewURL := s.buildTrustedNotificationApprovalURL(r.Context(), ar)
	s.dispatchNotifications(claims.WorkspaceID, "approval", map[string]any{
		"request_id": ar.ID, "resource_type": ar.ResourceType, "resource_id": ar.ResourceID, "status": ar.Status, "review_url": reviewURL,
	})
	writeJSON(w, http.StatusCreated, ar)
}

func (s *Server) handleGetApproval(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	ar, err := s.repo.GetApprovalRequest(r.Context(), r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusNotFound, "approval request not found")
		return
	}
	if ar.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusForbidden, "forbidden workspace")
		return
	}
	writeJSON(w, http.StatusOK, ar)
}

func (s *Server) resolveApprovalZoneApproverRoles(ctx context.Context, ar *db.ApprovalRequest) []string {
	if ar == nil || ar.ZoneID == "" {
		return nil
	}
	if ar.ResourceType == "template" {
		if tpl, err := s.repo.GetTemplate(ctx, ar.ResourceID); err == nil {
			for _, z := range tpl.Zones {
				if z.ID == ar.ZoneID && len(z.ApproverRoleIDs) > 0 {
					return z.ApproverRoleIDs
				}
			}
		}
		return nil
	}
	if ar.ResourceType == "playlist" {
		if tpls, err := s.repo.ListTemplates(ctx, ar.WorkspaceID); err == nil {
			for _, tpl := range tpls {
				for _, z := range tpl.Zones {
					if z.ID == ar.ZoneID && z.PlaylistID == ar.ResourceID && len(z.ApproverRoleIDs) > 0 {
						return z.ApproverRoleIDs
					}
				}
			}
		}
	}
	return nil
}

func (s *Server) handleReviewApproval(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	id := r.PathValue("id")
	ar, err := s.repo.GetApprovalRequest(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, "approval request not found")
		return
	}
	if ar.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusForbidden, "forbidden workspace")
		return
	}
	if ar.Status != "pending_approval" {
		writeError(w, http.StatusConflict, "approval request already finalized: "+ar.Status)
		return
	}
	if !s.isAdminUser(r, claims) {
		approverRoles := s.resolveApprovalZoneApproverRoles(r.Context(), ar)
		if len(approverRoles) > 0 {
			userRoleID := s.resolveUserRoleID(r.Context(), claims)
			if !containsStr(approverRoles, userRoleID) {
				writeError(w, http.StatusForbidden, "reviewer role is not designated as approver for this zone")
				return
			}
		}
	}
	var req struct {
		Decision string `json:"decision"`
		Comment  string `json:"comment"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || (req.Decision != "approved" && req.Decision != "rejected") {
		writeError(w, http.StatusBadRequest, "decision must be 'approved' or 'rejected'")
		return
	}
	if !s.isAdminUser(r, claims) && req.Decision == "approved" && ar.SubmittedBy != "" && ar.SubmittedBy == claims.UserID {
		writeError(w, http.StatusForbidden, "submitter cannot self-approve own approval request")
		return
	}

	rev := &db.ApprovalReview{
		RequestID:  ar.ID,
		ReviewerID: claims.UserID,
		Decision:   req.Decision,
		Comment:    req.Comment,
	}
	if err := s.repo.AddApprovalReview(r.Context(), rev); err != nil {
		writeError(w, http.StatusConflict, "reviewer has already voted on this request")
		return
	}

	updated, _ := s.repo.GetApprovalRequest(r.Context(), ar.ID)
	approvedCount := 0
	for _, item := range updated.Reviews {
		if item.Decision == "approved" {
			approvedCount++
		}
	}

	if req.Decision == "rejected" {
		_ = s.repo.UpdateApprovalStatus(r.Context(), ar.ID, "rejected")
		if ar.ResourceType == "agent_changeset" {
			s.rejectApprovedAgentChangeSet(r.Context(), ar)
		}
	} else if approvedCount >= ar.RequiredApprovals {
		_ = s.repo.UpdateApprovalStatus(r.Context(), ar.ID, "approved")
		s.applyApprovedPayload(r.Context(), updated)
	}

	finalReq, _ := s.repo.GetApprovalRequest(r.Context(), ar.ID)
	_ = s.repo.AddAuditLog(r.Context(), &db.AuditLog{
		WorkspaceID: claims.WorkspaceID,
		ActorID:     claims.UserID,
		Action:      "APPROVAL_REVIEWED_" + strings.ToUpper(req.Decision),
		TargetType:  "approval_request",
		TargetID:    ar.ID,
	})
	s.hub.BroadcastWorkspace(claims.WorkspaceID, "approval_updated", finalReq)
	s.dispatchNotifications(claims.WorkspaceID, "approval", map[string]any{
		"request_id": finalReq.ID, "status": finalReq.Status, "decision": req.Decision, "reviewer": claims.Email,
	})
	writeJSON(w, http.StatusOK, finalReq)
}

func (s *Server) applyApprovedPayload(ctx context.Context, ar *db.ApprovalRequest) {
	if ar == nil || ar.PayloadJSON == "" || ar.PayloadJSON == "{}" {
		return
	}
	switch ar.ResourceType {
	case "template":
		var tpl db.Template
		if err := json.Unmarshal([]byte(ar.PayloadJSON), &tpl); err == nil && len(tpl.Zones) > 0 {
			tpl.ID = ar.ResourceID
			tpl.WorkspaceID = ar.WorkspaceID
			if err := s.repo.SaveTemplate(ctx, &tpl); err == nil {
				s.notifyTemplateDevices(ctx, ar.WorkspaceID, map[string]struct{}{tpl.ID: {}}, map[string]string{
					"template_id": tpl.ID,
					"approval_id": ar.ID,
				})
			}
		}
	case "playlist":
		var pl db.Playlist
		if err := json.Unmarshal([]byte(ar.PayloadJSON), &pl); err == nil {
			pl.ID = ar.ResourceID
			pl.WorkspaceID = ar.WorkspaceID
			if err := s.repo.SavePlaylist(ctx, &pl); err == nil {
				affected := make(map[string]struct{})
				if tpls, err := s.repo.ListTemplates(ctx, ar.WorkspaceID); err == nil {
					for _, tpl := range tpls {
						for _, z := range tpl.Zones {
							if z.PlaylistID == pl.ID {
								affected[tpl.ID] = struct{}{}
								break
							}
						}
					}
				}
				affectedPlaylists := map[string]struct{}{pl.ID: {}}
				s.notifyContentDevices(ctx, ar.WorkspaceID, affected, affectedPlaylists, map[string]string{
					"playlist_id": pl.ID,
					"approval_id": ar.ID,
				})
			}
		}
	case "publish":
		var payload struct {
			TemplateID string   `json:"template_id"`
			DeviceIDs  []string `json:"device_ids"`
		}
		if err := json.Unmarshal([]byte(ar.PayloadJSON), &payload); err == nil && payload.TemplateID != "" {
			var updated []string
			for _, devID := range payload.DeviceIDs {
				dev, gErr := s.repo.GetDevice(ctx, devID)
				if gErr != nil || dev.WorkspaceID != ar.WorkspaceID {
					continue
				}
				if dev.AssignmentLocked && dev.TemplateID != payload.TemplateID {
					continue
				}
				if err := s.repo.PublishDeviceTemplate(ctx, dev.WorkspaceID, dev.ID, payload.TemplateID); err == nil {
					s.hub.SendToDevice(dev.ID, "manifest_update", map[string]string{"template_id": payload.TemplateID})
					updated = append(updated, dev.ID)
				}
			}
			_ = s.repo.AddAuditLog(ctx, &db.AuditLog{
				WorkspaceID: ar.WorkspaceID,
				ActorID:     ar.SubmittedBy,
				Action:      "TEMPLATE_PUBLISHED_APPROVED",
				TargetType:  "template",
				TargetID:    payload.TemplateID,
				DetailsJSON: fmt.Sprintf(`{"approval_id":%q,"device_count":%d}`, ar.ID, len(updated)),
			})
			s.hub.BroadcastWorkspace(ar.WorkspaceID, "manifest_published", map[string]any{
				"template_id": payload.TemplateID,
				"device_ids":  updated,
			})
		}
	case "agent_changeset":
		s.executeApprovedAgentChangeSet(ctx, ar)
	case "agent_changeset_rollback":
		s.executeApprovedAgentRollback(ctx, ar)
	}
}

func parseTrustedBaseURL(raw string) (string, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", false
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || strings.TrimSpace(u.Host) == "" {
		return "", false
	}
	host := sanitizePortalHost(u.Host)
	if host == "" {
		return "", false
	}
	return u.Scheme + "://" + host, true
}

func isLoopbackHostOnly(rawHost string) bool {
	h := strings.TrimSpace(rawHost)
	if h == "" {
		return false
	}
	if splitH, _, err := net.SplitHostPort(h); err == nil {
		h = splitH
	}
	h = strings.ToLower(strings.Trim(h, "[]"))
	return h == "localhost" || h == "127.0.0.1" || h == "::1"
}

// configuredPublicBaseURL resolves the canonical public base URL strictly from trusted server-side configuration
// (PUBLIC_BASE_URL, PUBLIC_ORIGIN, verified workspace branding domain, or explicit https CORS_ALLOWED_ORIGINS).
// It NEVER trusts request Host or X-Forwarded-Proto headers.
func (s *Server) configuredPublicBaseURL(ctx context.Context, workspaceID string) (string, bool) {
	for _, envKey := range []string{"PUBLIC_BASE_URL", "PUBLIC_ORIGIN"} {
		if base, ok := parseTrustedBaseURL(os.Getenv(envKey)); ok {
			return base, true
		}
	}
	if workspaceID != "" {
		s.hooksMu.RLock()
		bp := s.brandingProvider
		s.hooksMu.RUnlock()
		if bp != nil {
			if b, err := bp.ResolveBranding(ctx, workspaceID, ""); err == nil {
				if dom := sanitizePortalHost(b.Domain); dom != "" {
					return "https://" + dom, true
				}
			}
		}
	}
	if corsRaw := strings.TrimSpace(os.Getenv("CORS_ALLOWED_ORIGINS")); corsRaw != "" {
		for _, part := range strings.Split(corsRaw, ",") {
			cand := strings.TrimSpace(part)
			if cand == "" || cand == "*" || strings.Contains(cand, "*") {
				continue
			}
			if base, ok := parseTrustedBaseURL(cand); ok && strings.HasPrefix(base, "https://") {
				return base, true
			}
		}
	}
	return "", false
}

// discoveryBaseURL returns the canonical server base URL for unauthenticated discovery/metadata endpoints
// (/.well-known/oauth-authorization-server, /.well-known/oauth-protected-resource, /.well-known/agent.json,
// /api/v1/openapi.json, WWW-Authenticate). Never reflects untrusted non-loopback Host headers.
func (s *Server) discoveryBaseURL(r *http.Request) string {
	ctx := context.Background()
	if r != nil {
		ctx = r.Context()
	}
	if base, ok := s.configuredPublicBaseURL(ctx, ""); ok {
		return base
	}
	if r != nil {
		if host := sanitizePortalHost(r.Host); host != "" && isLoopbackHostOnly(host) {
			scheme := "http"
			if r.TLS != nil || (strings.EqualFold(strings.TrimSpace(os.Getenv("TRUST_PROXY_HEADERS")), "true") &&
				strings.EqualFold(strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")), "https")) {
				scheme = "https"
			}
			return scheme + "://" + host
		}
	}
	return "http://localhost:8080"
}

func (s *Server) publicBaseURL(r *http.Request) string {
	ctx := context.Background()
	if r != nil {
		ctx = r.Context()
	}
	if base, ok := s.configuredPublicBaseURL(ctx, ""); ok {
		return base
	}
	if r != nil {
		if host := sanitizePortalHost(r.Host); host != "" {
			scheme := "http"
			if r.TLS != nil {
				scheme = "https"
			} else if strings.EqualFold(strings.TrimSpace(os.Getenv("TRUST_PROXY_HEADERS")), "true") {
				if fp := strings.ToLower(strings.TrimSpace(r.Header.Get("X-Forwarded-Proto"))); fp == "https" || fp == "http" {
					scheme = fp
				}
			}
			return scheme + "://" + host
		}
	}
	return "http://localhost:8080"
}

func (s *Server) signQuickApprovalToken(requestID, workspaceID string, ttl time.Duration) (string, time.Time) {
	if ttl <= 0 {
		ttl = 48 * time.Hour
	}
	expiresAt := time.Now().UTC().Add(ttl)
	payload := requestID + "|" + workspaceID + "|" + strconv.FormatInt(expiresAt.Unix(), 10)
	mac := hmac.New(sha256.New, s.jwtSecret)
	_, _ = mac.Write([]byte("whysignage-quick-approval-v1:" + payload))
	sig := mac.Sum(nil)
	return base64.RawURLEncoding.EncodeToString([]byte(payload)) + "." + base64.RawURLEncoding.EncodeToString(sig), expiresAt
}

func (s *Server) verifyQuickApprovalToken(token, expectedRequestID string) (string, bool) {
	parts := strings.Split(strings.TrimSpace(token), ".")
	if len(parts) != 2 {
		return "", false
	}
	payloadBytes, err1 := base64.RawURLEncoding.DecodeString(parts[0])
	sigBytes, err2 := base64.RawURLEncoding.DecodeString(parts[1])
	if err1 != nil || err2 != nil {
		return "", false
	}
	mac := hmac.New(sha256.New, s.jwtSecret)
	_, _ = mac.Write([]byte("whysignage-quick-approval-v1:" + string(payloadBytes)))
	expectedSig := mac.Sum(nil)
	if !hmac.Equal(sigBytes, expectedSig) {
		return "", false
	}
	fields := strings.Split(string(payloadBytes), "|")
	if len(fields) != 3 {
		return "", false
	}
	reqID, wsID, expRaw := fields[0], fields[1], fields[2]
	if reqID == "" || reqID != expectedRequestID || wsID == "" {
		return "", false
	}
	expUnix, err := strconv.ParseInt(expRaw, 10, 64)
	if err != nil || time.Now().UTC().Unix() > expUnix {
		return "", false
	}
	return wsID, true
}

// buildTrustedNotificationApprovalURL mints a 1-click quick-approval link ONLY when a trusted
// server-side public base URL is configured (PUBLIC_BASE_URL, PUBLIC_ORIGIN, verified workspace
// branding domain, or explicit https CORS_ALLOWED_ORIGINS). It NEVER derives the host from
// request headers, preventing editors from poisoning approver notifications with an attacker domain.
func (s *Server) buildTrustedNotificationApprovalURL(ctx context.Context, ar *db.ApprovalRequest) string {
	if ar == nil {
		return ""
	}
	base, ok := s.configuredPublicBaseURL(ctx, ar.WorkspaceID)
	if !ok {
		return ""
	}
	tok, _ := s.signQuickApprovalToken(ar.ID, ar.WorkspaceID, 48*time.Hour)
	return fmt.Sprintf("%s/approvals/quick/%s?token=%s", base, url.PathEscape(ar.ID), url.QueryEscape(tok))
}

func (s *Server) buildQuickApprovalURL(r *http.Request, ar *db.ApprovalRequest) (string, time.Time) {
	if ar == nil {
		return "", time.Time{}
	}
	tok, expiresAt := s.signQuickApprovalToken(ar.ID, ar.WorkspaceID, 48*time.Hour)
	return fmt.Sprintf("%s/approvals/quick/%s?token=%s", s.publicBaseURL(r), url.PathEscape(ar.ID), url.QueryEscape(tok)), expiresAt
}

func (s *Server) handleGetApprovalQuickLink(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	id := r.PathValue("id")
	ar, err := s.repo.GetApprovalRequest(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, "approval request not found")
		return
	}
	if ar.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusForbidden, "forbidden workspace")
		return
	}
	if ar.Status != "pending_approval" {
		writeError(w, http.StatusConflict, "approval request already finalized: "+ar.Status)
		return
	}
	if !s.isAdminUser(r, claims) {
		if ar.SubmittedBy != "" && ar.SubmittedBy == claims.UserID {
			writeError(w, http.StatusForbidden, "submitter cannot generate a self-approval quick link")
			return
		}
		approverRoles := s.resolveApprovalZoneApproverRoles(r.Context(), ar)
		if len(approverRoles) > 0 {
			userRoleID := s.resolveUserRoleID(r.Context(), claims)
			if !containsStr(approverRoles, userRoleID) {
				writeError(w, http.StatusForbidden, "reviewer role is not designated as approver for this zone")
				return
			}
		}
	}
	reviewURL, expiresAt := s.buildQuickApprovalURL(r, ar)
	writeJSON(w, http.StatusOK, map[string]any{
		"request_id":     ar.ID,
		"review_url":     reviewURL,
		"expires_at_utc": expiresAt.Format(time.RFC3339),
	})
}

func renderQuickApprovalPreviewHTML(ar *db.ApprovalRequest, quickToken string) string {
	if ar == nil || ar.PayloadJSON == "" || ar.PayloadJSON == "{}" {
		return `<p class="muted">Nessun payload di anteprima allegato.</p>`
	}
	if ar.ResourceType == "agent_changeset" {
		var agentPayload struct {
			DraftID            string `json:"draft_id"`
			AgentName          string `json:"agent_name"`
			Title              string `json:"title"`
			IntentReason       string `json:"intent_reason"`
			Rationale          string `json:"rationale"`
			AffectedCount      int    `json:"affected_count"`
			PreviewURL         string `json:"preview_url"`
			PreviewWidth       int    `json:"preview_width"`
			PreviewHeight      int    `json:"preview_height"`
			PreviewOrientation string `json:"preview_orientation"`
		}
		if err := json.Unmarshal([]byte(ar.PayloadJSON), &agentPayload); err == nil {
			reason := agentPayload.IntentReason
			if reason == "" {
				reason = agentPayload.Rationale
			}
			imgHTML := ""
			if agentPayload.PreviewURL != "" && quickToken != "" {
				src := fmt.Sprintf("/approvals/quick/%s/preview.png?token=%s", url.PathEscape(ar.ID), url.QueryEscape(quickToken))
				imgHTML = fmt.Sprintf(`<div style="margin-top:10px"><img src="%s" alt="Visual Dry-Run Preview" style="width:100%%;border-radius:8px;border:1px solid #334155" /></div>`, html.EscapeString(src))
			}
			return fmt.Sprintf(`<div class="preview-box"><div><strong>AI Agent Draft:</strong> %s (%s)</div><div class="muted">Agent: %s • %d display • %dx%d %s</div><div style="margin-top:8px;padding:8px;background:#0f172a;border-radius:8px;font-size:12px"><strong>Intent:</strong> %s</div>%s</div>`,
				html.EscapeString(agentPayload.Title), html.EscapeString(agentPayload.DraftID),
				html.EscapeString(agentPayload.AgentName), agentPayload.AffectedCount,
				agentPayload.PreviewWidth, agentPayload.PreviewHeight, html.EscapeString(agentPayload.PreviewOrientation),
				html.EscapeString(reason), imgHTML)
		}
	}
	var parsed struct {
		Name         string   `json:"name"`
		Width        int      `json:"width"`
		Height       int      `json:"height"`
		TemplateName string   `json:"template_name"`
		GroupName    string   `json:"group_name"`
		DeviceIDs    []string `json:"device_ids"`
		Zones        []struct {
			ID          string  `json:"id"`
			Name        string  `json:"name"`
			X           float64 `json:"x"`
			Y           float64 `json:"y"`
			W           float64 `json:"w"`
			H           float64 `json:"h"`
			ZIndex      int     `json:"z_index"`
			Interactive bool    `json:"interactive"`
		} `json:"zones"`
		Items []struct {
			ID         string `json:"id"`
			Type       string `json:"type"`
			DurationMs int    `json:"duration_ms"`
		} `json:"items"`
	}
	if err := json.Unmarshal([]byte(ar.PayloadJSON), &parsed); err != nil {
		return `<p class="muted">Anteprima JSON non disponibile.</p>`
	}
	if ar.ResourceType == "publish" {
		tplName := parsed.TemplateName
		if tplName == "" {
			tplName = ar.ResourceID
		}
		grpName := parsed.GroupName
		if grpName == "" {
			grpName = ar.ZoneID
		}
		return fmt.Sprintf(`<div class="preview-box"><div><strong>Pubblicazione Template:</strong> %s</div><div class="muted">Gruppo: %s • %d display destinatari</div></div>`,
			html.EscapeString(tplName), html.EscapeString(grpName), len(parsed.DeviceIDs))
	}
	if len(parsed.Zones) > 0 {
		w := parsed.Width
		h := parsed.Height
		if w <= 0 {
			w = 1920
		}
		if h <= 0 {
			h = 1080
		}
		var boxes strings.Builder
		for _, z := range parsed.Zones {
			mode := "Passivo"
			if z.Interactive {
				mode = "Touch"
			}
			label := z.Name
			if label == "" {
				label = z.ID
			}
			boxes.WriteString(fmt.Sprintf(
				`<div class="zone" style="left:%.2f%%;top:%.2f%%;width:%.2f%%;height:%.2f%%;z-index:%d"><span>%s</span><small>%s</small></div>`,
				z.X*100, z.Y*100, z.W*100, z.H*100, z.ZIndex, html.EscapeString(label), mode,
			))
		}
		title := parsed.Name
		if title == "" {
			title = ar.ResourceID
		}
		return fmt.Sprintf(`<div class="preview-box"><div style="margin-bottom:8px"><strong>Layout:</strong> %s (%dx%d)</div><div class="stage" style="aspect-ratio:%d/%d">%s</div></div>`,
			html.EscapeString(title), w, h, w, h, boxes.String())
	}
	if len(parsed.Items) > 0 {
		title := parsed.Name
		if title == "" {
			title = ar.ResourceID
		}
		var list strings.Builder
		limit := min(5, len(parsed.Items))
		for i := 0; i < limit; i++ {
			it := parsed.Items[i]
			list.WriteString(fmt.Sprintf(`<li>%s (%ds)</li>`, html.EscapeString(it.Type), it.DurationMs/1000))
		}
		return fmt.Sprintf(`<div class="preview-box"><div><strong>Playlist:</strong> %s (%d elementi)</div><ul>%s</ul></div>`,
			html.EscapeString(title), len(parsed.Items), list.String())
	}
	return `<p class="muted">Nessuna anteprima visuale disponibile.</p>`
}

func (s *Server) handleQuickApprovalPage(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	token := strings.TrimSpace(r.URL.Query().Get("token"))
	wsID, ok := s.verifyQuickApprovalToken(token, id)
	if !ok {
		http.Error(w, "Invalid or expired approval link", http.StatusUnauthorized)
		return
	}
	ar, err := s.repo.GetApprovalRequest(r.Context(), id)
	if err != nil || ar.WorkspaceID != wsID {
		http.NotFound(w, r)
		return
	}
	approvedCount := 0
	for _, rev := range ar.Reviews {
		if rev.Decision == "approved" {
			approvedCount++
		}
	}
	previewHTML := renderQuickApprovalPreviewHTML(ar, token)
	zoneHTML := ""
	if ar.ZoneID != "" {
		zoneHTML = fmt.Sprintf(`<span class="chip">Zona/Gruppo: %s</span>`, html.EscapeString(ar.ZoneID))
	}
	actionsHTML := fmt.Sprintf(`<div class="status-banner">Richiesta già finalizzata: <strong>%s</strong> (%d/%d voti)</div>`,
		html.EscapeString(ar.Status), approvedCount, ar.RequiredApprovals)
	if ar.Status == "pending_approval" {
		actionsHTML = fmt.Sprintf(`
<form method="POST" action="/approvals/quick/%s" class="form">
  <input type="hidden" name="token" value="%s" />
  <label>Nome Revisore<input type="text" name="reviewer_label" value="Mobile Approver" maxlength="64" /></label>
  <label>Commento (opzionale)<input type="text" name="comment" placeholder="Note revisione..." maxlength="240" /></label>
  <div class="btn-row">
    <button type="submit" name="decision" value="approved" class="btn-approve">Approva Ora</button>
    <button type="submit" name="decision" value="rejected" class="btn-reject">Rifiuta</button>
  </div>
</form>`, url.PathEscape(ar.ID), html.EscapeString(token))
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = fmt.Fprintf(w, `<!doctype html>
<html lang="it">
<head>
<meta charset="utf-8" />
<meta name="viewport" content="width=device-width,initial-scale=1" />
<title>WhySignage · Approvazione Mobile 1-Click</title>
<style>
  body{font-family:system-ui,-apple-system,sans-serif;background:#0f172a;color:#f8fafc;margin:0;padding:16px}
  .card{max-width:540px;margin:0 auto;background:#1e293b;border:1px solid #334155;border-radius:16px;padding:18px;box-shadow:0 10px 30px rgba(0,0,0,.35)}
  h1{font-size:18px;margin:0 0 8px}
  .meta{display:flex;flex-wrap:wrap;gap:6px;margin-bottom:14px}
  .chip{background:#0f172a;border:1px solid #334155;border-radius:999px;padding:3px 10px;font-size:12px;color:#cbd5e1}
  .preview-box{background:#020617;border:1px solid #334155;border-radius:12px;padding:12px;margin-bottom:14px;font-size:13px}
  .stage{position:relative;width:100%%;background:#000;border:1px solid #475569;border-radius:8px;overflow:hidden}
  .zone{position:absolute;border:1px solid #38bdf8;background:rgba(37,99,235,.28);display:flex;flex-direction:column;align-items:center;justify-content:center;font-size:11px;color:#fff;text-align:center;box-sizing:border-box;padding:2px}
  .zone small{font-size:9px;color:#bae6fd}
  .muted{color:#94a3b8;font-size:12px;margin-top:4px}
  .form{display:flex;flex-direction:column;gap:10px}
  label{display:flex;flex-direction:column;gap:4px;font-size:12px;color:#cbd5e1}
  input[type=text]{background:#0f172a;border:1px solid #475569;border-radius:10px;padding:10px;color:#fff;font-size:14px}
  .btn-row{display:grid;grid-template-columns:1fr 1fr;gap:10px;margin-top:6px}
  button{border:none;border-radius:10px;padding:13px 14px;font-weight:700;font-size:14px;cursor:pointer}
  .btn-approve{background:#10b981;color:#fff}
  .btn-reject{background:#e11d48;color:#fff}
  .status-banner{background:#0f172a;border:1px solid #475569;border-radius:10px;padding:12px;font-size:14px}
</style>
</head>
<body>
  <main class="card">
    <h1>Approvazione Rapida WhySignage</h1>
    <div class="meta">
      <span class="chip">%s • %s</span>
      <span class="chip">Stato: %s (%d/%d)</span>
      %s
    </div>
    %s
    %s
  </main>
</body>
</html>`,
		html.EscapeString(ar.ResourceType),
		html.EscapeString(ar.ResourceID),
		html.EscapeString(ar.Status),
		approvedCount,
		ar.RequiredApprovals,
		zoneHTML,
		previewHTML,
		actionsHTML,
	)
}

func (s *Server) handleQuickApprovalSubmit(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var token, decision, comment, reviewerLabel string
	wantsJSON := strings.Contains(strings.ToLower(r.Header.Get("Accept")), "application/json") ||
		strings.Contains(strings.ToLower(r.Header.Get("Content-Type")), "application/json")
	if strings.Contains(strings.ToLower(r.Header.Get("Content-Type")), "application/json") {
		var req struct {
			Token         string `json:"token"`
			Decision      string `json:"decision"`
			Comment       string `json:"comment"`
			ReviewerLabel string `json:"reviewer_label"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid json")
			return
		}
		token, decision, comment, reviewerLabel = req.Token, req.Decision, req.Comment, req.ReviewerLabel
	} else {
		_ = r.ParseForm()
		token = r.FormValue("token")
		if token == "" {
			token = r.URL.Query().Get("token")
		}
		decision = r.FormValue("decision")
		comment = r.FormValue("comment")
		reviewerLabel = r.FormValue("reviewer_label")
	}

	token = strings.TrimSpace(token)
	decision = strings.ToLower(strings.TrimSpace(decision))
	reviewerLabel = strings.TrimSpace(reviewerLabel)
	if reviewerLabel == "" {
		reviewerLabel = "Mobile Approver"
	}
	if decision != "approved" && decision != "rejected" {
		if wantsJSON {
			writeError(w, http.StatusBadRequest, "decision must be 'approved' or 'rejected'")
		} else {
			http.Error(w, "Invalid decision", http.StatusBadRequest)
		}
		return
	}

	wsID, ok := s.verifyQuickApprovalToken(token, id)
	if !ok {
		if wantsJSON {
			writeError(w, http.StatusUnauthorized, "invalid or expired quick approval token")
		} else {
			http.Error(w, "Invalid or expired approval token", http.StatusUnauthorized)
		}
		return
	}

	ar, err := s.repo.GetApprovalRequest(r.Context(), id)
	if err != nil || ar.WorkspaceID != wsID {
		if wantsJSON {
			writeError(w, http.StatusNotFound, "approval request not found")
		} else {
			http.NotFound(w, r)
		}
		return
	}
	if ar.Status != "pending_approval" {
		if wantsJSON {
			writeError(w, http.StatusConflict, "approval request already finalized: "+ar.Status)
		} else {
			http.Error(w, "Approval request already finalized: "+ar.Status, http.StatusConflict)
		}
		return
	}
	if ar.RequiredApprovals > 1 && (strings.EqualFold(ar.Policy, "unanimous") || strings.EqualFold(ar.Policy, "quorum")) {
		if wantsJSON {
			writeError(w, http.StatusForbidden, "multi-reviewer unanimous/quorum approvals require authenticated console sign-in")
		} else {
			http.Error(w, "Multi-reviewer approvals require authenticated login", http.StatusForbidden)
		}
		return
	}

	// Tie quick-link voter identity strictly to token (not mutable reviewer_label) so one link casts at most 1 vote.
	sum := sha256.Sum256([]byte(token))
	reviewerID := fmt.Sprintf("quick:%x", sum[:8])
	rev := &db.ApprovalReview{
		RequestID:  ar.ID,
		ReviewerID: reviewerID,
		Decision:   decision,
		Comment:    comment,
	}
	if err := s.repo.AddApprovalReview(r.Context(), rev); err != nil {
		if wantsJSON {
			writeError(w, http.StatusConflict, "reviewer has already voted on this request")
		} else {
			http.Error(w, "This reviewer already voted on this request", http.StatusConflict)
		}
		return
	}

	updated, _ := s.repo.GetApprovalRequest(r.Context(), ar.ID)
	approvedCount := 0
	for _, item := range updated.Reviews {
		if item.Decision == "approved" {
			approvedCount++
		}
	}
	if decision == "rejected" {
		_ = s.repo.UpdateApprovalStatus(r.Context(), ar.ID, "rejected")
		if ar.ResourceType == "agent_changeset" {
			s.rejectApprovedAgentChangeSet(r.Context(), ar)
		}
	} else if approvedCount >= ar.RequiredApprovals {
		_ = s.repo.UpdateApprovalStatus(r.Context(), ar.ID, "approved")
		s.applyApprovedPayload(r.Context(), updated)
	}

	finalReq, _ := s.repo.GetApprovalRequest(r.Context(), ar.ID)
	_ = s.repo.AddAuditLog(r.Context(), &db.AuditLog{
		WorkspaceID: wsID,
		ActorID:     reviewerID,
		Action:      "APPROVAL_REVIEWED_" + strings.ToUpper(decision),
		TargetType:  "approval_request",
		TargetID:    ar.ID,
		DetailsJSON: `{"via":"quick_link"}`,
	})
	s.hub.BroadcastWorkspace(wsID, "approval_updated", finalReq)
	s.dispatchNotifications(wsID, "approval", map[string]any{
		"request_id": finalReq.ID, "status": finalReq.Status, "decision": decision, "reviewer": reviewerLabel,
	})

	if wantsJSON {
		writeJSON(w, http.StatusOK, finalReq)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = fmt.Fprintf(w, `<!doctype html><html lang="it"><head><meta charset="utf-8"/><meta name="viewport" content="width=device-width,initial-scale=1"/><title>Decisione Registrata</title><style>body{font-family:system-ui,sans-serif;background:#0f172a;color:#f8fafc;padding:24px}.box{max-width:460px;margin:0 auto;background:#1e293b;border:1px solid #334155;border-radius:16px;padding:20px}</style></head><body><main class="box"><h2>Decisione registrata: %s</h2><p>Stato richiesta: <strong>%s</strong> (%d/%d)</p></main></body></html>`,
		html.EscapeString(decision), html.EscapeString(finalReq.Status), approvedCount, finalReq.RequiredApprovals)
}

func (s *Server) handleListWebhooks(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	items, err := s.repo.ListWebhooks(r.Context(), claims.WorkspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if items == nil {
		items = []db.NotificationWebhook{}
	}
	writeJSON(w, http.StatusOK, items)
}

func (s *Server) handleCreateWebhook(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	var req struct {
		Name    string   `json:"name"`
		URL     string   `json:"url"`
		Events  []string `json:"events"`
		Secret  string   `json:"secret"`
		Enabled *bool    `json:"enabled"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.URL == "" {
		writeError(w, http.StatusBadRequest, "webhook name and url required")
		return
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	if len(req.Events) == 0 {
		req.Events = []string{"approval", "tamper"}
	}
	hook := &db.NotificationWebhook{
		WorkspaceID: claims.WorkspaceID,
		Name:        req.Name,
		URL:         req.URL,
		Events:      req.Events,
		Secret:      strings.TrimSpace(req.Secret),
		Enabled:     enabled,
	}
	if err := s.repo.CreateWebhook(r.Context(), hook); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, hook)
}

func (s *Server) handleDeleteWebhook(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	id := r.PathValue("id")
	hook, err := s.repo.GetWebhook(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, "webhook not found")
		return
	}
	if hook.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusForbidden, "forbidden workspace")
		return
	}
	if err := s.repo.DeleteWebhook(r.Context(), id); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = s.repo.AddAuditLog(r.Context(), &db.AuditLog{
		WorkspaceID: claims.WorkspaceID,
		ActorID:     claims.UserID,
		Action:      "WEBHOOK_DELETED",
		TargetType:  "webhook",
		TargetID:    id,
		DetailsJSON: fmt.Sprintf(`{"name":%q}`, hook.Name),
	})
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleTestWebhook(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	hook, err := s.repo.GetWebhook(r.Context(), r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusNotFound, "webhook not found")
		return
	}
	if hook.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusForbidden, "forbidden workspace")
		return
	}
	channel, statusCode, err := s.notifier.SendOne(
		r.Context(),
		notify.WebhookTarget{Name: hook.Name, URL: hook.URL},
		"test",
		map[string]any{
			"webhook_id":   hook.ID,
			"webhook_name": hook.Name,
			"message":      "WhySignage test notification",
		},
	)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{
			"status":      "error",
			"channel":     channel,
			"http_status": statusCode,
			"error":       err.Error(),
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"status":      "sent",
		"channel":     channel,
		"http_status": statusCode,
	})
}

func (s *Server) handleListOverrides(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	items, err := s.repo.ListZoneOverrides(r.Context(), claims.WorkspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if items == nil {
		items = []db.ZoneOverride{}
	}
	writeJSON(w, http.StatusOK, items)
}

func (s *Server) notifyOverrideDevices(ctx context.Context, workspaceID string, targetDeviceIDs []string, overrideID string) {
	devs, err := s.repo.ListDevices(ctx, workspaceID)
	if err != nil {
		return
	}
	targetSet := make(map[string]struct{}, len(targetDeviceIDs))
	for _, id := range targetDeviceIDs {
		targetSet[id] = struct{}{}
	}
	for _, d := range devs {
		if d.PairingStatus != "approved" {
			continue
		}
		if len(targetSet) == 0 {
			s.hub.SendToDevice(d.ID, "manifest_update", map[string]string{"override_id": overrideID})
		} else if _, ok := targetSet[d.ID]; ok {
			s.hub.SendToDevice(d.ID, "manifest_update", map[string]string{"override_id": overrideID})
		}
	}
}

func (s *Server) handleCreateOverride(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	var ov db.ZoneOverride
	if err := json.NewDecoder(r.Body).Decode(&ov); err != nil || ov.ZoneID == "" {
		writeError(w, http.StatusBadRequest, "zone_id required")
		return
	}
	ov.ID = ""
	ov.WorkspaceID = claims.WorkspaceID
	ov.TimeMode = protocol.NormalizeTimeMode(ov.TimeMode)
	ov.TargetTagExpr = strings.TrimSpace(ov.TargetTagExpr)
	if err := tagexpr.Validate(ov.TargetTagExpr); err != nil {
		writeError(w, http.StatusBadRequest, "invalid target_tag_expr: "+err.Error())
		return
	}
	if ov.Priority <= 0 {
		ov.Priority = protocol.PriorityTimedSlot
	}
	if !s.workspaceTemplateAllowed(r.Context(), claims.WorkspaceID, ov.TemplateID) || !s.workspaceItemAllowed(r.Context(), claims.WorkspaceID, protocol.PlaylistItemSpec{MediaID: ov.MediaID}) {
		writeError(w, http.StatusBadRequest, "invalid workspace content reference")
		return
	}
	if err := s.repo.SaveZoneOverride(r.Context(), &ov); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if ov.Priority == protocol.PriorityEmergency {
		_ = s.repo.AddAuditLog(r.Context(), &db.AuditLog{
			WorkspaceID: claims.WorkspaceID,
			ActorID:     claims.UserID,
			Action:      "EMERGENCY_OVERRIDE_ACTIVATED",
			TargetType:  "override",
			TargetID:    ov.ID,
			Severity:    "critical",
			DetailsJSON: fmt.Sprintf(`{"name":%q,"zone_id":%q}`, ov.Name, ov.ZoneID),
		})
	}
	s.notifyOverrideDevicesFiltered(r.Context(), claims.WorkspaceID, ov.TargetDeviceIDs, ov.TargetTagExpr, ov.ID)
	s.hub.BroadcastWorkspace(claims.WorkspaceID, "override_updated", ov)
	writeJSON(w, http.StatusCreated, ov)
}

func (s *Server) handleUpdateOverride(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	id := r.PathValue("id")
	prev, err := s.repo.GetZoneOverride(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, "override not found")
		return
	}
	if prev.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusForbidden, "forbidden workspace")
		return
	}
	var ov db.ZoneOverride
	if err := json.NewDecoder(r.Body).Decode(&ov); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	ov.ID = id
	ov.WorkspaceID = claims.WorkspaceID
	ov.TimeMode = protocol.NormalizeTimeMode(ov.TimeMode)
	ov.TargetTagExpr = strings.TrimSpace(ov.TargetTagExpr)
	if err := tagexpr.Validate(ov.TargetTagExpr); err != nil {
		writeError(w, http.StatusBadRequest, "invalid target_tag_expr: "+err.Error())
		return
	}
	if !s.workspaceTemplateAllowed(r.Context(), claims.WorkspaceID, ov.TemplateID) || !s.workspaceItemAllowed(r.Context(), claims.WorkspaceID, protocol.PlaylistItemSpec{MediaID: ov.MediaID}) {
		writeError(w, http.StatusBadRequest, "invalid workspace content reference")
		return
	}
	if err := s.repo.SaveZoneOverride(r.Context(), &ov); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.notifyOverrideDevicesFiltered(r.Context(), claims.WorkspaceID, ov.TargetDeviceIDs, ov.TargetTagExpr, ov.ID)
	s.hub.BroadcastWorkspace(claims.WorkspaceID, "override_updated", ov)
	writeJSON(w, http.StatusOK, ov)
}

func (s *Server) handleDeleteOverride(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	id := r.PathValue("id")
	prev, err := s.repo.GetZoneOverride(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, "override not found")
		return
	}
	if prev.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusForbidden, "forbidden workspace")
		return
	}
	if err := s.repo.DeleteZoneOverride(r.Context(), id); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = s.repo.AddAuditLog(r.Context(), &db.AuditLog{
		WorkspaceID: claims.WorkspaceID,
		ActorID:     claims.UserID,
		Action:      "OVERRIDE_DELETED",
		TargetType:  "override",
		TargetID:    id,
		DetailsJSON: fmt.Sprintf(`{"name":%q,"zone_id":%q}`, prev.Name, prev.ZoneID),
	})
	s.notifyOverrideDevices(r.Context(), claims.WorkspaceID, nil, id)
	s.hub.BroadcastWorkspace(claims.WorkspaceID, "override_updated", map[string]string{"deleted_id": id})
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleFleetMap(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	devs, err := s.repo.ListDevices(r.Context(), claims.WorkspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	allowedGroups := s.resolveUserAllowedGroups(r.Context(), r, claims)
	var mapTileURL string
	if wsModel, wsErr := s.repo.GetWorkspaceByID(r.Context(), claims.WorkspaceID); wsErr == nil && wsModel != nil {
		mapTileURL = wsModel.MapTileURL
	}

	features := make([]map[string]any, 0, len(devs))
	for _, d := range devs {
		if d.PairingStatus != "approved" {
			continue
		}
		if !canAccessDeviceGroup(allowedGroups, d.GroupID) {
			continue
		}
		var tel protocol.TelemetryPayload
		_ = json.Unmarshal([]byte(d.TelemetryJSON), &tel)

		color := "green"
		var warnings []string
		if d.Status == "tamper_alert" {
			color = "red"
			warnings = append(warnings, "TAMPER_DETECTED")
		} else if d.Status != "online" {
			color = "red"
			warnings = append(warnings, "offline")
		} else {
			if tel.NTPOffsetMs > 50 || tel.NTPOffsetMs < -50 {
				color = "yellow"
				warnings = append(warnings, "ntp_drift")
			}
			if tel.DiskFreeMB > 0 && tel.DiskFreeMB < 512 {
				color = "yellow"
				warnings = append(warnings, "low_disk")
			}
			if tel.SoCTempC >= 75.0 {
				color = "yellow"
				warnings = append(warnings, "high_temp")
			}
			if tel.DecodeErrors > 0 {
				color = "yellow"
				warnings = append(warnings, "decode_errors")
			}
			if tel.TotalAssets > 0 && tel.CachedAssets < tel.TotalAssets {
				color = "yellow"
				warnings = append(warnings, "cache_pending")
			}
		}

		lat := 45.4642
		lng := 9.1900
		if d.Lat != nil && d.Lng != nil {
			lat = *d.Lat
			lng = *d.Lng
		}

		features = append(features, map[string]any{
			"type": "Feature",
			"geometry": map[string]any{
				"type":        "Point",
				"coordinates": []float64{lng, lat},
			},
			"properties": map[string]any{
				"device_id":          d.ID,
				"name":               d.Name,
				"os_type":            d.OSType,
				"status":             d.Status,
				"health_color":       color,
				"warnings":           warnings,
				"location_label":     d.LocationLabel,
				"has_gps":            d.Lat != nil && d.Lng != nil,
				"ota_channel":        d.OTAChannel,
				"template_id":        d.TemplateID,
				"last_heartbeat":     d.LastHeartbeat,
				"last_screenshot_at": d.LastScreenshotAt,
				"telemetry":          tel,
			},
		})
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"type":         "FeatureCollection",
		"features":     features,
		"map_tile_url": mapTileURL,
	})
}

func (s *Server) handleUpdateDeviceLocation(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	id := r.PathValue("id")
	existingDev, err := s.repo.GetDevice(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, "device not found")
		return
	}
	if existingDev.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusForbidden, "forbidden workspace")
		return
	}
	if !canAccessDeviceGroup(s.resolveUserAllowedGroups(r.Context(), r, claims), existingDev.GroupID) {
		writeError(w, http.StatusForbidden, "device outside role allowed_group_ids scope")
		return
	}
	var req struct {
		Lat           *float64 `json:"lat"`
		Lng           *float64 `json:"lng"`
		LocationLabel string   `json:"location_label"`
		OTAChannel    string   `json:"ota_channel"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if ch := strings.TrimSpace(req.OTAChannel); ch != "" && !strings.EqualFold(ch, existingDev.OTAChannel) {
		if !s.userHasPermission(r.Context(), claims, rbac.PermOTAManage) {
			writeError(w, http.StatusForbidden, "missing required permission: "+rbac.PermOTAManage)
			return
		}
	}
	if err := s.repo.UpdateDeviceLocation(r.Context(), id, req.Lat, req.Lng, req.LocationLabel, req.OTAChannel); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	dev, err := s.repo.GetDevice(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, "device not found")
		return
	}
	writeJSON(w, http.StatusOK, dev)
}

func (s *Server) handleRequestDeviceScreenshot(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	id := r.PathValue("id")
	existingDev, err := s.repo.GetDevice(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, "device not found")
		return
	}
	if existingDev.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusForbidden, "forbidden workspace")
		return
	}
	if !canAccessDeviceGroup(s.resolveUserAllowedGroups(r.Context(), r, claims), existingDev.GroupID) {
		writeError(w, http.StatusForbidden, "device outside role allowed_group_ids scope")
		return
	}
	sent := s.hub.SendToDevice(id, "command", map[string]string{"action": "screenshot_request"})
	writeJSON(w, http.StatusAccepted, map[string]any{"device_id": id, "dispatched_ws": sent})
}

func (s *Server) handleGetDeviceScreenshot(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	id := r.PathValue("id")
	existingDev, err := s.repo.GetDevice(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, "device not found")
		return
	}
	if existingDev.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusForbidden, "forbidden workspace")
		return
	}
	if !canAccessDeviceGroup(s.resolveUserAllowedGroups(r.Context(), r, claims), existingDev.GroupID) {
		writeError(w, http.StatusForbidden, "device outside role allowed_group_ids scope")
		return
	}
	b64, ts, err := s.repo.GetDeviceScreenshot(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, "device not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{
		"device_id":   id,
		"image_b64":   b64,
		"captured_at": ts,
	})
}

func normalizeOTAOS(osType string) string {
	norm := strings.ToLower(strings.TrimSpace(osType))
	if norm == "darwin" {
		return "macos"
	}
	return norm
}

const MaxPreciseLocationAccuracyMeters = 150.0

func (s *Server) markLocationRequest(deviceID string) {
	s.pendingLocMu.Lock()
	defer s.pendingLocMu.Unlock()
	if s.pendingLocReq == nil {
		s.pendingLocReq = make(map[string]time.Time)
	}
	s.pendingLocReq[deviceID] = time.Now().UTC()
}

func (s *Server) consumeLocationRequest(deviceID string) bool {
	s.pendingLocMu.Lock()
	defer s.pendingLocMu.Unlock()
	if s.pendingLocReq == nil {
		return false
	}
	ts, ok := s.pendingLocReq[deviceID]
	if ok {
		delete(s.pendingLocReq, deviceID)
	}
	return ok && time.Since(ts) <= 2*time.Minute
}

func isPreciseLocation(lat, lng *float64, accuracyMeters float64) bool {
	if lat == nil || lng == nil {
		return false
	}
	la, lo := *lat, *lng
	if math.IsNaN(la) || math.IsInf(la, 0) || math.IsNaN(lo) || math.IsInf(lo, 0) || math.IsNaN(accuracyMeters) || math.IsInf(accuracyMeters, 0) {
		return false
	}
	if la < -90 || la > 90 || lo < -180 || lo > 180 {
		return false
	}
	if la == 0 && lo == 0 {
		return false
	}
	return accuracyMeters > 0 && accuracyMeters <= MaxPreciseLocationAccuracyMeters
}

func (s *Server) handleDeviceCommand(w http.ResponseWriter, r *http.Request) {
	claims, _ := r.Context().Value(ctxUserClaims).(*UserClaims)
	id := r.PathValue("id")
	existingDev, err := s.repo.GetDevice(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, "device not found")
		return
	}
	if claims != nil && existingDev.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusForbidden, "forbidden workspace")
		return
	}
	if claims != nil && !canAccessDeviceGroup(s.resolveUserAllowedGroups(r.Context(), r, claims), existingDev.GroupID) {
		writeError(w, http.StatusForbidden, "device outside role allowed_group_ids scope")
		return
	}
	var req struct {
		Action        string `json:"action"`
		VolumePercent *int   `json:"volume_percent"`
		Muted         *bool  `json:"muted"`
		JingleID      string `json:"jingle_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Action == "" {
		writeError(w, http.StatusBadRequest, "action required")
		return
	}
	if req.Action == "check_ota" && claims != nil && !s.userHasPermission(r.Context(), claims, rbac.PermOTAManage) {
		writeError(w, http.StatusForbidden, "missing required permission: "+rbac.PermOTAManage)
		return
	}
	if req.Action == "locate_device" {
		s.markLocationRequest(id)
	}
	if (req.Action == "display_on" || req.Action == "display_off") && existingDev.DeviceCapabilities != nil && !existingDev.DeviceCapabilities.Capabilities.HDMICEC {
		writeJSON(w, http.StatusOK, map[string]any{
			"device_id":     id,
			"action":        req.Action,
			"dispatched_ws": false,
			"status":        "NOT_SUPPORTED",
			"reason":        "HDMI_CEC_UNAVAILABLE",
			"message":       "Dispositivo privo di controllo hardware HDMI-CEC; usare standby software o telecomando TV",
		})
		return
	}
	cmdPayload := map[string]any{"action": req.Action}
	switch req.Action {
	case "audio_set_volume":
		if req.VolumePercent != nil {
			vol := *req.VolumePercent
			if vol < 0 {
				vol = 0
			} else if vol > 100 {
				vol = 100
			}
			cmdPayload["volume_percent"] = vol
			if cfg, cfgErr := s.repo.GetDeviceConfig(r.Context(), id); cfgErr == nil && cfg != nil {
				cfg.MasterVolume = vol
				_ = s.repo.UpsertDeviceConfig(r.Context(), cfg)
			}
		}
	case "audio_mute":
		muted := true
		if req.Muted != nil {
			muted = *req.Muted
		}
		cmdPayload["muted"] = muted
	case "audio_unmute":
		muted := false
		if req.Muted != nil {
			muted = *req.Muted
		}
		cmdPayload["muted"] = muted
	case "audio_trigger_jingle":
		if jid := strings.TrimSpace(req.JingleID); jid != "" {
			cmdPayload["jingle_id"] = jid
		}
	}
	sent := s.hub.SendToDevice(id, "command", cmdPayload)
	resp := map[string]any{
		"device_id":     id,
		"action":        req.Action,
		"dispatched_ws": sent,
	}
	if v, ok := cmdPayload["volume_percent"]; ok {
		resp["volume_percent"] = v
	}
	if m, ok := cmdPayload["muted"]; ok {
		resp["muted"] = m
	}
	if j, ok := cmdPayload["jingle_id"]; ok {
		resp["jingle_id"] = j
	}

	switch req.Action {
	case "check_ota":
		if dev, err := s.repo.GetDevice(r.Context(), id); err == nil {
			channel := dev.OTAChannel
			if channel == "" {
				channel = "stable"
			}
			osType := dev.OSType
			resp["current_version"] = dev.AppVersion
			releases, _ := s.repo.ListOTAReleases(r.Context(), dev.WorkspaceID)
			var matched *db.OTARelease
			for i := range releases {
				rel := &releases[i]
				if strings.EqualFold(rel.Channel, channel) && normalizeOTAOS(rel.OSType) == normalizeOTAOS(osType) {
					if rel.MinCoreVersion != "" && compareSemverStrings(version.Normalized(), rel.MinCoreVersion) < 0 {
						continue
					}
					matched = rel
					break
				}
			}
			resp["ota_available"] = matched != nil
			if matched == nil {
				resp["message"] = fmt.Sprintf("Nessun aggiornamento OTA caricato per %s (canale %s). Carica un pacchetto in Analytics & OTA.", osType, channel)
			} else {
				resp["latest_version"] = matched.Version
				msg := fmt.Sprintf("Release OTA v%s trovata per %s (%s): controllo inviato al dispositivo.", matched.Version, osType, channel)
				if !sent {
					msg += " (dispositivo offline: verrà applicata alla riconnessione)"
				}
				resp["message"] = msg
			}
		}
	case "locate_device":
		if !sent {
			resp["message"] = "Dispositivo offline: impossibile rilevare la posizione in questo momento."
		} else {
			resp["message"] = "Richiesta geolocalizzazione inviata al display (aggiornamento solo se il rilevamento OS è preciso ≤ 150m)."
		}
	case "display_on":
		if !sent {
			resp["message"] = "Dispositivo offline: comando non recapitato."
		} else {
			resp["message"] = "Schermo ON inviato (ripristino display e riproduzione)."
		}
	case "display_off":
		if !sent {
			resp["message"] = "Dispositivo offline: comando non recapitato."
		} else {
			resp["message"] = "Schermo OFF inviato (HDMI-CEC/DDC se supportato + standby nero software sul player)."
		}
	case "reboot":
		if claims, ok := r.Context().Value(ctxUserClaims).(*UserClaims); ok && claims != nil {
			_ = s.repo.AddAuditLog(r.Context(), &db.AuditLog{
				WorkspaceID: claims.WorkspaceID,
				ActorID:     claims.UserID,
				Action:      "DEVICE_REBOOT_REQUESTED",
				TargetType:  "device",
				TargetID:    id,
				Severity:    "warning",
				DetailsJSON: fmt.Sprintf(`{"dispatched_ws":%v}`, sent),
			})
		}
		if !sent {
			resp["message"] = "Dispositivo offline: comando di riavvio non recapitato."
		} else {
			resp["message"] = "Comando di riavvio remoto inviato al player/supervisor."
		}
	}

	writeJSON(w, http.StatusAccepted, resp)
}

func (s *Server) handleDeviceReportLocation(w http.ResponseWriter, r *http.Request) {
	dev := r.Context().Value(ctxDevice).(*db.Device)
	rawBody, _ := r.Context().Value(ctxRawBody).([]byte)
	var req struct {
		Lat            *float64 `json:"lat"`
		Lng            *float64 `json:"lng"`
		AccuracyMeters float64  `json:"accuracy_meters"`
		Source         string   `json:"source"`
		Status         string   `json:"status"`
		LocationLabel  string   `json:"location_label"`
		Force          bool     `json:"force"`
	}
	if err := json.Unmarshal(rawBody, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid location json")
		return
	}

	hasExisting := dev.Lat != nil && dev.Lng != nil
	wasRequested := s.consumeLocationRequest(dev.ID)
	displayName := strings.TrimSpace(dev.Name)
	if displayName == "" {
		displayName = strings.TrimSpace(dev.Hostname)
	}
	if displayName == "" {
		displayName = dev.ID
	}

	// Policy: automatic fix only on first-time setup (when no coords exist yet);
	// subsequent updates happen only when explicitly requested from the server UI.
	if req.Force {
		if !wasRequested && hasExisting {
			writeJSON(w, http.StatusOK, map[string]any{
				"updated": false,
				"reason":  "server_request_required",
			})
			return
		}
	} else if hasExisting {
		writeJSON(w, http.StatusOK, map[string]any{
			"updated": false,
			"reason":  "already_located",
		})
		return
	}

	status := strings.ToLower(strings.TrimSpace(req.Status))
	if status != "" && status != "ok" {
		if req.Force && wasRequested {
			var msg string
			switch status {
			case "denied":
				msg = fmt.Sprintf("Permesso geolocalizzazione negato dal sistema operativo su %s", displayName)
			case "disabled":
				msg = fmt.Sprintf("Servizi di localizzazione disattivati su %s", displayName)
			case "timeout":
				msg = fmt.Sprintf("Timeout rilevamento posizione OS su %s", displayName)
			default:
				msg = fmt.Sprintf("Geolocalizzazione automatica non disponibile su %s", displayName)
			}
			s.hub.BroadcastWorkspace(dev.WorkspaceID, "device_location_result", map[string]any{
				"device_id": dev.ID,
				"status":    status,
				"message":   msg,
			})
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"updated": false,
			"reason":  status,
		})
		return
	}

	if !isPreciseLocation(req.Lat, req.Lng, req.AccuracyMeters) {
		if req.Force && wasRequested {
			msg := fmt.Sprintf("Precisione GPS/OS non disponibile su %s: coordinate non aggiornate", displayName)
			if req.AccuracyMeters > 0 {
				msg = fmt.Sprintf("Posizione su %s non abbastanza precisa (±%.0fm, soglia %.0fm): coordinate non aggiornate", displayName, req.AccuracyMeters, MaxPreciseLocationAccuracyMeters)
			}
			s.hub.BroadcastWorkspace(dev.WorkspaceID, "device_location_result", map[string]any{
				"device_id":       dev.ID,
				"status":          "imprecise",
				"accuracy_meters": req.AccuracyMeters,
				"message":         msg,
			})
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"updated":             false,
			"reason":              "imprecise",
			"max_accuracy_meters": MaxPreciseLocationAccuracyMeters,
		})
		return
	}

	label := strings.TrimSpace(dev.LocationLabel)
	if label == "" {
		label = strings.TrimSpace(req.LocationLabel)
	}
	if label == "" {
		label = fmt.Sprintf("Auto OS (±%.0fm)", req.AccuracyMeters)
	}
	if err := s.repo.UpdateDeviceLocation(r.Context(), dev.ID, req.Lat, req.Lng, label, ""); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	mode := "initial_precise_fix"
	if req.Force && wasRequested {
		mode = "on_demand_precise_fix"
	}
	detailsBytes, _ := json.Marshal(map[string]any{
		"lat":             *req.Lat,
		"lng":             *req.Lng,
		"accuracy_meters": req.AccuracyMeters,
		"source":          req.Source,
		"mode":            mode,
	})
	_ = s.repo.AddAuditLog(r.Context(), &db.AuditLog{
		WorkspaceID: dev.WorkspaceID,
		ActorID:     "device:" + dev.ID,
		Action:      "DEVICE_LOCATION_AUTO_UPDATED",
		TargetType:  "device",
		TargetID:    dev.ID,
		Severity:    "info",
		DetailsJSON: string(detailsBytes),
	})
	s.hub.BroadcastWorkspace(dev.WorkspaceID, "device_location_updated", map[string]any{
		"device_id":       dev.ID,
		"lat":             *req.Lat,
		"lng":             *req.Lng,
		"accuracy_meters": req.AccuracyMeters,
		"location_label":  label,
		"mode":            mode,
		"message":         fmt.Sprintf("Posizione di %s aggiornata automaticamente (±%.0fm)", displayName, req.AccuracyMeters),
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"updated":         true,
		"reason":          mode,
		"lat":             *req.Lat,
		"lng":             *req.Lng,
		"accuracy_meters": req.AccuracyMeters,
		"location_label":  label,
	})
}

func (s *Server) handleDeviceScreenshotUpload(w http.ResponseWriter, r *http.Request) {
	dev := r.Context().Value(ctxDevice).(*db.Device)
	rawBody, _ := r.Context().Value(ctxRawBody).([]byte)
	var req struct {
		ImageB64 string `json:"image_b64"`
	}
	if err := json.Unmarshal(rawBody, &req); err != nil || req.ImageB64 == "" {
		writeError(w, http.StatusBadRequest, "image_b64 required")
		return
	}
	if err := s.repo.SaveDeviceScreenshot(r.Context(), dev.ID, req.ImageB64); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.hub.BroadcastDashboardPermission(dev.WorkspaceID, rbac.PermDevicesPreview, "screenshot_updated", map[string]string{
		"device_id":   dev.ID,
		"image_b64":   req.ImageB64,
		"captured_at": time.Now().UTC().Format(time.RFC3339),
	})
	writeJSON(w, http.StatusAccepted, map[string]string{"status": "saved"})
}

func (s *Server) handleDeviceProofOfPlay(w http.ResponseWriter, r *http.Request) {
	dev := r.Context().Value(ctxDevice).(*db.Device)
	rawBody, _ := r.Context().Value(ctxRawBody).([]byte)
	var records []protocol.ProofOfPlayRecord
	if err := json.Unmarshal(rawBody, &records); err != nil {
		writeError(w, http.StatusBadRequest, "expected array of proof-of-play records")
		return
	}
	mediaTrackers := make(map[string][]string)
	for i := range records {
		records[i].DeviceID = dev.ID
		mid := strings.TrimSpace(records[i].MediaID)
		if mid != "" {
			if _, seen := mediaTrackers[mid]; !seen {
				if asset, err := s.repo.GetMediaAsset(r.Context(), mid); err == nil && asset.WorkspaceID == dev.WorkspaceID && len(asset.ImpressionURLs) > 0 {
					mediaTrackers[mid] = asset.ImpressionURLs
				} else {
					mediaTrackers[mid] = nil
				}
			}
		}
	}
	if err := s.repo.InsertProofOfPlayBatch(r.Context(), dev.WorkspaceID, records); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	allowPriv := netguard.AllowPrivateURLs()
	beaconClient := netguard.NewHTTPClient(4*time.Second, allowPriv)
	beaconSem := make(chan struct{}, 16)
	for _, rec := range records {
		if urls := mediaTrackers[strings.TrimSpace(rec.MediaID)]; len(urls) > 0 {
			for _, u := range urls {
				target := strings.TrimSpace(u)
				if err := netguard.ValidateURL(target, allowPriv); err != nil {
					continue
				}
				select {
				case beaconSem <- struct{}{}:
					go func(beaconURL string) {
						defer func() { <-beaconSem }()
						ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
						defer cancel()
						if req, err := http.NewRequestWithContext(ctx, http.MethodGet, beaconURL, nil); err == nil {
							if resp, err := beaconClient.Do(req); err == nil {
								_ = resp.Body.Close()
							}
						}
					}(target)
				default:
				}
			}
		}
	}
	s.dispatchWASMPluginEvent(r.Context(), dev.WorkspaceID, "proof_of_play", map[string]any{
		"device_id": dev.ID,
		"count":     len(records),
	})
	writeJSON(w, http.StatusAccepted, map[string]int{"recorded": len(records)})
}

func (s *Server) handleListProofOfPlay(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	deviceID := strings.TrimSpace(r.URL.Query().Get("device_id"))
	mediaID := strings.TrimSpace(r.URL.Query().Get("media_id"))
	zonePrefix := strings.TrimSpace(r.URL.Query().Get("zone_prefix"))
	fromDate := strings.TrimSpace(r.URL.Query().Get("from"))
	toDate := strings.TrimSpace(r.URL.Query().Get("to"))
	if len(fromDate) == 10 {
		fromDate += "T00:00:00Z"
	}
	if len(toDate) == 10 {
		toDate += "T23:59:59Z"
	}
	format := strings.TrimSpace(r.URL.Query().Get("format"))
	items, err := s.repo.ListProofOfPlayWithZoneFilter(r.Context(), claims.WorkspaceID, deviceID, mediaID, zonePrefix, fromDate, toDate, 50000)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if items == nil {
		items = []protocol.ProofOfPlayRecord{}
	}
	if strings.EqualFold(format, "pdf") {
		wsLabel := claims.WorkspaceID
		if wsModel, wErr := s.repo.GetWorkspaceByID(r.Context(), claims.WorkspaceID); wErr == nil && wsModel.Name != "" {
			wsLabel = wsModel.Name
		}
		w.Header().Set("Content-Type", "application/pdf")
		w.Header().Set("Content-Disposition", `attachment; filename="whysignage-proof-of-play.pdf"`)
		_, _ = w.Write(RenderProofOfPlayPDF(wsLabel, items))
		return
	}
	if strings.EqualFold(format, "csv") {
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="whysignage-proof-of-play.csv"`)
		cw := csv.NewWriter(w)
		_ = cw.Write([]string{"id", "device_id", "zone_id", "media_id", "filename", "started_at_utc", "ended_at_utc", "played_ms", "jingle_id", "strategy_used"})
		for _, rec := range items {
			_ = cw.Write([]string{
				rec.ID, rec.DeviceID, rec.ZoneID, rec.MediaID, rec.Filename,
				rec.StartedAtUTC, rec.EndedAtUTC, fmt.Sprintf("%d", rec.PlayedMs),
				rec.JingleID, rec.StrategyUsed,
			})
		}
		cw.Flush()
		return
	}
	if strings.EqualFold(format, "json") {
		var totalPlayedMs int64
		for _, rec := range items {
			totalPlayedMs += rec.PlayedMs
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="whysignage-proof-of-play.json"`)
		writeJSON(w, http.StatusOK, map[string]any{
			"workspace_id":     claims.WorkspaceID,
			"generated_at_utc": time.Now().UTC().Format(time.RFC3339),
			"filters": map[string]string{
				"device_id":   deviceID,
				"media_id":    mediaID,
				"zone_prefix": zonePrefix,
				"from":        fromDate,
				"to":          toDate,
			},
			"total_plays":     len(items),
			"total_played_ms": totalPlayedMs,
			"records":         items,
		})
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func (s *Server) handleDeviceInteractions(w http.ResponseWriter, r *http.Request) {
	dev := r.Context().Value(ctxDevice).(*db.Device)
	rawBody, _ := r.Context().Value(ctxRawBody).([]byte)
	var records []protocol.TouchInteractionRecord
	if err := json.Unmarshal(rawBody, &records); err != nil {
		writeError(w, http.StatusBadRequest, "expected array of touch interactions")
		return
	}
	for i := range records {
		records[i].DeviceID = dev.ID
	}
	if err := s.repo.InsertTouchInteractionsBatch(r.Context(), dev.WorkspaceID, records); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.dispatchWASMPluginEvent(r.Context(), dev.WorkspaceID, "touch_interaction", map[string]any{
		"device_id": dev.ID,
		"count":     len(records),
	})
	writeJSON(w, http.StatusAccepted, map[string]int{"recorded": len(records)})
}

func (s *Server) handleInteractionAnalytics(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	items, err := s.repo.ListTouchInteractions(r.Context(), claims.WorkspaceID, 500)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	const gridCols = 8
	const gridRows = 6
	cells := make([][]int, gridRows)
	for row := 0; row < gridRows; row++ {
		cells[row] = make([]int, gridCols)
	}
	maxCell := 0
	spatialPoints := 0

	byZone := map[string]int{}
	byDeeplink := map[string]int{}
	byEventType := map[string]int{}
	topWayfinderRoutes := map[string]int{}
	var sessionTotal, sessionCount int64
	for _, it := range items {
		byZone[it.ZoneID]++
		if it.EventType != "" {
			byEventType[it.EventType]++
		}
		if it.DeeplinkURI != "" {
			byDeeplink[it.DeeplinkURI]++
		}
		if it.EventType == "wayfinder_route" || strings.HasPrefix(it.DeeplinkURI, "whysignage://wayfinder/") {
			routeLabel := strings.TrimSpace(it.ContentID)
			if routeLabel == "" && it.DeeplinkURI != "" {
				if parsed, parseErr := url.Parse(it.DeeplinkURI); parseErr == nil {
					routeLabel = strings.TrimSpace(parsed.Query().Get("dest"))
				}
				if routeLabel == "" {
					routeLabel = it.DeeplinkURI
				}
			}
			if routeLabel != "" {
				topWayfinderRoutes[routeLabel]++
			}
		}
		if it.SessionDurationMs > 0 {
			sessionTotal += it.SessionDurationMs
			sessionCount++
		}
		if it.XNorm != nil && it.YNorm != nil {
			x := *it.XNorm
			y := *it.YNorm
			if x >= 0 && x <= 1 && y >= 0 && y <= 1 {
				col := int(x * gridCols)
				if col >= gridCols {
					col = gridCols - 1
				}
				row := int(y * gridRows)
				if row >= gridRows {
					row = gridRows - 1
				}
				cells[row][col]++
				if cells[row][col] > maxCell {
					maxCell = cells[row][col]
				}
				spatialPoints++
			}
		}
	}
	var avgSessionMs int64
	if sessionCount > 0 {
		avgSessionMs = sessionTotal / sessionCount
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"total_events":         len(items),
		"avg_session_ms":       avgSessionMs,
		"by_zone":              byZone,
		"by_deeplink":          byDeeplink,
		"by_event_type":        byEventType,
		"top_wayfinder_routes": topWayfinderRoutes,
		"recent_events":        items,
		"heatmap_grid": map[string]any{
			"cols":           gridCols,
			"rows":           gridRows,
			"max":            maxCell,
			"spatial_points": spatialPoints,
			"cells":          cells,
		},
	})
}

func (s *Server) handlePluginStoreCatalog(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query().Get("q")
	cat := r.URL.Query().Get("category")
	entries := pluginstore.Search(q, cat)
	curCore := version.Normalized()
	type catalogEntryResp struct {
		pluginstore.CatalogEntry
		MinCoreVersion     string `json:"min_core_version,omitempty"`
		CompatibleWithCore bool   `json:"compatible_with_core"`
	}
	out := make([]catalogEntryResp, 0, len(entries))
	for _, e := range entries {
		minV := strings.TrimSpace(e.Manifest.MinCoreVersion)
		compat := plugin.CheckCoreCompatibility(minV, curCore) == nil
		out = append(out, catalogEntryResp{
			CatalogEntry:       e,
			MinCoreVersion:     minV,
			CompatibleWithCore: compat,
		})
	}
	writeJSON(w, http.StatusOK, out)
}

func redactPluginConfigJSON(raw string) string {
	var cfg map[string]any
	if json.Unmarshal([]byte(raw), &cfg) != nil || cfg == nil {
		return "{}"
	}
	clean, err := json.Marshal(publicPluginConfig(cfg))
	if err != nil {
		return "{}"
	}
	return string(clean)
}

func preservePluginSecrets(current, next map[string]any) {
	for k, v := range current {
		if pluginSecretKey(k) {
			raw, provided := next[k]
			emptyStr := false
			if s, ok := raw.(string); ok && strings.TrimSpace(s) == "" {
				emptyStr = true
			}
			if !provided || raw == nil || emptyStr {
				next[k] = v
			}
		} else if a, ok := v.(map[string]any); ok {
			if b, ok := next[k].(map[string]any); ok {
				preservePluginSecrets(a, b)
			}
		}
	}
}

func pluginManifestsEqual(a, b plugin.Manifest) bool {
	aRaw, errA := json.Marshal(a)
	bRaw, errB := json.Marshal(b)
	return errA == nil && errB == nil && bytes.Equal(aRaw, bRaw)
}

// Keep provenance in the stored manifest only. A ZIP or client manifest
// cannot opt itself in to automatic replacement on startup.
func storedCatalogManifest(man plugin.Manifest) []byte {
	b, _ := json.Marshal(struct {
		plugin.Manifest
		Catalog bool `json:"_builtin_catalog"`
	}{man, true})
	return b
}
func externalManifest(raw []byte) []byte {
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) == nil {
		if _, ok := fields["_builtin_catalog"]; ok {
			delete(fields, "_builtin_catalog")
			raw, _ = json.Marshal(fields)
		}
	}
	return raw
}
func manifestJSONMatchesCatalog(raw string, catalog plugin.Manifest) bool {
	var stored struct {
		plugin.Manifest
		Catalog bool `json:"_builtin_catalog"`
	}
	return json.Unmarshal([]byte(raw), &stored) == nil && stored.Catalog && pluginManifestsEqual(catalog, stored.Manifest)
}

func (s *Server) handleListInstalledPlugins(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	items, err := s.repo.ListInstalledPlugins(r.Context(), claims.WorkspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if items == nil {
		items = []db.InstalledPlugin{}
	}
	for i := range items {
		items[i].ConfigJSON = redactPluginConfigJSON(items[i].ConfigJSON)
	}
	writeJSON(w, http.StatusOK, items)
}

func (s *Server) handleInstallPlugin(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	var req struct {
		PluginID string           `json:"plugin_id"`
		Manifest *plugin.Manifest `json:"manifest"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	var man plugin.Manifest
	verifiedOfficial := false
	fromCatalog := false
	if req.Manifest != nil {
		if req.PluginID != "" {
			if entry, ok := pluginstore.FindByID(req.PluginID); ok && pluginManifestsEqual(entry.Manifest, *req.Manifest) {
				man = entry.Manifest
				verifiedOfficial = entry.VerifiedOfficial
				fromCatalog = true
			}
		}
		if !fromCatalog {
			man = *req.Manifest
			if man.Layers.BackendWASM != nil && strings.TrimSpace(man.Layers.BackendWASM.SHA256) != "" {
				writeError(w, http.StatusBadRequest, "install the WASM through its package")
				return
			}
		}
	} else if req.PluginID != "" {
		entry, ok := pluginstore.FindByID(req.PluginID)
		if !ok {
			writeError(w, http.StatusNotFound, "plugin not found in store")
			return
		}
		man = entry.Manifest
		verifiedOfficial = entry.VerifiedOfficial
		fromCatalog = true
	} else {
		writeError(w, http.StatusBadRequest, "plugin_id or manifest required")
		return
	}
	if err := man.Validate(); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := plugin.CheckCoreCompatibility(man.MinCoreVersion, version.Normalized()); err != nil {
		writeCoreVersionIncompatibleError(w, man.MinCoreVersion)
		return
	}
	if err := s.authorizePlugin(r.Context(), claims.WorkspaceID, man.ID); err != nil {
		writeError(w, http.StatusPaymentRequired, err.Error())
		return
	}
	manRaw, _ := json.Marshal(man)
	wasmSHA := ""
	var assets []db.PluginAsset
	if fromCatalog {
		manRaw = storedCatalogManifest(man)
		if s.cas == nil {
			writeError(w, http.StatusServiceUnavailable, "plugin storage unavailable")
			return
		}
		entry, _ := pluginstore.FindByID(man.ID)
		for _, file := range pluginstore.CatalogPluginAssets(entry) {
			meta, err := s.cas.Put(r.Context(), bytes.NewReader(file.Content))
			if err != nil {
				writeError(w, http.StatusInternalServerError, "failed to store plugin asset")
				return
			}
			if file.MimeType == "application/wasm" {
				wasmSHA = meta.SHA256
			}
			assets = append(assets, db.PluginAsset{AssetPath: file.Path, SHA256: meta.SHA256, MimeType: file.MimeType})
		}
	}
	configJSON := "{}"
	enabled := true
	action := "PLUGIN_INSTALLED"
	detailsJSON := ""
	if existingList, listErr := s.repo.ListInstalledPlugins(r.Context(), claims.WorkspaceID); listErr == nil {
		for _, prev := range existingList {
			if prev.ID == man.ID {
				if strings.TrimSpace(prev.ConfigJSON) != "" {
					configJSON = prev.ConfigJSON
				}
				enabled = prev.Enabled
				action = "PLUGIN_UPDATED"
				detailsBytes, _ := json.Marshal(map[string]string{
					"previous_version": prev.Version,
					"version":          man.Version,
				})
				detailsJSON = string(detailsBytes)
				break
			}
		}
	}

	installed := &db.InstalledPlugin{
		ID:               man.ID,
		WorkspaceID:      claims.WorkspaceID,
		Name:             man.Name,
		Version:          man.Version,
		Author:           man.Author,
		License:          man.License,
		VerifiedOfficial: verifiedOfficial,
		Enabled:          enabled,
		ManifestJSON:     string(manRaw),
		ConfigJSON:       configJSON,
		WASMSHA256:       wasmSHA,
	}
	if err := s.repo.InstallPluginWithAssets(r.Context(), installed, assets); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = s.repo.AddAuditLog(r.Context(), &db.AuditLog{
		WorkspaceID: claims.WorkspaceID,
		ActorID:     claims.UserID,
		Action:      action,
		TargetType:  "plugin",
		TargetID:    installed.ID,
		DetailsJSON: detailsJSON,
	})
	installed.ConfigJSON = redactPluginConfigJSON(installed.ConfigJSON)
	s.notifyPluginManifestChange(r.Context(), claims.WorkspaceID, installed.ID)
	writeJSON(w, http.StatusCreated, installed)
}

// Send a manifest refresh to paired players, not only to dashboard browsers.
func (s *Server) notifyPluginManifestChange(ctx context.Context, workspaceID, pluginID string) {
	if s.hub == nil {
		return
	}
	devices, err := s.repo.ListDevices(ctx, workspaceID)
	if err != nil {
		return
	}
	for _, dev := range devices {
		s.hub.SendToDevice(dev.ID, "manifest_update", map[string]string{"reason": "plugin_changed", "plugin_id": pluginID})
	}
}

func validateSuppliedPluginConfigSchema(existing *db.InstalledPlugin, id string, next map[string]any) error {
	if len(next) == 0 {
		return nil
	}

	var man plugin.Manifest
	loaded := false
	if existing != nil && existing.ManifestJSON != "" {
		if err := json.Unmarshal([]byte(existing.ManifestJSON), &man); err == nil {
			loaded = true
		}
	}
	if !loaded {
		if entry, ok := pluginstore.FindByID(id); ok {
			man = entry.Manifest
			loaded = true
		}
	}
	if existing != nil && existing.VerifiedOfficial {
		if entry, ok := pluginstore.FindByID(id); ok && entry.Manifest.Version == existing.Version {
			man = entry.Manifest
			loaded = true
		}
	}
	if !loaded || len(man.SettingsSchema) == 0 {
		return nil
	}

	for _, field := range man.SettingsSchema {
		raw, ok := next[field.Key]
		if !ok || raw == nil {
			continue
		}

		if len(field.Options) > 0 {
			s, ok := raw.(string)
			if !ok {
				return fmt.Errorf("field %q must be a string", field.Key)
			}
			if !slices.Contains(field.Options, s) {
				return fmt.Errorf("field %q has invalid option %q", field.Key, s)
			}
		}

		if field.Min != nil || field.Max != nil {
			var num float64
			switch v := raw.(type) {
			case float64:
				num = v
			case float32:
				num = float64(v)
			case int:
				num = float64(v)
			case int64:
				num = float64(v)
			case int32:
				num = float64(v)
			case int16:
				num = float64(v)
			case int8:
				num = float64(v)
			case uint:
				num = float64(v)
			case uint64:
				num = float64(v)
			case uint32:
				num = float64(v)
			case uint16:
				num = float64(v)
			case uint8:
				num = float64(v)
			case json.Number:
				parsed, err := v.Float64()
				if err != nil {
					return fmt.Errorf("field %q must be a number", field.Key)
				}
				num = parsed
			default:
				return fmt.Errorf("field %q must be a number", field.Key)
			}

			if field.Min != nil && num < *field.Min {
				return fmt.Errorf("field %q must be >= %v", field.Key, *field.Min)
			}
			if field.Max != nil && num > *field.Max {
				return fmt.Errorf("field %q must be <= %v", field.Key, *field.Max)
			}
		}
	}

	return nil
}

func (s *Server) handleUpdatePluginConfig(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	id := r.PathValue("id")
	existing, err := s.repo.GetInstalledPlugin(r.Context(), claims.WorkspaceID, id)
	if err != nil {
		writeError(w, http.StatusNotFound, "plugin not installed")
		return
	}
	var req struct {
		Config json.RawMessage `json:"config"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.Config) == 0 {
		writeError(w, http.StatusBadRequest, "config json required")
		return
	}
	var next, current map[string]any
	if err := json.Unmarshal(req.Config, &next); err != nil || next == nil {
		writeError(w, http.StatusBadRequest, "config object required")
		return
	}
	_ = json.Unmarshal([]byte(existing.ConfigJSON), &current)
	if id == "com.whysignage.qr-feedback" {
		if url, ok := next["target_url"].(string); ok && len(url) > 213 {
			writeError(w, http.StatusBadRequest, "QR target exceeds 213 bytes")
			return
		}
	}
	if err := validateSuppliedPluginConfigSchema(existing, id, next); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	preservePluginSecrets(current, next)
	cfg, err := json.Marshal(next)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid plugin config")
		return
	}
	if err := s.repo.UpdatePluginConfig(r.Context(), claims.WorkspaceID, id, string(cfg)); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.notifyPluginManifestChange(r.Context(), claims.WorkspaceID, id)
	writeJSON(w, http.StatusOK, map[string]string{"id": id, "status": "updated"})
}

func (s *Server) handleTogglePlugin(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	id := r.PathValue("id")
	if _, err := s.repo.GetInstalledPlugin(r.Context(), claims.WorkspaceID, id); err != nil {
		writeError(w, http.StatusNotFound, "plugin not installed")
		return
	}
	var req struct {
		Enabled bool `json:"enabled"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if err := s.repo.TogglePlugin(r.Context(), claims.WorkspaceID, id, req.Enabled); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.notifyPluginManifestChange(r.Context(), claims.WorkspaceID, id)
	writeJSON(w, http.StatusOK, map[string]any{"id": id, "enabled": req.Enabled})
}

func (s *Server) handleUninstallPlugin(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	id := r.PathValue("id")
	if _, err := s.repo.GetInstalledPlugin(r.Context(), claims.WorkspaceID, id); err != nil {
		writeError(w, http.StatusNotFound, "plugin not installed")
		return
	}
	_ = s.repo.DeletePluginAssets(r.Context(), claims.WorkspaceID, id)
	_ = s.repo.DeleteAllPluginKV(r.Context(), claims.WorkspaceID, id)
	if err := s.repo.DeleteInstalledPlugin(r.Context(), claims.WorkspaceID, id); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.notifyPluginManifestChange(r.Context(), claims.WorkspaceID, id)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleListOTAReleases(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	items, err := s.repo.ListOTAReleases(r.Context(), claims.WorkspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if items == nil {
		items = []db.OTARelease{}
	}
	writeJSON(w, http.StatusOK, items)
}

func (s *Server) handleUploadOTARelease(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	if err := r.ParseMultipartForm(256 << 20); err != nil {
		writeError(w, http.StatusBadRequest, "invalid multipart payload")
		return
	}
	file, _, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "missing 'file' binary")
		return
	}
	defer file.Close()

	channel := strings.TrimSpace(r.FormValue("channel"))
	if channel == "" {
		channel = "stable"
	}
	versionStr := strings.TrimSpace(r.FormValue("version"))
	osType := strings.TrimSpace(r.FormValue("os_type"))
	arch := strings.TrimSpace(r.FormValue("arch"))
	minCoreVer := strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(r.FormValue("min_core_version")), "v"), "V")
	releaseNotes := r.FormValue("release_notes")
	if minCoreVer == "" {
		minCoreVer = extractMinCoreVersionFromNotes(releaseNotes)
	}
	urgentFlag := strings.EqualFold(strings.TrimSpace(r.FormValue("urgent")), "true") ||
		strings.TrimSpace(r.FormValue("urgent")) == "1" ||
		detectReleaseUrgency("", releaseNotes, false)
	if versionStr == "" || osType == "" || arch == "" {
		writeError(w, http.StatusBadRequest, "version, os_type and arch are required")
		return
	}
	if minCoreVer != "" {
		if !v253SemverRe.MatchString(minCoreVer) {
			writeError(w, http.StatusBadRequest, "invalid min_core_version semver")
			return
		}
		if compareSemverStrings(version.Normalized(), minCoreVer) < 0 {
			writeCoreVersionIncompatibleError(w, minCoreVer)
			return
		}
	}

	blobMeta, err := s.cas.Put(r.Context(), file)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	wsModel, err := s.repo.GetWorkspaceByID(r.Context(), claims.WorkspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	relID := "ota-" + blobMeta.SHA256[:8] + "-" + uuid.NewString()[:4]
	otaMan := protocol.OTAReleaseManifest{
		ReleaseID:      relID,
		Channel:        channel,
		Version:        versionStr,
		OSType:         osType,
		Arch:           arch,
		BinarySHA256:   blobMeta.SHA256,
		SizeBytes:      blobMeta.SizeBytes,
		DownloadPath:   "/api/v1/device/blobs/" + blobMeta.SHA256,
		MinCoreVersion: minCoreVer,
		Urgent:         urgentFlag,
		ReleaseNotes:   releaseNotes,
	}
	var env protocol.SignedOTAEnvelope
	if kp, keyID, kErr := s.repo.EnsureWorkspaceHybridKeys(r.Context(), wsModel, s.kek); kErr == nil {
		seq, _ := s.repo.NextWorkspaceEnvelopeSeq(r.Context(), wsModel.ID)
		env, err = protocol.SignOTAManifestHybrid(otaMan, kp, keyID, seq, parseKeyRotationCert(wsModel.KeyRotationCertJSON))
	} else {
		privBytes, _ := wscrypto.DecodeBase64(wsModel.ServerPrivEd25519)
		env, err = protocol.SignOTAManifest(otaMan, ed25519.PrivateKey(privBytes))
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	rel := &db.OTARelease{
		ID:             relID,
		WorkspaceID:    claims.WorkspaceID,
		Channel:        channel,
		Version:        versionStr,
		OSType:         osType,
		Arch:           arch,
		BinarySHA256:   blobMeta.SHA256,
		SizeBytes:      blobMeta.SizeBytes,
		MinCoreVersion: minCoreVer,
		IsUrgent:       urgentFlag,
		ReleaseNotes:   releaseNotes,
		SignatureB64:   env.SignatureB64,
	}
	if err := s.repo.CreateOTARelease(r.Context(), rel); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if rel.IsUrgent {
		_, _ = s.maybeDispatchUrgentUpdateAlerts(r.Context(), claims.WorkspaceID)
	}
	writeJSON(w, http.StatusCreated, rel)
}

func (s *Server) handleDeleteOTARelease(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	id := r.PathValue("id")
	rel, err := s.repo.GetOTARelease(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, "ota release not found")
		return
	}
	if rel.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusForbidden, "forbidden workspace")
		return
	}
	if err := s.repo.DeleteOTARelease(r.Context(), id); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleRolloutOTARelease(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	rel, err := s.repo.GetOTARelease(r.Context(), r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusNotFound, "ota release not found")
		return
	}
	if rel.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusForbidden, "forbidden workspace")
		return
	}
	if rel.MinCoreVersion != "" && compareSemverStrings(version.Normalized(), rel.MinCoreVersion) < 0 {
		writeCoreVersionIncompatibleError(w, rel.MinCoreVersion)
		return
	}
	var req struct {
		DeviceIDs []string `json:"device_ids"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)

	devs, err := s.repo.ListDevices(r.Context(), claims.WorkspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	explicitSet := map[string]bool{}
	for _, id := range req.DeviceIDs {
		if strings.TrimSpace(id) != "" {
			explicitSet[strings.TrimSpace(id)] = true
		}
	}

	targeted := 0
	dispatched := 0
	relOS := normalizeOTAOS(rel.OSType)
	for _, d := range devs {
		if d.PairingStatus != "approved" {
			continue
		}
		if len(explicitSet) > 0 {
			if !explicitSet[d.ID] {
				continue
			}
		} else {
			devCh := d.OTAChannel
			if devCh == "" {
				devCh = "stable"
			}
			if !strings.EqualFold(devCh, rel.Channel) || normalizeOTAOS(d.OSType) != relOS {
				continue
			}
		}
		targeted++
		if s.hub.SendToDevice(d.ID, "command", map[string]string{"action": "check_ota"}) {
			dispatched++
		}
	}
	_ = s.repo.AddAuditLog(r.Context(), &db.AuditLog{
		WorkspaceID: claims.WorkspaceID,
		ActorID:     claims.UserID,
		Action:      "OTA_ROLLOUT_TRIGGERED",
		TargetType:  "ota_release",
		TargetID:    rel.ID,
		DetailsJSON: fmt.Sprintf(`{"version":%q,"channel":%q,"targeted":%d,"dispatched":%d}`, rel.Version, rel.Channel, targeted, dispatched),
	})
	writeJSON(w, http.StatusAccepted, map[string]any{
		"release_id":       rel.ID,
		"version":          rel.Version,
		"channel":          rel.Channel,
		"targeted_count":   targeted,
		"dispatched_count": dispatched,
	})
}

func (s *Server) handlePromoteOTARelease(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	rel, err := s.repo.GetOTARelease(r.Context(), r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusNotFound, "ota release not found")
		return
	}
	if rel.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusForbidden, "forbidden workspace")
		return
	}
	if rel.MinCoreVersion != "" && compareSemverStrings(version.Normalized(), rel.MinCoreVersion) < 0 {
		writeCoreVersionIncompatibleError(w, rel.MinCoreVersion)
		return
	}
	var req struct {
		Channel string `json:"channel"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	targetChannel := strings.ToLower(strings.TrimSpace(req.Channel))
	if targetChannel != "" && targetChannel != "stable" && targetChannel != "beta" && targetChannel != "canary" {
		writeError(w, http.StatusBadRequest, "channel must be stable, beta, or canary")
		return
	}
	updated, err := s.repo.PromoteOTARelease(r.Context(), rel.ID, targetChannel)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = s.repo.AddAuditLog(r.Context(), &db.AuditLog{
		WorkspaceID: claims.WorkspaceID,
		ActorID:     claims.UserID,
		Action:      "OTA_RELEASE_PROMOTED",
		TargetType:  "ota_release",
		TargetID:    updated.ID,
		DetailsJSON: fmt.Sprintf(`{"version":%q,"channel":%q}`, updated.Version, updated.Channel),
	})
	writeJSON(w, http.StatusOK, updated)
}

func (s *Server) handleDeviceLatestOTA(w http.ResponseWriter, r *http.Request) {
	dev := r.Context().Value(ctxDevice).(*db.Device)
	wsModel, err := s.repo.GetWorkspaceByID(r.Context(), dev.WorkspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	channel := dev.OTAChannel
	if channel == "" {
		channel = "stable"
	}
	osType := r.URL.Query().Get("os")
	if osType == "" {
		osType = dev.OSType
	}
	arch := r.URL.Query().Get("arch")
	if arch == "" {
		normOS := normalizeOTAOS(osType)
		if normOS == "web" || normOS == "tizen" || normOS == "webos" {
			arch = "noarch"
		} else {
			arch = "amd64"
		}
	}
	rel, err := s.repo.LatestOTARelease(r.Context(), wsModel.ID, channel, osType, arch)
	if err != nil {
		altOS := ""
		if strings.EqualFold(osType, "macos") {
			altOS = "darwin"
		} else if strings.EqualFold(osType, "darwin") {
			altOS = "macos"
		}
		if altOS != "" {
			rel, err = s.repo.LatestOTARelease(r.Context(), wsModel.ID, channel, altOS, arch)
		}
	}
	if err != nil && (normalizeOTAOS(osType) == "web" || normalizeOTAOS(osType) == "tizen" || normalizeOTAOS(osType) == "webos") && arch != "noarch" {
		rel, err = s.repo.LatestOTARelease(r.Context(), wsModel.ID, channel, osType, "noarch")
	}
	if err != nil {
		writeError(w, http.StatusNotFound, "no ota release available")
		return
	}
	if rel.MinCoreVersion != "" && compareSemverStrings(version.Normalized(), rel.MinCoreVersion) < 0 {
		w.Header().Set("X-OTA-Hold-Reason", "core_version_too_old")
		w.WriteHeader(http.StatusNoContent)
		return
	}

	supportsStaging := strings.EqualFold(strings.TrimSpace(r.URL.Query().Get("supports_staging")), "1") ||
		strings.EqualFold(strings.TrimSpace(r.URL.Query().Get("supports_staging")), "true")
	access := s.evaluateDeviceOTAAccess(r.Context(), dev, rel, s.nowSmartUTC())
	if !supportsStaging && access.ExplicitOrScheduleSeen && !access.ApplyPolicy.AllowApplyNow {
		w.Header().Set("X-OTA-Hold-Reason", access.ApplyPolicy.Reason)
		if access.ApplyPolicy.NextWindowUTC != "" {
			w.Header().Set("X-OTA-Next-Window-UTC", access.ApplyPolicy.NextWindowUTC)
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}

	applyPolicyCopy := access.ApplyPolicy
	otaMan := protocol.OTAReleaseManifest{
		ReleaseID:      rel.ID,
		Channel:        rel.Channel,
		Version:        rel.Version,
		OSType:         rel.OSType,
		Arch:           rel.Arch,
		BinarySHA256:   rel.BinarySHA256,
		SizeBytes:      rel.SizeBytes,
		DownloadPath:   "/api/v1/device/blobs/" + rel.BinarySHA256,
		MinCoreVersion: rel.MinCoreVersion,
		Urgent:         rel.IsUrgent,
		ReleaseNotes:   rel.ReleaseNotes,
		IssuedAtUTC:    rel.CreatedAt,
		ApplyPolicy:    &applyPolicyCopy,
	}
	var env protocol.SignedOTAEnvelope
	if kp, keyID, kErr := s.repo.EnsureWorkspaceHybridKeys(r.Context(), wsModel, s.kek); kErr == nil {
		seq, _ := s.repo.NextWorkspaceEnvelopeSeq(r.Context(), wsModel.ID)
		env, err = protocol.SignOTAManifestHybrid(otaMan, kp, keyID, seq, parseKeyRotationCert(wsModel.KeyRotationCertJSON))
	} else {
		privBytes, _ := wscrypto.DecodeBase64(wsModel.ServerPrivEd25519)
		env, err = protocol.SignOTAManifest(otaMan, ed25519.PrivateKey(privBytes))
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	env.ServerCoreVersion = version.Normalized()
	env.ApplyPolicy = &applyPolicyCopy
	writeJSON(w, http.StatusOK, env)
}
