package httpapi

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/raydenhui/CompanyLedger-Server/internal/db"
	"github.com/raydenhui/CompanyLedger-Server/internal/domain"
)

func (s *Server) handleListUsers(w http.ResponseWriter, r *http.Request) {
	items, err := s.store.ListUsers()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load users")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) handleCreateUser(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Username      string `json:"username"`
		Password      string `json:"password"`
		CharacterName string `json:"character_name"`
		Role          string `json:"role"`
	}
	if status, err := decodeJSON(w, r, &req, 64<<10); err != nil {
		writeError(w, status, err.Error())
		return
	}
	hash, err := domain.HashPassword(req.Password)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	user, err := s.store.CreateUser(req.Username, hash, req.CharacterName, req.Role, s.now())
	if err != nil {
		if errors.Is(err, db.ErrConflict) {
			writeError(w, http.StatusConflict, "username is already taken")
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, user)
}

func (s *Server) handleUpdateUser(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "invalid user id")
		return
	}
	var req struct {
		CharacterName string  `json:"character_name"`
		Role          string  `json:"role"`
		IsActive      *bool   `json:"is_active"`
		NewPassword   string  `json:"new_password"`
		DiscordUserID *string `json:"discord_user_id"`
	}
	if status, err := decodeJSON(w, r, &req, 64<<10); err != nil {
		writeError(w, status, err.Error())
		return
	}

	existing, err := s.store.FindUserByID(id)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			writeError(w, http.StatusNotFound, "user not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to look up user")
		return
	}

	active := existing.IsActive
	if req.IsActive != nil {
		active = *req.IsActive
	}

	authCtx := getAuth(r)
	if authCtx.UserID > 0 && authCtx.UserID == id && !active {
		writeError(w, http.StatusBadRequest, "cannot deactivate your own account")
		return
	}

	var newHash string
	if strings.TrimSpace(req.NewPassword) != "" {
		newHash, err = domain.HashPassword(req.NewPassword)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	}

	if req.DiscordUserID != nil {
		cleanDiscordID, derr := domain.ValidateDiscordUserID(*req.DiscordUserID, false)
		if derr != nil {
			writeError(w, http.StatusBadRequest, derr.Error())
			return
		}
		if cleanDiscordID != "" {
			if owner, oerr := s.store.FindProfileByDiscordID(cleanDiscordID); oerr == nil && owner != nil && owner.UserID != id {
				writeError(w, http.StatusConflict, "discord account is already linked to another user")
				return
			}
		}
	}

	updated, err := s.store.AdminUpdateUser(id, req.CharacterName, req.Role, active, newHash, s.now())
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if req.DiscordUserID != nil {
		updated, err = s.store.SetUserDiscordBinding(id, *req.DiscordUserID, "", s.now())
		if err != nil {
			if errors.Is(err, db.ErrConflict) {
				writeError(w, http.StatusConflict, "discord account is already linked to another user")
				return
			}
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	writeJSON(w, http.StatusOK, updated)
}

func (s *Server) handleDeleteUser(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "invalid user id")
		return
	}
	authCtx := getAuth(r)
	if authCtx.UserID > 0 && authCtx.UserID == id {
		writeError(w, http.StatusBadRequest, "cannot delete your own account")
		return
	}
	if err := s.store.DeleteUser(id); err != nil {
		if errors.Is(err, db.ErrNotFound) {
			writeError(w, http.StatusNotFound, "user not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to delete user")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleGetInviteCode(w http.ResponseWriter, r *http.Request) {
	code, err := s.store.GetInviteCode()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load invite code")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"invite_code": code,
		"enabled":     code != "",
	})
}

func (s *Server) handleRotateInviteCode(w http.ResponseWriter, r *http.Request) {
	code, err := domain.GenerateInviteCode()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to generate invite code")
		return
	}
	if err := s.store.SetInviteCode(code); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to store invite code")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"invite_code": code,
		"enabled":     true,
	})
}

func (s *Server) handleDisableInviteCode(w http.ResponseWriter, r *http.Request) {
	if err := s.store.SetInviteCode(""); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to disable invite code")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"invite_code": "",
		"enabled":     false,
	})
}
