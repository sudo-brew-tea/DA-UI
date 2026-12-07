// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 DA-UI Contributors

package handlers

import (
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/sudo-brew-tea/DA-UI/internal/crypto"
	"github.com/sudo-brew-tea/DA-UI/internal/db"
	"github.com/sudo-brew-tea/DA-UI/internal/middleware"
	"github.com/sudo-brew-tea/DA-UI/internal/services"
)

const MaxSchedulesPerUser = 20

var allowedScheduleActions = map[string]bool{
	"start_exclusive": true,
	"start_slot":      true,
	"stop_slot":       true,
	"stop_all":        true,
}

func (a *App) registerSubpanelRoutes(mux *http.ServeMux) {
	req := a.Guard.RequireWebUser

	mux.HandleFunc("GET /u/{slug}", a.handleSubpanelPage)

	mux.HandleFunc("GET /api/my/overview", req(a.handleMyOverview))
	mux.HandleFunc("PUT /api/my/instances/{slot}", req(a.handleMyUpdateInstance))
	mux.HandleFunc("POST /api/my/instances/{slot}/start", req(a.handleMyStartInstance))
	mux.HandleFunc("POST /api/my/instances/{slot}/push", req(a.handleMyPushInstance))
	mux.HandleFunc("POST /api/my/instances/{slot}/recreate", req(a.handleMyRecreateInstance))
	mux.HandleFunc("POST /api/my/instances/{slot}/stop", req(a.handleMyStopInstance))
	mux.HandleFunc("POST /api/my/presence/stop-all", req(a.handleMyStopAll))
	mux.HandleFunc("POST /api/my/discord/unbind", req(a.handleMyUnbindDiscord))
	mux.HandleFunc("POST /api/my/discord/refresh-profile", a.Guard.LimitByIP("dc_profile", 10, time.Minute, req(a.handleMyRefreshDiscordProfile)))

	// 個人圖片庫與上傳轉檔
	mux.HandleFunc("GET /api/my/images", req(a.handleMyListImages))
	mux.HandleFunc("POST /api/my/upload/image", a.Guard.LimitByIP("upload", 25, time.Minute, req(a.handleMyUploadImage)))
	mux.HandleFunc("DELETE /api/my/images/{filename}", req(a.handleMyDeleteImage))

	// 時段排程自動化
	mux.HandleFunc("GET /api/my/schedules", req(a.handleMyListSchedules))
	mux.HandleFunc("POST /api/my/schedules", req(a.handleMyCreateSchedule))
	mux.HandleFunc("PUT /api/my/schedules/{id}", req(a.handleMyUpdateSchedule))
	mux.HandleFunc("DELETE /api/my/schedules/{id}", req(a.handleMyDeleteSchedule))

	// 個人 Webhook API Key 管理
	mux.HandleFunc("GET /api/my/webhook", req(a.handleMyGetWebhook))
	mux.HandleFunc("POST /api/my/webhook/rotate", req(a.handleMyRotateWebhook))
	mux.HandleFunc("PATCH /api/my/webhook", req(a.handleMyPatchWebhook))

	// 用戶自助修改本人密碼與個人 TOTP 2FA（嚴格禁止透過 ?slug= 跨帳號操作）
	mux.HandleFunc("POST /api/my/password", a.Guard.LimitByIP("my_pw", 10, time.Minute, req(a.handleMyChangePassword)))
	mux.HandleFunc("GET /api/my/2fa/status", req(a.handleMy2FAStatus))
	mux.HandleFunc("POST /api/my/2fa/setup", a.Guard.LimitByIP("my_2fa", 10, time.Minute, req(a.handleMy2FASetup)))
	mux.HandleFunc("POST /api/my/2fa/verify", a.Guard.LimitByIP("my_2fa", 15, time.Minute, req(a.handleMy2FAVerify)))
	mux.HandleFunc("POST /api/my/2fa/disable", a.Guard.LimitByIP("my_2fa", 10, time.Minute, req(a.handleMy2FADisable)))
}

func (a *App) handleSubpanelPage(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	if !slugRe.MatchString(slug) {
		middleware.WriteError(w, http.StatusNotFound, "Invalid subpanel path")
		return
	}
	u, err := a.Store.GetUserBySlug(slug)
	if err != nil || !u.IsActive {
		middleware.WriteError(w, http.StatusNotFound, "User panel not found or disabled")
		return
	}
	a.serveWebFile(w, r, "subpanel/index.html")
}

func (a *App) handleMyOverview(w http.ResponseWriter, r *http.Request) {
	target, err := a.resolveTargetUser(r, true)
	if err != nil {
		a.handleServiceErr(w, err)
		return
	}
	resp, err := a.buildOverview(r.Context(), middleware.GetUser(r.Context()), target)
	if err != nil {
		a.handleServiceErr(w, err)
		return
	}
	middleware.WriteJSON(w, http.StatusOK, resp)
}

func (a *App) handleMyUpdateInstance(w http.ResponseWriter, r *http.Request) {
	slot, err := parseSlotParam(r)
	if err != nil {
		a.handleServiceErr(w, err)
		return
	}
	target, err := a.resolveTargetUser(r, true)
	if err != nil {
		a.handleServiceErr(w, err)
		return
	}
	var req UpdateInstanceReq
	if !decodeStrictJSON(w, r, &req) {
		return
	}
	res, err := a.updateInstanceCore(r.Context(), target, slot, &req)
	if err != nil {
		a.handleServiceErr(w, err)
		return
	}
	middleware.WriteJSON(w, http.StatusOK, res)
}

func (a *App) handleMyStartInstance(w http.ResponseWriter, r *http.Request) {
	slot, err := parseSlotParam(r)
	if err != nil {
		a.handleServiceErr(w, err)
		return
	}
	target, err := a.resolveTargetUser(r, true)
	if err != nil {
		a.handleServiceErr(w, err)
		return
	}
	res, err := a.Discord.PushInstance(r.Context(), target.ID, slot, true, true)
	if err != nil {
		a.handleServiceErr(w, err)
		return
	}
	middleware.WriteJSON(w, http.StatusOK, res)
}

func (a *App) handleMyPushInstance(w http.ResponseWriter, r *http.Request) {
	slot, err := parseSlotParam(r)
	if err != nil {
		a.handleServiceErr(w, err)
		return
	}
	target, err := a.resolveTargetUser(r, true)
	if err != nil {
		a.handleServiceErr(w, err)
		return
	}
	res, err := a.Discord.PushInstance(r.Context(), target.ID, slot, false, false)
	if err != nil {
		a.handleServiceErr(w, err)
		return
	}
	middleware.WriteJSON(w, http.StatusOK, res)
}

func (a *App) handleMyRecreateInstance(w http.ResponseWriter, r *http.Request) {
	slot, err := parseSlotParam(r)
	if err != nil {
		a.handleServiceErr(w, err)
		return
	}
	target, err := a.resolveTargetUser(r, true)
	if err != nil {
		a.handleServiceErr(w, err)
		return
	}
	res, err := a.Discord.PushInstance(r.Context(), target.ID, slot, false, true)
	if err != nil {
		a.handleServiceErr(w, err)
		return
	}
	middleware.WriteJSON(w, http.StatusOK, res)
}

func (a *App) handleMyStopInstance(w http.ResponseWriter, r *http.Request) {
	slot, err := parseSlotParam(r)
	if err != nil {
		a.handleServiceErr(w, err)
		return
	}
	target, err := a.resolveTargetUser(r, true)
	if err != nil {
		a.handleServiceErr(w, err)
		return
	}
	if err := a.Discord.StopInstance(r.Context(), target.ID, slot, false); err != nil {
		a.handleServiceErr(w, err)
		return
	}
	middleware.WriteJSON(w, http.StatusOK, map[string]any{"status": "stopped", "slot_index": slot})
}

func (a *App) handleMyStopAll(w http.ResponseWriter, r *http.Request) {
	target, err := a.resolveTargetUser(r, true)
	if err != nil {
		a.handleServiceErr(w, err)
		return
	}
	_ = a.Discord.StopAllInstances(r.Context(), target.ID, true)
	middleware.WriteJSON(w, http.StatusOK, map[string]string{"status": "all_stopped"})
}

func (a *App) handleMyUnbindDiscord(w http.ResponseWriter, r *http.Request) {
	target, err := a.resolveTargetUser(r, true)
	if err != nil {
		a.handleServiceErr(w, err)
		return
	}
	if err := a.Discord.UnbindDiscord(r.Context(), target.ID); err != nil {
		a.handleServiceErr(w, err)
		return
	}
	middleware.WriteJSON(w, http.StatusOK, map[string]string{"status": "unbound"})
}

// ================= 個人圖片庫與上傳（PNG / JPG / WebP -> 乾淨 PNG） =================

func (a *App) handleMyListImages(w http.ResponseWriter, r *http.Request) {
	target, err := a.resolveTargetUser(r, true)
	if err != nil {
		a.handleServiceErr(w, err)
		return
	}
	a.writeUserImages(w, target.ID)
}

func (a *App) writeUserImages(w http.ResponseWriter, userID int64) {
	imgs, err := a.Images.ListUserImages(userID)
	if err != nil {
		a.handleServiceErr(w, err)
		return
	}
	type imgOut struct {
		db.UserImage
		URL     string `json:"url"`
		FullURL string `json:"full_url"`
	}
	out := make([]imgOut, 0, len(imgs))
	for _, it := range imgs {
		out = append(out, imgOut{
			UserImage: it,
			URL:       "/assets/png/" + it.Filename,
			FullURL:   fmt.Sprintf("https://%s/assets/png/%s", a.Cfg.Env.Domain, it.Filename),
		})
	}
	middleware.WriteJSON(w, http.StatusOK, map[string]any{
		"max_images": services.MaxImagesPerUser,
		"images":     out,
	})
}

func (a *App) handleMyUploadImage(w http.ResponseWriter, r *http.Request) {
	target, err := a.resolveTargetUser(r, true)
	if err != nil {
		a.handleServiceErr(w, err)
		return
	}
	a.uploadImageForUser(w, r, target)
}

func (a *App) uploadImageForUser(w http.ResponseWriter, r *http.Request, target *db.User) {
	maxMB := a.Cfg.Get().Limits.MaxImageMB
	if err := r.ParseMultipartForm(int64(maxMB+1) << 20); err != nil {
		middleware.WriteError(w, http.StatusBadRequest, "Failed to parse upload form or file too large")
		return
	}
	file, hdr, err := r.FormFile("file")
	if err != nil {
		middleware.WriteError(w, http.StatusBadRequest, "Please select an image file (PNG, JPG, or WebP)")
		return
	}
	defer file.Close()

	saved, err := a.Images.SaveUserImage(target.ID, hdr.Filename, file)
	if err != nil {
		a.handleServiceErr(w, err)
		return
	}

	// 可選：同時指定 ?slot=1..4&kind=large|small 直接套用至預設檔並即時同步
	synced := false
	manualActive := false
	slotStr := strings.TrimSpace(r.URL.Query().Get("slot"))
	kind := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("kind")))
	if slotStr != "" && (kind == "large" || kind == "small") {
		if slot, serr := strconv.Atoi(slotStr); serr == nil && slot >= 1 && slot <= db.TotalPresetSlots {
			col := "large_image"
			if kind == "small" {
				col = "small_image"
			}
			_, _ = a.Store.DB.Exec(
				`UPDATE user_instances SET `+col+` = ?, updated_at = ? WHERE user_id = ? AND slot_index = ?`,
				saved.Filename, db.UTCNow(), target.ID, slot,
			)
			if inst, gerr := a.Discord.GetInstance(target.ID, slot); gerr == nil {
				manualActive = services.TargetCanManualJSON(target) && inst.ManualMode
				if inst.KeepaliveActive && inst.IsEnabled && !manualActive {
					if _, perr := a.Discord.PushInstance(r.Context(), target.ID, slot, false, false); perr == nil {
						synced = true
					}
				}
			}
		}
	}

	middleware.WriteJSON(w, http.StatusOK, map[string]any{
		"status":      "uploaded",
		"image":       saved,
		"filename":    saved.Filename,
		"url":         "/assets/png/" + saved.Filename,
		"full_url":    fmt.Sprintf("https://%s/assets/png/%s", a.Cfg.Env.Domain, saved.Filename),
		"synced":      synced,
		"manual_mode": manualActive,
	})
}

func (a *App) handleMyDeleteImage(w http.ResponseWriter, r *http.Request) {
	target, err := a.resolveTargetUser(r, true)
	if err != nil {
		a.handleServiceErr(w, err)
		return
	}
	fn := r.PathValue("filename")

	// 刪除前先查出原本引用該圖片且 keepalive_active=1 的預設檔，刪除後自動補推同步至 Discord
	var activeSlots []int
	if services.IsValidLocalPNGName(fn) {
		if rows, qerr := a.Store.DB.Query(`
			SELECT slot_index FROM user_instances
			WHERE user_id = ? AND keepalive_active = 1 AND is_enabled = 1
			  AND (large_image = ? OR small_image = ?)`,
			target.ID, fn, fn,
		); qerr == nil {
			for rows.Next() {
				var slot int
				if serr := rows.Scan(&slot); serr == nil {
					activeSlots = append(activeSlots, slot)
				}
			}
			_ = rows.Close()
		}
	}

	if err := a.Images.DeleteUserImage(target.ID, fn); err != nil {
		a.handleServiceErr(w, err)
		return
	}

	syncedSlots := make([]int, 0, len(activeSlots))
	for _, slot := range activeSlots {
		if _, perr := a.Discord.PushInstance(r.Context(), target.ID, slot, false, false); perr == nil {
			syncedSlots = append(syncedSlots, slot)
		}
	}
	middleware.WriteJSON(w, http.StatusOK, map[string]any{
		"status":       "deleted",
		"synced_slots": syncedSlots,
	})
}

// ================= 時段自動切換排程 CRUD =================

type scheduleReq struct {
	Name        string `json:"name"`
	Enabled     bool   `json:"enabled"`
	DaysOfWeek  string `json:"days_of_week"`
	TriggerTime string `json:"trigger_time"`
	Timezone    string `json:"timezone"`
	Action      string `json:"action"`
	SlotIndex   int    `json:"slot_index"`
}

func normalizeScheduleReq(req *scheduleReq) error {
	name, err := cleanStrictText(req.Name, 40, "name", false)
	if err != nil {
		return err
	}
	req.Name = name

	if !hhmmRe.MatchString(strings.TrimSpace(req.TriggerTime)) {
		return &services.APIError{StatusCode: 400, Message: "Trigger time must be 24-hour HH:MM format (e.g. 09:30 or 23:00)"}
	}
	req.TriggerTime = strings.TrimSpace(req.TriggerTime)

	tz := strings.TrimSpace(req.Timezone)
	if tz == "" {
		tz = "Asia/Taipei"
	}
	if _, err := time.LoadLocation(tz); err != nil {
		return &services.APIError{StatusCode: 400, Message: "Invalid IANA timezone name (e.g. Asia/Taipei, Asia/Shanghai, UTC)"}
	}
	req.Timezone = tz

	if !allowedScheduleActions[req.Action] {
		return &services.APIError{StatusCode: 400, Message: "Invalid schedule action"}
	}
	if req.SlotIndex < 1 || req.SlotIndex > db.TotalPresetSlots {
		req.SlotIndex = 1
	}

	seen := map[int]bool{}
	var days []int
	for _, part := range strings.Split(req.DaysOfWeek, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		d, err := strconv.Atoi(part)
		if err != nil || d < 0 || d > 6 {
			return &services.APIError{StatusCode: 400, Message: "Invalid days_of_week format (allowed: 0-6, where 0 is Sunday)"}
		}
		if !seen[d] {
			seen[d] = true
			days = append(days, d)
		}
	}
	if len(days) == 0 {
		return &services.APIError{StatusCode: 400, Message: "Please select at least one day of the week"}
	}
	sort.Ints(days)
	strs := make([]string, len(days))
	for i, d := range days {
		strs[i] = strconv.Itoa(d)
	}
	req.DaysOfWeek = strings.Join(strs, ",")
	return nil
}

func (a *App) handleMyListSchedules(w http.ResponseWriter, r *http.Request) {
	target, err := a.resolveTargetUser(r, true)
	if err != nil {
		a.handleServiceErr(w, err)
		return
	}
	rows, err := a.Store.DB.Query(`
		SELECT id, user_id, name, enabled, days_of_week, trigger_time, timezone, action, slot_index, last_run_key, created_at
		FROM schedules WHERE user_id = ? ORDER BY trigger_time ASC, id ASC`, target.ID)
	if err != nil {
		a.handleServiceErr(w, err)
		return
	}
	defer rows.Close()

	out := make([]db.Schedule, 0, 8)
	for rows.Next() {
		var s db.Schedule
		var en int
		if err := rows.Scan(&s.ID, &s.UserID, &s.Name, &en, &s.DaysOfWeek, &s.TriggerTime, &s.Timezone, &s.Action, &s.SlotIndex, &s.LastRunKey, &s.CreatedAt); err != nil {
			a.handleServiceErr(w, err)
			return
		}
		s.Enabled = en != 0
		out = append(out, s)
	}
	middleware.WriteJSON(w, http.StatusOK, map[string]any{
		"max_schedules": MaxSchedulesPerUser,
		"schedules":     out,
	})
}

func (a *App) handleMyCreateSchedule(w http.ResponseWriter, r *http.Request) {
	target, err := a.resolveTargetUser(r, true)
	if err != nil {
		a.handleServiceErr(w, err)
		return
	}
	var cnt int
	_ = a.Store.DB.QueryRow(`SELECT COUNT(*) FROM schedules WHERE user_id = ?`, target.ID).Scan(&cnt)
	if cnt >= MaxSchedulesPerUser {
		middleware.WriteError(w, http.StatusBadRequest, fmt.Sprintf("Schedule rule limit reached (max %d)", MaxSchedulesPerUser))
		return
	}

	var req scheduleReq
	if !decodeStrictJSON(w, r, &req) {
		return
	}
	if err := normalizeScheduleReq(&req); err != nil {
		a.handleServiceErr(w, err)
		return
	}

	res, err := a.Store.DB.Exec(`
		INSERT INTO schedules (user_id, name, enabled, days_of_week, trigger_time, timezone, action, slot_index, last_run_key, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, '', ?)`,
		target.ID, req.Name, boolToInt(req.Enabled), req.DaysOfWeek, req.TriggerTime, req.Timezone, req.Action, req.SlotIndex, db.UTCNow(),
	)
	if err != nil {
		a.handleServiceErr(w, err)
		return
	}
	id, _ := res.LastInsertId()
	middleware.WriteJSON(w, http.StatusCreated, map[string]any{"status": "created", "id": id})
}

func (a *App) handleMyUpdateSchedule(w http.ResponseWriter, r *http.Request) {
	target, err := a.resolveTargetUser(r, true)
	if err != nil {
		a.handleServiceErr(w, err)
		return
	}
	sid, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || sid <= 0 {
		middleware.WriteError(w, http.StatusBadRequest, "Invalid schedule ID")
		return
	}
	var req scheduleReq
	if !decodeStrictJSON(w, r, &req) {
		return
	}
	if err := normalizeScheduleReq(&req); err != nil {
		a.handleServiceErr(w, err)
		return
	}

	res, err := a.Store.DB.Exec(`
		UPDATE schedules
		SET name = ?, enabled = ?, days_of_week = ?, trigger_time = ?, timezone = ?, action = ?, slot_index = ?, last_run_key = ''
		WHERE id = ? AND user_id = ?`,
		req.Name, boolToInt(req.Enabled), req.DaysOfWeek, req.TriggerTime, req.Timezone, req.Action, req.SlotIndex,
		sid, target.ID,
	)
	if err != nil {
		a.handleServiceErr(w, err)
		return
	}
	aff, _ := res.RowsAffected()
	if aff == 0 {
		middleware.WriteError(w, http.StatusNotFound, "Schedule rule not found")
		return
	}
	middleware.WriteJSON(w, http.StatusOK, map[string]string{"status": "updated"})
}

func (a *App) handleMyDeleteSchedule(w http.ResponseWriter, r *http.Request) {
	target, err := a.resolveTargetUser(r, true)
	if err != nil {
		a.handleServiceErr(w, err)
		return
	}
	sid, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || sid <= 0 {
		middleware.WriteError(w, http.StatusBadRequest, "Invalid schedule ID")
		return
	}
	_, err = a.Store.DB.Exec(`DELETE FROM schedules WHERE id = ? AND user_id = ?`, sid, target.ID)
	if err != nil {
		a.handleServiceErr(w, err)
		return
	}
	middleware.WriteJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

// ================= 個人 Webhook API Key 管理 =================

func (a *App) handleMyGetWebhook(w http.ResponseWriter, r *http.Request) {
	target, err := a.resolveTargetUser(r, true)
	if err != nil {
		a.handleServiceErr(w, err)
		return
	}
	middleware.WriteJSON(w, http.StatusOK, map[string]any{
		"webhook_enabled":    target.WebhookEnabled,
		"webhook_key_prefix": target.WebhookKeyPrefix,
		"has_key":            target.WebhookKeyHash != "",
		"endpoint_url":       fmt.Sprintf("https://%s/webhook/v1/trigger", a.Cfg.Env.Domain),
	})
}

func (a *App) handleMyRotateWebhook(w http.ResponseWriter, r *http.Request) {
	target, err := a.resolveTargetUser(r, true)
	if err != nil {
		a.handleServiceErr(w, err)
		return
	}
	rawKey, prefix, hash, err := crypto.GenerateWebhookKey()
	if err != nil {
		a.handleServiceErr(w, err)
		return
	}
	_, err = a.Store.DB.Exec(`
		UPDATE users SET webhook_key_hash = ?, webhook_key_prefix = ?, webhook_enabled = 1 WHERE id = ?`,
		hash, prefix, target.ID,
	)
	if err != nil {
		a.handleServiceErr(w, err)
		return
	}
	middleware.WriteJSON(w, http.StatusOK, map[string]any{
		"status":             "rotated",
		"api_key":            rawKey, // 明文金鑰僅顯示這一次
		"webhook_key_prefix": prefix,
		"webhook_enabled":    true,
		"endpoint_url":       fmt.Sprintf("https://%s/webhook/v1/trigger", a.Cfg.Env.Domain),
	})
}

type patchWebhookReq struct {
	Enabled *bool `json:"enabled"`
	Revoke  bool  `json:"revoke"`
}

func (a *App) handleMyPatchWebhook(w http.ResponseWriter, r *http.Request) {
	target, err := a.resolveTargetUser(r, true)
	if err != nil {
		a.handleServiceErr(w, err)
		return
	}
	var req patchWebhookReq
	if !decodeStrictJSON(w, r, &req) {
		return
	}
	if req.Revoke {
		_, err = a.Store.DB.Exec(`UPDATE users SET webhook_key_hash = '', webhook_key_prefix = '', webhook_enabled = 0 WHERE id = ?`, target.ID)
	} else if req.Enabled != nil {
		_, err = a.Store.DB.Exec(`UPDATE users SET webhook_enabled = ? WHERE id = ?`, boolToInt(*req.Enabled), target.ID)
	}
	if err != nil {
		a.handleServiceErr(w, err)
		return
	}
	middleware.WriteJSON(w, http.StatusOK, map[string]string{"status": "updated"})
}

// ================= 用戶自助修改密碼 =================

type changeMyPasswordReq struct {
	CurrentPassword string `json:"current_password"`
	NewPassword     string `json:"new_password"`
}

func requireSelfSlug(w http.ResponseWriter, r *http.Request, viewer *db.User) bool {
	if reqSlug := strings.TrimSpace(r.URL.Query().Get("slug")); reqSlug != "" && reqSlug != viewer.Slug {
		middleware.WriteError(w, http.StatusForbidden, "This security action is restricted to your own account")
		return false
	}
	return true
}

func (a *App) handleMyChangePassword(w http.ResponseWriter, r *http.Request) {
	viewer := middleware.GetUser(r.Context())
	if viewer == nil {
		middleware.WriteError(w, http.StatusUnauthorized, "Authentication required")
		return
	}
	if !requireSelfSlug(w, r, viewer) {
		return
	}
	var req changeMyPasswordReq
	if !decodeStrictJSON(w, r, &req) {
		return
	}
	curPass, err := cleanStrictText(req.CurrentPassword, 128, "current_password", false)
	if err != nil || !crypto.VerifyPassword(curPass, viewer.PasswordHash) {
		middleware.WriteError(w, http.StatusUnauthorized, "Current password is incorrect")
		return
	}
	newPass, err := cleanStrictText(req.NewPassword, 128, "new_password", false)
	if err != nil {
		a.handleServiceErr(w, err)
		return
	}
	if len([]rune(newPass)) < 6 {
		middleware.WriteError(w, http.StatusBadRequest, "New password must be 6-128 characters")
		return
	}
	if newPass == curPass {
		middleware.WriteError(w, http.StatusBadRequest, "New password must differ from current password")
		return
	}

	pwHash, err := crypto.HashPassword(newPass)
	if err != nil {
		a.handleServiceErr(w, err)
		return
	}
	if _, err := a.Store.DB.Exec(
		`UPDATE users SET password_hash = ?, token_version = token_version + 1 WHERE id = ?`,
		pwHash, viewer.ID,
	); err != nil {
		a.handleServiceErr(w, err)
		return
	}

	a.Store.LogAudit(viewer.ID, viewer.Username, "user_change_password", viewer.Username, "self-service password updated", a.clientIP(r))

	// 為目前瀏覽器重新簽發新版 Web Session Cookie（由 DB 讀取最新 token_version），同時作廢他裝置舊 Session 與方案 B JWT
	if refreshed, rerr := a.Store.GetUserByID(viewer.ID); rerr == nil {
		if tok, serr := a.Crypto.SignToken(refreshed.ID, refreshed.Role, refreshed.TokenVersion, "web", WebSessionTTL); serr == nil {
			a.setSessionCookie(w, r, tok)
		}
	}
	middleware.WriteJSON(w, http.StatusOK, map[string]string{"status": "password_updated"})
}

// ================= 同步真實 Discord 名片外觀 =================

func (a *App) handleMyRefreshDiscordProfile(w http.ResponseWriter, r *http.Request) {
	target, err := a.resolveTargetUser(r, true)
	if err != nil {
		a.handleServiceErr(w, err)
		return
	}
	binding, err := a.Discord.RefreshDiscordProfile(r.Context(), target.ID)
	if err != nil {
		a.handleServiceErr(w, err)
		return
	}
	middleware.WriteJSON(w, http.StatusOK, map[string]any{
		"status":  "refreshed",
		"discord": binding,
	})
}

// ================= 用戶個人自助 TOTP 2FA =================

func (a *App) handleMy2FAStatus(w http.ResponseWriter, r *http.Request) {
	viewer := middleware.GetUser(r.Context())
	if viewer == nil {
		middleware.WriteError(w, http.StatusUnauthorized, "Authentication required")
		return
	}
	if !requireSelfSlug(w, r, viewer) {
		return
	}
	middleware.WriteJSON(w, http.StatusOK, map[string]any{
		"totp_enabled": viewer.TOTPEnabled,
	})
}

func (a *App) handleMy2FASetup(w http.ResponseWriter, r *http.Request) {
	viewer := middleware.GetUser(r.Context())
	if viewer == nil {
		middleware.WriteError(w, http.StatusUnauthorized, "Authentication required")
		return
	}
	if !requireSelfSlug(w, r, viewer) {
		return
	}
	if viewer.TOTPEnabled {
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
	if _, err := a.Store.DB.Exec(`UPDATE users SET totp_secret_enc = ?, totp_enabled = 0 WHERE id = ?`, enc, viewer.ID); err != nil {
		a.handleServiceErr(w, err)
		return
	}
	uri := crypto.BuildOTPAuthURI("DA-UI ("+a.Cfg.Env.Domain+")", viewer.Username, sec)
	middleware.WriteJSON(w, http.StatusOK, map[string]any{
		"secret":      sec,
		"otpauth_uri": uri,
	})
}

func (a *App) handleMy2FAVerify(w http.ResponseWriter, r *http.Request) {
	viewer := middleware.GetUser(r.Context())
	if viewer == nil {
		middleware.WriteError(w, http.StatusUnauthorized, "Authentication required")
		return
	}
	if !requireSelfSlug(w, r, viewer) {
		return
	}
	var req verify2FAReq
	if !decodeStrictJSON(w, r, &req) {
		return
	}
	if viewer.TOTPSecretEnc == "" {
		middleware.WriteError(w, http.StatusBadRequest, "Please initialize 2FA setup first")
		return
	}
	sec, err := a.Crypto.Decrypt(viewer.TOTPSecretEnc)
	if err != nil || !crypto.VerifyTOTP(sec, req.Code, time.Now()) {
		middleware.WriteError(w, http.StatusBadRequest, "Invalid 6-digit verification code; check authenticator clock sync")
		return
	}
	if _, err := a.Store.DB.Exec(`UPDATE users SET totp_enabled = 1 WHERE id = ?`, viewer.ID); err != nil {
		a.handleServiceErr(w, err)
		return
	}
	a.Store.LogAudit(viewer.ID, viewer.Username, "user.2fa_enable", viewer.Username, "Enabled personal TOTP 2FA", a.clientIP(r))
	middleware.WriteJSON(w, http.StatusOK, map[string]any{"status": "enabled", "totp_enabled": true})
}

func (a *App) handleMy2FADisable(w http.ResponseWriter, r *http.Request) {
	viewer := middleware.GetUser(r.Context())
	if viewer == nil {
		middleware.WriteError(w, http.StatusUnauthorized, "Authentication required")
		return
	}
	if !requireSelfSlug(w, r, viewer) {
		return
	}
	var req disable2FAReq
	if !decodeStrictJSON(w, r, &req) {
		return
	}
	if !viewer.TOTPEnabled {
		middleware.WriteError(w, http.StatusBadRequest, "2FA is not currently enabled")
		return
	}
	curPass, perr := cleanStrictText(req.Password, 128, "password", false)
	if perr != nil || !crypto.VerifyPassword(curPass, viewer.PasswordHash) {
		middleware.WriteError(w, http.StatusUnauthorized, "Current password is incorrect")
		return
	}
	sec, err := a.Crypto.Decrypt(viewer.TOTPSecretEnc)
	if err != nil || !crypto.VerifyTOTP(sec, req.Code, time.Now()) {
		middleware.WriteError(w, http.StatusBadRequest, "Invalid 2FA verification code")
		return
	}
	if _, err := a.Store.DB.Exec(`UPDATE users SET totp_enabled = 0, totp_secret_enc = '' WHERE id = ?`, viewer.ID); err != nil {
		a.handleServiceErr(w, err)
		return
	}
	a.Store.LogAudit(viewer.ID, viewer.Username, "user.2fa_disable", viewer.Username, "Disabled personal TOTP 2FA", a.clientIP(r))
	middleware.WriteJSON(w, http.StatusOK, map[string]any{"status": "disabled", "totp_enabled": false})
}

