// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 DA-UI Contributors

package services

import (
	"context"
	"fmt"
	"log"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/sudo-brew-tea/DA-UI/internal/config"
	"github.com/sudo-brew-tea/DA-UI/internal/db"
)

const (
	DefaultWorkerConcurrency = 8
	KeepaliveTickInterval    = 15 * time.Second
	ScheduleTickInterval     = 20 * time.Second
)

type Worker struct {
	Cfg      *config.Manager
	Store    *db.Store
	Discord  *DiscordService
	sem      chan struct{}
	inFlight sync.Map // key: "uid:slot" -> struct{}
	wg       sync.WaitGroup
}

func NewWorker(cfg *config.Manager, store *db.Store, discord *DiscordService, maxConcurrency int) *Worker {
	if maxConcurrency <= 0 {
		maxConcurrency = DefaultWorkerConcurrency
	}
	return &Worker{
		Cfg:     cfg,
		Store:   store,
		Discord: discord,
		sem:     make(chan struct{}, maxConcurrency),
	}
}

// Run 啟動背景保活與時段排程迴圈，並於 ctx 取消時等待進行中的請求安全收尾。
func (w *Worker) Run(ctx context.Context) {
	kaTicker := time.NewTicker(KeepaliveTickInterval)
	schTicker := time.NewTicker(ScheduleTickInterval)
	defer kaTicker.Stop()
	defer schTicker.Stop()

	for {
		select {
		case <-ctx.Done():
			w.wg.Wait()
			return
		case <-kaTicker.C:
			w.tickKeepalive(ctx)
		case <-schTicker.C:
			w.tickSchedules(ctx)
		}
	}
}

func (w *Worker) tickKeepalive(ctx context.Context) {
	dcfg := w.Cfg.Get().DiscordReserved
	if !dcfg.RuleAWebLinking || dcfg.ClientID == "" || dcfg.ClientSecret == "" {
		return
	}

	now := time.Now().Unix()
	_, _ = w.Store.DB.Exec(`DELETE FROM oauth_states WHERE expires_at < ?`, now)

	rows, err := w.Store.DB.Query(`
		SELECT i.user_id, i.slot_index
		FROM user_instances i
		JOIN users u ON u.id = i.user_id
		JOIN discord_bindings b ON b.user_id = i.user_id
		WHERE u.is_active = 1
		  AND i.is_enabled = 1
		  AND i.keepalive_active = 1
		  AND (
		      (i.next_push_epoch > 0 AND i.next_push_epoch <= ?)
		      OR (i.next_push_epoch = 0 AND (? - i.last_push_epoch) >= ?)
		  )`, now, now, dcfg.KeepaliveIntervalSec)
	if err != nil {
		log.Printf("[worker] Failed to query due keepalive instances: %v", err)
		return
	}

	type job struct {
		uid  int64
		slot int
	}
	var jobs []job
	for rows.Next() {
		var j job
		if err := rows.Scan(&j.uid, &j.slot); err == nil {
			jobs = append(jobs, j)
		}
	}
	_ = rows.Close()

	for _, j := range jobs {
		key := fmt.Sprintf("%d:%d", j.uid, j.slot)
		if _, loaded := w.inFlight.LoadOrStore(key, struct{}{}); loaded {
			continue
		}

		// 若所有 worker 槽位已滿則留待下個 15 秒週期，避免堆積過多 Goroutine
		select {
		case w.sem <- struct{}{}:
		case <-ctx.Done():
			w.inFlight.Delete(key)
			return
		default:
			w.inFlight.Delete(key)
			continue
		}

		w.wg.Add(1)
		go func(uid int64, slot int, k string) {
			defer w.wg.Done()
			defer func() {
				<-w.sem
				w.inFlight.Delete(k)
			}()
			reqCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
			defer cancel()
			if _, err := w.Discord.PushInstance(reqCtx, uid, slot, false, false); err != nil {
				// 錯誤已記錄於資料庫 last_error，此處僅留輕量日誌便於排查
				log.Printf("[worker] keepalive uid=%d slot=%d: %v", uid, slot, err)
			}
		}(j.uid, j.slot, key)
	}
}

func (w *Worker) tickSchedules(ctx context.Context) {
	dcfg := w.Cfg.Get().DiscordReserved
	if !dcfg.RuleAWebLinking || dcfg.ClientID == "" || dcfg.ClientSecret == "" {
		return
	}

	rows, err := w.Store.DB.Query(`
		SELECT s.id, s.user_id, s.name, s.enabled, s.days_of_week, s.trigger_time,
		       s.timezone, s.action, s.slot_index, s.last_run_key, s.created_at
		FROM schedules s
		JOIN users u ON u.id = s.user_id
		JOIN discord_bindings b ON b.user_id = s.user_id
		WHERE s.enabled = 1 AND u.is_active = 1`)
	if err != nil {
		log.Printf("[worker] Failed to load schedules: %v", err)
		return
	}

	var list []db.Schedule
	for rows.Next() {
		var s db.Schedule
		var en int
		if err := rows.Scan(
			&s.ID, &s.UserID, &s.Name, &en, &s.DaysOfWeek, &s.TriggerTime,
			&s.Timezone, &s.Action, &s.SlotIndex, &s.LastRunKey, &s.CreatedAt,
		); err == nil {
			s.Enabled = en != 0
			list = append(list, s)
		}
	}
	_ = rows.Close()

	nowUTC := time.Now().UTC()
	for _, sc := range list {
		loc, err := time.LoadLocation(strings.TrimSpace(sc.Timezone))
		if err != nil || loc == nil {
			loc = time.UTC
		}
		nowLocal := nowUTC.In(loc)

		if !matchDayOfWeek(sc.DaysOfWeek, int(nowLocal.Weekday())) {
			continue
		}
		if nowLocal.Format("15:04") != strings.TrimSpace(sc.TriggerTime) {
			continue
		}
		runKey := nowLocal.Format("2006-01-02 15:04")
		if sc.LastRunKey == runKey {
			continue
		}

		// 原子鎖定本分鐘執行權，避免重複觸發
		res, err := w.Store.DB.Exec(`
			UPDATE schedules SET last_run_key = ? WHERE id = ? AND last_run_key != ?`,
			runKey, sc.ID, runKey,
		)
		if err != nil {
			continue
		}
		aff, _ := res.RowsAffected()
		if aff == 0 {
			continue
		}

		select {
		case w.sem <- struct{}{}:
		case <-ctx.Done():
			return
		}

		w.wg.Add(1)
		go func(rule db.Schedule) {
			defer w.wg.Done()
			defer func() { <-w.sem }()

			reqCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
			defer cancel()

			var execErr error
			switch rule.Action {
			case "start_exclusive":
				_, execErr = w.Discord.StartSlotExclusive(reqCtx, rule.UserID, rule.SlotIndex)
			case "start_slot":
				_, execErr = w.Discord.PushInstance(reqCtx, rule.UserID, rule.SlotIndex, true, true)
			case "stop_slot":
				execErr = w.Discord.StopInstance(reqCtx, rule.UserID, rule.SlotIndex, true)
			case "stop_all":
				execErr = w.Discord.StopAllInstances(reqCtx, rule.UserID, true)
			}
			if execErr != nil {
				log.Printf("[schedule] id=%d uid=%d action=%s slot=%d error: %v",
					rule.ID, rule.UserID, rule.Action, rule.SlotIndex, execErr)
			}
		}(sc)
	}
}

func matchDayOfWeek(csvDays string, weekday int) bool {
	parts := strings.Split(csvDays, ",")
	want := strconv.Itoa(weekday)
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
	}
	return slices.Contains(parts, want)
}

