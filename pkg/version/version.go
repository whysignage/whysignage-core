package version

import "strings"

// CoreVersion is the semantic version of WhySignage Core.
// Release builds override it via:
//   -ldflags "-X github.com/whysignage/whysignage-core/pkg/version.CoreVersion=2.54.0"
var CoreVersion = "2.54.0"

// Normalized returns CoreVersion without any leading "v" prefix.
func Normalized() string {
	v := strings.TrimSpace(CoreVersion)
	v = strings.TrimPrefix(v, "v")
	v = strings.TrimPrefix(v, "V")
	if v == "" {
		return "2.54.0"
	}
	return v
}
