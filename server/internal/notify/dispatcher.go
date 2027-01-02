package notify

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"github.com/whysignage/whysignage-core/internal/mailguard"
	"io"
	"log/slog"
	"mime"
	"net"
	"net/http"
	"net/mail"
	"net/smtp"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/whysignage/whysignage-core/pkg/netguard"
)

// WebhookTarget represents an enabled notification webhook destination.
type WebhookTarget struct {
	Name   string
	URL    string
	Secret string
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
		client: netguard.NewHTTPClient(5*time.Second, netguard.AllowPrivateURLs()),
		smtp:   LoadSMTPFromEnv(),
		logger: logger,
	}
}

// SetSMTP overrides runtime SMTP config (useful for testing).
func (d *Dispatcher) SetSMTP(cfg SMTPConfig) {
	d.smtp = cfg
}

// SetHTTPClient overrides the HTTP client used for webhook delivery (useful for in-memory tests).
func (d *Dispatcher) SetHTTPClient(c *http.Client) {
	if c != nil {
		d.client = c
	}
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
	if err := netguard.ValidateURL(postURL, netguard.AllowPrivateURLs()); err != nil {
		return channel, 0, fmt.Errorf("blocked webhook url: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, postURL, bytes.NewReader(body))
	if err != nil {
		return channel, 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	ts := strconv.FormatInt(time.Now().UTC().Unix(), 10)
	req.Header.Set("X-WhySignage-Event", event)
	req.Header.Set("X-WhySignage-Timestamp", ts)
	req.Header.Set("X-WhySignage-Delivery", "whd-"+uuid.NewString()[:8])
	if sec := strings.TrimSpace(target.Secret); sec != "" {
		mac := hmac.New(sha256.New, []byte(sec))
		_, _ = mac.Write([]byte(ts + "." + string(body)))
		req.Header.Set("X-WhySignage-Signature", "sha256="+hex.EncodeToString(mac.Sum(nil)))
	}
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

func stripHeaderCRLF(v string) string {
	v = strings.ReplaceAll(v, "\r", " ")
	v = strings.ReplaceAll(v, "\n", " ")
	return strings.TrimSpace(v)
}

func extractEnvelopeAddress(raw string) string {
	clean := stripHeaderCRLF(raw)
	if clean == "" {
		return ""
	}
	if addr, err := mail.ParseAddress(clean); err == nil && strings.TrimSpace(addr.Address) != "" {
		return strings.TrimSpace(addr.Address)
	}
	return clean
}

func encodeHeaderSubject(subj string) string {
	clean := stripHeaderCRLF(subj)
	for i := 0; i < len(clean); i++ {
		if clean[i] > 0x7e {
			return mime.QEncoding.Encode("utf-8", clean)
		}
	}
	return clean
}

// SendEmail delivers a plain-text email via stdlib net/smtp honoring ctx timeout, RFC 5322 headers, and CRLF sanitization.
func SendEmail(ctx context.Context, cfg SMTPConfig, subject, body string) error {
	return SendChannel(ctx, cfg, subject, body, "notify")
}
func SendChannel(ctx context.Context, cfg SMTPConfig, subject, body, channel string) error {
	addr := cfg.Host + ":" + cfg.Port
	var auth smtp.Auth
	if cfg.User != "" {
		auth = smtp.PlainAuth("", cfg.User, cfg.Pass, cfg.Host)
	}
	rawRecipients := strings.Split(cfg.To, ",")
	recipients := make([]string, 0, len(rawRecipients))
	envelopeRecipients := make([]string, 0, len(rawRecipients))
	for _, r := range rawRecipients {
		clean := stripHeaderCRLF(r)
		if clean != "" {
			recipients = append(recipients, clean)
			if envAddr := extractEnvelopeAddress(clean); envAddr != "" {
				envelopeRecipients = append(envelopeRecipients, envAddr)
			}
		}
	}
	if len(recipients) == 0 || len(envelopeRecipients) == 0 {
		return fmt.Errorf("smtp recipients required")
	}
	from := stripHeaderCRLF(cfg.From)
	envelopeFrom := extractEnvelopeAddress(from)
	if envelopeFrom == "" {
		return fmt.Errorf("smtp sender required")
	}
	if err := mailguard.Delivery(channel, envelopeRecipients, subject, body); err != nil {
		return err
	}
	subj := encodeHeaderSubject(subject)
	dateHeader := time.Now().UTC().Format(time.RFC1123Z)
	msg := fmt.Sprintf("From: %s\r\nTo: %s\r\nDate: %s\r\nSubject: %s\r\nAuto-Submitted: auto-generated\r\nX-Auto-Response-Suppress: All\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=UTF-8\r\n\r\n%s\r\n",
		from, strings.Join(recipients, ", "), dateHeader, subj, body)

	dialer := &net.Dialer{Timeout: 8 * time.Second}
	tlsCfg := &tls.Config{
		ServerName:         cfg.Host,
		MinVersion:         tls.VersionTLS12,
		InsecureSkipVerify: strings.EqualFold(strings.TrimSpace(os.Getenv("SMTP_INSECURE_SKIP_VERIFY")), "true"), // #nosec G402 -- explicit opt-in only
	}
	smtpTLSEnv := strings.ToLower(strings.TrimSpace(os.Getenv("SMTP_TLS")))
	useImplicitTLS := strings.TrimSpace(cfg.Port) == "465" || smtpTLSEnv == "true" || smtpTLSEnv == "implicit"

	var conn net.Conn
	var err error
	if useImplicitTLS {
		td := tls.Dialer{NetDialer: dialer, Config: tlsCfg}
		conn, err = td.DialContext(ctx, "tcp", addr)
	} else {
		conn, err = dialer.DialContext(ctx, "tcp", addr)
	}
	if err != nil {
		return err
	}
	client, err := smtp.NewClient(conn, cfg.Host)
	if err != nil {
		_ = conn.Close()
		return err
	}
	defer client.Close()
	if !useImplicitTLS {
		disableTLS := smtpTLSEnv == "none" || smtpTLSEnv == "false" || smtpTLSEnv == "off" || smtpTLSEnv == "insecure"
		if ok, _ := client.Extension("STARTTLS"); ok {
			if !disableTLS {
				if err := client.StartTLS(tlsCfg); err != nil {
					return err
				}
			}
		} else if requiresMandatorySTARTTLS(cfg.Host, smtpTLSEnv) {
			return fmt.Errorf("smtp server %s does not advertise STARTTLS (refusing cleartext downgrade)", cfg.Host)
		}
	}
	if auth != nil {
		if ok, _ := client.Extension("AUTH"); ok {
			if err := client.Auth(auth); err != nil {
				return err
			}
		}
	}
	if err := client.Mail(envelopeFrom); err != nil {
		return err
	}
	for _, rcpt := range envelopeRecipients {
		if err := client.Rcpt(rcpt); err != nil {
			return err
		}
	}
	wc, err := client.Data()
	if err != nil {
		return err
	}
	if _, err := wc.Write([]byte(msg)); err != nil {
		_ = wc.Close()
		return err
	}
	if err := wc.Close(); err != nil {
		return err
	}
	return client.Quit()
}

func isLoopbackSMTPHost(rawHost string) bool {
	h := strings.TrimSpace(rawHost)
	if h == "" {
		return false
	}
	if splitH, _, err := net.SplitHostPort(h); err == nil {
		h = splitH
	}
	h = strings.ToLower(strings.Trim(h, "[]"))
	return h == "localhost" || h == "127.0.0.1" || h == "::1"
}

func requiresMandatorySTARTTLS(host, smtpTLSEnv string) bool {
	mode := strings.ToLower(strings.TrimSpace(smtpTLSEnv))
	switch mode {
	case "none", "false", "off", "insecure":
		return false
	case "starttls", "required":
		return true
	default:
		// Refuse opportunistic cleartext downgrade on every non-loopback SMTP relay by default.
		return !isLoopbackSMTPHost(host)
	}
}

func formatSummary(event string, payload map[string]any) string {
	b, _ := json.Marshal(payload)
	out := "[WhySignage] " + event + ": " + string(b)
	if reviewURL, _ := payload["review_url"].(string); strings.TrimSpace(reviewURL) != "" {
		out += "\nReview 1-Click: " + strings.TrimSpace(reviewURL)
	}
	return out
}
