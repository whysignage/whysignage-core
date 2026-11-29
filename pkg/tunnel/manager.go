package tunnel

import (
	"context"
	"log/slog"
	"net/http"
	"sort"
	"strings"
	"sync"
)

// Manager maintains outbound authenticated relay connectors across all tenant workspaces.
type Manager struct {
	relayURL   string
	handler    http.Handler
	wsOpener   VirtualWSOpener
	logger     *slog.Logger
	mu         sync.Mutex
	connectors map[string]*Connector
}

// SetVirtualWSOpener registers a callback propagated to all tenant connectors for tunneled device WebSockets.
func (m *Manager) SetVirtualWSOpener(fn VirtualWSOpener) {
	m.mu.Lock()
	m.wsOpener = fn
	for _, c := range m.connectors {
		c.SetVirtualWSOpener(fn)
	}
	m.mu.Unlock()
}

// NewManager constructs a multi-tenant relay tunnel manager.
func NewManager(relayURL string, handler http.Handler, logger *slog.Logger) *Manager {
	if logger == nil {
		logger = slog.Default()
	}
	return &Manager{
		relayURL:   strings.TrimSpace(relayURL),
		handler:    handler,
		logger:     logger,
		connectors: make(map[string]*Connector),
	}
}

// EnsureIdentity starts an outbound relay Connector for the given tenant Identity if not already running.
func (m *Manager) EnsureIdentity(ctx context.Context, id Identity) error {
	if m.relayURL == "" || strings.TrimSpace(id.ServerID) == "" {
		return nil
	}
	m.mu.Lock()
	if _, exists := m.connectors[id.ServerID]; exists {
		m.mu.Unlock()
		return nil
	}
	conn, err := NewConnector(m.relayURL, id, m.handler, m.logger)
	if err != nil {
		m.mu.Unlock()
		return err
	}
	if m.wsOpener != nil {
		conn.SetVirtualWSOpener(m.wsOpener)
	}
	m.connectors[id.ServerID] = conn
	m.mu.Unlock()

	go conn.Run(ctx)
	return nil
}

// Count returns the number of active tenant relay connectors managed by this instance.
func (m *Manager) Count() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.connectors)
}

// ServerIDs returns the sorted list of registered server IDs managed by this instance.
func (m *Manager) ServerIDs() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]string, 0, len(m.connectors))
	for id := range m.connectors {
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}
