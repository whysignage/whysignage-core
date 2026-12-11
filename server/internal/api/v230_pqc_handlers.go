package api

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"fmt"
	"net/http"

	wscrypto "github.com/whysignage/whysignage-core/pkg/crypto"
	"github.com/whysignage/whysignage-core/pkg/pqc"
	"github.com/whysignage/whysignage-core/pkg/protocol"
	"github.com/whysignage/whysignage-core/server/internal/db"
	"github.com/whysignage/whysignage-core/server/internal/rbac"
)

func (s *Server) registerV230PQCRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/system/pqc-status", s.requirePermission(rbac.PermDevicesRead, s.handlePQCStatus))
	mux.HandleFunc("POST /api/v1/workspace/rotate-keys", s.requirePermission(rbac.PermWorkspaceManage, s.handleRotateWorkspaceKeys))
}

func parseKeyRotationCert(raw string) *pqc.SignedEnvelopeV2 {
	if raw == "" {
		return nil
	}
	var env pqc.SignedEnvelopeV2
	if json.Unmarshal([]byte(raw), &env) == nil && env.Version == pqc.EnvelopeVersionV2 {
		return &env
	}
	return nil
}

func (s *Server) handlePQCStatus(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	ws, err := s.repo.GetWorkspaceByID(r.Context(), claims.WorkspaceID)
	if err != nil {
		writeError(w, http.StatusNotFound, "workspace not found")
		return
	}
	_, keyID, _ := s.repo.EnsureWorkspaceHybridKeys(r.Context(), ws, s.kek)
	hybridCnt, legacyCnt, _ := s.repo.CountApprovedDevicesByCryptoProfile(r.Context(), claims.WorkspaceID)
	missingFFI, _ := s.repo.ListDevicesMissingPQCFFI(r.Context(), claims.WorkspaceID)
	if missingFFI == nil {
		missingFFI = []db.PQCFFIWarningDevice{}
	}
	warnings := make([]string, 0, 1)
	if len(missingFFI) > 0 {
		warnings = append(warnings, fmt.Sprintf("%d device(s) reported pqc_ffi_available=false and fell back to ed25519-v1 (native ML-DSA-65 library unavailable)", len(missingFFI)))
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"workspace_id":            ws.ID,
		"server_key_id":           keyID,
		"server_pub_ed25519":      ws.ServerPubEd25519,
		"server_pub_mldsa65":      ws.ServerPubMLDSA65,
		"require_pqc_hybrid":      db.RequirePQCHybridEnabled(),
		"approved_profiles":       []string{pqc.ProfileEd25519V1, pqc.ProfileHybridV2},
		"preferred_tls_kem":       "X25519MLKEM768",
		"signature_algorithms":    "Ed25519 + ML-DSA-65 (FIPS 204)",
		"hybrid_v2_devices":       hybridCnt,
		"legacy_v1_devices":       legacyCnt,
		"pqc_ffi_missing_count":   len(missingFFI),
		"pqc_ffi_missing_devices": missingFFI,
		"warnings":                warnings,
		"envelope_seq":            ws.EnvelopeSeq,
		"tls_stats":               s.tlsStats.Snapshot(),
		"key_rotation_cert_live":  ws.KeyRotationCertJSON != "",
	})
}

func (s *Server) handleRotateWorkspaceKeys(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	updatedWS, rotCert, err := s.repo.RotateWorkspaceHybridKeys(r.Context(), claims.WorkspaceID, s.kek)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if devs, listErr := s.repo.ListDevices(r.Context(), claims.WorkspaceID); listErr == nil {
		for _, d := range devs {
			if d.PairingStatus == "approved" {
				s.hub.SendToDevice(d.ID, "manifest_update", map[string]any{
					"reason":        "workspace_key_rotated",
					"server_key_id": updatedWS.ServerKeyID,
				})
			}
		}
	}
	_ = s.repo.AddAuditLog(r.Context(), &db.AuditLog{
		WorkspaceID: claims.WorkspaceID,
		ActorID:     claims.UserID,
		Action:      "WORKSPACE_KEYS_ROTATED_PQC_V2",
		TargetType:  "workspace",
		TargetID:    claims.WorkspaceID,
		Severity:    "info",
		DetailsJSON: marshalAuditDetails(map[string]any{"new_key_id": updatedWS.ServerKeyID}),
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"server_key_id":      updatedWS.ServerKeyID,
		"server_pub_ed25519": updatedWS.ServerPubEd25519,
		"server_pub_mldsa65": updatedWS.ServerPubMLDSA65,
		"key_rotation_cert":  rotCert,
	})
}

func (s *Server) dualSignManifestForDevice(
	ctx context.Context,
	wsModel *db.Workspace,
	dev *db.Device,
	manifest protocol.Manifest,
) (protocol.SignedManifestEnvelope, int, string) {
	isPQCDev := dev != nil && dev.CryptoProfile == pqc.ProfileHybridV2
	if db.RequirePQCHybridEnabled() && !isPQCDev {
		return protocol.SignedManifestEnvelope{}, http.StatusForbidden, "REQUIRE_PQC_HYBRID=true forbids ed25519-v1 manifest delivery"
	}
	rotCert := parseKeyRotationCert(wsModel.KeyRotationCertJSON)
	if isPQCDev {
		kp, keyID, err := s.repo.EnsureWorkspaceHybridKeys(ctx, wsModel, s.kek)
		if err != nil {
			return protocol.SignedManifestEnvelope{}, http.StatusInternalServerError, "failed loading hybrid signing key: " + err.Error()
		}
		seq, err := s.repo.NextWorkspaceEnvelopeSeq(ctx, wsModel.ID)
		if err != nil {
			return protocol.SignedManifestEnvelope{}, http.StatusInternalServerError, err.Error()
		}
		env, err := protocol.SignManifestHybrid(manifest, kp, keyID, seq, rotCert)
		if err != nil {
			return protocol.SignedManifestEnvelope{}, http.StatusInternalServerError, err.Error()
		}
		return env, http.StatusOK, ""
	}
	privBytes, err := wscrypto.DecodeBase64(wsModel.ServerPrivEd25519)
	if err != nil {
		return protocol.SignedManifestEnvelope{}, http.StatusInternalServerError, "invalid server signing key"
	}
	env, err := protocol.SignManifest(manifest, ed25519.PrivateKey(privBytes))
	if err != nil {
		return protocol.SignedManifestEnvelope{}, http.StatusInternalServerError, err.Error()
	}
	env.KeyRotationCert = rotCert
	return env, http.StatusOK, ""
}
