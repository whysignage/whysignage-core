package ntp

import (
	"context"
	"encoding/binary"
	"errors"
	"net"
	"time"
)

const (
	// DriftWarningThreshold triggers an NTP drift warning when offset exceeds ±50ms (Req. 15).
	DriftWarningThreshold = 50 * time.Millisecond

	ntpEpochOffset = 2208988800 // Seconds between 1900-01-01 and 1970-01-01
	ntpPacketLen   = 48
)

// Sample captures a single SNTP v4 measurement.
type Sample struct {
	Server       string        `json:"server"`
	Offset       time.Duration `json:"offset_ns"`
	OffsetMs     int64         `json:"offset_ms"`
	RTT          time.Duration `json:"rtt_ns"`
	DriftWarning bool          `json:"drift_warning"`
	MeasuredAt   time.Time     `json:"measured_at"`
}

// Client queries an SNTP v4 server to estimate UTC clock offset.
type Client struct {
	Now func() time.Time
}

// NewClient creates an SNTP client using time.Now.
func NewClient() *Client {
	return &Client{Now: time.Now}
}

// Query queries hostPort (e.g. "pool.ntp.org:123") via UDP SNTP v4.
func (c *Client) Query(ctx context.Context, hostPort string) (Sample, error) {
	if hostPort == "" {
		hostPort = "pool.ntp.org:123"
	}
	nowFn := c.Now
	if nowFn == nil {
		nowFn = time.Now
	}

	dialer := net.Dialer{Timeout: 3 * time.Second}
	conn, err := dialer.DialContext(ctx, "udp", hostPort)
	if err != nil {
		return Sample{}, err
	}
	defer conn.Close()

	if dl, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(dl)
	} else {
		_ = conn.SetDeadline(time.Now().Add(3 * time.Second))
	}

	req := make([]byte, ntpPacketLen)
	req[0] = 0x23 // LI=0, VN=4, Mode=3 (Client)

	t1 := nowFn().UTC()
	encodeNTPTimestamp(req[40:48], t1)

	if _, err := conn.Write(req); err != nil {
		return Sample{}, err
	}

	resp := make([]byte, ntpPacketLen)
	n, err := conn.Read(resp)
	if err != nil {
		return Sample{}, err
	}
	if n < ntpPacketLen {
		return Sample{}, errors.New("short ntp response packet")
	}
	stratum := resp[1]
	if stratum == 0 || stratum > 15 {
		return Sample{}, errors.New("invalid or kiss-of-death ntp stratum 0 response")
	}
	t4 := nowFn().UTC()

	t2 := decodeNTPTimestamp(resp[32:40])
	t3 := decodeNTPTimestamp(resp[40:48])

	// Standard SNTP offset = ((T2 - T1) + (T3 - T4)) / 2
	offset := (t2.Sub(t1) + t3.Sub(t4)) / 2
	rtt := t4.Sub(t1) - t3.Sub(t2)
	absOffset := offset
	if absOffset < 0 {
		absOffset = -absOffset
	}

	return Sample{
		Server:       hostPort,
		Offset:       offset,
		OffsetMs:     offset.Milliseconds(),
		RTT:          rtt,
		DriftWarning: absOffset > DriftWarningThreshold,
		MeasuredAt:   t4,
	}, nil
}

func encodeNTPTimestamp(dst []byte, t time.Time) {
	secs := uint32(t.Unix() + ntpEpochOffset)
	frac := uint32((uint64(t.Nanosecond()) << 32) / 1_000_000_000)
	binary.BigEndian.PutUint32(dst[0:4], secs)
	binary.BigEndian.PutUint32(dst[4:8], frac)
}

func decodeNTPTimestamp(src []byte) time.Time {
	secs := binary.BigEndian.Uint32(src[0:4])
	frac := binary.BigEndian.Uint32(src[4:8])
	unixSec := int64(secs) - ntpEpochOffset
	nsec := (int64(frac) * 1_000_000_000) >> 32
	return time.Unix(unixSec, nsec).UTC()
}
