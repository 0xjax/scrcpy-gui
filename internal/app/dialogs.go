package app

import (
	"context"
	"fmt"
	"maps"
	"math"
	"slices"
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
	label   string
	value   string
	tooltip string
}

type displayRatioPreset struct {
	label   string
	baseW   int
	baseH   int
	tooltip string
}

type dpiPreset struct {
	dpi     int
	label   string
	tooltip string
}

type windowScalePreset struct {
	frac    float64
	label   string
	tooltip string
}

type inputModePreset struct {
	keyboardMode     string
	displayIMEPolicy string
	hint             string
}

type displayEditorOptions struct {
	title          string
	label          string
	allowFollow    bool
	modeIdx        *ui.Signal[int]
	fallbackSpec   string
	flexEnabled    func() bool
	portraitLocked func() bool
}

var (
	displayRatioPresets = []displayRatioPreset{
		{label: "5:9 手机", baseW: 600, baseH: 1080, tooltip: "5:9 手机竖屏"},
		{label: "2:3 宽竖", baseW: 720, baseH: 1080, tooltip: "2:3 宽竖（推荐 · 兼顾桌面阅读与手机兼容）"},
		{label: "4:5 平板", baseW: 960, baseH: 1200, tooltip: "4:5 平板竖屏"},
		{label: "1:1 方形", baseW: 1080, baseH: 1080, tooltip: "1:1 方形"},
		{label: "4:3 横屏", baseW: 1280, baseH: 960, tooltip: "4:3 横屏"},
		{label: "16:9 宽屏", baseW: 1920, baseH: 1080, tooltip: "16:9 宽屏"},
	}
	windowScalePresets = []windowScalePreset{
		{frac: 0.65, label: "65%", tooltip: "占桌面安全区 65%"},
		{frac: 0.80, label: "80%", tooltip: "占桌面安全区 80%"},
		{frac: 0.90, label: "90% 推荐", tooltip: "占桌面安全区 90%（默认推荐，留出完整边框与错位堆叠空间）"},
		{frac: 1.00, label: "100%", tooltip: "贴合桌面安全区满高"},
	}
	dpiPresets = []dpiPreset{
		{dpi: 160, label: "100%", tooltip: "100% 缩放（160 DPI · 最小界面，内容最多）"},
		{dpi: 200, label: "125%", tooltip: "125% 缩放（200 DPI · 紧凑推荐）"},
		{dpi: 240, label: "150%", tooltip: "150% 缩放（240 DPI · 标准均衡）"},
		{dpi: 280, label: "175%", tooltip: "175% 缩放（280 DPI · 舒适放大）"},
		{dpi: 320, label: "200%", tooltip: "200% 缩放（320 DPI · 偏大清晰）"},
	}
	bitrateChips = []presetChip{
		{label: "8M (省流量)", value: "8M"},
		{label: "12M (均衡)", value: "12M"},
		{label: "16M (高清)", value: "16M"},
		{label: "24M (极清)", value: "24M"},
	}
	themeValues       = []string{"system", "light", "dark"}
	titleBarValues    = []string{"auto", "dark", "light", "system"}
	afterValues       = []string{"keep", "minimize", "tray", "exit"}
	floatingBarValues = []string{floatingBarModeTitlebar, floatingBarModeFloating, floatingBarModeOff}
	inputModePresets  = []inputModePreset{
		{
			keyboardMode:     "uhid",
			displayIMEPolicy: "local",
			hint:             "电脑键盘直接输入，候选栏显示在窗口内；未适配物理键盘的输入法自动回退窗口软键盘（电脑需英文态，首次 Alt+K 设布局）",
		},
		{
			keyboardMode:     "sdk",
			displayIMEPolicy: "local",
			hint:             "仅注入基础按键（英文/数字/方向键），中文用窗口内软键盘或 Alt+V 粘贴；适合物理键盘不可用或不想切电脑输入法时使用",
		},
		{
			keyboardMode:     "sdk",
			displayIMEPolicy: "fallback",
			hint:             "备用方案：投屏窗口不弹键盘，切回手机主屏输入（需手机亮屏且未锁屏）",
		},
	}
	stopOnCloseValues = []string{"", "always", "never"}
	globalHotkeyChips = []presetChip{
		{label: "关闭", value: "", tooltip: "关闭系统级全局热键"},
		{label: "Alt+Shift+S", value: "Alt+Shift+S", tooltip: "任意桌面按下 Alt+Shift+S 呼出快捷打开应用"},
		{label: "Ctrl+Shift+Space", value: "Ctrl+Shift+Space", tooltip: "任意桌面按下 Ctrl+Shift+Space 呼出快捷打开应用"},
	}
)

func dialogHeader(icon *ui.SVG, title, closeLabel string, onClose func()) {
	renderDialogHeader(icon, title, "", closeLabel, onClose, nil)
}

func settingToggleRow(sig *ui.Signal[bool], title, desc string) {
	renderSwitchRow(sig, title, desc, nil)
}

func settingToggleRowDisabled(sig *ui.Signal[bool], title, desc string, disabled func() bool) {
	renderSwitchRow(sig, title, desc, disabled)
}

func quickChipBtn(label, tooltip string, active func() bool, disabled func() bool, onClick func()) {
	quickChipButton(label, label, tooltip, tooltip != "", active, nil, disabled, onClick)
}

func quickChipBtnLabeled(text, a11yLabel, tooltip string, active func() bool, disabled func() bool, onClick func()) {
	quickChipButton(text, a11yLabel, tooltip, tooltip != "", active, nil, disabled, onClick)
}

func quickChipButton[T ui.StringValue](text, a11yLabel string, tooltip T, hasTooltip bool, active, warnActive, disabled func() bool, onClick func()) {
	btn := ui.ButtonBase().
		Label(a11yLabel).
		OnClick(onClick)
	if active != nil {
		btn.Style(s.Dynamic(func() s.Attr {
			if active() {
				if warnActive != nil && warnActive() {
					return presetChipWarnActiveStyle
				}
				return presetChipActiveStyle
			}
			return presetChipStyle
		}))
	} else {
		btn.Style(presetChipStyle)
	}
	if disabled != nil {
		btn.Disabled(disabled)
	}
	if hasTooltip {
		btn.Tooltip(tooltip)
	}
	btn.Children(func() {
		ui.Text(text).Style(s.FontSize(11.5), s.NoWrap(true))
	})
}

func presetChips(sig *ui.Signal[string], items []presetChip) {
	ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(5)).Children(func() {
		for _, item := range items {
			chip := item
			quickChipBtn(
				chip.label,
				chip.tooltip,
				func() bool { return strings.EqualFold(strings.TrimSpace(sig.Get()), chip.value) },
				nil,
				func() { sig.Set(chip.value) },
			)
		}
	})
}

func isFollowGlobalDisplay(raw string) bool {
	t := strings.TrimSpace(raw)
	return t == "" || t == "跟随全局默认"
}

func seedCustomDisplayFromGlobal(globalDisp string, safeW, safeH int, hasSafeBounds bool) string {
	trimmed := strings.TrimSpace(globalDisp)
	if spec, ok := scrcpy.ParseDisplaySpec(trimmed); ok && spec.Width > 0 && spec.Height > 0 {
		if !hasSafeBounds || (spec.Width <= safeW && spec.Height <= safeH) {
			return spec.Format()
		}
		dpi := spec.DPI
		if dpi <= 0 {
			dpi = scrcpy.DefaultDisplayDPI
		}
		return scrcpy.ApplyDisplayRatioInBounds("", spec.Width, spec.Height, safeW, safeH, scrcpy.DefaultWindowScale, dpi)
	}
	return scrcpy.RecommendedDefaultDisplay(safeW, safeH, hasSafeBounds)
}

func formatFollowGlobalDisplaySummary(fallbackSpec string, flexOn bool, safeW, safeH int, hasSafeBounds bool) string {
	eff := strings.TrimSpace(fallbackSpec)
	if eff == "" {
		eff = config.DefaultDisplay
	}
	summary := formatSpecMetrics(eff, flexOn, safeW, safeH, hasSafeBounds)
	if summary != "" {
		return "跟随全局 · " + eff + "（" + summary + "）"
	}
	return "跟随全局 · " + eff
}

func formatCustomDisplaySummary(raw, resetTarget string, allowFollow, flexOn bool, safeW, safeH int, hasSafeBounds bool) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		if allowFollow {
			return "留空保存将跟随全局"
		}
		return "留空保存恢复推荐 " + resetTarget
	}
	if summary := formatSpecMetrics(trimmed, flexOn, safeW, safeH, hasSafeBounds); summary != "" {
		return summary
	}
	return "格式示例：" + resetTarget + "（宽x高/DPI）"
}

func formatSpecMetrics(raw string, flexOn bool, safeW, safeH int, hasSafeBounds bool) string {
	spec, ok := scrcpy.ParseDisplaySpec(raw)
	if !ok {
		return ""
	}
	if spec.Width <= 0 || spec.Height <= 0 {
		if spec.DPI > 0 {
			return fmt.Sprintf("设备原尺寸 · %d DPI", spec.DPI)
		}
		return ""
	}
	var parts []string
	if spec.DPI > 0 {
		dpW := int(math.Round(float64(spec.Width) * 160.0 / float64(spec.DPI)))
		dpH := int(math.Round(float64(spec.Height) * 160.0 / float64(spec.DPI)))
		parts = append(parts, fmt.Sprintf("逻辑 %d×%d dp", dpW, dpH))
	} else {
		parts = append(parts, "未指定 DPI（沿用设备密度）")
	}
	if ratio := scrcpy.FormatAspectRatio(spec.Width, spec.Height); ratio != "" {
		parts = append(parts, "比例 "+ratio)
	}
	if hasSafeBounds {
		if flexOn && (spec.Width > safeW || spec.Height > safeH) {
			clamped := scrcpy.ClampDisplayToBounds(spec.Format(), safeW, safeH)
			if clamped != spec.Format() {
				parts = append(parts, "超屏将缩至 "+clamped)
			}
		} else if frac, ok := scrcpy.DisplayWindowScale(spec.Format(), safeW, safeH); ok {
			parts = append(parts, fmt.Sprintf("占桌面 %d%%", int(math.Round(frac*100))))
		}
	}
	return strings.Join(parts, " · ")
}

func displayControlRow(title string, content func()) {
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Start), s.Gap(6)).Children(func() {
		ui.Text(title).Style(mutedLabelStyle, s.FontSize(11.5), s.Width(32), s.NoShrink(true), s.Padding(3, 0, 0, 0))
		ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Wrap(true), s.Gap(5)).Children(content)
	})
}

func displayControlRowCenter(title string, content func()) {
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6)).Children(func() {
		ui.Text(title).Style(mutedLabelStyle, s.FontSize(11.5), s.Width(32), s.NoShrink(true))
		ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Align(s.Center), s.Wrap(true), s.Gap(6)).Children(content)
	})
}

func renderDisplayEditor(dispSig *ui.Signal[string], opts displayEditorOptions) {
	safeW, safeH, _, hasSafeBounds := scrcpy.TryGetSafeFlexBounds()
	resetTarget := scrcpy.RecommendedDefaultDisplay(safeW, safeH, hasSafeBounds)

	fallbackSpec := strings.TrimSpace(opts.fallbackSpec)
	if fallbackSpec == "" {
		fallbackSpec = resetTarget
	}
	fallbackDPI := scrcpy.DefaultDisplayDPI
	if fbSpec, ok := scrcpy.ParseDisplaySpec(fallbackSpec); ok && fbSpec.DPI > 0 {
		fallbackDPI = fbSpec.DPI
	}

	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(8)).Children(func() {
		ui.Text(opts.title).Style(s.FontSize(12.5), s.FontWeight(s.Semibold), s.NoShrink(true))
		if opts.allowFollow && opts.modeIdx != nil {
			renderSegmentedLabels(opts.modeIdx, "初始窗口模式", "跟随全局", "自定义").
				Style(s.Width(172), s.NoShrink(true))
		} else {
			resetTip := "恢复推荐默认（2:3 · 90% 高度 · 125% 缩放 / 200 DPI，" + resetTarget + "）"
			quickChipBtn(
				"恢复默认",
				resetTip,
				nil,
				nil,
				func() { dispSig.Set(resetTarget) },
			)
		}
	})

	isPortraitLocked := func() bool {
		return opts.portraitLocked != nil && opts.portraitLocked()
	}

	renderLandscapeWarnBanner := func() {
		ui.Row().Style(
			s.Width(s.Fill),
			s.Align(s.Center),
			s.Gap(7),
			s.Padding(7, 10),
			s.Radius(8),
			s.Background(bannerWarnBg),
			s.BorderWidth(1),
			s.BorderColor(bannerWarnBorder),
		).Children(func() {
			ui.Icon(icoAlertTriangle).Style(s.Width(13), s.Height(13), s.TextColor(bannerWarnText), s.NoShrink(true))
			ui.Text("该应用锁定竖屏，横屏启动将自动关闭实时缩放防闪烁；建议改用 2:3 宽竖").
				Style(s.FontSize(11.5), s.TextColor(bannerWarnText), s.Grow(1), s.MinWidth(0))
		})
	}

	renderControls := func() {
		displayControlRow("比例", func() {
			for _, item := range displayRatioPresets {
				r := item
				var warnFn func() bool
				if r.baseW > r.baseH && opts.portraitLocked != nil {
					warnFn = isPortraitLocked
				}
				tipFn := func() string {
					if r.baseW > r.baseH && isPortraitLocked() {
						return r.tooltip + "（该应用锁定竖屏，横屏将自动关闭实时缩放防闪烁）"
					}
					return r.tooltip
				}
				quickChipButton(
					r.label,
					r.label,
					tipFn,
					true,
					func() bool {
						return scrcpy.DisplayMatchesRatio(dispSig.Get(), r.baseW, r.baseH)
					},
					warnFn,
					nil,
					func() {
						dispSig.Set(scrcpy.ApplyDisplayRatioInBounds(dispSig.Peek(), r.baseW, r.baseH, safeW, safeH, scrcpy.DefaultWindowScale, fallbackDPI))
					},
				)
			}
		})

		displayControlRow("高度", func() {
			for _, item := range windowScalePresets {
				w := item
				quickChipBtn(
					w.label,
					w.tooltip,
					func() bool {
						return scrcpy.DisplayMatchesWindowScale(dispSig.Get(), w.frac, safeW, safeH)
					},
					nil,
					func() {
						dispSig.Set(scrcpy.SetDisplayWindowScale(dispSig.Peek(), w.frac, safeW, safeH, fallbackSpec))
					},
				)
			}
		})

		displayControlRow("缩放", func() {
			quickChipBtnLabeled(
				"−",
				"DPI -20",
				"缩小界面（DPI -20，同屏内容更多）",
				nil,
				nil,
				func() { dispSig.Set(scrcpy.StepDisplayDPI(dispSig.Peek(), -20, fallbackSpec)) },
			)
			for _, item := range dpiPresets {
				d := item
				quickChipBtn(
					d.label,
					d.tooltip,
					func() bool {
						spec, ok := scrcpy.ParseDisplaySpec(dispSig.Get())
						return ok && spec.DPI == d.dpi
					},
					nil,
					func() { dispSig.Set(scrcpy.SetDisplayDPI(dispSig.Peek(), d.dpi, fallbackSpec)) },
				)
			}
			quickChipBtnLabeled(
				"+",
				"DPI +20",
				"放大界面（DPI +20，文字图标更大）",
				nil,
				nil,
				func() { dispSig.Set(scrcpy.StepDisplayDPI(dispSig.Peek(), 20, fallbackSpec)) },
			)
		})

		ui.Row().Style(
			s.Width(s.Fill),
			s.Align(s.Center),
			s.Gap(10),
			s.Padding(8, 10),
			s.Radius(10),
			s.Background(surfaceRecessed),
			s.BorderWidth(1),
			s.BorderColor(segTrackBorder),
		).Children(func() {
			renderDisplayAspectPreview(dispSig.Get, fallbackSpec)
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(4)).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
					ui.Text("参数").Style(mutedLabelStyle, s.FontSize(11.5), s.NoShrink(true))
					ui.TextInput(dispSig).
						Placeholder(resetTarget).
						Label(opts.label).
						Style(inputPolishedStyle, s.Height(28), s.Width(148), s.NoShrink(true), tabularNumStyle)
					ui.Spacer()
				})
				ui.Text(func() string {
					flexOn := opts.flexEnabled != nil && opts.flexEnabled()
					return formatCustomDisplaySummary(dispSig.Get(), resetTarget, opts.allowFollow, flexOn, safeW, safeH, hasSafeBounds)
				}).Style(mutedLabelStyle, s.FontSize(11), s.SingleLine(true), tabularNumStyle)
			})
		})

		if opts.portraitLocked != nil {
			ui.Show(func() bool {
				return isPortraitLocked() && scrcpy.IsLandscapeDisplay(dispSig.Get())
			}, renderLandscapeWarnBanner)

			ui.Show(func() bool {
				return isPortraitLocked() && !scrcpy.IsLandscapeDisplay(dispSig.Get())
			}, func() {
				ui.Text("检测到该应用锁定竖屏，建议使用 5:9 或 2:3 竖屏比例").
					Style(mutedLabelStyle, s.FontSize(11))
			})
		}
	}

	if opts.allowFollow && opts.modeIdx != nil {
		ui.Show(func() bool { return opts.modeIdx.Get() == 0 }, func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
				ui.Row().Style(
					s.Width(s.Fill),
					s.Align(s.Center),
					s.Gap(10),
					s.Padding(8, 10),
					s.Radius(10),
					s.Background(surfaceRecessed),
					s.BorderWidth(1),
					s.BorderColor(segTrackBorder),
				).Children(func() {
					renderDisplayAspectPreview(nil, fallbackSpec)
					ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
						ui.Text("沿用全局默认虚拟屏尺寸与密度").Style(s.FontSize(12), s.FontWeight(s.Medium))
						ui.Text(func() string {
							flexOn := opts.flexEnabled != nil && opts.flexEnabled()
							return formatFollowGlobalDisplaySummary(fallbackSpec, flexOn, safeW, safeH, hasSafeBounds)
						}).Style(mutedLabelStyle, s.FontSize(11.5), tabularNumStyle)
					})
				})
				if opts.portraitLocked != nil {
					ui.Show(func() bool {
						return isPortraitLocked() && scrcpy.IsLandscapeDisplay(fallbackSpec)
					}, renderLandscapeWarnBanner)
				}
			})
		}, func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(renderControls)
		})
	} else {
		renderControls()
	}
}

func (a *App) renderAddDialog() {
	ui.Dialog(a.showAdd, func(panel ui.Element) {
		c := ui.Current()
		panel.Label("添加手机应用")
		panel.Style(
			dialogPanelMotionStyle,
			s.MaxWidth(s.Percent(92)),
			s.MaxHeight(s.Percent(92)),
			s.Dynamic(func() s.Attr {
				sz := c.Size().Get()
				w := float32(560)
				if sz.Width > 0 {
					w = min(max(sz.Width*0.72, 560), 680)
				}
				h := float32(540)
				if sz.Height > 0 {
					h = min(max(sz.Height*0.86, 420), 820)
				}
				return s.Of(s.Width(w), s.Height(h))
			}),
		)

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
		a.mu.Unlock()

		existingSetMemo := ui.NewMemoFunc(func() map[string]bool {
			cards := a.cards.Get()
			m := make(map[string]bool, len(cards))
			for _, card := range cards {
				if pkg := strings.ToLower(strings.TrimSpace(card.Entry.Package)); pkg != "" {
					m[pkg] = true
				}
			}
			return m
		}, maps.Equal)
		quickAdded := ui.NewSignal(false)

		initRefreshing := !disableActions && len(a.appCatalog.Peek()) == 0
		refreshing := ui.NewSignal(initRefreshing)
		errMsg := ui.NewSignal("")
		keyword := ui.NewSignal("")
		userOnly := ui.NewSignal(false)
		selectedPkg := ui.NewSignal("")
		manualName := ui.NewSignal("")
		manualPkg := ui.NewSignal("")

		isLoading := func() bool {
			return refreshing.Get() || a.catalogSyncing.Get()
		}

		startLoadApps := func(force bool) {
			if disableActions {
				return
			}
			if !force && len(a.appCatalog.Peek()) > 0 {
				a.SyncAppCatalogAsync(false)
				return
			}
			if activeCancel != nil {
				activeCancel()
			}
			a.mu.Lock()
			serial := a.selectedSerial
			deviceKey := a.currentDeviceCatalogKeyLocked()
			a.mu.Unlock()

			ctx, cancel := context.WithTimeout(context.Background(), 28*time.Second)
			activeCancel = cancel
			go func() {
				defer cancel()
				items, err := scrcpy.FetchInstalledAppsForDevice(ctx, a.paths, serial)
				if closed.Load() {
					return
				}
				c.Post(func() {
					if closed.Load() {
						return
					}
					refreshing.Set(false)
					if err != nil {
						if ctx.Err() == nil || len(a.appCatalog.Peek()) == 0 {
							errMsg.Set(err.Error())
						}
						return
					}
					a.setAppCatalog(items, deviceKey, true)
					go a.warmCatalogIconsAsync(serial, items)
					go a.RefreshInstalledPackagesAsync(true)
				})
			}()
		}

		loadApps := func() {
			if disableActions {
				return
			}
			refreshing.Set(true)
			errMsg.Set("")
			startLoadApps(true)
		}

		filtered := ui.NewMemoFunc(func() []scrcpy.DeviceAppItem {
			list := a.appCatalog.Get()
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
			for _, it := range a.appCatalog.Peek() {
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

		startLoadApps(false)

		renderDialogHeader(icoPlus, "添加手机应用", "从手机已安装应用快速添加到启动台", "关闭添加窗口", func() {
			a.showAdd.Set(false)
		}, nil)

		ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0), s.Padding(12, 18), s.Gap(8)).Children(func() {
			// Search bar
			ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.SearchField(keyword).
					Placeholder("输入应用名或包名搜索...").
					OnSubmit(func() {
						list := filtered.Peek()
						if len(list) == 1 {
							submit(list[0].Name, list[0].Package)
						} else if len(list) > 0 {
							selectedPkg.Set(list[0].Package)
						}
					}).
					Label("搜索应用").
					AutoFocus().
					Style(inputPolishedStyle, s.Padding(6, 26, 6, 28), s.Grow(1), s.MinWidth(0))
				ui.Button("").
					Label(func() string {
						if isLoading() {
							return "读取中..."
						}
						return "重新刷新"
					}).
					Style(secondaryBtnStyle).
					Disabled(isLoading).
					OnClick(loadApps).
					Children(func() {
						ui.Show(isLoading, func() {
							ui.Spinner().Style(s.Width(13), s.Height(13))
						}, func() {
							ui.Icon(icoRefresh).Style(s.Width(13), s.Height(13))
						})
						ui.Text(func() string {
							if isLoading() {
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
					total := len(a.appCatalog.Get())
					shown := len(filtered.Get())
					if total == 0 && isLoading() {
						return "正在从手机读取应用列表..."
					}
					if total > 0 && isLoading() {
						return fmt.Sprintf("显示 %d / 共 %d 个应用（同步中...）", shown, total)
					}
					if total > 0 {
						return fmt.Sprintf("显示 %d / 共 %d 个应用", shown, total)
					}
					return "可手动填写下方包名添加"
				}).Style(
					s.Grow(1),
					s.MinWidth(0),
					s.SingleLine(true),
					s.FontSize(12),
					tabularNumStyle,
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
			ui.Column().Style(listBoxStyle, s.Grow(1), s.MinHeight(120)).Children(func() {
				ui.List(filtered, func(it scrcpy.DeviceAppItem) string { return it.Package }, func(it scrcpy.DeviceAppItem, row ui.ListRow) {
					badgeText := scrcpy.GetBadgeText(it.Name)
					badgeColor := s.Hex(scrcpy.GetBadgeColor(it.Package))
					pkg := it.Package
					pkgKey := strings.ToLower(strings.TrimSpace(pkg))
					rowBmp := ui.NewMemo(func() *ui.Bitmap {
						_ = a.iconCacheRev.Get()
						return a.loadAnyBitmapForPackage(pkg)
					})

					ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Padding(6, 8), s.Gap(9)).Children(func() {
						ui.Box().Style(
							s.Width(3),
							s.Height(24),
							s.Radius(2),
							s.NoShrink(true),
							s.Background(func() s.Color {
								if row.Selected() {
									return s.Palette.Accent
								}
								return s.Transparent
							}),
						)
						ui.Show(func() bool { return rowBmp.Get() != nil }, func() {
							ui.Box().Style(
								s.Width(32),
								s.Height(32),
								s.Radius(9),
								s.Overflow(s.Clip),
								s.BorderWidth(1),
								s.BorderColor(iconWellBorder),
								s.NoShrink(true),
							).Children(func() {
								ui.Image(func() ui.ImageSource { return rowBmp.Get() }).
									Fit(ui.Cover).
									Style(s.Width(s.Fill), s.Height(s.Fill))
							})
						}, func() {
							ui.Box().Style(
								s.Width(32),
								s.Height(32),
								s.Radius(9),
								s.Overflow(s.Clip),
								s.Align(s.Center),
								s.Justify(s.Center),
								s.NoShrink(true),
								s.Background(badgeColor),
								s.BorderWidth(1),
								s.BorderColor(s.RGBA(255, 255, 255, 0.16)),
							).Children(func() {
								ui.Box().Style(s.Position(s.Absolute), s.Insets(0), ui.GradientFill(iconBadgeSheenGrad))
								ui.Text(badgeText).Style(s.FontSize(12), s.FontWeight(s.Bold), s.TextColor(s.Hex("#ffffff")))
							})
						})
						ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1)).Children(func() {
							ui.Text(it.Name).Style(
								s.FontSize(13),
								s.FontWeight(s.Medium),
								s.SingleLine(true),
								s.TextColor(s.Palette.Text),
							)
							ui.Text(it.Package).Style(
								s.FontSize(11),
								s.SingleLine(true),
								s.TextColor(func() s.Color {
									if row.Selected() {
										return listRowSelectedSub
									}
									return s.Palette.TextMuted
								}),
							)
						})
						if it.IsSystem {
							ui.Text("系统").Style(pillBaseStyle, s.Background(sysBg), s.TextColor(sysTxt))
						}
						ui.Show(func() bool { return existingSetMemo.Get()[pkgKey] }, func() {
							ui.Text("已添加").Style(pillBaseStyle, s.Background(activeBg), s.TextColor(activeTxt))
						}, func() {
							itemName, itemPkg := it.Name, it.Package
							ui.ButtonBase().
								Label("快速添加 " + itemName).
								Tooltip("添加到启动器（保持窗口打开）").
								Style(listQuickAddBtnStyle).
								OnClick(func() {
									if err := a.AddApp(itemName, itemPkg); err != nil {
										errMsg.Set(err.Error())
										return
									}
									errMsg.Set("")
									quickAdded.Set(true)
								}).
								Children(func() {
									ui.Text("+ 添加").Style(s.FontSize(11), s.NoWrap(true))
								})
						})
					})
				}).
					RowHeight(48).
					SelectionColor(listRowSelectedBg).
					SelectionTextColor(s.Palette.Text).
					RowStyle(listRowInteractiveStyle).
					RowLabel(func(it scrcpy.DeviceAppItem) string { return it.Name }).
					Select(selectedPkg).
					OnActivate(func(it scrcpy.DeviceAppItem) { submit(it.Name, it.Package) }).
					Label("手机应用列表").
					Style(s.Grow(1), s.Width(s.Fill)).
					Children(func() {
						ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Padding(16)).Children(func() {
							ui.Text(func() string {
								if len(a.appCatalog.Get()) == 0 {
									if isLoading() {
										return "正在读取手机已安装应用..."
									}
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
					ui.Text("显示名称").Style(mutedLabelStyle, s.FontSize(11.5), s.FontWeight(s.Medium))
					ui.TextInput(manualName).
						Placeholder("例如：WeChat").
						OnSubmit(func() { submit(manualName.Peek(), manualPkg.Peek()) }).
						Label("显示名称").
						Style(inputPolishedStyle, s.Width(s.Fill))
				})
				ui.Column().Style(s.Grow(1.2), s.MinWidth(0), s.Gap(4)).Children(func() {
					ui.Text("应用包名").Style(mutedLabelStyle, s.FontSize(11.5), s.FontWeight(s.Medium))
					ui.TextInput(manualPkg).
						Placeholder("com.tencent.mm").
						OnSubmit(func() { submit(manualName.Peek(), manualPkg.Peek()) }).
						Label("应用包名").
						Style(inputPolishedStyle, s.Width(s.Fill))
				})
			})
		})

		renderDialogFooter(func() {
			ui.Spacer()
			ui.Button(func() string {
				if quickAdded.Get() {
					return "完成"
				}
				return "取消"
			}).Style(secondaryBtnStyle).OnClick(func() { a.showAdd.Set(false) })
			ui.PrimaryButton("添加").
				Style(primaryBtnStyle).
				Disabled(func() bool { return strings.TrimSpace(manualPkg.Get()) == "" }).
				OnClick(func() { submit(manualName.Peek(), manualPkg.Peek()) })
		})
	})
}

func (a *App) renderEditDialog() {
	ui.DialogFor(a.editingCard, func(card *AppCard, panel ui.Element) {
		panel.Label("编辑应用")
		panel.Style(
			dialogPanelMotionStyle,
			s.Width(576),
			s.MaxWidth(s.Percent(94)),
			s.MaxHeight(s.Percent(92)),
		)

		a.mu.Lock()
		globalDefaults := a.cfg.Defaults
		a.mu.Unlock()

		nameSig := ui.NewSignal(card.Entry.Name)
		pkgSig := ui.NewSignal(card.Entry.Package)
		rawDisp := strings.TrimSpace(card.Entry.Display)
		isCustomInit := !isFollowGlobalDisplay(rawDisp)
		dispModeInit := 0
		seedCustom := rawDisp
		if isCustomInit {
			dispModeInit = 1
		} else {
			safeW, safeH, _, hasSafeBounds := scrcpy.TryGetSafeFlexBounds()
			seedCustom = seedCustomDisplayFromGlobal(globalDefaults.Display, safeW, safeH, hasSafeBounds)
		}
		dispModeIdx := ui.NewSignal(dispModeInit)
		dispSig := ui.NewSignal(seedCustom)
		a.EnsureAppOrientationLockAsync(card.Entry.Package)
		noAudioSig := ui.NewSignal(card.Entry.NoAudio)
		stopIdx := ui.NewSignal(indexOfString(stopOnCloseValues, card.Entry.StopOnClose))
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
			si := stopIdx.Peek()
			if si < 0 || si >= len(stopOnCloseValues) {
				si = 0
			}
			savedDisp := ""
			if dispModeIdx.Peek() != 0 {
				savedDisp = strings.TrimSpace(dispSig.Peek())
			}
			if err := a.UpdateApp(
				card.Index,
				nameSig.Peek(),
				pkgSig.Peek(),
				savedDisp,
				noAudioSig.Peek(),
				stopOnCloseValues[si],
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

		renderDialogHeader(icoEdit, "编辑应用 - "+titleName, strings.TrimSpace(card.Entry.Package), "关闭编辑窗口", func() {
			a.editingCard.Set(nil)
		}, nil)

		ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Padding(10, 18), s.Gap(8)).Children(func() {
				// Live preview & icon management card
				ui.Row().Style(sectionBoxStyle, s.Padding(10, 14), s.Align(s.Center), s.Gap(12)).Children(func() {
					ui.Show(func() bool { return liveIconBmp.Get() != nil }, func() {
						ui.Box().Style(cardIconBoxStyle, s.Width(48), s.Height(48), s.Radius(13)).Children(func() {
							ui.Image(func() ui.ImageSource { return liveIconBmp.Get() }).
								Fit(ui.Cover).
								Style(s.Width(s.Fill), s.Height(s.Fill))
						})
					}, func() {
						ui.Box().Style(cardIconBoxStyle, s.Width(48), s.Height(48), s.Radius(13), s.Background(card.BadgeColor), s.BorderColor(s.RGBA(255, 255, 255, 0.16))).Children(func() {
							ui.Box().Style(s.Position(s.Absolute), s.Insets(0), ui.GradientFill(iconBadgeSheenGrad))
							ui.Text(func() string {
								n := strings.TrimSpace(nameSig.Get())
								if n == "" {
									n = strings.TrimSpace(pkgSig.Get())
								}
								return scrcpy.GetBadgeText(n)
							}).Style(s.FontSize(17), s.FontWeight(s.Bold), s.TextColor(s.Hex("#ffffff")))
						})
					})

					ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
						ui.Text(func() string {
							n := strings.TrimSpace(nameSig.Get())
							if n == "" {
								return strings.TrimSpace(pkgSig.Get())
							}
							return n
						}).Style(s.FontSize(14), s.FontWeight(s.Semibold), s.SingleLine(true))
						ui.Text(func() string {
							return strings.TrimSpace(pkgSig.Get())
						}).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
					})

					ui.Row().Style(s.Gap(5), s.Align(s.Center), s.NoShrink(true)).Children(func() {
						ui.Button("获取图标").Style(secondarySmallBtnStyle).OnClick(func() {
							a.FetchAppIconAsync(card.Index)
						})
						ui.Button("本地图标...").Style(secondarySmallBtnStyle).OnClick(func() {
							a.PickAppIconAsync(card.Index)
						})
						ui.Button("恢复徽章").Style(secondarySmallBtnStyle).
							Disabled(func() bool { return !liveHasIcon.Get() }).
							OnClick(func() { a.ResetAppIcon(card.Index) })
					})
				})

				// Name & package
				ui.Row().Style(sectionBoxStyle, s.Gap(10), s.Align(s.Start)).Children(func() {
					ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(4)).Children(func() {
						ui.Text("显示名称").Style(mutedLabelStyle, s.FontSize(11.5), s.FontWeight(s.Medium))
						ui.TextInput(nameSig).OnSubmit(save).Label("显示名称").AutoFocus().Style(inputPolishedStyle, s.Width(s.Fill))
					})
					ui.Column().Style(s.Grow(1.2), s.MinWidth(0), s.Gap(4)).Children(func() {
						ui.Text("应用包名").Style(mutedLabelStyle, s.FontSize(11.5), s.FontWeight(s.Medium))
						ui.TextInput(pkgSig).OnSubmit(save).Label("应用包名").Style(inputPolishedStyle, s.Width(s.Fill))
					})
				})

				// Display size presets
				ui.Column().Style(sectionBoxStyle, s.Gap(8)).Children(func() {
					renderDisplayEditor(dispSig, displayEditorOptions{
						title:        "初始窗口",
						label:        "初始窗口参数",
						allowFollow:  true,
						modeIdx:      dispModeIdx,
						fallbackSpec: globalDefaults.Display,
						flexEnabled:  func() bool { return globalDefaults.FlexDisplay },
						portraitLocked: func() bool {
							_ = a.pkgOrientRev.Get()
							locked, _ := a.PackageOrientationStatus(pkgSig.Get())
							return locked
						},
					})
				})

				// Launch flags
				ui.Column().Style(sectionBoxStyle, s.Gap(6)).Children(func() {
					renderSectionTitle("启动与后台行为")
					renderSwitchRow(noAudioSig, "静音启动", "不转发此应用声音到电脑", nil)
					ui.Divider()
					ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10), s.Padding(2, 0)).Children(func() {
						ui.Text("关闭窗口时").Style(s.Width(80), s.NoShrink(true), s.FontSize(12.5), s.FontWeight(s.Medium))
						renderSegmentedLabels(stopIdx, "关闭窗口时后台策略", "跟随默认", "停止后台", "保持后台").Style(s.Grow(1), s.MinWidth(0))
					})
					ui.Text("视频/阅读建议停止后台；「保持后台」将归入常驻后台且不参与清理").Style(mutedLabelStyle, s.FontSize(11))
					ui.Divider()
					ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
						ui.Text("附加 scrcpy 参数").Style(mutedLabelStyle, s.FontSize(11.5), s.FontWeight(s.Medium))
						ui.TextInput(extraSig).Placeholder("例如：--max-fps=60 --fullscreen").OnSubmit(save).Label("附加参数").Style(inputPolishedStyle, s.Width(s.Fill))
					})
				})
			})
		})

		renderDialogFooter(func() {
			ui.Show(func() bool { return errText.Get() != "" }, func() {
				ui.Text(errText).Style(s.FontSize(12), s.TextColor(s.Palette.Danger), s.Grow(1), s.MinWidth(0))
			})
			ui.Spacer()
			ui.Button("取消").Style(secondaryBtnStyle).OnClick(func() { a.editingCard.Set(nil) })
			ui.PrimaryButton("保存").Style(primaryBtnStyle).OnClick(save)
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

func indexOfInt(list []int, target int) int {
	for i, v := range list {
		if v == target {
			return i
		}
	}
	return 0
}

func (a *App) renderSettingsDialog() {
	ui.Dialog(a.showSettings, func(panel ui.Element) {
		c := ui.Current()
		panel.Label("全局默认设置")
		panel.Style(
			dialogPanelMotionStyle,
			s.Width(576),
			s.MaxWidth(s.Percent(94)),
			s.MaxHeight(s.Percent(92)),
			s.Dynamic(func() s.Attr {
				h := c.Size().Get().Height
				if h <= 0 {
					return s.Height(620)
				}
				return s.Height(min(max(h-48, 420), 700))
			}),
		)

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
		titleBarIdx := ui.NewSignal(indexOfString(titleBarValues, d.TitleBarTheme))
		afterIdx := ui.NewSignal(indexOfString(afterValues, d.AfterLaunch))
		floatingBarIdx := ui.NewSignal(indexOfString(floatingBarValues, normalizeFloatingBarMode(d.FloatingBarMode)))
		savedKB := strings.ToLower(strings.TrimSpace(d.KeyboardMode))
		savedIME := strings.ToLower(strings.TrimSpace(d.DisplayIMEPolicy))
		inputModeInit := 0
		if savedKB == "sdk" {
			if savedIME == "fallback" {
				inputModeInit = 2
			} else {
				inputModeInit = 1
			}
		}
		inputModeIdx := ui.NewSignal(inputModeInit)
		hotkeySig := ui.NewSignal(d.GlobalHotkey)
		dispSig := ui.NewSignal(d.Display)
		bitrateSig := ui.NewSignal(d.Bitrate)
		flexSig := ui.NewSignal(d.FlexDisplay)
		awakeSig := ui.NewSignal(d.StayAwake)
		keepActiveSig := ui.NewSignal(d.KeepActive)
		turnOffSig := ui.NewSignal(d.TurnScreenOff)
		noDecorSig := ui.NewSignal(d.NoSystemDecorations)
		traySig := ui.NewSignal(d.CloseToTray)
		stopOnCloseSig := ui.NewSignal(d.StopAppOnClose)
		forwardNotifSig := ui.NewSignal(d.ForwardNotifications)
		silentNotifSig := ui.NewSignal(d.SilentNotifications)
		syncMediaSig := ui.NewSignal(d.SyncMediaControls)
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
			tbi := titleBarIdx.Peek()
			if tbi < 0 || tbi >= len(titleBarValues) {
				tbi = 0
			}
			ai := afterIdx.Peek()
			if ai < 0 || ai >= len(afterValues) {
				ai = 0
			}
			fbi := floatingBarIdx.Peek()
			if fbi < 0 || fbi >= len(floatingBarValues) {
				fbi = 0
			}
			floatingModeVal := floatingBarValues[fbi]
			imi := inputModeIdx.Peek()
			if imi < 0 || imi >= len(inputModePresets) {
				imi = 0
			}
			preset := inputModePresets[imi]
			imeVal := preset.displayIMEPolicy
			if savedIME == "hide" && imi == inputModeInit {
				imeVal = "hide"
			}
			savedDisp := strings.TrimSpace(dispSig.Peek())
			if savedDisp == "" {
				safeW, safeH, _, hasSafeBounds := scrcpy.TryGetSafeFlexBounds()
				savedDisp = scrcpy.RecommendedDefaultDisplay(safeW, safeH, hasSafeBounds)
			}
			next := config.DefaultsConfig{
				Theme:                themeValues[ti],
				TitleBarTheme:        titleBarValues[tbi],
				Display:              savedDisp,
				Bitrate:              strings.TrimSpace(bitrateSig.Peek()),
				FlexDisplay:          flexSig.Peek(),
				StayAwake:            awakeSig.Peek(),
				KeepActive:           keepActiveSig.Peek(),
				TurnScreenOff:        turnOffSig.Peek(),
				NoSystemDecorations:  noDecorSig.Peek(),
				CloseToTray:          traySig.Peek(),
				StopAppOnClose:       stopOnCloseSig.Peek(),
				ForwardNotifications: forwardNotifSig.Peek(),
				SilentNotifications:  silentNotifSig.Peek(),
				SyncMediaControls:    syncMediaSig.Peek(),
				AfterLaunch:          afterValues[ai],
				FloatingBarMode:      floatingModeVal,
				GlobalHotkey:         strings.TrimSpace(hotkeySig.Peek()),
				KeyboardMode:         preset.keyboardMode,
				DisplayIMEPolicy:     imeVal,
			}
			if err := a.SaveSettings(next); err != nil {
				errText.Set(err.Error())
				return
			}
			a.showSettings.Set(false)
		}

		renderDialogHeader(icoSettings, "全局默认设置", "配置外观、默认虚拟屏参数与输入方式", "关闭设置窗口", func() {
			a.showSettings.Set(false)
		}, func() {
			renderSegmented(tab, "设置分组", true, []segOption{
				{label: "通用", icon: icoSettings},
				{label: "画面与窗口", icon: icoMonitor},
				{label: "电源与输入", icon: icoZap},
			})
		})

		ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Padding(10, 18)).Children(func() {
				ui.TabPanels(tab,
					// Tab 0: 通用
					func() {
						ui.Column().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
							ui.Column().Style(sectionBoxStyle, s.Gap(8)).Children(func() {
								renderSectionTitle("外观与窗口行为")
								ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(12)).Children(func() {
									ui.Text("主题外观").Style(s.Width(84), s.NoShrink(true), s.FontSize(12.5), s.FontWeight(s.Medium))
									renderSegmentedLabels(themeIdx, "主题外观", "跟随系统", "浅色", "深色").Style(s.Grow(1), s.MinWidth(0))
								})
								ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(12)).Children(func() {
									ui.Text("启动应用后").Style(s.Width(84), s.NoShrink(true), s.FontSize(12.5), s.FontWeight(s.Medium))
									renderSegmentedLabels(afterIdx, "启动应用后", "保持打开", "最小化", "隐藏到托盘", "自动退出").Style(s.Grow(1), s.MinWidth(0))
								})
								ui.Divider()
								renderSwitchRow(traySig, "关闭主窗口时最小化到托盘", "", nil)
							})

							ui.Row().Style(sectionBoxStyle, s.Align(s.Center)).Children(func() {
								ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
									ui.Text("scrcpy 内核版本").Style(mutedLabelStyle, s.FontSize(11.5))
									ui.Text(func() string {
										v := a.activeVersion.Get()
										if v == "" {
											return "未安装"
										}
										return "当前启用：" + v
									}).Style(s.FontSize(12.5), s.FontWeight(s.Medium), tabularNumStyle)
								})
								ui.Button("管理版本...").Style(secondarySmallBtnStyle).OnClick(func() {
									a.showRuntime.Set(true)
								})
							})

							if startMenuShortcutSupported() {
								ui.Row().Style(sectionBoxStyle, s.Align(s.Center)).Children(func() {
									ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
										ui.Text("开始菜单快捷方式").Style(mutedLabelStyle, s.FontSize(11.5))
										ui.Text(func() string {
											if shortcutExists.Get() {
												return "已添加"
											}
											return "未添加 · 支持 Windows 搜索"
										}).Style(s.FontSize(12.5), s.FontWeight(s.Medium))
									})
									ui.Button(func() string {
										if shortcutExists.Get() {
											return "更新快捷方式"
										}
										return "添加到开始菜单"
									}).Style(secondarySmallBtnStyle).Disabled(shortcutBusy).OnClick(installShortcut)
									ui.Show(shortcutExists, func() {
										ui.Button("移除").Style(secondarySmallBtnStyle).Disabled(shortcutBusy).OnClick(removeShortcut)
									})
								})
							}

							ui.Column().Style(sectionBoxStyle, s.Gap(6)).Children(func() {
								renderSectionTitle("通知与媒体桥接")
								renderSwitchRow(forwardNotifSig, "转发新通知到桌面与角标", "点击通知直接以虚拟屏打开对应应用", nil)
								ui.Divider()
								renderSwitchRow(silentNotifSig, "桌面通知静音推送", "手机勿扰时自动静音", func() bool {
									return !forwardNotifSig.Get()
								})
								ui.Divider()
								renderSwitchRow(syncMediaSig, "同步手机媒体到系统播放控制", "支持系统媒体面板、锁屏与键盘多媒体键控制手机播放", nil)
							})

							ui.Column().Style(sectionBoxStyle, s.Gap(6)).Children(func() {
								ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(12)).Children(func() {
									ui.Text("全局热键").Style(s.Width(84), s.NoShrink(true), s.FontSize(12.5), s.FontWeight(s.Medium))
									ui.Box().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
										presetChips(hotkeySig, globalHotkeyChips)
									})
								})
								ui.Text("任意桌面窗口按下可呼出快捷打开应用").Style(mutedLabelStyle, s.FontSize(11))
							})
						})
					},
					// Tab 1: 画面与窗口
					func() {
						ui.Column().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
							ui.Column().Style(sectionBoxStyle, s.Gap(6)).Children(func() {
								renderDisplayEditor(dispSig, displayEditorOptions{
									title:        "默认分辨率 / DPI",
									label:        "默认分辨率参数",
									allowFollow:  false,
									fallbackSpec: config.DefaultDisplay,
									flexEnabled:  flexSig.Get,
								})
							})

							ui.Column().Style(sectionBoxStyle, s.Gap(6)).Children(func() {
								ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
									ui.Text("默认视频码率").Style(s.FontSize(12.5), s.FontWeight(s.Semibold))
									ui.TextInput(bitrateSig).Label("默认码率").Style(inputPolishedStyle, s.Height(28), s.Width(110), tabularNumStyle)
								})
								presetChips(bitrateSig, bitrateChips)
							})

							ui.Column().Style(sectionBoxStyle, s.Gap(6)).Children(func() {
								renderSectionTitle("窗口样式与缩放")
								ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10)).Children(func() {
									ui.Text("窗口标题栏").Style(s.Width(76), s.NoShrink(true), s.FontSize(12.5), s.FontWeight(s.Medium))
									renderSegmentedLabels(titleBarIdx, "投屏窗口标题栏", "自动适配", "深色", "浅色", "系统默认").Style(s.Grow(1), s.MinWidth(0))
								})
								ui.Text("自动适配按画面顶部配色切换标题栏（仅 Win11）").Style(mutedLabelStyle, s.FontSize(11))
								ui.Divider()
								ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10)).Children(func() {
									ui.Text("投屏控制条").Style(s.Width(76), s.NoShrink(true), s.FontSize(12.5), s.FontWeight(s.Medium))
									renderSegmentedLabels(floatingBarIdx, "投屏控制条模式", "嵌入标题栏", "桌面悬浮", "关闭").Style(s.Grow(1), s.MinWidth(0))
								})
								ui.Text("无边框或全屏窗口自动回退桌面悬浮").Style(mutedLabelStyle, s.FontSize(11))
								ui.Divider()
								renderSwitchRow(flexSig, "随窗口实时缩放", "拖动窗口时同步调整虚拟屏分辨率", nil)
								ui.Divider()
								renderSwitchRow(noDecorSig, "隐藏虚拟屏系统栏", "隐藏 Android 虚拟屏自带状态栏与导航栏", nil)
							})
						})
					},
					// Tab 2: 电源与输入
					func() {
						ui.Column().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
							ui.Column().Style(sectionBoxStyle, s.Gap(5)).Children(func() {
								renderSectionTitle("息屏与防休眠")
								renderSwitchRow(keepActiveSig, "虚拟屏保持活跃", "仅防止投屏虚拟屏休眠，不影响主屏自动锁屏", nil)
								ui.Divider()
								renderSwitchRow(awakeSig, "充电或 USB 连接时保持常亮", "", nil)
								ui.Divider()
								renderSwitchRow(turnOffSig, "启动投屏时自动息屏", "仅熄灭物理屏幕，不锁屏", nil)
							})

							ui.Column().Style(sectionBoxStyle, s.Gap(5)).Children(func() {
								renderSectionTitle("应用后台")
								renderSwitchRow(stopOnCloseSig, "关闭窗口时停止手机后台", "默认关闭以避免错过消息；可在单个应用编辑页单独覆盖", nil)
							})

							ui.Column().Style(sectionBoxStyle, s.Gap(6)).Children(func() {
								renderSectionTitle("键盘与输入法")
								ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10)).Children(func() {
									ui.Text("输入方式").Style(s.Width(76), s.NoShrink(true), s.FontSize(12.5), s.FontWeight(s.Medium))
									renderSegmentedLabels(inputModeIdx, "输入方式", "物理键盘", "窗口软键盘", "手机主屏输入").Style(s.Grow(1), s.MinWidth(0))
								})
								ui.Text(func() string {
									i := inputModeIdx.Get()
									if i < 0 || i >= len(inputModePresets) {
										i = 0
									}
									return inputModePresets[i].hint
								}).Style(mutedLabelStyle, s.FontSize(11))
							})
						})
					},
				)
			})
		})

		renderDialogFooter(func() {
			ui.Show(func() bool { return errText.Get() != "" }, func() {
				ui.Text(errText).Style(s.FontSize(12), s.TextColor(s.Palette.Danger), s.Grow(1), s.MinWidth(0))
			})
			ui.Spacer()
			ui.Button("取消").Style(secondaryBtnStyle).OnClick(func() { a.showSettings.Set(false) })
			ui.PrimaryButton("保存").Style(primaryBtnStyle).OnClick(save)
		})
	})
}

func (a *App) renderRuntimeDialog() {
	ui.Dialog(a.showRuntime, func(panel ui.Element) {
		c := ui.Current()
		panel.Label("上游 scrcpy 版本管理")
		panel.Style(
			dialogPanelMotionStyle,
			s.Width(592),
			s.MaxWidth(s.Percent(94)),
			s.MaxHeight(s.Percent(92)),
			s.Dynamic(func() s.Attr {
				h := c.Size().Get().Height
				if h <= 0 {
					return s.Height(560)
				}
				return s.Height(min(max(h*0.86, 420), 760))
			}),
		)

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

		renderDialogHeader(icoPackage, "上游 scrcpy 版本管理 (win64)", "从 GitHub 官方发布下载、切换或管理本地内核", "关闭版本管理窗口", func() {
			a.showRuntime.Set(false)
		}, nil)

		ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0), s.Padding(12, 18), s.Gap(8)).Children(func() {
			// Hero status card
			ui.Row().Style(sectionBoxStyle, s.Gap(10), s.Align(s.Center)).Children(func() {
				ui.Box().Style(
					s.Width(8),
					s.Height(8),
					s.Radius(999),
					s.NoShrink(true),
					s.Background(func() s.Color {
						if a.activeVersion.Get() == "" {
							return s.Palette.Warning
						}
						return s.Palette.Success
					}),
				)
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
					ui.Text("当前内核版本").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
					ui.Text(func() string {
						v := a.activeVersion.Get()
						if v == "" {
							return "当前启用：未安装"
						}
						return "当前启用：" + v
					}).Style(s.FontSize(13.5), s.FontWeight(s.Semibold), tabularNumStyle)
				})
				ui.Button("打开 runtime 目录").Style(secondarySmallBtnStyle).OnClick(a.OpenRuntimeDir)
				ui.Button("").
					Label("检查上游版本").
					Style(secondarySmallBtnStyle).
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
			ui.Column().Style(listBoxStyle, s.Grow(1), s.MinHeight(120)).Children(func() {
				ui.List(rowsMemo, func(r RuntimeRow) string { return r.Tag }, func(r RuntimeRow, row ui.ListRow) {
					sub := fmt.Sprintf(`本地已安装（runtime\%s\）`, r.Tag)
					if r.Release != nil {
						mb := float64(r.Release.AssetSize) / (1024.0 * 1024.0)
						if r.Release.PublishedDate != "" {
							sub = fmt.Sprintf("%s · %s (%.1f MB)", r.Release.PublishedDate, r.Release.AssetName, mb)
						} else {
							sub = r.Release.AssetName
						}
					}
					ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Padding(7, 8), s.Gap(8)).Children(func() {
						ui.Box().Style(
							s.Width(3),
							s.Height(24),
							s.Radius(2),
							s.NoShrink(true),
							s.Background(func() s.Color {
								if row.Selected() {
									return s.Palette.Accent
								}
								return s.Transparent
							}),
						)
						ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
							ui.Text("scrcpy "+r.Tag).Style(
								s.FontSize(13),
								s.FontWeight(s.Semibold),
								s.SingleLine(true),
								s.TextColor(s.Palette.Text),
								tabularNumStyle,
							)
							ui.Text(sub).Style(
								s.FontSize(11),
								s.SingleLine(true),
								tabularNumStyle,
								s.TextColor(func() s.Color {
									if row.Selected() {
										return listRowSelectedSub
									}
									return s.Palette.TextMuted
								}),
							)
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
					SelectionColor(listRowSelectedBg).
					SelectionTextColor(s.Palette.Text).
					RowStyle(listRowInteractiveStyle).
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
					ui.PrimaryButton("立即切换").Style(primarySmallBtnStyle).OnClick(func() {
						activateTag(pendingSwitch.Peek())
					})
					ui.Button("暂不").Style(secondarySmallBtnStyle).OnClick(func() { pendingSwitch.Set("") })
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
					ui.Button("确认删除").Style(dangerButtonStyle).OnClick(func() {
						confirmDeleteTag(pendingDelete.Peek())
					})
					ui.Button("取消删除").Style(secondarySmallBtnStyle).OnClick(func() { pendingDelete.Set("") })
				})
			})
		})

		// Action footer
		renderDialogFooter(func() {
			ui.PrimaryButton("下载并安装").
				Style(primaryBtnStyle).
				Disabled(func() bool {
					r := currentRow.Get()
					return busy.Get() || r == nil || r.IsInstalled || r.Release == nil || r.Release.DownloadUrl == ""
				}).
				OnClick(startDownload)

			ui.Button("切换为此版本").
				Style(secondaryBtnStyle).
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
				Style(secondaryBtnStyle).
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
				Style(secondaryBtnStyle).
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
			}).Style(secondaryBtnStyle).OnClick(func() { a.showRuntime.Set(false) })
		})
	})
}

func (a *App) renderWirelessDialog() {
	ui.Dialog(a.showWireless, func(panel ui.Element) {
		c := ui.Current()
		panel.Label("无线连接与配对")
		panel.Style(
			dialogPanelMotionStyle,
			s.Width(528),
			s.MaxWidth(s.Percent(92)),
			s.MaxHeight(s.Percent(92)),
			s.Dynamic(func() s.Attr {
				h := c.Size().Get().Height
				if h <= 0 {
					return s.Height(508)
				}
				return s.Height(min(max(h-48, 380), 508))
			}),
		)

		var closed atomic.Bool
		var activeCancel context.CancelFunc
		var qrCancel context.CancelFunc
		var qrGen uint64
		var qrBusyActive bool
		ui.OnCleanup(func() {
			closed.Store(true)
			if activeCancel != nil {
				activeCancel()
			}
			if qrCancel != nil {
				qrCancel()
			}
		})

		a.mu.Lock()
		disableActions := a.disableDeviceActions
		a.mu.Unlock()

		initBusy := !disableActions
		initStatus := ""
		if initBusy {
			initStatus = "正在扫描局域网无线调试服务..."
		}

		busy := ui.NewSignal(initBusy)
		statusText := ui.NewSignal(initStatus)
		errText := ui.NewSignal("")
		mdnsList := ui.NewMemoFunc(func() []scrcpy.MDNSService {
			if svcs := a.device.Get().MDNSServices; len(svcs) > 0 {
				return svcs
			}
			return a.mdnsServices.Get()
		}, slices.Equal)
		activeTab := ui.NewSignal(0) // 0: 连接设备, 1: 二维码配对, 2: 配对码配对
		connectAddr := ui.NewSignal("")
		pairAddr := ui.NewSignal("")
		pairCode := ui.NewSignal("")
		qrSession := ui.NewSignal[*scrcpy.QRPairingSession](nil)
		qrState := ui.NewSignal(scrcpy.QRPairingWaiting)
		qrStatusText := ui.NewSignal("等待手机扫码...")

		const qrSessionTTL = 3 * time.Minute

		stopQRWatch := func() {
			qrGen++
			if qrCancel != nil {
				qrCancel()
				qrCancel = nil
			}
			if qrBusyActive {
				qrBusyActive = false
				busy.Set(false)
			}
		}

		beginQRWatch := func(sess *scrcpy.QRPairingSession) {
			stopQRWatch()
			if disableActions || sess == nil {
				return
			}
			gen := qrGen
			ctx, cancel := context.WithTimeout(context.Background(), qrSessionTTL)
			qrCancel = cancel

			go func() {
				defer cancel()
				scrcpy.WatchQRPairing(ctx, a.paths, sess, func(u scrcpy.QRPairingUpdate) {
					if closed.Load() {
						return
					}
					c.Post(func() {
						if closed.Load() || gen != qrGen {
							return
						}
						if len(u.ConnectServices) > 0 {
							a.UpdateCachedMDNSServices(u.ConnectServices)
						}
						switch u.State {
						case scrcpy.QRPairingWaiting:
							// Keep waiting status while mDNS cache refreshes in background.
						case scrcpy.QRPairingFound:
							qrState.Set(scrcpy.QRPairingFound)
							qrStatusText.Set(u.Message)
							statusText.Set(u.Message)
							errText.Set("")
							qrBusyActive = true
							busy.Set(true)
						case scrcpy.QRPairingConnected:
							if qrBusyActive {
								qrBusyActive = false
								busy.Set(false)
							}
							qrState.Set(scrcpy.QRPairingConnected)
							qrStatusText.Set(u.Message)
							statusText.Set(u.Message)
							errText.Set("")
							a.setFooter("success", u.Message)
							a.RefreshDeviceAsync(true)
						case scrcpy.QRPairingPairedOnly:
							if qrBusyActive {
								qrBusyActive = false
								busy.Set(false)
							}
							qrState.Set(scrcpy.QRPairingPairedOnly)
							qrStatusText.Set(u.Message)
							statusText.Set(u.Message)
							errText.Set("")
							a.setFooter("info", u.Message)
						case scrcpy.QRPairingExpired:
							if qrBusyActive {
								qrBusyActive = false
								busy.Set(false)
							}
							qrState.Set(scrcpy.QRPairingExpired)
							qrStatusText.Set(u.Message)
						case scrcpy.QRPairingFailed:
							if qrBusyActive {
								qrBusyActive = false
								busy.Set(false)
							}
							qrState.Set(scrcpy.QRPairingFailed)
							qrStatusText.Set(u.Message)
							errText.Set(u.Message)
						}
					})
				})
			}()
		}

		refreshQRSession := func() {
			if qrState.Peek() == scrcpy.QRPairingFound {
				return
			}
			stopQRWatch()
			errText.Set("")
			sess, err := scrcpy.NewQRPairingSession()
			if err != nil {
				qrSession.Set(nil)
				qrState.Set(scrcpy.QRPairingFailed)
				qrStatusText.Set(err.Error())
				errText.Set(err.Error())
				return
			}
			qrSession.Set(sess)
			qrState.Set(scrcpy.QRPairingWaiting)
			qrStatusText.Set("等待手机扫码...")
			beginQRWatch(sess)
		}

		ui.Watch(activeTab.Get, func(tabIdx, _ int) {
			if tabIdx != 1 {
				stopQRWatch()
				return
			}
			st := qrState.Peek()
			sess := qrSession.Peek()
			if sess == nil || st != scrcpy.QRPairingWaiting {
				refreshQRSession()
				return
			}
			beginQRWatch(sess)
		})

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
					a.UpdateCachedMDNSServices(services)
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
						a.UpdateCachedMDNSServices(services)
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

		renderDialogHeader(icoWifi, "无线连接与配对", "通过局域网 mDNS、二维码或配对码连接无线调试", "关闭无线连接窗口", func() {
			a.showWireless.Set(false)
		}, func() {
			renderSegmented(activeTab, "无线连接方式", true, []segOption{
				{label: "连接设备", icon: icoWifi},
				{label: "二维码配对", icon: icoQrCode},
				{label: "配对码配对", icon: icoShield},
			})
		})

		renderTipBanner := func(text string) {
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
				ui.Text(text).Style(s.Grow(1), s.MinWidth(0), s.FontSize(12), s.TextColor(accentSoftText))
			})
		}

		ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Padding(10, 18)).Children(func() {
				ui.TabPanels(activeTab,
					// Tab 0: 连接设备 (mDNS + USB tcpip + 手动连接)
					func() {
						ui.Column().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
							ui.Column().Style(sectionBoxStyle).Children(func() {
								ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6)).Children(func() {
									ui.Text("局域网发现").Style(s.FontSize(12.5), s.FontWeight(s.Semibold), s.Grow(1))
									ui.Button("").
										Label("扫描无线设备").
										Style(secondarySmallBtnStyle).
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
									ui.Button("USB 转无线 (5555)").Style(secondarySmallBtnStyle).Disabled(func() bool {
										return busy.Get() || !hasUSB()
									}).OnClick(runTCPIP)
								})
								ui.Column().Style(s.Width(s.Fill), s.MinHeight(56), s.Justify(s.Center)).Children(func() {
									ui.Show(func() bool { return len(mdnsList.Get()) == 0 }, func() {
										ui.Show(busy, func() {
											ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(8)).Children(func() {
												ui.Spinner().Style(s.Width(13), s.Height(13), s.TextColor(s.Palette.Accent))
												ui.Text("正在扫描局域网无线调试服务...").Style(mutedLabelStyle)
											})
										}, func() {
											ui.Text("未发现局域网无线调试服务，请在手机开启「无线调试」后点击扫描。").Style(mutedLabelStyle, s.Width(s.Fill))
										})
									}, func() {
										ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
											ui.For(mdnsList, func(svc scrcpy.MDNSService) string { return svc.Address }, func(svc scrcpy.MDNSService) {
												service := svc
												addr := service.Address
												isSvcConnected := func() bool {
													return scrcpy.IsMDNSServiceConnected(a.device.Get().Devices, service)
												}
												ui.Row().Style(wirelessServiceRowStyle).Children(func() {
													ui.Icon(icoWifi).Style(s.Width(14), s.Height(14), s.TextColor(accentSoftText), s.NoShrink(true))
													ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1)).Children(func() {
														ui.Text(addr).Style(s.FontSize(12.5), s.FontWeight(s.Medium), s.SingleLine(true), tabularNumStyle)
														ui.Text(service.Name).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
													})
													ui.PrimaryButton(func() string {
														if isSvcConnected() {
															return "已连接"
														}
														return "连接"
													}).Style(primarySmallBtnStyle).Disabled(func() bool {
														return busy.Get() || isSvcConnected()
													}).OnClick(func() {
														runConnect(addr)
													})
												})
											})
										})
									})
								})
							})

							ui.Column().Style(sectionBoxStyle).Children(func() {
								ui.Text("手动连接").Style(s.FontSize(12.5), s.FontWeight(s.Semibold))
								ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
									ui.TextInput(connectAddr).
										Keyboard(ui.KeyboardASCII).
										Placeholder("192.168.1.50:5555 或 IP:动态端口").
										OnSubmit(func() { runConnect(connectAddr.Peek()) }).
										Label("无线连接地址").
										Style(inputPolishedStyle, s.Grow(1), s.MinWidth(0), tabularNumStyle)
									ui.Button("连接").Style(secondaryBtnStyle).Disabled(busy).OnClick(func() {
										runConnect(connectAddr.Peek())
									})
								})
							})

							renderTipBanner("手机重启或切换 Wi-Fi 会自动关闭无线调试，建议开启「休眠保持 WLAN」并添加快捷开关。")
						})
					},
					// Tab 1: 二维码配对 (Android 11+)
					func() {
						ui.Column().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
							ui.Column().Style(sectionBoxStyle).Children(func() {
								ui.Row().Style(s.Width(s.Fill), s.Gap(16), s.Align(s.Center)).Children(func() {
									renderQRCodeBox(qrSession, qrState, 222)
									ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(10)).Children(func() {
										ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
											ui.Text("扫码配对 (Android 11+)").Style(s.FontSize(13), s.FontWeight(s.Semibold))
											ui.Text("手机进入「开发者选项 → 无线调试 → 使用二维码配对设备」，保持 15–25cm 距离扫描左侧二维码即可自动配对连接。").
												Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.Width(s.Fill))
										})
										ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6)).Children(func() {
											ui.Show(func() bool {
												st := qrState.Get()
												return st == scrcpy.QRPairingWaiting || st == scrcpy.QRPairingFound
											}, func() {
												ui.Spinner().Style(s.Width(12), s.Height(12), s.TextColor(s.Palette.Accent), s.NoShrink(true))
											}, func() {
												ui.Show(func() bool {
													st := qrState.Get()
													return st == scrcpy.QRPairingConnected || st == scrcpy.QRPairingPairedOnly
												}, func() {
													ui.Icon(icoCheck).Style(s.Width(13), s.Height(13), s.TextColor(s.Palette.Success), s.NoShrink(true))
												}, func() {
													ui.Icon(icoAlertTriangle).Style(s.Width(13), s.Height(13), s.TextColor(s.Palette.Warning), s.NoShrink(true))
												})
											})
											ui.Text(qrStatusText).Style(
												s.Grow(1),
												s.MinWidth(0),
												s.FontSize(12),
												s.FontWeight(s.Medium),
												s.TextColor(func() s.Color {
													switch qrState.Get() {
													case scrcpy.QRPairingConnected, scrcpy.QRPairingPairedOnly:
														return s.Palette.Success
													case scrcpy.QRPairingFailed:
														return s.Palette.Danger
													case scrcpy.QRPairingExpired:
														return s.Palette.Warning
													default:
														return s.Palette.Text
													}
												}),
											)
										})
										ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
											ui.Button("").
												Label("刷新二维码").
												Style(secondarySmallBtnStyle).
												Disabled(func() bool {
													return qrState.Get() == scrcpy.QRPairingFound
												}).
												OnClick(refreshQRSession).
												Children(func() {
													ui.Icon(icoRefresh).Style(s.Width(12), s.Height(12))
													ui.Text("刷新二维码").Style(s.NoWrap(true))
												})
										})
									})
								})
							})

							renderTipBanner("需同一 Wi-Fi 局域网；若环境限制组播，请改用「配对码配对」。")
						})
					},
					// Tab 2: 配对码配对 (Android 11+)
					func() {
						ui.Column().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
							ui.Column().Style(sectionBoxStyle, s.Gap(10)).Children(func() {
								ui.Column().Style(s.Width(s.Fill), s.Gap(3)).Children(func() {
									ui.Text("配对码配对 (Android 11+)").Style(s.FontSize(12.5), s.FontWeight(s.Semibold))
									ui.Text("在手机进入「开发者选项 → 无线调试 → 使用配对码配对设备」，填写显示的 IP:端口与 6 位配对码。").
										Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.Width(s.Fill))
								})
								ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
									ui.TextInput(pairAddr).
										Keyboard(ui.KeyboardASCII).
										Placeholder("IP:配对端口").
										Label("配对地址").
										Style(inputPolishedStyle, s.Grow(1.3), s.MinWidth(0), tabularNumStyle)
									ui.TextInput(pairCode).
										Keyboard(ui.KeyboardNumber).
										Placeholder("6位配对码").
										OnSubmit(runPair).
										Label("配对码").
										Style(inputPolishedStyle, s.Grow(0.9), s.MinWidth(0), tabularNumStyle)
									ui.PrimaryButton("配对并连接").Style(primaryBtnStyle).Disabled(busy).OnClick(runPair)
								})
							})

							renderTipBanner("配对成功后会自动尝试连接无线调试端口；手机配对弹窗关闭后原配对码即失效。")
						})
					},
				)
			})
		})

		renderDialogFooter(func() {
			ui.Text(func() string {
				if e := errText.Get(); e != "" {
					return e
				}
				return statusText.Get()
			}).Style(
				s.Grow(1),
				s.MinWidth(0),
				s.SingleLine(true),
				s.FontSize(12),
				s.TextColor(func() s.Color {
					if errText.Get() != "" {
						return s.Palette.Danger
					}
					return s.Palette.TextMuted
				}),
			)
			ui.Button("关闭").Style(secondaryBtnStyle).OnClick(func() { a.showWireless.Set(false) })
		})
	})
}

func (a *App) renderPhoneFilesDialog() {
	ui.Dialog(a.showPhoneFiles, func(panel ui.Element) {
		c := ui.Current()
		keyword := ui.NewSignal("")
		selectedPath := ui.NewSignal("")
		fileDropOver := ui.NewSignal(false)

		panel.Label("手机文件速取")
		panel.Style(
			dialogPanelMotionStyle,
			s.MaxWidth(s.Percent(94)),
			s.MaxHeight(s.Percent(92)),
			s.Dynamic(func() s.Attr {
				sz := c.Size().Get()
				w := float32(600)
				if sz.Width > 0 {
					w = min(max(sz.Width*0.78, 580), 720)
				}
				h := float32(540)
				if sz.Height > 0 {
					h = min(max(sz.Height*0.86, 420), 780)
				}
				return s.Of(s.Width(w), s.Height(h))
			}),
			s.When(fileDropOver, workspaceDropOverStyle),
		)
		panel.OnFileDragOver(fileDropOver.Set)
		panel.OnFileDrop(func(files []string) {
			fileDropOver.Set(false)
			cat := scrcpy.PhoneCategoryByID(a.phoneFileCategory.Peek())
			a.PushFilesToPhoneAsync(files, cat.PushDir)
		})

		isConnected := func() bool {
			return a.device.Get().State == scrcpy.StateConnected
		}
		isBusy := func() bool {
			return a.loadingPhoneFiles.Get() || a.pushingFiles.Get()
		}

		filtered := ui.NewMemoFunc(func() []scrcpy.PhoneFileItem {
			all := a.phoneFiles.Get()
			kw := strings.ToLower(strings.TrimSpace(keyword.Get()))
			if kw == "" {
				return all
			}
			var out []scrcpy.PhoneFileItem
			for _, it := range all {
				if strings.Contains(strings.ToLower(it.Name), kw) ||
					strings.Contains(strings.ToLower(it.DirLabel), kw) ||
					strings.Contains(strings.ToLower(it.Path), kw) {
					out = append(out, it)
				}
			}
			return out
		}, slices.Equal)

		renderDialogHeader(icoFolder, "手机文件速取", "快速浏览、复制图片或与电脑双向传文件", "关闭手机文件窗口", func() {
			a.showPhoneFiles.Set(false)
		}, nil)

		ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0), s.Padding(12, 18), s.Gap(8)).Children(func() {
			// Category pill-tray switcher + Push & Refresh actions
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
				ui.Row().Style(
					s.Grow(1),
					s.MinWidth(0),
					s.Wrap(true),
					s.Padding(3),
					s.Gap(2),
					s.Radius(10),
					s.Background(surfaceRecessed),
					s.BorderWidth(1),
					s.BorderColor(segTrackBorder),
					s.Shadow(segTrackInsetShadow),
				).Children(func() {
					for _, cat := range scrcpy.PhoneFileCategories {
						catID := cat.ID
						catLabel := cat.Label
						ui.ButtonBase().
							Label(catLabel).
							Style(
								s.Height(26),
								s.Padding(0, 10),
								s.Radius(7.5),
								s.NoShrink(true),
								s.Cursor(s.CursorPointer),
								ui.Animate(subtleTransition),
								s.Dynamic(func() s.Attr {
									if a.phoneFileCategory.Get() == catID {
										return s.Of(
											s.Background(surfaceElevated),
											s.BorderWidth(1),
											s.BorderColor(surfaceControlBorder),
											s.Shadow(controlShadowRest),
											s.TextColor(accentSoftText),
											s.FontWeight(s.Semibold),
										)
									}
									return s.Of(
										s.Background(s.Transparent),
										s.BorderWidth(1),
										s.BorderColor(s.Transparent),
										s.TextColor(s.Palette.TextMuted),
										s.FontWeight(s.Medium),
									)
								}),
							).
							OnClick(func() { a.RefreshPhoneFilesAsync(catID) }).
							Children(func() {
								ui.Text(catLabel).Style(s.FontSize(11.5), s.NoWrap(true))
							})
					}
				})

				ui.Button("").
					Label("发送文件到手机").
					Tooltip("选择电脑文件发送到手机当前分类目录").
					Style(secondarySmallBtnStyle).
					Disabled(func() bool { return isBusy() || !isConnected() }).
					OnClick(func() {
						cat := scrcpy.PhoneCategoryByID(a.phoneFileCategory.Peek())
						a.PickAndPushFilesToPhoneAsync(cat.PushDir)
					}).
					Children(func() {
						ui.Icon(icoUpload).Style(s.Width(12), s.Height(12))
						ui.Text("发送文件...").Style(s.NoWrap(true))
					})

				ui.Button("").
					Label("刷新手机文件").
					Tooltip("重新扫描手机目录").
					Style(secondarySmallBtnStyle).
					Disabled(func() bool { return a.loadingPhoneFiles.Get() || !isConnected() }).
					OnClick(func() { a.RefreshPhoneFilesAsync("") }).
					Children(func() {
						ui.Show(a.loadingPhoneFiles, func() {
							ui.Spinner().Style(s.Width(12), s.Height(12))
						}, func() {
							ui.Icon(icoRefresh).Style(s.Width(12), s.Height(12))
						})
						ui.Text("刷新").Style(s.NoWrap(true))
					})
			})

			// Search & count bar
			ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.SearchField(keyword).
					Placeholder("搜索文件名或路径...").
					Label("搜索手机文件").
					AutoFocus().
					Style(inputPolishedStyle, s.Padding(6, 26, 6, 28), s.Grow(1), s.MinWidth(0))

				ui.Text(func() string {
					all := a.phoneFiles.Get()
					shown := len(filtered.Get())
					if a.loadingPhoneFiles.Get() && len(all) == 0 {
						return "扫描中..."
					}
					if strings.TrimSpace(keyword.Get()) != "" {
						return fmt.Sprintf("匹配 %d / %d", shown, len(all))
					}
					return fmt.Sprintf("共 %d 项", shown)
				}).Style(mutedLabelStyle, s.NoWrap(true), s.NoShrink(true), tabularNumStyle)
			})

			// Virtualized Phone Files List
			ui.Column().Style(listBoxStyle, s.Grow(1), s.MinHeight(140)).Children(func() {
				ui.List(filtered, func(it scrcpy.PhoneFileItem) string { return it.Path }, func(it scrcpy.PhoneFileItem, row ui.ListRow) {
					fileItem := it
					meta := it.DirLabel + " · " + scrcpy.FormatFileSize(it.Size)
					if it.ModTime != "" {
						meta += " · " + it.ModTime
					}
					iconBg := sysBg
					iconFg := sysTxt
					fileIcon := icoFileText
					if it.IsImage {
						iconBg = portraitBg
						iconFg = portraitTxt
						fileIcon = icoImage
					}

					ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Padding(6, 8), s.Gap(9)).Children(func() {
						ui.Box().Style(
							s.Width(3),
							s.Height(24),
							s.Radius(2),
							s.NoShrink(true),
							s.Background(func() s.Color {
								if row.Selected() {
									return s.Palette.Accent
								}
								return s.Transparent
							}),
						)

						ui.Box().Style(
							s.Width(32),
							s.Height(32),
							s.Radius(9),
							s.Align(s.Center),
							s.Justify(s.Center),
							s.NoShrink(true),
							s.Background(iconBg),
							s.TextColor(iconFg),
						).Children(func() {
							ui.Icon(fileIcon).Style(s.Width(15), s.Height(15))
						})

						ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
							ui.Text(it.Name).Style(
								s.FontSize(13),
								s.FontWeight(s.Medium),
								s.SingleLine(true),
								s.TextColor(s.Palette.Text),
							)
							ui.Text(meta).Style(
								s.FontSize(11),
								s.SingleLine(true),
								tabularNumStyle,
								s.TextColor(func() s.Color {
									if row.Selected() {
										return listRowSelectedSub
									}
									return s.Palette.TextMuted
								}),
							)
						})

						ui.Row().Style(s.Align(s.Center), s.Gap(4), s.NoShrink(true)).Children(func() {
							if it.IsImage {
								ui.ButtonBase().
									Label("复制图片 " + it.Name).
									Tooltip("拉取并转码为 PNG 写入系统剪贴板").
									Style(listQuickAddBtnStyle).
									OnClick(func() { a.CopyPhoneImageToClipboardAsync(fileItem) }).
									Children(func() {
										ui.Text("复制图片").Style(s.FontSize(11), s.NoWrap(true))
									})
							}
							ui.ButtonBase().
								Label("打开文件 " + it.Name).
								Tooltip("保存到电脑下载目录并立即打开").
								Style(presetChipStyle).
								OnClick(func() { a.PullAndSavePhoneFileAsync(fileItem, true) }).
								Children(func() {
									ui.Text("打开").Style(s.FontSize(11), s.NoWrap(true))
								})
							ui.ButtonBase().
								Label("保存文件 " + it.Name).
								Tooltip("保存到电脑下载目录并在文件夹中显示").
								Style(presetChipStyle).
								OnClick(func() { a.PullAndSavePhoneFileAsync(fileItem, false) }).
								Children(func() {
									ui.Text("保存").Style(s.FontSize(11), s.NoWrap(true))
								})
						})
					})
				}).
					RowHeight(50).
					SelectionColor(listRowSelectedBg).
					SelectionTextColor(s.Palette.Text).
					RowStyle(listRowInteractiveStyle).
					RowLabel(func(it scrcpy.PhoneFileItem) string { return it.Name }).
					Select(selectedPath).
					OnActivate(func(it scrcpy.PhoneFileItem) {
						if it.IsImage {
							a.CopyPhoneImageToClipboardAsync(it)
						} else {
							a.PullAndSavePhoneFileAsync(it, true)
						}
					}).
					Label("手机文件列表").
					Style(s.Grow(1), s.Width(s.Fill)).
					Children(func() {
						ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Padding(18), s.Gap(6)).Children(func() {
							ui.Icon(icoFolder).Style(s.Width(22), s.Height(22), s.TextColor(s.Palette.TextMuted))
							ui.Text(func() string {
								if !isConnected() && len(a.phoneFiles.Get()) == 0 {
									return "请先连接手机后再浏览或发送文件"
								}
								if a.loadingPhoneFiles.Get() {
									return "正在扫描手机常用目录..."
								}
								if len(a.phoneFiles.Get()) > 0 {
									return "没有匹配的文件"
								}
								return "该目录下暂无最近文件"
							}).Style(mutedLabelStyle)
						})
					})
			})
		})

		// Footer hint + close
		renderDialogFooter(func() {
			ui.Text(func() string {
				cat := scrcpy.PhoneCategoryByID(a.phoneFileCategory.Get())
				return "拖入文件可直接发送到 " + cat.PushDir
			}).Style(mutedLabelStyle, s.FontSize(11), s.Grow(1), s.MinWidth(0), s.SingleLine(true))
			ui.Button("关闭").Style(secondaryBtnStyle).OnClick(func() { a.showPhoneFiles.Set(false) })
		})
	})
}
