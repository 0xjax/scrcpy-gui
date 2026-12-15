package app

import (
	"fmt"
	"log"
	"runtime"
	"strings"

	"github.com/egoist/mygo"

	"github.com/0xjax/scrcpy-gui/internal/scrcpy"
)

// ToThemeSource maps persisted theme names ("system", "light", "dark") to mygo.ThemeSource.
func ToThemeSource(theme string) mygo.ThemeSource {
	switch strings.ToLower(strings.TrimSpace(theme)) {
	case "light":
		return mygo.ThemeLight
	case "dark":
		return mygo.ThemeDark
	default:
		return mygo.ThemeSystem
	}
}

// AttachWindow wires window close-to-tray interception, focus tracking, and focus-triggered ADB refresh.
func (a *App) AttachWindow(win *mygo.Window) {
	vis := win.IsVisible()
	foc := win.IsFocused()
	a.mu.Lock()
	a.win = win
	a.mainWinVisible = vis
	a.mainWinFocused = foc
	a.mu.Unlock()

	if hwnd := win.NativeHandle(); hwnd != 0 {
		scrcpy.InstallHiddenTitleBarHitTestFix(hwnd)
	}

	win.OnClose(func(e *mygo.CloseEvent) {
		a.mu.Lock()
		closeToTray := a.cfg.Defaults.CloseToTray
		hasTray := a.tray != nil
		a.mu.Unlock()

		if !a.quitting.Load() && closeToTray && hasTray {
			e.PreventDefault()
			win.Hide()
			a.SetMainWindowFocusState(false, false)
			return
		}
		a.quitting.Store(true)
		a.StopAllAudioRelays()
		a.DestroyFloatingBar()
	})

	win.OnFocus(func() {
		a.SetMainWindowFocusState(true, true)
		a.RefreshDeviceAsync(false)
	})
	win.OnBlur(func() {
		a.SetMainWindowFocusState(win.IsVisible(), false)
	})
	win.OnShow(func() {
		a.SetMainWindowFocusState(true, win.IsFocused())
	})
	win.OnHide(func() {
		a.SetMainWindowFocusState(false, false)
	})
	win.OnMinimize(func() {
		a.SetMainWindowFocusState(false, false)
	})
}

// InitTray registers the resident notification-area icon and dynamic quick-launch context menu.
func (a *App) InitTray(iconPNG []byte) {
	if len(iconPNG) == 0 {
		iconPNG = a.trayIconPNG
	}
	tray, err := mygo.NewTray(mygo.TrayOptions{
		ID:      "main",
		Icon:    iconPNG,
		ToolTip: "ScrcpyApps",
	})
	if err != nil {
		log.Println("tray init failed:", err)
		return
	}

	a.mu.Lock()
	a.tray = tray
	a.mu.Unlock()

	tray.OnClick(func() {
		a.ShowAndFocus()
	})

	tray.OnRightClick(func() {
		menu := a.buildTrayMenu()
		tray.SetMenu(menu)
		tray.PopUpMenu()
		tray.SetMenu(nil)
	})
}

func (a *App) updateTrayTooltip() {
	a.mu.Lock()
	tray := a.tray
	st := a.lastDevice
	qs := a.lastQuickState
	unread := a.unreadRegularCount
	forward := a.cfg.Defaults.ForwardNotifications
	a.mu.Unlock()
	if tray == nil {
		return
	}
	tip := "ScrcpyApps"
	if st.State == scrcpy.StateConnected {
		var parts []string
		if forward && unread > 0 {
			parts = append(parts, fmt.Sprintf("%d 条新通知", unread))
		}
		if qs.BatteryKnown {
			parts = append(parts, fmt.Sprintf("%s (%d%%)", st.Text, qs.BatteryLevel))
		} else if strings.TrimSpace(st.Text) != "" {
			parts = append(parts, st.Text)
		}
		if len(parts) > 0 {
			tip = "ScrcpyApps — " + strings.Join(parts, " · ")
		}
	}
	tray.SetToolTip(tip)
}

// ShowAndFocus restores, shows, focuses the main window, and refreshes ADB connection status.
func (a *App) ShowAndFocus() {
	a.mu.Lock()
	win := a.win
	a.mu.Unlock()
	if win == nil {
		return
	}
	if win.IsMinimized() {
		win.Restore()
	}
	win.Show()
	win.Focus()
	a.RefreshDeviceAsync(false)
}

// HandleBeforeQuit marks real shutdown so OnClose allows window closure.
func (a *App) HandleBeforeQuit(e *mygo.QuitEvent) {
	a.quitting.Store(true)
}

// HandleQuitCanceled resets quitting state if a window or listener aborts shutdown.
func (a *App) HandleQuitCanceled() {
	a.quitting.Store(false)
}

// HandleWindowAllClosed exits the desktop app when all windows close unless on macOS.
func (a *App) HandleWindowAllClosed() {
	if runtime.GOOS != "darwin" {
		mygo.App.Quit()
	}
}

// DestroyTray cleans up the tray icon on shutdown.
func (a *App) DestroyTray() {
	a.mu.Lock()
	tray := a.tray
	a.tray = nil
	a.mu.Unlock()
	if tray != nil {
		tray.Destroy()
	}
}

func (a *App) buildTrayMenu() *mygo.Menu {
	return mygo.NewMenu(a.buildTrayMenuItems())
}

func (a *App) buildTrayMenuItems() []*mygo.MenuItem {
	items := []*mygo.MenuItem{
		{
			Label: "打开主窗口",
			Icon:  micoExternalLink,
			Click: func(*mygo.MenuItem, *mygo.Window) {
				a.ShowAndFocus()
			},
		},
		{
			Label: "快速打开应用...",
			Icon:  micoWindow,
			Click: func(*mygo.MenuItem, *mygo.Window) {
				a.OpenTrayQuickAppsFlyout(true)
			},
		},
		{
			Label: "设备控制中心",
			Icon:  micoSliders,
			Click: func(*mygo.MenuItem, *mygo.Window) {
				a.OpenTrayControlCenterFlyout(0, true)
			},
		},
		{
			Label: "手机文件速取...",
			Icon:  micoFolder,
			Click: func(*mygo.MenuItem, *mygo.Window) {
				a.ShowAndFocus()
				a.OpenPhoneFilesDialog()
			},
		},
		mygo.Separator(),
	}

	a.mu.Lock()
	dev := a.lastDevice
	dndOn := a.lastDND
	qs := a.lastQuickState
	floatMode := normalizeFloatingBarMode(a.cfg.Defaults.FloatingBarMode)
	sessions := append([]RunningSession(nil), a.sessions...)
	_, castAudio := a.activeAudioOwnerPIDsLocked(a.selectedSerial)
	castMuted := a.castAudioMuted || a.castAudioPct <= 0
	a.mu.Unlock()
	connected := dev.State == scrcpy.StateConnected
	deviceLocked := a.deviceLocked.Peek()
	keepUnlocked := a.keepUnlockedActive.Peek()
	keepLabel := "防锁屏"
	if !deviceLocked && keepUnlocked {
		keepLabel = "防锁屏 (" + scrcpy.FormatKeepUnlockedRemaining(a.keepUnlockedRemainMin.Peek()) + ")"
	}

	if len(sessions) > 0 {
		taskSub := make([]*mygo.MenuItem, 0, len(sessions)+2)
		for _, rs := range sessions {
			sessID := rs.ID
			sessLabel := rs.Label
			if sessLabel == "" {
				sessLabel = rs.Package
			}
			taskSub = append(taskSub, &mygo.MenuItem{
				Label: sessLabel,
				Icon:  micoWindow,
				Click: func(*mygo.MenuItem, *mygo.Window) {
					a.FocusSession(sessID)
				},
			})
		}
		taskSub = append(taskSub, mygo.Separator(), &mygo.MenuItem{
			Label: "全部关闭",
			Icon:  micoClose,
			Click: func(*mygo.MenuItem, *mygo.Window) {
				a.CloseAllSessions(false)
			},
		})
		items = append(items, &mygo.MenuItem{
			Label:   fmt.Sprintf("运行中窗口 (%d)", len(sessions)),
			Icon:    micoLayers,
			Submenu: taskSub,
		}, mygo.Separator())
	}

	muteLabel := "静音"
	volDownLabel := "音量 -"
	volUpLabel := "音量 +"
	volChecked := qs.VolumeMuted
	volDisabled := !connected
	if castAudio {
		muteLabel = "投屏静音"
		volDownLabel = "投屏音量 -"
		volUpLabel = "投屏音量 +"
		volChecked = castMuted
		volDisabled = false
	}

	items = append(items,
		&mygo.MenuItem{
			Label: "镜像主屏",
			Icon:  micoMonitor,
			Click: func(*mygo.MenuItem, *mygo.Window) {
				a.LaunchMainDisplay()
			},
		},
		&mygo.MenuItem{
			Label:    "查看通知",
			Icon:     micoBell,
			Disabled: !connected,
			Click: func(*mygo.MenuItem, *mygo.Window) {
				a.LaunchNotifications()
			},
		},
		&mygo.MenuItem{
			Label:    "快捷设置",
			Icon:     micoSliders,
			Disabled: !connected,
			Click: func(*mygo.MenuItem, *mygo.Window) {
				a.LaunchQuickSettings()
			},
		},
		&mygo.MenuItem{
			Label: "设备控制",
			Icon:  micoSliders,
			Submenu: []*mygo.MenuItem{
				{
					Label:    "勿扰模式",
					Type:     mygo.MenuItemCheckbox,
					Checked:  dndOn,
					Disabled: !connected,
					Click: func(*mygo.MenuItem, *mygo.Window) {
						a.ToggleDNDAsync()
					},
				},
				{
					Label:    "蓝牙",
					Icon:     micoBluetooth,
					Type:     mygo.MenuItemCheckbox,
					Checked:  qs.BluetoothEnabled,
					Disabled: !connected,
					Click: func(*mygo.MenuItem, *mygo.Window) {
						a.ToggleBluetoothAsync()
					},
				},
				{
					Label:    "省电模式",
					Icon:     micoZap,
					Type:     mygo.MenuItemCheckbox,
					Checked:  qs.PowerSaverEnabled,
					Disabled: !connected,
					Click: func(*mygo.MenuItem, *mygo.Window) {
						a.TogglePowerSaverAsync()
					},
				},
				{
					Label:    "自动旋转",
					Icon:     micoRotateCw,
					Type:     mygo.MenuItemCheckbox,
					Checked:  qs.AutoRotateEnabled,
					Disabled: !connected,
					Click: func(*mygo.MenuItem, *mygo.Window) {
						a.ToggleAutoRotateAsync()
					},
				},
				mygo.Separator(),
				{
					Label:    muteLabel,
					Type:     mygo.MenuItemCheckbox,
					Checked:  volChecked,
					Disabled: volDisabled,
					Click: func(*mygo.MenuItem, *mygo.Window) {
						a.ToggleMuteAsync()
					},
				},
				{
					Label:    volDownLabel,
					Disabled: volDisabled,
					Click: func(*mygo.MenuItem, *mygo.Window) {
						a.AdjustVolumeAsync(-1)
					},
				},
				{
					Label:    volUpLabel,
					Disabled: volDisabled,
					Click: func(*mygo.MenuItem, *mygo.Window) {
						a.AdjustVolumeAsync(1)
					},
				},
				{
					Label:    "播放 / 暂停",
					Disabled: !connected,
					Click: func(*mygo.MenuItem, *mygo.Window) {
						a.MediaPlayPauseAsync()
					},
				},
				{
					Label:    "物理息屏",
					Icon:     micoMoon,
					Type:     mygo.MenuItemCheckbox,
					Checked:  !deviceLocked && qs.PhysicalScreenOff,
					Disabled: !connected || deviceLocked,
					Click: func(*mygo.MenuItem, *mygo.Window) {
						a.TogglePhysicalScreenOffAsync()
					},
				},
				{
					Label:    keepLabel,
					Icon:     micoUnlock,
					Type:     mygo.MenuItemCheckbox,
					Checked:  !deviceLocked && keepUnlocked,
					Disabled: !connected || deviceLocked,
					Click: func(*mygo.MenuItem, *mygo.Window) {
						a.ToggleKeepUnlockedAsync()
					},
				},
				{
					Label:    "立即锁屏休眠",
					Icon:     micoPower,
					Disabled: !connected,
					Click: func(*mygo.MenuItem, *mygo.Window) {
						a.SleepDeviceAsync()
					},
				},
				{
					Label:    "截屏到剪贴板",
					Icon:     micoCamera,
					Disabled: !connected,
					Click: func(*mygo.MenuItem, *mygo.Window) {
						a.CaptureScreenshotToClipboardAsync()
					},
				},
				mygo.Separator(),
				{
					Label: "刷新 / 重连设备",
					Icon:  micoRefresh,
					Click: func(*mygo.MenuItem, *mygo.Window) {
						a.RefreshDeviceAsync(true)
					},
				},
				{
					Label: "无线连接与配对...",
					Icon:  micoWifi,
					Click: func(*mygo.MenuItem, *mygo.Window) {
						a.ShowAndFocus()
						a.post(func() { a.showWireless.Set(true) })
					},
				},
			},
		},
		&mygo.MenuItem{
			Label: "投屏控制条",
			Icon:  micoLayers,
			Submenu: []*mygo.MenuItem{
				{
					Label:   "嵌入标题栏",
					Type:    mygo.MenuItemCheckbox,
					Checked: floatMode == floatingBarModeTitlebar,
					Click: func(*mygo.MenuItem, *mygo.Window) {
						_ = a.SetFloatingBarMode(floatingBarModeTitlebar)
					},
				},
				{
					Label:   "桌面悬浮",
					Type:    mygo.MenuItemCheckbox,
					Checked: floatMode == floatingBarModeFloating,
					Click: func(*mygo.MenuItem, *mygo.Window) {
						_ = a.SetFloatingBarMode(floatingBarModeFloating)
					},
				},
				{
					Label:   "关闭",
					Type:    mygo.MenuItemCheckbox,
					Checked: floatMode == floatingBarModeOff,
					Click: func(*mygo.MenuItem, *mygo.Window) {
						_ = a.SetFloatingBarMode(floatingBarModeOff)
					},
				},
				mygo.Separator(),
				{
					Label:    "重置悬浮条位置",
					Disabled: floatMode != floatingBarModeFloating,
					Click: func(*mygo.MenuItem, *mygo.Window) {
						a.ResetFloatingBarPosition()
					},
				},
			},
		},
		mygo.Separator(),
		&mygo.MenuItem{
			Label: "退出",
			Click: func(*mygo.MenuItem, *mygo.Window) {
				a.quitting.Store(true)
				mygo.App.Quit()
			},
		},
	)
	return items
}
