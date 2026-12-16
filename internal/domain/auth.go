package domain

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/crypto/bcrypt"
)

const (
	ScopePluginSync = "plugin_sync"
	ScopeDiscordBot = "discord_bot"
	ScopeReadOnly   = "readonly"
)

var (
	usernamePattern         = regexp.MustCompile(`^[A-Za-z0-9._-]{3,32}$`)
	discordSnowflakePattern = regexp.MustCompile(`^[0-9]{17,20}$`)
	webhookPathPattern      = regexp.MustCompile(`^/api/webhooks/[0-9]+/[A-Za-z0-9._-]+$`)
	dummyBcryptHash         = []byte("$2a$10$N9qo8uLOickgx2ZMRZoMyeIjZAgcfl7p92ldGxad68LJZdL17lhWy")
)

// SessionClaims represents a signed browser session token.
type SessionClaims struct {
	Subject      string `json:"sub"`
	UserID       int64  `json:"uid,omitempty"`
	Username     string `json:"uname,omitempty"`
	Role         string `json:"role"`
	Name         string `json:"name"`
	TokenVersion int    `json:"ver,omitempty"`
	Exp          int64  `json:"exp"`
}

// HashPassword hashes a plaintext password with bcrypt.
func HashPassword(password string) (string, error) {
	if len(password) < 8 {
		return "", errors.New("password must be at least 8 characters")
	}
	if len(password) > 72 {
		return "", errors.New("password must be at most 72 bytes")
	}
	b, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// VerifyPassword compares a bcrypt hash against a plaintext candidate.
func VerifyPassword(hash, password string) bool {
	if hash == "" || password == "" {
		return false
	}
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) == nil
}

// DummyPasswordVerify performs a constant-cost bcrypt check to normalize missing-user latency.
func DummyPasswordVerify(password string) {
	_ = bcrypt.CompareHashAndPassword(dummyBcryptHash, []byte(password))
}

// ValidateUsername validates a login username (3-32 ASCII [A-Za-z0-9._-], excluding built-in admin).
func ValidateUsername(raw string) (string, error) {
	cleaned := strings.TrimSpace(raw)
	if !usernamePattern.MatchString(cleaned) {
		return "", errors.New("username must be 3-32 characters of letters, digits, '.', '_' or '-'")
	}
	if strings.EqualFold(cleaned, "admin") {
		return "", errors.New("username 'admin' is reserved")
	}
	return cleaned, nil
}

// ValidateCharacterName validates an FFXIV character binding name (up to 64 runes, printable text).
func ValidateCharacterName(raw string, required bool) (string, error) {
	cleaned := strings.TrimSpace(raw)
	if cleaned == "" {
		if required {
			return "", errors.New("character_name is required")
		}
		return "", nil
	}
	if utf8.RuneCountInString(cleaned) > 64 {
		return "", errors.New("character_name must be at most 64 characters")
	}
	for _, r := range cleaned {
		if r < 0x20 || r == 0x7f || r == '<' || r == '>' {
			return "", errors.New("character_name contains invalid characters")
		}
	}
	return cleaned, nil
}

// ValidateDiscordUserID validates a Discord numeric snowflake ID (17-20 ASCII digits).
func ValidateDiscordUserID(raw string, required bool) (string, error) {
	cleaned := strings.TrimSpace(raw)
	if cleaned == "" {
		if required {
			return "", errors.New("discord_user_id is required")
		}
		return "", nil
	}
	if !discordSnowflakePattern.MatchString(cleaned) {
		return "", errors.New("discord_user_id must be a 17-20 digit Discord user ID")
	}
	return cleaned, nil
}

// ValidateDiscordUsername sanitizes a Discord username or handle for display (up to 64 runes).
func ValidateDiscordUsername(raw string) string {
	cleaned := strings.TrimSpace(raw)
	if cleaned == "" {
		return ""
	}
	var b strings.Builder
	count := 0
	for _, r := range cleaned {
		if r < 0x20 || r == 0x7f || r == '<' || r == '>' {
			continue
		}
		b.WriteRune(r)
		count++
		if count >= 64 {
			break
		}
	}
	return strings.TrimSpace(b.String())
}

// GenerateDiscordLinkCode creates an uppercase one-time link code formatted as CL-LINK-XXXX-XXXX.
func GenerateDiscordLinkCode() (string, error) {
	const alphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	raw := make([]byte, 8)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	var b strings.Builder
	b.Grow(17)
	b.WriteString("CL-LINK-")
	for i, v := range raw {
		if i == 4 {
			b.WriteByte('-')
		}
		b.WriteByte(alphabet[int(v)%len(alphabet)])
	}
	return b.String(), nil
}

// NormalizeLinkCode normalizes user-entered Discord link codes (uppercase, whitespace removed).
func NormalizeLinkCode(raw string) string {
	cleaned := strings.TrimSpace(strings.ToUpper(raw))
	return strings.Map(func(r rune) rune {
		if r == ' ' || r == '\t' || r == '\r' || r == '\n' {
			return -1
		}
		return r
	}, cleaned)
}

// HashLinkCode hashes a normalized one-time Discord link code with SHA-256 hex.
func HashLinkCode(code string) string {
	sum := sha256.Sum256([]byte(NormalizeLinkCode(code)))
	return hex.EncodeToString(sum[:])
}

// GenerateInviteCode generates an uppercase invite token formatted as CL-XXXX-XXXX-XXXX.
func GenerateInviteCode() (string, error) {
	const alphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	raw := make([]byte, 12)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	var b strings.Builder
	b.Grow(17)
	b.WriteString("CL-")
	for i, v := range raw {
		if i > 0 && i%4 == 0 {
			b.WriteByte('-')
		}
		b.WriteByte(alphabet[int(v)%len(alphabet)])
	}
	return b.String(), nil
}

// ValidateDiscordWebhookURL restricts webhooks strictly to HTTPS Discord webhook endpoints.
func ValidateDiscordWebhookURL(raw string) error {
	trimmed := strings.TrimSpace(raw)
	u, err := url.Parse(trimmed)
	if err != nil {
		return errors.New("invalid webhook url")
	}
	if !strings.EqualFold(u.Scheme, "https") {
		return errors.New("webhook url must use https://")
	}
	if u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Port() != "" {
		return errors.New("webhook url contains disallowed components")
	}
	host := strings.ToLower(u.Hostname())
	switch host {
	case "discord.com", "discordapp.com", "ptb.discord.com", "canary.discord.com":
	default:
		return errors.New("webhook url host must be an official Discord domain")
	}
	if !webhookPathPattern.MatchString(u.Path) {
		return errors.New("webhook url path must match /api/webhooks/<id>/<token>")
	}
	return nil
}

// GenerateRandomHex creates n random bytes encoded as lowercase hex.
func GenerateRandomHex(nBytes int) (string, error) {
	buf := make([]byte, nBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

// GenerateAPIKey returns (plaintextKey, keyPrefix, sha256HexHash).
func GenerateAPIKey() (string, string, string, error) {
	raw, err := GenerateRandomHex(24)
	if err != nil {
		return "", "", "", err
	}
	key := "cl_" + raw
	return key, key[:11], HashAPIKey(key), nil
}

// HashAPIKey hashes a Bearer API key using SHA-256 hex.
func HashAPIKey(plaintext string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(plaintext)))
	return hex.EncodeToString(sum[:])
}

// ValidAPIKeyScope checks whether scope is supported.
func ValidAPIKeyScope(scope string) bool {
	switch scope {
	case ScopePluginSync, ScopeDiscordBot, ScopeReadOnly:
		return true
	default:
		return false
	}
}

// SignSession creates a compact HMAC-SHA256 signed session cookie value.
func SignSession(secret string, claims SessionClaims) (string, error) {
	if secret == "" {
		return "", errors.New("session secret is required")
	}
	payload, err := json.Marshal(claims)
	if err != nil {
		return "", err
	}
	b64 := base64.RawURLEncoding.EncodeToString(payload)
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(b64))
	sig := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	return b64 + "." + sig, nil
}

// VerifySession validates signature and expiration of a session token.
func VerifySession(secret, token string, now time.Time) (SessionClaims, error) {
	var empty SessionClaims
	if secret == "" || token == "" {
		return empty, errors.New("unauthorized")
	}
	parts := strings.Split(token, ".")
	if len(parts) != 2 {
		return empty, errors.New("malformed token")
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(parts[0]))
	expectedSig := mac.Sum(nil)

	gotSig, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil || subtle.ConstantTimeCompare(expectedSig, gotSig) != 1 {
		return empty, errors.New("invalid signature")
	}
	rawJSON, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return empty, errors.New("invalid payload")
	}
	var claims SessionClaims
	if err := json.Unmarshal(rawJSON, &claims); err != nil {
		return empty, fmt.Errorf("decode claims: %w", err)
	}
	if claims.Exp <= now.Unix() {
		return empty, errors.New("session expired")
	}
	return claims, nil
}

// MaskWebhookURL hides the sensitive Discord webhook token segment.
func MaskWebhookURL(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	idx := strings.LastIndex(trimmed, "/")
	if idx <= 0 || len(trimmed)-idx <= 6 {
		return "https://discord.com/api/webhooks/***"
	}
	prefix := trimmed[:idx+1]
	token := trimmed[idx+1:]
	if len(token) <= 8 {
		return prefix + "***"
	}
	return prefix + token[:4] + "..." + token[len(token)-4:]
}
