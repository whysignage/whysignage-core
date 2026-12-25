package api

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"mime"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata"

	"github.com/google/uuid"
	wscrypto "github.com/whysignage/whysignage-core/pkg/crypto"
	"github.com/whysignage/whysignage-core/pkg/netguard"
	"github.com/whysignage/whysignage-core/pkg/plugin"
	"github.com/whysignage/whysignage-core/pkg/pqc"
	"github.com/whysignage/whysignage-core/pkg/protocol"
	"github.com/whysignage/whysignage-core/pkg/version"
	"github.com/whysignage/whysignage-core/server/internal/db"
	"github.com/whysignage/whysignage-core/server/internal/pluginstore"
	"github.com/whysignage/whysignage-core/server/internal/rbac"
)

const (
	defaultReleasesAPIBase   = "https://api.github.com"
	defaultPluginRegistryURL = "https://github.com/whysignage/whysignage-sdk/releases/latest/download/registry.signed.json"
)

// SetUpstreamUpdateURLs overrides the GitHub Releases API base URL and Plugin Registry URL (useful for tests & air-gapped mirrors).
func (s *Server) SetUpstreamUpdateURLs(releasesAPIBase, pluginRegistryURL string) {
	s.advSchedMu.Lock()
	defer s.advSchedMu.Unlock()
	if strings.TrimSpace(releasesAPIBase) != "" {
		s.upstreamReleasesBaseURL = strings.TrimRight(strings.TrimSpace(releasesAPIBase), "/")
	}
	if strings.TrimSpace(pluginRegistryURL) != "" {
		s.pluginRegistryURL = strings.TrimSpace(pluginRegistryURL)
	}
}

// SetSmartUpdatesClock overrides the clock used by maintenance-window and rollout soak evaluators (for deterministic tests).
func (s *Server) SetSmartUpdatesClock(fn func() time.Time) {
	s.advSchedMu.Lock()
	defer s.advSchedMu.Unlock()
	s.smartUpdatesClock = fn
}

func (s *Server) nowSmartUTC() time.Time {
	s.advSchedMu.Lock()
	fn := s.smartUpdatesClock
	s.advSchedMu.Unlock()
	if fn != nil {
		return fn().UTC()
	}
	return time.Now().UTC()
}

func (s *Server) resolvedReleasesAPIBase() string {
	s.advSchedMu.Lock()
	u := s.upstreamReleasesBaseURL
	s.advSchedMu.Unlock()
	if u != "" {
		return u
	}
	if env := strings.TrimSpace(os.Getenv("WHYSIGNAGE_RELEASES_API_BASE")); env != "" {
		return strings.TrimRight(env, "/")
	}
	return defaultReleasesAPIBase
}

func (s *Server) resolvedPluginRegistryURL() string {
	s.advSchedMu.Lock()
	u := s.pluginRegistryURL
	s.advSchedMu.Unlock()
	if u != "" {
		return u
	}
	if env := strings.TrimSpace(os.Getenv("WHYSIGNAGE_PLUGIN_REGISTRY_URL")); env != "" {
		return env
	}
	return defaultPluginRegistryURL
}

func (s *Server) registerV252SmartUpdatesRoutes(mux *http.ServeMux) {
	// Update policies (workspace default, per-group/location override, per-device override)
	mux.HandleFunc("GET /api/v1/updates/policies", s.requirePermission(rbac.PermOTAManage, s.handleListUpdatePolicies))
	mux.HandleFunc("PUT /api/v1/updates/policies", s.requirePermission(rbac.PermOTAManage, s.handleUpsertUpdatePolicy))
	mux.HandleFunc("DELETE /api/v1/updates/policies/{id}", s.requirePermission(rbac.PermOTAManage, s.handleDeleteUpdatePolicy))
	mux.HandleFunc("GET /api/v1/updates/preview/{deviceId}", s.requirePermission(rbac.PermDevicesRead, s.handlePreviewDeviceUpdateWindow))

	// Progressive OTA rollouts & device OTA status reporting
	mux.HandleFunc("GET /api/v1/ota/rollouts", s.requirePermission(rbac.PermOTAManage, s.handleListOTARollouts))
	mux.HandleFunc("POST /api/v1/ota/rollouts", s.requirePermission(rbac.PermOTAManage, s.handleCreateOTARollout))
	mux.HandleFunc("POST /api/v1/ota/rollouts/{id}/action", s.requirePermission(rbac.PermOTAManage, s.handleOTARolloutAction))
	mux.HandleFunc("POST /api/v1/device/ota/report", s.requireDevice(false, s.handleDeviceOTAReport))

	// Staged / off-hours / progressive plugin updates
	mux.HandleFunc("GET /api/v1/plugins/updates/staged", s.requirePermission(rbac.PermPluginsManage, s.handleListStagedPluginUpdates))
	mux.HandleFunc("POST /api/v1/plugins/updates/stage", s.requirePermission(rbac.PermPluginsManage, s.handleStagePluginUpdate))
	mux.HandleFunc("POST /api/v1/plugins/updates/{id}/action", s.requirePermission(rbac.PermPluginsManage, s.handleStagedPluginUpdateAction))
	mux.HandleFunc("POST /api/v1/plugins/registry/sync", s.requirePermission(rbac.PermPluginsManage, s.handleSyncRemotePluginRegistry))

	// Upstream release discovery & 1-click OTA import across public repos
	mux.HandleFunc("GET /api/v1/system/updates", s.requireAnyPermission(s.handleGetSystemUpdates, rbac.PermSystemUpdate, rbac.PermOTAManage, rbac.PermPluginsManage))
	mux.HandleFunc("POST /api/v1/system/updates/check", s.requireAnyPermission(s.handleCheckSystemUpdates, rbac.PermSystemUpdate, rbac.PermOTAManage, rbac.PermPluginsManage))
	mux.HandleFunc("POST /api/v1/system/updates/import-ota", s.requirePermission(rbac.PermOTAManage, s.handleImportUpstreamOTA))
}

func compareSemverStrings(a, b string) int {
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

func isValidHHMM(v string) bool {
	v = strings.TrimSpace(v)
	if len(v) != 5 || v[2] != ':' {
		return false
	}
	h, errH := strconv.Atoi(v[:2])
	m, errM := strconv.Atoi(v[3:])
	return errH == nil && errM == nil && h >= 0 && h <= 23 && m >= 0 && m <= 59
}

func hhmmInRange(hhmm, start, end string) bool {
	if start == "" || end == "" {
		return true
	}
	if start == end {
		return true
	}
	if start < end {
		return hhmm >= start && hhmm < end
	}
	// Overnight wraparound (e.g. 22:30 -> 05:00)
	return hhmm >= start || hhmm < end
}

func weekdayAllowed(wd time.Weekday, days []int) bool {
	if len(days) == 0 {
		return true
	}
	cur := int(wd)
	for _, d := range days {
		if d == cur {
			return true
		}
	}
	return false
}

func loadPolicyLocation(tz string) *time.Location {
	tz = strings.TrimSpace(tz)
	if tz != "" {
		if loc, err := time.LoadLocation(tz); err == nil {
			return loc
		}
	}
	return time.UTC
}

func computeNextWindowStartUTC(days []int, startHHMM string, tz string, now time.Time) string {
	if !isValidHHMM(startHHMM) {
		return ""
	}
	loc := loadPolicyLocation(tz)
	local := now.In(loc)
	h, _ := strconv.Atoi(startHHMM[:2])
	m, _ := strconv.Atoi(startHHMM[3:])
	for dayOffset := 0; dayOffset <= 7; dayOffset++ {
		candidateDate := local.AddDate(0, 0, dayOffset)
		if !weekdayAllowed(candidateDate.Weekday(), days) {
			continue
		}
		cand := time.Date(candidateDate.Year(), candidateDate.Month(), candidateDate.Day(), h, m, 0, 0, loc)
		if cand.After(local) {
			return cand.UTC().Format(time.RFC3339)
		}
	}
	return ""
}

type maintenanceWindowEval struct {
	AllowApplyNow          bool
	ScheduleSource         string
	Reason                 string
	NextWindowUTC          string
	Policy                 db.UpdatePolicy
	ExplicitOrScheduleSeen bool
}

// evaluateDeviceMaintenanceWindow determines whether dev is currently allowed to apply updates
// by resolving UpdatePolicy (device > group > workspace) and reusing existing off-duty schedules
// (device power_schedule_json, adv_eco_power_configs standby, adv_hours_duty_configs closed hours).
func (s *Server) evaluateDeviceMaintenanceWindow(ctx context.Context, dev *db.Device, now time.Time) maintenanceWindowEval {
	pol, explicitPol, _ := s.repo.ResolveEffectiveUpdatePolicy(ctx, dev.WorkspaceID, dev.GroupID, dev.ID)
	eval := maintenanceWindowEval{
		Policy:                 pol,
		ExplicitOrScheduleSeen: explicitPol,
	}

	// Optional explicit one-shot scheduled start timestamp (e.g. different date/time per group/location).
	if strings.TrimSpace(pol.ScheduledAtUTC) != "" {
		if schedAt, err := time.Parse(time.RFC3339, strings.TrimSpace(pol.ScheduledAtUTC)); err == nil {
			if now.Before(schedAt) {
				eval.AllowApplyNow = false
				eval.ScheduleSource = "scheduled_at"
				eval.Reason = "waiting_scheduled_at"
				eval.NextWindowUTC = schedAt.UTC().Format(time.RFC3339)
				return eval
			}
		}
	}

	switch strings.ToLower(strings.TrimSpace(pol.Mode)) {
	case "immediate":
		eval.AllowApplyNow = true
		eval.ScheduleSource = "immediate"
		eval.Reason = "policy_immediate"
		return eval

	case "manual":
		eval.AllowApplyNow = false
		eval.ScheduleSource = "manual"
		eval.Reason = "policy_manual_hold"
		return eval

	case "custom_window":
		loc := loadPolicyLocation(pol.Timezone)
		local := now.In(loc)
		hhmm := local.Format("15:04")
		start := strings.TrimSpace(pol.WindowStartHHMM)
		end := strings.TrimSpace(pol.WindowEndHHMM)
		// Pure one-shot scheduled_at without recurring HH:MM window
		if start == "" && end == "" && strings.TrimSpace(pol.ScheduledAtUTC) != "" {
			eval.AllowApplyNow = true
			eval.ScheduleSource = "scheduled_at"
			eval.Reason = "scheduled_at_reached"
			return eval
		}
		inDay := weekdayAllowed(local.Weekday(), pol.DaysOfWeek)
		// For overnight wraparound (start > end) after midnight before end, check previous weekday too
		if !inDay && start > end && hhmm < end {
			prevDay := local.AddDate(0, 0, -1).Weekday()
			inDay = weekdayAllowed(prevDay, pol.DaysOfWeek)
		}
		if inDay && hhmmInRange(hhmm, start, end) {
			eval.AllowApplyNow = true
			eval.ScheduleSource = "custom_window"
			eval.Reason = "in_custom_window"
			return eval
		}
		eval.AllowApplyNow = false
		eval.ScheduleSource = "custom_window"
		eval.Reason = "outside_custom_window"
		eval.NextWindowUTC = computeNextWindowStartUTC(pol.DaysOfWeek, start, pol.Timezone, now)
		return eval

	default: // "smart_off_hours"
		if pol.UseOffDutySchedules {
			// 1. Device Power Schedule (devices.power_schedule_json)
			if rawPwr, err := s.repo.GetDevicePowerSchedule(ctx, dev.ID); err == nil && len(rawPwr) > 2 {
				var pwr struct {
					Enabled    bool   `json:"enabled"`
					WakeHHMM   string `json:"wake_hhmm"`
					OnHHMM     string `json:"on_hhmm"`
					SleepHHMM  string `json:"sleep_hhmm"`
					OffHHMM    string `json:"off_hhmm"`
					DaysOfWeek []int  `json:"days_of_week"`
					Days       []int  `json:"days"`
					TimeMode   string `json:"time_mode"`
				}
				if json.Unmarshal(rawPwr, &pwr) == nil {
					wake := strings.TrimSpace(pwr.WakeHHMM)
					if wake == "" {
						wake = strings.TrimSpace(pwr.OnHHMM)
					}
					sleep := strings.TrimSpace(pwr.SleepHHMM)
					if sleep == "" {
						sleep = strings.TrimSpace(pwr.OffHHMM)
					}
					days := pwr.DaysOfWeek
					if len(days) == 0 {
						days = pwr.Days
					}
					if pwr.Enabled && isValidHHMM(wake) && isValidHHMM(sleep) {
						eval.ExplicitOrScheduleSeen = true
						tz := pol.Timezone
						if strings.EqualFold(strings.TrimSpace(pwr.TimeMode), "utc") {
							tz = "UTC"
						}
						loc := loadPolicyLocation(tz)
						local := now.In(loc)
						hhmm := local.Format("15:04")
						isOperatingDay := weekdayAllowed(local.Weekday(), days)
						isAwake := isOperatingDay && hhmmInRange(hhmm, wake, sleep)
						if !isAwake {
							eval.AllowApplyNow = true
							eval.ScheduleSource = "device_power_schedule"
							eval.Reason = "device_in_sleep_schedule"
							return eval
						}
						eval.AllowApplyNow = false
						eval.ScheduleSource = "device_power_schedule"
						eval.Reason = "device_power_schedule_active"
						eval.NextWindowUTC = computeNextWindowStartUTC(days, sleep, tz, now)
						return eval
					}
				}
			}

			// 2. Eco-Power CEC Standby Schedule (adv_eco_power_configs)
			if ecos, err := s.repo.ListAdvEcoPowerConfigs(ctx, dev.WorkspaceID); err == nil && len(ecos) > 0 {
				var matched *db.AdvEcoPowerConfig
				for i := range ecos {
					if !ecos[i].Enabled {
						continue
					}
					if ecos[i].DeviceID == dev.ID {
						matched = &ecos[i]
						break
					}
					if matched == nil && (ecos[i].DeviceID == "*" || ecos[i].DeviceID == "") {
						matched = &ecos[i]
					}
				}
				if matched != nil && isValidHHMM(matched.OpenTime) && isValidHHMM(matched.CloseTime) {
					eval.ExplicitOrScheduleSeen = true
					action, _, _ := evaluateEcoPowerDesiredState(matched, now)
					if action == "power_off" {
						eval.AllowApplyNow = true
						eval.ScheduleSource = "eco_power_standby"
						eval.Reason = "eco_power_standby"
						return eval
					}
					eval.AllowApplyNow = false
					eval.ScheduleSource = "eco_power_standby"
					eval.Reason = "eco_power_active"
					eval.NextWindowUTC = computeNextWindowStartUTC(nil, matched.CloseTime, matched.Timezone, now)
					return eval
				}
			}

			// 3. Smart Hours & Duty Store Closing Hours / Public Holidays (adv_hours_duty_configs)
			if hoursList, err := s.repo.ListAdvHoursDutyConfigs(ctx, dev.WorkspaceID); err == nil && len(hoursList) > 0 {
				hc := &hoursList[0]
				if len(hc.WeeklyHours) > 0 {
					eval.ExplicitOrScheduleSeen = true
					isOpen, _, slot, reason, _ := evaluateVenueOpenState(hc, now)
					if !isOpen {
						eval.AllowApplyNow = true
						eval.ScheduleSource = "store_closed_hours"
						eval.Reason = reason
						return eval
					}
					eval.AllowApplyNow = false
					eval.ScheduleSource = "store_closed_hours"
					eval.Reason = "store_open_hours"
					if isValidHHMM(slot.Close) {
						eval.NextWindowUTC = computeNextWindowStartUTC(nil, slot.Close, hc.Timezone, now)
					}
					return eval
				}
			}
		}

		// 4. Fallback Nightly Window (default 02:00-05:00 local time)
		start := strings.TrimSpace(pol.WindowStartHHMM)
		end := strings.TrimSpace(pol.WindowEndHHMM)
		if !isValidHHMM(start) {
			start = "02:00"
		}
		if !isValidHHMM(end) {
			end = "05:00"
		}
		loc := loadPolicyLocation(pol.Timezone)
		local := now.In(loc)
		hhmm := local.Format("15:04")
		inDay := weekdayAllowed(local.Weekday(), pol.DaysOfWeek)
		if !inDay && start > end && hhmm < end {
			inDay = weekdayAllowed(local.AddDate(0, 0, -1).Weekday(), pol.DaysOfWeek)
		}
		if inDay && hhmmInRange(hhmm, start, end) {
			eval.AllowApplyNow = true
			eval.ScheduleSource = "fallback_night_window"
			eval.Reason = "in_fallback_night_window"
			return eval
		}
		eval.AllowApplyNow = false
		eval.ScheduleSource = "fallback_night_window"
		eval.Reason = "outside_night_window"
		eval.NextWindowUTC = computeNextWindowStartUTC(pol.DaysOfWeek, start, pol.Timezone, now)
		return eval
	}
}

func filterDevicesForTarget(devices []db.Device, groupIDs, deviceIDs []string, channel, osType string) []db.Device {
	grpSet := make(map[string]bool, len(groupIDs))
	for _, g := range groupIDs {
		if strings.TrimSpace(g) != "" {
			grpSet[strings.TrimSpace(g)] = true
		}
	}
	devSet := make(map[string]bool, len(deviceIDs))
	for _, d := range deviceIDs {
		if strings.TrimSpace(d) != "" {
			devSet[strings.TrimSpace(d)] = true
		}
	}
	normOS := normalizeOTAOS(osType)
	out := make([]db.Device, 0, len(devices))
	for _, d := range devices {
		if d.PairingStatus != "approved" {
			continue
		}
		if len(devSet) > 0 && !devSet[d.ID] {
			continue
		}
		if len(grpSet) > 0 && !grpSet[d.GroupID] {
			continue
		}
		if channel != "" {
			devCh := d.OTAChannel
			if devCh == "" {
				devCh = "stable"
			}
			if !strings.EqualFold(devCh, channel) {
				continue
			}
		}
		if normOS != "" && normalizeOTAOS(d.OSType) != normOS {
			continue
		}
		out = append(out, d)
	}
	return out
}

// selectWaveDeviceIDs deterministically selects the first ceil(N * pct / 100) devices
// ordered by SHA256(rolloutID + ":" + deviceID) so wave 0 is always a strict subset of wave 1.
func selectWaveDeviceIDs(rolloutID string, eligible []db.Device, wavesPct []int, waveIdx int) (map[string]bool, int) {
	if len(eligible) == 0 {
		return map[string]bool{}, 0
	}
	pct := 100
	if len(wavesPct) > 0 {
		idx := waveIdx
		if idx < 0 {
			idx = 0
		}
		if idx >= len(wavesPct) {
			idx = len(wavesPct) - 1
		}
		pct = wavesPct[idx]
	}
	if pct < 1 {
		pct = 1
	}
	if pct > 100 {
		pct = 100
	}

	type hashedDev struct {
		id   string
		hash string
	}
	ranked := make([]hashedDev, 0, len(eligible))
	for _, d := range eligible {
		sum := sha256.Sum256([]byte(rolloutID + ":" + d.ID))
		ranked = append(ranked, hashedDev{id: d.ID, hash: hex.EncodeToString(sum[:])})
	}
	sort.Slice(ranked, func(i, j int) bool {
		if ranked[i].hash == ranked[j].hash {
			return ranked[i].id < ranked[j].id
		}
		return ranked[i].hash < ranked[j].hash
	})

	limit := int(math.Ceil(float64(len(ranked)) * float64(pct) / 100.0))
	if limit < 1 {
		limit = 1
	}
	if limit > len(ranked) {
		limit = len(ranked)
	}
	selected := make(map[string]bool, limit)
	for i := 0; i < limit; i++ {
		selected[ranked[i].id] = true
	}
	return selected, limit
}

type otaAccessDecision struct {
	AllowResponse          bool
	ApplyPolicy            protocol.OTAApplyPolicy
	ActiveRollout          *db.OTARollout
	ExplicitOrScheduleSeen bool
}

func (s *Server) evaluateDeviceOTAAccess(ctx context.Context, dev *db.Device, rel *db.OTARelease, now time.Time) otaAccessDecision {
	mw := s.evaluateDeviceMaintenanceWindow(ctx, dev, now)
	decision := otaAccessDecision{
		AllowResponse: true,
		ApplyPolicy: protocol.OTAApplyPolicy{
			Mode:           mw.Policy.Mode,
			AllowDownload:  true,
			AllowApplyNow:  mw.AllowApplyNow,
			Reason:         mw.Reason,
			ScheduleSource: mw.ScheduleSource,
			NextWindowUTC:  mw.NextWindowUTC,
		},
		ExplicitOrScheduleSeen: mw.ExplicitOrScheduleSeen,
	}

	// Look for any active/scheduled/paused/halted rollout for this release
	rollouts, err := s.repo.ListOTARollouts(ctx, dev.WorkspaceID)
	if err != nil {
		return decision
	}
	var active *db.OTARollout
	for i := range rollouts {
		ro := &rollouts[i]
		if ro.ReleaseID != rel.ID {
			continue
		}
		if ro.Status == "cancelled" {
			continue
		}
		active = ro
		break
	}
	if active == nil {
		return decision
	}

	decision.ActiveRollout = active
	decision.ExplicitOrScheduleSeen = true
	decision.ApplyPolicy.RolloutID = active.ID
	decision.ApplyPolicy.WaveIndex = active.CurrentWaveIndex

	// Check rollout status first (circuit breaker / pause / scheduled start)
	if active.Status == "halted" {
		decision.ApplyPolicy.AllowDownload = false
		decision.ApplyPolicy.AllowApplyNow = false
		decision.ApplyPolicy.Reason = "rollout_halted:" + active.HaltReason
		return decision
	}
	if active.Status == "paused" {
		decision.ApplyPolicy.AllowDownload = true
		decision.ApplyPolicy.AllowApplyNow = false
		decision.ApplyPolicy.Reason = "rollout_paused"
		return decision
	}
	if active.Status == "scheduled" || (active.ScheduledStartUTC != "" && active.Status == "running") {
		if schedT, pErr := time.Parse(time.RFC3339, strings.TrimSpace(active.ScheduledStartUTC)); pErr == nil && now.Before(schedT) {
			decision.ApplyPolicy.AllowDownload = true
			decision.ApplyPolicy.AllowApplyNow = false
			decision.ApplyPolicy.Reason = "rollout_scheduled"
			decision.ApplyPolicy.NextWindowUTC = schedT.UTC().Format(time.RFC3339)
			return decision
		}
	}

	allDevices, _ := s.repo.ListDevices(ctx, dev.WorkspaceID)
	eligible := filterDevicesForTarget(allDevices, active.TargetGroupIDs, active.TargetDeviceIDs, rel.Channel, rel.OSType)
	inWave, _ := selectWaveDeviceIDs(active.ID, eligible, active.WavesPct, active.CurrentWaveIndex)
	if !inWave[dev.ID] {
		decision.ApplyPolicy.AllowDownload = false
		decision.ApplyPolicy.AllowApplyNow = false
		decision.ApplyPolicy.Reason = fmt.Sprintf("awaiting_wave_%d", active.CurrentWaveIndex+1)
		return decision
	}

	// Device IS in the active wave!
	decision.ApplyPolicy.AllowDownload = true
	if active.ForceImmediate || !active.RespectMaintenanceWindow {
		decision.ApplyPolicy.AllowApplyNow = true
		decision.ApplyPolicy.ScheduleSource = "rollout_immediate"
		decision.ApplyPolicy.Reason = "rollout_wave_active"
		return decision
	}
	decision.ApplyPolicy.AllowApplyNow = mw.AllowApplyNow
	if mw.AllowApplyNow {
		decision.ApplyPolicy.Reason = "rollout_wave_in_window:" + mw.ScheduleSource
	} else {
		decision.ApplyPolicy.Reason = "rollout_staged_waiting_window:" + mw.Reason
	}
	return decision
}

func (s *Server) evaluateRolloutProgress(ctx context.Context, workspaceID, rolloutID string, now time.Time) {
	ro, err := s.repo.GetOTARollout(ctx, workspaceID, rolloutID)
	if err != nil || ro == nil {
		return
	}
	if ro.Status == "scheduled" && strings.TrimSpace(ro.ScheduledStartUTC) != "" {
		if schedT, pErr := time.Parse(time.RFC3339, strings.TrimSpace(ro.ScheduledStartUTC)); pErr == nil && !now.Before(schedT) {
			ro.Status = "running"
			ro.WaveStartedAtUTC = now.Format(time.RFC3339)
			_ = s.repo.UpdateOTARollout(ctx, ro)
		} else {
			return
		}
	}
	if ro.Status != "running" {
		return
	}
	rel, err := s.repo.GetOTARelease(ctx, ro.ReleaseID)
	if err != nil || rel == nil {
		return
	}
	states, _ := s.repo.ListOTADeviceStatesByRollout(ctx, workspaceID, ro.ID)
	failCount := 0
	appliedByDev := map[string]bool{}
	for _, st := range states {
		if st.State == "rolled_back" || st.State == "failed" {
			failCount++
		}
		if st.State == "applied" {
			appliedByDev[st.DeviceID] = true
		}
	}

	// Circuit-breaker: halt rollout immediately if failures/rollbacks reach threshold
	if ro.MaxFailureCount > 0 && failCount >= ro.MaxFailureCount {
		ro.Status = "halted"
		ro.HaltReason = fmt.Sprintf("circuit_breaker_triggered:%d_failures_or_rollbacks", failCount)
		_ = s.repo.UpdateOTARollout(ctx, ro)
		_ = s.repo.AddAuditLog(ctx, &db.AuditLog{
			WorkspaceID: workspaceID,
			ActorID:     "system",
			Action:      "OTA_ROLLOUT_HALTED",
			TargetType:  "ota_rollout",
			TargetID:    ro.ID,
			DetailsJSON: fmt.Sprintf(`{"release_id":%q,"wave_index":%d,"failures":%d}`, ro.ReleaseID, ro.CurrentWaveIndex, failCount),
		})
		if s.hub != nil {
			s.hub.BroadcastWorkspace(workspaceID, "ota_rollout_updated", map[string]any{
				"rollout_id":  ro.ID,
				"status":      ro.Status,
				"halt_reason": ro.HaltReason,
			})
		}
		return
	}

	allDevices, _ := s.repo.ListDevices(ctx, workspaceID)
	eligible := filterDevicesForTarget(allDevices, ro.TargetGroupIDs, ro.TargetDeviceIDs, rel.Channel, rel.OSType)
	waveSet, waveLimit := selectWaveDeviceIDs(ro.ID, eligible, ro.WavesPct, ro.CurrentWaveIndex)
	if waveLimit == 0 {
		return
	}
	waveApplied := 0
	for devID := range waveSet {
		if appliedByDev[devID] {
			waveApplied++
		}
	}
	if waveApplied < waveLimit {
		return
	}

	// Check soak time before advancing wave (or completing final wave)
	soakDur := time.Duration(ro.SoakMinutes) * time.Minute
	if soakDur > 0 && strings.TrimSpace(ro.WaveStartedAtUTC) != "" {
		if startedAt, pErr := time.Parse(time.RFC3339, strings.TrimSpace(ro.WaveStartedAtUTC)); pErr == nil {
			if now.Sub(startedAt) < soakDur {
				return
			}
		}
	}

	if ro.CurrentWaveIndex+1 < len(ro.WavesPct) {
		ro.CurrentWaveIndex++
		ro.WaveStartedAtUTC = now.Format(time.RFC3339)
		_ = s.repo.UpdateOTARollout(ctx, ro)
		_ = s.repo.AddAuditLog(ctx, &db.AuditLog{
			WorkspaceID: workspaceID,
			ActorID:     "system",
			Action:      "OTA_ROLLOUT_WAVE_ADVANCED",
			TargetType:  "ota_rollout",
			TargetID:    ro.ID,
			DetailsJSON: fmt.Sprintf(`{"wave_index":%d,"wave_pct":%d}`, ro.CurrentWaveIndex, ro.WavesPct[ro.CurrentWaveIndex]),
		})
		nextWaveSet, _ := selectWaveDeviceIDs(ro.ID, eligible, ro.WavesPct, ro.CurrentWaveIndex)
		if s.hub != nil {
			for devID := range nextWaveSet {
				if !appliedByDev[devID] {
					s.hub.SendToDevice(devID, "command", map[string]any{"action": "check_ota"})
				}
			}
		}
		return
	}

	ro.Status = "completed"
	ro.CompletedAtUTC = now.Format(time.RFC3339)
	_ = s.repo.UpdateOTARollout(ctx, ro)
	_ = s.repo.AddAuditLog(ctx, &db.AuditLog{
		WorkspaceID: workspaceID,
		ActorID:     "system",
		Action:      "OTA_ROLLOUT_COMPLETED",
		TargetType:  "ota_rollout",
		TargetID:    ro.ID,
		DetailsJSON: fmt.Sprintf(`{"release_id":%q,"applied":%d}`, ro.ReleaseID, waveApplied),
	})
}

func (s *Server) handleListUpdatePolicies(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	policies, err := s.repo.ListUpdatePolicies(r.Context(), claims.WorkspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	effectiveWS, _, _ := s.repo.ResolveEffectiveUpdatePolicy(r.Context(), claims.WorkspaceID, "", "")
	writeJSON(w, http.StatusOK, map[string]any{
		"workspace_default": effectiveWS,
		"policies":          policies,
	})
}

func (s *Server) handleUpsertUpdatePolicy(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	var req struct {
		ScopeType           string `json:"scope_type"` // workspace | group | device
		ScopeID             string `json:"scope_id"`
		Mode                string `json:"mode"` // smart_off_hours | custom_window | manual | immediate
		UseOffDutySchedules *bool  `json:"use_off_duty_schedules"`
		DaysOfWeek          []int  `json:"days_of_week"`
		WindowStartHHMM     string `json:"window_start_hhmm"`
		WindowEndHHMM       string `json:"window_end_hhmm"`
		Timezone            string `json:"timezone"`
		ScheduledAtUTC      string `json:"scheduled_at_utc"`
		AutoUpdatePlugins   *bool  `json:"auto_update_plugins"`
		AutoImportOTA       *bool  `json:"auto_import_ota"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	scopeType := strings.ToLower(strings.TrimSpace(req.ScopeType))
	if scopeType == "" {
		scopeType = "workspace"
	}
	if scopeType != "workspace" && scopeType != "group" && scopeType != "device" {
		writeError(w, http.StatusBadRequest, "scope_type must be workspace, group, or device")
		return
	}
	scopeID := strings.TrimSpace(req.ScopeID)
	if scopeType == "workspace" {
		scopeID = claims.WorkspaceID
	} else if scopeID == "" {
		writeError(w, http.StatusBadRequest, "scope_id is required for group or device policy")
		return
	}
	if err := s.validateAllowedGroupsForUpdateScope(r.Context(), r, claims, scopeType, scopeID); err != nil {
		writeError(w, http.StatusForbidden, err.Error())
		return
	}
	mode := strings.ToLower(strings.TrimSpace(req.Mode))
	if mode == "" {
		mode = "smart_off_hours"
	}
	switch mode {
	case "smart_off_hours", "custom_window", "manual", "immediate":
	default:
		writeError(w, http.StatusBadRequest, "mode must be smart_off_hours, custom_window, manual, or immediate")
		return
	}
	tz := strings.TrimSpace(req.Timezone)
	if tz == "" {
		tz = "Europe/Rome"
	}
	if _, err := time.LoadLocation(tz); err != nil {
		writeError(w, http.StatusBadRequest, "invalid IANA timezone")
		return
	}
	start := strings.TrimSpace(req.WindowStartHHMM)
	end := strings.TrimSpace(req.WindowEndHHMM)
	if start != "" && !isValidHHMM(start) {
		writeError(w, http.StatusBadRequest, "window_start_hhmm must be HH:MM")
		return
	}
	if end != "" && !isValidHHMM(end) {
		writeError(w, http.StatusBadRequest, "window_end_hhmm must be HH:MM")
		return
	}
	if start == "" && mode != "custom_window" {
		start = "02:00"
	}
	if end == "" && mode != "custom_window" {
		end = "05:00"
	}
	schedAt := strings.TrimSpace(req.ScheduledAtUTC)
	if schedAt != "" {
		parsed, pErr := time.Parse(time.RFC3339, schedAt)
		if pErr != nil {
			writeError(w, http.StatusBadRequest, "scheduled_at_utc must be RFC3339 timestamp")
			return
		}
		schedAt = parsed.UTC().Format(time.RFC3339)
	}
	useOffDuty := true
	if req.UseOffDutySchedules != nil {
		useOffDuty = *req.UseOffDutySchedules
	}
	autoPlugins := false
	if req.AutoUpdatePlugins != nil {
		autoPlugins = *req.AutoUpdatePlugins
	}
	autoImport := false
	if req.AutoImportOTA != nil {
		autoImport = *req.AutoImportOTA
	}
	days := req.DaysOfWeek
	if len(days) == 0 {
		days = []int{0, 1, 2, 3, 4, 5, 6}
	}
	pol := &db.UpdatePolicy{
		WorkspaceID:         claims.WorkspaceID,
		ScopeType:           scopeType,
		ScopeID:             scopeID,
		Mode:                mode,
		UseOffDutySchedules: useOffDuty,
		DaysOfWeek:          days,
		WindowStartHHMM:     start,
		WindowEndHHMM:       end,
		Timezone:            tz,
		ScheduledAtUTC:      schedAt,
		AutoUpdatePlugins:   autoPlugins,
		AutoImportOTA:       autoImport,
	}
	if err := s.repo.UpsertUpdatePolicy(r.Context(), pol); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = s.repo.AddAuditLog(r.Context(), &db.AuditLog{
		WorkspaceID: claims.WorkspaceID,
		ActorID:     claims.UserID,
		Action:      "UPDATE_POLICY_SAVED",
		TargetType:  "update_policy",
		TargetID:    pol.ID,
		DetailsJSON: fmt.Sprintf(`{"scope_type":%q,"scope_id":%q,"mode":%q,"timezone":%q}`, pol.ScopeType, pol.ScopeID, pol.Mode, pol.Timezone),
	})
	writeJSON(w, http.StatusOK, pol)
}

func (s *Server) handleDeleteUpdatePolicy(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	polID := r.PathValue("id")
	if allowed := s.resolveUserAllowedGroups(r.Context(), r, claims); len(allowed) > 0 {
		policies, _ := s.repo.ListUpdatePolicies(r.Context(), claims.WorkspaceID)
		for _, p := range policies {
			if p.ID == polID {
				if err := s.validateAllowedGroupsForUpdateScope(r.Context(), r, claims, p.ScopeType, p.ScopeID); err != nil {
					writeError(w, http.StatusForbidden, err.Error())
					return
				}
				break
			}
		}
	}
	if err := s.repo.DeleteUpdatePolicy(r.Context(), claims.WorkspaceID, polID); errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "policy override not found")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
}

func (s *Server) handlePreviewDeviceUpdateWindow(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	dev, err := s.repo.GetDevice(r.Context(), r.PathValue("deviceId"))
	if err != nil || dev == nil || dev.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusNotFound, "device not found")
		return
	}
	ev := s.evaluateDeviceMaintenanceWindow(r.Context(), dev, s.nowSmartUTC())
	writeJSON(w, http.StatusOK, map[string]any{
		"device_id":       dev.ID,
		"allow_apply_now": ev.AllowApplyNow,
		"schedule_source": ev.ScheduleSource,
		"reason":          ev.Reason,
		"next_window_utc": ev.NextWindowUTC,
		"policy":          ev.Policy,
	})
}

func (s *Server) buildRolloutSummary(ctx context.Context, ro db.OTARollout) map[string]any {
	rel, _ := s.repo.GetOTARelease(ctx, ro.ReleaseID)
	allDevices, _ := s.repo.ListDevices(ctx, ro.WorkspaceID)
	ch, osT := "", ""
	versionStr := ""
	if rel != nil {
		ch = rel.Channel
		osT = rel.OSType
		versionStr = rel.Version
	}
	eligible := filterDevicesForTarget(allDevices, ro.TargetGroupIDs, ro.TargetDeviceIDs, ch, osT)
	_, waveTarget := selectWaveDeviceIDs(ro.ID, eligible, ro.WavesPct, ro.CurrentWaveIndex)
	states, _ := s.repo.ListOTADeviceStatesByRollout(ctx, ro.WorkspaceID, ro.ID)
	counts := map[string]int{
		"staged":      0,
		"applying":    0,
		"applied":     0,
		"rolled_back": 0,
		"failed":      0,
	}
	for _, st := range states {
		counts[st.State]++
	}
	currentPct := 100
	if len(ro.WavesPct) > 0 && ro.CurrentWaveIndex < len(ro.WavesPct) {
		currentPct = ro.WavesPct[ro.CurrentWaveIndex]
	}
	return map[string]any{
		"rollout":             ro,
		"release_version":     versionStr,
		"release_os_type":     osT,
		"release_channel":     ch,
		"eligible_devices":    len(eligible),
		"current_wave_target": waveTarget,
		"current_wave_pct":    currentPct,
		"counts":              counts,
		"device_states":       states,
	}
}

func (s *Server) handleListOTARollouts(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	list, err := s.repo.ListOTARollouts(r.Context(), claims.WorkspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	out := make([]map[string]any, 0, len(list))
	for _, ro := range list {
		out = append(out, s.buildRolloutSummary(r.Context(), ro))
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleCreateOTARollout(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	var req struct {
		ReleaseID                string   `json:"release_id"`
		Name                     string   `json:"name"`
		TargetGroupIDs           []string `json:"target_group_ids"`
		TargetDeviceIDs          []string `json:"target_device_ids"`
		RespectMaintenanceWindow *bool    `json:"respect_maintenance_window"`
		ForceImmediate           bool     `json:"force_immediate"`
		WavesPct                 []int    `json:"waves_pct"`
		SoakMinutes              *int     `json:"soak_minutes"`
		MaxFailureCount          *int     `json:"max_failure_count"`
		ScheduledStartUTC        string   `json:"scheduled_start_utc"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	rel, err := s.repo.GetOTARelease(r.Context(), strings.TrimSpace(req.ReleaseID))
	if err != nil || rel == nil || rel.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusNotFound, "ota release not found")
		return
	}
	if rel.MinCoreVersion != "" && compareSemverStrings(version.Normalized(), rel.MinCoreVersion) < 0 {
		writeCoreVersionIncompatibleError(w, rel.MinCoreVersion)
		return
	}
	if allowedGroups := s.resolveUserAllowedGroups(r.Context(), r, claims); len(allowedGroups) > 0 {
		if len(req.TargetGroupIDs) == 0 && len(req.TargetDeviceIDs) == 0 {
			writeError(w, http.StatusForbidden, "group-scoped role must explicitly target allowed groups or devices")
			return
		}
		for _, gid := range req.TargetGroupIDs {
			if !canAccessDeviceGroup(allowedGroups, gid) {
				writeError(w, http.StatusForbidden, "target group outside role allowed_group_ids scope")
				return
			}
		}
		for _, did := range req.TargetDeviceIDs {
			if dev, dErr := s.repo.GetDevice(r.Context(), did); dErr == nil && dev != nil && !canAccessDeviceGroup(allowedGroups, dev.GroupID) {
				writeError(w, http.StatusForbidden, "target device outside role allowed_group_ids scope")
				return
			}
		}
	}
	waves := req.WavesPct
	if len(waves) == 0 {
		waves = []int{10, 50, 100}
	}
	cleanWaves := make([]int, 0, len(waves))
	for _, wp := range waves {
		if wp < 1 {
			wp = 1
		}
		if wp > 100 {
			wp = 100
		}
		cleanWaves = append(cleanWaves, wp)
	}
	sort.Ints(cleanWaves)
	if cleanWaves[len(cleanWaves)-1] != 100 {
		cleanWaves = append(cleanWaves, 100)
	}
	respectMW := true
	if req.RespectMaintenanceWindow != nil {
		respectMW = *req.RespectMaintenanceWindow
	}
	if req.ForceImmediate {
		respectMW = false
	}
	soakMin := 30
	if req.SoakMinutes != nil && *req.SoakMinutes >= 0 {
		soakMin = *req.SoakMinutes
	}
	maxFail := 1
	if req.MaxFailureCount != nil && *req.MaxFailureCount >= 0 {
		maxFail = *req.MaxFailureCount
	}
	now := s.nowSmartUTC()
	status := "running"
	schedStart := strings.TrimSpace(req.ScheduledStartUTC)
	if schedStart != "" {
		parsed, pErr := time.Parse(time.RFC3339, schedStart)
		if pErr != nil {
			writeError(w, http.StatusBadRequest, "scheduled_start_utc must be RFC3339")
			return
		}
		schedStart = parsed.UTC().Format(time.RFC3339)
		if parsed.After(now) {
			status = "scheduled"
		}
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = fmt.Sprintf("Rollout v%s (%s/%s)", rel.Version, rel.OSType, rel.Arch)
	}
	ro := &db.OTARollout{
		WorkspaceID:              claims.WorkspaceID,
		ReleaseID:                rel.ID,
		Name:                     name,
		TargetGroupIDs:           req.TargetGroupIDs,
		TargetDeviceIDs:          req.TargetDeviceIDs,
		RespectMaintenanceWindow: respectMW,
		ForceImmediate:           req.ForceImmediate,
		WavesPct:                 cleanWaves,
		CurrentWaveIndex:         0,
		SoakMinutes:              soakMin,
		MaxFailureCount:          maxFail,
		Status:                   status,
		ScheduledStartUTC:        schedStart,
		WaveStartedAtUTC:         now.Format(time.RFC3339),
		CreatedBy:                claims.UserID,
	}
	if err := s.repo.CreateOTARollout(r.Context(), ro); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	// Notify wave 0 devices to check/pre-stage OTA immediately
	if ro.Status == "running" && s.hub != nil {
		allDevices, _ := s.repo.ListDevices(r.Context(), claims.WorkspaceID)
		eligible := filterDevicesForTarget(allDevices, ro.TargetGroupIDs, ro.TargetDeviceIDs, rel.Channel, rel.OSType)
		wave0, _ := selectWaveDeviceIDs(ro.ID, eligible, ro.WavesPct, 0)
		for devID := range wave0 {
			s.hub.SendToDevice(devID, "command", map[string]any{
				"action":          "check_ota",
				"force_immediate": ro.ForceImmediate,
			})
		}
	}
	_ = s.repo.AddAuditLog(r.Context(), &db.AuditLog{
		WorkspaceID: claims.WorkspaceID,
		ActorID:     claims.UserID,
		Action:      "OTA_PROGRESSIVE_ROLLOUT_CREATED",
		TargetType:  "ota_rollout",
		TargetID:    ro.ID,
		DetailsJSON: fmt.Sprintf(`{"release_id":%q,"waves":%v,"respect_maintenance_window":%v}`, ro.ReleaseID, ro.WavesPct, ro.RespectMaintenanceWindow),
	})
	writeJSON(w, http.StatusCreated, s.buildRolloutSummary(r.Context(), *ro))
}

func (s *Server) handleOTARolloutAction(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	ro, err := s.repo.GetOTARollout(r.Context(), claims.WorkspaceID, r.PathValue("id"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "ota rollout not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	var req struct {
		Action string `json:"action"` // pause | resume | advance | cancel
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	now := s.nowSmartUTC()
	switch strings.ToLower(strings.TrimSpace(req.Action)) {
	case "pause":
		ro.Status = "paused"
	case "resume":
		ro.Status = "running"
		ro.HaltReason = ""
		if ro.WaveStartedAtUTC == "" {
			ro.WaveStartedAtUTC = now.Format(time.RFC3339)
		}
	case "advance":
		if ro.CurrentWaveIndex+1 < len(ro.WavesPct) {
			ro.CurrentWaveIndex++
			ro.Status = "running"
			ro.HaltReason = ""
			ro.WaveStartedAtUTC = now.Format(time.RFC3339)
		} else {
			ro.Status = "completed"
			ro.CompletedAtUTC = now.Format(time.RFC3339)
		}
	case "cancel":
		ro.Status = "cancelled"
	default:
		writeError(w, http.StatusBadRequest, "action must be pause, resume, advance, or cancel")
		return
	}
	if err := s.repo.UpdateOTARollout(r.Context(), ro); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if ro.Status == "running" && s.hub != nil {
		if rel, rErr := s.repo.GetOTARelease(r.Context(), ro.ReleaseID); rErr == nil && rel != nil {
			allDevices, _ := s.repo.ListDevices(r.Context(), claims.WorkspaceID)
			eligible := filterDevicesForTarget(allDevices, ro.TargetGroupIDs, ro.TargetDeviceIDs, rel.Channel, rel.OSType)
			waveSet, _ := selectWaveDeviceIDs(ro.ID, eligible, ro.WavesPct, ro.CurrentWaveIndex)
			for devID := range waveSet {
				s.hub.SendToDevice(devID, "command", map[string]any{"action": "check_ota"})
			}
		}
	}
	writeJSON(w, http.StatusOK, s.buildRolloutSummary(r.Context(), *ro))
}

func (s *Server) handleDeviceOTAReport(w http.ResponseWriter, r *http.Request) {
	dev := r.Context().Value(ctxDevice).(*db.Device)
	rawBody, _ := r.Context().Value(ctxRawBody).([]byte)
	var req struct {
		ReleaseID       string `json:"release_id"`
		RolloutID       string `json:"rollout_id"`
		State           string `json:"state"` // staged | applying | applied | rolled_back | failed
		ReportedVersion string `json:"reported_version"`
		ErrorMessage    string `json:"error_message"`
	}
	if err := json.Unmarshal(rawBody, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	req.ReleaseID = strings.TrimSpace(req.ReleaseID)
	req.State = strings.ToLower(strings.TrimSpace(req.State))
	if req.ReleaseID == "" {
		writeError(w, http.StatusBadRequest, "release_id required")
		return
	}
	switch req.State {
	case "staged", "applying", "applied", "rolled_back", "failed", "deferred":
	default:
		writeError(w, http.StatusBadRequest, "invalid state")
		return
	}
	rolloutID := strings.TrimSpace(req.RolloutID)
	waveIdx := 0
	if rolloutID == "" {
		if rollouts, err := s.repo.ListOTARollouts(r.Context(), dev.WorkspaceID); err == nil {
			for _, ro := range rollouts {
				if ro.ReleaseID == req.ReleaseID && ro.Status != "cancelled" {
					rolloutID = ro.ID
					waveIdx = ro.CurrentWaveIndex
					break
				}
			}
		}
	} else if ro, err := s.repo.GetOTARollout(r.Context(), dev.WorkspaceID, rolloutID); err == nil && ro != nil {
		waveIdx = ro.CurrentWaveIndex
	}

	st := &db.OTADeviceState{
		WorkspaceID:     dev.WorkspaceID,
		DeviceID:        dev.ID,
		ReleaseID:       req.ReleaseID,
		RolloutID:       rolloutID,
		WaveIndex:       waveIdx,
		State:           req.State,
		ReportedVersion: strings.TrimSpace(req.ReportedVersion),
		ErrorMessage:    strings.TrimSpace(req.ErrorMessage),
	}
	if err := s.repo.UpsertOTADeviceState(r.Context(), st); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if req.State == "applied" && st.ReportedVersion != "" {
		_ = s.repo.UpdateDeviceAppVersion(r.Context(), dev.ID, st.ReportedVersion)
	}
	if rolloutID != "" {
		s.evaluateRolloutProgress(r.Context(), dev.WorkspaceID, rolloutID, s.nowSmartUTC())
	}
	writeJSON(w, http.StatusOK, st)
}

// resolveDeviceStagedPluginAsset returns a staged asset if there is an active staged plugin update
// targeting dev in its active rollout wave and allowed maintenance window.
func (s *Server) resolveDeviceStagedPluginAsset(ctx context.Context, workspaceID, deviceID, pluginID, cleanPath string) (*db.StagedPluginAsset, bool) {
	if deviceID == "" {
		return nil, false
	}
	upd, err := s.repo.GetActiveStagedPluginUpdateByPlugin(ctx, workspaceID, pluginID)
	if err != nil || upd == nil || upd.Status != "running" {
		return nil, false
	}
	now := s.nowSmartUTC()
	if strings.TrimSpace(upd.ScheduledStartUTC) != "" {
		if schedT, pErr := time.Parse(time.RFC3339, strings.TrimSpace(upd.ScheduledStartUTC)); pErr == nil && now.Before(schedT) {
			return nil, false
		}
	}
	dev, err := s.repo.GetDevice(ctx, deviceID)
	if err != nil || dev == nil || dev.WorkspaceID != workspaceID {
		return nil, false
	}
	allDevs, _ := s.repo.ListDevices(ctx, workspaceID)
	eligible := filterDevicesForTarget(allDevs, upd.TargetGroupIDs, nil, "", "")
	waveSet, _ := selectWaveDeviceIDs(upd.ID, eligible, upd.WavesPct, upd.CurrentWaveIndex)
	if !waveSet[dev.ID] {
		return nil, false
	}
	if upd.RespectMaintenanceWindow {
		mw := s.evaluateDeviceMaintenanceWindow(ctx, dev, now)
		if !mw.AllowApplyNow {
			return nil, false
		}
	}
	asset, err := s.repo.GetStagedPluginAsset(ctx, upd.ID, cleanPath)
	if err != nil || asset == nil {
		return nil, false
	}
	return asset, true
}

func (s *Server) stagePluginFromFiles(
	ctx context.Context,
	workspaceID string,
	man plugin.Manifest,
	manifestRaw []byte,
	files map[string][]byte,
	wasmSHA string,
	verifiedOfficial bool,
	targetGroups []string,
	wavesPct []int,
	soakMinutes int,
	respectMW bool,
	scheduledStartUTC string,
) (*db.StagedPluginUpdate, error) {
	fromVer := ""
	if existing, err := s.repo.GetInstalledPlugin(ctx, workspaceID, man.ID); err == nil && existing != nil {
		fromVer = existing.Version
	}
	if len(wavesPct) == 0 {
		wavesPct = []int{100}
	}
	sort.Ints(wavesPct)
	if wavesPct[len(wavesPct)-1] != 100 {
		wavesPct = append(wavesPct, 100)
	}
	now := s.nowSmartUTC()
	status := "running"
	if strings.TrimSpace(scheduledStartUTC) != "" {
		if t, err := time.Parse(time.RFC3339, strings.TrimSpace(scheduledStartUTC)); err == nil && t.After(now) {
			status = "staged"
		}
	}
	upd := &db.StagedPluginUpdate{
		WorkspaceID:              workspaceID,
		PluginID:                 man.ID,
		PluginName:               man.Name,
		FromVersion:              fromVer,
		TargetVersion:            man.Version,
		VerifiedOfficial:         verifiedOfficial,
		ManifestJSON:             string(manifestRaw),
		WASMSHA256:               wasmSHA,
		TargetGroupIDs:           targetGroups,
		WavesPct:                 wavesPct,
		CurrentWaveIndex:         0,
		SoakMinutes:              soakMinutes,
		RespectMaintenanceWindow: respectMW,
		ScheduledStartUTC:        scheduledStartUTC,
		WaveStartedAtUTC:         now.Format(time.RFC3339),
		Status:                   status,
	}
	if len(files) == 0 {
		return nil, errors.New("missing plugin assets")
	}
	if err := s.repo.CreateStagedPluginUpdate(ctx, upd); err != nil {
		return nil, err
	}
	for relPath, content := range files {
		meta, err := s.cas.Put(ctx, bytes.NewReader(content))
		if err != nil {
			return nil, err
		}
		mt := mime.TypeByExtension(strings.ToLower(filepath.Ext(relPath)))
		if mt == "" {
			mt = "application/octet-stream"
		}
		if err := s.repo.UpsertStagedPluginAsset(ctx, &db.StagedPluginAsset{
			UpdateID:    upd.ID,
			WorkspaceID: workspaceID,
			PluginID:    man.ID,
			AssetPath:   relPath,
			SHA256:      meta.SHA256,
			MimeType:    mt,
		}); err != nil {
			return nil, err
		}
	}
	return upd, nil
}

func (s *Server) promoteStagedPluginUpdate(ctx context.Context, upd *db.StagedPluginUpdate, actorID string) (*db.InstalledPlugin, error) {
	assets, err := s.repo.ListStagedPluginAssets(ctx, upd.ID)
	if err != nil {
		return nil, err
	}
	if len(assets) == 0 {
		return nil, errors.New("staged plugin has no assets")
	}
	files := make([]db.PluginAsset, 0, len(assets))
	for _, a := range assets {
		files = append(files, db.PluginAsset{AssetPath: a.AssetPath, SHA256: a.SHA256, MimeType: a.MimeType})
	}
	configJSON := "{}"
	enabled := true
	author := "WhySignage Team"
	license := "MIT"
	if prev, gErr := s.repo.GetInstalledPlugin(ctx, upd.WorkspaceID, upd.PluginID); gErr == nil && prev != nil {
		if strings.TrimSpace(prev.ConfigJSON) != "" {
			configJSON = prev.ConfigJSON
		}
		enabled = prev.Enabled
		if prev.Author != "" {
			author = prev.Author
		}
		if prev.License != "" {
			license = prev.License
		}
	}
	var man plugin.Manifest
	if json.Unmarshal([]byte(upd.ManifestJSON), &man) == nil {
		if err := plugin.CheckCoreCompatibility(man.MinCoreVersion, version.Normalized()); err != nil {
			return nil, fmt.Errorf("core_version_too_old:%s", strings.TrimSpace(man.MinCoreVersion))
		}
		if man.Author != "" {
			author = man.Author
		}
		if man.License != "" {
			license = man.License
		}
	}
	installed := &db.InstalledPlugin{
		ID:               upd.PluginID,
		WorkspaceID:      upd.WorkspaceID,
		Name:             upd.PluginName,
		Version:          upd.TargetVersion,
		Author:           author,
		License:          license,
		VerifiedOfficial: upd.VerifiedOfficial,
		Enabled:          enabled,
		ManifestJSON:     upd.ManifestJSON,
		ConfigJSON:       configJSON,
		WASMSHA256:       upd.WASMSHA256,
	}
	if err := s.repo.InstallPluginWithAssets(ctx, installed, files); err != nil {
		return nil, err
	}
	upd.Status = "completed"
	_ = s.repo.UpdateStagedPluginUpdate(ctx, upd)
	_ = s.repo.DeleteStagedPluginAssets(ctx, upd.ID)
	_ = s.repo.AddAuditLog(ctx, &db.AuditLog{
		WorkspaceID: upd.WorkspaceID,
		ActorID:     actorID,
		Action:      "PLUGIN_STAGED_UPDATE_PROMOTED",
		TargetType:  "plugin",
		TargetID:    upd.PluginID,
		DetailsJSON: fmt.Sprintf(`{"update_id":%q,"from_version":%q,"version":%q}`, upd.ID, upd.FromVersion, upd.TargetVersion),
	})
	if s.hub != nil {
		s.hub.BroadcastWorkspace(upd.WorkspaceID, "manifest_updated", map[string]any{
			"reason":    "plugin_updated",
			"plugin_id": upd.PluginID,
			"version":   upd.TargetVersion,
		})
	}
	s.notifyPluginManifestChange(ctx, upd.WorkspaceID, upd.PluginID)
	return installed, nil
}

func (s *Server) handleListStagedPluginUpdates(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	list, err := s.repo.ListStagedPluginUpdates(r.Context(), claims.WorkspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) handleStagePluginUpdate(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	var req struct {
		PluginID                 string                         `json:"plugin_id"`
		DownloadURL              string                         `json:"download_url"`
		ZipSHA256                string                         `json:"zip_sha256"`
		SignedRegistry           *plugin.SignedRegistryEnvelope `json:"signed_registry,omitempty"`
		Manifest                 *plugin.Manifest               `json:"manifest,omitempty"`
		InlineFiles              map[string]string              `json:"inline_files,omitempty"`
		TargetGroupIDs           []string                       `json:"target_group_ids"`
		WavesPct                 []int                          `json:"waves_pct"`
		SoakMinutes              *int                           `json:"soak_minutes"`
		RespectMaintenanceWindow *bool                          `json:"respect_maintenance_window"`
		ScheduledStartUTC        string                         `json:"scheduled_start_utc"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	respectMW := true
	if req.RespectMaintenanceWindow != nil {
		respectMW = *req.RespectMaintenanceWindow
	}
	soakMin := 15
	if req.SoakMinutes != nil && *req.SoakMinutes >= 0 {
		soakMin = *req.SoakMinutes
	}
	schedAt := strings.TrimSpace(req.ScheduledStartUTC)
	if schedAt != "" {
		parsed, err := time.Parse(time.RFC3339, schedAt)
		if err != nil {
			writeError(w, http.StatusBadRequest, "scheduled_start_utc must be RFC3339")
			return
		}
		schedAt = parsed.UTC().Format(time.RFC3339)
	}

	// Path A: Download plugin zip from remote signed registry
	if dlURL := strings.TrimSpace(req.DownloadURL); dlURL != "" {
		if err := netguard.ValidateURL(dlURL, netguard.AllowPrivateURLs()); err != nil {
			writeError(w, http.StatusBadRequest, "invalid download_url: "+err.Error())
			return
		}
		httpReq, err := http.NewRequestWithContext(r.Context(), http.MethodGet, dlURL, nil)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		resp, err := netguard.NewHTTPClient(30*time.Second, netguard.AllowPrivateURLs()).Do(httpReq)
		if err != nil || resp.StatusCode != http.StatusOK {
			if resp != nil {
				_ = resp.Body.Close()
			}
			writeError(w, http.StatusBadGateway, "failed downloading plugin zip for staging")
			return
		}
		zipBytes, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
		_ = resp.Body.Close()
		if err != nil {
			writeError(w, http.StatusBadGateway, "failed reading plugin zip")
			return
		}
		sum := sha256.Sum256(zipBytes)
		actualSHA := hex.EncodeToString(sum[:])
		if exp := strings.ToLower(strings.TrimSpace(req.ZipSHA256)); exp != "" && actualSHA != exp {
			writeError(w, http.StatusUnprocessableEntity, "plugin zip sha256 mismatch")
			return
		}
		man, manRaw, files, wasmSHA, code, errMsg := s.unpackAndValidatePluginZip(r.Context(), zipBytes)
		if errMsg != "" {
			if code == http.StatusConflict && strings.HasPrefix(errMsg, "core_version_too_old:") {
				writeCoreVersionIncompatibleError(w, strings.TrimPrefix(errMsg, "core_version_too_old:"))
				return
			}
			writeError(w, code, errMsg)
			return
		}
		verified := false
		if req.SignedRegistry != nil {
			okVerified, vErr := verifySignedPluginRegistryForPackage(req.SignedRegistry, man.ID, man.Version, actualSHA)
			if vErr != nil {
				writeError(w, http.StatusUnauthorized, "signed_registry verification failed: "+vErr.Error())
				return
			}
			verified = okVerified
		}
		upd, err := s.stagePluginFromFiles(
			r.Context(), claims.WorkspaceID, man, manRaw, files, wasmSHA, verified,
			req.TargetGroupIDs, req.WavesPct, soakMin, respectMW, schedAt,
		)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusCreated, upd)
		return
	}

	// Path B: Official built-in catalog or explicit manifest + inline files
	var man plugin.Manifest
	files := map[string][]byte{}
	verified := false
	wasmSHA := ""
	fromCatalog := false
	if req.Manifest != nil {
		if id := strings.TrimSpace(req.PluginID); id != "" && len(req.InlineFiles) == 0 {
			if entry, ok := pluginstore.FindByID(id); ok && pluginManifestsEqual(entry.Manifest, *req.Manifest) {
				man = entry.Manifest
				verified = entry.VerifiedOfficial
				fromCatalog = true
				if man.Layers.BackendWASM != nil {
					wasmSHA = strings.TrimSpace(man.Layers.BackendWASM.SHA256)
				}
				for _, f := range pluginstore.CatalogPluginAssets(entry) {
					files[f.Path] = f.Content
					if f.MimeType == "application/wasm" && wasmSHA == "" {
						wasmSHA = wscrypto.SHA256Bytes(f.Content)
					}
				}
			}
		}
		if !fromCatalog {
			man = *req.Manifest
			if err := man.Validate(); err != nil {
				writeError(w, http.StatusBadRequest, err.Error())
				return
			}
			if man.Layers.BackendWASM != nil && strings.TrimSpace(man.Layers.BackendWASM.SHA256) != "" {
				writeError(w, http.StatusBadRequest, "install the WASM through its package")
				return
			}
			for k, v := range req.InlineFiles {
				clean := strings.TrimPrefix(path.Clean("/"+k), "/")
				if clean != "" && !strings.HasPrefix(clean, "..") {
					files[clean] = []byte(v)
				}
			}
		}
	} else if entry, ok := pluginstore.FindByID(strings.TrimSpace(req.PluginID)); ok {
		man = entry.Manifest
		verified = entry.VerifiedOfficial
		fromCatalog = true
		if man.Layers.BackendWASM != nil {
			wasmSHA = strings.TrimSpace(man.Layers.BackendWASM.SHA256)
		}
		for _, f := range pluginstore.CatalogPluginAssets(entry) {
			files[f.Path] = f.Content
			if f.MimeType == "application/wasm" && wasmSHA == "" {
				wasmSHA = wscrypto.SHA256Bytes(f.Content)
			}
		}
	} else {
		writeError(w, http.StatusNotFound, "plugin not found in catalog and no download_url/manifest provided")
		return
	}
	if err := plugin.CheckCoreCompatibility(man.MinCoreVersion, version.Normalized()); err != nil {
		writeCoreVersionIncompatibleError(w, man.MinCoreVersion)
		return
	}
	manRaw, _ := json.Marshal(man)
	if fromCatalog {
		manRaw = storedCatalogManifest(man)
	}
	upd, err := s.stagePluginFromFiles(
		r.Context(), claims.WorkspaceID, man, manRaw, files, wasmSHA, verified,
		req.TargetGroupIDs, req.WavesPct, soakMin, respectMW, schedAt,
	)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, upd)
}

func verifySignedPluginRegistryForPackage(env *plugin.SignedRegistryEnvelope, pluginID, pkgVersion, zipSHA256 string) (bool, error) {
	if env == nil {
		return false, nil
	}
	pubB64 := strings.TrimSpace(os.Getenv("WHYSIGNAGE_OFFICIAL_PLUGIN_PUBKEY_B64"))
	if pubB64 == "" {
		return false, errors.New("WHYSIGNAGE_OFFICIAL_PLUGIN_PUBKEY_B64 is not configured")
	}
	pub, err := wscrypto.DecodeBase64(pubB64)
	if err != nil || len(pub) != ed25519.PublicKeySize {
		return false, errors.New("invalid publisher public key")
	}
	mlPubB64u := strings.TrimSpace(os.Getenv("WHYSIGNAGE_OFFICIAL_PLUGIN_MLDSA65_PUBKEY_B64U"))
	var doc *plugin.RegistryDocument
	if env.EnvelopeV2 != nil && mlPubB64u != "" {
		bundle := pqc.PublicBundle{
			KeyID:          env.EnvelopeV2.KeyID,
			Ed25519PubB64u: pqc.EncodeBase64URL(pub),
			MLDSA65PubB64u: mlPubB64u,
		}
		doc, err = plugin.VerifySignedRegistryHybrid(*env, bundle, pqc.VerifyOptions{
			MinCryptoProfile: pqc.ProfileHybridV2,
			SkipReplayCheck:  true,
		})
	} else if db.RequirePQCHybridEnabled() {
		return false, errors.New("REQUIRE_PQC_HYBRID=true requires signed hybrid v2 plugin registry envelope")
	} else {
		doc, err = plugin.VerifySignedRegistry(*env, ed25519.PublicKey(pub))
	}
	if err != nil {
		return false, err
	}
	for _, entry := range doc.Plugins {
		if entry.ID == pluginID &&
			strings.TrimSpace(entry.Version) == strings.TrimSpace(pkgVersion) &&
			strings.TrimSpace(entry.ZipSHA256) != "" &&
			strings.EqualFold(strings.TrimSpace(entry.ZipSHA256), strings.TrimSpace(zipSHA256)) {
			return true, nil
		}
	}
	return false, errors.New("signed registry does not contain matching plugin package")
}

func (s *Server) unpackAndValidatePluginZip(ctx context.Context, zipBytes []byte) (plugin.Manifest, []byte, map[string][]byte, string, int, string) {
	zr, err := zip.NewReader(bytes.NewReader(zipBytes), int64(len(zipBytes)))
	if err != nil {
		return plugin.Manifest{}, nil, nil, "", http.StatusBadRequest, "invalid zip archive"
	}
	files := make(map[string][]byte, len(zr.File))
	var totalRead int64
	for _, f := range zr.File {
		if strings.Contains(f.Name, "..") || f.FileInfo().IsDir() {
			continue
		}
		clean := path.Clean(strings.TrimLeft(f.Name, "/"))
		if strings.HasPrefix(clean, "..") || strings.Contains(clean, "../") {
			continue
		}
		rc, oErr := f.Open()
		if oErr != nil {
			continue
		}
		raw, rErr := io.ReadAll(io.LimitReader(rc, (8<<20)+1))
		_ = rc.Close()
		if rErr != nil || int64(len(raw)) > (8<<20) {
			return plugin.Manifest{}, nil, nil, "", http.StatusBadRequest, "zip entry too large"
		}
		totalRead += int64(len(raw))
		if totalRead > (64 << 20) {
			return plugin.Manifest{}, nil, nil, "", http.StatusBadRequest, "zip exceeds 64 MiB limit"
		}
		files[clean] = raw
	}
	manifestRaw, ok := files["plugin.json"]
	if !ok {
		return plugin.Manifest{}, nil, nil, "", http.StatusBadRequest, "plugin.json missing at zip root"
	}
	var man plugin.Manifest
	if err := json.Unmarshal(manifestRaw, &man); err != nil {
		return plugin.Manifest{}, nil, nil, "", http.StatusBadRequest, "invalid plugin.json: " + err.Error()
	}
	if err := man.Validate(); err != nil {
		return plugin.Manifest{}, nil, nil, "", http.StatusBadRequest, err.Error()
	}
	if err := plugin.CheckCoreCompatibility(man.MinCoreVersion, version.Normalized()); err != nil {
		return plugin.Manifest{}, nil, nil, "", http.StatusConflict, "core_version_too_old:" + strings.TrimSpace(man.MinCoreVersion)
	}
	wasmSHA := ""
	wasmEntry := ""
	if man.Layers.BackendWASM != nil {
		ep := path.Clean(strings.TrimLeft(man.Layers.BackendWASM.Entrypoint, "/"))
		wasmEntry = ep
		wasmBytes, hasWASM := files[ep]
		if !hasWASM {
			return plugin.Manifest{}, nil, nil, "", http.StatusBadRequest, "missing wasm entrypoint"
		}
		if man.Layers.BackendWASM.SHA256 != "" && !strings.EqualFold(man.Layers.BackendWASM.SHA256, wscrypto.SHA256Bytes(wasmBytes)) {
			return plugin.Manifest{}, nil, nil, "", http.StatusBadRequest, "wasm digest does not match manifest"
		}
		rt := plugin.NewRuntime()
		rt.RestrictCapabilities(nil)
		if _, err := rt.LoadAndInit(ctx, man.ID, wasmBytes, man.Layers.BackendWASM.MemoryLimitMB); err != nil {
			return plugin.Manifest{}, nil, nil, "", http.StatusBadRequest, "wasm sandbox validation failed: " + err.Error()
		}
		meta, err := s.cas.Put(ctx, bytes.NewReader(wasmBytes))
		if err != nil {
			return plugin.Manifest{}, nil, nil, "", http.StatusInternalServerError, err.Error()
		}
		wasmSHA = meta.SHA256
	}
	delete(files, "plugin.json")
	if wasmEntry != "" {
		delete(files, wasmEntry)
	}
	return man, externalManifest(manifestRaw), files, wasmSHA, 0, ""
}

func (s *Server) handleStagedPluginUpdateAction(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	upd, err := s.repo.GetStagedPluginUpdate(r.Context(), claims.WorkspaceID, r.PathValue("id"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "staged plugin update not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	var req struct {
		Action string `json:"action"` // promote | pause | resume | advance | cancel
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	now := s.nowSmartUTC()
	switch strings.ToLower(strings.TrimSpace(req.Action)) {
	case "promote":
		inst, pErr := s.promoteStagedPluginUpdate(r.Context(), upd, claims.UserID)
		if pErr != nil {
			if strings.HasPrefix(pErr.Error(), "core_version_too_old:") {
				writeCoreVersionIncompatibleError(w, strings.TrimPrefix(pErr.Error(), "core_version_too_old:"))
				return
			}
			writeError(w, http.StatusInternalServerError, pErr.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"update": upd, "installed_plugin": inst})
		return
	case "pause":
		upd.Status = "paused"
	case "resume":
		upd.Status = "running"
		if upd.WaveStartedAtUTC == "" {
			upd.WaveStartedAtUTC = now.Format(time.RFC3339)
		}
	case "advance":
		if upd.CurrentWaveIndex+1 < len(upd.WavesPct) {
			upd.CurrentWaveIndex++
			upd.Status = "running"
			upd.WaveStartedAtUTC = now.Format(time.RFC3339)
		} else {
			inst, pErr := s.promoteStagedPluginUpdate(r.Context(), upd, claims.UserID)
			if pErr != nil {
				writeError(w, http.StatusInternalServerError, pErr.Error())
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"update": upd, "installed_plugin": inst})
			return
		}
	case "cancel":
		upd.Status = "cancelled"
		_ = s.repo.DeleteStagedPluginAssets(r.Context(), upd.ID)
		if s.hub != nil {
			s.hub.BroadcastWorkspace(claims.WorkspaceID, "manifest_updated", map[string]any{
				"reason":    "plugin_rollout_cancelled",
				"plugin_id": upd.PluginID,
			})
		}
	default:
		writeError(w, http.StatusBadRequest, "action must be promote, pause, resume, advance, or cancel")
		return
	}
	if err := s.repo.UpdateStagedPluginUpdate(r.Context(), upd); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"update": upd})
}

type upstreamReleaseAsset struct {
	Name        string `json:"name"`
	DownloadURL string `json:"download_url"`
	SizeBytes   int64  `json:"size_bytes"`
	OSType      string `json:"os_type"`
	Arch        string `json:"arch"`
}

func inferAssetOSArch(name string) (osType, arch string) {
	low := strings.ToLower(strings.TrimSpace(name))
	switch {
	case strings.Contains(low, "tizen") || strings.HasSuffix(low, ".wgt"):
		return "tizen", "noarch"
	case strings.Contains(low, "webos") || strings.HasSuffix(low, ".ipk"):
		return "webos", "noarch"
	case strings.Contains(low, "whysignage-web-"):
		return "web", "noarch"
	case strings.Contains(low, "android") || strings.HasSuffix(low, ".apk") || strings.HasSuffix(low, ".aab"):
		osType = "android"
	case strings.Contains(low, "macos") || strings.Contains(low, "darwin"):
		osType = "macos"
	case strings.Contains(low, "windows") || strings.HasSuffix(low, ".exe"):
		osType = "windows"
	case strings.Contains(low, "linux"):
		osType = "linux"
	default:
		return "", ""
	}
	if strings.Contains(low, "arm64") || strings.Contains(low, "aarch64") {
		arch = "arm64"
	} else {
		arch = "amd64"
	}
	return osType, arch
}

func (s *Server) fetchGithubLatestRelease(ctx context.Context, repoSlug string) (*db.UpstreamReleaseCache, error) {
	url := fmt.Sprintf("%s/repos/whysignage/%s/releases/latest", s.resolvedReleasesAPIBase(), repoSlug)
	if err := netguard.ValidateURL(url, netguard.AllowPrivateURLs()); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "WhySignage-Core/"+version.Normalized())
	client := netguard.NewHTTPClient(12*time.Second, netguard.AllowPrivateURLs())
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("upstream release status %d", resp.StatusCode)
	}
	var gh struct {
		TagName     string `json:"tag_name"`
		Name        string `json:"name"`
		HTMLURL     string `json:"html_url"`
		PublishedAt string `json:"published_at"`
		Body        string `json:"body"`
		Assets      []struct {
			Name               string `json:"name"`
			BrowserDownloadURL string `json:"browser_download_url"`
			Size               int64  `json:"size"`
		} `json:"assets"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&gh); err != nil {
		return nil, err
	}
	var metaMinCore string
	var metaUrgent bool
	for _, a := range gh.Assets {
		if strings.EqualFold(strings.TrimSpace(a.Name), "release-metadata.json") && strings.TrimSpace(a.BrowserDownloadURL) != "" {
			if netguard.ValidateURL(a.BrowserDownloadURL, netguard.AllowPrivateURLs()) == nil {
				if mReq, mErr := http.NewRequestWithContext(ctx, http.MethodGet, a.BrowserDownloadURL, nil); mErr == nil {
					if mResp, dErr := client.Do(mReq); dErr == nil {
						if mResp.StatusCode == http.StatusOK {
							var rm struct {
								MinCoreVersion string `json:"min_core_version"`
								Urgent         bool   `json:"urgent"`
							}
							if json.NewDecoder(io.LimitReader(mResp.Body, 32<<10)).Decode(&rm) == nil {
								metaMinCore = strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(rm.MinCoreVersion), "v"), "V")
								metaUrgent = rm.Urgent
							}
						}
						_ = mResp.Body.Close()
					}
				}
			}
			break
		}
	}
	if metaMinCore == "" {
		metaMinCore = extractMinCoreVersionFromNotes(gh.Body)
	}
	isUrgent := detectReleaseUrgency(gh.Name, gh.Body, metaUrgent)

	assets := make([]upstreamReleaseAsset, 0, len(gh.Assets))
	for _, a := range gh.Assets {
		osT, arch := inferAssetOSArch(a.Name)
		if osT == "" {
			continue
		}
		assets = append(assets, upstreamReleaseAsset{
			Name:        a.Name,
			DownloadURL: a.BrowserDownloadURL,
			SizeBytes:   a.Size,
			OSType:      osT,
			Arch:        arch,
		})
	}
	assetsRaw, _ := json.Marshal(assets)
	comp := strings.TrimPrefix(repoSlug, "whysignage-")
	notes := strings.TrimSpace(gh.Body)
	if len(notes) > 1200 {
		notes = notes[:1200]
	}
	return &db.UpstreamReleaseCache{
		Component:      comp,
		LatestVersion:  strings.TrimPrefix(strings.TrimSpace(gh.TagName), "v"),
		ReleaseURL:     gh.HTMLURL,
		PublishedAtUTC: gh.PublishedAt,
		ReleaseNotes:   notes,
		MinCoreVersion: metaMinCore,
		IsUrgent:       isUrgent,
		AssetsJSON:     assetsRaw,
		CheckedAtUTC:   s.nowSmartUTC().Format(time.RFC3339),
	}, nil
}

func (s *Server) fetchAndVerifyRemotePluginRegistry(ctx context.Context) (*plugin.RegistryDocument, *plugin.SignedRegistryEnvelope, bool, error) {
	regURL := s.resolvedPluginRegistryURL()
	if err := netguard.ValidateURL(regURL, netguard.AllowPrivateURLs()); err != nil {
		return nil, nil, false, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, regURL, nil)
	if err != nil {
		return nil, nil, false, err
	}
	req.Header.Set("User-Agent", "WhySignage-Core/"+version.Normalized())
	client := netguard.NewHTTPClient(15*time.Second, netguard.AllowPrivateURLs())
	resp, err := client.Do(req)
	if err != nil {
		return nil, nil, false, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, nil, false, fmt.Errorf("plugin registry returned %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, nil, false, err
	}
	var env plugin.SignedRegistryEnvelope
	if err := json.Unmarshal(raw, &env); err != nil || env.RegistryBytesB64 == "" {
		return nil, nil, false, errors.New("invalid signed plugin registry envelope")
	}

	bundle, trustedOfficial, err := registryPublisherFor(regURL, &env)
	if err != nil {
		return nil, nil, false, err
	}
	var doc *plugin.RegistryDocument
	if trustedOfficial {
		doc, err = verifyPinnedRegistry(env, bundle)
	} else if env.EnvelopeV2 != nil && env.PublisherBundle != nil {
		// Metadata from a custom unpinned registry remains explicitly untrusted.
		doc, err = plugin.VerifySignedRegistryHybrid(env, *env.PublisherBundle, pqc.VerifyOptions{
			MinCryptoProfile: pqc.ProfileHybridV2, SkipReplayCheck: true,
		})
	} else {
		pubBytes, decErr := wscrypto.DecodeBase64(strings.TrimSpace(env.PublisherPublicKey))
		if decErr != nil || len(pubBytes) != ed25519.PublicKeySize {
			return nil, nil, false, errors.New("invalid registry Ed25519 public key")
		}
		doc, err = plugin.VerifySignedRegistry(env, ed25519.PublicKey(pubBytes))
	}
	if err != nil {
		return nil, nil, false, err
	}
	return doc, &env, trustedOfficial, nil
}

func (s *Server) buildSystemUpdatesPayload(ctx context.Context, workspaceID string) map[string]any {
	cached, _ := s.repo.ListUpstreamReleaseCache(ctx)
	byComp := make(map[string]db.UpstreamReleaseCache, len(cached))
	for _, c := range cached {
		byComp[c.Component] = c
	}
	coreCur := version.Normalized()
	devices, _ := s.repo.ListDevices(ctx, workspaceID)
	otaRels, _ := s.repo.ListOTAReleases(ctx, workspaceID)

	latestImportedPlayer := ""
	latestImportedWeb := ""
	for _, rel := range otaRels {
		osN := normalizeOTAOS(rel.OSType)
		if osN == "web" || osN == "tizen" || osN == "webos" {
			if latestImportedWeb == "" || compareSemverStrings(rel.Version, latestImportedWeb) > 0 {
				latestImportedWeb = rel.Version
			}
		} else {
			if latestImportedPlayer == "" || compareSemverStrings(rel.Version, latestImportedPlayer) > 0 {
				latestImportedPlayer = rel.Version
			}
		}
	}
	for _, d := range devices {
		if strings.TrimSpace(d.AppVersion) == "" {
			continue
		}
		osN := normalizeOTAOS(d.OSType)
		if osN == "web" || osN == "tizen" || osN == "webos" {
			if latestImportedWeb == "" || compareSemverStrings(d.AppVersion, latestImportedWeb) > 0 {
				latestImportedWeb = d.AppVersion
			}
		} else if latestImportedPlayer == "" {
			latestImportedPlayer = d.AppVersion
		}
	}

	makeComp := func(comp, currentVer string) map[string]any {
		c, ok := byComp[comp]
		avail := ok && c.LatestVersion != "" && (currentVer == "" || compareSemverStrings(c.LatestVersion, currentVer) > 0)
		var assets any = []any{}
		if ok && len(c.AssetsJSON) > 0 {
			_ = json.Unmarshal(c.AssetsJSON, &assets)
		}
		compatWithCore := true
		if c.MinCoreVersion != "" && compareSemverStrings(coreCur, c.MinCoreVersion) < 0 {
			compatWithCore = false
		}
		return map[string]any{
			"component":            comp,
			"current_version":      currentVer,
			"latest_version":       c.LatestVersion,
			"update_available":     avail,
			"min_core_version":     c.MinCoreVersion,
			"compatible_with_core": compatWithCore,
			"is_urgent":            c.IsUrgent,
			"release_url":          c.ReleaseURL,
			"published_at_utc":     c.PublishedAtUTC,
			"release_notes":        c.ReleaseNotes,
			"assets":               assets,
			"checked_at_utc":       c.CheckedAtUTC,
		}
	}

	return map[string]any{
		"core_version": coreCur,
		"components": []map[string]any{
			makeComp("core", coreCur),
			makeComp("player", latestImportedPlayer),
			makeComp("web-player", latestImportedWeb),
			makeComp("plugin-registry", ""),
		},
	}
}

func (s *Server) handleGetSystemUpdates(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	writeJSON(w, http.StatusOK, s.buildSystemUpdatesPayload(r.Context(), claims.WorkspaceID))
}

func (s *Server) handleCheckSystemUpdates(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	errorsMap := map[string]string{}
	for _, repoSlug := range []string{"whysignage-core", "whysignage-player", "whysignage-web-player"} {
		rec, err := s.fetchGithubLatestRelease(r.Context(), repoSlug)
		if err != nil {
			errorsMap[repoSlug] = err.Error()
			continue
		}
		_ = s.repo.UpsertUpstreamReleaseCache(r.Context(), rec)
	}
	if doc, _, _, err := s.fetchAndVerifyRemotePluginRegistry(r.Context()); err == nil && doc != nil {
		rawPlugins, _ := json.Marshal(doc.Plugins)
		anyUrgentPlugin := false
		for _, p := range doc.Plugins {
			if detectReleaseUrgency(p.Name, p.Changelog, p.Urgent) {
				anyUrgentPlugin = true
				break
			}
		}
		_ = s.repo.UpsertUpstreamReleaseCache(r.Context(), &db.UpstreamReleaseCache{
			Component:      "plugin-registry",
			LatestVersion:  fmt.Sprintf("%d plugins", len(doc.Plugins)),
			ReleaseURL:     s.resolvedPluginRegistryURL(),
			PublishedAtUTC: doc.GeneratedAtUTC,
			ReleaseNotes:   fmt.Sprintf("Signed Plugin Registry v%d (%d official plugins)", doc.Version, len(doc.Plugins)),
			IsUrgent:       anyUrgentPlugin,
			AssetsJSON:     rawPlugins,
			CheckedAtUTC:   s.nowSmartUTC().Format(time.RFC3339),
		})
	} else if err != nil {
		errorsMap["plugin-registry"] = err.Error()
	}

	alertsSent, _ := s.maybeDispatchUrgentUpdateAlerts(r.Context(), claims.WorkspaceID)
	payload := s.buildSystemUpdatesPayload(r.Context(), claims.WorkspaceID)
	payload["errors"] = errorsMap
	payload["alerts_sent"] = alertsSent
	writeJSON(w, http.StatusOK, payload)
}

func (s *Server) handleSyncRemotePluginRegistry(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	doc, env, trustedOfficial, err := s.fetchAndVerifyRemotePluginRegistry(r.Context())
	if err != nil {
		writeError(w, http.StatusBadGateway, "failed syncing signed plugin registry: "+err.Error())
		return
	}
	installed, _ := s.repo.ListInstalledPlugins(r.Context(), claims.WorkspaceID)
	instByID := make(map[string]db.InstalledPlugin, len(installed))
	for _, p := range installed {
		instByID[p.ID] = p
	}
	curCore := version.Normalized()
	updatesAvailable := make([]map[string]any, 0)
	anyUrgentPlugin := false
	enrichedPlugins := make([]map[string]any, 0, len(doc.Plugins))
	for _, entry := range doc.Plugins {
		minV := strings.TrimSpace(entry.MinCoreVersion)
		if minV == "" {
			minV = strings.TrimSpace(entry.Manifest.MinCoreVersion)
		}
		compat := plugin.CheckCoreCompatibility(minV, curCore) == nil
		urg := detectReleaseUrgency(entry.Name, entry.Changelog, entry.Urgent || entry.Manifest.Urgent)
		if urg {
			anyUrgentPlugin = true
		}
		rawEntry, _ := json.Marshal(entry)
		var m map[string]any
		_ = json.Unmarshal(rawEntry, &m)
		m["min_core_version"] = minV
		m["compatible_with_core"] = compat
		m["urgent"] = urg
		enrichedPlugins = append(enrichedPlugins, m)
		if cur, ok := instByID[entry.ID]; ok && compareSemverStrings(entry.Version, cur.Version) > 0 {
			updatesAvailable = append(updatesAvailable, map[string]any{
				"plugin_id":            entry.ID,
				"name":                 entry.Name,
				"current_version":      cur.Version,
				"latest_version":       entry.Version,
				"min_core_version":     minV,
				"compatible_with_core": compat,
				"urgent":               urg,
				"download_url":         entry.DownloadURL,
				"zip_sha256":           entry.ZipSHA256,
				"changelog":            entry.Changelog,
			})
		}
	}
	rawPlugins, _ := json.Marshal(doc.Plugins)
	_ = s.repo.UpsertUpstreamReleaseCache(r.Context(), &db.UpstreamReleaseCache{
		Component:      "plugin-registry",
		LatestVersion:  fmt.Sprintf("%d plugins", len(doc.Plugins)),
		ReleaseURL:     s.resolvedPluginRegistryURL(),
		PublishedAtUTC: doc.GeneratedAtUTC,
		ReleaseNotes:   fmt.Sprintf("Signed Plugin Registry v%d", doc.Version),
		IsUrgent:       anyUrgentPlugin,
		AssetsJSON:     rawPlugins,
		CheckedAtUTC:   s.nowSmartUTC().Format(time.RFC3339),
	})
	_, _ = s.maybeDispatchUrgentUpdateAlerts(r.Context(), claims.WorkspaceID)
	writeJSON(w, http.StatusOK, map[string]any{
		"version":           doc.Version,
		"generated_at_utc":  doc.GeneratedAtUTC,
		"trusted_official":  trustedOfficial,
		"core_version":      curCore,
		"plugins":           enrichedPlugins,
		"signed_registry":   env,
		"updates_available": updatesAvailable,
	})
}

func (s *Server) handleImportUpstreamOTA(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	var req struct {
		DownloadURL    string `json:"download_url"`
		Version        string `json:"version"`
		Channel        string `json:"channel"`
		OSType         string `json:"os_type"`
		Arch           string `json:"arch"`
		MinCoreVersion string `json:"min_core_version"`
		Urgent         bool   `json:"urgent"`
		ExpectedSHA256 string `json:"expected_sha256"`
		ReleaseNotes   string `json:"release_notes"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	dlURL := strings.TrimSpace(req.DownloadURL)
	if err := netguard.ValidateURL(dlURL, netguard.AllowPrivateURLs()); err != nil {
		writeError(w, http.StatusBadRequest, "invalid or blocked download_url: "+err.Error())
		return
	}
	if strings.TrimSpace(req.Version) == "" || strings.TrimSpace(req.OSType) == "" {
		writeError(w, http.StatusBadRequest, "version and os_type are required")
		return
	}
	minCoreVer := strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(req.MinCoreVersion), "v"), "V")
	if minCoreVer == "" {
		minCoreVer = extractMinCoreVersionFromNotes(req.ReleaseNotes)
	}
	if minCoreVer == "" {
		// Fall back to cached upstream release metadata if available
		normOS := normalizeOTAOS(req.OSType)
		compKey := "player"
		if normOS == "web" || normOS == "tizen" || normOS == "webos" {
			compKey = "web-player"
		}
		if cached, cErr := s.repo.ListUpstreamReleaseCache(r.Context()); cErr == nil {
			for _, c := range cached {
				if c.Component == compKey && c.MinCoreVersion != "" {
					minCoreVer = c.MinCoreVersion
					break
				}
			}
		}
	}
	if minCoreVer != "" {
		if !v253SemverRe.MatchString(minCoreVer) {
			writeError(w, http.StatusBadRequest, "invalid min_core_version semver")
			return
		}
		if compareSemverStrings(version.Normalized(), minCoreVer) < 0 {
			writeCoreVersionIncompatibleError(w, minCoreVer)
			return
		}
	}
	urgentFlag := detectReleaseUrgency("", req.ReleaseNotes, req.Urgent)
	channel := strings.ToLower(strings.TrimSpace(req.Channel))
	if channel == "" {
		channel = "stable"
	}
	arch := strings.TrimSpace(req.Arch)
	if arch == "" {
		arch = "amd64"
	}

	httpReq, err := http.NewRequestWithContext(r.Context(), http.MethodGet, dlURL, nil)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	resp, err := netguard.NewHTTPClient(60*time.Second, netguard.AllowPrivateURLs()).Do(httpReq)
	if err != nil {
		writeError(w, http.StatusBadGateway, "failed downloading upstream OTA asset: "+err.Error())
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		writeError(w, http.StatusBadGateway, fmt.Sprintf("upstream asset returned HTTP %d", resp.StatusCode))
		return
	}
	blobMeta, err := s.cas.Put(r.Context(), io.LimitReader(resp.Body, 512<<20))
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if exp := strings.ToLower(strings.TrimSpace(req.ExpectedSHA256)); exp != "" && !strings.EqualFold(blobMeta.SHA256, exp) {
		writeError(w, http.StatusUnprocessableEntity, "upstream OTA binary sha256 mismatch")
		return
	}

	wsModel, err := s.repo.GetWorkspaceByID(r.Context(), claims.WorkspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	relID := "ota-" + blobMeta.SHA256[:8] + "-" + uuid.NewString()[:4]
	otaMan := protocol.OTAReleaseManifest{
		ReleaseID:      relID,
		Channel:        channel,
		Version:        strings.TrimPrefix(strings.TrimSpace(req.Version), "v"),
		OSType:         normalizeOTAOS(req.OSType),
		Arch:           arch,
		BinarySHA256:   blobMeta.SHA256,
		SizeBytes:      blobMeta.SizeBytes,
		DownloadPath:   "/api/v1/device/blobs/" + blobMeta.SHA256,
		MinCoreVersion: minCoreVer,
		Urgent:         urgentFlag,
		ReleaseNotes:   strings.TrimSpace(req.ReleaseNotes),
	}
	var env protocol.SignedOTAEnvelope
	if kp, keyID, kErr := s.repo.EnsureWorkspaceHybridKeys(r.Context(), wsModel, s.kek); kErr == nil {
		seq, _ := s.repo.NextWorkspaceEnvelopeSeq(r.Context(), wsModel.ID)
		env, err = protocol.SignOTAManifestHybrid(otaMan, kp, keyID, seq, parseKeyRotationCert(wsModel.KeyRotationCertJSON))
	} else {
		privBytes, _ := wscrypto.DecodeBase64(wsModel.ServerPrivEd25519)
		env, err = protocol.SignOTAManifest(otaMan, ed25519.PrivateKey(privBytes))
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	rel := &db.OTARelease{
		ID:             relID,
		WorkspaceID:    claims.WorkspaceID,
		Channel:        otaMan.Channel,
		Version:        otaMan.Version,
		OSType:         otaMan.OSType,
		Arch:           otaMan.Arch,
		BinarySHA256:   blobMeta.SHA256,
		SizeBytes:      blobMeta.SizeBytes,
		MinCoreVersion: minCoreVer,
		IsUrgent:       urgentFlag,
		ReleaseNotes:   otaMan.ReleaseNotes,
		SignatureB64:   env.SignatureB64,
	}
	if err := s.repo.CreateOTARelease(r.Context(), rel); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if rel.IsUrgent {
		_, _ = s.maybeDispatchUrgentUpdateAlerts(r.Context(), claims.WorkspaceID)
	}
	_ = s.repo.AddAuditLog(r.Context(), &db.AuditLog{
		WorkspaceID: claims.WorkspaceID,
		ActorID:     claims.UserID,
		Action:      "OTA_UPSTREAM_IMPORTED",
		TargetType:  "ota_release",
		TargetID:    rel.ID,
		DetailsJSON: fmt.Sprintf(`{"version":%q,"os_type":%q,"arch":%q,"sha256":%q}`, rel.Version, rel.OSType, rel.Arch, rel.BinarySHA256),
	})
	writeJSON(w, http.StatusCreated, rel)
}

// runSmartUpdatesTick advances active OTA rollouts and staged plugin updates once soak intervals
// or maintenance windows open.
func (s *Server) runSmartUpdatesTick(ctx context.Context, workspaceID string, now time.Time) int {
	processed := 0
	if rollouts, err := s.repo.ListOTARollouts(ctx, workspaceID); err == nil {
		for _, ro := range rollouts {
			if ro.Status == "running" || ro.Status == "scheduled" {
				s.evaluateRolloutProgress(ctx, workspaceID, ro.ID, now)
				processed++
			}
		}
	}
	if stagedPlugins, err := s.repo.ListStagedPluginUpdates(ctx, workspaceID); err == nil {
		for i := range stagedPlugins {
			upd := &stagedPlugins[i]
			if upd.Status == "staged" && strings.TrimSpace(upd.ScheduledStartUTC) != "" {
				if schedT, pErr := time.Parse(time.RFC3339, strings.TrimSpace(upd.ScheduledStartUTC)); pErr == nil && !now.Before(schedT) {
					upd.Status = "running"
					upd.WaveStartedAtUTC = now.Format(time.RFC3339)
					_ = s.repo.UpdateStagedPluginUpdate(ctx, upd)
					processed++
				}
			}
			if upd.Status != "running" {
				continue
			}
			soakDur := time.Duration(upd.SoakMinutes) * time.Minute
			if startedAt, pErr := time.Parse(time.RFC3339, strings.TrimSpace(upd.WaveStartedAtUTC)); pErr == nil && now.Sub(startedAt) >= soakDur {
				if upd.CurrentWaveIndex+1 < len(upd.WavesPct) {
					upd.CurrentWaveIndex++
					upd.WaveStartedAtUTC = now.Format(time.RFC3339)
					_ = s.repo.UpdateStagedPluginUpdate(ctx, upd)
					processed++
				} else if !upd.RespectMaintenanceWindow {
					if _, pErr := s.promoteStagedPluginUpdate(ctx, upd, "system"); pErr == nil {
						processed++
					}
				}
			}
		}
	}
	return processed
}
