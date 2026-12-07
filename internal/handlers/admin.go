// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 DA-UI Contributors

package handlers

import (
	"archive/zip"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/sudo-brew-tea/DA-UI/internal/config"
	"github.com/sudo-brew-tea/DA-UI/internal/crypto"
	"github.com/sudo-brew-tea/DA-UI/internal/db"
	"github.com/sudo-brew-tea/DA-UI/internal/middleware"
	"github.com/sudo-brew-tea/DA-UI/internal/services"
)

func (a *App) registerAdminRoutes(mux *http.ServeMux) {
	req := a.Guard.RequireAdmin

	mux.HandleFunc("GET /api/admin/stats", req(a.handleAdminStats))
	mux.HandleFunc("GET /api/admin/audit-logs", req(a.handleAdminAuditLogs))

	mux.HandleFunc("GET /api/admin/users", req(a.handleAdminListUsers))
	mux.HandleFunc("POST /api/admin/users", req(a.handleAdminCreateUser))
	mux.HandleFunc("PATCH /api/admin/users/{id}", req(a.handleAdminPatchUser))
	mux.HandleFunc("DELETE /api/admin/users/{id}", req(a.handleAdminDeleteUser))
	mux.HandleFunc("POST /api/admin/users/{id}/stop-presence", req(a.handleAdminForceStop))

	mux.HandleFunc("GET /api/admin/discord-config", req(a.handleAdminGetDiscordConfig))
	mux.HandleFunc("PUT /api/admin/discord-config", req(a.handleAdminSaveDiscordConfig))

	mux.HandleFunc("GET /api/admin/root-config", req(a.handleAdminGetRootConfig))
	mux.HandleFunc("PUT /api/admin/root-config", req(a.handleAdminSaveRootConfig))
	mux.HandleFunc("POST /api/admin/root-config/rollback", req(a.handleAdminRollbackRootConfig))

	mux.HandleFunc("POST /api/admin/upload/image", a.Guard.LimitByIP("admin_upload", 20, time.Minute, req(a.handleAdminUploadImage)))

	mux.HandleFunc("GET /api/admin/portal", req(a.handleAdminGetPortal))
	mux.HandleFunc("PUT /api/admin/portal", req(a.handleAdminSavePortal))
	mux.HandleFunc("POST /api/admin/portal/reset", req(a.handleAdminResetPortal))

	mux.HandleFunc("GET /api/admin/2fa/status", req(a.handleAdmin2FAStatus))
	mux.HandleFunc("POST /api/admin/2fa/setup", req(a.handleAdmin2FASetup))
	mux.HandleFunc("POST /api/admin/2fa/verify", req(a.handleAdmin2FAVerify))
	mux.HandleFunc("POST /api/admin/2fa/disable", req(a.handleAdmin2FADisable))

	mux.HandleFunc("GET /api/admin/backup/export", req(a.handleAdminBackupExport))
}

func (a *App) handleAdminStats(w http.ResponseWriter, r *http.Request) {
	var totalUsers, boundUsers, activeInstances, totalImages, totalSchedules int
	_ = a.Store.DB.QueryRow(`SELECT COUNT(*) FROM users`).Scan(&totalUsers)
	_ = a.Store.DB.QueryRow(`SELECT COUNT(*) FROM discord_bindings`).Scan(&boundUsers)
	_ = a.Store.DB.QueryRow(`SELECT COUNT(*) FROM user_instances WHERE keepalive_active = 1`).Scan(&activeInstances)
	_ = a.Store.DB.QueryRow(`SELECT COUNT(*) FROM user_images`).Scan(&totalImages)
	_ = a.Store.DB.QueryRow(`SELECT COUNT(*) FROM schedules WHERE enabled = 1`).Scan(&totalSchedules)

	cfg := a.Cfg.Get()
	admin := middleware.GetUser(r.Context())
	totpOn := admin != nil && admin.TOTPEnabled
	schemaVer, _ := a.Store.SchemaVersion()
	defPNGURL := ""
	if cfg.Site.DefaultPNG != "" {
		defPNGURL = "/assets/png/" + cfg.Site.DefaultPNG
	}
	middleware.WriteJSON(w, http.StatusOK, map[string]any{
		"version":             config.AppVersion,
		"schema_version":      schemaVer,
		"domain":              a.Cfg.Env.Domain,
		"admin_path":          a.Cfg.AdminPath(),
		"portal_file":         a.Cfg.Env.PortalFile,
		"master_key_src":      a.Crypto.KeySource,
		"uptime_sec":          int64(time.Since(a.StartedAt).Seconds()),
		"total_users":         totalUsers,
		"bound_users":         boundUsers,
		"active_instances":    activeInstances,
		"total_images":        totalImages,
		"active_schedules":    totalSchedules,
		"rule_a_enabled":      cfg.DiscordReserved.RuleAWebLinking,
		"rule_b_enabled":      cfg.DiscordReserved.RuleBEmbeddedActivity,
		"discord_creds_ready": cfg.DiscordReserved.ClientID != "" && cfg.DiscordReserved.ClientSecret != "",
		"totp_enabled":        totpOn,
		"default_png":         cfg.Site.DefaultPNG,
		"default_png_url":     defPNGURL,
	})
}

func (a *App) handleAdminAuditLogs(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	logs, err := a.Store.ListAuditLogs(limit)
	if err != nil {
		a.handleServiceErr(w, err)
		return
	}
	middleware.WriteJSON(w, http.StatusOK, map[string]any{"logs": logs})
}

func (a *App) handleAdminListUsers(w http.ResponseWriter, r *http.Request) {
	rows, err := a.Store.DB.Query(`
		SELECT u.id, u.username, u.role, u.slug, u.is_active,
		       u.allow_show_json, u.allow_manual_json, u.totp_enabled, u.webhook_enabled, u.created_at,
		       COALESCE(b.discord_username, ''), COALESCE(b.discord_user_id, ''),
		       (SELECT COUNT(*) FROM user_instances i WHERE i.user_id = u.id AND i.keepalive_active = 1),
		       COALESCE((SELECT GROUP_CONCAT(i.display_title || ' [' || i.platform || ']', ' / ')
		                 FROM user_instances i WHERE i.user_id = u.id AND i.keepalive_active = 1), ''),
		       COALESCE((SELECT i.display_title || ' [' || i.platform || ']'
		                 FROM user_instances i WHERE i.user_id = u.id AND i.slot_index = 1 LIMIT 1), ''),
		       COALESCE((SELECT i.last_error FROM user_instances i
		                 WHERE i.user_id = u.id AND i.last_error != ''
		                 ORDER BY i.last_push_epoch DESC LIMIT 1), '')
		FROM users u
		LEFT JOIN discord_bindings b ON u.id = b.user_id
		ORDER BY u.id ASC`)
	if err != nil {
		a.handleServiceErr(w, err)
		return
	}
	defer rows.Close()

	type rowItem struct {
		ID              int64  `json:"id"`
		Username        string `json:"username"`
		Role            string `json:"role"`
		Slug            string `json:"slug"`
		IsActive        bool   `json:"is_active"`
		AllowShowJSON   bool   `json:"allow_show_json"`
		AllowManualJSON bool   `json:"allow_manual_json"`
		TOTPEnabled     bool   `json:"totp_enabled"`
		WebhookEnabled  bool   `json:"webhook_enabled"`
		CreatedAt       string `json:"created_at"`
		DiscordUsername string `json:"discord_username"`
		DiscordUserID   string `json:"discord_user_id"`
		ActiveCount     int    `json:"active_count"`
		ActiveTitles    string `json:"active_titles"`
		Slot1Title      string `json:"slot1_title"`
		LastError       string `json:"last_error"`
	}

	list := make([]rowItem, 0, 16)
	for rows.Next() {
		var it rowItem
		var active, showJ, manJ, totp, wh int
		if err := rows.Scan(
			&it.ID, &it.Username, &it.Role, &it.Slug, &active,
			&showJ, &manJ, &totp, &wh, &it.CreatedAt,
			&it.DiscordUsername, &it.DiscordUserID,
			&it.ActiveCount, &it.ActiveTitles, &it.Slot1Title, &it.LastError,
		); err != nil {
			a.handleServiceErr(w, err)
			return
		}
		it.IsActive = active != 0
		it.AllowShowJSON = showJ != 0
		it.AllowManualJSON = manJ != 0
		it.TOTPEnabled = totp != 0
		it.WebhookEnabled = wh != 0
		list = append(list, it)
	}

	middleware.WriteJSON(w, http.StatusOK, map[string]any{
		"domain":               a.Cfg.Env.Domain,
		"max_active_instances": a.Cfg.Get().Limits.MaxActiveInstances,
		"users":                list,
	})
}

type createUserReq struct {
	Username        string `json:"username"`
	Password        string `json:"password"`
	Slug            string `json:"slug"`
	AllowShowJSON   bool   `json:"allow_show_json"`
	AllowManualJSON bool   `json:"allow_manual_json"`
}

func (a *App) handleAdminCreateUser(w http.ResponseWriter, r *http.Request) {
	var req createUserReq
	if !decodeStrictJSON(w, r, &req) {
		return
	}
	username, err := cleanStrictText(req.Username, 32, "username", false)
	if err != nil || !userNameRe.MatchString(username) {
		middleware.WriteError(w, http.StatusBadRequest, "Username must be 3-32 characters using letters, numbers, _, ., or -")
		return
	}
	password, err := cleanStrictText(req.Password, 128, "password", false)
	if err != nil || len([]rune(password)) < 6 {
		middleware.WriteError(w, http.StatusBadRequest, "Password must be at least 6 characters")
		return
	}

	slug := strings.ToLower(strings.TrimSpace(req.Slug))
	if slug == "" {
		h, rerr := crypto.RandomHex(4)
		if rerr != nil {
			a.handleServiceErr(w, rerr)
			return
		}
		slug = "u-" + h
	} else if !slugRe.MatchString(slug) {
		middleware.WriteError(w, http.StatusBadRequest, "Subpanel slug must be 3-30 lowercase alphanumeric characters with - or _")
		return
	}

	pwHash, err := crypto.HashPassword(password)
	if err != nil {
		a.handleServiceErr(w, err)
		return
	}

	res, err := a.Store.DB.Exec(`
		INSERT INTO users (username, password_hash, role, slug, is_active, token_version, allow_show_json, allow_manual_json, created_at)
		VALUES (?, ?, 'user', ?, 1, 1, ?, ?, ?)`,
		username, pwHash, slug, boolToInt(req.AllowShowJSON), boolToInt(req.AllowManualJSON), db.UTCNow(),
	)
	if err != nil {
		middleware.WriteError(w, http.StatusConflict, "Username or subpanel slug already exists")
		return
	}
	uid, _ := res.LastInsertId()
	_ = a.Store.EnsureUserSlots(uid, username)

	admin := middleware.GetUser(r.Context())
	a.Store.LogAudit(admin.ID, admin.Username, "user.create", username, "slug="+slug, a.clientIP(r))

	middleware.WriteJSON(w, http.StatusCreated, map[string]any{
		"status":       "created",
		"id":           uid,
		"username":     username,
		"slug":         slug,
		"subpanel_url": fmt.Sprintf("https://%s/u/%s", a.Cfg.Env.Domain, slug),
		"public_link":  fmt.Sprintf("https://%s/app?u=%s", a.Cfg.Env.Domain, slug),
	})
}

type patchUserReq struct {
	IsActive        *bool   `json:"is_active"`
	Password        *string `json:"password"`
	AllowShowJSON   *bool   `json:"allow_show_json"`
	AllowManualJSON *bool   `json:"allow_manual_json"`
	Reset2FA        *bool   `json:"reset_2fa"`
}

func (a *App) handleAdminPatchUser(w http.ResponseWriter, r *http.Request) {
	uid, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || uid <= 0 {
		middleware.WriteError(w, http.StatusBadRequest, "Invalid user ID")
		return
	}
	var req patchUserReq
	if !decodeStrictJSON(w, r, &req) {
		return
	}
	target, err := a.Store.GetUserByID(uid)
	if err != nil {
		middleware.WriteError(w, http.StatusNotFound, "User not found")
		return
	}

	var changes []string
	bumpTok := false
	deactivated := false

	if req.IsActive != nil {
		if target.Role == "admin" && !*req.IsActive {
			middleware.WriteError(w, http.StatusBadRequest, "Cannot disable administrator account")
			return
		}
		_, err = a.Store.DB.Exec(`UPDATE users SET is_active = ? WHERE id = ?`, boolToInt(*req.IsActive), uid)
		if err != nil {
			a.handleServiceErr(w, err)
			return
		}
		changes = append(changes, fmt.Sprintf("is_active=%v", *req.IsActive))
		if !*req.IsActive {
			bumpTok = true
			deactivated = true
		}
	}

	if req.AllowShowJSON != nil {
		if _, err := a.Store.DB.Exec(`UPDATE users SET allow_show_json = ? WHERE id = ?`, boolToInt(*req.AllowShowJSON), uid); err != nil {
			a.handleServiceErr(w, err)
			return
		}
		changes = append(changes, fmt.Sprintf("allow_show_json=%v", *req.AllowShowJSON))
	}

	if req.AllowManualJSON != nil {
		if _, err := a.Store.DB.Exec(`UPDATE users SET allow_manual_json = ? WHERE id = ?`, boolToInt(*req.AllowManualJSON), uid); err != nil {
			a.handleServiceErr(w, err)
			return
		}
		if !*req.AllowManualJSON {
			_, _ = a.Store.DB.Exec(`UPDATE user_instances SET manual_mode = 0 WHERE user_id = ?`, uid)
		}
		changes = append(changes, fmt.Sprintf("allow_manual_json=%v", *req.AllowManualJSON))
	}

	if req.Password != nil && strings.TrimSpace(*req.Password) != "" {
		pw, perr := cleanStrictText(*req.Password, 128, "password", false)
		if perr != nil || len([]rune(pw)) < 6 {
			middleware.WriteError(w, http.StatusBadRequest, "New password must be at least 6 characters")
			return
		}
		pwHash, herr := crypto.HashPassword(pw)
		if herr != nil {
			a.handleServiceErr(w, herr)
			return
		}
		_, err = a.Store.DB.Exec(`UPDATE users SET password_hash = ? WHERE id = ?`, pwHash, uid)
		if err != nil {
			a.handleServiceErr(w, err)
			return
		}
		bumpTok = true
		changes = append(changes, "password=updated")
	}

	if req.Reset2FA != nil && *req.Reset2FA {
		if _, rerr := a.Store.DB.Exec(`UPDATE users SET totp_enabled = 0, totp_secret_enc = '' WHERE id = ?`, uid); rerr != nil {
			a.handleServiceErr(w, rerr)
			return
		}
		bumpTok = true
		changes = append(changes, "totp=reset")
	}

	if bumpTok {
		_ = a.Store.BumpTokenVersion(uid)
	}
	if deactivated {
		_ = a.Discord.StopAllInstances(r.Context(), uid, true)
	}

	admin := middleware.GetUser(r.Context())
	// 若管理員改自己的密碼，立即重新簽發新 Cookie 以免自己瞬間被踢下線
	if bumpTok && target.ID == admin.ID {
		if refreshed, rerr := a.Store.GetUserByID(admin.ID); rerr == nil {
			if tok, serr := a.Crypto.SignToken(refreshed.ID, refreshed.Role, refreshed.TokenVersion, "web", WebSessionTTL); serr == nil {
				a.setSessionCookie(w, r, tok)
			}
		}
	}

	a.Store.LogAudit(admin.ID, admin.Username, "user.update", target.Username, strings.Join(changes, ", "), a.clientIP(r))
	middleware.WriteJSON(w, http.StatusOK, map[string]string{"status": "updated"})
}

func (a *App) handleAdminDeleteUser(w http.ResponseWriter, r *http.Request) {
	uid, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || uid <= 0 {
		middleware.WriteError(w, http.StatusBadRequest, "Invalid user ID")
		return
	}
	target, err := a.Store.GetUserByID(uid)
	if err != nil {
		middleware.WriteError(w, http.StatusNotFound, "User not found")
		return
	}
	if target.Role == "admin" {
		middleware.WriteError(w, http.StatusBadRequest, "Cannot delete administrator account")
		return
	}

	_ = a.Discord.UnbindDiscord(r.Context(), uid)
	// 先查詢圖片檔名並刪除資料庫列，成功後再清理磁碟圖檔，避免刪除失敗留下孤兒紀錄
	var imgFiles []string
	if rows, rerr := a.Store.DB.Query(`SELECT filename FROM user_images WHERE user_id = ?`, uid); rerr == nil {
		for rows.Next() {
			var fn string
			if rows.Scan(&fn) == nil && fn != "" {
				imgFiles = append(imgFiles, fn)
			}
		}
		_ = rows.Close()
	}
	if _, err := a.Store.DB.Exec(`DELETE FROM users WHERE id = ?`, uid); err != nil {
		a.handleServiceErr(w, err)
		return
	}
	for _, fn := range imgFiles {
		_ = os.Remove(filepath.Join(a.Cfg.Env.UploadDir, fn))
	}

	admin := middleware.GetUser(r.Context())
	a.Store.LogAudit(admin.ID, admin.Username, "user.delete", target.Username, "slug="+target.Slug, a.clientIP(r))
	middleware.WriteJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

func (a *App) handleAdminForceStop(w http.ResponseWriter, r *http.Request) {
	uid, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || uid <= 0 {
		middleware.WriteError(w, http.StatusBadRequest, "Invalid user ID")
		return
	}
	_ = a.Discord.StopAllInstances(r.Context(), uid, true)
	admin := middleware.GetUser(r.Context())
	a.Store.LogAudit(admin.ID, admin.Username, "presence.force_stop", strconv.FormatInt(uid, 10), "Admin force-stopped all active presence sessions", a.clientIP(r))
	middleware.WriteJSON(w, http.StatusOK, map[string]string{"status": "stopped"})
}

func (a *App) handleAdminGetDiscordConfig(w http.ResponseWriter, r *http.Request) {
	d := a.Cfg.Get().DiscordReserved
	middleware.WriteJSON(w, http.StatusOK, map[string]any{
		"rule_a_enabled":         d.RuleAWebLinking,
		"rule_b_enabled":         d.RuleBEmbeddedActivity,
		"client_id":              d.ClientID,
		"has_client_secret":      d.ClientSecret != "",
		"redirect_uri":           d.RedirectURI,
		"entrypoint_url":         d.EntrypointURL,
		"rule_b_mapping_target":  a.Cfg.Env.Domain + "/activity",
		"oauth_scope":            d.OAuthScope,
		"keepalive_interval_sec": d.KeepaliveIntervalSec,
	})
}

type discordConfigReq struct {
	RuleAEnabled         bool    `json:"rule_a_enabled"`
	RuleBEnabled         bool    `json:"rule_b_enabled"`
	ClientID             string  `json:"client_id"`
	ClientSecret         *string `json:"client_secret"`
	OAuthScope           string  `json:"oauth_scope"`
	KeepaliveIntervalSec int     `json:"keepalive_interval_sec"`
}

func (a *App) handleAdminSaveDiscordConfig(w http.ResponseWriter, r *http.Request) {
	var req discordConfigReq
	if !decodeStrictJSON(w, r, &req) {
		return
	}
	cid, err := cleanStrictText(req.ClientID, 64, "client_id", true)
	if err != nil {
		a.handleServiceErr(w, err)
		return
	}
	scope, err := cleanStrictText(req.OAuthScope, 256, "oauth_scope", false)
	if err != nil {
		a.handleServiceErr(w, err)
		return
	}

	var newSecret string
	if req.ClientSecret != nil && strings.TrimSpace(*req.ClientSecret) != "" {
		newSecret, err = cleanStrictText(*req.ClientSecret, 128, "client_secret", false)
		if err != nil {
			a.handleServiceErr(w, err)
			return
		}
	}

	err = a.Cfg.Update(func(c *config.RootConfig) error {
		c.DiscordReserved.RuleAWebLinking = req.RuleAEnabled
		c.DiscordReserved.RuleBEmbeddedActivity = req.RuleBEnabled
		c.DiscordReserved.ClientID = cid
		if newSecret != "" {
			c.DiscordReserved.ClientSecret = newSecret
		}
		c.DiscordReserved.RedirectURI = fmt.Sprintf("https://%s/app/callback", a.Cfg.Env.Domain)
		c.DiscordReserved.EntrypointURL = fmt.Sprintf("https://%s/app", a.Cfg.Env.Domain)
		c.DiscordReserved.OAuthScope = scope
		c.DiscordReserved.KeepaliveIntervalSec = req.KeepaliveIntervalSec
		return nil
	})
	if err != nil {
		a.handleServiceErr(w, err)
		return
	}

	admin := middleware.GetUser(r.Context())
	a.Store.LogAudit(admin.ID, admin.Username, "discord.config", "discord_reserved",
		fmt.Sprintf("rule_a=%v, rule_b=%v", req.RuleAEnabled, req.RuleBEnabled), a.clientIP(r))

	middleware.WriteJSON(w, http.StatusOK, map[string]any{
		"status":            "saved",
		"has_client_secret": a.Cfg.Get().DiscordReserved.ClientSecret != "",
	})
}

func (a *App) handleAdminGetRootConfig(w http.ResponseWriter, r *http.Request) {
	content, hasBak, err := a.Cfg.ReadRaw()
	if err != nil {
		a.handleServiceErr(w, err)
		return
	}
	middleware.WriteJSON(w, http.StatusOK, map[string]any{
		"path":       a.Cfg.RootPath,
		"has_backup": hasBak,
		"content":    content,
	})
}

type rawContentReq struct {
	Content string `json:"content"`
}

func (a *App) handleAdminSaveRootConfig(w http.ResponseWriter, r *http.Request) {
	var req rawContentReq
	if !decodeStrictJSON(w, r, &req) {
		return
	}
	if err := a.Cfg.SaveRawJSON(req.Content); err != nil {
		middleware.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	admin := middleware.GetUser(r.Context())
	a.Store.LogAudit(admin.ID, admin.Username, "root_config.save", "root_config.json", "Manually updated root configuration", a.clientIP(r))

	_, hasBak, _ := a.Cfg.ReadRaw()
	middleware.WriteJSON(w, http.StatusOK, map[string]any{
		"status":     "saved",
		"has_backup": hasBak,
		"admin_path": a.Cfg.AdminPath(),
	})
}

func (a *App) handleAdminRollbackRootConfig(w http.ResponseWriter, r *http.Request) {
	content, err := a.Cfg.Rollback()
	if err != nil {
		middleware.WriteError(w, http.StatusNotFound, err.Error())
		return
	}
	admin := middleware.GetUser(r.Context())
	a.Store.LogAudit(admin.ID, admin.Username, "root_config.rollback", "root_config.json", "Rolled back from .bak backup", a.clientIP(r))
	middleware.WriteJSON(w, http.StatusOK, map[string]any{
		"status":  "rolled_back",
		"content": content,
	})
}

func (a *App) handleAdminUploadImage(w http.ResponseWriter, r *http.Request) {
	maxMB := a.Cfg.Get().Limits.MaxImageMB
	if err := r.ParseMultipartForm(int64(maxMB+1) << 20); err != nil {
		middleware.WriteError(w, http.StatusBadRequest, "Failed to parse upload form or file too large")
		return
	}
	file, _, err := r.FormFile("file")
	if err != nil {
		middleware.WriteError(w, http.StatusBadRequest, "Please select an image file to upload")
		return
	}
	defer file.Close()

	filename, err := a.Images.SaveGlobalDefaultImage(file)
	if err != nil {
		a.handleServiceErr(w, err)
		return
	}
	admin := middleware.GetUser(r.Context())
	a.Store.LogAudit(admin.ID, admin.Username, "assets.default_png", filename, "Updated global default cover image", a.clientIP(r))

	middleware.WriteJSON(w, http.StatusOK, map[string]any{
		"status":   "uploaded",
		"filename": filename,
		"url":      fmt.Sprintf("https://%s/assets/png/%s", a.Cfg.Env.Domain, filename),
	})
}

// ================= 網頁直編偽裝門戶頁 =================

func (a *App) handleAdminGetPortal(w http.ResponseWriter, r *http.Request) {
	raw, err := os.ReadFile(a.Cfg.Env.PortalFile)
	if err != nil {
		raw = []byte("")
	}
	middleware.WriteJSON(w, http.StatusOK, map[string]any{
		"path":    a.Cfg.Env.PortalFile,
		"content": string(raw),
	})
}

func (a *App) handleAdminSavePortal(w http.ResponseWriter, r *http.Request) {
	var req rawContentReq
	if !decodeStrictJSON(w, r, &req) {
		return
	}
	if len(req.Content) > middleware.PortalHTMLLimit {
		middleware.WriteError(w, http.StatusRequestEntityTooLarge, "Portal HTML exceeds 256 KB limit")
		return
	}
	if strings.ContainsRune(req.Content, '\x00') {
		middleware.WriteError(w, http.StatusBadRequest, "HTML must not contain NUL characters")
		return
	}
	tmp := a.Cfg.Env.PortalFile + ".tmp"
	if err := os.WriteFile(tmp, []byte(req.Content), 0o644); err != nil {
		a.handleServiceErr(w, err)
		return
	}
	if err := os.Rename(tmp, a.Cfg.Env.PortalFile); err != nil {
		_ = os.Remove(tmp)
		a.handleServiceErr(w, err)
		return
	}
	admin := middleware.GetUser(r.Context())
	a.Store.LogAudit(admin.ID, admin.Username, "portal.save", "portal/index.html", fmt.Sprintf("bytes=%d", len(req.Content)), a.clientIP(r))
	middleware.WriteJSON(w, http.StatusOK, map[string]string{"status": "saved"})
}

func (a *App) handleAdminResetPortal(w http.ResponseWriter, r *http.Request) {
	_ = os.Remove(a.Cfg.Env.PortalFile)
	if err := a.Cfg.EnsureDefaultPortal(); err != nil {
		a.handleServiceErr(w, err)
		return
	}
	raw, _ := os.ReadFile(a.Cfg.Env.PortalFile)
	admin := middleware.GetUser(r.Context())
	a.Store.LogAudit(admin.ID, admin.Username, "portal.reset", "portal/index.html", "Restored default disclaimer portal HTML", a.clientIP(r))
	middleware.WriteJSON(w, http.StatusOK, map[string]any{
		"status":  "reset",
		"content": string(raw),
	})
}

// ================= 管理員 TOTP 2FA =================

func (a *App) handleAdmin2FAStatus(w http.ResponseWriter, r *http.Request) {
	admin := middleware.GetUser(r.Context())
	middleware.WriteJSON(w, http.StatusOK, map[string]any{
		"totp_enabled": admin.TOTPEnabled,
	})
}

func (a *App) handleAdmin2FASetup(w http.ResponseWriter, r *http.Request) {
	admin := middleware.GetUser(r.Context())
	if admin.TOTPEnabled {
		middleware.WriteError(w, http.StatusBadRequest, "2FA is already enabled; disable it first to reconfigure")
		return
	}
	sec, err := crypto.GenerateTOTPSecret()
	if err != nil {
		a.handleServiceErr(w, err)
		return
	}
	enc, err := a.Crypto.Encrypt(sec)
	if err != nil {
		a.handleServiceErr(w, err)
		return
	}
	if _, err := a.Store.DB.Exec(`UPDATE users SET totp_secret_enc = ?, totp_enabled = 0 WHERE id = ?`, enc, admin.ID); err != nil {
		a.handleServiceErr(w, err)
		return
	}
	uri := crypto.BuildOTPAuthURI("DA-UI ("+a.Cfg.Env.Domain+")", admin.Username, sec)
	middleware.WriteJSON(w, http.StatusOK, map[string]any{
		"secret":      sec,
		"otpauth_uri": uri,
	})
}

type verify2FAReq struct {
	Code string `json:"code"`
}

func (a *App) handleAdmin2FAVerify(w http.ResponseWriter, r *http.Request) {
	var req verify2FAReq
	if !decodeStrictJSON(w, r, &req) {
		return
	}
	admin := middleware.GetUser(r.Context())
	if admin.TOTPSecretEnc == "" {
		middleware.WriteError(w, http.StatusBadRequest, "Please initialize 2FA setup first")
		return
	}
	sec, err := a.Crypto.Decrypt(admin.TOTPSecretEnc)
	if err != nil || !crypto.VerifyTOTP(sec, req.Code, time.Now()) {
		middleware.WriteError(w, http.StatusBadRequest, "Invalid 6-digit verification code; check authenticator clock sync")
		return
	}
	if _, err := a.Store.DB.Exec(`UPDATE users SET totp_enabled = 1 WHERE id = ?`, admin.ID); err != nil {
		a.handleServiceErr(w, err)
		return
	}
	a.Store.LogAudit(admin.ID, admin.Username, "admin.2fa_enable", admin.Username, "Enabled admin TOTP 2FA", a.clientIP(r))
	middleware.WriteJSON(w, http.StatusOK, map[string]any{"status": "enabled", "totp_enabled": true})
}

type disable2FAReq struct {
	Password string `json:"password"`
	Code     string `json:"code"`
}

func (a *App) handleAdmin2FADisable(w http.ResponseWriter, r *http.Request) {
	var req disable2FAReq
	if !decodeStrictJSON(w, r, &req) {
		return
	}
	admin := middleware.GetUser(r.Context())
	if !admin.TOTPEnabled {
		middleware.WriteError(w, http.StatusBadRequest, "2FA is not currently enabled")
		return
	}
	curPass, perr := cleanStrictText(req.Password, 128, "password", false)
	if perr != nil || !crypto.VerifyPassword(curPass, admin.PasswordHash) {
		middleware.WriteError(w, http.StatusUnauthorized, "Incorrect administrator password")
		return
	}
	sec, err := a.Crypto.Decrypt(admin.TOTPSecretEnc)
	if err != nil || !crypto.VerifyTOTP(sec, req.Code, time.Now()) {
		middleware.WriteError(w, http.StatusBadRequest, "Invalid 2FA verification code")
		return
	}
	if _, err := a.Store.DB.Exec(`UPDATE users SET totp_enabled = 0, totp_secret_enc = '' WHERE id = ?`, admin.ID); err != nil {
		a.handleServiceErr(w, err)
		return
	}
	a.Store.LogAudit(admin.ID, admin.Username, "admin.2fa_disable", admin.Username, "Disabled admin TOTP 2FA", a.clientIP(r))
	middleware.WriteJSON(w, http.StatusOK, map[string]any{"status": "disabled", "totp_enabled": false})
}

// ================= 一鍵整站安全備份匯出（排除 master.key） =================

func (a *App) handleAdminBackupExport(w http.ResponseWriter, r *http.Request) {
	tmpDir, err := os.MkdirTemp("", "daui-backup-*")
	if err != nil {
		a.handleServiceErr(w, err)
		return
	}
	defer os.RemoveAll(tmpDir)

	// 透過 SQLite 原生 VACUUM INTO 產出零鎖定、完全一致的資料庫快照
	snapDB := filepath.Join(tmpDir, "da_ui.db")
	if _, err := a.Store.DB.Exec(`VACUUM INTO ?`, snapDB); err != nil {
		a.handleServiceErr(w, err)
		return
	}

	admin := middleware.GetUser(r.Context())
	a.Store.LogAudit(admin.ID, admin.Username, "backup.export", "system", "Exported site backup archive (excluding master.key)", a.clientIP(r))

	ts := time.Now().UTC().Format("20060102-150405")
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="da-ui-backup-%s.zip"`, ts))
	w.Header().Set("Cache-Control", "no-store")

	zw := zip.NewWriter(w)
	defer zw.Close()

	addFile := func(srcPath, zipPath string) {
		f, ferr := os.Open(srcPath)
		if ferr != nil {
			return
		}
		defer f.Close()
		wr, werr := zw.Create(zipPath)
		if werr != nil {
			return
		}
		_, _ = io.Copy(wr, f)
	}

	addFile(snapDB, "data/da_ui.db")
	addFile(a.Cfg.RootPath, "data/root_config.json")
	addFile(a.Cfg.Env.PortalFile, "portal/index.html")

	if entries, err := os.ReadDir(a.Cfg.Env.UploadDir); err == nil {
		for _, ent := range entries {
			if !ent.IsDir() && services.IsValidLocalPNGName(ent.Name()) {
				addFile(filepath.Join(a.Cfg.Env.UploadDir, ent.Name()), "uploads/"+ent.Name())
			}
		}
	}

	if noticeW, err := zw.Create("BACKUP_NOTICE.txt"); err == nil {
		_, _ = noticeW.Write([]byte(
			"DA-UI Backup Archive (" + config.AppVersion + ")\n" +
				"Created: " + db.UTCNow() + "\n\n" +
				"SECURITY NOTICE:\n" +
				"For your security, DAUI_MASTER_KEY / master.key is intentionally EXCLUDED from this archive.\n" +
				"To restore encrypted Discord OAuth2 tokens and 2FA secrets on another server,\n" +
				"make sure you restore your original DAUI_MASTER_KEY in .env or data/master.key separately.\n",
		))
	}
}

