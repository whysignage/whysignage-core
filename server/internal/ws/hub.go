package ws

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	"github.com/whysignage/whysignage-core/pkg/protocol"
	"github.com/whysignage/whysignage-core/server/internal/db"
)

type clientConn struct {
	conn *websocket.Conn
	mu   sync.Mutex
}

func (c *clientConn) writeJSON(v any) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	_ = c.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
	return c.conn.WriteJSON(v)
}

// Hub manages real-time WebSocket connections for paired devices and web dashboard users.
type Hub struct {
	repo       *db.Repository
	logger     *slog.Logger
	mu         sync.RWMutex
	devices    map[string]*clientConn
	dashboards map[*clientConn]struct{}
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
	}
}

// RegisterDashboard registers an authenticated admin browser WebSocket.
func (h *Hub) RegisterDashboard(conn *websocket.Conn) {
	cc := &clientConn{conn: conn}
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

// RegisterDevice registers an authenticated paired device WebSocket and processes heartbeat/telemetry/tamper messages.
func (h *Hub) RegisterDevice(ctx context.Context, dev *db.Device, conn *websocket.Conn) {
	cc := &clientConn{conn: conn}
	h.mu.Lock()
	if prev, ok := h.devices[dev.ID]; ok {
		_ = prev.conn.Close()
	}
	h.devices[dev.ID] = cc
	h.mu.Unlock()

	_ = h.repo.UpdateDeviceStatus(ctx, dev.ID, "online", "")
	h.BroadcastDashboard("device_online", map[string]any{"device_id": dev.ID, "name": dev.Name})

	defer func() {
		h.mu.Lock()
		if cur, ok := h.devices[dev.ID]; ok && cur == cc {
			delete(h.devices, dev.ID)
		}
		h.mu.Unlock()
		_ = h.repo.UpdateDeviceStatus(context.Background(), dev.ID, "offline", "")
		h.BroadcastDashboard("device_offline", map[string]any{"device_id": dev.ID})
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
			h.BroadcastDashboard("device_telemetry", map[string]any{
				"device_id": dev.ID,
				"telemetry": json.RawMessage(msg.Payload),
			})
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
			h.BroadcastDashboard("tamper_alert", map[string]any{
				"device_id": dev.ID,
				"alert":     alert,
			})
		}
	}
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
	if cc, ok := h.devices[deviceID]; ok {
		_ = cc.conn.Close()
		delete(h.devices, deviceID)
	}
	h.mu.Unlock()
}

// BroadcastDashboard pushes a real-time event to all connected dashboard browsers.
func (h *Hub) BroadcastDashboard(msgType string, payload any) {
	raw, _ := json.Marshal(payload)
	msg := protocol.WSMessage{
		Type:         msgType,
		TimestampUTC: time.Now().UTC().Format(time.RFC3339),
		Payload:      raw,
	}
	h.mu.RLock()
	targets := make([]*clientConn, 0, len(h.dashboards))
	for cc := range h.dashboards {
		targets = append(targets, cc)
	}
	h.mu.RUnlock()

	for _, cc := range targets {
		_ = cc.writeJSON(msg)
	}
}
