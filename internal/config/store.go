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
		cfg.Defaults.Display = DefaultDisplay
	}
	if cfg.Defaults.Bitrate == "" {
		cfg.Defaults.Bitrate = "16M"
	}

	afterLaunch := strings.ToLower(strings.TrimSpace(cfg.Defaults.AfterLaunch))
	switch afterLaunch {
	case "keep", "minimize", "tray", "exit":
	case "hide":
		afterLaunch = "tray"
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

	titleBarTheme := strings.ToLower(strings.TrimSpace(cfg.Defaults.TitleBarTheme))
	switch titleBarTheme {
	case "auto", "dark", "light", "follow", "system":
	default:
		titleBarTheme = DefaultTitleBarTheme
	}
	cfg.Defaults.TitleBarTheme = titleBarTheme

	floatingBarMode := strings.ToLower(strings.TrimSpace(cfg.Defaults.FloatingBarMode))
	switch floatingBarMode {
	case "", "titlebar", "running", "always":
		floatingBarMode = DefaultFloatingBarMode
	case "floating":
		floatingBarMode = "floating"
	case "off":
		floatingBarMode = "off"
	default:
		floatingBarMode = "off"
	}
	cfg.Defaults.FloatingBarMode = floatingBarMode
	cfg.Defaults.GlobalHotkey = strings.TrimSpace(cfg.Defaults.GlobalHotkey)

	kbMode := strings.ToLower(strings.TrimSpace(cfg.Defaults.KeyboardMode))
	switch kbMode {
	case "sdk", "uhid":
	default:
		kbMode = DefaultKeyboardMode
	}
	cfg.Defaults.KeyboardMode = kbMode

	imePolicy := strings.ToLower(strings.TrimSpace(cfg.Defaults.DisplayIMEPolicy))
	switch imePolicy {
	case "local", "fallback", "hide":
	default:
		imePolicy = DefaultDisplayIMEPolicy
	}
	cfg.Defaults.DisplayIMEPolicy = imePolicy

	if cfg.Apps == nil {
		cfg.Apps = []AppEntry{}
	}
	for i := range cfg.Apps {
		switch strings.ToLower(strings.TrimSpace(cfg.Apps[i].StopOnClose)) {
		case "always":
			cfg.Apps[i].StopOnClose = "always"
		case "never":
			cfg.Apps[i].StopOnClose = "never"
		default:
			cfg.Apps[i].StopOnClose = ""
		}
	}
}

// Load reads data/apps.json, creating it if missing or falling back to defaults if corrupt.
func Load(p *paths.Paths) (*AppConfig, error) {
	return LoadWithDefaultDisplay(p, "")
}

// LoadWithDefaultDisplay reads data/apps.json, using defaultDisplay when initializing a new
// config or recovering an empty Display setting, without overwriting existing saved values.
func LoadWithDefaultDisplay(p *paths.Paths, defaultDisplay string) (*AppConfig, error) {
	newDefaultCfg := func() *AppConfig {
		cfg := CreateDefault()
		if d := strings.TrimSpace(defaultDisplay); d != "" {
			cfg.Defaults.Display = d
		}
		return cfg
	}

	cfgPath := p.ConfigPath()
	raw, err := os.ReadFile(cfgPath)
	if os.IsNotExist(err) {
		fresh := newDefaultCfg()
		if saveErr := Save(p, fresh); saveErr != nil {
			return fresh, saveErr
		}
		return fresh, nil
	}
	if err != nil {
		return newDefaultCfg(), err
	}

	cfg := &AppConfig{
		Defaults: DefaultDefaults(),
		Apps:     []AppEntry{},
	}
	if err := json.Unmarshal(raw, cfg); err != nil {
		return newDefaultCfg(), err
	}
	if strings.TrimSpace(cfg.Defaults.Display) == "" {
		if d := strings.TrimSpace(defaultDisplay); d != "" {
			cfg.Defaults.Display = d
		}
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
