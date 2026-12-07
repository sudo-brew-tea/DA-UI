// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 DA-UI Contributors

package db

type User struct {
	ID               int64  `json:"id"`
	Username         string `json:"username"`
	PasswordHash     string `json:"-"`
	Role             string `json:"role"` // "admin" | "user"
	Slug             string `json:"slug"`
	IsActive         bool   `json:"is_active"`
	TokenVersion     int    `json:"-"`
	AllowShowJSON    bool   `json:"allow_show_json"`
	AllowManualJSON  bool   `json:"allow_manual_json"`
	TOTPSecretEnc    string `json:"-"`
	TOTPEnabled      bool   `json:"totp_enabled"`
	WebhookKeyHash   string `json:"-"`
	WebhookKeyPrefix string `json:"webhook_key_prefix"`
	WebhookEnabled   bool   `json:"webhook_enabled"`
	CreatedAt        string `json:"created_at"`
}

type UserInstance struct {
	ID                      int64  `json:"id"`
	UserID                  int64  `json:"user_id"`
	SlotIndex               int    `json:"slot_index"`
	ProfileName             string `json:"profile_name"`
	DisplayTitle            string `json:"display_title"`
	ActivityType            int    `json:"activity_type"`       // 0, 2, 3, 5
	Platform                string `json:"platform"`            // desktop, ps5, xbox, ios, android, ps4, samsung
	StatusDisplayType       int    `json:"status_display_type"` // 0, 1, 2
	Details                 string `json:"details"`
	DetailsURL              string `json:"details_url"`
	State                   string `json:"state"`
	StateURL                string `json:"state_url"`
	LargeImage              string `json:"large_image"` // 本地 <32hex>.png 或外部 https://...
	LargeText               string `json:"large_text"`
	LargeURL                string `json:"large_url"`
	SmallImage              string `json:"small_image"` // 本地 <32hex>.png 或外部 https://...
	SmallText               string `json:"small_text"`
	SmallURL                string `json:"small_url"`
	Button1Label            string `json:"button1_label"`
	Button1URL              string `json:"button1_url"`
	Button2Label            string `json:"button2_label"`
	Button2URL              string `json:"button2_url"`
	TimerMode               string `json:"timer_mode"` // "elapsed" | "countdown" | "custom_start" | "none"
	CustomStartEpoch        int64  `json:"custom_start_epoch"`
	CountdownEndEpoch       int64  `json:"countdown_end_epoch"`
	PartySize               int    `json:"party_size"`
	PartyMax                int    `json:"party_max"`
	IsEnabled               bool   `json:"is_enabled"`
	ManualMode              bool   `json:"manual_mode"`
	ManualJSON              string `json:"manual_json"`
	KeepaliveActive         bool   `json:"keepalive_active"`
	SessionStartedAt        int64  `json:"session_started_at"` // 毫秒時間戳
	HeadlessSessionTokenEnc string `json:"-"`
	LastPushAt              string `json:"last_push_at"`
	LastPushEpoch           int64  `json:"last_push_epoch"`
	NextPushEpoch           int64  `json:"next_push_epoch"`
	LastError               string `json:"last_error"`
	UpdatedAt               string `json:"updated_at"`
}

type DiscordBinding struct {
	UserID             int64  `json:"user_id"`
	DiscordUserID      string `json:"discord_user_id"`
	DiscordUsername    string `json:"discord_username"`
	DiscordGlobalName  string `json:"discord_global_name"`
	DiscordAvatar      string `json:"discord_avatar"`
	DiscordBanner      string `json:"discord_banner"`
	DiscordAccentColor int    `json:"discord_accent_color"`
	DiscordPublicFlags int    `json:"discord_public_flags"`
	DiscordDecoAsset   string `json:"discord_deco_asset"`
	DiscordClanTag     string `json:"discord_clan_tag"`
	AccessTokenEnc     string `json:"-"`
	RefreshTokenEnc    string `json:"-"`
	TokenExpiresAt     int64  `json:"token_expires_at"`
	LastError          string `json:"last_error"`
	BoundAt            string `json:"bound_at"`
}

type OAuthState struct {
	State     string
	UserID    int64
	Slug      string
	ReturnTo  string
	ExpiresAt int64
}

type UserImage struct {
	ID        int64  `json:"id"`
	UserID    int64  `json:"user_id"`
	Filename  string `json:"filename"`
	OrigName  string `json:"orig_name"`
	Width     int    `json:"width"`
	Height    int    `json:"height"`
	SizeBytes int64  `json:"size_bytes"`
	CreatedAt string `json:"created_at"`
}

type Schedule struct {
	ID          int64  `json:"id"`
	UserID      int64  `json:"user_id"`
	Name        string `json:"name"`
	Enabled     bool   `json:"enabled"`
	DaysOfWeek  string `json:"days_of_week"` // 例："0,1,2,3,4,5,6"（0=週日）
	TriggerTime string `json:"trigger_time"` // "HH:MM"（24 小時制）
	Timezone    string `json:"timezone"`     // 例："Asia/Taipei"
	Action      string `json:"action"`       // "start_exclusive" | "start_slot" | "stop_slot" | "stop_all"
	SlotIndex   int    `json:"slot_index"`   // 1..4
	LastRunKey  string `json:"last_run_key"`
	CreatedAt   string `json:"created_at"`
}

type AuditLog struct {
	ID            int64  `json:"id"`
	ActorUserID   int64  `json:"actor_user_id"`
	ActorUsername string `json:"actor_username"`
	Action        string `json:"action"`
	Target        string `json:"target"`
	Detail        string `json:"detail"`
	IP            string `json:"ip"`
	CreatedAt     string `json:"created_at"`
}

