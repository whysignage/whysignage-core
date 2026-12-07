package protocol_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/whysignage/whysignage-core/pkg/protocol"
)

func FuzzManifestAndMetadata(f *testing.F) {
	f.Add([]byte(`{"version":1,"manifest_id":"man-1","playlists":[],"assets":[]}`), "Artist - Track Name")
	f.Add([]byte(`{`), "")
	f.Add([]byte{}, "StreamTitle='Artist - Song';")

	f.Fuzz(func(t *testing.T, rawManifest []byte, icyTitle string) {
		if len(rawManifest) <= 256*1024 {
			var man protocol.Manifest
			if err := json.Unmarshal(rawManifest, &man); err == nil {
				for i := range man.Playlists {
					pl := &man.Playlists[i]
					_ = protocol.ResolveZonePlayback(time.Unix(1765100000, 0).UTC(), "z1", nil, pl)
				}
			}
		}
		_ = protocol.SignedManifestEnvelope{ManifestBytesB64: string(rawManifest), SignatureB64: icyTitle}
	})
}
