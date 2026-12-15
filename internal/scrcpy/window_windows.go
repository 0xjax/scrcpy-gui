//go:build windows

package scrcpy

import (
	"errors"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

const (
	gwOwner                 = 4
	gwlStyle                = ^uintptr(15) // (int)-16
	wsCaption               = 0x00C00000
	wsChild                 = 0x40000000
	monitorDefaultToNearest = 2
	gaRoot                  = 2

	dwmwaExtendedFrameBounds    = 9
	dwmwaUseImmersiveDarkModeOld = 19
	dwmwaUseImmersiveDarkMode   = 20
	dwmwaBorderColor            = 34
	dwmwaCaptionColor           = 35
	dwmwaTextColor              = 36

	swpNoSize       = 0x0001
	swpNoMove       = 0x0002
	swpNoZOrder     = 0x0004
	swpNoActivate   = 0x0010
	swpFrameChanged = 0x0020

	swShow    = 5
	swRestore = 9
	wmClose   = 0x0010

	srccopy             = 0x00CC0020
	pwClientOnly        = 1
	pwRenderFullContent = 2
	vkLButton           = 0x01
	topStripHeight      = 8

	inputKeyboard     = 1
	keyeventfKeyUp    = 0x0002
	keyeventfScancode = 0x0008
	mapvkVkToVsc      = 0
	vkReturn          = 0x0D
	vkLShift          = 0xA0
	vkRShift          = 0xA1
	vkLMenu           = 0xA4
	vkKeyV            = 0x56
	asfwAny           = ^uintptr(0)

	windowAdjustPollInterval = 35 * time.Millisecond
	windowAdjustPollTimeout  = 15 * time.Second
	adaptiveActiveInterval   = 700 * time.Millisecond
	adaptiveBgInterval       = 1600 * time.Millisecond
	orientPollNormalInterval = 450 * time.Millisecond
	orientPollZoomedInterval = 220 * time.Millisecond
)

var (
	dwmapi = syscall.NewLazyDLL("dwmapi.dll")

	procDwmSetWindowAttribute    = dwmapi.NewProc("DwmSetWindowAttribute")
	procDwmGetWindowAttribute    = dwmapi.NewProc("DwmGetWindowAttribute")
	procEnumWindows              = user32.NewProc("EnumWindows")
	procGetWindowThreadProcessId = user32.NewProc("GetWindowThreadProcessId")
	procGetWindow                = user32.NewProc("GetWindow")
	procIsWindow                 = user32.NewProc("IsWindow")
	procIsWindowVisible          = user32.NewProc("IsWindowVisible")
	procIsIconic                 = user32.NewProc("IsIconic")
	procIsZoomed                 = user32.NewProc("IsZoomed")
	procShowWindow               = user32.NewProc("ShowWindow")
	procSetForegroundWindow      = user32.NewProc("SetForegroundWindow")
	procBringWindowToTop         = user32.NewProc("BringWindowToTop")
	procPostMessageW             = user32.NewProc("PostMessageW")
	procGetWindowLongW           = user32.NewProc("GetWindowLongW")
	procGetWindowRect            = user32.NewProc("GetWindowRect")
	procGetClientRect            = user32.NewProc("GetClientRect")
	procClientToScreen           = user32.NewProc("ClientToScreen")
	procSetWindowPos             = user32.NewProc("SetWindowPos")
	procMonitorFromWindow        = user32.NewProc("MonitorFromWindow")
	procGetMonitorInfoW          = user32.NewProc("GetMonitorInfoW")
	procGetForegroundWindow      = user32.NewProc("GetForegroundWindow")
	procWindowFromPoint          = user32.NewProc("WindowFromPoint")
	procGetAncestor              = user32.NewProc("GetAncestor")
	procPrintWindow              = user32.NewProc("PrintWindow")
	procGetAsyncKeyState         = user32.NewProc("GetAsyncKeyState")
	procSendInput                = user32.NewProc("SendInput")
	procMapVirtualKeyW           = user32.NewProc("MapVirtualKeyW")
	procAllowSetForegroundWindow = user32.NewProc("AllowSetForegroundWindow")
	procAttachThreadInput        = user32.NewProc("AttachThreadInput")

	procCreateCompatibleDC = gdi32.NewProc("CreateCompatibleDC")
	procDeleteDC           = gdi32.NewProc("DeleteDC")
	procCreateDIBSection   = gdi32.NewProc("CreateDIBSection")
	procSelectObject       = gdi32.NewProc("SelectObject")
	procDeleteObject       = gdi32.NewProc("DeleteObject")
	procBitBlt             = gdi32.NewProc("BitBlt")
)

type win32Point struct {
	X int32
	Y int32
}

type win32KeybdInput struct {
	WVk         uint16
	WScan       uint16
	DwFlags     uint32
	Time        uint32
	DwExtraInfo uintptr
	_pad        [8]byte
}

type win32Input struct {
	Type uint32
	Ki   win32KeybdInput
}

type win32MonitorInfo struct {
	CbSize    uint32
	RcMonitor win32Rect
	RcWork    win32Rect
	DwFlags   uint32
}

type win32BitmapInfoHeader struct {
	BiSize          uint32
	BiWidth         int32
	BiHeight        int32
	BiPlanes        uint16
	BiBitCount      uint16
	BiCompression   uint32
	BiSizeImage     uint32
	BiXPelsPerMeter int32
	BiYPelsPerMeter int32
	BiClrUsed       uint32
	BiClrImportant  uint32
}

type windowCandidate struct {
	hwnd       uintptr
	visible    bool
	hasCaption bool
	area       int
}

var (
	enumMu         sync.Mutex
	enumTargetPID  uint32
	enumCandidates []windowCandidate
	enumWindowsCB  = syscall.NewCallback(enumScrcpyWindowsProc)
)

func enumScrcpyWindowsProc(hwnd, _ uintptr) uintptr {
	var procID uint32
	_, _, _ = procGetWindowThreadProcessId.Call(hwnd, uintptr(unsafe.Pointer(&procID)))
	if procID != enumTargetPID {
		return 1
	}
	if owner, _, _ := procGetWindow.Call(hwnd, gwOwner); owner != 0 {
		return 1
	}
	style, _, _ := procGetWindowLongW.Call(hwnd, gwlStyle)
	if style&wsChild != 0 {
		return 1
	}
	var cr win32Rect
	if r, _, _ := procGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&cr))); r == 0 {
		return 1
	}
	visR, _, _ := procIsWindowVisible.Call(hwnd)
	area := int(cr.Right-cr.Left) * int(cr.Bottom-cr.Top)
	enumCandidates = append(enumCandidates, windowCandidate{
		hwnd:       hwnd,
		visible:    visR != 0,
		hasCaption: style&wsCaption == wsCaption,
		area:       area,
	})
	return 1
}

func findProcessWindows(pid uint32) []windowCandidate {
	if pid == 0 || procEnumWindows.Find() != nil {
		return nil
	}
	enumMu.Lock()
	enumTargetPID = pid
	enumCandidates = enumCandidates[:0]
	_, _, _ = procEnumWindows.Call(enumWindowsCB, 0)
	out := append([]windowCandidate(nil), enumCandidates...)
	enumMu.Unlock()
	return out
}

func pickVisibleWindow(cands []windowCandidate, preferCaption bool) (uintptr, bool) {
	var best uintptr
	bestArea := 0
	if preferCaption {
		for _, c := range cands {
			if c.visible && c.hasCaption && c.area > bestArea {
				best = c.hwnd
				bestArea = c.area
			}
		}
		if best != 0 {
			return best, true
		}
	}
	for _, c := range cands {
		if c.visible && c.area > bestArea {
			best = c.hwnd
			bestArea = c.area
		}
	}
	return best, best != 0
}

func pickHiddenCaptionWindow(cands []windowCandidate) (uintptr, bool) {
	var best uintptr
	bestArea := -1
	for _, c := range cands {
		if !c.visible && c.hasCaption && c.area > bestArea {
			best = c.hwnd
			bestArea = c.area
		}
	}
	return best, best != 0
}

func pickHiddenWindow(cands []windowCandidate, preferCaption bool) (uintptr, bool) {
	if preferCaption {
		if hwnd, ok := pickHiddenCaptionWindow(cands); ok {
			return hwnd, true
		}
	}
	var best uintptr
	bestArea := -1
	for _, c := range cands {
		if !c.visible && c.area > bestArea {
			best = c.hwnd
			bestArea = c.area
		}
	}
	return best, best != 0
}

func isWindowsAppsDarkMode() bool {
	subKey, err := syscall.UTF16PtrFromString(`Software\Microsoft\Windows\CurrentVersion\Themes\Personalize`)
	if err != nil {
		return false
	}
	var key syscall.Handle
	if err := syscall.RegOpenKeyEx(syscall.HKEY_CURRENT_USER, subKey, 0, syscall.KEY_READ, &key); err != nil {
		return false
	}
	defer syscall.RegCloseKey(key)

	valName, err := syscall.UTF16PtrFromString("AppsUseLightTheme")
	if err != nil {
		return false
	}
	var valType uint32
	var val uint32
	bufLen := uint32(unsafe.Sizeof(val))
	if err := syscall.RegQueryValueEx(key, valName, nil, &valType, (*byte)(unsafe.Pointer(&val)), &bufLen); err != nil {
		return false
	}
	return val == 0
}

func setDwmUint32Attr(hwnd uintptr, attr int32, val uint32) uintptr {
	if procDwmSetWindowAttribute.Find() != nil {
		return 1
	}
	hr, _, _ := procDwmSetWindowAttribute.Call(
		hwnd,
		uintptr(attr),
		uintptr(unsafe.Pointer(&val)),
		unsafe.Sizeof(val),
	)
	return hr
}

func applyDWMStyle(hwnd uintptr, style TitleBarStyle, forceFrameRefresh bool) {
	if !style.Valid {
		return
	}
	var dark uint32
	if style.DarkMode {
		dark = 1
	}
	if hr := setDwmUint32Attr(hwnd, dwmwaUseImmersiveDarkMode, dark); hr != 0 {
		_ = setDwmUint32Attr(hwnd, dwmwaUseImmersiveDarkModeOld, dark)
	}
	_ = setDwmUint32Attr(hwnd, dwmwaCaptionColor, style.Caption)
	_ = setDwmUint32Attr(hwnd, dwmwaTextColor, style.Text)
	_ = setDwmUint32Attr(hwnd, dwmwaBorderColor, style.Border)
	if forceFrameRefresh && procSetWindowPos.Find() == nil {
		_, _, _ = procSetWindowPos.Call(
			hwnd, 0, 0, 0, 0, 0,
			swpNoMove|swpNoSize|swpNoZOrder|swpNoActivate|swpFrameChanged,
		)
	}
}

func applyDWMTitleBar(hwnd uintptr, resolvedTheme string, forceFrameRefresh bool) {
	caption, text, border, darkMode, apply := titleBarPalette(resolvedTheme)
	if !apply {
		return
	}
	applyDWMStyle(hwnd, TitleBarStyle{
		Caption:  caption,
		Text:     text,
		Border:   border,
		DarkMode: darkMode,
		Valid:    true,
	}, forceFrameRefresh)
}

func isWindowIconic(hwnd uintptr) bool {
	if r, _, _ := procIsIconic.Call(hwnd); r != 0 {
		return true
	}
	return false
}

func isWindowZoomed(hwnd uintptr) bool {
	if r, _, _ := procIsZoomed.Call(hwnd); r != 0 {
		return true
	}
	return false
}

func isWindowZoomedOrIconic(hwnd uintptr) bool {
	return isWindowZoomed(hwnd) || isWindowIconic(hwnd)
}

func isVirtualKeyDown(vk uintptr) bool {
	if procGetAsyncKeyState.Find() != nil {
		return false
	}
	ks, _, _ := procGetAsyncKeyState.Call(vk)
	return ks&0x8000 != 0
}

func isLeftMouseDown() bool {
	return isVirtualKeyDown(vkLButton)
}

func waitKeysReleased(maxWait time.Duration, vks ...uintptr) {
	deadline := time.Now().Add(maxWait)
	for {
		anyDown := false
		for _, vk := range vks {
			if isVirtualKeyDown(vk) {
				anyDown = true
				break
			}
		}
		if !anyDown || !time.Now().Before(deadline) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func resolveLiveWindow(hwnd uintptr, pid int) uintptr {
	if hwnd != 0 {
		if r, _, _ := procIsWindow.Call(hwnd); r != 0 {
			return hwnd
		}
	}
	if pid > 0 {
		cands := findProcessWindows(uint32(pid))
		if found, ok := pickVisibleWindow(cands, true); ok {
			return found
		}
	}
	return 0
}

// FocusWindow restores (if minimized) and brings a scrcpy window to the foreground.
func FocusWindow(hwnd uintptr, pid int) bool {
	target := resolveLiveWindow(hwnd, pid)
	if target == 0 {
		return false
	}
	if procAllowSetForegroundWindow.Find() == nil {
		asfwPid := asfwAny
		if pid > 0 {
			asfwPid = uintptr(uint32(pid))
		}
		_, _, _ = procAllowSetForegroundWindow.Call(asfwPid)
	}
	if isWindowIconic(target) {
		_, _, _ = procShowWindow.Call(target, swRestore)
	} else if !isWindowAliveVisible(target) {
		_, _, _ = procShowWindow.Call(target, swShow)
	}
	_, _, _ = procBringWindowToTop.Call(target)
	_, _, _ = procSetForegroundWindow.Call(target)
	return true
}

// RefocusWindow brings hwnd back to the foreground using AttachThreadInput when another window holds focus.
func RefocusWindow(hwnd uintptr) bool {
	if hwnd == 0 {
		return false
	}
	if r, _, _ := procIsWindow.Call(hwnd); r == 0 {
		return false
	}
	fg := ForegroundWindow()
	if fg != 0 && fg != hwnd &&
		procGetWindowThreadProcessId.Find() == nil &&
		procGetCurrentThreadId.Find() == nil &&
		procAttachThreadInput.Find() == nil {
		fgTid, _, _ := procGetWindowThreadProcessId.Call(fg, 0)
		curTid, _, _ := procGetCurrentThreadId.Call()
		if fgTid != 0 && curTid != 0 && fgTid != curTid {
			_, _, _ = procAttachThreadInput.Call(curTid, fgTid, 1)
			_, _, _ = procBringWindowToTop.Call(hwnd)
			_, _, _ = procSetForegroundWindow.Call(hwnd)
			_, _, _ = procAttachThreadInput.Call(curTid, fgTid, 0)
			return true
		}
	}
	_, _, _ = procBringWindowToTop.Call(hwnd)
	_, _, _ = procSetForegroundWindow.Call(hwnd)
	return true
}

func sendVirtualKey(vk uint16, keyUp bool) bool {
	if procSendInput.Find() != nil {
		return false
	}
	var scan uint16
	if procMapVirtualKeyW.Find() == nil {
		sc, _, _ := procMapVirtualKeyW.Call(uintptr(vk), mapvkVkToVsc)
		scan = uint16(sc)
	}
	var in win32Input
	if scan != 0 {
		flags := uint32(keyeventfScancode)
		if keyUp {
			flags |= keyeventfKeyUp
		}
		in = win32Input{
			Type: inputKeyboard,
			Ki: win32KeybdInput{
				WVk:     0,
				WScan:   scan,
				DwFlags: flags,
			},
		}
	} else {
		flags := uint32(0)
		if keyUp {
			flags |= keyeventfKeyUp
		}
		in = win32Input{
			Type: inputKeyboard,
			Ki: win32KeybdInput{
				WVk:     vk,
				WScan:   0,
				DwFlags: flags,
			},
		}
	}
	n, _, _ := procSendInput.Call(1, uintptr(unsafe.Pointer(&in)), unsafe.Sizeof(in))
	return n == 1
}

func focusAndSendScrcpyPaste(hwnd uintptr, pid int, withShift bool) bool {
	target := resolveLiveWindow(hwnd, pid)
	if target == 0 {
		return false
	}
	waitKeysReleased(350*time.Millisecond, vkReturn, vkLButton, vkLShift, vkRShift)
	if ForegroundWindow() != target {
		if !FocusWindow(target, pid) {
			return false
		}
		focused := false
		for i := 0; i < 16; i++ {
			if ForegroundWindow() == target {
				focused = true
				break
			}
			time.Sleep(15 * time.Millisecond)
		}
		if !focused {
			return false
		}
	}
	time.Sleep(80 * time.Millisecond)
	if !sendVirtualKey(vkLMenu, false) {
		return false
	}
	if withShift {
		time.Sleep(25 * time.Millisecond)
		if !sendVirtualKey(vkLShift, false) {
			time.Sleep(25 * time.Millisecond)
			_ = sendVirtualKey(vkLMenu, true)
			return false
		}
	}
	time.Sleep(30 * time.Millisecond)
	okDown := sendVirtualKey(vkKeyV, false)
	time.Sleep(30 * time.Millisecond)
	okUp := sendVirtualKey(vkKeyV, true)
	time.Sleep(30 * time.Millisecond)
	okShiftUp := true
	if withShift {
		okShiftUp = sendVirtualKey(vkLShift, true)
		time.Sleep(25 * time.Millisecond)
	}
	okModUp := sendVirtualKey(vkLMenu, true)
	return okDown && okUp && okShiftUp && okModUp
}

// FocusAndPasteToWindow activates a live scrcpy window and sends scrcpy's MOD+V (LAlt+V) paste shortcut.
func FocusAndPasteToWindow(hwnd uintptr, pid int) bool {
	return focusAndSendScrcpyPaste(hwnd, pid, false)
}

// FocusAndInjectTextToWindow activates a live scrcpy window and sends scrcpy's MOD+Shift+V (LAlt+Shift+V) key-injection paste shortcut.
func FocusAndInjectTextToWindow(hwnd uintptr, pid int) bool {
	return focusAndSendScrcpyPaste(hwnd, pid, true)
}

// PickPreferredWindowTarget returns the index in targets matching the foreground window,
// falling back to the last live visible non-minimized target window.
func PickPreferredWindowTarget(targets []WindowTarget) int {
	if len(targets) == 0 {
		return -1
	}
	var fg uintptr
	if procGetForegroundWindow.Find() == nil {
		fg, _, _ = procGetForegroundWindow.Call()
	}
	lastLive := -1
	for i, tgt := range targets {
		h := resolveLiveWindow(tgt.HWND, tgt.PID)
		if h == 0 || isWindowIconic(h) || !isWindowAliveVisible(h) {
			continue
		}
		if fg != 0 && h == fg {
			return i
		}
		lastLive = i
	}
	return lastLive
}

// CaptureWindowClientPNG captures the client area of a live scrcpy window directly to PNG bytes.
func CaptureWindowClientPNG(hwnd uintptr, pid int) ([]byte, error) {
	h := resolveLiveWindow(hwnd, pid)
	if h == 0 || isWindowIconic(h) || !isWindowAliveVisible(h) {
		return nil, errors.New("目标投屏窗口不可见或已最小化")
	}
	var cr win32Rect
	if r, _, _ := procGetClientRect.Call(h, uintptr(unsafe.Pointer(&cr))); r == 0 {
		return nil, errors.New("读取窗口尺寸失败")
	}
	w := int(cr.Right - cr.Left)
	hPx := int(cr.Bottom - cr.Top)
	if w < 16 || hPx < 16 {
		return nil, errors.New("窗口尺寸过小，无法截取")
	}
	if procGetDC.Find() != nil || procReleaseDC.Find() != nil ||
		procCreateCompatibleDC.Find() != nil || procDeleteDC.Find() != nil ||
		procCreateDIBSection.Find() != nil || procSelectObject.Find() != nil ||
		procDeleteObject.Find() != nil {
		return nil, errors.New("系统图形接口不可用")
	}

	screenDC, _, _ := procGetDC.Call(0)
	if screenDC == 0 {
		return nil, errors.New("获取桌面绘制上下文失败")
	}
	defer procReleaseDC.Call(0, screenDC)

	memDC, _, _ := procCreateCompatibleDC.Call(screenDC)
	if memDC == 0 {
		return nil, errors.New("创建兼容绘制上下文失败")
	}
	defer procDeleteDC.Call(memDC)

	bmi := win32BitmapInfoHeader{
		BiSize:     uint32(unsafe.Sizeof(win32BitmapInfoHeader{})),
		BiWidth:    int32(w),
		BiHeight:   -int32(hPx),
		BiPlanes:   1,
		BiBitCount: 32,
	}
	var bits *byte
	hbmp, _, _ := procCreateDIBSection.Call(
		memDC,
		uintptr(unsafe.Pointer(&bmi)),
		0,
		uintptr(unsafe.Pointer(&bits)),
		0,
		0,
	)
	if hbmp == 0 || bits == nil {
		if hbmp != 0 {
			_, _, _ = procDeleteObject.Call(hbmp)
		}
		return nil, errors.New("分配截屏缓冲区失败")
	}
	defer procDeleteObject.Call(hbmp)

	oldObj, _, _ := procSelectObject.Call(memDC, hbmp)
	defer procSelectObject.Call(memDC, oldObj)

	captured := false
	buf := unsafe.Slice(bits, w*hPx*4)
	if procPrintWindow.Find() == nil {
		r, _, _ := procPrintWindow.Call(h, memDC, pwClientOnly|pwRenderFullContent)
		if r != 0 && bgraHasVisibleRGB(buf) {
			captured = true
		}
	}
	if !captured && procBitBlt.Find() == nil && procClientToScreen.Find() == nil {
		var pt win32Point
		if rPt, _, _ := procClientToScreen.Call(h, uintptr(unsafe.Pointer(&pt))); rPt != 0 {
			r, _, _ := procBitBlt.Call(
				memDC, 0, 0, uintptr(w), uintptr(hPx),
				screenDC, uintptr(pt.X), uintptr(pt.Y),
				srccopy,
			)
			captured = r != 0
		}
	}
	if !captured {
		return nil, errors.New("截取应用窗口画面失败")
	}

	return encodeBGRAToPNG(buf, w, hPx)
}

func bgraHasVisibleRGB(buf []byte) bool {
	step := max(4, (len(buf)/4/2048)*4)
	for i := 0; i+2 < len(buf); i += step {
		if buf[i] != 0 || buf[i+1] != 0 || buf[i+2] != 0 {
			return true
		}
	}
	return false
}

// CloseWindowGracefully posts WM_CLOSE to an active scrcpy window so scrcpy cleans up normally.
func CloseWindowGracefully(hwnd uintptr, pid int) bool {
	target := resolveLiveWindow(hwnd, pid)
	if target == 0 || procPostMessageW.Find() != nil {
		return false
	}
	r, _, _ := procPostMessageW.Call(target, wmClose, 0, 0)
	return r != 0
}

func queryWindowVisibleAndInsets(hwnd uintptr) (vis ScreenRect, invisL, invisT, invisR, invisB int, ok bool) {
	var wr win32Rect
	if r, _, _ := procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&wr))); r == 0 {
		return ScreenRect{}, 0, 0, 0, 0, false
	}
	er := wr
	if procDwmGetWindowAttribute.Find() == nil {
		var ext win32Rect
		hr, _, _ := procDwmGetWindowAttribute.Call(hwnd, dwmwaExtendedFrameBounds, uintptr(unsafe.Pointer(&ext)), unsafe.Sizeof(ext))
		if hr == 0 {
			er = ext
		}
	}
	invisL = max(0, int(er.Left)-int(wr.Left))
	invisT = max(0, int(er.Top)-int(wr.Top))
	invisR = max(0, int(wr.Right)-int(er.Right))
	invisB = max(0, int(wr.Bottom)-int(er.Bottom))
	vis = ScreenRect{
		Left:   int(er.Left),
		Top:    int(er.Top),
		Right:  int(er.Right),
		Bottom: int(er.Bottom),
	}
	return vis, invisL, invisT, invisR, invisB, true
}

// QueryVisibleWindowRects returns visible screen rectangles for live, non-minimized target windows.
func QueryVisibleWindowRects(targets []WindowTarget) []ScreenRect {
	if len(targets) == 0 {
		return nil
	}
	var out []ScreenRect
	seen := make(map[uintptr]struct{}, len(targets))
	for _, tgt := range targets {
		hwnd := resolveLiveWindow(tgt.HWND, tgt.PID)
		if hwnd == 0 {
			continue
		}
		if _, dup := seen[hwnd]; dup {
			continue
		}
		seen[hwnd] = struct{}{}
		if !isWindowAliveVisible(hwnd) || isWindowIconic(hwnd) {
			continue
		}
		if vis, _, _, _, _, ok := queryWindowVisibleAndInsets(hwnd); ok {
			out = append(out, vis)
		}
	}
	return out
}

// TileWindowsSideBySide restores and tiles at least two live target windows horizontally on screen.
func TileWindowsSideBySide(targets []WindowTarget) bool {
	type resolvedWin struct {
		hwnd   uintptr
		vis    ScreenRect
		invisL int
		invisT int
		invisR int
		invisB int
	}
	var live []resolvedWin
	seen := make(map[uintptr]struct{}, len(targets))
	for _, tgt := range targets {
		hwnd := resolveLiveWindow(tgt.HWND, tgt.PID)
		if hwnd == 0 {
			continue
		}
		if _, dup := seen[hwnd]; dup {
			continue
		}
		seen[hwnd] = struct{}{}
		if isWindowZoomedOrIconic(hwnd) {
			_, _, _ = procShowWindow.Call(hwnd, swRestore)
		} else if !isWindowAliveVisible(hwnd) {
			_, _, _ = procShowWindow.Call(hwnd, swShow)
		}
		vis, il, it, ir, ib, ok := queryWindowVisibleAndInsets(hwnd)
		if !ok {
			continue
		}
		live = append(live, resolvedWin{
			hwnd:   hwnd,
			vis:    vis,
			invisL: il,
			invisT: it,
			invisR: ir,
			invisB: ib,
		})
	}
	if len(live) < 2 {
		return false
	}

	work, hasWork := queryMonitorWorkArea(live[0].hwnd)
	if !hasWork {
		return false
	}

	inputs := make([]TileWindowInput, len(live))
	for i, w := range live {
		inputs[i] = TileWindowInput{
			Width:  w.vis.Right - w.vis.Left,
			Height: w.vis.Bottom - w.vis.Top,
		}
	}
	tiled := ComputeTiledWindowRects(work, inputs, 10)
	if len(tiled) != len(live) {
		return false
	}

	for i, w := range live {
		r := tiled[i]
		winX := r.Left - w.invisL
		winY := r.Top - w.invisT
		outerW := (r.Right - r.Left) + w.invisL + w.invisR
		outerH := (r.Bottom - r.Top) + w.invisT + w.invisB
		_, _, _ = procSetWindowPos.Call(
			w.hwnd, 0,
			uintptr(winX), uintptr(winY),
			uintptr(outerW), uintptr(outerH),
			swpNoZOrder|swpNoActivate,
		)
	}
	return true
}

func isWindowAliveVisible(hwnd uintptr) bool {
	if r, _, _ := procIsWindow.Call(hwnd); r == 0 {
		return false
	}
	if r, _, _ := procIsWindowVisible.Call(hwnd); r == 0 {
		return false
	}
	return true
}

func windowFromPoint(x, y int32) uintptr {
	if procWindowFromPoint.Find() != nil {
		return 0
	}
	pt := uintptr(uint32(x)) | (uintptr(uint32(y)) << 32)
	hit, _, _ := procWindowFromPoint.Call(pt)
	return hit
}

func isTopStripUnobscured(hwnd uintptr, originX, originY, width int) bool {
	if width < 32 {
		return false
	}
	py := int32(originY + 3)
	fracs := [3]int{15, 50, 85}
	hits := 0
	for _, pct := range fracs {
		px := int32(originX + width*pct/100)
		hit := windowFromPoint(px, py)
		if hit == 0 {
			continue
		}
		if procGetAncestor.Find() == nil {
			if root, _, _ := procGetAncestor.Call(hit, gaRoot); root != 0 {
				hit = root
			}
		}
		if hit == hwnd {
			hits++
		}
	}
	return hits >= 2
}

type topStripSampler struct {
	screenDC uintptr
	memDC    uintptr
	hbmp     uintptr
	oldObj   uintptr
	bits     *byte
	width    int
	height   int
}

func (s *topStripSampler) ensureBuffer(w, h int) bool {
	if w < 32 || h < 4 {
		return false
	}
	if s.screenDC == 0 {
		if procGetDC.Find() != nil || procCreateCompatibleDC.Find() != nil {
			return false
		}
		sdc, _, _ := procGetDC.Call(0)
		if sdc == 0 {
			return false
		}
		mdc, _, _ := procCreateCompatibleDC.Call(sdc)
		if mdc == 0 {
			_, _, _ = procReleaseDC.Call(0, sdc)
			return false
		}
		s.screenDC = sdc
		s.memDC = mdc
	}
	if s.hbmp != 0 && s.width == w && s.height == h && s.bits != nil {
		return true
	}
	s.releaseBitmap()

	if procCreateDIBSection.Find() != nil || procSelectObject.Find() != nil {
		return false
	}
	bmi := win32BitmapInfoHeader{
		BiSize:     uint32(unsafe.Sizeof(win32BitmapInfoHeader{})),
		BiWidth:    int32(w),
		BiHeight:   -int32(h),
		BiPlanes:   1,
		BiBitCount: 32,
	}
	var bits *byte
	hbmp, _, _ := procCreateDIBSection.Call(
		s.memDC,
		uintptr(unsafe.Pointer(&bmi)),
		0,
		uintptr(unsafe.Pointer(&bits)),
		0,
		0,
	)
	if hbmp == 0 || bits == nil {
		if hbmp != 0 && procDeleteObject.Find() == nil {
			_, _, _ = procDeleteObject.Call(hbmp)
		}
		return false
	}
	oldObj, _, _ := procSelectObject.Call(s.memDC, hbmp)
	s.hbmp = hbmp
	s.oldObj = oldObj
	s.bits = bits
	s.width = w
	s.height = h
	return true
}

func (s *topStripSampler) releaseBitmap() {
	if s.hbmp != 0 {
		if s.memDC != 0 && s.oldObj != 0 && procSelectObject.Find() == nil {
			_, _, _ = procSelectObject.Call(s.memDC, s.oldObj)
		}
		if procDeleteObject.Find() == nil {
			_, _, _ = procDeleteObject.Call(s.hbmp)
		}
		s.hbmp = 0
		s.oldObj = 0
		s.bits = nil
		s.width = 0
		s.height = 0
	}
}

func (s *topStripSampler) Close() {
	s.releaseBitmap()
	if s.memDC != 0 && procDeleteDC.Find() == nil {
		_, _, _ = procDeleteDC.Call(s.memDC)
		s.memDC = 0
	}
	if s.screenDC != 0 && procReleaseDC.Find() == nil {
		_, _, _ = procReleaseDC.Call(0, s.screenDC)
		s.screenDC = 0
	}
}

func (s *topStripSampler) Sample(hwnd uintptr, allowPrintWindowFallback bool) (median RGB, uniformRatio float64, ok bool) {
	var cr win32Rect
	if r, _, _ := procGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&cr))); r == 0 {
		return RGB{}, 0, false
	}
	w := int(cr.Right - cr.Left)
	h := int(cr.Bottom - cr.Top)
	if w < 32 || h < topStripHeight {
		return RGB{}, 0, false
	}
	var pt win32Point
	if r, _, _ := procClientToScreen.Call(hwnd, uintptr(unsafe.Pointer(&pt))); r == 0 {
		return RGB{}, 0, false
	}
	if !s.ensureBuffer(w, topStripHeight) {
		return RGB{}, 0, false
	}

	captured := false
	if isTopStripUnobscured(hwnd, int(pt.X), int(pt.Y), w) {
		if procBitBlt.Find() == nil {
			r, _, _ := procBitBlt.Call(
				s.memDC, 0, 0, uintptr(w), topStripHeight,
				s.screenDC, uintptr(pt.X), uintptr(pt.Y),
				srccopy,
			)
			captured = r != 0
		}
	} else if allowPrintWindowFallback {
		if procPrintWindow.Find() == nil {
			r, _, _ := procPrintWindow.Call(hwnd, s.memDC, pwClientOnly|pwRenderFullContent)
			captured = r != 0
		}
	}
	if !captured {
		return RGB{}, 0, false
	}

	buf := unsafe.Slice(s.bits, s.width*s.height*4)
	return AnalyzeTopStripBGRA(buf, s.width, s.height)
}

func queryMonitorWorkArea(hwnd uintptr) (ScreenRect, bool) {
	var workRect win32Rect
	gotWork := false
	if procMonitorFromWindow.Find() == nil && procGetMonitorInfoW.Find() == nil {
		if hMon, _, _ := procMonitorFromWindow.Call(hwnd, monitorDefaultToNearest); hMon != 0 {
			var mi win32MonitorInfo
			mi.CbSize = uint32(unsafe.Sizeof(mi))
			if r, _, _ := procGetMonitorInfoW.Call(hMon, uintptr(unsafe.Pointer(&mi))); r != 0 {
				workRect = mi.RcWork
				gotWork = true
			}
		}
	}
	if !gotWork && procSystemParametersInfoW.Find() == nil {
		if r, _, _ := procSystemParametersInfoW.Call(spiGetWorkArea, 0, uintptr(unsafe.Pointer(&workRect)), 0); r != 0 {
			gotWork = true
		}
	}
	if !gotWork {
		return ScreenRect{}, false
	}
	return ScreenRect{
		Left:   int(workRect.Left),
		Top:    int(workRect.Top),
		Right:  int(workRect.Right),
		Bottom: int(workRect.Bottom),
	}, true
}

func applyWindowGeometry(hwnd uintptr, targetW, targetH int, existing []ScreenRect) (winX, winY, wantClientW, wantClientH int, ok bool) {
	var wr, cr win32Rect
	if r, _, _ := procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&wr))); r == 0 {
		return 0, 0, 0, 0, false
	}
	if r, _, _ := procGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&cr))); r == 0 {
		return 0, 0, 0, 0, false
	}
	var pt win32Point
	if r, _, _ := procClientToScreen.Call(hwnd, uintptr(unsafe.Pointer(&pt))); r == 0 {
		return 0, 0, 0, 0, false
	}

	ncLeft := max(0, int(pt.X)-int(wr.Left))
	ncTop := max(0, int(pt.Y)-int(wr.Top))
	ncRight := max(0, int(wr.Right)-(int(pt.X)+int(cr.Right)))
	ncBottom := max(0, int(wr.Bottom)-(int(pt.Y)+int(cr.Bottom)))

	_, invisLeft, invisTop, invisRight, invisBottom, hasInsets := queryWindowVisibleAndInsets(hwnd)
	if !hasInsets {
		invisLeft, invisTop, invisRight, invisBottom = 0, 0, 0, 0
	}

	work, hasWork := queryMonitorWorkArea(hwnd)
	if !hasWork {
		return 0, 0, 0, 0, false
	}

	var outerW, outerH int
	winX, winY, outerW, outerH, wantClientW, wantClientH, ok = ComputeStaggeredWindowRect(
		work, targetW, targetH,
		ncLeft, ncTop, ncRight, ncBottom,
		invisLeft, invisTop, invisRight, invisBottom,
		existing,
	)
	if !ok {
		return 0, 0, 0, 0, false
	}

	curClientW := int(cr.Right - cr.Left)
	curClientH := int(cr.Bottom - cr.Top)
	if absInt(curClientW-wantClientW) <= 2 &&
		absInt(curClientH-wantClientH) <= 2 &&
		absInt(int(wr.Left)-winX) <= 2 &&
		absInt(int(wr.Top)-winY) <= 2 {
		return winX, winY, wantClientW, wantClientH, true
	}

	_, _, _ = procSetWindowPos.Call(
		hwnd, 0,
		uintptr(winX), uintptr(winY),
		uintptr(outerW), uintptr(outerH),
		swpNoZOrder|swpNoActivate,
	)
	return winX, winY, wantClientW, wantClientH, true
}

func getClientSize(hwnd uintptr) (w, h int, ok bool) {
	var cr win32Rect
	if r, _, _ := procGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&cr))); r == 0 {
		return 0, 0, false
	}
	return int(cr.Right - cr.Left), int(cr.Bottom - cr.Top), true
}

func applyLaunchedWindowAdjustments(pid int, opts WindowAdjustOptions, procDone <-chan struct{}, texCh <-chan TextureSize, onWindowReady func(uintptr), onTitleBarStyle func(uintptr, TitleBarStyle)) {
	theme := ResolveTitleBarTheme(opts.TitleBarTheme, opts.LauncherTheme, isWindowsAppsDarkMode())
	wantAuto := !opts.Borderless && theme == "auto"
	wantStaticDWM := !opts.Borderless && (theme == "dark" || theme == "light")
	wantDWM := wantAuto || wantStaticDWM
	wantGeom := !opts.Fullscreen && opts.TargetWidth > 0 && opts.TargetHeight > 0
	appID := strings.TrimSpace(opts.AppUserModelID)
	wantAppID := appID != ""
	orientState := NewOrientationRestoreState(opts)
	if pid <= 0 || (!wantDWM && !wantGeom && !wantAppID && onWindowReady == nil && onTitleBarStyle == nil) {
		return
	}

	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	var prevCtx uintptr
	if procSetThreadDpiAwarenessCtx.Find() == nil {
		prevCtx, _, _ = procSetThreadDpiAwarenessCtx.Call(dpiContextPerMonitorV2)
		if prevCtx != 0 {
			defer procSetThreadDpiAwarenessCtx.Call(prevCtx)
		}
	}

	preTheme := theme
	if wantAuto {
		preTheme = resolveFollowTheme(opts.LauncherTheme, isWindowsAppsDarkMode())
	}

	ticker := time.NewTicker(windowAdjustPollInterval)
	defer ticker.Stop()
	deadline := time.NewTimer(windowAdjustPollTimeout)
	defer deadline.Stop()

	var preAppliedHWND uintptr
	var preAppIDHWND uintptr
	var hwnd uintptr
	for {
		cands := findProcessWindows(uint32(pid))
		if wantAppID {
			if hiddenHwnd, ok := pickHiddenWindow(cands, !opts.Borderless); ok && hiddenHwnd != preAppIDHWND {
				if applyWindowAppUserModelID(hiddenHwnd, appID) {
					preAppIDHWND = hiddenHwnd
				}
			}
		}
		if wantDWM {
			if hiddenHwnd, ok := pickHiddenCaptionWindow(cands); ok && hiddenHwnd != preAppliedHWND {
				applyDWMTitleBar(hiddenHwnd, preTheme, false)
				preAppliedHWND = hiddenHwnd
			}
		}

		if found, ok := pickVisibleWindow(cands, !opts.Borderless); ok {
			hwnd = found
			break
		}

		select {
		case <-procDone:
			return
		case <-deadline.C:
			return
		case tex, ok := <-texCh:
			if !ok {
				texCh = nil
			} else {
				_ = orientState.OnTexture(tex.Width, tex.Height, false)
			}
		case <-ticker.C:
		}
	}

	if wantAppID && hwnd != preAppIDHWND {
		_ = applyWindowAppUserModelID(hwnd, appID)
	}
	if onWindowReady != nil {
		onWindowReady(hwnd)
	}
	notifyTitleBarStyle := func(style TitleBarStyle) {
		if onTitleBarStyle != nil && style.Valid {
			onTitleBarStyle(hwnd, style)
		}
	}
	if !wantDWM && !wantGeom {
		if !opts.Borderless && theme == "system" {
			notifyTitleBarStyle(TitleBarStyle{DarkMode: isWindowsAppsDarkMode(), Valid: true})
		}
		return
	}

	var adaptiveState AdaptiveTitleBarState
	var sampler topStripSampler
	defer sampler.Close()

	applyAdaptiveOnce := func(allowPrintFallback bool) bool {
		med, ratio, sampleOK := sampler.Sample(hwnd, allowPrintFallback)
		if !sampleOK {
			return false
		}
		prevInit := adaptiveState.initialized
		prevDark := adaptiveState.darkMode
		if style, changed := ComputeAdaptiveTitleBar(&adaptiveState, med, ratio); changed {
			forceRefresh := !prevInit || style.DarkMode != prevDark
			applyDWMStyle(hwnd, style, forceRefresh)
			notifyTitleBarStyle(style)
		}
		return true
	}

	applyStaticTheme := func(resolved string, force bool) {
		caption, text, border, darkMode, apply := titleBarPalette(resolved)
		if !apply {
			return
		}
		st := TitleBarStyle{
			Caption:  caption,
			Text:     text,
			Border:   border,
			DarkMode: darkMode,
			Valid:    true,
		}
		applyDWMStyle(hwnd, st, force)
		notifyTitleBarStyle(st)
	}

	if wantStaticDWM {
		applyStaticTheme(theme, true)
	} else if wantAuto {
		if !applyAdaptiveOnce(true) {
			applyStaticTheme(preTheme, true)
		}
	} else if !opts.Borderless && theme == "system" {
		notifyTitleBarStyle(TitleBarStyle{DarkMode: isWindowsAppsDarkMode(), Valid: true})
	}

	var lastWinX, lastWinY, wantW, wantH int
	var geomOK bool
	if wantGeom && !isWindowZoomedOrIconic(hwnd) {
		lastWinX, lastWinY, wantW, wantH, geomOK = applyWindowGeometry(hwnd, opts.TargetWidth, opts.TargetHeight, opts.ExistingWindows)
		if geomOK {
			orientState.RecordUserPortraitSize(wantW, wantH, false)
		}
	}

	pendingStartupRestore := RestoreNone
	sleepWithTextureDrain := func(waitDur time.Duration) bool {
		t := time.NewTimer(waitDur)
		defer t.Stop()
		for {
			select {
			case <-procDone:
				return false
			case tex, ok := <-texCh:
				if !ok {
					texCh = nil
				} else {
					if act := orientState.OnTexture(tex.Width, tex.Height, isWindowZoomed(hwnd)); act != RestoreNone {
						pendingStartupRestore = act
					} else if orientState.CurrentOrient == OrientLandscape {
						pendingStartupRestore = RestoreNone
					}
				}
			case <-t.C:
				return true
			}
		}
	}

	if (wantGeom && geomOK) || wantAuto {
		userInteracted := false
		settleSteps := []time.Duration{
			250 * time.Millisecond,
			400 * time.Millisecond,
			650 * time.Millisecond,
			900 * time.Millisecond,
		}
		for idx, waitDur := range settleSteps {
			if !sleepWithTextureDrain(waitDur) {
				return
			}
			if r, _, _ := procIsWindow.Call(hwnd); r == 0 {
				return
			}
			if !isWindowAliveVisible(hwnd) {
				continue
			}

			if wantGeom && geomOK && !userInteracted && !isWindowZoomedOrIconic(hwnd) && !orientState.EnteredLandscape {
				if isLeftMouseDown() {
					userInteracted = true
				}
				if !userInteracted {
					var wr, cr win32Rect
					if r1, _, _ := procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&wr))); r1 != 0 {
						if r2, _, _ := procGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&cr))); r2 != 0 {
							curW := int(cr.Right - cr.Left)
							curH := int(cr.Bottom - cr.Top)
							if absInt(int(wr.Left)-lastWinX) <= 6 &&
								absInt(int(wr.Top)-lastWinY) <= 6 &&
								(curW < wantW-4 || curH < wantH-4) {
								lastWinX, lastWinY, wantW, wantH, geomOK = applyWindowGeometry(hwnd, opts.TargetWidth, opts.TargetHeight, opts.ExistingWindows)
								if geomOK {
									orientState.RecordUserPortraitSize(wantW, wantH, false)
								}
								if wantStaticDWM {
									applyDWMTitleBar(hwnd, theme, true)
								}
							}
						}
					}
				}
			}

			if wantAuto && !isWindowIconic(hwnd) {
				_ = applyAdaptiveOnce(idx == 0)
			}
		}
	}

	if !wantAuto && !orientState.Enabled {
		return
	}

	restoreSettleDelays := []time.Duration{
		80 * time.Millisecond,
		220 * time.Millisecond,
		480 * time.Millisecond,
		850 * time.Millisecond,
	}
	restoreStep := -1
	var restoreWantW, restoreWantH int
	prevZoomed := isWindowZoomed(hwnd)
	wasDragging := false
	lastAdaptiveAt := time.Now()

	executeRestore := func(action RestoreAction) {
		if action == RestoreNone {
			return
		}
		if action == RestoreUnmaximizeAndResize {
			_, _, _ = procShowWindow.Call(hwnd, swRestore)
			restoreWait := time.NewTimer(55 * time.Millisecond)
			select {
			case <-procDone:
				restoreWait.Stop()
				return
			case <-restoreWait.C:
			}
		}
		if isWindowZoomedOrIconic(hwnd) {
			return
		}
		_, _, rw, rh, ok := applyWindowGeometry(hwnd, orientState.SavedWidth, orientState.SavedHeight, nil)
		if ok {
			restoreWantW, restoreWantH = rw, rh
			restoreStep = 0
			if wantStaticDWM {
				applyDWMTitleBar(hwnd, theme, true)
			} else if wantAuto && !isWindowIconic(hwnd) {
				_ = applyAdaptiveOnce(true)
				lastAdaptiveAt = time.Now()
			}
		}
		prevZoomed = isWindowZoomed(hwnd)
	}

	// Drain any pending landscape->portrait restore signaled during startup settle.
	if pendingStartupRestore != RestoreNone {
		executeRestore(pendingStartupRestore)
	} else if orientState.Enabled && orientState.CurrentOrient != OrientLandscape && orientState.EnteredLandscape {
		if isWindowZoomed(hwnd) {
			executeRestore(RestoreUnmaximizeAndResize)
		} else {
			executeRestore(RestoreResize)
		}
	}

	for {
		adaptiveInterval := adaptiveBgInterval
		if wantAuto && procGetForegroundWindow.Find() == nil {
			if fg, _, _ := procGetForegroundWindow.Call(); fg == hwnd {
				adaptiveInterval = adaptiveActiveInterval
			}
		}

		var nextWait time.Duration
		switch {
		case restoreStep >= 0 && restoreStep < len(restoreSettleDelays):
			nextWait = restoreSettleDelays[restoreStep]
		case orientState.Enabled && prevZoomed:
			nextWait = orientPollZoomedInterval
		case orientState.Enabled:
			nextWait = orientPollNormalInterval
		default:
			nextWait = adaptiveInterval
		}
		if wantAuto && adaptiveInterval < nextWait {
			nextWait = adaptiveInterval
		}

		timer := time.NewTimer(nextWait)
		select {
		case <-procDone:
			timer.Stop()
			return
		case tex, ok := <-texCh:
			timer.Stop()
			if !ok {
				texCh = nil
				continue
			}
			action := orientState.OnTexture(tex.Width, tex.Height, isWindowZoomed(hwnd))
			if action != RestoreNone {
				executeRestore(action)
			} else if orientState.CurrentOrient == OrientLandscape {
				restoreStep = -1
			}
			continue
		case <-timer.C:
		}

		if r, _, _ := procIsWindow.Call(hwnd); r == 0 {
			return
		}

		curZoomed := isWindowZoomed(hwnd)
		curW, curH, hasClient := getClientSize(hwnd)
		leftDown := isLeftMouseDown()

		if orientState.Enabled {
			if restoreStep < 0 && wasDragging && !leftDown && !curZoomed && !prevZoomed && hasClient {
				orientState.RecordUserPortraitSize(curW, curH, false)
			}
			wasDragging = leftDown && !curZoomed && restoreStep < 0

			orientState.OnZoomState(curZoomed, curW, curH)
			if prevZoomed && !curZoomed {
				if action := orientState.OnUnmaximized(curW, curH); action != RestoreNone {
					executeRestore(action)
					curZoomed = isWindowZoomed(hwnd)
					curW, curH, hasClient = getClientSize(hwnd)
				}
			}

			if restoreStep >= 0 && restoreStep < len(restoreSettleDelays) {
				if leftDown || isWindowZoomedOrIconic(hwnd) {
					restoreStep = -1
				} else {
					if hasClient && (absInt(curW-restoreWantW) > 4 || absInt(curH-restoreWantH) > 4) {
						_, _, restoreWantW, restoreWantH, _ = applyWindowGeometry(hwnd, orientState.SavedWidth, orientState.SavedHeight, nil)
						if wantStaticDWM {
							applyDWMTitleBar(hwnd, theme, true)
						}
					}
					restoreStep++
					if restoreStep >= len(restoreSettleDelays) {
						restoreStep = -1
					}
				}
			}
		}
		prevZoomed = curZoomed

		if wantAuto && isWindowAliveVisible(hwnd) && !isWindowIconic(hwnd) && time.Since(lastAdaptiveAt) >= adaptiveInterval {
			_ = applyAdaptiveOnce(false)
			lastAdaptiveAt = time.Now()
		}
	}
}
