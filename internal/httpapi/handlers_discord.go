package httpapi

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/raydenhui/CompanyLedger-Server/internal/db"
	"github.com/raydenhui/CompanyLedger-Server/internal/domain"
)

const discordLinkCodeTTL = 10 * time.Minute

func (s *Server) handleCreateDiscordLinkCode(w http.ResponseWriter, r *http.Request) {
	authCtx := getAuth(r)
	if authCtx.Subject != "admin" && authCtx.UserID <= 0 {
		writeError(w, http.StatusBadRequest, "discord linking is only supported for local server accounts")
		return
	}
	if ok, retry := s.authLimiter.Allow("dlink_gen:"+authCtx.Subject, s.now()); !ok {
		writeRateLimitError(w, retry)
		return
	}
	code, expiresAt, err := s.store.CreateDiscordLinkCode(authCtx.Subject, authCtx.UserID, discordLinkCodeTTL, s.now())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to create discord link code")
		return
	}
	writeJSON(w, http.StatusCreated, domain.DiscordLinkCodeResponse{
		Code:             code,
		ExpiresAt:        expiresAt.Format(time.RFC3339),
		ExpiresInSeconds: int(discordLinkCodeTTL.Seconds()),
		Command:          "/fc link " + code,
	})
}

func (s *Server) handleDeleteOwnDiscordLink(w http.ResponseWriter, r *http.Request) {
	authCtx := getAuth(r)
	if authCtx.Subject != "admin" && authCtx.UserID <= 0 {
		writeError(w, http.StatusBadRequest, "discord linking is only supported for local server accounts")
		return
	}
	if err := s.store.UnlinkDiscordBySubject(authCtx.Subject, authCtx.UserID, s.now()); err != nil {
		if errors.Is(err, db.ErrNotFound) {
			writeError(w, http.StatusNotFound, "account not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to unlink discord account")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleDiscordClaimLink(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Code            string `json:"code"`
		DiscordUserID   string `json:"discord_user_id"`
		DiscordUsername string `json:"discord_username"`
	}
	if status, err := decodeJSON(w, r, &req, 16<<10); err != nil {
		writeError(w, status, err.Error())
		return
	}
	cleanID, err := domain.ValidateDiscordUserID(req.DiscordUserID, true)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if ok, retry := s.authLimiter.Allow("dlink_claim:"+cleanID, s.now()); !ok {
		writeRateLimitError(w, retry)
		return
	}

	profile, err := s.store.ClaimDiscordLinkCode(req.Code, cleanID, req.DiscordUsername, s.now())
	if err != nil {
		switch {
		case errors.Is(err, db.ErrNotFound):
			writeError(w, http.StatusNotFound, "invalid or already used discord link code")
		case errors.Is(err, db.ErrExpired):
			writeError(w, http.StatusBadRequest, "discord link code has expired")
		case errors.Is(err, db.ErrConflict):
			writeError(w, http.StatusConflict, "discord account is already linked to another server profile")
		default:
			writeError(w, http.StatusBadRequest, err.Error())
		}
		return
	}
	writeJSON(w, http.StatusOK, profile)
}

func (s *Server) handleDiscordUnlinkByID(w http.ResponseWriter, r *http.Request) {
	cleanID, err := domain.ValidateDiscordUserID(r.PathValue("discord_user_id"), true)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	profile, err := s.store.UnlinkDiscordByDiscordID(cleanID, s.now())
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			writeError(w, http.StatusNotFound, "discord account is not linked to any profile")
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to unlink discord account")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"profile": profile,
	})
}

func (s *Server) handleDiscordGetProfile(w http.ResponseWriter, r *http.Request) {
	cleanID, err := domain.ValidateDiscordUserID(r.PathValue("discord_user_id"), true)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	profile, err := s.store.FindProfileByDiscordID(cleanID)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			writeError(w, http.StatusNotFound, "discord account is not linked to any profile")
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to look up linked profile")
		return
	}

	charName := strings.TrimSpace(profile.CharacterName)
	if charName == "" {
		charName = strings.TrimSpace(profile.Username)
	}
	if summary, serr := s.buildSelfSummaryForFC(getAuth(r).ActiveFCID, charName, profile.UserID); serr == nil {
		profile.Summary = &summary
	}
	writeJSON(w, http.StatusOK, profile)
}

func (s *Server) handleDiscordCreateSubmission(w http.ResponseWriter, r *http.Request) {
	fcStore := s.fcStore(r)
	settings, err := fcStore.GetSettings()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load settings")
		return
	}
	if !settings.EnableSubmissions {
		writeError(w, http.StatusForbidden, "member submissions are disabled")
		return
	}

	var req struct {
		DiscordUserID  string `json:"discord_user_id"`
		Kind           string `json:"kind"`
		Scope          string `json:"scope,omitempty"`
		Category       string `json:"category,omitempty"`
		MemberName     string `json:"member_name,omitempty"`
		AmountGil     int64  `json:"amount_gil"`
		TxDate        string `json:"tx_date,omitempty"`
		Details       string `json:"details,omitempty"`
	}
	if status, err := decodeJSON(w, r, &req, 64<<10); err != nil {
		writeError(w, status, err.Error())
		return
	}
	cleanID, err := domain.ValidateDiscordUserID(req.DiscordUserID, true)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	profile, err := s.store.FindProfileByDiscordID(cleanID)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			writeError(w, http.StatusNotFound, "discord account is not linked to any profile")
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to look up linked profile")
		return
	}
	if !profile.IsActive {
		writeError(w, http.StatusForbidden, "linked server account is disabled")
		return
	}

	actorName := strings.TrimSpace(profile.CharacterName)
	if actorName == "" {
		actorName = strings.TrimSpace(profile.Username)
	}
	if actorName == "" {
		actorName = strings.TrimSpace(profile.DiscordUsername)
	}
	if actorName == "" {
		actorName = "Discord Member"
	}

	isOfficer := profile.Role == "admin" || profile.Role == "officer"
	if !isOfficer && !settings.MemberDirectSubmit {
		writeError(w, http.StatusForbidden, "member submissions are disabled")
		return
	}
	normKind := strings.ToLower(strings.TrimSpace(req.Kind))
	if (normKind == "withdrawal" || normKind == "withdraw") &&
		(!settings.EnableMemberBanking || !settings.EnableWithdrawals) {
		writeError(w, http.StatusBadRequest, "member withdrawals are disabled by this free company's settings")
		return
	}
	memberName := strings.TrimSpace(req.MemberName)
	if !isOfficer && (normKind == "withdrawal" || normKind == "withdraw") {
		if memberName != "" && !strings.EqualFold(memberName, actorName) {
			writeError(w, http.StatusForbidden, "members can only submit withdrawals for their own character")
			return
		}
	}
	if memberName == "" {
		memberName = actorName
	}

	txReq := domain.TransactionCreateRequest{
		Kind:       req.Kind,
		Scope:      req.Scope,
		Category:   req.Category,
		MemberName: memberName,
		AmountGil:  req.AmountGil,
		TxDate:     req.TxDate,
		Details:    req.Details,
		Source:     "discord",
	}
	norm, err := domain.NormalizeTransaction(txReq, actorName, s.now())
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	saved, err := fcStore.CreateSubmission(profile.UserID, actorName, norm, s.now())
	if err != nil {
		if errors.Is(err, db.ErrInsufficientBalance) {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to save submission")
		return
	}
	if hooks, werr := fcStore.ListWebhooks(); werr == nil && len(hooks) > 0 {
		s.dispatcher.NotifySubmission(settings.FCName, hooks, saved)
	}
	writeJSON(w, http.StatusCreated, saved)
}
