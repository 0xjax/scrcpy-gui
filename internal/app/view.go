package app

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/0xjax/scrcpy-gui/internal/config"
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
	FullBody   string
	Expandable bool
	TimeText   string
}

type notifCounts struct {
	Regular int
	Ongoing int
}

type bgAppCounts struct {
	Regular int
	KeepBg  int
}

type bgAppDisplayItem struct {
	Key        string
	Package    string
	AppName    string
	Subtitle   string
	Bitmap     *ui.Bitmap
	BadgeText  string
	BadgeColor s.Color
	KeepBg     bool
}

func bgAppDisplayEqual(x, y []bgAppDisplayItem) bool {
	if len(x) != len(y) {
		return false
	}
	for i := range x {
		a, b := x[i], y[i]
		if a.Key != b.Key ||
			a.Package != b.Package ||
			a.AppName != b.AppName ||
			a.Subtitle != b.Subtitle ||
			a.Bitmap != b.Bitmap ||
			a.BadgeText != b.BadgeText ||
			a.BadgeColor != b.BadgeColor ||
			a.KeepBg != b.KeepBg {
			return false
		}
	}
	return true
}

func (a *App) buildBackgroundAppDisplays(
	raw []scrcpy.DeviceBackgroundApp,
	recentClosed []string,
	running []RunningSession,
	cards []AppCard,
	catalog []scrcpy.DeviceAppItem,
	loadIcons bool,
	includeKeepBg bool,
) []bgAppDisplayItem {
	runningSet := make(map[string]bool, len(running))
	for _, rs := range running {
		if rs.IsMirror {
			continue
		}
		if k := strings.ToLower(strings.TrimSpace(rs.Package)); k != "" {
			runningSet[k] = true
		}
	}

	cardByPkg := make(map[string]AppCard, len(cards))
	keepBgSet := make(map[string]bool, len(cards))
	for _, card := range cards {
		if k := strings.ToLower(strings.TrimSpace(card.Entry.Package)); k != "" {
			if _, exists := cardByPkg[k]; !exists {
				cardByPkg[k] = card
			}
			if config.IsKeepBackground(card.Entry) {
				keepBgSet[k] = true
			}
		}
	}

	catalogNameByPkg := make(map[string]string, len(catalog))
	for _, it := range catalog {
		k := strings.ToLower(strings.TrimSpace(it.Package))
		name := strings.TrimSpace(it.Name)
		if k != "" && name != "" {
			if _, exists := catalogNameByPkg[k]; !exists {
				catalogNameByPkg[k] = name
			}
		}
	}

	recentSet := make(map[string]bool, len(recentClosed))
	for _, pkg := range recentClosed {
		if k := strings.ToLower(strings.TrimSpace(pkg)); k != "" {
			recentSet[k] = true
		}
	}

	seen := make(map[string]bool, len(recentClosed)+len(raw))
	var out []bgAppDisplayItem

	appendPkg := func(pkg, subtitle string, keepBg bool) {
		cleanPkg := strings.TrimSpace(pkg)
		if !scrcpy.IsValidPackageName(cleanPkg) {
			return
		}
		pkgKey := strings.ToLower(cleanPkg)
		if runningSet[pkgKey] || seen[pkgKey] {
			return
		}
		seen[pkgKey] = true

		appName := catalogNameByPkg[pkgKey]
		if appName == "" {
			appName = fallbackAppName(cleanPkg, "")
		}
		var bmp *ui.Bitmap
		if loadIcons {
			bmp = a.loadAnyBitmapForPackage(cleanPkg)
		}
		badgeText := scrcpy.GetBadgeText(appName)
		badgeColor := s.Hex(scrcpy.GetBadgeColor(cleanPkg))
		if card, ok := cardByPkg[pkgKey]; ok {
			if loadIcons && card.Bitmap != nil {
				bmp = card.Bitmap
			}
			if strings.TrimSpace(card.Entry.Name) != "" {
				appName = strings.TrimSpace(card.Entry.Name)
			}
			if card.BadgeText != "" {
				badgeText = card.BadgeText
			}
			badgeColor = card.BadgeColor
		}

		rowKey := pkgKey
		if keepBg {
			rowKey = "keep:" + pkgKey
		}

		out = append(out, bgAppDisplayItem{
			Key:        rowKey,
			Package:    cleanPkg,
			AppName:    appName,
			Subtitle:   subtitle,
			Bitmap:     bmp,
			BadgeText:  badgeText,
			BadgeColor: badgeColor,
			KeepBg:     keepBg,
		})
	}

	var keepBgRecent []string
	var keepBgRaw []scrcpy.DeviceBackgroundApp
	for _, pkg := range recentClosed {
		pkgKey := strings.ToLower(strings.TrimSpace(pkg))
		if pkgKey == "" {
			continue
		}
		if keepBgSet[pkgKey] {
			if includeKeepBg {
				keepBgRecent = append(keepBgRecent, pkg)
			}
			continue
		}
		appendPkg(pkg, "已关窗 · 后台保活", false)
	}
	for _, it := range raw {
		pkgKey := strings.ToLower(strings.TrimSpace(it.Package))
		if pkgKey == "" || runningSet[pkgKey] || seen[pkgKey] {
			continue
		}
		if keepBgSet[pkgKey] {
			if includeKeepBg {
				keepBgRaw = append(keepBgRaw, it)
			}
			continue
		}
		if !it.FromRecent && len(catalogNameByPkg) > 0 {
			_, inCard := cardByPkg[pkgKey]
			_, inCatalog := catalogNameByPkg[pkgKey]
			if !inCard && !inCatalog && !recentSet[pkgKey] {
				continue
			}
		}
		sub := it.Package
		if recentSet[pkgKey] {
			sub = "已关窗 · 后台保活"
		}
		appendPkg(it.Package, sub, false)
	}
	if includeKeepBg {
		for _, pkg := range keepBgRecent {
			appendPkg(pkg, "已关窗 · 后台保活", true)
		}
		for _, it := range keepBgRaw {
			sub := it.Package
			if recentSet[strings.ToLower(strings.TrimSpace(it.Package))] {
				sub = "已关窗 · 后台保活"
			}
			appendPkg(it.Package, sub, true)
		}
	}
	return out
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
			a.FullBody != b.FullBody ||
			a.Expandable != b.Expandable ||
			a.TimeText != b.TimeText ||
			!scrcpy.DeviceNotificationEqual(a.Notif, b.Notif) {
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
	ui.OnCleanup(func() {
		a.mu.Lock()
		if a.uiCtx == c {
			a.uiCtx = nil
		}
		a.mu.Unlock()
	})

	c.SetThemes(appLightTheme, appDarkTheme)

	vibrant := c.Vibrancy()
	bar := c.TitleBar()
	c.Root().Style(s.Dynamic(func() s.Attr {
		if vibrant.Get() {
			return s.Background(s.Transparent)
		}
		return s.Background(chromeFallbackBg)
	}))

	configureToastViewport(38)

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
			a.DismissMainPopover()
			return
		}
		a.OpenControlCenter(1)
	})
	ui.Shortcut(ui.Cmd, ui.KeyT, func() {
		if a.showDevicePopover.Peek() && a.controlCenterTab.Peek() == 2 {
			a.DismissMainPopover()
			return
		}
		a.OpenControlCenter(2)
	})
	ui.Shortcut(ui.Cmd, ui.KeyD, func() { a.OpenPhoneFilesDialog() })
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

	fileDropOver := ui.NewSignal(false)

	ui.Column().Style(
		s.Width(s.Fill),
		s.Height(s.Fill),
	).Children(func() {
		a.renderTitleBar(bar)

		ui.Column().
			Style(
				workspaceCardStyle,
				s.Dynamic(func() s.Attr {
					if vibrant.Get() {
						return s.Background(workspaceBgVibrant)
					}
					return s.Background(workspaceBgOpaque)
				}),
				s.When(fileDropOver, workspaceDropOverStyle),
			).
			OnFileDragOver(fileDropOver.Set).
			OnFileDrop(func(files []string) {
				fileDropOver.Set(false)
				a.PushFilesToPhoneAsync(files, "/sdcard/Download")
			}).
			Children(func() {
				a.renderActionBar(filteredCards)
				a.renderContextBanner()
				a.renderBody(filteredCards)

				ui.Show(fileDropOver, func() {
					ui.Row().Style(
						s.Position(s.Absolute),
						s.Bottom(16),
						s.AlignSelf(s.Center),
						s.Align(s.Center),
						s.Gap(6),
						s.Padding(7, 14),
						s.Radius(999),
						s.Background(s.Palette.Accent),
						s.TextColor(s.Palette.AccentText),
						s.Shadow(toastShadow),
					).Children(func() {
						ui.Icon(icoUpload).Style(s.Width(13), s.Height(13))
						ui.Text("松开发送到手机 /sdcard/Download").Style(s.FontSize(11.5), s.FontWeight(s.Semibold), s.NoWrap(true))
					})
				})
			})

		a.renderFooter()
	})

	a.renderAddDialog()
	a.renderEditDialog()
	a.renderSettingsDialog()
	a.renderRuntimeDialog()
	a.renderWirelessDialog()
	a.renderPhoneFilesDialog()
}

func configureToastViewport(bottomMargin float32) {
	ui.ToastViewportBase(func(v ui.Element) {
		v.Style(
			s.AlignSelf(s.Center),
			s.Margin(s.AutoMargin, 0, bottomMargin, 0),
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
			ui.Icon(icoAlertTriangle).Style(s.Width(14), s.Height(14), s.TextColor(toastDangerIcon), s.NoShrink(true))
		case "success":
			ui.Icon(icoCheck).Style(s.Width(14), s.Height(14), s.TextColor(toastSuccessIcon), s.NoShrink(true))
		default:
			ui.Icon(icoInfo).Style(s.Width(14), s.Height(14), s.TextColor(toastInfoIcon), s.NoShrink(true))
		}
		ui.Text(t.Title).Style(s.FontSize(12), s.FontWeight(s.Medium), s.SingleLine(true))
	})
}

func (a *App) renderDevicePillBadges(textMaxWidth float32, showTooltips bool, hideText func() bool) {
	ui.Box().Style(s.Width(12), s.Height(12), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true)).Children(func() {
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
	})

	renderDeviceName := func() {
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

		textAttrs := []s.Attr{s.FontSize(12), s.FontWeight(s.Medium), s.SingleLine(true), s.MinWidth(0)}
		if textMaxWidth > 0 {
			textAttrs = append(textAttrs, s.MaxWidth(textMaxWidth))
		}
		ui.Text(func() string {
			t := a.device.Get().Text
			if t == "" {
				return "正在检测设备..."
			}
			return t
		}).Style(textAttrs...)
	}
	if hideText != nil {
		ui.Show(func() bool { return !hideText() }, renderDeviceName)
	} else {
		renderDeviceName()
	}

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
			}).Style(s.FontSize(11), s.FontWeight(s.Medium), tabularNumStyle, s.TextColor(func() s.Color {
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
		badge := ui.Row()
		if showTooltips {
			badge.Tooltip("手机已开启勿扰模式（新通知将静音推送）")
		}
		badge.
			Style(
				s.Align(s.Center),
				s.Gap(3),
				s.Padding(1, 5),
				s.Radius(999),
				s.Background(bannerWarnBg),
				s.TextColor(bannerWarnText),
				s.NoShrink(true),
			).
			Children(func() {
				ui.Icon(icoDND).Style(s.Width(10), s.Height(10))
				ui.Text("勿扰").Style(s.FontSize(10.5), s.FontWeight(s.Semibold), s.NoWrap(true))
			})
	})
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
			ui.Text("ScrcpyApps").Style(s.FontSize(12.5), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text), s.LetterSpacing(-0.2), s.NoWrap(true))

			ui.Box().Style(s.Width(1), s.Height(14), s.Background(hairlineDividerColor), s.Margin(0, 2), s.NoShrink(true))

			ui.Watch(a.showDevicePopover.Get, func(cur, prev bool) {
				if prev && !cur {
					a.RecordMainPopoverClosed(a.controlCenterTab.Peek())
				}
			})

			devicePill := ui.ButtonBase().
				Label("设备连接与快捷控制").
				Tooltip("设备控制中心").
				Style(s.Dynamic(func() s.Attr {
					if a.showDevicePopover.Get() && a.controlCenterTab.Get() == 0 {
						return devicePillActiveStyle
					}
					return devicePillStyle
				})).
				OnClick(func() {
					a.ToggleMainControlCenter(0, false)
				}).
				Children(func() {
					a.renderDevicePillBadges(0, true, nil)
					ui.Icon(icoChevronDown).Style(s.Width(12), s.Height(12), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
				})

			ui.Popover(devicePill, a.showDevicePopover, a.renderDevicePopover, ui.Placement{Side: ui.SideBottom, Align: s.Start, Offset: 6})

			ui.Spacer()

			runningCount := ui.NewMemo(func() int {
				return len(a.runningSessions.Get())
			})

			bgAppCount := ui.NewMemo(func() int {
				if a.device.Get().State != scrcpy.StateConnected && len(a.recentClosedBg.Get()) == 0 {
					return 0
				}
				return len(a.buildBackgroundAppDisplays(
					a.backgroundApps.Get(),
					a.recentClosedBg.Get(),
					a.runningSessions.Get(),
					a.cards.Get(),
					a.appCatalog.Get(),
					false,
					false,
				))
			})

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
					Label("任务与后台").
					Tooltip(func() string {
						rc := runningCount.Get()
						bc := bgAppCount.Get()
						switch {
						case rc > 0 && bc > 0:
							return fmt.Sprintf("运行中 %d 个窗口 · 手机后台 %d 个应用 (Ctrl+T)", rc, bc)
						case rc > 0:
							return fmt.Sprintf("运行中 %d 个投屏窗口 (Ctrl+T)", rc)
						case bc > 0:
							return fmt.Sprintf("手机后台运行 %d 个应用 (Ctrl+T)", bc)
						default:
							return "管理投屏窗口与手机后台任务 (Ctrl+T)"
						}
					}).
					Style(s.Dynamic(func() s.Attr {
						if runningCount.Get() > 0 {
							return runningBadgePillStyle
						}
						if a.showDevicePopover.Get() && a.controlCenterTab.Get() == 2 {
							return chromeIconBtnActiveStyle
						}
						return chromeIconBtnStyle
					})).
					OnPointer(func(ev ui.PointerEvent) {
						if ev.Kind == ui.PointerPress && ev.Button == 0 {
							a.OnMainControlCenterTriggerPress(2)
						} else if ev.Kind == ui.PointerCancel {
							a.CancelMainControlCenterTriggerPress(2)
						}
					}).
					OnClick(func() {
						a.ToggleMainControlCenter(2, true)
					}).
					Children(func() {
						ui.Show(func() bool { return runningCount.Get() > 0 }, func() {
							ui.Row().Style(s.Align(s.Center), s.Gap(5)).Children(func() {
								ui.Box().Style(s.Width(6), s.Height(6), s.Radius(999), s.Background(s.Palette.Success), s.NoShrink(true))
								ui.Icon(icoLayers).Style(s.Width(13), s.Height(13))
								ui.Text(func() string {
									return fmt.Sprintf("%d", runningCount.Get())
								}).Style(s.FontSize(11.5), s.FontWeight(s.Semibold), s.NoWrap(true), tabularNumStyle)
							})
						}, func() {
							ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
								ui.Icon(icoLayers).Style(s.Width(15), s.Height(15))
								ui.Show(func() bool { return bgAppCount.Get() > 0 }, func() {
									ui.Box().Style(
										s.Position(s.Absolute),
										s.Top(4),
										s.Right(4),
										s.Width(6),
										s.Height(6),
										s.Radius(999),
										s.Background(s.Palette.TextMuted),
									)
								})
							})
						})
					})

				ui.ButtonBase().
					Label("手机通知").
					Tooltip("手机通知 (Ctrl+I)").
					Style(s.Dynamic(func() s.Attr {
						if a.showDevicePopover.Get() && a.controlCenterTab.Get() == 1 {
							return chromeIconBtnActiveStyle
						}
						return chromeIconBtnStyle
					})).
					OnPointer(func(ev ui.PointerEvent) {
						if ev.Kind == ui.PointerPress && ev.Button == 0 {
							a.OnMainControlCenterTriggerPress(1)
						} else if ev.Kind == ui.PointerCancel {
							a.CancelMainControlCenterTriggerPress(1)
						}
					}).
					OnClick(func() {
						a.ToggleMainControlCenter(1, true)
					}).
					Children(func() {
						ui.Icon(icoBell).Style(s.Width(15), s.Height(15))
						ui.Show(func() bool { return regularNotifCount.Get() > 0 }, func() {
							ui.Box().Style(
								s.Position(s.Absolute),
								s.Top(4),
								s.Right(4),
								s.Width(7),
								s.Height(7),
								s.Radius(999),
								s.Background(s.Palette.Accent),
								s.BorderWidth(1.5),
								s.BorderColor(chromeFallbackBg),
							)
						})
					})

				ui.Box().Style(s.Width(1), s.Height(14), s.Background(hairlineDividerColor), s.Margin(0, 3), s.NoShrink(true))

				ui.ButtonBase().
					Label("手机文件").
					Tooltip("手机文件 (Ctrl+D)").
					Style(chromeIconBtnStyle).
					OnClick(func() { a.OpenPhoneFilesDialog() }).
					Children(func() {
						ui.Icon(icoFolder).Style(s.Width(15), s.Height(15))
					})

				ui.ButtonBase().
					Label("无线连接").
					Tooltip("无线连接").
					Style(chromeIconBtnStyle).
					OnClick(func() { a.showWireless.Set(true) }).
					Children(func() {
						ui.Icon(icoWifi).Style(s.Width(15), s.Height(15))
					})

				ui.ButtonBase().
					Label("设置").
					Tooltip("设置 (Ctrl+,)").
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
			return s.Height(540)
		}
		return s.Of(
			s.Height(min(max(h-68, 320), 576)),
			s.MaxHeight(max(260, h-60)),
		)
	}))
	a.renderControlCenterContent(func() { a.DismissMainPopover() })
}

var discreteLevelSteps = []int{10, 20, 30, 40, 50, 60, 70, 80, 90, 100}

func isDiscreteLevelFilled(curPct, level, minNonZero int) bool {
	if curPct <= 0 {
		return false
	}
	if level == 10 && minNonZero > 0 && curPct >= minNonZero {
		return true
	}
	return curPct >= level-4
}

func renderNativeVolumeStepperRow(
	volStepsMemo *ui.Memo[int],
	curLevel func() int,
	disabled func() bool,
	onStep func(int),
	onSetLevel func(int),
) {
	ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Align(s.Center), s.Gap(4)).Children(func() {
		ui.ButtonBase().
			Label("降低媒体音量").
			Tooltip("降低媒体音量").
			Disabled(func() bool { return disabled() || curLevel() <= 0 }).
			Style(discreteStepBtnStyle).
			OnClick(func() { onStep(-1) }).
			Children(func() {
				ui.Icon(icoMinus).Style(s.Width(11), s.Height(11))
			})

		ui.Box().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
			ui.DynamicOn(volStepsMemo.Get, func(steps int) {
				gap := float32(2)
				if steps > 20 {
					gap = 1
				}
				ui.Box().Label("媒体音量").Style(s.Width(s.Fill), s.Columns(s.Repeat(steps, s.Fr(1))), s.Gap(gap)).Children(func() {
					for i := 1; i <= steps; i++ {
						lvl := i
						segLabel := fmt.Sprintf("媒体音量 %d/%d", lvl, steps)
						segTip := fmt.Sprintf("媒体音量 %d/%d (%d%%)", lvl, steps, scrcpy.VolumePctForLevel(lvl, 0, steps))
						ui.ButtonBase().
							Label(segLabel).
							Tooltip(segTip).
							Disabled(disabled).
							Style(discreteSegmentHitStyle).
							OnClick(func() { onSetLevel(lvl) }).
							Children(func() {
								ui.Box().Style(s.Dynamic(func() s.Attr {
									if curLevel() >= lvl {
										return discreteBarFilledStyle
									}
									return discreteBarEmptyStyle
								}))
							})
					}
				})
			})
		})

		ui.ButtonBase().
			Label("提高媒体音量").
			Tooltip("提高媒体音量").
			Disabled(func() bool { return disabled() || curLevel() >= volStepsMemo.Get() }).
			Style(discreteStepBtnStyle).
			OnClick(func() { onStep(1) }).
			Children(func() {
				ui.Icon(icoPlus).Style(s.Width(11), s.Height(11))
			})
	})
}

func renderDiscreteStepperRow(
	namePrefix, decLabel, incLabel string,
	minPct, minNonZero int,
	currentPct func() int,
	disabled func() bool,
	onStep func(int),
	onSet func(int),
	filledStyle s.Attr,
) {
	ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Align(s.Center), s.Gap(4)).Children(func() {
		ui.ButtonBase().
			Label(decLabel).
			Tooltip(decLabel).
			Disabled(func() bool { return disabled() || currentPct() <= minPct }).
			Style(discreteStepBtnStyle).
			OnClick(func() { onStep(-1) }).
			Children(func() {
				ui.Icon(icoMinus).Style(s.Width(11), s.Height(11))
			})

		ui.Box().Label(namePrefix).Style(s.Grow(1), s.MinWidth(0), s.Columns(s.Repeat(10, s.Fr(1))), s.Gap(2.5)).Children(func() {
			for _, lvl := range discreteLevelSteps {
				level := lvl
				segLabel := fmt.Sprintf("%s %d%%", namePrefix, level)
				ui.ButtonBase().
					Label(segLabel).
					Tooltip(segLabel).
					Disabled(disabled).
					Style(discreteSegmentHitStyle).
					OnClick(func() { onSet(level) }).
					Children(func() {
						ui.Box().Style(s.Dynamic(func() s.Attr {
							if isDiscreteLevelFilled(currentPct(), level, minNonZero) {
								return filledStyle
							}
							return discreteBarEmptyStyle
						}))
					})
			}
		})

		ui.ButtonBase().
			Label(incLabel).
			Tooltip(incLabel).
			Disabled(func() bool { return disabled() || currentPct() >= 100 }).
			Style(discreteStepBtnStyle).
			OnClick(func() { onStep(1) }).
			Children(func() {
				ui.Icon(icoPlus).Style(s.Width(11), s.Height(11))
			})
	})
}

func renderCastVolumeSliderRow(
	sliderSig *ui.Signal[float64],
	currentPct func() int,
	onStep func(int),
	onSet func(int),
) {
	ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Align(s.Center), s.Gap(4)).Children(func() {
		ui.ButtonBase().
			Label("降低投屏音量").
			Tooltip("降低投屏音量").
			Disabled(func() bool { return currentPct() <= 0 }).
			Style(discreteStepBtnStyle).
			OnClick(func() { onStep(-1) }).
			Children(func() {
				ui.Icon(icoMinus).Style(s.Width(11), s.Height(11))
			})

		ui.StepSlider(sliderSig, 0, 100, castVolumeStepPct).
			Label("投屏音量").
			Style(s.Grow(1), s.MinWidth(0)).
			OnChange(func() {
				onSet(int(math.Round(sliderSig.Peek())))
			})

		ui.ButtonBase().
			Label("提高投屏音量").
			Tooltip("提高投屏音量").
			Disabled(func() bool { return currentPct() >= 100 }).
			Style(discreteStepBtnStyle).
			OnClick(func() { onStep(1) }).
			Children(func() {
				ui.Icon(icoPlus).Style(s.Width(11), s.Height(11))
			})
	})
}

func (a *App) renderControlCenterContent(onDismiss func()) {
	dismiss := func() {
		if onDismiss != nil {
			onDismiss()
		}
	}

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
		switch tab {
		case 0:
			a.RefreshQuickStateAsync()
		case 1:
			a.EnsureNotificationsFreshAsync()
		case 2:
			a.EnsureBackgroundAppsFreshAsync()
		}
	})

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

	bgAllMemo := ui.NewMemoFunc(func() []bgAppDisplayItem {
		return a.buildBackgroundAppDisplays(
			a.backgroundApps.Get(),
			a.recentClosedBg.Get(),
			a.runningSessions.Get(),
			a.cards.Get(),
			a.appCatalog.Get(),
			true,
			true,
		)
	}, bgAppDisplayEqual)

	bgCountsMemo := ui.NewMemo(func() bgAppCounts {
		var cnt bgAppCounts
		for _, it := range bgAllMemo.Get() {
			if it.KeepBg {
				cnt.KeepBg++
			} else {
				cnt.Regular++
			}
		}
		return cnt
	})

	bgAppsMemo := ui.NewMemoFunc(func() []bgAppDisplayItem {
		showKeep := a.showKeepBgApps.Get()
		all := bgAllMemo.Get()
		if showKeep {
			return all
		}
		var out []bgAppDisplayItem
		for _, it := range all {
			if !it.KeepBg {
				out = append(out, it)
			}
		}
		return out
	}, bgAppDisplayEqual)

	// Header zone: title, live battery pill, refresh & navigation control
	ui.Column().Style(
		s.Width(s.Fill),
		s.Padding(12, 14, 10, 14),
		s.Gap(10),
		s.Background(dialogChromeBg),
		s.BorderWidth(0, 0, 1, 0),
		s.BorderColor(s.Palette.Border),
		s.NoShrink(true),
	).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6)).Children(func() {
			ui.Text("设备控制中心").Style(s.FontSize(13.5), s.FontWeight(s.Semibold), s.LetterSpacing(-0.2), s.NoShrink(true))

			ui.Show(func() bool {
				return isConnected() && a.quickState.Get().BatteryKnown
			}, func() {
				ui.Row().Style(
					s.Align(s.Center),
					s.Gap(4),
					s.Padding(2, 7),
					s.Radius(999),
					s.Background(surfaceRecessed),
					s.BorderWidth(1),
					s.BorderColor(segTrackBorder),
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
					}).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.NoWrap(true), tabularNumStyle)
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
					switch a.controlCenterTab.Peek() {
					case 1:
						a.RefreshNotificationsAsync()
					case 2:
						a.RefreshBackgroundAppsAsync()
					}
				}).
				Children(func() {
					ui.Icon(icoRefresh).Style(s.Width(11), s.Height(11))
					ui.Text("刷新").Style(s.FontSize(11.5))
				})
		})

		renderSegmented(a.controlCenterTab, "控制中心分组", true, []segOption{
			{label: "快捷控制", icon: icoSliders},
			{
				label: "通知",
				icon:  icoBell,
				badge: func() string {
					if c := notifCountsMemo.Get().Regular; c > 0 {
						return fmt.Sprintf("%d", c)
					}
					return ""
				},
				badgeAccent: true,
			},
			{
				label: "任务",
				icon:  icoLayers,
				badge: func() string {
					if rc := len(a.runningSessions.Get()); rc > 0 {
						return fmt.Sprintf("%d", rc)
					}
					if bc := len(bgAppsMemo.Get()); bc > 0 {
						return fmt.Sprintf("%d", bc)
					}
					return ""
				},
				badgeAccent: false,
			},
		})
	})

	notifViewMemo := ui.NewMemoFunc(func() []notifDisplayItem {
		raw := a.notifications.Get()
		showOngoing := a.showOngoingNotifs.Get()
		cards := a.cards.Get()
		catalog := a.appCatalog.Get()
		_ = a.iconCacheRev.Get()

		cardByPkg := make(map[string]AppCard, len(cards))
		for _, card := range cards {
			k := strings.ToLower(strings.TrimSpace(card.Entry.Package))
			if k != "" {
				cardByPkg[k] = card
			}
		}

		catalogNameByPkg := make(map[string]string, len(catalog))
		for _, it := range catalog {
			k := strings.ToLower(strings.TrimSpace(it.Package))
			name := strings.TrimSpace(it.Name)
			if k != "" && name != "" {
				if _, exists := catalogNameByPkg[k]; !exists {
					catalogNameByPkg[k] = name
				}
			}
		}

		now := time.Now()
		var out []notifDisplayItem
		for _, n := range raw {
			if n.IsOngoing && !showOngoing {
				continue
			}
			pkg := strings.TrimSpace(n.Package)
			pkgKey := strings.ToLower(pkg)
			appName := catalogNameByPkg[pkgKey]
			if appName == "" {
				appName = fallbackAppName(pkg, n.ChannelName)
			}
			if n.IsSystem {
				appName = "系统通知"
			}
			var bmp *ui.Bitmap
			if !n.IsSystem && pkg != "" {
				bmp = a.loadAnyBitmapForPackage(pkg)
			}
			badgeText := scrcpy.GetBadgeText(appName)
			badgeColor := s.Hex(scrcpy.GetBadgeColor(n.Package))
			if card, ok := cardByPkg[pkgKey]; ok {
				if card.Bitmap != nil {
					bmp = card.Bitmap
				}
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
			subText := strings.TrimSpace(n.SubText)
			bodyLine := strings.TrimSpace(n.Text)
			if bodyLine == "" {
				bodyLine = subText
			}
			fullBody := strings.TrimSpace(n.FullText)
			if fullBody == "" {
				fullBody = bodyLine
			}
			if subText != "" && !strings.Contains(fullBody, subText) {
				if fullBody == "" {
					fullBody = subText
				} else {
					fullBody += "\n" + subText
				}
			}
			expandable := len([]rune(fullBody)) > 48 || strings.Contains(fullBody, "\n") || (subText != "" && bodyLine != fullBody)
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
				FullBody:   fullBody,
				Expandable: expandable,
				TimeText:   formatRelativeTime(n.WhenMs, now),
			})
		}
		return out
	}, notifDisplayEqual)

	volStepsMemo := ui.NewMemo(func() int {
		qs := a.quickState.Get()
		if qs.VolumeKnown && qs.VolumeMax > qs.VolumeMin {
			return scrcpy.VolumeNativeSteps(qs.VolumeMin, qs.VolumeMax)
		}
		return 15
	})

	ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Padding(10, 14, 12, 14)).Children(func() {
			ui.TabPanels(a.controlCenterTab,
				// Tab 0: 非主屏快捷控制
				func() {
					ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
						// Multi-device switcher
						ui.Show(func() bool { return len(devicesMemo.Get()) > 1 }, func() {
							ui.Column().Style(sectionCardStyle, s.Padding(10, 12), s.Gap(5)).Children(func() {
								renderSectionTitle("已连接设备（点击切换）")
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
											s.Padding(6, 8),
											s.Radius(8),
											s.Cursor(s.CursorPointer),
											ui.Animate(subtleTransition),
											s.Hover(s.Background(listRowHoverBg)),
											s.Dynamic(func() s.Attr {
												if a.device.Get().SelectedSerial == serial {
													return s.Of(s.Background(accentSoftBg), s.TextColor(accentSoftText))
												}
												return s.Attr{}
											}),
										).
										OnClick(func() {
											a.SelectDevice(serial)
											dismiss()
										}).
										Children(func() {
											ui.Icon(devIcon).Style(s.Width(13), s.Height(13), s.NoShrink(true))
											ui.Text(d.Label).Style(s.FontSize(12), s.FontWeight(s.Medium), s.Grow(1), s.MinWidth(0), s.SingleLine(true))
											if subtitle != "" {
												ui.Text(subtitle).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.MaxWidth(145), s.SingleLine(true), s.NoShrink(true), tabularNumStyle)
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
							ui.Column().Style(s.Width(s.Fill), s.Gap(6), s.Padding(10, 12), s.Radius(12), s.Background(accentSoftBg), s.BorderWidth(1), s.BorderColor(accentSoftBorder)).Children(func() {
								ui.Text("发现局域网无线设备").Style(s.FontSize(11.5), s.FontWeight(s.Semibold), s.TextColor(accentSoftText))
								ui.For(mdnsMemo, func(svc scrcpy.MDNSService) string { return svc.Address }, func(svc scrcpy.MDNSService) {
									addr := svc.Address
									ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6)).Children(func() {
										ui.Text(addr).Style(s.FontSize(12), s.FontWeight(s.Medium), s.Grow(1), s.SingleLine(true), tabularNumStyle)
										ui.PrimaryButton("重连").Style(primarySmallBtnStyle).OnClick(func() {
											dismiss()
											a.ConnectWirelessAsync(addr)
										})
									})
								})
							})
						})

						// Group 1 (Top — Screen & Power): Physical Screen Off/On + Keep-Unlocked + Sleep / Screenshot / Screen-off Mirror
						ui.Box().Style(s.Width(s.Fill), s.Columns(s.Repeat(2, s.Fr(1))), s.Gap(7)).Children(func() {
							ui.ButtonBase().
								Label("物理息屏").
								Tooltip(func() string {
									if a.deviceLocked.Get() {
										return "手机已锁屏，解锁后可用"
									}
									if a.physicalScreenOff.Get() {
										return "点亮手机物理屏幕"
									}
									return "熄灭手机物理屏幕（不锁屏）"
								}).
								Disabled(func() bool {
									return !isConnected() || a.deviceLocked.Get() || a.physicalScreenPending.Get()
								}).
								Style(s.Dynamic(func() s.Attr {
									if !a.deviceLocked.Get() && a.physicalScreenOff.Get() {
										return quickTileActiveStyle
									}
									return quickTileStyle
								})).
								OnClick(func() { a.TogglePhysicalScreenOffAsync() }).
								Children(func() {
									ui.Box().Style(s.Dynamic(func() s.Attr {
										if !a.deviceLocked.Get() && a.physicalScreenOff.Get() {
											return quickTileIconWellActiveStyle
										}
										return quickTileIconWellStyle
									})).Children(func() {
										ui.Icon(icoMoon).Style(s.Width(14), s.Height(14))
									})
									ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1)).Children(func() {
										ui.Text("物理息屏").Style(s.FontSize(12.5), s.FontWeight(s.Semibold), s.SingleLine(true))
										ui.Text(func() string {
											if a.deviceLocked.Get() {
												return "已锁屏"
											}
											if a.physicalScreenOff.Get() {
												return "已熄灭"
											}
											return "息屏不锁屏"
										}).Style(s.FontSize(11), s.Opacity(0.80), s.SingleLine(true))
									})
								})

							ui.ButtonBase().
								Label("切换防锁屏").
								Tooltip(func() string {
									if a.deviceLocked.Get() {
										return "手机已锁屏，解锁后可用"
									}
									if a.keepUnlockedActive.Get() {
										return "关闭防锁屏（手动锁屏也会失效）"
									}
									return "保持手机不自动锁屏（最长 3 小时，手动锁屏即失效）"
								}).
								Disabled(func() bool { return !isConnected() || a.deviceLocked.Get() }).
								Style(s.Dynamic(func() s.Attr {
									if !a.deviceLocked.Get() && a.keepUnlockedActive.Get() {
										return quickTileActiveStyle
									}
									return quickTileStyle
								})).
								OnClick(func() { a.ToggleKeepUnlockedAsync() }).
								Children(func() {
									ui.Box().Style(s.Dynamic(func() s.Attr {
										if !a.deviceLocked.Get() && a.keepUnlockedActive.Get() {
											return quickTileIconWellActiveStyle
										}
										return quickTileIconWellStyle
									})).Children(func() {
										ui.Icon(icoUnlock).Style(s.Width(14), s.Height(14))
									})
									ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1)).Children(func() {
										ui.Text("防锁屏").Style(s.FontSize(12.5), s.FontWeight(s.Semibold), s.SingleLine(true))
										ui.Text(func() string {
											if a.deviceLocked.Get() {
												return "已锁屏"
											}
											if a.keepUnlockedActive.Get() {
												return fmt.Sprintf("剩余 %s", scrcpy.FormatKeepUnlockedRemaining(a.keepUnlockedRemainMin.Get()))
											}
											return "最长 3h · 锁屏失效"
										}).Style(s.FontSize(11), s.Opacity(0.80), s.SingleLine(true), tabularNumStyle)
									})
								})
						})

						ui.Box().Style(s.Width(s.Fill), s.Columns(s.Repeat(3, s.Fr(1))), s.Gap(6)).Children(func() {
							ui.ButtonBase().
								Label("立即锁屏休眠").
								Tooltip("锁屏并休眠手机").
								Disabled(func() bool { return !isConnected() }).
								Style(popoverSubBtnStyle).
								OnClick(func() { a.SleepDeviceAsync() }).
								Children(func() {
									ui.Icon(icoPower).Style(s.Width(13), s.Height(13))
									ui.Text("锁屏休眠").Style(s.FontSize(11.5), s.FontWeight(s.Medium), s.SingleLine(true))
								})

							ui.ButtonBase().
								Label("截屏复制到剪贴板").
								Tooltip("截屏并复制到剪贴板").
								Disabled(func() bool { return !isConnected() || a.capturingShotSig.Get() }).
								Style(popoverSubBtnStyle).
								OnClick(func() { a.CaptureScreenshotToClipboardAsync() }).
								Children(func() {
									ui.Icon(icoCamera).Style(s.Width(13), s.Height(13))
									ui.Text("截屏复制").Style(s.FontSize(11.5), s.FontWeight(s.Medium), s.SingleLine(true))
								})

							ui.ButtonBase().
								Label("息屏镜像").
								Tooltip("息屏启动手机主屏").
								Style(popoverSubBtnStyle).
								OnClick(func() {
									dismiss()
									a.LaunchMainDisplayWithOptions(true)
								}).
								Children(func() {
									ui.Icon(icoMonitor).Style(s.Width(12), s.Height(12))
									ui.Text("息屏镜像").Style(s.FontSize(11.5), s.FontWeight(s.Medium), s.SingleLine(true))
								})
						})

						// Group 2 (Middle — Brightness, Volume & Media)
						curBright := func() int {
							pct := a.quickState.Get().BrightnessPct
							if pct < 0 {
								return 50
							}
							return pct
						}
						ui.Row().Style(discreteControlCardStyle).Children(func() {
							ui.Box().Tooltip("屏幕亮度").Style(
								s.Width(24),
								s.Height(24),
								s.Radius(7),
								s.Align(s.Center),
								s.Justify(s.Center),
								s.NoShrink(true),
								s.Background(brightnessSoftBg),
								s.TextColor(brightnessSoftText),
							).Children(func() {
								ui.Icon(icoSun).Style(s.Width(13), s.Height(13))
							})

							renderDiscreteStepperRow(
								"屏幕亮度",
								"降低屏幕亮度",
								"提高屏幕亮度",
								5,
								5,
								curBright,
								func() bool { return !isConnected() },
								a.StepBrightness,
								a.ScheduleSetBrightness,
								discreteBarBrightnessFilledStyle,
							)

							ui.Text(func() string {
								return fmt.Sprintf("%d%%", curBright())
							}).Style(s.Width(36), s.TextAlign(s.End), s.SingleLine(true), s.FontSize(11.5), s.FontWeight(s.Medium), s.TextColor(s.Palette.TextMuted), s.NoShrink(true), tabularNumStyle)

							ui.ButtonBase().
								Label("自动亮度").
								Tooltip("自动亮度").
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

						// Single-row symmetrical Media Volume bar + Mute chip (switches to Windows scrcpy per-app volume while casting audio)
						curVolLevel := func() int {
							qs := a.quickState.Get()
							if qs.VolumeMuted || !qs.VolumeKnown {
								return 0
							}
							return scrcpy.VolumeLevelForIndex(qs.VolumeIndex, qs.VolumeMin, qs.VolumeMax)
						}
						curCastVolPct := func() int {
							if a.castAudioMutedSig.Get() {
								return 0
							}
							return a.castAudioPctSig.Get()
						}
						isVolZeroOrMuted := func() bool {
							if a.castAudioActive.Get() {
								return curCastVolPct() <= 0
							}
							qs := a.quickState.Get()
							return qs.VolumeMuted || (qs.VolumeKnown && curVolLevel() == 0)
						}
						ui.Row().Style(discreteControlCardStyle).Children(func() {
							ui.Box().Tooltip(func() string {
								if a.castAudioActive.Get() {
									return "投屏窗口独立音量（手机通道已 100% 直通）"
								}
								return "媒体音量"
							}).Style(
								s.Width(24),
								s.Height(24),
								s.Radius(7),
								s.Align(s.Center),
								s.Justify(s.Center),
								s.NoShrink(true),
								s.Dynamic(func() s.Attr {
									if isVolZeroOrMuted() {
										return s.Of(s.Background(bannerWarnBg), s.TextColor(bannerWarnText))
									}
									return s.Of(s.Background(accentSoftBg), s.TextColor(accentSoftText))
								}),
							).Children(func() {
								ui.Icon(func() *ui.SVG {
									if a.castAudioActive.Get() {
										pct := curCastVolPct()
										if pct <= 0 {
											return icoVolumeMute
										}
										if pct < 50 {
											return icoVolumeDown
										}
										return icoVolumeUp
									}
									qs := a.quickState.Get()
									lvl := curVolLevel()
									steps := volStepsMemo.Get()
									if qs.VolumeMuted || (qs.VolumeKnown && lvl == 0) {
										return icoVolumeMute
									}
									if qs.VolumeKnown && lvl*2 < steps {
										return icoVolumeDown
									}
									return icoVolumeUp
								}).Style(s.Width(13), s.Height(13))
							})

							ui.Show(a.castAudioActive, func() {
								ui.Box().
									Style(
										s.Padding(2, 5),
										s.Radius(5),
										s.Background(activeBg),
										s.BorderWidth(1),
										s.BorderColor(accentSoftBorder),
										s.NoShrink(true),
									).
									Children(func() {
										ui.Text("投屏").Style(s.FontSize(10), s.FontWeight(s.Semibold), s.TextColor(activeTxt), s.SingleLine(true))
									})
							})

							ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Align(s.Center)).Children(func() {
								ui.DynamicOn(a.castAudioActive.Get, func(castActive bool) {
									if castActive {
										renderCastVolumeSliderRow(
											a.castAudioSliderSig,
											curCastVolPct,
											a.StepVolume,
											a.SetCastAudioPct,
										)
										return
									}
									renderNativeVolumeStepperRow(
										volStepsMemo,
										curVolLevel,
										func() bool { return !isConnected() },
										a.StepVolume,
										a.ScheduleSetVolumeLevel,
									)
								})
							})

							ui.Text(func() string {
								if a.castAudioActive.Get() {
									return fmt.Sprintf("%d%%", curCastVolPct())
								}
								qs := a.quickState.Get()
								steps := volStepsMemo.Get()
								if qs.VolumeMuted {
									return fmt.Sprintf("0/%d", steps)
								}
								if qs.VolumeKnown {
									return fmt.Sprintf("%d/%d", curVolLevel(), steps)
								}
								return "--"
							}).Style(
								s.Width(36),
								s.TextAlign(s.End),
								s.SingleLine(true),
								s.FontSize(11.5),
								s.FontWeight(s.Medium),
								tabularNumStyle,
								s.TextColor(func() s.Color {
									if isVolZeroOrMuted() {
										return bannerWarnText
									}
									return s.Palette.TextMuted
								}),
								s.NoShrink(true),
							)

							ui.ButtonBase().
								Label("静音 / 取消静音").
								Tooltip(func() string {
									if a.castAudioActive.Get() {
										if isVolZeroOrMuted() {
											return "取消投屏静音"
										}
										return "静音投屏窗口"
									}
									if isVolZeroOrMuted() {
										return "取消静音"
									}
									return "静音"
								}).
								Disabled(func() bool { return !a.castAudioActive.Get() && !isConnected() }).
								Style(s.Dynamic(func() s.Attr {
									if isVolZeroOrMuted() {
										return presetChipWarnActiveStyle
									}
									return presetChipStyle
								})).
								OnClick(func() { a.ToggleMuteAsync() }).
								Children(func() {
									ui.Text("静音")
								})
						})

						ui.Box().Style(s.Width(s.Fill), s.Columns(s.Repeat(2, s.Fr(1))), s.Gap(7)).Children(func() {
							ui.ButtonBase().
								Label("播放 / 暂停").
								Tooltip("媒体播放 / 暂停").
								Disabled(func() bool { return !isConnected() }).
								Style(popoverSubBtnStyle).
								OnClick(func() { a.MediaPlayPauseAsync() }).
								Children(func() {
									ui.Icon(icoPlayPause).Style(s.Width(13), s.Height(13))
									ui.Text("播放/暂停").Style(s.FontSize(11.5), s.FontWeight(s.Medium), s.SingleLine(true))
								})

							ui.ButtonBase().
								Label("快捷设置").
								Tooltip("打开主屏并展开系统快捷面板").
								Disabled(func() bool { return !isConnected() }).
								Style(popoverSubBtnStyle).
								OnClick(func() {
									dismiss()
									a.LaunchQuickSettings()
								}).
								Children(func() {
									ui.Icon(icoSliders).Style(s.Width(12), s.Height(12))
									ui.Text("主屏设置").Style(s.FontSize(11.5), s.FontWeight(s.Medium), s.SingleLine(true))
								})
						})

						// Group 3 (Bottom — 2x2 Device Toggles)
						ui.Box().Style(s.Width(s.Fill), s.Columns(s.Repeat(2, s.Fr(1))), s.Gap(7)).Children(func() {
							renderQuickTile(icoDND, "勿扰模式", "",
								func() string {
									if a.dndEnabled.Get() {
										return "已开启"
									}
									return "已关闭"
								},
								func() bool { return !isConnected() },
								func() bool { return a.dndEnabled.Get() },
								func() { a.ToggleDNDAsync() },
							)

							renderQuickTile(icoBluetooth, "蓝牙", "",
								func() string {
									if a.quickState.Get().BluetoothEnabled {
										return "已开启"
									}
									return "已关闭"
								},
								func() bool { return !isConnected() },
								func() bool { return a.quickState.Get().BluetoothEnabled },
								func() { a.ToggleBluetoothAsync() },
							)

							renderQuickTile(icoZap, "省电模式", "",
								func() string {
									if a.quickState.Get().PowerSaverEnabled {
										return "已开启"
									}
									return "已关闭"
								},
								func() bool { return !isConnected() },
								func() bool { return a.quickState.Get().PowerSaverEnabled },
								func() { a.TogglePowerSaverAsync() },
							)

							renderQuickTile(icoRotateCw, "自动旋转", "",
								func() string {
									if a.quickState.Get().AutoRotateEnabled {
										return "已开启"
									}
									return "已锁定"
								},
								func() bool { return !isConnected() },
								func() bool { return a.quickState.Get().AutoRotateEnabled },
								func() { a.ToggleAutoRotateAsync() },
							)
						})

						ui.Box().Style(
							s.Width(s.Fill),
							s.Padding(6, 10),
							s.Radius(8),
							s.Background(surfaceRecessed),
							s.BorderWidth(1),
							s.BorderColor(segTrackBorder),
						).Children(func() {
							ui.Text("投屏快捷键：Alt+V 粘贴 · Alt+O 息屏 · Alt+N 通知").
								Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.Width(s.Fill), s.TextAlign(s.Center))
						})
					})
				},
				// Tab 1: 非主屏轻桥接通知列表
				func() {
					ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
						ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6)).Children(func() {
							ui.Text(func() string {
								cnt := notifCountsMemo.Get()
								if a.showOngoingNotifs.Get() {
									return fmt.Sprintf("共 %d 条（常驻 %d）", cnt.Regular+cnt.Ongoing, cnt.Ongoing)
								}
								return fmt.Sprintf("%d 条新通知", cnt.Regular)
							}).Style(s.FontSize(11.5), s.FontWeight(s.Medium), s.TextColor(s.Palette.TextMuted), s.Grow(1), s.SingleLine(true), tabularNumStyle)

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
										}).Style(tabularNumStyle)
									})
							})

							ui.Show(func() bool { return notifCountsMemo.Get().Regular > 0 }, func() {
								ui.ButtonBase().
									Label("全部清除").
									Tooltip("清除当前所有非常驻手机通知").
									Style(presetChipStyle).
									OnClick(func() { a.ClearAllNotificationsAsync() }).
									Children(func() {
										ui.Text("全部清除")
									})
							})

							ui.ButtonBase().
								Label("主屏展开通知").
								Tooltip("打开主屏并展开完整系统通知栏").
								Disabled(func() bool { return !isConnected() }).
								Style(s.Of(presetChipStyle, s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(4))).
								OnClick(func() {
									dismiss()
									a.LaunchNotifications()
								}).
								Children(func() {
									ui.Icon(icoMonitor).Style(s.Width(11), s.Height(11))
									ui.Text("主屏展开")
								})
						})

						ui.Show(func() bool { return !isConnected() }, func() {
							ui.Column().Style(sectionBoxStyle, s.Align(s.Center), s.Padding(24, 14), s.Gap(7)).Children(func() {
								ui.Box().Style(s.Width(40), s.Height(40), s.Radius(12), s.Align(s.Center), s.Justify(s.Center), s.Background(surfaceRecessed), s.TextColor(s.Palette.TextMuted)).Children(func() {
									ui.Icon(icoWifiOff).Style(s.Width(18), s.Height(18))
								})
								ui.Text("未连接手机").Style(s.FontSize(13), s.FontWeight(s.Semibold))
								ui.Text("连接手机后可查看通知").Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted))
							})
						}, func() {
							ui.Show(func() bool { return a.loadingNotifs.Get() && len(a.notifications.Get()) == 0 }, func() {
								ui.Row().Style(sectionBoxStyle, s.Justify(s.Center), s.Align(s.Center), s.Padding(20, 14), s.Gap(8)).Children(func() {
									ui.Spinner().Style(s.Width(14), s.Height(14), s.TextColor(s.Palette.Accent))
									ui.Text("正在读取手机通知...").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
								})
							}, func() {
								ui.Show(func() bool { return len(notifViewMemo.Get()) == 0 }, func() {
									ui.Column().Style(sectionBoxStyle, s.Align(s.Center), s.Padding(22, 14), s.Gap(7)).Children(func() {
										ui.Box().Style(s.Width(40), s.Height(40), s.Radius(12), s.Align(s.Center), s.Justify(s.Center), s.Background(surfaceRecessed), s.TextColor(s.Palette.TextMuted)).Children(func() {
											ui.Icon(icoBell).Style(s.Width(18), s.Height(18))
										})
										ui.Text("暂无新通知").Style(s.FontSize(12.5), s.FontWeight(s.Semibold))
										ui.Show(func() bool {
											return notifCountsMemo.Get().Ongoing > 0 && !a.showOngoingNotifs.Get()
										}, func() {
											ui.Button(func() string {
												return fmt.Sprintf("显示 %d 条常驻通知", notifCountsMemo.Get().Ongoing)
											}).Style(secondarySmallBtnStyle).OnClick(func() {
												a.showOngoingNotifs.Set(true)
											})
										})
									})
								}, func() {
									ui.Column().Style(s.Width(s.Fill), s.Gap(7)).Children(func() {
										ui.For(notifViewMemo, func(it notifDisplayItem) string { return it.Key }, func(it notifDisplayItem) {
											notif := it.Notif
											expanded := ui.NewSignal(false)

											ui.Column().Style(notifCardStyle).Children(func() {
												ui.Row().Style(s.Width(s.Fill), s.Align(s.Start), s.Gap(4)).Children(func() {
													ui.ButtonBase().
														Label(it.Label).
														Tooltip(func() string {
															if notif.IsSystem {
																return "打开主屏通知栏"
															}
															return "打开 " + it.AppName
														}).
														Style(notifMainClickStyle).
														OnClick(func() {
															dismiss()
															a.LaunchNotificationApp(notif)
														}).
														Children(func() {
															renderAppIconWell(it.Bitmap, it.BadgeText, it.BadgeColor, 34, 9, 12.5)

															ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
																ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(5)).Children(func() {
																	ui.Text(it.AppName).Style(s.FontSize(11), s.FontWeight(s.Medium), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
																	if notif.IsOngoing {
																		ui.Text("常驻").Style(pillBaseStyle, s.Background(sysBg), s.TextColor(sysTxt))
																	}
																	ui.Spacer()
																	if it.TimeText != "" {
																		ui.Text(it.TimeText).Style(s.FontSize(10.5), s.TextColor(s.Palette.TextMuted), s.NoWrap(true), tabularNumStyle)
																	}
																})
																ui.Text(it.TitleLine).Style(s.FontSize(12.5), s.FontWeight(s.Semibold), s.SingleLine(true))
																ui.Show(expanded, func() {
																	if it.FullBody != "" {
																		ui.Text(it.FullBody).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted))
																	}
																}, func() {
																	if it.BodyLine != "" {
																		ui.Text(it.BodyLine).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.MaxLines(2))
																	}
																})
															})
														})

													ui.Row().Style(s.Align(s.Center), s.Gap(2), s.NoShrink(true), s.Padding(2, 0, 0, 0)).Children(func() {
														if it.Expandable {
															ui.ButtonBase().
																Label("展开或收起 " + it.TitleLine).
																Tooltip("展开或收起").
																Style(notifMiniActionBtnStyle).
																OnClick(func() { expanded.Set(!expanded.Peek()) }).
																Children(func() {
																	ui.Icon(func() *ui.SVG {
																		if expanded.Get() {
																			return icoChevronUp
																		}
																		return icoChevronDown
																	}).Style(s.Width(12), s.Height(12))
																})
														}
														if !notif.IsOngoing {
															ui.ButtonBase().
																Label("清除通知 " + it.TitleLine).
																Tooltip("清除通知").
																Style(notifMiniActionBtnStyle).
																OnClick(func() { a.DismissNotificationAsync(notif) }).
																Children(func() {
																	ui.Icon(icoX).Style(s.Width(12), s.Height(12))
																})
														}
													})
												})

												if len(notif.Actions) > 0 {
													ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Wrap(true), s.Gap(5), s.Padding(0, 4, 0, 46)).Children(func() {
														for _, rawAct := range notif.Actions {
															act := rawAct
															ui.ButtonBase().
																Label(act.Title).
																Tooltip("执行通知操作：" + act.Title).
																Style(presetChipStyle).
																OnClick(func() {
																	a.InvokeNotificationActionAsync(notif, act, dismiss)
																}).
																Children(func() {
																	ui.Text(act.Title).Style(s.FontSize(11), s.SingleLine(true))
																})
														}
													})
												}

												ui.Show(expanded, func() {
													ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Wrap(true), s.Gap(6), s.Padding(2, 4, 2, 46)).Children(func() {
														ui.ButtonBase().
															Label("打开应用 " + it.TitleLine).
															Style(s.Of(presetChipStyle, s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(4))).
															OnClick(func() {
																dismiss()
																a.LaunchNotificationApp(notif)
															}).
															Children(func() {
																if notif.IsSystem {
																	ui.Icon(icoMonitor).Style(s.Width(11), s.Height(11))
																	ui.Text("打开通知栏")
																} else {
																	ui.Icon(icoExternalLink).Style(s.Width(11), s.Height(11))
																	ui.Text("打开应用")
																}
															})
														ui.ButtonBase().
															Label("复制内容").
															Style(s.Of(presetChipStyle, s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(4))).
															OnClick(func() { a.CopyNotificationText(it.TitleLine, it.FullBody) }).
															Children(func() {
																ui.Icon(icoCopy).Style(s.Width(11), s.Height(11))
																ui.Text("复制内容")
															})
														if !notif.IsOngoing {
															ui.ButtonBase().
																Label("清除").
																Style(presetChipStyle).
																OnClick(func() { a.DismissNotificationAsync(notif) }).
																Children(func() {
																	ui.Text("清除")
																})
														}
													})
												})
											})
										})
									})
								})
							})
						})

						ui.Text("回复消息请使用「主屏展开」").
							Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.Width(s.Fill), s.TextAlign(s.Center), s.Padding(2, 0, 0, 0))
					})
				},
				// Tab 2: 运行中窗口与手机后台任务管理
				func() {
					ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
						ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6)).Children(func() {
							ui.Text(func() string {
								rc := len(a.runningSessions.Get())
								cnt := bgCountsMemo.Get()
								showKeep := a.showKeepBgApps.Get()
								if showKeep && cnt.KeepBg > 0 {
									switch {
									case rc > 0:
										return fmt.Sprintf("运行中 %d 个 · 后台 %d（常驻 %d）", rc, cnt.Regular+cnt.KeepBg, cnt.KeepBg)
									case cnt.Regular > 0:
										return fmt.Sprintf("手机后台 %d 个（常驻 %d）", cnt.Regular+cnt.KeepBg, cnt.KeepBg)
									default:
										return fmt.Sprintf("常驻后台 %d 个", cnt.KeepBg)
									}
								}
								bc := cnt.Regular
								switch {
								case rc == 0 && bc == 0:
									return "当前无运行中窗口"
								case rc > 0 && bc > 0:
									return fmt.Sprintf("运行中 %d 个窗口 · 后台 %d 个", rc, bc)
								case rc > 0:
									return fmt.Sprintf("运行中 %d 个投屏窗口", rc)
								default:
									return fmt.Sprintf("手机后台运行 %d 个应用", bc)
								}
							}).Style(s.FontSize(11.5), s.FontWeight(s.Medium), s.TextColor(s.Palette.TextMuted), s.Grow(1), s.SingleLine(true), tabularNumStyle)

							ui.Show(func() bool { return bgCountsMemo.Get().KeepBg > 0 }, func() {
								ui.ButtonBase().
									Label("显示或隐藏常驻后台").
									Tooltip("查看设为「保持后台」的常驻应用（只读，不参与清理）").
									Style(s.Dynamic(func() s.Attr {
										if a.showKeepBgApps.Get() {
											return presetChipActiveStyle
										}
										return presetChipStyle
									})).
									OnClick(func() { a.showKeepBgApps.Set(!a.showKeepBgApps.Peek()) }).
									Children(func() {
										ui.Text(func() string {
											return fmt.Sprintf("常驻 (%d)", bgCountsMemo.Get().KeepBg)
										}).Style(tabularNumStyle)
									})
							})

							ui.ButtonBase().
								Label("并排窗口").
								Tooltip("将运行中的投屏窗口水平并排铺开").
								Disabled(func() bool { return len(a.runningSessions.Get()) < 2 }).
								Style(s.Of(presetChipStyle, s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(4))).
								OnClick(func() { a.TileRunningSessions() }).
								Children(func() {
									ui.Icon(icoColumns).Style(s.Width(11), s.Height(11))
									ui.Text("并排")
								})

							ui.ButtonBase().
								Label("全部关闭").
								Tooltip("关闭所有已打开的投屏窗口").
								Disabled(func() bool { return len(a.runningSessions.Get()) == 0 }).
								Style(presetChipStyle).
								OnClick(func() { a.CloseAllSessions(false) }).
								Children(func() {
									ui.Text("全部关闭")
								})
						})

						ui.Show(func() bool {
							return len(a.runningSessions.Get()) == 0 && len(bgAppsMemo.Get()) == 0 && !a.loadingBgApps.Get()
						}, func() {
							ui.Column().Style(sectionBoxStyle, s.Align(s.Center), s.Padding(22, 14), s.Gap(7)).Children(func() {
								ui.Box().Style(s.Width(40), s.Height(40), s.Radius(12), s.Align(s.Center), s.Justify(s.Center), s.Background(surfaceRecessed), s.TextColor(s.Palette.TextMuted)).Children(func() {
									ui.Icon(icoLayers).Style(s.Width(18), s.Height(18))
								})
								ui.Text("暂无运行中的投屏窗口").Style(s.FontSize(12.5), s.FontWeight(s.Semibold))
								ui.Text("打开应用后可在此切换窗口或管理后台").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
								ui.Show(func() bool {
									return bgCountsMemo.Get().KeepBg > 0 && !a.showKeepBgApps.Get()
								}, func() {
									ui.Button(func() string {
										return fmt.Sprintf("显示 %d 个常驻后台", bgCountsMemo.Get().KeepBg)
									}).Style(secondarySmallBtnStyle).OnClick(func() {
										a.showKeepBgApps.Set(true)
									})
								})
							})
						})

						ui.Show(func() bool { return len(a.runningSessions.Get()) > 0 }, func() {
							ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
								ui.For(a.runningSessions, func(rs RunningSession) string { return fmt.Sprintf("%d", rs.ID) }, func(rs RunningSession) {
									sessID := rs.ID
									label := rs.Label
									if label == "" {
										label = rs.Package
									}
									sub := rs.Package
									if rs.IsMirror {
										sub = "手机主屏镜像"
									} else if rs.StopOnClose {
										sub += " · 关闭时停后台"
									}
									rowBmp := ui.NewMemo(func() *ui.Bitmap {
										if rs.IsMirror || rs.Package == "" {
											return nil
										}
										_ = a.iconCacheRev.Get()
										return a.loadAnyBitmapForPackage(rs.Package)
									})
									ui.Row().Style(taskRowStyle).Children(func() {
										ui.ButtonBase().
											Label("切换至 " + label).
											Tooltip("点击切换到窗口前台").
											Style(taskRowBtnStyle).
											OnClick(func() {
												dismiss()
												a.FocusSession(sessID)
											}).
											Children(func() {
												ui.Show(func() bool { return rowBmp.Get() != nil }, func() {
													ui.Box().Style(s.Width(28), s.Height(28), s.Radius(7), s.Overflow(s.Clip), s.BorderWidth(1), s.BorderColor(iconWellBorder), s.NoShrink(true)).Children(func() {
														ui.Image(func() ui.ImageSource { return rowBmp.Get() }).Fit(ui.Cover).Style(s.Width(s.Fill), s.Height(s.Fill))
													})
												}, func() {
													if rs.IsMirror {
														ui.Box().Style(s.Width(28), s.Height(28), s.Radius(7), s.Align(s.Center), s.Justify(s.Center), s.Background(accentSoftBg), s.TextColor(accentSoftText), s.NoShrink(true)).Children(func() {
															ui.Icon(icoMonitor).Style(s.Width(14), s.Height(14))
														})
													} else {
														ui.Box().Style(s.Width(8), s.Height(8), s.Radius(999), s.Background(s.Palette.Success), s.NoShrink(true))
													}
												})
												ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1)).Children(func() {
													ui.Text(label).Style(s.FontSize(12.5), s.FontWeight(s.Semibold), s.SingleLine(true))
													if sub != "" || rs.WantsAudio {
														ui.Text(func() string {
															text := sub
															if len(a.runningSessions.Get()) > 1 {
																audioTag := ""
																if rs.HasAudio {
																	audioTag = "音频通道"
																} else if rs.WantsAudio {
																	audioTag = "复用音频"
																}
																if audioTag != "" {
																	if text != "" {
																		text += " · " + audioTag
																	} else {
																		text = audioTag
																	}
																}
															}
															return text
														}).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
													}
												})
											})

										ui.ButtonBase().
											Label("截取窗口 " + label).
											Tooltip("截取该应用窗口画面并复制到剪贴板").
											Disabled(func() bool { return a.capturingShotSig.Get() }).
											Style(taskIconBtnStyle).
											OnClick(func() { a.CaptureSessionScreenshotAsync(sessID) }).
											Children(func() {
												ui.Icon(icoCamera).Style(s.Width(13), s.Height(13))
											})

										ui.ButtonBase().
											Label("关闭 " + label).
											Tooltip("关闭窗口").
											Style(taskIconBtnStyle).
											OnClick(func() { a.CloseSession(sessID, false) }).
											Children(func() {
												ui.Icon(icoX).Style(s.Width(13), s.Height(13))
											})

										if !rs.IsMirror && rs.Package != "" {
											ui.ButtonBase().
												Label("关闭并停止后台 " + label).
												Tooltip("关闭窗口并停止手机后台").
												Style(taskDangerIconBtnStyle).
												OnClick(func() { a.CloseSession(sessID, true) }).
												Children(func() {
													ui.Icon(icoPower).Style(s.Width(13), s.Height(13))
												})
										}
									})
								})
							})
						})

						ui.Show(func() bool { return a.loadingBgApps.Get() || len(bgAppsMemo.Get()) > 0 }, func() {
							ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
								ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6), s.Margin(4, 0, 0, 0)).Children(func() {
									ui.Text(func() string {
										cnt := bgCountsMemo.Get()
										if a.showKeepBgApps.Get() && cnt.KeepBg > 0 {
											if cnt.Regular == 0 {
												return fmt.Sprintf("常驻后台 (%d)", cnt.KeepBg)
											}
											return fmt.Sprintf("手机后台运行 (%d · 常驻 %d)", cnt.Regular+cnt.KeepBg, cnt.KeepBg)
										}
										return fmt.Sprintf("手机后台运行 (%d)", cnt.Regular)
									}).Style(s.FontSize(11.5), s.FontWeight(s.Semibold), s.TextColor(s.Palette.TextMuted), s.Grow(1), s.SingleLine(true), tabularNumStyle)

									ui.Show(func() bool { return bgCountsMemo.Get().Regular > 0 }, func() {
										ui.ButtonBase().
											Label("清理后台").
											Tooltip("停止列表中的手机后台应用").
											Style(presetChipStyle).
											OnClick(func() {
												items := bgAppsMemo.Peek()
												pkgs := make([]string, 0, len(items))
												for _, it := range items {
													if !it.KeepBg {
														pkgs = append(pkgs, it.Package)
													}
												}
												a.ForceStopAllBackgroundApps(pkgs)
											}).
											Children(func() {
												ui.Text("清理后台")
											})
									})
								})

								ui.Show(func() bool { return a.loadingBgApps.Get() && len(bgAppsMemo.Get()) == 0 }, func() {
									ui.Row().Style(sectionBoxStyle, s.Justify(s.Center), s.Align(s.Center), s.Padding(14, 12), s.Gap(8)).Children(func() {
										ui.Spinner().Style(s.Width(13), s.Height(13), s.TextColor(s.Palette.Accent))
										ui.Text("正在检测手机后台应用...").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
									})
								})

								ui.For(bgAppsMemo, func(it bgAppDisplayItem) string { return it.Key }, func(it bgAppDisplayItem) {
									pkg := it.Package
									appName := it.AppName
									keepBg := it.KeepBg
									ui.Row().Style(taskRowStyle).Children(func() {
										ui.ButtonBase().
											Label("打开后台应用 " + appName).
											Tooltip("点击以虚拟屏打开 " + appName).
											Style(taskRowBtnStyle).
											OnClick(func() {
												dismiss()
												a.LaunchPackageApp(pkg, appName)
											}).
											Children(func() {
												renderAppIconWell(it.Bitmap, it.BadgeText, it.BadgeColor, 28, 7, 11)
												ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1)).Children(func() {
													ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(5)).Children(func() {
														ui.Text(appName).Style(s.FontSize(12.5), s.FontWeight(s.Semibold), s.SingleLine(true))
														if keepBg {
															ui.Text("常驻").Style(pillBaseStyle, s.Background(sysBg), s.TextColor(sysTxt), s.NoShrink(true))
														}
													})
													if it.Subtitle != "" {
														ui.Text(it.Subtitle).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
													}
												})
											})

										if !keepBg {
											ui.ButtonBase().
												Label("停止后台 " + appName).
												Tooltip("停止手机后台").
												Style(taskDangerIconBtnStyle).
												OnClick(func() { a.ForceStopPackageAsync("", pkg, appName) }).
												Children(func() {
													ui.Icon(icoPower).Style(s.Width(13), s.Height(13))
												})
										}
									})
								})
							})
						})
					})
				},
			)
		})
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
		if active != nil {
			ui.Box().Style(s.Dynamic(func() s.Attr {
				if active() {
					return quickTileIconWellActiveStyle
				}
				return quickTileIconWellStyle
			})).Children(func() {
				ui.Icon(icon).Style(s.Width(14), s.Height(14))
			})
		} else {
			ui.Box().Style(quickTileIconWellStyle).Children(func() {
				ui.Icon(icon).Style(s.Width(14), s.Height(14))
			})
		}
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1)).Children(func() {
			ui.Text(title).Style(s.FontSize(12.5), s.FontWeight(s.Semibold), s.SingleLine(true))
			if dynamicSub != nil {
				ui.Text(dynamicSub).Style(s.FontSize(11), s.Opacity(0.80), s.SingleLine(true), tabularNumStyle)
			} else {
				ui.Text(staticSub).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true), tabularNumStyle)
			}
		})
	})
}

func (a *App) renderActionBar(filteredCards *ui.Memo[[]AppCard]) {
	c := ui.Current()
	narrowBar := ui.NewMemo(func() bool {
		w := c.Size().Get().Width
		return w > 0 && w < 640
	})

	ui.Row().Style(
		actionBarStyle,
		s.Gap(func() float32 {
			if narrowBar.Get() {
				return 6
			}
			return 8
		}),
	).Children(func() {
		ui.Box().Style(
			s.Grow(1),
			s.MinWidth(func() s.Length {
				if narrowBar.Get() {
					return s.Px(84)
				}
				return s.Px(130)
			}),
			s.MaxWidth(250),
		).Children(func() {
			ui.SearchField(a.searchQuery).
				Placeholder("搜索应用...").
				OnSubmit(func() {
					list := filteredCards.Peek()
					if len(list) > 0 {
						a.LaunchApp(list[0].Index, false)
					}
				}).
				Tooltip("搜索已添加应用 (Ctrl+K)，回车直接启动首项").
				Label("搜索已添加应用").
				Ref(&a.searchInput).
				Style(
					s.Width(s.Fill),
					s.Height(32),
					s.Radius(9),
					s.Background(surfaceInputBg),
					s.BorderWidth(1),
					s.BorderColor(surfaceControlBorder),
					ui.Animate(subtleTransition),
					s.Hover(s.BorderColor(s.Palette.BorderStrong)),
					s.Focused(s.BorderColor(s.Palette.Accent)),
					s.Dynamic(func() s.Attr {
						if !narrowBar.Get() && strings.TrimSpace(a.searchQuery.Get()) == "" {
							return s.Padding(6, 56, 6, 28)
						}
						return s.Padding(6, 26, 6, 28)
					}),
				)

			ui.Show(func() bool {
				return !narrowBar.Get() && strings.TrimSpace(a.searchQuery.Get()) == ""
			}, func() {
				ui.Box().
					IgnoreInput(true).
					Style(s.Position(s.Absolute), s.Top(0), s.Bottom(0), s.Right(7), s.Justify(s.Center)).
					Children(func() {
						renderKbdBadge("Ctrl+K")
					})
			})
		})

		ui.Show(func() bool {
			if len(a.cards.Get()) == 0 {
				return false
			}
			if narrowBar.Get() && strings.TrimSpace(a.searchQuery.Get()) == "" {
				return false
			}
			return true
		}, func() {
			ui.Text(func() string {
				total := len(a.cards.Get())
				shown := len(filteredCards.Get())
				if strings.TrimSpace(a.searchQuery.Get()) != "" {
					return fmt.Sprintf("%d / %d", shown, total)
				}
				return fmt.Sprintf("%d 个应用", total)
			}).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.NoWrap(true), s.NoShrink(true), tabularNumStyle)
		})

		ui.Spacer()

		ui.ButtonBase().
			Label("手机息屏").
			Tooltip(func() string {
				if a.deviceLocked.Get() {
					return "手机已锁屏，解锁后可用"
				}
				if a.physicalScreenOff.Get() {
					return "点亮手机物理屏幕"
				}
				return "熄灭手机物理屏幕（不锁屏）"
			}).
			Disabled(func() bool {
				return a.device.Get().State != scrcpy.StateConnected || a.deviceLocked.Get() || a.physicalScreenPending.Get()
			}).
			Style(
				s.Dynamic(func() s.Attr {
					if !a.deviceLocked.Get() && a.physicalScreenOff.Get() {
						return toolbarToggleActiveStyle
					}
					return toolbarToggleStyle
				}),
				s.Dynamic(func() s.Attr {
					if narrowBar.Get() {
						return s.Padding(0, 8)
					}
					return s.Attr{}
				}),
			).
			OnClick(func() { a.TogglePhysicalScreenOffAsync() }).
			Children(func() {
				ui.Icon(icoMoon).Style(s.Width(13), s.Height(13))
				ui.Text("息屏").Style(s.FontSize(12.5), s.FontWeight(s.Medium), s.NoWrap(true))
			})

		ui.ButtonBase().
			Label("防锁屏").
			Tooltip(func() string {
				if a.deviceLocked.Get() {
					return "手机已锁屏，解锁后可用"
				}
				if a.keepUnlockedActive.Get() {
					return "关闭防锁屏"
				}
				return "保持手机不自动锁屏（最长 3 小时，手动锁屏即失效）"
			}).
			Disabled(func() bool {
				return a.device.Get().State != scrcpy.StateConnected || a.deviceLocked.Get()
			}).
			Style(
				s.Dynamic(func() s.Attr {
					if !a.deviceLocked.Get() && a.keepUnlockedActive.Get() {
						return toolbarToggleActiveStyle
					}
					return toolbarToggleStyle
				}),
				s.Dynamic(func() s.Attr {
					if narrowBar.Get() {
						return s.Padding(0, 8)
					}
					return s.Attr{}
				}),
			).
			OnClick(func() { a.ToggleKeepUnlockedAsync() }).
			Children(func() {
				ui.Icon(icoUnlock).Style(s.Width(13), s.Height(13))
				ui.Text(func() string {
					if !a.deviceLocked.Get() && a.keepUnlockedActive.Get() {
						return "防锁 " + scrcpy.FormatKeepUnlockedRemaining(a.keepUnlockedRemainMin.Get())
					}
					return "防锁屏"
				}).Style(s.FontSize(12.5), s.FontWeight(s.Medium), s.NoWrap(true), tabularNumStyle)
			})

		split := ui.SplitButton("镜像主屏")
		split.Group.Style(splitGroupStyle)
		split.Button.
			Style(splitBtnStyle, s.Dynamic(func() s.Attr {
				if narrowBar.Get() {
					return s.Padding(0, 9)
				}
				return s.Attr{}
			})).
			Tooltip("镜像手机当前主屏").
			ContextMenu(a.buildMirrorMenu).
			OnClick(func() { a.LaunchMainDisplay() })
		split.Arrow.
			Style(splitArrowBtnStyle, s.Dynamic(func() s.Attr {
				if narrowBar.Get() {
					return s.Padding(0, 6)
				}
				return s.Attr{}
			})).
			Label("主屏与通知快捷操作").
			Tooltip("更多主屏操作").
			Menu(a.buildMirrorMenu)

		ui.PrimaryButton("").
			Label("+ 添加").
			Tooltip("从手机添加应用 (Ctrl+N)").
			Style(primaryBtnStyle, s.Dynamic(func() s.Attr {
				if narrowBar.Get() {
					return s.Padding(0, 10)
				}
				return s.Attr{}
			})).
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
						s.Padding(9, 12),
						s.Gap(8),
						s.Align(s.Center),
						s.Radius(10),
						s.Background(bannerWarnBg),
						s.BorderWidth(1),
						s.BorderColor(bannerWarnBorder),
					).Children(func() {
						ui.Icon(icoAlertTriangle).Style(s.Width(15), s.Height(15), s.TextColor(bannerWarnText), s.NoShrink(true))
						ui.Text("尚未安装 scrcpy 内核，一键下载官方版本后即可投屏。").
							Style(s.Grow(1), s.MinWidth(0), s.FontSize(12), s.TextColor(bannerWarnText), s.SingleLine(true))
						ui.PrimaryButton("立即安装").Style(primarySmallBtnStyle).OnClick(func() { a.showRuntime.Set(true) })
					})
				case "unauthorized":
					ui.Row().Style(
						s.Width(s.Fill),
						s.Padding(9, 12),
						s.Gap(8),
						s.Align(s.Center),
						s.Radius(10),
						s.Background(bannerWarnBg),
						s.BorderWidth(1),
						s.BorderColor(bannerWarnBorder),
					).Children(func() {
						ui.Icon(icoAlertTriangle).Style(s.Width(15), s.Height(15), s.TextColor(bannerWarnText), s.NoShrink(true))
						ui.Text("手机尚未授权调试，请在手机屏幕勾选「始终允许」并确认。").
							Style(s.Grow(1), s.MinWidth(0), s.FontSize(12), s.TextColor(bannerWarnText), s.SingleLine(true))
						ui.Button("重新检测").Style(secondarySmallBtnStyle).Disabled(a.refreshingDevice).OnClick(func() { a.RefreshDeviceAsync(true) })
					})
				case "mdns":
					ui.Row().Style(
						s.Width(s.Fill),
						s.Padding(9, 12),
						s.Gap(8),
						s.Align(s.Center),
						s.Radius(10),
						s.Background(accentSoftBg),
						s.BorderWidth(1),
						s.BorderColor(accentSoftBorder),
					).Children(func() {
						ui.Icon(icoWifi).Style(s.Width(15), s.Height(15), s.TextColor(accentSoftText), s.NoShrink(true))
						ui.Text(func() string {
							return "发现局域网无线调试设备：" + mdnsAddr.Get()
						}).Style(s.Grow(1), s.MinWidth(0), s.FontSize(12), s.TextColor(accentSoftText), s.SingleLine(true), tabularNumStyle)
						ui.PrimaryButton("一键重连").Style(primarySmallBtnStyle).OnClick(func() {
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
					s.Width(58),
					s.Height(58),
					s.Radius(16),
					s.Align(s.Center),
					s.Justify(s.Center),
					s.Background(accentSoftBg),
					s.BorderWidth(1),
					s.BorderColor(accentSoftBorder),
					s.TextColor(accentSoftText),
					s.Shadow(sectionCardShadow),
				).Children(func() {
					ui.Icon(icoSmartphone).Style(s.Width(26), s.Height(26))
				})
				ui.Text("还没有添加任何应用").Style(s.FontSize(16), s.FontWeight(s.Semibold), s.LetterSpacing(-0.2))
				ui.Text("从已连接的手机读取应用列表，一键添加独立虚拟屏启动卡片").Style(mutedLabelStyle)
				ui.Row().Style(s.Gap(8), s.Margin(8, 0, 0, 0)).Children(func() {
					ui.PrimaryButton("从手机添加应用").
						Style(primaryBtnStyle).
						OnClick(func() { a.showAdd.Set(true) })
					ui.Button("镜像主屏").
						Style(secondaryBtnStyle).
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
					ui.Box().Style(
						s.Width(48),
						s.Height(48),
						s.Radius(14),
						s.Align(s.Center),
						s.Justify(s.Center),
						s.Background(surfaceRecessed),
						s.BorderWidth(1),
						s.BorderColor(segTrackBorder),
						s.TextColor(s.Palette.TextMuted),
					).Children(func() {
						ui.Icon(icoSearch).Style(s.Width(22), s.Height(22))
					})
					ui.Text("未找到匹配的应用").Style(s.FontSize(14.5), s.FontWeight(s.Semibold))
					ui.Text("尝试更换关键词，或清空搜索条件查看全部卡片").Style(mutedLabelStyle)
					ui.Button("清空搜索").
						Style(secondaryBtnStyle, s.Margin(4, 0, 0, 0)).
						OnClick(func() { a.searchQuery.Set("") })
				})
			}, func() {
				ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill), s.Padding(16)).Children(func() {
					ui.Box().Style(cardGridStyle).Children(func() {
						ui.For(filteredCards, func(card AppCard) string { return card.Key }, a.renderCard)
					})
				})
			})
		})
	})
}

type cardDragPayload struct {
	Key string
}

func (a *App) renderCard(card AppCard) {
	displayName := strings.TrimSpace(card.Entry.Name)
	if displayName == "" {
		displayName = card.Entry.Package
	}
	cardKey := card.Key
	pkg := strings.TrimSpace(card.Entry.Package)
	hasCustomDisplay := strings.TrimSpace(card.Entry.Display) != ""
	dragging := ui.NewSignal(false)
	reorderOver := ui.NewSignal(false)
	dropSide := ui.NewSignal(0)
	var cardEl ui.Element

	resolveCard := func() AppCard {
		if latest, ok := a.cardByKey(cardKey); ok {
			return latest
		}
		return card
	}

	ui.ButtonBase().
		Ref(&cardEl).
		Group().
		Label(displayName).
		Tooltip(displayName+"\n"+card.Entry.Package).
		Style(
			cardStyle,
			s.When(func() bool { return a.isPackageRunningReactive(pkg) }, cardRunningStyle),
			s.When(dragging, cardDraggingStyle),
			s.When(reorderOver, cardReorderOverStyle),
		).
		OnClick(func() {
			if idx := a.cardIndexByKey(cardKey); idx >= 0 {
				a.LaunchApp(idx, false)
			}
		}).
		DragFrom(func() any {
			if strings.TrimSpace(a.searchQuery.Peek()) != "" {
				return nil
			}
			return cardDragPayload{Key: cardKey}
		}).
		OnDragging(dragging.Set).
		OnDragOver(func(p cardDragPayload, over bool) {
			if p.Key == cardKey {
				reorderOver.Set(false)
				dropSide.Set(0)
				return
			}
			reorderOver.Set(over)
			if !over {
				dropSide.Set(0)
			}
		}).
		OnDragMove(func(p cardDragPayload, at ui.Point) {
			if p.Key == cardKey {
				return
			}
			b := cardEl.Bounds()
			if at.X < b.X+b.W/2 {
				dropSide.Set(-1)
			} else {
				dropSide.Set(1)
			}
		}).
		OnDrop(func(p cardDragPayload, at ui.Point) {
			reorderOver.Set(false)
			dropSide.Set(0)
			srcIdx := a.cardIndexByKey(p.Key)
			dstIdx := a.cardIndexByKey(cardKey)
			total := len(a.cards.Peek())
			if srcIdx < 0 || dstIdx < 0 || srcIdx == dstIdx || total <= 1 {
				return
			}
			b := cardEl.Bounds()
			mid := b.X + b.W/2
			target := dstIdx
			if srcIdx < dstIdx {
				if at.X < mid {
					target = dstIdx - 1
				} else {
					target = dstIdx
				}
			} else {
				if at.X > mid {
					target = dstIdx + 1
				} else {
					target = dstIdx
				}
			}
			target = max(0, min(target, total-1))
			_ = a.MoveAppTo(srcIdx, target)
		}).
		ContextMenu(func(m *ui.Menu) { a.buildCardMenu(m, resolveCard()) }).
		Children(func() {
			ui.Show(func() bool { return reorderOver.Get() && dropSide.Get() < 0 }, func() {
				ui.Box().Style(
					s.Position(s.Absolute),
					s.Left(4),
					s.Top(16),
					s.Bottom(16),
					s.Width(3),
					s.Radius(2),
					s.Background(s.Palette.Accent),
				)
			})
			ui.Show(func() bool { return reorderOver.Get() && dropSide.Get() > 0 }, func() {
				ui.Box().Style(
					s.Position(s.Absolute),
					s.Right(4),
					s.Top(16),
					s.Bottom(16),
					s.Width(3),
					s.Radius(2),
					s.Background(s.Palette.Accent),
				)
			})

			ui.Row().Style(
				s.Position(s.Absolute),
				s.Top(8),
				s.Left(8),
				s.Gap(4),
				s.Align(s.Center),
			).Children(func() {
				ui.Show(func() bool { return a.isPackageRunningReactive(pkg) }, func() {
					ui.Row().Style(
						s.Align(s.Center),
						s.Gap(4),
						s.Padding(2, 6),
						s.Radius(999),
						s.Background(activeBg),
						s.BorderWidth(1),
						s.BorderColor(accentSoftBorder),
						s.TextColor(activeTxt),
					).Children(func() {
						ui.Box().Style(s.Width(5), s.Height(5), s.Radius(999), s.Background(s.Palette.Success), s.NoShrink(true))
						ui.Text("运行").Style(s.FontSize(10.5), s.FontWeight(s.Semibold), s.NoWrap(true))
					})
				})
				if card.Entry.NoAudio {
					ui.Box().Style(s.Padding(2, 5), s.Radius(6), s.Background(muteBg), s.TextColor(muteText)).Children(func() {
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

			ui.ButtonBase().
				Label(displayName + " 更多操作").
				Tooltip("更多操作").
				Style(cardMenuBtnStyle).
				Menu(func(m *ui.Menu) { a.buildCardMenu(m, resolveCard()) }).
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
				ui.Box().Style(cardIconBoxStyle, s.Background(card.BadgeColor), s.BorderColor(s.RGBA(255, 255, 255, 0.16))).Children(func() {
					ui.Box().Style(s.Position(s.Absolute), s.Insets(0), ui.GradientFill(iconBadgeSheenGrad))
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
		})
}

func (a *App) buildCardMenu(m *ui.Menu, card AppCard) {
	total := len(a.cards.Peek())
	idx := card.Index
	pkg := strings.TrimSpace(card.Entry.Package)
	label := strings.TrimSpace(card.Entry.Name)
	if label == "" {
		label = pkg
	}

	var activeSess *RunningSession
	if pkg != "" {
		for _, rs := range a.runningSessions.Peek() {
			if !rs.IsMirror && strings.EqualFold(rs.Package, pkg) {
				cp := rs
				activeSess = &cp
				break
			}
		}
	}
	if activeSess != nil {
		sessID := activeSess.ID
		m.Item("切换至窗口").Icon(micoWindow).OnClick(func() {
			a.FocusSession(sessID)
		})
		m.Item("截取窗口画面").Icon(micoCamera).OnClick(func() {
			a.CaptureSessionScreenshotAsync(sessID)
		})
		m.Item("关闭窗口").Icon(micoClose).OnClick(func() {
			a.CloseSession(sessID, false)
		})
		m.Item("关闭并停止后台").Icon(micoPower).OnClick(func() {
			a.CloseSession(sessID, true)
		})
		m.Separator()
		m.Item("冷启动重启").Icon(micoReset).OnClick(func() {
			a.RestartAppCold(idx)
		})
		m.Item("静音启动").Icon(micoMute).OnClick(func() {
			a.LaunchApp(idx, true)
		})
		m.Item("息屏启动").Icon(micoMoon).OnClick(func() {
			a.LaunchAppWithOptions(idx, false, true)
		})
	} else {
		m.Item("启动").Icon(micoPlay).OnClick(func() {
			a.LaunchApp(idx, false)
		})
		m.Item("静音启动").Icon(micoMute).OnClick(func() {
			a.LaunchApp(idx, true)
		})
		m.Item("息屏启动").Icon(micoMoon).OnClick(func() {
			a.LaunchAppWithOptions(idx, false, true)
		})
		m.Item("冷启动").Icon(micoReset).OnClick(func() {
			a.RestartAppCold(idx)
		})
		if scrcpy.IsValidPackageName(pkg) {
			m.Item("停止手机后台").Icon(micoPower).OnClick(func() {
				a.ForceStopPackageAsync("", pkg, label)
			})
		}
	}
	m.Separator()
	m.Submenu("窗口比例", func(sub *ui.Menu) {
		curDisp := strings.TrimSpace(card.Entry.Display)
		portraitLocked, _ := a.PackageOrientationStatus(pkg)
		sub.Item("跟随全局").Checked(curDisp == "").OnClick(func() {
			a.SetAppDisplayPreset(idx, 0, 0)
		})
		sub.Separator()
		for _, item := range displayRatioPresets {
			r := item
			checked := curDisp != "" && scrcpy.DisplayMatchesRatio(curDisp, r.baseW, r.baseH)
			itemLabel := r.label
			if portraitLocked && r.baseW > r.baseH {
				itemLabel += "（锁竖屏）"
			}
			sub.Item(itemLabel).Checked(checked).OnClick(func() {
				a.SetAppDisplayPreset(idx, r.baseW, r.baseH)
			})
		}
	}).Icon(micoWindow)
	m.Item("编辑应用...").Icon(micoEdit).OnClick(func() {
		copyCard := card
		a.editingCard.Set(&copyCard)
	})
	m.Submenu("图标", func(sub *ui.Menu) {
		sub.Item("从手机获取图标").Icon(micoDownload).OnClick(func() {
			a.FetchAppIconAsync(idx)
		})
		sub.Item("更换本地图标...").Icon(micoImage).OnClick(func() {
			a.PickAppIconAsync(idx)
		})
		sub.Item("恢复默认徽章").Icon(micoReset).Disabled(!card.HasIcon).OnClick(func() {
			a.ResetAppIcon(idx)
		})
	}).Icon(micoImage)
	m.Submenu("排序", func(sub *ui.Menu) {
		sub.Item("移至首位").Icon(micoLeft).Disabled(idx <= 0).OnClick(func() {
			_ = a.MoveAppTo(idx, 0)
		})
		sub.Item("前移").Icon(micoLeft).Disabled(idx <= 0).OnClick(func() {
			_ = a.MoveApp(idx, -1)
		})
		sub.Item("后移").Icon(micoRight).Disabled(idx >= total-1).OnClick(func() {
			_ = a.MoveApp(idx, 1)
		})
	}).Icon(micoLayers)
	m.Separator()
	m.Item("删除").Icon(micoTrash).Danger().OnClick(func() {
		_ = a.DeleteApp(idx)
	})
}

func (a *App) buildMirrorMenu(m *ui.Menu) {
	m.Item("镜像主屏").Icon(micoMonitor).OnClick(func() {
		a.LaunchMainDisplay()
	})
	m.Item("息屏镜像主屏").Icon(micoMoon).Trailing("Alt+O").OnClick(func() {
		a.LaunchMainDisplayWithOptions(true)
	})
	m.Separator()
	m.Item("展开通知栏").Icon(micoBell).Trailing("Alt+N").OnClick(func() {
		a.LaunchNotifications()
	})
	m.Item("展开快捷设置").Icon(micoSliders).OnClick(func() {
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
				}).Style(s.FontSize(11.5), s.NoWrap(true), tabularNumStyle)
			})

		ui.Box().Style(s.Width(1), s.Height(12), s.Background(hairlineDividerColor), s.NoShrink(true))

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
