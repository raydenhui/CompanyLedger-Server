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
	mux           *http.ServeMux
	nowFn         func() time.Time
}

// New creates a configured HTTP handler for CompanyLedger-Server.
func New(cfg config.Config, store *db.Store, dispatcher *webhook.Dispatcher, sessionSecret string) *Server {
	s := &Server{
		cfg:           cfg,
		store:         store,
		dispatcher:    dispatcher,
		sessionSecret: sessionSecret,
		staticFS:      web.StaticFS(),
		mux:           http.NewServeMux(),
		nowFn:         time.Now,
	}
	s.registerRoutes()
	return s
}

func (s *Server) now() time.Time {
	return s.nowFn().UTC()
}

// Handler returns the wrapped root HTTP handler.
func (s *Server) Handler() http.Handler {
	return securityAndGzipMiddleware(s.mux)
}

func (s *Server) registerRoutes() {
	m := s.mux

	// Health & auth
	m.HandleFunc("GET /api/v1/health", s.handleHealth)
	m.HandleFunc("GET /api/v1/auth/me", s.handleAuthMe)
	m.HandleFunc("POST /api/v1/auth/setup", s.handleAuthSetup)
	m.HandleFunc("POST /api/v1/auth/login", s.handleAuthLogin)
	m.HandleFunc("POST /api/v1/auth/logout", s.handleAuthLogout)
	m.HandleFunc("GET /api/v1/auth/discord/login", s.handleDiscordLogin)
	m.HandleFunc("GET /api/v1/auth/discord/callback", s.handleDiscordCallback)

	// Settings, API keys, webhooks
	m.HandleFunc("GET /api/v1/settings", s.require(capOfficerAdmin, s.handleGetSettings))
	m.HandleFunc("PUT /api/v1/settings", s.require(capOfficerAdmin, s.handleUpdateSettings))
	m.HandleFunc("GET /api/v1/api-keys", s.require(capOfficerAdmin, s.handleListAPIKeys))
	m.HandleFunc("POST /api/v1/api-keys", s.require(capOfficerAdmin, s.handleCreateAPIKey))
	m.HandleFunc("DELETE /api/v1/api-keys/{id}", s.require(capOfficerAdmin, s.handleRevokeAPIKey))
	m.HandleFunc("GET /api/v1/webhooks", s.require(capOfficerAdmin, s.handleListWebhooks))
	m.HandleFunc("POST /api/v1/webhooks", s.require(capOfficerAdmin, s.handleCreateWebhook))
	m.HandleFunc("DELETE /api/v1/webhooks/{id}", s.require(capOfficerAdmin, s.handleDeleteWebhook))

	// Overview, members, transactions
	m.HandleFunc("GET /api/v1/overview", s.require(capRead, s.handleOverview))
	m.HandleFunc("GET /api/v1/members", s.require(capRead, s.handleListMembers))
	m.HandleFunc("POST /api/v1/members", s.require(capOfficerAdmin, s.handleUpsertMember))
	m.HandleFunc("DELETE /api/v1/members/{id}", s.require(capOfficerAdmin, s.handleDeleteMember))
	m.HandleFunc("GET /api/v1/transactions", s.require(capRead, s.handleListTransactions))
	m.HandleFunc("POST /api/v1/transactions", s.require(capLedgerWrite, s.handleCreateTransaction))
	m.HandleFunc("DELETE /api/v1/transactions/{id}", s.require(capOfficerAdmin, s.handleDeleteTransaction))

	// Audits, Gil deltas, submarines, voyages
	m.HandleFunc("GET /api/v1/audits", s.require(capRead, s.handleListAudits))
	m.HandleFunc("POST /api/v1/audits", s.require(capLedgerWrite, s.handleCreateAudit))
	m.HandleFunc("GET /api/v1/chest/deltas", s.require(capRead, s.handleListDeltas))
	m.HandleFunc("POST /api/v1/chest/deltas", s.require(capTelemetryWrite, s.handleCreateDelta))
	m.HandleFunc("GET /api/v1/submarines", s.require(capRead, s.handleGetSubmarines))
	m.HandleFunc("PUT /api/v1/submarines/sync", s.require(capTelemetryWrite, s.handleSyncSubmarines))
	m.HandleFunc("GET /api/v1/voyages", s.require(capRead, s.handleListVoyages))

	// CSV import / export
	m.HandleFunc("POST /api/v1/import/csv", s.require(capOfficerAdmin, s.handleImportCSV))
	m.HandleFunc("GET /api/v1/export/transactions.csv", s.require(capRead, s.handleExportCSV))

	// Embedded Web UI static assets & SPA fallback
	fileServer := http.FileServer(http.FS(s.staticFS))
	m.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") {
			writeError(w, http.StatusNotFound, "api endpoint not found")
			return
		}
		if r.URL.Path == "/" || r.URL.Path == "/index.html" {
			w.Header().Set("Cache-Control", "no-cache")
			data, err := fs.ReadFile(s.staticFS, "index.html")
			if err != nil {
				http.Error(w, "ui missing", http.StatusInternalServerError)
				return
			}
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(data)
			return
		}
		w.Header().Set("Cache-Control", "public, max-age=3600")
		fileServer.ServeHTTP(w, r)
	})
}
