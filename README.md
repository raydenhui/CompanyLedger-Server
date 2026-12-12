# CompanyLedger-Server

[![CI](https://github.com/raydenhui/CompanyLedger-Server/actions/workflows/ci.yml/badge.svg)](https://github.com/raydenhui/CompanyLedger-Server/actions/workflows/ci.yml)
[![License](https://img.shields.io/badge/license-Apache--2.0-blue.svg)](LICENSE)

An open-source, ultra-lightweight self-hosted web app and REST API for **Final Fantasy XIV Free Company** resource and finance management — built in **Go + embedded SQLite (WAL) + embedded static Web UI (`embed.FS`)**.

## Ecosystem Usage Modes

Players and Free Companies can choose the setup that fits their needs:

| Mode | Components Needed | Where Data Lives | Best For |
| --- | --- | --- | --- |
| **1. Shared Self-Hosted Mode** | `CompanyLedger-Server` + [CompanyLedger](https://github.com/raydenhui/CompanyLedger) plugin (+ optional [nedyaR-cogs/fcfinance](https://github.com/raydenhui/nedyaR-cogs) Discord cog) | Embedded SQLite (WAL) on your server | Free Companies wanting a shared web dashboard, member self-service, audit history, and optional Discord integration |
| **2. Standalone PC-Local Mode** | [CompanyLedger](https://github.com/raydenhui/CompanyLedger) plugin only | Local JSON history on the player's PC | Individual players or workshop managers who want zero server hosting |

## Features

- **Single lightweight binary / container:** No external PostgreSQL, Redis, or Node build chain required (`mem_limit: 64m` in `docker-compose.yml`).
- **Full Web UI embedded directly in the binary (7 languages):**
  - Built-in language selector supporting English, Japanese (`日本語`), German (`Deutsch`), French (`Français`), Traditional Chinese (`繁體中文`), Simplified Chinese (`简体中文`), and Korean (`한국어`) with automatic browser detection.
  - Dashboard with live KPIs, treasury reconciliation, Chest Balance trend chart, and Operating Expense breakdown chart.
  - Unified Ledger with search, filters, `FormRecord(Current)` Google Sheet CSV importer, and UTF-8 CSV export.
  - Member contribution leaderboard & active compound-interest overdue loans.
  - Append-only Chest Audit history and 1-click plugin Gil delta conversion.
  - 4-slot Submersible Fleet tracker with live server-synced return countdowns, MRM / Ceruleum stock alerts, and deduplicated voyage loot history.
  - Scoped Bearer API key manager (`plugin_sync`, `discord_bot`, `readonly`), Discord webhook notifications, and invite-gated player accounts.
- **Timezone-aware timestamps:** Server logs and SQLite records follow the host machine's local timezone (`/etc/localtime` mount or `TZ` override), while the Web UI automatically formats dates and submarine return times in each visitor's browser timezone.
- **Multi-user authentication & RBAC:** First-run local admin setup, admin-managed invite codes for player self-registration with in-game character binding, self-service profile and password updates, plus optional Discord OAuth2 (`admin`, `officer`, and read-only `member` roles).

## Quick Start (Docker Compose)

```sh
git clone https://github.com/raydenhui/CompanyLedger-Server.git
cd CompanyLedger-Server
cp .env.example .env
docker compose up -d --build
```

Open `http://localhost:8080`, complete the first-run Free Company setup, and create a `plugin_sync` API key under **Settings** for your [CompanyLedger](https://github.com/raydenhui/CompanyLedger) Dalamud plugin (and an optional `discord_bot` key for `nedyaR-cogs/fcfinance`).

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
