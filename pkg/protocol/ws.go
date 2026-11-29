package protocol

import "encoding/json"

// WSMessage is the canonical real-time envelope exchanged over device and dashboard WebSockets.
type WSMessage struct {
	Type         string          `json:"type"`
	ID           string          `json:"id,omitempty"`
	TimestampUTC string          `json:"timestamp_utc"`
	Payload      json.RawMessage `json:"payload,omitempty"`
}

// TamperAlertPayload is sent by a client/supervisor when Pre-Playback integrity verification fails.
type TamperAlertPayload struct {
	DeviceID       string `json:"device_id"`
	AssetID        string `json:"asset_id,omitempty"`
	ExpectedSHA256 string `json:"expected_sha256"`
	ActualSHA256   string `json:"actual_sha256"`
	QuarantinedAt  string `json:"quarantined_at"`
	Detail         string `json:"detail,omitempty"`
}

// DisplayOutputTelemetry reports live plug/EDID status of a physical output on a multi-output player.
type DisplayOutputTelemetry struct {
	OutputPort string `json:"output_port"`
	Connected  bool   `json:"connected"`
	Resolution string `json:"resolution,omitempty"`
	RefreshHz  int    `json:"refresh_hz,omitempty"`
}

// TelemetryPayload reports client hardware and synchronization health.
type TelemetryPayload struct {
	CPUPercent       float64                  `json:"cpu_percent"`
	MemoryFreeMB     int64                    `json:"memory_free_mb"`
	DiskFreeMB       int64                    `json:"disk_free_mb"`
	SoCTempC         float64                  `json:"soc_temp_c,omitempty"`
	NetLatencyMs     int64                    `json:"net_latency_ms,omitempty"`
	NTPOffsetMs      int64                    `json:"ntp_offset_ms"`
	UptimeSec        int64                    `json:"uptime_sec"`
	AppVersion       string                   `json:"app_version"`
	TemplateID       string                   `json:"template_id,omitempty"`
	ScreenResolution string                   `json:"screen_resolution,omitempty"`
	TimezoneName     string                   `json:"timezone_name,omitempty"`
	UTCOffsetMin     int                      `json:"utc_offset_min,omitempty"`
	CachedAssets     int                      `json:"cached_assets,omitempty"`
	TotalAssets      int                      `json:"total_assets,omitempty"`
	CacheStatus      string                   `json:"cache_status,omitempty"`
	DecodeErrors     int                      `json:"decode_errors,omitempty"`
	LastDecodeError  string                   `json:"last_decode_error,omitempty"`
	Outputs          []DisplayOutputTelemetry `json:"outputs,omitempty"`
}
