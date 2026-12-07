// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 DA-UI Contributors

package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/sudo-brew-tea/DA-UI/internal/config"
	"github.com/sudo-brew-tea/DA-UI/internal/crypto"
	"github.com/sudo-brew-tea/DA-UI/internal/db"
	"github.com/sudo-brew-tea/DA-UI/internal/middleware"
	"github.com/sudo-brew-tea/DA-UI/internal/services"
)

const (
	WebSessionTTL = 7 * 24 * time.Hour
)

var (
	userNameRe = regexp.MustCompile(`^[a-zA-Z0-9_.-]{3,32}$`)
	slugRe     = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{2,29}$`)
	hhmmRe     = regexp.MustCompile(`^([01][0-9]|2[0-3]):[0-5][0-9]$`)
)

// App 聚合所有處理器所需的服務與組件。
type App struct {
	Cfg          *config.Manager
	Store        *db.Store
	Crypto       *crypto.Service
	Guard        *middleware.Guard
	Discord      *services.DiscordService
	Images       *services.ImageService
	StartedAt    time.Time
	totpMu       sync.Mutex
	totpLastStep map[int64]uint64
}

func NewApp(
	cfg *config.Manager,
	store *db.Store,
	cry *crypto.Service,
	guard *middleware.Guard,
	dc *services.DiscordService,
	img *services.ImageService,
) *App {
	return &App{
		Cfg:          cfg,
		Store:        store,
		Crypto:       cry,
		Guard:        guard,
		Discord:      dc,
		Images:       img,
		StartedAt:    time.Now().UTC(),
		totpLastStep: make(map[int64]uint64),
	}
}

// verifyAndConsumeTOTP 驗證 6 位數 TOTP 並防止同一時間步的驗證碼於 ±30 秒窗口內重放使用。
func (a *App) verifyAndConsumeTOTP(userID int64, secret, code string) bool {
	step, ok := crypto.VerifyTOTPStep(secret, code, time.Now())
	if !ok {
		return false
	}
	a.totpMu.Lock()
	defer a.totpMu.Unlock()
	if a.totpLastStep == nil {
		a.totpLastStep = make(map[int64]uint64)
	}
	if prev, exists := a.totpLastStep[userID]; exists && step <= prev {
		return false
	}
	a.totpLastStep[userID] = step
	return true
}

// RegisterRoutes 將所有模組路由掛載至主 ServeMux。
func (a *App) RegisterRoutes(mux *http.ServeMux) {
	a.registerPortalRoutes(mux)
	a.registerAdminRoutes(mux)
	a.registerSubpanelRoutes(mux)
	a.registerActivityRoutes(mux)
	a.registerWebhookRoutes(mux)
}

func (a *App) clientIP(r *http.Request) string {
	return middleware.ClientIP(r, a.Cfg.Env.TrustProxy)
}

func (a *App) handleServiceErr(w http.ResponseWriter, err error) {
	if err == nil {
		return
	}
	var apiErr *services.APIError
	if errors.As(err, &apiErr) {
		if apiErr.RetryAfter > 0 {
			w.Header().Set("Retry-After", strconv.Itoa(apiErr.RetryAfter))
		}
		middleware.WriteError(w, apiErr.StatusCode, apiErr.Message)
		return
	}
	log.Printf("[http] internal error: %v", err)
	middleware.WriteError(w, http.StatusInternalServerError, "Internal server error; please try again later or check server logs")
}

// decodeStrictJSON 嚴格解析 JSON 請求體（禁止未知欄位、防溢出、拒絕尾端多餘內容）。
func decodeStrictJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		if middleware.IsBodyTooLarge(err) {
			middleware.WriteError(w, http.StatusRequestEntityTooLarge, "Request body exceeds size limit")
			return false
		}
		if errors.Is(err, io.EOF) {
			middleware.WriteError(w, http.StatusBadRequest, "Request body must not be empty")
			return false
		}
		middleware.WriteError(w, http.StatusBadRequest, "Invalid JSON format or fields: "+err.Error())
		return false
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		middleware.WriteError(w, http.StatusBadRequest, "Request contains trailing JSON content")
		return false
	}
	return true
}

func (a *App) shouldUseSecureCookie(r *http.Request) bool {
	switch a.Cfg.Env.CookieSecure {
	case "true":
		return true
	case "false":
		return false
	default:
		if r.TLS != nil {
			return true
		}
		return strings.EqualFold(strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")), "https")
	}
}

func (a *App) setSessionCookie(w http.ResponseWriter, r *http.Request, token string) {
	http.SetCookie(w, &http.Cookie{
		Name:     middleware.CookieName,
		Value:    token,
		Path:     "/",
		MaxAge:   int(WebSessionTTL.Seconds()),
		HttpOnly: true,
		Secure:   a.shouldUseSecureCookie(r),
		SameSite: http.SameSiteLaxMode,
	})
}

func (a *App) clearSessionCookie(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name:     middleware.CookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   a.shouldUseSecureCookie(r),
		SameSite: http.SameSiteLaxMode,
	})
}

func cleanStrictText(val string, maxLen int, field string, allowEmpty bool) (string, error) {
	if strings.ContainsRune(val, '\x00') {
		return "", &services.APIError{StatusCode: 400, Message: fmt.Sprintf("Field %s must not contain NUL characters", field)}
	}
	for _, r := range val {
		if unicode.IsControl(r) && r != '\t' {
			return "", &services.APIError{StatusCode: 400, Message: fmt.Sprintf("Field %s contains invalid control characters", field)}
		}
	}
	cleaned := strings.TrimSpace(val)
	if !allowEmpty && cleaned == "" {
		return "", &services.APIError{StatusCode: 400, Message: fmt.Sprintf("Field %s is required", field)}
	}
	if len([]rune(cleaned)) > maxLen || len(cleaned) > maxLen*4 {
		return "", &services.APIError{StatusCode: 400, Message: fmt.Sprintf("Field %s exceeds maximum length (%d characters)", field, maxLen)}
	}
	return cleaned, nil
}

func cleanHTTPURL(val, field string, maxLen int) (string, error) {
	s, err := cleanStrictText(val, maxLen, field, true)
	if err != nil {
		return "", err
	}
	if s == "" {
		return "", nil
	}
	u, perr := url.Parse(s)
	if perr != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return "", &services.APIError{
			StatusCode: 400,
			Message:    fmt.Sprintf("Field %s must be a valid HTTP/HTTPS URL", field),
		}
	}
	return s, nil
}

func parseSlotParam(r *http.Request) (int, error) {
	slot, err := strconv.Atoi(r.PathValue("slot"))
	if err != nil || slot < 1 || slot > db.TotalPresetSlots {
		return 0, &services.APIError{
			StatusCode: 400,
			Message:    fmt.Sprintf("Invalid preset slot number (allowed: 1-%d)", db.TotalPresetSlots),
		}
	}
	return slot, nil
}

// resolveTargetUser 解析目標小後臺用戶；在方案 B 活動模式下嚴格鎖定為本人，禁止跨用戶操作。
func (a *App) resolveTargetUser(r *http.Request, allowAdminSlug bool) (*db.User, error) {
	viewer := middleware.GetUser(r.Context())
	if viewer == nil {
		return nil, &services.APIError{StatusCode: 401, Message: "Authentication required"}
	}
	if !allowAdminSlug || middleware.GetAuthScope(r.Context()) != "web" {
		return viewer, nil
	}
	slug := strings.TrimSpace(r.URL.Query().Get("slug"))
	if slug == "" || slug == viewer.Slug {
		return viewer, nil
	}
	if !slugRe.MatchString(slug) {
		return nil, &services.APIError{StatusCode: 400, Message: "Invalid subpanel slug"}
	}
	if viewer.Role != "admin" {
		return nil, &services.APIError{StatusCode: 403, Message: "Access denied to another user's subpanel"}
	}
	target, err := a.Store.GetUserBySlug(slug)
	if err != nil {
		return nil, &services.APIError{StatusCode: 404, Message: "Target user not found"}
	}
	return target, nil
}

func (a *App) serveWebFile(w http.ResponseWriter, r *http.Request, relPath string) {
	full := filepath.Join(a.Cfg.Env.WebDir, filepath.FromSlash(relPath))
	if _, err := os.Stat(full); err != nil {
		middleware.WriteError(w, http.StatusNotFound, "Frontend asset not found: "+relPath)
		return
	}
	w.Header().Set("Cache-Control", "no-cache")
	http.ServeFile(w, r, full)
}

// ================= 小後臺與方案 B 共用的總覽與更新邏輯 =================

type InstanceView struct {
	db.UserInstance
	LargeImageURL string `json:"large_image_url"`
	SmallImageURL string `json:"small_image_url"`
	EffectiveJSON string `json:"effective_json"`
}

type OverviewResponse struct {
	Version                string             `json:"version"`
	Username               string             `json:"username"`
	Role                   string             `json:"role"`
	ViewerRole             string             `json:"viewer_role"`
	IsSelf                 bool               `json:"is_self"`
	AuthScope              string             `json:"auth_scope"`
	Slug                   string             `json:"slug"`
	Domain                 string             `json:"domain"`
	PublicLink             string             `json:"public_link"`
	SubpanelURL            string             `json:"subpanel_url"`
	DefaultPNGURL          string             `json:"default_png_url"`
	RuleAReady             bool               `json:"rule_a_ready"`
	RuleBEnabled           bool               `json:"rule_b_enabled"`
	MaxActiveInstances     int                `json:"max_active_instances"`
	ActiveCount            int                `json:"active_count"`
	CanShowJSON            bool               `json:"can_show_json"`
	CanManualJSON          bool               `json:"can_manual_json"`
	TargetAllowShowJSON    bool               `json:"target_allow_show_json"`
	TargetAllowManualJSON  bool               `json:"target_allow_manual_json"`
	WebhookEnabled         bool               `json:"webhook_enabled"`
	WebhookKeyPrefix       string             `json:"webhook_key_prefix"`
	TOTPEnabled            bool               `json:"totp_enabled"`
	Discord                *db.DiscordBinding `json:"discord"`
	Instances              []InstanceView     `json:"instances"`
}

func (a *App) buildOverview(ctx context.Context, viewer, target *db.User) (*OverviewResponse, error) {
	_ = a.Store.EnsureUserSlots(target.ID, target.Username)

	insts, err := a.Discord.ListUserInstances(target.ID)
	if err != nil {
		return nil, err
	}
	binding, err := a.Discord.GetBinding(target.ID)
	if err != nil {
		return nil, err
	}

	cfg := a.Cfg.Get()
	scope := middleware.GetAuthScope(ctx)
	// 在方案 B 內嵌活動模式下，不自動提權為管理員視角
	canShowJSON := (scope == "web" && viewer.Role == "admin") || target.AllowShowJSON
	canManualJSON := services.TargetCanManualJSON(target)

	views := make([]InstanceView, 0, len(insts))
	activeCount := 0
	for _, item := range insts {
		if item.KeepaliveActive {
			activeCount++
		}
		v := InstanceView{
			UserInstance:  item,
			LargeImageURL: previewImagePath(item.LargeImage),
			SmallImageURL: previewImagePath(item.SmallImage),
		}
		if canShowJSON || canManualJSON {
			ts := item.SessionStartedAt
			if ts <= 0 {
				ts = time.Now().UnixMilli()
			}
			eff, _, berr := a.Discord.BuildEffectiveActivity(&item, target, ts)
			if berr != nil {
				v.EffectiveJSON = "// JSON 解析預覽錯誤：" + berr.Error()
			} else if raw, merr := json.MarshalIndent(map[string]any{"activities": []any{eff}}, "", "  "); merr == nil {
				v.EffectiveJSON = string(raw)
			}
		}
		if !canManualJSON {
			v.ManualJSON = ""
			v.ManualMode = false
		}
		views = append(views, v)
	}

	defPNG := ""
	if cfg.Site.DefaultPNG != "" {
		defPNG = "/assets/png/" + cfg.Site.DefaultPNG
	}

	return &OverviewResponse{
		Version:               config.AppVersion,
		Username:              target.Username,
		Role:                  target.Role,
		ViewerRole:            viewer.Role,
		IsSelf:                viewer.ID == target.ID,
		AuthScope:             scope,
		Slug:                  target.Slug,
		Domain:                a.Cfg.Env.Domain,
		PublicLink:            fmt.Sprintf("https://%s/app?u=%s", a.Cfg.Env.Domain, target.Slug),
		SubpanelURL:           fmt.Sprintf("https://%s/u/%s", a.Cfg.Env.Domain, target.Slug),
		DefaultPNGURL:         defPNG,
		RuleAReady:            cfg.DiscordReserved.RuleAWebLinking && cfg.DiscordReserved.ClientID != "" && cfg.DiscordReserved.ClientSecret != "",
		RuleBEnabled:          cfg.DiscordReserved.RuleBEmbeddedActivity,
		MaxActiveInstances:    cfg.Limits.MaxActiveInstances,
		ActiveCount:           activeCount,
		CanShowJSON:           canShowJSON,
		CanManualJSON:         canManualJSON,
		TargetAllowShowJSON:   target.AllowShowJSON,
		TargetAllowManualJSON: target.AllowManualJSON,
		WebhookEnabled:        target.WebhookEnabled,
		WebhookKeyPrefix:      target.WebhookKeyPrefix,
		TOTPEnabled:           target.TOTPEnabled,
		Discord:               binding,
		Instances:             views,
	}, nil
}

func previewImagePath(ref string) string {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return ""
	}
	if services.IsValidLocalPNGName(ref) {
		return "/assets/png/" + ref
	}
	return ref
}

type UpdateInstanceReq struct {
	ProfileName       string  `json:"profile_name"`
	DisplayTitle      string  `json:"display_title"`
	ActivityType      int     `json:"activity_type"`
	Platform          string  `json:"platform"`
	StatusDisplayType int     `json:"status_display_type"`
	Details           string  `json:"details"`
	DetailsURL        string  `json:"details_url"`
	State             string  `json:"state"`
	StateURL          string  `json:"state_url"`
	LargeImage        *string `json:"large_image"`
	LargeText         string  `json:"large_text"`
	LargeURL          string  `json:"large_url"`
	SmallImage        *string `json:"small_image"`
	SmallText         string  `json:"small_text"`
	SmallURL          string  `json:"small_url"`
	Button1Label      string  `json:"button1_label"`
	Button1URL        string  `json:"button1_url"`
	Button2Label      string  `json:"button2_label"`
	Button2URL        string  `json:"button2_url"`
	TimerMode         string  `json:"timer_mode"`
	CustomStartEpoch  int64   `json:"custom_start_epoch"`
	CountdownEndEpoch int64   `json:"countdown_end_epoch"`
	PartySize         int     `json:"party_size"`
	PartyMax          int     `json:"party_max"`
	IsEnabled         bool    `json:"is_enabled"`
	ManualMode        *bool   `json:"manual_mode"`
	ManualJSON        *string `json:"manual_json"`
}

func (a *App) updateInstanceCore(ctx context.Context, target *db.User, slot int, req *UpdateInstanceReq) (map[string]any, error) {
	cfg := a.Cfg.Get()
	maxLen := cfg.Limits.MaxTextLen
	canManual := services.TargetCanManualJSON(target)

	if ((req.ManualMode != nil && *req.ManualMode) || (req.ManualJSON != nil && strings.TrimSpace(*req.ManualJSON) != "")) && !canManual {
		return nil, &services.APIError{StatusCode: 403, Message: "Manual JSON mode is not enabled for this account; contact an administrator"}
	}

	if !services.AllowedActivityTypes[req.ActivityType] {
		return nil, &services.APIError{StatusCode: 400, Message: "Invalid activity type (allowed: 0, 2, 3, or 5)"}
	}
	plat := strings.ToLower(strings.TrimSpace(req.Platform))
	if plat == "" {
		plat = "desktop"
	}
	if !services.AllowedPlatforms[plat] {
		return nil, &services.APIError{StatusCode: 400, Message: "Unsupported platform value"}
	}
	if !services.AllowedStatusDisplay[req.StatusDisplayType] {
		return nil, &services.APIError{StatusCode: 400, Message: "Invalid status_display_type (allowed: 0, 1, or 2)"}
	}
	timerMode := strings.ToLower(strings.TrimSpace(req.TimerMode))
	if timerMode == "" {
		timerMode = "elapsed"
	}
	if !services.AllowedTimerModes[timerMode] {
		return nil, &services.APIError{StatusCode: 400, Message: "Invalid timer mode (allowed: elapsed, countdown, custom_start, or none)"}
	}
	if req.PartySize < 0 || req.PartyMax < 0 || req.PartyMax > 999 || (req.PartySize > 0 && req.PartyMax < req.PartySize) {
		return nil, &services.APIError{StatusCode: 400, Message: "Invalid party size (max must be >= current size, upper limit 999)"}
	}

	profileName, err := cleanStrictText(req.ProfileName, 32, "profile_name", false)
	if err != nil {
		return nil, err
	}
	title, err := cleanStrictText(req.DisplayTitle, maxLen, "display_title", false)
	if err != nil {
		return nil, err
	}
	details, err := cleanStrictText(req.Details, maxLen, "details", true)
	if err != nil {
		return nil, err
	}
	detailsURL, err := cleanHTTPURL(req.DetailsURL, "details_url", 256)
	if err != nil {
		return nil, err
	}
	state, err := cleanStrictText(req.State, maxLen, "state", true)
	if err != nil {
		return nil, err
	}
	stateURL, err := cleanHTTPURL(req.StateURL, "state_url", 256)
	if err != nil {
		return nil, err
	}
	largeText, err := cleanStrictText(req.LargeText, maxLen, "large_text", true)
	if err != nil {
		return nil, err
	}
	largeURL, err := cleanHTTPURL(req.LargeURL, "large_url", 256)
	if err != nil {
		return nil, err
	}
	smallText, err := cleanStrictText(req.SmallText, maxLen, "small_text", true)
	if err != nil {
		return nil, err
	}
	smallURL, err := cleanHTTPURL(req.SmallURL, "small_url", 256)
	if err != nil {
		return nil, err
	}

	b1Label, err := cleanStrictText(req.Button1Label, 32, "button1_label", true)
	if err != nil {
		return nil, err
	}
	b1URL, err := cleanHTTPURL(req.Button1URL, "button1_url", 256)
	if err != nil {
		return nil, err
	}
	if (b1Label == "") != (b1URL == "") {
		return nil, &services.APIError{StatusCode: 400, Message: "Button 1 label and URL must both be filled or both be empty"}
	}

	b2Label, err := cleanStrictText(req.Button2Label, 32, "button2_label", true)
	if err != nil {
		return nil, err
	}
	b2URL, err := cleanHTTPURL(req.Button2URL, "button2_url", 256)
	if err != nil {
		return nil, err
	}
	if (b2Label == "") != (b2URL == "") {
		return nil, &services.APIError{StatusCode: 400, Message: "Button 2 label and URL must both be filled or both be empty"}
	}

	prev, err := a.Discord.GetInstance(target.ID, slot)
	if err != nil {
		return nil, &services.APIError{StatusCode: 404, Message: "Preset slot not found"}
	}

	// 圖片參考欄位：若未傳則保留原值；若傳本地檔名則驗證歸屬權
	largeImg := prev.LargeImage
	if req.LargeImage != nil {
		ref, verr := services.ValidateImageRef(*req.LargeImage)
		if verr != nil {
			return nil, &services.APIError{StatusCode: 400, Message: verr.Error()}
		}
		if services.IsValidLocalPNGName(ref) && ref != prev.LargeImage && !a.Images.UserOwnsImage(target.ID, ref) {
			return nil, &services.APIError{StatusCode: 403, Message: "Cannot reference a local image that does not belong to your library"}
		}
		largeImg = ref
	}
	smallImg := prev.SmallImage
	if req.SmallImage != nil {
		ref, verr := services.ValidateImageRef(*req.SmallImage)
		if verr != nil {
			return nil, &services.APIError{StatusCode: 400, Message: verr.Error()}
		}
		if services.IsValidLocalPNGName(ref) && ref != prev.SmallImage && !a.Images.UserOwnsImage(target.ID, ref) {
			return nil, &services.APIError{StatusCode: 403, Message: "Cannot reference a local image that does not belong to your library"}
		}
		smallImg = ref
	}

	prevEffPlat := strings.ToLower(prev.Platform)
	prevEffType := prev.ActivityType
	if prev.ManualMode && strings.TrimSpace(prev.ManualJSON) != "" {
		prevEffPlat, prevEffType = services.ExtractManualPlatformType(prev.ManualJSON, prevEffPlat, prevEffType)
	}

	newManualMode := prev.ManualMode
	newManualJSON := prev.ManualJSON
	newEffPlat := plat
	newEffType := req.ActivityType

	if canManual {
		if req.ManualMode != nil {
			newManualMode = *req.ManualMode
		}
		if req.ManualJSON != nil {
			newManualJSON = strings.TrimSpace(*req.ManualJSON)
		}
		if newManualMode {
			if newManualJSON == "" {
				return nil, &services.APIError{StatusCode: 400, Message: "Manual JSON content cannot be empty when manual mode is enabled"}
			}
			cid := cfg.DiscordReserved.ClientID
			if cid == "" {
				cid = "0"
			}
			parsedAct, perr := services.ParseAndSanitizeManualJSON(newManualJSON, cid, title, plat)
			if perr != nil {
				return nil, perr
			}
			pretty, _ := json.MarshalIndent(parsedAct, "", "  ")
			newManualJSON = string(pretty)
			if p, ok := parsedAct["platform"].(string); ok {
				newEffPlat = p
			}
			if t, ok := parsedAct["type"].(int); ok {
				newEffType = t
			}
		}
	} else {
		newManualMode = false
	}

	now := db.UTCNow()
	needRecreate := prevEffPlat != newEffPlat || prevEffType != newEffType || prev.ManualMode != newManualMode

	_, err = a.Store.DB.Exec(`
		UPDATE user_instances
		SET profile_name = ?, display_title = ?, activity_type = ?, platform = ?, status_display_type = ?,
		    details = ?, details_url = ?, state = ?, state_url = ?,
		    large_image = ?, large_text = ?, large_url = ?,
		    small_image = ?, small_text = ?, small_url = ?,
		    button1_label = ?, button1_url = ?, button2_label = ?, button2_url = ?,
		    timer_mode = ?, custom_start_epoch = ?, countdown_end_epoch = ?, party_size = ?, party_max = ?,
		    is_enabled = ?, manual_mode = ?, manual_json = ?, updated_at = ?
		WHERE user_id = ? AND slot_index = ?`,
		profileName, title, req.ActivityType, plat, req.StatusDisplayType,
		details, detailsURL, state, stateURL,
		largeImg, largeText, largeURL,
		smallImg, smallText, smallURL,
		b1Label, b1URL, b2Label, b2URL,
		timerMode, req.CustomStartEpoch, req.CountdownEndEpoch, req.PartySize, req.PartyMax,
		boolToInt(req.IsEnabled), boolToInt(newManualMode), newManualJSON, now,
		target.ID, slot,
	)
	if err != nil {
		return nil, err
	}

	syncNote := ""
	if prev.KeepaliveActive {
		if req.IsEnabled {
			res, perr := a.Discord.PushInstance(ctx, target.ID, slot, false, needRecreate)
			if perr != nil {
				syncNote = " (live sync failed: " + perr.Error() + ")"
			} else {
				recreateTag := ""
				if needRecreate {
					recreateTag = " (session recreated for new mode/platform)"
				}
				syncNote = " — synced live to Discord" + recreateTag + res.Note
			}
		} else {
			_ = a.Discord.StopInstance(ctx, target.ID, slot, true)
			syncNote = " (presence stopped because this preset was disabled)"
		}
	}

	return map[string]any{
		"status":     "updated",
		"updated_at": now,
		"sync_note":  syncNote,
	}, nil
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

