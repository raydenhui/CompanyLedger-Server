package httpapi

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/raydenhui/CompanyLedger-Server/internal/db"
	"github.com/raydenhui/CompanyLedger-Server/internal/domain"
)

func (s *Server) handleListFCs(w http.ResponseWriter, r *http.Request) {
	authCtx, err := s.authenticateRequest(r)
	if err != nil {
		writeError(w, http.StatusUnauthorized, err.Error())
		return
	}
	fcs, err := s.store.ListFCs()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load free companies")
		return
	}
	if authCtx.Authenticated {
		if authCtx.AuthType == "api_key" && authCtx.KeyFCID > 0 {
			filtered := []domain.FCWorkspaceSummary{}
			for _, fc := range fcs {
				if fc.ID == authCtx.KeyFCID {
					filtered = append(filtered, fc)
				}
			}
			writeJSON(w, http.StatusOK, map[string]any{"items": filtered})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"items": fcs})
		return
	}

	publicOnly := []domain.FCWorkspaceSummary{}
	for _, fc := range fcs {
		if fc.PublicReadOnly {
			publicOnly = append(publicOnly, fc)
		}
	}
	if len(publicOnly) == 0 {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": publicOnly})
}

func (s *Server) handleCreateFC(w http.ResponseWriter, r *http.Request) {
	var req struct {
		FCName   string `json:"fc_name"`
		World    string `json:"world"`
		FCGameID string `json:"fc_game_id"`
		Preset   string `json:"preset"`
	}
	if status, err := decodeJSON(w, r, &req, 64<<10); err != nil {
		writeError(w, status, err.Error())
		return
	}
	preset := strings.TrimSpace(req.Preset)
	if preset == "" {
		preset = domain.PresetSimpleTreasury
	}
	created, err := s.store.CreateFC(req.FCName, req.World, req.FCGameID, preset, s.now())
	if err != nil {
		if errors.Is(err, db.ErrConflict) {
			writeError(w, http.StatusConflict, "an FC workspace with that in-game FC ID already exists")
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, created)
}

func (s *Server) handleDeleteFC(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "invalid free company id")
		return
	}
	if err := s.store.DeleteFC(id, s.now()); err != nil {
		if errors.Is(err, db.ErrNotFound) {
			writeError(w, http.StatusNotFound, "free company workspace not found")
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleListCategories(w http.ResponseWriter, r *http.Request) {
	includeArchived := strings.EqualFold(r.URL.Query().Get("include_archived"), "true") ||
		r.URL.Query().Get("include_archived") == "1"
	items, err := s.fcStore(r).ListCategories(includeArchived)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load categories")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) handleCreateCategory(w http.ResponseWriter, r *http.Request) {
	var req domain.FCCategory
	if status, err := decodeJSON(w, r, &req, 32<<10); err != nil {
		writeError(w, status, err.Error())
		return
	}
	created, err := s.fcStore(r).CreateCategory(req)
	if err != nil {
		if errors.Is(err, db.ErrConflict) {
			writeError(w, http.StatusConflict, "category already exists for this type")
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, created)
}

func (s *Server) handleUpdateCategory(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "invalid category id")
		return
	}
	var req struct {
		Name               string `json:"name"`
		IsWorkshopMetric   bool   `json:"is_workshop_metric"`
		Color              string `json:"color"`
		SortOrder          int    `json:"sort_order"`
		IsArchived         bool   `json:"is_archived"`
		RenameTransactions bool   `json:"rename_transactions"`
	}
	if status, err := decodeJSON(w, r, &req, 32<<10); err != nil {
		writeError(w, status, err.Error())
		return
	}
	updated, err := s.fcStore(r).UpdateCategory(id, domain.FCCategory{
		Name:             req.Name,
		IsWorkshopMetric: req.IsWorkshopMetric,
		Color:            req.Color,
		SortOrder:        req.SortOrder,
		IsArchived:       req.IsArchived,
	}, req.RenameTransactions)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			writeError(w, http.StatusNotFound, "category not found")
			return
		}
		if errors.Is(err, db.ErrConflict) {
			writeError(w, http.StatusConflict, "category name already exists for this type")
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

func (s *Server) handleDeleteCategory(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "invalid category id")
		return
	}
	archived, err := s.fcStore(r).DeleteCategory(id)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			writeError(w, http.StatusNotFound, "category not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to delete category")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "archived": archived})
}

func (s *Server) handleListFunds(w http.ResponseWriter, r *http.Request) {
	items, err := s.fcStore(r).ListBudgetFunds()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load budget funds")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) handleCreateFund(w http.ResponseWriter, r *http.Request) {
	var req domain.BudgetFund
	if status, err := decodeJSON(w, r, &req, 32<<10); err != nil {
		writeError(w, status, err.Error())
		return
	}
	created, err := s.fcStore(r).CreateBudgetFund(req, s.now())
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, created)
}

func (s *Server) handleUpdateFund(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "invalid fund id")
		return
	}
	var req domain.BudgetFund
	if status, err := decodeJSON(w, r, &req, 32<<10); err != nil {
		writeError(w, status, err.Error())
		return
	}
	updated, err := s.fcStore(r).UpdateBudgetFund(id, req)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			writeError(w, http.StatusNotFound, "budget fund not found")
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

func (s *Server) handleDeleteFund(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "invalid fund id")
		return
	}
	if err := s.fcStore(r).DeleteBudgetFund(id); err != nil {
		if errors.Is(err, db.ErrNotFound) {
			writeError(w, http.StatusNotFound, "budget fund not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to delete budget fund")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
