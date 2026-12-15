package config

import "strings"

// DefaultDisplay is the factory default virtual display spec (4:5 full-height capped at 1440px, 200 DPI).
const DefaultDisplay = "1152x1440/200"

// DefaultTitleBarTheme is the default scrcpy window title bar theme on Windows 11+.
const DefaultTitleBarTheme = "auto"

// DefaultFloatingBarMode is the default control bar display mode ("titlebar", "floating", or "off").
const DefaultFloatingBarMode = "titlebar"

// DefaultKeyboardMode is the default scrcpy keyboard injection backend ("sdk" or "uhid").
const DefaultKeyboardMode = "sdk"

// DefaultDisplayIMEPolicy is the default virtual display IME policy ("", "local", "fallback", or "hide").
const DefaultDisplayIMEPolicy = ""

// DefaultKeepUnlockedMinutes is the default auto-unlock keepalive duration while screen is off (0 = disabled).
const DefaultKeepUnlockedMinutes = 0

// NormalizeKeepUnlockedMinutes coerces m to a supported preset duration in minutes (0, 15, 30, or 60).
func NormalizeKeepUnlockedMinutes(m int) int {
	switch m {
	case 15, 30, 60:
		return m
	default:
		return DefaultKeepUnlockedMinutes
	}
}

// DefaultsConfig stores global launcher and scrcpy defaults matching data/apps.json.
type DefaultsConfig struct {
	Display              string `json:"display"`
	Bitrate              string `json:"bitrate"`
	FlexDisplay          bool   `json:"flexDisplay"`
	StayAwake            bool   `json:"stayAwake"`
	KeepActive           bool   `json:"keepActive"`
	TurnScreenOff        bool   `json:"turnScreenOff"`
	PowerOffOnClose      bool   `json:"powerOffOnClose"`
	NoSystemDecorations  bool   `json:"noSystemDecorations"`
	AfterLaunch          string `json:"afterLaunch"`
	CloseToTray          bool   `json:"closeToTray"`
	StopAppOnClose       bool   `json:"stopAppOnClose"`
	ForwardNotifications bool   `json:"forwardNotifications"`
	SilentNotifications  bool   `json:"silentNotifications"`
	Theme                string `json:"theme"`
	TitleBarTheme        string `json:"titleBarTheme"`
	FloatingBarMode      string `json:"floatingBarMode,omitempty"`
	GlobalHotkey         string `json:"globalHotkey,omitempty"`
	KeyboardMode         string `json:"keyboardMode,omitempty"`
	DisplayIMEPolicy     string `json:"displayImePolicy,omitempty"`
	KeepUnlockedMinutes  int    `json:"keepUnlockedMinutes,omitempty"`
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
		PowerOffOnClose:      false,
		NoSystemDecorations:  true,
		AfterLaunch:          "keep",
		CloseToTray:          true,
		StopAppOnClose:       false,
		ForwardNotifications: true,
		SilentNotifications:  false,
		Theme:                "system",
		TitleBarTheme:        DefaultTitleBarTheme,
		FloatingBarMode:      DefaultFloatingBarMode,
		GlobalHotkey:         "",
		KeyboardMode:         DefaultKeyboardMode,
		DisplayIMEPolicy:     DefaultDisplayIMEPolicy,
		KeepUnlockedMinutes:  DefaultKeepUnlockedMinutes,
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
