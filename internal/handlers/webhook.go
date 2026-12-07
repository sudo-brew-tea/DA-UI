// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 DA-UI Contributors

package handlers

import (
	"net/http"
	"strings"
	"time"

	"github.com/sudo-brew-tea/DA-UI/internal/crypto"
	"github.com/sudo-brew-tea/DA-UI/internal/db"
	"github.com/sudo-brew-tea/DA-UI/internal/middleware"
	"github.com/sudo-brew-tea/DA-UI/internal/services"
)

func (a *App) registerWebhookRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /webhook/v1/trigger", a.Guard.LimitByIP("webhook", 30, time.Minute, a.handleWebhookTrigger))
}

type webhookTriggerReq struct {
	Action            string  `json:"action"` // start_exclusive (default) | start | push | stop | stop_all | update
	Slot              int     `json:"slot"`   // 1..4 (default 1)
	DisplayTitle      *string `json:"display_title"`
	Details           *string `json:"details"`
	State             *string `json:"state"`
	Platform          *string `json:"platform"`
	ActivityType      *int    `json:"activity_type"`
	LargeImage        *string `json:"large_image"`
	SmallImage        *string `json:"small_image"`
	TimerMode         *string `json:"timer_mode"`
	CountdownEndEpoch *int64  `json:"countdown_end_epoch"`
	PartySize         *int    `json:"party_size"`
	PartyMax          *int    `json:"party_max"`
}

func (a *App) handleWebhookTrigger(w http.ResponseWriter, r *http.Request) {
	rawKey := strings.TrimSpace(r.Header.Get("X-API-Key"))
	if rawKey == "" {
		auth := strings.TrimSpace(r.Header.Get("Authorization"))
		if strings.HasPrefix(auth, "Bearer ") {
			rawKey = strings.TrimSpace(strings.TrimPrefix(auth, "Bearer "))
		}
	}
	if rawKey == "" {
		middleware.WriteError(w, http.StatusUnauthorized, "Missing Webhook API Key (provide X-API-Key or Authorization: Bearer)")
		return
	}

	u, err := a.Store.GetUserByWebhookHash(crypto.HashAPIKey(rawKey))
	if err != nil {
		middleware.WriteError(w, http.StatusUnauthorized, "Invalid or disabled Webhook API Key")
		return
	}

	var req webhookTriggerReq
	if !decodeStrictJSON(w, r, &req) {
		return
	}

	action := strings.ToLower(strings.TrimSpace(req.Action))
	if action == "" {
		action = "start_exclusive"
	}
	slot := req.Slot
	if slot == 0 {
		slot = 1
	}
	if slot < 1 || slot > db.TotalPresetSlots {
		middleware.WriteError(w, http.StatusBadRequest, "Invalid preset slot (1-4)")
		return
	}

	if action == "stop_all" {
		_ = a.Discord.StopAllInstances(r.Context(), u.ID, true)
		middleware.WriteJSON(w, http.StatusOK, map[string]any{"status": "all_stopped"})
		return
	}
	if action == "stop" {
		if err := a.Discord.StopInstance(r.Context(), u.ID, slot, false); err != nil {
			a.handleServiceErr(w, err)
			return
		}
		middleware.WriteJSON(w, http.StatusOK, map[string]any{"status": "stopped", "slot": slot})
		return
	}

	// 若帶入快速覆寫欄位，先更新該預設檔再觸發動作
	needRecreate := false
	if hasWebhookOverrides(&req) {
		inst, gerr := a.Discord.GetInstance(u.ID, slot)
		if gerr != nil {
			middleware.WriteError(w, http.StatusNotFound, "Preset slot not found")
			return
		}
		maxLen := a.Cfg.Get().Limits.MaxTextLen
		newTitle := inst.DisplayTitle
		newDetails := inst.Details
		newState := inst.State
		newPlat := inst.Platform
		newType := inst.ActivityType
		newLarge := inst.LargeImage
		newSmall := inst.SmallImage
		newTimer := inst.TimerMode
		newEnd := inst.CountdownEndEpoch
		newPSize := inst.PartySize
		newPMax := inst.PartyMax

		if req.DisplayTitle != nil {
			v, verr := cleanStrictText(*req.DisplayTitle, maxLen, "display_title", false)
			if verr != nil {
				a.handleServiceErr(w, verr)
				return
			}
			newTitle = v
		}
		if req.Details != nil {
			v, verr := cleanStrictText(*req.Details, maxLen, "details", true)
			if verr != nil {
				a.handleServiceErr(w, verr)
				return
			}
			newDetails = v
		}
		if req.State != nil {
			v, verr := cleanStrictText(*req.State, maxLen, "state", true)
			if verr != nil {
				a.handleServiceErr(w, verr)
				return
			}
			newState = v
		}
		if req.Platform != nil {
			p := strings.ToLower(strings.TrimSpace(*req.Platform))
			if !services.AllowedPlatforms[p] {
				middleware.WriteError(w, http.StatusBadRequest, "Invalid platform")
				return
			}
			if p != inst.Platform {
				needRecreate = true
			}
			newPlat = p
		}
		if req.ActivityType != nil {
			if !services.AllowedActivityTypes[*req.ActivityType] {
				middleware.WriteError(w, http.StatusBadRequest, "Invalid activity_type")
				return
			}
			if *req.ActivityType != inst.ActivityType {
				needRecreate = true
			}
			newType = *req.ActivityType
		}
		if req.LargeImage != nil {
			ref, verr := services.ValidateImageRef(*req.LargeImage)
			if verr != nil {
				middleware.WriteError(w, http.StatusBadRequest, verr.Error())
				return
			}
			if services.IsValidLocalPNGName(ref) && ref != inst.LargeImage && !a.Images.UserOwnsImage(u.ID, ref) {
				middleware.WriteError(w, http.StatusForbidden, "Cannot reference a local image that does not belong to your library")
				return
			}
			newLarge = ref
		}
		if req.SmallImage != nil {
			ref, verr := services.ValidateImageRef(*req.SmallImage)
			if verr != nil {
				middleware.WriteError(w, http.StatusBadRequest, verr.Error())
				return
			}
			if services.IsValidLocalPNGName(ref) && ref != inst.SmallImage && !a.Images.UserOwnsImage(u.ID, ref) {
				middleware.WriteError(w, http.StatusForbidden, "Cannot reference a local image that does not belong to your library")
				return
			}
			newSmall = ref
		}
		if req.TimerMode != nil {
			tm := strings.ToLower(strings.TrimSpace(*req.TimerMode))
			if !services.AllowedTimerModes[tm] {
				middleware.WriteError(w, http.StatusBadRequest, "Invalid timer_mode")
				return
			}
			newTimer = tm
		}
		if req.CountdownEndEpoch != nil {
			newEnd = *req.CountdownEndEpoch
		}
		if req.PartySize != nil {
			newPSize = *req.PartySize
		}
		if req.PartyMax != nil {
			newPMax = *req.PartyMax
		}
		if newPSize < 0 || newPMax < 0 || newPMax > 999 || (newPSize > 0 && newPMax < newPSize) {
			middleware.WriteError(w, http.StatusBadRequest, "Invalid party size settings")
			return
		}

		_, err = a.Store.DB.Exec(`
			UPDATE user_instances
			SET display_title = ?, details = ?, state = ?, platform = ?, activity_type = ?,
			    large_image = ?, small_image = ?, timer_mode = ?, countdown_end_epoch = ?,
			    party_size = ?, party_max = ?, updated_at = ?
			WHERE user_id = ? AND slot_index = ?`,
			newTitle, newDetails, newState, newPlat, newType,
			newLarge, newSmall, newTimer, newEnd, newPSize, newPMax, db.UTCNow(),
			u.ID, slot,
		)
		if err != nil {
			a.handleServiceErr(w, err)
			return
		}
	}

	switch action {
	case "start_exclusive":
		res, perr := a.Discord.StartSlotExclusive(r.Context(), u.ID, slot)
		if perr != nil {
			a.handleServiceErr(w, perr)
			return
		}
		middleware.WriteJSON(w, http.StatusOK, res)
	case "start":
		res, perr := a.Discord.PushInstance(r.Context(), u.ID, slot, true, true)
		if perr != nil {
			a.handleServiceErr(w, perr)
			return
		}
		middleware.WriteJSON(w, http.StatusOK, res)
	case "push":
		res, perr := a.Discord.PushInstance(r.Context(), u.ID, slot, false, needRecreate)
		if perr != nil {
			a.handleServiceErr(w, perr)
			return
		}
		middleware.WriteJSON(w, http.StatusOK, res)
	case "update":
		inst, _ := a.Discord.GetInstance(u.ID, slot)
		if inst != nil && inst.KeepaliveActive && inst.IsEnabled {
			res, perr := a.Discord.PushInstance(r.Context(), u.ID, slot, false, needRecreate)
			if perr != nil {
				a.handleServiceErr(w, perr)
				return
			}
			middleware.WriteJSON(w, http.StatusOK, res)
			return
		}
		middleware.WriteJSON(w, http.StatusOK, map[string]any{"status": "updated", "slot": slot})
	default:
		middleware.WriteError(w, http.StatusBadRequest, "Unsupported action (allowed: start_exclusive, start, push, stop, stop_all, or update)")
	}
}

func hasWebhookOverrides(req *webhookTriggerReq) bool {
	return req.DisplayTitle != nil || req.Details != nil || req.State != nil ||
		req.Platform != nil || req.ActivityType != nil ||
		req.LargeImage != nil || req.SmallImage != nil ||
		req.TimerMode != nil || req.CountdownEndEpoch != nil ||
		req.PartySize != nil || req.PartyMax != nil
}

