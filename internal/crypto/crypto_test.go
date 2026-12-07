// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 DA-UI Contributors

package crypto

import (
	"strings"
	"testing"
	"time"
)

func TestEncryptDecryptAndKeyIsolation(t *testing.T) {
	dir1 := t.TempDir()
	svc1, err := NewService(dir1, "")
	if err != nil {
		t.Fatalf("NewService generated failed: %v", err)
	}
	if svc1.KeySource != "generated" {
		t.Fatalf("expected KeySource=generated, got %q", svc1.KeySource)
	}

	// Reload from persisted master.key file
	svc1Reload, err := NewService(dir1, "")
	if err != nil {
		t.Fatalf("NewService reload failed: %v", err)
	}
	if svc1Reload.KeySource != "file" {
		t.Fatalf("expected KeySource=file, got %q", svc1Reload.KeySource)
	}

	// Empty string roundtrip
	if enc, err := svc1.Encrypt(""); err != nil || enc != "" {
		t.Fatalf("empty encrypt unexpected: %q, %v", enc, err)
	}
	if dec, err := svc1.Decrypt(""); err != nil || dec != "" {
		t.Fatalf("empty decrypt unexpected: %q, %v", dec, err)
	}

	secret := "discord_oauth_access_token_sample_12345"
	blob, err := svc1.Encrypt(secret)
	if err != nil {
		t.Fatalf("Encrypt failed: %v", err)
	}
	if !strings.HasPrefix(blob, gcmPrefix) {
		t.Fatalf("expected prefix %q, got %q", gcmPrefix, blob)
	}

	got, err := svc1Reload.Decrypt(blob)
	if err != nil || got != secret {
		t.Fatalf("Decrypt mismatch: got=%q err=%v", got, err)
	}

	// Tampered ciphertext must fail authentication
	tampered := blob[:len(blob)-2] + "ff"
	if tampered == blob {
		tampered = blob[:len(blob)-2] + "00"
	}
	if _, err := svc1.Decrypt(tampered); err == nil {
		t.Fatalf("expected tampered ciphertext to fail Decrypt")
	}

	// Different master key must fail to decrypt
	otherKey, err := RandomHex(32)
	if err != nil {
		t.Fatalf("RandomHex failed: %v", err)
	}
	svc2, err := NewService(t.TempDir(), otherKey)
	if err != nil {
		t.Fatalf("NewService env failed: %v", err)
	}
	if svc2.KeySource != "env" {
		t.Fatalf("expected KeySource=env, got %q", svc2.KeySource)
	}
	if _, err := svc2.Decrypt(blob); err == nil {
		t.Fatalf("expected decryption with different master key to fail")
	}
}

func TestPasswordHashAndVerify(t *testing.T) {
	hash, err := HashPassword("CorrectHorseBatteryStaple!")
	if err != nil {
		t.Fatalf("HashPassword failed: %v", err)
	}
	if !VerifyPassword("CorrectHorseBatteryStaple!", hash) {
		t.Fatalf("expected valid password to verify")
	}
	if VerifyPassword("WrongPassword!", hash) {
		t.Fatalf("expected wrong password to be rejected")
	}
	if VerifyPassword("anything", "invalid$hash") {
		t.Fatalf("expected malformed hash to be rejected")
	}
}

func TestDualDomainJWTIsolation(t *testing.T) {
	key, err := RandomHex(32)
	if err != nil {
		t.Fatalf("RandomHex failed: %v", err)
	}
	svc, err := NewService(t.TempDir(), key)
	if err != nil {
		t.Fatalf("NewService failed: %v", err)
	}

	webTok, err := svc.SignToken(42, "admin", 3, "web", 5*time.Minute)
	if err != nil {
		t.Fatalf("SignToken(web) failed: %v", err)
	}
	actTok, err := svc.SignToken(42, "admin", 3, "activity", 5*time.Minute)
	if err != nil {
		t.Fatalf("SignToken(activity) failed: %v", err)
	}

	claims, err := svc.VerifyToken(webTok, "web")
	if err != nil || claims.UserID != 42 || claims.TokenVersion != 3 || claims.Scope != "web" {
		t.Fatalf("VerifyToken(web) unexpected: claims=%+v err=%v", claims, err)
	}
	if _, err := svc.VerifyToken(actTok, "web"); err == nil {
		t.Fatalf("activity JWT must be rejected by web scope verifier")
	}
	if _, err := svc.VerifyToken(webTok, "activity"); err == nil {
		t.Fatalf("web JWT must be rejected by activity scope verifier")
	}

	expiredTok, err := svc.SignToken(42, "user", 1, "web", -2*time.Second)
	if err != nil {
		t.Fatalf("SignToken(expired) failed: %v", err)
	}
	if _, err := svc.VerifyToken(expiredTok, "web"); err == nil {
		t.Fatalf("expected expired token to be rejected")
	}
}

func TestTOTPAndWebhookKey(t *testing.T) {
	secret, err := GenerateTOTPSecret()
	if err != nil || len(secret) < 16 {
		t.Fatalf("GenerateTOTPSecret failed: %q %v", secret, err)
	}
	now := time.Unix(1733500000, 0).UTC()
	code, err := computeTOTP(secret, uint64(now.Unix()/30))
	if err != nil {
		t.Fatalf("computeTOTP failed: %v", err)
	}
	if step, ok := VerifyTOTPStep(secret, code, now); !ok || step != uint64(now.Unix()/30) {
		t.Fatalf("expected valid TOTP code %q to match step %d, got step=%d ok=%v", code, uint64(now.Unix()/30), step, ok)
	}
	if !VerifyTOTP(secret, code, now) {
		t.Fatalf("expected valid TOTP code %q to pass", code)
	}
	if VerifyTOTP(secret, "000000", now.Add(5*time.Minute)) {
		t.Fatalf("expected stale/wrong TOTP code to fail")
	}
	uri := BuildOTPAuthURI("DA-UI", "admin", secret)
	if !strings.HasPrefix(uri, "otpauth://totp/") || !strings.Contains(uri, "secret="+secret) {
		t.Fatalf("unexpected OTPAuth URI: %q", uri)
	}

	raw, prefix, hash, err := GenerateWebhookKey()
	if err != nil {
		t.Fatalf("GenerateWebhookKey failed: %v", err)
	}
	if !strings.HasPrefix(raw, "daui_") || !strings.HasSuffix(prefix, "...") {
		t.Fatalf("unexpected webhook key format: raw=%q prefix=%q", raw, prefix)
	}
	if HashAPIKey(raw) != hash {
		t.Fatalf("HashAPIKey mismatch")
	}
}
