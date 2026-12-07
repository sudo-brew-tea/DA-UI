// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 DA-UI Contributors

package crypto

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base32"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/scrypt"
)

const (
	scryptN      = 32768
	scryptR      = 8
	scryptP      = 1
	scryptKeyLen = 32
	gcmPrefix    = "gcm1:"
)

// Service 封裝經由主金鑰域分離派生的加解密與簽章能力。
type Service struct {
	aeadKey     []byte
	webSignKey  []byte
	actSignKey  []byte
	KeySource   string // "env" | "file" | "generated"
	KeyFilePath string
}

// NewService 從環境變數或獨立檔案載入（或首次自動產生）32-byte 主金鑰。
func NewService(dataDir, envMasterKey string) (*Service, error) {
	keyFile := filepath.Join(dataDir, "master.key")
	var master []byte
	var source string

	if envMasterKey != "" {
		b, err := hex.DecodeString(strings.TrimSpace(envMasterKey))
		if err != nil || len(b) != 32 {
			return nil, errors.New("invalid DAUI_MASTER_KEY format: must be 64 hex characters (32 bytes)")
		}
		master = b
		source = "env"
	} else if raw, err := os.ReadFile(keyFile); err == nil {
		b, derr := hex.DecodeString(strings.TrimSpace(string(raw)))
		if derr != nil || len(b) != 32 {
			return nil, fmt.Errorf("master key file %s is corrupted or not 32 bytes", keyFile)
		}
		master = b
		source = "file"
		_ = os.Chmod(keyFile, 0o600)
	} else if errors.Is(err, os.ErrNotExist) {
		master = make([]byte, 32)
		if _, rerr := rand.Read(master); rerr != nil {
			return nil, rerr
		}
		tmp := keyFile + ".tmp"
		if werr := os.WriteFile(tmp, []byte(hex.EncodeToString(master)+"\n"), 0o600); werr != nil {
			return nil, fmt.Errorf("failed to write master.key: %w", werr)
		}
		if rerr := os.Rename(tmp, keyFile); rerr != nil {
			_ = os.Remove(tmp)
			return nil, rerr
		}
		_ = os.Chmod(keyFile, 0o600)
		source = "generated"
	} else {
		return nil, fmt.Errorf("failed to read master.key: %w", err)
	}

	return &Service{
		aeadKey:     deriveSubkey(master, "daui:aes-256-gcm:v1"),
		webSignKey:  deriveSubkey(master, "daui:jwt-web:v1"),
		actSignKey:  deriveSubkey(master, "daui:jwt-activity:v1"),
		KeySource:   source,
		KeyFilePath: keyFile,
	}, nil
}

func deriveSubkey(master []byte, context string) []byte {
	mac := hmac.New(sha256.New, master)
	mac.Write([]byte(context))
	return mac.Sum(nil)
}

// Encrypt 使用標準 AES-256-GCM 加密敏感字串（OAuth2 Token、Session Token、TOTP Secret）。
func (s *Service) Encrypt(plaintext string) (string, error) {
	if plaintext == "" {
		return "", nil
	}
	block, err := aes.NewCipher(s.aeadKey)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	ct := gcm.Seal(nil, nonce, []byte(plaintext), []byte("daui-v1"))
	return gcmPrefix + hex.EncodeToString(nonce) + ":" + hex.EncodeToString(ct), nil
}

// Decrypt 解密並驗證 AES-256-GCM 密文完整性。
func (s *Service) Decrypt(blob string) (string, error) {
	if blob == "" {
		return "", nil
	}
	if !strings.HasPrefix(blob, gcmPrefix) {
		return "", errors.New("unsupported ciphertext prefix")
	}
	parts := strings.SplitN(strings.TrimPrefix(blob, gcmPrefix), ":", 2)
	if len(parts) != 2 {
		return "", errors.New("malformed ciphertext format")
	}
	nonce, err := hex.DecodeString(parts[0])
	if err != nil {
		return "", err
	}
	ct, err := hex.DecodeString(parts[1])
	if err != nil {
		return "", err
	}
	block, err := aes.NewCipher(s.aeadKey)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	if len(nonce) != gcm.NonceSize() {
		return "", errors.New("invalid nonce length")
	}
	pt, err := gcm.Open(nil, nonce, ct, []byte("daui-v1"))
	if err != nil {
		return "", errors.New("decryption or authentication failed (verify master.key)")
	}
	return string(pt), nil
}

// ================= 密碼雜湊（scrypt） =================

func HashPassword(password string) (string, error) {
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	dk, err := scrypt.Key([]byte(password), salt, scryptN, scryptR, scryptP, scryptKeyLen)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("scrypt$%d$%d$%d$%s$%s",
		scryptN, scryptR, scryptP, hex.EncodeToString(salt), hex.EncodeToString(dk)), nil
}

func VerifyPassword(password, stored string) bool {
	parts := strings.Split(stored, "$")
	if len(parts) != 6 || parts[0] != "scrypt" {
		return false
	}
	n, err1 := strconv.Atoi(parts[1])
	r, err2 := strconv.Atoi(parts[2])
	p, err3 := strconv.Atoi(parts[3])
	salt, err4 := hex.DecodeString(parts[4])
	want, err5 := hex.DecodeString(parts[5])
	if err1 != nil || err2 != nil || err3 != nil || err4 != nil || err5 != nil || len(want) == 0 {
		return false
	}
	dk, err := scrypt.Key([]byte(password), salt, n, r, p, len(want))
	if err != nil {
		return false
	}
	return subtle.ConstantTimeCompare(dk, want) == 1
}

// ================= 雙域分離 HS256 JWT（網頁 Session & 方案 B 遙控） =================

type TokenClaims struct {
	UserID       int64  `json:"uid"`
	Role         string `json:"role"`
	TokenVersion int    `json:"tv"`
	Scope        string `json:"scp"` // "web" | "activity"
	IssuedAt     int64  `json:"iat"`
	ExpiresAt    int64  `json:"exp"`
}

const jwtHeaderB64 = "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9" // {"alg":"HS256","typ":"JWT"}

func (s *Service) signingKeyForScope(scope string) ([]byte, error) {
	switch scope {
	case "web":
		return s.webSignKey, nil
	case "activity":
		return s.actSignKey, nil
	default:
		return nil, errors.New("unknown token scope")
	}
}

// SignToken 簽發網頁 Cookie 或方案 B 短效記憶體 JWT（內含 token_version 支援即時撤銷）。
func (s *Service) SignToken(userID int64, role string, tokenVersion int, scope string, ttl time.Duration) (string, error) {
	key, err := s.signingKeyForScope(scope)
	if err != nil {
		return "", err
	}
	now := time.Now().Unix()
	claims := TokenClaims{
		UserID:       userID,
		Role:         role,
		TokenVersion: tokenVersion,
		Scope:        scope,
		IssuedAt:     now,
		ExpiresAt:    now + int64(ttl.Seconds()),
	}
	payloadBytes, err := json.Marshal(claims)
	if err != nil {
		return "", err
	}
	payloadB64 := base64.RawURLEncoding.EncodeToString(payloadBytes)
	signingInput := jwtHeaderB64 + "." + payloadB64

	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(signingInput))
	sigB64 := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	return signingInput + "." + sigB64, nil
}

// VerifyToken 驗證 JWT 簽章、有效期與預期作用域（確保方案 B Token 無法跨權操作網頁端或大後臺）。
func (s *Service) VerifyToken(tokenStr, expectedScope string) (*TokenClaims, error) {
	key, err := s.signingKeyForScope(expectedScope)
	if err != nil {
		return nil, err
	}
	parts := strings.Split(tokenStr, ".")
	if len(parts) != 3 || parts[0] != jwtHeaderB64 {
		return nil, errors.New("invalid token format")
	}
	signingInput := parts[0] + "." + parts[1]
	sigBytes, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return nil, errors.New("invalid token signature encoding")
	}
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(signingInput))
	if !hmac.Equal(sigBytes, mac.Sum(nil)) {
		return nil, errors.New("token signature verification failed")
	}

	payloadBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return nil, errors.New("invalid token payload")
	}
	var claims TokenClaims
	if err := json.Unmarshal(payloadBytes, &claims); err != nil {
		return nil, err
	}
	if claims.Scope != expectedScope {
		return nil, errors.New("token scope mismatch")
	}
	if time.Now().Unix() >= claims.ExpiresAt {
		return nil, errors.New("token expired")
	}
	return &claims, nil
}

// ================= TOTP 雙重驗證（RFC 6238，純標準庫零依賴） =================

func GenerateTOTPSecret() (string, error) {
	b := make([]byte, 20)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b), nil
}

func BuildOTPAuthURI(issuer, account, secret string) string {
	label := url.PathEscape(issuer + ":" + account)
	q := url.Values{}
	q.Set("secret", secret)
	q.Set("issuer", issuer)
	q.Set("algorithm", "SHA1")
	q.Set("digits", "6")
	q.Set("period", "30")
	return fmt.Sprintf("otpauth://totp/%s?%s", label, q.Encode())
}

func computeTOTP(secret string, counter uint64) (string, error) {
	clean := strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(secret), " ", ""))
	key, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(clean)
	if err != nil {
		return "", err
	}
	var buf [8]byte
	binary.BigEndian.PutUint64(buf[:], counter)
	mac := hmac.New(sha1.New, key)
	mac.Write(buf[:])
	sum := mac.Sum(nil)
	offset := sum[len(sum)-1] & 0x0f
	code := (uint32(sum[offset]&0x7f) << 24) |
		(uint32(sum[offset+1]) << 16) |
		(uint32(sum[offset+2]) << 8) |
		uint32(sum[offset+3])
	return fmt.Sprintf("%06d", code%1_000_000), nil
}

// VerifyTOTPStep 驗證 6 位數驗證碼並回傳命中的 30 秒時間步（容許前後各 1 個時間窗口，供防重放檢查）。
func VerifyTOTPStep(secret, code string, now time.Time) (uint64, bool) {
	code = strings.TrimSpace(code)
	if len(code) != 6 {
		return 0, false
	}
	step := uint64(now.Unix() / 30)
	for delta := int64(-1); delta <= 1; delta++ {
		if delta < 0 && step == 0 {
			continue
		}
		targetStep := uint64(int64(step) + delta)
		candidate, err := computeTOTP(secret, targetStep)
		if err != nil {
			return 0, false
		}
		if subtle.ConstantTimeCompare([]byte(candidate), []byte(code)) == 1 {
			return targetStep, true
		}
	}
	return 0, false
}

// VerifyTOTP 驗證 6 位數驗證碼，容許前後各 1 個時間窗口（±30 秒時鐘偏移）。
func VerifyTOTP(secret, code string, now time.Time) bool {
	_, ok := VerifyTOTPStep(secret, code, now)
	return ok
}

// ================= 隨機安全憑證與 Webhook API Key =================

func RandomHex(nBytes int) (string, error) {
	b := make([]byte, nBytes)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func RandomURLSafe(nBytes int) (string, error) {
	b := make([]byte, nBytes)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// RandomStrongPassword 產生首次啟動自動指派的高強度管理員密碼。
func RandomStrongPassword(length int) (string, error) {
	const charset = "ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz23456789@#%+=_-"
	if length < 16 {
		length = 16
	}
	raw := make([]byte, length)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	out := make([]byte, length)
	for i := range raw {
		out[i] = charset[int(raw[i])%len(charset)]
	}
	return string(out), nil
}

// GenerateWebhookKey 產生個人 Webhook API Key（資料庫僅儲存 SHA-256 雜湊與前綴）。
func GenerateWebhookKey() (rawKey, prefix, keyHash string, err error) {
	h, err := RandomHex(24)
	if err != nil {
		return "", "", "", err
	}
	rawKey = "daui_" + h
	prefix = rawKey[:13] + "..."
	keyHash = HashAPIKey(rawKey)
	return rawKey, prefix, keyHash, nil
}

func HashAPIKey(rawKey string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(rawKey)))
	return hex.EncodeToString(sum[:])
}

