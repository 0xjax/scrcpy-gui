//go:build !windows

package scrcpy

import "errors"

func applyLaunchedWindowAdjustments(pid int, opts WindowAdjustOptions, procDone <-chan struct{}, texCh <-chan TextureSize, onWindowReady func(uintptr), onTitleBarStyle func(uintptr, TitleBarStyle)) {
}

// FocusWindow brings an existing scrcpy window to the foreground (Windows-only).
func FocusWindow(hwnd uintptr, pid int) bool {
	return false
}

// RefocusWindow brings an existing window back to the foreground (Windows-only).
func RefocusWindow(hwnd uintptr) bool {
	return false
}

// FocusAndPasteToWindow activates a live scrcpy window and sends MOD+V paste (Windows-only).
func FocusAndPasteToWindow(hwnd uintptr, pid int) bool {
	return false
}

// FocusAndInjectTextToWindow activates a live scrcpy window and sends MOD+Shift+V key-injection paste (Windows-only).
func FocusAndInjectTextToWindow(hwnd uintptr, pid int) bool {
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
