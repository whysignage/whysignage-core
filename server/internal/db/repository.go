package db

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	wscrypto "github.com/whysignage/whysignage-core/pkg/crypto"
	"github.com/whysignage/whysignage-core/pkg/pqc"
	"github.com/whysignage/whysignage-core/pkg/protocol"
)

var ErrNotFound = errors.New("record not found")

// flexBool scans SQLite integers (0/1), PostgreSQL booleans, text flags, or NULL into bool.
type flexBool struct {
	val        bool
	defaultVal bool
}

func (f *flexBool) Scan(src any) error {
	if src == nil {
		f.val = f.defaultVal
		return nil
	}
	switch v := src.(type) {
	case bool:
		f.val = v
	case int64:
		f.val = v != 0
	case uint64:
		f.val = v != 0
	case float64:
		f.val = v != 0
	case []byte:
		s := strings.ToLower(strings.TrimSpace(string(v)))
		f.val = s == "1" || s == "true" || s == "t" || s == "yes" || s == "on"
	case string:
		s := strings.ToLower(strings.TrimSpace(v))
		f.val = s == "1" || s == "true" || s == "t" || s == "yes" || s == "on"
	default:
		f.val = f.defaultVal
	}
	return nil
}

type Workspace struct {
	ID                      string `json:"id"`
	Name                    string `json:"name"`
	ServerID                string `json:"server_id"`
	UIMode                  string `json:"ui_mode"`
	DefaultLocale           string `json:"default_locale"`
	ServerPubEd25519        string `json:"server_pub_ed25519"`
	ServerPrivEd25519       string `json:"-"`
	ServerPubX25519         string `json:"server_pub_x25519"`
	ServerPrivX25519        string `json:"-"`
	ServerKeyID             string `json:"server_key_id,omitempty"`
	ServerPubMLDSA65        string `json:"server_pub_mldsa65,omitempty"`
	ServerPrivMLDSA65Enc    string `json:"-"`
	ServerPrivEd25519Enc    string `json:"-"`
	ServerPrivX25519Enc     string `json:"-"`
	KeyRotationCertJSON     string `json:"-"`
	EnvelopeSeq             uint64 `json:"envelope_seq,omitempty"`
	PairingWindowUntil      string `json:"pairing_window_until,omitempty"`
	MaxPendingDevices       int    `json:"max_pending_devices"`
	KioskUnlockPasswordHash string `json:"-"`
	KioskPasswordSet        bool   `json:"kiosk_password_set"`
	MapTileURL              string `json:"map_tile_url,omitempty"`
	RetentionDays           int    `json:"retention_days"`
	AgentsFrozen            bool   `json:"agents_frozen"`
	CreatedAt               string `json:"created_at"`
}

type User struct {
	ID                string `json:"id"`
	WorkspaceID       string `json:"workspace_id"`
	Email             string `json:"email"`
	Name              string `json:"name"`
	PasswordHash      string `json:"-"`
	Role              string `json:"role"`
	RoleID            string `json:"role_id"`
	Locale            string `json:"locale"`
	UIMode            string `json:"ui_mode,omitempty"`
	ApprovalStatus    string `json:"approval_status,omitempty"`
	PasskeyCount      int    `json:"passkey_count,omitempty"`
	EmailOTPEnabled   bool   `json:"email_otp_enabled,omitempty"`
	PasskeyMFAEnabled bool   `json:"passkey_mfa_enabled,omitempty"`
	CreatedAt         string `json:"created_at"`
}

type DeviceGroup struct {
	ID                      string `json:"id"`
	WorkspaceID             string `json:"workspace_id"`
	Name                    string `json:"name"`
	Description             string `json:"description"`
	KioskUnlockPasswordHash string `json:"-"`
	KioskPasswordSet        bool   `json:"kiosk_password_set"`
	ApprovalPolicy          string `json:"approval_policy"`
	RequiredApprovals       int    `json:"required_approvals"`
	AudioProfileID          string `json:"audio_profile_id,omitempty"`
	CreatedAt               string `json:"created_at"`
}

type Device struct {
	ID                 string                               `json:"id"`
	WorkspaceID        string                               `json:"workspace_id"`
	Name               string                               `json:"name"`
	Hostname           string                               `json:"hostname"`
	OSType             string                               `json:"os_type"`
	Resolution         string                               `json:"resolution"`
	AppVersion         string                               `json:"app_version"`
	PairingStatus      string                               `json:"pairing_status"`
	PubEd25519         string                               `json:"pub_ed25519"`
	PubX25519          string                               `json:"pub_x25519"`
	PubMLDSA65         string                               `json:"pub_mldsa65,omitempty"`
	CryptoProfile      string                               `json:"crypto_profile"`
	MinCryptoProfile   string                               `json:"min_crypto_profile"`
	PairingNonce       string                               `json:"pairing_nonce,omitempty"`
	PairingCertV2JSON  string                               `json:"-"`
	CodeCommitment     string                               `json:"-"`
	CodeExpiresAt      string                               `json:"code_expires_at,omitempty"`
	SAS                string                               `json:"sas,omitempty"`
	GroupID            string                               `json:"group_id,omitempty"`
	TemplateID         string                               `json:"template_id,omitempty"`
	DeviceMode         string                               `json:"device_mode"`
	BillingProfile     string                               `json:"billing_profile"`
	AudioProfileID     string                               `json:"audio_profile_id,omitempty"`
	Status             string                               `json:"status"`
	LastHeartbeat      string                               `json:"last_heartbeat,omitempty"`
	TelemetryJSON      string                               `json:"telemetry_json"`
	Lat                *float64                             `json:"lat,omitempty"`
	Lng                *float64                             `json:"lng,omitempty"`
	LocationLabel      string                               `json:"location_label,omitempty"`
	OTAChannel         string                               `json:"ota_channel"`
	LastScreenshotAt   string                               `json:"last_screenshot_at,omitempty"`
	CreatedAt          string                               `json:"created_at"`
	AssignmentLocked   bool                                 `json:"assignment_locked"`
	Tags               []string                             `json:"tags"`
	Platform           string                               `json:"platform,omitempty"`
	RuntimeEngine      string                               `json:"runtime_engine,omitempty"`
	CapabilitiesJSON   string                               `json:"-"`
	DeviceCapabilities *protocol.DeviceCapabilitiesEnvelope `json:"device_capabilities,omitempty"`
}

type MediaVariant struct {
	Profile    string `json:"profile"`
	Codec      string `json:"codec,omitempty"`
	Resolution string `json:"resolution,omitempty"`
	MimeType   string `json:"mime_type"`
	SHA256Hash string `json:"sha256_hash"`
	SizeBytes  int64  `json:"size_bytes"`
}

type MediaAsset struct {
	ID               string                  `json:"id"`
	WorkspaceID      string                  `json:"workspace_id"`
	Filename         string                  `json:"filename"`
	MimeType         string                  `json:"mime_type"`
	SizeBytes        int64                   `json:"size_bytes"`
	DurationMs       int64                   `json:"duration_ms"`
	SHA256Hash       string                  `json:"sha256_hash"`
	Tags             []string                `json:"tags"`
	ChromaKey        *protocol.ChromaKeySpec `json:"chroma_key,omitempty"`
	HasAudio         bool                    `json:"has_audio"`
	ValidFrom        string                  `json:"valid_from,omitempty"`
	ExpiresAt        string                  `json:"expires_at,omitempty"`
	AutoArchive      bool                    `json:"auto_archive"`
	ArchivedAt       string                  `json:"archived_at,omitempty"`
	ExpiryNotifiedAt string                  `json:"expiry_notified_at,omitempty"`
	SourceAssetID    string                  `json:"source_asset_id,omitempty"`
	Variants         []MediaVariant          `json:"variants,omitempty"`
	ApprovalStatus   string                  `json:"approval_status,omitempty"`
	ImpressionURLs   []string                `json:"impression_urls,omitempty"`
	NURL             string                  `json:"nurl,omitempty"`
	LoudnessLUFS     *float64                `json:"loudness_lufs,omitempty"`
	CreatedAt        string                  `json:"created_at"`
}

type Template struct {
	ID          string              `json:"id"`
	WorkspaceID string              `json:"workspace_id"`
	Name        string              `json:"name"`
	Width       int                 `json:"width"`
	Height      int                 `json:"height"`
	Zones       []protocol.ZoneSpec `json:"zones"`
	CreatedAt   string              `json:"created_at"`
	UpdatedAt   string              `json:"updated_at"`
}

type Playlist struct {
	ID                         string                      `json:"id"`
	WorkspaceID                string                      `json:"workspace_id"`
	Name                       string                      `json:"name"`
	SyncEnabled                bool                        `json:"sync_enabled"`
	EpochAnchorMs              int64                       `json:"epoch_anchor_ms"`
	DefaultTransition          string                      `json:"default_transition"`
	DefaultTransitionDirection string                      `json:"default_transition_direction"`
	Items                      []protocol.PlaylistItemSpec `json:"items"`
	SmartRule                  string                      `json:"smart_rule,omitempty"`
	SmartSort                  string                      `json:"smart_sort,omitempty"`
	CreatedAt                  string                      `json:"created_at"`
	UpdatedAt                  string                      `json:"updated_at"`
}

type EnrollmentToken struct {
	ID                    string `json:"id"`
	WorkspaceID           string `json:"workspace_id"`
	TokenHash             string `json:"-"`
	TargetGroupID         string `json:"target_group_id,omitempty"`
	MaxUses               int    `json:"max_uses"`
	UsedCount             int    `json:"used_count"`
	ExpiresAt             string `json:"expires_at"`
	RequireManualApproval bool   `json:"require_manual_approval"`
	CreatedAt             string `json:"created_at"`
}

type AuditLog struct {
	ID          string `json:"id"`
	WorkspaceID string `json:"workspace_id"`
	ActorID     string `json:"actor_id"`
	Action      string `json:"action"`
	TargetType  string `json:"target_type"`
	TargetID    string `json:"target_id"`
	Severity    string `json:"severity"`
	DetailsJSON string `json:"details_json"`
	CreatedAt   string `json:"created_at"`
}

type Repository struct {
	db           *DB
	kekMu        sync.RWMutex
	kek          [32]byte
	hasKEK       bool
	ephemeralKEK bool
}

func NewRepository(database *DB) *Repository {
	r := &Repository{db: database}
	if pqc.HasConfiguredEnvKEK() {
		r.kek = pqc.DeriveKEK(nil)
		r.hasKEK = true
		r.ephemeralKEK = false
	} else {
		// Never encrypt keys with a static fallback constant: generate a fresh random
		// per-instance ephemeral KEK until SetKEK configures the server's active KEK.
		_, _ = rand.Read(r.kek[:])
		r.hasKEK = true
		r.ephemeralKEK = true
	}
	return r
}

// ActiveKEK returns the currently configured 32-byte AES-256-GCM key used to seal secrets at rest.
func (r *Repository) ActiveKEK() [32]byte {
	r.kekMu.RLock()
	kek := r.kek
	r.kekMu.RUnlock()
	return kek
}

// HasExplicitKEK reports whether SetKEK (or configured env KEK) explicitly initialized the repository KEK
// rather than using an in-memory ephemeral test KEK.
func (r *Repository) HasExplicitKEK() bool {
	r.kekMu.RLock()
	ok := r.hasKEK && !r.ephemeralKEK
	r.kekMu.RUnlock()
	return ok
}

// SetKEK configures the 32-byte AES-256-GCM key used to encrypt sensitive repository secrets at rest
// (workspace Ed25519/X25519/ML-DSA-65 private keys, SMTP credentials, etc.) and migrates any
// workspace keys sealed under the previous in-memory KEK or legacy plaintext columns.
func (r *Repository) SetKEK(kek [32]byte) {
	r.kekMu.Lock()
	prev := r.kek
	had := r.hasKEK
	r.kek = kek
	r.hasKEK = true
	r.ephemeralKEK = false
	r.kekMu.Unlock()
	if had && prev != kek && r.db != nil {
		_ = r.MigrateWorkspaceKeysAtRest(context.Background(), prev)
	}
}

func (r *Repository) sealSecret(aad, plain string) string {
	if plain == "" || strings.HasPrefix(plain, "enc:v1:") {
		return plain
	}
	r.kekMu.RLock()
	has := r.hasKEK
	kek := r.kek
	r.kekMu.RUnlock()
	if !has {
		return plain
	}
	sealed, err := wscrypto.EncryptAES256GCM(kek[:], []byte(plain), []byte(aad))
	if err != nil {
		return plain
	}
	return "enc:v1:" + base64.StdEncoding.EncodeToString(sealed)
}

func (r *Repository) openSecret(aad, stored string) string {
	if !strings.HasPrefix(stored, "enc:v1:") {
		return stored
	}
	r.kekMu.RLock()
	has := r.hasKEK
	kek := r.kek
	r.kekMu.RUnlock()
	if !has {
		return stored
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(stored, "enc:v1:"))
	if err != nil {
		return ""
	}
	plain, err := wscrypto.DecryptAES256GCM(kek[:], raw, []byte(aad))
	if err != nil {
		return ""
	}
	return string(plain)
}

func nowRFC3339() string {
	return time.Now().UTC().Format(time.RFC3339)
}

// EnsureDefaultWorkspace bootstraps the single-organization Core workspace and cryptographic identity on first boot.
func (r *Repository) EnsureDefaultWorkspace(ctx context.Context) (*Workspace, error) {
	ws, err := r.GetDefaultWorkspace(ctx)
	if err == nil {
		_ = r.EnsureSystemRoles(ctx, ws.ID)
		return ws, nil
	}
	if !errors.Is(err, ErrNotFound) {
		return nil, err
	}
	return r.insertWorkspaceWithKeys(ctx, "ws-default", "WhySignage Organization", "it")
}

// CreateWorkspace creates an additional isolated workspace with its own cryptographic server identity.
func (r *Repository) CreateWorkspace(ctx context.Context, name, locale string) (*Workspace, error) {
	if strings.TrimSpace(locale) == "" {
		locale = "en"
	}
	return r.insertWorkspaceWithKeys(ctx, "ws-"+uuid.NewString()[:8], strings.TrimSpace(name), strings.TrimSpace(locale))
}

// DeleteWorkspace removes a workspace by ID (used to roll back failed provisioning).
func (r *Repository) DeleteWorkspace(ctx context.Context, id string) error {
	_, err := r.db.Exec(ctx, `DELETE FROM workspaces WHERE id = ?`, id)
	return err
}

func (r *Repository) insertWorkspaceWithKeys(ctx context.Context, id, name, locale string) (*Workspace, error) {
	serverID, err := wscrypto.GenerateServerID()
	if err != nil {
		return nil, err
	}
	kp, err := pqc.GenerateHybridKeyPair()
	if err != nil {
		return nil, err
	}
	xPriv, xPub, err := wscrypto.GenerateX25519KeyPair()
	if err != nil {
		return nil, err
	}
	kek := r.ActiveKEK()
	mlEnc, err := pqc.SealSecret(kek, kp.MLDSASeed[:])
	if err != nil {
		return nil, err
	}
	edEnc, err := pqc.SealSecret(kek, kp.EdSeed[:])
	if err != nil {
		return nil, err
	}
	xEnc, err := pqc.SealSecret(kek, xPriv.Bytes())
	if err != nil {
		return nil, err
	}
	keyID := "srv_key_" + strings.ReplaceAll(uuid.NewString()[:13], "-", "")

	ws := &Workspace{
		ID:                   id,
		Name:                 name,
		ServerID:             serverID,
		UIMode:               "easy",
		DefaultLocale:        locale,
		ServerPubEd25519:     wscrypto.EncodeBase64(kp.EdPub),
		ServerPrivEd25519:    wscrypto.EncodeBase64(kp.EdPriv),
		ServerPubX25519:      wscrypto.EncodeBase64(xPub.Bytes()),
		ServerPrivX25519:     wscrypto.EncodeBase64(xPriv.Bytes()),
		ServerKeyID:          keyID,
		ServerPubMLDSA65:     pqc.EncodeBase64URL(kp.MLDSAPub.Bytes()),
		ServerPrivMLDSA65Enc: mlEnc,
		ServerPrivEd25519Enc: edEnc,
		ServerPrivX25519Enc:  xEnc,
		MaxPendingDevices:    20,
		CreatedAt:            nowRFC3339(),
	}

	// Never store plaintext private keys in SQL: legacy server_priv_ed25519 and server_priv_x25519
	// columns remain empty while AES-256-GCM sealed ciphertexts live in *_enc columns.
	_, err = r.db.Exec(ctx, `
		INSERT INTO workspaces (
			id, name, server_id, ui_mode, default_locale,
			server_pub_ed25519, server_priv_ed25519, server_pub_x25519, server_priv_x25519,
			server_key_id, server_pub_mldsa65, server_priv_mldsa65_enc, server_priv_ed25519_enc, server_priv_x25519_enc,
			pairing_window_until, max_pending_devices, created_at
		) VALUES (?, ?, ?, ?, ?, ?, '', ?, '', ?, ?, ?, ?, ?, NULL, ?, ?)`,
		ws.ID, ws.Name, ws.ServerID, ws.UIMode, ws.DefaultLocale,
		ws.ServerPubEd25519, ws.ServerPubX25519,
		ws.ServerKeyID, ws.ServerPubMLDSA65, ws.ServerPrivMLDSA65Enc, ws.ServerPrivEd25519Enc, ws.ServerPrivX25519Enc,
		ws.MaxPendingDevices, ws.CreatedAt,
	)
	if err != nil {
		return nil, err
	}
	if err := r.EnsureSystemRoles(ctx, ws.ID); err != nil {
		return nil, err
	}
	return ws, nil
}

const workspaceSelectCols = `id, name, server_id, ui_mode, default_locale,
		       server_pub_ed25519, server_priv_ed25519, server_pub_x25519, server_priv_x25519,
		       COALESCE(server_key_id, ''), COALESCE(server_pub_mldsa65, ''), COALESCE(server_priv_mldsa65_enc, ''), COALESCE(server_priv_ed25519_enc, ''), COALESCE(server_priv_x25519_enc, ''),
		       COALESCE(key_rotation_cert_json, ''), COALESCE(envelope_seq, 0),
		       COALESCE(pairing_window_until, ''), max_pending_devices,
		       COALESCE(kiosk_unlock_password_hash, ''), COALESCE(map_tile_url, ''), COALESCE(retention_days, 30), COALESCE(agents_frozen, 0), created_at`

func (r *Repository) unsealWorkspaceInMemory(ws *Workspace) {
	if ws == nil {
		return
	}
	kek := r.ActiveKEK()
	if ws.ServerPrivEd25519 == "" && ws.ServerPrivEd25519Enc != "" {
		raw, err := pqc.OpenSecret(kek, ws.ServerPrivEd25519Enc)
		if err != nil {
			raw, err = pqc.OpenSecret(pqc.LegacyBootstrapKEK(), ws.ServerPrivEd25519Enc)
		}
		if err == nil {
			if len(raw) == ed25519.SeedSize {
				ws.ServerPrivEd25519 = wscrypto.EncodeBase64(ed25519.NewKeyFromSeed(raw))
			} else if len(raw) == ed25519.PrivateKeySize {
				ws.ServerPrivEd25519 = wscrypto.EncodeBase64(raw)
			}
		}
	}
	if ws.ServerPrivX25519 == "" && ws.ServerPrivX25519Enc != "" {
		raw, err := pqc.OpenSecret(kek, ws.ServerPrivX25519Enc)
		if err != nil {
			raw, err = pqc.OpenSecret(pqc.LegacyBootstrapKEK(), ws.ServerPrivX25519Enc)
		}
		if err == nil && len(raw) == 32 {
			ws.ServerPrivX25519 = wscrypto.EncodeBase64(raw)
		}
	}
}

func (r *Repository) scanWorkspace(sc interface{ Scan(...any) error }) (*Workspace, error) {
	var ws Workspace
	var frozen flexBool
	var seqInt int64
	err := sc.Scan(
		&ws.ID, &ws.Name, &ws.ServerID, &ws.UIMode, &ws.DefaultLocale,
		&ws.ServerPubEd25519, &ws.ServerPrivEd25519, &ws.ServerPubX25519, &ws.ServerPrivX25519,
		&ws.ServerKeyID, &ws.ServerPubMLDSA65, &ws.ServerPrivMLDSA65Enc, &ws.ServerPrivEd25519Enc, &ws.ServerPrivX25519Enc,
		&ws.KeyRotationCertJSON, &seqInt,
		&ws.PairingWindowUntil, &ws.MaxPendingDevices, &ws.KioskUnlockPasswordHash, &ws.MapTileURL, &ws.RetentionDays, &frozen, &ws.CreatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if seqInt > 0 {
		ws.EnvelopeSeq = uint64(seqInt)
	}
	ws.AgentsFrozen = frozen.val
	ws.KioskPasswordSet = ws.KioskUnlockPasswordHash != ""
	if ws.RetentionDays <= 0 {
		ws.RetentionDays = 30
	}
	r.unsealWorkspaceInMemory(&ws)
	return &ws, nil
}

func (r *Repository) GetDefaultWorkspace(ctx context.Context) (*Workspace, error) {
	row := r.db.QueryRow(ctx, `SELECT `+workspaceSelectCols+` FROM workspaces ORDER BY created_at ASC LIMIT 1`)
	return r.scanWorkspace(row)
}

// SetWorkspaceAgentsFrozen toggles the global emergency kill-switch blocking all MCP/A2A agent calls in a workspace.
func (r *Repository) SetWorkspaceAgentsFrozen(ctx context.Context, id string, frozen bool) error {
	val := 0
	if frozen {
		val = 1
	}
	_, err := r.db.Exec(ctx, `UPDATE workspaces SET agents_frozen = ? WHERE id = ?`, val, id)
	return err
}

func (r *Repository) SetWorkspaceRetentionDays(ctx context.Context, id string, days int) error {
	if days < 1 {
		days = 1
	}
	_, err := r.db.Exec(ctx, `UPDATE workspaces SET retention_days = ? WHERE id = ?`, days, id)
	return err
}

func (r *Repository) UpdateWorkspace(ctx context.Context, id, name, uiMode, locale string, maxPending int) error {
	_, err := r.db.Exec(ctx, `
		UPDATE workspaces SET name = ?, ui_mode = ?, default_locale = ?, max_pending_devices = ? WHERE id = ?`,
		name, uiMode, locale, maxPending, id,
	)
	return err
}

func (r *Repository) SetWorkspaceKioskPasswordHash(ctx context.Context, id, hash string) error {
	_, err := r.db.Exec(ctx, `
		UPDATE workspaces SET kiosk_unlock_password_hash = ? WHERE id = ?`,
		hash, id,
	)
	return err
}

func (r *Repository) SetWorkspaceMapTileURL(ctx context.Context, id, mapTileURL string) error {
	_, err := r.db.Exec(ctx, `
		UPDATE workspaces SET map_tile_url = ? WHERE id = ?`,
		mapTileURL, id,
	)
	return err
}

func (r *Repository) HasWorkspaceServerID(ctx context.Context, serverID string) (bool, error) {
	clean := strings.TrimSpace(serverID)
	if clean == "" {
		return false, nil
	}
	var n int
	err := r.db.QueryRow(ctx, `SELECT COUNT(*) FROM workspaces WHERE LOWER(server_id) = LOWER(?)`, clean).Scan(&n)
	return n > 0, err
}

func (r *Repository) SetPairingWindow(ctx context.Context, id, untilRFC3339 string) error {
	if untilRFC3339 == "" {
		_, err := r.db.Exec(ctx, `UPDATE workspaces SET pairing_window_until = NULL WHERE id = ?`, id)
		return err
	}
	_, err := r.db.Exec(ctx, `UPDATE workspaces SET pairing_window_until = ? WHERE id = ?`, untilRFC3339, id)
	return err
}

func (r *Repository) CountUsers(ctx context.Context) (int, error) {
	var n int
	err := r.db.QueryRow(ctx, `SELECT COUNT(*) FROM users`).Scan(&n)
	return n, err
}

func (r *Repository) CreateUser(ctx context.Context, u *User) error {
	if u.ID == "" {
		u.ID = "usr-" + uuid.NewString()[:8]
	}
	if u.CreatedAt == "" {
		u.CreatedAt = nowRFC3339()
	}
	if u.RoleID == "" && u.Role != "" {
		if roleObj, err := r.GetRoleBySlug(ctx, u.WorkspaceID, u.Role); err == nil {
			u.RoleID = roleObj.ID
		}
	}
	if strings.TrimSpace(u.ApprovalStatus) == "" {
		u.ApprovalStatus = "approved"
	}
	_, err := r.db.Exec(ctx, `
		INSERT INTO users (id, workspace_id, email, name, password_hash, role, role_id, locale, ui_mode, approval_status, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		u.ID, u.WorkspaceID, u.Email, u.Name, u.PasswordHash, u.Role, u.RoleID, u.Locale, u.UIMode, u.ApprovalStatus, u.CreatedAt,
	)
	return err
}

func (r *Repository) GetUserByEmail(ctx context.Context, email string) (*User, error) {
	row := r.db.QueryRow(ctx, `
		SELECT id, workspace_id, email, name, password_hash, role, COALESCE(role_id, ''), locale, COALESCE(ui_mode, ''), COALESCE(approval_status, 'approved'), created_at
		FROM users WHERE email = ?`, email)
	var u User
	err := row.Scan(&u.ID, &u.WorkspaceID, &u.Email, &u.Name, &u.PasswordHash, &u.Role, &u.RoleID, &u.Locale, &u.UIMode, &u.ApprovalStatus, &u.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if strings.TrimSpace(u.ApprovalStatus) == "" {
		u.ApprovalStatus = "approved"
	}
	return &u, err
}

func (r *Repository) CountPendingDevices(ctx context.Context, workspaceID string) (int, error) {
	var n int
	err := r.db.QueryRow(ctx, `SELECT COUNT(*) FROM devices WHERE workspace_id = ? AND pairing_status = 'pending'`, workspaceID).Scan(&n)
	return n, err
}

func (r *Repository) UpsertPendingDevice(ctx context.Context, d *Device) error {
	mode := NormalizeDeviceMode(d.DeviceMode)
	billingProf := DeriveBillingProfile(mode, d.BillingProfile)
	d.DeviceMode = mode
	d.BillingProfile = billingProf
	cProf := strings.TrimSpace(d.CryptoProfile)
	if cProf == "" {
		cProf = pqc.ProfileEd25519V1
	}
	minProf := strings.TrimSpace(d.MinCryptoProfile)
	if minProf == "" {
		minProf = cProf
	}
	d.CryptoProfile = cProf
	d.MinCryptoProfile = minProf
	existing, err := r.GetDeviceByPubKey(ctx, d.PubEd25519)
	if err == nil {
		d.ID = existing.ID
		_, err = r.db.Exec(ctx, `
			UPDATE devices
			SET workspace_id = ?, hostname = ?, os_type = ?, resolution = ?, app_version = ?, pub_x25519 = ?,
			    pub_mldsa65 = ?, crypto_profile = ?, min_crypto_profile = ?, pairing_nonce = ?,
			    code_commitment = ?, code_expires_at = ?, sas = ?, pairing_status = ?, group_id = COALESCE(NULLIF(?, ''), group_id),
			    device_mode = ?, billing_profile = ?,
			    platform = COALESCE(NULLIF(?, ''), platform),
			    runtime_engine = COALESCE(NULLIF(?, ''), runtime_engine),
			    capabilities_json = COALESCE(NULLIF(NULLIF(?, '{}'), ''), capabilities_json)
			WHERE id = ?`,
			d.WorkspaceID, d.Hostname, d.OSType, d.Resolution, d.AppVersion, d.PubX25519,
			d.PubMLDSA65, cProf, minProf, d.PairingNonce,
			d.CodeCommitment, d.CodeExpiresAt, d.SAS, d.PairingStatus, d.GroupID,
			mode, billingProf,
			d.Platform, d.RuntimeEngine, capJSONOrEmpty(d.CapabilitiesJSON),
			existing.ID,
		)
		return err
	}
	if !errors.Is(err, ErrNotFound) {
		return err
	}
	if d.ID == "" {
		d.ID = "dev-" + uuid.NewString()[:8]
	}
	if d.CreatedAt == "" {
		d.CreatedAt = nowRFC3339()
	}
	_, err = r.db.Exec(ctx, `
		INSERT INTO devices (
			id, workspace_id, name, hostname, os_type, resolution, app_version,
			pairing_status, pub_ed25519, pub_x25519, pub_mldsa65, crypto_profile, min_crypto_profile, pairing_nonce,
			code_commitment, code_expires_at,
			sas, group_id, template_id, device_mode, billing_profile, audio_profile_id, status, telemetry_json,
			platform, runtime_engine, capabilities_json, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, NULLIF(?, ''), NULLIF(?, ''), ?, ?, ?, ?, '{}', ?, ?, ?, ?)`,
		d.ID, d.WorkspaceID, d.Name, d.Hostname, d.OSType, d.Resolution, d.AppVersion,
		d.PairingStatus, d.PubEd25519, d.PubX25519, d.PubMLDSA65, cProf, minProf, d.PairingNonce,
		d.CodeCommitment, d.CodeExpiresAt,
		d.SAS, d.GroupID, d.TemplateID, mode, billingProf, d.AudioProfileID, d.Status,
		d.Platform, d.RuntimeEngine, capJSONOrEmpty(d.CapabilitiesJSON), d.CreatedAt,
	)
	return err
}

func scanDevice(scanner interface{ Scan(dest ...any) error }) (*Device, error) {
	var d Device
	var lat, lng sql.NullFloat64
	var lockInt int
	var tagsRaw string
	err := scanner.Scan(
		&d.ID, &d.WorkspaceID, &d.Name, &d.Hostname, &d.OSType, &d.Resolution, &d.AppVersion,
		&d.PairingStatus, &d.PubEd25519, &d.PubX25519,
		&d.PubMLDSA65, &d.CryptoProfile, &d.MinCryptoProfile, &d.PairingNonce, &d.PairingCertV2JSON,
		&d.CodeCommitment, &d.CodeExpiresAt,
		&d.SAS, &d.GroupID, &d.TemplateID, &d.DeviceMode, &d.BillingProfile, &d.AudioProfileID,
		&d.Status, &d.LastHeartbeat, &d.TelemetryJSON,
		&lat, &lng, &d.LocationLabel, &d.OTAChannel, &d.LastScreenshotAt, &d.CreatedAt, &lockInt, &tagsRaw,
		&d.Platform, &d.RuntimeEngine, &d.CapabilitiesJSON,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if lat.Valid {
		v := lat.Float64
		d.Lat = &v
	}
	if lng.Valid {
		v := lng.Float64
		d.Lng = &v
	}
	d.DeviceMode = NormalizeDeviceMode(d.DeviceMode)
	d.BillingProfile = DeriveBillingProfile(d.DeviceMode, d.BillingProfile)
	if d.CryptoProfile == "" {
		d.CryptoProfile = pqc.ProfileEd25519V1
	}
	if d.MinCryptoProfile == "" {
		d.MinCryptoProfile = d.CryptoProfile
	}
	d.AssignmentLocked = lockInt != 0
	d.Tags = []string{}
	if tagsRaw != "" {
		var parsed []string
		if json.Unmarshal([]byte(tagsRaw), &parsed) == nil && parsed != nil {
			d.Tags = NormalizeMediaTags(parsed)
		}
	}
	hydrateDeviceCapabilities(&d)
	return &d, err
}

const deviceSelectCols = `
	id, workspace_id, name, hostname, os_type, resolution, app_version,
	pairing_status, pub_ed25519, pub_x25519,
	COALESCE(pub_mldsa65, ''), COALESCE(NULLIF(crypto_profile, ''), 'ed25519-v1'), COALESCE(NULLIF(min_crypto_profile, ''), 'ed25519-v1'), COALESCE(pairing_nonce, ''), COALESCE(pairing_cert_v2_json, ''),
	code_commitment, COALESCE(code_expires_at, ''),
	sas, COALESCE(group_id, ''), COALESCE(template_id, ''),
	COALESCE(NULLIF(device_mode, ''), 'signage'), COALESCE(NULLIF(billing_profile, ''), 'screen'), COALESCE(audio_profile_id, ''),
	status, COALESCE(last_heartbeat, ''), telemetry_json,
	lat, lng, COALESCE(location_label, ''), COALESCE(NULLIF(ota_channel, ''), 'stable'), COALESCE(last_screenshot_at, ''), created_at, COALESCE(assignment_locked, 0), COALESCE(tags, '[]'),
	COALESCE(platform, ''), COALESCE(runtime_engine, ''), COALESCE(NULLIF(capabilities_json, ''), '{}')`

func (r *Repository) GetDevice(ctx context.Context, id string) (*Device, error) {
	row := r.db.QueryRow(ctx, `SELECT `+deviceSelectCols+` FROM devices WHERE id = ?`, id)
	return scanDevice(row)
}

func (r *Repository) GetDeviceByPubKey(ctx context.Context, pubEd25519 string) (*Device, error) {
	row := r.db.QueryRow(ctx, `SELECT `+deviceSelectCols+` FROM devices WHERE pub_ed25519 = ?`, pubEd25519)
	return scanDevice(row)
}

func (r *Repository) ListDevices(ctx context.Context, workspaceID string) ([]Device, error) {
	rows, err := r.db.Query(ctx, `SELECT `+deviceSelectCols+` FROM devices WHERE workspace_id = ? ORDER BY created_at DESC`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Device
	for rows.Next() {
		d, err := scanDevice(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *d)
	}
	return out, rows.Err()
}

func (r *Repository) ApproveDevice(ctx context.Context, id, name, groupID, templateID string) error {
	_, err := r.db.Exec(ctx, `
		UPDATE devices
		SET pairing_status = 'approved',
		    name = COALESCE(NULLIF(?, ''), name),
		    group_id = NULLIF(?, ''),
		    template_id = NULLIF(?, ''),
		    code_commitment = '',
		    code_expires_at = NULL
		WHERE id = ?`,
		name, groupID, templateID, id,
	)
	return err
}

func (r *Repository) RevokeDevice(ctx context.Context, id string) error {
	_, err := r.db.Exec(ctx, `UPDATE devices SET pairing_status = 'revoked', status = 'offline' WHERE id = ?`, id)
	return err
}

func (r *Repository) UpdateDeviceAssignment(ctx context.Context, id, name, groupID, templateID string) error {
	_, err := r.db.Exec(ctx, `
		UPDATE devices
		SET name = COALESCE(NULLIF(?, ''), name),
		    group_id = NULLIF(?, ''),
		    template_id = NULLIF(?, '')
		WHERE id = ?`,
		name, groupID, templateID, id,
	)
	return err
}

func (r *Repository) SetDeviceAssignmentLock(ctx context.Context, id string, locked bool) error {
	val := 0
	if locked {
		val = 1
	}
	_, err := r.db.Exec(ctx, `UPDATE devices SET assignment_locked = ? WHERE id = ?`, val, id)
	return err
}

func (r *Repository) UpdateDeviceStatus(ctx context.Context, id, status, telemetryJSON string) error {
	if telemetryJSON == "" {
		_, err := r.db.Exec(ctx, `UPDATE devices SET status = ?, last_heartbeat = ? WHERE id = ?`, status, nowRFC3339(), id)
		return err
	}
	_, err := r.db.Exec(ctx, `UPDATE devices SET status = ?, last_heartbeat = ?, telemetry_json = ? WHERE id = ?`, status, nowRFC3339(), telemetryJSON, id)
	return err
}

func (r *Repository) MarkDeviceOffline(ctx context.Context, id string) error {
	_, err := r.db.Exec(ctx, `UPDATE devices SET status = 'offline' WHERE id = ? AND status = 'online'`, id)
	return err
}

func (r *Repository) UpdateDeviceResolution(ctx context.Context, id, resolution string) error {
	_, err := r.db.Exec(ctx, `UPDATE devices SET resolution = ? WHERE id = ?`, resolution, id)
	return err
}

func (r *Repository) UpdateDeviceAppVersion(ctx context.Context, id, appVersion string) error {
	clean := strings.TrimSpace(appVersion)
	if clean == "" {
		return nil
	}
	_, err := r.db.Exec(ctx, `UPDATE devices SET app_version = ? WHERE id = ?`, clean, id)
	return err
}

func (r *Repository) DeleteDevice(ctx context.Context, id string) error {
	_, err := r.db.Exec(ctx, `DELETE FROM devices WHERE id = ?`, id)
	return err
}

func (r *Repository) ListGroups(ctx context.Context, workspaceID string) ([]DeviceGroup, error) {
	rows, err := r.db.Query(ctx, `
		SELECT id, workspace_id, name, description, COALESCE(kiosk_unlock_password_hash, ''),
		       COALESCE(approval_policy, 'none'), COALESCE(required_approvals, 1), COALESCE(audio_profile_id, ''), created_at
		FROM device_groups WHERE workspace_id = ? ORDER BY name ASC`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []DeviceGroup
	for rows.Next() {
		var g DeviceGroup
		if err := rows.Scan(&g.ID, &g.WorkspaceID, &g.Name, &g.Description, &g.KioskUnlockPasswordHash, &g.ApprovalPolicy, &g.RequiredApprovals, &g.AudioProfileID, &g.CreatedAt); err != nil {
			return nil, err
		}
		if g.ApprovalPolicy == "" {
			g.ApprovalPolicy = "none"
		}
		if g.RequiredApprovals < 1 {
			g.RequiredApprovals = 1
		}
		g.KioskPasswordSet = g.KioskUnlockPasswordHash != ""
		out = append(out, g)
	}
	return out, rows.Err()
}

func (r *Repository) GetGroup(ctx context.Context, id string) (*DeviceGroup, error) {
	row := r.db.QueryRow(ctx, `
		SELECT id, workspace_id, name, description, COALESCE(kiosk_unlock_password_hash, ''),
		       COALESCE(approval_policy, 'none'), COALESCE(required_approvals, 1), COALESCE(audio_profile_id, ''), created_at
		FROM device_groups WHERE id = ?`, id)
	var g DeviceGroup
	err := row.Scan(&g.ID, &g.WorkspaceID, &g.Name, &g.Description, &g.KioskUnlockPasswordHash, &g.ApprovalPolicy, &g.RequiredApprovals, &g.AudioProfileID, &g.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if g.ApprovalPolicy == "" {
		g.ApprovalPolicy = "none"
	}
	if g.RequiredApprovals < 1 {
		g.RequiredApprovals = 1
	}
	g.KioskPasswordSet = g.KioskUnlockPasswordHash != ""
	return &g, nil
}

func (r *Repository) CreateGroup(ctx context.Context, g *DeviceGroup) error {
	if g.ID == "" {
		g.ID = "grp-" + uuid.NewString()[:8]
	}
	if g.CreatedAt == "" {
		g.CreatedAt = nowRFC3339()
	}
	if g.ApprovalPolicy == "" {
		g.ApprovalPolicy = "none"
	}
	if g.RequiredApprovals < 1 {
		g.RequiredApprovals = 1
	}
	g.KioskPasswordSet = g.KioskUnlockPasswordHash != ""
	_, err := r.db.Exec(ctx, `INSERT INTO device_groups (id, workspace_id, name, description, kiosk_unlock_password_hash, approval_policy, required_approvals, audio_profile_id, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		g.ID, g.WorkspaceID, g.Name, g.Description, g.KioskUnlockPasswordHash, g.ApprovalPolicy, g.RequiredApprovals, g.AudioProfileID, g.CreatedAt)
	return err
}

func (r *Repository) UpdateGroup(ctx context.Context, id, name, description, kioskPasswordHash string) error {
	_, err := r.db.Exec(ctx, `
		UPDATE device_groups SET name = ?, description = ?, kiosk_unlock_password_hash = ? WHERE id = ?`,
		name, description, kioskPasswordHash, id,
	)
	return err
}

func (r *Repository) UpdateGroupGovernance(ctx context.Context, id, approvalPolicy string, requiredApprovals int) error {
	if approvalPolicy == "" {
		approvalPolicy = "none"
	}
	if requiredApprovals < 1 {
		requiredApprovals = 1
	}
	_, err := r.db.Exec(ctx, `
		UPDATE device_groups SET approval_policy = ?, required_approvals = ? WHERE id = ?`,
		approvalPolicy, requiredApprovals, id,
	)
	return err
}

func (r *Repository) DeleteGroup(ctx context.Context, id string) error {
	_, err := r.db.Exec(ctx, `DELETE FROM device_groups WHERE id = ?`, id)
	return err
}

func (r *Repository) CreateEnrollmentToken(ctx context.Context, t *EnrollmentToken) error {
	if t.ID == "" {
		t.ID = "etk-" + uuid.NewString()[:8]
	}
	if t.CreatedAt == "" {
		t.CreatedAt = nowRFC3339()
	}
	_, err := r.db.Exec(ctx, `
		INSERT INTO enrollment_tokens (id, workspace_id, token_hash, target_group_id, max_uses, used_count, expires_at, require_manual_approval, created_at)
		VALUES (?, ?, ?, NULLIF(?, ''), ?, ?, ?, ?, ?)`,
		t.ID, t.WorkspaceID, t.TokenHash, t.TargetGroupID, t.MaxUses, t.UsedCount, t.ExpiresAt, t.RequireManualApproval, t.CreatedAt,
	)
	return err
}

func (r *Repository) GetEnrollmentTokenByHash(ctx context.Context, tokenHash string) (*EnrollmentToken, error) {
	row := r.db.QueryRow(ctx, `
		SELECT id, workspace_id, token_hash, COALESCE(target_group_id, ''), max_uses, used_count, expires_at, require_manual_approval, created_at
		FROM enrollment_tokens WHERE token_hash = ?`, tokenHash)
	var t EnrollmentToken
	err := row.Scan(&t.ID, &t.WorkspaceID, &t.TokenHash, &t.TargetGroupID, &t.MaxUses, &t.UsedCount, &t.ExpiresAt, &t.RequireManualApproval, &t.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return &t, err
}

func (r *Repository) IncrementEnrollmentTokenUse(ctx context.Context, id string) error {
	_, err := r.db.Exec(ctx, `UPDATE enrollment_tokens SET used_count = used_count + 1 WHERE id = ?`, id)
	return err
}

func (r *Repository) ListEnrollmentTokens(ctx context.Context, workspaceID string) ([]EnrollmentToken, error) {
	rows, err := r.db.Query(ctx, `
		SELECT id, workspace_id, token_hash, COALESCE(target_group_id, ''), max_uses, used_count, expires_at, require_manual_approval, created_at
		FROM enrollment_tokens WHERE workspace_id = ? ORDER BY created_at DESC`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []EnrollmentToken
	for rows.Next() {
		var t EnrollmentToken
		if err := rows.Scan(&t.ID, &t.WorkspaceID, &t.TokenHash, &t.TargetGroupID, &t.MaxUses, &t.UsedCount, &t.ExpiresAt, &t.RequireManualApproval, &t.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (r *Repository) GetEnrollmentToken(ctx context.Context, id string) (*EnrollmentToken, error) {
	row := r.db.QueryRow(ctx, `
		SELECT id, workspace_id, token_hash, COALESCE(target_group_id, ''), max_uses, used_count, expires_at, require_manual_approval, created_at
		FROM enrollment_tokens WHERE id = ?`, id)
	var t EnrollmentToken
	err := row.Scan(&t.ID, &t.WorkspaceID, &t.TokenHash, &t.TargetGroupID, &t.MaxUses, &t.UsedCount, &t.ExpiresAt, &t.RequireManualApproval, &t.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return &t, err
}

func (r *Repository) DeleteEnrollmentToken(ctx context.Context, id string) error {
	_, err := r.db.Exec(ctx, `DELETE FROM enrollment_tokens WHERE id = ?`, id)
	return err
}

// NormalizeMediaTags trims, deduplicates, and preserves non-nil slice for JSON serialization.
func NormalizeMediaTags(tags []string) []string {
	out := make([]string, 0, len(tags))
	seen := make(map[string]struct{}, len(tags))
	for _, raw := range tags {
		clean := strings.TrimSpace(raw)
		if clean == "" {
			continue
		}
		key := strings.ToLower(clean)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, clean)
	}
	return out
}

const mediaSelectCols = `id, workspace_id, filename, mime_type, size_bytes, duration_ms, sha256_hash,
	COALESCE(tags_json, '[]'), COALESCE(chroma_key_json, ''), has_audio,
	COALESCE(valid_from, ''), COALESCE(expires_at, ''), auto_archive,
	COALESCE(archived_at, ''), COALESCE(expiry_notified_at, ''), COALESCE(source_asset_id, ''),
	COALESCE(variants_json, '[]'), COALESCE(NULLIF(approval_status, ''), 'approved'),
	COALESCE(impression_urls_json, '[]'), COALESCE(nurl, ''), loudness_lufs, created_at`

func scanMediaRow(scan func(dest ...any) error) (MediaAsset, error) {
	var m MediaAsset
	var tagsRaw string
	var chromaRaw string
	var variantsRaw string
	var impRaw string
	var loudness sql.NullFloat64
	hasAudio := flexBool{defaultVal: false}
	autoArchive := flexBool{defaultVal: false}
	if err := scan(
		&m.ID, &m.WorkspaceID, &m.Filename, &m.MimeType, &m.SizeBytes,
		&m.DurationMs, &m.SHA256Hash, &tagsRaw, &chromaRaw, &hasAudio,
		&m.ValidFrom, &m.ExpiresAt, &autoArchive, &m.ArchivedAt, &m.ExpiryNotifiedAt,
		&m.SourceAssetID, &variantsRaw, &m.ApprovalStatus, &impRaw, &m.NURL, &loudness, &m.CreatedAt,
	); err != nil {
		return MediaAsset{}, err
	}
	if loudness.Valid {
		v := loudness.Float64
		m.LoudnessLUFS = &v
	}
	m.HasAudio = hasAudio.val
	m.AutoArchive = autoArchive.val
	m.Tags = []string{}
	if tagsRaw != "" {
		var parsed []string
		if json.Unmarshal([]byte(tagsRaw), &parsed) == nil && parsed != nil {
			m.Tags = NormalizeMediaTags(parsed)
		}
	}
	if chromaRaw != "" {
		var ck protocol.ChromaKeySpec
		if json.Unmarshal([]byte(chromaRaw), &ck) == nil {
			m.ChromaKey = &ck
		}
	}
	if variantsRaw != "" && variantsRaw != "[]" && variantsRaw != "null" {
		_ = json.Unmarshal([]byte(variantsRaw), &m.Variants)
	}
	if impRaw != "" && impRaw != "[]" && impRaw != "null" {
		_ = json.Unmarshal([]byte(impRaw), &m.ImpressionURLs)
	}
	return m, nil
}

func (r *Repository) CreateMediaAsset(ctx context.Context, m *MediaAsset) error {
	if m.ID == "" {
		m.ID = "med-" + uuid.NewString()[:8]
	}
	if m.CreatedAt == "" {
		m.CreatedAt = nowRFC3339()
	}
	if strings.TrimSpace(m.ApprovalStatus) == "" {
		m.ApprovalStatus = "approved"
	}
	m.Tags = NormalizeMediaTags(m.Tags)
	tagsRaw, _ := json.Marshal(m.Tags)
	variantsRaw := "[]"
	if len(m.Variants) > 0 {
		if b, err := json.Marshal(m.Variants); err == nil {
			variantsRaw = string(b)
		}
	}
	impRaw := "[]"
	if len(m.ImpressionURLs) > 0 {
		if b, err := json.Marshal(m.ImpressionURLs); err == nil {
			impRaw = string(b)
		}
	}
	chromaRaw := ""
	if m.ChromaKey != nil {
		if b, err := json.Marshal(m.ChromaKey); err == nil {
			chromaRaw = string(b)
		}
	}
	autoArchInt := 0
	if m.AutoArchive {
		autoArchInt = 1
	}
	var loudnessVal any
	if m.LoudnessLUFS != nil {
		loudnessVal = *m.LoudnessLUFS
	}
	_, err := r.db.Exec(ctx, `
		INSERT INTO media_assets (id, workspace_id, filename, mime_type, size_bytes, duration_ms, sha256_hash, tags_json, chroma_key_json, has_audio, valid_from, expires_at, auto_archive, archived_at, expiry_notified_at, source_asset_id, variants_json, approval_status, impression_urls_json, nurl, loudness_lufs, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		m.ID, m.WorkspaceID, m.Filename, m.MimeType, m.SizeBytes, m.DurationMs, m.SHA256Hash,
		string(tagsRaw), chromaRaw, m.HasAudio, m.ValidFrom, m.ExpiresAt, autoArchInt, m.ArchivedAt, m.ExpiryNotifiedAt, m.SourceAssetID, variantsRaw, m.ApprovalStatus, impRaw, m.NURL, loudnessVal, m.CreatedAt,
	)
	return err
}

func (r *Repository) UpdateMediaAsset(ctx context.Context, m *MediaAsset) error {
	m.Tags = NormalizeMediaTags(m.Tags)
	if strings.TrimSpace(m.ApprovalStatus) == "" {
		m.ApprovalStatus = "approved"
	}
	tagsRaw, _ := json.Marshal(m.Tags)
	variantsRaw := "[]"
	if len(m.Variants) > 0 {
		if b, err := json.Marshal(m.Variants); err == nil {
			variantsRaw = string(b)
		}
	}
	chromaRaw := ""
	if m.ChromaKey != nil {
		if b, err := json.Marshal(m.ChromaKey); err == nil {
			chromaRaw = string(b)
		}
	}
	autoArchInt := 0
	if m.AutoArchive {
		autoArchInt = 1
	}
	_, err := r.db.Exec(ctx, `
		UPDATE media_assets SET tags_json = ?, duration_ms = ?, has_audio = ?, chroma_key_json = ?, valid_from = ?, expires_at = ?, auto_archive = ?, archived_at = ?, expiry_notified_at = ?, variants_json = ?, approval_status = ? WHERE id = ?`,
		string(tagsRaw), m.DurationMs, m.HasAudio, chromaRaw, m.ValidFrom, m.ExpiresAt, autoArchInt, m.ArchivedAt, m.ExpiryNotifiedAt, variantsRaw, m.ApprovalStatus, m.ID,
	)
	return err
}

// ReplaceMediaAssetBlob updates filename, mime_type, size_bytes, and sha256_hash in place for dynamic snapshot assets.
func (r *Repository) ReplaceMediaAssetBlob(ctx context.Context, id, filename, mimeType, sha256Hash string, sizeBytes int64) error {
	res, err := r.db.Exec(ctx, `
		UPDATE media_assets SET filename = ?, mime_type = ?, sha256_hash = ?, size_bytes = ? WHERE id = ?`,
		filename, mimeType, sha256Hash, sizeBytes, id,
	)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *Repository) ListMediaAssets(ctx context.Context, workspaceID string) ([]MediaAsset, error) {
	return r.ListMediaAssetsWithOptions(ctx, workspaceID, false)
}

func (r *Repository) GetMediaAsset(ctx context.Context, id string) (*MediaAsset, error) {
	row := r.db.QueryRow(ctx, `SELECT `+mediaSelectCols+` FROM media_assets WHERE id = ?`, id)
	m, err := scanMediaRow(row.Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &m, nil
}

func (r *Repository) DeleteMediaAsset(ctx context.Context, id string) error {
	_, err := r.db.Exec(ctx, `DELETE FROM media_assets WHERE id = ?`, id)
	return err
}

func (r *Repository) CountMediaAssetsBySHA256(ctx context.Context, sha256Hash string) (int, error) {
	var n int
	norm := strings.ToLower(strings.TrimSpace(sha256Hash))
	err := r.db.QueryRow(ctx, `SELECT COUNT(*) FROM media_assets WHERE LOWER(sha256_hash) = ? AND COALESCE(archived_at, '') = ''`, norm).Scan(&n)
	return n, err
}

// CountMediaReferencesBySHA256 counts non-archived media assets referencing sha256Hash either as primary asset or within transcoded variants.
func (r *Repository) CountMediaReferencesBySHA256(ctx context.Context, sha256Hash string) (int, error) {
	norm := strings.ToLower(strings.TrimSpace(sha256Hash))
	if norm == "" {
		return 0, nil
	}
	var n int
	pattern := `%"` + norm + `"%`
	err := r.db.QueryRow(ctx, `
		SELECT COUNT(*) FROM media_assets
		WHERE COALESCE(archived_at, '') = ''
		  AND (LOWER(sha256_hash) = ? OR LOWER(COALESCE(variants_json, '')) LIKE ?)`,
		norm, pattern,
	).Scan(&n)
	return n, err
}

func (r *Repository) RecordPurgedMediaHash(ctx context.Context, workspaceID, sha256Hash, mediaID string) error {
	norm := strings.ToLower(strings.TrimSpace(sha256Hash))
	if norm == "" {
		return nil
	}
	if _, err := r.db.Exec(ctx, `DELETE FROM purged_media_hashes WHERE workspace_id = ? AND sha256_hash = ?`, workspaceID, norm); err != nil {
		return err
	}
	_, err := r.db.Exec(ctx, `
		INSERT INTO purged_media_hashes (workspace_id, sha256_hash, media_id, purged_at)
		VALUES (?, ?, ?, ?)`,
		workspaceID, norm, mediaID, nowRFC3339(),
	)
	return err
}

func (r *Repository) ClearPurgedMediaHash(ctx context.Context, workspaceID, sha256Hash string) error {
	norm := strings.ToLower(strings.TrimSpace(sha256Hash))
	if norm == "" {
		return nil
	}
	_, err := r.db.Exec(ctx, `DELETE FROM purged_media_hashes WHERE workspace_id = ? AND sha256_hash = ?`, workspaceID, norm)
	return err
}

func (r *Repository) ListPurgedMediaHashes(ctx context.Context, workspaceID string) ([]string, error) {
	rows, err := r.db.Query(ctx, `
		SELECT sha256_hash FROM purged_media_hashes
		WHERE workspace_id = ? ORDER BY purged_at DESC LIMIT 500`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var h string
		if err := rows.Scan(&h); err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

func (r *Repository) SaveTemplate(ctx context.Context, t *Template) error {
	now := nowRFC3339()
	zonesRaw, err := json.Marshal(t.Zones)
	if err != nil {
		return err
	}
	if t.ID == "" {
		t.ID = "tpl-" + uuid.NewString()[:8]
		t.CreatedAt = now
		t.UpdatedAt = now
		_, err = r.db.Exec(ctx, `
			INSERT INTO templates (id, workspace_id, name, width, height, zones_json, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			t.ID, t.WorkspaceID, t.Name, t.Width, t.Height, string(zonesRaw), t.CreatedAt, t.UpdatedAt)
		return err
	}
	t.UpdatedAt = now
	_, err = r.db.Exec(ctx, `
		UPDATE templates SET name = ?, width = ?, height = ?, zones_json = ?, updated_at = ? WHERE id = ?`,
		t.Name, t.Width, t.Height, string(zonesRaw), t.UpdatedAt, t.ID)
	return err
}

func (r *Repository) GetTemplate(ctx context.Context, id string) (*Template, error) {
	row := r.db.QueryRow(ctx, `
		SELECT id, workspace_id, name, width, height, zones_json, created_at, updated_at
		FROM templates WHERE id = ?`, id)
	var t Template
	var zonesRaw string
	err := row.Scan(&t.ID, &t.WorkspaceID, &t.Name, &t.Width, &t.Height, &zonesRaw, &t.CreatedAt, &t.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal([]byte(zonesRaw), &t.Zones); err != nil {
		return nil, err
	}
	return &t, nil
}

func (r *Repository) ListTemplates(ctx context.Context, workspaceID string) ([]Template, error) {
	rows, err := r.db.Query(ctx, `
		SELECT id, workspace_id, name, width, height, zones_json, created_at, updated_at
		FROM templates WHERE workspace_id = ? ORDER BY updated_at DESC`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Template
	for rows.Next() {
		var t Template
		var zonesRaw string
		if err := rows.Scan(&t.ID, &t.WorkspaceID, &t.Name, &t.Width, &t.Height, &zonesRaw, &t.CreatedAt, &t.UpdatedAt); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(zonesRaw), &t.Zones); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (r *Repository) DeleteTemplate(ctx context.Context, id string) error {
	_, err := r.db.Exec(ctx, `DELETE FROM templates WHERE id = ?`, id)
	return err
}

func (r *Repository) SavePlaylist(ctx context.Context, p *Playlist) error {
	now := nowRFC3339()
	itemsRaw, err := json.Marshal(p.Items)
	if err != nil {
		return err
	}
	if p.EpochAnchorMs == 0 {
		p.EpochAnchorMs = 1767225600000
	}
	if p.DefaultTransition == "" {
		p.DefaultTransition = "fade"
	}
	if p.DefaultTransitionDirection == "" {
		p.DefaultTransitionDirection = "left"
	}
	p.SmartRule = strings.TrimSpace(p.SmartRule)
	p.SmartSort = strings.TrimSpace(p.SmartSort)
	if p.ID == "" {
		p.ID = "pl-" + uuid.NewString()[:8]
		p.CreatedAt = now
		p.UpdatedAt = now
		_, err = r.db.Exec(ctx, `
			INSERT INTO playlists (id, workspace_id, name, sync_enabled, epoch_anchor_ms, default_transition, default_transition_direction, items_json, smart_rule, smart_sort, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			p.ID, p.WorkspaceID, p.Name, p.SyncEnabled, p.EpochAnchorMs, p.DefaultTransition, p.DefaultTransitionDirection, string(itemsRaw), p.SmartRule, p.SmartSort, p.CreatedAt, p.UpdatedAt)
		return err
	}
	p.UpdatedAt = now
	_, err = r.db.Exec(ctx, `
		UPDATE playlists SET name = ?, sync_enabled = ?, epoch_anchor_ms = ?, default_transition = ?, default_transition_direction = ?, items_json = ?, smart_rule = ?, smart_sort = ?, updated_at = ? WHERE id = ?`,
		p.Name, p.SyncEnabled, p.EpochAnchorMs, p.DefaultTransition, p.DefaultTransitionDirection, string(itemsRaw), p.SmartRule, p.SmartSort, p.UpdatedAt, p.ID)
	return err
}

func (r *Repository) GetPlaylist(ctx context.Context, id string) (*Playlist, error) {
	row := r.db.QueryRow(ctx, `
		SELECT id, workspace_id, name, sync_enabled, epoch_anchor_ms,
		       COALESCE(NULLIF(default_transition, ''), 'fade'),
		       COALESCE(NULLIF(default_transition_direction, ''), 'left'),
		       items_json, COALESCE(smart_rule, ''), COALESCE(smart_sort, ''), created_at, updated_at
		FROM playlists WHERE id = ?`, id)
	var p Playlist
	var itemsRaw string
	err := row.Scan(&p.ID, &p.WorkspaceID, &p.Name, &p.SyncEnabled, &p.EpochAnchorMs, &p.DefaultTransition, &p.DefaultTransitionDirection, &itemsRaw, &p.SmartRule, &p.SmartSort, &p.CreatedAt, &p.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal([]byte(itemsRaw), &p.Items); err != nil {
		return nil, err
	}
	return &p, nil
}

func (r *Repository) ListPlaylists(ctx context.Context, workspaceID string) ([]Playlist, error) {
	rows, err := r.db.Query(ctx, `
		SELECT id, workspace_id, name, sync_enabled, epoch_anchor_ms,
		       COALESCE(NULLIF(default_transition, ''), 'fade'),
		       COALESCE(NULLIF(default_transition_direction, ''), 'left'),
		       items_json, COALESCE(smart_rule, ''), COALESCE(smart_sort, ''), created_at, updated_at
		FROM playlists WHERE workspace_id = ? ORDER BY updated_at DESC`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Playlist
	for rows.Next() {
		var p Playlist
		var itemsRaw string
		if err := rows.Scan(&p.ID, &p.WorkspaceID, &p.Name, &p.SyncEnabled, &p.EpochAnchorMs, &p.DefaultTransition, &p.DefaultTransitionDirection, &itemsRaw, &p.SmartRule, &p.SmartSort, &p.CreatedAt, &p.UpdatedAt); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(itemsRaw), &p.Items); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (r *Repository) DeletePlaylist(ctx context.Context, id string) error {
	_, err := r.db.Exec(ctx, `DELETE FROM playlists WHERE id = ?`, id)
	return err
}

func (r *Repository) AddAuditLog(ctx context.Context, entry *AuditLog) error {
	if entry.ID == "" {
		entry.ID = "aud-" + uuid.NewString()[:8]
	}
	if entry.Severity == "" {
		entry.Severity = "info"
	}
	if entry.DetailsJSON == "" {
		entry.DetailsJSON = "{}"
	}
	if entry.CreatedAt == "" {
		entry.CreatedAt = nowRFC3339()
	}
	_, err := r.db.Exec(ctx, `
		INSERT INTO audit_logs (id, workspace_id, actor_id, action, target_type, target_id, severity, details_json, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		entry.ID, entry.WorkspaceID, entry.ActorID, entry.Action, entry.TargetType, entry.TargetID, entry.Severity, entry.DetailsJSON, entry.CreatedAt,
	)
	return err
}

func (r *Repository) ListAuditLogs(ctx context.Context, workspaceID string, limit int) ([]AuditLog, error) {
	return r.ListAuditLogsFiltered(ctx, workspaceID, "", "", "", limit, 0)
}

func (r *Repository) ListAuditLogsFiltered(ctx context.Context, workspaceID, fromUTC, toUTC, actorID string, limit, offset int) ([]AuditLog, error) {
	if limit <= 0 {
		limit = 200
	} else if limit > 1000 {
		limit = 1000
	}
	if offset < 0 {
		offset = 0
	}
	q := `SELECT id, workspace_id, actor_id, action, target_type, target_id, severity, details_json, created_at FROM audit_logs WHERE workspace_id = ?`
	args := []any{workspaceID}
	if clean := strings.TrimSpace(fromUTC); clean != "" {
		q += ` AND created_at >= ?`
		args = append(args, clean)
	}
	if clean := strings.TrimSpace(toUTC); clean != "" {
		q += ` AND created_at <= ?`
		args = append(args, clean)
	}
	if clean := strings.TrimSpace(actorID); clean != "" {
		q += ` AND actor_id = ?`
		args = append(args, clean)
	}
	q += ` ORDER BY created_at DESC LIMIT ? OFFSET ?`
	args = append(args, limit, offset)
	rows, err := r.db.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AuditLog
	for rows.Next() {
		var a AuditLog
		if err := rows.Scan(&a.ID, &a.WorkspaceID, &a.ActorID, &a.Action, &a.TargetType, &a.TargetID, &a.Severity, &a.DetailsJSON, &a.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// WorkspaceReferencesSHA256 reports whether a CAS blob sha256 belongs to any asset, variant, HTML5 bundle,
// wayfinder floorplan, plugin artifact, or OTA release accessible by workspaceID.
func (r *Repository) WorkspaceReferencesSHA256(ctx context.Context, workspaceID, sha256Hash string) (bool, error) {
	norm := strings.ToLower(strings.TrimSpace(sha256Hash))
	if norm == "" {
		return false, nil
	}
	var cnt int
	if err := r.db.QueryRow(ctx, `SELECT COUNT(*) FROM media_assets WHERE workspace_id = ? AND LOWER(sha256_hash) = ?`, workspaceID, norm).Scan(&cnt); err == nil && cnt > 0 {
		return true, nil
	}
	// The text filter only narrows candidates; only a typed, exact variant digest grants access.
	rows, err := r.db.Query(ctx, `SELECT variants_json FROM media_assets WHERE workspace_id = ? AND LOWER(COALESCE(variants_json, '')) LIKE ?`, workspaceID, "%"+norm+"%")
	if err == nil {
		found := false
		for rows.Next() {
			var raw string
			var variants []MediaVariant
			if rows.Scan(&raw) == nil && json.Unmarshal([]byte(raw), &variants) == nil {
				for _, v := range variants {
					if strings.EqualFold(v.SHA256Hash, norm) {
						found = true
						break
					}
				}
			}
			if found {
				break
			}
		}
		rows.Close()
		if found {
			return true, nil
		}
	}
	if err := r.db.QueryRow(ctx, `SELECT COUNT(*) FROM html5_bundle_assets h JOIN media_assets m ON m.id = h.media_id WHERE m.workspace_id = ? AND LOWER(h.sha256) = ?`, workspaceID, norm).Scan(&cnt); err == nil && cnt > 0 {
		return true, nil
	}
	if err := r.db.QueryRow(ctx, `SELECT COUNT(*) FROM ota_releases WHERE (workspace_id = ? OR workspace_id = '' OR workspace_id = 'global' OR workspace_id = 'default') AND LOWER(COALESCE(binary_sha256, '')) = ?`, workspaceID, norm).Scan(&cnt); err == nil && cnt > 0 {
		return true, nil
	}
	if err := r.db.QueryRow(ctx, `SELECT COUNT(*) FROM plugin_assets WHERE workspace_id = ? AND LOWER(COALESCE(sha256, '')) = ?`, workspaceID, norm).Scan(&cnt); err == nil && cnt > 0 {
		return true, nil
	}

	// Only the server-generated, validated cache metadata can grant DOOH bytes.
	creativeRows, err := r.db.Query(ctx, `SELECT cached_creative_json FROM adv_dooh_vast_configs WHERE workspace_id = ? AND LOWER(COALESCE(cached_creative_json, '')) LIKE ?`, workspaceID, "%"+norm+"%")
	if err == nil {
		defer creativeRows.Close()
		for creativeRows.Next() {
			var raw string
			var creative AdvDOOHCreativeSnapshot
			if creativeRows.Scan(&raw) == nil && json.Unmarshal([]byte(raw), &creative) == nil &&
				!creative.Blocked && strings.EqualFold(creative.CachedMediaSHA256, norm) {
				return true, nil
			}
		}
	}

	return false, nil
}

// PublishDeviceTemplate preserves the device's current group and name.
func (r *Repository) PublishDeviceTemplate(ctx context.Context, workspaceID, id, templateID string) error {
	_, err := r.db.Exec(ctx, "UPDATE devices SET template_id = NULLIF(?, '') WHERE workspace_id = ? AND id = ?", templateID, workspaceID, id)
	return err
}
