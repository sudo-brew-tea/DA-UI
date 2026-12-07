// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 DA-UI Contributors

package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/sudo-brew-tea/DA-UI/internal/config"
	"github.com/sudo-brew-tea/DA-UI/internal/crypto"
	"github.com/sudo-brew-tea/DA-UI/internal/db"
	"github.com/sudo-brew-tea/DA-UI/internal/handlers"
	"github.com/sudo-brew-tea/DA-UI/internal/middleware"
	"github.com/sudo-brew-tea/DA-UI/internal/services"
)

func main() {
	log.SetFlags(log.LstdFlags | log.LUTC)
	log.Printf("[boot] 正在啟動 %s ...", config.AppVersion)

	cfgMgr, err := config.Load()
	if err != nil {
		log.Fatalf("[boot] 載入設定失敗: %v", err)
	}

	crySvc, err := crypto.NewService(cfgMgr.Env.DataDir, cfgMgr.Env.MasterKeyEnv)
	if err != nil {
		log.Fatalf("[boot] 初始化加密金鑰失敗: %v", err)
	}
	log.Printf("[boot] 主加密金鑰已就緒（來源：%s）", crySvc.KeySource)

	store, err := db.Open(cfgMgr.Env.DataDir)
	if err != nil {
		log.Fatalf("[boot] 初始化資料庫失敗: %v", err)
	}

	adminUser, plainPass, createdOrReset, err := store.EnsureAdmin(
		cfgMgr.Env.InitAdminUser,
		cfgMgr.Env.InitAdminPass,
		cfgMgr.Env.ForceResetAdmin,
	)
	if err != nil {
		_ = store.Close()
		log.Fatalf("[boot] 初始化管理員帳號失敗: %v", err)
	}

	if createdOrReset {
		log.Println("==================================================================")
		log.Printf("  %s 首次啟動／管理員帳號初始化資訊", config.AppVersion)
		log.Printf("  大後臺登入網址：https://%s%s", cfgMgr.Env.Domain, cfgMgr.AdminPath())
		log.Printf("  管理員帳號    ：%s", adminUser)
		log.Printf("  管理員密碼    ：%s", plainPass)
		log.Println("  （請妥善保存此憑證，後續啟動將不再重複印出明文密碼）")
		log.Println("==================================================================")
	} else {
		log.Printf("[boot] 管理員帳號已就緒：%s | 大後臺入口：https://%s%s", adminUser, cfgMgr.Env.Domain, cfgMgr.AdminPath())
	}

	rootCtx, stopSignal := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stopSignal()

	limiter := middleware.NewRateLimiter(rootCtx, middleware.DefaultMaxBuckets)
	guard := middleware.NewGuard(cfgMgr, store, crySvc, limiter)
	imgSvc := services.NewImageService(cfgMgr, store)
	dcSvc := services.NewDiscordService(cfgMgr, store, crySvc)
	worker := services.NewWorker(cfgMgr, store, dcSvc, services.DefaultWorkerConcurrency)

	app := handlers.NewApp(cfgMgr, store, crySvc, guard, dcSvc, imgSvc)
	mux := http.NewServeMux()
	app.RegisterRoutes(mux)

	// 動態匹配大後臺隱藏路徑（支援於 root_config.json 修改後即時生效，且 admin/app.js 僅經密徑提供）
	dynamicRouter := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ap := cfgMgr.AdminPath()
		if r.Method == http.MethodGet && ap != "" {
			if r.URL.Path == ap || r.URL.Path == ap+"/" {
				app.ServeAdminPage(w, r)
				return
			}
			if r.URL.Path == ap+"/app.js" {
				app.ServeAdminJS(w, r)
				return
			}
		}
		mux.ServeHTTP(w, r)
	})

	addr := cfgMgr.Env.ListenHost + ":" + cfgMgr.Env.ListenPort
	srv := &http.Server{
		Addr:              addr,
		Handler:           guard.SecurityAndSizeGuard(dynamicRouter),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	workerDone := make(chan struct{})
	go func() {
		defer close(workerDone)
		worker.Run(rootCtx)
	}()

	errCh := make(chan error, 1)
	go func() {
		log.Printf("[boot] HTTP 服務已監聽於 http://%s（網域：%s）", addr, cfgMgr.Env.Domain)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()

	listenFailed := false
	select {
	case <-rootCtx.Done():
		log.Println("[shutdown] 收到停機訊號，開始優雅關閉...")
	case sErr := <-errCh:
		listenFailed = true
		log.Printf("[fatal] HTTP 服務異常中止: %v", sErr)
		stopSignal()
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Printf("[shutdown] HTTP 服務關閉警告: %v", err)
	}

	<-workerDone
	_, _ = store.DB.Exec(`PRAGMA wal_checkpoint(TRUNCATE);`)
	if err := store.Close(); err != nil {
		log.Printf("[shutdown] 資料庫關閉警告: %v", err)
	}
	if listenFailed {
		os.Exit(1)
	}
	log.Println("[shutdown] DA-UI 已安全停機。")
}

