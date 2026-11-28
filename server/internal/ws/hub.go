package ws

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	"github.com/whysignage/whysignage-core/pkg/protocol"
	"github.com/whysignage/whysignage-core/server/internal/db"
	"github.com/whysignage/whysignage-core/server/internal/rbac"
)

type clientConn struct {
	conn        *websocket.Conn
	mu          sync.Mutex
	workspaceID string
	permissions []string
}

func (c *clientConn) writeJSON(v any) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	_ = c.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
	return c.conn.WriteJSON(v)
}

// LiveStreamSession tracks an on-demand real-time remote screen stream from a player.
type LiveStreamSession struct {
	StreamID        string `json:"stream_id"`
	DeviceID        string `json:"device_id"`
	WorkspaceID     string `json:"workspace_id"`
	StartedByUserID string `json:"started_by_user_id"`
	FPS             int    `json:"fps"`
	Quality         string `json:"quality"`
	StartedAt       string `json:"started_at"`
	ExpiresAt       string `json:"expires_at"`
	FramesRelayed   int64  `json:"frames_relayed"`
	expiresAtTime   time.Time
}

// Hub manages real-time WebSocket connections for paired devices and web dashboard users.
type Hub struct {
	repo       *db.Repository
	logger     *slog.Logger
	mu         sync.RWMutex
	devices    map[string]*clientConn
	dashboards map[*clientConn]struct{}
	streams    map[string]*LiveStreamSession
	onTamper   func(workspaceID, deviceID, deviceName string, alert protocol.TamperAlertPayload)
}

// SetOnTamperAlert registers a callback invoked whenever a connected device emits a tamper_alert frame.
func (h *Hub) SetOnTamperAlert(fn func(workspaceID, deviceID, deviceName string, alert protocol.TamperAlertPayload)) {
	h.mu.Lock()
	h.onTamper = fn
	h.mu.Unlock()
}

// NewHub initializes a WebSocket hub backed by repo.
func NewHub(repo *db.Repository, logger *slog.Logger) *Hub {
	if logger == nil {
		logger = slog.Default()
	}
	return &Hub{
		repo:       repo,
		logger:     logger,
		devices:    make(map[string]*clientConn),
		dashboards: make(map[*clientConn]struct{}),
		streams:    make(map[string]*LiveStreamSession),
	}
}

func randomStreamID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return "str-" + hex.EncodeToString(b)
}

// RegisterDashboard registers an authenticated admin/operator browser WebSocket with RBAC permissions.
func (h *Hub) RegisterDashboard(conn *websocket.Conn, workspaceID string, permissions []string) {
	cc := &clientConn{
		conn:        conn,
		workspaceID: workspaceID,
		permissions: permissions,
	}
	h.mu.Lock()
	h.dashboards[cc] = struct{}{}
	h.mu.Unlock()

	defer func() {
		h.mu.Lock()
		delete(h.dashboards, cc)
		h.mu.Unlock()
		_ = conn.Close()
	}()

	for {
		if _, _, err := conn.ReadMessage(); err != nil {
			return
		}
	}
}

// RegisterDevice registers an authenticated paired device WebSocket and processes heartbeat/telemetry/tamper/live_frame messages.
func (h *Hub) RegisterDevice(ctx context.Context, dev *db.Device, conn *websocket.Conn) {
	cc := &clientConn{conn: conn}
	h.mu.Lock()
	if prev, ok := h.devices[dev.ID]; ok {
		_ = prev.conn.Close()
	}
	h.devices[dev.ID] = cc
	h.mu.Unlock()

	_ = h.repo.UpdateDeviceStatus(ctx, dev.ID, "online", "")
	h.BroadcastWorkspace(dev.WorkspaceID, "device_online", map[string]any{"device_id": dev.ID, "name": dev.Name})

	defer func() {
		h.mu.Lock()
		if cur, ok := h.devices[dev.ID]; ok && cur == cc {
			delete(h.devices, dev.ID)
		}
		_, hadStream := h.streams[dev.ID]
		delete(h.streams, dev.ID)
		h.mu.Unlock()
		if hadStream {
			h.BroadcastDashboardPermission(dev.WorkspaceID, rbac.PermDevicesStream, "live_stream_stopped", map[string]string{"device_id": dev.ID, "reason": "device_disconnected"})
		}
		_ = h.repo.UpdateDeviceStatus(context.Background(), dev.ID, "offline", "")
		h.BroadcastWorkspace(dev.WorkspaceID, "device_offline", map[string]any{"device_id": dev.ID})
		_ = conn.Close()
	}()

	for {
		var msg protocol.WSMessage
		if err := conn.ReadJSON(&msg); err != nil {
			return
		}
		switch msg.Type {
		case "heartbeat":
			_ = h.repo.UpdateDeviceStatus(ctx, dev.ID, "online", "")
		case "telemetry":
			_ = h.repo.UpdateDeviceStatus(ctx, dev.ID, "online", string(msg.Payload))
			h.BroadcastWorkspace(dev.WorkspaceID, "device_telemetry", map[string]any{
				"device_id": dev.ID,
				"telemetry": json.RawMessage(msg.Payload),
			})
		case "live_frame":
			var frame map[string]any
			if err := json.Unmarshal(msg.Payload, &frame); err == nil && frame != nil {
				h.RelayLiveFrame(dev.ID, dev.WorkspaceID, frame)
			}
		case "tamper_alert":
			var alert protocol.TamperAlertPayload
			_ = json.Unmarshal(msg.Payload, &alert)
			_ = h.repo.UpdateDeviceStatus(ctx, dev.ID, "tamper_alert", "")
			_ = h.repo.AddAuditLog(ctx, &db.AuditLog{
				WorkspaceID: dev.WorkspaceID,
				ActorID:     dev.ID,
				Action:      "TAMPER_DETECTED",
				TargetType:  "media_asset",
				TargetID:    alert.AssetID,
				Severity:    "critical",
				DetailsJSON: fmt.Sprintf(`{"expected_sha256":%q,"actual_sha256":%q,"quarantined_at":%q}`, alert.ExpectedSHA256, alert.ActualSHA256, alert.QuarantinedAt),
			})
			h.BroadcastWorkspace(dev.WorkspaceID, "tamper_alert", map[string]any{
				"device_id": dev.ID,
				"alert":     alert,
			})
			h.mu.RLock()
			onTamper := h.onTamper
			h.mu.RUnlock()
			if onTamper != nil {
				onTamper(dev.WorkspaceID, dev.ID, dev.Name, alert)
			}
		}
	}
}

// StartLiveStream opens or replaces an on-demand live screen streaming session for deviceID.
func (h *Hub) StartLiveStream(deviceID, workspaceID, userID string, fps int, maxDurationSec int, quality string) (*LiveStreamSession, bool) {
	if fps <= 0 {
		fps = 2
	}
	if fps > 5 {
		fps = 5
	}
	if maxDurationSec <= 0 {
		maxDurationSec = 120
	}
	if maxDurationSec < 15 {
		maxDurationSec = 15
	}
	if maxDurationSec > 600 {
		maxDurationSec = 600
	}
	switch quality {
	case "low", "medium", "high":
	default:
		quality = "medium"
	}

	now := time.Now().UTC()
	exp := now.Add(time.Duration(maxDurationSec) * time.Second)
	sess := &LiveStreamSession{
		StreamID:        randomStreamID(),
		DeviceID:        deviceID,
		WorkspaceID:     workspaceID,
		StartedByUserID: userID,
		FPS:             fps,
		Quality:         quality,
		StartedAt:       now.Format(time.RFC3339),
		ExpiresAt:       exp.Format(time.RFC3339),
		expiresAtTime:   exp,
	}

	h.mu.Lock()
	h.streams[deviceID] = sess
	h.mu.Unlock()

	dispatched := h.SendToDevice(deviceID, "live_stream_start", map[string]any{
		"stream_id":        sess.StreamID,
		"fps":              fps,
		"max_duration_sec": maxDurationSec,
		"quality":          quality,
	})
	copySess := *sess
	return &copySess, dispatched
}

// StopLiveStream terminates an active live screen streaming session for deviceID.
func (h *Hub) StopLiveStream(deviceID string) (*LiveStreamSession, bool) {
	h.mu.Lock()
	sess, ok := h.streams[deviceID]
	delete(h.streams, deviceID)
	h.mu.Unlock()

	dispatched := h.SendToDevice(deviceID, "live_stream_stop", map[string]any{
		"device_id": deviceID,
	})
	if ok && sess != nil {
		h.BroadcastDashboardPermission(sess.WorkspaceID, rbac.PermDevicesStream, "live_stream_stopped", map[string]string{
			"device_id": deviceID,
			"stream_id": sess.StreamID,
		})
		copySess := *sess
		return &copySess, dispatched
	}
	return nil, dispatched
}

// GetLiveStream returns the active non-expired LiveStreamSession for deviceID, if any.
func (h *Hub) GetLiveStream(deviceID string) *LiveStreamSession {
	now := time.Now().UTC()
	h.mu.Lock()
	defer h.mu.Unlock()
	sess, ok := h.streams[deviceID]
	if !ok {
		return nil
	}
	if !now.Before(sess.expiresAtTime) {
		delete(h.streams, deviceID)
		return nil
	}
	copySess := *sess
	return &copySess
}

// RelayLiveFrame forwards a captured screen frame to dashboards authorized with devices.stream.
func (h *Hub) RelayLiveFrame(deviceID, workspaceID string, frame map[string]any) bool {
	now := time.Now().UTC()
	h.mu.Lock()
	sess, ok := h.streams[deviceID]
	if !ok || !now.Before(sess.expiresAtTime) {
		delete(h.streams, deviceID)
		h.mu.Unlock()
		h.SendToDevice(deviceID, "live_stream_stop", map[string]any{"device_id": deviceID, "reason": "expired_or_inactive"})
		return false
	}
	sess.FramesRelayed++
	streamID := sess.StreamID
	if workspaceID == "" {
		workspaceID = sess.WorkspaceID
	}
	h.mu.Unlock()

	frame["device_id"] = deviceID
	frame["stream_id"] = streamID
	h.BroadcastDashboardPermission(workspaceID, rbac.PermDevicesStream, "live_frame", frame)
	return true
}

// SendToDevice pushes a WSMessage to a currently connected device.
func (h *Hub) SendToDevice(deviceID, msgType string, payload any) bool {
	raw, _ := json.Marshal(payload)
	msg := protocol.WSMessage{
		Type:         msgType,
		TimestampUTC: time.Now().UTC().Format(time.RFC3339),
		Payload:      raw,
	}
	h.mu.RLock()
	cc, ok := h.devices[deviceID]
	h.mu.RUnlock()
	if !ok {
		return false
	}
	if err := cc.writeJSON(msg); err != nil {
		h.logger.Debug("device ws send failed", "device_id", deviceID, "err", err)
		return false
	}
	return true
}

// KickDevice sends a revocation notice and closes the device WebSocket.
func (h *Hub) KickDevice(deviceID string) {
	h.SendToDevice(deviceID, "device_revoked", map[string]string{"device_id": deviceID})
	h.mu.Lock()
	delete(h.streams, deviceID)
	if cc, ok := h.devices[deviceID]; ok {
		_ = cc.conn.Close()
		delete(h.devices, deviceID)
	}
	h.mu.Unlock()
}

// BroadcastDashboard pushes a real-time event to all connected dashboard browsers.
func (h *Hub) BroadcastDashboard(msgType string, payload any) {
	h.BroadcastDashboardPermission("", "", msgType, payload)
}

// BroadcastWorkspace pushes a real-time event exclusively to dashboard browsers connected to workspaceID.
func (h *Hub) BroadcastWorkspace(workspaceID, msgType string, payload any) {
	h.BroadcastDashboardPermission(workspaceID, "", msgType, payload)
}

// BroadcastDashboardPermission pushes a real-time event only to dashboards matching workspaceID and requiredPerm.
func (h *Hub) BroadcastDashboardPermission(workspaceID, requiredPerm, msgType string, payload any) {
	raw, _ := json.Marshal(payload)
	msg := protocol.WSMessage{
		Type:         msgType,
		TimestampUTC: time.Now().UTC().Format(time.RFC3339),
		Payload:      raw,
	}
	h.mu.RLock()
	targets := make([]*clientConn, 0, len(h.dashboards))
	for cc := range h.dashboards {
		if workspaceID != "" && cc.workspaceID != workspaceID {
			continue
		}
		if requiredPerm != "" && !rbac.HasPermission(cc.permissions, requiredPerm) {
			continue
		}
		targets = append(targets, cc)
	}
	h.mu.RUnlock()

	for _, cc := range targets {
		_ = cc.writeJSON(msg)
	}
}
