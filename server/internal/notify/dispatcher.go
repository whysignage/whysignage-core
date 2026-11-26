package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/smtp"
	"os"
	"strings"
	"time"
)

// WebhookTarget represents an enabled notification webhook destination.
type WebhookTarget struct {
	Name string
	URL  string
}

// SMTPConfig holds optional SMTP email relay settings for critical/approval alerts.
type SMTPConfig struct {
	Host string
	Port string
	User string
	Pass string
	From string
	To   string
}

// LoadSMTPFromEnv reads optional SMTP_HOST/PORT/USER/PASS/FROM/TO environment variables.
func LoadSMTPFromEnv() SMTPConfig {
	port := os.Getenv("SMTP_PORT")
	if port == "" {
		port = "587"
	}
	return SMTPConfig{
		Host: strings.TrimSpace(os.Getenv("SMTP_HOST")),
		Port: strings.TrimSpace(port),
		User: strings.TrimSpace(os.Getenv("SMTP_USER")),
		Pass: os.Getenv("SMTP_PASS"),
		From: strings.TrimSpace(os.Getenv("SMTP_FROM")),
		To:   strings.TrimSpace(os.Getenv("SMTP_TO")),
	}
}

// Dispatcher sends structured JSON webhook alerts and optional SMTP email notifications.
type Dispatcher struct {
	client *http.Client
	smtp   SMTPConfig
	logger *slog.Logger
}

// NewDispatcher initializes a webhook + optional SMTP notification dispatcher.
func NewDispatcher(logger *slog.Logger) *Dispatcher {
	if logger == nil {
		logger = slog.Default()
	}
	return &Dispatcher{
		client: &http.Client{Timeout: 5 * time.Second},
		smtp:   LoadSMTPFromEnv(),
		logger: logger,
	}
}

// SetSMTP overrides runtime SMTP config (useful for testing).
func (d *Dispatcher) SetSMTP(cfg SMTPConfig) {
	d.smtp = cfg
}

// Send dispatches event payload to all webhook targets and optional configured SMTP recipient.
func (d *Dispatcher) Send(ctx context.Context, targets []WebhookTarget, event string, payload map[string]any) {
	summary := formatSummary(event, payload)
	if d.smtp.Host != "" && d.smtp.From != "" && d.smtp.To != "" {
		_ = SendEmail(ctx, d.smtp, "[WhySignage] "+event, summary)
	}
	if len(targets) == 0 {
		return
	}
	body, err := json.Marshal(map[string]any{
		"event":         event,
		"text":          summary,
		"payload":       payload,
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

// SendEmail delivers a plain-text alert email via stdlib net/smtp.
func SendEmail(_ context.Context, cfg SMTPConfig, subject, body string) error {
	addr := cfg.Host + ":" + cfg.Port
	var auth smtp.Auth
	if cfg.User != "" {
		auth = smtp.PlainAuth("", cfg.User, cfg.Pass, cfg.Host)
	}
	recipients := strings.Split(cfg.To, ",")
	for i := range recipients {
		recipients[i] = strings.TrimSpace(recipients[i])
	}
	msg := fmt.Sprintf("From: %s\r\nTo: %s\r\nSubject: %s\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=UTF-8\r\n\r\n%s\r\n",
		cfg.From, strings.Join(recipients, ", "), subject, body)
	return smtp.SendMail(addr, auth, cfg.From, recipients, []byte(msg))
}

func formatSummary(event string, payload map[string]any) string {
	b, _ := json.Marshal(payload)
	return "[WhySignage] " + event + ": " + string(b)
}
