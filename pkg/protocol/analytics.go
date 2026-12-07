package protocol

// ProofOfPlayRecord captures a verifiable playback impression reported by a player.
type ProofOfPlayRecord struct {
	ID           string `json:"id,omitempty"`
	DeviceID     string `json:"device_id"`
	ZoneID       string `json:"zone_id"`
	MediaID      string `json:"media_id"`
	Filename     string `json:"filename,omitempty"`
	StartedAtUTC string `json:"started_at_utc"`
	EndedAtUTC   string `json:"ended_at_utc"`
	PlayedMs     int64  `json:"played_ms"`
	JingleID     string `json:"jingle_id,omitempty"`
	StrategyUsed string `json:"strategy_used,omitempty"`
}

// TouchInteractionRecord captures anonymized interactive touch/deeplink events from a player.
type TouchInteractionRecord struct {
	ID                string   `json:"id,omitempty"`
	DeviceID          string   `json:"device_id"`
	ZoneID            string   `json:"zone_id"`
	ContentID         string   `json:"content_id,omitempty"`
	EventType         string   `json:"event_type"` // tap, deeplink, locale_change, session_end
	DeeplinkURI       string   `json:"deeplink_uri,omitempty"`
	SessionDurationMs int64    `json:"session_duration_ms,omitempty"`
	XNorm             *float64 `json:"x_norm,omitempty"`
	YNorm             *float64 `json:"y_norm,omitempty"`
	OccurredAtUTC     string   `json:"occurred_at_utc"`
}
