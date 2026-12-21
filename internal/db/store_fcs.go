package db

import (
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/raydenhui/CompanyLedger-Server/internal/domain"
)

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}

// ListFCs returns all configured Free Company workspaces ordered by ID.
func (s *Store) ListFCs() ([]domain.FCWorkspaceSummary, error) {
	rows, err := s.sql.Query(`
		SELECT id, slug, fc_game_id, fc_name, world, preset, public_readonly, privacy_mode
		FROM fc_settings
		ORDER BY id ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []domain.FCWorkspaceSummary{}
	for rows.Next() {
		var w domain.FCWorkspaceSummary
		var pub int
		if err := rows.Scan(&w.ID, &w.Slug, &w.FCGameID, &w.FCName, &w.World, &w.Preset, &pub, &w.PrivacyMode); err != nil {
			return nil, err
		}
		w.PublicReadOnly = pub != 0
		out = append(out, w)
	}
	return out, rows.Err()
}

// GetFCByID loads full settings for a specific Free Company ID.
func (s *Store) GetFCByID(id int64) (domain.FCSettings, error) {
	var out domain.FCSettings
	var pub, mb, wd, ms, enSub, enSubm, enWatch, enAud, enBal, enExp, showROI, directSubm, reqWApp, autoVoy int
	err := s.sql.QueryRow(`
		SELECT id, slug, fc_game_id, fc_name, world, preset, public_readonly, privacy_mode,
		       savings_goal_name, savings_goal_gil,
		       enable_member_banking, enable_withdrawals, enable_member_shares,
		       enable_submarines, enable_submissions, enable_watchlist,
		       enable_chest_audits, enable_balance_chart, enable_expense_chart,
		       show_workshop_roi, member_direct_submit, require_withdrawal_approval,
		       auto_log_voyage_income, delta_auto_audit_mode,
		       low_mrm_threshold, low_ceruleum_threshold, created_at
		FROM fc_settings WHERE id = ?
	`, id).Scan(
		&out.ID, &out.Slug, &out.FCGameID, &out.FCName, &out.World, &out.Preset, &pub, &out.PrivacyMode,
		&out.SavingsGoalName, &out.SavingsGoalGil,
		&mb, &wd, &ms,
		&enSub, &enSubm, &enWatch,
		&enAud, &enBal, &enExp,
		&showROI, &directSubm, &reqWApp,
		&autoVoy, &out.DeltaAutoAuditMode,
		&out.LowMRMThreshold, &out.LowCeruleumThreshold, &out.CreatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.FCSettings{}, ErrNotFound
	}
	if err != nil {
		return domain.FCSettings{}, err
	}
	out.PublicReadOnly = pub != 0
	out.EnableMemberBanking = mb != 0
	out.EnableWithdrawals = wd != 0
	out.EnableMemberShares = ms != 0
	out.EnableSubmarines = enSub != 0
	out.EnableSubmissions = enSubm != 0
	out.EnableWatchlist = enWatch != 0
	out.EnableChestAudits = enAud != 0
	out.EnableBalanceChart = enBal != 0
	out.EnableExpenseChart = enExp != 0
	out.ShowWorkshopROI = showROI != 0
	out.MemberDirectSubmit = directSubm != 0
	out.RequireWithdrawalApproval = reqWApp != 0
	out.AutoLogVoyageIncome = autoVoy != 0
	out.CreatedAt = domain.NormalizeTimestampToLocation(out.CreatedAt, s.location())
	return out, nil
}

// ResolveFCID matches an FC workspace by optional in-game FC ID, numeric ID, or slug.
// When both selectors are empty, returns the lowest existing FC ID.
func (s *Store) ResolveFCID(rawSelector, gameID string) (int64, error) {
	cleanGame := strings.TrimSpace(gameID)
	cleanRaw := strings.TrimSpace(rawSelector)

	if cleanGame != "" {
		var id int64
		err := s.sql.QueryRow(`SELECT id FROM fc_settings WHERE fc_game_id = ? LIMIT 1`, cleanGame).Scan(&id)
		if err == nil {
			return id, nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return 0, err
		}
		// Fall through if caller also supplied an explicit ID/slug fallback.
		if cleanRaw == "" {
			return 0, ErrNotFound
		}
	}

	if cleanRaw != "" {
		if numID, err := strconv.ParseInt(cleanRaw, 10, 64); err == nil && numID > 0 {
			var found int64
			err := s.sql.QueryRow(`SELECT id FROM fc_settings WHERE id = ? LIMIT 1`, numID).Scan(&found)
			if err == nil {
				return found, nil
			}
			if !errors.Is(err, sql.ErrNoRows) {
				return 0, err
			}
		}
		var slugID int64
		err := s.sql.QueryRow(`SELECT id FROM fc_settings WHERE slug = ? LIMIT 1`, cleanRaw).Scan(&slugID)
		if err == nil {
			return slugID, nil
		}
		if errors.Is(err, sql.ErrNoRows) {
			return 0, ErrNotFound
		}
		return 0, err
	}

	var defID int64
	err := s.sql.QueryRow(`SELECT id FROM fc_settings ORDER BY id ASC LIMIT 1`).Scan(&defID)
	if errors.Is(err, sql.ErrNoRows) {
		return 1, nil
	}
	return defID, err
}

// CreateFC creates a new Free Company workspace with the selected management preset and default categories.
func (s *Store) CreateFC(name, world, gameID, preset string, now time.Time) (domain.FCSettings, error) {
	cleanName := strings.TrimSpace(name)
	if cleanName == "" || utf8.RuneCountInString(cleanName) > 80 {
		return domain.FCSettings{}, errors.New("fc_name must be 1-80 characters")
	}
	cleanWorld := strings.TrimSpace(world)
	if utf8.RuneCountInString(cleanWorld) > 80 {
		return domain.FCSettings{}, errors.New("world must be at most 80 characters")
	}
	cleanGameID := strings.TrimSpace(gameID)
	if utf8.RuneCountInString(cleanGameID) > 64 {
		return domain.FCSettings{}, errors.New("fc_game_id must be at most 64 characters")
	}

	settings := domain.FCSettings{
		FCName:                    cleanName,
		World:                     cleanWorld,
		FCGameID:                  cleanGameID,
		PrivacyMode:               domain.PrivacyOpen,
		RequireWithdrawalApproval: true,
		LowMRMThreshold:           200,
		LowCeruleumThreshold:      200,
		CreatedAt:                 s.formatNow(now),
	}
	if err := domain.ApplyPreset(&settings, preset); err != nil {
		return domain.FCSettings{}, err
	}

	dbTx, err := s.sql.Begin()
	if err != nil {
		return domain.FCSettings{}, err
	}
	defer func() { _ = dbTx.Rollback() }()

	baseSlug := domain.SlugifyFC(cleanName)
	slug := baseSlug
	for suffix := 2; suffix < 1000; suffix++ {
		var exists int
		if err := dbTx.QueryRow(`SELECT COUNT(1) FROM fc_settings WHERE slug = ?`, slug).Scan(&exists); err != nil {
			return domain.FCSettings{}, err
		}
		if exists == 0 {
			break
		}
		slug = fmt.Sprintf("%s-%d", baseSlug, suffix)
	}

	res, err := dbTx.Exec(`
		INSERT INTO fc_settings (
			slug, fc_game_id, fc_name, world, preset, default_loan_daily_bps,
			public_readonly, privacy_mode, savings_goal_name, savings_goal_gil,
			enable_member_banking, enable_withdrawals, enable_member_shares,
			enable_submarines, enable_loans, enable_submissions, enable_watchlist,
			enable_chest_audits, enable_balance_chart, enable_expense_chart,
			show_workshop_roi, member_direct_submit, require_withdrawal_approval,
			auto_log_voyage_income, delta_auto_audit_mode,
			low_mrm_threshold, low_ceruleum_threshold, created_at
		) VALUES (
			?, ?, ?, ?, ?, 0,
			?, ?, '', 0,
			?, ?, ?,
			?, 0, ?, ?,
			?, ?, ?,
			?, ?, ?,
			?, ?,
			?, ?, ?
		)
	`, slug, settings.FCGameID, settings.FCName, settings.World, settings.Preset,
		btoi(settings.PublicReadOnly), settings.PrivacyMode,
		btoi(settings.EnableMemberBanking), btoi(settings.EnableWithdrawals), btoi(settings.EnableMemberShares),
		btoi(settings.EnableSubmarines), btoi(settings.EnableSubmissions), btoi(settings.EnableWatchlist),
		btoi(settings.EnableChestAudits), btoi(settings.EnableBalanceChart), btoi(settings.EnableExpenseChart),
		btoi(settings.ShowWorkshopROI), btoi(settings.MemberDirectSubmit), btoi(settings.RequireWithdrawalApproval),
		btoi(settings.AutoLogVoyageIncome), settings.DeltaAutoAuditMode,
		settings.LowMRMThreshold, settings.LowCeruleumThreshold, settings.CreatedAt,
	)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return domain.FCSettings{}, ErrConflict
		}
		return domain.FCSettings{}, err
	}
	fcID, _ := res.LastInsertId()

	for _, cat := range domain.DefaultCategoriesForNewFC() {
		if _, err := dbTx.Exec(`
			INSERT OR IGNORE INTO fc_categories (fc_id, kind, name, is_workshop_metric, color, sort_order, is_archived)
			VALUES (?, ?, ?, ?, ?, ?, 0)
		`, fcID, cat.Kind, cat.Name, btoi(cat.IsWorkshopMetric), cat.Color, cat.SortOrder); err != nil {
			return domain.FCSettings{}, err
		}
	}

	if err := dbTx.Commit(); err != nil {
		return domain.FCSettings{}, err
	}
	return s.GetFCByID(fcID)
}

// DeleteFC removes a secondary FC workspace and all of its scoped records.
func (s *Store) DeleteFC(id int64, now time.Time) error {
	dbTx, err := s.sql.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = dbTx.Rollback() }()

	var total int
	if err := dbTx.QueryRow(`SELECT COUNT(1) FROM fc_settings`).Scan(&total); err != nil {
		return err
	}
	if total <= 1 {
		return errors.New("cannot delete the last remaining free company workspace")
	}
	var exists int
	if err := dbTx.QueryRow(`SELECT COUNT(1) FROM fc_settings WHERE id = ?`, id).Scan(&exists); err != nil {
		return err
	}
	if exists == 0 {
		return ErrNotFound
	}

	tables := []string{
		"gil_deltas",
		"pending_submissions",
		"transactions",
		"chest_audits",
		"voyages",
		"submarines",
		"stock_snapshots",
		"chest_resources",
		"members",
		"webhook_endpoints",
		"fc_categories",
		"fc_budget_funds",
	}
	for _, tbl := range tables {
		if _, err := dbTx.Exec(`DELETE FROM `+tbl+` WHERE fc_id = ?`, id); err != nil {
			return err
		}
	}
	if _, err := dbTx.Exec(`UPDATE api_keys SET revoked_at = ? WHERE fc_id = ? AND revoked_at = ''`, s.formatNow(now), id); err != nil {
		return err
	}
	if _, err := dbTx.Exec(`DELETE FROM fc_settings WHERE id = ?`, id); err != nil {
		return err
	}
	return dbTx.Commit()
}

// ListCategories returns configured income/expense categories for the active FC.
func (s *Store) ListCategories(includeArchived bool) ([]domain.FCCategory, error) {
	query := `
		SELECT id, fc_id, kind, name, is_workshop_metric, color, sort_order, is_archived
		FROM fc_categories
		WHERE fc_id = ?`
	if !includeArchived {
		query += ` AND is_archived = 0`
	}
	query += ` ORDER BY kind ASC, sort_order ASC, name COLLATE NOCASE ASC`

	rows, err := s.sql.Query(query, s.FCID())
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []domain.FCCategory{}
	for rows.Next() {
		var c domain.FCCategory
		var ws, arch int
		if err := rows.Scan(&c.ID, &c.FCID, &c.Kind, &c.Name, &ws, &c.Color, &c.SortOrder, &arch); err != nil {
			return nil, err
		}
		c.IsWorkshopMetric = ws != 0
		c.IsArchived = arch != 0
		out = append(out, c)
	}
	return out, rows.Err()
}

// PrimaryWorkshopIncomeCategory returns the first active workshop-tagged income category for the active FC.
func (s *Store) PrimaryWorkshopIncomeCategory() string {
	var name string
	err := s.sql.QueryRow(`
		SELECT name FROM fc_categories
		WHERE fc_id = ? AND kind = 'income' AND is_workshop_metric = 1 AND is_archived = 0
		ORDER BY sort_order ASC, id ASC LIMIT 1
	`, s.FCID()).Scan(&name)
	if err == nil && strings.TrimSpace(name) != "" {
		return name
	}
	return "Submarines / Workshop"
}

// CreateCategory inserts a new category for the active FC.
func (s *Store) CreateCategory(cat domain.FCCategory) (domain.FCCategory, error) {
	kind := strings.ToLower(strings.TrimSpace(cat.Kind))
	if kind != "income" && kind != "expense" {
		return domain.FCCategory{}, errors.New("category kind must be 'income' or 'expense'")
	}
	name := strings.TrimSpace(cat.Name)
	if name == "" || utf8.RuneCountInString(name) > 60 {
		return domain.FCCategory{}, errors.New("category name must be 1-60 characters")
	}
	color := strings.TrimSpace(cat.Color)
	if utf8.RuneCountInString(color) > 20 {
		return domain.FCCategory{}, errors.New("color must be at most 20 characters")
	}
	sortOrder := cat.SortOrder
	if sortOrder == 0 {
		sortOrder = 50
	}

	res, err := s.sql.Exec(`
		INSERT INTO fc_categories (fc_id, kind, name, is_workshop_metric, color, sort_order, is_archived)
		VALUES (?, ?, ?, ?, ?, ?, 0)
	`, s.FCID(), kind, name, btoi(cat.IsWorkshopMetric), color, sortOrder)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return domain.FCCategory{}, ErrConflict
		}
		return domain.FCCategory{}, err
	}
	id, _ := res.LastInsertId()
	return domain.FCCategory{
		ID:               id,
		FCID:             s.FCID(),
		Kind:             kind,
		Name:             name,
		IsWorkshopMetric: cat.IsWorkshopMetric,
		Color:            color,
		SortOrder:        sortOrder,
		IsArchived:       false,
	}, nil
}

// UpdateCategory modifies an existing FC category and optionally renames matching historical transactions.
func (s *Store) UpdateCategory(id int64, cat domain.FCCategory, renameTransactions bool) (domain.FCCategory, error) {
	dbTx, err := s.sql.Begin()
	if err != nil {
		return domain.FCCategory{}, err
	}
	defer func() { _ = dbTx.Rollback() }()

	var cur domain.FCCategory
	var ws, arch int
	err = dbTx.QueryRow(`
		SELECT id, fc_id, kind, name, is_workshop_metric, color, sort_order, is_archived
		FROM fc_categories WHERE id = ? AND fc_id = ?
	`, id, s.FCID()).Scan(&cur.ID, &cur.FCID, &cur.Kind, &cur.Name, &ws, &cur.Color, &cur.SortOrder, &arch)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.FCCategory{}, ErrNotFound
	}
	if err != nil {
		return domain.FCCategory{}, err
	}
	oldName := cur.Name

	if trimmed := strings.TrimSpace(cat.Name); trimmed != "" {
		if utf8.RuneCountInString(trimmed) > 60 {
			return domain.FCCategory{}, errors.New("category name must be 1-60 characters")
		}
		cur.Name = trimmed
	}
	cur.IsWorkshopMetric = cat.IsWorkshopMetric
	cur.IsArchived = cat.IsArchived
	if cat.Color != "" {
		if utf8.RuneCountInString(strings.TrimSpace(cat.Color)) > 20 {
			return domain.FCCategory{}, errors.New("color must be at most 20 characters")
		}
		cur.Color = strings.TrimSpace(cat.Color)
	}
	if cat.SortOrder != 0 {
		cur.SortOrder = cat.SortOrder
	}

	if _, err := dbTx.Exec(`
		UPDATE fc_categories
		SET name = ?, is_workshop_metric = ?, color = ?, sort_order = ?, is_archived = ?
		WHERE id = ? AND fc_id = ?
	`, cur.Name, btoi(cur.IsWorkshopMetric), cur.Color, cur.SortOrder, btoi(cur.IsArchived), id, s.FCID()); err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return domain.FCCategory{}, ErrConflict
		}
		return domain.FCCategory{}, err
	}

	if renameTransactions && !strings.EqualFold(oldName, cur.Name) {
		if _, err := dbTx.Exec(`
			UPDATE transactions SET category = ? WHERE fc_id = ? AND kind = ? AND LOWER(TRIM(category)) = LOWER(TRIM(?))
		`, cur.Name, s.FCID(), cur.Kind, oldName); err != nil {
			return domain.FCCategory{}, err
		}
		if _, err := dbTx.Exec(`
			UPDATE pending_submissions SET category = ? WHERE fc_id = ? AND kind = ? AND LOWER(TRIM(category)) = LOWER(TRIM(?))
		`, cur.Name, s.FCID(), cur.Kind, oldName); err != nil {
			return domain.FCCategory{}, err
		}
	}

	if err := dbTx.Commit(); err != nil {
		return domain.FCCategory{}, err
	}
	return cur, nil
}

// DeleteCategory hard-deletes unused categories or archives ones referenced by historical records.
func (s *Store) DeleteCategory(id int64) (archived bool, err error) {
	dbTx, err := s.sql.Begin()
	if err != nil {
		return false, err
	}
	defer func() { _ = dbTx.Rollback() }()

	var kind, name string
	err = dbTx.QueryRow(`SELECT kind, name FROM fc_categories WHERE id = ? AND fc_id = ?`, id, s.FCID()).Scan(&kind, &name)
	if errors.Is(err, sql.ErrNoRows) {
		return false, ErrNotFound
	}
	if err != nil {
		return false, err
	}

	var refCount int
	if err := dbTx.QueryRow(`
		SELECT
			(SELECT COUNT(1) FROM transactions WHERE fc_id = ? AND kind = ? AND LOWER(TRIM(category)) = LOWER(TRIM(?))) +
			(SELECT COUNT(1) FROM pending_submissions WHERE fc_id = ? AND kind = ? AND LOWER(TRIM(category)) = LOWER(TRIM(?)))
	`, s.FCID(), kind, name, s.FCID(), kind, name).Scan(&refCount); err != nil {
		return false, err
	}

	if refCount > 0 {
		if _, err := dbTx.Exec(`UPDATE fc_categories SET is_archived = 1 WHERE id = ? AND fc_id = ?`, id, s.FCID()); err != nil {
			return false, err
		}
		return true, dbTx.Commit()
	}

	if _, err := dbTx.Exec(`DELETE FROM fc_categories WHERE id = ? AND fc_id = ?`, id, s.FCID()); err != nil {
		return false, err
	}
	return false, dbTx.Commit()
}

// ListBudgetFunds returns configurable goal/fund cards for the active FC.
func (s *Store) ListBudgetFunds() ([]domain.BudgetFund, error) {
	rows, err := s.sql.Query(`
		SELECT id, fc_id, name, target_gil, category_filter, mode, sort_order
		FROM fc_budget_funds
		WHERE fc_id = ?
		ORDER BY sort_order ASC, id ASC
	`, s.FCID())
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []domain.BudgetFund{}
	for rows.Next() {
		var f domain.BudgetFund
		if err := rows.Scan(&f.ID, &f.FCID, &f.Name, &f.TargetGil, &f.CategoryFilter, &f.Mode, &f.SortOrder); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// CreateBudgetFund adds a configurable fund or savings goal card for the active FC.
func (s *Store) CreateBudgetFund(f domain.BudgetFund, now time.Time) (domain.BudgetFund, error) {
	name := strings.TrimSpace(f.Name)
	if name == "" || utf8.RuneCountInString(name) > 80 {
		return domain.BudgetFund{}, errors.New("fund name must be 1-80 characters")
	}
	if f.TargetGil < 0 || f.TargetGil > 100_000_000_000 {
		return domain.BudgetFund{}, errors.New("target_gil must be between 0 and 100,000,000,000")
	}
	mode := strings.ToLower(strings.TrimSpace(f.Mode))
	if mode == "" {
		mode = domain.FundModeChestBalance
	}
	if !domain.ValidBudgetFundMode(mode) {
		return domain.BudgetFund{}, fmt.Errorf("invalid budget fund mode %q", f.Mode)
	}
	catFilter := strings.TrimSpace(f.CategoryFilter)
	if utf8.RuneCountInString(catFilter) > 60 {
		return domain.BudgetFund{}, errors.New("category_filter must be at most 60 characters")
	}
	sortOrder := f.SortOrder
	if sortOrder == 0 {
		sortOrder = 50
	}

	res, err := s.sql.Exec(`
		INSERT INTO fc_budget_funds (fc_id, name, target_gil, category_filter, mode, sort_order, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)
	`, s.FCID(), name, f.TargetGil, catFilter, mode, sortOrder, s.formatNow(now))
	if err != nil {
		return domain.BudgetFund{}, err
	}
	id, _ := res.LastInsertId()
	return domain.BudgetFund{
		ID:             id,
		FCID:           s.FCID(),
		Name:           name,
		TargetGil:      f.TargetGil,
		CategoryFilter: catFilter,
		Mode:           mode,
		SortOrder:      sortOrder,
	}, nil
}

// UpdateBudgetFund updates an existing budget fund card scoped to the active FC.
func (s *Store) UpdateBudgetFund(id int64, f domain.BudgetFund) (domain.BudgetFund, error) {
	name := strings.TrimSpace(f.Name)
	if name == "" || utf8.RuneCountInString(name) > 80 {
		return domain.BudgetFund{}, errors.New("fund name must be 1-80 characters")
	}
	if f.TargetGil < 0 || f.TargetGil > 100_000_000_000 {
		return domain.BudgetFund{}, errors.New("target_gil must be between 0 and 100,000,000,000")
	}
	mode := strings.ToLower(strings.TrimSpace(f.Mode))
	if mode == "" {
		mode = domain.FundModeChestBalance
	}
	if !domain.ValidBudgetFundMode(mode) {
		return domain.BudgetFund{}, fmt.Errorf("invalid budget fund mode %q", f.Mode)
	}
	catFilter := strings.TrimSpace(f.CategoryFilter)
	sortOrder := f.SortOrder
	if sortOrder == 0 {
		sortOrder = 50
	}

	res, err := s.sql.Exec(`
		UPDATE fc_budget_funds
		SET name = ?, target_gil = ?, category_filter = ?, mode = ?, sort_order = ?
		WHERE id = ? AND fc_id = ?
	`, name, f.TargetGil, catFilter, mode, sortOrder, id, s.FCID())
	if err != nil {
		return domain.BudgetFund{}, err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return domain.BudgetFund{}, ErrNotFound
	}
	return domain.BudgetFund{
		ID:             id,
		FCID:           s.FCID(),
		Name:           name,
		TargetGil:      f.TargetGil,
		CategoryFilter: catFilter,
		Mode:           mode,
		SortOrder:      sortOrder,
	}, nil
}

// DeleteBudgetFund removes a budget fund card scoped to the active FC.
func (s *Store) DeleteBudgetFund(id int64) error {
	res, err := s.sql.Exec(`DELETE FROM fc_budget_funds WHERE id = ? AND fc_id = ?`, id, s.FCID())
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}
