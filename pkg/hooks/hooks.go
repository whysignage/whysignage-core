// SPDX-License-Identifier: AGPL-3.0-or-later

// Package hooks defines the public Open-Core extension contracts used by
// whysignage-core to attach optional commercial modules (such as
// whysignage-enterprise and whysignage-plugins-pro) without modifying or
// diverging the core codebase.
package hooks

import (
	"context"
	"net/http"
)

// PublicAuthProvider describes a login provider displayed on the sign-in screen.
type PublicAuthProvider struct {
	ID   string `json:"id"`
	Kind string `json:"kind"`
	Name string `json:"name"`
}

// BrandingInfo describes UI branding returned by GET /api/v1/branding.
type BrandingInfo struct {
	WorkspaceID   string `json:"workspace_id,omitempty"`
	Domain        string `json:"domain,omitempty"`
	BrandName     string `json:"brand_name"`
	Subtitle      string `json:"subtitle,omitempty"`
	LogoURL       string `json:"logo_url,omitempty"`
	PrimaryColor  string `json:"primary_color"`
	HidePoweredBy bool   `json:"hide_powered_by"`
	UpdatedAt     string `json:"updated_at,omitempty"`
}

// Capabilities describes the active WhySignage edition and mounted modules.
type Capabilities struct {
	Edition  string   `json:"edition"` // "community" or "enterprise"
	Features []string `json:"features"`
}

// AuthProvider supplies optional enterprise authentication (OIDC, SAML 2.0, LDAP)
// and mounts its HTTP endpoints onto the core mux.
type AuthProvider interface {
	ListPublicProviders(ctx context.Context, workspaceID string) ([]PublicAuthProvider, error)
	RegisterRoutes(mux *http.ServeMux)
}

// TenantResolver supplies optional commercial multi-tenancy, billing status, and
// resource quota enforcement.
type TenantResolver interface {
	CheckBillingActive(ctx context.Context, workspaceID string) error
	CheckQuota(ctx context.Context, workspaceID, resource string, currentUsage int64) error
	ListActiveWorkspaceIDs(ctx context.Context) ([]string, error)
	RegisterRoutes(mux *http.ServeMux)
}

// BrandingProvider resolves workspace or custom-domain branding metadata and
// optionally exposes white-label management endpoints.
type BrandingProvider interface {
	ResolveBranding(ctx context.Context, workspaceID, host string) (BrandingInfo, error)
	RegisterRoutes(mux *http.ServeMux)
}

// RelayTierValidator resolves the effective Relay QoS tier and bandwidth cap
// for a connecting server tunnel.
type RelayTierValidator interface {
	ResolveTier(licenseClaimsB64, licenseSigB64 string, baseCapMbps int) (tier string, effectiveCapMbps int)
}

// PluginLoader validates whether a plugin may be installed or executed.
type PluginLoader interface {
	AuthorizePlugin(ctx context.Context, workspaceID, pluginID string) error
}

// CommercialModule represents a self-contained commercial feature module
// (e.g. DOOH SoV, Authenticated Dashboards) mounted onto the core server mux.
type CommercialModule interface {
	Name() string
	Features() []string
	RegisterRoutes(mux *http.ServeMux)
}
