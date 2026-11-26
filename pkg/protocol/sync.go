package protocol

import "errors"

// SyncItem represents a playlist entry participating in deterministic NTP/Epoch synchronization.
type SyncItem struct {
	ID         string `json:"id"`
	DurationMs int64  `json:"duration_ms"`
}

// SyncPlaybackState describes the deterministic playback position at a given UTC timestamp.
type SyncPlaybackState struct {
	CycleDurationMs int64 `json:"cycle_duration_ms"`
	CyclePositionMs int64 `json:"cycle_position_ms"`
	ItemIndex       int   `json:"item_index"`
	SeekOffsetMs    int64 `json:"seek_offset_ms"`
	RemainingMs     int64 `json:"remaining_ms"`
	NextItemIndex   int   `json:"next_item_index"`
	ShouldPrebuffer bool  `json:"should_prebuffer"`
}

// ComputePlaybackState deterministically resolves active item, seek offset, and prebuffer trigger from UTC time.
func ComputePlaybackState(nowUTCMs, epochAnchorMs int64, items []SyncItem, prebufferWindowMs int64) (SyncPlaybackState, error) {
	if len(items) == 0 {
		return SyncPlaybackState{}, errors.New("sync playlist has no items")
	}
	var totalDuration int64
	for _, item := range items {
		if item.DurationMs <= 0 {
			return SyncPlaybackState{}, errors.New("all sync items must have positive duration_ms")
		}
		totalDuration += item.DurationMs
	}

	delta := nowUTCMs - epochAnchorMs
	cyclePos := ((delta % totalDuration) + totalDuration) % totalDuration

	var elapsed int64
	for idx, item := range items {
		itemEnd := elapsed + item.DurationMs
		if cyclePos < itemEnd {
			seekOffset := cyclePos - elapsed
			remaining := itemEnd - cyclePos
			nextIdx := (idx + 1) % len(items)
			return SyncPlaybackState{
				CycleDurationMs: totalDuration,
				CyclePositionMs: cyclePos,
				ItemIndex:       idx,
				SeekOffsetMs:    seekOffset,
				RemainingMs:     remaining,
				NextItemIndex:   nextIdx,
				ShouldPrebuffer: prebufferWindowMs > 0 && remaining <= prebufferWindowMs,
			}, nil
		}
		elapsed = itemEnd
	}

	return SyncPlaybackState{}, errors.New("unreachable cycle state")
}

// ComputePlaybackRate returns a micro-adjustment factor in [0.995, 1.005] when drift exceeds ±40ms.
func ComputePlaybackRate(actualOffsetMs, expectedOffsetMs int64) float64 {
	drift := expectedOffsetMs - actualOffsetMs
	if drift >= -40 && drift <= 40 {
		return 1.0
	}
	// Proportional nudge capped at ±0.5% to stay imperceptible.
	adj := float64(drift) / 10000.0
	if adj > 0.005 {
		adj = 0.005
	} else if adj < -0.005 {
		adj = -0.005
	}
	return 1.0 + adj
}
