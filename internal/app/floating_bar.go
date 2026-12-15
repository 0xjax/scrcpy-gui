package app

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/0xjax/scrcpy-gui/internal/config"
	"github.com/0xjax/scrcpy-gui/internal/scrcpy"
)

const (
	floatingBarHeight       = 40
	dockedBarHeight         = 26
	floatingControlFlyoutW  = 356
	floatingControlFlyoutH  = 542
	floatingAppsFlyoutW     = 344
	floatingAppsFlyoutH     = 420
	floatingInputFlyoutW    = 368
	floatingInputFlyoutH    = 98
	floatingInputFlyoutWarnH = 148
	floatingBarModeTitlebar = "titlebar"
	floatingBarModeFloating = "floating"
	floatingBarModeOff      = "off"
)

func estimateFloatingLabelWidth(label string) int {
	w := 0.0
	for _, r := range strings.TrimSpace(label) {
		switch {
		case r == ' ' || r == '.' || r == ':' || r == '-' || r == '/':
			w += 4.5
		case r == '·':
			w += 6.5
		case r < 128:
			w += 7.2
		default:
			w += 12.0
		}
	}
	return max(42, min(int(math.Ceil(w)), 110))
}

// ComputeFloatingBarWidthForState computes the compact tight-fitting DIP width of the desktop floating pill.
func ComputeFloatingBarWidthForState(label string, connected, hasBattery bool, batteryPct int, hasDND, hasNotifDot bool, runningCount int) int {
	w := 152 + estimateFloatingLabelWidth(label)
	if connected && hasBattery {
		if batteryPct >= 100 {
			w += 52
		} else {
			w += 46
		}
	}
	if hasDND {
		w += 54
	}
	if hasNotifDot {
		w += 12
	}
	if runningCount > 0 {
		if runningCount >= 10 {
			w += 40
		} else {
			w += 34
		}
	}
	return max(190, min(w, 360))
}

// ComputeFloatingBarWidth computes the compact fixed-chrome DIP width of the desktop floating pill.
func ComputeFloatingBarWidth(connected, hasBattery, hasDND, hasRunning bool) int {
	label := "未连接手机"
	if connected {
		label = "V2507A · 无线"
	}
	running := 0
	if hasRunning {
		running = 1
	}
	return ComputeFloatingBarWidthForState(label, connected, hasBattery, 80, hasDND, false, running)
}

// ComputeTitleBarPillWidths computes full and compact DIP widths for the titlebar-docked control pill.
func ComputeTitleBarPillWidths(label string, connected, hasBattery bool, batteryPct int, hasDND, hasNotifDot bool, runningCount int) (fullW, compactW int) {
	extra := 0
	if connected && hasBattery {
		if batteryPct >= 100 {
			extra += 50
		} else {
			extra += 44
		}
	}
	if hasDND {
		extra += 52
	}
	if hasNotifDot {
		extra += 11
	}
	if runningCount > 1 {
		if runningCount >= 10 {
			extra += 38
		} else {
			extra += 32
		}
	}
	fullW = max(156, min(94+estimateFloatingLabelWidth(label)+extra, 340))
	compactW = max(72, min(72+extra, fullW))
	return fullW, compactW
}

func normalizeFloatingBarMode(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", floatingBarModeTitlebar, "running", "always":
		return floatingBarModeTitlebar
	case floatingBarModeFloating:
		return floatingBarModeFloating
	case floatingBarModeOff:
		return floatingBarModeOff
	default:
		return floatingBarModeOff
	}
}

func (a *App) isFloatingBarVisible() bool {
	a.mu.Lock()
	fw := a.floatingWin
	a.mu.Unlock()
	return fw != nil && fw.IsVisible()
}

func (a *App) shouldShowFloatingBarLocked() bool {
	if a.quitting.Load() {
		return false
	}
	mode := normalizeFloatingBarMode(a.cfg.Defaults.FloatingBarMode)
	if mode == floatingBarModeOff {
		return false
	}
	if len(a.sessions) == 0 {
		return false
	}
	if mode == floatingBarModeFloating && a.mainWinVisible && a.mainWinFocused {
		return false
	}
	return true
}

// SetFloatingBarMode updates and persists FloatingBarMode ("titlebar", "floating", or "off") and syncs visibility.
func (a *App) SetFloatingBarMode(mode string) error {
	clean := normalizeFloatingBarMode(mode)
	a.mu.Lock()
	a.cfg.Defaults.FloatingBarMode = clean
	err := config.Save(a.paths, a.cfg)
	a.mu.Unlock()
	if err != nil {
		a.setFooter("error", "保存控制条设置失败："+err.Error())
		return err
	}
	a.post(func() {
		a.floatingBarMode.Set(clean)
	})
	a.SyncFloatingBarVisibility()
	switch clean {
	case floatingBarModeTitlebar:
		a.setFooter("success", "已启用投屏标题栏控制条")
	case floatingBarModeFloating:
		a.setFooter("success", "已启用桌面悬浮控制条（主窗口聚焦时自动隐藏）")
	default:
		a.setFooter("info", "已关闭投屏控制条")
	}
	return nil
}

// SyncFloatingBarVisibility schedules coalesced synchronization of the titlebar/floating bar on the main loop.
func (a *App) SyncFloatingBarVisibility() {
	if !mygo.App.IsReady() {
		return
	}
	if !a.syncBarQueued.CompareAndSwap(false, true) {
		return
	}
	a.post(func() {
		a.syncBarQueued.Store(false)
		a.syncFloatingBarOnMain()
	})
}

func (a *App) ensureDockWatcherRunning(want bool, hwnds []uintptr) {
	a.mu.Lock()
	watcher := a.dockWatcher
	stopCh := a.dockReconcileStop
	if !want {
		a.dockWatcher = nil
		a.dockReconcileStop = nil
		a.dockMovingHWND = 0
		a.mu.Unlock()
		if stopCh != nil {
			close(stopCh)
		}
		if watcher != nil {
			watcher.Close()
		}
		return
	}
	a.mu.Unlock()

	if watcher != nil {
		watcher.SetTrackedHWNDs(hwnds)
	} else {
		newWatcher := scrcpy.StartWindowDockWatcher(hwnds, scrcpy.WindowDockCallbacks{
			OnForegroundChanged: func(hwnd uintptr) {
				a.mu.Lock()
				for _, s := range a.sessions {
					if s.HWND == hwnd {
						a.lastActiveDockHWND = hwnd
						break
					}
				}
				a.mu.Unlock()
				a.SyncFloatingBarVisibility()
			},
			OnMoveSizeStart: func(hwnd uintptr) {
				a.mu.Lock()
				a.dockMovingHWND = hwnd
				a.dockMovingSince = time.Now()
				a.mu.Unlock()
				a.SyncFloatingBarVisibility()
			},
			OnMoveSizeEnd: func(hwnd uintptr) {
				a.mu.Lock()
				if a.dockMovingHWND == hwnd {
					a.dockMovingHWND = 0
				}
				a.lastActiveDockHWND = hwnd
				a.mu.Unlock()
				a.SyncFloatingBarVisibility()
			},
			OnGeometryChanged: func(hwnd uintptr) {
				a.SyncFloatingBarVisibility()
			},
		})
		a.mu.Lock()
		if a.quitting.Load() || normalizeFloatingBarMode(a.cfg.Defaults.FloatingBarMode) != floatingBarModeTitlebar || len(a.sessions) == 0 {
			a.mu.Unlock()
			newWatcher.Close()
			return
		}
		a.dockWatcher = newWatcher
		a.mu.Unlock()
	}

	a.mu.Lock()
	needTicker := a.dockReconcileStop == nil
	if needTicker {
		stopCh = make(chan struct{})
		a.dockReconcileStop = stopCh
	}
	a.mu.Unlock()

	if needTicker {
		go func(ch <-chan struct{}) {
			t := time.NewTicker(350 * time.Millisecond)
			defer t.Stop()
			for {
				select {
				case <-ch:
					return
				case <-t.C:
					a.SyncFloatingBarVisibility()
				}
			}
		}(stopCh)
	}
}

func (a *App) pickDockHostInfoLocked(sessions []RunningSession, preferredHWND uintptr) (scrcpy.TitleBarHostInfo, bool) {
	fg := scrcpy.ForegroundWindow()
	if fg != 0 {
		for _, s := range sessions {
			if s.HWND == fg {
				if info, ok := scrcpy.QueryWindowTitleBarInfo(s.HWND, s.PID); ok {
					return info, true
				}
			}
		}
	}
	if preferredHWND != 0 {
		for _, s := range sessions {
			if s.HWND == preferredHWND {
				if info, ok := scrcpy.QueryWindowTitleBarInfo(s.HWND, s.PID); ok {
					return info, true
				}
			}
		}
	}
	for i := len(sessions) - 1; i >= 0; i-- {
		s := sessions[i]
		if s.HWND == 0 && s.PID == 0 {
			continue
		}
		if info, ok := scrcpy.QueryWindowTitleBarInfo(s.HWND, s.PID); ok {
			return info, true
		}
	}
	return scrcpy.TitleBarHostInfo{}, false
}

func (a *App) ensureFloatingWindowCreated(initW, initH int, pos mygo.Point) *mygo.Window {
	a.mu.Lock()
	fw := a.floatingWin
	a.mu.Unlock()
	if fw != nil {
		return fw
	}
	fw = mygo.NewWindow(mygo.WindowOptions{
		Title:             "ScrcpyApps 控制条",
		Width:             max(46, initW),
		Height:            max(22, initH),
		Position:          &pos,
		Frameless:         true,
		Transparent:       true,
		DisableResize:     true,
		DisableMinimize:   true,
		DisableMaximize:   true,
		DisableFullScreen: true,
		DisableShadow:     true,
		DisableFocus:      true,
		SkipTaskbar:       true,
		Panel:             true,
		Hidden:            true,
		Content:           ui.View(a.FloatingBarView),
	})
	fw.OnClose(func(*mygo.CloseEvent) {
		a.closeBarAnchoredFlyout()
	})
	fw.OnClosed(func() {
		a.mu.Lock()
		if a.floatingWin == fw {
			a.floatingWin = nil
			a.floatingWinW = 0
			a.floatingShiftX = 0
			a.floatingResizing = false
		}
		a.mu.Unlock()
	})
	fw.OnMove(func() {
		a.mu.Lock()
		resizing := a.floatingResizing
		if !resizing {
			a.floatingShiftX = 0
		}
		a.mu.Unlock()
		if !resizing && !a.barDocked.Peek() && fw.IsVisible() {
			b := fw.Bounds()
			if b.Width > 0 && b.Height > 0 {
				a.mu.Lock()
				a.floatingSavedPos = &mygo.Point{X: b.X, Y: b.Y}
				a.mu.Unlock()
			}
		}
	})
	a.mu.Lock()
	a.floatingWin = fw
	a.floatingWinW = initW
	a.mu.Unlock()
	return fw
}

func (a *App) syncFloatingBarOnMain() {
	if !mygo.App.IsReady() {
		return
	}
	a.mu.Lock()
	mainWin := a.win
	a.mu.Unlock()
	if mainWin != nil {
		vis := mainWin.IsVisible()
		foc := mainWin.IsFocused()
		a.mu.Lock()
		a.mainWinVisible = vis
		a.mainWinFocused = foc
		a.mu.Unlock()
	}

	a.mu.Lock()
	quitting := a.quitting.Load()
	mode := normalizeFloatingBarMode(a.cfg.Defaults.FloatingBarMode)
	sessions := make([]RunningSession, 0, len(a.sessions))
	var trackedHWNDs []uintptr
	for _, s := range a.sessions {
		if !s.mockLive {
			sessions = append(sessions, s)
			if s.HWND != 0 {
				trackedHWNDs = append(trackedHWNDs, s.HWND)
			}
		}
	}
	hasAnySession := len(a.sessions) > 0
	fw := a.floatingWin
	fly := a.floatingFlyout
	flyKind := a.floatingFlyoutKindCur
	mainHide := a.mainWinVisible && a.mainWinFocused
	preferredHWND := a.lastActiveDockHWND
	movingHWND := a.dockMovingHWND
	movingSince := a.dockMovingSince
	st := a.lastDevice
	qs := a.lastQuickState
	dnd := a.lastDND
	notifDot := st.State == scrcpy.StateConnected && a.unreadRegularCount > 0
	runningCount := len(a.sessions)
	savedPos := a.floatingSavedPos
	titleBarDarkMap := make(map[uintptr]bool, len(a.sessionTitleBarDark))
	for k, v := range a.sessionTitleBarDark {
		titleBarDarkMap[k] = v
	}
	a.mu.Unlock()

	if quitting || mode == floatingBarModeOff || !hasAnySession {
		a.ensureDockWatcherRunning(false, nil)
		a.closeBarAnchoredFlyout()
		if fw != nil && fw.IsVisible() {
			fw.Hide()
		}
		return
	}

	var flyoutHWND uintptr
	if fly != nil && fly.IsVisible() && (flyKind == "control" || flyKind == "apps" || flyKind == "input") {
		flyoutHWND = fly.NativeHandle()
	}

	if mode == floatingBarModeTitlebar {
		a.ensureDockWatcherRunning(true, trackedHWNDs)

		hostInfo, hasHost := a.pickDockHostInfoLocked(sessions, preferredHWND)
		if !hasHost {
			a.closeBarAnchoredFlyout()
			if fw != nil && fw.IsVisible() {
				fw.Hide()
			}
			return
		}

		a.mu.Lock()
		a.lastActiveDockHWND = hostInfo.HWND
		a.mu.Unlock()

		if movingHWND != 0 && movingHWND == hostInfo.HWND {
			if !scrcpy.IsLeftMouseDown() || time.Since(movingSince) > 15*time.Second {
				a.mu.Lock()
				if a.dockMovingHWND == movingHWND {
					a.dockMovingHWND = 0
				}
				a.mu.Unlock()
			} else {
				a.closeBarAnchoredFlyout()
				if fw != nil && fw.IsVisible() {
					fw.Hide()
				}
				return
			}
		}

		if hostInfo.HasCaption {
			fullW, compactW := ComputeTitleBarPillWidths(
				st.Text,
				st.State == scrcpy.StateConnected,
				qs.BatteryKnown,
				qs.BatteryLevel,
				dnd,
				notifDot,
				runningCount,
			)
			placement := scrcpy.ComputeTitleBarDockRect(scrcpy.TitleBarDockRectInput{
				VisRect:         hostInfo.VisRect,
				ClientTop:       hostInfo.ClientTop,
				HasCaption:      hostInfo.HasCaption,
				HasCaptionBtns:  hostInfo.HasCaptionBtn,
				CaptionBtns:     hostInfo.CaptionBtns,
				DPI:             hostInfo.DPI,
				TitleRuneLen:    hostInfo.TitleRuneLen,
				FullWidthDIP:    fullW,
				CompactWidthDIP: compactW,
				BarHeightDIP:    dockedBarHeight,
			})
			if !placement.OK {
				a.closeBarAnchoredFlyout()
				if fw != nil && fw.IsVisible() {
					fw.Hide()
				}
				return
			}

			a.barDocked.Set(true)
			a.barCompact.Set(placement.Compact)
			if dark, known := titleBarDarkMap[hostInfo.HWND]; known {
				a.barHostDark.Set(dark)
				a.barHostThemeKnown.Set(true)
			} else {
				a.barHostThemeKnown.Set(false)
			}

			initW := fullW
			if placement.Compact {
				initW = compactW
			}
			fw = a.ensureFloatingWindowCreated(initW, dockedBarHeight, defaultFloatingBarPosition(initW, dockedBarHeight))
			barHwnd := fw.NativeHandle()
			a.mu.Lock()
			a.floatingResizing = true
			a.floatingWinW = initW
			a.floatingShiftX = 0
			a.mu.Unlock()
			scrcpy.DockOverlayOverWindow(barHwnd, hostInfo.HWND, flyoutHWND, placement.Rect, hostInfo.IsTopmost)
			if !fw.IsVisible() {
				fw.ShowInactive()
				scrcpy.SyncOverlayZOrder(barHwnd, hostInfo.HWND, flyoutHWND, hostInfo.IsTopmost)
			}
			a.mu.Lock()
			a.floatingResizing = false
			a.mu.Unlock()
			return
		}
		// Borderless / fullscreen scrcpy fallback -> top floating bar
	} else {
		a.ensureDockWatcherRunning(false, nil)
	}

	if mainHide {
		a.closeBarAnchoredFlyout()
		if fw != nil && fw.IsVisible() {
			fw.Hide()
		}
		return
	}

	a.barDocked.Set(false)
	a.barCompact.Set(false)
	a.barHostThemeKnown.Set(false)

	initW := ComputeFloatingBarWidthForState(
		st.Text,
		st.State == scrcpy.StateConnected,
		qs.BatteryKnown,
		qs.BatteryLevel,
		dnd,
		notifDot,
		runningCount,
	)
	startPos := defaultFloatingBarPosition(initW, floatingBarHeight)
	if savedPos != nil {
		startPos = *savedPos
	}
	fw = a.ensureFloatingWindowCreated(initW, floatingBarHeight, startPos)
	fw.SetAlwaysOnTop(true)

	curB := fw.Bounds()
	needMoveOrResize := !fw.IsVisible() || curB.Width != initW || curB.Height != floatingBarHeight
	if savedPos != nil && (curB.X != savedPos.X || curB.Y != savedPos.Y) && !fw.IsVisible() {
		needMoveOrResize = true
	}
	if needMoveOrResize {
		targetX, targetY := curB.X, curB.Y
		if savedPos != nil && !fw.IsVisible() {
			targetX, targetY = savedPos.X, savedPos.Y
		} else if curB.Width <= 0 || curB.Height <= 0 || curB.Height != floatingBarHeight {
			targetX, targetY = startPos.X, startPos.Y
		}
		a.mu.Lock()
		a.floatingResizing = true
		a.floatingWinW = initW
		a.floatingShiftX = 0
		a.mu.Unlock()
		fw.SetBounds(mygo.Rectangle{
			X:      targetX,
			Y:      targetY,
			Width:  initW,
			Height: floatingBarHeight,
		})
		a.mu.Lock()
		a.floatingResizing = false
		a.mu.Unlock()
	}
	if !fw.IsVisible() {
		fw.ShowInactive()
	}
}

func defaultFloatingBarPosition(w, h int) mygo.Point {
	wa := mygo.Screen.PrimaryDisplay().WorkArea
	if wa.Width <= 0 || wa.Height <= 0 {
		return mygo.Point{X: 320, Y: 24}
	}
	x := wa.X + max(0, (wa.Width-w)/2)
	y := wa.Y + 12
	return mygo.Point{X: x, Y: y}
}

// ResetFloatingBarPosition resets the floating bar back to the primary monitor top-center.
func (a *App) ResetFloatingBarPosition() {
	a.mu.Lock()
	a.floatingSavedPos = nil
	a.floatingShiftX = 0
	fw := a.floatingWin
	a.mu.Unlock()
	if !mygo.App.IsReady() || fw == nil || a.barDocked.Peek() {
		return
	}
	a.post(func() {
		b := fw.Bounds()
		w := max(b.Width, 180)
		pos := defaultFloatingBarPosition(w, floatingBarHeight)
		fw.SetPosition(pos.X, pos.Y)
	})
}

func (a *App) resizeFloatingBarWindow(wantW int) {
	if !mygo.App.IsReady() || a.barDocked.Peek() {
		return
	}
	a.mu.Lock()
	fw := a.floatingWin
	prevW := a.floatingWinW
	shiftX := a.floatingShiftX
	a.mu.Unlock()
	if fw == nil || wantW <= 0 || wantW == prevW {
		return
	}

	b := fw.Bounds()
	if b.Width <= 0 {
		b.Width = prevW
	}
	if b.Height <= 0 {
		b.Height = floatingBarHeight
	}
	wa := mygo.Screen.DisplayMatching(b).WorkArea
	newX := b.X
	if wantW > b.Width {
		if wa.Width > 0 && newX+wantW > wa.X+wa.Width {
			shifted := max(wa.X, (wa.X+wa.Width)-wantW)
			shiftX += newX - shifted
			newX = shifted
		}
	} else if shiftX != 0 {
		maxX := newX + shiftX
		if wa.Width > 0 {
			maxX = min(maxX, wa.X+wa.Width-wantW)
			maxX = max(wa.X, maxX)
		}
		shiftX -= maxX - newX
		newX = maxX
	}

	a.mu.Lock()
	a.floatingWinW = wantW
	a.floatingShiftX = shiftX
	a.floatingResizing = true
	a.mu.Unlock()

	fw.SetBounds(mygo.Rectangle{
		X:      newX,
		Y:      b.Y,
		Width:  wantW,
		Height: floatingBarHeight,
	})
	a.mu.Lock()
	a.floatingResizing = false
	a.mu.Unlock()
}

func elementBoundsRect(el ui.Element) mygo.Rectangle {
	if !el.Valid() {
		return mygo.Rectangle{}
	}
	b := el.Bounds()
	return mygo.Rectangle{
		X:      int(math.Round(float64(b.X))),
		Y:      int(math.Round(float64(b.Y))),
		Width:  max(1, int(math.Round(float64(b.W)))),
		Height: max(1, int(math.Round(float64(b.H)))),
	}
}

func (a *App) shouldSuppressReopenFlyoutLocked(kind string) bool {
	if kind == "" || a.lastFlyoutClosedAt.IsZero() {
		return false
	}
	if a.lastFlyoutClosedKind == kind && time.Since(a.lastFlyoutClosedAt) < toggleDismissSuppressWindow {
		a.lastFlyoutClosedAt = time.Time{}
		a.lastFlyoutClosedKind = ""
		return true
	}
	return false
}

func (a *App) setFloatingFlyoutKindIfSeq(kind string, seq uint64) {
	a.mu.Lock()
	match := a.flyoutSeq == seq
	a.mu.Unlock()
	if match {
		a.floatingFlyoutKind.Set(kind)
	}
}

func (a *App) closeBarAnchoredFlyout() {
	a.mu.Lock()
	kind := a.floatingFlyoutKindCur
	a.mu.Unlock()
	if kind == "control" || kind == "apps" || kind == "input" {
		a.CloseFloatingFlyout()
	}
}

// ToggleFloatingFlyout toggles or switches the standalone Flyout ("control", "apps", or "input") anchored to floatingWin.
func (a *App) ToggleFloatingFlyout(kind string, anchor mygo.Rectangle) {
	if !mygo.App.IsReady() {
		return
	}
	a.post(func() {
		switch kind {
		case "apps", "input":
		default:
			kind = "control"
		}
		a.mu.Lock()
		parent := a.floatingWin
		existing := a.floatingFlyout
		curKind := a.floatingFlyoutKindCur
		suppress := (existing == nil || !existing.IsVisible()) && a.shouldSuppressReopenFlyoutLocked(kind)
		a.mu.Unlock()
		if parent == nil {
			return
		}
		if existing != nil && existing.IsVisible() && curKind == kind {
			a.CloseFloatingFlyout()
			return
		}
		if suppress {
			return
		}
		a.CloseFloatingFlyout()

		var (
			w, h int
			view mygo.Content
		)
		switch kind {
		case "apps":
			w, h = floatingAppsFlyoutW, floatingAppsFlyoutH
			view = ui.View(a.FloatingAppsFlyoutView)
		case "input":
			a.inputNotice.Set("")
			a.inputSubmitting.Set(false)
			a.submittingInput.Store(false)
			w, h = floatingInputFlyoutW, a.initialInputFlyoutHeight()
			view = ui.View(a.FloatingTextInputFlyoutView)
		default:
			kind = "control"
			w, h = floatingControlFlyoutW, floatingControlFlyoutH
			view = ui.View(a.FloatingControlCenterFlyoutView)
		}

		placement := mygo.PlacementBottomStart
		gap := 8
		if a.barDocked.Peek() {
			placement = mygo.PlacementBottom
			gap = 6
		}

		fly := mygo.NewFlyout(mygo.FlyoutOptions{
			Parent:    parent,
			Anchor:    anchor,
			Placement: placement,
			Gap:       gap,
			Width:     w,
			Height:    h,
			Focusable: true,
			Shadow:    true,
			Content:   view,
		})
		a.bindFloatingFlyoutLifecycle(fly, kind)
		switch kind {
		case "control":
			switch a.controlCenterTab.Peek() {
			case 1:
				a.RefreshNotificationsAsync()
			case 2:
				a.RefreshBackgroundAppsAsync()
			default:
				a.RefreshQuickStateAsync()
			}
		case "input":
			a.RefreshInputLockStateAsync()
		}
	})
}

// OpenTrayControlCenterFlyout opens the standalone Device Control Center Flyout anchored to the system tray icon.
func (a *App) OpenTrayControlCenterFlyout(tab int, fromMenu bool) {
	if tab >= 0 && tab <= 2 {
		a.post(func() { a.controlCenterTab.Set(tab) })
	}
	a.openTrayFlyout("tray-control", tab, fromMenu)
}

// OpenTrayQuickAppsFlyout opens the standalone Quick Apps Flyout anchored to the system tray icon.
func (a *App) OpenTrayQuickAppsFlyout(fromMenu bool) {
	a.openTrayFlyout("tray-apps", 0, fromMenu)
}

// OpenTrayTextInputFlyout opens the Quick Chinese Input flyout anchored to the system tray icon.
func (a *App) OpenTrayTextInputFlyout(fromMenu bool) {
	a.openTrayFlyout("tray-input", 0, fromMenu)
}

func (a *App) openTrayFlyout(kind string, tab int, fromMenu bool) {
	if !mygo.App.IsReady() {
		return
	}
	a.post(func() {
		a.mu.Lock()
		tray := a.tray
		existing := a.floatingFlyout
		curKind := a.floatingFlyoutKindCur
		suppress := !fromMenu && (existing == nil || !existing.IsVisible()) && a.shouldSuppressReopenFlyoutLocked(kind)
		a.mu.Unlock()

		if tray == nil {
			a.ShowAndFocus()
			if kind == "tray-control" {
				a.OpenControlCenter(tab)
			}
			return
		}
		if !fromMenu && existing != nil && existing.IsVisible() && curKind == kind {
			a.CloseFloatingFlyout()
			return
		}
		if suppress {
			return
		}
		a.CloseFloatingFlyout()

		w, h := floatingControlFlyoutW, floatingControlFlyoutH
		view := ui.View(a.FloatingControlCenterFlyoutView)
		switch kind {
		case "tray-apps":
			w, h = floatingAppsFlyoutW, floatingAppsFlyoutH
			view = ui.View(a.FloatingAppsFlyoutView)
		case "tray-input":
			a.inputNotice.Set("")
			a.inputSubmitting.Set(false)
			a.submittingInput.Store(false)
			w, h = floatingInputFlyoutW, a.initialInputFlyoutHeight()
			view = ui.View(a.FloatingTextInputFlyoutView)
		}

		fly := mygo.NewFlyout(mygo.FlyoutOptions{
			Tray:      tray,
			Placement: mygo.PlacementTop,
			Gap:       8,
			Width:     w,
			Height:    h,
			Focusable: true,
			Shadow:    true,
			Content:   view,
		})
		a.bindFloatingFlyoutLifecycle(fly, kind)
		switch kind {
		case "tray-control":
			switch a.controlCenterTab.Peek() {
			case 1:
				a.RefreshNotificationsAsync()
			case 2:
				a.RefreshBackgroundAppsAsync()
			default:
				a.RefreshQuickStateAsync()
			}
		case "tray-input":
			a.RefreshInputLockStateAsync()
		}
	})
}

func (a *App) bindFloatingFlyoutLifecycle(fly *mygo.Window, kind string) {
	a.mu.Lock()
	a.flyoutSeq++
	a.floatingFlyout = fly
	a.floatingFlyoutKindCur = kind
	a.lastFlyoutClosedAt = time.Time{}
	a.lastFlyoutClosedKind = ""
	a.mu.Unlock()
	a.floatingFlyoutKind.Set(kind)

	if kind == "input" || kind == "tray-input" {
		fly.OnClose(func(e *mygo.CloseEvent) {
			if !a.quitting.Load() && a.inputPinned.Peek() {
				e.PreventDefault()
			}
		})
	}

	fly.OnClosed(func() {
		a.mu.Lock()
		stillCur := a.floatingFlyout == fly
		var seq uint64
		if stillCur {
			a.flyoutSeq++
			seq = a.flyoutSeq
			a.floatingFlyout = nil
			a.floatingFlyoutKindCur = ""
			a.lastFlyoutClosedAt = time.Now()
			a.lastFlyoutClosedKind = kind
		}
		a.mu.Unlock()
		if stillCur {
			a.post(func() {
				a.setFloatingFlyoutKindIfSeq("", seq)
			})
		}
	})
}

// CloseFloatingFlyout closes any currently active standalone Control Center or Quick Apps flyout.
func (a *App) CloseFloatingFlyout() {
	a.mu.Lock()
	fly := a.floatingFlyout
	curKind := a.floatingFlyoutKindCur
	if fly == nil && curKind == "" {
		a.mu.Unlock()
		return
	}
	a.flyoutSeq++
	seq := a.flyoutSeq
	a.floatingFlyout = nil
	a.floatingFlyoutKindCur = ""
	a.mu.Unlock()

	a.post(func() {
		a.setFloatingFlyoutKindIfSeq("", seq)
	})
	if fly != nil {
		fly.Destroy()
	}
}

// DestroyFloatingBar stops docking watchers and closes both any active flyout and the control bar window during exit.
func (a *App) DestroyFloatingBar() {
	a.ensureDockWatcherRunning(false, nil)
	a.CloseFloatingFlyout()
	a.mu.Lock()
	fw := a.floatingWin
	a.floatingWin = nil
	a.floatingWinW = 0
	a.floatingShiftX = 0
	a.floatingResizing = false
	a.mu.Unlock()
	if fw != nil {
		fw.Close()
	}
}

// ApplyGlobalHotkey registers accel system-wide (or unregisters when empty).
func (a *App) ApplyGlobalHotkey(accel string) error {
	clean := strings.TrimSpace(accel)
	a.mu.Lock()
	prev := a.registeredHotkey
	a.mu.Unlock()

	if !mygo.App.IsReady() {
		return nil
	}
	if prev != "" && prev != clean {
		mygo.GlobalShortcut.Unregister(prev)
		a.mu.Lock()
		a.registeredHotkey = ""
		a.mu.Unlock()
	}
	if clean == "" {
		return nil
	}
	if prev == clean && mygo.GlobalShortcut.IsRegistered(clean) {
		return nil
	}
	if err := mygo.GlobalShortcut.Register(clean, a.HandleGlobalHotkey); err != nil {
		return fmt.Errorf("注册全局热键 %s 失败（可能已被其他程序占用）", clean)
	}
	a.mu.Lock()
	a.registeredHotkey = clean
	a.mu.Unlock()
	return nil
}

// UnregisterGlobalShortcuts cleans up any registered OS-level global hotkeys on exit.
func (a *App) UnregisterGlobalShortcuts() {
	a.mu.Lock()
	a.registeredHotkey = ""
	a.mu.Unlock()
	if mygo.App.IsReady() {
		mygo.GlobalShortcut.UnregisterAll()
	}
}

// HandleGlobalHotkey runs when the system-wide shortcut fires.
func (a *App) HandleGlobalHotkey() {
	a.mu.Lock()
	fw := a.floatingWin
	tray := a.tray
	a.mu.Unlock()

	if fw != nil && fw.IsVisible() {
		b := fw.Bounds()
		anchor := mygo.Rectangle{X: 0, Y: 0, Width: max(1, b.Width), Height: max(1, b.Height)}
		a.ToggleFloatingFlyout("apps", anchor)
		return
	}
	if tray != nil {
		a.OpenTrayQuickAppsFlyout(false)
		return
	}
	a.ShowAndFocus()
	a.post(func() {
		if a.searchInput.Valid() {
			a.searchInput.Focus()
		}
	})
}

func (a *App) buildFloatingBarMenu(m *ui.Menu) {
	a.mu.Lock()
	connected := a.lastDevice.State == scrcpy.StateConnected
	mode := normalizeFloatingBarMode(a.cfg.Defaults.FloatingBarMode)
	fw := a.floatingWin
	a.mu.Unlock()

	anchor := mygo.Rectangle{X: 0, Y: 0, Width: 200, Height: floatingBarHeight}
	if fw != nil {
		b := fw.Bounds()
		anchor = mygo.Rectangle{X: 0, Y: 0, Width: max(1, b.Width), Height: max(1, b.Height)}
	}

	m.Item("设备控制中心").Icon(micoSliders).OnClick(func() {
		a.ToggleFloatingFlyout("control", anchor)
	})
	m.Item("快速打开应用...").Icon(micoWindow).OnClick(func() {
		a.ToggleFloatingFlyout("apps", anchor)
	})
	m.Item("快捷中文输入...").Icon(micoKeyboard).OnClick(func() {
		a.ToggleFloatingFlyout("input", anchor)
	})
	m.Item("截屏复制到剪贴板").Icon(micoCamera).Disabled(!connected).OnClick(func() {
		a.CaptureScreenshotToClipboardAsync()
	})
	m.Item("手机文件速取...").Icon(micoFolder).OnClick(func() {
		a.CloseFloatingFlyout()
		a.ShowAndFocus()
		a.OpenPhoneFilesDialog()
	})
	m.Item("打开主窗口").Icon(micoExternalLink).OnClick(func() {
		a.ShowAndFocus()
	})
	m.Separator()
	m.Item("嵌入投屏标题栏（推荐）").Checked(mode == floatingBarModeTitlebar).OnClick(func() {
		_ = a.SetFloatingBarMode(floatingBarModeTitlebar)
	})
	m.Item("桌面自由悬浮").Checked(mode == floatingBarModeFloating).OnClick(func() {
		_ = a.SetFloatingBarMode(floatingBarModeFloating)
	})
	m.Item("关闭控制条").Checked(mode == floatingBarModeOff).OnClick(func() {
		_ = a.SetFloatingBarMode(floatingBarModeOff)
	})
	m.Separator()
	m.Item("重置悬浮条位置").Disabled(mode != floatingBarModeFloating).OnClick(func() {
		a.ResetFloatingBarPosition()
	})
}

// FloatingBarView renders the compact Device Control Center pill in titlebar-docked or desktop-floating mode.
func (a *App) FloatingBarView() {
	c := ui.Current()
	c.SetThemes(appLightTheme, appDarkTheme)
	c.Root().Style(s.Background(s.Transparent))

	a.mu.Lock()
	a.floatingCtx = c
	a.mu.Unlock()

	ui.OnCleanup(func() {
		a.mu.Lock()
		if a.floatingCtx == c {
			a.floatingCtx = nil
		}
		a.mu.Unlock()
	})

	ui.Watch(func() [3]bool {
		return [3]bool{a.barDocked.Get(), a.barHostThemeKnown.Get(), a.barHostDark.Get()}
	}, func(v, _ [3]bool) {
		docked, known, dark := v[0], v[1], v[2]
		if docked && known {
			if dark {
				c.SetTheme(appDarkTheme)
			} else {
				c.SetTheme(appLightTheme)
			}
			return
		}
		c.SetTheme(nil)
	})

	runningCount := ui.NewMemo(func() int {
		return len(a.runningSessions.Get())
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
	wantWidthMemo := ui.NewMemo(func() int {
		dev := a.device.Get()
		qs := a.quickState.Get()
		connected := dev.State == scrcpy.StateConnected
		if a.barDocked.Get() {
			fullW, _ := ComputeTitleBarPillWidths(
				dev.Text,
				connected,
				qs.BatteryKnown,
				qs.BatteryLevel,
				a.dndEnabled.Get(),
				regularNotifCount.Get() > 0,
				runningCount.Get(),
			)
			return fullW
		}
		return ComputeFloatingBarWidthForState(
			dev.Text,
			connected,
			qs.BatteryKnown,
			qs.BatteryLevel,
			a.dndEnabled.Get(),
			regularNotifCount.Get() > 0,
			runningCount.Get(),
		)
	})

	ui.Watch(wantWidthMemo.Get, func(w, _ int) {
		if a.barDocked.Peek() {
			a.SyncFloatingBarVisibility()
			return
		}
		a.resizeFloatingBarWindow(w)
	})

	ui.Show(a.barDocked, func() {
		var pillBtnEl ui.Element
		var inputBtnEl ui.Element
		ui.Row().
			ContextMenu(a.buildFloatingBarMenu).
			Style(
				s.Width(s.Fill),
				s.Height(s.Fill),
				s.Align(s.Center),
				s.Justify(s.Center),
				s.Gap(3),
				s.Background(s.Transparent),
			).
			Children(func() {
				ui.ButtonBase().
					Ref(&pillBtnEl).
					Label("悬浮设备控制中心").
					Style(s.Dynamic(func() s.Attr {
						if a.floatingFlyoutKind.Get() == "control" {
							return dockedControlPillBtnActiveStyle
						}
						return dockedControlPillBtnStyle
					})).
					OnClick(func() {
						a.ToggleFloatingFlyout("control", elementBoundsRect(pillBtnEl))
					}).
					Children(func() {
						a.renderDevicePillBadges(110, false, a.barCompact.Get)

						ui.Show(func() bool { return regularNotifCount.Get() > 0 }, func() {
							ui.Box().Style(
								s.Width(6),
								s.Height(6),
								s.Radius(999),
								s.Background(s.Palette.Accent),
								s.NoShrink(true),
							)
						})

						ui.Show(func() bool { return runningCount.Get() > 1 }, func() {
							ui.Row().Style(
								s.Align(s.Center),
								s.Gap(3),
								s.Padding(1, 5),
								s.Radius(999),
								s.Background(activeBg),
								s.TextColor(activeTxt),
								s.NoShrink(true),
							).Children(func() {
								ui.Box().Style(s.Width(5), s.Height(5), s.Radius(999), s.Background(s.Palette.Success), s.NoShrink(true))
								ui.Text(func() string {
									return fmt.Sprintf("%d", runningCount.Get())
								}).Style(s.FontSize(10.5), s.FontWeight(s.Semibold), s.NoWrap(true))
							})
						})

						ui.Icon(icoChevronDown).Style(s.Width(11), s.Height(11), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
					})

				ui.ButtonBase().
					Ref(&inputBtnEl).
					Label("快捷中文输入").
					Style(s.Dynamic(func() s.Attr {
						if a.floatingFlyoutKind.Get() == "input" {
							return dockedIconBtnActiveStyle
						}
						return dockedIconBtnStyle
					})).
					OnClick(func() {
						a.ToggleFloatingFlyout("input", elementBoundsRect(inputBtnEl))
					}).
					Children(func() {
						ui.Icon(icoKeyboard).Style(s.Width(12), s.Height(12))
					})
			})
	}, func() {
		var pillBtnEl ui.Element
		var inputBtnEl ui.Element
		ui.Row().
			Style(
				s.Width(s.Fill),
				s.Height(s.Fill),
				s.Padding(2),
				s.Align(s.Center),
				s.Justify(s.Center),
			).
			Children(func() {
				ui.Row().
					DragWindow().
					ContextMenu(a.buildFloatingBarMenu).
					Style(
						floatingBarPillStyle,
						s.Height(36),
					).
					Children(func() {
						ui.Box().
							DragWindow().
							Label("拖动悬浮条").
							Style(floatingGripStyle).
							Children(func() {
								ui.Icon(icoGripVertical).Style(s.Width(12), s.Height(12))
							})

						ui.ButtonBase().
							Ref(&pillBtnEl).
							Label("悬浮设备控制中心").
							Style(s.Dynamic(func() s.Attr {
								if a.floatingFlyoutKind.Get() == "control" {
									return floatingControlPillBtnActiveStyle
								}
								return floatingControlPillBtnStyle
							})).
							OnClick(func() {
								a.ToggleFloatingFlyout("control", elementBoundsRect(pillBtnEl))
							}).
							Children(func() {
								a.renderDevicePillBadges(110, false, nil)

								ui.Show(func() bool { return regularNotifCount.Get() > 0 }, func() {
									ui.Box().Style(
										s.Width(6),
										s.Height(6),
										s.Radius(999),
										s.Background(s.Palette.Accent),
										s.NoShrink(true),
									)
								})

								ui.Show(func() bool { return runningCount.Get() > 0 }, func() {
									ui.Row().Style(
										s.Align(s.Center),
										s.Gap(3),
										s.Padding(1, 5),
										s.Radius(999),
										s.Background(activeBg),
										s.TextColor(activeTxt),
										s.NoShrink(true),
									).Children(func() {
										ui.Box().Style(s.Width(5), s.Height(5), s.Radius(999), s.Background(s.Palette.Success), s.NoShrink(true))
										ui.Text(func() string {
											return fmt.Sprintf("%d", runningCount.Get())
										}).Style(s.FontSize(10.5), s.FontWeight(s.Semibold), s.NoWrap(true))
									})
								})

								ui.Icon(icoChevronDown).Style(s.Width(12), s.Height(12), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
							})

						ui.ButtonBase().
							Ref(&inputBtnEl).
							Label("快捷中文输入").
							Style(s.Dynamic(func() s.Attr {
								if a.floatingFlyoutKind.Get() == "input" {
									return floatingIconBtnActiveStyle
								}
								return floatingIconBtnStyle
							})).
							OnClick(func() {
								a.ToggleFloatingFlyout("input", elementBoundsRect(inputBtnEl))
							}).
							Children(func() {
								ui.Icon(icoKeyboard).Style(s.Width(13), s.Height(13))
							})
					})
			})
	})
}

// FloatingControlCenterFlyoutView renders the standalone Device Control Center flyout panel.
func (a *App) FloatingControlCenterFlyoutView() {
	c := ui.Current()
	c.SetThemes(appLightTheme, appDarkTheme)
	c.Root().Style(s.Background(s.Palette.Surface))

	a.mu.Lock()
	a.flyoutCtx = c
	a.flyoutIsInput = false
	a.mu.Unlock()
	ui.OnCleanup(func() {
		a.mu.Lock()
		if a.flyoutCtx == c {
			a.flyoutCtx = nil
			a.flyoutIsInput = false
		}
		a.mu.Unlock()
	})

	configureToastViewport(12)

	ui.Column().Style(
		s.Width(s.Fill),
		s.Height(s.Fill),
		s.Background(s.Palette.Surface),
		s.Padding(12),
		s.Gap(8),
	).Children(func() {
		a.renderControlCenterContent(a.CloseFloatingFlyout)
	})
}

// FloatingAppsFlyoutView renders a lightweight quick-launch app grid flyout for the tray / hotkey / control bar.
func (a *App) FloatingAppsFlyoutView() {
	c := ui.Current()
	c.SetThemes(appLightTheme, appDarkTheme)
	c.Root().Style(s.Background(s.Palette.Surface))

	a.mu.Lock()
	a.flyoutCtx = c
	a.flyoutIsInput = false
	a.mu.Unlock()
	ui.OnCleanup(func() {
		a.mu.Lock()
		if a.flyoutCtx == c {
			a.flyoutCtx = nil
			a.flyoutIsInput = false
		}
		a.mu.Unlock()
	})

	configureToastViewport(12)

	query := ui.NewSignal("")
	filtered := ui.NewMemoFunc(func() []AppCard {
		all := a.cards.Get()
		q := strings.ToLower(strings.TrimSpace(query.Get()))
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
		return slices.Clone(out)
	}, appCardsEqual)

	ui.Column().Style(
		s.Width(s.Fill),
		s.Height(s.Fill),
		s.Background(s.Palette.Surface),
		s.Padding(12),
		s.Gap(8),
	).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6)).Children(func() {
			ui.Text("打开应用").Style(s.FontSize(13), s.FontWeight(s.Semibold), s.NoShrink(true))
			ui.Spacer()
			ui.ButtonBase().
				Label("镜像主屏").
				Tooltip("镜像手机当前主屏").
				Style(s.Of(presetChipStyle, s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(4))).
				OnClick(func() {
					a.CloseFloatingFlyout()
					a.LaunchMainDisplay()
				}).
				Children(func() {
					ui.Icon(icoMonitor).Style(s.Width(11), s.Height(11))
					ui.Text("镜像主屏")
				})
			ui.ButtonBase().
				Label("主窗口").
				Tooltip("打开 ScrcpyApps 主窗口").
				Style(presetChipStyle).
				OnClick(func() {
					a.CloseFloatingFlyout()
					a.ShowAndFocus()
				}).
				Children(func() {
					ui.Text("主窗口")
				})
		})

		ui.SearchField(query).
			Placeholder("搜索应用，回车直接打开...").
			OnSubmit(func() {
				list := filtered.Peek()
				if len(list) > 0 {
					idx := a.cardIndexByKey(list[0].Key)
					if idx < 0 {
						idx = list[0].Index
					}
					a.CloseFloatingFlyout()
					a.LaunchApp(idx, false)
				}
			}).
			Label("快速搜索应用").
			AutoFocus().
			Style(s.Width(s.Fill))

		ui.Show(func() bool { return len(filtered.Get()) == 0 }, func() {
			ui.Column().Style(
				sectionBoxStyle,
				s.Grow(1),
				s.Align(s.Center),
				s.Justify(s.Center),
				s.Gap(8),
				s.Padding(18),
			).Children(func() {
				ui.Icon(icoSearch).Style(s.Width(20), s.Height(20), s.TextColor(s.Palette.TextMuted))
				ui.Text(func() string {
					if len(a.cards.Get()) == 0 {
						return "还没有添加任何应用"
					}
					return "未找到匹配的应用"
				}).Style(s.FontSize(12.5), s.FontWeight(s.Semibold))
				ui.Button("添加应用").Style(smallBtnStyle).OnClick(func() {
					a.CloseFloatingFlyout()
					a.ShowAndFocus()
					a.showAdd.Set(true)
				})
			})
		}, func() {
			ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0)).Children(func() {
				ui.Box().Style(
					s.Width(s.Fill),
					s.Columns(s.Repeat(3, s.Fr(1))),
					s.Gap(7),
				).Children(func() {
					ui.For(filtered, func(card AppCard) string { return card.Key }, func(card AppCard) {
						cardKey := card.Key
						pkg := strings.TrimSpace(card.Entry.Package)
						label := strings.TrimSpace(card.Entry.Name)
						if label == "" {
							label = pkg
						}
						resolveCard := func() AppCard {
							if latest, ok := a.cardByKey(cardKey); ok {
								return latest
							}
							return card
						}

						ui.ButtonBase().
							Label(label).
							Tooltip(label + "\n" + pkg).
							Style(floatingQuickCardStyle).
							OnClick(func() {
								idx := a.cardIndexByKey(cardKey)
								if idx < 0 {
									idx = card.Index
								}
								a.CloseFloatingFlyout()
								a.LaunchApp(idx, false)
							}).
							ContextMenu(func(m *ui.Menu) { a.buildCardMenu(m, resolveCard()) }).
							Children(func() {
								ui.Box().Style(s.Width(38), s.Height(38), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
									if card.Bitmap != nil {
										ui.Box().Style(s.Width(36), s.Height(36), s.Radius(10), s.Overflow(s.Clip)).Children(func() {
											ui.Image(card.Bitmap).Fit(ui.Cover).Style(s.Width(s.Fill), s.Height(s.Fill))
										})
									} else {
										ui.Box().Style(
											s.Width(36),
											s.Height(36),
											s.Radius(10),
											s.Align(s.Center),
											s.Justify(s.Center),
											s.Background(card.BadgeColor),
										).Children(func() {
											ui.Text(card.BadgeText).Style(s.FontSize(13), s.FontWeight(s.Bold), s.TextColor(s.Hex("#ffffff")))
										})
									}
									ui.Show(func() bool { return a.isPackageRunningReactive(pkg) }, func() {
										ui.Box().Style(
											s.Position(s.Absolute),
											s.Top(0),
											s.Right(0),
											s.Width(8),
											s.Height(8),
											s.Radius(999),
											s.Background(s.Palette.Success),
											s.BorderWidth(1.5),
											s.BorderColor(s.Palette.Surface),
										)
									})
								})
								ui.Text(label).Style(s.Width(s.Fill), s.SingleLine(true), s.TextAlign(s.Center), s.FontSize(11.5), s.FontWeight(s.Medium))
							})
					})
				})
			})
		})
	})
}

func (a *App) initialInputFlyoutHeight() int {
	a.mu.Lock()
	_, hasTarget := a.pickActiveInputTargetLocked()
	a.mu.Unlock()
	if hasTarget && a.inputDeviceLocked.Peek() {
		return floatingInputFlyoutWarnH
	}
	return floatingInputFlyoutH
}

func (a *App) resizeInputFlyout(showNotice bool) {
	if !mygo.App.IsReady() {
		return
	}
	a.mu.Lock()
	fly := a.floatingFlyout
	kind := a.floatingFlyoutKindCur
	a.mu.Unlock()
	if fly == nil || (kind != "input" && kind != "tray-input") {
		return
	}
	h := floatingInputFlyoutH
	if showNotice {
		h = floatingInputFlyoutWarnH
	}
	fly.SetSize(floatingInputFlyoutW, h)
}

// FloatingTextInputFlyoutView renders a lightweight Chinese input box that copies and pastes into the active scrcpy window.
func (a *App) FloatingTextInputFlyoutView() {
	c := ui.Current()
	c.SetThemes(appLightTheme, appDarkTheme)
	c.Root().Style(s.Background(s.Palette.Surface))

	a.mu.Lock()
	a.flyoutCtx = c
	a.flyoutIsInput = true
	a.mu.Unlock()
	ui.OnCleanup(func() {
		a.mu.Lock()
		if a.flyoutCtx == c {
			a.flyoutCtx = nil
			a.flyoutIsInput = false
		}
		a.mu.Unlock()
	})

	draft := ui.NewSignal("")
	targetLabelMemo := ui.NewMemo(func() string {
		sessions := a.runningSessions.Get()
		a.mu.Lock()
		prefHWND := a.lastActiveDockHWND
		trackMock := a.trackMockSessions
		a.mu.Unlock()

		var chosen *RunningSession
		for i := range sessions {
			rs := &sessions[i]
			if rs.mockLive && !trackMock {
				continue
			}
			if prefHWND != 0 && rs.HWND == prefHWND {
				chosen = rs
				break
			}
			chosen = rs
		}
		if chosen == nil {
			return "仅复制"
		}
		return "→ " + sessionDisplayLabel(*chosen)
	})

	noticeMemo := ui.NewMemo(func() string {
		if msg := a.inputNotice.Get(); msg != "" {
			return msg
		}
		if a.inputDeviceLocked.Get() && targetLabelMemo.Get() != "仅复制" {
			return "手机已锁屏：英文自动按键输入，粘贴中文需先解锁手机"
		}
		return ""
	})
	hasNoticeMemo := ui.NewMemo(func() bool {
		return noticeMemo.Get() != ""
	})
	ui.Watch(hasNoticeMemo.Get, func(show, _ bool) {
		a.resizeInputFlyout(show)
	})

	var inputEl ui.Element
	refocus := func() {
		if inputEl.Valid() {
			inputEl.Focus()
		}
	}
	submit := func() {
		a.submitTextToActiveScrcpy(draft.Peek(), func() { draft.Set("") }, refocus)
	}

	ui.Shortcut(0, ui.KeyEscape, func() {
		a.CloseFloatingFlyout()
	})

	ui.Column().Style(
		s.Width(s.Fill),
		s.Height(s.Fill),
		s.Background(s.Palette.Surface),
		s.Padding(10, 12),
		s.Gap(8),
	).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6)).Children(func() {
			ui.Icon(icoKeyboard).Style(s.Width(14), s.Height(14), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
			ui.Text("快捷中文输入").Style(s.FontSize(12.5), s.FontWeight(s.Semibold), s.NoShrink(true))
			ui.Text(targetLabelMemo).Style(
				s.Padding(1, 6),
				s.Radius(999),
				s.FontSize(10.5),
				s.NoWrap(true),
				s.MaxWidth(104),
				s.SingleLine(true),
				s.Dynamic(func() s.Attr {
					if targetLabelMemo.Get() == "仅复制" {
						return s.Of(s.Background(surfaceSubtle), s.TextColor(s.Palette.TextMuted))
					}
					return s.Of(s.Background(accentSoftBg), s.TextColor(accentSoftText))
				}),
			)
			ui.Spacer()
			ui.ButtonBase().
				Label("固定快捷输入框").
				Tooltip(func() string {
					if a.inputPinned.Get() {
						return "已固定：按 Enter 发送后保持展开并自动聚焦，可连续输入（点此取消固定）"
					}
					return "固定窗口：开启后按 Enter 发送或点击外部不会自动收起，适合连续输入"
				}).
				Style(
					s.Direction(s.Horizontal),
					s.Align(s.Center),
					s.Gap(3),
					s.Padding(2, 7),
					s.Radius(999),
					s.Cursor(s.CursorPointer),
					s.NoShrink(true),
					s.Dynamic(func() s.Attr {
						if a.inputPinned.Get() {
							return s.Of(s.Background(accentSoftBg), s.TextColor(accentSoftText), s.BorderWidth(1), s.BorderColor(accentSoftBorder))
						}
						return s.Of(s.Background(surfaceSubtle), s.TextColor(s.Palette.TextMuted), s.BorderWidth(1), s.BorderColor(s.Palette.Border))
					}),
				).
				OnClick(func() {
					a.ToggleInputPinned()
					refocus()
				}).
				Children(func() {
					ui.Icon(icoPin).Style(s.Width(11), s.Height(11), s.NoShrink(true))
					ui.Text(func() string {
						if a.inputPinned.Get() {
							return "已固定"
						}
						return "固定"
					}).Style(s.FontSize(10.5), s.FontWeight(s.Semibold), s.NoWrap(true))
				})
			ui.ButtonBase().
				Label("关闭快捷输入").
				Style(iconCloseBtnStyle, s.Width(24), s.Height(24)).
				OnClick(a.CloseFloatingFlyout).
				Children(func() {
					ui.Icon(icoX).Style(s.Width(13), s.Height(13))
				})
		})

		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6)).Children(func() {
			ui.TextInput(draft).
				Placeholder("输入中文，按 Enter 粘贴").
				OnSubmit(submit).
				Label("快捷中文输入框").
				AutoFocus().
				Style(s.Grow(1), s.MinWidth(0)).
				Ref(&inputEl)
			ui.PrimaryButton("粘贴").
				Disabled(func() bool { return a.inputSubmitting.Get() || strings.TrimSpace(draft.Get()) == "" }).
				OnClick(submit)
		})

		ui.Show(hasNoticeMemo, func() {
			ui.Row().Style(
				s.Width(s.Fill),
				s.Padding(6, 8),
				s.Gap(6),
				s.Align(s.Center),
				s.Radius(7),
				s.Background(bannerWarnBg),
				s.BorderWidth(1),
				s.BorderColor(bannerWarnBorder),
			).Children(func() {
				ui.Icon(icoAlertTriangle).Style(s.Width(13), s.Height(13), s.TextColor(bannerWarnText), s.NoShrink(true))
				ui.Text(noticeMemo).Style(
					s.Grow(1),
					s.MinWidth(0),
					s.FontSize(11),
					s.LineHeight(1.35),
					s.TextColor(bannerWarnText),
				)
			})
		})
	})
}
