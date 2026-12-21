package db

import (
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/raydenhui/CompanyLedger-Server/internal/domain"
)

func (s *Store) getMetaValue(key string) (string, error) {
	var val string
	err := s.sql.QueryRow(`SELECT value FROM server_meta WHERE key = ?`, key).Scan(&val)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return val, err
}

func (s *Store) setMetaValue(key, val string) error {
	_, err := s.sql.Exec(
		`INSERT INTO server_meta (key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`,
		key, val,
	)
	return err
}

// GetAdminProfile returns the built-in admin character binding and session token version.
func (s *Store) GetAdminProfile() (characterName string, sessionVersion int, err error) {
	characterName, err = s.getMetaValue("admin_character_name")
	if err != nil {
		return "", 1, err
	}
	rawVer, err := s.getMetaValue("admin_session_version")
	if err != nil {
		return "", 1, err
	}
	ver, _ := strconv.Atoi(rawVer)
	if ver <= 0 {
		ver = 1
	}
	return strings.TrimSpace(characterName), ver, nil
}

// UpdateAdminCharacterName updates the built-in admin's character binding and ensures a roster entry.
func (s *Store) UpdateAdminCharacterName(characterName string, now time.Time) error {
	clean, err := domain.ValidateCharacterName(characterName, false)
	if err != nil {
		return err
	}
	if err := s.setMetaValue("admin_character_name", clean); err != nil {
		return err
	}
	if clean != "" {
		discordID, _, _ := s.GetAdminDiscordBinding()
		_, _ = s.sql.Exec(`
			INSERT INTO members (fc_id, character_name, discord_user_id, role, is_active, created_at)
			VALUES (?, ?, ?, 'admin', 1, ?)
			ON CONFLICT(fc_id, character_name) DO UPDATE SET
				discord_user_id = CASE WHEN excluded.discord_user_id <> '' THEN excluded.discord_user_id ELSE members.discord_user_id END
		`, s.FCID(), clean, discordID, now.Format(time.RFC3339))
	}
	return nil
}

// BumpAdminSessionVersion increments admin_session_version to revoke older admin sessions.
func (s *Store) BumpAdminSessionVersion() (int, error) {
	_, ver, err := s.GetAdminProfile()
	if err != nil {
		return 1, err
	}
	next := ver + 1
	if err := s.setMetaValue("admin_session_version", strconv.Itoa(next)); err != nil {
		return ver, err
	}
	return next, nil
}

// GetInviteCode returns the active player self-registration invite code, or empty if disabled.
func (s *Store) GetInviteCode() (string, error) {
	return s.getMetaValue("invite_code")
}

// SetInviteCode updates or clears the player registration invite code.
func (s *Store) SetInviteCode(code string) error {
	return s.setMetaValue("invite_code", strings.TrimSpace(code))
}

func (s *Store) normalizeUserTimestamps(u *domain.User) {
	loc := s.location()
	u.CreatedAt = domain.NormalizeTimestampToLocation(u.CreatedAt, loc)
	u.UpdatedAt = domain.NormalizeTimestampToLocation(u.UpdatedAt, loc)
	u.LastLoginAt = domain.NormalizeTimestampToLocation(u.LastLoginAt, loc)
}

func scanUserRow(scanner interface{ Scan(dest ...any) error }) (*domain.User, error) {
	var u domain.User
	var active int
	if err := scanner.Scan(
		&u.ID, &u.Username, &u.PasswordHash, &u.CharacterName, &u.DiscordUserID, &u.DiscordUsername,
		&u.Role, &active, &u.SessionVersion, &u.CreatedAt, &u.UpdatedAt, &u.LastLoginAt,
	); err != nil {
		return nil, err
	}
	u.IsActive = active != 0
	return &u, nil
}

// CreateUser inserts a new Web UI user and ensures their bound character exists on the FC roster.
func (s *Store) CreateUser(username, passwordHash, characterName, role string, now time.Time) (domain.User, error) {
	cleanUser, err := domain.ValidateUsername(username)
	if err != nil {
		return domain.User{}, err
	}
	cleanChar, err := domain.ValidateCharacterName(characterName, false)
	if err != nil {
		return domain.User{}, err
	}
	cleanRole := strings.ToLower(strings.TrimSpace(role))
	switch cleanRole {
	case "member", "officer", "admin":
	case "":
		cleanRole = "member"
	default:
		return domain.User{}, fmt.Errorf("invalid role %q", role)
	}
	if passwordHash == "" {
		return domain.User{}, errors.New("password hash is required")
	}

	ts := now.Format(time.RFC3339)
	dbTx, err := s.sql.Begin()
	if err != nil {
		return domain.User{}, err
	}
	defer func() { _ = dbTx.Rollback() }()

	res, err := dbTx.Exec(`
		INSERT INTO users (username, password_hash, character_name, role, is_active, session_version, created_at, updated_at, last_login_at)
		VALUES (?, ?, ?, ?, 1, 1, ?, ?, '')
	`, cleanUser, passwordHash, cleanChar, cleanRole, ts, ts)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return domain.User{}, ErrConflict
		}
		return domain.User{}, err
	}
	id, _ := res.LastInsertId()

	if cleanChar != "" {
		_, _ = dbTx.Exec(`
			INSERT OR IGNORE INTO members (fc_id, character_name, discord_user_id, role, is_active, created_at)
			VALUES (?, ?, '', 'member', 1, ?)
		`, s.FCID(), cleanChar, ts)
	}

	if err := dbTx.Commit(); err != nil {
		return domain.User{}, err
	}

	out := domain.User{
		ID:             id,
		Username:       cleanUser,
		PasswordHash:   passwordHash,
		CharacterName:  cleanChar,
		Role:           cleanRole,
		IsActive:       true,
		SessionVersion: 1,
		CreatedAt:      ts,
		UpdatedAt:      ts,
	}
	s.normalizeUserTimestamps(&out)
	return out, nil
}

// FindUserByUsername retrieves a user account by case-insensitive username.
func (s *Store) FindUserByUsername(username string) (*domain.User, error) {
	row := s.sql.QueryRow(`
		SELECT id, username, password_hash, character_name, discord_user_id, discord_username, role, is_active, session_version, created_at, updated_at, last_login_at
		FROM users WHERE username = ? LIMIT 1
	`, strings.TrimSpace(username))
	u, err := scanUserRow(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	s.normalizeUserTimestamps(u)
	return u, nil
}

// FindUserByID retrieves a user account by primary ID.
func (s *Store) FindUserByID(id int64) (*domain.User, error) {
	row := s.sql.QueryRow(`
		SELECT id, username, password_hash, character_name, discord_user_id, discord_username, role, is_active, session_version, created_at, updated_at, last_login_at
		FROM users WHERE id = ? LIMIT 1
	`, id)
	u, err := scanUserRow(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	s.normalizeUserTimestamps(u)
	return u, nil
}

// ListUsers returns all registered player/officer accounts.
func (s *Store) ListUsers() ([]domain.User, error) {
	rows, err := s.sql.Query(`
		SELECT id, username, password_hash, character_name, discord_user_id, discord_username, role, is_active, session_version, created_at, updated_at, last_login_at
		FROM users ORDER BY CASE role WHEN 'admin' THEN 0 WHEN 'officer' THEN 1 ELSE 2 END, username COLLATE NOCASE ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []domain.User{}
	for rows.Next() {
		u, err := scanUserRow(rows)
		if err != nil {
			return nil, err
		}
		s.normalizeUserTimestamps(u)
		out = append(out, *u)
	}
	return out, rows.Err()
}

// UpdateUserLogin records last_login_at for an authenticated user.
func (s *Store) UpdateUserLogin(id int64, now time.Time) error {
	_, err := s.sql.Exec(`UPDATE users SET last_login_at = ? WHERE id = ?`, now.Format(time.RFC3339), id)
	return err
}

// UpdateUserSelfProfile allows a signed-in player to update their username and bound character name.
func (s *Store) UpdateUserSelfProfile(id int64, username, characterName string, now time.Time) (domain.User, error) {
	cleanUser, err := domain.ValidateUsername(username)
	if err != nil {
		return domain.User{}, err
	}
	cleanChar, err := domain.ValidateCharacterName(characterName, false)
	if err != nil {
		return domain.User{}, err
	}
	ts := now.Format(time.RFC3339)

	dbTx, err := s.sql.Begin()
	if err != nil {
		return domain.User{}, err
	}
	defer func() { _ = dbTx.Rollback() }()

	res, err := dbTx.Exec(`
		UPDATE users SET username = ?, character_name = ?, updated_at = ?
		WHERE id = ?
	`, cleanUser, cleanChar, ts, id)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return domain.User{}, ErrConflict
		}
		return domain.User{}, err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return domain.User{}, ErrNotFound
	}
	if cleanChar != "" {
		var discordID string
		_ = dbTx.QueryRow(`SELECT discord_user_id FROM users WHERE id = ?`, id).Scan(&discordID)
		_, _ = dbTx.Exec(`
			INSERT INTO members (fc_id, character_name, discord_user_id, role, is_active, created_at)
			VALUES (?, ?, ?, 'member', 1, ?)
			ON CONFLICT(fc_id, character_name) DO UPDATE SET
				discord_user_id = CASE WHEN excluded.discord_user_id <> '' THEN excluded.discord_user_id ELSE members.discord_user_id END
		`, s.FCID(), cleanChar, discordID, ts)
	}
	if err := dbTx.Commit(); err != nil {
		return domain.User{}, err
	}
	u, err := s.FindUserByID(id)
	if err != nil {
		return domain.User{}, err
	}
	return *u, nil
}

// UpdateUserPassword replaces a user's password hash and increments session_version.
func (s *Store) UpdateUserPassword(id int64, newHash string, now time.Time) (int, error) {
	if newHash == "" {
		return 0, errors.New("password hash is required")
	}
	ts := now.Format(time.RFC3339)
	res, err := s.sql.Exec(`
		UPDATE users SET password_hash = ?, session_version = session_version + 1, updated_at = ?
		WHERE id = ?
	`, newHash, ts, id)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return 0, ErrNotFound
	}
	u, err := s.FindUserByID(id)
	if err != nil {
		return 0, err
	}
	return u.SessionVersion, nil
}

// AdminUpdateUser updates a user's character binding, role, active state, and optional password reset.
func (s *Store) AdminUpdateUser(id int64, characterName, role string, isActive bool, newPasswordHash string, now time.Time) (domain.User, error) {
	existing, err := s.FindUserByID(id)
	if err != nil {
		return domain.User{}, err
	}
	cleanChar, err := domain.ValidateCharacterName(characterName, false)
	if err != nil {
		return domain.User{}, err
	}
	cleanRole := strings.ToLower(strings.TrimSpace(role))
	switch cleanRole {
	case "member", "officer", "admin":
	case "":
		cleanRole = existing.Role
	default:
		return domain.User{}, fmt.Errorf("invalid role %q", role)
	}

	bumpVersion := cleanRole != existing.Role || isActive != existing.IsActive || newPasswordHash != ""
	nextVer := existing.SessionVersion
	if bumpVersion {
		nextVer++
	}
	hash := existing.PasswordHash
	if newPasswordHash != "" {
		hash = newPasswordHash
	}
	activeVal := 0
	if isActive {
		activeVal = 1
	}
	ts := now.Format(time.RFC3339)

	dbTx, err := s.sql.Begin()
	if err != nil {
		return domain.User{}, err
	}
	defer func() { _ = dbTx.Rollback() }()

	if _, err := dbTx.Exec(`
		UPDATE users
		SET character_name = ?, role = ?, is_active = ?, password_hash = ?, session_version = ?, updated_at = ?
		WHERE id = ?
	`, cleanChar, cleanRole, activeVal, hash, nextVer, ts, id); err != nil {
		return domain.User{}, err
	}

	if cleanChar != "" {
		_, _ = dbTx.Exec(`
			INSERT INTO members (fc_id, character_name, discord_user_id, role, is_active, created_at)
			VALUES (?, ?, ?, 'member', 1, ?)
			ON CONFLICT(fc_id, character_name) DO UPDATE SET
				discord_user_id = CASE WHEN excluded.discord_user_id <> '' THEN excluded.discord_user_id ELSE members.discord_user_id END
		`, s.FCID(), cleanChar, existing.DiscordUserID, ts)
	}
	if err := dbTx.Commit(); err != nil {
		return domain.User{}, err
	}
	u, err := s.FindUserByID(id)
	if err != nil {
		return domain.User{}, err
	}
	return *u, nil
}

// DeleteUser deletes a user account by ID.
func (s *Store) DeleteUser(id int64) error {
	res, err := s.sql.Exec(`DELETE FROM users WHERE id = ?`, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}
