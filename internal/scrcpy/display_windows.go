//go:build windows

package scrcpy

import (
	"math"
	"syscall"
	"unsafe"
)

const (
	spiGetWorkArea         = 0x0030
	logPixelsX             = 88
	monitorDefaultPrimary  = 1
	mdtEffectiveDPI        = 0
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
)

type win32Rect struct {
	Left   int32
	Top    int32
	Right  int32
	Bottom int32
}

// TryGetSafeFlexBounds computes the maximum usable unscaled virtual display pixels inside Windows work area.
func TryGetSafeFlexBounds() (maxW, maxH int, scale float64, ok bool) {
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
	marginPx := int(math.Ceil(104.0 * scale))
	maxW = int(rect.Right-rect.Left) - marginPx
	maxH = int(rect.Bottom-rect.Top) - marginPx
	if maxW < 320 || maxH < 320 {
		return maxW, maxH, scale, false
	}
	return maxW, maxH, scale, true
}
