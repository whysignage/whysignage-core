package api_test

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// TestThreeMacPlayers launches three disposable profiles of a locally installed macOS player.
// The loopback server adds a DOM probe and a synthetic destination tap to the bundled document.
func TestThreeMacPlayers(t *testing.T) {
	if os.Getenv("WHY_MAC_PLAYER") == "" {
		t.Skip("set WHY_MAC_PLAYER to the macOS player executable to exercise live feeds")
	}

	s, repo, ws := newTestServerInstance(t)
	h := s.Handler()
	admin := setupAdminToken(t, h)
	var version atomic.Int32
	res := doJSON(t, h, "POST", "/api/v1/screen-groups", admin, map[string]any{})
	var group struct{ Group, Writer string }
	if res.Code != 201 || json.Unmarshal(res.Body.Bytes(), &group) != nil {
		t.Fatal("group creation", res.Code)
	}
	events := make(chan string, 150)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		if p == "/menu" {
			v := version.Load()
			fmt.Fprintf(w, `{"items":[{"name":"Pizza%d","price_cents":750}],"order":"Ordina%d","short_url":"http://127.0.0.1/menu/%d"}`, v, v, v)
			return
		}
		if p == "/qa" {
			events <- r.URL.RawQuery
			return
		}
		if p == "/showroom.html" {
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, r)
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprint(w, strings.Replace(rec.Body.String(), "</body>", `<script>
const {id,panel}=JSON.parse(decodeURIComponent(location.hash.slice(1)))
let last=''
setInterval(()=>{
 const list=[...document.querySelectorAll('.scene>div')], el=list[panel-1]
 if(!el||document.body.classList.contains('wait')||list.filter(n=>n.offsetWidth).length!==1||!el.offsetWidth)return
 let value='ok'
 if(id==='menu')value=el.textContent.match(/(?:Pizza|Ordina)([01])/)?.[1]
 if(id==='wayfinder'){
   const sel=['.way-pick','.route','.way-name'][panel-1]
   value=panel===1?(+el.querySelector(sel).getAttribute('y')-370)/270:[...el.querySelectorAll(sel)].findIndex(n=>n.getAttribute('opacity')==='1')
 }
 const key=[id,panel,value].join('-')
 if(key!==last){last=key;fetch('/qa?key='+key+'&size='+innerWidth+'x'+innerHeight)}
},200)
if(id==='wayfinder'&&panel===1)setTimeout(()=>document.querySelectorAll('.scene text')[3].dispatchEvent(new MouseEvent('click',{bubbles:true})),5500)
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
	devices := map[string]bool{}
	var ids []string
	for panel := 1; panel <= 3; panel++ {
		key := post("enrollment-tokens", map[string]any{"max_uses": 1, "ttl_minutes": 10, "require_manual_approval": false})
		cmd := exec.Command(os.Getenv("WHY_MAC_PLAYER"))
		cmd.Env = append(os.Environ(), fmt.Sprintf("WHYSIGNAGE_PROFILE=qa%d", time.Now().UnixNano()), "WHYSIGNAGE_DEEPLINK=whysignage://pair?"+url.Values{"server_id": {ws.ServerID}, "server_url": {ts.URL}, "token": {key}}.Encode())
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		defer func() { cmd.Process.Kill(); cmd.Wait() }()
		t.Log("panel", panel, "pid", cmd.Process.Pid)
		var dev string
		for i := 0; i < 35; i++ {
			d, _ := repo.ListDevices(context.Background(), ws.ID)
			for _, device := range d {
				if !devices[device.ID] {
					dev = device.ID
				}
			}
			if dev != "" {
				break
			}
			time.Sleep(time.Second)
		}
		if dev == "" {
			t.Fatal("no device")
		}
		devices[dev] = true
		ids = append(ids, dev)
	}
	scenes := strings.Fields("menu wayfinder retail radio queue transit airport door lead weather hours eco ai cap")
	want := map[string]bool{}
	for n, dev := range ids {
		panel := n + 1
		w, h := 1080, 1920
		if panel == 2 {
			w, h = h, w
		}
		var items []any
		for i, id := range scenes {
			cfg := map[string]any{"id": id, "panel": panel}
			duration := 4000
			values := []string{"ok"}
			if id == "menu" {
				cfg["feed"] = ts.URL + "/menu"
				cfg["interval"] = 3
				duration = 18000
				values = []string{"0", "1"}
			}
			if id == "wayfinder" {
				cfg["group"] = group.Group
				if panel == 1 {
					cfg["writer"] = group.Writer
				}
				cfg["routeLinks"] = []string{ts.URL + "/a", ts.URL + "/b", ts.URL + "/c", ts.URL + "/d"}
				duration = 16000
				values = []string{"0", "2"}
			}
			for _, v := range values {
				want[fmt.Sprintf("%s-%d-%s", id, panel, v)] = true
			}
			b, _ := json.Marshal(cfg)
			items = append(items, map[string]any{"id": "scene-" + id, "order": i, "duration_ms": duration, "type": "web", "interactive_override": true, "url": ts.URL + "/showroom.html#" + url.PathEscape(string(b))})
		}
		pl := post("playlists", map[string]any{"name": fmt.Sprint("QA", panel), "items": items})
		tpl := post("templates", map[string]any{"name": fmt.Sprint("QA", panel), "width": w, "height": h, "zones": []any{map[string]any{"id": "zone-main", "name": "QA", "x": 0, "y": 0, "w": 1, "h": 1, "interactive": true, "playlist_id": pl}}})
		post("publish", map[string]any{"template_id": tpl, "device_ids": []string{dev}})
	}
	deadline := time.After(115 * time.Second)
	for len(want) > 0 {
		select {
		case e := <-events:
			t.Log(time.Now().Format("15:04:05.000"), e)
			v, _ := url.ParseQuery(e)
			var width, height int
			ratio := 9.0 / 16
			if strings.Contains(v.Get("key"), "-2-") {
				ratio = 16.0 / 9
			}
			if _, err := fmt.Sscanf(v.Get("size"), "%dx%d", &width, &height); err != nil || height <= 0 || math.Abs(float64(width)/float64(height)-ratio) > .01 {
				t.Fatal("unexpected aspect ratio", e)
			}
			delete(want, v.Get("key"))
			if !want["menu-1-0"] && !want["menu-2-0"] && !want["menu-3-0"] {
				version.Store(1)
			}
		case <-deadline:
			t.Fatal("missing", want)
		}
	}
}
