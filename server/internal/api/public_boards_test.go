package api

import (
	"context"
	"net/http"
	"os"
	"testing"
	"time"
)

func TestOpenBoards(t *testing.T) {
	now := time.Date(2027, 1, 1, 13, 0, 0, 0, time.UTC)
	cases := []struct{ id, area, body, expected string }{
		{"sun", "Roma", `{"properties":{"body":"Sun","sunrise":{"time":"2027-01-01T06:37+00:00"},"solarnoon":{"time":"2027-01-01T11:13+00:00"},"sunset":{"time":"2027-01-01T15:49+00:00"}}}`, "07:37"},
		{"holidays", "scotland", `{"scotland":{"events":[{"title":"past","date":"2026-03-16"},{"title":"New Year","date":"2027-01-01"}]}}`, "2027-01-01"},
		{"quakes", "world", `{"features":[{"properties":{"type":"earthquake","net":"ak","time":100000,"mag":6}},{"properties":{"type":"earthquake","net":"us","time":200000,"mag":5.2}}]}`, "M 5.2"},
		{"jobs", "IT", `{"id":["geo","time"],"size":[1,3],"value":{"0":6,"1":5.9},"dimension":{"time":{"category":{"index":{"2026-09":0,"2026-10":1,"2026-11":2}}}}}`, "5.9"},
		{"population", "ES", `{"id":["time"],"size":[1],"value":{"0":49000000},"dimension":{"time":{"category":{"index":{"2026":0}}}}}`, "49000000"},
	}
	for _, c := range cases {
		t.Run(c.id, func(t *testing.T) {
			if _, ok := boardURL(c.id, "invalid", now); ok {
				t.Fatal("unlisted area accepted")
			}
			b, ok := boardURL(c.id, c.area, now)
			if !ok {
				t.Fatal("unknown preset")
			}
			d, err := parsePublicBoard(c.id, c.area, []byte(c.body), now)
			if err != nil || len(d.Rows) == 0 || d.Rows[0][1] != c.expected {
				t.Fatalf("%v %v", d, err)
			}
			if _, err = parsePublicBoard(c.id, c.area, []byte("{}"), now); err == nil {
				t.Fatal("empty response accepted")
			}
			if os.Getenv("WHY_OPEN_LIVE") == "1" {
				b, _ = boardURL(c.id, c.area, time.Now())
				d, err = fetchBoard(context.Background(), &http.Client{Timeout: 12 * time.Second}, c.id, c.area, b, time.Now())
				if err != nil {
					t.Fatal(err)
				}
				t.Logf("%s %+v", c.id, d)
			}
		})
	}
}
