package domain

import (
	"testing"
	"time"
)

func TestComputeOverviewAndReconciliation(t *testing.T) {
	now := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	inputs := []TransactionCreateRequest{
		{Kind: "deposit", MemberName: "Krile Baldesion", AmountGil: 10_000_000, TxDate: "2026-01-01"},
		{Kind: "deposit", MemberName: "Tataru Taru", AmountGil: 5_000_000, TxDate: "2026-01-02"},
		{Kind: "expense", Category: "Housing", AmountGil: 4_000_000, TxDate: "2026-01-03"},
		{Kind: "expense", Category: "sub", AmountGil: 2_000_000, TxDate: "2026-01-04", Details: "Shark parts"},
		{Kind: "income", Category: "sub", AmountGil: 500_000, TxDate: "2026-01-05", Details: "OJ salvage"},
		{Kind: "expense", Category: "Housing", Scope: "pass_through", AmountGil: 20_000_000, TxDate: "2026-01-06", Details: "Lottery bid"},
		{Kind: "income", Category: "Others", Scope: "pass_through", AmountGil: 20_000_000, TxDate: "2026-01-11", Details: "Lottery refund"},
		{Kind: "loan", MemberName: "Urianger Augurelt", AmountGil: 1_000_000, TxDate: "2026-01-12", NoInterestDays: 10},
	}

	var txs []Transaction
	for i, req := range inputs {
		norm, err := NormalizeTransaction(req, "test", now)
		if err != nil {
			t.Fatalf("normalize[%d]: %v", i, err)
		}
		norm.ID = int64(i + 1)
		txs = append(txs, norm)
	}
	ordered := ComputeRunningBalances(txs)

	ov := ComputeOverview(FCSettings{FCName: "Seventh Dawn", World: "Balmung"}, ordered, nil)
	if !ov.ReconciliationOK {
		t.Fatalf("expected reconciliation_ok=true, got false: %+v", ov)
	}
	if ov.MemberDepositsGil != 15_000_000 {
		t.Fatalf("member deposits = %d, want 15000000", ov.MemberDepositsGil)
	}
	if ov.ContributingMembers != 2 {
		t.Fatalf("contributing members = %d, want 2", ov.ContributingMembers)
	}
	if ov.OperatingIncomeGil != 500_000 || ov.OperatingExpenseGil != 6_000_000 {
		t.Fatalf("unexpected operating totals: inc=%d exp=%d", ov.OperatingIncomeGil, ov.OperatingExpenseGil)
	}
	if ov.TotalAssetsGil != 9_500_000 {
		t.Fatalf("total assets = %d, want 9500000", ov.TotalAssetsGil)
	}
	if ov.OutstandingLoansGil != 1_000_000 || ov.ActiveLoanCount != 1 {
		t.Fatalf("loans = %d (%d active), want 1000000 (1)", ov.OutstandingLoansGil, ov.ActiveLoanCount)
	}
	if ov.ChestBalanceGil != 8_500_000 {
		t.Fatalf("chest balance = %d, want 8500000", ov.ChestBalanceGil)
	}
	if ov.HousingSubNetGil != 5_500_000 {
		t.Fatalf("housing+sub net = %d, want 5500000", ov.HousingSubNetGil)
	}
}

func TestComputeMembersAndLoansOverdueInterest(t *testing.T) {
	now := time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC)
	tx1, _ := NormalizeTransaction(TransactionCreateRequest{
		Kind: "deposit", MemberName: "Tataru Taru", AmountGil: 3_000_000, TxDate: "2026-12-01",
	}, "test", now)
	tx2, _ := NormalizeTransaction(TransactionCreateRequest{
		Kind: "loan", MemberName: "Urianger Augurelt", AmountGil: 1_000_000, TxDate: "2026-12-01", NoInterestDays: 9,
	}, "test", now)
	// Due date 2026-12-10 -> 2 overdue days at 10%/day -> 1,000,000 * 1.1^2 = 1,210,000
	resp := ComputeMembersAndLoans(nil, []Transaction{tx1, tx2}, 1000, now)

	if len(resp.ActiveLoans) != 1 {
		t.Fatalf("active loans = %d, want 1", len(resp.ActiveLoans))
	}
	loan := resp.ActiveLoans[0]
	if loan.OverdueDays != 2 {
		t.Fatalf("overdue days = %d, want 2", loan.OverdueDays)
	}
	if loan.TotalOwedGil != 1_210_000 {
		t.Fatalf("total owed = %d, want 1210000", loan.TotalOwedGil)
	}
	if resp.Total.Status != "Has Arrears" {
		t.Fatalf("total status = %q, want Has Arrears", resp.Total.Status)
	}
}

func TestSessionAndPasswordAndMasking(t *testing.T) {
	hash, err := HashPassword("strong-secret-123")
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	if !VerifyPassword(hash, "strong-secret-123") || VerifyPassword(hash, "wrong") {
		t.Fatalf("VerifyPassword mismatch")
	}

	now := time.Unix(1700000000, 0)
	tok, err := SignSession("secret-key", SessionClaims{
		Subject: "admin",
		Role:    "admin",
		Name:    "Admin",
		Exp:     now.Add(time.Hour).Unix(),
	})
	if err != nil {
		t.Fatalf("SignSession: %v", err)
	}
	claims, err := VerifySession("secret-key", tok, now)
	if err != nil || claims.Role != "admin" {
		t.Fatalf("VerifySession failed: %v (%+v)", err, claims)
	}
	if _, err := VerifySession("secret-key", tok, now.Add(2*time.Hour)); err == nil {
		t.Fatalf("expected expired token rejection")
	}

	masked := MaskWebhookURL("https://discord.com/api/webhooks/123456/abcdefghijklmnop")
	if masked != "https://discord.com/api/webhooks/123456/abcd...mnop" {
		t.Fatalf("unexpected masked webhook: %s", masked)
	}
}
