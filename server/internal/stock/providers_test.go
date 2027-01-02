package stock

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func newTestClient(fn roundTripFunc) *http.Client {
	return &http.Client{
		Transport: fn,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return errors.New("redirects disabled")
		},
	}
}

func jsonResponse(status int, body string) *http.Response {
	return &http.Response{
		StatusCode: status,
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(strings.NewReader(body)),
	}
}

func TestAllowed(t *testing.T) {
	tests := []struct {
		name     string
		raw      string
		provider string
		kind     string
		want     bool
	}{
		// Valid cases
		{
			name:     "pexels photo",
			raw:      "https://images.pexels.com/photos/2014422/pexels-photo-2014422.jpeg?auto=compress&cs=tinysrgb&dpr=2&h=650&w=940",
			provider: "pexels",
			kind:     "photo",
			want:     true,
		},
		{
			name:     "pexels video preview checked as photo",
			raw:      "https://images.pexels.com/videos/2499611/free-video-2499611.jpg?auto=compress&cs=tinysrgb&h=630&w=1200",
			provider: "pexels",
			kind:     "photo",
			want:     true,
		},
		{
			name:     "pexels video",
			raw:      "https://videos.pexels.com/video-files/2499611/2499611-hd_1920_1080_24fps.mp4",
			provider: "pexels",
			kind:     "video",
			want:     true,
		},
		{
			name:     "pixabay photo get path",
			raw:      "https://pixabay.com/get/g9e1a2b3c4d5_1280.jpg",
			provider: "pixabay",
			kind:     "photo",
			want:     true,
		},
		{
			name:     "pixabay photo cdn host",
			raw:      "https://cdn.pixabay.com/video/2023/05/01/161234-823456789_medium.jpg",
			provider: "pixabay",
			kind:     "photo",
			want:     true,
		},
		{
			name:     "pixabay video cdn host",
			raw:      "https://cdn.pixabay.com/video/2023/05/01/161234-823456789_medium.mp4",
			provider: "pixabay",
			kind:     "video",
			want:     true,
		},

		// Cross-type and cross-provider rejections
		{
			name:     "pexels video host rejected as photo",
			raw:      "https://videos.pexels.com/video-files/1/1.mp4",
			provider: "pexels",
			kind:     "photo",
			want:     false,
		},
		{
			name:     "pexels photo host rejected as video",
			raw:      "https://images.pexels.com/photos/1/1.jpeg",
			provider: "pexels",
			kind:     "video",
			want:     false,
		},
		{
			name:     "pixabay get path rejected as video",
			raw:      "https://pixabay.com/get/g12345_1280.mp4",
			provider: "pixabay",
			kind:     "video",
			want:     false,
		},
		{
			name:     "pexels host rejected for pixabay",
			raw:      "https://images.pexels.com/photos/1/1.jpeg",
			provider: "pixabay",
			kind:     "photo",
			want:     false,
		},
		{
			name:     "pixabay host rejected for pexels",
			raw:      "https://cdn.pixabay.com/video/1.mp4",
			provider: "pexels",
			kind:     "video",
			want:     false,
		},

		// Scheme, host, path, port, userinfo, fragment rejections
		{
			name:     "http rejected",
			raw:      "http://images.pexels.com/photos/1/1.jpeg",
			provider: "pexels",
			kind:     "photo",
			want:     false,
		},
		{
			name:     "uppercase scheme rejected",
			raw:      "HTTPS://images.pexels.com/photos/1/1.jpeg",
			provider: "pexels",
			kind:     "photo",
			want:     false,
		},
		{
			name:     "explicit default port rejected",
			raw:      "https://images.pexels.com:443/photos/1/1.jpeg",
			provider: "pexels",
			kind:     "photo",
			want:     false,
		},
		{
			name:     "empty port colon rejected",
			raw:      "https://images.pexels.com:/photos/1/1.jpeg",
			provider: "pexels",
			kind:     "photo",
			want:     false,
		},
		{
			name:     "userinfo rejected",
			raw:      "https://user:pass@images.pexels.com/photos/1/1.jpeg",
			provider: "pexels",
			kind:     "photo",
			want:     false,
		},
		{
			name:     "empty userinfo rejected",
			raw:      "https://@images.pexels.com/photos/1/1.jpeg",
			provider: "pexels",
			kind:     "photo",
			want:     false,
		},
		{
			name:     "fragment rejected",
			raw:      "https://images.pexels.com/photos/1/1.jpeg#section",
			provider: "pexels",
			kind:     "photo",
			want:     false,
		},
		{
			name:     "empty fragment rejected",
			raw:      "https://images.pexels.com/photos/1/1.jpeg#",
			provider: "pexels",
			kind:     "photo",
			want:     false,
		},
		{
			name:     "vimeo host rejected",
			raw:      "https://player.vimeo.com/external/12345.hd.mp4",
			provider: "pexels",
			kind:     "video",
			want:     false,
		},
		{
			name:     "pexels redirect download host rejected",
			raw:      "https://www.pexels.com/video/12345/download/",
			provider: "pexels",
			kind:     "video",
			want:     false,
		},
		{
			name:     "subdomain spoofing rejected",
			raw:      "https://evil.images.pexels.com/photos/1/1.jpeg",
			provider: "pexels",
			kind:     "photo",
			want:     false,
		},
		{
			name:     "suffix spoofing rejected",
			raw:      "https://images.pexels.com.evil.example/photos/1/1.jpeg",
			provider: "pexels",
			kind:     "photo",
			want:     false,
		},
		{
			name:     "trailing dot host rejected",
			raw:      "https://images.pexels.com./photos/1/1.jpeg",
			provider: "pexels",
			kind:     "photo",
			want:     false,
		},
		{
			name:     "pixabay non-get path rejected",
			raw:      "https://pixabay.com/photos/cat-12345/",
			provider: "pixabay",
			kind:     "photo",
			want:     false,
		},
		{
			name:     "pixabay empty get path rejected",
			raw:      "https://pixabay.com/get/",
			provider: "pixabay",
			kind:     "photo",
			want:     false,
		},
		{
			name:     "pixabay traversal rejected",
			raw:      "https://pixabay.com/get/../photos/cat-12345.jpg",
			provider: "pixabay",
			kind:     "photo",
			want:     false,
		},
		{
			name:     "pixabay encoded traversal rejected",
			raw:      "https://pixabay.com/get/%2e%2e/photos/cat-12345.jpg",
			provider: "pixabay",
			kind:     "photo",
			want:     false,
		},
		{
			name:     "backslash rejected",
			raw:      "https://images.pexels.com/photos\\1.jpeg",
			provider: "pexels",
			kind:     "photo",
			want:     false,
		},
		{
			name:     "empty path rejected",
			raw:      "https://images.pexels.com/",
			provider: "pexels",
			kind:     "photo",
			want:     false,
		},
		{
			name:     "unknown provider rejected",
			raw:      "https://images.pexels.com/photos/1/1.jpeg",
			provider: "unsplash",
			kind:     "photo",
			want:     false,
		},
		{
			name:     "unknown kind rejected",
			raw:      "https://images.pexels.com/photos/1/1.jpeg",
			provider: "pexels",
			kind:     "audio",
			want:     false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := allowed(tc.raw, tc.provider, tc.kind); got != tc.want {
				t.Fatalf("allowed(%q, %q, %q) = %v, want %v", tc.raw, tc.provider, tc.kind, got, tc.want)
			}
		})
	}
}

func TestLookupPexelsPhoto(t *testing.T) {
	const testKey = "pexels-raw-test-key"

	var photos []string
	// 10 valid photos (must cap at 8) plus 2 invalid ones that must be skipped.
	photos = append(photos, `{
		"id": 9001,
		"width": 1600,
		"height": 900,
		"url": "https://evil.example/photo/9001/",
		"photographer": "Bad Page",
		"src": {
			"large2x": "https://images.pexels.com/photos/9001/9001.jpeg?dpr=2",
			"medium": "https://images.pexels.com/photos/9001/9001.jpeg?h=350"
		}
	}`)
	photos = append(photos, `{
		"id": 9002,
		"width": 1600,
		"height": 900,
		"url": "https://www.pexels.com/photo/bad-src-9002/",
		"photographer": "Bad Src",
		"src": {
			"large2x": "https://cdn.example/9002.jpeg",
			"medium": "https://images.pexels.com/photos/9002/9002.jpeg?h=350"
		}
	}`)
	for i := 1; i <= 10; i++ {
		id := 2014400 + i
		photos = append(photos, fmt.Sprintf(`{
			"id": %d,
			"width": 3000,
			"height": 2000,
			"url": "https://www.pexels.com/photo/ocean-sunset-%d/",
			"photographer": "  Photographer %d  ",
			"src": {
				"large2x": "https://images.pexels.com/photos/%d/pexels-photo-%d.jpeg?auto=compress&cs=tinysrgb&dpr=2&h=650&w=940",
				"medium": "https://images.pexels.com/photos/%d/pexels-photo-%d.jpeg?auto=compress&cs=tinysrgb&h=350"
			}
		}`, id, id, i, id, id, id, id))
	}
	payload := `{"photos":[` + strings.Join(photos, ",") + `]}`

	client := newTestClient(func(req *http.Request) (*http.Response, error) {
		if req.Method != http.MethodGet {
			t.Fatalf("method = %s, want GET", req.Method)
		}
		if req.URL.Scheme != "https" || req.URL.Host != "api.pexels.com" || req.URL.Path != "/v1/search" {
			t.Fatalf("unexpected url %s", req.URL.String())
		}
		if got := req.Header.Get("Authorization"); got != testKey {
			t.Fatalf("Authorization = %q, want raw key %q", got, testKey)
		}
		q := req.URL.Query()
		if q.Get("query") != "ocean sunset" {
			t.Fatalf("query = %q, want %q", q.Get("query"), "ocean sunset")
		}
		if q.Get("orientation") != "landscape" {
			t.Fatalf("orientation = %q, want landscape", q.Get("orientation"))
		}
		if q.Get("per_page") != "8" {
			t.Fatalf("per_page = %q, want 8", q.Get("per_page"))
		}
		return jsonResponse(http.StatusOK, payload), nil
	})

	items, err := lookup(context.Background(), client, testKey, Query{
		Provider:    "pexels",
		Kind:        "photo",
		Orientation: "landscape",
		Query:       "  ocean sunset  ",
	})
	if err != nil {
		t.Fatalf("lookup error: %v", err)
	}
	if len(items) != 8 {
		t.Fatalf("len(items) = %d, want 8", len(items))
	}

	got := items[0]
	want := Item{
		Provider: "pexels",
		Kind:     "photo",
		ID:       "2014401",
		Author:   "Photographer 1",
		Page:     "https://www.pexels.com/photo/ocean-sunset-2014401/",
		Preview:  "https://images.pexels.com/photos/2014401/pexels-photo-2014401.jpeg?auto=compress&cs=tinysrgb&h=350",
		URL:      "https://images.pexels.com/photos/2014401/pexels-photo-2014401.jpeg?auto=compress&cs=tinysrgb&dpr=2&h=650&w=940",
		Width:    3000,
		Height:   2000,
	}
	if got != want {
		t.Fatalf("items[0] = %+v, want %+v", got, want)
	}
}

func TestLookupPexelsVideo(t *testing.T) {
	const testKey = "pexels-video-key"

	payload := `{
		"videos": [
			{
				"id": 2499611,
				"width": 2160,
				"height": 3840,
				"url": "https://www.pexels.com/video/city-rain-2499611/",
				"image": "https://images.pexels.com/videos/2499611/free-video-2499611.jpg?auto=compress&cs=tinysrgb&h=630",
				"user": {"name": "Alex Rivera"},
				"video_files": [
					{"id": 1, "quality": "uhd", "file_type": "video/mp4", "width": 2160, "height": 3840, "fps": 30, "link": "https://videos.pexels.com/video-files/2499611/2499611-uhd_2160_3840_30fps.mp4"},
					{"id": 2, "quality": "hd", "file_type": "video/mp4", "width": 1080, "height": 1920, "fps": 30, "link": "https://player.vimeo.com/external/2499611.hd.mp4"},
					{"id": 3, "quality": "hd", "file_type": "video/mp4", "width": 1080, "height": 1920, "fps": 30, "link": "https://www.pexels.com/video/2499611/download/"},
					{"id": 4, "quality": "sd", "file_type": "video/mp4", "width": 540, "height": 960, "fps": 24, "link": "https://videos.pexels.com/video-files/2499611/2499611-sd_540_960_24fps.mp4"},
					{"id": 5, "quality": "hd", "file_type": "video/mp4", "width": 1080, "height": 1920, "fps": 24, "link": "https://videos.pexels.com/video-files/2499611/2499611-hd_1080_1920_24fps.mp4"},
					{"id": 6, "quality": "hd", "file_type": "video/webm", "width": 1080, "height": 1920, "fps": 60, "link": "https://videos.pexels.com/video-files/2499611/2499611-hd_1080_1920_60fps.webm"}
				]
			},
			{
				"id": 2499612,
				"width": 1080,
				"height": 1920,
				"url": "https://www.pexels.com/video/vimeo-only-2499612/",
				"image": "https://images.pexels.com/videos/2499612/thumb.jpg",
				"user": {"name": "Vimeo Only"},
				"video_files": [
					{"id": 7, "quality": "hd", "file_type": "video/mp4", "width": 1080, "height": 1920, "fps": 30, "link": "https://player.vimeo.com/external/2499612.hd.mp4"}
				]
			},
			{
				"id": 2499613,
				"width": 1920,
				"height": 1080,
				"url": "https://www.pexels.com/video/wrong-orientation-2499613/",
				"image": "https://images.pexels.com/videos/2499613/thumb.jpg",
				"user": {"name": "Landscape Clip"},
				"video_files": [
					{"id": 8, "quality": "hd", "file_type": "video/mp4", "width": 1920, "height": 1080, "fps": 30, "link": "https://videos.pexels.com/video-files/2499613/2499613-hd_1920_1080_30fps.mp4"}
				]
			},
			{
				"id": 2499614,
				"width": 1080,
				"height": 1920,
				"url": "http://www.pexels.com/video/insecure-page-2499614/",
				"image": "https://images.pexels.com/videos/2499614/thumb.jpg",
				"user": {"name": "Insecure Page"},
				"video_files": [
					{"id": 9, "quality": "hd", "file_type": "video/mp4", "width": 1080, "height": 1920, "fps": 30, "link": "https://videos.pexels.com/video-files/2499614/2499614-hd_1080_1920_30fps.mp4"}
				]
			}
		]
	}`

	client := newTestClient(func(req *http.Request) (*http.Response, error) {
		if req.URL.Scheme != "https" || req.URL.Host != "api.pexels.com" || req.URL.Path != "/v1/videos/search" {
			t.Fatalf("unexpected url %s", req.URL.String())
		}
		if req.Header.Get("Authorization") != testKey {
			t.Fatalf("missing raw Authorization header")
		}
		if req.URL.Query().Get("orientation") != "portrait" {
			t.Fatalf("orientation = %q, want portrait", req.URL.Query().Get("orientation"))
		}
		return jsonResponse(http.StatusOK, payload), nil
	})

	items, err := lookup(context.Background(), client, testKey, Query{
		Provider:    "pexels",
		Kind:        "video",
		Orientation: "portrait",
		Query:       "city rain",
	})
	if err != nil {
		t.Fatalf("lookup error: %v", err)
	}
	if len(items) != 1 {
		t.Fatalf("len(items) = %d, want 1", len(items))
	}

	want := Item{
		Provider: "pexels",
		Kind:     "video",
		ID:       "2499611",
		Author:   "Alex Rivera",
		Page:     "https://www.pexels.com/video/city-rain-2499611/",
		Preview:  "https://images.pexels.com/videos/2499611/free-video-2499611.jpg?auto=compress&cs=tinysrgb&h=630",
		URL:      "https://videos.pexels.com/video-files/2499611/2499611-hd_1080_1920_24fps.mp4",
		Width:    1080,
		Height:   1920,
	}
	if items[0] != want {
		t.Fatalf("items[0] = %+v, want %+v", items[0], want)
	}
}

func TestLookupPixabayPhoto(t *testing.T) {
	const testKey = "pixabay-photo-key"

	var hits []string
	hits = append(hits, `{
		"id": 1000,
		"pageURL": "https://evil.example/photos/bad-1000/",
		"webformatURL": "https://pixabay.com/get/gbad_640.jpg",
		"largeImageURL": "https://pixabay.com/get/gbad_1280.jpg",
		"imageWidth": 2000,
		"imageHeight": 3000,
		"user": "BadCredit"
	}`)
	for i := 1; i <= 9; i++ {
		id := 195800 + i
		hits = append(hits, fmt.Sprintf(`{
			"id": %d,
			"pageURL": "https://pixabay.com/photos/forest-trail-%d/",
			"webformatURL": "https://pixabay.com/get/g%d_640.jpg",
			"largeImageURL": "https://pixabay.com/get/g%d_1280.jpg",
			"imageWidth": 2400,
			"imageHeight": 3600,
			"user": "NatureUser%d"
		}`, id, id, id, id, i))
	}
	payload := `{"hits":[` + strings.Join(hits, ",") + `]}`

	client := newTestClient(func(req *http.Request) (*http.Response, error) {
		if req.URL.Scheme != "https" || req.URL.Host != "pixabay.com" || req.URL.Path != "/api/" {
			t.Fatalf("unexpected url %s", req.URL.String())
		}
		if req.Header.Get("Authorization") != "" {
			t.Fatalf("unexpected Authorization header on pixabay request")
		}
		q := req.URL.Query()
		if q.Get("key") != testKey {
			t.Fatalf("key = %q, want %q", q.Get("key"), testKey)
		}
		if q.Get("q") != "forest trail" {
			t.Fatalf("q = %q, want %q", q.Get("q"), "forest trail")
		}
		if q.Get("safesearch") != "true" {
			t.Fatalf("safesearch = %q, want true", q.Get("safesearch"))
		}
		if q.Get("image_type") != "photo" {
			t.Fatalf("image_type = %q, want photo", q.Get("image_type"))
		}
		if q.Get("orientation") != "vertical" {
			t.Fatalf("orientation = %q, want vertical", q.Get("orientation"))
		}
		return jsonResponse(http.StatusOK, payload), nil
	})

	items, err := lookup(context.Background(), client, testKey, Query{
		Provider:    "pixabay",
		Kind:        "photo",
		Orientation: "portrait",
		Query:       "forest trail",
	})
	if err != nil {
		t.Fatalf("lookup error: %v", err)
	}
	if len(items) != 8 {
		t.Fatalf("len(items) = %d, want 8", len(items))
	}

	want := Item{
		Provider: "pixabay",
		Kind:     "photo",
		ID:       "195801",
		Author:   "NatureUser1",
		Page:     "https://pixabay.com/photos/forest-trail-195801/",
		Preview:  "https://pixabay.com/get/g195801_640.jpg",
		URL:      "https://pixabay.com/get/g195801_1280.jpg",
		Width:    2400,
		Height:   3600,
	}
	if items[0] != want {
		t.Fatalf("items[0] = %+v, want %+v", items[0], want)
	}

	// Verify landscape maps to horizontal.
	var gotOrientation string
	client2 := newTestClient(func(req *http.Request) (*http.Response, error) {
		gotOrientation = req.URL.Query().Get("orientation")
		return jsonResponse(http.StatusOK, `{"hits":[]}`), nil
	})
	empty, err := lookup(context.Background(), client2, testKey, Query{
		Provider:    "pixabay",
		Kind:        "photo",
		Orientation: "landscape",
		Query:       "clouds",
	})
	if err != nil {
		t.Fatalf("lookup error: %v", err)
	}
	if gotOrientation != "horizontal" {
		t.Fatalf("orientation = %q, want horizontal", gotOrientation)
	}
	if empty == nil || len(empty) != 0 {
		t.Fatalf("expected non-nil empty slice, got %#v", empty)
	}
}

func TestLookupPixabayVideoLocalOrientationFilter(t *testing.T) {
	const testKey = "pixabay-video-key"

	payload := `{
		"hits": [
			{
				"id": 38547,
				"pageURL": "https://pixabay.com/videos/ocean-waves-38547/",
				"user": "WaveMaker",
				"videos": {
					"medium": {
						"url": "https://cdn.pixabay.com/video/2020/05/09/38547-418005851_medium.mp4",
						"width": 1280,
						"height": 720,
						"thumbnail": "https://cdn.pixabay.com/video/2020/05/09/38547-418005851_medium.jpg"
					}
				}
			},
			{
				"id": 38548,
				"pageURL": "https://pixabay.com/videos/vertical-rain-38548/",
				"user": "RainMaker",
				"videos": {
					"medium": {
						"url": "https://cdn.pixabay.com/video/2020/05/09/38548_medium.mp4",
						"width": 720,
						"height": 1280,
						"thumbnail": "https://cdn.pixabay.com/video/2020/05/09/38548_medium.jpg"
					}
				}
			},
			{
				"id": 38549,
				"pageURL": "https://pixabay.com/videos/square-loop-38549/",
				"user": "SquareMaker",
				"videos": {
					"medium": {
						"url": "https://cdn.pixabay.com/video/2020/05/09/38549_medium.mp4",
						"width": 720,
						"height": 720,
						"thumbnail": "https://cdn.pixabay.com/video/2020/05/09/38549_medium.jpg"
					}
				}
			},
			{
				"id": 38550,
				"pageURL": "https://pixabay.com/videos/bad-thumb-38550/",
				"user": "BadThumb",
				"videos": {
					"medium": {
						"url": "https://cdn.pixabay.com/video/2020/05/09/38550_medium.mp4",
						"width": 1280,
						"height": 720,
						"thumbnail": "https://i.vimeocdn.com/video/38550.jpg"
					}
				}
			},
			{
				"id": 38551,
				"pageURL": "https://pixabay.com/videos/bad-video-host-38551/",
				"user": "BadHost",
				"videos": {
					"medium": {
						"url": "https://pixabay.com/get/38551_medium.mp4",
						"width": 1280,
						"height": 720,
						"thumbnail": "https://cdn.pixabay.com/video/2020/05/09/38551_medium.jpg"
					}
				}
			}
		]
	}`

	client := newTestClient(func(req *http.Request) (*http.Response, error) {
		if req.URL.Scheme != "https" || req.URL.Host != "pixabay.com" || req.URL.Path != "/api/videos/" {
			t.Fatalf("unexpected url %s", req.URL.String())
		}
		q := req.URL.Query()
		if q.Get("key") != testKey || q.Get("safesearch") != "true" || q.Get("q") != "waves" {
			t.Fatalf("unexpected query %s", q.Encode())
		}
		if q.Has("image_type") || q.Has("orientation") {
			t.Fatalf("video request should not include image_type or orientation: %s", q.Encode())
		}
		return jsonResponse(http.StatusOK, payload), nil
	})

	landscapeItems, err := lookup(context.Background(), client, testKey, Query{
		Provider:    "pixabay",
		Kind:        "video",
		Orientation: "landscape",
		Query:       "waves",
	})
	if err != nil {
		t.Fatalf("landscape lookup error: %v", err)
	}
	if len(landscapeItems) != 1 {
		t.Fatalf("landscape len = %d, want 1", len(landscapeItems))
	}
	wantLandscape := Item{
		Provider: "pixabay",
		Kind:     "video",
		ID:       "38547",
		Author:   "WaveMaker",
		Page:     "https://pixabay.com/videos/ocean-waves-38547/",
		Preview:  "https://cdn.pixabay.com/video/2020/05/09/38547-418005851_medium.jpg",
		URL:      "https://cdn.pixabay.com/video/2020/05/09/38547-418005851_medium.mp4",
		Width:    1280,
		Height:   720,
	}
	if landscapeItems[0] != wantLandscape {
		t.Fatalf("landscapeItems[0] = %+v, want %+v", landscapeItems[0], wantLandscape)
	}

	portraitItems, err := lookup(context.Background(), client, testKey, Query{
		Provider:    "pixabay",
		Kind:        "video",
		Orientation: "portrait",
		Query:       "waves",
	})
	if err != nil {
		t.Fatalf("portrait lookup error: %v", err)
	}
	if len(portraitItems) != 1 || portraitItems[0].ID != "38548" {
		t.Fatalf("portraitItems = %+v, want only ID 38548", portraitItems)
	}

	anyItems, err := lookup(context.Background(), client, testKey, Query{
		Provider:    "pixabay",
		Kind:        "video",
		Orientation: "any",
		Query:       "waves",
	})
	if err != nil {
		t.Fatalf("any lookup error: %v", err)
	}
	if len(anyItems) != 3 {
		t.Fatalf("any len = %d, want 3 (landscape+portrait+square)", len(anyItems))
	}
}

func TestLookupValidationErrors(t *testing.T) {
	client := newTestClient(func(req *http.Request) (*http.Response, error) {
		return jsonResponse(http.StatusOK, `{"photos":[]}`), nil
	})

	cases := []struct {
		name   string
		client *http.Client
		key    string
		q      Query
	}{
		{"nil client", nil, "k", Query{Provider: "pexels", Kind: "photo", Orientation: "any", Query: "cats"}},
		{"empty key", client, "   ", Query{Provider: "pexels", Kind: "photo", Orientation: "any", Query: "cats"}},
		{"bad provider", client, "k", Query{Provider: "other", Kind: "photo", Orientation: "any", Query: "cats"}},
		{"bad kind", client, "k", Query{Provider: "pexels", Kind: "audio", Orientation: "any", Query: "cats"}},
		{"bad orientation", client, "k", Query{Provider: "pexels", Kind: "photo", Orientation: "square", Query: "cats"}},
		{"query too short", client, "k", Query{Provider: "pexels", Kind: "photo", Orientation: "any", Query: " a "}},
		{"query too long", client, "k", Query{Provider: "pexels", Kind: "photo", Orientation: "any", Query: strings.Repeat("a", 81)}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := lookup(context.Background(), tc.client, tc.key, tc.q); err == nil {
				t.Fatalf("expected error for %s", tc.name)
			}
		})
	}

	// Multibyte 2-rune query should be accepted.
	if _, err := lookup(context.Background(), client, "k", Query{
		Provider:    "pexels",
		Kind:        "photo",
		Orientation: "any",
		Query:       "東京",
	}); err != nil {
		t.Fatalf("expected 2-rune unicode query to succeed, got %v", err)
	}
}

func TestLookupErrorsNoKeyLeakAndLimits(t *testing.T) {
	const secretKey = "super+secret/pixabay=key"
	escapedKey := url.QueryEscape(secretKey)

	assertNoKeyLeak := func(t *testing.T, err error) {
		t.Helper()
		if err == nil {
			t.Fatal("expected error, got nil")
		}
		if strings.Contains(err.Error(), secretKey) || strings.Contains(err.Error(), escapedKey) {
			t.Fatalf("error leaked api key: %q", err.Error())
		}
	}

	t.Run("transport error never leaks pixabay key", func(t *testing.T) {
		client := newTestClient(func(req *http.Request) (*http.Response, error) {
			return nil, fmt.Errorf("dial failed for %s", req.URL.String())
		})
		_, err := lookup(context.Background(), client, secretKey, Query{
			Provider: "pixabay", Kind: "photo", Orientation: "any", Query: "mountains",
		})
		assertNoKeyLeak(t, err)
	})

	t.Run("redirect blocked by client never leaks key", func(t *testing.T) {
		client := newTestClient(func(req *http.Request) (*http.Response, error) {
			resp := jsonResponse(http.StatusFound, "")
			resp.Header.Set("Location", "https://evil.example/redirect")
			return resp, nil
		})
		_, err := lookup(context.Background(), client, secretKey, Query{
			Provider: "pixabay", Kind: "photo", Orientation: "any", Query: "mountains",
		})
		assertNoKeyLeak(t, err)
	})

	t.Run("redirect with ErrUseLastResponse fails cleanly", func(t *testing.T) {
		client := &http.Client{
			Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
				resp := jsonResponse(http.StatusFound, "")
				resp.Header.Set("Location", "https://evil.example/redirect")
				return resp, nil
			}),
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		}
		_, err := lookup(context.Background(), client, secretKey, Query{
			Provider: "pixabay", Kind: "photo", Orientation: "any", Query: "mountains",
		})
		assertNoKeyLeak(t, err)
	})

	t.Run("upstream error status never leaks key or body", func(t *testing.T) {
		client := newTestClient(func(req *http.Request) (*http.Response, error) {
			return jsonResponse(http.StatusTooManyRequests, "rate limit for "+secretKey), nil
		})
		_, err := lookup(context.Background(), client, secretKey, Query{
			Provider: "pixabay", Kind: "video", Orientation: "any", Query: "mountains",
		})
		assertNoKeyLeak(t, err)
	})

	t.Run("upstream 500 error", func(t *testing.T) {
		client := newTestClient(func(req *http.Request) (*http.Response, error) {
			return jsonResponse(http.StatusInternalServerError, "boom"), nil
		})
		_, err := lookup(context.Background(), client, secretKey, Query{
			Provider: "pexels", Kind: "photo", Orientation: "any", Query: "mountains",
		})
		assertNoKeyLeak(t, err)
	})

	t.Run("invalid json never leaks key or body", func(t *testing.T) {
		client := newTestClient(func(req *http.Request) (*http.Response, error) {
			return jsonResponse(http.StatusOK, "{invalid "+secretKey), nil
		})
		_, err := lookup(context.Background(), client, secretKey, Query{
			Provider: "pixabay", Kind: "photo", Orientation: "any", Query: "mountains",
		})
		assertNoKeyLeak(t, err)
	})

	t.Run("response over 2MiB rejected", func(t *testing.T) {
		oversized := append([]byte(`{"photos":[]}`), bytes.Repeat([]byte(" "), maxResponseBytes)...)
		client := newTestClient(func(req *http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": []string{"application/json"}},
				Body:       io.NopCloser(bytes.NewReader(oversized)),
			}, nil
		})
		_, err := lookup(context.Background(), client, secretKey, Query{
			Provider: "pexels", Kind: "photo", Orientation: "any", Query: "mountains",
		})
		assertNoKeyLeak(t, err)
	})

	t.Run("response of exact 2MiB accepted", func(t *testing.T) {
		prefix := []byte(`{"photos":[]}`)
		exact := append(prefix, bytes.Repeat([]byte(" "), maxResponseBytes-len(prefix))...)
		client := newTestClient(func(req *http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": []string{"application/json"}},
				Body:       io.NopCloser(bytes.NewReader(exact)),
			}, nil
		})
		items, err := lookup(context.Background(), client, secretKey, Query{
			Provider: "pexels", Kind: "photo", Orientation: "any", Query: "mountains",
		})
		if err != nil {
			t.Fatalf("expected exact 2MiB response to succeed, got %v", err)
		}
		if len(items) != 0 {
			t.Fatalf("len(items) = %d, want 0", len(items))
		}
	})

	t.Run("context canceled preserved without leaking key", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		client := newTestClient(func(req *http.Request) (*http.Response, error) {
			return nil, req.Context().Err()
		})
		_, err := lookup(ctx, client, secretKey, Query{
			Provider: "pixabay", Kind: "photo", Orientation: "any", Query: "mountains",
		})
		assertNoKeyLeak(t, err)
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context.Canceled, got %v", err)
		}
	})
}
