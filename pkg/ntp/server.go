package ntp

import (
	"context"
	"net"
	"sync"
	"time"
)

// Server is an optional lightweight RFC 4330 SNTP v4 UDP server built into WhySignage
// so LAN-isolated digital signage fleets can synchronize UTC clocks without internet NTP.
type Server struct {
	addr string
	Now  func() time.Time

	mu sync.Mutex
	pc net.PacketConn
}

// NewServer constructs an SNTP v4 UDP server bound to addr (e.g. ":123" or "127.0.0.1:0").
func NewServer(addr string) *Server {
	return &Server{
		addr: addr,
		Now:  time.Now,
	}
}

// Start binds the UDP socket and serves SNTP v4 requests until ctx is cancelled or Close is called.
func (s *Server) Start(ctx context.Context) (net.Addr, error) {
	pc, err := net.ListenPacket("udp", s.addr)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	s.pc = pc
	s.mu.Unlock()

	go func() {
		<-ctx.Done()
		_ = pc.Close()
	}()
	go s.serve(pc)
	return pc.LocalAddr(), nil
}

// Close closes the underlying UDP PacketConn if running.
func (s *Server) Close() error {
	s.mu.Lock()
	pc := s.pc
	s.pc = nil
	s.mu.Unlock()
	if pc != nil {
		return pc.Close()
	}
	return nil
}

func (s *Server) serve(pc net.PacketConn) {
	buf := make([]byte, 128)
	for {
		n, remote, err := pc.ReadFrom(buf)
		if err != nil {
			return
		}
		if n < ntpPacketLen {
			continue
		}
		nowFn := s.Now
		if nowFn == nil {
			nowFn = time.Now
		}
		t2 := nowFn().UTC()

		resp := make([]byte, ntpPacketLen)
		resp[0] = 0x24 // LI=0, VN=4, Mode=4 (Server)
		resp[1] = 2    // Stratum 2 (secondary reference)
		resp[2] = buf[2]
		resp[3] = 0xec // Precision (~ -20 => ~1 us)

		// Copy client Transmit Timestamp -> Originate Timestamp
		copy(resp[24:32], buf[40:48])
		encodeNTPTimestamp(resp[16:24], t2)
		encodeNTPTimestamp(resp[32:40], t2)
		encodeNTPTimestamp(resp[40:48], nowFn().UTC())

		_, _ = pc.WriteTo(resp, remote)
	}
}
