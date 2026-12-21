package httpapi

import (
	"io/fs"
	"net/http"
	"strings"
	"time"

	"github.com/raydenhui/CompanyLedger-Server/internal/config"
	"github.com/raydenhui/CompanyLedger-Server/internal/db"
	"github.com/raydenhui/CompanyLedger-Server/internal/webhook"
	"github.com/raydenhui/CompanyLedger-Server/web"
)

// Server serves the /api/v1 REST endpoints and embedded Web UI.
type Server struct {
	cfg           config.Config
	store         *db.Store
	dispatcher    *webhook.Dispatcher
	sessionSecret string
	staticFS      fs.FS
	assetHash     string
	indexHTML     []byte
	mux           *http.ServeMux
	nowFn         func() time.Time
	authLimiter   *rateLimiter
}

// New creates a configured HTTP handler for CompanyLedger-Server.
func New(cfg config.Config, store *db.Store, dispatcher *webhook.Dispatcher, sessionSecret string) *Server {
	staticFS := web.StaticFS()
	hash := web.AssetHash()
	var indexBytes []byte
	if raw, err := fs.ReadFile(staticFS, "index.html"); err == nil {
		rewritten := strings.NewReplacer(
			`href="/styles.css"`, `href="/styles.css?v=`+hash+`"`,
			`src="/i18n.js"`, `src="/i18n.js?v=`+hash+`"`,
			`src="/charts.js"`, `src="/charts.js?v=`+hash+`"`,
			`src="/app.js"`, `src="/app.js?v=`+hash+`"`,
		).Replace(string(raw))
		indexBytes = []byte(rewritten)
	}

	s := &Server{
		cfg:           cfg,
		store:         store,
		dispatcher:    dispatcher,
		sessionSecret: sessionSecret,
		staticFS:      staticFS,
		assetHash:     hash,
		indexHTML:     indexBytes,
		mux:           http.NewServeMux(),
		nowFn:         time.Now,
		authLimiter:   newRateLimiter(10, time.Minute, 4096),
	}
	s.registerRoutes()
	return s
}

func (s *Server) now() time.Time {
	return s.nowFn()
}

// Handler returns the wrapped root HTTP handler.
func (s *Server) Handler() http.Handler {
	return s.securityMiddleware(s.mux)
}

func (s *Server) registerRoutes() {
	m := s.mux

	// Health & auth
	m.HandleFunc("GET /api/v1/health", s.handleHealth)
	m.HandleFunc("GET /api/v1/auth/me", s.handleAuthMe)
	m.HandleFunc("POST /api/v1/auth/setup", s.handleAuthSetup)
	m.HandleFunc("POST /api/v1/auth/login", s.handleAuthLogin)
	m.HandleFunc("POST /api/v1/auth/register", s.handleAuthRegister)
	m.HandleFunc("POST /api/v1/auth/logout", s.handleAuthLogout)
	m.HandleFunc("PUT /api/v1/auth/profile", s.require(capSessionUser, s.handleUpdateProfile))
	m.HandleFunc("POST /api/v1/auth/password", s.require(capSessionUser, s.handleChangePassword))
	m.HandleFunc("POST /api/v1/auth/discord-link/code", s.require(capSessionUser, s.handleCreateDiscordLinkCode))
	m.HandleFunc("DELETE /api/v1/auth/discord-link", s.require(capSessionUser, s.handleDeleteOwnDiscordLink))
	m.HandleFunc("GET /api/v1/auth/discord/login", s.handleDiscordLogin)
	m.HandleFunc("GET /api/v1/auth/discord/callback", s.handleDiscordCallback)

	// Discord bot profile binding & member attribution endpoints
	m.HandleFunc("POST /api/v1/discord/link/claim", s.require(capDiscordBot, s.handleDiscordClaimLink))
	m.HandleFunc("DELETE /api/v1/discord/links/{discord_user_id}", s.require(capDiscordBot, s.handleDiscordUnlinkByID))
	m.HandleFunc("GET /api/v1/discord/users/{discord_user_id}", s.require(capDiscordBot, s.handleDiscordGetProfile))
	m.HandleFunc("POST /api/v1/discord/submissions", s.require(capDiscordBot, s.handleDiscordCreateSubmission))

	// Admin settings, player accounts, invite code, API keys, webhooks
	m.HandleFunc("GET /api/v1/settings", s.require(capAdminOnly, s.handleGetSettings))
	m.HandleFunc("PUT /api/v1/settings", s.require(capAdminOnly, s.handleUpdateSettings))
	m.HandleFunc("GET /api/v1/users", s.require(capAdminOnly, s.handleListUsers))
	m.HandleFunc("POST /api/v1/users", s.require(capAdminOnly, s.handleCreateUser))
	m.HandleFunc("PUT /api/v1/users/{id}", s.require(capAdminOnly, s.handleUpdateUser))
	m.HandleFunc("DELETE /api/v1/users/{id}", s.require(capAdminOnly, s.handleDeleteUser))
	m.HandleFunc("GET /api/v1/invite-code", s.require(capAdminOnly, s.handleGetInviteCode))
	m.HandleFunc("POST /api/v1/invite-code/rotate", s.require(capAdminOnly, s.handleRotateInviteCode))
	m.HandleFunc("DELETE /api/v1/invite-code", s.require(capAdminOnly, s.handleDisableInviteCode))
	m.HandleFunc("GET /api/v1/api-keys", s.require(capAdminOnly, s.handleListAPIKeys))
	m.HandleFunc("POST /api/v1/api-keys", s.require(capAdminOnly, s.handleCreateAPIKey))
	m.HandleFunc("DELETE /api/v1/api-keys/{id}", s.require(capAdminOnly, s.handleRevokeAPIKey))
	m.HandleFunc("GET /api/v1/webhooks", s.require(capAdminOnly, s.handleListWebhooks))
	m.HandleFunc("POST /api/v1/webhooks", s.require(capAdminOnly, s.handleCreateWebhook))
	m.HandleFunc("DELETE /api/v1/webhooks/{id}", s.require(capAdminOnly, s.handleDeleteWebhook))

	// Overview, members, transactions, personal summary
	m.HandleFunc("GET /api/v1/overview", s.require(capRead, s.handleOverview))
	m.HandleFunc("GET /api/v1/me/summary", s.require(capSessionUser, s.handleMySummary))
	m.HandleFunc("GET /api/v1/members", s.require(capRead, s.handleListMembers))
	m.HandleFunc("POST /api/v1/members", s.require(capOfficerWrite, s.handleUpsertMember))
	m.HandleFunc("DELETE /api/v1/members/{id}", s.require(capOfficerWrite, s.handleDeleteMember))
	m.HandleFunc("GET /api/v1/transactions", s.require(capRead, s.handleListTransactions))
	m.HandleFunc("POST /api/v1/transactions", s.require(capLedgerWrite, s.handleCreateTransaction))
	m.HandleFunc("PUT /api/v1/transactions/{id}", s.require(capOfficerWrite, s.handleUpdateTransaction))
	m.HandleFunc("DELETE /api/v1/transactions/{id}", s.require(capOfficerWrite, s.handleDeleteTransaction))

	// Member submission & officer approval queue
	m.HandleFunc("GET /api/v1/submissions", s.require(capRead, s.handleListSubmissions))
	m.HandleFunc("POST /api/v1/submissions", s.require(capSessionUser, s.handleCreateSubmission))
	m.HandleFunc("POST /api/v1/submissions/{id}/approve", s.require(capLedgerWrite, s.handleApproveSubmission))
	m.HandleFunc("POST /api/v1/submissions/{id}/reject", s.require(capLedgerWrite, s.handleRejectSubmission))
	m.HandleFunc("DELETE /api/v1/submissions/{id}", s.require(capSessionUser, s.handleDeleteSubmission))

	// Audits, Gil deltas, submarines, manual workshop, stock & resources watchlist
	m.HandleFunc("GET /api/v1/audits", s.require(capRead, s.handleListAudits))
	m.HandleFunc("POST /api/v1/audits", s.require(capLedgerWrite, s.handleCreateAudit))
	m.HandleFunc("GET /api/v1/chest/deltas", s.require(capRead, s.handleListDeltas))
	m.HandleFunc("POST /api/v1/chest/deltas", s.require(capTelemetryWrite, s.handleCreateDelta))
	m.HandleFunc("GET /api/v1/submarines", s.require(capRead, s.handleGetSubmarines))
	m.HandleFunc("PUT /api/v1/submarines/sync", s.require(capTelemetryWrite, s.handleSyncSubmarines))
	m.HandleFunc("PUT /api/v1/submarines/{slot}", s.require(capLedgerWrite, s.handleUpsertSubmarineSlot))
	m.HandleFunc("DELETE /api/v1/submarines/{slot}", s.require(capOfficerWrite, s.handleDeleteSubmarineSlot))
	m.HandleFunc("POST /api/v1/submarines/{slot}/voyage", s.require(capLedgerWrite, s.handleManualVoyage))
	m.HandleFunc("POST /api/v1/stock", s.require(capLedgerWrite, s.handleManualStock))
	m.HandleFunc("GET /api/v1/voyages", s.require(capRead, s.handleListVoyages))
	m.HandleFunc("GET /api/v1/resources", s.require(capRead, s.handleListResources))
	m.HandleFunc("POST /api/v1/resources", s.require(capLedgerWrite, s.handleCreateResource))
	m.HandleFunc("PUT /api/v1/resources/{id}", s.require(capLedgerWrite, s.handleUpdateResource))
	m.HandleFunc("DELETE /api/v1/resources/{id}", s.require(capOfficerWrite, s.handleDeleteResource))

	// Free Company workspaces, categories & budget funds
	m.HandleFunc("GET /api/v1/fcs", s.handleListFCs)
	m.HandleFunc("POST /api/v1/fcs", s.require(capAdminOnly, s.handleCreateFC))
	m.HandleFunc("DELETE /api/v1/fcs/{id}", s.require(capAdminOnly, s.handleDeleteFC))
	m.HandleFunc("GET /api/v1/categories", s.require(capRead, s.handleListCategories))
	m.HandleFunc("POST /api/v1/categories", s.require(capAdminOnly, s.handleCreateCategory))
	m.HandleFunc("PUT /api/v1/categories/{id}", s.require(capAdminOnly, s.handleUpdateCategory))
	m.HandleFunc("DELETE /api/v1/categories/{id}", s.require(capAdminOnly, s.handleDeleteCategory))
	m.HandleFunc("GET /api/v1/funds", s.require(capRead, s.handleListFunds))
	m.HandleFunc("POST /api/v1/funds", s.require(capAdminOnly, s.handleCreateFund))
	m.HandleFunc("PUT /api/v1/funds/{id}", s.require(capAdminOnly, s.handleUpdateFund))
	m.HandleFunc("DELETE /api/v1/funds/{id}", s.require(capAdminOnly, s.handleDeleteFund))

	// CSV / local backup import & export
	m.HandleFunc("POST /api/v1/import/csv", s.require(capAdminOnly, s.handleImportCSV))
	m.HandleFunc("POST /api/v1/import/local-json", s.require(capAdminOnly, s.handleImportLocalBackup))
	m.HandleFunc("GET /api/v1/export/transactions.csv", s.require(capRead, s.handleExportCSV))
	m.HandleFunc("GET /api/v1/export/sample.csv", s.handleSampleCSV)

	// Embedded Web UI static assets & SPA fallback
	fileServer := http.FileServer(http.FS(s.staticFS))
	m.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") {
			writeError(w, http.StatusNotFound, "api endpoint not found")
			return
		}
		if r.URL.Path == "/" || r.URL.Path == "/index.html" {
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("Pragma", "no-cache")
			data := s.indexHTML
			if len(data) == 0 {
				var err error
				data, err = fs.ReadFile(s.staticFS, "index.html")
				if err != nil {
					http.Error(w, "ui missing", http.StatusInternalServerError)
					return
				}
			}
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(data)
			return
		}
		if s.assetHash != "" && r.URL.Query().Get("v") == s.assetHash {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		} else {
			w.Header().Set("Cache-Control", "no-cache, must-revalidate")
		}
		fileServer.ServeHTTP(w, r)
	})
}
