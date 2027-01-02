package stock

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	pexelsPhotoEndpoint  = "https://api.pexels.com/v1/search"
	pexelsVideoEndpoint  = "https://api.pexels.com/v1/videos/search"
	pixabayPhotoEndpoint = "https://pixabay.com/api/"
	pixabayVideoEndpoint = "https://pixabay.com/api/videos/"

	maxResults        = 8
	videoFetchPerPage = 20
	maxPexelsVideoDim = 1920
	maxResponseBytes  = 2 << 20
	minQueryRunes     = 2
	maxQueryRunes     = 80
)

func lookup(ctx context.Context, client *http.Client, key string, q Query) ([]Item, error) {
	if ctx == nil {
		return nil, errors.New("stock: nil context")
	}
	if client == nil {
		return nil, errors.New("stock: nil http client")
	}
	key = strings.TrimSpace(key)
	if key == "" {
		return nil, errors.New("stock: missing api key")
	}

	query := strings.TrimSpace(q.Query)
	if n := utf8.RuneCountInString(query); n < minQueryRunes || n > maxQueryRunes {
		return nil, errors.New("stock: query length must be 2..80 chars")
	}

	orientation := q.Orientation
	if orientation == "" {
		orientation = "any"
	}
	switch orientation {
	case "any", "landscape", "portrait":
	default:
		return nil, errors.New("stock: invalid orientation")
	}

	switch q.Provider {
	case "pexels":
		switch q.Kind {
		case "photo":
			return lookupPexelsPhotos(ctx, client, key, query, orientation)
		case "video":
			return lookupPexelsVideos(ctx, client, key, query, orientation)
		default:
			return nil, errors.New("stock: invalid kind")
		}
	case "pixabay":
		switch q.Kind {
		case "photo":
			return lookupPixabayPhotos(ctx, client, key, query, orientation)
		case "video":
			return lookupPixabayVideos(ctx, client, key, query, orientation)
		default:
			return nil, errors.New("stock: invalid kind")
		}
	default:
		return nil, errors.New("stock: invalid provider")
	}
}

func allowed(raw, provider, kind string) bool {
	u, ok := parseStrictHTTPS(raw)
	if !ok {
		return false
	}

	switch provider {
	case "pexels":
		switch kind {
		case "photo":
			return u.Host == "images.pexels.com"
		case "video":
			return u.Host == "videos.pexels.com"
		default:
			return false
		}
	case "pixabay":
		switch kind {
		case "photo":
			if u.Host == "cdn.pixabay.com" {
				return true
			}
			if u.Host == "pixabay.com" {
				return strings.HasPrefix(u.Path, "/get/") &&
					strings.HasPrefix(u.EscapedPath(), "/get/") &&
					strings.Trim(u.Path[len("/get/"):], "/") != ""
			}
			return false
		case "video":
			return u.Host == "cdn.pixabay.com"
		default:
			return false
		}
	default:
		return false
	}
}

func allowedPage(raw, provider string) bool {
	u, ok := parseStrictHTTPS(raw)
	if !ok {
		return false
	}

	switch provider {
	case "pexels":
		return u.Host == "www.pexels.com" || u.Host == "pexels.com"
	case "pixabay":
		return u.Host == "pixabay.com" || u.Host == "www.pixabay.com"
	default:
		return false
	}
}

func parseStrictHTTPS(raw string) (*url.URL, bool) {
	if raw == "" || !strings.HasPrefix(raw, "https://") {
		return nil, false
	}
	if strings.ContainsAny(raw, " \t\r\n#\\") {
		return nil, false
	}
	for i := 0; i < len(raw); i++ {
		if raw[i] < 0x20 || raw[i] == 0x7f {
			return nil, false
		}
	}

	u, err := url.Parse(raw)
	if err != nil {
		return nil, false
	}
	if u.Scheme != "https" || u.Opaque != "" || u.User != nil || u.Fragment != "" {
		return nil, false
	}
	if u.Host == "" || strings.Contains(u.Host, ":") || strings.Contains(u.Host, "@") {
		return nil, false
	}
	if !strings.HasPrefix(u.Path, "/") || strings.Trim(u.Path, "/") == "" {
		return nil, false
	}
	if hasDotSegment(u.Path) || hasDotSegment(u.EscapedPath()) {
		return nil, false
	}
	return u, true
}

func hasDotSegment(p string) bool {
	for _, seg := range strings.Split(p, "/") {
		lower := strings.ToLower(seg)
		if seg == "." || seg == ".." || lower == "%2e" || lower == "%2e%2e" || lower == ".%2e" || lower == "%2e." {
			return true
		}
	}
	return false
}

func matchesOrientation(w, h int, orientation string) bool {
	if w <= 0 || h <= 0 {
		return false
	}
	switch orientation {
	case "landscape":
		return w > h
	case "portrait":
		return h > w
	default:
		return true
	}
}

type pexelsPhotoResponse struct {
	Photos []pexelsPhoto `json:"photos"`
}

type pexelsPhoto struct {
	ID           int64  `json:"id"`
	Width        int    `json:"width"`
	Height       int    `json:"height"`
	URL          string `json:"url"`
	Photographer string `json:"photographer"`
	Src          struct {
		Large2x string `json:"large2x"`
		Medium  string `json:"medium"`
	} `json:"src"`
}

func lookupPexelsPhotos(ctx context.Context, client *http.Client, key, query, orientation string) ([]Item, error) {
	params := url.Values{}
	params.Set("query", query)
	params.Set("per_page", strconv.Itoa(maxResults))
	if orientation == "landscape" || orientation == "portrait" {
		params.Set("orientation", orientation)
	}

	var resp pexelsPhotoResponse
	if err := doJSON(ctx, client, "pexels", key, pexelsPhotoEndpoint+"?"+params.Encode(), key, &resp); err != nil {
		return nil, err
	}

	items := make([]Item, 0, maxResults)
	for _, p := range resp.Photos {
		if len(items) >= maxResults {
			break
		}
		if p.ID <= 0 || p.Width <= 0 || p.Height <= 0 {
			continue
		}
		if !allowed(p.Src.Large2x, "pexels", "photo") {
			continue
		}
		if !allowed(p.Src.Medium, "pexels", "photo") {
			continue
		}
		if !allowedPage(p.URL, "pexels") {
			continue
		}
		items = append(items, Item{
			Provider: "pexels",
			Kind:     "photo",
			ID:       strconv.FormatInt(p.ID, 10),
			Author:   strings.TrimSpace(p.Photographer),
			Page:     p.URL,
			Preview:  p.Src.Medium,
			URL:      p.Src.Large2x,
			Width:    p.Width,
			Height:   p.Height,
		})
	}
	return items, nil
}

type pexelsVideoResponse struct {
	Videos []pexelsVideo `json:"videos"`
}

type pexelsVideo struct {
	ID     int64  `json:"id"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
	URL    string `json:"url"`
	Image  string `json:"image"`
	User   struct {
		Name string `json:"name"`
	} `json:"user"`
	VideoFiles []pexelsVideoFile `json:"video_files"`
}

type pexelsVideoFile struct {
	ID       int64   `json:"id"`
	Quality  string  `json:"quality"`
	FileType string  `json:"file_type"`
	Width    int     `json:"width"`
	Height   int     `json:"height"`
	FPS      float64 `json:"fps"`
	Link     string  `json:"link"`
}

func lookupPexelsVideos(ctx context.Context, client *http.Client, key, query, orientation string) ([]Item, error) {
	params := url.Values{}
	params.Set("query", query)
	params.Set("per_page", strconv.Itoa(videoFetchPerPage))
	if orientation == "landscape" || orientation == "portrait" {
		params.Set("orientation", orientation)
	}

	var resp pexelsVideoResponse
	if err := doJSON(ctx, client, "pexels", key, pexelsVideoEndpoint+"?"+params.Encode(), key, &resp); err != nil {
		return nil, err
	}

	items := make([]Item, 0, maxResults)
	for _, v := range resp.Videos {
		if len(items) >= maxResults {
			break
		}
		if v.ID <= 0 {
			continue
		}
		if !allowed(v.Image, "pexels", "photo") {
			continue
		}
		if !allowedPage(v.URL, "pexels") {
			continue
		}
		best, ok := selectPexelsVideoFile(v.VideoFiles, orientation)
		if !ok {
			continue
		}
		items = append(items, Item{
			Provider: "pexels",
			Kind:     "video",
			ID:       strconv.FormatInt(v.ID, 10),
			Author:   strings.TrimSpace(v.User.Name),
			Page:     v.URL,
			Preview:  v.Image,
			URL:      best.Link,
			Width:    best.Width,
			Height:   best.Height,
		})
	}
	return items, nil
}

func selectPexelsVideoFile(files []pexelsVideoFile, orientation string) (pexelsVideoFile, bool) {
	var best pexelsVideoFile
	var found bool
	var bestArea int64
	var bestMaxDim int

	for _, f := range files {
		if !strings.EqualFold(strings.TrimSpace(f.FileType), "video/mp4") {
			continue
		}
		if f.Width <= 0 || f.Height <= 0 {
			continue
		}
		if f.Width > maxPexelsVideoDim || f.Height > maxPexelsVideoDim {
			continue
		}
		if !matchesOrientation(f.Width, f.Height, orientation) {
			continue
		}
		if !allowed(f.Link, "pexels", "video") {
			continue
		}

		area := int64(f.Width) * int64(f.Height)
		maxDim := f.Width
		if f.Height > maxDim {
			maxDim = f.Height
		}
		if !found || isBetterVideoFile(f, area, maxDim, best, bestArea, bestMaxDim) {
			best = f
			bestArea = area
			bestMaxDim = maxDim
			found = true
		}
	}
	return best, found
}

func isBetterVideoFile(cand pexelsVideoFile, candArea int64, candMaxDim int, cur pexelsVideoFile, curArea int64, curMaxDim int) bool {
	if candArea != curArea {
		return candArea > curArea
	}
	if candMaxDim != curMaxDim {
		return candMaxDim > curMaxDim
	}
	candHD := strings.EqualFold(strings.TrimSpace(cand.Quality), "hd")
	curHD := strings.EqualFold(strings.TrimSpace(cur.Quality), "hd")
	if candHD != curHD {
		return candHD
	}
	return cand.FPS > cur.FPS
}

type pixabayPhotoResponse struct {
	Hits []pixabayPhotoHit `json:"hits"`
}

type pixabayPhotoHit struct {
	ID              int64  `json:"id"`
	PageURL         string `json:"pageURL"`
	WebformatURL    string `json:"webformatURL"`
	LargeImageURL   string `json:"largeImageURL"`
	ImageWidth      int    `json:"imageWidth"`
	ImageHeight     int    `json:"imageHeight"`
	WebformatWidth  int    `json:"webformatWidth"`
	WebformatHeight int    `json:"webformatHeight"`
	User            string `json:"user"`
}

func lookupPixabayPhotos(ctx context.Context, client *http.Client, key, query, orientation string) ([]Item, error) {
	params := url.Values{}
	params.Set("key", key)
	params.Set("q", query)
	params.Set("safesearch", "true")
	params.Set("image_type", "photo")
	params.Set("per_page", strconv.Itoa(maxResults))
	switch orientation {
	case "landscape":
		params.Set("orientation", "horizontal")
	case "portrait":
		params.Set("orientation", "vertical")
	}

	var resp pixabayPhotoResponse
	if err := doJSON(ctx, client, "pixabay", key, pixabayPhotoEndpoint+"?"+params.Encode(), "", &resp); err != nil {
		return nil, err
	}

	items := make([]Item, 0, maxResults)
	for _, h := range resp.Hits {
		if len(items) >= maxResults {
			break
		}
		if h.ID <= 0 {
			continue
		}
		w, ht := h.ImageWidth, h.ImageHeight
		if w <= 0 || ht <= 0 {
			w, ht = h.WebformatWidth, h.WebformatHeight
		}
		if w <= 0 || ht <= 0 {
			continue
		}
		if !allowed(h.LargeImageURL, "pixabay", "photo") {
			continue
		}
		if !allowed(h.WebformatURL, "pixabay", "photo") {
			continue
		}
		if !allowedPage(h.PageURL, "pixabay") {
			continue
		}
		items = append(items, Item{
			Provider: "pixabay",
			Kind:     "photo",
			ID:       strconv.FormatInt(h.ID, 10),
			Author:   strings.TrimSpace(h.User),
			Page:     h.PageURL,
			Preview:  h.WebformatURL,
			URL:      h.LargeImageURL,
			Width:    w,
			Height:   ht,
		})
	}
	return items, nil
}

type pixabayVideoResponse struct {
	Hits []pixabayVideoHit `json:"hits"`
}

type pixabayVideoHit struct {
	ID      int64  `json:"id"`
	PageURL string `json:"pageURL"`
	User    string `json:"user"`
	Videos  struct {
		Medium pixabayVideoVariant `json:"medium"`
	} `json:"videos"`
}

type pixabayVideoVariant struct {
	URL       string `json:"url"`
	Width     int    `json:"width"`
	Height    int    `json:"height"`
	Thumbnail string `json:"thumbnail"`
}

func lookupPixabayVideos(ctx context.Context, client *http.Client, key, query, orientation string) ([]Item, error) {
	params := url.Values{}
	params.Set("key", key)
	params.Set("q", query)
	params.Set("safesearch", "true")
	if orientation == "landscape" || orientation == "portrait" {
		params.Set("per_page", strconv.Itoa(videoFetchPerPage))
	} else {
		params.Set("per_page", strconv.Itoa(maxResults))
	}

	var resp pixabayVideoResponse
	if err := doJSON(ctx, client, "pixabay", key, pixabayVideoEndpoint+"?"+params.Encode(), "", &resp); err != nil {
		return nil, err
	}

	items := make([]Item, 0, maxResults)
	for _, h := range resp.Hits {
		if len(items) >= maxResults {
			break
		}
		if h.ID <= 0 {
			continue
		}
		m := h.Videos.Medium
		if !matchesOrientation(m.Width, m.Height, orientation) {
			continue
		}
		if !allowed(m.URL, "pixabay", "video") {
			continue
		}
		if !allowed(m.Thumbnail, "pixabay", "photo") {
			continue
		}
		if !allowedPage(h.PageURL, "pixabay") {
			continue
		}
		items = append(items, Item{
			Provider: "pixabay",
			Kind:     "video",
			ID:       strconv.FormatInt(h.ID, 10),
			Author:   strings.TrimSpace(h.User),
			Page:     h.PageURL,
			Preview:  m.Thumbnail,
			URL:      m.URL,
			Width:    m.Width,
			Height:   m.Height,
		})
	}
	return items, nil
}

func doJSON(ctx context.Context, client *http.Client, provider, key, endpoint, authHeader string, dst any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return sanitizeErr(provider, key, err)
	}
	req.Header.Set("Accept", "application/json")
	if authHeader != "" {
		req.Header.Set("Authorization", authHeader)
	}

	resp, err := client.Do(req)
	if err != nil {
		return sanitizeErr(provider, key, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("stock %s: upstream status %d", provider, resp.StatusCode)
	}

	body, err := readBodyLimited(resp.Body, maxResponseBytes)
	if err != nil {
		return sanitizeErr(provider, key, err)
	}

	if err := json.Unmarshal(body, dst); err != nil {
		return fmt.Errorf("stock %s: invalid response json", provider)
	}
	return nil
}

func readBodyLimited(r io.Reader, limit int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, errors.New("response exceeds size limit")
	}
	return data, nil
}

func sanitizeErr(provider, key string, err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, context.Canceled) {
		return fmt.Errorf("stock %s: %w", provider, context.Canceled)
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("stock %s: %w", provider, context.DeadlineExceeded)
	}
	for {
		var ue *url.Error
		if !errors.As(err, &ue) || ue.Err == nil {
			break
		}
		err = ue.Err
	}
	msg := scrubSecret(err.Error(), key)
	if msg == "" {
		return fmt.Errorf("stock %s: request failed", provider)
	}
	return fmt.Errorf("stock %s: %s", provider, msg)
}

func scrubSecret(s, key string) string {
	if key == "" {
		return s
	}
	s = strings.ReplaceAll(s, key, "[redacted]")
	if esc := url.QueryEscape(key); esc != "" && esc != key {
		s = strings.ReplaceAll(s, esc, "[redacted]")
	}
	if esc := url.PathEscape(key); esc != "" && esc != key {
		s = strings.ReplaceAll(s, esc, "[redacted]")
	}
	return s
}
