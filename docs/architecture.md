# Architecture

`CompanyLedger-Server` is an open-source, low-memory web server and API for FFXIV Free Company
finance and submersible management.

## Ecosystem Modes

Players and Free Companies can adopt the ecosystem in two ways:

```mermaid
flowchart LR
  subgraph Mode1["Mode 1: Shared Self-Hosted Mode"]
    Plugin1["CompanyLedger Plugin (Dalamud)"] -->|"HTTPS + API Key"| Server["CompanyLedger-Server (API + Web UI)"]
    Members["FC Members & Officers (Browser)"] -->|"Discord OAuth2 / Login"| Server
    Server -->|"Embedded WAL"| DB["SQLite Database"]
    Cog["nedyaR-cogs/fcfinance (Optional Discord Cog)"] <-->|"HTTPS + API Key"| Server
    Server -->|"Optional Embeds"| Webhook["Discord Channel Webhook"]
  end

  subgraph Mode2["Mode 2: Standalone PC-Local Mode"]
    Plugin2["CompanyLedger Plugin Only"] -->|"Local JSON / SQLite"| Local["Player PC Plugin Config & History"]
  end
```

- **Mode 1 (Shared Self-Hosted):** An officer deploys one lightweight container. Everyone in the FC
  views dashboards and submits records from any browser, the Dalamud plugin pushes Chest/Submersible
  telemetry automatically, and an optional Discord bot cog provides slash/prefix commands.
- **Mode 2 (Standalone PC-Local):** Zero server required. Players run only `CompanyLedger` inside
  Dalamud and inspect saved history directly on their PC.

## Lightweight Tech Stack Evaluation

The primary design constraint is **minimal memory footprint and effortless self-hosting** (single
process, single container, zero external database daemon by default):

| Option | Runtime & Web UI | Database | Typical Idle RAM | Image Size | Trade-offs |
| --- | --- | --- | --- | --- | --- |
| **Go + Embedded Static UI (Recommended)** | Go `net/http` (`chi` or stdlib `ServeMux`) + prebuilt lightweight HTML/JS (`embed.FS`, e.g., Alpine/HTMX or small Preact/Vite bundle) | SQLite (`modernc.org/sqlite` or `mattn/go-sqlite3`, WAL mode) | **15–30 MB** | **15–25 MB** | Lowest RAM and disk footprint; compiles to one static binary; simple single-file SQLite backup. |
| **Python 3.11 + FastAPI + Static UI** | FastAPI / Starlette + Uvicorn + static HTML/JS | SQLite (`aiosqlite`, WAL mode) | **50–80 MB** | **120–180 MB** | Higher memory than Go, though easy to share schemas and helpers with `nedyaR-cogs` (`fcfinance`). |
| **ASP.NET Core (.NET 10) + Static UI** | Minimal API + static HTML/JS | SQLite (`Microsoft.Data.Sqlite`, WAL mode) | **60–100 MB** | **110–190 MB** | Higher RAM, though shares C# domain DTOs directly with `CompanyLedger.Core`. |

### Shared Storage Principles

- **Default DB:** Embedded **SQLite** in `WAL` mode (`PRAGMA journal_mode=WAL; PRAGMA foreign_keys=ON;`)
  inside a single mounted volume (`/data/companyledger.db`). No external PostgreSQL or Redis service
  is required.
- **Optional scaling:** Repository interfaces should stay clean so PostgreSQL can be added later if
  needed, without complicating the single-container SQLite default.

## Relational SQLite Schema (Draft)

Unlike the legacy spreadsheet (which overwrote row `58` on audits and rows `11:14` on submarines),
the database stores full time-series history:

- `free_companies`: `id`, `ffxiv_fc_id`, `name`, `world`, `currency_label`, `created_at`
- `members`: `id`, `fc_id`, `character_name`, `discord_user_id`, `role` (`admin`, `officer`,
  `member`), `is_active`, `created_at`
- `transactions`: `id`, `fc_id`, `kind` (`deposit`, `income`, `expense`, `loan`, `repayment`),
  `scope` (`member_capital`, `operating`, `pass_through`), `category`, `member_id` (nullable),
  `amount_gil`, `tx_date`, `details`, `created_by`, `source` (`web`, `plugin`, `discord`, `import`),
  `created_at`
- `loans`: `id`, `fc_id`, `member_id`, `principal_gil`, `issued_date`, `no_interest_days`,
  `daily_interest_bps` (default `1000` = 10%/day overdue, configurable per FC), `status` (`active`,
  `paid`), `notes`
- `chest_audits`: `id`, `fc_id`, `audited_at`, `audited_by`, `actual_gil`, `expected_gil`,
  `variance_gil`, `notes`, `source` (`web`, `plugin`, `discord`)
- `gil_deltas`: `id`, `fc_id`, `observed_at`, `previous_gil`, `new_gil`, `delta_gil`,
  `observed_by`, `linked_transaction_id` (nullable — lets users link an observed Chest delta to a
  formal ledger transaction without double-counting)
- `submarines`: `id`, `fc_id`, `slot_index` (`1..4`), `name`, `rank`, `build_code`, `route_code`,
  `return_time_unix`, `current_exp`, `next_level_exp`, `est_gil_per_cycle`, `notes`, `updated_at`
- `voyages`: `id`, `submarine_id`, `completed_at`, `route_code`, `salvaged_accessories_gil`,
  `total_vendor_gil`, `dedupe_key`
- `voyage_loot`: `id`, `voyage_id`, `item_id`, `item_name`, `quantity`, `vendor_price_each`,
  `is_hq`
- `stock_snapshots`: `id`, `fc_id`, `captured_at`, `captured_by`, `chest_mrm`, `bag_mrm`,
  `chest_ceruleum`, `bag_ceruleum`, `fc_credits`
- `api_keys`: `id`, `fc_id`, `label`, `scope` (`plugin_sync`, `discord_bot`, `readonly`),
  `key_hash` (SHA-256), `last_used_at`, `revoked_at`
- `webhook_endpoints`: `id`, `fc_id`, `name`, `url_encrypted` (or masked secret),
  `notify_on_audit`, `notify_on_tx`, `notify_on_delta`, `min_delta_gil`, `notify_on_sub_return`

## Google Sheets Migration & Export

To make transitioning from `Astrovalian Finance Report` (and any similar FC spreadsheets) seamless:

1. **One-time importer:** Import historical `FormRecord(Current)` CSV exports (mapping all 27
   columns including legacy `Company investment` rows into `pass_through` / `operating` ledger
   records) and preserve exact historical chest balances.
2. **Continuous CSV export:** Export ledger, member summaries, chest audits, and voyage loot tables
   as standard UTF-8 CSV files at any time so no FC is locked into the server.
