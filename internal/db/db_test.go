// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 DA-UI Contributors

package db

import (
	"testing"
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
