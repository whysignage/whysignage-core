package workers

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/whysignage/whysignage-core/server/internal/db"
)

func TestSyncIntegrationsAllRefreshesLinkedWordPressAndCalDAV(t *testing.T) {
	t.Setenv("WHYSIGNAGE_ALLOW_PRIVATE_URLS", "true")
	ctx := context.Background()
	database, err := db.Open(ctx, "sqlite://"+filepath.Join(t.TempDir(), "v216_integrations.db"))
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	defer database.Close()

	repo := db.NewRepository(database)
	wsModel, err := repo.EnsureDefaultWorkspace(ctx)
	if err != nil {
		t.Fatalf("EnsureDefaultWorkspace: %v", err)
	}

	wpHits := 0
	wpSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		wpHits++
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[{"id":101,"date":"2026-11-28T09:00:00","link":"https://wp.local/101","title":{"rendered":"Aggiornamento Mensa"},"excerpt":{"rendered":"Menu del giorno"}}]`))
	}))
	defer wpSrv.Close()

	calHits := 0
	calSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calHits++
		w.Header().Set("Content-Type", "text/calendar; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("BEGIN:VCALENDAR\r\nBEGIN:VEVENT\r\nUID:ev-216-1\r\nSUMMARY:Standup Team Signage\r\nDTSTART:20261128T100000Z\r\nDTEND:20261128T103000Z\r\nLOCATION:Sala Vetri\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n"))
	}))
	defer calSrv.Close()

	unlinkedHits := 0
	unlinkedSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		unlinkedHits++
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[]`))
	}))
	defer unlinkedSrv.Close()

	wpInt := &db.IntegrationRecord{
		WorkspaceID: wsModel.ID,
		Kind:        "wordpress",
		Name:        "Blog Mensa",
		BaseURL:     wpSrv.URL,
		Enabled:     true,
	}
	calInt := &db.IntegrationRecord{
		WorkspaceID: wsModel.ID,
		Kind:        "caldav",
		Name:        "Sala Riunioni",
		BaseURL:     calSrv.URL,
		Enabled:     true,
	}
	unlinkedInt := &db.IntegrationRecord{
		WorkspaceID: wsModel.ID,
		Kind:        "wordpress",
		Name:        "Unlinked Blog",
		BaseURL:     unlinkedSrv.URL,
		Enabled:     true,
	}
	for _, rec := range []*db.IntegrationRecord{wpInt, calInt, unlinkedInt} {
		if err := repo.SaveIntegration(ctx, rec); err != nil {
			t.Fatalf("SaveIntegration %s: %v", rec.Name, err)
		}
	}

	wpSource := &db.DataBoundSourceRecord{
		WorkspaceID:    wsModel.ID,
		Name:           "Sync: Blog Mensa",
		Kind:           "json",
		URL:            wpSrv.URL,
		CachedRowsJSON: "[]",
	}
	calSource := &db.DataBoundSourceRecord{
		WorkspaceID:    wsModel.ID,
		Name:           "Sync: Sala Riunioni",
		Kind:           "json",
		URL:            calSrv.URL,
		CachedRowsJSON: "[]",
	}
	for _, src := range []*db.DataBoundSourceRecord{wpSource, calSource} {
		if err := repo.SaveDataBoundSource(ctx, src); err != nil {
			t.Fatalf("SaveDataBoundSource %s: %v", src.Name, err)
		}
	}

	sched := NewScheduler(repo, nil, nil)
	sched.SyncIntegrationsAll(ctx)

	if wpHits == 0 || calHits == 0 {
		t.Fatalf("expected linked WordPress and CalDAV integrations to be polled, got wpHits=%d calHits=%d", wpHits, calHits)
	}
	if unlinkedHits != 0 {
		t.Fatalf("expected unlinked integration NOT to be polled automatically, got unlinkedHits=%d", unlinkedHits)
	}

	sources, err := repo.ListDataBoundSources(ctx, wsModel.ID)
	if err != nil {
		t.Fatalf("ListDataBoundSources: %v", err)
	}
	var gotWP, gotCal bool
	for _, s := range sources {
		if s.ID == wpSource.ID && strings.Contains(s.CachedRowsJSON, "Aggiornamento Mensa") {
			gotWP = true
		}
		if s.ID == calSource.ID && strings.Contains(s.CachedRowsJSON, "Standup Team Signage") {
			gotCal = true
		}
	}
	if !gotWP || !gotCal {
		t.Fatalf("expected CachedRowsJSON populated for both linked sources, gotWP=%v gotCal=%v sources=%+v", gotWP, gotCal, sources)
	}

	updatedWP, _ := repo.GetIntegration(ctx, wpInt.ID)
	updatedCal, _ := repo.GetIntegration(ctx, calInt.ID)
	if updatedWP.LastStatus != "ok" || updatedCal.LastStatus != "ok" {
		t.Fatalf("expected integration LastStatus='ok', got wp=%q cal=%q", updatedWP.LastStatus, updatedCal.LastStatus)
	}
}
