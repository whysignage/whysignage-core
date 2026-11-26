package triggers

import (
	"errors"
	"strconv"
	"testing"
	"time"
)

func TestVerifySignedWebhook(t *testing.T) {
	secret := "top-secret-hmac-key"
	now := time.Unix(1764160000, 0).UTC()
	ts := strconv.FormatInt(now.Unix(), 10)
	nonce := "nonce-abc-123"
	body := []byte(`{"trigger":"fire_drill"}`)
	sig := SignPayload(secret, ts, nonce, body)

	if err := VerifySignedWebhook(secret, ts, nonce, "sha256="+sig, body, now.Add(30*time.Second), 5*time.Minute); err != nil {
		t.Fatalf("expected valid HMAC signature, got %v", err)
	}

	if err := VerifySignedWebhook(secret, ts, nonce, "sha256="+sig, []byte(`{"tampered":true}`), now, 5*time.Minute); !errors.Is(err, ErrInvalidSignature) {
		t.Fatalf("expected ErrInvalidSignature for tampered body, got %v", err)
	}

	if err := VerifySignedWebhook(secret, ts, nonce, "sha256="+sig, body, now.Add(10*time.Minute), 5*time.Minute); !errors.Is(err, ErrExpiredTimestamp) {
		t.Fatalf("expected ErrExpiredTimestamp for stale request, got %v", err)
	}
}

func TestParseCAP12XMLAndCancel(t *testing.T) {
	xmlDoc := []byte(`<?xml version="1.0" encoding="UTF-8"?>
<alert xmlns="urn:oasis:names:tc:emergency:cap:1.2">
  <identifier>CAP-2026-001</identifier>
  <sender>protezione.civile@example.it</sender>
  <sent>2026-11-26T14:30:00Z</sent>
  <status>Actual</status>
  <msgType>Alert</msgType>
  <scope>Public</scope>
  <info>
    <language>it-IT</language>
    <event>Allerta Evacuazione</event>
    <urgency>Immediate</urgency>
    <severity>Extreme</severity>
    <certainty>Observed</certainty>
    <headline>Evacuare immediatamente l'edificio</headline>
    <description>Seguire la segnaletica verde verso il punto di raccolta.</description>
    <instruction>Non utilizzare gli ascensori.</instruction>
  </info>
</alert>`)

	alert, err := ParseCAP(xmlDoc)
	if err != nil {
		t.Fatalf("ParseCAP failed: %v", err)
	}
	if alert.Identifier != "CAP-2026-001" || !alert.IsEmergency() {
		t.Fatalf("expected active emergency CAP alert, got %+v", alert)
	}

	cancelDoc := []byte(`{"identifier":"CAP-2026-001","status":"Actual","msg_type":"Cancel","headline":"Allarme rientrato"}`)
	cancelAlert, err := ParseCAP(cancelDoc)
	if err != nil {
		t.Fatalf("ParseCAP cancel JSON failed: %v", err)
	}
	if cancelAlert.IsEmergency() {
		t.Fatalf("Cancel CAP message must not be emergency")
	}
}
