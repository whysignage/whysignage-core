// Package appfeeds fetches and normalizes read-only items from official SaaS,
// social, calendar, BI, and market data APIs into signage-ready rows.
//
// Scope and documented limits:
//   - Read-only ingestion of at most 10 latest items per screen; callers own
//     OAuth2/token storage, refresh, scheduling, caching, and rendering.
//   - Trusted official HTTPS endpoints only; custom base URLs, redirects, and
//     URL-embedded tokens are unconditionally disallowed.
//   - Upstream API versions are pinned (Meta Graph v21.0, LinkedIn REST 202501,
//     Monday.com 2024-10, Notion 2022-06-28, Salesforce v61.0, Jira Cloud REST
//     v3 search/jql, Microsoft Graph v1.0, Google Calendar v3, Power BI v1.0,
//     Tableau Cloud REST 3.24, Finnhub v1) and require valid caller-managed
//     scopes/permissions on live services.
//   - Provider-specific constraints:
//   - instagram/facebook: Meta Graph Bearer token; metadata/text only.
//   - linkedin: requires Community Management API approval; version header
//     follows LinkedIn's versioned lifecycle.
//   - tiktok: Display API v2 returns videos for the authorized user only
//     (resource must be "me").
//   - salesforce: fixed read-only Opportunity SOQL on <my_domain>.my.salesforce.com;
//     custom SOQL and custom domains are disallowed.
//   - jira: Jira Cloud OAuth 2.0 via api.atlassian.com/ex/jira/<cloud_id>.
//   - sharepoint: published site news posts only.
//   - excel: reads usedRange(valuesOnly=true) of a single worksheet; row 1
//     is treated as headers when multiple rows exist.
//   - outlook/gcalendar: next 7 days only; private, confidential, personal,
//     and cancelled events are excluded, and descriptions/attendees are omitted.
//   - powerbi: group report list does not include modification timestamps.
//   - tableau: Tableau Cloud (*.online.tableau.com) only; self-hosted servers
//     are disallowed to prevent SSRF.
//   - stocks: Finnhub /api/v1/quote via X-Finnhub-Token header (1 request per
//     ticker, up to 10 tickers per call); caller must respect plan rate limits.
package appfeeds

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// Row is a normalized, sanitized, screen-ready feed item.
type Row struct {
	Title, Body, Date string
}

const (
	maxRows            = 10
	maxCalendarFetch   = 25
	maxResponseBytes   = 1 << 20 // 1 MiB cap per upstream HTTP response
	maxTokenBytes      = 8192
	maxTitleRunes      = 140
	maxBodyRunes       = 280
	maxDateRunes       = 64
	maxExcelCols       = 12
	defaultHTTPTimeout = 15 * time.Second
	userAgent          = "WhySignage-AppFeeds/1.0"

	metaGraphVersion = "v21.0"
	linkedinVersion  = "202501"
	mondayAPIVersion = "2024-10"
	notionAPIVersion = "2022-06-28"
	salesforceAPIVer = "v61.0"
	tableauAPIVer    = "3.24"

	// Fixed SOQL query with zero user-interpolated input.
	salesforceOpportunitiesSOQL = "SELECT Id, Name, StageName, Amount, CloseDate, LastModifiedDate, Account.Name FROM Opportunity ORDER BY LastModifiedDate DESC LIMIT 10"

	// Fixed GraphQL query using bound variables only.
	mondayBoardGraphQL = `query ($boardId: [ID!], $limit: Int!) {
  boards(ids: $boardId) {
    name
    items_page(limit: $limit) {
      items {
        id
        name
        updated_at
        state
        group { title }
        column_values { text column { title } }
      }
    }
  }
}`
)

var (
	nowFunc = time.Now

	reDigits5To32 = regexp.MustCompile(`^[0-9]{5,32}$`)
	reDigits2To20 = regexp.MustCompile(`^[0-9]{2,20}$`)
	reDigits1To20 = regexp.MustCompile(`^[0-9]{1,20}$`)
	reDashedUUID  = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
	reHexUUID     = regexp.MustCompile(`^[0-9a-fA-F]{32}$`)
	reDNSLabel    = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$`)
	reJiraProject = regexp.MustCompile(`^[A-Z][A-Z0-9_]{1,15}$`)
	reGraphID     = regexp.MustCompile(`^[A-Za-z0-9!._-]{4,128}$`)
	reOutlookID   = regexp.MustCompile(`^[A-Za-z0-9._=-]{6,256}$`)
	reEmailCalID  = regexp.MustCompile(`^[A-Za-z0-9._%+-]{1,128}@[A-Za-z0-9.-]{1,128}\.[A-Za-z]{2,63}$`)
	reStockSymbol = regexp.MustCompile(`^[A-Z0-9][A-Z0-9.-]{0,11}$`)
	reScriptStyle = regexp.MustCompile(`(?is)<(script|style)\b[^>]*>.*?</(script|style)>`)
)

// ResourceHint returns the exact expected resource format and example for kind,
// or an empty string if kind is unsupported.
func ResourceHint(kind string) string {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "instagram":
		return "<ig_business_account_id> (digits, e.g. 17841400008460056)"
	case "facebook":
		return "<page_id> (digits, e.g. 10150123456789012)"
	case "linkedin":
		return "<organization_id> (digits, e.g. 2414183)"
	case "tiktok":
		return "me (authorized user videos via Display API v2)"
	case "monday":
		return "<board_id> (digits, e.g. 1234567890)"
	case "notion":
		return "<database_id> (UUID, e.g. 12345678-1234-1234-1234-123456789abc)"
	case "salesforce":
		return "<my_domain> (subdomain of .my.salesforce.com, e.g. acme-corp)"
	case "jira":
		return "<cloud_id>/<project_key> (UUID and uppercase key, e.g. 11111111-2222-3333-4444-555555555555/SIGN)"
	case "sharepoint":
		return "<tenant>.sharepoint.com,<site_uuid>,<web_uuid> or <site_uuid> (e.g. contoso.sharepoint.com,11111111-1111-1111-1111-111111111111,22222222-2222-2222-2222-222222222222)"
	case "excel":
		return "<drive_id>/<item_id>/<worksheet_name> (e.g. b!drive123/01ITEM456/KPIs)"
	case "outlook":
		return "me or calendar/<calendar_id> (e.g. me)"
	case "gcalendar":
		return "primary or <calendar_id> (e.g. primary or team@group.calendar.google.com)"
	case "powerbi":
		return "<workspace_group_id> (UUID, e.g. f089354e-8366-4e18-aea3-4cb4a3a50b48)"
	case "tableau":
		return "<pod>/<site_id> (Tableau Cloud pod and site UUID, e.g. eu-west-1a/11111111-2222-3333-4444-555555555555)"
	case "stocks":
		return "<SYMBOL>[,<SYMBOL>...] (1-10 ticker symbols, e.g. AAPL,MSFT,NVDA)"
	default:
		return ""
	}
}

// FetchRows retrieves and normalizes up to 10 latest rows for the given provider
// kind from its official HTTPS endpoint using caller-supplied auth token and HTTP client.
func FetchRows(ctx context.Context, client *http.Client, kind, token, resource string) ([]Row, error) {
	if ctx == nil {
		return nil, errors.New("appfeeds: nil context")
	}
	normKind := strings.ToLower(strings.TrimSpace(kind))
	if ResourceHint(normKind) == "" {
		return nil, fmt.Errorf("appfeeds: unsupported kind %q", sanitizeText(kind, 32))
	}
	cleanToken, err := validateToken(normKind, token)
	if err != nil {
		return nil, err
	}
	cleanRes := strings.TrimSpace(resource)
	if cleanRes == "" || hasUnsafeResourceChars(cleanRes) {
		return nil, fmt.Errorf("appfeeds %s: invalid resource", normKind)
	}

	httpClient := cloneSafeClient(client)

	var rows []Row
	switch normKind {
	case "instagram":
		rows, err = fetchInstagram(ctx, httpClient, cleanToken, cleanRes)
	case "facebook":
		rows, err = fetchFacebook(ctx, httpClient, cleanToken, cleanRes)
	case "linkedin":
		rows, err = fetchLinkedIn(ctx, httpClient, cleanToken, cleanRes)
	case "tiktok":
		rows, err = fetchTikTok(ctx, httpClient, cleanToken, cleanRes)
	case "monday":
		rows, err = fetchMonday(ctx, httpClient, cleanToken, cleanRes)
	case "notion":
		rows, err = fetchNotion(ctx, httpClient, cleanToken, cleanRes)
	case "salesforce":
		rows, err = fetchSalesforce(ctx, httpClient, cleanToken, cleanRes)
	case "jira":
		rows, err = fetchJira(ctx, httpClient, cleanToken, cleanRes)
	case "sharepoint":
		rows, err = fetchSharePoint(ctx, httpClient, cleanToken, cleanRes)
	case "excel":
		rows, err = fetchExcel(ctx, httpClient, cleanToken, cleanRes)
	case "outlook":
		rows, err = fetchOutlook(ctx, httpClient, cleanToken, cleanRes)
	case "gcalendar":
		rows, err = fetchGoogleCalendar(ctx, httpClient, cleanToken, cleanRes)
	case "powerbi":
		rows, err = fetchPowerBI(ctx, httpClient, cleanToken, cleanRes)
	case "tableau":
		rows, err = fetchTableau(ctx, httpClient, cleanToken, cleanRes)
	case "stocks":
		rows, err = fetchStocks(ctx, httpClient, cleanToken, cleanRes)
	default:
		return nil, fmt.Errorf("appfeeds: unsupported kind %q", normKind)
	}
	if err != nil {
		return nil, err
	}
	return finalizeRows(rows), nil
}

func cloneSafeClient(client *http.Client) *http.Client {
	cloned := &http.Client{
		Timeout: defaultHTTPTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	if client != nil {
		cloned.Transport = client.Transport
		if client.Timeout > 0 {
			cloned.Timeout = client.Timeout
		}
	}
	return cloned
}

func validateToken(kind, token string) (string, error) {
	trimmed := strings.TrimSpace(token)
	if trimmed == "" {
		return "", fmt.Errorf("appfeeds %s: missing auth token", kind)
	}
	if len(trimmed) > maxTokenBytes {
		return "", fmt.Errorf("appfeeds %s: invalid auth token", kind)
	}
	for _, r := range trimmed {
		if r <= 0x20 || r == 0x7f || unicode.IsControl(r) || unicode.IsSpace(r) {
			return "", fmt.Errorf("appfeeds %s: invalid auth token", kind)
		}
	}
	return trimmed, nil
}

func hasUnsafeResourceChars(s string) bool {
	if strings.Contains(s, "://") || strings.Contains(s, "..") {
		return true
	}
	for _, r := range s {
		if unicode.IsControl(r) {
			return true
		}
		switch r {
		case '?', '#', '\\', '%':
			return true
		}
	}
	return false
}

func validateTrustedURL(kind string, u *url.URL, token string) error {
	if u == nil || u.Scheme != "https" || u.User != nil || u.Host == "" || u.Port() != "" {
		return fmt.Errorf("appfeeds %s: untrusted endpoint", kind)
	}
	host := u.Host
	if host != strings.ToLower(host) || host != u.Hostname() {
		return fmt.Errorf("appfeeds %s: untrusted host", kind)
	}

	ok := false
	switch kind {
	case "instagram", "facebook":
		ok = host == "graph.facebook.com"
	case "linkedin":
		ok = host == "api.linkedin.com"
	case "tiktok":
		ok = host == "open.tiktokapis.com"
	case "monday":
		ok = host == "api.monday.com"
	case "notion":
		ok = host == "api.notion.com"
	case "salesforce":
		if sub, found := strings.CutSuffix(host, ".my.salesforce.com"); found {
			ok = reDNSLabel.MatchString(sub)
		}
	case "jira":
		ok = host == "api.atlassian.com"
	case "sharepoint", "excel", "outlook":
		ok = host == "graph.microsoft.com"
	case "gcalendar":
		ok = host == "www.googleapis.com"
	case "powerbi":
		ok = host == "api.powerbi.com"
	case "tableau":
		if pod, found := strings.CutSuffix(host, ".online.tableau.com"); found {
			ok = reDNSLabel.MatchString(pod)
		}
	case "stocks":
		ok = host == "finnhub.io"
	}
	if !ok {
		return fmt.Errorf("appfeeds %s: untrusted host", kind)
	}

	// Ensure no auth secrets ever leak into the URL query string.
	for k := range u.Query() {
		switch strings.ToLower(k) {
		case "token", "access_token", "api_key", "apikey", "key", "secret", "auth":
			return fmt.Errorf("appfeeds %s: token in URL is disallowed", kind)
		}
	}
	if len(token) >= 8 && strings.Contains(u.String(), token) {
		return fmt.Errorf("appfeeds %s: token in URL is disallowed", kind)
	}
	return nil
}

func doJSON(ctx context.Context, client *http.Client, kind, method string, u *url.URL, headers map[string]string, reqBody any, token string, out any) error {
	if err := validateTrustedURL(kind, u, token); err != nil {
		return err
	}

	var bodyReader io.Reader
	if reqBody != nil {
		encoded, err := json.Marshal(reqBody)
		if err != nil {
			return fmt.Errorf("appfeeds %s: encode request failed", kind)
		}
		bodyReader = bytes.NewReader(encoded)
	}

	req, err := http.NewRequestWithContext(ctx, method, u.String(), bodyReader)
	if err != nil {
		return fmt.Errorf("appfeeds %s: build request failed", kind)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", userAgent)
	if reqBody != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}

	resp, err := client.Do(req)
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(ctx.Err(), context.Canceled) {
			return fmt.Errorf("appfeeds %s: %w", kind, context.Canceled)
		}
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return fmt.Errorf("appfeeds %s: %w", kind, context.DeadlineExceeded)
		}
		return fmt.Errorf("appfeeds %s: upstream request failed", kind)
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		return fmt.Errorf("appfeeds %s: redirects are not allowed", kind)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		// Never include response body in errors to avoid leaking secrets or upstream tokens.
		return fmt.Errorf("appfeeds %s: upstream http status %d", kind, resp.StatusCode)
	}

	limited := io.LimitReader(resp.Body, maxResponseBytes+1)
	data, err := io.ReadAll(limited)
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(ctx.Err(), context.Canceled) {
			return fmt.Errorf("appfeeds %s: %w", kind, context.Canceled)
		}
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return fmt.Errorf("appfeeds %s: %w", kind, context.DeadlineExceeded)
		}
		return fmt.Errorf("appfeeds %s: read response failed", kind)
	}
	if len(data) > maxResponseBytes {
		return fmt.Errorf("appfeeds %s: response exceeds size limit", kind)
	}

	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("appfeeds %s: invalid json response", kind)
	}
	return nil
}

// 1. Instagram Business Media (Meta Graph API)
func fetchInstagram(ctx context.Context, client *http.Client, token, resource string) ([]Row, error) {
	if !reDigits5To32.MatchString(resource) {
		return nil, errors.New("appfeeds instagram: invalid ig_business_account_id")
	}
	q := url.Values{}
	q.Set("fields", "id,caption,media_type,timestamp")
	q.Set("limit", strconv.Itoa(maxRows))

	u := &url.URL{
		Scheme:   "https",
		Host:     "graph.facebook.com",
		Path:     "/" + metaGraphVersion + "/" + resource + "/media",
		RawQuery: q.Encode(),
	}
	var payload struct {
		Data []struct {
			ID        string `json:"id"`
			Caption   string `json:"caption"`
			MediaType string `json:"media_type"`
			Timestamp string `json:"timestamp"`
		} `json:"data"`
	}
	headers := map[string]string{
		"Authorization": "Bearer " + token,
	}
	if err := doJSON(ctx, client, "instagram", http.MethodGet, u, headers, nil, token, &payload); err != nil {
		return nil, err
	}

	rows := make([]Row, 0, min(len(payload.Data), maxRows))
	for _, item := range payload.Data {
		title := firstLine(item.Caption)
		mediaType := sanitizeText(item.MediaType, 32)
		if title == "" {
			if mediaType != "" {
				title = "Instagram " + mediaType
			} else {
				title = "Instagram Post"
			}
		}
		body := item.Caption
		if strings.TrimSpace(body) == "" {
			body = mediaType
		}
		rows = append(rows, Row{
			Title: title,
			Body:  body,
			Date:  normalizeDate(item.Timestamp),
		})
	}
	return rows, nil
}

// 2. Facebook Page Posts (Meta Graph API)
func fetchFacebook(ctx context.Context, client *http.Client, token, resource string) ([]Row, error) {
	if !reDigits5To32.MatchString(resource) {
		return nil, errors.New("appfeeds facebook: invalid page_id")
	}
	q := url.Values{}
	q.Set("fields", "id,message,story,created_time")
	q.Set("limit", strconv.Itoa(maxRows))

	u := &url.URL{
		Scheme:   "https",
		Host:     "graph.facebook.com",
		Path:     "/" + metaGraphVersion + "/" + resource + "/posts",
		RawQuery: q.Encode(),
	}
	var payload struct {
		Data []struct {
			ID          string `json:"id"`
			Message     string `json:"message"`
			Story       string `json:"story"`
			CreatedTime string `json:"created_time"`
		} `json:"data"`
	}
	headers := map[string]string{
		"Authorization": "Bearer " + token,
	}
	if err := doJSON(ctx, client, "facebook", http.MethodGet, u, headers, nil, token, &payload); err != nil {
		return nil, err
	}

	rows := make([]Row, 0, min(len(payload.Data), maxRows))
	for _, post := range payload.Data {
		title := strings.TrimSpace(post.Story)
		if title == "" {
			title = firstLine(post.Message)
		}
		if title == "" {
			title = "Facebook Post"
		}
		body := strings.TrimSpace(post.Message)
		if body == "" {
			body = post.Story
		}
		rows = append(rows, Row{
			Title: title,
			Body:  body,
			Date:  normalizeDate(post.CreatedTime),
		})
	}
	return rows, nil
}

// 3. LinkedIn Organization Posts (LinkedIn REST API)
func fetchLinkedIn(ctx context.Context, client *http.Client, token, resource string) ([]Row, error) {
	if !reDigits2To20.MatchString(resource) {
		return nil, errors.New("appfeeds linkedin: invalid organization_id")
	}
	q := url.Values{}
	q.Set("author", "urn:li:organization:"+resource)
	q.Set("q", "author")
	q.Set("count", strconv.Itoa(maxRows))
	q.Set("sortBy", "LAST_MODIFIED")

	u := &url.URL{
		Scheme:   "https",
		Host:     "api.linkedin.com",
		Path:     "/rest/posts",
		RawQuery: q.Encode(),
	}
	var payload struct {
		Elements []struct {
			ID             string `json:"id"`
			Commentary     string `json:"commentary"`
			PublishedAt    int64  `json:"publishedAt"`
			CreatedAt      int64  `json:"createdAt"`
			LifecycleState string `json:"lifecycleState"`
			Content        struct {
				Article struct {
					Title       string `json:"title"`
					Description string `json:"description"`
				} `json:"article"`
			} `json:"content"`
		} `json:"elements"`
	}
	headers := map[string]string{
		"Authorization":             "Bearer " + token,
		"Linkedin-Version":          linkedinVersion,
		"X-Restli-Protocol-Version": "2.0.0",
	}
	if err := doJSON(ctx, client, "linkedin", http.MethodGet, u, headers, nil, token, &payload); err != nil {
		return nil, err
	}

	rows := make([]Row, 0, min(len(payload.Elements), maxRows))
	for _, el := range payload.Elements {
		if el.LifecycleState != "" && !strings.EqualFold(el.LifecycleState, "PUBLISHED") {
			continue
		}
		title := strings.TrimSpace(el.Content.Article.Title)
		if title == "" {
			title = firstLine(el.Commentary)
		}
		if title == "" {
			title = "LinkedIn Post"
		}
		body := strings.TrimSpace(el.Commentary)
		if body == "" {
			body = el.Content.Article.Description
		}
		ts := el.PublishedAt
		if ts <= 0 {
			ts = el.CreatedAt
		}
		rows = append(rows, Row{
			Title: title,
			Body:  body,
			Date:  formatUnixMillis(ts),
		})
	}
	return rows, nil
}

// 4. TikTok Authorized Videos (TikTok Display API v2)
func fetchTikTok(ctx context.Context, client *http.Client, token, resource string) ([]Row, error) {
	if !strings.EqualFold(resource, "me") {
		return nil, errors.New("appfeeds tiktok: resource must be \"me\"")
	}
	q := url.Values{}
	q.Set("fields", "id,title,video_description,create_time,duration")

	u := &url.URL{
		Scheme:   "https",
		Host:     "open.tiktokapis.com",
		Path:     "/v2/video/list/",
		RawQuery: q.Encode(),
	}
	reqBody := struct {
		MaxCount int `json:"max_count"`
	}{
		MaxCount: maxRows,
	}
	var payload struct {
		Data struct {
			Videos []struct {
				ID               string `json:"id"`
				Title            string `json:"title"`
				VideoDescription string `json:"video_description"`
				CreateTime       int64  `json:"create_time"`
				Duration         int    `json:"duration"`
			} `json:"videos"`
		} `json:"data"`
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	headers := map[string]string{
		"Authorization": "Bearer " + token,
	}
	if err := doJSON(ctx, client, "tiktok", http.MethodPost, u, headers, reqBody, token, &payload); err != nil {
		return nil, err
	}
	if payload.Error.Code != "" && !strings.EqualFold(payload.Error.Code, "ok") {
		return nil, errors.New("appfeeds tiktok: upstream api error")
	}

	rows := make([]Row, 0, min(len(payload.Data.Videos), maxRows))
	for _, v := range payload.Data.Videos {
		title := strings.TrimSpace(v.Title)
		if title == "" {
			title = firstLine(v.VideoDescription)
		}
		if title == "" {
			title = "TikTok Video"
		}
		body := strings.TrimSpace(v.VideoDescription)
		if body == "" && v.Duration > 0 {
			body = fmt.Sprintf("Duration: %ds", v.Duration)
		}
		rows = append(rows, Row{
			Title: title,
			Body:  body,
			Date:  formatUnixSeconds(v.CreateTime),
		})
	}
	return rows, nil
}

// 5. Monday.com GraphQL Board
func fetchMonday(ctx context.Context, client *http.Client, token, resource string) ([]Row, error) {
	if !reDigits1To20.MatchString(resource) {
		return nil, errors.New("appfeeds monday: invalid board_id")
	}
	u := &url.URL{
		Scheme: "https",
		Host:   "api.monday.com",
		Path:   "/v2",
	}
	reqBody := map[string]any{
		"query": mondayBoardGraphQL,
		"variables": map[string]any{
			"boardId": []string{resource},
			"limit":   maxRows,
		},
	}
	var payload struct {
		Data struct {
			Boards []struct {
				Name      string `json:"name"`
				ItemsPage struct {
					Items []struct {
						ID        string `json:"id"`
						Name      string `json:"name"`
						UpdatedAt string `json:"updated_at"`
						State     string `json:"state"`
						Group     struct {
							Title string `json:"title"`
						} `json:"group"`
						ColumnValues []struct {
							Text   string `json:"text"`
							Column struct {
								Title string `json:"title"`
							} `json:"column"`
						} `json:"column_values"`
					} `json:"items"`
				} `json:"items_page"`
			} `json:"boards"`
		} `json:"data"`
		Errors []struct {
			Message string `json:"message"`
		} `json:"errors"`
	}
	headers := map[string]string{
		"Authorization": token,
		"API-Version":   mondayAPIVersion,
	}
	if err := doJSON(ctx, client, "monday", http.MethodPost, u, headers, reqBody, token, &payload); err != nil {
		return nil, err
	}
	if len(payload.Errors) > 0 {
		return nil, errors.New("appfeeds monday: graphql error")
	}

	rows := make([]Row, 0, maxRows)
	for _, board := range payload.Data.Boards {
		for _, item := range board.ItemsPage.Items {
			if item.State != "" && !strings.EqualFold(item.State, "active") {
				continue
			}
			parts := make([]string, 0, 4)
			if g := strings.TrimSpace(item.Group.Title); g != "" {
				parts = append(parts, g)
			}
			colCount := 0
			for _, cv := range item.ColumnValues {
				txt := strings.TrimSpace(cv.Text)
				if txt == "" {
					continue
				}
				if colTitle := strings.TrimSpace(cv.Column.Title); colTitle != "" {
					parts = append(parts, colTitle+": "+txt)
				} else {
					parts = append(parts, txt)
				}
				colCount++
				if colCount >= 3 {
					break
				}
			}
			title := strings.TrimSpace(item.Name)
			if title == "" {
				title = "Monday Item"
			}
			rows = append(rows, Row{
				Title: title,
				Body:  strings.Join(parts, " | "),
				Date:  normalizeDate(item.UpdatedAt),
			})
		}
	}
	return rows, nil
}

// 6. Notion Database Query
func fetchNotion(ctx context.Context, client *http.Client, token, resource string) ([]Row, error) {
	if !reDashedUUID.MatchString(resource) && !reHexUUID.MatchString(resource) {
		return nil, errors.New("appfeeds notion: invalid database_id")
	}
	dbID := strings.ToLower(resource)

	u := &url.URL{
		Scheme: "https",
		Host:   "api.notion.com",
		Path:   "/v1/databases/" + dbID + "/query",
	}
	reqBody := map[string]any{
		"page_size": maxRows,
		"sorts": []map[string]string{
			{"timestamp": "last_edited_time", "direction": "descending"},
		},
	}
	var payload struct {
		Results []struct {
			ID             string                    `json:"id"`
			LastEditedTime string                    `json:"last_edited_time"`
			Archived       bool                      `json:"archived"`
			Properties     map[string]notionProperty `json:"properties"`
		} `json:"results"`
	}
	headers := map[string]string{
		"Authorization":  "Bearer " + token,
		"Notion-Version": notionAPIVersion,
	}
	if err := doJSON(ctx, client, "notion", http.MethodPost, u, headers, reqBody, token, &payload); err != nil {
		return nil, err
	}

	rows := make([]Row, 0, min(len(payload.Results), maxRows))
	for _, page := range payload.Results {
		if page.Archived {
			continue
		}
		keys := make([]string, 0, len(page.Properties))
		for k := range page.Properties {
			keys = append(keys, k)
		}
		sort.Strings(keys)

		var title string
		parts := make([]string, 0, 3)
		for _, k := range keys {
			prop := page.Properties[k]
			if prop.Type == "title" {
				if title == "" {
					title = joinNotionRichText(prop.Title)
				}
				continue
			}
			if len(parts) >= 3 {
				continue
			}
			if val := extractNotionPropertyValue(prop); val != "" {
				parts = append(parts, k+": "+val)
			}
		}
		if strings.TrimSpace(title) == "" {
			title = "Notion Item"
		}
		rows = append(rows, Row{
			Title: title,
			Body:  strings.Join(parts, " | "),
			Date:  normalizeDate(page.LastEditedTime),
		})
	}
	return rows, nil
}

type notionRichText struct {
	PlainText string `json:"plain_text"`
}

type notionProperty struct {
	Type     string           `json:"type"`
	Title    []notionRichText `json:"title"`
	RichText []notionRichText `json:"rich_text"`
	Number   *float64         `json:"number"`
	Checkbox *bool            `json:"checkbox"`
	Status   *struct {
		Name string `json:"name"`
	} `json:"status"`
	Select *struct {
		Name string `json:"name"`
	} `json:"select"`
	MultiSelect []struct {
		Name string `json:"name"`
	} `json:"multi_select"`
	Date *struct {
		Start string `json:"start"`
	} `json:"date"`
}

func joinNotionRichText(items []notionRichText) string {
	var b strings.Builder
	for _, rt := range items {
		b.WriteString(rt.PlainText)
	}
	return strings.TrimSpace(b.String())
}

func extractNotionPropertyValue(prop notionProperty) string {
	switch prop.Type {
	case "rich_text":
		return joinNotionRichText(prop.RichText)
	case "status":
		if prop.Status != nil {
			return strings.TrimSpace(prop.Status.Name)
		}
	case "select":
		if prop.Select != nil {
			return strings.TrimSpace(prop.Select.Name)
		}
	case "multi_select":
		names := make([]string, 0, len(prop.MultiSelect))
		for _, item := range prop.MultiSelect {
			if n := strings.TrimSpace(item.Name); n != "" {
				names = append(names, n)
			}
		}
		return strings.Join(names, ", ")
	case "number":
		if prop.Number != nil && isFinite(*prop.Number) {
			return strconv.FormatFloat(*prop.Number, 'f', -1, 64)
		}
	case "date":
		if prop.Date != nil {
			return normalizeDate(prop.Date.Start)
		}
	case "checkbox":
		if prop.Checkbox != nil {
			if *prop.Checkbox {
				return "Yes"
			}
			return "No"
		}
	}
	return ""
}

// 7. Salesforce SOQL Fixed Latest Opportunities Query
func fetchSalesforce(ctx context.Context, client *http.Client, token, resource string) ([]Row, error) {
	domain := strings.ToLower(resource)
	if !reDNSLabel.MatchString(domain) {
		return nil, errors.New("appfeeds salesforce: invalid my_domain")
	}
	q := url.Values{}
	q.Set("q", salesforceOpportunitiesSOQL)

	u := &url.URL{
		Scheme:   "https",
		Host:     domain + ".my.salesforce.com",
		Path:     "/services/data/" + salesforceAPIVer + "/query",
		RawQuery: q.Encode(),
	}
	var payload struct {
		Records []struct {
			ID               string   `json:"Id"`
			Name             string   `json:"Name"`
			StageName        string   `json:"StageName"`
			Amount           *float64 `json:"Amount"`
			CloseDate        string   `json:"CloseDate"`
			LastModifiedDate string   `json:"LastModifiedDate"`
			Account          *struct {
				Name string `json:"Name"`
			} `json:"Account"`
		} `json:"records"`
	}
	headers := map[string]string{
		"Authorization": "Bearer " + token,
	}
	if err := doJSON(ctx, client, "salesforce", http.MethodGet, u, headers, nil, token, &payload); err != nil {
		return nil, err
	}

	rows := make([]Row, 0, min(len(payload.Records), maxRows))
	for _, rec := range payload.Records {
		title := strings.TrimSpace(rec.Name)
		if title == "" {
			title = "Opportunity"
		}
		parts := make([]string, 0, 4)
		if rec.Account != nil && strings.TrimSpace(rec.Account.Name) != "" {
			parts = append(parts, rec.Account.Name)
		}
		if strings.TrimSpace(rec.StageName) != "" {
			parts = append(parts, rec.StageName)
		}
		if rec.Amount != nil && isFinite(*rec.Amount) {
			parts = append(parts, fmt.Sprintf("Amount: %.2f", *rec.Amount))
		}
		if strings.TrimSpace(rec.CloseDate) != "" {
			parts = append(parts, "Close: "+normalizeDate(rec.CloseDate))
		}
		dt := normalizeDate(rec.LastModifiedDate)
		if dt == "" {
			dt = normalizeDate(rec.CloseDate)
		}
		rows = append(rows, Row{
			Title: title,
			Body:  strings.Join(parts, " | "),
			Date:  dt,
		})
	}
	return rows, nil
}

// 8. Jira Cloud Project Issues (OAuth 2.0 REST API v3)
func fetchJira(ctx context.Context, client *http.Client, token, resource string) ([]Row, error) {
	parts := strings.Split(resource, "/")
	if len(parts) != 2 {
		return nil, errors.New("appfeeds jira: invalid resource format")
	}
	cloudID := strings.ToLower(strings.TrimSpace(parts[0]))
	projectKey := strings.TrimSpace(parts[1])
	if !reDashedUUID.MatchString(cloudID) || !reJiraProject.MatchString(projectKey) {
		return nil, errors.New("appfeeds jira: invalid cloud_id or project_key")
	}

	q := url.Values{}
	q.Set("jql", "project = "+projectKey+" ORDER BY updated DESC")
	q.Set("maxResults", strconv.Itoa(maxRows))
	q.Set("fields", "summary,status,priority,issuetype,updated")

	u := &url.URL{
		Scheme:   "https",
		Host:     "api.atlassian.com",
		Path:     "/ex/jira/" + cloudID + "/rest/api/3/search/jql",
		RawQuery: q.Encode(),
	}
	var payload struct {
		Issues []struct {
			Key    string `json:"key"`
			Fields struct {
				Summary string `json:"summary"`
				Updated string `json:"updated"`
				Status  *struct {
					Name string `json:"name"`
				} `json:"status"`
				Priority *struct {
					Name string `json:"name"`
				} `json:"priority"`
				IssueType *struct {
					Name string `json:"name"`
				} `json:"issuetype"`
			} `json:"fields"`
		} `json:"issues"`
	}
	headers := map[string]string{
		"Authorization": "Bearer " + token,
	}
	if err := doJSON(ctx, client, "jira", http.MethodGet, u, headers, nil, token, &payload); err != nil {
		return nil, err
	}

	rows := make([]Row, 0, min(len(payload.Issues), maxRows))
	for _, issue := range payload.Issues {
		title := strings.TrimSpace(issue.Fields.Summary)
		key := strings.TrimSpace(issue.Key)
		if key != "" && title != "" {
			title = key + ": " + title
		} else if title == "" && key != "" {
			title = key
		} else if title == "" {
			title = "Jira Issue"
		}
		meta := make([]string, 0, 3)
		if issue.Fields.IssueType != nil && strings.TrimSpace(issue.Fields.IssueType.Name) != "" {
			meta = append(meta, issue.Fields.IssueType.Name)
		}
		if issue.Fields.Status != nil && strings.TrimSpace(issue.Fields.Status.Name) != "" {
			meta = append(meta, issue.Fields.Status.Name)
		}
		if issue.Fields.Priority != nil && strings.TrimSpace(issue.Fields.Priority.Name) != "" {
			meta = append(meta, issue.Fields.Priority.Name)
		}
		rows = append(rows, Row{
			Title: title,
			Body:  strings.Join(meta, " | "),
			Date:  normalizeDate(issue.Fields.Updated),
		})
	}
	return rows, nil
}

// 9. Microsoft Graph SharePoint Site News
func fetchSharePoint(ctx context.Context, client *http.Client, token, resource string) ([]Row, error) {
	siteID, ok := validateSharePointSiteID(resource)
	if !ok {
		return nil, errors.New("appfeeds sharepoint: invalid site_id")
	}
	q := url.Values{}
	q.Set("$filter", "promotionKind eq 'newsPost'")
	q.Set("$top", strconv.Itoa(maxRows))
	q.Set("$select", "id,title,description,lastModifiedDateTime,promotionKind,publishingState")

	u := &url.URL{
		Scheme:   "https",
		Host:     "graph.microsoft.com",
		Path:     "/v1.0/sites/" + siteID + "/pages/microsoft.graph.sitePage",
		RawQuery: q.Encode(),
	}
	var payload struct {
		Value []struct {
			ID                   string `json:"id"`
			Title                string `json:"title"`
			Description          string `json:"description"`
			LastModifiedDateTime string `json:"lastModifiedDateTime"`
			PromotionKind        string `json:"promotionKind"`
			PublishingState      *struct {
				Level string `json:"level"`
			} `json:"publishingState"`
		} `json:"value"`
	}
	headers := map[string]string{
		"Authorization": "Bearer " + token,
	}
	if err := doJSON(ctx, client, "sharepoint", http.MethodGet, u, headers, nil, token, &payload); err != nil {
		return nil, err
	}

	rows := make([]Row, 0, len(payload.Value))
	for _, page := range payload.Value {
		if page.PromotionKind != "" && !strings.EqualFold(page.PromotionKind, "newsPost") {
			continue
		}
		if page.PublishingState != nil && page.PublishingState.Level != "" && !strings.EqualFold(page.PublishingState.Level, "published") {
			continue
		}
		title := strings.TrimSpace(page.Title)
		if title == "" {
			title = "SharePoint News"
		}
		rows = append(rows, Row{
			Title: title,
			Body:  page.Description,
			Date:  normalizeDate(page.LastModifiedDateTime),
		})
	}
	sort.SliceStable(rows, func(i, j int) bool {
		return rows[i].Date > rows[j].Date
	})
	return rows, nil
}

func validateSharePointSiteID(resource string) (string, bool) {
	if reDashedUUID.MatchString(resource) {
		return strings.ToLower(resource), true
	}
	parts := strings.Split(resource, ",")
	if len(parts) != 3 {
		return "", false
	}
	host := strings.ToLower(strings.TrimSpace(parts[0]))
	tenant, ok := strings.CutSuffix(host, ".sharepoint.com")
	if !ok || !reDNSLabel.MatchString(tenant) {
		return "", false
	}
	siteUUID := strings.ToLower(strings.TrimSpace(parts[1]))
	webUUID := strings.ToLower(strings.TrimSpace(parts[2]))
	if !reDashedUUID.MatchString(siteUUID) || !reDashedUUID.MatchString(webUUID) {
		return "", false
	}
	return host + "," + siteUUID + "," + webUUID, true
}

// 10. Excel Online Sheet Used Range (Microsoft Graph)
func fetchExcel(ctx context.Context, client *http.Client, token, resource string) ([]Row, error) {
	parts := strings.Split(resource, "/")
	if len(parts) != 3 {
		return nil, errors.New("appfeeds excel: invalid resource format")
	}
	driveID := strings.TrimSpace(parts[0])
	itemID := strings.TrimSpace(parts[1])
	sheetName := strings.TrimSpace(parts[2])
	if !reGraphID.MatchString(driveID) || !reGraphID.MatchString(itemID) || !isValidExcelSheetName(sheetName) {
		return nil, errors.New("appfeeds excel: invalid drive_id, item_id, or worksheet_name")
	}

	q := url.Values{}
	q.Set("$select", "address,text,values")

	u := &url.URL{
		Scheme:   "https",
		Host:     "graph.microsoft.com",
		Path:     "/v1.0/drives/" + driveID + "/items/" + itemID + "/workbook/worksheets/" + sheetName + "/usedRange(valuesOnly=true)",
		RawQuery: q.Encode(),
	}
	var payload struct {
		Address string     `json:"address"`
		Text    [][]string `json:"text"`
		Values  [][]any    `json:"values"`
	}
	headers := map[string]string{
		"Authorization": "Bearer " + token,
	}
	if err := doJSON(ctx, client, "excel", http.MethodGet, u, headers, nil, token, &payload); err != nil {
		return nil, err
	}

	grid := normalizeExcelGrid(payload.Text, payload.Values)
	if len(grid) == 0 {
		return []Row{}, nil
	}

	if len(grid) == 1 {
		r := grid[0]
		title := r[0]
		if title == "" {
			title = sheetName
		}
		var rest []string
		for i := 1; i < len(r); i++ {
			if r[i] != "" {
				rest = append(rest, r[i])
			}
		}
		return []Row{{Title: title, Body: strings.Join(rest, " | ")}}, nil
	}

	headersRow := grid[0]
	rows := make([]Row, 0, min(len(grid)-1, maxRows))
	for _, dataRow := range grid[1:] {
		if len(rows) >= maxRows {
			break
		}
		title := ""
		var bodyParts []string
		var rowDate string
		for i, cell := range dataRow {
			if cell == "" {
				continue
			}
			header := ""
			if i < len(headersRow) {
				header = headersRow[i]
			}
			if title == "" {
				title = cell
				continue
			}
			lowerHdr := strings.ToLower(header)
			if rowDate == "" && (strings.Contains(lowerHdr, "date") || strings.Contains(lowerHdr, "updated") || strings.Contains(lowerHdr, "time")) {
				if parsed := tryParseDate(cell); parsed != "" {
					rowDate = parsed
					continue
				}
			}
			if header != "" {
				bodyParts = append(bodyParts, header+": "+cell)
			} else {
				bodyParts = append(bodyParts, cell)
			}
		}
		if title == "" {
			continue
		}
		rows = append(rows, Row{
			Title: title,
			Body:  strings.Join(bodyParts, " | "),
			Date:  rowDate,
		})
	}
	return rows, nil
}

func isValidExcelSheetName(name string) bool {
	if name == "" || strings.Contains(name, "..") {
		return false
	}
	count := 0
	for _, r := range name {
		count++
		if count > 31 || unicode.IsControl(r) {
			return false
		}
		switch r {
		case '/', '\\', '?', '*', '[', ']', ':', '#', '%':
			return false
		}
	}
	return count > 0
}

func normalizeExcelGrid(text [][]string, values [][]any) [][]string {
	var raw [][]string
	if len(text) > 0 {
		raw = text
	} else if len(values) > 0 {
		raw = make([][]string, len(values))
		for i, row := range values {
			cols := min(len(row), maxExcelCols)
			outRow := make([]string, cols)
			for j := 0; j < cols; j++ {
				outRow[j] = stringifyExcelCell(row[j])
			}
			raw[i] = outRow
		}
	}

	cleaned := make([][]string, 0, len(raw))
	for _, row := range raw {
		cols := min(len(row), maxExcelCols)
		out := make([]string, cols)
		nonEmpty := false
		for j := 0; j < cols; j++ {
			v := strings.TrimSpace(row[j])
			out[j] = v
			if v != "" {
				nonEmpty = true
			}
		}
		if nonEmpty {
			cleaned = append(cleaned, out)
		}
	}
	return cleaned
}

func stringifyExcelCell(v any) string {
	switch val := v.(type) {
	case nil:
		return ""
	case string:
		return strings.TrimSpace(val)
	case float64:
		if !isFinite(val) {
			return ""
		}
		return strconv.FormatFloat(val, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(val)
	default:
		return ""
	}
}

// 11. Outlook Calendar (Microsoft Graph)
func fetchOutlook(ctx context.Context, client *http.Client, token, resource string) ([]Row, error) {
	var path string
	if strings.EqualFold(resource, "me") {
		path = "/v1.0/me/calendarView"
	} else if calID, ok := strings.CutPrefix(resource, "calendar/"); ok {
		calID = strings.TrimSpace(calID)
		if !reOutlookID.MatchString(calID) {
			return nil, errors.New("appfeeds outlook: invalid calendar_id")
		}
		path = "/v1.0/me/calendars/" + calID + "/calendarView"
	} else {
		return nil, errors.New("appfeeds outlook: invalid resource format")
	}

	now := nowFunc().UTC().Truncate(time.Second)
	q := url.Values{}
	q.Set("startDateTime", now.Format(time.RFC3339))
	q.Set("endDateTime", now.Add(7*24*time.Hour).Format(time.RFC3339))
	q.Set("$top", strconv.Itoa(maxCalendarFetch))
	q.Set("$orderby", "start/dateTime")
	q.Set("$select", "subject,start,end,location,sensitivity,isCancelled,isAllDay")

	u := &url.URL{
		Scheme:   "https",
		Host:     "graph.microsoft.com",
		Path:     path,
		RawQuery: q.Encode(),
	}
	var payload struct {
		Value []struct {
			Subject     string `json:"subject"`
			Sensitivity string `json:"sensitivity"`
			IsCancelled bool   `json:"isCancelled"`
			IsAllDay    bool   `json:"isAllDay"`
			Start       struct {
				DateTime string `json:"dateTime"`
				TimeZone string `json:"timeZone"`
			} `json:"start"`
			End struct {
				DateTime string `json:"dateTime"`
				TimeZone string `json:"timeZone"`
			} `json:"end"`
			Location *struct {
				DisplayName string `json:"displayName"`
			} `json:"location"`
		} `json:"value"`
	}
	headers := map[string]string{
		"Authorization": "Bearer " + token,
		"Prefer":        `outlook.timezone="UTC"`,
	}
	if err := doJSON(ctx, client, "outlook", http.MethodGet, u, headers, nil, token, &payload); err != nil {
		return nil, err
	}

	rows := make([]Row, 0, maxRows)
	for _, ev := range payload.Value {
		if ev.IsCancelled {
			continue
		}
		// Exclude private, confidential, personal, or unknown non-normal sensitivities.
		sens := strings.ToLower(strings.TrimSpace(ev.Sensitivity))
		if sens != "" && sens != "normal" {
			continue
		}
		title := strings.TrimSpace(ev.Subject)
		if title == "" {
			title = "Calendar Event"
		}
		var parts []string
		if win := formatCalendarWindow(ev.Start.DateTime, ev.End.DateTime, ev.IsAllDay); win != "" {
			parts = append(parts, win)
		}
		if ev.Location != nil && strings.TrimSpace(ev.Location.DisplayName) != "" {
			parts = append(parts, ev.Location.DisplayName)
		}
		rows = append(rows, Row{
			Title: title,
			Body:  strings.Join(parts, " | "),
			Date:  normalizeDate(ev.Start.DateTime),
		})
	}
	return rows, nil
}

// 12. Google Calendar
func fetchGoogleCalendar(ctx context.Context, client *http.Client, token, resource string) ([]Row, error) {
	calID := resource
	if strings.EqualFold(resource, "primary") {
		calID = "primary"
	} else if !reEmailCalID.MatchString(resource) {
		return nil, errors.New("appfeeds gcalendar: invalid calendar_id")
	}

	now := nowFunc().UTC().Truncate(time.Second)
	q := url.Values{}
	q.Set("singleEvents", "true")
	q.Set("orderBy", "startTime")
	q.Set("timeMin", now.Format(time.RFC3339))
	q.Set("timeMax", now.Add(7*24*time.Hour).Format(time.RFC3339))
	q.Set("maxResults", strconv.Itoa(maxCalendarFetch))

	u := &url.URL{
		Scheme:   "https",
		Host:     "www.googleapis.com",
		Path:     "/calendar/v3/calendars/" + calID + "/events",
		RawQuery: q.Encode(),
	}
	var payload struct {
		Items []struct {
			Status     string `json:"status"`
			Visibility string `json:"visibility"`
			Summary    string `json:"summary"`
			Location   string `json:"location"`
			Start      struct {
				DateTime string `json:"dateTime"`
				Date     string `json:"date"`
			} `json:"start"`
			End struct {
				DateTime string `json:"dateTime"`
				Date     string `json:"date"`
			} `json:"end"`
		} `json:"items"`
	}
	headers := map[string]string{
		"Authorization": "Bearer " + token,
	}
	if err := doJSON(ctx, client, "gcalendar", http.MethodGet, u, headers, nil, token, &payload); err != nil {
		return nil, err
	}

	rows := make([]Row, 0, maxRows)
	for _, ev := range payload.Items {
		if strings.EqualFold(ev.Status, "cancelled") {
			continue
		}
		// Exclude private and confidential calendar entries.
		vis := strings.ToLower(strings.TrimSpace(ev.Visibility))
		if vis != "" && vis != "default" && vis != "public" {
			continue
		}
		title := strings.TrimSpace(ev.Summary)
		if title == "" {
			title = "Calendar Event"
		}
		isAllDay := ev.Start.DateTime == "" && ev.Start.Date != ""
		startRaw := ev.Start.DateTime
		endRaw := ev.End.DateTime
		if isAllDay {
			startRaw = ev.Start.Date
			endRaw = ev.End.Date
		}
		var parts []string
		if win := formatCalendarWindow(startRaw, endRaw, isAllDay); win != "" {
			parts = append(parts, win)
		}
		if strings.TrimSpace(ev.Location) != "" {
			parts = append(parts, ev.Location)
		}
		rows = append(rows, Row{
			Title: title,
			Body:  strings.Join(parts, " | "),
			Date:  normalizeDate(startRaw),
		})
	}
	return rows, nil
}

// 13. Power BI List Reports in Given Group
func fetchPowerBI(ctx context.Context, client *http.Client, token, resource string) ([]Row, error) {
	if !reDashedUUID.MatchString(resource) {
		return nil, errors.New("appfeeds powerbi: invalid workspace_group_id")
	}
	groupID := strings.ToLower(resource)

	u := &url.URL{
		Scheme: "https",
		Host:   "api.powerbi.com",
		Path:   "/v1.0/myorg/groups/" + groupID + "/reports",
	}
	var payload struct {
		Value []struct {
			ID          string `json:"id"`
			Name        string `json:"name"`
			ReportType  string `json:"reportType"`
			Description string `json:"description"`
		} `json:"value"`
	}
	headers := map[string]string{
		"Authorization": "Bearer " + token,
	}
	if err := doJSON(ctx, client, "powerbi", http.MethodGet, u, headers, nil, token, &payload); err != nil {
		return nil, err
	}

	rows := make([]Row, 0, min(len(payload.Value), maxRows))
	for _, rep := range payload.Value {
		title := strings.TrimSpace(rep.Name)
		if title == "" {
			title = "Power BI Report"
		}
		var parts []string
		if strings.TrimSpace(rep.ReportType) != "" {
			parts = append(parts, rep.ReportType)
		}
		if strings.TrimSpace(rep.Description) != "" {
			parts = append(parts, rep.Description)
		} else if strings.TrimSpace(rep.ID) != "" {
			parts = append(parts, "ID: "+rep.ID)
		}
		rows = append(rows, Row{
			Title: title,
			Body:  strings.Join(parts, " | "),
			Date:  "",
		})
	}
	return rows, nil
}

// 14. Tableau Cloud View List
func fetchTableau(ctx context.Context, client *http.Client, token, resource string) ([]Row, error) {
	parts := strings.Split(resource, "/")
	if len(parts) != 2 {
		return nil, errors.New("appfeeds tableau: invalid resource format")
	}
	pod := strings.ToLower(strings.TrimSpace(parts[0]))
	siteID := strings.ToLower(strings.TrimSpace(parts[1]))
	if !reDNSLabel.MatchString(pod) || !reDashedUUID.MatchString(siteID) {
		return nil, errors.New("appfeeds tableau: invalid pod or site_id")
	}

	q := url.Values{}
	q.Set("pageSize", strconv.Itoa(maxRows))
	q.Set("pageNumber", "1")

	u := &url.URL{
		Scheme:   "https",
		Host:     pod + ".online.tableau.com",
		Path:     "/api/" + tableauAPIVer + "/sites/" + siteID + "/views",
		RawQuery: q.Encode(),
	}
	var payload struct {
		Views struct {
			View []struct {
				ID        string `json:"id"`
				Name      string `json:"name"`
				UpdatedAt string `json:"updatedAt"`
				CreatedAt string `json:"createdAt"`
				Workbook  *struct {
					Name string `json:"name"`
				} `json:"workbook"`
				Project *struct {
					Name string `json:"name"`
				} `json:"project"`
			} `json:"view"`
		} `json:"views"`
	}
	headers := map[string]string{
		"X-Tableau-Auth": token,
	}
	if err := doJSON(ctx, client, "tableau", http.MethodGet, u, headers, nil, token, &payload); err != nil {
		return nil, err
	}

	rows := make([]Row, 0, min(len(payload.Views.View), maxRows))
	for _, view := range payload.Views.View {
		title := strings.TrimSpace(view.Name)
		if title == "" {
			title = "Tableau View"
		}
		var meta []string
		if view.Workbook != nil && strings.TrimSpace(view.Workbook.Name) != "" {
			meta = append(meta, "Workbook: "+view.Workbook.Name)
		}
		if view.Project != nil && strings.TrimSpace(view.Project.Name) != "" {
			meta = append(meta, "Project: "+view.Project.Name)
		}
		dt := normalizeDate(view.UpdatedAt)
		if dt == "" {
			dt = normalizeDate(view.CreatedAt)
		}
		rows = append(rows, Row{
			Title: title,
			Body:  strings.Join(meta, " | "),
			Date:  dt,
		})
	}
	return rows, nil
}

// 15. Stock Quotes via Finnhub (X-Finnhub-Token header, never URL token)
func fetchStocks(ctx context.Context, client *http.Client, token, resource string) ([]Row, error) {
	rawSymbols := strings.Split(resource, ",")
	if len(rawSymbols) == 0 || len(rawSymbols) > maxRows {
		return nil, errors.New("appfeeds stocks: specify between 1 and 10 ticker symbols")
	}
	seen := make(map[string]struct{}, len(rawSymbols))
	symbols := make([]string, 0, len(rawSymbols))
	for _, raw := range rawSymbols {
		sym := strings.ToUpper(strings.TrimSpace(raw))
		if !reStockSymbol.MatchString(sym) || strings.Contains(sym, "..") {
			return nil, errors.New("appfeeds stocks: invalid ticker symbol")
		}
		if _, dup := seen[sym]; dup {
			continue
		}
		seen[sym] = struct{}{}
		symbols = append(symbols, sym)
	}
	if len(symbols) == 0 {
		return nil, errors.New("appfeeds stocks: no valid ticker symbols")
	}

	headers := map[string]string{
		"X-Finnhub-Token": token,
	}
	rows := make([]Row, 0, len(symbols))
	for _, sym := range symbols {
		if err := ctx.Err(); err != nil {
			if errors.Is(err, context.Canceled) {
				return nil, fmt.Errorf("appfeeds stocks: %w", context.Canceled)
			}
			return nil, fmt.Errorf("appfeeds stocks: %w", context.DeadlineExceeded)
		}

		q := url.Values{}
		q.Set("symbol", sym)
		u := &url.URL{
			Scheme:   "https",
			Host:     "finnhub.io",
			Path:     "/api/v1/quote",
			RawQuery: q.Encode(),
		}
		var quote struct {
			Current       float64 `json:"c"`
			Change        float64 `json:"d"`
			PercentChange float64 `json:"dp"`
			High          float64 `json:"h"`
			Low           float64 `json:"l"`
			PrevClose     float64 `json:"pc"`
			Timestamp     int64   `json:"t"`
		}
		if err := doJSON(ctx, client, "stocks", http.MethodGet, u, headers, nil, token, &quote); err != nil {
			return nil, err
		}
		if !isFinite(quote.Current) || !isFinite(quote.Change) || !isFinite(quote.PercentChange) || !isFinite(quote.High) || !isFinite(quote.Low) {
			continue
		}
		if quote.Current == 0 && quote.PrevClose == 0 && quote.Timestamp == 0 {
			continue
		}
		body := fmt.Sprintf("%.2f (%+.2f / %+.2f%%) | H %.2f L %.2f",
			quote.Current, quote.Change, quote.PercentChange, quote.High, quote.Low)
		rows = append(rows, Row{
			Title: sym,
			Body:  body,
			Date:  formatUnixSeconds(quote.Timestamp),
		})
	}
	return rows, nil
}

func finalizeRows(rows []Row) []Row {
	if len(rows) > maxRows {
		rows = rows[:maxRows]
	}
	out := make([]Row, 0, len(rows))
	for _, r := range rows {
		sanitized := Row{
			Title: sanitizeText(r.Title, maxTitleRunes),
			Body:  sanitizeText(r.Body, maxBodyRunes),
			Date:  sanitizeText(r.Date, maxDateRunes),
		}
		if sanitized.Title == "" && sanitized.Body == "" {
			continue
		}
		out = append(out, sanitized)
	}
	return out
}

func firstLine(s string) string {
	cleaned := stripHTML(s)
	for _, line := range strings.Split(cleaned, "\n") {
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

func stripHTML(s string) string {
	if s == "" {
		return ""
	}
	s = reScriptStyle.ReplaceAllString(s, " ")
	s = stripTagsPass(s)
	s = html.UnescapeString(s)
	// Second pass catches tags that were HTML-entity-encoded in upstream payloads.
	s = reScriptStyle.ReplaceAllString(s, " ")
	s = stripTagsPass(s)
	return s
}

func stripTagsPass(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		if s[i] == '<' && i+1 < len(s) && isTagStartByte(s[i+1]) {
			if closeIdx := strings.IndexByte(s[i+1:], '>'); closeIdx >= 0 {
				b.WriteByte(' ')
				i += closeIdx + 1
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

func isTagStartByte(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c == '/' || c == '!' || c == '?'
}

func sanitizeText(s string, maxRunes int) string {
	if s == "" {
		return ""
	}
	s = stripHTML(s)
	var b strings.Builder
	b.Grow(len(s))
	prevSpace := true
	for _, r := range s {
		if r == '\n' || r == '\r' || r == '\t' || unicode.IsSpace(r) {
			if !prevSpace {
				b.WriteByte(' ')
				prevSpace = true
			}
			continue
		}
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			continue
		}
		b.WriteRune(r)
		prevSpace = false
	}
	out := strings.TrimSpace(b.String())
	if maxRunes <= 0 {
		return ""
	}
	runes := []rune(out)
	if len(runes) <= maxRunes {
		return out
	}
	if maxRunes <= 3 {
		return string(runes[:maxRunes])
	}
	return strings.TrimRightFunc(string(runes[:maxRunes-3]), unicode.IsSpace) + "..."
}

func normalizeDate(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	if parsed := tryParseDate(trimmed); parsed != "" {
		return parsed
	}
	return sanitizeText(trimmed, maxDateRunes)
}

func tryParseDate(s string) string {
	if len(s) == 10 {
		if t, err := time.Parse("2006-01-02", s); err == nil {
			return t.Format("2006-01-02")
		}
	}
	layouts := []string{
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02T15:04:05.000-0700",
		"2006-01-02T15:04:05-0700",
		"2006-01-02T15:04:05.9999999",
		"2006-01-02T15:04:05",
	}
	for _, layout := range layouts {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UTC().Format(time.RFC3339)
		}
	}
	return ""
}

func parseTimeUTC(s string) (time.Time, bool) {
	trimmed := strings.TrimSpace(s)
	if trimmed == "" {
		return time.Time{}, false
	}
	layouts := []string{
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02T15:04:05.000-0700",
		"2006-01-02T15:04:05-0700",
		"2006-01-02T15:04:05.9999999",
		"2006-01-02T15:04:05",
	}
	for _, layout := range layouts {
		if t, err := time.Parse(layout, trimmed); err == nil {
			return t.UTC(), true
		}
	}
	return time.Time{}, false
}

func formatCalendarWindow(startRaw, endRaw string, isAllDay bool) string {
	if isAllDay || (len(strings.TrimSpace(startRaw)) == 10 && tryParseDate(strings.TrimSpace(startRaw)) != "") {
		return "All day"
	}
	st, okStart := parseTimeUTC(startRaw)
	if !okStart {
		return ""
	}
	et, okEnd := parseTimeUTC(endRaw)
	if !okEnd {
		return st.Format("15:04 UTC")
	}
	if st.Format("2006-01-02") == et.Format("2006-01-02") {
		return st.Format("15:04") + "-" + et.Format("15:04") + " UTC"
	}
	return st.Format("2006-01-02 15:04") + " - " + et.Format("2006-01-02 15:04 UTC")
}

func formatUnixSeconds(sec int64) string {
	if sec <= 0 {
		return ""
	}
	return time.Unix(sec, 0).UTC().Format(time.RFC3339)
}

func formatUnixMillis(ms int64) string {
	if ms <= 0 {
		return ""
	}
	return time.UnixMilli(ms).UTC().Format(time.RFC3339)
}

func isFinite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}
