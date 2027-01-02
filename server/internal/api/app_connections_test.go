package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/whysignage/whysignage-core/server/internal/appfeeds"
	"github.com/whysignage/whysignage-core/server/internal/db"
)

var (
	_ func(*Server, *http.ServeMux)              = (*Server).registerAppConnections
	_ func(*Server, context.Context, string) int = (*Server).syncDueApps
)

type fakeAppConnRepo struct {
	mu           sync.Mutex
	integrations map[string]db.IntegrationRecord
	playlists    map[string]db.Playlist
	sources      map[string]db.DataBoundSourceRecord
	nextPlID     int
	nextSrcID    int

	saveIntegrationErr error
	updateCacheErr     error
	lastStatusErrs     map[string]string
}

func newFakeAppConnRepo() *fakeAppConnRepo {
	return &fakeAppConnRepo{
		integrations:   make(map[string]db.IntegrationRecord),
		playlists:      make(map[string]db.Playlist),
		sources:        make(map[string]db.DataBoundSourceRecord),
		lastStatusErrs: make(map[string]string),
	}
}

func (f *fakeAppConnRepo) SaveIntegration(_ context.Context, rec *db.IntegrationRecord) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.saveIntegrationErr != nil {
		return f.saveIntegrationErr
	}
	cp := *rec
	if rec.Config != nil {
		cp.Config = make(map[string]any, len(rec.Config))
		for k, v := range rec.Config {
			cp.Config[k] = v
		}
	}
	f.integrations[rec.ID] = cp
	return nil
}

func (f *fakeAppConnRepo) GetIntegration(_ context.Context, id string) (*db.IntegrationRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	rec, ok := f.integrations[id]
	if !ok {
		return nil, errors.New("not found")
	}
	cp := rec
	return &cp, nil
}

func (f *fakeAppConnRepo) ListIntegrations(_ context.Context, ws string) ([]db.IntegrationRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]db.IntegrationRecord, 0)
	for _, rec := range f.integrations {
		if rec.WorkspaceID == ws {
			out = append(out, rec)
		}
	}
	return out, nil
}

func (f *fakeAppConnRepo) DeleteIntegration(_ context.Context, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.integrations, id)
	return nil
}

func (f *fakeAppConnRepo) UpdateIntegrationSyncStatus(_ context.Context, id, status, lastErr string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	rec, ok := f.integrations[id]
	if !ok {
		return errors.New("not found")
	}
	rec.LastStatus = status
	rec.LastSyncAt = time.Now().UTC().Format(time.RFC3339)
	f.integrations[id] = rec
	f.lastStatusErrs[id] = lastErr
	return nil
}

func (f *fakeAppConnRepo) SavePlaylist(_ context.Context, p *db.Playlist) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.nextPlID++
	p.ID = "pl-" + strings.Repeat("0", 1) + string(rune('a'+f.nextPlID))
	f.playlists[p.ID] = *p
	return nil
}

func (f *fakeAppConnRepo) GetPlaylist(_ context.Context, id string) (*db.Playlist, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	pl, ok := f.playlists[id]
	if !ok {
		return nil, errors.New("not found")
	}
	cp := pl
	return &cp, nil
}

func (f *fakeAppConnRepo) DeletePlaylist(_ context.Context, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.playlists, id)
	return nil
}

func (f *fakeAppConnRepo) SaveDataBoundSource(_ context.Context, src *db.DataBoundSourceRecord) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.nextSrcID++
	src.ID = "src-" + string(rune('a'+f.nextSrcID))
	f.sources[src.ID] = *src
	return nil
}

func (f *fakeAppConnRepo) DeleteDataBoundSource(_ context.Context, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.sources, id)
	return nil
}

func (f *fakeAppConnRepo) GetDataBoundSource(_ context.Context, id string) (*db.DataBoundSourceRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	src, ok := f.sources[id]
	if !ok {
		return nil, errors.New("not found")
	}
	cp := src
	return &cp, nil
}

func (f *fakeAppConnRepo) UpdateDataBoundCache(_ context.Context, id, rowsJSON, _ string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.updateCacheErr != nil {
		return f.updateCacheErr
	}
	src, ok := f.sources[id]
	if !ok {
		return errors.New("not found")
	}
	src.CachedRowsJSON = rowsJSON
	f.sources[id] = src
	return nil
}

func newTestAppConnOps(repo *fakeAppConnRepo) appConnOps {
	return appConnOps{
		repo: repo,
		encryptSecret: func(ws, scope, raw string) (string, error) {
			return "enc|" + ws + "|" + scope + "|" + raw, nil
		},
		decryptSecret: func(ws, scope, cipher string) string {
			prefix := "enc|" + ws + "|" + scope + "|"
			if !strings.HasPrefix(cipher, prefix) {
				return ""
			}
			return strings.TrimPrefix(cipher, prefix)
		},
		syncFolder: func(_ context.Context, _, _, _, _, _, _ string) (int, error) {
			return 0, nil
		},
		fetchRows: func(_ context.Context, _ *http.Client, _, _, _ string) ([]appfeeds.Row, error) {
			return nil, nil
		},
		notifyTarget: func(_ context.Context, _, _ string) {},
		httpClient:   newAppConnHTTPClient,
		now:          time.Now,
		lockOwner:    repo,
	}
}

func withTestClaims(req *http.Request, ws, userID string) *http.Request {
	ctx := context.WithValue(req.Context(), ctxUserClaims, &UserClaims{
		WorkspaceID: ws,
		UserID:      userID,
	})
	return req.WithContext(ctx)
}

func TestAppConnectionRequestValidation(t *testing.T) {
	ops := newTestAppConnOps(newFakeAppConnRepo())

	invalidBodies := []struct {
		name string
		body string
	}{
		{"missing_token", `{"kind":"drive","name":"Lobby","resource":"folder-1"}`},
		{"missing_resource", `{"kind":"drive","name":"Lobby","token":"tok-test-1"}`},
		{"unsupported_kind", `{"kind":"managed_app","name":"Lobby","resource":"folder-1","token":"tok-test-1"}`},
		{"unknown_kind", `{"kind":"s3","name":"Lobby","resource":"bucket-1","token":"tok-test-1"}`},
		{"url_https", `{"kind":"notion","name":"Board","resource":"https://example.invalid/db","token":"tok-test-1"}`},
		{"url_proto_rel", `{"kind":"notion","name":"Board","resource":"//example.invalid/db","token":"tok-test-1"}`},
		{"url_query", `{"kind":"jira","name":"Sprint","resource":"PROJ?expand=all","token":"tok-test-1"}`},
		{"path_traversal", `{"kind":"dropbox","name":"Slides","resource":"/slides/../secret","token":"tok-test-1"}`},
		{"client_id_field", `{"kind":"drive","name":"Lobby","resource":"folder-1","token":"tok-test-1","client_id":"abc"}`},
		{"client_id_in_resource", `{"kind":"drive","name":"Lobby","resource":"client_id=abc","token":"tok-test-1"}`},
		{"user_supplied_target", `{"kind":"drive","name":"Lobby","resource":"folder-1","token":"tok-test-1","target":"pl-other"}`},
		{"token_crlf", `{"kind":"stocks","name":"Tickers","resource":"AAPL,MSFT","token":"tok\r\ninject"}`},
	}

	for _, tc := range invalidBodies {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/api/v1/app-connections", strings.NewReader(tc.body))
			req = withTestClaims(req, "ws-1", "u-1")
			rr := httptest.NewRecorder()
			ops.handleCreate(rr, req)
			if rr.Code != http.StatusBadRequest {
				t.Fatalf("expected 400 for %s, got %d (%s)", tc.name, rr.Code, rr.Body.String())
			}
		})
	}

	validResources := []string{
		"1BxiMVs0XRA5nFMdKvBdBZjgmUUqptlbs74OgvE2upms",
		"/Marketing/Lobby Slides",
		"urn:li:organization:12345",
		"team@group.calendar.google.com",
		"AAPL,MSFT",
		"ws-1/report-2",
	}
	for _, res := range validResources {
		if _, ok := validateAppResource(res); !ok {
			t.Fatalf("expected valid resource %q to pass", res)
		}
	}
}

func TestAppConnectionSecretScopeCanonicalBinding(t *testing.T) {
	a := appConnectionSecretScope("ws-1", "id-1", "drive", "res:a", "t-1")
	b := appConnectionSecretScope("ws-1", "id-1", "drive", "res:a", "t-1")
	if a != b {
		t.Fatalf("scope not deterministic: %q != %q", a, b)
	}
	c := appConnectionSecretScope("ws-1", "id-1", "drive", "res", "a:t-1")
	if a == c {
		t.Fatalf("scope collision across field boundary: %q", a)
	}
	if a == appConnectionSecretScope("ws-2", "id-1", "drive", "res:a", "t-1") {
		t.Fatal("scope must bind workspace")
	}
	if a == appConnectionSecretScope("ws-1", "id-2", "drive", "res:a", "t-1") {
		t.Fatal("scope must bind generated id")
	}
	if a == appConnectionSecretScope("ws-1", "id-1", "dropbox", "res:a", "t-1") {
		t.Fatal("scope must bind kind")
	}
}

func TestAppConnectionCreateListRollbackAndDelete(t *testing.T) {
	repo := newFakeAppConnRepo()
	ops := newTestAppConnOps(repo)

	body := `{"kind":"drive","name":"Lobby Media","resource":"folder-123","token":"dummy-token-value"}`
	req := httptest.NewRequest(http.MethodPost, "/api/v1/app-connections", strings.NewReader(body))
	req = withTestClaims(req, "ws-1", "u-1")
	rr := httptest.NewRecorder()
	ops.handleCreate(rr, req)

	if rr.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d (%s)", rr.Code, rr.Body.String())
	}
	if strings.Contains(rr.Body.String(), "dummy-token-value") || strings.Contains(rr.Body.String(), `"token"`) {
		t.Fatalf("response leaked secret material: %s", rr.Body.String())
	}

	var created appConnectionResponse
	if err := json.Unmarshal(rr.Body.Bytes(), &created); err != nil {
		t.Fatalf("unmarshal response: %v", err)
	}
	if created.ID == "" || created.Kind != "drive" || created.Target == "" || created.Resource != "folder-123" {
		t.Fatalf("unexpected create response: %+v", created)
	}
	if _, ok := repo.playlists[created.Target]; !ok {
		t.Fatalf("expected dedicated playlist %q to be created", created.Target)
	}

	// List must include only ws-1 managed_app entries and hide secrets.
	repo.integrations["other-ws"] = db.IntegrationRecord{ID: "other-ws", WorkspaceID: "ws-2", Kind: managedAppIntegrationKind, Name: "Other", Enabled: true}
	repo.integrations["other-kind"] = db.IntegrationRecord{ID: "other-kind", WorkspaceID: "ws-1", Kind: "webhook", Name: "Hook", Enabled: true}

	listReq := withTestClaims(httptest.NewRequest(http.MethodGet, "/api/v1/app-connections", nil), "ws-1", "u-1")
	listRR := httptest.NewRecorder()
	ops.handleList(listRR, listReq)
	if listRR.Code != http.StatusOK {
		t.Fatalf("expected 200 list, got %d", listRR.Code)
	}
	var items []appConnectionResponse
	if err := json.Unmarshal(listRR.Body.Bytes(), &items); err != nil {
		t.Fatalf("unmarshal list: %v", err)
	}
	if len(items) != 1 || items[0].ID != created.ID {
		t.Fatalf("unexpected list items: %+v", items)
	}

	// Delete stops sync only and retains the playlist asset.
	delReq := withTestClaims(httptest.NewRequest(http.MethodDelete, "/api/v1/app-connections/"+created.ID, nil), "ws-1", "u-1")
	delReq.SetPathValue("id", created.ID)
	delRR := httptest.NewRecorder()
	ops.handleDelete(delRR, delReq)
	if delRR.Code != http.StatusOK {
		t.Fatalf("expected 200 delete, got %d", delRR.Code)
	}
	if _, exists := repo.integrations[created.ID]; exists {
		t.Fatal("expected integration to be deleted")
	}
	if _, retained := repo.playlists[created.Target]; !retained {
		t.Fatal("expected playlist asset to be retained after delete")
	}

	// Rollback when SaveIntegration fails for non-folder data source.
	repo.saveIntegrationErr = errors.New("db write error")
	failReq := httptest.NewRequest(http.MethodPost, "/api/v1/app-connections", strings.NewReader(`{"kind":"notion","name":"KPIs","resource":"db-99","token":"dummy-token-2"}`))
	failReq = withTestClaims(failReq, "ws-1", "u-1")
	failRR := httptest.NewRecorder()
	ops.handleCreate(failRR, failReq)
	if failRR.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500 on save failure, got %d", failRR.Code)
	}
	if len(repo.sources) != 0 {
		t.Fatalf("expected allocated data source rollback, found %d", len(repo.sources))
	}
}

func TestAppConnectionSyncFeedFolderOwnershipAndOverlap(t *testing.T) {
	repo := newFakeAppConnRepo()
	ops := newTestAppConnOps(repo)

	var notifiedTargets []string
	ops.notifyTarget = func(_ context.Context, _, targetID string) {
		notifiedTargets = append(notifiedTargets, targetID)
	}
	ops.fetchRows = func(_ context.Context, client *http.Client, kind, token, resource string) ([]appfeeds.Row, error) {
		if client == nil || client.Timeout <= 0 {
			t.Error("expected http client with timeout")
		}
		if kind != "stocks" || token != "dummy-feed-token" || resource != "AAPL,MSFT" {
			return nil, errors.New("unexpected fetch args")
		}
		return []appfeeds.Row{
			{Title: "AAPL", Body: "190.00", Date: "2026-01-02"},
			{Title: "MSFT", Body: "410.00", Date: "2026-01-02"},
		}, nil
	}

	createReq := httptest.NewRequest(http.MethodPost, "/api/v1/app-connections", strings.NewReader(`{"kind":"stocks","name":"Market","resource":"AAPL,MSFT","token":"dummy-feed-token"}`))
	createReq = withTestClaims(createReq, "ws-1", "u-1")
	createRR := httptest.NewRecorder()
	ops.handleCreate(createRR, createReq)
	if createRR.Code != http.StatusCreated {
		t.Fatalf("create failed: %d %s", createRR.Code, createRR.Body.String())
	}
	var created appConnectionResponse
	_ = json.Unmarshal(createRR.Body.Bytes(), &created)

	syncReq := withTestClaims(httptest.NewRequest(http.MethodPost, "/api/v1/app-connections/"+created.ID+"/sync", nil), "ws-1", "u-1")
	syncReq.SetPathValue("id", created.ID)
	syncRR := httptest.NewRecorder()
	ops.handleSync(syncRR, syncReq)
	if syncRR.Code != http.StatusOK {
		t.Fatalf("expected 200 sync, got %d (%s)", syncRR.Code, syncRR.Body.String())
	}
	var syncResp map[string]int
	_ = json.Unmarshal(syncRR.Body.Bytes(), &syncResp)
	if syncResp["count"] != 2 {
		t.Fatalf("expected count 2, got %d", syncResp["count"])
	}

	src := repo.sources[created.Target]
	var cached []map[string]string
	if err := json.Unmarshal([]byte(src.CachedRowsJSON), &cached); err != nil {
		t.Fatalf("unmarshal cache: %v", err)
	}
	if len(cached) != 2 || cached[0]["title"] != "AAPL" || cached[0]["body"] != "190.00" || cached[0]["date"] != "2026-01-02" {
		t.Fatalf("unexpected cached rows: %+v", cached)
	}
	if len(notifiedTargets) != 1 || notifiedTargets[0] != created.Target {
		t.Fatalf("expected device notification for %s, got %+v", created.Target, notifiedTargets)
	}

	// Overlapping sync for same id is rejected.
	lockKey := appConnSyncLockKey{owner: ops.lockOwner, id: created.ID}
	appConnSyncLocks.Store(lockKey, struct{}{})
	overlapReq := withTestClaims(httptest.NewRequest(http.MethodPost, "/api/v1/app-connections/"+created.ID+"/sync", nil), "ws-1", "u-1")
	overlapReq.SetPathValue("id", created.ID)
	overlapRR := httptest.NewRecorder()
	ops.handleSync(overlapRR, overlapReq)
	appConnSyncLocks.Delete(lockKey)
	if overlapRR.Code != http.StatusConflict {
		t.Fatalf("expected 409 on overlapping sync, got %d", overlapRR.Code)
	}

	// Target ownership mismatch is rejected.
	stolen := repo.sources[created.Target]
	stolen.WorkspaceID = "ws-other"
	repo.sources[created.Target] = stolen

	mismatchReq := withTestClaims(httptest.NewRequest(http.MethodPost, "/api/v1/app-connections/"+created.ID+"/sync", nil), "ws-1", "u-1")
	mismatchReq.SetPathValue("id", created.ID)
	mismatchRR := httptest.NewRecorder()
	ops.handleSync(mismatchRR, mismatchReq)
	if mismatchRR.Code != http.StatusConflict {
		t.Fatalf("expected 409 on target ownership mismatch, got %d", mismatchRR.Code)
	}
}

func TestSyncDueAppsRespectsIntervalAndErrors(t *testing.T) {
	repo := newFakeAppConnRepo()
	ops := newTestAppConnOps(repo)

	fixedNow := time.Date(2027, 1, 2, 16, 0, 0, 0, time.UTC)
	ops.now = func() time.Time { return fixedNow }

	var syncedResources []string
	var mu sync.Mutex
	ops.syncFolder = func(_ context.Context, _, _, _, resource, _, _ string) (int, error) {
		mu.Lock()
		syncedResources = append(syncedResources, resource)
		mu.Unlock()
		if resource == "broken-folder" {
			return 0, errors.New("upstream 500 with sensitive-detail")
		}
		return 3, nil
	}

	createFolder := func(name, resource, lastSync string, enabled bool) string {
		body, _ := json.Marshal(createAppConnectionRequest{
			Kind:     "drive",
			Name:     name,
			Resource: resource,
			Token:    "dummy-folder-token",
		})
		req := withTestClaims(httptest.NewRequest(http.MethodPost, "/api/v1/app-connections", bytes.NewReader(body)), "ws-1", "u-1")
		rr := httptest.NewRecorder()
		ops.handleCreate(rr, req)
		var resp appConnectionResponse
		_ = json.Unmarshal(rr.Body.Bytes(), &resp)
		rec := repo.integrations[resp.ID]
		rec.LastSyncAt = lastSync
		rec.Enabled = enabled
		repo.integrations[resp.ID] = rec
		return resp.ID
	}

	createFolder("Due Never", "due-never", "", true)
	createFolder("Due Old", "due-old", fixedNow.Add(-45*time.Minute).Format(time.RFC3339), true)
	createFolder("Fresh", "fresh-recent", fixedNow.Add(-10*time.Minute).Format(time.RFC3339), true)
	createFolder("Disabled", "disabled-old", fixedNow.Add(-60*time.Minute).Format(time.RFC3339), false)
	brokenID := createFolder("Broken", "broken-folder", "", true)

	got := ops.syncDue(context.Background(), "ws-1")
	if got != 2 {
		t.Fatalf("expected 2 successful due syncs, got %d (synced=%v)", got, syncedResources)
	}
	if strings.Contains(repo.lastStatusErrs[brokenID], "sensitive-detail") {
		t.Fatalf("expected generic error stored for failed sync, got %q", repo.lastStatusErrs[brokenID])
	}
}

func TestBuildAppFeedCacheLimitsCountAndSize(t *testing.T) {
	rows := make([]appfeeds.Row, maxAppFeedRows+25)
	for i := range rows {
		rows[i] = appfeeds.Row{Title: "Item", Body: strings.Repeat("x", 100), Date: "2026-01-02"}
	}
	raw, count, err := buildAppFeedCache(rows)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if count > maxAppFeedRows || len(raw) > maxAppFeedCacheBytes {
		t.Fatalf("limits exceeded: count=%d bytes=%d", count, len(raw))
	}
}
