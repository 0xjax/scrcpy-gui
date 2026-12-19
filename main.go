package main

import (
	_ "embed"
	"log"
	"os"
	"slices"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/0xjax/scrcpy-gui/internal/app"
	"github.com/0xjax/scrcpy-gui/internal/config"
	"github.com/0xjax/scrcpy-gui/internal/paths"
	"github.com/0xjax/scrcpy-gui/internal/scrcpy"
	"github.com/0xjax/scrcpy-gui/internal/selftest"
)

//go:embed resources/icon.png
var appIconPNG []byte

func main() {
	if slices.Contains(os.Args[1:], "--self-test") {
		os.Exit(selftest.Run())
	}

	if mygo.IsDev() {
		mygo.App.SetName("ScrcpyApps Dev")
	} else {
		mygo.App.SetName("ScrcpyApps")
	}

	p := paths.Resolve()
	safeW, safeH, _, hasBounds := scrcpy.TryGetSafeFlexBounds()
	cfg, err := config.LoadWithDefaultDisplay(p, scrcpy.RecommendedDefaultDisplay(safeW, safeH, hasBounds))
	if err != nil {
		log.Println("config load warning:", err)
	}

	mygo.Theme.SetSource(app.ToThemeSource(cfg.Defaults.Theme))

	if !mygo.App.RequestSingleInstanceLock() {
		return
	}

	a := app.New(p, cfg, appIconPNG)
	mygo.App.OnSecondInstance(func([]string, string) {
		a.ShowAndFocus()
	})
	mygo.App.OnNotificationClick(a.HandleDesktopNotificationClick)

	mygo.App.OnBeforeQuit(a.HandleBeforeQuit)
	mygo.App.OnQuitCanceled(a.HandleQuitCanceled)
	mygo.App.OnWindowAllClosed(a.HandleWindowAllClosed)
	mygo.App.OnQuit(func() {
		a.UnregisterGlobalShortcuts()
		a.StopAllAudioRelays()
		a.StopKeepUnlocked(false)
		a.DestroyFloatingBar()
		a.StopDeviceMonitor()
		a.CloseMediaSMTC()
		a.DestroyTray()
	})

	mygo.App.WhenReady(func() {
		win := mygo.NewWindow(mygo.WindowOptions{
			Title:          "ScrcpyApps",
			Width:          900,
			Height:         760,
			MinWidth:       680,
			MinHeight:      580,
			TitleBarStyle:  mygo.TitleBarHidden,
			TitleBarHeight: 44,
			Vibrancy:       mygo.VibrancyMica,
			StateKey:       "main-v3",
			Content:        ui.View(a.View),
		})

		a.AttachWindow(win)
		a.InitTray(appIconPNG)
		a.SyncFloatingBarVisibility()
		if err := a.ApplyGlobalHotkey(cfg.Defaults.GlobalHotkey); err != nil {
			log.Println("global hotkey warning:", err)
		}
		a.StartDeviceMonitor()
		a.RefreshDeviceAsync(true)
	})

	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
