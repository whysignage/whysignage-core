package entitlements

import (
	"fmt"
	"strings"
)

type parsedConfig struct {
	Plugins map[string]parsedPluginConfig
}

type parsedPluginConfig struct {
	Features []FeatureRule
}

// parseEntitlementsYAML parses the structured subset of YAML used by config/plugin_entitlements.yaml
// without introducing any external YAML dependency into go.mod.
func parseEntitlementsYAML(raw []byte) (parsedConfig, error) {
	cfg := parsedConfig{Plugins: make(map[string]parsedPluginConfig)}
	lines := strings.Split(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n")

	inPlugins := false
	currentPlugin := ""
	inFeatures := false
	var currentRule *FeatureRule

	flushRule := func() {
		if currentRule == nil || currentPlugin == "" {
			currentRule = nil
			return
		}
		if strings.TrimSpace(currentRule.Key) != "" {
			p := cfg.Plugins[currentPlugin]
			currentRule.PluginID = currentPlugin
			p.Features = append(p.Features, *currentRule)
			cfg.Plugins[currentPlugin] = p
		}
		currentRule = nil
	}

	for idx, line := range lines {
		noComment := stripYAMLComment(line)
		if strings.TrimSpace(noComment) == "" {
			continue
		}
		indent := countLeadingSpaces(noComment)
		trimmed := strings.TrimSpace(noComment)

		if indent == 0 {
			flushRule()
			currentPlugin = ""
			inFeatures = false
			if trimmed == "plugins:" {
				inPlugins = true
			} else {
				inPlugins = false
			}
			continue
		}
		if !inPlugins {
			continue
		}

		if indent == 2 && strings.HasSuffix(trimmed, ":") {
			flushRule()
			inFeatures = false
			currentPlugin = strings.TrimSpace(strings.TrimSuffix(trimmed, ":"))
			if _, ok := cfg.Plugins[currentPlugin]; !ok {
				cfg.Plugins[currentPlugin] = parsedPluginConfig{}
			}
			continue
		}

		if currentPlugin == "" {
			continue
		}

		if indent == 4 && trimmed == "features:" {
			flushRule()
			inFeatures = true
			continue
		}

		if !inFeatures {
			continue
		}

		if strings.HasPrefix(trimmed, "- ") {
			flushRule()
			currentRule = &FeatureRule{DefaultSelfHosted: true, MinCloudTier: TierStarter}
			rest := strings.TrimSpace(strings.TrimPrefix(trimmed, "- "))
			if k, v, ok := splitKV(rest); ok {
				if err := applyRuleField(currentRule, k, v); err != nil {
					return cfg, fmt.Errorf("line %d: %w", idx+1, err)
				}
			}
			continue
		}

		if currentRule != nil {
			if k, v, ok := splitKV(trimmed); ok {
				if err := applyRuleField(currentRule, k, v); err != nil {
					return cfg, fmt.Errorf("line %d: %w", idx+1, err)
				}
			}
		}
	}

	flushRule()
	if len(cfg.Plugins) == 0 {
		return cfg, fmt.Errorf("no plugins parsed from entitlements YAML")
	}
	return cfg, nil
}

func stripYAMLComment(line string) string {
	inSingle := false
	inDouble := false
	for i := 0; i < len(line); i++ {
		switch line[i] {
		case '\'':
			if !inDouble {
				inSingle = !inSingle
			}
		case '"':
			if !inSingle {
				inDouble = !inDouble
			}
		case '#':
			if !inSingle && !inDouble {
				return line[:i]
			}
		}
	}
	return line
}

func countLeadingSpaces(s string) int {
	n := 0
	for n < len(s) && s[n] == ' ' {
		n++
	}
	return n
}

func splitKV(s string) (string, string, bool) {
	idx := strings.IndexByte(s, ':')
	if idx <= 0 {
		return "", "", false
	}
	k := strings.TrimSpace(s[:idx])
	v := strings.TrimSpace(s[idx+1:])
	v = strings.Trim(v, `"'`)
	return k, v, true
}

func applyRuleField(r *FeatureRule, key, val string) error {
	switch key {
	case "key":
		r.Key = strings.TrimSpace(val)
	case "default_self_hosted":
		r.DefaultSelfHosted = strings.EqualFold(strings.TrimSpace(val), "true")
	case "min_cloud_tier":
		r.MinCloudTier = NormalizeTier(val)
	case "addon_key":
		r.AddonKey = strings.TrimSpace(val)
	case "description":
		r.Description = strings.TrimSpace(val)
	default:
		return fmt.Errorf("unknown feature field %q", key)
	}
	return nil
}
