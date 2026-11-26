package databound

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestFetchAndParseJSONCSVRSSAndTemplate(t *testing.T) {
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
}
