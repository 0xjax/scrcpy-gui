//go:build windows

package scrcpy

import (
	"math"
	"runtime"
	"syscall"
	"unsafe"
)

const (
	spiGetWorkArea         = 0x0030
	logPixelsX             = 88
	monitorDefaultPrimary  = 1
	mdtEffectiveDPI        = 0
	wsOverlappedWindow     = 0x00CF0000
	dpiContextPerMonitorV2 = ^uintptr(3) // (DPI_AWARENESS_CONTEXT)-4
)

var (
	user32                       = syscall.NewLazyDLL("user32.dll")
	gdi32                        = syscall.NewLazyDLL("gdi32.dll")
	shcore                       = syscall.NewLazyDLL("shcore.dll")
	procSystemParametersInfoW    = user32.NewProc("SystemParametersInfoW")
	procGetDC                    = user32.NewProc("GetDC")
	procReleaseDC                = user32.NewProc("ReleaseDC")
	procGetDeviceCaps            = gdi32.NewProc("GetDeviceCaps")
	procSetThreadDpiAwarenessCtx = user32.NewProc("SetThreadDpiAwarenessContext")
	procMonitorFromPoint         = user32.NewProc("MonitorFromPoint")
	procGetDpiForMonitor         = shcore.NewProc("GetDpiForMonitor")
	procAdjustWindowRectExForDpi = user32.NewProc("AdjustWindowRectExForDpi")
	procAdjustWindowRectEx       = user32.NewProc("AdjustWindowRectEx")
)

type win32Rect struct {
	Left   int32
	Top    int32
	Right  int32
	Bottom int32
}

func queryStandardWindowChrome(dpi int, scale float64) (sideChrome, topChrome, bottomChrome int) {
	// On Windows 10/11, visible side and bottom frames are ~1 px; the remaining AdjustWindowRectEx
	// insets are invisible DWM resize borders outside DWMWA_EXTENDED_FRAME_BOUNDS.
	sideChrome = 2
	bottomChrome = 2
	topChrome = int(math.Ceil(32.0 * scale))

	adj := win32Rect{Left: 0, Top: 0, Right: 1000, Bottom: 1000}
	adjusted := false
	if dpi > 0 && procAdjustWindowRectExForDpi.Find() == nil {
		r, _, _ := procAdjustWindowRectExForDpi.Call(
			uintptr(unsafe.Pointer(&adj)),
			wsOverlappedWindow,
			0,
			0,
			uintptr(dpi),
		)
		adjusted = r != 0
	} else if procAdjustWindowRectEx.Find() == nil {
		r, _, _ := procAdjustWindowRectEx.Call(
			uintptr(unsafe.Pointer(&adj)),
			wsOverlappedWindow,
			0,
			0,
		)
		adjusted = r != 0
	}
	if adjusted && adj.Top < 0 {
		topChrome = int(-adj.Top)
	}
	if topChrome < 16 {
		topChrome = 16
	}
	return sideChrome, topChrome, bottomChrome
}

// TryGetSafeFlexBounds computes the maximum usable unscaled virtual display pixels inside Windows work area.
func TryGetSafeFlexBounds() (maxW, maxH int, scale float64, ok bool) {
	// Pin goroutine to OS thread while temporarily switching thread DPI awareness context.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	// Ensure thread is temporarily PerMonitorV2 so even unmanifested callers (e.g. `go test`)
	// observe true physical work-area pixels and monitor DPI rather than virtualized 96 DPI.
	var prevCtx uintptr
	if procSetThreadDpiAwarenessCtx.Find() == nil {
		prevCtx, _, _ = procSetThreadDpiAwarenessCtx.Call(dpiContextPerMonitorV2)
		if prevCtx != 0 {
			defer procSetThreadDpiAwarenessCtx.Call(prevCtx)
		}
	}

	var rect win32Rect
	r, _, _ := procSystemParametersInfoW.Call(
		spiGetWorkArea,
		0,
		uintptr(unsafe.Pointer(&rect)),
		0,
	)
	if r == 0 {
		return 0, 0, 1.0, false
	}

	dpi := 96
	gotMonitorDPI := false
	if procMonitorFromPoint.Find() == nil && procGetDpiForMonitor.Find() == nil {
		hMon, _, _ := procMonitorFromPoint.Call(0, monitorDefaultPrimary)
		if hMon != 0 {
			var dpiX, dpiY uint32
			hr, _, _ := procGetDpiForMonitor.Call(
				hMon,
				mdtEffectiveDPI,
				uintptr(unsafe.Pointer(&dpiX)),
				uintptr(unsafe.Pointer(&dpiY)),
			)
			if hr == 0 && dpiX > 0 {
				dpi = int(dpiX)
				gotMonitorDPI = true
			}
		}
	}
	if !gotMonitorDPI {
		hdc, _, _ := procGetDC.Call(0)
		if hdc != 0 {
			capVal, _, _ := procGetDeviceCaps.Call(hdc, logPixelsX)
			if capVal > 0 {
				dpi = int(capVal)
			}
			_, _, _ = procReleaseDC.Call(0, hdc)
		}
	}

	scale = 1.0
	if dpi > 0 {
		scale = float64(dpi) / 96.0
	}
	sideChrome, topChrome, bottomChrome := queryStandardWindowChrome(dpi, scale)
	maxW = int(rect.Right-rect.Left) - sideChrome*2
	maxH = int(rect.Bottom-rect.Top) - topChrome - bottomChrome
	if maxW < 320 || maxH < 320 {
		return maxW, maxH, scale, false
	}
	return maxW, maxH, scale, true
}
