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

- **Zero-plugin ready:** Works out of the box from any desktop or mobile browser. No Dalamud installation is required to manage submarines, workshop stock, FC Chest resources, or audits.
- **FC Management Presets:** Choose **Simple Treasury** (default: donations, income/expenses, goals, audits), **Workshop Focus** (submarine timers, salvage ROI, auto-logged voyage income), or **Co-op / FC Bank** (member deposit balances, balance-guarded withdrawals, share %), or toggle every feature individually.
- **Multi-FC Workspaces:** Host multiple Free Companies on one lightweight server using the sidebar switcher, `X-FC-ID` / `X-FC-Game-ID` headers, and single-FC or multi-FC (`fc_id = 0`) Bearer API keys.
- **Custom Categories & Budget Funds:** Editable per-FC income/expense categories (with Workshop ROI tags) shared across Web UI, Discord `/fc` autocomplete, and the Dalamud plugin, plus configurable budget fund/goal cards (`chest_balance`, `donations`, `category_net`, `category_expense`).
- **Privacy & Governance Controls:** Choose `open`, `private_members` (members see only their own balances/deposits), or `officers_only` (members see goals only), plus toggles for direct member reports and plugin telemetry handling (`record_only` vs `auto_audit`, auto-log voyage salvage income).
- **Single lightweight binary / container:** No external PostgreSQL, Redis, or Node build chain required (`mem_limit: 64m` in `docker-compose.yml`).
- **Editorial Web UI embedded directly in the binary (7 languages, dark & light themes):**
  - Built-in language selector supporting English, Japanese (`日本語`), German (`Deutsch`), French (`Français`), Traditional Chinese (`繁體中文`), Simplified Chinese (`简体中文`), and Korean (`한국어`) with automatic browser detection.
  - **Overview:** Treasury Hero Band, dynamic Budget Funds & Goals, personalized **My Character** card, Chest Balance & Operating Expense charts, and Workshop & Chest Check glance cards.
  - **Treasury (Ledger, Chest Checks & Submissions):** Searchable ledger with inline editing (`PUT /api/v1/transactions/{id}`), shorthand Gil entry (`450k`, `1.5m`, `2b`), optional bank-style member deposits and balance-guarded withdrawals, guided preset chips, 1-click audit variance reconciliation, and a Member Submissions approval queue.
  - **Workshop:** Manual 4-slot Submarine dispatch, return timers, & voyage logging (plus optional auto-sync from Dalamud), quick MRM/Ceruleum stock adjusters, low-stock threshold alerts, and an FC Chest Resource Watchlist.
  - **Members:** Roster management (edit/archive), deposit/donation totals, and optional withdrawal & share columns.
  - **Settings & Access:** Preset cards, granular toggles, custom categories, budget funds, multi-FC workspace manager, shareable `?invite=` player registration links, standard CSV / legacy FormRecord CSV / standalone plugin JSON backup importer (with downloadable sample CSV), scoped Bearer API keys, and Discord webhooks.
- **Timezone-aware timestamps:** Server logs and SQLite records follow the host machine's local timezone (`/etc/localtime` mount or `TZ` override), while the Web UI automatically formats dates and submarine return times in each visitor's browser timezone.
- **Multi-user authentication, Discord binding & RBAC:** First-run local admin setup, invite-gated player self-registration, one-click Discord OAuth2 sign-in (with `?invite=` auto-signup when configured), zero-OAuth one-time code Discord binding (`CL-LINK-XXXX-XXXX` claimed via `/fc link`), plus `admin`, `officer`, and `member` roles.

## Quick Start & Easy Deployment

### Option 1: Prebuilt Docker Image (GHCR — recommended)

```sh
curl -fsSLO https://raw.githubusercontent.com/raydenhui/CompanyLedger-Server/main/deploy/docker-compose.ghcr.yml
docker compose -f docker-compose.ghcr.yml up -d
```

### Option 2: Prebuilt Single Binary (No Docker needed)

Download the archive for your OS/architecture from [GitHub Releases](https://github.com/raydenhui/CompanyLedger-Server/releases/latest), or run the installer:

```sh
# Linux / macOS
curl -fsSL https://raw.githubusercontent.com/raydenhui/CompanyLedger-Server/main/scripts/install.sh | bash
```

```powershell
# Windows (PowerShell 7)
pwsh -File scripts/install.ps1
```

### Option 3: Cloud & NAS Templates

Templates are included in [`deploy/`](deploy/) for **Fly.io** (`fly.toml`), **Railway** (`railway.json`), **Unraid** (`unraid-companyledger.xml`), and source **Docker Compose** (`docker-compose.yml`).

### Build from Source

```sh
git clone https://github.com/raydenhui/CompanyLedger-Server.git
cd CompanyLedger-Server
cp .env.example .env
docker compose up -d --build
```

Open `http://localhost:8080`, pick your FC management preset, and configure modules, categories, or shareable `?invite=` member links under **Settings**. Optionally create API keys for `nedyaR-cogs/fcfinance` (`discord_bot`) or the `CompanyLedger` Dalamud plugin (`plugin_sync`).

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
