package pqc

import (
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"log/slog"
	"net/http"
	"sync"
	"sync/atomic"
)

// CurvePreferences returns the preferred FIPS 203 Hybrid Post-Quantum TLS 1.3 group order
// (X25519MLKEM768 first, falling back to classical X25519/P-256 for older TLS 1.3 clients).
func CurvePreferences() []tls.CurveID {
	return []tls.CurveID{
		tls.X25519MLKEM768,
		tls.X25519,
		tls.CurveP256,
	}
}

// ServerTLSConfig builds a server TLS configuration preferring X25519MLKEM768.
func ServerTLSConfig(allowLegacyTLS12 bool, certs ...tls.Certificate) *tls.Config {
	minVer := uint16(tls.VersionTLS13)
	if allowLegacyTLS12 {
		minVer = tls.VersionTLS12
	}
	return &tls.Config{
		MinVersion:       minVer,
		Certificates:     certs,
		CurvePreferences: CurvePreferences(),
	}
}

// M2MClientTLSConfig builds a strict TLS 1.3 client configuration preferring X25519MLKEM768
// for service-to-service (Server -> Relay, Webhooks, Federation) traffic.
func M2MClientTLSConfig(rootCAs *x509.CertPool) *tls.Config {
	return &tls.Config{
		MinVersion:       tls.VersionTLS13,
		RootCAs:          rootCAs,
		CurvePreferences: CurvePreferences(),
	}
}

// IsPostQuantumKEM returns true when the negotiated TLS key exchange group is hybrid PQ X25519MLKEM768.
func IsPostQuantumKEM(id tls.CurveID) bool {
	return id == tls.X25519MLKEM768
}

// CurveName formats tls.CurveID cleanly for telemetry & structured logs.
func CurveName(id tls.CurveID) string {
	switch id {
	case tls.X25519MLKEM768:
		return "X25519MLKEM768"
	case tls.X25519:
		return "X25519"
	case tls.CurveP256:
		return "P-256"
	case tls.CurveP384:
		return "P-384"
	case tls.CurveP521:
		return "P-521"
	case 0:
		return "plaintext"
	default:
		return fmt.Sprintf("0x%04x", uint16(id))
	}
}

// TLSStatsSnapshot captures live hybrid PQ TLS handshake telemetry.
type TLSStatsSnapshot struct {
	TotalConnections    uint64            `json:"total_connections"`
	PQCConnections      uint64            `json:"pqc_connections"`
	PQCRatioPercent     float64           `json:"pqc_ratio_percent"`
	PreferredGroup      string            `json:"preferred_group"`
	ByCurve             map[string]uint64 `json:"by_curve"`
	LastNegotiatedCurve string            `json:"last_negotiated_curve,omitempty"`
}

// TLSStats records negotiated TLS CurveID distribution across inbound & outbound connections.
type TLSStats struct {
	total uint64
	pqc   uint64

	mu        sync.Mutex
	byCurve   map[string]uint64
	lastCurve string
}

func NewTLSStats() *TLSStats {
	return &TLSStats{byCurve: make(map[string]uint64)}
}

// ObserveConnectionState records cs.CurveID (no-op when cs is nil).
func (s *TLSStats) ObserveConnectionState(cs *tls.ConnectionState, logger *slog.Logger) {
	if s == nil || cs == nil {
		return
	}
	name := CurveName(cs.CurveID)
	atomic.AddUint64(&s.total, 1)
	if IsPostQuantumKEM(cs.CurveID) {
		atomic.AddUint64(&s.pqc, 1)
	}
	s.mu.Lock()
	if s.byCurve == nil {
		s.byCurve = make(map[string]uint64)
	}
	s.byCurve[name]++
	s.lastCurve = name
	s.mu.Unlock()
	if logger != nil {
		logger.Debug("tls connection observed",
			"tls_version", cs.Version,
			"curve_id", name,
			"pq_hybrid", IsPostQuantumKEM(cs.CurveID),
		)
	}
}

func (s *TLSStats) Snapshot() TLSStatsSnapshot {
	if s == nil {
		return TLSStatsSnapshot{
			PreferredGroup: "X25519MLKEM768",
			ByCurve:        map[string]uint64{},
		}
	}
	total := atomic.LoadUint64(&s.total)
	pqcCnt := atomic.LoadUint64(&s.pqc)
	ratio := 0.0
	if total > 0 {
		ratio = (float64(pqcCnt) / float64(total)) * 100.0
	}
	s.mu.Lock()
	byCurveCopy := make(map[string]uint64, len(s.byCurve))
	for k, v := range s.byCurve {
		byCurveCopy[k] = v
	}
	last := s.lastCurve
	s.mu.Unlock()
	return TLSStatsSnapshot{
		TotalConnections:    total,
		PQCConnections:      pqcCnt,
		PQCRatioPercent:     ratio,
		PreferredGroup:      "X25519MLKEM768",
		ByCurve:             byCurveCopy,
		LastNegotiatedCurve: last,
	}
}

// HTTPMiddleware instruments HTTP/WSS requests terminated over Go TLS listeners with CurveID telemetry.
func HTTPMiddleware(next http.Handler, stats *TLSStats, logger *slog.Logger) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.TLS != nil {
			stats.ObserveConnectionState(r.TLS, logger)
			w.Header().Set("X-WhySignage-TLS-Group", CurveName(r.TLS.CurveID))
		}
		next.ServeHTTP(w, r)
	})
}
