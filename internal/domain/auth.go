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
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"
)

const (
	ScopePluginSync = "plugin_sync"
	ScopeDiscordBot = "discord_bot"
	ScopeReadOnly   = "readonly"
)

// SessionClaims represents a signed browser session token.
type SessionClaims struct {
	Subject string `json:"sub"`
	Role    string `json:"role"`
	Name    string `json:"name"`
	Exp     int64  `json:"exp"`
}

// HashPassword hashes a plaintext password with bcrypt.
func HashPassword(password string) (string, error) {
	if len(password) < 8 {
		return "", errors.New("password must be at least 8 characters")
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
