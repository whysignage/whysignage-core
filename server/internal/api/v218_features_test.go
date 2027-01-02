package api_test

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/whysignage/whysignage-core/pkg/protocol"
	"github.com/whysignage/whysignage-core/server/internal/api"
)

func TestV218MultiPageProofOfPlayPDF(t *testing.T) {
	records := make([]protocol.ProofOfPlayRecord, 0, 95)
	for i := 1; i <= 95; i++ {
		records = append(records, protocol.ProofOfPlayRecord{
			DeviceID:     fmt.Sprintf("dev-%02d", (i%3)+1),
			ZoneID:       "main",
			MediaID:      fmt.Sprintf("med-%02d", (i%5)+1),
			Filename:     fmt.Sprintf("spot-%03d.mp4", i),
			StartedAtUTC: "2026-11-28T12:00:00Z",
			PlayedMs:     10000,
		})
	}

	pdfBytes := api.RenderProofOfPlayPDF("Acme Retail", records)
	pdfStr := string(pdfBytes)

	if !strings.HasPrefix(pdfStr, "%PDF-1.4") {
		t.Fatalf("expected valid PDF 1.4 header")
	}
	for _, needle := range []string{
		"/Count 3",
		"Total Plays: 95 | Total Duration: 950.0s | Devices: 3 | Media: 5",
		"Page 1 / 3",
		"Page 2 / 3",
		"Page 3 / 3",
		"spot-001.mp4",
		"spot-095.mp4",
	} {
		if !strings.Contains(pdfStr, needle) {
			t.Fatalf("expected multi-page PoP PDF to contain %q", needle)
		}
	}
}

func startLocalMockSMTPServer(t *testing.T) (host string, port string, received <-chan string, cleanup func()) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen mock smtp: %v", err)
	}
	ch := make(chan string, 10)
	var wg sync.WaitGroup
	done := make(chan struct{})

	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			conn, aErr := ln.Accept()
			if aErr != nil {
				select {
				case <-done:
					return
				default:
					return
				}
			}
			go func(c net.Conn) {
				defer c.Close()
				_, _ = c.Write([]byte("220 mock.smtp ESMTP\r\n"))
				r := bufio.NewReader(c)
				inData := false
				var body strings.Builder
				for {
					line, rErr := r.ReadString('\n')
					if rErr != nil {
						return
					}
					if inData {
						if strings.TrimSpace(line) == "." {
							inData = false
							ch <- body.String()
							body.Reset()
							_, _ = c.Write([]byte("250 OK\r\n"))
						} else {
							body.WriteString(line)
						}
						continue
					}
					upper := strings.ToUpper(line)
					switch {
					case strings.HasPrefix(upper, "EHLO"), strings.HasPrefix(upper, "HELO"):
						_, _ = c.Write([]byte("250-mock.smtp\r\n250 OK\r\n"))
					case strings.HasPrefix(upper, "MAIL FROM:"), strings.HasPrefix(upper, "RCPT TO:"):
						_, _ = c.Write([]byte("250 OK\r\n"))
					case strings.HasPrefix(upper, "DATA"):
						inData = true
						_, _ = c.Write([]byte("354 End data with <CR><LF>.<CR><LF>\r\n"))
					case strings.HasPrefix(upper, "QUIT"):
						_, _ = c.Write([]byte("221 Bye\r\n"))
						return
					default:
						_, _ = c.Write([]byte("250 OK\r\n"))
					}
				}
			}(conn)
		}
	}()

	h, p, _ := net.SplitHostPort(ln.Addr().String())
	return h, p, ch, func() {
		close(done)
		_ = ln.Close()
		wg.Wait()
	}
}

func TestV218WorkspaceSMTPAndZeroWebhookDispatch(t *testing.T) {
	t.Setenv("WS_MAIL_STATE", t.TempDir())
	h, _, _ := newTestServer(t)
	adminToken := setupAdminToken(t, h)

	smtpHost, smtpPort, mailCh, stopSMTP := startLocalMockSMTPServer(t)
	defer stopSMTP()

	putRec := doJSON(t, h, http.MethodPut, "/api/v1/notifications/smtp", adminToken, map[string]any{
		"host":      smtpHost,
		"port":      smtpPort,
		"username":  "",
		"password":  "secret-smtp-pass",
		"from_addr": "alerts@whysignage.local",
		"to_addrs":  "ops@whysignage.local",
		"enabled":   true,
	})
	if putRec.Code != http.StatusOK {
		t.Fatalf("PUT smtp config failed: %d %s", putRec.Code, putRec.Body.String())
	}

	getRec := doJSON(t, h, http.MethodGet, "/api/v1/notifications/smtp", adminToken, nil)
	if getRec.Code != http.StatusOK {
		t.Fatalf("GET smtp config failed: %d %s", getRec.Code, getRec.Body.String())
	}
	if strings.Contains(getRec.Body.String(), "secret-smtp-pass") {
		t.Fatalf("GET smtp leaked stored password")
	}
	var cfgResp map[string]any
	_ = json.Unmarshal(getRec.Body.Bytes(), &cfgResp)
	if cfgResp["password_set"] != true || cfgResp["enabled"] != true {
		t.Fatalf("unexpected GET smtp response: %+v", cfgResp)
	}

	// Synchronous test email button
	testRec := doJSON(t, h, http.MethodPost, "/api/v1/notifications/smtp/test", adminToken, map[string]string{})
	if testRec.Code != http.StatusOK {
		t.Fatalf("POST smtp test failed: %d %s", testRec.Code, testRec.Body.String())
	}
	select {
	case mail := <-mailCh:
		if !strings.Contains(mail, "Subject: [WhySignage] Test SMTP Config") {
			t.Fatalf("unexpected test email body: %s", mail)
		}
	case <-time.After(3 * time.Second):
		t.Fatalf("timed out waiting for test SMTP email")
	}

	// Trigger approval notification with ZERO webhooks configured -> SMTP must still fire
	aprRec := doJSON(t, h, http.MethodPost, "/api/v1/approvals", adminToken, map[string]any{
		"resource_type":      "template",
		"resource_id":        "tpl-smtp-1",
		"zone_id":            "main",
		"policy":             "single",
		"required_approvals": 1,
	})
	if aprRec.Code != http.StatusCreated {
		t.Fatalf("create approval failed: %d %s", aprRec.Code, aprRec.Body.String())
	}

	select {
	case mail := <-mailCh:
		if !strings.Contains(mail, "Subject: [WhySignage] approval") || !strings.Contains(mail, "tpl-smtp-1") {
			t.Fatalf("unexpected approval email payload: %s", mail)
		}
	case <-time.After(3 * time.Second):
		t.Fatalf("expected SMTP approval email even with 0 webhooks configured")
	}
}

func TestV218SpatialTouchHeatmapAggregation(t *testing.T) {
	h, _, ws := newTestServer(t)
	adminToken := setupAdminToken(t, h)

	devID, devPriv := pairTestDevice(t, h, adminToken, ws.ServerID, "dev-heat-1")

	x1, y1 := 0.05, 0.05
	x2, y2 := 0.08, 0.08
	x3, y3 := 0.95, 0.92
	payload, _ := json.Marshal([]protocol.TouchInteractionRecord{
		{DeviceID: devID, ZoneID: "z1", EventType: "tap", XNorm: &x1, YNorm: &y1, OccurredAtUTC: "2026-11-28T12:00:00Z"},
		{DeviceID: devID, ZoneID: "z1", EventType: "tap", XNorm: &x2, YNorm: &y2, OccurredAtUTC: "2026-11-28T12:00:01Z"},
		{DeviceID: devID, ZoneID: "z1", EventType: "tap", XNorm: &x3, YNorm: &y3, OccurredAtUTC: "2026-11-28T12:00:02Z"},
	})
	ingRec := doDeviceSigned(t, h, http.MethodPost, "/api/v1/device/interactions", devID, devPriv, payload)
	if ingRec.Code != http.StatusAccepted {
		t.Fatalf("device interactions failed: %d %s", ingRec.Code, ingRec.Body.String())
	}

	anRec := doJSON(t, h, http.MethodGet, "/api/v1/analytics/interactions", adminToken, nil)
	if anRec.Code != http.StatusOK {
		t.Fatalf("analytics interactions failed: %d %s", anRec.Code, anRec.Body.String())
	}
	var an struct {
		TotalEvents int `json:"total_events"`
		HeatmapGrid struct {
			Cols          int     `json:"cols"`
			Rows          int     `json:"rows"`
			Max           int     `json:"max"`
			SpatialPoints int     `json:"spatial_points"`
			Cells         [][]int `json:"cells"`
		} `json:"heatmap_grid"`
	}
	if err := json.Unmarshal(anRec.Body.Bytes(), &an); err != nil {
		t.Fatalf("unmarshal analytics: %v", err)
	}
	if an.HeatmapGrid.Cols != 8 || an.HeatmapGrid.Rows != 6 || an.HeatmapGrid.SpatialPoints != 3 || an.HeatmapGrid.Max != 2 {
		t.Fatalf("unexpected heatmap grid: %+v", an.HeatmapGrid)
	}
	if an.HeatmapGrid.Cells[0][0] != 2 || an.HeatmapGrid.Cells[5][7] != 1 {
		t.Fatalf("unexpected spatial cell buckets: top-left=%d bottom-right=%d", an.HeatmapGrid.Cells[0][0], an.HeatmapGrid.Cells[5][7])
	}
	_ = httptest.NewRecorder()
}
