# CompanyLedger-Server

[![CI](https://github.com/raydenhui/CompanyLedger-Server/actions/workflows/ci.yml/badge.svg)](https://github.com/raydenhui/CompanyLedger-Server/actions/workflows/ci.yml)
[![License](https://img.shields.io/badge/license-Apache--2.0-blue.svg)](LICENSE)

An open-source, lightweight self-hosted web application and REST API for **Final Fantasy XIV Free Company** resource and finance management.

## Ecosystem Usage Modes

Players and Free Companies can choose the setup that fits their needs:

| Mode | Components Needed | Where Data Lives | Best For |
| --- | --- | --- | --- |
| **1. Shared Self-Hosted Mode** | `CompanyLedger-Server` + [CompanyLedger](https://github.com/raydenhui/CompanyLedger) plugin (+ optional [nedyaR-cogs/fcfinance](https://github.com/raydenhui/nedyaR-cogs) Discord cog) | Embedded SQLite (WAL) on your server | Free Companies wanting a shared web dashboard, member self-service, audit history, and optional Discord integration |
| **2. Standalone PC-Local Mode** | [CompanyLedger](https://github.com/raydenhui/CompanyLedger) plugin only | Local file storage on the player's PC | Individual players or workshop managers who want zero server hosting |

> **Temporary Backend Notice:** While `CompanyLedger-Server` and standalone local history storage are being built in Phase 2, `CompanyLedger` and `nedyaR-cogs/fcfinance` continue to work against Google Sheets / Google Forms as a temporary solution.

## Design Goals

- **Lightweight & low memory:** Single container, single process, and embedded SQLite (`WAL` mode) with zero required external database or cache daemons.
- **Full historical tracking:** Keeps every Chest Audit, Gil Delta, and Submersible Voyage loot drop instead of overwriting spreadsheet cells.
- **Shared `/api/v1/` contract:** One REST API powers the embedded Web UI, the `CompanyLedger` Dalamud plugin, and the optional `fcfinance` Discord cog.
- **Spreadsheet import & CSV export:** Includes a clean migration path from Google Sheets (`FormRecord(Current)`) and standard CSV exports so FCs keep full ownership of their data.

## Documentation

- [Architecture & Stack Evaluation](docs/architecture.md)
- [Shared `/api/v1/` API Contract](docs/api-contract.md)
- [Testing Workflow](docs/testing.md)
- [Agent & Contributor Guide](AGENTS.md)
- [Security Policy](SECURITY.md)

## Companion Repositories

- **[CompanyLedger](https://github.com/raydenhui/CompanyLedger)** — FFXIV Dalamud (API 15) plugin for live Company Chest Gil, consumables, and Submersible fleet tracking.
- **[nedyaR-cogs](https://github.com/raydenhui/nedyaR-cogs)** — Red-DiscordBot v3.5+ cog collection including `fcfinance`.

## License

Apache-2.0
