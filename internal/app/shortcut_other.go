//go:build !windows

package app

import (
	"context"
	"errors"
)

func startMenuShortcutSupported() bool {
	return false
}

func defaultStartMenuShortcutPath() (string, error) {
	return "", errors.New("开始菜单快捷方式仅支持 Windows。")
}

func startMenuShortcutExists(string) bool {
	return false
}

func createOrUpdateStartMenuShortcut(context.Context, string, string, string, string) error {
	return errors.New("开始菜单快捷方式仅支持 Windows。")
}

func removeStartMenuShortcut(string) error {
	return nil
}
