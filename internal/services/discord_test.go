// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 DA-UI Contributors

package services

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/sudo-brew-tea/DA-UI/internal/db"
)

func TestParseAndSanitizeManualJSONLocksApplicationID(t *testing.T) {
	raw := `{"name":"Custom","type":0,"application_id":"attacker-fake-id","platform":"ps5"}`
	act, err := ParseAndSanitizeManualJSON(raw, "1234567890", "Fallback", "desktop")
	if err != nil {
		t.Fatalf("ParseAndSanitizeManualJSON failed: %v", err)
	}
	if act["application_id"] != "1234567890" {
		t.Fatalf("application_id must be locked to real clientID, got %v", act["application_id"])
	}

	// Also supports {"activities": [...]} wrapper
	wrapped := `{"activities":[{"name":"Wrapped","application_id":"evil"}]}`
	act2, err := ParseAndSanitizeManualJSON(wrapped, "1234567890", "Fallback", "desktop")
	if err != nil {
		t.Fatalf("wrapped JSON failed: %v", err)
	}
	if act2["application_id"] != "1234567890" || act2["name"] != "Wrapped" {
		t.Fatalf("unexpected wrapped sanitize result: %+v", act2)
	}

	// Oversized JSON (> 8 KB) must return 413
	big := `{"name":"` + strings.Repeat("a", MaxManualJSONBytes+10) + `"}`
	_, err = ParseAndSanitizeManualJSON(big, "1234567890", "Fallback", "desktop")
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.StatusCode != 413 {
		t.Fatalf("expected 413 APIError for oversized manual JSON, got %v", err)
	}

	// NUL byte rejected
	if _, err := ParseAndSanitizeManualJSON("{\"name\":\"a\x00b\"}", "123", "Fallback", "desktop"); err == nil {
		t.Fatalf("expected NUL byte in manual JSON to fail")
	}
}

func TestBuildTimestampsCountdownExpiry(t *testing.T) {
	now := time.Now().Unix()
	nowMs := now * 1000

	// Expired countdown must return nil (prevents card stuck at 00:00)
	expiredInst := &db.UserInstance{
		TimerMode:         "countdown",
		CountdownEndEpoch: now - 60,
	}
	if ts := buildTimestamps(expiredInst, nowMs); ts != nil {
		t.Fatalf("expected nil timestamps for expired countdown, got %+v", ts)
	}

	// Future countdown must include end
	futureEnd := now + 3600
	futureInst := &db.UserInstance{
		TimerMode:         "countdown",
		CountdownEndEpoch: futureEnd,
	}
	ts := buildTimestamps(futureInst, nowMs)
	if ts == nil || ts["end"] != futureEnd*1000 {
		t.Fatalf("expected future countdown end=%d, got %+v", futureEnd*1000, ts)
	}

	// None mode returns nil
	if ts := buildTimestamps(&db.UserInstance{TimerMode: "none"}, nowMs); ts != nil {
		t.Fatalf("expected nil for none timer mode, got %+v", ts)
	}

	// Elapsed mode returns start
	el := buildTimestamps(&db.UserInstance{TimerMode: "elapsed"}, nowMs)
	if el == nil || el["start"] != nowMs {
		t.Fatalf("expected elapsed start=%d, got %+v", nowMs, el)
	}
}

func TestComputeNextPushEpochJitterBounds(t *testing.T) {
	now := time.Now().Unix()
	for i := 0; i < 50; i++ {
		next := ComputeNextPushEpoch(120)
		delta := next - now
		// 120 * [0.85, 1.15] = [102, 138], allow +-2s clock tick slack
		if delta < 100 || delta > 140 {
			t.Fatalf("jitter delta out of expected bounds: %d", delta)
		}
	}
}

func TestExtractDiscordProfile(t *testing.T) {
	me := map[string]any{
		"username":     "stockandme",
		"global_name":  "StockAndME",
		"avatar":       "a_123456",
		"banner":       "b_987654",
		"accent_color": float64(5793266),
		"public_flags": float64(4194368),
		"avatar_decoration_data": map[string]any{
			"asset": "a_deco_neon",
		},
		"primary_guild": map[string]any{
			"tag": "DAUI",
		},
	}
	prof := extractDiscordProfile(me)
	if prof.Username != "stockandme" || prof.Banner != "b_987654" || prof.AccentColor != 5793266 ||
		prof.PublicFlags != 4194368 || prof.DecoAsset != "a_deco_neon" || prof.ClanTag != "DAUI" {
		t.Fatalf("unexpected extracted profile: %+v", prof)
	}
}

func TestValidateImageRefBlocksHTMLInjectChars(t *testing.T) {
	if got, err := ValidateImageRef("https://cdn.example.com/cover.png?v=1"); err != nil || got == "" {
		t.Fatalf("expected valid external URL to pass, got %q err=%v", got, err)
	}
	if got, err := ValidateImageRef("0123456789abcdef0123456789abcdef.png"); err != nil || got == "" {
		t.Fatalf("expected valid local PNG name to pass, got %q err=%v", got, err)
	}
	badURLs := []string{
		`https://example.com/a"onerror="alert(1)`,
		`https://example.com/a'onerror='alert(1)`,
		`https://example.com/<script>alert(1)</script>`,
		`https://example.com/a>b`,
	}
	for _, u := range badURLs {
		if _, err := ValidateImageRef(u); err == nil {
			t.Fatalf("expected dangerous image URL %q to be rejected", u)
		}
	}
}
