package domain

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

func TestParseGoogleSheetFormRecordCSVAndExport(t *testing.T) {
	csvData := strings.Join([]string{
		"Timestamp,Type,Member,DepDate,DepAmt,DepDetails,LoanMember,LoanAction,LoanDate,NoInt,LoanAmt,LoanPurp,RepayDate,RepayAmt,RepayNotes,InvTitle,InvMgr,InvAmt,InvDetails,IncCat,IncDate,IncAmt,IncDetails,ExpCat,ExpDate,ExpAmt,ExpDetails",
		`2024年3月13日 上午02:15:23,Deposit,Tataru Taru,2024年2月1日,"1,000,000",Initial,,,,,,,,,,,,,,,,,,,,,`,
		`2024年3月13日 上午03:17:01,Company investment,,,,,,,,,,,,,,10M deposit,Tataru Taru,10000000,Time deposit,,,,,,,,`,
		`2025年8月28日 下午01:00:00,Loan or pay off,,,,,Urianger Augurelt,Loan,2025-08-28,1y,"6,000,000",Gear,,,,,,,,,,,,,,,`,
		`2025年9月10日 下午02:00:00,Loan or pay off,,,,,Urianger Augurelt,Repayment,,,,,2025-09-10,"6,000,000",Repaid,,,,,,,,,,,,`,
		`2024年9月20日 上午01:35:00,Company income,,,,,,,,,,,,,,,,,,Others,2024-09-06,"50,000,000",Housing lottery pay back,,,,`,
		`2025年12月02日 下午08:32:00,Company Expenses,,,,,,,,,,,,,,,,,,,,,,Submarine / Workshop,2025-12-02,"1,650,000",1000 MRM`,
	}, "\n")

	now := time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC)
	res, err := ParseGoogleSheetFormRecordCSV(strings.NewReader(csvData), "importer", now)
	if err != nil {
		t.Fatalf("ParseGoogleSheetFormRecordCSV: %v", err)
	}
	if len(res.Errors) > 0 {
		t.Fatalf("unexpected row parse errors: %v", res.Errors)
	}
	if len(res.Parsed) != 6 {
		t.Fatalf("parsed count = %d, want 6", len(res.Parsed))
	}
	if res.Parsed[0].TxDate != "2024-02-01" || res.Parsed[0].AmountGil != 1_000_000 {
		t.Fatalf("row 0 unexpected: %+v", res.Parsed[0])
	}
	if res.Parsed[1].Kind != "legacy_investment" || res.Parsed[1].Scope != "pass_through" {
		t.Fatalf("row 1 legacy investment unexpected: %+v", res.Parsed[1])
	}
	if res.Parsed[2].Kind != "expense" || res.Parsed[2].Scope != "operating" || res.Parsed[2].Category != "Others" || res.Parsed[2].ChestFlowGil != -6_000_000 {
		t.Fatalf("row 2 legacy loan unexpected: %+v", res.Parsed[2])
	}
	if res.Parsed[3].Kind != "income" || res.Parsed[3].Scope != "operating" || res.Parsed[3].Category != "Others" || res.Parsed[3].ChestFlowGil != 6_000_000 {
		t.Fatalf("row 3 legacy repayment unexpected: %+v", res.Parsed[3])
	}
	if res.Parsed[4].Scope != "pass_through" || res.Parsed[4].Category != "Housing Lottery Refund" {
		t.Fatalf("row 4 lottery refund unexpected: %+v", res.Parsed[4])
	}
	if res.Parsed[5].Category != "Submarine / Workshop" || res.Parsed[5].ChestFlowGil != -1_650_000 {
		t.Fatalf("row 5 expense unexpected: %+v", res.Parsed[5])
	}

	ordered := ComputeRunningBalances(res.Parsed)
	var out bytes.Buffer
	if err := WriteLedgerCSV(&out, ordered); err != nil {
		t.Fatalf("WriteLedgerCSV: %v", err)
	}
	if !strings.Contains(out.String(), "Submarine / Workshop") || !strings.Contains(out.String(), "1000 MRM") {
		t.Fatalf("exported CSV missing expected content:\n%s", out.String())
	}
}

func TestParseLedgerCSV_GenericAndFormRecordAndRoundTrip(t *testing.T) {
	now := time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)

	genericCSV := strings.Join([]string{
		"Date,Type,Category,Member,Amount,Details",
		"2026-12-01,donation,Donations,Tataru Taru,1.5m,Initial gift",
		"2026-12-02,income,Submarines / Workshop,,450k,Route OJ",
		"2026-12-03,expense,FC Buffs & Consumables,,\"120,000\",MRM restock",
	}, "\n")

	res, err := ParseLedgerCSV(strings.NewReader(genericCSV), "tester", now)
	if err != nil {
		t.Fatalf("ParseLedgerCSV generic: %v", err)
	}
	if len(res.Parsed) != 3 {
		t.Fatalf("parsed = %d, want 3 (errors=%v)", len(res.Parsed), res.Errors)
	}
	if res.Parsed[0].Kind != "deposit" || res.Parsed[0].AmountGil != 1_500_000 {
		t.Fatalf("row 0 unexpected: %+v", res.Parsed[0])
	}
	if res.Parsed[1].Kind != "income" || res.Parsed[1].AmountGil != 450_000 {
		t.Fatalf("row 1 unexpected: %+v", res.Parsed[1])
	}
	if res.Parsed[2].Kind != "expense" || res.Parsed[2].AmountGil != 120_000 {
		t.Fatalf("row 2 unexpected: %+v", res.Parsed[2])
	}

	// Sample template parses with zero errors.
	tplRes, err := ParseLedgerCSV(strings.NewReader(SampleCSVTemplate()), "tester", now)
	if err != nil || len(tplRes.Errors) > 0 || len(tplRes.Parsed) != 4 {
		t.Fatalf("SampleCSVTemplate parse failed: parsed=%d errors=%v err=%v", len(tplRes.Parsed), tplRes.Errors, err)
	}

	// Round-trip WriteLedgerCSV -> ParseLedgerCSV.
	ordered := ComputeRunningBalances(res.Parsed)
	var buf bytes.Buffer
	if err := WriteLedgerCSV(&buf, ordered); err != nil {
		t.Fatalf("WriteLedgerCSV: %v", err)
	}
	rtRes, err := ParseLedgerCSV(strings.NewReader(buf.String()), "tester", now)
	if err != nil || len(rtRes.Errors) > 0 || len(rtRes.Parsed) != 3 {
		t.Fatalf("round-trip failed: parsed=%d errors=%v err=%v", len(rtRes.Parsed), rtRes.Errors, err)
	}
}
