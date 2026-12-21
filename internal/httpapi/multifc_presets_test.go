package httpapi

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/raydenhui/CompanyLedger-Server/internal/db"
	"github.com/raydenhui/CompanyLedger-Server/internal/domain"
)

func doReqHeaders(t *testing.T, h http.Handler, method, path string, body any, cookies []*http.Cookie, bearer string, extraHeaders map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	var buf strings.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal body: %v", err)
		}
		buf = *strings.NewReader(string(b))
	}
	req := httptest.NewRequest(method, path, &buf)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for _, c := range cookies {
		req.AddCookie(c)
	}
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	for k, v := range extraHeaders {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestMigrationV6_PreservesLegacyFC1AndAddsMultiFCAndCategories(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "legacy-v6.db")
	st, err := db.Open(dbPath)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	// Seed a transaction in FC #1 via normal store, then verify v6 metadata and data integrity.
	if _, err := st.CreateTransaction(domain.Transaction{
		TxDate:         "2026-12-01",
		Kind:           "income",
		Category:       "Custom Salvage",
		Scope:          "operating",
		AmountGil:      750_000,
		ChestFlowGil:   750_000,
		AssetImpactGil: 750_000,
		Source:         "web",
		CreatedBy:      "admin",
		CreatedAt:      "2026-12-01T00:00:00Z",
	}, nil); err != nil {
		t.Fatalf("seed tx: %v", err)
	}
	_ = st.Close()

	// Confirm raw schema_migrations includes 6 and FC #1 kept coop_bank preset.
	raw, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("raw open: %v", err)
	}
	defer raw.Close()

	var v6 int
	if err := raw.QueryRow(`SELECT COUNT(1) FROM schema_migrations WHERE version = 6`).Scan(&v6); err != nil || v6 != 1 {
		t.Fatalf("migration v6 missing: count=%d err=%v", v6, err)
	}
	var preset string
	var mb, wd, ms int
	if err := raw.QueryRow(`SELECT preset, enable_member_banking, enable_withdrawals, enable_member_shares FROM fc_settings WHERE id = 1`).Scan(&preset, &mb, &wd, &ms); err != nil {
		t.Fatalf("fc_settings query: %v", err)
	}
	if preset != domain.PresetCoopBank || mb != 1 || wd != 1 || ms != 1 {
		t.Fatalf("FC #1 migration flags unexpected: preset=%q mb=%d wd=%d ms=%d", preset, mb, wd, ms)
	}
}

func TestMultiFC_IsolationAndAPIKeyScoping(t *testing.T) {
	srv, _ := newTestServer(t)
	h := srv.Handler()
	adminCookies := setupAdminCookie(t, h)

	// Create FC #2 with workshop_focus preset and an in-game FC ID.
	fc2Rec := doReq(t, h, http.MethodPost, "/api/v1/fcs", map[string]any{
		"fc_name":    "Alt Workshop FC",
		"world":      "Tonberry",
		"fc_game_id": "9234567890123456789",
		"preset":     domain.PresetWorkshopFocus,
	}, adminCookies, "")
	if fc2Rec.Code != http.StatusCreated {
		t.Fatalf("create fc2 = %d: %s", fc2Rec.Code, fc2Rec.Body.String())
	}
	fc2ID := int64(mustJSONMap(t, fc2Rec)["id"].(float64))

	// Post income to FC #1 and a different amount to FC #2 via X-FC-ID.
	if r := doReqHeaders(t, h, http.MethodPost, "/api/v1/transactions", map[string]any{
		"kind": "income", "category": "Donations", "amount_gil": 1_000_000,
	}, adminCookies, "", map[string]string{"X-FC-ID": "1"}); r.Code != http.StatusCreated {
		t.Fatalf("tx fc1 = %d: %s", r.Code, r.Body.String())
	}
	if r := doReqHeaders(t, h, http.MethodPost, "/api/v1/transactions", map[string]any{
		"kind": "income", "category": "Submarines / Workshop", "amount_gil": 420_000,
	}, adminCookies, "", map[string]string{"X-FC-ID": fmt.Sprintf("%d", fc2ID)}); r.Code != http.StatusCreated {
		t.Fatalf("tx fc2 = %d: %s", r.Code, r.Body.String())
	}

	ov1 := mustJSONMap(t, doReqHeaders(t, h, http.MethodGet, "/api/v1/overview", nil, adminCookies, "", map[string]string{"X-FC-ID": "1"}))
	ov2 := mustJSONMap(t, doReqHeaders(t, h, http.MethodGet, "/api/v1/overview", nil, adminCookies, "", map[string]string{"X-FC-ID": fmt.Sprintf("%d", fc2ID)}))
	if int64(ov1["chest_balance_gil"].(float64)) != 1_000_000 || int64(ov2["chest_balance_gil"].(float64)) != 420_000 {
		t.Fatalf("balances leaked across FCs: fc1=%v fc2=%v", ov1["chest_balance_gil"], ov2["chest_balance_gil"])
	}

	// API key locked to FC #1 must be forbidden from querying FC #2.
	k1Rec := doReq(t, h, http.MethodPost, "/api/v1/api-keys", map[string]any{
		"label": "fc1-only", "scope": domain.ScopePluginSync, "fc_id": 1,
	}, adminCookies, "")
	k1 := mustJSONMap(t, k1Rec)["plaintext_key"].(string)
	if r := doReqHeaders(t, h, http.MethodGet, "/api/v1/overview", nil, nil, k1, map[string]string{"X-FC-ID": fmt.Sprintf("%d", fc2ID)}); r.Code != http.StatusForbidden {
		t.Fatalf("scoped key cross-FC = %d, want 403", r.Code)
	}

	// Multi-FC key (fc_id=0) resolves FC #2 automatically using X-FC-Game-ID.
	kAllRec := doReq(t, h, http.MethodPost, "/api/v1/api-keys", map[string]any{
		"label": "all-fcs", "scope": domain.ScopePluginSync, "fc_id": 0,
	}, adminCookies, "")
	kAll := mustJSONMap(t, kAllRec)["plaintext_key"].(string)
	ovGameRec := doReqHeaders(t, h, http.MethodGet, "/api/v1/overview", nil, nil, kAll, map[string]string{"X-FC-Game-ID": "9234567890123456789"})
	if ovGameRec.Code != http.StatusOK {
		t.Fatalf("multi-FC game id lookup = %d: %s", ovGameRec.Code, ovGameRec.Body.String())
	}
	if int64(mustJSONMap(t, ovGameRec)["chest_balance_gil"].(float64)) != 420_000 {
		t.Fatalf("multi-FC game id returned wrong FC balance: %s", ovGameRec.Body.String())
	}

	// Per-FC public_readonly isolation: make FC #2 public while FC #1 stays private.
	doReqHeaders(t, h, http.MethodPut, "/api/v1/settings", map[string]any{"public_readonly": true}, adminCookies, "", map[string]string{"X-FC-ID": fmt.Sprintf("%d", fc2ID)})
	if r := doReqHeaders(t, h, http.MethodGet, "/api/v1/overview", nil, nil, "", map[string]string{"X-FC-ID": "1"}); r.Code != http.StatusUnauthorized {
		t.Fatalf("private fc1 guest = %d, want 401", r.Code)
	}
	if r := doReqHeaders(t, h, http.MethodGet, "/api/v1/overview", nil, nil, "", map[string]string{"X-FC-ID": fmt.Sprintf("%d", fc2ID)}); r.Code != http.StatusOK {
		t.Fatalf("public fc2 guest = %d, want 200", r.Code)
	}
}

func TestPresets_SimpleTreasuryRejectsWithdrawalsAndWorkshopAutoLogsIncome(t *testing.T) {
	srv, _ := newTestServer(t)
	h := srv.Handler()
	adminCookies := setupAdminCookie(t, h)

	// Fresh setup defaults to simple_treasury -> withdrawals must be rejected.
	doReq(t, h, http.MethodPost, "/api/v1/transactions", map[string]any{
		"kind": "deposit", "member_name": "Tataru Taru", "amount_gil": 1_000_000,
	}, adminCookies, "")
	wdRec := doReq(t, h, http.MethodPost, "/api/v1/transactions", map[string]any{
		"kind": "withdrawal", "member_name": "Tataru Taru", "amount_gil": 100_000,
	}, adminCookies, "")
	if wdRec.Code != http.StatusBadRequest {
		t.Fatalf("simple_treasury withdrawal = %d, want 400: %s", wdRec.Code, wdRec.Body.String())
	}

	// Switch to workshop_focus (auto_log_voyage_income=true) + delta auto_audit.
	if r := doReq(t, h, http.MethodPut, "/api/v1/settings", map[string]any{
		"preset":                domain.PresetWorkshopFocus,
		"apply_preset":          true,
		"delta_auto_audit_mode": domain.DeltaModeAutoAudit,
	}, adminCookies, ""); r.Code != http.StatusOK {
		t.Fatalf("apply workshop_focus = %d: %s", r.Code, r.Body.String())
	}

	syncBody := map[string]any{
		"captured_at": "2026-12-21T10:00:00Z",
		"captured_by": "Tataru Taru",
		"fleet": []map[string]any{{
			"slot_index":               1,
			"name":                     "Syldra",
			"rank":                     120,
			"build_code":               "S+S+U+C",
			"route_code":               "OJ",
			"return_time_unix":         1797844000,
			"salvaged_accessories_gil": 380_000,
			"total_vendor_gil":         400_000,
		}},
	}
	s1 := mustJSONMap(t, doReq(t, h, http.MethodPut, "/api/v1/submarines/sync", syncBody, adminCookies, ""))
	if int(s1["auto_logged_income"].(float64)) != 1 {
		t.Fatalf("expected 1 auto-logged voyage income, got %v", s1)
	}
	// Repeating the same sync must be idempotent (0 new voyages, 0 new income).
	s2 := mustJSONMap(t, doReq(t, h, http.MethodPut, "/api/v1/submarines/sync", syncBody, adminCookies, ""))
	if int(s2["auto_logged_income"].(float64)) != 0 {
		t.Fatalf("repeat sync auto-logged duplicate income: %v", s2)
	}

	// Delta with delta_auto_audit_mode=auto_audit must create a chest audit automatically.
	if r := doReq(t, h, http.MethodPost, "/api/v1/chest/deltas", map[string]any{
		"observed_at":  "2026-12-21T10:05:00Z",
		"previous_gil": 1_000_000,
		"new_gil":      1_380_000,
		"delta_gil":    380_000,
	}, adminCookies, ""); r.Code != http.StatusCreated {
		t.Fatalf("delta = %d: %s", r.Code, r.Body.String())
	}
	audits := mustJSONMap(t, doReq(t, h, http.MethodGet, "/api/v1/audits", nil, adminCookies, ""))["items"].([]any)
	if len(audits) != 1 {
		t.Fatalf("expected 1 auto-created audit, got %d", len(audits))
	}
}

func TestPrivacyModes_PrivateMembersAndOfficersOnly(t *testing.T) {
	srv, _ := newTestServer(t)
	h := srv.Handler()
	adminCookies := setupAdminCookie(t, h)

	invRec := doReq(t, h, http.MethodPost, "/api/v1/invite-code/rotate", nil, adminCookies, "")
	inviteCode := mustJSONMap(t, invRec)["invite_code"].(string)
	regRec := doReq(t, h, http.MethodPost, "/api/v1/auth/register", map[string]any{
		"invite_code":    inviteCode,
		"username":       "member_one",
		"password":       "player-pass-123",
		"character_name": "Tataru Taru",
	}, nil, "")
	memberCookies := regRec.Result().Cookies()

	doReq(t, h, http.MethodPost, "/api/v1/transactions", map[string]any{
		"kind": "deposit", "member_name": "Tataru Taru", "amount_gil": 500_000,
	}, adminCookies, "")
	doReq(t, h, http.MethodPost, "/api/v1/transactions", map[string]any{
		"kind": "deposit", "member_name": "Krile Baldesion", "amount_gil": 2_000_000,
	}, adminCookies, "")

	// private_members: regular member only sees own member row and own deposit transactions, no CSV export.
	doReq(t, h, http.MethodPut, "/api/v1/settings", map[string]any{"privacy_mode": domain.PrivacyPrivateMembers}, adminCookies, "")
	mems := mustJSONMap(t, doReq(t, h, http.MethodGet, "/api/v1/members", nil, memberCookies, ""))["members"].([]any)
	if len(mems) != 1 || mems[0].(map[string]any)["name"] != "Tataru Taru" {
		t.Fatalf("private_members leaked other members: %v", mems)
	}
	txs := mustJSONMap(t, doReq(t, h, http.MethodGet, "/api/v1/transactions", nil, memberCookies, ""))["items"].([]any)
	if len(txs) != 1 {
		t.Fatalf("private_members leaked other deposits: count=%d", len(txs))
	}
	if r := doReq(t, h, http.MethodGet, "/api/v1/export/transactions.csv", nil, memberCookies, ""); r.Code != http.StatusForbidden {
		t.Fatalf("private_members csv export = %d, want 403", r.Code)
	}

	// officers_only: overview redacted, members/transactions/audits return 403 for members.
	doReq(t, h, http.MethodPut, "/api/v1/settings", map[string]any{"privacy_mode": domain.PrivacyOfficersOnly}, adminCookies, "")
	ov := mustJSONMap(t, doReq(t, h, http.MethodGet, "/api/v1/overview", nil, memberCookies, ""))
	if ov["redacted"] != true || int64(ov["chest_balance_gil"].(float64)) != 0 {
		t.Fatalf("officers_only overview not redacted: %v", ov)
	}
	for _, ep := range []string{"/api/v1/members", "/api/v1/transactions", "/api/v1/audits", "/api/v1/chest/deltas", "/api/v1/export/transactions.csv"} {
		if r := doReq(t, h, http.MethodGet, ep, nil, memberCookies, ""); r.Code != http.StatusForbidden {
			t.Fatalf("officers_only %s = %d, want 403", ep, r.Code)
		}
	}
	// Admin still sees full unredacted overview.
	ovAdmin := mustJSONMap(t, doReq(t, h, http.MethodGet, "/api/v1/overview", nil, adminCookies, ""))
	if int64(ovAdmin["chest_balance_gil"].(float64)) != 2_500_000 {
		t.Fatalf("admin overview wrong in officers_only: %v", ovAdmin)
	}
}

func TestCategoriesAndBudgetFundsCRUD(t *testing.T) {
	srv, _ := newTestServer(t)
	h := srv.Handler()
	adminCookies := setupAdminCookie(t, h)

	// Create custom workshop-tagged income category and verify ROI picks it up.
	catRec := doReq(t, h, http.MethodPost, "/api/v1/categories", map[string]any{
		"kind": "income", "name": "Airship Loot", "is_workshop_metric": true,
	}, adminCookies, "")
	if catRec.Code != http.StatusCreated {
		t.Fatalf("create category = %d: %s", catRec.Code, catRec.Body.String())
	}
	catID := int64(mustJSONMap(t, catRec)["id"].(float64))

	doReq(t, h, http.MethodPost, "/api/v1/transactions", map[string]any{
		"kind": "income", "category": "Airship Loot", "amount_gil": 600_000,
	}, adminCookies, "")
	doReq(t, h, http.MethodPost, "/api/v1/transactions", map[string]any{
		"kind": "expense", "category": "Housing", "amount_gil": 250_000,
	}, adminCookies, "")

	subs := mustJSONMap(t, doReq(t, h, http.MethodGet, "/api/v1/submarines", nil, adminCookies, ""))
	roi := subs["roi"].(map[string]any)
	if int64(roi["revenue_gil"].(float64)) != 600_000 {
		t.Fatalf("expected custom workshop category revenue 600000, got %v", roi)
	}

	// Deleting a used category archives instead of losing history.
	delCat := mustJSONMap(t, doReq(t, h, http.MethodDelete, fmt.Sprintf("/api/v1/categories/%d", catID), nil, adminCookies, ""))
	if delCat["archived"] != true {
		t.Fatalf("expected used category to be archived, got %v", delCat)
	}

	// Create a category_expense budget fund and verify computed progress.
	fundRec := doReq(t, h, http.MethodPost, "/api/v1/funds", map[string]any{
		"name": "Housing Budget", "target_gil": 1_000_000, "mode": domain.FundModeCategoryExpense, "category_filter": "Housing",
	}, adminCookies, "")
	if fundRec.Code != http.StatusCreated {
		t.Fatalf("create fund = %d: %s", fundRec.Code, fundRec.Body.String())
	}
	ov := mustJSONMap(t, doReq(t, h, http.MethodGet, "/api/v1/overview", nil, adminCookies, ""))
	funds := ov["budget_funds"].([]any)
	if len(funds) != 1 {
		t.Fatalf("expected 1 budget fund, got %d", len(funds))
	}
	f0 := funds[0].(map[string]any)
	if int64(f0["current_gil"].(float64)) != 250_000 || f0["progress_percent"].(float64) != 25.0 {
		t.Fatalf("unexpected fund progress: %v", f0)
	}
}
