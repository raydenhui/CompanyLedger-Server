# Security Policy

## Supported Versions

Security fixes apply to the latest commit on `main` and tagged releases.

| Version | Supported |
| --- | --- |
| `main` (latest) | Yes |
| Older releases | No |

## Reporting a Vulnerability

Do not open public GitHub issues for security vulnerabilities, authentication bypasses, or leaked
credentials.

Use GitHub Private Vulnerability Reporting to submit a report confidentially:

https://github.com/raydenhui/CompanyLedger-Server/security/advisories/new

Include:

- The affected area (Web UI, REST API, SQLite query/migration, OAuth2/API keys, or Docker setup).
- Clear steps to reproduce the issue and its impact.
- Any suggested fix if known.

## Credential and Secret Hygiene

Never commit secrets to Git or include them in bug reports, logs, or screenshots:

- **Session signing keys** and **local admin passwords**
- **Discord OAuth2 Client Secret**
- **Scoped Bearer API keys** (`plugin_sync`, `discord_bot`, `readonly`)
- **Discord Webhook URLs**

If a credential is exposed, rotate it immediately (revoke the API key in the Web UI, regenerate the
Discord OAuth2 secret or webhook, change account passwords, and rotate the session signing key).

## Built-In Hardening Controls

- **Browser isolation (CSP & headers):** `Content-Security-Policy` (`default-src 'self'`, `script-src 'self'`, `object-src 'none'`, `frame-ancestors 'none'`), `X-Frame-Options: DENY`, `X-Content-Type-Options: nosniff`, `Referrer-Policy: same-origin`, `Cross-Origin-Opener-Policy: same-origin`, and `Cache-Control: no-store` on `/api/` responses.
- **Session & account security:** `bcrypt` password hashing (minimum 8 chars, maximum 72 bytes), constant-cost dummy checks for unknown usernames, HMAC-SHA256 `HttpOnly` `SameSite=Lax` cookies (`Secure` on HTTPS), live SQLite `session_version` / `is_active` checks, and automatic session revocation on password changes or account deactivation.
- **CSRF & BREACH mitigation:** Same-origin checks against `Origin`, `Referer`, `Sec-Fetch-Site`, and HTTPS scheme upgrades, required `application/json` content types on cookie-authenticated mutations, and gzip suppression on auth, API key, and invite-code endpoints.
- **Rate limiting:** Bounded per-IP fixed-window rate limits (`10` attempts per minute) on authentication and password endpoints, trusting `CF-Connecting-IP` / `X-Forwarded-For` only when `RemoteAddr` is a loopback or private proxy IP.
- **SSRF & export safety:** Discord webhook URLs are restricted to official `https://` Discord webhook hosts and validated again at dial time to block loopback, RFC1918 private, link-local metadata, and multicast IPs (with redirects disabled). CSV exports prefix formula characters (`=`, `+`, `-`, `@`, tab, carriage return) with `'`.
