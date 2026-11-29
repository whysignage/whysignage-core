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

	"github.com/whysignage/whysignage-core/pkg/netguard"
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
		client = netguard.NewHTTPClient(10*time.Second, netguard.AllowPrivateURLs())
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
	if err := netguard.ValidateURL(targetURL, netguard.AllowPrivateURLs()); err != nil {
		return nil, fmt.Errorf("blocked databound URL: %w", err)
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

// ParseBytes decodes JSON, CSV (or Google Sheets CSV), RSS/Atom XML, or structured weather/transit/queue feeds into normalized map rows.
func ParseBytes(kind, rootPath string, raw []byte) ([]map[string]any, error) {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "csv", "google_sheets":
		return parseCSV(raw)
	case "rss":
		return parseRSS(raw)
	case "weather":
		return parseWeather(raw, rootPath)
	case "transit":
		return parseStructuredFeed(raw, rootPath, []string{"departures", "arrivals", "trips", "items", "data"}, normalizeTransitRow)
	case "queue":
		return parseStructuredFeed(raw, rootPath, []string{"tickets", "calls", "counters", "queue", "items", "data"}, normalizeQueueRow)
	default:
		return parseJSON(raw, rootPath)
	}
}

func wmoWeatherLabel(code float64) string {
	c := int(code)
	switch {
	case c == 0:
		return "Sereno"
	case c >= 1 && c <= 3:
		return "Parzialmente nuvoloso"
	case c == 45 || c == 48:
		return "Nebbia"
	case c >= 51 && c <= 67:
		return "Pioggia"
	case c >= 71 && c <= 77:
		return "Neve"
	case c >= 80 && c <= 82:
		return "Rovesci"
	case c >= 95:
		return "Temporale"
	default:
		return "Variabile"
	}
}

func parseWeather(raw []byte, rootPath string) ([]map[string]any, error) {
	if rootPath != "" {
		return parseJSON(raw, rootPath)
	}
	var root map[string]any
	if err := json.Unmarshal(raw, &root); err != nil {
		return parseJSON(raw, rootPath)
	}
	var rows []map[string]any
	if cur, ok := root["current"].(map[string]any); ok {
		rows = append(rows, map[string]any{
			"label":       "Adesso",
			"temperature": fmt.Sprintf("%.1f°C", toFloat(cur["temperature_2m"])),
			"wind_kmh":    fmt.Sprintf("%.0f km/h", toFloat(cur["wind_speed_10m"])),
			"humidity":    fmt.Sprintf("%.0f%%", toFloat(cur["relative_humidity_2m"])),
			"condition":   wmoWeatherLabel(toFloat(cur["weather_code"])),
		})
	} else if curW, ok := root["current_weather"].(map[string]any); ok {
		rows = append(rows, map[string]any{
			"label":       "Adesso",
			"temperature": fmt.Sprintf("%.1f°C", toFloat(curW["temperature"])),
			"wind_kmh":    fmt.Sprintf("%.0f km/h", toFloat(curW["windspeed"])),
			"condition":   wmoWeatherLabel(toFloat(curW["weathercode"])),
		})
	}
	if daily, ok := root["daily"].(map[string]any); ok {
		if times, okT := daily["time"].([]any); okT {
			tmax, _ := daily["temperature_2m_max"].([]any)
			tmin, _ := daily["temperature_2m_min"].([]any)
			wcode, _ := daily["weather_code"].([]any)
			for i, d := range times {
				row := map[string]any{"label": fmt.Sprint(d)}
				if i < len(tmax) && i < len(tmin) {
					row["temperature"] = fmt.Sprintf("%.0f° / %.0f°C", toFloat(tmin[i]), toFloat(tmax[i]))
				} else if i < len(tmax) {
					row["temperature"] = fmt.Sprintf("%.1f°C", toFloat(tmax[i]))
				}
				if i < len(wcode) {
					row["condition"] = wmoWeatherLabel(toFloat(wcode[i]))
				}
				rows = append(rows, row)
			}
		}
	}
	if len(rows) > 0 {
		return rows, nil
	}
	return parseJSON(raw, rootPath)
}

func toFloat(v any) float64 {
	if f, ok := v.(float64); ok {
		return f
	}
	return 0
}

func parseStructuredFeed(
	raw []byte,
	rootPath string,
	candidateKeys []string,
	normalize func(map[string]any) map[string]any,
) ([]map[string]any, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || (trimmed[0] != '{' && trimmed[0] != '[') {
		return parseCSV(raw)
	}
	if rootPath != "" {
		rows, err := parseJSON(raw, rootPath)
		if err != nil {
			return nil, err
		}
		for i, r := range rows {
			rows[i] = normalize(r)
		}
		return rows, nil
	}
	var parsed any
	if err := json.Unmarshal(trimmed, &parsed); err != nil {
		return nil, err
	}
	if obj, ok := parsed.(map[string]any); ok {
		for _, k := range candidateKeys {
			if _, exists := obj[k]; exists {
				rows, err := parseJSON(trimmed, k)
				if err == nil {
					for i, r := range rows {
						rows[i] = normalize(r)
					}
					return rows, nil
				}
			}
		}
	}
	rows, err := parseJSON(trimmed, "")
	if err != nil {
		return nil, err
	}
	for i, r := range rows {
		rows[i] = normalize(r)
	}
	return rows, nil
}

func firstNonEmpty(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if v, ok := m[k]; ok && v != nil {
			s := strings.TrimSpace(fmt.Sprint(v))
			if s != "" && s != "<nil>" {
				return s
			}
		}
	}
	return ""
}

func normalizeTransitRow(m map[string]any) map[string]any {
	line := firstNonEmpty(m, "line", "linea", "route", "route_short_name", "train", "flight")
	dest := firstNonEmpty(m, "destination", "destinazione", "headsign", "to", "stop_name")
	eta := firstNonEmpty(m, "eta", "orario", "departure_time", "arrival_time", "time", "due_min")
	plat := firstNonEmpty(m, "platform", "binario", "gate", "stop")
	status := firstNonEmpty(m, "status", "stato", "delay")
	if line == "" && dest == "" && eta == "" {
		return m
	}
	out := map[string]any{}
	if line != "" {
		out["line"] = line
	}
	if dest != "" {
		out["destination"] = dest
	}
	if eta != "" {
		out["eta"] = eta
	}
	if plat != "" {
		out["platform"] = plat
	}
	if status != "" {
		out["status"] = status
	}
	return out
}

func normalizeQueueRow(m map[string]any) map[string]any {
	ticket := firstNonEmpty(m, "ticket", "number", "turno", "code", "call_number")
	counter := firstNonEmpty(m, "counter", "sportello", "desk", "window", "room")
	service := firstNonEmpty(m, "service", "servizio", "department", "category")
	status := firstNonEmpty(m, "status", "stato", "state")
	if ticket == "" && counter == "" && service == "" {
		return m
	}
	out := map[string]any{}
	if ticket != "" {
		out["ticket"] = ticket
	}
	if counter != "" {
		out["counter"] = counter
	}
	if service != "" {
		out["service"] = service
	}
	if status != "" {
		out["status"] = status
	}
	return out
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
