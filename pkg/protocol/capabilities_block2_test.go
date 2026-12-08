package protocol

import "testing"

func TestBlock2CapabilitiesAndWarnings(t *testing.T) {
	linuxEnv := DefaultCapabilitiesForPlatform("linux")
	if !linuxEnv.Capabilities.HDMICEC || !linuxEnv.Capabilities.DDCCI || !linuxEnv.Capabilities.USBHIDScanner {
		t.Fatalf("expected linux to support HDMICEC, DDCCI and USBHIDScanner, got %+v", linuxEnv.Capabilities)
	}

	browserEnv := DefaultCapabilitiesForPlatform("web_browser")
	if browserEnv.Capabilities.HDMICEC || browserEnv.Capabilities.DDCCI || browserEnv.Capabilities.USBHIDScanner {
		t.Fatalf("expected web_browser not to support hardware CEC/DDC/HID, got %+v", browserEnv.Capabilities)
	}

	warnings := EvaluateTemplateCompatibility("dev-1", "Lobby Browser TV", browserEnv, TemplateCompatibilityInput{
		HasHDMIAutoPower: true,
		HasDDCCI:         true,
		HasUSBHIDScanner: true,
	})
	codes := map[string]bool{}
	for _, w := range warnings {
		codes[w.Code] = true
	}
	for _, want := range []string{"HDMI_CEC_UNAVAILABLE", "DDC_CI_UNAVAILABLE", "USB_HID_UNAVAILABLE"} {
		if !codes[want] {
			t.Fatalf("expected warning %q for browser target, got %+v", want, warnings)
		}
	}
}
