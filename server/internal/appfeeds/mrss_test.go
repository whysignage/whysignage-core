package appfeeds

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestParseMRSS_EnclosuresAndMediaGroups(t *testing.T) {
	const feed = `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0" xmlns:media="http://search.yahoo.com/mrss/" xmlns:itunes="http://www.itunes.com/dtds/podcast-1.0.dtd">
  <channel>
    <title>Lobby Signage</title>
    <item>
      <enclosure url="https://cdn.example.com/slides/welcome.jpg" length="12345" type="image/jpeg"/>
      <title>Welcome Slide</title>
    </item>
    <item>
      <title>Promo Clip</title>
      <media:content url="https://cdn.example.com/video/promo.mp4" type="video/mp4" medium="video" duration="45">
        <media:title>Spring Promo</media:title>
      </media:content>
    </item>
    <item>
      <title>Campaign Bundle</title>
      <media:group>
        <media:title>Grouped Assets</media:title>
        <media:content url="https://cdn.example.com/group/poster.webp" duration="15"/>
        <media:content url="https://cdn.example.com/group/spot.webm" type="video/webm; codecs=vp9" duration="01:10">
          <media:title>Spot HD</media:title>
        </media:content>
      </media:group>
    </item>
    <item>
      <title>Ambient Track</title>
      <itunes:duration>02:05</itunes:duration>
      <enclosure url="https://cdn.example.com/audio/lounge.mp3" type="audio/mpeg"/>
    </item>
  </channel>
</rss>`

	got, err := ParseMRSS(strings.NewReader(feed))
	if err != nil {
		t.Fatalf("ParseMRSS returned unexpected error: %v", err)
	}

	want := []MediaEntry{
		{
			Title:   "Welcome Slide",
			URL:     "https://cdn.example.com/slides/welcome.jpg",
			MIME:    "image/jpeg",
			Seconds: defaultImageSeconds,
		},
		{
			Title:   "Spring Promo",
			URL:     "https://cdn.example.com/video/promo.mp4",
			MIME:    "video/mp4",
			Seconds: 45,
		},
		{
			Title:   "Grouped Assets",
			URL:     "https://cdn.example.com/group/poster.webp",
			MIME:    "image/webp",
			Seconds: 15,
		},
		{
			Title:   "Spot HD",
			URL:     "https://cdn.example.com/group/spot.webm",
			MIME:    "video/webm",
			Seconds: 70,
		},
		{
			Title:   "Ambient Track",
			URL:     "https://cdn.example.com/audio/lounge.mp3",
			MIME:    "audio/mpeg",
			Seconds: 125,
		},
	}

	if len(got) != len(want) {
		t.Fatalf("got %d entries, want %d: %+v", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("entry[%d] = %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestParseMRSS_RejectsUnsafeURLs(t *testing.T) {
	badURLs := []string{
		"http://cdn.example.com/insecure.jpg",
		"javascript:alert(1)",
		"JAVASCRIPT:void(0)",
		"data:image/png;base64,AAAA",
		"file:///etc/hosts",
		"/relative/slide.jpg",
		"//cdn.example.com/scheme-relative.jpg",
		"https://alice@cdn.example.com/cred1.jpg",
		"https://u:x@cdn.example.com/cred2.jpg",
		"https://@cdn.example.com/cred3.jpg",
		"https://127.0.0.1/loopback.jpg",
		"https://8.8.8.8/raw-ipv4.jpg",
		"https://10.0.0.1/private-a.jpg",
		"https://192.168.1.50/private-c.jpg",
		"https://169.254.169.254/metadata.jpg",
		"https://[::1]/ipv6-loopback.jpg",
		"https://[2001:db8::1]/ipv6-raw.jpg",
		"https://[fe80::1%25en0]/ipv6-zone.jpg",
		"https://2130706433/int-ip.jpg",
		"https://0177.0.0.1/octal-ip.jpg",
		"https://0x7f.0.0.1/hex-ip.jpg",
		"https://127.1/short-ip.jpg",
		"https://localhost/local1.jpg",
		"https://localhost./local2.jpg",
		"https://sub.localhost/local3.jpg",
		"https://display.local/mdns.jpg",
		"https://metadata.google.internal/cloud.jpg",
		"https://nas.home.arpa/home.jpg",
		"https://router.lan/lan.jpg",
		"https://intranet/single-label.jpg",
		"https://server.localdomain/localdom.jpg",
		"https://cdn.example.com\\@evil.example.org/backslash.jpg",
	}

	var b strings.Builder
	b.WriteString(`<rss version="2.0" xmlns:media="http://search.yahoo.com/mrss/"><channel>`)
	for i, u := range badURLs {
		fmt.Fprintf(&b, `<item><title>Bad %d</title><enclosure url="%s" type="image/jpeg"/></item>`, i, u)
	}
	b.WriteString(`<item><title>Safe</title><enclosure url="https://cdn.example.com:8443/ok.png" type="image/png"/></item>`)
	b.WriteString(`</channel></rss>`)

	got, err := ParseMRSS(strings.NewReader(b.String()))
	if err != nil {
		t.Fatalf("ParseMRSS returned error: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("got %d entries, want 1: %+v", len(got), got)
	}
	if got[0].URL != "https://cdn.example.com:8443/ok.png" {
		t.Errorf("got URL %q, want safe URL", got[0].URL)
	}
}

func TestParseMRSS_DedupeAndEnrich(t *testing.T) {
	const feed = `<rss version="2.0" xmlns:media="http://search.yahoo.com/mrss/">
  <channel>
    <item>
      <title>Duplicate Asset</title>
      <enclosure url="HTTPS://CDN.EXAMPLE.COM:443/media/clip.mp4#top" type="video/mp4"/>
      <media:content url="https://cdn.example.com/media/clip.mp4" type="video/mp4" duration="22"/>
    </item>
    <item>
      <title>Second Copy</title>
      <media:content url="https://cdn.example.com/media/clip.mp4" type="video/mp4" duration="99"/>
    </item>
  </channel>
</rss>`

	got, err := ParseMRSS(strings.NewReader(feed))
	if err != nil {
		t.Fatalf("ParseMRSS error: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("got %d entries, want 1: %+v", len(got), got)
	}
	if got[0].URL != "https://cdn.example.com/media/clip.mp4" {
		t.Errorf("normalized URL = %q", got[0].URL)
	}
	if got[0].Seconds != 22 {
		t.Errorf("Seconds = %d, want 22", got[0].Seconds)
	}
	if got[0].Title != "Duplicate Asset" {
		t.Errorf("Title = %q, want Duplicate Asset", got[0].Title)
	}
}

func TestParseMRSS_ConservativeMIMEAndDurations(t *testing.T) {
	const feed = `<rss version="2.0" xmlns:media="http://search.yahoo.com/mrss/">
  <channel>
    <item>
      <title>Inferred Image</title>
      <media:content url="https://cdn.example.com/a.PNG?v=2" duration="0"/>
    </item>
    <item>
      <title>Octet Stream Audio</title>
      <media:content url="https://cdn.example.com/b.ogg" type="application/octet-stream" duration="-5"/>
    </item>
    <item>
      <title>Clamped Video</title>
      <media:content url="https://cdn.example.com/c.mp4" duration="999999"/>
    </item>
    <item>
      <title>Decimal Duration</title>
      <media:content url="https://cdn.example.com/d.jpg" duration="12.6"/>
    </item>
    <item>
      <title>Rejected HTML</title>
      <media:content url="https://cdn.example.com/page.html" type="text/html"/>
    </item>
    <item>
      <title>Rejected Unknown Ext</title>
      <media:content url="https://cdn.example.com/archive.bin"/>
    </item>
    <item>
      <title>Rejected SVG Ext</title>
      <media:content url="https://cdn.example.com/vector.svg"/>
    </item>
    <item>
      <title>Rejected Document Medium</title>
      <media:content url="https://cdn.example.com/doc.jpg" medium="document"/>
    </item>
  </channel>
</rss>`

	got, err := ParseMRSS(strings.NewReader(feed))
	if err != nil {
		t.Fatalf("ParseMRSS error: %v", err)
	}
	want := []MediaEntry{
		{Title: "Inferred Image", URL: "https://cdn.example.com/a.PNG?v=2", MIME: "image/png", Seconds: defaultImageSeconds},
		{Title: "Octet Stream Audio", URL: "https://cdn.example.com/b.ogg", MIME: "audio/ogg", Seconds: defaultAudioSeconds},
		{Title: "Clamped Video", URL: "https://cdn.example.com/c.mp4", MIME: "video/mp4", Seconds: maxMediaSeconds},
		{Title: "Decimal Duration", URL: "https://cdn.example.com/d.jpg", MIME: "image/jpeg", Seconds: 13},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d entries, want %d: %+v", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("entry[%d] = %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestParseMRSS_BoundsAndCaps(t *testing.T) {
	t.Run("nil reader", func(t *testing.T) {
		if _, err := ParseMRSS(nil); err == nil {
			t.Fatal("expected error for nil reader")
		}
	})

	t.Run("non-feed root rejected", func(t *testing.T) {
		if _, err := ParseMRSS(strings.NewReader(`<html><body>nope</body></html>`)); !errors.Is(err, ErrInvalidFeed) {
			t.Fatalf("got err=%v, want ErrInvalidFeed", err)
		}
	})

	t.Run("entity directive rejected", func(t *testing.T) {
		const doc = `<!DOCTYPE rss [<!ENTITY x "boom">]><rss version="2.0"><channel></channel></rss>`
		if _, err := ParseMRSS(strings.NewReader(doc)); !errors.Is(err, ErrInvalidFeed) {
			t.Fatalf("got err=%v, want ErrInvalidFeed", err)
		}
	})

	t.Run("depth limit enforced", func(t *testing.T) {
		var b strings.Builder
		b.WriteString(`<rss version="2.0">`)
		for i := 0; i < maxXMLDepth+2; i++ {
			b.WriteString(`<a>`)
		}
		for i := 0; i < maxXMLDepth+2; i++ {
			b.WriteString(`</a>`)
		}
		b.WriteString(`</rss>`)
		if _, err := ParseMRSS(strings.NewReader(b.String())); !errors.Is(err, ErrXMLDepthLimit) {
			t.Fatalf("got err=%v, want ErrXMLDepthLimit", err)
		}
	})

	t.Run("byte size limit enforced", func(t *testing.T) {
		huge := `<rss version="2.0"><channel><description>` + strings.Repeat("a", maxMRSSBytes+16) + `</description></channel></rss>`
		if _, err := ParseMRSS(strings.NewReader(huge)); !errors.Is(err, ErrInputTooLarge) {
			t.Fatalf("got err=%v, want ErrInputTooLarge", err)
		}
	})

	t.Run("entry count capped", func(t *testing.T) {
		var b strings.Builder
		b.WriteString(`<rss version="2.0"><channel>`)
		for i := 0; i < maxMRSSEntries+25; i++ {
			fmt.Fprintf(&b, `<item><title>Slide %d</title><enclosure url="https://cdn.example.com/s/%d.jpg" type="image/jpeg"/></item>`, i, i)
		}
		b.WriteString(`</channel></rss>`)

		got, err := ParseMRSS(strings.NewReader(b.String()))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(got) != maxMRSSEntries {
			t.Fatalf("got %d entries, want cap %d", len(got), maxMRSSEntries)
		}
	})
}

func TestParseQuotes_HeaderedAndFormatted(t *testing.T) {
	const data = `Symbol,Name,Price,Currency,Change,ChangePct,Date
AAPL,Apple Inc.,189.5,USD,+2.10,+1.12%,2026-01-02
MSFT,MSFT,"420.10",USD,,-0.40,2026-01-02
SPX,S&P 500,"5,123.45",USD,+15.20,,2026-01-02
BAD,Invalid,N/A,USD,+0.00,0%,2026-01-02
NEG,Negative,-12.00,USD,,,2026-01-02
,NoTitle,10.00,USD,,,2026-01-02
`

	got, err := ParseQuotes(strings.NewReader(data))
	if err != nil {
		t.Fatalf("ParseQuotes error: %v", err)
	}
	want := []Row{
		{Title: "AAPL - Apple Inc.", Body: "189.50 USD (+2.10, +1.12%)", Date: "2026-01-02"},
		{Title: "MSFT", Body: "420.10 USD (-0.40%)", Date: "2026-01-02"},
		{Title: "SPX - S&P 500", Body: "5123.45 USD (+15.20)", Date: "2026-01-02"},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d rows, want %d: %+v", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("row[%d] = %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestParseQuotes_SemicolonBOMAndHeaderless(t *testing.T) {
	t.Run("semicolon with BOM and decimal comma", func(t *testing.T) {
		data := "\xef\xbb\xbfSymbol;Price;Currency;Change;Date\nENI;14,25;EUR;+0,8%;2026-01-02\n"
		got, err := ParseQuotes(strings.NewReader(data))
		if err != nil {
			t.Fatalf("ParseQuotes error: %v", err)
		}
		want := []Row{
			{Title: "ENI", Body: "14.25 EUR (+0,8%)", Date: "2026-01-02"},
		}
		if len(got) != 1 || got[0] != want[0] {
			t.Fatalf("got %+v, want %+v", got, want)
		}
	})

	t.Run("headerless rows with symbols and currency", func(t *testing.T) {
		const data = `AAPL,189.50,USD,+1.2%,2026-01-02
Espresso,$3.50
Item,0.00045
`
		got, err := ParseQuotes(strings.NewReader(data))
		if err != nil {
			t.Fatalf("ParseQuotes error: %v", err)
		}
		want := []Row{
			{Title: "AAPL", Body: "189.50 USD (+1.2%)", Date: "2026-01-02"},
			{Title: "Espresso", Body: "$3.50", Date: ""},
			{Title: "Item", Body: "0.00045", Date: ""},
		}
		if len(got) != len(want) {
			t.Fatalf("got %d rows, want %d: %+v", len(got), len(want), got)
		}
		for i := range want {
			if got[i] != want[i] {
				t.Errorf("row[%d] = %+v, want %+v", i, got[i], want[i])
			}
		}
	})
}

func TestParseQuotes_ErrorsAndCaps(t *testing.T) {
	t.Run("nil reader", func(t *testing.T) {
		if _, err := ParseQuotes(nil); err == nil {
			t.Fatal("expected error for nil reader")
		}
	})

	t.Run("missing price column", func(t *testing.T) {
		if _, err := ParseQuotes(strings.NewReader("Symbol,Date\nAAPL,2026-01-02\n")); !errors.Is(err, ErrMissingPriceCol) {
			t.Fatalf("got err=%v, want ErrMissingPriceCol", err)
		}
	})

	t.Run("malformed csv", func(t *testing.T) {
		if _, err := ParseQuotes(strings.NewReader("Symbol,Price\n\"AAPL,189.50\n")); err == nil {
			t.Fatal("expected error for unclosed quote")
		}
	})

	t.Run("size limit enforced", func(t *testing.T) {
		huge := "Symbol,Price\n" + strings.Repeat("AAPL,189.50\n", (maxQuotesBytes/10)+10)
		if _, err := ParseQuotes(strings.NewReader(huge)); !errors.Is(err, ErrInputTooLarge) {
			t.Fatalf("got err=%v, want ErrInputTooLarge", err)
		}
	})

	t.Run("row count capped", func(t *testing.T) {
		var b strings.Builder
		b.WriteString("Symbol,Price\n")
		for i := 0; i < maxQuoteRows+30; i++ {
			fmt.Fprintf(&b, "SYM%d,%d.50\n", i, i+1)
		}
		got, err := ParseQuotes(strings.NewReader(b.String()))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(got) != maxQuoteRows {
			t.Fatalf("got %d rows, want cap %d", len(got), maxQuoteRows)
		}
	})
}
