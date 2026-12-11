package db

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"os"
	"strings"
	"time"

	"github.com/google/uuid"
	wscrypto "github.com/whysignage/whysignage-core/pkg/crypto"
	"github.com/whysignage/whysignage-core/pkg/pqc"
)

// RequirePQCHybridEnabled reports whether REQUIRE_PQC_HYBRID=true forces PQC v2 for all pairing & manifests.
func RequirePQCHybridEnabled() bool {
	v := strings.ToLower(strings.TrimSpace(os.Getenv("REQUIRE_PQC_HYBRID")))
	return v == "1" || v == "true" || v == "yes"
}

// EnsureWorkspaceHybridKeys loads or lazily provisions & KEK-seals Ed25519 + ML-DSA-65 keys for ws.
func (r *Repository) EnsureWorkspaceHybridKeys(ctx context.Context, ws *Workspace, kek [32]byte) (*pqc.HybridKeyPair, string, error) {
	if ws == nil {
		return nil, "", ErrNotFound
	}
	var edSeed [pqc.Ed25519SeedSize]byte
	if ws.ServerPrivEd25519Enc != "" {
		raw, err := pqc.OpenSecret(kek, ws.ServerPrivEd25519Enc)
		if err == nil && len(raw) == pqc.Ed25519SeedSize {
			copy(edSeed[:], raw)
		}
	}
	if edSeed == ([pqc.Ed25519SeedSize]byte{}) && ws.ServerPrivEd25519 != "" {
		edPrivBytes, err := wscrypto.DecodeBase64(ws.ServerPrivEd25519)
		if err == nil && len(edPrivBytes) == ed25519.PrivateKeySize {
			copy(edSeed[:], ed25519.PrivateKey(edPrivBytes).Seed())
		}
	}

	var mlSeed [pqc.MLDSA65SeedSize]byte
	if ws.ServerPrivMLDSA65Enc != "" && ws.ServerPubMLDSA65 != "" && ws.ServerKeyID != "" {
		raw, err := pqc.OpenSecret(kek, ws.ServerPrivMLDSA65Enc)
		if err != nil {
			bootstrapKEK := pqc.LegacyBootstrapKEK()
			if kek != bootstrapKEK {
				if bootRaw, bErr := pqc.OpenSecret(bootstrapKEK, ws.ServerPrivMLDSA65Enc); bErr == nil && len(bootRaw) == pqc.MLDSA65SeedSize {
					raw = bootRaw
					err = nil
					// Re-seal legacy bootstrap seeds under the active workspace KEK and scrub any plaintext key.
					if newMLEnc, sErr := pqc.SealSecret(kek, raw); sErr == nil {
						edEnc, _ := pqc.SealSecret(kek, edSeed[:])
						_, _ = r.db.Exec(ctx, `UPDATE workspaces SET server_priv_ed25519 = '', server_priv_mldsa65_enc = ?, server_priv_ed25519_enc = ? WHERE id = ?`, newMLEnc, edEnc, ws.ID)
						ws.ServerPrivMLDSA65Enc = newMLEnc
						ws.ServerPrivEd25519Enc = edEnc
					}
				}
			}
		}
		if err != nil {
			return nil, "", err
		}
		if len(raw) == pqc.MLDSA65SeedSize {
			copy(mlSeed[:], raw)
			return pqc.NewHybridKeyPairFromSeeds(edSeed, mlSeed), ws.ServerKeyID, nil
		}
	}

	if _, err := rand.Read(mlSeed[:]); err != nil {
		return nil, "", err
	}
	kp := pqc.NewHybridKeyPairFromSeeds(edSeed, mlSeed)
	mlEnc, err := pqc.SealSecret(kek, mlSeed[:])
	if err != nil {
		return nil, "", err
	}
	edEnc, err := pqc.SealSecret(kek, edSeed[:])
	if err != nil {
		return nil, "", err
	}
	keyID := ws.ServerKeyID
	if keyID == "" {
		keyID = "srv_key_" + strings.ReplaceAll(uuid.NewString()[:13], "-", "")
	}
	mlPubB64u := pqc.EncodeBase64URL(kp.MLDSAPub.Bytes())
	_, err = r.db.Exec(ctx, `
		UPDATE workspaces
		SET server_priv_ed25519 = '', server_key_id = ?, server_pub_mldsa65 = ?, server_priv_mldsa65_enc = ?, server_priv_ed25519_enc = ?
		WHERE id = ?`,
		keyID, mlPubB64u, mlEnc, edEnc, ws.ID,
	)
	if err != nil {
		return nil, "", err
	}
	ws.ServerKeyID = keyID
	ws.ServerPubMLDSA65 = mlPubB64u
	ws.ServerPrivMLDSA65Enc = mlEnc
	ws.ServerPrivEd25519Enc = edEnc
	return kp, keyID, nil
}

// NextWorkspaceEnvelopeSeq atomically increments and returns the workspace monotonic envelope sequence number.
func (r *Repository) NextWorkspaceEnvelopeSeq(ctx context.Context, workspaceID string) (uint64, error) {
	if _, err := r.db.Exec(ctx, `UPDATE workspaces SET envelope_seq = COALESCE(envelope_seq, 0) + 1 WHERE id = ?`, workspaceID); err != nil {
		return 0, err
	}
	var seq int64
	if err := r.db.QueryRow(ctx, `SELECT COALESCE(envelope_seq, 1) FROM workspaces WHERE id = ?`, workspaceID).Scan(&seq); err != nil {
		return 0, err
	}
	if seq < 1 {
		seq = 1
	}
	return uint64(seq), nil
}

// RotateWorkspaceHybridKeys rotates the workspace hybrid server identity zero-downtime by signing a rotation cert with the old key.
func (r *Repository) RotateWorkspaceHybridKeys(ctx context.Context, workspaceID string, kek [32]byte) (*Workspace, *pqc.SignedEnvelopeV2, error) {
	ws, err := r.GetWorkspaceByID(ctx, workspaceID)
	if err != nil {
		return nil, nil, err
	}
	oldKP, oldKeyID, err := r.EnsureWorkspaceHybridKeys(ctx, ws, kek)
	if err != nil {
		return nil, nil, err
	}
	newKP, err := pqc.GenerateHybridKeyPair()
	if err != nil {
		return nil, nil, err
	}
	newKeyID := "srv_key_" + strings.ReplaceAll(uuid.NewString()[:13], "-", "")
	seq, err := r.NextWorkspaceEnvelopeSeq(ctx, workspaceID)
	if err != nil {
		return nil, nil, err
	}
	rotCert, err := pqc.SignKeyRotationCert(oldKP, oldKeyID, newKP.Bundle(newKeyID), seq, time.Now().UTC())
	if err != nil {
		return nil, nil, err
	}
	certBytes, err := json.Marshal(rotCert)
	if err != nil {
		return nil, nil, err
	}
	mlEnc, err := pqc.SealSecret(kek, newKP.MLDSASeed[:])
	if err != nil {
		return nil, nil, err
	}
	edEnc, err := pqc.SealSecret(kek, newKP.EdSeed[:])
	if err != nil {
		return nil, nil, err
	}
	_, err = r.db.Exec(ctx, `
		UPDATE workspaces
		SET server_pub_ed25519 = ?, server_priv_ed25519 = '',
		    server_key_id = ?, server_pub_mldsa65 = ?, server_priv_mldsa65_enc = ?, server_priv_ed25519_enc = ?,
		    key_rotation_cert_json = ?
		WHERE id = ?`,
		wscrypto.EncodeBase64(newKP.EdPub),
		newKeyID,
		pqc.EncodeBase64URL(newKP.MLDSAPub.Bytes()),
		mlEnc,
		edEnc,
		string(certBytes),
		workspaceID,
	)
	if err != nil {
		return nil, nil, err
	}
	updated, err := r.GetWorkspaceByID(ctx, workspaceID)
	return updated, rotCert, err
}

// MigrateWorkspaceKeysAtRest seals any legacy plaintext server_priv_ed25519 / server_priv_x25519
// columns into *_enc AES-256-GCM columns, wipes plaintext columns to empty string, and re-seals
// any ciphertexts encrypted under prior KEKs (such as JWT_SECRET or LegacyBootstrapKEK) onto r.ActiveKEK().
func (r *Repository) MigrateWorkspaceKeysAtRest(ctx context.Context, extraUnwrapKEKs ...[32]byte) error {
	activeKEK := r.ActiveKEK()
	unwrapKEKs := make([][32]byte, 0, len(extraUnwrapKEKs)+2)
	unwrapKEKs = append(unwrapKEKs, activeKEK)
	for _, k := range extraUnwrapKEKs {
		if k != activeKEK {
			unwrapKEKs = append(unwrapKEKs, k)
		}
	}
	boot := pqc.LegacyBootstrapKEK()
	if boot != activeKEK {
		unwrapKEKs = append(unwrapKEKs, boot)
	}

	type rawRow struct {
		id         string
		plainEd    string
		plainX     string
		encML      string
		encEd      string
		encX       string
	}
	rows, err := r.db.Query(ctx, `
		SELECT id,
		       COALESCE(server_priv_ed25519, ''),
		       COALESCE(server_priv_x25519, ''),
		       COALESCE(server_priv_mldsa65_enc, ''),
		       COALESCE(server_priv_ed25519_enc, ''),
		       COALESCE(server_priv_x25519_enc, '')
		FROM workspaces`)
	if err != nil {
		return err
	}
	var list []rawRow
	for rows.Next() {
		var rr rawRow
		if sErr := rows.Scan(&rr.id, &rr.plainEd, &rr.plainX, &rr.encML, &rr.encEd, &rr.encX); sErr != nil {
			_ = rows.Close()
			return sErr
		}
		list = append(list, rr)
	}
	_ = rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}

	openAny := func(enc string) ([]byte, bool, bool) {
		if enc == "" {
			return nil, false, false
		}
		if raw, oErr := pqc.OpenSecret(activeKEK, enc); oErr == nil {
			return raw, true, true
		}
		for _, k := range unwrapKEKs[1:] {
			if raw, oErr := pqc.OpenSecret(k, enc); oErr == nil {
				return raw, true, false
			}
		}
		return nil, false, false
	}

	for _, rr := range list {
		needUpdate := rr.plainEd != "" || rr.plainX != ""
		newEdEnc := rr.encEd
		newXEnc := rr.encX
		newMLEnc := rr.encML

		// Ed25519 seed (32 bytes)
		if rawEd, ok, underActive := openAny(rr.encEd); ok {
			if !underActive {
				seed := rawEd
				if len(seed) == ed25519.PrivateKeySize {
					seed = ed25519.PrivateKey(seed).Seed()
				}
				if sealed, sErr := pqc.SealSecret(activeKEK, seed); sErr == nil {
					newEdEnc = sealed
					needUpdate = true
				}
			}
		} else if rr.plainEd != "" {
			if edPrivBytes, dErr := wscrypto.DecodeBase64(rr.plainEd); dErr == nil && len(edPrivBytes) == ed25519.PrivateKeySize {
				if sealed, sErr := pqc.SealSecret(activeKEK, ed25519.PrivateKey(edPrivBytes).Seed()); sErr == nil {
					newEdEnc = sealed
					needUpdate = true
				}
			}
		}

		// X25519 private key (32 bytes)
		if rawX, ok, underActive := openAny(rr.encX); ok {
			if !underActive {
				if sealed, sErr := pqc.SealSecret(activeKEK, rawX); sErr == nil {
					newXEnc = sealed
					needUpdate = true
				}
			}
		} else if rr.plainX != "" {
			if xPrivBytes, dErr := wscrypto.DecodeBase64(rr.plainX); dErr == nil && len(xPrivBytes) == 32 {
				if sealed, sErr := pqc.SealSecret(activeKEK, xPrivBytes); sErr == nil {
					newXEnc = sealed
					needUpdate = true
				}
			}
		}

		// ML-DSA-65 seed (32 bytes)
		if rawML, ok, underActive := openAny(rr.encML); ok && !underActive {
			if sealed, sErr := pqc.SealSecret(activeKEK, rawML); sErr == nil {
				newMLEnc = sealed
				needUpdate = true
			}
		}

		if needUpdate {
			if _, uErr := r.db.Exec(ctx, `
				UPDATE workspaces
				SET server_priv_ed25519 = '',
				    server_priv_x25519 = '',
				    server_priv_ed25519_enc = ?,
				    server_priv_x25519_enc = ?,
				    server_priv_mldsa65_enc = ?
				WHERE id = ?`,
				newEdEnc, newXEnc, newMLEnc, rr.id,
			); uErr != nil {
				return uErr
			}
		}
	}
	return nil
}

func (r *Repository) SetDevicePairingCertV2(ctx context.Context, deviceID, certJSON string) error {
	_, err := r.db.Exec(ctx, `UPDATE devices SET pairing_cert_v2_json = ? WHERE id = ?`, certJSON, deviceID)
	return err
}

func (r *Repository) CountApprovedDevicesByCryptoProfile(ctx context.Context, workspaceID string) (hybridCount int, legacyCount int, err error) {
	rows, err := r.db.Query(ctx, `
		SELECT COALESCE(NULLIF(crypto_profile, ''), 'ed25519-v1'), COUNT(*)
		FROM devices WHERE workspace_id = ? AND pairing_status = 'approved'
		GROUP BY COALESCE(NULLIF(crypto_profile, ''), 'ed25519-v1')`, workspaceID)
	if err != nil {
		return 0, 0, err
	}
	defer rows.Close()
	for rows.Next() {
		var prof string
		var cnt int
		if sErr := rows.Scan(&prof, &cnt); sErr != nil {
			return 0, 0, sErr
		}
		if prof == pqc.ProfileHybridV2 {
			hybridCount += cnt
		} else {
			legacyCount += cnt
		}
	}
	return hybridCount, legacyCount, rows.Err()
}

// PQCFFIWarningDevice summarizes a paired or pending player that explicitly reported pqc_ffi_available=false.
type PQCFFIWarningDevice struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	OSType        string `json:"os_type"`
	AppVersion    string `json:"app_version"`
	PairingStatus string `json:"pairing_status"`
	CryptoProfile string `json:"crypto_profile"`
}

// ListDevicesMissingPQCFFI returns pending or approved devices whose stored capabilities_json reports pqc_ffi_available=false.
func (r *Repository) ListDevicesMissingPQCFFI(ctx context.Context, workspaceID string) ([]PQCFFIWarningDevice, error) {
	rows, err := r.db.Query(ctx, `
		SELECT id,
		       COALESCE(name, ''),
		       COALESCE(os_type, ''),
		       COALESCE(app_version, ''),
		       COALESCE(pairing_status, ''),
		       COALESCE(NULLIF(crypto_profile, ''), 'ed25519-v1'),
		       COALESCE(capabilities_json, '')
		FROM devices
		WHERE workspace_id = ?
		  AND pairing_status IN ('pending', 'approved')
		ORDER BY name ASC, id ASC`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]PQCFFIWarningDevice, 0)
	for rows.Next() {
		var d PQCFFIWarningDevice
		var capsRaw string
		if sErr := rows.Scan(&d.ID, &d.Name, &d.OSType, &d.AppVersion, &d.PairingStatus, &d.CryptoProfile, &capsRaw); sErr != nil {
			return nil, sErr
		}
		if strings.TrimSpace(capsRaw) == "" {
			continue
		}
		var caps map[string]any
		if json.Unmarshal([]byte(capsRaw), &caps) != nil {
			continue
		}
		if avail, ok := caps["pqc_ffi_available"].(bool); ok && !avail {
			out = append(out, d)
		}
	}
	return out, rows.Err()
}
