// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 DA-UI Contributors

package middleware

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/sudo-brew-tea/DA-UI/internal/config"
	"github.com/sudo-brew-tea/DA-UI/internal/crypto"
	"github.com/sudo-brew-tea/DA-UI/internal/db"
)

const (
	CookieName         = "daui_session"
	DefaultJSONLimit   = 32 * 1024  // 32 KB
	PortalHTMLLimit    = 256 * 1024 // 256 KB
	DefaultMaxBuckets  = 10000
)

type ctxKey int

const (
	ctxUserKey ctxKey = iota + 1
	ctxScopeKey
)

// GetUser 從 Request Context 取得已驗證的用戶資訊。
func GetUser(ctx context.Context) *db.User {
	u, _ := ctx.Value(ctxUserKey).(*db.User)
	return u
}

// GetAuthScope 取得認證來源作用域（"web" 或 "activity"）。
func GetAuthScope(ctx context.Context) string {
	s, _ := ctx.Value(ctxScopeKey).(string)
	return s
}

// WriteJSON 統一輸出 JSON 回應。
func WriteJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// WriteError 統一輸出標準錯誤 JSON。
func WriteError(w http.ResponseWriter, status int, detail string) {
	WriteJSON(w, status, map[string]string{"detail": detail})
}

// IsBodyTooLarge 判斷讀取錯誤是否由 MaxBytesReader 防溢出保護觸發。
func IsBodyTooLarge(err error) bool {
	var maxErr *http.MaxBytesError
	return errors.As(err, &maxErr)
}

// ClientIP 取得客戶端真實 IP（僅在信任反代時讀取 X-Real-IP / X-Forwarded-For）。
func ClientIP(r *http.Request, trustProxy bool) string {
	if trustProxy {
		if xri := strings.TrimSpace(r.Header.Get("X-Real-IP")); xri != "" {
			if ip := net.ParseIP(xri); ip != nil {
				return ip.String()
			}
		}
		if xff := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); xff != "" {
			first := strings.TrimSpace(strings.Split(xff, ",")[0])
			if ip := net.ParseIP(first); ip != nil {
				return ip.String()
			}
		}
	}
	host, _, err := net.SplitHostPort(strings.TrimSpace(r.RemoteAddr))
	if err == nil && host != "" {
		return host
	}
	return strings.TrimSpace(r.RemoteAddr)
}

// ================= 固定容量滑動視窗限流器（杜絕記憶體洩漏） =================

type rateEntry struct {
	hits     []int64
	lastSeen int64
}

// RateLimiter 提供併發安全、具硬容量上限與定期回收機制的頻率限制器。
type RateLimiter struct {
	mu         sync.Mutex
	entries    map[string]*rateEntry
	maxEntries int
}

func NewRateLimiter(ctx context.Context, maxEntries int) *RateLimiter {
	if maxEntries <= 0 {
		maxEntries = DefaultMaxBuckets
	}
	rl := &RateLimiter{
		entries:    make(map[string]*rateEntry, 256),
		maxEntries: maxEntries,
	}
	go rl.cleanupLoop(ctx)
	return rl
}

func (rl *RateLimiter) cleanupLoop(ctx context.Context) {
	ticker := time.NewTicker(2 * time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			cutoff := time.Now().Add(-10 * time.Minute).Unix()
			rl.mu.Lock()
			for k, e := range rl.entries {
				if e.lastSeen < cutoff {
					delete(rl.entries, k)
				}
			}
			rl.mu.Unlock()
		}
	}
}

// Allow 檢查指定鍵值在 window 內是否未超過 limit 次請求。
func (rl *RateLimiter) Allow(key string, limit int, window time.Duration) bool {
	now := time.Now().Unix()
	winSec := int64(window.Seconds())
	if winSec < 1 {
		winSec = 1
	}

	rl.mu.Lock()
	defer rl.mu.Unlock()

	e, ok := rl.entries[key]
	if !ok {
		if len(rl.entries) >= rl.maxEntries {
			rl.evictLocked(now - winSec)
		}
		e = &rateEntry{hits: make([]int64, 0, minInt(limit, 32))}
		rl.entries[key] = e
	}

	kept := e.hits[:0]
	for _, ts := range e.hits {
		if now-ts < winSec {
			kept = append(kept, ts)
		}
	}
	e.hits = kept
	e.lastSeen = now

	if len(e.hits) >= limit {
		return false
	}
	e.hits = append(e.hits, now)
	return true
}

func (rl *RateLimiter) evictLocked(cutoff int64) {
	for k, e := range rl.entries {
		if e.lastSeen < cutoff {
			delete(rl.entries, k)
		}
	}
	// 若仍滿載，批次淘汰最早未活躍的鍵值以確保記憶體硬上限
	if len(rl.entries) >= rl.maxEntries {
		targetDrop := rl.maxEntries / 5
		if targetDrop < 1 {
			targetDrop = 1
		}
		for k := range rl.entries {
			delete(rl.entries, k)
			targetDrop--
			if targetDrop == 0 {
				break
			}
		}
	}
}

// ================= 中間件組合器 =================

type Guard struct {
	Cfg     *config.Manager
	Store   *db.Store
	Crypto  *crypto.Service
	Limiter *RateLimiter
}

func NewGuard(cfg *config.Manager, store *db.Store, cry *crypto.Service, limiter *RateLimiter) *Guard {
	return &Guard{
		Cfg:     cfg,
		Store:   store,
		Crypto:  cry,
		Limiter: limiter,
	}
}

// SecurityAndSizeGuard 套用分路徑安全標頭與串流 Body 大小硬攔截。
func (g *Guard) SecurityAndSizeGuard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path

		// 1. 通用防嗅探與來源保護標頭
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")

		// 2. 分路徑 iframe 控制：僅 /activity 放行 Discord 官方沙盒，其餘嚴格封鎖防點擊劫持
		if path == "/activity" || strings.HasPrefix(path, "/activity/") {
			w.Header().Set(
				"Content-Security-Policy",
				"frame-ancestors https://discord.com https://*.discord.com https://*.discordsays.com;",
			)
		} else if path == "/" {
			w.Header().Set("X-Frame-Options", "SAMEORIGIN")
		} else {
			w.Header().Set("X-Frame-Options", "DENY")
		}

		// 3. 依路徑計算 Body 上限
		limit := g.bodyLimitForPath(path)
		if r.ContentLength > limit {
			WriteError(w, http.StatusRequestEntityTooLarge, "Request body exceeds size limit")
			return
		}
		if r.Header.Get("Content-Length") != "" {
			if cl, err := strconv.ParseInt(strings.TrimSpace(r.Header.Get("Content-Length")), 10, 64); err != nil || cl < 0 {
				WriteError(w, http.StatusBadRequest, "Invalid Content-Length header")
				return
			} else if cl > limit {
				WriteError(w, http.StatusRequestEntityTooLarge, "Request body exceeds size limit")
				return
			}
		}

		r.Body = http.MaxBytesReader(w, r.Body, limit)
		next.ServeHTTP(w, r)
	})
}

func (g *Guard) bodyLimitForPath(path string) int64 {
	cfg := g.Cfg.Get()
	switch {
	case strings.Contains(path, "/upload/image") || strings.Contains(path, "/upload/png"):
		mb := cfg.Limits.MaxImageMB
		if mb < 1 {
			mb = 4
		}
		return int64(mb)*1024*1024 + 512*1024
	case path == "/api/admin/root-config":
		return config.MaxRootConfigBytes
	case path == "/api/admin/portal":
		return PortalHTMLLimit
	default:
		return DefaultJSONLimit
	}
}

// LimitByIP 對敏感端點（登入、上傳、Webhook、方案 B 驗身）施加固定容量頻率限制。
func (g *Guard) LimitByIP(prefix string, limit int, window time.Duration, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ip := ClientIP(r, g.Cfg.Env.TrustProxy)
		if !g.Limiter.Allow(prefix+":"+ip, limit, window) {
			WriteError(w, http.StatusTooManyRequests, "Too many requests, please try again later")
			return
		}
		next(w, r)
	}
}

// ResolveWebUser 從 HttpOnly Cookie 驗證網頁 Session 並核對即時 token_version。
func (g *Guard) ResolveWebUser(r *http.Request) *db.User {
	ck, err := r.Cookie(CookieName)
	if err != nil || strings.TrimSpace(ck.Value) == "" {
		return nil
	}
	claims, err := g.Crypto.VerifyToken(ck.Value, "web")
	if err != nil {
		return nil
	}
	u, err := g.Store.GetUserByID(claims.UserID)
	if err != nil || !u.IsActive || u.TokenVersion != claims.TokenVersion {
		return nil
	}
	return u
}

// RequireWebUser 要求有效的網頁登入 Session。
func (g *Guard) RequireWebUser(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		u := g.ResolveWebUser(r)
		if u == nil {
			WriteError(w, http.StatusUnauthorized, "Authentication required")
			return
		}
		ctx := context.WithValue(r.Context(), ctxUserKey, u)
		ctx = context.WithValue(ctx, ctxScopeKey, "web")
		next(w, r.WithContext(ctx))
	}
}

// RequireAdmin 僅允許網頁端管理員存取大後臺（完全阻擋方案 B Token 跨權）。
func (g *Guard) RequireAdmin(next http.HandlerFunc) http.HandlerFunc {
	return g.RequireWebUser(func(w http.ResponseWriter, r *http.Request) {
		u := GetUser(r.Context())
		if u == nil || u.Role != "admin" || GetAuthScope(r.Context()) != "web" {
			WriteError(w, http.StatusForbidden, "Administrator access required")
			return
		}
		next(w, r)
	})
}

// RequireActivityUser 專供方案 B（Discord 內嵌活動）使用，僅驗證記憶體短效 Bearer JWT。
func (g *Guard) RequireActivityUser(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !g.Cfg.Get().DiscordReserved.RuleBEmbeddedActivity {
			WriteError(w, http.StatusForbidden, "Rule B (Discord Embedded Activity Remote) is not enabled")
			return
		}
		auth := strings.TrimSpace(r.Header.Get("Authorization"))
		if !strings.HasPrefix(auth, "Bearer ") {
			WriteError(w, http.StatusUnauthorized, "Missing Activity authentication token")
			return
		}
		rawTok := strings.TrimSpace(strings.TrimPrefix(auth, "Bearer "))
		claims, err := g.Crypto.VerifyToken(rawTok, "activity")
		if err != nil {
			WriteError(w, http.StatusUnauthorized, "Activity token is invalid or expired; please reopen the Activity")
			return
		}
		u, err := g.Store.GetUserByID(claims.UserID)
		if err != nil || !u.IsActive || u.TokenVersion != claims.TokenVersion {
			WriteError(w, http.StatusUnauthorized, "Account disabled or session revoked")
			return
		}
		ctx := context.WithValue(r.Context(), ctxUserKey, u)
		ctx = context.WithValue(ctx, ctxScopeKey, "activity")
		next(w, r.WithContext(ctx))
	}
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

