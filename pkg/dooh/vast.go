package dooh

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// VASTCreative describes a parsed linear creative extracted from a VAST 2.0/3.0/4.x XML document.
type VASTCreative struct {
	AdSystem       string   `json:"ad_system,omitempty"`
	MediaURL       string   `json:"media_url"`
	MimeType       string   `json:"mime_type"`
	DurationMs     int64    `json:"duration_ms"`
	Width          int      `json:"width,omitempty"`
	Height         int      `json:"height,omitempty"`
	ImpressionURLs []string `json:"impression_urls,omitempty"`
}

// OpenRTBBid describes a parsed OpenRTB 2.5+ seat bid response for DOOH backfill.
type OpenRTBBid struct {
	BidID    string        `json:"bid_id,omitempty"`
	PriceCPM float64       `json:"price_cpm"`
	Crid     string        `json:"crid,omitempty"`
	NURL     string        `json:"nurl,omitempty"`
	BURL     string        `json:"burl,omitempty"`
	ImageURL string        `json:"image_url,omitempty"`
	AdMarkup string        `json:"adm,omitempty"`
	Creative *VASTCreative `json:"creative,omitempty"`
}

type vastRoot struct {
	Ads []struct {
		InLine *struct {
			AdSystem    string   `xml:"AdSystem"`
			Impressions []string `xml:"Impression"`
			Creatives   struct {
				Creative []struct {
					Linear *struct {
						Duration   string `xml:"Duration"`
						MediaFiles struct {
							MediaFile []struct {
								Type   string `xml:"type,attr"`
								Width  int    `xml:"width,attr"`
								Height int    `xml:"height,attr"`
								URL    string `xml:",chardata"`
							} `xml:"MediaFile"`
						} `xml:"MediaFiles"`
					} `xml:"Linear"`
				} `xml:"Creative"`
			} `xml:"Creatives"`
		} `xml:"InLine"`
		Wrapper *struct {
			AdSystem     string   `xml:"AdSystem"`
			VASTAdTagURI string   `xml:"VASTAdTagURI"`
			Impressions  []string `xml:"Impression"`
		} `xml:"Wrapper"`
	} `xml:"Ad"`
}

// FetchAndParseVAST retrieves a VAST tag URL and recursively follows <Wrapper><VASTAdTagURI> redirects
// up to maxDepth hops, accumulating parent wrapper Impression URLs onto the final creative.
func FetchAndParseVAST(ctx context.Context, client *http.Client, rawURL string, maxDepth int) (*VASTCreative, error) {
	if client == nil {
		client = &http.Client{Timeout: 5 * time.Second}
	}
	if maxDepth <= 0 {
		maxDepth = 3
	}
	curURL := strings.TrimSpace(rawURL)
	var accumImps []string
	for depth := 0; depth <= maxDepth; depth++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, curURL, nil)
		if err != nil {
			return nil, err
		}
		resp, err := client.Do(req)
		if err != nil {
			return nil, err
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		_ = resp.Body.Close()
		if readErr != nil {
			return nil, readErr
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return nil, fmt.Errorf("vast HTTP %d", resp.StatusCode)
		}
		cr, pErr := ParseVASTCreative(body)
		if pErr == nil {
			if len(accumImps) > 0 {
				cr.ImpressionURLs = append(accumImps, cr.ImpressionURLs...)
			}
			return cr, nil
		}
		// Inspect wrapper tag
		var doc vastRoot
		if xml.Unmarshal(body, &doc) != nil {
			return nil, pErr
		}
		nextURL := ""
		for _, ad := range doc.Ads {
			if ad.Wrapper != nil && strings.TrimSpace(ad.Wrapper.VASTAdTagURI) != "" {
				nextURL = strings.TrimSpace(ad.Wrapper.VASTAdTagURI)
				for _, imp := range ad.Wrapper.Impressions {
					if u := strings.TrimSpace(imp); u != "" {
						accumImps = append(accumImps, u)
					}
				}
				break
			}
		}
		if nextURL == "" {
			return nil, pErr
		}
		curURL = nextURL
	}
	return nil, errors.New("exceeded VAST wrapper redirect depth")
}

// ValidateCreativeBytes verifies downloaded DOOH creative bytes match supported safe video/image signatures.
func ValidateCreativeBytes(data []byte, declaredMime string) (string, error) {
	if len(data) < 12 {
		return "", errors.New("downloaded creative payload too small or empty")
	}
	low := strings.ToLower(strings.TrimSpace(declaredMime))
	switch {
	case len(data) >= 8 && bytes.Equal(data[4:8], []byte("ftyp")):
		return "video/mp4", nil
	case len(data) >= 4 && data[0] == 0x1A && data[1] == 0x45 && data[2] == 0xDF && data[3] == 0xA3:
		return "video/webm", nil
	case bytes.HasPrefix(data, []byte{0x89, 'P', 'N', 'G', 0x0D, 0x0A, 0x1A, 0x0A}):
		return "image/png", nil
	case len(data) >= 3 && data[0] == 0xFF && data[1] == 0xD8 && data[2] == 0xFF:
		return "image/jpeg", nil
	case bytes.HasPrefix(data, []byte("GIF87a")) || bytes.HasPrefix(data, []byte("GIF89a")):
		return "image/gif", nil
	case bytes.HasPrefix(data, []byte("RIFF")) && len(data) >= 12 && bytes.Equal(data[8:12], []byte("WEBP")):
		return "image/webp", nil
	}
	if strings.HasPrefix(low, "video/") || strings.HasPrefix(low, "image/") {
		return "", fmt.Errorf("downloaded creative magic bytes do not match declared media type %q", declaredMime)
	}
	return "", fmt.Errorf("unsupported creative mime type %q", declaredMime)
}

// ParseVASTCreative extracts the best progressive video or image media asset from a VAST response.
func ParseVASTCreative(xmlData []byte) (*VASTCreative, error) {
	var doc vastRoot
	if err := xml.Unmarshal(xmlData, &doc); err != nil {
		return nil, err
	}
	for _, ad := range doc.Ads {
		if ad.InLine == nil {
			continue
		}
		var imps []string
		for _, imp := range ad.InLine.Impressions {
			if u := strings.TrimSpace(imp); u != "" {
				imps = append(imps, u)
			}
		}
		for _, cr := range ad.InLine.Creatives.Creative {
			if cr.Linear == nil {
				continue
			}
			durMs := parseVASTDurationMs(cr.Linear.Duration)
			var chosen *VASTCreative
			for _, mf := range cr.Linear.MediaFiles.MediaFile {
				u := strings.TrimSpace(mf.URL)
				if u == "" {
					continue
				}
				mime := strings.TrimSpace(mf.Type)
				if mime == "" {
					mime = "video/mp4"
				}
				candidate := &VASTCreative{
					AdSystem:       strings.TrimSpace(ad.InLine.AdSystem),
					MediaURL:       u,
					MimeType:       mime,
					DurationMs:     durMs,
					Width:          mf.Width,
					Height:         mf.Height,
					ImpressionURLs: imps,
				}
				if chosen == nil || strings.EqualFold(mime, "video/mp4") || strings.HasPrefix(strings.ToLower(mime), "image/") {
					chosen = candidate
					if strings.EqualFold(mime, "video/mp4") {
						return chosen, nil
					}
				}
			}
			if chosen != nil {
				return chosen, nil
			}
		}
	}
	return nil, errors.New("no playable VAST Linear MediaFile found")
}

func parseVASTDurationMs(raw string) int64 {
	parts := strings.Split(strings.TrimSpace(raw), ":")
	if len(parts) != 3 {
		return 10000
	}
	hh, err1 := strconv.ParseFloat(parts[0], 64)
	mm, err2 := strconv.ParseFloat(parts[1], 64)
	ss, err3 := strconv.ParseFloat(parts[2], 64)
	if err1 != nil || err2 != nil || err3 != nil {
		return 10000
	}
	ms := int64(((hh * 3600) + (mm * 60) + ss) * 1000)
	if ms <= 0 {
		return 10000
	}
	return ms
}

// BuildOpenRTBRequest constructs an OpenRTB 2.5 DOOH BidRequest payload.
func BuildOpenRTBRequest(reqID, publisherID, deviceID string, width, height int, minCPM float64) []byte {
	if width <= 0 {
		width = 1920
	}
	if height <= 0 {
		height = 1080
	}
	payload := map[string]any{
		"id":  reqID,
		"cur": []string{"USD"},
		"imp": []map[string]any{
			{
				"id":       "1",
				"bidfloor": minCPM,
				"banner": map[string]any{
					"w": width,
					"h": height,
				},
				"video": map[string]any{
					"w":           width,
					"h":           height,
					"mimes":       []string{"video/mp4", "video/webm"},
					"minduration": 5,
					"maxduration": 60,
				},
			},
		},
		"dooh": map[string]any{
			"id":        deviceID,
			"venuetype": []string{"digital_signage"},
			"publisher": map[string]any{
				"id": publisherID,
			},
		},
		"device": map[string]any{
			"geo": map[string]any{},
		},
	}
	raw, _ := json.Marshal(payload)
	return raw
}

// ParseOpenRTBResponse parses an OpenRTB BidResponse and extracts either video (<VAST) or banner/image creatives,
// substituting OpenRTB ${AUCTION_PRICE} macros in tracking URLs.
func ParseOpenRTBResponse(jsonData []byte) (*OpenRTBBid, error) {
	var resp struct {
		ID      string `json:"id"`
		SeatBid []struct {
			Bid []struct {
				ID    string  `json:"id"`
				Price float64 `json:"price"`
				Crid  string  `json:"crid"`
				NURL  string  `json:"nurl"`
				BURL  string  `json:"burl"`
				IURL  string  `json:"iurl"`
				AdM   string  `json:"adm"`
			} `json:"bid"`
		} `json:"seatbid"`
	}
	if err := json.Unmarshal(jsonData, &resp); err != nil {
		return nil, err
	}
	subPrice := func(raw string, price float64) string {
		if raw == "" || !strings.Contains(raw, "${AUCTION_PRICE}") {
			return raw
		}
		return strings.ReplaceAll(raw, "${AUCTION_PRICE}", fmt.Sprintf("%.4f", price))
	}
	for _, sb := range resp.SeatBid {
		for _, b := range sb.Bid {
			out := &OpenRTBBid{
				BidID:    b.ID,
				PriceCPM: b.Price,
				Crid:     b.Crid,
				NURL:     subPrice(strings.TrimSpace(b.NURL), b.Price),
				BURL:     subPrice(strings.TrimSpace(b.BURL), b.Price),
				ImageURL: subPrice(strings.TrimSpace(b.IURL), b.Price),
				AdMarkup: subPrice(strings.TrimSpace(b.AdM), b.Price),
			}
			if strings.Contains(out.AdMarkup, "<VAST") {
				if cr, err := ParseVASTCreative([]byte(out.AdMarkup)); err == nil {
					for idx := range cr.ImpressionURLs {
						cr.ImpressionURLs[idx] = subPrice(cr.ImpressionURLs[idx], b.Price)
					}
					out.Creative = cr
				}
			} else if out.ImageURL != "" {
				out.Creative = &VASTCreative{
					AdSystem:   "openrtb",
					MediaURL:   out.ImageURL,
					MimeType:   "image/jpeg",
					DurationMs: 10000,
				}
			} else if strings.Contains(strings.ToLower(out.AdMarkup), "<img ") {
				if imgSrc := extractHTMLBannerImgSrc(out.AdMarkup); imgSrc != "" {
					out.ImageURL = imgSrc
					out.Creative = &VASTCreative{
						AdSystem:   "openrtb-banner",
						MediaURL:   imgSrc,
						MimeType:   "image/jpeg",
						DurationMs: 10000,
					}
				}
			}
			if out.Creative != nil {
				if out.BURL != "" {
					out.Creative.ImpressionURLs = append(out.Creative.ImpressionURLs, out.BURL)
				}
				return out, nil
			}
		}
	}
	return nil, errors.New("no valid OpenRTB DOOH bid with playable creative found")
}

func extractHTMLBannerImgSrc(markup string) string {
	lower := strings.ToLower(markup)
	idx := strings.Index(lower, "src=")
	if idx < 0 {
		return ""
	}
	rest := markup[idx+4:]
	if len(rest) == 0 {
		return ""
	}
	quote := rest[0]
	if quote == '"' || quote == '\'' {
		rest = rest[1:]
		if end := strings.IndexByte(rest, quote); end > 0 {
			u := strings.TrimSpace(rest[:end])
			if strings.HasPrefix(u, "http://") || strings.HasPrefix(u, "https://") {
				return u
			}
		}
	}
	return ""
}
