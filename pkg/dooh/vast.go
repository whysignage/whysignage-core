package dooh

import (
	"encoding/json"
	"encoding/xml"
	"errors"
	"strconv"
	"strings"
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
	} `xml:"Ad"`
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
		"id": reqID,
		"imp": []map[string]any{
			{
				"id":       "1",
				"bidfloor": minCPM,
				"banner": map[string]any{
					"w": width,
					"h": height,
				},
			},
		},
		"dooh": map[string]any{
			"id": deviceID,
			"publisher": map[string]any{
				"id": publisherID,
			},
		},
	}
	raw, _ := json.Marshal(payload)
	return raw
}

// ParseOpenRTBResponse parses an OpenRTB BidResponse and extracts either image URL (iurl) or embedded VAST creative.
func ParseOpenRTBResponse(jsonData []byte) (*OpenRTBBid, error) {
	var resp struct {
		ID      string `json:"id"`
		SeatBid []struct {
			Bid []struct {
				ID    string  `json:"id"`
				Price float64 `json:"price"`
				Crid  string  `json:"crid"`
				NURL  string  `json:"nurl"`
				IURL  string  `json:"iurl"`
				AdM   string  `json:"adm"`
			} `json:"bid"`
		} `json:"seatbid"`
	}
	if err := json.Unmarshal(jsonData, &resp); err != nil {
		return nil, err
	}
	for _, sb := range resp.SeatBid {
		for _, b := range sb.Bid {
			out := &OpenRTBBid{
				BidID:    b.ID,
				PriceCPM: b.Price,
				Crid:     b.Crid,
				NURL:     strings.TrimSpace(b.NURL),
				ImageURL: strings.TrimSpace(b.IURL),
				AdMarkup: strings.TrimSpace(b.AdM),
			}
			if strings.Contains(out.AdMarkup, "<VAST") {
				if cr, err := ParseVASTCreative([]byte(out.AdMarkup)); err == nil {
					out.Creative = cr
				}
			} else if out.ImageURL != "" {
				out.Creative = &VASTCreative{
					AdSystem:   "openrtb",
					MediaURL:   out.ImageURL,
					MimeType:   "image/jpeg",
					DurationMs: 10000,
				}
			}
			if out.Creative != nil {
				return out, nil
			}
		}
	}
	return nil, errors.New("no valid OpenRTB DOOH bid with playable creative found")
}
