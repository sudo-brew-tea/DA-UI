# Security Policy / 安全政策

## Supported Versions / 支援版本

| Version | Supported |
| :--- | :--- |
| `0.6.x` | Yes |
| `< 0.6.0` | No (Legacy single-script prototypes) |

---

## Security Architecture Highlights / 安全設計原則

1. **Encryption Key Isolation (金鑰與資料分離)**
   * Discord OAuth2 tokens, headless session tokens, and TOTP 2FA secrets are encrypted at rest using **AES-256-GCM** with domain-separated subkeys derived from `DAUI_MASTER_KEY` (or `/app/data/master.key`, mode `0600`).
   * Web-exported ZIP backups intentionally **exclude** `DAUI_MASTER_KEY` / `master.key`. Operators must back up the master key separately in a password manager or offline vault.
2. **Immediate Session Revocation (即時憑證撤銷)**
   * Every web cookie and Rule B Activity JWT carries a `token_version` verified against SQLite on each request. Logging out, changing passwords, or deactivating an account immediately invalidates all previously issued tokens.
3. **Rule B Embedded Activity Boundary (方案 B 沙盒邊界)**
   * Discord Embedded Activities run inside third-party proxied iframes (`*.discordsays.com`). DA-UI strictly forbids password login forms inside `/activity` and blocks all Admin Console endpoints from accepting `activity`-scoped Bearer JWTs.
4. **Least-Privilege Runtime (最小權限執行)**
   * Docker containers run as a dedicated unprivileged user (`UID/GID 10001`) with `no-new-privileges:true`.
   * Uploaded images (PNG/JPG/WebP) undergo magic-byte checks, header dimension caps (`<= 2048x2048`), and full re-encoding to clean PNG to strip EXIF metadata.

---

## Reporting a Vulnerability / 漏洞回報流程

Please **do not** open public GitHub issues for suspected security vulnerabilities.

Instead, report vulnerabilities privately via **GitHub Security Advisories** ("Security" tab → "Report a vulnerability") with:
* Affected version and deployment mode (`caddy` or `proxy`)
* Clear reproduction steps or proof-of-concept
* Potential security impact

We aim to acknowledge reports within **72 hours** and release a coordinated fix promptly.

