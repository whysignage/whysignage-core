package protocol

// RelayEnvelope is the framing structure routed by whysignage-relay between servers and clients.
type RelayEnvelope struct {
	Type             string `json:"type"`
	ServerID         string `json:"server_id,omitempty"`
	SessionID        string `json:"session_id,omitempty"`
	Nonce            string `json:"nonce,omitempty"`
	ServerPubB64     string `json:"server_pub_b64,omitempty"`
	ServerX25519     string `json:"server_x25519_b64,omitempty"`
	ClientX25519     string `json:"client_x25519_b64,omitempty"`
	SignatureB64     string `json:"signature_b64,omitempty"`
	LicenseClaimsB64 string `json:"license_claims_b64,omitempty"`
	LicenseSigB64    string `json:"license_sig_b64,omitempty"`
	Tier             string `json:"tier,omitempty"`               // community, self_hosted, relay_pro
	EffectiveCapMbps int    `json:"effective_cap_mbps,omitempty"`
	Region           string `json:"region,omitempty"`
	FrameClass       string `json:"frame_class,omitempty"` // "control" or "media"
	CiphertextB64    string `json:"ciphertext_b64,omitempty"`
	PeerEndpoint     string `json:"peer_endpoint,omitempty"`
	Error            string `json:"error,omitempty"`
}

// TunnelHTTPRequest is serialized inside E2E-encrypted RelayEnvelope payloads for tunneled API calls.
type TunnelHTTPRequest struct {
	RequestID string            `json:"request_id"`
	Method    string            `json:"method"`
	Path      string            `json:"path"`
	Headers   map[string]string `json:"headers,omitempty"`
	BodyB64   string            `json:"body_b64,omitempty"`
}

// TunnelHTTPResponse is returned inside E2E-encrypted RelayEnvelope payloads.
type TunnelHTTPResponse struct {
	RequestID  string            `json:"request_id"`
	StatusCode int               `json:"status_code"`
	Headers    map[string]string `json:"headers,omitempty"`
	BodyB64    string            `json:"body_b64,omitempty"`
	ChunkIndex int               `json:"chunk_index,omitempty"`
	ChunkTotal int               `json:"chunk_total,omitempty"`
}
