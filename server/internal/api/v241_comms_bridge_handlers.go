package api

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/whysignage/whysignage-core/server/internal/db"
)

var advHashtagRE = regexp.MustCompile(`#[a-zA-Z0-9_-]+`)

func extractAdvHashtags(text string) []string {
	raw := advHashtagRE.FindAllString(text, -1)
	seen := map[string]bool{}
	out := make([]string, 0, len(raw))
	for _, h := range raw {
		lh := strings.ToLower(h)
		if !seen[lh] {
			seen[lh] = true
			out = append(out, lh)
		}
	}
	return out
}

func resolveHashtagGroup(hashtags []string, routes map[string]string) string {
	for _, h := range hashtags {
		if grp, ok := routes[h]; ok && strings.TrimSpace(grp) != "" {
			return grp
		}
		if grp, ok := routes[strings.TrimPrefix(h, "#")]; ok && strings.TrimSpace(grp) != "" {
			return grp
		}
	}
	return "*"
}

func (s *Server) handleListAdvCommsBridges(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	list, err := s.repo.ListAdvCommsBridges(r.Context(), claims.WorkspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) handleCreateAdvCommsBridge(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	if !s.requireEntitlement(w, r, claims.WorkspaceID, "internal-comms-bridge:webhook_single_channel") {
		return
	}
	var req struct {
		db.AdvCommsBridge
		WebhookSecret string `json:"webhook_secret"`
		AuthToken     string `json:"auth_token"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if strings.TrimSpace(req.Name) == "" {
		writeError(w, http.StatusBadRequest, "name required")
		return
	}
	if req.RequireModeration || req.Provider == "sharepoint" || len(req.HashtagRoutes) > 0 {
		if !s.requireEntitlement(w, r, claims.WorkspaceID, "internal-comms-bridge:moderation_and_sharepoint") {
			return
		}
	}
	req.AdvCommsBridge.WorkspaceID = claims.WorkspaceID
	if req.WebhookSecret != "" {
		enc, err := s.encryptAdvSecret(claims.WorkspaceID, "comms:secret", req.WebhookSecret)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		req.WebhookSecretEnc = enc
		req.HasWebhookSecret = true
	}
	if req.AuthToken != "" {
		enc, err := s.encryptAdvSecret(claims.WorkspaceID, "comms:token", req.AuthToken)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		req.AuthTokenEnc = enc
		req.HasAuthToken = true
	}
	if err := s.repo.CreateAdvCommsBridge(r.Context(), &req.AdvCommsBridge); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, req.AdvCommsBridge)
}

func (s *Server) handleUpdateAdvCommsBridge(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	cur, err := s.repo.GetAdvCommsBridge(r.Context(), claims.WorkspaceID, r.PathValue("id"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "comms bridge not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	var req struct {
		db.AdvCommsBridge
		WebhookSecret string `json:"webhook_secret"`
		AuthToken     string `json:"auth_token"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if req.RequireModeration || req.Provider == "sharepoint" || len(req.HashtagRoutes) > 0 {
		if !s.requireEntitlement(w, r, claims.WorkspaceID, "internal-comms-bridge:moderation_and_sharepoint") {
			return
		}
	}
	if req.Name != "" {
		cur.Name = req.Name
	}
	if req.Provider != "" {
		cur.Provider = req.Provider
	}
	cur.FeedURL = req.FeedURL
	if req.EmojiTrigger != "" {
		cur.EmojiTrigger = req.EmojiTrigger
	}
	cur.RequireModeration = req.RequireModeration
	if req.HashtagRoutes != nil {
		cur.HashtagRoutes = req.HashtagRoutes
	}
	if req.ThemePreset != "" {
		cur.ThemePreset = req.ThemePreset
	}
	if req.DefaultDurationSec > 0 {
		cur.DefaultDurationSec = req.DefaultDurationSec
	}
	if req.AutoExpireDays > 0 {
		cur.AutoExpireDays = req.AutoExpireDays
	}
	if req.WebhookSecret != "" && req.WebhookSecret != "••••••••" {
		if enc, err := s.encryptAdvSecret(claims.WorkspaceID, "comms:secret", req.WebhookSecret); err == nil {
			cur.WebhookSecretEnc = enc
			cur.HasWebhookSecret = true
		}
	}
	if req.AuthToken != "" && req.AuthToken != "••••••••" {
		if enc, err := s.encryptAdvSecret(claims.WorkspaceID, "comms:token", req.AuthToken); err == nil {
			cur.AuthTokenEnc = enc
			cur.HasAuthToken = true
		}
	}
	if err := s.repo.UpdateAdvCommsBridge(r.Context(), cur); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, cur)
}

func (s *Server) handleDeleteAdvCommsBridge(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	if err := s.repo.DeleteAdvCommsBridge(r.Context(), claims.WorkspaceID, r.PathValue("id")); errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "comms bridge not found")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
}

func (s *Server) handleListAdvCommsMessages(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	status := r.URL.Query().Get("status")
	list, err := s.repo.ListAdvCommsMessages(r.Context(), claims.WorkspaceID, r.PathValue("id"), status, 100)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) handleModerateAdvCommsMessage(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	if !s.requireEntitlement(w, r, claims.WorkspaceID, "internal-comms-bridge:moderation_and_sharepoint") {
		return
	}
	var req struct {
		Status string `json:"status"` // approved | rejected
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if req.Status != "approved" && req.Status != "rejected" {
		writeError(w, http.StatusBadRequest, "status must be approved or rejected")
		return
	}
	if err := s.repo.UpdateAdvCommsMessageStatus(r.Context(), claims.WorkspaceID, r.PathValue("msg_id"), req.Status); errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "message not found")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": req.Status})
}

func (s *Server) handlePublicAdvCommsWebhook(w http.ResponseWriter, r *http.Request) {
	bridge, err := s.repo.GetAdvCommsBridgeBySlug(r.Context(), r.PathValue("slug"))
	if err != nil || bridge == nil {
		writeError(w, http.StatusNotFound, "comms bridge not found")
		return
	}
	rawBody, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		writeError(w, http.StatusBadRequest, "read failed")
		return
	}
	// Optional HMAC verification (Slack/Teams signed webhook secret in vault)
	if secret := s.decryptAdvSecret(bridge.WorkspaceID, "comms:secret", bridge.WebhookSecretEnc); secret != "" {
		sig := strings.TrimSpace(r.Header.Get("X-WhySignage-Signature"))
		mac := hmac.New(sha256.New, []byte(secret))
		_, _ = mac.Write(rawBody)
		expected := hex.EncodeToString(mac.Sum(nil))
		sigClean := strings.TrimPrefix(sig, "sha256=")
		if sig == "" || subtle.ConstantTimeCompare([]byte(sigClean), []byte(expected)) != 1 {
			writeError(w, http.StatusUnauthorized, "invalid webhook signature")
			return
		}
	}
	var payload struct {
		Title       string `json:"title"`
		Text        string `json:"text"`
		Body        string `json:"body"`
		Author      string `json:"author"`
		Channel     string `json:"channel"`
		ImageURL    string `json:"image_url"`
		Emoji       string `json:"emoji"`
		ExternalID  string `json:"external_id"`
		Token       string `json:"token"`
	}
	if err := json.Unmarshal(rawBody, &payload); err != nil {
		writeError(w, http.StatusBadRequest, "invalid webhook json")
		return
	}
	bodyText := strings.TrimSpace(payload.Text)
	if bodyText == "" {
		bodyText = strings.TrimSpace(payload.Body)
	}
	if bodyText == "" {
		writeError(w, http.StatusBadRequest, "text required")
		return
	}
	// Optional emoji trigger filter when event carries emoji field
	if payload.Emoji != "" && bridge.EmojiTrigger != "" && payload.Emoji != bridge.EmojiTrigger && !strings.Contains(bodyText, bridge.EmojiTrigger) {
		writeJSON(w, http.StatusAccepted, map[string]any{"ignored": true, "reason": "emoji filter mismatch"})
		return
	}
	hashtags := extractAdvHashtags(bodyText + " " + payload.Title)
	targetGroup := resolveHashtagGroup(hashtags, bridge.HashtagRoutes)
	status := "approved"
	if bridge.RequireModeration {
		status = "pending"
	}
	msg := &db.AdvCommsMessage{
		WorkspaceID:   bridge.WorkspaceID,
		BridgeID:      bridge.ID,
		ExternalID:    payload.ExternalID,
		AuthorName:    payload.Author,
		ChannelName:   payload.Channel,
		Title:         payload.Title,
		BodyText:      bodyText,
		ImageURL:      payload.ImageURL,
		Hashtags:      hashtags,
		TargetGroup:   targetGroup,
		Status:        status,
		PayloadSHA256: sha256HexBytes([]byte(payload.Title + "|" + bodyText + "|" + targetGroup)),
		ExpiresAt:     time.Now().UTC().AddDate(0, 0, bridge.AutoExpireDays).Format(time.RFC3339),
	}
	if err := s.repo.InsertAdvCommsMessage(r.Context(), msg); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, msg)
}

func (s *Server) handleSyncAdvCommsBridge(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	if !s.requireEntitlement(w, r, claims.WorkspaceID, "internal-comms-bridge:moderation_and_sharepoint") {
		return
	}
	bridge, err := s.repo.GetAdvCommsBridge(r.Context(), claims.WorkspaceID, r.PathValue("id"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "comms bridge not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if strings.TrimSpace(bridge.FeedURL) == "" {
		writeError(w, http.StatusBadRequest, "feed_url required")
		return
	}
	headers := map[string]string{}
	if tok := s.decryptAdvSecret(claims.WorkspaceID, "comms:token", bridge.AuthTokenEnc); tok != "" {
		headers["Authorization"] = "Bearer " + tok
	}
	raw, code, _, err := s.safeFetchURL(r.Context(), bridge.FeedURL, headers)
	if err != nil || code >= 400 {
		bridge.LastError = fmtErrOrStatus(err, code)
		_ = s.repo.UpdateAdvCommsBridge(r.Context(), bridge)
		writeError(w, http.StatusBadGateway, bridge.LastError)
		return
	}

	type feedItem struct {
		Title   string `json:"title"`
		Body    string `json:"body"`
		Summary string `json:"summary"`
		Author  string `json:"author"`
		ID      string `json:"id"`
	}
	var items []feedItem
	if strings.HasPrefix(strings.TrimSpace(string(raw)), "<") {
		var rss struct {
			Channel struct {
				Items []struct {
					Title       string `xml:"title"`
					Description string `xml:"description"`
					Author      string `xml:"author"`
					Guid        string `xml:"guid"`
				} `xml:"item"`
			} `xml:"channel"`
		}
		if xml.Unmarshal(raw, &rss) == nil {
			for _, it := range rss.Channel.Items {
				items = append(items, feedItem{Title: it.Title, Body: it.Description, Author: it.Author, ID: it.Guid})
			}
		}
	} else {
		_ = json.Unmarshal(raw, &items)
	}
	ingested := 0
	for _, it := range items {
		txt := strings.TrimSpace(it.Body)
		if txt == "" {
			txt = strings.TrimSpace(it.Summary)
		}
		if txt == "" {
			txt = it.Title
		}
		if txt == "" {
			continue
		}
		tags := extractAdvHashtags(it.Title + " " + txt)
		grp := resolveHashtagGroup(tags, bridge.HashtagRoutes)
		st := "approved"
		if bridge.RequireModeration {
			st = "pending"
		}
		_ = s.repo.InsertAdvCommsMessage(r.Context(), &db.AdvCommsMessage{
			WorkspaceID:   claims.WorkspaceID,
			BridgeID:      bridge.ID,
			ExternalID:    it.ID,
			AuthorName:    it.Author,
			ChannelName:   bridge.Provider,
			Title:         it.Title,
			BodyText:      txt,
			Hashtags:      tags,
			TargetGroup:   grp,
			Status:        st,
			PayloadSHA256: sha256HexBytes([]byte(it.Title + "|" + txt)),
			ExpiresAt:     time.Now().UTC().AddDate(0, 0, bridge.AutoExpireDays).Format(time.RFC3339),
		})
		ingested++
	}
	bridge.LastSyncedAt = time.Now().UTC().Format(time.RFC3339)
	bridge.LastError = ""
	_ = s.repo.UpdateAdvCommsBridge(r.Context(), bridge)
	writeJSON(w, http.StatusOK, map[string]any{"ingested": ingested, "synced_at": bridge.LastSyncedAt})
}

func fmtErrOrStatus(err error, status int) string {
	if err != nil {
		return err.Error()
	}
	return http.StatusText(status)
}

func (s *Server) handlePublicAdvCommsFeed(w http.ResponseWriter, r *http.Request) {
	bridge, err := s.repo.GetAdvCommsBridgeBySlug(r.Context(), r.PathValue("slug"))
	if err != nil || bridge == nil {
		writeError(w, http.StatusNotFound, "comms bridge not found")
		return
	}
	msgs, err := s.repo.ListAdvCommsMessages(r.Context(), bridge.WorkspaceID, bridge.ID, "approved", 30)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"bridge":         bridge.Name,
		"slug":           bridge.Slug,
		"theme_preset":   bridge.ThemePreset,
		"duration_sec":   bridge.DefaultDurationSec,
		"messages":       msgs,
		"payload_sha256": sha256JSON(msgs),
	})
}
