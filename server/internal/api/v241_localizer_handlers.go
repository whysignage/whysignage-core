package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/whysignage/whysignage-core/pkg/qrcode"
	"github.com/whysignage/whysignage-core/server/internal/db"
)

// applyProtectedGlossaryTranslation applies glossary token placeholders around protected terms during localization.
func applyProtectedGlossaryTranslation(text string, locale string, glossary []string, translateFn func(string, string) string) string {
	if strings.TrimSpace(text) == "" {
		return ""
	}
	masked := text
	tokens := make(map[string]string, len(glossary))
	for i, term := range glossary {
		term = strings.TrimSpace(term)
		if term == "" {
			continue
		}
		tok := fmt.Sprintf("__WS_GLOSS_%d__", i)
		if strings.Contains(masked, term) {
			masked = strings.ReplaceAll(masked, term, tok)
			tokens[tok] = term
		}
	}
	translated := translateFn(masked, locale)
	for tok, orig := range tokens {
		translated = strings.ReplaceAll(translated, tok, orig)
	}
	return translated
}

var advBuiltInGlossaryDict = map[string]map[string]string{
	"it": {"Welcome": "Benvenuto", "Open": "Aperto", "Closed": "Chiuso"},
	"es": {"Welcome": "Bienvenido", "Open": "Abierto", "Closed": "Cerrado"},
	"fr": {"Welcome": "Bienvenue", "Open": "Ouvert", "Closed": "Fermé"},
	"de": {"Welcome": "Willkommen", "Open": "Geöffnet", "Closed": "Geschlossen"},
	"pt": {"Welcome": "Bem-vindo", "Open": "Aberto", "Closed": "Fechado"},
	"pl": {"Welcome": "Witamy", "Open": "Otwarte", "Closed": "Zamknięte"},
	"ru": {"Welcome": "Добро пожаловать", "Open": "Открыто", "Closed": "Закрыто"},
	"zh": {"Welcome": "欢迎", "Open": "营业中", "Closed": "已休息"},
	"hi": {"Welcome": "स्वागत है", "Open": "खुला", "Closed": "बंद"},
	"ja": {"Welcome": "ようこそ", "Open": "営業中", "Closed": "閉店"},
	"ar": {"Welcome": "أهلاً بكم", "Open": "مفتوح", "Closed": "مغلق"},
	"he": {"Welcome": "ברוכים הבאים", "Open": "פתוח", "Closed": "סגור"},
}

func defaultBuiltInTranslate(text, targetLocale string) string {
	base := strings.ToLower(strings.Split(targetLocale, "-")[0])
	if base == "en" {
		return text
	}
	out := text
	if dict, ok := advBuiltInGlossaryDict[base]; ok {
		for k, v := range dict {
			out = strings.ReplaceAll(out, k, v)
		}
	}
	if out == text {
		return fmt.Sprintf("[%s] %s", strings.ToUpper(targetLocale), text)
	}
	return out
}

func (s *Server) handleListAdvLocalizer(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	list, err := s.repo.ListAdvLocalizerSlides(r.Context(), claims.WorkspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) handleCreateAdvLocalizer(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	if !s.requireEntitlement(w, r, claims.WorkspaceID, "auto-localizer:static_rotation") {
		return
	}
	var req struct {
		db.AdvLocalizerSlide
		APIKey string `json:"api_key"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if strings.TrimSpace(req.Name) == "" || strings.TrimSpace(req.SourceTitle) == "" {
		writeError(w, http.StatusBadRequest, "name and source_title required")
		return
	}
	if req.QRSwitcherEnabled || len(req.Glossary) > 0 || len(req.TargetLocales) > 4 {
		if !s.requireEntitlement(w, r, claims.WorkspaceID, "auto-localizer:qr_interactive_and_glossary") {
			return
		}
	}
	req.AdvLocalizerSlide.WorkspaceID = claims.WorkspaceID
	if req.APIKey != "" {
		if enc, err := s.encryptAdvSecret(claims.WorkspaceID, "loc:api", req.APIKey); err == nil {
			req.APIKeyEnc = enc
			req.HasAPIKey = true
		}
	}
	req.PayloadSHA256 = sha256JSON(req.AdvLocalizerSlide)
	if err := s.repo.CreateAdvLocalizerSlide(r.Context(), &req.AdvLocalizerSlide); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, req.AdvLocalizerSlide)
}

func (s *Server) handleUpdateAdvLocalizer(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	cur, err := s.repo.GetAdvLocalizerSlide(r.Context(), claims.WorkspaceID, r.PathValue("id"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "localizer slide not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	var req struct {
		db.AdvLocalizerSlide
		APIKey string `json:"api_key"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if req.QRSwitcherEnabled || len(req.Glossary) > 0 || len(req.TargetLocales) > 4 {
		if !s.requireEntitlement(w, r, claims.WorkspaceID, "auto-localizer:qr_interactive_and_glossary") {
			return
		}
	}
	if req.Name != "" {
		cur.Name = req.Name
	}
	if req.SourceTitle != "" {
		cur.SourceTitle = req.SourceTitle
	}
	if req.SourceBody != "" {
		cur.SourceBody = req.SourceBody
	}
	cur.SourceCTA = req.SourceCTA
	if len(req.TargetLocales) > 0 {
		cur.TargetLocales = req.TargetLocales
	}
	if req.Glossary != nil {
		cur.Glossary = req.Glossary
	}
	if req.RotationSec > 0 {
		cur.RotationSec = req.RotationSec
	}
	if req.Provider != "" {
		cur.Provider = req.Provider
	}
	cur.QRSwitcherEnabled = req.QRSwitcherEnabled
	if req.QROverrideSec > 0 {
		cur.QROverrideSec = req.QROverrideSec
	}
	if req.QRMode != "" {
		cur.QRMode = db.NormalizeQRSecurityMode(req.QRMode, cur.QRMode)
	}
	if req.APIKey != "" && req.APIKey != "••••••••" {
		if enc, err := s.encryptAdvSecret(claims.WorkspaceID, "loc:api", req.APIKey); err == nil {
			cur.APIKeyEnc = enc
			cur.HasAPIKey = true
		}
	}
	cur.PayloadSHA256 = sha256JSON(cur.Translations)
	if err := s.repo.UpdateAdvLocalizerSlide(r.Context(), cur); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, cur)
}

func (s *Server) handleDeleteAdvLocalizer(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	if err := s.repo.DeleteAdvLocalizerSlide(r.Context(), claims.WorkspaceID, r.PathValue("id")); errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "localizer slide not found")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
}

func (s *Server) translateViaProvider(ctx context.Context, provider, apiKey, sourceLocale, targetLocale, text string) (string, error) {
	if strings.TrimSpace(text) == "" {
		return "", nil
	}
	client := s.opsHTTP
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	prov := strings.ToLower(strings.TrimSpace(provider))
	if prov == "" || prov == "byok_ai" {
		if strings.HasSuffix(apiKey, ":fx") {
			prov = "deepl"
		} else if strings.HasPrefix(apiKey, "sk-ant-") {
			prov = "anthropic"
		} else if strings.HasPrefix(apiKey, "AIza") {
			prov = "gemini"
		} else {
			prov = "openai"
		}
	}

	switch prov {
	case "deepl":
		base := strings.TrimRight(os.Getenv("DEEPL_API_BASE_URL"), "/")
		if base == "" {
			if strings.HasSuffix(apiKey, ":fx") {
				base = "https://api-free.deepl.com"
			} else {
				base = "https://api.deepl.com"
			}
		}
		targetCode := strings.ToUpper(strings.TrimSpace(strings.ReplaceAll(targetLocale, "_", "-")))
		switch targetCode {
		case "EN":
			targetCode = "EN-US"
		case "EN-US", "EN-GB", "PT-BR", "PT-PT":
			// Preserve regional DeepL variants verbatim.
		default:
			if idx := strings.Index(targetCode, "-"); idx > 0 {
				targetCode = targetCode[:idx]
			}
		}
		reqBody, _ := json.Marshal(map[string]any{
			"text":        []string{text},
			"target_lang": targetCode,
			"source_lang": strings.ToUpper(strings.Split(sourceLocale, "-")[0]),
		})
		httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/v2/translate", bytes.NewReader(reqBody))
		if err != nil {
			return "", err
		}
		httpReq.Header.Set("Authorization", "DeepL-Auth-Key "+apiKey)
		httpReq.Header.Set("Content-Type", "application/json")
		resp, err := client.Do(httpReq)
		if err != nil {
			return "", err
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		if resp.StatusCode >= 400 {
			return "", fmt.Errorf("DeepL HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
		}
		var dlResp struct {
			Translations []struct {
				Text string `json:"text"`
			} `json:"translations"`
		}
		if err := json.Unmarshal(raw, &dlResp); err != nil || len(dlResp.Translations) == 0 {
			return "", errors.New("invalid DeepL translation response")
		}
		return strings.TrimSpace(dlResp.Translations[0].Text), nil

	case "anthropic":
		base := strings.TrimRight(os.Getenv("ANTHROPIC_API_BASE_URL"), "/")
		if base == "" {
			base = "https://api.anthropic.com"
		}
		prompt := fmt.Sprintf("Translate the following digital signage text from %s to %s. Preserve any placeholder tokens like __WS_GLOSS_0__ verbatim. Return only the translated text:\n\n%s", sourceLocale, targetLocale, text)
		reqBody, _ := json.Marshal(map[string]any{
			"model":      "claude-3-5-haiku-latest",
			"max_tokens": 512,
			"messages":   []map[string]string{{"role": "user", "content": prompt}},
		})
		httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/v1/messages", bytes.NewReader(reqBody))
		if err != nil {
			return "", err
		}
		httpReq.Header.Set("x-api-key", apiKey)
		httpReq.Header.Set("anthropic-version", "2023-06-01")
		httpReq.Header.Set("Content-Type", "application/json")
		resp, err := client.Do(httpReq)
		if err != nil {
			return "", err
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		if resp.StatusCode >= 400 {
			return "", fmt.Errorf("Anthropic HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
		}
		var antResp struct {
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
		}
		if err := json.Unmarshal(raw, &antResp); err != nil || len(antResp.Content) == 0 {
			return "", errors.New("invalid Anthropic translation response")
		}
		return strings.TrimSpace(antResp.Content[0].Text), nil

	case "gemini":
		base := strings.TrimRight(os.Getenv("GEMINI_API_BASE_URL"), "/")
		if base == "" {
			base = "https://generativelanguage.googleapis.com"
		}
		prompt := fmt.Sprintf("Translate the following digital signage text from %s to %s. Preserve any placeholder tokens like __WS_GLOSS_0__ verbatim. Return only the translated text:\n\n%s", sourceLocale, targetLocale, text)
		reqBody, _ := json.Marshal(map[string]any{
			"contents": []map[string]any{
				{"parts": []map[string]string{{"text": prompt}}},
			},
		})
		endpoint := base + "/v1beta/models/gemini-2.0-flash:generateContent?key=" + url.QueryEscape(apiKey)
		httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(reqBody))
		if err != nil {
			return "", err
		}
		httpReq.Header.Set("Content-Type", "application/json")
		resp, err := client.Do(httpReq)
		if err != nil {
			return "", err
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		if resp.StatusCode >= 400 {
			return "", fmt.Errorf("Gemini HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
		}
		var gemResp struct {
			Candidates []struct {
				Content struct {
					Parts []struct {
						Text string `json:"text"`
					} `json:"parts"`
				} `json:"content"`
			} `json:"candidates"`
		}
		if err := json.Unmarshal(raw, &gemResp); err != nil || len(gemResp.Candidates) == 0 || len(gemResp.Candidates[0].Content.Parts) == 0 {
			return "", errors.New("invalid Gemini translation response")
		}
		return strings.TrimSpace(gemResp.Candidates[0].Content.Parts[0].Text), nil

	default: // openai / openai-compatible
		base := strings.TrimRight(os.Getenv("OPENAI_API_BASE_URL"), "/")
		if base == "" {
			base = "https://api.openai.com"
		}
		reqBody, _ := json.Marshal(map[string]any{
			"model": "gpt-4o-mini",
			"messages": []map[string]string{
				{"role": "system", "content": "You translate digital signage copy accurately. Preserve any placeholder tokens like __WS_GLOSS_0__ verbatim. Return only the translated text without quotes."},
				{"role": "user", "content": fmt.Sprintf("Translate from %s to %s:\n%s", sourceLocale, targetLocale, text)},
			},
			"temperature": 0.2,
		})
		httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/v1/chat/completions", bytes.NewReader(reqBody))
		if err != nil {
			return "", err
		}
		httpReq.Header.Set("Authorization", "Bearer "+apiKey)
		httpReq.Header.Set("Content-Type", "application/json")
		resp, err := client.Do(httpReq)
		if err != nil {
			return "", err
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		if resp.StatusCode >= 400 {
			return "", fmt.Errorf("OpenAI HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
		}
		var oaResp struct {
			Choices []struct {
				Message struct {
					Content string `json:"content"`
				} `json:"message"`
			} `json:"choices"`
		}
		if err := json.Unmarshal(raw, &oaResp); err != nil || len(oaResp.Choices) == 0 {
			return "", errors.New("invalid OpenAI translation response")
		}
		return strings.TrimSpace(oaResp.Choices[0].Message.Content), nil
	}
}

func (s *Server) handleTranslateAdvLocalizer(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	if !s.requireEntitlement(w, r, claims.WorkspaceID, "auto-localizer:static_rotation") {
		return
	}
	slide, err := s.repo.GetAdvLocalizerSlide(r.Context(), claims.WorkspaceID, r.PathValue("id"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "localizer slide not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if len(slide.TargetLocales) > 4 || len(slide.Glossary) > 0 {
		if !s.requireEntitlement(w, r, claims.WorkspaceID, "auto-localizer:qr_interactive_and_glossary") {
			return
		}
	}
	if slide.Translations == nil {
		slide.Translations = map[string]db.AdvLocalizerTranslation{}
	}
	// Preserve source language verbatim
	slide.Translations[slide.SourceLocale] = db.AdvLocalizerTranslation{
		Locale: slide.SourceLocale,
		Title:  slide.SourceTitle,
		Body:   slide.SourceBody,
		CTA:    slide.SourceCTA,
	}
	apiKey := s.decryptAdvSecret(slide.WorkspaceID, "loc:api", slide.APIKeyEnc)
	var translateErr error
	translateFn := func(text, locale string) string {
		if strings.TrimSpace(text) == "" || translateErr != nil {
			return ""
		}
		if apiKey == "" {
			return defaultBuiltInTranslate(text, locale)
		}
		out, tErr := s.translateViaProvider(r.Context(), slide.Provider, apiKey, slide.SourceLocale, locale, text)
		if tErr != nil {
			translateErr = tErr
			return ""
		}
		return out
	}

	for _, target := range slide.TargetLocales {
		t := strings.TrimSpace(target)
		if t == "" || t == slide.SourceLocale {
			continue
		}
		title := applyProtectedGlossaryTranslation(slide.SourceTitle, t, slide.Glossary, translateFn)
		body := applyProtectedGlossaryTranslation(slide.SourceBody, t, slide.Glossary, translateFn)
		cta := applyProtectedGlossaryTranslation(slide.SourceCTA, t, slide.Glossary, translateFn)
		if translateErr != nil {
			writeError(w, http.StatusBadGateway, "translation provider error: "+translateErr.Error())
			return
		}
		slide.Translations[t] = db.AdvLocalizerTranslation{
			Locale: t,
			Title:  title,
			Body:   body,
			CTA:    cta,
		}
	}
	slide.PayloadSHA256 = sha256JSON(slide.Translations)
	if err := s.repo.UpdateAdvLocalizerSlide(r.Context(), slide); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, slide)
}

func (s *Server) handleSaveAdvLocalizerTranslations(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	slide, err := s.repo.GetAdvLocalizerSlide(r.Context(), claims.WorkspaceID, r.PathValue("id"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "localizer slide not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	var req struct {
		Translations map[string]db.AdvLocalizerTranslation `json:"translations"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Translations == nil {
		writeError(w, http.StatusBadRequest, "translations map required")
		return
	}
	slide.Translations = req.Translations
	slide.PayloadSHA256 = sha256JSON(slide.Translations)
	if err := s.repo.UpdateAdvLocalizerSlide(r.Context(), slide); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, slide)
}

func (s *Server) handlePublicAdvLocalizerData(w http.ResponseWriter, r *http.Request) {
	slide, err := s.repo.GetAdvLocalizerSlideBySlug(r.Context(), r.PathValue("slug"))
	if err != nil || slide == nil {
		writeError(w, http.StatusNotFound, "localizer slide not found")
		return
	}
	activeOverride := ""
	if slide.ActiveOverrideLocale != "" && slide.ActiveOverrideUntil != "" {
		if until, err := time.Parse(time.RFC3339, slide.ActiveOverrideUntil); err == nil && time.Now().UTC().Before(until) {
			activeOverride = slide.ActiveOverrideLocale
		}
	}
	screenID := db.NormalizeQRScreenID(r.URL.Query().Get("screen_id"))
	qrTarget := "/adv/lang/" + url.PathEscape(slide.Slug)
	qrTokStr := ""
	if slide.QRSwitcherEnabled && slide.QRMode == db.QRModeOneTimeDisplay {
		if tok, tErr := s.repo.IssueOrGetScreenQRToken(r.Context(), db.QRScopeLocalizerSwitch, slide.WorkspaceID, slide.ID, slide.Slug, screenID, "", "", 180, false); tErr == nil {
			qrTokStr = tok.Token
			qrTarget = appendURLQueryParam(qrTarget, "qt", tok.Token)
		}
	}
	qrSVG, _ := qrcode.RenderSVG(qrTarget, 3)
	writeJSON(w, http.StatusOK, map[string]any{
		"name":                   slide.Name,
		"slug":                   slide.Slug,
		"source_locale":          slide.SourceLocale,
		"target_locales":         slide.TargetLocales,
		"translations":           slide.Translations,
		"rotation_sec":           slide.RotationSec,
		"qr_switcher_enabled":    slide.QRSwitcherEnabled,
		"active_override_locale": activeOverride,
		"active_override_until":  slide.ActiveOverrideUntil,
		"qr_svg":                 qrSVG,
		"qr_mode":                slide.QRMode,
		"qr_token":               qrTokStr,
		"screen_id":              screenID,
		"payload_sha256":         slide.PayloadSHA256,
	})
}

func (s *Server) handlePublicAdvLocalizerQR(w http.ResponseWriter, r *http.Request) {
	slide, err := s.repo.GetAdvLocalizerSlideBySlug(r.Context(), r.PathValue("slug"))
	if err != nil || slide == nil {
		writeError(w, http.StatusNotFound, "localizer slide not found")
		return
	}
	screenID := db.NormalizeQRScreenID(r.URL.Query().Get("screen_id"))
	qrTarget := "/adv/lang/" + url.PathEscape(slide.Slug)
	if slide.QRSwitcherEnabled && slide.QRMode == db.QRModeOneTimeDisplay {
		tok, tErr := s.repo.IssueOrGetScreenQRToken(
			r.Context(), db.QRScopeLocalizerSwitch, slide.WorkspaceID, slide.ID, slide.Slug,
			screenID, "", "", 180, r.URL.Query().Get("refresh") == "1",
		)
		if tErr != nil {
			writeError(w, http.StatusInternalServerError, tErr.Error())
			return
		}
		qrTarget = appendURLQueryParam(qrTarget, "qt", tok.Token)
		w.Header().Set("X-WhySignage-QR-Token", tok.Token)
		w.Header().Set("X-WhySignage-Screen-ID", tok.ScreenID)
	}
	svg, err := qrcode.RenderSVG(qrTarget, 3)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.Header().Set("Content-Type", "image/svg+xml; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = io.WriteString(w, svg)
}

func (s *Server) handlePublicAdvLocalizerSwitch(w http.ResponseWriter, r *http.Request) {
	slide, err := s.repo.GetAdvLocalizerSlideBySlug(r.Context(), r.PathValue("slug"))
	if err != nil || slide == nil {
		writeError(w, http.StatusNotFound, "localizer slide not found")
		return
	}
	if !slide.QRSwitcherEnabled {
		writeError(w, http.StatusForbidden, "qr switcher disabled")
		return
	}
	var req struct {
		Locale       string `json:"locale"`
		QRToken      string `json:"qr_token"`
		QRClaimToken string `json:"qr_claim_token"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	loc := strings.TrimSpace(req.Locale)
	if loc == "" {
		writeError(w, http.StatusBadRequest, "locale required")
		return
	}
	if slide.QRMode == db.QRModeOneTimeDisplay {
		qt := strings.TrimSpace(req.QRToken)
		if qt == "" {
			qt = strings.TrimSpace(r.URL.Query().Get("qt"))
		}
		_, nextTok, qErr := s.repo.ConsumeQRTokenOrClaim(
			r.Context(), db.QRScopeLocalizerSwitch, slide.ID, qt, strings.TrimSpace(req.QRClaimToken), 180,
		)
		if qErr != nil {
			s.writeQRTokenError(w, qErr)
			return
		}
		if nextTok != nil {
			s.broadcastQRRotated(slide.WorkspaceID, db.QRScopeLocalizerSwitch, slide.ID, slide.Slug, nextTok.ScreenID, nextTok.Token, "consumed")
		}
	}
	until := time.Now().UTC().Add(time.Duration(slide.QROverrideSec) * time.Second).Format(time.RFC3339)
	slide.ActiveOverrideLocale = loc
	slide.ActiveOverrideUntil = until
	if err := s.repo.UpdateAdvLocalizerSlide(r.Context(), slide); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.hub.BroadcastWorkspace(slide.WorkspaceID, "localizer_switch", map[string]any{
		"slug":   slide.Slug,
		"locale": loc,
		"until":  until,
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"active_override_locale": loc,
		"active_override_until":  until,
		"ttl_sec":                slide.QROverrideSec,
	})
}

func (s *Server) handlePublicAdvLocalizerPage(w http.ResponseWriter, r *http.Request) {
	slide, err := s.repo.GetAdvLocalizerSlideBySlug(r.Context(), r.PathValue("slug"))
	if err != nil || slide == nil {
		writeError(w, http.StatusNotFound, "localizer slide not found")
		return
	}
	claimTok := ""
	promptMsg := fmt.Sprintf("Select your language to switch the display for %ds:", slide.QROverrideSec)
	qrBlocked := false
	if slide.QRSwitcherEnabled && slide.QRMode == db.QRModeOneTimeDisplay {
		qt := strings.TrimSpace(r.URL.Query().Get("qt"))
		if qt == "" {
			qrBlocked = true
			promptMsg = "Scan the current display QR code to change language."
		} else {
			claimed, nextTok, err := s.repo.ClaimScreenQRToken(r.Context(), db.QRScopeLocalizerSwitch, slide.ID, qt, 300, 180)
			if err != nil {
				qrBlocked = true
				promptMsg = "QR already used or expired. Scan the new QR code on the display."
			} else {
				claimTok = claimed.ClaimToken
				nextStr := ""
				if nextTok != nil {
					nextStr = nextTok.Token
				}
				s.broadcastQRRotated(slide.WorkspaceID, db.QRScopeLocalizerSwitch, slide.ID, slide.Slug, claimed.ScreenID, nextStr, "claimed")
			}
		}
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = io.WriteString(w, fmt.Sprintf(`<!doctype html><html><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>%s</title><style>body{font-family:'Hiragino Sans','Noto Sans JP',system-ui,sans-serif;background:#0a0c10;color:#f8fafc;padding:24px;max-width:480px;margin:auto}button{display:block;width:100%%;padding:14px;margin:8px 0;border-radius:12px;border:1px solid #334155;background:#1e293b;color:#fff;font-size:16px;font-weight:600;cursor:pointer}button:hover{background:#2563eb}button:disabled{opacity:.45;cursor:not-allowed}</style></head><body><h2>%s</h2><p id="msg">%s</p><div id="btns"></div><script>const slug=%q;const locales=%s;const qrClaim=%q;const qrBlocked=%t;const LABELS={it:'Italiano (IT)',en:'English (EN)',es:'Español (ES)',fr:'Français (FR)',de:'Deutsch (DE)','pt-PT':'Português (PT)','pt-BR':'Português (BR)',pl:'Polski (PL)',ru:'Русский (RU)',zh:'中文 (ZH)',hi:'हिन्दी (HI)',ja:'日本語 (JA)',ar:'العربية (AR)',he:'עברית (HE)'};function labelFor(l){const k=String(l||'').trim();if(k.toLowerCase()==='ja-jp'||k.toLowerCase()==='ja')return LABELS.ja;return LABELS[k]||LABELS[k.toLowerCase()]||k.toUpperCase();}const root=document.getElementById('btns');locales.forEach(l=>{const b=document.createElement('button');b.textContent=labelFor(l);b.disabled=qrBlocked;b.onclick=()=>{fetch('/api/v1/public/adv/localizer/'+encodeURIComponent(slug)+'/switch',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({locale:l,qr_claim_token:qrClaim})}).then(r=>{if(!r.ok)throw new Error('blocked');return r.json();}).then(()=>{document.getElementById('msg').textContent='Switched to '+labelFor(l);document.querySelectorAll('#btns button').forEach(x=>x.disabled=true);}).catch(()=>{document.getElementById('msg').textContent='QR expired or already used';});};root.appendChild(b);});</script></body></html>`,
		html.EscapeString(slide.Name), html.EscapeString(slide.Name), html.EscapeString(promptMsg), slide.Slug, mustJSONString(slide.TargetLocales), claimTok, qrBlocked))
}

func mustJSONString(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return "[]"
	}
	return string(b)
}
