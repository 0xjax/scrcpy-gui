//go:build windows

package scrcpy

import (
	"errors"
	"fmt"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"unsafe"
)

const (
	roInitMultithreaded = 1

	smtcPlaybackStatusClosed   = 0
	smtcPlaybackStatusChanging = 1
	smtcPlaybackStatusStopped  = 2
	smtcPlaybackStatusPlaying  = 3
	smtcPlaybackStatusPaused   = 4

	smtcMediaTypeUnknown = 0
	smtcMediaTypeMusic   = 1

	smtcBtnPlay        = 0
	smtcBtnPause       = 1
	smtcBtnStop        = 2
	smtcBtnFastForward = 4
	smtcBtnRewind      = 5
	smtcBtnNext        = 6
	smtcBtnPrevious    = 7

	hresultOK          = uintptr(0)
	hresultFalse       = uintptr(1)
	hresultNoInterface = uintptr(0x80004002)
	hresultPointer     = uintptr(0x80004003)

	bsosDefault = 0
)

var (
	combase = syscall.NewLazyDLL("combase.dll")
	shlwapi = syscall.NewLazyDLL("shlwapi.dll")
	ntdll   = syscall.NewLazyDLL("ntdll.dll")

	procRoInitialize           = combase.NewProc("RoInitialize")
	procRoUninitialize         = combase.NewProc("RoUninitialize")
	procRoGetActivationFactory = combase.NewProc("RoGetActivationFactory")
	procRoActivateInstance     = combase.NewProc("RoActivateInstance")
	procWindowsCreateString    = combase.NewProc("WindowsCreateString")
	procWindowsDeleteString    = combase.NewProc("WindowsDeleteString")

	procSHCreateMemStream                  = shlwapi.NewProc("SHCreateMemStream")
	procCreateRandomAccessStreamOverStream = shcore.NewProc("CreateRandomAccessStreamOverStream")
	procRtlMoveMemory                      = ntdll.NewProc("RtlMoveMemory")
)

// Verified WinRT IIDs from local Windows.Media.winmd & Windows.Storage.winmd.
var (
	iidIUnknown = comGUID{
		Data1: 0x00000000, Data2: 0x0000, Data3: 0x0000,
		Data4: [8]byte{0xc0, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x46},
	}
	iidIAgileObject = comGUID{
		Data1: 0x94ea2b94, Data2: 0xe9cc, Data3: 0x49e0,
		Data4: [8]byte{0xc0, 0xff, 0xee, 0x64, 0xca, 0x8f, 0x5b, 0x90},
	}
	iidISystemMediaTransportControlsInterop = comGUID{
		Data1: 0xddb0472d, Data2: 0xc911, Data3: 0x4a1f,
		Data4: [8]byte{0x86, 0xd9, 0xdc, 0x3d, 0x71, 0xa9, 0x5f, 0x5a},
	}
	iidISystemMediaTransportControls = comGUID{
		Data1: 0x99fa3ff4, Data2: 0x1742, Data3: 0x42a6,
		Data4: [8]byte{0x90, 0x2e, 0x08, 0x7d, 0x41, 0xf9, 0x65, 0xec},
	}
	iidISystemMediaTransportControls2 = comGUID{
		Data1: 0xea98d2f6, Data2: 0x7f3c, Data3: 0x4af2,
		Data4: [8]byte{0xa5, 0x86, 0x72, 0x88, 0x98, 0x08, 0xef, 0xb1},
	}
	iidIMusicDisplayProperties2 = comGUID{
		Data1: 0x00368462, Data2: 0x97d3, Data3: 0x44b9,
		Data4: [8]byte{0xb0, 0x0f, 0x00, 0x8a, 0xfc, 0xef, 0xaf, 0x18},
	}
	iidISystemMediaTransportControlsTimelineProperties = comGUID{
		Data1: 0x5125316a, Data2: 0xc3a2, Data3: 0x475b,
		Data4: [8]byte{0x85, 0x07, 0x93, 0x53, 0x4d, 0xc8, 0x8f, 0x15},
	}
	iidIRandomAccessStreamReferenceStatics = comGUID{
		Data1: 0x857309dc, Data2: 0x3fbf, Data3: 0x4e7d,
		Data4: [8]byte{0x98, 0x6f, 0xef, 0x3b, 0x1a, 0x07, 0xa9, 0x64},
	}
	iidIRandomAccessStream = comGUID{
		Data1: 0x905a0fe1, Data2: 0xbc53, Data3: 0x11df,
		Data4: [8]byte{0x8c, 0x49, 0x00, 0x1e, 0x4f, 0xc6, 0x86, 0xda},
	}
	iidButtonPressedHandler = comGUID{
		Data1: 0x0557e996, Data2: 0x7b23, Data3: 0x5bae,
		Data4: [8]byte{0xaa, 0x81, 0xea, 0x0d, 0x67, 0x11, 0x43, 0xa4},
	}
	iidPositionChangeHandler = comGUID{
		Data1: 0x44e34f15, Data2: 0xbdc0, Data3: 0x50a7,
		Data4: [8]byte{0xac, 0xe4, 0x39, 0xe9, 0x1f, 0xb7, 0x53, 0xf1},
	}
)

// smtcComDelegateVtbl mirrors IUnknown + Invoke for WinRT TypedEventHandler delegates.
type smtcComDelegateVtbl struct {
	QueryInterface uintptr
	AddRef         uintptr
	Release        uintptr
	Invoke         uintptr
}

type smtcComDelegateObj struct {
	vtbl *smtcComDelegateVtbl
}

type smtcHandlerEntry struct {
	obj    *smtcComDelegateObj
	pinner runtime.Pinner
	iid    comGUID
	refs   atomic.Int32
	invoke func(sender, args uintptr)
}

var (
	smtcDelegateVtblOnce sync.Once
	smtcDelegateVtblInst smtcComDelegateVtbl
	smtcHandlerRegistry  sync.Map // key: uintptr(unsafe.Pointer(obj)) -> *smtcHandlerEntry
)

func initSMTCDelegateVtbl() {
	smtcDelegateVtblOnce.Do(func() {
		smtcDelegateVtblInst = smtcComDelegateVtbl{
			QueryInterface: syscall.NewCallback(smtcDelegateQueryInterface),
			AddRef:         syscall.NewCallback(smtcDelegateAddRef),
			Release:        syscall.NewCallback(smtcDelegateRelease),
			Invoke:         syscall.NewCallback(smtcDelegateInvoke),
		}
	})
}

func newSMTCDelegate(iid comGUID, invoke func(sender, args uintptr)) (uintptr, *smtcHandlerEntry) {
	initSMTCDelegateVtbl()
	obj := &smtcComDelegateObj{vtbl: &smtcDelegateVtblInst}
	entry := &smtcHandlerEntry{
		obj:    obj,
		iid:    iid,
		invoke: invoke,
	}
	entry.refs.Store(1)
	entry.pinner.Pin(obj)
	entry.pinner.Pin(&smtcDelegateVtblInst)
	ptr := uintptr(unsafe.Pointer(obj))
	smtcHandlerRegistry.Store(ptr, entry)
	return ptr, entry
}

func smtcDelegateQueryInterface(this, riid, ppv uintptr) uintptr {
	if ppv == 0 {
		return hresultPointer
	}
	var zero uintptr
	_, _, _ = procRtlMoveMemory.Call(ppv, uintptr(unsafe.Pointer(&zero)), unsafe.Sizeof(zero))
	if riid == 0 {
		return hresultNoInterface
	}
	v, ok := smtcHandlerRegistry.Load(this)
	if !ok {
		return hresultNoInterface
	}
	entry := v.(*smtcHandlerEntry)
	var target comGUID
	_, _, _ = procRtlMoveMemory.Call(uintptr(unsafe.Pointer(&target)), riid, unsafe.Sizeof(target))
	if target == iidIUnknown || target == iidIAgileObject || target == entry.iid {
		entry.refs.Add(1)
		out := this
		_, _, _ = procRtlMoveMemory.Call(ppv, uintptr(unsafe.Pointer(&out)), unsafe.Sizeof(out))
		return hresultOK
	}
	return hresultNoInterface
}

func smtcDelegateAddRef(this uintptr) uintptr {
	if v, ok := smtcHandlerRegistry.Load(this); ok {
		return uintptr(v.(*smtcHandlerEntry).refs.Add(1))
	}
	return 1
}

func smtcDelegateRelease(this uintptr) uintptr {
	v, ok := smtcHandlerRegistry.Load(this)
	if !ok {
		return 0
	}
	entry := v.(*smtcHandlerEntry)
	left := entry.refs.Add(-1)
	if left <= 0 {
		smtcHandlerRegistry.Delete(this)
		entry.pinner.Unpin()
		return 0
	}
	return uintptr(left)
}

func smtcDelegateInvoke(this, sender, args uintptr) uintptr {
	if v, ok := smtcHandlerRegistry.Load(this); ok {
		entry := v.(*smtcHandlerEntry)
		if entry.invoke != nil {
			entry.invoke(sender, args)
		}
	}
	return hresultOK
}

// comVtblSlot reads function pointer at `index` from a COM object's vtable without unsafeptr conversions.
func comVtblSlot(obj uintptr, index int) uintptr {
	if obj == 0 {
		return 0
	}
	var vtbl uintptr
	_, _, _ = procRtlMoveMemory.Call(uintptr(unsafe.Pointer(&vtbl)), obj, unsafe.Sizeof(vtbl))
	if vtbl == 0 {
		return 0
	}
	var fn uintptr
	slotAddr := vtbl + uintptr(index)*unsafe.Sizeof(fn)
	_, _, _ = procRtlMoveMemory.Call(uintptr(unsafe.Pointer(&fn)), slotAddr, unsafe.Sizeof(fn))
	return fn
}

func comRelease(obj uintptr) {
	if obj == 0 {
		return
	}
	if fn := comVtblSlot(obj, 2); fn != 0 {
		_, _, _ = syscall.SyscallN(fn, obj)
	}
}

func comQueryInterface(obj uintptr, iid *comGUID) (uintptr, uintptr) {
	if obj == 0 || iid == nil {
		return 0, hresultNoInterface
	}
	fn := comVtblSlot(obj, 0)
	if fn == 0 {
		return 0, hresultNoInterface
	}
	var out uintptr
	hr, _, _ := syscall.SyscallN(fn, obj, uintptr(unsafe.Pointer(iid)), uintptr(unsafe.Pointer(&out)))
	return out, hr
}

func winrtCreateHString(s string) (uintptr, error) {
	if s == "" {
		return 0, nil
	}
	u16, err := syscall.UTF16FromString(s)
	if err != nil {
		return 0, err
	}
	// UTF16FromString includes the trailing NUL; WindowsCreateString takes character count without NUL.
	n := uint32(len(u16) - 1)
	if n == 0 {
		return 0, nil
	}
	var hs uintptr
	hr, _, _ := procWindowsCreateString.Call(uintptr(unsafe.Pointer(&u16[0])), uintptr(n), uintptr(unsafe.Pointer(&hs)))
	runtime.KeepAlive(u16)
	if hr != 0 {
		return 0, fmt.Errorf("WindowsCreateString failed: 0x%x", uint32(hr))
	}
	return hs, nil
}

func winrtDeleteHString(hs uintptr) {
	if hs != 0 {
		_, _, _ = procWindowsDeleteString.Call(hs)
	}
}

func winrtGetActivationFactory(className string, iid *comGUID) (uintptr, error) {
	hs, err := winrtCreateHString(className)
	if err != nil {
		return 0, err
	}
	defer winrtDeleteHString(hs)
	var factory uintptr
	hr, _, _ := procRoGetActivationFactory.Call(hs, uintptr(unsafe.Pointer(iid)), uintptr(unsafe.Pointer(&factory)))
	if hr != 0 || factory == 0 {
		return 0, fmt.Errorf("RoGetActivationFactory(%s) failed: 0x%x", className, uint32(hr))
	}
	return factory, nil
}

func winrtActivateInstance(className string) (uintptr, error) {
	hs, err := winrtCreateHString(className)
	if err != nil {
		return 0, err
	}
	defer winrtDeleteHString(hs)
	var inst uintptr
	hr, _, _ := procRoActivateInstance.Call(hs, uintptr(unsafe.Pointer(&inst)))
	if hr != 0 || inst == 0 {
		return 0, fmt.Errorf("RoActivateInstance(%s) failed: 0x%x", className, uint32(hr))
	}
	return inst, nil
}

func createThumbnailStreamRef(imgBytes []byte) uintptr {
	if len(imgBytes) == 0 {
		return 0
	}
	if procSHCreateMemStream.Find() != nil || procCreateRandomAccessStreamOverStream.Find() != nil {
		return 0
	}
	memStream, _, _ := procSHCreateMemStream.Call(uintptr(unsafe.Pointer(&imgBytes[0])), uintptr(uint32(len(imgBytes))))
	runtime.KeepAlive(imgBytes)
	if memStream == 0 {
		return 0
	}
	defer comRelease(memStream)

	var ras uintptr
	hr, _, _ := procCreateRandomAccessStreamOverStream.Call(
		memStream,
		bsosDefault,
		uintptr(unsafe.Pointer(&iidIRandomAccessStream)),
		uintptr(unsafe.Pointer(&ras)),
	)
	if hr != 0 || ras == 0 {
		return 0
	}
	defer comRelease(ras)

	factory, err := winrtGetActivationFactory("Windows.Storage.Streams.RandomAccessStreamReference", &iidIRandomAccessStreamReferenceStatics)
	if err != nil || factory == 0 {
		return 0
	}
	defer comRelease(factory)

	// IRandomAccessStreamReferenceStatics slot 8 = CreateFromStream(IRandomAccessStream, *IRandomAccessStreamReference)
	fn := comVtblSlot(factory, 8)
	if fn == 0 {
		return 0
	}
	var ref uintptr
	hr2, _, _ := syscall.SyscallN(fn, factory, ras, uintptr(unsafe.Pointer(&ref)))
	if hr2 != 0 {
		return 0
	}
	return ref
}

type smtcReq struct {
	clear    bool
	state    DeviceMediaState
	artKey   string
	artBytes []byte
}

// SMTCController bridges Android MediaSession updates to Windows System Media Transport Controls
// and forwards Windows hardware/flyout media buttons back via onCommand.
type SMTCController struct {
	reqCh   chan smtcReq
	closeCh chan struct{}
	doneCh  chan struct{}
	once    sync.Once
}

// NewSMTCController binds Windows SystemMediaTransportControls to top-level window hwnd.
// Commands pressed in Windows Quick Settings / lock screen / media keys invoke onCommand asynchronously.
func NewSMTCController(hwnd uintptr, onCommand func(cmd MediaCommand, seekPosMs int64)) (*SMTCController, error) {
	if hwnd == 0 {
		return nil, errors.New("smtc requires a valid top-level hwnd")
	}
	if procRoInitialize.Find() != nil ||
		procRoGetActivationFactory.Find() != nil ||
		procWindowsCreateString.Find() != nil ||
		procRtlMoveMemory.Find() != nil {
		return nil, errors.New("winrt combase api unavailable")
	}

	c := &SMTCController{
		reqCh:   make(chan smtcReq, 8),
		closeCh: make(chan struct{}),
		doneCh:  make(chan struct{}),
	}
	initErrCh := make(chan error, 1)
	go c.runLoop(hwnd, onCommand, initErrCh)
	if err := <-initErrCh; err != nil {
		return nil, err
	}
	return c, nil
}

// Update pushes a new Android MediaSession state (and optional artwork bytes) to Windows SMTC.
func (c *SMTCController) Update(st DeviceMediaState, artKey string, artBytes []byte) {
	if c == nil {
		return
	}
	var artCopy []byte
	if len(artBytes) > 0 {
		artCopy = append([]byte(nil), artBytes...)
	}
	req := smtcReq{
		clear:    !st.Active,
		state:    st,
		artKey:   strings.TrimSpace(artKey),
		artBytes: artCopy,
	}
	select {
	case <-c.doneCh:
		return
	default:
	}
	select {
	case c.reqCh <- req:
	default:
		// Coalesce stale pending updates so SMTC always reflects the latest playback state.
		select {
		case <-c.reqCh:
		default:
		}
		select {
		case c.reqCh <- req:
		case <-c.doneCh:
		}
	}
}

// Clear disables Windows SMTC and clears displayed metadata so local PC players keep media-key focus.
func (c *SMTCController) Clear() {
	if c == nil {
		return
	}
	req := smtcReq{clear: true}
	select {
	case <-c.doneCh:
		return
	default:
	}
	select {
	case c.reqCh <- req:
	default:
		select {
		case <-c.reqCh:
		default:
		}
		select {
		case c.reqCh <- req:
		case <-c.doneCh:
		}
	}
}

// Close disables Windows SMTC, unregisters callbacks, and terminates the dedicated WinRT worker thread.
func (c *SMTCController) Close() {
	if c == nil {
		return
	}
	c.once.Do(func() {
		close(c.closeCh)
		<-c.doneCh
	})
}

type smtcAppliedMeta struct {
	active      bool
	title       string
	artist      string
	album       string
	appID       string
	artKey      string
	enabled     bool
	hasTimeline bool
}

func (c *SMTCController) runLoop(hwnd uintptr, onCommand func(MediaCommand, int64), initErrCh chan<- error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	defer close(c.doneCh)

	hrInit, _, _ := procRoInitialize.Call(roInitMultithreaded)
	if hrInit == hresultOK || hrInit == hresultFalse {
		defer procRoUninitialize.Call()
	} else if uint32(hrInit) != rpcEChangedMode {
		initErrCh <- fmt.Errorf("RoInitialize failed: 0x%x", uint32(hrInit))
		return
	}

	interop, err := winrtGetActivationFactory("Windows.Media.SystemMediaTransportControls", &iidISystemMediaTransportControlsInterop)
	if err != nil {
		initErrCh <- err
		return
	}
	defer comRelease(interop)

	// ISystemMediaTransportControlsInterop slot 6 = GetForWindow(HWND, REFIID, void**)
	getForWindowFn := comVtblSlot(interop, 6)
	if getForWindowFn == 0 {
		initErrCh <- errors.New("ISystemMediaTransportControlsInterop.GetForWindow missing")
		return
	}
	var smtc uintptr
	hrGet, _, _ := syscall.SyscallN(
		getForWindowFn,
		interop,
		hwnd,
		uintptr(unsafe.Pointer(&iidISystemMediaTransportControls)),
		uintptr(unsafe.Pointer(&smtc)),
	)
	if hrGet != 0 || smtc == 0 {
		initErrCh <- fmt.Errorf("GetForWindow failed: 0x%x", uint32(hrGet))
		return
	}
	defer comRelease(smtc)

	smtc2, _ := comQueryInterface(smtc, &iidISystemMediaTransportControls2)
	if smtc2 != 0 {
		defer comRelease(smtc2)
	}

	// Register ButtonPressed handler.
	var btnToken int64
	btnDelegatePtr, _ := newSMTCDelegate(iidButtonPressedHandler, func(_, args uintptr) {
		if args == 0 || onCommand == nil {
			return
		}
		fn := comVtblSlot(args, 6) // ISystemMediaTransportControlsButtonPressedEventArgs.get_Button
		if fn == 0 {
			return
		}
		var btn int32
		hr, _, _ := syscall.SyscallN(fn, args, uintptr(unsafe.Pointer(&btn)))
		if hr != 0 {
			return
		}
		if cmd, ok := mapSMTCButtonToCommand(btn); ok {
			go onCommand(cmd, 0)
		}
	})
	addBtnFn := comVtblSlot(smtc, 32)
	if addBtnFn != 0 {
		hr, _, _ := syscall.SyscallN(addBtnFn, smtc, btnDelegatePtr, uintptr(unsafe.Pointer(&btnToken)))
		if hr == 0 {
			defer func() {
				if rmFn := comVtblSlot(smtc, 33); rmFn != 0 {
					_, _, _ = syscall.SyscallN(rmFn, smtc, uintptr(btnToken))
				}
			}()
		}
	}
	// Release our initial ref on delegate after WinRT add_ButtonPressed took its own ref (or failed).
	defer comRelease(btnDelegatePtr)

	// Register PlaybackPositionChangeRequested handler (timeline scrubbing).
	var posToken int64
	var posDelegatePtr uintptr
	if smtc2 != 0 {
		posDelegatePtr, _ = newSMTCDelegate(iidPositionChangeHandler, func(_, args uintptr) {
			if args == 0 || onCommand == nil {
				return
			}
			fn := comVtblSlot(args, 6) // IPlaybackPositionChangeRequestedEventArgs.get_RequestedPlaybackPosition
			if fn == 0 {
				return
			}
			var ticks int64
			hr, _, _ := syscall.SyscallN(fn, args, uintptr(unsafe.Pointer(&ticks)))
			if hr != 0 {
				return
			}
			posMs := ticks / 10000
			if posMs < 0 {
				posMs = 0
			}
			go onCommand(MediaCmdSeek, posMs)
		})
		if addPosFn := comVtblSlot(smtc2, 13); addPosFn != 0 {
			hr, _, _ := syscall.SyscallN(addPosFn, smtc2, posDelegatePtr, uintptr(unsafe.Pointer(&posToken)))
			if hr == 0 {
				defer func() {
					if rmFn := comVtblSlot(smtc2, 14); rmFn != 0 {
						_, _, _ = syscall.SyscallN(rmFn, smtc2, uintptr(posToken))
					}
				}()
			}
		}
		defer comRelease(posDelegatePtr)
	}

	// Start disabled until an active phone media session arrives.
	applySMTCClear(smtc)
	initErrCh <- nil

	var applied smtcAppliedMeta
	for {
		select {
		case <-c.closeCh:
			applySMTCClear(smtc)
			return
		case req := <-c.reqCh:
			if req.clear || !req.state.Active {
				if applied.enabled || applied.active {
					applySMTCClear(smtc)
					applied = smtcAppliedMeta{}
				}
				continue
			}
			applySMTCState(smtc, smtc2, req.state, req.artKey, req.artBytes, &applied)
		}
	}
}

func mapSMTCButtonToCommand(btn int32) (MediaCommand, bool) {
	switch btn {
	case smtcBtnPlay:
		return MediaCmdPlay, true
	case smtcBtnPause:
		return MediaCmdPause, true
	case smtcBtnNext:
		return MediaCmdNext, true
	case smtcBtnPrevious:
		return MediaCmdPrev, true
	case smtcBtnStop:
		return MediaCmdStop, true
	default:
		return "", false
	}
}

func smtcPutBool(smtc uintptr, slot int, val bool) {
	fn := comVtblSlot(smtc, slot)
	if fn == 0 {
		return
	}
	var b uintptr
	if val {
		b = 1
	}
	_, _, _ = syscall.SyscallN(fn, smtc, b)
}

func smtcPutUint32(obj uintptr, slot int, val uint32) {
	fn := comVtblSlot(obj, slot)
	if fn == 0 {
		return
	}
	_, _, _ = syscall.SyscallN(fn, obj, uintptr(val))
}

func smtcPutString(obj uintptr, slot int, val string) {
	fn := comVtblSlot(obj, slot)
	if fn == 0 {
		return
	}
	hs, err := winrtCreateHString(val)
	if err != nil {
		return
	}
	defer winrtDeleteHString(hs)
	_, _, _ = syscall.SyscallN(fn, obj, hs)
}

func applySMTCClear(smtc uintptr) {
	smtcPutUint32(smtc, 7, smtcPlaybackStatusClosed)
	smtcPutBool(smtc, 13, false) // IsPlayEnabled
	smtcPutBool(smtc, 17, false) // IsPauseEnabled
	smtcPutBool(smtc, 27, false) // IsNextEnabled
	smtcPutBool(smtc, 25, false) // IsPreviousEnabled
	smtcPutBool(smtc, 15, false) // IsStopEnabled

	if getUpdater := comVtblSlot(smtc, 8); getUpdater != 0 {
		var updater uintptr
		hr, _, _ := syscall.SyscallN(getUpdater, smtc, uintptr(unsafe.Pointer(&updater)))
		if hr == 0 && updater != 0 {
			if clearFn := comVtblSlot(updater, 16); clearFn != 0 {
				_, _, _ = syscall.SyscallN(clearFn, updater)
			}
			if updateFn := comVtblSlot(updater, 17); updateFn != 0 {
				_, _, _ = syscall.SyscallN(updateFn, updater)
			}
			comRelease(updater)
		}
	}
	smtcPutBool(smtc, 11, false) // IsEnabled = false
}

func mapPlaybackStateToSMTC(st MediaPlaybackState) uint32 {
	switch st {
	case MediaStatePlaying:
		return smtcPlaybackStatusPlaying
	case MediaStateBuffering:
		return smtcPlaybackStatusChanging
	case MediaStatePaused:
		return smtcPlaybackStatusPaused
	case MediaStateStopped:
		return smtcPlaybackStatusStopped
	default:
		return smtcPlaybackStatusClosed
	}
}

func applySMTCState(smtc, smtc2 uintptr, st DeviceMediaState, artKey string, artBytes []byte, prev *smtcAppliedMeta) {
	smtcPutBool(smtc, 11, true) // IsEnabled
	smtcPutBool(smtc, 13, st.CanPlay())
	smtcPutBool(smtc, 17, st.CanPause())
	smtcPutBool(smtc, 27, st.CanNext())
	smtcPutBool(smtc, 25, st.CanPrev())
	smtcPutBool(smtc, 15, st.CanStop())
	smtcPutUint32(smtc, 7, mapPlaybackStateToSMTC(st.State))

	title := st.Title
	if title == "" {
		title = st.AppName
	}
	if title == "" {
		title = st.Package
	}
	artist := st.Artist
	if artist == "" && st.AppName != "" && st.AppName != title {
		artist = st.AppName
	}
	album := st.Album
	appID := st.Package

	needDisplayUpdate := !prev.active ||
		prev.title != title ||
		prev.artist != artist ||
		prev.album != album ||
		prev.appID != appID ||
		prev.artKey != artKey

	if needDisplayUpdate {
		if getUpdater := comVtblSlot(smtc, 8); getUpdater != 0 {
			var updater uintptr
			hr, _, _ := syscall.SyscallN(getUpdater, smtc, uintptr(unsafe.Pointer(&updater)))
			if hr == 0 && updater != 0 {
				smtcPutUint32(updater, 7, smtcMediaTypeMusic)
				smtcPutString(updater, 9, appID)

				if getMusic := comVtblSlot(updater, 12); getMusic != 0 {
					var music uintptr
					hrM, _, _ := syscall.SyscallN(getMusic, updater, uintptr(unsafe.Pointer(&music)))
					if hrM == 0 && music != 0 {
						smtcPutString(music, 7, title)
						smtcPutString(music, 11, artist)
						smtcPutString(music, 9, st.AppName) // AlbumArtist
						if music2, hr2 := comQueryInterface(music, &iidIMusicDisplayProperties2); hr2 == 0 && music2 != 0 {
							smtcPutString(music2, 7, album) // AlbumTitle
							comRelease(music2)
						}
						comRelease(music)
					}
				}

				if prev.artKey != artKey || !prev.active {
					if putThumb := comVtblSlot(updater, 11); putThumb != 0 {
						if len(artBytes) > 0 {
							if thumbRef := createThumbnailStreamRef(artBytes); thumbRef != 0 {
								_, _, _ = syscall.SyscallN(putThumb, updater, thumbRef)
								comRelease(thumbRef)
							}
						} else {
							_, _, _ = syscall.SyscallN(putThumb, updater, 0)
						}
					}
				}

				if updateFn := comVtblSlot(updater, 17); updateFn != 0 {
					_, _, _ = syscall.SyscallN(updateFn, updater)
				}
				comRelease(updater)
			}
		}
		prev.active = true
		prev.enabled = true
		prev.title = title
		prev.artist = artist
		prev.album = album
		prev.appID = appID
		prev.artKey = artKey
	} else {
		prev.enabled = true
	}

	if smtc2 != 0 {
		if st.DurationMs > 0 {
			applySMTCTimeline(smtc2, st)
			prev.hasTimeline = true
		} else if prev.hasTimeline {
			applySMTCTimeline(smtc2, DeviceMediaState{})
			prev.hasTimeline = false
		}
	}
}

func applySMTCTimeline(smtc2 uintptr, st DeviceMediaState) {
	inst, err := winrtActivateInstance("Windows.Media.SystemMediaTransportControlsTimelineProperties")
	if err != nil || inst == 0 {
		return
	}
	defer comRelease(inst)

	tp, hr := comQueryInterface(inst, &iidISystemMediaTransportControlsTimelineProperties)
	if hr != 0 || tp == 0 {
		return
	}
	defer comRelease(tp)

	endTicks := st.DurationMs * 10000
	posTicks := st.PositionMs * 10000
	if posTicks < 0 {
		posTicks = 0
	}
	if posTicks > endTicks {
		posTicks = endTicks
	}

	putTimeSpan := func(slot int, ticks int64) {
		if fn := comVtblSlot(tp, slot); fn != 0 {
			_, _, _ = syscall.SyscallN(fn, tp, uintptr(ticks))
		}
	}
	putTimeSpan(7, 0)         // StartTime
	putTimeSpan(9, endTicks)  // EndTime
	putTimeSpan(11, 0)        // MinSeekTime
	if st.CanSeek() {
		putTimeSpan(13, endTicks) // MaxSeekTime
	} else {
		putTimeSpan(13, 0)
	}
	putTimeSpan(15, posTicks) // Position

	if updateTL := comVtblSlot(smtc2, 12); updateTL != 0 {
		_, _, _ = syscall.SyscallN(updateTL, smtc2, tp)
	}
}
