package notify

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

func TestSMTPDispatchAgainstLocalMockSMTP(t *testing.T) {
	t.Setenv("WS_MAIL_STATE", t.TempDir())
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen mock smtp: %v", err)
	}
	defer ln.Close()

	var mu sync.Mutex
	var captured strings.Builder
	done := make(chan struct{})

	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		_, _ = conn.Write([]byte("220 mock.smtp ESMTP\r\n"))
		r := bufio.NewReader(conn)
		inData := false
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				break
			}
			if inData {
				mu.Lock()
				captured.WriteString(line)
				mu.Unlock()
				if strings.TrimSpace(line) == "." {
					inData = false
					_, _ = conn.Write([]byte("250 OK queued\r\n"))
				}
				continue
			}
			upper := strings.ToUpper(line)
			switch {
			case strings.HasPrefix(upper, "EHLO"), strings.HasPrefix(upper, "HELO"):
				_, _ = conn.Write([]byte("250-mock.smtp\r\n250 OK\r\n"))
			case strings.HasPrefix(upper, "MAIL FROM:"), strings.HasPrefix(upper, "RCPT TO:"):
				_, _ = conn.Write([]byte("250 OK\r\n"))
			case strings.HasPrefix(upper, "DATA"):
				inData = true
				_, _ = conn.Write([]byte("354 End data with <CR><LF>.<CR><LF>\r\n"))
			case strings.HasPrefix(upper, "QUIT"):
				_, _ = conn.Write([]byte("221 Bye\r\n"))
				close(done)
				return
			default:
				_, _ = conn.Write([]byte("250 OK\r\n"))
			}
		}
	}()

	host, port, _ := net.SplitHostPort(ln.Addr().String())
	d := NewDispatcher(nil)
	d.SetSMTP(SMTPConfig{
		Host: host,
		Port: port,
		From: "noreply@whysignage.local",
		To:   "approver@whysignage.local",
	})
	d.Send(context.Background(), nil, "APPROVAL_REQUIRED", map[string]any{"zone_id": "main"})
	<-done

	mu.Lock()
	got := captured.String()
	mu.Unlock()
	if !strings.Contains(got, "Subject: [WhySignage] APPROVAL_REQUIRED") {
		t.Fatalf("expected SMTP subject in email body, got:\n%s", got)
	}
}

func TestMultiChannelDetectAndSendOne(t *testing.T) {
	if ch := DetectChannel("https://hooks.slack.com/services/T0/B0/X"); ch != "slack" {
		t.Fatalf("expected slack, got %s", ch)
	}
	if ch := DetectChannel("https://api.telegram.org/bot123:ABC/sendMessage?chat_id=-10099"); ch != "telegram" {
		t.Fatalf("expected telegram, got %s", ch)
	}
	if ch := DetectChannel("https://outlook.webhook.office.com/webhookb2/abc"); ch != "teams" {
		t.Fatalf("expected teams, got %s", ch)
	}
	if ch := DetectChannel("https://discord.com/api/webhooks/123/xyz"); ch != "discord" {
		t.Fatalf("expected discord, got %s", ch)
	}

	var receivedPath string
	var receivedBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		receivedPath = r.URL.RequestURI()
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &receivedBody)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	// Verify Slack payload builder structure
	_, slackRaw, slackCh, err := BuildWebhookPayload(WebhookTarget{
		Name: "SlackOps",
		URL:  "https://hooks.slack.com/services/T0/B0/X",
	}, "emergency", map[string]any{"headline": "Test Alert"})
	if err != nil || slackCh != "slack" {
		t.Fatalf("expected slack build ok, err=%v ch=%s", err, slackCh)
	}
	var slackObj map[string]any
	_ = json.Unmarshal(slackRaw, &slackObj)
	if _, ok := slackObj["blocks"]; !ok {
		t.Fatalf("expected slack blocks in payload: %s", string(slackRaw))
	}

	// Verify Telegram query chat_id stripping and body injection
	tgPostURL, tgRaw, tgCh, err := BuildWebhookPayload(WebhookTarget{
		Name: "TelegramOps",
		URL:  "https://api.telegram.org/bot999:AAA/sendMessage?chat_id=-100777",
	}, "device_offline", map[string]any{"device_id": "dev-1"})
	if err != nil || tgCh != "telegram" {
		t.Fatalf("expected telegram build ok, err=%v ch=%s", err, tgCh)
	}
	if strings.Contains(tgPostURL, "chat_id") {
		t.Fatalf("expected chat_id stripped from Telegram URL query, got %s", tgPostURL)
	}
	var tgObj map[string]any
	_ = json.Unmarshal(tgRaw, &tgObj)
	if tgObj["chat_id"] != "-100777" {
		t.Fatalf("expected chat_id -100777 in Telegram payload, got %v", tgObj)
	}

	// Verify SendOne live POST for generic webhook
	t.Setenv("WHYSIGNAGE_ALLOW_PRIVATE_URLS", "true")
	d := NewDispatcher(nil)
	ch, code, err := d.SendOne(context.Background(), WebhookTarget{
		Name: "LocalTest",
		URL:  srv.URL + "/hook",
	}, "test", map[string]any{"ok": true})
	if err != nil || ch != "generic" || code != http.StatusOK {
		t.Fatalf("SendOne failed: ch=%s code=%d err=%v", ch, code, err)
	}
	if receivedPath != "/hook" || receivedBody["event"] != "test" {
		t.Fatalf("unexpected received webhook request: path=%s body=%v", receivedPath, receivedBody)
	}
}
