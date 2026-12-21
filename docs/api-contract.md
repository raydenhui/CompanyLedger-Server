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
  `user_id`, `username`, `character_name`, `discord_user_id`, `discord_username`, `fc_name`, `world`,
  `discord_oauth_enabled`, `public_readonly`, `registration_enabled`, `server_time`,
  `server_time_unix`, `server_tz`).
- `POST /api/v1/auth/setup` — first-run admin password + FC name setup (returns `409 Conflict` once initialized).
- `POST /api/v1/auth/login` — authenticates the built-in `admin` (empty or `admin` username) or any
  registered player/officer account (`username` + `password`).
- `POST /api/v1/auth/register` — self-registers a read-only `member` account when an invite code is
  active (`invite_code`, `username`, `password`, `character_name`).
- `PUT /api/v1/auth/profile` (signed-in session) — updates own `username` and bound `character_name`.
- `POST /api/v1/auth/password` (signed-in session) — verifies `current_password`, sets
  `new_password`, and rotates the session token version to invalidate older cookies.
- `POST /api/v1/auth/discord-link/code` (signed-in local session) — generates a 10-minute one-time
  code (`CL-LINK-XXXX-XXXX`, stored hashed in SQLite) to bind the user's Discord account via `/fc link`.
- `DELETE /api/v1/auth/discord-link` (signed-in local session) — unbinds the current user's Discord account.
- `GET /api/v1/auth/discord/login` & `GET /api/v1/auth/discord/callback` — Discord OAuth2 login flow
  (prioritizes accounts bound via `admin_discord_user_id` or `users.discord_user_id` before roster fallback).
- `POST /api/v1/auth/logout` — clear session cookie.
- `GET /api/v1/settings` & `PUT /api/v1/settings` (admin only) — configure FC name, home world,
  overdue daily interest rate, and public read-only toggle.
- `GET /api/v1/users`, `POST /api/v1/users`, `PUT /api/v1/users/{id}`, `DELETE /api/v1/users/{id}`
  (admin only) — list, create, update role/character/`discord_user_id`/active state/password, and delete player accounts.
- `GET /api/v1/invite-code`, `POST /api/v1/invite-code/rotate`, `DELETE /api/v1/invite-code`
  (admin only) — view, rotate, or disable the player registration invite code.
- `GET /api/v1/api-keys`, `POST /api/v1/api-keys`, `DELETE /api/v1/api-keys/{id}` (admin only) —
  manage scoped Bearer keys (`plugin_sync`, `discord_bot`, `readonly`); plaintext key is shown once
  on creation.
- `GET /api/v1/webhooks`, `POST /api/v1/webhooks`, `DELETE /api/v1/webhooks/{id}` (admin only) —
  manage outbound Discord webhooks (HTTPS Discord URLs only; masked URLs in responses).

## Discord Bot Profile Binding (`discord_bot` API Key or Admin)

- `POST /api/v1/discord/link/claim` — validates a one-time link code (`code`, `discord_user_id`,
  `discord_username`) and binds the Discord user uniquely to the owning profile (`409 Conflict` if
  already linked to a different profile).
- `DELETE /api/v1/discord/links/{discord_user_id}` — unbinds a Discord user ID from its linked profile.
- `GET /api/v1/discord/users/{discord_user_id}` — returns the bound profile (`username`,
  `character_name`, `role`, `is_active`) and live `CharacterSelfSummary` (deposits, withdrawals, pending submissions).
- `POST /api/v1/discord/submissions` — submits a pending ledger proposal on behalf of an active
  bound Discord user when `enable_submissions` is enabled (`created_by` / `member_name` automatically
  default to the bound character name).

## Overview & Personal Summary

- `GET /api/v1/overview`
  - Computes from SQLite (including toggleable `modules` flags and FC Savings Goal):
    - `total_assets_gil`, `chest_balance_gil`, `member_deposits_gil`, `member_withdrawals_gil`
    - `operating_income_gil`, `operating_expense_gil`, `net_operating_gil`
    - `housing_expense_gil`, `sub_net_gil`
    - `savings_goal_name`, `savings_goal_gil`, `pending_submissions_count`, `modules`
    - `latest_audit` (`audited_at`, `audited_by`, `actual_gil`, `expected_gil`, `variance_gil`, `status`)
    - `reconciliation_ok` (boolean verifying `deposits + net_operating == total_assets == chest_balance`)
- `GET /api/v1/me/summary` (signed-in session) — returns bound character summary (`member` totals,
  recent matching transactions, and `pending_submissions` count).

## Members

- `GET /api/v1/members`
  - Returns member list (`is_active`, deposit totals, withdrawal totals, share %).
- `POST /api/v1/members` — create, edit, or archive/restore FC member roster entries.
- `DELETE /api/v1/members/{id}` — remove a member roster entry (officers cannot remove admins).

## Transactions & Member Submissions

- `GET /api/v1/transactions?limit=50&offset=0&kind=&scope=&since_id=`
  - Replaces `Ledger` and `FormRecord(Current)` polling. Supports `since_id` cursor so `fcfinance`
    can fetch only newly created transactions.
- `POST /api/v1/transactions` — creates a ledger transaction (`deposit`, `withdrawal`/`withdraw`,
  `income`, `expense`, optional `pass_through` scope and optional `delta_id`
  link). Withdrawals are capped at the member's net deposited balance (`deposits - withdrawals`).
- `PUT /api/v1/transactions/{id}` (officer/admin only) — updates an existing transaction in place and
  recomputes chronological running chest balances.
- `DELETE /api/v1/transactions/{id}` (officer/admin only) — deletes a transaction and recomputes balances.
- `GET /api/v1/submissions`, `POST /api/v1/submissions`, `POST /api/v1/submissions/{id}/approve`,
  `POST /api/v1/submissions/{id}/reject`, `DELETE /api/v1/submissions/{id}` — member self-service
  proposal queue when `enable_submissions` is enabled (officers/admin approve or reject; submitters
  can withdraw pending entries).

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
    `net_profit_gil`, `roi_percent`), latest 1–4 `SubmarineSlot` rows, latest `stock_snapshots`
    row (`chest_mrm`, `bag_mrm`, `full_repairs_left`, `chest_ceruleum`, `bag_ceruleum`, `fc_credits`),
    and recent voyage logs.
- `PUT /api/v1/submarines/sync` (plugin telemetry)
  - Called by `CompanyLedger` when entering the Company Workshop or clicking sync; upserts slots
    `1..4`, appends deduplicated `voyages`, and records changed `stock_snapshots`.
- `PUT /api/v1/submarines/{slot}` & `DELETE /api/v1/submarines/{slot}` (Web UI / Discord)
  - Manually create, update, dispatch (`duration_minutes` or `return_time_unix`), or clear fleet slot `1..4`.
- `POST /api/v1/submarines/{slot}/voyage` (Web UI / Discord)
  - Manually record a completed voyage, optionally post salvage Gil to treasury income (`log_income`),
    and optionally re-dispatch the slot (`next_duration_minutes`).
- `POST /api/v1/stock` (Web UI / Discord)
  - Manually set or adjust (`delta_mrm`, `delta_ceruleum`, `delta_fc_credits`) workshop consumables
    with an optional `expense_gil` entry.
- `GET /api/v1/voyages?limit=50`
  - Returns historical submersible voyages, salvaged accessory Gil, total vendor Gil, and itemized
    loot drops for route analytics.

## FC Chest Resource Watchlist

- `GET /api/v1/resources`, `POST /api/v1/resources`, `PUT /api/v1/resources/{id}`,
  `DELETE /api/v1/resources/{id}` — track buffs, Thavnairian Onions, submarine parts, and shared
  consumables in the Company Chest (supports `delta_quantity` +/-1 adjustments).

## Multi-FC Workspaces, Presets, Categories & Budget Funds

Select the active Free Company workspace on any endpoint via `X-FC-ID` (numeric ID or slug),
`X-FC-Game-ID` (in-game FFXIV FC ID), or `?fc_id=`. Single-FC API keys (`fc_id > 0`) are locked to
their assigned workspace and return `403 Forbidden` if a caller targets a different FC. Multi-FC keys
(`fc_id = 0`) can target any workspace.

- `GET /api/v1/fcs` — list accessible Free Company workspaces (guests see only `public_readonly` FCs).
- `POST /api/v1/fcs` (admin only) — create a workspace (`fc_name`, `world`, `fc_game_id`, `preset`).
- `DELETE /api/v1/fcs/{id}` (admin only) — delete a secondary workspace and all scoped rows (refuses deleting the last FC).
- `GET /api/v1/categories` — list active income/expense categories for the active FC (`?include_archived=true` optional).
- `POST /api/v1/categories`, `PUT /api/v1/categories/{id}`, `DELETE /api/v1/categories/{id}` (admin only) — manage categories (deletes archive categories that are referenced by existing transactions).
- `GET /api/v1/funds`, `POST /api/v1/funds`, `PUT /api/v1/funds/{id}`, `DELETE /api/v1/funds/{id}` (admin only) — manage configurable budget fund/goal cards (`chest_balance`, `donations`, `category_net`, `category_expense`).

## Import & Export

- `POST /api/v1/import/csv` (admin only) — auto-detects and imports either standard CSV (`Date,Type,Category,Member,Amount,Details`) or legacy 27-column `FormRecord(Current)` CSV rows idempotently.
- `POST /api/v1/import/local-json` (admin only) — imports standalone `CompanyLedger` plugin `LocalLedgerData` JSON backups idempotently.
- `GET /api/v1/export/transactions.csv` — exports clean UTF-8 CSV of the unified ledger (restricted in `private_members` and `officers_only` modes for regular members).
- `GET /api/v1/export/sample.csv` (unauthenticated) — downloads a starter standard CSV template.
