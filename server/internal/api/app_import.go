package api

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/whysignage/whysignage-core/server/internal/appfeeds"
	"github.com/whysignage/whysignage-core/server/internal/db"
)

const (
	maxAppImportBytes   = 2 << 20
	maxAppImportNameLen = 200
)

type appImportRequest struct {
	Kind    string `json:"kind"`
	Name    string `json:"name"`
	Text    string `json:"text"`
	DryRun  bool   `json:"dry_run"`
	Confirm bool   `json:"confirm"`
}

type appImportRow struct {
	Title string `json:"title"`
	Body  string `json:"body"`
	Date  string `json:"date"`
}

type appImportMedia struct {
	URL     string `json:"url"`
	MIME    string `json:"mime"`
	Seconds int    `json:"seconds"`
	Title   string `json:"title"`
}

type appImportPreviewResponse struct {
	Rows  []appImportRow    `json:"rows"`
	Count int               `json:"count"`
	Media *[]appImportMedia `json:"media,omitempty"`
}

type appImportSaveResponse struct {
	ID    string `json:"id"`
	Count int    `json:"count"`
}

type appImportSaveFunc func(context.Context, *db.DataBoundSourceRecord) error

func (s *Server) registerAppImports(mux *http.ServeMux) {
	mux.HandleFunc("/api/v1/app-import", s.requireAppConnectionPermissions(s.handleAppImport))
}

func (s *Server) handleAppImport(w http.ResponseWriter, r *http.Request) {
	handleAppImportWithSaver(w, r, s.repo.SaveDataBoundSource)
}

func handleAppImportWithSaver(w http.ResponseWriter, r *http.Request, save appImportSaveFunc) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	claims, ok := r.Context().Value(ctxUserClaims).(*UserClaims)
	if !ok || claims == nil || strings.TrimSpace(claims.WorkspaceID) == "" {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxAppImportBytes))
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeError(w, http.StatusRequestEntityTooLarge, "request body exceeds 2 MiB limit")
			return
		}
		writeError(w, http.StatusBadRequest, "failed to read request body")
		return
	}
	if len(bytes.TrimSpace(body)) == 0 {
		writeError(w, http.StatusBadRequest, "request body is required")
		return
	}

	var req appImportRequest
	dec := json.NewDecoder(bytes.NewReader(body))
	if err := dec.Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		writeError(w, http.StatusBadRequest, "invalid json payload")
		return
	}

	kind := strings.ToLower(strings.TrimSpace(req.Kind))
	name := strings.TrimSpace(req.Name)
	text := strings.TrimLeft(strings.TrimPrefix(req.Text, "\uFEFF"), "\r\n")
	if strings.TrimSpace(text) == "" {
		writeError(w, http.StatusBadRequest, "text is required")
		return
	}

	shouldSave := req.Confirm && !req.DryRun
	if shouldSave {
		if name == "" {
			writeError(w, http.StatusBadRequest, "name is required")
			return
		}
		if utf8.RuneCountInString(name) > maxAppImportNameLen {
			writeError(w, http.StatusBadRequest, "name is too long")
			return
		}
	}

	var (
		rows  []appfeeds.Row
		media []appImportMedia
	)

	switch kind {
	case "quotes":
		if err := validateQuotesCSVHeader(text); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		rows, err = appfeeds.ParseQuotes(strings.NewReader(text))
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid quotes csv")
			return
		}
		if len(rows) == 0 {
			writeError(w, http.StatusBadRequest, "no quote rows found")
			return
		}
	case "mrss":
		entries, parseErr := appfeeds.ParseMRSS(strings.NewReader(text))
		if parseErr != nil {
			writeError(w, http.StatusBadRequest, "invalid mrss xml")
			return
		}
		if len(entries) == 0 {
			writeError(w, http.StatusBadRequest, "no mrss entries found")
			return
		}
		rows, media = mapMRSSImport(entries)
	default:
		writeError(w, http.StatusBadRequest, "kind must be mrss or quotes")
		return
	}

	if !shouldSave {
		resp := appImportPreviewResponse{
			Rows:  toImportRows(rows),
			Count: len(rows),
		}
		if kind == "mrss" {
			resp.Media = &media
		}
		writeJSON(w, http.StatusOK, resp)
		return
	}

	if save == nil {
		writeError(w, http.StatusInternalServerError, "storage unavailable")
		return
	}

	cachedJSON, count, err := buildAppFeedCache(rows)
	if err != nil {
		writeError(w, http.StatusBadRequest, "failed to build feed cache")
		return
	}

	id, err := newAppImportID()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to generate source id")
		return
	}

	rec := &db.DataBoundSourceRecord{
		WorkspaceID:    claims.WorkspaceID,
		ID:             id,
		Name:           name,
		Kind:           "manual",
		CachedRowsJSON: cachedJSON,
	}
	if err := save(r.Context(), rec); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to save data source")
		return
	}

	writeJSON(w, http.StatusCreated, appImportSaveResponse{
		ID:    id,
		Count: count,
	})
}

func validateQuotesCSVHeader(raw string) error {
	r := csv.NewReader(strings.NewReader(raw))
	r.FieldsPerRecord = -1
	hdr, err := r.Read()
	if err != nil || len(hdr) < 3 {
		return errors.New("csv requires header symbol,price,date")
	}
	if strings.ToLower(strings.TrimSpace(hdr[0])) != "symbol" ||
		strings.ToLower(strings.TrimSpace(hdr[1])) != "price" ||
		strings.ToLower(strings.TrimSpace(hdr[2])) != "date" {
		return errors.New("csv requires header symbol,price,date")
	}
	return nil
}

func mapMRSSImport(entries []appfeeds.MediaEntry) ([]appfeeds.Row, []appImportMedia) {
	rows := make([]appfeeds.Row, 0, len(entries))
	media := make([]appImportMedia, 0, len(entries))
	for _, entry := range entries {
		sec := entry.Seconds
		if sec < 0 {
			sec = 0
		}
		title := strings.TrimSpace(entry.Title)
		rawURL := strings.TrimSpace(entry.URL)
		rows = append(rows, appfeeds.Row{
			Title: title,
			Body:  rawURL,
			Date:  strconv.Itoa(sec),
		})
		if safeURL, ok := validateHTTPSURL(rawURL); ok {
			media = append(media, appImportMedia{
				URL:     safeURL,
				MIME:    strings.TrimSpace(entry.MIME),
				Seconds: sec,
				Title:   title,
			})
		}
	}
	return rows, media
}

func validateHTTPSURL(raw string) (string, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || strings.ContainsAny(trimmed, " \t\r\n") {
		return "", false
	}
	u, err := url.Parse(trimmed)
	if err != nil || !strings.EqualFold(u.Scheme, "https") {
		return "", false
	}
	if u.User != nil || u.Hostname() == "" {
		return "", false
	}
	u.Scheme = "https"
	return u.String(), true
}

func toImportRows(rows []appfeeds.Row) []appImportRow {
	out := make([]appImportRow, 0, len(rows))
	for _, row := range rows {
		out = append(out, appImportRow{
			Title: row.Title,
			Body:  row.Body,
			Date:  row.Date,
		})
	}
	return out
}

func newAppImportID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16]), nil
}
