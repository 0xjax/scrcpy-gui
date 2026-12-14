package config

// DefaultsConfig stores global launcher and scrcpy defaults matching data/apps.json.
type DefaultsConfig struct {
	Display             string `json:"display"`
	Bitrate             string `json:"bitrate"`
	FlexDisplay         bool   `json:"flexDisplay"`
	StayAwake           bool   `json:"stayAwake"`
	KeepActive          bool   `json:"keepActive"`
	TurnScreenOff       bool   `json:"turnScreenOff"`
	PowerOffOnClose     bool   `json:"powerOffOnClose"`
	NoSystemDecorations bool   `json:"noSystemDecorations"`
	AfterLaunch         string `json:"afterLaunch"`
	CloseToTray         bool   `json:"closeToTray"`
	Theme               string `json:"theme"`
}

// AppEntry defines a launchable Android app card matching data/apps.json.
type AppEntry struct {
	Name      string `json:"name"`
	Package   string `json:"package"`
	Display   string `json:"display"`
	NoAudio   bool   `json:"noAudio"`
	Icon      string `json:"icon"`
	ExtraArgs string `json:"extraArgs"`
}

// AppConfig is the top-level persisted configuration schema.
type AppConfig struct {
	Defaults DefaultsConfig `json:"defaults"`
	Apps     []AppEntry     `json:"apps"`
}

// DefaultDefaults returns factory defaults for global settings.
func DefaultDefaults() DefaultsConfig {
	return DefaultsConfig{
		Display:             "1920x1200/160",
		Bitrate:             "16M",
		FlexDisplay:         true,
		StayAwake:           true,
		KeepActive:          true,
		TurnScreenOff:       false,
		PowerOffOnClose:     false,
		NoSystemDecorations: true,
		AfterLaunch:         "keep",
		CloseToTray:         true,
		Theme:               "system",
	}
}
