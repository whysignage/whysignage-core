package api_test

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func makeTinyTestPNG(w, h int, c color.RGBA) []byte {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, c)
		}
	}
	var b bytes.Buffer
	_ = png.Encode(&b, img)
	return b.Bytes()
}

func TestV237AIStudioEndToEnd(t *testing.T) {
	srv, _, _ := newTestServerInstance(t)
	h := srv.Handler()
	adminToken := setupAdminToken(t, h)

	// Create Editor user to enforce strict Admin (ai.manage) vs Editor (ai.use) RBAC separation
	createEd := doJSON(t, h, http.MethodPost, "/api/v1/users", adminToken, map[string]any{
		"email":    "ai-editor@whysignage.com",
		"name":     "AI Editor",
		"password": "editorpassword123",
		"role_id":  "role-editor",
	})
	if createEd.Code != http.StatusCreated {
		t.Fatalf("create editor failed: %d %s", createEd.Code, createEd.Body.String())
	}
	editorToken := loginUserToken(t, h, "ai-editor@whysignage.com", "editorpassword123")

	// 1. Plugin Store contains com.whysignage.ai-studio
	catRec := doJSON(t, h, http.MethodGet, "/api/v1/plugins/store", adminToken, nil)
	if catRec.Code != http.StatusOK || !strings.Contains(catRec.Body.String(), `"com.whysignage.ai-studio"`) {
		t.Fatalf("expected com.whysignage.ai-studio in store, got %d", catRec.Code)
	}

	// 2. AI Catalog returns 10 providers and 7 signage aspect ratios
	aiCatRec := doJSON(t, h, http.MethodGet, "/api/v1/ai/catalog", editorToken, nil)
	var aiCat struct {
		Providers []any `json:"providers"`
		Aspects   []any `json:"aspects"`
		Styles    []any `json:"styles"`
	}
	_ = json.Unmarshal(aiCatRec.Body.Bytes(), &aiCat)
	if len(aiCat.Providers) != 10 || len(aiCat.Aspects) != 7 || len(aiCat.Styles) < 6 {
		t.Fatalf("unexpected AI catalog sizes: providers=%d aspects=%d styles=%d", len(aiCat.Providers), len(aiCat.Aspects), len(aiCat.Styles))
	}

	// Inject in-memory RoundTripper mocking OpenAI Generations/Edits + OAuth2 Token Exchange
	sampleOutPNG := makeTinyTestPNG(64, 64, color.RGBA{R: 37, G: 99, B: 235, A: 255})
	sampleOutB64 := base64.StdEncoding.EncodeToString(sampleOutPNG)
	var sawImg2ImgEdit bool

	srv.SetAIHTTPClient(&http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			if strings.Contains(r.URL.Path, "/oauth/token") || strings.Contains(r.URL.Host, "oauth2.googleapis.com") {
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": []string{"application/json"}},
					Body:       io.NopCloser(strings.NewReader(`{"access_token":"ya29.test-oauth-tok","refresh_token":"1//test-refresh","expires_in":3600}`)),
				}, nil
			}
			if strings.Contains(r.URL.Path, "/v1/images/edits") {
				sawImg2ImgEdit = true
				rawBody, _ := io.ReadAll(r.Body)
				if !strings.Contains(string(rawBody), "source.png") {
					t.Fatalf("expected source.png multipart upload in img2img request")
				}
			}
			respJSON, _ := json.Marshal(map[string]any{
				"data": []map[string]string{{"b64_json": sampleOutB64}},
			})
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": []string{"application/json"}},
				Body:       io.NopCloser(bytes.NewReader(respJSON)),
			}, nil
		}),
	})

	// 3. Editor MUST receive 403 Forbidden trying to create AI provider credentials
	edForbidden := doJSON(t, h, http.MethodPost, "/api/v1/ai/providers", editorToken, map[string]any{
		"name":          "Unauthorized",
		"provider_type": "openai",
		"auth_mode":     "api_key",
		"api_key":       "sk-should-fail",
	})
	if edForbidden.Code != http.StatusForbidden {
		t.Fatalf("expected editor to be forbidden from creating AI provider, got %d", edForbidden.Code)
	}

	// 4. Admin creates OpenAI BYO API key connection with daily_limit=2
	connRec := doJSON(t, h, http.MethodPost, "/api/v1/ai/providers", adminToken, map[string]any{
		"name":          "Corp OpenAI API",
		"provider_type": "openai",
		"auth_mode":     "api_key",
		"api_key":       "sk-test-company-secret",
		"daily_limit":   2,
		"enabled":       true,
		"is_default":    true,
	})
	if connRec.Code != http.StatusCreated {
		t.Fatalf("expected 201 creating AI connection, got %d: %s", connRec.Code, connRec.Body.String())
	}
	if strings.Contains(connRec.Body.String(), "sk-test-company-secret") {
		t.Fatalf("plaintext api key leaked in HTTP response")
	}
	var conn struct {
		ID        string `json:"id"`
		HasAPIKey bool   `json:"has_api_key"`
	}
	_ = json.Unmarshal(connRec.Body.Bytes(), &conn)
	if !conn.HasAPIKey {
		t.Fatalf("expected has_api_key=true")
	}

	// 5. Admin configures Vertex OAuth2 PKCE connection & completes callback
	vxRec := doJSON(t, h, http.MethodPost, "/api/v1/ai/providers", adminToken, map[string]any{
		"name":            "Vertex Enterprise OAuth",
		"provider_type":   "google_vertex",
		"auth_mode":       "oauth2",
		"oauth_client_id": "client-id-123.apps.googleusercontent.com",
		"project_id":      "my-corp-gcp",
		"region":          "europe-west4",
	})
	if vxRec.Code != http.StatusCreated {
		t.Fatalf("create vertex conn: %d %s", vxRec.Code, vxRec.Body.String())
	}
	var vxConn struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(vxRec.Body.Bytes(), &vxConn)

	startRec := doJSON(t, h, http.MethodPost, "/api/v1/ai/providers/"+vxConn.ID+"/oauth/start", adminToken, nil)
	if startRec.Code != http.StatusOK {
		t.Fatalf("oauth start failed: %d %s", startRec.Code, startRec.Body.String())
	}
	var startOut struct {
		AuthorizeURL string `json:"authorize_url"`
		State        string `json:"state"`
	}
	_ = json.Unmarshal(startRec.Body.Bytes(), &startOut)
	if !strings.Contains(startOut.AuthorizeURL, "code_challenge_method=S256") {
		t.Fatalf("expected PKCE S256 in authorize_url: %s", startOut.AuthorizeURL)
	}

	cbRec := doJSON(t, h, http.MethodGet, "/api/v1/ai/oauth/callback?code=authcode-1&state="+url.QueryEscape(startOut.State), "", nil)
	if cbRec.Code != http.StatusOK || !strings.Contains(cbRec.Body.String(), "whysignage:ai_oauth_done") {
		t.Fatalf("oauth callback failed: %d %s", cbRec.Code, cbRec.Body.String())
	}

	// 6. Editor generates a 16:9 image (Text-to-Image) -> fitted cleanly to 1920x1080 PNG & saved to Media Library
	gen1Rec := doJSON(t, h, http.MethodPost, "/api/v1/ai/generate", editorToken, map[string]any{
		"connection_id":    conn.ID,
		"prompt":           "Minimalist luxury boutique spring showcase banner",
		"style_preset":     "minimal_luxury",
		"aspect_ratio":     "16:9",
		"fit_exact_canvas": true,
		"save_to_media":    true,
	})
	if gen1Rec.Code != http.StatusCreated {
		t.Fatalf("generate 16:9 failed: %d %s", gen1Rec.Code, gen1Rec.Body.String())
	}
	var gen1Out struct {
		Generation struct {
			ID            string `json:"id"`
			OutputMediaID string `json:"output_media_id"`
			TargetWidth   int    `json:"target_width"`
			TargetHeight  int    `json:"target_height"`
		} `json:"generation"`
		MediaAsset *struct {
			ID string `json:"id"`
		} `json:"media_asset"`
	}
	_ = json.Unmarshal(gen1Rec.Body.Bytes(), &gen1Out)
	if gen1Out.Generation.TargetWidth != 1920 || gen1Out.Generation.TargetHeight != 1080 || gen1Out.MediaAsset == nil {
		t.Fatalf("unexpected 16:9 generation output: %+v", gen1Out)
	}

	// Verify actual PNG decoded dimensions returned by preview endpoint
	imgRec := doJSON(t, h, http.MethodGet, "/api/v1/ai/generations/"+gen1Out.Generation.ID+"/image", editorToken, nil)
	if imgRec.Code != http.StatusOK {
		t.Fatalf("get generated image: %d", imgRec.Code)
	}
	decodedCfg, err := png.DecodeConfig(bytes.NewReader(imgRec.Body.Bytes()))
	if err != nil || decodedCfg.Width != 1920 || decodedCfg.Height != 1080 {
		t.Fatalf("expected fitted 1920x1080 PNG, got %dx%d err=%v", decodedCfg.Width, decodedCfg.Height, err)
	}

	// 7. Editor runs Image-to-Image using the generated media asset in 9:16 Vertical Totem format
	gen2Rec := doJSON(t, h, http.MethodPost, "/api/v1/ai/generate", editorToken, map[string]any{
		"connection_id": conn.ID,
		"prompt":        "Adapt layout for vertical shopping mall totem",
		"aspect_ratio":  "9:16",
		"source_media_id": gen1Out.MediaAsset.ID,
	})
	if gen2Rec.Code != http.StatusCreated {
		t.Fatalf("img2img 9:16 failed: %d %s", gen2Rec.Code, gen2Rec.Body.String())
	}
	if !sawImg2ImgEdit {
		t.Fatalf("expected /v1/images/edits to be called for img2img")
	}
	var gen2Out struct {
		Generation struct {
			ID           string `json:"id"`
			Mode         string `json:"mode"`
			TargetWidth  int    `json:"target_width"`
			TargetHeight int    `json:"target_height"`
		} `json:"generation"`
	}
	_ = json.Unmarshal(gen2Rec.Body.Bytes(), &gen2Out)
	if gen2Out.Generation.Mode != "img2img" || gen2Out.Generation.TargetWidth != 1080 || gen2Out.Generation.TargetHeight != 1920 {
		t.Fatalf("unexpected img2img generation: %+v", gen2Out.Generation)
	}

	// 8. Add generated 9:16 image directly into a new Playlist, then append 16:9 into same Playlist
	pl1Rec := doJSON(t, h, http.MethodPost, "/api/v1/ai/generations/"+gen2Out.Generation.ID+"/add-to-playlist", editorToken, map[string]any{
		"create_playlist_name": "Mall Totem Loop",
		"duration_ms":          12000,
	})
	if pl1Rec.Code != http.StatusOK {
		t.Fatalf("add to new playlist failed: %d %s", pl1Rec.Code, pl1Rec.Body.String())
	}
	var pl1Out struct {
		Playlist struct {
			ID    string `json:"id"`
			Items []any  `json:"items"`
		} `json:"playlist"`
	}
	_ = json.Unmarshal(pl1Rec.Body.Bytes(), &pl1Out)
	if pl1Out.Playlist.ID == "" || len(pl1Out.Playlist.Items) != 1 {
		t.Fatalf("unexpected playlist 1: %+v", pl1Out)
	}

	pl2Rec := doJSON(t, h, http.MethodPost, "/api/v1/ai/generations/"+gen1Out.Generation.ID+"/add-to-playlist", editorToken, map[string]any{
		"playlist_id": pl1Out.Playlist.ID,
		"duration_ms": 8000,
	})
	if pl2Rec.Code != http.StatusOK {
		t.Fatalf("append to playlist failed: %d %s", pl2Rec.Code, pl2Rec.Body.String())
	}
	var pl2Out struct {
		Playlist struct {
			Items []any `json:"items"`
		} `json:"playlist"`
	}
	_ = json.Unmarshal(pl2Rec.Body.Bytes(), &pl2Out)
	if len(pl2Out.Playlist.Items) != 2 {
		t.Fatalf("expected 2 playlist items after append, got %d", len(pl2Out.Playlist.Items))
	}

	// 9. Daily quota limit enforcement (daily_limit=2 reached -> 3rd call must return 429)
	quotaRec := doJSON(t, h, http.MethodPost, "/api/v1/ai/generate", editorToken, map[string]any{
		"connection_id": conn.ID,
		"prompt":        "Third image should exceed daily limit",
		"aspect_ratio":  "1:1",
	})
	if quotaRec.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429 on exceeding daily_limit=2, got %d: %s", quotaRec.Code, quotaRec.Body.String())
	}
}
