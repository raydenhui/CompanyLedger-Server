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
Discord OAuth2 secret or webhook, and rotate the session signing key).
