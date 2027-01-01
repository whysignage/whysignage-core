package api

import (
	"context"
	"encoding/xml"
	"errors"
	"io"
	"net/http"
	"regexp"
	"sync"
	"time"
)

// Use the fixed ECB feed only. Keep the published decimal strings intact.
const ecbDailyURL = "https://www.ecb.europa.eu/stats/eurofxref/eurofxref-daily.xml"

type referenceRates struct {
	Date  string            `json:"date"`
	Rates map[string]string `json:"rates"`
}
type ratesCache struct {
	mu    sync.Mutex
	until time.Time
	value *referenceRates
}

var isoCurrency = regexp.MustCompile("^[A-Z]{3}$")
var decimalRate = regexp.MustCompile(`^[0-9]+(\.[0-9]+)?$`)

func readRates(ctx context.Context, client *http.Client) (*referenceRates, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, ecbDailyURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "WhySignage/1 (+https://whysignage.com)")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, errors.New("ECB unavailable")
	}
	var feed struct {
		Day struct {
			Date string `xml:"time,attr"`
			Rows []struct {
				Code  string `xml:"currency,attr"`
				Value string `xml:"rate,attr"`
			} `xml:"Cube"`
		} `xml:"Cube>Cube"`
	}
	if err = xml.NewDecoder(io.LimitReader(resp.Body, 256<<10)).Decode(&feed); err != nil {
		return nil, err
	}
	if _, err = time.Parse("2006-01-02", feed.Day.Date); err != nil {
		return nil, err
	}
	r := &referenceRates{Date: feed.Day.Date, Rates: map[string]string{}}
	for _, row := range feed.Day.Rows {
		if isoCurrency.MatchString(row.Code) && decimalRate.MatchString(row.Value) {
			r.Rates[row.Code] = row.Value
		}
	}
	if len(r.Rates) == 0 {
		return nil, errors.New("empty ECB feed")
	}
	return r, nil
}

func (c *ratesCache) get(ctx context.Context, client *http.Client) *referenceRates {
	c.mu.Lock()
	defer c.mu.Unlock()
	if time.Now().Before(c.until) {
		return c.value
	}
	value, err := readRates(ctx, client)
	if ctx.Err() != nil {
		return nil
	}
	c.value = value
	c.until = time.Now().Add(time.Hour)
	if err != nil {
		c.until = time.Now().Add(5 * time.Minute)
	}
	return value
}
func (s *Server) handleReferenceRates(w http.ResponseWriter, r *http.Request) {
	client := &http.Client{Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	rates := s.exchangeRates.get(r.Context(), client)
	if rates == nil {
		writeError(w, http.StatusServiceUnavailable, "ECB unavailable")
		return
	}
	w.Header().Set("Cache-Control", "public, max-age=900")
	writeJSON(w, http.StatusOK, rates)
}
