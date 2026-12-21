package httpapi

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/raydenhui/CompanyLedger-Server/internal/db"
	"github.com/raydenhui/CompanyLedger-Server/internal/domain"
)

func formatServerTZ(now time.Time) string {
	zone, _ := now.Zone()
	offset := now.Format("-07:00")
	if zone == "" {
		return "UTC" + offset
	}
	return zone + " (" + offset + ")"
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	dbStatus := "ok"
	code := http.StatusOK
	if err := s.store.Ping(); err != nil {
		dbStatus = "error"
		code = http.StatusServiceUnavailable
	}
	now := s.now()
	writeJSON(w, code, map[string]any{
		"status":           dbStatus,
		"version":          s.cfg.Version,
		"db":               dbStatus,
		"server_time":      now.Format(time.RFC3339),
		"server_time_unix": now.Unix(),
	})
}

func (s *Server) handleAuthMe(w http.ResponseWriter, r *http.Request) {
	hash, err := s.store.GetAdminPasswordHash()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to read server state")
		return
	}
	inviteCode, err := s.store.GetInviteCode()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to read registration settings")
		return
	}
	authCtx, err := s.authenticateRequest(r)
	if err != nil {
		authCtx = AuthContext{}
	}
	fcID, settings, resCode, _ := s.resolveRequestedFC(r, authCtx)
	if resCode != 0 {
		fcID, _ = s.store.ResolveFCID("", "")
		settings, err = s.store.GetFCByID(fcID)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "failed to read settings")
			return
		}
	}
	fcStore := s.store.ForFC(fcID)
	now := s.now()

	fcs := []domain.FCWorkspaceSummary{}
	if allFCs, ferr := s.store.ListFCs(); ferr == nil {
		if authCtx.Authenticated {
			fcs = allFCs
		} else {
			for _, fc := range allFCs {
				if fc.PublicReadOnly {
					fcs = append(fcs, fc)
				}
			}
		}
	}

	categories := []domain.FCCategory{}
	if authCtx.Authenticated || settings.PublicReadOnly {
		if cats, cerr := fcStore.ListCategories(false); cerr == nil {
			categories = cats
		}
	}

	pendingCount := 0
	if authCtx.Authenticated && (authCtx.Role == "admin" || authCtx.Role == "officer") && settings.EnableSubmissions {
		if cnt, cerr := fcStore.CountPendingSubmissions(); cerr == nil {
			pendingCount = cnt
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"authenticated":             authCtx.Authenticated,
		"setup_required":            hash == "",
		"role":                      authCtx.Role,
		"auth_type":                 authCtx.AuthType,
		"user":                      authCtx.Name,
		"user_id":                   authCtx.UserID,
		"username":                  authCtx.Username,
		"character_name":            authCtx.CharacterName,
		"discord_user_id":           authCtx.DiscordUserID,
		"discord_username":          authCtx.DiscordUsername,
		"active_fc_id":              settings.ID,
		"slug":                      settings.Slug,
		"fc_game_id":                settings.FCGameID,
		"fc_name":                   settings.FCName,
		"world":                     settings.World,
		"preset":                    settings.Preset,
		"privacy_mode":              settings.PrivacyMode,
		"auto_log_voyage_income":    settings.AutoLogVoyageIncome,
		"delta_auto_audit_mode":     settings.DeltaAutoAuditMode,
		"fcs":                       fcs,
		"categories":                categories,
		"discord_oauth_enabled":     s.cfg.DiscordEnabled(),
		"public_readonly":           settings.PublicReadOnly,
		"registration_enabled":      inviteCode != "",
		"savings_goal_name":         settings.SavingsGoalName,
		"savings_goal_gil":          settings.SavingsGoalGil,
		"low_mrm_threshold":         settings.LowMRMThreshold,
		"low_ceruleum_threshold":    settings.LowCeruleumThreshold,
		"pending_submissions_count": pendingCount,
		"modules":                   domain.ModuleFlagsFromSettings(settings),
		"server_time":               now.Format(time.RFC3339),
		"server_time_unix":          now.Unix(),
		"server_tz":                 formatServerTZ(now),
	})
}

func (s *Server) handleAuthSetup(w http.ResponseWriter, r *http.Request) {
	if ok, retry := s.authLimiter.Allow("setup:"+extractClientIP(r), s.now()); !ok {
		writeRateLimitError(w, retry)
		return
	}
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
		Preset   string `json:"preset"`
	}
	if status, err := decodeJSON(w, r, &req, 64<<10); err != nil {
		writeError(w, status, err.Error())
		return
	}
	if utf8.RuneCountInString(strings.TrimSpace(req.FCName)) > 80 ||
		utf8.RuneCountInString(strings.TrimSpace(req.World)) > 80 {
		writeError(w, http.StatusBadRequest, "fc_name and world must be at most 80 characters")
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
		preset := strings.TrimSpace(req.Preset)
		if preset == "" {
			preset = domain.PresetSimpleTreasury
		}
		if domain.ValidPreset(preset) {
			_ = domain.ApplyPreset(&cur, preset)
		}
		cur, _ = s.store.UpdateSettings(cur)
	}
	charName, adminVer, err := s.store.GetAdminProfile()
	if err != nil {
		adminVer = 1
	}
	display := "Admin"
	if charName != "" {
		display = charName
	}

	if err := s.setSessionCookie(w, r, domain.SessionClaims{
		Subject:      "admin",
		Username:     "admin",
		Role:         "admin",
		Name:         display,
		TokenVersion: adminVer,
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
	if ok, retry := s.authLimiter.Allow("login:"+extractClientIP(r), s.now()); !ok {
		writeRateLimitError(w, retry)
		return
	}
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
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if status, err := decodeJSON(w, r, &req, 64<<10); err != nil {
		writeError(w, status, err.Error())
		return
	}

	uname := strings.TrimSpace(req.Username)
	if uname == "" || strings.EqualFold(uname, "admin") {
		if !domain.VerifyPassword(hash, req.Password) {
			writeError(w, http.StatusUnauthorized, "invalid credentials")
			return
		}
		charName, adminVer, err := s.store.GetAdminProfile()
		if err != nil {
			writeError(w, http.StatusInternalServerError, "failed to load admin profile")
			return
		}
		display := "Admin"
		if charName != "" {
			display = charName
		}
		if err := s.setSessionCookie(w, r, domain.SessionClaims{
			Subject:      "admin",
			Username:     "admin",
			Role:         "admin",
			Name:         display,
			TokenVersion: adminVer,
		}); err != nil {
			writeError(w, http.StatusInternalServerError, "session error")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":             true,
			"role":           "admin",
			"user":           display,
			"username":       "admin",
			"character_name": charName,
		})
		return
	}

	user, err := s.store.FindUserByUsername(uname)
	if err != nil {
		domain.DummyPasswordVerify(req.Password)
		writeError(w, http.StatusUnauthorized, "invalid credentials")
		return
	}
	if !user.IsActive || !domain.VerifyPassword(user.PasswordHash, req.Password) {
		writeError(w, http.StatusUnauthorized, "invalid credentials")
		return
	}

	_ = s.store.UpdateUserLogin(user.ID, s.now())
	display := user.Username
	if user.CharacterName != "" {
		display = user.CharacterName
	}
	if err := s.setSessionCookie(w, r, domain.SessionClaims{
		Subject:      fmt.Sprintf("user:%d", user.ID),
		UserID:       user.ID,
		Username:     user.Username,
		Role:         user.Role,
		Name:         display,
		TokenVersion: user.SessionVersion,
	}); err != nil {
		writeError(w, http.StatusInternalServerError, "session error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":             true,
		"role":           user.Role,
		"user":           display,
		"username":       user.Username,
		"character_name": user.CharacterName,
	})
}

func (s *Server) handleAuthRegister(w http.ResponseWriter, r *http.Request) {
	if ok, retry := s.authLimiter.Allow("register:"+extractClientIP(r), s.now()); !ok {
		writeRateLimitError(w, retry)
		return
	}
	var req struct {
		InviteCode    string `json:"invite_code"`
		Username      string `json:"username"`
		Password      string `json:"password"`
		CharacterName string `json:"character_name"`
	}
	if status, err := decodeJSON(w, r, &req, 64<<10); err != nil {
		writeError(w, status, err.Error())
		return
	}

	expectedCode, err := s.store.GetInviteCode()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to verify invite code")
		return
	}
	if expectedCode == "" {
		writeError(w, http.StatusForbidden, "player registration is currently disabled")
		return
	}
	gotSum := sha256.Sum256([]byte(strings.TrimSpace(req.InviteCode)))
	expSum := sha256.Sum256([]byte(expectedCode))
	if subtle.ConstantTimeCompare(gotSum[:], expSum[:]) != 1 {
		writeError(w, http.StatusForbidden, "invalid invite code")
		return
	}

	if _, err := domain.ValidateCharacterName(req.CharacterName, true); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	hash, err := domain.HashPassword(req.Password)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	// Self-registration strictly assigns "member" regardless of any payload fields.
	user, err := s.store.CreateUser(req.Username, hash, req.CharacterName, "member", s.now())
	if err != nil {
		if errors.Is(err, db.ErrConflict) {
			writeError(w, http.StatusConflict, "username is already taken")
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	display := user.CharacterName
	if display == "" {
		display = user.Username
	}
	if err := s.setSessionCookie(w, r, domain.SessionClaims{
		Subject:      fmt.Sprintf("user:%d", user.ID),
		UserID:       user.ID,
		Username:     user.Username,
		Role:         user.Role,
		Name:         display,
		TokenVersion: user.SessionVersion,
	}); err != nil {
		writeError(w, http.StatusInternalServerError, "session error")
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"ok":   true,
		"user": user,
	})
}

func (s *Server) handleUpdateProfile(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Username      string `json:"username"`
		CharacterName string `json:"character_name"`
	}
	if status, err := decodeJSON(w, r, &req, 64<<10); err != nil {
		writeError(w, status, err.Error())
		return
	}

	authCtx := getAuth(r)
	if authCtx.Subject == "admin" {
		if u := strings.TrimSpace(req.Username); u != "" && !strings.EqualFold(u, "admin") {
			writeError(w, http.StatusBadRequest, "built-in admin username cannot be changed")
			return
		}
		if err := s.store.UpdateAdminCharacterName(req.CharacterName, s.now()); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		charName, adminVer, err := s.store.GetAdminProfile()
		if err != nil {
			writeError(w, http.StatusInternalServerError, "failed to load updated profile")
			return
		}
		display := "Admin"
		if charName != "" {
			display = charName
		}
		if err := s.setSessionCookie(w, r, domain.SessionClaims{
			Subject:      "admin",
			Username:     "admin",
			Role:         "admin",
			Name:         display,
			TokenVersion: adminVer,
		}); err != nil {
			writeError(w, http.StatusInternalServerError, "session error")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":             true,
			"username":       "admin",
			"character_name": charName,
			"user":           display,
			"role":           "admin",
		})
		return
	}

	if authCtx.UserID <= 0 {
		writeError(w, http.StatusBadRequest, "profile updates are only supported for local accounts")
		return
	}

	nextUsername := strings.TrimSpace(req.Username)
	if nextUsername == "" {
		nextUsername = authCtx.Username
	}
	updated, err := s.store.UpdateUserSelfProfile(authCtx.UserID, nextUsername, req.CharacterName, s.now())
	if err != nil {
		if errors.Is(err, db.ErrConflict) {
			writeError(w, http.StatusConflict, "username is already taken")
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	display := updated.Username
	if updated.CharacterName != "" {
		display = updated.CharacterName
	}
	if err := s.setSessionCookie(w, r, domain.SessionClaims{
		Subject:      fmt.Sprintf("user:%d", updated.ID),
		UserID:       updated.ID,
		Username:     updated.Username,
		Role:         updated.Role,
		Name:         display,
		TokenVersion: updated.SessionVersion,
	}); err != nil {
		writeError(w, http.StatusInternalServerError, "session error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":             true,
		"username":       updated.Username,
		"character_name": updated.CharacterName,
		"user":           display,
		"role":           updated.Role,
	})
}

func (s *Server) handleChangePassword(w http.ResponseWriter, r *http.Request) {
	if ok, retry := s.authLimiter.Allow("pw:"+extractClientIP(r), s.now()); !ok {
		writeRateLimitError(w, retry)
		return
	}
	var req struct {
		CurrentPassword string `json:"current_password"`
		NewPassword     string `json:"new_password"`
	}
	if status, err := decodeJSON(w, r, &req, 64<<10); err != nil {
		writeError(w, status, err.Error())
		return
	}

	authCtx := getAuth(r)
	if authCtx.Subject == "admin" {
		hash, err := s.store.GetAdminPasswordHash()
		if err != nil {
			writeError(w, http.StatusInternalServerError, "database error")
			return
		}
		if !domain.VerifyPassword(hash, req.CurrentPassword) {
			writeError(w, http.StatusUnauthorized, "current password is incorrect")
			return
		}
		newHash, err := domain.HashPassword(req.NewPassword)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if err := s.store.SetAdminPasswordHash(newHash); err != nil {
			writeError(w, http.StatusInternalServerError, "failed to update password")
			return
		}
		newVer, err := s.store.BumpAdminSessionVersion()
		if err != nil {
			writeError(w, http.StatusInternalServerError, "failed to rotate session version")
			return
		}
		_ = s.setSessionCookie(w, r, domain.SessionClaims{
			Subject:      "admin",
			Username:     "admin",
			Role:         "admin",
			Name:         authCtx.Name,
			TokenVersion: newVer,
		})
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
		return
	}

	if authCtx.UserID <= 0 {
		writeError(w, http.StatusBadRequest, "password changes are only supported for local accounts")
		return
	}

	user, err := s.store.FindUserByID(authCtx.UserID)
	if err != nil {
		writeError(w, http.StatusNotFound, "account not found")
		return
	}
	if !domain.VerifyPassword(user.PasswordHash, req.CurrentPassword) {
		writeError(w, http.StatusUnauthorized, "current password is incorrect")
		return
	}
	newHash, err := domain.HashPassword(req.NewPassword)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	newVer, err := s.store.UpdateUserPassword(user.ID, newHash, s.now())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to update password")
		return
	}
	_ = s.setSessionCookie(w, r, domain.SessionClaims{
		Subject:      fmt.Sprintf("user:%d", user.ID),
		UserID:       user.ID,
		Username:     user.Username,
		Role:         user.Role,
		Name:         authCtx.Name,
		TokenVersion: newVer,
	})
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleAuthLogout(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name:     "cl_session",
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   s.isHTTPS(r),
		MaxAge:   -1,
	})
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) discordRedirectURI(r *http.Request) string {
	base := s.cfg.BaseURL
	if base == "" {
		scheme := "http"
		if s.isHTTPS(r) {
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
		Secure:   s.isHTTPS(r),
		MaxAge:   300,
	})
	if inv := strings.TrimSpace(r.URL.Query().Get("invite")); inv != "" && len(inv) <= 64 {
		http.SetCookie(w, &http.Cookie{
			Name:     "cl_oauth_invite",
			Value:    inv,
			Path:     "/",
			HttpOnly: true,
			SameSite: http.SameSiteLaxMode,
			Secure:   s.isHTTPS(r),
			MaxAge:   300,
		})
	}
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
	http.SetCookie(w, &http.Cookie{
		Name:     "cl_oauth_state",
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   s.isHTTPS(r),
		MaxAge:   -1,
	})
	stateCookie, err := r.Cookie("cl_oauth_state")
	gotState := r.URL.Query().Get("state")
	if err != nil || stateCookie.Value == "" || gotState == "" {
		writeError(w, http.StatusBadRequest, "invalid oauth state")
		return
	}
	cSum := sha256.Sum256([]byte(stateCookie.Value))
	gSum := sha256.Sum256([]byte(gotState))
	if subtle.ConstantTimeCompare(cSum[:], gSum[:]) != 1 {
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
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&tok); err != nil || tok.AccessToken == "" {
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
	if uresp.StatusCode >= 400 {
		writeError(w, http.StatusUnauthorized, "failed to fetch discord profile")
		return
	}

	var du struct {
		ID         string `json:"id"`
		Username   string `json:"username"`
		GlobalName string `json:"global_name"`
	}
	if err := json.NewDecoder(io.LimitReader(uresp.Body, 1<<20)).Decode(&du); err != nil || du.ID == "" {
		writeError(w, http.StatusBadGateway, "invalid discord profile")
		return
	}

	if adminDiscordID, _, err := s.store.GetAdminDiscordBinding(); err == nil && adminDiscordID != "" && adminDiscordID == du.ID {
		s.store.RefreshDiscordUsername(du.ID, du.Username, s.now())
		charName, adminVer, err := s.store.GetAdminProfile()
		if err != nil {
			writeError(w, http.StatusInternalServerError, "failed to load admin profile")
			return
		}
		adminDisplay := "Admin"
		if charName != "" {
			adminDisplay = charName
		}
		if err := s.setSessionCookie(w, r, domain.SessionClaims{
			Subject:      "admin",
			Username:     "admin",
			Role:         "admin",
			Name:         adminDisplay,
			TokenVersion: adminVer,
		}); err != nil {
			writeError(w, http.StatusInternalServerError, "session error")
			return
		}
		http.Redirect(w, r, "/", http.StatusFound)
		return
	}

	if boundUser, err := s.store.FindUserByDiscordID(du.ID); err == nil && boundUser != nil {
		if !boundUser.IsActive {
			writeError(w, http.StatusForbidden, "your linked account is disabled")
			return
		}
		s.store.RefreshDiscordUsername(du.ID, du.Username, s.now())
		_ = s.store.UpdateUserLogin(boundUser.ID, s.now())
		userDisplay := boundUser.Username
		if boundUser.CharacterName != "" {
			userDisplay = boundUser.CharacterName
		}
		if err := s.setSessionCookie(w, r, domain.SessionClaims{
			Subject:      fmt.Sprintf("user:%d", boundUser.ID),
			UserID:       boundUser.ID,
			Username:     boundUser.Username,
			Role:         boundUser.Role,
			Name:         userDisplay,
			TokenVersion: boundUser.SessionVersion,
		}); err != nil {
			writeError(w, http.StatusInternalServerError, "session error")
			return
		}
		http.Redirect(w, r, "/", http.StatusFound)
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

	inviteCookieVal := ""
	if ic, ierr := r.Cookie("cl_oauth_invite"); ierr == nil {
		inviteCookieVal = strings.TrimSpace(ic.Value)
	}
	http.SetCookie(w, &http.Cookie{
		Name:     "cl_oauth_invite",
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   s.isHTTPS(r),
		MaxAge:   -1,
	})
	if role == "" && inviteCookieVal != "" {
		if expectedCode, err := s.store.GetInviteCode(); err == nil && expectedCode != "" {
			gotSum := sha256.Sum256([]byte(inviteCookieVal))
			expSum := sha256.Sum256([]byte(expectedCode))
			if subtle.ConstantTimeCompare(gotSum[:], expSum[:]) == 1 {
				suffix := du.ID
				if len(suffix) > 6 {
					suffix = suffix[len(suffix)-6:]
				}
				baseHandle := domain.SlugifyFC(du.Username)
				baseHandle = strings.ReplaceAll(baseHandle, "-", "_")
				if len(baseHandle) < 3 {
					baseHandle = "discord"
				}
				if len(baseHandle) > 20 {
					baseHandle = baseHandle[:20]
				}
				uname := fmt.Sprintf("%s_%s", baseHandle, suffix)
				randPw, _ := domain.GenerateRandomHex(24)
				pwHash, herr := domain.HashPassword(randPw)
				if herr == nil {
					if created, cerr := s.store.CreateUser(uname, pwHash, displayName, "member", s.now()); cerr == nil {
						_, _ = s.store.SetUserDiscordBinding(created.ID, du.ID, du.Username, s.now())
						if err := s.setSessionCookie(w, r, domain.SessionClaims{
							Subject:      fmt.Sprintf("user:%d", created.ID),
							UserID:       created.ID,
							Username:     created.Username,
							Role:         created.Role,
							Name:         displayName,
							TokenVersion: created.SessionVersion,
						}); err != nil {
							writeError(w, http.StatusInternalServerError, "session error")
							return
						}
						http.Redirect(w, r, "/", http.StatusFound)
						return
					}
				}
			}
		}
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
	settings, err := s.fcStore(r).GetSettings()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load settings")
		return
	}
	writeJSON(w, http.StatusOK, settings)
}

func (s *Server) handleUpdateSettings(w http.ResponseWriter, r *http.Request) {
	var in domain.SettingsUpdateRequest
	if status, err := decodeJSON(w, r, &in, 64<<10); err != nil {
		writeError(w, status, err.Error())
		return
	}
	fcStore := s.fcStore(r)
	cur, err := fcStore.GetSettings()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load settings")
		return
	}
	if in.ApplyPreset != nil && *in.ApplyPreset && in.Preset != nil {
		if err := domain.ApplyPreset(&cur, *in.Preset); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	} else if in.Preset != nil {
		if !domain.ValidPreset(*in.Preset) {
			writeError(w, http.StatusBadRequest, "invalid management preset")
			return
		}
		cur.Preset = strings.ToLower(strings.TrimSpace(*in.Preset))
	}
	if in.FCGameID != nil {
		if utf8.RuneCountInString(strings.TrimSpace(*in.FCGameID)) > 64 {
			writeError(w, http.StatusBadRequest, "fc_game_id must be at most 64 characters")
			return
		}
		cur.FCGameID = strings.TrimSpace(*in.FCGameID)
	}
	if in.FCName != nil {
		if utf8.RuneCountInString(strings.TrimSpace(*in.FCName)) > 80 {
			writeError(w, http.StatusBadRequest, "fc_name must be at most 80 characters")
			return
		}
		cur.FCName = *in.FCName
	}
	if in.World != nil {
		if utf8.RuneCountInString(strings.TrimSpace(*in.World)) > 80 {
			writeError(w, http.StatusBadRequest, "world must be at most 80 characters")
			return
		}
		cur.World = *in.World
	}
	if in.PublicReadOnly != nil {
		cur.PublicReadOnly = *in.PublicReadOnly
	}
	if in.PrivacyMode != nil {
		if !domain.ValidPrivacyMode(*in.PrivacyMode) {
			writeError(w, http.StatusBadRequest, "invalid privacy_mode")
			return
		}
		cur.PrivacyMode = strings.ToLower(strings.TrimSpace(*in.PrivacyMode))
	}
	if in.SavingsGoalName != nil {
		if utf8.RuneCountInString(strings.TrimSpace(*in.SavingsGoalName)) > 80 {
			writeError(w, http.StatusBadRequest, "savings_goal_name must be at most 80 characters")
			return
		}
		cur.SavingsGoalName = *in.SavingsGoalName
	}
	if in.SavingsGoalGil != nil {
		if *in.SavingsGoalGil < 0 || *in.SavingsGoalGil > 100_000_000_000 {
			writeError(w, http.StatusBadRequest, "savings_goal_gil must be between 0 and 100,000,000,000")
			return
		}
		cur.SavingsGoalGil = *in.SavingsGoalGil
	}
	if in.EnableMemberBanking != nil {
		cur.EnableMemberBanking = *in.EnableMemberBanking
	}
	if in.EnableWithdrawals != nil {
		cur.EnableWithdrawals = *in.EnableWithdrawals
	}
	if in.EnableMemberShares != nil {
		cur.EnableMemberShares = *in.EnableMemberShares
	}
	if in.EnableSubmarines != nil {
		cur.EnableSubmarines = *in.EnableSubmarines
	}
	if in.EnableSubmissions != nil {
		cur.EnableSubmissions = *in.EnableSubmissions
	}
	if in.EnableWatchlist != nil {
		cur.EnableWatchlist = *in.EnableWatchlist
	}
	if in.EnableChestAudits != nil {
		cur.EnableChestAudits = *in.EnableChestAudits
	}
	if in.EnableBalanceChart != nil {
		cur.EnableBalanceChart = *in.EnableBalanceChart
	}
	if in.EnableExpenseChart != nil {
		cur.EnableExpenseChart = *in.EnableExpenseChart
	}
	if in.ShowWorkshopROI != nil {
		cur.ShowWorkshopROI = *in.ShowWorkshopROI
	}
	if in.MemberDirectSubmit != nil {
		cur.MemberDirectSubmit = *in.MemberDirectSubmit
	}
	if in.RequireWithdrawalApproval != nil {
		cur.RequireWithdrawalApproval = *in.RequireWithdrawalApproval
	}
	if in.AutoLogVoyageIncome != nil {
		cur.AutoLogVoyageIncome = *in.AutoLogVoyageIncome
	}
	if in.DeltaAutoAuditMode != nil {
		if !domain.ValidDeltaAutoAuditMode(*in.DeltaAutoAuditMode) {
			writeError(w, http.StatusBadRequest, "invalid delta_auto_audit_mode")
			return
		}
		cur.DeltaAutoAuditMode = strings.ToLower(strings.TrimSpace(*in.DeltaAutoAuditMode))
	}
	if in.LowMRMThreshold != nil {
		cur.LowMRMThreshold = *in.LowMRMThreshold
	}
	if in.LowCeruleumThreshold != nil {
		cur.LowCeruleumThreshold = *in.LowCeruleumThreshold
	}
	updated, err := fcStore.UpdateSettings(cur)
	if err != nil {
		if errors.Is(err, db.ErrConflict) {
			writeError(w, http.StatusConflict, "another free company workspace already uses that in-game FC ID")
			return
		}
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
		FCID  *int64 `json:"fc_id,omitempty"`
	}
	if status, err := decodeJSON(w, r, &req, 64<<10); err != nil {
		writeError(w, status, err.Error())
		return
	}
	if utf8.RuneCountInString(strings.TrimSpace(req.Label)) > 80 {
		writeError(w, http.StatusBadRequest, "label must be at most 80 characters")
		return
	}
	targetFC := getAuth(r).ActiveFCID
	if req.FCID != nil {
		if *req.FCID < 0 {
			writeError(w, http.StatusBadRequest, "fc_id must be 0 (all FCs) or a valid FC ID")
			return
		}
		if *req.FCID > 0 {
			if _, err := s.store.GetFCByID(*req.FCID); err != nil {
				writeError(w, http.StatusBadRequest, "free company workspace not found")
				return
			}
		}
		targetFC = *req.FCID
	}
	rec, plaintext, err := s.store.CreateAPIKey(req.Label, req.Scope, s.now(), targetFC)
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
	items, err := s.fcStore(r).ListWebhooks()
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
	if status, err := decodeJSON(w, r, &req, 64<<10); err != nil {
		writeError(w, status, err.Error())
		return
	}
	ep, err := s.fcStore(r).CreateWebhook(req.Name, req.URL, req.NotifyOnAudit, req.NotifyOnTx, req.NotifyOnDelta, req.MinDeltaGil, req.NotifyOnSubReturn, s.now())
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
	if err := s.fcStore(r).DeleteWebhook(id); err != nil {
		writeError(w, http.StatusNotFound, "webhook not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
