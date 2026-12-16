# CompanyLedger-Server

[![CI](https://github.com/raydenhui/CompanyLedger-Server/actions/workflows/ci.yml/badge.svg)](https://github.com/raydenhui/CompanyLedger-Server/actions/workflows/ci.yml)
[![License](https://img.shields.io/badge/license-Apache--2.0-blue.svg)](LICENSE)

An open-source, ultra-lightweight self-hosted web app and REST API for **Final Fantasy XIV Free Company** resource and finance management — built in **Go + embedded SQLite (WAL) + embedded static Web UI (`embed.FS`)**.

## Ecosystem Usage Modes

Players and Free Companies can choose the setup that fits their needs:

| Mode | Components Needed | Where Data Lives | Best For |
| --- | --- | --- | --- |
| **1. Shared Self-Hosted Mode (Web UI / Discord)** | `CompanyLedger-Server` (+ optional [nedyaR-cogs/fcfinance](https://github.com/raydenhui/nedyaR-cogs) Discord cog and/or [CompanyLedger](https://github.com/raydenhui/CompanyLedger) plugin) | Embedded SQLite (WAL) on your server | Free Companies wanting zero-plugin web finance, manual or automated workshop tracking, member submissions, and Discord alerts |
| **2. Standalone PC-Local Mode** | [CompanyLedger](https://github.com/raydenhui/CompanyLedger) plugin only | Local JSON history on the player's PC | Individual players or workshop managers who want zero server hosting (with 1-click JSON export if migrating later) |

## Features

- **Zero-plugin ready:** Works out of the box from any desktop or mobile browser. No Dalamud installation is required to manage submarines, workshop stock, FC Chest resources, loans, or audits.
- **Single lightweight binary / container:** No external PostgreSQL, Redis, or Node build chain required (`mem_limit: 64m` in `docker-compose.yml`).
- **Editorial Web UI embedded directly in the binary (7 languages, dark & light themes):**
  - Built-in language selector supporting English, Japanese (`日本語`), German (`Deutsch`), French (`Français`), Traditional Chinese (`繁體中文`), Simplified Chinese (`简体中文`), and Korean (`한국어`) with automatic browser detection.
  - **Overview:** Treasury Hero Band, Savings Goal meter, personalized **My Character** card, Chest Balance history & Operating Expense breakdown charts, and Workshop & Chest Check glance cards.
  - **Treasury (Ledger, Chest Checks & Submissions):** Searchable ledger with inline editing (`PUT /api/v1/transactions/{id}`), shorthand Gil entry (`450k`, `1.5m`, `2b`), bank-style member deposits and balance-guarded withdrawals (`withdrawal`), guided preset chips, 1-click audit variance reconciliation, and a Member Submissions approval queue.
  - **Workshop:** Manual 4-slot Submarine dispatch, return timers, & voyage logging (plus optional auto-sync from Dalamud), quick MRM/Ceruleum stock adjusters, low-stock threshold alerts, and an FC Chest Resource Watchlist.
  - **Members & Loans:** Roster management (edit/archive), deposit share bars, and overdue loan compound-interest tracking with 1-click repayment.
  - **Settings & Access:** Toggleable feature modules, shareable `?invite=` player registration links, CSV / standalone plugin JSON backup importer, scoped Bearer API keys, and Discord webhooks (including submarine return alerts).
- **Timezone-aware timestamps:** Server logs and SQLite records follow the host machine's local timezone (`/etc/localtime` mount or `TZ` override), while the Web UI automatically formats dates and submarine return times in each visitor's browser timezone.
- **Multi-user authentication, Discord binding & RBAC:** First-run local admin setup, invite-gated player self-registration with in-game character binding, self-service profile and password updates, zero-OAuth one-time code Discord binding (`CL-LINK-XXXX-XXXX` claimed via `/fc link`), plus optional Discord OAuth2 (`admin`, `officer`, and read-only `member` roles).

## Quick Start (Docker Compose)

```sh
git clone https://github.com/raydenhui/CompanyLedger-Server.git
cd CompanyLedger-Server
cp .env.example .env
docker compose up -d --build
```

Open `http://localhost:8080`, complete the first-run Free Company setup, and configure modules or shareable `?invite=` member links under **Settings**. Optionally create API keys for `nedyaR-cogs/fcfinance` (`discord_bot`) or the `CompanyLedger` Dalamud plugin (`plugin_sync`).

## Development & Testing

```sh
# Run Go vet and unit/integration tests (uses local Go 1.24+ or golang:1.24-alpine Docker)
./scripts/test.sh

# Build container and verify health, embedded UI assets, and live idle RSS memory
./scripts/smoke-docker.sh
```

## Documentation

- [Architecture & Schema](docs/architecture.md)
- [Shared `/api/v1/` API Contract](docs/api-contract.md)
- [Testing Workflow](docs/testing.md)
- [Agent & Contributor Guide](AGENTS.md)
- [Security Policy](SECURITY.md)

## Companion Repositories

- **[CompanyLedger](https://github.com/raydenhui/CompanyLedger)** — FFXIV Dalamud (API 15) plugin for live Company Chest Gil, consumables, and Submersible fleet tracking.
- **[nedyaR-cogs](https://github.com/raydenhui/nedyaR-cogs)** — Red-DiscordBot v3.5+ cog collection including `fcfinance`.

## License

Apache-2.0
