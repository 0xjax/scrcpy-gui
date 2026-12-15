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

// IsNotificationEventLine reports whether an Android `logcat -b events` line represents
// a notification enqueue or cancel transition.
func IsNotificationEventLine(line string) bool {
	return strings.Contains(line, "notification_enqueue") ||
		strings.Contains(line, "notification_cancel") ||
		strings.Contains(line, "notification_canceled") ||
		strings.Contains(line, "notification_cancel_all")
}

// WatchNotificationEvents streams Android notification event log lines over ADB and invokes
// onEvent whenever a notification is posted, updated, or dismissed.
func WatchNotificationEvents(ctx context.Context, p *paths.Paths, serial string, onEvent func()) error {
	adbExe := runtime.AdbExe(p)
	if _, err := os.Stat(adbExe); err != nil {
		return errors.New("未找到 adb.exe")
	}

	args := adbArgs(
		serial,
		"shell", "logcat", "-b", "events", "-T", "1",
		"notification_enqueue:I",
		"notification_cancel:I",
		"notification_canceled:I",
		"notification_cancel_all:I",
		"*:S",
	)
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
		if IsNotificationEventLine(line) && onEvent != nil {
			onEvent()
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
