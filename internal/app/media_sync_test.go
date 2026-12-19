package app

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/0xjax/scrcpy-gui/internal/config"
	"github.com/0xjax/scrcpy-gui/internal/paths"
	"github.com/0xjax/scrcpy-gui/internal/scrcpy"
)

func TestMediaSyncPauseIdleAutoClear(t *testing.T) {
	tmp := t.TempDir()
	p := paths.NewForRoot(tmp)
	cfg := config.CreateDefault()
	a := New(p, cfg, nil)
	a.disableDeviceActions = true
	a.mediaIdleTimeoutOverride = 40 * time.Millisecond

	var (
		mu     sync.Mutex
		events []bool
	)
	doneCh := make(chan struct{}, 4)
	a.mediaSyncHook = func(active bool, st scrcpy.DeviceMediaState) {
		mu.Lock()
		events = append(events, active)
		mu.Unlock()
		doneCh <- struct{}{}
	}

	// Playing activates SMTC without idle timeout.
	a.applyDeviceMediaState(scrcpy.DeviceMediaState{
		Active:  true,
		Package: "com.luna.music",
		State:   scrcpy.MediaStatePlaying,
		Title:   "Song A",
	})
	<-doneCh

	// Paused keeps SMTC active briefly, then auto-clears after idle timeout.
	a.applyDeviceMediaState(scrcpy.DeviceMediaState{
		Active:  true,
		Package: "com.luna.music",
		State:   scrcpy.MediaStatePaused,
		Title:   "Song A",
	})
	<-doneCh

	select {
	case <-doneCh:
	case <-time.After(500 * time.Millisecond):
		t.Fatal("expected idle paused SMTC state to auto-clear")
	}

	mu.Lock()
	defer mu.Unlock()
	if len(events) != 3 || !events[0] || !events[1] || events[2] {
		t.Fatalf("unexpected SMTC active sequence: %v, want [true true false]", events)
	}
}

func TestMediaSyncArtworkFallbackToAppIcon(t *testing.T) {
	tmp := t.TempDir()
	p := paths.NewForRoot(tmp)
	if err := os.MkdirAll(p.IconsDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	iconBytes := []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A}
	iconPath := filepath.Join(p.IconsDir(), "com.example.player.png")
	if err := os.WriteFile(iconPath, iconBytes, 0o644); err != nil {
		t.Fatal(err)
	}

	a := New(p, config.CreateDefault(), nil)

	// Inline artwork takes precedence over app icon fallback.
	inlineArt := []byte{0xFF, 0xD8, 0xFF, 0xE0}
	key, data := a.resolveMediaArtwork(scrcpy.DeviceMediaState{
		Package: "com.example.player",
		ArtHash: "abc123",
		Artwork: inlineArt,
	})
	if key != "art:abc123" || len(data) != len(inlineArt) {
		t.Fatalf("expected inline artwork, got key=%q len=%d", key, len(data))
	}

	// Missing inline artwork falls back to cached/saved app icon.
	key2, data2 := a.resolveMediaArtwork(scrcpy.DeviceMediaState{
		Package: "com.example.player",
	})
	if key2 == "" || len(data2) != len(iconBytes) {
		t.Fatalf("expected fallback app icon, got key=%q len=%d", key2, len(data2))
	}
}

func TestMediaSyncCommandRoutingAndSettingsPersistence(t *testing.T) {
	tmp := t.TempDir()
	p := paths.NewForRoot(tmp)
	cfg := config.CreateDefault()
	if !cfg.Defaults.SyncMediaControls {
		t.Fatal("expected SyncMediaControls default true")
	}

	a := New(p, cfg, nil)
	a.disableDeviceActions = true
	a.mediaWatchSerial = "TEST-SERIAL"

	var gotSerial string
	var gotCmd scrcpy.MediaCommand
	var gotSeek int64
	a.mediaCommandHook = func(serial string, cmd scrcpy.MediaCommand, seekPosMs int64) {
		gotSerial = serial
		gotCmd = cmd
		gotSeek = seekPosMs
	}

	a.handleSMTCCommand(scrcpy.MediaCmdSeek, 32100)
	if gotSerial != "TEST-SERIAL" || gotCmd != scrcpy.MediaCmdSeek || gotSeek != 32100 {
		t.Fatalf("unexpected routed command: serial=%q cmd=%q seek=%d", gotSerial, gotCmd, gotSeek)
	}

	next := cfg.Defaults
	next.SyncMediaControls = false
	if err := a.SaveSettings(next); err != nil {
		t.Fatalf("SaveSettings failed: %v", err)
	}
	reloaded, err := config.Load(p)
	if err != nil {
		t.Fatalf("config.Load failed: %v", err)
	}
	if reloaded.Defaults.SyncMediaControls {
		t.Fatal("expected SyncMediaControls=false to persist")
	}
}

func TestExplicitAudioBridgeLifecycleAndZeroGapWindowClose(t *testing.T) {
	tmp := t.TempDir()
	p := paths.NewForRoot(tmp)
	cfg := config.CreateDefault()
	cfg.Apps = []config.AppEntry{
		{Name: "汽水音乐", Package: "com.luna.music"},
	}

	a := New(p, cfg, nil)
	a.disableNativeLaunch = true
	a.disableDeviceActions = true
	a.trackMockSessions = true
	a.mu.Lock()
	a.lastDevice = scrcpy.DeviceStatus{
		State:          scrcpy.StateConnected,
		SelectedSerial: "SER-AUDIO",
		Devices:        []scrcpy.ConnectedDevice{{Serial: "SER-AUDIO", Label: "Phone · 无线", IsWireless: true}},
	}
	a.selectedSerial = "SER-AUDIO"
	a.mu.Unlock()

	var (
		mu           sync.Mutex
		relayActions []string
		launchArgs   [][]string
		smtcCmds     []scrcpy.MediaCommand
	)
	a.audioRelayHook = func(action, serial string, args []string) {
		mu.Lock()
		relayActions = append(relayActions, action+":"+serial)
		mu.Unlock()
	}
	a.launchArgsHook = func(args []string) {
		mu.Lock()
		launchArgs = append(launchArgs, args)
		mu.Unlock()
	}
	a.mediaCommandHook = func(serial string, cmd scrcpy.MediaCommand, seekPosMs int64) {
		mu.Lock()
		smtcCmds = append(smtcCmds, cmd)
		mu.Unlock()
	}

	// 1. Turning ON explicit Audio Bridge starts standalone headless audioRelay immediately (no window required).
	a.ToggleAudioBridgeAsync()
	if !a.audioBridgeActive.Peek() {
		t.Fatal("expected audioBridgeActive=true after ToggleAudioBridgeAsync")
	}
	mu.Lock()
	if len(relayActions) != 1 || relayActions[0] != "start:SER-AUDIO" {
		mu.Unlock()
		t.Fatalf("expected immediate audioRelay start, got %v", relayActions)
	}
	mu.Unlock()

	// 2. Opening a music window while Audio Bridge is ON reuses the existing relay (--no-audio) with zero gap.
	a.LaunchApp(0, false)
	mu.Lock()
	if len(launchArgs) != 1 {
		mu.Unlock()
		t.Fatalf("expected 1 launchArgs entry, got %d", len(launchArgs))
	}
	hasNoAudio := false
	for _, arg := range launchArgs[0] {
		if arg == "--no-audio" {
			hasNoAudio = true
			break
		}
	}
	if !hasNoAudio {
		mu.Unlock()
		t.Fatalf("expected launched app to pass --no-audio when Audio Bridge already owns audio, got %v", launchArgs[0])
	}
	sessID := a.sessions[0].ID
	mu.Unlock()

	// 3. Closing the music window leaves audioRelay untouched (no stop/restart, no heuristic PLAY command).
	a.CloseSession(sessID, false)
	mu.Lock()
	if len(relayActions) != 1 || len(smtcCmds) != 0 {
		mu.Unlock()
		t.Fatalf("expected zero relay churn and zero blind SMTC commands on window close, relays=%v cmds=%v", relayActions, smtcCmds)
	}
	mu.Unlock()

	// 4. Turning OFF explicit Audio Bridge immediately stops headless audioRelay and returns audio to phone.
	a.ToggleAudioBridgeAsync()
	if a.audioBridgeActive.Peek() {
		t.Fatal("expected audioBridgeActive=false after second toggle")
	}
	mu.Lock()
	defer mu.Unlock()
	if len(relayActions) != 2 || relayActions[1] != "stop:SER-AUDIO" {
		t.Fatalf("expected audioRelay stop when Audio Bridge disabled, got %v", relayActions)
	}
}

func TestClosingWindowWithoutAudioBridgeNeverHijacksAudio(t *testing.T) {
	tmp := t.TempDir()
	p := paths.NewForRoot(tmp)
	cfg := config.CreateDefault()

	a := New(p, cfg, nil)
	a.disableNativeLaunch = true
	a.disableDeviceActions = true
	a.trackMockSessions = true
	a.mu.Lock()
	a.lastDevice = scrcpy.DeviceStatus{
		State:          scrcpy.StateConnected,
		SelectedSerial: "SER-VID",
	}
	a.selectedSerial = "SER-VID"
	a.mu.Unlock()

	relayStarted := 0
	cmdCount := 0
	a.audioRelayHook = func(action, serial string, args []string) {
		if action == "start" {
			relayStarted++
		}
	}
	a.mediaCommandHook = func(serial string, cmd scrcpy.MediaCommand, seekPosMs int64) {
		cmdCount++
	}

	// Simulate watching a video app that registers MediaSession, then closing its window.
	sessID, _ := a.launchManagedWithMeta(
		[]string{"-s", "SER-VID"},
		"红果短剧", "com.phoenix.read", "SER-VID",
		false, false, true, true,
		scrcpy.WindowAdjustOptions{}, managedLaunchMeta{},
	)
	a.applyDeviceMediaState(scrcpy.DeviceMediaState{
		Active:  true,
		Package: "com.phoenix.read",
		State:   scrcpy.MediaStatePlaying,
		Title:   "Episode 1",
	})
	a.CloseSession(sessID, false)

	if relayStarted != 0 || cmdCount != 0 {
		t.Fatalf("expected zero relay hijacking and zero auto-resume commands when Audio Bridge is OFF, got relay=%d cmds=%d", relayStarted, cmdCount)
	}

	// Verify tray menu item reflects Audio Bridge checkbox state.
	found := false
	for _, item := range a.buildTrayMenuItems() {
		if item != nil && item.Label == "电脑音频直通" {
			found = true
			if item.Checked {
				t.Fatal("expected tray Audio Bridge checkbox unchecked while OFF")
			}
		}
	}
	if !found {
		t.Fatal("expected 电脑音频直通 item in tray menu")
	}
}
