//go:build !windows

package scrcpy

import "errors"

func applyLaunchedWindowAdjustments(pid int, opts WindowAdjustOptions, procDone <-chan struct{}, texCh <-chan TextureSize, onWindowReady func(uintptr), onTitleBarStyle func(uintptr, TitleBarStyle), onPortraitConflict func()) {
}

// FocusWindow brings an existing scrcpy window to the foreground (Windows-only).
func FocusWindow(hwnd uintptr, pid int) bool {
	return false
}

// InstallHiddenTitleBarHitTestFix installs a Windows-only subclass preventing native caption button hit-test bleed.
func InstallHiddenTitleBarHitTestFix(hwnd uintptr) bool {
	return false
}

// CloseWindowGracefully posts a close request to an existing scrcpy window (Windows-only).
func CloseWindowGracefully(hwnd uintptr, pid int) bool {
	return false
}

// QueryVisibleWindowRects returns visible screen rectangles for live target windows (Windows-only).
func QueryVisibleWindowRects(targets []WindowTarget) []ScreenRect {
	return nil
}

// TileWindowsSideBySide tiles at least two live target windows horizontally on screen (Windows-only).
func TileWindowsSideBySide(targets []WindowTarget) bool {
	return false
}

// PickPreferredWindowTarget returns the preferred active scrcpy target window index (Windows-only).
func PickPreferredWindowTarget(targets []WindowTarget) int {
	return -1
}

// CaptureWindowClientPNG captures the client area of a live scrcpy window as PNG bytes (Windows-only).
func CaptureWindowClientPNG(hwnd uintptr, pid int) ([]byte, error) {
	return nil, errors.New("当前平台不支持窗口截屏")
}
