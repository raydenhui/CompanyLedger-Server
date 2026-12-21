package db

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/raydenhui/CompanyLedger-Server/internal/domain"
)

func getMetaTx(tx *sql.Tx, key string) (string, error) {
	var val string
	err := tx.QueryRow(`SELECT value FROM server_meta WHERE key = ?`, key).Scan(&val)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return val, err
}

func setMetaTx(tx *sql.Tx, key, val string) error {
	_, err := tx.Exec(
		`INSERT INTO server_meta (key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`,
		key, val,
	)
	return err
}

func syncMemberDiscordTx(tx *sql.Tx, fcID int64, characterName, discordUserID, role, ts string) {
	cleanChar := strings.TrimSpace(characterName)
	if cleanChar == "" {
		return
	}
	cleanRole := strings.ToLower(strings.TrimSpace(role))
	if cleanRole == "" {
		cleanRole = "member"
	}
	_, _ = tx.Exec(`
		INSERT INTO members (fc_id, character_name, discord_user_id, role, is_active, created_at)
		VALUES (?, ?, ?, ?, 1, ?)
		ON CONFLICT(fc_id, character_name) DO UPDATE SET
			discord_user_id = CASE WHEN excluded.discord_user_id <> '' THEN excluded.discord_user_id ELSE members.discord_user_id END
	`, fcID, cleanChar, strings.TrimSpace(discordUserID), cleanRole, ts)
}

func checkDiscordIDAvailableTx(tx *sql.Tx, discordUserID, targetSubject string, targetUserID int64) error {
	adminDiscordID, err := getMetaTx(tx, "admin_discord_user_id")
	if err != nil {
		return err
	}
	if adminDiscordID != "" && adminDiscordID == discordUserID && targetSubject != "admin" {
		return ErrConflict
	}
	var existingID int64
	err = tx.QueryRow(`SELECT id FROM users WHERE discord_user_id = ? LIMIT 1`, discordUserID).Scan(&existingID)
	if err == nil {
		if targetSubject == "admin" || existingID != targetUserID {
			return ErrConflict
		}
	} else if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	return nil
}

// GetAdminDiscordBinding returns the bound Discord user ID and username for the built-in admin account.
func (s *Store) GetAdminDiscordBinding() (discordUserID, discordUsername string, err error) {
	discordUserID, err = s.getMetaValue("admin_discord_user_id")
	if err != nil {
		return "", "", err
	}
	discordUsername, err = s.getMetaValue("admin_discord_username")
	if err != nil {
		return "", "", err
	}
	return strings.TrimSpace(discordUserID), strings.TrimSpace(discordUsername), nil
}

// FindUserByDiscordID looks up a registered user account bound to discordUserID.
func (s *Store) FindUserByDiscordID(discordUserID string) (*domain.User, error) {
	cleanID, err := domain.ValidateDiscordUserID(discordUserID, true)
	if err != nil {
		return nil, ErrNotFound
	}
	row := s.sql.QueryRow(`
		SELECT id, username, password_hash, character_name, discord_user_id, discord_username, role, is_active, session_version, created_at, updated_at, last_login_at
		FROM users WHERE discord_user_id = ? LIMIT 1
	`, cleanID)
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

// FindProfileByDiscordID resolves either the built-in admin or a registered user bound to discordUserID.
func (s *Store) FindProfileByDiscordID(discordUserID string) (*domain.DiscordProfileResponse, error) {
	cleanID, err := domain.ValidateDiscordUserID(discordUserID, true)
	if err != nil {
		return nil, err
	}

	adminDiscordID, adminDiscordUser, err := s.GetAdminDiscordBinding()
	if err != nil {
		return nil, err
	}
	if adminDiscordID != "" && adminDiscordID == cleanID {
		charName, _, err := s.GetAdminProfile()
		if err != nil {
			return nil, err
		}
		return &domain.DiscordProfileResponse{
			Bound:           true,
			Subject:         "admin",
			Username:        "admin",
			CharacterName:   charName,
			Role:            "admin",
			IsActive:        true,
			DiscordUserID:   adminDiscordID,
			DiscordUsername: adminDiscordUser,
		}, nil
	}

	u, err := s.FindUserByDiscordID(cleanID)
	if err != nil {
		return nil, err
	}
	return &domain.DiscordProfileResponse{
		Bound:           true,
		Subject:         fmt.Sprintf("user:%d", u.ID),
		UserID:          u.ID,
		Username:        u.Username,
		CharacterName:   u.CharacterName,
		Role:            u.Role,
		IsActive:        u.IsActive,
		DiscordUserID:   u.DiscordUserID,
		DiscordUsername: u.DiscordUsername,
	}, nil
}

// RefreshDiscordUsername keeps the cached Discord handle fresh without blocking login flows.
func (s *Store) RefreshDiscordUsername(discordUserID, discordUsername string, now time.Time) {
	cleanID, err := domain.ValidateDiscordUserID(discordUserID, true)
	if err != nil {
		return
	}
	cleanHandle := domain.ValidateDiscordUsername(discordUsername)
	if cleanHandle == "" {
		return
	}
	adminID, _, _ := s.GetAdminDiscordBinding()
	if adminID != "" && adminID == cleanID {
		_ = s.setMetaValue("admin_discord_username", cleanHandle)
		return
	}
	_, _ = s.sql.Exec(
		`UPDATE users SET discord_username = ?, updated_at = ? WHERE discord_user_id = ?`,
		cleanHandle, now.Format(time.RFC3339), cleanID,
	)
}

// CreateDiscordLinkCode creates a short-lived one-time code for binding a Web UI profile in Discord.
func (s *Store) CreateDiscordLinkCode(subject string, userID int64, ttl time.Duration, now time.Time) (string, time.Time, error) {
	cleanSubject := strings.TrimSpace(subject)
	if cleanSubject != "admin" && userID <= 0 {
		return "", time.Time{}, errors.New("valid local account is required")
	}
	if ttl <= 0 {
		ttl = 10 * time.Minute
	}

	code, err := domain.GenerateDiscordLinkCode()
	if err != nil {
		return "", time.Time{}, err
	}
	nowUTC := now.UTC()
	expUTC := nowUTC.Add(ttl)

	dbTx, err := s.sql.Begin()
	if err != nil {
		return "", time.Time{}, err
	}
	defer func() { _ = dbTx.Rollback() }()

	if _, err := dbTx.Exec(`DELETE FROM discord_link_codes WHERE expires_at <= ? OR subject = ?`, nowUTC.Format(time.RFC3339), cleanSubject); err != nil {
		return "", time.Time{}, err
	}
	if _, err := dbTx.Exec(`
		INSERT INTO discord_link_codes (code_hash, subject, user_id, created_at, expires_at)
		VALUES (?, ?, ?, ?, ?)
	`, domain.HashLinkCode(code), cleanSubject, userID, nowUTC.Format(time.RFC3339), expUTC.Format(time.RFC3339)); err != nil {
		return "", time.Time{}, err
	}
	if err := dbTx.Commit(); err != nil {
		return "", time.Time{}, err
	}
	return code, expUTC, nil
}

// ClaimDiscordLinkCode validates a one-time link code and binds the Discord user to the owning profile.
func (s *Store) ClaimDiscordLinkCode(code, discordUserID, discordUsername string, now time.Time) (domain.DiscordProfileResponse, error) {
	cleanID, err := domain.ValidateDiscordUserID(discordUserID, true)
	if err != nil {
		return domain.DiscordProfileResponse{}, err
	}
	normCode := domain.NormalizeLinkCode(code)
	if normCode == "" {
		return domain.DiscordProfileResponse{}, errors.New("link code is required")
	}
	codeHash := domain.HashLinkCode(normCode)
	cleanHandle := domain.ValidateDiscordUsername(discordUsername)

	dbTx, err := s.sql.Begin()
	if err != nil {
		return domain.DiscordProfileResponse{}, err
	}
	defer func() { _ = dbTx.Rollback() }()

	var subject, expiresRaw string
	var userID int64
	err = dbTx.QueryRow(`
		SELECT subject, user_id, expires_at FROM discord_link_codes WHERE code_hash = ? LIMIT 1
	`, codeHash).Scan(&subject, &userID, &expiresRaw)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.DiscordProfileResponse{}, ErrNotFound
	}
	if err != nil {
		return domain.DiscordProfileResponse{}, err
	}

	expTime, err := time.Parse(time.RFC3339, expiresRaw)
	if err != nil || !now.UTC().Before(expTime.UTC()) {
		_, _ = dbTx.Exec(`DELETE FROM discord_link_codes WHERE code_hash = ?`, codeHash)
		_ = dbTx.Commit()
		return domain.DiscordProfileResponse{}, ErrExpired
	}

	var out domain.DiscordProfileResponse
	if subject == "admin" {
		if err := checkDiscordIDAvailableTx(dbTx, cleanID, "admin", 0); err != nil {
			return domain.DiscordProfileResponse{}, err
		}
		prevID, _ := getMetaTx(dbTx, "admin_discord_user_id")
		if prevID != "" && prevID != cleanID {
			_, _ = dbTx.Exec(`UPDATE members SET discord_user_id = '' WHERE discord_user_id = ?`, prevID)
		}
		if err := setMetaTx(dbTx, "admin_discord_user_id", cleanID); err != nil {
			return domain.DiscordProfileResponse{}, err
		}
		if err := setMetaTx(dbTx, "admin_discord_username", cleanHandle); err != nil {
			return domain.DiscordProfileResponse{}, err
		}
		charName, _ := getMetaTx(dbTx, "admin_character_name")
		syncMemberDiscordTx(dbTx, s.FCID(), charName, cleanID, "admin", now.Format(time.RFC3339))
		out = domain.DiscordProfileResponse{
			Bound:           true,
			Subject:         "admin",
			Username:        "admin",
			CharacterName:   strings.TrimSpace(charName),
			Role:            "admin",
			IsActive:        true,
			DiscordUserID:   cleanID,
			DiscordUsername: cleanHandle,
		}
	} else {
		var uname, charName, role, prevID string
		var active int
		err := dbTx.QueryRow(`
			SELECT username, character_name, role, is_active, discord_user_id FROM users WHERE id = ? LIMIT 1
		`, userID).Scan(&uname, &charName, &role, &active, &prevID)
		if errors.Is(err, sql.ErrNoRows) {
			return domain.DiscordProfileResponse{}, ErrNotFound
		}
		if err != nil {
			return domain.DiscordProfileResponse{}, err
		}
		if active == 0 {
			return domain.DiscordProfileResponse{}, errors.New("account is disabled")
		}
		if err := checkDiscordIDAvailableTx(dbTx, cleanID, subject, userID); err != nil {
			return domain.DiscordProfileResponse{}, err
		}
		if prevID != "" && prevID != cleanID {
			_, _ = dbTx.Exec(`UPDATE members SET discord_user_id = '' WHERE discord_user_id = ?`, prevID)
		}
		ts := now.Format(time.RFC3339)
		if _, err := dbTx.Exec(`
			UPDATE users SET discord_user_id = ?, discord_username = ?, updated_at = ? WHERE id = ?
		`, cleanID, cleanHandle, ts, userID); err != nil {
			if strings.Contains(strings.ToLower(err.Error()), "unique") {
				return domain.DiscordProfileResponse{}, ErrConflict
			}
			return domain.DiscordProfileResponse{}, err
		}
		syncMemberDiscordTx(dbTx, s.FCID(), charName, cleanID, role, ts)
		out = domain.DiscordProfileResponse{
			Bound:           true,
			Subject:         subject,
			UserID:          userID,
			Username:        uname,
			CharacterName:   charName,
			Role:            role,
			IsActive:        true,
			DiscordUserID:   cleanID,
			DiscordUsername: cleanHandle,
		}
	}

	if _, err := dbTx.Exec(`DELETE FROM discord_link_codes WHERE code_hash = ?`, codeHash); err != nil {
		return domain.DiscordProfileResponse{}, err
	}
	if err := dbTx.Commit(); err != nil {
		return domain.DiscordProfileResponse{}, err
	}
	return out, nil
}

// UnlinkDiscordBySubject unbinds the Discord account attached to the calling local profile.
func (s *Store) UnlinkDiscordBySubject(subject string, userID int64, now time.Time) error {
	dbTx, err := s.sql.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = dbTx.Rollback() }()

	if subject == "admin" {
		prevID, _ := getMetaTx(dbTx, "admin_discord_user_id")
		if err := setMetaTx(dbTx, "admin_discord_user_id", ""); err != nil {
			return err
		}
		if err := setMetaTx(dbTx, "admin_discord_username", ""); err != nil {
			return err
		}
		if prevID != "" {
			_, _ = dbTx.Exec(`UPDATE members SET discord_user_id = '' WHERE discord_user_id = ?`, prevID)
		}
		return dbTx.Commit()
	}

	if userID <= 0 {
		return errors.New("valid local account is required")
	}
	var prevID string
	err = dbTx.QueryRow(`SELECT discord_user_id FROM users WHERE id = ? LIMIT 1`, userID).Scan(&prevID)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if _, err := dbTx.Exec(`
		UPDATE users SET discord_user_id = '', discord_username = '', updated_at = ? WHERE id = ?
	`, now.Format(time.RFC3339), userID); err != nil {
		return err
	}
	if prevID != "" {
		_, _ = dbTx.Exec(`UPDATE members SET discord_user_id = '' WHERE discord_user_id = ?`, prevID)
	}
	return dbTx.Commit()
}

// UnlinkDiscordByDiscordID removes a Discord binding from whichever profile holds discordUserID.
func (s *Store) UnlinkDiscordByDiscordID(discordUserID string, now time.Time) (domain.DiscordProfileResponse, error) {
	prof, err := s.FindProfileByDiscordID(discordUserID)
	if err != nil {
		return domain.DiscordProfileResponse{}, err
	}
	if err := s.UnlinkDiscordBySubject(prof.Subject, prof.UserID, now); err != nil {
		return domain.DiscordProfileResponse{}, err
	}
	prof.Bound = false
	return *prof, nil
}

// SetUserDiscordBinding updates or clears a registered user's Discord ID cleanly from admin settings.
func (s *Store) SetUserDiscordBinding(userID int64, discordUserID, discordUsername string, now time.Time) (domain.User, error) {
	cleanID, err := domain.ValidateDiscordUserID(discordUserID, false)
	if err != nil {
		return domain.User{}, err
	}
	cleanHandle := domain.ValidateDiscordUsername(discordUsername)

	dbTx, err := s.sql.Begin()
	if err != nil {
		return domain.User{}, err
	}
	defer func() { _ = dbTx.Rollback() }()

	var prevID, prevHandle, charName, role string
	err = dbTx.QueryRow(`
		SELECT discord_user_id, discord_username, character_name, role FROM users WHERE id = ? LIMIT 1
	`, userID).Scan(&prevID, &prevHandle, &charName, &role)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.User{}, ErrNotFound
	}
	if err != nil {
		return domain.User{}, err
	}

	if cleanID == "" {
		cleanHandle = ""
	} else {
		if err := checkDiscordIDAvailableTx(dbTx, cleanID, fmt.Sprintf("user:%d", userID), userID); err != nil {
			return domain.User{}, err
		}
		if cleanHandle == "" && cleanID == prevID {
			cleanHandle = prevHandle
		}
	}

	ts := now.Format(time.RFC3339)
	if _, err := dbTx.Exec(`
		UPDATE users SET discord_user_id = ?, discord_username = ?, updated_at = ? WHERE id = ?
	`, cleanID, cleanHandle, ts, userID); err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return domain.User{}, ErrConflict
		}
		return domain.User{}, err
	}

	if prevID != "" && prevID != cleanID {
		_, _ = dbTx.Exec(`UPDATE members SET discord_user_id = '' WHERE discord_user_id = ?`, prevID)
	}
	if cleanID != "" {
		syncMemberDiscordTx(dbTx, s.FCID(), charName, cleanID, role, ts)
	}
	if err := dbTx.Commit(); err != nil {
		return domain.User{}, err
	}
	u, err := s.FindUserByID(userID)
	if err != nil {
		return domain.User{}, err
	}
	return *u, nil
}
