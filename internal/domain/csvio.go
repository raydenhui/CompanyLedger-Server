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
	digitsRe = regexp.MustCompile(`\d+`)
)

// CSVImportResult summarizes imported and skipped Google Form rows.
type CSVImportResult struct {
	Parsed []Transaction
	Errors []string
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

	var out CSVImportResult
	// Skip header row
	for rowIdx, row := range records[1:] {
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
	return out, nil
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
		if strings.EqualFold(action, "Loan") {
			amt, err := parseFlexibleGil(col(10))
			if err != nil {
				return Transaction{}, false, err
			}
			req.Kind = "loan"
			req.TxDate = coalesceDate(parseFlexibleDate(col(8)), tsDate, now)
			req.NoInterestDays = parseNoInterestDays(col(9))
			req.AmountGil = amt
			req.Details = col(11)
		} else {
			amt, err := parseFlexibleGil(col(13))
			if err != nil {
				return Transaction{}, false, err
			}
			req.Kind = "repayment"
			req.TxDate = coalesceDate(parseFlexibleDate(col(12)), tsDate, now)
			req.AmountGil = amt
			req.Details = col(14)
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

func parseNoInterestDays(raw string) int {
	low := strings.ToLower(strings.TrimSpace(raw))
	if low == "" {
		return 0
	}
	match := digitsRe.FindString(low)
	if match == "" {
		return 0
	}
	n, _ := strconv.Atoi(match)
	switch {
	case strings.Contains(low, "y") || strings.Contains(low, "年"):
		return n * 365
	case strings.Contains(low, "m") || strings.Contains(low, "月"):
		return n * 30
	case strings.Contains(low, "w") || strings.Contains(low, "週") || strings.Contains(low, "周"):
		return n * 7
	default:
		return n
	}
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
		"NoInterestDays", "Details", "Source", "CreatedBy", "CreatedAt",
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
			strconv.Itoa(tx.NoInterestDays),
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
