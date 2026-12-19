//go:build windows

package scrcpy

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

func createTestTopLevelWindow(t *testing.T) uintptr {
	t.Helper()
	createWinEx := user32.NewProc("CreateWindowExW")
	destroyWin := user32.NewProc("DestroyWindow")
	className, err := syscall.UTF16PtrFromString("STATIC")
	if err != nil {
		t.Fatal(err)
	}
	title, err := syscall.UTF16PtrFromString("ScrcpyAppsSMTCTest")
	if err != nil {
		t.Fatal(err)
	}
	const wsOverlappedWindow = 0x00CF0000
	hwnd, _, callErr := createWinEx.Call(
		0,
		uintptr(unsafe.Pointer(className)),
		uintptr(unsafe.Pointer(title)),
		wsOverlappedWindow,
		0, 0, 120, 80,
		0, 0, 0, 0,
	)
	if hwnd == 0 {
		t.Fatalf("CreateWindowExW failed: %v", callErr)
	}
	t.Cleanup(func() {
		_, _, _ = destroyWin.Call(hwnd)
	})
	return hwnd
}

func makeSampleJPEG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 32, 32))
	for y := 0; y < 32; y++ {
		for x := 0; x < 32; x++ {
			img.Set(x, y, color.RGBA{R: 40, G: 120, B: 220, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 85}); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestSMTCControllerLifecycleAndArtwork(t *testing.T) {
	hwnd := createTestTopLevelWindow(t)
	ctrl, err := NewSMTCController(hwnd, func(cmd MediaCommand, seekPosMs int64) {})
	if err != nil {
		t.Fatalf("NewSMTCController failed: %v", err)
	}
	defer ctrl.Close()

	art := makeSampleJPEG(t)
	st := DeviceMediaState{
		Active:     true,
		Package:    "com.luna.music",
		AppName:    "汽水音乐",
		State:      MediaStatePlaying,
		Title:      "测试歌曲",
		Artist:     "测试歌手",
		Album:      "测试专辑",
		DurationMs: 180000,
		PositionMs: 45000,
		Speed:      1.0,
		Actions:    MediaActionPlay | MediaActionPause | MediaActionNext | MediaActionPrev | MediaActionSeekTo | MediaActionPlayPause,
		ArtHash:    "sample-1",
	}
	ctrl.Update(st, "sample-1", art)

	st.State = MediaStatePaused
	st.PositionMs = 50000
	ctrl.Update(st, "sample-1", art)

	ctrl.Clear()
	// Give worker goroutine a moment to process queued updates before Close.
	time.Sleep(40 * time.Millisecond)
	ctrl.Close()
	// Idempotent double close and post-close calls should never panic or block.
	ctrl.Update(st, "sample-1", art)
	ctrl.Clear()
	ctrl.Close()
}

func TestCreateThumbnailStreamRef(t *testing.T) {
	hrInit, _, _ := procRoInitialize.Call(roInitMultithreaded)
	if hrInit == hresultOK || hrInit == hresultFalse {
		defer procRoUninitialize.Call()
	}
	ref := createThumbnailStreamRef(makeSampleJPEG(t))
	if ref == 0 {
		t.Fatal("expected non-zero IRandomAccessStreamReference from JPEG bytes")
	}
	comRelease(ref)
}

func TestSMTCDelegateCOMDispatch(t *testing.T) {
	called := false
	ptr, _ := newSMTCDelegate(iidButtonPressedHandler, func(sender, args uintptr) {
		called = true
	})

	// QueryInterface for IUnknown, IAgileObject, and the handler's own IID must succeed.
	for _, iid := range []*comGUID{&iidIUnknown, &iidIAgileObject, &iidButtonPressedHandler} {
		out, hr := comQueryInterface(ptr, iid)
		if hr != hresultOK || out != ptr {
			t.Fatalf("QueryInterface failed for %+v: hr=0x%x out=0x%x", *iid, hr, out)
		}
		comRelease(out)
	}

	// QueryInterface for an unrelated IID must return E_NOINTERFACE.
	if out, hr := comQueryInterface(ptr, &iidISystemMediaTransportControls); hr != hresultNoInterface || out != 0 {
		t.Fatalf("expected E_NOINTERFACE for unrelated IID, got hr=0x%x out=0x%x", hr, out)
	}

	// Invoke slot 3 must dispatch to the Go callback.
	invokeFn := comVtblSlot(ptr, 3)
	if invokeFn == 0 {
		t.Fatal("missing Invoke vtable slot")
	}
	hr, _, _ := syscall.SyscallN(invokeFn, ptr, 0, 0)
	if hr != hresultOK || !called {
		t.Fatalf("expected Invoke S_OK and callback execution, got hr=0x%x called=%v", hr, called)
	}

	// Final Release unregisters and unpins cleanly.
	comRelease(ptr)
	if _, stillPresent := smtcHandlerRegistry.Load(ptr); stillPresent {
		t.Fatal("expected delegate entry to be removed from registry after final Release")
	}
}
