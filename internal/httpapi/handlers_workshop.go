package httpapi

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/raydenhui/CompanyLedger-Server/internal/domain"
)

func (s *Server) handleListAudits(w http.ResponseWriter, r *http.Request) {
	fcStore := s.fcStore(r)
	if settings, serr := fcStore.GetSettings(); serr == nil &&
		isRestrictedViewer(getAuth(r)) && settings.PrivacyMode == domain.PrivacyOfficersOnly {
		writeError(w, http.StatusForbidden, "chest audits are visible to officers only")
		return
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	items, err := fcStore.ListChestAudits(limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list audits")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) handleCreateAudit(w http.ResponseWriter, r *http.Request) {
	var req domain.ChestAuditCreateRequest
	if status, err := decodeJSON(w, r, &req, 64<<10); err != nil {
		writeError(w, status, err.Error())
		return
	}
	if utf8.RuneCountInString(strings.TrimSpace(req.Notes)) > 500 {
		writeError(w, http.StatusBadRequest, "notes cannot exceed 500 characters")
		return
	}
	fcStore := s.fcStore(r)
	authCtx := getAuth(r)
	if req.Source == "" && authCtx.AuthType == "api_key" {
		if authCtx.KeyScope == domain.ScopeDiscordBot {
			req.Source = "discord"
		} else {
			req.Source = "plugin"
		}
	}
	saved, err := fcStore.RecordChestAudit(req, authCtx.Name, s.now())
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if settings, serr := fcStore.GetSettings(); serr == nil {
		if hooks, werr := fcStore.ListWebhooks(); werr == nil && len(hooks) > 0 {
			s.dispatcher.NotifyAudit(settings.FCName, hooks, saved)
		}
	}
	writeJSON(w, http.StatusCreated, saved)
}

func (s *Server) handleListDeltas(w http.ResponseWriter, r *http.Request) {
	fcStore := s.fcStore(r)
	if settings, serr := fcStore.GetSettings(); serr == nil &&
		isRestrictedViewer(getAuth(r)) && settings.PrivacyMode == domain.PrivacyOfficersOnly {
		writeError(w, http.StatusForbidden, "chest deltas are visible to officers only")
		return
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	items, err := fcStore.ListGilDeltas(limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list deltas")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) handleCreateDelta(w http.ResponseWriter, r *http.Request) {
	var req domain.GilDeltaCreateRequest
	if status, err := decodeJSON(w, r, &req, 64<<10); err != nil {
		writeError(w, status, err.Error())
		return
	}
	if utf8.RuneCountInString(strings.TrimSpace(req.Note)) > 500 {
		writeError(w, http.StatusBadRequest, "note cannot exceed 500 characters")
		return
	}
	fcStore := s.fcStore(r)
	authCtx := getAuth(r)
	saved, created, err := fcStore.RecordGilDelta(req, authCtx.Name, s.now())
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if created {
		if settings, serr := fcStore.GetSettings(); serr == nil {
			hooks, werr := fcStore.ListWebhooks()
			if werr == nil && len(hooks) > 0 {
				s.dispatcher.NotifyDelta(settings.FCName, hooks, saved)
			}
			if settings.DeltaAutoAuditMode == domain.DeltaModeAutoAudit {
				if aud, aerr := fcStore.RecordChestAudit(domain.ChestAuditCreateRequest{
					ActualGil: saved.NewGil,
					AuditedBy: authCtx.Name,
					Notes:     "Auto-audit from plugin Gil delta",
					Source:    "plugin",
				}, authCtx.Name, s.now()); aerr == nil && werr == nil && len(hooks) > 0 {
					s.dispatcher.NotifyAudit(settings.FCName, hooks, aud)
				}
			}
		}
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	writeJSON(w, status, saved)
}

func (s *Server) handleGetSubmarines(w http.ResponseWriter, r *http.Request) {
	fcStore := s.fcStore(r)
	txs, err := fcStore.ListOrderedTransactions()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to compute submarine ROI")
		return
	}
	categories, _ := fcStore.ListCategories(true)
	fleet, err := fcStore.ListSubmarines()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load fleet")
		return
	}
	stock, err := fcStore.LatestStockSnapshot()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load stock")
		return
	}
	voyages, err := fcStore.ListVoyages(20)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load voyages")
		return
	}

	now := s.now()
	writeJSON(w, http.StatusOK, domain.SubmarinesResponse{
		ServerTime:     now.Format(time.RFC3339),
		ServerTimeUnix: now.Unix(),
		ROI:            domain.ComputeSubmarineROIWithCategories(txs, categories),
		Fleet:          fleet,
		Stock:          stock,
		RecentVoyages:  voyages,
	})
}

func (s *Server) handleSyncSubmarines(w http.ResponseWriter, r *http.Request) {
	var req domain.SubmarineSyncRequest
	if status, err := decodeJSON(w, r, &req, 512<<10); err != nil {
		writeError(w, status, err.Error())
		return
	}
	if len(req.Fleet) > 4 {
		writeError(w, http.StatusBadRequest, "fleet cannot exceed 4 submarines")
		return
	}
	for _, slot := range req.Fleet {
		if utf8.RuneCountInString(strings.TrimSpace(slot.Notes)) > 500 {
			writeError(w, http.StatusBadRequest, "submarine notes cannot exceed 500 characters")
			return
		}
		if len(slot.LastLoot) > 32 {
			writeError(w, http.StatusBadRequest, "last_loot cannot exceed 32 items")
			return
		}
	}
	fcStore := s.fcStore(r)
	authCtx := getAuth(r)
	now := s.now()
	createdVoyages, stockSaved, err := fcStore.SyncSubmarinesDetailed(req, authCtx.Name, now)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to sync submarine telemetry")
		return
	}

	autoLoggedIncome := 0
	if settings, serr := fcStore.GetSettings(); serr == nil && settings.AutoLogVoyageIncome && len(createdVoyages) > 0 {
		cat := fcStore.PrimaryWorkshopIncomeCategory()
		hooks, _ := fcStore.ListWebhooks()
		for _, v := range createdVoyages {
			amt := v.SalvagedAccessoriesGil
			if amt <= 0 {
				continue
			}
			norm, nerr := domain.NormalizeTransaction(domain.TransactionCreateRequest{
				Kind:      "income",
				Category:  cat,
				AmountGil: amt,
				Details:   fmt.Sprintf("Auto-logged Sub %d (%s) route %s salvage", v.SlotIndex, v.SubmarineName, v.RouteCode),
				Source:    "plugin",
			}, authCtx.Name, now)
			if nerr != nil {
				continue
			}
			norm.DedupeKey = fmt.Sprintf("voyage_inc:%d:%d", fcStore.FCID(), v.ID)
			if saved, cerr := fcStore.CreateTransaction(norm, nil); cerr == nil {
				autoLoggedIncome++
				if len(hooks) > 0 {
					s.dispatcher.NotifyTransaction(settings.FCName, hooks, saved)
				}
			}
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"ok":                 true,
		"fleet_slots_synced": len(req.Fleet),
		"new_voyages":        len(createdVoyages),
		"auto_logged_income": autoLoggedIncome,
		"stock_snapshot":     stockSaved,
	})
}

func (s *Server) handleListVoyages(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	items, err := s.fcStore(r).ListVoyages(limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load voyages")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}
