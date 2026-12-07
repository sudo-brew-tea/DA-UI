// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 DA-UI Contributors

package db

import (
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestOpenSchemaVersionAndDowngradeGuard(t *testing.T) {
	dir := t.TempDir()
	store, err := Open(dir)
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}

	ver, err := store.SchemaVersion()
	if err != nil {
		t.Fatalf("SchemaVersion failed: %v", err)
	}
	if ver != CurrentSchemaVersion {
		t.Fatalf("expected schema_version=%d, got %d", CurrentSchemaVersion, ver)
	}

	// EnsureAdmin creates initial admin and 4 preset slots
	user, pass, created, err := store.EnsureAdmin("admin_test", "InitPass123!", false)
	if err != nil || !created || user != "admin_test" || pass != "InitPass123!" {
		t.Fatalf("EnsureAdmin create failed: user=%q created=%v err=%v", user, created, err)
	}
	u, err := store.GetUserByUsername("admin_test")
	if err != nil {
		t.Fatalf("GetUserByUsername failed: %v", err)
	}
	var slotCount int
	if err := store.DB.QueryRow(`SELECT COUNT(*) FROM user_instances WHERE user_id = ?`, u.ID).Scan(&slotCount); err != nil {
		t.Fatalf("count slots failed: %v", err)
	}
	if slotCount != TotalPresetSlots {
		t.Fatalf("expected %d preset slots, got %d", TotalPresetSlots, slotCount)
	}

	// Simulate newer DB schema version and verify downgrade guard refuses to open
	if err := store.SetMeta("schema_version", "999"); err != nil {
		t.Fatalf("SetMeta failed: %v", err)
	}
	if err := store.Close(); err != nil {
		t.Fatalf("Close failed: %v", err)
	}

	if _, err := Open(dir); err == nil {
		t.Fatalf("expected Open to fail when DB schema_version (999) > CurrentSchemaVersion (%d)", CurrentSchemaVersion)
	}
}

func TestDiscordUserIDUniqueConstraint(t *testing.T) {
	store, err := Open(t.TempDir())
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer store.Close()

	_, _, _, err = store.EnsureAdmin("adm1", "SecretPass123!", false)
	if err != nil {
		t.Fatalf("EnsureAdmin failed: %v", err)
	}
	res, err := store.DB.Exec(`
		INSERT INTO users (username, password_hash, role, slug, is_active, token_version, created_at)
		VALUES ('user2', 'hash', 'user', 'user2-slug', 1, 1, ?)`, UTCNow())
	if err != nil {
		t.Fatalf("insert user2 failed: %v", err)
	}
	u1, _ := store.GetUserByUsername("adm1")
	u2ID, _ := res.LastInsertId()

	_, err = store.DB.Exec(`
		INSERT INTO discord_bindings (user_id, discord_user_id, discord_username, access_token_enc, refresh_token_enc, token_expires_at, bound_at)
		VALUES (?, '999888777', 'alice', 'enc1', 'enc2', 9999999999, ?)`, u1.ID, UTCNow())
	if err != nil {
		t.Fatalf("first discord binding failed: %v", err)
	}

	_, err = store.DB.Exec(`
		INSERT INTO discord_bindings (user_id, discord_user_id, discord_username, access_token_enc, refresh_token_enc, token_expires_at, bound_at)
		VALUES (?, '999888777', 'alice', 'enc3', 'enc4', 9999999999, ?)`, u2ID, UTCNow())
	if err == nil {
		t.Fatalf("expected UNIQUE constraint error when binding same discord_user_id to second user")
	}
}

func TestSchemaMigrationV1ToV2AddsDiscordProfileColumns(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "da_ui.db")

	// Simulate a legacy v0.6.1 / v0.6.2 database with v1 discord_bindings (no banner/accent/flags/deco/clan)
	raw, err := sql.Open("sqlite", filepath.ToSlash(dbPath))
	if err != nil {
		t.Fatalf("raw sql.Open failed: %v", err)
	}
	_, err = raw.Exec(`
		CREATE TABLE meta (key TEXT PRIMARY KEY, value TEXT NOT NULL);
		INSERT INTO meta (key, value) VALUES ('schema_version', '1');
		CREATE TABLE users (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			username TEXT UNIQUE NOT NULL,
			password_hash TEXT NOT NULL,
			role TEXT NOT NULL,
			slug TEXT UNIQUE NOT NULL,
			is_active INTEGER NOT NULL DEFAULT 1,
			token_version INTEGER NOT NULL DEFAULT 1,
			allow_show_json INTEGER NOT NULL DEFAULT 0,
			allow_manual_json INTEGER NOT NULL DEFAULT 0,
			totp_secret_enc TEXT NOT NULL DEFAULT '',
			totp_enabled INTEGER NOT NULL DEFAULT 0,
			webhook_key_hash TEXT NOT NULL DEFAULT '',
			webhook_key_prefix TEXT NOT NULL DEFAULT '',
			webhook_enabled INTEGER NOT NULL DEFAULT 0,
			created_at TEXT NOT NULL
		);
		CREATE TABLE discord_bindings (
			user_id INTEGER PRIMARY KEY,
			discord_user_id TEXT UNIQUE NOT NULL,
			discord_username TEXT NOT NULL,
			discord_global_name TEXT NOT NULL DEFAULT '',
			discord_avatar TEXT NOT NULL DEFAULT '',
			access_token_enc TEXT NOT NULL,
			refresh_token_enc TEXT NOT NULL,
			token_expires_at INTEGER NOT NULL,
			last_error TEXT NOT NULL DEFAULT '',
			bound_at TEXT NOT NULL
		);
	`)
	if err != nil {
		t.Fatalf("seed v1 schema failed: %v", err)
	}
	_ = raw.Close()

	store, err := Open(dir)
	if err != nil {
		t.Fatalf("Open(dir) migration v1->v2 failed: %v", err)
	}
	defer store.Close()

	ver, err := store.SchemaVersion()
	if err != nil || ver != CurrentSchemaVersion {
		t.Fatalf("expected migrated schema_version=%d, got %d (err=%v)", CurrentSchemaVersion, ver, err)
	}

	// Verify newly added columns can be queried without error
	var banner, deco, clan string
	var accent, flags int
	err = store.DB.QueryRow(`
		SELECT discord_banner, discord_accent_color, discord_public_flags, discord_deco_asset, discord_clan_tag
		FROM discord_bindings LIMIT 1`).Scan(&banner, &accent, &flags, &deco, &clan)
	if err != nil && err != sql.ErrNoRows {
		t.Fatalf("expected migrated columns to be selectable, got: %v", err)
	}
}

func TestLogAuditRuneTruncationPreservesUTF8(t *testing.T) {
	store, err := Open(t.TempDir())
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer store.Close()

	longZH := strings.Repeat("測試", 300) // 600 runes, 1800 bytes
	store.LogAudit(1, "admin", "test.audit", "target", longZH, "127.0.0.1")

	logs, err := store.ListAuditLogs(5)
	if err != nil || len(logs) != 1 {
		t.Fatalf("ListAuditLogs failed: len=%d err=%v", len(logs), err)
	}
	if !utf8.ValidString(logs[0].Detail) {
		t.Fatalf("truncated audit detail is not valid UTF-8")
	}
	if gotRunes := len([]rune(logs[0].Detail)); gotRunes != 500 {
		t.Fatalf("expected truncated audit detail of 500 runes, got %d", gotRunes)
	}
}
