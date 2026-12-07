# Security Policy / 安全政策

## Supported Versions / 版本狀態

| Version | Status / 狀態 |
| :--- | :--- |
| `>= 0.6.1` | Current baseline (AS-IS; minimum version for version switching / downgrade protection) / 現行基準版（採現狀提供；支援指定版本與降級防護之最低版本） |
| `0.6.0` | Initial open-source baseline (superseded by `0.6.1`; no downgrade support) / 首發開源基準版（已由 `0.6.1` 取代，不支援降級） |
| `< 0.6.0` | Unsupported (legacy single-script prototypes) / 不支援（早期單檔原型） |

---

## Maintenance & Security Disclaimer / 維護與安全免責聲明

> [!IMPORTANT]
> * **AS-IS & No Official SLA (現狀提供、無回應時限承諾)**: This project was developed primarily with AI assistance and is released under **AGPL-3.0** strictly **"AS IS"** without any warranty or maintenance guarantee. The author does **not** guarantee timely responses, vulnerability triage, or security patch releases.
> * **Self-Hosted Responsibility (自架維運責任)**: Operators are responsible for securing their own server, reverse proxy, TLS certificates, `DAUI_MASTER_KEY` / `master.key`, and Discord application credentials. If you discover a vulnerability and require a timely fix, please **fork this repository** and apply your own patch directly.

---

## Security Architecture Highlights / 安全設計原則

1. **Encryption Key & Backup Isolation (金鑰與備份實體隔離)**
   * Discord OAuth2 tokens, headless session tokens, and TOTP 2FA secrets are encrypted at rest using **AES-256-GCM** with domain-separated subkeys derived from `DAUI_MASTER_KEY` (or `/app/data/master.key`, mode `0600`).
   * Host snapshot backups (`./backups/`, owned by `root:root`, mode `0700`) are **not** mounted into Docker containers, and web-exported ZIP backups intentionally **exclude** `DAUI_MASTER_KEY` / `master.key`. Operators must back up the master key separately in an offline vault or password manager.
2. **Immediate Session Revocation (即時憑證撤銷)**
   * Every web cookie and Rule B Activity JWT carries a `token_version` verified against SQLite on each request. Logging out, changing passwords, or deactivating an account immediately invalidates all previously issued tokens.
3. **Rule B Embedded Activity Boundary (方案 B 沙盒邊界)**
   * Discord Embedded Activities run inside third-party proxied iframes (`*.discordsays.com`). DA-UI strictly forbids password login forms inside `/activity/` and blocks all Admin Console endpoints from accepting `activity`-scoped Bearer JWTs.
4. **Least-Privilege Runtime & Input Sanitization (最小權限與輸入防線)**
   * Docker containers run as a dedicated unprivileged user (`UID/GID 10001`) with `no-new-privileges:true`.
   * Uploaded images (PNG/JPG/WebP) undergo magic-byte checks, header dimension caps (`<= 2048x2048`), and full re-encoding to clean PNG to strip EXIF metadata.
   * All JSON endpoints enforce strict field whitelisting (`DisallowUnknownFields`) and streaming body size caps.

---

## Reporting a Vulnerability / 漏洞回報方式

To avoid putting self-hosted operators at unnecessary risk, please **do not** open public GitHub issues containing active exploit details.

If you would like to leave a private security note, please use **GitHub Private Vulnerability Reporting** (**"Security"** tab → **"Advisories"** → **"Report a vulnerability"**) with:
* Affected version and deployment mode (`caddy` or `proxy`)
* Clear reproduction steps or proof-of-concept
* Potential security impact

> **Note / 注意事項**: Private reports are accepted as a best-effort dropbox for community awareness and future reference only. Because this repository is effectively unmaintained, **no response SLA or fix timeline is guaranteed**; if you need an immediate fix, please fork the repository and patch your deployment directly.
