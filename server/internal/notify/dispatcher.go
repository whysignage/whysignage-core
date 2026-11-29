package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/smtp"
	"net/url"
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

// DetectChannel infers the messaging platform format from a webhook destination URL.
func DetectChannel(rawURL string) string {
	lower := strings.ToLower(strings.TrimSpace(rawURL))
	switch {
	case strings.Contains(lower, "api.telegram.org/bot"):
		return "telegram"
	case strings.Contains(lower, "hooks.slack.com"):
		return "slack"
	case strings.Contains(lower, "webhook.office.com"),
		strings.Contains(lower, "logic.azure.com"),
		strings.Contains(lower, "powerplatform.com"):
		return "teams"
	case strings.Contains(lower, "discord.com/api/webhooks"),
		strings.Contains(lower, "discordapp.com/api/webhooks"):
		return "discord"
	default:
		return "generic"
	}
}

// BuildWebhookPayload formats event/payload JSON for Slack, Teams, Discord, Telegram, or generic webhooks.
func BuildWebhookPayload(target WebhookTarget, event string, payload map[string]any) (postURL string, body []byte, channel string, err error) {
	postURL = strings.TrimSpace(target.URL)
	if postURL == "" {
		return "", nil, "", fmt.Errorf("empty webhook URL")
	}
	summary := formatSummary(event, payload)
	channel = DetectChannel(postURL)

	var bodyObj any
	switch channel {
	case "telegram":
		u, parseErr := url.Parse(postURL)
		if parseErr != nil {
			return "", nil, channel, parseErr
		}
		q := u.Query()
		chatID := strings.TrimSpace(q.Get("chat_id"))
		if chatID == "" {
			chatID = strings.TrimSpace(u.Fragment)
		}
		q.Del("chat_id")
		u.RawQuery = q.Encode()
		u.Fragment = ""
		postURL = u.String()
		bodyObj = map[string]any{
			"chat_id":                  chatID,
			"text":                     summary,
			"disable_web_page_preview": true,
		}
	case "slack":
		blocks := []map[string]any{
			{
				"type": "header",
				"text": map[string]any{"type": "plain_text", "text": "WhySignage · " + event},
			},
			{
				"type": "section",
				"text": map[string]any{"type": "mrkdwn", "text": summary},
			},
		}
		if reviewURL, _ := payload["review_url"].(string); strings.TrimSpace(reviewURL) != "" {
			blocks = append(blocks, map[string]any{
				"type": "section",
				"text": map[string]any{
					"type": "mrkdwn",
					"text": fmt.Sprintf("<%s|Apri anteprima e approva in 1 click>", strings.TrimSpace(reviewURL)),
				},
			})
		}
		bodyObj = map[string]any{
			"text":   summary,
			"blocks": blocks,
		}
	case "teams":
		card := map[string]any{
			"@type":      "MessageCard",
			"@context":   "https://schema.org/extensions",
			"themeColor": "2563EB",
			"summary":    summary,
			"title":      "WhySignage · " + event,
			"text":       summary,
		}
		if reviewURL, _ := payload["review_url"].(string); strings.TrimSpace(reviewURL) != "" {
			card["potentialAction"] = []map[string]any{
				{
					"@type": "OpenUri",
					"name":  "Anteprima e Approva (1-Click)",
					"targets": []map[string]any{
						{"os": "default", "uri": strings.TrimSpace(reviewURL)},
					},
				},
			}
		}
		bodyObj = card
	case "discord":
		bodyObj = map[string]any{
			"content": summary,
		}
	default:
		bodyObj = map[string]any{
			"event":         event,
			"text":          summary,
			"payload":       payload,
			"dispatched_at": time.Now().UTC().Format(time.RFC3339),
		}
	}

	body, err = json.Marshal(bodyObj)
	if err != nil {
		return "", nil, channel, err
	}
	return postURL, body, channel, nil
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

// EnvSMTP returns the environment/default SMTP configuration loaded by this dispatcher.
func (d *Dispatcher) EnvSMTP() SMTPConfig {
	return d.smtp
}

// SendOne delivers a formatted alert payload to a single webhook target.
func (d *Dispatcher) SendOne(ctx context.Context, target WebhookTarget, event string, payload map[string]any) (string, int, error) {
	postURL, body, channel, err := BuildWebhookPayload(target, event, payload)
	if err != nil {
		return channel, 0, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, postURL, bytes.NewReader(body))
	if err != nil {
		return channel, 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := d.client.Do(req)
	if err != nil {
		return channel, 0, err
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	_ = resp.Body.Close()
	if resp.StatusCode >= http.StatusBadRequest {
		return channel, resp.StatusCode, fmt.Errorf("webhook returned HTTP %d", resp.StatusCode)
	}
	return channel, resp.StatusCode, nil
}

// Send dispatches event payload to all webhook targets and optional configured SMTP recipient.
func (d *Dispatcher) Send(ctx context.Context, targets []WebhookTarget, event string, payload map[string]any) {
	d.SendWithSMTP(ctx, targets, nil, event, payload)
}

// SendWithSMTP dispatches event payload using an optional per-workspace SMTP override before falling back to dispatcher SMTP.
func (d *Dispatcher) SendWithSMTP(ctx context.Context, targets []WebhookTarget, smtpOverride *SMTPConfig, event string, payload map[string]any) {
	summary := FormatSummary(event, payload)
	cfg := d.smtp
	if smtpOverride != nil && strings.TrimSpace(smtpOverride.Host) != "" {
		cfg = *smtpOverride
	}
	if strings.TrimSpace(cfg.Host) != "" && strings.TrimSpace(cfg.From) != "" && strings.TrimSpace(cfg.To) != "" {
		if err := SendEmail(ctx, cfg, "[WhySignage] "+event, summary); err != nil {
			d.logger.Warn("smtp email dispatch failed", "event", event, "host", cfg.Host, "err", err)
		}
	}
	for _, t := range targets {
		if _, _, err := d.SendOne(ctx, t, event, payload); err != nil {
			d.logger.Warn("webhook dispatch failed", "webhook", t.Name, "err", err)
		}
	}
}

// FormatSummary serializes a concise readable summary for webhook/email alerts.
func FormatSummary(event string, payload map[string]any) string {
	return formatSummary(event, payload)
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
	out := "[WhySignage] " + event + ": " + string(b)
	if reviewURL, _ := payload["review_url"].(string); strings.TrimSpace(reviewURL) != "" {
		out += "\nReview 1-Click: " + strings.TrimSpace(reviewURL)
	}
	return out
}
