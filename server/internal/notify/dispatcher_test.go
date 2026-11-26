package notify

import (
	"bufio"
	"context"
	"net"
	"strings"
	"sync"
	"testing"
)

func TestSMTPDispatchAgainstLocalMockSMTP(t *testing.T) {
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
