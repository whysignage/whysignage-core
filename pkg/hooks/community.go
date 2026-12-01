// SPDX-License-Identifier: AGPL-3.0-or-later

package hooks

import (
	"context"
	"net/http"
)

// CommunityAuthProvider is the default no-op AuthProvider for open-source deployments.
type CommunityAuthProvider struct{}

func (CommunityAuthProvider) ListPublicProviders(context.Context, string) ([]PublicAuthProvider, error) {
	return []PublicAuthProvider{}, nil
}

func (CommunityAuthProvider) RegisterRoutes(*http.ServeMux) {}

// CommunityTenantResolver is the default unlimited single-org TenantResolver.
type CommunityTenantResolver struct{}

func (CommunityTenantResolver) CheckBillingActive(context.Context, string) error {
	return nil
}

func (CommunityTenantResolver) CheckQuota(context.Context, string, string, int64) error {
	return nil
}

func (CommunityTenantResolver) ListActiveWorkspaceIDs(context.Context) ([]string, error) {
	return nil, nil
}

func (CommunityTenantResolver) RegisterRoutes(*http.ServeMux) {}

// CommunityBrandingProvider serves standard WhySignage Community branding.
type CommunityBrandingProvider struct{}

func (CommunityBrandingProvider) ResolveBranding(_ context.Context, workspaceID, _ string) (BrandingInfo, error) {
	return BrandingInfo{
		WorkspaceID:  workspaceID,
		BrandName:    "WhySignage",
		Subtitle:     "Open-Source Multi-Zone Digital Signage",
		PrimaryColor: "#6366f1",
	}, nil
}

func (CommunityBrandingProvider) RegisterRoutes(*http.ServeMux) {}

// CommunityRelayTierValidator resolves self-hosted (unlimited) vs community capped tiers.
type CommunityRelayTierValidator struct{}

func (CommunityRelayTierValidator) ResolveTier(_, _ string, baseCapMbps int) (string, int) {
	if baseCapMbps <= 0 {
		return "self_hosted", 0
	}
	return "community", baseCapMbps
}

// CommunityPluginLoader permits all valid community Store plugins.
type CommunityPluginLoader struct{}

func (CommunityPluginLoader) AuthorizePlugin(context.Context, string, string) error {
	return nil
}
