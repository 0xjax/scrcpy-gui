//go:build windows

package scrcpy

import (
	"runtime"
	"sync"
	"sync/atomic"
	"syscall"
	"unsafe"
)

const (
	gwHwndPrev               = 3
	gwlExStyle               = ^uintptr(19) // (int)-20
	wsExTopmost              = 0x00000008
	dwmwaCaptionButtonBounds = 5

	hwndTop       = uintptr(0)
	hwndTopmost   = ^uintptr(0) // (HWND)-1
	hwndNoTopmost = ^uintptr(1) // (HWND)-2

	wineventOutOfContext  = 0x0000
	eventSystemForeground = 0x0003
	eventSystemMoveStart  = 0x000A
	eventSystemMoveEnd    = 0x000B
	eventSystemMinStart   = 0x0016
	eventSystemMinEnd     = 0x0017
	eventObjectShow       = 0x8002
	eventObjectHide       = 0x8003
	eventObjectLocation   = 0x800B

	wmQuit = 0x0012
)

var (
	kernel32 = syscall.NewLazyDLL("kernel32.dll")

	procGetCurrentThreadId   = kernel32.NewProc("GetCurrentThreadId")
	procGetDpiForWindow      = user32.NewProc("GetDpiForWindow")
	procGetWindowTextLengthW = user32.NewProc("GetWindowTextLengthW")
	procSetWinEventHook      = user32.NewProc("SetWinEventHook")
	procUnhookWinEvent       = user32.NewProc("UnhookWinEvent")
	procGetMessageW          = user32.NewProc("GetMessageW")
	procPeekMessageW         = user32.NewProc("PeekMessageW")
	procTranslateMessage     = user32.NewProc("TranslateMessage")
	procDispatchMessageW     = user32.NewProc("DispatchMessageW")
	procPostThreadMessageW   = user32.NewProc("PostThreadMessageW")
)

type win32Msg struct {
	Hwnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      win32Point
}

// ForegroundWindow returns the current OS foreground top-level HWND.
func ForegroundWindow() uintptr {
	if procGetForegroundWindow.Find() != nil {
		return 0
	}
	fg, _, _ := procGetForegroundWindow.Call()
	return fg
}

// IsLeftMouseDown reports whether the primary mouse button is currently held down.
func IsLeftMouseDown() bool {
	return isLeftMouseDown()
}

func isWindowTopmost(hwnd uintptr) bool {
	if hwnd == 0 || procGetWindowLongW.Find() != nil {
		return false
	}
	ex, _, _ := procGetWindowLongW.Call(hwnd, gwlExStyle)
	return ex&wsExTopmost != 0
}

// QueryWindowTitleBarInfo inspects a scrcpy host window's physical bounds, caption state, and DPI.
func QueryWindowTitleBarInfo(hwnd uintptr, pid int) (TitleBarHostInfo, bool) {
	target := resolveLiveWindow(hwnd, pid)
	if target == 0 {
		return TitleBarHostInfo{}, false
	}
	visible := isWindowAliveVisible(target)
	minimized := isWindowIconic(target)
	if !visible || minimized {
		return TitleBarHostInfo{
			HWND:      target,
			Visible:   visible,
			Minimized: minimized,
		}, false
	}

	style, _, _ := procGetWindowLongW.Call(target, gwlStyle)
	hasCaption := style&wsCaption == wsCaption

	var wr win32Rect
	if r, _, _ := procGetWindowRect.Call(target, uintptr(unsafe.Pointer(&wr))); r == 0 {
		return TitleBarHostInfo{}, false
	}
	vis, _, _, _, _, ok := queryWindowVisibleAndInsets(target)
	if !ok {
		return TitleBarHostInfo{}, false
	}

	var pt win32Point
	if r, _, _ := procClientToScreen.Call(target, uintptr(unsafe.Pointer(&pt))); r == 0 {
		return TitleBarHostInfo{}, false
	}
	clientTop := int(pt.Y)

	dpi := 96
	if procGetDpiForWindow.Find() == nil {
		if d, _, _ := procGetDpiForWindow.Call(target); d > 0 {
			dpi = int(d)
		}
	}

	if hasCaption && clientTop-vis.Top < mulDivInt(18, dpi, 96) {
		hasCaption = false
	}

	var capBtns ScreenRect
	var hasCapBtns bool
	if hasCaption && procDwmGetWindowAttribute.Find() == nil {
		var cb win32Rect
		hr, _, _ := procDwmGetWindowAttribute.Call(target, dwmwaCaptionButtonBounds, uintptr(unsafe.Pointer(&cb)), unsafe.Sizeof(cb))
		if hr == 0 {
			btnScreen := ScreenRect{
				Left:   int(wr.Left) + int(cb.Left),
				Top:    int(wr.Top) + int(cb.Top),
				Right:  int(wr.Left) + int(cb.Right),
				Bottom: int(wr.Top) + int(cb.Bottom),
			}
			if btnScreen.Right > btnScreen.Left &&
				btnScreen.Bottom > btnScreen.Top &&
				btnScreen.Left > vis.Left &&
				btnScreen.Right <= vis.Right+2 &&
				btnScreen.Top >= vis.Top &&
				btnScreen.Bottom <= clientTop+mulDivInt(4, dpi, 96) {
				capBtns = btnScreen
				hasCapBtns = true
			}
		}
	}

	titleLen := 0
	if procGetWindowTextLengthW.Find() == nil {
		n, _, _ := procGetWindowTextLengthW.Call(target)
		titleLen = int(n)
	}

	return TitleBarHostInfo{
		HWND:          target,
		Visible:       true,
		Minimized:     false,
		Zoomed:        isWindowZoomed(target),
		HasCaption:    hasCaption,
		IsTopmost:     isWindowTopmost(target),
		VisRect:       vis,
		ClientTop:     clientTop,
		HasCaptionBtn: hasCapBtns,
		CaptionBtns:   capBtns,
		DPI:           dpi,
		TitleRuneLen:  titleLen,
	}, true
}

func resolveOverlayInsertAfter(barHwnd, targetHwnd, flyoutHwnd uintptr, targetTopmost bool) uintptr {
	if procGetWindow.Find() != nil || targetHwnd == 0 {
		if targetTopmost {
			return hwndTopmost
		}
		return hwndTop
	}
	cur := targetHwnd
	for step := 0; step < 64; step++ {
		prev, _, _ := procGetWindow.Call(cur, gwHwndPrev)
		if prev == 0 {
			if targetTopmost {
				return hwndTopmost
			}
			return hwndTop
		}
		if prev == barHwnd || (flyoutHwnd != 0 && prev == flyoutHwnd) {
			cur = prev
			continue
		}
		if !targetTopmost && isWindowTopmost(prev) {
			return hwndTop
		}
		return prev
	}
	if targetTopmost {
		return hwndTopmost
	}
	return hwndTop
}

func ensureTopmostBand(hwnd uintptr, wantTopmost bool) {
	if hwnd == 0 || procSetWindowPos.Find() != nil {
		return
	}
	if isWindowTopmost(hwnd) == wantTopmost {
		return
	}
	band := hwndNoTopmost
	if wantTopmost {
		band = hwndTopmost
	}
	_, _, _ = procSetWindowPos.Call(hwnd, band, 0, 0, 0, 0, swpNoMove|swpNoSize|swpNoActivate)
}

// DockOverlayOverWindow positions barHwnd at rect (physical pixels) and orders it immediately above targetHwnd
// without becoming global topmost unless targetHwnd itself is topmost.
func DockOverlayOverWindow(barHwnd, targetHwnd, flyoutHwnd uintptr, rect ScreenRect, targetTopmost bool) bool {
	if barHwnd == 0 || targetHwnd == 0 || procSetWindowPos.Find() != nil {
		return false
	}
	w := rect.Right - rect.Left
	h := rect.Bottom - rect.Top
	if w <= 0 || h <= 0 {
		return false
	}
	ensureTopmostBand(barHwnd, targetTopmost)
	insertAfter := resolveOverlayInsertAfter(barHwnd, targetHwnd, flyoutHwnd, targetTopmost)
	_, _, _ = procSetWindowPos.Call(
		barHwnd,
		insertAfter,
		uintptr(rect.Left),
		uintptr(rect.Top),
		uintptr(w),
		uintptr(h),
		swpNoActivate,
	)

	// Guard against WM_DPICHANGED suggesting old-DPI dimensions when crossing monitors.
	var cur wrCheck
	if r, _, _ := procGetWindowRect.Call(barHwnd, uintptr(unsafe.Pointer(&cur.r))); r != 0 {
		if int(cur.r.Left) != rect.Left || int(cur.r.Top) != rect.Top ||
			int(cur.r.Right-cur.r.Left) != w || int(cur.r.Bottom-cur.r.Top) != h {
			_, _, _ = procSetWindowPos.Call(
				barHwnd,
				insertAfter,
				uintptr(rect.Left),
				uintptr(rect.Top),
				uintptr(w),
				uintptr(h),
				swpNoActivate,
			)
		}
	}
	return true
}

type wrCheck struct {
	r win32Rect
}

// SyncOverlayZOrder keeps barHwnd immediately above targetHwnd in Z-order without moving or activating it.
func SyncOverlayZOrder(barHwnd, targetHwnd, flyoutHwnd uintptr, targetTopmost bool) {
	if barHwnd == 0 || targetHwnd == 0 || procSetWindowPos.Find() != nil {
		return
	}
	ensureTopmostBand(barHwnd, targetTopmost)
	insertAfter := resolveOverlayInsertAfter(barHwnd, targetHwnd, flyoutHwnd, targetTopmost)
	_, _, _ = procSetWindowPos.Call(
		barHwnd,
		insertAfter,
		0, 0, 0, 0,
		swpNoMove|swpNoSize|swpNoActivate,
	)
}

var (
	dockWatcherMu     sync.Mutex
	activeDockWatcher *WindowDockWatcher
	dockHookOnce      sync.Once
	dockHookProc      uintptr
)

func getDockHookCallback() uintptr {
	dockHookOnce.Do(func() {
		dockHookProc = syscall.NewCallback(func(_, event, hwnd, idObject, idChild, _, _ uintptr) uintptr {
			if event == 0 {
				return 0
			}
			dockWatcherMu.Lock()
			w := activeDockWatcher
			dockWatcherMu.Unlock()
			if w != nil {
				w.handleWinEvent(uint32(event), hwnd, int32(idObject), int32(idChild))
			}
			return 0
		})
	})
	return dockHookProc
}

// WindowDockWatcher listens to Win32 out-of-context WinEvents for tracked scrcpy windows.
type WindowDockWatcher struct {
	mu       sync.Mutex
	tracked  map[uintptr]struct{}
	cb       WindowDockCallbacks
	threadID uint32
	closed   atomic.Bool
	doneCh   chan struct{}
}

// StartWindowDockWatcher starts a background OS-thread message pump watching foreground, move/size,
// minimize, and geometry events for tracked scrcpy windows.
func StartWindowDockWatcher(initial []uintptr, cb WindowDockCallbacks) *WindowDockWatcher {
	w := &WindowDockWatcher{
		tracked: make(map[uintptr]struct{}, len(initial)),
		cb:      cb,
		doneCh:  make(chan struct{}),
	}
	for _, h := range initial {
		if h != 0 {
			w.tracked[h] = struct{}{}
		}
	}

	ready := make(chan struct{})
	go w.runLoop(ready)
	<-ready
	return w
}

// SetTrackedHWNDs updates the set of scrcpy window handles observed by the watcher.
func (w *WindowDockWatcher) SetTrackedHWNDs(hwnds []uintptr) {
	if w == nil {
		return
	}
	next := make(map[uintptr]struct{}, len(hwnds))
	for _, h := range hwnds {
		if h != 0 {
			next[h] = struct{}{}
		}
	}
	w.mu.Lock()
	w.tracked = next
	w.mu.Unlock()
}

// Close unhooks Win32 event hooks and stops the watcher thread cleanly.
func (w *WindowDockWatcher) Close() {
	if w == nil || !w.closed.CompareAndSwap(false, true) {
		return
	}
	dockWatcherMu.Lock()
	if activeDockWatcher == w {
		activeDockWatcher = nil
	}
	dockWatcherMu.Unlock()

	w.mu.Lock()
	tid := w.threadID
	w.mu.Unlock()
	if tid != 0 && procPostThreadMessageW.Find() == nil {
		_, _, _ = procPostThreadMessageW.Call(uintptr(tid), wmQuit, 0, 0)
	}
	<-w.doneCh
}

func (w *WindowDockWatcher) isTracked(hwnd uintptr) bool {
	if hwnd == 0 {
		return false
	}
	w.mu.Lock()
	_, ok := w.tracked[hwnd]
	w.mu.Unlock()
	return ok
}

func (w *WindowDockWatcher) handleWinEvent(event uint32, hwnd uintptr, idObject, idChild int32) {
	if w.closed.Load() {
		return
	}
	switch event {
	case eventSystemForeground:
		if w.cb.OnForegroundChanged != nil {
			w.cb.OnForegroundChanged(hwnd)
		}
	case eventSystemMoveStart:
		if w.isTracked(hwnd) && w.cb.OnMoveSizeStart != nil {
			w.cb.OnMoveSizeStart(hwnd)
		}
	case eventSystemMoveEnd:
		if w.isTracked(hwnd) && w.cb.OnMoveSizeEnd != nil {
			w.cb.OnMoveSizeEnd(hwnd)
		}
	case eventSystemMinStart, eventSystemMinEnd:
		if w.isTracked(hwnd) && w.cb.OnGeometryChanged != nil {
			w.cb.OnGeometryChanged(hwnd)
		}
	case eventObjectLocation, eventObjectShow, eventObjectHide:
		if idObject == 0 && idChild == 0 && w.isTracked(hwnd) && w.cb.OnGeometryChanged != nil {
			w.cb.OnGeometryChanged(hwnd)
		}
	}
}

func (w *WindowDockWatcher) runLoop(ready chan<- struct{}) {
	defer close(w.doneCh)
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	var tid uint32
	if procGetCurrentThreadId.Find() == nil {
		r, _, _ := procGetCurrentThreadId.Call()
		tid = uint32(r)
	}
	w.mu.Lock()
	w.threadID = tid
	w.mu.Unlock()

	if w.closed.Load() || procSetWinEventHook.Find() != nil || procGetMessageW.Find() != nil {
		close(ready)
		return
	}

	dockWatcherMu.Lock()
	activeDockWatcher = w
	dockWatcherMu.Unlock()

	hookProc := getDockHookCallback()
	hookRange := func(evMin, evMax uint32) uintptr {
		h, _, _ := procSetWinEventHook.Call(
			uintptr(evMin), uintptr(evMax),
			0, hookProc, 0, 0, wineventOutOfContext,
		)
		return h
	}
	hooks := []uintptr{
		hookRange(eventSystemForeground, eventSystemForeground),
		hookRange(eventSystemMoveStart, eventSystemMoveEnd),
		hookRange(eventSystemMinStart, eventSystemMinEnd),
		hookRange(eventObjectShow, eventObjectHide),
		hookRange(eventObjectLocation, eventObjectLocation),
	}
	defer func() {
		if procUnhookWinEvent.Find() == nil {
			for _, h := range hooks {
				if h != 0 {
					_, _, _ = procUnhookWinEvent.Call(h)
				}
			}
		}
		dockWatcherMu.Lock()
		if activeDockWatcher == w {
			activeDockWatcher = nil
		}
		dockWatcherMu.Unlock()
	}()

	var msg win32Msg
	if procPeekMessageW.Find() == nil {
		_, _, _ = procPeekMessageW.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0, 0)
	}
	close(ready)

	for !w.closed.Load() {
		ret, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		r := int32(ret)
		if r <= 0 {
			break
		}
		_, _, _ = procTranslateMessage.Call(uintptr(unsafe.Pointer(&msg)))
		_, _, _ = procDispatchMessageW.Call(uintptr(unsafe.Pointer(&msg)))
	}
}
