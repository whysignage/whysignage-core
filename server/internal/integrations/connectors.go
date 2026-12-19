package integrations

import (
	"bufio"
	"context"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/whysignage/whysignage-core/pkg/mqttclient"
	"github.com/whysignage/whysignage-core/pkg/netguard"
)

var htmlTagRe = regexp.MustCompile(`<[^>]+>`)

// FeedItem represents a headline/event fetched from WordPress REST API.
type FeedItem struct {
	ID      int64  `json:"id"`
	Title   string `json:"title"`
	Excerpt string `json:"excerpt"`
	Date    string `json:"date"`
	Link    string `json:"link"`
}

// FetchWordPressPosts retrieves recent published posts from /wp-json/wp/v2/posts.
func FetchWordPressPosts(ctx context.Context, client *http.Client, baseURL string, limit int) ([]FeedItem, error) {
	if err := netguard.ValidateURL(baseURL, netguard.AllowPrivateURLs()); err != nil {
		return nil, fmt.Errorf("blocked wordpress url: %w", err)
	}
	if client == nil {
		client = netguard.NewHTTPClient(10*time.Second, netguard.AllowPrivateURLs())
	}
	if limit <= 0 || limit > 50 {
		limit = 10
	}
	endpoint := fmt.Sprintf("%s/wp-json/wp/v2/posts?per_page=%d&_fields=id,date,link,title,excerpt", strings.TrimRight(baseURL, "/"), limit)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("wordpress returned status %d", resp.StatusCode)
	}
	var raw []struct {
		ID    int64  `json:"id"`
		Date  string `json:"date"`
		Link  string `json:"link"`
		Title struct {
			Rendered string `json:"rendered"`
		} `json:"title"`
		Excerpt struct {
			Rendered string `json:"rendered"`
		} `json:"excerpt"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&raw); err != nil {
		return nil, err
	}
	out := make([]FeedItem, 0, len(raw))
	for _, p := range raw {
		out = append(out, FeedItem{
			ID:      p.ID,
			Title:   cleanHTML(p.Title.Rendered),
			Excerpt: cleanHTML(p.Excerpt.Rendered),
			Date:    p.Date,
			Link:    p.Link,
		})
	}
	return out, nil
}

// RemoteFile represents a file exposed by a Nextcloud/WebDAV directory listing.
type RemoteFile struct {
	Href          string `json:"href"`
	ContentLength int64  `json:"content_length"`
	ContentType   string `json:"content_type"`
	ETag          string `json:"etag"`
}

// ListNextcloudWebDAV issues a Depth: 1 PROPFIND against a Nextcloud/WebDAV folder URL.
func ListNextcloudWebDAV(ctx context.Context, client *http.Client, folderURL, username, password string) ([]RemoteFile, error) {
	if err := netguard.ValidateURL(folderURL, netguard.AllowPrivateURLs()); err != nil {
		return nil, fmt.Errorf("blocked webdav url: %w", err)
	}
	if client == nil {
		client = netguard.NewHTTPClient(10*time.Second, netguard.AllowPrivateURLs())
	}
	propfindBody := `<?xml version="1.0" encoding="utf-8"?><d:propfind xmlns:d="DAV:"><d:prop><d:getcontentlength/><d:getcontenttype/><d:getetag/></d:prop></d:propfind>`
	req, err := http.NewRequestWithContext(ctx, "PROPFIND", folderURL, strings.NewReader(propfindBody))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Depth", "1")
	req.Header.Set("Content-Type", "application/xml")
	if username != "" {
		req.SetBasicAuth(username, password)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusMultiStatus && resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("webdav returned status %d", resp.StatusCode)
	}
	var ms struct {
		Responses []struct {
			Href     string `xml:"href"`
			Propstat struct {
				Prop struct {
					ContentLength int64  `xml:"getcontentlength"`
					ContentType   string `xml:"getcontenttype"`
					ETag          string `xml:"getetag"`
				} `xml:"prop"`
			} `xml:"propstat"`
		} `xml:"response"`
	}
	if err := xml.NewDecoder(resp.Body).Decode(&ms); err != nil {
		return nil, err
	}
	out := make([]RemoteFile, 0, len(ms.Responses))
	for _, r := range ms.Responses {
		p := r.Propstat.Prop
		if strings.HasSuffix(r.Href, "/") && p.ContentType == "" {
			continue
		}
		out = append(out, RemoteFile{
			Href:          r.Href,
			ContentLength: p.ContentLength,
			ContentType:   p.ContentType,
			ETag:          strings.Trim(p.ETag, `"`),
		})
	}
	return out, nil
}

// CalendarEvent represents a meeting room / schedule entry parsed from CalDAV/ICS.
type CalendarEvent struct {
	UID      string `json:"uid"`
	Summary  string `json:"summary"`
	Start    string `json:"start"`
	End      string `json:"end"`
	Location string `json:"location,omitempty"`
}

// FetchCalDAVEvents fetches an .ics feed or CalDAV calendar resource and parses VEVENT blocks.
func FetchCalDAVEvents(ctx context.Context, client *http.Client, icsURL, username, password string) ([]CalendarEvent, error) {
	if err := netguard.ValidateURL(icsURL, netguard.AllowPrivateURLs()); err != nil {
		return nil, fmt.Errorf("blocked caldav url: %w", err)
	}
	if client == nil {
		client = netguard.NewHTTPClient(10*time.Second, netguard.AllowPrivateURLs())
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, icsURL, nil)
	if err != nil {
		return nil, err
	}
	if username != "" {
		req.SetBasicAuth(username, password)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("caldav returned status %d", resp.StatusCode)
	}

	scanner := bufio.NewScanner(resp.Body)
	var events []CalendarEvent
	var cur *CalendarEvent
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		switch {
		case line == "BEGIN:VEVENT":
			cur = &CalendarEvent{}
		case line == "END:VEVENT":
			if cur != nil {
				events = append(events, *cur)
				cur = nil
			}
		case cur != nil:
			idx := strings.IndexByte(line, ':')
			if idx <= 0 {
				continue
			}
			key := strings.Split(line[:idx], ";")[0]
			val := line[idx+1:]
			switch key {
			case "UID":
				cur.UID = val
			case "SUMMARY":
				cur.Summary = val
			case "DTSTART":
				cur.Start = val
			case "DTEND":
				cur.End = val
			case "LOCATION":
				cur.Location = val
			}
		}
	}
	return events, scanner.Err()
}

// BuildGrafanaKioskURL constructs a sanitized Grafana kiosk embed URL.
func BuildGrafanaKioskURL(baseURL, dashboardUID, theme, refresh string) (string, error) {
	u, err := url.Parse(strings.TrimRight(baseURL, "/"))
	if err != nil || u.Scheme == "" || u.Host == "" {
		return "", fmt.Errorf("invalid grafana base url: %q", baseURL)
	}
	u.Path = strings.TrimRight(u.Path, "/") + "/d/" + url.PathEscape(dashboardUID)
	q := u.Query()
	q.Set("kiosk", "tv")
	if theme != "" {
		q.Set("theme", theme)
	}
	if refresh != "" {
		q.Set("refresh", refresh)
	}
	u.RawQuery = q.Encode()
	return u.String(), nil
}

// SyncHomeAssistantMQTT dials an MQTT broker and publishes Auto-Discovery entities for a player.
func SyncHomeAssistantMQTT(ctx context.Context, brokerAddr, username, password, deviceID, deviceName string) error {
	c, err := mqttclient.Dial(ctx, mqttclient.Options{
		BrokerAddr: brokerAddr,
		ClientID:   "whysignage-server-" + deviceID,
		Username:   username,
		Password:   password,
	})
	if err != nil {
		return err
	}
	defer c.Close()
	return mqttclient.PublishAutoDiscovery(ctx, c, deviceID, deviceName, "whysignage/"+deviceID)
}

func cleanHTML(s string) string {
	return strings.TrimSpace(htmlTagRe.ReplaceAllString(s, ""))
}

// IsSupportedSignageMedia checks whether a remote WebDAV filename or MIME type is supported by WhySignage CAS.
func IsSupportedSignageMedia(filename, contentType string) bool {
	ct := strings.ToLower(strings.TrimSpace(strings.Split(contentType, ";")[0]))
	if strings.HasPrefix(ct, "image/") ||
		strings.HasPrefix(ct, "video/") ||
		strings.HasPrefix(ct, "audio/") ||
		ct == "application/pdf" {
		return true
	}
	ext := strings.ToLower(filepath.Ext(strings.TrimSpace(filename)))
	switch ext {
	case ".png", ".jpg", ".jpeg", ".webp", ".svg", ".gif", ".avif", ".bmp",
		".mp4", ".m4v", ".webm", ".mkv", ".mov",
		".mp3", ".aac", ".ogg", ".flac", ".m4a", ".wav", ".opus",
		".pdf":
		return true
	default:
		return false
	}
}

// GuessMimeFromFilename infers standard signage MIME types from filename extensions.
func GuessMimeFromFilename(name string) string {
	lower := strings.ToLower(strings.TrimSpace(name))
	switch {
	case strings.HasSuffix(lower, ".mp4"), strings.HasSuffix(lower, ".m4v"):
		return "video/mp4"
	case strings.HasSuffix(lower, ".webm"):
		return "video/webm"
	case strings.HasSuffix(lower, ".mkv"):
		return "video/x-matroska"
	case strings.HasSuffix(lower, ".mov"):
		return "video/quicktime"
	case strings.HasSuffix(lower, ".png"):
		return "image/png"
	case strings.HasSuffix(lower, ".jpg"), strings.HasSuffix(lower, ".jpeg"):
		return "image/jpeg"
	case strings.HasSuffix(lower, ".webp"):
		return "image/webp"
	case strings.HasSuffix(lower, ".gif"):
		return "image/gif"
	case strings.HasSuffix(lower, ".avif"):
		return "image/avif"
	case strings.HasSuffix(lower, ".bmp"):
		return "image/bmp"
	case strings.HasSuffix(lower, ".svg"):
		return "image/svg+xml"
	case strings.HasSuffix(lower, ".pdf"):
		return "application/pdf"
	case strings.HasSuffix(lower, ".mp3"):
		return "audio/mpeg"
	case strings.HasSuffix(lower, ".aac"):
		return "audio/aac"
	case strings.HasSuffix(lower, ".ogg"):
		return "audio/ogg"
	case strings.HasSuffix(lower, ".flac"):
		return "audio/flac"
	case strings.HasSuffix(lower, ".m4a"):
		return "audio/mp4"
	case strings.HasSuffix(lower, ".wav"):
		return "audio/wav"
	case strings.HasSuffix(lower, ".opus"):
		return "audio/opus"
	case strings.HasSuffix(lower, ".pptx"):
		return "application/vnd.openxmlformats-officedocument.presentationml.presentation"
	case strings.HasSuffix(lower, ".ppt"):
		return "application/vnd.ms-powerpoint"
	case strings.HasSuffix(lower, ".odp"):
		return "application/vnd.oasis.opendocument.presentation"
	case strings.HasSuffix(lower, ".docx"):
		return "application/vnd.openxmlformats-officedocument.wordprocessingml.document"
	case strings.HasSuffix(lower, ".doc"):
		return "application/msword"
	case strings.HasSuffix(lower, ".xlsx"):
		return "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
	default:
		return "application/octet-stream"
	}
}

// DownloadWebDAVFile downloads a single WebDAV file href relative to baseURL with optional Basic Auth.
func DownloadWebDAVFile(
	ctx context.Context,
	client *http.Client,
	baseURL, href, username, password string,
	maxBytes int64,
) (filename string, mimeType string, data []byte, err error) {
	if client == nil {
		client = netguard.NewHTTPClient(30*time.Second, netguard.AllowPrivateURLs())
	}
	if maxBytes <= 0 {
		maxBytes = 32 << 20
	}
	base, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil {
		return "", "", nil, err
	}
	ref, err := url.Parse(strings.TrimSpace(href))
	if err != nil {
		return "", "", nil, err
	}
	target := base.ResolveReference(ref)
	if vErr := netguard.ValidateURL(target.String(), netguard.AllowPrivateURLs()); vErr != nil {
		return "", "", nil, fmt.Errorf("blocked webdav file url: %w", vErr)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), nil)
	if err != nil {
		return "", "", nil, err
	}
	if username != "" {
		req.SetBasicAuth(username, password)
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", "", nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", "", nil, fmt.Errorf("webdav file get returned status %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil {
		return "", "", nil, err
	}
	if int64(len(raw)) > maxBytes {
		return "", "", nil, fmt.Errorf("webdav file exceeds %d bytes limit", maxBytes)
	}
	filename = path.Base(target.Path)
	if decodedName, decErr := url.PathUnescape(filename); decErr == nil && decodedName != "" {
		filename = decodedName
	}
	if filename == "" || filename == "/" || filename == "." {
		filename = "nextcloud-asset.bin"
	}
	mimeType = strings.TrimSpace(strings.Split(resp.Header.Get("Content-Type"), ";")[0])
	if mimeType == "" || mimeType == "application/octet-stream" {
		if inferred := mime.TypeByExtension(strings.ToLower(filepath.Ext(filename))); inferred != "" {
			mimeType = strings.TrimSpace(strings.Split(inferred, ";")[0])
		}
	}
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}
	return filename, mimeType, raw, nil
}
