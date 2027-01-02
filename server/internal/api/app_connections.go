package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/whysignage/whysignage-core/server/internal/appfeeds"
	"github.com/whysignage/whysignage-core/server/internal/db"
	"github.com/whysignage/whysignage-core/server/internal/rbac"
)

const (
	managedAppIntegrationKind     = "managed_app"
	appConnSyncInterval           = 30 * time.Minute
	appConnSingleSyncTimeout      = 25 * time.Second
	appConnHTTPTimeout            = 20 * time.Second
	appConnBatchSyncTimeout       = 60 * time.Second
	appConnCleanupTimeout         = 5 * time.Second
	appConnStatusTimeout          = 5 * time.Second
	appConnBatchConcurrency       = 1
	maxAppSyncPerBatch            = 16
	maxAppConnectionsPerWorkspace = 50
	maxAppConnRequestBodyBytes    = 64 << 10
	maxAppConnNameRunes           = 120
	maxAppConnResourceRunes       = 256
	maxAppConnTokenBytes          = 8192
	maxAppConnIDLen               = 128
	maxAppFeedRows                = 200
	maxAppFeedFieldRunes          = 2000
	maxAppFeedDateRunes           = 128
	maxAppFeedCacheBytes          = 256 << 10
)

var appConnKindIsFolder = map[string]bool{
	"drive":      true,
	"onedrive":   true,
	"dropbox":    true,
	"instagram":  false,
	"facebook":   false,
	"linkedin":   false,
	"tiktok":     false,
	"monday":     false,
	"notion":     false,
	"salesforce": false,
	"jira":       false,
	"sharepoint": false,
	"excel":      false,
	"outlook":    false,
	"gcalendar":  false,
	"powerbi":    false,
	"tableau":    false,
	"stocks":     false,
}

var (
	errAppConnNotFound          = errors.New("app connection not found")
	errAppConnDisabled          = errors.New("app connection disabled")
	errAppConnInProgress        = errors.New("app connection sync in progress")
	errAppConnTargetUnavailable = errors.New("app connection target unavailable")
	errAppConnTimedOut          = errors.New("app connection sync timed out")
	errAppConnSyncFailed        = errors.New("app connection sync failed")
)

type appConnSyncLockKey struct {
	owner any
	id    string
}

var appConnSyncLocks sync.Map

type appConnRepo interface {
	SaveIntegration(ctx context.Context, rec *db.IntegrationRecord) error
	GetIntegration(ctx context.Context, id string) (*db.IntegrationRecord, error)
	ListIntegrations(ctx context.Context, workspaceID string) ([]db.IntegrationRecord, error)
	DeleteIntegration(ctx context.Context, id string) error
	UpdateIntegrationSyncStatus(ctx context.Context, id, status, lastErr string) error
	SavePlaylist(ctx context.Context, p *db.Playlist) error
	DeletePlaylist(ctx context.Context, id string) error
	SaveDataBoundSource(ctx context.Context, src *db.DataBoundSourceRecord) error
	DeleteDataBoundSource(ctx context.Context, id string) error
	GetDataBoundSource(ctx context.Context, id string) (*db.DataBoundSourceRecord, error)
	UpdateDataBoundCache(ctx context.Context, id, rowsJSON, lastErr string) error
}

type appConnPlaylistGetter interface {
	GetPlaylist(ctx context.Context, id string) (*db.Playlist, error)
}

type appConnOps struct {
	repo          appConnRepo
	encryptSecret func(ws, scope, raw string) (string, error)
	decryptSecret func(ws, scope, cipher string) string
	syncFolder    func(ctx context.Context, ws, kind, token, resource, name, targetID string) (int, error)
	fetchRows     func(ctx context.Context, client *http.Client, kind, token, resource string) ([]appfeeds.Row, error)
	notifyTarget  func(ctx context.Context, ws, targetID string)
	httpClient    func() *http.Client
	now           func() time.Time
	lockOwner     any
}

type createAppConnectionRequest struct {
	Kind     string `json:"kind"`
	Name     string `json:"name"`
	Resource string `json:"resource"`
	Token    string `json:"token"`
}

type appConnectionResponse struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Kind       string `json:"kind"`
	Resource   string `json:"resource"`
	Target     string `json:"target"`
	LastStatus string `json:"last_status"`
	LastSyncAt string `json:"last_sync_at"`
}

func (s *Server) registerAppConnections(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/app-connections", s.requireAppConnectionPermissions(s.handleListAppConnections))
	mux.HandleFunc("POST /api/v1/app-connections", s.requireAppConnectionPermissions(s.handleCreateAppConnection))
	mux.HandleFunc("POST /api/v1/app-connections/{id}/sync", s.requireAppConnectionPermissions(s.handleSyncAppConnection))
	mux.HandleFunc("DELETE /api/v1/app-connections/{id}", s.requireAppConnectionPermissions(s.handleDeleteAppConnection))
}

func (s *Server) requireAppConnectionPermissions(next http.HandlerFunc) http.HandlerFunc {
	return s.requirePermission(
		rbac.PermPluginsManage,
		s.requirePermission(
			rbac.PermPlaylistsWrite,
			s.requirePermission(rbac.PermMediaWrite, next),
		),
	)
}

func (s *Server) appConnOps() appConnOps {
	return appConnOps{
		repo:          s.repo,
		encryptSecret: s.encryptAdvSecret,
		decryptSecret: s.decryptAdvSecret,
		syncFolder:    s.syncAppFolder,
		fetchRows:     appfeeds.FetchRows,
		notifyTarget: func(ctx context.Context, ws, targetID string) {
			s.notifyOverrideDevices(ctx, ws, nil, targetID)
		},
		httpClient: newAppConnHTTPClient,
		now:        time.Now,
		lockOwner:  s,
	}
}

func (s *Server) handleListAppConnections(w http.ResponseWriter, r *http.Request) {
	s.appConnOps().handleList(w, r)
}

func (s *Server) handleCreateAppConnection(w http.ResponseWriter, r *http.Request) {
	s.appConnOps().handleCreate(w, r)
}

func (s *Server) handleSyncAppConnection(w http.ResponseWriter, r *http.Request) {
	s.appConnOps().handleSync(w, r)
}

func (s *Server) handleDeleteAppConnection(w http.ResponseWriter, r *http.Request) {
	s.appConnOps().handleDelete(w, r)
}

func (s *Server) syncDueApps(ctx context.Context, ws string) int {
	return s.appConnOps().syncDue(ctx, ws)
}

func (o appConnOps) handleList(w http.ResponseWriter, r *http.Request) {
	claims, ok := appConnClaimsFromRequest(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	if o.repo == nil {
		writeError(w, http.StatusInternalServerError, "service unavailable")
		return
	}
	records, err := o.repo.ListIntegrations(r.Context(), claims.WorkspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list app connections")
		return
	}
	out := make([]appConnectionResponse, 0)
	for _, rec := range records {
		if rec.WorkspaceID != claims.WorkspaceID || rec.Kind != managedAppIntegrationKind {
			continue
		}
		out = append(out, toAppConnectionResponse(rec))
	}
	writeJSON(w, http.StatusOK, out)
}

func (o appConnOps) handleCreate(w http.ResponseWriter, r *http.Request) {
	claims, ok := appConnClaimsFromRequest(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	req, msg, valid := decodeCreateAppConnectionRequest(w, r)
	if !valid {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	if o.repo == nil || o.encryptSecret == nil {
		writeError(w, http.StatusInternalServerError, "service unavailable")
		return
	}

	ctx := r.Context()
	ws := claims.WorkspaceID

	existing, err := o.repo.ListIntegrations(ctx, ws)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to check app connections")
		return
	}
	managedCount := 0
	for _, rec := range existing {
		if rec.WorkspaceID == ws && rec.Kind == managedAppIntegrationKind {
			managedCount++
		}
	}
	if managedCount >= maxAppConnectionsPerWorkspace {
		writeError(w, http.StatusBadRequest, "app connection limit reached")
		return
	}

	id := uuid.NewString()
	isFolder := appConnKindIsFolder[req.Kind]

	var (
		targetID string
		rollback func()
	)
	if isFolder {
		pl := db.Playlist{
			Name:        req.Name,
			WorkspaceID: ws,
		}
		if err := o.repo.SavePlaylist(ctx, &pl); err != nil {
			writeError(w, http.StatusInternalServerError, "failed to allocate playlist")
			return
		}
		targetID = strings.TrimSpace(pl.ID)
		if targetID == "" {
			writeError(w, http.StatusInternalServerError, "failed to allocate playlist")
			return
		}
		rollback = func() {
			cleanCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), appConnCleanupTimeout)
			defer cancel()
			_ = o.repo.DeletePlaylist(cleanCtx, targetID)
		}
	} else {
		src := db.DataBoundSourceRecord{
			Name:           req.Name,
			WorkspaceID:    ws,
			Kind:           "manual",
			CachedRowsJSON: "[]",
		}
		if err := o.repo.SaveDataBoundSource(ctx, &src); err != nil {
			writeError(w, http.StatusInternalServerError, "failed to allocate data source")
			return
		}
		targetID = strings.TrimSpace(src.ID)
		if targetID == "" {
			writeError(w, http.StatusInternalServerError, "failed to allocate data source")
			return
		}
		rollback = func() {
			cleanCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), appConnCleanupTimeout)
			defer cancel()
			_ = o.repo.DeleteDataBoundSource(cleanCtx, targetID)
		}
	}

	scope := appConnectionSecretScope(ws, id, req.Kind, req.Resource, targetID)
	ciphertext, err := o.encryptSecret(ws, scope, req.Token)
	if err != nil || strings.TrimSpace(ciphertext) == "" {
		rollback()
		writeError(w, http.StatusInternalServerError, "failed to protect credentials")
		return
	}

	rec := db.IntegrationRecord{
		ID:          id,
		WorkspaceID: ws,
		Kind:        managedAppIntegrationKind,
		Name:        req.Name,
		Enabled:     true,
		Config: map[string]any{
			"token":    ciphertext,
			"provider": req.Kind,
			"resource": req.Resource,
			"target":   targetID,
		},
	}
	if err := o.repo.SaveIntegration(ctx, &rec); err != nil {
		rollback()
		writeError(w, http.StatusInternalServerError, "failed to save app connection")
		return
	}

	writeJSON(w, http.StatusCreated, toAppConnectionResponse(rec))
}

func (o appConnOps) handleSync(w http.ResponseWriter, r *http.Request) {
	claims, ok := appConnClaimsFromRequest(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	id, ok := parseAppConnID(r.PathValue("id"))
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid app connection id")
		return
	}
	if o.repo == nil {
		writeError(w, http.StatusInternalServerError, "service unavailable")
		return
	}

	rec, err := o.repo.GetIntegration(r.Context(), id)
	if err != nil || rec == nil || rec.WorkspaceID != claims.WorkspaceID || rec.Kind != managedAppIntegrationKind {
		writeError(w, http.StatusNotFound, "app connection not found")
		return
	}

	count, err := o.syncOne(r.Context(), claims.WorkspaceID, rec)
	if err != nil {
		switch {
		case errors.Is(err, errAppConnNotFound):
			writeError(w, http.StatusNotFound, "app connection not found")
		case errors.Is(err, errAppConnDisabled):
			writeError(w, http.StatusConflict, "app connection is disabled")
		case errors.Is(err, errAppConnInProgress):
			writeError(w, http.StatusConflict, "app connection sync already in progress")
		case errors.Is(err, errAppConnTargetUnavailable):
			writeError(w, http.StatusConflict, "app connection target unavailable")
		case errors.Is(err, errAppConnTimedOut):
			writeError(w, http.StatusGatewayTimeout, "app connection sync timed out")
		default:
			writeError(w, http.StatusBadGateway, "app connection sync failed")
		}
		return
	}

	writeJSON(w, http.StatusOK, map[string]int{"count": count})
}

func (o appConnOps) handleDelete(w http.ResponseWriter, r *http.Request) {
	claims, ok := appConnClaimsFromRequest(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	id, ok := parseAppConnID(r.PathValue("id"))
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid app connection id")
		return
	}
	if o.repo == nil {
		writeError(w, http.StatusInternalServerError, "service unavailable")
		return
	}

	rec, err := o.repo.GetIntegration(r.Context(), id)
	if err != nil || rec == nil || rec.WorkspaceID != claims.WorkspaceID || rec.Kind != managedAppIntegrationKind {
		writeError(w, http.StatusNotFound, "app connection not found")
		return
	}
	key := appConnSyncLockKey{owner: o.lockOwner, id: rec.ID}
	if _, busy := appConnSyncLocks.LoadOrStore(key, struct{}{}); busy {
		writeError(w, http.StatusConflict, "sync in progress")
		return
	}
	defer appConnSyncLocks.Delete(key)
	if err := o.repo.DeleteIntegration(r.Context(), rec.ID); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to delete app connection")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true, "id": rec.ID})
}

func (o appConnOps) syncDue(ctx context.Context, ws string) int {
	ws = strings.TrimSpace(ws)
	if ws == "" || ctx.Err() != nil || o.repo == nil {
		return 0
	}

	batchCtx, cancel := context.WithTimeout(ctx, appConnBatchSyncTimeout)
	defer cancel()

	records, err := o.repo.ListIntegrations(batchCtx, ws)
	if err != nil {
		return 0
	}

	nowFn := o.now
	if nowFn == nil {
		nowFn = time.Now
	}
	now := nowFn()

	due := make([]db.IntegrationRecord, 0, len(records))
	for _, rec := range records {
		if batchCtx.Err() != nil || len(due) >= maxAppSyncPerBatch {
			break
		}
		if rec.WorkspaceID != ws || rec.Kind != managedAppIntegrationKind || !rec.Enabled {
			continue
		}
		if !dueByLastSync(rec.LastSyncAt, appConnSyncInterval, now) {
			continue
		}
		due = append(due, rec)
	}
	if len(due) == 0 {
		return 0
	}

	var (
		synced atomic.Int64
		wg     sync.WaitGroup
		sem    = make(chan struct{}, appConnBatchConcurrency)
	)
batch:
	for i := range due {
		if batchCtx.Err() != nil {
			break
		}
		rec := due[i]
		select {
		case sem <- struct{}{}:
		case <-batchCtx.Done():
			break batch
		}
		if batchCtx.Err() != nil {
			<-sem
			break
		}
		wg.Add(1)
		go func(item db.IntegrationRecord) {
			defer wg.Done()
			defer func() { <-sem }()
			if _, syncErr := o.syncOne(batchCtx, ws, &item); syncErr == nil {
				synced.Add(1)
			}
		}(rec)
	}
	wg.Wait()
	return int(synced.Load())
}

func (o appConnOps) syncOne(ctx context.Context, ws string, rec *db.IntegrationRecord) (int, error) {
	if rec == nil || rec.WorkspaceID != ws || rec.Kind != managedAppIntegrationKind {
		return 0, errAppConnNotFound
	}
	if !rec.Enabled {
		return 0, errAppConnDisabled
	}

	lockKey := appConnSyncLockKey{owner: o.lockOwner, id: rec.ID}
	if _, loaded := appConnSyncLocks.LoadOrStore(lockKey, struct{}{}); loaded {
		return 0, errAppConnInProgress
	}
	defer appConnSyncLocks.Delete(lockKey)
	current, getErr := o.repo.GetIntegration(ctx, rec.ID)
	if getErr != nil || current == nil || current.WorkspaceID != ws || current.Kind != managedAppIntegrationKind || !current.Enabled {
		return 0, errAppConnNotFound
	}
	rec = current

	recordStatus := func(status, lastErr string) {
		statusCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), appConnStatusTimeout)
		defer cancel()
		_ = o.repo.UpdateIntegrationSyncStatus(statusCtx, rec.ID, status, lastErr)
	}

	kind, isFolder, ok := normalizeAppKind(appConfigString(rec.Config, "provider"))
	if !ok {
		recordStatus("error", "invalid configuration")
		return 0, errAppConnSyncFailed
	}
	resource, ok := validateAppResource(appConfigString(rec.Config, "resource"))
	if !ok {
		recordStatus("error", "invalid configuration")
		return 0, errAppConnSyncFailed
	}
	targetID, ok := parseAppConnID(appConfigString(rec.Config, "target"))
	if !ok {
		recordStatus("error", "target unavailable")
		return 0, errAppConnTargetUnavailable
	}
	ciphertext := strings.TrimSpace(appConfigString(rec.Config, "token"))
	if ciphertext == "" || o.decryptSecret == nil {
		recordStatus("error", "credential error")
		return 0, errAppConnSyncFailed
	}

	if !o.verifyTargetOwnership(ctx, ws, isFolder, targetID) {
		recordStatus("error", "target unavailable")
		return 0, errAppConnTargetUnavailable
	}

	scope := appConnectionSecretScope(ws, rec.ID, kind, resource, targetID)
	token := strings.TrimSpace(o.decryptSecret(ws, scope, ciphertext))
	if token == "" {
		recordStatus("error", "credential error")
		return 0, errAppConnSyncFailed
	}

	syncCtx, cancel := context.WithTimeout(ctx, appConnSingleSyncTimeout)
	defer cancel()

	var count int
	if isFolder {
		if o.syncFolder == nil {
			recordStatus("error", "folder sync unavailable")
			return 0, errAppConnSyncFailed
		}
		var err error
		count, err = o.syncFolder(syncCtx, ws, kind, token, resource, rec.Name, targetID)
		if err != nil {
			recordStatus("error", "folder sync failed")
			if errors.Is(err, context.DeadlineExceeded) || errors.Is(syncCtx.Err(), context.DeadlineExceeded) {
				return 0, errAppConnTimedOut
			}
			return 0, errAppConnSyncFailed
		}
	} else {
		if o.fetchRows == nil {
			recordStatus("error", "feed sync unavailable")
			return 0, errAppConnSyncFailed
		}
		clientFn := o.httpClient
		if clientFn == nil {
			clientFn = newAppConnHTTPClient
		}
		rows, err := o.fetchRows(syncCtx, clientFn(), kind, token, resource)
		if err != nil {
			recordStatus("error", "feed sync failed")
			if errors.Is(err, context.DeadlineExceeded) || errors.Is(syncCtx.Err(), context.DeadlineExceeded) {
				return 0, errAppConnTimedOut
			}
			return 0, errAppConnSyncFailed
		}

		rowsJSON, storedCount, err := buildAppFeedCache(rows)
		if err != nil {
			recordStatus("error", "cache encoding failed")
			return 0, errAppConnSyncFailed
		}

		cacheCtx, cacheCancel := context.WithTimeout(context.WithoutCancel(ctx), appConnStatusTimeout)
		err = o.repo.UpdateDataBoundCache(cacheCtx, targetID, rowsJSON, "")
		cacheCancel()
		if err != nil {
			recordStatus("error", "cache update failed")
			return 0, errAppConnSyncFailed
		}
		count = storedCount
	}

	recordStatus("ok", "")
	if o.notifyTarget != nil {
		notifyCtx, notifyCancel := context.WithTimeout(context.WithoutCancel(ctx), appConnStatusTimeout)
		o.notifyTarget(notifyCtx, ws, targetID)
		notifyCancel()
	}
	return count, nil
}

func (o appConnOps) verifyTargetOwnership(ctx context.Context, ws string, isFolder bool, targetID string) bool {
	if isFolder {
		if pg, ok := o.repo.(appConnPlaylistGetter); ok {
			pl, err := pg.GetPlaylist(ctx, targetID)
			return err == nil && pl != nil && pl.WorkspaceID == ws
		}
		return false
	}
	src, err := o.repo.GetDataBoundSource(ctx, targetID)
	return err == nil && src != nil && src.WorkspaceID == ws && src.Kind == "manual"
}

func appConnClaimsFromRequest(r *http.Request) (*UserClaims, bool) {
	claims, ok := r.Context().Value(ctxUserClaims).(*UserClaims)
	if !ok || claims == nil || strings.TrimSpace(claims.WorkspaceID) == "" {
		return nil, false
	}
	return claims, true
}

func decodeCreateAppConnectionRequest(w http.ResponseWriter, r *http.Request) (createAppConnectionRequest, string, bool) {
	var req createAppConnectionRequest
	limited := http.MaxBytesReader(w, r.Body, maxAppConnRequestBodyBytes)
	dec := json.NewDecoder(limited)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		return req, "invalid request payload", false
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return req, "invalid request payload", false
	}

	kind, _, ok := normalizeAppKind(req.Kind)
	if !ok {
		return req, "unsupported app connection kind", false
	}
	name, ok := validateAppName(req.Name)
	if !ok {
		return req, "invalid app connection name", false
	}
	resource, ok := validateAppResource(req.Resource)
	if !ok {
		return req, "invalid app connection resource", false
	}
	token, ok := validateAppToken(req.Token)
	if !ok {
		return req, "invalid app connection token", false
	}

	req.Kind = kind
	req.Name = name
	req.Resource = resource
	req.Token = token
	return req, "", true
}

func normalizeAppKind(raw string) (string, bool, bool) {
	kind := strings.ToLower(strings.TrimSpace(raw))
	isFolder, ok := appConnKindIsFolder[kind]
	return kind, isFolder, ok
}

func validateAppName(raw string) (string, bool) {
	name := strings.TrimSpace(raw)
	if name == "" || !utf8.ValidString(name) || utf8.RuneCountInString(name) > maxAppConnNameRunes {
		return "", false
	}
	if hasControlChars(name) {
		return "", false
	}
	return name, true
}

func validateAppResource(raw string) (string, bool) {
	res := strings.TrimSpace(raw)
	if res == "" || !utf8.ValidString(res) || utf8.RuneCountInString(res) > maxAppConnResourceRunes {
		return "", false
	}
	if hasControlChars(res) {
		return "", false
	}
	lower := strings.ToLower(res)
	if strings.Contains(lower, "://") || strings.HasPrefix(lower, "//") {
		return "", false
	}
	for _, prefix := range []string{
		"http:", "https:", "ftp:", "ftps:", "file:", "ws:", "wss:",
		"javascript:", "data:", "blob:", "mailto:", "tel:", "gopher:",
	} {
		if strings.HasPrefix(lower, prefix) {
			return "", false
		}
	}
	if strings.ContainsAny(res, "?#\\") {
		return "", false
	}
	if strings.Contains(res, "..") {
		return "", false
	}
	if strings.Contains(lower, "client_id") || strings.Contains(lower, "clientid") || strings.Contains(lower, "client_secret") {
		return "", false
	}
	return res, true
}

func validateAppToken(raw string) (string, bool) {
	token := strings.TrimSpace(raw)
	if token == "" || len(token) > maxAppConnTokenBytes || !utf8.ValidString(token) {
		return "", false
	}
	if hasControlChars(token) {
		return "", false
	}
	return token, true
}

func parseAppConnID(raw string) (string, bool) {
	id := strings.TrimSpace(raw)
	if id == "" || len(id) > maxAppConnIDLen || !utf8.ValidString(id) || hasControlChars(id) {
		return "", false
	}
	return id, true
}

func hasControlChars(s string) bool {
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			return true
		}
	}
	return false
}

func appConnectionSecretScope(ws, id, kind, resource, targetID string) string {
	encoded, _ := json.Marshal([]string{"managed_app_v1", ws, id, kind, resource, targetID})
	return "managed_app:" + string(encoded)
}

func toAppConnectionResponse(rec db.IntegrationRecord) appConnectionResponse {
	return appConnectionResponse{
		ID:         rec.ID,
		Name:       rec.Name,
		Kind:       appConfigString(rec.Config, "provider"),
		Resource:   appConfigString(rec.Config, "resource"),
		Target:     appConfigString(rec.Config, "target"),
		LastStatus: rec.LastStatus,
		LastSyncAt: rec.LastSyncAt,
	}
}

func appConfigString(cfg map[string]any, key string) string {
	if cfg == nil {
		return ""
	}
	val, ok := cfg[key].(string)
	if !ok {
		return ""
	}
	return val
}

func buildAppFeedCache(rows []appfeeds.Row) (string, int, error) {
	if len(rows) == 0 {
		return "[]", 0, nil
	}
	limit := len(rows)
	if limit > maxAppFeedRows {
		limit = maxAppFeedRows
	}
	out := make([]map[string]string, 0, limit)
	approxBytes := 2
	for i := 0; i < limit; i++ {
		item := map[string]string{
			"title": truncateRunes(strings.TrimSpace(rows[i].Title), maxAppFeedFieldRunes),
			"body":  truncateRunes(strings.TrimSpace(rows[i].Body), maxAppFeedFieldRunes),
			"date":  truncateRunes(strings.TrimSpace(rows[i].Date), maxAppFeedDateRunes),
		}
		encodedItem, err := json.Marshal(item)
		if err != nil {
			return "", 0, err
		}
		added := len(encodedItem)
		if len(out) > 0 {
			added++
		}
		if approxBytes+added > maxAppFeedCacheBytes {
			break
		}
		approxBytes += added
		out = append(out, item)
	}
	raw, err := json.Marshal(out)
	if err != nil {
		return "", 0, err
	}
	return string(raw), len(out), nil
}

func truncateRunes(s string, maxRunes int) string {
	if maxRunes <= 0 || utf8.RuneCountInString(s) <= maxRunes {
		return s
	}
	count := 0
	for i := range s {
		if count == maxRunes {
			return s[:i]
		}
		count++
	}
	return s
}

func newAppConnHTTPClient() *http.Client {
	return &http.Client{
		Timeout: appConnHTTPTimeout,
		CheckRedirect: func(_ *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New("too many redirects")
			}
			return nil
		},
	}
}

// RunAppConnections runs outside the main scheduler so slow providers cannot delay overrides.
func (s *Server) RunAppConnections(ctx context.Context) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			workspaces, err := s.repo.ListWorkspaces(ctx)
			if err != nil {
				continue
			}
			for _, w := range workspaces {
				if ctx.Err() != nil {
					return
				}
				s.syncDueApps(ctx, w.ID)
			}
		}
	}
}
