package scrcpy

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/0xjax/scrcpy-gui/internal/paths"
	"github.com/0xjax/scrcpy-gui/internal/runtime"
)

const (
	remoteKeepUnlockedDexPath = "/data/local/tmp/scrcpy-keep-unlocked.dex"

	// DefaultKeepUnlockedMinutes is the default one-shot keep-unlocked safety duration (3 hours).
	DefaultKeepUnlockedMinutes = 180
)

var (
	keepUnlockedDexMu sync.Mutex

	// ErrDeviceLocked is returned when an operation requires an unlocked phone screen.
	ErrDeviceLocked = errors.New("手机已锁屏，请先解锁手机")
)

// FormatKeepUnlockedRemaining formats remaining keep-unlocked minutes cleanly for compact UI badges.
func FormatKeepUnlockedRemaining(mins int) string {
	if mins <= 0 {
		return "1分"
	}
	if mins < 60 {
		return fmt.Sprintf("%d分", mins)
	}
	h := mins / 60
	m := mins % 60
	if m == 0 {
		return fmt.Sprintf("%dh", h)
	}
	return fmt.Sprintf("%dh%02dm", h, m)
}

// ComputeKeepUnlockedRemainingMinutes computes the ceiling whole minutes remaining until expiry.
func ComputeKeepUnlockedRemainingMinutes(until, now time.Time) int {
	if !until.After(now) {
		return 0
	}
	mins := int(math.Ceil(until.Sub(now).Minutes()))
	if mins < 1 {
		return 1
	}
	return mins
}

// RunKeepUnlocked pushes the embedded dex helper to a dedicated remote path and holds an Android
// screen-bright WakeLock (without ACQUIRE_CAUSES_WAKEUP) until duration elapses, the device locks, or ctx is canceled.
func RunKeepUnlocked(ctx context.Context, p *paths.Paths, serial string, duration time.Duration, onAcquired func()) (endedByLock bool, err error) {
	adbExe := runtime.AdbExe(p)
	if _, err := os.Stat(adbExe); err != nil {
		return false, errors.New("未找到 adb.exe")
	}
	tempDex, err := extractIconDexToTemp()
	if err != nil {
		return false, err
	}

	seconds := int(duration.Round(time.Second).Seconds())
	seconds = clampInt(seconds, 60, DefaultKeepUnlockedMinutes*60)

	scrcpyDir := filepath.Dir(adbExe)
	keepUnlockedDexMu.Lock()
	pushCtx, cancelPush := context.WithTimeout(ctx, 8*time.Second)
	pushRes := RunCommandCapture(pushCtx, adbExe, adbArgs(serial, "push", tempDex, remoteKeepUnlockedDexPath), scrcpyDir, 8*time.Second)
	cancelPush()
	keepUnlockedDexMu.Unlock()
	if pushRes.ExitCode != 0 {
		if ctx.Err() != nil {
			return false, nil
		}
		msg := strings.TrimSpace(pushRes.Output)
		if msg == "" {
			msg = "推送保活助手到手机失败"
		}
		return false, errors.New(msg)
	}

	defer func() {
		keepUnlockedDexMu.Lock()
		cleanCtx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		_ = RunCommandCapture(cleanCtx, adbExe, adbArgs(serial, "shell", "rm", "-f", remoteKeepUnlockedDexPath), scrcpyDir, 4*time.Second)
		cancel()
		keepUnlockedDexMu.Unlock()
	}()

	shellCmd := fmt.Sprintf(
		"chmod 444 %s 2>/dev/null; CLASSPATH=%s app_process / IconHelper --keep-unlocked %s",
		remoteKeepUnlockedDexPath,
		remoteKeepUnlockedDexPath,
		strconv.Itoa(seconds),
	)
	cmd := exec.Command(adbExe, adbArgs(serial, "shell", shellCmd)...)
	cmd.Dir = scrcpyDir
	hideWindow(cmd)

	stdin, err := cmd.StdinPipe()
	if err != nil {
		return false, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		return false, err
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr

	if err := cmd.Start(); err != nil {
		return false, err
	}

	done := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			// Closing stdin signals IconHelper's watcher thread to release the WakeLock immediately.
			_ = stdin.Close()
			select {
			case <-done:
			case <-time.After(250 * time.Millisecond):
				if cmd.Process != nil {
					_ = cmd.Process.Kill()
				}
			}
		case <-done:
			_ = stdin.Close()
		}
	}()

	acquired := false
	deviceLocked := false
	var helperErr string
	scanner := bufio.NewScanner(stdout)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		switch {
		case strings.HasPrefix(line, "OK:KEEP_UNLOCKED:"):
			if !acquired {
				acquired = true
				if onAcquired != nil {
					onAcquired()
				}
			}
		case line == "OK:LOCKED_RELEASED":
			endedByLock = true
		case line == "ERR:DEVICE_LOCKED":
			deviceLocked = true
		case strings.HasPrefix(line, "ERR:") && helperErr == "":
			helperErr = strings.TrimSpace(strings.TrimPrefix(line, "ERR:"))
		}
	}

	waitErr := cmd.Wait()
	close(done)

	if ctx.Err() != nil {
		return false, nil
	}
	if deviceLocked {
		return false, ErrDeviceLocked
	}
	if helperErr != "" {
		return false, errors.New(helperErr)
	}
	if !acquired {
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return false, errors.New(msg)
		}
		if waitErr != nil {
			return false, waitErr
		}
		return false, errors.New("手机未确认开启防锁屏")
	}
	if waitErr != nil {
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return false, errors.New(msg)
		}
		return false, waitErr
	}
	return endedByLock, nil
}
