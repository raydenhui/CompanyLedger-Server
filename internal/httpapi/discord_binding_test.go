package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/raydenhui/CompanyLedger-Server/internal/domain"
)

func mustDecodeJSON[T any](t *testing.T, recBody []byte) T {
	t.Helper()
	var out T
	if err := json.Unmarshal(recBody, &out); err != nil {
		t.Fatalf("unmarshal json: %v (%s)", err, string(recBody))
	}
	return out
}

func TestDiscordBinding_AdminAndPlayerLinkFlow(t *testing.T) {
	srv, store := newTestServer(t)
	h := srv.Handler()
	adminCookies := setupAdminCookie(t, h)

	// Bind character name to built-in admin.
	if rec := doReq(t, h, http.MethodPut, "/api/v1/auth/profile", map[string]any{
		"username":       "admin",
		"character_name": "Estinien Varlineau",
	}, adminCookies, ""); rec.Code != http.StatusOK {
		t.Fatalf("update admin profile = %d: %s", rec.Code, rec.Body.String())
	}

	// Create scoped API keys to verify RBAC boundaries.
	createKey := func(scope string) string {
		rec := doReq(t, h, http.MethodPost, "/api/v1/api-keys", map[string]any{
			"label": "test-" + scope,
			"scope": scope,
		}, adminCookies, "")
		if rec.Code != http.StatusCreated {
			t.Fatalf("create api key %s = %d: %s", scope, rec.Code, rec.Body.String())
		}
		return mustJSONMap(t, rec)["plaintext_key"].(string)
	}
	botKey := createKey(domain.ScopeDiscordBot)
	pluginKey := createKey(domain.ScopePluginSync)
	readonlyKey := createKey(domain.ScopeReadOnly)

	// Generate link code for built-in admin (empty body allowed via CSRF rule).
	codeRec := doReq(t, h, http.MethodPost, "/api/v1/auth/discord-link/code", nil, adminCookies, "")
	if codeRec.Code != http.StatusCreated {
		t.Fatalf("create admin link code = %d: %s", codeRec.Code, codeRec.Body.String())
	}
	codeResp := mustDecodeJSON[domain.DiscordLinkCodeResponse](t, codeRec.Body.Bytes())
	if !strings.HasPrefix(codeResp.Code, "CL-LINK-") || len(codeResp.Code) != 17 {
		t.Fatalf("unexpected code format: %q", codeResp.Code)
	}
	if codeResp.ExpiresInSeconds != 600 || codeResp.Command != "/fc link "+codeResp.Code {
		t.Fatalf("unexpected code metadata: %+v", codeResp)
	}

	// Non-discord_bot keys must be rejected from Discord bot endpoints.
	for _, badKey := range []string{pluginKey, readonlyKey} {
		if rec := doReq(t, h, http.MethodPost, "/api/v1/discord/link/claim", map[string]any{
			"code":             codeResp.Code,
			"discord_user_id":  "111222333444555666",
			"discord_username": "estinien_dc",
		}, nil, badKey); rec.Code != http.StatusForbidden {
			t.Fatalf("expected 403 for non-bot key on claim, got %d", rec.Code)
		}
		if rec := doReq(t, h, http.MethodGet, "/api/v1/discord/users/111222333444555666", nil, nil, badKey); rec.Code != http.StatusForbidden {
			t.Fatalf("expected 403 for non-bot key on lookup, got %d", rec.Code)
		}
		if rec := doReq(t, h, http.MethodDelete, "/api/v1/discord/links/111222333444555666", nil, nil, badKey); rec.Code != http.StatusForbidden {
			t.Fatalf("expected 403 for non-bot key on unlink, got %d", rec.Code)
		}
		if rec := doReq(t, h, http.MethodPost, "/api/v1/discord/submissions", map[string]any{
			"discord_user_id": "111222333444555666",
			"kind":            "deposit",
			"amount_gil":      100000,
		}, nil, badKey); rec.Code != http.StatusForbidden {
			t.Fatalf("expected 403 for non-bot key on discord submission, got %d", rec.Code)
		}
	}

	// Claim admin code using discord_bot key (with lowercase + spaces to verify normalization).
	claimRec := doReq(t, h, http.MethodPost, "/api/v1/discord/link/claim", map[string]any{
		"code":             "  " + strings.ToLower(codeResp.Code) + "  ",
		"discord_user_id":  "111222333444555666",
		"discord_username": "estinien_dc",
	}, nil, botKey)
	if claimRec.Code != http.StatusOK {
		t.Fatalf("claim admin code = %d: %s", claimRec.Code, claimRec.Body.String())
	}
	adminProf := mustDecodeJSON[domain.DiscordProfileResponse](t, claimRec.Body.Bytes())
	if !adminProf.Bound || adminProf.Subject != "admin" || adminProf.Role != "admin" || adminProf.CharacterName != "Estinien Varlineau" {
		t.Fatalf("unexpected claimed admin profile: %+v", adminProf)
	}

	// Replaying the single-use code must fail.
	if replay := doReq(t, h, http.MethodPost, "/api/v1/discord/link/claim", map[string]any{
		"code":             codeResp.Code,
		"discord_user_id":  "111222333444555777",
		"discord_username": "replay",
	}, nil, botKey); replay.Code != http.StatusNotFound {
		t.Fatalf("replayed code status = %d, want 404", replay.Code)
	}

	// /api/v1/auth/me exposes bound Discord fields, and roster syncs Discord ID.
	meRec := doReq(t, h, http.MethodGet, "/api/v1/auth/me", nil, adminCookies, "")
	meMap := mustJSONMap(t, meRec)
	if meMap["discord_user_id"] != "111222333444555666" || meMap["discord_username"] != "estinien_dc" {
		t.Fatalf("/auth/me missing discord binding: %v", meMap)
	}
	if mem, merr := store.GetMemberByName("Estinien Varlineau"); merr != nil || mem.DiscordUserID != "111222333444555666" {
		t.Fatalf("expected member roster discord_user_id synced, got %+v err=%v", mem, merr)
	}

	// Register a player account, record a deposit for their character, and generate link code.
	invRec := doReq(t, h, http.MethodPost, "/api/v1/invite-code/rotate", nil, adminCookies, "")
	inviteCode := mustJSONMap(t, invRec)["invite_code"].(string)
	regRec := doReq(t, h, http.MethodPost, "/api/v1/auth/register", map[string]any{
		"invite_code":    inviteCode,
		"username":       "tataru",
		"password":       "player-pass-1234",
		"character_name": "Tataru Taru",
	}, nil, "")
	if regRec.Code != http.StatusCreated {
		t.Fatalf("register = %d: %s", regRec.Code, regRec.Body.String())
	}
	playerCookies := regRec.Result().Cookies()

	// Member cookies must not access Discord bot routes.
	if rec := doReq(t, h, http.MethodGet, "/api/v1/discord/users/111222333444555666", nil, playerCookies, ""); rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for member cookie on bot route, got %d", rec.Code)
	}

	if rec := doReq(t, h, http.MethodPost, "/api/v1/transactions", map[string]any{
		"kind": "deposit", "member_name": "Tataru Taru", "amount_gil": 500000, "tx_date": "2026-12-10",
	}, adminCookies, ""); rec.Code != http.StatusCreated {
		t.Fatalf("seed deposit = %d: %s", rec.Code, rec.Body.String())
	}

	pCodeRec := doReq(t, h, http.MethodPost, "/api/v1/auth/discord-link/code", map[string]any{}, playerCookies, "")
	if pCodeRec.Code != http.StatusCreated {
		t.Fatalf("player link code = %d: %s", pCodeRec.Code, pCodeRec.Body.String())
	}
	pCode := mustDecodeJSON[domain.DiscordLinkCodeResponse](t, pCodeRec.Body.Bytes()).Code

	// Binding admin's already-linked Discord ID to player must fail with 409 Conflict.
	if dupRec := doReq(t, h, http.MethodPost, "/api/v1/discord/link/claim", map[string]any{
		"code":             pCode,
		"discord_user_id":  "111222333444555666",
		"discord_username": "estinien_dc",
	}, nil, botKey); dupRec.Code != http.StatusConflict {
		t.Fatalf("duplicate discord id status = %d, want 409: %s", dupRec.Code, dupRec.Body.String())
	}

	// Claim player's code with a distinct Discord ID (original code must remain valid until claimed).
	pClaimRec := doReq(t, h, http.MethodPost, "/api/v1/discord/link/claim", map[string]any{
		"code":             pCode,
		"discord_user_id":  "999888777666555444",
		"discord_username": "tataru_dc",
	}, nil, botKey)
	if pClaimRec.Code != http.StatusOK {
		t.Fatalf("claim player code = %d: %s", pClaimRec.Code, pClaimRec.Body.String())
	}

	// Bot fetches personal profile & ledger summary.
	profRec := doReq(t, h, http.MethodGet, "/api/v1/discord/users/999888777666555444", nil, nil, botKey)
	if profRec.Code != http.StatusOK {
		t.Fatalf("get discord user profile = %d: %s", profRec.Code, profRec.Body.String())
	}
	pProf := mustDecodeJSON[domain.DiscordProfileResponse](t, profRec.Body.Bytes())
	if pProf.CharacterName != "Tataru Taru" || pProf.Summary == nil || pProf.Summary.Member == nil || pProf.Summary.Member.TotalDeposit != 500000 {
		t.Fatalf("unexpected player discord profile summary: %+v", pProf)
	}

	// Bound player submits a transaction via Discord without specifying member_name -> attributed to Tataru Taru.
	subRec := doReq(t, h, http.MethodPost, "/api/v1/discord/submissions", map[string]any{
		"discord_user_id": "999888777666555444",
		"kind":            "deposit",
		"amount_gil":      250000,
		"details":         "Submitted via /fc submit",
	}, nil, botKey)
	if subRec.Code != http.StatusCreated {
		t.Fatalf("discord create submission = %d: %s", subRec.Code, subRec.Body.String())
	}
	savedSubm := mustDecodeJSON[domain.PendingSubmission](t, subRec.Body.Bytes())
	if savedSubm.SubmittedByUserID != pProf.UserID || savedSubm.SubmittedByName != "Tataru Taru" || savedSubm.MemberName != "Tataru Taru" {
		t.Fatalf("unexpected discord submission attribution: %+v", savedSubm)
	}

	// Approve submission from Discord bot with reviewer attribution.
	appRec := doReq(t, h, http.MethodPost, fmt.Sprintf("/api/v1/submissions/%d/approve", savedSubm.ID), map[string]any{
		"reviewed_by": "Estinien Varlineau",
	}, nil, botKey)
	if appRec.Code != http.StatusOK {
		t.Fatalf("approve submission = %d: %s", appRec.Code, appRec.Body.String())
	}
	var appPayload struct {
		Submission  domain.PendingSubmission `json:"submission"`
		Transaction domain.Transaction       `json:"transaction"`
	}
	_ = json.Unmarshal(appRec.Body.Bytes(), &appPayload)
	if appPayload.Submission.ReviewedBy != "Estinien Varlineau" || appPayload.Transaction.CreatedBy != "Estinien Varlineau" {
		t.Fatalf("unexpected approval attribution: %+v", appPayload)
	}

	// Unlink admin from Web UI, and unlink player from Discord bot.
	if rec := doReq(t, h, http.MethodDelete, "/api/v1/auth/discord-link", nil, adminCookies, ""); rec.Code != http.StatusOK {
		t.Fatalf("admin self unlink = %d: %s", rec.Code, rec.Body.String())
	}
	if rec := doReq(t, h, http.MethodGet, "/api/v1/discord/users/111222333444555666", nil, nil, botKey); rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 after admin unlink, got %d", rec.Code)
	}
	if mem, merr := store.GetMemberByName("Estinien Varlineau"); merr != nil || mem.DiscordUserID != "" {
		t.Fatalf("expected member roster discord_user_id cleared, got %+v err=%v", mem, merr)
	}

	if rec := doReq(t, h, http.MethodDelete, "/api/v1/discord/links/999888777666555444", nil, nil, botKey); rec.Code != http.StatusOK {
		t.Fatalf("discord unlink player = %d: %s", rec.Code, rec.Body.String())
	}
	if rec := doReq(t, h, http.MethodDelete, "/api/v1/discord/links/999888777666555444", nil, nil, botKey); rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 on second unlink, got %d", rec.Code)
	}
}

func TestDiscordBinding_ExpiryDeactivationAndAdminEdit(t *testing.T) {
	srv, _ := newTestServer(t)
	curNow := srv.now()
	srv.nowFn = func() time.Time { return curNow }
	h := srv.Handler()
	adminCookies := setupAdminCookie(t, h)

	botKeyRec := doReq(t, h, http.MethodPost, "/api/v1/api-keys", map[string]any{
		"label": "bot",
		"scope": domain.ScopeDiscordBot,
	}, adminCookies, "")
	botKey := mustJSONMap(t, botKeyRec)["plaintext_key"].(string)

	// 1. Expired code must be rejected with 400.
	codeRec := doReq(t, h, http.MethodPost, "/api/v1/auth/discord-link/code", map[string]any{}, adminCookies, "")
	expCode := mustDecodeJSON[domain.DiscordLinkCodeResponse](t, codeRec.Body.Bytes()).Code
	curNow = curNow.Add(11 * time.Minute)
	if rec := doReq(t, h, http.MethodPost, "/api/v1/discord/link/claim", map[string]any{
		"code":             expCode,
		"discord_user_id":  "123456789012345678",
		"discord_username": "late_user",
	}, nil, botKey); rec.Code != http.StatusBadRequest {
		t.Fatalf("expired code status = %d, want 400: %s", rec.Code, rec.Body.String())
	}

	// 2. Invalid snowflake ID rejected cleanly.
	if rec := doReq(t, h, http.MethodGet, "/api/v1/discord/users/not-a-snowflake", nil, nil, botKey); rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid snowflake status = %d, want 400", rec.Code)
	}

	// 3. Create officer & member accounts, set discord_user_id via PUT /api/v1/users/{id}, check conflicts.
	u1Rec := doReq(t, h, http.MethodPost, "/api/v1/users", map[string]any{
		"username":       "krile",
		"password":       "officer-pass-1234",
		"character_name": "Krile Baldesion",
		"role":           "officer",
	}, adminCookies, "")
	u1 := mustDecodeJSON[domain.User](t, u1Rec.Body.Bytes())
	u2Rec := doReq(t, h, http.MethodPost, "/api/v1/users", map[string]any{
		"username":       "alphinaud",
		"password":       "member-pass-1234",
		"character_name": "Alphinaud Leveilleur",
		"role":           "member",
	}, adminCookies, "")
	u2 := mustDecodeJSON[domain.User](t, u2Rec.Body.Bytes())

	updRec := doReq(t, h, http.MethodPut, fmt.Sprintf("/api/v1/users/%d", u1.ID), map[string]any{
		"character_name":  "Krile Baldesion",
		"role":            "officer",
		"is_active":       true,
		"discord_user_id": "222333444555666777",
	}, adminCookies, "")
	if updRec.Code != http.StatusOK {
		t.Fatalf("admin set discord_user_id = %d: %s", updRec.Code, updRec.Body.String())
	}

	// Duplicate assignment to second user must return 409.
	if dup := doReq(t, h, http.MethodPut, fmt.Sprintf("/api/v1/users/%d", u2.ID), map[string]any{
		"character_name":  "Alphinaud Leveilleur",
		"role":            "member",
		"is_active":       true,
		"discord_user_id": "222333444555666777",
	}, adminCookies, ""); dup.Code != http.StatusConflict {
		t.Fatalf("expected 409 conflict on duplicate admin discord_user_id edit, got %d: %s", dup.Code, dup.Body.String())
	}

	// Direct transaction from Discord bot with created_by honors bound actor name.
	txRec := doReq(t, h, http.MethodPost, "/api/v1/transactions", map[string]any{
		"kind":       "income",
		"category":   "Submarine / Workshop",
		"amount_gil": 420000,
		"created_by": "Krile Baldesion",
	}, nil, botKey)
	if txRec.Code != http.StatusCreated {
		t.Fatalf("discord tx create = %d: %s", txRec.Code, txRec.Body.String())
	}
	txCreated := mustDecodeJSON[domain.Transaction](t, txRec.Body.Bytes())
	if txCreated.CreatedBy != "Krile Baldesion" || txCreated.Source != "discord" {
		t.Fatalf("unexpected discord tx attribution: %+v", txCreated)
	}

	// Disabled user cannot submit entries from Discord.
	if deact := doReq(t, h, http.MethodPut, fmt.Sprintf("/api/v1/users/%d", u1.ID), map[string]any{
		"character_name": "Krile Baldesion",
		"role":           "officer",
		"is_active":      false,
	}, adminCookies, ""); deact.Code != http.StatusOK {
		t.Fatalf("deactivate user = %d: %s", deact.Code, deact.Body.String())
	}
	if subFail := doReq(t, h, http.MethodPost, "/api/v1/discord/submissions", map[string]any{
		"discord_user_id": "222333444555666777",
		"kind":            "deposit",
		"amount_gil":      50000,
	}, nil, botKey); subFail.Code != http.StatusForbidden {
		t.Fatalf("disabled user discord submit = %d, want 403", subFail.Code)
	}

	// Re-enable user, disable enable_submissions globally -> 403.
	_ = doReq(t, h, http.MethodPut, fmt.Sprintf("/api/v1/users/%d", u1.ID), map[string]any{
		"character_name": "Krile Baldesion",
		"role":           "officer",
		"is_active":      true,
	}, adminCookies, "")
	_ = doReq(t, h, http.MethodPut, "/api/v1/settings", map[string]any{
		"enable_submissions": false,
	}, adminCookies, "")
	if disSubm := doReq(t, h, http.MethodPost, "/api/v1/discord/submissions", map[string]any{
		"discord_user_id": "222333444555666777",
		"kind":            "deposit",
		"amount_gil":      50000,
	}, nil, botKey); disSubm.Code != http.StatusForbidden {
		t.Fatalf("disabled submissions module discord submit = %d, want 403", disSubm.Code)
	}

	// Admin can unlink user's Discord ID via empty string.
	clearRec := doReq(t, h, http.MethodPut, fmt.Sprintf("/api/v1/users/%d", u1.ID), map[string]any{
		"character_name":  "Krile Baldesion",
		"role":            "officer",
		"is_active":       true,
		"discord_user_id": "",
	}, adminCookies, "")
	if clearRec.Code != http.StatusOK {
		t.Fatalf("clear discord id = %d: %s", clearRec.Code, clearRec.Body.String())
	}
	cleared := mustDecodeJSON[domain.User](t, clearRec.Body.Bytes())
	if cleared.DiscordUserID != "" {
		t.Fatalf("expected cleared discord_user_id, got %q", cleared.DiscordUserID)
	}
}
