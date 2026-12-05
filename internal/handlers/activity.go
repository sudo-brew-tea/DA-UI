// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 DA-UI Contributors

package handlers

import (
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/sudo-brew-tea/DA-UI/internal/config"
	"github.com/sudo-brew-tea/DA-UI/internal/middleware"
)

func (a *App) registerActivityRoutes(mux *http.ServeMux) {
	// 頁面與靜態資源（皆掛載於 /activity/ 下，完美適配單一 Discord URL Mapping）
	mux.HandleFunc("GET /activity", a.handleActivityPage)
	mux.HandleFunc("GET /activity/{$}", a.handleActivityPage)
	mux.HandleFunc("GET /activity/assets/png/{filename}", a.ServePNG)
	mux.Handle("GET /activity/shared/", http.StripPrefix("/activity/shared/", a.safeStaticHandler(filepath.Join(a.Cfg.Env.WebDir, "shared"))))
	mux.HandleFunc("GET /activity/{file}", a.handleActivityStaticFile)

	// 公開初始化設定與 OAuth2 免密驗身（不提供任何帳密登入框）
	mux.HandleFunc("GET /activity/api/config", a.handleActivityConfig)
	mux.HandleFunc("POST /activity/api/auth", a.Guard.LimitByIP("activity_auth", 20, time.Minute, a.handleActivityAuth))

	// 受短效記憶體 Bearer JWT 保護的本人遙控 API（嚴格拒絕存取大後臺與其他用戶）
	req := a.Guard.RequireActivityUser
	mux.HandleFunc("GET /activity/api/overview", req(a.handleActivityOverview))
	mux.HandleFunc("PUT /activity/api/instances/{slot}", req(a.handleActivityUpdateInstance))
	mux.HandleFunc("POST /activity/api/instances/{slot}/start", req(a.handleActivityStartInstance))
	mux.HandleFunc("POST /activity/api/instances/{slot}/push", req(a.handleActivityPushInstance))
	mux.HandleFunc("POST /activity/api/instances/{slot}/recreate", req(a.handleActivityRecreateInstance))
	mux.HandleFunc("POST /activity/api/instances/{slot}/stop", req(a.handleActivityStopInstance))
	mux.HandleFunc("POST /activity/api/presence/stop-all", req(a.handleActivityStopAll))
	mux.HandleFunc("GET /activity/api/images", req(a.handleActivityListImages))
	mux.HandleFunc("POST /activity/api/upload/image", a.Guard.LimitByIP("act_upload", 20, time.Minute, req(a.handleActivityUploadImage)))
}

func (a *App) handleActivityPage(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/activity" && strings.TrimSpace(r.URL.Query().Get("frame_id")) == "" {
		target := "/activity/"
		if r.URL.RawQuery != "" {
			target += "?" + r.URL.RawQuery
		}
		http.Redirect(w, r, target, http.StatusFound)
		return
	}
	a.serveWebFile(w, r, "activity/index.html")
}

func (a *App) handleActivityStaticFile(w http.ResponseWriter, r *http.Request) {
	file := r.PathValue("file")
	if file == "" || strings.Contains(file, "/") || strings.Contains(file, "\\") || strings.Contains(file, "..") || strings.HasPrefix(file, ".") {
		middleware.WriteError(w, http.StatusNotFound, "Not Found")
		return
	}
	full := filepath.Join(a.Cfg.Env.WebDir, "activity", file)
	w.Header().Set("Cache-Control", "public, max-age=3600")
	http.ServeFile(w, r, full)
}

func (a *App) handleActivityConfig(w http.ResponseWriter, r *http.Request) {
	d := a.Cfg.Get().DiscordReserved
	middleware.WriteJSON(w, http.StatusOK, map[string]any{
		"version":   config.AppVersion,
		"enabled":   d.RuleBEmbeddedActivity && d.ClientID != "" && d.ClientSecret != "",
		"client_id": d.ClientID,
		"domain":    a.Cfg.Env.Domain,
	})
}

type activityAuthReq struct {
	Code string `json:"code"`
}

func (a *App) handleActivityAuth(w http.ResponseWriter, r *http.Request) {
	var req activityAuthReq
	if !decodeStrictJSON(w, r, &req) {
		return
	}
	res, err := a.Discord.AuthenticateActivity(r.Context(), req.Code)
	if err != nil {
		a.handleServiceErr(w, err)
		return
	}
	middleware.WriteJSON(w, http.StatusOK, res)
}

func (a *App) handleActivityOverview(w http.ResponseWriter, r *http.Request) {
	u := middleware.GetUser(r.Context())
	resp, err := a.buildOverview(r.Context(), u, u)
	if err != nil {
		a.handleServiceErr(w, err)
		return
	}
	middleware.WriteJSON(w, http.StatusOK, resp)
}

func (a *App) handleActivityUpdateInstance(w http.ResponseWriter, r *http.Request) {
	slot, err := parseSlotParam(r)
	if err != nil {
		a.handleServiceErr(w, err)
		return
	}
	var req UpdateInstanceReq
	if !decodeStrictJSON(w, r, &req) {
		return
	}
	u := middleware.GetUser(r.Context())
	res, err := a.updateInstanceCore(r.Context(), u, slot, &req)
	if err != nil {
		a.handleServiceErr(w, err)
		return
	}
	middleware.WriteJSON(w, http.StatusOK, res)
}

func (a *App) handleActivityStartInstance(w http.ResponseWriter, r *http.Request) {
	slot, err := parseSlotParam(r)
	if err != nil {
		a.handleServiceErr(w, err)
		return
	}
	u := middleware.GetUser(r.Context())
	res, err := a.Discord.PushInstance(r.Context(), u.ID, slot, true, true)
	if err != nil {
		a.handleServiceErr(w, err)
		return
	}
	middleware.WriteJSON(w, http.StatusOK, res)
}

func (a *App) handleActivityPushInstance(w http.ResponseWriter, r *http.Request) {
	slot, err := parseSlotParam(r)
	if err != nil {
		a.handleServiceErr(w, err)
		return
	}
	u := middleware.GetUser(r.Context())
	res, err := a.Discord.PushInstance(r.Context(), u.ID, slot, false, false)
	if err != nil {
		a.handleServiceErr(w, err)
		return
	}
	middleware.WriteJSON(w, http.StatusOK, res)
}

func (a *App) handleActivityRecreateInstance(w http.ResponseWriter, r *http.Request) {
	slot, err := parseSlotParam(r)
	if err != nil {
		a.handleServiceErr(w, err)
		return
	}
	u := middleware.GetUser(r.Context())
	res, err := a.Discord.PushInstance(r.Context(), u.ID, slot, false, true)
	if err != nil {
		a.handleServiceErr(w, err)
		return
	}
	middleware.WriteJSON(w, http.StatusOK, res)
}

func (a *App) handleActivityStopInstance(w http.ResponseWriter, r *http.Request) {
	slot, err := parseSlotParam(r)
	if err != nil {
		a.handleServiceErr(w, err)
		return
	}
	u := middleware.GetUser(r.Context())
	if err := a.Discord.StopInstance(r.Context(), u.ID, slot, false); err != nil {
		a.handleServiceErr(w, err)
		return
	}
	middleware.WriteJSON(w, http.StatusOK, map[string]any{"status": "stopped", "slot_index": slot})
}

func (a *App) handleActivityStopAll(w http.ResponseWriter, r *http.Request) {
	u := middleware.GetUser(r.Context())
	_ = a.Discord.StopAllInstances(r.Context(), u.ID, true)
	middleware.WriteJSON(w, http.StatusOK, map[string]string{"status": "all_stopped"})
}

func (a *App) handleActivityListImages(w http.ResponseWriter, r *http.Request) {
	u := middleware.GetUser(r.Context())
	a.writeUserImages(w, u.ID)
}

func (a *App) handleActivityUploadImage(w http.ResponseWriter, r *http.Request) {
	u := middleware.GetUser(r.Context())
	a.uploadImageForUser(w, r, u)
}

