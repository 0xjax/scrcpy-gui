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

// AttachWindow wires window close-to-tray interception and focus-triggered ADB refresh.
func (a *App) AttachWindow(win *mygo.Window) {
	a.mu.Lock()
	a.win = win
	a.mu.Unlock()

	win.OnClose(func(e *mygo.CloseEvent) {
		a.mu.Lock()
		closeToTray := a.cfg.Defaults.CloseToTray
		hasTray := a.tray != nil
		a.mu.Unlock()

		if !a.quitting.Load() && closeToTray && hasTray {
			e.PreventDefault()
			win.Hide()
		}
	})

	win.OnFocus(func() {
		a.RefreshDeviceAsync(false)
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
	a.mu.Unlock()
	if tray == nil {
		return
	}
	tip := "ScrcpyApps"
	if st.State == scrcpy.StateConnected {
		if qs.BatteryKnown {
			tip = fmt.Sprintf("ScrcpyApps — %s (%d%%)", st.Text, qs.BatteryLevel)
		} else if strings.TrimSpace(st.Text) != "" {
			tip = "ScrcpyApps — " + st.Text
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

type trayAppEntry struct {
	index    int
	label    string
	pngBytes []byte
}

func (a *App) buildTrayMenu() *mygo.Menu {
	items := []*mygo.MenuItem{
		{
			Label: "打开主窗口",
			Icon:  micoWindow,
			Click: func(*mygo.MenuItem, *mygo.Window) {
				a.ShowAndFocus()
			},
		},
		mygo.Separator(),
	}

	a.mu.Lock()
	dev := a.lastDevice
	dndOn := a.lastDND
	qs := a.lastQuickState
	apps := make([]trayAppEntry, 0, len(a.cfg.Apps))
	for i, entry := range a.cfg.Apps {
		label := strings.TrimSpace(entry.Name)
		if label == "" {
			label = entry.Package
		}
		iconPath := scrcpy.ResolveIconPath(a.paths, entry)
		apps = append(apps, trayAppEntry{
			index:    i,
			label:    label,
			pngBytes: scrcpy.LoadIconAsPNG(iconPath),
		})
	}
	a.mu.Unlock()
	connected := dev.State == scrcpy.StateConnected

	if len(apps) > 0 {
		for _, item := range apps {
			idx := item.index
			var menuIcon *mygo.MenuIcon
			if len(item.pngBytes) > 0 {
				if ico, err := mygo.NewMenuIcon(item.pngBytes, false); err == nil {
					menuIcon = ico
				}
			}
			items = append(items, &mygo.MenuItem{
				Label: item.label,
				Icon:  menuIcon,
				Click: func(*mygo.MenuItem, *mygo.Window) {
					a.LaunchApp(idx, false)
				},
			})
		}
		items = append(items, mygo.Separator())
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
					Label:    "音量 +",
					Disabled: !connected,
					Click: func(*mygo.MenuItem, *mygo.Window) {
						a.AdjustVolumeAsync(1)
					},
				},
				{
					Label:    "音量 -",
					Disabled: !connected,
					Click: func(*mygo.MenuItem, *mygo.Window) {
						a.AdjustVolumeAsync(-1)
					},
				},
				{
					Label:    "静音 / 取消静音",
					Disabled: !connected,
					Click: func(*mygo.MenuItem, *mygo.Window) {
						a.ToggleMuteAsync()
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
					Label:    "立即锁屏休眠",
					Icon:     micoPower,
					Disabled: !connected,
					Click: func(*mygo.MenuItem, *mygo.Window) {
						a.SleepDeviceAsync()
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
		mygo.Separator(),
		&mygo.MenuItem{
			Label: "退出",
			Click: func(*mygo.MenuItem, *mygo.Window) {
				a.quitting.Store(true)
				mygo.App.Quit()
			},
		},
	)
	return mygo.NewMenu(items)
}
