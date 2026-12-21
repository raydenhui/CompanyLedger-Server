# Architecture

`CompanyLedger-Server` is an open-source, low-memory web server and API for FFXIV Free Company
finance and submersible management.

## Ecosystem Modes

Players and Free Companies can adopt the ecosystem in two ways:

```mermaid
flowchart LR
  subgraph Mode1["Mode 1: Shared Self-Hosted Mode"]
    Members["FC Members & Officers (Browser Web UI)"] -->|"Session / Invite / OAuth2"| Server["CompanyLedger-Server (API + Web UI)"]
    Cog["nedyaR-cogs/fcfinance (Optional Discord Cog)"] <-->|"HTTPS + API Key"| Server
    Plugin1["CompanyLedger Plugin (Optional Auto-Sync)"] -->|"HTTPS + API Key"| Server
    Server -->|"Embedded WAL"| DB["SQLite Database"]
    Server -->|"Webhook Alerts & Return Loop"| Webhook["Discord Channel Webhook"]
  end

  subgraph Mode2["Mode 2: Standalone PC-Local Mode"]
    Plugin2["CompanyLedger Plugin Only"] -->|"Local JSON + Export"| Local["Player PC Plugin Config & History"]
  end
```

- **Mode 1 (Shared Self-Hosted):** An officer deploys one lightweight container. Zero plugins are required:
  everyone in the FC views dashboards, submits entries, logs manual submarines/stock, and tracks chest
  resources from any browser or optional `/fc` Discord commands. Players running the Dalamud plugin can
  also push live chest deltas and Workshop telemetry automatically.
- **Mode 2 (Standalone PC-Local):** Zero server required. Players run only `CompanyLedger` inside
  Dalamud to inspect local history and can export `LocalLedgerData` JSON for idempotent server import.

## Chosen Tech Stack (Go + SQLite WAL + Embedded Web UI)

`CompanyLedger-Server` runs as a single static Go binary (`CGO_ENABLED=0`) inside a tiny Alpine
container (`mem_limit: 64m` in `docker-compose.yml`):

- **HTTP API & Static Assets:** Go 1.24 `net/http` stdlib `ServeMux` with gzip compression and
  `web/embed.go` (`//go:embed static/*`) serving vanilla HTML/CSS/SVG/JS (`index.html`,
  `styles.css`, `i18n.js`, `charts.js`, `app.js` with 7-language client i18n) with zero CDN or
  bundler dependencies.
- **Database & Timezone:** Embedded `modernc.org/sqlite` in WAL mode (`PRAGMA journal_mode=WAL;
  PRAGMA foreign_keys=ON;`, single-writer connection pool) persisted at `/data/companyledger.db`.
  Embedded `time/tzdata` plus a read-only `/etc/localtime` container mount (or `TZ` env override)
  store server logs and RFC 3339 timestamps in the host machine's local timezone, while the Web UI
  formats times in each visitor's browser timezone.
- **Auth & Security:** `bcrypt` password hashing (capped at 72 bytes), HMAC-SHA256 signed
  `HttpOnly` session cookies backed by live SQLite `session_version` checks, invite-code player
  self-registration with in-game character binding, `admin`/`officer`/`member` RBAC, optional
  Discord OAuth2 (`identify`), CSP/CSRF/rate-limit middleware, and SHA-256 hashed scoped Bearer
  API keys (`plugin_sync`, `discord_bot`, `readonly`).

| Metric | Target |
| --- | --- |
| External DB daemon | None (embedded SQLite WAL) |
| Idle memory footprint | <= 30 MB RSS (`64m` container limit) |
| Runtime dependencies | Zero (single static binary on `alpine:3.21`) |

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
- `transactions`: `id`, `fc_id`, `kind` (`deposit`, `withdrawal`, `income`, `expense`),
  `scope` (`member_capital`, `operating`, `pass_through`), `category`, `member_id` (nullable),
  `amount_gil`, `tx_date`, `details`, `created_by`, `source` (`web`, `plugin`, `discord`, `import`),
  `created_at`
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
- `users`: `id`, `username`, `password_hash`, `character_name`, `discord_user_id`,
  `discord_username`, `role` (`member`, `officer`, `admin`), `is_active`, `session_version`,
  `created_at`, `updated_at`, `last_login_at`
- `discord_link_codes`: `code_hash` (SHA-256), `subject`, `user_id`, `created_at`, `expires_at`
  (single-use 10-minute codes generated in **Account** and claimed via Discord `/fc link`)
- `fc_settings`: multi-FC workspace table (`id`, `slug`, `fc_game_id`, `fc_name`, `world`, `preset`, `privacy_mode`, `public_readonly`, `enable_member_banking`, `enable_withdrawals`, `enable_member_shares`, `enable_submarines`, `enable_submissions`, `enable_watchlist`, `enable_chest_audits`, `enable_balance_chart`, `enable_expense_chart`, `show_workshop_roi`, `member_direct_submit`, `auto_log_voyage_income`, `delta_auto_audit_mode`, `savings_goal_*`, `low_*_threshold`)
- `fc_categories`: editable per-FC income/expense categories with `is_workshop_metric` tags and archive support
- `fc_budget_funds`: configurable Overview goal/fund cards (`chest_balance`, `donations`, `category_net`, `category_expense`)
- `pending_submissions`: player-proposed deposits, withdrawals, or expenses awaiting officer approval (`status`: `pending`, `approved`, `rejected`)
- `chest_resources`: shared FC Chest watchlist items (`fc_id`, `name`, `category`, `quantity`, `target_quantity`, `unit`, `chest_tab`, `notes`)
- `alert_state`: persistent alert key table preventing duplicate low-stock and submarine return webhook notifications (prefixed by `fc<id>:`)

## Google Sheets Migration & Export

To make transitioning from legacy FC spreadsheets (such as `FormRecord(Current)` CSV exports) seamless:

1. **One-time importer:** Import historical `FormRecord(Current)` CSV exports (mapping all 27
   columns including legacy `Company investment` rows into `pass_through` / `operating` ledger
   records) and preserve exact historical chest balances.
2. **Continuous CSV export:** Export ledger, member summaries, chest audits, and voyage loot tables
   as standard UTF-8 CSV files at any time so no FC is locked into the server.
