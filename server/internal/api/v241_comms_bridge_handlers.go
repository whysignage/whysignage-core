package api

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"html"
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

type parsedCommsItem struct {
	ID       string
	Title    string
	Body     string
	Author   string
	Channel  string
	ImageURL string
}

var commsHTMLTagRE = regexp.MustCompile(`(?is)<br\s*/?>|</p>|</div>|</li>|<[^>]+>`)

func stripCommsHTML(raw string) string {
	s := html.UnescapeString(raw)
	s = strings.ReplaceAll(s, "<br>", "\n")
	s = strings.ReplaceAll(s, "<br/>", "\n")
	s = strings.ReplaceAll(s, "<br />", "\n")
	s = commsHTMLTagRE.ReplaceAllString(s, " ")
	return strings.TrimSpace(strings.Join(strings.Fields(s), " "))
}

func parseCommsFeedPayload(provider string, raw []byte) []parsedCommsItem {
	var items []parsedCommsItem
	trimmed := strings.TrimSpace(string(raw))
	if strings.HasPrefix(trimmed, "<") {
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
		if xml.Unmarshal(raw, &rss) == nil && len(rss.Channel.Items) > 0 {
			for _, it := range rss.Channel.Items {
				items = append(items, parsedCommsItem{
					ID:     it.Guid,
					Title:  strings.TrimSpace(it.Title),
					Body:   stripCommsHTML(it.Description),
					Author: strings.TrimSpace(it.Author),
				})
			}
			return items
		}
		var atom struct {
			Entries []struct {
				ID      string `xml:"id"`
				Title   string `xml:"title"`
				Summary string `xml:"summary"`
				Content string `xml:"content"`
				Author  struct {
					Name string `xml:"name"`
				} `xml:"author"`
			} `xml:"entry"`
		}
		if xml.Unmarshal(raw, &atom) == nil {
			for _, e := range atom.Entries {
				body := e.Content
				if strings.TrimSpace(body) == "" {
					body = e.Summary
				}
				items = append(items, parsedCommsItem{
					ID:     e.ID,
					Title:  strings.TrimSpace(e.Title),
					Body:   stripCommsHTML(body),
					Author: strings.TrimSpace(e.Author.Name),
				})
			}
		}
		return items
	}

	// Bare JSON array
	if strings.HasPrefix(trimmed, "[") {
		var arr []struct {
			ID       string `json:"id"`
			Title    string `json:"title"`
			Body     string `json:"body"`
			Summary  string `json:"summary"`
			Author   string `json:"author"`
			ImageURL string `json:"image_url"`
		}
		if json.Unmarshal(raw, &arr) == nil {
			for _, it := range arr {
				body := it.Body
				if strings.TrimSpace(body) == "" {
					body = it.Summary
				}
				items = append(items, parsedCommsItem{
					ID:       it.ID,
					Title:    strings.TrimSpace(it.Title),
					Body:     stripCommsHTML(body),
					Author:   strings.TrimSpace(it.Author),
					ImageURL: strings.TrimSpace(it.ImageURL),
				})
			}
		}
		return items
	}

	// Structured Microsoft Graph / SharePoint REST / Slack payloads
	var obj map[string]json.RawMessage
	if json.Unmarshal(raw, &obj) != nil {
		return items
	}

	// 1. Microsoft Graph (Teams channel messages / SharePoint list items / SharePoint site pages)
	if valRaw, ok := obj["value"]; ok {
		var entries []struct {
			ID          string `json:"id"`
			MessageType string `json:"messageType"`
			Subject     string `json:"subject"`
			Title       string `json:"title"`
			Description string `json:"description"`
			ThumbURL    string `json:"thumbnailWebUrl"`
			Body        struct {
				ContentType string `json:"contentType"`
				Content     string `json:"content"`
			} `json:"body"`
			From struct {
				User struct {
					DisplayName string `json:"displayName"`
				} `json:"user"`
				Application struct {
					DisplayName string `json:"displayName"`
				} `json:"application"`
			} `json:"from"`
			CreatedBy struct {
				User struct {
					DisplayName string `json:"displayName"`
				} `json:"user"`
			} `json:"createdBy"`
			Attachments []struct {
				ContentURL string `json:"contentUrl"`
			} `json:"attachments"`
			Fields map[string]any `json:"fields"`
		}
		if json.Unmarshal(valRaw, &entries) == nil {
			for _, e := range entries {
				if strings.EqualFold(e.MessageType, "systemEventMessage") {
					continue
				}
				title := strings.TrimSpace(e.Subject)
				if title == "" {
					title = strings.TrimSpace(e.Title)
				}
				body := stripCommsHTML(e.Body.Content)
				if body == "" {
					body = stripCommsHTML(e.Description)
				}
				author := strings.TrimSpace(e.From.User.DisplayName)
				if author == "" {
					author = strings.TrimSpace(e.From.Application.DisplayName)
				}
				if author == "" {
					author = strings.TrimSpace(e.CreatedBy.User.DisplayName)
				}
				img := strings.TrimSpace(e.ThumbURL)
				if img == "" && len(e.Attachments) > 0 {
					img = strings.TrimSpace(e.Attachments[0].ContentURL)
				}
				// SharePoint Graph list item fields
				if len(e.Fields) > 0 {
					if title == "" {
						if t, ok := e.Fields["Title"].(string); ok {
							title = strings.TrimSpace(t)
						}
					}
					if body == "" {
						for _, k := range []string{"Body", "Description", "Summary", "Message", "CanvasContent1"} {
							if v, ok := e.Fields[k].(string); ok && strings.TrimSpace(v) != "" {
								body = stripCommsHTML(v)
								break
							}
						}
					}
					if author == "" {
						if a, ok := e.Fields["Author"].(string); ok {
							author = strings.TrimSpace(a)
						}
					}
					if img == "" {
						if b, ok := e.Fields["BannerImageUrl"].(string); ok {
							img = strings.TrimSpace(b)
						}
					}
				}
				if body == "" {
					body = title
				}
				if title == "" && body == "" {
					continue
				}
				items = append(items, parsedCommsItem{
					ID:       e.ID,
					Title:    title,
					Body:     body,
					Author:   author,
					Channel:  provider,
					ImageURL: img,
				})
			}
			return items
		}
	}

	// 2. Classic SharePoint REST (`d.results`)
	if dRaw, ok := obj["d"]; ok {
		var spRest struct {
			Results []struct {
				ID          int    `json:"Id"`
				Title       string `json:"Title"`
				Description string `json:"Description"`
				Body        string `json:"Body"`
				BannerURL   string `json:"BannerImageUrl"`
			} `json:"results"`
		}
		if json.Unmarshal(dRaw, &spRest) == nil {
			for _, r := range spRest.Results {
				body := stripCommsHTML(r.Body)
				if body == "" {
					body = stripCommsHTML(r.Description)
				}
				items = append(items, parsedCommsItem{
					ID:       fmt.Sprintf("sp-%d", r.ID),
					Title:    strings.TrimSpace(r.Title),
					Body:     body,
					Channel:  "sharepoint",
					ImageURL: strings.TrimSpace(r.BannerURL),
				})
			}
			return items
		}
	}

	// 3. Slack `conversations.history`
	if msgsRaw, ok := obj["messages"]; ok {
		var slackMsgs []struct {
			TS   string `json:"ts"`
			User string `json:"user"`
			Text string `json:"text"`
		}
		if json.Unmarshal(msgsRaw, &slackMsgs) == nil {
			for _, sm := range slackMsgs {
				if strings.TrimSpace(sm.Text) == "" {
					continue
				}
				items = append(items, parsedCommsItem{
					ID:      sm.TS,
					Title:   "Slack Update",
					Body:    strings.TrimSpace(sm.Text),
					Author:  strings.TrimSpace(sm.User),
					Channel: "slack",
				})
			}
		}
	}
	return items
}

func (s *Server) syncSingleCommsBridge(ctx context.Context, bridge *db.AdvCommsBridge) (int, error) {
	if strings.TrimSpace(bridge.FeedURL) == "" {
		return 0, errors.New("feed_url required")
	}
	headers := map[string]string{
		"Accept": "application/json;odata=verbose, application/json, application/xml, text/xml",
	}
	if tok := s.decryptAdvSecret(bridge.WorkspaceID, "comms:token", bridge.AuthTokenEnc); tok != "" {
		headers["Authorization"] = "Bearer " + tok
	}
	raw, code, _, err := s.safeFetchURL(ctx, bridge.FeedURL, headers)
	if err != nil || code >= 400 {
		bridge.LastError = fmtErrOrStatus(err, code)
		_ = s.repo.UpdateAdvCommsBridge(ctx, bridge)
		return 0, errors.New(bridge.LastError)
	}

	existing, _ := s.repo.ListAdvCommsMessages(ctx, bridge.WorkspaceID, bridge.ID, "", 500)
	seenExtIDs := make(map[string]bool, len(existing))
	seenHashes := make(map[string]bool, len(existing))
	for _, em := range existing {
		if em.ExternalID != "" {
			seenExtIDs[em.ExternalID] = true
		}
		if em.PayloadSHA256 != "" {
			seenHashes[em.PayloadSHA256] = true
		}
	}

	items := parseCommsFeedPayload(bridge.Provider, raw)
	ingested := 0
	for _, it := range items {
		txt := strings.TrimSpace(it.Body)
		if txt == "" {
			txt = strings.TrimSpace(it.Title)
		}
		if txt == "" {
			continue
		}
		if it.ID != "" && seenExtIDs[it.ID] {
			continue
		}
		hash := sha256HexBytes([]byte(it.Title + "|" + txt))
		if it.ID == "" && seenHashes[hash] {
			continue
		}
		tags := extractAdvHashtags(it.Title + " " + txt)
		grp := resolveHashtagGroup(tags, bridge.HashtagRoutes)
		st := "approved"
		if bridge.RequireModeration {
			st = "pending"
		}
		channel := it.Channel
		if channel == "" {
			channel = bridge.Provider
		}
		_ = s.repo.InsertAdvCommsMessage(ctx, &db.AdvCommsMessage{
			WorkspaceID:   bridge.WorkspaceID,
			BridgeID:      bridge.ID,
			ExternalID:    it.ID,
			AuthorName:    it.Author,
			ChannelName:   channel,
			Title:         it.Title,
			BodyText:      txt,
			ImageURL:      it.ImageURL,
			Hashtags:      tags,
			TargetGroup:   grp,
			Status:        st,
			PayloadSHA256: hash,
			ExpiresAt:     time.Now().UTC().AddDate(0, 0, bridge.AutoExpireDays).Format(time.RFC3339),
		})
		if it.ID != "" {
			seenExtIDs[it.ID] = true
		}
		seenHashes[hash] = true
		ingested++
	}
	bridge.LastSyncedAt = time.Now().UTC().Format(time.RFC3339)
	bridge.LastError = ""
	if err := s.repo.UpdateAdvCommsBridge(ctx, bridge); err != nil {
		return ingested, err
	}
	return ingested, nil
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
	ingested, syncErr := s.syncSingleCommsBridge(r.Context(), bridge)
	if syncErr != nil {
		if strings.Contains(syncErr.Error(), "feed_url required") {
			writeError(w, http.StatusBadRequest, syncErr.Error())
		} else {
			writeError(w, http.StatusBadGateway, syncErr.Error())
		}
		return
	}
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
		"name":           bridge.Name,
		"bridge":         bridge.Name,
		"provider":       bridge.Provider,
		"slug":           bridge.Slug,
		"theme_preset":   bridge.ThemePreset,
		"duration_sec":   bridge.DefaultDurationSec,
		"messages":       msgs,
		"payload_sha256": sha256JSON(msgs),
	})
}
