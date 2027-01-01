package rbac

import (
	"encoding/json"
	"fmt"

	"github.com/whysignage/whysignage-core/pkg/protocol"
)

const (
	PermAll              = "*"
	PermDevicesRead      = "devices.read"
	PermDevicesWrite     = "devices.write"
	PermDevicesApprove   = "devices.approve"
	PermDevicesPreview   = "devices.preview"
	PermDevicesStream    = "devices.stream"
	PermDevicesShell     = "devices.shell"
	PermMediaRead        = "media.read"
	PermMediaWrite       = "media.write"
	PermTemplatesRead    = "templates.read"
	PermTemplatesWrite   = "templates.write"
	PermPlaylistsRead    = "playlists.read"
	PermPlaylistsWrite   = "playlists.write"
	PermApprovalsReview  = "approvals.review"
	PermPluginsManage    = "plugins.manage"
	PermOTAManage        = "ota.manage"
	PermSystemUpdate     = "system.update"
	PermAnalyticsRead    = "analytics.read"
	PermUsersManage      = "users.manage"
	PermWorkspaceManage  = "workspace.manage"
	PermAgentsManage     = "agents.manage"
	PermQueueRead        = "queue.read"
	PermQueueOperate     = "queue.operate"
	PermQueueManage      = "queue.manage"
	PermPaymentsRead     = "menu.payments.read"
	PermPaymentsOperate  = "menu.payments.operate"
	PermPaymentsRefund   = "menu.payments.refund"
	PermMenuRead         = "menu.read"
	PermMenuOperate      = "menu.operate"
	PermMenuManage       = "menu.manage"
	PermQRRead           = "qr.read"
	PermQROperate        = "qr.operate"
	PermQRManage         = "qr.manage"
	PermWeatherRead      = "weather.read"
	PermWeatherManage    = "weather.manage"
	PermAirportRead      = "airport.read"
	PermAirportManage    = "airport.manage"
	PermTrainRead        = "train.read"
	PermTrainManage      = "train.manage"
	PermAIUse            = "ai.use"
	PermAIManage         = "ai.manage"
	PermOpsRead          = "ops.read"
	PermOpsManage        = "ops.manage"
	PermEmergencyTrigger = "emergency.trigger"
)

// AllPermissions returns all assignable granular permissions in stable order.
func AllPermissions() []string {
	return []string{
		PermDevicesRead,
		PermDevicesWrite,
		PermDevicesApprove,
		PermDevicesPreview,
		PermDevicesStream,
		PermDevicesShell,
		PermMediaRead,
		PermMediaWrite,
		PermTemplatesRead,
		PermTemplatesWrite,
		PermPlaylistsRead,
		PermPlaylistsWrite,
		PermApprovalsReview,
		PermPluginsManage,
		PermOTAManage,
		PermSystemUpdate,
		PermAnalyticsRead,
		PermUsersManage,
		PermWorkspaceManage,
		PermAgentsManage,
		PermQueueRead,
		PermQueueOperate,
		PermQueueManage,
		PermPaymentsRead, PermPaymentsOperate, PermPaymentsRefund,
		PermMenuRead,
		PermMenuOperate,
		PermMenuManage,
		PermQRRead,
		PermQROperate,
		PermQRManage,
		PermWeatherRead,
		PermWeatherManage,
		PermAirportRead,
		PermAirportManage,
		PermTrainRead,
		PermTrainManage,
		PermAIUse,
		PermAIManage,
		PermOpsRead,
		PermOpsManage,
		PermEmergencyTrigger,
	}
}

// RoleSeed describes one of the 6 default RBAC system roles.
type RoleSeed struct {
	ID          string
	Name        string
	Slug        string
	Permissions []string
}

// DefaultRoles defines the 6 standard RBAC roles from Section 4.2.
func DefaultRoles() []RoleSeed {
	return []RoleSeed{
		{
			ID:          "role-super-admin",
			Name:        "Super Admin",
			Slug:        "super_admin",
			Permissions: []string{PermAll},
		},
		{
			ID:   "role-admin",
			Name: "Admin",
			Slug: "admin",
			Permissions: []string{
				PermDevicesRead, PermDevicesWrite, PermDevicesApprove,
				PermDevicesPreview, PermDevicesStream,
				PermMediaRead, PermMediaWrite,
				PermTemplatesRead, PermTemplatesWrite,
				PermPlaylistsRead, PermPlaylistsWrite,
				PermApprovalsReview, PermPluginsManage, PermOTAManage, PermSystemUpdate,
				PermAnalyticsRead, PermUsersManage, PermWorkspaceManage, PermAgentsManage,
				PermQueueRead, PermQueueOperate, PermQueueManage,
				PermPaymentsRead, PermPaymentsOperate, PermPaymentsRefund,
				PermMenuRead, PermMenuOperate, PermMenuManage,
				PermQRRead, PermQROperate, PermQRManage,
				PermWeatherRead, PermWeatherManage,
				PermAirportRead, PermAirportManage,
				PermTrainRead, PermTrainManage,
				PermAIUse, PermAIManage,
				PermOpsRead, PermOpsManage, PermEmergencyTrigger,
			},
		},
		{
			ID:   "role-editor",
			Name: "Editor",
			Slug: "editor",
			Permissions: []string{
				PermDevicesRead, PermMediaRead, PermMediaWrite,
				PermTemplatesRead, PermTemplatesWrite,
				PermPlaylistsRead, PermPlaylistsWrite,
				PermAnalyticsRead, PermQueueRead, PermQueueOperate,
				PermMenuRead, PermMenuOperate, PermMenuManage,
				PermQRRead, PermQROperate, PermQRManage,
				PermWeatherRead, PermWeatherManage,
				PermAirportRead, PermAirportManage,
				PermTrainRead, PermTrainManage,
				PermAIUse,
				PermOpsRead, PermOpsManage,
			},
		},
		{
			ID:   "role-approver",
			Name: "Revisore / Approver",
			Slug: "approver",
			Permissions: []string{
				PermDevicesRead, PermDevicesPreview, PermMediaRead, PermTemplatesRead,
				PermPlaylistsRead, PermApprovalsReview, PermAnalyticsRead, PermQueueRead,
				PermMenuRead,
				PermQRRead, PermWeatherRead, PermAirportRead, PermTrainRead, PermOpsRead,
			},
		},
		{
			ID:   "role-tech-operator",
			Name: "Operatore Tecnico",
			Slug: "tech_operator",
			Permissions: []string{
				PermDevicesRead, PermDevicesWrite, PermDevicesApprove,
				PermDevicesPreview, PermDevicesStream, PermDevicesShell,
				PermOTAManage, PermAnalyticsRead, PermQueueRead, PermQueueOperate,
				PermMenuRead, PermMenuOperate,
				PermQRRead, PermQROperate, PermWeatherRead, PermAirportRead, PermTrainRead,
				PermOpsRead, PermOpsManage, PermEmergencyTrigger,
			},
		},
		{
			ID:   "role-viewer",
			Name: "Visualizzatore",
			Slug: "viewer",
			Permissions: []string{
				PermDevicesRead, PermMediaRead, PermTemplatesRead,
				PermPlaylistsRead, PermAnalyticsRead, PermQueueRead,
				PermMenuRead,
				PermQRRead, PermWeatherRead, PermAirportRead, PermTrainRead, PermOpsRead,
			},
		},
	}
}

// HasPermission returns true if perms grants required (or "*").
func HasPermission(perms []string, required string) bool {
	if required == "" {
		return true
	}
	for _, p := range perms {
		if p == PermAll || p == required {
			return true
		}
	}
	return false
}

// ValidateZoneOwnership ensures non-admin editors only modify zones unassigned or owned by their role.
func ValidateZoneOwnership(userRoleID string, isAdmin bool, existingZones, updatedZones []protocol.ZoneSpec) error {
	if isAdmin {
		return nil
	}
	existingByID := make(map[string]protocol.ZoneSpec, len(existingZones))
	for _, z := range existingZones {
		existingByID[z.ID] = z
	}
	updatedByID := make(map[string]struct{}, len(updatedZones))
	for _, next := range updatedZones {
		updatedByID[next.ID] = struct{}{}
		prev, existed := existingByID[next.ID]
		if !existed {
			continue
		}
		if prev.OwnerRoleID != "" && prev.OwnerRoleID != userRoleID {
			if zoneChanged(prev, next) {
				return fmt.Errorf("zone %q is owned by role %q", next.Name, prev.OwnerRoleID)
			}
		}
	}
	for _, prev := range existingZones {
		if prev.OwnerRoleID != "" && prev.OwnerRoleID != userRoleID {
			if _, ok := updatedByID[prev.ID]; !ok {
				return fmt.Errorf("cannot delete zone %q owned by role %q", prev.Name, prev.OwnerRoleID)
			}
		}
	}
	return nil
}

func zoneChanged(a, b protocol.ZoneSpec) bool {
	ab, errA := json.Marshal(a)
	bb, errB := json.Marshal(b)
	if errA != nil || errB != nil {
		return a.Name != b.Name ||
			a.X != b.X || a.Y != b.Y || a.W != b.W || a.H != b.H ||
			a.ZIndex != b.ZIndex ||
			a.AudioEnabled != b.AudioEnabled ||
			a.Volume != b.Volume ||
			a.Interactive != b.Interactive ||
			a.PlaylistID != b.PlaylistID ||
			a.OwnerRoleID != b.OwnerRoleID
	}
	return string(ab) != string(bb)
}
