package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/raydenhui/CompanyLedger-Server/internal/domain"
)

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	dbStatus := "ok"
	code := http.StatusOK
	if err := s.store.Ping(); err != nil {
		dbStatus = "error"
		code = http.StatusServiceUnavailable
	}
	writeJSON(w, code, map[string]string{
		"status":  dbStatus,
		"version": s.cfg.Version,
		"db":      dbStatus,
	})
}

func (s *Server) handleAuthMe(w http.ResponseWriter, r *http.Request) {
	hash, err := s.store.GetAdminPasswordHash()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to read server state")
		return
	}
	settings, err := s.store.GetSettings()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to read settings")
		return
	}
	authCtx, err := s.authenticateRequest(r)
	if err != nil {
		authCtx = AuthContext{}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"authenticated":         authCtx.Authenticated,
		"setup_required":        hash == "",
		"role":                  authCtx.Role,
		"auth_type":             authCtx.AuthType,
		"user":                  authCtx.Name,
		"fc_name":               settings.FCName,
		"world":                 settings.World,
		"discord_oauth_enabled": s.cfg.DiscordEnabled(),
		"public_readonly":       settings.PublicReadOnly,
	})
}

func (s *Server) handleAuthSetup(w http.ResponseWriter, r *http.Request) {
	existing, err := s.store.GetAdminPasswordHash()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database error")
		return
	}
	if existing != "" {
		writeError(w, http.StatusConflict, "server is already initialized")
		return
	}

	var req struct {
		Password string `json:"password"`
		FCName   string `json:"fc_name"`
		World    string `json:"world"`
	}
	if err := decodeJSON(r, &req, 64<<10); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	hash, err := domain.HashPassword(req.Password)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.store.SetAdminPasswordHash(hash); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to store admin password")
		return
	}
	cur, err := s.store.GetSettings()
	if err == nil {
		if strings.TrimSpace(req.FCName) != "" {
			cur.FCName = strings.TrimSpace(req.FCName)
		}
		if strings.TrimSpace(req.World) != "" {
			cur.World = strings.TrimSpace(req.World)
		}
		cur, _ = s.store.UpdateSettings(cur)
	}

	if err := s.setSessionCookie(w, r, domain.SessionClaims{
		Subject: "admin",
		Role:    "admin",
		Name:    "Admin",
	}); err != nil {
		writeError(w, http.StatusInternalServerError, "session signing error")
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"ok":       true,
		"role":     "admin",
		"settings": cur,
	})
}

func (s *Server) handleAuthLogin(w http.ResponseWriter, r *http.Request) {
	hash, err := s.store.GetAdminPasswordHash()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database error")
		return
	}
	if hash == "" {
		writeError(w, http.StatusPreconditionRequired, "initial admin setup is required")
		return
	}
	var req struct {
		Password string `json:"password"`
	}
	if err := decodeJSON(r, &req, 64<<10); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	if !domain.VerifyPassword(hash, req.Password) {
		writeError(w, http.StatusUnauthorized, "invalid password")
		return
	}
	if err := s.setSessionCookie(w, r, domain.SessionClaims{
		Subject: "admin",
		Role:    "admin",
		Name:    "Admin",
	}); err != nil {
		writeError(w, http.StatusInternalServerError, "session error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "role": "admin", "user": "Admin"})
}

func (s *Server) handleAuthLogout(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name:     "cl_session",
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   isHTTPS(r),
		MaxAge:   -1,
	})
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) discordRedirectURI(r *http.Request) string {
	base := s.cfg.BaseURL
	if base == "" {
		scheme := "http"
		if isHTTPS(r) {
			scheme = "https"
		}
		base = scheme + "://" + r.Host
	}
	return base + "/api/v1/auth/discord/callback"
}

func (s *Server) handleDiscordLogin(w http.ResponseWriter, r *http.Request) {
	if !s.cfg.DiscordEnabled() {
		writeError(w, http.StatusNotImplemented, "discord oauth2 is not configured")
		return
	}
	state, err := domain.GenerateRandomHex(16)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to create state")
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name:     "cl_oauth_state",
		Value:    state,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   isHTTPS(r),
		MaxAge:   300,
	})
	params := url.Values{
		"client_id":     {s.cfg.DiscordClientID},
		"redirect_uri":  {s.discordRedirectURI(r)},
		"response_type": {"code"},
		"scope":         {"identify"},
		"state":         {state},
	}
	http.Redirect(w, r, "https://discord.com/api/oauth2/authorize?"+params.Encode(), http.StatusFound)
}

func (s *Server) handleDiscordCallback(w http.ResponseWriter, r *http.Request) {
	if !s.cfg.DiscordEnabled() {
		writeError(w, http.StatusNotImplemented, "discord oauth2 is not configured")
		return
	}
	stateCookie, err := r.Cookie("cl_oauth_state")
	if err != nil || stateCookie.Value == "" || stateCookie.Value != r.URL.Query().Get("state") {
		writeError(w, http.StatusBadRequest, "invalid oauth state")
		return
	}
	code := r.URL.Query().Get("code")
	if code == "" {
		writeError(w, http.StatusBadRequest, "missing authorization code")
		return
	}

	client := &http.Client{Timeout: 10 * time.Second}
	form := url.Values{
		"client_id":     {s.cfg.DiscordClientID},
		"client_secret": {s.cfg.DiscordClientSec},
		"grant_type":    {"authorization_code"},
		"code":          {code},
		"redirect_uri":  {s.discordRedirectURI(r)},
	}
	resp, err := client.PostForm("https://discord.com/api/oauth2/token", form)
	if err != nil {
		writeError(w, http.StatusBadGateway, "discord token request failed")
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		writeError(w, http.StatusUnauthorized, "discord token exchange failed")
		return
	}

	var tok struct {
		AccessToken string `json:"access_token"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&tok); err != nil || tok.AccessToken == "" {
		writeError(w, http.StatusBadGateway, "invalid discord token response")
		return
	}

	reqUser, _ := http.NewRequest(http.MethodGet, "https://discord.com/api/users/@me", nil)
	reqUser.Header.Set("Authorization", "Bearer "+tok.AccessToken)
	uresp, err := client.Do(reqUser)
	if err != nil {
		writeError(w, http.StatusBadGateway, "failed to fetch discord profile")
		return
	}
	defer uresp.Body.Close()

	var du struct {
		ID         string `json:"id"`
		Username   string `json:"username"`
		GlobalName string `json:"global_name"`
	}
	if err := json.NewDecoder(uresp.Body).Decode(&du); err != nil || du.ID == "" {
		writeError(w, http.StatusBadGateway, "invalid discord profile")
		return
	}

	role := ""
	displayName := du.GlobalName
	if displayName == "" {
		displayName = du.Username
	}
	if _, isEnvAdmin := s.cfg.DiscordAdminIDs[du.ID]; isEnvAdmin {
		role = "admin"
	} else if member, err := s.store.FindMemberByDiscordID(du.ID); err == nil && member != nil && member.IsActive {
		role = member.Role
		displayName = member.CharacterName
	}

	if role == "" {
		writeError(w, http.StatusForbidden, "your discord account is not linked to an active fc member")
		return
	}

	if err := s.setSessionCookie(w, r, domain.SessionClaims{
		Subject: "discord:" + du.ID,
		Role:    role,
		Name:    displayName,
	}); err != nil {
		writeError(w, http.StatusInternalServerError, "session error")
		return
	}
	http.Redirect(w, r, "/", http.StatusFound)
}

func (s *Server) handleGetSettings(w http.ResponseWriter, r *http.Request) {
	settings, err := s.store.GetSettings()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load settings")
		return
	}
	writeJSON(w, http.StatusOK, settings)
}

func (s *Server) handleUpdateSettings(w http.ResponseWriter, r *http.Request) {
	var in domain.FCSettings
	if err := decodeJSON(r, &in, 64<<10); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	updated, err := s.store.UpdateSettings(in)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to save settings")
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

func (s *Server) handleListAPIKeys(w http.ResponseWriter, r *http.Request) {
	keys, err := s.store.ListAPIKeys()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list api keys")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": keys})
}

func (s *Server) handleCreateAPIKey(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Label string `json:"label"`
		Scope string `json:"scope"`
	}
	if err := decodeJSON(r, &req, 64<<10); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	rec, plaintext, err := s.store.CreateAPIKey(req.Label, req.Scope, s.now())
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"api_key":       rec,
		"plaintext_key": plaintext,
	})
}

func (s *Server) handleRevokeAPIKey(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "invalid id")
		return
	}
	if err := s.store.RevokeAPIKey(id, s.now()); err != nil {
		writeError(w, http.StatusNotFound, fmt.Sprintf("api key %d not found or already revoked", id))
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleListWebhooks(w http.ResponseWriter, r *http.Request) {
	items, err := s.store.ListWebhooks()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list webhooks")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) handleCreateWebhook(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name              string `json:"name"`
		URL               string `json:"url"`
		NotifyOnAudit     bool   `json:"notify_on_audit"`
		NotifyOnTx        bool   `json:"notify_on_tx"`
		NotifyOnDelta     bool   `json:"notify_on_delta"`
		MinDeltaGil       int64  `json:"min_delta_gil"`
		NotifyOnSubReturn bool   `json:"notify_on_sub_return"`
	}
	if err := decodeJSON(r, &req, 64<<10); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	ep, err := s.store.CreateWebhook(req.Name, req.URL, req.NotifyOnAudit, req.NotifyOnTx, req.NotifyOnDelta, req.MinDeltaGil, req.NotifyOnSubReturn, s.now())
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, ep)
}

func (s *Server) handleDeleteWebhook(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "invalid id")
		return
	}
	if err := s.store.DeleteWebhook(id); err != nil {
		writeError(w, http.StatusNotFound, "webhook not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
