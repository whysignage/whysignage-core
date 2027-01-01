package api

import (
	"testing"

	"github.com/whysignage/whysignage-core/server/internal/db"
)

func TestUHDSelection(t *testing.T) {
	a := db.MediaAsset{MimeType: "video/mp4", Variants: []db.MediaVariant{{Profile: "4k_h265", SHA256Hash: "uhd"}, {Profile: "1080p_h264", SHA256Hash: "hd"}}}
	for _, c := range []struct{ res, tel, want string }{
		{"3840x2160", `{"supports_hevc":true}`, "uhd"},
		{"1920x1080", `{"supports_hevc":true,"screen_resolution":"2160x3840"}`, "uhd"},
		{"3840x2160", `{"supports_hevc":false}`, "hd"},
		{"3840x2160", `{"supports_hevc":true,"screen_resolution":"1920x1080"}`, "hd"},
		{"2160x1080", `{"supports_hevc":true}`, "hd"},
		{"3840x1080", `{"supports_hevc":true}`, "hd"},
		{"7680x4320", `{"supports_hevc":true}`, "uhd"},
	} {
		if _, sha, _ := selectBestAssetVariant(a, c.tel, c.res); sha != c.want {
			t.Errorf("%+v got %s", c, sha)
		}
	}
}
