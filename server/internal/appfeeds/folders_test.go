package appfeeds

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

type folderRoundTripFunc func(*http.Request) (*http.Response, error)

func (f folderRoundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func mockClient(fn folderRoundTripFunc) *http.Client {
	return &http.Client{Transport: fn}
}

func folderJSONResponse(status int, body string) *http.Response {
	h := make(http.Header)
	h.Set("Content-Type", "application/json")
	return &http.Response{
		StatusCode:    status,
		Header:        h,
		Body:          io.NopCloser(strings.NewReader(body)),
		ContentLength: int64(len(body)),
	}
}

func bytesResponse(status int, data []byte, contentLength int64) *http.Response {
	return &http.Response{
		StatusCode:    status,
		Header:        make(http.Header),
		Body:          io.NopCloser(bytes.NewReader(data)),
		ContentLength: contentLength,
	}
}

func TestDriveListAndRead(t *testing.T) {
	t.Parallel()

	const tok = "ephemeral-drive-token"
	const folderID = "1Folder_ABC-123"
	var calls int

	client := mockClient(func(req *http.Request) (*http.Response, error) {
		calls++
		if req.Method != http.MethodGet {
			t.Fatalf("unexpected method: %s", req.Method)
		}
		if req.URL.Scheme != "https" || req.URL.Host != "www.googleapis.com" {
			t.Fatalf("unexpected origin: %s://%s", req.URL.Scheme, req.URL.Host)
		}
		if got := req.Header.Get("Authorization"); got != "Bearer "+tok {
			t.Fatalf("unexpected auth header: %q", got)
		}

		switch req.URL.Path {
		case "/drive/v3/files":
			q := req.URL.Query()
			if !strings.Contains(q.Get("q"), "'"+folderID+"' in parents and trashed = false") {
				t.Fatalf("unexpected drive query: %q", q.Get("q"))
			}
			if q.Get("supportsAllDrives") != "true" || q.Get("includeItemsFromAllDrives") != "true" {
				t.Fatalf("missing shared drive flags: %v", q)
			}
			switch q.Get("pageToken") {
			case "":
				return folderJSONResponse(http.StatusOK, `{
					"nextPageToken": "page-2-tok",
					"files": [
						{"id": "sub1", "name": "Nested", "mimeType": "application/vnd.google-apps.folder"},
						{"id": "img_1", "name": "welcome.png", "mimeType": "image/png", "size": "2048"}
					]
				}`), nil
			case "page-2-tok":
				return folderJSONResponse(http.StatusOK, `{
					"files": [
						{"id": "vid_2", "name": "loop.mp4", "mimeType": "video/mp4", "size": "65536"}
					]
				}`), nil
			default:
				t.Fatalf("unexpected pageToken: %q", q.Get("pageToken"))
			}
		case "/drive/v3/files/img_1":
			if req.URL.Query().Get("alt") != "media" {
				t.Fatalf("expected alt=media, got %q", req.URL.RawQuery)
			}
			return bytesResponse(http.StatusOK, []byte("PNG-BYTES"), 9), nil
		default:
			t.Fatalf("unexpected path: %s", req.URL.Path)
		}
		return nil, errors.New("unreachable")
	})

	files, err := ListFolder(context.Background(), client, "drive", tok, folderID)
	if err != nil {
		t.Fatalf("ListFolder failed: %v", err)
	}
	if len(files) != 2 {
		t.Fatalf("expected 2 files, got %d: %+v", len(files), files)
	}
	if files[0] != (File{ID: "img_1", Name: "welcome.png", MIME: "image/png", Size: 2048}) {
		t.Fatalf("unexpected file[0]: %+v", files[0])
	}
	if files[1] != (File{ID: "vid_2", Name: "loop.mp4", MIME: "video/mp4", Size: 65536}) {
		t.Fatalf("unexpected file[1]: %+v", files[1])
	}

	data, err := ReadFile(context.Background(), client, "drive", tok, folderID, files[0], 4096)
	if err != nil {
		t.Fatalf("ReadFile failed: %v", err)
	}
	if string(data) != "PNG-BYTES" {
		t.Fatalf("unexpected content: %q", string(data))
	}
	if calls != 3 {
		t.Fatalf("expected 3 HTTP calls, got %d", calls)
	}
}

func TestDriveRejectsRedirect(t *testing.T) {
	t.Parallel()

	calls := 0
	client := mockClient(func(req *http.Request) (*http.Response, error) {
		calls++
		h := make(http.Header)
		h.Set("Location", "https://evil.example.com/steal?secret=leak-me")
		return &http.Response{
			StatusCode: http.StatusFound,
			Header:     h,
			Body:       io.NopCloser(strings.NewReader("")),
		}, nil
	})

	_, err := ReadFile(context.Background(), client, "drive", "ephemeral-token", "root", File{ID: "abc123"}, 1024)
	if err == nil {
		t.Fatal("expected error on redirect")
	}
	if calls != 1 {
		t.Fatalf("redirect must not be followed; calls=%d", calls)
	}
	if strings.Contains(err.Error(), "evil.example.com") || strings.Contains(err.Error(), "leak-me") {
		t.Fatalf("error leaked redirect location: %v", err)
	}
}

func TestOneDriveListPaginationAndPathFormats(t *testing.T) {
	t.Parallel()

	const tok = "ephemeral-graph-token"

	t.Run("path folder with pagination", func(t *testing.T) {
		t.Parallel()
		calls := 0
		client := mockClient(func(req *http.Request) (*http.Response, error) {
			calls++
			if req.URL.Scheme != "https" || req.URL.Host != "graph.microsoft.com" {
				t.Fatalf("unexpected origin: %s", req.URL.String())
			}
			if got := req.Header.Get("Authorization"); got != "Bearer "+tok {
				t.Fatalf("unexpected auth header: %q", got)
			}
			switch calls {
			case 1:
				if req.URL.EscapedPath() != "/v1.0/me/drive/root:/Signage/Lobby%20Screen:/children" {
					t.Fatalf("unexpected path: %s", req.URL.EscapedPath())
				}
				return folderJSONResponse(http.StatusOK, `{
					"value": [
						{"id": "dir1", "name": "Old", "folder": {"childCount": 2}},
						{"id": "01ITEM!101", "name": "hero.webp", "size": 4096, "file": {"mimeType": "image/webp"}}
					],
					"@odata.nextLink": "https://graph.microsoft.com/v1.0/me/drive/root:/Signage/Lobby%20Screen:/children?$skiptoken=abc123"
				}`), nil
			case 2:
				if req.URL.Query().Get("$skiptoken") != "abc123" {
					t.Fatalf("unexpected query: %s", req.URL.RawQuery)
				}
				return folderJSONResponse(http.StatusOK, `{
					"value": [
						{"id": "01ITEM!102", "name": "menu.pdf", "size": 8192, "file": {"mimeType": "application/pdf"}}
					]
				}`), nil
			default:
				t.Fatalf("unexpected extra call %d", calls)
			}
			return nil, errors.New("unreachable")
		})

		files, err := ListFolder(context.Background(), client, "onedrive", tok, "/Signage/Lobby Screen")
		if err != nil {
			t.Fatalf("ListFolder failed: %v", err)
		}
		if len(files) != 2 {
			t.Fatalf("expected 2 files, got %d", len(files))
		}
		if files[0] != (File{ID: "01ITEM!101", Name: "hero.webp", MIME: "image/webp", Size: 4096}) {
			t.Fatalf("unexpected file[0]: %+v", files[0])
		}
		if files[1] != (File{ID: "01ITEM!102", Name: "menu.pdf", MIME: "application/pdf", Size: 8192}) {
			t.Fatalf("unexpected file[1]: %+v", files[1])
		}
	})

	t.Run("root and item id", func(t *testing.T) {
		t.Parallel()
		var paths []string
		client := mockClient(func(req *http.Request) (*http.Response, error) {
			paths = append(paths, req.URL.Path)
			return folderJSONResponse(http.StatusOK, `{"value":[]}`), nil
		})

		if _, err := ListFolder(context.Background(), client, "onedrive", tok, "root"); err != nil {
			t.Fatalf("root failed: %v", err)
		}
		if _, err := ListFolder(context.Background(), client, "onedrive", tok, "01FOLDER!99"); err != nil {
			t.Fatalf("item id failed: %v", err)
		}
		if len(paths) != 2 || paths[0] != "/v1.0/me/drive/root/children" || paths[1] != "/v1.0/me/drive/items/01FOLDER!99/children" {
			t.Fatalf("unexpected paths: %v", paths)
		}
	})
}

func TestOneDriveRejectsUntrustedNextLinks(t *testing.T) {
	t.Parallel()

	badLinks := []struct {
		name string
		link string
	}{
		{"cross_host", "https://evil.example.com/v1.0/me/drive/root/children?$skiptoken=2"},
		{"http_downgrade", "http://graph.microsoft.com/v1.0/me/drive/root/children?$skiptoken=2"},
		{"lookalike_host", "https://graph.microsoft.com.evil.com/v1.0/me/drive/root/children?$skiptoken=2"},
		{"userinfo", "https://user:pass@graph.microsoft.com/v1.0/me/drive/root/children?$skiptoken=2"},
		{"nonstandard_port", "https://graph.microsoft.com:8443/v1.0/me/drive/root/children?$skiptoken=2"},
		{"wrong_api_path", "https://graph.microsoft.com/v1.0/users?$skiptoken=2"},
		{"path_traversal", "https://graph.microsoft.com/v1.0/me/drive/../../users"},
		{"encoded_traversal", "https://graph.microsoft.com/v1.0/me/drive/%2e%2e/users"},
		{"fragment", "https://graph.microsoft.com/v1.0/me/drive/root/children#frag"},
		{"repeated_loop", "https://graph.microsoft.com/v1.0/me/drive/root/children?$select=id,name,size,file,folder&$top=100"},
	}

	for _, tc := range badLinks {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			calls := 0
			client := mockClient(func(req *http.Request) (*http.Response, error) {
				calls++
				if calls > 1 {
					t.Fatalf("must not follow disallowed nextLink %q", tc.link)
				}
				payload, _ := json.Marshal(map[string]any{
					"value":           []any{},
					"@odata.nextLink": tc.link,
				})
				return folderJSONResponse(http.StatusOK, string(payload)), nil
			})

			_, err := ListFolder(context.Background(), client, "onedrive", "ephemeral-graph-token", "root")
			if err == nil {
				t.Fatalf("expected error for nextLink %q", tc.link)
			}
			if calls != 1 {
				t.Fatalf("expected 1 call, got %d", calls)
			}
		})
	}
}

func TestOneDriveReadRedirectsWithoutCredentials(t *testing.T) {
	t.Parallel()

	const tok = "ephemeral-graph-secret-token"
	allowedTargets := []string{
		"https://contoso-my.sharepoint.com/personal/signage/_layouts/15/download.aspx?tempauth=sig123",
		"https://public.bn.files.1drv.com/y4mABC/video.mp4",
		"https://my.microsoftpersonalcontent.com/personal/item/content?tempauth=abc",
	}

	for _, target := range allowedTargets {
		t.Run(target, func(t *testing.T) {
			t.Parallel()
			calls := 0
			client := mockClient(func(req *http.Request) (*http.Response, error) {
				calls++
				switch calls {
				case 1:
					if req.URL.Host != "graph.microsoft.com" {
						t.Fatalf("first call must hit graph.microsoft.com, got %s", req.URL.Host)
					}
					if req.Header.Get("Authorization") != "Bearer "+tok {
						t.Fatalf("missing bearer token on Graph call")
					}
					h := make(http.Header)
					h.Set("Location", target)
					return &http.Response{
						StatusCode: http.StatusFound,
						Header:     h,
						Body:       io.NopCloser(strings.NewReader("")),
					}, nil
				case 2:
					if req.URL.String() != target {
						t.Fatalf("unexpected redirect target: %s", req.URL.String())
					}
					if auth := req.Header.Get("Authorization"); auth != "" {
						t.Fatalf("credentials MUST NOT be forwarded to redirect host; got %q", auth)
					}
					if cookie := req.Header.Get("Cookie"); cookie != "" {
						t.Fatalf("cookie MUST NOT be sent to redirect host; got %q", cookie)
					}
					return bytesResponse(http.StatusOK, []byte("MEDIA-PAYLOAD"), 13), nil
				default:
					t.Fatalf("unexpected extra call %d", calls)
				}
				return nil, errors.New("unreachable")
			})

			got, err := ReadFile(context.Background(), client, "onedrive", tok, "root", File{ID: "01ITEM!55"}, 1024)
			if err != nil {
				t.Fatalf("ReadFile failed: %v", err)
			}
			if string(got) != "MEDIA-PAYLOAD" {
				t.Fatalf("unexpected payload: %q", string(got))
			}
			if calls != 2 {
				t.Fatalf("expected 2 calls, got %d", calls)
			}
		})
	}
}

func TestOneDriveReadRejectsUnsafeRedirects(t *testing.T) {
	t.Parallel()

	badTargets := []struct {
		name   string
		target string
	}{
		{"arbitrary_host", "https://evil.example.com/payload.mp4"},
		{"lookalike_suffix", "https://sharepoint.com.evil.com/payload.mp4"},
		{"no_dot_boundary", "https://evilsharepoint.com/payload.mp4"},
		{"bare_domain", "https://sharepoint.com/payload.mp4"},
		{"http_downgrade", "http://contoso-my.sharepoint.com/payload.mp4"},
		{"userinfo", "https://user:pass@contoso-my.sharepoint.com/payload.mp4"},
		{"nonstandard_port", "https://contoso-my.sharepoint.com:8443/payload.mp4"},
		{"ip_literal", "https://169.254.169.254/latest/meta-data"},
		{"relative_url", "/v1.0/me/drive/items/other/content"},
		{"back_to_graph", "https://graph.microsoft.com/v1.0/me/drive/items/other/content"},
		{"empty_location", ""},
	}

	for _, tc := range badTargets {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			calls := 0
			client := mockClient(func(req *http.Request) (*http.Response, error) {
				calls++
				if calls > 1 {
					t.Fatalf("disallowed redirect %q was followed", tc.target)
				}
				h := make(http.Header)
				if tc.target != "" {
					h.Set("Location", tc.target)
				}
				return &http.Response{
					StatusCode: http.StatusFound,
					Header:     h,
					Body:       io.NopCloser(strings.NewReader("")),
				}, nil
			})

			_, err := ReadFile(context.Background(), client, "onedrive", "ephemeral-graph-token", "root", File{ID: "01ITEM!55"}, 1024)
			if err == nil {
				t.Fatalf("expected error for redirect target %q", tc.target)
			}
			if calls != 1 {
				t.Fatalf("expected 1 call, got %d", calls)
			}
		})
	}

	t.Run("redirect_hop_limit", func(t *testing.T) {
		t.Parallel()
		calls := 0
		client := mockClient(func(req *http.Request) (*http.Response, error) {
			calls++
			if calls > 1 && req.Header.Get("Authorization") != "" {
				t.Fatalf("auth leaked on redirect hop %d", calls)
			}
			h := make(http.Header)
			h.Set("Location", "https://contoso-my.sharepoint.com/hop")
			return &http.Response{
				StatusCode: http.StatusFound,
				Header:     h,
				Body:       io.NopCloser(strings.NewReader("")),
			}, nil
		})

		_, err := ReadFile(context.Background(), client, "onedrive", "ephemeral-graph-token", "root", File{ID: "01ITEM!55"}, 1024)
		if err == nil || !strings.Contains(err.Error(), "too many redirects") {
			t.Fatalf("expected too many redirects error, got %v", err)
		}
		if calls != maxRedirects+1 {
			t.Fatalf("expected %d calls, got %d", maxRedirects+1, calls)
		}
	})
}

func TestDropboxListAndRead(t *testing.T) {
	t.Parallel()

	const tok = "ephemeral-dropbox-token"
	var calls int

	client := mockClient(func(req *http.Request) (*http.Response, error) {
		calls++
		if req.Method != http.MethodPost {
			t.Fatalf("expected POST, got %s", req.Method)
		}
		if req.Header.Get("Authorization") != "Bearer "+tok {
			t.Fatalf("unexpected auth header: %q", req.Header.Get("Authorization"))
		}

		switch req.URL.String() {
		case "https://api.dropboxapi.com/2/files/list_folder":
			var body struct {
				Path string `json:"path"`
			}
			if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
				t.Fatalf("decode list_folder body: %v", err)
			}
			if body.Path != "" {
				t.Fatalf("dropbox root must be empty string in API payload, got %q", body.Path)
			}
			return folderJSONResponse(http.StatusOK, `{
				"entries": [
					{".tag": "folder", "id": "id:dir1", "name": "Sub"},
					{".tag": "file", "id": "id:file_1", "name": "poster.jpg", "size": 1200}
				],
				"cursor": "cur_page_2",
				"has_more": true
			}`), nil

		case "https://api.dropboxapi.com/2/files/list_folder/continue":
			var body struct {
				Cursor string `json:"cursor"`
			}
			if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
				t.Fatalf("decode continue body: %v", err)
			}
			if body.Cursor != "cur_page_2" {
				t.Fatalf("unexpected cursor: %q", body.Cursor)
			}
			return folderJSONResponse(http.StatusOK, `{
				"entries": [
					{".tag": "deleted", "id": "id:del1", "name": "old.png"},
					{".tag": "file", "id": "id:file_2", "name": "clip.mp4", "size": 50000}
				],
				"cursor": "cur_done",
				"has_more": false
			}`), nil

		case "https://content.dropboxapi.com/2/files/download":
			if ct := req.Header.Get("Content-Type"); ct != "" {
				t.Fatalf("dropbox download must not set Content-Type, got %q", ct)
			}
			arg := req.Header.Get("Dropbox-API-Arg")
			for i := 0; i < len(arg); i++ {
				if arg[i] < 0x20 || arg[i] >= 0x7f {
					t.Fatalf("Dropbox-API-Arg must be printable ASCII, got %q", arg)
				}
			}
			var parsed struct {
				Path string `json:"path"`
			}
			if err := json.Unmarshal([]byte(arg), &parsed); err != nil {
				t.Fatalf("invalid Dropbox-API-Arg JSON: %v", err)
			}
			if parsed.Path != "/Signage/café.png" && parsed.Path != "id:file_1" {
				t.Fatalf("unexpected download path: %q", parsed.Path)
			}
			return bytesResponse(http.StatusOK, []byte("DBX-FILE"), 8), nil

		default:
			t.Fatalf("unexpected URL: %s", req.URL.String())
		}
		return nil, errors.New("unreachable")
	})

	files, err := ListFolder(context.Background(), client, "dropbox", tok, "/")
	if err != nil {
		t.Fatalf("ListFolder failed: %v", err)
	}
	if len(files) != 2 {
		t.Fatalf("expected 2 files, got %d", len(files))
	}
	if files[0] != (File{ID: "id:file_1", Name: "poster.jpg", MIME: "image/jpeg", Size: 1200}) {
		t.Fatalf("unexpected file[0]: %+v", files[0])
	}
	if files[1] != (File{ID: "id:file_2", Name: "clip.mp4", MIME: "video/mp4", Size: 50000}) {
		t.Fatalf("unexpected file[1]: %+v", files[1])
	}

	gotByID, err := ReadFile(context.Background(), client, "dropbox", tok, "/", files[0], 2048)
	if err != nil || string(gotByID) != "DBX-FILE" {
		t.Fatalf("ReadFile by ID failed: got=%q err=%v", string(gotByID), err)
	}

	gotUnicode, err := ReadFile(context.Background(), client, "dropbox", tok, "/Signage", File{ID: "/Signage/café.png"}, 2048)
	if err != nil || string(gotUnicode) != "DBX-FILE" {
		t.Fatalf("ReadFile by unicode path failed: got=%q err=%v", string(gotUnicode), err)
	}
	if calls != 4 {
		t.Fatalf("expected 4 calls, got %d", calls)
	}
}

func TestValidationRejectsBeforeNetwork(t *testing.T) {
	t.Parallel()

	neverCalled := mockClient(func(req *http.Request) (*http.Response, error) {
		t.Fatalf("unexpected HTTP call for invalid input: %s", req.URL.String())
		return nil, errors.New("should not be called")
	})

	if _, err := ListFolder(nil, neverCalled, "drive", "tok", "root"); err == nil {
		t.Fatal("expected error for nil context")
	}
	if _, err := ListFolder(context.Background(), neverCalled, "s3", "tok", "root"); err == nil {
		t.Fatal("expected error for unknown kind")
	}
	if _, err := ListFolder(context.Background(), neverCalled, "drive", "", "root"); err == nil {
		t.Fatal("expected error for empty token")
	}
	if _, err := ListFolder(context.Background(), neverCalled, "drive", "bad\r\nX-Inject: 1", "root"); err == nil {
		t.Fatal("expected error for header-injection token")
	}

	badListCases := []struct {
		kind   string
		folder string
	}{
		{"drive", ""},
		{"drive", "' or '1'='1"},
		{"drive", "../secret"},
		{"drive", "a/b"},
		{"onedrive", ""},
		{"onedrive", "/Signage/"},
		{"onedrive", "/Signage/../Secrets"},
		{"onedrive", "/Signage:/children?x=1"},
		{"onedrive", "bad/id"},
		{"dropbox", ""},
		{"dropbox", "relative/path"},
		{"dropbox", "/Signage/"},
		{"dropbox", "/Signage/../Other"},
		{"dropbox", "id:"},
		{"dropbox", "id:bad/id"},
	}
	for _, tc := range badListCases {
		if _, err := ListFolder(context.Background(), neverCalled, tc.kind, "valid-token", tc.folder); err == nil {
			t.Errorf("expected ListFolder error for kind=%s folder=%q", tc.kind, tc.folder)
		}
	}

	badReadCases := []struct {
		kind   string
		folder string
		file   File
		limit  int64
	}{
		{"drive", "root", File{ID: ""}, 100},
		{"drive", "root", File{ID: "root"}, 100},
		{"drive", "root", File{ID: "../other"}, 100},
		{"drive", "root", File{ID: "abc?alt=media"}, 100},
		{"onedrive", "root", File{ID: ""}, 100},
		{"onedrive", "root", File{ID: "root"}, 100},
		{"onedrive", "root", File{ID: "id/with/slash"}, 100},
		{"dropbox", "/Signage", File{ID: ""}, 100},
		{"dropbox", "/Signage", File{ID: "/Other/file.png"}, 100},
		{"dropbox", "/Signage", File{ID: "/Signage/../Other/file.png"}, 100},
		{"drive", "root", File{ID: "abc", Size: -1}, 100},
		{"drive", "root", File{ID: "abc", Size: 200}, 100},
		{"drive", "root", File{ID: "abc", Size: 10}, -5},
	}
	for _, tc := range badReadCases {
		if _, err := ReadFile(context.Background(), neverCalled, tc.kind, "valid-token", tc.folder, tc.file, tc.limit); err == nil {
			t.Errorf("expected ReadFile error for kind=%s folder=%q file=%+v limit=%d", tc.kind, tc.folder, tc.file, tc.limit)
		}
	}
}

func TestSanitizedErrorsAndRateLimits(t *testing.T) {
	t.Parallel()

	const secretTok = "ephemeral-super-secret-token-xyz"
	const leakyBody = `{"error":"invalid token ` + secretTok + ` and internal stack trace"}`

	cases := []struct {
		name       string
		status     int
		retryAfter string
		wantSubstr string
	}{
		{"unauthorized_401", http.StatusUnauthorized, "", "401"},
		{"forbidden_403", http.StatusForbidden, "", "403"},
		{"not_found_404", http.StatusNotFound, "", "404"},
		{"rate_limited_429", http.StatusTooManyRequests, "45", "retry after 45s"},
		{"rate_limited_429_bad_header", http.StatusTooManyRequests, "evil-header-" + secretTok, "429"},
		{"server_error_503", http.StatusServiceUnavailable, "", "503"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			client := mockClient(func(req *http.Request) (*http.Response, error) {
				resp := folderJSONResponse(tc.status, leakyBody)
				if tc.retryAfter != "" {
					resp.Header.Set("Retry-After", tc.retryAfter)
				}
				return resp, nil
			})

			_, err := ListFolder(context.Background(), client, "drive", secretTok, "root")
			if err == nil {
				t.Fatalf("expected error for status %d", tc.status)
			}
			msg := err.Error()
			if !strings.Contains(msg, tc.wantSubstr) {
				t.Fatalf("expected %q in error %q", tc.wantSubstr, msg)
			}
			if strings.Contains(msg, secretTok) || strings.Contains(msg, "internal stack trace") || strings.Contains(msg, "evil-header") {
				t.Fatalf("unsanitized error leaked upstream/secret details: %q", msg)
			}
		})
	}

	t.Run("transport_error_redacts_token", func(t *testing.T) {
		t.Parallel()
		client := mockClient(func(req *http.Request) (*http.Response, error) {
			return nil, errors.New("dial failed with header " + secretTok + "\nnext line")
		})
		_, err := ListFolder(context.Background(), client, "dropbox", secretTok, "/")
		if err == nil {
			t.Fatal("expected transport error")
		}
		if strings.Contains(err.Error(), secretTok) || strings.Contains(err.Error(), "\n") {
			t.Fatalf("transport error not sanitized: %q", err.Error())
		}
	})
}

func TestBoundedResponsesAndPaginationLoops(t *testing.T) {
	t.Parallel()

	t.Run("read_body_exceeds_limit_streaming", func(t *testing.T) {
		t.Parallel()
		client := mockClient(func(req *http.Request) (*http.Response, error) {
			return bytesResponse(http.StatusOK, bytes.Repeat([]byte("A"), 129), -1), nil
		})
		_, err := ReadFile(context.Background(), client, "drive", "ephemeral-tok", "root", File{ID: "file1"}, 128)
		if err == nil || !strings.Contains(err.Error(), "exceeds size limit") {
			t.Fatalf("expected size limit error, got %v", err)
		}
	})

	t.Run("read_body_exact_limit_succeeds", func(t *testing.T) {
		t.Parallel()
		payload := bytes.Repeat([]byte("B"), 128)
		client := mockClient(func(req *http.Request) (*http.Response, error) {
			return bytesResponse(http.StatusOK, payload, 128), nil
		})
		got, err := ReadFile(context.Background(), client, "drive", "ephemeral-tok", "root", File{ID: "file1"}, 128)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !bytes.Equal(got, payload) {
			t.Fatalf("payload mismatch: len=%d", len(got))
		}
	})

	t.Run("read_rejects_large_content_length", func(t *testing.T) {
		t.Parallel()
		client := mockClient(func(req *http.Request) (*http.Response, error) {
			return bytesResponse(http.StatusOK, []byte("small"), 999999), nil
		})
		_, err := ReadFile(context.Background(), client, "dropbox", "ephemeral-tok", "/", File{ID: "id:abc"}, 128)
		if err == nil || !strings.Contains(err.Error(), "exceeds size limit") {
			t.Fatalf("expected size limit error, got %v", err)
		}
	})

	t.Run("drive_pagination_loop_rejected", func(t *testing.T) {
		t.Parallel()
		calls := 0
		client := mockClient(func(req *http.Request) (*http.Response, error) {
			calls++
			return folderJSONResponse(http.StatusOK, `{"nextPageToken":"stuck-token","files":[]}`), nil
		})
		_, err := ListFolder(context.Background(), client, "drive", "ephemeral-tok", "root")
		if err == nil || !strings.Contains(err.Error(), "pagination loop") {
			t.Fatalf("expected pagination loop error, got %v", err)
		}
		if calls != 2 {
			t.Fatalf("expected 2 calls before loop detection, got %d", calls)
		}
	})

	t.Run("dropbox_pagination_loop_rejected", func(t *testing.T) {
		t.Parallel()
		calls := 0
		client := mockClient(func(req *http.Request) (*http.Response, error) {
			calls++
			return folderJSONResponse(http.StatusOK, `{"entries":[],"cursor":"stuck-cursor","has_more":true}`), nil
		})
		_, err := ListFolder(context.Background(), client, "dropbox", "ephemeral-tok", "/")
		if err == nil || !strings.Contains(err.Error(), "pagination loop") {
			t.Fatalf("expected pagination loop error, got %v", err)
		}
		if calls != 2 {
			t.Fatalf("expected 2 calls before loop detection, got %d", calls)
		}
	})

	t.Run("json_response_exceeds_bound", func(t *testing.T) {
		t.Parallel()
		oversized := strings.Repeat(" ", maxJSONResponseBytes+1)
		client := mockClient(func(req *http.Request) (*http.Response, error) {
			return bytesResponse(http.StatusOK, []byte(oversized), -1), nil
		})
		_, err := ListFolder(context.Background(), client, "drive", "ephemeral-tok", "root")
		if err == nil || !strings.Contains(err.Error(), "maximum allowed size") {
			t.Fatalf("expected oversized JSON error, got %v", err)
		}
	})
}

func TestContextCancellation(t *testing.T) {
	t.Parallel()

	t.Run("pre_canceled", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithCancel(context.Background())
		cancel()

		client := mockClient(func(req *http.Request) (*http.Response, error) {
			t.Fatal("must not perform HTTP call on canceled context")
			return nil, nil
		})

		_, err := ListFolder(ctx, client, "drive", "ephemeral-tok", "root")
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context.Canceled, got %v", err)
		}
	})

	t.Run("canceled_mid_pagination", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithCancel(context.Background())
		calls := 0
		client := mockClient(func(req *http.Request) (*http.Response, error) {
			calls++
			cancel()
			return folderJSONResponse(http.StatusOK, `{"nextPageToken":"page-2","files":[]}`), nil
		})

		_, err := ListFolder(ctx, client, "drive", "ephemeral-tok", "root")
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context.Canceled, got %v", err)
		}
		if calls != 1 {
			t.Fatalf("expected 1 call before cancel took effect, got %d", calls)
		}
	})
}
