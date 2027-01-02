package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/whysignage/whysignage-core/server/internal/appfeeds"
	"github.com/whysignage/whysignage-core/server/internal/db"
)

func newAppImportTestRequest(t *testing.T, method string, payload any, workspaceID string) *http.Request {
	t.Helper()
	var body bytes.Buffer
	if payload != nil {
		if raw, ok := payload.(string); ok {
			body.WriteString(raw)
		} else if err := json.NewEncoder(&body).Encode(payload); err != nil {
			t.Fatalf("encode request: %v", err)
		}
	}
	req := httptest.NewRequest(method, "/api/v1/app-import", &body)
	req.Header.Set("Content-Type", "application/json")
	if workspaceID != "" {
		ctx := context.WithValue(req.Context(), ctxUserClaims, &UserClaims{WorkspaceID: workspaceID})
		req = req.WithContext(ctx)
	}
	return req
}

func TestRegisterAppImportsRoute(t *testing.T) {
	var _ func(*Server, *http.ServeMux) = (*Server).registerAppImports
	mux := http.NewServeMux()
	(&Server{}).registerAppImports(mux)
	_, pattern := mux.Handler(httptest.NewRequest(http.MethodPost, "/api/v1/app-import", nil))
	if pattern != "/api/v1/app-import" {
		t.Fatalf("expected /api/v1/app-import route, got %q", pattern)
	}
}

func TestHandleAppImportQuotesPreviewDefaultAndConfirm(t *testing.T) {
	csvText := "symbol,price,date\nACME,142.50,2026-01-15\nGLOBEX,88.10,2026-01-16\n"

	for _, tc := range []struct {
		name    string
		dryRun  bool
		confirm bool
	}{
		{name: "dry_run_preview", dryRun: true, confirm: false},
		{name: "default_no_confirm", dryRun: false, confirm: false},
		{name: "dry_run_overrides_confirm", dryRun: true, confirm: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			saved := false
			saver := func(context.Context, *db.DataBoundSourceRecord) error {
				saved = true
				return nil
			}
			req := newAppImportTestRequest(t, http.MethodPost, appImportRequest{
				Kind:    "quotes",
				Name:    "Watchlist",
				Text:    csvText,
				DryRun:  tc.dryRun,
				Confirm: tc.confirm,
			}, "ws-1")
			rec := httptest.NewRecorder()
			handleAppImportWithSaver(rec, req, saver)

			if rec.Code != http.StatusOK {
				t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
			}
			if saved {
				t.Fatalf("expected no save when dry_run=%v confirm=%v", tc.dryRun, tc.confirm)
			}
			var out map[string]any
			if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
				t.Fatalf("decode response: %v", err)
			}
			if _, hasMedia := out["media"]; hasMedia {
				t.Fatalf("did not expect media field on quotes preview")
			}
			if int(out["count"].(float64)) != 2 {
				t.Fatalf("expected count 2, got %v", out["count"])
			}
		})
	}

	var stored *db.DataBoundSourceRecord
	saver := func(_ context.Context, r *db.DataBoundSourceRecord) error {
		stored = r
		return nil
	}
	req := newAppImportTestRequest(t, http.MethodPost, appImportRequest{
		Kind:    "quotes",
		Name:    "Daily Quotes",
		Text:    csvText,
		DryRun:  false,
		Confirm: true,
	}, "ws-42")
	rec := httptest.NewRecorder()
	handleAppImportWithSaver(rec, req, saver)

	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", rec.Code, rec.Body.String())
	}
	if stored == nil {
		t.Fatalf("expected record to be saved")
	}
	if stored.WorkspaceID != "ws-42" || stored.Kind != "manual" || stored.Name != "Daily Quotes" {
		t.Fatalf("unexpected saved record metadata: %+v", stored)
	}
	if stored.ID == "" || stored.CachedRowsJSON == "" {
		t.Fatalf("expected generated ID and cached rows JSON")
	}
	var saveResp appImportSaveResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &saveResp); err != nil {
		t.Fatalf("decode save response: %v", err)
	}
	if saveResp.ID != stored.ID || saveResp.Count != 2 {
		t.Fatalf("unexpected save response: %+v", saveResp)
	}
}

func TestHandleAppImportQuotesRequiresCSVHeader(t *testing.T) {
	badInputs := []string{
		"ticker,value,when\nACME,10,2026-01-01\n",
		"ACME,10,2026-01-01\n",
		"symbol,price\nACME,10\n",
	}
	for _, text := range badInputs {
		req := newAppImportTestRequest(t, http.MethodPost, appImportRequest{
			Kind:   "quotes",
			Name:   "Bad CSV",
			Text:   text,
			DryRun: true,
		}, "ws-1")
		rec := httptest.NewRecorder()
		handleAppImportWithSaver(rec, req, nil)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 for %q, got %d", text, rec.Code)
		}
	}
}

func TestHandleAppImportMRSSPreviewAndSave(t *testing.T) {
	mrssXML := `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0" xmlns:media="http://search.yahoo.com/mrss/">
  <channel>
    <title>Lobby Signage</title>
    <item>
      <title>Welcome Loop</title>
      <media:content url="https://cdn.example.com/welcome.mp4" type="video/mp4" duration="15" />
    </item>
    <item>
      <title>Insecure Item</title>
      <media:content url="http://insecure.example.com/spot.mp4" type="video/mp4" duration="20" />
    </item>
  </channel>
</rss>`

	req := newAppImportTestRequest(t, http.MethodPost, appImportRequest{
		Kind:   "mrss",
		Name:   "Lobby Feed",
		Text:   mrssXML,
		DryRun: true,
	}, "ws-9")
	rec := httptest.NewRecorder()
	handleAppImportWithSaver(rec, req, nil)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var preview struct {
		Rows  []appImportRow   `json:"rows"`
		Count int              `json:"count"`
		Media []appImportMedia `json:"media"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &preview); err != nil {
		t.Fatalf("decode mrss preview: %v", err)
	}
	if preview.Count < 1 || len(preview.Rows) != preview.Count {
		t.Fatalf("unexpected mrss rows: %+v", preview)
	}
	if len(preview.Media) != 1 || preview.Media[0].URL != "https://cdn.example.com/welcome.mp4" {
		t.Fatalf("expected only validated HTTPS media, got %+v", preview.Media)
	}
	if preview.Rows[0].Title != "Welcome Loop" || preview.Rows[0].Body != "https://cdn.example.com/welcome.mp4" || preview.Rows[0].Date != "15" {
		t.Fatalf("unexpected mapped mrss row: %+v", preview.Rows[0])
	}

	var saved *db.DataBoundSourceRecord
	saveReq := newAppImportTestRequest(t, http.MethodPost, appImportRequest{
		Kind:    "mrss",
		Name:    "Lobby Feed",
		Text:    mrssXML,
		DryRun:  false,
		Confirm: true,
	}, "ws-9")
	saveRec := httptest.NewRecorder()
	handleAppImportWithSaver(saveRec, saveReq, func(_ context.Context, r *db.DataBoundSourceRecord) error {
		saved = r
		return nil
	})
	if saveRec.Code != http.StatusCreated || saved == nil || saved.Kind != "manual" {
		t.Fatalf("expected 201 manual save, got %d saved=%+v", saveRec.Code, saved)
	}
}

func TestMapMRSSImportValidatesHTTPSOnly(t *testing.T) {
	entries := []appfeeds.MediaEntry{
		{Title: "Valid", URL: "HTTPS://media.example.org/a.mp4", MIME: "video/mp4", Seconds: 12},
		{Title: "HTTP", URL: "http://media.example.org/b.mp4", MIME: "video/mp4", Seconds: 10},
		{Title: "JS", URL: "javascript:alert(1)", MIME: "text/html", Seconds: -5},
		{Title: "Creds", URL: "https://user:pass@media.example.org/c.mp4", MIME: "video/mp4", Seconds: 8},
	}
	rows, media := mapMRSSImport(entries)
	if len(rows) != 4 || rows[2].Date != "0" {
		t.Fatalf("unexpected mapped rows: %+v", rows)
	}
	if len(media) != 1 || media[0].URL != "https://media.example.org/a.mp4" || media[0].Seconds != 12 {
		t.Fatalf("expected single validated https media item, got %+v", media)
	}
}

func TestHandleAppImportErrorsAndLimits(t *testing.T) {
	t.Run("method_not_allowed", func(t *testing.T) {
		rec := httptest.NewRecorder()
		handleAppImportWithSaver(rec, newAppImportTestRequest(t, http.MethodGet, nil, "ws-1"), nil)
		if rec.Code != http.StatusMethodNotAllowed {
			t.Fatalf("expected 405, got %d", rec.Code)
		}
	})

	t.Run("unauthorized", func(t *testing.T) {
		rec := httptest.NewRecorder()
		handleAppImportWithSaver(rec, newAppImportTestRequest(t, http.MethodPost, appImportRequest{Kind: "quotes", Text: "symbol,price,date\nA,1,2026-01-01"}, ""), nil)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("expected 401, got %d", rec.Code)
		}
	})

	t.Run("oversize_2mib", func(t *testing.T) {
		huge := `{"kind":"quotes","name":"Big","text":"` + strings.Repeat("a", maxAppImportBytes+1024) + `","dry_run":true}`
		rec := httptest.NewRecorder()
		handleAppImportWithSaver(rec, newAppImportTestRequest(t, http.MethodPost, huge, "ws-1"), nil)
		if rec.Code != http.StatusRequestEntityTooLarge {
			t.Fatalf("expected 413, got %d", rec.Code)
		}
	})

	t.Run("save_error", func(t *testing.T) {
		rec := httptest.NewRecorder()
		req := newAppImportTestRequest(t, http.MethodPost, appImportRequest{
			Kind:    "quotes",
			Name:    "Quotes",
			Text:    "symbol,price,date\nACME,10,2026-01-01\n",
			Confirm: true,
		}, "ws-1")
		handleAppImportWithSaver(rec, req, func(context.Context, *db.DataBoundSourceRecord) error {
			return errors.New("disk full")
		})
		if rec.Code != http.StatusInternalServerError {
			t.Fatalf("expected 500, got %d", rec.Code)
		}
	})
}
