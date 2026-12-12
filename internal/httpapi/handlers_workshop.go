package httpapi

import (
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/raydenhui/CompanyLedger-Server/internal/domain"
)

func (s *Server) handleListAudits(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	items, err := s.store.ListChestAudits(limit)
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
	authCtx := getAuth(r)
	if req.Source == "" && authCtx.AuthType == "api_key" {
		if authCtx.KeyScope == domain.ScopeDiscordBot {
			req.Source = "discord"
		} else {
			req.Source = "plugin"
		}
	}
	saved, err := s.store.RecordChestAudit(req, authCtx.Name, s.now())
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if settings, serr := s.store.GetSettings(); serr == nil {
		if hooks, werr := s.store.ListWebhooks(); werr == nil && len(hooks) > 0 {
			s.dispatcher.NotifyAudit(settings.FCName, hooks, saved)
		}
	}
	writeJSON(w, http.StatusCreated, saved)
}

func (s *Server) handleListDeltas(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	items, err := s.store.ListGilDeltas(limit)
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
	authCtx := getAuth(r)
	saved, created, err := s.store.RecordGilDelta(req, authCtx.Name, s.now())
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if created {
		if settings, serr := s.store.GetSettings(); serr == nil {
			if hooks, werr := s.store.ListWebhooks(); werr == nil && len(hooks) > 0 {
				s.dispatcher.NotifyDelta(settings.FCName, hooks, saved)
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
	txs, err := s.store.ListOrderedTransactions()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to compute submarine ROI")
		return
	}
	fleet, err := s.store.ListSubmarines()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load fleet")
		return
	}
	stock, err := s.store.LatestStockSnapshot()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load stock")
		return
	}
	voyages, err := s.store.ListVoyages(20)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load voyages")
		return
	}

	now := s.now()
	writeJSON(w, http.StatusOK, domain.SubmarinesResponse{
		ServerTime:     now.Format(time.RFC3339),
		ServerTimeUnix: now.Unix(),
		ROI:            domain.ComputeSubmarineROI(txs),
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
	authCtx := getAuth(r)
	newVoyages, stockSaved, err := s.store.SyncSubmarines(req, authCtx.Name, s.now())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to sync submarine telemetry")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":                 true,
		"fleet_slots_synced": len(req.Fleet),
		"new_voyages":        newVoyages,
		"stock_snapshot":     stockSaved,
	})
}

func (s *Server) handleListVoyages(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	items, err := s.store.ListVoyages(limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load voyages")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}
