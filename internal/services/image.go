// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 DA-UI Contributors

package services

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	"image/png"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	_ "golang.org/x/image/webp"

	"github.com/sudo-brew-tea/DA-UI/internal/config"
	"github.com/sudo-brew-tea/DA-UI/internal/crypto"
	"github.com/sudo-brew-tea/DA-UI/internal/db"
)

const (
	MaxImageDim       = 2048
	MaxImagesPerUser  = 30
	MaxExternalURLLen = 300
)

var (
	localPNGNameRe = regexp.MustCompile(`^[a-f0-9]{32}\.png$`)
	pngMagic       = []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}
	jpegMagic      = []byte{0xff, 0xd8, 0xff}
)

type ImageService struct {
	Cfg   *config.Manager
	Store *db.Store
}

func NewImageService(cfg *config.Manager, store *db.Store) *ImageService {
	return &ImageService{Cfg: cfg, Store: store}
}

// IsValidLocalPNGName 嚴格驗證檔名防止目錄穿越攻擊。
func IsValidLocalPNGName(name string) bool {
	return localPNGNameRe.MatchString(name)
}

// ValidateImageRef 校驗預設檔中填寫的圖片參考（留空、本機標準 PNG 或外部 https:// 圖床網址）。
func ValidateImageRef(ref string) (string, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return "", nil
	}
	if IsValidLocalPNGName(ref) {
		return ref, nil
	}
	if len(ref) > MaxExternalURLLen {
		return "", fmt.Errorf("external image URL is too long (max %d characters)", MaxExternalURLLen)
	}
	if strings.ContainsRune(ref, '\x00') || strings.ContainsAny(ref, " \t\r\n\"'<>") {
		return "", errors.New("external image URL contains invalid characters")
	}
	u, err := url.Parse(ref)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return "", errors.New("image must be an uploaded library filename or a valid https:// URL")
	}
	return ref, nil
}

// ResolvePublicImageURL 將本地檔名轉為公開 HTTPS 網址；若原為外部網址則原樣回傳。
func ResolvePublicImageURL(ref, domain string) string {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return ""
	}
	if IsValidLocalPNGName(ref) {
		return fmt.Sprintf("https://%s/assets/png/%s", domain, ref)
	}
	if strings.HasPrefix(ref, "https://") || strings.HasPrefix(ref, "http://") {
		return ref
	}
	return ""
}

func detectImageFormat(raw []byte) (string, error) {
	if len(raw) >= 8 && bytes.Equal(raw[:8], pngMagic) {
		return "png", nil
	}
	if len(raw) >= 3 && bytes.Equal(raw[:3], jpegMagic) {
		return "jpeg", nil
	}
	if len(raw) >= 12 && string(raw[0:4]) == "RIFF" && string(raw[8:12]) == "WEBP" {
		return "webp", nil
	}
	return "", errors.New("unsupported image format (only PNG, JPG, and WebP are allowed)")
}

// transcodeToCleanPNG 驗證魔術位元組與解析度後重新解碼並編碼為乾淨標準 PNG（徹底去 EXIF）。
func (s *ImageService) transcodeToCleanPNG(r io.Reader) (pngBytes []byte, width, height int, err error) {
	maxMB := s.Cfg.Get().Limits.MaxImageMB
	if maxMB < 1 {
		maxMB = 4
	}
	maxBytes := int64(maxMB) * 1024 * 1024

	raw, err := io.ReadAll(io.LimitReader(r, maxBytes+1))
	if err != nil {
		return nil, 0, 0, fmt.Errorf("failed to read uploaded file: %w", err)
	}
	if int64(len(raw)) > maxBytes {
		return nil, 0, 0, &APIError{StatusCode: 413, Message: fmt.Sprintf("image file exceeds %d MB limit", maxMB)}
	}
	if _, err := detectImageFormat(raw); err != nil {
		return nil, 0, 0, &APIError{StatusCode: 400, Message: err.Error()}
	}

	// 先檢查標頭尺寸，防止惡意高解析度圖片造成記憶體耗盡
	cfg, _, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil {
		return nil, 0, 0, &APIError{StatusCode: 400, Message: "failed to decode image header; file may be corrupted"}
	}
	if cfg.Width < 1 || cfg.Height < 1 || cfg.Width > MaxImageDim || cfg.Height > MaxImageDim {
		return nil, 0, 0, &APIError{
			StatusCode: 400,
			Message:    fmt.Sprintf("image dimensions out of bounds (allowed: 1x1 to %dx%d)", MaxImageDim, MaxImageDim),
		}
	}

	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, 0, 0, &APIError{StatusCode: 400, Message: "failed to decode image; please verify the file is intact"}
	}

	var out bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.DefaultCompression}
	if err := enc.Encode(&out, img); err != nil {
		return nil, 0, 0, fmt.Errorf("failed to encode PNG: %w", err)
	}
	return out.Bytes(), cfg.Width, cfg.Height, nil
}

func (s *ImageService) writePNGAtomic(pngBytes []byte) (string, error) {
	hexID, err := crypto.RandomHex(16)
	if err != nil {
		return "", err
	}
	filename := hexID + ".png"
	finalPath := filepath.Join(s.Cfg.Env.UploadDir, filename)
	tmpPath := finalPath + ".tmp"

	if err := os.WriteFile(tmpPath, pngBytes, 0o644); err != nil {
		return "", err
	}
	if err := os.Rename(tmpPath, finalPath); err != nil {
		_ = os.Remove(tmpPath)
		return "", err
	}
	return filename, nil
}

// SafeUnlink 安全移除本地上傳目錄內的指定 PNG 檔。
func (s *ImageService) SafeUnlink(filename string) {
	if !IsValidLocalPNGName(filename) {
		return
	}
	_ = os.Remove(filepath.Join(s.Cfg.Env.UploadDir, filename))
}

// SaveUserImage 轉檔儲存至個人圖片庫並寫入 user_images 資料表。
func (s *ImageService) SaveUserImage(userID int64, origName string, r io.Reader) (*db.UserImage, error) {
	var cnt int
	if err := s.Store.DB.QueryRow(`SELECT COUNT(*) FROM user_images WHERE user_id = ?`, userID).Scan(&cnt); err != nil {
		return nil, err
	}
	if cnt >= MaxImagesPerUser {
		return nil, &APIError{
			StatusCode: 400,
			Message:    fmt.Sprintf("Personal image library limit reached (max %d images); delete an old image first", MaxImagesPerUser),
		}
	}

	pngBytes, w, h, err := s.transcodeToCleanPNG(r)
	if err != nil {
		return nil, err
	}
	filename, err := s.writePNGAtomic(pngBytes)
	if err != nil {
		return nil, err
	}

	cleanOrig := filepath.Base(strings.TrimSpace(origName))
	if len(cleanOrig) > 80 {
		cleanOrig = cleanOrig[:80]
	}
	now := db.UTCNow()
	res, err := s.Store.DB.Exec(`
		INSERT INTO user_images (user_id, filename, orig_name, width, height, size_bytes, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)`,
		userID, filename, cleanOrig, w, h, int64(len(pngBytes)), now,
	)
	if err != nil {
		s.SafeUnlink(filename)
		return nil, err
	}
	id, _ := res.LastInsertId()
	return &db.UserImage{
		ID:        id,
		UserID:    userID,
		Filename:  filename,
		OrigName:  cleanOrig,
		Width:     w,
		Height:    h,
		SizeBytes: int64(len(pngBytes)),
		CreatedAt: now,
	}, nil
}

// ListUserImages 列出該用戶個人圖片庫內的所有已上傳圖片（新到舊）。
func (s *ImageService) ListUserImages(userID int64) ([]db.UserImage, error) {
	rows, err := s.Store.DB.Query(`
		SELECT id, user_id, filename, orig_name, width, height, size_bytes, created_at
		FROM user_images WHERE user_id = ? ORDER BY id DESC`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]db.UserImage, 0, 16)
	for rows.Next() {
		var img db.UserImage
		if err := rows.Scan(&img.ID, &img.UserID, &img.Filename, &img.OrigName, &img.Width, &img.Height, &img.SizeBytes, &img.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, img)
	}
	return out, rows.Err()
}

// UserOwnsImage 檢查指定本地檔名是否屬於該用戶圖庫。
func (s *ImageService) UserOwnsImage(userID int64, filename string) bool {
	if !IsValidLocalPNGName(filename) {
		return false
	}
	var one int
	err := s.Store.DB.QueryRow(`SELECT 1 FROM user_images WHERE user_id = ? AND filename = ?`, userID, filename).Scan(&one)
	return err == nil
}

// DeleteUserImage 刪除個人圖片庫內單張圖片並清除所有預設檔對該圖的引用。
func (s *ImageService) DeleteUserImage(userID int64, filename string) error {
	if !IsValidLocalPNGName(filename) {
		return &APIError{StatusCode: 400, Message: "invalid image filename"}
	}
	res, err := s.Store.DB.Exec(`DELETE FROM user_images WHERE user_id = ? AND filename = ?`, userID, filename)
	if err != nil {
		return err
	}
	aff, _ := res.RowsAffected()
	if aff == 0 {
		return &APIError{StatusCode: 404, Message: "image not found"}
	}
	_, _ = s.Store.DB.Exec(`UPDATE user_instances SET large_image = '' WHERE user_id = ? AND large_image = ?`, userID, filename)
	_, _ = s.Store.DB.Exec(`UPDATE user_instances SET small_image = '' WHERE user_id = ? AND small_image = ?`, userID, filename)
	s.SafeUnlink(filename)
	return nil
}

// CleanupAllUserImages 供管理員刪除用戶時完整清理其所有上傳圖片。
func (s *ImageService) CleanupAllUserImages(userID int64) {
	imgs, err := s.ListUserImages(userID)
	if err != nil {
		return
	}
	for _, img := range imgs {
		s.SafeUnlink(img.Filename)
	}
}

// SaveGlobalDefaultImage 管理員上傳並替換全域預設大封面圖。
func (s *ImageService) SaveGlobalDefaultImage(r io.Reader) (string, error) {
	pngBytes, _, _, err := s.transcodeToCleanPNG(r)
	if err != nil {
		return "", err
	}
	filename, err := s.writePNGAtomic(pngBytes)
	if err != nil {
		return "", err
	}
	oldPNG := s.Cfg.Get().Site.DefaultPNG
	if err := s.Cfg.Update(func(c *config.RootConfig) error {
		c.Site.DefaultPNG = filename
		return nil
	}); err != nil {
		s.SafeUnlink(filename)
		return "", err
	}
	if oldPNG != "" && oldPNG != filename {
		s.SafeUnlink(oldPNG)
	}
	return filename, nil
}

