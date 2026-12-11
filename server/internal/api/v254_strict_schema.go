package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/whysignage/whysignage-core/pkg/netguard"
	"github.com/whysignage/whysignage-core/pkg/protocol"
	"github.com/whysignage/whysignage-core/server/internal/pluginstore"
)

const minAgentIntentReasonRunes = 10

var (
	htmlTagRe       = regexp.MustCompile(`(?i)<\s*/?\s*[a-z!][a-z0-9:_-]*(\s[^>]*)?>`)
	jsEventAttrRe   = regexp.MustCompile(`(?i)\bon[a-z]{2,20}\s*=`)
	cssRuleBlockRe  = regexp.MustCompile(`(?i)[a-z0-9_.#*\[\]\s>-]+\{[^}]*:[^}]*\}`)
	hexColorRe      = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)
	validSlideTypes = map[string]struct{}{
		"promo_card":   {},
		"price_board":  {},
		"announcement": {},
		"event_poster": {},
		"kpi_metric":   {},
		"qr_cta":       {},
	}
)

// AgentContentModerator is an optional server-side hook invoked before any agent text enters a draft or playlist.
type AgentContentModerator interface {
	Moderate(ctx context.Context, workspaceID, agentID string, texts []string) (allowed bool, reason string, err error)
}

// SetAgentContentModerator registers an optional content moderation hook for AI agent payloads.
func (s *Server) SetAgentContentModerator(m AgentContentModerator) {
	s.hooksMu.Lock()
	s.agentModerator = m
	s.hooksMu.Unlock()
}

func (s *Server) moderateAgentTexts(ctx context.Context, workspaceID, agentID string, texts []string) error {
	s.hooksMu.RLock()
	mod := s.agentModerator
	s.hooksMu.RUnlock()
	if mod == nil || len(texts) == 0 {
		return nil
	}
	ok, reason, err := mod.Moderate(ctx, workspaceID, agentID, texts)
	if err != nil {
		return fmt.Errorf("content moderation check failed: %w", err)
	}
	if !ok {
		if strings.TrimSpace(reason) == "" {
			reason = "content rejected by moderation policy"
		}
		return fmt.Errorf("content_moderation_rejected: %s", reason)
	}
	return nil
}

// decodeStrictJSON decodes a single JSON object rejecting unknown fields and trailing data.
func decodeStrictJSON(raw []byte, dst any) error {
	if len(bytes.TrimSpace(raw)) == 0 {
		return errors.New("empty json payload")
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return fmt.Errorf("strict schema validation failed: %w", err)
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		return errors.New("strict schema validation failed: trailing tokens not allowed")
	}
	return nil
}

// validateDeclarativeString strictly rejects HTML, raw CSS, JavaScript URIs/event handlers, and invalid UTF-8/control bytes.
func validateDeclarativeString(field, val string) error {
	if val == "" {
		return nil
	}
	if !utf8.ValidString(val) {
		return fmt.Errorf("%s contains invalid UTF-8", field)
	}
	for _, r := range val {
		if r == 0 || (r < 0x20 && r != '\n' && r != '\t' && r != '\r') || r == 0x7f {
			return fmt.Errorf("%s contains disallowed control characters", field)
		}
		// Reject Unicode bidirectional override spoofing runes.
		if (r >= 0x202A && r <= 0x202E) || (r >= 0x2066 && r <= 0x2069) {
			return fmt.Errorf("%s contains disallowed bidi override characters", field)
		}
	}
	lower := strings.ToLower(val)
	forbiddenSubstrings := []string{
		"<script", "</script", "<iframe", "<object", "<embed", "<style", "</style",
		"<svg", "<img", "<link", "<meta", "<form", "<input", "<body", "<html",
		"javascript:", "vbscript:", "data:text/html", "expression(", "@import", "-moz-binding", "url(javascript:",
	}
	for _, bad := range forbiddenSubstrings {
		if strings.Contains(lower, bad) {
			return fmt.Errorf("%s rejected by anti-injection policy (forbidden pattern %q)", field, bad)
		}
	}
	if htmlTagRe.MatchString(val) {
		return fmt.Errorf("%s rejected by anti-injection policy: arbitrary HTML tags are forbidden", field)
	}
	if jsEventAttrRe.MatchString(val) {
		return fmt.Errorf("%s rejected by anti-injection policy: inline script event handlers are forbidden", field)
	}
	if cssRuleBlockRe.MatchString(val) {
		return fmt.Errorf("%s rejected by anti-injection policy: arbitrary CSS blocks are forbidden", field)
	}
	return nil
}

// validateAgentDeclarativePayload recursively checks all string fields of a decoded JSON value.
func validateAgentDeclarativePayload(field string, v any, collected *[]string) error {
	switch tv := v.(type) {
	case string:
		if err := validateDeclarativeString(field, tv); err != nil {
			return err
		}
		if collected != nil && strings.TrimSpace(tv) != "" {
			*collected = append(*collected, tv)
		}
	case []any:
		for i, item := range tv {
			if err := validateAgentDeclarativePayload(fmt.Sprintf("%s[%d]", field, i), item, collected); err != nil {
				return err
			}
		}
	case map[string]any:
		for k, item := range tv {
			if err := validateDeclarativeString(field+"."+k, k); err != nil {
				return err
			}
			if err := validateAgentDeclarativePayload(field+"."+k, item, collected); err != nil {
				return err
			}
		}
	}
	return nil
}

func validateAgentRawJSONSafety(raw []byte) ([]string, error) {
	var parsed any
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, fmt.Errorf("invalid json: %w", err)
	}
	var texts []string
	if err := validateAgentDeclarativePayload("payload", parsed, &texts); err != nil {
		return nil, err
	}
	return texts, nil
}

func validateIntentReason(reason string) (string, error) {
	trimmed := strings.TrimSpace(reason)
	if utf8.RuneCountInString(trimmed) < minAgentIntentReasonRunes {
		return "", fmt.Errorf("intent_reason is required and must be at least %d characters", minAgentIntentReasonRunes)
	}
	if err := validateDeclarativeString("intent_reason", trimmed); err != nil {
		return "", err
	}
	return sanitizeUntrustedText(trimmed), nil
}

func validateSafeWebURL(field, raw string) error {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	if err := validateDeclarativeString(field, raw); err != nil {
		return err
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return fmt.Errorf("%s must be a valid http(s) URL", field)
	}
	if err := netguard.ValidateURL(raw, netguard.AllowPrivateURLs()); err != nil {
		return fmt.Errorf("%s blocked by URL safety policy: %w", field, err)
	}
	return nil
}

// Declarative strict input types for MCP tools, A2A tasks, and CLI Agent REST API.

type declarativeSlideInput struct {
	IntentReason     string   `json:"intent_reason"`
	Title            string   `json:"title"`
	TemplatePreset   string   `json:"template_preset"`
	Headline         string   `json:"headline"`
	Subheadline      string   `json:"subheadline,omitempty"`
	Body             string   `json:"body,omitempty"`
	PriceBadge       string   `json:"price_badge,omitempty"`
	CTALabel         string   `json:"cta_label,omitempty"`
	QRURL            string   `json:"qr_url,omitempty"`
	AccentColor      string   `json:"accent_color,omitempty"`
	DurationMs       int      `json:"duration_ms,omitempty"`
	TargetPlaylistID string   `json:"target_playlist_id,omitempty"`
	TargetTemplateID string   `json:"target_template_id,omitempty"`
	TargetZoneID     string   `json:"target_zone_id,omitempty"`
	TargetDeviceIDs  []string `json:"target_device_ids,omitempty"`
	TargetTags       []string `json:"target_tags,omitempty"`
	DryRun           bool     `json:"dry_run,omitempty"`
}

func (in *declarativeSlideInput) Validate() error {
	var err error
	if in.IntentReason, err = validateIntentReason(in.IntentReason); err != nil {
		return err
	}
	in.Title = strings.TrimSpace(in.Title)
	in.Headline = strings.TrimSpace(in.Headline)
	in.TemplatePreset = strings.TrimSpace(in.TemplatePreset)
	if in.TemplatePreset == "" {
		in.TemplatePreset = "promo_card"
	}
	if _, ok := validSlideTypes[in.TemplatePreset]; !ok {
		return fmt.Errorf("unsupported template_preset %q (allowed: promo_card, price_board, announcement, event_poster, kpi_metric, qr_cta)", in.TemplatePreset)
	}
	if in.Title == "" {
		in.Title = in.Headline
	}
	if in.Headline == "" || utf8.RuneCountInString(in.Headline) > 120 {
		return errors.New("headline is required and must be <= 120 characters")
	}
	if utf8.RuneCountInString(in.Subheadline) > 180 {
		return errors.New("subheadline must be <= 180 characters")
	}
	if utf8.RuneCountInString(in.Body) > 400 {
		return errors.New("body must be <= 400 characters")
	}
	if utf8.RuneCountInString(in.PriceBadge) > 32 {
		return errors.New("price_badge must be <= 32 characters")
	}
	if in.AccentColor == "" {
		in.AccentColor = "#2563EB"
	}
	if !hexColorRe.MatchString(in.AccentColor) {
		return errors.New("accent_color must be a 6-digit hex color like #2563EB")
	}
	if in.DurationMs == 0 {
		in.DurationMs = 10000
	}
	if in.DurationMs < 1000 || in.DurationMs > 300000 {
		return errors.New("duration_ms must be between 1000 and 300000")
	}
	for k, v := range map[string]string{
		"title": in.Title, "headline": in.Headline, "subheadline": in.Subheadline,
		"body": in.Body, "price_badge": in.PriceBadge, "cta_label": in.CTALabel,
	} {
		if err := validateDeclarativeString(k, v); err != nil {
			return err
		}
	}
	if err := validateSafeWebURL("qr_url", in.QRURL); err != nil {
		return err
	}
	return nil
}

type declarativeUpdatePlaylistInput struct {
	IntentReason string                      `json:"intent_reason"`
	PlaylistID   string                      `json:"playlist_id"`
	Name         *string                     `json:"name,omitempty"`
	Items        []protocol.PlaylistItemSpec `json:"items"`
	TargetTags   []string                    `json:"target_tags,omitempty"`
	DryRun       bool                        `json:"dry_run,omitempty"`
}

func (in *declarativeUpdatePlaylistInput) Validate() error {
	var err error
	if in.IntentReason, err = validateIntentReason(in.IntentReason); err != nil {
		return err
	}
	in.PlaylistID = strings.TrimSpace(in.PlaylistID)
	if in.PlaylistID == "" {
		return errors.New("playlist_id is required")
	}
	if in.Name != nil {
		if err := validateDeclarativeString("name", *in.Name); err != nil {
			return err
		}
	}
	for idx, it := range in.Items {
		if it.DurationMs < 0 || it.DurationMs > 3600000 {
			return fmt.Errorf("items[%d].duration_ms out of allowed range", idx)
		}
		if err := validateDeclarativeString(fmt.Sprintf("items[%d].type", idx), it.Type); err != nil {
			return err
		}
		itemTypeLow := strings.ToLower(strings.TrimSpace(it.Type))
		if itemTypeLow == "html" || itemTypeLow == "script" || itemTypeLow == "web" || itemTypeLow == "iframe" {
			return fmt.Errorf("items[%d].type %q is forbidden for AI agents (declarative templates and approved media only)", idx, it.Type)
		}
		if err := validateDeclarativeString(fmt.Sprintf("items[%d].url", idx), it.URL); err != nil {
			return err
		}
		if strings.TrimSpace(it.URL) != "" {
			lower := strings.ToLower(strings.TrimSpace(it.URL))
			if !strings.HasPrefix(lower, "rtsp://") {
				return fmt.Errorf("items[%d].url arbitrary http(s) web URLs are forbidden for AI agents; use an approved workspace media_id or capability-checked rtsp:// stream", idx)
			}
		}
	}
	return nil
}

type declarativeAssignPluginInput struct {
	IntentReason    string         `json:"intent_reason"`
	PluginID        string         `json:"plugin_id"`
	TemplateID      string         `json:"template_id"`
	ZoneID          string         `json:"zone_id"`
	Mode            string         `json:"mode,omitempty"` // easy | pro
	Config          map[string]any `json:"config"`
	TargetDeviceIDs []string       `json:"target_device_ids,omitempty"`
	TargetTags      []string       `json:"target_tags,omitempty"`
	DryRun          bool           `json:"dry_run,omitempty"`
}

func (in *declarativeAssignPluginInput) Validate() error {
	var err error
	if in.IntentReason, err = validateIntentReason(in.IntentReason); err != nil {
		return err
	}
	in.PluginID = strings.TrimSpace(in.PluginID)
	in.TemplateID = strings.TrimSpace(in.TemplateID)
	in.ZoneID = strings.TrimSpace(in.ZoneID)
	if in.PluginID == "" || in.TemplateID == "" || in.ZoneID == "" {
		return errors.New("plugin_id, template_id, and zone_id are required")
	}
	if in.Mode == "" {
		in.Mode = "easy"
	}
	if in.Mode != "easy" && in.Mode != "pro" {
		return errors.New("mode must be 'easy' or 'pro'")
	}
	if in.Config == nil {
		in.Config = map[string]any{}
	}
	if err := validateAgentDeclarativePayload("config", in.Config, nil); err != nil {
		return err
	}
	return nil
}

// validateAgentPluginConfig validates declarative plugin settings strictly against the plugin's declared SettingFieldSchema.
// Custom CSS (code_css) and undeclared keys are permanently rejected for AI agents.
func validateAgentPluginConfig(entry pluginstore.CatalogEntry, mode string, cfg map[string]any, checkFeature func(string) bool) error {
	if len(entry.Manifest.SettingsSchema) == 0 {
		return validateAgentDeclarativePayload("config", cfg, nil)
	}
	schemaByKey := make(map[string]int, len(entry.Manifest.SettingsSchema))
	for i, f := range entry.Manifest.SettingsSchema {
		schemaByKey[f.Key] = i
	}
	for k, v := range cfg {
		idx, ok := schemaByKey[k]
		if !ok {
			return fmt.Errorf("strict schema validation failed: unknown plugin config key %q for %s", k, entry.ID)
		}
		field := entry.Manifest.SettingsSchema[idx]
		if field.Type == "code_css" {
			return fmt.Errorf("plugin config key %q (code_css) is forbidden for AI agents", k)
		}
		if mode == "easy" && field.TierUI == "pro" {
			return fmt.Errorf("plugin config key %q requires pro mode", k)
		}
		if field.FeatureKey != "" && checkFeature != nil && !checkFeature(field.FeatureKey) {
			return fmt.Errorf("plugin config key %q requires entitlement %s", k, field.FeatureKey)
		}
		switch field.Type {
		case "boolean":
			if _, ok := v.(bool); !ok {
				return fmt.Errorf("config.%s must be boolean", k)
			}
		case "number":
			num, ok := v.(float64)
			if !ok {
				return fmt.Errorf("config.%s must be number", k)
			}
			if field.Min != nil && num < *field.Min {
				return fmt.Errorf("config.%s must be >= %v", k, *field.Min)
			}
			if field.Max != nil && num > *field.Max {
				return fmt.Errorf("config.%s must be <= %v", k, *field.Max)
			}
		case "select":
			sv, ok := v.(string)
			if !ok || (len(field.Options) > 0 && !slices.Contains(field.Options, sv)) {
				return fmt.Errorf("config.%s has invalid option %v", k, v)
			}
		case "url":
			sv, ok := v.(string)
			if !ok {
				return fmt.Errorf("config.%s must be string URL", k)
			}
			if err := validateSafeWebURL("config."+k, sv); err != nil {
				return err
			}
		case "text", "password":
			sv, ok := v.(string)
			if !ok {
				return fmt.Errorf("config.%s must be string", k)
			}
			if err := validateDeclarativeString("config."+k, sv); err != nil {
				return err
			}
		}
	}
	return nil
}
