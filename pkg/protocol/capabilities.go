package protocol

import (
	"fmt"
	"strings"
)

// DeviceCapabilitiesSpec describes normalized hardware, decoder, storage, and OS control
// capabilities reported by native players, Android TV/Fire TV, Samsung Tizen, LG webOS,
// and universal PWA/Browser players.
type DeviceCapabilitiesSpec struct {
	MaxConcurrentVideos         int      `json:"max_concurrent_videos"`
	VideoCodecs                 []string `json:"video_codecs"`
	HLSSupported                bool     `json:"hls_supported"`
	RTSPNative                  bool     `json:"rtsp_native"`
	HDMICEC                     bool     `json:"hdmi_cec"`
	AutoBootSupported           bool     `json:"auto_boot_supported"`
	WatchdogOSLevel             bool     `json:"watchdog_os_level"`
	OfflineCachePersistent      bool     `json:"offline_cache_persistent"`
	StorageQuotaMB              int      `json:"storage_quota_mb"`
	PQCHybridV2                 bool     `json:"pqc_hybrid_v2"`
	AudioLayerSupported         bool     `json:"audio_layer_supported"`
	AudioICYTimeshift           bool     `json:"audio_icy_timeshift"`
	AudioAutoplayRequiresGesture bool    `json:"audio_autoplay_requires_gesture"`
	TouchInteractive             bool     `json:"touch_interactive"`
	RemoteDPad                   bool     `json:"remote_dpad"`
	DDCCI                        bool     `json:"ddc_ci,omitempty"`
	USBHIDScanner                bool     `json:"usb_hid_scanner,omitempty"`
}

// DeviceCapabilitiesEnvelope wraps platform + runtime engine metadata with detailed capabilities.
type DeviceCapabilitiesEnvelope struct {
	Platform      string                 `json:"platform"`
	RuntimeEngine string                 `json:"runtime_engine"`
	Capabilities  DeviceCapabilitiesSpec `json:"capabilities"`
}

// CompatibilityWarning represents a non-blocking pre-publish mismatch between template requirements
// and a target display's reported capabilities.
type CompatibilityWarning struct {
	Code             string `json:"code"`
	Severity         string `json:"severity"` // "warning" | "info"
	Message          string `json:"message"`
	FallbackBehavior string `json:"fallback_behavior"`
	DeviceID         string `json:"device_id"`
	DeviceName       string `json:"device_name"`
	Platform         string `json:"platform"`
}

// TemplateCompatibilityInput summarizes the feature demands extracted from a template + audio/power setup.
type TemplateCompatibilityInput struct {
	VideoZoneCount   int
	HasRTSP          bool
	HasHDMIAutoPower bool
	HasDDCCI         bool
	HasUSBHIDScanner bool
	HasICYTimeshift  bool
	HasAudioLayer    bool
	TotalMediaBytes  int64
	RequiresTouch    bool
}

// DefaultCapabilitiesForPlatform synthesizes conservative defaults for devices that have not yet
// reported explicit capabilities JSON (e.g. legacy v2.29/v2.30 native players).
func DefaultCapabilitiesForPlatform(osType string) DeviceCapabilitiesEnvelope {
	norm := strings.ToLower(strings.TrimSpace(osType))
	switch {
	case strings.Contains(norm, "tizen"):
		return DeviceCapabilitiesEnvelope{
			Platform:      "tizen",
			RuntimeEngine: "chromium_69",
			Capabilities: DeviceCapabilitiesSpec{
				MaxConcurrentVideos:    1,
				VideoCodecs:            []string{"h264", "hevc"},
				HLSSupported:           true,
				RTSPNative:             false,
				HDMICEC:                false,
				AutoBootSupported:      false,
				WatchdogOSLevel:        false,
				OfflineCachePersistent: true,
				StorageQuotaMB:         512,
				PQCHybridV2:            true,
				AudioLayerSupported:    true,
				AudioICYTimeshift:      false,
				RemoteDPad:             true,
			},
		}
	case strings.Contains(norm, "webos") || strings.Contains(norm, "web0s"):
		return DeviceCapabilitiesEnvelope{
			Platform:      "webos",
			RuntimeEngine: "webkit_webos",
			Capabilities: DeviceCapabilitiesSpec{
				MaxConcurrentVideos:    1,
				VideoCodecs:            []string{"h264", "hevc"},
				HLSSupported:           true,
				RTSPNative:             false,
				HDMICEC:                false,
				AutoBootSupported:      false,
				WatchdogOSLevel:        false,
				OfflineCachePersistent: true,
				StorageQuotaMB:         512,
				PQCHybridV2:            true,
				AudioLayerSupported:    true,
				AudioICYTimeshift:      false,
				RemoteDPad:             true,
			},
		}
	case strings.Contains(norm, "web_browser") || strings.Contains(norm, "browser") || strings.Contains(norm, "pwa"):
		return DeviceCapabilitiesEnvelope{
			Platform:      "web_browser",
			RuntimeEngine: "modern_browser",
			Capabilities: DeviceCapabilitiesSpec{
				MaxConcurrentVideos:         2,
				VideoCodecs:                 []string{"h264"},
				HLSSupported:                true,
				RTSPNative:                  false,
				HDMICEC:                     false,
				AutoBootSupported:           false,
				WatchdogOSLevel:             false,
				OfflineCachePersistent:      true,
				StorageQuotaMB:              1024,
				PQCHybridV2:                 true,
				AudioLayerSupported:         true,
				AudioICYTimeshift:           false,
				AudioAutoplayRequiresGesture: true,
				TouchInteractive:            true,
			},
		}
	case strings.Contains(norm, "fire"):
		return DeviceCapabilitiesEnvelope{
			Platform:      "fire_tv",
			RuntimeEngine: "flutter_mpv",
			Capabilities: DeviceCapabilitiesSpec{
				MaxConcurrentVideos:    2,
				VideoCodecs:            []string{"h264", "hevc", "vp9"},
				HLSSupported:           true,
				RTSPNative:             true,
				HDMICEC:                true,
				AutoBootSupported:      true,
				WatchdogOSLevel:        false,
				OfflineCachePersistent: true,
				StorageQuotaMB:         2048,
				PQCHybridV2:            true,
				AudioLayerSupported:    true,
				AudioICYTimeshift:      true,
				RemoteDPad:             true,
				USBHIDScanner:          true,
			},
		}
	case strings.Contains(norm, "android_tv"):
		return DeviceCapabilitiesEnvelope{
			Platform:      "android_tv",
			RuntimeEngine: "flutter_mpv",
			Capabilities: DeviceCapabilitiesSpec{
				MaxConcurrentVideos:    2,
				VideoCodecs:            []string{"h264", "hevc", "vp9"},
				HLSSupported:           true,
				RTSPNative:             true,
				HDMICEC:                true,
				AutoBootSupported:      true,
				WatchdogOSLevel:        false,
				OfflineCachePersistent: true,
				StorageQuotaMB:         4096,
				PQCHybridV2:            true,
				AudioLayerSupported:    true,
				AudioICYTimeshift:      true,
				RemoteDPad:             true,
				USBHIDScanner:          true,
			},
		}
	default:
		platform := norm
		if platform == "" {
			platform = "linux"
		}
		return DeviceCapabilitiesEnvelope{
			Platform:      platform,
			RuntimeEngine: "flutter_mpv",
			Capabilities: DeviceCapabilitiesSpec{
				MaxConcurrentVideos:    4,
				VideoCodecs:            []string{"h264", "hevc", "vp9", "av1"},
				HLSSupported:           true,
				RTSPNative:             true,
				HDMICEC:                platform == "linux",
				AutoBootSupported:      true,
				WatchdogOSLevel:        platform == "linux",
				OfflineCachePersistent: true,
				StorageQuotaMB:         8192,
				PQCHybridV2:            true,
				AudioLayerSupported:    true,
				AudioICYTimeshift:      true,
				TouchInteractive:       true,
				DDCCI:                  platform == "linux" || platform == "windows",
				USBHIDScanner:          true,
			},
		}
	}
}

// EvaluateTemplateCompatibility checks all 7 hardware/runtime compatibility rules against a target device.
func EvaluateTemplateCompatibility(
	deviceID, deviceName string,
	env DeviceCapabilitiesEnvelope,
	input TemplateCompatibilityInput,
) []CompatibilityWarning {
	var warnings []CompatibilityWarning
	platform := env.Platform
	if platform == "" {
		platform = "unknown"
	}

	if input.VideoZoneCount > 0 && env.Capabilities.MaxConcurrentVideos > 0 && input.VideoZoneCount > env.Capabilities.MaxConcurrentVideos {
		warnings = append(warnings, CompatibilityWarning{
			Code:             "DECODER_LIMIT",
			Severity:         "warning",
			Message:          fmt.Sprintf("Template has %d concurrent video zones, but display supports %d", input.VideoZoneCount, env.Capabilities.MaxConcurrentVideos),
			FallbackBehavior: "Secondary video zones fall back to poster frame",
			DeviceID:         deviceID,
			DeviceName:       deviceName,
			Platform:         platform,
		})
	}

	if input.HasRTSP && !env.Capabilities.RTSPNative {
		warnings = append(warnings, CompatibilityWarning{
			Code:             "UNSUPPORTED_RTSP",
			Severity:         "warning",
			Message:          "Template includes an RTSP stream not supported inside Smart TV / Browser sandboxes",
			FallbackBehavior: "Use HLS (.m3u8) / WebRTC or render static fallback poster",
			DeviceID:         deviceID,
			DeviceName:       deviceName,
			Platform:         platform,
		})
	}

	if input.HasHDMIAutoPower && !env.Capabilities.HDMICEC {
		warnings = append(warnings, CompatibilityWarning{
			Code:             "HDMI_CEC_UNAVAILABLE",
			Severity:         "warning",
			Message:          "Display lacks hardware HDMI-CEC / SSSP / webOS signage power control",
			FallbackBehavior: "Black overlay standby rendered in software; TV panel remains powered on",
			DeviceID:         deviceID,
			DeviceName:       deviceName,
			Platform:         platform,
		})
	}

	if input.HasICYTimeshift && !env.Capabilities.AudioICYTimeshift {
		warnings = append(warnings, CompatibilityWarning{
			Code:             "ICY_TIMESHIFT_DOWNGRADE",
			Severity:         "info",
			Message:          "Display runtime does not support native ICY boundary timeshift buffering",
			FallbackBehavior: "Spot transitions downgrade cleanly to background audio ducking",
			DeviceID:         deviceID,
			DeviceName:       deviceName,
			Platform:         platform,
		})
	}

	if input.HasAudioLayer && env.Capabilities.AudioAutoplayRequiresGesture {
		warnings = append(warnings, CompatibilityWarning{
			Code:             "AUDIO_AUTOPLAY_GESTURE",
			Severity:         "warning",
			Message:          "Browser policy blocks unmuted autoplay audio until an operator interacts once",
			FallbackBehavior: "Player displays one-click 'Enable Audio' banner on startup",
			DeviceID:         deviceID,
			DeviceName:       deviceName,
			Platform:         platform,
		})
	}

	if env.Capabilities.StorageQuotaMB > 0 {
		thresholdBytes := int64(env.Capabilities.StorageQuotaMB) * 1024 * 1024 * 80 / 100
		if input.TotalMediaBytes > thresholdBytes {
			warnings = append(warnings, CompatibilityWarning{
				Code:             "STORAGE_QUOTA_EXCEEDED",
				Severity:         "warning",
				Message:          fmt.Sprintf("Template media size (%d MB) exceeds 80%% of offline cache quota (%d MB)", input.TotalMediaBytes/(1024*1024), env.Capabilities.StorageQuotaMB),
				FallbackBehavior: "LRU eviction cleans idle cached assets before downloading new media",
				DeviceID:         deviceID,
				DeviceName:       deviceName,
				Platform:         platform,
			})
		}
	}

	if input.RequiresTouch && !env.Capabilities.TouchInteractive {
		warnings = append(warnings, CompatibilityWarning{
			Code:             "TOUCH_UNAVAILABLE",
			Severity:         "warning",
			Message:          "Interactive/Wayfinder touch workflow assigned to non-touch Smart TV display",
			FallbackBehavior: "Kiosk navigates with TV remote D-Pad focus highlights",
			DeviceID:         deviceID,
			DeviceName:       deviceName,
			Platform:         platform,
		})
	}

	if input.HasDDCCI && !env.Capabilities.DDCCI {
		warnings = append(warnings, CompatibilityWarning{
			Code:             "DDC_CI_UNAVAILABLE",
			Severity:         "warning",
			Message:          "Display lacks hardware DDC/CI backlight dimming support",
			FallbackBehavior: "Software dimming / blackout overlay applied; physical monitor backlight stays unchanged",
			DeviceID:         deviceID,
			DeviceName:       deviceName,
			Platform:         platform,
		})
	}

	if input.HasUSBHIDScanner && !env.Capabilities.USBHIDScanner {
		warnings = append(warnings, CompatibilityWarning{
			Code:             "USB_HID_UNAVAILABLE",
			Severity:         "warning",
			Message:          "Display sandbox does not expose raw USB/Bluetooth HID barcode or NFC wedge input",
			FallbackBehavior: "Kiosk falls back to on-screen barcode input / touch search",
			DeviceID:         deviceID,
			DeviceName:       deviceName,
			Platform:         platform,
		})
	}

	return warnings
}
