package api_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"strings"
	"testing"

	wscrypto "github.com/whysignage/whysignage-core/pkg/crypto"
	"github.com/whysignage/whysignage-core/pkg/protocol"
	"github.com/whysignage/whysignage-core/server/internal/db"
	"github.com/whysignage/whysignage-core/server/internal/pluginstore"
)

func makeTinyWAV(durationSamples int) []byte {
	// 8kHz mono 8-bit PCM => 8000 bytes/sec
	dataLen := uint32(durationSamples)
	var buf bytes.Buffer
	buf.WriteString("RIFF")
	_ = binary.Write(&buf, binary.LittleEndian, uint32(36+dataLen))
	buf.WriteString("WAVE")
	buf.WriteString("fmt ")
	_ = binary.Write(&buf, binary.LittleEndian, uint32(16))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1))
	_ = binary.Write(&buf, binary.LittleEndian, uint32(8000))
	_ = binary.Write(&buf, binary.LittleEndian, uint32(8000))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(8))
	buf.WriteString("data")
	_ = binary.Write(&buf, binary.LittleEndian, dataLen)
	buf.Write(make([]byte, int(dataLen)))
	return buf.Bytes()
}

func uploadTestAudioAsset(t *testing.T, h http.Handler, token, filename string, payload []byte) db.MediaAsset {
	t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	hdr := make(textproto.MIMEHeader)
	hdr.Set("Content-Disposition", `form-data; name="file"; filename="`+filename+`"`)
	hdr.Set("Content-Type", "audio/wav")
	fw, err := mw.CreatePart(hdr)
	if err != nil {
		t.Fatalf("CreatePart failed: %v", err)
	}
	if _, err := fw.Write(payload); err != nil {
		t.Fatalf("Write audio failed: %v", err)
	}
	_ = mw.Close()

	req := httptest.NewRequest(http.MethodPost, "/api/v1/media", &body)
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("audio upload %s failed: %d %s", filename, rec.Code, rec.Body.String())
	}
	var asset db.MediaAsset
	_ = json.Unmarshal(rec.Body.Bytes(), &asset)
	return asset
}

func TestV229InStoreRadioBackendLifecycle(t *testing.T) {
	h, _, wsModel := newTestServer(t)
	token := setupAdminToken(t, h)

	// 1. Pair device in audio_only mode: no HDMI-1 DisplayOutput auto-created, billing_profile=audio_only
	doJSON(t, h, http.MethodPost, "/api/v1/workspace/pairing-window", token, map[string]int{"open_minutes": 15})
	devPub, devPriv, _ := wscrypto.GenerateEd25519KeyPair()
	_, xPub, _ := wscrypto.GenerateX25519KeyPair()
	pubB64 := wscrypto.EncodeBase64(devPub)
	code := "RAD0-1234"
	pr := doJSON(t, h, http.MethodPost, "/api/v1/pair/request", "", protocol.PairRequest{
		ServerID:         wsModel.ServerID,
		DevicePubEd25519: pubB64,
		DevicePubX25519:  wscrypto.EncodeBase64(xPub.Bytes()),
		CodeCommitment:   wscrypto.ComputeCodeCommitment(code, pubB64),
		Hostname:         "store-audio-point-1",
		OSType:           "linux",
		DeviceMode:       "audio_only",
	})
	if pr.Code != http.StatusAccepted && pr.Code != http.StatusCreated && pr.Code != http.StatusOK {
		t.Fatalf("pair request failed: %d %s", pr.Code, pr.Body.String())
	}
	var pResp protocol.PairResponse
	_ = json.Unmarshal(pr.Body.Bytes(), &pResp)

	ap := doJSON(t, h, http.MethodPost, "/api/v1/devices/"+pResp.DeviceID+"/approve", token, protocol.ApproveDeviceRequest{
		ConfirmationCode: code,
		Name:             "Bar Centrale Audio Point",
		DeviceMode:       "audio_only",
	})
	if ap.Code != http.StatusOK {
		t.Fatalf("approve failed: %d %s", ap.Code, ap.Body.String())
	}
	var approvedDev db.Device
	_ = json.Unmarshal(ap.Body.Bytes(), &approvedDev)
	if approvedDev.DeviceMode != "audio_only" || approvedDev.BillingProfile != "audio_only" {
		t.Fatalf("expected audio_only device_mode & billing_profile, got mode=%q billing=%q", approvedDev.DeviceMode, approvedDev.BillingProfile)
	}

	outRec := doJSON(t, h, http.MethodGet, "/api/v1/devices/"+pResp.DeviceID+"/outputs", token, nil)
	if outRec.Code != http.StatusOK {
		t.Fatalf("list outputs failed: %d %s", outRec.Code, outRec.Body.String())
	}
	if strings.TrimSpace(outRec.Body.String()) != "[]" && strings.TrimSpace(outRec.Body.String()) != "null" {
		t.Fatalf("expected 0 display outputs for audio_only device, got %s", outRec.Body.String())
	}

	// 2. Install official free Radio Granellìk plugin and query audio-sources
	instRec := doJSON(t, h, http.MethodPost, "/api/v1/plugins/install", token, map[string]string{
		"plugin_id": "com.whysignage.radio-granellik",
	})
	if instRec.Code != http.StatusCreated && instRec.Code != http.StatusOK {
		t.Fatalf("install radio-granellik failed: %d %s", instRec.Code, instRec.Body.String())
	}

	srcRec := doJSON(t, h, http.MethodGet, "/api/v1/audio-sources", token, nil)
	if srcRec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/audio-sources failed: %d %s", srcRec.Code, srcRec.Body.String())
	}
	srcBody := srcRec.Body.String()
	if !strings.Contains(srcBody, "com.whysignage.radio-granellik") || !strings.Contains(srcBody, "stream.radiogranellik.it/live") {
		t.Fatalf("expected radio-granellik stream source in discovery response: %s", srcBody)
	}
	if !strings.Contains(strings.ToLower(srcBody), "royalty free") || !strings.Contains(srcBody, "verificare nella propria nazione") {
		t.Fatalf("expected royalty-free certification and national verification notice in audio-sources response: %s", srcBody)
	}
	for _, forbidden := range []string{"SIAE", "SCF", "SGAE"} {
		if strings.Contains(srcBody, forbidden) {
			t.Fatalf("audio-sources disclaimer must not claim %s handling: %s", forbidden, srcBody)
		}
	}
	foundDash := false
	for _, entry := range pluginstore.OfficialCatalog() {
		if entry.ID != "com.whysignage.radio-granellik" {
			continue
		}
		for _, asset := range pluginstore.CatalogPluginAssets(entry) {
			if asset.Path == "dashboard/index.html" {
				foundDash = true
				dashHTML := string(asset.Content)
				if !strings.Contains(strings.ToLower(dashHTML), "royalty free") || !strings.Contains(dashHTML, "verificare nella propria nazione") {
					t.Fatalf("expected royalty-free + national verification disclaimer in radio-granellik dashboard HTML: %s", dashHTML)
				}
				for _, forbidden := range []string{"SIAE", "SCF", "SGAE"} {
					if strings.Contains(dashHTML, forbidden) {
						t.Fatalf("radio-granellik dashboard HTML must not claim %s handling: %s", forbidden, dashHTML)
					}
				}
			}
		}
	}
	if !foundDash {
		t.Fatalf("expected built-in dashboard/index.html asset for com.whysignage.radio-granellik")
	}

	// 3. Upload local WAV jingle + fallback track and verify duration parsing & sha256
	jingleWav := makeTinyWAV(16000) // 2000ms @ 8kHz
	jingleAsset := uploadTestAudioAsset(t, h, token, "promo-weekend.wav", jingleWav)
	wantJingleSum := sha256.Sum256(jingleWav)
	if jingleAsset.SHA256Hash != hex.EncodeToString(wantJingleSum[:]) || jingleAsset.DurationMs < 1900 {
		t.Fatalf("unexpected uploaded jingle metadata: %+v", jingleAsset)
	}

	fallbackWav := makeTinyWAV(24000) // 3000ms
	fallbackAsset := uploadTestAudioAsset(t, h, token, "fallback-lounge.wav", fallbackWav)

	// 4. Create Audio Profile & bind via Device Group (also tests group inheritance) + device direct patch
	profRec := doJSON(t, h, http.MethodPost, "/api/v1/audio-profiles", token, map[string]any{
		"name":        "Retail All-Day Granellìk",
		"description": "Free store stream + promo jingles",
		"enabled":     true,
		"config": protocol.AudioLayerSpec{
			Enabled:      true,
			MasterVolume: 72,
			TargetLUFS:   -16.0,
			VideoZoneDucking: &protocol.VideoZoneDuckingSpec{
				Enabled:          true,
				DuckLevelPercent: 18,
				FadeMs:           750,
			},
			DaypartingSchedules: []protocol.AudioDaypartingScheduleSpec{
				{
					ID:            "sched_all",
					DaysOfWeek:    []int{0, 1, 2, 3, 4, 5, 6},
					StartTime:     "00:00",
					EndTime:       "23:59",
					VolumePercent: 72,
					Source: protocol.AudioSourceSpec{
						Type:      "plugin_stream",
						PluginID:  "com.whysignage.radio-granellik",
						ChannelID: "main-free",
					},
				},
			},
			JingleRules: []protocol.JingleRuleSpec{
				{
					ID:      "jingle_promo_1",
					AssetID: jingleAsset.ID,
					Trigger: protocol.JingleTriggerSpec{
						Type:         "interval",
						EveryMinutes: 20,
						ActiveWindow: []string{"08:00", "21:00"},
					},
					Transition: protocol.JingleTransitionSpec{
						Strategy:          "icy_boundary_timeshift",
						MaxWaitTimeoutSec: 240,
						FallbackStrategy:  "ducking",
						FadeOutMs:         1200,
						FadeInMs:          1200,
						DuckLevelPercent:  18,
					},
				},
			},
			OfflineFallback: &protocol.OfflineFallbackSpec{
				TriggerAfterOfflineSec: 8,
				RecoveryStableSec:      10,
				Shuffle:                true,
				Tracks: []protocol.AudioFallbackTrackSpec{
					{AssetID: fallbackAsset.ID},
				},
			},
		},
	})
	if profRec.Code != http.StatusCreated {
		t.Fatalf("create audio profile failed: %d %s", profRec.Code, profRec.Body.String())
	}
	var createdProf db.AudioProfile
	_ = json.Unmarshal(profRec.Body.Bytes(), &createdProf)

	grpRec := doJSON(t, h, http.MethodPost, "/api/v1/groups", token, map[string]any{"name": "Punti Audio"})
	if grpRec.Code != http.StatusCreated {
		t.Fatalf("create group failed: %d %s", grpRec.Code, grpRec.Body.String())
	}
	var grp db.DeviceGroup
	_ = json.Unmarshal(grpRec.Body.Bytes(), &grp)

	upGrp := doJSON(t, h, http.MethodPatch, "/api/v1/groups/"+grp.ID, token, map[string]any{
		"name":             grp.Name,
		"audio_profile_id": createdProf.ID,
	})
	if upGrp.Code != http.StatusOK {
		t.Fatalf("patch group failed: %d %s", upGrp.Code, upGrp.Body.String())
	}

	patchDev := doJSON(t, h, http.MethodPatch, "/api/v1/devices/"+pResp.DeviceID, token, map[string]any{
		"group_id": grp.ID,
	})
	if patchDev.Code != http.StatusOK {
		t.Fatalf("patch device group failed: %d %s", patchDev.Code, patchDev.Body.String())
	}

	// 5. Fetch signed manifest and verify audio_layer + hydrated assets + device_mode
	manRec := doDeviceSigned(t, h, http.MethodGet, "/api/v1/device/manifest", pResp.DeviceID, devPriv, nil)
	if manRec.Code != http.StatusOK {
		t.Fatalf("get manifest failed: %d %s", manRec.Code, manRec.Body.String())
	}
	var env protocol.SignedManifestEnvelope
	_ = json.Unmarshal(manRec.Body.Bytes(), &env)
	pubBytes, _ := wscrypto.DecodeBase64(wsModel.ServerPubEd25519)
	man, err := protocol.VerifyManifest(env, pubBytes)
	if err != nil {
		t.Fatalf("VerifyManifest failed: %v", err)
	}
	if man.DeviceMode != "audio_only" || man.AudioLayer == nil || !man.AudioLayer.Enabled {
		t.Fatalf("expected audio_only & enabled audio_layer in manifest, got mode=%q layer=%+v", man.DeviceMode, man.AudioLayer)
	}
	if len(man.AudioLayer.DaypartingSchedules) != 1 || man.AudioLayer.DaypartingSchedules[0].Source.StreamURL == "" {
		t.Fatalf("expected hydrated stream_url in dayparting schedule, got %+v", man.AudioLayer.DaypartingSchedules)
	}
	if len(man.AudioLayer.JingleRules) != 1 || man.AudioLayer.JingleRules[0].SHA256 != jingleAsset.SHA256Hash {
		t.Fatalf("expected hydrated jingle sha256 in manifest, got %+v", man.AudioLayer.JingleRules)
	}
	if man.AudioLayer.OfflineFallback == nil || len(man.AudioLayer.OfflineFallback.Tracks) != 1 || man.AudioLayer.OfflineFallback.Tracks[0].SHA256 != fallbackAsset.SHA256Hash {
		t.Fatalf("expected hydrated fallback track sha256 in manifest, got %+v", man.AudioLayer.OfflineFallback)
	}
	seenAssets := map[string]bool{}
	for _, a := range man.Assets {
		seenAssets[a.ID] = true
	}
	if !seenAssets[jingleAsset.ID] || !seenAssets[fallbackAsset.ID] {
		t.Fatalf("expected jingle and fallback assets included in manifest.Assets, got %+v", man.Assets)
	}

	// 6. Audio remote commands (volume persistence, mute/unmute, trigger jingle)
	volCmd := doJSON(t, h, http.MethodPost, "/api/v1/devices/"+pResp.DeviceID+"/command", token, map[string]any{
		"action":         "audio_set_volume",
		"volume_percent": 63,
	})
	if (volCmd.Code != http.StatusOK && volCmd.Code != http.StatusAccepted) || !strings.Contains(volCmd.Body.String(), `"volume_percent":63`) {
		t.Fatalf("audio_set_volume command failed: %d %s", volCmd.Code, volCmd.Body.String())
	}
	cfgRec := doJSON(t, h, http.MethodGet, "/api/v1/devices/"+pResp.DeviceID+"/config", token, nil)
	if cfgRec.Code != http.StatusOK || !strings.Contains(cfgRec.Body.String(), `"master_volume":63`) {
		t.Fatalf("expected persisted master_volume=63 in device config, got %d %s", cfgRec.Code, cfgRec.Body.String())
	}
	for _, cmd := range []map[string]any{
		{"action": "audio_mute"},
		{"action": "audio_unmute"},
		{"action": "audio_trigger_jingle", "jingle_id": "jingle_promo_1"},
	} {
		rec := doJSON(t, h, http.MethodPost, "/api/v1/devices/"+pResp.DeviceID+"/command", token, cmd)
		if rec.Code != http.StatusOK && rec.Code != http.StatusAccepted {
			t.Fatalf("command %v failed: %d %s", cmd, rec.Code, rec.Body.String())
		}
	}

	// 7. Audio Proof-of-Play ingest + zone_prefix filter + CSV export with jingle_id & strategy_used
	popBytes, _ := json.Marshal([]protocol.ProofOfPlayRecord{
		{
			ZoneID:       "audio_jingle:jingle_promo_1",
			MediaID:      jingleAsset.ID,
			Filename:     "promo-weekend.wav",
			StartedAtUTC: "2026-12-07T10:00:00Z",
			EndedAtUTC:   "2026-12-07T10:00:02Z",
			PlayedMs:     2000,
			JingleID:     "jingle_promo_1",
			StrategyUsed: "icy_boundary_timeshift",
		},
		{
			ZoneID:       "zone-video-1",
			MediaID:      "vid-1",
			Filename:     "ad.mp4",
			StartedAtUTC: "2026-12-07T10:01:00Z",
			EndedAtUTC:   "2026-12-07T10:01:10Z",
			PlayedMs:     10000,
		},
	})
	popIn := doDeviceSigned(t, h, http.MethodPost, "/api/v1/device/proof-of-play", pResp.DeviceID, devPriv, popBytes)
	if popIn.Code != http.StatusAccepted {
		t.Fatalf("PoP ingest failed: %d %s", popIn.Code, popIn.Body.String())
	}
	csvRec := doJSON(t, h, http.MethodGet, "/api/v1/analytics/proof-of-play?zone_prefix=audio_jingle&format=csv", token, nil)
	if csvRec.Code != http.StatusOK {
		t.Fatalf("PoP csv export failed: %d %s", csvRec.Code, csvRec.Body.String())
	}
	csvBody := csvRec.Body.String()
	if !strings.Contains(csvBody, "jingle_promo_1,icy_boundary_timeshift") || strings.Contains(csvBody, "zone-video-1") {
		t.Fatalf("expected filtered audio PoP CSV without video zone, got:\n%s", csvBody)
	}

	// Clean delete audio profile & verify 200
	delRec := doJSON(t, h, http.MethodDelete, "/api/v1/audio-profiles/"+createdProf.ID, token, nil)
	if delRec.Code != http.StatusOK {
		t.Fatalf("delete audio profile failed: %d %s", delRec.Code, delRec.Body.String())
	}
}
