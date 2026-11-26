package workers

import (
	"context"
	"encoding/json"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/whysignage/whysignage-core/pkg/databound"
	"github.com/whysignage/whysignage-core/pkg/mqttclient"
	"github.com/whysignage/whysignage-core/pkg/protocol"
	"github.com/whysignage/whysignage-core/server/internal/db"
	"github.com/whysignage/whysignage-core/server/internal/ws"
)

// Scheduler runs background DataBound polling and MQTT trigger listeners.
type Scheduler struct {
	repo   *db.Repository
	hub    *ws.Hub
	logger *slog.Logger
}

// NewScheduler constructs a background Scheduler.
func NewScheduler(repo *db.Repository, hub *ws.Hub, logger *slog.Logger) *Scheduler {
	if logger == nil {
		logger = slog.Default()
	}
	return &Scheduler{repo: repo, hub: hub, logger: logger}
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
			synced++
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
				if s.hub != nil {
					for _, devID := range rule.TargetDeviceIDs {
						s.hub.SendToDevice(devID, "manifest_update", map[string]string{"trigger_id": rule.ID, "override_id": ov.ID})
					}
					s.hub.BroadcastDashboard("trigger_fired", map[string]any{"rule_id": rule.ID, "source": "mqtt", "topic": topic})
				}
			}
		}
	}
	return fired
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
