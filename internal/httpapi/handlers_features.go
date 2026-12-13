package httpapi

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/raydenhui/CompanyLedger-Server/internal/db"
	"github.com/raydenhui/CompanyLedger-Server/internal/domain"
)

func (s *Server) handleUpsertSubmarineSlot(w http.ResponseWriter, r *http.Request) {
	slot, err := strconv.Atoi(r.PathValue("slot"))
	if err != nil || slot < 1 || slot > 4 {
		writeError(w, http.StatusBadRequest, "slot must be between 1 and 4")
		return
	}
	var req domain.SubmarineUpsertRequest
	if status, err := decodeJSON(w, r, &req, 64<<10); err != nil {
		writeError(w, status, err.Error())
		return
	}
	saved, err := s.store.UpsertSubmarineSlot(slot, req, s.now())
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleDeleteSubmarineSlot(w http.ResponseWriter, r *http.Request) {
	slot, err := strconv.Atoi(r.PathValue("slot"))
	if err != nil || slot < 1 || slot > 4 {
		writeError(w, http.StatusBadRequest, "slot must be between 1 and 4")
		return
	}
	if err := s.store.DeleteSubmarineSlot(slot); err != nil {
		if errors.Is(err, db.ErrNotFound) {
			writeError(w, http.StatusNotFound, "submarine slot not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to remove submarine slot")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleManualVoyage(w http.ResponseWriter, r *http.Request) {
	slot, err := strconv.Atoi(r.PathValue("slot"))
	if err != nil || slot < 1 || slot > 4 {
		writeError(w, http.StatusBadRequest, "slot must be between 1 and 4")
		return
	}
	var req domain.ManualVoyageRequest
	if status, err := decodeJSON(w, r, &req, 64<<10); err != nil {
		writeError(w, status, err.Error())
		return
	}
	authCtx := getAuth(r)
	voyage, createdTx, err := s.store.RecordManualVoyage(slot, req, authCtx.Name, s.now())
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if createdTx != nil {
		if settings, serr := s.store.GetSettings(); serr == nil {
			if hooks, werr := s.store.ListWebhooks(); werr == nil && len(hooks) > 0 {
				s.dispatcher.NotifyTransaction(settings.FCName, hooks, *createdTx)
			}
		}
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"voyage":      voyage,
		"transaction": createdTx,
	})
}

func (s *Server) handleManualStock(w http.ResponseWriter, r *http.Request) {
	var req domain.ManualStockRequest
	if status, err := decodeJSON(w, r, &req, 64<<10); err != nil {
		writeError(w, status, err.Error())
		return
	}
	authCtx := getAuth(r)
	snap, createdTx, err := s.store.RecordManualStock(req, authCtx.Name, s.now())
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if settings, serr := s.store.GetSettings(); serr == nil {
		if hooks, werr := s.store.ListWebhooks(); werr == nil && len(hooks) > 0 {
			if createdTx != nil {
				s.dispatcher.NotifyTransaction(settings.FCName, hooks, *createdTx)
			}
			if settings.LowMRMThreshold > 0 && snap.TotalMRM < settings.LowMRMThreshold {
				if claimed, cerr := s.store.TryClaimAlertKey(
					"lowmrm:"+strconv.FormatInt(snap.ID, 10)+":"+strconv.Itoa(settings.LowMRMThreshold),
					s.now(),
				); cerr == nil && claimed {
					s.dispatcher.NotifyLowStock(settings.FCName, hooks, snap, settings.LowMRMThreshold)
				}
			}
		}
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"stock":       snap,
		"transaction": createdTx,
	})
}

func (s *Server) handleListSubmissions(w http.ResponseWriter, r *http.Request) {
	authCtx := getAuth(r)
	if !authCtx.Authenticated {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	statusFilter := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("status")))
	isReviewer := authCtx.Role == "admin" || authCtx.Role == "officer" || authCtx.KeyScope == domain.ScopeDiscordBot
	var onlyUserID int64
	if !isReviewer {
		if authCtx.UserID <= 0 {
			writeJSON(w, http.StatusOK, map[string]any{"items": []domain.PendingSubmission{}})
			return
		}
		onlyUserID = authCtx.UserID
	}
	items, err := s.store.ListSubmissions(statusFilter, onlyUserID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load submissions")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) handleCreateSubmission(w http.ResponseWriter, r *http.Request) {
	settings, err := s.store.GetSettings()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load settings")
		return
	}
	if !settings.EnableSubmissions {
		writeError(w, http.StatusForbidden, "member submissions are disabled")
		return
	}
	var req domain.TransactionCreateRequest
	if status, err := decodeJSON(w, r, &req, 64<<10); err != nil {
		writeError(w, status, err.Error())
		return
	}
	authCtx := getAuth(r)
	if strings.TrimSpace(req.MemberName) == "" {
		req.MemberName = authCtx.CharacterName
		if req.MemberName == "" {
			req.MemberName = authCtx.Name
		}
	}
	req.Source = "submission"
	norm, err := domain.NormalizeTransaction(req, authCtx.Name, s.now())
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	saved, err := s.store.CreateSubmission(authCtx.UserID, authCtx.Name, norm, s.now())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to save submission")
		return
	}
	if hooks, werr := s.store.ListWebhooks(); werr == nil && len(hooks) > 0 {
		s.dispatcher.NotifySubmission(settings.FCName, hooks, saved)
	}
	writeJSON(w, http.StatusCreated, saved)
}

func (s *Server) handleApproveSubmission(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "invalid submission id")
		return
	}
	authCtx := getAuth(r)
	src := "web"
	if authCtx.AuthType == "api_key" && authCtx.KeyScope == domain.ScopeDiscordBot {
		src = "discord"
	}
	subm, createdTx, err := s.store.ApproveSubmission(id, authCtx.Name, src, s.now())
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			writeError(w, http.StatusNotFound, "submission not found")
			return
		}
		if errors.Is(err, db.ErrConflict) {
			writeError(w, http.StatusConflict, "submission is no longer pending")
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if settings, serr := s.store.GetSettings(); serr == nil {
		if hooks, werr := s.store.ListWebhooks(); werr == nil && len(hooks) > 0 {
			s.dispatcher.NotifyTransaction(settings.FCName, hooks, createdTx)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"submission":  subm,
		"transaction": createdTx,
	})
}

func (s *Server) handleRejectSubmission(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "invalid submission id")
		return
	}
	var req struct {
		ReviewNote string `json:"review_note"`
	}
	if r.ContentLength > 0 {
		if status, err := decodeJSON(w, r, &req, 16<<10); err != nil {
			writeError(w, status, err.Error())
			return
		}
	}
	authCtx := getAuth(r)
	subm, err := s.store.RejectSubmission(id, authCtx.Name, req.ReviewNote, s.now())
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			writeError(w, http.StatusNotFound, "submission not found")
			return
		}
		if errors.Is(err, db.ErrConflict) {
			writeError(w, http.StatusConflict, "submission is no longer pending")
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, subm)
}

func (s *Server) handleDeleteSubmission(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "invalid submission id")
		return
	}
	authCtx := getAuth(r)
	isOfficer := authCtx.Role == "admin" || authCtx.Role == "officer"
	if err := s.store.DeleteSubmission(id, authCtx.UserID, isOfficer); err != nil {
		if errors.Is(err, db.ErrNotFound) {
			writeError(w, http.StatusNotFound, "submission not found")
			return
		}
		if errors.Is(err, db.ErrConflict) {
			writeError(w, http.StatusForbidden, "cannot delete this submission")
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to delete submission")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleListResources(w http.ResponseWriter, r *http.Request) {
	items, err := s.store.ListResources()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load chest resources")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) handleCreateResource(w http.ResponseWriter, r *http.Request) {
	var req domain.ChestResource
	if status, err := decodeJSON(w, r, &req, 64<<10); err != nil {
		writeError(w, status, err.Error())
		return
	}
	authCtx := getAuth(r)
	saved, err := s.store.UpsertResource(req, authCtx.Name, s.now())
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, saved)
}

func (s *Server) handleUpdateResource(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "invalid resource id")
		return
	}
	var req struct {
		Name           string `json:"name"`
		Category       string `json:"category"`
		Quantity       *int   `json:"quantity,omitempty"`
		DeltaQuantity  int    `json:"delta_quantity,omitempty"`
		TargetQuantity *int   `json:"target_quantity,omitempty"`
		Unit           string `json:"unit"`
		ChestTab       string `json:"chest_tab"`
		Notes          string `json:"notes"`
	}
	if status, err := decodeJSON(w, r, &req, 64<<10); err != nil {
		writeError(w, status, err.Error())
		return
	}
	authCtx := getAuth(r)
	updated, err := s.store.UpdateResource(
		id, req.Name, req.Category, req.Unit, req.ChestTab, req.Notes,
		req.Quantity, req.DeltaQuantity, req.TargetQuantity, authCtx.Name, s.now(),
	)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			writeError(w, http.StatusNotFound, "resource not found")
			return
		}
		if errors.Is(err, db.ErrConflict) {
			writeError(w, http.StatusConflict, "resource name already exists")
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

func (s *Server) handleDeleteResource(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "invalid resource id")
		return
	}
	if err := s.store.DeleteResource(id); err != nil {
		if errors.Is(err, db.ErrNotFound) {
			writeError(w, http.StatusNotFound, "resource not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to delete resource")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleMySummary(w http.ResponseWriter, r *http.Request) {
	authCtx := getAuth(r)
	charName := strings.TrimSpace(authCtx.CharacterName)
	if charName == "" {
		charName = strings.TrimSpace(authCtx.Name)
	}
	settings, err := s.store.GetSettings()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load settings")
		return
	}
	roster, err := s.store.ListMembers()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load roster")
		return
	}
	txs, err := s.store.ListOrderedTransactions()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load transactions")
		return
	}
	computed := domain.ComputeMembersAndLoans(roster, txs, settings.DefaultLoanDailyBps, s.now())

	var mine *domain.MemberFinancialSummary
	for i := range computed.Members {
		if strings.EqualFold(computed.Members[i].Name, charName) {
			m := computed.Members[i]
			mine = &m
			break
		}
	}
	loans := []domain.ActiveLoanSummary{}
	for _, l := range computed.ActiveLoans {
		if strings.EqualFold(l.Member, charName) {
			loans = append(loans, l)
		}
	}
	recent := []domain.Transaction{}
	for i := len(txs) - 1; i >= 0 && len(recent) < 10; i-- {
		if strings.EqualFold(txs[i].MemberName, charName) {
			recent = append(recent, txs[i])
		}
	}

	pendingCount := 0
	if authCtx.UserID > 0 {
		if subms, serr := s.store.ListSubmissions("pending", authCtx.UserID); serr == nil {
			pendingCount = len(subms)
		}
	}

	writeJSON(w, http.StatusOK, domain.CharacterSelfSummary{
		CharacterName:      charName,
		Member:             mine,
		ActiveLoans:        loans,
		RecentTransactions: recent,
		PendingSubmissions: pendingCount,
	})
}

func (s *Server) handleImportLocalBackup(w http.ResponseWriter, r *http.Request) {
	var req domain.LocalBackupImportRequest
	if status, err := decodeJSON(w, r, &req, 8<<20); err != nil {
		writeError(w, status, err.Error())
		return
	}
	authCtx := getAuth(r)
	txImp, audImp, voyImp, skipped, err := s.store.ImportLocalBackup(req, authCtx.Name, s.now())
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"transactions_imported": txImp,
		"audits_imported":       audImp,
		"voyages_imported":      voyImp,
		"skipped":               skipped,
	})
}
