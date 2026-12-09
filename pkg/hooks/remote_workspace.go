// SPDX-License-Identifier: AGPL-3.0-or-later

package hooks

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

// RemoteWorkspacePolicy obtains presentation and device capacity from a trusted
// deployment service. An unset integration leaves the Community policy in place.
type RemoteWorkspacePolicy struct {
	CommunityTenantResolver
	endpoint url.URL
	secret   string
	client   *http.Client
}

func NewRemoteWorkspacePolicy(endpoint, secret string) (*RemoteWorkspacePolicy, error) {
	u, err := url.Parse(endpoint)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || len(secret) < 32 {
		return nil, errors.New("workspace policy requires a trusted URL and service secret")
	}
	host := u.Hostname()
	if u.Scheme != "https" && !(u.Scheme == "http" && (host == "localhost" || host == "127.0.0.1" || host == "::1")) {
		return nil, errors.New("workspace policy requires HTTPS or loopback HTTP")
	}
	return &RemoteWorkspacePolicy{endpoint: *u, secret: secret, client: &http.Client{Timeout: 3 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil
}

type remoteWorkspace struct {
	Branding      BrandingInfo `json:"branding"`
	Screens       int64        `json:"screens"`
	BillingActive *bool        `json:"billing_active,omitempty"`
	Phase         string       `json:"phase,omitempty"`
	Plan          string       `json:"plan,omitempty"`
	PlanTier      string       `json:"plan_tier,omitempty"`
	StorageBytes  *int64       `json:"storage_bytes,omitempty"`
	MaxFileBytes  *int64       `json:"max_file_bytes,omitempty"`
	ActiveAddons  []string     `json:"active_addons,omitempty"`
}

// RemoteEntitlementPolicy describes authoritative Cloud subscription entitlements
// resolved from the managed billing service.
type RemoteEntitlementPolicy struct {
	DeploymentMode string
	PlanTier       string
	ActiveAddons   []string
}

func normalizeRequestHost(host string) string {
	host = strings.TrimSpace(host)
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	return strings.TrimSuffix(strings.ToLower(host), ".")
}

// VerifyServiceSecret verifies an internal bearer token in constant time.
func (p *RemoteWorkspacePolicy) VerifyServiceSecret(token string) bool {
	if p == nil || p.secret == "" || len(token) != len(p.secret) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(token), []byte(p.secret)) == 1
}

// VerifyDomainHeader verifies the HMAC-SHA256 signature binding an incoming custom
// host header to a specific workspace ID.
func (p *RemoteWorkspacePolicy) VerifyDomainHeader(host, workspaceID, signature string) bool {
	if p == nil || p.secret == "" || strings.TrimSpace(workspaceID) == "" {
		return false
	}
	normalizedHost := normalizeRequestHost(host)
	if normalizedHost == "" {
		return false
	}
	sigBytes, err := hex.DecodeString(strings.ToLower(strings.TrimSpace(signature)))
	if err != nil || len(sigBytes) != sha256.Size {
		return false
	}
	mac := hmac.New(sha256.New, []byte(p.secret))
	_, _ = mac.Write([]byte(normalizedHost + "|" + workspaceID))
	return hmac.Equal(sigBytes, mac.Sum(nil))
}

func (p *RemoteWorkspacePolicy) read(ctx context.Context, workspace string) (remoteWorkspace, error) {
	var result remoteWorkspace
	u := p.endpoint
	u.RawQuery = url.Values{"workspace_id": {workspace}}.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return result, err
	}
	req.Header.Set("Authorization", "Bearer "+p.secret)
	res, err := p.client.Do(req)
	if err != nil {
		return result, errors.New("workspace policy unavailable")
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(res.Body, 16<<10)).Decode(&result) != nil || strings.TrimSpace(result.Branding.BrandName) == "" || result.Screens < 0 {
		return result, errors.New("workspace policy unavailable")
	}
	result.Branding.WorkspaceID = workspace
	return result, nil
}

func (p *RemoteWorkspacePolicy) ResolveBranding(ctx context.Context, workspace, _ string) (BrandingInfo, error) {
	policy, err := p.read(ctx, workspace)
	if err != nil {
		return CommunityBrandingProvider{}.ResolveBranding(ctx, workspace, "")
	}
	return policy.Branding, nil
}

func (p *RemoteWorkspacePolicy) CheckBillingActive(ctx context.Context, workspace string) error {
	policy, err := p.read(ctx, workspace)
	if err != nil {
		return errors.New("workspace billing status unavailable")
	}
	active := policy.Screens > 0
	if policy.BillingActive != nil {
		active = *policy.BillingActive
	}
	if !active {
		return errors.New("an active subscription is required to modify this workspace")
	}
	return nil
}

func normalizeRemotePlanTier(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "agency", "enterprise":
		return "enterprise"
	case "business":
		return "business"
	case "starter":
		return "starter"
	default:
		return ""
	}
}

// ResolveEntitlements resolves the authoritative Cloud plan tier and active add-ons
// for a managed workspace. When the policy server omits plan fields (legacy mock)
// and WHYSIGNAGE_DEPLOYMENT_MODE is not "cloud", it reports ok=false so local defaults apply.
func (p *RemoteWorkspacePolicy) ResolveEntitlements(ctx context.Context, workspace string) (RemoteEntitlementPolicy, bool, error) {
	cloudEnv := strings.EqualFold(strings.TrimSpace(os.Getenv("WHYSIGNAGE_DEPLOYMENT_MODE")), "cloud")
	policy, err := p.read(ctx, workspace)
	if err != nil {
		if cloudEnv {
			return RemoteEntitlementPolicy{
				DeploymentMode: "cloud",
				PlanTier:       "starter",
			}, true, err
		}
		return RemoteEntitlementPolicy{}, false, err
	}
	rawTier := strings.TrimSpace(policy.PlanTier)
	if rawTier == "" {
		rawTier = strings.TrimSpace(policy.Plan)
	}
	if rawTier == "" && !cloudEnv {
		return RemoteEntitlementPolicy{}, false, nil
	}
	tier := normalizeRemotePlanTier(rawTier)
	if tier == "" {
		tier = "starter"
	}
	addons := make([]string, 0, len(policy.ActiveAddons))
	for _, a := range policy.ActiveAddons {
		if clean := strings.TrimSpace(a); clean != "" {
			addons = append(addons, clean)
		}
	}
	return RemoteEntitlementPolicy{
		DeploymentMode: "cloud",
		PlanTier:       tier,
		ActiveAddons:   addons,
	}, true, nil
}

func (p *RemoteWorkspacePolicy) CheckQuota(ctx context.Context, workspace, resource string, active int64) error {
	switch resource {
	case "devices":
		policy, err := p.read(ctx, workspace)
		if err != nil {
			return err
		}
		if active >= policy.Screens {
			return errors.New("workspace does not have capacity for a new screen")
		}
		return nil
	case "storage_bytes":
		if active <= 0 {
			return nil
		}
		policy, err := p.read(ctx, workspace)
		if err != nil {
			return err
		}
		if policy.StorageBytes != nil && active > *policy.StorageBytes {
			return errors.New("workspace storage quota exceeded")
		}
		return nil
	case "max_file_bytes":
		if active <= 0 {
			return nil
		}
		policy, err := p.read(ctx, workspace)
		if err != nil {
			return err
		}
		if policy.MaxFileBytes != nil && *policy.MaxFileBytes > 0 && active > *policy.MaxFileBytes {
			maxMB := *policy.MaxFileBytes / 1_000_000
			if maxMB < 1 {
				return fmt.Errorf("file size exceeds plan limit (%d bytes max)", *policy.MaxFileBytes)
			}
			return fmt.Errorf("file size exceeds plan limit (%d MB max)", maxMB)
		}
		return nil
	default:
		return nil
	}
}
