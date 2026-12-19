package config

import "strings"

// DefaultDisplay is the factory fallback virtual display spec (2:3 wide-portrait at 90% of 1440px cap, 200 DPI)
// when screen bounds are unavailable.
const DefaultDisplay = "864x1296/200"

// DefaultTitleBarTheme is the default scrcpy window title bar theme on Windows 11+.
const DefaultTitleBarTheme = "auto"

// DefaultFloatingBarMode is the default control bar display mode ("titlebar", "floating", or "off").
const DefaultFloatingBarMode = "titlebar"

// DefaultKeyboardMode is the default scrcpy keyboard injection backend ("uhid" or "sdk").
const DefaultKeyboardMode = "uhid"

// DefaultDisplayIMEPolicy is the default virtual display IME policy ("local", "fallback", or "hide").
const DefaultDisplayIMEPolicy = "local"

// DefaultsConfig stores global launcher and scrcpy defaults matching data/apps.json.
type DefaultsConfig struct {
	Display              string `json:"display"`
	Bitrate              string `json:"bitrate"`
	FlexDisplay          bool   `json:"flexDisplay"`
	StayAwake            bool   `json:"stayAwake"`
	KeepActive           bool   `json:"keepActive"`
	TurnScreenOff        bool   `json:"turnScreenOff"`
	NoSystemDecorations  bool   `json:"noSystemDecorations"`
	AfterLaunch          string `json:"afterLaunch"`
	CloseToTray          bool   `json:"closeToTray"`
	StopAppOnClose       bool   `json:"stopAppOnClose"`
	ForwardNotifications bool   `json:"forwardNotifications"`
	SilentNotifications  bool   `json:"silentNotifications"`
	SyncMediaControls    bool   `json:"syncMediaControls"`
	Theme                string `json:"theme"`
	TitleBarTheme        string `json:"titleBarTheme"`
	FloatingBarMode      string `json:"floatingBarMode,omitempty"`
	GlobalHotkey         string `json:"globalHotkey,omitempty"`
	KeyboardMode         string `json:"keyboardMode,omitempty"`
	DisplayIMEPolicy     string `json:"displayImePolicy,omitempty"`
}

// AppEntry defines a launchable Android app card matching data/apps.json.
type AppEntry struct {
	Name        string `json:"name"`
	Package     string `json:"package"`
	Display     string `json:"display"`
	NoAudio     bool   `json:"noAudio"`
	StopOnClose string `json:"stopOnClose,omitempty"`
	Icon        string `json:"icon"`
	ExtraArgs   string `json:"extraArgs"`
}

// AppConfig is the top-level persisted configuration schema.
type AppConfig struct {
	Defaults DefaultsConfig `json:"defaults"`
	Apps     []AppEntry     `json:"apps"`
}

// DefaultDefaults returns factory defaults for global settings.
func DefaultDefaults() DefaultsConfig {
	return DefaultsConfig{
		Display:              DefaultDisplay,
		Bitrate:              "16M",
		FlexDisplay:          true,
		StayAwake:            true,
		KeepActive:           true,
		TurnScreenOff:        false,
		NoSystemDecorations:  true,
		AfterLaunch:          "keep",
		CloseToTray:          true,
		StopAppOnClose:       false,
		ForwardNotifications: true,
		SilentNotifications:  false,
		SyncMediaControls:    true,
		Theme:                "system",
		TitleBarTheme:        DefaultTitleBarTheme,
		FloatingBarMode:      DefaultFloatingBarMode,
		GlobalHotkey:         "",
		KeyboardMode:         DefaultKeyboardMode,
		DisplayIMEPolicy:     DefaultDisplayIMEPolicy,
	}
}

// ResolveStopOnClose resolves whether closing app's scrcpy window should also force-stop the Android app.
func ResolveStopOnClose(d DefaultsConfig, app AppEntry) bool {
	switch strings.ToLower(strings.TrimSpace(app.StopOnClose)) {
	case "always":
		return true
	case "never":
		return false
	default:
		return d.StopAppOnClose
	}
}

// IsKeepBackground reports whether app explicitly opts into staying alive in background ("never").
func IsKeepBackground(app AppEntry) bool {
	return strings.EqualFold(strings.TrimSpace(app.StopOnClose), "never")
}
