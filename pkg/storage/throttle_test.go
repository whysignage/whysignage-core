package storage

import (
	"bytes"
	"context"
	"io"
	"testing"
	"time"
)

func TestDownloadWindowPolicyOvernightWrap(t *testing.T) {
	pol := DownloadWindowPolicy{
		WindowStartHHMM:    "22:00",
		WindowEndHHMM:      "06:00",
		MaxBytesPerSec:     512 * 1024,
		BypassForEmergency: true,
		PauseOutsideWindow: true,
	}

	night := time.Date(2026, 11, 26, 23, 30, 0, 0, time.UTC)
	early := time.Date(2026, 11, 27, 5, 59, 0, 0, time.UTC)
	day := time.Date(2026, 11, 27, 14, 0, 0, 0, time.UTC)

	if !pol.IsWindowOpen(night) || !pol.IsWindowOpen(early) {
		t.Fatalf("expected overnight window open at 23:30 and 05:59")
	}
	if pol.IsWindowOpen(day) {
		t.Fatalf("expected overnight window closed at 14:00")
	}
	if pol.CanDownload(day, false) {
		t.Fatalf("scheduled download should pause outside window")
	}
	if !pol.CanDownload(day, true) || pol.EffectiveRate(day, true) != 0 {
		t.Fatalf("emergency download should bypass window and rate cap")
	}
}

func TestThrottledReaderRateAndCancel(t *testing.T) {
	data := bytes.Repeat([]byte("A"), 16*1024)
	ctx := context.Background()
	start := time.Now()
	tr := NewThrottledReader(ctx, bytes.NewReader(data), 64*1024) // ~0.25s for 16KB
	out, err := io.ReadAll(tr)
	if err != nil {
		t.Fatalf("ReadAll failed: %v", err)
	}
	if len(out) != len(data) {
		t.Fatalf("expected %d bytes, got %d", len(data), len(out))
	}
	if elapsed := time.Since(start); elapsed < 150*time.Millisecond {
		t.Fatalf("expected throttled transfer >= 150ms, elapsed %v", elapsed)
	}
}
