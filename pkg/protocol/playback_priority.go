package protocol

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

const (
	PriorityEmergency = 1
	PriorityTrigger   = 2
	PriorityTimedSlot = 3
	PriorityBase      = 4
	PriorityFallback  = 5
)

// PlaybackDecision identifies what content should render in a zone at nowUTC.
type PlaybackDecision struct {
	Priority     int               `json:"priority"`
	Source       string            `json:"source"` // "emergency", "trigger", "timed_slot", "playlist", "fallback"
	Override     *ZoneOverrideSpec `json:"override,omitempty"`
	PlaylistItem *PlaylistItemSpec `json:"playlist_item,omitempty"`
	SeekOffsetMs int64             `json:"seek_offset_ms"`
}

// ResolveZonePlayback evaluates Priority 1..5 deterministically for a zone at nowUTC.
func ResolveZonePlayback(nowUTC time.Time, zoneID string, overrides []ZoneOverrideSpec, basePlaylist *PlaylistSpec) PlaybackDecision {
	nowUTC = nowUTC.UTC()

	// Collect matching active overrides for this zone (or "*" wildcard for emergency full-screen)
	var matching []ZoneOverrideSpec
	for _, ov := range overrides {
		if !ov.Enabled {
			continue
		}
		if ov.ZoneID != zoneID && ov.ZoneID != "*" {
			continue
		}
		if isOverrideActive(nowUTC, ov) {
			matching = append(matching, ov)
		}
	}

	if len(matching) > 0 {
		sort.SliceStable(matching, func(i, j int) bool {
			return matching[i].Priority < matching[j].Priority
		})
		top := matching[0]
		src := "timed_slot"
		switch top.Priority {
		case PriorityEmergency:
			src = "emergency"
		case PriorityTrigger:
			src = "trigger"
		}
		return PlaybackDecision{
			Priority: top.Priority,
			Source:   src,
			Override: &top,
		}
	}

	if basePlaylist != nil && len(basePlaylist.Items) > 0 {
		activeItems := make([]PlaylistItemSpec, 0, len(basePlaylist.Items))
		for _, it := range basePlaylist.Items {
			if isPlaylistItemActive(nowUTC, it) {
				activeItems = append(activeItems, it)
			}
		}
		if len(activeItems) > 0 {
			if basePlaylist.SyncEnabled {
				syncItems := make([]SyncItem, len(activeItems))
				for i, it := range activeItems {
					dur := it.DurationMs
					if dur <= 0 {
						dur = 10000
					}
					syncItems[i] = SyncItem{ID: it.ID, DurationMs: dur}
				}
				if st, err := ComputePlaybackState(nowUTC.UnixMilli(), basePlaylist.EpochAnchorMs, syncItems, 2000); err == nil {
					it := activeItems[st.ItemIndex]
					return PlaybackDecision{
						Priority:     PriorityBase,
						Source:       "playlist",
						PlaylistItem: &it,
						SeekOffsetMs: st.SeekOffsetMs,
					}
				}
			}
			it := activeItems[0]
			return PlaybackDecision{
				Priority:     PriorityBase,
				Source:       "playlist",
				PlaylistItem: &it,
			}
		}
	}

	return PlaybackDecision{
		Priority: PriorityFallback,
		Source:   "fallback",
	}
}

func isPlaylistItemActive(nowUTC time.Time, item PlaylistItemSpec) bool {
	if item.ScheduleRule == nil {
		return true
	}
	rule := item.ScheduleRule
	ymd := nowUTC.Format("2006-01-02")
	if rule.StartDate != "" && ymd < rule.StartDate {
		return false
	}
	if rule.EndDate != "" && ymd > rule.EndDate {
		return false
	}
	if len(rule.DaysOfWeek) > 0 {
		wd := int(nowUTC.Weekday())
		matched := false
		for _, allowed := range rule.DaysOfWeek {
			if allowed == wd {
				matched = true
				break
			}
		}
		if !matched {
			return false
		}
	}
	if rule.StartHHMM != "" && rule.EndHHMM != "" {
		hhmm := fmt.Sprintf("%02d:%02d", nowUTC.Hour(), nowUTC.Minute())
		if rule.StartHHMM <= rule.EndHHMM {
			if hhmm < rule.StartHHMM || hhmm >= rule.EndHHMM {
				return false
			}
		} else {
			if hhmm < rule.StartHHMM && hhmm >= rule.EndHHMM {
				return false
			}
		}
	}
	return true
}

func isOverrideActive(nowUTC time.Time, ov ZoneOverrideSpec) bool {
	if ov.StartTimeUTC != "" {
		start, err := time.Parse(time.RFC3339, ov.StartTimeUTC)
		if err != nil || nowUTC.Before(start.UTC()) {
			return false
		}
	}
	if ov.EndTimeUTC != "" {
		end, err := time.Parse(time.RFC3339, ov.EndTimeUTC)
		if err != nil || !nowUTC.Before(end.UTC()) {
			return false
		}
	}
	switch strings.ToLower(strings.TrimSpace(ov.RecurrenceRule)) {
	case "weekdays":
		wd := nowUTC.Weekday()
		if wd == time.Saturday || wd == time.Sunday {
			return false
		}
	}
	if ov.DailyStartHHMM != "" && ov.DailyEndHHMM != "" {
		hhmm := fmt.Sprintf("%02d:%02d", nowUTC.Hour(), nowUTC.Minute())
		if ov.DailyStartHHMM <= ov.DailyEndHHMM {
			if hhmm < ov.DailyStartHHMM || hhmm >= ov.DailyEndHHMM {
				return false
			}
		} else {
			// Overnight window (e.g. 22:00 - 06:00)
			if hhmm < ov.DailyStartHHMM && hhmm >= ov.DailyEndHHMM {
				return false
			}
		}
	}
	return true
}
