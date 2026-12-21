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

// DeviceEventCallbacks receives Android logcat event transitions for notifications, power/lock changes,
// and system-aborted in-app activity launches.
type DeviceEventCallbacks struct {
	WatchNotifications      bool
	OnNotification          func()
	OnPowerLock             func()
	OnActivityLaunchBlocked func(pkg string)
}

// IsNotificationEventLine reports whether an Android `logcat -b events` line represents
// a non-ongoing notification enqueue or cancel transition.
// High-frequency ongoing/foreground-service enqueues (such as VPN speed meters updating every
// second) are filtered out here so they do not flood wireless ADB; they still reconcile on
// the 30s background ticker and when opening the Notifications tab.
func IsNotificationEventLine(line string) bool {
	if strings.Contains(line, "notification_enqueue") {
		if strings.Contains(line, "ONGOING_EVENT") || strings.Contains(line, "FOREGROUND_SERVICE") {
			return false
		}
		return true
	}
	return strings.Contains(line, "notification_cancel") ||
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

func isPackageStopByte(b byte) bool {
	return b == ' ' || b == '\t' || b == '}' || b == ',' || b == ';' || b == ']' || b == ')'
}

func extractCmpPackage(text string) string {
	idx := strings.Index(text, "cmp=")
	if idx < 0 {
		return ""
	}
	rest := text[idx+len("cmp="):]
	slash := strings.IndexByte(rest, '/')
	if slash <= 0 {
		return ""
	}
	return strings.TrimSpace(rest[:slash])
}

func extractDelimitedPackage(text, prefix string) string {
	idx := strings.Index(text, prefix)
	if idx < 0 {
		return ""
	}
	rest := strings.TrimLeft(text[idx+len(prefix):], " \t")
	end := 0
	for end < len(rest) && !isPackageStopByte(rest[end]) {
		end++
	}
	return strings.TrimSpace(rest[:end])
}

func sliceStartIntentBlock(line string) string {
	startIdx := strings.Index(line, "START ")
	if startIdx < 0 {
		return ""
	}
	rest := line[startIdx+len("START "):]
	openIdx := strings.IndexByte(rest, '{')
	if openIdx < 0 {
		return ""
	}
	depth := 0
	for i := openIdx; i < len(rest); i++ {
		switch rest[i] {
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return rest[openIdx : i+1]
			}
		}
	}
	return rest[openIdx:]
}

// ParseActivityLaunchBlockedPackage parses an `ActivityTaskManager` log line for an app launch aborted
// by Android BAL or OEM background-popup restrictions (e.g. `result code=102`), ignoring shell uid 2000 launches.
func ParseActivityLaunchBlockedPackage(line string) (string, bool) {
	if !strings.Contains(line, "ActivityTaskManager:") {
		return "", false
	}
	if strings.Contains(line, "from uid 2000") || strings.Contains(line, "callingUid: 2000") {
		return "", false
	}

	const abortedMarker = "result code=102"
	if startIdx := strings.Index(line, "START "); startIdx >= 0 {
		if codeIdx := strings.Index(line, abortedMarker); codeIdx >= 0 {
			after := codeIdx + len(abortedMarker)
			if after == len(line) || line[after] < '0' || line[after] > '9' {
				intentBlock := sliceStartIntentBlock(line)
				pkg := extractCmpPackage(intentBlock)
				if pkg == "" {
					pkg = extractDelimitedPackage(intentBlock, "pkg=")
				}
				if IsValidPackageName(pkg) {
					return pkg, true
				}
			}
		}
	}

	lower := strings.ToLower(line)
	if strings.Contains(lower, "background activity launch blocked") ||
		(strings.Contains(lower, "background activity start") && strings.Contains(lower, "blocked")) {
		pkg := extractDelimitedPackage(line, "callingPackage:")
		if pkg == "" {
			pkg = extractDelimitedPackage(line, "callingPackage=")
		}
		if pkg == "" {
			pkg = extractCmpPackage(line)
		}
		if IsValidPackageName(pkg) {
			return pkg, true
		}
	}
	return "", false
}

func buildDeviceEventWatchArgs(watchNotifs, watchPowerLock, watchBlocked bool) []string {
	shellArgs := []string{"shell", "logcat"}
	if watchNotifs || watchPowerLock {
		shellArgs = append(shellArgs, "-b", "events")
	}
	if watchBlocked {
		shellArgs = append(shellArgs, "-b", "system")
	}
	shellArgs = append(shellArgs, "-T", "1")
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
	if watchBlocked {
		shellArgs = append(shellArgs, "ActivityTaskManager:I")
	}
	shellArgs = append(shellArgs, "*:S")
	return shellArgs
}

// WatchNotificationEvents streams Android notification event log lines over ADB and invokes
// onEvent whenever a notification is posted, updated, or dismissed.
func WatchNotificationEvents(ctx context.Context, p *paths.Paths, serial string, onEvent func()) error {
	return WatchDeviceEvents(ctx, p, serial, DeviceEventCallbacks{
		WatchNotifications: true,
		OnNotification:     onEvent,
	})
}

// WatchDeviceEvents streams Android notification, power/lock, and blocked-activity log lines over ADB
// in a single logcat process and dispatches callbacks as matching events arrive.
func WatchDeviceEvents(ctx context.Context, p *paths.Paths, serial string, cb DeviceEventCallbacks) error {
	watchNotifs := cb.WatchNotifications && cb.OnNotification != nil
	watchPowerLock := cb.OnPowerLock != nil
	watchBlocked := cb.OnActivityLaunchBlocked != nil
	if !watchNotifs && !watchPowerLock && !watchBlocked {
		return nil
	}

	adbExe := runtime.AdbExe(p)
	if _, err := os.Stat(adbExe); err != nil {
		return errors.New("未找到 adb.exe")
	}

	shellArgs := buildDeviceEventWatchArgs(watchNotifs, watchPowerLock, watchBlocked)

	args := adbArgs(serial, shellArgs...)
	cmd := exec.CommandContext(ctx, adbExe, args...)
	cmd.Dir = filepath.Dir(adbExe)
	cmd.Env = BuildADBProcessEnv(os.Environ(), nil)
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
		if watchBlocked {
			if pkg, ok := ParseActivityLaunchBlockedPackage(line); ok {
				cb.OnActivityLaunchBlocked(pkg)
			}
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
