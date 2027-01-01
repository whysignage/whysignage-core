package api

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

type dailyRatesTransport struct{ calls int }

func (d *dailyRatesTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	d.calls++
	if req.URL.String() != ecbDailyURL {
		panic("unexpected exchange endpoint")
	}
	const feed = `<gesmes:Envelope xmlns:gesmes="http://www.gesmes.org/xml/2002-08-01" xmlns="http://www.ecb.int/vocabulary/2002-08-01/eurofxref"><Cube><Cube time="2026-12-30"><Cube currency="USD" rate="1.2300"/><Cube currency="GBP" rate="0.85000"/></Cube></Cube></gesmes:Envelope>`
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(feed))}, nil
}
func TestDailyReferenceRates(t *testing.T) {
	transport := new(dailyRatesTransport)
	client := &http.Client{Transport: transport}
	cache := new(ratesCache)
	for i := 0; i < 2; i++ {
		r := cache.get(context.Background(), client)
		if r == nil || r.Rates["GBP"] != "0.85000" || r.Rates["USD"] != "1.2300" || r.Date != "2026-12-30" {
			t.Fatal(r)
		}
	}
	if transport.calls != 1 {
		t.Fatal(transport.calls)
	}
}
