// SPDX-License-Identifier: AGPL-3.0-or-later

package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

const mcpVersionHeader = "2025-03-26"

// Bridge relays newline-delimited JSON-RPC frames on stdio to WhySignage's Streamable HTTP MCP endpoint.
type Bridge struct {
	ServerURL     string
	Token         string
	SigningSecret string
	Client        *http.Client

	mu        sync.Mutex
	sessionID string
	mcpPath   string
}

func NewBridge(serverURL, token, signingSecret string) (*Bridge, error) {
	base := strings.TrimRight(strings.TrimSpace(serverURL), "/")
	if base == "" {
		base = "http://127.0.0.1:8080"
	}
	u, err := url.Parse(base)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return nil, fmt.Errorf("invalid server URL %q", serverURL)
	}
	mcpPath := strings.TrimRight(u.Path, "/") + "/api/v1/mcp"
	return &Bridge{
		ServerURL:     base,
		Token:         strings.TrimSpace(token),
		SigningSecret: strings.TrimSpace(signingSecret),
		Client:        &http.Client{Timeout: 30 * time.Second},
		mcpPath:       mcpPath,
	}, nil
}

func (b *Bridge) endpointURL() string {
	return b.ServerURL + "/api/v1/mcp"
}

func (b *Bridge) SessionID() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.sessionID
}

func (b *Bridge) attachAuthHeaders(req *http.Request, body []byte) error {
	if b.Token != "" {
		req.Header.Set("Authorization", "Bearer "+b.Token)
	}
	req.Header.Set("MCP-Protocol-Version", mcpVersionHeader)
	b.mu.Lock()
	sid := b.sessionID
	b.mu.Unlock()
	if sid != "" {
		req.Header.Set("Mcp-Session-Id", sid)
	}
	if b.SigningSecret != "" {
		ts := strconv.FormatInt(time.Now().UTC().Unix(), 10)
		nonceBytes := make([]byte, 12)
		if _, err := rand.Read(nonceBytes); err != nil {
			return err
		}
		nonce := hex.EncodeToString(nonceBytes)
		sum := sha256.Sum256(body)
		canonical := strings.Join([]string{
			strings.ToUpper(req.Method),
			b.mcpPath,
			ts,
			nonce,
			hex.EncodeToString(sum[:]),
		}, "\n")
		mac := hmac.New(sha256.New, []byte(b.SigningSecret))
		mac.Write([]byte(canonical))
		req.Header.Set("X-Agent-Timestamp", ts)
		req.Header.Set("X-Agent-Nonce", nonce)
		req.Header.Set("X-Agent-Signature", hex.EncodeToString(mac.Sum(nil)))
	}
	return nil
}

// Forward dispatches a single JSON-RPC line via HTTP POST and returns the JSON-RPC response body (empty on HTTP 202/204).
func (b *Bridge) Forward(ctx context.Context, line []byte) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, b.endpointURL(), bytes.NewReader(line))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	if err := b.attachAuthHeaders(req, line); err != nil {
		return nil, err
	}
	resp, err := b.Client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if sid := strings.TrimSpace(resp.Header.Get("Mcp-Session-Id")); sid != "" {
		b.mu.Lock()
		b.sessionID = sid
		b.mu.Unlock()
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode == http.StatusAccepted || resp.StatusCode == http.StatusNoContent {
		return nil, nil
	}
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("mcp upstream HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	return bytes.TrimSpace(raw), nil
}

// Close terminates the active MCP session on the server if one was established.
func (b *Bridge) Close(ctx context.Context) error {
	b.mu.Lock()
	sid := b.sessionID
	b.sessionID = ""
	b.mu.Unlock()
	if sid == "" {
		return nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, b.endpointURL(), nil)
	if err != nil {
		return err
	}
	req.Header.Set("Mcp-Session-Id", sid)
	b.mu.Lock()
	b.sessionID = sid
	b.mu.Unlock()
	if err := b.attachAuthHeaders(req, nil); err != nil {
		return err
	}
	b.mu.Lock()
	b.sessionID = ""
	b.mu.Unlock()
	resp, err := b.Client.Do(req)
	if err != nil {
		return err
	}
	_ = resp.Body.Close()
	return nil
}

// Run reads line-delimited JSON-RPC requests from r, forwards them to WhySignage MCP, and writes responses to w.
func (b *Bridge) Run(ctx context.Context, r io.Reader, w io.Writer) error {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for scanner.Scan() {
		if ctx.Err() != nil {
			break
		}
		line := bytes.TrimSpace(scanner.Bytes())
		if len(line) == 0 {
			continue
		}
		out, err := b.Forward(ctx, line)
		if err != nil {
			errFrame := fmt.Sprintf(`{"jsonrpc":"2.0","id":null,"error":{"code":-32000,"message":%q}}`, err.Error())
			_, _ = fmt.Fprintln(w, errFrame)
			continue
		}
		if len(out) > 0 {
			_, _ = fmt.Fprintf(w, "%s\n", out)
		}
	}
	closeCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_ = b.Close(closeCtx)
	return scanner.Err()
}

func main() {
	serverFlag := flag.String("server", os.Getenv("WHYSIGNAGE_URL"), "WhySignage server base URL (or WHYSIGNAGE_URL)")
	tokenFlag := flag.String("token", os.Getenv("WHYSIGNAGE_AGENT_TOKEN"), "Agent bearer token wsag_... (or WHYSIGNAGE_AGENT_TOKEN)")
	secretFlag := flag.String("signing-secret", os.Getenv("WHYSIGNAGE_AGENT_SIGNING_SECRET"), "Optional HMAC-SHA256 signing secret (or WHYSIGNAGE_AGENT_SIGNING_SECRET)")
	flag.Parse()

	if strings.TrimSpace(*tokenFlag) == "" {
		fmt.Fprintln(os.Stderr, "whysignage-mcp: --token or WHYSIGNAGE_AGENT_TOKEN is required")
		os.Exit(2)
	}
	bridge, err := NewBridge(*serverFlag, *tokenFlag, *secretFlag)
	if err != nil {
		fmt.Fprintf(os.Stderr, "whysignage-mcp: %v\n", err)
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := bridge.Run(ctx, os.Stdin, os.Stdout); err != nil {
		fmt.Fprintf(os.Stderr, "whysignage-mcp: %v\n", err)
		os.Exit(1)
	}
}
