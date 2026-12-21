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
	fcStore := s.fcStore(r)
	authCtx := getAuth(r)
	settings, err := fcStore.GetSettings()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load settings")
		return
	}
	txs, err := fcStore.ListOrderedTransactions()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load transactions")
		return
	}
	audit, err := fcStore.LatestChestAudit()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load audit")
		return
	}
	categories, _ := fcStore.ListCategories(true)
	funds, _ := fcStore.ListBudgetFunds()

	ov := domain.ComputeOverviewWithCategories(settings, txs, audit, categories, funds)
	if settings.EnableSubmissions {
		if cnt, cerr := fcStore.CountPendingSubmissions(); cerr == nil {
			ov.PendingSubmissionsCount = cnt
		}
	}
	if isRestrictedViewer(authCtx) && settings.PrivacyMode == domain.PrivacyOfficersOnly {
		redactedFunds := make([]domain.BudgetFund, len(ov.BudgetFunds))
		for i, f := range ov.BudgetFunds {
			redactedFunds[i] = domain.BudgetFund{
				ID:              f.ID,
				FCID:            f.FCID,
				Name:            f.Name,
				TargetGil:       f.TargetGil,
				Mode:            f.Mode,
				SortOrder:       f.SortOrder,
				ProgressPercent: f.ProgressPercent,
			}
		}
		writeJSON(w, http.StatusOK, domain.OverviewResponse{
			FCID:            ov.FCID,
			Slug:            ov.Slug,
			FCName:          ov.FCName,
			World:           ov.World,
			Preset:          ov.Preset,
			PrivacyMode:     ov.PrivacyMode,
			Redacted:        true,
			SavingsGoalName: ov.SavingsGoalName,
			SavingsGoalGil:  ov.SavingsGoalGil,
			Modules:         ov.Modules,
			BudgetFunds:     redactedFunds,
			ExpenseBreakdown: []domain.ExpenseBreakdownItem{},
			BalanceHistory:   []domain.BalancePoint{},
		})
		return
	}
	writeJSON(w, http.StatusOK, ov)
}

func (s *Server) handleListMembers(w http.ResponseWriter, r *http.Request) {
	fcStore := s.fcStore(r)
	authCtx := getAuth(r)
	settings, err := fcStore.GetSettings()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load settings")
		return
	}
	if isRestrictedViewer(authCtx) && settings.PrivacyMode == domain.PrivacyOfficersOnly {
		writeError(w, http.StatusForbidden, "member roster is visible to officers only")
		return
	}
	roster, err := fcStore.ListMembers()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load members")
		return
	}
	txs, err := fcStore.ListOrderedTransactions()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load transactions")
		return
	}
	computed := domain.ComputeMembers(roster, txs)
	if isRestrictedViewer(authCtx) && settings.PrivacyMode == domain.PrivacyPrivateMembers {
		ownName := strings.TrimSpace(authCtx.CharacterName)
		if ownName == "" {
			ownName = strings.TrimSpace(authCtx.Name)
		}
		mine := []domain.MemberFinancialSummary{}
		total := domain.MemberFinancialSummary{Name: "TOTAL", LastDeposit: "-"}
		for _, m := range computed.Members {
			if ownName != "" && strings.EqualFold(m.Name, ownName) {
				mine = append(mine, m)
				total = m
				total.Name = "TOTAL"
				break
			}
		}
		writeJSON(w, http.StatusOK, domain.MembersResponse{Total: total, Members: mine})
		return
	}
	writeJSON(w, http.StatusOK, computed)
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
	fcStore := s.fcStore(r)
	authCtx := getAuth(r)
	cleanRole := strings.ToLower(strings.TrimSpace(req.Role))
	if authCtx.Role == "officer" {
		if cleanRole == "admin" {
			writeError(w, http.StatusForbidden, "only admin can assign admin role")
			return
		}
		if existing, gerr := fcStore.GetMemberByName(req.CharacterName); gerr == nil && existing != nil && existing.Role == "admin" {
			writeError(w, http.StatusForbidden, "only admin can modify an admin member")
			return
		}
	}
	active := true
	if req.IsActive != nil {
		active = *req.IsActive
	}
	m, err := fcStore.UpsertMember(req.CharacterName, req.DiscordUserID, req.Role, active, s.now())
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
	fcStore := s.fcStore(r)
	target, err := fcStore.GetMemberByID(id)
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
	if err := fcStore.DeleteMember(id); err != nil {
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
	fcStore := s.fcStore(r)
	authCtx := getAuth(r)
	settings, err := fcStore.GetSettings()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load settings")
		return
	}
	if isRestrictedViewer(authCtx) && settings.PrivacyMode == domain.PrivacyOfficersOnly {
		writeError(w, http.StatusForbidden, "ledger transactions are visible to officers only")
		return
	}
	ordered, err := fcStore.ListOrderedTransactions()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load transactions")
		return
	}
	restrictedPrivate := isRestrictedViewer(authCtx) && settings.PrivacyMode == domain.PrivacyPrivateMembers
	ownName := strings.TrimSpace(authCtx.CharacterName)
	if ownName == "" {
		ownName = strings.TrimSpace(authCtx.Name)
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
		if restrictedPrivate && (tx.Kind == "deposit" || tx.Kind == "withdrawal") {
			if ownName == "" || !strings.EqualFold(strings.TrimSpace(tx.MemberName), ownName) {
				continue
			}
		}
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

	fcStore := s.fcStore(r)
	settings, serr := fcStore.GetSettings()
	normKind := strings.ToLower(strings.TrimSpace(req.Kind))
	if serr == nil && (normKind == "withdrawal" || normKind == "withdraw") &&
		(!settings.EnableMemberBanking || !settings.EnableWithdrawals) {
		writeError(w, http.StatusBadRequest, "member withdrawals are disabled by this free company's settings")
		return
	}

	tx, err := domain.NormalizeTransaction(req, actor, s.now())
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	saved, err := fcStore.CreateTransaction(tx, req.DeltaID)
	if err != nil {
		if errors.Is(err, db.ErrInsufficientBalance) {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to save transaction")
		return
	}

	// Compute running chest balance for response
	if ordered, oerr := fcStore.ListOrderedTransactions(); oerr == nil {
		for _, item := range ordered {
			if item.ID == saved.ID {
				saved.ChestBalance = item.ChestBalance
				break
			}
		}
	}

	if serr == nil {
		if hooks, werr := fcStore.ListWebhooks(); werr == nil && len(hooks) > 0 {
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
	fcStore := s.fcStore(r)
	if settings, serr := fcStore.GetSettings(); serr == nil {
		normKind := strings.ToLower(strings.TrimSpace(req.Kind))
		if (normKind == "withdrawal" || normKind == "withdraw") &&
			(!settings.EnableMemberBanking || !settings.EnableWithdrawals) {
			writeError(w, http.StatusBadRequest, "member withdrawals are disabled by this free company's settings")
			return
		}
	}
	authCtx := getAuth(r)
	norm, err := domain.NormalizeTransaction(req, authCtx.Name, s.now())
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	updated, err := fcStore.UpdateTransaction(id, norm, authCtx.Name, s.now())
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
	if err := s.fcStore(r).DeleteTransaction(id); err != nil {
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
