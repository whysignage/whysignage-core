package plugin

import (
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	wscrypto "github.com/whysignage/whysignage-core/pkg/crypto"
)

var (
	pluginIDRe = regexp.MustCompile(`^[a-z0-9]+(\.[a-z0-9-]+)+$`)
	semverRe   = regexp.MustCompile(`^v?(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)`)
)

// FeatureDeclaration describes a plugin feature gate for Central Entitlements.
type FeatureDeclaration struct {
	Key               string `json:"key"`
	DefaultSelfHosted bool   `json:"default_self_hosted"`
	MinCloudTier      string `json:"min_cloud_tier"`
	AddonKey          string `json:"addon_key,omitempty"`
	Description       string `json:"description,omitempty"`
}

// SettingFieldSchema declares an Easy Mode or Pro Mode configuration field for a plugin.
type SettingFieldSchema struct {
	Key        string   `json:"key"`
	Type       string   `json:"type"`
	TierUI     string   `json:"tier_ui"` // "easy" | "pro"
	Label      string   `json:"label,omitempty"`
	Required   bool     `json:"required,omitempty"`
	Default    any      `json:"default,omitempty"`
	Min        *float64 `json:"min,omitempty"`
	Max        *float64 `json:"max,omitempty"`
	Options    []string `json:"options,omitempty"`
	FeatureKey string   `json:"feature_key,omitempty"`
}

// Manifest mirrors whysignage-sdk/schemas/plugin.schema.json.
type Manifest struct {
	ID             string               `json:"id"`
	Name           string               `json:"name"`
	Version        string               `json:"version"`
	Description    string               `json:"description"`
	Author         string               `json:"author"`
	License        string               `json:"license"`
	MinCoreVersion string               `json:"min_core_version"`
	Urgent         bool                 `json:"urgent,omitempty"`
	Changelog      string               `json:"changelog,omitempty"`
	Categories     []string             `json:"categories,omitempty"`
	Permissions    []string             `json:"permissions"`
	Layers         Layers               `json:"layers"`
	Features       []FeatureDeclaration `json:"features,omitempty"`
	SettingsSchema []SettingFieldSchema `json:"settings_schema,omitempty"`
	Signature      *PackageSignature    `json:"signature,omitempty"`
}

// Layers declares the optional backend WASM, dashboard UI, and client HTML5 widget components.
type Layers struct {
	BackendWASM  *BackendWASMLayer  `json:"backend_wasm,omitempty"`
	DashboardUI  *DashboardUILayer  `json:"dashboard_ui,omitempty"`
	ClientWidget *ClientWidgetLayer `json:"client_widget,omitempty"`
}

// BackendWASMLayer configures the Wazero sandboxed server extension.
type BackendWASMLayer struct {
	Entrypoint    string `json:"entrypoint"`
	SHA256        string `json:"sha256"`
	MemoryLimitMB int    `json:"memory_limit_mb"`
}

// DashboardUILayer configures the sandboxed iframe admin settings panel.
type DashboardUILayer struct {
	Entrypoint string `json:"entrypoint"`
	HeightPX   int    `json:"height_px"`
}

// ClientWidgetLayer configures the Store-Safe HTML5/JS/SVG player widget.
type ClientWidgetLayer struct {
	Entrypoint    string `json:"entrypoint"`
	OfflineBundle bool   `json:"offline_bundle"`
	SDKVersion    string `json:"sdk_version"`
}

// PackageSignature carries an optional Ed25519 signature over the canonical plugin payload.
type PackageSignature struct {
	Algorithm    string `json:"algorithm"`
	PublicKeyB64 string `json:"public_key_b64"`
	SignatureB64 string `json:"signature_b64"`
}

// Validate checks mandatory metadata and permission allowlist fields.
func (m Manifest) Validate() error {
	if !pluginIDRe.MatchString(m.ID) {
		return errors.New("invalid plugin id: expected reverse-dns format")
	}
	if m.Name == "" || m.Version == "" {
		return errors.New("plugin name and version are required")
	}
	if m.Layers.BackendWASM == nil && m.Layers.DashboardUI == nil && m.Layers.ClientWidget == nil {
		return errors.New("plugin must declare at least one layer")
	}
	if minV := strings.TrimSpace(m.MinCoreVersion); minV != "" && !semverRe.MatchString(minV) {
		return fmt.Errorf("invalid min_core_version %q: expected semantic version (e.g. 2.52.0)", m.MinCoreVersion)
	}
	return nil
}

// CompareSemver compares two semantic version strings (ignoring optional leading "v" and prerelease suffix).
// Returns -1 if a < b, 0 if a == b, and 1 if a > b.
func CompareSemver(a, b string) int {
	parse := func(raw string) [3]int {
		s := strings.TrimSpace(raw)
		s = strings.TrimPrefix(strings.TrimPrefix(s, "v"), "V")
		if idx := strings.IndexAny(s, "+-"); idx >= 0 {
			s = s[:idx]
		}
		parts := strings.Split(s, ".")
		var out [3]int
		for i := 0; i < 3 && i < len(parts); i++ {
			out[i], _ = strconv.Atoi(strings.TrimSpace(parts[i]))
		}
		return out
	}
	pa, pb := parse(a), parse(b)
	for i := 0; i < 3; i++ {
		if pa[i] < pb[i] {
			return -1
		}
		if pa[i] > pb[i] {
			return 1
		}
	}
	return 0
}

// CheckCoreCompatibility verifies that currentCoreVer satisfies minCoreVer.
func CheckCoreCompatibility(minCoreVer, currentCoreVer string) error {
	req := strings.TrimSpace(minCoreVer)
	if req == "" {
		return nil
	}
	if !semverRe.MatchString(req) {
		return fmt.Errorf("invalid min_core_version %q", minCoreVer)
	}
	cur := strings.TrimSpace(currentCoreVer)
	if cur == "" || CompareSemver(cur, req) < 0 {
		return fmt.Errorf("requires WhySignage Core >= v%s (current: v%s)", strings.TrimPrefix(strings.TrimPrefix(req, "v"), "V"), strings.TrimPrefix(strings.TrimPrefix(cur, "v"), "V"))
	}
	return nil
}

// VerifySignature verifies an optional Ed25519 signature over the manifest without the signature block.
func (m Manifest) VerifySignature(trustedPub ed25519.PublicKey) error {
	if m.Signature == nil {
		return errors.New("plugin manifest is unsigned")
	}
	if m.Signature.Algorithm != "ed25519" {
		return errors.New("unsupported plugin signature algorithm")
	}
	sig, err := wscrypto.DecodeBase64(m.Signature.SignatureB64)
	if err != nil {
		return err
	}
	unsigned := m
	unsigned.Signature = nil
	raw, err := json.Marshal(unsigned)
	if err != nil {
		return err
	}
	if !wscrypto.VerifyEd25519(trustedPub, raw, sig) {
		return errors.New("invalid plugin signature")
	}
	return nil
}
