package app

import (
	"context"
	"log"
	"os"
	"strings"
	"time"

	"github.com/0xjax/scrcpy-gui/internal/config"
	"github.com/0xjax/scrcpy-gui/internal/scrcpy"
)

const (
	mediaPauseIdleTimeout = 10 * time.Minute
	maxFallbackIconBytes  = 2 * 1024 * 1024
)

// InitMediaSMTC binds Windows native System Media Transport Controls to the main window HWND.
func (a *App) InitMediaSMTC(hwnd uintptr) {
	if hwnd == 0 {
		return
	}
	a.mu.Lock()
	disableActions := a.disableDeviceActions
	a.mu.Unlock()
	if disableActions {
		return
	}

	ctrl, err := scrcpy.NewSMTCController(hwnd, a.handleSMTCCommand)
	if err != nil {
		log.Println("SMTC init warning:", err)
		return
	}

	a.mediaSyncMu.Lock()
	old := a.mediaSMTC
	a.mediaSMTC = ctrl
	lastSt := a.mediaLastState
	a.mediaSyncMu.Unlock()

	if old != nil {
		old.Close()
	}
	if lastSt.Active {
		a.applyDeviceMediaState(lastSt)
	}
}

// CloseMediaSMTC stops any active phone media watcher and releases the Windows SMTC controller.
func (a *App) CloseMediaSMTC() {
	a.ensureMediaSyncWatcher(false, "")
	a.mediaSyncMu.Lock()
	ctrl := a.mediaSMTC
	a.mediaSMTC = nil
	if a.mediaIdleTimer != nil {
		a.mediaIdleTimer.Stop()
		a.mediaIdleTimer = nil
	}
	a.mediaLastState = scrcpy.DeviceMediaState{}
	a.mediaSyncMu.Unlock()

	if ctrl != nil {
		ctrl.Close()
	}
}

func (a *App) ensureMediaSyncWatcher(connected bool, serial string) {
	a.mu.Lock()
	syncEnabled := a.cfg.Defaults.SyncMediaControls
	disableActions := a.disableDeviceActions
	a.mu.Unlock()

	cleanSerial := strings.TrimSpace(serial)
	want := connected && cleanSerial != "" && syncEnabled && !disableActions

	a.mediaSyncMu.Lock()
	if !want {
		if a.mediaWatchCancel != nil {
			a.mediaWatchCancel()
			a.mediaWatchCancel = nil
			a.mediaWatchSerial = ""
			a.mediaWatchHandle = nil
		}
		if a.mediaIdleTimer != nil {
			a.mediaIdleTimer.Stop()
			a.mediaIdleTimer = nil
		}
		a.mediaLastState = scrcpy.DeviceMediaState{}
		ctrl := a.mediaSMTC
		hook := a.mediaSyncHook
		a.mediaSyncMu.Unlock()
		if ctrl != nil {
			ctrl.Clear()
		}
		if hook != nil {
			hook(false, scrcpy.DeviceMediaState{})
		}
		return
	}

	if a.mediaWatchCancel != nil && a.mediaWatchSerial == cleanSerial {
		a.mediaSyncMu.Unlock()
		return
	}
	if a.mediaWatchCancel != nil {
		a.mediaWatchCancel()
		a.mediaWatchHandle = nil
	}
	if a.mediaIdleTimer != nil {
		a.mediaIdleTimer.Stop()
		a.mediaIdleTimer = nil
	}
	a.mediaLastState = scrcpy.DeviceMediaState{}

	ctx, cancel := context.WithCancel(context.Background())
	a.mediaWatchCancel = cancel
	a.mediaWatchSerial = cleanSerial
	ctrl := a.mediaSMTC
	a.mediaSyncMu.Unlock()

	if ctrl != nil {
		ctrl.Clear()
	}
	go a.runMediaSyncWatcher(ctx, cleanSerial)
}

func (a *App) runMediaSyncWatcher(ctx context.Context, serial string) {
	backoff := 3 * time.Second
	consecutiveFailures := 0
	for {
		if ctx.Err() != nil {
			return
		}
		started := time.Now()
		err := scrcpy.WatchDeviceMedia(
			ctx,
			a.paths,
			serial,
			func(h *scrcpy.MediaWatchHandle) {
				consecutiveFailures = 0
				a.mediaSyncMu.Lock()
				if a.mediaWatchSerial == serial {
					a.mediaWatchHandle = h
				}
				a.mediaSyncMu.Unlock()
			},
			func(st scrcpy.DeviceMediaState) {
				a.mediaSyncMu.Lock()
				stillCurrent := a.mediaWatchSerial == serial
				a.mediaSyncMu.Unlock()
				if !stillCurrent || ctx.Err() != nil {
					return
				}
				a.applyDeviceMediaState(st)
			},
		)

		a.mediaSyncMu.Lock()
		if a.mediaWatchSerial == serial {
			a.mediaWatchHandle = nil
		}
		a.mediaSyncMu.Unlock()

		if ctx.Err() != nil {
			return
		}
		if err != nil {
			consecutiveFailures++
			if consecutiveFailures >= 2 {
				a.clearSMTCDisplay()
			}
		}
		if time.Since(started) > 10*time.Second {
			backoff = 3 * time.Second
			consecutiveFailures = 0
		} else if backoff < 15*time.Second {
			backoff += 3 * time.Second
		}

		t := time.NewTimer(backoff)
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-t.C:
		}
	}
}

func (a *App) applyDeviceMediaState(st scrcpy.DeviceMediaState) {
	timeout := a.mediaIdleTimeoutDuration()

	if !st.Active || st.State == scrcpy.MediaStateNone || st.State == scrcpy.MediaStateStopped {
		a.clearSMTCDisplay()
		return
	}

	artKey, artBytes := a.resolveMediaArtwork(st)

	a.mediaSyncMu.Lock()
	a.mediaLastState = st
	if a.mediaIdleTimer != nil {
		a.mediaIdleTimer.Stop()
		a.mediaIdleTimer = nil
	}
	if st.State == scrcpy.MediaStatePaused && timeout > 0 {
		a.mediaIdleTimer = time.AfterFunc(timeout, func() {
			a.onMediaPauseIdleTimeout()
		})
	}
	ctrl := a.mediaSMTC
	hook := a.mediaSyncHook
	a.mediaSyncMu.Unlock()

	if ctrl != nil {
		ctrl.Update(st, artKey, artBytes)
	}
	if hook != nil {
		hook(true, st)
	}
}

func (a *App) onMediaPauseIdleTimeout() {
	a.mediaSyncMu.Lock()
	if !a.mediaLastState.Active || a.mediaLastState.State != scrcpy.MediaStatePaused {
		a.mediaSyncMu.Unlock()
		return
	}
	a.mediaIdleTimer = nil
	a.mediaLastState = scrcpy.DeviceMediaState{}
	ctrl := a.mediaSMTC
	hook := a.mediaSyncHook
	a.mediaSyncMu.Unlock()

	if ctrl != nil {
		ctrl.Clear()
	}
	if hook != nil {
		hook(false, scrcpy.DeviceMediaState{})
	}
}

func (a *App) clearSMTCDisplay() {
	a.mediaSyncMu.Lock()
	if a.mediaIdleTimer != nil {
		a.mediaIdleTimer.Stop()
		a.mediaIdleTimer = nil
	}
	a.mediaLastState = scrcpy.DeviceMediaState{}
	ctrl := a.mediaSMTC
	hook := a.mediaSyncHook
	a.mediaSyncMu.Unlock()

	if ctrl != nil {
		ctrl.Clear()
	}
	if hook != nil {
		hook(false, scrcpy.DeviceMediaState{})
	}
}

func (a *App) mediaIdleTimeoutDuration() time.Duration {
	a.mediaSyncMu.Lock()
	d := a.mediaIdleTimeoutOverride
	a.mediaSyncMu.Unlock()
	if d > 0 {
		return d
	}
	return mediaPauseIdleTimeout
}

func (a *App) resolveMediaArtwork(st scrcpy.DeviceMediaState) (string, []byte) {
	if len(st.Artwork) > 0 && st.ArtHash != "" {
		return "art:" + st.ArtHash, st.Artwork
	}
	if len(st.Artwork) > 0 {
		return "art:inline", st.Artwork
	}
	if st.Package == "" || a.paths == nil {
		return "", nil
	}
	iconPath := scrcpy.ResolveAnyIconPath(a.paths, config.AppEntry{Package: st.Package})
	if iconPath == "" {
		return "", nil
	}
	info, err := os.Stat(iconPath)
	if err != nil || info.IsDir() || info.Size() <= 0 || info.Size() > maxFallbackIconBytes {
		return "", nil
	}
	raw, err := os.ReadFile(iconPath)
	if err != nil || len(raw) == 0 {
		return "", nil
	}
	return "icon:" + st.Package + ":" + iconPath, raw
}

func (a *App) handleSMTCCommand(cmd scrcpy.MediaCommand, seekPosMs int64) {
	a.mediaSyncMu.Lock()
	serial := a.mediaWatchSerial
	handle := a.mediaWatchHandle
	hook := a.mediaCommandHook
	a.mediaSyncMu.Unlock()

	if hook != nil {
		hook(serial, cmd, seekPosMs)
		return
	}
	if handle != nil {
		if err := handle.SendCommand(cmd, seekPosMs); err == nil {
			return
		}
	}
	if serial == "" || cmd == scrcpy.MediaCmdSeek {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_ = scrcpy.DispatchMediaSessionCommand(ctx, a.paths, serial, cmd)
}
