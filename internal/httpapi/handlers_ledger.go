package httpapi

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/raydenhui/CompanyLedger-Server/internal/db"
	"github.com/raydenhui/CompanyLedger-Server/internal/domain"
)

func (s *Server) handleOverview(w http.ResponseWriter, r *http.Request) {
	settings, err := s.store.GetSettings()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load settings")
		return
	}
	txs, err := s.store.ListOrderedTransactions()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load transactions")
		return
	}
	audit, err := s.store.LatestChestAudit()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load audit")
		return
	}
	ov := domain.ComputeOverview(settings, txs, audit)
	if settings.EnableSubmissions {
		if cnt, cerr := s.store.CountPendingSubmissions(); cerr == nil {
			ov.PendingSubmissionsCount = cnt
		}
	}
	writeJSON(w, http.StatusOK, ov)
}

func (s *Server) handleListMembers(w http.ResponseWriter, r *http.Request) {
	settings, err := s.store.GetSettings()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load settings")
		return
	}
	roster, err := s.store.ListMembers()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load members")
		return
	}
	txs, err := s.store.ListOrderedTransactions()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load transactions")
		return
	}
	writeJSON(w, http.StatusOK, domain.ComputeMembersAndLoans(roster, txs, settings.DefaultLoanDailyBps, s.now()))
}

func (s *Server) handleUpsertMember(w http.ResponseWriter, r *http.Request) {
	var req struct {
		CharacterName string `json:"character_name"`
		DiscordUserID string `json:"discord_user_id"`
		Role          string `json:"role"`
		IsActive      *bool  `json:"is_active"`
	}
	if status, err := decodeJSON(w, r, &req, 64<<10); err != nil {
		writeError(w, status, err.Error())
		return
	}
	authCtx := getAuth(r)
	cleanRole := strings.ToLower(strings.TrimSpace(req.Role))
	if authCtx.Role == "officer" {
		if cleanRole == "admin" {
			writeError(w, http.StatusForbidden, "only admin can assign admin role")
			return
		}
		if existing, gerr := s.store.GetMemberByName(req.CharacterName); gerr == nil && existing != nil && existing.Role == "admin" {
			writeError(w, http.StatusForbidden, "only admin can modify an admin member")
			return
		}
	}
	active := true
	if req.IsActive != nil {
		active = *req.IsActive
	}
	m, err := s.store.UpsertMember(req.CharacterName, req.DiscordUserID, req.Role, active, s.now())
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, m)
}

func (s *Server) handleDeleteMember(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "invalid id")
		return
	}
	target, err := s.store.GetMemberByID(id)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			writeError(w, http.StatusNotFound, "member not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to load member")
		return
	}
	authCtx := getAuth(r)
	if authCtx.Role == "officer" && target.Role == "admin" {
		writeError(w, http.StatusForbidden, "only admin can delete an admin member")
		return
	}
	if err := s.store.DeleteMember(id); err != nil {
		if errors.Is(err, db.ErrNotFound) {
			writeError(w, http.StatusNotFound, "member not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to delete member")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleListTransactions(w http.ResponseWriter, r *http.Request) {
	ordered, err := s.store.ListOrderedTransactions()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load transactions")
		return
	}

	q := r.URL.Query()
	kindFilter := strings.ToLower(strings.TrimSpace(q.Get("kind")))
	scopeFilter := strings.ToLower(strings.TrimSpace(q.Get("scope")))
	catFilter := strings.ToLower(strings.TrimSpace(q.Get("category")))
	search := strings.ToLower(strings.TrimSpace(q.Get("q")))
	sinceID, _ := strconv.ParseInt(q.Get("since_id"), 10, 64)
	limit, _ := strconv.Atoi(q.Get("limit"))
	offset, _ := strconv.Atoi(q.Get("offset"))
	order := strings.ToLower(strings.TrimSpace(q.Get("order")))
	if limit <= 0 || limit > 1000 {
		limit = 200
	}
	if offset < 0 {
		offset = 0
	}

	var filtered []domain.Transaction
	for _, tx := range ordered {
		if sinceID > 0 && tx.ID <= sinceID {
			continue
		}
		if kindFilter != "" && strings.ToLower(tx.Kind) != kindFilter {
			continue
		}
		if scopeFilter != "" && strings.ToLower(tx.Scope) != scopeFilter {
			continue
		}
		if catFilter != "" && !strings.Contains(strings.ToLower(tx.Category), catFilter) {
			continue
		}
		if search != "" {
			hay := strings.ToLower(tx.MemberName + " " + tx.Category + " " + tx.Details + " " + tx.TxDate)
			if !strings.Contains(hay, search) {
				continue
			}
		}
		filtered = append(filtered, tx)
	}

	// Default newest-first unless order=asc or since_id>0
	if order != "asc" && sinceID == 0 {
		for i, j := 0, len(filtered)-1; i < j; i, j = i+1, j-1 {
			filtered[i], filtered[j] = filtered[j], filtered[i]
		}
	}

	total := len(filtered)
	if offset >= total {
		writeJSON(w, http.StatusOK, map[string]any{"items": []domain.Transaction{}, "total": total})
		return
	}
	end := offset + limit
	if end > total {
		end = total
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"items": filtered[offset:end],
		"total": total,
	})
}

func (s *Server) handleCreateTransaction(w http.ResponseWriter, r *http.Request) {
	var req domain.TransactionCreateRequest
	if status, err := decodeJSON(w, r, &req, 256<<10); err != nil {
		writeError(w, status, err.Error())
		return
	}
	authCtx := getAuth(r)
	actor := authCtx.Name
	if req.Source == "" && authCtx.AuthType == "api_key" {
		if authCtx.KeyScope == domain.ScopeDiscordBot {
			req.Source = "discord"
		} else {
			req.Source = "plugin"
		}
	}
	if authCtx.AuthType == "api_key" && authCtx.KeyScope == domain.ScopeDiscordBot && strings.TrimSpace(req.CreatedBy) != "" {
		cleanActor, cerr := domain.ValidateCharacterName(req.CreatedBy, false)
		if cerr != nil {
			writeError(w, http.StatusBadRequest, cerr.Error())
			return
		}
		if cleanActor != "" {
			actor = cleanActor
		}
	}

	tx, err := domain.NormalizeTransaction(req, actor, s.now())
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	saved, err := s.store.CreateTransaction(tx, req.DeltaID)
	if err != nil {
		if errors.Is(err, db.ErrInsufficientBalance) {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to save transaction")
		return
	}

	// Compute running chest balance for response
	if ordered, oerr := s.store.ListOrderedTransactions(); oerr == nil {
		for _, item := range ordered {
			if item.ID == saved.ID {
				saved.ChestBalance = item.ChestBalance
				break
			}
		}
	}

	if settings, serr := s.store.GetSettings(); serr == nil {
		if hooks, werr := s.store.ListWebhooks(); werr == nil && len(hooks) > 0 {
			s.dispatcher.NotifyTransaction(settings.FCName, hooks, saved)
		}
	}

	writeJSON(w, http.StatusCreated, saved)
}

func (s *Server) handleUpdateTransaction(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "invalid id")
		return
	}
	var req domain.TransactionCreateRequest
	if status, err := decodeJSON(w, r, &req, 256<<10); err != nil {
		writeError(w, status, err.Error())
		return
	}
	authCtx := getAuth(r)
	norm, err := domain.NormalizeTransaction(req, authCtx.Name, s.now())
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	updated, err := s.store.UpdateTransaction(id, norm, authCtx.Name, s.now())
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			writeError(w, http.StatusNotFound, "transaction not found")
			return
		}
		if errors.Is(err, db.ErrInsufficientBalance) {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to update transaction")
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

func (s *Server) handleDeleteTransaction(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "invalid id")
		return
	}
	if err := s.store.DeleteTransaction(id); err != nil {
		if errors.Is(err, db.ErrNotFound) {
			writeError(w, http.StatusNotFound, "transaction not found")
			return
		}
		if errors.Is(err, db.ErrInsufficientBalance) {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to delete transaction")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
