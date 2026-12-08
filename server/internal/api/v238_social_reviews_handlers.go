package api

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/whysignage/whysignage-core/pkg/netguard"
	"github.com/whysignage/whysignage-core/pkg/qrcode"
	"github.com/whysignage/whysignage-core/server/internal/db"
	"github.com/whysignage/whysignage-core/server/internal/workers"
)

func (s *Server) handleListReviewSources(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	list, err := s.repo.ListOpsReviewSources(r.Context(), claims.WorkspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) handleCreateReviewSource(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	if !s.requireEntitlement(w, r, claims.WorkspaceID, "social-reviews:manual_and_feed") {
		return
	}
	var req struct {
		Name            string `json:"name"`
		Slug            string `json:"slug"`
		Provider        string `json:"provider"`
		PlaceID         string `json:"place_id"`
		FeedURL         string `json:"feed_url"`
		APIKey          string `json:"api_key"`
		MinStars        int    `json:"min_stars"`
		ExcludeKeywords string `json:"exclude_keywords"`
		MaxItems        int    `json:"max_items"`
		DwellSec        int    `json:"dwell_sec"`
		Layout          string `json:"layout"`
		ReviewCTAURL    string `json:"review_cta_url"`
		AutoSyncDaily   *bool  `json:"auto_sync_daily"`
		ShowAvgBadge    *bool  `json:"show_avg_badge"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if strings.TrimSpace(req.Name) == "" {
		writeError(w, http.StatusBadRequest, "name is required")
		return
	}
	if strings.TrimSpace(req.FeedURL) != "" {
		if err := netguard.ValidateURL(req.FeedURL, netguard.AllowPrivateURLs()); err != nil {
			writeError(w, http.StatusBadRequest, "blocked feed_url: "+err.Error())
			return
		}
	}
	autoSync := false
	if req.AutoSyncDaily != nil {
		autoSync = *req.AutoSyncDaily
	}
	showBadge := true
	if req.ShowAvgBadge != nil {
		showBadge = *req.ShowAvgBadge
	}
	if autoSync && !s.requireEntitlement(w, r, claims.WorkspaceID, "social-reviews:auto_sync_and_moderation") {
		return
	}
	src := &db.OpsReviewSource{
		WorkspaceID:     claims.WorkspaceID,
		Name:            strings.TrimSpace(req.Name),
		Slug:            req.Slug,
		Provider:        strings.TrimSpace(req.Provider),
		PlaceID:         strings.TrimSpace(req.PlaceID),
		FeedURL:         strings.TrimSpace(req.FeedURL),
		MinStars:        req.MinStars,
		ExcludeKeywords: strings.TrimSpace(req.ExcludeKeywords),
		MaxItems:        req.MaxItems,
		DwellSec:        req.DwellSec,
		Layout:          strings.TrimSpace(req.Layout),
		ReviewCTAURL:    strings.TrimSpace(req.ReviewCTAURL),
		AutoSyncDaily:   autoSync,
		ShowAvgBadge:    showBadge,
	}
	if err := s.repo.CreateOpsReviewSource(r.Context(), src); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if strings.TrimSpace(req.APIKey) != "" {
		enc, err := workers.EncryptAESVaultSecret(s.jwtSecret, claims.WorkspaceID, "reviews:"+src.ID, req.APIKey)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		src.APIKeyEnc = enc
		_ = s.repo.UpdateOpsReviewSource(r.Context(), src)
	}
	writeJSON(w, http.StatusCreated, src)
}

func (s *Server) handleUpdateReviewSource(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	src, err := s.repo.GetOpsReviewSource(r.Context(), r.PathValue("id"))
	if err != nil || src == nil || src.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusNotFound, "review source not found")
		return
	}
	var req struct {
		Name            string `json:"name"`
		Provider        string `json:"provider"`
		PlaceID         string `json:"place_id"`
		FeedURL         string `json:"feed_url"`
		APIKey          string `json:"api_key"`
		MinStars        int    `json:"min_stars"`
		ExcludeKeywords string `json:"exclude_keywords"`
		MaxItems        int    `json:"max_items"`
		DwellSec        int    `json:"dwell_sec"`
		Layout          string `json:"layout"`
		ReviewCTAURL    string `json:"review_cta_url"`
		AutoSyncDaily   *bool  `json:"auto_sync_daily"`
		ShowAvgBadge    *bool  `json:"show_avg_badge"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if strings.TrimSpace(req.FeedURL) != "" {
		if err := netguard.ValidateURL(req.FeedURL, netguard.AllowPrivateURLs()); err != nil {
			writeError(w, http.StatusBadRequest, "blocked feed_url: "+err.Error())
			return
		}
		src.FeedURL = strings.TrimSpace(req.FeedURL)
	}
	if req.AutoSyncDaily != nil && *req.AutoSyncDaily && !s.requireEntitlement(w, r, claims.WorkspaceID, "social-reviews:auto_sync_and_moderation") {
		return
	}
	if strings.TrimSpace(req.Name) != "" {
		src.Name = strings.TrimSpace(req.Name)
	}
	if req.Provider != "" {
		src.Provider = req.Provider
	}
	if req.PlaceID != "" {
		src.PlaceID = req.PlaceID
	}
	if req.MinStars > 0 {
		src.MinStars = req.MinStars
	}
	if req.ExcludeKeywords != "" {
		src.ExcludeKeywords = req.ExcludeKeywords
	}
	if req.MaxItems > 0 {
		src.MaxItems = req.MaxItems
	}
	if req.DwellSec > 0 {
		src.DwellSec = req.DwellSec
	}
	if req.Layout != "" {
		src.Layout = req.Layout
	}
	if req.ReviewCTAURL != "" {
		src.ReviewCTAURL = req.ReviewCTAURL
	}
	if req.AutoSyncDaily != nil {
		src.AutoSyncDaily = *req.AutoSyncDaily
	}
	if req.ShowAvgBadge != nil {
		src.ShowAvgBadge = *req.ShowAvgBadge
	}
	if strings.TrimSpace(req.APIKey) != "" {
		enc, err := workers.EncryptAESVaultSecret(s.jwtSecret, claims.WorkspaceID, "reviews:"+src.ID, req.APIKey)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		src.APIKeyEnc = enc
	}
	if err := s.repo.UpdateOpsReviewSource(r.Context(), src); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, src)
}

func (s *Server) handleDeleteReviewSource(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	if err := s.repo.DeleteOpsReviewSource(r.Context(), r.PathValue("id"), claims.WorkspaceID); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

func (s *Server) handleSyncReviewSource(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	src, err := s.repo.GetOpsReviewSource(r.Context(), r.PathValue("id"))
	if err != nil || src == nil || src.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusNotFound, "review source not found")
		return
	}
	targetURL := strings.TrimSpace(src.FeedURL)
	headers := map[string]string{}
	if strings.TrimSpace(src.APIKeyEnc) != "" {
		if keyPlain, decErr := workers.DecryptAESVaultSecret(s.jwtSecret, src.WorkspaceID, "reviews:"+src.ID, src.APIKeyEnc); decErr == nil && keyPlain != "" {
			headers["X-Goog-Api-Key"] = keyPlain
			if targetURL == "" && src.PlaceID != "" {
				targetURL = "https://maps.googleapis.com/maps/api/place/details/json?fields=name,rating,user_ratings_total,reviews&place_id=" + src.PlaceID + "&key=" + keyPlain
			}
		}
	}
	if targetURL == "" {
		writeError(w, http.StatusBadRequest, "feed_url or google place_id+api_key required")
		return
	}
	raw, code, _, err := s.safeFetchURL(r.Context(), targetURL, headers)
	if err != nil || code >= 400 {
		msg := fmt.Sprintf("reviews fetch status %d", code)
		if err != nil {
			msg = err.Error()
		}
		src.LastError = msg
		_ = s.repo.UpdateOpsReviewSource(r.Context(), src)
		writeError(w, http.StatusBadGateway, msg)
		return
	}

	imported, pErr := parseReviewsPayload(raw)
	if pErr != nil {
		src.LastError = pErr.Error()
		_ = s.repo.UpdateOpsReviewSource(r.Context(), src)
		writeError(w, http.StatusBadGateway, pErr.Error())
		return
	}
	for i := range imported {
		imported[i].WorkspaceID = claims.WorkspaceID
		imported[i].SourceID = src.ID
		imported[i].Status = "approved"
		_ = s.repo.UpsertOpsReview(r.Context(), &imported[i])
	}
	src.LastSyncedAt = time.Now().UTC().Format(time.RFC3339)
	src.LastError = ""
	_ = s.repo.UpdateOpsReviewSource(r.Context(), src)
	s.hub.BroadcastWorkspace(src.WorkspaceID, "ops_reviews_updated", map[string]any{"source_id": src.ID, "slug": src.Slug})
	s.hub.BroadcastWorkspace(src.WorkspaceID, "manifest_update", map[string]any{"reason": "ops_reviews_updated"})
	writeJSON(w, http.StatusOK, map[string]any{"imported": len(imported), "source": src})
}

func parseReviewsPayload(raw []byte) ([]db.OpsReview, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) > 0 && (trimmed[0] == '{' || trimmed[0] == '[') {
		var googleResp struct {
			Result struct {
				Reviews []struct {
					AuthorName              string `json:"author_name"`
					Rating                  int    `json:"rating"`
					Text                    string `json:"text"`
					RelativeTimeDescription string `json:"relative_time_description"`
				} `json:"reviews"`
			} `json:"result"`
			Reviews []struct {
				ID          string `json:"id"`
				AuthorName  string `json:"author_name"`
				Author      string `json:"author"`
				Rating      int    `json:"rating"`
				Stars       int    `json:"stars"`
				Comment     string `json:"comment"`
				Text        string `json:"text"`
				PublishedAt string `json:"published_at"`
			} `json:"reviews"`
		}
		if err := json.Unmarshal(trimmed, &googleResp); err == nil {
			var out []db.OpsReview
			for idx, gr := range googleResp.Result.Reviews {
				out = append(out, db.OpsReview{
					ExternalID:  fmt.Sprintf("g-%d-%s", idx, gr.AuthorName),
					AuthorName:  gr.AuthorName,
					Rating:      gr.Rating,
					Comment:     gr.Text,
					PublishedAt: gr.RelativeTimeDescription,
				})
			}
			for idx, rr := range googleResp.Reviews {
				author := rr.AuthorName
				if author == "" {
					author = rr.Author
				}
				rating := rr.Rating
				if rating == 0 {
					rating = rr.Stars
				}
				txt := rr.Comment
				if txt == "" {
					txt = rr.Text
				}
				ext := rr.ID
				if ext == "" {
					ext = fmt.Sprintf("r-%d-%s", idx, author)
				}
				out = append(out, db.OpsReview{
					ExternalID:  ext,
					AuthorName:  author,
					Rating:      rating,
					Comment:     txt,
					PublishedAt: rr.PublishedAt,
				})
			}
			if len(out) > 0 {
				return out, nil
			}
		}
		var arr []db.OpsReview
		if err := json.Unmarshal(trimmed, &arr); err == nil {
			return arr, nil
		}
	}

	cr := csv.NewReader(bytes.NewReader(raw))
	recs, err := cr.ReadAll()
	if err != nil || len(recs) < 2 {
		return nil, fmt.Errorf("unable to parse reviews feed")
	}
	var out []db.OpsReview
	for idx, row := range recs[1:] {
		if len(row) < 3 {
			continue
		}
		stars, _ := strconv.Atoi(strings.TrimSpace(row[1]))
		pub := ""
		if len(row) >= 4 {
			pub = strings.TrimSpace(row[3])
		}
		out = append(out, db.OpsReview{
			ExternalID:  fmt.Sprintf("csv-%d-%s", idx, row[0]),
			AuthorName:  strings.TrimSpace(row[0]),
			Rating:      stars,
			Comment:     strings.TrimSpace(row[2]),
			PublishedAt: pub,
		})
	}
	return out, nil
}

func (s *Server) handleAddManualReview(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	src, err := s.repo.GetOpsReviewSource(r.Context(), r.PathValue("id"))
	if err != nil || src == nil || src.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusNotFound, "review source not found")
		return
	}
	var req struct {
		AuthorName  string `json:"author_name"`
		Rating      int    `json:"rating"`
		Comment     string `json:"comment"`
		PublishedAt string `json:"published_at"`
		Status      string `json:"status"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.AuthorName) == "" {
		writeError(w, http.StatusBadRequest, "author_name required")
		return
	}
	if req.Rating < 1 || req.Rating > 5 {
		req.Rating = 5
	}
	rev := &db.OpsReview{
		WorkspaceID: claims.WorkspaceID,
		SourceID:    src.ID,
		AuthorName:  strings.TrimSpace(req.AuthorName),
		Rating:      req.Rating,
		Comment:     strings.TrimSpace(req.Comment),
		PublishedAt: strings.TrimSpace(req.PublishedAt),
		Status:      strings.TrimSpace(req.Status),
	}
	if err := s.repo.UpsertOpsReview(r.Context(), rev); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, rev)
}

func (s *Server) handleListSourceReviews(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	src, err := s.repo.GetOpsReviewSource(r.Context(), r.PathValue("id"))
	if err != nil || src == nil || src.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusNotFound, "review source not found")
		return
	}
	list, err := s.repo.ListOpsReviews(r.Context(), src.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) handleModerateReview(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	if !s.requireEntitlement(w, r, claims.WorkspaceID, "social-reviews:auto_sync_and_moderation") {
		return
	}
	var req struct {
		Status string `json:"status"` // approved | pending | hidden
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	switch req.Status {
	case "approved", "pending", "hidden":
	default:
		writeError(w, http.StatusBadRequest, "status must be approved, pending, or hidden")
		return
	}
	if err := s.repo.UpdateOpsReviewStatus(r.Context(), r.PathValue("item_id"), claims.WorkspaceID, req.Status); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": req.Status})
}

func (s *Server) handleDeleteReviewItem(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	if err := s.repo.DeleteOpsReview(r.Context(), r.PathValue("item_id"), claims.WorkspaceID); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

func truncateSmart(text string, maxRunes int) string {
	r := []rune(strings.TrimSpace(text))
	if len(r) <= maxRunes {
		return string(r)
	}
	return strings.TrimSpace(string(r[:maxRunes])) + "…"
}

func filterPublicReviews(src db.OpsReviewSource, items []db.OpsReview, hasPro bool) []db.OpsReview {
	minStars := src.MinStars
	if minStars < 1 {
		minStars = 4
	}
	var excluded []string
	for _, kw := range strings.Split(src.ExcludeKeywords, ",") {
		if k := strings.ToLower(strings.TrimSpace(kw)); k != "" {
			excluded = append(excluded, k)
		}
	}
	capLimit := src.MaxItems
	if capLimit <= 0 {
		capLimit = 20
	}
	if !hasPro && capLimit > 20 {
		capLimit = 20
	}
	out := make([]db.OpsReview, 0, len(items))
	for _, rv := range items {
		if rv.Status != "approved" || rv.Rating < minStars {
			continue
		}
		lowerComment := strings.ToLower(rv.Comment)
		skip := false
		for _, kw := range excluded {
			if strings.Contains(lowerComment, kw) {
				skip = true
				break
			}
		}
		if skip {
			continue
		}
		cp := rv
		cp.Comment = truncateSmart(cp.Comment, 220)
		out = append(out, cp)
		if len(out) >= capLimit {
			break
		}
	}
	return out
}

func (s *Server) handlePublicReviewsData(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	src, err := s.repo.GetOpsReviewSourceBySlug(r.Context(), slug)
	if err != nil || src == nil {
		writeError(w, http.StatusNotFound, "review source not found")
		return
	}
	items, _ := s.repo.ListOpsReviews(r.Context(), src.ID)
	hasPro, _ := s.checkFeatureAllowed(r.Context(), src.WorkspaceID, "social-reviews:auto_sync_and_moderation")
	filtered := filterPublicReviews(*src, items, hasPro)

	var sum int
	for _, rv := range filtered {
		sum += rv.Rating
	}
	avg := 0.0
	if len(filtered) > 0 {
		avg = float64(sum) / float64(len(filtered))
	}
	cta := src.ReviewCTAURL
	if cta == "" {
		cta = "/ops/reviews/" + src.Slug
	}
	qrSVG, _ := qrcode.RenderSVG(cta, 2)

	writeJSON(w, http.StatusOK, map[string]any{
		"source":         src,
		"reviews":        filtered,
		"total_count":    len(filtered),
		"average_rating": avg,
		"review_cta_url": cta,
		"qr_svg":         qrSVG,
		"payload_sha256": sha256JSON(filtered),
	})
}

func (s *Server) handlePublicReviewsQR(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	src, err := s.repo.GetOpsReviewSourceBySlug(r.Context(), slug)
	if err != nil || src == nil {
		writeError(w, http.StatusNotFound, "review source not found")
		return
	}
	cta := src.ReviewCTAURL
	if cta == "" {
		cta = "/ops/reviews/" + src.Slug
	}
	svg, err := qrcode.RenderSVG(cta, 2)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.Header().Set("Content-Type", "image/svg+xml; charset=utf-8")
	_, _ = io.WriteString(w, svg)
}

var reviewsPublicI18n = map[string]map[string]string{
	"it":    {"empty": "Nessuna recensione", "rating": "Valutazione"},
	"en":    {"empty": "No reviews yet", "rating": "Rating"},
	"es":    {"empty": "Sin reseñas todavía", "rating": "Valoración"},
	"fr":    {"empty": "Aucun avis pour le moment", "rating": "Note"},
	"de":    {"empty": "Noch keine Bewertungen", "rating": "Bewertung"},
	"pt-PT": {"empty": "Sem avaliações ainda", "rating": "Classificação"},
	"pt-BR": {"empty": "Nenhuma avaliação ainda", "rating": "Avaliação"},
	"pl":    {"empty": "Brak opinii", "rating": "Ocena"},
	"ru":    {"empty": "Пока нет отзывов", "rating": "Рейтинг"},
	"zh":    {"empty": "暂无评价", "rating": "评分"},
	"hi":    {"empty": "अभी कोई समीक्षा नहीं", "rating": "रेटिंग"},
	"ja":    {"empty": "レビューはまだありません", "rating": "評価"},
	"ar":    {"empty": "لا توجد تقييمات بعد", "rating": "التقييم"},
	"he":    {"empty": "אין ביקורות עדיין", "rating": "דירוג"},
}

func (s *Server) handlePublicReviewsPage(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	src, err := s.repo.GetOpsReviewSourceBySlug(r.Context(), slug)
	if err != nil || src == nil {
		writeError(w, http.StatusNotFound, "review source not found")
		return
	}
	loc := resolveRoomLocale(r)
	dir := "ltr"
	if loc == "ar" || loc == "he" {
		dir = "rtl"
	}
	dict := reviewsPublicI18n[loc]
	if dict == nil {
		dict = reviewsPublicI18n["en"]
	}
	i18nJSON, _ := json.Marshal(reviewsPublicI18n)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = io.WriteString(w, `<!doctype html><html lang="`+html.EscapeString(loc)+`" dir="`+dir+`"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>`+html.EscapeString(src.Name)+`</title><style>*,*::before,*::after{box-sizing:border-box}html,body{margin:0;width:100%;height:100%;background:#0a0c10;color:#f8fafc;font-family:'Hiragino Sans','Noto Sans JP',system-ui,sans-serif;padding:24px;box-sizing:border-box}.card{background:#131821;border:1px solid #222938;border-radius:14px;padding:18px;margin-bottom:12px}.stars{color:#fbbf24;font-weight:700}</style></head><body><h1>`+html.EscapeString(src.Name)+`</h1><div id="avg">`+html.EscapeString(dict["empty"])+`</div><div id="list"></div><div id="qr"></div><script>var I18N=`+string(i18nJSON)+`;var curLoc=`+strconv.Quote(loc)+`;var slug=`+strconv.Quote(src.Slug)+`;var key='ws_rev_'+slug;function T(k){var d=I18N[curLoc]||I18N.en;return (d&&d[k])||I18N.en[k]||k;}function esc(v){return String(v==null?'':v).replace(/&/g,'&amp;').replace(/</g,'&lt;').replace(/>/g,'&gt;');}function draw(d){var cnt=(d&&Number(d.total_count))||0;if(cnt<=0){document.getElementById('avg').textContent=T('empty');document.getElementById('list').innerHTML='';if(d&&d.qr_svg){document.getElementById('qr').innerHTML=d.qr_svg;}return;}document.getElementById('avg').textContent=T('rating')+': '+Number(d.average_rating||0).toFixed(1)+' ('+cnt+')';document.getElementById('list').innerHTML=(d.reviews||[]).map(function(x){return'<div class="card"><div class="stars">'+('★'.repeat(x.rating||5))+' · '+esc(x.author_name)+'</div><p>'+esc(x.comment)+'</p></div>';}).join('');if(d.qr_svg){document.getElementById('qr').innerHTML=d.qr_svg;}}fetch('/api/v1/public/ops/reviews/'+encodeURIComponent(slug)+'/data').then(function(r){return r.json()}).then(function(d){localStorage.setItem(key,JSON.stringify(d));draw(d);}).catch(function(){try{draw(JSON.parse(localStorage.getItem(key)||'{}'));}catch(e){}});</script></body></html>`)
}
