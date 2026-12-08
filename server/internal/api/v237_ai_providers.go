package api

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"strings"
	"time"

	"github.com/whysignage/whysignage-core/pkg/netguard"
	"github.com/whysignage/whysignage-core/server/internal/db"
	"github.com/whysignage/whysignage-core/server/internal/workers"
)

func (s *Server) SetAIHTTPClient(cli *http.Client) {
	s.aiHTTP = cli
}

func (s *Server) aiHTTPClient() *http.Client {
	if s.aiHTTP != nil {
		return s.aiHTTP
	}
	return netguard.NewHTTPClient(60*time.Second, netguard.AllowPrivateURLs())
}

func (s *Server) sealAISecret(workspaceID, connID, plain string) string {
	if strings.TrimSpace(plain) == "" {
		return ""
	}
	enc, err := workers.EncryptVaultSecret(s.jwtSecret, workspaceID, "ai:"+connID, plain)
	if err != nil {
		return ""
	}
	return enc
}

func (s *Server) unsealAISecret(workspaceID, connID, cipher string) string {
	if strings.TrimSpace(cipher) == "" {
		return ""
	}
	plain, err := workers.DecryptVaultSecret(s.jwtSecret, workspaceID, "ai:"+connID, cipher)
	if err != nil {
		return ""
	}
	return plain
}

func generatePKCEPair() (verifier, challenge string, err error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", "", err
	}
	verifier = base64.RawURLEncoding.EncodeToString(buf)
	sum := sha256.Sum256([]byte(verifier))
	challenge = base64.RawURLEncoding.EncodeToString(sum[:])
	return verifier, challenge, nil
}

func resolveOAuthEndpoints(c *db.AIProviderConnection) (authURL, tokenURL, scope string) {
	authURL = strings.TrimSpace(c.OAuthAuthURL)
	tokenURL = strings.TrimSpace(c.OAuthTokenURL)
	scope = strings.TrimSpace(c.OAuthScope)

	switch c.ProviderType {
	case "google_vertex":
		if authURL == "" {
			authURL = "https://accounts.google.com/o/oauth2/v2/auth"
		}
		if tokenURL == "" {
			tokenURL = "https://oauth2.googleapis.com/token"
		}
		if scope == "" {
			scope = "https://www.googleapis.com/auth/cloud-platform"
		}
	case "openai":
		if authURL == "" {
			authURL = "https://auth.openai.com/oauth/authorize"
		}
		if tokenURL == "" {
			tokenURL = "https://auth.openai.com/oauth/token"
		}
		if scope == "" {
			scope = "openid profile email offline_access"
		}
	case "azure_openai":
		tenant := strings.TrimSpace(c.ProjectID)
		if tenant == "" {
			tenant = "common"
		}
		if authURL == "" {
			authURL = fmt.Sprintf("https://login.microsoftonline.com/%s/oauth2/v2.0/authorize", url.PathEscape(tenant))
		}
		if tokenURL == "" {
			tokenURL = fmt.Sprintf("https://login.microsoftonline.com/%s/oauth2/v2.0/token", url.PathEscape(tenant))
		}
		if scope == "" {
			scope = "https://cognitiveservices.azure.com/.default offline_access"
		}
	}
	return authURL, tokenURL, scope
}

func (s *Server) aiDoRequest(ctx context.Context, method, targetURL string, headers map[string]string, body io.Reader, validateEndpoint bool) (int, []byte, string, error) {
	if validateEndpoint {
		if err := netguard.ValidateURL(targetURL, netguard.AllowPrivateURLs()); err != nil {
			return 0, nil, "", fmt.Errorf("endpoint blocked by netguard: %w", err)
		}
	}
	req, err := http.NewRequestWithContext(ctx, method, targetURL, body)
	if err != nil {
		return 0, nil, "", err
	}
	req.Header.Set("User-Agent", "WhySignageAIStudio/2.37")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := s.aiHTTPClient().Do(req)
	if err != nil {
		return 0, nil, "", err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 24<<20))
	if err != nil {
		return resp.StatusCode, nil, "", err
	}
	return resp.StatusCode, data, resp.Header.Get("Content-Type"), nil
}

func (s *Server) exchangeOAuthCode(ctx context.Context, conn *db.AIProviderConnection, code, codeVerifier, redirectURI string) (access, refresh, expiresAt string, err error) {
	_, tokenURL, _ := resolveOAuthEndpoints(conn)
	if tokenURL == "" {
		return "", "", "", fmt.Errorf("oauth token_url is missing")
	}
	form := url.Values{}
	form.Set("grant_type", "authorization_code")
	form.Set("code", code)
	form.Set("redirect_uri", redirectURI)
	form.Set("client_id", conn.OAuthClientID)
	if sec := s.unsealAISecret(conn.WorkspaceID, conn.ID, conn.OAuthClientSecretEnc); sec != "" {
		form.Set("client_secret", sec)
	}
	if codeVerifier != "" {
		form.Set("code_verifier", codeVerifier)
	}
	status, raw, _, err := s.aiDoRequest(ctx, http.MethodPost, tokenURL, map[string]string{
		"Content-Type": "application/x-www-form-urlencoded",
		"Accept":       "application/json",
	}, strings.NewReader(form.Encode()), strings.TrimSpace(conn.OAuthTokenURL) != "")
	if err != nil {
		return "", "", "", err
	}
	if status >= 400 {
		return "", "", "", fmt.Errorf("oauth token exchange failed (%d): %s", status, strings.TrimSpace(string(raw)))
	}
	var tok struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
		ExpiresIn    int    `json:"expires_in"`
	}
	if err := json.Unmarshal(raw, &tok); err != nil || tok.AccessToken == "" {
		return "", "", "", fmt.Errorf("invalid oauth token payload")
	}
	expSec := tok.ExpiresIn
	if expSec <= 0 {
		expSec = 3600
	}
	expISO := time.Now().UTC().Add(time.Duration(expSec) * time.Second).Format(time.RFC3339)
	return tok.AccessToken, tok.RefreshToken, expISO, nil
}

func (s *Server) mintGoogleServiceAccountToken(ctx context.Context, rawSAJSON string) (string, int, error) {
	var sa struct {
		ClientEmail string `json:"client_email"`
		PrivateKey  string `json:"private_key"`
		TokenURI    string `json:"token_uri"`
	}
	if err := json.Unmarshal([]byte(rawSAJSON), &sa); err != nil {
		return "", 0, fmt.Errorf("invalid service account JSON: %w", err)
	}
	if sa.ClientEmail == "" || sa.PrivateKey == "" {
		return "", 0, fmt.Errorf("service account JSON missing client_email or private_key")
	}
	if sa.TokenURI == "" {
		sa.TokenURI = "https://oauth2.googleapis.com/token"
	}
	block, _ := pem.Decode([]byte(sa.PrivateKey))
	if block == nil {
		return "", 0, fmt.Errorf("invalid PEM private_key in service account JSON")
	}
	parsedKey, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		rsaKey, rErr := x509.ParsePKCS1PrivateKey(block.Bytes)
		if rErr != nil {
			return "", 0, err
		}
		parsedKey = rsaKey
	}
	rsaPriv, ok := parsedKey.(*rsa.PrivateKey)
	if !ok {
		return "", 0, fmt.Errorf("service account key is not RSA")
	}
	now := time.Now().UTC()
	hdr := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"RS256","typ":"JWT"}`))
	claimsRaw, _ := json.Marshal(map[string]any{
		"iss":   sa.ClientEmail,
		"scope": "https://www.googleapis.com/auth/cloud-platform",
		"aud":   sa.TokenURI,
		"iat":   now.Unix(),
		"exp":   now.Add(time.Hour).Unix(),
	})
	signingInput := hdr + "." + base64.RawURLEncoding.EncodeToString(claimsRaw)
	sum := sha256.Sum256([]byte(signingInput))
	sig, err := rsa.SignPKCS1v15(rand.Reader, rsaPriv, crypto.SHA256, sum[:])
	if err != nil {
		return "", 0, err
	}
	assertion := signingInput + "." + base64.RawURLEncoding.EncodeToString(sig)
	form := url.Values{}
	form.Set("grant_type", "urn:ietf:params:oauth:grant-type:jwt-bearer")
	form.Set("assertion", assertion)
	status, respBytes, _, err := s.aiDoRequest(ctx, http.MethodPost, sa.TokenURI, map[string]string{
		"Content-Type": "application/x-www-form-urlencoded",
		"Accept":       "application/json",
	}, strings.NewReader(form.Encode()), false)
	if err != nil {
		return "", 0, err
	}
	if status >= 400 {
		return "", 0, fmt.Errorf("google sa token exchange (%d): %s", status, strings.TrimSpace(string(respBytes)))
	}
	var tok struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
	}
	if err := json.Unmarshal(respBytes, &tok); err != nil || tok.AccessToken == "" {
		return "", 0, fmt.Errorf("google sa response missing access_token")
	}
	return tok.AccessToken, tok.ExpiresIn, nil
}

func (s *Server) resolveBearerOrAPIKey(ctx context.Context, conn *db.AIProviderConnection) (apiKey, bearer string, err error) {
	apiKey = s.unsealAISecret(conn.WorkspaceID, conn.ID, conn.APIKeyEnc)
	switch conn.AuthMode {
	case "oauth2":
		access := s.unsealAISecret(conn.WorkspaceID, conn.ID, conn.OAuthAccessTokenEnc)
		refresh := s.unsealAISecret(conn.WorkspaceID, conn.ID, conn.OAuthRefreshTokenEnc)
		expired := false
		if conn.OAuthTokenExpiresAt != "" {
			if t, pErr := time.Parse(time.RFC3339, conn.OAuthTokenExpiresAt); pErr == nil && time.Now().UTC().Add(60*time.Second).After(t) {
				expired = true
			}
		}
		if (access == "" || expired) && refresh != "" {
			_, tokenURL, _ := resolveOAuthEndpoints(conn)
			form := url.Values{}
			form.Set("grant_type", "refresh_token")
			form.Set("refresh_token", refresh)
			form.Set("client_id", conn.OAuthClientID)
			if sec := s.unsealAISecret(conn.WorkspaceID, conn.ID, conn.OAuthClientSecretEnc); sec != "" {
				form.Set("client_secret", sec)
			}
			st, raw, _, rErr := s.aiDoRequest(ctx, http.MethodPost, tokenURL, map[string]string{"Content-Type": "application/x-www-form-urlencoded"}, strings.NewReader(form.Encode()), conn.OAuthTokenURL != "")
			if rErr == nil && st < 400 {
				var tok struct {
					AccessToken  string `json:"access_token"`
					RefreshToken string `json:"refresh_token"`
					ExpiresIn    int    `json:"expires_in"`
				}
				if json.Unmarshal(raw, &tok) == nil && tok.AccessToken != "" {
					access = tok.AccessToken
					if tok.RefreshToken != "" {
						refresh = tok.RefreshToken
					}
					expSec := tok.ExpiresIn
					if expSec <= 0 {
						expSec = 3600
					}
					expISO := time.Now().UTC().Add(time.Duration(expSec) * time.Second).Format(time.RFC3339)
					_ = s.repo.UpdateAIProviderOAuthTokens(ctx, conn.ID, conn.WorkspaceID,
						s.sealAISecret(conn.WorkspaceID, conn.ID, access),
						s.sealAISecret(conn.WorkspaceID, conn.ID, refresh),
						expISO,
					)
				}
			}
		}
		if access == "" {
			return "", "", fmt.Errorf("oauth connection is not authorized yet")
		}
		return apiKey, access, nil

	case "service_account":
		access := s.unsealAISecret(conn.WorkspaceID, conn.ID, conn.OAuthAccessTokenEnc)
		expired := true
		if conn.OAuthTokenExpiresAt != "" {
			if t, pErr := time.Parse(time.RFC3339, conn.OAuthTokenExpiresAt); pErr == nil && time.Now().UTC().Add(60*time.Second).Before(t) {
				expired = false
			}
		}
		if access != "" && !expired {
			return "", access, nil
		}
		saRaw := s.unsealAISecret(conn.WorkspaceID, conn.ID, conn.ServiceAccountJSONEnc)
		if saRaw == "" {
			return "", "", fmt.Errorf("service account JSON not configured")
		}
		tok, expSec, mErr := s.mintGoogleServiceAccountToken(ctx, saRaw)
		if mErr != nil {
			return "", "", mErr
		}
		if expSec <= 0 {
			expSec = 3600
		}
		expISO := time.Now().UTC().Add(time.Duration(expSec) * time.Second).Format(time.RFC3339)
		_ = s.repo.UpdateAIProviderOAuthTokens(ctx, conn.ID, conn.WorkspaceID,
			s.sealAISecret(conn.WorkspaceID, conn.ID, tok), "", expISO)
		return "", tok, nil

	case "entra_oauth":
		tenant := strings.TrimSpace(conn.ProjectID)
		if tenant == "" {
			tenant = "common"
		}
		tokenURL := fmt.Sprintf("https://login.microsoftonline.com/%s/oauth2/v2.0/token", url.PathEscape(tenant))
		form := url.Values{}
		form.Set("grant_type", "client_credentials")
		form.Set("client_id", conn.OAuthClientID)
		form.Set("client_secret", s.unsealAISecret(conn.WorkspaceID, conn.ID, conn.OAuthClientSecretEnc))
		form.Set("scope", "https://cognitiveservices.azure.com/.default")
		st, raw, _, rErr := s.aiDoRequest(ctx, http.MethodPost, tokenURL, map[string]string{"Content-Type": "application/x-www-form-urlencoded"}, strings.NewReader(form.Encode()), false)
		if rErr != nil || st >= 400 {
			return "", "", fmt.Errorf("entra oauth failed: status=%d err=%v", st, rErr)
		}
		var tok struct {
			AccessToken string `json:"access_token"`
		}
		if json.Unmarshal(raw, &tok) != nil || tok.AccessToken == "" {
			return "", "", fmt.Errorf("entra response missing access_token")
		}
		return "", tok.AccessToken, nil

	default:
		return apiKey, apiKey, nil
	}
}

func mapOpenAISize(aspect string) string {
	switch aspect {
	case "9:16", "3:4":
		return "1024x1536"
	case "1:1":
		return "1024x1024"
	default:
		return "1536x1024"
	}
}

func decodeBase64OrFetchURL(ctx context.Context, s *Server, b64, imageURL string) ([]byte, string, error) {
	if strings.TrimSpace(b64) != "" {
		raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(b64))
		if err != nil {
			return nil, "", err
		}
		return raw, "image/png", nil
	}
	if strings.TrimSpace(imageURL) != "" {
		if strings.HasPrefix(imageURL, "data:") {
			idx := strings.Index(imageURL, ",")
			if idx > 0 {
				hdr := imageURL[:idx]
				mime := "image/png"
				if semi := strings.Index(hdr, ";"); semi > 5 {
					mime = hdr[5:semi]
				}
				raw, err := base64.StdEncoding.DecodeString(imageURL[idx+1:])
				return raw, mime, err
			}
		}
		st, raw, ct, err := s.aiDoRequest(ctx, http.MethodGet, imageURL, nil, nil, false)
		if err != nil || st >= 400 {
			return nil, "", fmt.Errorf("failed downloading generated image (%d): %v", st, err)
		}
		if ct == "" {
			ct = "image/png"
		}
		return raw, ct, nil
	}
	return nil, "", fmt.Errorf("provider response missing generated image bytes")
}

func (s *Server) invokeAIImageProvider(
	ctx context.Context,
	conn *db.AIProviderConnection,
	model, prompt, negativePrompt, aspectRatio string,
	targetW, targetH int,
	strength float64,
	sourceBytes []byte,
	sourceMime string,
) ([]byte, string, error) {
	if model == "" {
		model = conn.DefaultModel
	}
	fullPrompt := prompt
	if strings.TrimSpace(negativePrompt) != "" {
		fullPrompt += ". Avoid: " + strings.TrimSpace(negativePrompt)
	}
	apiKey, bearer, err := s.resolveBearerOrAPIKey(ctx, conn)
	if err != nil {
		return nil, "", err
	}

	customBase := strings.TrimRight(strings.TrimSpace(conn.EndpointURL), "/")

	switch conn.ProviderType {
	case "openai", "local_openai":
		base := "https://api.openai.com"
		if customBase != "" {
			base = customBase
		} else if conn.ProviderType == "local_openai" {
			return nil, "", fmt.Errorf("local_openai requires endpoint_url")
		}
		validateCustom := customBase != ""
		headers := map[string]string{}
		if bearer != "" {
			headers["Authorization"] = "Bearer " + bearer
		}
		if conn.OrgID != "" {
			headers["OpenAI-Organization"] = conn.OrgID
		}
		if len(sourceBytes) > 0 {
			var body bytes.Buffer
			mw := multipart.NewWriter(&body)
			_ = mw.WriteField("model", model)
			_ = mw.WriteField("prompt", fullPrompt)
			_ = mw.WriteField("size", mapOpenAISize(aspectRatio))
			h := make(textproto.MIMEHeader)
			h.Set("Content-Disposition", `form-data; name="image"; filename="source.png"`)
			if sourceMime == "" {
				sourceMime = "image/png"
			}
			h.Set("Content-Type", sourceMime)
			pw, _ := mw.CreatePart(h)
			_, _ = pw.Write(sourceBytes)
			_ = mw.Close()
			headers["Content-Type"] = mw.FormDataContentType()
			st, raw, _, reqErr := s.aiDoRequest(ctx, http.MethodPost, base+"/v1/images/edits", headers, &body, validateCustom)
			if reqErr != nil {
				return nil, "", reqErr
			}
			if st >= 400 {
				return nil, "", fmt.Errorf("openai edit failed (%d): %s", st, strings.TrimSpace(string(raw)))
			}
			var res struct {
				Data []struct {
					B64JSON string `json:"b64_json"`
					URL     string `json:"url"`
				} `json:"data"`
			}
			_ = json.Unmarshal(raw, &res)
			if len(res.Data) == 0 {
				return nil, "", fmt.Errorf("openai response empty")
			}
			return decodeBase64OrFetchURL(ctx, s, res.Data[0].B64JSON, res.Data[0].URL)
		}
		payload, _ := json.Marshal(map[string]any{
			"model":  model,
			"prompt": fullPrompt,
			"n":      1,
			"size":   mapOpenAISize(aspectRatio),
		})
		headers["Content-Type"] = "application/json"
		st, raw, _, reqErr := s.aiDoRequest(ctx, http.MethodPost, base+"/v1/images/generations", headers, bytes.NewReader(payload), validateCustom)
		if reqErr != nil {
			return nil, "", reqErr
		}
		if st >= 400 {
			return nil, "", fmt.Errorf("openai generate failed (%d): %s", st, strings.TrimSpace(string(raw)))
		}
		var res struct {
			Data []struct {
				B64JSON string `json:"b64_json"`
				URL     string `json:"url"`
			} `json:"data"`
		}
		_ = json.Unmarshal(raw, &res)
		if len(res.Data) == 0 {
			return nil, "", fmt.Errorf("openai response empty")
		}
		return decodeBase64OrFetchURL(ctx, s, res.Data[0].B64JSON, res.Data[0].URL)

	case "azure_openai":
		if customBase == "" {
			return nil, "", fmt.Errorf("azure_openai requires resource endpoint_url")
		}
		dep := model
		if dep == "" {
			dep = "gpt-image-1"
		}
		ep := fmt.Sprintf("%s/openai/deployments/%s/images/generations?api-version=2025-04-01-preview", customBase, url.PathEscape(dep))
		headers := map[string]string{"Content-Type": "application/json"}
		if conn.AuthMode == "entra_oauth" && bearer != "" {
			headers["Authorization"] = "Bearer " + bearer
		} else {
			headers["api-key"] = apiKey
		}
		payload, _ := json.Marshal(map[string]any{
			"prompt": fullPrompt,
			"n":      1,
			"size":   mapOpenAISize(aspectRatio),
		})
		st, raw, _, reqErr := s.aiDoRequest(ctx, http.MethodPost, ep, headers, bytes.NewReader(payload), true)
		if reqErr != nil {
			return nil, "", reqErr
		}
		if st >= 400 {
			return nil, "", fmt.Errorf("azure_openai failed (%d): %s", st, strings.TrimSpace(string(raw)))
		}
		var res struct {
			Data []struct {
				B64JSON string `json:"b64_json"`
				URL     string `json:"url"`
			} `json:"data"`
		}
		_ = json.Unmarshal(raw, &res)
		if len(res.Data) == 0 {
			return nil, "", fmt.Errorf("azure response empty")
		}
		return decodeBase64OrFetchURL(ctx, s, res.Data[0].B64JSON, res.Data[0].URL)

	case "google_gemini", "google_vertex":
		if model == "" {
			model = "gemini-2.5-flash-image"
		}
		var endpoint string
		headers := map[string]string{"Content-Type": "application/json"}
		validateCustom := customBase != ""
		if conn.ProviderType == "google_vertex" {
			region := conn.Region
			if region == "" {
				region = "europe-west4"
			}
			if customBase != "" {
				endpoint = customBase
			} else if strings.HasPrefix(model, "imagen-") {
				endpoint = fmt.Sprintf("https://%s-aiplatform.googleapis.com/v1/projects/%s/locations/%s/publishers/google/models/%s:predict",
					url.PathEscape(region), url.PathEscape(conn.ProjectID), url.PathEscape(region), url.PathEscape(model))
			} else {
				endpoint = fmt.Sprintf("https://%s-aiplatform.googleapis.com/v1/projects/%s/locations/%s/publishers/google/models/%s:generateContent",
					url.PathEscape(region), url.PathEscape(conn.ProjectID), url.PathEscape(region), url.PathEscape(model))
			}
			headers["Authorization"] = "Bearer " + bearer
		} else {
			if customBase != "" {
				endpoint = customBase
			} else {
				endpoint = fmt.Sprintf("https://generativelanguage.googleapis.com/v1beta/models/%s:generateContent?key=%s",
					url.PathEscape(model), url.QueryEscape(apiKey))
			}
		}

		// Imagen :predict payload vs Gemini :generateContent payload
		if strings.Contains(endpoint, ":predict") {
			inst := map[string]any{"prompt": fullPrompt}
			if len(sourceBytes) > 0 {
				inst["image"] = map[string]any{"bytesBase64Encoded": base64.StdEncoding.EncodeToString(sourceBytes)}
			}
			bodyBytes, _ := json.Marshal(map[string]any{
				"instances":  []any{inst},
				"parameters": map[string]any{"sampleCount": 1, "aspectRatio": aspectRatio},
			})
			st, raw, _, reqErr := s.aiDoRequest(ctx, http.MethodPost, endpoint, headers, bytes.NewReader(bodyBytes), validateCustom)
			if reqErr != nil {
				return nil, "", reqErr
			}
			if st >= 400 {
				return nil, "", fmt.Errorf("vertex imagen failed (%d): %s", st, strings.TrimSpace(string(raw)))
			}
			var pred struct {
				Predictions []struct {
					BytesBase64 string `json:"bytesBase64Encoded"`
					MimeType    string `json:"mimeType"`
				} `json:"predictions"`
			}
			_ = json.Unmarshal(raw, &pred)
			if len(pred.Predictions) == 0 || pred.Predictions[0].BytesBase64 == "" {
				return nil, "", fmt.Errorf("vertex imagen response empty")
			}
			mt := pred.Predictions[0].MimeType
			if mt == "" {
				mt = "image/png"
			}
			outBytes, err := base64.StdEncoding.DecodeString(pred.Predictions[0].BytesBase64)
			return outBytes, mt, err
		}

		parts := []any{map[string]any{"text": fullPrompt}}
		if len(sourceBytes) > 0 {
			if sourceMime == "" {
				sourceMime = "image/png"
			}
			parts = append(parts, map[string]any{
				"inlineData": map[string]any{
					"mimeType": sourceMime,
					"data":     base64.StdEncoding.EncodeToString(sourceBytes),
				},
			})
		}
		gemRatio := aspectRatio
		if gemRatio == "32:9" {
			gemRatio = "21:9"
		}
		bodyBytes, _ := json.Marshal(map[string]any{
			"contents": []any{map[string]any{"role": "user", "parts": parts}},
			"generationConfig": map[string]any{
				"responseModalities": []string{"TEXT", "IMAGE"},
				"imageConfig":        map[string]any{"aspectRatio": gemRatio},
			},
		})
		st, raw, _, reqErr := s.aiDoRequest(ctx, http.MethodPost, endpoint, headers, bytes.NewReader(bodyBytes), validateCustom)
		if reqErr != nil {
			return nil, "", reqErr
		}
		if st >= 400 {
			return nil, "", fmt.Errorf("gemini image failed (%d): %s", st, strings.TrimSpace(string(raw)))
		}
		var gem struct {
			Candidates []struct {
				Content struct {
					Parts []struct {
						InlineData *struct {
							MimeType string `json:"mimeType"`
							Data     string `json:"data"`
						} `json:"inlineData"`
					} `json:"parts"`
				} `json:"content"`
			} `json:"candidates"`
		}
		_ = json.Unmarshal(raw, &gem)
		for _, c := range gem.Candidates {
			for _, p := range c.Content.Parts {
				if p.InlineData != nil && p.InlineData.Data != "" {
					mt := p.InlineData.MimeType
					if mt == "" {
						mt = "image/png"
					}
					outBytes, err := base64.StdEncoding.DecodeString(p.InlineData.Data)
					return outBytes, mt, err
				}
			}
		}
		return nil, "", fmt.Errorf("gemini response contained no image part")

	case "bfl_flux":
		if model == "" {
			model = "flux-pro-1.1"
		}
		endpoint := fmt.Sprintf("https://api.bfl.ai/v1/%s", url.PathEscape(model))
		if customBase != "" {
			endpoint = customBase
		}
		reqMap := map[string]any{
			"prompt": fullPrompt,
			"width":  targetW - (targetW % 32),
			"height": targetH - (targetH % 32),
		}
		if len(sourceBytes) > 0 {
			reqMap["input_image"] = base64.StdEncoding.EncodeToString(sourceBytes)
		}
		payload, _ := json.Marshal(reqMap)
		st, raw, _, reqErr := s.aiDoRequest(ctx, http.MethodPost, endpoint, map[string]string{
			"x-key":        apiKey,
			"Content-Type": "application/json",
		}, bytes.NewReader(payload), customBase != "")
		if reqErr != nil || st >= 400 {
			return nil, "", fmt.Errorf("bfl flux failed (%d): %v %s", st, reqErr, strings.TrimSpace(string(raw)))
		}
		var initResp struct {
			PollingURL string `json:"polling_url"`
		}
		_ = json.Unmarshal(raw, &initResp)
		if initResp.PollingURL == "" {
			return nil, "", fmt.Errorf("bfl flux missing polling_url")
		}
		for i := 0; i < 25; i++ {
			pSt, pRaw, _, pErr := s.aiDoRequest(ctx, http.MethodGet, initResp.PollingURL, map[string]string{"x-key": apiKey}, nil, false)
			if pErr == nil && pSt < 400 {
				var poll struct {
					Status string `json:"status"`
					Result struct {
						Sample string `json:"sample"`
					} `json:"result"`
				}
				_ = json.Unmarshal(pRaw, &poll)
				if poll.Status == "Ready" && poll.Result.Sample != "" {
					return decodeBase64OrFetchURL(ctx, s, "", poll.Result.Sample)
				}
				if poll.Status == "Error" || poll.Status == "Failed" {
					return nil, "", fmt.Errorf("bfl flux generation failed: %s", poll.Status)
				}
			}
			select {
			case <-ctx.Done():
				return nil, "", ctx.Err()
			case <-time.After(800 * time.Millisecond):
			}
		}
		return nil, "", fmt.Errorf("bfl flux polling timed out")

	case "ideogram":
		endpoint := "https://api.ideogram.ai/v1/ideogram-v3/generate"
		if len(sourceBytes) > 0 {
			endpoint = "https://api.ideogram.ai/v1/ideogram-v3/remix"
		}
		if customBase != "" {
			endpoint = customBase
		}
		var body bytes.Buffer
		mw := multipart.NewWriter(&body)
		_ = mw.WriteField("prompt", fullPrompt)
		_ = mw.WriteField("rendering_speed", "DEFAULT")
		_ = mw.WriteField("aspect_ratio", strings.ReplaceAll(aspectRatio, ":", "x"))
		if len(sourceBytes) > 0 {
			h := make(textproto.MIMEHeader)
			h.Set("Content-Disposition", `form-data; name="image"; filename="source.png"`)
			h.Set("Content-Type", "image/png")
			pw, _ := mw.CreatePart(h)
			_, _ = pw.Write(sourceBytes)
			_ = mw.WriteField("image_weight", fmt.Sprintf("%d", int(strength*100)))
		}
		_ = mw.Close()
		st, raw, _, reqErr := s.aiDoRequest(ctx, http.MethodPost, endpoint, map[string]string{
			"Api-Key":      apiKey,
			"Content-Type": mw.FormDataContentType(),
		}, &body, customBase != "")
		if reqErr != nil || st >= 400 {
			return nil, "", fmt.Errorf("ideogram failed (%d): %v %s", st, reqErr, strings.TrimSpace(string(raw)))
		}
		var res struct {
			Data []struct {
				URL string `json:"url"`
			} `json:"data"`
		}
		_ = json.Unmarshal(raw, &res)
		if len(res.Data) == 0 || res.Data[0].URL == "" {
			return nil, "", fmt.Errorf("ideogram response empty")
		}
		return decodeBase64OrFetchURL(ctx, s, "", res.Data[0].URL)

	case "recraft":
		endpoint := "https://external.api.recraft.ai/v1/images/generations"
		if customBase != "" {
			endpoint = customBase
		}
		payload, _ := json.Marshal(map[string]any{
			"model":  model,
			"prompt": fullPrompt,
			"size":   fmt.Sprintf("%dx%d", targetW, targetH),
		})
		st, raw, _, reqErr := s.aiDoRequest(ctx, http.MethodPost, endpoint, map[string]string{
			"Authorization": "Bearer " + apiKey,
			"Content-Type":  "application/json",
		}, bytes.NewReader(payload), customBase != "")
		if reqErr != nil || st >= 400 {
			return nil, "", fmt.Errorf("recraft failed (%d): %v %s", st, reqErr, strings.TrimSpace(string(raw)))
		}
		var res struct {
			Data []struct {
				URL     string `json:"url"`
				B64JSON string `json:"b64_json"`
			} `json:"data"`
		}
		_ = json.Unmarshal(raw, &res)
		if len(res.Data) == 0 {
			return nil, "", fmt.Errorf("recraft response empty")
		}
		return decodeBase64OrFetchURL(ctx, s, res.Data[0].B64JSON, res.Data[0].URL)

	case "stability":
		endpoint := "https://api.stability.ai/v2beta/stable-image/generate/core"
		if len(sourceBytes) > 0 {
			endpoint = "https://api.stability.ai/v2beta/stable-image/control/sketch"
		}
		if customBase != "" {
			endpoint = customBase
		}
		var body bytes.Buffer
		mw := multipart.NewWriter(&body)
		_ = mw.WriteField("prompt", fullPrompt)
		_ = mw.WriteField("output_format", "png")
		_ = mw.WriteField("aspect_ratio", aspectRatio)
		if len(sourceBytes) > 0 {
			h := make(textproto.MIMEHeader)
			h.Set("Content-Disposition", `form-data; name="image"; filename="source.png"`)
			h.Set("Content-Type", "image/png")
			pw, _ := mw.CreatePart(h)
			_, _ = pw.Write(sourceBytes)
			_ = mw.WriteField("control_strength", fmt.Sprintf("%.2f", strength))
		}
		_ = mw.Close()
		st, raw, ct, reqErr := s.aiDoRequest(ctx, http.MethodPost, endpoint, map[string]string{
			"Authorization": "Bearer " + apiKey,
			"Accept":        "image/*",
			"Content-Type":  mw.FormDataContentType(),
		}, &body, customBase != "")
		if reqErr != nil || st >= 400 {
			return nil, "", fmt.Errorf("stability failed (%d): %v %s", st, reqErr, strings.TrimSpace(string(raw)))
		}
		if ct == "" {
			ct = "image/png"
		}
		return raw, ct, nil

	case "openrouter":
		endpoint := "https://openrouter.ai/api/v1/chat/completions"
		if customBase != "" {
			endpoint = customBase
		}
		var content []any
		content = append(content, map[string]any{"type": "text", "text": fullPrompt})
		if len(sourceBytes) > 0 {
			if sourceMime == "" {
				sourceMime = "image/png"
			}
			content = append(content, map[string]any{
				"type":      "image_url",
				"image_url": map[string]string{"url": "data:" + sourceMime + ";base64," + base64.StdEncoding.EncodeToString(sourceBytes)},
			})
		}
		payload, _ := json.Marshal(map[string]any{
			"model":      model,
			"modalities": []string{"image", "text"},
			"messages":   []any{map[string]any{"role": "user", "content": content}},
		})
		st, raw, _, reqErr := s.aiDoRequest(ctx, http.MethodPost, endpoint, map[string]string{
			"Authorization": "Bearer " + apiKey,
			"Content-Type":  "application/json",
		}, bytes.NewReader(payload), customBase != "")
		if reqErr != nil || st >= 400 {
			return nil, "", fmt.Errorf("openrouter failed (%d): %v %s", st, reqErr, strings.TrimSpace(string(raw)))
		}
		var res struct {
			Choices []struct {
				Message struct {
					Images []struct {
						ImageURL struct {
							URL string `json:"url"`
						} `json:"image_url"`
					} `json:"images"`
				} `json:"message"`
			} `json:"choices"`
		}
		_ = json.Unmarshal(raw, &res)
		if len(res.Choices) == 0 || len(res.Choices[0].Message.Images) == 0 {
			return nil, "", fmt.Errorf("openrouter response contained no image")
		}
		return decodeBase64OrFetchURL(ctx, s, "", res.Choices[0].Message.Images[0].ImageURL.URL)

	default:
		return nil, "", fmt.Errorf("unsupported AI provider %q", conn.ProviderType)
	}
}
