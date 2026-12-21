package db

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/raydenhui/CompanyLedger-Server/internal/domain"
)

var (
	ErrNotFound            = errors.New("not found")
	ErrConflict            = errors.New("conflict")
	ErrExpired             = errors.New("expired")
	ErrInsufficientBalance = errors.New("insufficient balance")
)

func formatGilCommas(n int64) string {
	neg := n < 0
	if neg {
		n = -n
	}
	s := fmt.Sprintf("%d", n)
	if len(s) <= 3 {
		if neg {
			return "-" + s
		}
		return s
	}
	var b strings.Builder
	if neg {
		b.WriteByte('-')
	}
	rem := len(s) % 3
	if rem == 0 {
		rem = 3
	}
	b.WriteString(s[:rem])
	for i := rem; i < len(s); i += 3 {
		b.WriteByte(',')
		b.WriteString(s[i : i+3])
	}
	return b.String()
}

func insufficientBalanceError(member string, available, requested int64) error {
	return fmt.Errorf(
		"%w: %s has %s Gil available to withdraw (requested %s Gil)",
		ErrInsufficientBalance,
		strings.TrimSpace(member),
		formatGilCommas(max(0, available)),
		formatGilCommas(requested),
	)
}

func memberDepositBalanceTx(tx *sql.Tx, fcID int64, memberName string, excludeTxID int64) (int64, error) {
	var bal int64
	err := tx.QueryRow(`
		SELECT COALESCE(SUM(CASE kind WHEN 'deposit' THEN amount_gil WHEN 'withdrawal' THEN -amount_gil ELSE 0 END), 0)
		FROM transactions
		WHERE fc_id = ? AND LOWER(TRIM(member_name)) = LOWER(TRIM(?)) AND id <> ?
	`, fcID, memberName, excludeTxID).Scan(&bal)
	return bal, err
}

func pendingWithdrawalTotalTx(tx *sql.Tx, fcID int64, memberName string) (int64, error) {
	var total int64
	err := tx.QueryRow(`
		SELECT COALESCE(SUM(amount_gil), 0)
		FROM pending_submissions
		WHERE fc_id = ? AND status = 'pending' AND kind = 'withdrawal' AND LOWER(TRIM(member_name)) = LOWER(TRIM(?))
	`, fcID, memberName).Scan(&total)
	return total, err
}

// EnsureSessionSecret loads or generates a persistent HMAC signing secret.
func (s *Store) EnsureSessionSecret(envOverride string) (string, error) {
	if envOverride != "" {
		return envOverride, nil
	}
	var existing string
	err := s.sql.QueryRow(`SELECT value FROM server_meta WHERE key = 'session_secret'`).Scan(&existing)
	if err == nil && existing != "" {
		return existing, nil
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", err
	}
	secret, err := domain.GenerateRandomHex(32)
	if err != nil {
		return "", err
	}
	_, err = s.sql.Exec(
		`INSERT INTO server_meta (key, value) VALUES ('session_secret', ?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`,
		secret,
	)
	return secret, err
}

// GetAdminPasswordHash returns the bcrypt admin password hash or empty if unset.
func (s *Store) GetAdminPasswordHash() (string, error) {
	var val string
	err := s.sql.QueryRow(`SELECT value FROM server_meta WHERE key = 'admin_password_hash'`).Scan(&val)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return val, err
}

// SetAdminPasswordHash stores the bcrypt password hash in server_meta.
func (s *Store) SetAdminPasswordHash(hash string) error {
	_, err := s.sql.Exec(
		`INSERT INTO server_meta (key, value) VALUES ('admin_password_hash', ?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`,
		hash,
	)
	return err
}

// GetSettings returns the current FC settings for this store's active FC.
func (s *Store) GetSettings() (domain.FCSettings, error) {
	return s.GetFCByID(s.FCID())
}

// UpdateSettings updates fc_settings for this store's active FC.
func (s *Store) UpdateSettings(in domain.FCSettings) (domain.FCSettings, error) {
	name := strings.TrimSpace(in.FCName)
	if name == "" {
		name = "Free Company"
	}
	preset := strings.ToLower(strings.TrimSpace(in.Preset))
	if !domain.ValidPreset(preset) {
		preset = domain.PresetSimpleTreasury
	}
	privacy := strings.ToLower(strings.TrimSpace(in.PrivacyMode))
	if !domain.ValidPrivacyMode(privacy) {
		privacy = domain.PrivacyOpen
	}
	deltaMode := strings.ToLower(strings.TrimSpace(in.DeltaAutoAuditMode))
	if !domain.ValidDeltaAutoAuditMode(deltaMode) {
		deltaMode = domain.DeltaModeRecordOnly
	}
	goalGil := in.SavingsGoalGil
	if goalGil < 0 {
		goalGil = 0
	} else if goalGil > 100_000_000_000 {
		goalGil = 100_000_000_000
	}
	mrmThresh := clampStock(in.LowMRMThreshold, 99999)
	cerThresh := clampStock(in.LowCeruleumThreshold, 99999)

	_, err := s.sql.Exec(`
		UPDATE fc_settings
		SET fc_game_id = ?, fc_name = ?, world = ?, preset = ?, default_loan_daily_bps = 0,
		    public_readonly = ?, privacy_mode = ?,
		    savings_goal_name = ?, savings_goal_gil = ?,
		    enable_member_banking = ?, enable_withdrawals = ?, enable_member_shares = ?,
		    enable_submarines = ?, enable_loans = 0, enable_submissions = ?, enable_watchlist = ?,
		    enable_chest_audits = ?, enable_balance_chart = ?, enable_expense_chart = ?,
		    show_workshop_roi = ?, member_direct_submit = ?, require_withdrawal_approval = ?,
		    auto_log_voyage_income = ?, delta_auto_audit_mode = ?,
		    low_mrm_threshold = ?, low_ceruleum_threshold = ?
		WHERE id = ?
	`, strings.TrimSpace(in.FCGameID), name, strings.TrimSpace(in.World), preset,
		btoi(in.PublicReadOnly), privacy,
		strings.TrimSpace(in.SavingsGoalName), goalGil,
		btoi(in.EnableMemberBanking), btoi(in.EnableWithdrawals), btoi(in.EnableMemberShares),
		btoi(in.EnableSubmarines), btoi(in.EnableSubmissions), btoi(in.EnableWatchlist),
		btoi(in.EnableChestAudits), btoi(in.EnableBalanceChart), btoi(in.EnableExpenseChart),
		btoi(in.ShowWorkshopROI), btoi(in.MemberDirectSubmit), btoi(in.RequireWithdrawalApproval),
		btoi(in.AutoLogVoyageIncome), deltaMode,
		mrmThresh, cerThresh, s.FCID())
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return domain.FCSettings{}, ErrConflict
		}
		return domain.FCSettings{}, err
	}
	return s.GetSettings()
}

// SeedDefaultsIfEmpty applies env FC name & public_readonly on fresh DB initialization.
func (s *Store) SeedDefaultsIfEmpty(fcName string, publicReadOnly bool, adminPassword string) error {
	var seeded string
	err := s.sql.QueryRow(`SELECT value FROM server_meta WHERE key = 'env_seeded'`).Scan(&seeded)
	if err == nil && seeded == "1" {
		return nil
	}
	cur, err := s.GetSettings()
	if err != nil {
		return err
	}
	if fcName != "" && cur.FCName == "Free Company" {
		cur.FCName = fcName
	}
	if publicReadOnly {
		cur.PublicReadOnly = true
	}
	if _, err := s.UpdateSettings(cur); err != nil {
		return err
	}
	if adminPassword != "" {
		existingHash, err := s.GetAdminPasswordHash()
		if err != nil {
			return err
		}
		if existingHash == "" {
			hash, err := domain.HashPassword(adminPassword)
			if err != nil {
				return err
			}
			if err := s.SetAdminPasswordHash(hash); err != nil {
				return err
			}
		}
	}
	_, err = s.sql.Exec(`INSERT OR REPLACE INTO server_meta (key, value) VALUES ('env_seeded', '1')`)
	return err
}

// ListOrderedTransactions returns all transactions for the active FC ordered chronologically with running balances.
func (s *Store) ListOrderedTransactions() ([]domain.Transaction, error) {
	rows, err := s.sql.Query(`
		SELECT id, tx_date, kind, category, scope, member_name, amount_gil, chest_flow_gil,
		       asset_impact_gil, details, source, created_by, created_at,
		       updated_at, updated_by
		FROM transactions
		WHERE fc_id = ?
		ORDER BY tx_date ASC, id ASC
	`, s.FCID())
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	loc := s.location()
	var txs []domain.Transaction
	for rows.Next() {
		var t domain.Transaction
		if err := rows.Scan(
			&t.ID, &t.TxDate, &t.Kind, &t.Category, &t.Scope, &t.MemberName,
			&t.AmountGil, &t.ChestFlowGil, &t.AssetImpactGil,
			&t.Details, &t.Source, &t.CreatedBy, &t.CreatedAt,
			&t.UpdatedAt, &t.UpdatedBy,
		); err != nil {
			return nil, err
		}
		t.CreatedAt = domain.NormalizeTimestampToLocation(t.CreatedAt, loc)
		t.UpdatedAt = domain.NormalizeTimestampToLocation(t.UpdatedAt, loc)
		txs = append(txs, t)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return domain.ComputeRunningBalances(txs), nil
}

// CreateTransaction inserts a normalized transaction and optionally links a gil_delta row.
func (s *Store) CreateTransaction(tx domain.Transaction, linkDeltaID *int64) (domain.Transaction, error) {
	dbTx, err := s.sql.Begin()
	if err != nil {
		return domain.Transaction{}, err
	}
	defer func() { _ = dbTx.Rollback() }()

	if tx.Kind == "withdrawal" {
		avail, err := memberDepositBalanceTx(dbTx, s.FCID(), tx.MemberName, 0)
		if err != nil {
			return domain.Transaction{}, err
		}
		if tx.AmountGil > avail {
			return domain.Transaction{}, insufficientBalanceError(tx.MemberName, avail, tx.AmountGil)
		}
	}

	var dedupe any
	if tx.DedupeKey != "" {
		dedupe = tx.DedupeKey
	}

	res, err := dbTx.Exec(`
		INSERT INTO transactions
		(fc_id, tx_date, kind, category, scope, member_name, amount_gil, chest_flow_gil,
		 asset_impact_gil, no_interest_days, details, source, created_by, created_at, dedupe_key)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, 0, ?, ?, ?, ?, ?)
	`, s.FCID(), tx.TxDate, tx.Kind, tx.Category, tx.Scope, tx.MemberName, tx.AmountGil,
		tx.ChestFlowGil, tx.AssetImpactGil, tx.Details,
		tx.Source, tx.CreatedBy, tx.CreatedAt, dedupe)
	if err != nil {
		return domain.Transaction{}, err
	}

	id, err := res.LastInsertId()
	if err != nil {
		return domain.Transaction{}, err
	}
	tx.ID = id

	if tx.MemberName != "" {
		_, _ = dbTx.Exec(`
			INSERT OR IGNORE INTO members (fc_id, character_name, discord_user_id, role, is_active, created_at)
			VALUES (?, ?, '', 'member', 1, ?)
		`, s.FCID(), tx.MemberName, tx.CreatedAt)
	}

	if linkDeltaID != nil && *linkDeltaID > 0 {
		if _, err := dbTx.Exec(`UPDATE gil_deltas SET linked_transaction_id = ? WHERE id = ? AND fc_id = ?`, id, *linkDeltaID, s.FCID()); err != nil {
			return domain.Transaction{}, err
		}
	}

	if err := dbTx.Commit(); err != nil {
		return domain.Transaction{}, err
	}
	return tx, nil
}

// ImportTransactions inserts parsed transactions idempotently using dedupe_key.
func (s *Store) ImportTransactions(txs []domain.Transaction) (imported int, skipped int, err error) {
	dbTx, err := s.sql.Begin()
	if err != nil {
		return 0, 0, err
	}
	defer func() { _ = dbTx.Rollback() }()

	stmt, err := dbTx.Prepare(`
		INSERT OR IGNORE INTO transactions
		(fc_id, tx_date, kind, category, scope, member_name, amount_gil, chest_flow_gil,
		 asset_impact_gil, no_interest_days, details, source, created_by, created_at, dedupe_key)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, 0, ?, ?, ?, ?, ?)
	`)
	if err != nil {
		return 0, 0, err
	}
	defer stmt.Close()

	memberStmt, err := dbTx.Prepare(`
		INSERT OR IGNORE INTO members (fc_id, character_name, discord_user_id, role, is_active, created_at)
		VALUES (?, ?, '', 'member', 1, ?)
	`)
	if err != nil {
		return 0, 0, err
	}
	defer memberStmt.Close()

	checkedMembers := make(map[string]string)
	for _, t := range txs {
		var dedupe any
		if t.DedupeKey != "" {
			dedupe = fmt.Sprintf("fc%d:%s", s.FCID(), t.DedupeKey)
		}
		res, err := stmt.Exec(
			s.FCID(), t.TxDate, t.Kind, t.Category, t.Scope, t.MemberName, t.AmountGil,
			t.ChestFlowGil, t.AssetImpactGil, t.Details,
			t.Source, t.CreatedBy, t.CreatedAt, dedupe,
		)
		if err != nil {
			return 0, 0, err
		}
		n, _ := res.RowsAffected()
		if n > 0 {
			imported++
			if t.MemberName != "" {
				_, _ = memberStmt.Exec(s.FCID(), t.MemberName, t.CreatedAt)
				if t.Kind == "withdrawal" {
					key := strings.ToLower(strings.TrimSpace(t.MemberName))
					if _, exists := checkedMembers[key]; !exists {
						checkedMembers[key] = strings.TrimSpace(t.MemberName)
					}
				}
			}
		} else {
			skipped++
		}
	}

	if len(checkedMembers) > 0 {
		keys := make([]string, 0, len(checkedMembers))
		for k := range checkedMembers {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			displayName := checkedMembers[k]
			bal, err := memberDepositBalanceTx(dbTx, s.FCID(), displayName, 0)
			if err != nil {
				return 0, 0, err
			}
			if bal < 0 {
				return 0, 0, fmt.Errorf(
					"%w: imported withdrawals for %s exceed total deposits by %s Gil",
					ErrInsufficientBalance,
					displayName,
					formatGilCommas(-bal),
				)
			}
		}
	}

	if err := dbTx.Commit(); err != nil {
		return 0, 0, err
	}
	return imported, skipped, nil
}

// UpdateTransaction modifies an existing ledger entry and stamps updated_at/updated_by.
func (s *Store) UpdateTransaction(id int64, tx domain.Transaction, actor string, now time.Time) (domain.Transaction, error) {
	dbTx, err := s.sql.Begin()
	if err != nil {
		return domain.Transaction{}, err
	}
	defer func() { _ = dbTx.Rollback() }()

	var oldKind, oldMember string
	err = dbTx.QueryRow(`SELECT kind, member_name FROM transactions WHERE id = ? AND fc_id = ?`, id, s.FCID()).Scan(&oldKind, &oldMember)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Transaction{}, ErrNotFound
	}
	if err != nil {
		return domain.Transaction{}, err
	}

	if tx.Kind == "withdrawal" {
		avail, err := memberDepositBalanceTx(dbTx, s.FCID(), tx.MemberName, id)
		if err != nil {
			return domain.Transaction{}, err
		}
		if tx.AmountGil > avail {
			return domain.Transaction{}, insufficientBalanceError(tx.MemberName, avail, tx.AmountGil)
		}
	}
	if oldKind == "deposit" {
		availOld, err := memberDepositBalanceTx(dbTx, s.FCID(), oldMember, id)
		if err != nil {
			return domain.Transaction{}, err
		}
		postOld := availOld
		if strings.EqualFold(strings.TrimSpace(tx.MemberName), strings.TrimSpace(oldMember)) {
			if tx.Kind == "deposit" {
				postOld += tx.AmountGil
			} else if tx.Kind == "withdrawal" {
				postOld -= tx.AmountGil
			}
		}
		if postOld < 0 {
			return domain.Transaction{}, fmt.Errorf(
				"%w: updating deposit for %s would leave withdrawn balance negative (%s Gil)",
				ErrInsufficientBalance,
				strings.TrimSpace(oldMember),
				formatGilCommas(postOld),
			)
		}
	}

	updatedAt := now.In(s.location()).Format(time.RFC3339)
	cleanActor := strings.TrimSpace(actor)
	res, err := dbTx.Exec(`
		UPDATE transactions
		SET tx_date = ?, kind = ?, category = ?, scope = ?, member_name = ?,
		    amount_gil = ?, chest_flow_gil = ?, asset_impact_gil = ?,
		    no_interest_days = 0, details = ?, updated_at = ?, updated_by = ?
		WHERE id = ? AND fc_id = ?
	`, tx.TxDate, tx.Kind, tx.Category, tx.Scope, tx.MemberName,
		tx.AmountGil, tx.ChestFlowGil, tx.AssetImpactGil,
		tx.Details, updatedAt, cleanActor, id, s.FCID())
	if err != nil {
		return domain.Transaction{}, err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return domain.Transaction{}, ErrNotFound
	}
	if tx.MemberName != "" {
		_, _ = dbTx.Exec(`
			INSERT OR IGNORE INTO members (fc_id, character_name, discord_user_id, role, is_active, created_at)
			VALUES (?, ?, '', 'member', 1, ?)
		`, s.FCID(), tx.MemberName, updatedAt)
	}
	if err := dbTx.Commit(); err != nil {
		return domain.Transaction{}, err
	}

	ordered, err := s.ListOrderedTransactions()
	if err != nil {
		return domain.Transaction{}, err
	}
	for _, item := range ordered {
		if item.ID == id {
			return item, nil
		}
	}
	return domain.Transaction{}, ErrNotFound
}

// DeleteTransaction deletes a transaction by ID unless doing so would overdraw a member's deposits.
func (s *Store) DeleteTransaction(id int64) error {
	dbTx, err := s.sql.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = dbTx.Rollback() }()

	var kind, memberName string
	err = dbTx.QueryRow(`SELECT kind, member_name FROM transactions WHERE id = ? AND fc_id = ?`, id, s.FCID()).Scan(&kind, &memberName)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if kind == "deposit" {
		postBal, err := memberDepositBalanceTx(dbTx, s.FCID(), memberName, id)
		if err != nil {
			return err
		}
		if postBal < 0 {
			return fmt.Errorf(
				"%w: deleting deposit for %s would leave withdrawn balance negative (%s Gil)",
				ErrInsufficientBalance,
				strings.TrimSpace(memberName),
				formatGilCommas(postBal),
			)
		}
	}

	res, err := dbTx.Exec(`DELETE FROM transactions WHERE id = ? AND fc_id = ?`, id, s.FCID())
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return dbTx.Commit()
}

// ListMembers returns all members for the active FC ordered by character name.
func (s *Store) ListMembers() ([]domain.Member, error) {
	rows, err := s.sql.Query(`
		SELECT id, character_name, discord_user_id, role, is_active, created_at
		FROM members WHERE fc_id = ? ORDER BY character_name ASC
	`, s.FCID())
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	loc := s.location()
	var out []domain.Member
	for rows.Next() {
		var m domain.Member
		var active int
		if err := rows.Scan(&m.ID, &m.CharacterName, &m.DiscordUserID, &m.Role, &active, &m.CreatedAt); err != nil {
			return nil, err
		}
		m.IsActive = active != 0
		m.CreatedAt = domain.NormalizeTimestampToLocation(m.CreatedAt, loc)
		out = append(out, m)
	}
	return out, rows.Err()
}

// GetMemberByID looks up a member by ID within the active FC.
func (s *Store) GetMemberByID(id int64) (*domain.Member, error) {
	var m domain.Member
	var active int
	err := s.sql.QueryRow(`
		SELECT id, character_name, discord_user_id, role, is_active, created_at
		FROM members WHERE id = ? AND fc_id = ? LIMIT 1
	`, id, s.FCID()).Scan(&m.ID, &m.CharacterName, &m.DiscordUserID, &m.Role, &active, &m.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	m.IsActive = active != 0
	m.CreatedAt = domain.NormalizeTimestampToLocation(m.CreatedAt, s.location())
	return &m, nil
}

// GetMemberByName looks up a member by case-insensitive character name within the active FC.
func (s *Store) GetMemberByName(name string) (*domain.Member, error) {
	var m domain.Member
	var active int
	err := s.sql.QueryRow(`
		SELECT id, character_name, discord_user_id, role, is_active, created_at
		FROM members WHERE fc_id = ? AND character_name = ? LIMIT 1
	`, s.FCID(), strings.TrimSpace(name)).Scan(&m.ID, &m.CharacterName, &m.DiscordUserID, &m.Role, &active, &m.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	m.IsActive = active != 0
	m.CreatedAt = domain.NormalizeTimestampToLocation(m.CreatedAt, s.location())
	return &m, nil
}

// FindMemberByDiscordID looks up an active FC member by Discord snowflake ID within the active FC.
func (s *Store) FindMemberByDiscordID(discordID string) (*domain.Member, error) {
	if strings.TrimSpace(discordID) == "" {
		return nil, nil
	}
	var m domain.Member
	var active int
	err := s.sql.QueryRow(`
		SELECT id, character_name, discord_user_id, role, is_active, created_at
		FROM members WHERE fc_id = ? AND discord_user_id = ? LIMIT 1
	`, s.FCID(), strings.TrimSpace(discordID)).Scan(&m.ID, &m.CharacterName, &m.DiscordUserID, &m.Role, &active, &m.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	m.IsActive = active != 0
	m.CreatedAt = domain.NormalizeTimestampToLocation(m.CreatedAt, s.location())
	return &m, nil
}

// UpsertMember inserts or updates a member roster record within the active FC.
func (s *Store) UpsertMember(name, discordUserID, role string, isActive bool, now time.Time) (domain.Member, error) {
	cleanName, err := domain.ValidateCharacterName(name, true)
	if err != nil {
		return domain.Member{}, errors.New("character_name is required and must be valid")
	}
	cleanRole := strings.ToLower(strings.TrimSpace(role))
	switch cleanRole {
	case "admin", "officer", "member":
	case "":
		cleanRole = "member"
	default:
		return domain.Member{}, fmt.Errorf("invalid role %q", role)
	}
	activeVal := 0
	if isActive {
		activeVal = 1
	}

	_, err = s.sql.Exec(`
		INSERT INTO members (fc_id, character_name, discord_user_id, role, is_active, created_at)
		VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT(fc_id, character_name) DO UPDATE SET
			discord_user_id = CASE WHEN excluded.discord_user_id <> '' THEN excluded.discord_user_id ELSE members.discord_user_id END,
			role = excluded.role,
			is_active = excluded.is_active
	`, s.FCID(), cleanName, strings.TrimSpace(discordUserID), cleanRole, activeVal, now.Format(time.RFC3339))
	if err != nil {
		return domain.Member{}, err
	}

	var m domain.Member
	var active int
	err = s.sql.QueryRow(`
		SELECT id, character_name, discord_user_id, role, is_active, created_at
		FROM members WHERE fc_id = ? AND character_name = ?
	`, s.FCID(), cleanName).Scan(&m.ID, &m.CharacterName, &m.DiscordUserID, &m.Role, &active, &m.CreatedAt)
	m.IsActive = active != 0
	m.CreatedAt = domain.NormalizeTimestampToLocation(m.CreatedAt, s.location())
	return m, err
}

// DeleteMember removes a member record by ID within the active FC.
func (s *Store) DeleteMember(id int64) error {
	res, err := s.sql.Exec(`DELETE FROM members WHERE id = ? AND fc_id = ?`, id, s.FCID())
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// RecordChestAudit computes expected chest balance from ledger transactions and saves an append-only audit.
func (s *Store) RecordChestAudit(req domain.ChestAuditCreateRequest, fallbackActor string, now time.Time) (domain.ChestAudit, error) {
	if req.ActualGil < 0 || req.ActualGil > 100_000_000_000 {
		return domain.ChestAudit{}, errors.New("actual_gil must be between 0 and 100,000,000,000")
	}
	auditDate, err := domain.NormalizeDate(req.AuditDate, now)
	if err != nil {
		return domain.ChestAudit{}, err
	}

	var expected int64
	if err := s.sql.QueryRow(`SELECT COALESCE(SUM(chest_flow_gil), 0) FROM transactions WHERE fc_id = ?`, s.FCID()).Scan(&expected); err != nil {
		return domain.ChestAudit{}, err
	}

	variance := req.ActualGil - expected
	status := "Matched"
	if variance != 0 {
		status = "Variance"
	}

	auditedBy := strings.TrimSpace(req.AuditedBy)
	if auditedBy == "" {
		auditedBy = strings.TrimSpace(fallbackActor)
	}
	if auditedBy == "" {
		auditedBy = "Officer"
	}

	source := strings.TrimSpace(req.Source)
	if source == "" {
		source = "web"
	}

	auditedAt := now.Format(time.RFC3339)
	notes := strings.TrimSpace(req.Notes)

	res, err := s.sql.Exec(`
		INSERT INTO chest_audits (fc_id, audited_at, audit_date, audited_by, actual_gil, expected_gil, variance_gil, status, notes, source)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, s.FCID(), auditedAt, auditDate, auditedBy, req.ActualGil, expected, variance, status, notes, source)
	if err != nil {
		return domain.ChestAudit{}, err
	}
	id, _ := res.LastInsertId()

	return domain.ChestAudit{
		ID:          id,
		AuditedAt:   auditedAt,
		AuditDate:   auditDate,
		AuditedBy:   auditedBy,
		ActualGil:   req.ActualGil,
		ExpectedGil: expected,
		VarianceGil: variance,
		Status:      status,
		Notes:       notes,
		Source:      source,
	}, nil
}

// ListChestAudits returns newest-first chest audits.
func (s *Store) ListChestAudits(limit int) ([]domain.ChestAudit, error) {
	if limit <= 0 || limit > 200 {
		limit = 25
	}
	rows, err := s.sql.Query(`
		SELECT id, audited_at, audit_date, audited_by, actual_gil, expected_gil, variance_gil, status, notes, source
		FROM chest_audits WHERE fc_id = ? ORDER BY id DESC LIMIT ?
	`, s.FCID(), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	loc := s.location()
	out := []domain.ChestAudit{}
	for rows.Next() {
		var a domain.ChestAudit
		if err := rows.Scan(
			&a.ID, &a.AuditedAt, &a.AuditDate, &a.AuditedBy, &a.ActualGil,
			&a.ExpectedGil, &a.VarianceGil, &a.Status, &a.Notes, &a.Source,
		); err != nil {
			return nil, err
		}
		a.AuditedAt = domain.NormalizeTimestampToLocation(a.AuditedAt, loc)
		out = append(out, a)
	}
	return out, rows.Err()
}

// LatestChestAudit returns the newest audit or nil if none exist.
func (s *Store) LatestChestAudit() (*domain.ChestAudit, error) {
	items, err := s.ListChestAudits(1)
	if err != nil || len(items) == 0 {
		return nil, err
	}
	return &items[0], nil
}

// RecordGilDelta inserts an observed chest Gil delta idempotently.
func (s *Store) RecordGilDelta(req domain.GilDeltaCreateRequest, fallbackActor string, now time.Time) (domain.GilDelta, bool, error) {
	if req.PreviousGil < 0 || req.NewGil < 0 {
		return domain.GilDelta{}, false, errors.New("gil balances cannot be negative")
	}
	obsAt := domain.FormatServerTimestamp(req.ObservedAt, now)
	delta := req.DeltaGil
	if delta == 0 && req.NewGil != req.PreviousGil {
		delta = req.NewGil - req.PreviousGil
	}
	by := strings.TrimSpace(req.ObservedBy)
	if by == "" {
		by = fallbackActor
	}
	note := strings.TrimSpace(req.Note)

	res, err := s.sql.Exec(`
		INSERT OR IGNORE INTO gil_deltas (fc_id, observed_at, previous_gil, new_gil, delta_gil, observed_by, note)
		VALUES (?, ?, ?, ?, ?, ?, ?)
	`, s.FCID(), obsAt, req.PreviousGil, req.NewGil, delta, by, note)
	if err != nil {
		return domain.GilDelta{}, false, err
	}
	n, _ := res.RowsAffected()
	created := n > 0

	var out domain.GilDelta
	var linked sql.NullInt64
	err = s.sql.QueryRow(`
		SELECT id, observed_at, previous_gil, new_gil, delta_gil, observed_by, note, linked_transaction_id
		FROM gil_deltas
		WHERE fc_id = ? AND observed_at = ? AND previous_gil = ? AND new_gil = ?
	`, s.FCID(), obsAt, req.PreviousGil, req.NewGil).Scan(
		&out.ID, &out.ObservedAt, &out.PreviousGil, &out.NewGil, &out.DeltaGil,
		&out.ObservedBy, &out.Note, &linked,
	)
	out.ObservedAt = domain.NormalizeTimestampToLocation(out.ObservedAt, s.location())
	if linked.Valid {
		v := linked.Int64
		out.LinkedTransactionID = &v
	}
	return out, created, err
}

// ListGilDeltas returns recent chest Gil deltas newest-first.
func (s *Store) ListGilDeltas(limit int) ([]domain.GilDelta, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := s.sql.Query(`
		SELECT id, observed_at, previous_gil, new_gil, delta_gil, observed_by, note, linked_transaction_id
		FROM gil_deltas WHERE fc_id = ? ORDER BY id DESC LIMIT ?
	`, s.FCID(), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	loc := s.location()
	out := []domain.GilDelta{}
	for rows.Next() {
		var d domain.GilDelta
		var linked sql.NullInt64
		if err := rows.Scan(
			&d.ID, &d.ObservedAt, &d.PreviousGil, &d.NewGil, &d.DeltaGil,
			&d.ObservedBy, &d.Note, &linked,
		); err != nil {
			return nil, err
		}
		d.ObservedAt = domain.NormalizeTimestampToLocation(d.ObservedAt, loc)
		if linked.Valid {
			v := linked.Int64
			d.LinkedTransactionID = &v
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// SyncSubmarines upserts fleet slots, appends deduplicated voyage loot history, and snapshots consumables.
func (s *Store) SyncSubmarines(req domain.SubmarineSyncRequest, actor string, now time.Time) (newVoyages int, stockSaved bool, err error) {
	created, stockSaved, err := s.SyncSubmarinesDetailed(req, actor, now)
	return len(created), stockSaved, err
}

// SyncSubmarinesDetailed returns the newly recorded voyage rows so callers can post optional auto-income entries.
func (s *Store) SyncSubmarinesDetailed(req domain.SubmarineSyncRequest, actor string, now time.Time) (createdVoyages []domain.VoyageRecord, stockSaved bool, err error) {
	capturedAt := domain.FormatServerTimestamp(req.CapturedAt, now)
	capturedBy := strings.TrimSpace(req.CapturedBy)
	if capturedBy == "" {
		capturedBy = actor
	}

	dbTx, err := s.sql.Begin()
	if err != nil {
		return nil, false, err
	}
	defer func() { _ = dbTx.Rollback() }()

	for _, slot := range req.Fleet {
		if slot.SlotIndex < 1 || slot.SlotIndex > 4 {
			continue
		}
		name := strings.TrimSpace(slot.Name)
		if name == "" {
			name = fmt.Sprintf("Sub %d", slot.SlotIndex)
		}
		build := strings.TrimSpace(slot.BuildCode)
		if build == "" {
			build = "-"
		}
		route := strings.TrimSpace(slot.RouteCode)
		if route == "" {
			route = "-"
		}
		est := slot.EstGilPerCycle
		if est <= 0 {
			est = slot.SalvagedAccessoriesGil
		}

		_, err := dbTx.Exec(`
			INSERT INTO submarines
			(fc_id, slot_index, name, rank, build_code, route_code, return_time_unix, current_exp,
			 next_level_exp, salvaged_accessories_gil, total_vendor_gil, est_gil_per_cycle, notes, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(fc_id, slot_index) DO UPDATE SET
				name = excluded.name,
				rank = excluded.rank,
				build_code = excluded.build_code,
				route_code = excluded.route_code,
				return_time_unix = excluded.return_time_unix,
				current_exp = excluded.current_exp,
				next_level_exp = excluded.next_level_exp,
				salvaged_accessories_gil = excluded.salvaged_accessories_gil,
				total_vendor_gil = excluded.total_vendor_gil,
				est_gil_per_cycle = CASE WHEN excluded.est_gil_per_cycle > 0 THEN excluded.est_gil_per_cycle ELSE submarines.est_gil_per_cycle END,
				notes = CASE WHEN excluded.notes <> '' THEN excluded.notes ELSE submarines.notes END,
				updated_at = excluded.updated_at
		`, s.FCID(), slot.SlotIndex, name, slot.Rank, build, route, slot.ReturnTimeUnix,
			slot.CurrentExp, slot.NextLevelExp, slot.SalvagedAccessoriesGil,
			slot.TotalVendorGil, est, strings.TrimSpace(slot.Notes), capturedAt)
		if err != nil {
			return nil, false, err
		}

		if len(slot.LastLoot) > 0 || slot.SalvagedAccessoriesGil > 0 || slot.TotalVendorGil > 0 {
			dkey := voyageDedupeKey(s.FCID(), slot, name, route)
			res, err := dbTx.Exec(`
				INSERT OR IGNORE INTO voyages
				(fc_id, slot_index, submarine_name, completed_at, return_time_unix, route_code,
				 salvaged_accessories_gil, total_vendor_gil, dedupe_key)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
			`, s.FCID(), slot.SlotIndex, name, capturedAt, slot.ReturnTimeUnix, route,
				slot.SalvagedAccessoriesGil, slot.TotalVendorGil, dkey)
			if err != nil {
				return nil, false, err
			}
			n, _ := res.RowsAffected()
			if n > 0 {
				voyageID, _ := res.LastInsertId()
				for _, item := range slot.LastLoot {
					hq := 0
					if item.IsHQ {
						hq = 1
					}
					if _, err := dbTx.Exec(`
						INSERT INTO voyage_loot (voyage_id, item_id, item_name, quantity, vendor_price_each, is_hq)
						VALUES (?, ?, ?, ?, ?, ?)
					`, voyageID, item.ItemID, item.Name, item.Quantity, item.VendorPriceEach, hq); err != nil {
						return nil, false, err
					}
				}
				createdVoyages = append(createdVoyages, domain.VoyageRecord{
					ID:                     voyageID,
					SlotIndex:              slot.SlotIndex,
					SubmarineName:          name,
					CompletedAt:            capturedAt,
					ReturnTimeUnix:         slot.ReturnTimeUnix,
					RouteCode:              route,
					SalvagedAccessoriesGil: slot.SalvagedAccessoriesGil,
					TotalVendorGil:         slot.TotalVendorGil,
					Loot:                   slot.LastLoot,
				})
			}
		}
	}

	if req.Stock != nil {
		st := req.Stock
		var prevCM, prevBM, prevCC, prevBC, prevFC int
		err := dbTx.QueryRow(`
			SELECT chest_mrm, bag_mrm, chest_ceruleum, bag_ceruleum, fc_credits
			FROM stock_snapshots WHERE fc_id = ? ORDER BY id DESC LIMIT 1
		`, s.FCID()).Scan(&prevCM, &prevBM, &prevCC, &prevBC, &prevFC)
		changed := errors.Is(err, sql.ErrNoRows) ||
			prevCM != st.ChestMRM || prevBM != st.BagMRM ||
			prevCC != st.ChestCeruleum || prevBC != st.BagCeruleum || prevFC != st.FCCredits
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return nil, false, err
		}
		if changed {
			if _, err := dbTx.Exec(`
				INSERT INTO stock_snapshots (fc_id, captured_at, captured_by, chest_mrm, bag_mrm, chest_ceruleum, bag_ceruleum, fc_credits)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?)
			`, s.FCID(), capturedAt, capturedBy, st.ChestMRM, st.BagMRM, st.ChestCeruleum, st.BagCeruleum, st.FCCredits); err != nil {
				return nil, false, err
			}
			stockSaved = true
		}
	}

	if err := dbTx.Commit(); err != nil {
		return nil, false, err
	}
	return createdVoyages, stockSaved, nil
}

func voyageDedupeKey(fcID int64, slot domain.SubmarineSlot, name, route string) string {
	parts := make([]string, 0, len(slot.LastLoot)+5)
	parts = append(parts,
		fmt.Sprintf("fc:%d", fcID),
		fmt.Sprintf("slot:%d", slot.SlotIndex),
		"name:"+name,
		fmt.Sprintf("ret:%d", slot.ReturnTimeUnix),
		"route:"+route,
		fmt.Sprintf("sal:%d:%d", slot.SalvagedAccessoriesGil, slot.TotalVendorGil),
	)
	lootParts := make([]string, 0, len(slot.LastLoot))
	for _, it := range slot.LastLoot {
		lootParts = append(lootParts, fmt.Sprintf("%d:%d:%v", it.ItemID, it.Quantity, it.IsHQ))
	}
	sort.Strings(lootParts)
	parts = append(parts, lootParts...)
	sum := sha256.Sum256([]byte(strings.Join(parts, "|")))
	return hex.EncodeToString(sum[:])
}

// ListSubmarines returns current slots 1..4 for the active FC.
func (s *Store) ListSubmarines() ([]domain.SubmarineSlot, error) {
	rows, err := s.sql.Query(`
		SELECT slot_index, name, rank, build_code, route_code, return_time_unix,
		       current_exp, next_level_exp, salvaged_accessories_gil, total_vendor_gil,
		       est_gil_per_cycle, notes, updated_at
		FROM submarines WHERE fc_id = ? ORDER BY slot_index ASC
	`, s.FCID())
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	loc := s.location()
	out := []domain.SubmarineSlot{}
	for rows.Next() {
		var sub domain.SubmarineSlot
		if err := rows.Scan(
			&sub.SlotIndex, &sub.Name, &sub.Rank, &sub.BuildCode, &sub.RouteCode,
			&sub.ReturnTimeUnix, &sub.CurrentExp, &sub.NextLevelExp,
			&sub.SalvagedAccessoriesGil, &sub.TotalVendorGil, &sub.EstGilPerCycle,
			&sub.Notes, &sub.UpdatedAt,
		); err != nil {
			return nil, err
		}
		sub.UpdatedAt = domain.NormalizeTimestampToLocation(sub.UpdatedAt, loc)
		out = append(out, sub)
	}
	return out, rows.Err()
}

// LatestStockSnapshot returns the newest consumables stock snapshot or nil.
func (s *Store) LatestStockSnapshot() (*domain.StockSnapshot, error) {
	var st domain.StockSnapshot
	err := s.sql.QueryRow(`
		SELECT id, captured_at, captured_by, chest_mrm, bag_mrm, chest_ceruleum, bag_ceruleum, fc_credits
		FROM stock_snapshots WHERE fc_id = ? ORDER BY id DESC LIMIT 1
	`, s.FCID()).Scan(&st.ID, &st.CapturedAt, &st.CapturedBy, &st.ChestMRM, &st.BagMRM, &st.ChestCeruleum, &st.BagCeruleum, &st.FCCredits)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	st.CapturedAt = domain.NormalizeTimestampToLocation(st.CapturedAt, s.location())
	st.TotalMRM = st.ChestMRM + st.BagMRM
	st.FullRepairsLeft = st.TotalMRM / 24
	st.TotalCeruleum = st.ChestCeruleum + st.BagCeruleum
	if st.TotalMRM < 200 {
		st.RestockStatus = "Low MRM (<200)"
	} else {
		st.RestockStatus = "Stock OK"
	}
	return &st, nil
}

// ListVoyages returns recent voyages with their loot items.
func (s *Store) ListVoyages(limit int) ([]domain.VoyageRecord, error) {
	if limit <= 0 || limit > 200 {
		limit = 30
	}
	rows, err := s.sql.Query(`
		SELECT id, slot_index, submarine_name, completed_at, return_time_unix,
		       route_code, salvaged_accessories_gil, total_vendor_gil
		FROM voyages WHERE fc_id = ? ORDER BY id DESC LIMIT ?
	`, s.FCID(), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	loc := s.location()
	out := []domain.VoyageRecord{}
	for rows.Next() {
		var v domain.VoyageRecord
		if err := rows.Scan(
			&v.ID, &v.SlotIndex, &v.SubmarineName, &v.CompletedAt, &v.ReturnTimeUnix,
			&v.RouteCode, &v.SalvagedAccessoriesGil, &v.TotalVendorGil,
		); err != nil {
			return nil, err
		}
		v.CompletedAt = domain.NormalizeTimestampToLocation(v.CompletedAt, loc)
		out = append(out, v)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	for i := range out {
		lrows, err := s.sql.Query(`
			SELECT item_id, item_name, quantity, vendor_price_each, is_hq
			FROM voyage_loot WHERE voyage_id = ? ORDER BY id ASC
		`, out[i].ID)
		if err != nil {
			return nil, err
		}
		for lrows.Next() {
			var it domain.VoyageLootItem
			var hq int
			if err := lrows.Scan(&it.ItemID, &it.Name, &it.Quantity, &it.VendorPriceEach, &hq); err != nil {
				_ = lrows.Close()
				return nil, err
			}
			it.IsHQ = hq != 0
			out[i].Loot = append(out[i].Loot, it)
		}
		_ = lrows.Close()
	}
	return out, nil
}

// CreateAPIKey generates, hashes, and persists a scoped API key.
// Pass fcID = 0 for a multi-FC key allowed to target any FC workspace.
func (s *Store) CreateAPIKey(label, scope string, now time.Time, fcID ...int64) (rec domain.APIKeyRecord, plaintext string, err error) {
	cleanLabel := strings.TrimSpace(label)
	if cleanLabel == "" {
		return rec, "", errors.New("label is required")
	}
	if !domain.ValidAPIKeyScope(scope) {
		return rec, "", fmt.Errorf("invalid scope %q", scope)
	}
	targetFC := s.FCID()
	if len(fcID) > 0 {
		targetFC = fcID[0]
		if targetFC < 0 {
			targetFC = 0
		}
	}
	key, prefix, hash, err := domain.GenerateAPIKey()
	if err != nil {
		return rec, "", err
	}
	createdAt := now.Format(time.RFC3339)
	res, err := s.sql.Exec(`
		INSERT INTO api_keys (fc_id, label, scope, key_prefix, key_hash, created_at)
		VALUES (?, ?, ?, ?, ?, ?)
	`, targetFC, cleanLabel, scope, prefix, hash, createdAt)
	if err != nil {
		return rec, "", err
	}
	id, _ := res.LastInsertId()
	return domain.APIKeyRecord{
		ID:        id,
		FCID:      targetFC,
		Label:     cleanLabel,
		Scope:     scope,
		KeyPrefix: prefix,
		CreatedAt: createdAt,
	}, key, nil
}

// AuthenticateAPIKey verifies a Bearer token and updates last_used_at.
func (s *Store) AuthenticateAPIKey(plaintext string, now time.Time) (*domain.APIKeyRecord, error) {
	hash := domain.HashAPIKey(plaintext)
	var rec domain.APIKeyRecord
	err := s.sql.QueryRow(`
		SELECT id, fc_id, label, scope, key_prefix, last_used_at, created_at, revoked_at
		FROM api_keys WHERE key_hash = ?
	`, hash).Scan(&rec.ID, &rec.FCID, &rec.Label, &rec.Scope, &rec.KeyPrefix, &rec.LastUsedAt, &rec.CreatedAt, &rec.RevokedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if rec.RevokedAt != "" {
		return nil, errors.New("api key revoked")
	}
	_, _ = s.sql.Exec(`UPDATE api_keys SET last_used_at = ? WHERE id = ?`, now.Format(time.RFC3339), rec.ID)
	return &rec, nil
}

// ListAPIKeys lists all API keys without hashes or secrets.
func (s *Store) ListAPIKeys() ([]domain.APIKeyRecord, error) {
	rows, err := s.sql.Query(`
		SELECT id, fc_id, label, scope, key_prefix, last_used_at, created_at, revoked_at
		FROM api_keys ORDER BY id DESC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	loc := s.location()
	out := []domain.APIKeyRecord{}
	for rows.Next() {
		var r domain.APIKeyRecord
		if err := rows.Scan(&r.ID, &r.FCID, &r.Label, &r.Scope, &r.KeyPrefix, &r.LastUsedAt, &r.CreatedAt, &r.RevokedAt); err != nil {
			return nil, err
		}
		r.LastUsedAt = domain.NormalizeTimestampToLocation(r.LastUsedAt, loc)
		r.CreatedAt = domain.NormalizeTimestampToLocation(r.CreatedAt, loc)
		r.RevokedAt = domain.NormalizeTimestampToLocation(r.RevokedAt, loc)
		out = append(out, r)
	}
	return out, rows.Err()
}

// RevokeAPIKey marks an API key revoked.
func (s *Store) RevokeAPIKey(id int64, now time.Time) error {
	res, err := s.sql.Exec(`UPDATE api_keys SET revoked_at = ? WHERE id = ? AND revoked_at = ''`, now.Format(time.RFC3339), id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// ListWebhooks returns configured Discord webhooks for the active FC with masked URLs.
func (s *Store) ListWebhooks() ([]domain.WebhookEndpoint, error) {
	rows, err := s.sql.Query(`
		SELECT id, name, url, notify_on_audit, notify_on_tx, notify_on_delta, min_delta_gil, notify_on_sub_return, created_at
		FROM webhook_endpoints WHERE fc_id = ? ORDER BY id DESC
	`, s.FCID())
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	loc := s.location()
	out := []domain.WebhookEndpoint{}
	for rows.Next() {
		var w domain.WebhookEndpoint
		var na, nt, nd, ns int
		if err := rows.Scan(&w.ID, &w.Name, &w.URL, &na, &nt, &nd, &w.MinDeltaGil, &ns, &w.CreatedAt); err != nil {
			return nil, err
		}
		w.MaskedURL = domain.MaskWebhookURL(w.URL)
		w.NotifyOnAudit = na != 0
		w.NotifyOnTx = nt != 0
		w.NotifyOnDelta = nd != 0
		w.NotifyOnSubReturn = ns != 0
		w.CreatedAt = domain.NormalizeTimestampToLocation(w.CreatedAt, loc)
		out = append(out, w)
	}
	return out, rows.Err()
}

// CreateWebhook inserts a Discord webhook endpoint after strict URL validation.
func (s *Store) CreateWebhook(name, rawURL string, onAudit, onTx, onDelta bool, minDelta int64, onSub bool, now time.Time) (domain.WebhookEndpoint, error) {
	cleanName := strings.TrimSpace(name)
	cleanURL := strings.TrimSpace(rawURL)
	if cleanName == "" || len([]rune(cleanName)) > 80 {
		return domain.WebhookEndpoint{}, errors.New("webhook name is required (max 80 chars)")
	}
	if err := domain.ValidateDiscordWebhookURL(cleanURL); err != nil {
		return domain.WebhookEndpoint{}, err
	}
	boolInt := func(b bool) int {
		if b {
			return 1
		}
		return 0
	}
	createdAt := now.Format(time.RFC3339)
	res, err := s.sql.Exec(`
		INSERT INTO webhook_endpoints (fc_id, name, url, notify_on_audit, notify_on_tx, notify_on_delta, min_delta_gil, notify_on_sub_return, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, s.FCID(), cleanName, cleanURL, boolInt(onAudit), boolInt(onTx), boolInt(onDelta), minDelta, boolInt(onSub), createdAt)
	if err != nil {
		return domain.WebhookEndpoint{}, err
	}
	id, _ := res.LastInsertId()
	return domain.WebhookEndpoint{
		ID:                id,
		Name:              cleanName,
		MaskedURL:         domain.MaskWebhookURL(cleanURL),
		URL:               cleanURL,
		NotifyOnAudit:     onAudit,
		NotifyOnTx:        onTx,
		NotifyOnDelta:     onDelta,
		MinDeltaGil:       minDelta,
		NotifyOnSubReturn: onSub,
		CreatedAt:         createdAt,
	}, nil
}

// DeleteWebhook deletes a webhook endpoint by ID.
func (s *Store) DeleteWebhook(id int64) error {
	res, err := s.sql.Exec(`DELETE FROM webhook_endpoints WHERE id = ? AND fc_id = ?`, id, s.FCID())
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}
