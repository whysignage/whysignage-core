package api

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	_ "time/tzdata"
)

// All cache keys and upstream URLs come from this finite catalog, never from user supplied URLs.
type boardCache struct{ entries sync.Map }
type boardEntry struct {
	mu    sync.Mutex
	until time.Time
	value *publicBoard
}
type publicBoard struct {
	Date string      `json:"date"`
	Rows [][2]string `json:"rows"`
}
type boardSource struct {
	endpoint string
	ttl      time.Duration
	key      string
}

var sunCities = map[string][3]string{
	"Roma":                   {"41.9028", "12.4964", "Europe/Rome"},
	"Milano":                 {"45.4642", "9.1900", "Europe/Rome"},
	"Torino":                 {"45.0703", "7.6869", "Europe/Rome"},
	"Venezia":                {"45.4408", "12.3155", "Europe/Rome"},
	"Bologna":                {"44.4949", "11.3426", "Europe/Rome"},
	"Firenze":                {"43.7696", "11.2558", "Europe/Rome"},
	"Napoli":                 {"40.8518", "14.2681", "Europe/Rome"},
	"Bari":                   {"41.1171", "16.8719", "Europe/Rome"},
	"Palermo":                {"38.1157", "13.3615", "Europe/Rome"},
	"Cagliari":               {"39.2238", "9.1217", "Europe/Rome"},
	"Santa Cruz de Tenerife": {"28.4636", "-16.2518", "Atlantic/Canary"},
	"Madrid":                 {"40.4168", "-3.7038", "Europe/Madrid"},
	"Barcelona":              {"41.3874", "2.1686", "Europe/Madrid"},
	"Paris":                  {"48.8566", "2.3522", "Europe/Paris"},
	"Berlin":                 {"52.5200", "13.4050", "Europe/Berlin"},
	"London":                 {"51.5074", "-0.1278", "Europe/London"},
}

const statsBase = "https://ec.europa.eu/eurostat/api/dissemination/statistics/1.0/data/"

func boardURL(source, area string, now time.Time) (boardSource, bool) {
	var b boardSource
	switch source {
	case "sun":
		city, ok := sunCities[area]
		if !ok {
			return b, false
		}
		loc, err := time.LoadLocation(city[2])
		if err != nil {
			return b, false
		}
		day := now.In(loc).Format(time.DateOnly)
		b = boardSource{"https://api.met.no/weatherapi/sunrise/3.0/sun?lat=" + city[0] + "&lon=" + city[1] + "&date=" + day, 3 * time.Hour, "sun/" + area}
	case "holidays":
		if area != "england-and-wales" && area != "scotland" && area != "northern-ireland" {
			return b, false
		}
		b = boardSource{"https://www.gov.uk/bank-holidays.json", 6 * time.Hour, "holidays/" + area}
	case "quakes":
		if area != "world" {
			return b, false
		}
		b = boardSource{"https://earthquake.usgs.gov/earthquakes/feed/v1.0/summary/4.5_day.geojson", 5 * time.Minute, "quakes"}
	case "jobs", "population":
		if len(area) != 2 || !strings.Contains(" IT ES FR DE PT NL BE AT PL IE FI SE DK CZ EL ", " "+area+" ") {
			return b, false
		}
		path := "demo_pjan?sex=T&age=TOTAL"
		if source == "jobs" {
			path = "une_rt_m?sex=T&age=TOTAL&unit=PC_ACT&s_adj=SA"
		}
		b = boardSource{statsBase + path + "&geo=" + url.QueryEscape(area) + "&lastTimePeriod=6", 12 * time.Hour, source + "/" + area}
	default:
		return b, false
	}
	return b, true
}
func parsePublicBoard(source, area string, raw []byte, now time.Time) (*publicBoard, error) {
	invalid := fmt.Errorf("invalid %s data", source)
	result := &publicBoard{Date: now.UTC().Format("2006-01-02 15:04 UTC"), Rows: [][2]string{}}
	add := func(label, value string) { result.Rows = append(result.Rows, [2]string{label, value}) }
	switch source {
	case "sun":
		var feed struct {
			Properties map[string]json.RawMessage
		}
		if json.Unmarshal(raw, &feed) != nil {
			return nil, invalid
		}
		loc, err := time.LoadLocation(sunCities[area][2])
		if err != nil {
			return nil, err
		}
		result.Date = now.In(loc).Format(time.DateOnly)
		for _, key := range []string{"sunrise", "solarnoon", "sunset"} {
			var event struct{ Time string }
			if json.Unmarshal(feed.Properties[key], &event) != nil {
				return nil, invalid
			}
			t, err := time.Parse("2006-01-02T15:04Z07:00", event.Time)
			if err != nil {
				t, err = time.Parse(time.RFC3339, event.Time)
			}
			if err != nil || t.In(loc).Format(time.DateOnly) != result.Date {
				return nil, invalid
			}
			add(key, t.In(loc).Format("15:04"))
		}
	case "holidays":
		var feed map[string]struct {
			Events []struct{ Title, Date string }
		}
		if json.Unmarshal(raw, &feed) != nil || len(feed[area].Events) == 0 {
			return nil, invalid
		}
		loc, _ := time.LoadLocation("Europe/London")
		result.Date = now.In(loc).Format(time.DateOnly)
		for _, e := range feed[area].Events {
			if _, err := time.Parse(time.DateOnly, e.Date); err == nil && e.Date >= result.Date && e.Title != "" {
				add(e.Title, e.Date)
			}
			if len(result.Rows) == 6 {
				break
			}
		}
	case "quakes":
		var feed struct {
			Features []struct {
				Properties struct {
					Net, Place, Type string
					Mag              *float64
					Time             int64
				}
			}
		}
		if json.Unmarshal(raw, &feed) != nil || feed.Features == nil {
			return nil, invalid
		}
		for _, e := range feed.Features {
			p := e.Properties
			if p.Net != "us" || p.Type != "earthquake" || p.Mag == nil || *p.Mag < 4.5 || p.Time <= 0 {
				continue
			}
			add(time.UnixMilli(p.Time).UTC().Format("15:04")+" UTC   "+p.Place, fmt.Sprintf("M %.1f", *p.Mag))
			if len(result.Rows) == 6 {
				break
			}
		}
	case "jobs", "population":
		var feed struct {
			Value     map[string]json.Number
			Dimension map[string]struct {
				Category struct{ Index map[string]int }
			}
			Size   []int
			ID     []string
			Status map[string]string
		}
		if json.Unmarshal(raw, &feed) != nil || len(feed.ID) == 0 || len(feed.Size) != len(feed.ID) || feed.ID[len(feed.ID)-1] != "time" {
			return nil, invalid
		}
		for _, size := range feed.Size[:len(feed.Size)-1] {
			if size != 1 {
				return nil, invalid
			}
		}
		for period, index := range feed.Dimension["time"].Category.Index {
			k := strconv.Itoa(index)
			if v, ok := feed.Value[k]; ok && v != "" {
				label := period
				if flag := feed.Status[k]; flag != "" {
					label += " (" + flag + ")"
				}
				add(label, v.String())
			}
		}
		if len(result.Rows) == 0 {
			return nil, invalid
		}
		sort.Slice(result.Rows, func(i, j int) bool { return result.Rows[i][0] > result.Rows[j][0] })
	default:
		return nil, invalid
	}
	return result, nil
}
func fetchBoard(ctx context.Context, client *http.Client, source, area string, b boardSource, now time.Time) (*publicBoard, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", b.endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "WhySignage/1 (+https://whysignage.com)")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("public feed HTTP %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return nil, err
	}
	return parsePublicBoard(source, area, raw, now)
}
func (s *Server) handlePublicBoard(w http.ResponseWriter, r *http.Request) {
	source, area := r.PathValue("source"), r.PathValue("area")
	now := time.Now()
	b, ok := boardURL(source, area, now)
	if !ok {
		http.NotFound(w, r)
		return
	}
	item, _ := s.openData.entries.LoadOrStore(b.key, &boardEntry{})
	entry := item.(*boardEntry)
	entry.mu.Lock()
	if !now.Before(entry.until) {
		client := &http.Client{Timeout: 7 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		value, err := fetchBoard(r.Context(), client, source, area, b, now)
		if r.Context().Err() != nil {
			entry.mu.Unlock()
			return
		}
		entry.value = value
		entry.until = now.Add(b.ttl)
		if err != nil {
			entry.until = now.Add(time.Minute)
		}
		if source == "sun" || source == "holidays" {
			tz := "Europe/London"
			if source == "sun" {
				tz = sunCities[area][2]
			}
			loc, _ := time.LoadLocation(tz)
			t := now.In(loc)
			midnight := time.Date(t.Year(), t.Month(), t.Day()+1, 0, 0, 0, 0, loc)
			if midnight.Before(entry.until) {
				entry.until = midnight
			}
		}
	}
	result := entry.value
	entry.mu.Unlock()
	if result == nil {
		writeError(w, http.StatusServiceUnavailable, "Source unavailable")
		return
	}
	writeJSON(w, http.StatusOK, result)
}
