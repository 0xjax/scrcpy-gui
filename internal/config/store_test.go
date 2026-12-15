package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/0xjax/scrcpy-gui/internal/paths"
)

func TestDefaultDisplayAndNormalize(t *testing.T) {
	if DefaultDisplay != "1152x1440/200" {
		t.Fatalf("DefaultDisplay = %q, want %q", DefaultDisplay, "1152x1440/200")
	}
	if got := DefaultDefaults().Display; got != DefaultDisplay {
		t.Fatalf("DefaultDefaults().Display = %q, want %q", got, DefaultDisplay)
	}
	if DefaultTitleBarTheme != "auto" {
		t.Fatalf("DefaultTitleBarTheme = %q, want %q", DefaultTitleBarTheme, "auto")
	}
	if got := DefaultDefaults().TitleBarTheme; got != DefaultTitleBarTheme {
		t.Fatalf("DefaultDefaults().TitleBarTheme = %q, want %q", got, DefaultTitleBarTheme)
	}
	def := DefaultDefaults()
	if def.StopAppOnClose || !def.ForwardNotifications || def.SilentNotifications {
		t.Fatalf("unexpected default notification/stop flags: %+v", def)
	}
	if def.FloatingBarMode != DefaultFloatingBarMode || def.GlobalHotkey != "" {
		t.Fatalf("unexpected default floatingBarMode/globalHotkey: %+v", def)
	}
	if def.KeyboardMode != DefaultKeyboardMode || def.DisplayIMEPolicy != DefaultDisplayIMEPolicy {
		t.Fatalf("unexpected default keyboard/ime settings: %+v", def)
	}

	cfg := &AppConfig{
		Apps: []AppEntry{
			{Name: "A", Package: "com.a", StopOnClose: " ALWAYS "},
			{Name: "B", Package: "com.b", StopOnClose: "Never"},
			{Name: "C", Package: "com.c", StopOnClose: "follow"},
			{Name: "D", Package: "com.d", StopOnClose: "bad"},
		},
	}
	Normalize(cfg)
	if cfg.Defaults.Display != DefaultDisplay {
		t.Fatalf("Normalize empty Display = %q, want %q", cfg.Defaults.Display, DefaultDisplay)
	}
	if cfg.Defaults.TitleBarTheme != DefaultTitleBarTheme {
		t.Fatalf("Normalize empty TitleBarTheme = %q, want %q", cfg.Defaults.TitleBarTheme, DefaultTitleBarTheme)
	}
	if cfg.Apps[0].StopOnClose != "always" || cfg.Apps[1].StopOnClose != "never" || cfg.Apps[2].StopOnClose != "" || cfg.Apps[3].StopOnClose != "" {
		t.Fatalf("unexpected normalized StopOnClose values: %+v", cfg.Apps)
	}

	cfgNil := &AppConfig{}
	Normalize(cfgNil)
	if cfgNil.Apps == nil {
		t.Fatal("expected Normalize to initialize non-nil Apps slice")
	}

	if ResolveStopOnClose(DefaultsConfig{StopAppOnClose: false}, AppEntry{}) {
		t.Fatal("expected global false + empty StopOnClose -> false")
	}
	if !ResolveStopOnClose(DefaultsConfig{StopAppOnClose: true}, AppEntry{}) {
		t.Fatal("expected global true + empty StopOnClose -> true")
	}
	if !ResolveStopOnClose(DefaultsConfig{StopAppOnClose: false}, AppEntry{StopOnClose: "always"}) {
		t.Fatal("expected StopOnClose=always to override global false")
	}
	if ResolveStopOnClose(DefaultsConfig{StopAppOnClose: true}, AppEntry{StopOnClose: "never"}) {
		t.Fatal("expected StopOnClose=never to override global true")
	}

	invalid := &AppConfig{Defaults: DefaultsConfig{TitleBarTheme: "neon"}}
	Normalize(invalid)
	if invalid.Defaults.TitleBarTheme != DefaultTitleBarTheme {
		t.Fatalf("Normalize invalid TitleBarTheme = %q, want %q", invalid.Defaults.TitleBarTheme, DefaultTitleBarTheme)
	}

	for _, valid := range []string{"auto", "dark", "light", "follow", "system", " LIGHT ", " AUTO "} {
		c := &AppConfig{Defaults: DefaultsConfig{TitleBarTheme: valid}}
		Normalize(c)
		want := valid
		switch valid {
		case " LIGHT ":
			want = "light"
		case " AUTO ":
			want = "auto"
		}
		if c.Defaults.TitleBarTheme != want {
			t.Fatalf("Normalize(%q) TitleBarTheme = %q, want %q", valid, c.Defaults.TitleBarTheme, want)
		}
	}
}

func TestLoadPreservesSavedDisplay(t *testing.T) {
	p := paths.NewForRoot(t.TempDir())
	if err := os.MkdirAll(p.DataDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	const saved = `{
  "defaults": {
    "display": "1920x1200/160"
  },
  "apps": [
    {
      "name": "Settings",
      "package": "com.android.settings"
    }
  ]
}
`
	if err := os.WriteFile(filepath.Join(p.DataDir(), "apps.json"), []byte(saved), 0o644); err != nil {
		t.Fatal(err)
	}

	loaded, err := Load(p)
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	if loaded.Defaults.Display != "1920x1200/160" {
		t.Fatalf("Load overwrote saved Display: got %q, want %q", loaded.Defaults.Display, "1920x1200/160")
	}
	if loaded.Defaults.TitleBarTheme != DefaultTitleBarTheme {
		t.Fatalf("Load missing TitleBarTheme = %q, want %q", loaded.Defaults.TitleBarTheme, DefaultTitleBarTheme)
	}
	if !loaded.Defaults.ForwardNotifications || loaded.Defaults.StopAppOnClose || loaded.Defaults.SilentNotifications {
		t.Fatalf("Load missing new flags unexpected: %+v", loaded.Defaults)
	}
	if loaded.Defaults.FloatingBarMode != DefaultFloatingBarMode || loaded.Defaults.GlobalHotkey != "" {
		t.Fatalf("Load missing floating bar defaults: %+v", loaded.Defaults)
	}
	if loaded.Apps[0].StopOnClose != "" {
		t.Fatalf("Load missing app StopOnClose = %q, want empty", loaded.Apps[0].StopOnClose)
	}
}

func TestFloatingBarAndHotkeyNormalizeAndRoundTrip(t *testing.T) {
	invalid := &AppConfig{Defaults: DefaultsConfig{
		FloatingBarMode: "invalid-mode",
		GlobalHotkey:    "  Alt+Shift+S  ",
	}}
	Normalize(invalid)
	if invalid.Defaults.FloatingBarMode != "off" {
		t.Fatalf("Normalize invalid FloatingBarMode = %q, want off", invalid.Defaults.FloatingBarMode)
	}
	if invalid.Defaults.GlobalHotkey != "Alt+Shift+S" {
		t.Fatalf("Normalize trimmed GlobalHotkey = %q, want Alt+Shift+S", invalid.Defaults.GlobalHotkey)
	}

	for _, tc := range []struct {
		raw  string
		want string
	}{
		{"", DefaultFloatingBarMode},
		{"titlebar", "titlebar"},
		{"running", "titlebar"},
		{"always", "titlebar"},
		{" ALWAYS ", "titlebar"},
		{"floating", "floating"},
		{" FLOATING ", "floating"},
		{"off", "off"},
	} {
		c := &AppConfig{Defaults: DefaultsConfig{FloatingBarMode: tc.raw, GlobalHotkey: "Ctrl+Shift+Space"}}
		Normalize(c)
		if c.Defaults.FloatingBarMode != tc.want {
			t.Fatalf("Normalize(%q) FloatingBarMode = %q, want %q", tc.raw, c.Defaults.FloatingBarMode, tc.want)
		}
	}

	p := paths.NewForRoot(t.TempDir())
	roundTrip := CreateDefault()
	roundTrip.Defaults.FloatingBarMode = "floating"
	roundTrip.Defaults.GlobalHotkey = "Alt+Shift+S"
	if err := Save(p, roundTrip); err != nil {
		t.Fatalf("Save failed: %v", err)
	}
	loaded, err := Load(p)
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	if loaded.Defaults.FloatingBarMode != "floating" || loaded.Defaults.GlobalHotkey != "Alt+Shift+S" {
		t.Fatalf("unexpected round-trip defaults: %+v", loaded.Defaults)
	}
}

func TestKeyboardAndDisplayIMENormalizeAndRoundTrip(t *testing.T) {
	invalid := &AppConfig{Defaults: DefaultsConfig{
		KeyboardMode:     "magic",
		DisplayIMEPolicy: "floating-anywhere",
	}}
	Normalize(invalid)
	if invalid.Defaults.KeyboardMode != DefaultKeyboardMode || invalid.Defaults.DisplayIMEPolicy != DefaultDisplayIMEPolicy {
		t.Fatalf("Normalize invalid keyboard/ime = %+v, want defaults", invalid.Defaults)
	}

	for _, tc := range []struct {
		kbIn, kbWant   string
		imeIn, imeWant string
	}{
		{"sdk", "sdk", "", ""},
		{" UHID ", "uhid", " LOCAL ", "local"},
		{"SDK", "sdk", "Fallback", "fallback"},
		{"uhid", "uhid", "HIDE", "hide"},
	} {
		c := &AppConfig{Defaults: DefaultsConfig{KeyboardMode: tc.kbIn, DisplayIMEPolicy: tc.imeIn}}
		Normalize(c)
		if c.Defaults.KeyboardMode != tc.kbWant || c.Defaults.DisplayIMEPolicy != tc.imeWant {
			t.Fatalf("Normalize(%q,%q) = (%q,%q), want (%q,%q)", tc.kbIn, tc.imeIn, c.Defaults.KeyboardMode, c.Defaults.DisplayIMEPolicy, tc.kbWant, tc.imeWant)
		}
	}

	p := paths.NewForRoot(t.TempDir())
	rt := CreateDefault()
	rt.Defaults.KeyboardMode = "uhid"
	rt.Defaults.DisplayIMEPolicy = "local"
	if err := Save(p, rt); err != nil {
		t.Fatalf("Save failed: %v", err)
	}
	loaded, err := Load(p)
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	if loaded.Defaults.KeyboardMode != "uhid" || loaded.Defaults.DisplayIMEPolicy != "local" {
		t.Fatalf("unexpected round-trip keyboard/ime: %+v", loaded.Defaults)
	}
}

func TestKeepUnlockedMinutesNormalizeAndRoundTrip(t *testing.T) {
	if def := DefaultDefaults(); def.KeepUnlockedMinutes != 0 {
		t.Fatalf("expected default KeepUnlockedMinutes = 0, got %d", def.KeepUnlockedMinutes)
	}

	for _, tc := range []struct {
		in, want int
	}{
		{-1, 0},
		{0, 0},
		{10, 0},
		{15, 15},
		{30, 30},
		{60, 60},
		{120, 0},
	} {
		c := &AppConfig{Defaults: DefaultsConfig{KeepUnlockedMinutes: tc.in}}
		Normalize(c)
		if c.Defaults.KeepUnlockedMinutes != tc.want {
			t.Fatalf("Normalize(KeepUnlockedMinutes=%d) = %d, want %d", tc.in, c.Defaults.KeepUnlockedMinutes, tc.want)
		}
	}

	p := paths.NewForRoot(t.TempDir())
	for _, wantMins := range []int{15, 30, 60, 0} {
		rt := CreateDefault()
		rt.Defaults.KeepUnlockedMinutes = wantMins
		if err := Save(p, rt); err != nil {
			t.Fatalf("Save(%d) failed: %v", wantMins, err)
		}
		loaded, err := Load(p)
		if err != nil {
			t.Fatalf("Load(%d) failed: %v", wantMins, err)
		}
		if loaded.Defaults.KeepUnlockedMinutes != wantMins {
			t.Fatalf("round-trip KeepUnlockedMinutes = %d, want %d", loaded.Defaults.KeepUnlockedMinutes, wantMins)
		}
	}
}
