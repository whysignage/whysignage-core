package api_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// TestNativeMac launches a disposable profile of a locally installed macOS player.
// The loopback server adds a passive DOM probe to the bundled document.
func TestNativeMac(t *testing.T) {
	if os.Getenv("WHY_MAC_PLAYER") == "" {
		t.Skip("set WHY_MAC_PLAYER to the macOS player executable to exercise live feeds")
	}

	s, repo, ws := newTestServerInstance(t)
	h := s.Handler()
	admin := setupAdminToken(t, h)
	events := make(chan string, 150)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		if p == "/qa" {
			events <- r.URL.RawQuery
			return
		}
		if p == "/showroom.html" {
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, r)
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprint(w, strings.Replace(rec.Body.String(), "</body>", `<script>
setTimeout(() => {
  const main = document.querySelector("main")
  const id = JSON.parse(decodeURIComponent(location.hash.slice(1))).id
  const frames = [...main.querySelectorAll("svg.frames rect")].filter(rect => rect.getBoundingClientRect().width > 0)
  const content = id === "shape" ? frames.length : main.textContent.trim().length
  fetch("/qa?" + new URLSearchParams({id, content, size:main.offsetWidth, wait:document.body.classList.contains("wait")}))
}, 2900)
</script></body>`, 1))
			return
		}

		h.ServeHTTP(w, r)
	}))
	defer ts.Close()
	post := func(path string, data any) string {
		r := doJSON(t, h, "POST", "/api/v1/"+path, admin, data)
		if r.Code >= 300 {
			t.Fatal(path, r.Code)
		}
		var o struct{ ID, Token string }
		json.Unmarshal(r.Body.Bytes(), &o)
		return o.ID + o.Token
	}
	key := post("enrollment-tokens", map[string]any{"max_uses": 1, "ttl_minutes": 10, "require_manual_approval": false})
	cmd := exec.Command(os.Getenv("WHY_MAC_PLAYER"))
	cmd.Env = append(os.Environ(), fmt.Sprintf("WHYSIGNAGE_PROFILE=qa%d", time.Now().UnixNano()), "WHYSIGNAGE_DEEPLINK=whysignage://pair?"+url.Values{"server_id": {ws.ServerID}, "server_url": {ts.URL}, "token": {key}}.Encode())
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { cmd.Process.Kill(); cmd.Wait() }()
	var dev string
	for i := 0; i < 35; i++ {
		d, _ := repo.ListDevices(context.Background(), ws.ID)
		if len(d) > 0 {
			dev = d[0].ID
			break
		}
		time.Sleep(time.Second)
	}
	if dev == "" {
		t.Fatal("no device")
	}
	var items []any
	for i, id := range strings.Fields("sun jobs population holidays quakes rates retail radio menu queue transit airport shape wayfinder door lead weather hours eco ai cap") {
		cfg := map[string]string{"id": id}
		if i < 5 {
			a := strings.Fields("Roma IT IT england-and-wales world")[i]
			cfg["area"] = a
			cfg["feed"] = ts.URL + "/api/v1/public/boards/" + id + "/" + a
		}
		if i == 5 {
			cfg["feed"] = ts.URL + "/api/v1/public/reference-rates/ecb"
		}
		// Exercise the live preview first, as the editor does before publication.
		// A cold provider can take up to seven seconds, longer than this accelerated playlist.
		if feed := cfg["feed"]; feed != "" {
			preview := httptest.NewRecorder()
			h.ServeHTTP(preview, httptest.NewRequest(http.MethodGet, strings.TrimPrefix(feed, ts.URL), nil))
			if preview.Code != http.StatusOK {
				t.Fatalf("%s live preview returned HTTP %d", id, preview.Code)
			}
		}
		b, _ := json.Marshal(cfg)
		items = append(items, map[string]any{"id": "scene-" + id, "order": i, "duration_ms": 5100, "type": "web", "url": ts.URL + "/showroom.html#" + url.PathEscape(string(b))})
	}
	pl := post("playlists", map[string]any{"name": "QA", "items": items})
	tpl := post("templates", map[string]any{"name": "QA", "width": 1920, "height": 1080, "zones": []any{map[string]any{"id": "zone-main", "name": "QA", "x": 0, "y": 0, "w": 1, "h": 1, "playlist_id": pl}}})
	post("publish", map[string]any{"template_id": tpl, "device_ids": []string{dev}})
	seen := map[string]bool{}
	for len(seen) < 21 {
		select {
		case e := <-events:
			t.Log(e)
			v, _ := url.ParseQuery(e)
			if v.Get("wait") != "false" || v.Get("size") == "0" || v.Get("content") == "0" || v.Get("content") == "" {
				t.Fatal("empty or unavailable scene", e)
			}
			seen[v.Get("id")] = true
		case <-time.After(45 * time.Second):
			t.Fatal("timeout")
		}
	}
}
