package httpapi

import (
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/raydenhui/CompanyLedger-Server/internal/db"
	"github.com/raydenhui/CompanyLedger-Server/internal/domain"
)

type ctxKey int

const authContextKey ctxKey = 1

type capability int

const (
	capRead capability = iota + 1
	capSessionUser
	capTelemetryWrite
	capLedgerWrite
	capOfficerWrite
	capAdminOnly
	capDiscordBot
)

// AuthContext describes the authenticated caller on an incoming HTTP request.
type AuthContext struct {
	Authenticated   bool
	Subject         string
	UserID          int64
	Username        string
	CharacterName   string
	DiscordUserID   string
	DiscordUsername string
	Name            string
	Role            string
	AuthType        string
	KeyScope        string
	KeyFCID         int64
	ActiveFCID      int64
}

func getAuth(r *http.Request) AuthContext {
	if v, ok := r.Context().Value(authContextKey).(AuthContext); ok {
		return v
	}
	return AuthContext{}
}

func (s *Server) fcStore(r *http.Request) *db.Store {
	return s.store.ForFC(getAuth(r).ActiveFCID)
}

func isRestrictedViewer(authCtx AuthContext) bool {
	if !authCtx.Authenticated {
		return true
	}
	return authCtx.AuthType == "session" && authCtx.Role == "member"
}

func (s *Server) resolveRequestedFC(r *http.Request, authCtx AuthContext) (int64, domain.FCSettings, int, string) {
	gameID := strings.TrimSpace(r.Header.Get("X-FC-Game-ID"))
	rawSel := strings.TrimSpace(r.Header.Get("X-FC-ID"))
	if rawSel == "" {
		rawSel = strings.TrimSpace(r.URL.Query().Get("fc_id"))
	}

	if authCtx.AuthType == "api_key" && authCtx.KeyFCID > 0 {
		if rawSel != "" || gameID != "" {
			resolved, err := s.store.ResolveFCID(rawSel, gameID)
			if err != nil {
				if errors.Is(err, db.ErrNotFound) {
					return 0, domain.FCSettings{}, http.StatusForbidden, "api key is scoped to a different free company"
				}
				return 0, domain.FCSettings{}, http.StatusInternalServerError, "failed to resolve free company"
			}
			if resolved != authCtx.KeyFCID {
				return 0, domain.FCSettings{}, http.StatusForbidden, "api key is scoped to a different free company"
			}
		}
		settings, err := s.store.GetFCByID(authCtx.KeyFCID)
		if err != nil {
			return 0, domain.FCSettings{}, http.StatusForbidden, "api key free company workspace no longer exists"
		}
		return settings.ID, settings, 0, ""
	}

	fcID, err := s.store.ResolveFCID(rawSel, gameID)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return 0, domain.FCSettings{}, http.StatusNotFound, "free company workspace not found"
		}
		return 0, domain.FCSettings{}, http.StatusInternalServerError, "failed to resolve free company"
	}
	settings, err := s.store.GetFCByID(fcID)
	if err != nil {
		return 0, domain.FCSettings{}, http.StatusNotFound, "free company workspace not found"
	}
	return settings.ID, settings, 0, ""
}

func (s *Server) authenticateRequest(r *http.Request) (AuthContext, error) {
	if authHdr := strings.TrimSpace(r.Header.Get("Authorization")); authHdr != "" {
		const prefix = "Bearer "
		if len(authHdr) <= len(prefix) || !strings.EqualFold(authHdr[:len(prefix)], prefix) {
			return AuthContext{}, errUnauthorized("invalid authorization header")
		}
		token := strings.TrimSpace(authHdr[len(prefix):])
		rec, err := s.store.AuthenticateAPIKey(token, s.now())
		if err != nil {
			return AuthContext{}, errUnauthorized("invalid or revoked api key")
		}
		role := "readonly"
		switch rec.Scope {
		case domain.ScopePluginSync:
			role = "plugin_sync"
		case domain.ScopeDiscordBot:
			role = "discord_bot"
		}
		return AuthContext{
			Authenticated: true,
			Subject:       rec.KeyPrefix,
			Name:          rec.Label,
			Role:          role,
			AuthType:      "api_key",
			KeyScope:      rec.Scope,
			KeyFCID:       rec.FCID,
		}, nil
	}

	cookie, err := r.Cookie("cl_session")
	if err != nil || cookie.Value == "" {
		return AuthContext{}, nil
	}
	claims, err := domain.VerifySession(s.sessionSecret, cookie.Value, s.now())
	if err != nil {
		return AuthContext{}, nil
	}

	// Verify session against live SQLite account state to enforce revocations, deactivations, and role updates.
	if claims.Subject == "admin" {
		charName, adminVer, err := s.store.GetAdminProfile()
		if err != nil || claims.TokenVersion != adminVer {
			return AuthContext{}, nil
		}
		discordID, discordUser, _ := s.store.GetAdminDiscordBinding()
		display := "Admin"
		if charName != "" {
			display = charName
		}
		return AuthContext{
			Authenticated:   true,
			Subject:         "admin",
			Username:        "admin",
			CharacterName:   charName,
			DiscordUserID:   discordID,
			DiscordUsername: discordUser,
			Name:            display,
			Role:            "admin",
			AuthType:        "session",
		}, nil
	}

	if claims.UserID > 0 {
		u, err := s.store.FindUserByID(claims.UserID)
		if err != nil || !u.IsActive || u.SessionVersion != claims.TokenVersion {
			return AuthContext{}, nil
		}
		display := u.Username
		if u.CharacterName != "" {
			display = u.CharacterName
		}
		return AuthContext{
			Authenticated:   true,
			Subject:         claims.Subject,
			UserID:          u.ID,
			Username:        u.Username,
			CharacterName:   u.CharacterName,
			DiscordUserID:   u.DiscordUserID,
			DiscordUsername: u.DiscordUsername,
			Name:            display,
			Role:            u.Role,
			AuthType:        "session",
		}, nil
	}

	if strings.HasPrefix(claims.Subject, "discord:") && claims.Role != "" {
		return AuthContext{
			Authenticated: true,
			Subject:       claims.Subject,
			CharacterName: claims.Name,
			DiscordUserID: strings.TrimPrefix(claims.Subject, "discord:"),
			Name:          claims.Name,
			Role:          claims.Role,
			AuthType:      "session",
		}, nil
	}

	return AuthContext{}, nil
}

func (s *Server) require(capRequired capability, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctxAuth, err := s.authenticateRequest(r)
		if err != nil {
			writeError(w, http.StatusUnauthorized, err.Error())
			return
		}

		fcID, settings, resCode, resMsg := s.resolveRequestedFC(r, ctxAuth)
		if resCode != 0 {
			if capRequired == capRead && !ctxAuth.Authenticated {
				writeError(w, http.StatusUnauthorized, "authentication required")
				return
			}
			writeError(w, resCode, resMsg)
			return
		}
		ctxAuth.ActiveFCID = fcID

		allowed := false
		switch capRequired {
		case capRead:
			if ctxAuth.Authenticated || settings.PublicReadOnly {
				allowed = true
			}
			if !allowed {
				writeError(w, http.StatusUnauthorized, "authentication required")
				return
			}

		case capSessionUser:
			if !ctxAuth.Authenticated {
				writeError(w, http.StatusUnauthorized, "authentication required")
				return
			}
			allowed = ctxAuth.AuthType == "session"

		case capTelemetryWrite:
			if !ctxAuth.Authenticated {
				writeError(w, http.StatusUnauthorized, "authentication required")
				return
			}
			allowed = (ctxAuth.AuthType == "session" && (ctxAuth.Role == "admin" || ctxAuth.Role == "officer")) ||
				(ctxAuth.AuthType == "api_key" && ctxAuth.KeyScope == domain.ScopePluginSync)

		case capLedgerWrite:
			if !ctxAuth.Authenticated {
				writeError(w, http.StatusUnauthorized, "authentication required")
				return
			}
			allowed = (ctxAuth.AuthType == "session" && (ctxAuth.Role == "admin" || ctxAuth.Role == "officer")) ||
				(ctxAuth.AuthType == "api_key" && (ctxAuth.KeyScope == domain.ScopePluginSync || ctxAuth.KeyScope == domain.ScopeDiscordBot))

		case capOfficerWrite:
			if !ctxAuth.Authenticated {
				writeError(w, http.StatusUnauthorized, "authentication required")
				return
			}
			allowed = ctxAuth.AuthType == "session" && (ctxAuth.Role == "admin" || ctxAuth.Role == "officer")

		case capAdminOnly:
			if !ctxAuth.Authenticated {
				writeError(w, http.StatusUnauthorized, "authentication required")
				return
			}
			allowed = ctxAuth.AuthType == "session" && ctxAuth.Role == "admin"

		case capDiscordBot:
			if !ctxAuth.Authenticated {
				writeError(w, http.StatusUnauthorized, "authentication required")
				return
			}
			allowed = (ctxAuth.AuthType == "api_key" && ctxAuth.KeyScope == domain.ScopeDiscordBot) ||
				(ctxAuth.AuthType == "session" && ctxAuth.Role == "admin")
		}

		if !allowed {
			writeError(w, http.StatusForbidden, "insufficient permissions")
			return
		}

		ctx := context.WithValue(r.Context(), authContextKey, ctxAuth)
		next(w, r.WithContext(ctx))
	}
}

type errUnauthorized string

func (e errUnauthorized) Error() string { return string(e) }

const cspHeader = "default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data:; connect-src 'self'; font-src 'self'; object-src 'none'; base-uri 'self'; form-action 'self'; frame-ancestors 'none'"

func (s *Server) checkCSRFAndContentType(r *http.Request) (int, string) {
	if r.Method != http.MethodPost && r.Method != http.MethodPut &&
		r.Method != http.MethodPatch && r.Method != http.MethodDelete {
		return 0, ""
	}
	if !strings.HasPrefix(r.URL.Path, "/api/") {
		return 0, ""
	}
	if strings.TrimSpace(r.Header.Get("Authorization")) != "" {
		return 0, ""
	}

	if strings.EqualFold(strings.TrimSpace(r.Header.Get("Sec-Fetch-Site")), "cross-site") {
		return http.StatusForbidden, "cross-site request rejected"
	}
	if orig := strings.TrimSpace(r.Header.Get("Origin")); orig != "" {
		if !originMatchesRequest(orig, r, s.cfg.BaseURL, s.isHTTPS(r)) {
			return http.StatusForbidden, "cross-origin request rejected"
		}
	} else if ref := strings.TrimSpace(r.Header.Get("Referer")); ref != "" {
		if !originMatchesRequest(ref, r, s.cfg.BaseURL, s.isHTTPS(r)) {
			return http.StatusForbidden, "cross-origin referer rejected"
		}
	}

	if r.Method == http.MethodPost || r.Method == http.MethodPut || r.Method == http.MethodPatch {
		p := r.URL.Path
		ct := strings.TrimSpace(r.Header.Get("Content-Type"))
		isEmptySubmissionAction := strings.HasPrefix(p, "/api/v1/submissions/") &&
			(strings.HasSuffix(p, "/approve") || strings.HasSuffix(p, "/reject")) &&
			ct == "" && r.ContentLength <= 0
		if p != "/api/v1/import/csv" && p != "/api/v1/auth/logout" && p != "/api/v1/invite-code/rotate" && p != "/api/v1/auth/discord-link/code" && !isEmptySubmissionAction {
			mediaType, _, err := mime.ParseMediaType(ct)
			if err != nil || mediaType != "application/json" {
				return http.StatusUnsupportedMediaType, "content-type application/json is required"
			}
		}
	}
	return 0, ""
}

func originMatchesRequest(rawOrigin string, r *http.Request, baseURL string, expectHTTPS bool) bool {
	u, err := url.Parse(rawOrigin)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return false
	}
	expectedScheme := "http"
	if expectHTTPS {
		expectedScheme = "https"
	}
	if strings.EqualFold(u.Host, r.Host) && strings.EqualFold(u.Scheme, expectedScheme) {
		return true
	}
	if baseURL != "" {
		if bu, berr := url.Parse(baseURL); berr == nil && bu.Host != "" &&
			strings.EqualFold(u.Host, bu.Host) && strings.EqualFold(u.Scheme, bu.Scheme) {
			return true
		}
	}
	return false
}

func (s *Server) securityMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "same-origin")
		w.Header().Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		w.Header().Set("Cross-Origin-Opener-Policy", "same-origin")
		w.Header().Set("Content-Security-Policy", cspHeader)

		if strings.HasPrefix(r.URL.Path, "/api/") {
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("Pragma", "no-cache")
		}

		if status, msg := s.checkCSRFAndContentType(r); status != 0 {
			writeError(w, status, msg)
			return
		}

		// Skip gzip on secret-bearing auth, API key, Discord link code, and invite routes to avoid BREACH side-channels.
		skipGzip := strings.HasPrefix(r.URL.Path, "/api/v1/auth/") ||
			strings.HasPrefix(r.URL.Path, "/api/v1/api-keys") ||
			strings.HasPrefix(r.URL.Path, "/api/v1/invite-code") ||
			strings.HasPrefix(r.URL.Path, "/api/v1/discord/link/") ||
			!strings.Contains(r.Header.Get("Accept-Encoding"), "gzip")
		if skipGzip {
			next.ServeHTTP(w, r)
			return
		}
		w.Header().Set("Vary", "Accept-Encoding")
		gz := gzip.NewWriter(w)
		defer gz.Close()

		gw := &gzipResponseWriter{ResponseWriter: w, writer: gz}
		next.ServeHTTP(gw, r)
	})
}

type gzipResponseWriter struct {
	http.ResponseWriter
	writer      *gzip.Writer
	wroteHeader bool
}

func (g *gzipResponseWriter) WriteHeader(statusCode int) {
	if !g.wroteHeader {
		g.wroteHeader = true
		g.Header().Del("Content-Length")
		g.Header().Set("Content-Encoding", "gzip")
		g.ResponseWriter.WriteHeader(statusCode)
	}
}

func (g *gzipResponseWriter) Write(p []byte) (int, error) {
	if !g.wroteHeader {
		g.WriteHeader(http.StatusOK)
	}
	return g.writer.Write(p)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func writeRateLimitError(w http.ResponseWriter, retryAfterSec int) {
	w.Header().Set("Retry-After", strconv.Itoa(retryAfterSec))
	writeError(w, http.StatusTooManyRequests, "too many attempts; please wait and try again")
}

func decodeJSON(w http.ResponseWriter, r *http.Request, dst any, maxBytes int64) (int, error) {
	if maxBytes <= 0 {
		maxBytes = 1 << 20 // 1 MiB default
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBytes)
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(dst); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			return http.StatusRequestEntityTooLarge, errors.New("request body too large")
		}
		return http.StatusBadRequest, errors.New("invalid json payload")
	}
	var trailing json.RawMessage
	if err := dec.Decode(&trailing); !errors.Is(err, io.EOF) {
		return http.StatusBadRequest, errors.New("unexpected trailing data after json body")
	}
	return 0, nil
}

func (s *Server) isHTTPS(r *http.Request) bool {
	if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
		return true
	}
	if s.cfg.BaseURL != "" {
		if bu, err := url.Parse(s.cfg.BaseURL); err == nil && strings.EqualFold(bu.Scheme, "https") &&
			bu.Host != "" && strings.EqualFold(r.Host, bu.Host) {
			return true
		}
	}
	return false
}

func (s *Server) setSessionCookie(w http.ResponseWriter, r *http.Request, claims domain.SessionClaims) error {
	claims.Exp = s.now().Add(7 * 24 * time.Hour).Unix()
	tok, err := domain.SignSession(s.sessionSecret, claims)
	if err != nil {
		return err
	}
	http.SetCookie(w, &http.Cookie{
		Name:     "cl_session",
		Value:    tok,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   s.isHTTPS(r),
		MaxAge:   7 * 24 * 3600,
	})
	return nil
}
