package db

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/raydenhui/CompanyLedger-Server/internal/domain"
)

func (s *Store) formatNow(now time.Time) string {
	return now.In(s.location()).Format(time.RFC3339)
}

// UpsertSubmarineSlot creates or updates one submersible slot (1..4) without requiring a game plugin.
func (s *Store) UpsertSubmarineSlot(slot int, req domain.SubmarineUpsertRequest, now time.Time) (domain.SubmarineSlot, error) {
	if slot < 1 || slot > 4 {
		return domain.SubmarineSlot{}, errors.New("slot must be between 1 and 4")
	}
	name := strings.TrimSpace(req.Name)
	if utf8.RuneCountInString(name) > 80 {
		return domain.SubmarineSlot{}, errors.New("submarine name must be at most 80 characters")
	}
	if name == "" {
		name = fmt.Sprintf("Sub %d", slot)
	}
	rank := req.Rank
	if rank < 0 || rank > 999 {
		return domain.SubmarineSlot{}, errors.New("rank must be between 0 and 999")
	}
	build := strings.TrimSpace(req.BuildCode)
	if build == "" {
		build = "-"
	}
	if utf8.RuneCountInString(build) > 32 {
		return domain.SubmarineSlot{}, errors.New("build_code must be at most 32 characters")
	}
	route := strings.TrimSpace(req.RouteCode)
	if route == "" {
		route = "-"
	}
	if utf8.RuneCountInString(route) > 64 {
		return domain.SubmarineSlot{}, errors.New("route_code must be at most 64 characters")
	}
	notes := strings.TrimSpace(req.Notes)
	if utf8.RuneCountInString(notes) > 500 {
		return domain.SubmarineSlot{}, errors.New("notes must be at most 500 characters")
	}
	if req.EstGilPerCycle < 0 || req.EstGilPerCycle > 100_000_000_000 {
		return domain.SubmarineSlot{}, errors.New("est_gil_per_cycle out of bounds")
	}

	retUnix := req.ReturnTimeUnix
	if req.DurationMinutes > 0 {
		if req.DurationMinutes > 30*24*60 {
			return domain.SubmarineSlot{}, errors.New("duration_minutes cannot exceed 30 days")
		}
		retUnix = now.Unix() + int64(req.DurationMinutes)*60
	} else if retUnix < 0 {
		retUnix = 0
	}

	updatedAt := s.formatNow(now)
	_, err := s.sql.Exec(`
		INSERT INTO submarines
		(fc_id, slot_index, name, rank, build_code, route_code, return_time_unix,
		 current_exp, next_level_exp, salvaged_accessories_gil, total_vendor_gil,
		 est_gil_per_cycle, notes, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, 0, 0, 0, 0, ?, ?, ?)
		ON CONFLICT(fc_id, slot_index) DO UPDATE SET
			name = excluded.name,
			rank = excluded.rank,
			build_code = excluded.build_code,
			route_code = excluded.route_code,
			return_time_unix = excluded.return_time_unix,
			est_gil_per_cycle = CASE WHEN excluded.est_gil_per_cycle > 0 THEN excluded.est_gil_per_cycle ELSE submarines.est_gil_per_cycle END,
			notes = excluded.notes,
			updated_at = excluded.updated_at
	`, s.FCID(), slot, name, rank, build, route, retUnix, req.EstGilPerCycle, notes, updatedAt)
	if err != nil {
		return domain.SubmarineSlot{}, err
	}

	subs, err := s.ListSubmarines()
	if err != nil {
		return domain.SubmarineSlot{}, err
	}
	for _, sub := range subs {
		if sub.SlotIndex == slot {
			return sub, nil
		}
	}
	return domain.SubmarineSlot{}, ErrNotFound
}

// DeleteSubmarineSlot clears a submarine slot from the fleet table.
func (s *Store) DeleteSubmarineSlot(slot int) error {
	if slot < 1 || slot > 4 {
		return errors.New("slot must be between 1 and 4")
	}
	res, err := s.sql.Exec(`DELETE FROM submarines WHERE fc_id = ? AND slot_index = ?`, s.FCID(), slot)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// RecordManualVoyage logs a completed voyage, resets or schedules next timer, and optionally posts income.
func (s *Store) RecordManualVoyage(slot int, req domain.ManualVoyageRequest, actor string, now time.Time) (domain.VoyageRecord, *domain.Transaction, error) {
	if slot < 1 || slot > 4 {
		return domain.VoyageRecord{}, nil, errors.New("slot must be between 1 and 4")
	}
	if req.SalvagedAccessoriesGil < 0 || req.TotalVendorGil < 0 ||
		req.SalvagedAccessoriesGil > 100_000_000_000 || req.TotalVendorGil > 100_000_000_000 {
		return domain.VoyageRecord{}, nil, errors.New("salvage amounts out of bounds")
	}
	if utf8.RuneCountInString(strings.TrimSpace(req.LootSummary)) > 200 {
		return domain.VoyageRecord{}, nil, errors.New("loot_summary must be at most 200 characters")
	}
	if utf8.RuneCountInString(strings.TrimSpace(req.RouteCode)) > 64 {
		return domain.VoyageRecord{}, nil, errors.New("route_code must be at most 64 characters")
	}
	if req.NextDurationMinutes < 0 || req.NextDurationMinutes > 30*24*60 {
		return domain.VoyageRecord{}, nil, errors.New("next_duration_minutes out of bounds")
	}

	var existingName, existingRoute string
	err := s.sql.QueryRow(`SELECT name, route_code FROM submarines WHERE fc_id = ? AND slot_index = ?`, s.FCID(), slot).Scan(&existingName, &existingRoute)
	if errors.Is(err, sql.ErrNoRows) {
		existingName = fmt.Sprintf("Sub %d", slot)
		existingRoute = "-"
	} else if err != nil {
		return domain.VoyageRecord{}, nil, err
	}

	route := strings.TrimSpace(req.RouteCode)
	if route == "" {
		route = existingRoute
		if route == "" {
			route = "-"
		}
	}
	totalVendor := req.TotalVendorGil
	if totalVendor <= 0 {
		totalVendor = req.SalvagedAccessoriesGil
	}
	lootSummary := strings.TrimSpace(req.LootSummary)
	ts := s.formatNow(now)
	retUnix := now.Unix()
	nextRet := int64(0)
	if req.NextDurationMinutes > 0 {
		nextRet = now.Unix() + int64(req.NextDurationMinutes)*60
	}

	dedupeRaw := fmt.Sprintf("manual|fc%d|%d|%s|%s|%d|%d|%d|%s",
		s.FCID(), slot, existingName, route, now.UnixNano(), req.SalvagedAccessoriesGil, totalVendor, lootSummary)
	sum := sha256.Sum256([]byte(dedupeRaw))
	dedupeKey := hex.EncodeToString(sum[:])

	dbTx, err := s.sql.Begin()
	if err != nil {
		return domain.VoyageRecord{}, nil, err
	}
	defer func() { _ = dbTx.Rollback() }()

	_, err = dbTx.Exec(`
		INSERT INTO submarines
		(fc_id, slot_index, name, rank, build_code, route_code, return_time_unix,
		 current_exp, next_level_exp, salvaged_accessories_gil, total_vendor_gil,
		 est_gil_per_cycle, notes, updated_at)
		VALUES (?, ?, ?, 0, '-', ?, ?, 0, 0, ?, ?, ?, '', ?)
		ON CONFLICT(fc_id, slot_index) DO UPDATE SET
			route_code = excluded.route_code,
			return_time_unix = ?,
			salvaged_accessories_gil = excluded.salvaged_accessories_gil,
			total_vendor_gil = excluded.total_vendor_gil,
			est_gil_per_cycle = CASE WHEN excluded.est_gil_per_cycle > 0 THEN excluded.est_gil_per_cycle ELSE submarines.est_gil_per_cycle END,
			updated_at = excluded.updated_at
	`, s.FCID(), slot, existingName, route, nextRet, req.SalvagedAccessoriesGil, totalVendor, totalVendor, ts, nextRet)
	if err != nil {
		return domain.VoyageRecord{}, nil, err
	}

	res, err := dbTx.Exec(`
		INSERT INTO voyages
		(fc_id, slot_index, submarine_name, completed_at, return_time_unix, route_code,
		 salvaged_accessories_gil, total_vendor_gil, dedupe_key)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, s.FCID(), slot, existingName, ts, retUnix, route, req.SalvagedAccessoriesGil, totalVendor, dedupeKey)
	if err != nil {
		return domain.VoyageRecord{}, nil, err
	}
	voyageID, _ := res.LastInsertId()

	var lootItems []domain.VoyageLootItem
	if lootSummary != "" {
		if _, err := dbTx.Exec(`
			INSERT INTO voyage_loot (voyage_id, item_id, item_name, quantity, vendor_price_each, is_hq)
			VALUES (?, 0, ?, 1, ?, 0)
		`, voyageID, lootSummary, uint32(min(totalVendor, int64(^uint32(0))))); err != nil {
			return domain.VoyageRecord{}, nil, err
		}
		lootItems = append(lootItems, domain.VoyageLootItem{
			ItemID:          0,
			Name:            lootSummary,
			Quantity:        1,
			VendorPriceEach: uint32(min(totalVendor, int64(^uint32(0)))),
		})
	}

	if err := dbTx.Commit(); err != nil {
		return domain.VoyageRecord{}, nil, err
	}

	voyage := domain.VoyageRecord{
		ID:                     voyageID,
		SlotIndex:              slot,
		SubmarineName:          existingName,
		CompletedAt:            ts,
		ReturnTimeUnix:         retUnix,
		RouteCode:              route,
		SalvagedAccessoriesGil: req.SalvagedAccessoriesGil,
		TotalVendorGil:         totalVendor,
		Loot:                   lootItems,
	}

	var createdTx *domain.Transaction
	if req.LogIncome && totalVendor > 0 {
		details := fmt.Sprintf("Sub %d (%s) route %s salvage", slot, existingName, route)
		if lootSummary != "" {
			details += " — " + lootSummary
		}
		norm, nerr := domain.NormalizeTransaction(domain.TransactionCreateRequest{
			Kind:      "income",
			Category:  s.PrimaryWorkshopIncomeCategory(),
			AmountGil: totalVendor,
			Details:   details,
			Source:    "web",
		}, actor, now)
		if nerr == nil {
			saved, serr := s.CreateTransaction(norm, nil)
			if serr == nil {
				createdTx = &saved
			}
		}
	}

	return voyage, createdTx, nil
}

// RecordManualStock sets or adjusts workshop consumables and optionally records an expense entry.
func (s *Store) RecordManualStock(req domain.ManualStockRequest, actor string, now time.Time) (domain.StockSnapshot, *domain.Transaction, error) {
	prev, err := s.LatestStockSnapshot()
	if err != nil {
		return domain.StockSnapshot{}, nil, err
	}

	var chestMRM, bagMRM, chestCer, bagCer, fcCredits int
	if prev != nil {
		chestMRM = prev.ChestMRM
		bagMRM = prev.BagMRM
		chestCer = prev.ChestCeruleum
		bagCer = prev.BagCeruleum
		fcCredits = prev.FCCredits
	}

	if req.ChestMRM != nil {
		chestMRM = *req.ChestMRM
	}
	if req.BagMRM != nil {
		bagMRM = *req.BagMRM
	}
	if req.ChestCeruleum != nil {
		chestCer = *req.ChestCeruleum
	}
	if req.BagCeruleum != nil {
		bagCer = *req.BagCeruleum
	}
	if req.FCCredits != nil {
		fcCredits = *req.FCCredits
	}

	chestMRM = clampStock(chestMRM+req.DeltaMRM, 999999)
	bagMRM = clampStock(bagMRM, 999999)
	chestCer = clampStock(chestCer+req.DeltaCeruleum, 999999)
	bagCer = clampStock(bagCer, 999999)
	fcCredits = clampStock(fcCredits+req.DeltaFCCredits, 999_999_999)

	if req.ExpenseGil < 0 || req.ExpenseGil > 100_000_000_000 {
		return domain.StockSnapshot{}, nil, errors.New("expense_gil out of bounds")
	}

	capturedBy := strings.TrimSpace(req.CapturedBy)
	if capturedBy == "" {
		capturedBy = strings.TrimSpace(actor)
	}
	ts := s.formatNow(now)

	res, err := s.sql.Exec(`
		INSERT INTO stock_snapshots (fc_id, captured_at, captured_by, chest_mrm, bag_mrm, chest_ceruleum, bag_ceruleum, fc_credits)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
	`, s.FCID(), ts, capturedBy, chestMRM, bagMRM, chestCer, bagCer, fcCredits)
	if err != nil {
		return domain.StockSnapshot{}, nil, err
	}
	_, _ = res.LastInsertId()

	snap, err := s.LatestStockSnapshot()
	if err != nil || snap == nil {
		return domain.StockSnapshot{}, nil, err
	}

	var createdTx *domain.Transaction
	if req.ExpenseGil > 0 {
		details := strings.TrimSpace(req.ExpenseDetails)
		if details == "" {
			details = fmt.Sprintf("Workshop stock update (MRM: %d, Ceruleum: %d)", snap.TotalMRM, snap.TotalCeruleum)
		}
		norm, nerr := domain.NormalizeTransaction(domain.TransactionCreateRequest{
			Kind:      "expense",
			Category:  "Consumables Buying",
			AmountGil: req.ExpenseGil,
			Details:   details,
			Source:    "web",
		}, actor, now)
		if nerr == nil {
			saved, serr := s.CreateTransaction(norm, nil)
			if serr == nil {
				createdTx = &saved
			}
		}
	}

	return *snap, createdTx, nil
}

func clampStock(v, maxVal int) int {
	if v < 0 {
		return 0
	}
	if v > maxVal {
		return maxVal
	}
	return v
}

// CreateSubmission stores a player-reported financial entry awaiting officer approval.
func (s *Store) CreateSubmission(userID int64, submitterName string, tx domain.Transaction, now time.Time) (domain.PendingSubmission, error) {
	ts := s.formatNow(now)
	dbTx, err := s.sql.Begin()
	if err != nil {
		return domain.PendingSubmission{}, err
	}
	defer func() { _ = dbTx.Rollback() }()

	if tx.Kind == "withdrawal" {
		netBal, err := memberDepositBalanceTx(dbTx, s.FCID(), tx.MemberName, 0)
		if err != nil {
			return domain.PendingSubmission{}, err
		}
		pendW, err := pendingWithdrawalTotalTx(dbTx, s.FCID(), tx.MemberName)
		if err != nil {
			return domain.PendingSubmission{}, err
		}
		avail := max(0, netBal-pendW)
		if tx.AmountGil > avail {
			return domain.PendingSubmission{}, insufficientBalanceError(tx.MemberName, avail, tx.AmountGil)
		}
	}

	res, err := dbTx.Exec(`
		INSERT INTO pending_submissions
		(fc_id, submitted_by_user_id, submitted_by_name, tx_date, kind, category, scope, member_name,
		 amount_gil, no_interest_days, details, status, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, 0, ?, 'pending', ?)
	`, s.FCID(), userID, strings.TrimSpace(submitterName), tx.TxDate, tx.Kind, tx.Category, tx.Scope,
		tx.MemberName, tx.AmountGil, tx.Details, ts)
	if err != nil {
		return domain.PendingSubmission{}, err
	}
	id, _ := res.LastInsertId()
	if err := dbTx.Commit(); err != nil {
		return domain.PendingSubmission{}, err
	}
	return s.getSubmissionByID(id)
}

func (s *Store) getSubmissionByID(id int64) (domain.PendingSubmission, error) {
	var p domain.PendingSubmission
	var approvedID sql.NullInt64
	err := s.sql.QueryRow(`
		SELECT id, submitted_by_user_id, submitted_by_name, tx_date, kind, category, scope, member_name,
		       amount_gil, details, status, reviewed_by, reviewed_at, review_note,
		       approved_transaction_id, created_at
		FROM pending_submissions WHERE id = ? AND fc_id = ?
	`, id, s.FCID()).Scan(
		&p.ID, &p.SubmittedByUserID, &p.SubmittedByName, &p.TxDate, &p.Kind, &p.Category,
		&p.Scope, &p.MemberName, &p.AmountGil, &p.Details, &p.Status,
		&p.ReviewedBy, &p.ReviewedAt, &p.ReviewNote, &approvedID, &p.CreatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.PendingSubmission{}, ErrNotFound
	}
	if err != nil {
		return domain.PendingSubmission{}, err
	}
	if approvedID.Valid {
		v := approvedID.Int64
		p.ApprovedTransactionID = &v
	}
	loc := s.location()
	p.CreatedAt = domain.NormalizeTimestampToLocation(p.CreatedAt, loc)
	p.ReviewedAt = domain.NormalizeTimestampToLocation(p.ReviewedAt, loc)
	return p, nil
}

// ListSubmissions lists player submissions filtered by status and optional submitter user ID.
func (s *Store) ListSubmissions(statusFilter string, onlyUserID int64) ([]domain.PendingSubmission, error) {
	where := []string{"fc_id = ?"}
	args := []any{s.FCID()}
	if statusFilter != "" && statusFilter != "all" {
		where = append(where, "status = ?")
		args = append(args, statusFilter)
	}
	if onlyUserID > 0 {
		where = append(where, "submitted_by_user_id = ?")
		args = append(args, onlyUserID)
	}
	query := `
		SELECT id, submitted_by_user_id, submitted_by_name, tx_date, kind, category, scope, member_name,
		       amount_gil, details, status, reviewed_by, reviewed_at, review_note,
		       approved_transaction_id, created_at
		FROM pending_submissions`
	if len(where) > 0 {
		query += " WHERE " + strings.Join(where, " AND ")
	}
	query += " ORDER BY CASE status WHEN 'pending' THEN 0 ELSE 1 END, id DESC LIMIT 100"

	rows, err := s.sql.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	loc := s.location()
	out := []domain.PendingSubmission{}
	for rows.Next() {
		var p domain.PendingSubmission
		var approvedID sql.NullInt64
		if err := rows.Scan(
			&p.ID, &p.SubmittedByUserID, &p.SubmittedByName, &p.TxDate, &p.Kind, &p.Category,
			&p.Scope, &p.MemberName, &p.AmountGil, &p.Details, &p.Status,
			&p.ReviewedBy, &p.ReviewedAt, &p.ReviewNote, &approvedID, &p.CreatedAt,
		); err != nil {
			return nil, err
		}
		if approvedID.Valid {
			v := approvedID.Int64
			p.ApprovedTransactionID = &v
		}
		p.CreatedAt = domain.NormalizeTimestampToLocation(p.CreatedAt, loc)
		p.ReviewedAt = domain.NormalizeTimestampToLocation(p.ReviewedAt, loc)
		out = append(out, p)
	}
	return out, rows.Err()
}

// CountPendingSubmissions counts open pending player submissions.
func (s *Store) CountPendingSubmissions() (int, error) {
	var count int
	err := s.sql.QueryRow(`SELECT COUNT(1) FROM pending_submissions WHERE fc_id = ? AND status = 'pending'`, s.FCID()).Scan(&count)
	return count, err
}

// ApproveSubmission atomically converts a pending submission into an official ledger transaction.
func (s *Store) ApproveSubmission(id int64, reviewer, txSource string, now time.Time) (domain.PendingSubmission, domain.Transaction, error) {
	dbTx, err := s.sql.Begin()
	if err != nil {
		return domain.PendingSubmission{}, domain.Transaction{}, err
	}
	defer func() { _ = dbTx.Rollback() }()

	var p domain.PendingSubmission
	err = dbTx.QueryRow(`
		SELECT id, submitted_by_user_id, submitted_by_name, tx_date, kind, category, scope,
		       member_name, amount_gil, details, status, created_at
		FROM pending_submissions WHERE id = ? AND fc_id = ?
	`, id, s.FCID()).Scan(
		&p.ID, &p.SubmittedByUserID, &p.SubmittedByName, &p.TxDate, &p.Kind, &p.Category,
		&p.Scope, &p.MemberName, &p.AmountGil, &p.Details, &p.Status, &p.CreatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.PendingSubmission{}, domain.Transaction{}, ErrNotFound
	}
	if err != nil {
		return domain.PendingSubmission{}, domain.Transaction{}, err
	}
	if p.Status != "pending" {
		return domain.PendingSubmission{}, domain.Transaction{}, ErrConflict
	}

	norm, err := domain.NormalizeTransaction(domain.TransactionCreateRequest{
		Kind:       p.Kind,
		Scope:      p.Scope,
		Category:   p.Category,
		MemberName: p.MemberName,
		AmountGil:  p.AmountGil,
		TxDate:     p.TxDate,
		Details:    p.Details,
		Source:     txSource,
	}, reviewer, now)
	if err != nil {
		return domain.PendingSubmission{}, domain.Transaction{}, err
	}

	if norm.Kind == "withdrawal" {
		avail, err := memberDepositBalanceTx(dbTx, s.FCID(), norm.MemberName, 0)
		if err != nil {
			return domain.PendingSubmission{}, domain.Transaction{}, err
		}
		if norm.AmountGil > avail {
			return domain.PendingSubmission{}, domain.Transaction{}, insufficientBalanceError(norm.MemberName, avail, norm.AmountGil)
		}
	}

	txRes, err := dbTx.Exec(`
		INSERT INTO transactions
		(fc_id, tx_date, kind, category, scope, member_name, amount_gil, chest_flow_gil,
		 asset_impact_gil, no_interest_days, details, source, created_by, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, 0, ?, ?, ?, ?)
	`, s.FCID(), norm.TxDate, norm.Kind, norm.Category, norm.Scope, norm.MemberName, norm.AmountGil,
		norm.ChestFlowGil, norm.AssetImpactGil, norm.Details,
		norm.Source, norm.CreatedBy, norm.CreatedAt)
	if err != nil {
		return domain.PendingSubmission{}, domain.Transaction{}, err
	}
	txID, _ := txRes.LastInsertId()
	norm.ID = txID

	if norm.MemberName != "" {
		_, _ = dbTx.Exec(`
			INSERT OR IGNORE INTO members (fc_id, character_name, discord_user_id, role, is_active, created_at)
			VALUES (?, ?, '', 'member', 1, ?)
		`, s.FCID(), norm.MemberName, norm.CreatedAt)
	}

	ts := s.formatNow(now)
	res, err := dbTx.Exec(`
		UPDATE pending_submissions
		SET status = 'approved', reviewed_by = ?, reviewed_at = ?, approved_transaction_id = ?
		WHERE id = ? AND fc_id = ? AND status = 'pending'
	`, strings.TrimSpace(reviewer), ts, txID, id, s.FCID())
	if err != nil {
		return domain.PendingSubmission{}, domain.Transaction{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return domain.PendingSubmission{}, domain.Transaction{}, ErrConflict
	}

	if err := dbTx.Commit(); err != nil {
		return domain.PendingSubmission{}, domain.Transaction{}, err
	}

	if ordered, oerr := s.ListOrderedTransactions(); oerr == nil {
		for _, item := range ordered {
			if item.ID == txID {
				norm.ChestBalance = item.ChestBalance
				break
			}
		}
	}
	updatedSubm, _ := s.getSubmissionByID(id)
	return updatedSubm, norm, nil
}

// RejectSubmission marks a pending submission rejected with an optional note.
func (s *Store) RejectSubmission(id int64, reviewer, note string, now time.Time) (domain.PendingSubmission, error) {
	if utf8.RuneCountInString(strings.TrimSpace(note)) > 200 {
		return domain.PendingSubmission{}, errors.New("review_note must be at most 200 characters")
	}
	cur, err := s.getSubmissionByID(id)
	if err != nil {
		return domain.PendingSubmission{}, err
	}
	if cur.Status != "pending" {
		return domain.PendingSubmission{}, ErrConflict
	}
	ts := s.formatNow(now)
	res, err := s.sql.Exec(`
		UPDATE pending_submissions
		SET status = 'rejected', reviewed_by = ?, reviewed_at = ?, review_note = ?
		WHERE id = ? AND fc_id = ? AND status = 'pending'
	`, strings.TrimSpace(reviewer), ts, strings.TrimSpace(note), id, s.FCID())
	if err != nil {
		return domain.PendingSubmission{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return domain.PendingSubmission{}, ErrConflict
	}
	return s.getSubmissionByID(id)
}

// DeleteSubmission allows members to withdraw their own pending report (or officers to delete any).
func (s *Store) DeleteSubmission(id int64, callerUserID int64, isOfficer bool) error {
	cur, err := s.getSubmissionByID(id)
	if err != nil {
		return err
	}
	if !isOfficer {
		if callerUserID <= 0 || cur.SubmittedByUserID != callerUserID || cur.Status != "pending" {
			return ErrConflict
		}
	}
	res, err := s.sql.Exec(`DELETE FROM pending_submissions WHERE id = ? AND fc_id = ?`, id, s.FCID())
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// ListResources returns all tracked FC chest resource items ordered by category and name.
func (s *Store) ListResources() ([]domain.ChestResource, error) {
	rows, err := s.sql.Query(`
		SELECT id, name, category, quantity, target_quantity, unit, chest_tab, notes, updated_by, updated_at
		FROM chest_resources
		WHERE fc_id = ?
		ORDER BY category ASC, name COLLATE NOCASE ASC
	`, s.FCID())
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	loc := s.location()
	out := []domain.ChestResource{}
	for rows.Next() {
		var r domain.ChestResource
		if err := rows.Scan(
			&r.ID, &r.Name, &r.Category, &r.Quantity, &r.TargetQuantity,
			&r.Unit, &r.ChestTab, &r.Notes, &r.UpdatedBy, &r.UpdatedAt,
		); err != nil {
			return nil, err
		}
		r.UpdatedAt = domain.NormalizeTimestampToLocation(r.UpdatedAt, loc)
		out = append(out, r)
	}
	return out, rows.Err()
}

// UpsertResource inserts or updates a chest watchlist resource by unique name.
func (s *Store) UpsertResource(res domain.ChestResource, actor string, now time.Time) (domain.ChestResource, error) {
	name := strings.TrimSpace(res.Name)
	if name == "" || utf8.RuneCountInString(name) > 80 {
		return domain.ChestResource{}, errors.New("resource name must be 1-80 characters")
	}
	cat := strings.TrimSpace(res.Category)
	if cat == "" {
		cat = "General"
	}
	if utf8.RuneCountInString(cat) > 40 {
		return domain.ChestResource{}, errors.New("category must be at most 40 characters")
	}
	unit := strings.TrimSpace(res.Unit)
	if unit == "" {
		unit = "pcs"
	}
	if utf8.RuneCountInString(unit) > 20 || utf8.RuneCountInString(strings.TrimSpace(res.ChestTab)) > 32 ||
		utf8.RuneCountInString(strings.TrimSpace(res.Notes)) > 200 {
		return domain.ChestResource{}, errors.New("resource field exceeds length limit")
	}
	qty := clampStock(res.Quantity, 999999)
	target := clampStock(res.TargetQuantity, 999999)
	ts := s.formatNow(now)
	cleanActor := strings.TrimSpace(actor)

	_, err := s.sql.Exec(`
		INSERT INTO chest_resources (fc_id, name, category, quantity, target_quantity, unit, chest_tab, notes, updated_by, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(fc_id, name) DO UPDATE SET
			category = excluded.category,
			quantity = excluded.quantity,
			target_quantity = excluded.target_quantity,
			unit = excluded.unit,
			chest_tab = excluded.chest_tab,
			notes = excluded.notes,
			updated_by = excluded.updated_by,
			updated_at = excluded.updated_at
	`, s.FCID(), name, cat, qty, target, unit, strings.TrimSpace(res.ChestTab), strings.TrimSpace(res.Notes), cleanActor, ts)
	if err != nil {
		return domain.ChestResource{}, err
	}

	var out domain.ChestResource
	err = s.sql.QueryRow(`
		SELECT id, name, category, quantity, target_quantity, unit, chest_tab, notes, updated_by, updated_at
		FROM chest_resources WHERE fc_id = ? AND name = ? LIMIT 1
	`, s.FCID(), name).Scan(
		&out.ID, &out.Name, &out.Category, &out.Quantity, &out.TargetQuantity,
		&out.Unit, &out.ChestTab, &out.Notes, &out.UpdatedBy, &out.UpdatedAt,
	)
	if err != nil {
		return domain.ChestResource{}, err
	}
	out.UpdatedAt = domain.NormalizeTimestampToLocation(out.UpdatedAt, s.location())
	return out, nil
}

// UpdateResource updates or adjusts quantity on an existing chest resource row by ID.
func (s *Store) UpdateResource(
	id int64,
	name, category, unit, chestTab, notes string,
	qty *int,
	deltaQty int,
	targetQty *int,
	actor string,
	now time.Time,
) (domain.ChestResource, error) {
	var cur domain.ChestResource
	err := s.sql.QueryRow(`
		SELECT id, name, category, quantity, target_quantity, unit, chest_tab, notes, updated_by, updated_at
		FROM chest_resources WHERE id = ? AND fc_id = ?
	`, id, s.FCID()).Scan(
		&cur.ID, &cur.Name, &cur.Category, &cur.Quantity, &cur.TargetQuantity,
		&cur.Unit, &cur.ChestTab, &cur.Notes, &cur.UpdatedBy, &cur.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.ChestResource{}, ErrNotFound
	}
	if err != nil {
		return domain.ChestResource{}, err
	}

	if strings.TrimSpace(name) != "" {
		if utf8.RuneCountInString(strings.TrimSpace(name)) > 80 {
			return domain.ChestResource{}, errors.New("resource name must be at most 80 characters")
		}
		cur.Name = strings.TrimSpace(name)
	}
	if strings.TrimSpace(category) != "" {
		cur.Category = strings.TrimSpace(category)
	}
	if strings.TrimSpace(unit) != "" {
		cur.Unit = strings.TrimSpace(unit)
	}
	if chestTab != "" {
		cur.ChestTab = strings.TrimSpace(chestTab)
	}
	if notes != "" {
		cur.Notes = strings.TrimSpace(notes)
	}
	if qty != nil {
		cur.Quantity = clampStock(*qty, 999999)
	}
	if deltaQty != 0 {
		cur.Quantity = clampStock(cur.Quantity+deltaQty, 999999)
	}
	if targetQty != nil {
		cur.TargetQuantity = clampStock(*targetQty, 999999)
	}

	ts := s.formatNow(now)
	_, err = s.sql.Exec(`
		UPDATE chest_resources
		SET name = ?, category = ?, quantity = ?, target_quantity = ?, unit = ?, chest_tab = ?, notes = ?, updated_by = ?, updated_at = ?
		WHERE id = ? AND fc_id = ?
	`, cur.Name, cur.Category, cur.Quantity, cur.TargetQuantity, cur.Unit, cur.ChestTab, cur.Notes, strings.TrimSpace(actor), ts, id, s.FCID())
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return domain.ChestResource{}, ErrConflict
		}
		return domain.ChestResource{}, err
	}
	cur.UpdatedBy = strings.TrimSpace(actor)
	cur.UpdatedAt = ts
	return cur, nil
}

// DeleteResource removes a chest resource entry by ID.
func (s *Store) DeleteResource(id int64) error {
	res, err := s.sql.Exec(`DELETE FROM chest_resources WHERE id = ? AND fc_id = ?`, id, s.FCID())
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// TryClaimAlertKey records an alert key once; returns true only the first time it is claimed.
func (s *Store) TryClaimAlertKey(key string, now time.Time) (bool, error) {
	res, err := s.sql.Exec(`INSERT OR IGNORE INTO alert_state (alert_key, fired_at) VALUES (?, ?)`, key, s.formatNow(now))
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

func parseLocalKind(raw any) string {
	switch v := raw.(type) {
	case float64:
		switch int(v) {
		case 0:
			return "deposit"
		case 1, 4:
			return "income"
		case 2, 3:
			return "expense"
		case 5:
			return "withdrawal"
		}
	case string:
		low := strings.ToLower(strings.TrimSpace(v))
		switch low {
		case "loan":
			return "expense"
		case "repay", "repayment":
			return "income"
		default:
			return low
		}
	}
	return ""
}

// ImportLocalBackup idempotently imports standalone CompanyLedger LocalLedgerData JSON.
func (s *Store) ImportLocalBackup(req domain.LocalBackupImportRequest, actor string, now time.Time) (txImported, auditsImported, voyagesImported, skipped int, err error) {
	var normalizedTxs []domain.Transaction
	for _, rawTx := range req.Transactions {
		kind := parseLocalKind(rawTx.Kind)
		if kind == "" {
			skipped++
			continue
		}
		norm, nerr := domain.NormalizeTransaction(domain.TransactionCreateRequest{
			Kind:       kind,
			Scope:      rawTx.Scope,
			Category:   rawTx.Category,
			MemberName: rawTx.MemberName,
			AmountGil:  rawTx.AmountGil,
			TxDate:     rawTx.TxDate,
			Details:    rawTx.Details,
			Source:     "import",
		}, actor, now)
		if nerr != nil {
			skipped++
			continue
		}
		if rawTx.CreatedAtUtc != "" {
			norm.CreatedAt = domain.FormatServerTimestamp(rawTx.CreatedAtUtc, now)
		}
		sum := sha256.Sum256([]byte(fmt.Sprintf(
			"localtx|%s|%s|%s|%s|%d|%s|%s",
			norm.TxDate, norm.Kind, norm.MemberName, norm.Category, norm.AmountGil, rawTx.CreatedAtUtc, norm.Details,
		)))
		norm.DedupeKey = "localtx:" + hex.EncodeToString(sum[:])
		normalizedTxs = append(normalizedTxs, norm)
	}
	if len(normalizedTxs) > 0 {
		imp, sk, ierr := s.ImportTransactions(normalizedTxs)
		if ierr != nil {
			return 0, 0, 0, 0, ierr
		}
		txImported += imp
		skipped += sk
	}

	for _, a := range req.Audits {
		auditedAt := domain.FormatServerTimestamp(a.AuditedAtUtc, now)
		auditedBy := strings.TrimSpace(a.AuditedBy)
		if auditedBy == "" {
			auditedBy = actor
		}
		var exists int
		if err := s.sql.QueryRow(`
			SELECT COUNT(1) FROM chest_audits WHERE fc_id = ? AND audited_at = ? AND actual_gil = ? AND audited_by = ?
		`, s.FCID(), auditedAt, a.ActualGil, auditedBy).Scan(&exists); err == nil && exists > 0 {
			skipped++
			continue
		}
		_, rerr := s.RecordChestAudit(domain.ChestAuditCreateRequest{
			ActualGil: a.ActualGil,
			AuditedBy: auditedBy,
			AuditDate: a.AuditDate,
			Notes:     a.Notes,
			Source:    "import",
		}, actor, now)
		if rerr != nil {
			skipped++
			continue
		}
		auditsImported++
	}

	dbTx, err := s.sql.Begin()
	if err != nil {
		return txImported, auditsImported, 0, skipped, err
	}
	defer func() { _ = dbTx.Rollback() }()

	for _, v := range req.Voyages {
		dkey := strings.TrimSpace(v.DedupeKey)
		if dkey == "" {
			sum := sha256.Sum256([]byte(fmt.Sprintf("localv|fc%d|%d|%s|%d|%s|%d", s.FCID(), v.SlotIndex, v.SubmarineName, v.ReturnTimeUnix, v.RouteCode, v.TotalVendorGil)))
			dkey = hex.EncodeToString(sum[:])
		} else {
			dkey = fmt.Sprintf("fc%d:%s", s.FCID(), dkey)
		}
		completedAt := domain.FormatServerTimestamp(v.CompletedAtUtc, now)
		res, err := dbTx.Exec(`
			INSERT OR IGNORE INTO voyages
			(fc_id, slot_index, submarine_name, completed_at, return_time_unix, route_code,
			 salvaged_accessories_gil, total_vendor_gil, dedupe_key)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
		`, s.FCID(), v.SlotIndex, strings.TrimSpace(v.SubmarineName), completedAt, v.ReturnTimeUnix,
			strings.TrimSpace(v.RouteCode), v.SalvagedAccessoriesGil, v.TotalVendorGil, dkey)
		if err != nil {
			skipped++
			continue
		}
		if n, _ := res.RowsAffected(); n > 0 {
			voyagesImported++
			vid, _ := res.LastInsertId()
			for _, item := range v.Loot {
				hq := 0
				if item.IsHQ {
					hq = 1
				}
				_, _ = dbTx.Exec(`
					INSERT INTO voyage_loot (voyage_id, item_id, item_name, quantity, vendor_price_each, is_hq)
					VALUES (?, ?, ?, ?, ?, ?)
				`, vid, item.ItemID, item.Name, item.Quantity, item.VendorPriceEach, hq)
			}
		} else {
			skipped++
		}
	}

	for _, st := range req.StockHistory {
		capturedAt := domain.FormatServerTimestamp(st.CapturedAtUtc, now)
		var exists int
		_ = dbTx.QueryRow(`SELECT COUNT(1) FROM stock_snapshots WHERE fc_id = ? AND captured_at = ?`, s.FCID(), capturedAt).Scan(&exists)
		if exists > 0 {
			continue
		}
		_, _ = dbTx.Exec(`
			INSERT INTO stock_snapshots (fc_id, captured_at, captured_by, chest_mrm, bag_mrm, chest_ceruleum, bag_ceruleum, fc_credits)
			VALUES (?, ?, ?, ?, ?, ?, ?, 0)
		`, s.FCID(), capturedAt, actor, st.ChestMrm, st.BagMrm, st.ChestCeruleum, st.BagCeruleum)
	}

	if err := dbTx.Commit(); err != nil {
		return txImported, auditsImported, voyagesImported, skipped, err
	}
	return txImported, auditsImported, voyagesImported, skipped, nil
}
