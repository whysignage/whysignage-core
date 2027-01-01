package api_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"github.com/whysignage/whysignage-core/pkg/wayfinder"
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

func TestScreenGroupIsolation(t *testing.T) {
	s, _, _ := newTestServerInstance(t)
	h := s.Handler()
	admin := setupAdminToken(t, h)
	newGroup := func() map[string]string {
		r := doJSON(t, h, "POST", "/api/v1/screen-groups", admin, map[string]any{})
		var result map[string]string
		if r.Code != 201 || json.Unmarshal(r.Body.Bytes(), &result) != nil {
			t.Fatal(r.Code)
		}
		return result
	}
	a, b := newGroup(), newGroup()
	endpoint := "/api/v1/public/screen-groups/" + a["group"]
	for _, key := range []string{"", b["writer"], a["writer"]} {
		req := httptest.NewRequest("POST", endpoint, strings.NewReader(`{"route":2,"destination":"east"}`))
		req.Header.Set("X-Screen-Writer", key)
		r := httptest.NewRecorder()
		h.ServeHTTP(r, req)
		if (key == a["writer"] && r.Code != 204) || (key != a["writer"] && r.Code != 403) {
			t.Fatal(r.Code)
		}
	}
	for _, g := range []map[string]string{a, b} {
		res := doJSON(t, h, "GET", "/api/v1/public/screen-groups/"+g["group"], "", nil)
		if res.Code != 200 || strings.Contains(res.Body.String(), "east") != (a["group"] == g["group"]) || strings.Contains(res.Body.String(), g["writer"]) {
			t.Fatal("isolation")
		}
	}
}

// Optional local integration. The floor background is supplied separately.
// Coordinates refer to the 356×374 drawing of La Rotonda by Palladio.
// The graph is a demonstration, not a survey of the current visitor routes.
func TestGroupBuilding(t *testing.T) {
	if os.Getenv("WHY_GROUP_BROWSER") != "1" {
		t.Skip("requires Playwright and a built frontend")
	}
	s, repo, ws := newTestServerInstance(t)
	h := s.Handler()
	admin := setupAdminToken(t, h)
	image := `<svg xmlns="http://www.w3.org/2000/svg" viewBox="90 202 174 174"><rect width="356" height="374" fill="#eee"/></svg>`
	if path := os.Getenv("WHY_GROUP_PLAN"); path != "" {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		image = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="90 202 174 174"><image width="356" height="374" href="data:image/jpeg;base64,` + base64.StdEncoding.EncodeToString(data) + `"/></svg>`
	}
	graph := wayfinder.Building{ID: "villa", Name: "La Rotonda · Prova", DefaultLocale: "it",
		Floors: []wayfinder.Floor{{ID: "p", Label: "Piano nobile", WidthM: 42, HeightM: 42, SVGData: image}},
		Nodes: []wayfinder.NavNode{
			{ID: "entry", FloorID: "p", X: 21, Y: 33, Label: "Ingresso", Kind: "kiosk", Accessible: true},
			{ID: "center", FloorID: "p", X: 21, Y: 21, Label: "Salone", Kind: "poi", Accessible: true},
			{ID: "portico", FloorID: "p", X: 33, Y: 21, Label: "Portico est", Kind: "poi", Accessible: true}},
		Edges: []wayfinder.NavEdge{{ID: "a", FromNodeID: "entry", ToNodeID: "center", Kind: "walk", DistanceM: 12, Accessible: true, Bidirectional: true}, {ID: "b", FromNodeID: "center", ToNodeID: "portico", Kind: "walk", DistanceM: 12, Accessible: true, Bidirectional: true}},
		POIs:  []wayfinder.POI{{ID: "hall", Name: "Salone", NodeID: "center", FloorID: "p"}, {ID: "east", Name: "Portico est", NodeID: "portico", FloorID: "p"}}}
	rec := doJSON(t, h, "POST", "/api/v1/wayfinder/buildings", admin, graph)
	if rec.Code != 201 {
		t.Fatal("building", rec.Code)
	}
	var native atomic.Bool
	events := make(chan string, 128)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if native.Load() && r.URL.Path == "/screen-check" {
			events <- r.URL.RawQuery
			return
		}
		if native.Load() && r.URL.Path == "/showroom.html" {
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, r)
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprint(w, strings.Replace(rec.Body.String(), "</body>", `<script>
 let previous=''
 const watch=setInterval(()=>{
  const el=document.querySelector('[data-destination]')
  if(!el||!el.offsetWidth||el.dataset.destination===previous)return
  previous=el.dataset.destination
  const panel=JSON.parse(decodeURIComponent(location.hash.slice(1))).panel
  fetch('/screen-check?'+panel+'-'+previous)
  if(panel===1&&previous==='hall')setTimeout(()=>el.querySelectorAll('button')[1].click(),4000)
 },100)
 </script></body>`, 1))
			return
		}
		h.ServeHTTP(w, r)
	}))
	defer ts.Close()
	cmd := exec.Command("node", "../../../web/showroom/group-check.mjs")
	cmd.Env = append(os.Environ(), "WHY_URL="+ts.URL, "WHY_TEST_TOKEN="+admin)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	t.Log("editor created group, selected Portico est on three browser panels", ts.URL)
	if os.Getenv("WHY_MAC_PLAYER") == "" {
		return
	}
	post := func(path string, data any) string {
		r := doJSON(t, h, "POST", "/api/v1/"+path, admin, data)
		if r.Code >= 300 {
			t.Fatal(path, r.Code)
		}
		var o struct{ Token string }
		json.Unmarshal(r.Body.Bytes(), &o)
		return o.Token
	}
	native.Store(true)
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
	templates, err := repo.ListTemplates(context.Background(), ws.ID)
	if err != nil {
		t.Fatal(err)
	}
	for i, name := range []string{"Sinistro", "Centrale", "Destro"} {
		found := false
		for _, tpl := range templates {
			if tpl.Name == "Percorsi · "+name {
				post("publish", map[string]any{"device_ids": []string{ids[i]}, "template_id": tpl.ID})
				found = true
			}
		}
		if !found {
			t.Fatal(name)
		}
	}
	t.Log("published", ts.URL)
	reqCfg := func() map[string]string {
		pls, err := repo.ListPlaylists(context.Background(), ws.ID)
		if err != nil {
			t.Fatal(err)
		}
		for _, pl := range pls {
			if pl.Name == "Percorsi · Sinistro" {
				u, _ := url.Parse(pl.Items[0].URL)
				var cfg struct{ Writer, Group string }
				json.Unmarshal([]byte(u.Fragment), &cfg)
				return map[string]string{"group": cfg.Group, "writer": cfg.Writer}
			}
		}
		t.Fatal("missing controller")
		return nil
	}()
	seen := map[string]bool{}
	deadline := time.After(45 * time.Second)
	for index, name := range []string{"east", "hall", "east"} {
		if index == 1 {
			req := httptest.NewRequest("POST", "/api/v1/public/screen-groups/"+reqCfg["group"], strings.NewReader(`{"route":0,"destination":"hall"}`))
			req.Header.Set("X-Screen-Writer", reqCfg["writer"])
			r := httptest.NewRecorder()
			h.ServeHTTP(r, req)
			if r.Code != 204 {
				t.Fatal(r.Code)
			}
		}
		for i := 1; i <= 3; i++ {
			k := fmt.Sprintf("%d-%s", i, name)
			for !seen[k] {
				select {
				case event := <-events:
					t.Log(event)
					seen[event] = true
				case <-deadline:
					t.Fatal("missing", k)
				}
			}
		}
		seen = map[string]bool{}
	}
	if file := os.Getenv("WHY_GROUP_HOLD"); file != "" {
		for i := 0; i < 240; i++ {
			if _, err := os.Stat(file); err != nil {
				break
			}
			time.Sleep(time.Second)
		}
	}
}
