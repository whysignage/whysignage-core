package workers

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/whysignage/whysignage-core/pkg/databound"
	"github.com/whysignage/whysignage-core/pkg/mqttclient"
	"github.com/whysignage/whysignage-core/pkg/protocol"
	"github.com/whysignage/whysignage-core/server/internal/db"
	"github.com/whysignage/whysignage-core/server/internal/integrations"
	"github.com/whysignage/whysignage-core/server/internal/notify"
	"github.com/whysignage/whysignage-core/server/internal/triggers"
	"github.com/whysignage/whysignage-core/server/internal/ws"
)

// Scheduler runs background DataBound polling, trigger feed polling, offline watchdog, and MQTT listeners.
type Scheduler struct {
	repo             *db.Repository
	hub              *ws.Hub
	notifier         *notify.Dispatcher
	offlineThreshold time.Duration
	mu               sync.Mutex
	alertedOffline   map[string]bool
	logger           *slog.Logger
}

// NewScheduler constructs a background Scheduler.
func NewScheduler(repo *db.Repository, hub *ws.Hub, logger *slog.Logger) *Scheduler {
	if logger == nil {
		logger = slog.Default()
	}
	thresh := 3 * time.Minute
	if raw := strings.TrimSpace(os.Getenv("OFFLINE_ALERT_THRESHOLD_SEC")); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil && v >= 10 {
			thresh = time.Duration(v) * time.Second
		}
	}
	return &Scheduler{
		repo:             repo,
		hub:              hub,
		offlineThreshold: thresh,
		alertedOffline:   make(map[string]bool),
		logger:           logger,
	}
}

// SetNotifier attaches a multi-channel notification dispatcher to the background scheduler.
func (s *Scheduler) SetNotifier(n *notify.Dispatcher) {
	s.notifier = n
}

// SetOfflineThreshold overrides the offline alert threshold duration (useful in tests).
func (s *Scheduler) SetOfflineThreshold(d time.Duration) {
	if d > 0 {
		s.offlineThreshold = d
	}
}

// Start launches background polling and MQTT listener goroutines until ctx is cancelled.
func (s *Scheduler) Start(ctx context.Context) {
	pollSec := 60
	if raw := strings.TrimSpace(os.Getenv("DATABOUND_POLL_SEC")); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil && v >= 5 {
			pollSec = v
		}
	}

	go func() {
		ticker := time.NewTicker(time.Duration(pollSec) * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				s.SyncDataBoundAll(ctx)
				s.SyncIntegrationsAll(ctx)
				s.SyncTriggerFeedsAll(ctx)
				s.CheckOfflineDevicesAll(ctx)
			}
		}
	}()

	if broker := strings.TrimSpace(os.Getenv("MQTT_BROKER_ADDR")); broker != "" {
		user := os.Getenv("MQTT_USER")
		pass := os.Getenv("MQTT_PASS")
		topic := os.Getenv("MQTT_TRIGGER_TOPIC")
		if topic == "" {
			topic = "whysignage/triggers/#"
		}
		go s.RunMQTTTriggerLoop(ctx, broker, user, pass, topic)
	}
}

// SyncDataBoundAll refreshes every DataBound source across all tenant workspaces.
func (s *Scheduler) SyncDataBoundAll(ctx context.Context) int {
	tenants, err := s.repo.ListTenantWorkspaces(ctx)
	if err != nil {
		return 0
	}
	synced := 0
	for _, t := range tenants {
		sources, err := s.repo.ListDataBoundSources(ctx, t.ID)
		if err != nil {
			continue
		}
		for _, src := range sources {
			if strings.EqualFold(strings.TrimSpace(src.Kind), "manual") || strings.TrimSpace(src.URL) == "" {
				continue
			}
			rows, fetchErr := databound.FetchAndParse(ctx, nil, databound.SourceSpec{
				Kind:     src.Kind,
				URL:      src.URL,
				RootPath: src.RootPath,
				Headers:  src.Headers,
			})
			if fetchErr != nil {
				_ = s.repo.UpdateDataBoundCache(ctx, src.ID, src.CachedRowsJSON, fetchErr.Error())
				continue
			}
			raw, _ := json.Marshal(rows)
			_ = s.repo.UpdateDataBoundCache(ctx, src.ID, string(raw), "")
			if string(raw) != src.CachedRowsJSON {
				s.notifyDevices(ctx, t.ID, nil, map[string]string{"databound_source_id": src.ID})
				if s.hub != nil {
					s.hub.BroadcastWorkspace(t.ID, "databound_updated", map[string]any{
						"source_id": src.ID,
						"count":     len(rows),
					})
				}
			}
			synced++
		}
	}
	return synced
}

// SyncIntegrationsAll periodically refreshes WordPress and CalDAV integrations that have a linked "Sync: <name>" DataBound source.
func (s *Scheduler) SyncIntegrationsAll(ctx context.Context) int {
	tenants, err := s.repo.ListTenantWorkspaces(ctx)
	if err != nil {
		return 0
	}
	synced := 0
	for _, t := range tenants {
		list, err := s.repo.ListIntegrations(ctx, t.ID)
		if err != nil || len(list) == 0 {
			continue
		}
		sources, err := s.repo.ListDataBoundSources(ctx, t.ID)
		if err != nil || len(sources) == 0 {
			continue
		}
		sourceByName := make(map[string]db.DataBoundSourceRecord, len(sources))
		for _, src := range sources {
			sourceByName[src.Name] = src
		}
		strCfg := func(cfg map[string]any, k string) string {
			if v, ok := cfg[k].(string); ok {
				return v
			}
			return ""
		}

		for _, rec := range list {
			if !rec.Enabled {
				continue
			}
			linked, hasLinked := sourceByName["Sync: "+rec.Name]
			if !hasLinked {
				continue
			}
			var rows []map[string]any
			var syncErr error
			switch strings.ToLower(strings.TrimSpace(rec.Kind)) {
			case "wordpress":
				posts, fetchErr := integrations.FetchWordPressPosts(ctx, nil, rec.BaseURL, 20)
				syncErr = fetchErr
				for _, p := range posts {
					rows = append(rows, map[string]any{
						"title":   p.Title,
						"excerpt": p.Excerpt,
						"date":    p.Date,
						"link":    p.Link,
					})
				}
			case "caldav":
				events, fetchErr := integrations.FetchCalDAVEvents(ctx, nil, rec.BaseURL, strCfg(rec.Config, "username"), strCfg(rec.Config, "password"))
				syncErr = fetchErr
				for _, ev := range events {
					rows = append(rows, map[string]any{
						"summary":  ev.Summary,
						"start":    ev.Start,
						"end":      ev.End,
						"location": ev.Location,
					})
				}
			default:
				continue
			}

			if syncErr != nil {
				_ = s.repo.UpdateIntegrationSyncStatus(ctx, rec.ID, "error", syncErr.Error())
				continue
			}
			if rows == nil {
				rows = []map[string]any{}
			}
			rowsRaw, _ := json.Marshal(rows)
			_ = s.repo.UpdateIntegrationSyncStatus(ctx, rec.ID, "ok", "")
			if err := s.repo.UpdateDataBoundCache(ctx, linked.ID, string(rowsRaw), ""); err == nil {
				if string(rowsRaw) != linked.CachedRowsJSON {
					s.notifyDevices(ctx, t.ID, nil, map[string]string{"databound_source_id": linked.ID})
					if s.hub != nil {
						s.hub.BroadcastWorkspace(t.ID, "databound_updated", map[string]any{
							"source_id": linked.ID,
							"count":     len(rows),
						})
					}
				}
				synced++
			}
		}
	}
	return synced
}

// ProcessMQTTMessage evaluates incoming topic/payload against enabled MQTT TriggerRules and activates Priority 2 overrides.
func (s *Scheduler) ProcessMQTTMessage(ctx context.Context, topic string, payload []byte) int {
	tenants, err := s.repo.ListTenantWorkspaces(ctx)
	if err != nil {
		return 0
	}
	fired := 0
	bodyStr := strings.TrimSpace(string(payload))
	for _, t := range tenants {
		rules, err := s.repo.ListTriggerRules(ctx, t.ID)
		if err != nil {
			continue
		}
		for _, rule := range rules {
			if !rule.Enabled || !strings.EqualFold(rule.SourceType, "mqtt") {
				continue
			}
			if rule.Name != topic && rule.URL != topic && !strings.Contains(bodyStr, rule.Name) {
				continue
			}
			now := time.Now().UTC()
			ov := &db.ZoneOverride{
				WorkspaceID:     rule.WorkspaceID,
				Name:            "MQTT: " + rule.Name,
				ZoneID:          rule.ZoneID,
				TargetDeviceIDs: rule.TargetDeviceIDs,
				MediaID:         rule.MediaID,
				MediaType:       rule.MediaType,
				URL:             rule.URL,
				StartTimeUTC:    now.Format(time.RFC3339),
				EndTimeUTC:      now.Add(time.Duration(rule.DurationSec) * time.Second).Format(time.RFC3339),
				Priority:        protocol.PriorityTrigger,
				Enabled:         true,
			}
			if err := s.repo.SaveZoneOverride(ctx, ov); err == nil {
				fired++
				s.notifyDevices(ctx, rule.WorkspaceID, rule.TargetDeviceIDs, map[string]string{"trigger_id": rule.ID, "override_id": ov.ID})
				if s.hub != nil {
					s.hub.BroadcastWorkspace(rule.WorkspaceID, "trigger_fired", map[string]any{"rule_id": rule.ID, "source": "mqtt", "topic": topic})
				}
			}
		}
	}
	return fired
}

// SyncTriggerFeedsAll polls enabled iCal/CalDAV and OASIS CAP trigger feeds across workspaces.
func (s *Scheduler) SyncTriggerFeedsAll(ctx context.Context) int {
	tenants, err := s.repo.ListTenantWorkspaces(ctx)
	if err != nil {
		return 0
	}
	now := time.Now().UTC()
	client := &http.Client{Timeout: 10 * time.Second}
	fired := 0

	for _, t := range tenants {
		rules, err := s.repo.ListTriggerRules(ctx, t.ID)
		if err != nil {
			continue
		}
		existingOvs, _ := s.repo.ListZoneOverrides(ctx, t.ID)
		activeByName := make(map[string]bool, len(existingOvs))
		for _, ov := range existingOvs {
			if ov.Enabled {
				activeByName[ov.Name] = true
			}
		}

		for _, rule := range rules {
			if !rule.Enabled || strings.TrimSpace(rule.URL) == "" {
				continue
			}
			srcType := strings.ToLower(strings.TrimSpace(rule.SourceType))
			switch srcType {
			case "ical", "caldav":
				events, err := integrations.FetchCalDAVEvents(ctx, client, rule.URL, "", "")
				if err != nil {
					continue
				}
				for _, ev := range events {
					start, okStart := parseICalTime(ev.Start)
					end, okEnd := parseICalTime(ev.End)
					if !okStart || !okEnd || now.Before(start) || !now.Before(end) {
						continue
					}
					ovName := "CalDAV: " + rule.Name + ":" + ev.Summary
					if activeByName[ovName] {
						continue
					}
					ov := &db.ZoneOverride{
						WorkspaceID:     rule.WorkspaceID,
						Name:            ovName,
						ZoneID:          rule.ZoneID,
						TargetDeviceIDs: rule.TargetDeviceIDs,
						MediaID:         rule.MediaID,
						MediaType:       rule.MediaType,
						URL:             rule.URL,
						StartTimeUTC:    start.Format(time.RFC3339),
						EndTimeUTC:      end.Format(time.RFC3339),
						Priority:        protocol.PriorityTrigger,
						Enabled:         true,
					}
					if err := s.repo.SaveZoneOverride(ctx, ov); err == nil {
						activeByName[ovName] = true
						fired++
						s.notifyDevices(ctx, rule.WorkspaceID, rule.TargetDeviceIDs, map[string]string{"trigger_id": rule.ID, "override_id": ov.ID})
						if s.hub != nil {
							s.hub.BroadcastWorkspace(rule.WorkspaceID, "trigger_fired", map[string]any{"rule_id": rule.ID, "source": srcType, "summary": ev.Summary})
						}
					}
				}
			case "cap":
				req, err := http.NewRequestWithContext(ctx, http.MethodGet, rule.URL, nil)
				if err != nil {
					continue
				}
				resp, err := client.Do(req)
				if err != nil {
					continue
				}
				body, readErr := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
				_ = resp.Body.Close()
				if readErr != nil || resp.StatusCode != http.StatusOK {
					continue
				}
				alert, err := triggers.ParseCAP(body)
				if err != nil || !alert.IsEmergency() {
					continue
				}
				ovName := "CAP: " + alert.Identifier
				if activeByName[ovName] {
					continue
				}
				durSec := rule.DurationSec
				if durSec <= 0 {
					durSec = 300
				}
				ov := &db.ZoneOverride{
					WorkspaceID:     rule.WorkspaceID,
					Name:            ovName,
					ZoneID:          rule.ZoneID,
					TargetDeviceIDs: rule.TargetDeviceIDs,
					MediaID:         rule.MediaID,
					MediaType:       rule.MediaType,
					URL:             rule.URL,
					StartTimeUTC:    now.Format(time.RFC3339),
					EndTimeUTC:      now.Add(time.Duration(durSec) * time.Second).Format(time.RFC3339),
					Priority:        protocol.PriorityEmergency,
					Enabled:         true,
				}
				if err := s.repo.SaveZoneOverride(ctx, ov); err == nil {
					activeByName[ovName] = true
					fired++
					s.notifyDevices(ctx, rule.WorkspaceID, rule.TargetDeviceIDs, map[string]string{"trigger_id": rule.ID, "override_id": ov.ID})
					if s.hub != nil {
						s.hub.BroadcastWorkspace(rule.WorkspaceID, "emergency_alert", map[string]any{"rule_id": rule.ID, "identifier": alert.Identifier, "headline": alert.Headline})
					}
					s.dispatchWorkspaceWebhooks(ctx, rule.WorkspaceID, "emergency", map[string]any{
						"rule_id":     rule.ID,
						"identifier":  alert.Identifier,
						"headline":    alert.Headline,
						"severity":    alert.Severity,
						"override_id": ov.ID,
					})
				}
			case "json", "rss", "xml", "weather":
				kind := srcType
				if kind == "weather" {
					kind = "json"
				} else if kind == "xml" {
					kind = "rss"
				}
				rows, err := databound.FetchAndParse(ctx, client, databound.SourceSpec{
					Kind: kind,
					URL:  rule.URL,
				})
				if err != nil {
					continue
				}
				matched, row := triggers.EvaluateFeedCondition(rows, rule.ConditionExpr)
				if !matched {
					continue
				}
				ovName := fmt.Sprintf("Feed:%s:%s", rule.ID, strings.TrimSpace(rule.ConditionExpr))
				if strings.TrimSpace(rule.ConditionExpr) == "" {
					if title, ok := row["title"].(string); ok && strings.TrimSpace(title) != "" {
						ovName = fmt.Sprintf("Feed:%s:%s", rule.ID, strings.TrimSpace(title))
					}
				}
				if activeByName[ovName] {
					continue
				}
				durSec := rule.DurationSec
				if durSec <= 0 {
					durSec = 300
				}
				prio := protocol.PriorityTrigger
				if strings.EqualFold(rule.MediaType, "emergency") {
					prio = protocol.PriorityEmergency
				}
				ov := &db.ZoneOverride{
					WorkspaceID:     rule.WorkspaceID,
					Name:            ovName,
					ZoneID:          rule.ZoneID,
					TargetDeviceIDs: rule.TargetDeviceIDs,
					MediaID:         rule.MediaID,
					MediaType:       rule.MediaType,
					URL:             rule.URL,
					StartTimeUTC:    now.Format(time.RFC3339),
					EndTimeUTC:      now.Add(time.Duration(durSec) * time.Second).Format(time.RFC3339),
					Priority:        prio,
					Enabled:         true,
				}
				if err := s.repo.SaveZoneOverride(ctx, ov); err == nil {
					activeByName[ovName] = true
					fired++
					s.notifyDevices(ctx, rule.WorkspaceID, rule.TargetDeviceIDs, map[string]string{"trigger_id": rule.ID, "override_id": ov.ID})
					if s.hub != nil {
						s.hub.BroadcastWorkspace(rule.WorkspaceID, "trigger_fired", map[string]any{
							"rule_id":     rule.ID,
							"source":      srcType,
							"condition":   rule.ConditionExpr,
							"matched_row": row,
						})
					}
				}
			}
		}
	}
	return fired
}

func (s *Scheduler) notifyDevices(ctx context.Context, workspaceID string, targetDeviceIDs []string, payload map[string]string) {
	if s.hub == nil {
		return
	}
	if len(targetDeviceIDs) > 0 {
		for _, devID := range targetDeviceIDs {
			s.hub.SendToDevice(devID, "manifest_update", payload)
		}
		return
	}
	devs, err := s.repo.ListDevices(ctx, workspaceID)
	if err != nil {
		return
	}
	for _, d := range devs {
		if d.PairingStatus == "approved" {
			s.hub.SendToDevice(d.ID, "manifest_update", payload)
		}
	}
}

// CheckOfflineDevicesAll inspects approved devices across workspaces, emits DEVICE_OFFLINE alerts once per outage,
// and dispatches multi-channel notifications when LastSeenAt exceeds offlineThreshold.
func (s *Scheduler) CheckOfflineDevicesAll(ctx context.Context) int {
	tenants, err := s.repo.ListTenantWorkspaces(ctx)
	if err != nil {
		return 0
	}
	now := time.Now().UTC()
	alerted := 0
	for _, t := range tenants {
		devs, err := s.repo.ListDevices(ctx, t.ID)
		if err != nil {
			continue
		}

		for _, dev := range devs {
			if dev.PairingStatus != "approved" || strings.TrimSpace(dev.LastHeartbeat) == "" {
				continue
			}
			lastSeen, parseErr := time.Parse(time.RFC3339, dev.LastHeartbeat)
			if parseErr != nil {
				lastSeen, parseErr = time.Parse(time.RFC3339Nano, dev.LastHeartbeat)
				if parseErr != nil {
					continue
				}
			}
			if now.Sub(lastSeen) > s.offlineThreshold {
				s.mu.Lock()
				already := s.alertedOffline[dev.ID]
				if !already {
					s.alertedOffline[dev.ID] = true
				}
				s.mu.Unlock()
				if already {
					continue
				}
				alerted++
				_ = s.repo.MarkDeviceOffline(ctx, dev.ID)
				details, _ := json.Marshal(map[string]any{
					"device_id":      dev.ID,
					"device_name":    dev.Name,
					"last_heartbeat": dev.LastHeartbeat,
				})
				_ = s.repo.AddAuditLog(ctx, &db.AuditLog{
					WorkspaceID: t.ID,
					ActorID:     "system-watchdog",
					Action:      "DEVICE_OFFLINE",
					TargetType:  "device",
					TargetID:    dev.ID,
					Severity:    "warning",
					DetailsJSON: string(details),
				})
				if s.hub != nil {
					s.hub.BroadcastWorkspace(t.ID, "device_offline", map[string]any{
						"device_id":      dev.ID,
						"device_name":    dev.Name,
						"last_heartbeat": dev.LastHeartbeat,
					})
				}
				s.dispatchWorkspaceWebhooks(ctx, t.ID, "device_offline", map[string]any{
					"device_id":      dev.ID,
					"device_name":    dev.Name,
					"last_heartbeat": dev.LastHeartbeat,
				})
			} else {
				s.mu.Lock()
				delete(s.alertedOffline, dev.ID)
				s.mu.Unlock()
			}
		}
	}
	return alerted
}

func (s *Scheduler) dispatchWorkspaceWebhooks(ctx context.Context, workspaceID, event string, payload map[string]any) {
	if s.notifier == nil {
		return
	}
	hooks, err := s.repo.ListWebhooks(ctx, workspaceID)
	if err != nil || len(hooks) == 0 {
		return
	}
	var targets []notify.WebhookTarget
	for _, h := range hooks {
		if !h.Enabled {
			continue
		}
		if len(h.Events) == 0 || hasString(h.Events, event) || hasString(h.Events, "*") {
			targets = append(targets, notify.WebhookTarget{Name: h.Name, URL: h.URL})
		}
	}
	if len(targets) > 0 {
		s.notifier.Send(ctx, targets, event, payload)
	}
}

func hasString(list []string, target string) bool {
	for _, v := range list {
		if v == target {
			return true
		}
	}
	return false
}

func parseICalTime(raw string) (time.Time, bool) {
	v := strings.TrimSpace(raw)
	for _, layout := range []string{time.RFC3339, "20060102T150405Z", "20060102T150405", "20060102"} {
		if t, err := time.Parse(layout, v); err == nil {
			return t.UTC(), true
		}
	}
	return time.Time{}, false
}

// RunMQTTTriggerLoop maintains a resilient MQTT 3.1.1 subscription loop for triggers.
func (s *Scheduler) RunMQTTTriggerLoop(ctx context.Context, brokerAddr, user, pass, topicFilter string) {
	for ctx.Err() == nil {
		client, err := mqttclient.Dial(ctx, mqttclient.Options{
			BrokerAddr: brokerAddr,
			ClientID:   "whysignage-trigger-worker",
			Username:   user,
			Password:   pass,
		})
		if err != nil {
			select {
			case <-ctx.Done():
				return
			case <-time.After(5 * time.Second):
				continue
			}
		}
		if err := client.Subscribe(ctx, topicFilter); err != nil {
			_ = client.Close()
			continue
		}
		for ctx.Err() == nil {
			pkt, err := client.ReadPacket()
			if err != nil {
				break
			}
			if pkt.Type == 3 && pkt.Topic != "" {
				s.ProcessMQTTMessage(ctx, pkt.Topic, pkt.Payload)
			}
		}
		_ = client.Close()
	}
}
