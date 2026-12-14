package app

import (
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/0xjax/scrcpy-gui/internal/scrcpy"
)

// View renders the main Native UI launcher window once; signals drive subsequent updates.
func (a *App) View() {
	c := ui.Current()
	a.mu.Lock()
	a.uiCtx = c
	a.mu.Unlock()

	c.SetThemes(appLightTheme, appDarkTheme)

	ui.Column().Style(
		s.Width(s.Fill),
		s.Height(s.Fill),
		s.Background(s.Palette.Background),
	).Children(func() {
		a.renderHeader()
		a.renderBody()
		a.renderFooter()
	})

	a.renderAddDialog()
	a.renderEditDialog()
	a.renderSettingsDialog()
	a.renderRuntimeDialog()
	a.renderWirelessDialog()
}

func (a *App) renderHeader() {
	ui.Row().Style(headerBarStyle).Children(func() {
		ui.ButtonBase().
			Label("设备连接与快捷控制").
			Style(statusPillStyle).
			Tooltip("点击管理设备连接、切换多设备与快捷控制").
			Disabled(a.refreshingDevice).
			Menu(a.buildDeviceMenu).
			Children(func() {
				ui.Box().Style(
					s.Width(8),
					s.Height(8),
					s.Shrink(0),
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
				ui.Text(func() string {
					t := a.device.Get().Text
					if t == "" {
						return "正在检测设备..."
					}
					return t
				}).Style(s.FontSize(12), s.SingleLine(true), s.MinWidth(0))
				ui.Text("▾").Style(s.FontSize(10), s.Shrink(0), s.TextColor(s.Palette.TextMuted))
			})

		ui.Spacer()

		ui.Row().Style(s.Gap(2), s.Align(s.Center)).Children(func() {
			ui.Button("镜像主屏").
				Tooltip("镜像手机当前屏幕；右键查看更多快捷操作").
				ContextMenu(a.buildMirrorMenu).
				OnClick(func() { a.LaunchMainDisplay() })
			ui.Button("▾").
				Label("主屏与通知快捷操作").
				Tooltip("息屏镜像、查看通知与快捷设置").
				Style(smallBtnStyle).
				Menu(a.buildMirrorMenu)
		})

		ui.Button("设置").
			OnClick(func() { a.showSettings.Set(true) })

		ui.PrimaryButton("+ 添加").
			OnClick(func() { a.showAdd.Set(true) })
	})
}

func (a *App) buildDeviceMenu(m *ui.Menu) {
	dev := a.device.Peek()
	dnd := a.dndEnabled.Peek()
	connected := dev.State == scrcpy.StateConnected

	if len(dev.Devices) > 1 {
		for _, d := range dev.Devices {
			serial := d.Serial
			m.Item(d.Label).Radio(serial == dev.SelectedSerial).OnClick(func() {
				a.SelectDevice(serial)
			})
		}
		m.Separator()
	}

	if !connected && len(dev.MDNSServices) > 0 {
		for _, svc := range dev.MDNSServices {
			addr := svc.Address
			m.Item("重连 " + addr).OnClick(func() {
				a.ConnectWirelessAsync(addr)
			})
		}
	}

	m.Item("刷新设备 / 扫描无线").OnClick(func() {
		a.RefreshDeviceAsync(true)
	})
	m.Item("无线连接与配对...").OnClick(func() {
		a.showWireless.Set(true)
	})
	m.Separator()
	m.Item("查看通知（主屏展开）").Trailing("Alt+N").Disabled(!connected).OnClick(func() {
		a.LaunchNotifications()
	})
	m.Item("快捷设置（主屏展开）").Disabled(!connected).OnClick(func() {
		a.LaunchQuickSettings()
	})
	m.Separator()
	m.Item("勿扰模式").Checked(dnd).Disabled(!connected).OnClick(func() {
		a.ToggleDNDAsync()
	})
	m.Submenu("音量与媒体", func(sm *ui.Menu) {
		sm.Item("音量 +").Trailing("Alt+↑").Disabled(!connected).OnClick(func() {
			a.AdjustVolumeAsync(1)
		})
		sm.Item("音量 -").Trailing("Alt+↓").Disabled(!connected).OnClick(func() {
			a.AdjustVolumeAsync(-1)
		})
		sm.Item("静音 / 取消静音").Disabled(!connected).OnClick(func() {
			a.ToggleMuteAsync()
		})
		sm.Item("播放 / 暂停").Disabled(!connected).OnClick(func() {
			a.MediaPlayPauseAsync()
		})
	})
	m.Item("立即锁屏休眠").Disabled(!connected).OnClick(func() {
		a.SleepDeviceAsync()
	})
	m.Separator()
	m.Item("窗口快捷键：Alt+O 息屏 · Alt+Shift+O 亮屏").Disabled(true)
}

func (a *App) buildMirrorMenu(m *ui.Menu) {
	m.Item("镜像主屏").OnClick(func() {
		a.LaunchMainDisplay()
	})
	m.Item("息屏镜像主屏 (-S)").Trailing("Alt+O").OnClick(func() {
		a.LaunchMainDisplayWithOptions(true)
	})
	m.Separator()
	m.Item("查看通知（主屏展开）").Trailing("Alt+N").OnClick(func() {
		a.LaunchNotifications()
	})
	m.Item("快捷设置（主屏展开）").OnClick(func() {
		a.LaunchQuickSettings()
	})
}

func (a *App) renderBody() {
	isEmpty := func() bool { return len(a.cards.Get()) == 0 }

	ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0)).Children(func() {
		ui.Show(isEmpty, func() {
			ui.Column().Style(
				s.Width(s.Fill),
				s.Height(s.Fill),
				s.Align(s.Center),
				s.Justify(s.Center),
				s.Gap(8),
				s.Padding(24),
			).Children(func() {
				ui.Text("还没有添加任何应用").Style(s.FontSize(15), s.FontWeight(s.Semibold))
				ui.Text("从已连接的手机读取应用列表，一键添加独立虚拟屏启动卡片").Style(mutedLabelStyle)
				ui.PrimaryButton("从手机添加应用").
					Style(s.Margin(6, 0, 0, 0)).
					OnClick(func() { a.showAdd.Set(true) })
			})
		}, func() {
			ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill), s.Padding(14)).Children(func() {
				ui.Row().Style(cardGridStyle).Children(func() {
					ui.For(a.cards, func(card AppCard) string { return card.Key }, a.renderCard)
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
					s.Top(6),
					s.Left(7),
					s.Gap(3),
				).Children(func() {
					if card.Entry.NoAudio {
						ui.Text("静").Style(pillBaseStyle, s.Background(muteBg), s.TextColor(muteText))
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
					ui.Text("···").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
				})

			if card.Bitmap != nil {
				ui.Box().Style(cardIconBoxStyle).Children(func() {
					ui.Image(card.Bitmap).Fit(ui.Cover).Style(s.Width(s.Fill), s.Height(s.Fill))
				})
			} else {
				fontSz := float32(16)
				if len([]rune(card.BadgeText)) == 1 {
					fontSz = 19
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
		})
}

func (a *App) buildCardMenu(m *ui.Menu, card AppCard) {
	total := len(a.cards.Peek())
	idx := card.Index

	m.Item("启动").OnClick(func() {
		a.LaunchApp(idx, false)
	})
	m.Item("静音启动 (无音频)").OnClick(func() {
		a.LaunchApp(idx, true)
	})
	m.Item("息屏启动 (-S)").OnClick(func() {
		a.LaunchAppWithOptions(idx, false, true)
	})
	m.Separator()
	m.Item("编辑名称与参数...").OnClick(func() {
		copyCard := card
		a.editingCard.Set(&copyCard)
	})
	m.Item("从手机获取图标").OnClick(func() {
		a.FetchAppIconAsync(idx)
	})
	m.Item("更换本地图标...").OnClick(func() {
		a.PickAppIconAsync(idx)
	})
	m.Item("恢复默认徽章").Disabled(!card.HasIcon).OnClick(func() {
		a.ResetAppIcon(idx)
	})
	m.Item("前移").Disabled(idx <= 0).OnClick(func() {
		_ = a.MoveApp(idx, -1)
	})
	m.Item("后移").Disabled(idx >= total-1).OnClick(func() {
		_ = a.MoveApp(idx, 1)
	})
	m.Separator()
	m.Item("删除").Danger().OnClick(func() {
		_ = a.DeleteApp(idx)
	})
}

func (a *App) renderFooter() {
	ui.Row().Style(footerBarStyle).Children(func() {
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

		ui.Button(func() string {
			v := a.activeVersion.Get()
			if v == "" {
				return "安装 scrcpy"
			}
			return fmt.Sprintf("scrcpy %s", v)
		}).
			Style(smallBtnStyle).
			Tooltip("管理上游 scrcpy 版本（下载 / 切换 / 回滚）").
			OnClick(func() { a.showRuntime.Set(true) })

		ui.Button("打开目录").
			Style(smallBtnStyle).
			OnClick(func() { a.OpenRootDir() })
	})
}
