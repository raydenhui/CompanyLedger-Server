package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/raydenhui/CompanyLedger-Server/internal/config"
	"github.com/raydenhui/CompanyLedger-Server/internal/db"
	"github.com/raydenhui/CompanyLedger-Server/internal/domain"
	"github.com/raydenhui/CompanyLedger-Server/internal/webhook"
	"github.com/raydenhui/CompanyLedger-Server/web"
)

func newTestServer(t *testing.T) (*Server, *db.Store) {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "test.db")
	store, err := db.Open(dbPath)
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	cfg := config.Config{FCName: "Seventh Dawn", Version: "0.1.0-test"}
	srv := New(cfg, store, webhook.NewDispatcher(), "unit-test-session-secret")
	srv.nowFn = func() time.Time {
		return time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)
	}
	return srv, store
}

func doReq(t *testing.T, h http.Handler, method, path string, body any, cookies []*http.Cookie, bearer string) *httptest.ResponseRecorder {
	t.Helper()
	var reader *bytes.Reader
	if body != nil {
		switch v := body.(type) {
		case string:
			reader = bytes.NewReader([]byte(v))
		default:
			b, err := json.Marshal(v)
			if err != nil {
				t.Fatalf("marshal body: %v", err)
			}
			reader = bytes.NewReader(b)
		}
	} else {
		reader = bytes.NewReader(nil)
	}
	req := httptest.NewRequest(method, path, reader)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for _, c := range cookies {
		req.AddCookie(c)
	}
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestFailClosedAuthSetupAndEndToEndFlow(t *testing.T) {
	srv, _ := newTestServer(t)
	h := srv.Handler()

	// 1. Health & embedded Web UI serve cleanly
	if r := doReq(t, h, http.MethodGet, "/api/v1/health", nil, nil, ""); r.Code != http.StatusOK {
		t.Fatalf("/health status = %d", r.Code)
	}
	for _, asset := range []string{"/", "/styles.css", "/i18n.js", "/app.js", "/charts.js"} {
		if r := doReq(t, h, http.MethodGet, asset, nil, nil, ""); r.Code != http.StatusOK {
			t.Fatalf("asset %s status = %d", asset, r.Code)
		}
	}

	// 2. Protected routes reject unauthenticated requests
	if r := doReq(t, h, http.MethodGet, "/api/v1/overview", nil, nil, ""); r.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated /overview status = %d, want 401", r.Code)
	}
	if r := doReq(t, h, http.MethodPost, "/api/v1/audits", map[string]any{"actual_gil": 100}, nil, ""); r.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated /audits POST status = %d, want 401", r.Code)
	}

	// 3. Initial setup succeeds once and sets session cookie; second setup returns 409
	setupRes := doReq(t, h, http.MethodPost, "/api/v1/auth/setup", map[string]string{
		"fc_name":  "Seventh Dawn",
		"world":    "Balmung",
		"password": "test-password-123",
	}, nil, "")
	if setupRes.Code != http.StatusCreated {
		t.Fatalf("setup status = %d, body=%s", setupRes.Code, setupRes.Body.String())
	}
	cookies := setupRes.Result().Cookies()
	if len(cookies) == 0 {
		t.Fatalf("expected session cookie on setup")
	}

	setupAgain := doReq(t, h, http.MethodPost, "/api/v1/auth/setup", map[string]string{
		"password": "another-password-123",
	}, nil, "")
	if setupAgain.Code != http.StatusConflict {
		t.Fatalf("second setup status = %d, want 409", setupAgain.Code)
	}

	// 4. Create scoped API keys (plugin_sync, discord_bot, readonly)
	createKey := func(label, scope string) string {
		r := doReq(t, h, http.MethodPost, "/api/v1/api-keys", map[string]string{
			"label": label,
			"scope": scope,
		}, cookies, "")
		if r.Code != http.StatusCreated {
			t.Fatalf("create key %s status = %d body=%s", scope, r.Code, r.Body.String())
		}
		var out struct {
			PlaintextKey string `json:"plaintext_key"`
		}
		_ = json.Unmarshal(r.Body.Bytes(), &out)
		if !strings.HasPrefix(out.PlaintextKey, "cl_") {
			t.Fatalf("unexpected key prefix: %s", out.PlaintextKey)
		}
		return out.PlaintextKey
	}
	pluginKey := createKey("Dalamud PC", domain.ScopePluginSync)
	botKey := createKey("Redbot", domain.ScopeDiscordBot)
	readKey := createKey("Viewer", domain.ScopeReadOnly)

	// 5. Scope enforcement: readonly cannot write; discord_bot cannot sync submarines; API keys cannot create keys
	if r := doReq(t, h, http.MethodPost, "/api/v1/transactions", map[string]any{"kind": "deposit", "member_name": "Test", "amount_gil": 100}, nil, readKey); r.Code != http.StatusForbidden {
		t.Fatalf("readonly POST tx status = %d, want 403", r.Code)
	}
	if r := doReq(t, h, http.MethodPut, "/api/v1/submarines/sync", map[string]any{"fleet": []any{}}, nil, botKey); r.Code != http.StatusForbidden {
		t.Fatalf("discord_bot PUT submarines/sync status = %d, want 403", r.Code)
	}
	if r := doReq(t, h, http.MethodGet, "/api/v1/api-keys", nil, nil, pluginKey); r.Code != http.StatusForbidden {
		t.Fatalf("plugin_sync GET /api-keys status = %d, want 403", r.Code)
	}

	// 6. Log deposit + expense via botKey, then audit via pluginKey (matched & variance)
	if r := doReq(t, h, http.MethodPost, "/api/v1/transactions", map[string]any{
		"kind": "deposit", "member_name": "Tataru Taru", "amount_gil": 10_000_000, "tx_date": "2026-12-01", "details": "Seed",
	}, nil, botKey); r.Code != http.StatusCreated {
		t.Fatalf("bot deposit status = %d body=%s", r.Code, r.Body.String())
	}
	if r := doReq(t, h, http.MethodPost, "/api/v1/transactions", map[string]any{
		"kind": "expense", "category": "sub", "amount_gil": 2_000_000, "tx_date": "2026-12-02", "details": "Parts",
	}, nil, pluginKey); r.Code != http.StatusCreated {
		t.Fatalf("plugin expense status = %d body=%s", r.Code, r.Body.String())
	}

	auditRes := doReq(t, h, http.MethodPost, "/api/v1/audits", map[string]any{
		"actual_gil": 8_000_000, "audited_by": "Tataru Taru", "notes": "Exact check",
	}, nil, pluginKey)
	if auditRes.Code != http.StatusCreated {
		t.Fatalf("audit status = %d body=%s", auditRes.Code, auditRes.Body.String())
	}
	var audit domain.ChestAudit
	_ = json.Unmarshal(auditRes.Body.Bytes(), &audit)
	if audit.VarianceGil != 0 || audit.Status != "Matched" {
		t.Fatalf("unexpected audit: %+v", audit)
	}

	// 7. Delta dedupe & linking to transaction
	deltaPayload := map[string]any{
		"observed_at": "2026-12-11T10:00:00Z", "previous_gil": 8_000_000, "new_gil": 8_450_000, "delta_gil": 450_000, "observed_by": "Tataru Taru",
	}
	d1 := doReq(t, h, http.MethodPost, "/api/v1/chest/deltas", deltaPayload, nil, pluginKey)
	d2 := doReq(t, h, http.MethodPost, "/api/v1/chest/deltas", deltaPayload, nil, pluginKey)
	if d1.Code != http.StatusCreated || d2.Code != http.StatusOK {
		t.Fatalf("delta dedupe codes: %d, %d", d1.Code, d2.Code)
	}
	var delta domain.GilDelta
	_ = json.Unmarshal(d1.Body.Bytes(), &delta)
	if r := doReq(t, h, http.MethodPost, "/api/v1/transactions", map[string]any{
		"kind": "income", "category": "sub", "amount_gil": 450_000, "tx_date": "2026-12-11", "details": "Salvage", "delta_id": delta.ID,
	}, cookies, ""); r.Code != http.StatusCreated {
		t.Fatalf("linked tx status = %d", r.Code)
	}

	// 8. Submarine sync + voyage deduplication
	syncPayload := map[string]any{
		"captured_by": "Tataru Taru",
		"fleet": []map[string]any{
			{
				"slot_index": 1, "name": "Nebula", "rank": 120, "build_code": "W+S+C+C+", "route_code": "JORZ",
				"return_time_unix": 1800000000, "salvaged_accessories_gil": 450000, "total_vendor_gil": 452000,
				"last_loot": []map[string]any{
					{"item_id": 22501, "name": "Salvaged Ring", "quantity": 10, "vendor_price_each": 9000, "is_hq": false},
				},
			},
		},
		"stock": map[string]any{
			"chest_mrm": 400, "bag_mrm": 80, "chest_ceruleum": 900, "bag_ceruleum": 99, "fc_credits": 50000,
		},
	}
	s1 := doReq(t, h, http.MethodPut, "/api/v1/submarines/sync", syncPayload, nil, pluginKey)
	s2 := doReq(t, h, http.MethodPut, "/api/v1/submarines/sync", syncPayload, nil, pluginKey)
	if s1.Code != http.StatusOK || s2.Code != http.StatusOK {
		t.Fatalf("sub sync codes: %d, %d", s1.Code, s2.Code)
	}
	var syncResp1, syncResp2 map[string]any
	_ = json.Unmarshal(s1.Body.Bytes(), &syncResp1)
	_ = json.Unmarshal(s2.Body.Bytes(), &syncResp2)
	if syncResp1["new_voyages"] != float64(1) || syncResp2["new_voyages"] != float64(0) {
		t.Fatalf("voyage dedupe failed: first=%v second=%v", syncResp1, syncResp2)
	}
	if syncResp1["stock_snapshot"] != true || syncResp2["stock_snapshot"] != false {
		t.Fatalf("stock snapshot dedupe failed: first=%v second=%v", syncResp1, syncResp2)
	}

	// 9. Overview & export CSV
	ovRes := doReq(t, h, http.MethodGet, "/api/v1/overview", nil, nil, readKey)
	if ovRes.Code != http.StatusOK {
		t.Fatalf("overview status = %d", ovRes.Code)
	}
	var ov domain.OverviewResponse
	_ = json.Unmarshal(ovRes.Body.Bytes(), &ov)
	if ov.ChestBalanceGil != 8_450_000 || !ov.ReconciliationOK {
		t.Fatalf("overview mismatch: %+v", ov)
	}

	expRes := doReq(t, h, http.MethodGet, "/api/v1/export/transactions.csv", nil, nil, readKey)
	if expRes.Code != http.StatusOK || !strings.Contains(expRes.Body.String(), "Salvage") {
		t.Fatalf("csv export unexpected: code=%d", expRes.Code)
	}

	// 10. Webhook masking
	whRes := doReq(t, h, http.MethodPost, "/api/v1/webhooks", map[string]any{
		"name": "Test Hook", "url": "https://discord.com/api/webhooks/1111/secret-token-9999", "notify_on_audit": true,
	}, cookies, "")
	if whRes.Code != http.StatusCreated || strings.Contains(whRes.Body.String(), "secret-token-9999") {
		t.Fatalf("webhook response leaked secret or failed: %d %s", whRes.Code, whRes.Body.String())
	}
}

func TestStaticAssetCacheBustingHeaders(t *testing.T) {
	srv, _ := newTestServer(t)
	h := srv.Handler()

	hash := web.AssetHash()
	if len(hash) != 12 {
		t.Fatalf("AssetHash length = %d, want 12 (%q)", len(hash), hash)
	}

	root := doReq(t, h, http.MethodGet, "/", nil, nil, "")
	if root.Code != http.StatusOK {
		t.Fatalf("GET / = %d", root.Code)
	}
	if cc := root.Header().Get("Cache-Control"); cc != "no-store" {
		t.Errorf("GET / Cache-Control = %q, want no-store", cc)
	}
	html := root.Body.String()
	for _, ref := range []string{
		`href="/styles.css?v=` + hash + `"`,
		`src="/i18n.js?v=` + hash + `"`,
		`src="/charts.js?v=` + hash + `"`,
		`src="/app.js?v=` + hash + `"`,
	} {
		if !strings.Contains(html, ref) {
			t.Errorf("GET / HTML missing cache-busted reference %s", ref)
		}
	}

	versioned := doReq(t, h, http.MethodGet, "/i18n.js?v="+hash, nil, nil, "")
	if versioned.Code != http.StatusOK {
		t.Fatalf("GET /i18n.js?v=%s = %d", hash, versioned.Code)
	}
	if cc := versioned.Header().Get("Cache-Control"); cc != "public, max-age=31536000, immutable" {
		t.Errorf("versioned asset Cache-Control = %q, want immutable", cc)
	}

	unversioned := doReq(t, h, http.MethodGet, "/i18n.js", nil, nil, "")
	if unversioned.Code != http.StatusOK {
		t.Fatalf("GET /i18n.js = %d", unversioned.Code)
	}
	if cc := unversioned.Header().Get("Cache-Control"); cc != "no-cache, must-revalidate" {
		t.Errorf("unversioned asset Cache-Control = %q, want no-cache, must-revalidate", cc)
	}
}
