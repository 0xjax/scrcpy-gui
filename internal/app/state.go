package app

import (
	"context"
	"errors"
	"fmt"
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

const defaultFooterTip = "左键启动 · 右键菜单 · Ctrl+K 搜索 · 拖入图片换图标"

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
	lastDeviceCheck   time.Time
	selectedSerial    string
	lastDevice        scrcpy.DeviceStatus
	lastQuickState    scrcpy.DeviceQuickState
	lastDND           bool
	autoIconAttempted map[string]bool
	iconCache         map[string]cachedBitmap
	trayIconPNG       []byte
	appIconBmp        *ui.Bitmap

	monitorMu      sync.Mutex
	monitorStop    chan struct{}
	brightTimer    *time.Timer
	fetchingQuick  atomic.Bool
	fetchingNotifs atomic.Bool

	disableNativeLaunch           bool
	disableDeviceActions          bool
	startMenuShortcutPathOverride string

	// Reactive UI signals (written only on the UI thread via post/handlers)
	cards             *ui.Signal[[]AppCard]
	device            *ui.Signal[scrcpy.DeviceStatus]
	activeVersion     *ui.Signal[string]
	footerTip         *ui.Signal[string]
	footerKind        *ui.Signal[string]
	refreshingDevice  *ui.Signal[bool]
	dndEnabled        *ui.Signal[bool]
	quickState        *ui.Signal[scrcpy.DeviceQuickState]
	brightnessSlider  *ui.Signal[float64]
	notifications     *ui.Signal[[]scrcpy.DeviceNotification]
	loadingNotifs     *ui.Signal[bool]
	showOngoingNotifs *ui.Signal[bool]
	controlCenterTab  *ui.Signal[int]
	searchQuery       *ui.Signal[string]
	showDevicePopover *ui.Signal[bool]
	turnScreenOff     *ui.Signal[bool]
	themeMode         *ui.Signal[string]
	searchInput       ui.Element

	showAdd          *ui.Signal[bool]
	editingCard      *ui.Signal[*AppCard]
	showSettings     *ui.Signal[bool]
	showRuntime      *ui.Signal[bool]
	showWireless     *ui.Signal[bool]
	upstreamReleases *ui.Signal[[]runtime.UpstreamRelease]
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
	initDevice := scrcpy.DeviceStatus{State: scrcpy.StateDisconnected, Text: "正在检测设备..."}
	initQuick := scrcpy.DeviceQuickState{BatteryLevel: -1, BrightnessPct: 50}
	a := &App{
		paths:             p,
		cfg:               cfg,
		lastDevice:        initDevice,
		lastQuickState:    initQuick,
		autoIconAttempted: make(map[string]bool),
		iconCache:         make(map[string]cachedBitmap),
		trayIconPNG:       trayIconPNG,
		appIconBmp:        appBmp,
		cards:             ui.NewSignalFunc([]AppCard(nil), nil),
		device:            ui.NewSignalFunc(initDevice, deviceStatusEqual),
		activeVersion:     ui.NewSignal(runtime.ActiveVersion(p)),
		footerTip:         ui.NewSignal(defaultFooterTip),
		footerKind:        ui.NewSignal(""),
		refreshingDevice:  ui.NewSignal(false),
		dndEnabled:        ui.NewSignal(false),
		quickState:        ui.NewSignal(initQuick),
		brightnessSlider:  ui.NewSignal(50.0),
		notifications:     ui.NewSignalFunc([]scrcpy.DeviceNotification(nil), nil),
		loadingNotifs:     ui.NewSignal(false),
		showOngoingNotifs: ui.NewSignal(false),
		controlCenterTab:  ui.NewSignal(0),
		searchQuery:       ui.NewSignal(""),
		showDevicePopover: ui.NewSignal(false),
		turnScreenOff:     ui.NewSignal(cfg.Defaults.TurnScreenOff),
		themeMode:         ui.NewSignal(initTheme),
		showAdd:           ui.NewSignal(false),
		editingCard:       ui.NewSignal[*AppCard](nil),
		showSettings:      ui.NewSignal(false),
		showRuntime:       ui.NewSignal(false),
		showWireless:      ui.NewSignal(false),
		upstreamReleases:  ui.NewSignalFunc([]runtime.UpstreamRelease(nil), nil),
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
	a.mu.Unlock()
	if c != nil {
		c.Post(fn)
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
		a.mu.Unlock()
		if c != nil && text != "" && text != defaultFooterTip {
			toastType := "info"
			if kind == "error" || kind == "success" {
				toastType = kind
			}
			c.AddToast(ui.Toast{
				ID:      "status",
				Title:   text,
				Type:    toastType,
				Timeout: 3 * time.Second,
			})
		}
	})
}

func (a *App) syncCardsOnMain() {
	a.mu.Lock()
	cards := a.rebuildCardsLocked()
	ver := runtime.ActiveVersion(a.paths)
	a.mu.Unlock()

	a.post(func() {
		a.cards.Set(cards)
		a.activeVersion.Set(ver)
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
	a.mu.Lock()
	a.lastQuickState = st
	a.lastDND = st.DNDEnabled
	a.mu.Unlock()
	a.post(func() {
		a.quickState.Set(st)
		a.dndEnabled.Set(st.DNDEnabled)
		if st.BrightnessPct >= 0 {
			a.brightnessSlider.Set(float64(st.BrightnessPct))
		}
	})
	a.updateTrayTooltip()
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
			a.applyQuickState(qs)
		}
	}()
}

// RefreshNotificationsAsync fetches an active notification snapshot over ADB without opening the main screen.
func (a *App) RefreshNotificationsAsync() {
	a.mu.Lock()
	disable := a.disableDeviceActions
	connected := a.lastDevice.State == scrcpy.StateConnected
	serial := a.selectedSerial
	a.mu.Unlock()
	if disable || !connected {
		return
	}
	if !a.fetchingNotifs.CompareAndSwap(false, true) {
		return
	}
	a.post(func() { a.loadingNotifs.Set(true) })
	go func() {
		defer a.fetchingNotifs.Store(false)
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		items, err := scrcpy.QueryNotifications(ctx, a.paths, serial)
		a.post(func() {
			a.loadingNotifs.Set(false)
			if err == nil {
				a.notifications.Set(items)
			}
		})
	}()
}

// OpenControlCenter opens the Device Control Center popover on tab (0: quick controls, 1: notifications).
func (a *App) OpenControlCenter(tab int) {
	if tab != 1 {
		tab = 0
	}
	a.post(func() {
		a.controlCenterTab.Set(tab)
		a.showDevicePopover.Set(true)
	})
	a.RefreshQuickStateAsync()
	if tab == 1 {
		a.RefreshNotificationsAsync()
	}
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
	a.mu.Unlock()

	a.post(func() {
		a.device.Set(resolved)
	})
	a.setFooter("info", "已切换目标设备："+chosen.Label)

	if !disableActions {
		a.RefreshQuickStateAsync()
		if a.showDevicePopover.Peek() && a.controlCenterTab.Peek() == 1 {
			a.RefreshNotificationsAsync()
		}
		go a.fetchMissingIconsAsync(nil, false)
	}
}

// StartDeviceMonitor runs a lightweight 45s wireless ADB heartbeat to recover idle drops via mDNS.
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
		ticker := time.NewTicker(45 * time.Second)
		defer ticker.Stop()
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
				a.mu.Unlock()
				if disable || st.State != scrcpy.StateConnected {
					continue
				}
				isWireless := false
				for _, d := range st.Devices {
					if d.Serial == serial {
						isWireless = d.IsWireless
						break
					}
				}
				if !isWireless {
					continue
				}
				ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
				alive := scrcpy.CheckDeviceAlive(ctx, a.paths, serial)
				cancel()
				if !alive {
					a.RefreshDeviceAsync(true)
				}
			}
		}
	}()
}

// StopDeviceMonitor terminates the background wireless ADB heartbeat goroutine and pending timers.
func (a *App) StopDeviceMonitor() {
	a.monitorMu.Lock()
	stop := a.monitorStop
	a.monitorStop = nil
	a.monitorMu.Unlock()
	if stop != nil {
		close(stop)
	}
	a.mu.Lock()
	if a.brightTimer != nil {
		a.brightTimer.Stop()
		a.brightTimer = nil
	}
	a.mu.Unlock()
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
		a.mu.Unlock()

		a.post(func() {
			a.device.Set(resolved)
			a.refreshingDevice.Set(false)
		})
		if resolved.AutoConnected {
			a.setFooter("success", "已通过局域网自动重连："+resolved.Text)
		}
		if resolved.State == scrcpy.StateConnected {
			qCtx, qCancel := context.WithTimeout(context.Background(), 5*time.Second)
			qs, qErr := scrcpy.QueryDeviceQuickState(qCtx, a.paths, resolved.SelectedSerial)
			qCancel()
			if qErr == nil {
				a.applyQuickState(qs)
			}
			if items, nErr := func() ([]scrcpy.DeviceNotification, error) {
				nCtx, nCancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer nCancel()
				return scrcpy.QueryNotifications(nCtx, a.paths, resolved.SelectedSerial)
			}(); nErr == nil {
				a.post(func() { a.notifications.Set(items) })
			}
			a.fetchMissingIconsAsync(nil, false)
		} else {
			a.applyQuickState(scrcpy.DeviceQuickState{BatteryLevel: -1, BrightnessPct: 50})
			a.post(func() { a.notifications.Set(nil) })
		}
	}()
}

// LaunchApp launches app at index in a new scrcpy virtual display window.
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
	defaults := a.cfg.Defaults
	serial := a.selectedSerial
	a.mu.Unlock()

	args := scrcpy.BuildAppArgsWithOptions(defaults, appEntry, scrcpy.LaunchOptions{
		ForceNoAudio:       forceNoAudio,
		ForceTurnScreenOff: forceTurnScreenOff,
		Serial:             serial,
	})
	label := strings.TrimSpace(appEntry.Name)
	if label == "" {
		label = appEntry.Package
	}
	a.launchWithArgs(args, label)
}

// LaunchMainDisplay mirrors the phone's primary display.
func (a *App) LaunchMainDisplay() {
	a.LaunchMainDisplayWithOptions(false)
}

// LaunchMainDisplayWithOptions mirrors the phone's primary display with optional screen-off override.
func (a *App) LaunchMainDisplayWithOptions(forceTurnScreenOff bool) {
	a.mu.Lock()
	defaults := a.cfg.Defaults
	serial := a.selectedSerial
	a.mu.Unlock()

	args := scrcpy.BuildMirrorArgsWithOptions(defaults, scrcpy.LaunchOptions{
		ForceTurnScreenOff: forceTurnScreenOff,
		Serial:             serial,
	})
	a.launchWithArgs(args, "手机主屏")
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

// ToggleAutoBrightnessAsync toggles adaptive screen brightness on the active Android device.
func (a *App) ToggleAutoBrightnessAsync() {
	a.toggleQuickBoolSetting(
		func(st scrcpy.DeviceQuickState) bool { return st.AutoBrightness },
		func(st *scrcpy.DeviceQuickState, v bool) { st.AutoBrightness = v },
		"已开启自动亮度", "success",
		"已切换为手动亮度", "info",
		"切换自动亮度失败",
		scrcpy.SetAutoBrightnessEnabled,
	)
}

// ScheduleSetBrightness updates brightness state immediately and debounces ADB writes by 180ms.
func (a *App) ScheduleSetBrightness(pct int) {
	if pct < 5 {
		pct = 5
	} else if pct > 100 {
		pct = 100
	}

	a.mu.Lock()
	disable := a.disableDeviceActions
	serial := a.selectedSerial
	st := a.lastQuickState
	st.BrightnessPct = pct
	st.AutoBrightness = false
	a.lastQuickState = st
	hasFloat := st.HasFloatBright
	if a.brightTimer != nil {
		a.brightTimer.Stop()
		a.brightTimer = nil
	}
	if !disable {
		a.brightTimer = time.AfterFunc(180*time.Millisecond, func() {
			ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
			defer cancel()
			if err := scrcpy.SetBrightnessPct(ctx, a.paths, serial, pct, hasFloat); err != nil {
				a.setFooter("error", "调节屏幕亮度失败")
				return
			}
			a.setFooter("info", fmt.Sprintf("屏幕亮度 %d%%", pct))
		})
	}
	a.mu.Unlock()

	a.post(func() {
		a.quickState.Set(st)
	})
	if disable {
		a.setFooter("info", fmt.Sprintf("屏幕亮度 %d%%", pct))
	}
}

// LaunchNotificationApp opens the notification's app in a virtual display, falling back to main-screen notifications for system items.
func (a *App) LaunchNotificationApp(n scrcpy.DeviceNotification) {
	pkg := strings.TrimSpace(n.Package)
	if n.IsSystem || !scrcpy.IsValidPackageName(pkg) {
		a.LaunchNotifications()
		return
	}

	a.mu.Lock()
	matchedIdx := -1
	for i, entry := range a.cfg.Apps {
		if strings.EqualFold(strings.TrimSpace(entry.Package), pkg) {
			matchedIdx = i
			break
		}
	}
	defaults := a.cfg.Defaults
	serial := a.selectedSerial
	a.mu.Unlock()

	if matchedIdx >= 0 {
		a.LaunchApp(matchedIdx, false)
		return
	}

	label := fallbackAppName(pkg, n.ChannelName)
	args := scrcpy.BuildAppArgsWithOptions(defaults, config.AppEntry{
		Name:    label,
		Package: pkg,
	}, scrcpy.LaunchOptions{
		Serial: serial,
	})
	a.launchWithArgs(args, label)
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

// AdjustVolumeAsync sends a volume up or down key event to the active device.
func (a *App) AdjustVolumeAsync(delta int) {
	msg := "音量 +"
	if delta < 0 {
		msg = "音量 -"
	}
	a.runDeviceQuickAction("info", msg, "调节音量失败", func(ctx context.Context, p *paths.Paths, serial string) error {
		return scrcpy.AdjustVolume(ctx, p, serial, delta)
	})
}

// ToggleMuteAsync toggles device audio mute state.
func (a *App) ToggleMuteAsync() {
	a.runDeviceQuickAction("info", "已切换静音", "切换静音失败", scrcpy.ToggleMute)
}

// MediaPlayPauseAsync sends a media play/pause key event to the active device.
func (a *App) MediaPlayPauseAsync() {
	a.runDeviceQuickAction("info", "已切换播放/暂停", "媒体控制失败", scrcpy.MediaPlayPause)
}

// SleepDeviceAsync puts the active device to sleep via idempotent KEYCODE_SLEEP.
func (a *App) SleepDeviceAsync() {
	a.runDeviceQuickAction("info", "已发送锁屏休眠指令", "发送锁屏休眠失败", scrcpy.SleepDevice)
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

func (a *App) launchWithArgs(args []string, label string) {
	a.mu.Lock()
	afterLaunch := a.cfg.Defaults.AfterLaunch
	closeToTray := a.cfg.Defaults.CloseToTray
	win := a.win
	tray := a.tray
	disableLaunch := a.disableNativeLaunch
	a.mu.Unlock()

	a.setFooter("info", "已启动 "+label)
	if disableLaunch {
		return
	}

	exitAfterLaunch := afterLaunch == "exit"
	var failed atomic.Bool

	scrcpy.LaunchScrcpy(a.paths, args, label, func(errMsg string) {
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
	})

	if exitAfterLaunch {
		if win != nil {
			win.Hide()
		}
		if tray != nil {
			tray.SetVisible(false)
		}
		go func() {
			time.Sleep(2500 * time.Millisecond)
			if !failed.Load() && !a.quitting.Load() {
				a.quitting.Store(true)
				mygo.App.Quit()
			}
		}()
		return
	}

	if afterLaunch == "minimize" && win != nil && win.IsVisible() {
		if closeToTray && tray != nil {
			win.Hide()
		} else {
			win.Minimize()
		}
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

	a.syncCardsOnMain()
	a.setFooter("success", "已添加 "+cleanName+"，正在同步图标...")
	go a.fetchMissingIconsAsync([]string{cleanPkg}, true)
	return nil
}

// UpdateApp updates the app entry at index and persists data/apps.json.
func (a *App) UpdateApp(index int, name, pkg, display string, noAudio bool, extraArgs string) error {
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

// HandleCardFileDrop validates dropped OS file paths and assigns the first supported image as card icon.
func (a *App) HandleCardFileDrop(index int, files []string) {
	if len(files) == 0 {
		return
	}
	var imgPath string
	for _, f := range files {
		if scrcpy.IsSupportedImageExt(f) {
			imgPath = f
			break
		}
	}
	if imgPath == "" {
		return
	}

	a.mu.Lock()
	if index < 0 || index >= len(a.cfg.Apps) {
		a.mu.Unlock()
		return
	}
	appEntry := a.cfg.Apps[index]
	a.mu.Unlock()

	a.assignCustomIcon(index, appEntry, imgPath)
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
	err := config.Save(a.paths, a.cfg)
	a.mu.Unlock()
	if err != nil {
		return err
	}

	a.post(func() {
		a.turnScreenOff.Set(turnOff)
		a.themeMode.Set(themeMode)
	})
	if mygo.App.IsReady() {
		mygo.Theme.SetSource(themeSource)
	}
	a.setFooter("success", "全局设置已保存")
	return nil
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
