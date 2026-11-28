package databound

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

var (
	placeholderRe  = regexp.MustCompile(`\{\{\s*([a-zA-Z0-9_.-]+)\s*\}\}`)
	googleSheetRe  = regexp.MustCompile(`^/spreadsheets/d/([a-zA-Z0-9_-]+)`)
)

// NormalizeGoogleSheetsCSVURL rewrites a standard Google Sheets browser URL
// into its public CSV export endpoint while preserving any gid sheet selector.
func NormalizeGoogleSheetsCSVURL(rawURL string) (string, bool) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return rawURL, false
	}
	if !strings.EqualFold(u.Host, "docs.google.com") {
		return rawURL, false
	}
	m := googleSheetRe.FindStringSubmatch(u.Path)
	if len(m) != 2 {
		return rawURL, false
	}
	sheetID := m[1]
	gid := u.Query().Get("gid")
	if gid == "" && strings.Contains(u.Fragment, "gid=") {
		if fragVals, fErr := url.ParseQuery(strings.ReplaceAll(u.Fragment, "&", "&")); fErr == nil {
			gid = fragVals.Get("gid")
		}
	}
	out := "https://docs.google.com/spreadsheets/d/" + sheetID + "/export?format=csv"
	if gid != "" {
		out += "&gid=" + url.QueryEscape(gid)
	}
	return out, true
}

// SourceSpec configures a dynamic external data source for Data-Bound signage widgets.
type SourceSpec struct {
	Kind     string            `json:"kind"` // json_rest, csv, rss
	URL      string            `json:"url"`
	RootPath string            `json:"root_path,omitempty"` // dot path inside JSON object (e.g. "data.items")
	Headers  map[string]string `json:"headers,omitempty"`
}

// FetchAndParse fetches URL and normalizes rows into []map[string]any.
func FetchAndParse(ctx context.Context, client *http.Client, spec SourceSpec) ([]map[string]any, error) {
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	if strings.TrimSpace(spec.URL) == "" {
		return nil, fmt.Errorf("databound source URL is required")
	}
	targetURL := spec.URL
	if strings.EqualFold(spec.Kind, "google_sheets") || strings.EqualFold(spec.Kind, "csv") {
		if norm, ok := NormalizeGoogleSheetsCSVURL(targetURL); ok {
			targetURL = norm
		}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return nil, err
	}
	for k, v := range spec.Headers {
		req.Header.Set(k, v)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("databound upstream status %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	return ParseBytes(spec.Kind, spec.RootPath, raw)
}

// ParseBytes decodes JSON, CSV (or Google Sheets CSV), or RSS/Atom XML bytes into normalized map rows.
func ParseBytes(kind, rootPath string, raw []byte) ([]map[string]any, error) {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "csv", "google_sheets":
		return parseCSV(raw)
	case "rss":
		return parseRSS(raw)
	default:
		return parseJSON(raw, rootPath)
	}
}

func parseJSON(raw []byte, rootPath string) ([]map[string]any, error) {
	var parsed any
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, err
	}
	if rootPath != "" {
		for _, seg := range strings.Split(rootPath, ".") {
			m, ok := parsed.(map[string]any)
			if !ok {
				return nil, fmt.Errorf("root_path segment %q not an object", seg)
			}
			parsed = m[seg]
		}
	}
	arr, ok := parsed.([]any)
	if !ok {
		if single, okMap := parsed.(map[string]any); okMap {
			return []map[string]any{single}, nil
		}
		return nil, fmt.Errorf("expected JSON array or object at root")
	}
	rows := make([]map[string]any, 0, len(arr))
	for _, el := range arr {
		if m, ok := el.(map[string]any); ok {
			rows = append(rows, m)
		}
	}
	return rows, nil
}

func parseCSV(raw []byte) ([]map[string]any, error) {
	r := csv.NewReader(bytes.NewReader(bytes.TrimSpace(raw)))
	records, err := r.ReadAll()
	if err != nil {
		return nil, err
	}
	if len(records) == 0 {
		return []map[string]any{}, nil
	}
	headers := records[0]
	rows := make([]map[string]any, 0, len(records)-1)
	for _, rec := range records[1:] {
		m := make(map[string]any, len(headers))
		for i, h := range headers {
			key := strings.TrimSpace(h)
			if key == "" {
				continue
			}
			val := ""
			if i < len(rec) {
				val = strings.TrimSpace(rec[i])
			}
			m[key] = val
		}
		rows = append(rows, m)
	}
	return rows, nil
}

func parseRSS(raw []byte) ([]map[string]any, error) {
	var rssDoc struct {
		Channel struct {
			Items []struct {
				Title       string `xml:"title"`
				Link        string `xml:"link"`
				Description string `xml:"description"`
				PubDate     string `xml:"pubDate"`
			} `xml:"item"`
		} `xml:"channel"`
	}
	if err := xml.Unmarshal(raw, &rssDoc); err == nil && len(rssDoc.Channel.Items) > 0 {
		rows := make([]map[string]any, 0, len(rssDoc.Channel.Items))
		for _, it := range rssDoc.Channel.Items {
			rows = append(rows, map[string]any{
				"title":       strings.TrimSpace(it.Title),
				"link":        strings.TrimSpace(it.Link),
				"description": strings.TrimSpace(it.Description),
				"pubDate":     strings.TrimSpace(it.PubDate),
			})
		}
		return rows, nil
	}
	var atomDoc struct {
		Entries []struct {
			Title   string `xml:"title"`
			Updated string `xml:"updated"`
			Summary string `xml:"summary"`
		} `xml:"entry"`
	}
	if err := xml.Unmarshal(raw, &atomDoc); err != nil {
		return nil, err
	}
	rows := make([]map[string]any, 0, len(atomDoc.Entries))
	for _, e := range atomDoc.Entries {
		rows = append(rows, map[string]any{
			"title":   strings.TrimSpace(e.Title),
			"updated": strings.TrimSpace(e.Updated),
			"summary": strings.TrimSpace(e.Summary),
		})
	}
	return rows, nil
}

// RenderTemplate substitutes {{field}} placeholders using values from row.
func RenderTemplate(tmpl string, row map[string]any) string {
	return placeholderRe.ReplaceAllStringFunc(tmpl, func(match string) string {
		sub := placeholderRe.FindStringSubmatch(match)
		if len(sub) != 2 {
			return match
		}
		if v, ok := row[sub[1]]; ok && v != nil {
			return fmt.Sprint(v)
		}
		return ""
	})
}
