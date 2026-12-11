package api

import (
	"net/http"

	"github.com/whysignage/whysignage-core/pkg/version"
)

// BuildOpenAPI31Spec returns a strict OpenAPI 3.1.0 specification (JSON Schema Draft 2020-12)
// for WhySignage AI Agent, MCP, A2A, OAuth 2.1 PKCE, Approvals, and PQC Kill-Switch APIs.
func BuildOpenAPI31Spec(baseURL string) map[string]any {
	if baseURL == "" {
		baseURL = "http://localhost:8080"
	}
	return map[string]any{
		"openapi":           "3.1.0",
		"jsonSchemaDialect": "https://json-schema.org/draft/2020-12/schema",
		"info": map[string]any{
			"title":       "WhySignage Zero-Trust AI Agent & Signage API",
			"version":     version.Normalized(),
			"description": "Strict OpenAPI 3.1 interface for WhySignage Digital Signage with OAuth 2.1 PKCE scoped tokens, Draft-Only HITL governance, Visual Dry-Run previews, MCP Streamable HTTP, A2A async orchestration, and Hybrid PQC (Ed25519 + ML-DSA-65) rollback.",
			"license": map[string]any{
				"name": "AGPL-3.0-or-later",
				"url":  "https://www.gnu.org/licenses/agpl-3.0.en.html",
			},
		},
		"servers": []map[string]any{
			{"url": baseURL, "description": "WhySignage Core Server"},
		},
		"components": map[string]any{
			"securitySchemes": map[string]any{
				"OAuth2PKCE": map[string]any{
					"type":        "oauth2",
					"description": "OAuth 2.1 Authorization Code flow with mandatory PKCE S256 and short-lived rotating agent tokens.",
					"flows": map[string]any{
						"authorizationCode": map[string]any{
							"authorizationUrl": baseURL + "/api/v1/oauth/authorize",
							"tokenUrl":         baseURL + "/api/v1/oauth/token",
							"refreshUrl":       baseURL + "/api/v1/oauth/token",
							"scopes": map[string]string{
								"read:devices":      "Read display inventory and tags",
								"read:capabilities": "Read Smart TV and player hardware/codec capabilities",
								"read:schedules":    "Read active device schedules and overrides",
								"read:plugins":      "Read plugin catalog Easy/Pro schemas and workspace entitlements",
								"read:analytics":    "Read Proof-of-Play and DOOH summary analytics",
								"draft:playlists":   "Propose playlist draft updates (Draft-Only HITL)",
								"draft:media":       "Propose declarative slide/media drafts",
								"draft:slides":      "Propose declarative slide drafts on pre-approved presets",
								"draft:plugins":     "Propose plugin assignments restricted by allowed_plugins",
							},
						},
					},
				},
				"AgentBearer": map[string]any{
					"type":         "http",
					"scheme":       "bearer",
					"bearerFormat": "wsao_* or wsag_*",
				},
				"AdminJWT": map[string]any{
					"type":         "http",
					"scheme":       "bearer",
					"bearerFormat": "JWT",
				},
			},
			"schemas": map[string]any{
				"ErrorResponse": map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"required":             []string{"error"},
					"properties": map[string]any{
						"error":    map[string]any{"type": "string"},
						"msg":      map[string]any{"type": "string"},
						"category": map[string]any{"type": "string"},
					},
				},
				"CreateSlidePayload": map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"required":             []string{"intent_reason", "title", "template_preset", "headline"},
					"properties": map[string]any{
						"intent_reason":      map[string]any{"type": "string", "minLength": 10, "maxLength": 512},
						"title":              map[string]any{"type": "string", "minLength": 1, "maxLength": 120},
						"template_preset":    map[string]any{"type": "string", "enum": []string{"promo_card", "price_board", "announcement", "event_poster", "kpi_metric", "qr_cta"}},
						"headline":           map[string]any{"type": "string", "minLength": 1, "maxLength": 120},
						"subheadline":        map[string]any{"type": "string", "maxLength": 180},
						"body":               map[string]any{"type": "string", "maxLength": 400},
						"price_badge":        map[string]any{"type": "string", "maxLength": 32},
						"cta_label":          map[string]any{"type": "string", "maxLength": 64},
						"qr_url":             map[string]any{"type": "string", "format": "uri"},
						"accent_color":       map[string]any{"type": "string", "pattern": "^#[0-9a-fA-F]{6}$"},
						"duration_ms":        map[string]any{"type": "integer", "minimum": 1000, "maximum": 300000},
						"target_playlist_id": map[string]any{"type": "string"},
						"target_template_id": map[string]any{"type": "string"},
						"target_zone_id":     map[string]any{"type": "string"},
						"target_device_ids":  map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
						"target_tags":        map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
						"dry_run":            map[string]any{"type": "boolean"},
					},
				},
				"UpdatePlaylistPayload": map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"required":             []string{"intent_reason", "playlist_id", "items"},
					"properties": map[string]any{
						"intent_reason": map[string]any{"type": "string", "minLength": 10, "maxLength": 512},
						"playlist_id":   map[string]any{"type": "string", "minLength": 1},
						"name":          map[string]any{"type": "string", "maxLength": 120},
						"target_tags":   map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
						"dry_run":       map[string]any{"type": "boolean"},
						"items": map[string]any{
							"type": "array",
							"items": map[string]any{
								"type":                 "object",
								"additionalProperties": false,
								"required":             []string{"type"},
								"properties": map[string]any{
									"id":          map[string]any{"type": "string"},
									"media_id":    map[string]any{"type": "string"},
									"type":        map[string]any{"type": "string", "enum": []string{"image", "video", "pdf", "stream", "rtsp"}},
									"url":         map[string]any{"type": "string"},
									"duration_ms": map[string]any{"type": "integer", "minimum": 0, "maximum": 3600000},
								},
							},
						},
					},
				},
				"AssignPluginPayload": map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"required":             []string{"intent_reason", "plugin_id", "template_id", "zone_id", "config"},
					"properties": map[string]any{
						"intent_reason":     map[string]any{"type": "string", "minLength": 10, "maxLength": 512},
						"plugin_id":         map[string]any{"type": "string", "minLength": 1},
						"template_id":       map[string]any{"type": "string", "minLength": 1},
						"zone_id":           map[string]any{"type": "string", "minLength": 1},
						"mode":              map[string]any{"type": "string", "enum": []string{"easy", "pro"}},
						"config":            map[string]any{"type": "object"},
						"target_device_ids": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
						"target_tags":       map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
						"dry_run":           map[string]any{"type": "boolean"},
					},
				},
				"AgentDraftRequest": map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"required":             []string{"action", "payload"},
					"properties": map[string]any{
						"action": map[string]any{"type": "string", "enum": []string{"create_slide", "update_playlist", "assign_plugin"}},
						"payload": map[string]any{
							"oneOf": []map[string]any{
								{"$ref": "#/components/schemas/CreateSlidePayload"},
								{"$ref": "#/components/schemas/UpdatePlaylistPayload"},
								{"$ref": "#/components/schemas/AssignPluginPayload"},
							},
						},
					},
				},
				"AgentDraftResponse": map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"required":             []string{"status", "publish_mode", "intent_reason"},
					"properties": map[string]any{
						"draft_id":                 map[string]any{"type": "string"},
						"changeset_id":             map[string]any{"type": "string"},
						"status":                   map[string]any{"type": "string", "enum": []string{"dry_run_ok", "pending_approval", "committed"}},
						"publish_mode":             map[string]any{"type": "string", "enum": []string{"draft_only", "auto_publish"}},
						"intent_reason":            map[string]any{"type": "string"},
						"approval_request_id":      map[string]any{"type": "string"},
						"preview_url":              map[string]any{"type": "string"},
						"preview_width":            map[string]any{"type": "integer"},
						"preview_height":           map[string]any{"type": "integer"},
						"preview_orientation":      map[string]any{"type": "string"},
						"manifest_sequence_number": map[string]any{"type": "integer"},
					},
				},
				"OAuthTokenRequest": map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"required":             []string{"grant_type"},
					"properties": map[string]any{
						"grant_type":    map[string]any{"type": "string", "enum": []string{"authorization_code", "refresh_token"}},
						"code":          map[string]any{"type": "string"},
						"client_id":     map[string]any{"type": "string"},
						"client_secret": map[string]any{"type": "string"},
						"redirect_uri":  map[string]any{"type": "string", "format": "uri"},
						"code_verifier": map[string]any{"type": "string", "minLength": 43, "maxLength": 128},
						"refresh_token": map[string]any{"type": "string"},
						"scope":         map[string]any{"type": "string"},
						"resource":      map[string]any{"type": "string", "format": "uri"},
					},
				},
				"RevokeAndRollbackResponse": map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"required":             []string{"revoked_oauth_tokens", "deleted_pending_drafts", "rolled_back_changesets", "restored_manifest_sequence_number", "crypto_profile"},
					"properties": map[string]any{
						"revoked_oauth_tokens":              map[string]any{"type": "integer"},
						"closed_mcp_sessions":               map[string]any{"type": "integer"},
						"deleted_pending_drafts":            map[string]any{"type": "integer"},
						"rolled_back_changesets":            map[string]any{"type": "integer"},
						"preserved_human_edits":             map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
						"signed_manifest_count":             map[string]any{"type": "integer"},
						"restored_manifest_sequence_number": map[string]any{"type": "integer"},
						"crypto_profile":                    map[string]any{"type": "string"},
					},
				},
			},
		},
		"paths": map[string]any{
			"/.well-known/agent.json": map[string]any{
				"get": map[string]any{
					"operationId": "getA2AAgentCard",
					"summary":     "A2A Agent Card discovery document",
					"responses":   map[string]any{"200": map[string]any{"description": "A2A Agent Card JSON"}},
				},
			},
			"/.well-known/oauth-authorization-server": map[string]any{
				"get": map[string]any{
					"operationId": "getOAuthAuthorizationServerMetadata",
					"summary":     "RFC 8414 OAuth 2.1 PKCE metadata",
					"responses":   map[string]any{"200": map[string]any{"description": "OAuth 2.1 metadata JSON"}},
				},
			},
			"/api/v1/oauth/token": map[string]any{
				"post": map[string]any{
					"operationId": "exchangeOAuthToken",
					"summary":     "Exchange PKCE S256 authorization code or rotate refresh token",
					"requestBody": map[string]any{
						"required": true,
						"content": map[string]any{
							"application/json": map[string]any{
								"schema": map[string]any{"$ref": "#/components/schemas/OAuthTokenRequest"},
							},
						},
					},
					"responses": map[string]any{
						"200": map[string]any{"description": "Issued short-lived OAuth 2.1 token pair"},
						"400": map[string]any{"description": "Invalid PKCE verifier or grant", "content": map[string]any{"application/json": map[string]any{"schema": map[string]any{"$ref": "#/components/schemas/ErrorResponse"}}}},
					},
				},
			},
			"/api/v1/mcp": map[string]any{
				"post": map[string]any{
					"operationId": "postMCPStreamableHTTP",
					"summary":     "MCP 2025-03-26 Streamable HTTP JSON-RPC endpoint",
					"security":    []map[string]any{{"OAuth2PKCE": []string{}}, {"AgentBearer": []string{}}},
					"responses": map[string]any{
						"200": map[string]any{"description": "JSON-RPC response"},
						"403": map[string]any{"description": "Quarantined or forbidden", "content": map[string]any{"application/json": map[string]any{"schema": map[string]any{"$ref": "#/components/schemas/ErrorResponse"}}}},
					},
				},
			},
			"/api/v1/a2a": map[string]any{
				"post": map[string]any{
					"operationId": "postA2ATask",
					"summary":     "A2A asynchronous task orchestration endpoint",
					"security":    []map[string]any{{"OAuth2PKCE": []string{}}, {"AgentBearer": []string{}}},
					"responses": map[string]any{
						"200": map[string]any{"description": "A2A task response"},
					},
				},
			},
			"/api/v1/agent/devices": map[string]any{
				"get": map[string]any{
					"operationId": "agentListDevices",
					"summary":     "List display devices inside untrusted-content data boundary",
					"security":    []map[string]any{{"OAuth2PKCE": []string{"read:devices"}}, {"AgentBearer": []string{}}},
					"responses":   map[string]any{"200": map[string]any{"description": "Devices list"}},
				},
			},
			"/api/v1/agent/devices/{id}/capabilities": map[string]any{
				"get": map[string]any{
					"operationId": "agentGetDeviceCapabilities",
					"summary":     "Read device hardware/codec/RTSP/audio/cache capabilities",
					"parameters":  []map[string]any{{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}}},
					"security":    []map[string]any{{"OAuth2PKCE": []string{"read:capabilities"}}, {"AgentBearer": []string{}}},
					"responses":   map[string]any{"200": map[string]any{"description": "Device capabilities envelope"}},
				},
			},
			"/api/v1/agent/devices/{id}/schedule": map[string]any{
				"get": map[string]any{
					"operationId": "agentGetDeviceSchedule",
					"summary":     "Read device active schedule and online/offline status",
					"parameters":  []map[string]any{{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}}},
					"security":    []map[string]any{{"OAuth2PKCE": []string{"read:schedules"}}, {"AgentBearer": []string{}}},
					"responses":   map[string]any{"200": map[string]any{"description": "Device schedule"}},
				},
			},
			"/api/v1/agent/plugins/catalog": map[string]any{
				"get": map[string]any{
					"operationId": "agentGetPluginsCatalog",
					"summary":     "Read plugin Easy/Pro declarative schemas and workspace entitlements",
					"security":    []map[string]any{{"OAuth2PKCE": []string{"read:plugins"}}, {"AgentBearer": []string{}}},
					"responses":   map[string]any{"200": map[string]any{"description": "Plugins catalog"}},
				},
			},
			"/api/v1/agent/analytics/proof-of-play/summary": map[string]any{
				"get": map[string]any{
					"operationId": "agentGetProofOfPlaySummary",
					"summary":     "Read Proof-of-Play and DOOH campaign summary",
					"security":    []map[string]any{{"OAuth2PKCE": []string{"read:analytics"}}, {"AgentBearer": []string{}}},
					"responses":   map[string]any{"200": map[string]any{"description": "Proof-of-Play summary"}},
				},
			},
			"/api/v1/agent/drafts": map[string]any{
				"post": map[string]any{
					"operationId": "agentSubmitDraft",
					"summary":     "Submit a strict declarative draft (Draft-Only HITL + Visual Dry-Run PNG)",
					"security":    []map[string]any{{"OAuth2PKCE": []string{"draft:playlists"}}, {"AgentBearer": []string{}}},
					"requestBody": map[string]any{
						"required": true,
						"content": map[string]any{
							"application/json": map[string]any{
								"schema": map[string]any{"$ref": "#/components/schemas/AgentDraftRequest"},
							},
						},
					},
					"responses": map[string]any{
						"200": map[string]any{"description": "Dry-run passed or auto_publish committed", "content": map[string]any{"application/json": map[string]any{"schema": map[string]any{"$ref": "#/components/schemas/AgentDraftResponse"}}}},
						"202": map[string]any{"description": "Draft created awaiting human approval", "content": map[string]any{"application/json": map[string]any{"schema": map[string]any{"$ref": "#/components/schemas/AgentDraftResponse"}}}},
						"403": map[string]any{"description": "Blast-radius, scope, or quarantine denial", "content": map[string]any{"application/json": map[string]any{"schema": map[string]any{"$ref": "#/components/schemas/ErrorResponse"}}}},
						"422": map[string]any{"description": "Strict schema, anti-injection, or capability mismatch", "content": map[string]any{"application/json": map[string]any{"schema": map[string]any{"$ref": "#/components/schemas/ErrorResponse"}}}},
					},
				},
			},
			"/api/v1/agents/{id}/revoke-and-rollback": map[string]any{
				"post": map[string]any{
					"operationId": "adminRevokeAndRollbackAgent",
					"summary":     "1-Click Kill-Switch: revoke all agent tokens, delete pending drafts, and restore last human PQC-signed manifest",
					"parameters":  []map[string]any{{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}}},
					"security":    []map[string]any{{"AdminJWT": []string{}}},
					"responses": map[string]any{
						"200": map[string]any{"description": "Revoked and rolled back", "content": map[string]any{"application/json": map[string]any{"schema": map[string]any{"$ref": "#/components/schemas/RevokeAndRollbackResponse"}}}},
						"403": map[string]any{"description": "Forbidden for Agent Tokens or non-admin users", "content": map[string]any{"application/json": map[string]any{"schema": map[string]any{"$ref": "#/components/schemas/ErrorResponse"}}}},
					},
				},
			},
		},
		"webhooks": map[string]any{
			"device.offline": map[string]any{
				"post": map[string]any{"summary": "HMAC-SHA256 signed event emitted when a display goes offline", "responses": map[string]any{"200": map[string]any{"description": "Acknowledged"}}},
			},
			"draft.awaiting_approval": map[string]any{
				"post": map[string]any{"summary": "HMAC-SHA256 signed event emitted when an AI agent draft awaits HITL approval", "responses": map[string]any{"200": map[string]any{"description": "Acknowledged"}}},
			},
			"agent.quarantined": map[string]any{
				"post": map[string]any{"summary": "HMAC-SHA256 signed event emitted when an AI agent is quarantined by rate-limit or circuit-breaker", "responses": map[string]any{"200": map[string]any{"description": "Acknowledged"}}},
			},
			"weather_trigger.fired": map[string]any{
				"post": map[string]any{"summary": "HMAC-SHA256 signed event emitted when a weather trigger activates", "responses": map[string]any{"200": map[string]any{"description": "Acknowledged"}}},
			},
		},
	}
}

func (s *Server) handleOpenAPI31Spec(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, BuildOpenAPI31Spec(s.discoveryBaseURL(r)))
}
