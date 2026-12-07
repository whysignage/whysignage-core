package ws

import (
	"context"
	"crypto/rand"
	"encoding/base64"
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
	writeFn     func(v any) error
	closeFn     func()
	mu          sync.Mutex
	workspaceID string
	permissions []string
}

func (c *clientConn) writeJSON(v any) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.writeFn != nil {
		return c.writeFn(v)
	}
	if c.conn == nil {
		return nil
	}
	_ = c.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
	return c.conn.WriteJSON(v)
}

func (c *clientConn) close() {
	if c.closeFn != nil {
		c.closeFn()
	}
	if c.conn != nil {
		_ = c.conn.Close()
	}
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

// DeviceLogEntry stores a streamed log line emitted by a connected player or supervisor.
type DeviceLogEntry struct {
	DeviceID  string `json:"device_id,omitempty"`
	Timestamp string `json:"timestamp"`
	Level     string `json:"level"`
	Source    string `json:"source"`
	Message   string `json:"message"`
}

// ShellExecResult carries output from a device remote shell execution round-trip.
type ShellExecResult struct {
	RequestID  string `json:"request_id"`
	SessionID  string `json:"session_id,omitempty"`
	DeviceID   string `json:"device_id,omitempty"`
	Cwd        string `json:"cwd,omitempty"`
	ExitCode   int    `json:"exit_code"`
	Stdout     string `json:"stdout"`
	Stderr     string `json:"stderr"`
	DurationMs int64  `json:"duration_ms"`
	Truncated  bool   `json:"truncated,omitempty"`
	Error      string `json:"error,omitempty"`
}

// SupportBundleResult carries a base64-encoded diagnostic ZIP produced by a device.
type SupportBundleResult struct {
	RequestID string `json:"request_id"`
	Filename  string `json:"filename"`
	ZipB64    string `json:"zip_b64"`
	Error     string `json:"error,omitempty"`
}

// PTYOutputChunk carries streaming or polled terminal output from a device PTY session.
type PTYOutputChunk struct {
	RequestID string `json:"request_id,omitempty"`
	SessionID string `json:"session_id"`
	DeviceID  string `json:"device_id,omitempty"`
	Output    string `json:"output"`
	Closed    bool   `json:"closed,omitempty"`
	Error     string `json:"error,omitempty"`
}

type ptyBuffer struct {
	buf    string
	closed bool
}

// Hub manages real-time WebSocket connections for paired devices and web dashboard users.
type Hub struct {
	repo          *db.Repository
	logger        *slog.Logger
	mu            sync.RWMutex
	devices       map[string]*clientConn
	dashboards    map[*clientConn]struct{}
	streams       map[string]*LiveStreamSession
	deviceLogs    map[string][]DeviceLogEntry
	pendingShell  map[string]chan ShellExecResult
	pendingPTY    map[string]chan PTYOutputChunk
	ptyBuffers    map[string]*ptyBuffer
	pendingBundle map[string]chan SupportBundleResult
	onTamper      func(workspaceID, deviceID, deviceName string, alert protocol.TamperAlertPayload)
	onOffline     func(workspaceID, deviceID string)
}

// SetOnTamperAlert registers a callback invoked whenever a connected device emits a tamper_alert frame.
func (h *Hub) SetOnTamperAlert(fn func(workspaceID, deviceID, deviceName string, alert protocol.TamperAlertPayload)) {
	h.mu.Lock()
	h.onTamper = fn
	h.mu.Unlock()
}

// SetOnDeviceOffline registers a callback invoked whenever a device WebSocket disconnects cleanly.
func (h *Hub) SetOnDeviceOffline(fn func(workspaceID, deviceID string)) {
	h.mu.Lock()
	h.onOffline = fn
	h.mu.Unlock()
}

// NewHub initializes a WebSocket hub backed by repo.
func NewHub(repo *db.Repository, logger *slog.Logger) *Hub {
	if logger == nil {
		logger = slog.Default()
	}
	return &Hub{
		repo:          repo,
		logger:        logger,
		devices:       make(map[string]*clientConn),
		dashboards:    make(map[*clientConn]struct{}),
		streams:       make(map[string]*LiveStreamSession),
		deviceLogs:    make(map[string][]DeviceLogEntry),
		pendingShell:  make(map[string]chan ShellExecResult),
		pendingPTY:    make(map[string]chan PTYOutputChunk),
		ptyBuffers:    make(map[string]*ptyBuffer),
		pendingBundle: make(map[string]chan SupportBundleResult),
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

// RegisterVirtualDevice registers an E2E relay-tunneled virtual WebSocket connection for dev.
func (h *Hub) RegisterVirtualDevice(ctx context.Context, dev *db.Device, writeFn func(any) error, closeFn func()) func() {
	cc := &clientConn{writeFn: writeFn, closeFn: closeFn}
	h.mu.Lock()
	if prev, ok := h.devices[dev.ID]; ok {
		prev.close()
	}
	h.devices[dev.ID] = cc
	h.mu.Unlock()

	_ = h.repo.UpdateDeviceStatus(ctx, dev.ID, "online", "")
	h.BroadcastWorkspace(dev.WorkspaceID, "device_online", map[string]any{"device_id": dev.ID, "name": dev.Name})

	return func() {
		h.mu.Lock()
		if cur, ok := h.devices[dev.ID]; ok && cur == cc {
			delete(h.devices, dev.ID)
		}
		_, hadStream := h.streams[dev.ID]
		delete(h.streams, dev.ID)
		onOffline := h.onOffline
		h.mu.Unlock()
		if hadStream {
			h.BroadcastDashboardPermission(dev.WorkspaceID, rbac.PermDevicesStream, "live_stream_stopped", map[string]string{"device_id": dev.ID, "reason": "device_disconnected"})
		}
		_ = h.repo.UpdateDeviceStatus(context.Background(), dev.ID, "offline", "")
		h.BroadcastWorkspace(dev.WorkspaceID, "device_offline", map[string]any{"device_id": dev.ID})
		if onOffline != nil {
			onOffline(dev.WorkspaceID, dev.ID)
		}
	}
}

// RegisterDevice registers an authenticated paired device WebSocket and processes heartbeat/telemetry/tamper/live_frame messages.
func (h *Hub) RegisterDevice(ctx context.Context, dev *db.Device, conn *websocket.Conn) {
	cleanup := h.RegisterVirtualDevice(ctx, dev, nil, nil)
	// Attach the concrete WebSocket conn cleanly
	h.mu.Lock()
	if cur, ok := h.devices[dev.ID]; ok {
		cur.conn = conn
	}
	h.mu.Unlock()
	defer func() {
		cleanup()
		_ = conn.Close()
	}()

	for {
		var msg protocol.WSMessage
		if err := conn.ReadJSON(&msg); err != nil {
			return
		}
		h.HandleDeviceMessage(ctx, dev, msg)
	}
}

// HandleDeviceMessage processes a single decoded WSMessage from a direct or relay-tunneled device.
func (h *Hub) HandleDeviceMessage(ctx context.Context, dev *db.Device, msg protocol.WSMessage) {
	switch msg.Type {
	case "heartbeat":
		var hb struct {
			AppVersion     string                          `json:"app_version"`
			AudioTelemetry *protocol.AudioTelemetryPayload `json:"audio_telemetry,omitempty"`
		}
		telemetryToStore := ""
		if len(msg.Payload) > 0 && json.Unmarshal(msg.Payload, &hb) == nil {
			if cleanVer := hb.AppVersion; cleanVer != "" && cleanVer != dev.AppVersion {
				_ = h.repo.UpdateDeviceAppVersion(ctx, dev.ID, cleanVer)
				dev.AppVersion = cleanVer
			}
			if hb.AudioTelemetry != nil {
				merged := make(map[string]any)
				if freshDev, dErr := h.repo.GetDevice(ctx, dev.ID); dErr == nil && freshDev.TelemetryJSON != "" {
					_ = json.Unmarshal([]byte(freshDev.TelemetryJSON), &merged)
				} else if dev.TelemetryJSON != "" {
					_ = json.Unmarshal([]byte(dev.TelemetryJSON), &merged)
				}
				merged["audio_telemetry"] = hb.AudioTelemetry
				if rawMerged, mErr := json.Marshal(merged); mErr == nil {
					telemetryToStore = string(rawMerged)
					dev.TelemetryJSON = telemetryToStore
				}
			}
		}
		_ = h.repo.UpdateDeviceStatus(ctx, dev.ID, "online", telemetryToStore)
		if telemetryToStore != "" {
			h.BroadcastWorkspace(dev.WorkspaceID, "device_telemetry", map[string]any{
				"device_id": dev.ID,
				"telemetry": json.RawMessage(telemetryToStore),
			})
		}
	case "telemetry":
		_ = h.repo.UpdateDeviceStatus(ctx, dev.ID, "online", string(msg.Payload))
		var tel struct {
			AppVersion string                           `json:"app_version"`
			Outputs    []protocol.DisplayOutputTelemetry `json:"outputs"`
		}
		if len(msg.Payload) > 0 && json.Unmarshal(msg.Payload, &tel) == nil {
			if cleanVer := tel.AppVersion; cleanVer != "" && cleanVer != dev.AppVersion {
				_ = h.repo.UpdateDeviceAppVersion(ctx, dev.ID, cleanVer)
				dev.AppVersion = cleanVer
			}
			if len(tel.Outputs) > 0 {
				_ = h.repo.UpdateDisplayOutputTelemetry(ctx, dev.ID, tel.Outputs)
			}
		}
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
	case "shell_output":
		var res ShellExecResult
		if json.Unmarshal(msg.Payload, &res) == nil && res.RequestID != "" {
			res.DeviceID = dev.ID
			h.mu.RLock()
			ch := h.pendingShell[res.RequestID]
			h.mu.RUnlock()
			if ch != nil {
				select {
				case ch <- res:
				default:
				}
			}
			h.BroadcastDashboardPermission(dev.WorkspaceID, rbac.PermDevicesShell, "shell_output", res)
		}
	case "device_log":
		var batch struct {
			Entries []DeviceLogEntry `json:"entries"`
		}
		var entries []DeviceLogEntry
		if json.Unmarshal(msg.Payload, &batch) == nil && len(batch.Entries) > 0 {
			entries = batch.Entries
		} else {
			var single DeviceLogEntry
			if json.Unmarshal(msg.Payload, &single) == nil && single.Message != "" {
				entries = []DeviceLogEntry{single}
			}
		}
		if len(entries) > 0 {
			h.mu.Lock()
			for i := range entries {
				entries[i].DeviceID = dev.ID
			}
			buf := append(h.deviceLogs[dev.ID], entries...)
			if len(buf) > 200 {
				buf = buf[len(buf)-200:]
			}
			h.deviceLogs[dev.ID] = buf
			h.mu.Unlock()
			h.BroadcastDashboardPermission(dev.WorkspaceID, rbac.PermDevicesShell, "device_log", map[string]any{
				"device_id": dev.ID,
				"entries":   entries,
			})
		}
	case "support_bundle_ready":
		var res SupportBundleResult
		if json.Unmarshal(msg.Payload, &res) == nil && res.RequestID != "" {
			h.mu.RLock()
			ch := h.pendingBundle[res.RequestID]
			h.mu.RUnlock()
			if ch != nil {
				select {
				case ch <- res:
				default:
				}
			}
		}
	case "shell_pty_opened":
		var res PTYOutputChunk
		if json.Unmarshal(msg.Payload, &res) == nil && res.RequestID != "" {
			res.DeviceID = dev.ID
			h.mu.Lock()
			if res.SessionID != "" {
				h.ptyBuffers[res.SessionID] = &ptyBuffer{}
			}
			ch := h.pendingPTY[res.RequestID]
			h.mu.Unlock()
			if ch != nil {
				select {
				case ch <- res:
				default:
				}
			}
		}
	case "shell_pty_output":
		var chunk PTYOutputChunk
		if json.Unmarshal(msg.Payload, &chunk) == nil && chunk.SessionID != "" {
			chunk.DeviceID = dev.ID
			h.mu.Lock()
			pb := h.ptyBuffers[chunk.SessionID]
			if pb == nil {
				pb = &ptyBuffer{}
				h.ptyBuffers[chunk.SessionID] = pb
			}
			if chunk.Output != "" {
				pb.buf += chunk.Output
				if len(pb.buf) > 256*1024 {
					pb.buf = pb.buf[len(pb.buf)-128*1024:]
				}
			}
			if chunk.Closed {
				pb.closed = true
			}
			h.mu.Unlock()
			h.BroadcastDashboardPermission(dev.WorkspaceID, rbac.PermDevicesShell, "shell_pty_output", chunk)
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
		cc.close()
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

// ExecuteDeviceShell sends a remote shell command over the device WS tunnel and waits for stdout/stderr.
func (h *Hub) ExecuteDeviceShell(ctx context.Context, deviceID, command string, timeoutSec int) (*ShellExecResult, bool, error) {
	return h.ExecuteDeviceShellWithSession(ctx, deviceID, command, "", timeoutSec)
}

// ExecuteDeviceShellWithSession sends a stateful session remote shell command over the device WS tunnel.
func (h *Hub) ExecuteDeviceShellWithSession(ctx context.Context, deviceID, command, sessionID string, timeoutSec int) (*ShellExecResult, bool, error) {
	if timeoutSec <= 0 {
		timeoutSec = 10
	}
	if timeoutSec > 30 {
		timeoutSec = 30
	}
	reqID := "sh-" + randomStreamID()
	ch := make(chan ShellExecResult, 1)

	h.mu.Lock()
	h.pendingShell[reqID] = ch
	h.mu.Unlock()
	defer func() {
		h.mu.Lock()
		delete(h.pendingShell, reqID)
		h.mu.Unlock()
	}()

	payload := map[string]any{
		"request_id":  reqID,
		"command":     command,
		"timeout_sec": timeoutSec,
	}
	if sessionID != "" {
		payload["session_id"] = sessionID
	}
	if !h.SendToDevice(deviceID, "shell_exec", payload) {
		return nil, false, nil
	}

	waitCtx, cancel := context.WithTimeout(ctx, time.Duration(timeoutSec+3)*time.Second)
	defer cancel()
	select {
	case res := <-ch:
		return &res, true, nil
	case <-waitCtx.Done():
		return nil, true, waitCtx.Err()
	}
}

// OpenDevicePTY opens an interactive PTY shell session on deviceID over WS.
func (h *Hub) OpenDevicePTY(ctx context.Context, deviceID string, rows, cols int) (string, bool, error) {
	if rows <= 0 {
		rows = 24
	}
	if cols <= 0 {
		cols = 80
	}
	reqID := "ptyop-" + randomStreamID()
	ch := make(chan PTYOutputChunk, 1)
	h.mu.Lock()
	h.pendingPTY[reqID] = ch
	h.mu.Unlock()
	defer func() {
		h.mu.Lock()
		delete(h.pendingPTY, reqID)
		h.mu.Unlock()
	}()
	if !h.SendToDevice(deviceID, "shell_pty_open", map[string]any{
		"request_id": reqID,
		"rows":       rows,
		"cols":       cols,
	}) {
		return "", false, nil
	}
	waitCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	select {
	case res := <-ch:
		if res.Error != "" {
			return "", true, fmt.Errorf("%s", res.Error)
		}
		return res.SessionID, true, nil
	case <-waitCtx.Done():
		return "", true, waitCtx.Err()
	}
}

// SendDevicePTYInput relays interactive stdin bytes to an open device PTY session.
func (h *Hub) SendDevicePTYInput(deviceID, sessionID, data string) bool {
	return h.SendToDevice(deviceID, "shell_pty_input", map[string]any{
		"session_id": sessionID,
		"data":       data,
	})
}

// ResizeDevicePTY relays terminal window dimension updates to a device PTY session.
func (h *Hub) ResizeDevicePTY(deviceID, sessionID string, rows, cols int) bool {
	return h.SendToDevice(deviceID, "shell_pty_resize", map[string]any{
		"session_id": sessionID,
		"rows":       rows,
		"cols":       cols,
	})
}

// CloseDevicePTY closes a device interactive PTY session and clears buffered output.
func (h *Hub) CloseDevicePTY(deviceID, sessionID string) bool {
	h.mu.Lock()
	if pb, ok := h.ptyBuffers[sessionID]; ok {
		pb.closed = true
	}
	h.mu.Unlock()
	return h.SendToDevice(deviceID, "shell_pty_close", map[string]any{
		"session_id": sessionID,
	})
}

// DrainDevicePTY returns and clears pending output bytes buffered for sessionID.
func (h *Hub) DrainDevicePTY(sessionID string) (string, bool, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	pb, ok := h.ptyBuffers[sessionID]
	if !ok {
		return "", false, false
	}
	out := pb.buf
	pb.buf = ""
	closed := pb.closed
	if closed {
		delete(h.ptyBuffers, sessionID)
	}
	return out, closed, true
}

// SubscribeDeviceLogs asks a connected device to stream recent and live log entries over WebSocket.
func (h *Hub) SubscribeDeviceLogs(deviceID string, enabled bool) bool {
	return h.SendToDevice(deviceID, "logs_subscribe", map[string]any{
		"enabled": enabled,
		"tail":    200,
	})
}

// GetDeviceLogs returns buffered recent log entries received from deviceID.
func (h *Hub) GetDeviceLogs(deviceID string) []DeviceLogEntry {
	h.mu.RLock()
	defer h.mu.RUnlock()
	src := h.deviceLogs[deviceID]
	out := make([]DeviceLogEntry, len(src))
	copy(out, src)
	return out
}

// RequestSupportBundle requests a live diagnostic ZIP bundle from deviceID over WS.
func (h *Hub) RequestSupportBundle(ctx context.Context, deviceID string, timeout time.Duration) ([]byte, string, bool) {
	if timeout <= 0 {
		timeout = 3 * time.Second
	}
	reqID := "bnd-" + randomStreamID()
	ch := make(chan SupportBundleResult, 1)
	h.mu.Lock()
	h.pendingBundle[reqID] = ch
	h.mu.Unlock()
	defer func() {
		h.mu.Lock()
		delete(h.pendingBundle, reqID)
		h.mu.Unlock()
	}()

	if !h.SendToDevice(deviceID, "support_bundle_request", map[string]any{
		"request_id": reqID,
	}) {
		return nil, "", false
	}

	waitCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	select {
	case res := <-ch:
		if res.Error != "" || res.ZipB64 == "" {
			return nil, "", false
		}
		raw, err := base64.StdEncoding.DecodeString(res.ZipB64)
		if err != nil {
			return nil, "", false
		}
		name := res.Filename
		if name == "" {
			name = "support-bundle-" + deviceID + ".zip"
		}
		return raw, name, true
	case <-waitCtx.Done():
		return nil, "", false
	}
}

// ActiveConnectionCount returns the total number of active device + dashboard WebSocket connections.
func (h *Hub) ActiveConnectionCount() int {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return len(h.devices) + len(h.dashboards)
}
