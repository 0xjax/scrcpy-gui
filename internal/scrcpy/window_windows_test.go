//go:build windows

package scrcpy

import (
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
	if FocusAndPasteToWindow(0, 0) {
		t.Fatal("expected FocusAndPasteToWindow(0, 0) to return false")
	}
	if FocusAndInjectTextToWindow(0, 0) {
		t.Fatal("expected FocusAndInjectTextToWindow(0, 0) to return false")
	}
	wantInputSize := uintptr(40)
	if unsafe.Sizeof(uintptr(0)) == 4 {
		wantInputSize = 28
	}
	if got := unsafe.Sizeof(win32Input{}); got != wantInputSize {
		t.Fatalf("sizeof(win32Input) = %d, want %d", got, wantInputSize)
	}
	if procMapVirtualKeyW.Find() == nil {
		scAlt, _, _ := procMapVirtualKeyW.Call(vkLMenu, mapvkVkToVsc)
		scShift, _, _ := procMapVirtualKeyW.Call(vkLShift, mapvkVkToVsc)
		scV, _, _ := procMapVirtualKeyW.Call(vkKeyV, mapvkVkToVsc)
		if scAlt == 0 || scShift == 0 || scV == 0 {
			t.Fatalf("expected non-zero hardware scancodes for LMenu/LShift/V, got alt=%d shift=%d v=%d", scAlt, scShift, scV)
		}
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
