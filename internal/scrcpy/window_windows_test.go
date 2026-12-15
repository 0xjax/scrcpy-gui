//go:build windows

package scrcpy

import (
	"runtime"
	"strings"
	"syscall"
	"testing"
	"unsafe"
)

func TestWindowsWindowChromeAndSafeBoundsSmoke(t *testing.T) {
	sideChrome, topChrome, bottomChrome := queryStandardWindowChrome(120, 1.25)
	if topChrome < 24 || topChrome > 60 {
		t.Fatalf("queryStandardWindowChrome(120, 1.25) topChrome = %d, want 24..60", topChrome)
	}
	if sideChrome <= 0 || bottomChrome <= 0 {
		t.Fatalf("expected positive side/bottom chrome, got side=%d bottom=%d", sideChrome, bottomChrome)
	}

	maxW, maxH, scale, ok := TryGetSafeFlexBounds()
	if !ok || maxW < 320 || maxH < 320 || scale <= 0 {
		t.Fatalf("TryGetSafeFlexBounds() = (%d, %d, %.2f, %v)", maxW, maxH, scale, ok)
	}
}

func TestTopStripSamplerAndWindowFromPointSmoke(t *testing.T) {
	var sampler topStripSampler
	defer sampler.Close()

	if !sampler.ensureBuffer(200, topStripHeight) {
		t.Fatal("expected initial topStripSampler buffer allocation to succeed")
	}
	if sampler.width != 200 || sampler.height != topStripHeight || sampler.bits == nil {
		t.Fatalf("unexpected sampler dimensions: %dx%d bits=%v", sampler.width, sampler.height, sampler.bits != nil)
	}
	// Re-allocating at same size should reuse buffer cleanly, then resize to new width.
	firstHBmp := sampler.hbmp
	if !sampler.ensureBuffer(200, topStripHeight) || sampler.hbmp != firstHBmp {
		t.Fatal("expected same-size ensureBuffer to reuse existing DIB")
	}
	if !sampler.ensureBuffer(360, topStripHeight) || sampler.width != 360 || sampler.bits == nil {
		t.Fatalf("expected resized sampler dimensions 360x%d, got %dx%d", topStripHeight, sampler.width, sampler.height)
	}

	_ = windowFromPoint(10, 10)
	if FocusWindow(0, 0) {
		t.Fatal("expected FocusWindow(0, 0) to return false")
	}
	if CloseWindowGracefully(0, 0) {
		t.Fatal("expected CloseWindowGracefully(0, 0) to return false")
	}

	_ = ForegroundWindow()
	_ = IsLeftMouseDown()
	if _, ok := QueryWindowTitleBarInfo(0, 0); ok {
		t.Fatal("expected QueryWindowTitleBarInfo(0, 0) to return false")
	}
	w := StartWindowDockWatcher(nil, WindowDockCallbacks{})
	w.SetTrackedHWNDs([]uintptr{0})
	w.Close()
}

func TestApplyWindowAppUserModelIDRoundTrip(t *testing.T) {
	if applyWindowAppUserModelID(0, "ScrcpyApps.App.com.example.test") {
		t.Fatal("expected applyWindowAppUserModelID(0, ...) to return false")
	}

	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	procGetModuleHandleW := kernel32.NewProc("GetModuleHandleW")
	procWideCharToMultiByte := kernel32.NewProc("WideCharToMultiByte")
	procCreateWindowExW := user32.NewProc("CreateWindowExW")
	procDestroyWindow := user32.NewProc("DestroyWindow")
	procPropVariantClear := ole32.NewProc("PropVariantClear")

	className, _ := syscall.UTF16PtrFromString("STATIC")
	winTitle, _ := syscall.UTF16PtrFromString("aumid-test")
	hInst, _, _ := procGetModuleHandleW.Call(0)
	hwnd, _, _ := procCreateWindowExW.Call(
		0,
		uintptr(unsafe.Pointer(className)),
		uintptr(unsafe.Pointer(winTitle)),
		0,
		0, 0, 100, 100,
		0, 0, hInst, 0,
	)
	if hwnd == 0 {
		t.Fatal("failed to create hidden test window")
	}
	defer procDestroyWindow.Call(hwnd)

	if applyWindowAppUserModelID(hwnd, "") {
		t.Fatal("expected empty appID to return false")
	}

	const wantID = "ScrcpyApps.App.com.example.test"
	if !applyWindowAppUserModelID(hwnd, wantID) {
		t.Fatal("expected applyWindowAppUserModelID to succeed on hidden window")
	}

	hrInit, _, _ := procCoInitializeEx.Call(0, coinitApartmentThreaded)
	if hrInit == 0 || hrInit == 1 {
		defer procCoUninitialize.Call()
	}

	var store *iPropertyStore
	hr, _, _ := procSHGetPropertyStoreForWindow.Call(
		hwnd,
		uintptr(unsafe.Pointer(&iidIPropertyStore)),
		uintptr(unsafe.Pointer(&store)),
	)
	if hr != 0 || store == nil {
		t.Fatalf("SHGetPropertyStoreForWindow failed: hr=0x%X", hr)
	}
	defer syscall.SyscallN(store.vtbl.Release, uintptr(unsafe.Pointer(store)))

	var pvPin winPropVariant
	hrPin, _, _ := syscall.SyscallN(
		store.vtbl.GetValue,
		uintptr(unsafe.Pointer(store)),
		uintptr(unsafe.Pointer(&pkeyAppUserModelPreventPinning)),
		uintptr(unsafe.Pointer(&pvPin)),
	)
	if hrPin != 0 || pvPin.VT != vtBool || uint16(pvPin.Val) != uint16(variantTrue) {
		_, _, _ = procPropVariantClear.Call(uintptr(unsafe.Pointer(&pvPin)))
		t.Fatalf("unexpected PreventPinning variant: hr=0x%X vt=%d val=0x%X", hrPin, pvPin.VT, pvPin.Val)
	}
	_, _, _ = procPropVariantClear.Call(uintptr(unsafe.Pointer(&pvPin)))

	var pvID winPropVariant
	hrID, _, _ := syscall.SyscallN(
		store.vtbl.GetValue,
		uintptr(unsafe.Pointer(store)),
		uintptr(unsafe.Pointer(&pkeyAppUserModelID)),
		uintptr(unsafe.Pointer(&pvID)),
	)
	if hrID != 0 || pvID.VT != vtLPWSTR || pvID.Val == 0 {
		_, _, _ = procPropVariantClear.Call(uintptr(unsafe.Pointer(&pvID)))
		t.Fatalf("unexpected AppUserModelID variant: hr=0x%X vt=%d val=0x%X", hrID, pvID.VT, pvID.Val)
	}
	defer procPropVariantClear.Call(uintptr(unsafe.Pointer(&pvID)))

	var utf8Buf [256]byte
	nBytes, _, _ := procWideCharToMultiByte.Call(
		65001, // CP_UTF8
		0,
		pvID.Val,
		^uintptr(0),
		uintptr(unsafe.Pointer(&utf8Buf[0])),
		uintptr(len(utf8Buf)),
		0,
		0,
	)
	if nBytes == 0 {
		t.Fatal("WideCharToMultiByte failed reading AppUserModelID")
	}
	gotID := strings.TrimRight(string(utf8Buf[:int(nBytes)]), "\x00")
	if gotID != wantID {
		t.Fatalf("AppUserModelID round-trip = %q, want %q", gotID, wantID)
	}
}

func TestHiddenTitleBarHitTestFix(t *testing.T) {
	if InstallHiddenTitleBarHitTestFix(0) {
		t.Fatal("expected InstallHiddenTitleBarHitTestFix(0) to return false")
	}

	if got := computeHiddenTitleBarTopEdgeHitTest(5, 800, 16, false, true); got != htTopLeft {
		t.Fatalf("left corner hitTest = %d, want htTopLeft (%d)", got, htTopLeft)
	}
	if got := computeHiddenTitleBarTopEdgeHitTest(400, 800, 16, false, true); got != htTop {
		t.Fatalf("middle edge hitTest = %d, want htTop (%d)", got, htTop)
	}
	if got := computeHiddenTitleBarTopEdgeHitTest(790, 800, 16, false, true); got != htTopRight {
		t.Fatalf("right corner hitTest = %d, want htTopRight (%d)", got, htTopRight)
	}
	if got := computeHiddenTitleBarTopEdgeHitTest(790, 800, 16, true, true); got != htCaption {
		t.Fatalf("maximized edge hitTest = %d, want htCaption (%d)", got, htCaption)
	}
	if got := computeHiddenTitleBarTopEdgeHitTest(790, 800, 16, false, false); got != htCaption {
		t.Fatalf("non-resizable edge hitTest = %d, want htCaption (%d)", got, htCaption)
	}

	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	procGetModuleHandleW := kernel32.NewProc("GetModuleHandleW")
	procCreateWindowExW := user32.NewProc("CreateWindowExW")
	procDestroyWindow := user32.NewProc("DestroyWindow")
	procSendMessageW := user32.NewProc("SendMessageW")

	className, _ := syscall.UTF16PtrFromString("STATIC")
	winTitle, _ := syscall.UTF16PtrFromString("hidden-titlebar-ht-test")
	hInst, _, _ := procGetModuleHandleW.Call(0)
	hwnd, _, _ := procCreateWindowExW.Call(
		0,
		uintptr(unsafe.Pointer(className)),
		uintptr(unsafe.Pointer(winTitle)),
		wsOverlappedWindow,
		100, 100, 600, 400,
		0, 0, hInst, 0,
	)
	if hwnd == 0 {
		t.Fatal("failed to create test window")
	}
	destroyed := false
	defer func() {
		if !destroyed {
			_, _, _ = procDestroyWindow.Call(hwnd)
		}
	}()

	if !InstallHiddenTitleBarHitTestFix(hwnd) {
		t.Fatal("expected InstallHiddenTitleBarHitTestFix to succeed on live window")
	}
	if !InstallHiddenTitleBarHitTestFix(hwnd) {
		t.Fatal("expected idempotent InstallHiddenTitleBarHitTestFix reinstall to succeed")
	}

	var wr win32Rect
	if r, _, _ := procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&wr))); r == 0 {
		t.Fatal("GetWindowRect failed")
	}
	packLParam := func(x, y int32) uintptr {
		return uintptr(uint16(int16(x))) | (uintptr(uint16(int16(y))) << 16)
	}

	for _, tc := range []struct {
		name string
		x, y int32
		want uintptr
	}{
		{"top-right corner", wr.Right - 20, wr.Top, htTopRight},
		{"above close button", wr.Right - 40, wr.Top, htTop},
		{"top-left corner", wr.Left + 10, wr.Top, htTopLeft},
	} {
		ht, _, _ := procSendMessageW.Call(hwnd, wmNCHitTest, 0, packLParam(tc.x, tc.y))
		if ht == htClose || ht == htMaxButton || ht == htMinButton {
			t.Fatalf("%s leaked native caption button hit-test %d", tc.name, ht)
		}
		if ht != tc.want {
			t.Fatalf("%s hit-test = %d, want %d", tc.name, ht, tc.want)
		}
	}

	outsideHT, _, _ := procSendMessageW.Call(hwnd, wmNCHitTest, 0, packLParam(wr.Right-20, wr.Top-5))
	if outsideHT == htTop || outsideHT == htTopRight {
		t.Fatalf("point outside window should not return top resize hit-test, got %d", outsideHT)
	}

	if r, _, _ := procDestroyWindow.Call(hwnd); r == 0 {
		t.Fatal("DestroyWindow failed after subclass removal")
	}
	destroyed = true
}
