package app

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/0xjax/scrcpy-gui/internal/scrcpy"
)

type notifDisplayItem struct {
	Key        string
	Notif      scrcpy.DeviceNotification
	AppName    string
	Bitmap     *ui.Bitmap
	BadgeText  string
	BadgeColor s.Color
	Label      string
	TitleLine  string
	BodyLine   string
	TimeText   string
}

type notifCounts struct {
	Regular int
	Ongoing int
}

func notifDisplayEqual(x, y []notifDisplayItem) bool {
	if len(x) != len(y) {
		return false
	}
	for i := range x {
		a, b := x[i], y[i]
		if a.Key != b.Key ||
			a.AppName != b.AppName ||
			a.Bitmap != b.Bitmap ||
			a.BadgeText != b.BadgeText ||
			a.Label != b.Label ||
			a.TitleLine != b.TitleLine ||
			a.BodyLine != b.BodyLine ||
			a.TimeText != b.TimeText ||
			a.Notif != b.Notif {
			return false
		}
	}
	return true
}

func appCardsEqual(x, y []AppCard) bool {
	if len(x) != len(y) {
		return false
	}
	for i := range x {
		a, b := x[i], y[i]
		if a.Key != b.Key ||
			a.Index != b.Index ||
			a.Entry != b.Entry ||
			a.Bitmap != b.Bitmap ||
			a.HasIcon != b.HasIcon ||
			a.BadgeText != b.BadgeText ||
			a.BadgeColor != b.BadgeColor ||
			a.IsPortrait != b.IsPortrait {
			return false
		}
	}
	return true
}

// View renders the main Native UI launcher window once; signals drive subsequent updates.
func (a *App) View() {
	c := ui.Current()
	a.mu.Lock()
	a.uiCtx = c
	a.mu.Unlock()

	c.SetThemes(appLightTheme, appDarkTheme)

	vibrant := c.Vibrancy()
	bar := c.TitleBar()
	c.Root().Style(s.Dynamic(func() s.Attr {
		if vibrant.Get() {
			return s.Background(s.Transparent)
		}
		return s.Background(chromeFallbackBg)
	}))

	ui.ToastViewportBase(func(v ui.Element) {
		v.Style(
			s.AlignSelf(s.Center),
			s.Margin(s.AutoMargin, 0, 38, 0),
			s.Gap(8),
			s.Align(s.Center),
		)
	}, func(t ui.ToastParts) {
		t.Root.Style(
			s.Direction(s.Horizontal),
			s.Align(s.Center),
			s.Gap(8),
			s.Padding(7, 14),
			s.Radius(999),
			s.MaxWidth(460),
			s.Background(toastBg),
			s.BorderWidth(1),
			s.BorderColor(toastBorder),
			s.TextColor(toastText),
			s.Shadow(toastShadow),
			ui.Animate(toastTransition),
			s.Enter(s.Opacity(0), s.Y(8)),
			s.Exit(s.Opacity(0), s.Y(4)),
		)
		switch t.Type {
		case "error":
			ui.Icon(icoAlertTriangle).Style(s.Width(14), s.Height(14), s.TextColor(s.Palette.Danger), s.NoShrink(true))
		case "success":
			ui.Icon(icoCheck).Style(s.Width(14), s.Height(14), s.TextColor(s.Palette.Success), s.NoShrink(true))
		default:
			ui.Icon(icoInfo).Style(s.Width(14), s.Height(14), s.TextColor(accentSoftText), s.NoShrink(true))
		}
		ui.Text(t.Title).Style(s.FontSize(12), s.FontWeight(s.Medium), s.SingleLine(true))
	})

	filteredCards := ui.NewMemoFunc(func() []AppCard {
		all := a.cards.Get()
		q := strings.ToLower(strings.TrimSpace(a.searchQuery.Get()))
		if q == "" {
			return all
		}
		var out []AppCard
		for _, card := range all {
			if strings.Contains(strings.ToLower(card.Entry.Name), q) ||
				strings.Contains(strings.ToLower(card.Entry.Package), q) {
				out = append(out, card)
			}
		}
		return out
	}, appCardsEqual)

	// Window-wide productivity shortcuts
	ui.Shortcut(ui.Cmd, ui.KeyK, func() { a.searchInput.Focus() })
	ui.Shortcut(ui.Cmd, ui.KeyF, func() { a.searchInput.Focus() })
	ui.Shortcut(0, ui.KeyEscape, func() {
		if a.searchQuery.Peek() != "" {
			a.searchQuery.Set("")
		}
	})
	ui.Shortcut(ui.Cmd, ui.KeyN, func() { a.showAdd.Set(true) })
	ui.Shortcut(ui.Cmd, ui.KeyComma, func() { a.showSettings.Set(true) })
	ui.Shortcut(ui.Cmd, ui.KeyI, func() {
		if a.showDevicePopover.Peek() && a.controlCenterTab.Peek() == 1 {
			a.showDevicePopover.Set(false)
			return
		}
		a.OpenControlCenter(1)
	})
	ui.Shortcut(0, ui.KeyF5, func() { a.RefreshDeviceAsync(true) })
	ui.Shortcut(ui.Cmd, ui.KeyR, func() { a.RefreshDeviceAsync(true) })

	numKeys := []ui.Key{ui.Key1, ui.Key2, ui.Key3, ui.Key4, ui.Key5, ui.Key6, ui.Key7, ui.Key8, ui.Key9}
	for idx, k := range numKeys {
		slot := idx
		ui.Shortcut(ui.Cmd, k, func() {
			list := filteredCards.Peek()
			if slot < len(list) {
				a.LaunchApp(list[slot].Index, false)
			}
		})
	}

	ui.Column().Style(
		s.Width(s.Fill),
		s.Height(s.Fill),
	).Children(func() {
		a.renderTitleBar(bar)

		ui.Column().Style(workspaceCardStyle, s.Dynamic(func() s.Attr {
			if vibrant.Get() {
				return s.Background(workspaceBgVibrant)
			}
			return s.Background(workspaceBgOpaque)
		})).Children(func() {
			a.renderActionBar(filteredCards)
			a.renderContextBanner()
			a.renderBody(filteredCards)
		})

		a.renderFooter()
	})

	a.renderAddDialog()
	a.renderEditDialog()
	a.renderSettingsDialog()
	a.renderRuntimeDialog()
	a.renderWirelessDialog()
}

func (a *App) renderTitleBar(bar ui.Reader[ui.TitleBar]) {
	ui.Row().
		DragWindow().
		Style(titleBarStyle, s.Dynamic(func() s.Attr {
			b := bar.Get()
			h := max(b.Height, 44)
			left := max(b.Left, 12)
			right := b.Right + 10
			return s.Of(s.Height(h), s.NoShrink(true), s.Padding(0, right, 0, left))
		})).
		Children(func() {
			if a.appIconBmp != nil {
				ui.Image(a.appIconBmp).Fit(ui.Contain).Style(s.Width(18), s.Height(18), s.Radius(4), s.NoShrink(true))
			}
			ui.Text("ScrcpyApps").Style(s.FontSize(12.5), s.FontWeight(s.Semibold), s.TextColor(s.Palette.TextMuted), s.NoWrap(true))

			ui.Box().Style(s.Width(1), s.Height(14), s.Background(s.Palette.Border), s.Margin(0, 2), s.NoShrink(true))

			devicePill := ui.ButtonBase().
				Label("设备连接与快捷控制").
				Tooltip("点击打开设备控制中心：多设备切换、电量、通知、非主屏直控与无线连接").
				Style(devicePillStyle).
				OnClick(func() {
					if a.showDevicePopover.Peek() {
						a.showDevicePopover.Set(false)
						return
					}
					a.OpenControlCenter(0)
				}).
				Children(func() {
					ui.Show(a.refreshingDevice, func() {
						ui.Spinner().Style(s.Width(12), s.Height(12), s.TextColor(s.Palette.Accent))
					}, func() {
						ui.Box().Style(
							s.Width(7),
							s.Height(7),
							s.NoShrink(true),
							s.Radius(999),
							s.Background(func() s.Color {
								switch a.device.Get().State {
								case scrcpy.StateConnected:
									return s.Palette.Success
								case scrcpy.StateUnauthorized:
									return s.Palette.Warning
								default:
									return s.Palette.TextMuted
								}
							}),
						)
					})

					ui.Icon(func() *ui.SVG {
						dev := a.device.Get()
						if dev.State != scrcpy.StateConnected {
							if len(dev.MDNSServices) > 0 {
								return icoWifi
							}
							return icoSmartphone
						}
						for _, d := range dev.Devices {
							if d.Serial == dev.SelectedSerial {
								if d.IsWireless {
									return icoWifi
								}
								return icoUsb
							}
						}
						return icoSmartphone
					}).Style(s.Width(13), s.Height(13), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))

					ui.Text(func() string {
						t := a.device.Get().Text
						if t == "" {
							return "正在检测设备..."
						}
						return t
					}).Style(s.FontSize(12), s.FontWeight(s.Medium), s.SingleLine(true), s.MinWidth(0))

					ui.Show(func() bool {
						return a.device.Get().State == scrcpy.StateConnected && a.quickState.Get().BatteryKnown
					}, func() {
						ui.Row().Style(s.Align(s.Center), s.Gap(2), s.NoShrink(true)).Children(func() {
							ui.Icon(func() *ui.SVG {
								if a.quickState.Get().BatteryCharging {
									return icoBatteryCharging
								}
								return icoBattery
							}).Style(s.Width(12), s.Height(12), s.TextColor(func() s.Color {
								qs := a.quickState.Get()
								if qs.BatteryCharging {
									return s.Palette.Success
								}
								if qs.BatteryLevel <= 20 {
									return s.Palette.Warning
								}
								return s.Palette.TextMuted
							}))
							ui.Text(func() string {
								return fmt.Sprintf("%d%%", a.quickState.Get().BatteryLevel)
							}).Style(s.FontSize(11), s.FontWeight(s.Medium), s.TextColor(func() s.Color {
								qs := a.quickState.Get()
								if qs.BatteryCharging {
									return s.Palette.Success
								}
								if qs.BatteryLevel <= 20 {
									return s.Palette.Warning
								}
								return s.Palette.TextMuted
							}), s.NoWrap(true))
						})
					})

					ui.Show(a.dndEnabled, func() {
						ui.Box().Style(
							s.Padding(2, 5),
							s.Radius(999),
							s.Background(bannerWarnBg),
							s.TextColor(bannerWarnText),
							s.NoShrink(true),
						).Children(func() {
							ui.Icon(icoBellOff).Style(s.Width(10), s.Height(10))
						})
					})

					ui.Icon(icoChevronDown).Style(s.Width(12), s.Height(12), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
				})

			ui.Popover(devicePill, a.showDevicePopover, a.renderDevicePopover, ui.Placement{Side: ui.SideBottom, Align: s.Start, Offset: 6})

			ui.Spacer()

			regularNotifCount := ui.NewMemo(func() int {
				if a.device.Get().State != scrcpy.StateConnected {
					return 0
				}
				n := 0
				for _, item := range a.notifications.Get() {
					if !item.IsOngoing {
						n++
					}
				}
				return n
			})

			ui.Row().Style(s.Gap(3), s.Align(s.Center), s.NoShrink(true)).Children(func() {
				ui.ButtonBase().
					Label("手机通知").
					Tooltip("手机通知（非主屏轻桥接，Ctrl+I）").
					Style(chromeIconBtnStyle).
					OnClick(func() {
						if a.showDevicePopover.Peek() && a.controlCenterTab.Peek() == 1 {
							a.showDevicePopover.Set(false)
							return
						}
						a.OpenControlCenter(1)
					}).
					Children(func() {
						ui.Icon(icoBell).Style(s.Width(15), s.Height(15))
						ui.Show(func() bool { return regularNotifCount.Get() > 0 }, func() {
							ui.Box().Style(
								s.Position(s.Absolute),
								s.Top(5),
								s.Right(5),
								s.Width(6),
								s.Height(6),
								s.Radius(999),
								s.Background(s.Palette.Accent),
							)
						})
					})

				ui.ButtonBase().
					Label("切换主题").
					Tooltip(func() string {
						switch a.themeMode.Get() {
						case "light":
							return "当前主题：浅色（点击切换为深色）"
						case "dark":
							return "当前主题：深色（点击切换为跟随系统）"
						default:
							return "当前主题：跟随系统（点击切换为浅色）"
						}
					}).
					Style(chromeIconBtnStyle).
					OnClick(func() { _ = a.CycleTheme() }).
					Children(func() {
						ui.Icon(func() *ui.SVG {
							switch a.themeMode.Get() {
							case "light":
								return icoSun
							case "dark":
								return icoMoon
							default:
								return icoLaptop
							}
						}).Style(s.Width(15), s.Height(15))
					})

				ui.ButtonBase().
					Label("刷新设备").
					Tooltip("刷新设备与无线扫描 (F5)").
					Style(chromeIconBtnStyle).
					Disabled(a.refreshingDevice).
					OnClick(func() { a.RefreshDeviceAsync(true) }).
					Children(func() {
						ui.Icon(icoRefresh).Style(s.Width(15), s.Height(15))
					})

				ui.ButtonBase().
					Label("无线连接").
					Tooltip("无线连接与配对...").
					Style(chromeIconBtnStyle).
					OnClick(func() { a.showWireless.Set(true) }).
					Children(func() {
						ui.Icon(icoWifi).Style(s.Width(15), s.Height(15))
					})

				ui.ButtonBase().
					Label("设置").
					Tooltip("全局默认设置 (Ctrl+,)").
					Style(chromeIconBtnStyle).
					OnClick(func() { a.showSettings.Set(true) }).
					Children(func() {
						ui.Icon(icoSettings).Style(s.Width(15), s.Height(15))
					})
			})
		})
}

func (a *App) renderDevicePopover(panel ui.Element) {
	c := ui.Current()
	panel.Label("设备控制中心")
	panel.Style(devicePopoverStyle, s.Dynamic(func() s.Attr {
		h := c.Size().Get().Height
		if h <= 0 {
			return s.Attr{}
		}
		return s.MaxHeight(max(240, h-60))
	}))

	devicesMemo := ui.NewMemoFunc(func() []scrcpy.ConnectedDevice {
		return a.device.Get().Devices
	}, slices.Equal)
	mdnsMemo := ui.NewMemoFunc(func() []scrcpy.MDNSService {
		return a.device.Get().MDNSServices
	}, slices.Equal)
	isConnected := func() bool { return a.device.Get().State == scrcpy.StateConnected }

	ui.Watch(func() int {
		return a.controlCenterTab.Get()
	}, func(tab, _ int) {
		if tab == 1 {
			a.RefreshNotificationsAsync()
		} else {
			a.RefreshQuickStateAsync()
		}
	})

	// Header: title, live battery pill, refresh & wireless entry
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6)).Children(func() {
		ui.Text("设备控制中心").Style(s.FontSize(13), s.FontWeight(s.Semibold), s.NoShrink(true))

		ui.Show(func() bool {
			return isConnected() && a.quickState.Get().BatteryKnown
		}, func() {
			ui.Row().Style(
				s.Align(s.Center),
				s.Gap(3),
				s.Padding(2, 6),
				s.Radius(999),
				s.Background(surfaceSubtle),
				s.BorderWidth(1),
				s.BorderColor(s.Palette.Border),
				s.NoShrink(true),
			).Children(func() {
				ui.Icon(func() *ui.SVG {
					if a.quickState.Get().BatteryCharging {
						return icoBatteryCharging
					}
					return icoBattery
				}).Style(s.Width(11), s.Height(11), s.TextColor(func() s.Color {
					if a.quickState.Get().BatteryCharging {
						return s.Palette.Success
					}
					return s.Palette.TextMuted
				}))
				ui.Text(func() string {
					qs := a.quickState.Get()
					if qs.BatteryCharging {
						return fmt.Sprintf("%d%% · 充电中", qs.BatteryLevel)
					}
					return fmt.Sprintf("%d%%", qs.BatteryLevel)
				}).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.NoWrap(true))
			})
		})

		ui.Spacer()

		ui.ButtonBase().
			Label("刷新连接").
			Tooltip("刷新设备、快捷状态与通知").
			Style(s.Of(presetChipStyle, s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(4))).
			Disabled(a.refreshingDevice).
			OnClick(func() {
				a.RefreshDeviceAsync(true)
				if a.controlCenterTab.Peek() == 1 {
					a.RefreshNotificationsAsync()
				}
			}).
			Children(func() {
				ui.Icon(icoRefresh).Style(s.Width(11), s.Height(11))
				ui.Text("刷新").Style(s.FontSize(11.5))
			})

		ui.ButtonBase().
			Label("无线配对").
			Style(s.Of(presetChipStyle, s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(4))).
			OnClick(func() {
				a.showDevicePopover.Set(false)
				a.showWireless.Set(true)
			}).
			Children(func() {
				ui.Icon(icoWifi).Style(s.Width(11), s.Height(11))
				ui.Text("无线").Style(s.FontSize(11.5))
			})
	})

	ui.Segmented(a.controlCenterTab, "快捷控制", "通知").FillEqually().Label("控制中心分组")

	notifCountsMemo := ui.NewMemo(func() notifCounts {
		var cnt notifCounts
		for _, n := range a.notifications.Get() {
			if n.IsOngoing {
				cnt.Ongoing++
			} else {
				cnt.Regular++
			}
		}
		return cnt
	})

	notifViewMemo := ui.NewMemoFunc(func() []notifDisplayItem {
		raw := a.notifications.Get()
		showOngoing := a.showOngoingNotifs.Get()
		cards := a.cards.Get()

		cardByPkg := make(map[string]AppCard, len(cards))
		for _, card := range cards {
			k := strings.ToLower(strings.TrimSpace(card.Entry.Package))
			if k != "" {
				cardByPkg[k] = card
			}
		}

		now := time.Now()
		var out []notifDisplayItem
		for _, n := range raw {
			if n.IsOngoing && !showOngoing {
				continue
			}
			appName := fallbackAppName(n.Package, n.ChannelName)
			if n.IsSystem {
				appName = "系统通知"
			}
			var bmp *ui.Bitmap
			badgeText := scrcpy.GetBadgeText(appName)
			badgeColor := s.Hex(scrcpy.GetBadgeColor(n.Package))
			if card, ok := cardByPkg[strings.ToLower(strings.TrimSpace(n.Package))]; ok {
				bmp = card.Bitmap
				if strings.TrimSpace(card.Entry.Name) != "" {
					appName = strings.TrimSpace(card.Entry.Name)
				}
				if card.BadgeText != "" {
					badgeText = card.BadgeText
				}
				badgeColor = card.BadgeColor
			}

			titleLine := strings.TrimSpace(n.Title)
			if titleLine == "" {
				titleLine = appName
			}
			bodyLine := strings.TrimSpace(n.Text)
			if bodyLine == "" {
				bodyLine = strings.TrimSpace(n.SubText)
			}
			key := n.Key
			if key == "" {
				key = fmt.Sprintf("%s|%s|%d", n.Package, titleLine, n.WhenMs)
			}
			label := appName + " 通知：" + titleLine
			if bodyLine != "" {
				label += " - " + bodyLine
			}
			out = append(out, notifDisplayItem{
				Key:        key,
				Notif:      n,
				AppName:    appName,
				Bitmap:     bmp,
				BadgeText:  badgeText,
				BadgeColor: badgeColor,
				Label:      label,
				TitleLine:  titleLine,
				BodyLine:   bodyLine,
				TimeText:   formatRelativeTime(n.WhenMs, now),
			})
		}
		return out
	}, notifDisplayEqual)

	ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0)).Children(func() {
		ui.TabPanels(a.controlCenterTab,
			// Tab 0: 非主屏快捷控制
			func() {
				ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
					// Multi-device switcher
					ui.Show(func() bool { return len(devicesMemo.Get()) > 1 }, func() {
						ui.Column().Style(s.Width(s.Fill), s.Gap(4), s.Padding(8), s.Radius(10), s.Background(surfaceSubtle), s.BorderWidth(1), s.BorderColor(s.Palette.Border)).Children(func() {
							ui.Text("已连接设备（点击切换）").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
							ui.For(devicesMemo, func(d scrcpy.ConnectedDevice) string { return d.Serial + "|" + d.Address }, func(d scrcpy.ConnectedDevice) {
								serial := d.Serial
								subtitle := scrcpy.FormatDeviceSubtitle(d)
								tooltip := d.Label
								if serial != "" {
									tooltip = d.Label + "\n" + serial
								}
								devIcon := icoUsb
								if d.IsWireless {
									devIcon = icoWifi
								}
								ui.ButtonBase().
									Label(d.Label).
									Tooltip(tooltip).
									Style(
										s.Direction(s.Horizontal),
										s.Width(s.Fill),
										s.Align(s.Center),
										s.Gap(8),
										s.Padding(5, 8),
										s.Radius(7),
										s.Cursor(s.CursorPointer),
										s.Hover(s.Background(s.Palette.SurfaceHover)),
										s.Dynamic(func() s.Attr {
											if a.device.Get().SelectedSerial == serial {
												return s.Of(s.Background(accentSoftBg), s.TextColor(accentSoftText))
											}
											return s.Attr{}
										}),
									).
									OnClick(func() {
										a.SelectDevice(serial)
										a.showDevicePopover.Set(false)
									}).
									Children(func() {
										ui.Icon(devIcon).Style(s.Width(13), s.Height(13), s.NoShrink(true))
										ui.Text(d.Label).Style(s.FontSize(12), s.FontWeight(s.Medium), s.Grow(1), s.MinWidth(0), s.SingleLine(true))
										if subtitle != "" {
											ui.Text(subtitle).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.MaxWidth(145), s.SingleLine(true), s.NoShrink(true))
										}
										ui.Show(func() bool { return a.device.Get().SelectedSerial == serial }, func() {
											ui.Icon(icoCheck).Style(s.Width(13), s.Height(13), s.NoShrink(true))
										})
									})
							})
						})
					})

					// mDNS quick reconnect when offline
					ui.Show(func() bool { return !isConnected() && len(mdnsMemo.Get()) > 0 }, func() {
						ui.Column().Style(s.Width(s.Fill), s.Gap(4), s.Padding(8), s.Radius(10), s.Background(accentSoftBg), s.BorderWidth(1), s.BorderColor(accentSoftBorder)).Children(func() {
							ui.Text("发现局域网无线设备").Style(s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(accentSoftText))
							ui.For(mdnsMemo, func(svc scrcpy.MDNSService) string { return svc.Address }, func(svc scrcpy.MDNSService) {
								addr := svc.Address
								ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6)).Children(func() {
									ui.Text(addr).Style(s.FontSize(12), s.FontWeight(s.Medium), s.Grow(1), s.SingleLine(true))
									ui.PrimaryButton("重连").Style(smallBtnStyle).OnClick(func() {
										a.showDevicePopover.Set(false)
										a.ConnectWirelessAsync(addr)
									})
								})
							})
						})
					})

					// 2x2 Direct Non-Main-Screen Toggles (popover remains open)
					ui.Box().Style(s.Width(s.Fill), s.Columns(s.Repeat(2, s.Fr(1))), s.Gap(7)).Children(func() {
						renderQuickTile(icoBellOff, "勿扰模式", "",
							func() string {
								if a.dndEnabled.Get() {
									return "已开启 · 点击关闭"
								}
								return "已关闭 · 点击开启"
							},
							func() bool { return !isConnected() },
							func() bool { return a.dndEnabled.Get() },
							func() { a.ToggleDNDAsync() },
						)

						renderQuickTile(icoBluetooth, "蓝牙", "",
							func() string {
								if a.quickState.Get().BluetoothEnabled {
									return "已开启 · 点击关闭"
								}
								return "已关闭 · 点击开启"
							},
							func() bool { return !isConnected() },
							func() bool { return a.quickState.Get().BluetoothEnabled },
							func() { a.ToggleBluetoothAsync() },
						)

						renderQuickTile(icoZap, "省电模式", "",
							func() string {
								if a.quickState.Get().PowerSaverEnabled {
									return "已开启 · 点击关闭"
								}
								return "已关闭 · 点击开启"
							},
							func() bool { return !isConnected() },
							func() bool { return a.quickState.Get().PowerSaverEnabled },
							func() { a.TogglePowerSaverAsync() },
						)

						renderQuickTile(icoRotateCw, "自动旋转", "",
							func() string {
								if a.quickState.Get().AutoRotateEnabled {
									return "已开启 · 点击锁定"
								}
								return "已锁定 · 点击开启"
							},
							func() bool { return !isConnected() },
							func() bool { return a.quickState.Get().AutoRotateEnabled },
							func() { a.ToggleAutoRotateAsync() },
						)
					})

					// Brightness slider + Auto chip (non-main-screen)
					ui.Row().Style(
						s.Width(s.Fill),
						s.Align(s.Center),
						s.Gap(8),
						s.Padding(7, 10),
						s.Radius(10),
						s.Background(surfaceSubtle),
						s.BorderWidth(1),
						s.BorderColor(s.Palette.Border),
					).Children(func() {
						ui.Icon(icoSun).Style(s.Width(14), s.Height(14), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))

						ui.Slider(a.brightnessSlider, 5, 100).
							Label("屏幕亮度").
							Disabled(func() bool { return !isConnected() }).
							Style(s.Grow(1), s.MinWidth(0)).
							OnChange(func() {
								a.ScheduleSetBrightness(int(math.Round(a.brightnessSlider.Peek())))
							})

						ui.Text(func() string {
							pct := a.quickState.Get().BrightnessPct
							if pct < 0 {
								pct = int(math.Round(a.brightnessSlider.Get()))
							}
							return fmt.Sprintf("%d%%", pct)
						}).Style(s.Width(32), s.TextAlign(s.End), s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))

						ui.ButtonBase().
							Label("自动亮度").
							Tooltip("切换手机自动调节亮度").
							Disabled(func() bool { return !isConnected() }).
							Style(s.Dynamic(func() s.Attr {
								if a.quickState.Get().AutoBrightness {
									return presetChipActiveStyle
								}
								return presetChipStyle
							})).
							OnClick(func() { a.ToggleAutoBrightnessAsync() }).
							Children(func() {
								ui.Text("自动")
							})
					})

					// Persistent Volume, Media & Sleep strip
					ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Align(s.Center)).Children(func() {
						renderMediaBtn(icoVolumeDown, "音量 -", "音量 - (Alt+↓)", isConnected, func() { a.AdjustVolumeAsync(-1) })
						renderMediaBtn(icoVolumeMute, "静音 / 取消静音", "静音 / 取消静音", isConnected, func() { a.ToggleMuteAsync() })
						renderMediaBtn(icoVolumeUp, "音量 +", "音量 + (Alt+↑)", isConnected, func() { a.AdjustVolumeAsync(1) })

						ui.Box().Style(s.Width(1), s.Height(18), s.Background(s.Palette.Border), s.NoShrink(true))

						renderMediaBtn(icoPlayPause, "播放 / 暂停", "媒体播放 / 暂停", isConnected, func() { a.MediaPlayPauseAsync() })
						renderMediaBtn(icoPower, "立即锁屏休眠", "立即锁屏休眠", isConnected, func() { a.SleepDeviceAsync() })
					})

					// Main-screen mirror fallback strip (3 columns)
					ui.Box().Style(s.Width(s.Fill), s.Columns(s.Repeat(3, s.Fr(1))), s.Gap(6)).Children(func() {
						ui.ButtonBase().
							Label("息屏镜像").
							Tooltip("息屏启动手机主屏 (-S)").
							Style(popoverSubBtnStyle).
							OnClick(func() {
								a.showDevicePopover.Set(false)
								a.LaunchMainDisplayWithOptions(true)
							}).
							Children(func() {
								ui.Icon(icoMoon).Style(s.Width(12), s.Height(12))
								ui.Text("息屏镜像").Style(s.FontSize(11.5), s.SingleLine(true))
							})

						ui.ButtonBase().
							Label("查看通知").
							Tooltip("打开主屏并展开原生通知栏").
							Disabled(func() bool { return !isConnected() }).
							Style(popoverSubBtnStyle).
							OnClick(func() {
								a.showDevicePopover.Set(false)
								a.LaunchNotifications()
							}).
							Children(func() {
								ui.Icon(icoMonitor).Style(s.Width(12), s.Height(12))
								ui.Text("主屏通知").Style(s.FontSize(11.5), s.SingleLine(true))
							})

						ui.ButtonBase().
							Label("快捷设置").
							Tooltip("打开主屏并展开系统快捷面板").
							Disabled(func() bool { return !isConnected() }).
							Style(popoverSubBtnStyle).
							OnClick(func() {
								a.showDevicePopover.Set(false)
								a.LaunchQuickSettings()
							}).
							Children(func() {
								ui.Icon(icoSliders).Style(s.Width(12), s.Height(12))
								ui.Text("主屏设置").Style(s.FontSize(11.5), s.SingleLine(true))
							})
					})

					ui.Text("投屏快捷键：Alt+O 息屏 · Alt+Shift+O 亮屏 · Alt+N 通知").
						Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.Width(s.Fill), s.TextAlign(s.Center))
				})
			},
			// Tab 1: 非主屏轻桥接通知列表
			func() {
				ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
					ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6)).Children(func() {
						ui.Text(func() string {
							cnt := notifCountsMemo.Get()
							if a.showOngoingNotifs.Get() {
								return fmt.Sprintf("共 %d 条（含 %d 条常驻）", cnt.Regular+cnt.Ongoing, cnt.Ongoing)
							}
							if cnt.Ongoing > 0 {
								return fmt.Sprintf("%d 条新通知 · %d 条常驻已折叠", cnt.Regular, cnt.Ongoing)
							}
							return fmt.Sprintf("%d 条活动通知", cnt.Regular)
						}).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.Grow(1), s.SingleLine(true))

						ui.Show(func() bool { return notifCountsMemo.Get().Ongoing > 0 }, func() {
							ui.ButtonBase().
								Label("显示或隐藏常驻通知").
								Style(s.Dynamic(func() s.Attr {
									if a.showOngoingNotifs.Get() {
										return presetChipActiveStyle
									}
									return presetChipStyle
								})).
								OnClick(func() { a.showOngoingNotifs.Set(!a.showOngoingNotifs.Peek()) }).
								Children(func() {
									ui.Text(func() string {
										return fmt.Sprintf("常驻 (%d)", notifCountsMemo.Get().Ongoing)
									})
								})
						})

						ui.ButtonBase().
							Label("主屏展开通知").
							Tooltip("打开主屏并展开完整系统通知栏").
							Disabled(func() bool { return !isConnected() }).
							Style(s.Of(presetChipStyle, s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(4))).
							OnClick(func() {
								a.showDevicePopover.Set(false)
								a.LaunchNotifications()
							}).
							Children(func() {
								ui.Icon(icoMonitor).Style(s.Width(11), s.Height(11))
								ui.Text("主屏展开")
							})
					})

					ui.Show(func() bool { return !isConnected() }, func() {
						ui.Column().Style(sectionBoxStyle, s.Align(s.Center), s.Padding(20, 12), s.Gap(6)).Children(func() {
							ui.Icon(icoWifiOff).Style(s.Width(20), s.Height(20), s.TextColor(s.Palette.TextMuted))
							ui.Text("未连接手机").Style(s.FontSize(13), s.FontWeight(s.Semibold))
							ui.Text("连接 USB 或无线 ADB 后可免 APK 读取通知").Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted))
						})
					}, func() {
						ui.Show(a.loadingNotifs, func() {
							ui.Row().Style(sectionBoxStyle, s.Justify(s.Center), s.Align(s.Center), s.Padding(18, 12), s.Gap(8)).Children(func() {
								ui.Spinner().Style(s.Width(14), s.Height(14), s.TextColor(s.Palette.Accent))
								ui.Text("正在读取手机通知...").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
							})
						}, func() {
							ui.Show(func() bool { return len(notifViewMemo.Get()) == 0 }, func() {
								ui.Column().Style(sectionBoxStyle, s.Align(s.Center), s.Padding(18, 12), s.Gap(6)).Children(func() {
									ui.Icon(icoBell).Style(s.Width(18), s.Height(18), s.TextColor(s.Palette.TextMuted))
									ui.Text("暂无新通知").Style(s.FontSize(12.5), s.FontWeight(s.Semibold))
									ui.Show(func() bool {
										return notifCountsMemo.Get().Ongoing > 0 && !a.showOngoingNotifs.Get()
									}, func() {
										ui.Button(func() string {
											return fmt.Sprintf("显示 %d 条常驻通知", notifCountsMemo.Get().Ongoing)
										}).Style(smallBtnStyle).OnClick(func() {
											a.showOngoingNotifs.Set(true)
										})
									})
									ui.Text("免装手机端 APK · 通过 ADB 只读桥接").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
								})
							}, func() {
								ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
									ui.For(notifViewMemo, func(it notifDisplayItem) string { return it.Key }, func(it notifDisplayItem) {
										notif := it.Notif
										ui.ButtonBase().
											Label(it.Label).
											Tooltip(func() string {
												if notif.IsSystem {
													return "系统通知，点击打开主屏通知栏"
												}
												return "点击以虚拟屏打开 " + it.AppName
											}).
											Style(notifRowStyle).
											OnClick(func() {
												a.showDevicePopover.Set(false)
												a.LaunchNotificationApp(notif)
											}).
											Children(func() {
												if it.Bitmap != nil {
													ui.Box().Style(s.Width(32), s.Height(32), s.Radius(8), s.Overflow(s.Clip), s.NoShrink(true)).Children(func() {
														ui.Image(it.Bitmap).Fit(ui.Cover).Style(s.Width(s.Fill), s.Height(s.Fill))
													})
												} else {
													ui.Box().Style(
														s.Width(32),
														s.Height(32),
														s.Radius(8),
														s.Align(s.Center),
														s.Justify(s.Center),
														s.Background(it.BadgeColor),
														s.NoShrink(true),
													).Children(func() {
														ui.Text(it.BadgeText).Style(s.FontSize(12), s.FontWeight(s.Bold), s.TextColor(s.Hex("#ffffff")))
													})
												}

												ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
													ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(5)).Children(func() {
														ui.Text(it.AppName).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
														if notif.IsOngoing {
															ui.Text("常驻").Style(pillBaseStyle, s.Background(sysBg), s.TextColor(sysTxt))
														}
														ui.Spacer()
														if it.TimeText != "" {
															ui.Text(it.TimeText).Style(s.FontSize(10.5), s.TextColor(s.Palette.TextMuted), s.NoWrap(true))
														}
													})
													ui.Text(it.TitleLine).Style(s.FontSize(12.5), s.FontWeight(s.Semibold), s.SingleLine(true))
													if it.BodyLine != "" {
														ui.Text(it.BodyLine).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.MaxLines(2))
													}
												})

												if notif.IsSystem {
													ui.Icon(icoMonitor).Style(s.Width(13), s.Height(13), s.TextColor(s.Palette.TextMuted), s.NoShrink(true), s.Margin(2, 0, 0, 0))
												} else {
													ui.Icon(icoExternalLink).Style(s.Width(13), s.Height(13), s.TextColor(s.Palette.TextMuted), s.NoShrink(true), s.Margin(2, 0, 0, 0))
												}
											})
									})
								})
							})
						})
					})

					ui.Text("点击应用通知以虚拟屏直达 · 需快捷回复请点「主屏展开」").
						Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.Width(s.Fill), s.TextAlign(s.Center))
				})
			},
		)
	})
}

func renderQuickTile(icon *ui.SVG, title, staticSub string, dynamicSub func() string, disabled func() bool, active func() bool, onClick func()) {
	btn := ui.ButtonBase().
		Label(title).
		OnClick(onClick)
	if disabled != nil {
		btn.Disabled(disabled)
	}
	if active != nil {
		btn.Style(s.Dynamic(func() s.Attr {
			if active() {
				return quickTileActiveStyle
			}
			return quickTileStyle
		}))
	} else {
		btn.Style(quickTileStyle)
	}
	btn.Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6)).Children(func() {
			ui.Icon(icon).Style(s.Width(14), s.Height(14), s.NoShrink(true))
			ui.Text(title).Style(s.FontSize(12.5), s.FontWeight(s.Semibold), s.SingleLine(true))
		})
		if dynamicSub != nil {
			ui.Text(dynamicSub).Style(s.FontSize(11), s.Opacity(0.78), s.SingleLine(true))
		} else {
			ui.Text(staticSub).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
		}
	})
}

func renderMediaBtn(icon *ui.SVG, label, tooltip string, isConnected func() bool, onClick func()) {
	ui.ButtonBase().
		Label(label).
		Tooltip(tooltip).
		Disabled(func() bool { return !isConnected() }).
		Style(mediaBtnStyle).
		OnClick(onClick).
		Children(func() {
			ui.Icon(icon).Style(s.Width(15), s.Height(15))
		})
}

func (a *App) renderActionBar(filteredCards *ui.Memo[[]AppCard]) {
	ui.Row().Style(actionBarStyle).Children(func() {
		ui.SearchField(a.searchQuery).
			Placeholder("搜索应用...").
			Tooltip("搜索已添加应用 (Ctrl+K)").
			Label("搜索已添加应用").
			Ref(&a.searchInput).
			Style(s.Grow(1), s.MinWidth(120), s.MaxWidth(240))

		ui.Show(func() bool { return len(a.cards.Get()) > 0 }, func() {
			ui.Text(func() string {
				total := len(a.cards.Get())
				shown := len(filteredCards.Get())
				if strings.TrimSpace(a.searchQuery.Get()) != "" {
					return fmt.Sprintf("%d / %d", shown, total)
				}
				return fmt.Sprintf("%d 个应用", total)
			}).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.NoWrap(true), s.NoShrink(true))
		})

		ui.Spacer()

		ui.ButtonBase().
			Label("息屏启动").
			Tooltip("开启后默认息屏启动应用和主屏 (-S)").
			Style(s.Dynamic(func() s.Attr {
				if a.turnScreenOff.Get() {
					return toolbarToggleActiveStyle
				}
				return toolbarToggleStyle
			})).
			OnClick(func() { _ = a.ToggleDefaultScreenOff() }).
			Children(func() {
				ui.Icon(icoMoon).Style(s.Width(13), s.Height(13))
				ui.Text("息屏").Style(s.FontSize(12.5), s.FontWeight(s.Medium), s.NoWrap(true))
			})

		split := ui.SplitButton("镜像主屏")
		split.Button.
			Tooltip("镜像手机当前屏幕；右键查看更多快捷操作").
			ContextMenu(a.buildMirrorMenu).
			OnClick(func() { a.LaunchMainDisplay() })
		split.Arrow.
			Label("主屏与通知快捷操作").
			Tooltip("息屏镜像、查看通知与快捷设置").
			Menu(a.buildMirrorMenu)

		ui.PrimaryButton("").
			Label("+ 添加").
			Tooltip("从手机添加应用 (Ctrl+N)").
			OnClick(func() { a.showAdd.Set(true) }).
			Children(func() {
				ui.Icon(icoPlus).Style(s.Width(14), s.Height(14))
				ui.Text("添加").Style(s.NoWrap(true))
			})
	})
}

func (a *App) renderContextBanner() {
	bannerMode := ui.NewMemo(func() string {
		if a.activeVersion.Get() == "" {
			return "no-runtime"
		}
		dev := a.device.Get()
		if dev.State == scrcpy.StateUnauthorized {
			return "unauthorized"
		}
		if dev.State == scrcpy.StateDisconnected && len(dev.MDNSServices) > 0 {
			return "mdns"
		}
		return ""
	})
	mdnsAddr := ui.NewMemo(func() string {
		dev := a.device.Get()
		if dev.State == scrcpy.StateDisconnected && len(dev.MDNSServices) > 0 {
			return dev.MDNSServices[0].Address
		}
		return ""
	})

	ui.Show(func() bool { return bannerMode.Get() != "" }, func() {
		ui.Box().Style(s.Width(s.Fill), s.Padding(10, 14, 0, 14)).Children(func() {
			ui.Dynamic(func() {
				switch bannerMode.Get() {
				case "no-runtime":
					ui.Row().Style(
						s.Width(s.Fill),
						s.Padding(8, 12),
						s.Gap(8),
						s.Align(s.Center),
						s.Radius(9),
						s.Background(bannerWarnBg),
						s.BorderWidth(1),
						s.BorderColor(bannerWarnBorder),
					).Children(func() {
						ui.Icon(icoAlertTriangle).Style(s.Width(15), s.Height(15), s.TextColor(bannerWarnText), s.NoShrink(true))
						ui.Text("尚未安装 scrcpy 内核，一键下载官方版本后即可投屏。").
							Style(s.Grow(1), s.MinWidth(0), s.FontSize(12), s.TextColor(bannerWarnText), s.SingleLine(true))
						ui.PrimaryButton("立即安装").Style(smallBtnStyle).OnClick(func() { a.showRuntime.Set(true) })
					})
				case "unauthorized":
					ui.Row().Style(
						s.Width(s.Fill),
						s.Padding(8, 12),
						s.Gap(8),
						s.Align(s.Center),
						s.Radius(9),
						s.Background(bannerWarnBg),
						s.BorderWidth(1),
						s.BorderColor(bannerWarnBorder),
					).Children(func() {
						ui.Icon(icoAlertTriangle).Style(s.Width(15), s.Height(15), s.TextColor(bannerWarnText), s.NoShrink(true))
						ui.Text("手机尚未授权调试，请在手机屏幕勾选「始终允许」并确认。").
							Style(s.Grow(1), s.MinWidth(0), s.FontSize(12), s.TextColor(bannerWarnText), s.SingleLine(true))
						ui.Button("重新检测").Style(smallBtnStyle).Disabled(a.refreshingDevice).OnClick(func() { a.RefreshDeviceAsync(true) })
					})
				case "mdns":
					ui.Row().Style(
						s.Width(s.Fill),
						s.Padding(8, 12),
						s.Gap(8),
						s.Align(s.Center),
						s.Radius(9),
						s.Background(accentSoftBg),
						s.BorderWidth(1),
						s.BorderColor(accentSoftBorder),
					).Children(func() {
						ui.Icon(icoWifi).Style(s.Width(15), s.Height(15), s.TextColor(accentSoftText), s.NoShrink(true))
						ui.Text(func() string {
							return "发现局域网无线调试设备：" + mdnsAddr.Get()
						}).Style(s.Grow(1), s.MinWidth(0), s.FontSize(12), s.TextColor(accentSoftText), s.SingleLine(true))
						ui.PrimaryButton("一键重连").Style(smallBtnStyle).OnClick(func() {
							if addr := mdnsAddr.Peek(); addr != "" {
								a.ConnectWirelessAsync(addr)
							}
						})
					})
				}
			})
		})
	})
}

func (a *App) renderBody(filteredCards *ui.Memo[[]AppCard]) {
	hasApps := func() bool { return len(a.cards.Get()) > 0 }
	hasFiltered := func() bool { return len(filteredCards.Get()) > 0 }

	ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0)).Children(func() {
		ui.Show(func() bool { return !hasApps() }, func() {
			ui.Column().Style(
				s.Width(s.Fill),
				s.Height(s.Fill),
				s.Align(s.Center),
				s.Justify(s.Center),
				s.Gap(10),
				s.Padding(28),
			).Children(func() {
				ui.Box().Style(
					s.Width(52),
					s.Height(52),
					s.Radius(14),
					s.Align(s.Center),
					s.Justify(s.Center),
					s.Background(accentSoftBg),
					s.BorderWidth(1),
					s.BorderColor(accentSoftBorder),
					s.TextColor(accentSoftText),
				).Children(func() {
					ui.Icon(icoSmartphone).Style(s.Width(24), s.Height(24))
				})
				ui.Text("还没有添加任何应用").Style(s.FontSize(15.5), s.FontWeight(s.Semibold))
				ui.Text("从已连接的手机读取应用列表，一键添加独立虚拟屏启动卡片").Style(mutedLabelStyle)
				ui.Row().Style(s.Gap(8), s.Margin(6, 0, 0, 0)).Children(func() {
					ui.PrimaryButton("从手机添加应用").
						OnClick(func() { a.showAdd.Set(true) })
					ui.Button("镜像主屏").
						OnClick(func() { a.LaunchMainDisplay() })
				})
			})
		}, func() {
			ui.Show(func() bool { return !hasFiltered() }, func() {
				ui.Column().Style(
					s.Width(s.Fill),
					s.Height(s.Fill),
					s.Align(s.Center),
					s.Justify(s.Center),
					s.Gap(8),
					s.Padding(24),
				).Children(func() {
					ui.Icon(icoSearch).Style(s.Width(26), s.Height(26), s.TextColor(s.Palette.TextMuted))
					ui.Text("未找到匹配的应用").Style(s.FontSize(14.5), s.FontWeight(s.Semibold))
					ui.Text("尝试更换关键词，或清空搜索条件查看全部卡片").Style(mutedLabelStyle)
					ui.Button("清空搜索").
						Style(s.Margin(4, 0, 0, 0)).
						OnClick(func() { a.searchQuery.Set("") })
				})
			}, func() {
				ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill), s.Padding(14)).Children(func() {
					ui.Box().Style(cardGridStyle).Children(func() {
						ui.For(filteredCards, func(card AppCard) string { return card.Key }, a.renderCard)
					})
				})
			})
		})
	})
}

func (a *App) renderCard(card AppCard) {
	displayName := strings.TrimSpace(card.Entry.Name)
	if displayName == "" {
		displayName = card.Entry.Package
	}
	hasCustomDisplay := strings.TrimSpace(card.Entry.Display) != ""
	dragOver := ui.NewSignal(false)

	ui.ButtonBase().
		Group().
		Label(displayName).
		Tooltip(displayName+"\n"+card.Entry.Package).
		Style(cardStyle, s.When(dragOver, cardDragOverStyle)).
		OnClick(func() { a.LaunchApp(card.Index, false) }).
		OnFileDragOver(dragOver.Set).
		OnFileDrop(func(files []string) { a.HandleCardFileDrop(card.Index, files) }).
		ContextMenu(func(m *ui.Menu) { a.buildCardMenu(m, card) }).
		Children(func() {
			if card.Entry.NoAudio || hasCustomDisplay {
				ui.Row().Style(
					s.Position(s.Absolute),
					s.Top(7),
					s.Left(8),
					s.Gap(3),
					s.Align(s.Center),
				).Children(func() {
					if card.Entry.NoAudio {
						ui.Box().Style(s.Padding(2, 5), s.Radius(5), s.Background(muteBg), s.TextColor(muteText)).Children(func() {
							ui.Icon(icoVolumeMute).Style(s.Width(10), s.Height(10))
						})
					}
					if hasCustomDisplay {
						if card.IsPortrait {
							ui.Text("竖").Style(pillBaseStyle, s.Background(portraitBg), s.TextColor(portraitTxt))
						} else {
							ui.Text("自").Style(pillBaseStyle, s.Background(customBg), s.TextColor(customTxt))
						}
					}
				})
			}

			ui.ButtonBase().
				Label(displayName + " 更多操作").
				Tooltip("更多操作").
				Style(cardMenuBtnStyle).
				Menu(func(m *ui.Menu) { a.buildCardMenu(m, card) }).
				Children(func() {
					ui.Icon(icoMore).Style(s.Width(13), s.Height(13), s.TextColor(s.Palette.TextMuted))
				})

			if card.Bitmap != nil {
				ui.Box().Style(cardIconBoxStyle).Children(func() {
					ui.Image(card.Bitmap).Fit(ui.Cover).Style(s.Width(s.Fill), s.Height(s.Fill))
				})
			} else {
				fontSz := float32(17)
				if len([]rune(card.BadgeText)) == 1 {
					fontSz = 20
				}
				ui.Box().Style(cardIconBoxStyle, s.Background(card.BadgeColor)).Children(func() {
					ui.Text(card.BadgeText).Style(
						s.FontSize(fontSz),
						s.FontWeight(s.Bold),
						s.TextColor(s.Hex("#ffffff")),
					)
				})
			}

			ui.Text(displayName).Style(
				s.Width(s.Fill),
				s.SingleLine(true),
				s.TextAlign(s.Center),
				s.FontSize(12.5),
				s.FontWeight(s.Medium),
			)

			ui.Show(dragOver, func() {
				ui.Box().Style(
					s.Position(s.Absolute),
					s.Bottom(6),
					s.Padding(2, 8),
					s.Radius(999),
					s.Background(s.Palette.Accent),
					s.TextColor(s.Palette.AccentText),
				).Children(func() {
					ui.Text("松开更换图标").Style(s.FontSize(10.5), s.FontWeight(s.Semibold), s.NoWrap(true))
				})
			})
		})
}

func (a *App) buildCardMenu(m *ui.Menu, card AppCard) {
	total := len(a.cards.Peek())
	idx := card.Index

	m.Item("启动").Icon(micoPlay).OnClick(func() {
		a.LaunchApp(idx, false)
	})
	m.Item("静音启动 (无音频)").Icon(micoMute).OnClick(func() {
		a.LaunchApp(idx, true)
	})
	m.Item("息屏启动 (-S)").Icon(micoMoon).OnClick(func() {
		a.LaunchAppWithOptions(idx, false, true)
	})
	m.Separator()
	m.Item("编辑名称与参数...").Icon(micoEdit).OnClick(func() {
		copyCard := card
		a.editingCard.Set(&copyCard)
	})
	m.Item("从手机获取图标").Icon(micoDownload).OnClick(func() {
		a.FetchAppIconAsync(idx)
	})
	m.Item("更换本地图标...").Icon(micoImage).OnClick(func() {
		a.PickAppIconAsync(idx)
	})
	m.Item("恢复默认徽章").Icon(micoReset).Disabled(!card.HasIcon).OnClick(func() {
		a.ResetAppIcon(idx)
	})
	m.Item("前移").Icon(micoLeft).Disabled(idx <= 0).OnClick(func() {
		_ = a.MoveApp(idx, -1)
	})
	m.Item("后移").Icon(micoRight).Disabled(idx >= total-1).OnClick(func() {
		_ = a.MoveApp(idx, 1)
	})
	m.Separator()
	m.Item("删除").Icon(micoTrash).Danger().OnClick(func() {
		_ = a.DeleteApp(idx)
	})
}

func (a *App) buildMirrorMenu(m *ui.Menu) {
	m.Item("镜像主屏").Icon(micoMonitor).OnClick(func() {
		a.LaunchMainDisplay()
	})
	m.Item("息屏镜像主屏 (-S)").Icon(micoMoon).Trailing("Alt+O").OnClick(func() {
		a.LaunchMainDisplayWithOptions(true)
	})
	m.Separator()
	m.Item("查看通知（主屏展开）").Icon(micoBell).Trailing("Alt+N").OnClick(func() {
		a.LaunchNotifications()
	})
	m.Item("快捷设置（主屏展开）").Icon(micoSliders).OnClick(func() {
		a.LaunchQuickSettings()
	})
}

func (a *App) renderFooter() {
	ui.Row().Style(footerBarStyle).Children(func() {
		ui.Show(func() bool {
			k := a.footerKind.Get()
			return k == "error" || k == "success"
		}, func() {
			ui.Box().Style(
				s.Width(6),
				s.Height(6),
				s.Radius(999),
				s.NoShrink(true),
				s.Background(func() s.Color {
					if a.footerKind.Get() == "error" {
						return s.Palette.Danger
					}
					return s.Palette.Success
				}),
			)
		})

		ui.Text(func() string {
			t := a.footerTip.Get()
			if t == "" {
				return defaultFooterTip
			}
			return t
		}).Style(
			s.Grow(1),
			s.MinWidth(0),
			s.SingleLine(true),
			s.FontSize(11.5),
			s.TextColor(func() s.Color {
				switch a.footerKind.Get() {
				case "error":
					return s.Palette.Danger
				case "success":
					return s.Palette.Success
				default:
					return s.Palette.TextMuted
				}
			}),
		)

		ui.ButtonBase().
			Label(func() string {
				v := a.activeVersion.Get()
				if v == "" {
					return "安装 scrcpy"
				}
				return fmt.Sprintf("scrcpy %s", v)
			}).
			Tooltip("管理上游 scrcpy 版本（下载 / 切换 / 回滚）").
			Style(footerGhostBtnStyle).
			OnClick(func() { a.showRuntime.Set(true) }).
			Children(func() {
				ui.Box().Style(
					s.Width(6),
					s.Height(6),
					s.Radius(999),
					s.NoShrink(true),
					s.Background(func() s.Color {
						if a.activeVersion.Get() == "" {
							return s.Palette.Warning
						}
						return s.Palette.Success
					}),
				)
				ui.Icon(icoPackage).Style(s.Width(12), s.Height(12))
				ui.Text(func() string {
					v := a.activeVersion.Get()
					if v == "" {
						return "安装 scrcpy"
					}
					return fmt.Sprintf("scrcpy %s", v)
				}).Style(s.FontSize(11.5), s.NoWrap(true))
			})

		ui.ButtonBase().
			Label("打开目录").
			Tooltip("在资源管理器中打开 ScrcpyApps 目录").
			Style(footerGhostBtnStyle).
			OnClick(func() { a.OpenRootDir() }).
			Children(func() {
				ui.Icon(icoFolder).Style(s.Width(12), s.Height(12))
				ui.Text("打开目录").Style(s.FontSize(11.5), s.NoWrap(true))
			})
	})
}
