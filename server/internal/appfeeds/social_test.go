package appfeeds

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func jsonResponse(status int, body string) *http.Response {
	return &http.Response{
		StatusCode: status,
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(strings.NewReader(body)),
	}
}

const samplePowerBIWorkspaceID = "00000000-0000-4000-8000-000000000001"

func TestResourceHintAllKinds(t *testing.T) {
	kinds := []string{
		"instagram", "facebook", "linkedin", "tiktok", "monday",
		"notion", "salesforce", "jira", "sharepoint", "excel",
		"outlook", "gcalendar", "powerbi", "tableau", "stocks",
	}
	for _, k := range kinds {
		if hint := ResourceHint(k); hint == "" {
			t.Errorf("ResourceHint(%q) returned empty string", k)
		}
		if hint := ResourceHint(" " + strings.ToUpper(k) + " "); hint == "" {
			t.Errorf("ResourceHint uppercase(%q) returned empty string", k)
		}
	}
	if hint := ResourceHint("unknown-provider"); hint != "" {
		t.Errorf("ResourceHint(unknown) = %q, want empty", hint)
	}
}

func TestFetchRowsAllProvidersFixtures(t *testing.T) {
	origNow := nowFunc
	nowFunc = func() time.Time {
		return time.Date(2026, 4, 2, 10, 0, 0, 0, time.UTC)
	}
	t.Cleanup(func() { nowFunc = origNow })

	const testToken = "test-fixture-token-999999"

	cases := []struct {
		name     string
		kind     string
		resource string
		wantHost string
		wantMeth string
		wantPath string
		checkReq func(t *testing.T, r *http.Request)
		fixture  string
		wantRows []Row
	}{
		{
			name:     "instagram",
			kind:     "instagram",
			resource: "17841400008460056",
			wantHost: "graph.facebook.com",
			wantMeth: http.MethodGet,
			wantPath: "/v21.0/17841400008460056/media",
			checkReq: func(t *testing.T, r *http.Request) {
				if got := r.Header.Get("Authorization"); got != "Bearer "+testToken {
					t.Errorf("Authorization = %q", got)
				}
				if r.URL.Query().Get("limit") != "10" {
					t.Errorf("limit = %q", r.URL.Query().Get("limit"))
				}
			},
			fixture: `{"data":[{"id":"1","caption":"Spring window display\nVisit us in Milan","media_type":"IMAGE","timestamp":"2026-04-01T14:30:00+0000"}]}`,
			wantRows: []Row{
				{Title: "Spring window display", Body: "Spring window display Visit us in Milan", Date: "2026-04-01T14:30:00Z"},
			},
		},
		{
			name:     "facebook",
			kind:     "facebook",
			resource: "10150123456789012",
			wantHost: "graph.facebook.com",
			wantMeth: http.MethodGet,
			wantPath: "/v21.0/10150123456789012/posts",
			checkReq: func(t *testing.T, r *http.Request) {
				if got := r.Header.Get("Authorization"); got != "Bearer "+testToken {
					t.Errorf("Authorization = %q", got)
				}
			},
			fixture: `{"data":[{"id":"p1","story":"Store Update","message":"Extended hours until 21:00.","created_time":"2026-04-02T09:15:00+0000"}]}`,
			wantRows: []Row{
				{Title: "Store Update", Body: "Extended hours until 21:00.", Date: "2026-04-02T09:15:00Z"},
			},
		},
		{
			name:     "linkedin",
			kind:     "linkedin",
			resource: "2414183",
			wantHost: "api.linkedin.com",
			wantMeth: http.MethodGet,
			wantPath: "/rest/posts",
			checkReq: func(t *testing.T, r *http.Request) {
				if r.Header.Get("Linkedin-Version") != linkedinVersion {
					t.Errorf("Linkedin-Version = %q", r.Header.Get("Linkedin-Version"))
				}
				if r.Header.Get("X-Restli-Protocol-Version") != "2.0.0" {
					t.Errorf("X-Restli-Protocol-Version = %q", r.Header.Get("X-Restli-Protocol-Version"))
				}
				if r.URL.Query().Get("author") != "urn:li:organization:2414183" {
					t.Errorf("author = %q", r.URL.Query().Get("author"))
				}
			},
			fixture: `{"elements":[{"id":"urn:li:share:1","commentary":"Q1 highlights are live.","publishedAt":1775124000000,"lifecycleState":"PUBLISHED","content":{"article":{"title":"Q1 Sustainability Report"}}},{"id":"urn:li:share:2","commentary":"Draft","publishedAt":1775124000000,"lifecycleState":"DRAFT"}]}`,
			wantRows: []Row{
				{Title: "Q1 Sustainability Report", Body: "Q1 highlights are live.", Date: "2026-04-02T10:00:00Z"},
			},
		},
		{
			name:     "tiktok",
			kind:     "tiktok",
			resource: "me",
			wantHost: "open.tiktokapis.com",
			wantMeth: http.MethodPost,
			wantPath: "/v2/video/list/",
			checkReq: func(t *testing.T, r *http.Request) {
				raw, _ := io.ReadAll(r.Body)
				var body map[string]int
				if err := json.Unmarshal(raw, &body); err != nil || body["max_count"] != 10 {
					t.Errorf("unexpected tiktok body: %s", string(raw))
				}
			},
			fixture: `{"data":{"videos":[{"id":"v1","title":"Studio Tour","video_description":"Behind the scenes #design","create_time":1775124000,"duration":35}]},"error":{"code":"ok"}}`,
			wantRows: []Row{
				{Title: "Studio Tour", Body: "Behind the scenes #design", Date: "2026-04-02T10:00:00Z"},
			},
		},
		{
			name:     "monday",
			kind:     "monday",
			resource: "1234567890",
			wantHost: "api.monday.com",
			wantMeth: http.MethodPost,
			wantPath: "/v2",
			checkReq: func(t *testing.T, r *http.Request) {
				if r.Header.Get("Authorization") != testToken {
					t.Errorf("Authorization = %q", r.Header.Get("Authorization"))
				}
				if r.Header.Get("API-Version") != mondayAPIVersion {
					t.Errorf("API-Version = %q", r.Header.Get("API-Version"))
				}
				raw, _ := io.ReadAll(r.Body)
				if !strings.Contains(string(raw), `"variables"`) || !strings.Contains(string(raw), `"1234567890"`) {
					t.Errorf("expected GraphQL variables in body: %s", string(raw))
				}
			},
			fixture: `{"data":{"boards":[{"name":"Ops","items_page":{"items":[{"id":"1","name":"Lobby Theme","updated_at":"2026-04-02T11:20:00Z","state":"active","group":{"title":"In Progress"},"column_values":[{"text":"Done","column":{"title":"Status"}}]},{"id":"2","name":"Deleted Item","updated_at":"2026-04-01T00:00:00Z","state":"deleted"}]}}]}}`,
			wantRows: []Row{
				{Title: "Lobby Theme", Body: "In Progress | Status: Done", Date: "2026-04-02T11:20:00Z"},
			},
		},
		{
			name:     "notion",
			kind:     "notion",
			resource: "12345678-1234-1234-1234-123456789ABC",
			wantHost: "api.notion.com",
			wantMeth: http.MethodPost,
			wantPath: "/v1/databases/12345678-1234-1234-1234-123456789abc/query",
			checkReq: func(t *testing.T, r *http.Request) {
				if r.Header.Get("Notion-Version") != notionAPIVersion {
					t.Errorf("Notion-Version = %q", r.Header.Get("Notion-Version"))
				}
			},
			fixture: `{"results":[{"id":"pg1","last_edited_time":"2026-04-02T10:00:00.000Z","archived":false,"properties":{"Name":{"type":"title","title":[{"plain_text":"Q2 Roadmap"}]},"Status":{"type":"status","status":{"name":"Active"}},"OwnerEmail":{"type":"email"}}},{"id":"pg2","archived":true,"properties":{}}]}`,
			wantRows: []Row{
				{Title: "Q2 Roadmap", Body: "Status: Active", Date: "2026-04-02T10:00:00Z"},
			},
		},
		{
			name:     "salesforce",
			kind:     "salesforce",
			resource: "acme-corp",
			wantHost: "acme-corp.my.salesforce.com",
			wantMeth: http.MethodGet,
			wantPath: "/services/data/v61.0/query",
			checkReq: func(t *testing.T, r *http.Request) {
				if got := r.URL.Query().Get("q"); got != salesforceOpportunitiesSOQL {
					t.Errorf("SOQL = %q, want fixed query", got)
				}
			},
			fixture: `{"records":[{"Id":"0061","Name":"Enterprise Signage","StageName":"Proposal","Amount":48500,"CloseDate":"2026-05-15","LastModifiedDate":"2026-04-02T13:45:00.000+0000","Account":{"Name":"Northwind"}}]}`,
			wantRows: []Row{
				{Title: "Enterprise Signage", Body: "Northwind | Proposal | Amount: 48500.00 | Close: 2026-05-15", Date: "2026-04-02T13:45:00Z"},
			},
		},
		{
			name:     "jira",
			kind:     "jira",
			resource: "11111111-2222-3333-4444-555555555555/SIGN",
			wantHost: "api.atlassian.com",
			wantMeth: http.MethodGet,
			wantPath: "/ex/jira/11111111-2222-3333-4444-555555555555/rest/api/3/search/jql",
			checkReq: func(t *testing.T, r *http.Request) {
				if got := r.URL.Query().Get("jql"); got != "project = SIGN ORDER BY updated DESC" {
					t.Errorf("jql = %q", got)
				}
			},
			fixture: `{"issues":[{"key":"SIGN-42","fields":{"summary":"Offline cache","updated":"2026-04-02T15:10:00.000+0000","status":{"name":"In Review"},"priority":{"name":"High"},"issuetype":{"name":"Task"}}}]}`,
			wantRows: []Row{
				{Title: "SIGN-42: Offline cache", Body: "Task | In Review | High", Date: "2026-04-02T15:10:00Z"},
			},
		},
		{
			name:     "sharepoint",
			kind:     "sharepoint",
			resource: "contoso.sharepoint.com,11111111-1111-1111-1111-111111111111,22222222-2222-2222-2222-222222222222",
			wantHost: "graph.microsoft.com",
			wantMeth: http.MethodGet,
			wantPath: "/v1.0/sites/contoso.sharepoint.com,11111111-1111-1111-1111-111111111111,22222222-2222-2222-2222-222222222222/pages/microsoft.graph.sitePage",
			fixture:  `{"value":[{"id":"1","title":"Milan Office","description":"<p>Opens <b>Monday</b></p>","lastModifiedDateTime":"2026-04-02T08:00:00Z","promotionKind":"newsPost","publishingState":{"level":"published"}},{"id":"2","title":"Draft News","description":"Hidden","lastModifiedDateTime":"2026-04-03T08:00:00Z","promotionKind":"newsPost","publishingState":{"level":"draft"}}]}`,
			wantRows: []Row{
				{Title: "Milan Office", Body: "Opens Monday", Date: "2026-04-02T08:00:00Z"},
			},
		},
		{
			name:     "excel",
			kind:     "excel",
			resource: "b!drive123/01ITEM456/KPIs",
			wantHost: "graph.microsoft.com",
			wantMeth: http.MethodGet,
			wantPath: "/v1.0/drives/b!drive123/items/01ITEM456/workbook/worksheets/KPIs/usedRange(valuesOnly=true)",
			fixture:  `{"address":"KPIs!A1:C3","text":[["Metric","Value","Updated"],["Uptime","99.98%","2026-04-02"],["Screens","142","2026-04-02"]]}`,
			wantRows: []Row{
				{Title: "Uptime", Body: "Value: 99.98%", Date: "2026-04-02"},
				{Title: "Screens", Body: "Value: 142", Date: "2026-04-02"},
			},
		},
		{
			name:     "outlook",
			kind:     "outlook",
			resource: "me",
			wantHost: "graph.microsoft.com",
			wantMeth: http.MethodGet,
			wantPath: "/v1.0/me/calendarView",
			checkReq: func(t *testing.T, r *http.Request) {
				if r.Header.Get("Prefer") != `outlook.timezone="UTC"` {
					t.Errorf("Prefer = %q", r.Header.Get("Prefer"))
				}
				if r.URL.Query().Get("startDateTime") != "2026-04-02T10:00:00Z" {
					t.Errorf("startDateTime = %q", r.URL.Query().Get("startDateTime"))
				}
			},
			fixture: `{"value":[{"subject":"Design Sync","start":{"dateTime":"2026-04-02T14:00:00.0000000","timeZone":"UTC"},"end":{"dateTime":"2026-04-02T14:45:00.0000000","timeZone":"UTC"},"location":{"displayName":"Room A"},"sensitivity":"normal","isCancelled":false}]}`,
			wantRows: []Row{
				{Title: "Design Sync", Body: "14:00-14:45 UTC | Room A", Date: "2026-04-02T14:00:00Z"},
			},
		},
		{
			name:     "gcalendar",
			kind:     "gcalendar",
			resource: "primary",
			wantHost: "www.googleapis.com",
			wantMeth: http.MethodGet,
			wantPath: "/calendar/v3/calendars/primary/events",
			checkReq: func(t *testing.T, r *http.Request) {
				if r.URL.Query().Get("timeMin") != "2026-04-02T10:00:00Z" {
					t.Errorf("timeMin = %q", r.URL.Query().Get("timeMin"))
				}
			},
			fixture: `{"items":[{"status":"confirmed","visibility":"default","summary":"Town Hall","location":"Auditorium","start":{"dateTime":"2026-04-02T16:00:00Z"},"end":{"dateTime":"2026-04-02T17:00:00Z"}}]}`,
			wantRows: []Row{
				{Title: "Town Hall", Body: "16:00-17:00 UTC | Auditorium", Date: "2026-04-02T16:00:00Z"},
			},
		},
		{
			name:     "powerbi",
			kind:     "powerbi",
			resource: samplePowerBIWorkspaceID,
			wantHost: "api.powerbi.com",
			wantMeth: http.MethodGet,
			wantPath: "/v1.0/myorg/groups/" + samplePowerBIWorkspaceID + "/reports",
			fixture:  `{"value":[{"id":"rep-1","reportType":"PowerBIReport","name":"Regional Sales Q1","description":"Store KPIs"}]}`,
			wantRows: []Row{
				{Title: "Regional Sales Q1", Body: "PowerBIReport | Store KPIs", Date: ""},
			},
		},
		{
			name:     "tableau",
			kind:     "tableau",
			resource: "eu-west-1a/11111111-2222-3333-4444-555555555555",
			wantHost: "eu-west-1a.online.tableau.com",
			wantMeth: http.MethodGet,
			wantPath: "/api/3.24/sites/11111111-2222-3333-4444-555555555555/views",
			checkReq: func(t *testing.T, r *http.Request) {
				if r.Header.Get("X-Tableau-Auth") != testToken {
					t.Errorf("X-Tableau-Auth = %q", r.Header.Get("X-Tableau-Auth"))
				}
			},
			fixture: `{"views":{"view":[{"id":"v1","name":"Conversion Funnel","updatedAt":"2026-04-02T12:00:00Z","workbook":{"name":"Retail Analytics"},"project":{"name":"Exec"}}]}}`,
			wantRows: []Row{
				{Title: "Conversion Funnel", Body: "Workbook: Retail Analytics | Project: Exec", Date: "2026-04-02T12:00:00Z"},
			},
		},
		{
			name:     "stocks",
			kind:     "stocks",
			resource: "AAPL, MSFT, AAPL",
			wantHost: "finnhub.io",
			wantMeth: http.MethodGet,
			wantPath: "/api/v1/quote",
			checkReq: func(t *testing.T, r *http.Request) {
				if r.Header.Get("X-Finnhub-Token") != testToken {
					t.Errorf("X-Finnhub-Token = %q", r.Header.Get("X-Finnhub-Token"))
				}
				if r.URL.Query().Get("token") != "" {
					t.Errorf("token must never appear in query string")
				}
			},
			fixture: "", // handled dynamically per symbol below
			wantRows: []Row{
				{Title: "AAPL", Body: "212.45 (+3.15 / +1.50%) | H 213.80 L 209.10", Date: "2026-04-02T10:00:00Z"},
				{Title: "MSFT", Body: "420.10 (-1.25 / -0.30%) | H 423.00 L 418.50", Date: "2026-04-02T10:00:00Z"},
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			client := &http.Client{
				Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
					if r.URL.Scheme != "https" {
						t.Errorf("scheme = %q, want https", r.URL.Scheme)
					}
					if r.URL.Host != tc.wantHost {
						t.Errorf("host = %q, want %q", r.URL.Host, tc.wantHost)
					}
					if r.Method != tc.wantMeth {
						t.Errorf("method = %q, want %q", r.Method, tc.wantMeth)
					}
					if r.URL.Path != tc.wantPath {
						t.Errorf("path = %q, want %q", r.URL.Path, tc.wantPath)
					}
					if strings.Contains(r.URL.String(), testToken) {
						t.Errorf("token leaked into URL: %s", r.URL.String())
					}
					if tc.checkReq != nil {
						tc.checkReq(t, r)
					}
					if tc.kind == "stocks" {
						switch r.URL.Query().Get("symbol") {
						case "AAPL":
							return jsonResponse(http.StatusOK, `{"c":212.45,"d":3.15,"dp":1.50,"h":213.80,"l":209.10,"pc":209.30,"t":1775124000}`), nil
						case "MSFT":
							return jsonResponse(http.StatusOK, `{"c":420.10,"d":-1.25,"dp":-0.30,"h":423.00,"l":418.50,"pc":421.35,"t":1775124000}`), nil
						default:
							return jsonResponse(http.StatusNotFound, `{}`), nil
						}
					}
					return jsonResponse(http.StatusOK, tc.fixture), nil
				}),
			}

			got, err := FetchRows(context.Background(), client, tc.kind, testToken, tc.resource)
			if err != nil {
				t.Fatalf("FetchRows(%s) unexpected error: %v", tc.kind, err)
			}
			if len(got) != len(tc.wantRows) {
				t.Fatalf("FetchRows(%s) len = %d, want %d: %+v", tc.kind, len(got), len(tc.wantRows), got)
			}
			for i := range tc.wantRows {
				if got[i] != tc.wantRows[i] {
					t.Errorf("row[%d] = %+v, want %+v", i, got[i], tc.wantRows[i])
				}
			}
		})
	}
}

func TestValidationAndInjectionRejection(t *testing.T) {
	called := false
	client := &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			called = true
			return jsonResponse(http.StatusOK, `{}`), nil
		}),
	}

	if _, err := FetchRows(nil, client, "instagram", "tok123456", "17841400008460056"); err == nil {
		t.Error("expected error for nil context")
	}

	badInputs := []struct {
		name     string
		kind     string
		token    string
		resource string
	}{
		{"unknown kind", "unknown", "valid-token", "12345"},
		{"empty token", "instagram", "   ", "17841400008460056"},
		{"header injection token", "instagram", "tok\r\nX-Injected: 1", "17841400008460056"},
		{"space in token", "facebook", "tok with space", "10150123456789012"},
		{"raw URL instagram", "instagram", "valid-token", "https://evil.example/media"},
		{"path traversal facebook", "facebook", "valid-token", "10150/../me"},
		{"query injection linkedin", "linkedin", "valid-token", "2414183?access_token=abc"},
		{"non-me tiktok", "tiktok", "valid-token", "other-user"},
		{"graphql injection monday", "monday", "valid-token", "123){boards{id}}"},
		{"bad uuid notion", "notion", "valid-token", "not-a-uuid"},
		{"custom host salesforce", "salesforce", "valid-token", "acme.evil.com"},
		{"url salesforce", "salesforce", "valid-token", "https://acme.my.salesforce.com"},
		{"jql injection jira", "jira", "valid-token", "11111111-2222-3333-4444-555555555555/SIGN OR 1=1"},
		{"untrusted sharepoint host", "sharepoint", "valid-token", "evil.example.com,11111111-1111-1111-1111-111111111111,22222222-2222-2222-2222-222222222222"},
		{"excel traversal", "excel", "valid-token", "b!drive123/../secret/Sheet1"},
		{"excel invalid sheet chars", "excel", "valid-token", "b!drive123/01ITEM456/Bad:Sheet"},
		{"outlook traversal", "outlook", "valid-token", "calendar/../../users"},
		{"gcalendar raw url", "gcalendar", "valid-token", "https://evil.example/cal"},
		{"powerbi non-uuid", "powerbi", "valid-token", "../admin"},
		{"tableau custom host", "tableau", "valid-token", "evil.com/11111111-2222-3333-4444-555555555555"},
		{"stocks injection", "stocks", "valid-token", "AAPL&token=leak"},
		{"stocks too many", "stocks", "valid-token", "A,B,C,D,E,F,G,H,I,J,K"},
	}

	for _, tc := range badInputs {
		t.Run(tc.name, func(t *testing.T) {
			called = false
			_, err := FetchRows(context.Background(), client, tc.kind, tc.token, tc.resource)
			if err == nil {
				t.Errorf("expected error for %s", tc.name)
			}
			if called {
				t.Errorf("transport was invoked despite invalid input for %s", tc.name)
			}
		})
	}
}

func TestDisallowRedirects(t *testing.T) {
	calls := 0
	client := &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			calls++
			return &http.Response{
				StatusCode: http.StatusFound,
				Header:     http.Header{"Location": []string{"https://evil.example/steal"}},
				Body:       io.NopCloser(strings.NewReader("")),
			}, nil
		}),
	}

	_, err := FetchRows(context.Background(), client, "facebook", "secret-token-1234", "10150123456789012")
	if err == nil {
		t.Fatal("expected redirect error")
	}
	if calls != 1 {
		t.Errorf("calls = %d, want 1 (redirect must not be followed)", calls)
	}
	if !strings.Contains(err.Error(), "redirects are not allowed") {
		t.Errorf("unexpected error: %v", err)
	}
}

func TestResponseSizeCap(t *testing.T) {
	oversized := `{"data":[{"id":"1","caption":"` + strings.Repeat("a", maxResponseBytes+128) + `"}]}`
	client := &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			return jsonResponse(http.StatusOK, oversized), nil
		}),
	}

	_, err := FetchRows(context.Background(), client, "instagram", "secret-token-1234", "17841400008460056")
	if err == nil || !strings.Contains(err.Error(), "size limit") {
		t.Fatalf("expected size limit error, got: %v", err)
	}
}

func TestRowCapAndSanitization(t *testing.T) {
	var buf bytes.Buffer
	buf.WriteString(`{"data":[`)
	for i := 0; i < 15; i++ {
		if i > 0 {
			buf.WriteByte(',')
		}
		longBody := "<script>evil()</script><b>Update</b> &amp; \u202e" + strings.Repeat("x", 320)
		item, _ := json.Marshal(map[string]string{
			"id":           "id",
			"message":      longBody,
			"story":        "Headline <img src=x onerror=alert(1)> " + strings.Repeat("H", 160),
			"created_time": "2026-04-02T10:00:00+0000",
		})
		buf.Write(item)
	}
	buf.WriteString(`]}`)

	client := &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			return jsonResponse(http.StatusOK, buf.String()), nil
		}),
	}

	rows, err := FetchRows(context.Background(), client, "facebook", "secret-token-1234", "10150123456789012")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(rows) != maxRows {
		t.Fatalf("len(rows) = %d, want %d", len(rows), maxRows)
	}
	r := rows[0]
	if strings.Contains(r.Title, "<") || strings.Contains(r.Body, "evil()") || strings.ContainsRune(r.Body, '\u202e') {
		t.Errorf("sanitization failed: title=%q body=%q", r.Title, r.Body)
	}
	if len([]rune(r.Title)) > maxTitleRunes || !strings.HasSuffix(r.Title, "...") {
		t.Errorf("title not truncated properly: len=%d title=%q", len([]rune(r.Title)), r.Title)
	}
	if len([]rune(r.Body)) > maxBodyRunes || !strings.HasSuffix(r.Body, "...") {
		t.Errorf("body not truncated properly: len=%d body=%q", len([]rune(r.Body)), r.Body)
	}
}

func TestNoSecretsInErrors(t *testing.T) {
	const secret = "SUPER_SECRET_TOKEN_XYZ_98765"

	cases := []struct {
		name string
		rt   roundTripFunc
	}{
		{
			name: "http 401 with echoed secret",
			rt: func(r *http.Request) (*http.Response, error) {
				return jsonResponse(http.StatusUnauthorized, `{"error":"invalid token `+secret+`"}`), nil
			},
		},
		{
			name: "http 429 with secret in body",
			rt: func(r *http.Request) (*http.Response, error) {
				return jsonResponse(http.StatusTooManyRequests, `rate limit exceeded for `+secret), nil
			},
		},
		{
			name: "invalid json containing secret",
			rt: func(r *http.Request) (*http.Response, error) {
				return jsonResponse(http.StatusOK, `not-json `+secret), nil
			},
		},
		{
			name: "transport error containing secret",
			rt: func(r *http.Request) (*http.Response, error) {
				return nil, errors.New("dial failed with header " + secret)
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			client := &http.Client{Transport: tc.rt}
			_, err := FetchRows(context.Background(), client, "powerbi", secret, samplePowerBIWorkspaceID)
			if err == nil {
				t.Fatal("expected error")
			}
			if strings.Contains(err.Error(), secret) {
				t.Errorf("error leaked secret: %v", err)
			}
		})
	}
}

func TestCalendarExcludesPrivateDetails(t *testing.T) {
	t.Run("outlook", func(t *testing.T) {
		client := &http.Client{
			Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				return jsonResponse(http.StatusOK, `{
					"value": [
						{"subject":"Public Standup","sensitivity":"normal","isCancelled":false,"start":{"dateTime":"2026-04-02T09:00:00"},"end":{"dateTime":"2026-04-02T09:15:00"},"location":{"displayName":"Lobby"}},
						{"subject":"Salary Review","sensitivity":"private","isCancelled":false,"start":{"dateTime":"2026-04-02T10:00:00"},"end":{"dateTime":"2026-04-02T10:30:00"}},
						{"subject":"Board M&A","sensitivity":"confidential","isCancelled":false,"start":{"dateTime":"2026-04-02T11:00:00"},"end":{"dateTime":"2026-04-02T12:00:00"}},
						{"subject":"Doctor Visit","sensitivity":"personal","isCancelled":false,"start":{"dateTime":"2026-04-02T13:00:00"},"end":{"dateTime":"2026-04-02T14:00:00"}},
						{"subject":"Cancelled Sync","sensitivity":"normal","isCancelled":true,"start":{"dateTime":"2026-04-02T15:00:00"},"end":{"dateTime":"2026-04-02T16:00:00"}}
					]
				}`), nil
			}),
		}

		rows, err := FetchRows(context.Background(), client, "outlook", "token-123456", "me")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(rows) != 1 || rows[0].Title != "Public Standup" {
			t.Fatalf("expected only Public Standup, got %+v", rows)
		}
	})

	t.Run("gcalendar", func(t *testing.T) {
		client := &http.Client{
			Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				return jsonResponse(http.StatusOK, `{
					"items": [
						{"status":"confirmed","visibility":"public","summary":"Product Demo","description":"secret notes","attendees":[{"email":"ceo@example.com"}],"start":{"date":"2026-04-03"},"end":{"date":"2026-04-04"}},
						{"status":"confirmed","visibility":"private","summary":"Private 1:1","start":{"dateTime":"2026-04-03T10:00:00Z"},"end":{"dateTime":"2026-04-03T10:30:00Z"}},
						{"status":"confirmed","visibility":"confidential","summary":"Legal Hold","start":{"dateTime":"2026-04-03T11:00:00Z"},"end":{"dateTime":"2026-04-03T11:30:00Z"}},
						{"status":"cancelled","visibility":"public","summary":"Old Event","start":{"dateTime":"2026-04-03T12:00:00Z"},"end":{"dateTime":"2026-04-03T12:30:00Z"}}
					]
				}`), nil
			}),
		}

		rows, err := FetchRows(context.Background(), client, "gcalendar", "token-123456", "team@group.calendar.google.com")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(rows) != 1 {
			t.Fatalf("expected 1 row, got %+v", rows)
		}
		if rows[0].Title != "Product Demo" || rows[0].Body != "All day" || rows[0].Date != "2026-04-03" {
			t.Errorf("unexpected row: %+v", rows[0])
		}
		if strings.Contains(rows[0].Body, "secret") || strings.Contains(rows[0].Body, "ceo@example.com") {
			t.Errorf("private details leaked into body: %q", rows[0].Body)
		}
	})
}

func TestContextCancellationAndClientImmutability(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	origRedirect := func(*http.Request, []*http.Request) error { return nil }
	callerClient := &http.Client{
		Timeout:       42 * time.Second,
		CheckRedirect: origRedirect,
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			return nil, r.Context().Err()
		}),
	}

	_, err := FetchRows(ctx, callerClient, "stocks", "token-123456", "AAPL")
	if !errors.Is(err, context.Canceled) {
		t.Errorf("expected context.Canceled, got %v", err)
	}
	if callerClient.Timeout != 42*time.Second {
		t.Errorf("callerClient.Timeout was mutated to %v", callerClient.Timeout)
	}
	if callerClient.CheckRedirect == nil {
		t.Error("callerClient.CheckRedirect was cleared")
	}
}
