package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"time"
)

// WebhookTarget represents an enabled notification webhook destination.
type WebhookTarget struct {
	Name string
	URL  string
}

// Dispatcher sends structured JSON webhook alerts (Slack/Teams/Telegram/Generic compatible).
type Dispatcher struct {
	client *http.Client
	logger *slog.Logger
}

// NewDispatcher initializes a webhook notification dispatcher.
func NewDispatcher(logger *slog.Logger) *Dispatcher {
	if logger == nil {
		logger = slog.Default()
	}
	return &Dispatcher{
		client: &http.Client{Timeout: 5 * time.Second},
		logger: logger,
	}
}

// Send dispatches event payload to all targets without blocking the caller when run in a goroutine.
func (d *Dispatcher) Send(ctx context.Context, targets []WebhookTarget, event string, payload map[string]any) {
	if len(targets) == 0 {
		return
	}
	body, err := json.Marshal(map[string]any{
		"event":        event,
		"text":         formatSummary(event, payload),
		"payload":      payload,
		"dispatched_at": time.Now().UTC().Format(time.RFC3339),
	})
	if err != nil {
		return
	}
	for _, t := range targets {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, t.URL, bytes.NewReader(body))
		if err != nil {
			continue
		}
		req.Header.Set("Content-Type", "application/json")
		resp, err := d.client.Do(req)
		if err != nil {
			d.logger.Warn("webhook dispatch failed", "webhook", t.Name, "err", err)
			continue
		}
		_ = resp.Body.Close()
	}
}

func formatSummary(event string, payload map[string]any) string {
	b, _ := json.Marshal(payload)
	return "[WhySignage] " + event + ": " + string(b)
}
