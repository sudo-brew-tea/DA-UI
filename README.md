# DA-UI (Discord Activities UI)

[![Version](https://img.shields.io/badge/version-v0.7.2-blue.svg)](https://github.com/sudo-brew-tea/DA-UI/releases)
[![Go](https://img.shields.io/badge/Go-1.24%2B-00ADD8.svg)](https://go.dev/)
[![Docker](https://img.shields.io/badge/Docker-Ready-2496ED.svg)](https://www.docker.com/)
[![License: AGPL v3](https://img.shields.io/badge/License-AGPL%20v3-blue.svg)](LICENSE)

**English** | [繁體中文](README_ZH-TW.md) | [简体中文](README_ZH-CN.md)

**DA-UI** is a self-hosted, pure-Go **cloud Discord Rich Presence management platform** with zero local desktop IPC required. Built on Discord's official Social SDK Headless Sessions (Rule A) and Embedded Activities (Rule B), it enables invite-only users to keep custom Discord activities online 24/7 via a web panel or directly inside Discord.

---

## Project Notice & Maintenance Status

> [!IMPORTANT]
> * **Original Development Language**: This project (including source code comments, default UI strings, and development context) was originally developed based on **Traditional Chinese**. If English-speaking or other non-Chinese developers find it difficult to read comments or work with the codebase, please feel free to use AI tools for translation and assistance.
> * **About the Author & No-Maintenance Policy**: The author does not know English or software development, and all development work in this repository was **completed entirely by AI (such as Google AI models)**. Therefore, this project is **effectively unmaintained and will not receive updates**, and **cannot accept any issue changes, feature requests, or code reviews**. You may still try submitting an issue, but it will most likely receive no response. If you need any modifications, fixes, or further development, please **fork this repository directly** and handle it in your own fork.

---

## Interface Preview

| User Workbench & Live Discord Card | Admin Console (4-Tab Dashboard) |
| :---: | :---: |
| ![User Workbench](docs/images/subpanel-desktop.jpg) | ![Admin Console](docs/images/admin-desktop.jpg) |
| *4 preset slots, live Discord profile card synthesis & mobile mode* | *4×2 live KPIs, 10-item checklist, user management & TOTP 2FA* |

> [!NOTE]
> **Screenshot Disclaimer**: To avoid exposing personal account data, real domain names, or live deployments, the screenshots above were captured from standalone AI-sanitized demo HTML pages rather than a live production instance. Any minor mixed-language labels or visual quirks visible in these preview mockups are **not** bugs in the actual DA-UI codebase.

---

## Key Features

* **Zero Local IPC, 24/7 Cloud Keepalive**: Powered by Discord Headless Sessions API with **±15% randomized heartbeat jitter** and automatic **HTTP 429 `Retry-After` backoff**.
* **Multi-Instance Presets**: Each user gets **4 independent preset slots** (up to 2 concurrent active sessions with built-in conflict warnings), each maintaining its own Discord session token, timer, and assets.
* **Full Rich Presence Customization**:
  * Large cover image + circular small badge image (upload PNG/JPG/WebP with automatic EXIF stripping & PNG transcoding, reusable personal image library, or external HTTPS URLs).
  * Up to 2 bottom navigation buttons (`buttons`) and 4 clickable URLs (`details_url`, `state_url`, `large_url`, `small_url`).
  * Elapsed timer, countdown timer (`timestamps.end`), custom start timestamp, party size (`party.size`), and member-list display preference (`status_display_type`).
* **Rule B — Passwordless Discord Activity Remote**: Launch `/activity` inside Discord voice channels or DMs to switch presets on the fly. Authenticates bound users via the bundled `@discord/embedded-app-sdk` with **no password forms inside iframes and strict Admin Console isolation**.
* **Automation**: Timezone-aware **scheduled presence switching** and **personal Webhook API Keys** for Apple Shortcuts, OBS, or Home Assistant.
* **Defense-in-Depth Security**:
  * Independent master encryption key (`DAUI_MASTER_KEY` / `master.key`) using **AES-256-GCM**, isolated from SQLite (WAL mode).
  * Hidden Admin Console path, Admin **TOTP 2FA**, security audit logs, immediate `token_version` session revocation, streaming body size limits, and bounded-memory rate limiting.
  * Per-user Admin toggles for **Read-Only JSON Source View** and **Manual Raw JSON Mode**, while keeping `root_config.json` and the root disguise portal (`/`) strictly isolated.
* **Zero External CDNs & Trilingual UI**: Self-contained frontend and bundled Discord SDK supporting **English / 繁體中文 / 简体中文**.

---

## Discord OAuth2 Permission Transparency

Discord's Social SDK requires the `openid sdk.social_layer_presence` scope for Headless Sessions, which causes Discord's consent dialog to display broad wording (such as friends list or game invites).

DA-UI is fully open source under **AGPL-3.0**. Below is the **complete and exclusive list** of Discord API endpoints invoked by `internal/services/discord.go`:

| Discord API Endpoint | Purpose |
| :--- | :--- |
| `POST /api/oauth2/token` | Exchange authorization code and refresh expiring tokens |
| `POST /api/oauth2/token/revoke` | Revoke tokens immediately upon unbinding or account deletion |
| `GET /api/v10/users/@me` | Fetch Discord user ID, username, and avatar for account binding |
| `POST /api/v10/users/@me/headless-sessions` | Create and keep alive custom Rich Presence cards |
| `POST /api/v10/users/@me/headless-sessions/delete` | Clear remote presence when stopping or recreating sessions |

DA-UI **never** reads, stores, or interacts with your friends list, DMs, servers, or invites.

---

## Quick Deployment

### Option 1: One-Click Interactive Installer (Recommended)

Interactive trilingual setup that installs Docker, detects port 443, generates `.env` and a 256-bit `DAUI_MASTER_KEY`, and registers the global `da-ui` CLI:

* **Install Latest Version (`main`)**:
```bash
bash <(curl -Ls https://raw.githubusercontent.com/sudo-brew-tea/DA-UI/main/scripts/install.sh)
```

* **Install / Switch to a Specific Version (Minimum `v0.6.1`)**:
```bash
bash <(curl -Ls https://raw.githubusercontent.com/sudo-brew-tea/DA-UI/main/scripts/install.sh) v0.7.2
```

> [!WARNING]
> DA-UI is designed for **one-way forward upgrades only**. Version switching and downgrade protection start at **`v0.6.1`** (rolling back to `v0.6.0` or earlier is blocked). If you choose to downgrade to an earlier `>= v0.6.1` release, the script will display a critical risk warning and require confirmation — proceed strictly at your own risk.

Run `da-ui` anytime to manage containers, inspect logs, create/restore SQLite hot backups, emergency-reset admin credentials/2FA, or run safe in-place upgrades (`da-ui update` or `da-ui update v0.7.2`).

### Option 2: Manual Docker Compose

```bash
git clone https://github.com/sudo-brew-tea/DA-UI.git /opt/da-ui
cd /opt/da-ui
cp .env.example .env && chmod 600 .env
# Edit .env: set DAUI_DOMAIN and DAUI_MASTER_KEY (openssl rand -hex 32)
mkdir -p data uploads portal caddy_data caddy_config
chown -R 10001:10001 data uploads portal

# Mode A: Built-in Caddy Auto HTTPS (ports 80 & 443) — pulls prebuilt GHCR amd64/arm64 image (~10s)
docker compose pull && docker compose up -d

# Mode B: Behind existing Nginx / Traefik (binds 127.0.0.1:20960)
docker compose -f docker-compose.proxy.yml pull && docker compose -f docker-compose.proxy.yml up -d

# (Optional) Build from source locally instead of pulling GHCR: add `--build` to `up -d`
```

---

## Discord Developer Portal Setup

1. Create an application at the [Discord Developer Portal](https://discord.com/developers/applications).
2. **Unlock Social SDK (Rule A)**: Open `Games → Social SDK` and submit the instant-access form.
3. **Configure OAuth2 (Rule A)**: Open `OAuth2`, keep **Public Client OFF**, add `https://<your-domain>/app/callback` to **Redirects**, and copy **Client ID** & **Client Secret**.
4. **Set Entrypoint (Rule A)**: Open `General Information` → **Connection Entrypoint URL** → `https://<your-domain>/app`.
5. **Enable Embedded Activity Remote (Rule B, Optional)**:
* Under `Activities → URL Mappings`, map `/` to `<your-domain>/activity` (no `https://`).
* Under `Activities → Settings`, toggle **Enable Activities** ON.


6. Sign in to the DA-UI Admin Console → **Discord Rule A / B**, enter your credentials, enable desired rules, and save.

---

## Webhook API

Generate a personal API key in your User Panel and trigger updates from Apple Shortcuts, OBS, or scripts:

```bash
curl -X POST "https://da.example.com/webhook/v1/trigger" \
  -H "Content-Type: application/json" \
  -H "X-API-Key: daui_xxxxxxxxxxxxxxxx" \
  -d '{"action":"start_exclusive","slot":1,"details":"Triggered via Webhook"}'
```

Supported `action` values: `start_exclusive`, `start`, `push`, `update`, `stop`, `stop_all`.

---

## Disclaimer & Compliance

* **Unofficial Project**: DA-UI is an independent open-source project and is **not** affiliated with, endorsed by, sponsored by, or officially connected to **Discord Inc.** "Discord" and all related trademarks belong to Discord Inc.
* **Terms & Policy Compliance**: DA-UI is a self-hosted technical utility built on official Discord APIs. Operators and end users are solely responsible for complying with applicable local laws and all Discord policies. Please review and adhere to:
  * [Discord Terms of Service](https://discord.com/terms)
  * [Discord Community Guidelines](https://discord.com/guidelines)
  * [Discord Developer Terms of Service](https://discord.com/developers/docs/policies-and-agreements/developer-terms-of-service)
  * [Discord Developer Policy](https://discord.com/developers/docs/policies-and-agreements/developer-policy)
* **Use at Your Own Risk**: This software is provided **"AS IS"** under AGPL-3.0 without warranty of any kind. The authors and contributors assume no liability for any account restrictions, API rate-limit issues, data loss (including loss of `DAUI_MASTER_KEY` / `master.key`), or damages arising from deployment or misuse.

---

## License

Licensed under the **GNU Affero General Public License v3.0 (AGPL-3.0)**. See [LICENSE](LICENSE) for full terms.
