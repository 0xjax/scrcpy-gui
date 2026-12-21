package app

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	_ "golang.org/x/image/bmp"
	_ "golang.org/x/image/webp"

	"github.com/0xjax/scrcpy-gui/internal/config"
	"github.com/0xjax/scrcpy-gui/internal/paths"
	"github.com/0xjax/scrcpy-gui/internal/runtime"
	"github.com/0xjax/scrcpy-gui/internal/scrcpy"
)

const defaultFooterTip = "拖动排序 · Ctrl+K 搜索 · 拖入文件发往手机"

// AppCard pairs a persisted config entry with its decoded UI bitmap and fallback badge metadata.
type AppCard struct {
	Key        string
	Index      int
	Entry      config.AppEntry
	Bitmap     *ui.Bitmap
	HasIcon    bool
	BadgeText  string
	BadgeColor s.Color
	IsPortrait bool
}

// RuntimeRow represents a merged local and/or upstream scrcpy win64 version row.
type RuntimeRow struct {
	Tag         string
	IsInstalled bool
	IsActive    bool
	Release     *runtime.UpstreamRelease
}

// RunningSession represents an active scrcpy window spawned by this launcher.
type RunningSession struct {
	ID          int64
	Package     string
	AuxKey      string
	DisplayID   int
	Label       string
	Serial      string
	PID         int
	HWND        uintptr
	StopOnClose bool
	IsMirror    bool
	HasAudio    bool
	WantsAudio  bool
	StartedAt   time.Time
	killFn      func() error
	mockLive    bool
}

// ActivityBlockedHint describes an in-app navigation launch aborted by Android/OEM background-popup restrictions.
type ActivityBlockedHint struct {
	Serial  string
	Package string
	Label   string
}

func activityBlockedHintEqual(x, y *ActivityBlockedHint) bool {
	if x == nil || y == nil {
		return x == y
	}
	return *x == *y
}

type audioRelaySession struct {
	Serial   string
	PID      int
	killFn   func() error
	mockLive bool
}

type cachedBitmap struct {
	modTime int64
	size    int64
	bmp     *ui.Bitmap
}

// App owns the launcher state, reactive UI signals, tray, and scrcpy/ADB actions.
type App struct {
	mu                sync.Mutex
	paths             *paths.Paths
	cfg               *config.AppConfig
	win               *mygo.Window
	tray              *mygo.Tray
	uiCtx             *ui.Context
	quitting          atomic.Bool
	checkingDevice    atomic.Bool
	lastDeviceCheck      time.Time
	lastWarmupDevKey     string
	lastWarmupAt         time.Time
	selectedSerial       string
	lastDevice           scrcpy.DeviceStatus
	lastMDNSServices     []scrcpy.MDNSService
	lastQuickState       scrcpy.DeviceQuickState
	lastDND              bool
	autoIconAttempted    map[string]bool
	catalogItems           []scrcpy.DeviceAppItem
	catalogDeviceKey       string
	catalogUpdatedAt       time.Time
	catalogNameByPkg       map[string]string
	catalogIconAttempted   map[string]bool
	installedPkgSerial     string
	installedPkgs          map[string]struct{}
	installedPkgsCheckedAt time.Time
	iconCache            map[string]cachedBitmap
	trayIconPNG          []byte
	trayBadgedPNG        []byte
	trayBadgeShown       bool
	appIconBmp           *ui.Bitmap

	sessions                 []RunningSession
	audioRelays              map[string]*audioRelaySession
	audioBridgeSerial        string
	nextSessionID            int64
	pendingPermPkg           string
	pendingPermLabel         string
	permHintNotifiedSessions map[int64]bool
	lastPermHintToast        *ActivityBlockedHint
	lastSubmixBoostAt        time.Time
	castAudioSyncCancel      context.CancelFunc
	keepUnlockedCancel      context.CancelFunc
	keepUnlockedSeq      uint64
	keepUnlockedSerial   string
	keepUnlockedUntil    time.Time
	keepUnlockedMins     int
	recentClosedApps     []string
	notifState             NotifForwardState
	lastDesktopToast       *DesktopToastSpec
	lastVisibleNotifs      []scrcpy.DeviceNotification
	dismissedNotifs        map[string]string
	unreadRegularCount     int
	lastNotifSyncAt        time.Time
	bgAppsSyncedSerial     string
	lastBgAppsSyncAt       time.Time
	pkgOrientLocks         map[string]scrcpy.AppOrientationLock
	runtimeOrientLocks     map[string]scrcpy.AppOrientationLock
	orientDeviceKey        string
	orientCache            scrcpy.AppOrientationCache
	lastPopoverClosedAt          time.Time
	lastPopoverClosedTab         int
	ignoreNextPopoverClose       bool
	popoverOutsideDismissPending bool
	popoverOutsideDismissTab     int
	popoverOutsideDismissSeq     uint64
	mainPopoverSuppressClickTab  int
	lastFlyoutClosedAt           time.Time
	lastFlyoutClosedKind         string

	floatingWin           *mygo.Window
	mainWinVisible        bool
	mainWinFocused        bool
	floatingFlyout        *mygo.Window
	floatingFlyoutKindCur string
	flyoutSeq             uint64
	floatingCtx           *ui.Context
	flyoutCtx             *ui.Context
	floatingResizing      bool
	floatingShiftX        int
	floatingWinW          int
	floatingSavedPos      *mygo.Point
	dockWatcher           *scrcpy.WindowDockWatcher
	dockReconcileStop     chan struct{}
	lastActiveDockHWND    uintptr
	dockMovingHWND        uintptr
	dockMovingSince       time.Time
	sessionTitleBarDark   map[uintptr]bool
	syncBarQueued         atomic.Bool
	fetchingPowerLock     atomic.Bool
	physicalScreenBusy    atomic.Bool
	registeredHotkey      string
	capturingScreenshot   atomic.Bool

	monitorMu         sync.Mutex
	monitorStop       chan struct{}
	fetchingQuick     atomic.Bool
	fetchingNotifs    atomic.Bool
	fetchingBgApps    atomic.Bool
	fetchingFiles         atomic.Bool
	fetchingInstalledPkgs atomic.Bool
	syncingCatalog        atomic.Bool
	syncingNotifIcons  atomic.Bool
	syncingOrientLocks atomic.Bool
	orientCacheSaveMu  sync.Mutex
	catalogCancelMu   sync.Mutex
	catalogCancel     context.CancelFunc
	notifWatchMu      sync.Mutex
	notifWatchCancel  context.CancelFunc
	notifWatchSerial  string
	notifWatchForward bool

	mediaSyncMu              sync.Mutex
	mediaSMTC                *scrcpy.SMTCController
	mediaWatchCancel         context.CancelFunc
	mediaWatchSerial         string
	mediaWatchHandle         *scrcpy.MediaWatchHandle
	mediaIdleTimer           *time.Timer
	mediaIdleTimeoutOverride time.Duration
	mediaLastState           scrcpy.DeviceMediaState
	mediaSyncHook            func(active bool, st scrcpy.DeviceMediaState)
	mediaCommandHook         func(serial string, cmd scrcpy.MediaCommand, seekPosMs int64)

	disableNativeLaunch           bool
	disableDeviceActions          bool
	trackMockSessions             bool
	downloadDirOverride           string
	startMenuShortcutPathOverride string
	desktopNotifyHook             func(DesktopToastSpec)
	badgeCountHook                func(int)
	forceStopHook                 func(serial, pkg string)
	coldStartStopHook             func(serial, pkg string)
	dismissNotifHook              func(serial, key string) error
	invokeNotifActionHook         func(serial, key string, actionIdx int) (scrcpy.ActionInvokeResult, error)
	copyTextHook                  func(text string) error
	queryDeviceLockHook           func(ctx context.Context, serial string) (locked bool, known bool)
	keepUnlockedHook              func(ctx context.Context, serial string, dur time.Duration, onAcquired func()) (endedByLock bool, err error)
	setPhysicalDisplayPowerHook   func(ctx context.Context, serial string, screenOff bool) error
	clipboardWriteImageHook       func([]byte) error
	tileWindowsHook               func([]scrcpy.WindowTarget) bool
	screenshotCaptureHook         func(context.Context, string) ([]byte, error)
	windowCaptureHook             func(hwnd uintptr, pid int) ([]byte, error)
	launchArgsHook                func(args []string)
	audioRelayHook                func(action, serial string, args []string)
	boostRemoteSubmixHook         func(ctx context.Context, serial string) (scrcpy.RemoteSubmixBoostResult, error)
	listPhoneFilesHook            func(context.Context, string, []string) ([]scrcpy.PhoneFileItem, error)
	pullPhoneFileHook             func(context.Context, string, string, string) error
	pushPhoneFileHook             func(context.Context, string, string, string) (string, error)
	queryStaticOrientHook         func(ctx context.Context, serial string, pkgs []string) map[string]scrcpy.AppOrientationLock
	queryRunningOrientHook        func(ctx context.Context, serial string) map[string]scrcpy.AppOrientationLock
	queryInstalledPackagesHook    func(ctx context.Context, serial string) (map[string]struct{}, error)
	runtimeOrientProbeDelays      []time.Duration
	openAppPermissionsHook        func(ctx context.Context, serial string, displayID int, pkg string) (bool, error)
	permHintNotifyHook            func(ActivityBlockedHint)

	// Reactive UI signals (written only on the UI thread via post/handlers)
	cards                   *ui.Signal[[]AppCard]
	appCatalog              *ui.Signal[[]scrcpy.DeviceAppItem]
	catalogSyncing          *ui.Signal[bool]
	uninstalledPkgs         *ui.Signal[map[string]bool]
	dismissedUninstalledKey *ui.Signal[string]
	iconCacheRev            *ui.Signal[int]
	pkgOrientRev       *ui.Signal[int]
	runningSessions    *ui.Signal[[]RunningSession]
	backgroundApps     *ui.Signal[[]scrcpy.DeviceBackgroundApp]
	recentClosedBg     *ui.Signal[[]string]
	loadingBgApps      *ui.Signal[bool]
	showKeepBgApps     *ui.Signal[bool]
	device             *ui.Signal[scrcpy.DeviceStatus]
	mdnsServices       *ui.Signal[[]scrcpy.MDNSService]
	activeVersion      *ui.Signal[string]
	footerTip          *ui.Signal[string]
	footerKind         *ui.Signal[string]
	refreshingDevice   *ui.Signal[bool]
	dndEnabled         *ui.Signal[bool]
	quickState         *ui.Signal[scrcpy.DeviceQuickState]
	notifications      *ui.Signal[[]scrcpy.DeviceNotification]
	loadingNotifs      *ui.Signal[bool]
	showOngoingNotifs  *ui.Signal[bool]
	controlCenterTab   *ui.Signal[int]
	searchQuery        *ui.Signal[string]
	showDevicePopover  *ui.Signal[bool]
	turnScreenOff         *ui.Signal[bool]
	physicalScreenOff     *ui.Signal[bool]
	physicalScreenPending *ui.Signal[bool]
	themeMode             *ui.Signal[string]
	floatingBarMode       *ui.Signal[string]
	globalHotkey          *ui.Signal[string]
	floatingFlyoutKind    *ui.Signal[string]
	barDocked             *ui.Signal[bool]
	barCompact            *ui.Signal[bool]
	barHideMain           *ui.Signal[bool]
	barHostDark           *ui.Signal[bool]
	barHostThemeKnown     *ui.Signal[bool]
	capturingShotSig      *ui.Signal[bool]
	deviceLocked          *ui.Signal[bool]
	keepUnlockedActive    *ui.Signal[bool]
	keepUnlockedRemainMin *ui.Signal[int]
	audioBridgeActive     *ui.Signal[bool]
	permHint              *ui.Signal[*ActivityBlockedHint]
	searchInput           ui.Element

	showAdd          *ui.Signal[bool]
	editingCard      *ui.Signal[*AppCard]
	showSettings     *ui.Signal[bool]
	showRuntime      *ui.Signal[bool]
	showWireless      *ui.Signal[bool]
	showPhoneFiles    *ui.Signal[bool]
	phoneFiles        *ui.Signal[[]scrcpy.PhoneFileItem]
	loadingPhoneFiles *ui.Signal[bool]
	phoneFileCategory *ui.Signal[string]
	pushingFiles      *ui.Signal[bool]
	upstreamReleases  *ui.Signal[[]runtime.UpstreamRelease]
}

func runningSessionsEqual(x, y []RunningSession) bool {
	if len(x) != len(y) {
		return false
	}
	for i := range x {
		a, b := x[i], y[i]
		if a.ID != b.ID ||
			a.Package != b.Package ||
			a.AuxKey != b.AuxKey ||
			a.DisplayID != b.DisplayID ||
			a.Label != b.Label ||
			a.Serial != b.Serial ||
			a.PID != b.PID ||
			a.HWND != b.HWND ||
			a.StopOnClose != b.StopOnClose ||
			a.IsMirror != b.IsMirror ||
			a.HasAudio != b.HasAudio ||
			a.WantsAudio != b.WantsAudio ||
			!a.StartedAt.Equal(b.StartedAt) {
			return false
		}
	}
	return true
}

func deviceAppItemsEqual(x, y []scrcpy.DeviceAppItem) bool {
	return slices.Equal(x, y)
}

func deviceStatusEqual(a, b scrcpy.DeviceStatus) bool {
	return a.State == b.State &&
		a.Text == b.Text &&
		a.SelectedSerial == b.SelectedSerial &&
		a.AutoConnected == b.AutoConnected &&
		slices.Equal(a.Devices, b.Devices) &&
		slices.Equal(a.MDNSServices, b.MDNSServices)
}

// New initializes the Native UI application state from paths and persisted config.
func New(p *paths.Paths, cfg *config.AppConfig, trayIconPNG []byte) *App {
	if cfg == nil {
		cfg = config.CreateDefault()
	}
	initTheme := strings.ToLower(strings.TrimSpace(cfg.Defaults.Theme))
	switch initTheme {
	case "light", "dark", "system":
	default:
		initTheme = "system"
	}
	var appBmp *ui.Bitmap
	if len(trayIconPNG) > 0 {
		appBmp, _ = ui.DecodeBitmapScaled(trayIconPNG, 48)
	}
	cache := scrcpy.LoadAppCatalogCache(p)
	catalogNames := make(map[string]string, len(cache.Apps))
	for _, it := range cache.Apps {
		k := strings.ToLower(strings.TrimSpace(it.Package))
		name := strings.TrimSpace(it.Name)
		if k != "" && name != "" {
			if _, exists := catalogNames[k]; !exists {
				catalogNames[k] = name
			}
		}
	}
	var catalogUpdatedAt time.Time
	if cache.UpdatedAt > 0 {
		catalogUpdatedAt = time.Unix(cache.UpdatedAt, 0)
	}
	orientCache := scrcpy.LoadAppOrientationCache(p)

	initDevice := scrcpy.DeviceStatus{State: scrcpy.StateDisconnected, Text: "正在检测设备..."}
	initQuick := scrcpy.DeviceQuickState{BatteryLevel: -1, VolumePct: -1, VolumeIndex: -1}
	a := &App{
		paths:                p,
		cfg:                  cfg,
		lastDevice:              initDevice,
		lastQuickState:          initQuick,
		autoIconAttempted:    make(map[string]bool),
		catalogItems:         slices.Clone(cache.Apps),
		catalogDeviceKey:     cache.DeviceKey,
		catalogUpdatedAt:     catalogUpdatedAt,
		catalogNameByPkg:     catalogNames,
		catalogIconAttempted: make(map[string]bool),
		iconCache:            make(map[string]cachedBitmap),
		audioRelays:                 make(map[string]*audioRelaySession),
		dismissedNotifs:             make(map[string]string),
		pkgOrientLocks:              make(map[string]scrcpy.AppOrientationLock),
		runtimeOrientLocks:          make(map[string]scrcpy.AppOrientationLock),
		orientCache:                 orientCache,
		sessionTitleBarDark:         make(map[uintptr]bool),
		permHintNotifiedSessions:    make(map[int64]bool),
		mainPopoverSuppressClickTab: -1,
		trayIconPNG:                 trayIconPNG,
		trayBadgedPNG:               RenderBadgedTrayIcon(trayIconPNG, 1),
		appIconBmp:                  appBmp,
		cards:                       ui.NewSignalFunc([]AppCard(nil), nil),
		appCatalog:                  ui.NewSignalFunc(slices.Clone(cache.Apps), deviceAppItemsEqual),
		catalogSyncing:              ui.NewSignal(false),
		uninstalledPkgs:             ui.NewSignalFunc(map[string]bool{}, maps.Equal),
		dismissedUninstalledKey:     ui.NewSignal(""),
		iconCacheRev:                ui.NewSignal(0),
		pkgOrientRev:                ui.NewSignal(0),
		runningSessions:      ui.NewSignalFunc([]RunningSession(nil), runningSessionsEqual),
		backgroundApps:       ui.NewSignalFunc([]scrcpy.DeviceBackgroundApp(nil), slices.Equal),
		recentClosedBg:       ui.NewSignalFunc([]string(nil), slices.Equal),
		loadingBgApps:        ui.NewSignal(false),
		showKeepBgApps:       ui.NewSignal(false),
		device:               ui.NewSignalFunc(initDevice, deviceStatusEqual),
		mdnsServices:         ui.NewSignalFunc([]scrcpy.MDNSService(nil), slices.Equal),
		activeVersion:        ui.NewSignal(runtime.ActiveVersion(p)),
		footerTip:            ui.NewSignal(defaultFooterTip),
		footerKind:           ui.NewSignal(""),
		refreshingDevice:     ui.NewSignal(false),
		dndEnabled:           ui.NewSignal(false),
		quickState:           ui.NewSignal(initQuick),
		notifications:        ui.NewSignalFunc([]scrcpy.DeviceNotification(nil), scrcpy.DeviceNotificationsEqual),
		loadingNotifs:        ui.NewSignal(false),
		showOngoingNotifs:    ui.NewSignal(false),
		controlCenterTab:     ui.NewSignal(0),
		searchQuery:          ui.NewSignal(""),
		showDevicePopover:    ui.NewSignal(false),
		turnScreenOff:         ui.NewSignal(cfg.Defaults.TurnScreenOff),
		physicalScreenOff:     ui.NewSignal(false),
		physicalScreenPending: ui.NewSignal(false),
		themeMode:             ui.NewSignal(initTheme),
		floatingBarMode:       ui.NewSignal(cfg.Defaults.FloatingBarMode),
		globalHotkey:          ui.NewSignal(cfg.Defaults.GlobalHotkey),
		floatingFlyoutKind:    ui.NewSignal(""),
		barDocked:             ui.NewSignal(false),
		barCompact:            ui.NewSignal(false),
		barHideMain:           ui.NewSignal(false),
		barHostDark:           ui.NewSignal(false),
		barHostThemeKnown:     ui.NewSignal(false),
		capturingShotSig:      ui.NewSignal(false),
		deviceLocked:          ui.NewSignal(false),
		keepUnlockedActive:    ui.NewSignal(false),
		keepUnlockedRemainMin: ui.NewSignal(0),
		audioBridgeActive:     ui.NewSignal(false),
		permHint:              ui.NewSignalFunc[*ActivityBlockedHint](nil, activityBlockedHintEqual),
		showAdd:               ui.NewSignal(false),
		editingCard:          ui.NewSignal[*AppCard](nil),
		showSettings:         ui.NewSignal(false),
		showRuntime:          ui.NewSignal(false),
		showWireless:         ui.NewSignal(false),
		showPhoneFiles:       ui.NewSignal(false),
		phoneFiles:           ui.NewSignalFunc([]scrcpy.PhoneFileItem(nil), slices.Equal),
		loadingPhoneFiles:    ui.NewSignal(false),
		phoneFileCategory:    ui.NewSignal("all"),
		pushingFiles:         ui.NewSignal(false),
		upstreamReleases:     ui.NewSignalFunc([]runtime.UpstreamRelease(nil), nil),
	}
	a.mu.Lock()
	initial := a.rebuildCardsLocked()
	a.mu.Unlock()
	a.cards.Set(initial)
	return a
}

func (a *App) post(fn func()) {
	a.mu.Lock()
	c := a.uiCtx
	if c == nil {
		c = a.flyoutCtx
	}
	if c == nil {
		c = a.floatingCtx
	}
	win := a.win
	a.mu.Unlock()
	if c != nil {
		c.Post(fn)
		return
	}
	if win != nil && mygo.App.IsReady() {
		win.Update(fn)
		return
	}
	fn()
}

func (a *App) setFooter(kind, text string) {
	a.post(func() {
		a.footerKind.Set(kind)
		a.footerTip.Set(text)
		a.mu.Lock()
		c := a.uiCtx
		fc := a.flyoutCtx
		win := a.win
		mainFocused := a.mainWinFocused
		a.mu.Unlock()
		if text != "" && text != defaultFooterTip {
			toastType := "info"
			if kind == "error" || kind == "success" {
				toastType = kind
			}
			toast := ui.Toast{
				ID:      "status",
				Title:   text,
				Type:    toastType,
				Timeout: 3 * time.Second,
			}
			if c != nil {
				c.AddToast(toast)
			}
			mainInactive := win == nil || !win.IsVisible() || !mainFocused
			if fc != nil && mainInactive {
				fc.AddToast(toast)
			}
		}
	})
}

func (a *App) syncCardsOnMain() {
	a.mu.Lock()
	cards := a.rebuildCardsLocked()
	ver := runtime.ActiveVersion(a.paths)
	missing := a.computeUninstalledPackagesLocked()
	a.mu.Unlock()

	a.post(func() {
		a.cards.Set(cards)
		a.activeVersion.Set(ver)
		a.uninstalledPkgs.Set(missing)
		a.iconCacheRev.Update(func(v int) int { return v + 1 })
	})
}

func (a *App) computeUninstalledPackagesLocked() map[string]bool {
	out := make(map[string]bool)
	if a.lastDevice.State != scrcpy.StateConnected {
		return out
	}
	serial := strings.TrimSpace(a.selectedSerial)
	if serial == "" || a.installedPkgSerial != serial || len(a.installedPkgs) == 0 {
		return out
	}
	for _, entry := range a.cfg.Apps {
		pkg := strings.TrimSpace(entry.Package)
		if !scrcpy.IsValidPackageName(pkg) {
			continue
		}
		key := strings.ToLower(pkg)
		if _, ok := a.installedPkgs[key]; !ok {
			out[key] = true
		}
	}
	return out
}

func (a *App) isPackageUninstalledLocked(pkg string) bool {
	if a.lastDevice.State != scrcpy.StateConnected {
		return false
	}
	serial := strings.TrimSpace(a.selectedSerial)
	if serial == "" || a.installedPkgSerial != serial || len(a.installedPkgs) == 0 {
		return false
	}
	clean := strings.TrimSpace(pkg)
	if !scrcpy.IsValidPackageName(clean) {
		return false
	}
	_, ok := a.installedPkgs[strings.ToLower(clean)]
	return !ok
}

func (a *App) isPackageUninstalled(pkg string) bool {
	key := strings.ToLower(strings.TrimSpace(pkg))
	if key == "" {
		return false
	}
	return a.uninstalledPkgs.Peek()[key]
}

func (a *App) isPackageUninstalledReactive(pkg string) bool {
	key := strings.ToLower(strings.TrimSpace(pkg))
	if key == "" {
		return false
	}
	return a.uninstalledPkgs.Get()[key]
}

func (a *App) clearInstalledPackages() {
	a.mu.Lock()
	a.installedPkgSerial = ""
	a.installedPkgs = nil
	a.installedPkgsCheckedAt = time.Time{}
	a.mu.Unlock()

	a.post(func() {
		a.uninstalledPkgs.Set(map[string]bool{})
	})
}

func (a *App) applyInstalledPackages(serial string, pkgs map[string]struct{}) int {
	if strings.TrimSpace(serial) == "" || len(pkgs) == 0 {
		return 0
	}
	cloned := maps.Clone(pkgs)
	now := time.Now()

	var prunedCatalog []scrcpy.DeviceAppItem
	var prunedDevKey string
	var persistPath *paths.Paths
	catalogChanged := false

	a.mu.Lock()
	if a.lastDevice.State != scrcpy.StateConnected || a.selectedSerial != serial {
		a.mu.Unlock()
		return 0
	}
	a.installedPkgSerial = serial
	a.installedPkgs = cloned
	a.installedPkgsCheckedAt = now

	curDevKey := a.currentDeviceCatalogKeyLocked()
	if curDevKey != "" && a.catalogDeviceKey == curDevKey && len(a.catalogItems) > 0 {
		filtered := make([]scrcpy.DeviceAppItem, 0, len(a.catalogItems))
		for _, it := range a.catalogItems {
			k := strings.ToLower(strings.TrimSpace(it.Package))
			if k == "" {
				continue
			}
			if _, ok := cloned[k]; ok {
				filtered = append(filtered, it)
			}
		}
		if len(filtered) != len(a.catalogItems) && len(filtered) > 0 {
			catalogChanged = true
			a.catalogItems = filtered
			nameMap := make(map[string]string, len(filtered))
			for _, it := range filtered {
				k := strings.ToLower(strings.TrimSpace(it.Package))
				name := strings.TrimSpace(it.Name)
				if k != "" && name != "" {
					if _, exists := nameMap[k]; !exists {
						nameMap[k] = name
					}
				}
			}
			a.catalogNameByPkg = nameMap
			prunedCatalog = slices.Clone(filtered)
			prunedDevKey = curDevKey
			persistPath = a.paths
		}
	}

	missing := a.computeUninstalledPackagesLocked()
	missingCount := len(missing)
	a.mu.Unlock()

	if catalogChanged && persistPath != nil {
		_ = scrcpy.SaveAppCatalogCache(persistPath, scrcpy.AppCatalogCache{
			DeviceKey: prunedDevKey,
			UpdatedAt: now.Unix(),
			Apps:      prunedCatalog,
		})
	}
	a.post(func() {
		a.uninstalledPkgs.Set(missing)
		if catalogChanged {
			a.appCatalog.Set(slices.Clone(prunedCatalog))
		}
	})
	return missingCount
}

// RefreshInstalledPackagesAsync queries the connected device's installed packages via `adb shell pm list packages`
// to detect cards whose Android apps were uninstalled.
func (a *App) RefreshInstalledPackagesAsync(force bool) {
	a.refreshInstalledPackagesAsync(force, false)
}

// RecheckInstalledPackagesAsync forces an installed-package check and reports the outcome in the footer bar.
func (a *App) RecheckInstalledPackagesAsync() {
	a.refreshInstalledPackagesAsync(true, true)
}

func (a *App) refreshInstalledPackagesAsync(force, reportFooter bool) {
	a.mu.Lock()
	hook := a.queryInstalledPackagesHook
	disable := a.disableDeviceActions && hook == nil
	connected := a.lastDevice.State == scrcpy.StateConnected
	serial := a.selectedSerial
	fresh := !force &&
		a.installedPkgSerial == serial &&
		len(a.installedPkgs) > 0 &&
		time.Since(a.installedPkgsCheckedAt) < 8*time.Second
	a.mu.Unlock()

	if disable || !connected || serial == "" || a.quitting.Load() {
		if reportFooter && !connected {
			a.setFooter("error", "未检测到已连接设备，无法检测安装状态")
		}
		return
	}
	if fresh {
		return
	}
	if !a.fetchingInstalledPkgs.CompareAndSwap(false, true) {
		return
	}

	go func() {
		defer a.fetchingInstalledPkgs.Store(false)
		ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
		defer cancel()

		var (
			pkgs map[string]struct{}
			err  error
		)
		if hook != nil {
			pkgs, err = hook(ctx, serial)
		} else {
			pkgs, err = scrcpy.QueryInstalledPackages(ctx, a.paths, serial)
		}
		if err != nil || len(pkgs) == 0 {
			if reportFooter {
				a.setFooter("error", "重新检测失败，请确认手机连接状态")
			}
			return
		}
		remaining := a.applyInstalledPackages(serial, pkgs)
		if reportFooter {
			if remaining == 0 {
				a.setFooter("success", "已重新检测，全部应用均已安装")
			} else {
				a.setFooter("info", fmt.Sprintf("已重新检测，仍有 %d 个应用未在当前手机安装", remaining))
			}
		}
	}()
}

// RemoveUninstalledApps removes all configured cards confirmed uninstalled on the connected device.
func (a *App) RemoveUninstalledApps() (int, error) {
	a.mu.Lock()
	missing := a.computeUninstalledPackagesLocked()
	if len(missing) == 0 {
		a.mu.Unlock()
		return 0, nil
	}
	kept := make([]config.AppEntry, 0, len(a.cfg.Apps))
	removed := 0
	var lastName string
	for _, entry := range a.cfg.Apps {
		key := strings.ToLower(strings.TrimSpace(entry.Package))
		if missing[key] {
			removed++
			name := strings.TrimSpace(entry.Name)
			if name == "" {
				name = entry.Package
			}
			lastName = name
			continue
		}
		kept = append(kept, entry)
	}
	if removed == 0 {
		a.mu.Unlock()
		return 0, nil
	}
	a.cfg.Apps = kept
	err := config.Save(a.paths, a.cfg)
	a.mu.Unlock()
	if err != nil {
		return 0, err
	}

	a.post(func() {
		a.dismissedUninstalledKey.Set("")
	})
	a.syncCardsOnMain()
	if removed == 1 {
		a.setFooter("success", "已移除未安装应用："+lastName)
	} else {
		a.setFooter("success", fmt.Sprintf("已清理 %d 个未安装应用卡片", removed))
	}
	return removed, nil
}

func (a *App) bumpIconCacheRev() {
	a.post(func() {
		a.iconCacheRev.Update(func(v int) int { return v + 1 })
	})
}

func (a *App) loadAnyBitmapForPackage(pkg string) *ui.Bitmap {
	clean := strings.TrimSpace(pkg)
	if clean == "" {
		return nil
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	iconPath := scrcpy.ResolveAnyIconPath(a.paths, config.AppEntry{Package: clean})
	return a.loadBitmapCachedLocked(iconPath)
}

func (a *App) resolveCatalogAppNameLocked(pkg, channelName string) string {
	key := strings.ToLower(strings.TrimSpace(pkg))
	if key != "" {
		if name := strings.TrimSpace(a.catalogNameByPkg[key]); name != "" {
			return name
		}
		for _, it := range a.appCatalog.Peek() {
			if strings.EqualFold(strings.TrimSpace(it.Package), key) {
				if name := strings.TrimSpace(it.Name); name != "" {
					return name
				}
			}
		}
	}
	return fallbackAppName(pkg, channelName)
}

func (a *App) currentDeviceCatalogKeyLocked() string {
	for _, d := range a.lastDevice.Devices {
		if d.Serial == a.selectedSerial {
			return scrcpy.DeviceCatalogKey(d)
		}
	}
	if len(a.lastDevice.Devices) > 0 {
		return scrcpy.DeviceCatalogKey(a.lastDevice.Devices[0])
	}
	return strings.TrimSpace(a.selectedSerial)
}

func (a *App) setAppCatalog(items []scrcpy.DeviceAppItem, deviceKey string, persist bool) {
	cloned := slices.Clone(items)
	nameMap := make(map[string]string, len(cloned))
	for _, it := range cloned {
		k := strings.ToLower(strings.TrimSpace(it.Package))
		name := strings.TrimSpace(it.Name)
		if k != "" && name != "" {
			if _, exists := nameMap[k]; !exists {
				nameMap[k] = name
			}
		}
	}
	now := time.Now()

	a.mu.Lock()
	a.catalogItems = cloned
	a.catalogDeviceKey = deviceKey
	a.catalogUpdatedAt = now
	a.catalogNameByPkg = nameMap
	p := a.paths
	a.mu.Unlock()

	if persist {
		_ = scrcpy.SaveAppCatalogCache(p, scrcpy.AppCatalogCache{
			DeviceKey: deviceKey,
			UpdatedAt: now.Unix(),
			Apps:      cloned,
		})
	}
	a.post(func() {
		a.appCatalog.Set(slices.Clone(cloned))
	})
}

// CachedMDNSServices returns the latest known LAN wireless debugging services.
func (a *App) CachedMDNSServices() []scrcpy.MDNSService {
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.lastDevice.MDNSServices) > 0 {
		return slices.Clone(a.lastDevice.MDNSServices)
	}
	return slices.Clone(a.lastMDNSServices)
}

// UpdateCachedMDNSServices updates cached mDNS service discovery results across dialog opens.
func (a *App) UpdateCachedMDNSServices(services []scrcpy.MDNSService) {
	cloned := slices.Clone(services)
	a.mu.Lock()
	a.lastMDNSServices = cloned
	a.lastDevice.MDNSServices = cloned
	st := a.lastDevice
	a.mu.Unlock()

	a.post(func() {
		a.device.Set(st)
		a.mdnsServices.Set(cloned)
	})
}

// SyncAppCatalogAsync refreshes the installed app catalog and warms missing icons in data/cache/.
func (a *App) SyncAppCatalogAsync(force bool) {
	a.mu.Lock()
	disable := a.disableDeviceActions
	connected := a.lastDevice.State == scrcpy.StateConnected
	serial := a.selectedSerial
	deviceKey := a.currentDeviceCatalogKeyLocked()
	fresh := !force &&
		len(a.catalogItems) > 0 &&
		a.catalogDeviceKey == deviceKey &&
		!a.catalogUpdatedAt.IsZero() &&
		time.Since(a.catalogUpdatedAt) < 10*time.Minute
	itemsSnap := slices.Clone(a.catalogItems)
	a.mu.Unlock()

	if disable || !connected || serial == "" || a.quitting.Load() {
		return
	}
	if fresh {
		go a.warmCatalogIconsAsync(serial, itemsSnap)
		return
	}
	if !a.syncingCatalog.CompareAndSwap(false, true) {
		return
	}

	a.catalogCancelMu.Lock()
	if a.catalogCancel != nil {
		a.catalogCancel()
	}
	baseCtx, baseCancel := context.WithCancel(context.Background())
	a.catalogCancel = baseCancel
	a.catalogCancelMu.Unlock()

	a.post(func() { a.catalogSyncing.Set(true) })

	go func() {
		defer a.syncingCatalog.Store(false)
		defer baseCancel()

		listCtx, listCancel := context.WithTimeout(baseCtx, 28*time.Second)
		items, err := scrcpy.FetchInstalledAppsForDevice(listCtx, a.paths, serial)
		listCancel()

		a.post(func() { a.catalogSyncing.Set(false) })
		if err != nil || len(items) == 0 || baseCtx.Err() != nil {
			return
		}
		a.setAppCatalog(items, deviceKey, true)

		iconCtx, iconCancel := context.WithTimeout(baseCtx, 45*time.Second)
		defer iconCancel()
		a.warmCatalogIcons(iconCtx, serial, items)
	}()
}

func (a *App) warmCatalogIconsAsync(serial string, items []scrcpy.DeviceAppItem) {
	if a.quitting.Load() || len(items) == 0 || strings.TrimSpace(serial) == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	a.warmCatalogIcons(ctx, serial, items)
}

func (a *App) warmCatalogIcons(ctx context.Context, serial string, items []scrcpy.DeviceAppItem) {
	if ctx.Err() != nil || a.quitting.Load() || strings.TrimSpace(serial) == "" || len(items) == 0 {
		return
	}

	ordered := make([]scrcpy.DeviceAppItem, 0, len(items))
	for _, it := range items {
		if !it.IsSystem {
			ordered = append(ordered, it)
		}
	}
	for _, it := range items {
		if it.IsSystem {
			ordered = append(ordered, it)
		}
	}

	var missing []string
	seen := make(map[string]struct{}, len(ordered))
	a.mu.Lock()
	if a.disableDeviceActions {
		a.mu.Unlock()
		return
	}
	for _, it := range ordered {
		pkg := strings.TrimSpace(it.Package)
		if !scrcpy.IsValidPackageName(pkg) {
			continue
		}
		key := strings.ToLower(pkg)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		if scrcpy.ResolveAnyIconPath(a.paths, config.AppEntry{Package: pkg}) != "" {
			continue
		}
		if a.catalogIconAttempted[key] {
			continue
		}
		a.catalogIconAttempted[key] = true
		missing = append(missing, pkg)
	}
	a.mu.Unlock()

	if len(missing) == 0 {
		return
	}
	_, _ = scrcpy.FetchAppIconsToDir(ctx, a.paths, serial, a.paths.CacheIconsDir(), missing, func([]string) {
		a.bumpIconCacheRev()
	})
}

func (a *App) fetchNotificationIconsAsync(serial string, pkgs []string) {
	if a.quitting.Load() || strings.TrimSpace(serial) == "" || len(pkgs) == 0 {
		return
	}
	if !a.syncingNotifIcons.CompareAndSwap(false, true) {
		return
	}
	defer a.syncingNotifIcons.Store(false)

	var missing []string
	seen := make(map[string]struct{}, len(pkgs))
	a.mu.Lock()
	if a.disableDeviceActions {
		a.mu.Unlock()
		return
	}
	for _, raw := range pkgs {
		pkg := strings.TrimSpace(raw)
		if !scrcpy.IsValidPackageName(pkg) {
			continue
		}
		key := strings.ToLower(pkg)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		if scrcpy.ResolveAnyIconPath(a.paths, config.AppEntry{Package: pkg}) != "" {
			continue
		}
		if a.catalogIconAttempted[key] {
			continue
		}
		a.catalogIconAttempted[key] = true
		missing = append(missing, pkg)
	}
	a.mu.Unlock()

	if len(missing) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	_, _ = scrcpy.FetchAppIconsToDir(ctx, a.paths, serial, a.paths.CacheIconsDir(), missing, func([]string) {
		a.bumpIconCacheRev()
	})
}

func (a *App) rebuildCardsLocked() []AppCard {
	out := make([]AppCard, 0, len(a.cfg.Apps))
	counts := make(map[string]int, len(a.cfg.Apps))

	for i, entry := range a.cfg.Apps {
		pkg := strings.TrimSpace(entry.Package)
		n := counts[pkg]
		counts[pkg] = n + 1
		key := fmt.Sprintf("%s#%d", pkg, n)

		label := strings.TrimSpace(entry.Name)
		if label == "" {
			label = pkg
		}
		badgeKey := pkg
		if badgeKey == "" {
			badgeKey = entry.Name
		}

		iconPath := scrcpy.ResolveIconPath(a.paths, entry)
		bmp := a.loadBitmapCachedLocked(iconPath)

		out = append(out, AppCard{
			Key:        key,
			Index:      i,
			Entry:      entry,
			Bitmap:     bmp,
			HasIcon:    iconPath != "",
			BadgeText:  scrcpy.GetBadgeText(label),
			BadgeColor: s.Hex(scrcpy.GetBadgeColor(badgeKey)),
			IsPortrait: scrcpy.IsPortraitDisplay(entry.Display),
		})
	}
	return out
}

func (a *App) loadBitmapCachedLocked(iconPath string) *ui.Bitmap {
	if iconPath == "" {
		return nil
	}
	info, err := os.Stat(iconPath)
	if err != nil || info.IsDir() {
		return nil
	}
	modTime := info.ModTime().UnixNano()
	size := info.Size()
	if cached, ok := a.iconCache[iconPath]; ok && cached.modTime == modTime && cached.size == size {
		return cached.bmp
	}

	raw, err := os.ReadFile(iconPath)
	if err != nil || len(raw) == 0 {
		return nil
	}
	bmp, err := ui.DecodeBitmapScaled(raw, 128)
	if err != nil {
		return nil
	}
	a.iconCache[iconPath] = cachedBitmap{
		modTime: modTime,
		size:    size,
		bmp:     bmp,
	}
	return bmp
}

func (a *App) applyQuickState(st scrcpy.DeviceQuickState) {
	var (
		canceledKeep bool
		keepCancel   context.CancelFunc
	)
	a.mu.Lock()
	a.lastQuickState = st
	a.lastDND = st.DNDEnabled
	if st.DeviceLockedKnown && st.DeviceLocked && a.keepUnlockedCancel != nil {
		keepCancel = a.stopKeepUnlockedLocked()
		canceledKeep = true
	}
	a.mu.Unlock()
	if keepCancel != nil {
		keepCancel()
	}
	a.post(func() {
		a.quickState.Set(st)
		a.dndEnabled.Set(st.DNDEnabled)
		if st.PhysicalScreenKnown {
			a.physicalScreenOff.Set(st.PhysicalScreenOff)
		}
		if st.DeviceLockedKnown {
			a.deviceLocked.Set(st.DeviceLocked)
		}
		if canceledKeep {
			a.keepUnlockedActive.Set(false)
			a.keepUnlockedRemainMin.Set(0)
		}
	})
	if canceledKeep {
		a.setFooter("info", "手机已锁屏，防锁屏已自动失效")
	}
	a.updateTrayTooltip()
}

func (a *App) applyDeviceLockState(locked, cancelKeepUnlocked, notifyKeepCancel bool) {
	var (
		canceledKeep bool
		keepCancel   context.CancelFunc
	)
	a.mu.Lock()
	a.lastQuickState.DeviceLockedKnown = true
	a.lastQuickState.DeviceLocked = locked
	if locked && cancelKeepUnlocked && a.keepUnlockedCancel != nil {
		keepCancel = a.stopKeepUnlockedLocked()
		canceledKeep = true
	}
	st := a.lastQuickState
	a.mu.Unlock()
	if keepCancel != nil {
		keepCancel()
	}
	a.post(func() {
		a.quickState.Set(st)
		a.deviceLocked.Set(locked)
		if canceledKeep {
			a.keepUnlockedActive.Set(false)
			a.keepUnlockedRemainMin.Set(0)
		}
	})
	if canceledKeep && notifyKeepCancel {
		a.setFooter("info", "手机已锁屏，防锁屏已自动失效")
	}
}

func (a *App) applyFetchedQuickState(qs scrcpy.DeviceQuickState) {
	a.mu.Lock()
	if a.physicalScreenBusy.Load() || !qs.PhysicalScreenKnown {
		prev := a.lastQuickState
		qs.PhysicalScreenKnown = prev.PhysicalScreenKnown
		qs.PhysicalScreenOff = prev.PhysicalScreenOff
	}
	if !qs.DeviceLockedKnown {
		prev := a.lastQuickState
		qs.DeviceLockedKnown = prev.DeviceLockedKnown
		qs.DeviceLocked = prev.DeviceLocked
	}
	a.mu.Unlock()
	a.applyQuickState(qs)
}

// RefreshPowerLockStateAsync refreshes physical screen power and keyguard lock status for the active device.
// It returns false when an ADB power/lock query is already in flight so callers can retry after debounce.
func (a *App) RefreshPowerLockStateAsync() bool {
	a.mu.Lock()
	disable := a.disableDeviceActions
	connected := a.lastDevice.State == scrcpy.StateConnected
	serial := a.selectedSerial
	lockHook := a.queryDeviceLockHook
	a.mu.Unlock()

	if !connected {
		return true
	}
	if lockHook != nil {
		locked, known := lockHook(context.Background(), serial)
		if known {
			a.applyDeviceLockState(locked, true, true)
		}
		return true
	}
	if disable || strings.TrimSpace(serial) == "" {
		return true
	}
	if !a.fetchingPowerLock.CompareAndSwap(false, true) {
		return false
	}
	go func() {
		defer a.fetchingPowerLock.Store(false)
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		res := scrcpy.QueryDevicePowerLockState(ctx, a.paths, serial)
		var (
			canceledKeep bool
			keepCancel   context.CancelFunc
		)
		a.mu.Lock()
		stillConnected := a.lastDevice.State == scrcpy.StateConnected && a.selectedSerial == serial
		if !stillConnected {
			a.mu.Unlock()
			return
		}
		updateScreen := res.PhysicalScreenKnown && !a.physicalScreenBusy.Load()
		if updateScreen {
			a.lastQuickState.PhysicalScreenKnown = true
			a.lastQuickState.PhysicalScreenOff = res.PhysicalScreenOff
		}
		if res.DeviceLockedKnown {
			a.lastQuickState.DeviceLockedKnown = true
			a.lastQuickState.DeviceLocked = res.DeviceLocked
			if res.DeviceLocked && a.keepUnlockedCancel != nil {
				keepCancel = a.stopKeepUnlockedLocked()
				canceledKeep = true
			}
		}
		st := a.lastQuickState
		a.mu.Unlock()
		if keepCancel != nil {
			keepCancel()
		}
		a.post(func() {
			a.quickState.Set(st)
			if updateScreen {
				a.physicalScreenOff.Set(res.PhysicalScreenOff)
			}
			if res.DeviceLockedKnown {
				a.deviceLocked.Set(res.DeviceLocked)
			}
			if canceledKeep {
				a.keepUnlockedActive.Set(false)
				a.keepUnlockedRemainMin.Set(0)
			}
		})
		if canceledKeep {
			a.setFooter("info", "手机已锁屏，防锁屏已自动失效")
		}
	}()
	return true
}

// RefreshQuickStateAsync refreshes phone battery and quick toggle telemetry off the UI thread.
func (a *App) RefreshQuickStateAsync() {
	a.mu.Lock()
	disable := a.disableDeviceActions
	connected := a.lastDevice.State == scrcpy.StateConnected
	serial := a.selectedSerial
	a.mu.Unlock()
	if disable || !connected {
		return
	}
	if !a.fetchingQuick.CompareAndSwap(false, true) {
		return
	}
	go func() {
		defer a.fetchingQuick.Store(false)
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if qs, err := scrcpy.QueryDeviceQuickState(ctx, a.paths, serial); err == nil {
			a.applyFetchedQuickState(qs)
			a.reconcileCastAudioOnQuickState(serial, qs)
		}
	}()
}

const controlCenterCacheTTL = 15 * time.Second

func (a *App) shouldFetchNotifications(force bool) (serial string, fetch bool, showSpinner bool) {
	a.mu.Lock()
	disable := a.disableDeviceActions
	connected := a.lastDevice.State == scrcpy.StateConnected
	serial = a.selectedSerial
	forwardEnabled := a.cfg.Defaults.ForwardNotifications
	synced := serial != "" && a.notifState.Initialized && a.notifState.Serial == serial && !a.lastNotifSyncAt.IsZero()
	stale := a.lastNotifSyncAt.IsZero() || time.Since(a.lastNotifSyncAt) >= controlCenterCacheTTL
	a.mu.Unlock()

	if disable || !connected || serial == "" {
		return "", false, false
	}
	if !force {
		if forwardEnabled && synced {
			return serial, false, false
		}
		if !forwardEnabled && synced && !stale {
			return serial, false, false
		}
	}
	return serial, true, !synced
}

// EnsureNotificationsFreshAsync loads an initial notification snapshot (or refreshes when live
// notification watching is off and the cache is stale), keeping live-tracked snapshots flicker-free.
func (a *App) EnsureNotificationsFreshAsync() {
	a.refreshNotifications(false)
}

// RefreshNotificationsAsync fetches an active notification snapshot over ADB without opening the main screen.
func (a *App) RefreshNotificationsAsync() {
	a.refreshNotifications(true)
}

func (a *App) refreshNotifications(force bool) {
	serial, fetch, showSpinner := a.shouldFetchNotifications(force)
	if !fetch {
		return
	}
	if !a.fetchingNotifs.CompareAndSwap(false, true) {
		return
	}
	if showSpinner {
		a.post(func() { a.loadingNotifs.Set(true) })
	}
	go func() {
		defer a.fetchingNotifs.Store(false)
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		items, err := scrcpy.QueryNotifications(ctx, a.paths, serial)
		if showSpinner {
			a.post(func() {
				a.loadingNotifs.Set(false)
			})
		}
		if err == nil && a.SelectedSerial() == serial {
			a.applyNotificationsSnapshot(serial, items, true)
		}
	}()
}

// OpenControlCenter opens the Device Control Center popover on tab (0: quick controls, 1: notifications, 2: tasks).
const toggleDismissSuppressWindow = 280 * time.Millisecond

// RecordMainPopoverClosed records an external dismissal of the main control center popover.
func (a *App) RecordMainPopoverClosed(tab int) {
	a.mu.Lock()
	if a.ignoreNextPopoverClose {
		a.ignoreNextPopoverClose = false
		a.mu.Unlock()
		return
	}
	a.lastPopoverClosedAt = time.Now()
	a.lastPopoverClosedTab = tab
	a.popoverOutsideDismissPending = true
	a.popoverOutsideDismissTab = tab
	a.popoverOutsideDismissSeq++
	seq := a.popoverOutsideDismissSeq
	a.mu.Unlock()

	a.post(func() {
		a.clearMainPopoverOutsideDismiss(seq)
	})
}

func (a *App) clearMainPopoverOutsideDismiss(seq uint64) {
	a.mu.Lock()
	if a.popoverOutsideDismissSeq == seq {
		a.popoverOutsideDismissPending = false
	}
	a.mu.Unlock()
}

// OnMainControlCenterTriggerPress binds press-time outside-dismissal detection to a main titlebar
// popover trigger so slow clicks never reopen a popover dismissed on PointerDown.
func (a *App) OnMainControlCenterTriggerPress(tab int) {
	a.mu.Lock()
	if (a.popoverOutsideDismissPending || (!a.lastPopoverClosedAt.IsZero() && time.Since(a.lastPopoverClosedAt) < 80*time.Millisecond)) &&
		a.lastPopoverClosedTab == tab {
		a.mainPopoverSuppressClickTab = tab
		a.popoverOutsideDismissPending = false
		a.lastPopoverClosedAt = time.Time{}
	} else {
		a.mainPopoverSuppressClickTab = -1
	}
	a.mu.Unlock()
}

// CancelMainControlCenterTriggerPress clears any pending press-level click suppression.
func (a *App) CancelMainControlCenterTriggerPress(tab int) {
	a.mu.Lock()
	if a.mainPopoverSuppressClickTab == tab {
		a.mainPopoverSuppressClickTab = -1
	}
	a.mu.Unlock()
}

// DismissMainPopover closes the main control center popover explicitly without triggering toggle suppression.
func (a *App) DismissMainPopover() {
	if !a.showDevicePopover.Peek() {
		return
	}
	a.mu.Lock()
	a.ignoreNextPopoverClose = true
	a.popoverOutsideDismissPending = false
	a.mainPopoverSuppressClickTab = -1
	a.lastPopoverClosedAt = time.Time{}
	a.mu.Unlock()
	a.showDevicePopover.Set(false)
}

// ToggleMainControlCenter toggles or switches the main window control center popover safely against outside-press dismissal.
func (a *App) ToggleMainControlCenter(tab int, matchTab bool) {
	if a.showDevicePopover.Peek() {
		if !matchTab || a.controlCenterTab.Peek() == tab {
			a.DismissMainPopover()
			return
		}
		a.OpenControlCenter(tab)
		return
	}
	a.mu.Lock()
	pressSuppressed := matchTab && a.mainPopoverSuppressClickTab == tab
	if pressSuppressed {
		a.mainPopoverSuppressClickTab = -1
		a.popoverOutsideDismissPending = false
		a.lastPopoverClosedAt = time.Time{}
		a.mu.Unlock()
		return
	}
	a.mainPopoverSuppressClickTab = -1
	closedAt := a.lastPopoverClosedAt
	closedTab := a.lastPopoverClosedTab
	suppress := matchTab && !closedAt.IsZero() && time.Since(closedAt) < toggleDismissSuppressWindow && closedTab == tab
	if suppress {
		a.lastPopoverClosedAt = time.Time{}
		a.lastPopoverClosedTab = 0
	}
	a.mu.Unlock()
	if suppress {
		return
	}
	a.OpenControlCenter(tab)
}

func (a *App) OpenControlCenter(tab int) {
	if tab < 0 || tab > 2 {
		tab = 0
	}
	a.mu.Lock()
	a.ignoreNextPopoverClose = false
	a.popoverOutsideDismissPending = false
	a.mainPopoverSuppressClickTab = -1
	a.lastPopoverClosedAt = time.Time{}
	a.mu.Unlock()
	a.post(func() {
		a.controlCenterTab.Set(tab)
		a.showDevicePopover.Set(true)
	})
	switch tab {
	case 0:
		a.RefreshQuickStateAsync()
	case 1:
		a.EnsureNotificationsFreshAsync()
	case 2:
		a.EnsureBackgroundAppsFreshAsync()
	}
}

// SetMainWindowFocusState tracks whether the main window is currently visible and focused
// and updates floating bar visibility accordingly.
func (a *App) SetMainWindowFocusState(visible, focused bool) {
	a.mu.Lock()
	a.mainWinVisible = visible
	a.mainWinFocused = focused
	a.mu.Unlock()
	a.SyncFloatingBarVisibility()
}

func (a *App) resolveDeviceStatusLocked(st scrcpy.DeviceStatus) scrcpy.DeviceStatus {
	if len(st.Devices) == 0 {
		a.selectedSerial = ""
		st.SelectedSerial = ""
		a.lastDevice = st
		return st
	}
	if len(st.Devices) == 1 {
		a.selectedSerial = st.Devices[0].Serial
		st.SelectedSerial = a.selectedSerial
		st.Text = st.Devices[0].Label
		a.lastDevice = st
		return st
	}

	chosen := st.Devices[0]
	for _, d := range st.Devices {
		if d.Serial == a.selectedSerial {
			chosen = d
			break
		}
	}
	a.selectedSerial = chosen.Serial
	st.SelectedSerial = chosen.Serial
	st.Text = fmt.Sprintf("%s · %d台", chosen.Model, len(st.Devices))
	a.lastDevice = st
	return st
}

// SelectedSerial returns the currently targeted ADB device serial, or empty if none is selected.
func (a *App) SelectedSerial() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.selectedSerial
}

// SelectDevice switches the active target ADB device when multiple devices are connected.
func (a *App) SelectDevice(serial string) {
	clean := strings.TrimSpace(serial)
	if clean == "" {
		return
	}

	a.mu.Lock()
	st := a.lastDevice
	a.mu.Unlock()
	if len(st.Devices) == 0 {
		st = a.device.Peek()
	}

	var chosen *scrcpy.ConnectedDevice
	for i := range st.Devices {
		if st.Devices[i].Serial == clean {
			d := st.Devices[i]
			chosen = &d
			break
		}
	}
	if chosen == nil {
		return
	}

	a.mu.Lock()
	a.selectedSerial = chosen.Serial
	resolved := a.resolveDeviceStatusLocked(st)
	disableActions := a.disableDeviceActions
	if a.catalogDeviceKey != "" && a.catalogDeviceKey != scrcpy.DeviceCatalogKey(*chosen) {
		a.catalogIconAttempted = make(map[string]bool)
	}
	a.lastQuickState.DeviceLockedKnown = false
	a.lastQuickState.DeviceLocked = false
	a.lastQuickState.PhysicalScreenKnown = false
	a.lastQuickState.PhysicalScreenOff = false
	a.mu.Unlock()

	a.post(func() {
		a.device.Set(resolved)
		a.deviceLocked.Set(false)
		a.physicalScreenOff.Set(false)
		a.physicalScreenPending.Set(false)
	})
	a.setFooter("info", "已切换目标设备："+chosen.Label)

	a.resetNotificationTracking()
	a.clearBackgroundApps()
	a.clearInstalledPackages()
	a.clearPackageOrientationCache()
	a.hydrateRuntimeOrientationCache(scrcpy.DeviceCatalogKey(*chosen))
	a.syncKeepUnlocked()
	a.clearAudioBridgeForDeviceChange(chosen.Serial)
	a.syncCastAudioStateOnMain()
	if !disableActions {
		a.RefreshQuickStateAsync()
		a.ensureNotificationWatcher(true, chosen.Serial)
		a.ensureMediaSyncWatcher(true, chosen.Serial)
		go a.syncNotificationsBaselineAsync(chosen.Serial)
		a.warmupBackgroundAppsAsync()
		go a.SyncAppOrientationLocksAsync()
		go a.fetchMissingIconsAsync(nil, false)
		go a.RefreshInstalledPackagesAsync(true)
		go a.SyncAppCatalogAsync(false)
	}
	a.mu.Lock()
	_, castActive := a.activeAudioOwnerPIDsLocked(chosen.Serial)
	a.mu.Unlock()
	if castActive {
		a.triggerCastAudioSync(chosen.Serial)
	}
}

// StartDeviceMonitor runs an end-to-end 30s wireless ADB keepalive heartbeat, periodically
// retries mDNS discovery/reconnect while disconnected, and refreshes quick telemetry every 60s.
func (a *App) StartDeviceMonitor() {
	a.monitorMu.Lock()
	if a.monitorStop != nil {
		a.monitorMu.Unlock()
		return
	}
	stop := make(chan struct{})
	a.monitorStop = stop
	a.monitorMu.Unlock()

	go func() {
		ticker := time.NewTicker(15 * time.Second)
		defer ticker.Stop()
		lastHeartbeat := time.Now()
		lastQuickRefresh := time.Now()
		var lastDisconnectPoll time.Time
		disconnectedMisses := 0
		for {
			select {
			case <-stop:
				return
			case <-ticker.C:
				if a.quitting.Load() || a.checkingDevice.Load() {
					continue
				}
				a.mu.Lock()
				disable := a.disableDeviceActions
				st := a.lastDevice
				serial := a.selectedSerial
				win := a.win
				hasSessions := len(a.sessions) > 0
				a.mu.Unlock()
				if disable || st.State == scrcpy.StateUnauthorized {
					continue
				}
				now := time.Now()
				if st.State != scrcpy.StateConnected {
					interval := 20 * time.Second
					if disconnectedMisses >= 4 {
						interval = 30 * time.Second
					}
					if lastDisconnectPoll.IsZero() || now.Sub(lastDisconnectPoll) >= interval {
						lastDisconnectPoll = now
						disconnectedMisses++
						a.RefreshDeviceAsync(false)
					}
					continue
				}
				disconnectedMisses = 0
				isWireless := false
				for _, d := range st.Devices {
					if d.Serial == serial {
						isWireless = d.IsWireless
						break
					}
				}
				winVisible := win == nil || win.IsVisible() || a.isFloatingBarVisible()
				heartbeatInterval := 90 * time.Second
				if winVisible || hasSessions {
					heartbeatInterval = 45 * time.Second
				}
				if isWireless && now.Sub(lastHeartbeat) >= heartbeatInterval {
					lastHeartbeat = now
					ctx, cancel := context.WithTimeout(context.Background(), 7*time.Second)
					alive := scrcpy.CheckDeviceAlive(ctx, a.paths, serial)
					cancel()
					if !alive {
						a.RefreshDeviceAsync(true)
						continue
					}
				}
				if (winVisible || hasSessions) && now.Sub(lastQuickRefresh) >= 60*time.Second {
					lastQuickRefresh = now
					a.RefreshQuickStateAsync()
					a.RefreshInstalledPackagesAsync(false)
				}
			}
		}
	}()
}

// StopDeviceMonitor terminates the background wireless ADB heartbeat goroutine, notification watcher, and pending timers.
func (a *App) StopDeviceMonitor() {
	a.monitorMu.Lock()
	stop := a.monitorStop
	a.monitorStop = nil
	a.monitorMu.Unlock()
	if stop != nil {
		close(stop)
	}
	a.ensureNotificationWatcher(false, "")
	a.ensureMediaSyncWatcher(false, "")
	a.catalogCancelMu.Lock()
	if a.catalogCancel != nil {
		a.catalogCancel()
		a.catalogCancel = nil
	}
	a.catalogCancelMu.Unlock()
	a.mu.Lock()
	castCancel := a.castAudioSyncCancel
	a.castAudioSyncCancel = nil
	a.mu.Unlock()
	if castCancel != nil {
		castCancel()
	}
	a.updateUnreadBadges(0)
}

// RefreshDeviceAsync polls `adb devices -l` (with mDNS auto-reconnect) off the main thread unless throttled.
func (a *App) RefreshDeviceAsync(force bool) {
	a.mu.Lock()
	recent := !force && !a.lastDeviceCheck.IsZero() && time.Since(a.lastDeviceCheck) < 2*time.Second
	disableActions := a.disableDeviceActions
	a.mu.Unlock()
	if recent || disableActions {
		return
	}
	if !a.checkingDevice.CompareAndSwap(false, true) {
		return
	}

	a.mu.Lock()
	a.lastDeviceCheck = time.Now()
	a.mu.Unlock()
	a.post(func() { a.refreshingDevice.Set(true) })

	go func() {
		defer a.checkingDevice.Store(false)
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		st := scrcpy.QueryDeviceStatus(ctx, a.paths)

		a.mu.Lock()
		resolved := a.resolveDeviceStatusLocked(st)
		updateMDNS := len(resolved.MDNSServices) > 0 || resolved.State != scrcpy.StateConnected
		var mdnsCopy []scrcpy.MDNSService
		if updateMDNS {
			mdnsCopy = slices.Clone(resolved.MDNSServices)
			a.lastMDNSServices = mdnsCopy
		}
		a.mu.Unlock()

		a.post(func() {
			a.device.Set(resolved)
			if updateMDNS {
				a.mdnsServices.Set(mdnsCopy)
			}
			a.refreshingDevice.Set(false)
		})
		a.syncKeepUnlocked()
		if resolved.AutoConnected {
			a.setFooter("success", "已通过局域网自动重连："+resolved.Text)
		}
		if resolved.State == scrcpy.StateConnected {
			a.mu.Lock()
			devKey := a.currentDeviceCatalogKeyLocked()
			alreadyInit := a.notifState.Initialized && a.notifState.Serial == resolved.SelectedSerial
			notifFresh := alreadyInit && !a.lastNotifSyncAt.IsZero() && time.Since(a.lastNotifSyncAt) < controlCenterCacheTTL
			needHeavyWarmup := force || devKey == "" || devKey != a.lastWarmupDevKey || a.lastWarmupAt.IsZero() || time.Since(a.lastWarmupAt) >= 2*time.Minute
			if needHeavyWarmup {
				a.lastWarmupDevKey = devKey
				a.lastWarmupAt = time.Now()
			}
			a.mu.Unlock()
			a.hydrateRuntimeOrientationCache(devKey)
			qCtx, qCancel := context.WithTimeout(context.Background(), 5*time.Second)
			qs, qErr := scrcpy.QueryDeviceQuickState(qCtx, a.paths, resolved.SelectedSerial)
			qCancel()
			if qErr == nil {
				a.applyFetchedQuickState(qs)
			}
			if !notifFresh && a.fetchingNotifs.CompareAndSwap(false, true) {
				items, nErr := func() ([]scrcpy.DeviceNotification, error) {
					defer a.fetchingNotifs.Store(false)
					nCtx, nCancel := context.WithTimeout(context.Background(), 8*time.Second)
					defer nCancel()
					return scrcpy.QueryNotifications(nCtx, a.paths, resolved.SelectedSerial)
				}()
				if nErr == nil && a.SelectedSerial() == resolved.SelectedSerial {
					a.applyNotificationsSnapshot(resolved.SelectedSerial, items, alreadyInit)
				}
			}
			a.ensureNotificationWatcher(true, resolved.SelectedSerial)
			a.ensureMediaSyncWatcher(true, resolved.SelectedSerial)
			targetSerial := resolved.SelectedSerial
			go a.runPostConnectWarmups(targetSerial, needHeavyWarmup, force)
		} else {
			a.ensureNotificationWatcher(false, "")
			a.ensureMediaSyncWatcher(false, "")
			a.clearAudioBridgeForDeviceChange("")
			a.applyQuickState(scrcpy.DeviceQuickState{BatteryLevel: -1, VolumePct: -1, VolumeIndex: -1})
			a.post(func() {
				a.physicalScreenOff.Set(false)
				a.physicalScreenPending.Set(false)
				a.deviceLocked.Set(false)
			})
			a.resetNotificationTracking()
			a.clearBackgroundApps()
			a.clearInstalledPackages()
			a.clearPackageOrientationCache()
		}
	}()
}

func (a *App) runPostConnectWarmups(serial string, heavy, force bool) {
	if strings.TrimSpace(serial) == "" || a.quitting.Load() {
		return
	}
	stillConnected := func() bool {
		if a.quitting.Load() {
			return false
		}
		a.mu.Lock()
		ok := a.lastDevice.State == scrcpy.StateConnected && a.selectedSerial == serial
		a.mu.Unlock()
		return ok
	}

	// Stage 1: let initial quick-state and event watchers settle before starting background probes.
	time.Sleep(1200 * time.Millisecond)
	if !stillConnected() {
		return
	}
	a.RefreshInstalledPackagesAsync(force)
	if !heavy {
		return
	}
	a.warmupBackgroundAppsAsync()

	// Stage 2: defer heavier dumpsys/icon/catalog work to avoid saturating a freshly connected wireless link.
	time.Sleep(2500 * time.Millisecond)
	if !stillConnected() {
		return
	}
	go a.SyncAppOrientationLocksAsync()
	a.fetchMissingIconsAsync(nil, false)
	go a.SyncAppCatalogAsync(false)
}

// OpenPhoneFilesDialog opens the Phone Files quick-access dialog and loads recent phone files.
func (a *App) OpenPhoneFilesDialog() {
	a.post(func() {
		a.showPhoneFiles.Set(true)
	})
	a.RefreshPhoneFilesAsync("")
}

// RefreshPhoneFilesAsync fetches recent files for categoryID from the connected device.
func (a *App) RefreshPhoneFilesAsync(categoryID string) {
	a.mu.Lock()
	disable := a.disableDeviceActions
	connected := a.lastDevice.State == scrcpy.StateConnected
	serial := a.selectedSerial
	listHook := a.listPhoneFilesHook
	a.mu.Unlock()

	if strings.TrimSpace(categoryID) != "" {
		cat := scrcpy.PhoneCategoryByID(categoryID)
		a.post(func() { a.phoneFileCategory.Set(cat.ID) })
		categoryID = cat.ID
	} else {
		categoryID = a.phoneFileCategory.Peek()
	}
	cat := scrcpy.PhoneCategoryByID(categoryID)

	if !connected && listHook == nil {
		a.post(func() {
			a.phoneFiles.Set(nil)
			a.loadingPhoneFiles.Set(false)
		})
		return
	}
	if disable && listHook == nil {
		a.post(func() { a.loadingPhoneFiles.Set(false) })
		return
	}
	if !a.fetchingFiles.CompareAndSwap(false, true) {
		return
	}
	a.post(func() { a.loadingPhoneFiles.Set(true) })

	go func() {
		defer func() {
			a.fetchingFiles.Store(false)
			a.post(func() { a.loadingPhoneFiles.Set(false) })
		}()
		ctx, cancel := context.WithTimeout(context.Background(), 7*time.Second)
		defer cancel()

		var (
			items []scrcpy.PhoneFileItem
			err   error
		)
		if listHook != nil {
			items, err = listHook(ctx, serial, cat.Dirs)
		} else {
			items, err = scrcpy.ListPhoneFiles(ctx, a.paths, serial, cat.Dirs, 120)
		}
		if err != nil {
			a.setFooter("error", err.Error())
			return
		}
		a.post(func() {
			a.phoneFiles.Set(items)
		})
	}()
}

func (a *App) resolveDownloadsDir() (string, error) {
	a.mu.Lock()
	override := strings.TrimSpace(a.downloadDirOverride)
	a.mu.Unlock()
	if override != "" {
		if err := os.MkdirAll(override, 0o755); err != nil {
			return "", err
		}
		return override, nil
	}
	home, err := os.UserHomeDir()
	if err != nil || strings.TrimSpace(home) == "" {
		return "", errors.New("无法定位本地下载目录。")
	}
	dir := filepath.Join(home, "Downloads")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	return dir, nil
}

func resolveUniqueDestPath(dir, fileName string) string {
	base := strings.TrimSpace(filepath.Base(fileName))
	if base == "" || base == "." || base == string(filepath.Separator) {
		base = "phone-file"
	}
	candidate := filepath.Join(dir, base)
	if _, err := os.Stat(candidate); errors.Is(err, os.ErrNotExist) {
		return candidate
	}
	ext := filepath.Ext(base)
	stem := strings.TrimSuffix(base, ext)
	for i := 1; i <= 999; i++ {
		next := filepath.Join(dir, fmt.Sprintf("%s (%d)%s", stem, i, ext))
		if _, err := os.Stat(next); errors.Is(err, os.ErrNotExist) {
			return next
		}
	}
	return filepath.Join(dir, fmt.Sprintf("%s_%d%s", stem, time.Now().Unix(), ext))
}

// CopyPhoneImageToClipboardAsync pulls a phone image file to a temporary file, converts it to PNG, and copies to clipboard.
func (a *App) CopyPhoneImageToClipboardAsync(item scrcpy.PhoneFileItem) {
	if !item.IsImage {
		a.PullAndSavePhoneFileAsync(item, true)
		return
	}
	a.mu.Lock()
	connected := a.lastDevice.State == scrcpy.StateConnected
	serial := a.selectedSerial
	disable := a.disableDeviceActions
	pullHook := a.pullPhoneFileHook
	clipHook := a.clipboardWriteImageHook
	a.mu.Unlock()

	if !connected && pullHook == nil {
		a.setFooter("error", "请先连接手机后再复制图片")
		return
	}
	if disable && pullHook == nil {
		a.setFooter("success", "已复制图片到剪贴板："+item.Name)
		return
	}

	a.setFooter("info", "正在读取图片："+item.Name+"...")
	go func() {
		tmpFile, err := os.CreateTemp("", "scrcpy-clip-*"+filepath.Ext(item.Name))
		if err != nil {
			a.setFooter("error", "创建临时文件失败")
			return
		}
		tmpPath := tmpFile.Name()
		_ = tmpFile.Close()
		defer os.Remove(tmpPath)

		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if pullHook != nil {
			err = pullHook(ctx, serial, item.Path, tmpPath)
		} else {
			err = scrcpy.PullPhoneFile(ctx, a.paths, serial, item.Path, tmpPath)
		}
		if err != nil {
			a.setFooter("error", err.Error())
			return
		}
		raw, err := os.ReadFile(tmpPath)
		if err != nil {
			a.setFooter("error", "读取拉取的图片失败")
			return
		}
		pngBytes, err := scrcpy.ConvertImageBytesToPNG(raw)
		if err != nil {
			a.setFooter("error", err.Error())
			return
		}
		if clipErr := a.writePNGToClipboard(pngBytes, clipHook); clipErr != nil {
			a.setFooter("error", clipErr.Error())
			return
		}
		a.setFooter("success", "已复制图片到剪贴板："+item.Name)
	}()
}

// PullAndSavePhoneFileAsync pulls a file from the phone to the user's Downloads folder and optionally opens or reveals it.
func (a *App) PullAndSavePhoneFileAsync(item scrcpy.PhoneFileItem, openAfter bool) {
	a.mu.Lock()
	connected := a.lastDevice.State == scrcpy.StateConnected
	serial := a.selectedSerial
	disable := a.disableDeviceActions
	pullHook := a.pullPhoneFileHook
	a.mu.Unlock()

	if !connected && pullHook == nil {
		a.setFooter("error", "请先连接手机后再拉取文件")
		return
	}
	if disable && pullHook == nil {
		if openAfter {
			a.setFooter("success", "已拉取并打开："+item.Name)
		} else {
			a.setFooter("success", "已保存到下载目录："+item.Name)
		}
		return
	}

	dir, err := a.resolveDownloadsDir()
	if err != nil {
		a.setFooter("error", err.Error())
		return
	}
	dest := resolveUniqueDestPath(dir, item.Name)
	a.setFooter("info", "正在拉取："+item.Name+"...")

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 35*time.Second)
		defer cancel()
		var pullErr error
		if pullHook != nil {
			pullErr = pullHook(ctx, serial, item.Path, dest)
		} else {
			pullErr = scrcpy.PullPhoneFile(ctx, a.paths, serial, item.Path, dest)
		}
		if pullErr != nil {
			a.setFooter("error", pullErr.Error())
			return
		}
		if !disable && mygo.App.IsReady() {
			if openAfter {
				_ = mygo.Shell.OpenPath(dest)
			} else {
				mygo.Shell.ShowItemInFolder(dest)
			}
		}
		if openAfter {
			a.setFooter("success", "已拉取并打开："+item.Name)
		} else {
			a.setFooter("success", "已保存到下载目录："+filepath.Base(dest))
		}
	}()
}

// PickAndPushFilesToPhoneAsync opens a multi-file picker and pushes selected local files to remoteDir.
func (a *App) PickAndPushFilesToPhoneAsync(remoteDir string) {
	a.mu.Lock()
	connected := a.lastDevice.State == scrcpy.StateConnected
	win := a.win
	a.mu.Unlock()
	if !connected {
		a.setFooter("error", "请先连接手机后再发送文件")
		return
	}
	go func() {
		selected, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent:   win,
			Title:    "选择要发送到手机的文件",
			Multiple: true,
		})
		if err != nil || len(selected) == 0 {
			return
		}
		a.PushFilesToPhoneAsync(selected, remoteDir)
	}()
}

// PushFilesToPhoneAsync pushes local regular files into remoteDir on the connected phone via `adb push`.
func (a *App) PushFilesToPhoneAsync(files []string, remoteDir string) {
	a.mu.Lock()
	connected := a.lastDevice.State == scrcpy.StateConnected
	serial := a.selectedSerial
	disable := a.disableDeviceActions
	pushHook := a.pushPhoneFileHook
	a.mu.Unlock()

	cleanDir := strings.TrimRight(strings.TrimSpace(remoteDir), "/")
	if cleanDir == "" {
		cleanDir = "/sdcard/Download"
	}

	var regularFiles []string
	for _, f := range files {
		if info, err := os.Stat(f); err == nil && !info.IsDir() {
			regularFiles = append(regularFiles, f)
		}
	}
	if len(regularFiles) == 0 {
		if len(files) > 0 {
			a.setFooter("error", "请拖入文件而非文件夹")
		}
		return
	}
	if !connected && pushHook == nil {
		a.setFooter("error", "请先连接手机后再发送文件")
		return
	}
	if disable && pushHook == nil {
		if len(regularFiles) == 1 {
			a.setFooter("success", fmt.Sprintf("已发送到手机 %s：%s", cleanDir, filepath.Base(regularFiles[0])))
		} else {
			a.setFooter("success", fmt.Sprintf("已发送 %d 个文件到手机 %s", len(regularFiles), cleanDir))
		}
		return
	}

	a.post(func() { a.pushingFiles.Set(true) })
	a.setFooter("info", fmt.Sprintf("正在发送 %d 个文件到 %s...", len(regularFiles), cleanDir))

	go func() {
		defer a.post(func() { a.pushingFiles.Set(false) })
		sentCount := 0
		var lastName string
		var lastErr error
		for _, localPath := range regularFiles {
			ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
			var err error
			if pushHook != nil {
				_, err = pushHook(ctx, serial, localPath, cleanDir)
			} else {
				_, err = scrcpy.PushFileToPhone(ctx, a.paths, serial, localPath, cleanDir)
			}
			cancel()
			if err != nil {
				lastErr = err
				continue
			}
			sentCount++
			lastName = filepath.Base(localPath)
		}
		if sentCount == 0 && lastErr != nil {
			a.setFooter("error", lastErr.Error())
			return
		}
		if sentCount == 1 {
			a.setFooter("success", fmt.Sprintf("已发送到手机 %s：%s", cleanDir, lastName))
		} else {
			a.setFooter("success", fmt.Sprintf("已发送 %d 个文件到手机 %s", sentCount, cleanDir))
		}
		if a.showPhoneFiles.Peek() {
			a.RefreshPhoneFilesAsync("")
		}
	}()
}

// LaunchApp launches app at index in a new scrcpy virtual display window (or focuses it if already running).
func (a *App) LaunchApp(index int, forceNoAudio bool) {
	a.LaunchAppWithOptions(index, forceNoAudio, false)
}

// LaunchAppWithOptions launches app at index with optional audio and screen-off overrides.
func (a *App) LaunchAppWithOptions(index int, forceNoAudio, forceTurnScreenOff bool) {
	a.mu.Lock()
	if index < 0 || index >= len(a.cfg.Apps) {
		a.mu.Unlock()
		return
	}
	appEntry := a.cfg.Apps[index]
	serial := a.selectedSerial
	var existing *RunningSession
	if !forceNoAudio && !forceTurnScreenOff {
		if sess, ok := a.findRunningSessionLocked(serial, appEntry.Package); ok {
			existing = &sess
		}
	}
	uninstalled := a.isPackageUninstalledLocked(appEntry.Package)
	hook := a.queryInstalledPackagesHook
	disableCheck := a.disableDeviceActions && hook == nil
	a.mu.Unlock()

	if existing != nil && a.FocusSession(existing.ID) {
		return
	}
	if uninstalled {
		label := strings.TrimSpace(appEntry.Name)
		if label == "" {
			label = appEntry.Package
		}
		if disableCheck || strings.TrimSpace(serial) == "" {
			a.setFooter("error", "「"+label+"」未在当前手机安装，可移除卡片或重新检测")
			return
		}
		targetPkg := strings.TrimSpace(appEntry.Package)
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			var (
				pkgs map[string]struct{}
				err  error
			)
			if hook != nil {
				pkgs, err = hook(ctx, serial)
			} else {
				pkgs, err = scrcpy.QueryInstalledPackages(ctx, a.paths, serial)
			}
			if err != nil || len(pkgs) == 0 {
				a.setFooter("error", "「"+label+"」未在当前手机安装，请确认手机连接后重试")
				return
			}
			a.applyInstalledPackages(serial, pkgs)
			if _, ok := pkgs[strings.ToLower(targetPkg)]; ok {
				a.mu.Lock()
				launchIdx := -1
				if index >= 0 && index < len(a.cfg.Apps) && strings.EqualFold(strings.TrimSpace(a.cfg.Apps[index].Package), targetPkg) {
					launchIdx = index
				} else {
					for i, e := range a.cfg.Apps {
						if strings.EqualFold(strings.TrimSpace(e.Package), targetPkg) {
							launchIdx = i
							break
						}
					}
				}
				a.mu.Unlock()
				if launchIdx >= 0 {
					a.LaunchAppFresh(launchIdx, forceNoAudio, forceTurnScreenOff, false)
				}
				return
			}
			a.setFooter("error", "「"+label+"」未在当前手机安装，可点击顶部「移除未安装」或右键移除")
		}()
		return
	}
	a.LaunchAppFresh(index, forceNoAudio, forceTurnScreenOff, false)
}

// LaunchAppFresh launches a fresh scrcpy virtual display window for app at index without reusing an existing window.
func (a *App) LaunchAppFresh(index int, forceNoAudio, forceTurnScreenOff, forceColdStart bool) {
	wantsAudio := !forceNoAudio
	a.mu.Lock()
	if index < 0 || index >= len(a.cfg.Apps) {
		a.mu.Unlock()
		return
	}
	appEntry := a.cfg.Apps[index]
	defaults := a.cfg.Defaults
	serial := a.selectedSerial
	disableLaunch := a.disableNativeLaunch
	if appEntry.NoAudio {
		wantsAudio = false
	}
	grantAudio := wantsAudio && !a.hasActiveAudioOwnerLocked(serial)
	a.mu.Unlock()

	disableFlexForCompat := a.shouldDisableFlexForPortraitCompat(defaults, appEntry)
	launchOpts := scrcpy.LaunchOptions{
		ForceNoAudio:       !grantAudio,
		ForceTurnScreenOff: forceTurnScreenOff,
		ForceColdStart:     forceColdStart,
		DisableFlexDisplay: disableFlexForCompat,
		Serial:             serial,
	}
	args := scrcpy.BuildAppArgsWithOptions(defaults, appEntry, launchOpts)
	label := strings.TrimSpace(appEntry.Name)
	if label == "" {
		label = appEntry.Package
	}
	stopOnClose := config.ResolveStopOnClose(defaults, appEntry)
	coldStart := scrcpy.ShouldColdStart(defaults, appEntry, launchOpts)
	winOpts := scrcpy.BuildAppWindowOptions(defaults, appEntry)
	if !disableLaunch {
		winOpts.IconDir = scrcpy.PrepareAppWindowIconDir(a.paths, appEntry, label)
	}
	_, _ = a.launchManagedWithMeta(args, label, appEntry.Package, serial, stopOnClose, false, grantAudio, wantsAudio, winOpts, managedLaunchMeta{
		ColdStart: coldStart,
	})
	if disableFlexForCompat {
		a.setFooter("info", "已启动 "+label+"（锁竖屏应用，已关闭实时缩放防闪烁）")
	}
}

// LaunchMainDisplay mirrors the phone's primary display.
func (a *App) LaunchMainDisplay() {
	a.LaunchMainDisplayWithOptions(false)
}

// LaunchMainDisplayWithOptions mirrors the phone's primary display with optional screen-off override.
func (a *App) LaunchMainDisplayWithOptions(forceTurnScreenOff bool) {
	wantsAudio := true
	a.mu.Lock()
	defaults := a.cfg.Defaults
	serial := a.selectedSerial
	disableLaunch := a.disableNativeLaunch
	grantAudio := !a.hasActiveAudioOwnerLocked(serial)
	a.mu.Unlock()

	args := scrcpy.BuildMirrorArgsWithOptions(defaults, scrcpy.LaunchOptions{
		ForceNoAudio:       !grantAudio,
		ForceTurnScreenOff: forceTurnScreenOff,
		Serial:             serial,
	})
	winOpts := scrcpy.BuildMirrorWindowOptions(defaults)
	if !disableLaunch {
		winOpts.IconDir = scrcpy.PrepareMirrorWindowIconDir(a.paths)
	}
	a.launchManaged(args, "手机主屏", "", serial, false, true, grantAudio, wantsAudio, winOpts)
}

// LaunchNotifications opens the main display mirror and expands the Android notification shade.
func (a *App) LaunchNotifications() {
	a.launchMainAndExpand("已打开主屏并展开通知栏", scrcpy.ExpandNotifications)
}

// LaunchQuickSettings opens the main display mirror and expands the Android quick settings shade.
func (a *App) LaunchQuickSettings() {
	a.launchMainAndExpand("已打开主屏并展开快捷设置", scrcpy.ExpandQuickSettings)
}

func (a *App) launchMainAndExpand(footerMsg string, expand func(context.Context, *paths.Paths, string) error) {
	a.LaunchMainDisplayWithOptions(false)
	a.setFooter("info", footerMsg)

	a.mu.Lock()
	serial := a.selectedSerial
	disable := a.disableDeviceActions
	a.mu.Unlock()
	if disable {
		return
	}

	go func() {
		time.Sleep(650 * time.Millisecond)
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		defer cancel()
		if err := expand(ctx, a.paths, serial); err != nil {
			a.setFooter("info", "已打开主屏（若手机已锁屏请先解锁）")
		}
	}()
}

func (a *App) toggleQuickBoolSetting(
	read func(scrcpy.DeviceQuickState) bool,
	write func(*scrcpy.DeviceQuickState, bool),
	onMsg, onKind, offMsg, offKind, failMsg string,
	remote func(context.Context, *paths.Paths, string, bool) error,
) {
	a.mu.Lock()
	serial := a.selectedSerial
	disable := a.disableDeviceActions
	prev := a.lastQuickState
	a.mu.Unlock()

	next := !read(prev)
	updated := prev
	write(&updated, next)

	msg, kind := offMsg, offKind
	if next {
		msg, kind = onMsg, onKind
	}

	if disable {
		a.applyQuickState(updated)
		a.setFooter(kind, msg)
		return
	}

	a.applyQuickState(updated)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := remote(ctx, a.paths, serial, next); err != nil {
			a.applyQuickState(prev)
			a.setFooter("error", failMsg)
			return
		}
		a.setFooter(kind, msg)
	}()
}

// ToggleDNDAsync toggles Do Not Disturb mode on the active Android device.
func (a *App) ToggleDNDAsync() {
	a.toggleQuickBoolSetting(
		func(st scrcpy.DeviceQuickState) bool { return st.DNDEnabled },
		func(st *scrcpy.DeviceQuickState, v bool) { st.DNDEnabled = v },
		"已开启手机勿扰模式", "success",
		"已关闭手机勿扰模式", "info",
		"切换勿扰模式失败",
		scrcpy.SetDNDEnabled,
	)
}

// ToggleBluetoothAsync toggles Bluetooth on the active Android device without mirroring the main screen.
func (a *App) ToggleBluetoothAsync() {
	a.toggleQuickBoolSetting(
		func(st scrcpy.DeviceQuickState) bool { return st.BluetoothEnabled },
		func(st *scrcpy.DeviceQuickState, v bool) { st.BluetoothEnabled = v },
		"已开启手机蓝牙", "success",
		"已关闭手机蓝牙", "info",
		"切换蓝牙失败",
		scrcpy.SetBluetoothEnabled,
	)
}

// TogglePowerSaverAsync toggles Battery Saver mode on the active Android device.
func (a *App) TogglePowerSaverAsync() {
	a.toggleQuickBoolSetting(
		func(st scrcpy.DeviceQuickState) bool { return st.PowerSaverEnabled },
		func(st *scrcpy.DeviceQuickState, v bool) { st.PowerSaverEnabled = v },
		"已开启省电模式", "success",
		"已关闭省电模式", "info",
		"切换省电模式失败",
		scrcpy.SetPowerSaverEnabled,
	)
}

// ToggleAutoRotateAsync toggles accelerometer screen auto-rotation on the active Android device.
func (a *App) ToggleAutoRotateAsync() {
	a.toggleQuickBoolSetting(
		func(st scrcpy.DeviceQuickState) bool { return st.AutoRotateEnabled },
		func(st *scrcpy.DeviceQuickState, v bool) { st.AutoRotateEnabled = v },
		"已开启自动旋转", "success",
		"已锁定屏幕方向", "info",
		"切换自动旋转失败",
		scrcpy.SetAutoRotateEnabled,
	)
}

// LaunchNotificationApp focuses an existing window or opens the notification's app in a virtual display,
// falling back to main-screen notifications for system items.
func (a *App) LaunchNotificationApp(n scrcpy.DeviceNotification) {
	pkg := strings.TrimSpace(n.Package)
	if n.IsSystem || !scrcpy.IsValidPackageName(pkg) {
		a.LaunchNotifications()
		return
	}
	a.LaunchPackageApp(pkg, n.ChannelName)
}

// LaunchPackageApp focuses an existing window or opens pkg in an adapted virtual display.
func (a *App) LaunchPackageApp(pkg, fallbackLabel string) {
	cleanPkg := strings.TrimSpace(pkg)
	if !scrcpy.IsValidPackageName(cleanPkg) {
		return
	}

	a.mu.Lock()
	matchedIdx := -1
	for i, entry := range a.cfg.Apps {
		if strings.EqualFold(strings.TrimSpace(entry.Package), cleanPkg) {
			matchedIdx = i
			break
		}
	}
	defaults := a.cfg.Defaults
	serial := a.selectedSerial
	catalogLabel := a.resolveCatalogAppNameLocked(cleanPkg, fallbackLabel)
	var existing *RunningSession
	if sess, ok := a.findRunningSessionLocked(serial, cleanPkg); ok {
		existing = &sess
	}
	a.mu.Unlock()

	if existing != nil && a.FocusSession(existing.ID) {
		return
	}

	if matchedIdx >= 0 {
		a.LaunchAppFresh(matchedIdx, false, false, false)
		return
	}

	label := strings.TrimSpace(catalogLabel)
	if label == "" {
		label = cleanPkg
	}
	entry := config.AppEntry{
		Name:    label,
		Package: cleanPkg,
	}
	wantsAudio := true
	a.mu.Lock()
	disableLaunch := a.disableNativeLaunch
	grantAudio := !a.hasActiveAudioOwnerLocked(serial)
	a.mu.Unlock()

	disableFlexForCompat := a.shouldDisableFlexForPortraitCompat(defaults, entry)
	launchOpts := scrcpy.LaunchOptions{
		ForceNoAudio:       !grantAudio,
		DisableFlexDisplay: disableFlexForCompat,
		Serial:             serial,
	}
	args := scrcpy.BuildAppArgsWithOptions(defaults, entry, launchOpts)
	stopOnClose := config.ResolveStopOnClose(defaults, entry)
	coldStart := scrcpy.ShouldColdStart(defaults, entry, launchOpts)
	winOpts := scrcpy.BuildAppWindowOptions(defaults, entry)
	if !disableLaunch {
		winOpts.IconDir = scrcpy.PrepareAppWindowIconDir(a.paths, entry, label)
	}
	_, _ = a.launchManagedWithMeta(args, label, cleanPkg, serial, stopOnClose, false, grantAudio, wantsAudio, winOpts, managedLaunchMeta{
		ColdStart: coldStart,
	})
	if disableFlexForCompat {
		a.setFooter("info", "已启动 "+label+"（锁竖屏应用，已关闭实时缩放防闪烁）")
	}
}

func formatRelativeTime(whenMs int64, now time.Time) string {
	if whenMs <= 0 {
		return ""
	}
	d := now.Sub(time.UnixMilli(whenMs))
	if d < 0 || d < time.Minute {
		return "刚刚"
	}
	if d < time.Hour {
		return fmt.Sprintf("%d分钟前", int(d.Minutes()))
	}
	if d < 24*time.Hour {
		return fmt.Sprintf("%d小时前", int(d.Hours()))
	}
	return time.UnixMilli(whenMs).Format("01-02 15:04")
}

func fallbackAppName(pkg, channelName string) string {
	parts := strings.Split(strings.TrimSpace(pkg), ".")
	for i := len(parts) - 1; i >= 0; i-- {
		seg := strings.TrimSpace(parts[i])
		lower := strings.ToLower(seg)
		if seg == "" || lower == "android" || lower == "app" || lower == "mobile" || lower == "client" {
			continue
		}
		return strings.ToUpper(seg[:1]) + seg[1:]
	}
	if cleanChan := strings.TrimSpace(channelName); cleanChan != "" {
		return cleanChan
	}
	return pkg
}

func (a *App) runDeviceQuickAction(successKind, successMsg, failMsg string, fn func(context.Context, *paths.Paths, string) error) {
	a.mu.Lock()
	serial := a.selectedSerial
	disable := a.disableDeviceActions
	a.mu.Unlock()

	if disable {
		a.setFooter(successKind, successMsg)
		return
	}

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := fn(ctx, a.paths, serial); err != nil {
			a.setFooter("error", failMsg)
			return
		}
		a.setFooter(successKind, successMsg)
	}()
}

// SleepDeviceAsync stops keep-unlocked (if active) and puts the active device to sleep via KEYCODE_SLEEP.
func (a *App) SleepDeviceAsync() {
	a.mu.Lock()
	quitting := a.quitting.Load()
	connected := a.lastDevice.State == scrcpy.StateConnected
	serial := a.selectedSerial
	disable := a.disableDeviceActions
	if quitting || !connected {
		a.mu.Unlock()
		a.setFooter("info", "请先连接手机")
		return
	}
	prevScreenKnown := a.lastQuickState.PhysicalScreenKnown
	prevScreenOff := a.lastQuickState.PhysicalScreenOff
	prevLockKnown := a.lastQuickState.DeviceLockedKnown
	prevLocked := a.lastQuickState.DeviceLocked
	cancel := a.stopKeepUnlockedLocked()
	a.lastQuickState.PhysicalScreenKnown = true
	a.lastQuickState.PhysicalScreenOff = true
	a.lastQuickState.DeviceLockedKnown = true
	a.lastQuickState.DeviceLocked = true
	st := a.lastQuickState
	a.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	a.post(func() {
		a.quickState.Set(st)
		a.keepUnlockedActive.Set(false)
		a.keepUnlockedRemainMin.Set(0)
		a.physicalScreenOff.Set(true)
		a.deviceLocked.Set(true)
	})
	if disable {
		a.setFooter("info", "已发送锁屏休眠指令")
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := scrcpy.SleepDevice(ctx, a.paths, serial); err != nil {
			a.mu.Lock()
			if a.selectedSerial == serial {
				a.lastQuickState.PhysicalScreenKnown = prevScreenKnown
				a.lastQuickState.PhysicalScreenOff = prevScreenOff
				a.lastQuickState.DeviceLockedKnown = prevLockKnown
				a.lastQuickState.DeviceLocked = prevLocked
			}
			curSt := a.lastQuickState
			a.mu.Unlock()
			a.post(func() {
				a.quickState.Set(curSt)
				a.physicalScreenOff.Set(prevScreenOff)
				a.deviceLocked.Set(prevLocked)
			})
			a.setFooter("error", "发送锁屏休眠失败")
			a.RefreshPowerLockStateAsync()
			return
		}
		a.setFooter("info", "已发送锁屏休眠指令")
	}()
}

// TogglePhysicalScreenOffAsync immediately turns the phone's physical screen off or back on without locking.
func (a *App) TogglePhysicalScreenOffAsync() {
	a.mu.Lock()
	quitting := a.quitting.Load()
	connected := a.lastDevice.State == scrcpy.StateConnected
	serial := a.activeKeepUnlockedSerialLocked()
	hook := a.setPhysicalDisplayPowerHook
	lockHook := a.queryDeviceLockHook
	disable := a.disableDeviceActions
	lockedCached := a.lastQuickState.DeviceLockedKnown && a.lastQuickState.DeviceLocked
	a.mu.Unlock()

	if quitting || !connected {
		a.setFooter("info", "请先连接手机")
		return
	}
	if a.deviceLocked.Peek() || lockedCached {
		a.setFooter("info", scrcpy.ErrDeviceLocked.Error())
		return
	}
	if !a.physicalScreenBusy.CompareAndSwap(false, true) {
		return
	}

	wantOff := !a.physicalScreenOff.Peek()
	a.mu.Lock()
	a.lastQuickState.PhysicalScreenKnown = true
	a.lastQuickState.PhysicalScreenOff = wantOff
	a.mu.Unlock()

	if hook == nil && disable {
		if lockHook != nil {
			if locked, known := lockHook(context.Background(), serial); known && locked {
				a.mu.Lock()
				a.lastQuickState.PhysicalScreenKnown = true
				a.lastQuickState.PhysicalScreenOff = !wantOff
				a.mu.Unlock()
				a.physicalScreenBusy.Store(false)
				a.applyDeviceLockState(true, true, false)
				a.post(func() {
					a.physicalScreenOff.Set(!wantOff)
					a.physicalScreenPending.Set(false)
				})
				a.setFooter("info", scrcpy.ErrDeviceLocked.Error())
				return
			}
		}
		a.physicalScreenBusy.Store(false)
		a.post(func() {
			a.physicalScreenOff.Set(wantOff)
			a.physicalScreenPending.Set(false)
		})
		if wantOff {
			if a.keepUnlockedActive.Peek() {
				a.setFooter("info", "已熄灭手机屏幕")
			} else {
				a.setFooter("info", "已熄灭手机屏幕（未开防锁屏，将按系统超时锁屏）")
			}
		} else {
			a.setFooter("info", "已点亮手机屏幕")
		}
		return
	}

	a.post(func() {
		a.physicalScreenOff.Set(wantOff)
		a.physicalScreenPending.Set(true)
	})

	go func() {
		defer a.physicalScreenBusy.Store(false)
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		var err error
		if lockHook != nil {
			if locked, known := lockHook(ctx, serial); known && locked {
				err = scrcpy.ErrDeviceLocked
			}
		}
		if err == nil {
			if hook != nil {
				err = hook(ctx, serial, wantOff)
			} else {
				err = scrcpy.SetPhysicalDisplayPower(ctx, a.paths, serial, wantOff)
			}
		}
		if err != nil {
			a.mu.Lock()
			a.lastQuickState.PhysicalScreenKnown = true
			a.lastQuickState.PhysicalScreenOff = !wantOff
			a.mu.Unlock()
			a.post(func() {
				a.physicalScreenOff.Set(!wantOff)
				a.physicalScreenPending.Set(false)
			})
			if errors.Is(err, scrcpy.ErrDeviceLocked) {
				a.applyDeviceLockState(true, true, false)
				a.setFooter("info", scrcpy.ErrDeviceLocked.Error())
				return
			}
			a.setFooter("error", err.Error())
			return
		}
		a.post(func() {
			a.physicalScreenPending.Set(false)
		})
		if wantOff {
			if a.keepUnlockedActive.Peek() {
				a.setFooter("info", "已熄灭手机屏幕")
			} else {
				a.setFooter("info", "已熄灭手机屏幕（未开防锁屏，将按系统超时锁屏）")
			}
		} else {
			a.setFooter("info", "已点亮手机屏幕")
		}
	}()
}

func (a *App) activeKeepUnlockedSerialLocked() string {
	if target, hasTarget := a.pickActiveSessionTargetLocked(); hasTarget && strings.TrimSpace(target.Serial) != "" {
		return target.Serial
	}
	for i := len(a.sessions) - 1; i >= 0; i-- {
		if s := strings.TrimSpace(a.sessions[i].Serial); s != "" {
			return s
		}
	}
	return a.selectedSerial
}

func (a *App) stopKeepUnlockedLocked() context.CancelFunc {
	cancel := a.keepUnlockedCancel
	a.keepUnlockedCancel = nil
	a.keepUnlockedSeq++
	a.keepUnlockedSerial = ""
	a.keepUnlockedUntil = time.Time{}
	a.keepUnlockedMins = 0
	return cancel
}

// StopKeepUnlocked stops any active screen-bright WakeLock session and restores normal auto-lock behavior.
func (a *App) StopKeepUnlocked(notify bool) {
	a.mu.Lock()
	hadActive := a.keepUnlockedCancel != nil
	cancel := a.stopKeepUnlockedLocked()
	a.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	a.post(func() {
		a.keepUnlockedActive.Set(false)
		a.keepUnlockedRemainMin.Set(0)
	})
	if notify && hadActive {
		a.setFooter("info", "已关闭防锁屏")
	}
}

func (a *App) startKeepUnlockedLocked(serial string, minutes int, notifyMsg string) {
	if prev := a.stopKeepUnlockedLocked(); prev != nil {
		prev()
	}
	mins := minutes
	if mins <= 0 || mins > scrcpy.DefaultKeepUnlockedMinutes {
		mins = scrcpy.DefaultKeepUnlockedMinutes
	}
	dur := time.Duration(mins) * time.Minute
	ctx, cancel := context.WithCancel(context.Background())
	a.keepUnlockedSeq++
	seq := a.keepUnlockedSeq
	until := time.Now().Add(dur)
	a.keepUnlockedCancel = cancel
	a.keepUnlockedSerial = serial
	a.keepUnlockedUntil = until
	a.keepUnlockedMins = mins

	hook := a.keepUnlockedHook
	lockHook := a.queryDeviceLockHook
	disableDev := a.disableDeviceActions
	pathsRef := a.paths

	onAcquired := func() {
		a.mu.Lock()
		stillCur := a.keepUnlockedSeq == seq && ctx.Err() == nil
		a.mu.Unlock()
		if !stillCur {
			return
		}
		a.post(func() {
			a.mu.Lock()
			ok := a.keepUnlockedSeq == seq && ctx.Err() == nil
			a.mu.Unlock()
			if !ok {
				return
			}
			a.keepUnlockedActive.Set(true)
			a.keepUnlockedRemainMin.Set(mins)
		})
		if notifyMsg != "" {
			a.setFooter("info", notifyMsg)
		}
	}

	go func() {
		defer cancel()

		tickDone := make(chan struct{})
		go func() {
			t := time.NewTicker(30 * time.Second)
			defer t.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-tickDone:
					return
				case <-t.C:
					rem := scrcpy.ComputeKeepUnlockedRemainingMinutes(until, time.Now())
					a.post(func() {
						a.mu.Lock()
						stillCur := a.keepUnlockedSeq == seq && ctx.Err() == nil
						a.mu.Unlock()
						if stillCur {
							a.keepUnlockedRemainMin.Set(rem)
						}
					})
				}
			}
		}()

		var (
			endedByLock bool
			err         error
		)
		if lockHook != nil {
			if locked, known := lockHook(ctx, serial); known && locked {
				err = scrcpy.ErrDeviceLocked
			}
		}
		if err == nil {
			switch {
			case hook != nil:
				endedByLock, err = hook(ctx, serial, dur, onAcquired)
			case disableDev:
				onAcquired()
				timer := time.NewTimer(dur)
				select {
				case <-ctx.Done():
				case <-timer.C:
				}
				timer.Stop()
			default:
				endedByLock, err = scrcpy.RunKeepUnlocked(ctx, pathsRef, serial, dur, onAcquired)
			}
		}
		close(tickDone)

		wasCanceled := ctx.Err() != nil
		lockedErr := !wasCanceled && errors.Is(err, scrcpy.ErrDeviceLocked)
		a.mu.Lock()
		stillCur := a.keepUnlockedSeq == seq
		if stillCur {
			a.keepUnlockedCancel = nil
			a.keepUnlockedSerial = ""
			a.keepUnlockedUntil = time.Time{}
			a.keepUnlockedMins = 0
			if !wasCanceled && err == nil && endedByLock {
				a.lastQuickState.PhysicalScreenKnown = true
				a.lastQuickState.PhysicalScreenOff = true
				a.lastQuickState.DeviceLockedKnown = true
				a.lastQuickState.DeviceLocked = true
			} else if lockedErr {
				a.lastQuickState.DeviceLockedKnown = true
				a.lastQuickState.DeviceLocked = true
			}
		}
		st := a.lastQuickState
		a.mu.Unlock()

		if !stillCur {
			return
		}
		a.post(func() {
			a.mu.Lock()
			ok := a.keepUnlockedSeq == seq && a.keepUnlockedCancel == nil
			a.mu.Unlock()
			if ok {
				a.quickState.Set(st)
				a.keepUnlockedActive.Set(false)
				a.keepUnlockedRemainMin.Set(0)
				if !wasCanceled && err == nil && endedByLock {
					a.physicalScreenOff.Set(true)
					a.deviceLocked.Set(true)
				} else if lockedErr {
					a.deviceLocked.Set(true)
				}
			}
		})
		if !wasCanceled {
			switch {
			case lockedErr:
				a.setFooter("info", scrcpy.ErrDeviceLocked.Error())
			case err != nil:
				a.setFooter("error", "开启防锁屏失败："+err.Error())
			case endedByLock:
				a.setFooter("info", "手机已锁屏，防锁屏已自动失效")
			default:
				a.setFooter("info", "防锁屏兜底时长已结束，已恢复自动锁屏")
			}
		}
	}()
}

// ToggleKeepUnlockedAsync enables one-shot 3h WakeLock protection (auto-invalidated on lock) or stops it.
func (a *App) ToggleKeepUnlockedAsync() {
	a.mu.Lock()
	active := a.keepUnlockedCancel != nil
	quitting := a.quitting.Load()
	connected := a.lastDevice.State == scrcpy.StateConnected
	lockedCached := a.lastQuickState.DeviceLockedKnown && a.lastQuickState.DeviceLocked
	if active {
		cancel := a.stopKeepUnlockedLocked()
		a.mu.Unlock()
		if cancel != nil {
			cancel()
		}
		a.post(func() {
			a.keepUnlockedActive.Set(false)
			a.keepUnlockedRemainMin.Set(0)
		})
		a.setFooter("info", "已关闭防锁屏")
		return
	}
	if quitting || !connected {
		a.mu.Unlock()
		a.setFooter("info", "请先连接手机")
		return
	}
	if a.deviceLocked.Peek() || lockedCached {
		a.mu.Unlock()
		a.setFooter("info", scrcpy.ErrDeviceLocked.Error())
		return
	}
	serial := a.activeKeepUnlockedSerialLocked()
	msg := "已开启防锁屏（兜底 3 小时，手动锁屏后自动失效）"
	a.startKeepUnlockedLocked(serial, scrcpy.DefaultKeepUnlockedMinutes, msg)
	a.mu.Unlock()
}

// ToggleKeepUnlockedTempAsync delegates to ToggleKeepUnlockedAsync.
func (a *App) ToggleKeepUnlockedTempAsync() {
	a.ToggleKeepUnlockedAsync()
}

func (a *App) syncKeepUnlocked() {
	a.mu.Lock()
	quitting := a.quitting.Load()
	connected := a.lastDevice.State == scrcpy.StateConnected
	if quitting || !connected {
		cancel := a.stopKeepUnlockedLocked()
		a.lastQuickState.DeviceLockedKnown = false
		a.lastQuickState.DeviceLocked = false
		a.lastQuickState.PhysicalScreenKnown = false
		a.lastQuickState.PhysicalScreenOff = false
		a.mu.Unlock()
		if cancel != nil {
			cancel()
		}
		a.post(func() {
			a.keepUnlockedActive.Set(false)
			a.keepUnlockedRemainMin.Set(0)
			a.physicalScreenOff.Set(false)
			a.physicalScreenPending.Set(false)
			a.deviceLocked.Set(false)
		})
		return
	}

	active := a.keepUnlockedCancel != nil
	wantSerial := a.activeKeepUnlockedSerialLocked()
	if active && wantSerial != "" && wantSerial != a.keepUnlockedSerial {
		rem := scrcpy.ComputeKeepUnlockedRemainingMinutes(a.keepUnlockedUntil, time.Now())
		if rem <= 0 {
			rem = scrcpy.DefaultKeepUnlockedMinutes
		}
		a.startKeepUnlockedLocked(wantSerial, rem, "")
	}
	a.mu.Unlock()
}

func sessionDisplayLabel(rs RunningSession) string {
	label := strings.TrimSpace(rs.Label)
	if label == "" {
		label = strings.TrimSpace(rs.Package)
	}
	if label == "" {
		label = "手机主屏"
	}
	return label
}

func (a *App) pickActiveSessionTargetLocked() (RunningSession, bool) {
	eligible := make([]RunningSession, 0, len(a.sessions))
	for _, rs := range a.sessions {
		if rs.mockLive && !a.trackMockSessions {
			continue
		}
		eligible = append(eligible, rs)
	}
	if len(eligible) == 0 {
		return RunningSession{}, false
	}
	if a.lastActiveDockHWND != 0 {
		for _, rs := range eligible {
			if rs.HWND == a.lastActiveDockHWND {
				return rs, true
			}
		}
	}
	if !a.trackMockSessions {
		targets := make([]scrcpy.WindowTarget, len(eligible))
		for i, rs := range eligible {
			targets[i] = scrcpy.WindowTarget{HWND: rs.HWND, PID: rs.PID}
		}
		if idx := scrcpy.PickPreferredWindowTarget(targets); idx >= 0 {
			return eligible[idx], true
		}
	}
	return eligible[len(eligible)-1], true
}

func (a *App) writePNGToClipboard(pngBytes []byte, clipHook func([]byte) error) error {
	if !scrcpy.IsValidPNG(pngBytes) {
		return errors.New("截屏数据无效，请重试")
	}
	if clipHook != nil {
		if err := clipHook(pngBytes); err != nil {
			return errors.New("写入剪贴板失败")
		}
		return nil
	}
	if err := mygo.Clipboard.WriteImage(pngBytes); err != nil {
		return errors.New("写入剪贴板失败")
	}
	return nil
}

// CaptureScreenshotToClipboardAsync captures the preferred running scrcpy window if active,
// falling back to ADB full-screen screencap, and writes the PNG image to the OS clipboard.
func (a *App) CaptureScreenshotToClipboardAsync() {
	a.mu.Lock()
	connected := a.lastDevice.State == scrcpy.StateConnected
	serial := a.selectedSerial
	disable := a.disableDeviceActions
	captureHook := a.screenshotCaptureHook
	winCapHook := a.windowCaptureHook
	clipHook := a.clipboardWriteImageHook
	sessions := append([]RunningSession(nil), a.sessions...)
	a.mu.Unlock()
	if !connected && len(sessions) == 0 {
		a.setFooter("error", "请先连接手机后再截屏")
		return
	}
	if !a.capturingScreenshot.CompareAndSwap(false, true) {
		return
	}
	a.post(func() { a.capturingShotSig.Set(true) })

	if disable && captureHook == nil && winCapHook == nil {
		a.capturingScreenshot.Store(false)
		a.post(func() { a.capturingShotSig.Set(false) })
		if len(sessions) > 0 {
			a.setFooter("success", fmt.Sprintf("已截取「%s」画面并复制到剪贴板", sessionDisplayLabel(sessions[len(sessions)-1])))
		} else {
			a.setFooter("success", "已截屏并复制到剪贴板")
		}
		return
	}

	a.setFooter("info", "正在截取画面...")
	go func() {
		defer func() {
			a.capturingScreenshot.Store(false)
			a.post(func() { a.capturingShotSig.Set(false) })
		}()

		var targetSess *RunningSession
		if len(sessions) > 0 && (winCapHook != nil || !disable) {
			if winCapHook != nil {
				cp := sessions[len(sessions)-1]
				targetSess = &cp
			} else {
				targets := make([]scrcpy.WindowTarget, len(sessions))
				for i, s := range sessions {
					targets[i] = scrcpy.WindowTarget{HWND: s.HWND, PID: s.PID}
				}
				if idx := scrcpy.PickPreferredWindowTarget(targets); idx >= 0 && idx < len(sessions) {
					cp := sessions[idx]
					targetSess = &cp
				}
			}
		}

		if targetSess != nil {
			var (
				pngBytes []byte
				err      error
			)
			if winCapHook != nil {
				pngBytes, err = winCapHook(targetSess.HWND, targetSess.PID)
			} else {
				pngBytes, err = scrcpy.CaptureWindowClientPNG(targetSess.HWND, targetSess.PID)
			}
			if err == nil && scrcpy.IsValidPNG(pngBytes) {
				if clipErr := a.writePNGToClipboard(pngBytes, clipHook); clipErr != nil {
					a.setFooter("error", clipErr.Error())
					return
				}
				a.setFooter("success", fmt.Sprintf("已截取「%s」画面并复制到剪贴板", sessionDisplayLabel(*targetSess)))
				return
			}
		}

		if !connected && captureHook == nil {
			a.setFooter("error", "未找到可截取的活动窗口或已连接的手机")
			return
		}

		ctx, cancel := context.WithTimeout(context.Background(), 9*time.Second)
		defer cancel()

		var (
			pngBytes []byte
			err      error
		)
		if captureHook != nil {
			pngBytes, err = captureHook(ctx, serial)
		} else {
			pngBytes, err = scrcpy.CaptureScreenshotPNG(ctx, a.paths, serial)
		}
		if err != nil {
			a.setFooter("error", err.Error())
			return
		}
		if clipErr := a.writePNGToClipboard(pngBytes, clipHook); clipErr != nil {
			a.setFooter("error", clipErr.Error())
			return
		}
		a.setFooter("success", "已截屏并复制到剪贴板")
	}()
}

// CaptureSessionScreenshotAsync captures the specified running scrcpy window as PNG to the OS clipboard.
func (a *App) CaptureSessionScreenshotAsync(sessionID int64) {
	a.mu.Lock()
	var found *RunningSession
	for _, s := range a.sessions {
		if s.ID == sessionID {
			cp := s
			found = &cp
			break
		}
	}
	disable := a.disableDeviceActions
	winCapHook := a.windowCaptureHook
	clipHook := a.clipboardWriteImageHook
	a.mu.Unlock()

	if found == nil {
		a.setFooter("info", "对应投屏窗口已关闭")
		return
	}
	if !a.capturingScreenshot.CompareAndSwap(false, true) {
		return
	}
	a.post(func() { a.capturingShotSig.Set(true) })

	sessLabel := sessionDisplayLabel(*found)
	if disable && winCapHook == nil {
		a.capturingScreenshot.Store(false)
		a.post(func() { a.capturingShotSig.Set(false) })
		a.setFooter("success", fmt.Sprintf("已截取「%s」画面并复制到剪贴板", sessLabel))
		return
	}

	a.setFooter("info", fmt.Sprintf("正在截取「%s」画面...", sessLabel))
	go func() {
		defer func() {
			a.capturingScreenshot.Store(false)
			a.post(func() { a.capturingShotSig.Set(false) })
		}()
		var (
			pngBytes []byte
			err      error
		)
		if winCapHook != nil {
			pngBytes, err = winCapHook(found.HWND, found.PID)
		} else {
			pngBytes, err = scrcpy.CaptureWindowClientPNG(found.HWND, found.PID)
		}
		if err != nil {
			a.setFooter("error", err.Error())
			return
		}
		if clipErr := a.writePNGToClipboard(pngBytes, clipHook); clipErr != nil {
			a.setFooter("error", clipErr.Error())
			return
		}
		a.setFooter("success", fmt.Sprintf("已截取「%s」画面并复制到剪贴板", sessLabel))
	}()
}

// TileRunningSessions arranges two or more active scrcpy windows horizontally side-by-side.
func (a *App) TileRunningSessions() {
	a.mu.Lock()
	targets := make([]scrcpy.WindowTarget, 0, len(a.sessions))
	hook := a.tileWindowsHook
	for _, s := range a.sessions {
		if s.mockLive && hook == nil {
			continue
		}
		targets = append(targets, scrcpy.WindowTarget{HWND: s.HWND, PID: s.PID})
	}
	count := len(a.sessions)
	disableLaunch := a.disableNativeLaunch
	a.mu.Unlock()

	if count < 2 {
		a.setFooter("info", "至少需要 2 个运行中窗口才能并排")
		return
	}
	if hook != nil {
		if hook(targets) {
			a.setFooter("success", fmt.Sprintf("已并排排列 %d 个窗口", count))
		} else {
			a.setFooter("error", "未找到可并排的活动窗口")
		}
		return
	}
	if disableLaunch {
		a.setFooter("success", fmt.Sprintf("已并排排列 %d 个窗口", count))
		return
	}

	go func() {
		if scrcpy.TileWindowsSideBySide(targets) {
			a.setFooter("success", fmt.Sprintf("已并排排列 %d 个窗口", count))
		} else {
			a.setFooter("error", "未找到可并排的活动窗口")
		}
	}()
}

// ConnectWirelessAsync connects to an IP:port wireless ADB endpoint and refreshes device state.
func (a *App) ConnectWirelessAsync(addr string) {
	clean := strings.TrimSpace(addr)
	if clean == "" {
		return
	}
	a.setFooter("info", "正在连接无线设备 "+clean+"...")

	a.mu.Lock()
	disable := a.disableDeviceActions
	a.mu.Unlock()
	if disable {
		a.setFooter("success", "已连接无线设备："+clean)
		return
	}

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		connectedAddr, err := scrcpy.ConnectWireless(ctx, a.paths, clean)
		if err != nil {
			a.setFooter("error", err.Error())
			return
		}
		a.setFooter("success", "已连接无线设备："+connectedAddr)
		a.RefreshDeviceAsync(true)
	}()
}

// EnableTCPIPAsync switches a USB-connected phone to wireless ADB port 5555 and connects.
func (a *App) EnableTCPIPAsync() {
	a.mu.Lock()
	var usbSerial string
	for _, d := range a.lastDevice.Devices {
		if !d.IsWireless {
			usbSerial = d.Serial
			break
		}
	}
	disable := a.disableDeviceActions
	a.mu.Unlock()

	if disable {
		a.setFooter("success", "已开启无线调试 (5555)")
		return
	}

	a.setFooter("info", "正在开启 USB 转无线 (5555)...")
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		defer cancel()
		addr, err := scrcpy.EnableTCPIP(ctx, a.paths, usbSerial)
		if err != nil {
			a.setFooter("error", err.Error())
			return
		}
		a.setFooter("success", "已连接无线设备："+addr)
		a.RefreshDeviceAsync(true)
	}()
}

func (a *App) syncSessionsOnMain() {
	a.mu.Lock()
	snap := append([]RunningSession(nil), a.sessions...)
	a.mu.Unlock()
	a.post(func() {
		a.runningSessions.Set(snap)
	})
	a.SyncFloatingBarVisibility()
	a.syncKeepUnlocked()
	a.syncCastAudioStateOnMain()
}

func (a *App) findRunningSessionLocked(serial, pkg string) (RunningSession, bool) {
	cleanPkg := strings.TrimSpace(pkg)
	if cleanPkg == "" {
		return RunningSession{}, false
	}
	for _, s := range a.sessions {
		if s.IsMirror || !strings.EqualFold(s.Package, cleanPkg) {
			continue
		}
		if serial == "" || s.Serial == "" || s.Serial == serial {
			return s, true
		}
	}
	return RunningSession{}, false
}

func (a *App) findAuxSessionLocked(serial, auxKey string) (RunningSession, bool) {
	cleanKey := strings.TrimSpace(auxKey)
	if cleanKey == "" {
		return RunningSession{}, false
	}
	for _, s := range a.sessions {
		if s.AuxKey != cleanKey {
			continue
		}
		if serial == "" || s.Serial == "" || s.Serial == serial {
			return s, true
		}
	}
	return RunningSession{}, false
}

func (a *App) setSessionDisplayID(sessID int64, displayID int) {
	if sessID <= 0 || displayID <= 0 {
		return
	}
	a.mu.Lock()
	changed := false
	for i := range a.sessions {
		if a.sessions[i].ID == sessID {
			if a.sessions[i].DisplayID != displayID {
				a.sessions[i].DisplayID = displayID
				changed = true
			}
			break
		}
	}
	a.mu.Unlock()
	if changed {
		a.syncSessionsOnMain()
	}
}

func (a *App) setSessionLabel(sessID int64, label string) {
	clean := strings.TrimSpace(label)
	if sessID <= 0 || clean == "" {
		return
	}
	a.mu.Lock()
	changed := false
	for i := range a.sessions {
		if a.sessions[i].ID == sessID {
			if a.sessions[i].Label != clean {
				a.sessions[i].Label = clean
				changed = true
			}
			break
		}
	}
	a.mu.Unlock()
	if changed {
		a.syncSessionsOnMain()
	}
}

func (a *App) hasOtherRunningPackageLocked(serial, pkg string, excludeID int64) bool {
	cleanPkg := strings.TrimSpace(pkg)
	if cleanPkg == "" {
		return false
	}
	for _, s := range a.sessions {
		if s.ID == excludeID || s.IsMirror || !strings.EqualFold(s.Package, cleanPkg) {
			continue
		}
		if serial == "" || s.Serial == "" || s.Serial == serial {
			return true
		}
	}
	return false
}

func (a *App) isPackageRunningReactive(pkg string) bool {
	cleanPkg := strings.TrimSpace(pkg)
	if cleanPkg == "" {
		return false
	}
	for _, s := range a.runningSessions.Get() {
		if !s.IsMirror && strings.EqualFold(s.Package, cleanPkg) {
			return true
		}
	}
	return false
}

// FocusSession brings the scrcpy window for session id to the foreground.
func (a *App) FocusSession(id int64) bool {
	a.mu.Lock()
	var found *RunningSession
	for i := range a.sessions {
		if a.sessions[i].ID == id {
			cp := a.sessions[i]
			found = &cp
			break
		}
	}
	a.mu.Unlock()
	if found == nil {
		return false
	}
	if found.mockLive {
		a.setFooter("info", "已切换至 "+found.Label)
		return true
	}
	if !scrcpy.FocusWindow(found.HWND, found.PID) {
		return false
	}
	a.setFooter("info", "已切换至 "+found.Label)
	return true
}

// CloseSession closes the scrcpy window for session id and optionally force-stops its Android package.
func (a *App) CloseSession(id int64, forceStopApp bool) {
	a.mu.Lock()
	idx := -1
	for i := range a.sessions {
		if a.sessions[i].ID == id {
			idx = i
			if forceStopApp && !a.sessions[i].IsMirror && a.sessions[i].Package != "" {
				a.sessions[i].StopOnClose = true
			}
			break
		}
	}
	if idx < 0 {
		a.mu.Unlock()
		return
	}
	sess := a.sessions[idx]
	if sess.mockLive {
		a.sessions = slices.Delete(a.sessions, idx, idx+1)
		delete(a.permHintNotifiedSessions, sess.ID)
		otherRunning := a.hasOtherRunningPackageLocked(sess.Serial, sess.Package, 0)
		a.mu.Unlock()
		a.syncSessionsOnMain()
		if !sess.IsMirror && sess.Package != "" && !otherRunning {
			a.clearActivityBlockedHintForPackage(sess.Package)
		}
		a.reconcileAudioRelayForSerial(sess.Serial)
		if sess.StopOnClose && !sess.IsMirror && sess.Package != "" && !otherRunning {
			a.ForceStopPackageAsync(sess.Serial, sess.Package, sess.Label)
		} else {
			if !sess.IsMirror && sess.Package != "" && !otherRunning {
				a.recordClosedBackgroundApp(sess.Package)
			}
			a.setFooter("info", "已关闭 "+sess.Label)
		}
		return
	}
	a.mu.Unlock()

	a.setFooter("info", "正在关闭 "+sess.Label)
	if !scrcpy.CloseWindowGracefully(sess.HWND, sess.PID) {
		if sess.killFn != nil {
			_ = sess.killFn()
		}
		return
	}
	time.AfterFunc(1500*time.Millisecond, func() {
		a.mu.Lock()
		var killFn func() error
		for _, s := range a.sessions {
			if s.ID == id {
				killFn = s.killFn
				break
			}
		}
		a.mu.Unlock()
		if killFn != nil {
			_ = killFn()
		}
	})
}

// CloseAllSessions closes every tracked scrcpy window and optionally force-stops their Android packages.
func (a *App) CloseAllSessions(forceStopApps bool) {
	a.mu.Lock()
	ids := make([]int64, len(a.sessions))
	for i := range a.sessions {
		// Prevent spawning a transitional audio relay while tearing down all windows.
		a.sessions[i].WantsAudio = false
		ids[i] = a.sessions[i].ID
	}
	a.mu.Unlock()
	for _, id := range ids {
		a.CloseSession(id, forceStopApps)
	}
	a.StopAllAudioRelays()
}

// ForceStopPackageAsync stops an Android app's background process via `am stop-app`
// (with `am force-stop` fallback on Android <= 12).
func (a *App) ForceStopPackageAsync(serial, pkg, label string) {
	cleanPkg := strings.TrimSpace(pkg)
	if !scrcpy.IsValidPackageName(cleanPkg) {
		a.setFooter("error", "无法停止后台：应用包名无效")
		return
	}
	a.removeBackgroundAppLocal(cleanPkg)

	cleanLabel := strings.TrimSpace(label)
	if cleanLabel == "" {
		cleanLabel = cleanPkg
	}

	a.mu.Lock()
	if strings.TrimSpace(serial) == "" {
		serial = a.selectedSerial
	}
	disable := a.disableDeviceActions
	hook := a.forceStopHook
	a.mu.Unlock()

	if hook != nil {
		hook(serial, cleanPkg)
	}
	if disable {
		a.setFooter("info", "已停止手机后台："+cleanLabel)
		return
	}

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := scrcpy.ForceStopApp(ctx, a.paths, serial, cleanPkg); err != nil {
			a.setFooter("error", "停止后台失败："+cleanLabel)
			return
		}
		a.setFooter("info", "已停止手机后台："+cleanLabel)
		a.RefreshBackgroundAppsAsync()
	}()
}

// ForceStopAllBackgroundApps stops every listed Android package's background process via
// `am stop-app` (with `am force-stop` fallback on Android <= 12), skipping apps explicitly
// configured with stopOnClose = "never" ("保持后台").
func (a *App) ForceStopAllBackgroundApps(pkgs []string) {
	var cleanPkgs []string
	seen := make(map[string]struct{}, len(pkgs))
	a.mu.Lock()
	for _, raw := range pkgs {
		p := strings.TrimSpace(raw)
		if !scrcpy.IsValidPackageName(p) {
			continue
		}
		k := strings.ToLower(p)
		if _, ok := seen[k]; ok {
			continue
		}
		seen[k] = struct{}{}
		if a.isKeepBackgroundPackageLocked(p) {
			continue
		}
		cleanPkgs = append(cleanPkgs, p)
	}
	serial := a.selectedSerial
	disable := a.disableDeviceActions
	hook := a.forceStopHook
	a.mu.Unlock()

	if len(cleanPkgs) == 0 {
		return
	}

	for _, p := range cleanPkgs {
		a.removeBackgroundAppLocal(p)
	}

	if hook != nil {
		for _, p := range cleanPkgs {
			hook(serial, p)
		}
	}
	if disable {
		a.setFooter("info", fmt.Sprintf("已停止 %d 个手机后台应用", len(cleanPkgs)))
		return
	}

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		defer cancel()
		stopped := 0
		for _, p := range cleanPkgs {
			if err := scrcpy.ForceStopApp(ctx, a.paths, serial, p); err == nil {
				stopped++
			}
		}
		if stopped > 0 {
			a.setFooter("info", fmt.Sprintf("已停止 %d 个手机后台应用", stopped))
		} else {
			a.setFooter("error", "停止手机后台应用失败")
		}
		a.RefreshBackgroundAppsAsync()
	}()
}

func (a *App) isKeepBackgroundPackageLocked(pkg string) bool {
	clean := strings.TrimSpace(pkg)
	if clean == "" || a.cfg == nil {
		return false
	}
	for _, entry := range a.cfg.Apps {
		if strings.EqualFold(strings.TrimSpace(entry.Package), clean) && config.IsKeepBackground(entry) {
			return true
		}
	}
	return false
}

func (a *App) recordClosedBackgroundApp(pkg string) {
	clean := strings.TrimSpace(pkg)
	if !scrcpy.IsValidPackageName(clean) {
		return
	}
	a.mu.Lock()
	next := make([]string, 0, min(len(a.recentClosedApps)+1, 20))
	next = append(next, clean)
	for _, existing := range a.recentClosedApps {
		if strings.EqualFold(existing, clean) {
			continue
		}
		next = append(next, existing)
		if len(next) >= 20 {
			break
		}
	}
	a.recentClosedApps = next
	a.lastBgAppsSyncAt = time.Time{}
	snap := slices.Clone(next)
	a.mu.Unlock()

	a.post(func() {
		a.recentClosedBg.Set(snap)
	})
}

func (a *App) removeBackgroundAppLocal(pkg string) {
	clean := strings.TrimSpace(pkg)
	if clean == "" {
		return
	}
	a.mu.Lock()
	kept := make([]string, 0, len(a.recentClosedApps))
	for _, existing := range a.recentClosedApps {
		if !strings.EqualFold(existing, clean) {
			kept = append(kept, existing)
		}
	}
	a.recentClosedApps = kept
	recentSnap := slices.Clone(kept)
	a.mu.Unlock()

	a.post(func() {
		a.recentClosedBg.Set(recentSnap)
		cur := a.backgroundApps.Peek()
		if len(cur) > 0 {
			filtered := make([]scrcpy.DeviceBackgroundApp, 0, len(cur))
			for _, it := range cur {
				if !strings.EqualFold(it.Package, clean) {
					filtered = append(filtered, it)
				}
			}
			a.backgroundApps.Set(filtered)
		}
	})
}

func (a *App) clearBackgroundApps() {
	a.mu.Lock()
	a.recentClosedApps = nil
	a.bgAppsSyncedSerial = ""
	a.lastBgAppsSyncAt = time.Time{}
	a.mu.Unlock()
	a.post(func() {
		a.backgroundApps.Set(nil)
		a.recentClosedBg.Set(nil)
		a.loadingBgApps.Set(false)
	})
}

func (a *App) shouldFetchBackgroundApps(force bool) (serial string, fetch bool, showSpinner bool) {
	a.mu.Lock()
	disable := a.disableDeviceActions
	connected := a.lastDevice.State == scrcpy.StateConnected
	serial = a.selectedSerial
	synced := serial != "" && a.bgAppsSyncedSerial == serial
	fresh := synced && !a.lastBgAppsSyncAt.IsZero() && time.Since(a.lastBgAppsSyncAt) < controlCenterCacheTTL
	a.mu.Unlock()

	if disable || !connected || serial == "" {
		return "", false, false
	}
	if !force && fresh {
		return serial, false, false
	}
	return serial, true, !synced
}

// EnsureBackgroundAppsFreshAsync populates background apps when cold or beyond cache TTL,
// avoiding redundant ADB queries and loading flashes on rapid tab switches.
func (a *App) EnsureBackgroundAppsFreshAsync() {
	a.refreshBackgroundApps(false, true)
}

// RefreshBackgroundAppsAsync queries recent tasks and active background processes over read-only ADB.
func (a *App) RefreshBackgroundAppsAsync() {
	a.refreshBackgroundApps(true, true)
}

func (a *App) warmupBackgroundAppsAsync() {
	a.refreshBackgroundApps(false, false)
}

func (a *App) refreshBackgroundApps(force, allowSpinner bool) {
	serial, fetch, showSpinner := a.shouldFetchBackgroundApps(force)
	if !fetch {
		return
	}
	if !a.fetchingBgApps.CompareAndSwap(false, true) {
		return
	}
	useSpinner := allowSpinner && showSpinner
	if useSpinner {
		a.post(func() { a.loadingBgApps.Set(true) })
	}
	go func() {
		defer a.fetchingBgApps.Store(false)
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		items, err := scrcpy.QueryBackgroundApps(ctx, a.paths, serial)
		if useSpinner {
			a.post(func() {
				a.loadingBgApps.Set(false)
			})
		}
		if err != nil || a.SelectedSerial() != serial {
			return
		}

		liveOrRecent := make(map[string]bool, len(items))
		hasLiveInfo := false
		for _, it := range items {
			if k := strings.ToLower(strings.TrimSpace(it.Package)); k != "" {
				liveOrRecent[k] = true
			}
			if it.ActiveProc {
				hasLiveInfo = true
			}
		}

		a.mu.Lock()
		a.bgAppsSyncedSerial = serial
		a.lastBgAppsSyncAt = time.Now()
		if hasLiveInfo {
			kept := make([]string, 0, len(a.recentClosedApps))
			for _, pkg := range a.recentClosedApps {
				if liveOrRecent[strings.ToLower(strings.TrimSpace(pkg))] {
					kept = append(kept, pkg)
				}
			}
			a.recentClosedApps = kept
		}
		recentSnap := slices.Clone(a.recentClosedApps)
		a.mu.Unlock()

		a.post(func() {
			a.backgroundApps.Set(slices.Clone(items))
			a.recentClosedBg.Set(recentSnap)
		})
	}()
}

// RestartAppCold closes any running window for app at index (without post-exit race) and relaunches it cold via soft stop (`am stop-app`).
func (a *App) RestartAppCold(index int) {
	a.mu.Lock()
	if index < 0 || index >= len(a.cfg.Apps) {
		a.mu.Unlock()
		return
	}
	pkg := strings.TrimSpace(a.cfg.Apps[index].Package)
	serial := a.selectedSerial
	var existingID int64
	var isMock bool
	for i := range a.sessions {
		s := &a.sessions[i]
		if !s.IsMirror && strings.EqualFold(s.Package, pkg) && (serial == "" || s.Serial == "" || s.Serial == serial) {
			s.StopOnClose = false
			existingID = s.ID
			isMock = s.mockLive
			break
		}
	}
	a.mu.Unlock()

	if existingID == 0 {
		a.LaunchAppFresh(index, false, false, true)
		return
	}
	a.CloseSession(existingID, false)
	if isMock {
		a.LaunchAppFresh(index, false, false, true)
		return
	}
	go func() {
		deadline := time.Now().Add(900 * time.Millisecond)
		for time.Now().Before(deadline) {
			a.mu.Lock()
			stillRunning := false
			for _, s := range a.sessions {
				if s.ID == existingID {
					stillRunning = true
					break
				}
			}
			a.mu.Unlock()
			if !stillRunning {
				break
			}
			time.Sleep(45 * time.Millisecond)
		}
		a.LaunchAppFresh(index, false, false, true)
	}()
}

func normalizeAudioSerialKey(serial string) string {
	clean := strings.TrimSpace(serial)
	if clean == "" {
		return "__default__"
	}
	return clean
}

func sameAudioDevice(a, b string) bool {
	ca := strings.TrimSpace(a)
	cb := strings.TrimSpace(b)
	return ca == "" || cb == "" || ca == cb
}

func (a *App) activeAudioOwnerPIDsLocked(serial string) ([]int, bool) {
	var pids []int
	seen := make(map[int]struct{})
	active := false
	addPID := func(pid int) {
		if pid <= 0 {
			return
		}
		if _, exists := seen[pid]; exists {
			return
		}
		seen[pid] = struct{}{}
		pids = append(pids, pid)
	}
	for _, s := range a.sessions {
		if s.HasAudio && sameAudioDevice(s.Serial, serial) {
			active = true
			addPID(s.PID)
		}
	}
	for _, r := range a.audioRelays {
		if r != nil && sameAudioDevice(r.Serial, serial) {
			active = true
			addPID(r.PID)
		}
	}
	return pids, active
}

func (a *App) hasActiveAudioOwnerLocked(serial string) bool {
	_, active := a.activeAudioOwnerPIDsLocked(serial)
	return active
}

func (a *App) hasAnyAudioDemandLocked(serial string) bool {
	if a.hasActiveAudioOwnerLocked(serial) {
		return true
	}
	if a.audioBridgeSerial != "" && sameAudioDevice(a.audioBridgeSerial, serial) {
		return true
	}
	for _, s := range a.sessions {
		if s.WantsAudio && sameAudioDevice(s.Serial, serial) {
			return true
		}
	}
	return false
}

// ToggleAudioBridgeAsync toggles explicit standalone phone-to-PC audio forwarding for the active device.
func (a *App) ToggleAudioBridgeAsync() {
	a.mu.Lock()
	active := a.audioBridgeSerial != ""
	a.mu.Unlock()
	a.SetAudioBridge(!active)
}

// SetAudioBridge explicitly enables or disables standalone phone-to-PC audio forwarding without requiring an open scrcpy window.
func (a *App) SetAudioBridge(enabled bool) {
	a.mu.Lock()
	connected := a.lastDevice.State == scrcpy.StateConnected
	serial := strings.TrimSpace(a.selectedSerial)
	prevSerial := a.audioBridgeSerial
	if enabled {
		if !connected || serial == "" {
			a.mu.Unlock()
			a.setFooter("error", "请先连接手机后再开启电脑音频直通")
			return
		}
		a.audioBridgeSerial = serial
		a.mu.Unlock()
		a.post(func() {
			a.audioBridgeActive.Set(true)
			a.updateTrayTooltip()
		})
		if prevSerial != "" && !sameAudioDevice(prevSerial, serial) {
			a.reconcileAudioRelayForSerial(prevSerial)
		}
		a.reconcileAudioRelayForSerial(serial)
		a.setFooter("info", "已开启电脑音频直通，手机声音持续输出到电脑")
		return
	}

	a.audioBridgeSerial = ""
	a.mu.Unlock()
	a.post(func() {
		a.audioBridgeActive.Set(false)
		a.updateTrayTooltip()
	})
	if prevSerial != "" {
		a.reconcileAudioRelayForSerial(prevSerial)
		a.setFooter("info", "已关闭电脑音频直通，音频已归还手机")
	}
}

func (a *App) clearAudioBridgeForDeviceChange(newSerial string) {
	a.mu.Lock()
	prev := a.audioBridgeSerial
	if prev == "" || (newSerial != "" && sameAudioDevice(prev, newSerial)) {
		a.mu.Unlock()
		return
	}
	a.audioBridgeSerial = ""
	a.mu.Unlock()
	a.post(func() {
		a.audioBridgeActive.Set(false)
		a.updateTrayTooltip()
	})
	a.reconcileAudioRelayForSerial(prev)
}

func (a *App) syncCastAudioStateOnMain() {
	a.mu.Lock()
	_, active := a.activeAudioOwnerPIDsLocked(a.selectedSerial)
	anyDemand := a.hasAnyAudioDemandLocked(a.selectedSerial)
	var cancel context.CancelFunc
	if !active && !anyDemand {
		cancel = a.castAudioSyncCancel
		a.castAudioSyncCancel = nil
	}
	a.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (a *App) triggerCastAudioSync(serial string) {
	if a.quitting.Load() {
		return
	}
	a.mu.Lock()
	if prevCancel := a.castAudioSyncCancel; prevCancel != nil {
		prevCancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.castAudioSyncCancel = cancel
	disableLaunch := a.disableNativeLaunch
	disableActions := a.disableDeviceActions
	boostHook := a.boostRemoteSubmixHook
	a.mu.Unlock()

	runAttempt := func(attemptCtx context.Context) bool {
		if boostHook != nil {
			if res, err := boostHook(attemptCtx, serial); err == nil && res.Active && res.Applied {
				a.mu.Lock()
				a.lastSubmixBoostAt = time.Now()
				a.mu.Unlock()
				return true
			}
			return false
		}
		if disableActions {
			return true
		}
		if res, err := scrcpy.EnsureRemoteSubmixFullVolume(attemptCtx, a.paths, serial); err == nil && res.Active && res.Applied {
			a.mu.Lock()
			a.lastSubmixBoostAt = time.Now()
			a.mu.Unlock()
			return true
		}
		return false
	}

	if disableLaunch {
		_ = runAttempt(ctx)
		cancel()
		return
	}

	go func() {
		defer cancel()
		delays := []time.Duration{450 * time.Millisecond, 850 * time.Millisecond, 1300 * time.Millisecond}
		for _, d := range delays {
			timer := time.NewTimer(d)
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
			}
			attemptCtx, attemptCancel := context.WithTimeout(ctx, 5*time.Second)
			done := runAttempt(attemptCtx)
			attemptCancel()
			if done {
				return
			}
		}
	}()
}

func (a *App) reconcileCastAudioOnQuickState(serial string, qs scrcpy.DeviceQuickState) {
	a.mu.Lock()
	_, active := a.activeAudioOwnerPIDsLocked(serial)
	disableActions := a.disableDeviceActions
	boostHook := a.boostRemoteSubmixHook
	needBoost := active && qs.AudioRemoteSubmix &&
		(qs.StreamMutedFlag || qs.VolumeMuted || (qs.VolumeKnown && qs.VolumeMax > qs.VolumeMin && qs.VolumeIndex < qs.VolumeMax)) &&
		time.Since(a.lastSubmixBoostAt) >= 4*time.Second
	if needBoost {
		a.lastSubmixBoostAt = time.Now()
	}
	a.mu.Unlock()
	if !needBoost {
		return
	}
	if boostHook != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		_, _ = boostHook(ctx, serial)
		cancel()
		return
	}
	if !disableActions {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_, _ = scrcpy.EnsureRemoteSubmixFullVolume(ctx, a.paths, serial)
		}()
	}
}

func (a *App) reconcileAudioRelayForSerial(serial string) {
	a.mu.Lock()
	anyWantsAudio := a.audioBridgeSerial != "" && sameAudioDevice(a.audioBridgeSerial, serial)
	if !anyWantsAudio {
		for _, s := range a.sessions {
			if s.WantsAudio && sameAudioDevice(s.Serial, serial) {
				anyWantsAudio = true
				break
			}
		}
	}
	ownerExists := a.hasActiveAudioOwnerLocked(serial)
	var existingKey string
	var existingRelay *audioRelaySession
	for k, r := range a.audioRelays {
		if r != nil && sameAudioDevice(r.Serial, serial) {
			existingKey = k
			existingRelay = r
			break
		}
	}

	if anyWantsAudio && !ownerExists && !a.quitting.Load() {
		key := normalizeAudioSerialKey(serial)
		disableLaunch := a.disableNativeLaunch
		trackMock := a.trackMockSessions
		hook := a.audioRelayHook
		relay := &audioRelaySession{
			Serial:   serial,
			mockLive: disableLaunch,
		}
		if a.audioRelays == nil {
			a.audioRelays = make(map[string]*audioRelaySession)
		}
		a.audioRelays[key] = relay
		a.mu.Unlock()

		args := scrcpy.BuildAudioRelayArgs(serial)
		if disableLaunch {
			a.syncCastAudioStateOnMain()
			a.triggerCastAudioSync(serial)
			if trackMock && hook != nil {
				hook("start", serial, slices.Clone(args))
			}
			return
		}

		proc, startErr := scrcpy.LaunchScrcpyManaged(a.paths, args, "设备音频通道", scrcpy.WindowAdjustOptions{Borderless: true}, scrcpy.ProcessCallbacks{
			OnExit: func(int, string) {
				droppedBridge := false
				a.mu.Lock()
				if a.audioRelays[key] == relay {
					delete(a.audioRelays, key)
					if a.audioBridgeSerial != "" && sameAudioDevice(a.audioBridgeSerial, serial) {
						a.audioBridgeSerial = ""
						droppedBridge = true
					}
				}
				a.mu.Unlock()
				if droppedBridge {
					a.post(func() {
						a.audioBridgeActive.Set(false)
						a.updateTrayTooltip()
					})
				}
				a.syncCastAudioStateOnMain()
			},
		})
		if startErr != nil {
			droppedBridge := false
			a.mu.Lock()
			if a.audioRelays[key] == relay {
				delete(a.audioRelays, key)
			}
			if a.audioBridgeSerial != "" && sameAudioDevice(a.audioBridgeSerial, serial) {
				a.audioBridgeSerial = ""
				droppedBridge = true
			}
			a.mu.Unlock()
			if droppedBridge {
				a.post(func() {
					a.audioBridgeActive.Set(false)
					a.updateTrayTooltip()
				})
				a.setFooter("error", "开启电脑音频直通失败")
			}
			a.syncCastAudioStateOnMain()
			return
		}
		if proc != nil {
			a.mu.Lock()
			stillWanted := a.audioRelays[key] == relay
			if stillWanted {
				relay.PID = proc.PID
				relay.killFn = proc.Kill
			}
			a.mu.Unlock()
			if !stillWanted {
				_ = proc.Kill()
				a.syncCastAudioStateOnMain()
				return
			}
		}
		a.syncCastAudioStateOnMain()
		a.triggerCastAudioSync(serial)
		if hook != nil {
			hook("start", serial, slices.Clone(args))
		}
		return
	}

	if !anyWantsAudio && existingRelay != nil {
		delete(a.audioRelays, existingKey)
		killFn := existingRelay.killFn
		hook := a.audioRelayHook
		relaySerial := existingRelay.Serial
		a.mu.Unlock()
		if killFn != nil {
			_ = killFn()
		}
		a.syncCastAudioStateOnMain()
		if hook != nil {
			hook("stop", relaySerial, nil)
		}
		return
	}

	a.mu.Unlock()
}

// StopAllAudioRelays terminates all headless audio-only scrcpy processes started as relays.
func (a *App) StopAllAudioRelays() {
	a.mu.Lock()
	a.audioBridgeSerial = ""
	var relays []*audioRelaySession
	for k, r := range a.audioRelays {
		if r != nil {
			relays = append(relays, r)
		}
		delete(a.audioRelays, k)
	}
	hook := a.audioRelayHook
	a.mu.Unlock()

	for _, r := range relays {
		if r.killFn != nil {
			_ = r.killFn()
		}
		if hook != nil {
			hook("stop", r.Serial, nil)
		}
	}
	a.syncCastAudioStateOnMain()
}

type managedLaunchMeta struct {
	AuxKey                  string
	ColdStart               bool
	SuppressExitAfterLaunch bool
	OnDisplayCreated        func(sessID int64, displayID int)
	OnSessionStarted        func(sessID int64, sessionDone <-chan struct{})
}

func (a *App) launchManaged(args []string, label, pkg, serial string, stopOnClose, isMirror, hasAudio, wantsAudio bool, winOpts scrcpy.WindowAdjustOptions) {
	_, _ = a.launchManagedWithMeta(args, label, pkg, serial, stopOnClose, isMirror, hasAudio, wantsAudio, winOpts, managedLaunchMeta{})
}

func resolveAfterLaunchWindowAction(afterLaunch string, hasTray, suppressExit bool) string {
	switch strings.ToLower(strings.TrimSpace(afterLaunch)) {
	case "exit":
		if suppressExit {
			return ""
		}
		return "exit"
	case "tray":
		if hasTray {
			return "hide"
		}
		return "minimize"
	case "minimize":
		return "minimize"
	default:
		return ""
	}
}

func (a *App) launchManagedWithMeta(args []string, label, pkg, serial string, stopOnClose, isMirror, hasAudio, wantsAudio bool, winOpts scrcpy.WindowAdjustOptions, meta managedLaunchMeta) (int64, bool) {
	a.mu.Lock()
	afterLaunch := a.cfg.Defaults.AfterLaunch
	win := a.win
	tray := a.tray
	disableLaunch := a.disableNativeLaunch
	trackMock := a.trackMockSessions
	argsHook := a.launchArgsHook
	coldStopHook := a.coldStartStopHook
	var existingTargets []scrcpy.WindowTarget
	if !disableLaunch && winOpts.TargetWidth > 0 && winOpts.TargetHeight > 0 {
		for _, s := range a.sessions {
			if !s.mockLive {
				existingTargets = append(existingTargets, scrcpy.WindowTarget{HWND: s.HWND, PID: s.PID})
			}
		}
	}
	a.mu.Unlock()

	cleanPkg := strings.TrimSpace(pkg)
	needPreLaunchStop := meta.ColdStart && !isMirror && scrcpy.IsValidPackageName(cleanPkg)

	if argsHook != nil {
		argsHook(slices.Clone(args))
	}

	if len(existingTargets) > 0 {
		winOpts.ExistingWindows = scrcpy.QueryVisibleWindowRects(existingTargets)
	}

	a.setFooter("info", "已启动 "+label)
	if !isMirror && cleanPkg != "" {
		a.removeBackgroundAppLocal(cleanPkg)
	}
	if disableLaunch {
		if needPreLaunchStop && coldStopHook != nil {
			coldStopHook(serial, cleanPkg)
		}
		var mockSessID int64
		if trackMock {
			a.mu.Lock()
			a.nextSessionID++
			mockSessID = a.nextSessionID
			a.sessions = append(a.sessions, RunningSession{
				ID:          mockSessID,
				Package:     cleanPkg,
				AuxKey:      meta.AuxKey,
				Label:       label,
				Serial:      serial,
				StopOnClose: stopOnClose,
				IsMirror:    isMirror,
				HasAudio:    hasAudio,
				WantsAudio:  wantsAudio,
				StartedAt:   time.Now(),
				mockLive:    true,
			})
			a.mu.Unlock()
			a.syncSessionsOnMain()
			if hasAudio {
				a.triggerCastAudioSync(serial)
			}
		}
		if slices.Contains(args, "-S") || slices.Contains(args, "--turn-screen-off") {
			a.mu.Lock()
			a.lastQuickState.PhysicalScreenKnown = true
			a.lastQuickState.PhysicalScreenOff = true
			a.mu.Unlock()
			a.post(func() {
				a.physicalScreenOff.Set(true)
			})
		}
		return mockSessID, trackMock
	}

	a.mu.Lock()
	a.nextSessionID++
	sessID := a.nextSessionID
	launchDeviceKey := a.currentDeviceCatalogKeyLocked()
	a.sessions = append(a.sessions, RunningSession{
		ID:          sessID,
		Package:     cleanPkg,
		AuxKey:      meta.AuxKey,
		Label:       label,
		Serial:      serial,
		StopOnClose: stopOnClose,
		IsMirror:    isMirror,
		HasAudio:    hasAudio,
		WantsAudio:  wantsAudio,
		StartedAt:   time.Now(),
	})
	a.mu.Unlock()
	a.syncSessionsOnMain()

	afterAction := resolveAfterLaunchWindowAction(afterLaunch, tray != nil, meta.SuppressExitAfterLaunch)
	var failed atomic.Bool
	sessionDone := make(chan struct{})
	var closeSessionDone sync.Once
	markSessionDone := func() {
		closeSessionDone.Do(func() {
			close(sessionDone)
		})
	}
	var portraitConflict atomic.Bool
	var startProbeOnce sync.Once

	removePendingSession := func() {
		markSessionDone()
		a.mu.Lock()
		for i := range a.sessions {
			if a.sessions[i].ID == sessID {
				a.sessions = slices.Delete(a.sessions, i, i+1)
				break
			}
		}
		a.mu.Unlock()
		a.syncSessionsOnMain()
		a.reconcileAudioRelayForSerial(serial)
	}

	spawnProcess := func(asyncUI bool) (int64, bool) {
		proc, startErr := scrcpy.LaunchScrcpyManaged(a.paths, args, label, winOpts, scrcpy.ProcessCallbacks{
			OnDisplayCreated: func(displayID int) {
				a.setSessionDisplayID(sessID, displayID)
				if meta.OnDisplayCreated != nil {
					meta.OnDisplayCreated(sessID, displayID)
				}
			},
			OnWindowReady: func(hwnd uintptr) {
				a.mu.Lock()
				for i := range a.sessions {
					if a.sessions[i].ID == sessID {
						a.sessions[i].HWND = hwnd
						break
					}
				}
				a.mu.Unlock()
				a.syncSessionsOnMain()
				if !isMirror && scrcpy.IsValidPackageName(cleanPkg) {
					startProbeOnce.Do(func() {
						go a.probeLaunchedAppOrientationAsync(serial, launchDeviceKey, cleanPkg, sessionDone, &portraitConflict)
					})
				}
			},
			OnTitleBarStyle: func(hwnd uintptr, style scrcpy.TitleBarStyle) {
				if hwnd == 0 || !style.Valid {
					return
				}
				a.mu.Lock()
				if a.sessionTitleBarDark == nil {
					a.sessionTitleBarDark = make(map[uintptr]bool)
				}
				a.sessionTitleBarDark[hwnd] = style.DarkMode
				shouldSync := a.lastActiveDockHWND == hwnd || a.lastActiveDockHWND == 0
				a.mu.Unlock()
				if shouldSync {
					a.SyncFloatingBarVisibility()
				}
			},
			OnPortraitConflict: func() {
				if cleanPkg == "" {
					return
				}
				portraitConflict.Store(true)
				a.markRuntimePortraitLocked(cleanPkg)
				a.setFooter("info", "检测到「"+label+"」强制竖屏，建议右键切为 2:3 宽竖（下次横屏将自动防闪烁）")
			},
			OnExit: func(exitCode int, _ string) {
				markSessionDone()
				a.mu.Lock()
				var exited *RunningSession
				for i := range a.sessions {
					if a.sessions[i].ID == sessID {
						cp := a.sessions[i]
						exited = &cp
						a.sessions = slices.Delete(a.sessions, i, i+1)
						break
					}
				}
				otherRunning := false
				if exited != nil {
					delete(a.permHintNotifiedSessions, exited.ID)
					if exited.HWND != 0 {
						delete(a.sessionTitleBarDark, exited.HWND)
						if a.lastActiveDockHWND == exited.HWND {
							a.lastActiveDockHWND = 0
						}
						if a.dockMovingHWND == exited.HWND {
							a.dockMovingHWND = 0
						}
					}
					otherRunning = a.hasOtherRunningPackageLocked(exited.Serial, exited.Package, 0)
				}
				a.mu.Unlock()
				a.syncSessionsOnMain()
				if exited != nil {
					a.reconcileAudioRelayForSerial(exited.Serial)
					if !exited.IsMirror && exited.Package != "" && !otherRunning {
						a.clearActivityBlockedHintForPackage(exited.Package)
						if exited.StopOnClose && exitCode != 1 {
							a.ForceStopPackageAsync(exited.Serial, exited.Package, exited.Label)
						} else if exitCode != 1 {
							a.recordClosedBackgroundApp(exited.Package)
						}
					}
				}
			},
			OnError: func(errMsg string) {
				failed.Store(true)
				if tray != nil {
					tray.SetVisible(true)
				}
				a.ShowAndFocus()
				a.setFooter("error", label+" 启动失败")
				a.RefreshDeviceAsync(true)
				_, _ = mygo.Dialog.Message(mygo.MessageOptions{
					Parent:  win,
					Type:    mygo.MessageWarning,
					Title:   "scrcpy 启动失败 - " + label,
					Message: label + " 启动失败",
					Detail:  errMsg,
					Buttons: []string{"确定"},
				})
			},
		})
		if startErr != nil {
			removePendingSession()
			return 0, false
		}

		if proc != nil {
			a.mu.Lock()
			for i := range a.sessions {
				if a.sessions[i].ID == sessID {
					a.sessions[i].PID = proc.PID
					a.sessions[i].killFn = proc.Kill
					break
				}
			}
			if slices.Contains(args, "-S") || slices.Contains(args, "--turn-screen-off") {
				a.lastQuickState.PhysicalScreenKnown = true
				a.lastQuickState.PhysicalScreenOff = true
			}
			a.mu.Unlock()
			a.syncSessionsOnMain()
			if hasAudio {
				a.triggerCastAudioSync(serial)
			}
			if slices.Contains(args, "-S") || slices.Contains(args, "--turn-screen-off") {
				a.post(func() {
					a.physicalScreenOff.Set(true)
				})
			}
		}

		if meta.OnSessionStarted != nil {
			meta.OnSessionStarted(sessID, sessionDone)
		}

		runUI := func(fn func()) {
			if asyncUI {
				a.post(fn)
			} else {
				fn()
			}
		}

		switch afterAction {
		case "exit":
			runUI(func() {
				if win != nil {
					win.Hide()
				}
				if tray != nil {
					tray.SetVisible(false)
				}
			})
			go func() {
				time.Sleep(2500 * time.Millisecond)
				if !failed.Load() && !a.quitting.Load() {
					a.quitting.Store(true)
					mygo.App.Quit()
				}
			}()
			return sessID, true
		case "hide":
			if win != nil {
				runUI(func() {
					if win.IsVisible() {
						win.Hide()
					}
				})
			}
		case "minimize":
			if win != nil {
				runUI(func() {
					if win.IsVisible() {
						win.Minimize()
					}
				})
			}
		}
		return sessID, true
	}

	if needPreLaunchStop {
		preStopCtx, preStopCancel := context.WithTimeout(context.Background(), 2*time.Second)
		var preCanceled atomic.Bool
		a.mu.Lock()
		for i := range a.sessions {
			if a.sessions[i].ID == sessID {
				a.sessions[i].killFn = func() error {
					preCanceled.Store(true)
					preStopCancel()
					return nil
				}
				break
			}
		}
		a.mu.Unlock()
		go func() {
			defer preStopCancel()
			if coldStopHook != nil {
				coldStopHook(serial, cleanPkg)
			}
			_ = scrcpy.ForceStopApp(preStopCtx, a.paths, serial, cleanPkg)
			if preCanceled.Load() || a.quitting.Load() {
				removePendingSession()
				return
			}
			_, _ = spawnProcess(true)
		}()
		return sessID, true
	}

	return spawnProcess(false)
}

// OpenAppPermissions opens pkg's Android permissions screen inside a reusable scrcpy virtual display window.
func (a *App) OpenAppPermissions(pkg, fallbackLabel string) {
	cleanPkg := strings.TrimSpace(pkg)
	if !scrcpy.IsValidPackageName(cleanPkg) {
		return
	}
	a.CloseFloatingFlyout()
	a.clearActivityBlockedHintForPackage(cleanPkg)

	a.mu.Lock()
	label := strings.TrimSpace(fallbackLabel)
	if label == "" {
		label = strings.TrimSpace(a.resolveCatalogAppNameLocked(cleanPkg, ""))
	}
	if label == "" {
		label = cleanPkg
	}
	serial := a.selectedSerial
	defaults := a.cfg.Defaults
	disableLaunch := a.disableNativeLaunch
	disableActions := a.disableDeviceActions
	permHook := a.openAppPermissionsHook
	existing, hasExisting := a.findAuxSessionLocked(serial, scrcpy.AppPermissionsAuxKey)
	a.mu.Unlock()

	runOpenIntent := func(sessID int64, displayID int, targetPkg, targetLabel string, closeIfWindowlessOnErr bool) {
		a.setFooter("info", "正在打开 "+targetLabel+" 的应用权限...")
		a.setSessionLabel(sessID, "应用权限 · "+targetLabel)
		if disableActions && permHook == nil {
			return
		}
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
			defer cancel()
			var usedFallback bool
			var err error
			if permHook != nil {
				usedFallback, err = permHook(ctx, serial, displayID, targetPkg)
			} else {
				usedFallback, err = scrcpy.OpenAppPermissionsOnDisplay(ctx, a.paths, serial, displayID, targetPkg)
			}
			if err != nil {
				a.setFooter("error", err.Error())
				if closeIfWindowlessOnErr && sessID > 0 {
					a.mu.Lock()
					windowless := false
					for _, s := range a.sessions {
						if s.ID == sessID && s.HWND == 0 {
							windowless = true
							break
						}
					}
					a.mu.Unlock()
					if windowless {
						a.CloseSession(sessID, false)
					}
				}
				return
			}
			if usedFallback {
				a.setFooter("success", "已打开 "+targetLabel+" 的应用详情")
			} else {
				a.setFooter("success", "已打开 "+targetLabel+" 的应用权限")
			}
		}()
	}

	if hasExisting {
		if existing.DisplayID > 0 || existing.mockLive {
			_ = a.FocusSession(existing.ID)
			runOpenIntent(existing.ID, existing.DisplayID, cleanPkg, label, false)
			return
		}
		a.mu.Lock()
		a.pendingPermPkg = cleanPkg
		a.pendingPermLabel = label
		a.mu.Unlock()
		a.setFooter("info", "正在打开 "+label+" 的应用权限...")
		return
	}

	a.mu.Lock()
	a.pendingPermPkg = cleanPkg
	a.pendingPermLabel = label
	a.mu.Unlock()

	args := scrcpy.BuildAppPermissionsArgs(defaults, serial, "应用权限")
	winOpts := scrcpy.BuildAppPermissionsWindowOptions(defaults)
	if !disableLaunch {
		winOpts.IconDir = scrcpy.PrepareAppWindowIconDir(a.paths, config.AppEntry{Name: "应用权限", Package: "com.android.settings"}, "应用权限")
	}

	var dispatchOnce sync.Once
	displayReady := make(chan struct{})
	var closeDisplayReady sync.Once
	dispatchForDisplay := func(sessID int64, displayID int) {
		dispatchOnce.Do(func() {
			closeDisplayReady.Do(func() {
				close(displayReady)
			})
			a.mu.Lock()
			targetPkg := strings.TrimSpace(a.pendingPermPkg)
			targetLabel := strings.TrimSpace(a.pendingPermLabel)
			a.pendingPermPkg = ""
			a.pendingPermLabel = ""
			a.mu.Unlock()
			if targetPkg == "" {
				targetPkg = cleanPkg
			}
			if targetLabel == "" {
				targetLabel = label
			}
			runOpenIntent(sessID, displayID, targetPkg, targetLabel, true)
		})
	}

	sessID, started := a.launchManagedWithMeta(args, "应用权限 · "+label, "", serial, false, false, false, false, winOpts, managedLaunchMeta{
		AuxKey:                  scrcpy.AppPermissionsAuxKey,
		SuppressExitAfterLaunch: true,
		OnDisplayCreated: func(sID int64, displayID int) {
			dispatchForDisplay(sID, displayID)
		},
		OnSessionStarted: func(sID int64, sessionDone <-chan struct{}) {
			go func() {
				initTimer := time.NewTimer(1500 * time.Millisecond)
				defer initTimer.Stop()
				select {
				case <-displayReady:
					return
				case <-sessionDone:
					return
				case <-initTimer.C:
				}
				for attempt := 0; attempt < 4; attempt++ {
					select {
					case <-displayReady:
						return
					case <-sessionDone:
						return
					default:
					}
					if !disableActions {
						ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
						dispID, ok := scrcpy.QueryVirtualDisplayIDByName(ctx, a.paths, serial, scrcpy.AppPermissionsVDName)
						cancel()
						if ok && dispID > 0 {
							a.setSessionDisplayID(sID, dispID)
							dispatchForDisplay(sID, dispID)
							return
						}
					}
					if attempt < 3 {
						retryTimer := time.NewTimer(500 * time.Millisecond)
						select {
						case <-displayReady:
							retryTimer.Stop()
							return
						case <-sessionDone:
							retryTimer.Stop()
							return
						case <-retryTimer.C:
						}
					}
				}
			}()
		},
	})
	if disableLaunch {
		if started && sessID > 0 {
			a.setSessionDisplayID(sessID, 99)
		}
		if permHook != nil {
			dispatchForDisplay(sessID, 99)
		}
	}
}

// HandleActivityLaunchBlocked surfaces a one-click permission hint when a running virtual-display
// app has an internal activity launch aborted by the phone's background-popup restrictions.
func (a *App) HandleActivityLaunchBlocked(serial, pkg string) {
	cleanPkg := strings.TrimSpace(pkg)
	if !scrcpy.IsValidPackageName(cleanPkg) {
		return
	}
	cleanSerial := strings.TrimSpace(serial)

	a.mu.Lock()
	if cleanSerial != "" && a.selectedSerial != "" && a.selectedSerial != cleanSerial {
		a.mu.Unlock()
		return
	}
	var matched *RunningSession
	for i := range a.sessions {
		s := a.sessions[i]
		if s.IsMirror || s.AuxKey != "" || !strings.EqualFold(s.Package, cleanPkg) {
			continue
		}
		if cleanSerial == "" || s.Serial == "" || s.Serial == cleanSerial {
			cp := s
			matched = &cp
			break
		}
	}
	if matched == nil {
		a.mu.Unlock()
		return
	}
	if !matched.mockLive && !matched.StartedAt.IsZero() && time.Since(matched.StartedAt) < 1500*time.Millisecond {
		a.mu.Unlock()
		return
	}
	if a.permHintNotifiedSessions[matched.ID] {
		a.mu.Unlock()
		return
	}
	a.permHintNotifiedSessions[matched.ID] = true

	label := strings.TrimSpace(matched.Label)
	if label == "" {
		label = strings.TrimSpace(a.resolveCatalogAppNameLocked(cleanPkg, ""))
	}
	if label == "" {
		label = cleanPkg
	}
	iconPath := scrcpy.ResolveAnyIconPath(a.paths, config.AppEntry{Package: cleanPkg})
	hint := ActivityBlockedHint{
		Serial:  cleanSerial,
		Package: cleanPkg,
		Label:   label,
	}
	hintCopy := hint
	a.lastPermHintToast = &hintCopy
	hook := a.permHintNotifyHook
	disableActions := a.disableDeviceActions
	fallbackPNG := a.trayIconPNG
	a.mu.Unlock()

	a.post(func() {
		hintVal := hint
		a.permHint.Set(&hintVal)

		a.mu.Lock()
		mainWin := a.win
		fw := a.floatingWin
		existingFly := a.floatingFlyout
		curKind := a.floatingFlyoutKindCur
		mainFocused := a.mainWinFocused
		a.mu.Unlock()

		if mainWin != nil {
			mainFocused = mainWin.IsVisible() && mainWin.IsFocused()
		}
		hasFloatingBar := fw != nil && fw.IsVisible()
		userFlyoutOpen := existingFly != nil && existingFly.IsVisible() && curKind != "perm-hint"
		if hasFloatingBar && !userFlyoutOpen && mygo.App.IsReady() {
			a.showPermHintFlyoutOnMain(fw)
			return
		}
		if !mainFocused {
			a.showPermHintDesktopNotification(hintVal, iconPath, fallbackPNG, hook, disableActions)
		}
	})
}

func (a *App) showPermHintDesktopNotification(hint ActivityBlockedHint, iconPath string, fallbackPNG []byte, hook func(ActivityBlockedHint), disableActions bool) {
	if hook != nil {
		hook(hint)
		return
	}
	if disableActions || !mygo.App.IsReady() {
		return
	}
	imgBytes := scrcpy.LoadIconAsPNG(iconPath)
	if len(imgBytes) == 0 {
		imgBytes = fallbackPNG
	}
	n := mygo.NewNotification(mygo.NotificationOptions{
		ID:     permHintNotifID,
		Title:  fmt.Sprintf("「%s」页内跳转被系统拦截", hint.Label),
		Body:   "点击一键打开应用权限，开启「后台弹出界面」即可恢复正常",
		Silent: true,
		Image:  imgBytes,
	})
	_ = n.Show()
}

// DismissActivityBlockedHint clears the active permission-block hint banner and floating flyout.
func (a *App) DismissActivityBlockedHint() {
	a.post(func() {
		a.permHint.Set(nil)
	})
	a.mu.Lock()
	isPermFlyout := a.floatingFlyoutKindCur == "perm-hint"
	a.mu.Unlock()
	if isPermFlyout {
		a.CloseFloatingFlyout()
	}
}

// AcceptActivityBlockedHint dismisses the active permission-block hint and opens permissions for its app.
func (a *App) AcceptActivityBlockedHint() {
	hint := a.permHint.Peek()
	if hint == nil {
		a.mu.Lock()
		if a.lastPermHintToast != nil {
			cp := *a.lastPermHintToast
			hint = &cp
		}
		a.mu.Unlock()
	}
	a.DismissActivityBlockedHint()
	if hint != nil && scrcpy.IsValidPackageName(hint.Package) {
		a.OpenAppPermissions(hint.Package, hint.Label)
	}
}

func (a *App) clearActivityBlockedHintForPackage(pkg string) {
	cleanPkg := strings.TrimSpace(pkg)
	if cleanPkg == "" {
		return
	}
	if cur := a.permHint.Peek(); cur != nil && strings.EqualFold(cur.Package, cleanPkg) {
		a.DismissActivityBlockedHint()
	}
}

// AddApp adds a new app entry, saves config, updates UI, and syncs its icon via ADB.
func (a *App) AddApp(name, pkg string) error {
	cleanPkg := strings.TrimSpace(pkg)
	if cleanPkg == "" {
		return errors.New("应用包名不能为空。")
	}
	cleanName := strings.TrimSpace(name)
	if cleanName == "" {
		cleanName = cleanPkg
	}

	a.mu.Lock()
	a.cfg.Apps = append(a.cfg.Apps, config.AppEntry{
		Name:    cleanName,
		Package: cleanPkg,
	})
	err := config.Save(a.paths, a.cfg)
	a.mu.Unlock()
	if err != nil {
		return err
	}

	copiedFromCache := scrcpy.CopyCachedIconToUserIcons(a.paths, cleanPkg)
	a.syncCardsOnMain()
	if copiedFromCache {
		a.setFooter("success", "已添加 "+cleanName)
	} else {
		a.setFooter("success", "已添加 "+cleanName+"，正在同步图标...")
		go a.fetchMissingIconsAsync([]string{cleanPkg}, true)
	}
	return nil
}

// UpdateApp updates the app entry at index and persists data/apps.json.
func (a *App) UpdateApp(index int, name, pkg, display string, noAudio bool, stopOnClose, extraArgs string) error {
	cleanPkg := strings.TrimSpace(pkg)
	if cleanPkg == "" {
		return errors.New("应用包名不能为空。")
	}
	cleanName := strings.TrimSpace(name)
	if cleanName == "" {
		cleanName = cleanPkg
	}
	cleanDisp := strings.TrimSpace(display)
	if cleanDisp == "跟随全局默认" {
		cleanDisp = ""
	}
	cleanStop := strings.ToLower(strings.TrimSpace(stopOnClose))
	if cleanStop != "always" && cleanStop != "never" {
		cleanStop = ""
	}

	a.mu.Lock()
	if index < 0 || index >= len(a.cfg.Apps) {
		a.mu.Unlock()
		return errors.New("无效的应用索引。")
	}
	entry := &a.cfg.Apps[index]
	entry.Name = cleanName
	entry.Package = cleanPkg
	entry.Display = cleanDisp
	entry.NoAudio = noAudio
	entry.StopOnClose = cleanStop
	entry.ExtraArgs = strings.TrimSpace(extraArgs)

	err := config.Save(a.paths, a.cfg)
	a.mu.Unlock()
	if err != nil {
		return err
	}

	a.syncCardsOnMain()
	a.setFooter("success", "已保存 "+cleanName)
	return nil
}

func (a *App) bumpPkgOrientRev() {
	a.post(func() {
		a.pkgOrientRev.Set(a.pkgOrientRev.Peek() + 1)
	})
}

func (a *App) clearPackageOrientationCache() {
	a.mu.Lock()
	a.pkgOrientLocks = make(map[string]scrcpy.AppOrientationLock)
	a.runtimeOrientLocks = make(map[string]scrcpy.AppOrientationLock)
	a.orientDeviceKey = ""
	a.mu.Unlock()
	a.bumpPkgOrientRev()
}

func (a *App) hydrateRuntimeOrientationCache(deviceKey string) {
	cleanKey := strings.TrimSpace(deviceKey)
	if cleanKey == "" {
		return
	}
	a.mu.Lock()
	if a.orientDeviceKey == cleanKey {
		a.mu.Unlock()
		return
	}
	prevDeviceKey := a.orientDeviceKey
	a.orientDeviceKey = cleanKey
	if prevDeviceKey != "" && prevDeviceKey != cleanKey && len(a.pkgOrientLocks) > 0 {
		a.pkgOrientLocks = make(map[string]scrcpy.AppOrientationLock)
	}
	next := make(map[string]scrcpy.AppOrientationLock)
	if cachedMap := a.orientCache.Devices[cleanKey]; len(cachedMap) > 0 {
		for pkg, rawVal := range cachedMap {
			k := strings.ToLower(strings.TrimSpace(pkg))
			if !scrcpy.IsValidPackageName(k) {
				continue
			}
			if lock := scrcpy.ParseOrientationLockCacheValue(rawVal); lock != scrcpy.AppOrientUnknown {
				next[k] = lock
			}
		}
	}
	changed := !maps.Equal(a.runtimeOrientLocks, next) || (prevDeviceKey != "" && prevDeviceKey != cleanKey)
	a.runtimeOrientLocks = next
	a.mu.Unlock()
	if changed {
		a.bumpPkgOrientRev()
	}
}

// PackageOrientationStatus reports whether pkg is known to lock portrait via static Android
// launcher activity metadata or runtime observation (cached per device).
func (a *App) PackageOrientationStatus(pkg string) (portraitLocked bool, fromRuntime bool) {
	k := strings.ToLower(strings.TrimSpace(pkg))
	if k == "" {
		return false, false
	}
	a.mu.Lock()
	staticLock := a.pkgOrientLocks[k]
	rtLock := a.runtimeOrientLocks[k]
	a.mu.Unlock()
	if staticLock == scrcpy.AppOrientPortraitLocked {
		return true, false
	}
	if rtLock == scrcpy.AppOrientPortraitLocked {
		return true, true
	}
	return false, false
}

func (a *App) applyRuntimeOrientationLocked(deviceKey, pkgKey string, lock scrcpy.AppOrientationLock) (memChanged bool, cacheDirty bool) {
	if pkgKey == "" || lock == scrcpy.AppOrientUnknown {
		return false, false
	}
	if a.runtimeOrientLocks == nil {
		a.runtimeOrientLocks = make(map[string]scrcpy.AppOrientationLock)
	}
	if prev, exists := a.runtimeOrientLocks[pkgKey]; !exists || prev != lock {
		a.runtimeOrientLocks[pkgKey] = lock
		memChanged = true
	}
	cleanDev := strings.TrimSpace(deviceKey)
	if cleanDev != "" {
		if val := scrcpy.FormatOrientationLockCacheValue(lock); val != "" {
			if a.orientCache.Devices == nil {
				a.orientCache.Devices = make(map[string]map[string]string)
			}
			devMap := a.orientCache.Devices[cleanDev]
			if devMap == nil {
				devMap = make(map[string]string)
				a.orientCache.Devices[cleanDev] = devMap
			}
			if prevVal, exists := devMap[pkgKey]; !exists || prevVal != val {
				devMap[pkgKey] = val
				a.orientCache.UpdatedAt = time.Now().Unix()
				cacheDirty = true
			}
		}
	}
	return memChanged, cacheDirty
}

func (a *App) cloneOrientationCacheLocked() scrcpy.AppOrientationCache {
	cp := scrcpy.AppOrientationCache{
		UpdatedAt: a.orientCache.UpdatedAt,
	}
	if len(a.orientCache.Devices) > 0 {
		cp.Devices = make(map[string]map[string]string, len(a.orientCache.Devices))
		for devKey, pkgMap := range a.orientCache.Devices {
			if len(pkgMap) == 0 {
				continue
			}
			inner := make(map[string]string, len(pkgMap))
			for k, v := range pkgMap {
				inner[k] = v
			}
			cp.Devices[devKey] = inner
		}
	}
	return cp
}

func (a *App) persistOrientationCache() {
	a.orientCacheSaveMu.Lock()
	defer a.orientCacheSaveMu.Unlock()

	a.mu.Lock()
	p := a.paths
	snap := a.cloneOrientationCacheLocked()
	a.mu.Unlock()
	if p == nil {
		return
	}
	_ = scrcpy.SaveAppOrientationCache(p, snap)
}

func (a *App) recordRuntimeOrientationObservation(deviceKey, pkg string, lock scrcpy.AppOrientationLock) {
	cleanPkg := strings.ToLower(strings.TrimSpace(pkg))
	if !scrcpy.IsValidPackageName(cleanPkg) || lock == scrcpy.AppOrientUnknown {
		return
	}
	cleanDev := strings.TrimSpace(deviceKey)

	a.mu.Lock()
	if cleanDev != "" {
		if a.orientDeviceKey != "" && a.orientDeviceKey != cleanDev {
			a.mu.Unlock()
			return
		}
		if a.orientDeviceKey == "" {
			curDev := a.currentDeviceCatalogKeyLocked()
			if curDev == "" || curDev != cleanDev {
				a.mu.Unlock()
				return
			}
			a.orientDeviceKey = cleanDev
		}
	}
	memChanged, cacheDirty := a.applyRuntimeOrientationLocked(cleanDev, cleanPkg, lock)
	a.mu.Unlock()

	if cacheDirty {
		a.persistOrientationCache()
	}
	if memChanged {
		a.bumpPkgOrientRev()
	}
}

func (a *App) markRuntimePortraitLocked(pkg string) {
	clean := strings.TrimSpace(pkg)
	if clean == "" {
		return
	}
	a.mu.Lock()
	deviceKey := a.currentDeviceCatalogKeyLocked()
	if deviceKey == "" {
		deviceKey = a.orientDeviceKey
	}
	memChanged, cacheDirty := a.applyRuntimeOrientationLocked(deviceKey, strings.ToLower(clean), scrcpy.AppOrientPortraitLocked)
	a.mu.Unlock()
	if cacheDirty {
		a.persistOrientationCache()
	}
	if memChanged {
		a.bumpPkgOrientRev()
	}
}

func (a *App) shouldDisableFlexForPortraitCompat(defaults config.DefaultsConfig, appEntry config.AppEntry) bool {
	if !defaults.FlexDisplay || scrcpy.HasFullscreenFlag(appEntry.ExtraArgs) {
		return false
	}
	effDisp := strings.TrimSpace(appEntry.Display)
	if effDisp == "" {
		effDisp = strings.TrimSpace(defaults.Display)
	}
	if !scrcpy.IsLandscapeDisplay(effDisp) {
		return false
	}
	portraitLocked, _ := a.PackageOrientationStatus(appEntry.Package)
	return portraitLocked
}

func (a *App) probeLaunchedAppOrientationAsync(serial, deviceKey, pkg string, sessionDone <-chan struct{}, portraitConflict *atomic.Bool) {
	cleanPkg := strings.TrimSpace(pkg)
	if serial == "" || !scrcpy.IsValidPackageName(cleanPkg) {
		return
	}
	a.mu.Lock()
	disable := a.disableDeviceActions
	runningHook := a.queryRunningOrientHook
	delays := slices.Clone(a.runtimeOrientProbeDelays)
	a.mu.Unlock()
	if disable && runningHook == nil {
		return
	}
	if len(delays) == 0 {
		delays = []time.Duration{2500 * time.Millisecond, 3000 * time.Millisecond}
	}

	pkgKey := strings.ToLower(cleanPkg)
	for _, d := range delays {
		if d > 0 {
			timer := time.NewTimer(d)
			select {
			case <-sessionDone:
				timer.Stop()
				return
			case <-timer.C:
			}
		} else {
			select {
			case <-sessionDone:
				return
			default:
			}
		}

		if a.quitting.Load() || a.SelectedSerial() != serial {
			return
		}
		a.mu.Lock()
		disableNow := a.disableDeviceActions
		hookNow := a.queryRunningOrientHook
		a.mu.Unlock()
		if disableNow && hookNow == nil {
			return
		}

		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		var running map[string]scrcpy.AppOrientationLock
		if hookNow != nil {
			running = hookNow(ctx, serial)
		} else {
			running = scrcpy.QueryRunningActivitiesOrientations(ctx, a.paths, serial)
		}
		cancel()

		if a.quitting.Load() || a.SelectedSerial() != serial {
			return
		}
		lock, ok := running[pkgKey]
		if !ok || lock == scrcpy.AppOrientUnknown {
			continue
		}
		if portraitConflict != nil && portraitConflict.Load() && lock != scrcpy.AppOrientPortraitLocked {
			return
		}
		a.recordRuntimeOrientationObservation(deviceKey, cleanPkg, lock)
		return
	}
}

// SyncAppOrientationLocksAsync fetches launcher screenOrientation policies and live root-activity states
// for configured apps and merges runtime observations with the per-device disk cache.
func (a *App) SyncAppOrientationLocksAsync() {
	a.mu.Lock()
	disable := a.disableDeviceActions
	connected := a.lastDevice.State == scrcpy.StateConnected
	serial := a.selectedSerial
	deviceKey := a.currentDeviceCatalogKeyLocked()
	staticHook := a.queryStaticOrientHook
	runningHook := a.queryRunningOrientHook
	pkgs := make([]string, 0, len(a.cfg.Apps))
	pkgSet := make(map[string]struct{}, len(a.cfg.Apps))
	for _, entry := range a.cfg.Apps {
		clean := strings.TrimSpace(entry.Package)
		if scrcpy.IsValidPackageName(clean) {
			pkgs = append(pkgs, clean)
			pkgSet[strings.ToLower(clean)] = struct{}{}
		}
	}
	a.mu.Unlock()
	if (disable && staticHook == nil && runningHook == nil) || !connected || serial == "" || len(pkgs) == 0 {
		return
	}
	a.hydrateRuntimeOrientationCache(deviceKey)
	if !a.syncingOrientLocks.CompareAndSwap(false, true) {
		return
	}
	defer a.syncingOrientLocks.Store(false)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	var staticLocks map[string]scrcpy.AppOrientationLock
	if staticHook != nil {
		staticLocks = staticHook(ctx, serial, pkgs)
	} else if !disable {
		staticLocks = scrcpy.QueryAppsOrientationLocks(ctx, a.paths, serial, pkgs)
	}

	var runningLocks map[string]scrcpy.AppOrientationLock
	if runningHook != nil {
		runningLocks = runningHook(ctx, serial)
	} else if !disable {
		runningLocks = scrcpy.QueryRunningActivitiesOrientations(ctx, a.paths, serial)
	}

	if a.SelectedSerial() != serial {
		return
	}

	memChanged := false
	cacheDirty := false
	a.mu.Lock()
	if a.selectedSerial != serial || (deviceKey != "" && a.orientDeviceKey != "" && a.orientDeviceKey != deviceKey) {
		a.mu.Unlock()
		return
	}
	if a.pkgOrientLocks == nil {
		a.pkgOrientLocks = make(map[string]scrcpy.AppOrientationLock, len(staticLocks))
	}
	for k, lock := range staticLocks {
		if prev, exists := a.pkgOrientLocks[k]; !exists || prev != lock {
			a.pkgOrientLocks[k] = lock
			memChanged = true
		}
	}
	for k, lock := range runningLocks {
		if lock == scrcpy.AppOrientUnknown {
			continue
		}
		if _, configured := pkgSet[k]; !configured {
			continue
		}
		mc, cd := a.applyRuntimeOrientationLocked(deviceKey, k, lock)
		if mc {
			memChanged = true
		}
		if cd {
			cacheDirty = true
		}
	}
	a.mu.Unlock()

	if cacheDirty {
		a.persistOrientationCache()
	}
	if memChanged {
		a.bumpPkgOrientRev()
	}
}

// EnsureAppOrientationLockAsync resolves launcher orientation lock for pkg lazily when not yet cached.
func (a *App) EnsureAppOrientationLockAsync(pkg string) {
	cleanPkg := strings.TrimSpace(pkg)
	if !scrcpy.IsValidPackageName(cleanPkg) {
		return
	}
	k := strings.ToLower(cleanPkg)
	a.mu.Lock()
	disable := a.disableDeviceActions
	connected := a.lastDevice.State == scrcpy.StateConnected
	serial := a.selectedSerial
	_, cached := a.pkgOrientLocks[k]
	a.mu.Unlock()
	if disable || !connected || serial == "" || cached {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		defer cancel()
		lock := scrcpy.QueryAppOrientationLock(ctx, a.paths, serial, cleanPkg)
		if lock == scrcpy.AppOrientUnknown || a.SelectedSerial() != serial {
			return
		}
		a.mu.Lock()
		if a.pkgOrientLocks == nil {
			a.pkgOrientLocks = make(map[string]scrcpy.AppOrientationLock)
		}
		prev, exists := a.pkgOrientLocks[k]
		a.pkgOrientLocks[k] = lock
		a.mu.Unlock()
		if !exists || prev != lock {
			a.bumpPkgOrientRev()
		}
	}()
}

// SetAppDisplayPreset updates an app's display aspect ratio (or clears to follow-global when baseW/baseH <= 0).
func (a *App) SetAppDisplayPreset(index int, baseW, baseH int) {
	a.mu.Lock()
	if index < 0 || index >= len(a.cfg.Apps) {
		a.mu.Unlock()
		return
	}
	entry := a.cfg.Apps[index]
	defaults := a.cfg.Defaults
	a.mu.Unlock()

	label := strings.TrimSpace(entry.Name)
	if label == "" {
		label = entry.Package
	}

	if baseW <= 0 || baseH <= 0 {
		a.mu.Lock()
		if index < 0 || index >= len(a.cfg.Apps) {
			a.mu.Unlock()
			return
		}
		a.cfg.Apps[index].Display = ""
		err := config.Save(a.paths, a.cfg)
		a.mu.Unlock()
		if err != nil {
			a.setFooter("error", err.Error())
			return
		}
		a.syncCardsOnMain()
		a.setFooter("success", "已将「"+label+"」设为跟随全局比例")
		return
	}

	safeW, safeH, _, hasBounds := scrcpy.TryGetSafeFlexBounds()
	base := strings.TrimSpace(entry.Display)
	if base == "" {
		base = seedCustomDisplayFromGlobal(defaults.Display, safeW, safeH, hasBounds)
	}
	fallbackDPI := scrcpy.DefaultDisplayDPI
	if fbSpec, ok := scrcpy.ParseDisplaySpec(defaults.Display); ok && fbSpec.DPI > 0 {
		fallbackDPI = fbSpec.DPI
	} else if curSpec, ok := scrcpy.ParseDisplaySpec(base); ok && curSpec.DPI > 0 {
		fallbackDPI = curSpec.DPI
	}
	newDisp := scrcpy.ApplyDisplayRatioInBounds(base, baseW, baseH, safeW, safeH, scrcpy.DefaultWindowScale, fallbackDPI)

	a.mu.Lock()
	if index < 0 || index >= len(a.cfg.Apps) {
		a.mu.Unlock()
		return
	}
	a.cfg.Apps[index].Display = newDisp
	err := config.Save(a.paths, a.cfg)
	a.mu.Unlock()
	if err != nil {
		a.setFooter("error", err.Error())
		return
	}
	a.syncCardsOnMain()

	presetLabel := scrcpy.FormatAspectRatio(baseW, baseH)
	for _, r := range displayRatioPresets {
		if r.baseW == baseW && r.baseH == baseH {
			presetLabel = r.label
			break
		}
	}
	msg := fmt.Sprintf("已将「%s」设为 %s（%s）", label, presetLabel, newDisp)
	if baseW > baseH {
		if portraitLocked, _ := a.PackageOrientationStatus(entry.Package); portraitLocked {
			msg += "（锁竖屏·横屏将自动防闪烁）"
		}
	}
	a.setFooter("success", msg)
}

// DeleteApp removes the app entry at index and persists data/apps.json.
func (a *App) DeleteApp(index int) error {
	a.mu.Lock()
	if index < 0 || index >= len(a.cfg.Apps) {
		a.mu.Unlock()
		return errors.New("无效的应用索引。")
	}
	name := a.cfg.Apps[index].Name
	if name == "" {
		name = a.cfg.Apps[index].Package
	}
	a.cfg.Apps = slices.Delete(a.cfg.Apps, index, index+1)
	err := config.Save(a.paths, a.cfg)
	a.mu.Unlock()
	if err != nil {
		return err
	}

	a.syncCardsOnMain()
	a.setFooter("info", "已删除 "+name)
	return nil
}

// MoveApp moves the card at index by delta (-1 or +1) and persists data/apps.json.
func (a *App) MoveApp(index, delta int) error {
	a.mu.Lock()
	target := index + delta
	if index < 0 || index >= len(a.cfg.Apps) || target < 0 || target >= len(a.cfg.Apps) {
		a.mu.Unlock()
		return nil
	}
	a.cfg.Apps[index], a.cfg.Apps[target] = a.cfg.Apps[target], a.cfg.Apps[index]
	err := config.Save(a.paths, a.cfg)
	a.mu.Unlock()
	if err != nil {
		return err
	}

	a.syncCardsOnMain()
	return nil
}

// MoveAppTo moves the app entry at fromIndex to toIndex and persists data/apps.json.
func (a *App) MoveAppTo(fromIndex, toIndex int) error {
	a.mu.Lock()
	n := len(a.cfg.Apps)
	if fromIndex < 0 || fromIndex >= n || toIndex < 0 || toIndex >= n || fromIndex == toIndex {
		a.mu.Unlock()
		return nil
	}
	entry := a.cfg.Apps[fromIndex]
	a.cfg.Apps = slices.Delete(a.cfg.Apps, fromIndex, fromIndex+1)
	a.cfg.Apps = slices.Insert(a.cfg.Apps, toIndex, entry)
	err := config.Save(a.paths, a.cfg)
	a.mu.Unlock()
	if err != nil {
		return err
	}

	a.syncCardsOnMain()
	return nil
}

func (a *App) cardByKey(key string) (AppCard, bool) {
	for _, card := range a.cards.Peek() {
		if card.Key == key {
			return card, true
		}
	}
	return AppCard{}, false
}

func (a *App) cardIndexByKey(key string) int {
	if card, ok := a.cardByKey(key); ok {
		return card.Index
	}
	return -1
}

// FetchAppIconAsync clears any custom icon override for index and fetches from phone via ADB.
func (a *App) FetchAppIconAsync(index int) {
	a.mu.Lock()
	if index < 0 || index >= len(a.cfg.Apps) {
		a.mu.Unlock()
		return
	}
	entry := &a.cfg.Apps[index]
	if entry.Icon != "" {
		entry.Icon = ""
		_ = config.Save(a.paths, a.cfg)
	}
	pkg := strings.TrimSpace(entry.Package)
	name := strings.TrimSpace(entry.Name)
	if name == "" {
		name = pkg
	}
	a.mu.Unlock()

	a.setFooter("info", "正在从手机获取图标："+name+"...")
	go a.fetchMissingIconsAsync([]string{pkg}, true)
}

// PickAppIconAsync opens a native file picker on a background goroutine to set a custom card icon.
func (a *App) PickAppIconAsync(index int) {
	a.mu.Lock()
	if index < 0 || index >= len(a.cfg.Apps) {
		a.mu.Unlock()
		return
	}
	appEntry := a.cfg.Apps[index]
	win := a.win
	a.mu.Unlock()

	titleName := strings.TrimSpace(appEntry.Name)
	if titleName == "" {
		titleName = appEntry.Package
	}

	go func() {
		selected, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent: win,
			Title:  "选择应用图标 - " + titleName,
			Filters: []mygo.FileFilter{
				{Name: "图片或图标", Extensions: []string{"png", "jpg", "jpeg", "bmp", "webp"}},
			},
		})
		if err != nil || len(selected) == 0 || selected[0] == "" {
			return
		}
		a.assignCustomIcon(index, appEntry, selected[0])
	}()
}

func (a *App) assignCustomIcon(index int, appEntry config.AppEntry, sourceFile string) {
	storedName, err := scrcpy.SaveCustomIconFromFile(a.paths, appEntry, sourceFile)
	if err != nil {
		a.setFooter("error", err.Error())
		return
	}

	titleName := strings.TrimSpace(appEntry.Name)
	if titleName == "" {
		titleName = appEntry.Package
	}

	a.mu.Lock()
	if index >= 0 && index < len(a.cfg.Apps) {
		a.cfg.Apps[index].Icon = storedName
		_ = config.Save(a.paths, a.cfg)
	}
	a.mu.Unlock()

	a.syncCardsOnMain()
	a.setFooter("success", "已更新图标："+titleName)
}

// ResetAppIcon removes the cached/custom icon inside data/icons and reverts to the monogram badge.
func (a *App) ResetAppIcon(index int) {
	a.mu.Lock()
	if index < 0 || index >= len(a.cfg.Apps) {
		a.mu.Unlock()
		return
	}
	appEntry := a.cfg.Apps[index]
	a.mu.Unlock()

	scrcpy.ResetAppIcon(a.paths, appEntry)

	titleName := strings.TrimSpace(appEntry.Name)
	if titleName == "" {
		titleName = appEntry.Package
	}

	a.mu.Lock()
	if index >= 0 && index < len(a.cfg.Apps) {
		pkg := strings.TrimSpace(a.cfg.Apps[index].Package)
		if pkg != "" {
			a.autoIconAttempted[strings.ToLower(pkg)] = true
		}
		a.cfg.Apps[index].Icon = ""
		_ = config.Save(a.paths, a.cfg)
	}
	a.mu.Unlock()

	a.syncCardsOnMain()
	a.setFooter("info", "已恢复默认徽章："+titleName)
}

// ToggleDefaultScreenOff toggles the default TurnScreenOff (-S) setting and persists data/apps.json.
func (a *App) ToggleDefaultScreenOff() error {
	a.mu.Lock()
	a.cfg.Defaults.TurnScreenOff = !a.cfg.Defaults.TurnScreenOff
	next := a.cfg.Defaults.TurnScreenOff
	err := config.Save(a.paths, a.cfg)
	a.mu.Unlock()
	if err != nil {
		a.setFooter("error", "保存息屏默认开关失败："+err.Error())
		return err
	}
	a.post(func() {
		a.turnScreenOff.Set(next)
	})
	if next {
		a.setFooter("success", "已开启默认息屏启动 (-S)")
	} else {
		a.setFooter("info", "已关闭默认息屏启动")
	}
	return nil
}

// CycleTheme cycles theme preference (system -> light -> dark -> system) and persists data/apps.json.
func (a *App) CycleTheme() error {
	a.mu.Lock()
	cur := strings.ToLower(strings.TrimSpace(a.cfg.Defaults.Theme))
	var next, label string
	switch cur {
	case "light":
		next, label = "dark", "深色"
	case "dark":
		next, label = "system", "跟随系统"
	default:
		next, label = "light", "浅色"
	}
	a.cfg.Defaults.Theme = next
	config.Normalize(a.cfg)
	themeSource := ToThemeSource(a.cfg.Defaults.Theme)
	err := config.Save(a.paths, a.cfg)
	a.mu.Unlock()
	if err != nil {
		a.setFooter("error", "切换主题失败："+err.Error())
		return err
	}
	a.post(func() {
		a.themeMode.Set(next)
	})
	if mygo.App.IsReady() {
		mygo.Theme.SetSource(themeSource)
	}
	a.setFooter("info", "主题外观："+label)
	return nil
}

// SaveSettings persists defaults and updates MyGo appearance preference.
func (a *App) SaveSettings(defaults config.DefaultsConfig) error {
	a.mu.Lock()
	a.cfg.Defaults = defaults
	config.Normalize(a.cfg)
	themeSource := ToThemeSource(a.cfg.Defaults.Theme)
	turnOff := a.cfg.Defaults.TurnScreenOff
	themeMode := a.cfg.Defaults.Theme
	floatingMode := a.cfg.Defaults.FloatingBarMode
	globalHotkey := a.cfg.Defaults.GlobalHotkey
	connected := a.lastDevice.State == scrcpy.StateConnected
	serial := a.selectedSerial
	forward := a.cfg.Defaults.ForwardNotifications
	unread := a.unreadRegularCount
	disableActions := a.disableDeviceActions
	err := config.Save(a.paths, a.cfg)
	a.mu.Unlock()
	if err != nil {
		return err
	}

	a.post(func() {
		a.turnScreenOff.Set(turnOff)
		a.themeMode.Set(themeMode)
		a.floatingBarMode.Set(floatingMode)
		a.globalHotkey.Set(globalHotkey)
	})
	if mygo.App.IsReady() {
		mygo.Theme.SetSource(themeSource)
	}
	a.SyncFloatingBarVisibility()
	a.syncKeepUnlocked()
	if hkErr := a.ApplyGlobalHotkey(globalHotkey); hkErr != nil {
		a.setFooter("error", hkErr.Error())
		return nil
	}
	a.ensureNotificationWatcher(connected, serial)
	a.ensureMediaSyncWatcher(connected, serial)
	if connected && forward {
		a.updateUnreadBadges(unread)
		if !disableActions {
			go a.syncNotificationsBaselineAsync(serial)
		}
	} else {
		a.updateUnreadBadges(0)
	}
	a.setFooter("success", "全局设置已保存")
	return nil
}

func (a *App) applyNotificationsSnapshot(serial string, items []scrcpy.DeviceNotification, allowForward bool) {
	itemsCopy := slices.Clone(items)

	a.mu.Lock()
	connected := a.lastDevice.State == scrcpy.StateConnected
	if a.dismissedNotifs == nil {
		a.dismissedNotifs = make(map[string]string)
	}
	present := make(map[string]bool, len(itemsCopy))
	visibleItems := make([]scrcpy.DeviceNotification, 0, len(itemsCopy))
	for _, n := range itemsCopy {
		k := notifIdentityKey(n)
		fp := notifFingerprint(n)
		present[k] = true
		if dismissedFP, dismissed := a.dismissedNotifs[k]; dismissed {
			if dismissedFP == fp {
				continue
			}
			delete(a.dismissedNotifs, k)
		}
		visibleItems = append(visibleItems, n)
	}
	if connected || len(itemsCopy) > 0 {
		for k := range a.dismissedNotifs {
			if !present[k] {
				delete(a.dismissedNotifs, k)
			}
		}
	}

	a.lastVisibleNotifs = slices.Clone(visibleItems)
	newlyArrived, regularCount := a.notifState.Apply(serial, visibleItems)
	a.unreadRegularCount = regularCount
	a.lastNotifSyncAt = time.Now()
	forwardEnabled := a.cfg.Defaults.ForwardNotifications
	silent := a.cfg.Defaults.SilentNotifications || a.lastDND
	appsCopy := slices.Clone(a.cfg.Apps)
	catalogCopy := slices.Clone(a.catalogItems)
	disableActions := a.disableDeviceActions
	var missingNotifPkgs []string
	if connected && !disableActions && strings.TrimSpace(serial) != "" {
		seenMissing := make(map[string]struct{}, len(visibleItems))
		for _, n := range visibleItems {
			if n.IsSystem {
				continue
			}
			pkg := strings.TrimSpace(n.Package)
			if !scrcpy.IsValidPackageName(pkg) {
				continue
			}
			key := strings.ToLower(pkg)
			if _, ok := seenMissing[key]; ok {
				continue
			}
			seenMissing[key] = struct{}{}
			if a.catalogIconAttempted[key] {
				continue
			}
			if scrcpy.ResolveAnyIconPath(a.paths, config.AppEntry{Package: pkg}) == "" {
				missingNotifPkgs = append(missingNotifPkgs, pkg)
			}
		}
	}
	a.mu.Unlock()

	snap := slices.Clone(visibleItems)
	a.post(func() {
		a.notifications.Set(snap)
	})

	badgeCount := 0
	if connected && forwardEnabled {
		badgeCount = regularCount
	}
	a.updateUnreadBadges(badgeCount)

	if len(missingNotifPkgs) > 0 {
		go a.fetchNotificationIconsAsync(serial, missingNotifPkgs)
	}

	if allowForward && connected && forwardEnabled && len(newlyArrived) > 0 {
		if spec, ok := BuildDesktopToastSpecWithCatalog(newlyArrived, appsCopy, catalogCopy, a.paths, silent); ok {
			a.showDesktopNotification(spec)
		}
	}
}

func (a *App) hideNotificationLocally(n scrcpy.DeviceNotification) (badgeCount int) {
	targetKey := notifIdentityKey(n)
	targetFP := notifFingerprint(n)
	fallback := a.notifications.Peek()

	a.mu.Lock()
	if a.dismissedNotifs == nil {
		a.dismissedNotifs = make(map[string]string)
	}
	a.dismissedNotifs[targetKey] = targetFP

	base := a.lastVisibleNotifs
	if len(base) == 0 && len(fallback) > 0 {
		base = fallback
	}
	remaining := make([]scrcpy.DeviceNotification, 0, len(base))
	regularCount := 0
	for _, it := range base {
		if notifIdentityKey(it) == targetKey {
			continue
		}
		remaining = append(remaining, it)
		if !it.IsOngoing {
			regularCount++
		}
	}
	a.lastVisibleNotifs = slices.Clone(remaining)
	a.unreadRegularCount = regularCount
	connected := a.lastDevice.State == scrcpy.StateConnected
	forwardEnabled := a.cfg.Defaults.ForwardNotifications
	a.mu.Unlock()

	snap := slices.Clone(remaining)
	a.post(func() {
		a.notifications.Set(snap)
	})
	if connected && forwardEnabled {
		badgeCount = regularCount
	}
	a.updateUnreadBadges(badgeCount)
	return badgeCount
}

// DismissNotificationAsync removes a notification locally and attempts to cancel (or snooze) it on the connected phone via ADB.
func (a *App) DismissNotificationAsync(n scrcpy.DeviceNotification) {
	a.hideNotificationLocally(n)
	if n.IsOngoing || strings.TrimSpace(n.Key) == "" {
		a.setFooter("info", "已在桌面隐藏通知")
		return
	}

	a.mu.Lock()
	serial := a.selectedSerial
	disable := a.disableDeviceActions
	hook := a.dismissNotifHook
	a.mu.Unlock()

	if hook != nil {
		if err := hook(serial, n.Key); err != nil {
			a.setFooter("info", "已在桌面隐藏（手机侧清除不可用）")
		} else {
			a.setFooter("info", "已清除手机通知")
		}
		if disable {
			return
		}
	}
	if disable {
		a.setFooter("info", "已清除手机通知")
		return
	}

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		usedSnooze, err := scrcpy.DismissNotifications(ctx, a.paths, serial, []string{n.Key})
		if err != nil {
			a.setFooter("info", "已在桌面隐藏（手机侧清除不可用）")
			return
		}
		if usedSnooze {
			a.setFooter("info", "已暂隐手机通知（系统限制直接清除）")
			return
		}
		a.setFooter("info", "已清除手机通知")
	}()
}

// ClearAllNotificationsAsync clears all visible non-ongoing notifications locally and cancels (or snoozes) them on the phone.
func (a *App) ClearAllNotificationsAsync() {
	fallback := a.notifications.Peek()

	a.mu.Lock()
	if a.dismissedNotifs == nil {
		a.dismissedNotifs = make(map[string]string)
	}
	base := a.lastVisibleNotifs
	if len(base) == 0 && len(fallback) > 0 {
		base = fallback
	}
	remaining := make([]scrcpy.DeviceNotification, 0, len(base))
	var keys []string
	cleared := 0
	for _, it := range base {
		if it.IsOngoing {
			remaining = append(remaining, it)
			continue
		}
		a.dismissedNotifs[notifIdentityKey(it)] = notifFingerprint(it)
		cleared++
		if k := strings.TrimSpace(it.Key); k != "" {
			keys = append(keys, k)
		}
	}
	a.lastVisibleNotifs = slices.Clone(remaining)
	a.unreadRegularCount = 0
	serial := a.selectedSerial
	disable := a.disableDeviceActions
	hook := a.dismissNotifHook
	a.mu.Unlock()

	snap := slices.Clone(remaining)
	a.post(func() {
		a.notifications.Set(snap)
	})
	a.updateUnreadBadges(0)

	if cleared == 0 {
		return
	}
	if len(keys) == 0 {
		a.setFooter("info", "已清空桌面通知列表")
		return
	}

	if hook != nil {
		var hookErr error
		for _, k := range keys {
			if err := hook(serial, k); err != nil && hookErr == nil {
				hookErr = err
			}
		}
		if hookErr != nil {
			a.setFooter("info", "已在桌面清空（部分通知手机侧清除不可用）")
		} else {
			a.setFooter("info", "已清除全部手机通知")
		}
		if disable {
			return
		}
	}
	if disable {
		a.setFooter("info", "已清除全部手机通知")
		return
	}

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		defer cancel()
		usedSnooze, err := scrcpy.DismissNotifications(ctx, a.paths, serial, keys)
		if err != nil {
			a.setFooter("info", "已在桌面清空（手机侧清除不可用）")
			return
		}
		if usedSnooze {
			a.setFooter("info", "已暂隐全部手机通知（系统限制直接清除）")
			return
		}
		a.setFooter("info", "已清除全部手机通知")
	}()
}

// InvokeNotificationActionAsync triggers a notification's own declared Notification.Action on the connected phone,
// falling back to expanding main-screen notifications when RemoteInput or OEM policies prevent direct invocation.
func (a *App) InvokeNotificationActionAsync(n scrcpy.DeviceNotification, act scrcpy.NotificationAction, onOpenMain func()) {
	title := strings.TrimSpace(act.Title)
	if title == "" {
		title = "快捷操作"
	}
	if strings.TrimSpace(n.Key) == "" || !act.HasPendingIntent {
		a.setFooter("info", fmt.Sprintf("「%s」需要在手机主屏操作，正在展开通知栏", title))
		if onOpenMain != nil {
			a.post(onOpenMain)
		}
		a.LaunchNotifications()
		return
	}

	a.mu.Lock()
	serial := a.selectedSerial
	connected := a.lastDevice.State == scrcpy.StateConnected
	disable := a.disableDeviceActions
	hook := a.invokeNotifActionHook
	a.mu.Unlock()

	if !connected && hook == nil {
		a.setFooter("error", "请先连接手机后再执行通知操作")
		return
	}

	handleResult := func(res scrcpy.ActionInvokeResult, err error) {
		switch {
		case err == nil && res == scrcpy.ActionInvoked:
			a.setFooter("success", "已执行："+title)
			if !disable && hook == nil {
				go func() {
					time.Sleep(350 * time.Millisecond)
					a.RefreshNotificationsAsync()
				}()
			}
		case res == scrcpy.ActionNeedsRemoteInput:
			a.setFooter("info", fmt.Sprintf("「%s」需要输入内容，正在展开主屏通知栏", title))
			if onOpenMain != nil {
				a.post(onOpenMain)
			}
			a.LaunchNotifications()
		default:
			a.setFooter("info", fmt.Sprintf("系统限制后台触发「%s」，正在展开主屏通知栏", title))
			if onOpenMain != nil {
				a.post(onOpenMain)
			}
			a.LaunchNotifications()
		}
	}

	if hook != nil {
		res, err := hook(serial, n.Key, act.Index)
		handleResult(res, err)
		return
	}
	if disable {
		handleResult(scrcpy.ActionInvoked, nil)
		return
	}

	a.setFooter("info", "正在执行「"+title+"」...")
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		res, err := scrcpy.InvokeNotificationAction(ctx, a.paths, serial, n.Key, act.Index)
		handleResult(res, err)
	}()
}

// CopyNotificationText copies notification title and body text to the system clipboard.
func (a *App) CopyNotificationText(title, body string) {
	t := strings.TrimSpace(title)
	b := strings.TrimSpace(body)
	var text string
	switch {
	case t != "" && b != "" && t != b:
		text = t + "\n" + b
	case b != "":
		text = b
	default:
		text = t
	}
	if text == "" {
		return
	}

	a.mu.Lock()
	hook := a.copyTextHook
	a.mu.Unlock()

	if hook != nil {
		if err := hook(text); err != nil {
			a.setFooter("error", "复制通知内容失败："+err.Error())
			return
		}
		a.setFooter("success", "已复制通知内容")
		return
	}
	if mygo.App.IsReady() {
		mygo.Clipboard.WriteText(text)
		a.setFooter("success", "已复制通知内容")
		return
	}
	a.setFooter("error", "复制失败：剪贴板不可用")
}

func (a *App) resetNotificationTracking() {
	a.mu.Lock()
	a.notifState.Reset("")
	a.lastVisibleNotifs = nil
	a.dismissedNotifs = make(map[string]string)
	a.unreadRegularCount = 0
	a.lastDesktopToast = nil
	a.lastNotifSyncAt = time.Time{}
	a.permHintNotifiedSessions = make(map[int64]bool)
	a.lastPermHintToast = nil
	isPermFlyout := a.floatingFlyoutKindCur == "perm-hint"
	a.mu.Unlock()

	a.post(func() {
		a.notifications.Set(nil)
		a.permHint.Set(nil)
	})
	if isPermFlyout {
		a.CloseFloatingFlyout()
	}
	a.updateUnreadBadges(0)
}

func (a *App) updateUnreadBadges(count int) {
	if count < 0 {
		count = 0
	}
	a.mu.Lock()
	a.unreadRegularCount = count
	tray := a.tray
	basePNG := a.trayIconPNG
	badgedPNG := a.trayBadgedPNG
	prevShown := a.trayBadgeShown
	hook := a.badgeCountHook
	a.mu.Unlock()

	if hook != nil {
		hook(count)
	}
	if mygo.App.IsReady() {
		mygo.App.SetBadgeCount(count)
	}

	wantBadge := count > 0 && len(badgedPNG) > 0
	if tray != nil && wantBadge != prevShown {
		if wantBadge {
			if err := tray.SetIcon(badgedPNG, false); err == nil {
				a.mu.Lock()
				a.trayBadgeShown = true
				a.mu.Unlock()
			}
		} else if len(basePNG) > 0 {
			if err := tray.SetIcon(basePNG, false); err == nil {
				a.mu.Lock()
				a.trayBadgeShown = false
				a.mu.Unlock()
			}
		}
	}
	a.updateTrayTooltip()
}

func (a *App) showDesktopNotification(spec DesktopToastSpec) {
	specCopy := spec
	a.mu.Lock()
	a.lastDesktopToast = &specCopy
	hook := a.desktopNotifyHook
	disableActions := a.disableDeviceActions
	fallbackPNG := a.trayIconPNG
	a.mu.Unlock()

	if hook != nil {
		hook(spec)
		return
	}
	if disableActions || !mygo.App.IsReady() {
		return
	}

	imgBytes := scrcpy.LoadIconAsPNG(spec.IconPath)
	if len(imgBytes) == 0 {
		imgBytes = fallbackPNG
	}
	n := mygo.NewNotification(mygo.NotificationOptions{
		ID:     desktopNotifID,
		Title:  spec.Title,
		Body:   spec.Body,
		Silent: spec.Silent,
		Image:  imgBytes,
	})
	_ = n.Show()
}

// HandleDesktopNotificationClick routes clicks on desktop toast notifications to the target app
// (focusing an existing window or opening a new adapted virtual display) or to the notification panel.
func (a *App) HandleDesktopNotificationClick(id string) {
	if id == permHintNotifID {
		a.mu.Lock()
		hint := a.lastPermHintToast
		a.mu.Unlock()
		a.DismissActivityBlockedHint()
		if hint != nil && scrcpy.IsValidPackageName(hint.Package) {
			a.OpenAppPermissions(hint.Package, hint.Label)
		}
		return
	}
	if id != desktopNotifID {
		return
	}
	a.mu.Lock()
	spec := a.lastDesktopToast
	a.mu.Unlock()

	if spec == nil || spec.OpenPanel || spec.Target == nil {
		a.ShowAndFocus()
		a.OpenControlCenter(1)
		return
	}
	a.LaunchNotificationApp(*spec.Target)
}

func (a *App) syncNotificationsBaselineAsync(serial string) {
	if strings.TrimSpace(serial) == "" {
		return
	}
	if !a.fetchingNotifs.CompareAndSwap(false, true) {
		return
	}
	defer a.fetchingNotifs.Store(false)

	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	items, err := scrcpy.QueryNotifications(ctx, a.paths, serial)
	if err == nil && a.SelectedSerial() == serial {
		a.applyNotificationsSnapshot(serial, items, false)
	}
}

func (a *App) syncNotificationsFromEvent(ctx context.Context, serial string) bool {
	if ctx.Err() != nil || strings.TrimSpace(serial) == "" {
		return true
	}
	if !a.fetchingNotifs.CompareAndSwap(false, true) {
		return false
	}
	defer a.fetchingNotifs.Store(false)

	qCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	items, err := scrcpy.QueryNotifications(qCtx, a.paths, serial)
	if err == nil && a.SelectedSerial() == serial {
		a.applyNotificationsSnapshot(serial, items, true)
	}
	return true
}

func (a *App) ensureNotificationWatcher(connected bool, serial string) {
	a.mu.Lock()
	forwardEnabled := a.cfg.Defaults.ForwardNotifications
	disableActions := a.disableDeviceActions
	a.mu.Unlock()

	want := connected && strings.TrimSpace(serial) != "" && !disableActions

	a.notifWatchMu.Lock()
	defer a.notifWatchMu.Unlock()

	if !want {
		if a.notifWatchCancel != nil {
			a.notifWatchCancel()
			a.notifWatchCancel = nil
			a.notifWatchSerial = ""
			a.notifWatchForward = false
		}
		return
	}

	if a.notifWatchCancel != nil && a.notifWatchSerial == serial && a.notifWatchForward == forwardEnabled {
		return
	}
	if a.notifWatchCancel != nil {
		a.notifWatchCancel()
	}

	ctx, cancel := context.WithCancel(context.Background())
	a.notifWatchCancel = cancel
	a.notifWatchSerial = serial
	a.notifWatchForward = forwardEnabled
	go a.runNotificationWatcher(ctx, serial, forwardEnabled)
}

func (a *App) runNotificationWatcher(ctx context.Context, serial string, forwardEnabled bool) {
	eventCh := make(chan struct{}, 1)
	powerLockCh := make(chan struct{}, 1)

	// Stream Android notification and power/lock events in a reconnect loop with backoff.
	go func() {
		backoff := 3 * time.Second
		for {
			if ctx.Err() != nil {
				return
			}
			started := time.Now()
			_ = scrcpy.WatchDeviceEvents(ctx, a.paths, serial, scrcpy.DeviceEventCallbacks{
				WatchNotifications: forwardEnabled,
				OnNotification: func() {
					select {
					case eventCh <- struct{}{}:
					default:
					}
				},
				OnPowerLock: func() {
					select {
					case powerLockCh <- struct{}{}:
					default:
					}
				},
				OnActivityLaunchBlocked: func(pkg string) {
					a.HandleActivityLaunchBlocked(serial, pkg)
				},
			})
			if ctx.Err() != nil {
				return
			}
			if time.Since(started) > 5*time.Second {
				a.RefreshDeviceAsync(false)
			}
			if time.Since(started) > 10*time.Second {
				backoff = 3 * time.Second
			} else if backoff < 15*time.Second {
				backoff += 3 * time.Second
			}
			t := time.NewTimer(backoff)
			select {
			case <-ctx.Done():
				t.Stop()
				return
			case <-t.C:
			}
		}
	}()

	var (
		debounce           *time.Timer
		debounceC          <-chan time.Time
		powerLockDebounce  *time.Timer
		powerLockDebounceC <-chan time.Time
		reconcile          *time.Ticker
		reconcileC         <-chan time.Time
	)
	if forwardEnabled {
		reconcile = time.NewTicker(30 * time.Second)
		reconcileC = reconcile.C
		defer reconcile.Stop()
	}

	armTimer := func(timer **time.Timer, ch *<-chan time.Time, d time.Duration) {
		if *timer == nil {
			*timer = time.NewTimer(d)
			*ch = (*timer).C
		} else {
			if !(*timer).Stop() {
				select {
				case <-(*timer).C:
				default:
				}
			}
			(*timer).Reset(d)
			*ch = (*timer).C
		}
	}

	const minEventSyncGap = 1500 * time.Millisecond
	var lastEventSync time.Time

	for {
		select {
		case <-ctx.Done():
			if debounce != nil {
				debounce.Stop()
			}
			if powerLockDebounce != nil {
				powerLockDebounce.Stop()
			}
			return
		case <-eventCh:
			armTimer(&debounce, &debounceC, 450*time.Millisecond)
		case <-debounceC:
			debounceC = nil
			if !lastEventSync.IsZero() {
				if wait := minEventSyncGap - time.Since(lastEventSync); wait > 0 {
					armTimer(&debounce, &debounceC, wait)
					continue
				}
			}
			if !a.syncNotificationsFromEvent(ctx, serial) {
				armTimer(&debounce, &debounceC, 300*time.Millisecond)
			} else {
				lastEventSync = time.Now()
			}
		case <-powerLockCh:
			armTimer(&powerLockDebounce, &powerLockDebounceC, 250*time.Millisecond)
		case <-powerLockDebounceC:
			powerLockDebounceC = nil
			if !a.RefreshPowerLockStateAsync() {
				armTimer(&powerLockDebounce, &powerLockDebounceC, 300*time.Millisecond)
			}
		case <-reconcileC:
			a.mu.Lock()
			lastSync := a.lastNotifSyncAt
			connected := a.lastDevice.State == scrcpy.StateConnected && a.selectedSerial == serial
			a.mu.Unlock()
			if connected && (lastSync.IsZero() || time.Since(lastSync) >= 25*time.Second) {
				_ = a.syncNotificationsFromEvent(ctx, serial)
			}
		}
	}
}

// BuildRuntimeRows merges installed runtime versions and fetched GitHub releases sorted newest-first.
func (a *App) BuildRuntimeRows(upstream []runtime.UpstreamRelease) []RuntimeRow {
	active := runtime.ActiveVersion(a.paths)
	installed := runtime.ListInstalledVersions(a.paths)
	installedSet := make(map[string]bool, len(installed))
	byTag := make(map[string]*RuntimeRow, len(installed)+len(upstream))

	for _, tag := range installed {
		key := strings.ToLower(tag)
		installedSet[key] = true
		byTag[key] = &RuntimeRow{
			Tag:         tag,
			IsInstalled: true,
			IsActive:    strings.EqualFold(tag, active),
		}
	}

	for i := range upstream {
		rel := upstream[i]
		key := strings.ToLower(rel.TagName)
		if existing, ok := byTag[key]; ok {
			relCopy := rel
			existing.Release = &relCopy
		} else {
			relCopy := rel
			byTag[key] = &RuntimeRow{
				Tag:         rel.TagName,
				IsInstalled: installedSet[key],
				IsActive:    strings.EqualFold(rel.TagName, active),
				Release:     &relCopy,
			}
		}
	}

	rows := make([]RuntimeRow, 0, len(byTag))
	for _, r := range byTag {
		rows = append(rows, *r)
	}
	slices.SortFunc(rows, func(x, y RuntimeRow) int {
		return runtime.CompareVersionTagsDesc(x.Tag, y.Tag)
	})
	return rows
}

// SetActiveRuntimeVersion writes runtime/active.txt and updates UI + footer.
func (a *App) SetActiveRuntimeVersion(tag string) error {
	if !runtime.SetActiveVersion(a.paths, tag) {
		return errors.New(`切换失败，请确认 runtime\` + tag + `\scrcpy.exe 存在。`)
	}
	clean := strings.TrimSpace(tag)
	a.post(func() { a.activeVersion.Set(clean) })
	a.setFooter("success", "已切换上游版本为 "+clean)
	a.RefreshDeviceAsync(true)
	return nil
}

// DeleteRuntimeVersion deletes a non-active runtime/<tag> directory.
func (a *App) DeleteRuntimeVersion(tag string) error {
	if err := runtime.DeleteInstalledVersion(a.paths, tag); err != nil {
		return err
	}
	a.setFooter("info", "已删除本地版本 "+strings.TrimSpace(tag))
	return nil
}

// OpenRootDir opens the launcher root folder in Explorer.
func (a *App) OpenRootDir() {
	if err := mygo.Shell.OpenPath(a.paths.RootDir()); err != nil {
		a.setFooter("error", "打开目录失败："+err.Error())
	}
}

// OpenRuntimeDir ensures runtime/ exists and opens it in Explorer.
func (a *App) OpenRuntimeDir() {
	dir := a.paths.RuntimeDir()
	_ = os.MkdirAll(dir, 0o755)
	if err := mygo.Shell.OpenPath(dir); err != nil {
		a.setFooter("error", "打开 runtime 目录失败："+err.Error())
	}
}

// OpenExternalURL opens a validated http/https URL in the system browser.
func (a *App) OpenExternalURL(rawURL string) {
	trimmed := strings.TrimSpace(rawURL)
	if !strings.HasPrefix(trimmed, "https://") && !strings.HasPrefix(trimmed, "http://") {
		return
	}
	_ = mygo.Shell.OpenExternal(trimmed)
}

func (a *App) resolveStartMenuShortcutPath() (string, error) {
	a.mu.Lock()
	override := strings.TrimSpace(a.startMenuShortcutPathOverride)
	a.mu.Unlock()
	if override != "" {
		return override, nil
	}
	return defaultStartMenuShortcutPath()
}

// StartMenuShortcutExists reports whether the Windows Start Menu shortcut currently exists.
func (a *App) StartMenuShortcutExists() bool {
	if !startMenuShortcutSupported() {
		return false
	}
	lnkPath, err := a.resolveStartMenuShortcutPath()
	if err != nil {
		return false
	}
	return startMenuShortcutExists(lnkPath)
}

// InstallStartMenuShortcut creates or updates the Start Menu .lnk pointing at ScrcpyApps.exe.
func (a *App) InstallStartMenuShortcut(ctx context.Context) (string, error) {
	if !startMenuShortcutSupported() {
		return "", errors.New("开始菜单快捷方式仅支持 Windows。")
	}
	lnkPath, err := a.resolveStartMenuShortcutPath()
	if err != nil {
		return "", err
	}

	targetExe := ""
	if exePath, exeErr := os.Executable(); exeErr == nil && strings.EqualFold(filepath.Base(exePath), "ScrcpyApps.exe") {
		if info, statErr := os.Stat(exePath); statErr == nil && !info.IsDir() {
			targetExe = exePath
		}
	}
	if targetExe == "" {
		targetExe = filepath.Join(a.paths.RootDir(), "ScrcpyApps.exe")
	}

	a.mu.Lock()
	allowMissingExe := a.disableDeviceActions && strings.TrimSpace(a.startMenuShortcutPathOverride) != ""
	a.mu.Unlock()
	if !allowMissingExe {
		if info, statErr := os.Stat(targetExe); statErr != nil || info.IsDir() {
			return "", errors.New("未找到 ScrcpyApps.exe，请先构建便携程序后再创建快捷方式。")
		}
	}

	workDir := filepath.Dir(targetExe)
	if err := createOrUpdateStartMenuShortcut(ctx, lnkPath, targetExe, workDir, "ScrcpyApps"); err != nil {
		return "", err
	}
	return lnkPath, nil
}

// RemoveStartMenuShortcut removes the Windows Start Menu shortcut if present.
func (a *App) RemoveStartMenuShortcut() error {
	if !startMenuShortcutSupported() {
		return nil
	}
	lnkPath, err := a.resolveStartMenuShortcutPath()
	if err != nil {
		return err
	}
	return removeStartMenuShortcut(lnkPath)
}

func (a *App) fetchMissingIconsAsync(explicitPkgs []string, forceRefetch bool) {
	var toFetch []string
	dedup := make(map[string]struct{})

	a.mu.Lock()
	if len(explicitPkgs) > 0 {
		for _, raw := range explicitPkgs {
			pkg := strings.TrimSpace(raw)
			if !scrcpy.IsValidPackageName(pkg) {
				continue
			}
			key := strings.ToLower(pkg)
			if _, ok := dedup[key]; !ok {
				dedup[key] = struct{}{}
				toFetch = append(toFetch, pkg)
			}
		}
	} else {
		for _, entry := range a.cfg.Apps {
			if scrcpy.ResolveIconPath(a.paths, entry) != "" {
				continue
			}
			pkg := strings.TrimSpace(entry.Package)
			if !scrcpy.IsValidPackageName(pkg) {
				continue
			}
			key := strings.ToLower(pkg)
			if !forceRefetch && a.autoIconAttempted[key] {
				continue
			}
			if _, ok := dedup[key]; !ok {
				dedup[key] = struct{}{}
				toFetch = append(toFetch, pkg)
				if !forceRefetch {
					a.autoIconAttempted[key] = true
				}
			}
		}
	}
	a.mu.Unlock()

	if len(toFetch) == 0 {
		return
	}

	serial := a.SelectedSerial()
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	saved, err := scrcpy.FetchAppIconsForDevice(ctx, a.paths, serial, toFetch)
	if saved > 0 {
		a.mu.Lock()
		if forceRefetch {
			changed := false
			for i := range a.cfg.Apps {
				key := strings.ToLower(strings.TrimSpace(a.cfg.Apps[i].Package))
				if _, ok := dedup[key]; ok && a.cfg.Apps[i].Icon != "" {
					a.cfg.Apps[i].Icon = ""
					changed = true
				}
			}
			if changed {
				_ = config.Save(a.paths, a.cfg)
			}
		}
		a.mu.Unlock()

		a.syncCardsOnMain()
		a.setFooter("success", fmt.Sprintf("已从手机同步 %d 个应用图标", saved))
		return
	}

	if forceRefetch {
		if err != nil {
			a.setFooter("error", "获取图标失败："+err.Error())
		} else {
			a.setFooter("error", "未能从手机获取到图标")
		}
	}
}
