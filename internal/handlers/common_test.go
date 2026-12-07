// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 DA-UI Contributors

package handlers

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/sudo-brew-tea/DA-UI/internal/crypto"
)

func TestCleanStrictTextAllowsCompositeEmojis(t *testing.T) {
	// Composite emojis containing U+FE0F (variation selector) and U+200D (ZWJ) must pass
	input := "Playing ❤️ 🎮️ 👨‍💻\tLive"
	got, err := cleanStrictText(input, 64, "details", false)
	if err != nil {
		t.Fatalf("expected composite emojis to be accepted, got error: %v", err)
	}
	if got != input {
		t.Fatalf("unexpected cleaned text: %q", got)
	}

	// NUL and control characters (other than \t) must be rejected
	if _, err := cleanStrictText("bad\x00text", 64, "details", false); err == nil {
		t.Fatalf("expected NUL byte to be rejected")
	}
	if _, err := cleanStrictText("bad\x1btext", 64, "details", false); err == nil {
		t.Fatalf("expected ESC control char to be rejected")
	}
	if _, err := cleanStrictText("   ", 64, "title", false); err == nil {
		t.Fatalf("expected empty text to be rejected when allowEmpty=false")
	}
	if _, err := cleanStrictText("123456", 5, "title", false); err == nil {
		t.Fatalf("expected text exceeding maxLen to be rejected")
	}
}

func TestCleanHTTPURL(t *testing.T) {
	if got, err := cleanHTTPURL("https://github.com/sudo-brew-tea/DA-UI", "url", 256); err != nil || got == "" {
		t.Fatalf("expected valid https URL to pass, got %q err=%v", got, err)
	}
	if _, err := cleanHTTPURL("javascript:alert(1)", "url", 256); err == nil {
		t.Fatalf("expected javascript: URI to be rejected")
	}
	if _, err := cleanHTTPURL("ftp://example.com/file", "url", 256); err == nil {
		t.Fatalf("expected ftp: URI to be rejected")
	}
}

func TestPasswordCleanConsistencyBetweenChangeAndLogin(t *testing.T) {
	// Ensure leading/trailing whitespace copied by a user is normalized identically
	// by cleanStrictText in handleMyChangePassword and handleLogin (preventing lockout).
	rawNew := "  MySecurePass123!  "
	cleanedNew, err := cleanStrictText(rawNew, 128, "new_password", false)
	if err != nil {
		t.Fatalf("cleanStrictText(new_password) failed: %v", err)
	}
	if len([]rune(cleanedNew)) < 6 {
		t.Fatalf("expected cleaned password >= 6 runes, got %q", cleanedNew)
	}
	hash, err := crypto.HashPassword(cleanedNew)
	if err != nil {
		t.Fatalf("HashPassword failed: %v", err)
	}

	loginCleaned, err := cleanStrictText("MySecurePass123!", 128, "password", false)
	if err != nil {
		t.Fatalf("cleanStrictText(login) failed: %v", err)
	}
	if !crypto.VerifyPassword(loginCleaned, hash) {
		t.Fatalf("password normalized during change must match normalized login verification")
	}

	// Whitespace-padded short password must fail length check after trimming
	shortCleaned, err := cleanStrictText("   12345   ", 128, "new_password", false)
	if err != nil {
		t.Fatalf("cleanStrictText failed: %v", err)
	}
	if len([]rune(shortCleaned)) >= 6 {
		t.Fatalf("expected trimmed short password < 6 runes, got %q", shortCleaned)
	}
}

func TestSafeStaticHandlerBlocksAdminHTMLAndDirListing(t *testing.T) {
	webDir := t.TempDir()
	mustWrite := func(rel, content string) {
		p := filepath.Join(webDir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", rel, err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatalf("write %s: %v", rel, err)
		}
	}
	mustWrite("shared/common.js", "console.log('ok');")
	mustWrite("subpanel/app.js", "console.log('sub');")
	mustWrite("subpanel/index.html", "<h1>sub</h1>")
	mustWrite("admin/index.html", "<h1>admin</h1>")
	mustWrite("admin/app.js", "console.log('admin');")

	app := &App{}
	h := http.StripPrefix("/static/", app.safeStaticHandler(webDir))

	allowed := []string{"/static/shared/common.js", "/static/subpanel/app.js"}
	for _, path := range allowed {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, path, nil)
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200 for %s, got %d", path, rec.Code)
		}
	}

	blocked := []string{
		"/static/",
		"/static/shared/",
		"/static/admin/",
		"/static/admin/index.html",
		"/static/admin/app.js",
		"/static/subpanel/index.html",
	}
	for _, path := range blocked {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, path, nil)
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("expected 404 for %s, got %d", path, rec.Code)
		}
	}
}
