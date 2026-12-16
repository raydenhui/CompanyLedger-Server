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
		case "loan":
			return "Loan Issued"
		case "repayment":
			return "Loan Repayment"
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
	case "repay":
		kind = "repayment"
	case "withdraw":
		kind = "withdrawal"
	case "deposit", "withdrawal", "income", "expense", "loan", "repayment", "legacy_investment":
	default:
		return Transaction{}, fmt.Errorf("unsupported transaction kind: %q", req.Kind)
	}

	dateStr, err := NormalizeDate(req.TxDate, now)
	if err != nil {
		return Transaction{}, err
	}

	member := strings.TrimSpace(req.MemberName)
	if (kind == "deposit" || kind == "withdrawal" || kind == "loan" || kind == "repayment") && member == "" {
		return Transaction{}, fmt.Errorf("member_name is required for %s", kind)
	}
	if req.NoInterestDays < 0 {
		return Transaction{}, errors.New("no_interest_days cannot be negative")
	}

	category := NormalizeCategory(kind, req.Category)
	scope := strings.ToLower(strings.TrimSpace(req.Scope))
	if scope == "" {
		switch kind {
		case "deposit", "withdrawal":
			scope = "member_capital"
		case "loan", "repayment", "legacy_investment":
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
	case "loan":
		flow = -req.AmountGil
		impact = 0
	case "repayment":
		flow = req.AmountGil
		impact = 0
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
		NoInterestDays: req.NoInterestDays,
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
	resp := OverviewResponse{
		FCName:           settings.FCName,
		World:            settings.World,
		TotalRecords:     len(orderedTxs),
		SavingsGoalName:  settings.SavingsGoalName,
		SavingsGoalGil:   settings.SavingsGoalGil,
		Modules: ModuleFlags{
			Submarines:  settings.EnableSubmarines,
			Loans:       settings.EnableLoans,
			Submissions: settings.EnableSubmissions,
			Watchlist:   settings.EnableWatchlist,
		},
		LatestAudit:      latestAudit,
		ExpenseBreakdown: []ExpenseBreakdownItem{},
		BalanceHistory:   []BalancePoint{},
	}

	memberNetCap := make(map[string]int64)
	expenseByCat := make(map[string]*ExpenseBreakdownItem)
	balanceByDate := make(map[string]int64)
	var dates []string

	var totalBorrowed, totalRepaid int64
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
		case "loan":
			totalBorrowed += tx.AmountGil
		case "repayment":
			totalRepaid += tx.AmountGil
		case "income":
			if tx.Scope == "pass_through" {
				resp.PassThroughIncomeGil += tx.AmountGil
			} else {
				resp.OperatingIncomeGil += tx.AmountGil
			}
			if tx.Category == "Submarine / Workshop" {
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
			if tx.Category == "Submarine / Workshop" {
				resp.SubCapexGil += tx.AmountGil
			}
		}
	}

	for _, net := range memberNetCap {
		if net > 0 {
			resp.ContributingMembers++
		}
	}
	resp.OutstandingLoansGil = maxInt64(0, totalBorrowed-totalRepaid)
	resp.NetOperatingGil = resp.OperatingIncomeGil - resp.OperatingExpenseGil
	resp.SubNetGil = resp.SubRevenueGil - resp.SubCapexGil
	resp.HousingSubNetGil = resp.HousingExpenseGil - resp.SubNetGil

	// Count active borrowers with positive arrears
	memberLoans := make(map[string]int64)
	for _, tx := range orderedTxs {
		mKey := strings.ToLower(strings.TrimSpace(tx.MemberName))
		if mKey == "" {
			continue
		}
		if tx.Kind == "loan" {
			memberLoans[mKey] += tx.AmountGil
		} else if tx.Kind == "repayment" {
			memberLoans[mKey] -= tx.AmountGil
		}
	}
	for _, bal := range memberLoans {
		if bal > 0 {
			resp.ActiveLoanCount++
		}
	}

	expectedAssets := resp.MemberDepositsGil + resp.NetOperatingGil
	resp.ReconciliationOK = expectedAssets == resp.TotalAssetsGil &&
		(resp.TotalAssetsGil-resp.OutstandingLoansGil == resp.ChestBalanceGil)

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
	return resp
}

// ComputeMembersAndLoans builds per-member stats and overdue compound-interest active loans.
func ComputeMembersAndLoans(
	roster []Member,
	orderedTxs []Transaction,
	dailyBps int64,
	now time.Time,
) MembersResponse {
	type accum struct {
		summary    MemberFinancialSummary
		lastLoanDt string
		noIntDays  int
	}

	byName := make(map[string]*accum)
	ensure := func(name string) *accum {
		display := strings.TrimSpace(name)
		if display == "" {
			return nil
		}
		normKey := strings.ToLower(display)
		if a, ok := byName[normKey]; ok {
			return a
		}
		a := &accum{
			summary: MemberFinancialSummary{
				Name:        display,
				IsActive:    true,
				LastDeposit: "-",
				Status:      "Clear",
			},
		}
		byName[normKey] = a
		return a
	}

	for _, m := range roster {
		a := ensure(m.CharacterName)
		if a != nil {
			a.summary.ID = m.ID
			a.summary.Role = m.Role
			a.summary.DiscordUserID = m.DiscordUserID
			a.summary.IsActive = m.IsActive
		}
	}

	for _, tx := range orderedTxs {
		a := ensure(tx.MemberName)
		if a == nil {
			continue
		}
		switch tx.Kind {
		case "deposit":
			a.summary.GrossDeposit += tx.AmountGil
			a.summary.TotalDeposit += tx.AmountGil
			a.summary.DepositCount++
			if a.summary.LastDeposit == "-" || tx.TxDate > a.summary.LastDeposit {
				a.summary.LastDeposit = tx.TxDate
			}
		case "withdrawal":
			a.summary.TotalWithdrawn += tx.AmountGil
			a.summary.TotalDeposit -= tx.AmountGil
			a.summary.WithdrawalCount++
		case "loan":
			a.summary.Borrowed += tx.AmountGil
			a.lastLoanDt = tx.TxDate
			a.noIntDays = tx.NoInterestDays
		case "repayment":
			a.summary.Repaid += tx.AmountGil
		}
	}

	var totalPositiveDeposits int64
	for _, a := range byName {
		if a.summary.TotalDeposit > 0 {
			totalPositiveDeposits += a.summary.TotalDeposit
		}
	}

	var members []MemberFinancialSummary
	var activeLoans []ActiveLoanSummary
	total := MemberFinancialSummary{
		Name:        "TOTAL",
		LastDeposit: "-",
		Status:      "All Clear",
	}

	y, m, d := now.Date()
	todayLocal := time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
	for _, a := range byName {
		s := a.summary
		if s.TotalDeposit > 0 && totalPositiveDeposits > 0 {
			s.SharePercent = math.Round((float64(s.TotalDeposit)/float64(totalPositiveDeposits))*1000) / 10
		}
		s.Arrears = maxInt64(0, s.Borrowed-s.Repaid)
		if s.Arrears > 0 {
			s.Status = "Has Arrears"
			total.Status = "Has Arrears"
			issuedTime, err := time.Parse("2006-01-02", a.lastLoanDt)
			if err != nil {
				issuedTime = todayLocal
			}
			dueTime := issuedTime.AddDate(0, 0, a.noIntDays)
			overdueDays := int(todayLocal.Sub(dueTime).Hours() / 24)
			if overdueDays < 0 {
				overdueDays = 0
			}
			rate := float64(dailyBps) / 10000.0
			owed := int64(math.Round(float64(s.Arrears) * math.Pow(1.0+rate, float64(overdueDays))))
			activeLoans = append(activeLoans, ActiveLoanSummary{
				Member:       s.Name,
				PrincipalGil: s.Arrears,
				IssuedDate:   a.lastLoanDt,
				DueDate:      dueTime.Format("2006-01-02"),
				OverdueDays:  overdueDays,
				DailyBps:     dailyBps,
				TotalOwedGil: owed,
			})
		}

		total.TotalDeposit += s.TotalDeposit
		total.GrossDeposit += s.GrossDeposit
		total.TotalWithdrawn += s.TotalWithdrawn
		total.DepositCount += s.DepositCount
		total.WithdrawalCount += s.WithdrawalCount
		total.Borrowed += s.Borrowed
		total.Repaid += s.Repaid
		total.Arrears += s.Arrears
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
	sort.Slice(activeLoans, func(i, j int) bool {
		return activeLoans[i].TotalOwedGil > activeLoans[j].TotalOwedGil
	})

	if members == nil {
		members = []MemberFinancialSummary{}
	}
	if activeLoans == nil {
		activeLoans = []ActiveLoanSummary{}
	}

	return MembersResponse{
		Total:       total,
		Members:     members,
		ActiveLoans: activeLoans,
	}
}

// ComputeSubmarineROI derives submersible CAPEX, revenue, net, and ROI percentage.
func ComputeSubmarineROI(orderedTxs []Transaction) SubmarineROI {
	var roi SubmarineROI
	for _, tx := range orderedTxs {
		if tx.Category != "Submarine / Workshop" {
			continue
		}
		if tx.Kind == "expense" {
			roi.CapexGil += tx.AmountGil
			roi.ExpenseEntries++
		} else if tx.Kind == "income" {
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

func maxInt64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}
