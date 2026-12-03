// SPDX-License-Identifier: AGPL-3.0-or-later

package hooks

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRemoteWorkspaceBrandingAndDeviceCapacity(t *testing.T) {
	secret := strings.Repeat("d", 32)
	service := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+secret || r.URL.Query().Get("workspace_id") != "ws-agency" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		fmt.Fprint(w, `{"branding":{"brand_name":"Studio","primary_color":"#224488","hide_powered_by":true},"screens":2}`)
	}))
	defer service.Close()
	policy, err := NewRemoteWorkspacePolicy(service.URL, secret)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	branding, err := policy.ResolveBranding(ctx, "ws-agency", "unrelated.example")
	if err != nil || branding.BrandName != "Studio" || branding.WorkspaceID != "ws-agency" || !branding.HidePoweredBy {
		t.Fatalf("incorrect branding: %+v %v", branding, err)
	}
	if err := policy.CheckQuota(ctx, "ws-agency", "devices", 1); err != nil {
		t.Fatalf("included screen refused: %v", err)
	}
	if err := policy.CheckQuota(ctx, "ws-agency", "devices", 2); err == nil {
		t.Fatal("screen above quota approved")
	}
	if err := policy.CheckQuota(ctx, "ws-unavailable", "devices", 0); err == nil {
		t.Fatal("screen approved without authorization")
	}
	if err := policy.CheckQuota(ctx, "ws-unavailable", "storage_bytes", 0); err != nil {
		t.Fatalf("device policy affected existing storage: %v", err)
	}
	branding, err = policy.ResolveBranding(ctx, "ws-unavailable", "unrelated.example")
	if err != nil || branding.BrandName != "WhySignage" {
		t.Fatalf("default branding unavailable: %+v %v", branding, err)
	}
}
