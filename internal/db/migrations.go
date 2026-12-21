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
