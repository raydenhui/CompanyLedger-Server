# API Contract (`/api/v1`)

`CompanyLedger-Server` exposes one versioned JSON REST API shared by:

1. The embedded **Web UI** (session cookie via Discord OAuth2 or local admin password)
2. The **`CompanyLedger` Dalamud plugin** (`Authorization: Bearer <api_key>`, scope `plugin_sync`)
3. The **`nedyaR-cogs/fcfinance` Discord cog** (`Authorization: Bearer <api_key>`, scope `discord_bot`)

All server-generated timestamps use RFC 3339 strings formatted in the server's local timezone
(including explicit numeric offset, e.g. `2026-12-11T20:10:00+08:00`) while preserving exact Unix
epoch seconds (`return_time_unix`, `server_time_unix`) for timezone-independent client rendering.
Dates use `YYYY-MM-DD`, and Gil amounts are signed/unsigned 64-bit integers.

## Health & Metadata

- `GET /api/v1/health` (unauthenticated)
  - Returns `{ "status": "ok", "version": "...", "db": "ok", "server_time": "...", "server_time_unix": 1797000000 }`.

## Authentication, Player Accounts & API Keys

- `GET /api/v1/auth/me` — current session state (`authenticated`, `setup_required`, `role`, `user`,
  `user_id`, `username`, `character_name`, `fc_name`, `world`, `discord_oauth_enabled`,
  `public_readonly`, `registration_enabled`, `server_time`, `server_time_unix`, `server_tz`).
- `POST /api/v1/auth/setup` — first-run admin password + FC name setup (returns `409 Conflict` once initialized).
- `POST /api/v1/auth/login` — authenticates the built-in `admin` (empty or `admin` username) or any
  registered player/officer account (`username` + `password`).
- `POST /api/v1/auth/register` — self-registers a read-only `member` account when an invite code is
  active (`invite_code`, `username`, `password`, `character_name`).
- `PUT /api/v1/auth/profile` (signed-in session) — updates own `username` and bound `character_name`.
- `POST /api/v1/auth/password` (signed-in session) — verifies `current_password`, sets
  `new_password`, and rotates the session token version to invalidate older cookies.
- `GET /api/v1/auth/discord/login` & `GET /api/v1/auth/discord/callback` — Discord OAuth2 login flow.
- `POST /api/v1/auth/logout` — clear session cookie.
- `GET /api/v1/settings` & `PUT /api/v1/settings` (admin only) — configure FC name, home world,
  overdue daily interest rate, and public read-only toggle.
- `GET /api/v1/users`, `POST /api/v1/users`, `PUT /api/v1/users/{id}`, `DELETE /api/v1/users/{id}`
  (admin only) — list, create, update role/character/active state/password, and delete player accounts.
- `GET /api/v1/invite-code`, `POST /api/v1/invite-code/rotate`, `DELETE /api/v1/invite-code`
  (admin only) — view, rotate, or disable the player registration invite code.
- `GET /api/v1/api-keys`, `POST /api/v1/api-keys`, `DELETE /api/v1/api-keys/{id}` (admin only) —
  manage scoped Bearer keys (`plugin_sync`, `discord_bot`, `readonly`); plaintext key is shown once
  on creation.
- `GET /api/v1/webhooks`, `POST /api/v1/webhooks`, `DELETE /api/v1/webhooks/{id}` (admin only) —
  manage outbound Discord webhooks (HTTPS Discord URLs only; masked URLs in responses).

## Overview & KPIs

- `GET /api/v1/overview`
  - Computes from SQLite (replacing hardcoded `Overview` formulas):
    - `total_assets_gil`, `chest_balance_gil`, `member_deposits_gil`, `outstanding_loans_gil`
    - `operating_income_gil`, `operating_expense_gil`, `net_operating_gil`
    - `housing_expense_gil`, `sub_net_gil`
    - `latest_audit` (`audited_at`, `audited_by`, `actual_gil`, `expected_gil`, `variance_gil`, `status`)
    - `reconciliation_ok` (boolean verifying `deposits + net_operating == chest_balance + loans`)

## Members & Loans

- `GET /api/v1/members`
  - Returns member list with deposit total, share percentage, deposit count, last deposit date,
    total borrowed, total repaid, outstanding principal, and active loan due dates / compound
    overdue interest.
- `POST /api/v1/members` — create or update FC member roster entries (replaces hardcoded Google Form
  member dropdowns).

## Transactions

- `GET /api/v1/transactions?limit=50&offset=0&kind=&scope=&since=`
  - Replaces `Ledger` and `FormRecord(Current)` polling. Supports `since` cursor/ID so `fcfinance`
    can fetch only newly created transactions.
- `POST /api/v1/transactions`
  - Request body:
    ```json
    {
      "kind": "income",
      "scope": "operating",
      "category": "Submarine / Workshop",
      "member_name": "",
      "amount_gil": 450000,
      "tx_date": "2026-12-11",
      "no_interest_days": 0,
      "details": "OJ route salvage",
      "source": "plugin"
    }
    ```
  - Supports `deposit`, `income`, `expense`, `loan`, `repayment` (and optional `pass_through` flags
    such as housing lottery bids/refunds).
- `DELETE /api/v1/transactions/{id}` (officer/admin only, or soft-void entry for audit integrity).

## Company Chest Audits & Gil Deltas

- `GET /api/v1/audits?limit=25`
  - Returns full append-only audit history (`audited_at`, `audited_by`, `actual_gil`,
    `expected_gil`, `variance_gil`, `notes`).
- `POST /api/v1/audits`
  - Request body (compatible with `CompanyLedger` plugin and `fcfinance audit`):
    ```json
    {
      "actual_gil": 12500000,
      "audited_by": "Tataru Taru",
      "audit_date": "2026-12-11",
      "notes": "Checked in Shirogane",
      "source": "plugin"
    }
    ```
  - Server computes `expected_gil` from the ledger balance and `variance_gil = actual_gil - expected_gil`
    and returns the saved audit record.
- `GET /api/v1/chest/deltas?limit=50` / `POST /api/v1/chest/deltas`
  - Receives `GilDeltaRecord` observations from `CompanyLedger` (`previous_gil`, `new_gil`,
    `delta_gil`, `observed_at`, `observed_by`), deduplicates repeated observations, and lets officers
    convert an unlogged Chest delta into a formal ledger transaction with one click in the Web UI.

## Submersible Fleet, Voyages & Consumables

- `GET /api/v1/submarines`
  - Returns `server_time`, `server_time_unix`, fleet ROI (`capex_gil`, `revenue_gil`,
    `net_profit_gil`, `roi_percent`), latest 1–4 `SubmarineSnapshot` rows, latest `stock_snapshots`
    row (`chest_mrm`, `bag_mrm`, `full_repairs_left`, `chest_ceruleum`, `bag_ceruleum`, `fc_credits`),
    and recent voyage logs.
    `full_repairs_left`, `chest_ceruleum`, `bag_ceruleum`, `fc_credits`), and recent voyage logs.
- `PUT /api/v1/submarines/sync`
  - Called by `CompanyLedger` when entering the Company Workshop or clicking sync:
    - Upserts slots `1..4` (`name`, `rank`, `build_code`, `route_code`, `return_time_unix`,
      `current_exp`, `next_level_exp`).
    - Appends a `voyages` + `voyage_loot` history entry whenever `LastLoot` represents a newly
      observed voyage (idempotent via `dedupe_key`).
    - Records a `stock_snapshots` entry when MRM or Ceruleum counts change.
- `GET /api/v1/voyages?limit=50`
  - Returns historical submersible voyages, salvaged accessory Gil, total vendor Gil, and itemized
    loot drops for route analytics.

## Import & Export

- `POST /api/v1/import/csv` (admin only) — imports `FormRecord(Current)` CSV rows from Google Sheets
  idempotently.
- `GET /api/v1/export/transactions.csv` — exports clean UTF-8 CSV of the unified ledger.
