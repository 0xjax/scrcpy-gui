//go:build windows

package scrcpy

import (
	"runtime"
	"strings"
	"syscall"
	"unsafe"
)

const (
	coinitApartmentThreaded = 0x2
	rpcEChangedMode         = uint32(0x80010106)
	vtBool                  = 11
	vtLPWSTR                = 31
	variantTrue             = uintptr(0xFFFF)
)

var (
	ole32   = syscall.NewLazyDLL("ole32.dll")
	shell32 = syscall.NewLazyDLL("shell32.dll")

	procCoInitializeEx              = ole32.NewProc("CoInitializeEx")
	procCoUninitialize              = ole32.NewProc("CoUninitialize")
	procSHGetPropertyStoreForWindow = shell32.NewProc("SHGetPropertyStoreForWindow")
)

type comGUID struct {
	Data1 uint32
	Data2 uint16
	Data3 uint16
	Data4 [8]byte
}

type winPropertyKey struct {
	FmtID comGUID
	PID   uint32
}

type winPropVariant struct {
	VT        uint16
	Reserved1 uint16
	Reserved2 uint16
	Reserved3 uint16
	Val       uintptr
	Extra     uintptr
}

type iPropertyStoreVtbl struct {
	QueryInterface uintptr
	AddRef         uintptr
	Release        uintptr
	GetCount       uintptr
	GetAt          uintptr
	GetValue       uintptr
	SetValue       uintptr
	Commit         uintptr
}

type iPropertyStore struct {
	vtbl *iPropertyStoreVtbl
}

var (
	iidIPropertyStore = comGUID{
		Data1: 0x886d8eeb,
		Data2: 0x8cf2,
		Data3: 0x4446,
		Data4: [8]byte{0x8d, 0x02, 0xcd, 0xba, 0x1d, 0xbd, 0xcf, 0x99},
	}
	fmtIDAppUserModel = comGUID{
		Data1: 0x9f4c2855,
		Data2: 0x9f79,
		Data3: 0x4b39,
		Data4: [8]byte{0xa8, 0xd0, 0xe1, 0xd4, 0x2d, 0xe1, 0xd5, 0xf3},
	}
	pkeyAppUserModelID = winPropertyKey{
		FmtID: fmtIDAppUserModel,
		PID:   5,
	}
	pkeyAppUserModelPreventPinning = winPropertyKey{
		FmtID: fmtIDAppUserModel,
		PID:   9,
	}
)

// applyWindowAppUserModelID assigns an explicit AppUserModelID (and disables taskbar pinning
// for spawned scrcpy windows) so Windows separates each launched app's taskbar button and icon.
func applyWindowAppUserModelID(hwnd uintptr, appID string) bool {
	if hwnd == 0 {
		return false
	}
	clean := strings.TrimSpace(appID)
	if runes := []rune(clean); len(runes) > 128 {
		clean = string(runes[:128])
	}
	if clean == "" {
		return false
	}
	if procCoInitializeEx.Find() != nil ||
		procCoUninitialize.Find() != nil ||
		procSHGetPropertyStoreForWindow.Find() != nil {
		return false
	}

	hrInit, _, _ := procCoInitializeEx.Call(0, coinitApartmentThreaded)
	if hrInit == 0 || hrInit == 1 {
		defer procCoUninitialize.Call()
	} else if uint32(hrInit) != rpcEChangedMode {
		return false
	}

	var store *iPropertyStore
	hr, _, _ := procSHGetPropertyStoreForWindow.Call(
		hwnd,
		uintptr(unsafe.Pointer(&iidIPropertyStore)),
		uintptr(unsafe.Pointer(&store)),
	)
	if hr != 0 || store == nil || store.vtbl == nil {
		return false
	}
	defer syscall.SyscallN(store.vtbl.Release, uintptr(unsafe.Pointer(store)))

	// PreventPinning must be written before PKEY_AppUserModel_ID per Windows Shell rules.
	pvPin := winPropVariant{
		VT:  vtBool,
		Val: variantTrue,
	}
	_, _, _ = syscall.SyscallN(
		store.vtbl.SetValue,
		uintptr(unsafe.Pointer(store)),
		uintptr(unsafe.Pointer(&pkeyAppUserModelPreventPinning)),
		uintptr(unsafe.Pointer(&pvPin)),
	)

	utf16, err := syscall.UTF16FromString(clean)
	if err != nil || len(utf16) == 0 {
		return false
	}
	pvID := winPropVariant{
		VT:  vtLPWSTR,
		Val: uintptr(unsafe.Pointer(&utf16[0])),
	}
	hrSet, _, _ := syscall.SyscallN(
		store.vtbl.SetValue,
		uintptr(unsafe.Pointer(store)),
		uintptr(unsafe.Pointer(&pkeyAppUserModelID)),
		uintptr(unsafe.Pointer(&pvID)),
	)
	runtime.KeepAlive(utf16)
	runtime.KeepAlive(&pvID)
	return hrSet == 0
}
