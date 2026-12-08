package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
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
	for _, target := range slide.TargetLocales {
		t := strings.TrimSpace(target)
		if t == "" || t == slide.SourceLocale {
			continue
		}
		slide.Translations[t] = db.AdvLocalizerTranslation{
			Locale: t,
			Title:  applyProtectedGlossaryTranslation(slide.SourceTitle, t, slide.Glossary, defaultBuiltInTranslate),
			Body:   applyProtectedGlossaryTranslation(slide.SourceBody, t, slide.Glossary, defaultBuiltInTranslate),
			CTA:    applyProtectedGlossaryTranslation(slide.SourceCTA, t, slide.Glossary, defaultBuiltInTranslate),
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
	_, _ = io.WriteString(w, fmt.Sprintf(`<!doctype html><html><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>%s</title><style>body{font-family:system-ui,sans-serif;background:#0a0c10;color:#f8fafc;padding:24px;max-width:480px;margin:auto}button{display:block;width:100%%;padding:14px;margin:8px 0;border-radius:12px;border:1px solid #334155;background:#1e293b;color:#fff;font-size:16px;font-weight:600;cursor:pointer}button:hover{background:#2563eb}button:disabled{opacity:.45;cursor:not-allowed}</style></head><body><h2>%s</h2><p id="msg">%s</p><div id="btns"></div><script>const slug=%q;const locales=%s;const qrClaim=%q;const qrBlocked=%t;const root=document.getElementById('btns');locales.forEach(l=>{const b=document.createElement('button');b.textContent=l.toUpperCase();b.disabled=qrBlocked;b.onclick=()=>{fetch('/api/v1/public/adv/localizer/'+encodeURIComponent(slug)+'/switch',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({locale:l,qr_claim_token:qrClaim})}).then(r=>{if(!r.ok)throw new Error('blocked');return r.json();}).then(()=>{document.getElementById('msg').textContent='Switched to '+l.toUpperCase();document.querySelectorAll('#btns button').forEach(x=>x.disabled=true);}).catch(()=>{document.getElementById('msg').textContent='QR expired or already used';});};root.appendChild(b);});</script></body></html>`,
		html.EscapeString(slide.Name), html.EscapeString(slide.Name), html.EscapeString(promptMsg), slide.Slug, mustJSONString(slide.TargetLocales), claimTok, qrBlocked))
}

func mustJSONString(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return "[]"
	}
	return string(b)
}
