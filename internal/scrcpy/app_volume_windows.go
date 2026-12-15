//go:build windows

package scrcpy

import (
	"fmt"
	"math"
	"runtime"
	"syscall"
	"unsafe"
)

const (
	coinitMultiThreaded = 0x0
	clsctxAll           = 0x17
	eRender             = 0
	eMultimedia         = 1
	deviceStateActive   = 0x00000001

	audioSessionStateInactive = 0
	audioSessionStateActive   = 1
	audioSessionStateExpired  = 2

	hrElementNotFound          = uint32(0x80070490)
	hrServiceNotActive         = uint32(0x80070426)
	hrServiceDisabled          = uint32(0x80070422)
	hrRPCServerUnavail         = uint32(0x800706BA)
	hrAudclntServiceNotRunning = uint32(0x88890010)
	hrAudclntDeviceInvalidated = uint32(0x88890004)
)

var (
	procCoCreateInstance = ole32.NewProc("CoCreateInstance")

	clsidMMDeviceEnumerator = comGUID{
		Data1: 0xBCDE0395,
		Data2: 0xE52F,
		Data3: 0x467C,
		Data4: [8]byte{0x8E, 0x3D, 0xC4, 0x57, 0x92, 0x91, 0x69, 0x2E},
	}
	iidIMMDeviceEnumerator = comGUID{
		Data1: 0xA95664D2,
		Data2: 0x9614,
		Data3: 0x4F35,
		Data4: [8]byte{0xA7, 0x46, 0xDE, 0x8D, 0xB6, 0x36, 0x17, 0xE6},
	}
	iidIAudioSessionManager2 = comGUID{
		Data1: 0x77AA99A0,
		Data2: 0x1BD6,
		Data3: 0x484F,
		Data4: [8]byte{0x8B, 0xC7, 0x2C, 0x65, 0x4C, 0x9A, 0x9B, 0x6F},
	}
	iidIAudioSessionControl2 = comGUID{
		Data1: 0xBFB7FF88,
		Data2: 0x7239,
		Data3: 0x4FC9,
		Data4: [8]byte{0x8F, 0xA2, 0x07, 0xC9, 0x50, 0xBE, 0x9C, 0x6D},
	}
	iidISimpleAudioVolume = comGUID{
		Data1: 0x87CE5498,
		Data2: 0x68D6,
		Data3: 0x44E5,
		Data4: [8]byte{0x92, 0x15, 0x6D, 0xA4, 0x7E, 0xF8, 0x83, 0xD8},
	}
)

type immDeviceEnumeratorVtbl struct {
	QueryInterface                         uintptr
	AddRef                                 uintptr
	Release                                uintptr
	EnumAudioEndpoints                     uintptr
	GetDefaultAudioEndpoint                uintptr
	GetDevice                              uintptr
	RegisterEndpointNotificationCallback   uintptr
	UnregisterEndpointNotificationCallback uintptr
}

type immDeviceEnumerator struct {
	vtbl *immDeviceEnumeratorVtbl
}

type immDeviceCollectionVtbl struct {
	QueryInterface uintptr
	AddRef         uintptr
	Release        uintptr
	GetCount       uintptr
	Item           uintptr
}

type immDeviceCollection struct {
	vtbl *immDeviceCollectionVtbl
}

type immDeviceVtbl struct {
	QueryInterface    uintptr
	AddRef            uintptr
	Release           uintptr
	Activate          uintptr
	OpenPropertyStore uintptr
	GetId             uintptr
	GetState          uintptr
}

type immDevice struct {
	vtbl *immDeviceVtbl
}

type iAudioSessionManager2Vtbl struct {
	QueryInterface             uintptr
	AddRef                     uintptr
	Release                    uintptr
	GetAudioSessionControl     uintptr
	GetSimpleAudioVolume       uintptr
	GetSessionEnumerator       uintptr
	RegisterSessionNotification uintptr
	UnregisterSessionNotification uintptr
	RegisterDuckNotification   uintptr
	UnregisterDuckNotification uintptr
}

type iAudioSessionManager2 struct {
	vtbl *iAudioSessionManager2Vtbl
}

type iAudioSessionEnumeratorVtbl struct {
	QueryInterface uintptr
	AddRef         uintptr
	Release        uintptr
	GetCount       uintptr
	GetSession     uintptr
}

type iAudioSessionEnumerator struct {
	vtbl *iAudioSessionEnumeratorVtbl
}

type iAudioSessionControlVtbl struct {
	QueryInterface                   uintptr
	AddRef                           uintptr
	Release                          uintptr
	GetState                         uintptr
	GetDisplayName                   uintptr
	SetDisplayName                   uintptr
	GetIconPath                      uintptr
	SetIconPath                      uintptr
	GetGroupingParam                 uintptr
	SetGroupingParam                 uintptr
	RegisterAudioSessionNotification uintptr
	UnregisterAudioSessionNotification uintptr
}

type iAudioSessionControl struct {
	vtbl *iAudioSessionControlVtbl
}

type iAudioSessionControl2Vtbl struct {
	iAudioSessionControlVtbl
	GetSessionIdentifier         uintptr
	GetSessionInstanceIdentifier uintptr
	GetProcessId                 uintptr
	IsSystemSoundsSession        uintptr
	SetDuckingPreference         uintptr
}

type iAudioSessionControl2 struct {
	vtbl *iAudioSessionControl2Vtbl
}

type iSimpleAudioVolumeVtbl struct {
	QueryInterface  uintptr
	AddRef          uintptr
	Release         uintptr
	SetMasterVolume uintptr
	GetMasterVolume uintptr
	SetMute         uintptr
	GetMute         uintptr
}

type iSimpleAudioVolume struct {
	vtbl *iSimpleAudioVolumeVtbl
}

// AppAudioState describes the Windows per-application WASAPI mixer state for matching process IDs.
type AppAudioState struct {
	Found     bool
	VolumePct int
	Muted     bool
}

func hresultFailed(hr uintptr) bool {
	return int32(hr) < 0
}

func isAudioEndpointUnavailableHR(hr uintptr) bool {
	switch uint32(hr) {
	case hrElementNotFound,
		hrServiceNotActive,
		hrServiceDisabled,
		hrRPCServerUnavail,
		hrAudclntServiceNotRunning,
		hrAudclntDeviceInvalidated:
		return true
	default:
		return false
	}
}

func releaseCOM(obj unsafe.Pointer, releaseFn uintptr) {
	if obj != nil && releaseFn != 0 {
		_, _, _ = syscall.SyscallN(releaseFn, uintptr(obj))
	}
}

func buildPIDSet(pids []int) map[uint32]struct{} {
	if len(pids) == 0 {
		return nil
	}
	set := make(map[uint32]struct{}, len(pids))
	for _, pid := range pids {
		if pid > 0 {
			set[uint32(pid)] = struct{}{}
		}
	}
	if len(set) == 0 {
		return nil
	}
	return set
}

// QueryProcessAudioState inspects Windows per-app render audio sessions for any PID in pids.
func QueryProcessAudioState(pids []int) AppAudioState {
	pidSet := buildPIDSet(pids)
	if len(pidSet) == 0 {
		return AppAudioState{}
	}

	var best AppAudioState
	bestPriority := -1

	_ = forEachRenderAudioSession(func(pid uint32, state int32, vol *iSimpleAudioVolume) bool {
		if _, ok := pidSet[pid]; !ok || vol == nil || vol.vtbl == nil {
			return false
		}
		prio := 0
		switch state {
		case audioSessionStateActive:
			prio = 2
		case audioSessionStateInactive:
			prio = 1
		case audioSessionStateExpired:
			prio = 0
		}
		if prio <= bestPriority {
			return false
		}

		var level float32
		hrVol, _, _ := syscall.SyscallN(vol.vtbl.GetMasterVolume, uintptr(unsafe.Pointer(vol)), uintptr(unsafe.Pointer(&level)))
		var mute int32
		hrMute, _, _ := syscall.SyscallN(vol.vtbl.GetMute, uintptr(unsafe.Pointer(vol)), uintptr(unsafe.Pointer(&mute)))
		if hresultFailed(hrVol) && hresultFailed(hrMute) {
			return false
		}

		pct := 100
		if !hresultFailed(hrVol) {
			pct = clampInt(int(math.Round(float64(level)*100.0)), 0, 100)
		}
		best = AppAudioState{
			Found:     true,
			VolumePct: pct,
			Muted:     !hresultFailed(hrMute) && mute != 0,
		}
		bestPriority = prio
		return prio == 2
	})
	return best
}

// SetProcessAudioVolume sets Windows WASAPI per-application volume (0..100%) and mute state for pids.
func SetProcessAudioVolume(pids []int, pct int, muted bool) bool {
	pidSet := buildPIDSet(pids)
	if len(pidSet) == 0 {
		return false
	}

	clampedPct := clampInt(pct, 0, 100)
	level := float32(clampedPct) / 100.0
	var muteVal uintptr
	if muted {
		muteVal = 1
	}
	var guidNull comGUID
	updated := 0

	_ = forEachRenderAudioSession(func(pid uint32, state int32, vol *iSimpleAudioVolume) bool {
		if _, ok := pidSet[pid]; !ok || state == audioSessionStateExpired || vol == nil || vol.vtbl == nil {
			return false
		}
		hrVol, _, _ := syscall.SyscallN(
			vol.vtbl.SetMasterVolume,
			uintptr(unsafe.Pointer(vol)),
			uintptr(math.Float32bits(level)),
			uintptr(unsafe.Pointer(&guidNull)),
		)
		hrMute, _, _ := syscall.SyscallN(
			vol.vtbl.SetMute,
			uintptr(unsafe.Pointer(vol)),
			muteVal,
			uintptr(unsafe.Pointer(&guidNull)),
		)
		if !hresultFailed(hrVol) || !hresultFailed(hrMute) {
			updated++
		}
		return false
	})
	runtime.KeepAlive(&guidNull)
	return updated > 0
}

// ProbeWASAPISessionEnumeration performs a read-only Core Audio COM walk across active render sessions.
func ProbeWASAPISessionEnumeration() error {
	var rangeErr error
	if err := forEachRenderAudioSession(func(pid uint32, _ int32, vol *iSimpleAudioVolume) bool {
		if vol == nil || vol.vtbl == nil {
			return false
		}
		var level float32
		hrVol, _, _ := syscall.SyscallN(vol.vtbl.GetMasterVolume, uintptr(unsafe.Pointer(vol)), uintptr(unsafe.Pointer(&level)))
		var mute int32
		_, _, _ = syscall.SyscallN(vol.vtbl.GetMute, uintptr(unsafe.Pointer(vol)), uintptr(unsafe.Pointer(&mute)))
		if !hresultFailed(hrVol) && (level < -0.01 || level > 1.01) {
			rangeErr = fmt.Errorf("unexpected WASAPI master volume %.4f for pid %d", level, pid)
			return true
		}
		return false
	}); err != nil {
		return err
	}
	return rangeErr
}

func forEachRenderAudioSession(visit func(pid uint32, state int32, vol *iSimpleAudioVolume) bool) error {
	if err := procCoInitializeEx.Find(); err != nil {
		return err
	}
	if err := procCoUninitialize.Find(); err != nil {
		return err
	}
	if err := procCoCreateInstance.Find(); err != nil {
		return err
	}

	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	hrInit, _, _ := procCoInitializeEx.Call(0, coinitMultiThreaded)
	if hrInit == 0 || hrInit == 1 {
		defer procCoUninitialize.Call()
	} else if uint32(hrInit) != rpcEChangedMode {
		return fmt.Errorf("CoInitializeEx failed: 0x%08x", uint32(hrInit))
	}

	var enum *immDeviceEnumerator
	hr, _, _ := procCoCreateInstance.Call(
		uintptr(unsafe.Pointer(&clsidMMDeviceEnumerator)),
		0,
		clsctxAll,
		uintptr(unsafe.Pointer(&iidIMMDeviceEnumerator)),
		uintptr(unsafe.Pointer(&enum)),
	)
	if hresultFailed(hr) || enum == nil || enum.vtbl == nil {
		return fmt.Errorf("CoCreateInstance(MMDeviceEnumerator) failed: 0x%08x", uint32(hr))
	}
	defer releaseCOM(unsafe.Pointer(enum), enum.vtbl.Release)

	enumZero := false
	var coll *immDeviceCollection
	hrEnum, _, _ := syscall.SyscallN(
		enum.vtbl.EnumAudioEndpoints,
		uintptr(unsafe.Pointer(enum)),
		eRender,
		deviceStateActive,
		uintptr(unsafe.Pointer(&coll)),
	)
	if !hresultFailed(hrEnum) && coll != nil && coll.vtbl != nil {
		defer releaseCOM(unsafe.Pointer(coll), coll.vtbl.Release)
		var devCount uint32
		hrCnt, _, _ := syscall.SyscallN(coll.vtbl.GetCount, uintptr(unsafe.Pointer(coll)), uintptr(unsafe.Pointer(&devCount)))
		if !hresultFailed(hrCnt) {
			if devCount == 0 {
				enumZero = true
			} else {
				for i := uint32(0); i < devCount; i++ {
					var dev *immDevice
					hrItem, _, _ := syscall.SyscallN(coll.vtbl.Item, uintptr(unsafe.Pointer(coll)), uintptr(i), uintptr(unsafe.Pointer(&dev)))
					if hresultFailed(hrItem) || dev == nil {
						continue
					}
					stop := visitDeviceAudioSessions(dev, visit)
					if dev.vtbl != nil {
						releaseCOM(unsafe.Pointer(dev), dev.vtbl.Release)
					}
					if stop {
						return nil
					}
				}
				return nil
			}
		}
	}

	var defDev *immDevice
	hrDef, _, _ := syscall.SyscallN(
		enum.vtbl.GetDefaultAudioEndpoint,
		uintptr(unsafe.Pointer(enum)),
		eRender,
		eMultimedia,
		uintptr(unsafe.Pointer(&defDev)),
	)
	if isAudioEndpointUnavailableHR(hrDef) || (enumZero && hresultFailed(hrDef)) {
		return nil
	}
	if hresultFailed(hrDef) || defDev == nil {
		return fmt.Errorf("GetDefaultAudioEndpoint failed: 0x%08x", uint32(hrDef))
	}
	if defDev.vtbl != nil {
		defer releaseCOM(unsafe.Pointer(defDev), defDev.vtbl.Release)
	}
	_ = visitDeviceAudioSessions(defDev, visit)
	return nil
}

func visitDeviceAudioSessions(dev *immDevice, visit func(pid uint32, state int32, vol *iSimpleAudioVolume) bool) bool {
	if dev == nil || dev.vtbl == nil {
		return false
	}
	var mgr *iAudioSessionManager2
	hrAct, _, _ := syscall.SyscallN(
		dev.vtbl.Activate,
		uintptr(unsafe.Pointer(dev)),
		uintptr(unsafe.Pointer(&iidIAudioSessionManager2)),
		clsctxAll,
		0,
		uintptr(unsafe.Pointer(&mgr)),
	)
	if hresultFailed(hrAct) || mgr == nil || mgr.vtbl == nil {
		return false
	}
	defer releaseCOM(unsafe.Pointer(mgr), mgr.vtbl.Release)

	var sessEnum *iAudioSessionEnumerator
	hrEnum, _, _ := syscall.SyscallN(
		mgr.vtbl.GetSessionEnumerator,
		uintptr(unsafe.Pointer(mgr)),
		uintptr(unsafe.Pointer(&sessEnum)),
	)
	if hresultFailed(hrEnum) || sessEnum == nil || sessEnum.vtbl == nil {
		return false
	}
	defer releaseCOM(unsafe.Pointer(sessEnum), sessEnum.vtbl.Release)

	var count int32
	hrCount, _, _ := syscall.SyscallN(sessEnum.vtbl.GetCount, uintptr(unsafe.Pointer(sessEnum)), uintptr(unsafe.Pointer(&count)))
	if hresultFailed(hrCount) || count <= 0 {
		return false
	}

	for i := int32(0); i < count; i++ {
		var ctrl *iAudioSessionControl
		hrSess, _, _ := syscall.SyscallN(
			sessEnum.vtbl.GetSession,
			uintptr(unsafe.Pointer(sessEnum)),
			uintptr(i),
			uintptr(unsafe.Pointer(&ctrl)),
		)
		if hresultFailed(hrSess) || ctrl == nil {
			continue
		}
		stop := visitAudioSessionControl(ctrl, visit)
		if ctrl.vtbl != nil {
			releaseCOM(unsafe.Pointer(ctrl), ctrl.vtbl.Release)
		}
		if stop {
			return true
		}
	}
	return false
}

func visitAudioSessionControl(ctrl *iAudioSessionControl, visit func(pid uint32, state int32, vol *iSimpleAudioVolume) bool) bool {
	if ctrl == nil || ctrl.vtbl == nil {
		return false
	}

	var state int32 = audioSessionStateInactive
	_, _, _ = syscall.SyscallN(ctrl.vtbl.GetState, uintptr(unsafe.Pointer(ctrl)), uintptr(unsafe.Pointer(&state)))

	var ctrl2 *iAudioSessionControl2
	hrQ2, _, _ := syscall.SyscallN(
		ctrl.vtbl.QueryInterface,
		uintptr(unsafe.Pointer(ctrl)),
		uintptr(unsafe.Pointer(&iidIAudioSessionControl2)),
		uintptr(unsafe.Pointer(&ctrl2)),
	)
	if hresultFailed(hrQ2) || ctrl2 == nil || ctrl2.vtbl == nil {
		return false
	}
	defer releaseCOM(unsafe.Pointer(ctrl2), ctrl2.vtbl.Release)

	var pid uint32
	hrPID, _, _ := syscall.SyscallN(ctrl2.vtbl.GetProcessId, uintptr(unsafe.Pointer(ctrl2)), uintptr(unsafe.Pointer(&pid)))
	if hresultFailed(hrPID) || pid == 0 {
		return false
	}

	var vol *iSimpleAudioVolume
	hrVol, _, _ := syscall.SyscallN(
		ctrl.vtbl.QueryInterface,
		uintptr(unsafe.Pointer(ctrl)),
		uintptr(unsafe.Pointer(&iidISimpleAudioVolume)),
		uintptr(unsafe.Pointer(&vol)),
	)
	if hresultFailed(hrVol) || vol == nil || vol.vtbl == nil {
		return false
	}
	defer releaseCOM(unsafe.Pointer(vol), vol.vtbl.Release)

	return visit(pid, state, vol)
}
