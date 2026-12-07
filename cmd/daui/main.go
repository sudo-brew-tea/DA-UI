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
	log.Printf("[boot] Starting %s ...", config.AppVersion)

	cfgMgr, err := config.Load()
	if err != nil {
		log.Fatalf("[boot] Failed to load configuration: %v", err)
	}

	crySvc, err := crypto.NewService(cfgMgr.Env.DataDir, cfgMgr.Env.MasterKeyEnv)
	if err != nil {
		log.Fatalf("[boot] Failed to initialize master encryption key: %v", err)
	}
	log.Printf("[boot] Master encryption key ready (source: %s)", crySvc.KeySource)

	store, err := db.Open(cfgMgr.Env.DataDir)
	if err != nil {
		log.Fatalf("[boot] Failed to initialize database: %v", err)
	}

	adminUser, plainPass, createdOrReset, err := store.EnsureAdmin(
		cfgMgr.Env.InitAdminUser,
		cfgMgr.Env.InitAdminPass,
		cfgMgr.Env.ForceResetAdmin,
	)
	if err != nil {
		_ = store.Close()
		log.Fatalf("[boot] Failed to initialize administrator account: %v", err)
	}

	if createdOrReset {
		log.Println("==================================================================")
		log.Printf("  %s Initial Setup / Admin Credentials", config.AppVersion)
		log.Printf("  Admin Console URL : https://%s%s", cfgMgr.Env.Domain, cfgMgr.AdminPath())
		log.Printf("  Admin Username    : %s", adminUser)
		log.Printf("  Admin Password    : %s", plainPass)
		log.Println("  (Save these credentials securely; plaintext password will not be printed again)")
		log.Println("==================================================================")
	} else {
		log.Printf("[boot] Admin account ready: %s | Admin URL: https://%s%s", adminUser, cfgMgr.Env.Domain, cfgMgr.AdminPath())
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
		log.Printf("[boot] HTTP server listening on http://%s (domain: %s)", addr, cfgMgr.Env.Domain)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()

	listenFailed := false
	select {
	case <-rootCtx.Done():
		log.Println("[shutdown] Received shutdown signal, stopping gracefully...")
	case sErr := <-errCh:
		listenFailed = true
		log.Printf("[fatal] HTTP server stopped unexpectedly: %v", sErr)
		stopSignal()
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Printf("[shutdown] HTTP server shutdown warning: %v", err)
	}

	<-workerDone
	_, _ = store.DB.Exec(`PRAGMA wal_checkpoint(TRUNCATE);`)
	if err := store.Close(); err != nil {
		log.Printf("[shutdown] Database close warning: %v", err)
	}
	if listenFailed {
		os.Exit(1)
	}
	log.Println("[shutdown] DA-UI stopped cleanly.")
}

