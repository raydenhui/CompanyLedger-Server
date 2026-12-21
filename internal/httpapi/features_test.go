package httpapi

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"testing"

	_ "modernc.org/sqlite"

	"github.com/raydenhui/CompanyLedger-Server/internal/db"
	"github.com/raydenhui/CompanyLedger-Server/internal/domain"
)

func setupAdminCookie(t *testing.T, h http.Handler) []*http.Cookie {
	t.Helper()
	rec := doReq(t, h, http.MethodPost, "/api/v1/auth/setup", map[string]any{
		"fc_name":  "Seventh Dawn",
		"world":    "Tonberry",
		"password": "admin-password-123",
	}, nil, "")
	if rec.Code != http.StatusCreated {
		t.Fatalf("setup = %d: %s", rec.Code, rec.Body.String())
	}
	return rec.Result().Cookies()
}

func TestFeatures_ManualWorkshopFleetStockAndVoyage(t *testing.T) {
	srv, _ := newTestServer(t)
	h := srv.Handler()
	cookies := setupAdminCookie(t, h)

	// Upsert slot 1 manually with 24h voyage timer
	up := doReq(t, h, http.MethodPut, "/api/v1/submarines/1", map[string]any{
		"name":             "Syldra",
		"rank":             110,
		"build_code":       "S+S+U+C",
		"route_code":       "OJ",
		"duration_minutes": 1440,
		"notes":            "Gil farming",
	}, cookies, "")
	if up.Code != http.StatusOK {
		t.Fatalf("upsert sub = %d: %s", up.Code, up.Body.String())
	}
	var slot domain.SubmarineSlot
	_ = json.Unmarshal(up.Body.Bytes(), &slot)
	wantReturn := srv.now().Unix() + 1440*60
	if slot.ReturnTimeUnix != wantReturn || slot.Name != "Syldra" {
		t.Fatalf("slot = %+v, want ReturnTimeUnix=%d", slot, wantReturn)
	}

	// Record manual voyage return with treasury income and immediate 18h re-dispatch
	voy := doReq(t, h, http.MethodPost, "/api/v1/submarines/1/voyage", map[string]any{
		"route_code":               "OJ",
		"salvaged_accessories_gil": 450000,
		"total_vendor_gil":         455000,
		"loot_summary":             "3x Extravagant Bangle",
		"log_income":               true,
		"next_duration_minutes":    1080,
	}, cookies, "")
	if voy.Code != http.StatusCreated {
		t.Fatalf("manual voyage = %d: %s", voy.Code, voy.Body.String())
	}
	voyMap := mustJSONMap(t, voy)
	if voyMap["transaction"] == nil {
		t.Fatalf("expected treasury income transaction created")
	}

	// Update consumables with absolute values + purchase expense, then quick delta adjust
	stk1 := doReq(t, h, http.MethodPost, "/api/v1/stock", map[string]any{
		"chest_mrm":      500,
		"bag_mrm":        50,
		"chest_ceruleum": 300,
		"bag_ceruleum":   20,
		"fc_credits":     125000,
		"expense_gil":    150000,
	}, cookies, "")
	if stk1.Code != http.StatusCreated {
		t.Fatalf("manual stock = %d: %s", stk1.Code, stk1.Body.String())
	}
	stk2 := doReq(t, h, http.MethodPost, "/api/v1/stock", map[string]any{
		"delta_mrm":      -20,
		"delta_ceruleum": 100,
	}, cookies, "")
	if stk2.Code != http.StatusCreated {
		t.Fatalf("delta stock = %d: %s", stk2.Code, stk2.Body.String())
	}

	// Log a submarine part upgrade CAPEX entry to verify ROI calculation
	partTx := doReq(t, h, http.MethodPost, "/api/v1/transactions", map[string]any{
		"kind": "expense", "category": "Submarine / Workshop", "amount_gil": 150000, "details": "Modified Unkiu Bow",
	}, cookies, "")
	if partTx.Code != http.StatusCreated {
		t.Fatalf("sub capex tx = %d: %s", partTx.Code, partTx.Body.String())
	}

	subRespRec := doReq(t, h, http.MethodGet, "/api/v1/submarines", nil, cookies, "")
	var subResp domain.SubmarinesResponse
	_ = json.Unmarshal(subRespRec.Body.Bytes(), &subResp)
	if subResp.Stock == nil || subResp.Stock.TotalMRM != 530 || subResp.Stock.TotalCeruleum != 420 || subResp.Stock.FCCredits != 125000 {
		t.Fatalf("stock = %+v, want MRM=530 Cer=420 Credits=125000", subResp.Stock)
	}
	if subResp.Fleet[0].ReturnTimeUnix != srv.now().Unix()+1080*60 {
		t.Fatalf("redispatch return = %d, want %d", subResp.Fleet[0].ReturnTimeUnix, srv.now().Unix()+1080*60)
	}
	if subResp.ROI.RevenueGil != 455000 || subResp.ROI.CapexGil != 150000 {
		t.Fatalf("roi = %+v, want rev=455000 capex=150000", subResp.ROI)
	}

	// Delete slot 1
	if del := doReq(t, h, http.MethodDelete, "/api/v1/submarines/1", nil, cookies, ""); del.Code != http.StatusOK {
		t.Fatalf("delete sub = %d: %s", del.Code, del.Body.String())
	}
}

func TestFeatures_TransactionEditAndMemberSubmissionsWorkflow(t *testing.T) {
	srv, _ := newTestServer(t)
	h := srv.Handler()
	adminCookies := setupAdminCookie(t, h)

	// Create two ledger transactions and edit the first one
	t1Rec := doReq(t, h, http.MethodPost, "/api/v1/transactions", map[string]any{
		"kind": "deposit", "member_name": "Tataru Taru", "amount_gil": 1000000, "tx_date": "2026-12-01",
	}, adminCookies, "")
	t2Rec := doReq(t, h, http.MethodPost, "/api/v1/transactions", map[string]any{
		"kind": "expense", "category": "Housing", "amount_gil": 250000, "tx_date": "2026-12-02",
	}, adminCookies, "")
	if t1Rec.Code != http.StatusCreated || t2Rec.Code != http.StatusCreated {
		t.Fatalf("seed tx failed: %d / %d", t1Rec.Code, t2Rec.Code)
	}
	var t1 domain.Transaction
	_ = json.Unmarshal(t1Rec.Body.Bytes(), &t1)

	editRec := doReq(t, h, http.MethodPut, fmt.Sprintf("/api/v1/transactions/%d", t1.ID), map[string]any{
		"kind": "deposit", "member_name": "Tataru Taru", "amount_gil": 1500000, "tx_date": "2026-12-01", "details": "Corrected deposit",
	}, adminCookies, "")
	if editRec.Code != http.StatusOK {
		t.Fatalf("edit tx = %d: %s", editRec.Code, editRec.Body.String())
	}
	ovRec := doReq(t, h, http.MethodGet, "/api/v1/overview", nil, adminCookies, "")
	var ov domain.OverviewResponse
	_ = json.Unmarshal(ovRec.Body.Bytes(), &ov)
	if ov.ChestBalanceGil != 1250000 {
		t.Fatalf("chest balance after edit = %d, want 1250000", ov.ChestBalanceGil)
	}

	// Register/create player and test submission queue (submit -> approve / submit -> reject / submit -> withdraw)
	uRec := doReq(t, h, http.MethodPost, "/api/v1/users", map[string]any{
		"username":       "krile",
		"password":       "krile-pass-123",
		"character_name": "Krile Mayer",
		"role":           "member",
	}, adminCookies, "")
	if uRec.Code != http.StatusCreated {
		t.Fatalf("create player = %d", uRec.Code)
	}
	pLogin := doReq(t, h, http.MethodPost, "/api/v1/auth/login", map[string]any{
		"username": "krile",
		"password": "krile-pass-123",
	}, nil, "")
	playerCookies := pLogin.Result().Cookies()

	s1Rec := doReq(t, h, http.MethodPost, "/api/v1/submissions", map[string]any{
		"kind": "deposit", "amount_gil": 500000, "details": "Guild donation",
	}, playerCookies, "")
	s2Rec := doReq(t, h, http.MethodPost, "/api/v1/submissions", map[string]any{
		"kind": "expense", "category": "Others", "amount_gil": 99000, "details": "Duplicate",
	}, playerCookies, "")
	s3Rec := doReq(t, h, http.MethodPost, "/api/v1/submissions", map[string]any{
		"kind": "expense", "category": "Others", "amount_gil": 10000, "details": "Typo",
	}, playerCookies, "")
	if s1Rec.Code != http.StatusCreated || s2Rec.Code != http.StatusCreated || s3Rec.Code != http.StatusCreated {
		t.Fatalf("create submissions failed")
	}
	var s1, s2, s3 domain.PendingSubmission
	_ = json.Unmarshal(s1Rec.Body.Bytes(), &s1)
	_ = json.Unmarshal(s2Rec.Body.Bytes(), &s2)
	_ = json.Unmarshal(s3Rec.Body.Bytes(), &s3)

	// Player withdraws s3
	if wRec := doReq(t, h, http.MethodDelete, fmt.Sprintf("/api/v1/submissions/%d", s3.ID), nil, playerCookies, ""); wRec.Code != http.StatusOK {
		t.Fatalf("withdraw submission = %d: %s", wRec.Code, wRec.Body.String())
	}

	// Admin approves s1 and rejects s2
	if aRec := doReq(t, h, http.MethodPost, fmt.Sprintf("/api/v1/submissions/%d/approve", s1.ID), nil, adminCookies, ""); aRec.Code != http.StatusOK {
		t.Fatalf("approve submission = %d: %s", aRec.Code, aRec.Body.String())
	}
	// Approving again must 409 Conflict
	if a2Rec := doReq(t, h, http.MethodPost, fmt.Sprintf("/api/v1/submissions/%d/approve", s1.ID), nil, adminCookies, ""); a2Rec.Code != http.StatusConflict {
		t.Fatalf("double approve = %d, want 409", a2Rec.Code)
	}
	if rRec := doReq(t, h, http.MethodPost, fmt.Sprintf("/api/v1/submissions/%d/reject", s2.ID), map[string]any{"review_note": "Already logged"}, adminCookies, ""); rRec.Code != http.StatusOK {
		t.Fatalf("reject submission = %d: %s", rRec.Code, rRec.Body.String())
	}

	ovRec2 := doReq(t, h, http.MethodGet, "/api/v1/overview", nil, adminCookies, "")
	_ = json.Unmarshal(ovRec2.Body.Bytes(), &ov)
	if ov.ChestBalanceGil != 1750000 {
		t.Fatalf("chest balance after approval = %d, want 1750000", ov.ChestBalanceGil)
	}
}

func TestFeatures_ChestResourcesWatchlistAndMySummary(t *testing.T) {
	srv, _ := newTestServer(t)
	h := srv.Handler()
	adminCookies := setupAdminCookie(t, h)

	// Update settings with savings goal and verify partial update preserves modules
	goalGil := int64(50000000)
	goalName := "Shirogane Mansion"
	setRec := doReq(t, h, http.MethodPut, "/api/v1/settings", map[string]any{
		"savings_goal_name": goalName,
		"savings_goal_gil":  goalGil,
		"enable_submarines": false,
	}, adminCookies, "")
	if setRec.Code != http.StatusOK {
		t.Fatalf("update settings = %d: %s", setRec.Code, setRec.Body.String())
	}
	// Partial update of world should keep savings goal & disabled submarines intact
	if setRec2 := doReq(t, h, http.MethodPut, "/api/v1/settings", map[string]any{"world": "Chocobo"}, adminCookies, ""); setRec2.Code != http.StatusOK {
		t.Fatalf("partial settings = %d", setRec2.Code)
	}
	var setOut domain.FCSettings
	_ = json.Unmarshal(doReq(t, h, http.MethodGet, "/api/v1/settings", nil, adminCookies, "").Body.Bytes(), &setOut)
	if setOut.SavingsGoalGil != goalGil || setOut.EnableSubmarines || !setOut.EnableWatchlist || setOut.World != "Chocobo" {
		t.Fatalf("settings after partial update = %+v", setOut)
	}

	// Create, adjust (+/-), update, and delete ChestResource
	cRec := doReq(t, h, http.MethodPost, "/api/v1/resources", map[string]any{
		"name":            "Thavnairian Onion",
		"category":        "Gardening",
		"quantity":        12,
		"target_quantity": 20,
		"unit":            "pcs",
		"chest_tab":       "Tab 2",
	}, adminCookies, "")
	if cRec.Code != http.StatusCreated {
		t.Fatalf("create resource = %d: %s", cRec.Code, cRec.Body.String())
	}
	var res domain.ChestResource
	_ = json.Unmarshal(cRec.Body.Bytes(), &res)

	uRec := doReq(t, h, http.MethodPut, fmt.Sprintf("/api/v1/resources/%d", res.ID), map[string]any{
		"delta_quantity": 10,
	}, adminCookies, "")
	if uRec.Code != http.StatusOK {
		t.Fatalf("delta resource = %d: %s", uRec.Code, uRec.Body.String())
	}
	_ = json.Unmarshal(uRec.Body.Bytes(), &res)
	if res.Quantity != 22 {
		t.Fatalf("resource qty = %d, want 22", res.Quantity)
	}

	if dRec := doReq(t, h, http.MethodDelete, fmt.Sprintf("/api/v1/resources/%d", res.ID), nil, adminCookies, ""); dRec.Code != http.StatusOK {
		t.Fatalf("delete resource = %d", dRec.Code)
	}

	// Player summary bound to in-game character
	_ = doReq(t, h, http.MethodPost, "/api/v1/users", map[string]any{
		"username":       "urianger",
		"password":       "urianger-pass-123",
		"character_name": "Urianger Augurelt",
		"role":           "member",
	}, adminCookies, "")
	_ = doReq(t, h, http.MethodPost, "/api/v1/transactions", map[string]any{
		"kind": "deposit", "member_name": "Urianger Augurelt", "amount_gil": 777000,
	}, adminCookies, "")
	pCookies := doReq(t, h, http.MethodPost, "/api/v1/auth/login", map[string]any{
		"username": "urianger",
		"password": "urianger-pass-123",
	}, nil, "").Result().Cookies()

	myRec := doReq(t, h, http.MethodGet, "/api/v1/me/summary", nil, pCookies, "")
	if myRec.Code != http.StatusOK {
		t.Fatalf("my summary = %d: %s", myRec.Code, myRec.Body.String())
	}
	var ms domain.CharacterSelfSummary
	_ = json.Unmarshal(myRec.Body.Bytes(), &ms)
	if ms.CharacterName != "Urianger Augurelt" || ms.Member == nil || ms.Member.TotalDeposit != 777000 {
		t.Fatalf("my summary = %+v", ms)
	}
}

func TestFeatures_LocalPluginBackupImportAndAlertDedupe(t *testing.T) {
	srv, store := newTestServer(t)
	h := srv.Handler()
	cookies := setupAdminCookie(t, h)

	payload := map[string]any{
		"Transactions": []map[string]any{
			{
				"TxDate":       "2026-12-01",
				"Kind":         "Deposit",
				"Category":     "Member Deposit",
				"MemberName":   "Yshtola Rhul",
				"AmountGil":    300000,
				"Details":      "Standalone export",
				"CreatedAtUtc": "2026-12-01T10:00:00Z",
			},
		},
		"Audits": []map[string]any{
			{
				"AuditedAtUtc": "2026-12-01T11:00:00Z",
				"AuditDate":    "2026-12-01",
				"AuditedBy":    "Yshtola Rhul",
				"ActualGil":    300000,
				"Notes":        "Check OK",
			},
		},
		"Voyages": []map[string]any{
			{
				"SlotIndex":              1,
				"SubmarineName":          "Syldra",
				"CompletedAtUtc":         "2026-12-01T12:00:00Z",
				"ReturnTimeUnix":         1796126400,
				"RouteCode":              "OJ",
				"SalvagedAccessoriesGil": 320000,
				"TotalVendorGil":         325000,
				"DedupeKey":              "slot1-oy-1796126400",
			},
		},
	}

	imp1 := mustJSONMap(t, doReq(t, h, http.MethodPost, "/api/v1/import/local-json", payload, cookies, ""))
	if int(imp1["transactions_imported"].(float64)) != 1 || int(imp1["voyages_imported"].(float64)) != 1 {
		t.Fatalf("first local import = %v", imp1)
	}

	// Second import must be idempotent and skip duplicates
	imp2 := mustJSONMap(t, doReq(t, h, http.MethodPost, "/api/v1/import/local-json", payload, cookies, ""))
	if int(imp2["transactions_imported"].(float64)) != 0 || int(imp2["voyages_imported"].(float64)) != 0 {
		t.Fatalf("repeat local import not idempotent: %v", imp2)
	}

	// Alert dedupe claims once per key
	firstClaim, err := store.TryClaimAlertKey("subreturn:1:1796126400", srv.now())
	if err != nil || !firstClaim {
		t.Fatalf("first claim = (%v, %v), want (true, nil)", firstClaim, err)
	}
	secondClaim, err := store.TryClaimAlertKey("subreturn:1:1796126400", srv.now())
	if err != nil || secondClaim {
		t.Fatalf("second claim = (%v, %v), want (false, nil)", secondClaim, err)
	}
}

func TestFeatures_MemberWithdrawalAndOverdraftProtection(t *testing.T) {
	srv, _ := newTestServer(t)
	h := srv.Handler()
	adminCookies := setupAdminCookie(t, h)
	doReq(t, h, http.MethodPut, "/api/v1/settings", map[string]any{"preset": "coop_bank", "apply_preset": true}, adminCookies, "")

	// Setup player account bound to Tataru Taru
	invRec := doReq(t, h, http.MethodPost, "/api/v1/invite-code/rotate", nil, adminCookies, "")
	inviteCode := mustJSONMap(t, invRec)["invite_code"].(string)
	regRec := doReq(t, h, http.MethodPost, "/api/v1/auth/register", map[string]any{
		"invite_code":    inviteCode,
		"username":       "tataru",
		"password":       "player-pass-123",
		"character_name": "Tataru Taru",
	}, nil, "")
	if regRec.Code != http.StatusCreated {
		t.Fatalf("register = %d: %s", regRec.Code, regRec.Body.String())
	}
	playerCookies := regRec.Result().Cookies()

	botKeyRec := doReq(t, h, http.MethodPost, "/api/v1/api-keys", map[string]any{
		"label": "bot",
		"scope": domain.ScopeDiscordBot,
	}, adminCookies, "")
	botKey := mustJSONMap(t, botKeyRec)["plaintext_key"].(string)

	// Link player to Discord for testing /api/v1/discord/submissions overdraft protection
	pCodeRec := doReq(t, h, http.MethodPost, "/api/v1/auth/discord-link/code", map[string]any{}, playerCookies, "")
	pCode := mustDecodeJSON[domain.DiscordLinkCodeResponse](t, pCodeRec.Body.Bytes()).Code
	_ = doReq(t, h, http.MethodPost, "/api/v1/discord/link/claim", map[string]any{
		"code":             pCode,
		"discord_user_id":  "444555666777888999",
		"discord_username": "tataru_dc",
	}, nil, botKey)

	// Seed 1,000,000 Gil deposit for Tataru Taru
	depRec := doReq(t, h, http.MethodPost, "/api/v1/transactions", map[string]any{
		"kind": "deposit", "member_name": "Tataru Taru", "amount_gil": 1_000_000, "tx_date": "2026-12-01",
	}, adminCookies, "")
	if depRec.Code != http.StatusCreated {
		t.Fatalf("deposit = %d: %s", depRec.Code, depRec.Body.String())
	}
	depID := int64(mustJSONMap(t, depRec)["id"].(float64))

	// Direct overdraft (> 1,000,000) must fail with 400
	overRec := doReq(t, h, http.MethodPost, "/api/v1/transactions", map[string]any{
		"kind": "withdraw", "member_name": "Tataru Taru", "amount_gil": 1_200_000,
	}, adminCookies, "")
	if overRec.Code != http.StatusBadRequest {
		t.Fatalf("overdraft direct withdrawal = %d, want 400: %s", overRec.Code, overRec.Body.String())
	}

	// Valid partial withdrawal (400,000) via "withdraw" alias succeeds -> 600,000 remaining
	wdRec := doReq(t, h, http.MethodPost, "/api/v1/transactions", map[string]any{
		"kind": "withdraw", "member_name": "Tataru Taru", "amount_gil": 400_000, "details": "Crafting gear",
	}, adminCookies, "")
	if wdRec.Code != http.StatusCreated {
		t.Fatalf("valid withdrawal = %d: %s", wdRec.Code, wdRec.Body.String())
	}
	var wdTx domain.Transaction
	_ = json.Unmarshal(wdRec.Body.Bytes(), &wdTx)
	if wdTx.Kind != "withdrawal" || wdTx.ChestFlowGil != -400_000 || wdTx.Scope != "member_capital" {
		t.Fatalf("unexpected withdrawal tx: %+v", wdTx)
	}

	// Editing original deposit down to 300,000 (< 400,000 already withdrawn) must be rejected
	shrinkRec := doReq(t, h, http.MethodPut, fmt.Sprintf("/api/v1/transactions/%d", depID), map[string]any{
		"kind": "deposit", "member_name": "Tataru Taru", "amount_gil": 300_000, "tx_date": "2026-12-01",
	}, adminCookies, "")
	if shrinkRec.Code != http.StatusBadRequest {
		t.Fatalf("shrink deposit below withdrawn = %d, want 400: %s", shrinkRec.Code, shrinkRec.Body.String())
	}

	// Member submits a 350,000 withdrawal request via web -> succeeds (leaves 250,000 unreserved)
	sub1 := doReq(t, h, http.MethodPost, "/api/v1/submissions", map[string]any{
		"kind": "withdrawal", "amount_gil": 350_000, "details": "Relic mat",
	}, playerCookies, "")
	if sub1.Code != http.StatusCreated {
		t.Fatalf("player withdrawal submission 1 = %d: %s", sub1.Code, sub1.Body.String())
	}
	sub1ID := int64(mustJSONMap(t, sub1)["id"].(float64))

	// Second pending withdrawal for 300,000 via Discord bot exceeds 600k - 350k = 250k -> rejected 400
	subOver := doReq(t, h, http.MethodPost, "/api/v1/discord/submissions", map[string]any{
		"discord_user_id": "444555666777888999",
		"kind":            "withdraw",
		"amount_gil":      300_000,
	}, nil, botKey)
	if subOver.Code != http.StatusBadRequest {
		t.Fatalf("cumulative pending withdrawal overdraft = %d, want 400: %s", subOver.Code, subOver.Body.String())
	}

	// Approving valid submission #1 reduces net deposit to 250,000 and reconciles cleanly
	appRec := doReq(t, h, http.MethodPost, fmt.Sprintf("/api/v1/submissions/%d/approve", sub1ID), map[string]any{}, adminCookies, "")
	if appRec.Code != http.StatusOK {
		t.Fatalf("approve withdrawal = %d: %s", appRec.Code, appRec.Body.String())
	}

	ovMap := mustJSONMap(t, doReq(t, h, http.MethodGet, "/api/v1/overview", nil, adminCookies, ""))
	if ovMap["reconciliation_ok"] != true || int64(ovMap["member_deposits_gil"].(float64)) != 250_000 || int64(ovMap["member_withdrawals_gil"].(float64)) != 750_000 {
		t.Fatalf("unexpected overview after withdrawals: %v", ovMap)
	}
}

func TestFeatures_WithdrawalGuardsDeleteImportAndImpersonation(t *testing.T) {
	srv, _ := newTestServer(t)
	h := srv.Handler()
	adminCookies := setupAdminCookie(t, h)
	doReq(t, h, http.MethodPut, "/api/v1/settings", map[string]any{"preset": "coop_bank", "apply_preset": true}, adminCookies, "")

	// Setup player account bound to Tataru Taru and another member Krile Baldesion
	invRec := doReq(t, h, http.MethodPost, "/api/v1/invite-code/rotate", nil, adminCookies, "")
	inviteCode := mustJSONMap(t, invRec)["invite_code"].(string)
	regRec := doReq(t, h, http.MethodPost, "/api/v1/auth/register", map[string]any{
		"invite_code":    inviteCode,
		"username":       "tataru_user",
		"password":       "player-pass-123",
		"character_name": "Tataru Taru",
	}, nil, "")
	if regRec.Code != http.StatusCreated {
		t.Fatalf("register = %d: %s", regRec.Code, regRec.Body.String())
	}
	playerCookies := regRec.Result().Cookies()

	botKeyRec := doReq(t, h, http.MethodPost, "/api/v1/api-keys", map[string]any{
		"label": "bot",
		"scope": domain.ScopeDiscordBot,
	}, adminCookies, "")
	botKey := mustJSONMap(t, botKeyRec)["plaintext_key"].(string)

	linkCodeRec := doReq(t, h, http.MethodPost, "/api/v1/auth/discord-link/code", map[string]any{}, playerCookies, "")
	linkCode := mustDecodeJSON[domain.DiscordLinkCodeResponse](t, linkCodeRec.Body.Bytes()).Code
	if claimRec := doReq(t, h, http.MethodPost, "/api/v1/discord/link/claim", map[string]any{
		"code":             linkCode,
		"discord_user_id":  "444555666777888991",
		"discord_username": "tataru_dc",
	}, nil, botKey); claimRec.Code != http.StatusOK {
		t.Fatalf("claim discord link = %d: %s", claimRec.Code, claimRec.Body.String())
	}

	// Krile deposits 1,000,000 Gil; Tataru deposits 500,000 Gil and withdraws 300,000 Gil
	if rec := doReq(t, h, http.MethodPost, "/api/v1/transactions", map[string]any{
		"kind": "deposit", "member_name": "Krile Baldesion", "amount_gil": 1_000_000, "tx_date": "2026-12-01",
	}, adminCookies, ""); rec.Code != http.StatusCreated {
		t.Fatalf("krile deposit = %d: %s", rec.Code, rec.Body.String())
	}
	depRec := doReq(t, h, http.MethodPost, "/api/v1/transactions", map[string]any{
		"kind": "deposit", "member_name": "Tataru Taru", "amount_gil": 500_000, "tx_date": "2026-12-02",
	}, adminCookies, "")
	if depRec.Code != http.StatusCreated {
		t.Fatalf("tataru deposit = %d: %s", depRec.Code, depRec.Body.String())
	}
	depID := int64(mustJSONMap(t, depRec)["id"].(float64))

	// Case-insensitive withdrawal ("tataru taru") draws from Tataru Taru's 500k deposit
	wdRec := doReq(t, h, http.MethodPost, "/api/v1/transactions", map[string]any{
		"kind": "withdrawal", "member_name": "tataru taru", "amount_gil": 300_000, "tx_date": "2026-12-03",
	}, adminCookies, "")
	if wdRec.Code != http.StatusCreated {
		t.Fatalf("case-insensitive withdrawal = %d: %s", wdRec.Code, wdRec.Body.String())
	}
	wdID := int64(mustJSONMap(t, wdRec)["id"].(float64))

	// Case-insensitive overdraft (250k > remaining 200k) must fail with 400
	overMixedRec := doReq(t, h, http.MethodPost, "/api/v1/transactions", map[string]any{
		"kind": "withdraw", "member_name": "TATARU TARU", "amount_gil": 250_000,
	}, adminCookies, "")
	if overMixedRec.Code != http.StatusBadRequest {
		t.Fatalf("mixed-case overdraft = %d, want 400: %s", overMixedRec.Code, overMixedRec.Body.String())
	}

	// Non-officer member cannot submit a withdrawal naming another character via Web UI or Discord
	impWebRec := doReq(t, h, http.MethodPost, "/api/v1/submissions", map[string]any{
		"kind":        "withdrawal",
		"member_name": "Krile Baldesion",
		"amount_gil":  100_000,
	}, playerCookies, "")
	if impWebRec.Code != http.StatusForbidden {
		t.Fatalf("web impersonation withdrawal = %d, want 403: %s", impWebRec.Code, impWebRec.Body.String())
	}

	impDiscordRec := doReq(t, h, http.MethodPost, "/api/v1/discord/submissions", map[string]any{
		"discord_user_id": "444555666777888991",
		"kind":            "withdraw",
		"member_name":     "Krile Baldesion",
		"amount_gil":      100_000,
	}, nil, botKey)
	if impDiscordRec.Code != http.StatusForbidden {
		t.Fatalf("discord impersonation withdrawal = %d, want 403: %s", impDiscordRec.Code, impDiscordRec.Body.String())
	}

	// Importing local backup where withdrawals exceed deposits must fail 400 and roll back atomically
	badImport := map[string]any{
		"Transactions": []map[string]any{
			{
				"Id":           99,
				"TxDate":       "2026-12-04",
				"Kind":         5,
				"MemberName":   "Alisaie Leveilleur",
				"AmountGil":    200_000,
				"Details":      "Unbacked withdrawal",
				"CreatedAtUtc": "2026-12-04T10:00:00Z",
			},
			{
				"Id":           100,
				"TxDate":       "2026-12-04",
				"Kind":         0,
				"MemberName":   "Alisaie Leveilleur",
				"AmountGil":    50_000,
				"Details":      "Smaller deposit",
				"CreatedAtUtc": "2026-12-04T09:00:00Z",
			},
		},
	}
	impFailRec := doReq(t, h, http.MethodPost, "/api/v1/import/local-json", badImport, adminCookies, "")
	if impFailRec.Code != http.StatusBadRequest {
		t.Fatalf("overdrawn local import = %d, want 400: %s", impFailRec.Code, impFailRec.Body.String())
	}
	txListAfterImport := mustJSONMap(t, doReq(t, h, http.MethodGet, "/api/v1/transactions", nil, adminCookies, ""))
	if int(txListAfterImport["total"].(float64)) != 3 {
		t.Fatalf("expected atomic rollback leaving 3 txs, got %v", txListAfterImport["total"])
	}

	// Deleting Tataru's deposit while 300k withdrawal exists must fail 400
	delBlockedRec := doReq(t, h, http.MethodDelete, fmt.Sprintf("/api/v1/transactions/%d", depID), nil, adminCookies, "")
	if delBlockedRec.Code != http.StatusBadRequest {
		t.Fatalf("delete deposit backing withdrawal = %d, want 400: %s", delBlockedRec.Code, delBlockedRec.Body.String())
	}

	// Deleting withdrawal first, then deleting deposit succeeds with 200 OK
	delWdRec := doReq(t, h, http.MethodDelete, fmt.Sprintf("/api/v1/transactions/%d", wdID), nil, adminCookies, "")
	if delWdRec.Code != http.StatusOK {
		t.Fatalf("delete withdrawal = %d: %s", delWdRec.Code, delWdRec.Body.String())
	}
	delDepRec := doReq(t, h, http.MethodDelete, fmt.Sprintf("/api/v1/transactions/%d", depID), nil, adminCookies, "")
	if delDepRec.Code != http.StatusOK {
		t.Fatalf("delete deposit after withdrawal removal = %d: %s", delDepRec.Code, delDepRec.Body.String())
	}
}

func TestMigrationV5_ConvertsLegacyLoansToOperatingExpenseAndIncome(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "legacy.db")

	// Bootstrap schema first, then roll back migration marker 5 and insert legacy loan/repayment rows.
	st, err := db.Open(dbPath)
	if err != nil {
		t.Fatalf("initial open: %v", err)
	}
	if err := st.Close(); err != nil {
		t.Fatalf("initial close: %v", err)
	}

	raw, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("raw open: %v", err)
	}
	_, err = raw.Exec(`
		DELETE FROM schema_migrations WHERE version = 5;
		INSERT INTO transactions (tx_date, kind, category, scope, member_name, amount_gil, chest_flow_gil, asset_impact_gil, no_interest_days, details, source, created_by, created_at)
		VALUES
			('2026-01-01', 'deposit', 'Member Deposit', 'member_capital', 'Krile Baldesion', 10000000, 10000000, 10000000, 0, '', 'import', 'admin', '2026-01-01T00:00:00Z'),
			('2026-01-02', 'loan', 'Loan Issued', 'pass_through', 'Tataru Taru', 2000000, -2000000, 0, 14, '', 'import', 'admin', '2026-01-02T00:00:00Z'),
			('2026-01-03', 'repayment', 'Loan Repayment', 'pass_through', 'Tataru Taru', 500000, 500000, 0, 0, 'Partial', 'import', 'admin', '2026-01-03T00:00:00Z');
		INSERT INTO pending_submissions (submitted_by_user_id, submitted_by_name, tx_date, kind, category, scope, member_name, amount_gil, no_interest_days, details, status, created_at)
		VALUES
			(1, 'Tataru Taru', '2026-01-04', 'loan', 'Loan Issued', 'pass_through', 'Tataru Taru', 100000, 7, '', 'pending', '2026-01-04T00:00:00Z'),
			(1, 'Tataru Taru', '2026-01-05', 'repayment', 'Loan Repayment', 'pass_through', 'Tataru Taru', 50000, 0, '', 'pending', '2026-01-05T00:00:00Z');
	`)
	if err != nil {
		t.Fatalf("seed legacy rows: %v", err)
	}
	if err := raw.Close(); err != nil {
		t.Fatalf("raw close: %v", err)
	}

	// Reopening runs migration v5 automatically.
	migrated, err := db.Open(dbPath)
	if err != nil {
		t.Fatalf("migrated open: %v", err)
	}
	defer migrated.Close()

	txs, err := migrated.ListOrderedTransactions()
	if err != nil {
		t.Fatalf("list transactions: %v", err)
	}
	if len(txs) != 3 {
		t.Fatalf("tx count = %d, want 3", len(txs))
	}
	if txs[1].Kind != "expense" || txs[1].Scope != "operating" || txs[1].Category != "Others" || txs[1].ChestFlowGil != -2_000_000 || txs[1].AssetImpactGil != -2_000_000 || txs[1].Details != "Legacy Loan" {
		t.Fatalf("migrated loan tx unexpected: %+v", txs[1])
	}
	if txs[2].Kind != "income" || txs[2].Scope != "operating" || txs[2].Category != "Others" || txs[2].ChestFlowGil != 500_000 || txs[2].AssetImpactGil != 500_000 || txs[2].Details != "Partial" {
		t.Fatalf("migrated repayment tx unexpected: %+v", txs[2])
	}

	settings, err := migrated.GetSettings()
	if err != nil {
		t.Fatalf("get settings: %v", err)
	}
	ov := domain.ComputeOverview(settings, txs, nil)
	if !ov.ReconciliationOK || ov.ChestBalanceGil != 8_500_000 || ov.TotalAssetsGil != 8_500_000 {
		t.Fatalf("unexpected overview after migration v5: %+v", ov)
	}

	subms, err := migrated.ListSubmissions("all", 0)
	if err != nil {
		t.Fatalf("list submissions: %v", err)
	}
	for _, s := range subms {
		if s.Kind == "loan" || s.Kind == "repayment" {
			t.Fatalf("found unmigrated submission kind: %+v", s)
		}
	}
}
