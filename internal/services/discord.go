// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 DA-UI Contributors

package services

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"math/rand/v2"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/sudo-brew-tea/DA-UI/internal/config"
	"github.com/sudo-brew-tea/DA-UI/internal/crypto"
	"github.com/sudo-brew-tea/DA-UI/internal/db"
)

const (
	DiscordAuthorizeURL  = "https://discord.com/oauth2/authorize"
	DiscordTokenURL      = "https://discord.com/api/oauth2/token"
	DiscordRevokeURL     = "https://discord.com/api/oauth2/token/revoke"
	DiscordMeURL         = "https://discord.com/api/v10/users/@me"
	DiscordHeadlessURL   = "https://discord.com/api/v10/users/@me/headless-sessions"
	DiscordHeadlessDel   = "https://discord.com/api/v10/users/@me/headless-sessions/delete"
	OAuthStateTTLSec     = 600
	MaxManualJSONBytes   = 8 * 1024
	ActivityJWTTTL       = 30 * time.Minute
)

var (
	AllowedActivityTypes = map[int]bool{0: true, 2: true, 3: true, 5: true}
	AllowedPlatforms     = map[string]bool{
		"desktop": true, "ios": true, "android": true,
		"ps5": true, "xbox": true, "ps4": true, "samsung": true,
	}
	AllowedStatusDisplay = map[int]bool{0: true, 1: true, 2: true}
	AllowedTimerModes    = map[string]bool{
		"elapsed": true, "countdown": true, "custom_start": true, "none": true,
	}
)

// APIError 供 Handler 層精準轉換為對應 HTTP 狀態碼。
type APIError struct {
	StatusCode int
	Message    string
	RetryAfter int
}

func (e *APIError) Error() string { return e.Message }

type PushResult struct {
	Status        string `json:"status"`
	SlotIndex     int    `json:"slot_index"`
	LastPushAt    string `json:"last_push_at"`
	NextPushEpoch int64  `json:"next_push_epoch"`
	Note          string `json:"note"`
}

type ActivityAuthResult struct {
	Bound              bool   `json:"bound"`
	Domain             string `json:"domain"`
	PanelJWT           string `json:"panel_jwt,omitempty"`
	DiscordAccessToken string `json:"discord_access_token,omitempty"`
	Username           string `json:"username,omitempty"`
	Slug               string `json:"slug,omitempty"`
}

type DiscordService struct {
	Cfg       *config.Manager
	Store     *db.Store
	Crypto    *crypto.Service
	HTTP      *http.Client
	userLocks sync.Map // map[int64]*sync.Mutex
}

func NewDiscordService(cfg *config.Manager, store *db.Store, cry *crypto.Service) *DiscordService {
	return &DiscordService{
		Cfg:    cfg,
		Store:  store,
		Crypto: cry,
		HTTP:   &http.Client{Timeout: 15 * time.Second},
	}
}

func (s *DiscordService) lockUser(userID int64) func() {
	v, _ := s.userLocks.LoadOrStore(userID, &sync.Mutex{})
	mu := v.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}

// ComputeNextPushEpoch 計算附帶 ±15% 隨機抖動的下一次保活時間戳，防止大量帳號同時撞擊 Discord API。
func ComputeNextPushEpoch(baseIntervalSec int) int64 {
	if baseIntervalSec < 30 {
		baseIntervalSec = 30
	}
	factor := 0.85 + rand.Float64()*0.30 // [0.85, 1.15)
	delta := int64(math.Round(float64(baseIntervalSec) * factor))
	if delta < 25 {
		delta = 25
	}
	return time.Now().Unix() + delta
}

// TargetCanManualJSON 統一前後端與排程對「純手動 JSON 配置」的權限判準。
func TargetCanManualJSON(u *db.User) bool {
	return u != nil && (u.Role == "admin" || u.AllowManualJSON)
}

// ================= 資料查詢輔助 =================

const instanceSelectCols = `
	id, user_id, slot_index, profile_name, display_title, activity_type, platform, status_display_type,
	details, details_url, state, state_url,
	large_image, large_text, large_url, small_image, small_text, small_url,
	button1_label, button1_url, button2_label, button2_url,
	timer_mode, custom_start_epoch, countdown_end_epoch, party_size, party_max,
	is_enabled, manual_mode, manual_json,
	keepalive_active, session_started_at, headless_session_token_enc,
	last_push_at, last_push_epoch, next_push_epoch, last_error, updated_at`

func scanInstance(scanner interface{ Scan(...any) error }) (*db.UserInstance, error) {
	var i db.UserInstance
	var isEn, manMode, ka int
	err := scanner.Scan(
		&i.ID, &i.UserID, &i.SlotIndex, &i.ProfileName, &i.DisplayTitle, &i.ActivityType, &i.Platform, &i.StatusDisplayType,
		&i.Details, &i.DetailsURL, &i.State, &i.StateURL,
		&i.LargeImage, &i.LargeText, &i.LargeURL, &i.SmallImage, &i.SmallText, &i.SmallURL,
		&i.Button1Label, &i.Button1URL, &i.Button2Label, &i.Button2URL,
		&i.TimerMode, &i.CustomStartEpoch, &i.CountdownEndEpoch, &i.PartySize, &i.PartyMax,
		&isEn, &manMode, &i.ManualJSON,
		&ka, &i.SessionStartedAt, &i.HeadlessSessionTokenEnc,
		&i.LastPushAt, &i.LastPushEpoch, &i.NextPushEpoch, &i.LastError, &i.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	i.IsEnabled = isEn != 0
	i.ManualMode = manMode != 0
	i.KeepaliveActive = ka != 0
	return &i, nil
}

func (s *DiscordService) GetInstance(userID int64, slotIndex int) (*db.UserInstance, error) {
	row := s.Store.DB.QueryRow(`SELECT `+instanceSelectCols+` FROM user_instances WHERE user_id = ? AND slot_index = ?`, userID, slotIndex)
	return scanInstance(row)
}

func (s *DiscordService) ListUserInstances(userID int64) ([]db.UserInstance, error) {
	rows, err := s.Store.DB.Query(`SELECT `+instanceSelectCols+` FROM user_instances WHERE user_id = ? ORDER BY slot_index ASC`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]db.UserInstance, 0, db.TotalPresetSlots)
	for rows.Next() {
		inst, err := scanInstance(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *inst)
	}
	return out, rows.Err()
}

func (s *DiscordService) GetBinding(userID int64) (*db.DiscordBinding, error) {
	var b db.DiscordBinding
	err := s.Store.DB.QueryRow(`
		SELECT user_id, discord_user_id, discord_username, discord_global_name, discord_avatar,
		       discord_banner, discord_accent_color, discord_public_flags, discord_deco_asset, discord_clan_tag,
		       access_token_enc, refresh_token_enc, token_expires_at, last_error, bound_at
		FROM discord_bindings WHERE user_id = ?`, userID).Scan(
		&b.UserID, &b.DiscordUserID, &b.DiscordUsername, &b.DiscordGlobalName, &b.DiscordAvatar,
		&b.DiscordBanner, &b.DiscordAccentColor, &b.DiscordPublicFlags, &b.DiscordDecoAsset, &b.DiscordClanTag,
		&b.AccessTokenEnc, &b.RefreshTokenEnc, &b.TokenExpiresAt, &b.LastError, &b.BoundAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &b, nil
}

type discordProfileMeta struct {
	Username    string
	GlobalName  string
	Avatar      string
	Banner      string
	AccentColor int
	PublicFlags int
	DecoAsset   string
	ClanTag     string
}

func extractDiscordProfile(me map[string]any) discordProfileMeta {
	var p discordProfileMeta
	p.Username = strField(me, "username")
	p.GlobalName = strField(me, "global_name")
	p.Avatar = strField(me, "avatar")
	p.Banner = strField(me, "banner")
	if v, ok := me["accent_color"].(float64); ok && v > 0 {
		p.AccentColor = int(v)
	}
	if v, ok := me["public_flags"].(float64); ok && v > 0 {
		p.PublicFlags = int(v)
	}
	if deco, ok := me["avatar_decoration_data"].(map[string]any); ok {
		p.DecoAsset = strField(deco, "asset")
	}
	if pg, ok := me["primary_guild"].(map[string]any); ok {
		p.ClanTag = strField(pg, "tag")
	}
	if p.ClanTag == "" {
		if cl, ok := me["clan"].(map[string]any); ok {
			p.ClanTag = strField(cl, "tag")
		}
	}
	return p
}

// RefreshDiscordProfile 重新呼叫既有的 GET /api/v10/users/@me 更新真實頭像、橫幅、徽章、裝飾框與公會標籤。
func (s *DiscordService) RefreshDiscordProfile(ctx context.Context, userID int64) (*db.DiscordBinding, error) {
	unlock := s.lockUser(userID)
	defer unlock()

	accessTok, _, err := s.ensureFreshTokenUnlocked(ctx, userID)
	if err != nil {
		return nil, err
	}
	me, status, reqErr := s.fetchDiscordMe(ctx, accessTok)
	if reqErr != nil || status != http.StatusOK {
		errMsg := fmt.Sprintf("Failed to sync Discord profile (HTTP %d)", status)
		if reqErr != nil {
			errMsg = fmt.Sprintf("Failed to sync Discord profile: %v", reqErr)
		}
		_, _ = s.Store.DB.Exec(`UPDATE discord_bindings SET last_error = ? WHERE user_id = ?`, errMsg, userID)
		return nil, &APIError{StatusCode: 502, Message: errMsg}
	}
	prof := extractDiscordProfile(me)
	if strField(me, "id") == "" || prof.Username == "" {
		errMsg := "Discord returned incomplete user profile data; skipped overwrite"
		_, _ = s.Store.DB.Exec(`UPDATE discord_bindings SET last_error = ? WHERE user_id = ?`, errMsg, userID)
		return nil, &APIError{StatusCode: 502, Message: errMsg}
	}
	_, err = s.Store.DB.Exec(`
		UPDATE discord_bindings
		SET discord_username = ?, discord_global_name = ?, discord_avatar = ?,
		    discord_banner = ?, discord_accent_color = ?, discord_public_flags = ?,
		    discord_deco_asset = ?, discord_clan_tag = ?, last_error = ''
		WHERE user_id = ?`,
		prof.Username, prof.GlobalName, prof.Avatar,
		prof.Banner, prof.AccentColor, prof.PublicFlags,
		prof.DecoAsset, prof.ClanTag, userID,
	)
	if err != nil {
		return nil, err
	}
	return s.GetBinding(userID)
}

// ================= 規則 A：OAuth2 授權與 Token 續期 =================

func (s *DiscordService) BuildAuthorizeURL(userID int64, slug, returnTo string) (string, error) {
	dcfg := s.Cfg.Get().DiscordReserved
	if !dcfg.RuleAWebLinking || dcfg.ClientID == "" || dcfg.ClientSecret == "" {
		return "", &APIError{StatusCode: 400, Message: "Administrator has not configured Discord Rule A yet"}
	}
	state, err := crypto.RandomURLSafe(24)
	if err != nil {
		return "", err
	}
	now := time.Now().Unix()
	_, _ = s.Store.DB.Exec(`DELETE FROM oauth_states WHERE expires_at < ?`, now)
	_, err = s.Store.DB.Exec(`
		INSERT INTO oauth_states (state, user_id, slug, return_to, expires_at)
		VALUES (?, ?, ?, ?, ?)`,
		state, userID, slug, returnTo, now+OAuthStateTTLSec,
	)
	if err != nil {
		return "", err
	}

	q := url.Values{}
	q.Set("client_id", dcfg.ClientID)
	q.Set("response_type", "code")
	q.Set("redirect_uri", dcfg.RedirectURI)
	q.Set("scope", dcfg.OAuthScope)
	q.Set("state", state)
	q.Set("prompt", "consent")
	return DiscordAuthorizeURL + "?" + q.Encode(), nil
}

func (s *DiscordService) HandleOAuthCallback(ctx context.Context, code, state string) (returnTo string, err error) {
	var st db.OAuthState
	qerr := s.Store.DB.QueryRow(`
		SELECT state, user_id, slug, return_to, expires_at FROM oauth_states WHERE state = ?`, state).
		Scan(&st.State, &st.UserID, &st.Slug, &st.ReturnTo, &st.ExpiresAt)
	if qerr == nil {
		_, _ = s.Store.DB.Exec(`DELETE FROM oauth_states WHERE state = ?`, state)
	}
	if qerr != nil || st.ExpiresAt < time.Now().Unix() {
		return "/app", &APIError{StatusCode: 400, Message: "OAuth state expired or invalid; please start linking again"}
	}
	returnTo = st.ReturnTo

	dcfg := s.Cfg.Get().DiscordReserved
	if dcfg.ClientID == "" || dcfg.ClientSecret == "" {
		return returnTo, &APIError{StatusCode: 400, Message: "Missing Discord Client configuration on backend"}
	}

	form := url.Values{}
	form.Set("client_id", dcfg.ClientID)
	form.Set("client_secret", dcfg.ClientSecret)
	form.Set("grant_type", "authorization_code")
	form.Set("code", code)
	form.Set("redirect_uri", dcfg.RedirectURI)

	tokData, status, err := s.postFormJSON(ctx, DiscordTokenURL, form)
	if err != nil || status != http.StatusOK {
		return returnTo, &APIError{
			StatusCode: 502,
			Message:    fmt.Sprintf("Failed to exchange Discord token (HTTP %d); verify Client Secret and Redirect URI", status),
		}
	}
	accessToken, _ := tokData["access_token"].(string)
	refreshToken, _ := tokData["refresh_token"].(string)
	expiresIn := int64(604800)
	if expF, ok := tokData["expires_in"].(float64); ok && expF > 0 {
		expiresIn = int64(expF)
	}
	if accessToken == "" {
		return returnTo, &APIError{StatusCode: 502, Message: "Discord returned an empty access_token"}
	}

	me, status, err := s.fetchDiscordMe(ctx, accessToken)
	if err != nil || status != http.StatusOK {
		return returnTo, &APIError{
			StatusCode: 502,
			Message:    fmt.Sprintf("Failed to fetch Discord user profile (HTTP %d)", status),
		}
	}

	discordUID := strField(me, "id")
	if discordUID == "" {
		return returnTo, &APIError{StatusCode: 502, Message: "Discord did not return a valid user ID"}
	}

	accEnc, err := s.Crypto.Encrypt(accessToken)
	if err != nil {
		return returnTo, err
	}
	refEnc, err := s.Crypto.Encrypt(refreshToken)
	if err != nil {
		return returnTo, err
	}

	unlock := s.lockUser(st.UserID)
	defer unlock()

	// 檢查該 Discord 帳號是否已被其他小後臺綁定，避免靜默撞錯或互蓋
	var existingOwnerID int64
	ownerErr := s.Store.DB.QueryRow(`SELECT user_id FROM discord_bindings WHERE discord_user_id = ?`, discordUID).Scan(&existingOwnerID)
	if ownerErr == nil && existingOwnerID != st.UserID {
		return returnTo, &APIError{
			StatusCode: 409,
			Message:    "This Discord account is already linked to another DA-UI user panel; unbind it there first",
		}
	}
	if ownerErr != nil && !errors.Is(ownerErr, sql.ErrNoRows) {
		return returnTo, ownerErr
	}

	prof := extractDiscordProfile(me)
	now := time.Now().Unix()
	_, err = s.Store.DB.Exec(`
		INSERT INTO discord_bindings (
			user_id, discord_user_id, discord_username, discord_global_name, discord_avatar,
			discord_banner, discord_accent_color, discord_public_flags, discord_deco_asset, discord_clan_tag,
			access_token_enc, refresh_token_enc, token_expires_at, last_error, bound_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, '', ?)
		ON CONFLICT(user_id) DO UPDATE SET
			discord_user_id = excluded.discord_user_id,
			discord_username = excluded.discord_username,
			discord_global_name = excluded.discord_global_name,
			discord_avatar = excluded.discord_avatar,
			discord_banner = excluded.discord_banner,
			discord_accent_color = excluded.discord_accent_color,
			discord_public_flags = excluded.discord_public_flags,
			discord_deco_asset = excluded.discord_deco_asset,
			discord_clan_tag = excluded.discord_clan_tag,
			access_token_enc = excluded.access_token_enc,
			refresh_token_enc = excluded.refresh_token_enc,
			token_expires_at = excluded.token_expires_at,
			last_error = '',
			bound_at = excluded.bound_at`,
		st.UserID,
		discordUID,
		prof.Username,
		prof.GlobalName,
		prof.Avatar,
		prof.Banner,
		prof.AccentColor,
		prof.PublicFlags,
		prof.DecoAsset,
		prof.ClanTag,
		accEnc, refEnc, now+expiresIn, db.UTCNow(),
	)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return returnTo, &APIError{
				StatusCode: 409,
				Message:    "This Discord account is already linked to another DA-UI user panel; unbind it there first",
			}
		}
		return returnTo, err
	}
	// 重新綁定後清空舊的無頭會話 Token
	_, _ = s.Store.DB.Exec(`
		UPDATE user_instances SET headless_session_token_enc = '', last_error = '' WHERE user_id = ?`,
		st.UserID,
	)
	return returnTo, nil
}

// ================= 規則 B：Discord 內嵌活動免密驗身 =================

// AuthenticateActivity 驗證由 Discord Embedded App SDK 取得的一次性授權碼，
// 反查已綁定用戶並簽發 30 分鐘短效記憶體 JWT（嚴格不經由 iframe 收取帳密）。
func (s *DiscordService) AuthenticateActivity(ctx context.Context, code string) (*ActivityAuthResult, error) {
	cfg := s.Cfg.Get()
	dcfg := cfg.DiscordReserved
	if !dcfg.RuleBEmbeddedActivity {
		return nil, &APIError{StatusCode: 403, Message: "Administrator has not enabled Rule B (Embedded Activity Remote)"}
	}
	if dcfg.ClientID == "" || dcfg.ClientSecret == "" {
		return nil, &APIError{StatusCode: 400, Message: "Administrator has not configured Discord Client ID / Secret"}
	}
	code = strings.TrimSpace(code)
	if code == "" || len(code) > 256 {
		return nil, &APIError{StatusCode: 400, Message: "Missing valid authorization code"}
	}

	form := url.Values{}
	form.Set("client_id", dcfg.ClientID)
	form.Set("client_secret", dcfg.ClientSecret)
	form.Set("grant_type", "authorization_code")
	form.Set("code", code)

	tokData, status, err := s.postFormJSON(ctx, DiscordTokenURL, form)
	if err != nil || status != http.StatusOK {
		return nil, &APIError{
			StatusCode: 502,
			Message:    fmt.Sprintf("Embedded Activity token exchange failed (HTTP %d)", status),
		}
	}
	accessToken, _ := tokData["access_token"].(string)
	if accessToken == "" {
		return nil, &APIError{StatusCode: 502, Message: "Discord did not return a valid access_token"}
	}

	me, status, err := s.fetchDiscordMe(ctx, accessToken)
	if err != nil || status != http.StatusOK {
		return nil, &APIError{StatusCode: 502, Message: fmt.Sprintf("Failed to identify Discord user (HTTP %d)", status)}
	}
	discordUID := strField(me, "id")
	if discordUID == "" {
		return nil, &APIError{StatusCode: 502, Message: "Failed to read Discord User ID"}
	}

	u, err := s.Store.GetUserByDiscordID(discordUID)
	if err != nil {
		// 尚未綁定帳號：引導至外部瀏覽器 /app 綁定，絕不在 iframe 裡提供帳密登入框
		return &ActivityAuthResult{
			Bound:  false,
			Domain: s.Cfg.Env.Domain,
		}, nil
	}

	panelJWT, err := s.Crypto.SignToken(u.ID, u.Role, u.TokenVersion, "activity", ActivityJWTTTL)
	if err != nil {
		return nil, err
	}
	return &ActivityAuthResult{
		Bound:              true,
		Domain:             s.Cfg.Env.Domain,
		PanelJWT:           panelJWT,
		DiscordAccessToken: accessToken,
		Username:           u.Username,
		Slug:               u.Slug,
	}, nil
}

// ================= OAuth2 Token 自動續期 =================

func (s *DiscordService) ensureFreshTokenUnlocked(ctx context.Context, userID int64) (string, *db.DiscordBinding, error) {
	dcfg := s.Cfg.Get().DiscordReserved
	if dcfg.ClientID == "" || dcfg.ClientSecret == "" {
		return "", nil, &APIError{StatusCode: 400, Message: "Administrator has not configured Discord Client ID / Secret"}
	}
	b, err := s.GetBinding(userID)
	if err != nil {
		return "", nil, err
	}
	if b == nil {
		return "", nil, &APIError{StatusCode: 400, Message: "No Discord account linked"}
	}

	accessTok, err := s.Crypto.Decrypt(b.AccessTokenEnc)
	if err != nil || accessTok == "" {
		return "", nil, &APIError{StatusCode: 400, Message: "Stored Discord credentials cannot be decrypted; please relink"}
	}
	now := time.Now().Unix()
	if b.TokenExpiresAt > now+300 {
		return accessTok, b, nil
	}

	refreshTok, _ := s.Crypto.Decrypt(b.RefreshTokenEnc)
	if refreshTok == "" {
		return "", nil, &APIError{StatusCode: 401, Message: "Discord authorization expired with no refresh token; please relink"}
	}

	form := url.Values{}
	form.Set("client_id", dcfg.ClientID)
	form.Set("client_secret", dcfg.ClientSecret)
	form.Set("grant_type", "refresh_token")
	form.Set("refresh_token", refreshTok)

	tdata, status, reqErr := s.postFormJSON(ctx, DiscordTokenURL, form)
	if reqErr != nil || status != http.StatusOK {
		errMsg := fmt.Sprintf("Token auto-refresh failed (HTTP %d)", status)
		_, _ = s.Store.DB.Exec(`UPDATE discord_bindings SET last_error = ? WHERE user_id = ?`, errMsg, userID)
		if status == http.StatusBadRequest || status == http.StatusUnauthorized {
			_, _ = s.Store.DB.Exec(`UPDATE user_instances SET keepalive_active = 0, next_push_epoch = 0, last_error = ? WHERE user_id = ?`, errMsg, userID)
		} else {
			// 非 400/401（如網路異常、429、5xx）自動推遲該用戶活躍實例的下次重試時間，避免每 15 秒重複打 Discord
			backoffEp := time.Now().Unix() + int64(90+rand.IntN(60))
			_, _ = s.Store.DB.Exec(`
				UPDATE user_instances SET last_error = ?, next_push_epoch = ?
				WHERE user_id = ? AND keepalive_active = 1`,
				errMsg, backoffEp, userID,
			)
		}
		return "", nil, &APIError{StatusCode: 502, Message: errMsg}
	}

	newAcc, _ := tdata["access_token"].(string)
	newRef, _ := tdata["refresh_token"].(string)
	if newRef == "" {
		newRef = refreshTok
	}
	expIn := int64(604800)
	if f, ok := tdata["expires_in"].(float64); ok && f > 0 {
		expIn = int64(f)
	}
	newExp := now + expIn

	accEnc, err := s.Crypto.Encrypt(newAcc)
	if err != nil {
		return "", nil, err
	}
	refEnc, err := s.Crypto.Encrypt(newRef)
	if err != nil {
		return "", nil, err
	}
	if _, dbErr := s.Store.DB.Exec(`
		UPDATE discord_bindings
		SET access_token_enc = ?, refresh_token_enc = ?, token_expires_at = ?, last_error = ''
		WHERE user_id = ?`,
		accEnc, refEnc, newExp, userID,
	); dbErr != nil {
		return "", nil, fmt.Errorf("failed to persist refreshed Discord credentials: %w", dbErr)
	}
	b.TokenExpiresAt = newExp
	return newAcc, b, nil
}

// ================= Activity Payload 組裝與手動 JSON 校驗 =================

type buildOpts struct {
	IncludeButtons     bool
	IncludeAssets      bool
	IncludeURLs        bool
	IncludeDisplayType bool
	IncludeParty       bool
}

func fullBuildOpts() buildOpts {
	return buildOpts{
		IncludeButtons:     true,
		IncludeAssets:      true,
		IncludeURLs:        true,
		IncludeDisplayType: true,
		IncludeParty:       true,
	}
}

func buildTimestamps(inst *db.UserInstance, startTsMs int64) map[string]int64 {
	switch inst.TimerMode {
	case "none":
		return nil
	case "custom_start":
		if inst.CustomStartEpoch > 0 {
			return map[string]int64{"start": inst.CustomStartEpoch * 1000}
		}
		return nil
	case "countdown":
		if inst.CountdownEndEpoch > time.Now().Unix() {
			ts := map[string]int64{"end": inst.CountdownEndEpoch * 1000}
			if inst.CustomStartEpoch > 0 && inst.CustomStartEpoch < inst.CountdownEndEpoch {
				ts["start"] = inst.CustomStartEpoch * 1000
			} else if startTsMs > 0 && startTsMs < inst.CountdownEndEpoch*1000 {
				ts["start"] = startTsMs
			}
			return ts
		}
		return nil
	default: // "elapsed"
		if startTsMs > 0 {
			return map[string]int64{"start": startTsMs}
		}
		return nil
	}
}

func BuildVisualActivity(inst *db.UserInstance, clientID, defaultPNG, domain string, startTsMs int64, opts buildOpts) map[string]any {
	actType := inst.ActivityType
	if !AllowedActivityTypes[actType] {
		actType = 0
	}
	plat := strings.ToLower(strings.TrimSpace(inst.Platform))
	if !AllowedPlatforms[plat] {
		plat = "desktop"
	}
	title := strings.TrimSpace(inst.DisplayTitle)
	if title == "" {
		title = "DA-UI Activity"
	}

	act := map[string]any{
		"name":           title,
		"type":           actType,
		"application_id": clientID,
		"platform":       plat,
	}

	if opts.IncludeDisplayType && AllowedStatusDisplay[inst.StatusDisplayType] && inst.StatusDisplayType != 0 {
		act["status_display_type"] = inst.StatusDisplayType
	}
	if inst.Details != "" {
		act["details"] = inst.Details
		if opts.IncludeURLs && inst.DetailsURL != "" {
			act["details_url"] = inst.DetailsURL
		}
	}
	if inst.State != "" {
		act["state"] = inst.State
		if opts.IncludeURLs && inst.StateURL != "" {
			act["state_url"] = inst.StateURL
		}
	}
	if ts := buildTimestamps(inst, startTsMs); len(ts) > 0 {
		act["timestamps"] = ts
	}
	if opts.IncludeParty && inst.PartySize > 0 && inst.PartyMax >= inst.PartySize {
		act["party"] = map[string]any{
			"id":   fmt.Sprintf("daui-%d-%d", inst.UserID, inst.SlotIndex),
			"size": []int{inst.PartySize, inst.PartyMax},
		}
	}

	if opts.IncludeAssets {
		assets := map[string]string{}
		largeRef := strings.TrimSpace(inst.LargeImage)
		if largeRef == "" {
			largeRef = defaultPNG
		}
		if u := ResolvePublicImageURL(largeRef, domain); u != "" {
			assets["large_image"] = u
		}
		if inst.LargeText != "" {
			assets["large_text"] = inst.LargeText
		}
		if opts.IncludeURLs && inst.LargeURL != "" {
			assets["large_url"] = inst.LargeURL
		}

		if u := ResolvePublicImageURL(inst.SmallImage, domain); u != "" {
			assets["small_image"] = u
		}
		if inst.SmallText != "" {
			assets["small_text"] = inst.SmallText
		}
		if opts.IncludeURLs && inst.SmallURL != "" {
			assets["small_url"] = inst.SmallURL
		}
		if len(assets) > 0 {
			act["assets"] = assets
		}
	}

	if opts.IncludeButtons {
		buttons := make([]map[string]string, 0, 2)
		if inst.Button1Label != "" && inst.Button1URL != "" {
			buttons = append(buttons, map[string]string{"label": inst.Button1Label, "url": inst.Button1URL})
		}
		if inst.Button2Label != "" && inst.Button2URL != "" {
			buttons = append(buttons, map[string]string{"label": inst.Button2Label, "url": inst.Button2URL})
		}
		if len(buttons) > 0 {
			act["buttons"] = buttons
		}
	}
	return act
}

// ParseAndSanitizeManualJSON 校驗純手動 JSON 並強制鎖定 application_id 與防溢出上限。
func ParseAndSanitizeManualJSON(rawText, clientID, fallbackTitle, fallbackPlatform string) (map[string]any, error) {
	if len(rawText) > MaxManualJSONBytes {
		return nil, &APIError{StatusCode: 413, Message: "Manual JSON exceeds 8 KB size limit"}
	}
	if strings.ContainsRune(rawText, '\x00') {
		return nil, &APIError{StatusCode: 400, Message: "Manual JSON must not contain NUL characters"}
	}
	var parsed map[string]any
	if err := json.Unmarshal([]byte(rawText), &parsed); err != nil {
		return nil, &APIError{StatusCode: 400, Message: fmt.Sprintf("Manual JSON syntax error: %v", err)}
	}
	if parsed == nil {
		return nil, &APIError{StatusCode: 400, Message: "Manual JSON root must be an object ({})"}
	}

	act := parsed
	if rawActs, ok := parsed["activities"]; ok {
		arr, isArr := rawActs.([]any)
		if !isArr || len(arr) == 0 {
			return nil, &APIError{StatusCode: 400, Message: "activities must be a non-empty array of objects"}
		}
		first, isObj := arr[0].(map[string]any)
		if !isObj {
			return nil, &APIError{StatusCode: 400, Message: "activities[0] must be a JSON object"}
		}
		act = first
	}

	// 淺複製並鎖定系統 Client ID，防止偽造其他應用
	clean := make(map[string]any, len(act)+4)
	for k, v := range act {
		clean[k] = v
	}
	clean["application_id"] = clientID

	name := strings.TrimSpace(fallbackTitle)
	if v, ok := clean["name"]; ok {
		s, isStr := v.(string)
		if !isStr || strings.TrimSpace(s) == "" || len([]rune(strings.TrimSpace(s))) > 128 {
			return nil, &APIError{StatusCode: 400, Message: "Manual JSON name must be a 1-128 character string"}
		}
		name = strings.TrimSpace(s)
	}
	if name == "" {
		name = "DA-UI Activity"
	}
	clean["name"] = name

	actType := 0
	if v, ok := clean["type"]; ok {
		f, isNum := v.(float64)
		if !isNum || f != math.Trunc(f) || !AllowedActivityTypes[int(f)] {
			return nil, &APIError{StatusCode: 400, Message: "Manual JSON type must be 0, 2, 3, or 5"}
		}
		actType = int(f)
	}
	clean["type"] = actType

	plat := strings.ToLower(strings.TrimSpace(fallbackPlatform))
	if v, ok := clean["platform"]; ok {
		if ps, ok := v.(string); ok && strings.TrimSpace(ps) != "" {
			plat = strings.ToLower(strings.TrimSpace(ps))
		}
	}
	if !AllowedPlatforms[plat] {
		return nil, &APIError{StatusCode: 400, Message: "Unsupported platform in manual JSON"}
	}
	clean["platform"] = plat
	return clean, nil
}

// ExtractManualPlatformType 解析手動 JSON 的有效平台與類型，供更新存檔時判斷是否需重建會話。
func ExtractManualPlatformType(rawText, defaultPlat string, defaultType int) (string, int) {
	var parsed map[string]any
	if err := json.Unmarshal([]byte(rawText), &parsed); err != nil || parsed == nil {
		return defaultPlat, defaultType
	}
	act := parsed
	if arr, ok := parsed["activities"].([]any); ok && len(arr) > 0 {
		if obj, ok := arr[0].(map[string]any); ok {
			act = obj
		}
	}
	plat := defaultPlat
	if p, ok := act["platform"].(string); ok && strings.TrimSpace(p) != "" {
		plat = strings.ToLower(strings.TrimSpace(p))
	}
	atype := defaultType
	if f, ok := act["type"].(float64); ok {
		atype = int(f)
	}
	return plat, atype
}

// BuildEffectiveActivity 依據目標帳號權限與模式組裝最終推播 JSON。
func (s *DiscordService) BuildEffectiveActivity(inst *db.UserInstance, targetUser *db.User, startTsMs int64) (map[string]any, bool, error) {
	cfg := s.Cfg.Get()
	clientID := cfg.DiscordReserved.ClientID
	if clientID == "" {
		clientID = "<CLIENT_ID>"
	}
	if TargetCanManualJSON(targetUser) && inst.ManualMode && strings.TrimSpace(inst.ManualJSON) != "" {
		act, err := ParseAndSanitizeManualJSON(inst.ManualJSON, clientID, inst.DisplayTitle, inst.Platform)
		if err != nil {
			return nil, true, err
		}
		if _, hasTS := act["timestamps"]; !hasTS {
			if ts := buildTimestamps(inst, startTsMs); len(ts) > 0 {
				act["timestamps"] = ts
			}
		}
		return act, true, nil
	}
	act := BuildVisualActivity(inst, clientID, cfg.Site.DefaultPNG, s.Cfg.Env.Domain, startTsMs, fullBuildOpts())
	return act, false, nil
}

// ================= 核心推播、降級重試、429 退避與清理 =================

func (s *DiscordService) PushInstance(ctx context.Context, userID int64, slotIndex int, resetTimer, forceNewSession bool) (*PushResult, error) {
	unlock := s.lockUser(userID)
	defer unlock()

	return s.pushInstanceUnlocked(ctx, userID, slotIndex, resetTimer, forceNewSession)
}

func (s *DiscordService) pushInstanceUnlocked(ctx context.Context, userID int64, slotIndex int, resetTimer, forceNewSession bool) (*PushResult, error) {
	cfg := s.Cfg.Get()
	dcfg := cfg.DiscordReserved
	if !dcfg.RuleAWebLinking {
		return nil, &APIError{StatusCode: 400, Message: "Administrator has not enabled Discord Rule A"}
	}

	u, err := s.Store.GetUserByID(userID)
	if err != nil {
		return nil, &APIError{StatusCode: 404, Message: "User not found"}
	}
	inst, err := s.GetInstance(userID, slotIndex)
	if err != nil {
		return nil, &APIError{StatusCode: 404, Message: "Preset slot not found"}
	}
	if !inst.IsEnabled {
		return nil, &APIError{StatusCode: 400, Message: "Enable this preset slot before starting presence push"}
	}

	var otherActive int
	_ = s.Store.DB.QueryRow(`
		SELECT COUNT(*) FROM user_instances
		WHERE user_id = ? AND slot_index != ? AND keepalive_active = 1`,
		userID, slotIndex,
	).Scan(&otherActive)

	if otherActive >= cfg.Limits.MaxActiveInstances {
		return nil, &APIError{
			StatusCode: 400,
			Message:    fmt.Sprintf("Concurrent active session limit reached (max %d); stop another running preset first.", cfg.Limits.MaxActiveInstances),
		}
	}

	accessToken, _, err := s.ensureFreshTokenUnlocked(ctx, userID)
	if err != nil {
		return nil, err
	}

	existingSessTok, _ := s.Crypto.Decrypt(inst.HeadlessSessionTokenEnc)
	if (resetTimer || forceNewSession) && existingSessTok != "" {
		s.deleteRemoteSessionUnlocked(ctx, userID, slotIndex, existingSessTok, accessToken, true)
		existingSessTok = ""
	}

	nowMs := time.Now().UnixMilli()
	startTsMs := inst.SessionStartedAt
	if resetTimer || startTsMs <= 0 {
		startTsMs = nowMs
	}

	actCurrent, isManual, err := s.BuildEffectiveActivity(inst, u, startTsMs)
	if err != nil {
		return nil, err
	}

	recordPushBackoff := func(errMsg string, minSec, jitterSec int) {
		wait := minSec
		if jitterSec > 0 {
			wait += rand.IntN(jitterSec)
		}
		nextEp := time.Now().Unix() + int64(wait)
		_, _ = s.Store.DB.Exec(`
			UPDATE user_instances SET last_error = ?, next_push_epoch = ? WHERE user_id = ? AND slot_index = ?`,
			errMsg, nextEp, userID, slotIndex,
		)
	}

	var notes []string
	status, respBody, retryAfter, reqErr := s.postHeadless(ctx, accessToken, actCurrent, existingSessTok)
	if reqErr != nil {
		errMsg := fmt.Sprintf("Failed to reach Discord API: %v", reqErr)
		recordPushBackoff(errMsg, 60, 30)
		return nil, &APIError{StatusCode: 502, Message: errMsg}
	}

	// 429 限流自動退避：保留保活狀態，將下一次推播順延至 Retry-After + 隨機 3~8 秒
	if status == http.StatusTooManyRequests {
		waitSec := retryAfter + 3 + rand.IntN(6)
		nextEp := time.Now().Unix() + int64(waitSec)
		errMsg := fmt.Sprintf("Discord API rate limited (HTTP 429); backing off %ds before retry", waitSec)
		_, _ = s.Store.DB.Exec(`
			UPDATE user_instances SET last_error = ?, next_push_epoch = ? WHERE user_id = ? AND slot_index = ?`,
			errMsg, nextEp, userID, slotIndex,
		)
		return nil, &APIError{StatusCode: 429, Message: errMsg, RetryAfter: waitSec}
	}

	// 舊會話在遠端已失效（404）才清空 token 重建
	if status == http.StatusNotFound && existingSessTok != "" {
		existingSessTok = ""
		status, respBody, retryAfter, reqErr = s.postHeadless(ctx, accessToken, actCurrent, "")
		if reqErr != nil {
			errMsg := fmt.Sprintf("Retry push failed: %v", reqErr)
			recordPushBackoff(errMsg, 60, 30)
			return nil, &APIError{StatusCode: 502, Message: errMsg}
		}
	}

	// 圖形表單模式：若選填進階欄位被拒，優先沿用原 Session Token 原地降級重試（杜絕幽靈會話）
	if !isManual && status == http.StatusBadRequest {
		opts := fullBuildOpts()
		lowerBody := strings.ToLower(respBody)

		if containsAny(lowerBody, "details_url", "state_url", "large_url", "small_url", "status_display_type", "party") {
			opts.IncludeURLs = false
			opts.IncludeDisplayType = false
			opts.IncludeParty = false
			actCurrent = BuildVisualActivity(inst, dcfg.ClientID, cfg.Site.DefaultPNG, s.Cfg.Env.Domain, startTsMs, opts)
			st2, b2, ra2, e2 := s.postHeadless(ctx, accessToken, actCurrent, existingSessTok)
			if e2 == nil && (isSuccessStatus(st2) || b2 != respBody) {
				status, respBody, retryAfter = st2, b2, ra2
				lowerBody = strings.ToLower(respBody)
				notes = append(notes, "Skipped advanced URL/party/display_type fields unsupported by Discord Headless API")
			}
		}

		if status == http.StatusBadRequest && strings.Contains(lowerBody, "buttons") {
			opts.IncludeButtons = false
			actCurrent = BuildVisualActivity(inst, dcfg.ClientID, cfg.Site.DefaultPNG, s.Cfg.Env.Domain, startTsMs, opts)
			st3, b3, ra3, e3 := s.postHeadless(ctx, accessToken, actCurrent, existingSessTok)
			if e3 == nil && (isSuccessStatus(st3) || b3 != respBody) {
				status, respBody, retryAfter = st3, b3, ra3
				lowerBody = strings.ToLower(respBody)
				notes = append(notes, "Skipped rejected bottom buttons field")
			}
		}

		if status == http.StatusBadRequest && strings.Contains(lowerBody, "assets") {
			opts.IncludeAssets = false
			actCurrent = BuildVisualActivity(inst, dcfg.ClientID, cfg.Site.DefaultPNG, s.Cfg.Env.Domain, startTsMs, opts)
			st4, b4, ra4, e4 := s.postHeadless(ctx, accessToken, actCurrent, existingSessTok)
			if e4 == nil && isSuccessStatus(st4) {
				status, respBody, retryAfter = st4, b4, ra4
				notes = append(notes, "Fell back to pushing without custom image assets")
			}
		}
	}

	// 若因舊 Session Token 異常仍回傳 400/404，顯式註銷舊會話後再重建
	if (status == http.StatusBadRequest || status == http.StatusNotFound) && existingSessTok != "" {
		s.deleteRemoteSessionUnlocked(ctx, userID, slotIndex, existingSessTok, accessToken, true)
		existingSessTok = ""
		status, respBody, retryAfter, reqErr = s.postHeadless(ctx, accessToken, actCurrent, "")
		if reqErr != nil {
			errMsg := fmt.Sprintf("Failed to recreate session: %v", reqErr)
			recordPushBackoff(errMsg, 60, 30)
			return nil, &APIError{StatusCode: 502, Message: errMsg}
		}
	}

	if status == http.StatusTooManyRequests {
		waitSec := retryAfter + 3 + rand.IntN(6)
		errMsg := fmt.Sprintf("Discord API rate limited (HTTP 429); backing off %ds before retry", waitSec)
		recordPushBackoff(errMsg, waitSec, 0)
		return nil, &APIError{StatusCode: 429, Message: errMsg, RetryAfter: waitSec}
	}

	if !isSuccessStatus(status) {
		snippet := respBody
		if len(snippet) > 1500 {
			snippet = snippet[:1500]
		}
		errMsg := fmt.Sprintf("Discord push failed (HTTP %d): %s", status, snippet)
		if status == http.StatusUnauthorized || status == http.StatusForbidden {
			// 授權已被 Discord 撤銷或權限失效：立即停推避免每 15 秒反覆重試
			_, _ = s.Store.DB.Exec(`
				UPDATE user_instances SET keepalive_active = 0, next_push_epoch = 0, last_error = ?
				WHERE user_id = ? AND slot_index = ?`, errMsg, userID, slotIndex)
			_, _ = s.Store.DB.Exec(`UPDATE discord_bindings SET last_error = ? WHERE user_id = ?`, errMsg, userID)
			return nil, &APIError{StatusCode: status, Message: errMsg}
		}
		recordPushBackoff(errMsg, 90, 60)
		return nil, &APIError{StatusCode: 502, Message: errMsg}
	}

	newSessTok := existingSessTok
	if respBody != "" {
		var rdata map[string]any
		if json.Unmarshal([]byte(respBody), &rdata) == nil {
			if tok, ok := rdata["token"].(string); ok && tok != "" {
				newSessTok = tok
			}
		}
	}
	sessEnc, err := s.Crypto.Encrypt(newSessTok)
	if err != nil {
		return nil, err
	}

	if otherActive >= 1 {
		notes = append(notes, "Notice: multiple presets are running concurrently, which may cause display conflicts")
	}
	warnNote := ""
	if len(notes) > 0 {
		warnNote = " (" + strings.Join(notes, "; ") + ")"
	}

	nowStr := db.UTCNow()
	nowEp := time.Now().Unix()
	nextEp := ComputeNextPushEpoch(dcfg.KeepaliveIntervalSec)

	_, err = s.Store.DB.Exec(`
		UPDATE user_instances
		SET headless_session_token_enc = ?, last_push_at = ?, last_push_epoch = ?, next_push_epoch = ?,
		    last_error = ?, keepalive_active = 1, session_started_at = ?
		WHERE user_id = ? AND slot_index = ?`,
		sessEnc, nowStr, nowEp, nextEp, warnNote, startTsMs, userID, slotIndex,
	)
	if err != nil {
		return nil, err
	}

	return &PushResult{
		Status:        "pushed",
		SlotIndex:     slotIndex,
		LastPushAt:    nowStr,
		NextPushEpoch: nextEp,
		Note:          warnNote,
	}, nil
}

func (s *DiscordService) StopInstance(ctx context.Context, userID int64, slotIndex int, bestEffort bool) error {
	unlock := s.lockUser(userID)
	defer unlock()
	return s.stopInstanceUnlocked(ctx, userID, slotIndex, bestEffort)
}

func (s *DiscordService) stopInstanceUnlocked(ctx context.Context, userID int64, slotIndex int, bestEffort bool) error {
	var sessEnc string
	_ = s.Store.DB.QueryRow(`
		SELECT headless_session_token_enc FROM user_instances WHERE user_id = ? AND slot_index = ?`,
		userID, slotIndex,
	).Scan(&sessEnc)

	_, err := s.Store.DB.Exec(`
		UPDATE user_instances
		SET keepalive_active = 0, session_started_at = 0, next_push_epoch = 0
		WHERE user_id = ? AND slot_index = ?`,
		userID, slotIndex,
	)
	if err != nil {
		return err
	}
	if tok, derr := s.Crypto.Decrypt(sessEnc); derr == nil && tok != "" {
		s.deleteRemoteSessionUnlocked(ctx, userID, slotIndex, tok, "", bestEffort)
	}
	return nil
}

func (s *DiscordService) StopAllInstances(ctx context.Context, userID int64, bestEffort bool) error {
	unlock := s.lockUser(userID)
	defer unlock()
	for slot := 1; slot <= db.TotalPresetSlots; slot++ {
		_ = s.stopInstanceUnlocked(ctx, userID, slot, bestEffort)
	}
	return nil
}

// StartSlotExclusive 停止其他所有運行中的預設檔後啟動指定預設檔（供排程與 Webhook 切換使用）。
func (s *DiscordService) StartSlotExclusive(ctx context.Context, userID int64, slotIndex int) (*PushResult, error) {
	unlock := s.lockUser(userID)
	defer unlock()

	for slot := 1; slot <= db.TotalPresetSlots; slot++ {
		if slot == slotIndex {
			continue
		}
		_ = s.stopInstanceUnlocked(ctx, userID, slot, true)
	}
	return s.pushInstanceUnlocked(ctx, userID, slotIndex, true, true)
}

func (s *DiscordService) UnbindDiscord(ctx context.Context, userID int64) error {
	_ = s.StopAllInstances(ctx, userID, true)
	b, _ := s.GetBinding(userID)
	_, err := s.Store.DB.Exec(`DELETE FROM discord_bindings WHERE user_id = ?`, userID)
	if err != nil {
		return err
	}

	dcfg := s.Cfg.Get().DiscordReserved
	if b != nil && dcfg.ClientID != "" && dcfg.ClientSecret != "" {
		tokToRevoke, _ := s.Crypto.Decrypt(b.AccessTokenEnc)
		if tokToRevoke == "" {
			tokToRevoke, _ = s.Crypto.Decrypt(b.RefreshTokenEnc)
		}
		if tokToRevoke != "" {
			form := url.Values{}
			form.Set("client_id", dcfg.ClientID)
			form.Set("client_secret", dcfg.ClientSecret)
			form.Set("token", tokToRevoke)
			_, _, _ = s.postFormJSON(ctx, DiscordRevokeURL, form)
		}
	}
	return nil
}

func (s *DiscordService) deleteRemoteSessionUnlocked(ctx context.Context, userID int64, slotIndex int, sessionToken, accessToken string, bestEffort bool) {
	if sessionToken == "" {
		return
	}
	tok := accessToken
	if tok == "" {
		t, _, err := s.ensureFreshTokenUnlocked(ctx, userID)
		if err != nil {
			if !bestEffort {
				_, _ = s.Store.DB.Exec(`UPDATE user_instances SET last_error = ? WHERE user_id = ? AND slot_index = ?`,
					"Failed to obtain credentials while clearing remote presence", userID, slotIndex)
			}
			_, _ = s.Store.DB.Exec(`UPDATE user_instances SET headless_session_token_enc = '' WHERE user_id = ? AND slot_index = ?`, userID, slotIndex)
			return
		}
		tok = t
	}

	bodyBytes, _ := json.Marshal(map[string]string{"token": sessionToken})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, DiscordHeadlessDel, bytes.NewReader(bodyBytes))
	if err == nil {
		req.Header.Set("Authorization", "Bearer "+tok)
		req.Header.Set("Content-Type", "application/json")
		resp, derr := s.HTTP.Do(req)
		if derr == nil {
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
			_ = resp.Body.Close()
		} else if !bestEffort {
			_, _ = s.Store.DB.Exec(`UPDATE user_instances SET last_error = ? WHERE user_id = ? AND slot_index = ?`,
				fmt.Sprintf("Remote presence cleanup warning: %v", derr), userID, slotIndex)
		}
	}
	_, _ = s.Store.DB.Exec(`UPDATE user_instances SET headless_session_token_enc = '' WHERE user_id = ? AND slot_index = ?`, userID, slotIndex)
}

// ================= HTTP 通訊底層輔助 =================

func (s *DiscordService) postHeadless(ctx context.Context, accessToken string, activity map[string]any, sessionToken string) (int, string, int, error) {
	payload := map[string]any{"activities": []any{activity}}
	if sessionToken != "" {
		payload["token"] = sessionToken
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return 0, "", 0, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, DiscordHeadlessURL, bytes.NewReader(raw))
	if err != nil {
		return 0, "", 0, err
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	req.Header.Set("Content-Type", "application/json")

	resp, err := s.HTTP.Do(req)
	if err != nil {
		return 0, "", 0, err
	}
	defer resp.Body.Close()

	bodyBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 32*1024))
	bodyStr := string(bodyBytes)
	retryAfter := parseRetryAfter(resp.Header.Get("Retry-After"), bodyStr)
	return resp.StatusCode, bodyStr, retryAfter, nil
}

func (s *DiscordService) postFormJSON(ctx context.Context, targetURL string, form url.Values) (map[string]any, int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, targetURL, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := s.HTTP.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()

	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 32*1024))
	var out map[string]any
	_ = json.Unmarshal(raw, &out)
	return out, resp.StatusCode, nil
}

func (s *DiscordService) fetchDiscordMe(ctx context.Context, accessToken string) (map[string]any, int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, DiscordMeURL, nil)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)

	resp, err := s.HTTP.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()

	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 32*1024))
	var out map[string]any
	_ = json.Unmarshal(raw, &out)
	return out, resp.StatusCode, nil
}

func parseRetryAfter(headerVal, bodyStr string) int {
	if headerVal != "" {
		if f, err := strconv.ParseFloat(strings.TrimSpace(headerVal), 64); err == nil && f > 0 {
			return clampRetry(int(math.Ceil(f)))
		}
	}
	if bodyStr != "" {
		var m map[string]any
		if json.Unmarshal([]byte(bodyStr), &m) == nil {
			if f, ok := m["retry_after"].(float64); ok && f > 0 {
				return clampRetry(int(math.Ceil(f)))
			}
		}
	}
	return 5
}

func clampRetry(sec int) int {
	if sec < 1 {
		return 1
	}
	if sec > 300 {
		return 300
	}
	return sec
}

func isSuccessStatus(code int) bool {
	return code == http.StatusOK || code == http.StatusCreated || code == http.StatusNoContent
}

func containsAny(s string, subs ...string) bool {
	for _, sub := range subs {
		if strings.Contains(s, sub) {
			return true
		}
	}
	return false
}

func strField(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	if v, ok := m[key].(string); ok {
		return v
	}
	return ""
}

