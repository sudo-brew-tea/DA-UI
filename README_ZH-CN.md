# DA-UI (Discord Activities UI)

[![Version](https://img.shields.io/badge/version-v0.7.2-blue.svg)](https://github.com/sudo-brew-tea/DA-UI/releases)
[![Go](https://img.shields.io/badge/Go-1.24%2B-00ADD8.svg)](https://go.dev/)
[![Docker](https://img.shields.io/badge/Docker-Ready-2496ED.svg)](https://www.docker.com/)
[![License: AGPL v3](https://img.shields.io/badge/License-AGPL%20v3-blue.svg)](LICENSE)

[English](README.md) | [繁體中文](README_ZH-TW.md) | **简体中文**

**DA-UI** 是一款以纯 Go 语言编写、免常驻本地客户端的自架 **Discord Rich Presence 云端动态墙管理平台**。通过 Discord 官方 Social SDK Headless Sessions（规则 A）与 Embedded Activities（规则 B），让邀请制小群组用户无需开着电脑，即可在网页或 Discord 内嵌遥控器上自由切换个人活动状态。

---

## 项目说明与维护状态

> [!IMPORTANT]
> * **原始开发语言**：本项目的原始内容、代码注释与开发脉络均基于**繁体中文**开发；若英文或其他语系开发者不方便直接处理，建议搭配 AI 工具辅助翻译与理解。
> * **关于作者与项目更新**：因作者完全不懂英语及程序开发工作，本项目的开发工作**完全由 AI（例如 Google 等模型）完成**，因此本项目基本**永不维护、永不更新**，亦**无法接受任何 Issue 更改、功能请求或审查**。您仍可尝试提交 Issue，但大概率不会获得回应。如有任何重新开发或修改需求，请直接 **Fork（复制）本项目仓库** 自行处理。

---

## 界面预览

| 用户小后台与实时 Discord 名片预览 | 管理员大后台（4 标签控制台） |
| :---: | :---: |
| ![用户小后台](docs/images/subpanel-desktop.jpg) | ![管理员大后台](docs/images/admin-desktop.jpg) |
| *4 组独立预设档、实时 Discord 名片合成预览与手机模式切换* | *4×2 实时状态仪表板、10 项配置检查清单、用户管理与 TOTP 2FA* |

> [!NOTE]
> **截图说明**：为避免泄露个人账号信息、真实域名与实际部署环境，上述界面预览图由独立的 AI 脱敏静态示范 HTML 截图生成。截图中若出现少许中英混杂或显示小瑕疵，纯属示范用静态页面的模拟误差，**并非** DA-UI 实际代码的问题。

---

## 核心特色

* **免本地 IPC、24/7 云端自动保活**：使用 Discord 官方 OAuth2 Headless Sessions API，关闭电脑与浏览器后状态仍持续在线，内置 **±15% 心跳随机抖动** 与 **HTTP 429 `Retry-After` 自动退避**。
* **多实例预设档**：每位用户配发 **4 组独立预设档**（支持最多同时推播 2 个并附带风险警告），各自拥有独立会话、计时器与图文设置。
* **极致活动卡片自定义**：
  * 大封面图 ＋ 右下角圆形小头像（支持上传 PNG / JPG / WebP 自动剥离 EXIF 转标准 PNG，或使用个人图库与外部 HTTPS 网址）。
  * 双底部导航按钮（`buttons`）与 4 处点击链接（`details_url`、`state_url`、`large_url`、`small_url`）。
  * 经过时间、倒计时器（`timestamps.end`）、自定义开始时间、队伍人数（`party.size`）与成员栏优先显示字段（`status_display_type`）。
* **方案 B：Discord 内嵌活动免密遥控器**：可在 Discord 语音频道或私信中直接打开 `/activity` 面板切换状态；采用官方 `@discord/embedded-app-sdk` 免密识别已绑定用户，**绝不在 iframe 内提供密码框，并严格封锁管理员大后台**。
* **自动化与外部联动**：内置多时区 **时段自动排程** 与 **个人 Webhook API Key**，支持通过 iOS 快捷指令、OBS 或 Home Assistant 一键切换状态。
* **严谨的隔离与安全架构**：
  * 独立主密钥（`DAUI_MASTER_KEY` / `master.key`）搭配 **AES-256-GCM** 加密所有 OAuth2 Token 与 2FA 密钥，与 SQLite（WAL 模式）实体分离。
  * 隐藏大后台路径、管理员 **TOTP 2FA**、操作审计日志、`token_version` 即时凭证撤销、流式防溢出与固定容量限流器。
  * 管理员可针对单个普通用户开关 **「展示源码」** 与 **「纯手动 JSON 配置」** 权限，同时确保 `root_config.json` 与根目录伪装门户页（`/`）完全隔离。
* **零外部 CDN、三语界面**：原生前端与打包版 Discord SDK 全由本地提供，支持 **繁體中文／简体中文／English**。

---

## Discord 授权权限透明说明

因 Discord Social SDK 规定，使用无头动态推播必须申请 `openid sdk.social_layer_presence` 权限范围，Discord 授权画面会一并列出「好友列表／游戏邀请」等较广泛的说明文字。

本项目采用 **AGPL-3.0 完全开源**，以下明确列出 DA-UI 后端（`internal/services/discord.go`）**实际且唯一调用** 的 5 个 Discord API 端点：

| Discord API 端点 | 用途说明 |
| :--- | :--- |
| `POST /api/oauth2/token` | OAuth2 授权码换取凭证与到期自动续期 |
| `POST /api/oauth2/token/revoke` | 用户点击「解除绑定」或遭删除时即时注销凭证 |
| `GET /api/v10/users/@me` | 读取用户 ID、用户名与头像以显示绑定状态 |
| `POST /api/v10/users/@me/headless-sessions` | 创建与定时保活自定义活动状态卡片 |
| `POST /api/v10/users/@me/headless-sessions/delete` | 停止推播或切换平台时清除远程状态 |

DA-UI **绝不会** 读取、存储或发送任何好友名单、私人消息、服务器聊天内容或游戏邀请。

---

## 快速部署

### 方式一：一键交互安装（推荐）

全程三语交互引导，自动安装 Docker、配置反代模式、生成 `.env` 与 256-bit `DAUI_MASTER_KEY`，无需手动编辑配置文件：

* **安装最新版本（`main`）**：
```bash
bash <(curl -Ls https://raw.githubusercontent.com/sudo-brew-tea/DA-UI/main/scripts/install.sh)
```

* **安装／切换指定版本（最低支持 `v0.6.1`）**：
```bash
bash <(curl -Ls https://raw.githubusercontent.com/sudo-brew-tea/DA-UI/main/scripts/install.sh) v0.7.2
```

> [!WARNING]
> 本项目**仅考虑单向升级**，不保证数据库结构与配置文件向下兼容。指定版本与降级防护机制自 **`v0.6.1`** 起提供（不支持退回 `v0.6.0` 或更早版本）；如执意降级至较旧版本，脚本将强制显示严重警告并要求确认，风险与后果请自行负责。

安装完成后，随时在终端输入 `da-ui` 即可打开交互管理菜单（查看状态、实时日志、热备份与还原、紧急重置密码与关闭 2FA、一键无损升级或指定版本切换 `da-ui update v0.7.2`）。

### 方式二：手动 Docker Compose 部署

1. 克隆项目并由模板创建 `.env`：
```bash
git clone https://github.com/sudo-brew-tea/DA-UI.git /opt/da-ui
cd /opt/da-ui
cp .env.example .env && chmod 600 .env
```

2. 编辑 `.env` 填入 `DAUI_DOMAIN` 与随机 64 字符 Hex 的 `DAUI_MASTER_KEY`（可用 `openssl rand -hex 32` 生成）。
3. 准备数据目录并指派非 root 容器权限（UID `10001`）：
```bash
mkdir -p data uploads portal caddy_data caddy_config
chown -R 10001:10001 data uploads portal
```

4. 选择反代模式启动（默认直接从 GHCR 拉取 `linux/amd64` / `linux/arm64` 预编译镜像，免本地编译约 10 秒启动；如需从源码自行编译，在 `up -d` 后加 `--build`）：
* **内置 Caddy 自动签发 HTTPS（占用 80 / 443）**：
```bash
docker compose pull && docker compose up -d
```

* **对接外部 Nginx / Traefik（仅绑定本地端口 `127.0.0.1:20960`）**：
```bash
docker compose -f docker-compose.proxy.yml pull && docker compose -f docker-compose.proxy.yml up -d
```

外部 Nginx 只需将 `proxy_pass http://127.0.0.1:20960;` 并传入 `X-Forwarded-Proto $scheme;` 与 `X-Real-IP $remote_addr;` 即可。

---

## Discord Developer Portal 设置步骤

1. 前往 [Discord Developer Portal](https://discord.com/developers/applications) 创建新应用（名称即为卡片所属 App 名称）。
2. **解锁 Social SDK（规则 A 必填）**：左侧进入 `Games → Social SDK`，填写即时自助表单提交解锁。
3. **配置 OAuth2（规则 A 必填）**：
* 进入 `OAuth2`，确认 **Public Client** 为**关闭**状态。
* 在 **Redirects** 新增 `https://<你的域名>/app/callback`。
* 复制 **Client ID** 与 **Client Secret**。

4. **配置公开入口（规则 A 必填）**：进入 `General Information` 滚到最底部，在 **Connection Entrypoint URL** 填入 `https://<你的域名>/app` 并保存。
5. **启用内嵌活动遥控（规则 B 选填）**：
* 左侧进入 `Activities → URL Mappings`，将根映射 `/` 指向 `<你的域名>/activity`（不含 `https://`）。
* 进入 `Activities → Settings` 开启 **Enable Activities**。

6. 登录 DA-UI 管理员大后台 → **Discord 规则 A / B** 标签页，粘贴 Client ID 与 Client Secret 并勾选启用即可开始使用。

---

## Webhook 自动化 API

在用户小后台生成个人 API Key 后，即可由 iOS 快捷指令、OBS 或任意脚本发送 `POST` 请求：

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

支持的 `action`：`start_exclusive`（停止其他并启动指定预设档）、`start`、`push`、`update`、`stop`、`stop_all`。

---

## 免责声明与合规条款

* **非官方项目声明**：DA-UI 为独立开源社区项目，与 **Discord Inc.** 没有任何官方合作、授权、背书或隶属关系；「Discord」名称与相关商标均属 Discord Inc. 所有。
* **合规使用责任**：本项目仅提供通过 Discord 官方 API 进行自架管理的技术工具，所有部署者与使用者皆须自行遵守所在地法律法规以及 Discord 官方相关条款，请在使用前详阅并遵守：
  * [Discord 服务条款 (Terms of Service)](https://discord.com/terms)
  * [Discord 社区准则 (Community Guidelines)](https://discord.com/guidelines)
  * [Discord 开发者服务条款 (Developer Terms of Service)](https://discord.com/developers/docs/policies-and-agreements/developer-terms-of-service)
  * [Discord 开发者政策 (Developer Policy)](https://discord.com/developers/docs/policies-and-agreements/developer-policy)
* **风险与责任自负**：本软件依 AGPL-3.0 条款按「现状（AS IS）」提供，不附带任何明示或默示保证。因配置不当、滥用 API 频率限制、遗失加密主密钥（`DAUI_MASTER_KEY` / `master.key`）或违反第三方平台条款所致的账号限制、数据丢失或其他损失，均由部署者与使用者自行承担，项目作者与贡献者概不负责。

---

## 授权条款

本项目采用 **GNU Affero General Public License v3.0 (AGPL-3.0)** 授权，详见 [LICENSE](LICENSE)。任何对本项目进行修改并通过网络对外提供服务的衍生版本，均须遵循 AGPL-3.0 条款公开源代码。
