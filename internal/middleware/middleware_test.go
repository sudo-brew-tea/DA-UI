// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 DA-UI Contributors

package middleware

import (
	"context"
	"fmt"
	"net/http/httptest"
	"testing"
	"time"
)

func TestRateLimiterAllowAndBoundedEviction(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	rl := NewRateLimiter(ctx, 5)
	if !rl.Allow("ip1", 2, time.Minute) {
		t.Fatalf("1st hit should be allowed")
	}
	if !rl.Allow("ip1", 2, time.Minute) {
		t.Fatalf("2nd hit should be allowed")
	}
	if rl.Allow("ip1", 2, time.Minute) {
		t.Fatalf("3rd hit should be rate-limited")
	}

	// Insert well beyond maxEntries=5 and verify memory stays strictly bounded
	for i := 0; i < 30; i++ {
		_ = rl.Allow(fmt.Sprintf("key-%d", i), 5, time.Minute)
	}
	rl.mu.Lock()
	count := len(rl.entries)
	rl.mu.Unlock()
	if count > 5 {
		t.Fatalf("expected bounded entries <= 5, got %d", count)
	}
}

func TestClientIPTrustProxy(t *testing.T) {
	req := httptest.NewRequest("GET", "/", nil)
	req.RemoteAddr = "172.18.0.2:45678"
	req.Header.Set("X-Real-IP", "203.0.113.10")
	req.Header.Set("X-Forwarded-For", "198.51.100.5, 172.18.0.2")

	if got := ClientIP(req, true); got != "203.0.113.10" {
		t.Fatalf("expected X-Real-IP when trustProxy=true, got %q", got)
	}
	if got := ClientIP(req, false); got != "172.18.0.2" {
		t.Fatalf("expected RemoteAddr host when trustProxy=false, got %q", got)
	}

	req.Header.Del("X-Real-IP")
	if got := ClientIP(req, true); got != "198.51.100.5" {
		t.Fatalf("expected first X-Forwarded-For IP, got %q", got)
	}
}
