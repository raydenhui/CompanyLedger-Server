package db

import (
	"fmt"
	"time"
)

type migration struct {
	version int
	sql     string
}

var migrations = []migration{
	{
		version: 1,
		sql: `
CREATE TABLE IF NOT EXISTS server_meta (
	key TEXT PRIMARY KEY,
	value TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS fc_settings (
	id INTEGER PRIMARY KEY CHECK (id = 1),
	fc_name TEXT NOT NULL DEFAULT 'Free Company',
	world TEXT NOT NULL DEFAULT '',
	default_loan_daily_bps INTEGER NOT NULL DEFAULT 1000,
	public_readonly INTEGER NOT NULL DEFAULT 0
);

INSERT OR IGNORE INTO fc_settings (id, fc_name, world, default_loan_daily_bps, public_readonly)
VALUES (1, 'Free Company', '', 1000, 0);

CREATE TABLE IF NOT EXISTS members (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	character_name TEXT NOT NULL UNIQUE COLLATE NOCASE,
	discord_user_id TEXT NOT NULL DEFAULT '',
	role TEXT NOT NULL DEFAULT 'member',
	is_active INTEGER NOT NULL DEFAULT 1,
	created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS transactions (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	tx_date TEXT NOT NULL,
	kind TEXT NOT NULL,
	category TEXT NOT NULL,
	scope TEXT NOT NULL,
	member_name TEXT NOT NULL DEFAULT '',
	amount_gil INTEGER NOT NULL,
	chest_flow_gil INTEGER NOT NULL,
	asset_impact_gil INTEGER NOT NULL,
	no_interest_days INTEGER NOT NULL DEFAULT 0,
	details TEXT NOT NULL DEFAULT '',
	source TEXT NOT NULL DEFAULT 'web',
	created_by TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	dedupe_key TEXT UNIQUE
);

CREATE INDEX IF NOT EXISTS idx_transactions_date_id ON transactions(tx_date, id);

CREATE TABLE IF NOT EXISTS chest_audits (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	audited_at TEXT NOT NULL,
	audit_date TEXT NOT NULL,
	audited_by TEXT NOT NULL,
	actual_gil INTEGER NOT NULL,
	expected_gil INTEGER NOT NULL,
	variance_gil INTEGER NOT NULL,
	status TEXT NOT NULL,
	notes TEXT NOT NULL DEFAULT '',
	source TEXT NOT NULL DEFAULT 'web'
);

CREATE INDEX IF NOT EXISTS idx_chest_audits_at ON chest_audits(audited_at DESC, id DESC);

CREATE TABLE IF NOT EXISTS gil_deltas (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	observed_at TEXT NOT NULL,
	previous_gil INTEGER NOT NULL,
	new_gil INTEGER NOT NULL,
	delta_gil INTEGER NOT NULL,
	observed_by TEXT NOT NULL DEFAULT '',
	note TEXT NOT NULL DEFAULT '',
	linked_transaction_id INTEGER REFERENCES transactions(id) ON DELETE SET NULL,
	UNIQUE(observed_at, previous_gil, new_gil)
);

CREATE TABLE IF NOT EXISTS submarines (
	slot_index INTEGER PRIMARY KEY,
	name TEXT NOT NULL,
	rank INTEGER NOT NULL DEFAULT 0,
	build_code TEXT NOT NULL DEFAULT '-',
	route_code TEXT NOT NULL DEFAULT '-',
	return_time_unix INTEGER NOT NULL DEFAULT 0,
	current_exp INTEGER NOT NULL DEFAULT 0,
	next_level_exp INTEGER NOT NULL DEFAULT 0,
	salvaged_accessories_gil INTEGER NOT NULL DEFAULT 0,
	total_vendor_gil INTEGER NOT NULL DEFAULT 0,
	est_gil_per_cycle INTEGER NOT NULL DEFAULT 0,
	notes TEXT NOT NULL DEFAULT '',
	updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS voyages (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	slot_index INTEGER NOT NULL,
	submarine_name TEXT NOT NULL,
	completed_at TEXT NOT NULL,
	return_time_unix INTEGER NOT NULL DEFAULT 0,
	route_code TEXT NOT NULL DEFAULT '-',
	salvaged_accessories_gil INTEGER NOT NULL DEFAULT 0,
	total_vendor_gil INTEGER NOT NULL DEFAULT 0,
	dedupe_key TEXT NOT NULL UNIQUE
);

CREATE INDEX IF NOT EXISTS idx_voyages_completed ON voyages(completed_at DESC, id DESC);

CREATE TABLE IF NOT EXISTS voyage_loot (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	voyage_id INTEGER NOT NULL REFERENCES voyages(id) ON DELETE CASCADE,
	item_id INTEGER NOT NULL,
	item_name TEXT NOT NULL,
	quantity INTEGER NOT NULL,
	vendor_price_each INTEGER NOT NULL,
	is_hq INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS stock_snapshots (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	captured_at TEXT NOT NULL,
	captured_by TEXT NOT NULL DEFAULT '',
	chest_mrm INTEGER NOT NULL,
	bag_mrm INTEGER NOT NULL,
	chest_ceruleum INTEGER NOT NULL,
	bag_ceruleum INTEGER NOT NULL,
	fc_credits INTEGER NOT NULL DEFAULT 0
);

CREATE INDEX IF NOT EXISTS idx_stock_captured ON stock_snapshots(captured_at DESC, id DESC);

CREATE TABLE IF NOT EXISTS api_keys (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	label TEXT NOT NULL,
	scope TEXT NOT NULL,
	key_prefix TEXT NOT NULL,
	key_hash TEXT NOT NULL UNIQUE,
	last_used_at TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	revoked_at TEXT NOT NULL DEFAULT ''
);

CREATE TABLE IF NOT EXISTS webhook_endpoints (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	name TEXT NOT NULL,
	url TEXT NOT NULL,
	notify_on_audit INTEGER NOT NULL DEFAULT 1,
	notify_on_tx INTEGER NOT NULL DEFAULT 1,
	notify_on_delta INTEGER NOT NULL DEFAULT 0,
	min_delta_gil INTEGER NOT NULL DEFAULT 100000,
	notify_on_sub_return INTEGER NOT NULL DEFAULT 0,
	created_at TEXT NOT NULL
);
`,
	},
	{
		version: 2,
		sql: `
CREATE TABLE IF NOT EXISTS users (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	username TEXT NOT NULL UNIQUE COLLATE NOCASE,
	password_hash TEXT NOT NULL,
	character_name TEXT NOT NULL DEFAULT '',
	role TEXT NOT NULL DEFAULT 'member',
	is_active INTEGER NOT NULL DEFAULT 1,
	session_version INTEGER NOT NULL DEFAULT 1,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL,
	last_login_at TEXT NOT NULL DEFAULT ''
);

CREATE INDEX IF NOT EXISTS idx_users_character_name ON users(character_name COLLATE NOCASE);
`,
	},
	{
		version: 3,
		sql: `
ALTER TABLE fc_settings ADD COLUMN savings_goal_name TEXT NOT NULL DEFAULT '';
ALTER TABLE fc_settings ADD COLUMN savings_goal_gil INTEGER NOT NULL DEFAULT 0;
ALTER TABLE fc_settings ADD COLUMN enable_submarines INTEGER NOT NULL DEFAULT 1;
ALTER TABLE fc_settings ADD COLUMN enable_loans INTEGER NOT NULL DEFAULT 1;
ALTER TABLE fc_settings ADD COLUMN enable_submissions INTEGER NOT NULL DEFAULT 1;
ALTER TABLE fc_settings ADD COLUMN enable_watchlist INTEGER NOT NULL DEFAULT 1;
ALTER TABLE fc_settings ADD COLUMN low_mrm_threshold INTEGER NOT NULL DEFAULT 200;
ALTER TABLE fc_settings ADD COLUMN low_ceruleum_threshold INTEGER NOT NULL DEFAULT 200;

ALTER TABLE transactions ADD COLUMN updated_at TEXT NOT NULL DEFAULT '';
ALTER TABLE transactions ADD COLUMN updated_by TEXT NOT NULL DEFAULT '';

CREATE TABLE IF NOT EXISTS pending_submissions (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	submitted_by_user_id INTEGER NOT NULL DEFAULT 0,
	submitted_by_name TEXT NOT NULL,
	tx_date TEXT NOT NULL,
	kind TEXT NOT NULL,
	category TEXT NOT NULL,
	scope TEXT NOT NULL,
	member_name TEXT NOT NULL DEFAULT '',
	amount_gil INTEGER NOT NULL,
	no_interest_days INTEGER NOT NULL DEFAULT 0,
	details TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL DEFAULT 'pending',
	reviewed_by TEXT NOT NULL DEFAULT '',
	reviewed_at TEXT NOT NULL DEFAULT '',
	review_note TEXT NOT NULL DEFAULT '',
	approved_transaction_id INTEGER REFERENCES transactions(id) ON DELETE SET NULL,
	created_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_pending_submissions_status ON pending_submissions(status, id DESC);

CREATE TABLE IF NOT EXISTS chest_resources (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	name TEXT NOT NULL UNIQUE COLLATE NOCASE,
	category TEXT NOT NULL DEFAULT 'Workshop',
	quantity INTEGER NOT NULL DEFAULT 0,
	target_quantity INTEGER NOT NULL DEFAULT 0,
	unit TEXT NOT NULL DEFAULT 'pcs',
	chest_tab TEXT NOT NULL DEFAULT '',
	notes TEXT NOT NULL DEFAULT '',
	updated_by TEXT NOT NULL DEFAULT '',
	updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS alert_state (
	alert_key TEXT PRIMARY KEY,
	fired_at TEXT NOT NULL
);
`,
	},
	{
		version: 4,
		sql: `
ALTER TABLE users ADD COLUMN discord_user_id TEXT NOT NULL DEFAULT '';
ALTER TABLE users ADD COLUMN discord_username TEXT NOT NULL DEFAULT '';
CREATE UNIQUE INDEX IF NOT EXISTS idx_users_discord_id ON users(discord_user_id) WHERE discord_user_id <> '';

CREATE TABLE IF NOT EXISTS discord_link_codes (
	code_hash TEXT PRIMARY KEY,
	subject TEXT NOT NULL,
	user_id INTEGER NOT NULL DEFAULT 0,
	created_at TEXT NOT NULL,
	expires_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_discord_link_codes_expires ON discord_link_codes(expires_at);
`,
	},
	{
		version: 5,
		sql: `
UPDATE transactions
SET kind = 'expense',
    scope = 'operating',
    category = 'Others',
    chest_flow_gil = -ABS(amount_gil),
    asset_impact_gil = -ABS(amount_gil),
    no_interest_days = 0,
    details = CASE WHEN TRIM(details) = '' THEN 'Legacy Loan' ELSE details END
WHERE kind = 'loan';

UPDATE transactions
SET kind = 'income',
    scope = 'operating',
    category = 'Others',
    chest_flow_gil = ABS(amount_gil),
    asset_impact_gil = ABS(amount_gil),
    no_interest_days = 0,
    details = CASE WHEN TRIM(details) = '' THEN 'Legacy Loan Repayment' ELSE details END
WHERE kind = 'repayment';

UPDATE pending_submissions
SET kind = 'expense',
    scope = 'operating',
    category = 'Others',
    no_interest_days = 0
WHERE kind = 'loan';

UPDATE pending_submissions
SET kind = 'income',
    scope = 'operating',
    category = 'Others',
    no_interest_days = 0
WHERE kind = 'repayment';
`,
	},
	{
		version: 6,
		sql: `
-- Rebuild fc_settings without CHECK (id = 1) to support multiple Free Companies,
-- management presets, privacy policies, and plugin telemetry handling options.
CREATE TABLE fc_settings_v6 (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	slug TEXT NOT NULL UNIQUE COLLATE NOCASE,
	fc_game_id TEXT NOT NULL DEFAULT '',
	fc_name TEXT NOT NULL DEFAULT 'Free Company',
	world TEXT NOT NULL DEFAULT '',
	preset TEXT NOT NULL DEFAULT 'simple_treasury',
	default_loan_daily_bps INTEGER NOT NULL DEFAULT 0,
	public_readonly INTEGER NOT NULL DEFAULT 0,
	privacy_mode TEXT NOT NULL DEFAULT 'open',
	savings_goal_name TEXT NOT NULL DEFAULT '',
	savings_goal_gil INTEGER NOT NULL DEFAULT 0,
	enable_member_banking INTEGER NOT NULL DEFAULT 0,
	enable_withdrawals INTEGER NOT NULL DEFAULT 0,
	enable_member_shares INTEGER NOT NULL DEFAULT 0,
	enable_submarines INTEGER NOT NULL DEFAULT 1,
	enable_loans INTEGER NOT NULL DEFAULT 0,
	enable_submissions INTEGER NOT NULL DEFAULT 1,
	enable_watchlist INTEGER NOT NULL DEFAULT 1,
	enable_chest_audits INTEGER NOT NULL DEFAULT 1,
	enable_balance_chart INTEGER NOT NULL DEFAULT 1,
	enable_expense_chart INTEGER NOT NULL DEFAULT 1,
	show_workshop_roi INTEGER NOT NULL DEFAULT 1,
	member_direct_submit INTEGER NOT NULL DEFAULT 1,
	require_withdrawal_approval INTEGER NOT NULL DEFAULT 1,
	auto_log_voyage_income INTEGER NOT NULL DEFAULT 0,
	delta_auto_audit_mode TEXT NOT NULL DEFAULT 'record_only',
	low_mrm_threshold INTEGER NOT NULL DEFAULT 200,
	low_ceruleum_threshold INTEGER NOT NULL DEFAULT 200,
	created_at TEXT NOT NULL DEFAULT ''
);

-- Preserve existing FC #1 with coop_bank mode so current deployments see zero regressions.
INSERT INTO fc_settings_v6 (
	id, slug, fc_game_id, fc_name, world, preset, default_loan_daily_bps,
	public_readonly, privacy_mode, savings_goal_name, savings_goal_gil,
	enable_member_banking, enable_withdrawals, enable_member_shares,
	enable_submarines, enable_loans, enable_submissions, enable_watchlist,
	enable_chest_audits, enable_balance_chart, enable_expense_chart,
	show_workshop_roi, member_direct_submit, require_withdrawal_approval,
	auto_log_voyage_income, delta_auto_audit_mode,
	low_mrm_threshold, low_ceruleum_threshold, created_at
)
SELECT
	id, 'default', '', fc_name, world, 'coop_bank', 0,
	public_readonly, 'open', savings_goal_name, savings_goal_gil,
	1, 1, 1,
	enable_submarines, 0, enable_submissions, enable_watchlist,
	1, 1, 1,
	1, 1, 1,
	0, 'record_only',
	low_mrm_threshold, low_ceruleum_threshold, ''
FROM fc_settings;

DROP TABLE fc_settings;
ALTER TABLE fc_settings_v6 RENAME TO fc_settings;
CREATE UNIQUE INDEX IF NOT EXISTS idx_fc_settings_game_id ON fc_settings(fc_game_id) WHERE fc_game_id <> '';

-- Rebuild tables whose PRIMARY KEY / UNIQUE constraints must include fc_id.
-- None of these tables are referenced by foreign keys.
CREATE TABLE members_v6 (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	fc_id INTEGER NOT NULL DEFAULT 1,
	character_name TEXT NOT NULL COLLATE NOCASE,
	discord_user_id TEXT NOT NULL DEFAULT '',
	role TEXT NOT NULL DEFAULT 'member',
	is_active INTEGER NOT NULL DEFAULT 1,
	created_at TEXT NOT NULL,
	UNIQUE(fc_id, character_name)
);
INSERT INTO members_v6 (id, fc_id, character_name, discord_user_id, role, is_active, created_at)
SELECT id, 1, character_name, discord_user_id, role, is_active, created_at FROM members;
DROP TABLE members;
ALTER TABLE members_v6 RENAME TO members;

CREATE TABLE gil_deltas_v6 (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	fc_id INTEGER NOT NULL DEFAULT 1,
	observed_at TEXT NOT NULL,
	previous_gil INTEGER NOT NULL,
	new_gil INTEGER NOT NULL,
	delta_gil INTEGER NOT NULL,
	observed_by TEXT NOT NULL DEFAULT '',
	note TEXT NOT NULL DEFAULT '',
	linked_transaction_id INTEGER REFERENCES transactions(id) ON DELETE SET NULL,
	UNIQUE(fc_id, observed_at, previous_gil, new_gil)
);
INSERT INTO gil_deltas_v6 (id, fc_id, observed_at, previous_gil, new_gil, delta_gil, observed_by, note, linked_transaction_id)
SELECT id, 1, observed_at, previous_gil, new_gil, delta_gil, observed_by, note, linked_transaction_id FROM gil_deltas;
DROP TABLE gil_deltas;
ALTER TABLE gil_deltas_v6 RENAME TO gil_deltas;

CREATE TABLE submarines_v6 (
	fc_id INTEGER NOT NULL DEFAULT 1,
	slot_index INTEGER NOT NULL,
	name TEXT NOT NULL,
	rank INTEGER NOT NULL DEFAULT 0,
	build_code TEXT NOT NULL DEFAULT '-',
	route_code TEXT NOT NULL DEFAULT '-',
	return_time_unix INTEGER NOT NULL DEFAULT 0,
	current_exp INTEGER NOT NULL DEFAULT 0,
	next_level_exp INTEGER NOT NULL DEFAULT 0,
	salvaged_accessories_gil INTEGER NOT NULL DEFAULT 0,
	total_vendor_gil INTEGER NOT NULL DEFAULT 0,
	est_gil_per_cycle INTEGER NOT NULL DEFAULT 0,
	notes TEXT NOT NULL DEFAULT '',
	updated_at TEXT NOT NULL,
	PRIMARY KEY (fc_id, slot_index)
);
INSERT INTO submarines_v6 (
	fc_id, slot_index, name, rank, build_code, route_code, return_time_unix,
	current_exp, next_level_exp, salvaged_accessories_gil, total_vendor_gil,
	est_gil_per_cycle, notes, updated_at
)
SELECT
	1, slot_index, name, rank, build_code, route_code, return_time_unix,
	current_exp, next_level_exp, salvaged_accessories_gil, total_vendor_gil,
	est_gil_per_cycle, notes, updated_at
FROM submarines;
DROP TABLE submarines;
ALTER TABLE submarines_v6 RENAME TO submarines;

CREATE TABLE chest_resources_v6 (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	fc_id INTEGER NOT NULL DEFAULT 1,
	name TEXT NOT NULL COLLATE NOCASE,
	category TEXT NOT NULL DEFAULT 'Workshop',
	quantity INTEGER NOT NULL DEFAULT 0,
	target_quantity INTEGER NOT NULL DEFAULT 0,
	unit TEXT NOT NULL DEFAULT 'pcs',
	chest_tab TEXT NOT NULL DEFAULT '',
	notes TEXT NOT NULL DEFAULT '',
	updated_by TEXT NOT NULL DEFAULT '',
	updated_at TEXT NOT NULL,
	UNIQUE(fc_id, name)
);
INSERT INTO chest_resources_v6 (
	id, fc_id, name, category, quantity, target_quantity, unit, chest_tab, notes, updated_by, updated_at
)
SELECT
	id, 1, name, category, quantity, target_quantity, unit, chest_tab, notes, updated_by, updated_at
FROM chest_resources;
DROP TABLE chest_resources;
ALTER TABLE chest_resources_v6 RENAME TO chest_resources;

-- Add fc_id via ALTER TABLE on remaining FC-scoped tables (preserves foreign keys on transactions & voyages).
ALTER TABLE transactions ADD COLUMN fc_id INTEGER NOT NULL DEFAULT 1;
ALTER TABLE chest_audits ADD COLUMN fc_id INTEGER NOT NULL DEFAULT 1;
ALTER TABLE voyages ADD COLUMN fc_id INTEGER NOT NULL DEFAULT 1;
ALTER TABLE stock_snapshots ADD COLUMN fc_id INTEGER NOT NULL DEFAULT 1;
ALTER TABLE pending_submissions ADD COLUMN fc_id INTEGER NOT NULL DEFAULT 1;
ALTER TABLE api_keys ADD COLUMN fc_id INTEGER NOT NULL DEFAULT 1;
ALTER TABLE webhook_endpoints ADD COLUMN fc_id INTEGER NOT NULL DEFAULT 1;

CREATE INDEX IF NOT EXISTS idx_transactions_fc_date ON transactions(fc_id, tx_date, id);
CREATE INDEX IF NOT EXISTS idx_audits_fc_at ON chest_audits(fc_id, audited_at DESC, id DESC);
CREATE INDEX IF NOT EXISTS idx_voyages_fc_completed ON voyages(fc_id, completed_at DESC, id DESC);
CREATE INDEX IF NOT EXISTS idx_stock_fc_captured ON stock_snapshots(fc_id, captured_at DESC, id DESC);
CREATE INDEX IF NOT EXISTS idx_pending_fc_status ON pending_submissions(fc_id, status, id DESC);

-- Editable per-FC income/expense categories.
CREATE TABLE IF NOT EXISTS fc_categories (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	fc_id INTEGER NOT NULL DEFAULT 1,
	kind TEXT NOT NULL,
	name TEXT NOT NULL COLLATE NOCASE,
	is_workshop_metric INTEGER NOT NULL DEFAULT 0,
	color TEXT NOT NULL DEFAULT '',
	sort_order INTEGER NOT NULL DEFAULT 0,
	is_archived INTEGER NOT NULL DEFAULT 0,
	UNIQUE(fc_id, kind, name)
);

INSERT OR IGNORE INTO fc_categories (fc_id, kind, name, is_workshop_metric, sort_order) VALUES
	(1, 'income', 'Submarines / Workshop', 1, 10),
	(1, 'income', 'Donations', 0, 20),
	(1, 'income', 'Market Board / Crafting', 0, 30),
	(1, 'income', 'Events & Giveaways', 0, 40),
	(1, 'income', 'Others', 0, 90),
	(1, 'expense', 'Submarines / Workshop', 1, 10),
	(1, 'expense', 'Housing', 0, 20),
	(1, 'expense', 'FC Buffs & Consumables', 0, 30),
	(1, 'expense', 'Events & Giveaways', 0, 40),
	(1, 'expense', 'Others', 0, 90);

-- Preserve any historical categories already recorded in FC #1 transactions.
INSERT OR IGNORE INTO fc_categories (fc_id, kind, name, is_workshop_metric, sort_order)
SELECT DISTINCT
	1,
	kind,
	TRIM(category),
	CASE WHEN LOWER(category) LIKE '%submarine%' OR LOWER(category) LIKE '%workshop%' THEN 1 ELSE 0 END,
	50
FROM transactions
WHERE kind IN ('income', 'expense') AND TRIM(category) <> '';

-- Configurable per-FC budget funds / savings goals.
CREATE TABLE IF NOT EXISTS fc_budget_funds (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	fc_id INTEGER NOT NULL DEFAULT 1,
	name TEXT NOT NULL,
	target_gil INTEGER NOT NULL DEFAULT 0,
	category_filter TEXT NOT NULL DEFAULT '',
	mode TEXT NOT NULL DEFAULT 'chest_balance',
	sort_order INTEGER NOT NULL DEFAULT 0,
	created_at TEXT NOT NULL DEFAULT ''
);

INSERT INTO fc_budget_funds (fc_id, name, target_gil, category_filter, mode, sort_order, created_at)
SELECT
	id,
	CASE WHEN TRIM(savings_goal_name) = '' THEN 'Savings Goal' ELSE TRIM(savings_goal_name) END,
	savings_goal_gil,
	'',
	'chest_balance',
	10,
	''
FROM fc_settings
WHERE savings_goal_gil > 0;
`,
	},
}

func (s *Store) migrate() error {
	if _, err := s.sql.Exec(`
		CREATE TABLE IF NOT EXISTS schema_migrations (
			version INTEGER PRIMARY KEY,
			applied_at TEXT NOT NULL
		);
	`); err != nil {
		return err
	}

	for _, m := range migrations {
		var exists int
		if err := s.sql.QueryRow(`SELECT COUNT(1) FROM schema_migrations WHERE version = ?`, m.version).Scan(&exists); err != nil {
			return err
		}
		if exists > 0 {
			continue
		}

		tx, err := s.sql.Begin()
		if err != nil {
			return err
		}
		if _, err := tx.Exec(m.sql); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("migration v%d: %w", m.version, err)
		}
		if _, err := tx.Exec(
			`INSERT INTO schema_migrations (version, applied_at) VALUES (?, ?)`,
			m.version,
			time.Now().Format(time.RFC3339),
		); err != nil {
			_ = tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}
