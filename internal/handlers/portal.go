// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 DA-UI Contributors

package handlers

import (
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/sudo-brew-tea/DA-UI/internal/config"
	"github.com/sudo-brew-tea/DA-UI/internal/crypto"
	"github.com/sudo-brew-tea/DA-UI/internal/db"
	"github.com/sudo-brew-tea/DA-UI/internal/middleware"
	"github.com/sudo-brew-tea/DA-UI/internal/services"
)

var dummyPasswordHash string

func init() {
	if h, err := crypto.HashPassword("daui-timing-equalization-dummy"); err == nil {
		dummyPasswordHash = h
	}
}

func (a *App) registerPortalRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/health", a.handleHealth)
	mux.HandleFunc("GET /{$}", a.handleRootPortal)
	mux.HandleFunc("GET /app", a.handlePublicAppPage)
	mux.HandleFunc("GET /api/public/app-info", a.handlePublicAppInfo)
	mux.HandleFunc("GET /assets/png/{filename}", a.ServePNG)

	mux.HandleFunc("GET /api/discord/authorize", a.handleDiscordAuthorize)
	mux.HandleFunc("GET /app/callback", a.handleDiscordCallback)

	mux.HandleFunc("POST /api/auth/login", a.Guard.LimitByIP("login", 15, time.Minute, a.handleLogin))
	mux.HandleFunc("POST /api/auth/logout", a.handleLogout)
	mux.HandleFunc("GET /api/auth/me", a.Guard.RequireWebUser(a.handleMe))

	// 靜態前端資源（供 web/ 各頁面載入共用樣式、JS 與三語字典）
	mux.Handle("GET /static/", http.StripPrefix("/static/", a.safeStaticHandler(a.Cfg.Env.WebDir)))
}

func (a *App) safeStaticHandler(rootDir string) http.Handler {
	fs := http.FileServer(http.Dir(rootDir))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		clean := filepath.ToSlash(filepath.Clean("/" + strings.ReplaceAll(r.URL.Path, "\\", "/")))
		lower := strings.ToLower(clean)
		// 嚴禁目錄遍歷、點開頭隱藏檔、直接讀取 .html 或探測大後臺 /static/admin/
		if clean == "/" || strings.Contains(clean, "..") || strings.HasPrefix(filepath.Base(clean), ".") ||
			strings.HasSuffix(lower, ".html") || lower == "/admin" || strings.HasPrefix(lower, "/admin/") {
			middleware.WriteError(w, http.StatusNotFound, "Not Found")
			return
		}
		full := filepath.Join(rootDir, filepath.FromSlash(clean))
		info, err := os.Stat(full)
		if err != nil || info.IsDir() {
			middleware.WriteError(w, http.StatusNotFound, "Not Found")
			return
		}
		w.Header().Set("Cache-Control", "public, max-age=3600")
		fs.ServeHTTP(w, r)
	})
}

func (a *App) handleHealth(w http.ResponseWriter, r *http.Request) {
	d := a.Cfg.Get().DiscordReserved
	middleware.WriteJSON(w, http.StatusOK, map[string]any{
		"status":       "ok",
		"version":      config.AppVersion,
		"rule_a_ready": d.RuleAWebLinking && d.ClientID != "" && d.ClientSecret != "",
		"rule_b_ready": d.RuleBEmbeddedActivity && d.ClientID != "" && d.ClientSecret != "",
	})
}

func (a *App) handleRootPortal(w http.ResponseWriter, r *http.Request) {
	raw, err := os.ReadFile(a.Cfg.Env.PortalFile)
	if err != nil {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte("<h1>Disclaimer</h1><p>Portal page not configured.</p>"))
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = w.Write(raw)
}

func (a *App) handlePublicAppPage(w http.ResponseWriter, r *http.Request) {
	a.serveWebFile(w, r, "public_app/index.html")
}

// ServeAdminPage 供主程式動態密徑分發器呼叫（自動將大後臺腳本路徑重寫至隱藏密徑下）。
func (a *App) ServeAdminPage(w http.ResponseWriter, r *http.Request) {
	full := filepath.Join(a.Cfg.Env.WebDir, "admin", "index.html")
	raw, err := os.ReadFile(full)
	if err != nil {
		middleware.WriteError(w, http.StatusNotFound, "Frontend asset not found: admin/index.html")
		return
	}
	adminJS := a.Cfg.AdminPath() + "/app.js"
	html := strings.Replace(string(raw), `"/static/admin/app.js"`, `"`+adminJS+`"`, 1)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = w.Write([]byte(html))
}

// ServeAdminJS 僅透過大後臺隱藏密徑提供 admin/app.js，避免由 /static/ 洩漏大後臺結構。
func (a *App) ServeAdminJS(w http.ResponseWriter, r *http.Request) {
	a.serveWebFile(w, r, "admin/app.js")
}

// ServePNG 提供本地標準 PNG 圖床（亦供方案 B /activity/assets/png/ 共用）。
func (a *App) ServePNG(w http.ResponseWriter, r *http.Request) {
	fn := r.PathValue("filename")
	if !services.IsValidLocalPNGName(fn) {
		middleware.WriteError(w, http.StatusNotFound, "Not Found")
		return
	}
	target := filepath.Join(a.Cfg.Env.UploadDir, fn)
	info, err := os.Stat(target)
	if err != nil || info.IsDir() {
		middleware.WriteError(w, http.StatusNotFound, "Not Found")
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "public, max-age=86400")
	http.ServeFile(w, r, target)
}

func (a *App) handlePublicAppInfo(w http.ResponseWriter, r *http.Request) {
	cfg := a.Cfg.Get()
	d := cfg.DiscordReserved
	ruleAReady := d.RuleAWebLinking && d.ClientID != "" && d.ClientSecret != ""
	curUser := a.Guard.ResolveWebUser(r)

	previewSlug := strings.TrimSpace(r.URL.Query().Get("u"))
	if previewSlug != "" && !slugRe.MatchString(previewSlug) {
		previewSlug = ""
	}
	if previewSlug == "" && curUser != nil {
		previewSlug = curUser.Slug
	}

	type cardPreview struct {
		ProfileName     string `json:"profile_name"`
		DisplayTitle    string `json:"display_title"`
		ActivityType    int    `json:"activity_type"`
		Platform        string `json:"platform"`
		Details         string `json:"details"`
		State           string `json:"state"`
		LargeImageURL   string `json:"large_image_url"`
		SmallImageURL   string `json:"small_image_url"`
		Button1Label    string `json:"button1_label"`
		Button1URL      string `json:"button1_url"`
		Button2Label    string `json:"button2_label"`
		Button2URL      string `json:"button2_url"`
		KeepaliveActive bool   `json:"keepalive_active"`
		Slug            string `json:"slug"`
	}

	cards := make([]cardPreview, 0, 2)
	if previewSlug != "" {
		if target, err := a.Store.GetUserBySlug(previewSlug); err == nil && target.IsActive {
			if insts, err := a.Discord.ListUserInstances(target.ID); err == nil {
				var active, enabled []db.UserInstance
				for _, item := range insts {
					if !item.IsEnabled {
						continue
					}
					enabled = append(enabled, item)
					if item.KeepaliveActive {
						active = append(active, item)
					}
				}
				show := active
				if len(show) == 0 && len(enabled) > 0 {
					show = enabled[:1]
				}
				for _, item := range show {
					large := previewImagePath(item.LargeImage)
					if large == "" && cfg.Site.DefaultPNG != "" {
						large = "/assets/png/" + cfg.Site.DefaultPNG
					}
					cards = append(cards, cardPreview{
						ProfileName:     item.ProfileName,
						DisplayTitle:    item.DisplayTitle,
						ActivityType:    item.ActivityType,
						Platform:        item.Platform,
						Details:         item.Details,
						State:           item.State,
						LargeImageURL:   large,
						SmallImageURL:   previewImagePath(item.SmallImage),
						Button1Label:    item.Button1Label,
						Button1URL:      item.Button1URL,
						Button2Label:    item.Button2Label,
						Button2URL:      item.Button2URL,
						KeepaliveActive: item.KeepaliveActive,
						Slug:            target.Slug,
					})
				}
			}
		}
	}

	var meInfo map[string]any
	if curUser != nil {
		b, _ := a.Discord.GetBinding(curUser.ID)
		meInfo = map[string]any{
			"username": curUser.Username,
			"role":     curUser.Role,
			"slug":     curUser.Slug,
			"discord":  b,
		}
	}

	middleware.WriteJSON(w, http.StatusOK, map[string]any{
		"version":      config.AppVersion,
		"domain":       a.Cfg.Env.Domain,
		"title":        cfg.Site.PublicAppTitle,
		"notice":       cfg.Site.PublicAppNotice,
		"rule_a_ready": ruleAReady,
		"rule_b_ready": d.RuleBEmbeddedActivity && d.ClientID != "" && d.ClientSecret != "",
		"user":         meInfo,
		"cards":        cards,
	})
}

func (a *App) handleDiscordAuthorize(w http.ResponseWriter, r *http.Request) {
	u := a.Guard.ResolveWebUser(r)
	if u == nil {
		http.Redirect(w, r, "/app?err="+url.QueryEscape("Please sign in to your user panel first"), http.StatusFound)
		return
	}

	target := u
	reqSlug := strings.TrimSpace(r.URL.Query().Get("slug"))
	if reqSlug != "" && reqSlug != u.Slug {
		if u.Role != "admin" || !slugRe.MatchString(reqSlug) {
			http.Redirect(w, r, "/app?err="+url.QueryEscape("Access denied for the requested user panel"), http.StatusFound)
			return
		}
		if t, err := a.Store.GetUserBySlug(reqSlug); err == nil {
			target = t
		}
	}

	origin := r.URL.Query().Get("from")
	returnTo := "/app?u=" + target.Slug
	if origin == "subpanel" {
		returnTo = "/u/" + target.Slug
	}

	authURL, err := a.Discord.BuildAuthorizeURL(target.ID, target.Slug, returnTo)
	if err != nil {
		sep := "?"
		if strings.Contains(returnTo, "?") {
			sep = "&"
		}
		http.Redirect(w, r, returnTo+sep+"err="+url.QueryEscape(err.Error()), http.StatusFound)
		return
	}
	http.Redirect(w, r, authURL, http.StatusFound)
}

func (a *App) handleDiscordCallback(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	if errParam := q.Get("error"); errParam != "" {
		desc := q.Get("error_description")
		if desc == "" {
			desc = errParam
		}
		http.Redirect(w, r, "/app?err="+url.QueryEscape(desc), http.StatusFound)
		return
	}
	code := strings.TrimSpace(q.Get("code"))
	state := strings.TrimSpace(q.Get("state"))
	if code == "" || state == "" {
		http.Redirect(w, r, "/app?err="+url.QueryEscape("Do not open the callback URL directly; click Link Discord from your user panel or /app"), http.StatusFound)
		return
	}

	returnTo, err := a.Discord.HandleOAuthCallback(r.Context(), code, state)
	sep := "?"
	if strings.Contains(returnTo, "?") {
		sep = "&"
	}
	if err != nil {
		http.Redirect(w, r, returnTo+sep+"err="+url.QueryEscape(err.Error()), http.StatusFound)
		return
	}
	http.Redirect(w, r, returnTo+sep+"bound=1", http.StatusFound)
}

type loginReq struct {
	Username     string `json:"username"`
	Password     string `json:"password"`
	ExpectedSlug string `json:"expected_slug"`
	TOTPCode     string `json:"totp_code"`
}

func (a *App) handleLogin(w http.ResponseWriter, r *http.Request) {
	var req loginReq
	if !decodeStrictJSON(w, r, &req) {
		return
	}
	username, err := cleanStrictText(req.Username, 32, "username", false)
	if err != nil {
		a.handleServiceErr(w, err)
		return
	}
	password, err := cleanStrictText(req.Password, 128, "password", false)
	if err != nil {
		a.handleServiceErr(w, err)
		return
	}

	u, err := a.Store.GetUserByUsername(username)
	if err != nil || !u.IsActive {
		if dummyPasswordHash != "" {
			_ = crypto.VerifyPassword(password, dummyPasswordHash)
		}
		middleware.WriteError(w, http.StatusUnauthorized, "Invalid username or password, or account disabled")
		return
	}
	if !crypto.VerifyPassword(password, u.PasswordHash) {
		middleware.WriteError(w, http.StatusUnauthorized, "Invalid username or password, or account disabled")
		return
	}

	if req.ExpectedSlug != "" && u.Role != "admin" && u.Slug != req.ExpectedSlug {
		middleware.WriteError(w, http.StatusForbidden, "This account does not belong to this subpanel URL")
		return
	}

	// 若帳號啟用 TOTP 2FA，強制驗證 6 位數動態碼（防同窗口重放）
	if u.TOTPEnabled {
		code := strings.TrimSpace(req.TOTPCode)
		if code == "" {
			middleware.WriteJSON(w, http.StatusUnauthorized, map[string]any{
				"detail":       "Please enter your 6-digit 2FA verification code",
				"require_totp": true,
			})
			return
		}
		sec, derr := a.Crypto.Decrypt(u.TOTPSecretEnc)
		if derr != nil || !a.verifyAndConsumeTOTP(u.ID, sec, code) {
			middleware.WriteJSON(w, http.StatusUnauthorized, map[string]any{
				"detail":       "Invalid, expired, or already-used 2FA verification code",
				"require_totp": true,
			})
			return
		}
	}

	tok, err := a.Crypto.SignToken(u.ID, u.Role, u.TokenVersion, "web", WebSessionTTL)
	if err != nil {
		middleware.WriteError(w, http.StatusInternalServerError, "Failed to issue session token")
		return
	}
	a.setSessionCookie(w, r, tok)

	if u.Role == "admin" {
		a.Store.LogAudit(u.ID, u.Username, "admin.login", u.Username, "Administrator signed in", a.clientIP(r))
	}

	middleware.WriteJSON(w, http.StatusOK, map[string]any{
		"status": "ok",
		"role":   u.Role,
		"slug":   u.Slug,
	})
}

func (a *App) handleLogout(w http.ResponseWriter, r *http.Request) {
	if u := a.Guard.ResolveWebUser(r); u != nil {
		// 登出立即遞增 token_version，作廢所有舊 Cookie 與已簽發憑證
		_ = a.Store.BumpTokenVersion(u.ID)
		if u.Role == "admin" {
			a.Store.LogAudit(u.ID, u.Username, "admin.logout", u.Username, "Signed out and revoked previous sessions", a.clientIP(r))
		}
	}
	a.clearSessionCookie(w, r)
	middleware.WriteJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (a *App) handleMe(w http.ResponseWriter, r *http.Request) {
	u := middleware.GetUser(r.Context())
	middleware.WriteJSON(w, http.StatusOK, map[string]any{
		"id":                u.ID,
		"username":          u.Username,
		"role":              u.Role,
		"slug":              u.Slug,
		"totp_enabled":      u.TOTPEnabled,
		"allow_show_json":   u.AllowShowJSON,
		"allow_manual_json": u.AllowManualJSON,
	})
}

