package main

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestStdioBridgeForwardingSigningAndSessionCleanup(t *testing.T) {
	var seenSession, seenSig, seenToken string
	var deletedSession bool

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/mcp" {
			http.NotFound(w, r)
			return
		}
		seenToken = r.Header.Get("Authorization")
		if r.Method == http.MethodDelete {
			deletedSession = r.Header.Get("Mcp-Session-Id") == "sess-42"
			w.WriteHeader(http.StatusNoContent)
			return
		}
		body, _ := io.ReadAll(r.Body)
		ts := r.Header.Get("X-Agent-Timestamp")
		nonce := r.Header.Get("X-Agent-Nonce")
		sig := r.Header.Get("X-Agent-Signature")
		sum := sha256.Sum256(body)
		canonical := strings.Join([]string{"POST", "/api/v1/mcp", ts, nonce, hex.EncodeToString(sum[:])}, "\n")
		mac := hmac.New(sha256.New, []byte("secret-xyz"))
		mac.Write([]byte(canonical))
		if hmac.Equal([]byte(sig), []byte(hex.EncodeToString(mac.Sum(nil)))) {
			seenSig = sig
		}
		if r.Header.Get("Mcp-Session-Id") != "" {
			seenSession = r.Header.Get("Mcp-Session-Id")
		}
		w.Header().Set("Mcp-Session-Id", "sess-42")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":{"ok":true}}`))
	}))
	defer srv.Close()

	bridge, err := NewBridge(srv.URL, "wsag_testtoken", "secret-xyz")
	if err != nil {
		t.Fatalf("NewBridge: %v", err)
	}
	in := bytes.NewBufferString("{\"jsonrpc\":\"2.0\",\"id\":1,\"method\":\"initialize\"}\n{\"jsonrpc\":\"2.0\",\"id\":2,\"method\":\"tools/list\"}\n")
	var out bytes.Buffer
	if err := bridge.Run(context.Background(), in, &out); err != nil {
		t.Fatalf("Bridge.Run: %v", err)
	}
	if seenToken != "Bearer wsag_testtoken" {
		t.Fatalf("expected bearer header, got %q", seenToken)
	}
	if seenSig == "" {
		t.Fatalf("expected valid HMAC-SHA256 signature on forwarded request")
	}
	if seenSession != "sess-42" {
		t.Fatalf("expected second frame to carry Mcp-Session-Id sess-42, got %q", seenSession)
	}
	if !deletedSession {
		t.Fatalf("expected DELETE /api/v1/mcp session cleanup on EOF")
	}
	if strings.Count(strings.TrimSpace(out.String()), "\n")+1 != 2 {
		t.Fatalf("expected 2 JSON-RPC responses on stdout, got %q", out.String())
	}
}
