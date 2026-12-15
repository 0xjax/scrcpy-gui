//go:build !windows

package scrcpy

// ForegroundWindow returns 0 on non-Windows platforms.
func ForegroundWindow() uintptr { return 0 }

// IsLeftMouseDown returns false on non-Windows platforms.
func IsLeftMouseDown() bool { return false }

// QueryWindowTitleBarInfo is unsupported on non-Windows platforms.
func QueryWindowTitleBarInfo(hwnd uintptr, pid int) (TitleBarHostInfo, bool) {
	return TitleBarHostInfo{}, false
}

// DockOverlayOverWindow is a no-op on non-Windows platforms.
func DockOverlayOverWindow(barHwnd, targetHwnd, flyoutHwnd uintptr, rect ScreenRect, targetTopmost bool) bool {
	return false
}

// SyncOverlayZOrder is a no-op on non-Windows platforms.
func SyncOverlayZOrder(barHwnd, targetHwnd, flyoutHwnd uintptr, targetTopmost bool) {}

// WindowDockWatcher is a no-op watcher on non-Windows platforms.
type WindowDockWatcher struct{}

// StartWindowDockWatcher returns an inactive watcher on non-Windows platforms.
func StartWindowDockWatcher([]uintptr, WindowDockCallbacks) *WindowDockWatcher {
	return &WindowDockWatcher{}
}

// SetTrackedHWNDs is a no-op on non-Windows platforms.
func (*WindowDockWatcher) SetTrackedHWNDs([]uintptr) {}

// Close is a no-op on non-Windows platforms.
func (*WindowDockWatcher) Close() {}
