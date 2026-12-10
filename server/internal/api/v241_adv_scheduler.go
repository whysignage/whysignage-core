package api

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/whysignage/whysignage-core/pkg/protocol"
)

func dueByLastSync(lastISO string, interval time.Duration, now time.Time) bool {
	if strings.TrimSpace(lastISO) == "" {
		return true
	}
	parsed, err := time.Parse(time.RFC3339, lastISO)
	if err != nil {
		return true
	}
	return now.Sub(parsed) >= interval
}

// RunAdvancedSuiteBackgroundTick runs periodic background polling and scheduled automation across
// transit-departures, smart-web-clipper, internal-comms-bridge, eco-power-cec, and smart-hours-duty.
func (s *Server) RunAdvancedSuiteBackgroundTick(ctx context.Context) int {
	workspaces, err := s.repo.ListWorkspaces(ctx)
	if err != nil {
		return 0
	}
	now := time.Now().UTC()
	processed := 0

	for _, ws := range workspaces {
		if ctx.Err() != nil {
			break
		}

		// 1. Transit Departures periodic auto-sync
		if boards, err := s.repo.ListAdvTransitBoards(ctx, ws.ID); err == nil {
			for i := range boards {
				b := &boards[i]
				if (strings.TrimSpace(b.GTFSStaticURL) != "" || strings.TrimSpace(b.GTFSRTURL) != "") &&
					dueByLastSync(b.LastSyncedAt, 55*time.Second, now) {
					if s.syncSingleTransitBoard(ctx, b, now) == nil {
						processed++
					}
				}
			}
		}

		// 2. Smart Web Clipper periodic capture respecting RefreshIntervalMin
		if clippers, err := s.repo.ListAdvWebClippers(ctx, ws.ID); err == nil {
			for i := range clippers {
				c := &clippers[i]
				interval := time.Duration(c.RefreshIntervalMin) * time.Minute
				if interval <= 0 {
					interval = 15 * time.Minute
				}
				if strings.TrimSpace(c.TargetURL) != "" && dueByLastSync(c.SnapshotAt, interval, now) {
					if updated, _, cErr := s.captureSingleWebClipper(ctx, c); cErr == nil && updated {
						processed++
					}
				}
			}
		}

		// 3. Internal Comms Bridge periodic polling (Slack/Teams Graph/SharePoint/RSS) with deduplication
		if bridges, err := s.repo.ListAdvCommsBridges(ctx, ws.ID); err == nil {
			for i := range bridges {
				b := &bridges[i]
				if strings.TrimSpace(b.FeedURL) != "" && dueByLastSync(b.LastSyncedAt, 2*time.Minute, now) {
					if ingested, sErr := s.syncSingleCommsBridge(ctx, b); sErr == nil {
						processed += ingested + 1
					}
				}
			}
		}

		// 4. Eco-Power CEC scheduled ON/OFF and astronomical NOAA sunset dimming
		if ecos, err := s.repo.ListAdvEcoPowerConfigs(ctx, ws.ID); err == nil {
			for i := range ecos {
				cfg := &ecos[i]
				if !cfg.Enabled {
					continue
				}
				action, bright, reason := evaluateEcoPowerDesiredState(cfg, now)
				stateSig := fmt.Sprintf("%s:%d", action, bright)

				s.advSchedMu.Lock()
				prevSig := s.ecoPowerLastState[cfg.ID]
				changed := prevSig != stateSig
				if changed {
					s.ecoPowerLastState[cfg.ID] = stateSig
				}
				s.advSchedMu.Unlock()

				if changed {
					protoUsed := cfg.Protocol
					if protoUsed == "" || protoUsed == "auto" {
						protoUsed = "hdmi_cec"
					}
					fallback := false
					if cfg.DeviceID != "" && cfg.DeviceID != "*" {
						if dev, dErr := s.repo.GetDevice(ctx, cfg.DeviceID); dErr == nil && dev != nil && dev.WorkspaceID == ws.ID {
							env := protocol.DefaultCapabilitiesForPlatform(dev.OSType)
							if dev.DeviceCapabilities != nil {
								env = *dev.DeviceCapabilities
							}
							if ((action == "power_off" || action == "power_on") && !env.Capabilities.HDMICEC) ||
								(action == "dim" && !env.Capabilities.DDCCI) {
								protoUsed = "blackout_fallback"
								fallback = true
							}
						}
					}
					if s.hub != nil {
						s.hub.BroadcastWorkspace(ws.ID, "power_control", map[string]any{
							"config_id":      cfg.ID,
							"device_id":      cfg.DeviceID,
							"action":         action,
							"protocol":       protoUsed,
							"brightness_pct": bright,
							"fallback":       fallback,
							"reason":         reason,
							"scheduled":      true,
						})
					}
					processed++
				}
			}
		}

		// 5. Smart Hours & Duty Roster automatic Open/Closed playlist switching
		if hoursCfgs, err := s.repo.ListAdvHoursDutyConfigs(ctx, ws.ID); err == nil {
			for i := range hoursCfgs {
				hc := &hoursCfgs[i]
				if hc.OpenPlaylistID == "" || hc.ClosedPlaylistID == "" {
					continue
				}
				isOpen, _, _, reason, _ := evaluateVenueOpenState(hc, now)
				desiredPlaylist := hc.OpenPlaylistID
				if !isOpen {
					desiredPlaylist = hc.ClosedPlaylistID
				}
				s.advSchedMu.Lock()
				prevPlaylist := s.hoursDutyLastPlaylist[hc.ID]
				changed := prevPlaylist != desiredPlaylist
				if changed {
					s.hoursDutyLastPlaylist[hc.ID] = desiredPlaylist
				}
				s.advSchedMu.Unlock()

				if changed && s.hub != nil {
					s.hub.BroadcastWorkspace(ws.ID, "playlist_switch", map[string]any{
						"hours_slug":  hc.Slug,
						"playlist_id": desiredPlaylist,
						"is_open":     isOpen,
						"reason":      reason,
					})
					s.hub.BroadcastWorkspace(ws.ID, "manifest_updated", map[string]any{
						"reason":      "hours_duty_switch",
						"hours_slug":  hc.Slug,
						"playlist_id": desiredPlaylist,
					})
					processed++
				}
			}
		}

		// 6. Programmatic DOOH VAST + creative media pre-download into CAS
		if doohCfgs, err := s.repo.ListAdvDOOHVastConfigs(ctx, ws.ID); err == nil {
			for i := range doohCfgs {
				dc := &doohCfgs[i]
				if !dc.Enabled || strings.TrimSpace(dc.VastTagURL) == "" {
					continue
				}
				needsMedia := dc.CachedCreative == nil || (!dc.CachedCreative.Blocked && dc.CachedCreative.CachedMediaSHA256 == "")
				if needsMedia || dueByLastSync(dc.LastFetchedAt, 5*time.Minute, now) {
					if _, _, fErr := s.fetchAndCacheDOOHVast(ctx, dc, ""); fErr == nil {
						processed++
					}
				}
			}
		}
		// 7. Smart Updates: progressive OTA rollout advancement & staged plugin promotions
		processed += s.runSmartUpdatesTick(ctx, ws.ID, s.nowSmartUTC())
	}

	return processed
}
