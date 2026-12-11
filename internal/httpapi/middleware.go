package httpapi

import (
	"compress/gzip"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/raydenhui/CompanyLedger-Server/internal/domain"
)

type ctxKey int

const authContextKey ctxKey = 1

type capability int

const (
	capRead capability = iota + 1
	capTelemetryWrite
	capLedgerWrite
	capOfficerAdmin
)

// AuthContext describes the authenticated caller on an incoming HTTP request.
type AuthContext struct {
	Authenticated bool
	Subject       string
	Name          string
	Role          string
	AuthType      string
	KeyScope      string
}

func getAuth(r *http.Request) AuthContext {
	if v, ok := r.Context().Value(authContextKey).(AuthContext); ok {
		return v
	}
	return AuthContext{}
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
	return AuthContext{
		Authenticated: true,
		Subject:       claims.Subject,
		Name:          claims.Name,
		Role:          claims.Role,
		AuthType:      "session",
	}, nil
}

func (s *Server) require(capRequired capability, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctxAuth, err := s.authenticateRequest(r)
		if err != nil {
			writeError(w, http.StatusUnauthorized, err.Error())
			return
		}

		allowed := false
		switch capRequired {
		case capRead:
			if ctxAuth.Authenticated {
				allowed = true
			} else {
				settings, serr := s.store.GetSettings()
				if serr == nil && settings.PublicReadOnly {
					allowed = true
				}
			}
			if !allowed {
				writeError(w, http.StatusUnauthorized, "authentication required")
				return
			}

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

		case capOfficerAdmin:
			if !ctxAuth.Authenticated {
				writeError(w, http.StatusUnauthorized, "authentication required")
				return
			}
			allowed = ctxAuth.AuthType == "session" && (ctxAuth.Role == "admin" || ctxAuth.Role == "officer")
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

func securityAndGzipMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "same-origin")

		if !strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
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

func decodeJSON(r *http.Request, dst any, maxBytes int64) error {
	if maxBytes <= 0 {
		maxBytes = 1 << 20 // 1 MiB default
	}
	body := io.LimitReader(r.Body, maxBytes)
	dec := json.NewDecoder(body)
	return dec.Decode(dst)
}

func isHTTPS(r *http.Request) bool {
	if r.TLS != nil {
		return true
	}
	return strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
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
		Secure:   isHTTPS(r),
		MaxAge:   7 * 24 * 3600,
	})
	return nil
}
