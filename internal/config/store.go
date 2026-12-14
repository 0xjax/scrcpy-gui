package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"github.com/0xjax/scrcpy-gui/internal/paths"
)

// CreateDefault returns the initial starter configuration with the universal Android Settings app.
func CreateDefault() *AppConfig {
	return &AppConfig{
		Defaults: DefaultDefaults(),
		Apps: []AppEntry{
			{Name: "Settings", Package: "com.android.settings"},
		},
	}
}

// Normalize coerces enum fields and ensures non-nil slices.
func Normalize(cfg *AppConfig) {
	if cfg == nil {
		return
	}
	if cfg.Defaults.Display == "" {
		cfg.Defaults.Display = "1920x1200/160"
	}
	if cfg.Defaults.Bitrate == "" {
		cfg.Defaults.Bitrate = "16M"
	}

	afterLaunch := strings.ToLower(strings.TrimSpace(cfg.Defaults.AfterLaunch))
	switch afterLaunch {
	case "keep", "minimize", "exit":
	default:
		afterLaunch = "keep"
	}
	cfg.Defaults.AfterLaunch = afterLaunch

	theme := strings.ToLower(strings.TrimSpace(cfg.Defaults.Theme))
	switch theme {
	case "light", "dark", "system":
	default:
		theme = "system"
	}
	cfg.Defaults.Theme = theme

	if cfg.Apps == nil {
		cfg.Apps = []AppEntry{}
	}
}

// Load reads data/apps.json, creating it if missing or falling back to defaults if corrupt.
func Load(p *paths.Paths) (*AppConfig, error) {
	cfgPath := p.ConfigPath()
	raw, err := os.ReadFile(cfgPath)
	if os.IsNotExist(err) {
		fresh := CreateDefault()
		if saveErr := Save(p, fresh); saveErr != nil {
			return fresh, saveErr
		}
		return fresh, nil
	}
	if err != nil {
		return CreateDefault(), err
	}

	cfg := &AppConfig{
		Defaults: DefaultDefaults(),
		Apps:     []AppEntry{},
	}
	if err := json.Unmarshal(raw, cfg); err != nil {
		return CreateDefault(), err
	}
	Normalize(cfg)
	return cfg, nil
}

// Save atomically persists cfg to data/apps.json as 2-space indented UTF-8 JSON.
func Save(p *paths.Paths, cfg *AppConfig) error {
	if cfg == nil {
		return nil
	}
	Normalize(cfg)

	dataDir := p.DataDir()
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return err
	}

	encoded, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	encoded = append(encoded, '\n')

	cfgPath := p.ConfigPath()
	tmpFile, err := os.CreateTemp(dataDir, "apps-*.json.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmpFile.Name()

	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := tmpFile.Write(encoded); err != nil {
		_ = tmpFile.Close()
		return err
	}
	if err := tmpFile.Close(); err != nil {
		return err
	}

	destDir := filepath.Dir(cfgPath)
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, cfgPath); err != nil {
		// Fallback remove+rename if Windows destination lock interferes.
		_ = os.Remove(cfgPath)
		if err2 := os.Rename(tmpPath, cfgPath); err2 != nil {
			return err2
		}
	}
	cleanup = false
	return nil
}
