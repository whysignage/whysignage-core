package workers

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/whysignage/whysignage-core/pkg/databound"
	"github.com/whysignage/whysignage-core/pkg/dooh"
	"github.com/whysignage/whysignage-core/pkg/mqttclient"
	"github.com/whysignage/whysignage-core/pkg/netguard"
	"github.com/whysignage/whysignage-core/pkg/protocol"
	"github.com/whysignage/whysignage-core/pkg/storage"
	"github.com/whysignage/whysignage-core/server/internal/db"
	"github.com/whysignage/whysignage-core/server/internal/integrations"
	"github.com/whysignage/whysignage-core/server/internal/notify"
	"github.com/whysignage/whysignage-core/server/internal/triggers"
	"github.com/whysignage/whysignage-core/server/internal/ws"
)

// Scheduler runs background DataBound polling, integration syncing, trigger feed polling, offline watchdog, and MQTT listeners.
type Scheduler struct {
	repo             *db.Repository
	cas              storage.CASStore
	hub              *ws.Hub
	notifier         *notify.Dispatcher
	offlineThreshold time.Duration
	mu               sync.Mutex
	alertedOffline   map[string]bool
	lastDOOHSig      map[string]string
	mqttLoops        map[string]context.CancelFunc
	transcoder       TranscodeExecFunc
	secret           []byte
	httpClient       *http.Client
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
		lastDOOHSig:      make(map[string]string),
		mqttLoops:        make(map[string]context.CancelFunc),
		logger:           logger,
	}
}

// SetStorage attaches the Content-Addressable Storage backend for scheduled Nextcloud media sync.
func (s *Scheduler) SetStorage(cas storage.CASStore) {
	s.cas = cas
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
	_, _ = s.repo.ResetStaleRunningTranscodeJobs(ctx)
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
				s.ProcessMediaLifecycleAll(ctx)
				s.ProcessTranscodeJobs(ctx)
				s.SyncAuthWebSourcesAll(ctx)
				s.ProcessDOOHBackfillAll(ctx)
				s.ReconcileDOOHSchedules(ctx)
				s.reconcileMQTTIntegrations(ctx)
			}
		}
	}()

	s.reconcileMQTTIntegrations(ctx)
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

// SyncIntegrationsAll periodically refreshes WordPress, CalDAV, and Nextcloud integrations.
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
		if err != nil {
			sources = nil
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
			kind := strings.ToLower(strings.TrimSpace(rec.Kind))
			if kind == "nextcloud" {
				if s.syncNextcloudIntegration(ctx, t.ID, rec, strCfg(rec.Config, "username"), strCfg(rec.Config, "password")) {
					synced++
				}
				continue
			}
			linked, hasLinked := sourceByName["Sync: "+rec.Name]
			if !hasLinked {
				continue
			}
			var rows []map[string]any
			var syncErr error
			switch kind {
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

func (s *Scheduler) syncNextcloudIntegration(ctx context.Context, workspaceID string, rec db.IntegrationRecord, username, password string) bool {
	if s.cas == nil || strings.TrimSpace(rec.BaseURL) == "" {
		return false
	}
	remoteFiles, err := integrations.ListNextcloudWebDAV(ctx, nil, rec.BaseURL, username, password)
	if err != nil {
		_ = s.repo.UpdateIntegrationSyncStatus(ctx, rec.ID, "error", err.Error())
		return false
	}
	existingAssets, err := s.repo.ListMediaAssets(ctx, workspaceID)
	if err != nil {
		return false
	}
	existingByHash := make(map[string]struct{}, len(existingAssets))
	for _, a := range existingAssets {
		if a.SHA256Hash != "" {
			existingByHash[a.SHA256Hash] = struct{}{}
		}
	}
	quota, _ := s.repo.GetTenantQuota(ctx, workspaceID)
	usedBytes, _ := s.repo.GetWorkspaceStorageBytes(ctx, workspaceID)

	imported := 0
	var syncErrors []string
	for _, rf := range remoteFiles {
		trimmedHref := strings.TrimSpace(rf.Href)
		if trimmedHref == "" || strings.HasSuffix(trimmedHref, "/") {
			continue
		}
		candidateName := path.Base(trimmedHref)
		if !integrations.IsSupportedSignageMedia(candidateName, rf.ContentType) {
			continue
		}
		dlName, dlMime, data, dlErr := integrations.DownloadWebDAVFile(ctx, nil, rec.BaseURL, trimmedHref, username, password, 256*1024*1024)
		if dlErr != nil {
			syncErrors = append(syncErrors, candidateName+": "+dlErr.Error())
			continue
		}
		if len(data) == 0 {
			continue
		}
		sum := sha256.Sum256(data)
		sumHex := hex.EncodeToString(sum[:])
		if _, exists := existingByHash[sumHex]; exists {
			continue
		}
		if quota != nil && quota.MaxStorageMB > 0 {
			if usedBytes+int64(len(data)) > int64(quota.MaxStorageMB)*1024*1024 {
				syncErrors = append(syncErrors, "quota max_storage_mb exceeded")
				break
			}
		}
		blobMeta, putErr := s.cas.Put(ctx, bytes.NewReader(data))
		if putErr != nil {
			syncErrors = append(syncErrors, candidateName+": "+putErr.Error())
			continue
		}
		if dlMime == "" || dlMime == "application/octet-stream" {
			dlMime = integrations.GuessMimeFromFilename(dlName)
		}
		var durationMs int64
		if strings.HasPrefix(dlMime, "image/") || dlMime == "application/pdf" {
			durationMs = 10000
		}
		asset := &db.MediaAsset{
			WorkspaceID: workspaceID,
			Filename:    dlName,
			MimeType:    dlMime,
			SizeBytes:   blobMeta.SizeBytes,
			DurationMs:  durationMs,
			SHA256Hash:  blobMeta.SHA256,
			Tags:        []string{"nextcloud", rec.Name},
		}
		if createErr := s.repo.CreateMediaAsset(ctx, asset); createErr != nil {
			syncErrors = append(syncErrors, candidateName+": "+createErr.Error())
			continue
		}
		_ = s.repo.ClearPurgedMediaHash(ctx, workspaceID, blobMeta.SHA256)
		existingByHash[blobMeta.SHA256] = struct{}{}
		usedBytes += blobMeta.SizeBytes
		imported++
	}

	syncStatus := "ok"
	lastErr := ""
	if len(syncErrors) > 0 && imported == 0 {
		syncStatus = "partial_error"
		lastErr = strings.Join(syncErrors, "; ")
	}
	_ = s.repo.UpdateIntegrationSyncStatus(ctx, rec.ID, syncStatus, lastErr)
	if imported > 0 {
		if s.hub != nil {
			s.hub.BroadcastWorkspace(workspaceID, "media_updated", map[string]any{
				"integration_id": rec.ID,
				"imported":       imported,
			})
		}
		s.notifyDevices(ctx, workspaceID, nil, map[string]string{"integration_id": rec.ID})
		return true
	}
	return false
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
			if !matchMQTTTopic(rule.Name, topic) && !matchMQTTTopic(rule.URL, topic) &&
				rule.Name != topic && rule.URL != topic && !strings.Contains(bodyStr, rule.Name) {
				continue
			}
			now := time.Now().UTC()
			ov := &db.ZoneOverride{
				WorkspaceID:     rule.WorkspaceID,
				Name:            "MQTT: " + rule.Name,
				ZoneID:          rule.ZoneID,
				TargetDeviceIDs: rule.TargetDeviceIDs,
				TargetTagExpr:   rule.TargetTagExpr,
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
	allowPrivate := netguard.AllowPrivateURLs()
	client := netguard.NewHTTPClient(10*time.Second, allowPrivate)
	fired := 0

	for _, t := range tenants {
		rules, err := s.repo.ListTriggerRules(ctx, t.ID)
		if err != nil {
			continue
		}
		existingOvs, _ := s.repo.ListZoneOverrides(ctx, t.ID)
		activeByName := make(map[string]bool, len(existingOvs))
		for _, ov := range existingOvs {
			if !ov.Enabled {
				continue
			}
			// Ignore (and retire non-recurring) overrides whose EndTimeUTC has already passed
			// so recurring calendar/weather/feed triggers can re-fire when active again.
			if ov.EndTimeUTC != "" {
				if endT, pErr := time.Parse(time.RFC3339, ov.EndTimeUTC); pErr == nil && !now.Before(endT.UTC()) {
					if strings.TrimSpace(ov.RecurrenceRule) == "" {
						ov.Enabled = false
						_ = s.repo.SaveZoneOverride(ctx, &ov)
					}
					continue
				}
			}
			activeByName[ov.Name] = true
		}

		for _, rule := range rules {
			if !rule.Enabled || strings.TrimSpace(rule.URL) == "" {
				continue
			}
			if err := netguard.ValidateURL(rule.URL, allowPrivate); err != nil {
				continue
			}
			cleanURL := stripURLUserInfo(rule.URL)
			srcType := strings.ToLower(strings.TrimSpace(rule.SourceType))
			switch srcType {
			case "ical", "caldav":
				calUser, calPass := "", ""
				if parsedCal, pErr := url.Parse(rule.URL); pErr == nil && parsedCal.User != nil {
					calUser = parsedCal.User.Username()
					calPass, _ = parsedCal.User.Password()
				}
				events, err := integrations.FetchCalDAVEvents(ctx, client, rule.URL, calUser, calPass)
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
					ovURL := formatTriggerSummaryURL(cleanURL, rule.MediaID, ev.Summary, ev.Location)
					ov := &db.ZoneOverride{
						WorkspaceID:     rule.WorkspaceID,
						Name:            ovName,
						ZoneID:          rule.ZoneID,
						TargetDeviceIDs: rule.TargetDeviceIDs,
						TargetTagExpr:   rule.TargetTagExpr,
						MediaID:         rule.MediaID,
						MediaType:       rule.MediaType,
						URL:             ovURL,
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
					TargetTagExpr:   rule.TargetTagExpr,
					MediaID:         rule.MediaID,
					MediaType:       rule.MediaType,
					URL:             formatTriggerSummaryURL(cleanURL, rule.MediaID, alert.Headline, alert.Severity),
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
					TargetTagExpr:   rule.TargetTagExpr,
					MediaID:         rule.MediaID,
					MediaType:       rule.MediaType,
					URL:             cleanURL,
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

// ProcessMediaLifecycleAll auto-archives expired media with auto_archive=true and emits
// media_expiring notifications up to 24h before expires_at.
func (s *Scheduler) ProcessMediaLifecycleAll(ctx context.Context) (archived int, alerted int) {
	tenants, err := s.repo.ListTenantWorkspaces(ctx)
	if err != nil {
		return 0, 0
	}
	now := time.Now().UTC()
	nowStr := now.Format(time.RFC3339)

	for _, t := range tenants {
		assets, err := s.repo.ListMediaAssetsWithOptions(ctx, t.ID, true)
		if err != nil {
			continue
		}
		retDays := 30
		if ws, wErr := s.repo.GetWorkspaceByID(ctx, t.ID); wErr == nil && ws.RetentionDays > 0 {
			retDays = ws.RetentionDays
		}
		workspaceArchived := false
		for _, m := range assets {
			if m.ArchivedAt != "" {
				if archAt, ok := protocol.ParseAssetTimestampUTC(m.ArchivedAt); ok && now.Sub(archAt) >= time.Duration(retDays)*24*time.Hour {
					mCopy := m
					if delErr := s.repo.DeleteMediaAsset(ctx, m.ID); delErr == nil {
						PurgeDeletedMediaBlobs(ctx, s.repo, s.cas, s.hub, t.ID, &mCopy)
					}
				}
				continue
			}
			if m.ExpiresAt == "" {
				continue
			}
			exp, ok := protocol.ParseAssetTimestampUTC(m.ExpiresAt)
			if !ok {
				continue
			}
			if !now.Before(exp) {
				if m.AutoArchive {
					if err := s.repo.ArchiveMediaAsset(ctx, m.ID, nowStr); err == nil {
						var candidates []string
						candidates = append(candidates, m.SHA256Hash)
						for _, v := range m.Variants {
							candidates = append(candidates, v.SHA256Hash)
						}
						seen := make(map[string]bool, len(candidates))
						var purgedHashes []string
						for _, raw := range candidates {
							norm := strings.ToLower(strings.TrimSpace(raw))
							if norm == "" || seen[norm] {
								continue
							}
							seen[norm] = true
							if cnt, cErr := s.repo.CountMediaReferencesBySHA256(ctx, norm); cErr == nil && cnt == 0 {
								_ = s.repo.RecordPurgedMediaHash(ctx, t.ID, norm, m.ID)
								purgedHashes = append(purgedHashes, norm)
							}
						}
						if len(purgedHashes) > 0 && s.hub != nil {
							purgePayload := map[string]any{"sha256": purgedHashes[0], "sha256_hashes": purgedHashes, "media_id": m.ID}
							if devs, dErr := s.repo.ListDevices(ctx, t.ID); dErr == nil {
								for _, d := range devs {
									if d.PairingStatus == "approved" {
										s.hub.SendToDevice(d.ID, "cache_purge", purgePayload)
									}
								}
							}
						}
						workspaceArchived = true
						archived++
						payload := map[string]any{
							"media_id":    m.ID,
							"filename":    m.Filename,
							"expires_at":  m.ExpiresAt,
							"archived_at": nowStr,
						}
						if s.hub != nil {
							s.hub.BroadcastWorkspace(t.ID, "media_archived", payload)
						}
						s.dispatchWorkspaceWebhooks(ctx, t.ID, "media_archived", payload)
					}
				}
				continue
			}

			if exp.Sub(now) <= 24*time.Hour && m.ExpiryNotifiedAt == "" {
				if err := s.repo.MarkMediaExpiryNotified(ctx, m.ID, nowStr); err == nil {
					alerted++
					payload := map[string]any{
						"media_id":     m.ID,
						"filename":     m.Filename,
						"expires_at":   m.ExpiresAt,
						"auto_archive": m.AutoArchive,
					}
					if s.hub != nil {
						s.hub.BroadcastWorkspace(t.ID, "media_expiring", payload)
					}
					s.dispatchWorkspaceWebhooks(ctx, t.ID, "media_expiring", payload)
				}
			}
		}
		if workspaceArchived {
			s.notifyDevices(ctx, t.ID, nil, map[string]string{"reason": "media_archived"})
		}
	}
	return archived, alerted
}

func (s *Scheduler) dispatchWorkspaceWebhooks(ctx context.Context, workspaceID, event string, payload map[string]any) {
	if s.notifier == nil {
		return
	}
	var targets []notify.WebhookTarget
	if hooks, err := s.repo.ListWebhooks(ctx, workspaceID); err == nil {
		for _, h := range hooks {
			if !h.Enabled {
				continue
			}
			if len(h.Events) == 0 || hasString(h.Events, event) || hasString(h.Events, "*") {
				targets = append(targets, notify.WebhookTarget{Name: h.Name, URL: h.URL})
			}
		}
	}

	var smtpOverride *notify.SMTPConfig
	if wsSMTP, err := s.repo.GetWorkspaceSMTPConfig(ctx, workspaceID); err == nil && wsSMTP != nil && wsSMTP.Enabled &&
		strings.TrimSpace(wsSMTP.Host) != "" && strings.TrimSpace(wsSMTP.FromAddr) != "" && strings.TrimSpace(wsSMTP.ToAddrs) != "" {
		cfg := notify.SMTPConfig{
			Host: strings.TrimSpace(wsSMTP.Host),
			Port: strings.TrimSpace(wsSMTP.Port),
			User: strings.TrimSpace(wsSMTP.Username),
			Pass: wsSMTP.Password,
			From: strings.TrimSpace(wsSMTP.FromAddr),
			To:   strings.TrimSpace(wsSMTP.ToAddrs),
		}
		smtpOverride = &cfg
	}

	envSMTP := s.notifier.EnvSMTP()
	hasEnvSMTP := strings.TrimSpace(envSMTP.Host) != "" && strings.TrimSpace(envSMTP.From) != "" && strings.TrimSpace(envSMTP.To) != ""
	if len(targets) > 0 || smtpOverride != nil || hasEnvSMTP {
		s.notifier.SendWithSMTP(ctx, targets, smtpOverride, event, payload)
	}
}

func matchMQTTTopic(filter, topic string) bool {
	if filter == "" {
		return false
	}
	if filter == topic {
		return true
	}
	if !strings.ContainsAny(filter, "+#") {
		return false
	}
	fParts := strings.Split(filter, "/")
	tParts := strings.Split(topic, "/")
	for i := 0; i < len(fParts); i++ {
		if fParts[i] == "#" {
			return i == len(fParts)-1
		}
		if i >= len(tParts) {
			return false
		}
		if fParts[i] == "+" {
			continue
		}
		if fParts[i] != tParts[i] {
			return false
		}
	}
	return len(fParts) == len(tParts)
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

func stripURLUserInfo(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return raw
	}
	u.User = nil
	return u.String()
}

func formatTriggerSummaryURL(cleanURL, mediaID, title, subtitle string) string {
	if strings.TrimSpace(mediaID) != "" {
		return cleanURL
	}
	u, err := url.Parse(cleanURL)
	if err != nil {
		return cleanURL
	}
	q := u.Query()
	if strings.TrimSpace(title) != "" {
		q.Set("ws_summary", strings.TrimSpace(title))
	}
	if strings.TrimSpace(subtitle) != "" {
		q.Set("ws_detail", strings.TrimSpace(subtitle))
	}
	u.RawQuery = q.Encode()
	return u.String()
}

// ReconcileDOOHSchedules recompiles SoV playlists when campaigns enter or leave their active start/end date window.
func (s *Scheduler) ReconcileDOOHSchedules(ctx context.Context) int {
	tenants, err := s.repo.ListTenantWorkspaces(ctx)
	if err != nil {
		return 0
	}
	todayUTC := time.Now().UTC().Format("2006-01-02")
	recompiled := 0
	for _, t := range tenants {
		camps, err := s.repo.ListCampaignsSoV(ctx, t.ID)
		if err != nil || len(camps) == 0 {
			continue
		}
		allMedia, _ := s.repo.ListMediaAssets(ctx, t.ID)
		mediaTypes := make(map[string]string, len(allMedia))
		var programmaticAssets []db.MediaAsset
		for _, m := range allMedia {
			lowMime := strings.ToLower(strings.TrimSpace(m.MimeType))
			switch {
			case strings.HasPrefix(lowMime, "video/"):
				mediaTypes[m.ID] = "video"
			case lowMime == "application/pdf" || strings.Contains(lowMime, "officedocument") || strings.Contains(lowMime, "ms-powerpoint") || strings.Contains(lowMime, "msword") || strings.Contains(lowMime, "ms-excel") || strings.Contains(lowMime, "opendocument"):
				mediaTypes[m.ID] = "pdf"
			case lowMime == "application/zip":
				mediaTypes[m.ID] = "web"
			case strings.HasPrefix(lowMime, "audio/"):
				mediaTypes[m.ID] = "audio"
			default:
				mediaTypes[m.ID] = "image"
			}
			if m.ArchivedAt == "" && !strings.EqualFold(m.ApprovalStatus, "rejected") {
				for _, tag := range m.Tags {
					if strings.EqualFold(strings.TrimSpace(tag), "programmatic") {
						programmaticAssets = append(programmaticAssets, m)
						break
					}
				}
			}
		}

		mediaImpsTotal := make(map[string]int64)
		mediaImpsDaily := make(map[string]int64)
		if pops, pErr := s.repo.ListProofOfPlayFiltered(ctx, t.ID, "", "", "", "", 50000); pErr == nil {
			for _, p := range pops {
				mediaImpsTotal[p.MediaID]++
				if len(p.StartedAtUTC) >= 10 && p.StartedAtUTC[:10] == todayUTC {
					mediaImpsDaily[p.MediaID]++
				}
			}
		}

		var specs []dooh.CampaignSpec
		var sigParts []string
		for _, c := range camps {
			if !c.Enabled {
				continue
			}
			if len(c.StartDate) >= 10 && todayUTC < c.StartDate[:10] {
				continue
			}
			if len(c.EndDate) >= 10 && todayUTC > c.EndDate[:10] {
				continue
			}
			var usedTotal, usedDaily int64
			for _, mid := range c.MediaIDs {
				usedTotal += mediaImpsTotal[mid]
				usedDaily += mediaImpsDaily[mid]
			}
			capped := (c.MaxImpressionsTotal > 0 && usedTotal >= int64(c.MaxImpressionsTotal)) ||
				(c.MaxImpressionsDaily > 0 && usedDaily >= int64(c.MaxImpressionsDaily)) ||
				(c.BudgetCap > 0 && c.CPMRate > 0 && (float64(usedTotal)/1000.0*c.CPMRate) >= c.BudgetCap)
			sigParts = append(sigParts, fmt.Sprintf("%s:%d:%t:%s", c.ID, c.SharePercent, capped, strings.Join(c.MediaIDs, ",")))
			specs = append(specs, dooh.CampaignSpec{
				ID:                   c.ID,
				Name:                 c.Name,
				AdvertiserID:         c.AdvertiserID,
				AdvertiserName:       c.AdvertiserName,
				Category:             c.Category,
				SharePercent:         c.SharePercent,
				MediaIDs:             c.MediaIDs,
				SlotDurationMs:       c.SlotDurationMs,
				MaxImpressionsTotal:  int64(c.MaxImpressionsTotal),
				MaxImpressionsDaily:  int64(c.MaxImpressionsDaily),
				UsedImpressionsTotal: usedTotal,
				UsedImpressionsDaily: usedDaily,
				CPMRate:              c.CPMRate,
				BudgetCap:            c.BudgetCap,
				MediaTypes:           mediaTypes,
			})
		}
		sig := todayUTC + "|" + strings.Join(sigParts, ";")
		s.mu.Lock()
		prevSig, hasPrev := s.lastDOOHSig[t.ID]
		s.lastDOOHSig[t.ID] = sig
		s.mu.Unlock()
		if hasPrev && prevSig == sig {
			continue
		}
		pls, pErr := s.repo.ListPlaylists(ctx, t.ID)
		if pErr != nil {
			continue
		}
		for i := range pls {
			pl := pls[i]
			isSoVPlaylist := false
			var editorial []protocol.PlaylistItemSpec
			for _, it := range pl.Items {
				if strings.HasPrefix(it.ID, "sov-") {
					isSoVPlaylist = true
				} else if !strings.HasPrefix(it.ID, "backfill-") {
					editorial = append(editorial, it)
				}
			}
			if !isSoVPlaylist {
				continue
			}
			if compiled, rep, cErr := dooh.CompileSoVLoop(specs, editorial, max(len(pl.Items), 10), 10000); cErr == nil {
				if rep.UnfilledBackfillSlots > 0 && len(programmaticAssets) > 0 {
					backfillPool := make([]protocol.PlaylistItemSpec, 0, len(programmaticAssets))
					for _, pa := range programmaticAssets {
						dur := pa.DurationMs
						if dur <= 0 {
							dur = 10000
						}
						typ := mediaTypes[pa.ID]
						if typ == "" {
							typ = "image"
						}
						backfillPool = append(backfillPool, protocol.PlaylistItemSpec{
							MediaID:    pa.ID,
							Type:       typ,
							DurationMs: dur,
						})
					}
					compiled = dooh.InterleaveBackfillSlots(compiled, rep.UnfilledBackfillSlots, backfillPool)
				}
				oldRaw, _ := json.Marshal(pl.Items)
				newRaw, _ := json.Marshal(compiled)
				if bytes.Equal(oldRaw, newRaw) {
					continue
				}
				pl.Items = compiled
				if s.repo.SavePlaylist(ctx, &pl) == nil {
					recompiled++
					s.notifyDevices(ctx, t.ID, nil, map[string]string{"playlist_id": pl.ID, "reason": "dooh_schedule_rollover"})
				}
			}
		}
	}
	return recompiled
}

func (s *Scheduler) reconcileMQTTIntegrations(ctx context.Context) {
	tenants, err := s.repo.ListTenantWorkspaces(ctx)
	if err != nil {
		return
	}
	strCfg := func(cfg map[string]any, k string) string {
		if v, ok := cfg[k].(string); ok {
			return strings.TrimSpace(v)
		}
		return ""
	}
	desired := make(map[string]struct{})
	for _, t := range tenants {
		list, err := s.repo.ListIntegrations(ctx, t.ID)
		if err != nil {
			continue
		}
		for _, rec := range list {
			if !rec.Enabled || !strings.EqualFold(strings.TrimSpace(rec.Kind), "mqtt") || strings.TrimSpace(rec.BaseURL) == "" {
				continue
			}
			topic := strCfg(rec.Config, "topic")
			if topic == "" {
				topic = "whysignage/triggers/#"
			}
			user := strCfg(rec.Config, "username")
			pass := strCfg(rec.Config, "password")
			loopKey := rec.ID + "|" + rec.BaseURL + "|" + topic + "|" + user
			desired[loopKey] = struct{}{}

			s.mu.Lock()
			_, running := s.mqttLoops[loopKey]
			if !running {
				loopCtx, cancel := context.WithCancel(ctx)
				s.mqttLoops[loopKey] = cancel
				go s.RunMQTTTriggerLoop(loopCtx, rec.BaseURL, user, pass, topic)
			}
			s.mu.Unlock()
		}
	}
	s.mu.Lock()
	for key, cancel := range s.mqttLoops {
		if _, ok := desired[key]; !ok {
			cancel()
			delete(s.mqttLoops, key)
		}
	}
	s.mu.Unlock()
}
