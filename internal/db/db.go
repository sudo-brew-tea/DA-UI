// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 DA-UI Contributors

package db

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	_ "modernc.org/sqlite"

	"github.com/sudo-brew-tea/DA-UI/internal/crypto"
)

const (
	TotalPresetSlots     = 4
	CurrentSchemaVersion = 2
)

type Store struct {
	DB   *sql.DB
	Path string
}

func UTCNow() string {
	return time.Now().UTC().Format("2006-01-02 15:04:05 UTC")
}

// Open 開啟 SQLite 資料庫並啟用 WAL、外鍵約束與鎖定逾時保護。
func Open(dataDir string) (*Store, error) {
	if err := os.MkdirAll(dataDir, 0o750); err != nil {
		return nil, err
	}
	dbPath := filepath.Join(dataDir, "da_ui.db")
	dsn := filepath.ToSlash(dbPath) +
		"?_pragma=busy_timeout(10000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(ON)&_pragma=synchronous(NORMAL)"

	conn, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("failed to open SQLite database: %w", err)
	}
	// 單連線序列寫入搭配 WAL 模式，完全消除高併發下的 SQLITE_BUSY 競爭
	conn.SetMaxOpenConns(1)
	conn.SetMaxIdleConns(1)

	if err := conn.Ping(); err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("failed to ping SQLite database: %w", err)
	}

	s := &Store{DB: conn, Path: dbPath}
	if err := s.migrate(); err != nil {
		_ = conn.Close()
		return nil, err
	}
	_ = os.Chmod(dbPath, 0o600)
	return s, nil
}

func (s *Store) Close() error {
	if s.DB != nil {
		return s.DB.Close()
	}
	return nil
}

func (s *Store) migrate() error {
	stmts := []string{
		`PRAGMA journal_mode = WAL;`,
		`PRAGMA foreign_keys = ON;`,
		`PRAGMA synchronous = NORMAL;`,
		`PRAGMA busy_timeout = 10000;`,

		`CREATE TABLE IF NOT EXISTS meta (
			key TEXT PRIMARY KEY,
			value TEXT NOT NULL
		);`,

		`CREATE TABLE IF NOT EXISTS users (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			username TEXT UNIQUE NOT NULL,
			password_hash TEXT NOT NULL,
			role TEXT NOT NULL CHECK(role IN ('admin', 'user')),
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
		);`,

		`CREATE TABLE IF NOT EXISTS user_instances (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			user_id INTEGER NOT NULL,
			slot_index INTEGER NOT NULL CHECK(slot_index BETWEEN 1 AND 4),
			profile_name TEXT NOT NULL DEFAULT 'Preset',
			display_title TEXT NOT NULL DEFAULT 'DA-UI Activity',
			activity_type INTEGER NOT NULL DEFAULT 0,
			platform TEXT NOT NULL DEFAULT 'desktop',
			status_display_type INTEGER NOT NULL DEFAULT 0,
			details TEXT NOT NULL DEFAULT '',
			details_url TEXT NOT NULL DEFAULT '',
			state TEXT NOT NULL DEFAULT '',
			state_url TEXT NOT NULL DEFAULT '',
			large_image TEXT NOT NULL DEFAULT '',
			large_text TEXT NOT NULL DEFAULT '',
			large_url TEXT NOT NULL DEFAULT '',
			small_image TEXT NOT NULL DEFAULT '',
			small_text TEXT NOT NULL DEFAULT '',
			small_url TEXT NOT NULL DEFAULT '',
			button1_label TEXT NOT NULL DEFAULT '',
			button1_url TEXT NOT NULL DEFAULT '',
			button2_label TEXT NOT NULL DEFAULT '',
			button2_url TEXT NOT NULL DEFAULT '',
			timer_mode TEXT NOT NULL DEFAULT 'elapsed',
			custom_start_epoch INTEGER NOT NULL DEFAULT 0,
			countdown_end_epoch INTEGER NOT NULL DEFAULT 0,
			party_size INTEGER NOT NULL DEFAULT 0,
			party_max INTEGER NOT NULL DEFAULT 0,
			is_enabled INTEGER NOT NULL DEFAULT 1,
			manual_mode INTEGER NOT NULL DEFAULT 0,
			manual_json TEXT NOT NULL DEFAULT '',
			keepalive_active INTEGER NOT NULL DEFAULT 0,
			session_started_at INTEGER NOT NULL DEFAULT 0,
			headless_session_token_enc TEXT NOT NULL DEFAULT '',
			last_push_at TEXT NOT NULL DEFAULT '',
			last_push_epoch INTEGER NOT NULL DEFAULT 0,
			next_push_epoch INTEGER NOT NULL DEFAULT 0,
			last_error TEXT NOT NULL DEFAULT '',
			updated_at TEXT NOT NULL,
			UNIQUE(user_id, slot_index),
			FOREIGN KEY(user_id) REFERENCES users(id) ON DELETE CASCADE
		);`,

		`CREATE TABLE IF NOT EXISTS discord_bindings (
			user_id INTEGER PRIMARY KEY,
			discord_user_id TEXT UNIQUE NOT NULL,
			discord_username TEXT NOT NULL,
			discord_global_name TEXT NOT NULL DEFAULT '',
			discord_avatar TEXT NOT NULL DEFAULT '',
			discord_banner TEXT NOT NULL DEFAULT '',
			discord_accent_color INTEGER NOT NULL DEFAULT 0,
			discord_public_flags INTEGER NOT NULL DEFAULT 0,
			discord_deco_asset TEXT NOT NULL DEFAULT '',
			discord_clan_tag TEXT NOT NULL DEFAULT '',
			access_token_enc TEXT NOT NULL,
			refresh_token_enc TEXT NOT NULL,
			token_expires_at INTEGER NOT NULL,
			last_error TEXT NOT NULL DEFAULT '',
			bound_at TEXT NOT NULL,
			FOREIGN KEY(user_id) REFERENCES users(id) ON DELETE CASCADE
		);`,

		`CREATE TABLE IF NOT EXISTS oauth_states (
			state TEXT PRIMARY KEY,
			user_id INTEGER NOT NULL,
			slug TEXT NOT NULL,
			return_to TEXT NOT NULL,
			expires_at INTEGER NOT NULL,
			FOREIGN KEY(user_id) REFERENCES users(id) ON DELETE CASCADE
		);`,

		`CREATE TABLE IF NOT EXISTS user_images (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			user_id INTEGER NOT NULL,
			filename TEXT UNIQUE NOT NULL,
			orig_name TEXT NOT NULL DEFAULT '',
			width INTEGER NOT NULL DEFAULT 0,
			height INTEGER NOT NULL DEFAULT 0,
			size_bytes INTEGER NOT NULL DEFAULT 0,
			created_at TEXT NOT NULL,
			FOREIGN KEY(user_id) REFERENCES users(id) ON DELETE CASCADE
		);`,
		`CREATE INDEX IF NOT EXISTS idx_user_images_user_id ON user_images(user_id);`,

		`CREATE TABLE IF NOT EXISTS schedules (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			user_id INTEGER NOT NULL,
			name TEXT NOT NULL DEFAULT 'Schedule Rule',
			enabled INTEGER NOT NULL DEFAULT 1,
			days_of_week TEXT NOT NULL DEFAULT '0,1,2,3,4,5,6',
			trigger_time TEXT NOT NULL,
			timezone TEXT NOT NULL DEFAULT 'Asia/Taipei',
			action TEXT NOT NULL CHECK(action IN ('start_exclusive', 'start_slot', 'stop_slot', 'stop_all')),
			slot_index INTEGER NOT NULL DEFAULT 1 CHECK(slot_index BETWEEN 1 AND 4),
			last_run_key TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL,
			FOREIGN KEY(user_id) REFERENCES users(id) ON DELETE CASCADE
		);`,
		`CREATE INDEX IF NOT EXISTS idx_schedules_user_id ON schedules(user_id);`,

		`CREATE TABLE IF NOT EXISTS audit_logs (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			actor_user_id INTEGER NOT NULL DEFAULT 0,
			actor_username TEXT NOT NULL DEFAULT '',
			action TEXT NOT NULL,
			target TEXT NOT NULL DEFAULT '',
			detail TEXT NOT NULL DEFAULT '',
			ip TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL
		);`,
		`CREATE INDEX IF NOT EXISTS idx_audit_logs_created_at ON audit_logs(id DESC);`,
	}

	for _, q := range stmts {
		if _, err := s.DB.Exec(q); err != nil {
			return fmt.Errorf("database migration failed (%s): %w", q[:minInt(len(q), 60)], err)
		}
	}
	return s.ensureSchemaVersion()
}

// GetMeta 讀取 meta 鍵值表項目；若鍵值不存在回傳 sql.ErrNoRows。
func (s *Store) GetMeta(key string) (string, error) {
	var val string
	err := s.DB.QueryRow(`SELECT value FROM meta WHERE key = ?`, key).Scan(&val)
	return val, err
}

// SetMeta 原子寫入或更新 meta 鍵值表項目。
func (s *Store) SetMeta(key, value string) error {
	_, err := s.DB.Exec(`
		INSERT INTO meta (key, value) VALUES (?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`,
		key, value,
	)
	return err
}

// SchemaVersion 回傳目前資料庫紀錄的結構版本號（未標記時回傳 0）。
func (s *Store) SchemaVersion() (int, error) {
	raw, err := s.GetMeta("schema_version")
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	v, perr := strconv.Atoi(strings.TrimSpace(raw))
	if perr != nil || v < 0 {
		return 0, fmt.Errorf("invalid database schema_version: %q", raw)
	}
	return v, nil
}

// ensureSchemaVersion 驗證並執行遞增式資料庫無損遷移，同時防止跨不相容 Schema 降級造成損毀。
func (s *Store) ensureSchemaVersion() error {
	cur, err := s.SchemaVersion()
	if err != nil {
		return err
	}
	if cur == 0 {
		// 全新資料庫或由 v0.6.0 / v0.6.1 升級上來的既有資料庫：從 v1 起依序跑冪等遷移至最新版
		cur = 1
	}
	if cur > CurrentSchemaVersion {
		return fmt.Errorf("database schema version (v%d) is newer than supported (v%d); startup aborted to prevent corruption — upgrade DA-UI or restore a matching backup", cur, CurrentSchemaVersion)
	}
	for v := cur; v < CurrentSchemaVersion; v++ {
		if err := s.applyMigration(v); err != nil {
			return fmt.Errorf("database schema migration v%d -> v%d failed: %w", v, v+1, err)
		}
		if err := s.SetMeta("schema_version", strconv.Itoa(v+1)); err != nil {
			return err
		}
	}
	return s.SetMeta("schema_version", strconv.Itoa(CurrentSchemaVersion))
}

// ensureColumn 以 PRAGMA table_info 冪等補齊指定資料表缺少的欄位。
func (s *Store) ensureColumn(table, col, colDef string) error {
	rows, err := s.DB.Query(`PRAGMA table_info(` + table + `)`)
	if err != nil {
		return err
	}
	exists := false
	for rows.Next() {
		var cid int
		var name, ctype string
		var notnull, pk int
		var dflt sql.NullString
		if serr := rows.Scan(&cid, &name, &ctype, &notnull, &dflt, &pk); serr == nil && strings.EqualFold(name, col) {
			exists = true
		}
	}
	_ = rows.Close()
	if exists {
		return nil
	}
	_, err = s.DB.Exec(`ALTER TABLE ` + table + ` ADD COLUMN ` + col + ` ` + colDef)
	return err
}

// applyMigration 按版本遞增執行無損遷移（每個 case 皆具單步冪等性）。
func (s *Store) applyMigration(fromVersion int) error {
	switch fromVersion {
	case 1:
		// v1 -> v2 (v0.7.0): 為 discord_bindings 補齊真實名片外觀欄位（皆來自現有 /users/@me 回應）
		cols := [][2]string{
			{"discord_banner", "TEXT NOT NULL DEFAULT ''"},
			{"discord_accent_color", "INTEGER NOT NULL DEFAULT 0"},
			{"discord_public_flags", "INTEGER NOT NULL DEFAULT 0"},
			{"discord_deco_asset", "TEXT NOT NULL DEFAULT ''"},
			{"discord_clan_tag", "TEXT NOT NULL DEFAULT ''"},
		}
		for _, c := range cols {
			if err := s.ensureColumn("discord_bindings", c[0], c[1]); err != nil {
				return err
			}
		}
		return nil
	default:
		return nil
	}
}

// EnsureAdmin 確保系統存在管理員帳號；首次啟動若未提供帳密則自動生成隨機高強度憑證。
func (s *Store) EnsureAdmin(initUser, initPass string, forceReset bool) (username, plainPass string, createdOrReset bool, err error) {
	var existingID int64
	var existingUser string
	qerr := s.DB.QueryRow(`SELECT id, username FROM users WHERE role = 'admin' LIMIT 1`).Scan(&existingID, &existingUser)

	if errors.Is(qerr, sql.ErrNoRows) {
		username = strings.TrimSpace(initUser)
		if username == "" {
			suffix, rerr := crypto.RandomHex(3)
			if rerr != nil {
				return "", "", false, rerr
			}
			username = "adm_" + suffix
		}
		plainPass = strings.TrimSpace(initPass)
		if plainPass == "" {
			plainPass, err = crypto.RandomStrongPassword(20)
			if err != nil {
				return "", "", false, err
			}
		}
		pwHash, err := crypto.HashPassword(plainPass)
		if err != nil {
			return "", "", false, err
		}
		res, err := s.DB.Exec(`
			INSERT INTO users (username, password_hash, role, slug, is_active, token_version, allow_show_json, allow_manual_json, created_at)
			VALUES (?, ?, 'admin', 'admin-root', 1, 1, 1, 1, ?)`,
			username, pwHash, UTCNow(),
		)
		if err != nil {
			return "", "", false, err
		}
		uid, _ := res.LastInsertId()
		if err := s.EnsureUserSlots(uid, username); err != nil {
			return "", "", false, err
		}
		return username, plainPass, true, nil
	}
	if qerr != nil {
		return "", "", false, qerr
	}

	if forceReset {
		username = strings.TrimSpace(initUser)
		if username == "" {
			username = existingUser
		}
		plainPass = strings.TrimSpace(initPass)
		if plainPass == "" {
			plainPass, err = crypto.RandomStrongPassword(20)
			if err != nil {
				return "", "", false, err
			}
		}
		pwHash, err := crypto.HashPassword(plainPass)
		if err != nil {
			return "", "", false, err
		}
		// 強制重置密碼時同步遞增 token_version 並關閉 2FA，方便緊急救援
		_, err = s.DB.Exec(`
			UPDATE users
			SET username = ?, password_hash = ?, is_active = 1, token_version = token_version + 1,
			    totp_enabled = 0, totp_secret_enc = ''
			WHERE id = ?`,
			username, pwHash, existingID,
		)
		if err != nil {
			return "", "", false, err
		}
		_ = s.EnsureUserSlots(existingID, username)
		return username, plainPass, true, nil
	}

	_ = s.EnsureUserSlots(existingID, existingUser)
	return existingUser, "", false, nil
}

// EnsureUserSlots 確保指定用戶擁有完整的 1..4 號預設檔。
func (s *Store) EnsureUserSlots(userID int64, username string) error {
	now := UTCNow()
	for slot := 1; slot <= TotalPresetSlots; slot++ {
		title := fmt.Sprintf("Preset Activity #%d", slot)
		if slot == 1 {
			title = fmt.Sprintf("%s's Activity", username)
		}
		_, err := s.DB.Exec(`
			INSERT OR IGNORE INTO user_instances (user_id, slot_index, profile_name, display_title, updated_at)
			VALUES (?, ?, ?, ?, ?)`,
			userID, slot, fmt.Sprintf("Preset #%d", slot), title, now,
		)
		if err != nil {
			return err
		}
	}
	return nil
}

// GetUserByID 供認證中間件驗證帳號狀態與 token_version。
func (s *Store) GetUserByID(id int64) (*User, error) {
	return s.scanUser(s.DB.QueryRow(`
		SELECT id, username, password_hash, role, slug, is_active, token_version,
		       allow_show_json, allow_manual_json, totp_secret_enc, totp_enabled,
		       webhook_key_hash, webhook_key_prefix, webhook_enabled, created_at
		FROM users WHERE id = ?`, id))
}

func (s *Store) GetUserByUsername(username string) (*User, error) {
	return s.scanUser(s.DB.QueryRow(`
		SELECT id, username, password_hash, role, slug, is_active, token_version,
		       allow_show_json, allow_manual_json, totp_secret_enc, totp_enabled,
		       webhook_key_hash, webhook_key_prefix, webhook_enabled, created_at
		FROM users WHERE username = ?`, username))
}

func (s *Store) GetUserBySlug(slug string) (*User, error) {
	return s.scanUser(s.DB.QueryRow(`
		SELECT id, username, password_hash, role, slug, is_active, token_version,
		       allow_show_json, allow_manual_json, totp_secret_enc, totp_enabled,
		       webhook_key_hash, webhook_key_prefix, webhook_enabled, created_at
		FROM users WHERE slug = ?`, slug))
}

// GetUserByDiscordID 供方案 B（內嵌活動）以 Discord 官方 User ID 免密識別綁定用戶。
func (s *Store) GetUserByDiscordID(discordUID string) (*User, error) {
	return s.scanUser(s.DB.QueryRow(`
		SELECT u.id, u.username, u.password_hash, u.role, u.slug, u.is_active, u.token_version,
		       u.allow_show_json, u.allow_manual_json, u.totp_secret_enc, u.totp_enabled,
		       u.webhook_key_hash, u.webhook_key_prefix, u.webhook_enabled, u.created_at
		FROM users u
		JOIN discord_bindings b ON u.id = b.user_id
		WHERE b.discord_user_id = ? AND u.is_active = 1
		LIMIT 1`, discordUID))
}

// GetUserByWebhookHash 供個人 Webhook API Key 驗證使用。
func (s *Store) GetUserByWebhookHash(keyHash string) (*User, error) {
	return s.scanUser(s.DB.QueryRow(`
		SELECT id, username, password_hash, role, slug, is_active, token_version,
		       allow_show_json, allow_manual_json, totp_secret_enc, totp_enabled,
		       webhook_key_hash, webhook_key_prefix, webhook_enabled, created_at
		FROM users
		WHERE webhook_key_hash = ? AND webhook_enabled = 1 AND is_active = 1
		LIMIT 1`, keyHash))
}

// BumpTokenVersion 立即作廢該帳號所有已簽發的網頁 Cookie 與方案 B JWT。
func (s *Store) BumpTokenVersion(userID int64) error {
	_, err := s.DB.Exec(`UPDATE users SET token_version = token_version + 1 WHERE id = ?`, userID)
	return err
}

// LogAudit 寫入管理員與系統安全稽核紀錄（自動保留最新 5000 筆）。
func (s *Store) LogAudit(actorID int64, actorUser, action, target, detail, ip string) {
	if runes := []rune(detail); len(runes) > 500 {
		detail = string(runes[:500])
	}
	_, _ = s.DB.Exec(`
		INSERT INTO audit_logs (actor_user_id, actor_username, action, target, detail, ip, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)`,
		actorID, actorUser, action, target, detail, ip, UTCNow(),
	)
	_, _ = s.DB.Exec(`
		DELETE FROM audit_logs
		WHERE id NOT IN (SELECT id FROM audit_logs ORDER BY id DESC LIMIT 5000)`)
}

// ListAuditLogs 讀取最新稽核日誌供大後臺檢視。
func (s *Store) ListAuditLogs(limit int) ([]AuditLog, error) {
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	rows, err := s.DB.Query(`
		SELECT id, actor_user_id, actor_username, action, target, detail, ip, created_at
		FROM audit_logs ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]AuditLog, 0, limit)
	for rows.Next() {
		var l AuditLog
		if err := rows.Scan(&l.ID, &l.ActorUserID, &l.ActorUsername, &l.Action, &l.Target, &l.Detail, &l.IP, &l.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

func (s *Store) scanUser(row *sql.Row) (*User, error) {
	var u User
	var isActive, showJSON, manualJSON, totpOn, whOn int
	err := row.Scan(
		&u.ID, &u.Username, &u.PasswordHash, &u.Role, &u.Slug,
		&isActive, &u.TokenVersion, &showJSON, &manualJSON,
		&u.TOTPSecretEnc, &totpOn,
		&u.WebhookKeyHash, &u.WebhookKeyPrefix, &whOn, &u.CreatedAt,
	)
	if err != nil {
		return nil, err
	}
	u.IsActive = isActive != 0
	u.AllowShowJSON = showJSON != 0
	u.AllowManualJSON = manualJSON != 0
	u.TOTPEnabled = totpOn != 0
	u.WebhookEnabled = whOn != 0
	return &u, nil
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

