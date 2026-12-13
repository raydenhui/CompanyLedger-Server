package httpapi

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/raydenhui/CompanyLedger-Server/internal/db"
	"github.com/raydenhui/CompanyLedger-Server/internal/domain"
)

func setupSecurityServer(t *testing.T) (*Server, *db.Store, http.Handler, []*http.Cookie) {
	t.Helper()
	srv, store := newTestServer(t)
	h := srv.Handler()
	rec := doReq(t, h, http.MethodPost, "/api/v1/auth/setup", map[string]any{
		"fc_name":  "Seventh Dawn",
		"world":    "Balmung",
		"password": "correct-horse-battery",
	}, nil, "")
	if rec.Code != http.StatusCreated {
		t.Fatalf("admin setup status = %d: %s", rec.Code, rec.Body.String())
	}
	return srv, store, h, rec.Result().Cookies()
}

func doCustomReq(
	t *testing.T,
	h http.Handler,
	method, path string,
	body io.Reader,
	cookies []*http.Cookie,
	headers map[string]string,
	remoteAddr string,
) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, body)
	if remoteAddr != "" {
		req.RemoteAddr = remoteAddr
	}
	for _, c := range cookies {
		req.AddCookie(c)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func mustJSONMap(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("unmarshal response (%s): %v", rec.Body.String(), err)
	}
	return out
}

func TestSecurity_AuthBypassAndForgedCookies(t *testing.T) {
	srv, _, h, adminCookies := setupSecurityServer(t)

	// Create player1 via admin and sign in.
	r := doReq(t, h, http.MethodPost, "/api/v1/users", map[string]any{
		"username":       "tataru",
		"password":       "player1-secret-pw",
		"character_name": "Tataru Taru",
		"role":           "member",
	}, adminCookies, "")
	if r.Code != http.StatusCreated {
		t.Fatalf("create user tataru = %d: %s", r.Code, r.Body.String())
	}
	var player1 domain.User
	if err := json.Unmarshal(r.Body.Bytes(), &player1); err != nil {
		t.Fatalf("decode player1: %v", err)
	}

	loginRec := doReq(t, h, http.MethodPost, "/api/v1/auth/login", map[string]any{
		"username": "tataru",
		"password": "player1-secret-pw",
	}, nil, "")
	if loginRec.Code != http.StatusOK {
		t.Fatalf("player1 login = %d: %s", loginRec.Code, loginRec.Body.String())
	}
	playerCookies := loginRec.Result().Cookies()

	// 1. Forged cookie signed with wrong secret must fail.
	forgedTok, err := domain.SignSession("attacker-wrong-secret", domain.SessionClaims{
		Subject:      "admin",
		Username:     "admin",
		Role:         "admin",
		Name:         "Admin",
		TokenVersion: 1,
		Exp:          srv.now().Add(time.Hour).Unix(),
	})
	if err != nil {
		t.Fatalf("sign forged token: %v", err)
	}
	if rec := doReq(t, h, http.MethodGet, "/api/v1/settings", nil, []*http.Cookie{{Name: "cl_session", Value: forgedTok}}, ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("forged cookie status = %d, want 401", rec.Code)
	}

	// 2. Tampered signature/payload must fail.
	rawTok := playerCookies[0].Value
	tampered := "A" + rawTok[1:]
	if rawTok[0] == 'A' {
		tampered = "B" + rawTok[1:]
	}
	if rec := doReq(t, h, http.MethodGet, "/api/v1/overview", nil, []*http.Cookie{{Name: "cl_session", Value: tampered}}, ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("tampered cookie status = %d, want 401", rec.Code)
	}

	// 3. Expired and malformed cookies must fail.
	expiredTok, _ := domain.SignSession(srv.sessionSecret, domain.SessionClaims{
		Subject:      "admin",
		Username:     "admin",
		Role:         "admin",
		Name:         "Admin",
		TokenVersion: 1,
		Exp:          srv.now().Add(-time.Minute).Unix(),
	})
	if rec := doReq(t, h, http.MethodGet, "/api/v1/overview", nil, []*http.Cookie{{Name: "cl_session", Value: expiredTok}}, ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("expired cookie status = %d, want 401", rec.Code)
	}
	if rec := doReq(t, h, http.MethodGet, "/api/v1/overview", nil, []*http.Cookie{{Name: "cl_session", Value: "malformed-cookie"}}, ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("malformed cookie status = %d, want 401", rec.Code)
	}

	// 4. Changing password invalidates old session cookie while new cookie works.
	pwRec := doReq(t, h, http.MethodPost, "/api/v1/auth/password", map[string]any{
		"current_password": "player1-secret-pw",
		"new_password":     "player1-new-secret-pw",
	}, playerCookies, "")
	if pwRec.Code != http.StatusOK {
		t.Fatalf("password change = %d: %s", pwRec.Code, pwRec.Body.String())
	}
	newPlayerCookies := pwRec.Result().Cookies()
	if rec := doReq(t, h, http.MethodGet, "/api/v1/overview", nil, playerCookies, ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("old cookie after password change = %d, want 401", rec.Code)
	}
	if rec := doReq(t, h, http.MethodGet, "/api/v1/overview", nil, newPlayerCookies, ""); rec.Code != http.StatusOK {
		t.Fatalf("new cookie after password change = %d, want 200", rec.Code)
	}

	// 5. Deactivating user immediately invalidates live session and blocks re-login.
	deactRec := doReq(t, h, http.MethodPut, fmt.Sprintf("/api/v1/users/%d", player1.ID), map[string]any{
		"character_name": "Tataru Taru",
		"role":           "member",
		"is_active":      false,
	}, adminCookies, "")
	if deactRec.Code != http.StatusOK {
		t.Fatalf("deactivate user = %d: %s", deactRec.Code, deactRec.Body.String())
	}
	if rec := doReq(t, h, http.MethodGet, "/api/v1/overview", nil, newPlayerCookies, ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("deactivated user cookie status = %d, want 401", rec.Code)
	}
	if rec := doReq(t, h, http.MethodPost, "/api/v1/auth/login", map[string]any{
		"username": "tataru",
		"password": "player1-new-secret-pw",
	}, nil, ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("deactivated user login = %d, want 401", rec.Code)
	}

	// 6. Deleting an active user immediately invalidates their live session.
	r2 := doReq(t, h, http.MethodPost, "/api/v1/users", map[string]any{
		"username":       "urianger",
		"password":       "urianger-secret-pw",
		"character_name": "Urianger Augurelt",
		"role":           "member",
	}, adminCookies, "")
	if r2.Code != http.StatusCreated {
		t.Fatalf("create urianger = %d", r2.Code)
	}
	var player2 domain.User
	_ = json.Unmarshal(r2.Body.Bytes(), &player2)
	p2Login := doReq(t, h, http.MethodPost, "/api/v1/auth/login", map[string]any{
		"username": "urianger",
		"password": "urianger-secret-pw",
	}, nil, "")
	p2Cookies := p2Login.Result().Cookies()
	if rec := doReq(t, h, http.MethodGet, "/api/v1/overview", nil, p2Cookies, ""); rec.Code != http.StatusOK {
		t.Fatalf("urianger overview before delete = %d", rec.Code)
	}
	if rec := doReq(t, h, http.MethodDelete, fmt.Sprintf("/api/v1/users/%d", player2.ID), nil, adminCookies, ""); rec.Code != http.StatusOK {
		t.Fatalf("delete urianger = %d", rec.Code)
	}
	if rec := doReq(t, h, http.MethodGet, "/api/v1/overview", nil, p2Cookies, ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("deleted user cookie status = %d, want 401", rec.Code)
	}

	// 7. Revoked API key returns 401.
	kRec := doReq(t, h, http.MethodPost, "/api/v1/api-keys", map[string]any{
		"label": "Test ReadOnly",
		"scope": domain.ScopeReadOnly,
	}, adminCookies, "")
	if kRec.Code != http.StatusCreated {
		t.Fatalf("create key = %d", kRec.Code)
	}
	var kResp struct {
		APIKey    domain.APIKeyRecord `json:"api_key"`
		Plaintext string              `json:"plaintext_key"`
	}
	_ = json.Unmarshal(kRec.Body.Bytes(), &kResp)
	if rec := doReq(t, h, http.MethodGet, "/api/v1/overview", nil, nil, kResp.Plaintext); rec.Code != http.StatusOK {
		t.Fatalf("valid api key = %d", rec.Code)
	}
	if rec := doReq(t, h, http.MethodDelete, fmt.Sprintf("/api/v1/api-keys/%d", kResp.APIKey.ID), nil, adminCookies, ""); rec.Code != http.StatusOK {
		t.Fatalf("revoke api key = %d", rec.Code)
	}
	if rec := doReq(t, h, http.MethodGet, "/api/v1/overview", nil, nil, kResp.Plaintext); rec.Code != http.StatusUnauthorized {
		t.Fatalf("revoked api key = %d, want 401", rec.Code)
	}

	// 8. Unknown username vs wrong password yields identical 401 message (no enumeration leak).
	unknownResp := doReq(t, h, http.MethodPost, "/api/v1/auth/login", map[string]any{
		"username": "nobody_exists_here",
		"password": "some-password-123",
	}, nil, "")
	wrongPwResp := doReq(t, h, http.MethodPost, "/api/v1/auth/login", map[string]any{
		"username": "admin",
		"password": "wrong-password-123",
	}, nil, "")
	if unknownResp.Code != http.StatusUnauthorized || wrongPwResp.Code != http.StatusUnauthorized {
		t.Fatalf("expected both unknown (%d) and wrongPw (%d) to be 401", unknownResp.Code, wrongPwResp.Code)
	}
	if unknownResp.Body.String() != wrongPwResp.Body.String() {
		t.Fatalf("auth error bodies differ: unknown=%q wrongPw=%q", unknownResp.Body.String(), wrongPwResp.Body.String())
	}
}

func TestSecurity_RBACAndPrivilegeEscalation(t *testing.T) {
	srv, _, h, adminCookies := setupSecurityServer(t)

	// Enable registration invite code.
	invRec := doReq(t, h, http.MethodPost, "/api/v1/invite-code/rotate", nil, adminCookies, "")
	if invRec.Code != http.StatusOK {
		t.Fatalf("rotate invite code = %d", invRec.Code)
	}
	invCode := mustJSONMap(t, invRec)["invite_code"].(string)

	// Self-registration attempt injecting "role": "admin" must still assign "member".
	regRec := doReq(t, h, http.MethodPost, "/api/v1/auth/register", map[string]any{
		"invite_code":    invCode,
		"username":       "krile",
		"password":       "krile-secret-pw",
		"character_name": "Krile Baldesion",
		"role":           "admin",
	}, nil, "")
	if regRec.Code != http.StatusCreated {
		t.Fatalf("register krile = %d: %s", regRec.Code, regRec.Body.String())
	}
	memberCookies := regRec.Result().Cookies()

	meRec := doReq(t, h, http.MethodGet, "/api/v1/auth/me", nil, memberCookies, "")
	me := mustJSONMap(t, meRec)
	if me["role"] != "member" {
		t.Fatalf("self-registered role = %v, want member", me["role"])
	}

	// Member can read dashboards, export CSV, update own username/character, and change own password.
	for _, getPath := range []string{
		"/api/v1/overview",
		"/api/v1/transactions",
		"/api/v1/members",
		"/api/v1/audits",
		"/api/v1/submarines",
		"/api/v1/export/transactions.csv",
	} {
		if r := doReq(t, h, http.MethodGet, getPath, nil, memberCookies, ""); r.Code != http.StatusOK {
			t.Fatalf("member GET %s = %d", getPath, r.Code)
		}
	}
	if r := doReq(t, h, http.MethodPut, "/api/v1/auth/profile", map[string]any{
		"username":       "krile_b",
		"character_name": "Krile Mayer",
	}, memberCookies, ""); r.Code != http.StatusOK {
		t.Fatalf("member profile update = %d: %s", r.Code, r.Body.String())
	} else {
		memberCookies = r.Result().Cookies()
	}

	// Member must get 403 Forbidden on all writer & admin routes.
	memberForbidden := []struct {
		method string
		path   string
		body   any
	}{
		{http.MethodPost, "/api/v1/transactions", map[string]any{"kind": "expense", "scope": "operating", "category": "Housing", "amount_gil": 100}},
		{http.MethodDelete, "/api/v1/transactions/1", nil},
		{http.MethodPost, "/api/v1/members", map[string]any{"character_name": "Test Member", "role": "member"}},
		{http.MethodPost, "/api/v1/audits", map[string]any{"actual_gil": 1000}},
		{http.MethodPost, "/api/v1/chest/deltas", map[string]any{"previous_gil": 0, "new_gil": 100, "delta_gil": 100}},
		{http.MethodPut, "/api/v1/submarines/sync", map[string]any{"fleet": []any{}}},
		{http.MethodGet, "/api/v1/settings", nil},
		{http.MethodPut, "/api/v1/settings", map[string]any{"fc_name": "Pwned"}},
		{http.MethodGet, "/api/v1/users", nil},
		{http.MethodPost, "/api/v1/users", map[string]any{"username": "hacker", "password": "password123", "role": "admin"}},
		{http.MethodGet, "/api/v1/invite-code", nil},
		{http.MethodPost, "/api/v1/invite-code/rotate", nil},
		{http.MethodDelete, "/api/v1/invite-code", nil},
		{http.MethodGet, "/api/v1/api-keys", nil},
		{http.MethodPost, "/api/v1/api-keys", map[string]any{"label": "x", "scope": "plugin_sync"}},
		{http.MethodGet, "/api/v1/webhooks", nil},
		{http.MethodPost, "/api/v1/webhooks", map[string]any{"name": "x", "url": "https://discord.com/api/webhooks/1/abc"}},
		{http.MethodPost, "/api/v1/import/csv", map[string]any{"csv": ""}},
	}
	for _, tc := range memberForbidden {
		if r := doReq(t, h, tc.method, tc.path, tc.body, memberCookies, ""); r.Code != http.StatusForbidden {
			t.Errorf("member %s %s = %d, want 403", tc.method, tc.path, r.Code)
		}
	}

	// Create officer account + admin roster member to test officer boundaries.
	offRec := doReq(t, h, http.MethodPost, "/api/v1/users", map[string]any{
		"username":       "alphinaud",
		"password":       "officer-secret-pw",
		"character_name": "Alphinaud Leveilleur",
		"role":           "officer",
	}, adminCookies, "")
	if offRec.Code != http.StatusCreated {
		t.Fatalf("create officer = %d: %s", offRec.Code, offRec.Body.String())
	}
	offLogin := doReq(t, h, http.MethodPost, "/api/v1/auth/login", map[string]any{
		"username": "alphinaud",
		"password": "officer-secret-pw",
	}, nil, "")
	officerCookies := offLogin.Result().Cookies()

	admMemRec := doReq(t, h, http.MethodPost, "/api/v1/members", map[string]any{
		"character_name": "High Admin",
		"role":           "admin",
		"is_active":      true,
	}, adminCookies, "")
	if admMemRec.Code != http.StatusOK {
		t.Fatalf("create admin member = %d", admMemRec.Code)
	}
	var admMem domain.Member
	_ = json.Unmarshal(admMemRec.Body.Bytes(), &admMem)

	// Officer can write ledger entries, audits, and non-admin members.
	if r := doReq(t, h, http.MethodPost, "/api/v1/transactions", map[string]any{
		"kind": "income", "scope": "operating", "category": "Others", "amount_gil": 5000,
	}, officerCookies, ""); r.Code != http.StatusCreated {
		t.Fatalf("officer create tx = %d: %s", r.Code, r.Body.String())
	}
	if r := doReq(t, h, http.MethodPost, "/api/v1/members", map[string]any{
		"character_name": "Alisaie Leveilleur", "role": "member",
	}, officerCookies, ""); r.Code != http.StatusOK {
		t.Fatalf("officer upsert member = %d", r.Code)
	}

	// Officer cannot hit admin routes or escalate/modify/delete an admin member.
	for _, tc := range []struct {
		method string
		path   string
		body   any
	}{
		{http.MethodGet, "/api/v1/settings", nil},
		{http.MethodPut, "/api/v1/settings", map[string]any{"fc_name": "X"}},
		{http.MethodGet, "/api/v1/users", nil},
		{http.MethodPost, "/api/v1/users", map[string]any{"username": "u2", "password": "password123", "role": "member"}},
		{http.MethodGet, "/api/v1/invite-code", nil},
		{http.MethodGet, "/api/v1/api-keys", nil},
		{http.MethodGet, "/api/v1/webhooks", nil},
		{http.MethodPost, "/api/v1/import/csv", map[string]any{"csv": ""}},
		{http.MethodPost, "/api/v1/members", map[string]any{"character_name": "Rogue Admin", "role": "admin"}},
		{http.MethodPost, "/api/v1/members", map[string]any{"character_name": "High Admin", "role": "member", "is_active": false}},
		{http.MethodDelete, fmt.Sprintf("/api/v1/members/%d", admMem.ID), nil},
	} {
		if r := doReq(t, h, tc.method, tc.path, tc.body, officerCookies, ""); r.Code != http.StatusForbidden {
			t.Errorf("officer %s %s = %d, want 403", tc.method, tc.path, r.Code)
		}
	}

	// Admin user cannot deactivate or delete their own account.
	adm2Rec := doReq(t, h, http.MethodPost, "/api/v1/users", map[string]any{
		"username":       "second_admin",
		"password":       "second-admin-pw",
		"character_name": "Thancred Waters",
		"role":           "admin",
	}, adminCookies, "")
	if adm2Rec.Code != http.StatusCreated {
		t.Fatalf("create second_admin = %d", adm2Rec.Code)
	}
	var adm2 domain.User
	_ = json.Unmarshal(adm2Rec.Body.Bytes(), &adm2)
	adm2Login := doReq(t, h, http.MethodPost, "/api/v1/auth/login", map[string]any{
		"username": "second_admin",
		"password": "second-admin-pw",
	}, nil, "")
	adm2Cookies := adm2Login.Result().Cookies()
	if r := doReq(t, h, http.MethodPut, fmt.Sprintf("/api/v1/users/%d", adm2.ID), map[string]any{
		"character_name": "Thancred Waters", "role": "admin", "is_active": false,
	}, adm2Cookies, ""); r.Code != http.StatusBadRequest {
		t.Fatalf("self-deactivate = %d, want 400", r.Code)
	}
	if r := doReq(t, h, http.MethodDelete, fmt.Sprintf("/api/v1/users/%d", adm2.ID), nil, adm2Cookies, ""); r.Code != http.StatusBadRequest {
		t.Fatalf("self-delete = %d, want 400", r.Code)
	}

	// API key scope enforcement: readonly vs discord_bot vs plugin_sync.
	_, roKey, _ := srv.store.CreateAPIKey("RO", domain.ScopeReadOnly, srv.now())
	_, botKey, _ := srv.store.CreateAPIKey("Bot", domain.ScopeDiscordBot, srv.now())
	_, plgKey, _ := srv.store.CreateAPIKey("Plugin", domain.ScopePluginSync, srv.now())

	if r := doReq(t, h, http.MethodPost, "/api/v1/transactions", map[string]any{
		"kind": "income", "scope": "operating", "category": "Others", "amount_gil": 100,
	}, nil, roKey); r.Code != http.StatusForbidden {
		t.Errorf("readonly key POST tx = %d, want 403", r.Code)
	}
	if r := doReq(t, h, http.MethodPost, "/api/v1/transactions", map[string]any{
		"kind": "income", "scope": "operating", "category": "Others", "amount_gil": 100,
	}, nil, botKey); r.Code != http.StatusCreated {
		t.Errorf("discord_bot key POST tx = %d, want 201", r.Code)
	}
	if r := doReq(t, h, http.MethodPut, "/api/v1/submarines/sync", map[string]any{
		"fleet": []any{},
	}, nil, botKey); r.Code != http.StatusForbidden {
		t.Errorf("discord_bot key PUT submarines/sync = %d, want 403", r.Code)
	}
	if r := doReq(t, h, http.MethodPut, "/api/v1/submarines/sync", map[string]any{
		"fleet": []any{},
	}, nil, plgKey); r.Code != http.StatusOK {
		t.Errorf("plugin_sync key PUT submarines/sync = %d, want 200", r.Code)
	}
	if r := doReq(t, h, http.MethodGet, "/api/v1/settings", nil, nil, plgKey); r.Code != http.StatusForbidden {
		t.Errorf("plugin_sync key GET settings = %d, want 403", r.Code)
	}
}

func TestSecurity_RegistrationGateAndBruteForceRateLimit(t *testing.T) {
	_, _, h, adminCookies := setupSecurityServer(t)

	// Registration disabled initially -> 403.
	if r := doReq(t, h, http.MethodPost, "/api/v1/auth/register", map[string]any{
		"invite_code":    "CL-AAAA-BBBB-CCCC",
		"username":       "estinien",
		"password":       "estinien-secret-pw",
		"character_name": "Estinien Wyrmblood",
	}, nil, ""); r.Code != http.StatusForbidden {
		t.Fatalf("register when disabled = %d, want 403", r.Code)
	}

	// Admin enables invite code; wrong code -> 403; right code -> 201.
	rotRec := doReq(t, h, http.MethodPost, "/api/v1/invite-code/rotate", nil, adminCookies, "")
	validCode := mustJSONMap(t, rotRec)["invite_code"].(string)

	if r := doReq(t, h, http.MethodPost, "/api/v1/auth/register", map[string]any{
		"invite_code":    "CL-WRONG-CODE-1234",
		"username":       "estinien",
		"password":       "estinien-secret-pw",
		"character_name": "Estinien Wyrmblood",
	}, nil, ""); r.Code != http.StatusForbidden {
		t.Fatalf("wrong invite code = %d, want 403", r.Code)
	}
	if r := doReq(t, h, http.MethodPost, "/api/v1/auth/register", map[string]any{
		"invite_code":    validCode,
		"username":       "estinien",
		"password":       "estinien-secret-pw",
		"character_name": "Estinien Wyrmblood",
	}, nil, ""); r.Code != http.StatusCreated {
		t.Fatalf("valid invite code = %d: %s", r.Code, r.Body.String())
	}

	// Disable invite code -> previously valid code rejected.
	if r := doReq(t, h, http.MethodDelete, "/api/v1/invite-code", nil, adminCookies, ""); r.Code != http.StatusOK {
		t.Fatalf("disable invite = %d", r.Code)
	}
	if r := doReq(t, h, http.MethodPost, "/api/v1/auth/register", map[string]any{
		"invite_code":    validCode,
		"username":       "yshtola",
		"password":       "yshtola-secret-pw",
		"character_name": "Yshtola Rhul",
	}, nil, ""); r.Code != http.StatusForbidden {
		t.Fatalf("register after disable = %d, want 403", r.Code)
	}

	// Non-private RemoteAddr cannot spoof X-Forwarded-For to bypass 10/min rate limit.
	for i := 0; i < 11; i++ {
		body := strings.NewReader(`{"username":"admin","password":"bad-password"}`)
		rec := doCustomReq(t, h, http.MethodPost, "/api/v1/auth/login", body, nil, map[string]string{
			"Content-Type":    "application/json",
			"X-Forwarded-For": fmt.Sprintf("198.51.100.%d", i+1),
		}, "203.0.113.5:51234")
		if i < 10 {
			if rec.Code != http.StatusUnauthorized {
				t.Fatalf("direct attempt %d = %d, want 401", i+1, rec.Code)
			}
		} else {
			if rec.Code != http.StatusTooManyRequests {
				t.Fatalf("11th direct attempt = %d, want 429 (spoofed XFF bypassed limiter!)", rec.Code)
			}
			if rec.Header().Get("Retry-After") == "" {
				t.Fatal("missing Retry-After header on 429 response")
			}
		}
	}

	// Trusted proxy RemoteAddr honors CF-Connecting-IP per distinct visitor.
	for i := 0; i < 11; i++ {
		body := strings.NewReader(`{"username":"admin","password":"bad-password"}`)
		rec := doCustomReq(t, h, http.MethodPost, "/api/v1/auth/login", body, nil, map[string]string{
			"Content-Type":     "application/json",
			"CF-Connecting-IP": "198.51.100.50",
		}, "127.0.0.1:41234")
		if i < 10 && rec.Code != http.StatusUnauthorized {
			t.Fatalf("proxied clientA attempt %d = %d", i+1, rec.Code)
		}
		if i == 10 && rec.Code != http.StatusTooManyRequests {
			t.Fatalf("proxied clientA 11th attempt = %d, want 429", rec.Code)
		}
	}
	otherVisitor := doCustomReq(t, h, http.MethodPost, "/api/v1/auth/login",
		strings.NewReader(`{"username":"admin","password":"bad-password"}`), nil,
		map[string]string{"Content-Type": "application/json", "CF-Connecting-IP": "198.51.100.51"},
		"127.0.0.1:41235")
	if otherVisitor.Code != http.StatusUnauthorized {
		t.Fatalf("separate proxied visitor = %d, want 401 (isolated rate bucket)", otherVisitor.Code)
	}
}

func TestSecurity_CSRFAndSecurityHeaders(t *testing.T) {
	srv, _, h, adminCookies := setupSecurityServer(t)

	// 1. Security headers + Cache-Control on /api/ and HTML root.
	hRec := doCustomReq(t, h, http.MethodGet, "/api/v1/health", nil, nil, nil, "")
	for hdr, substr := range map[string]string{
		"Content-Security-Policy":    "default-src 'self'",
		"X-Content-Type-Options":     "nosniff",
		"X-Frame-Options":            "DENY",
		"Referrer-Policy":            "same-origin",
		"Cross-Origin-Opener-Policy": "same-origin",
		"Cache-Control":              "no-store",
	} {
		got := hRec.Header().Get(hdr)
		if !strings.Contains(got, substr) {
			t.Errorf("header %s = %q, want substring %q", hdr, got, substr)
		}
	}

	// 2. BREACH check: secret-bearing endpoints must skip gzip even when Accept-Encoding: gzip is set.
	for _, path := range []string{"/api/v1/auth/me", "/api/v1/api-keys", "/api/v1/invite-code"} {
		rec := doCustomReq(t, h, http.MethodGet, path, nil, adminCookies, map[string]string{
			"Accept-Encoding": "gzip",
		}, "")
		if rec.Code != http.StatusOK {
			t.Fatalf("%s status = %d", path, rec.Code)
		}
		if enc := rec.Header().Get("Content-Encoding"); enc == "gzip" {
			t.Errorf("%s returned Content-Encoding: gzip, want excluded for BREACH safety", path)
		}
	}
	ovRec := doCustomReq(t, h, http.MethodGet, "/api/v1/overview", nil, adminCookies, map[string]string{
		"Accept-Encoding": "gzip",
	}, "")
	if ovRec.Header().Get("Content-Encoding") != "gzip" {
		t.Errorf("/api/v1/overview Content-Encoding = %q, want gzip", ovRec.Header().Get("Content-Encoding"))
	}

	// 3. CSRF & Content-Type checks on browser session mutations.
	txJSON := `{"kind":"income","scope":"operating","category":"Others","amount_gil":100}`
	if r := doCustomReq(t, h, http.MethodPost, "/api/v1/transactions", strings.NewReader(txJSON), adminCookies, map[string]string{
		"Content-Type":   "application/json",
		"Sec-Fetch-Site": "cross-site",
	}, ""); r.Code != http.StatusForbidden {
		t.Errorf("Sec-Fetch-Site: cross-site = %d, want 403", r.Code)
	}
	if r := doCustomReq(t, h, http.MethodPost, "/api/v1/transactions", strings.NewReader(txJSON), adminCookies, map[string]string{
		"Content-Type": "application/json",
		"Origin":       "https://evil.example",
	}, ""); r.Code != http.StatusForbidden {
		t.Errorf("foreign Origin = %d, want 403", r.Code)
	}
	if r := doCustomReq(t, h, http.MethodPost, "/api/v1/transactions", strings.NewReader(txJSON), adminCookies, map[string]string{
		"Content-Type": "application/json",
		"Referer":      "https://evil.example/form.html",
	}, ""); r.Code != http.StatusForbidden {
		t.Errorf("foreign Referer = %d, want 403", r.Code)
	}
	// Plain HTTP scheme downgrade when proxy reports HTTPS must be rejected.
	downgradeReq := httptest.NewRequest(http.MethodPost, "/api/v1/transactions", strings.NewReader(txJSON))
	downgradeReq.Host = "ledger.example"
	downgradeReq.Header.Set("Content-Type", "application/json")
	downgradeReq.Header.Set("X-Forwarded-Proto", "https")
	downgradeReq.Header.Set("Origin", "http://ledger.example")
	for _, c := range adminCookies {
		downgradeReq.AddCookie(c)
	}
	downgradeRec := httptest.NewRecorder()
	h.ServeHTTP(downgradeRec, downgradeReq)
	if downgradeRec.Code != http.StatusForbidden {
		t.Errorf("scheme-downgrade Origin = %d, want 403", downgradeRec.Code)
	}

	// Missing application/json Content-Type -> 415.
	if r := doCustomReq(t, h, http.MethodPost, "/api/v1/transactions", strings.NewReader(txJSON), adminCookies, map[string]string{
		"Content-Type": "text/plain",
	}, ""); r.Code != http.StatusUnsupportedMediaType {
		t.Errorf("text/plain POST = %d, want 415", r.Code)
	}

	// Valid Bearer API key succeeds without Origin header.
	_, plgKey, _ := srv.store.CreateAPIKey("Plugin", domain.ScopePluginSync, srv.now())
	if r := doCustomReq(t, h, http.MethodPost, "/api/v1/transactions", strings.NewReader(txJSON), nil, map[string]string{
		"Content-Type":  "application/json",
		"Authorization": "Bearer " + plgKey,
	}, ""); r.Code != http.StatusCreated {
		t.Errorf("bearer API key tx = %d, want 201", r.Code)
	}
}

func TestSecurity_Injection_SSRF_CSV_AndPayloadAbuse(t *testing.T) {
	_, _, h, adminCookies := setupSecurityServer(t)

	// 1. SQL injection probes do not bypass auth or damage tables.
	if r := doReq(t, h, http.MethodPost, "/api/v1/auth/login", map[string]any{
		"username": "' OR '1'='1",
		"password": "x",
	}, nil, ""); r.Code != http.StatusUnauthorized {
		t.Fatalf("SQLi login = %d, want 401", r.Code)
	}
	if r := doReq(t, h, http.MethodGet, `/api/v1/transactions?q=";DROP%20TABLE%20transactions;--`, nil, adminCookies, ""); r.Code != http.StatusOK {
		t.Fatalf("SQLi query search = %d", r.Code)
	}
	if r := doReq(t, h, http.MethodPost, "/api/v1/members", map[string]any{
		"character_name": "<script>alert(1)</script>",
		"role":           "member",
	}, adminCookies, ""); r.Code != http.StatusBadRequest {
		t.Fatalf("XSS angle bracket character_name = %d, want 400", r.Code)
	}

	// 2. Webhook SSRF / URL validation rejects unsafe destinations.
	badWebhooks := []string{
		"http://discord.com/api/webhooks/123/abc",
		"https://127.0.0.1/api/webhooks/123/abc",
		"https://169.254.169.254/latest/meta-data/",
		"https://evil.example/api/webhooks/123/abc",
		"https://discord.com:8443/api/webhooks/123/abc",
		"https://discord.com/api/webhooks/123/abc?wait=true",
	}
	for _, u := range badWebhooks {
		if r := doReq(t, h, http.MethodPost, "/api/v1/webhooks", map[string]any{
			"name": "bad",
			"url":  u,
		}, adminCookies, ""); r.Code != http.StatusBadRequest {
			t.Errorf("webhook %q = %d, want 400", u, r.Code)
		}
	}
	if r := doReq(t, h, http.MethodPost, "/api/v1/webhooks", map[string]any{
		"name":         "valid-fc",
		"url":          "https://discord.com/api/webhooks/123456789/validToken_123",
		"notify_on_tx": true,
	}, adminCookies, ""); r.Code != http.StatusCreated {
		t.Fatalf("valid webhook = %d: %s", r.Code, r.Body.String())
	}

	// 3. CSV formula injection payloads must be neutralized on export.
	for _, payload := range []string{"=CMD('calc')", "+1+1", "-2+3", "@SUM(A1)"} {
		if r := doReq(t, h, http.MethodPost, "/api/v1/transactions", map[string]any{
			"kind":       "expense",
			"scope":      "operating",
			"category":   "Others",
			"amount_gil": 100,
			"details":    payload,
		}, adminCookies, ""); r.Code != http.StatusCreated {
			t.Fatalf("create csv payload tx = %d: %s", r.Code, r.Body.String())
		}
	}
	csvRec := doReq(t, h, http.MethodGet, "/api/v1/export/transactions.csv", nil, adminCookies, "")
	if csvRec.Code != http.StatusOK {
		t.Fatalf("export CSV = %d", csvRec.Code)
	}
	csvText := csvRec.Body.String()
	for _, neutralized := range []string{"'=CMD('calc')", "'+1+1", "'-2+3", "'@SUM(A1)"} {
		if !strings.Contains(csvText, neutralized) {
			t.Errorf("exported CSV missing neutralized cell %q:\n%s", neutralized, csvText)
		}
	}

	// 4. Payload size, trailing JSON tokens, and field bounds.
	huge := fmt.Sprintf(`{"username":"admin","password":"%s"}`, strings.Repeat("a", 70<<10))
	if r := doCustomReq(t, h, http.MethodPost, "/api/v1/auth/login", strings.NewReader(huge), nil, map[string]string{
		"Content-Type":     "application/json",
		"CF-Connecting-IP": "198.51.100.99",
	}, "127.0.0.1:41000"); r.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("oversized login body = %d, want 413", r.Code)
	}
	if r := doReq(t, h, http.MethodPost, "/api/v1/audits", `{"actual_gil":100}{"extra":1}`, adminCookies, ""); r.Code != http.StatusBadRequest {
		t.Errorf("trailing JSON = %d, want 400", r.Code)
	}
	tooManySubs := make([]map[string]any, 5)
	for i := range tooManySubs {
		tooManySubs[i] = map[string]any{"slot_index": i + 1, "name": "Sub"}
	}
	if r := doReq(t, h, http.MethodPut, "/api/v1/submarines/sync", map[string]any{"fleet": tooManySubs}, adminCookies, ""); r.Code != http.StatusBadRequest {
		t.Errorf(">4 fleet slots = %d, want 400", r.Code)
	}
	tooManyLoot := make([]map[string]any, 33)
	for i := range tooManyLoot {
		tooManyLoot[i] = map[string]any{"item_id": i + 1, "name": "Salvage", "quantity": 1, "vendor_price_each": 1000}
	}
	if r := doReq(t, h, http.MethodPut, "/api/v1/submarines/sync", map[string]any{
		"fleet": []map[string]any{{"slot_index": 1, "name": "Shark", "last_loot": tooManyLoot}},
	}, adminCookies, ""); r.Code != http.StatusBadRequest {
		t.Errorf(">32 last_loot items = %d, want 400", r.Code)
	}
	if r := doReq(t, h, http.MethodPost, "/api/v1/transactions", map[string]any{
		"kind": "income", "scope": "operating", "category": "Others", "amount_gil": int64(100_000_000_001),
	}, adminCookies, ""); r.Code != http.StatusBadRequest {
		t.Errorf("overflow amount_gil = %d, want 400", r.Code)
	}
	if r := doReq(t, h, http.MethodPost, "/api/v1/users", map[string]any{
		"username": "longpwuser",
		"password": strings.Repeat("x", 73),
		"role":     "member",
	}, adminCookies, ""); r.Code != http.StatusBadRequest {
		t.Errorf(">72 byte password = %d, want 400", r.Code)
	}
}

func TestTimezone_ServerLocalStorageAndSubmarineTimestamps(t *testing.T) {
	srv, store, h, adminCookies := setupSecurityServer(t)

	hkt := time.FixedZone("HKT", 8*3600)
	fixedHKT := time.Date(2026, 12, 11, 20, 15, 0, 0, hkt)
	store.SetLocation(hkt)
	srv.nowFn = func() time.Time { return fixedHKT }

	_, plgKey, err := store.CreateAPIKey("Plugin", domain.ScopePluginSync, fixedHKT)
	if err != nil {
		t.Fatalf("create plugin key: %v", err)
	}

	const expectedReturnUnix int64 = 1797000000
	syncRec := doReq(t, h, http.MethodPut, "/api/v1/submarines/sync", map[string]any{
		"captured_at": "2026-12-11T12:10:00Z", // 20:10:00+08:00 in HKT
		"captured_by": "Tataru Taru",
		"fleet": []map[string]any{
			{
				"slot_index":               1,
				"name":                     "Syldra",
				"rank":                     110,
				"build_code":               "S-S-U-C",
				"route_code":               "OJ",
				"return_time_unix":         expectedReturnUnix,
				"salvaged_accessories_gil": 25000,
				"total_vendor_gil":         40000,
				"last_loot": []map[string]any{
					{"item_id": 22501, "name": "Salvaged Bracelet", "quantity": 1, "vendor_price_each": 25000},
				},
			},
		},
		"stock": map[string]any{
			"chest_mrm": 300,
			"bag_mrm":   50,
		},
	}, nil, plgKey)
	if syncRec.Code != http.StatusOK {
		t.Fatalf("sync submarines = %d: %s", syncRec.Code, syncRec.Body.String())
	}

	if r := doReq(t, h, http.MethodPost, "/api/v1/chest/deltas", map[string]any{
		"observed_at": "2026-12-11T12:12:00Z",
		"previous_gil": 100000,
		"new_gil":      150000,
		"delta_gil":    50000,
	}, nil, plgKey); r.Code != http.StatusCreated {
		t.Fatalf("create delta = %d: %s", r.Code, r.Body.String())
	}

	if r := doReq(t, h, http.MethodPost, "/api/v1/audits", map[string]any{
		"actual_gil": 150000,
		"audited_by": "Tataru Taru",
	}, adminCookies, ""); r.Code != http.StatusCreated {
		t.Fatalf("create audit = %d: %s", r.Code, r.Body.String())
	}

	if r := doReq(t, h, http.MethodPost, "/api/v1/transactions", map[string]any{
		"kind": "income", "scope": "operating", "category": "Others", "amount_gil": 50000,
	}, adminCookies, ""); r.Code != http.StatusCreated {
		t.Fatalf("create tx = %d: %s", r.Code, r.Body.String())
	}

	// Verify /health and /auth/me carry +08:00 server time.
	healthMap := mustJSONMap(t, doReq(t, h, http.MethodGet, "/api/v1/health", nil, nil, ""))
	if !strings.HasSuffix(healthMap["server_time"].(string), "+08:00") {
		t.Errorf("/health server_time = %v, want +08:00 offset", healthMap["server_time"])
	}
	meMap := mustJSONMap(t, doReq(t, h, http.MethodGet, "/api/v1/auth/me", nil, adminCookies, ""))
	if !strings.HasSuffix(meMap["server_time"].(string), "+08:00") || !strings.Contains(meMap["server_tz"].(string), "+08:00") {
		t.Errorf("/auth/me server_time=%v server_tz=%v, want +08:00", meMap["server_time"], meMap["server_tz"])
	}

	// Verify /submarines response converts captured_at to +08:00 while preserving return_time_unix verbatim.
	subRec := doReq(t, h, http.MethodGet, "/api/v1/submarines", nil, adminCookies, "")
	var subResp domain.SubmarinesResponse
	if err := json.Unmarshal(subRec.Body.Bytes(), &subResp); err != nil {
		t.Fatalf("decode submarines response: %v", err)
	}
	if !strings.HasSuffix(subResp.ServerTime, "+08:00") || subResp.ServerTimeUnix != fixedHKT.Unix() {
		t.Errorf("subResp ServerTime=%q unix=%d, want +08:00 & %d", subResp.ServerTime, subResp.ServerTimeUnix, fixedHKT.Unix())
	}
	if len(subResp.Fleet) != 1 || subResp.Fleet[0].ReturnTimeUnix != expectedReturnUnix {
		t.Fatalf("fleet = %+v, want 1 slot with return_time_unix=%d", subResp.Fleet, expectedReturnUnix)
	}
	if subResp.Fleet[0].UpdatedAt != "2026-12-11T20:10:00+08:00" {
		t.Errorf("fleet[0].updated_at = %q, want 2026-12-11T20:10:00+08:00", subResp.Fleet[0].UpdatedAt)
	}
	if subResp.Stock == nil || subResp.Stock.CapturedAt != "2026-12-11T20:10:00+08:00" {
		t.Errorf("stock = %+v, want captured_at 2026-12-11T20:10:00+08:00", subResp.Stock)
	}
	if len(subResp.RecentVoyages) != 1 || subResp.RecentVoyages[0].CompletedAt != "2026-12-11T20:10:00+08:00" {
		t.Errorf("recent_voyages = %+v, want completed_at 2026-12-11T20:10:00+08:00", subResp.RecentVoyages)
	}

	// Verify deltas, audits, and transactions serialize with +08:00 offset.
	deltasMap := mustJSONMap(t, doReq(t, h, http.MethodGet, "/api/v1/chest/deltas", nil, adminCookies, ""))
	firstDelta := deltasMap["items"].([]any)[0].(map[string]any)
	if firstDelta["observed_at"] != "2026-12-11T20:12:00+08:00" {
		t.Errorf("delta observed_at = %v, want 2026-12-11T20:12:00+08:00", firstDelta["observed_at"])
	}

	auditsMap := mustJSONMap(t, doReq(t, h, http.MethodGet, "/api/v1/audits", nil, adminCookies, ""))
	firstAudit := auditsMap["items"].([]any)[0].(map[string]any)
	if !strings.HasSuffix(firstAudit["audited_at"].(string), "+08:00") {
		t.Errorf("audit audited_at = %v, want +08:00", firstAudit["audited_at"])
	}

	txsMap := mustJSONMap(t, doReq(t, h, http.MethodGet, "/api/v1/transactions", nil, adminCookies, ""))
	firstTx := txsMap["items"].([]any)[0].(map[string]any)
	if !strings.HasSuffix(firstTx["created_at"].(string), "+08:00") {
		t.Errorf("tx created_at = %v, want +08:00", firstTx["created_at"])
	}
}

func TestSecurity_RedesignEndpointsRBAC(t *testing.T) {
	srv, _, h, adminCookies := setupSecurityServer(t)
	_ = srv

	// Seed a transaction, submission, and watchlist item
	txRec := doReq(t, h, http.MethodPost, "/api/v1/transactions", map[string]any{
		"kind": "income", "category": "Others", "amount_gil": 1000,
	}, adminCookies, "")
	var tx domain.Transaction
	_ = json.Unmarshal(txRec.Body.Bytes(), &tx)

	// Create two regular member accounts
	for _, u := range []map[string]any{
		{"username": "member_a", "password": "member-a-secret", "character_name": "Member One", "role": "member"},
		{"username": "member_b", "password": "member-b-secret", "character_name": "Member Two", "role": "member"},
	} {
		if r := doReq(t, h, http.MethodPost, "/api/v1/users", u, adminCookies, ""); r.Code != http.StatusCreated {
			t.Fatalf("create user %v = %d", u["username"], r.Code)
		}
	}
	cookiesA := doReq(t, h, http.MethodPost, "/api/v1/auth/login", map[string]any{"username": "member_a", "password": "member-a-secret"}, nil, "").Result().Cookies()
	cookiesB := doReq(t, h, http.MethodPost, "/api/v1/auth/login", map[string]any{"username": "member_b", "password": "member-b-secret"}, nil, "").Result().Cookies()

	subRec := doReq(t, h, http.MethodPost, "/api/v1/submissions", map[string]any{
		"kind": "deposit", "amount_gil": 50000,
	}, cookiesA, "")
	if subRec.Code != http.StatusCreated {
		t.Fatalf("member_a submission = %d", subRec.Code)
	}
	var subm domain.PendingSubmission
	_ = json.Unmarshal(subRec.Body.Bytes(), &subm)

	// Readonly members must be rejected from all officer/admin mutations and cannot delete another member's submission
	for _, tc := range []struct {
		method string
		path   string
		body   any
	}{
		{http.MethodPut, fmt.Sprintf("/api/v1/transactions/%d", tx.ID), map[string]any{"kind": "income", "amount_gil": 9999}},
		{http.MethodPost, fmt.Sprintf("/api/v1/submissions/%d/approve", subm.ID), nil},
		{http.MethodPost, fmt.Sprintf("/api/v1/submissions/%d/reject", subm.ID), map[string]any{"review_note": "nope"}},
		{http.MethodDelete, fmt.Sprintf("/api/v1/submissions/%d", subm.ID), nil},
		{http.MethodPut, "/api/v1/submarines/1", map[string]any{"name": "Hack"}},
		{http.MethodDelete, "/api/v1/submarines/1", nil},
		{http.MethodPost, "/api/v1/submarines/1/voyage", map[string]any{"salvaged_accessories_gil": 100}},
		{http.MethodPost, "/api/v1/stock", map[string]any{"delta_mrm": 10}},
		{http.MethodPost, "/api/v1/resources", map[string]any{"name": "Onion", "quantity": 5}},
		{http.MethodPut, "/api/v1/resources/1", map[string]any{"delta_quantity": 1}},
		{http.MethodDelete, "/api/v1/resources/1", nil},
		{http.MethodPost, "/api/v1/import/local-json", map[string]any{"Transactions": []any{}}},
	} {
		if r := doReq(t, h, tc.method, tc.path, tc.body, cookiesB, ""); r.Code != http.StatusForbidden {
			t.Errorf("member_b %s %s = %d, want 403", tc.method, tc.path, r.Code)
		}
	}

	// Disabling submissions module blocks new member submissions
	_ = doReq(t, h, http.MethodPut, "/api/v1/settings", map[string]any{"enable_submissions": false}, adminCookies, "")
	if r := doReq(t, h, http.MethodPost, "/api/v1/submissions", map[string]any{
		"kind": "deposit", "amount_gil": 50000,
	}, cookiesA, ""); r.Code != http.StatusForbidden {
		t.Fatalf("submission while disabled = %d, want 403", r.Code)
	}
}
