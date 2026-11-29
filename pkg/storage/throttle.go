package storage

import (
	"context"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"
)

// DownloadWindowPolicy governs time windows and bandwidth limits for non-emergency media sync.
type DownloadWindowPolicy struct {
	WindowStartHHMM    string `json:"window_start_hhmm"`    // e.g. "22:00"; empty means always open
	WindowEndHHMM      string `json:"window_end_hhmm"`      // e.g. "06:00"
	TimeMode           string `json:"time_mode,omitempty"`  // "utc" or "local" (empty evaluates now as passed)
	MaxBytesPerSec     int64  `json:"max_bytes_per_sec"`    // 0 means unlimited
	BypassForEmergency bool   `json:"bypass_for_emergency"` // Priority 1 CAP / emergency assets bypass limits
	PauseOutsideWindow bool   `json:"pause_outside_window"` // Pause scheduled downloads outside window
}

func evalTimeInLocation(now time.Time, loc *time.Location, timeMode string) time.Time {
	switch strings.ToLower(strings.TrimSpace(timeMode)) {
	case "utc":
		return now.UTC()
	case "local":
		if loc == nil {
			loc = time.Local
		}
		return now.In(loc)
	default:
		return now
	}
}

// ParseHHMMMinutes parses an "HH:MM" clock value into minutes since midnight [0..1439].
func ParseHHMMMinutes(hhmm string) (int, error) {
	parts := strings.Split(strings.TrimSpace(hhmm), ":")
	if len(parts) != 2 {
		return 0, fmt.Errorf("invalid HH:MM value: %q", hhmm)
	}
	h, err := strconv.Atoi(parts[0])
	if err != nil || h < 0 || h > 23 {
		return 0, fmt.Errorf("invalid hour in %q", hhmm)
	}
	m, err := strconv.Atoi(parts[1])
	if err != nil || m < 0 || m > 59 {
		return 0, fmt.Errorf("invalid minute in %q", hhmm)
	}
	return h*60 + m, nil
}

// IsWindowOpen checks whether now falls inside [WindowStartHHMM, WindowEndHHMM) according to TimeMode.
// Supports overnight wrap-around windows such as 22:00 -> 06:00.
func (p DownloadWindowPolicy) IsWindowOpen(now time.Time) bool {
	return p.IsWindowOpenInLocation(now, time.Local)
}

// IsWindowOpenInLocation checks whether now falls inside [WindowStartHHMM, WindowEndHHMM) using loc when TimeMode is "local".
func (p DownloadWindowPolicy) IsWindowOpenInLocation(now time.Time, loc *time.Location) bool {
	if strings.TrimSpace(p.WindowStartHHMM) == "" || strings.TrimSpace(p.WindowEndHHMM) == "" {
		return true
	}
	start, err1 := ParseHHMMMinutes(p.WindowStartHHMM)
	end, err2 := ParseHHMMMinutes(p.WindowEndHHMM)
	if err1 != nil || err2 != nil || start == end {
		return true
	}
	eval := evalTimeInLocation(now, loc, p.TimeMode)
	cur := eval.Hour()*60 + eval.Minute()
	if start < end {
		return cur >= start && cur < end
	}
	// Overnight wrap (e.g. 22:00 to 06:00)
	return cur >= start || cur < end
}

// CanDownload reports whether a transfer is allowed under the policy at now.
func (p DownloadWindowPolicy) CanDownload(now time.Time, emergency bool) bool {
	return p.CanDownloadInLocation(now, time.Local, emergency)
}

// CanDownloadInLocation reports whether a transfer is allowed under the policy using loc when TimeMode is "local".
func (p DownloadWindowPolicy) CanDownloadInLocation(now time.Time, loc *time.Location, emergency bool) bool {
	if emergency && p.BypassForEmergency {
		return true
	}
	if !p.PauseOutsideWindow {
		return true
	}
	return p.IsWindowOpenInLocation(now, loc)
}

// EffectiveRate returns the byte/s cap for a transfer at now (0 means unlimited).
func (p DownloadWindowPolicy) EffectiveRate(now time.Time, emergency bool) int64 {
	if emergency && p.BypassForEmergency {
		return 0
	}
	if !p.PauseOutsideWindow && strings.TrimSpace(p.WindowStartHHMM) != "" && strings.TrimSpace(p.WindowEndHHMM) != "" && p.IsWindowOpen(now) {
		return 0
	}
	if p.MaxBytesPerSec <= 0 {
		return 0
	}
	return p.MaxBytesPerSec
}

type throttledReader struct {
	ctx         context.Context
	r           io.Reader
	bytesPerSec int64
	startedAt   time.Time
	bytesRead   int64
}

// NewThrottledReader wraps r so sustained throughput does not exceed bytesPerSec.
// When bytesPerSec <= 0, r is returned unwrapped.
func NewThrottledReader(ctx context.Context, r io.Reader, bytesPerSec int64) io.Reader {
	if bytesPerSec <= 0 {
		return r
	}
	return &throttledReader{
		ctx:         ctx,
		r:           r,
		bytesPerSec: bytesPerSec,
	}
}

func (t *throttledReader) Read(p []byte) (int, error) {
	if err := t.ctx.Err(); err != nil {
		return 0, err
	}
	if t.startedAt.IsZero() {
		t.startedAt = time.Now()
	}

	// Keep each chunk small enough that pacing stays smooth.
	chunkCap := int(t.bytesPerSec / 10)
	if chunkCap < 1024 {
		chunkCap = 1024
	}
	if len(p) > chunkCap {
		p = p[:chunkCap]
	}

	n, err := t.r.Read(p)
	if n > 0 {
		t.bytesRead += int64(n)
		expectedElapsed := time.Duration(float64(t.bytesRead) / float64(t.bytesPerSec) * float64(time.Second))
		actualElapsed := time.Since(t.startedAt)
		if wait := expectedElapsed - actualElapsed; wait > time.Millisecond {
			timer := time.NewTimer(wait)
			select {
			case <-t.ctx.Done():
				timer.Stop()
				return n, t.ctx.Err()
			case <-timer.C:
			}
		}
	}
	return n, err
}
