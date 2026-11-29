package protocol

import (
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"time"

	wscrypto "github.com/whysignage/whysignage-core/pkg/crypto"
	"github.com/whysignage/whysignage-core/pkg/wayfinder"
)

// Manifest is the canonical signed payload delivered to paired WhySignage players.
type Manifest struct {
	Version           int                    `json:"version"`
	ManifestID        string                 `json:"manifest_id"`
	WorkspaceID       string                 `json:"workspace_id"`
	DeviceID          string                 `json:"device_id"`
	IssuedAtUTC       string                 `json:"issued_at_utc"`
	Locale            string                 `json:"locale,omitempty"`
	Template          TemplateSpec           `json:"template"`
	ExtraTemplates    []TemplateSpec         `json:"extra_templates,omitempty"`
	TemplateSchedules []TemplateScheduleSpec `json:"template_schedules,omitempty"`
	Playlists         []PlaylistSpec         `json:"playlists"`
	Assets            []AssetSpec            `json:"assets"`
	ZoneOverrides     []ZoneOverrideSpec     `json:"zone_overrides,omitempty"`
	DeviceConfig      *DeviceConfigSpec      `json:"device_config,omitempty"`
	BandwidthPolicy   *BandwidthPolicySpec     `json:"bandwidth_policy,omitempty"`
	PowerSchedule     *PowerScheduleSpec       `json:"power_schedule,omitempty"`
	Fallback           FallbackSpec             `json:"fallback,omitempty"`
	DataSources        []DataSourceSnapshotSpec `json:"data_sources,omitempty"`
	VideowallTile      *VideowallTileSpec       `json:"videowall_tile,omitempty"`
	WayfinderBuildings []wayfinder.Building     `json:"wayfinder_buildings,omitempty"`
	AllowedActions     []string                 `json:"allowed_actions,omitempty"`
	PurgedAssetHashes  []string                 `json:"purged_asset_hashes,omitempty"`
	HasLocation        bool                     `json:"has_location,omitempty"`
	DisplayOutputs     []DisplayOutputSpec      `json:"display_outputs,omitempty"`
}

// BezelConfigSpec defines physical bezel compensation and shared canvas geometry
// when a DisplayOutput operates in "extended_videowall" mode.
type BezelConfigSpec struct {
	TopMM              float64 `json:"top_mm,omitempty"`
	RightMM            float64 `json:"right_mm,omitempty"`
	BottomMM           float64 `json:"bottom_mm,omitempty"`
	LeftMM             float64 `json:"left_mm,omitempty"`
	TotalCanvasWidthPx int     `json:"total_canvas_width_px,omitempty"`
	TotalCanvasHeightPx int    `json:"total_canvas_height_px,omitempty"`
}

// DisplayOutputSpec describes an independent physical output (e.g. HDMI-1, HDMI-2) on a multi-output player.
type DisplayOutputSpec struct {
	ID          string           `json:"id"`
	OutputPort  string           `json:"output_port"`
	Name        string           `json:"name,omitempty"`
	TemplateID  string           `json:"template_id,omitempty"`
	PlaylistID  string           `json:"playlist_id,omitempty"`
	Resolution  string           `json:"resolution,omitempty"`
	Orientation string           `json:"orientation,omitempty"`
	XOffset     int              `json:"x_offset,omitempty"`
	YOffset     int              `json:"y_offset,omitempty"`
	Mode        string           `json:"mode,omitempty"`
	BezelConfig *BezelConfigSpec `json:"bezel_config,omitempty"`
	CropX       float64          `json:"crop_x,omitempty"`
	CropY       float64          `json:"crop_y,omitempty"`
	CropW       float64          `json:"crop_w,omitempty"`
	CropH       float64          `json:"crop_h,omitempty"`
	Enabled     bool             `json:"enabled"`
}

// VideowallTileSpec assigns a synchronized bezel-compensated tile crop to a device.
type VideowallTileSpec struct {
	WallID              string  `json:"wall_id"`
	WallName            string  `json:"wall_name,omitempty"`
	Row                 int     `json:"row"`
	Col                 int     `json:"col"`
	Rows                int     `json:"rows"`
	Cols                int     `json:"cols"`
	Orientation         string  `json:"orientation,omitempty"`
	Rotation            int     `json:"rotation,omitempty"`
	TileWidthPx         int     `json:"tile_width_px,omitempty"`
	TileHeightPx        int     `json:"tile_height_px,omitempty"`
	TileWidthMM         float64 `json:"tile_width_mm,omitempty"`
	TileHeightMM        float64 `json:"tile_height_mm,omitempty"`
	CropX               float64 `json:"crop_x"`
	CropY               float64 `json:"crop_y"`
	CropW               float64 `json:"crop_w"`
	CropH               float64 `json:"crop_h"`
	TotalCanvasWidthMM  float64 `json:"total_canvas_width_mm,omitempty"`
	TotalCanvasHeightMM float64 `json:"total_canvas_height_mm,omitempty"`
}

// DataSourceSnapshotSpec embeds cached rows for offline-first Data-Bound dynamic widgets.
type DataSourceSnapshotSpec struct {
	ID         string           `json:"id"`
	Name       string           `json:"name"`
	Kind       string           `json:"kind"`
	CachedRows []map[string]any `json:"cached_rows"`
	SyncedAt   string           `json:"synced_at,omitempty"`
}

// BandwidthPolicySpec defines scheduled download throttling windows delivered in the signed manifest.
type BandwidthPolicySpec struct {
	WindowStartHHMM    string `json:"window_start_hhmm,omitempty"`
	WindowEndHHMM      string `json:"window_end_hhmm,omitempty"`
	TimeMode           string `json:"time_mode,omitempty"` // "utc" (default) or "local" (display timezone)
	MaxBytesPerSec     int64  `json:"max_bytes_per_sec"`
	BypassForEmergency bool   `json:"bypass_for_emergency"`
	PauseOutsideWindow bool   `json:"pause_outside_window"`
}

// PowerScheduleSpec defines HDMI-CEC / DDC-CI wake/sleep automation pushed to the device supervisor.
type PowerScheduleSpec struct {
	Enabled      bool   `json:"enabled"`
	WakeHHMM     string `json:"wake_hhmm,omitempty"`
	SleepHHMM    string `json:"sleep_hhmm,omitempty"`
	DaysOfWeek   []int  `json:"days_of_week,omitempty"`
	TimeMode     string `json:"time_mode,omitempty"` // "utc" or "local" (display timezone)
	DefaultInput string `json:"default_input,omitempty"`
}

// TemplateScheduleSpec describes recurring Dayparting/date rules for switching active Template.
type TemplateScheduleSpec struct {
	ID         string `json:"id"`
	Name       string `json:"name,omitempty"`
	TemplateID string `json:"template_id"`
	StartDate  string `json:"start_date,omitempty"`
	EndDate    string `json:"end_date,omitempty"`
	DaysOfWeek []int  `json:"days_of_week,omitempty"`
	StartHHMM  string `json:"start_hhmm,omitempty"`
	EndHHMM    string `json:"end_hhmm,omitempty"`
	TimeMode   string `json:"time_mode,omitempty"` // "utc" (default) or "local" (display timezone)
	Priority   int    `json:"priority"`
	Enabled    bool   `json:"enabled"`
}

// DeviceConfigSpec describes remote hardware and network configuration pushed to a device.
type DeviceConfigSpec struct {
	RotationDegrees         int    `json:"rotation_degrees"`
	MasterVolume            int    `json:"master_volume"`
	BandwidthKbps           int    `json:"bandwidth_kbps"`
	ScreenshotIntervalSec   int    `json:"screenshot_interval_sec"`
	Resolution              string `json:"resolution,omitempty"`
	NTPServer               string `json:"ntp_server,omitempty"`
	Fullscreen              bool   `json:"fullscreen,omitempty"`
	AlwaysOnTop             bool   `json:"always_on_top,omitempty"`
	KioskMode               bool   `json:"kiosk_mode,omitempty"`
	ForceTemplateResolution bool   `json:"force_template_resolution,omitempty"`
	DisplayFit              string `json:"display_fit,omitempty"`
	LetterboxColor          string `json:"letterbox_color,omitempty"`
	KioskUnlockPasswordHash string `json:"kiosk_unlock_password_hash,omitempty"`
	EmergencyArrowDirection string `json:"emergency_arrow_direction,omitempty"`
	EdgeCacheURL            string `json:"edge_cache_url,omitempty"`
	EdgeCacheToken          string `json:"edge_cache_token,omitempty"`
}

// ZoneOverrideSpec represents a Priority 1 (Emergency), 2 (Trigger), or 3 (Timed Slot) zone interruption.
type ZoneOverrideSpec struct {
	ID             string `json:"id"`
	Name           string `json:"name,omitempty"`
	ZoneID         string `json:"zone_id"`
	TemplateID     string `json:"template_id,omitempty"`
	MediaID        string `json:"media_id,omitempty"`
	Type           string `json:"type"`
	URL            string `json:"url,omitempty"`
	StartTimeUTC   string `json:"start_time_utc"`
	EndTimeUTC     string `json:"end_time_utc"`
	RecurrenceRule string `json:"recurrence_rule,omitempty"` // "", "daily", "weekdays"
	DailyStartHHMM string `json:"daily_start_hhmm,omitempty"`
	DailyEndHHMM   string `json:"daily_end_hhmm,omitempty"`
	TimeMode       string `json:"time_mode,omitempty"` // "utc" (default) or "local" (display timezone)
	Priority       int    `json:"priority"`            // 1=Emergency, 2=Trigger, 3=TimedSlot
	Enabled        bool   `json:"enabled"`
}

// FallbackSpec defines the safe local fallback when a playlist is empty or quarantined.
type FallbackSpec struct {
	Mode          string `json:"mode"`
	Label         string `json:"label"`
	Subtitle      string `json:"subtitle,omitempty"`
	LogoURL       string `json:"logo_url,omitempty"`
	PrimaryColor  string `json:"primary_color,omitempty"`
	HidePoweredBy bool   `json:"hide_powered_by,omitempty"`
}

// TemplateSpec describes a multizone canvas layout.
type TemplateSpec struct {
	ID     string     `json:"id"`
	Name   string     `json:"name"`
	Width  int        `json:"width"`
	Height int        `json:"height"`
	Zones  []ZoneSpec `json:"zones"`
}

// ZoneSpec defines an individual zone inside a template, with normalized/pixel coordinates and per-zone audio.
type ZoneSpec struct {
	ID                   string   `json:"id"`
	Name                 string   `json:"name"`
	X                    float64  `json:"x"`
	Y                    float64  `json:"y"`
	W                    float64  `json:"w"`
	H                    float64  `json:"h"`
	ZIndex               int      `json:"z_index"`
	Rotation             float64  `json:"rotation,omitempty"`
	AudioEnabled         bool     `json:"audio_enabled"`
	Volume               int      `json:"volume"`
	Interactive          bool     `json:"interactive"`
	PlaylistID           string   `json:"playlist_id"`
	Background           string   `json:"background,omitempty"`
	Fit                  string   `json:"fit,omitempty"`     // "cover", "contain", "fill"
	Opacity              *float64 `json:"opacity,omitempty"` // 0.0 .. 1.0 (default 1.0)
	BorderColor          string   `json:"border_color,omitempty"`
	BorderWidth          float64  `json:"border_width,omitempty"`
	BorderRadius         float64  `json:"border_radius,omitempty"`
	AllowedActions       []string `json:"allowed_actions,omitempty"`
	OwnerRoleID          string   `json:"owner_role_id,omitempty"`
	ApprovalPolicy       string   `json:"approval_policy,omitempty"` // none, single, quorum, unanimous
	ApprovalQuorum       int      `json:"approval_quorum,omitempty"`
	ApproverRoleIDs      []string `json:"approver_role_ids,omitempty"`
	InactivityTimeoutSec int               `json:"inactivity_timeout_sec,omitempty"`
	ReturnTemplateID     string            `json:"return_template_id,omitempty"`
	FixedItem            *PlaylistItemSpec `json:"fixed_item,omitempty"`
}

// PlaylistSpec defines an ordered media/web playlist with optional NTP/Epoch deterministic sync.
type PlaylistSpec struct {
	ID                         string             `json:"id"`
	Name                       string             `json:"name"`
	SyncEnabled                bool               `json:"sync_enabled"`
	EpochAnchorMs              int64              `json:"epoch_anchor_ms"`
	DefaultTransition          string             `json:"default_transition,omitempty"`
	DefaultTransitionDirection string             `json:"default_transition_direction,omitempty"`
	Items                      []PlaylistItemSpec `json:"items"`
}

// ItemScheduleRule defines Dayparting / weekday / date-range visibility for a playlist item.
type ItemScheduleRule struct {
	StartDate  string `json:"start_date,omitempty"`
	EndDate    string `json:"end_date,omitempty"`
	DaysOfWeek []int  `json:"days_of_week,omitempty"` // 0=Sunday .. 6=Saturday
	StartHHMM  string `json:"start_hhmm,omitempty"`
	EndHHMM    string `json:"end_hhmm,omitempty"`
	TimeMode   string `json:"time_mode,omitempty"` // "utc" (default) or "local" (display timezone)
}

// ClockConfigSpec configures customizable analog/digital/hybrid clock widgets.
type ClockConfigSpec struct {
	Mode        string `json:"mode,omitempty"`        // "analog", "digital", "hybrid"
	Style       string `json:"style,omitempty"`       // "minimal", "classic", "modern", "neon"
	Format24h   bool   `json:"format_24h"`
	ShowSeconds bool   `json:"show_seconds"`
	ShowDate    bool   `json:"show_date"`
	DateFormat  string `json:"date_format,omitempty"` // "short", "long", "weekday_date"
	Timezone    string `json:"timezone,omitempty"`    // "local", "UTC", "Europe/Rome", etc.
	BgColor     string `json:"bg_color,omitempty"`
	TextColor   string `json:"text_color,omitempty"`
	AccentColor string `json:"accent_color,omitempty"`
	Title       string `json:"title,omitempty"`
}

// PlaylistItemSpec defines a single item inside a playlist.
type PlaylistItemSpec struct {
	ID                  string            `json:"id"`
	MediaID             string            `json:"media_id,omitempty"`
	Type                string            `json:"type"`
	DurationMs          int64             `json:"duration_ms"`
	Infinite            bool              `json:"infinite,omitempty"`
	Order               int               `json:"order"`
	InteractiveOverride *bool             `json:"interactive_override,omitempty"`
	URL                 string            `json:"url,omitempty"`
	Transition          string            `json:"transition,omitempty"`           // "none", "fade", "fade_black", "slide", "cover", "wipe", "zoom", "flip"
	TransitionDirection string            `json:"transition_direction,omitempty"` // "left", "right", "up", "down"
	TransitionOverride  bool              `json:"transition_override,omitempty"`  // true when explicitly overridden between item i and i+1
	AudioEnabled        *bool             `json:"audio_enabled,omitempty"`        // optional per-slot audio enable override (nil inherits zone.audio_enabled)
	DataSourceID        string            `json:"data_source_id,omitempty"`       // optional Data-Bound widget source reference
	WidgetLayout        string            `json:"widget_layout,omitempty"`        // "table", "menu", "cards", "ticker"
	WidgetTitle         string            `json:"widget_title,omitempty"`
	WayfinderBuildingID string            `json:"wayfinder_building_id,omitempty"` // optional Wayfinder interactive building map
	ScheduleRule        *ItemScheduleRule `json:"schedule_rule,omitempty"`
	ClockConfig         *ClockConfigSpec  `json:"clock_config,omitempty"`
}

// ChromaKeySpec defines GPU/software greenscreen chroma-key removal parameters for an image or video asset.
type ChromaKeySpec struct {
	Enabled   bool    `json:"enabled"`
	Color     string  `json:"color"`     // hex e.g. "#00FF00"
	Tolerance float64 `json:"tolerance"` // 0.0 .. 1.0
	Softness  float64 `json:"softness"`  // 0.0 .. 0.5
}

// AssetSpec describes a content-addressed media asset referenced by a playlist.
type AssetSpec struct {
	ID           string         `json:"id"`
	Filename     string         `json:"filename"`
	MimeType     string         `json:"mime_type"`
	SizeBytes    int64          `json:"size_bytes"`
	DurationMs   int64          `json:"duration_ms"`
	SHA256Hash   string         `json:"sha256_hash"`
	DownloadPath string         `json:"download_path"`
	Tags         []string       `json:"tags,omitempty"`
	HasAudio     bool           `json:"has_audio,omitempty"`
	ChromaKey      *ChromaKeySpec `json:"chroma_key,omitempty"`
	ValidFrom      string         `json:"valid_from,omitempty"`
	ExpiresAt      string         `json:"expires_at,omitempty"`
	ImpressionURLs []string       `json:"impression_urls,omitempty"`
	NURL           string         `json:"nurl,omitempty"`
}

// SignedManifestEnvelope wraps canonical manifest JSON bytes with an Ed25519 signature.
type SignedManifestEnvelope struct {
	ManifestBytesB64   string `json:"manifest_bytes_b64"`
	SignatureB64       string `json:"signature_b64"`
	ServerPublicKeyB64 string `json:"server_public_key_b64"`
}

// SignManifest serializes m canonically and signs the raw bytes with the server's Ed25519 private key.
func SignManifest(m Manifest, priv ed25519.PrivateKey) (SignedManifestEnvelope, error) {
	if len(priv) != ed25519.PrivateKeySize {
		return SignedManifestEnvelope{}, errors.New("invalid ed25519 private key")
	}
	if m.IssuedAtUTC == "" {
		m.IssuedAtUTC = time.Now().UTC().Format(time.RFC3339)
	}
	raw, err := json.Marshal(m)
	if err != nil {
		return SignedManifestEnvelope{}, err
	}
	sig := wscrypto.SignEd25519(priv, raw)
	pub := priv.Public().(ed25519.PublicKey)
	return SignedManifestEnvelope{
		ManifestBytesB64:   wscrypto.EncodeBase64(raw),
		SignatureB64:       wscrypto.EncodeBase64(sig),
		ServerPublicKeyB64: wscrypto.EncodeBase64(pub),
	}, nil
}

// VerifyManifest verifies the Ed25519 signature against the pinned server public key before unmarshaling.
func VerifyManifest(env SignedManifestEnvelope, pinnedServerPub ed25519.PublicKey) (*Manifest, error) {
	if len(pinnedServerPub) != ed25519.PublicKeySize {
		return nil, errors.New("invalid pinned server public key")
	}
	raw, err := wscrypto.DecodeBase64(env.ManifestBytesB64)
	if err != nil {
		return nil, errors.New("invalid manifest base64 payload")
	}
	sig, err := wscrypto.DecodeBase64(env.SignatureB64)
	if err != nil {
		return nil, errors.New("invalid manifest signature encoding")
	}
	if !wscrypto.VerifyEd25519(pinnedServerPub, raw, sig) {
		return nil, errors.New("manifest ed25519 signature verification failed")
	}
	var m Manifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, err
	}
	return &m, nil
}
