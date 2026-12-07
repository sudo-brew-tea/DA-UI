# DA-UI (Discord Activities UI)

[![Version](https://img.shields.io/badge/version-v0.7.2-blue.svg)](https://github.com/sudo-brew-tea/DA-UI/releases)
[![Go](https://img.shields.io/badge/Go-1.24%2B-00ADD8.svg)](https://go.dev/)
[![Docker](https://img.shields.io/badge/Docker-Ready-2496ED.svg)](https://www.docker.com/)
[![License: AGPL v3](https://img.shields.io/badge/License-AGPL%20v3-blue.svg)](LICENSE)

[English](README.md) | **繁體中文** | [简体中文](README_ZH-CN.md)

**DA-UI** 是一款以純 Go 語言撰寫、免常駐本機客戶端的自架 **Discord Rich Presence 雲端動態牆管理平台**。透過 Discord 官方 Social SDK Headless Sessions（規則 A）與 Embedded Activities（規則 B），讓邀請制小群組用戶無需開著電腦，即可在網頁或 Discord 內嵌遙控器上自由切換個人活動狀態。

---

## 專案說明與維護狀態

> [!IMPORTANT]
> * **原始開發語言**：本專案之原始內容、程式碼註解與開發脈絡皆基於**繁體中文**開發；若英文或其他語系開發者不方便直接處理，建議搭配 AI 工具輔助翻譯與理解。
> * **關於作者與專案更新**：因作者完全不懂英語與程式開發工作，本專案之開發工作**完全由 AI（例如 Google 等模型）完成**，因此本專案基本**永不維護、永不更新**，亦**無法接受任何 Issue 更改、功能請求或審查**。您仍可嘗試送出 Issue，但大概率不會獲得回應。如有任何重新開發或修改需求，請直接 **Fork（複製）本專案庫** 自行處理。

---

## 介面預覽

| 用戶小後臺與即時 Discord 名片預覽 | 管理員大後臺（4 分頁控制台） |
| :---: | :---: |
| ![用戶小後臺](docs/images/subpanel-desktop.jpg) | ![管理員大後臺](docs/images/admin-desktop.jpg) |
| *4 組獨立預設檔、即時 Discord 名片合成預覽與手機模式切換* | *4×2 即時狀態儀表板、10 項配置檢核清單、用戶管理與 TOTP 2FA* |

> [!NOTE]
> **截圖說明**：為避免洩漏個人帳號資訊、真實網域與實際部署環境，上述介面預覽圖係由獨立的 AI 去敏靜態示範 HTML 截圖而成。截圖中若出現少許中英混雜或顯示小瑕疵，純屬示範用靜態頁面的模擬誤差，**並非** DA-UI 實際程式碼的問題。

---

## 核心特色

* **免本機 IPC、24/7 雲端自動保活**：使用 Discord 官方 OAuth2 Headless Sessions API，關閉電腦與瀏覽器後狀態仍持續在線，內建 **±15% 心跳隨機抖動** 與 **HTTP 429 `Retry-After` 自動退避**。
* **多實例預設檔**：每位用戶配發 **4 組獨立預設檔**（支援最多同時推播 2 個並附帶風險警告），各自擁有獨立工作階段、計時器與圖文設定。
* **極致活動卡片客製化**：
  * 大封面圖 ＋ 右下角圓形小頭像（支援上傳 PNG / JPG / WebP 自動剝離 EXIF 轉標準 PNG，或使用個人圖庫與外部 HTTPS 網址）。
  * 雙底部導航按鈕（`buttons`）與 4 處點擊連結（`details_url`、`state_url`、`large_url`、`small_url`）。
  * 經過時間、倒數計時器（`timestamps.end`）、自訂開始時間、隊伍人數（`party.size`）與成員欄優先顯示欄位（`status_display_type`）。
* **方案 B：Discord 內嵌活動免密遙控器**：可在 Discord 語音房或私訊中直接開啟 `/activity` 面板切換狀態；採用官方 `@discord/embedded-app-sdk` 免密識別已綁定用戶，**絕不在 iframe 內提供密碼框，並嚴格封鎖管理員大後臺**。
* **自動化與外部聯動**：內建多時區 **時段自動排程** 與 **個人 Webhook API Key**，支援透過 iOS 捷徑、OBS 或 Home Assistant 一鍵切換狀態。
* **嚴謹的隔離與安全架構**：
  * 獨立主金鑰（`DAUI_MASTER_KEY` / `master.key`）搭配 **AES-256-GCM** 加密所有 OAuth2 Token 與 2FA 密鑰，與 SQLite（WAL 模式）實體分離。
  * 隱藏大後臺路徑、管理員 **TOTP 2FA**、操作稽核日誌、`token_version` 即時憑證撤銷、串流防溢出與固定容量限流器。
  * 管理員可針對個別一般用戶開關 **「展示源碼」** 與 **「純手動 JSON 配置」** 權限，同時確保 `root_config.json` 與根目錄偽裝門戶頁（`/`）完全隔離。
* **零外部 CDN、三語介面**：原生前端與打包版 Discord SDK 全由本機提供，支援 **繁體中文／简体中文／English**。

---

## Discord 授權權限透明說明

因 Discord Social SDK 規定，使用無頭動態推播必須申請 `openid sdk.social_layer_presence` 權限範圍，Discord 授權畫面會一併列出「好友列表／遊戲邀請」等較廣泛的說明文字。

本專案採 **AGPL-3.0 完全開源**，以下明確列出 DA-UI 後端（`internal/services/discord.go`）**實際且唯一呼叫** 的 5 個 Discord API 端點：

| Discord API 端點 | 用途說明 |
| :--- | :--- |
| `POST /api/oauth2/token` | OAuth2 授權碼換取憑證與到期自動續期 |
| `POST /api/oauth2/token/revoke` | 用戶點擊「解除綁定」或遭刪除時即時註銷憑證 |
| `GET /api/v10/users/@me` | 讀取用戶 ID、用戶名與頭像以顯示綁定狀態 |
| `POST /api/v10/users/@me/headless-sessions` | 建立與定時保活自訂活動狀態卡片 |
| `POST /api/v10/users/@me/headless-sessions/delete` | 停止推播或切換平台時清除遠端狀態 |

DA-UI **絕不會** 讀取、儲存或發送任何好友名單、私人訊息、伺服器聊天內容或遊戲邀請。

---

## 快速部署

### 方式一：一鍵互動安裝（推薦）

全程三語互動引導，自動安裝 Docker、設定反代模式、生成 `.env` 與 256-bit `DAUI_MASTER_KEY`，無須手動編輯設定檔：

* **安裝最新版本（`main`）**：
```bash
bash <(curl -Ls https://raw.githubusercontent.com/sudo-brew-tea/DA-UI/main/scripts/install.sh)
```

* **安裝／切換指定版本（最低支援 `v0.6.1`）**：
```bash
bash <(curl -Ls https://raw.githubusercontent.com/sudo-brew-tea/DA-UI/main/scripts/install.sh) v0.7.2
```

> [!WARNING]
> 本專案**僅考慮單向升級**，不保證資料庫結構與設定檔向下相容。指定版本與降級防護機制自 **`v0.6.1`** 起提供（不支援退回 `v0.6.0` 或更早版本）；若執意降級至較舊版本，腳本會強制顯示嚴重警告並要求確認，風險與後果請自行負責。

安裝完成後，隨時在終端機輸入 `da-ui` 即可開啟互動管理選單（檢視狀態、即時日誌、熱備份與還原、緊急重置密碼與關閉 2FA、一鍵無損升級或指定版本切換 `da-ui update v0.7.2`）。

### 方式二：手動 Docker Compose 部署

1. 複製專案並由範本建立 `.env`：
```bash
git clone https://github.com/sudo-brew-tea/DA-UI.git /opt/da-ui
cd /opt/da-ui
cp .env.example .env && chmod 600 .env
```


2. 編輯 `.env` 填入 `DAUI_DOMAIN` 與隨機 64 字元 Hex 的 `DAUI_MASTER_KEY`（可用 `openssl rand -hex 32` 產生）。
3. 準備資料目錄並指派非 root 容器權限（UID `10001`）：
```bash
mkdir -p data uploads portal caddy_data caddy_config
chown -R 10001:10001 data uploads portal

```


4. 選擇反代模式啟動（預設直接從 GHCR 拉取 `linux/amd64` / `linux/arm64` 預編譯映像，免本機編譯約 10 秒啟動；如需從原始碼自行編譯，於 `up -d` 後加 `--build`）：
* **內建 Caddy 自動簽發 HTTPS（佔用 80 / 443）**：
```bash
docker compose pull && docker compose up -d
```


* **對接外部 Nginx / Traefik（僅綁定本機埠 `127.0.0.1:20960`）**：
```bash
docker compose -f docker-compose.proxy.yml pull && docker compose -f docker-compose.proxy.yml up -d
```


外部 Nginx 只需將 `proxy_pass http://127.0.0.1:20960;` 並帶入 `X-Forwarded-Proto $scheme;` 與 `X-Real-IP $remote_addr;` 即可。



---

## Discord Developer Portal 設定步驟

1. 前往 [Discord Developer Portal](https://discord.com/developers/applications) 建立新應用程式（名稱即為卡片所屬 App 名稱）。
2. **解鎖 Social SDK（規則 A 必填）**：左側進入 `Games → Social SDK`，填寫即時自助表單送出解鎖。
3. **設定 OAuth2（規則 A 必填）**：
* 進入 `OAuth2`，確認 **Public Client** 為**關閉**狀態。
* 在 **Redirects** 新增 `https://<你的網域>/app/callback`。
* 複製 **Client ID** 與 **Client Secret**。


4. **設定公開入口（規則 A 必填）**：進入 `General Information` 捲到最底部，於 **Connection Entrypoint URL** 填入 `https://<你的網域>/app` 並存檔。
5. **啟用內嵌活動遙控（規則 B 選填）**：
* 左側進入 `Activities → URL Mappings`，將根對應 `/` 指向 `<你的網域>/activity`（不含 `https://`）。
* 進入 `Activities → Settings` 開啟 **Enable Activities**。


6. 登入 DA-UI 管理員大後臺 → **Discord 規則 A / B** 分頁，貼上 Client ID 與 Client Secret 並勾選啟用即可開始使用。

---

## Webhook 自動化 API

於用戶小後臺產生個人 API Key 後，即可由 iOS 捷徑、OBS 或任何腳本發送 `POST` 請求：

```bash
curl -X POST "https://da.example.com/webhook/v1/trigger" \
  -H "Content-Type: application/json" \
  -H "X-API-Key: daui_xxxxxxxxxxxxxxxx" \
  -d '{
    "action": "start_exclusive",
    "slot": 1,
    "display_title": "Coding Go",
    "details": "Building DA-UI v0.7.2 (2026-12-07)",
    "platform": "desktop"
  }'
```

支援的 `action`：`start_exclusive`（停止其他並啟動指定預設檔）、`start`、`push`、`update`、`stop`、`stop_all`。

---

## 免責聲明與合規條款

* **非官方專案聲明**：DA-UI 為獨立開源社群專案，與 **Discord Inc.** 沒有任何官方合作、授權、背書或隸屬關係；「Discord」名稱與相關商標均屬 Discord Inc. 所有。
* **合規使用責任**：本專案僅提供透過 Discord 官方 API 進行自架管理之技術工具，所有部署者與使用者皆須自行遵守所在地法律法規以及 Discord 官方相關條款，請於使用前詳閱並遵守：
  * [Discord 服務條款 (Terms of Service)](https://discord.com/terms)
  * [Discord 社群準則 (Community Guidelines)](https://discord.com/guidelines)
  * [Discord 開發者服務條款 (Developer Terms of Service)](https://discord.com/developers/docs/policies-and-agreements/developer-terms-of-service)
  * [Discord 開發者政策 (Developer Policy)](https://discord.com/developers/docs/policies-and-agreements/developer-policy)
* **風險與責任自負**：本軟體依 AGPL-3.0 條款以「現狀（AS IS）」提供，不附帶任何明示或默示保證。因設定不當、濫用 API 頻率限制、遺失加密主金鑰（`DAUI_MASTER_KEY` / `master.key`）或違反第三方平台條款所致之帳號限制、資料遺失或其他損失，均由部署者與使用者自行承擔，專案作者與貢獻者概不負責。

---

## 授權條款

本專案採用 **GNU Affero General Public License v3.0 (AGPL-3.0)** 授權，詳見 [LICENSE](LICENSE)。任何對本專案進行修改並透過網路對外提供服務的衍生版本，均須遵循 AGPL-3.0 條款公開原始碼。
