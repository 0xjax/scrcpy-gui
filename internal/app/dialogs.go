package app

import (
	"context"
	"fmt"
	"strings"
	"sync/atomic"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/0xjax/scrcpy-gui/internal/config"
	"github.com/0xjax/scrcpy-gui/internal/runtime"
	"github.com/0xjax/scrcpy-gui/internal/scrcpy"
)

type presetChip struct {
	label string
	value string
}

var (
	editDisplayPresets = []string{
		"跟随全局默认",
		"1920x1200/160",
		"1600x1000/160",
		"1920x1080/160",
		"600x1000/160",
		"1080x1080/160",
	}
	defaultDisplayPresets = []string{
		"1920x1200/160",
		"1600x1000/160",
		"1920x1080/160",
		"1280x800/160",
	}
	editDisplayChips = []presetChip{
		{label: "跟随全局", value: "跟随全局默认"},
		{label: "1920×1200", value: "1920x1200/160"},
		{label: "1600×1000", value: "1600x1000/160"},
		{label: "竖屏 600×1000", value: "600x1000/160"},
		{label: "方形 1080×1080", value: "1080x1080/160"},
	}
	defaultDisplayChips = []presetChip{
		{label: "1920×1200", value: "1920x1200/160"},
		{label: "1600×1000", value: "1600x1000/160"},
		{label: "1920×1080", value: "1920x1080/160"},
		{label: "1280×800", value: "1280x800/160"},
	}
	bitrateChips = []presetChip{
		{label: "8M (省流量)", value: "8M"},
		{label: "12M (均衡)", value: "12M"},
		{label: "16M (高清)", value: "16M"},
		{label: "24M (极清)", value: "24M"},
	}
	themeValues = []string{"system", "light", "dark"}
	afterValues = []string{"keep", "minimize", "exit"}
)

func dialogHeader(icon *ui.SVG, title, closeLabel string, onClose func()) {
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10)).Children(func() {
		ui.Box().Style(
			s.Width(32),
			s.Height(32),
			s.Radius(9),
			s.Align(s.Center),
			s.Justify(s.Center),
			s.NoShrink(true),
			s.Background(accentSoftBg),
			s.BorderWidth(1),
			s.BorderColor(accentSoftBorder),
			s.TextColor(accentSoftText),
		).Children(func() {
			ui.Icon(icon).Style(s.Width(16), s.Height(16))
		})
		ui.Text(title).Style(titleStyle, s.Grow(1), s.MinWidth(0), s.SingleLine(true))
		ui.ButtonBase().Label(closeLabel).Style(iconCloseBtnStyle).OnClick(onClose).Children(func() {
			ui.Icon(icoX).Style(s.Width(15), s.Height(15))
		})
	})
}

func settingToggleRow(sig *ui.Signal[bool], title, desc string) {
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10), s.Padding(2, 0)).Children(func() {
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
			ui.Text(title).Style(s.FontSize(13), s.FontWeight(s.Medium))
			if desc != "" {
				ui.Text(desc).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted))
			}
		})
		ui.Switch(sig, "").Label(title)
	})
}

func presetChips(sig *ui.Signal[string], items []presetChip) {
	ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(5)).Children(func() {
		for _, item := range items {
			chip := item
			ui.ButtonBase().
				Label(chip.label).
				Style(s.Dynamic(func() s.Attr {
					if strings.EqualFold(strings.TrimSpace(sig.Get()), chip.value) {
						return presetChipActiveStyle
					}
					return presetChipStyle
				})).
				OnClick(func() { sig.Set(chip.value) }).
				Children(func() {
					ui.Text(chip.label).Style(s.FontSize(11.5), s.NoWrap(true))
				})
		}
	})
}

func (a *App) renderAddDialog() {
	ui.Dialog(a.showAdd, func(panel ui.Element) {
		panel.Label("添加手机应用")
		panel.Style(
			dialogPanelMotionStyle,
			s.Width(520),
			s.MaxWidth(s.Percent(92)),
			s.MaxHeight(s.Percent(92)),
		)

		c := ui.Current()
		var closed atomic.Bool
		var activeCancel context.CancelFunc
		ui.OnCleanup(func() {
			closed.Store(true)
			if activeCancel != nil {
				activeCancel()
			}
		})

		allApps := ui.NewSignalFunc([]scrcpy.DeviceAppItem(nil), nil)
		loading := ui.NewSignal(true)
		errMsg := ui.NewSignal("")
		keyword := ui.NewSignal("")
		userOnly := ui.NewSignal(false)
		selectedPkg := ui.NewSignal("")
		manualName := ui.NewSignal("")
		manualPkg := ui.NewSignal("")

		existingSet := make(map[string]bool)
		a.mu.Lock()
		for _, entry := range a.cfg.Apps {
			pkg := strings.ToLower(strings.TrimSpace(entry.Package))
			if pkg != "" {
				existingSet[pkg] = true
			}
		}
		a.mu.Unlock()

		startLoadApps := func() {
			if activeCancel != nil {
				activeCancel()
			}
			ctx, cancel := context.WithTimeout(context.Background(), 28*time.Second)
			activeCancel = cancel
			go func() {
				defer cancel()
				items, err := scrcpy.FetchInstalledAppsForDevice(ctx, a.paths, a.SelectedSerial())
				if closed.Load() {
					return
				}
				c.Post(func() {
					if closed.Load() {
						return
					}
					loading.Set(false)
					if err != nil {
						allApps.Set(nil)
						errMsg.Set(err.Error())
						return
					}
					allApps.Set(items)
				})
			}()
		}

		loadApps := func() {
			loading.Set(true)
			errMsg.Set("")
			startLoadApps()
		}

		filtered := ui.NewMemoFunc(func() []scrcpy.DeviceAppItem {
			list := allApps.Get()
			kw := strings.ToLower(strings.TrimSpace(keyword.Get()))
			onlyUser := userOnly.Get()
			var out []scrcpy.DeviceAppItem
			for _, it := range list {
				if onlyUser && it.IsSystem {
					continue
				}
				if kw != "" &&
					!strings.Contains(strings.ToLower(it.Name), kw) &&
					!strings.Contains(strings.ToLower(it.Package), kw) {
					continue
				}
				out = append(out, it)
			}
			return out
		}, nil)

		ui.Watch(selectedPkg.Get, func(pkg, _ string) {
			if pkg == "" {
				return
			}
			for _, it := range allApps.Peek() {
				if it.Package == pkg {
					manualName.Set(it.Name)
					manualPkg.Set(it.Package)
					errMsg.Set("")
					return
				}
			}
		})

		submit := func(nameVal, pkgVal string) {
			cleanPkg := strings.TrimSpace(pkgVal)
			if cleanPkg == "" {
				errMsg.Set("请从列表中选择一个应用，或手动输入应用包名。")
				return
			}
			cleanName := strings.TrimSpace(nameVal)
			if cleanName == "" {
				cleanName = cleanPkg
			}
			if err := a.AddApp(cleanName, cleanPkg); err != nil {
				errMsg.Set(err.Error())
				return
			}
			a.showAdd.Set(false)
		}

		startLoadApps()

		dialogHeader(icoPlus, "添加手机应用", "关闭添加窗口", func() {
			a.showAdd.Set(false)
		})

		// Search bar
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.SearchField(keyword).
				Placeholder("输入应用名或包名搜索...").
				Label("搜索应用").
				AutoFocus().
				Style(s.Grow(1), s.MinWidth(0))
			ui.Button("").
				Label(func() string {
					if loading.Get() {
						return "读取中..."
					}
					return "重新刷新"
				}).
				Disabled(loading).
				OnClick(loadApps).
				Children(func() {
					ui.Show(loading, func() {
						ui.Spinner().Style(s.Width(13), s.Height(13))
					}, func() {
						ui.Icon(icoRefresh).Style(s.Width(13), s.Height(13))
					})
					ui.Text(func() string {
						if loading.Get() {
							return "读取中..."
						}
						return "重新刷新"
					}).Style(s.NoWrap(true))
				})
		})

		// Filter & status line
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Text(func() string {
				if e := errMsg.Get(); e != "" {
					return e
				}
				if loading.Get() {
					return "正在从手机读取应用列表..."
				}
				total := len(allApps.Get())
				shown := len(filtered.Get())
				if total > 0 {
					return fmt.Sprintf("显示 %d / 共 %d 个应用", shown, total)
				}
				return "可手动填写下方包名添加"
			}).Style(
				s.Grow(1),
				s.MinWidth(0),
				s.SingleLine(true),
				s.FontSize(12),
				s.TextColor(func() s.Color {
					if errMsg.Get() != "" {
						return s.Palette.Danger
					}
					return s.Palette.TextMuted
				}),
			)
			ui.Switch(userOnly, "仅显示用户应用")
		})

		// Virtualized app list
		ui.Column().Style(listBoxStyle, s.Height(208)).Children(func() {
			ui.List(filtered, func(it scrcpy.DeviceAppItem) string { return it.Package }, func(it scrcpy.DeviceAppItem, _ ui.ListRow) {
				added := existingSet[strings.ToLower(it.Package)]
				badgeText := scrcpy.GetBadgeText(it.Name)
				badgeColor := s.Hex(scrcpy.GetBadgeColor(it.Package))

				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Padding(6, 10), s.Gap(10)).Children(func() {
					ui.Box().Style(
						s.Width(30),
						s.Height(30),
						s.Radius(8),
						s.Align(s.Center),
						s.Justify(s.Center),
						s.NoShrink(true),
						s.Background(badgeColor),
					).Children(func() {
						ui.Text(badgeText).Style(s.FontSize(12), s.FontWeight(s.Bold), s.TextColor(s.Hex("#ffffff")))
					})
					ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1)).Children(func() {
						ui.Text(it.Name).Style(s.FontSize(13), s.FontWeight(s.Medium), s.SingleLine(true))
						ui.Text(it.Package).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
					})
					if it.IsSystem {
						ui.Text("系统").Style(pillBaseStyle, s.Background(sysBg), s.TextColor(sysTxt))
					}
					if added {
						ui.Text("已添加").Style(pillBaseStyle, s.Background(activeBg), s.TextColor(activeTxt))
					}
				})
			}).
				RowHeight(48).
				RowLabel(func(it scrcpy.DeviceAppItem) string { return it.Name }).
				Select(selectedPkg).
				OnActivate(func(it scrcpy.DeviceAppItem) { submit(it.Name, it.Package) }).
				Label("手机应用列表").
				Style(s.Grow(1), s.Width(s.Fill)).
				Children(func() {
					ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Padding(16)).Children(func() {
						ui.Text(func() string {
							if loading.Get() {
								return "正在读取手机已安装应用..."
							}
							if len(allApps.Get()) == 0 {
								return "未获取到应用列表，请检查手机连接或直接手动填写包名"
							}
							return "没有匹配的应用"
						}).Style(mutedLabelStyle)
					})
				})
		})

		// Manual inputs
		ui.Row().Style(sectionBoxStyle, s.Gap(10), s.Align(s.Start)).Children(func() {
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(4)).Children(func() {
				ui.Text("显示名称（可修改）").Style(mutedLabelStyle)
				ui.TextInput(manualName).
					Placeholder("例如：WeChat").
					OnSubmit(func() { submit(manualName.Peek(), manualPkg.Peek()) }).
					Label("显示名称").
					Style(s.Width(s.Fill))
			})
			ui.Column().Style(s.Grow(1.2), s.MinWidth(0), s.Gap(4)).Children(func() {
				ui.Text("应用包名（也可手动填写）").Style(mutedLabelStyle)
				ui.TextInput(manualPkg).
					Placeholder("com.tencent.mm").
					OnSubmit(func() { submit(manualName.Peek(), manualPkg.Peek()) }).
					Label("应用包名").
					Style(s.Width(s.Fill))
			})
		})

		// Footer buttons
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Justify(s.End)).Children(func() {
			ui.Button("取消").OnClick(func() { a.showAdd.Set(false) })
			ui.PrimaryButton("添加").OnClick(func() { submit(manualName.Peek(), manualPkg.Peek()) })
		})
	})
}

func (a *App) renderEditDialog() {
	ui.DialogFor(a.editingCard, func(card *AppCard, panel ui.Element) {
		panel.Label("编辑应用")
		panel.Style(
			dialogPanelMotionStyle,
			s.Width(540),
			s.MaxWidth(s.Percent(92)),
			s.MaxHeight(s.Percent(92)),
		)

		nameSig := ui.NewSignal(card.Entry.Name)
		pkgSig := ui.NewSignal(card.Entry.Package)
		dispInit := strings.TrimSpace(card.Entry.Display)
		if dispInit == "" {
			dispInit = "跟随全局默认"
		}
		dispSig := ui.NewSignal(dispInit)
		noAudioSig := ui.NewSignal(card.Entry.NoAudio)
		extraSig := ui.NewSignal(card.Entry.ExtraArgs)
		errText := ui.NewSignal("")

		liveIconBmp := ui.NewMemo(func() *ui.Bitmap {
			for _, c := range a.cards.Get() {
				if c.Key == card.Key {
					return c.Bitmap
				}
			}
			return card.Bitmap
		})
		liveHasIcon := ui.NewMemo(func() bool {
			for _, c := range a.cards.Get() {
				if c.Key == card.Key {
					return c.HasIcon
				}
			}
			return card.HasIcon
		})

		save := func() {
			if err := a.UpdateApp(
				card.Index,
				nameSig.Peek(),
				pkgSig.Peek(),
				dispSig.Peek(),
				noAudioSig.Peek(),
				extraSig.Peek(),
			); err != nil {
				errText.Set(err.Error())
				return
			}
			a.editingCard.Set(nil)
		}

		titleName := strings.TrimSpace(card.Entry.Name)
		if titleName == "" {
			titleName = card.Entry.Package
		}

		dialogHeader(icoEdit, "编辑应用 - "+titleName, "关闭编辑窗口", func() {
			a.editingCard.Set(nil)
		})

		ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(7)).Children(func() {
				// Live preview & icon management card
				ui.Row().Style(sectionBoxStyle, s.Padding(8, 12), s.Align(s.Center), s.Gap(10)).Children(func() {
					ui.Show(func() bool { return liveIconBmp.Get() != nil }, func() {
						ui.Box().Style(cardIconBoxStyle, s.Width(44), s.Height(44), s.Radius(11)).Children(func() {
							ui.Image(func() ui.ImageSource { return liveIconBmp.Get() }).
								Fit(ui.Cover).
								Style(s.Width(s.Fill), s.Height(s.Fill))
						})
					}, func() {
						ui.Box().Style(cardIconBoxStyle, s.Width(44), s.Height(44), s.Radius(11), s.Background(card.BadgeColor)).Children(func() {
							ui.Text(func() string {
								n := strings.TrimSpace(nameSig.Get())
								if n == "" {
									n = strings.TrimSpace(pkgSig.Get())
								}
								return scrcpy.GetBadgeText(n)
							}).Style(s.FontSize(16), s.FontWeight(s.Bold), s.TextColor(s.Hex("#ffffff")))
						})
					})

					ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
						ui.Text(func() string {
							n := strings.TrimSpace(nameSig.Get())
							if n == "" {
								return strings.TrimSpace(pkgSig.Get())
							}
							return n
						}).Style(s.FontSize(13.5), s.FontWeight(s.Semibold), s.SingleLine(true))
						ui.Text(func() string {
							return strings.TrimSpace(pkgSig.Get())
						}).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
					})

					ui.Row().Style(s.Gap(5), s.Align(s.Center), s.NoShrink(true)).Children(func() {
						ui.Button("获取图标").Style(smallBtnStyle).OnClick(func() {
							a.FetchAppIconAsync(card.Index)
						})
						ui.Button("本地图标...").Style(smallBtnStyle).OnClick(func() {
							a.PickAppIconAsync(card.Index)
						})
						ui.Button("恢复徽章").Style(smallBtnStyle).
							Disabled(func() bool { return !liveHasIcon.Get() }).
							OnClick(func() { a.ResetAppIcon(card.Index) })
					})
				})

				// Name & package
				ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Start)).Children(func() {
					ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
						ui.Text("显示名称").Style(mutedLabelStyle)
						ui.TextInput(nameSig).OnSubmit(save).Label("显示名称").AutoFocus().Style(s.Width(s.Fill))
					})
					ui.Column().Style(s.Grow(1.2), s.MinWidth(0), s.Gap(3)).Children(func() {
						ui.Text("应用包名").Style(mutedLabelStyle)
						ui.TextInput(pkgSig).OnSubmit(save).Label("应用包名").Style(s.Width(s.Fill))
					})
				})

				// Display size presets
				ui.Column().Style(sectionBoxStyle, s.Padding(8, 12), s.Gap(5)).Children(func() {
					ui.Text("初始窗口尺寸 / DPI（留空或选默认即跟随全局）").Style(mutedLabelStyle)
					ui.Autocomplete(dispSig, editDisplayPresets, ui.AutocompleteOptions{OpenOnClick: true}).
						Label("初始窗口尺寸").
						Style(s.Width(s.Fill))
					presetChips(dispSig, editDisplayChips)
				})

				// Launch flags
				ui.Column().Style(sectionBoxStyle, s.Padding(8, 12), s.Gap(5)).Children(func() {
					settingToggleRow(noAudioSig, "静音启动 (--no-audio，多开不抢声音)", "禁止转发此窗口音频到电脑扬声器")
					ui.Divider()
					ui.Column().Style(s.Width(s.Fill), s.Gap(3)).Children(func() {
						ui.Text("附加 scrcpy 参数（可选，如 --max-fps=60）").Style(mutedLabelStyle)
						ui.TextInput(extraSig).Placeholder("例如：--max-fps=60 --fullscreen").OnSubmit(save).Label("附加参数").Style(s.Width(s.Fill))
					})
				})
			})
		})

		ui.Show(func() bool { return errText.Get() != "" }, func() {
			ui.Text(errText).Style(s.FontSize(12), s.TextColor(s.Palette.Danger))
		})

		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Justify(s.End)).Children(func() {
			ui.Button("取消").OnClick(func() { a.editingCard.Set(nil) })
			ui.PrimaryButton("保存").OnClick(save)
		})
	})
}

func indexOfString(list []string, target string) int {
	for i, v := range list {
		if strings.EqualFold(v, target) {
			return i
		}
	}
	return 0
}

func (a *App) renderSettingsDialog() {
	ui.Dialog(a.showSettings, func(panel ui.Element) {
		panel.Label("全局默认设置")
		panel.Style(
			dialogPanelMotionStyle,
			s.Width(520),
			s.MaxWidth(s.Percent(92)),
			s.MaxHeight(s.Percent(92)),
		)

		c := ui.Current()
		var closed atomic.Bool
		var shortcutCancel context.CancelFunc
		ui.OnCleanup(func() {
			closed.Store(true)
			if shortcutCancel != nil {
				shortcutCancel()
			}
		})

		a.mu.Lock()
		d := a.cfg.Defaults
		disableActions := a.disableDeviceActions
		a.mu.Unlock()

		tab := ui.NewSignal(0)
		themeIdx := ui.NewSignal(indexOfString(themeValues, d.Theme))
		afterIdx := ui.NewSignal(indexOfString(afterValues, d.AfterLaunch))
		dispSig := ui.NewSignal(d.Display)
		bitrateSig := ui.NewSignal(d.Bitrate)
		flexSig := ui.NewSignal(d.FlexDisplay)
		awakeSig := ui.NewSignal(d.StayAwake)
		keepActiveSig := ui.NewSignal(d.KeepActive)
		turnOffSig := ui.NewSignal(d.TurnScreenOff)
		powerOffSig := ui.NewSignal(d.PowerOffOnClose)
		noDecorSig := ui.NewSignal(d.NoSystemDecorations)
		traySig := ui.NewSignal(d.CloseToTray)
		shortcutExists := ui.NewSignal(a.StartMenuShortcutExists())
		shortcutBusy := ui.NewSignal(false)
		errText := ui.NewSignal("")

		installShortcut := func() {
			if shortcutBusy.Peek() {
				return
			}
			errText.Set("")
			if disableActions {
				if _, err := a.InstallStartMenuShortcut(context.Background()); err != nil {
					errText.Set(err.Error())
					return
				}
				shortcutExists.Set(true)
				a.setFooter("success", "已创建开始菜单快捷方式")
				return
			}
			if shortcutCancel != nil {
				shortcutCancel()
			}
			ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
			shortcutCancel = cancel
			shortcutBusy.Set(true)

			go func() {
				defer cancel()
				_, err := a.InstallStartMenuShortcut(ctx)
				if closed.Load() {
					return
				}
				c.Post(func() {
					if closed.Load() {
						return
					}
					shortcutBusy.Set(false)
					if err != nil {
						if ctx.Err() == nil {
							errText.Set(err.Error())
						}
						return
					}
					shortcutExists.Set(true)
					a.setFooter("success", "已创建开始菜单快捷方式")
				})
			}()
		}

		removeShortcut := func() {
			if shortcutBusy.Peek() {
				return
			}
			errText.Set("")
			if err := a.RemoveStartMenuShortcut(); err != nil {
				errText.Set(err.Error())
				return
			}
			shortcutExists.Set(false)
			a.setFooter("info", "已移除开始菜单快捷方式")
		}

		save := func() {
			ti := themeIdx.Peek()
			if ti < 0 || ti >= len(themeValues) {
				ti = 0
			}
			ai := afterIdx.Peek()
			if ai < 0 || ai >= len(afterValues) {
				ai = 0
			}
			next := config.DefaultsConfig{
				Theme:               themeValues[ti],
				Display:             strings.TrimSpace(dispSig.Peek()),
				Bitrate:             strings.TrimSpace(bitrateSig.Peek()),
				FlexDisplay:         flexSig.Peek(),
				StayAwake:           awakeSig.Peek(),
				KeepActive:          keepActiveSig.Peek(),
				TurnScreenOff:       turnOffSig.Peek(),
				PowerOffOnClose:     powerOffSig.Peek(),
				NoSystemDecorations: noDecorSig.Peek(),
				CloseToTray:         traySig.Peek(),
				AfterLaunch:         afterValues[ai],
			}
			if err := a.SaveSettings(next); err != nil {
				errText.Set(err.Error())
				return
			}
			a.showSettings.Set(false)
		}

		dialogHeader(icoSettings, "全局默认设置", "关闭设置窗口", func() {
			a.showSettings.Set(false)
		})

		ui.Segmented(tab, "通用", "显示与投屏", "息屏与保活").FillEqually().Label("设置分组")

		ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0)).Children(func() {
			ui.TabPanels(tab,
				// Tab 0: 通用
				func() {
					ui.Column().Style(s.Width(s.Fill), s.Gap(8), s.Padding(0)).Children(func() {
						ui.Column().Style(sectionBoxStyle, s.Gap(6)).Children(func() {
							ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(12)).Children(func() {
								ui.Text("主题外观").Style(s.Width(84), s.NoShrink(true), s.FontSize(12.5), s.FontWeight(s.Medium))
								ui.Segmented(themeIdx, "跟随系统", "浅色", "深色").FillEqually().Label("主题外观").Style(s.Grow(1), s.MinWidth(0))
							})
							ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(12)).Children(func() {
								ui.Text("启动应用后").Style(s.Width(84), s.NoShrink(true), s.FontSize(12.5), s.FontWeight(s.Medium))
								ui.Segmented(afterIdx, "保持打开", "最小化", "自动退出").FillEqually().Label("启动应用后").Style(s.Grow(1), s.MinWidth(0))
							})
							ui.Divider()
							settingToggleRow(traySig, "关闭窗口时最小化到系统托盘", "关闭主窗口时常驻系统托盘，随时快速启动")
						})

						ui.Row().Style(sectionBoxStyle, s.Align(s.Center)).Children(func() {
							ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
								ui.Text("上游 scrcpy 内核版本").Style(mutedLabelStyle)
								ui.Text(func() string {
									v := a.activeVersion.Get()
									if v == "" {
										return "未安装（点击右侧下载）"
									}
									return "当前启用：" + v
								}).Style(s.FontSize(12.5), s.FontWeight(s.Medium))
							})
							ui.Button("管理上游版本...").OnClick(func() {
								a.showRuntime.Set(true)
							})
						})

						if startMenuShortcutSupported() {
							ui.Row().Style(sectionBoxStyle, s.Align(s.Center)).Children(func() {
								ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
									ui.Text("开始菜单快捷方式（Windows 搜索）").Style(mutedLabelStyle)
									ui.Text(func() string {
										if shortcutExists.Get() {
											return "已添加到开始菜单（支持 Windows 搜索）"
										}
										return "未添加（添加后可在 Windows 搜索启动）"
									}).Style(s.FontSize(12.5), s.FontWeight(s.Medium))
								})
								ui.Button(func() string {
									if shortcutExists.Get() {
										return "更新快捷方式"
									}
									return "添加到开始菜单"
								}).Disabled(shortcutBusy).OnClick(installShortcut)
								ui.Show(shortcutExists, func() {
									ui.Button("移除").Style(smallBtnStyle).Disabled(shortcutBusy).OnClick(removeShortcut)
								})
							})
						}
					})
				},
				// Tab 1: 显示与投屏
				func() {
					ui.Column().Style(s.Width(s.Fill), s.Gap(8), s.Padding(0)).Children(func() {
						ui.Column().Style(sectionBoxStyle, s.Gap(5)).Children(func() {
							ui.Text("默认分辨率 / DPI").Style(s.FontSize(12.5), s.FontWeight(s.Semibold))
							ui.Autocomplete(dispSig, defaultDisplayPresets, ui.AutocompleteOptions{OpenOnClick: true}).
								Label("默认分辨率").
								Style(s.Width(s.Fill))
							presetChips(dispSig, defaultDisplayChips)
						})

						ui.Column().Style(sectionBoxStyle, s.Gap(5)).Children(func() {
							ui.Text("默认视频码率（如 16M、8M）").Style(s.FontSize(12.5), s.FontWeight(s.Semibold))
							ui.TextInput(bitrateSig).Label("默认码率").Style(s.Width(s.Fill))
							presetChips(bitrateSig, bitrateChips)
						})

						ui.Column().Style(sectionBoxStyle, s.Gap(5)).Children(func() {
							settingToggleRow(flexSig, "随窗口实时缩放 (-x)", "自动适配桌面可用工作区，拖动窗体实时调整分辨率")
							ui.Divider()
							settingToggleRow(noDecorSig, "禁用虚拟屏系统装饰 (--no-vd-system-decorations)", "隐藏 Android 虚拟屏自带状态/导航装饰栏")
						})
					})
				},
				// Tab 2: 息屏与保活
				func() {
					ui.Column().Style(s.Width(s.Fill), s.Gap(8), s.Padding(0)).Children(func() {
						ui.Column().Style(sectionBoxStyle, s.Gap(5)).Children(func() {
							settingToggleRow(keepActiveSig, "保持活跃防休眠 (--keep-active)", "无线调试场景下也能防止手机自动熄屏锁屏")
							ui.Divider()
							settingToggleRow(awakeSig, "插线保持常亮 (--stay-awake)", "仅 USB 连接或充电状态下保持设备不休眠")
							ui.Divider()
							settingToggleRow(turnOffSig, "启动时熄灭手机屏幕 (-S / --turn-screen-off)", "投屏窗口打开后自动关闭手机物理屏幕")
							ui.Divider()
							settingToggleRow(powerOffSig, "关闭窗口时熄灭屏幕 (--power-off-on-close)", "退出投屏窗口时让手机物理屏幕保持熄灭")
						})

						ui.Row().Style(
							s.Width(s.Fill),
							s.Padding(8, 10),
							s.Gap(8),
							s.Align(s.Center),
							s.Radius(10),
							s.Background(accentSoftBg),
							s.BorderWidth(1),
							s.BorderColor(accentSoftBorder),
						).Children(func() {
							ui.Icon(icoInfo).Style(s.Width(15), s.Height(15), s.TextColor(accentSoftText), s.NoShrink(true))
							ui.Text("已锁屏设备需先解锁 1 次；窗口内可随时按 Alt+O 息屏、Alt+Shift+O 亮屏、Alt+N 展开通知。").
								Style(s.Grow(1), s.MinWidth(0), s.FontSize(12), s.TextColor(accentSoftText))
						})
					})
				},
			)
		})

		ui.Show(func() bool { return errText.Get() != "" }, func() {
			ui.Text(errText).Style(s.FontSize(12), s.TextColor(s.Palette.Danger))
		})

		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Justify(s.End)).Children(func() {
			ui.Button("取消").OnClick(func() { a.showSettings.Set(false) })
			ui.PrimaryButton("保存").OnClick(save)
		})
	})
}

func (a *App) renderRuntimeDialog() {
	ui.Dialog(a.showRuntime, func(panel ui.Element) {
		panel.Label("上游 scrcpy 版本管理")
		panel.Style(
			dialogPanelMotionStyle,
			s.Width(560),
			s.MaxWidth(s.Percent(94)),
			s.MaxHeight(s.Percent(92)),
		)

		c := ui.Current()
		var closed atomic.Bool
		var activeCancel context.CancelFunc
		ui.OnCleanup(func() {
			closed.Store(true)
			if activeCancel != nil {
				activeCancel()
			}
		})

		initialRows := a.BuildRuntimeRows(a.upstreamReleases.Peek())
		initSelected := ""
		if len(initialRows) > 0 {
			initSelected = initialRows[0].Tag
		}
		selectedTag := ui.NewSignal(initSelected)
		busy := ui.NewSignal(true)
		statusText := ui.NewSignal("正在从 GitHub 查询 Genymobile/scrcpy 最新版本...")
		errText := ui.NewSignal("")
		progressPct := ui.NewSignal(-1.0)
		showProgress := ui.NewSignal(false)
		pendingSwitch := ui.NewSignal("")
		pendingDelete := ui.NewSignal("")
		localRev := ui.NewSignal(0)

		rowsMemo := ui.NewMemoFunc(func() []RuntimeRow {
			_ = localRev.Get()
			_ = a.activeVersion.Get()
			return a.BuildRuntimeRows(a.upstreamReleases.Get())
		}, nil)

		selectFirstIfMissing := func(rows []RuntimeRow, prefer string) {
			if prefer != "" {
				for _, r := range rows {
					if strings.EqualFold(r.Tag, prefer) {
						selectedTag.Set(r.Tag)
						return
					}
				}
			}
			cur := selectedTag.Peek()
			for _, r := range rows {
				if strings.EqualFold(r.Tag, cur) {
					return
				}
			}
			if len(rows) > 0 {
				selectedTag.Set(rows[0].Tag)
			} else {
				selectedTag.Set("")
			}
		}

		currentRow := ui.NewMemoFunc(func() *RuntimeRow {
			tag := selectedTag.Get()
			for _, r := range rowsMemo.Get() {
				if strings.EqualFold(r.Tag, tag) {
					rowCopy := r
					return &rowCopy
				}
			}
			return nil
		}, nil)

		startFetchUpstream := func() {
			if activeCancel != nil {
				activeCancel()
			}
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			activeCancel = cancel

			go func() {
				defer cancel()
				list, err := runtime.FetchUpstreamReleases(ctx)
				if closed.Load() {
					return
				}
				c.Post(func() {
					if closed.Load() {
						return
					}
					busy.Set(false)
					if err != nil {
						errText.Set(err.Error())
						statusText.Set("")
						return
					}
					a.upstreamReleases.Set(list)
					rows := a.BuildRuntimeRows(list)
					selectFirstIfMissing(rows, "")
					if len(list) > 0 {
						statusText.Set(fmt.Sprintf("已加载 %d 个上游 win64 版本（最新：%s）", len(list), list[0].TagName))
					} else {
						statusText.Set("未获取到支持 win64 的上游 Release。")
					}
				})
			}()
		}

		fetchUpstream := func() {
			if busy.Peek() {
				return
			}
			busy.Set(true)
			errText.Set("")
			pendingDelete.Set("")
			statusText.Set("正在从 GitHub 查询 Genymobile/scrcpy 最新版本...")
			startFetchUpstream()
		}

		startDownload := func() {
			row := currentRow.Peek()
			if busy.Peek() || row == nil || row.Release == nil || row.IsInstalled {
				return
			}
			rel := *row.Release
			if activeCancel != nil {
				activeCancel()
			}
			ctx, cancel := context.WithCancel(context.Background())
			activeCancel = cancel

			busy.Set(true)
			errText.Set("")
			pendingDelete.Set("")
			pendingSwitch.Set("")
			showProgress.Set(true)
			progressPct.Set(-1.0)
			statusText.Set("准备下载 " + rel.TagName + "...")

			go func() {
				defer cancel()
				err := runtime.DownloadAndInstallRelease(ctx, a.paths, rel, func(p runtime.DownloadProgress) {
					if closed.Load() {
						return
					}
					c.Post(func() {
						if closed.Load() {
							return
						}
						statusText.Set(p.Message)
						if p.TotalBytes > 0 || p.Phase != "downloading" {
							progressPct.Set(float64(p.Percent) / 100.0)
						} else {
							progressPct.Set(-1.0)
						}
					})
				})
				if closed.Load() {
					return
				}
				c.Post(func() {
					if closed.Load() {
						return
					}
					busy.Set(false)
					showProgress.Set(false)
					if err != nil {
						if ctx.Err() == nil {
							errText.Set(err.Error())
						}
						return
					}
					a.syncCardsOnMain()
					localRev.Update(func(n int) int { return n + 1 })
					selectedTag.Set(rel.TagName)
					statusText.Set("scrcpy " + rel.TagName + " 已安装就绪。")
					a.setFooter("success", "scrcpy "+rel.TagName+" 已安装就绪")
					if !strings.EqualFold(runtime.ActiveVersion(a.paths), rel.TagName) {
						pendingSwitch.Set(rel.TagName)
					}
				})
			}()
		}

		activateTag := func(tag string) {
			if busy.Peek() || tag == "" {
				return
			}
			errText.Set("")
			pendingSwitch.Set("")
			pendingDelete.Set("")
			if err := a.SetActiveRuntimeVersion(tag); err != nil {
				errText.Set(err.Error())
				return
			}
			localRev.Update(func(n int) int { return n + 1 })
			statusText.Set("已切换为 " + tag + "（后续启动应用将使用此版本）")
		}

		confirmDeleteTag := func(tag string) {
			if busy.Peek() || tag == "" {
				return
			}
			errText.Set("")
			pendingDelete.Set("")
			if err := a.DeleteRuntimeVersion(tag); err != nil {
				errText.Set(err.Error())
				return
			}
			localRev.Update(func(n int) int { return n + 1 })
			rows := a.BuildRuntimeRows(a.upstreamReleases.Peek())
			selectFirstIfMissing(rows, "")
			statusText.Set("已删除本地版本 " + tag)
		}

		startFetchUpstream()

		dialogHeader(icoPackage, "上游 scrcpy 版本管理 (win64)", "关闭版本管理窗口", func() {
			a.showRuntime.Set(false)
		})

		// Hero status card
		ui.Row().Style(sectionBoxStyle, s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
				ui.Text("当前内核版本").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
				ui.Text(func() string {
					v := a.activeVersion.Get()
					if v == "" {
						return "当前启用：未安装"
					}
					return "当前启用：" + v
				}).Style(s.FontSize(13.5), s.FontWeight(s.Semibold))
			})
			ui.Button("打开 runtime 目录").Style(smallBtnStyle).OnClick(a.OpenRuntimeDir)
			ui.Button("").
				Label("检查上游版本").
				Style(smallBtnStyle).
				Disabled(busy).
				OnClick(fetchUpstream).
				Children(func() {
					ui.Show(busy, func() {
						ui.Spinner().Style(s.Width(12), s.Height(12))
					}, func() {
						ui.Icon(icoRefresh).Style(s.Width(12), s.Height(12))
					})
					ui.Text("检查上游版本").Style(s.NoWrap(true))
				})
		})

		// Version list
		ui.Column().Style(listBoxStyle, s.Height(216)).Children(func() {
			ui.List(rowsMemo, func(r RuntimeRow) string { return r.Tag }, func(r RuntimeRow, _ ui.ListRow) {
				sub := fmt.Sprintf(`本地已安装（runtime\%s\）`, r.Tag)
				if r.Release != nil {
					mb := float64(r.Release.AssetSize) / (1024.0 * 1024.0)
					if r.Release.PublishedDate != "" {
						sub = fmt.Sprintf("%s · %s (%.1f MB)", r.Release.PublishedDate, r.Release.AssetName, mb)
					} else {
						sub = r.Release.AssetName
					}
				}
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Padding(7, 10), s.Gap(8)).Children(func() {
					ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
						ui.Text("scrcpy "+r.Tag).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.SingleLine(true))
						ui.Text(sub).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
					})
					switch {
					case r.IsActive:
						ui.Text("当前启用").Style(pillBaseStyle, s.Background(activeBg), s.TextColor(activeTxt))
					case r.IsInstalled:
						ui.Text("已安装").Style(pillBaseStyle, s.Background(portraitBg), s.TextColor(portraitTxt))
					default:
						ui.Text("未安装").Style(pillBaseStyle, s.Background(sysBg), s.TextColor(sysTxt))
					}
				})
			}).
				RowHeight(50).
				RowLabel(func(r RuntimeRow) string { return "scrcpy " + r.Tag }).
				Select(selectedTag).
				Label("scrcpy 版本列表").
				Style(s.Grow(1), s.Width(s.Fill)).
				Children(func() {
					ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Padding(16)).Children(func() {
						ui.Text("暂无已安装版本，正在检查上游 Release...").Style(mutedLabelStyle)
					})
				})
		})

		ui.Show(showProgress, func() {
			ui.ProgressBar(progressPct).Label("下载进度").Style(s.Width(s.Fill), s.Height(6))
		})

		ui.Text(func() string {
			if e := errText.Get(); e != "" {
				return e
			}
			return statusText.Get()
		}).Style(
			s.Width(s.Fill),
			s.SingleLine(true),
			s.FontSize(12),
			s.TextColor(func() s.Color {
				if errText.Get() != "" {
					return s.Palette.Danger
				}
				return s.Palette.TextMuted
			}),
		)

		ui.Show(func() bool { return pendingSwitch.Get() != "" }, func() {
			ui.Row().Style(
				s.Width(s.Fill),
				s.Padding(10, 12),
				s.Gap(8),
				s.Align(s.Center),
				s.Radius(10),
				s.Background(accentSoftBg),
				s.BorderWidth(1),
				s.BorderColor(accentSoftBorder),
			).Children(func() {
				ui.Icon(icoCheck).Style(s.Width(15), s.Height(15), s.TextColor(accentSoftText), s.NoShrink(true))
				ui.Text(func() string {
					return fmt.Sprintf("已安装 scrcpy %s，是否立即切换为当前启用版本？", pendingSwitch.Get())
				}).Style(s.FontSize(12), s.Grow(1), s.MinWidth(0))
				ui.PrimaryButton("立即切换").Style(smallBtnStyle).OnClick(func() {
					activateTag(pendingSwitch.Peek())
				})
				ui.Button("暂不").Style(smallBtnStyle).OnClick(func() { pendingSwitch.Set("") })
			})
		})

		ui.Show(func() bool { return pendingDelete.Get() != "" }, func() {
			ui.Row().Style(
				s.Width(s.Fill),
				s.Padding(10, 12),
				s.Gap(8),
				s.Align(s.Center),
				s.Radius(10),
				s.Background(dangerSoftBg),
				s.BorderWidth(1),
				s.BorderColor(dangerSoftBorder),
			).Children(func() {
				ui.Icon(icoAlertTriangle).Style(s.Width(15), s.Height(15), s.TextColor(s.Palette.Danger), s.NoShrink(true))
				ui.Text(func() string {
					tag := pendingDelete.Get()
					return fmt.Sprintf(`确定删除本地版本 %s（runtime\%s）？`, tag, tag)
				}).Style(s.FontSize(12), s.Grow(1), s.MinWidth(0))
				ui.Button("确认删除").Style(smallBtnStyle, dangerButtonStyle).OnClick(func() {
					confirmDeleteTag(pendingDelete.Peek())
				})
				ui.Button("取消删除").Style(smallBtnStyle).OnClick(func() { pendingDelete.Set("") })
			})
		})

		// Action footer
		ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Align(s.Center)).Children(func() {
			ui.PrimaryButton("下载并安装").
				Disabled(func() bool {
					r := currentRow.Get()
					return busy.Get() || r == nil || r.IsInstalled || r.Release == nil || r.Release.DownloadUrl == ""
				}).
				OnClick(startDownload)

			ui.Button("切换为此版本").
				Disabled(func() bool {
					r := currentRow.Get()
					return busy.Get() || r == nil || !r.IsInstalled || r.IsActive
				}).
				OnClick(func() {
					if r := currentRow.Peek(); r != nil {
						activateTag(r.Tag)
					}
				})

			ui.Button("删除此版本").
				Disabled(func() bool {
					r := currentRow.Get()
					return busy.Get() || r == nil || !r.IsInstalled || r.IsActive
				}).
				OnClick(func() {
					if r := currentRow.Peek(); r != nil {
						pendingDelete.Set(r.Tag)
					}
				})

			ui.Button("").
				Label("Release Notes").
				Disabled(func() bool {
					r := currentRow.Get()
					return r == nil || r.Release == nil || r.Release.HtmlUrl == ""
				}).
				OnClick(func() {
					if r := currentRow.Peek(); r != nil && r.Release != nil {
						a.OpenExternalURL(r.Release.HtmlUrl)
					}
				}).
				Children(func() {
					ui.Text("Release Notes").Style(s.NoWrap(true))
					ui.Icon(icoExternalLink).Style(s.Width(12), s.Height(12))
				})

			ui.Spacer()

			ui.Button(func() string {
				if busy.Get() {
					return "取消"
				}
				return "关闭"
			}).OnClick(func() { a.showRuntime.Set(false) })
		})
	})
}

func (a *App) renderWirelessDialog() {
	ui.Dialog(a.showWireless, func(panel ui.Element) {
		panel.Label("无线连接与配对")
		panel.Style(
			dialogPanelMotionStyle,
			s.Width(490),
			s.MaxWidth(s.Percent(92)),
			s.MaxHeight(s.Percent(92)),
		)

		c := ui.Current()
		var closed atomic.Bool
		var activeCancel context.CancelFunc
		ui.OnCleanup(func() {
			closed.Store(true)
			if activeCancel != nil {
				activeCancel()
			}
		})

		a.mu.Lock()
		disableActions := a.disableDeviceActions
		initMDNS := append([]scrcpy.MDNSService(nil), a.lastDevice.MDNSServices...)
		a.mu.Unlock()

		initBusy := !disableActions
		initStatus := ""
		if initBusy {
			initStatus = "正在扫描局域网无线调试服务..."
		}

		busy := ui.NewSignal(initBusy)
		statusText := ui.NewSignal(initStatus)
		errText := ui.NewSignal("")
		mdnsList := ui.NewSignalFunc(initMDNS, nil)
		connectAddr := ui.NewSignal("")
		pairAddr := ui.NewSignal("")
		pairCode := ui.NewSignal("")

		hasUSB := func() bool {
			for _, d := range a.device.Get().Devices {
				if !d.IsWireless {
					return true
				}
			}
			return false
		}

		beginScan := func() {
			if activeCancel != nil {
				activeCancel()
			}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			activeCancel = cancel

			go func() {
				defer cancel()
				services := scrcpy.QueryMDNSServices(ctx, a.paths)
				if closed.Load() {
					return
				}
				c.Post(func() {
					if closed.Load() {
						return
					}
					busy.Set(false)
					mdnsList.Set(services)
					if len(services) > 0 {
						statusText.Set(fmt.Sprintf("发现 %d 个局域网无线调试服务。", len(services)))
					} else {
						statusText.Set("未发现局域网无线调试服务。")
					}
				})
			}()
		}

		triggerScan := func() {
			if busy.Peek() {
				return
			}
			errText.Set("")
			if disableActions {
				statusText.Set("当前测试模式已跳过真实设备扫描。")
				return
			}
			busy.Set(true)
			statusText.Set("正在扫描局域网无线调试服务...")
			beginScan()
		}

		runConnect := func(rawAddr string) {
			if busy.Peek() {
				return
			}
			errText.Set("")
			norm, normErr := scrcpy.NormalizeWirelessAddr(rawAddr, "5555")
			if normErr != nil {
				errText.Set(normErr.Error())
				return
			}
			if disableActions {
				statusText.Set("已连接无线设备：" + norm)
				return
			}
			if activeCancel != nil {
				activeCancel()
			}
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			activeCancel = cancel
			busy.Set(true)
			statusText.Set("正在连接 " + norm + "...")

			go func() {
				defer cancel()
				addr, err := scrcpy.ConnectWireless(ctx, a.paths, norm)
				if closed.Load() {
					return
				}
				c.Post(func() {
					if closed.Load() {
						return
					}
					busy.Set(false)
					if err != nil {
						if ctx.Err() == nil {
							errText.Set(err.Error())
						}
						return
					}
					statusText.Set("已连接：" + addr)
					a.setFooter("success", "已连接无线设备："+addr)
					a.RefreshDeviceAsync(true)
				})
			}()
		}

		runPair := func() {
			if busy.Peek() {
				return
			}
			errText.Set("")
			rawAddr := pairAddr.Peek()
			rawCode := pairCode.Peek()
			norm, normErr := scrcpy.NormalizeWirelessAddr(rawAddr, "")
			if normErr != nil {
				errText.Set(normErr.Error())
				return
			}
			if !scrcpy.IsValidPairingCode(rawCode) {
				errText.Set("请输入 4–8 位数字配对码。")
				return
			}
			if disableActions {
				statusText.Set("已提交配对：" + norm)
				return
			}
			if activeCancel != nil {
				activeCancel()
			}
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			activeCancel = cancel
			busy.Set(true)
			statusText.Set("正在配对 " + norm + "...")

			go func() {
				defer cancel()
				connectedAddr, msg, err := scrcpy.PairWireless(ctx, a.paths, norm, rawCode)
				services := scrcpy.QueryMDNSServices(ctx, a.paths)
				if closed.Load() {
					return
				}
				c.Post(func() {
					if closed.Load() {
						return
					}
					busy.Set(false)
					if len(services) > 0 {
						mdnsList.Set(services)
					}
					if err != nil {
						if ctx.Err() == nil {
							errText.Set(err.Error())
						}
						return
					}
					pairCode.Set("")
					statusText.Set(msg)
					if connectedAddr != "" {
						a.setFooter("success", msg)
						a.RefreshDeviceAsync(true)
					} else {
						a.setFooter("info", msg)
					}
				})
			}()
		}

		runTCPIP := func() {
			if busy.Peek() {
				return
			}
			errText.Set("")
			if disableActions {
				statusText.Set("已开启无线调试 (5555)")
				return
			}
			var usbSerial string
			for _, d := range a.device.Peek().Devices {
				if !d.IsWireless {
					usbSerial = d.Serial
					break
				}
			}
			if activeCancel != nil {
				activeCancel()
			}
			ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
			activeCancel = cancel
			busy.Set(true)
			statusText.Set("正在通过 USB 开启 5555 无线调试...")

			go func() {
				defer cancel()
				addr, err := scrcpy.EnableTCPIP(ctx, a.paths, usbSerial)
				if closed.Load() {
					return
				}
				c.Post(func() {
					if closed.Load() {
						return
					}
					busy.Set(false)
					if err != nil {
						if ctx.Err() == nil {
							errText.Set(err.Error())
						}
						return
					}
					connectAddr.Set(addr)
					statusText.Set("已开启并连接：" + addr + "（可拔掉 USB 线）")
					a.setFooter("success", "已连接无线设备："+addr)
					a.RefreshDeviceAsync(true)
				})
			}()
		}

		if !disableActions {
			beginScan()
		}

		dialogHeader(icoWifi, "无线连接与配对", "关闭无线连接窗口", func() {
			a.showWireless.Set(false)
		})

		ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
				// 1. mDNS discovery & USB tcpip
				ui.Column().Style(sectionBoxStyle).Children(func() {
					ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6)).Children(func() {
						ui.Text("局域网发现 (mDNS)").Style(s.FontSize(12.5), s.FontWeight(s.Semibold), s.Grow(1))
						ui.Button("").
							Label("扫描无线设备").
							Style(smallBtnStyle).
							Disabled(busy).
							OnClick(triggerScan).
							Children(func() {
								ui.Show(busy, func() {
									ui.Spinner().Style(s.Width(12), s.Height(12))
								}, func() {
									ui.Icon(icoRefresh).Style(s.Width(12), s.Height(12))
								})
								ui.Text("扫描无线设备").Style(s.NoWrap(true))
							})
						ui.Button("USB 转无线 (5555)").Style(smallBtnStyle).Disabled(func() bool {
							return busy.Get() || !hasUSB()
						}).OnClick(runTCPIP)
					})
					ui.Show(func() bool { return len(mdnsList.Get()) == 0 }, func() {
						ui.Text("未发现局域网无线调试服务，请在手机开启「无线调试」后点击扫描。").Style(mutedLabelStyle, s.Width(s.Fill))
					}, func() {
						ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
							ui.For(mdnsList, func(svc scrcpy.MDNSService) string { return svc.Address }, func(svc scrcpy.MDNSService) {
								service := svc
								addr := service.Address
								isSvcConnected := func() bool {
									return scrcpy.IsMDNSServiceConnected(a.device.Get().Devices, service)
								}
								ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8), s.Padding(6, 8), s.Radius(8), s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border)).Children(func() {
									ui.Icon(icoWifi).Style(s.Width(14), s.Height(14), s.TextColor(accentSoftText), s.NoShrink(true))
									ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1)).Children(func() {
										ui.Text(addr).Style(s.FontSize(12.5), s.FontWeight(s.Medium), s.SingleLine(true))
										ui.Text(service.Name).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
									})
									ui.PrimaryButton(func() string {
										if isSvcConnected() {
											return "已连接"
										}
										return "连接"
									}).Style(smallBtnStyle).Disabled(func() bool {
										return busy.Get() || isSvcConnected()
									}).OnClick(func() {
										runConnect(addr)
									})
								})
							})
						})
					})
				})

				// 2. Manual connect
				ui.Column().Style(sectionBoxStyle).Children(func() {
					ui.Text("手动连接 (adb connect)").Style(s.FontSize(12.5), s.FontWeight(s.Semibold))
					ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
						ui.TextInput(connectAddr).
							Keyboard(ui.KeyboardASCII).
							Placeholder("192.168.1.50:5555 或 IP:动态端口").
							OnSubmit(func() { runConnect(connectAddr.Peek()) }).
							Label("无线连接地址").
							Style(s.Grow(1), s.MinWidth(0))
						ui.Button("连接").Disabled(busy).OnClick(func() {
							runConnect(connectAddr.Peek())
						})
					})
				})

				// 3. Wireless pairing
				ui.Column().Style(sectionBoxStyle).Children(func() {
					ui.Text("无线配对 (Android 11+ 使用配对码)").Style(s.FontSize(12.5), s.FontWeight(s.Semibold))
					ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
						ui.TextInput(pairAddr).
							Keyboard(ui.KeyboardASCII).
							Placeholder("IP:配对端口").
							Label("配对地址").
							Style(s.Grow(1.3), s.MinWidth(0))
						ui.TextInput(pairCode).
							Keyboard(ui.KeyboardNumber).
							Placeholder("6位配对码").
							OnSubmit(runPair).
							Label("配对码").
							Style(s.Grow(0.9), s.MinWidth(0))
						ui.PrimaryButton("配对并连接").Disabled(busy).OnClick(runPair)
					})
				})

				// 4. Tip
				ui.Row().Style(
					s.Width(s.Fill),
					s.Padding(10, 12),
					s.Gap(8),
					s.Align(s.Center),
					s.Radius(10),
					s.Background(accentSoftBg),
					s.BorderWidth(1),
					s.BorderColor(accentSoftBorder),
				).Children(func() {
					ui.Icon(icoInfo).Style(s.Width(15), s.Height(15), s.TextColor(accentSoftText), s.NoShrink(true))
					ui.Text("手机重启或切换 Wi-Fi 时系统会自动关闭无线调试。建议开启「休眠保持 WLAN」并将「无线调试」加入下拉快捷开关。").
						Style(s.Grow(1), s.MinWidth(0), s.FontSize(12), s.TextColor(accentSoftText))
				})
			})
		})

		ui.Show(func() bool { return errText.Get() != "" || statusText.Get() != "" }, func() {
			ui.Text(func() string {
				if e := errText.Get(); e != "" {
					return e
				}
				return statusText.Get()
			}).Style(
				s.Width(s.Fill),
				s.SingleLine(true),
				s.FontSize(12),
				s.TextColor(func() s.Color {
					if errText.Get() != "" {
						return s.Palette.Danger
					}
					return s.Palette.TextMuted
				}),
			)
		})

		ui.Row().Style(s.Width(s.Fill), s.Justify(s.End)).Children(func() {
			ui.Button("关闭").OnClick(func() { a.showWireless.Set(false) })
		})
	})
}
