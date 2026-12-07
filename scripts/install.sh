#!/usr/bin/env bash
# SPDX-License-Identifier: AGPL-3.0-or-later
# Copyright (C) 2026 DA-UI Contributors
#
# DA-UI v0.7.0 (2026-12-07) 一鍵互動安裝與版本管理引導器
# 用法（最新）：bash <(curl -Ls https://raw.githubusercontent.com/sudo-brew-tea/DA-UI/main/scripts/install.sh)
# 用法（指定版本，最低 v0.6.1）：bash <(curl -Ls https://raw.githubusercontent.com/sudo-brew-tea/DA-UI/main/scripts/install.sh) v0.7.0

set -euo pipefail

# ======================== 【倉庫來源預設區】 ========================
APP_VERSION="DA-UI 0.7.0 (2026-12-07)"
MIN_TARGET_VERSION="0.6.1"
GITHUB_URL="https://github.com/sudo-brew-tea/DA-UI"
GHCR_IMAGE_REPO="ghcr.io/sudo-brew-tea/da-ui"
INSTALL_DIR="${DAUI_INSTALL_DIR:-/opt/da-ui}"
REPO_URL="${DAUI_REPO_URL:-https://github.com/sudo-brew-tea/DA-UI.git}"
REPO_BRANCH="${DAUI_REPO_BRANCH:-main}"
# ====================================================================

# 終端色彩定義
RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
BLUE='\033[0;34m'
CYAN='\033[0;36m'
BOLD='\033[1m'
NC='\033[0m'

LANG_CODE="zh-TW"
IS_UPGRADE="false"
IS_DOWNGRADE="false"
USE_LOCAL="false"
FORCE_BUILD="false"
GENERATED_MASTER_KEY="false"
BACKUP_DIR=""
CURRENT_INSTALLED_VER=""
TARGET_SEMVER=""

# ======================== 【多語系文案系統】 ========================
msg() {
  local key="$1"
  case "${LANG_CODE}" in
    zh-CN)
      case "${key}" in
        err_root) echo "请使用 root 权限执行此安装脚本（例如 sudo bash ...）。" ;;
        err_tty) echo "无法读取终端交互输入（/dev/tty 不可用）。" ;;
        step_env_check) echo "[1/6] 检查系统环境与 Docker 依赖..." ;;
        step_fetch_repo) echo "[2/6] 同步 DA-UI 项目源码至 ${INSTALL_DIR}..." ;;
        step_cfg_detect) echo "[3/6] 检测配置文件 (.env)..." ;;
        step_dirs) echo "[4/6] 准备持久化数据目录与非 root 容器权限 (UID 10001)..." ;;
        step_compose) echo "[5/6] 构建并启动 DA-UI Docker 容器..." ;;
        step_cli) echo "[6/6] 注册全局管理命令 (da-ui) 并验证服务健康..." ;;
        ask_install_docker) echo "未检测到 Docker，是否自动安装官方 Docker 引擎？[Y/n]: " ;;
        err_no_docker) echo "未安装 Docker，无法继续部署。" ;;
        err_no_compose) echo "未检测到 docker compose 插件，请先升级 Docker 或安装 docker-compose-plugin。" ;;
        detected_local_repo) echo "检测到当前目录已包含 DA-UI 项目文件，将直接同步部署。" ;;
        detected_old_env) echo "检测到现有配置文件 (${INSTALL_DIR}/.env)，进入【无损升级模式】。" ;;
        detected_fresh) echo "未检测到 .env，进入【全新交互安装模式】。" ;;
        upgrade_stopping) echo "正在安全停止旧容器并创建升级前快照..." ;;
        upgrade_backup_ok) echo "升级前快照已保存至：" ;;
        upgrade_merge_ok) echo "已完整保留既有 .env 配置，并补齐新版缺少的配置项（新增项数：" ;;
        upgrade_merge_none) echo "既有 .env 字段已完整，未覆盖任何旧配置。" ;;
        upgrade_master_kept) echo "已保留既有加密主密钥配置（不覆盖，确保原数据库凭据可正常解密）。" ;;
        fresh_copy_ok) echo "已从 .env.example 复制生成初始 .env 配置文件。" ;;
        port443_busy) echo "检测到本机 443 端口已被其他服务占用，建议选择模式 2（外部反代模式）避免冲突。" ;;
        ask_proxy_title) echo "请选择反向代理与 HTTPS 部署模式：" ;;
        opt_proxy_caddy) echo "  1. 内置 Caddy 自动签发 HTTPS（需占用本机 80 / 443 端口）" ;;
        opt_proxy_ext) echo "  2. 外部反代模式（仅监听本机端口，对接现有 Nginx / Traefik / 443 SNI）" ;;
        ask_proxy_choice) echo "请输入选项 [1-2]" ;;
        ask_domain) echo "请输入公开域名（DNS A 记录需指向本机 IP）" ;;
        err_domain) echo "域名格式无效，请重新输入（例如 da.example.com，无需包含 https://）。" ;;
        ask_port) echo "请输入 DA-UI 服务监听端口（1024-65535）" ;;
        err_port) echo "端口必须是 1024 到 65535 之间的数字。" ;;
        ask_admin_path) echo "请输入管理员大后台隐藏路径（直接回车自动随机生成）" ;;
        err_admin_path) echo "路径不可为系统保留路径（/, /app, /u, /api, /assets, /activity, /webhook）或含非法字符。" ;;
        ask_admin_user) echo "请输入初始管理员账号（3-32 位字母数字，直接回车随机生成）" ;;
        err_admin_user) echo "账号仅允许 3-32 位字母、数字与 _ . -。" ;;
        ask_admin_pass) echo "请输入初始管理员密码（至少 6 位，直接回车自动生成高强度随机密码）" ;;
        err_admin_pass) echo "密码长度至少 6 位，且不可包含空格、引号或 $ 符号。" ;;
        ask_tz) echo "请输入默认时区（用于定时排程）" ;;
        gen_master_ok) echo "已自动生成 256-bit 安全加密主密钥 (DAUI_MASTER_KEY) 并写入 .env。" ;;
        building_wait) echo "正在本地打包 Discord SDK 并编译 Go 静态二进制文件，约需 1~3 分钟，请稍候..." ;;
        pulling_image) echo "正在从 GHCR 拉取预编译多架构 Docker 镜像（免本地编译，约需 10 秒）..." ;;
        pull_ok) echo "预编译镜像拉取成功，正在启动容器..." ;;
        pull_fallback_build) echo "未能拉取 GHCR 预编译镜像（可能尚未公开或网络受限），自动切换为本地源码编译模式..." ;;
        health_wait) echo "等待 DA-UI 容器通过健康检查..." ;;
        health_ok) echo "DA-UI 容器运行正常（健康检查已通过）" ;;
        health_warn) echo "容器已启动，但尚未在超时内返回健康状态，请运行 da-ui 查看日志。" ;;
        summary_title) echo "部署 / 升级完成！" ;;
        summary_mode) echo "部署模式" ;;
        summary_admin_url) echo "管理员大后台入口" ;;
        summary_admin_user) echo "管理员账号" ;;
        summary_admin_pass) echo "管理员密码" ;;
        summary_upgrade_pass) echo "（升级模式已保留数据库内既有密码）" ;;
        summary_discord_sec) echo "【Discord Developer Portal 对应网址】" ;;
        summary_portal) echo "根路径伪装门户页" ;;
        summary_entry) echo "规则 A Entrypoint" ;;
        summary_redirect) echo "规则 A Redirect URI" ;;
        summary_rule_b) echo "规则 B URL Mapping" ;;
        summary_key_warn) echo "【安全提醒】请妥善备份 ${INSTALL_DIR}/.env 中的 DAUI_MASTER_KEY，丢失将无法解密已绑定的 Discord Token 与 2FA 密钥！" ;;
        summary_cli_tip) echo "随时输入以下命令打开交互管理菜单：" ;;
        summary_proxy_tip) echo "外部反代提示：请将您的 Nginx / Traefik 反向代理至" ;;
        summary_repo) echo "GitHub 项目地址" ;;
        err_source_missing) echo "无法在 ${INSTALL_DIR} 找到 .env.example 或 docker-compose.yml，请检查 REPO_URL 是否正确。" ;;
        err_ver_fmt) echo "版本号格式无效，请使用如 v0.6.1 的标准语义版本号。" ;;
        err_ver_min) echo "目标版本 v${TARGET_SEMVER} 低于最低支持版本！本项目自 v${MIN_TARGET_VERSION} 起才支持指定版本安装与降级，不支持退回 v0.6.0 或更早版本。" ;;
        err_tag_missing) echo "远程仓库中找不到对应的版本 Tag：${REPO_BRANCH}，请前往 ${GITHUB_URL}/releases 确认版本号。" ;;
        ver_target_info) echo "目标安装版本 / 分支：" ;;
        ver_same_info) echo "检测到当前已安装相同版本 (v${CURRENT_INSTALLED_VER})，将执行同版本重建与配置保留。" ;;
        downgrade_title) echo "【严重警告：即将执行版本降级 (v${CURRENT_INSTALLED_VER} -> v${TARGET_SEMVER})】" ;;
        downgrade_warn_1) echo "本项目仅考虑单向升级，不保证数据库结构与配置文件向下兼容！" ;;
        downgrade_warn_2) echo "如执意降级导致数据异常、配置损坏或服务无法启动，后果请自行负责。（降级前仍会先自动创建备份快照）" ;;
        downgrade_ask) echo "我已充分了解降级风险并自行承担责任，确认继续降级？[y/N]: " ;;
        downgrade_aborted) echo "已安全取消降级操作，未对现有服务做任何修改。" ;;
        *) echo "${key}" ;;
      esac
      ;;
    en)
      case "${key}" in
        err_root) echo "Please run this installer as root (e.g. sudo bash ...)." ;;
        err_tty) echo "Unable to read interactive input (/dev/tty unavailable)." ;;
        step_env_check) echo "[1/6] Checking system environment and Docker dependencies..." ;;
        step_fetch_repo) echo "[2/6] Syncing DA-UI source repository to ${INSTALL_DIR}..." ;;
        step_cfg_detect) echo "[3/6] Detecting configuration file (.env)..." ;;
        step_dirs) echo "[4/6] Preparing persistent directories and non-root permissions (UID 10001)..." ;;
        step_compose) echo "[5/6] Building and starting DA-UI Docker container(s)..." ;;
        step_cli) echo "[6/6] Installing global management command (da-ui) and verifying health..." ;;
        ask_install_docker) echo "Docker is not installed. Install official Docker Engine automatically? [Y/n]: " ;;
        err_no_docker) echo "Docker is required to continue deployment." ;;
        err_no_compose) echo "Docker Compose v2 plugin not found. Please install docker-compose-plugin." ;;
        detected_local_repo) echo "Local DA-UI repository detected; syncing directly from local workspace." ;;
        detected_old_env) echo "Existing .env detected at ${INSTALL_DIR}/.env — entering [Safe Upgrade Mode]." ;;
        detected_fresh) echo "No existing .env found — entering [Interactive Fresh Install Mode]." ;;
        upgrade_stopping) echo "Gracefully stopping running container and creating pre-upgrade snapshot..." ;;
        upgrade_backup_ok) echo "Pre-upgrade snapshot saved to:" ;;
        upgrade_merge_ok) echo "Preserved all existing .env values and appended missing keys from template (added:" ;;
        upgrade_merge_none) echo "Existing .env already contains all keys; no settings were overwritten." ;;
        upgrade_master_kept) echo "Preserved existing encryption master key configuration (zero decryption breakage)." ;;
        fresh_copy_ok) echo "Created initial .env from .env.example template." ;;
        port443_busy) echo "Port 443 is currently in use by another process. Option 2 (External Proxy) is recommended." ;;
        ask_proxy_title) echo "Select Reverse Proxy & HTTPS Mode:" ;;
        opt_proxy_caddy) echo "  1. Built-in Caddy Auto HTTPS (requires ports 80 & 443)" ;;
        opt_proxy_ext) echo "  2. External Reverse Proxy (binds localhost port for Nginx / Traefik / 443 SNI)" ;;
        ask_proxy_choice) echo "Choose option [1-2]" ;;
        ask_domain) echo "Enter your public domain (DNS A record must point to this server)" ;;
        err_domain) echo "Invalid domain format. Please enter a hostname without https:// (e.g. da.example.com)." ;;
        ask_port) echo "Enter DA-UI service port (1024-65535)" ;;
        err_port) echo "Port must be a number between 1024 and 65535." ;;
        ask_admin_path) echo "Enter hidden Admin Panel path (press Enter to auto-generate random path)" ;;
        err_admin_path) echo "Path cannot be a reserved route (/, /app, /u, /api, /assets, /activity, /webhook) or contain invalid characters." ;;
        ask_admin_user) echo "Enter initial Admin username (3-32 chars, press Enter to auto-generate)" ;;
        err_admin_user) echo "Username must be 3-32 characters using letters, numbers, or _ . -." ;;
        ask_admin_pass) echo "Enter initial Admin password (min 6 chars, press Enter to auto-generate strong password)" ;;
        err_admin_pass) echo "Password must be at least 6 characters and cannot contain spaces, quotes, or $." ;;
        ask_tz) echo "Enter default timezone (for scheduled presence rules)" ;;
        gen_master_ok) echo "Auto-generated 256-bit encryption master key (DAUI_MASTER_KEY) and saved to .env." ;;
        building_wait) echo "Building Discord SDK and static Go binary locally (~1-3 min)..." ;;
        pulling_image) echo "Pulling prebuilt multi-arch Docker image from GHCR (~10s, zero local compile)..." ;;
        pull_ok) echo "Prebuilt image pulled successfully! Starting container(s)..." ;;
        pull_fallback_build) echo "Unable to pull prebuilt GHCR image (package may be private or unreachable); falling back to local source build..." ;;
        health_wait) echo "Waiting for DA-UI container healthcheck..." ;;
        health_ok) echo "DA-UI container is healthy and running!" ;;
        health_warn) echo "Container started, but healthcheck did not pass within timeout. Run 'da-ui' to inspect logs." ;;
        summary_title) echo "Deployment / Upgrade Complete!" ;;
        summary_mode) echo "Deploy Mode" ;;
        summary_admin_url) echo "Admin Panel URL" ;;
        summary_admin_user) echo "Admin Username" ;;
        summary_admin_pass) echo "Admin Password" ;;
        summary_upgrade_pass) echo "(Upgrade mode kept your existing database password)" ;;
        summary_discord_sec) echo "[Discord Developer Portal URLs]" ;;
        summary_portal) echo "Root Disguise Portal" ;;
        summary_entry) echo "Rule A Entrypoint" ;;
        summary_redirect) echo "Rule A Redirect URI" ;;
        summary_rule_b) echo "Rule B URL Mapping" ;;
        summary_key_warn) echo "[SECURITY] Back up DAUI_MASTER_KEY in ${INSTALL_DIR}/.env separately. Losing it prevents decrypting stored Discord tokens & 2FA secrets!" ;;
        summary_cli_tip) echo "Run the following command anytime to open the management menu:" ;;
        summary_proxy_tip) echo "External Proxy Tip: Point your Nginx / Traefik upstream to" ;;
        summary_repo) echo "GitHub Repository" ;;
        err_source_missing) echo "Missing .env.example or docker-compose.yml in ${INSTALL_DIR}. Verify REPO_URL." ;;
        err_ver_fmt) echo "Invalid version format. Please specify a standard SemVer tag such as v0.6.1." ;;
        err_ver_min) echo "Target version v${TARGET_SEMVER} is below the minimum supported version! Version switching & downgrade support starts at v${MIN_TARGET_VERSION}; rolling back to v0.6.0 or earlier is NOT supported." ;;
        err_tag_missing) echo "Release tag '${REPO_BRANCH}' was not found on remote repository. Check ${GITHUB_URL}/releases." ;;
        ver_target_info) echo "Target Version / Ref:" ;;
        ver_same_info) echo "Same version (v${CURRENT_INSTALLED_VER}) is already installed; proceeding with safe rebuild." ;;
        downgrade_title) echo "[CRITICAL WARNING: VERSION DOWNGRADE DETECTED (v${CURRENT_INSTALLED_VER} -> v${TARGET_SEMVER})]" ;;
        downgrade_warn_1) echo "This project is designed for ONE-WAY FORWARD UPGRADES ONLY. Database schemas and configs are NOT guaranteed to be backward-compatible!" ;;
        downgrade_warn_2) echo "If downgrading causes data corruption or startup failure, you proceed strictly at your own risk. (A pre-downgrade backup snapshot will still be created.)" ;;
        downgrade_ask) echo "I understand the risks and accept full responsibility. Continue downgrade? [y/N]: " ;;
        downgrade_aborted) echo "Downgrade aborted safely. No changes were made." ;;
        *) echo "${key}" ;;
      esac
      ;;
    *)
      # 預設：繁體中文（臺灣）
      case "${key}" in
        err_root) echo "請使用 root 權限執行此安裝腳本（例如 sudo bash ...）。" ;;
        err_tty) echo "無法讀取終端機互動輸入（/dev/tty 不可用）。" ;;
        step_env_check) echo "[1/6] 檢查系統環境與 Docker 依賴..." ;;
        step_fetch_repo) echo "[2/6] 同步 DA-UI 專案原始碼至 ${INSTALL_DIR}..." ;;
        step_cfg_detect) echo "[3/6] 偵測設定檔 (.env)..." ;;
        step_dirs) echo "[4/6] 準備持久化資料目錄與非 root 容器權限 (UID 10001)..." ;;
        step_compose) echo "[5/6] 建置並啟動 DA-UI Docker 容器..." ;;
        step_cli) echo "[6/6] 註冊全域管理指令 (da-ui) 並驗證服務健康..." ;;
        ask_install_docker) echo "未偵測到 Docker，是否自動安裝官方 Docker 引擎？[Y/n]: " ;;
        err_no_docker) echo "未安裝 Docker，無法繼續部署。" ;;
        err_no_compose) echo "未偵測到 docker compose v2 外掛，請先升級 Docker 或安裝 docker-compose-plugin。" ;;
        detected_local_repo) echo "偵測到目前目錄已包含 DA-UI 專案檔案，將直接同步部署。" ;;
        detected_old_env) echo "偵測到既有設定檔 (${INSTALL_DIR}/.env)，進入【無損升級模式】。" ;;
        detected_fresh) echo "未偵測到 .env，進入【全新互動安裝模式】。" ;;
        upgrade_stopping) echo "正在安全停止舊容器並建立升級前快照..." ;;
        upgrade_backup_ok) echo "升級前快照已備份至：" ;;
        upgrade_merge_ok) echo "已完整保留既有 .env 設定，並補齊新版缺少的設定項目（新增項目數：" ;;
        upgrade_merge_none) echo "既有 .env 欄位已完整，未覆蓋任何舊設定。" ;;
        upgrade_master_kept) echo "已保留既有加密主金鑰配置（不覆蓋，確保原資料庫憑證可正常解密）。" ;;
        fresh_copy_ok) echo "已由 .env.example 複製產生初始 .env 設定檔。" ;;
        port443_busy) echo "偵測到本機 443 埠已被其他服務佔用，建議選擇模式 2（外部反代模式）避免衝突。" ;;
        ask_proxy_title) echo "請選擇反向代理與 HTTPS 部署模式：" ;;
        opt_proxy_caddy) echo "  1. 內建 Caddy 自動簽發 HTTPS（需佔用本機 80 / 443 埠）" ;;
        opt_proxy_ext) echo "  2. 外部反代模式（僅監聽本機埠，對接既有 Nginx / Traefik / 443 SNI）" ;;
        ask_proxy_choice) echo "請輸入選項 [1-2]" ;;
        ask_domain) echo "請輸入公開網域（DNS A 紀錄須先指向本機 IP）" ;;
        err_domain) echo "網域格式無效，請重新輸入（例如 da.example.com，無須包含 https://）。" ;;
        ask_port) echo "請輸入 DA-UI 服務監聽埠號（1024-65535）" ;;
        err_port) echo "埠號必須是 1024 至 65535 之間的數字。" ;;
        ask_admin_path) echo "請輸入管理員大後臺隱藏路徑（直接按 Enter 自動隨機生成）" ;;
        err_admin_path) echo "路徑不可為系統保留路徑（/, /app, /u, /api, /assets, /activity, /webhook）或含非法字元。" ;;
        ask_admin_user) echo "請輸入初始管理員帳號（3-32 位英數，直接按 Enter 自動隨機生成）" ;;
        err_admin_user) echo "帳號僅允許 3-32 位英文字母、數字與 _ . -。" ;;
        ask_admin_pass) echo "請輸入初始管理員密碼（至少 6 碼，直接按 Enter 自動產生高強度隨機密碼）" ;;
        err_admin_pass) echo "密碼長度至少 6 碼，且不可包含空格、引號或 $ 符號。" ;;
        ask_tz) echo "請輸入預設時區（供時段排程使用）" ;;
        gen_master_ok) echo "已自動生成 256-bit 安全加密主金鑰 (DAUI_MASTER_KEY) 並寫入 .env。" ;;
        building_wait) echo "正在本機打包 Discord SDK 並編譯 Go 靜態執行檔，約需 1~3 分鐘，請稍候..." ;;
        pulling_image) echo "正在從 GHCR 拉取預編譯多架構 Docker 映像（免本機編譯，約需 10 秒）..." ;;
        pull_ok) echo "預編譯映像拉取成功，正在啟動容器..." ;;
        pull_fallback_build) echo "無法拉取 GHCR 預編譯映像（可能尚未設為公開或網路受限），自動切換為本機原始碼編譯模式..." ;;
        health_wait) echo "等待 DA-UI 容器通過健康檢查..." ;;
        health_ok) echo "DA-UI 容器運行正常（健康檢查已通過）" ;;
        health_warn) echo "容器已啟動，但尚未在逾時內通過健康檢查，請執行 da-ui 檢視日誌。" ;;
        summary_title) echo "部署 / 升級完成！" ;;
        summary_mode) echo "部署模式" ;;
        summary_admin_url) echo "管理員大後臺入口" ;;
        summary_admin_user) echo "管理員帳號" ;;
        summary_admin_pass) echo "管理員密碼" ;;
        summary_upgrade_pass) echo "（升級模式已保留資料庫內既有密碼）" ;;
        summary_discord_sec) echo "【Discord Developer Portal 對應網址】" ;;
        summary_portal) echo "根目錄偽裝門戶頁" ;;
        summary_entry) echo "規則 A Entrypoint" ;;
        summary_redirect) echo "規則 A Redirect URI" ;;
        summary_rule_b) echo "規則 B URL Mapping" ;;
        summary_key_warn) echo "【安全提醒】請務必另行備份 ${INSTALL_DIR}/.env 中的 DAUI_MASTER_KEY，遺失將無法解密已綁定的 Discord Token 與 2FA 金鑰！" ;;
        summary_cli_tip) echo "隨時輸入以下指令開啟互動管理選單：" ;;
        summary_proxy_tip) echo "外部反代提示：請將您的 Nginx / Traefik 反向代理至" ;;
        summary_repo) echo "GitHub 專案位址" ;;
        err_source_missing) echo "無法在 ${INSTALL_DIR} 找到 .env.example 或 docker-compose.yml，請確認 REPO_URL 是否正確。" ;;
        err_ver_fmt) echo "版本號格式無效，請使用如 v0.6.1 的標準語意版本號。" ;;
        err_ver_min) echo "目標版本 v${TARGET_SEMVER} 低於最低支援門檻！本專案自 v${MIN_TARGET_VERSION} 起才支援指定版本安裝與降級，不支援退回 v0.6.0 或更早版本。" ;;
        err_tag_missing) echo "遠端倉庫中找不到對應的版本 Tag：${REPO_BRANCH}，請前往 ${GITHUB_URL}/releases 確認版本號。" ;;
        ver_target_info) echo "目標安裝版本 / 分支：" ;;
        ver_same_info) echo "偵測到目前已安裝相同版本 (v${CURRENT_INSTALLED_VER})，將執行同版本重建並保留既有設定。" ;;
        downgrade_title) echo "【嚴重警告：即將執行版本降級 (v${CURRENT_INSTALLED_VER} -> v${TARGET_SEMVER})】" ;;
        downgrade_warn_1) echo "本專案僅考慮單向升級，不保證資料庫結構與設定檔向下相容！" ;;
        downgrade_warn_2) echo "若執意降級導致資料異常、設定損壞或服務無法啟動，後果請自行負責。（降級前仍會先自動建立備份快照）" ;;
        downgrade_ask) echo "我已充分瞭解降級風險並自行承擔責任，確認繼續降級？[y/N]: " ;;
        downgrade_aborted) echo "已安全取消降級操作，未對現有服務做任何更動。" ;;
        *) echo "${key}" ;;
      esac
      ;;
  esac
}

# ======================== 【底層工具函式】 ========================
read_tty() {
  local prompt="$1"
  local out_var="$2"
  local val=""
  if [[ ! -r /dev/tty ]]; then
    echo -e "${RED}[ERROR] $(msg err_tty)${NC}" >&2
    exit 1
  fi
  printf "%b" "${prompt}" > /dev/tty
  IFS= read -r val < /dev/tty || true
  val="${val%$'\r'}"
  printf -v "${out_var}" '%s' "${val}"
}

gen_hex() {
  local n_bytes="$1"
  if command -v openssl >/dev/null 2>&1; then
    openssl rand -hex "${n_bytes}"
  else
    od -An -tx1 -N "${n_bytes}" /dev/urandom | tr -d ' \n'
  fi
}

# 避免 $、引號與反斜線，確保 Docker Compose .env 零轉義風險且防 pipefail SIGPIPE
gen_strong_pass() {
  local target_len="${1:-20}"
  local out=""
  local chunk=""
  while [[ "${#out}" -lt "${target_len}" ]]; do
    if command -v openssl >/dev/null 2>&1; then
      chunk="$(openssl rand -base64 48 | LC_ALL=C tr -dc 'ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz23456789@#%+=_-' || true)"
    else
      chunk="$(dd if=/dev/urandom bs=256 count=1 2>/dev/null | LC_ALL=C tr -dc 'ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz23456789@#%+=_-' || true)"
    fi
    out="${out}${chunk}"
  done
  printf '%s' "${out:0:${target_len}}"
}

get_env_val() {
  local file="$1"
  local key="$2"
  local line=""
  if [[ ! -f "${file}" ]]; then
    return 0
  fi
  line="$(grep -E "^${key}=" "${file}" | tail -n 1 || true)"
  line="${line%$'\r'}"
  printf '%s' "${line#*=}"
}

# 純 Bash 原子鍵值更新（徹底杜絕 sed 遇到特殊符號 / & # 時崩潰）
set_env_kv() {
  local file="$1"
  local key="$2"
  local val="$3"
  local tmp="${file}.tmp.$$"
  local found="false"
  local line=""

  : > "${tmp}"
  if [[ -f "${file}" ]]; then
    while IFS= read -r line || [[ -n "${line}" ]]; do
      line="${line%$'\r'}"
      if [[ "${line}" == "${key}="* ]]; then
        printf '%s=%s\n' "${key}" "${val}" >> "${tmp}"
        found="true"
      else
        printf '%s\n' "${line}" >> "${tmp}"
      fi
    done < "${file}"
  fi
  if [[ "${found}" != "true" ]]; then
    printf '%s=%s\n' "${key}" "${val}" >> "${tmp}"
  fi
  chmod 600 "${tmp}"
  mv -f "${tmp}" "${file}"
}

# 升級模式：僅補齊新版 .env.example 中不存在於舊 .env 的欄位，絕不覆蓋既有數值
merge_env_missing_keys() {
  local example_file="$1"
  local env_file="$2"
  local added=0
  local line=""
  local key=""
  local pending_lines=()

  while IFS= read -r line || [[ -n "${line}" ]]; do
    line="${line%$'\r'}"
    if [[ "${line}" =~ ^[A-Z0-9_]+= ]]; then
      key="${line%%=*}"
      if ! grep -q -E "^${key}=" "${env_file}"; then
        pending_lines+=("${line}")
        added=$((added + 1))
      fi
    fi
  done < "${example_file}"

  if [[ "${added}" -gt 0 ]]; then
    {
      printf '\n# --- Added automatically during upgrade to %s (%s) ---\n' "${APP_VERSION}" "$(date +%Y-%m-%d)"
      for pl in "${pending_lines[@]}"; do
        printf '%s\n' "${pl}"
      done
    } >> "${env_file}"
    chmod 600 "${env_file}"
  fi
  printf '%d' "${added}"
}

validate_admin_path() {
  local p="$1"
  p="${p#"${p%%[![:space:]]*}"}"
  p="${p%"${p##*[![:space:]]}"}"
  if [[ -z "${p}" ]]; then
    return 1
  fi
  if [[ "${p}" != /* ]]; then
    p="/${p}"
  fi
  p="${p%/}"
  local lower
  lower="$(printf '%s' "${p}" | tr '[:upper:]' '[:lower:]')"
  case "${lower}" in
    ""|"/"|"/app"|"/u"|"/api"|"/assets"|"/activity"|"/webhook")
      return 1
      ;;
  esac
  if [[ "${p}" == *".."* || "${p}" =~ [[:space:]\?\#\"\\] ]]; then
    return 1
  fi
  printf '%s' "${p}"
  return 0
}

is_port_443_busy() {
  local info=""
  if command -v ss >/dev/null 2>&1; then
    info="$(ss -tlnp 2>/dev/null | grep -E '[:.]443[[:space:]]' || true)"
  fi
  if [[ -n "${info}" ]] && ! echo "${info}" | grep -qi "docker-proxy\|caddy"; then
    return 0
  fi
  return 1
}

# ======================== 【步驟 1：語言選擇選單】 ========================
select_language() {
  local saved_lang=""
  if [[ -n "${DAUI_CLI_LANG:-}" ]]; then
    saved_lang="${DAUI_CLI_LANG}"
  elif [[ -f "${INSTALL_DIR}/.env" ]]; then
    saved_lang="$(get_env_val "${INSTALL_DIR}/.env" "DAUI_CLI_LANG")"
  fi

  # 若由 da-ui 選單或自舉交接進入，且已有合法語系設定，直接沿用免重複選擇
  if [[ "${DAUI_REEXECED:-0}" == "1" || "${DAUI_AUTO_LANG:-0}" == "1" ]]; then
    case "${saved_lang}" in
      zh-TW|zh-CN|en)
        LANG_CODE="${saved_lang}"
        return 0
        ;;
    esac
  fi

  local default_choice="1"
  case "${saved_lang}" in
    zh-CN) default_choice="2" ;;
    en)    default_choice="3" ;;
    *)     default_choice="1" ;;
  esac

  echo ""
  echo -e "${CYAN}============================================================${NC}"
  echo -e "${BOLD}  ${APP_VERSION} Installer / 安裝與升級精靈 / 安装与升级向导${NC}"
  echo -e "${CYAN}============================================================${NC}"
  echo "  1. 繁體中文 (Traditional Chinese)"
  echo "  2. 简体中文 (Simplified Chinese)"
  echo "  3. English"
  echo ""

  local choice=""
  read_tty "Select Language / 請選擇語言 / 请选择语言 [1-3] (default ${default_choice}): " choice
  if [[ -z "${choice}" ]]; then
    choice="${default_choice}"
  fi
  case "${choice}" in
    2) LANG_CODE="zh-CN" ;;
    3) LANG_CODE="en" ;;
    *) LANG_CODE="zh-TW" ;;
  esac
}

# ======================== 【環境與 Docker 檢查】 ========================
ensure_dependencies() {
  echo -e "\n${BLUE}$(msg step_env_check)${NC}"
  local pkgs=()
  if ! command -v curl >/dev/null 2>&1; then pkgs+=("curl"); fi
  if ! command -v git >/dev/null 2>&1; then pkgs+=("git"); fi
  if ! command -v openssl >/dev/null 2>&1; then pkgs+=("openssl"); fi

  if [[ "${#pkgs[@]}" -gt 0 ]]; then
    if command -v apt-get >/dev/null 2>&1; then
      export DEBIAN_FRONTEND=noninteractive
      apt-get update -qq
      apt-get install -y -qq "${pkgs[@]}" ca-certificates iproute2 >/dev/null
    elif command -v dnf >/dev/null 2>&1; then
      dnf install -y -q "${pkgs[@]}" ca-certificates iproute >/dev/null
    elif command -v yum >/dev/null 2>&1; then
      yum install -y -q "${pkgs[@]}" ca-certificates iproute >/dev/null
    fi
  fi

  if ! command -v docker >/dev/null 2>&1; then
    local ans=""
    read_tty "${YELLOW}$(msg ask_install_docker)${NC}" ans
    if [[ -z "${ans}" || "${ans}" =~ ^[Yy]$ ]]; then
      curl -fsSL https://get.docker.com | sh
      systemctl enable docker >/dev/null 2>&1 || true
      systemctl start docker >/dev/null 2>&1 || true
    else
      echo -e "${RED}[ERROR] $(msg err_no_docker)${NC}"
      exit 1
    fi
  fi

  if ! docker compose version >/dev/null 2>&1; then
    echo -e "${RED}[ERROR] $(msg err_no_compose)${NC}"
    exit 1
  fi
}

# ======================== 【版本解析、最低版本與降級防護】 ========================
extract_semver() {
  local raw="$1"
  if [[ "${raw}" =~ ([0-9]+)\.([0-9]+)\.([0-9]+) ]]; then
    printf '%s.%s.%s' "${BASH_REMATCH[1]}" "${BASH_REMATCH[2]}" "${BASH_REMATCH[3]}"
  fi
}

cmp_semver() {
  local v1="$1"
  local v2="$2"
  local IFS='.'
  local -a a=() b=()
  read -r -a a <<< "${v1}"
  read -r -a b <<< "${v2}"
  local i n1 n2
  for i in 0 1 2; do
    n1=$((10#${a[$i]:-0}))
    n2=$((10#${b[$i]:-0}))
    if [[ "${n1}" -lt "${n2}" ]]; then
      printf '%s' "-1"
      return 0
    elif [[ "${n1}" -gt "${n2}" ]]; then
      printf '%s' "1"
      return 0
    fi
  done
  printf '%s' "0"
}

detect_installed_version() {
  local found=""
  if [[ -f "${INSTALL_DIR}/data/root_config.json" ]]; then
    local line
    line="$(grep -E '"version"' "${INSTALL_DIR}/data/root_config.json" | head -n 1 || true)"
    found="$(extract_semver "${line}")"
  fi
  if [[ -z "${found}" && -f "${INSTALL_DIR}/Dockerfile" ]]; then
    local dline
    dline="$(grep -E '^ARG[[:space:]]+APP_VERSION=' "${INSTALL_DIR}/Dockerfile" | head -n 1 || true)"
    found="$(extract_semver "${dline}")"
  fi
  if [[ -z "${found}" && -f "${INSTALL_DIR}/scripts/install.sh" ]]; then
    local sline
    sline="$(grep -E '^APP_VERSION=' "${INSTALL_DIR}/scripts/install.sh" | head -n 1 || true)"
    found="$(extract_semver "${sline}")"
  fi
  CURRENT_INSTALLED_VER="${found}"
}

validate_target_ref_and_downgrade() {
  detect_installed_version

  if [[ "${REPO_BRANCH}" == "main" || "${REPO_BRANCH}" == "latest" ]]; then
    REPO_BRANCH="main"
    echo -e "  -> ${CYAN}$(msg ver_target_info) main (latest)${NC}"
    return 0
  fi

  # 標準化版本號格式（允許輸入 0.6.1 或 v0.6.1）
  local norm_ref="${REPO_BRANCH#v}"
  if [[ ! "${norm_ref}" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
    echo -e "${RED}[ERROR] $(msg err_ver_fmt)${NC}"
    exit 1
  fi
  TARGET_SEMVER="${norm_ref}"
  REPO_BRANCH="v${norm_ref}"

  # 強制檢查最低允許指定／降級版本（最低 v0.6.1）
  if [[ "$(cmp_semver "${TARGET_SEMVER}" "${MIN_TARGET_VERSION}")" == "-1" ]]; then
    echo -e "${RED}[ERROR] $(msg err_ver_min)${NC}"
    exit 1
  fi

  # 驗證遠端 Tag 是否存在（非 --local 模式）
  if [[ "${USE_LOCAL}" != "true" ]]; then
    local tag_check=""
    tag_check="$(git ls-remote --tags --refs "${REPO_URL}" "refs/tags/${REPO_BRANCH}" 2>/dev/null || true)"
    if [[ -z "${tag_check}" ]]; then
      echo -e "${RED}[ERROR] $(msg err_tag_missing)${NC}"
      exit 1
    fi
  fi

  echo -e "  -> ${CYAN}$(msg ver_target_info) ${REPO_BRANCH}${NC}"

  # 比對本機既有版本：若目標版本低於目前版本，顯示嚴重警告並強制二次確認
  if [[ -n "${CURRENT_INSTALLED_VER}" ]]; then
    local rel
    rel="$(cmp_semver "${TARGET_SEMVER}" "${CURRENT_INSTALLED_VER}")"
    if [[ "${rel}" == "-1" ]]; then
      IS_DOWNGRADE="true"
      echo ""
      echo -e "${RED}======================================================================${NC}"
      echo -e "${RED}${BOLD}  $(msg downgrade_title)${NC}"
      echo -e "${YELLOW}  $(msg downgrade_warn_1)${NC}"
      echo -e "${YELLOW}  $(msg downgrade_warn_2)${NC}"
      echo -e "${RED}======================================================================${NC}"
      local yn=""
      read_tty "${RED}$(msg downgrade_ask)${NC}" yn
      if [[ ! "${yn}" =~ ^[Yy]$ ]]; then
        echo -e "${CYAN}$(msg downgrade_aborted)${NC}"
        exit 0
      fi
    elif [[ "${rel}" == "0" ]]; then
      echo -e "  -> ${YELLOW}$(msg ver_same_info)${NC}"
    fi
  fi
}

# ======================== 【同步原始碼倉庫】 ========================
sync_repository() {
  echo -e "\n${BLUE}$(msg step_fetch_repo)${NC}"
  mkdir -p "${INSTALL_DIR}"

  local cwd_root=""
  if [[ -f "./.env.example" && -f "./Dockerfile" && -f "./docker-compose.yml" ]]; then
    cwd_root="$(pwd -P)"
  fi
  local install_real
  install_real="$(cd "${INSTALL_DIR}" && pwd -P)"

  # 若 INSTALL_DIR 已是 Git 倉庫且未傳入 --local，優先從遠端拉取目標分支或版本 Tag（使用 FETCH_HEAD 同時相容分支與 Tag）
  if [[ "${USE_LOCAL}" != "true" && -d "${INSTALL_DIR}/.git" ]]; then
    git -C "${INSTALL_DIR}" fetch --depth 1 origin "${REPO_BRANCH}"
    git -C "${INSTALL_DIR}" reset --hard FETCH_HEAD
  elif [[ -n "${cwd_root}" && "${cwd_root}" == "${install_real}" ]]; then
    echo -e "  -> ${GREEN}$(msg detected_local_repo)${NC}"
  elif [[ -n "${cwd_root}" ]]; then
    echo -e "  -> ${GREEN}$(msg detected_local_repo)${NC}"
    tar --exclude='.env' --exclude='data' --exclude='uploads' --exclude='portal' \
        --exclude='backups' --exclude='caddy_data' --exclude='caddy_config' \
        -cf - -C "${cwd_root}" . | tar -xf - -C "${INSTALL_DIR}"
  else
    local tmp_clone="/tmp/da-ui-clone.$$"
    rm -rf "${tmp_clone}"
    git clone --depth 1 --branch "${REPO_BRANCH}" "${REPO_URL}" "${tmp_clone}"
    # 僅覆蓋專案檔，不碰觸已存在的 .env 與資料目錄
    tar --exclude='.env' --exclude='data' --exclude='uploads' --exclude='portal' \
        --exclude='backups' --exclude='caddy_data' --exclude='caddy_config' \
        -cf - -C "${tmp_clone}" . | tar -xf - -C "${INSTALL_DIR}"
    rm -rf "${tmp_clone}"
  fi

  if [[ ! -f "${INSTALL_DIR}/.env.example" || ! -f "${INSTALL_DIR}/docker-compose.yml" ]]; then
    echo -e "${RED}[ERROR] $(msg err_source_missing)${NC}"
    exit 1
  fi
}

# ======================== 【步驟 2：自動偵測並配置 .env】 ========================
compose_file_for_mode() {
  local mode="$1"
  if [[ "${mode}" == "proxy" ]]; then
    echo "${INSTALL_DIR}/docker-compose.proxy.yml"
  else
    echo "${INSTALL_DIR}/docker-compose.yml"
  fi
}

configure_env_upgrade() {
  local env_file="${INSTALL_DIR}/.env"
  local example_file="${INSTALL_DIR}/.env.example"
  local prev_mode
  prev_mode="$(get_env_val "${env_file}" "DAUI_PROXY_MODE")"
  if [[ -z "${prev_mode}" ]]; then prev_mode="caddy"; fi
  local cfile
  cfile="$(compose_file_for_mode "${prev_mode}")"

  echo -e "  -> ${CYAN}$(msg detected_old_env)${NC}"
  echo -e "  -> $(msg upgrade_stopping)"

  # 若容器正在運行，先嘗試把 SQLite WAL 刷入主檔再安全停止
  if docker ps --format '{{.Names}}' | grep -qx 'da-ui'; then
    docker exec da-ui sqlite3 /app/data/da_ui.db "PRAGMA wal_checkpoint(TRUNCATE);" >/dev/null 2>&1 || true
    docker compose -f "${cfile}" --env-file "${env_file}" stop da-ui >/dev/null 2>&1 || true
  fi

  # 建立升級前完整快照（僅限宿主機 root 存取，與容器徹底隔離）
  BACKUP_DIR="${INSTALL_DIR}/backups/$(date +%Y%m%d-%H%M%S)"
  mkdir -p "${BACKUP_DIR}"
  chown root:root "${INSTALL_DIR}/backups" "${BACKUP_DIR}"
  chmod 700 "${INSTALL_DIR}/backups" "${BACKUP_DIR}"
  cp -a "${env_file}" "${BACKUP_DIR}/.env"
  if [[ -f "${INSTALL_DIR}/data/da_ui.db" ]]; then
    cp -a "${INSTALL_DIR}/data/da_ui.db" "${BACKUP_DIR}/da_ui.db"
  fi
  if [[ -f "${INSTALL_DIR}/data/root_config.json" ]]; then
    cp -a "${INSTALL_DIR}/data/root_config.json" "${BACKUP_DIR}/root_config.json"
  fi
  if [[ -f "${INSTALL_DIR}/data/master.key" ]]; then
    cp -a "${INSTALL_DIR}/data/master.key" "${BACKUP_DIR}/master.key"
  fi
  echo -e "  -> ${GREEN}$(msg upgrade_backup_ok) ${BACKUP_DIR}${NC}"

  # 僅補齊新版 .env.example 新增的缺少鍵值，絕不覆蓋舊設定
  local added
  added="$(merge_env_missing_keys "${example_file}" "${env_file}")"
  if [[ "${added}" -gt 0 ]]; then
    echo -e "  -> ${GREEN}$(msg upgrade_merge_ok) ${added}）${NC}"
  else
    echo -e "  -> ${GREEN}$(msg upgrade_merge_none)${NC}"
  fi

  # 同步本次選擇的互動選單語系
  set_env_kv "${env_file}" "DAUI_CLI_LANG" "${LANG_CODE}"

  # 安全保護加密主金鑰：若 .env 尚未設定且也沒有舊的 data/master.key 才補產生，絕不覆寫現有金鑰
  local cur_mk
  cur_mk="$(get_env_val "${env_file}" "DAUI_MASTER_KEY")"
  if [[ -z "${cur_mk}" && ! -f "${INSTALL_DIR}/data/master.key" ]]; then
    local new_mk
    new_mk="$(gen_hex 32)"
    set_env_kv "${env_file}" "DAUI_MASTER_KEY" "${new_mk}"
    GENERATED_MASTER_KEY="true"
    echo -e "  -> ${GREEN}$(msg gen_master_ok)${NC}"
  else
    echo -e "  -> ${GREEN}$(msg upgrade_master_kept)${NC}"
  fi
  chmod 600 "${env_file}"
}

configure_env_fresh() {
  local env_file="${INSTALL_DIR}/.env"
  local example_file="${INSTALL_DIR}/.env.example"

  echo -e "  -> ${CYAN}$(msg detected_fresh)${NC}"
  cp "${example_file}" "${env_file}"
  chmod 600 "${env_file}"
  echo -e "  -> ${GREEN}$(msg fresh_copy_ok)${NC}"
  echo ""

  # 1. 反代模式選擇（自動偵測 443 埠）
  local default_proxy_choice="1"
  if is_port_443_busy; then
    echo -e "${YELLOW}  [!] $(msg port443_busy)${NC}"
    default_proxy_choice="2"
  fi
  echo -e "${BOLD}$(msg ask_proxy_title)${NC}"
  echo "$(msg opt_proxy_caddy)"
  echo "$(msg opt_proxy_ext)"
  local proxy_choice=""
  read_tty "$(msg ask_proxy_choice) (default ${default_proxy_choice}): " proxy_choice
  if [[ -z "${proxy_choice}" ]]; then proxy_choice="${default_proxy_choice}"; fi
  local proxy_mode="caddy"
  if [[ "${proxy_choice}" == "2" ]]; then proxy_mode="proxy"; fi

  # 2. 公開網域
  local domain=""
  while true; do
    read_tty "$(msg ask_domain) [da.example.com]: " domain
    if [[ -z "${domain}" ]]; then domain="da.example.com"; fi
    domain="${domain#https://}"
    domain="${domain#http://}"
    domain="${domain%%/*}"
    if [[ "${domain}" =~ ^[A-Za-z0-9.-]+\.[A-Za-z]{2,}$ ]]; then
      break
    fi
    echo -e "${RED}  $(msg err_domain)${NC}"
  done

  # 3. 服務監聽埠號
  local port=""
  while true; do
    read_tty "$(msg ask_port) [20960]: " port
    if [[ -z "${port}" ]]; then port="20960"; fi
    if [[ "${port}" =~ ^[0-9]+$ ]] && [[ "${port}" -ge 1024 && "${port}" -le 65535 ]]; then
      break
    fi
    echo -e "${RED}  $(msg err_port)${NC}"
  done

  # 4. 管理員大後臺隱藏路徑（預設自動隨機生成）
  local admin_path=""
  local rand_path="/da-$(gen_hex 8)"
  while true; do
    read_tty "$(msg ask_admin_path) [${rand_path}]: " admin_path
    if [[ -z "${admin_path}" ]]; then
      admin_path="${rand_path}"
      break
    fi
    local norm_path=""
    if norm_path="$(validate_admin_path "${admin_path}")"; then
      admin_path="${norm_path}"
      break
    fi
    echo -e "${RED}  $(msg err_admin_path)${NC}"
  done

  # 5. 管理員帳號（預設自動隨機生成）
  local admin_user=""
  local rand_user="adm_$(gen_hex 3)"
  while true; do
    read_tty "$(msg ask_admin_user) [${rand_user}]: " admin_user
    if [[ -z "${admin_user}" ]]; then
      admin_user="${rand_user}"
      break
    fi
    if [[ "${admin_user}" =~ ^[a-zA-Z0-9_.-]{3,32}$ ]]; then
      break
    fi
    echo -e "${RED}  $(msg err_admin_user)${NC}"
  done

  # 6. 管理員密碼（預設自動生成 20 碼高強度密碼）
  local admin_pass=""
  local rand_pass
  rand_pass="$(gen_strong_pass 20)"
  while true; do
    read_tty "$(msg ask_admin_pass) [auto]: " admin_pass
    if [[ -z "${admin_pass}" ]]; then
      admin_pass="${rand_pass}"
      break
    fi
    if [[ "${#admin_pass}" -ge 6 ]] && [[ ! "${admin_pass}" =~ [[:space:]\$\'\"\\] ]]; then
      break
    fi
    echo -e "${RED}  $(msg err_admin_pass)${NC}"
  done

  # 7. 預設時區
  local default_tz="Asia/Taipei"
  if [[ "${LANG_CODE}" == "zh-CN" ]]; then default_tz="Asia/Shanghai"; fi
  if [[ "${LANG_CODE}" == "en" ]]; then default_tz="UTC"; fi
  local tz=""
  read_tty "$(msg ask_tz) [${default_tz}]: " tz
  if [[ -z "${tz}" ]]; then tz="${default_tz}"; fi

  # 8. 自動生成 256-bit 隨機加密主金鑰（絕不要求使用者手動輸入）
  local master_key
  master_key="$(gen_hex 32)"
  GENERATED_MASTER_KEY="true"

  # 寫入 .env
  set_env_kv "${env_file}" "DAUI_CLI_LANG" "${LANG_CODE}"
  set_env_kv "${env_file}" "DAUI_PROXY_MODE" "${proxy_mode}"
  set_env_kv "${env_file}" "DAUI_DOMAIN" "${domain}"
  set_env_kv "${env_file}" "DAUI_LISTEN_HOST" "0.0.0.0"
  set_env_kv "${env_file}" "DAUI_LISTEN_PORT" "${port}"
  set_env_kv "${env_file}" "DAUI_BIND_HOST" "127.0.0.1"
  set_env_kv "${env_file}" "DAUI_BIND_PORT" "${port}"
  set_env_kv "${env_file}" "DAUI_ADMIN_PATH" "${admin_path}"
  set_env_kv "${env_file}" "DAUI_ADMIN_USER" "${admin_user}"
  set_env_kv "${env_file}" "DAUI_ADMIN_PASS" "${admin_pass}"
  set_env_kv "${env_file}" "DAUI_FORCE_RESET_ADMIN" "false"
  set_env_kv "${env_file}" "DAUI_MASTER_KEY" "${master_key}"
  set_env_kv "${env_file}" "TZ" "${tz}"
  chmod 600 "${env_file}"

  echo -e "\n  -> ${GREEN}$(msg gen_master_ok)${NC}"
}

configure_env() {
  echo -e "\n${BLUE}$(msg step_cfg_detect)${NC}"
  if [[ -f "${INSTALL_DIR}/.env" ]]; then
    IS_UPGRADE="true"
    configure_env_upgrade
  else
    IS_UPGRADE="false"
    configure_env_fresh
  fi
}

# ======================== 【準備目錄與啟動容器】 ========================
prepare_directories() {
  echo -e "\n${BLUE}$(msg step_dirs)${NC}"
  mkdir -p \
    "${INSTALL_DIR}/data" \
    "${INSTALL_DIR}/uploads" \
    "${INSTALL_DIR}/portal" \
    "${INSTALL_DIR}/backups" \
    "${INSTALL_DIR}/caddy_data" \
    "${INSTALL_DIR}/caddy_config"
  # 對應 Dockerfile 內非 root 容器用戶 UID/GID 10001（backups 維持 root:root 700，確保 .env 備份與容器隔離）
  chown -R 10001:10001 \
    "${INSTALL_DIR}/data" \
    "${INSTALL_DIR}/uploads" \
    "${INSTALL_DIR}/portal"
  chmod 750 "${INSTALL_DIR}/data"
  chown root:root "${INSTALL_DIR}/backups"
  chmod 700 "${INSTALL_DIR}/backups"
}

resolve_target_image() {
  if [[ "${REPO_BRANCH}" == "main" || "${REPO_BRANCH}" == "latest" ]]; then
    printf '%s:latest' "${GHCR_IMAGE_REPO}"
  else
    printf '%s:%s' "${GHCR_IMAGE_REPO}" "${REPO_BRANCH}"
  fi
}

start_containers() {
  echo -e "\n${BLUE}$(msg step_compose)${NC}"
  local env_file="${INSTALL_DIR}/.env"
  local proxy_mode
  proxy_mode="$(get_env_val "${env_file}" "DAUI_PROXY_MODE")"
  if [[ -z "${proxy_mode}" ]]; then proxy_mode="caddy"; fi
  local cfile
  cfile="$(compose_file_for_mode "${proxy_mode}")"
  local target_image
  target_image="$(resolve_target_image)"
  set_env_kv "${env_file}" "DAUI_IMAGE" "${target_image}"

  if [[ "${USE_LOCAL}" != "true" && "${FORCE_BUILD}" != "true" ]]; then
    echo -e "  -> ${CYAN}$(msg pulling_image) (${target_image})${NC}"
    if (cd "${INSTALL_DIR}" && docker compose -f "${cfile}" --env-file "${env_file}" pull da-ui); then
      echo -e "  -> ${GREEN}$(msg pull_ok)${NC}"
      (
        cd "${INSTALL_DIR}"
        docker compose -f "${cfile}" --env-file "${env_file}" up -d --no-build
      )
      return 0
    fi
    echo -e "  -> ${YELLOW}$(msg pull_fallback_build)${NC}"
  fi

  echo -e "  -> ${CYAN}$(msg building_wait)${NC}"
  (
    cd "${INSTALL_DIR}"
    docker compose -f "${cfile}" --env-file "${env_file}" up -d --build
  )
}

# ======================== 【註冊 da-ui 全域管理指令】 ========================
install_cli_command() {
  echo -e "\n${BLUE}$(msg step_cli)${NC}"
  local cli_bin="/usr/local/bin/da-ui"

  cat << EOF > "${cli_bin}"
#!/usr/bin/env bash
set -euo pipefail
INSTALL_DIR="${INSTALL_DIR}"
ENV_FILE="\${INSTALL_DIR}/.env"

# 若專案內已包含完整 da-ui-ctl.sh 則優先轉交執行
if [[ -x "\${INSTALL_DIR}/scripts/da-ui-ctl.sh" ]]; then
  exec "\${INSTALL_DIR}/scripts/da-ui-ctl.sh" "\$@"
fi

get_kv() {
  local line
  line="\$(grep -E "^\$1=" "\${ENV_FILE}" 2>/dev/null | tail -n 1 || true)"
  line="\${line%\$'\\r'}"
  printf '%s' "\${line#*=}"
}

LANG_CODE="\$(get_kv DAUI_CLI_LANG)"
PROXY_MODE="\$(get_kv DAUI_PROXY_MODE)"
CFILE="\${INSTALL_DIR}/docker-compose.yml"
if [[ "\${PROXY_MODE}" == "proxy" ]]; then
  CFILE="\${INSTALL_DIR}/docker-compose.proxy.yml"
fi

run_compose() {
  (cd "\${INSTALL_DIR}" && docker compose -f "\${CFILE}" --env-file "\${ENV_FILE}" "\$@")
}

while true; do
  echo ""
  case "\${LANG_CODE}" in
    zh-CN)
      echo "================ DA-UI 管理菜单 ================"
      echo "  1. 查看容器状态"
      echo "  2. 查看实时日志 (Ctrl+C 退出)"
      echo "  3. 重启服务"
      echo "  4. 查看登录入口与 .env 关键信息"
      echo "  5. 执行无损在线更新"
      echo "  0. 退出"
      printf "请选择 [0-5]: "
      ;;
    en)
      echo "================ DA-UI Management Menu ================"
      echo "  1. Show container status"
      echo "  2. Follow live logs (Ctrl+C to exit)"
      echo "  3. Restart service"
      echo "  4. Show panel URLs & key settings"
      echo "  5. Run safe in-place upgrade"
      echo "  0. Exit"
      printf "Select [0-5]: "
      ;;
    *)
      echo "================ DA-UI 管理選單 ================"
      echo "  1. 檢視容器狀態"
      echo "  2. 檢視即時日誌 (Ctrl+C 離開)"
      echo "  3. 重啟服務"
      echo "  4. 檢視登入網址與 .env 關鍵資訊"
      echo "  5. 執行無損線上更新"
      echo "  0. 離開"
      printf "請選擇 [0-5]: "
      ;;
  esac
  IFS= read -r opt < /dev/tty || break
  case "\${opt}" in
    1) run_compose ps ;;
    2) run_compose logs -f --tail=100 da-ui || true ;;
    3) run_compose restart ;;
    4)
      echo "Domain    : https://\$(get_kv DAUI_DOMAIN)"
      echo "Admin URL : https://\$(get_kv DAUI_DOMAIN)\$(get_kv DAUI_ADMIN_PATH)"
      echo "Admin User: \$(get_kv DAUI_ADMIN_USER)"
      echo "Proxy Mode: \${PROXY_MODE:-caddy}"
      ;;
    5) bash "\${INSTALL_DIR}/scripts/install.sh" ;;
    0) break ;;
  esac
done
EOF
  chmod +x "${cli_bin}"
  if [[ -f "${INSTALL_DIR}/scripts/da-ui-ctl.sh" ]]; then
    chmod +x "${INSTALL_DIR}/scripts/da-ui-ctl.sh"
  fi
}

wait_for_health() {
  echo -e "  -> $(msg health_wait)"
  local ok="false"
  local i=0
  for i in $(seq 1 20); do
    local status
    status="$(docker inspect --format='{{if .State.Health}}{{.State.Health.Status}}{{else}}{{.State.Status}}{{end}}' da-ui 2>/dev/null || echo "starting")"
    if [[ "${status}" == "healthy" ]]; then
      ok="true"
      break
    fi
    sleep 2
  done

  if [[ "${ok}" == "true" ]]; then
    echo -e "  -> ${GREEN}$(msg health_ok)${NC}"
  else
    echo -e "  -> ${YELLOW}$(msg health_warn)${NC}"
  fi
}

# ======================== 【輸出部署摘要】 ========================
print_summary() {
  local env_file="${INSTALL_DIR}/.env"
  local domain port bind_host bind_port proxy_mode admin_path admin_user admin_pass
  domain="$(get_env_val "${env_file}" "DAUI_DOMAIN")"
  port="$(get_env_val "${env_file}" "DAUI_LISTEN_PORT")"
  bind_host="$(get_env_val "${env_file}" "DAUI_BIND_HOST")"
  bind_port="$(get_env_val "${env_file}" "DAUI_BIND_PORT")"
  proxy_mode="$(get_env_val "${env_file}" "DAUI_PROXY_MODE")"
  admin_path="$(get_env_val "${env_file}" "DAUI_ADMIN_PATH")"
  if [[ -f "${INSTALL_DIR}/data/root_config.json" ]]; then
    local cfg_path
    cfg_path="$(grep -E '"admin_path"' "${INSTALL_DIR}/data/root_config.json" | head -n 1 | sed -E 's/.*"admin_path"[[:space:]]*:[[:space:]]*"([^"]+)".*/\1/' || true)"
    if [[ -n "${cfg_path}" ]]; then
      admin_path="${cfg_path}"
    fi
  fi
  admin_user="$(get_env_val "${env_file}" "DAUI_ADMIN_USER")"
  admin_pass="$(get_env_val "${env_file}" "DAUI_ADMIN_PASS")"

  echo ""
  echo -e "${GREEN}======================================================================${NC}"
  echo -e "${BOLD}  ${APP_VERSION} $(msg summary_title)${NC}"
  echo -e "${GREEN}======================================================================${NC}"
  echo "  $(msg summary_mode)      : ${proxy_mode:-caddy}"
  echo "  $(msg summary_admin_url)  : https://${domain}${admin_path}"
  echo "  $(msg summary_admin_user) : ${admin_user}"
  if [[ "${IS_UPGRADE}" == "true" ]]; then
    echo "  $(msg summary_admin_pass) : $(msg summary_upgrade_pass)"
  else
    echo "  $(msg summary_admin_pass) : ${admin_pass}"
  fi
  echo ""
  echo -e "${CYAN}  $(msg summary_discord_sec)${NC}"
  echo "  $(msg summary_portal)     : https://${domain}/"
  echo "  $(msg summary_entry)      : https://${domain}/app"
  echo "  $(msg summary_redirect)   : https://${domain}/app/callback"
  echo "  $(msg summary_rule_b)     : /  ->  ${domain}/activity"
  echo ""
  if [[ "${proxy_mode}" == "proxy" ]]; then
    echo -e "${YELLOW}  $(msg summary_proxy_tip) http://${bind_host:-127.0.0.1}:${bind_port:-${port}}${NC}"
  fi
  if [[ -n "${BACKUP_DIR}" ]]; then
    echo "  $(msg upgrade_backup_ok) ${BACKUP_DIR}"
  fi
  echo -e "${YELLOW}  $(msg summary_key_warn)${NC}"
  echo -e "  $(msg summary_repo)      : ${GITHUB_URL}"
  echo -e "  $(msg summary_cli_tip) ${BOLD}da-ui${NC}"
  echo -e "${GREEN}======================================================================${NC}"
}

# 同步新版本原始碼後，若目標版本的 install.sh 支援自舉交接，立即 exec 切換至新版腳本繼續執行後續步驟
handoff_to_synced_installer() {
  if [[ "${DAUI_REEXECED:-0}" == "1" || "${USE_LOCAL}" == "true" ]]; then
    return 0
  fi
  local synced_script="${INSTALL_DIR}/scripts/install.sh"
  if [[ ! -f "${synced_script}" ]]; then
    return 0
  fi
  if ! grep -q 'DAUI_REEXECED' "${synced_script}" 2>/dev/null; then
    return 0
  fi
  local reexec_args=()
  if [[ "${FORCE_BUILD}" == "true" ]]; then
    reexec_args+=("--build")
  fi
  reexec_args+=("${REPO_BRANCH}")
  exec env \
    DAUI_REEXECED=1 \
    DAUI_AUTO_LANG=1 \
    DAUI_CLI_LANG="${LANG_CODE}" \
    DAUI_INSTALL_DIR="${INSTALL_DIR}" \
    DAUI_REPO_URL="${REPO_URL}" \
    bash "${synced_script}" "${reexec_args[@]}"
}

# ======================== 【主流程入口】 ========================
main() {
  local arg=""
  for arg in "$@"; do
    case "${arg}" in
      --local) USE_LOCAL="true" ;;
      --build) FORCE_BUILD="true" ;;
      -*) ;;
      *)
        if [[ -n "${arg}" ]]; then
          REPO_BRANCH="${arg}"
        fi
        ;;
    esac
  done

  if [[ "$(id -u)" -ne 0 ]]; then
    echo -e "${RED}[ERROR] $(msg err_root)${NC}"
    exit 1
  fi

  # 第一步：語言選擇選單（由 da-ui 或自舉交接進入時自動沿用既定語系）
  select_language

  # 首次行程執行依賴檢查、版本／降級校驗與原始碼同步，完成後立即交棒給磁碟上的新版腳本
  if [[ "${DAUI_REEXECED:-0}" != "1" ]]; then
    ensure_dependencies
    validate_target_ref_and_downgrade
    sync_repository
    handoff_to_synced_installer
  fi

  # 第二步：自動偵測舊 .env（全新互動生成 vs. 升級保留補鍵）
  configure_env

  # 準備目錄、啟動 Docker 容器並安裝 da-ui 指令
  prepare_directories
  start_containers
  install_cli_command
  wait_for_health

  # 輸出完整摘要
  print_summary
}

main "$@"

