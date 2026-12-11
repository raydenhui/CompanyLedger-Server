# API Contract (`/api/v1`)

`CompanyLedger-Server` exposes one versioned JSON REST API shared by:

1. The embedded **Web UI** (session cookie via Discord OAuth2 or local admin password)
2. The **`CompanyLedger` Dalamud plugin** (`Authorization: Bearer <api_key>`, scope `plugin_sync`)
3. The **`nedyaR-cogs/fcfinance` Discord cog** (`Authorization: Bearer <api_key>`, scope `discord_bot`)

All timestamps use RFC 3339 UTC strings (`2026-12-11T09:00:00Z`), dates use `YYYY-MM-DD`, and Gil
amounts are signed/unsigned 64-bit integers.

## Health & Metadata

- `GET /api/v1/health` (unauthenticated)
  - Returns `{ "status": "ok", "version": "...", "db": "ok" }`.

## Authentication & API Keys

- `GET /api/v1/auth/me` — current session state (`authenticated`, `setup_required`, `role`, `fc_name`, `discord_oauth_enabled`, `public_readonly`).
- `POST /api/v1/auth/setup` — first-run admin password + FC name setup (returns `409 Conflict` once initialized).
- `POST /api/v1/auth/login` — local admin login.
- `GET /api/v1/auth/discord/login` & `GET /api/v1/auth/discord/callback` — Discord OAuth2 login flow.
- `POST /api/v1/auth/logout` — clear session cookie.
- `GET /api/v1/settings` & `PUT /api/v1/settings` — configure FC name, home world, overdue daily interest rate, and public read-only toggle.
- `GET /api/v1/api-keys`, `POST /api/v1/api-keys`, `DELETE /api/v1/api-keys/{id}` — manage
  scoped Bearer keys (`plugin_sync`, `discord_bot`, `readonly`); plaintext key is shown once on
  creation.
- `GET /api/v1/webhooks`, `POST /api/v1/webhooks`, `DELETE /api/v1/webhooks/{id}` — manage outbound Discord webhooks (masked URLs in responses).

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
  - Returns fleet ROI (`capex_gil`, `revenue_gil`, `net_profit_gil`, `roi_percent`), latest 1–4
    `SubmarineSnapshot` rows, latest `stock_snapshots` row (`chest_mrm`, `bag_mrm`,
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
