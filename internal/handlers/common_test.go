// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 DA-UI Contributors

package handlers

import "testing"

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
