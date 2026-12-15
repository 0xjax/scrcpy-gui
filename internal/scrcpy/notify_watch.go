package scrcpy

import (
	"bufio"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/0xjax/scrcpy-gui/internal/paths"
	"github.com/0xjax/scrcpy-gui/internal/runtime"
)

const watcherStartupReplayGrace = 350 * time.Millisecond

// DeviceEventCallbacks receives Android logcat event transitions for notifications and power/lock changes.
type DeviceEventCallbacks struct {
	WatchNotifications bool
	OnNotification     func()
	OnPowerLock        func()
}

// IsNotificationEventLine reports whether an Android `logcat -b events` line represents
// a notification enqueue or cancel transition.
func IsNotificationEventLine(line string) bool {
	return strings.Contains(line, "notification_enqueue") ||
		strings.Contains(line, "notification_cancel") ||
		strings.Contains(line, "notification_canceled") ||
		strings.Contains(line, "notification_cancel_all")
}

// IsDevicePowerLockEventLine reports whether an Android `logcat -b events` line represents
// a keyguard, screen power, or wakefulness transition.
func IsDevicePowerLockEventLine(line string) bool {
	return strings.Contains(line, "wm_set_keyguard_shown") ||
		strings.Contains(line, "wm_set_keyguard_occluded") ||
		strings.Contains(line, "screen_toggled") ||
		strings.Contains(line, "power_screen_state")
}

// WatchNotificationEvents streams Android notification event log lines over ADB and invokes
// onEvent whenever a notification is posted, updated, or dismissed.
func WatchNotificationEvents(ctx context.Context, p *paths.Paths, serial string, onEvent func()) error {
	return WatchDeviceEvents(ctx, p, serial, DeviceEventCallbacks{
		WatchNotifications: true,
		OnNotification:     onEvent,
	})
}

// WatchDeviceEvents streams Android notification and/or power/lock event log lines over ADB
// in a single logcat process and dispatches callbacks as matching events arrive.
func WatchDeviceEvents(ctx context.Context, p *paths.Paths, serial string, cb DeviceEventCallbacks) error {
	watchNotifs := cb.WatchNotifications && cb.OnNotification != nil
	watchPowerLock := cb.OnPowerLock != nil
	if !watchNotifs && !watchPowerLock {
		return nil
	}

	adbExe := runtime.AdbExe(p)
	if _, err := os.Stat(adbExe); err != nil {
		return errors.New("未找到 adb.exe")
	}

	shellArgs := []string{"shell", "logcat", "-b", "events", "-T", "1"}
	if watchNotifs {
		shellArgs = append(shellArgs,
			"notification_enqueue:I",
			"notification_cancel:I",
			"notification_canceled:I",
			"notification_cancel_all:I",
		)
	}
	if watchPowerLock {
		shellArgs = append(shellArgs,
			"wm_set_keyguard_shown:I",
			"wm_set_keyguard_occluded:I",
			"screen_toggled:I",
			"power_screen_state:I",
		)
	}
	shellArgs = append(shellArgs, "*:S")

	args := adbArgs(serial, shellArgs...)
	cmd := exec.CommandContext(ctx, adbExe, args...)
	cmd.Dir = filepath.Dir(adbExe)
	hideWindow(cmd)

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}

	done := make(chan struct{})
	defer close(done)
	go func() {
		select {
		case <-ctx.Done():
			if cmd.Process != nil {
				_ = cmd.Process.Kill()
			}
		case <-done:
		}
	}()

	startedAt := time.Now()
	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 0, 16*1024), 256*1024)
	for scanner.Scan() {
		line := scanner.Text()
		// Ignore the initial `-T 1` historical line replayed immediately on attach.
		if time.Since(startedAt) < watcherStartupReplayGrace {
			continue
		}
		if watchNotifs && IsNotificationEventLine(line) {
			cb.OnNotification()
		}
		if watchPowerLock && IsDevicePowerLockEventLine(line) {
			cb.OnPowerLock()
		}
	}

	waitErr := cmd.Wait()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if scanErr := scanner.Err(); scanErr != nil && waitErr == nil {
		return scanErr
	}
	return waitErr
}
