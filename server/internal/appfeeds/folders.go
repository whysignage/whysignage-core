package appfeeds

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"
)

const (
	driveOrigin          = "https://www.googleapis.com"
	graphHost            = "graph.microsoft.com"
	graphOrigin          = "https://graph.microsoft.com"
	dropboxAPIOrigin     = "https://api.dropboxapi.com"
	dropboxContentOrigin = "https://content.dropboxapi.com"

	driveFolderMIME = "application/vnd.google-apps.folder"

	folderDefaultHTTPTimeout = 30 * time.Second
	defaultMaxFileBytes      = 32 << 20
	maxAllowedFileBytes      = 256 << 20
	maxJSONResponseBytes     = 4 << 20
	maxErrorDrainBytes       = 8 << 10
	maxListPages             = 100
	maxListFiles             = 10000
	maxRedirects             = 3
	maxPageSize              = 100
	maxIDLen                 = 128
	maxFolderPathLen         = 1024
	maxCursorLen             = 4096
	maxNextLinkLen           = 4096
	maxRedirectURLLen        = 8192
	maxRetryAfterSecs        = 86400
	maxErrMsgLen             = 160
)

var allowedGraphDataHostSuffixes = []string{
	".sharepoint.com",
	".sharepoint.us",
	".sharepoint.de",
	".sharepoint.cn",
	".1drv.com",
	".onedrive.com",
	".microsoftpersonalcontent.com",
	".storage.live.com",
	".svc.ms",
}

var commonExtMIME = map[string]string{
	".avif": "image/avif",
	".gif":  "image/gif",
	".htm":  "text/html",
	".html": "text/html",
	".jpeg": "image/jpeg",
	".jpg":  "image/jpeg",
	".json": "application/json",
	".mov":  "video/quicktime",
	".mp3":  "audio/mpeg",
	".mp4":  "video/mp4",
	".pdf":  "application/pdf",
	".png":  "image/png",
	".svg":  "image/svg+xml",
	".txt":  "text/plain",
	".wav":  "audio/wav",
	".webm": "video/webm",
	".webp": "image/webp",
}

type File struct {
	ID, Name, MIME string
	Size           int64
}

func ListFolder(ctx context.Context, client *http.Client, kind, token, folder string) ([]File, error) {
	if ctx == nil {
		return nil, errors.New("appfeeds: nil context")
	}
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("appfeeds: %w", err)
	}
	if err := folderValidateToken(token); err != nil {
		return nil, err
	}
	hc := newNoRedirectClient(client)

	switch kind {
	case "drive":
		return listDriveFolder(ctx, hc, token, folder)
	case "onedrive":
		return listOneDriveFolder(ctx, hc, token, folder)
	case "dropbox":
		return listDropboxFolder(ctx, hc, token, folder)
	default:
		return nil, errors.New("appfeeds: unsupported provider kind")
	}
}

func ReadFile(ctx context.Context, client *http.Client, kind, token, folder string, f File, limit int64) ([]byte, error) {
	if ctx == nil {
		return nil, errors.New("appfeeds: nil context")
	}
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("appfeeds: %w", err)
	}
	if err := folderValidateToken(token); err != nil {
		return nil, err
	}
	if f.Size < 0 {
		return nil, errors.New("appfeeds: invalid file size")
	}
	effectiveLimit, err := resolveReadLimit(limit)
	if err != nil {
		return nil, err
	}
	if f.Size > effectiveLimit {
		return nil, fmt.Errorf("appfeeds: file size exceeds limit of %d bytes", effectiveLimit)
	}
	hc := newNoRedirectClient(client)

	switch kind {
	case "drive":
		return readDriveFile(ctx, hc, token, folder, f, effectiveLimit)
	case "onedrive":
		return readOneDriveFile(ctx, hc, token, folder, f, effectiveLimit)
	case "dropbox":
		return readDropboxFile(ctx, hc, token, folder, f, effectiveLimit)
	default:
		return nil, errors.New("appfeeds: unsupported provider kind")
	}
}

func newNoRedirectClient(client *http.Client) *http.Client {
	c := &http.Client{
		Timeout: folderDefaultHTTPTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	if client != nil {
		c.Transport = client.Transport
		if client.Timeout > 0 {
			c.Timeout = client.Timeout
		}
	}
	return c
}

func resolveReadLimit(limit int64) (int64, error) {
	if limit < 0 {
		return 0, errors.New("appfeeds: negative read limit")
	}
	if limit == 0 {
		return defaultMaxFileBytes, nil
	}
	if limit > maxAllowedFileBytes {
		return maxAllowedFileBytes, nil
	}
	return limit, nil
}

func folderValidateToken(token string) error {
	if strings.TrimSpace(token) == "" {
		return errors.New("appfeeds: empty bearer token")
	}
	for i := 0; i < len(token); i++ {
		c := token[i]
		if c <= 0x20 || c >= 0x7f {
			return errors.New("appfeeds: invalid bearer token")
		}
	}
	return nil
}

func listDriveFolder(ctx context.Context, client *http.Client, token, folder string) ([]File, error) {
	if err := validateDriveID(folder, true); err != nil {
		return nil, fmt.Errorf("appfeeds: drive list: %w", err)
	}

	files := make([]File, 0)
	seenTokens := make(map[string]struct{})
	pageToken := ""

	for page := 0; page < maxListPages; page++ {
		if err := ctx.Err(); err != nil {
			return nil, fmt.Errorf("appfeeds: drive list: %w", err)
		}

		q := url.Values{}
		q.Set("q", fmt.Sprintf("'%s' in parents and trashed = false and mimeType != '%s'", folder, driveFolderMIME))
		q.Set("fields", "nextPageToken,files(id,name,mimeType,size)")
		q.Set("pageSize", strconv.Itoa(maxPageSize))
		q.Set("supportsAllDrives", "true")
		q.Set("includeItemsFromAllDrives", "true")
		if pageToken != "" {
			q.Set("pageToken", pageToken)
		}

		reqURL := driveOrigin + "/drive/v3/files?" + q.Encode()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
		if err != nil {
			return nil, errors.New("appfeeds: drive list: failed to build request")
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Accept", "application/json")

		var payload struct {
			NextPageToken string `json:"nextPageToken"`
			Files         []struct {
				ID       string    `json:"id"`
				Name     string    `json:"name"`
				MimeType string    `json:"mimeType"`
				Size     jsonInt64 `json:"size"`
			} `json:"files"`
		}
		if err := doJSONRequest(ctx, client, req, "drive", "list", token, &payload); err != nil {
			return nil, err
		}

		for _, item := range payload.Files {
			if item.MimeType == driveFolderMIME {
				continue
			}
			if item.ID == "" {
				return nil, errors.New("appfeeds: drive list: malformed entry missing id")
			}
			if item.Size < 0 {
				return nil, errors.New("appfeeds: drive list: malformed entry negative size")
			}
			if len(files) >= maxListFiles {
				return nil, errors.New("appfeeds: drive list: folder exceeds maximum file count")
			}
			files = append(files, File{
				ID:   item.ID,
				Name: item.Name,
				MIME: item.MimeType,
				Size: int64(item.Size),
			})
		}

		if payload.NextPageToken == "" {
			return files, nil
		}
		if len(payload.NextPageToken) > maxCursorLen || hasControlOrSpace(payload.NextPageToken) {
			return nil, errors.New("appfeeds: drive list: invalid pagination token")
		}
		if _, dup := seenTokens[payload.NextPageToken]; dup {
			return nil, errors.New("appfeeds: drive list: pagination loop detected")
		}
		seenTokens[payload.NextPageToken] = struct{}{}
		pageToken = payload.NextPageToken
	}

	return nil, errors.New("appfeeds: drive list: exceeded maximum pagination pages")
}

func readDriveFile(ctx context.Context, client *http.Client, token, folder string, f File, limit int64) ([]byte, error) {
	if err := validateDriveID(folder, true); err != nil {
		return nil, fmt.Errorf("appfeeds: drive read: %w", err)
	}
	if err := validateDriveID(f.ID, false); err != nil {
		return nil, fmt.Errorf("appfeeds: drive read: %w", err)
	}

	q := url.Values{}
	q.Set("alt", "media")
	q.Set("supportsAllDrives", "true")
	reqURL := driveOrigin + "/drive/v3/files/" + url.PathEscape(f.ID) + "?" + q.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
	if err != nil {
		return nil, errors.New("appfeeds: drive read: failed to build request")
	}
	req.Header.Set("Authorization", "Bearer "+token)

	resp, err := executeRequest(ctx, client, req, "drive", "read", token)
	if err != nil {
		return nil, err
	}
	defer closeBody(resp.Body)

	if resp.StatusCode != http.StatusOK {
		return nil, statusError("drive", "read", resp)
	}
	return readBoundedBody(resp, "drive", "read", limit)
}

func listOneDriveFolder(ctx context.Context, client *http.Client, token, folder string) ([]File, error) {
	initialPath, err := buildOneDriveListPath(folder)
	if err != nil {
		return nil, fmt.Errorf("appfeeds: onedrive list: %w", err)
	}

	q := url.Values{}
	q.Set("$select", "id,name,size,file,folder")
	q.Set("$top", strconv.Itoa(maxPageSize))
	nextURL := graphOrigin + initialPath + "?" + q.Encode()

	files := make([]File, 0)
	seenLinks := map[string]struct{}{nextURL: {}}

	for page := 0; page < maxListPages; page++ {
		if err := ctx.Err(); err != nil {
			return nil, fmt.Errorf("appfeeds: onedrive list: %w", err)
		}

		req, err := http.NewRequestWithContext(ctx, http.MethodGet, nextURL, nil)
		if err != nil {
			return nil, errors.New("appfeeds: onedrive list: failed to build request")
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Accept", "application/json")

		var payload struct {
			Value []struct {
				ID   string `json:"id"`
				Name string `json:"name"`
				Size int64  `json:"size"`
				File *struct {
					MimeType string `json:"mimeType"`
				} `json:"file"`
				Folder *struct {
					ChildCount int `json:"childCount"`
				} `json:"folder"`
			} `json:"value"`
			NextLink string `json:"@odata.nextLink"`
		}
		if err := doJSONRequest(ctx, client, req, "onedrive", "list", token, &payload); err != nil {
			return nil, err
		}

		for _, item := range payload.Value {
			if item.Folder != nil || item.File == nil {
				continue
			}
			if item.ID == "" {
				return nil, errors.New("appfeeds: onedrive list: malformed entry missing id")
			}
			if item.Size < 0 {
				return nil, errors.New("appfeeds: onedrive list: malformed entry negative size")
			}
			if len(files) >= maxListFiles {
				return nil, errors.New("appfeeds: onedrive list: folder exceeds maximum file count")
			}
			files = append(files, File{
				ID:   item.ID,
				Name: item.Name,
				MIME: item.File.MimeType,
				Size: item.Size,
			})
		}

		if payload.NextLink == "" {
			return files, nil
		}
		validated, err := validateOneDriveNextLink(payload.NextLink)
		if err != nil {
			return nil, err
		}
		page, parseErr := url.Parse(validated)
		if parseErr != nil {
			return nil, errors.New("invalid page")
		}
		page.RawQuery = page.Query().Encode()
		if _, dup := seenLinks[page.String()]; dup {
			return nil, errors.New("appfeeds: onedrive list: pagination loop detected")
		}
		seenLinks[page.String()] = struct{}{}
		nextURL = validated
	}

	return nil, errors.New("appfeeds: onedrive list: exceeded maximum pagination pages")
}

func readOneDriveFile(ctx context.Context, client *http.Client, token, folder string, f File, limit int64) ([]byte, error) {
	if _, err := buildOneDriveListPath(folder); err != nil {
		return nil, fmt.Errorf("appfeeds: onedrive read: %w", err)
	}
	if err := validateOneDriveID(f.ID, false); err != nil {
		return nil, fmt.Errorf("appfeeds: onedrive read: %w", err)
	}

	targetURL := graphOrigin + "/v1.0/me/drive/items/" + url.PathEscape(f.ID) + "/content"
	sendAuth := true

	for hop := 0; hop <= maxRedirects; hop++ {
		if err := ctx.Err(); err != nil {
			return nil, fmt.Errorf("appfeeds: onedrive read: %w", err)
		}

		req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
		if err != nil {
			return nil, errors.New("appfeeds: onedrive read: failed to build request")
		}
		if sendAuth {
			req.Header.Set("Authorization", "Bearer "+token)
		}

		resp, err := executeRequest(ctx, client, req, "onedrive", "read", token)
		if err != nil {
			return nil, err
		}

		if resp.StatusCode == http.StatusOK {
			defer closeBody(resp.Body)
			return readBoundedBody(resp, "onedrive", "read", limit)
		}

		if isRedirectStatus(resp.StatusCode) {
			loc := resp.Header.Get("Location")
			closeBody(resp.Body)
			if hop == maxRedirects {
				return nil, errors.New("appfeeds: onedrive read: too many redirects")
			}
			validatedURL, err := validateGraphDataURL(loc)
			if err != nil {
				return nil, err
			}
			targetURL = validatedURL
			sendAuth = false
			continue
		}

		err = statusError("onedrive", "read", resp)
		closeBody(resp.Body)
		return nil, err
	}

	return nil, errors.New("appfeeds: onedrive read: too many redirects")
}

func listDropboxFolder(ctx context.Context, client *http.Client, token, folder string) ([]File, error) {
	apiPath, err := validateDropboxFolder(folder)
	if err != nil {
		return nil, fmt.Errorf("appfeeds: dropbox list: %w", err)
	}

	files := make([]File, 0)
	seenCursors := make(map[string]struct{})
	cursor := ""

	for page := 0; page < maxListPages; page++ {
		if err := ctx.Err(); err != nil {
			return nil, fmt.Errorf("appfeeds: dropbox list: %w", err)
		}

		var endpoint string
		var bodyBytes []byte
		if page == 0 {
			endpoint = dropboxAPIOrigin + "/2/files/list_folder"
			bodyBytes, err = json.Marshal(struct {
				Path           string `json:"path"`
				Recursive      bool   `json:"recursive"`
				IncludeDeleted bool   `json:"include_deleted"`
				Limit          int    `json:"limit"`
			}{
				Path:           apiPath,
				Recursive:      false,
				IncludeDeleted: false,
				Limit:          maxPageSize,
			})
		} else {
			endpoint = dropboxAPIOrigin + "/2/files/list_folder/continue"
			bodyBytes, err = json.Marshal(struct {
				Cursor string `json:"cursor"`
			}{
				Cursor: cursor,
			})
		}
		if err != nil {
			return nil, errors.New("appfeeds: dropbox list: failed to encode request")
		}

		req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(bodyBytes))
		if err != nil {
			return nil, errors.New("appfeeds: dropbox list: failed to build request")
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json")

		var payload struct {
			Entries []struct {
				Tag  string `json:".tag"`
				ID   string `json:"id"`
				Name string `json:"name"`
				Size int64  `json:"size"`
			} `json:"entries"`
			Cursor  string `json:"cursor"`
			HasMore bool   `json:"has_more"`
		}
		if err := doJSONRequest(ctx, client, req, "dropbox", "list", token, &payload); err != nil {
			return nil, err
		}

		for _, entry := range payload.Entries {
			if entry.Tag != "file" {
				continue
			}
			if entry.ID == "" {
				return nil, errors.New("appfeeds: dropbox list: malformed entry missing id")
			}
			if entry.Size < 0 {
				return nil, errors.New("appfeeds: dropbox list: malformed entry negative size")
			}
			if len(files) >= maxListFiles {
				return nil, errors.New("appfeeds: dropbox list: folder exceeds maximum file count")
			}
			files = append(files, File{
				ID:   entry.ID,
				Name: entry.Name,
				MIME: guessMIME(entry.Name),
				Size: entry.Size,
			})
		}

		if !payload.HasMore {
			return files, nil
		}
		if payload.Cursor == "" || len(payload.Cursor) > maxCursorLen || hasControlOrSpace(payload.Cursor) {
			return nil, errors.New("appfeeds: dropbox list: invalid pagination cursor")
		}
		if _, dup := seenCursors[payload.Cursor]; dup {
			return nil, errors.New("appfeeds: dropbox list: pagination loop detected")
		}
		seenCursors[payload.Cursor] = struct{}{}
		cursor = payload.Cursor
	}

	return nil, errors.New("appfeeds: dropbox list: exceeded maximum pagination pages")
}

func readDropboxFile(ctx context.Context, client *http.Client, token, folder string, f File, limit int64) ([]byte, error) {
	if _, err := validateDropboxFolder(folder); err != nil {
		return nil, fmt.Errorf("appfeeds: dropbox read: %w", err)
	}
	if err := validateDropboxFileID(folder, f.ID); err != nil {
		return nil, fmt.Errorf("appfeeds: dropbox read: %w", err)
	}

	apiArg, err := dropboxHeaderJSON(struct {
		Path string `json:"path"`
	}{Path: f.ID})
	if err != nil {
		return nil, errors.New("appfeeds: dropbox read: failed to encode download argument")
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, dropboxContentOrigin+"/2/files/download", nil)
	if err != nil {
		return nil, errors.New("appfeeds: dropbox read: failed to build request")
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Dropbox-API-Arg", apiArg)

	resp, err := executeRequest(ctx, client, req, "dropbox", "read", token)
	if err != nil {
		return nil, err
	}
	defer closeBody(resp.Body)

	if resp.StatusCode != http.StatusOK {
		return nil, statusError("dropbox", "read", resp)
	}
	return readBoundedBody(resp, "dropbox", "read", limit)
}

func doJSONRequest(ctx context.Context, client *http.Client, req *http.Request, kind, op, token string, dst any) error {
	resp, err := executeRequest(ctx, client, req, kind, op, token)
	if err != nil {
		return err
	}
	defer closeBody(resp.Body)

	if resp.StatusCode != http.StatusOK {
		return statusError(kind, op, resp)
	}
	if resp.ContentLength > maxJSONResponseBytes {
		return fmt.Errorf("appfeeds: %s %s: response exceeds maximum allowed size", kind, op)
	}
	if resp.Body == nil {
		return fmt.Errorf("appfeeds: %s %s: empty response body", kind, op)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxJSONResponseBytes+1))
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return fmt.Errorf("appfeeds: %s %s: %w", kind, op, ctxErr)
		}
		return fmt.Errorf("appfeeds: %s %s: failed to read response", kind, op)
	}
	if int64(len(data)) > maxJSONResponseBytes {
		return fmt.Errorf("appfeeds: %s %s: response exceeds maximum allowed size", kind, op)
	}
	if err := json.Unmarshal(data, dst); err != nil {
		return fmt.Errorf("appfeeds: %s %s: invalid json response", kind, op)
	}
	return nil
}

func executeRequest(ctx context.Context, client *http.Client, req *http.Request, kind, op, token string) (*http.Response, error) {
	resp, err := client.Do(req)
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, fmt.Errorf("appfeeds: %s %s: %w", kind, op, ctxErr)
		}
		return nil, sanitizeTransportError(kind, op, err, token)
	}
	if resp == nil {
		return nil, fmt.Errorf("appfeeds: %s %s: empty http response", kind, op)
	}
	return resp, nil
}

func readBoundedBody(resp *http.Response, kind, op string, limit int64) ([]byte, error) {
	if resp.ContentLength > limit {
		return nil, fmt.Errorf("appfeeds: %s %s: file exceeds size limit of %d bytes", kind, op, limit)
	}
	if resp.Body == nil {
		return []byte{}, nil
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, fmt.Errorf("appfeeds: %s %s: failed to read file content", kind, op)
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("appfeeds: %s %s: file exceeds size limit of %d bytes", kind, op, limit)
	}
	return data, nil
}

func closeBody(body io.ReadCloser) {
	if body == nil {
		return
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(body, maxErrorDrainBytes))
	_ = body.Close()
}

func statusError(kind, op string, resp *http.Response) error {
	switch resp.StatusCode {
	case http.StatusUnauthorized:
		return fmt.Errorf("appfeeds: %s %s: unauthorized (status 401)", kind, op)
	case http.StatusForbidden:
		return fmt.Errorf("appfeeds: %s %s: forbidden (status 403)", kind, op)
	case http.StatusNotFound:
		return fmt.Errorf("appfeeds: %s %s: not found (status 404)", kind, op)
	case http.StatusConflict:
		return fmt.Errorf("appfeeds: %s %s: conflict (status 409)", kind, op)
	case http.StatusTooManyRequests:
		if secs, ok := parseRetryAfterSeconds(resp.Header.Get("Retry-After")); ok {
			return fmt.Errorf("appfeeds: %s %s: rate limited (status 429, retry after %ds)", kind, op, secs)
		}
		return fmt.Errorf("appfeeds: %s %s: rate limited (status 429)", kind, op)
	default:
		if isRedirectStatus(resp.StatusCode) {
			return fmt.Errorf("appfeeds: %s %s: unexpected redirect (status %d)", kind, op, resp.StatusCode)
		}
		if resp.StatusCode >= 500 && resp.StatusCode <= 599 {
			return fmt.Errorf("appfeeds: %s %s: upstream server error (status %d)", kind, op, resp.StatusCode)
		}
		return fmt.Errorf("appfeeds: %s %s: unexpected status %d", kind, op, resp.StatusCode)
	}
}

func parseRetryAfterSeconds(raw string) (int, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return 0, false
	}
	secs, err := strconv.Atoi(trimmed)
	if err != nil || secs < 0 || secs > maxRetryAfterSecs {
		return 0, false
	}
	return secs, true
}

func sanitizeTransportError(kind, op string, err error, token string) error {
	var ue *url.Error
	inner := err
	if errors.As(err, &ue) && ue.Err != nil {
		inner = ue.Err
	}
	if errors.Is(inner, context.Canceled) {
		return fmt.Errorf("appfeeds: %s %s: %w", kind, op, context.Canceled)
	}
	if errors.Is(inner, context.DeadlineExceeded) {
		return fmt.Errorf("appfeeds: %s %s: %w", kind, op, context.DeadlineExceeded)
	}
	msg := folderSanitizeText(inner.Error(), token)
	if msg == "" {
		return fmt.Errorf("appfeeds: %s %s: transport error", kind, op)
	}
	return fmt.Errorf("appfeeds: %s %s: transport error: %s", kind, op, msg)
}

func folderSanitizeText(s, secret string) string {
	if secret != "" {
		s = strings.ReplaceAll(s, secret, "[REDACTED]")
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s) && b.Len() < maxErrMsgLen; i++ {
		c := s[i]
		if c >= 0x20 && c < 0x7f {
			b.WriteByte(c)
		} else if c == '\t' || c == '\n' || c == '\r' {
			b.WriteByte(' ')
		}
	}
	return strings.TrimSpace(b.String())
}

func validateDriveID(id string, allowRoot bool) error {
	if id == "" || len(id) > maxIDLen {
		return errors.New("invalid drive id")
	}
	if !allowRoot && id == "root" {
		return errors.New("invalid drive file id")
	}
	for i := 0; i < len(id); i++ {
		c := id[i]
		if !isAlphaNum(c) && c != '-' && c != '_' {
			return errors.New("invalid drive id")
		}
	}
	return nil
}

func validateOneDriveID(id string, allowRoot bool) error {
	if id == "" || len(id) > maxIDLen {
		return errors.New("invalid onedrive id")
	}
	if !allowRoot && strings.EqualFold(id, "root") {
		return errors.New("invalid onedrive file id")
	}
	for i := 0; i < len(id); i++ {
		c := id[i]
		if !isAlphaNum(c) && c != '-' && c != '_' && c != '!' {
			return errors.New("invalid onedrive id")
		}
	}
	return nil
}

func buildOneDriveListPath(folder string) (string, error) {
	if folder == "" || len(folder) > maxFolderPathLen {
		return "", errors.New("invalid onedrive folder")
	}
	if folder == "root" || folder == "/" {
		return "/v1.0/me/drive/root/children", nil
	}
	if strings.HasPrefix(folder, "/") {
		if strings.HasSuffix(folder, "/") || strings.ContainsAny(folder, "\\?#%:") || hasControlChar(folder) {
			return "", errors.New("invalid onedrive folder path")
		}
		parts := strings.Split(folder[1:], "/")
		escaped := make([]string, len(parts))
		for i, seg := range parts {
			if seg == "" || seg == "." || seg == ".." {
				return "", errors.New("invalid onedrive folder path")
			}
			escaped[i] = url.PathEscape(seg)
		}
		return "/v1.0/me/drive/root:/" + strings.Join(escaped, "/") + ":/children", nil
	}
	if err := validateOneDriveID(folder, false); err != nil {
		return "", errors.New("invalid onedrive folder")
	}
	return "/v1.0/me/drive/items/" + url.PathEscape(folder) + "/children", nil
}

func validateOneDriveNextLink(raw string) (string, error) {
	if raw == "" || len(raw) > maxNextLinkLen || hasControlOrSpace(raw) {
		return "", errors.New("appfeeds: onedrive list: invalid pagination link")
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", errors.New("appfeeds: onedrive list: invalid pagination link")
	}
	if u.Scheme != "https" || u.User != nil || u.Fragment != "" {
		return "", errors.New("appfeeds: onedrive list: disallowed pagination link")
	}
	if !strings.EqualFold(u.Hostname(), graphHost) {
		return "", errors.New("appfeeds: onedrive list: pagination link host mismatch")
	}
	if port := u.Port(); port != "" && port != "443" {
		return "", errors.New("appfeeds: onedrive list: disallowed pagination port")
	}
	if !strings.HasPrefix(u.Path, "/v1.0/me/drive/") {
		return "", errors.New("appfeeds: onedrive list: disallowed pagination path")
	}
	if hasUnsafePathSegment(u.Path) || hasUnsafePathSegment(u.EscapedPath()) {
		return "", errors.New("appfeeds: onedrive list: unsafe pagination path")
	}
	return u.String(), nil
}

func validateGraphDataURL(raw string) (string, error) {
	if raw == "" || len(raw) > maxRedirectURLLen || hasControlOrSpace(raw) {
		return "", errors.New("appfeeds: onedrive read: invalid redirect target")
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", errors.New("appfeeds: onedrive read: invalid redirect target")
	}
	if u.Scheme != "https" || u.User != nil || u.Fragment != "" {
		return "", errors.New("appfeeds: onedrive read: disallowed redirect target")
	}
	if port := u.Port(); port != "" && port != "443" {
		return "", errors.New("appfeeds: onedrive read: disallowed redirect port")
	}
	if !isAllowedGraphDataHost(u.Hostname()) {
		return "", errors.New("appfeeds: onedrive read: disallowed redirect host")
	}
	return u.String(), nil
}

func isAllowedGraphDataHost(host string) bool {
	h := strings.ToLower(host)
	if h == "" || len(h) > 253 || net.ParseIP(h) != nil {
		return false
	}
	labels := strings.Split(h, ".")
	if len(labels) < 3 {
		return false
	}
	for _, label := range labels {
		if len(label) == 0 || len(label) > 63 {
			return false
		}
		if !isAlphaNum(label[0]) || !isAlphaNum(label[len(label)-1]) {
			return false
		}
		for i := 0; i < len(label); i++ {
			c := label[i]
			if !isAlphaNum(c) && c != '-' {
				return false
			}
		}
	}
	for _, suffix := range allowedGraphDataHostSuffixes {
		if strings.HasSuffix(h, suffix) && len(h) > len(suffix) {
			return true
		}
	}
	return false
}

func validateDropboxFolder(folder string) (string, error) {
	if folder == "" || len(folder) > maxFolderPathLen {
		return "", errors.New("invalid dropbox folder")
	}
	if folder == "/" {
		return "", nil
	}
	if strings.HasPrefix(folder, "id:") {
		if err := validateDropboxIDToken(folder); err != nil {
			return "", errors.New("invalid dropbox folder id")
		}
		return folder, nil
	}
	if err := validateDropboxPath(folder); err != nil {
		return "", errors.New("invalid dropbox folder path")
	}
	return folder, nil
}

func validateDropboxFileID(folder, id string) error {
	if id == "" || len(id) > maxFolderPathLen {
		return errors.New("invalid dropbox file id")
	}
	if strings.HasPrefix(id, "id:") {
		return validateDropboxIDToken(id)
	}
	if err := validateDropboxPath(id); err != nil {
		return errors.New("invalid dropbox file path")
	}
	if strings.HasPrefix(folder, "/") && folder != "/" {
		prefix := strings.ToLower(folder) + "/"
		if !strings.HasPrefix(strings.ToLower(id), prefix) {
			return errors.New("dropbox file path outside folder")
		}
	}
	return nil
}

func validateDropboxIDToken(id string) error {
	if !strings.HasPrefix(id, "id:") {
		return errors.New("invalid dropbox id")
	}
	body := id[3:]
	if body == "" || len(body) > maxIDLen {
		return errors.New("invalid dropbox id")
	}
	for i := 0; i < len(body); i++ {
		c := body[i]
		if !isAlphaNum(c) && c != '-' && c != '_' {
			return errors.New("invalid dropbox id")
		}
	}
	return nil
}

func validateDropboxPath(p string) error {
	if !strings.HasPrefix(p, "/") || p == "/" || strings.HasSuffix(p, "/") {
		return errors.New("invalid dropbox path")
	}
	if strings.Contains(p, "\\") || hasControlChar(p) {
		return errors.New("invalid dropbox path")
	}
	for _, seg := range strings.Split(p[1:], "/") {
		if seg == "" || seg == "." || seg == ".." {
			return errors.New("invalid dropbox path")
		}
	}
	return nil
}

func dropboxHeaderJSON(v any) (string, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	b.Grow(len(raw))
	for _, r := range string(raw) {
		if r < 0x7f {
			b.WriteRune(r)
			continue
		}
		if r <= 0xffff {
			fmt.Fprintf(&b, "\\u%04x", r)
			continue
		}
		r1, r2 := utf16.EncodeRune(r)
		fmt.Fprintf(&b, "\\u%04x\\u%04x", r1, r2)
	}
	return b.String(), nil
}

func guessMIME(name string) string {
	ext := strings.ToLower(path.Ext(name))
	if ext == "" {
		return ""
	}
	if mt, ok := commonExtMIME[ext]; ok {
		return mt
	}
	if raw := mime.TypeByExtension(ext); raw != "" {
		if mediaType, _, err := mime.ParseMediaType(raw); err == nil {
			return mediaType
		}
		return raw
	}
	return ""
}

func isRedirectStatus(code int) bool {
	switch code {
	case http.StatusMovedPermanently,
		http.StatusFound,
		http.StatusSeeOther,
		http.StatusTemporaryRedirect,
		http.StatusPermanentRedirect:
		return true
	default:
		return false
	}
}

func hasUnsafePathSegment(p string) bool {
	if strings.ContainsAny(p, "\\\x00") {
		return true
	}
	lower := strings.ToLower(p)
	if strings.Contains(lower, "%2f") || strings.Contains(lower, "%5c") {
		return true
	}
	for _, seg := range strings.Split(lower, "/") {
		if seg == "." || seg == ".." || seg == "%2e" || seg == "%2e%2e" || seg == ".%2e" || seg == "%2e." {
			return true
		}
	}
	return false
}

func hasControlChar(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < 0x20 || s[i] == 0x7f {
			return true
		}
	}
	return false
}

func hasControlOrSpace(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] <= 0x20 || s[i] == 0x7f {
			return true
		}
	}
	return false
}

func isAlphaNum(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')
}

type jsonInt64 int64

func (n *jsonInt64) UnmarshalJSON(b []byte) error {
	s := strings.TrimSpace(string(b))
	if s == "" || s == "null" {
		*n = 0
		return nil
	}
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		unquoted, err := strconv.Unquote(s)
		if err != nil {
			return err
		}
		if unquoted == "" {
			*n = 0
			return nil
		}
		v, err := strconv.ParseInt(unquoted, 10, 64)
		if err != nil {
			return err
		}
		*n = jsonInt64(v)
		return nil
	}
	v, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return err
	}
	*n = jsonInt64(v)
	return nil
}
