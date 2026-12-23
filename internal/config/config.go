package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

// Config holds user preferences and backend settings for sotto.
type Config struct {
	Backend    string `json:"backend"`     // "auto", "cider", "musicapp", "demo"
	CiderURL   string `json:"cider_url"`   // default http://127.0.0.1:10767
	CiderToken string `json:"cider_token"` // optional API token from Cider Settings -> Connectivity
}

// Default returns sensible cross-platform defaults.
func Default() Config {
	return Config{
		Backend:  "auto",
		CiderURL: "http://127.0.0.1:10767",
	}
}

// Path returns ~/.config/sotto/config.json (or OS config dir equivalent).
func Path() string {
	if xdg := os.Getenv("XDG_CONFIG_HOME"); xdg != "" {
		return filepath.Join(xdg, "sotto", "config.json")
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		return filepath.Join(home, ".config", "sotto", "config.json")
	}
	return "sotto.json"
}

// Load reads config from disk if present and applies environment variable overrides.
func Load() Config {
	cfg := Default()
	if data, err := os.ReadFile(Path()); err == nil {
		_ = json.Unmarshal(data, &cfg)
	}
	if cfg.Backend == "" {
		cfg.Backend = "auto"
	}
	if cfg.CiderURL == "" {
		cfg.CiderURL = "http://127.0.0.1:10767"
	}
	cfg.CiderURL = strings.TrimRight(cfg.CiderURL, "/")

	if v := os.Getenv("SOTTO_BACKEND"); v != "" {
		cfg.Backend = v
	}
	if v := os.Getenv("SOTTO_CIDER_URL"); v != "" {
		cfg.CiderURL = strings.TrimRight(v, "/")
	}
	if v := os.Getenv("SOTTO_CIDER_TOKEN"); v != "" {
		cfg.CiderToken = v
	}
	return cfg
}
