package protocol

import (
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"time"

	wscrypto "github.com/whysignage/whysignage-core/pkg/crypto"
	"github.com/whysignage/whysignage-core/pkg/pqc"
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
	DeviceMode         string                   `json:"device_mode,omitempty"`
	AudioLayer         *AudioLayerSpec          `json:"audio_layer,omitempty"`
	DisplayOutputs     []DisplayOutputSpec      `json:"display_outputs,omitempty"`
}

// AudioLayerSpec configures the independent In-Store Radio & jingle mixer layer.
type AudioLayerSpec struct {
	Enabled            bool                         `json:"enabled"`
	MasterVolume       int                          `json:"master_volume"`
	TargetLUFS         float64                      `json:"target_lufs,omitempty"`
	VideoZoneDucking   *VideoZoneDuckingSpec        `json:"video_zone_ducking,omitempty"`
	DaypartingSchedules []AudioDaypartingScheduleSpec `json:"dayparting_schedules,omitempty"`
	JingleRules        []JingleRuleSpec             `json:"jingle_rules,omitempty"`
	OfflineFallback    *OfflineFallbackSpec         `json:"offline_fallback,omitempty"`
}

// VideoZoneDuckingSpec defines automatic background music attenuation when a video zone plays unmuted audio.
type VideoZoneDuckingSpec struct {
	Enabled          bool `json:"enabled"`
	DuckLevelPercent int  `json:"duck_level_percent"`
	FadeMs           int  `json:"fade_ms"`
}

// AudioDaypartingScheduleSpec assigns a radio/stream/smart-feed source to a daily schedule slot.
type AudioDaypartingScheduleSpec struct {
	ID            string          `json:"id"`
	DaysOfWeek    []int           `json:"days_of_week"`
	StartTime     string          `json:"start_time"`
	EndTime       string          `json:"end_time"`
	VolumePercent int             `json:"volume_percent,omitempty"`
	Source        AudioSourceSpec `json:"source"`
}

// AudioSourceSpec describes a primary music stream, plugin source, Smart Feed, or offline playlist.
type AudioSourceSpec struct {
	Type         string `json:"type"` // "plugin_stream", "stream", "smart_feed", "offline_playlist"
	PluginID     string `json:"plugin_id,omitempty"`
	ChannelID    string `json:"channel_id,omitempty"`
	StreamURL    string `json:"stream_url,omitempty"`
	SmartFeedURL string `json:"smart_feed_url,omitempty"`
	APIToken     string `json:"api_token,omitempty"`
	Mode         string `json:"mode,omitempty"` // "icy_live", "track_by_track", "offline_fallback"
}

// JingleRuleSpec schedules an authenticated local audio spot over the background music stream.
type JingleRuleSpec struct {
	ID           string               `json:"id"`
	AssetID      string               `json:"asset_id"`
	SHA256       string               `json:"sha256"`
	URL          string               `json:"url"`
	DurationMs   int64                `json:"duration_ms,omitempty"`
	LoudnessLUFS *float64             `json:"loudness_lufs,omitempty"`
	Trigger      JingleTriggerSpec    `json:"trigger"`
	Transition   JingleTransitionSpec `json:"transition"`
}

// JingleTriggerSpec defines either periodic interval or fixed-clock triggers.
type JingleTriggerSpec struct {
	Type         string   `json:"type"` // "interval" or "fixed_time"
	EveryMinutes int      `json:"every_minutes,omitempty"`
	ActiveWindow []string `json:"active_window,omitempty"`
	Times        []string `json:"times,omitempty"`
}

// JingleTransitionSpec configures ducking, crossfade, or ICY boundary time-shift behavior.
type JingleTransitionSpec struct {
	Strategy          string `json:"strategy"` // "ducking", "crossfade", "icy_boundary_timeshift"
	MaxWaitTimeoutSec int    `json:"max_wait_timeout_sec,omitempty"`
	FallbackStrategy  string `json:"fallback_strategy,omitempty"`
	FadeOutMs         int    `json:"fade_out_ms,omitempty"`
	FadeInMs          int    `json:"fade_in_ms,omitempty"`
	DuckLevelPercent  int    `json:"duck_level_percent,omitempty"`
}

// OfflineFallbackSpec configures the local SHA-256 verified playlist used when the live stream drops.
type OfflineFallbackSpec struct {
	TriggerAfterOfflineSec int                      `json:"trigger_after_offline_sec"`
	RecoveryStableSec      int                      `json:"recovery_stable_sec"`
	Shuffle                bool                     `json:"shuffle"`
	Tracks                 []AudioFallbackTrackSpec `json:"tracks,omitempty"`
}

// AudioFallbackTrackSpec identifies a verified local audio track for offline fallback playback.
type AudioFallbackTrackSpec struct {
	AssetID      string   `json:"asset_id"`
	SHA256       string   `json:"sha256"`
	URL          string   `json:"url"`
	DurationMs   int64    `json:"duration_ms,omitempty"`
	LoudnessLUFS *float64 `json:"loudness_lufs,omitempty"`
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
	SHA256Hash     string         `json:"sha256_hash"`
	SHA384Hash     string         `json:"sha384_hash,omitempty"`
	HashAlg        string         `json:"hash_alg,omitempty"` // "sha256" (default) | "sha384"
	DownloadPath   string         `json:"download_path"`
	Tags         []string       `json:"tags,omitempty"`
	HasAudio     bool           `json:"has_audio,omitempty"`
	ChromaKey      *ChromaKeySpec `json:"chroma_key,omitempty"`
	ValidFrom      string         `json:"valid_from,omitempty"`
	ExpiresAt      string         `json:"expires_at,omitempty"`
	ImpressionURLs []string       `json:"impression_urls,omitempty"`
	NURL           string         `json:"nurl,omitempty"`
	PluginWidgetContext *PluginWidgetContext `json:"plugin_widget_context,omitempty"`
}

// PluginWidgetContext carries the display-safe configuration inside the signed
// manifest, separately from the immutable, content-addressed plugin bytes.
// Never include credentials or short-lived access tokens here.
type PluginWidgetContext struct {
	PluginID string         `json:"pluginId"`
	Config   map[string]any `json:"config"`
}

// SignedManifestEnvelope wraps canonical manifest JSON bytes with an Ed25519 signature
// and optionally attaches a PQC v2 hybrid envelope (Ed25519 + ML-DSA-65).
type SignedManifestEnvelope struct {
	ManifestBytesB64   string                `json:"manifest_bytes_b64"`
	SignatureB64       string                `json:"signature_b64"`
	ServerPublicKeyB64 string                `json:"server_public_key_b64"`
	EnvelopeV2         *pqc.SignedEnvelopeV2 `json:"envelope_v2,omitempty"`
	KeyRotationCert    *pqc.SignedEnvelopeV2 `json:"key_rotation_cert,omitempty"`
}

// SignManifestHybrid dual-signs a manifest with both legacy v1 Ed25519 and PQC v2 hybrid (Ed25519 + ML-DSA-65).
func SignManifestHybrid(
	m Manifest,
	kp *pqc.HybridKeyPair,
	keyID string,
	seq uint64,
	rotCert *pqc.SignedEnvelopeV2,
) (SignedManifestEnvelope, error) {
	if kp == nil {
		return SignedManifestEnvelope{}, errors.New("missing hybrid keypair")
	}
	now := time.Now().UTC()
	if m.IssuedAtUTC == "" {
		m.IssuedAtUTC = now.Format(time.RFC3339)
	}
	raw, err := json.Marshal(m)
	if err != nil {
		return SignedManifestEnvelope{}, err
	}
	sigV1 := wscrypto.SignEd25519(kp.EdPriv, raw)
	envV2, err := pqc.SignEnvelopeV2(kp, keyID, pqc.DomainManifestV2, seq, raw, now, now.Add(7*24*time.Hour))
	if err != nil {
		return SignedManifestEnvelope{}, err
	}
	return SignedManifestEnvelope{
		ManifestBytesB64:   wscrypto.EncodeBase64(raw),
		SignatureB64:       wscrypto.EncodeBase64(sigV1),
		ServerPublicKeyB64: wscrypto.EncodeBase64(kp.EdPub),
		EnvelopeV2:         envV2,
		KeyRotationCert:    rotCert,
	}, nil
}

// VerifyManifestHybrid verifies a hybrid manifest envelope strictly using PQC v2 rules (anti-downgrade + replay + AND).
func VerifyManifestHybrid(env SignedManifestEnvelope, pub pqc.PublicBundle, opts pqc.VerifyOptions) (*Manifest, error) {
	if env.EnvelopeV2 == nil {
		if opts.MinCryptoProfile == pqc.ProfileHybridV2 {
			return nil, pqc.ErrDowngradeRejected
		}
		edPub, _, err := pub.DecodePublicKeys()
		if err != nil {
			return nil, err
		}
		return VerifyManifest(env, edPub)
	}
	opts.ExpectedDomainCtx = pqc.DomainManifestV2
	raw, err := pqc.VerifyEnvelopeV2(env.EnvelopeV2, pub, opts)
	if err != nil {
		return nil, err
	}
	var m Manifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, err
	}
	return &m, nil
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
