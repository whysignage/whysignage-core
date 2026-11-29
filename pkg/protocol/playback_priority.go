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

// NormalizeTimeMode normalizes schedule timezone evaluation mode to "utc" (default) or "local".
func NormalizeTimeMode(raw string) string {
	if strings.EqualFold(strings.TrimSpace(raw), "local") {
		return "local"
	}
	return "utc"
}

func evalClockForMode(now time.Time, loc *time.Location, timeMode string) time.Time {
	if NormalizeTimeMode(timeMode) == "local" {
		if loc == nil {
			loc = time.Local
		}
		return now.In(loc)
	}
	return now.UTC()
}

// PlaybackDecision identifies what content should render in a zone at nowUTC.
type PlaybackDecision struct {
	Priority     int               `json:"priority"`
	Source       string            `json:"source"` // "emergency", "trigger", "timed_slot", "playlist", "fallback"
	Override     *ZoneOverrideSpec `json:"override,omitempty"`
	PlaylistItem *PlaylistItemSpec `json:"playlist_item,omitempty"`
	SeekOffsetMs int64             `json:"seek_offset_ms"`
}

// ResolveZonePlayback evaluates Priority 1..5 deterministically for a zone at nowUTC (using time.Local for "local" schedules).
func ResolveZonePlayback(nowUTC time.Time, zoneID string, overrides []ZoneOverrideSpec, basePlaylist *PlaylistSpec) PlaybackDecision {
	return ResolveZonePlaybackInLocation(nowUTC, time.Local, zoneID, overrides, basePlaylist)
}

// ResolveZonePlaybackInLocation evaluates Priority 1..5 deterministically with an explicit display timezone location.
func ResolveZonePlaybackInLocation(now time.Time, loc *time.Location, zoneID string, overrides []ZoneOverrideSpec, basePlaylist *PlaylistSpec) PlaybackDecision {
	return ResolveZonePlaybackWithAssets(now, loc, zoneID, overrides, basePlaylist, nil)
}

// ParseAssetTimestampUTC parses an RFC3339 or ISO date/datetime string into UTC.
func ParseAssetTimestampUTC(raw string) (time.Time, bool) {
	v := strings.TrimSpace(raw)
	if v == "" {
		return time.Time{}, false
	}
	for _, layout := range []string{
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02T15:04:05Z",
		"2006-01-02T15:04:05",
		"2006-01-02T15:04",
		"2006-01-02",
	} {
		if t, err := time.Parse(layout, v); err == nil {
			return t.UTC(), true
		}
	}
	return time.Time{}, false
}

// IsAssetValidAt reports whether an asset is within its native valid_from / expires_at window at nowUTC.
func IsAssetValidAt(nowUTC time.Time, asset AssetSpec) bool {
	if vf, ok := ParseAssetTimestampUTC(asset.ValidFrom); ok {
		if nowUTC.Before(vf) {
			return false
		}
	}
	if exp, ok := ParseAssetTimestampUTC(asset.ExpiresAt); ok {
		if !nowUTC.Before(exp) {
			return false
		}
	}
	return true
}

// ResolveZonePlaybackWithAssets evaluates Priority 1..5 deterministically while enforcing
// native asset lifecycle windows (valid_from / expires_at) when assetsByID is non-nil.
func ResolveZonePlaybackWithAssets(now time.Time, loc *time.Location, zoneID string, overrides []ZoneOverrideSpec, basePlaylist *PlaylistSpec, assetsByID map[string]AssetSpec) PlaybackDecision {
	nowUTC := now.UTC()

	// Collect matching active overrides for this zone (or "*" wildcard for emergency full-screen)
	var matching []ZoneOverrideSpec
	for _, ov := range overrides {
		if !ov.Enabled {
			continue
		}
		if ov.ZoneID != zoneID && ov.ZoneID != "*" {
			continue
		}
		if assetsByID != nil && ov.MediaID != "" {
			if asset, ok := assetsByID[ov.MediaID]; ok && !IsAssetValidAt(nowUTC, asset) {
				continue
			}
		}
		if isOverrideActiveInLocation(nowUTC, loc, ov) {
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
			if !IsPlaylistItemActiveInLocation(nowUTC, loc, it) {
				continue
			}
			if assetsByID != nil && it.MediaID != "" {
				if asset, ok := assetsByID[it.MediaID]; ok && !IsAssetValidAt(nowUTC, asset) {
					continue
				}
			}
			activeItems = append(activeItems, it)
		}
		if len(activeItems) > 0 {
			sort.SliceStable(activeItems, func(i, j int) bool {
				return activeItems[i].Order < activeItems[j].Order
			})
			if basePlaylist.SyncEnabled {
				firstInfIdx := -1
				for i, it := range activeItems {
					if it.Infinite {
						firstInfIdx = i
						break
					}
				}
				if firstInfIdx >= 0 {
					var prefixMs int64
					for i := 0; i < firstInfIdx; i++ {
						dur := activeItems[i].DurationMs
						if dur <= 0 {
							dur = 10000
						}
						prefixMs += dur
					}
					elapsed := nowUTC.UnixMilli() - basePlaylist.EpochAnchorMs
					if firstInfIdx == 0 || elapsed < 0 || elapsed >= prefixMs {
						it := activeItems[firstInfIdx]
						return PlaybackDecision{
							Priority:     PriorityBase,
							Source:       "playlist",
							PlaylistItem: &it,
							SeekOffsetMs: 0,
						}
					}
					var cursor int64
					for i := 0; i < firstInfIdx; i++ {
						dur := activeItems[i].DurationMs
						if dur <= 0 {
							dur = 10000
						}
						if elapsed < cursor+dur {
							it := activeItems[i]
							return PlaybackDecision{
								Priority:     PriorityBase,
								Source:       "playlist",
								PlaylistItem: &it,
								SeekOffsetMs: elapsed - cursor,
							}
						}
						cursor += dur
					}
				}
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

func isScheduleWindowActiveInLocation(now time.Time, loc *time.Location, timeMode, startDate, endDate string, daysOfWeek []int, startHHMM, endHHMM string) bool {
	eval := evalClockForMode(now, loc, timeMode)
	ymd := eval.Format("2006-01-02")
	if startDate != "" && ymd < startDate {
		return false
	}
	if endDate != "" && ymd > endDate {
		return false
	}
	if len(daysOfWeek) > 0 {
		wd := int(eval.Weekday())
		matched := false
		for _, allowed := range daysOfWeek {
			if allowed == wd {
				matched = true
				break
			}
		}
		if !matched {
			return false
		}
	}
	if startHHMM != "" && endHHMM != "" {
		hhmm := fmt.Sprintf("%02d:%02d", eval.Hour(), eval.Minute())
		if startHHMM <= endHHMM {
			if hhmm < startHHMM || hhmm >= endHHMM {
				return false
			}
		} else {
			if hhmm < startHHMM && hhmm >= endHHMM {
				return false
			}
		}
	}
	return true
}

// IsPlaylistItemActiveInLocation evaluates an item's optional ScheduleRule using loc for "local" time mode.
func IsPlaylistItemActiveInLocation(now time.Time, loc *time.Location, item PlaylistItemSpec) bool {
	if item.ScheduleRule == nil {
		return true
	}
	r := item.ScheduleRule
	return isScheduleWindowActiveInLocation(now, loc, r.TimeMode, r.StartDate, r.EndDate, r.DaysOfWeek, r.StartHHMM, r.EndHHMM)
}

// ResolveActiveTemplate selects the highest-priority active scheduled template at nowUTC.
func ResolveActiveTemplate(nowUTC time.Time, defaultTemplate TemplateSpec, extraTemplates []TemplateSpec, schedules []TemplateScheduleSpec) TemplateSpec {
	return ResolveActiveTemplateInLocation(nowUTC, time.Local, defaultTemplate, extraTemplates, schedules)
}

// ResolveActiveTemplateInLocation selects the highest-priority active scheduled template using loc for "local" schedules.
func ResolveActiveTemplateInLocation(now time.Time, loc *time.Location, defaultTemplate TemplateSpec, extraTemplates []TemplateSpec, schedules []TemplateScheduleSpec) TemplateSpec {
	nowUTC := now.UTC()
	byID := make(map[string]TemplateSpec, len(extraTemplates)+1)
	byID[defaultTemplate.ID] = defaultTemplate
	for _, tpl := range extraTemplates {
		byID[tpl.ID] = tpl
	}
	var matching []TemplateScheduleSpec
	for _, sc := range schedules {
		if !sc.Enabled {
			continue
		}
		if _, exists := byID[sc.TemplateID]; !exists {
			continue
		}
		if isScheduleWindowActiveInLocation(nowUTC, loc, sc.TimeMode, sc.StartDate, sc.EndDate, sc.DaysOfWeek, sc.StartHHMM, sc.EndHHMM) {
			matching = append(matching, sc)
		}
	}
	if len(matching) == 0 {
		return defaultTemplate
	}
	sort.SliceStable(matching, func(i, j int) bool {
		return matching[i].Priority < matching[j].Priority
	})
	return byID[matching[0].TemplateID]
}

// MatchesRecurrenceRule evaluates ZoneOverride recurrence rules:
// "", "daily", "always", "weekdays", "weekends", RFC5545 "RRULE:..." (BYDAY),
// or comma-separated days ("mon,wed,fri", "mo,we,fr", "0,6").
func MatchesRecurrenceRule(rule string, wd time.Weekday) bool {
	r := strings.ToLower(strings.TrimSpace(rule))
	switch r {
	case "", "daily", "always":
		return true
	case "weekdays":
		return wd != time.Saturday && wd != time.Sunday
	case "weekends":
		return wd == time.Saturday || wd == time.Sunday
	}

	daySpec := r
	if strings.HasPrefix(r, "rrule:") {
		parts := strings.Split(strings.TrimPrefix(r, "rrule:"), ";")
		foundByDay := false
		for _, part := range parts {
			if strings.HasPrefix(part, "byday=") {
				daySpec = strings.TrimPrefix(part, "byday=")
				foundByDay = true
				break
			}
		}
		if !foundByDay {
			return true
		}
	}

	tokens := strings.Split(daySpec, ",")
	var allowed [7]bool
	parsedCount := 0
	for _, raw := range tokens {
		tok := strings.TrimSpace(raw)
		if tok == "" {
			continue
		}
		switch tok {
		case "sun", "su", "0", "7":
			allowed[time.Sunday] = true
			parsedCount++
		case "mon", "mo", "1":
			allowed[time.Monday] = true
			parsedCount++
		case "tue", "tu", "2":
			allowed[time.Tuesday] = true
			parsedCount++
		case "wed", "we", "3":
			allowed[time.Wednesday] = true
			parsedCount++
		case "thu", "th", "4":
			allowed[time.Thursday] = true
			parsedCount++
		case "fri", "fr", "5":
			allowed[time.Friday] = true
			parsedCount++
		case "sat", "sa", "6":
			allowed[time.Saturday] = true
			parsedCount++
		}
	}
	if parsedCount == 0 {
		return true
	}
	return allowed[wd]
}

func isOverrideActiveInLocation(nowUTC time.Time, loc *time.Location, ov ZoneOverrideSpec) bool {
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
	eval := evalClockForMode(nowUTC, loc, ov.TimeMode)
	if !MatchesRecurrenceRule(ov.RecurrenceRule, eval.Weekday()) {
		return false
	}
	if ov.DailyStartHHMM != "" && ov.DailyEndHHMM != "" {
		hhmm := fmt.Sprintf("%02d:%02d", eval.Hour(), eval.Minute())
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
