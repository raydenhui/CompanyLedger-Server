package domain

import (
	"errors"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

var (
	datePattern = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)
	gilPattern  = regexp.MustCompile(`^\d+(?:\.\d+)?$`)
)

// ParseGil parses human-friendly Gil amounts such as "450k", "1.25m", "2b", or "1,500,000 Gil".
func ParseGil(raw string) (int64, error) {
	cleaned := strings.ToLower(strings.TrimSpace(raw))
	cleaned = strings.ReplaceAll(cleaned, ",", "")
	cleaned = strings.ReplaceAll(cleaned, "_", "")
	cleaned = strings.ReplaceAll(cleaned, " ", "")
	cleaned = strings.TrimSuffix(cleaned, "gil")
	if cleaned == "" {
		return 0, errors.New("gil amount is required")
	}
	if strings.HasPrefix(cleaned, "-") {
		return 0, errors.New("gil amount cannot be negative")
	}
	cleaned = strings.TrimPrefix(cleaned, "+")

	mult := float64(1)
	switch {
	case strings.HasSuffix(cleaned, "b"):
		mult = 1_000_000_000
		cleaned = strings.TrimSuffix(cleaned, "b")
	case strings.HasSuffix(cleaned, "m"):
		mult = 1_000_000
		cleaned = strings.TrimSuffix(cleaned, "m")
	case strings.HasSuffix(cleaned, "k"):
		mult = 1_000
		cleaned = strings.TrimSuffix(cleaned, "k")
	}
	if !gilPattern.MatchString(cleaned) {
		return 0, fmt.Errorf("invalid gil amount %q", raw)
	}
	val, err := strconv.ParseFloat(cleaned, 64)
	if err != nil || math.IsNaN(val) || math.IsInf(val, 0) {
		return 0, fmt.Errorf("invalid gil amount %q", raw)
	}
	scaled := math.Round(val * mult)
	if scaled < 1 || scaled > 100_000_000_000 || math.IsInf(scaled, 0) {
		return 0, errors.New("gil amount must be between 1 and 100,000,000,000")
	}
	return int64(scaled), nil
}

// NormalizeDate returns a validated YYYY-MM-DD date string, defaulting to today in now's location.
func NormalizeDate(raw string, now time.Time) (string, error) {
	cleaned := strings.TrimSpace(raw)
	if cleaned == "" {
		return now.Format("2006-01-02"), nil
	}
	if !datePattern.MatchString(cleaned) {
		return "", fmt.Errorf("date must use YYYY-MM-DD format, got %q", raw)
	}
	if _, err := time.Parse("2006-01-02", cleaned); err != nil {
		return "", fmt.Errorf("invalid calendar date %q: %w", raw, err)
	}
	return cleaned, nil
}

// ParseTimestamp parses RFC3339Nano or RFC3339 timestamps.
func ParseTimestamp(raw string) (time.Time, error) {
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339} {
		if ts, err := time.Parse(layout, raw); err == nil {
			return ts, nil
		}
	}
	return time.Time{}, fmt.Errorf("invalid timestamp %q", raw)
}

// FormatServerTimestamp parses an optional RFC3339 timestamp and formats it in now's location.
func FormatServerTimestamp(raw string, now time.Time) string {
	loc := now.Location()
	if loc == nil {
		loc = time.Local
	}
	cleaned := strings.TrimSpace(raw)
	if cleaned == "" {
		return now.In(loc).Format(time.RFC3339)
	}
	if ts, err := ParseTimestamp(cleaned); err == nil {
		return ts.In(loc).Format(time.RFC3339)
	}
	return cleaned
}

// NormalizeTimestampToLocation converts a stored RFC3339 timestamp into loc.
func NormalizeTimestampToLocation(raw string, loc *time.Location) string {
	cleaned := strings.TrimSpace(raw)
	if cleaned == "" {
		return ""
	}
	if loc == nil {
		loc = time.Local
	}
	if ts, err := ParseTimestamp(cleaned); err == nil {
		return ts.In(loc).Format(time.RFC3339)
	}
	return cleaned
}

// NormalizeCategory maps aliases and trims categories for income or expense rows.
func NormalizeCategory(kind, raw string) string {
	cleaned := strings.TrimSpace(raw)
	if cleaned == "" {
		switch kind {
		case "deposit":
			return "Member Deposit"
		case "withdrawal":
			return "Member Withdrawal"
		case "legacy_investment":
			return "Legacy Investment"
		default:
			return "Others"
		}
	}
	low := strings.ToLower(cleaned)
	if kind == "income" {
		switch low {
		case "sub", "subs", "submarine", "submarines", "workshop":
			return "Submarine / Workshop"
		case "mb", "market", "marketboard", "market board", "craft", "crafting":
			return "Market Board / Crafting"
		case "other", "others":
			return "Others"
		}
	}
	if kind == "expense" {
		switch low {
		case "sub", "subs", "submarine", "submarines", "workshop":
			return "Submarine / Workshop"
		case "house", "housing", "furniture":
			return "Housing"
		case "consumable", "consumables", "consumables buying", "mrm", "ceruleum", "repair":
			return "Consumables Buying"
		case "fund", "member fund", "member continuing fund":
			return "Member Continuing Fund"
		case "other", "others":
			return "Others"
		}
	}
	return cleaned
}

// NormalizeTransaction validates and normalizes an incoming transaction into canonical form.
func NormalizeTransaction(req TransactionCreateRequest, actor string, now time.Time) (Transaction, error) {
	if req.AmountGil <= 0 || req.AmountGil > 100_000_000_000 {
		return Transaction{}, errors.New("amount_gil must be between 1 and 100,000,000,000")
	}
	if len([]rune(strings.TrimSpace(req.Details))) > 500 {
		return Transaction{}, errors.New("details must be at most 500 characters")
	}

	kind := strings.ToLower(strings.TrimSpace(req.Kind))
	switch kind {
	case "withdraw":
		kind = "withdrawal"
	case "deposit", "withdrawal", "income", "expense", "legacy_investment":
	default:
		return Transaction{}, fmt.Errorf("unsupported transaction kind: %q", req.Kind)
	}

	dateStr, err := NormalizeDate(req.TxDate, now)
	if err != nil {
		return Transaction{}, err
	}

	member := strings.TrimSpace(req.MemberName)
	if (kind == "deposit" || kind == "withdrawal") && member == "" {
		return Transaction{}, fmt.Errorf("member_name is required for %s", kind)
	}

	category := NormalizeCategory(kind, req.Category)
	scope := strings.ToLower(strings.TrimSpace(req.Scope))
	if scope == "" {
		switch kind {
		case "deposit", "withdrawal":
			scope = "member_capital"
		case "legacy_investment":
			scope = "pass_through"
		default:
			scope = "operating"
		}
	}
	if scope != "member_capital" && scope != "operating" && scope != "pass_through" {
		return Transaction{}, fmt.Errorf("unsupported scope %q", req.Scope)
	}

	var flow, impact int64
	switch kind {
	case "deposit":
		flow = req.AmountGil
		impact = req.AmountGil
	case "withdrawal":
		flow = -req.AmountGil
		impact = -req.AmountGil
	case "income":
		flow = req.AmountGil
		impact = req.AmountGil
	case "expense":
		flow = -req.AmountGil
		impact = -req.AmountGil
	case "legacy_investment":
		flow = -req.AmountGil
		impact = 0
	}

	source := strings.TrimSpace(req.Source)
	if source == "" {
		source = "web"
	}

	return Transaction{
		TxDate:         dateStr,
		Kind:           kind,
		Category:       category,
		Scope:          scope,
		MemberName:     member,
		AmountGil:      req.AmountGil,
		ChestFlowGil:   flow,
		AssetImpactGil: impact,
		Details:        strings.TrimSpace(req.Details),
		Source:         source,
		CreatedBy:      strings.TrimSpace(actor),
		CreatedAt:      now.Format(time.RFC3339),
	}, nil
}

// ComputeRunningBalances sorts transactions chronologically and populates ChestBalance.
func ComputeRunningBalances(txs []Transaction) []Transaction {
	ordered := make([]Transaction, len(txs))
	copy(ordered, txs)
	sort.SliceStable(ordered, func(i, j int) bool {
		if ordered[i].TxDate != ordered[j].TxDate {
			return ordered[i].TxDate < ordered[j].TxDate
		}
		return ordered[i].ID < ordered[j].ID
	})

	var balance int64
	for i := range ordered {
		balance += ordered[i].ChestFlowGil
		ordered[i].ChestBalance = balance
	}
	return ordered
}

// ComputeOverview calculates treasury KPIs, reconciliation, and chart series from ordered ledger rows.
func ComputeOverview(settings FCSettings, orderedTxs []Transaction, latestAudit *ChestAudit) OverviewResponse {
	return ComputeOverviewWithCategories(settings, orderedTxs, latestAudit, nil, nil)
}

// ComputeOverviewWithCategories calculates overview KPIs using custom FC categories and budget funds.
func ComputeOverviewWithCategories(
	settings FCSettings,
	orderedTxs []Transaction,
	latestAudit *ChestAudit,
	categories []FCCategory,
	funds []BudgetFund,
) OverviewResponse {
	fcID := settings.ID
	if fcID <= 0 {
		fcID = 1
	}
	preset := settings.Preset
	if preset == "" {
		preset = PresetSimpleTreasury
	}
	privacy := settings.PrivacyMode
	if privacy == "" {
		privacy = PrivacyOpen
	}
	deltaMode := settings.DeltaAutoAuditMode
	if deltaMode == "" {
		deltaMode = DeltaModeRecordOnly
	}
	resp := OverviewResponse{
		FCID:                fcID,
		Slug:                settings.Slug,
		FCName:              settings.FCName,
		World:               settings.World,
		Preset:              preset,
		PrivacyMode:         privacy,
		AutoLogVoyageIncome: settings.AutoLogVoyageIncome,
		DeltaAutoAuditMode:  deltaMode,
		TotalRecords:        len(orderedTxs),
		SavingsGoalName:     settings.SavingsGoalName,
		SavingsGoalGil:      settings.SavingsGoalGil,
		Modules:             ModuleFlagsFromSettings(settings),
		BudgetFunds:         []BudgetFund{},
		LatestAudit:         latestAudit,
		ExpenseBreakdown:    []ExpenseBreakdownItem{},
		BalanceHistory:      []BalancePoint{},
	}

	memberNetCap := make(map[string]int64)
	expenseByCat := make(map[string]*ExpenseBreakdownItem)
	balanceByDate := make(map[string]int64)
	var dates []string

	for _, tx := range orderedTxs {
		if tx.TxDate > resp.LastTransactionDate {
			resp.LastTransactionDate = tx.TxDate
		}

		resp.ChestBalanceGil += tx.ChestFlowGil
		resp.TotalAssetsGil += tx.AssetImpactGil

		if _, seen := balanceByDate[tx.TxDate]; !seen {
			dates = append(dates, tx.TxDate)
		}
		balanceByDate[tx.TxDate] = tx.ChestBalance

		switch tx.Kind {
		case "deposit":
			resp.MemberDepositsGil += tx.AmountGil
			if key := strings.ToLower(strings.TrimSpace(tx.MemberName)); key != "" {
				memberNetCap[key] += tx.AmountGil
			}
		case "withdrawal":
			resp.MemberDepositsGil -= tx.AmountGil
			resp.MemberWithdrawalsGil += tx.AmountGil
			if key := strings.ToLower(strings.TrimSpace(tx.MemberName)); key != "" {
				memberNetCap[key] -= tx.AmountGil
			}
		case "income":
			if tx.Scope == "pass_through" {
				resp.PassThroughIncomeGil += tx.AmountGil
			} else {
				resp.OperatingIncomeGil += tx.AmountGil
			}
			if IsWorkshopCategory("income", tx.Category, categories) {
				resp.SubRevenueGil += tx.AmountGil
			}
		case "expense":
			if tx.Scope == "pass_through" {
				resp.PassThroughExpenseGil += tx.AmountGil
			} else {
				resp.OperatingExpenseGil += tx.AmountGil
				item, ok := expenseByCat[tx.Category]
				if !ok {
					item = &ExpenseBreakdownItem{Category: tx.Category}
					expenseByCat[tx.Category] = item
				}
				item.AmountGil += tx.AmountGil
				item.Entries++
			}
			if tx.Category == "Housing" && tx.Scope != "pass_through" {
				resp.HousingExpenseGil += tx.AmountGil
			}
			if IsWorkshopCategory("expense", tx.Category, categories) {
				resp.SubCapexGil += tx.AmountGil
			}
		}
	}

	for _, net := range memberNetCap {
		if net > 0 {
			resp.ContributingMembers++
		}
	}
	resp.NetOperatingGil = resp.OperatingIncomeGil - resp.OperatingExpenseGil
	resp.SubNetGil = resp.SubRevenueGil - resp.SubCapexGil
	resp.HousingSubNetGil = resp.HousingExpenseGil - resp.SubNetGil

	expectedAssets := resp.MemberDepositsGil + resp.NetOperatingGil
	resp.ReconciliationOK = expectedAssets == resp.TotalAssetsGil &&
		resp.TotalAssetsGil == resp.ChestBalanceGil

	for _, item := range expenseByCat {
		if resp.OperatingExpenseGil > 0 {
			item.Percent = math.Round((float64(item.AmountGil)/float64(resp.OperatingExpenseGil))*1000) / 10
		}
		resp.ExpenseBreakdown = append(resp.ExpenseBreakdown, *item)
	}
	sort.Slice(resp.ExpenseBreakdown, func(i, j int) bool {
		return resp.ExpenseBreakdown[i].AmountGil > resp.ExpenseBreakdown[j].AmountGil
	})

	sort.Strings(dates)
	for _, d := range dates {
		resp.BalanceHistory = append(resp.BalanceHistory, BalancePoint{
			Date:            d,
			ChestBalanceGil: balanceByDate[d],
		})
	}
	if len(funds) > 0 {
		resp.BudgetFunds = ComputeBudgetFunds(funds, resp, orderedTxs)
	}
	return resp
}

// IsWorkshopCategory checks whether a category counts toward Submarine/Workshop ROI metrics.
func IsWorkshopCategory(kind, category string, categories []FCCategory) bool {
	cat := strings.TrimSpace(category)
	if cat == "" {
		return false
	}
	if len(categories) > 0 {
		for _, c := range categories {
			if strings.EqualFold(c.Kind, kind) && strings.EqualFold(strings.TrimSpace(c.Name), cat) {
				return c.IsWorkshopMetric
			}
		}
	}
	low := strings.ToLower(cat)
	return low == "submarine / workshop" || low == "submarines / workshop"
}

// ComputeBudgetFunds calculates current Gil and progress percent for each configurable fund card.
func ComputeBudgetFunds(funds []BudgetFund, overview OverviewResponse, orderedTxs []Transaction) []BudgetFund {
	out := make([]BudgetFund, len(funds))
	for i, f := range funds {
		item := f
		filter := strings.ToLower(strings.TrimSpace(f.CategoryFilter))
		switch f.Mode {
		case FundModeDonations:
			item.CurrentGil = overview.MemberDepositsGil
		case FundModeCategoryNet:
			var inc, exp int64
			for _, tx := range orderedTxs {
				if tx.Scope == "pass_through" {
					continue
				}
				if filter != "" && !strings.EqualFold(strings.TrimSpace(tx.Category), filter) {
					continue
				}
				if tx.Kind == "income" {
					inc += tx.AmountGil
				} else if tx.Kind == "expense" {
					exp += tx.AmountGil
				}
			}
			item.CurrentGil = inc - exp
		case FundModeCategoryExpense:
			var exp int64
			for _, tx := range orderedTxs {
				if tx.Scope == "pass_through" || tx.Kind != "expense" {
					continue
				}
				if filter != "" && !strings.EqualFold(strings.TrimSpace(tx.Category), filter) {
					continue
				}
				exp += tx.AmountGil
			}
			item.CurrentGil = exp
		default:
			item.CurrentGil = overview.ChestBalanceGil
		}
		if item.TargetGil > 0 {
			pct := math.Round((float64(item.CurrentGil)/float64(item.TargetGil))*1000) / 10
			if pct < 0 {
				pct = 0
			} else if pct > 999.9 {
				pct = 999.9
			}
			item.ProgressPercent = pct
		}
		out[i] = item
	}
	return out
}

// ComputeMembers builds per-member deposit, withdrawal, and share totals.
func ComputeMembers(
	roster []Member,
	orderedTxs []Transaction,
) MembersResponse {
	byName := make(map[string]*MemberFinancialSummary)
	ensure := func(name string) *MemberFinancialSummary {
		display := strings.TrimSpace(name)
		if display == "" {
			return nil
		}
		normKey := strings.ToLower(display)
		if s, ok := byName[normKey]; ok {
			return s
		}
		s := &MemberFinancialSummary{
			Name:        display,
			IsActive:    true,
			LastDeposit: "-",
		}
		byName[normKey] = s
		return s
	}

	for _, m := range roster {
		s := ensure(m.CharacterName)
		if s != nil {
			s.ID = m.ID
			s.Role = m.Role
			s.DiscordUserID = m.DiscordUserID
			s.IsActive = m.IsActive
		}
	}

	for _, tx := range orderedTxs {
		s := ensure(tx.MemberName)
		if s == nil {
			continue
		}
		switch tx.Kind {
		case "deposit":
			s.GrossDeposit += tx.AmountGil
			s.TotalDeposit += tx.AmountGil
			s.DepositCount++
			if s.LastDeposit == "-" || tx.TxDate > s.LastDeposit {
				s.LastDeposit = tx.TxDate
			}
		case "withdrawal":
			s.TotalWithdrawn += tx.AmountGil
			s.TotalDeposit -= tx.AmountGil
			s.WithdrawalCount++
		}
	}

	var totalPositiveDeposits int64
	for _, s := range byName {
		if s.TotalDeposit > 0 {
			totalPositiveDeposits += s.TotalDeposit
		}
	}

	var members []MemberFinancialSummary
	total := MemberFinancialSummary{
		Name:        "TOTAL",
		LastDeposit: "-",
	}

	for _, ptr := range byName {
		s := *ptr
		if s.TotalDeposit > 0 && totalPositiveDeposits > 0 {
			s.SharePercent = math.Round((float64(s.TotalDeposit)/float64(totalPositiveDeposits))*1000) / 10
		}

		total.TotalDeposit += s.TotalDeposit
		total.GrossDeposit += s.GrossDeposit
		total.TotalWithdrawn += s.TotalWithdrawn
		total.DepositCount += s.DepositCount
		total.WithdrawalCount += s.WithdrawalCount
		if s.LastDeposit != "-" && (total.LastDeposit == "-" || s.LastDeposit > total.LastDeposit) {
			total.LastDeposit = s.LastDeposit
		}
		members = append(members, s)
	}

	if total.TotalDeposit > 0 {
		total.SharePercent = 100.0
	}

	sort.Slice(members, func(i, j int) bool {
		if members[i].TotalDeposit != members[j].TotalDeposit {
			return members[i].TotalDeposit > members[j].TotalDeposit
		}
		return members[i].Name < members[j].Name
	})

	if members == nil {
		members = []MemberFinancialSummary{}
	}

	return MembersResponse{
		Total:   total,
		Members: members,
	}
}

// ComputeSubmarineROI derives submersible CAPEX, revenue, net, and ROI percentage.
func ComputeSubmarineROI(orderedTxs []Transaction) SubmarineROI {
	return ComputeSubmarineROIWithCategories(orderedTxs, nil)
}

// ComputeSubmarineROIWithCategories derives workshop ROI using the FC's configured category tags.
func ComputeSubmarineROIWithCategories(orderedTxs []Transaction, categories []FCCategory) SubmarineROI {
	var roi SubmarineROI
	for _, tx := range orderedTxs {
		if tx.Scope == "pass_through" {
			continue
		}
		if tx.Kind == "expense" && IsWorkshopCategory("expense", tx.Category, categories) {
			roi.CapexGil += tx.AmountGil
			roi.ExpenseEntries++
		} else if tx.Kind == "income" && IsWorkshopCategory("income", tx.Category, categories) {
			roi.RevenueGil += tx.AmountGil
			roi.IncomeEntries++
		}
	}
	roi.NetProfitGil = roi.RevenueGil - roi.CapexGil
	if roi.CapexGil > 0 {
		roi.ROIPercent = math.Round((float64(roi.RevenueGil)/float64(roi.CapexGil))*1000) / 10
	}
	return roi
}
