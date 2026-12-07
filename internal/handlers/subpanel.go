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

	// 用戶自助修改本人密碼（不允許透過 ?slug= 跨帳號修改）
	mux.HandleFunc("POST /api/my/password", a.Guard.LimitByIP("my_pw", 10, time.Minute, req(a.handleMyChangePassword)))
}

func (a *App) handleSubpanelPage(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	if !slugRe.MatchString(slug) {
		middleware.WriteError(w, http.StatusNotFound, "無效的小後臺路徑")
		return
	}
	u, err := a.Store.GetUserBySlug(slug)
	if err != nil || !u.IsActive {
		middleware.WriteError(w, http.StatusNotFound, "找不到該小後臺或已被管理員停用")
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
		middleware.WriteError(w, http.StatusBadRequest, "無法解析上傳表單或檔案過大")
		return
	}
	file, hdr, err := r.FormFile("file")
	if err != nil {
		middleware.WriteError(w, http.StatusBadRequest, "請先選擇圖片檔案（PNG / JPG / WebP）")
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
		return &services.APIError{StatusCode: 400, Message: "觸發時間必須為 24 小時制 HH:MM（例如 09:30 或 23:00）"}
	}
	req.TriggerTime = strings.TrimSpace(req.TriggerTime)

	tz := strings.TrimSpace(req.Timezone)
	if tz == "" {
		tz = "Asia/Taipei"
	}
	if _, err := time.LoadLocation(tz); err != nil {
		return &services.APIError{StatusCode: 400, Message: "無效的時區名稱（例如 Asia/Taipei、Asia/Shanghai、UTC）"}
	}
	req.Timezone = tz

	if !allowedScheduleActions[req.Action] {
		return &services.APIError{StatusCode: 400, Message: "無效的排程動作"}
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
			return &services.APIError{StatusCode: 400, Message: "星期格式無效（僅允許 0~6，0 代表週日）"}
		}
		if !seen[d] {
			seen[d] = true
			days = append(days, d)
		}
	}
	if len(days) == 0 {
		return &services.APIError{StatusCode: 400, Message: "請至少勾選一天"}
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
		middleware.WriteError(w, http.StatusBadRequest, fmt.Sprintf("排程規則已達上限（最多 %d 筆）", MaxSchedulesPerUser))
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
		middleware.WriteError(w, http.StatusBadRequest, "無效的排程 ID")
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
		middleware.WriteError(w, http.StatusNotFound, "找不到該排程規則")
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
		middleware.WriteError(w, http.StatusBadRequest, "無效的排程 ID")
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

func (a *App) handleMyChangePassword(w http.ResponseWriter, r *http.Request) {
	viewer := middleware.GetUser(r.Context())
	if viewer == nil {
		middleware.WriteError(w, http.StatusUnauthorized, "請先登入")
		return
	}
	var req changeMyPasswordReq
	if !decodeStrictJSON(w, r, &req) {
		return
	}
	if !crypto.VerifyPassword(req.CurrentPassword, viewer.PasswordHash) {
		middleware.WriteError(w, http.StatusUnauthorized, "目前密碼不正確")
		return
	}
	if len(req.NewPassword) < 6 || len(req.NewPassword) > 128 || strings.ContainsRune(req.NewPassword, '\x00') {
		middleware.WriteError(w, http.StatusBadRequest, "新密碼長度須為 6 ~ 128 字元且不可包含空字元")
		return
	}
	if req.NewPassword == req.CurrentPassword {
		middleware.WriteError(w, http.StatusBadRequest, "新密碼不可與目前密碼相同")
		return
	}

	pwHash, err := crypto.HashPassword(req.NewPassword)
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

	// 為目前瀏覽器重新簽發新版 Web Session Cookie，同時立即作廢其他裝置的舊 Session 與方案 B JWT
	newTV := viewer.TokenVersion + 1
	if tok, serr := a.Crypto.SignToken(viewer.ID, viewer.Role, newTV, "web", WebSessionTTL); serr == nil {
		a.setSessionCookie(w, r, tok)
	}
	middleware.WriteJSON(w, http.StatusOK, map[string]string{"status": "password_updated"})
}

