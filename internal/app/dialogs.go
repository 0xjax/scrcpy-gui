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
)

func (a *App) renderAddDialog() {
	ui.Dialog(a.showAdd, func(panel ui.Element) {
		panel.Label("添加手机应用")
		panel.Style(
			s.Width(480),
			s.MaxWidth(s.Percent(92)),
			s.MaxHeight(s.Percent(92)),
			s.Padding(16),
			s.Gap(10),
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
				items, err := scrcpy.FetchInstalledApps(ctx, a.paths)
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

		// Header
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
			ui.Text("添加手机应用").Style(titleStyle)
			ui.Spacer()
			ui.Button("×").Label("关闭添加窗口").Style(smallBtnStyle).OnClick(func() {
				a.showAdd.Set(false)
			})
		})

		// Search bar
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.SearchField(keyword).
				Placeholder("输入应用名或包名搜索...").
				Label("搜索应用").
				AutoFocus().
				Style(s.Grow(1), s.MinWidth(0))
			ui.Button(func() string {
				if loading.Get() {
					return "读取中..."
				}
				return "重新刷新"
			}).Disabled(loading).OnClick(loadApps)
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
			ui.Checkbox(userOnly, "仅显示用户应用")
		})

		// Virtualized app list
		ui.Column().Style(listBoxStyle, s.Height(188)).Children(func() {
			ui.List(filtered, func(it scrcpy.DeviceAppItem) string { return it.Package }, func(it scrcpy.DeviceAppItem, _ ui.ListRow) {
				added := existingSet[strings.ToLower(it.Package)]
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Padding(5, 8), s.Gap(8)).Children(func() {
					ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1)).Children(func() {
						ui.Text(it.Name).Style(s.FontSize(12.5), s.FontWeight(s.Medium), s.SingleLine(true))
						ui.Text(it.Package).Style(s.FontSize(11), s.Opacity(0.72), s.SingleLine(true))
					})
					if it.IsSystem {
						ui.Text("系统").Style(pillBaseStyle, s.Background(sysBg), s.TextColor(sysTxt))
					}
					if added {
						ui.Text("已添加").Style(pillBaseStyle, s.Background(activeBg), s.TextColor(activeTxt))
					}
				})
			}).
				RowHeight(44).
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
			s.Width(430),
			s.MaxWidth(s.Percent(92)),
			s.MaxHeight(s.Percent(92)),
			s.Padding(16),
			s.Gap(10),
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

		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
			ui.Text("编辑应用 - "+titleName).Style(titleStyle, s.Grow(1), s.SingleLine(true))
			ui.Button("×").Label("关闭编辑窗口").Style(smallBtnStyle).OnClick(func() {
				a.editingCard.Set(nil)
			})
		})

		ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
			ui.Text("显示名称").Style(mutedLabelStyle)
			ui.TextInput(nameSig).OnSubmit(save).Label("显示名称").AutoFocus().Style(s.Width(s.Fill))
		})

		ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
			ui.Text("应用包名").Style(mutedLabelStyle)
			ui.TextInput(pkgSig).OnSubmit(save).Label("应用包名").Style(s.Width(s.Fill))
		})

		ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
				ui.Text("初始窗口尺寸 / DPI（留空或选默认即跟随全局）").Style(mutedLabelStyle, s.Grow(1))
				ui.Button("恢复默认").Style(smallBtnStyle).OnClick(func() {
					dispSig.Set("跟随全局默认")
				})
			})
			ui.Autocomplete(dispSig, editDisplayPresets, ui.AutocompleteOptions{OpenOnClick: true}).
				Label("初始窗口尺寸").
				Style(s.Width(s.Fill))
		})

		ui.Checkbox(noAudioSig, "静音启动 (--no-audio，多开不抢声音)")

		ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
			ui.Text("附加 scrcpy 参数（可选，如 --max-fps=60）").Style(mutedLabelStyle)
			ui.TextInput(extraSig).OnSubmit(save).Label("附加参数").Style(s.Width(s.Fill))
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

func (a *App) renderSettingsDialog() {
	ui.Dialog(a.showSettings, func(panel ui.Element) {
		panel.Label("全局默认设置")
		panel.Style(
			s.Width(430),
			s.MaxWidth(s.Percent(92)),
			s.MaxHeight(s.Percent(92)),
			s.Padding(16),
			s.Gap(10),
		)

		a.mu.Lock()
		d := a.cfg.Defaults
		a.mu.Unlock()

		themeSig := ui.NewSignal(d.Theme)
		dispSig := ui.NewSignal(d.Display)
		bitrateSig := ui.NewSignal(d.Bitrate)
		flexSig := ui.NewSignal(d.FlexDisplay)
		awakeSig := ui.NewSignal(d.StayAwake)
		noDecorSig := ui.NewSignal(d.NoSystemDecorations)
		traySig := ui.NewSignal(d.CloseToTray)
		afterSig := ui.NewSignal(d.AfterLaunch)
		errText := ui.NewSignal("")

		save := func() {
			next := config.DefaultsConfig{
				Theme:               themeSig.Peek(),
				Display:             strings.TrimSpace(dispSig.Peek()),
				Bitrate:             strings.TrimSpace(bitrateSig.Peek()),
				FlexDisplay:         flexSig.Peek(),
				StayAwake:           awakeSig.Peek(),
				NoSystemDecorations: noDecorSig.Peek(),
				CloseToTray:         traySig.Peek(),
				AfterLaunch:         afterSig.Peek(),
			}
			if err := a.SaveSettings(next); err != nil {
				errText.Set(err.Error())
				return
			}
			a.showSettings.Set(false)
		}

		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
			ui.Text("全局默认设置").Style(titleStyle)
			ui.Spacer()
			ui.Button("×").Label("关闭设置窗口").Style(smallBtnStyle).OnClick(func() {
				a.showSettings.Set(false)
			})
		})

		ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
					ui.Text("主题外观").Style(mutedLabelStyle)
					ui.SelectNamed(themeSig, []string{"system", "light", "dark"}, func(v string) string {
						switch v {
						case "light":
							return "浅色"
						case "dark":
							return "深色"
						default:
							return "跟随系统"
						}
					}).Label("主题外观").Style(s.Width(s.Fill))
				})

				ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Start)).Children(func() {
					ui.Column().Style(s.Grow(1.2), s.MinWidth(0), s.Gap(4)).Children(func() {
						ui.Text("默认分辨率 / DPI").Style(mutedLabelStyle)
						ui.Autocomplete(dispSig, defaultDisplayPresets, ui.AutocompleteOptions{OpenOnClick: true}).
							Label("默认分辨率").
							Style(s.Width(s.Fill))
					})
					ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(4)).Children(func() {
						ui.Text("默认视频码率（如 16M、8M）").Style(mutedLabelStyle)
						ui.TextInput(bitrateSig).Label("默认码率").Style(s.Width(s.Fill))
					})
				})

				ui.Checkbox(flexSig, "随窗口实时缩放 (-x)")
				ui.Checkbox(awakeSig, "保持设备常亮 (--stay-awake)")
				ui.Checkbox(noDecorSig, "禁用虚拟屏系统装饰 (--no-vd-system-decorations)")
				ui.Checkbox(traySig, "关闭窗口时最小化到系统托盘")

				ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
					ui.Text("启动应用后").Style(mutedLabelStyle)
					ui.SelectNamed(afterSig, []string{"keep", "minimize", "exit"}, func(v string) string {
						switch v {
						case "minimize":
							return "最小化到托盘 / 任务栏"
						case "exit":
							return "立即关闭退出启动器"
						default:
							return "保持窗口打开"
						}
					}).Label("启动应用后").Style(s.Width(s.Fill))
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
			})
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
			s.Width(540),
			s.MaxWidth(s.Percent(94)),
			s.MaxHeight(s.Percent(92)),
			s.Padding(16),
			s.Gap(10),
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
		progressPct := ui.NewSignal(-1.0) // < 0 means hidden unless downloading indeterminate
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

		// Start upstream query with initial busy/selected signals already set cleanly.
		startFetchUpstream()

		// Header
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
			ui.Text("上游 scrcpy 版本管理 (win64)").Style(titleStyle)
			ui.Spacer()
			ui.Button("×").Label("关闭版本管理窗口").Style(smallBtnStyle).OnClick(func() {
				a.showRuntime.Set(false)
			})
		})

		// Top bar
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Text(func() string {
				v := a.activeVersion.Get()
				if v == "" {
					return "当前启用：未安装"
				}
				return "当前启用：" + v
			}).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.Grow(1))
			ui.Button("打开 runtime 目录").Style(smallBtnStyle).OnClick(a.OpenRuntimeDir)
			ui.Button("检查上游版本").Style(smallBtnStyle).Disabled(busy).OnClick(fetchUpstream)
		})

		// Version list
		ui.Column().Style(listBoxStyle, s.Height(210)).Children(func() {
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
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Padding(6, 8), s.Gap(8)).Children(func() {
					ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
						ui.Text("scrcpy "+r.Tag).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.SingleLine(true))
						ui.Text(sub).Style(s.FontSize(11), s.Opacity(0.72), s.SingleLine(true))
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
				RowHeight(48).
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
			ui.Row().Style(sectionBoxStyle, s.Align(s.Center)).Children(func() {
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
			ui.Row().Style(sectionBoxStyle, s.Align(s.Center)).Children(func() {
				ui.Text(func() string {
					tag := pendingDelete.Get()
					return fmt.Sprintf(`确定删除本地版本 %s（runtime\%s）？`, tag, tag)
				}).Style(s.FontSize(12), s.Grow(1), s.MinWidth(0))
				ui.PrimaryButton("确认删除").Style(smallBtnStyle).OnClick(func() {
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

			ui.Button("Release Notes").
				Disabled(func() bool {
					r := currentRow.Get()
					return r == nil || r.Release == nil || r.Release.HtmlUrl == ""
				}).
				OnClick(func() {
					if r := currentRow.Peek(); r != nil && r.Release != nil {
						a.OpenExternalURL(r.Release.HtmlUrl)
					}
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
