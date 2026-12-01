package databound

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestFetchAndParseJSONCSVRSSAndTemplate(t *testing.T) {
	t.Setenv("WHYSIGNAGE_ALLOW_PRIVATE_URLS", "true")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/menu.json":
			_, _ = w.Write([]byte(`{"data":{"items":[{"dish":"Espresso","price":"1.50"},{"dish":"Cornetto","price":"1.80"}]}}`))
		case "/prices.csv":
			_, _ = w.Write([]byte("sku,price,currency\nLATTE,2.20,EUR\nTEA,1.90,EUR\n"))
		case "/feed.xml":
			_, _ = w.Write([]byte(`<?xml version="1.0"?><rss version="2.0"><channel><item><title>Apertura</title><link>https://x.local/1</link><description>Orario continuato</description></item></channel></rss>`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	ctx := context.Background()
	jsonRows, err := FetchAndParse(ctx, srv.Client(), SourceSpec{
		Kind:     "json_rest",
		URL:      srv.URL + "/menu.json",
		RootPath: "data.items",
	})
	if err != nil || len(jsonRows) != 2 || jsonRows[0]["dish"] != "Espresso" {
		t.Fatalf("JSON fetch unexpected: rows=%+v err=%v", jsonRows, err)
	}
	rendered := RenderTemplate("{{dish}}: EUR {{price}}", jsonRows[1])
	if rendered != "Cornetto: EUR 1.80" {
		t.Fatalf("unexpected template render: %q", rendered)
	}

	csvRows, err := FetchAndParse(ctx, srv.Client(), SourceSpec{Kind: "csv", URL: srv.URL + "/prices.csv"})
	if err != nil || len(csvRows) != 2 || csvRows[0]["sku"] != "LATTE" {
		t.Fatalf("CSV fetch unexpected: rows=%+v err=%v", csvRows, err)
	}

	rssRows, err := FetchAndParse(ctx, srv.Client(), SourceSpec{Kind: "rss", URL: srv.URL + "/feed.xml"})
	if err != nil || len(rssRows) != 1 || rssRows[0]["title"] != "Apertura" {
		t.Fatalf("RSS fetch unexpected: rows=%+v err=%v", rssRows, err)
	}

	gsRows, err := FetchAndParse(ctx, srv.Client(), SourceSpec{Kind: "google_sheets", URL: srv.URL + "/prices.csv"})
	if err != nil || len(gsRows) != 2 || gsRows[1]["sku"] != "TEA" {
		t.Fatalf("google_sheets fetch unexpected: rows=%+v err=%v", gsRows, err)
	}
}

func TestNormalizeGoogleSheetsCSVURL(t *testing.T) {
	u1, ok1 := NormalizeGoogleSheetsCSVURL("https://docs.google.com/spreadsheets/d/abc123_XYZ/edit#gid=456")
	if !ok1 || u1 != "https://docs.google.com/spreadsheets/d/abc123_XYZ/export?format=csv&gid=456" {
		t.Fatalf("unexpected normalized google sheets url with fragment gid: ok=%v url=%q", ok1, u1)
	}

	u2, ok2 := NormalizeGoogleSheetsCSVURL("https://docs.google.com/spreadsheets/d/sheet99/view?gid=7&usp=sharing")
	if !ok2 || u2 != "https://docs.google.com/spreadsheets/d/sheet99/export?format=csv&gid=7" {
		t.Fatalf("unexpected normalized google sheets url with query gid: ok=%v url=%q", ok2, u2)
	}

	u3, ok3 := NormalizeGoogleSheetsCSVURL("https://example.com/menu.csv")
	if ok3 || u3 != "https://example.com/menu.csv" {
		t.Fatalf("expected non-google url unchanged, got ok=%v url=%q", ok3, u3)
	}
}
