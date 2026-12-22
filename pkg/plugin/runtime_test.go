package plugin

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// Minimal valid WebAssembly module built programmatically:
// - Imports: whysignage.ws_log(i32,i32,i32) and whysignage.ws_kv_set(i32,i32,i32,i32)->i32
// - Memory: 1 page, initialized at offset 0 with "hi" (2 bytes) and offset 16 with "k1"/"v1"
// - Exports: memory, plugin_init() -> i32
func buildTestWASM() []byte {
	// Type section:
	// type 0: (i32, i32, i32) -> ()
	// type 1: (i32, i32, i32, i32) -> i32
	// type 2: () -> i32
	typeBody := []byte{
		0x03, // 3 types
		0x60, 0x03, 0x7f, 0x7f, 0x7f, 0x00,
		0x60, 0x04, 0x7f, 0x7f, 0x7f, 0x7f, 0x01, 0x7f,
		0x60, 0x00, 0x01, 0x7f,
	}
	typeSec := append([]byte{0x01, byte(len(typeBody))}, typeBody...)

	// Import section:
	// whysignage.ws_log (func type 0)
	// whysignage.ws_kv_set (func type 1)
	impSecBody := []byte{0x02}
	impSecBody = append(impSecBody, encodeStr("whysignage")...)
	impSecBody = append(impSecBody, encodeStr("ws_log")...)
	impSecBody = append(impSecBody, 0x00, 0x00)
	impSecBody = append(impSecBody, encodeStr("whysignage")...)
	impSecBody = append(impSecBody, encodeStr("ws_kv_set")...)
	impSecBody = append(impSecBody, 0x00, 0x01)
	impSec := append([]byte{0x02, byte(len(impSecBody))}, impSecBody...)

	// Function section: 1 local func (index 2) of type 2
	funcSec := []byte{0x03, 0x02, 0x01, 0x02}

	// Memory section: 1 memory, min 1 page
	memSec := []byte{0x05, 0x03, 0x01, 0x00, 0x01}

	// Export section: memory (mem 0), plugin_init (func 2)
	expBody := []byte{0x02}
	expBody = append(expBody, encodeStr("memory")...)
	expBody = append(expBody, 0x02, 0x00)
	expBody = append(expBody, encodeStr("plugin_init")...)
	expBody = append(expBody, 0x00, 0x02)
	expSec := append([]byte{0x07, byte(len(expBody))}, expBody...)

	// Code section: plugin_init calls ws_log(1, 0, 2) and ws_kv_set(16, 2, 20, 2), returns 0
	fnBody := []byte{
		0x00,                                           // 0 locals
		0x41, 0x01, 0x41, 0x00, 0x41, 0x02, 0x10, 0x00, // call ws_log(1, 0, 2)
		0x41, 0x10, 0x41, 0x02, 0x41, 0x14, 0x41, 0x02, 0x10, 0x01, 0x1a, // call ws_kv_set(16,2,20,2); drop
		0x41, 0x00, // i32.const 0
		0x0b, // end
	}
	codeBody := append([]byte{0x01, byte(len(fnBody))}, fnBody...)
	codeSec := append([]byte{0x0a, byte(len(codeBody))}, codeBody...)

	// Data section:
	// seg 0 at offset 0: "hi"
	// seg 1 at offset 16: "k1"
	// seg 2 at offset 20: "v1"
	dataBody := []byte{
		0x03,
		0x00, 0x41, 0x00, 0x0b, 0x02, 'h', 'i',
		0x00, 0x41, 0x10, 0x0b, 0x02, 'k', '1',
		0x00, 0x41, 0x14, 0x0b, 0x02, 'v', '1',
	}
	dataSec := append([]byte{0x0b, byte(len(dataBody))}, dataBody...)

	wasm := []byte{0x00, 0x61, 0x73, 0x6d, 0x01, 0x00, 0x00, 0x00}
	for _, s := range [][]byte{typeSec, impSec, funcSec, memSec, expSec, codeSec, dataSec} {
		wasm = append(wasm, s...)
	}
	return wasm
}

func encodeStr(s string) []byte {
	return append([]byte{byte(len(s))}, []byte(s)...)
}

func TestWazeroRuntimeExecutionAndIsolation(t *testing.T) {
	rt := NewRuntime()
	rc, err := rt.LoadAndInit(context.Background(), "com.whysignage.test", buildTestWASM(), 8)
	if err != nil {
		t.Fatalf("LoadAndInit failed: %v", err)
	}
	if rc != 0 {
		t.Fatalf("expected return code 0, got %d", rc)
	}
	logs := rt.Logs()
	if len(logs) != 1 || logs[0].Message != "hi" || logs[0].Level != 1 {
		t.Fatalf("unexpected logs: %+v", logs)
	}
	kv := rt.KVNamespace("com.whysignage.test")
	if kv["k1"] != "v1" {
		t.Fatalf("unexpected kv store: %+v", kv)
	}
	if len(rt.KVNamespace("com.whysignage.other")) != 0 {
		t.Fatal("expected isolated KV namespace per plugin")
	}
}

func TestRealGoWASMPluginsInWazero(t *testing.T) {
	var mu sync.Mutex
	seenPaths := map[string]string{}
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		if r.URL.Path == "/n8n" && r.Header.Get("X-WhySignage-Signature") == "" {
			t.Error("missing webhook signature")
		}
		seenPaths[r.URL.Path] = r.Method + ":" + string(body)
		mu.Unlock()
		if r.Method == "PROPFIND" {
			w.WriteHeader(207)
			fmt.Fprint(w, `<d:multistatus xmlns:d="DAV:"><d:response><d:href>/nextcloud/</d:href></d:response></d:multistatus>`)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"path":%q,"ok":true}`, r.URL.Path)
	}))
	defer srv.Close()

	rt := NewRuntime()
	rt.SetAllowPrivateHTTP(true)

	cases := []struct {
		id         string
		relPath    string
		eventJSON  string
		httpPath   string
		expectInit string
		expectEv   string
	}{
		{
			id:         "com.whysignage.home-assistant",
			relPath:    "ha_bridge.wasm",
			eventJSON:  `{"name":"ha.sync"}`,
			httpPath:   "/ha",
			expectInit: "ha.discovery.ready",
			expectEv:   "ha.state.synced",
		},
		{
			id:         "com.whysignage.n8n",
			relPath:    "n8n_trigger.wasm",
			eventJSON:  `{"name":"trigger_fired"}`,
			httpPath:   "/n8n",
			expectInit: "n8n.trigger.ready",
			expectEv:   "n8n.webhook.dispatched",
		},
		{
			id:         "com.whysignage.nextcloud",
			relPath:    "nextcloud_sync.wasm",
			eventJSON:  `{"name":"nextcloud.sync"}`,
			httpPath:   "/nextcloud",
			expectInit: "nextcloud.sync.ready",
			expectEv:   "nextcloud.sync.completed",
		},
	}

	for _, tc := range cases {
		t.Run(tc.id, func(t *testing.T) {
			wasmPath := filepath.Join("..", "..", "server", "internal", "pluginstore", "wasm", tc.relPath)
			wasmBytes, err := os.ReadFile(wasmPath)
			if err != nil {

				t.Fatalf("read wasm %s: %v", wasmPath, err)
			}
			rc, err := rt.LoadAndInit(context.Background(), tc.id, wasmBytes, 64)
			if err != nil || rc != 0 {
				t.Fatalf("LoadAndInit(%s) failed: rc=%d err=%v", tc.id, rc, err)
			}
			rt.httpClient = srv.Client()
			rt.SeedKV(tc.id, map[string]string{"ha_url": srv.URL + "/ha", "webhook_url": srv.URL + "/n8n", "webhook_secret": "test-only", "webdav_url": srv.URL + "/nextcloud"})

			rc, err = rt.InvokeEvent(context.Background(), tc.id, wasmBytes, 64, tc.eventJSON)
			if err != nil || rc != 0 {
				t.Fatalf("InvokeEvent(%s) failed: rc=%d err=%v", tc.id, rc, err)
			}
			kv := rt.KVNamespace(tc.id)
			if kv["status"] != "ready" {
				t.Fatalf("expected status=ready in KV, got %+v", kv)
			}

			mu.Lock()
			gotHTTP := seenPaths[tc.httpPath]
			if gotHTTP == "" {
				gotHTTP = seenPaths[tc.httpPath+"/"]
			}
			mu.Unlock()
			method := "POST"
			if tc.httpPath == "/nextcloud" {
				method = "PROPFIND"
			}
			if !strings.HasPrefix(gotHTTP, method+":") {
				t.Fatalf("expected ws_http_fetch to hit %s", tc.httpPath)
			}
			foundInit, foundEv := false, false
			for _, ev := range rt.Events() {
				if ev.PluginID == tc.id && ev.Name == tc.expectInit {
					foundInit = true
				}
				if ev.PluginID == tc.id && ev.Name == tc.expectEv {
					foundEv = true
				}
			}
			if !foundInit || !foundEv {
				t.Fatalf("missing expected events (%s, %s) in %+v", tc.expectInit, tc.expectEv, rt.Events())
			}
		})
	}
}
