package entitlements

import (
	"os"
	"slices"
	"sort"
	"strings"

	"github.com/whysignage/whysignage-core/config"
)

const (
	DeploymentSelfHosted        = "self_hosted"
	DeploymentCloud             = "cloud"
	DeploymentEnterpriseLicense = "enterprise_license"

	TierFreeSelfHosted = "free_selfhosted"
	TierStarter        = "starter"
	TierBusiness       = "business"
	TierEnterprise     = "enterprise"
	TierAddon          = "addon"
)

// EntitlementContext identifies the runtime deployment mode, commercial plan, active add-ons, and manual overrides.
type EntitlementContext struct {
	DeploymentMode string          `json:"deployment_mode"` // "self_hosted" | "cloud" | "enterprise_license"
	PlanTier       string          `json:"plan_tier"`       // "free_selfhosted" | "starter" | "business" | "enterprise"
	ActiveAddons   []string        `json:"active_addons"`   // e.g. ["addon_dooh_sponsor", "addon_auth_proxy"]
	OverrideFlags  map[string]bool `json:"override_flags"`  // Explicit per-feature workspace override
}

// FeatureRule describes a declarative feature gating entry from config/plugin_entitlements.yaml.
type FeatureRule struct {
	PluginID          string `json:"plugin_id"`
	Key               string `json:"key"`
	DefaultSelfHosted bool   `json:"default_self_hosted"`
	MinCloudTier      string `json:"min_cloud_tier"`
	AddonKey          string `json:"addon_key,omitempty"`
	Description       string `json:"description,omitempty"`
}

// FeatureDecision summarizes effective access and required tier metadata for UI & API responses.
type FeatureDecision struct {
	PluginID          string `json:"plugin_id"`
	Key               string `json:"key"`
	Allowed           bool   `json:"allowed"`
	RequiredTier      string `json:"required_tier"`
	AddonKey          string `json:"addon_key,omitempty"`
	DefaultSelfHosted bool   `json:"default_self_hosted"`
	Description       string `json:"description,omitempty"`
}

// EntitlementResolver evaluates pluggable feature gates deterministically across Self-Hosted & Cloud modes.
type EntitlementResolver struct {
	rules map[string]FeatureRule
}

// NewDefaultResolver loads config/plugin_entitlements.yaml (or WHYSIGNAGE_ENTITLEMENTS_FILE if set).
func NewDefaultResolver() (*EntitlementResolver, error) {
	if p := strings.TrimSpace(os.Getenv("WHYSIGNAGE_ENTITLEMENTS_FILE")); p != "" {
		raw, err := os.ReadFile(p)
		if err != nil {
			return nil, err
		}
		return NewResolverFromYAML(raw)
	}
	return NewResolverFromYAML(config.DefaultPluginEntitlementsYAML)
}

// NewResolverFromYAML constructs an EntitlementResolver from raw YAML bytes.
func NewResolverFromYAML(raw []byte) (*EntitlementResolver, error) {
	cfg, err := parseEntitlementsYAML(raw)
	if err != nil {
		return nil, err
	}
	rules := make(map[string]FeatureRule)
	for pluginID, pluginCfg := range cfg.Plugins {
		for _, f := range pluginCfg.Features {
			if f.Key == "" {
				continue
			}
			f.PluginID = pluginID
			rules[f.Key] = f
		}
	}
	return &EntitlementResolver{rules: rules}, nil
}

// DefaultContextFromEnv constructs the default workspace entitlement context from environment variables.
func DefaultContextFromEnv() EntitlementContext {
	mode := NormalizeDeploymentMode(os.Getenv("WHYSIGNAGE_DEPLOYMENT_MODE"))
	tier := strings.TrimSpace(os.Getenv("WHYSIGNAGE_PLAN_TIER"))
	if tier == "" {
		if mode == DeploymentCloud {
			tier = TierStarter
		} else {
			tier = TierFreeSelfHosted
		}
	} else {
		tier = NormalizeTier(tier)
	}
	var addons []string
	if rawAddons := strings.TrimSpace(os.Getenv("WHYSIGNAGE_ACTIVE_ADDONS")); rawAddons != "" {
		for _, item := range strings.Split(rawAddons, ",") {
			if clean := strings.TrimSpace(item); clean != "" {
				addons = append(addons, clean)
			}
		}
	}
	return EntitlementContext{
		DeploymentMode: mode,
		PlanTier:       tier,
		ActiveAddons:   addons,
		OverrideFlags:  map[string]bool{},
	}
}

// NormalizeDeploymentMode normalizes deployment mode values with self_hosted as default.
func NormalizeDeploymentMode(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case DeploymentCloud:
		return DeploymentCloud
	case DeploymentEnterpriseLicense:
		return DeploymentEnterpriseLicense
	default:
		return DeploymentSelfHosted
	}
}

// NormalizeTier normalizes cloud/self-hosted tier identifiers.
func NormalizeTier(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case TierStarter:
		return TierStarter
	case TierBusiness:
		return TierBusiness
	case TierEnterprise:
		return TierEnterprise
	case TierAddon:
		return TierAddon
	default:
		return TierFreeSelfHosted
	}
}

func tierRank(tier string) int {
	switch NormalizeTier(tier) {
	case TierStarter:
		return 1
	case TierBusiness:
		return 2
	case TierEnterprise:
		return 3
	case TierAddon:
		return 99
	default:
		return 0
	}
}

// CanUse verifies whether the given featureKey ("<plugin_id>:<feature_name>") is enabled under ctx.
func (e *EntitlementResolver) CanUse(ctx EntitlementContext, featureKey string) (allowed bool, requiredTier string) {
	key := strings.TrimSpace(featureKey)
	rule, hasRule := FeatureRule{}, false
	if e != nil && e.rules != nil {
		rule, hasRule = e.rules[key]
	}
	minTier := TierStarter
	if hasRule && rule.MinCloudTier != "" {
		minTier = rule.MinCloudTier
	}

	if ctx.OverrideFlags != nil {
		if forced, exists := ctx.OverrideFlags[key]; exists {
			if forced {
				return true, "override"
			}
			return false, minTier
		}
	}

	mode := NormalizeDeploymentMode(ctx.DeploymentMode)
	if mode == DeploymentSelfHosted {
		if !hasRule || rule.DefaultSelfHosted {
			return true, TierFreeSelfHosted
		}
		return false, minTier
	}

	if mode == DeploymentEnterpriseLicense {
		return true, TierEnterprise
	}

	// Cloud mode enforcement
	if !hasRule {
		return true, TierStarter
	}
	if rule.AddonKey != "" && slices.Contains(ctx.ActiveAddons, rule.AddonKey) {
		return true, minTier
	}
	if rule.MinCloudTier == TierAddon {
		return false, TierAddon
	}
	if tierRank(ctx.PlanTier) >= tierRank(rule.MinCloudTier) {
		return true, rule.MinCloudTier
	}
	if rule.AddonKey != "" && rule.MinCloudTier == TierEnterprise {
		return false, TierEnterprise
	}
	return false, rule.MinCloudTier
}

// ListRules returns all configured rules sorted by key.
func (e *EntitlementResolver) ListRules() []FeatureRule {
	if e == nil || len(e.rules) == 0 {
		return nil
	}
	out := make([]FeatureRule, 0, len(e.rules))
	for _, r := range e.rules {
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Key < out[j].Key
	})
	return out
}

// EvaluateAll returns an indexed map of effective decisions across every declared plugin feature.
func (e *EntitlementResolver) EvaluateAll(ctx EntitlementContext) map[string]FeatureDecision {
	rules := e.ListRules()
	out := make(map[string]FeatureDecision, len(rules))
	for _, rule := range rules {
		allowed, req := e.CanUse(ctx, rule.Key)
		out[rule.Key] = FeatureDecision{
			PluginID:          rule.PluginID,
			Key:               rule.Key,
			Allowed:           allowed,
			RequiredTier:      req,
			AddonKey:          rule.AddonKey,
			DefaultSelfHosted: rule.DefaultSelfHosted,
			Description:       rule.Description,
		}
	}
	return out
}
