//go:build !windows

package scrcpy

func applyWindowAppUserModelID(hwnd uintptr, appID string) bool {
	return false
}
