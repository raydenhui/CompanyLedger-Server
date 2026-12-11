package config

import (
	"os"
	"strings"
)

// Config holds runtime settings loaded from environment variables.
type Config struct {
	Port               string
	DataDir            string
	BaseURL            string
	SessionSecret      string
	AdminPassword      string
	FCName             string
	DiscordClientID    string
	DiscordClientSec   string
	DiscordAdminIDs    map[string]struct{}
	PublicReadOnly     bool
	Version            string
}

// LoadFromEnv reads runtime settings with safe lightweight defaults.
func LoadFromEnv() Config {
	port := strings.TrimSpace(os.Getenv("PORT"))
	if port == "" {
		port = "8080"
	}

	dataDir := strings.TrimSpace(os.Getenv("DATA_DIR"))
	if dataDir == "" {
		dataDir = "./data"
	}

	fcName := strings.TrimSpace(os.Getenv("FC_NAME"))
	if fcName == "" {
		fcName = "Free Company"
	}

	adminIDs := make(map[string]struct{})
	for _, raw := range strings.Split(os.Getenv("DISCORD_ADMIN_IDS"), ",") {
		if id := strings.TrimSpace(raw); id != "" {
			adminIDs[id] = struct{}{}
		}
	}

	pub := strings.EqualFold(strings.TrimSpace(os.Getenv("PUBLIC_READONLY")), "true") ||
		strings.TrimSpace(os.Getenv("PUBLIC_READONLY")) == "1"

	return Config{
		Port:             port,
		DataDir:          dataDir,
		BaseURL:          strings.TrimRight(strings.TrimSpace(os.Getenv("BASE_URL")), "/"),
		SessionSecret:    strings.TrimSpace(os.Getenv("SESSION_SECRET")),
		AdminPassword:    os.Getenv("ADMIN_PASSWORD"),
		FCName:           fcName,
		DiscordClientID:  strings.TrimSpace(os.Getenv("DISCORD_CLIENT_ID")),
		DiscordClientSec: strings.TrimSpace(os.Getenv("DISCORD_CLIENT_SECRET")),
		DiscordAdminIDs:  adminIDs,
		PublicReadOnly:   pub,
		Version:          "0.1.0",
	}
}

// DiscordEnabled reports whether Discord OAuth2 is configured.
func (c Config) DiscordEnabled() bool {
	return c.DiscordClientID != "" && c.DiscordClientSec != ""
}
