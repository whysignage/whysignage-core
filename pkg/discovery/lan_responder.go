package discovery

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"os"
	"strings"
)

const (
	ProtocolVersion = "whysignage-lan-v1"
	DefaultPort     = 47891
)

// ProbePacket is sent via UDP broadcast or loopback by a player looking for a matching Server ID.
type ProbePacket struct {
	Type     string `json:"type"`
	Protocol string `json:"protocol"`
	ServerID string `json:"server_id"`
	Nonce    string `json:"nonce,omitempty"`
}

// OfferPacket is unicast back only when ServerID matches the local workspace.
type OfferPacket struct {
	Type     string   `json:"type"`
	Protocol string   `json:"protocol"`
	ServerID string   `json:"server_id"`
	Nonce    string   `json:"nonce,omitempty"`
	Scheme   string   `json:"scheme"`
	Port     int      `json:"port"`
	Hostname string   `json:"hostname,omitempty"`
	IPs      []string `json:"ips,omitempty"`
}

// LANResponder listens on UDP for Zero-Config player discovery probes matching a known Server ID.
type LANResponder struct {
	ListenAddr    string
	HTTPPort      int
	Scheme        string
	MatchServerID func(ctx context.Context, serverID string) bool
	Logger        *slog.Logger
}

func NewLANResponder(
	listenAddr string,
	httpPort int,
	scheme string,
	matchServerID func(ctx context.Context, serverID string) bool,
	logger *slog.Logger,
) *LANResponder {
	if strings.TrimSpace(listenAddr) == "" {
		listenAddr = ":47891"
	}
	if strings.TrimSpace(scheme) == "" {
		scheme = "http"
	}
	return &LANResponder{
		ListenAddr:    listenAddr,
		HTTPPort:      httpPort,
		Scheme:        scheme,
		MatchServerID: matchServerID,
		Logger:        logger,
	}
}

func (r *LANResponder) Start(ctx context.Context) (*net.UDPAddr, error) {
	if r.MatchServerID == nil || r.HTTPPort <= 0 || r.HTTPPort > 65535 {
		return nil, errors.New("invalid LAN responder configuration")
	}
	pc, err := net.ListenPacket("udp4", r.ListenAddr)
	if err != nil {
		return nil, err
	}
	boundAddr, _ := pc.LocalAddr().(*net.UDPAddr)

	go func() {
		<-ctx.Done()
		_ = pc.Close()
	}()

	go r.serve(ctx, pc)
	return boundAddr, nil
}

func (r *LANResponder) serve(ctx context.Context, pc net.PacketConn) {
	buf := make([]byte, 1024)
	for {
		n, remoteAddr, err := pc.ReadFrom(buf)
		if err != nil {
			if ctx.Err() != nil || errors.Is(err, net.ErrClosed) {
				return
			}
			continue
		}
		r.handleDatagram(ctx, pc, remoteAddr, buf[:n])
	}
}

func (r *LANResponder) handleDatagram(
	ctx context.Context,
	pc net.PacketConn,
	remoteAddr net.Addr,
	payload []byte,
) {
	var probe ProbePacket
	if err := json.Unmarshal(payload, &probe); err != nil {
		return
	}
	if probe.Type != "discover" || probe.Protocol != ProtocolVersion {
		return
	}
	serverID := strings.ToLower(strings.TrimSpace(probe.ServerID))
	if serverID == "" || len(probe.Nonce) > 64 {
		return
	}
	if !r.MatchServerID(ctx, serverID) {
		// Silently ignore non-matching queries so servers cannot be enumerated blindly.
		return
	}
	hostname, _ := os.Hostname()
	offer := OfferPacket{
		Type:     "offer",
		Protocol: ProtocolVersion,
		ServerID: serverID,
		Nonce:    probe.Nonce,
		Scheme:   r.Scheme,
		Port:     r.HTTPPort,
		Hostname: hostname,
		IPs:      localIPv4Addresses(),
	}
	raw, err := json.Marshal(offer)
	if err != nil {
		return
	}
	if _, err := pc.WriteTo(raw, remoteAddr); err != nil && r.Logger != nil {
		r.Logger.Debug("failed to send LAN discovery offer", "remote", remoteAddr.String(), "err", err)
	}
}

func localIPv4Addresses() []string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	seen := make(map[string]struct{})
	var out []string
	for _, iface := range ifaces {
		if (iface.Flags&net.FlagUp) == 0 || (iface.Flags&net.FlagLoopback) != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			var ip net.IP
			switch v := a.(type) {
			case *net.IPNet:
				ip = v.IP
			case *net.IPAddr:
				ip = v.IP
			}
			ip4 := ip.To4()
			if ip4 == nil || ip4.IsLoopback() || ip4.IsLinkLocalUnicast() {
				continue
			}
			s := ip4.String()
			if _, ok := seen[s]; !ok {
				seen[s] = struct{}{}
				out = append(out, s)
			}
		}
	}
	return out
}
