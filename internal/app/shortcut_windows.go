//go:build windows

package app

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

const shortcutCreateScript = `$ErrorActionPreference = 'Stop'; $wsh = New-Object -ComObject WScript.Shell; $sc = $wsh.CreateShortcut($env:SCRCPY_LNK_PATH); $sc.TargetPath = $env:SCRCPY_LNK_TARGET; $sc.WorkingDirectory = $env:SCRCPY_LNK_WORKDIR; $sc.IconLocation = "$($env:SCRCPY_LNK_TARGET),0"; $sc.Description = $env:SCRCPY_LNK_DESC; $sc.Save()`

func startMenuShortcutSupported() bool {
	return true
}

func defaultStartMenuShortcutPath() (string, error) {
	appData := strings.TrimSpace(os.Getenv("APPDATA"))
	if appData == "" {
		return "", errors.New("未找到 APPDATA 环境变量，无法定位开始菜单目录。")
	}
	return filepath.Join(appData, "Microsoft", "Windows", "Start Menu", "Programs", "ScrcpyApps.lnk"), nil
}

func startMenuShortcutExists(lnkPath string) bool {
	clean := strings.TrimSpace(lnkPath)
	if clean == "" {
		return false
	}
	info, err := os.Stat(clean)
	return err == nil && !info.IsDir()
}

func createOrUpdateStartMenuShortcut(ctx context.Context, lnkPath, targetExe, workDir, description string) error {
	cleanLnk := strings.TrimSpace(lnkPath)
	cleanTarget := strings.TrimSpace(targetExe)
	cleanWorkDir := strings.TrimSpace(workDir)
	if cleanLnk == "" || cleanTarget == "" {
		return errors.New("快捷方式或目标程序路径不能为空。")
	}
	if cleanWorkDir == "" {
		cleanWorkDir = filepath.Dir(cleanTarget)
	}
	if err := os.MkdirAll(filepath.Dir(cleanLnk), 0o755); err != nil {
		return fmt.Errorf("创建开始菜单目录失败：%w", err)
	}

	runCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	cmd := exec.CommandContext(
		runCtx,
		"powershell.exe",
		"-NoProfile",
		"-NonInteractive",
		"-ExecutionPolicy",
		"Bypass",
		"-Command",
		shortcutCreateScript,
	)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	cmd.Env = append(
		os.Environ(),
		"SCRCPY_LNK_PATH="+cleanLnk,
		"SCRCPY_LNK_TARGET="+cleanTarget,
		"SCRCPY_LNK_WORKDIR="+cleanWorkDir,
		"SCRCPY_LNK_DESC="+description,
	)

	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out

	if err := cmd.Run(); err != nil {
		if errors.Is(runCtx.Err(), context.DeadlineExceeded) {
			return errors.New("创建开始菜单快捷方式超时。")
		}
		if msg := strings.TrimSpace(out.String()); msg != "" {
			return fmt.Errorf("创建开始菜单快捷方式失败：%s", msg)
		}
		return fmt.Errorf("创建开始菜单快捷方式失败：%w", err)
	}
	return nil
}

func removeStartMenuShortcut(lnkPath string) error {
	clean := strings.TrimSpace(lnkPath)
	if clean == "" {
		return nil
	}
	if err := os.Remove(clean); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("移除开始菜单快捷方式失败：%w", err)
	}
	return nil
}
