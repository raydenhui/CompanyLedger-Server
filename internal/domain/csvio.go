package domain

import (
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var (
	zhDateRe = regexp.MustCompile(`(\d{4})年(\d{1,2})月(\d{1,2})日`)
)

// CSVImportResult summarizes imported and skipped Google Form rows.
type CSVImportResult struct {
	Parsed []Transaction
	Errors []string
}

// ParseLedgerCSV auto-detects either a standard generic CSV export (Date,Type,Category,Member,Amount,Details)
// or a legacy 27-column Google Sheet FormRecord(Current) CSV export.
func ParseLedgerCSV(r io.Reader, actor string, now time.Time) (CSVImportResult, error) {
	cr := csv.NewReader(r)
	cr.FieldsPerRecord = -1

	records, err := cr.ReadAll()
	if err != nil {
		return CSVImportResult{}, fmt.Errorf("read csv: %w", err)
	}
	if len(records) <= 1 {
		return CSVImportResult{}, nil
	}

	header := records[0]
	if isLegacyFormRecordHeader(header) {
		return parseFormRecordRows(records[1:], actor, now), nil
	}
	return parseGenericCSVRows(header, records[1:], actor, now), nil
}

func isLegacyFormRecordHeader(header []string) bool {
	if len(header) >= 18 {
		return true
	}
	if len(header) >= 2 {
		c0 := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(header[0], "\ufeff")))
		c1 := strings.ToLower(strings.TrimSpace(header[1]))
		if (strings.Contains(c0, "timestamp") || strings.Contains(c0, "時間")) &&
			(strings.Contains(c1, "type") || strings.Contains(c1, "類型") || strings.Contains(c1, "record")) {
			return true
		}
	}
	return false
}

func parseGenericCSVRows(header []string, rows [][]string, actor string, now time.Time) CSVImportResult {
	colIdx := make(map[string]int, len(header))
	for i, raw := range header {
		key := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(raw, "\ufeff")))
		key = strings.ReplaceAll(key, " ", "_")
		key = strings.ReplaceAll(key, "-", "_")
		if _, exists := colIdx[key]; !exists {
			colIdx[key] = i
		}
	}
	find := func(names ...string) int {
		for _, n := range names {
			if idx, ok := colIdx[n]; ok {
				return idx
			}
		}
		return -1
	}

	dateCol := find("date", "tx_date", "txdate")
	kindCol := find("type", "kind", "transaction_type")
	catCol := find("category", "cat")
	scopeCol := find("scope")
	memberCol := find("member", "member_name", "character", "character_name", "player")
	amountCol := find("amount", "amount_gil", "amountgil", "gil")
	detailsCol := find("details", "notes", "note", "description")

	var out CSVImportResult
	if kindCol < 0 || amountCol < 0 {
		out.Errors = append(out.Errors, "header must include Type/Kind and Amount/AmountGil columns")
		return out
	}

	for rowIdx, row := range rows {
		lineNum := rowIdx + 2
		get := func(idx int) string {
			if idx < 0 || idx >= len(row) {
				return ""
			}
			return strings.TrimSpace(strings.TrimPrefix(row[idx], "\ufeff"))
		}

		rawKind := strings.ToLower(get(kindCol))
		rawAmt := get(amountCol)
		if rawKind == "" && rawAmt == "" {
			continue
		}
		switch rawKind {
		case "donation":
			rawKind = "deposit"
		case "withdraw":
			rawKind = "withdrawal"
		case "company income":
			rawKind = "income"
		case "company expense", "company expenses":
			rawKind = "expense"
		}

		amt, err := ParseGil(rawAmt)
		if err != nil {
			out.Errors = append(out.Errors, fmt.Sprintf("row %d: %v", lineNum, err))
			continue
		}

		rawDate := get(dateCol)
		txDate := parseFlexibleDate(rawDate)
		if txDate == "" && rawDate != "" {
			out.Errors = append(out.Errors, fmt.Sprintf("row %d: invalid date %q", lineNum, rawDate))
			continue
		}

		req := TransactionCreateRequest{
			Kind:       rawKind,
			Scope:      strings.ToLower(get(scopeCol)),
			Category:   get(catCol),
			MemberName: get(memberCol),
			AmountGil:  amt,
			TxDate:     txDate,
			Details:    get(detailsCol),
			Source:     "import",
		}
		tx, err := NormalizeTransaction(req, actor, now)
		if err != nil {
			out.Errors = append(out.Errors, fmt.Sprintf("row %d: %v", lineNum, err))
			continue
		}
		tx.DedupeKey = buildCSVDedupeKey(rowIdx, row)
		out.Parsed = append(out.Parsed, tx)
	}
	return out
}

// SampleCSVTemplate returns a neutral starter CSV for users migrating from spreadsheets.
func SampleCSVTemplate() string {
	return strings.Join([]string{
		"Date,Type,Category,Member,Amount,Details",
		"2026-01-05,deposit,Donations,Tataru Taru,1000000,Initial FC fund contribution",
		"2026-01-06,income,Submarines / Workshop,,450k,Route OJ salvaged accessories",
		"2026-01-07,expense,FC Buffs & Consumables,,120000,Magitek Repair Materials x999",
		"2026-01-08,expense,Events & Giveaways,,250k,Monthly glamour contest prize",
	}, "\n") + "\n"
}

// ParseGoogleSheetFormRecordCSV parses a 27-column FormRecord(Current) CSV export.
func ParseGoogleSheetFormRecordCSV(r io.Reader, actor string, now time.Time) (CSVImportResult, error) {
	cr := csv.NewReader(r)
	cr.FieldsPerRecord = -1

	records, err := cr.ReadAll()
	if err != nil {
		return CSVImportResult{}, fmt.Errorf("read csv: %w", err)
	}
	if len(records) <= 1 {
		return CSVImportResult{}, nil
	}
	return parseFormRecordRows(records[1:], actor, now), nil
}

func parseFormRecordRows(rows [][]string, actor string, now time.Time) CSVImportResult {
	var out CSVImportResult
	for rowIdx, row := range rows {
		lineNum := rowIdx + 2
		tx, skip, parseErr := parseFormRecordRow(row, actor, now)
		if parseErr != nil {
			out.Errors = append(out.Errors, fmt.Sprintf("row %d: %v", lineNum, parseErr))
			continue
		}
		if skip {
			continue
		}
		tx.DedupeKey = buildCSVDedupeKey(rowIdx, row)
		out.Parsed = append(out.Parsed, tx)
	}
	return out
}

func parseFormRecordRow(row []string, actor string, now time.Time) (Transaction, bool, error) {
	col := func(idx int) string {
		if idx < 0 || idx >= len(row) {
			return ""
		}
		return strings.TrimSpace(strings.TrimPrefix(row[idx], "\ufeff"))
	}

	rawType := col(1)
	if rawType == "" {
		return Transaction{}, true, nil
	}

	tsDate := parseFlexibleDate(col(0))
	var req TransactionCreateRequest
	req.Source = "import"

	switch rawType {
	case "Deposit":
		amt, err := parseFlexibleGil(col(4))
		if err != nil {
			return Transaction{}, false, err
		}
		req.Kind = "deposit"
		req.MemberName = col(2)
		req.TxDate = coalesceDate(parseFlexibleDate(col(3)), tsDate, now)
		req.AmountGil = amt
		req.Details = col(5)

	case "Loan or pay off":
		action := col(7)
		req.MemberName = col(6)
		req.Scope = "operating"
		req.Category = "Others"
		if strings.EqualFold(action, "Loan") {
			amt, err := parseFlexibleGil(col(10))
			if err != nil {
				return Transaction{}, false, err
			}
			req.Kind = "expense"
			req.TxDate = coalesceDate(parseFlexibleDate(col(8)), tsDate, now)
			req.AmountGil = amt
			req.Details = col(11)
			if req.Details == "" {
				req.Details = "Legacy Loan"
			}
		} else {
			amt, err := parseFlexibleGil(col(13))
			if err != nil {
				return Transaction{}, false, err
			}
			req.Kind = "income"
			req.TxDate = coalesceDate(parseFlexibleDate(col(12)), tsDate, now)
			req.AmountGil = amt
			req.Details = col(14)
			if req.Details == "" {
				req.Details = "Legacy Loan Repayment"
			}
		}

	case "Company investment":
		rawAmt, err := parseSignedFlexibleGil(col(17))
		if err != nil {
			return Transaction{}, false, err
		}
		title := col(15)
		details := col(18)
		if title != "" && details != "" {
			details = title + " — " + details
		} else if title != "" {
			details = title
		}
		req.Kind = "legacy_investment"
		req.Scope = "pass_through"
		req.Category = "Legacy Investment Deployed"
		if rawAmt < 0 {
			req.Category = "Legacy Investment Returned"
			rawAmt = -rawAmt
		}
		req.MemberName = col(16)
		req.TxDate = coalesceDate(tsDate, "", now)
		req.AmountGil = rawAmt
		req.Details = details

	case "Company income":
		amt, err := parseFlexibleGil(col(21))
		if err != nil {
			return Transaction{}, false, err
		}
		cat := col(19)
		details := col(22)
		combined := strings.ToLower(cat + " " + details)
		if strings.Contains(combined, "lottery") || strings.Contains(combined, "refund") || strings.Contains(combined, "pay back") {
			req.Scope = "pass_through"
			cat = "Housing Lottery Refund"
		} else if strings.EqualFold(cat, "Investment income") {
			cat = "Historical Investment (Legacy)"
		}
		req.Kind = "income"
		req.Category = cat
		req.TxDate = coalesceDate(parseFlexibleDate(col(20)), tsDate, now)
		req.AmountGil = amt
		req.Details = details

	case "Company Expenses":
		amt, err := parseFlexibleGil(col(25))
		if err != nil {
			return Transaction{}, false, err
		}
		cat := col(23)
		details := col(26)
		combined := strings.ToLower(cat + " " + details)
		if strings.Contains(combined, "lottery") {
			req.Scope = "pass_through"
			cat = "Housing Lottery Bid"
		}
		req.Kind = "expense"
		req.Category = cat
		req.TxDate = coalesceDate(parseFlexibleDate(col(24)), tsDate, now)
		req.AmountGil = amt
		req.Details = details

	default:
		return Transaction{}, false, fmt.Errorf("unknown FormRecord type %q", rawType)
	}

	tx, err := NormalizeTransaction(req, actor, now)
	return tx, false, err
}

func buildCSVDedupeKey(rowIdx int, row []string) string {
	joined := fmt.Sprintf("csv:%d:%s", rowIdx, strings.Join(row, "|"))
	sum := sha256.Sum256([]byte(joined))
	return hex.EncodeToString(sum[:])
}

func parseFlexibleDate(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if m := zhDateRe.FindStringSubmatch(s); len(m) == 4 {
		y, _ := strconv.Atoi(m[1])
		mo, _ := strconv.Atoi(m[2])
		d, _ := strconv.Atoi(m[3])
		return fmt.Sprintf("%04d-%02d-%02d", y, mo, d)
	}
	for _, layout := range []string{"2006-01-02", "2006/1/2", "2006/01/02", "01/02/2006", "1/2/2006", time.RFC3339} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.Format("2006-01-02")
		}
	}
	if len(s) >= 10 && datePattern.MatchString(s[:10]) {
		return s[:10]
	}
	return ""
}

func coalesceDate(primary, secondary string, now time.Time) string {
	if primary != "" {
		return primary
	}
	if secondary != "" {
		return secondary
	}
	return now.Format("2006-01-02")
}

func parseFlexibleGil(raw string) (int64, error) {
	v, err := parseSignedFlexibleGil(raw)
	if err != nil {
		return 0, err
	}
	if v <= 0 {
		return 0, fmt.Errorf("gil amount must be > 0, got %q", raw)
	}
	return v, nil
}

func parseSignedFlexibleGil(raw string) (int64, error) {
	cleaned := strings.TrimSpace(raw)
	cleaned = strings.ReplaceAll(cleaned, ",", "")
	cleaned = strings.ReplaceAll(cleaned, " ", "")
	cleaned = strings.TrimSuffix(strings.ToLower(cleaned), "gil")
	if cleaned == "" {
		return 0, fmt.Errorf("empty gil amount")
	}
	v, err := strconv.ParseInt(cleaned, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("invalid gil amount %q", raw)
	}
	return v, nil
}

// sanitizeCSVCell neutralizes spreadsheet formula injection in exported text columns.
func sanitizeCSVCell(s string) string {
	if s == "" {
		return ""
	}
	switch s[0] {
	case '=', '+', '-', '@', '\t', '\r':
		return "'" + s
	}
	return s
}

// WriteLedgerCSV writes unified ledger transactions as UTF-8 CSV.
func WriteLedgerCSV(w io.Writer, orderedTxs []Transaction) error {
	cw := csv.NewWriter(w)
	header := []string{
		"ID", "Date", "Kind", "Category", "Scope", "Member",
		"AmountGil", "ChestFlowGil", "AssetImpactGil", "ChestBalanceGil",
		"Details", "Source", "CreatedBy", "CreatedAt",
	}
	if err := cw.Write(header); err != nil {
		return err
	}
	for _, tx := range orderedTxs {
		rec := []string{
			strconv.FormatInt(tx.ID, 10),
			tx.TxDate,
			tx.Kind,
			sanitizeCSVCell(tx.Category),
			tx.Scope,
			sanitizeCSVCell(tx.MemberName),
			strconv.FormatInt(tx.AmountGil, 10),
			strconv.FormatInt(tx.ChestFlowGil, 10),
			strconv.FormatInt(tx.AssetImpactGil, 10),
			strconv.FormatInt(tx.ChestBalance, 10),
			sanitizeCSVCell(tx.Details),
			sanitizeCSVCell(tx.Source),
			sanitizeCSVCell(tx.CreatedBy),
			tx.CreatedAt,
		}
		if err := cw.Write(rec); err != nil {
			return err
		}
	}
	cw.Flush()
	return cw.Error()
}
