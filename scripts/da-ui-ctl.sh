#!/usr/bin/env bash
# SPDX-License-Identifier: AGPL-3.0-or-later
# Copyright (C) 2026 DA-UI Contributors
#
# DA-UI v0.7.0 (2026-12-07) 互動式終端管理選單（支援繁體中文 / 简体中文 / English）

set -euo pipefail

APP_VERSION="DA-UI 0.7.0 (2026-12-07)"
GITHUB_URL="https://github.com/sudo-brew-tea/DA-UI"
INSTALL_DIR="${DAUI_INSTALL_DIR:-/opt/da-ui}"
ENV_FILE="${INSTALL_DIR}/.env"

RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
BLUE='\033[0;34m'
CYAN='\033[0;36m'
BOLD='\033[1m'
NC='\033[0m'

# ======================== 【底層讀寫與工具函式】 ========================
get_env_val() {
  local key="$1"
  local line=""
  if [[ ! -f "${ENV_FILE}" ]]; then
    return 0
  fi
  line="$(grep -E "^${key}=" "${ENV_FILE}" | tail -n 1 || true)"
  line="${line%$'\r'}"
  printf '%s' "${line#*=}"
}

set_env_kv() {
  local key="$1"
  local val="$2"
  local tmp="${ENV_FILE}.tmp.$$"
  local found="false"
  local line=""

  : > "${tmp}"
  if [[ -f "${ENV_FILE}" ]]; then
    while IFS= read -r line || [[ -n "${line}" ]]; do
      line="${line%$'\r'}"
      if [[ "${line}" == "${key}="* ]]; then
        printf '%s=%s\n' "${key}" "${val}" >> "${tmp}"
        found="true"
      else
        printf '%s\n' "${line}" >> "${tmp}"
      fi
    done < "${ENV_FILE}"
  fi
  if [[ "${found}" != "true" ]]; then
    printf '%s=%s\n' "${key}" "${val}" >> "${tmp}"
  fi
  chmod 600 "${tmp}"
  mv -f "${tmp}" "${ENV_FILE}"
}

read_tty() {
  local prompt="$1"
  local out_var="$2"
  local val=""
  printf "%b" "${prompt}" > /dev/tty
  IFS= read -r val < /dev/tty || true
  val="${val%$'\r'}"
  printf -v "${out_var}" '%s' "${val}"
}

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

get_effective_admin_path() {
  local apath
  apath="$(get_env_val "DAUI_ADMIN_PATH")"
  if [[ -f "${INSTALL_DIR}/data/root_config.json" ]]; then
    local cfg_path
    cfg_path="$(grep -E '"admin_path"' "${INSTALL_DIR}/data/root_config.json" | head -n 1 | sed -E 's/.*"admin_path"[[:space:]]*:[[:space:]]*"([^"]+)".*/\1/' || true)"
    if [[ -n "${cfg_path}" ]]; then
      apath="${cfg_path}"
    fi
  fi
  printf '%s' "${apath}"
}

update_root_config_admin_path() {
  local cfg_file="${INSTALL_DIR}/data/root_config.json"
  local new_val="$1"
  if [[ ! -f "${cfg_file}" ]]; then
    return 0
  fi
  local tmp="${cfg_file}.tmp.$$"
  local line=""
  local updated="false"
  : > "${tmp}"
  while IFS= read -r line || [[ -n "${line}" ]]; do
    line="${line%$'\r'}"
    if [[ "${updated}" != "true" && "${line}" =~ ^([[:space:]]*\"admin_path\"[[:space:]]*:[[:space:]]*)\"[^\"]*\"(,?[[:space:]]*)$ ]]; then
      printf '%s"%s"%s\n' "${BASH_REMATCH[1]}" "${new_val}" "${BASH_REMATCH[2]}" >> "${tmp}"
      updated="true"
    else
      printf '%s\n' "${line}" >> "${tmp}"
    fi
  done < "${cfg_file}"
  chmod 600 "${tmp}"
  chown 10001:10001 "${tmp}"
  mv -f "${tmp}" "${cfg_file}"
  chmod 600 "${cfg_file}"
  chown 10001:10001 "${cfg_file}"
}

compose_file() {
  local mode
  mode="$(get_env_val "DAUI_PROXY_MODE")"
  if [[ "${mode}" == "proxy" ]]; then
    echo "${INSTALL_DIR}/docker-compose.proxy.yml"
  else
    echo "${INSTALL_DIR}/docker-compose.yml"
  fi
}

run_compose() {
  local cfile
  cfile="$(compose_file)"
  (cd "${INSTALL_DIR}" && docker compose -f "${cfile}" --env-file "${ENV_FILE}" "$@")
}

wait_healthy() {
  local i=0
  for i in $(seq 1 20); do
    local st
    st="$(docker inspect --format='{{if .State.Health}}{{.State.Health.Status}}{{else}}{{.State.Status}}{{end}}' da-ui 2>/dev/null || echo "starting")"
    if [[ "${st}" == "healthy" ]]; then
      return 0
    fi
    sleep 1
  done
  return 1
}

LANG_CODE="$(get_env_val "DAUI_CLI_LANG")"
if [[ -z "${LANG_CODE}" ]]; then
  LANG_CODE="zh-TW"
fi

# ======================== 【三語文案】 ========================
t() {
  local key="$1"
  case "${LANG_CODE}" in
    zh-CN)
      case "${key}" in
        err_root) echo "请使用 root 权限运行 da-ui 管理命令（sudo da-ui）。" ;;
        err_env) echo "找不到配置文件 ${ENV_FILE}，请先运行安装脚本。" ;;
        title) echo "DA-UI 终端管理菜单 (${APP_VERSION})" ;;
        m1) echo "1. 查看容器状态与健康检查" ;;
        m2) echo "2. 查看实时运行日志 (Ctrl+C 退出)" ;;
        m3) echo "3. 启动 / 重启 / 停止服务" ;;
        m4) echo "4. 查看大后台网址与关键配置" ;;
        m5) echo "5. 修改大后台隐藏路径与监听端口" ;;
        m6) echo "6. 紧急重置管理员密码并关闭 2FA" ;;
        m7) echo "7. 创建 SQLite 在线热备份快照" ;;
        m8) echo "8. 从历史快照安全还原数据" ;;
        m9) echo "9. 在线更新 / 切换指定版本（最低 v0.6.1）" ;;
        m10) echo "10. 切换管理菜单语言 (繁/简/EN)" ;;
        m11) echo "11. 完整卸载 DA-UI" ;;
        m0) echo "0. 退出" ;;
        choose) echo "请输入选项 [0-11]: " ;;
        done_ok) echo "操作已完成。" ;;
        ask_svc) echo "请选择操作：1) 启动  2) 重启  3) 停止  [1-3]: " ;;
        ask_new_path) echo "输入新的大后台路径（留空保持不变）" ;;
        ask_new_port) echo "输入新的监听端口 1024-65535（留空保持不变）" ;;
        err_path) echo "路径不合法或为系统保留路径。" ;;
        err_port) echo "端口必须为 1024-65535 的数字。" ;;
        ask_reset_confirm) echo "此操作将强制重置管理员密码、撤销所有已登录会话并关闭 2FA，确定继续？[y/N]: " ;;
        ask_reset_pass) echo "输入新的管理员密码（至少 6 位，留空自动生成高强度随机密码）: " ;;
        err_pass) echo "密码至少 6 位且不可包含空格、引号或 $。" ;;
        reset_applying) echo "正在应用密码重置并刷新容器环境变量..." ;;
        reset_done) echo "管理员密码已重置且 2FA 已关闭！请立即保存以下新凭据：" ;;
        bak_done) echo "安全热备份已保存至（仅 root 可读）：" ;;
        no_bak) echo "目前 ${INSTALL_DIR}/backups/ 下没有任何可还原的快照。" ;;
        ask_bak_idx) echo "请输入要还原的快照编号（0 取消）: " ;;
        ask_restore_confirm) echo "还原将停止容器并覆盖当前数据库与配置，确定继续？[y/N]: " ;;
        restore_done) echo "快照还原完成，服务已恢复运行。" ;;
        ask_uninstall) echo "确定要卸载 DA-UI 容器与全局命令？[y/N]: " ;;
        ask_purge) echo "是否一并删除持久化数据（数据库、图库、配置与备份）？[y/N]: " ;;
        uninstall_done) echo "DA-UI 已完成卸载。" ;;
        ask_upgrade_ver) echo "请输入目标版本号（如 v0.6.1，留空直接更新至最新 main）: " ;;
        press_enter) echo "按 Enter 返回主菜单..." ;;
        *) echo "${key}" ;;
      esac
      ;;
    en)
      case "${key}" in
        err_root) echo "Please run da-ui as root (sudo da-ui)." ;;
        err_env) echo "Config file not found at ${ENV_FILE}. Please run install.sh first." ;;
        title) echo "DA-UI Management Console (${APP_VERSION})" ;;
        m1) echo "1. Show container status & health" ;;
        m2) echo "2. Follow live logs (Ctrl+C to exit)" ;;
        m3) echo "3. Start / Restart / Stop service" ;;
        m4) echo "4. Show panel URLs & key settings" ;;
        m5) echo "5. Change Admin Panel path & port" ;;
        m6) echo "6. Emergency reset Admin password & disable 2FA" ;;
        m7) echo "7. Create online SQLite hot backup snapshot" ;;
        m8) echo "8. Safely restore from backup snapshot" ;;
        m9) echo "9. Upgrade / Switch version (min v0.6.1)" ;;
        m10) echo "10. Switch CLI menu language (繁/简/EN)" ;;
        m11) echo "11. Uninstall DA-UI" ;;
        m0) echo "0. Exit" ;;
        choose) echo "Select an option [0-11]: " ;;
        done_ok) echo "Operation completed." ;;
        ask_svc) echo "Action: 1) Start  2) Restart  3) Stop  [1-3]: " ;;
        ask_new_path) echo "Enter new hidden Admin path (leave blank to keep)" ;;
        ask_new_port) echo "Enter new listening port 1024-65535 (leave blank to keep)" ;;
        err_path) echo "Invalid or reserved admin path." ;;
        err_port) echo "Port must be between 1024 and 65535." ;;
        ask_reset_confirm) echo "This will reset the Admin password, revoke all active sessions, and disable 2FA. Continue? [y/N]: " ;;
        ask_reset_pass) echo "Enter new Admin password (min 6 chars, press Enter to auto-generate): " ;;
        err_pass) echo "Password must be >= 6 chars with no spaces, quotes, or $." ;;
        reset_applying) echo "Applying emergency reset and clearing reset flag..." ;;
        reset_done) echo "Admin password reset and 2FA disabled! Save the new credentials:" ;;
        bak_done) echo "Hot backup snapshot saved (root-only 0700):" ;;
        no_bak) echo "No backup snapshots found in ${INSTALL_DIR}/backups/." ;;
        ask_bak_idx) echo "Enter snapshot number to restore (0 to cancel): " ;;
        ask_restore_confirm) echo "Restoring will stop DA-UI and overwrite current DB & configs. Continue? [y/N]: " ;;
        restore_done) echo "Snapshot restored and DA-UI restarted." ;;
        ask_uninstall) echo "Uninstall DA-UI containers and global command? [y/N]: " ;;
        ask_purge) echo "Also permanently delete persistent data (DB, uploads, .env, backups)? [y/N]: " ;;
        uninstall_done) echo "DA-UI has been uninstalled." ;;
        ask_upgrade_ver) echo "Enter target version tag (e.g. v0.6.1, press Enter for latest main): " ;;
        press_enter) echo "Press Enter to return to menu..." ;;
        *) echo "${key}" ;;
      esac
      ;;
    *)
      case "${key}" in
        err_root) echo "請使用 root 權限執行 da-ui 管理指令（sudo da-ui）。" ;;
        err_env) echo "找不到設定檔 ${ENV_FILE}，請先執行安裝腳本。" ;;
        title) echo "DA-UI 終端機管理選單 (${APP_VERSION})" ;;
        m1) echo "1. 檢視容器狀態與健康度" ;;
        m2) echo "2. 檢視即時運作日誌 (Ctrl+C 離開)" ;;
        m3) echo "3. 啟動 / 重啟 / 停止服務" ;;
        m4) echo "4. 檢視大後臺網址與關鍵設定" ;;
        m5) echo "5. 修改大後臺隱藏路徑與監聽埠號" ;;
        m6) echo "6. 緊急重置管理員密碼並關閉 2FA" ;;
        m7) echo "7. 建立 SQLite 線上熱備份快照" ;;
        m8) echo "8. 從歷史快照安全還原資料" ;;
        m9) echo "9. 線上更新 / 切換指定版本（最低 v0.6.1）" ;;
        m10) echo "10. 切換管理選單語言 (繁/简/EN)" ;;
        m11) echo "11. 完整卸載 DA-UI" ;;
        m0) echo "0. 離開" ;;
        choose) echo "請輸入選項 [0-11]: " ;;
        done_ok) echo "操作已完成。" ;;
        ask_svc) echo "請選擇動作：1) 啟動  2) 重啟  3) 停止  [1-3]: " ;;
        ask_new_path) echo "輸入新的大後臺路徑（留空維持不變）" ;;
        ask_new_port) echo "輸入新的監聽埠號 1024-65535（留空維持不變）" ;;
        err_path) echo "路徑格式無效或為系統保留路徑。" ;;
        err_port) echo "埠號必須是 1024 至 65535 之間的數字。" ;;
        ask_reset_confirm) echo "此動作將強制重置管理員密碼、作廢所有舊 Session 並關閉 2FA，確定繼續？[y/N]: " ;;
        ask_reset_pass) echo "輸入新的管理員密碼（至少 6 碼，直接按 Enter 自動產生高強度隨機密碼）: " ;;
        err_pass) echo "密碼至少 6 碼，且不可包含空格、引號或 $。" ;;
        reset_applying) echo "正在套用緊急密碼重置並清除重置旗標..." ;;
        reset_done) echo "管理員密碼已重置且 2FA 已關閉！請立即保存新憑證：" ;;
        bak_done) echo "安全熱備份快照已保存（僅 root 可讀）：" ;;
        no_bak) echo "目前 ${INSTALL_DIR}/backups/ 目錄下沒有可還原的快照。" ;;
        ask_bak_idx) echo "請輸入欲還原的快照編號（0 取消）: " ;;
        ask_restore_confirm) echo "還原將先停止容器並覆蓋目前資料庫與設定檔，確定繼續？[y/N]: " ;;
        restore_done) echo "快照還原完成，服務已重新啟動。" ;;
        ask_uninstall) echo "確定要卸載 DA-UI 容器與全域指令？[y/N]: " ;;
        ask_purge) echo "是否一併永久刪除持久化資料（資料庫、圖庫、設定檔與備份）？[y/N]: " ;;
        uninstall_done) echo "DA-UI 已完成卸載。" ;;
        ask_upgrade_ver) echo "請輸入目標版本號（如 v0.6.1，直接按 Enter 更新至最新 main）: " ;;
        press_enter) echo "按 Enter 返回主選單..." ;;
        *) echo "${key}" ;;
      esac
      ;;
  esac
}

# ======================== 【各項管理動作】 ========================
action_status() {
  echo ""
  run_compose ps
  echo ""
  local health
  health="$(docker inspect --format='{{if .State.Health}}{{.State.Health.Status}}{{else}}{{.State.Status}}{{end}}' da-ui 2>/dev/null || echo "stopped")"
  echo -e "  DA-UI Health : ${CYAN}${health}${NC}"
  local port
  port="$(get_env_val "DAUI_LISTEN_PORT")"
  if docker ps --format '{{.Names}}' | grep -qx 'da-ui'; then
    echo -n "  API /health  : "
    docker exec da-ui curl -fsS "http://127.0.0.1:${port:-20960}/api/health" 2>/dev/null || echo "unreachable"
    echo ""
  fi
}

action_logs() {
  run_compose logs -f --tail=120 da-ui || true
}

action_service_ctrl() {
  local sub=""
  read_tty "$(t ask_svc)" sub
  case "${sub}" in
    1) run_compose up -d ;;
    2) run_compose restart ;;
    3) run_compose stop ;;
    *) return 0 ;;
  esac
  echo -e "${GREEN}$(t done_ok)${NC}"
}

action_show_info() {
  local domain port bind_host bind_port mode apath auser
  domain="$(get_env_val "DAUI_DOMAIN")"
  port="$(get_env_val "DAUI_LISTEN_PORT")"
  bind_host="$(get_env_val "DAUI_BIND_HOST")"
  bind_port="$(get_env_val "DAUI_BIND_PORT")"
  mode="$(get_env_val "DAUI_PROXY_MODE")"
  apath="$(get_effective_admin_path)"
  auser="$(get_env_val "DAUI_ADMIN_USER")"

  echo ""
  echo -e "${CYAN}==============================================================${NC}"
  echo "  Version          : ${APP_VERSION}"
  echo "  GitHub Repo      : ${GITHUB_URL}"
  echo "  Install Dir      : ${INSTALL_DIR}"
  echo "  Proxy Mode       : ${mode:-caddy}"
  echo "  Domain           : https://${domain}"
  echo "  Listen Port      : ${port:-20960}"
  if [[ "${mode}" == "proxy" ]]; then
    echo "  Local Bind       : http://${bind_host:-127.0.0.1}:${bind_port:-${port:-20960}}"
  fi
  echo "  Admin Panel URL  : https://${domain}${apath}"
  echo "  Init Admin User  : ${auser}"
  echo "  Rule A Entry     : https://${domain}/app"
  echo "  Rule A Redirect  : https://${domain}/app/callback"
  echo "  Rule B Mapping   : / -> ${domain}/activity"
  echo -e "${CYAN}==============================================================${NC}"
}

action_change_path_port() {
  local cur_path cur_port new_path new_port changed="false"
  cur_path="$(get_effective_admin_path)"
  cur_port="$(get_env_val "DAUI_LISTEN_PORT")"

  read_tty "$(t ask_new_path) [${cur_path}]: " new_path
  if [[ -n "${new_path}" ]]; then
    local norm=""
    if norm="$(validate_admin_path "${new_path}")"; then
      set_env_kv "DAUI_ADMIN_PATH" "${norm}"
      update_root_config_admin_path "${norm}"
      changed="true"
    else
      echo -e "${RED}$(t err_path)${NC}"
      return 1
    fi
  fi

  read_tty "$(t ask_new_port) [${cur_port}]: " new_port
  if [[ -n "${new_port}" ]]; then
    if [[ "${new_port}" =~ ^[0-9]+$ ]] && [[ "${new_port}" -ge 1024 && "${new_port}" -le 65535 ]]; then
      set_env_kv "DAUI_LISTEN_PORT" "${new_port}"
      set_env_kv "DAUI_BIND_PORT" "${new_port}"
      changed="true"
    else
      echo -e "${RED}$(t err_port)${NC}"
      return 1
    fi
  fi

  if [[ "${changed}" == "true" ]]; then
    run_compose up -d --force-recreate
    wait_healthy || true
    echo -e "${GREEN}$(t done_ok)${NC}"
    action_show_info
  fi
}

action_emergency_reset() {
  local yn=""
  read_tty "${YELLOW}$(t ask_reset_confirm)${NC}" yn
  if [[ ! "${yn}" =~ ^[Yy]$ ]]; then
    return 0
  fi

  local new_pass=""
  read_tty "$(t ask_reset_pass)" new_pass
  if [[ -z "${new_pass}" ]]; then
    new_pass="$(gen_strong_pass 20)"
  elif [[ "${#new_pass}" -lt 6 ]] || [[ "${new_pass}" =~ [[:space:]\$\'\"\\] ]]; then
    echo -e "${RED}$(t err_pass)${NC}"
    return 1
  fi

  echo -e "${CYAN}$(t reset_applying)${NC}"
  set_env_kv "DAUI_ADMIN_PASS" "${new_pass}"
  set_env_kv "DAUI_FORCE_RESET_ADMIN" "true"
  run_compose up -d --force-recreate da-ui
  wait_healthy || sleep 3

  # 立即將重置旗標歸位為 false 並重建容器，確保日後 restart 不會重複清空 2FA/密碼
  set_env_kv "DAUI_FORCE_RESET_ADMIN" "false"
  run_compose up -d --force-recreate da-ui
  wait_healthy || true

  local domain apath auser
  domain="$(get_env_val "DAUI_DOMAIN")"
  apath="$(get_effective_admin_path)"
  auser="$(get_env_val "DAUI_ADMIN_USER")"
  echo ""
  echo -e "${GREEN}$(t reset_done)${NC}"
  echo "  Admin URL  : https://${domain}${apath}"
  echo "  Admin User : ${auser}"
  echo "  New Pass   : ${new_pass}"
}

action_backup() {
  local snap_dir="${INSTALL_DIR}/backups/manual-$(date +%Y%m%d-%H%M%S)"
  mkdir -p "${snap_dir}"
  chown root:root "${INSTALL_DIR}/backups" "${snap_dir}"
  chmod 700 "${INSTALL_DIR}/backups" "${snap_dir}"

  if docker ps --format '{{.Names}}' | grep -qx 'da-ui'; then
    docker exec da-ui rm -f /tmp/daui_snap.db >/dev/null 2>&1 || true
    docker exec da-ui sqlite3 /app/data/da_ui.db "VACUUM INTO '/tmp/daui_snap.db';"
    docker cp da-ui:/tmp/daui_snap.db "${snap_dir}/da_ui.db"
    docker exec da-ui rm -f /tmp/daui_snap.db >/dev/null 2>&1 || true
  elif [[ -f "${INSTALL_DIR}/data/da_ui.db" ]]; then
    cp -a "${INSTALL_DIR}/data/da_ui.db" "${snap_dir}/da_ui.db"
  fi

  if [[ -f "${ENV_FILE}" ]]; then cp -a "${ENV_FILE}" "${snap_dir}/.env"; fi
  if [[ -f "${INSTALL_DIR}/data/root_config.json" ]]; then cp -a "${INSTALL_DIR}/data/root_config.json" "${snap_dir}/root_config.json"; fi
  if [[ -f "${INSTALL_DIR}/data/master.key" ]]; then cp -a "${INSTALL_DIR}/data/master.key" "${snap_dir}/master.key"; fi
  if [[ -f "${INSTALL_DIR}/portal/index.html" ]]; then cp -a "${INSTALL_DIR}/portal/index.html" "${snap_dir}/portal_index.html"; fi

  chmod 600 "${snap_dir}"/* 2>/dev/null || true
  echo -e "${GREEN}$(t bak_done) ${snap_dir}${NC}"
}

action_restore() {
  local dirs=()
  local d=""
  if [[ -d "${INSTALL_DIR}/backups" ]]; then
    while IFS= read -r d; do
      if [[ -n "${d}" ]]; then dirs+=("${d}"); fi
    done < <(find "${INSTALL_DIR}/backups" -mindepth 1 -maxdepth 1 -type d | sort -r)
  fi

  if [[ "${#dirs[@]}" -eq 0 ]]; then
    echo -e "${YELLOW}$(t no_bak)${NC}"
    return 0
  fi

  echo ""
  local idx=1
  for d in "${dirs[@]}"; do
    echo "  ${idx}. $(basename "${d}")"
    idx=$((idx + 1))
  done

  local pick=""
  read_tty "$(t ask_bak_idx)" pick
  if [[ -z "${pick}" || "${pick}" == "0" ]]; then
    return 0
  fi
  if ! [[ "${pick}" =~ ^[0-9]+$ ]] || [[ "${pick}" -lt 1 || "${pick}" -gt "${#dirs[@]}" ]]; then
    return 1
  fi
  local chosen="${dirs[$((pick - 1))]}"

  local yn=""
  read_tty "${YELLOW}$(t ask_restore_confirm)${NC}" yn
  if [[ ! "${yn}" =~ ^[Yy]$ ]]; then
    return 0
  fi

  run_compose stop da-ui || true
  sleep 1
  rm -f "${INSTALL_DIR}/data/da_ui.db-wal" "${INSTALL_DIR}/data/da_ui.db-shm"

  if [[ -f "${chosen}/da_ui.db" ]]; then
    cp -a "${chosen}/da_ui.db" "${INSTALL_DIR}/data/da_ui.db"
    chmod 600 "${INSTALL_DIR}/data/da_ui.db"
  fi
  if [[ -f "${chosen}/root_config.json" ]]; then
    cp -a "${chosen}/root_config.json" "${INSTALL_DIR}/data/root_config.json"
    chmod 600 "${INSTALL_DIR}/data/root_config.json"
  fi
  if [[ -f "${chosen}/master.key" ]]; then
    cp -a "${chosen}/master.key" "${INSTALL_DIR}/data/master.key"
    chmod 600 "${INSTALL_DIR}/data/master.key"
  fi
  if [[ -f "${chosen}/.env" ]]; then
    cp -a "${chosen}/.env" "${ENV_FILE}"
    chmod 600 "${ENV_FILE}"
  fi
  if [[ -f "${chosen}/portal_index.html" ]]; then
    cp -a "${chosen}/portal_index.html" "${INSTALL_DIR}/portal/index.html"
    chmod 644 "${INSTALL_DIR}/portal/index.html"
  fi

  chown -R 10001:10001 "${INSTALL_DIR}/data" "${INSTALL_DIR}/portal"
  run_compose up -d --force-recreate
  wait_healthy || true
  echo -e "${GREEN}$(t restore_done)${NC}"
}

action_upgrade() {
  local target_ver="${1:-}"
  local mode="${2:-}"
  if [[ -z "${target_ver}" && "${mode}" == "interactive" ]]; then
    read_tty "$(t ask_upgrade_ver)" target_ver
  fi
  local rc=0
  if [[ -n "${target_ver}" ]]; then
    DAUI_AUTO_LANG=1 DAUI_CLI_LANG="${LANG_CODE}" bash "${INSTALL_DIR}/scripts/install.sh" "${target_ver}" || rc=$?
  else
    DAUI_AUTO_LANG=1 DAUI_CLI_LANG="${LANG_CODE}" bash "${INSTALL_DIR}/scripts/install.sh" || rc=$?
  fi
  if [[ "${mode}" == "interactive" ]]; then
    if [[ "${rc}" -eq 0 && -x /usr/local/bin/da-ui ]]; then
      local dummy=""
      read_tty "\n$(t press_enter)" dummy
      exec /usr/local/bin/da-ui
    fi
    return 0
  fi
  return "${rc}"
}

action_switch_lang() {
  echo "  1. 繁體中文"
  echo "  2. 简体中文"
  echo "  3. English"
  local c=""
  read_tty "Select [1-3]: " c
  case "${c}" in
    2) LANG_CODE="zh-CN" ;;
    3) LANG_CODE="en" ;;
    *) LANG_CODE="zh-TW" ;;
  esac
  set_env_kv "DAUI_CLI_LANG" "${LANG_CODE}"
  echo -e "${GREEN}$(t done_ok)${NC}"
}

action_uninstall() {
  local yn=""
  read_tty "${RED}$(t ask_uninstall)${NC}" yn
  if [[ ! "${yn}" =~ ^[Yy]$ ]]; then
    return 0
  fi

  run_compose down --remove-orphans || true
  rm -f /usr/local/bin/da-ui

  local purge=""
  read_tty "${RED}$(t ask_purge)${NC}" purge
  if [[ "${purge}" =~ ^[Yy]$ ]]; then
    rm -rf "${INSTALL_DIR}"
  fi
  echo -e "${GREEN}$(t uninstall_done)${NC}"
  exit 0
}

# ======================== 【主入口：支援子指令與互動選單】 ========================
main() {
  if [[ "$(id -u)" -ne 0 ]]; then
    echo -e "${RED}$(t err_root)${NC}"
    exit 1
  fi
  if [[ ! -f "${ENV_FILE}" ]]; then
    echo -e "${RED}$(t err_env)${NC}"
    exit 1
  fi

  # 支援直接執行子指令：da-ui status | logs | restart | backup | update | info
  if [[ $# -gt 0 ]]; then
    case "$1" in
      status)  action_status; exit 0 ;;
      logs)    action_logs; exit 0 ;;
      restart) run_compose restart; exit 0 ;;
      stop)    run_compose stop; exit 0 ;;
      start)   run_compose up -d; exit 0 ;;
      info)    action_show_info; exit 0 ;;
      backup)  action_backup; exit 0 ;;
      update)  action_upgrade "${2:-}"; exit 0 ;;
    esac
  fi

  while true; do
    echo ""
    echo -e "${CYAN}==============================================================${NC}"
    echo -e "${BOLD}  $(t title)${NC}"
    echo -e "${CYAN}==============================================================${NC}"
    echo "  $(t m1)"
    echo "  $(t m2)"
    echo "  $(t m3)"
    echo "  $(t m4)"
    echo "  $(t m5)"
    echo "  $(t m6)"
    echo "  $(t m7)"
    echo "  $(t m8)"
    echo "  $(t m9)"
    echo "  $(t m10)"
    echo "  $(t m11)"
    echo "  $(t m0)"
    echo -e "${CYAN}==============================================================${NC}"

    local opt=""
    read_tty "$(t choose)" opt
    case "${opt}" in
      1)  action_status ;;
      2)  action_logs ;;
      3)  action_service_ctrl ;;
      4)  action_show_info ;;
      5)  action_change_path_port ;;
      6)  action_emergency_reset ;;
      7)  action_backup ;;
      8)  action_restore ;;
      9)  action_upgrade "" "interactive" ;;
      10) action_switch_lang ;;
      11) action_uninstall ;;
      0)  exit 0 ;;
    esac
    local dummy=""
    read_tty "\n$(t press_enter)" dummy
  done
}

main "$@"

