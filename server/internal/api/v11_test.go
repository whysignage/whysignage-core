package api_test

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestV11PoPPDFAndPluginZip(t *testing.T) {
	h, _, _ := newTestServer(t)
	token := setupAdminToken(t, h)

	// 1. Proof-of-Play PDF export returns valid %PDF-1.4 document
	pdfRec := doJSON(t, h, http.MethodGet, "/api/v1/analytics/proof-of-play?format=pdf", token, nil)
	if pdfRec.Code != http.StatusOK || !strings.HasPrefix(pdfRec.Body.String(), "%PDF-1.4") {
		t.Fatalf("expected valid PDF report, got code=%d len=%d", pdfRec.Code, pdfRec.Body.Len())
	}

	// 2. Upload real .ZIP plugin package with real Wazero .wasm module from whysignage-sdk (or minimal inline fallback in standalone CI)
	wasmPath := filepath.Join("..", "..", "..", "..", "whysignage-sdk", "plugins", "n8n", "backend", "n8n_trigger.wasm")
	wasmBytes, err := os.ReadFile(wasmPath)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("read n8n wasm from sdk: %v", err)
		}
		wasmBytes = buildMinimalPluginInitWASM()
	}
	sum := sha256.Sum256(wasmBytes)
	wasmHex := hex.EncodeToString(sum[:])

	var zipBuf bytes.Buffer
	zw := zip.NewWriter(&zipBuf)
	f1, _ := zw.Create("plugin.json")
	_, _ = f1.Write([]byte(`{
		"id":"com.community.custom-wasm",
		"name":"Custom Community WASM",
		"version":"1.0.0",
		"description":"Plugin caricato via ZIP",
		"author":"Community",
		"license":"MIT",
		"min_core_version":"1.0.0",
		"categories":["utilities"],
		"permissions":["events.emit"],
		"layers":{"backend_wasm":{"entrypoint":"backend/mod.wasm","sha256":"` + wasmHex + `","memory_limit_mb":16}}
	}`))
	f2, _ := zw.Create("backend/mod.wasm")
	_, _ = f2.Write(wasmBytes)
	_ = zw.Close()

	var mp bytes.Buffer
	mw := multipart.NewWriter(&mp)
	fw, _ := mw.CreateFormFile("file", "custom-wasm.zip")
	_, _ = fw.Write(zipBuf.Bytes())
	_ = mw.Close()

	upReq := httptest.NewRequest(http.MethodPost, "/api/v1/plugins/upload-zip", &mp)
	upReq.Header.Set("Authorization", "Bearer "+token)
	upReq.Header.Set("Content-Type", mw.FormDataContentType())
	upRec := httptest.NewRecorder()
	h.ServeHTTP(upRec, upReq)
	if upRec.Code != http.StatusCreated || !strings.Contains(upRec.Body.String(), wasmHex) {
		t.Fatalf("plugin zip upload failed: %d %s", upRec.Code, upRec.Body.String())
	}
}

func buildMinimalPluginInitWASM() []byte {
	typeSec := []byte{0x01, 0x05, 0x01, 0x60, 0x00, 0x01, 0x7f}
	funcSec := []byte{0x03, 0x02, 0x01, 0x00}
	memSec := []byte{0x05, 0x03, 0x01, 0x00, 0x01}
	expBody := []byte{0x02}
	expBody = append(expBody, byte(len("memory")))
	expBody = append(expBody, []byte("memory")...)
	expBody = append(expBody, 0x02, 0x00)
	expBody = append(expBody, byte(len("plugin_init")))
	expBody = append(expBody, []byte("plugin_init")...)
	expBody = append(expBody, 0x00, 0x00)
	expSec := append([]byte{0x07, byte(len(expBody))}, expBody...)
	codeSec := []byte{0x0a, 0x06, 0x01, 0x04, 0x00, 0x41, 0x00, 0x0b}
	wasm := []byte{0x00, 0x61, 0x73, 0x6d, 0x01, 0x00, 0x00, 0x00}
	for _, s := range [][]byte{typeSec, funcSec, memSec, expSec, codeSec} {
		wasm = append(wasm, s...)
	}
	return wasm
}
