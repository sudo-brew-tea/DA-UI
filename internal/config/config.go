// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 DA-UI Contributors

package config

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
)

// AppVersion 可透過建置階段 -ldflags 覆寫。
var AppVersion = "DA-UI 0.7.2 (2026-12-07)"

const (
	DefaultOAuthScope  = "openid sdk.social_layer_presence"
	TotalPresetSlots   = 4
	MaxRootConfigBytes = 64 * 1024
)

var reservedAdminPaths = map[string]struct{}{
	"":         {},
	"/":        {},
	"/app":     {},
	"/u":       {},
	"/api":     {},
	"/assets":  {},
	"/activity": {},
	"/webhook": {},
}

// EnvConfig 存放啟動階段由環境變數載入的執行期設定。
type EnvConfig struct {
	Domain          string
	ListenHost      string
	ListenPort      string
	AdminPath       string
	DataDir         string
	UploadDir       string
	PortalFile      string
	WebDir          string
	MasterKeyEnv    string
	InitAdminUser   string
	InitAdminPass   string
	ForceResetAdmin bool
	TrustProxy      bool
	CookieSecure    string // "auto" | "true" | "false"
}

type SiteConfig struct {
	PublicAppTitle  string `json:"public_app_title"`
	PublicAppNotice string `json:"public_app_notice"`
	DefaultPNG      string `json:"default_png"`
}

type DiscordConfig struct {
	RuleAWebLinking       bool   `json:"rule_a_web_linking"`
	RuleBEmbeddedActivity bool   `json:"rule_b_embedded_activity"`
	ClientID              string `json:"client_id"`
	ClientSecret          string `json:"client_secret"`
	RedirectURI           string `json:"redirect_uri"`
	EntrypointURL         string `json:"entrypoint_url"`
	OAuthScope            string `json:"oauth_scope"`
	KeepaliveIntervalSec  int    `json:"keepalive_interval_sec"`
}

type LimitsConfig struct {
	MaxTextLen          int `json:"max_text_len"`
	MaxImageMB          int `json:"max_image_mb"`
	MaxInstancesPerUser int `json:"max_instances_per_user"`
	MaxActiveInstances  int `json:"max_active_instances"`
}

type SystemConfig struct {
	AdminPath string `json:"admin_path"`
}

// RootConfig 對應 /app/data/root_config.json（僅管理員大後臺可存取）。
type RootConfig struct {
	Project         string        `json:"project"`
	Version         string        `json:"version"`
	Site            SiteConfig    `json:"site"`
	DiscordReserved DiscordConfig `json:"discord_reserved"`
	Limits          LimitsConfig  `json:"limits"`
	System          SystemConfig  `json:"system"`
}

// Manager 提供並發安全的設定管理、原子寫入與備份回滾能力。
type Manager struct {
	Env        EnvConfig
	RootPath   string
	BackupPath string
	mu         sync.RWMutex
	root       RootConfig
}

func envOrDefault(key, def string) string {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return def
	}
	return v
}

func envBool(key string, def bool) bool {
	v := strings.TrimSpace(strings.ToLower(os.Getenv(key)))
	if v == "" {
		return def
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		return def
	}
	return b
}

func randomHex(nBytes int) (string, error) {
	b := make([]byte, nBytes)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// NormalizeAdminPath 驗證並標準化大後臺隱藏路徑。
func NormalizeAdminPath(p string) (string, error) {
	p = strings.TrimSpace(p)
	if p == "" {
		return "", nil
	}
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	p = strings.TrimRight(p, "/")
	if _, bad := reservedAdminPaths[strings.ToLower(p)]; bad {
		return "", fmt.Errorf("ADMIN_PATH cannot be a reserved system path: %s", p)
	}
	if strings.Contains(p, "..") || strings.ContainsAny(p, " \t\r\n?#") {
		return "", errors.New("ADMIN_PATH contains invalid characters")
	}
	return p, nil
}

// Load 初始化執行期環境、建立必要目錄、載入或生成 root_config.json 與預設門戶頁。
func Load() (*Manager, error) {
	dataDir := envOrDefault("DAUI_DATA_DIR", "/app/data")
	uploadDir := envOrDefault("DAUI_UPLOAD_DIR", "/app/uploads")
	portalFile := envOrDefault("DAUI_PORTAL_FILE", "/app/portal/index.html")
	webDir := envOrDefault("DAUI_WEB_DIR", "/app/web")

	envAdminPath, err := NormalizeAdminPath(os.Getenv("DAUI_ADMIN_PATH"))
	if err != nil {
		return nil, err
	}

	env := EnvConfig{
		Domain:          envOrDefault("DAUI_DOMAIN", "da.example.com"),
		ListenHost:      envOrDefault("DAUI_LISTEN_HOST", "0.0.0.0"),
		ListenPort:      envOrDefault("DAUI_LISTEN_PORT", "20960"),
		AdminPath:       envAdminPath,
		DataDir:         dataDir,
		UploadDir:       uploadDir,
		PortalFile:      portalFile,
		WebDir:          webDir,
		MasterKeyEnv:    strings.TrimSpace(os.Getenv("DAUI_MASTER_KEY")),
		InitAdminUser:   strings.TrimSpace(os.Getenv("DAUI_ADMIN_USER")),
		InitAdminPass:   strings.TrimSpace(os.Getenv("DAUI_ADMIN_PASS")),
		ForceResetAdmin: envBool("DAUI_FORCE_RESET_ADMIN", false),
		TrustProxy:      envBool("DAUI_TRUST_PROXY", true),
		CookieSecure:    strings.ToLower(envOrDefault("DAUI_COOKIE_SECURE", "auto")),
	}

	for _, dir := range []string{env.DataDir, env.UploadDir, filepath.Dir(env.PortalFile)} {
		if err := os.MkdirAll(dir, 0o750); err != nil {
			return nil, fmt.Errorf("failed to create directory (%s): %w", dir, err)
		}
	}

	m := &Manager{
		Env:        env,
		RootPath:   filepath.Join(env.DataDir, "root_config.json"),
		BackupPath: filepath.Join(env.DataDir, "root_config.json.bak"),
	}

	if err := m.loadOrCreateRootConfig(); err != nil {
		return nil, err
	}
	if err := m.EnsureDefaultPortal(); err != nil {
		return nil, err
	}
	return m, nil
}

func (m *Manager) defaultRootConfig(adminPath string) RootConfig {
	return RootConfig{
		Project: "DA-UI",
		Version: AppVersion,
		Site: SiteConfig{
			PublicAppTitle:  "DA-UI Public Binding",
			PublicAppNotice: "Securely link and manage custom Discord Rich Presence via Discord Social SDK (Rule A).",
			DefaultPNG:      "",
		},
		DiscordReserved: DiscordConfig{
			RuleAWebLinking:       false,
			RuleBEmbeddedActivity: false,
			ClientID:              "",
			ClientSecret:          "",
			RedirectURI:           fmt.Sprintf("https://%s/app/callback", m.Env.Domain),
			EntrypointURL:         fmt.Sprintf("https://%s/app", m.Env.Domain),
			OAuthScope:            DefaultOAuthScope,
			KeepaliveIntervalSec:  120,
		},
		Limits: LimitsConfig{
			MaxTextLen:          128,
			MaxImageMB:          4,
			MaxInstancesPerUser: TotalPresetSlots,
			MaxActiveInstances:  2,
		},
		System: SystemConfig{
			AdminPath: adminPath,
		},
	}
}

func (m *Manager) normalizeRootConfig(cfg *RootConfig) {
	if strings.TrimSpace(cfg.Project) == "" {
		cfg.Project = "DA-UI"
	}
	cfg.Version = AppVersion
	if strings.TrimSpace(cfg.DiscordReserved.OAuthScope) == "" {
		cfg.DiscordReserved.OAuthScope = DefaultOAuthScope
	}
	if strings.TrimSpace(cfg.DiscordReserved.RedirectURI) == "" {
		cfg.DiscordReserved.RedirectURI = fmt.Sprintf("https://%s/app/callback", m.Env.Domain)
	}
	if strings.TrimSpace(cfg.DiscordReserved.EntrypointURL) == "" {
		cfg.DiscordReserved.EntrypointURL = fmt.Sprintf("https://%s/app", m.Env.Domain)
	}
	cfg.DiscordReserved.KeepaliveIntervalSec = clampInt(cfg.DiscordReserved.KeepaliveIntervalSec, 30, 600, 120)
	cfg.Limits.MaxTextLen = clampInt(cfg.Limits.MaxTextLen, 32, 128, 128)
	cfg.Limits.MaxImageMB = clampInt(cfg.Limits.MaxImageMB, 1, 10, 4)
	cfg.Limits.MaxInstancesPerUser = TotalPresetSlots
	cfg.Limits.MaxActiveInstances = clampInt(cfg.Limits.MaxActiveInstances, 1, TotalPresetSlots, 2)
}

func (m *Manager) loadOrCreateRootConfig() error {
	m.mu.Lock()
	defer m.mu.Unlock()

	raw, err := os.ReadFile(m.RootPath)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("failed to read root_config.json: %w", err)
		}
		adminPath := m.Env.AdminPath
		if adminPath == "" {
			suffix, rerr := randomHex(8)
			if rerr != nil {
				return rerr
			}
			adminPath = "/da-" + suffix
		}
		cfg := m.defaultRootConfig(adminPath)
		m.Env.AdminPath = adminPath
		m.root = cfg
		return m.writeRootLocked(cfg, false)
	}

	var cfg RootConfig
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return fmt.Errorf("failed to parse root_config.json: %w", err)
	}
	m.normalizeRootConfig(&cfg)

	// 優先沿用 root_config.json 內已持久化的 system.admin_path；僅當為空或無效時才以 DAUI_ADMIN_PATH 或隨機路徑初始化
	if norm, nerr := NormalizeAdminPath(cfg.System.AdminPath); nerr == nil && norm != "" {
		cfg.System.AdminPath = norm
		m.Env.AdminPath = norm
	} else if m.Env.AdminPath != "" {
		cfg.System.AdminPath = m.Env.AdminPath
	} else {
		suffix, rerr := randomHex(8)
		if rerr != nil {
			return rerr
		}
		cfg.System.AdminPath = "/da-" + suffix
		m.Env.AdminPath = cfg.System.AdminPath
	}

	m.root = cfg
	return m.writeRootLocked(cfg, false)
}

func (m *Manager) writeRootLocked(cfg RootConfig, createBackup bool) error {
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')

	tmpPath := m.RootPath + ".tmp"
	if err := os.WriteFile(tmpPath, data, 0o600); err != nil {
		return err
	}
	if createBackup {
		if oldRaw, err := os.ReadFile(m.RootPath); err == nil {
			_ = os.WriteFile(m.BackupPath, oldRaw, 0o600)
		}
	}
	if err := os.Rename(tmpPath, m.RootPath); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	_ = os.Chmod(m.RootPath, 0o600)
	return nil
}

// Get 傳回目前 RootConfig 的唯讀複本。
func (m *Manager) Get() RootConfig {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.root
}

// AdminPath 傳回生效的管理員大後臺隱藏路徑。
func (m *Manager) AdminPath() string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.root.System.AdminPath
}

// Update 提供原子化修改 RootConfig 的回呼介面（會自動備份 .bak）。
func (m *Manager) Update(fn func(*RootConfig) error) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	cp := m.root
	if err := fn(&cp); err != nil {
		return err
	}
	m.normalizeRootConfig(&cp)
	if err := m.writeRootLocked(cp, true); err != nil {
		return err
	}
	m.root = cp
	return nil
}

// ReadRaw 讀取磁碟上的原始 JSON 字串與是否有備份檔。
func (m *Manager) ReadRaw() (content string, hasBackup bool, err error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	raw, err := os.ReadFile(m.RootPath)
	if err != nil {
		return "", false, err
	}
	_, bakErr := os.Stat(m.BackupPath)
	return string(raw), bakErr == nil, nil
}

// SaveRawJSON 校驗管理員手動提交的 JSON 並原子寫入。
func (m *Manager) SaveRawJSON(raw string) error {
	if len(raw) > MaxRootConfigBytes {
		return errors.New("root config exceeds 64 KB limit")
	}
	if strings.ContainsRune(raw, '\x00') {
		return errors.New("root config must not contain NUL characters")
	}
	var generic map[string]any
	if err := json.Unmarshal([]byte(raw), &generic); err != nil {
		return fmt.Errorf("invalid JSON syntax: %w", err)
	}
	for _, reqKey := range []string{"project", "site", "discord_reserved", "limits"} {
		if _, ok := generic[reqKey]; !ok {
			return fmt.Errorf("missing required root field: %s", reqKey)
		}
	}

	var parsed RootConfig
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
		return fmt.Errorf("invalid root config structure: %w", err)
	}
	m.mu.Lock()
	defer m.mu.Unlock()

	if parsed.System.AdminPath == "" {
		parsed.System.AdminPath = m.root.System.AdminPath
	} else {
		norm, err := NormalizeAdminPath(parsed.System.AdminPath)
		if err != nil {
			return err
		}
		parsed.System.AdminPath = norm
	}
	m.normalizeRootConfig(&parsed)
	if err := m.writeRootLocked(parsed, true); err != nil {
		return err
	}
	m.root = parsed
	return nil
}

// Rollback 從 .bak 還原上一版根設定檔。
func (m *Manager) Rollback() (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	bakRaw, err := os.ReadFile(m.BackupPath)
	if err != nil {
		return "", errors.New("no backup file available to roll back")
	}
	var parsed RootConfig
	if err := json.Unmarshal(bakRaw, &parsed); err != nil {
		return "", fmt.Errorf("backup file is corrupted: %w", err)
	}
	m.normalizeRootConfig(&parsed)
	if err := m.writeRootLocked(parsed, false); err != nil {
		return "", err
	}
	m.root = parsed
	curRaw, _ := os.ReadFile(m.RootPath)
	return string(curRaw), nil
}

// EnsureDefaultPortal 僅在偽裝門戶檔不存在時建立預設英文免責聲明。
func (m *Manager) EnsureDefaultPortal() error {
	if _, err := os.Stat(m.Env.PortalFile); err == nil {
		return nil
	}
	defaultHTML := `<!DOCTYPE html>
<html lang="en">
<head>
  <meta charset="UTF-8">
  <meta name="viewport" content="width=device-width, initial-scale=1.0">
  <title>Disclaimer</title>
</head>
<body>
  <h1>Disclaimer</h1>
  <p>This website is provided for general informational and personal technical testing purposes only. No warranties of any kind are expressed or implied. All third-party trademarks and service names belong to their respective owners.</p>
</body>
</html>
`
	return os.WriteFile(m.Env.PortalFile, []byte(defaultHTML), 0o644)
}

func clampInt(val, lo, hi, def int) int {
	if val == 0 {
		return def
	}
	if val < lo {
		return lo
	}
	if val > hi {
		return hi
	}
	return val
}

