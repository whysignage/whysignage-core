package integrations

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestWordPressNextcloudCalDAVAndGrafana(t *testing.T) {
	t.Setenv("WHYSIGNAGE_ALLOW_PRIVATE_URLS", "true")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/wp-json/wp/v2/posts"):
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`[{"id":42,"date":"2026-11-26T10:00:00","link":"https://blog.local/42","title":{"rendered":"<b>Benvenuto</b>"},"excerpt":{"rendered":"<p>Testo news</p>"}}]`))
		case r.Method == "PROPFIND":
			w.WriteHeader(http.StatusMultiStatus)
			_, _ = w.Write([]byte(`<?xml version="1.0"?><d:multistatus xmlns:d="DAV:"><d:response><d:href>/remote.php/dav/files/admin/promo.mp4</d:href><d:propstat><d:prop><d:getcontentlength>102400</d:getcontentlength><d:getcontenttype>video/mp4</d:getcontenttype><d:getetag>"abc123"</d:getetag></d:prop></d:propstat></d:response></d:multistatus>`))
		case r.URL.Path == "/cal.ics":
			_, _ = w.Write([]byte("BEGIN:VCALENDAR\r\nBEGIN:VEVENT\r\nUID:evt-1\r\nSUMMARY:All-Hands Q4\r\nDTSTART:20261126T150000Z\r\nDTEND:20261126T160000Z\r\nLOCATION:Sala A\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	ctx := context.Background()
	posts, err := FetchWordPressPosts(ctx, srv.Client(), srv.URL, 5)
	if err != nil || len(posts) != 1 || posts[0].Title != "Benvenuto" {
		t.Fatalf("WordPress connector unexpected result: posts=%+v err=%v", posts, err)
	}

	files, err := ListNextcloudWebDAV(ctx, srv.Client(), srv.URL+"/dav/", "admin", "pass")
	if err != nil || len(files) != 1 || files[0].ContentType != "video/mp4" {
		t.Fatalf("Nextcloud WebDAV unexpected result: files=%+v err=%v", files, err)
	}

	evts, err := FetchCalDAVEvents(ctx, srv.Client(), srv.URL+"/cal.ics", "", "")
	if err != nil || len(evts) != 1 || evts[0].Summary != "All-Hands Q4" {
		t.Fatalf("CalDAV ICS unexpected result: evts=%+v err=%v", evts, err)
	}

	gURL, err := BuildGrafanaKioskURL("https://metrics.example.local", "fleet-kpi", "dark", "30s")
	if err != nil || !strings.Contains(gURL, "kiosk=tv") || !strings.Contains(gURL, "fleet-kpi") {
		t.Fatalf("Grafana URL unexpected: %q err=%v", gURL, err)
	}
}
