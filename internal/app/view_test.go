package app

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/0xjax/scrcpy-gui/internal/config"
	"github.com/0xjax/scrcpy-gui/internal/paths"
	"github.com/0xjax/scrcpy-gui/internal/scrcpy"
)

func newTestApp(t *testing.T) (*App, *paths.Paths) {
	t.Helper()
	tmp := t.TempDir()
	p := paths.NewForRoot(tmp)

	v51 := filepath.Join(p.RuntimeDir(), "v5.1")
	if err := os.MkdirAll(v51, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(v51, "scrcpy.exe"), []byte("exe"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p.ActiveRuntimeFile(), []byte("v5.1\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg := &config.AppConfig{
		Defaults: config.DefaultDefaults(),
		Apps: []config.AppEntry{
			{Name: "Settings", Package: "com.android.settings"},
			{Name: "WeChat", Package: "com.tencent.mm", NoAudio: true},
		},
	}
	if err := config.Save(p, cfg); err != nil {
		t.Fatal(err)
	}

	a := New(p, cfg, nil)
	a.disableNativeLaunch = true
	a.disableDeviceActions = true
	a.startMenuShortcutPathOverride = filepath.Join(t.TempDir(), "ScrcpyApps.lnk")
	return a, p
}

func assertNoViewBugs(t *testing.T, tt *ui.Tester) {
	t.Helper()
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked reads: %v", u)
	}
	if ow := tt.OwnedWrites(); len(ow) > 0 {
		t.Errorf("owned writes: %v", ow)
	}
	if dm := tt.DisposedMemos(); len(dm) > 0 {
		t.Errorf("disposed memos: %v", dm)
	}
	if se := tt.StaticEffects(); len(se) > 0 {
		t.Errorf("static effects: %v", se)
	}
}

func TestNativeViewLightAndDark(t *testing.T) {
	for _, dark := range []bool{false, true} {
		a, _ := newTestApp(t)
		tt := ui.NewTesterWith(a.View, 760, 560, ui.TesterOptions{Dark: dark})
		t.Cleanup(tt.Close)
		tt.SetTitleBar(ui.TitleBar{Height: 44, Right: 138, Bottom: 44})

		if !tt.HasText("WeChat") || !tt.HasText("Settings") {
			t.Fatalf("dark=%v: missing app cards in %q", dark, tt.Texts())
		}
		if !tt.HasText("scrcpy v5.1") {
			t.Fatalf("dark=%v: missing active version button in %q", dark, tt.Texts())
		}
		searchRect, okSearch := tt.Find("搜索已添加应用")
		addRect, okAdd := tt.Find("+ 添加")
		if !okSearch || !okAdd {
			t.Fatalf("dark=%v: expected action bar controls found, search=%v add=%v", dark, okSearch, okAdd)
		}
		leftInset := searchRect.X
		rightInset := 760 - (addRect.X + addRect.W)
		if leftInset < 20 || rightInset < 20 || leftInset-rightInset > 1.5 || rightInset-leftInset > 1.5 {
			t.Fatalf("dark=%v: expected symmetric workspace horizontal margins (leftInset=%.1f rightInset=%.1f, search=%+v add=%+v)",
				dark, leftInset, rightInset, searchRect, addRect)
		}
		if tt.HasText("拖入图片换图标") || !tt.HasText("拖入文件发往手机") {
			t.Fatalf("dark=%v: expected updated default footer tip, got %q", dark, tt.Texts())
		}
		if err := tt.Click("WeChat"); err != nil {
			t.Fatalf("dark=%v: click WeChat failed: %v", dark, err)
		}
		if !tt.HasText("已启动 WeChat") {
			t.Fatalf("dark=%v: expected footer tip after launching WeChat, got %q", dark, tt.Texts())
		}
		assertNoViewBugs(t, tt)
	}
}

func TestCardContextMenuAndEditPersist(t *testing.T) {
	a, p := newTestApp(t)
	safeW, safeH, _, hasBounds := scrcpy.TryGetSafeFlexBounds()
	tt := ui.NewTester(a.View, 760, 560)
	t.Cleanup(tt.Close)

	if err := tt.RightClick("WeChat"); err != nil {
		t.Fatalf("RightClick WeChat failed: %v", err)
	}
	if err := tt.ChooseMenuItem("编辑应用..."); err != nil {
		t.Fatalf("ChooseMenuItem failed: %v", err)
	}
	if !tt.HasText("编辑应用 - WeChat") {
		t.Fatalf("expected Edit dialog open, texts=%q", tt.Texts())
	}

	if err := tt.Click("显示名称"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("微信")
	if tt.HasText("5:9 手机") {
		t.Fatalf("expected Edit display controls collapsed in 跟随全局 mode, texts=%q", tt.Texts())
	}
	if err := tt.Click("自定义"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("5:9 手机"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("保存"); err != nil {
		t.Fatal(err)
	}

	if !tt.HasText("微信") {
		t.Fatalf("expected updated card label 微信, got %q", tt.Texts())
	}
	loaded, err := config.Load(p)
	if err != nil {
		t.Fatal(err)
	}
	seed := config.DefaultDisplay
	if hasBounds {
		if defSpec, defOK := scrcpy.ParseDisplaySpec(seed); defOK && (defSpec.Width > safeW || defSpec.Height > safeH) {
			seed = scrcpy.ApplyDisplayRatioInBounds("", defSpec.Width, defSpec.Height, safeW, safeH, scrcpy.DefaultWindowScale, defSpec.DPI)
		}
	}
	wantDisp := scrcpy.ApplyDisplayRatioInBounds(seed, 600, 1080, safeW, safeH, scrcpy.DefaultWindowScale, scrcpy.DefaultDisplayDPI)
	spec, ok := scrcpy.ParseDisplaySpec(loaded.Apps[1].Display)
	if loaded.Apps[1].Name != "微信" || loaded.Apps[1].Display != wantDisp || !ok || spec.DPI != scrcpy.DefaultDisplayDPI || spec.Width >= spec.Height {
		t.Fatalf("expected persisted name 微信 and portrait display %q, got name=%q display=%q", wantDisp, loaded.Apps[1].Name, loaded.Apps[1].Display)
	}
	if hasBounds && (spec.Width > safeW || spec.Height > safeH) {
		t.Fatalf("expected edited display within safe bounds %dx%d, got %+v", safeW, safeH, spec)
	}
	if cards := a.cards.Peek(); len(cards) < 2 || !cards[1].IsPortrait {
		t.Fatalf("expected updated card to be marked portrait, got %+v", cards)
	}
	assertNoViewBugs(t, tt)
}

func TestSettingsAndAddDialogsAndRuntimeView(t *testing.T) {
	a, p := newTestApp(t)
	safeW, safeH, _, _ := scrcpy.TryGetSafeFlexBounds()
	tt := ui.NewTester(a.View, 760, 560)
	t.Cleanup(tt.Close)

	// Settings dialog + tab navigation + orthogonal preset chips
	if err := tt.Click("设置"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("全局默认设置") {
		t.Fatalf("expected settings dialog, got %q", tt.Texts())
	}
	if err := tt.Click("画面与窗口"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("4:5 平板"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("65%"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("175%"); err != nil {
		t.Fatal(err)
	}
	tt.Scroll(ui.Point{X: 380, Y: 300}, 0, 120)
	if err := tt.Click("12M (均衡)"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("保存"); err != nil {
		t.Fatal(err)
	}
	if tt.HasText("全局默认设置") {
		t.Fatal("expected settings dialog to close after save")
	}

	loadedAfterSettings, err := config.Load(p)
	if err != nil {
		t.Fatal(err)
	}
	wantDisplay := scrcpy.SetDisplayDPI(
		scrcpy.SetDisplayWindowScale(
			scrcpy.ApplyDisplayRatioInBounds(config.DefaultDisplay, 960, 1200, safeW, safeH, scrcpy.DefaultWindowScale, scrcpy.DefaultDisplayDPI),
			0.65, safeW, safeH, config.DefaultDisplay,
		),
		280, config.DefaultDisplay,
	)
	if loadedAfterSettings.Defaults.Display != wantDisplay || loadedAfterSettings.Defaults.Bitrate != "12M" {
		t.Fatalf("expected preset chip values saved, got display=%q (want %q) bitrate=%q",
			loadedAfterSettings.Defaults.Display, wantDisplay, loadedAfterSettings.Defaults.Bitrate)
	}

	// Add App dialog (manual package entry)
	if err := tt.Click("+ 添加"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("添加手机应用") {
		t.Fatalf("expected Add dialog, got %q", tt.Texts())
	}
	if err := tt.Click("显示名称"); err != nil {
		t.Fatal(err)
	}
	tt.Type("Alipay")
	// Add button stays disabled until package name is entered
	_ = tt.Click("添加")
	if !tt.HasText("添加手机应用") {
		t.Fatal("expected Add dialog to remain open while package is empty")
	}
	if err := tt.Click("应用包名"); err != nil {
		t.Fatal(err)
	}
	tt.Type("com.eg.android.AlipayGphone")
	if err := tt.Click("添加"); err != nil {
		t.Fatal(err)
	}

	if !tt.HasText("Alipay") {
		t.Fatalf("expected newly added Alipay card, texts=%q", tt.Texts())
	}
	loaded, err := config.Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Apps) != 3 || loaded.Apps[2].Package != "com.eg.android.AlipayGphone" {
		t.Fatalf("unexpected persisted apps: %+v", loaded.Apps)
	}

	// Runtime manager dialog
	if err := tt.Click("scrcpy v5.1"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("当前启用：v5.1") {
		t.Fatalf("expected active runtime row in modal, texts=%q", tt.Texts())
	}
	if err := tt.Click("关闭版本管理窗口"); err != nil {
		t.Fatal(err)
	}

	assertNoViewBugs(t, tt)
}

func TestDisplayQuickControlsComposition(t *testing.T) {
	a, p := newTestApp(t)
	safeW, safeH, _, hasBounds := scrcpy.TryGetSafeFlexBounds()
	tt := ui.NewTester(a.View, 760, 560)
	t.Cleanup(tt.Close)

	saveSettingsDisplay := func(clicks ...string) scrcpy.DisplaySpec {
		t.Helper()
		if err := tt.Click("设置"); err != nil {
			t.Fatal(err)
		}
		if err := tt.Click("画面与窗口"); err != nil {
			t.Fatal(err)
		}
		if !tt.HasText("逻辑") || !tt.HasText("dp") || (!tt.HasText("占桌面") && !tt.HasText("超屏将缩至")) {
			t.Fatalf("expected live dp and desktop scale readout in settings display tab, texts=%q", tt.Texts())
		}
		for _, lbl := range clicks {
			if err := tt.Click(lbl); err != nil {
				t.Fatalf("click %q failed: %v", lbl, err)
			}
		}
		if err := tt.Click("保存"); err != nil {
			t.Fatal(err)
		}
		loaded, err := config.Load(p)
		if err != nil {
			t.Fatal(err)
		}
		spec, ok := scrcpy.ParseDisplaySpec(loaded.Defaults.Display)
		if !ok {
			t.Fatalf("failed to parse saved display %q", loaded.Defaults.Display)
		}
		return spec
	}

	// 1. Window scale tiers strictly increase physical pixel size while keeping DPI unchanged
	s65 := saveSettingsDisplay("1:1 方形", "65%")
	s80 := saveSettingsDisplay("80%")
	s90 := saveSettingsDisplay("90% 推荐")
	s100 := saveSettingsDisplay("100%")
	if !(s65.Width < s80.Width && s80.Width < s90.Width && s90.Width < s100.Width &&
		s65.Height < s80.Height && s80.Height < s90.Height && s90.Height < s100.Height) {
		t.Fatalf("expected window tiers strictly increasing: 65%%=%+v 80%%=%+v 90%%=%+v 100%%=%+v", s65, s80, s90, s100)
	}
	if s65.DPI != s80.DPI || s80.DPI != s90.DPI || s90.DPI != s100.DPI {
		t.Fatalf("expected window tier changes to preserve DPI: 65%%=%d 80%%=%d 90%%=%d 100%%=%d", s65.DPI, s80.DPI, s90.DPI, s100.DPI)
	}
	if hasBounds && (s100.Width > safeW || s100.Height > safeH) {
		t.Fatalf("expected 100%% tier within safe bounds %dx%d, got %+v", safeW, safeH, s100)
	}

	// 2. DPI presets & stepping change only DPI while keeping physical pixel width/height identical
	s280 := saveSettingsDisplay("175%")
	if s280.Width != s100.Width || s280.Height != s100.Height || s280.DPI != 280 {
		t.Fatalf("expected DPI 280 to keep size %dx%d unchanged, got %+v", s100.Width, s100.Height, s280)
	}
	s300 := saveSettingsDisplay("DPI +20")
	if s300.Width != s100.Width || s300.Height != s100.Height || s300.DPI != 300 {
		t.Fatalf("expected +20 DPI to keep size unchanged and set 300, got %+v", s300)
	}
	s280Again := saveSettingsDisplay("DPI -20")
	if s280Again.Width != s100.Width || s280Again.Height != s100.Height || s280Again.DPI != 280 {
		t.Fatalf("expected -20 DPI to keep size unchanged and set 280, got %+v", s280Again)
	}

	// 3. Switching ratio preserves both active window scale (65%) and custom DPI (280)
	_ = saveSettingsDisplay("65%")
	sPortrait := saveSettingsDisplay("5:9 手机")
	if sPortrait.DPI != 280 || sPortrait.Width >= sPortrait.Height {
		t.Fatalf("expected ratio switch to preserve DPI=280 and switch to portrait, got %+v", sPortrait)
	}
	if !scrcpy.DisplayMatchesWindowScale(sPortrait.Format(), 0.65, safeW, safeH) {
		t.Fatalf("expected ratio switch to preserve ~65%% window scale, got %+v", sPortrait)
	}

	// 4. Reset restores Settings to recommended 2:3 90%-height 200-DPI default and Edit dialog collapses to follow-global ("")
	sReset := saveSettingsDisplay("恢复默认")
	wantReset := scrcpy.RecommendedDefaultDisplay(safeW, safeH, hasBounds)
	if sReset.Format() != wantReset || !scrcpy.DisplayMatchesRatio(sReset.Format(), 2, 3) || sReset.DPI != 200 {
		t.Fatalf("expected Settings 恢复默认 -> %q (2:3, 200 DPI), got %q", wantReset, sReset.Format())
	}
	if hasBounds && safeH <= scrcpy.MaxDefaultDisplayHeight && !scrcpy.DisplayMatchesWindowScale(sReset.Format(), scrcpy.DefaultWindowScale, safeW, safeH) {
		t.Fatalf("expected Settings 恢复默认 to use ~90%% scale, got %q", sReset.Format())
	}

	if err := tt.RightClick("WeChat"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("编辑应用..."); err != nil {
		t.Fatal(err)
	}
	if _, hasReset := tt.Find("恢复默认"); hasReset {
		t.Fatal("did not expect duplicate 恢复默认 button in Edit dialog")
	}
	if tt.HasText("5:9 手机") {
		t.Fatalf("expected Edit display controls collapsed in default 跟随全局 mode, texts=%q", tt.Texts())
	}
	if err := tt.Click("自定义"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("5:9 手机") {
		t.Fatalf("expected Edit display controls visible after clicking 自定义, texts=%q", tt.Texts())
	}
	if err := tt.Click("5:9 手机"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("跟随全局"); err != nil {
		t.Fatal(err)
	}
	if tt.HasText("5:9 手机") {
		t.Fatalf("expected Edit display controls collapsed again after clicking 跟随全局, texts=%q", tt.Texts())
	}
	if err := tt.Click("保存"); err != nil {
		t.Fatal(err)
	}
	loaded, err := config.Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Apps[1].Display != "" {
		t.Fatalf("expected Edit dialog 跟随全局 to persist empty follow-global Display, got %q", loaded.Apps[1].Display)
	}

	assertNoViewBugs(t, tt)
}

func TestSettingsScreenOffAndKeepActivePersist(t *testing.T) {
	a, p := newTestApp(t)
	tt := ui.NewTester(a.View, 760, 560)
	t.Cleanup(tt.Close)

	if err := tt.Click("设置"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("电源与输入"); err != nil {
		t.Fatal(err)
	}
	if tt.HasText("防锁屏兜底 3 小时") {
		t.Fatalf("expected redundant settings info banner removed, texts=%q", tt.Texts())
	}
	if tt.HasText("关闭窗口时熄灭手机屏幕") {
		t.Fatalf("expected global power-off-on-close toggle removed from settings, texts=%q", tt.Texts())
	}
	if err := tt.Click("启动投屏时自动息屏"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("保存"); err != nil {
		t.Fatal(err)
	}

	loaded, err := config.Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if !loaded.Defaults.KeepActive || !loaded.Defaults.TurnScreenOff {
		t.Fatalf("expected screen-off/keep-active defaults saved, got %+v", loaded.Defaults)
	}
	if !a.turnScreenOff.Peek() {
		t.Fatal("expected toolbar turnScreenOff signal synced after save")
	}
	assertNoViewBugs(t, tt)
}

func TestDeviceMenuAndQuickActions(t *testing.T) {
	a, _ := newTestApp(t)
	mockSt := scrcpy.DeviceStatus{
		State: scrcpy.StateConnected,
		Text:  "Phone A · 2台",
		Devices: []scrcpy.ConnectedDevice{
			{Serial: "USB0001", State: "device", Model: "Phone A", IsWireless: false, Label: "Phone A · USB"},
			{Serial: "192.168.1.50:34023", State: "device", Model: "Phone B", IsWireless: true, Label: "Phone B · 无线"},
		},
		SelectedSerial: "USB0001",
	}
	a.mu.Lock()
	resolved := a.resolveDeviceStatusLocked(mockSt)
	a.mu.Unlock()
	a.device.Set(resolved)

	tt := ui.NewTester(a.View, 760, 560)
	t.Cleanup(tt.Close)

	// Open Device Control Center popover & switch target device
	if err := tt.Click("设备连接与快捷控制"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("设备控制中心") {
		t.Fatalf("expected Device Control Center popover open, texts=%q", tt.Texts())
	}
	if err := tt.Click("Phone B · 无线"); err != nil {
		t.Fatal(err)
	}
	if a.SelectedSerial() != "192.168.1.50:34023" {
		t.Fatalf("expected SelectedSerial switched, got %q", a.SelectedSerial())
	}
	if !tt.HasText("已切换目标设备：Phone B · 无线") {
		t.Fatalf("expected device switch footer, texts=%q", tt.Texts())
	}

	// Toggle DND on and verify popover stays open, then toggle off
	if err := tt.Click("设备连接与快捷控制"); err != nil {
		t.Fatal(err)
	}
	if _, hasMainNotif := tt.Find("主屏通知"); hasMainNotif {
		t.Fatalf("did not expect duplicate 主屏通知 button on Control Center Tab 0, texts=%q", tt.Texts())
	}
	tt.Scroll(ui.Point{X: 220, Y: 280}, 0, 200)
	if err := tt.Click("勿扰模式"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("已开启手机勿扰模式") || !tt.HasText("已开启") {
		t.Fatalf("expected DND on feedback and open popover, texts=%q", tt.Texts())
	}
	if err := tt.Click("勿扰模式"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("已关闭手机勿扰模式") || !tt.HasText("已关闭") {
		t.Fatalf("expected DND off feedback, texts=%q", tt.Texts())
	}

	// Sleep device (keeps popover open)
	tt.Scroll(ui.Point{X: 220, Y: 280}, 0, -200)
	if err := tt.Click("立即锁屏休眠"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("已发送锁屏休眠指令") {
		t.Fatalf("expected sleep footer, texts=%q", tt.Texts())
	}

	// Notifications via Tab 1 "主屏展开通知" (closes popover)
	if err := tt.Click("通知"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("主屏展开通知"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("已打开主屏并展开通知栏") {
		t.Fatalf("expected notifications footer, texts=%q", tt.Texts())
	}
	if tt.HasText("设备控制中心") {
		t.Fatal("expected popover closed after launching notifications")
	}

	// Quick Settings (reopen popover and switch back to Tab 0)
	if err := tt.Click("设备连接与快捷控制"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("快捷控制"); err != nil {
		t.Fatal(err)
	}
	tt.Scroll(ui.Point{X: 220, Y: 280}, 0, 120)
	if err := tt.Click("快捷设置"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("已打开主屏并展开快捷设置") {
		t.Fatalf("expected quick settings footer, texts=%q", tt.Texts())
	}

	// Control Center should NOT duplicate the Wireless dialog entry; open it via titlebar instead.
	if err := tt.Click("设备连接与快捷控制"); err != nil {
		t.Fatal(err)
	}
	if tt.HasText("无线配对") {
		t.Fatalf("did not expect redundant 无线配对 button inside Control Center, texts=%q", tt.Texts())
	}
	if err := tt.Click("设备连接与快捷控制"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("无线连接"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("无线连接与配对") {
		t.Fatalf("expected wireless dialog open, texts=%q", tt.Texts())
	}
	if tt.HasText("设备控制中心") {
		t.Fatal("expected popover closed when opening wireless dialog")
	}
	if err := tt.Click("连接"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("请输入设备 IP 与端口。") {
		t.Fatalf("expected empty address error, texts=%q", tt.Texts())
	}
	if err := tt.Click("无线连接地址"); err != nil {
		t.Fatal(err)
	}
	tt.Type("bad addr")
	if err := tt.Click("连接"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("无线地址包含非法字符。") {
		t.Fatalf("expected invalid address error, texts=%q", tt.Texts())
	}
	if err := tt.Click("关闭"); err != nil {
		t.Fatal(err)
	}
	if tt.HasText("无线连接与配对") {
		t.Fatal("expected wireless dialog to close")
	}

	assertNoViewBugs(t, tt)
}

func TestMultiDeviceSubtitleAndConnectedMDNSState(t *testing.T) {
	a, _ := newTestApp(t)
	mockSt := scrcpy.DeviceStatus{
		State: scrcpy.StateConnected,
		Devices: []scrcpy.ConnectedDevice{
			{
				Serial:     "192.168.15.100:5555",
				State:      "device",
				Model:      "V2507A",
				IsWireless: true,
				Label:      "V2507A · 无线",
			},
			{
				Serial:     "adb-10AF9P0L2C0057C-vKLRMG._adb-tls-connect._tcp",
				State:      "device",
				Model:      "V2507A",
				IsWireless: true,
				Label:      "V2507A · 无线",
				Address:    "192.168.15.234:42521",
			},
		},
		SelectedSerial: "192.168.15.100:5555",
		MDNSServices: []scrcpy.MDNSService{
			{
				Name:    "adb-10AF9P0L2C0057C-vKLRMG",
				Type:    "_adb-tls-connect._tcp",
				Address: "192.168.15.234:42521",
			},
			{
				Name:    "adb-OTHER002-abc123",
				Type:    "_adb-tls-connect._tcp",
				Address: "192.168.15.200:41111",
			},
		},
	}
	a.mu.Lock()
	resolved := a.resolveDeviceStatusLocked(mockSt)
	a.mu.Unlock()
	a.device.Set(resolved)

	tt := ui.NewTester(a.View, 760, 560)
	t.Cleanup(tt.Close)

	// Open Device Control Center and verify secondary identifiers disambiguate identical model labels
	if err := tt.Click("设备连接与快捷控制"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("192.168.15.100:5555") || !tt.HasText("192.168.15.234:42521") {
		t.Fatalf("expected both device subtitles rendered, texts=%q", tt.Texts())
	}
	if err := tt.Click("192.168.15.234:42521"); err != nil {
		t.Fatalf("failed to click second device by subtitle: %v", err)
	}
	if got := a.SelectedSerial(); got != "adb-10AF9P0L2C0057C-vKLRMG._adb-tls-connect._tcp" {
		t.Fatalf("expected SelectedSerial switched to mDNS transport, got %q", got)
	}

	// Open Wireless Dialog and verify connected vs unconnected mDNS button state
	if err := tt.Click("无线连接"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("无线连接与配对") {
		t.Fatalf("expected wireless dialog open, texts=%q", tt.Texts())
	}
	if !tt.HasExactText("已连接") || !tt.HasExactText("连接") {
		t.Fatalf("expected both connected and connectable mDNS actions, texts=%q", tt.Texts())
	}
	if err := tt.Click("关闭"); err != nil {
		t.Fatal(err)
	}

	assertNoViewBugs(t, tt)
}

func TestMirrorSplitMenuAndCardScreenOffLaunch(t *testing.T) {
	a, _ := newTestApp(t)
	tt := ui.NewTester(a.View, 760, 560)
	t.Cleanup(tt.Close)

	if err := tt.Click("主屏与通知快捷操作"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("息屏镜像主屏"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("已启动 手机主屏") {
		t.Fatalf("expected mirror launch footer, texts=%q", tt.Texts())
	}

	if err := tt.RightClick("WeChat"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("息屏启动"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("已启动 WeChat") {
		t.Fatalf("expected WeChat launch footer, texts=%q", tt.Texts())
	}

	assertNoViewBugs(t, tt)
}

func TestSettingsStartMenuShortcutToggle(t *testing.T) {
	a, _ := newTestApp(t)
	tt := ui.NewTester(a.View, 760, 560)
	t.Cleanup(tt.Close)

	if err := tt.Click("设置"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("未添加 · 支持 Windows 搜索") {
		t.Fatalf("expected shortcut missing text, texts=%q", tt.Texts())
	}
	if err := tt.Click("添加到开始菜单"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("已添加") || !tt.HasText("更新快捷方式") {
		t.Fatalf("expected shortcut installed state, texts=%q", tt.Texts())
	}
	if !a.StartMenuShortcutExists() {
		t.Fatal("expected shortcut file created on disk")
	}

	if err := tt.Click("移除"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("未添加 · 支持 Windows 搜索") {
		t.Fatalf("expected shortcut removed state, texts=%q", tt.Texts())
	}
	if a.StartMenuShortcutExists() {
		t.Fatal("expected shortcut file removed from disk")
	}

	if err := tt.Click("取消"); err != nil {
		t.Fatal(err)
	}
	assertNoViewBugs(t, tt)
}

func TestTitleBarVibrancyAndThemeCycle(t *testing.T) {
	a, p := newTestApp(t)
	tt := ui.NewTester(a.View, 760, 560)
	t.Cleanup(tt.Close)

	tt.SetTitleBar(ui.TitleBar{Height: 44, Right: 138, Bottom: 44})
	tt.SetVibrancy(true)
	pillRect, pillOK := tt.Find("设备连接与快捷控制")
	tasksRect, tasksOK := tt.Find("任务与后台")
	if !pillOK || !tasksOK {
		t.Fatalf("expected titlebar pill and tasks button found, pill=%v tasks=%v", pillOK, tasksOK)
	}
	spacerX := (pillRect.X + pillRect.W + tasksRect.X) / 2
	if !tt.DragRegionAt(ui.Point{X: spacerX, Y: 22}) {
		t.Fatalf("expected empty titlebar region at x=%.1f to be draggable", spacerX)
	}
	if tt.DragRegionAt(pillRect.Center()) {
		t.Fatal("expected device pill not to trigger window drag")
	}

	tt.SetVibrancy(false)
	if _, hasThemeBtn := tt.Find("切换主题"); hasThemeBtn {
		t.Fatal("did not expect 切换主题 button on titlebar")
	}

	wantSeq := []struct {
		label string
		want  string
	}{
		{"浅色", "light"},
		{"深色", "dark"},
		{"跟随系统", "system"},
	}
	for _, tc := range wantSeq {
		if err := tt.Click("设置"); err != nil {
			t.Fatal(err)
		}
		if err := tt.Click(tc.label); err != nil {
			t.Fatalf("click theme %q failed: %v", tc.label, err)
		}
		if err := tt.Click("保存"); err != nil {
			t.Fatal(err)
		}
		if got := a.themeMode.Peek(); got != tc.want {
			t.Fatalf("expected themeMode %q, got %q", tc.want, got)
		}
		loaded, err := config.Load(p)
		if err != nil {
			t.Fatal(err)
		}
		if loaded.Defaults.Theme != tc.want {
			t.Fatalf("expected persisted theme %q, got %q", tc.want, loaded.Defaults.Theme)
		}
	}

	for _, want := range []string{"light", "dark", "system"} {
		if err := a.CycleTheme(); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if got := a.themeMode.Peek(); got != want {
			t.Fatalf("expected CycleTheme themeMode %q, got %q", want, got)
		}
	}

	assertNoViewBugs(t, tt)
}

func TestSearchFilterAndScreenOffToolbarToggle(t *testing.T) {
	a, _ := newTestApp(t)
	tt := ui.NewTester(a.View, 760, 560)
	t.Cleanup(tt.Close)

	// Focus search with Ctrl+K and filter
	tt.Key(ui.Cmd, ui.KeyK)
	tt.Type("wec")
	if !tt.HasText("WeChat") || tt.HasText("Settings") {
		t.Fatalf("expected only WeChat shown while filtering 'wec', texts=%q", tt.Texts())
	}
	if !tt.HasText("1 / 2") {
		t.Fatalf("expected filtered count 1 / 2, texts=%q", tt.Texts())
	}

	// Empty search state + clear button
	tt.Type("zzzz")
	if !tt.HasText("未找到匹配的应用") {
		t.Fatalf("expected empty search state, texts=%q", tt.Texts())
	}
	if err := tt.Click("清空搜索"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("Settings") || !tt.HasText("WeChat") {
		t.Fatalf("expected all cards restored after clearing search, texts=%q", tt.Texts())
	}

	// Escape clears search when non-empty
	tt.Key(ui.Cmd, ui.KeyK)
	tt.Type("set")
	if tt.HasText("WeChat") {
		t.Fatalf("expected WeChat filtered out for 'set', texts=%q", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	if !tt.HasText("WeChat") || !tt.HasText("Settings") {
		t.Fatalf("expected Escape to clear search filter, texts=%q", tt.Texts())
	}

	// Disconnected device disables immediate physical screen-off toggle
	_ = tt.Click("手机息屏")
	if a.physicalScreenOff.Peek() {
		t.Fatal("expected physicalScreenOff to remain false when disconnected")
	}

	// Connect mock device and test physical screen-off/on toggle + error rollback
	var (
		powerMu    sync.Mutex
		powerCalls []bool
		powerErr   error
	)
	a.setPhysicalDisplayPowerHook = func(_ context.Context, serial string, screenOff bool) error {
		powerMu.Lock()
		powerCalls = append(powerCalls, screenOff)
		err := powerErr
		powerMu.Unlock()
		return err
	}
	a.mu.Lock()
	a.lastDevice = scrcpy.DeviceStatus{
		State:          scrcpy.StateConnected,
		SelectedSerial: "MOCK-SERIAL",
		Devices: []scrcpy.ConnectedDevice{
			{Serial: "MOCK-SERIAL", State: "device", Model: "V2507A", Label: "V2507A · 无线"},
		},
	}
	a.selectedSerial = "MOCK-SERIAL"
	a.mu.Unlock()
	a.device.Set(a.lastDevice)
	tt.Frame()

	waitPowerIdle := func() {
		t.Helper()
		deadline := time.Now().Add(800 * time.Millisecond)
		for time.Now().Before(deadline) {
			tt.Frame()
			if !a.physicalScreenPending.Peek() {
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
		t.Fatal("timed out waiting for physicalScreenPending=false")
	}

	if err := tt.Click("手机息屏"); err != nil {
		t.Fatal(err)
	}
	waitPowerIdle()
	if !a.physicalScreenOff.Peek() {
		t.Fatal("expected physicalScreenOff enabled after toolbar click")
	}

	if err := tt.Click("手机息屏"); err != nil {
		t.Fatal(err)
	}
	waitPowerIdle()
	if a.physicalScreenOff.Peek() {
		t.Fatal("expected physicalScreenOff disabled after second toolbar click")
	}

	powerMu.Lock()
	powerErr = errors.New("display panel unavailable")
	powerMu.Unlock()
	if err := tt.Click("手机息屏"); err != nil {
		t.Fatal(err)
	}
	waitPowerIdle()
	if a.physicalScreenOff.Peek() {
		t.Fatal("expected physicalScreenOff rolled back to false on hook error")
	}
	if a.footerKind.Peek() != "error" {
		t.Fatalf("expected error footer after hook failure, got %q (%q)", a.footerKind.Peek(), a.footerTip.Peek())
	}

	powerMu.Lock()
	gotCalls := slices.Clone(powerCalls)
	powerMu.Unlock()
	if !slices.Equal(gotCalls, []bool{true, false, true}) {
		t.Fatalf("unexpected physical display power calls = %v, want [true false true]", gotCalls)
	}

	assertNoViewBugs(t, tt)
}

func TestDevicePopoverPersistentMediaAndQuickControls(t *testing.T) {
	a, _ := newTestApp(t)
	mockSt := scrcpy.DeviceStatus{
		State: scrcpy.StateConnected,
		Text:  "Pixel 9 Pro · 无线",
		Devices: []scrcpy.ConnectedDevice{
			{Serial: "192.168.1.88:5555", State: "device", Model: "Pixel 9 Pro", IsWireless: true, Label: "Pixel 9 Pro · 无线"},
		},
		SelectedSerial: "192.168.1.88:5555",
	}
	a.mu.Lock()
	resolved := a.resolveDeviceStatusLocked(mockSt)
	a.mu.Unlock()
	a.device.Set(resolved)
	a.applyQuickState(scrcpy.DeviceQuickState{
		BatteryLevel: -1,
		VolumeKnown:  true,
		VolumePct:    80,
		VolumeIndex:  120,
		VolumeMin:    0,
		VolumeMax:    150,
	})

	tt := ui.NewTester(a.View, 760, 560)
	t.Cleanup(tt.Close)

	if err := tt.Click("设备连接与快捷控制"); err != nil {
		t.Fatal(err)
	}
	if tt.HasText("媒体音量") || tt.HasText("投屏音量") || tt.HasText("静音 / 取消静音") ||
		tt.HasText("屏幕亮度") || tt.HasText("自动亮度") || tt.HasText("播放 / 暂停") || tt.HasText("播放/暂停") {
		t.Fatalf("did not expect removed volume/brightness/media controls in Control Center, texts=%q", tt.Texts())
	}
	for _, want := range []string{"物理息屏", "防锁屏", "截屏复制", "息屏镜像", "主屏设置", "锁屏休眠", "勿扰模式", "蓝牙", "省电模式", "自动旋转"} {
		if !tt.HasText(want) {
			t.Fatalf("expected control %q in Control Center, texts=%q", want, tt.Texts())
		}
	}

	if err := tt.Click("勿扰模式"); err != nil {
		t.Fatalf("click 勿扰模式 failed: %v", err)
	}
	if !tt.HasText("已开启手机勿扰模式") {
		t.Fatalf("expected DND toggle feedback, texts=%q", tt.Texts())
	}
	if !tt.HasText("投屏快捷键：Alt+V 粘贴 · Alt+O 息屏 · Alt+N 通知") {
		t.Fatalf("expected popover to remain open after persistent toggle")
	}

	if err := tt.Click("息屏镜像"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("已启动 手机主屏") {
		t.Fatalf("expected main display launch feedback, texts=%q", tt.Texts())
	}
	if tt.HasText("投屏快捷键：Alt+V 粘贴 · Alt+O 息屏 · Alt+N 通知") {
		t.Fatal("expected popover closed after screen-off mirror launch")
	}

	assertNoViewBugs(t, tt)
}

func TestNonMainScreenBridgeControlsAndNotifications(t *testing.T) {
	a, _ := newTestApp(t)
	mockSt := scrcpy.DeviceStatus{
		State: scrcpy.StateConnected,
		Text:  "Phone A · 无线",
		Devices: []scrcpy.ConnectedDevice{
			{Serial: "192.168.1.50:5555", State: "device", Model: "Phone A", IsWireless: true, Label: "Phone A · 无线"},
		},
		SelectedSerial: "192.168.1.50:5555",
	}
	a.mu.Lock()
	resolved := a.resolveDeviceStatusLocked(mockSt)
	a.mu.Unlock()
	a.device.Set(resolved)
	a.applyQuickState(scrcpy.DeviceQuickState{
		BatteryLevel:    63,
		BatteryCharging: true,
		BatteryKnown:    true,
	})
	now := time.Now()
	a.notifications.Set([]scrcpy.DeviceNotification{
		{
			Key:     "k1",
			Package: "com.tencent.mm",
			Title:   "张三",
			Text:    "晚点开会",
			WhenMs:  now.Add(-2 * time.Minute).UnixMilli(),
		},
		{
			Key:     "k2",
			Package: "org.telegram.messenger",
			Title:   "Design Group",
			Text:    "New mockups pushed",
			WhenMs:  now.Add(-8 * time.Minute).UnixMilli(),
		},
		{
			Key:      "k3",
			Package:  "android",
			IsSystem: true,
			Title:    "已开启无线调试",
			Text:     "点击关闭",
			WhenMs:   now.Add(-15 * time.Minute).UnixMilli(),
		},
		{
			Key:       "k4",
			Package:   "com.iqoo.secure",
			IsOngoing: true,
			Title:     "手机管家",
			Text:      "安全防护中",
			WhenMs:    now.Add(-30 * time.Minute).UnixMilli(),
		},
	})

	tt := ui.NewTester(a.View, 760, 560)
	t.Cleanup(tt.Close)

	// Battery telemetry appears in the titlebar pill without mirroring main screen.
	if !tt.HasText("63%") {
		t.Fatalf("expected battery percentage in title bar, texts=%q", tt.Texts())
	}

	// Open Control Center quick controls tab
	if err := tt.Click("设备连接与快捷控制"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("63% · 充电中") {
		t.Fatalf("expected charging battery in popover, texts=%q", tt.Texts())
	}

	toggleChecks := []struct {
		btn  string
		want string
	}{
		{"蓝牙", "已开启手机蓝牙"},
		{"省电模式", "已开启省电模式"},
		{"自动旋转", "已开启自动旋转"},
	}
	for _, tc := range toggleChecks {
		if err := tt.Click(tc.btn); err != nil {
			t.Fatalf("click %q failed: %v", tc.btn, err)
		}
		if !tt.HasText(tc.want) {
			t.Fatalf("expected %q feedback, texts=%q", tc.want, tt.Texts())
		}
		if !tt.HasText("勿扰模式") {
			t.Fatalf("expected popover to stay open after clicking %q", tc.btn)
		}
	}

	// Toggle off, then switch straight to Notifications tab via Ctrl+I
	if err := tt.Click("设备连接与快捷控制"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyI)
	if !tt.HasText("张三") || !tt.HasText("Design Group") || !tt.HasText("常驻 (1)") {
		t.Fatalf("expected regular notifications and ongoing count, texts=%q", tt.Texts())
	}
	if tt.HasText("手机管家") {
		t.Fatalf("expected ongoing notification folded by default, texts=%q", tt.Texts())
	}
	if err := tt.Click("显示或隐藏常驻通知"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("手机管家") {
		t.Fatalf("expected ongoing notification revealed on toggle, texts=%q", tt.Texts())
	}
	if err := tt.Click("显示或隐藏常驻通知"); err != nil {
		t.Fatal(err)
	}

	// Clicking a configured app notification opens it directly in a virtual display (no main-screen mirror)
	if err := tt.Click("WeChat 通知：张三 - 晚点开会"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("已启动 WeChat") || tt.HasText("已打开主屏并展开通知栏") {
		t.Fatalf("expected direct virtual-display launch for WeChat notification, texts=%q", tt.Texts())
	}

	// Clicking an unconfigured user app notification opens it in an ad-hoc virtual display
	if err := tt.Click("手机通知"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Messenger 通知：Design Group - New mockups pushed"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("已启动 Messenger") {
		t.Fatalf("expected direct virtual-display launch for Messenger notification, texts=%q", tt.Texts())
	}

	// Clicking a system notification falls back to main-screen notification shade
	if err := tt.Click("手机通知"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("系统通知 通知：已开启无线调试 - 点击关闭"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("已打开主屏并展开通知栏") {
		t.Fatalf("expected main-screen fallback for system notification, texts=%q", tt.Texts())
	}

	assertNoViewBugs(t, tt)
}

func saveSnapshot(t *testing.T, tt *ui.Tester, dir, name string) {
	t.Helper()
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	img := tt.Image()
	outPath := filepath.Join(dir, name)
	f, err := os.Create(outPath)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
}

func newSnapshotApp(t *testing.T) *App {
	t.Helper()
	tmp := t.TempDir()
	p := paths.NewForRoot(tmp)
	v51 := filepath.Join(p.RuntimeDir(), "v5.1")
	if err := os.MkdirAll(v51, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(v51, "scrcpy.exe"), []byte("exe"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p.ActiveRuntimeFile(), []byte("v5.1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := &config.AppConfig{
		Defaults: config.DefaultDefaults(),
		Apps: []config.AppEntry{
			{Name: "微信", Package: "com.tencent.mm", NoAudio: true},
			{Name: "小红书", Package: "com.xingin.xhs", Display: "600x1000/160"},
			{Name: "哔哩哔哩", Package: "tv.danmaku.bili"},
			{Name: "高德地图", Package: "com.autonavi.minimap", Display: "1920x1200/160"},
			{Name: "飞书", Package: "com.ss.android.lark"},
			{Name: "Settings", Package: "com.android.settings"},
		},
	}
	_ = config.Save(p, cfg)
	a := New(p, cfg, nil)
	a.disableNativeLaunch = true
	a.disableDeviceActions = true
	a.startMenuShortcutPathOverride = filepath.Join(t.TempDir(), "ScrcpyApps.lnk")
	mockSt := scrcpy.DeviceStatus{
		State: scrcpy.StateConnected,
		Text:  "Pixel 9 Pro · 无线",
		Devices: []scrcpy.ConnectedDevice{
			{Serial: "192.168.1.88:5555", State: "device", Model: "Pixel 9 Pro", IsWireless: true, Label: "Pixel 9 Pro · 无线"},
			{Serial: "USB0001", State: "device", Model: "OnePlus 13", IsWireless: false, Label: "OnePlus 13 · USB"},
		},
		SelectedSerial: "192.168.1.88:5555",
	}
	a.mu.Lock()
	resolved := a.resolveDeviceStatusLocked(mockSt)
	a.mu.Unlock()
	a.device.Set(resolved)
	a.applyQuickState(scrcpy.DeviceQuickState{
		BatteryLevel:     68,
		BatteryCharging:  true,
		BatteryKnown:     true,
		BluetoothEnabled: true,
		VolumeKnown:      true,
		VolumePct:        75,
		VolumeIndex:      112,
		VolumeMin:        0,
		VolumeMax:        150,
	})
	now := time.Now()
	a.notifications.Set([]scrcpy.DeviceNotification{
		{
			Key:     "snap-wx",
			Package: "com.tencent.mm",
			Title:   "产品设计群",
			Text:    "晚上 7 点同步新版桌面端交互走查",
			WhenMs:  now.Add(-3 * time.Minute).UnixMilli(),
		},
		{
			Key:     "snap-lark",
			Package: "com.ss.android.lark",
			Title:   "代码评审提醒",
			Text:    "PR #42 已通过 CI 检查，点击查看详情",
			WhenMs:  now.Add(-12 * time.Minute).UnixMilli(),
		},
		{
			Key:       "snap-sec",
			Package:   "com.iqoo.secure",
			IsOngoing: true,
			Title:     "后台安全防护",
			Text:      "正在保护当前设备连接安全",
			WhenMs:    now.Add(-45 * time.Minute).UnixMilli(),
		},
	})
	return a
}

func TestVisualSnapshots(t *testing.T) {
	dir := os.Getenv("SCRCPY_UI_SNAPSHOT_DIR")
	if dir == "" {
		t.Skip("SCRCPY_UI_SNAPSHOT_DIR not set")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}

	// 1. Main Light + TitleBar inset
	{
		a := newSnapshotApp(t)
		tt := ui.NewTesterWith(a.View, 760, 560, ui.TesterOptions{Dark: false})
		tt.SetTitleBar(ui.TitleBar{Height: 44, Right: 138, Bottom: 44})
		saveSnapshot(t, tt, dir, "01-main-light.png")
		tt.Close()
	}

	// 2. Main Dark + screen-off active
	{
		a := newSnapshotApp(t)
		tt := ui.NewTesterWith(a.View, 760, 560, ui.TesterOptions{Dark: true})
		tt.SetTitleBar(ui.TitleBar{Height: 44, Right: 138, Bottom: 44})
		_ = tt.Click("手机息屏")
		saveSnapshot(t, tt, dir, "02-main-dark.png")
		tt.Close()
	}

	// 3. Device Control Center Popover Dark
	{
		a := newSnapshotApp(t)
		a.dndEnabled.Set(true)
		tt := ui.NewTesterWith(a.View, 760, 560, ui.TesterOptions{Dark: true})
		tt.SetTitleBar(ui.TitleBar{Height: 44, Right: 138, Bottom: 44})
		_ = tt.Click("设备连接与快捷控制")
		saveSnapshot(t, tt, dir, "03-popover-dark.png")
		tt.Close()
	}

	// 4. Device Control Center Popover Light
	{
		a := newSnapshotApp(t)
		tt := ui.NewTesterWith(a.View, 760, 560, ui.TesterOptions{Dark: false})
		tt.SetTitleBar(ui.TitleBar{Height: 44, Right: 138, Bottom: 44})
		_ = tt.Click("设备连接与快捷控制")
		saveSnapshot(t, tt, dir, "04-popover-light.png")
		tt.Close()
	}

	// 5. Settings Tab 0 Light & Tab 2 Dark
	{
		a := newSnapshotApp(t)
		tt := ui.NewTesterWith(a.View, 760, 560, ui.TesterOptions{Dark: false})
		tt.SetTitleBar(ui.TitleBar{Height: 44, Right: 138, Bottom: 44})
		_ = tt.Click("设置")
		saveSnapshot(t, tt, dir, "05-settings-general-light.png")
		_ = tt.Click("画面与窗口")
		saveSnapshot(t, tt, dir, "05b-settings-display-light.png")
		tt.Close()
	}
	{
		a := newSnapshotApp(t)
		tt := ui.NewTesterWith(a.View, 760, 560, ui.TesterOptions{Dark: true})
		tt.SetTitleBar(ui.TitleBar{Height: 44, Right: 138, Bottom: 44})
		_ = tt.Click("设置")
		_ = tt.Click("电源与输入")
		saveSnapshot(t, tt, dir, "06-settings-screenoff-dark.png")
		tt.Close()
	}

	// 6. Edit dialog Dark
	{
		a := newSnapshotApp(t)
		tt := ui.NewTesterWith(a.View, 760, 560, ui.TesterOptions{Dark: true})
		tt.SetTitleBar(ui.TitleBar{Height: 44, Right: 138, Bottom: 44})
		_ = tt.RightClick("微信")
		_ = tt.ChooseMenuItem("编辑应用...")
		saveSnapshot(t, tt, dir, "07-edit-dialog-dark.png")
		tt.Close()
	}

	// 7. Narrow MinWidth 560x440
	{
		a := newSnapshotApp(t)
		tt := ui.NewTesterWith(a.View, 560, 440, ui.TesterOptions{Dark: false})
		tt.SetTitleBar(ui.TitleBar{Height: 44, Right: 138, Bottom: 44})
		saveSnapshot(t, tt, dir, "08-main-narrow-560x440.png")
		tt.Close()
	}

	// 8. mDNS context banner + floating toast Dark
	{
		a := newSnapshotApp(t)
		a.device.Set(scrcpy.DeviceStatus{
			State: scrcpy.StateDisconnected,
			Text:  "发现无线设备（点击重连）",
			MDNSServices: []scrcpy.MDNSService{
				{Name: "adb-Pixel9", Type: "_adb-tls-connect._tcp", Address: "192.168.1.88:41235"},
			},
		})
		tt := ui.NewTesterWith(a.View, 760, 560, ui.TesterOptions{Dark: true})
		tt.SetTitleBar(ui.TitleBar{Height: 44, Right: 138, Bottom: 44})
		_ = tt.Click("微信")
		saveSnapshot(t, tt, dir, "09-banner-mdns-toast-dark.png")
		tt.Close()
	}

	// 9. Popover Notifications Tab Dark & Light
	{
		a := newSnapshotApp(t)
		tt := ui.NewTesterWith(a.View, 760, 560, ui.TesterOptions{Dark: true})
		tt.SetTitleBar(ui.TitleBar{Height: 44, Right: 138, Bottom: 44})
		_ = tt.Click("手机通知")
		saveSnapshot(t, tt, dir, "10-popover-notifs-dark.png")
		tt.Close()
	}
	{
		a := newSnapshotApp(t)
		tt := ui.NewTesterWith(a.View, 760, 560, ui.TesterOptions{Dark: false})
		tt.SetTitleBar(ui.TitleBar{Height: 44, Right: 138, Bottom: 44})
		_ = tt.Click("手机通知")
		saveSnapshot(t, tt, dir, "11-popover-notifs-light.png")
		tt.Close()
	}

	// 10. Add App Dialog Dark (with catalog items)
	{
		a := newSnapshotApp(t)
		a.appCatalog.Set([]scrcpy.DeviceAppItem{
			{Name: "Telegram", Package: "org.telegram.messenger"},
			{Name: "Notion", Package: "notion.id"},
			{Name: "Spotify", Package: "com.spotify.music"},
		})
		tt := ui.NewTesterWith(a.View, 760, 560, ui.TesterOptions{Dark: true})
		tt.SetTitleBar(ui.TitleBar{Height: 44, Right: 138, Bottom: 44})
		_ = tt.Click("+ 添加")
		saveSnapshot(t, tt, dir, "12-add-dialog-dark.png")
		tt.Close()
	}

	// 11. Runtime Manager Dialog Light
	{
		a := newSnapshotApp(t)
		tt := ui.NewTesterWith(a.View, 760, 560, ui.TesterOptions{Dark: false})
		tt.SetTitleBar(ui.TitleBar{Height: 44, Right: 138, Bottom: 44})
		_ = tt.Click("scrcpy v5.1")
		saveSnapshot(t, tt, dir, "13-runtime-dialog-light.png")
		tt.Close()
	}

	// 12. Wireless Connect Dialog Dark
	{
		a := newSnapshotApp(t)
		a.mdnsServices.Set([]scrcpy.MDNSService{
			{Name: "Pixel 9 Pro", Type: "_adb-tls-connect._tcp", Address: "192.168.1.88:38421"},
		})
		a.showWireless.Set(true)
		tt := ui.NewTesterWith(a.View, 760, 560, ui.TesterOptions{Dark: true})
		tt.SetTitleBar(ui.TitleBar{Height: 44, Right: 138, Bottom: 44})
		saveSnapshot(t, tt, dir, "14-wireless-dialog-dark.png")
		if err := tt.Click("二维码配对"); err == nil {
			tt.Advance(250 * time.Millisecond)
			saveSnapshot(t, tt, dir, "14b-wireless-qr-dark.png")
		}
		tt.Close()
	}

	// 13. Phone Files Dialog Light
	{
		a := newSnapshotApp(t)
		a.phoneFiles.Set([]scrcpy.PhoneFileItem{
			{
				Name:        "screenshot_01.png",
				Path:        "/sdcard/Pictures/Screenshots/screenshot_01.png",
				Dir:         "/sdcard/Pictures/Screenshots",
				DirLabel:    "截屏",
				Size:        245760,
				ModTime:     "12-15 10:20",
				ModTimeUnix: 300,
				IsImage:     true,
			},
			{
				Name:        "Q4产品规划.pdf",
				Path:        "/sdcard/Download/Q4产品规划.pdf",
				Dir:         "/sdcard/Download",
				DirLabel:    "下载",
				Size:        1572864,
				ModTime:     "12-15 09:45",
				ModTimeUnix: 200,
				IsImage:     false,
			},
			{
				Name:        "demo_recording.mp4",
				Path:        "/sdcard/Movies/demo_recording.mp4",
				Dir:         "/sdcard/Movies",
				DirLabel:    "录屏",
				Size:        8388608,
				ModTime:     "12-14 21:10",
				ModTimeUnix: 100,
				IsImage:     false,
			},
		})
		a.showPhoneFiles.Set(true)
		tt := ui.NewTesterWith(a.View, 760, 560, ui.TesterOptions{Dark: false})
		tt.SetTitleBar(ui.TitleBar{Height: 44, Right: 138, Bottom: 44})
		saveSnapshot(t, tt, dir, "15-phone-files-light.png")
		tt.Close()
	}

	// 14. Popover Tasks Tab Dark
	{
		a := newSnapshotApp(t)
		a.runningSessions.Set([]RunningSession{
			{
				ID:        1,
				Package:   "com.tencent.mm",
				Label:     "微信",
				Serial:    "192.168.1.88:5555",
				PID:       1234,
				HasAudio:  true,
				StartedAt: time.Now().Add(-5 * time.Minute),
			},
		})
		a.backgroundApps.Set([]scrcpy.DeviceBackgroundApp{
			{Package: "com.ss.android.lark", ActiveProc: true, FromRecent: true},
			{Package: "com.xingin.xhs", ActiveProc: false, FromRecent: true},
		})
		tt := ui.NewTesterWith(a.View, 760, 560, ui.TesterOptions{Dark: true})
		tt.SetTitleBar(ui.TitleBar{Height: 44, Right: 138, Bottom: 44})
		_ = tt.Click("设备连接与快捷控制")
		_ = tt.Click("任务")
		saveSnapshot(t, tt, dir, "16-popover-tasks-dark.png")
		tt.Close()
	}

	// 15. Floating Apps Flyout Dark
	{
		a := newSnapshotApp(t)
		a.runningSessions.Set([]RunningSession{
			{
				ID:        1,
				Package:   "com.tencent.mm",
				Label:     "微信",
				Serial:    "192.168.1.88:5555",
				PID:       1234,
				StartedAt: time.Now().Add(-3 * time.Minute),
			},
		})
		tt := ui.NewTesterWith(a.FloatingAppsFlyoutView, floatingAppsFlyoutW, floatingAppsFlyoutH, ui.TesterOptions{Dark: true})
		saveSnapshot(t, tt, dir, "17-floating-apps-flyout-dark.png")
		tt.Close()
	}
}

func TestSettingsTitleBarThemePersist(t *testing.T) {
	a, p := newTestApp(t)
	tt := ui.NewTester(a.View, 760, 560)
	t.Cleanup(tt.Close)

	cases := []struct {
		label string
		want  string
	}{
		{"深色", "dark"},
		{"浅色", "light"},
		{"系统默认", "system"},
		{"自动适配", "auto"},
	}

	for _, tc := range cases {
		if err := tt.Click("设置"); err != nil {
			t.Fatal(err)
		}
		if err := tt.Click("画面与窗口"); err != nil {
			t.Fatal(err)
		}
		tt.Scroll(ui.Point{X: 380, Y: 300}, 0, 260)
		if err := tt.Click(tc.label); err != nil {
			t.Fatalf("click %q failed: %v", tc.label, err)
		}
		if err := tt.Click("保存"); err != nil {
			t.Fatal(err)
		}
		loaded, err := config.Load(p)
		if err != nil {
			t.Fatal(err)
		}
		if loaded.Defaults.TitleBarTheme != tc.want {
			t.Fatalf("after clicking %q, TitleBarTheme = %q, want %q", tc.label, loaded.Defaults.TitleBarTheme, tc.want)
		}
	}

	assertNoViewBugs(t, tt)
}

func TestTaskManagerUIAndBackgroundStopPolicy(t *testing.T) {
	a, p := newTestApp(t)
	a.trackMockSessions = true
	var stopped []string
	a.forceStopHook = func(serial, pkg string) {
		stopped = append(stopped, serial+":"+pkg)
	}

	tt := ui.NewTester(a.View, 760, 560)
	t.Cleanup(tt.Close)

	if _, ok := tt.Find("任务与后台"); !ok {
		t.Fatal("expected always-visible 任务与后台 button initially even with 0 running sessions")
	}

	// Launch WeChat -> creates 1 session & marks card running
	if err := tt.Click("WeChat"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("运行") || len(a.runningSessions.Peek()) != 1 {
		t.Fatalf("expected WeChat running session and badge, texts=%q sessions=%d", tt.Texts(), len(a.runningSessions.Peek()))
	}

	// Clicking WeChat again focuses existing session instead of duplicating it
	if err := tt.Click("WeChat"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("已切换至 WeChat") || len(a.runningSessions.Peek()) != 1 {
		t.Fatalf("expected focus of existing WeChat session without duplicate, texts=%q sessions=%d", tt.Texts(), len(a.runningSessions.Peek()))
	}

	// Launch Settings -> 2 active sessions
	if err := tt.Click("Settings"); err != nil {
		t.Fatal(err)
	}
	if len(a.runningSessions.Peek()) != 2 {
		t.Fatalf("expected 2 running sessions, got %d", len(a.runningSessions.Peek()))
	}

	// Running app context menu dedups cold restart and groups icon/reorder actions into submenus
	if err := tt.RightClick("WeChat"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("冷启动重启 (+)"); err == nil {
		t.Fatal("expected legacy duplicate 冷启动重启 (+) menu item to be absent")
	}
	if err := tt.ChooseMenuItem("冷启动重启"); err != nil {
		t.Fatalf("expected consolidated 冷启动重启 menu item, got %v", err)
	}

	// Open Control Center Tasks tab via titlebar button
	if err := tt.Click("任务与后台"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("运行中 2 个投屏窗口") {
		t.Fatalf("expected task manager summary in popover, texts=%q", tt.Texts())
	}

	// Close & force-stop WeChat from task row
	if err := tt.Click("关闭并停止后台 WeChat"); err != nil {
		t.Fatal(err)
	}
	if len(a.runningSessions.Peek()) != 1 || len(stopped) != 1 || !strings.HasSuffix(stopped[0], ":com.tencent.mm") {
		t.Fatalf("expected WeChat stopped and force-stop hook invoked, sessions=%+v stopped=%v", a.runningSessions.Peek(), stopped)
	}

	// Close remaining session (Settings) without force-stop: moves into "手机后台运行"
	if err := tt.Click("全部关闭"); err != nil {
		t.Fatal(err)
	}
	if len(a.runningSessions.Peek()) != 0 || !tt.HasText("手机后台运行 (1)") || !tt.HasText("已关窗 · 后台保活") {
		t.Fatalf("expected Settings preserved in phone background section after window close, sessions=%d texts=%q", len(a.runningSessions.Peek()), tt.Texts())
	}

	// Stopping Settings from background list removes it and reveals empty task state
	if err := tt.Click("停止后台 Settings"); err != nil {
		t.Fatal(err)
	}
	if len(stopped) != 2 || !strings.HasSuffix(stopped[1], ":com.android.settings") || !tt.HasText("暂无运行中的投屏窗口") {
		t.Fatalf("expected Settings background stopped and empty state shown, stopped=%v texts=%q", stopped, tt.Texts())
	}

	// Close popover with Ctrl+T
	tt.Key(ui.Cmd, ui.KeyT)
	if tt.HasText("暂无运行中的投屏窗口") {
		t.Fatal("expected Ctrl+T to close tasks popover")
	}

	// Per-app StopOnClose setting persistence in Edit dialog
	for _, tc := range []struct {
		btn  string
		want string
	}{
		{"停止后台", "always"},
		{"保持后台", "never"},
		{"跟随默认", ""},
	} {
		if err := tt.RightClick("WeChat"); err != nil {
			t.Fatal(err)
		}
		if err := tt.ChooseMenuItem("编辑应用..."); err != nil {
			t.Fatal(err)
		}
		tt.Scroll(ui.Point{X: 380, Y: 320}, 0, 180)
		if err := tt.Click(tc.btn); err != nil {
			t.Fatalf("click %q failed: %v", tc.btn, err)
		}
		if err := tt.Click("保存"); err != nil {
			t.Fatal(err)
		}
		loaded, err := config.Load(p)
		if err != nil {
			t.Fatal(err)
		}
		if loaded.Apps[1].StopOnClose != tc.want {
			t.Fatalf("after clicking %q, StopOnClose = %q, want %q", tc.btn, loaded.Apps[1].StopOnClose, tc.want)
		}
	}

	// Card reorder submenu works cleanly
	if err := tt.RightClick("WeChat"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("排序", "前移"); err != nil {
		t.Fatalf("expected 排序 -> 前移 submenu item, got %v", err)
	}
	if cards := a.cards.Peek(); len(cards) < 2 || cards[0].Entry.Package != "com.tencent.mm" {
		t.Fatalf("expected WeChat moved to index 0 via submenu, got %+v", cards)
	}
	if err := tt.RightClick("WeChat"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("排序", "后移"); err != nil {
		t.Fatalf("expected 排序 -> 后移 submenu item, got %v", err)
	}

	// Global Settings toggles for notification forwarding, silence (disabled when forwarding off), and stop-on-close
	if err := tt.Click("设置"); err != nil {
		t.Fatal(err)
	}
	tt.Scroll(ui.Point{X: 380, Y: 320}, 0, 260)
	if err := tt.Click("桌面通知静音推送"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("转发新通知到桌面与角标"); err != nil {
		t.Fatal(err)
	}
	// Clicking silent notifications while forwarding is disabled must be a no-op
	_ = tt.Click("桌面通知静音推送")
	if err := tt.Click("电源与输入"); err != nil {
		t.Fatal(err)
	}
	tt.Scroll(ui.Point{X: 380, Y: 320}, 0, 140)
	if err := tt.Click("关闭窗口时停止手机后台"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("保存"); err != nil {
		t.Fatal(err)
	}

	loaded, err := config.Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Defaults.ForwardNotifications || !loaded.Defaults.SilentNotifications || !loaded.Defaults.StopAppOnClose {
		t.Fatalf("unexpected persisted notification/stop defaults: %+v", loaded.Defaults)
	}

	assertNoViewBugs(t, tt)
}

func TestNotificationForwardingDiffBadgeAndClick(t *testing.T) {
	a, _ := newTestApp(t)
	a.trackMockSessions = true
	var toasts []DesktopToastSpec
	var badges []int
	a.desktopNotifyHook = func(spec DesktopToastSpec) {
		toasts = append(toasts, spec)
	}
	a.badgeCountHook = func(n int) {
		badges = append(badges, n)
	}

	mockSt := scrcpy.DeviceStatus{
		State: scrcpy.StateConnected,
		Text:  "Phone A · 无线",
		Devices: []scrcpy.ConnectedDevice{
			{Serial: "SER001", State: "device", Model: "Phone A", IsWireless: true, Label: "Phone A · 无线"},
		},
		SelectedSerial: "SER001",
	}
	a.mu.Lock()
	resolved := a.resolveDeviceStatusLocked(mockSt)
	a.mu.Unlock()
	a.device.Set(resolved)

	tt := ui.NewTester(a.View, 760, 560)
	t.Cleanup(tt.Close)

	now := time.Now().UnixMilli()
	// 1. Initial connection baseline: 0 toasts, badge reflects regular count (1, ongoing excluded)
	initial := []scrcpy.DeviceNotification{
		{Key: "k0", Package: "com.android.settings", Title: "系统设置", Text: "正在同步", WhenMs: now - 5000},
		{Key: "k-on", Package: "com.iqoo.secure", IsOngoing: true, Title: "手机管家", Text: "常驻保护", WhenMs: now - 10000},
	}
	a.applyNotificationsSnapshot("SER001", initial, false)
	tt.Frame()
	if len(toasts) != 0 || len(badges) == 0 || badges[len(badges)-1] != 1 {
		t.Fatalf("expected 0 baseline toasts and badge=1, toasts=%d badges=%v", len(toasts), badges)
	}

	// 2. New regular notification triggers single-app toast with adapted app name
	withWeChat := append([]scrcpy.DeviceNotification{
		{Key: "k-wx", Package: "com.tencent.mm", Title: "张三", Text: "楼下等你", WhenMs: now},
	}, initial...)
	a.applyNotificationsSnapshot("SER001", withWeChat, true)
	tt.Frame()
	if len(toasts) != 1 || toasts[0].Title != "WeChat · 张三" || toasts[0].Body != "楼下等你" || toasts[0].Silent || toasts[0].OpenPanel {
		t.Fatalf("unexpected first forwarded toast: %+v", toasts)
	}
	if badges[len(badges)-1] != 2 {
		t.Fatalf("expected badge=2, got %v", badges)
	}

	// 3. New ongoing notification alone produces no toast and does not inflate badge
	withExtraOngoing := append(withWeChat, scrcpy.DeviceNotification{
		Key: "k-on2", Package: "com.spotify.music", IsOngoing: true, Title: "Music", Text: "Playing", WhenMs: now + 100,
	})
	a.applyNotificationsSnapshot("SER001", withExtraOngoing, true)
	tt.Frame()
	if len(toasts) != 1 || badges[len(badges)-1] != 2 {
		t.Fatalf("expected ongoing notification ignored, toasts=%d badges=%v", len(toasts), badges)
	}

	// 4. Updated text under same key triggers fresh toast
	updatedWeChat := append([]scrcpy.DeviceNotification(nil), withExtraOngoing...)
	updatedWeChat[0].Text = "改到 B1 会议室"
	updatedWeChat[0].WhenMs = now + 1000
	a.applyNotificationsSnapshot("SER001", updatedWeChat, true)
	tt.Frame()
	if len(toasts) != 2 || toasts[1].Body != "改到 B1 会议室" || badges[len(badges)-1] != 2 {
		t.Fatalf("expected in-place update toast, toasts=%+v badges=%v", toasts, badges)
	}

	// 5. Clicking single-app toast launches WeChat via adapted config, then second click focuses existing window
	a.HandleDesktopNotificationClick(desktopNotifID)
	tt.Frame()
	if !tt.HasText("已启动 WeChat") || len(a.runningSessions.Peek()) != 1 {
		t.Fatalf("expected toast click to launch WeChat, texts=%q sessions=%d", tt.Texts(), len(a.runningSessions.Peek()))
	}
	a.HandleDesktopNotificationClick(desktopNotifID)
	tt.Frame()
	if !tt.HasText("已切换至 WeChat") || len(a.runningSessions.Peek()) != 1 {
		t.Fatalf("expected second toast click to focus running WeChat, texts=%q sessions=%d", tt.Texts(), len(a.runningSessions.Peek()))
	}

	// 6. DND enabled forces Silent=true on subsequent toast
	a.applyQuickState(scrcpy.DeviceQuickState{DNDEnabled: true, BatteryLevel: -1})
	withTG := append([]scrcpy.DeviceNotification{
		{Key: "k-tg", Package: "org.telegram.messenger", Title: "Design Group", Text: "New mockups", WhenMs: now + 2000},
	}, updatedWeChat...)
	a.applyNotificationsSnapshot("SER001", withTG, true)
	tt.Frame()
	if len(toasts) != 3 || !toasts[2].Silent || badges[len(badges)-1] != 3 {
		t.Fatalf("expected silent toast during DND and badge=3, toasts=%+v badges=%v", toasts, badges)
	}

	// 7. Burst across multiple apps coalesces into summary toast; clicking it opens notification tab
	withBurst := append([]scrcpy.DeviceNotification{
		{Key: "k-ali", Package: "com.eg.android.AlipayGphone", Title: "收款通知", Text: "收到 100 元", WhenMs: now + 3000},
		{Key: "k-lark", Package: "com.ss.android.lark", Title: "审批", Text: "待处理", WhenMs: now + 3100},
	}, withTG...)
	a.applyNotificationsSnapshot("SER001", withBurst, true)
	tt.Frame()
	if len(toasts) != 4 || !toasts[3].OpenPanel || toasts[3].Target != nil || toasts[3].Title != "2 条手机新通知" {
		t.Fatalf("expected coalesced summary toast for multi-app burst, got %+v", toasts)
	}
	if badges[len(badges)-1] != 5 {
		t.Fatalf("expected badge=5, got %v", badges)
	}
	a.HandleDesktopNotificationClick(desktopNotifID)
	tt.Frame()
	if !a.showDevicePopover.Peek() || a.controlCenterTab.Peek() != 1 {
		t.Fatalf("expected summary toast click to open notifications tab, open=%v tab=%d", a.showDevicePopover.Peek(), a.controlCenterTab.Peek())
	}

	// 8. Disconnect resets baseline & clears badge to 0
	a.resetNotificationTracking()
	tt.Frame()
	if badges[len(badges)-1] != 0 {
		t.Fatalf("expected badge cleared to 0 on disconnect, badges=%v", badges)
	}

	// 9. Tray icon badge helper produces distinct valid PNG when unread > 0
	img := image.NewNRGBA(image.Rect(0, 0, 32, 32))
	for y := 0; y < 32; y++ {
		for x := 0; x < 32; x++ {
			img.SetNRGBA(x, y, color.NRGBA{R: 30, G: 120, B: 200, A: 255})
		}
	}
	var baseBuf bytes.Buffer
	if err := png.Encode(&baseBuf, img); err != nil {
		t.Fatal(err)
	}
	basePNG := baseBuf.Bytes()
	if got0 := RenderBadgedTrayIcon(basePNG, 0); !bytes.Equal(got0, basePNG) {
		t.Fatal("expected unread=0 to return basePNG unchanged")
	}
	badged := RenderBadgedTrayIcon(basePNG, 3)
	if bytes.Equal(badged, basePNG) {
		t.Fatal("expected unread=3 to draw badge onto tray icon")
	}
	if _, err := png.Decode(bytes.NewReader(badged)); err != nil {
		t.Fatalf("expected valid PNG from RenderBadgedTrayIcon: %v", err)
	}

	assertNoViewBugs(t, tt)
}

func makeTestPNGBytes(t *testing.T) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, 16, 16))
	for y := 0; y < 16; y++ {
		for x := 0; x < 16; x++ {
			img.SetNRGBA(x, y, color.NRGBA{R: 15, G: 118, B: 110, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestWirelessDialogStableHeightAndMDNSCache(t *testing.T) {
	a, _ := newTestApp(t)
	tt := ui.NewTester(a.View, 760, 560)
	t.Cleanup(tt.Close)

	// 1. Open Wireless dialog with empty mDNS cache
	if err := tt.Click("无线连接"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	emptyRect, ok := tt.Find("无线连接与配对")
	if !ok {
		t.Fatal("expected wireless dialog panel found")
	}

	// 2. Discover 1 mDNS service and verify dialog card renders live and height does not jump
	svc := []scrcpy.MDNSService{{
		Name:    "adb-10AF9P0L2C0057C-vKLRMG",
		Type:    "_adb-tls-connect._tcp",
		Address: "192.168.15.234:42521",
	}}
	a.UpdateCachedMDNSServices(svc)
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	if !tt.HasText("adb-10AF9P0L2C0057C-vKLRMG") || !tt.HasText("192.168.15.234:42521") || tt.HasText("未发现局域网无线调试服务") {
		t.Fatalf("expected mDNS service card rendered inside wireless dialog, texts=%q", tt.Texts())
	}
	filledRect, ok := tt.Find("无线连接与配对")
	if !ok {
		t.Fatal("expected wireless dialog panel found after mDNS update")
	}
	if delta := emptyRect.H - filledRect.H; delta < -1 || delta > 1 {
		t.Fatalf("expected stable wireless dialog height between empty (%.1f) and 1 mDNS service (%.1f)", emptyRect.H, filledRect.H)
	}

	// 3. Close and reopen: cached mDNS service renders immediately without flashing empty state or height change
	if err := tt.Click("关闭"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(250 * time.Millisecond)
	if err := tt.Click("无线连接"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	if !tt.HasText("adb-10AF9P0L2C0057C-vKLRMG") || !tt.HasText("192.168.15.234:42521") || tt.HasText("未发现局域网无线调试服务") {
		t.Fatalf("expected cached mDNS service on reopen, texts=%q", tt.Texts())
	}
	reopenRect, ok := tt.Find("无线连接与配对")
	if !ok {
		t.Fatal("expected wireless dialog panel found on reopen")
	}
	if delta := emptyRect.H - reopenRect.H; delta < -1 || delta > 1 {
		t.Fatalf("expected stable wireless dialog height on reopen (%.1f vs %.1f)", emptyRect.H, reopenRect.H)
	}
	if err := tt.Click("关闭"); err != nil {
		t.Fatal(err)
	}

	assertNoViewBugs(t, tt)
}

func TestAppCatalogAndCachedIconsAcrossNotifsAndAddDialog(t *testing.T) {
	_, p := newTestApp(t)
	if err := os.MkdirAll(p.CacheIconsDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	pngData := makeTestPNGBytes(t)
	if err := os.WriteFile(filepath.Join(p.CacheIconsDir(), "org.telegram.messenger.png"), pngData, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := scrcpy.SaveAppCatalogCache(p, scrcpy.AppCatalogCache{
		DeviceKey: "V2507A|mdns:10af9p0l2c0057c",
		UpdatedAt: time.Now().Unix(),
		Apps: []scrcpy.DeviceAppItem{
			{Name: "Telegram", Package: "org.telegram.messenger", IsSystem: false},
			{Name: "WeChat", Package: "com.tencent.mm", IsSystem: false},
			{Name: "Settings", Package: "com.android.settings", IsSystem: true},
		},
	}); err != nil {
		t.Fatal(err)
	}

	// Reload App from disk to verify startup cache hydration
	cfg, err := config.Load(p)
	if err != nil {
		t.Fatal(err)
	}
	reloaded := New(p, cfg, nil)
	reloaded.disableNativeLaunch = true
	reloaded.disableDeviceActions = true
	reloaded.startMenuShortcutPathOverride = filepath.Join(t.TempDir(), "ScrcpyApps.lnk")

	mockSt := scrcpy.DeviceStatus{
		State: scrcpy.StateConnected,
		Text:  "V2507A · 无线",
		Devices: []scrcpy.ConnectedDevice{
			{Serial: "adb-10AF9P0L2C0057C-vKLRMG._adb-tls-connect._tcp", State: "device", Model: "V2507A", IsWireless: true, Label: "V2507A · 无线"},
		},
		SelectedSerial: "adb-10AF9P0L2C0057C-vKLRMG._adb-tls-connect._tcp",
	}
	reloaded.mu.Lock()
	resolved := reloaded.resolveDeviceStatusLocked(mockSt)
	reloaded.mu.Unlock()
	reloaded.device.Set(resolved)

	now := time.Now()
	reloaded.notifications.Set([]scrcpy.DeviceNotification{
		{
			Key:     "k-tg",
			Package: "org.telegram.messenger",
			Title:   "Design Group",
			Text:    "Check cached icon",
			WhenMs:  now.Add(-1 * time.Minute).UnixMilli(),
		},
	})

	tt := ui.NewTester(reloaded.View, 760, 560)
	t.Cleanup(tt.Close)

	// 1. Unconfigured app notification resolves real catalog name ("Telegram", not "Messenger") and cached icon
	if err := tt.Click("手机通知"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("Telegram") || tt.HasText("Messenger") {
		t.Fatalf("expected catalog name Telegram in notifications, texts=%q", tt.Texts())
	}
	if reloaded.loadAnyBitmapForPackage("org.telegram.messenger") == nil {
		t.Fatal("expected cached bitmap loaded for unconfigured notification app")
	}
	spec, ok := BuildDesktopToastSpecWithCatalog([]scrcpy.DeviceNotification{
		{Key: "k-tg", Package: "org.telegram.messenger", Title: "Design Group", Text: "Ping"},
	}, cfg.Apps, reloaded.appCatalog.Peek(), p, false)
	if !ok || !strings.HasPrefix(spec.Title, "Telegram") || spec.IconPath == "" {
		t.Fatalf("expected desktop toast to use catalog name and cached icon, got %+v", spec)
	}

	// Close Control Center popover before opening Add dialog
	if err := tt.Click("手机通知"); err != nil {
		t.Fatal(err)
	}

	// 2. Opening "+ 添加" displays cached apps immediately; selecting & filtering rows works cleanly
	if err := tt.Click("+ 添加"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("Telegram") || !tt.HasText("显示 3 / 共 3 个应用") {
		t.Fatalf("expected immediate cached catalog in Add dialog, texts=%q", tt.Texts())
	}
	if err := tt.Click("搜索应用"); err != nil {
		t.Fatal(err)
	}
	tt.Type("tele")
	if !tt.HasText("显示 1 / 共 3 个应用") || !tt.HasText("Telegram") {
		t.Fatalf("expected filtered cached catalog in Add dialog, texts=%q", tt.Texts())
	}
	if err := tt.Click("Telegram"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("添加"); err != nil {
		t.Fatal(err)
	}

	// 3. Adding Telegram promotes cached icon to data/icons/ immediately
	cards := reloaded.cards.Peek()
	var tgCard *AppCard
	for i := range cards {
		if cards[i].Entry.Package == "org.telegram.messenger" {
			tgCard = &cards[i]
			break
		}
	}
	if tgCard == nil || !tgCard.HasIcon || tgCard.Bitmap == nil {
		t.Fatalf("expected newly added Telegram card to immediately have promoted icon, got %+v", tgCard)
	}

	// 4. ResetAppIcon reverts launcher card to monogram without data/cache/icons interfering
	reloaded.ResetAppIcon(tgCard.Index)
	tt.Frame()
	cards = reloaded.cards.Peek()
	if cards[tgCard.Index].HasIcon || cards[tgCard.Index].Bitmap != nil {
		t.Fatalf("expected ResetAppIcon to revert card to monogram, got %+v", cards[tgCard.Index])
	}

	assertNoViewBugs(t, tt)
}

func TestSettingsDialogStableHeightAcrossTabs(t *testing.T) {
	a, _ := newTestApp(t)
	tt := ui.NewTester(a.View, 760, 560)
	t.Cleanup(tt.Close)

	if err := tt.Click("设置"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	h0, ok := tt.Find("全局默认设置")
	if !ok || h0.H < 300 {
		t.Fatalf("expected Settings panel found, got ok=%v rect=%+v", ok, h0)
	}

	if err := tt.Click("画面与窗口"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	h1, ok := tt.Find("全局默认设置")
	if !ok {
		t.Fatal("expected Settings panel found on Tab 1")
	}

	if err := tt.Click("电源与输入"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	h2, ok := tt.Find("全局默认设置")
	if !ok {
		t.Fatal("expected Settings panel found on Tab 2")
	}

	if d01 := h0.H - h1.H; d01 < -1 || d01 > 1 {
		t.Fatalf("expected Settings height stable across Tab 0 (%.1f) and Tab 1 (%.1f)", h0.H, h1.H)
	}
	if d02 := h0.H - h2.H; d02 < -1 || d02 > 1 {
		t.Fatalf("expected Settings height stable across Tab 0 (%.1f) and Tab 2 (%.1f)", h0.H, h2.H)
	}

	// Verify taller default window height (900x760) lets Settings expand past the old 620px cap and stay stable across tabs
	tt.Resize(900, 760)
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	t2, ok := tt.Find("全局默认设置")
	if !ok || t2.H <= 650 {
		t.Fatalf("expected Settings dialog taller at 900x760 (> 650px), got ok=%v rect=%+v", ok, t2)
	}
	if err := tt.Click("画面与窗口"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	t1, _ := tt.Find("全局默认设置")
	if err := tt.Click("通用"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	t0, _ := tt.Find("全局默认设置")
	if dt01 := t0.H - t1.H; dt01 < -1 || dt01 > 1 {
		t.Fatalf("expected Settings height stable at 900x760 across Tab 0 (%.1f) and Tab 1 (%.1f)", t0.H, t1.H)
	}
	if dt02 := t0.H - t2.H; dt02 < -1 || dt02 > 1 {
		t.Fatalf("expected Settings height stable at 900x760 across Tab 0 (%.1f) and Tab 2 (%.1f)", t0.H, t2.H)
	}
	tt.Resize(760, 560)
	tt.Advance(250 * time.Millisecond)
	tt.Frame()

	if err := tt.Click("取消"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(250 * time.Millisecond)

	// Control Center popover also stays stable across its 3 tabs
	if err := tt.Click("设备连接与快捷控制"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	p0, ok := tt.Find("设备控制中心")
	if !ok || p0.H < 240 {
		t.Fatalf("expected Control Center popover found, ok=%v rect=%+v", ok, p0)
	}
	if err := tt.Click("通知"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	p1, ok := tt.Find("设备控制中心")
	if !ok {
		t.Fatal("expected Control Center popover found on Tab 1")
	}
	if err := tt.Click("任务"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	p2, ok := tt.Find("设备控制中心")
	if !ok {
		t.Fatal("expected Control Center popover found on Tab 2")
	}
	if d01 := p0.H - p1.H; d01 < -1 || d01 > 1 {
		t.Fatalf("expected Control Center height stable across Tab 0 (%.1f) and Tab 1 (%.1f)", p0.H, p1.H)
	}
	if d02 := p0.H - p2.H; d02 < -1 || d02 > 1 {
		t.Fatalf("expected Control Center height stable across Tab 0 (%.1f) and Tab 2 (%.1f)", p0.H, p2.H)
	}

	assertNoViewBugs(t, tt)
}

func TestAddAndRuntimeDialogsAdaptToWindowHeight(t *testing.T) {
	a, _ := newTestApp(t)
	a.appCatalog.Set([]scrcpy.DeviceAppItem{
		{Name: "Telegram", Package: "org.telegram.messenger", IsSystem: false},
		{Name: "WeChat", Package: "com.tencent.mm", IsSystem: false},
		{Name: "Bilibili", Package: "tv.danmaku.bili", IsSystem: false},
		{Name: "Alipay", Package: "com.eg.android.AlipayGphone", IsSystem: false},
		{Name: "Lark", Package: "com.ss.android.lark", IsSystem: false},
		{Name: "YouTube", Package: "com.google.android.youtube", IsSystem: false},
	})

	tt := ui.NewTester(a.View, 760, 560)
	t.Cleanup(tt.Close)

	// 1. Add dialog list grows with taller window
	if err := tt.Click("+ 添加"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	smallListRect, ok := tt.Find("手机应用列表")
	if !ok {
		t.Fatal("expected Add dialog app list found at 760x560")
	}
	if err := tt.Click("取消"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(250 * time.Millisecond)

	tt.Resize(1100, 900)
	tt.Frame()
	if err := tt.Click("+ 添加"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	tallListRect, ok := tt.Find("手机应用列表")
	if !ok {
		t.Fatal("expected Add dialog app list found at 1100x900")
	}
	if tallListRect.H-smallListRect.H <= 150 {
		t.Fatalf("expected Add dialog list height to grow substantially with taller window: small=%.1f tall=%.1f", smallListRect.H, tallListRect.H)
	}

	// 2. Inline continuous add keeps dialog open and flips row to 已添加
	if err := tt.Click("快速添加 Telegram"); err != nil {
		t.Fatalf("click inline quick add failed: %v", err)
	}
	tt.Frame()
	if !tt.HasText("添加手机应用") {
		t.Fatal("expected Add dialog to stay open after inline quick-add")
	}
	if _, stillQuick := tt.Find("快速添加 Telegram"); stillQuick {
		t.Fatal("expected 快速添加 Telegram button replaced with 已添加")
	}
	if !tt.HasText("完成") {
		t.Fatalf("expected bottom cancel button updated to 完成 after quick-add, texts=%q", tt.Texts())
	}
	foundTG := false
	for _, c := range a.cards.Peek() {
		if c.Entry.Package == "org.telegram.messenger" {
			foundTG = true
			break
		}
	}
	if !foundTG {
		t.Fatal("expected Telegram added to launcher cards")
	}
	if err := tt.Click("完成"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(250 * time.Millisecond)

	// 3. Runtime dialog list also grows with taller window
	tt.Resize(760, 560)
	tt.Frame()
	if err := tt.Click("scrcpy v5.1"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	smallRuntimeRect, ok := tt.Find("scrcpy 版本列表")
	if !ok {
		t.Fatal("expected Runtime version list found at 760x560")
	}
	if err := tt.Click("关闭版本管理窗口"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(250 * time.Millisecond)

	tt.Resize(1100, 900)
	tt.Frame()
	if err := tt.Click("scrcpy v5.1"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	tallRuntimeRect, ok := tt.Find("scrcpy 版本列表")
	if !ok {
		t.Fatal("expected Runtime version list found at 1100x900")
	}
	if tallRuntimeRect.H-smallRuntimeRect.H <= 150 {
		t.Fatalf("expected Runtime list height to grow substantially with taller window: small=%.1f tall=%.1f", smallRuntimeRect.H, tallRuntimeRect.H)
	}
	if err := tt.Click("关闭版本管理窗口"); err != nil {
		t.Fatal(err)
	}

	assertNoViewBugs(t, tt)
}

func TestCardDragReorderAndSearchEnterLaunch(t *testing.T) {
	a, p := newTestApp(t)
	if err := a.AddApp("Alipay", "com.eg.android.AlipayGphone"); err != nil {
		t.Fatal(err)
	}

	tt := ui.NewTester(a.View, 760, 560)
	t.Cleanup(tt.Close)

	alipayRect, ok := tt.Find("Alipay")
	if !ok {
		t.Fatal("expected Alipay card found")
	}
	settingsRect, ok := tt.Find("Settings")
	if !ok {
		t.Fatal("expected Settings card found")
	}

	// Drag Alipay onto the left half of Settings -> moves Alipay to index 0
	from := alipayRect.Center()
	to := ui.Point{X: settingsRect.X + 12, Y: settingsRect.Center().Y}
	tt.Press(from, 0)
	tt.MoveTo(ui.Point{X: from.X - 10, Y: from.Y})
	tt.MoveTo(to)
	tt.Release(to)
	tt.Frame()

	loaded, err := config.Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Apps) != 3 ||
		loaded.Apps[0].Package != "com.eg.android.AlipayGphone" ||
		loaded.Apps[1].Package != "com.android.settings" ||
		loaded.Apps[2].Package != "com.tencent.mm" {
		t.Fatalf("expected Alipay dragged to index 0, got %+v", loaded.Apps)
	}

	// Clicking Settings (shifted from index 0 -> index 1) launches Settings, not Alipay
	if err := tt.Click("Settings"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("已启动 Settings") {
		t.Fatalf("expected Settings launched after reorder, texts=%q", tt.Texts())
	}

	// Ctrl+K search + Enter launches first filtered match
	tt.Key(ui.Cmd, ui.KeyK)
	tt.Type("wec")
	tt.Key(0, ui.KeyEnter)
	if !tt.HasText("已启动 WeChat") {
		t.Fatalf("expected Enter in search field to launch WeChat, texts=%q", tt.Texts())
	}

	assertNoViewBugs(t, tt)
}

func TestBackgroundAppsInTasksTabAndAlwaysVisibleButton(t *testing.T) {
	a, _ := newTestApp(t)
	a.trackMockSessions = true
	var stopped []string
	a.forceStopHook = func(serial, pkg string) {
		stopped = append(stopped, serial+":"+pkg)
	}

	mockSt := scrcpy.DeviceStatus{
		State: scrcpy.StateConnected,
		Text:  "Phone A · 无线",
		Devices: []scrcpy.ConnectedDevice{
			{Serial: "SER001", State: "device", Model: "Phone A", IsWireless: true, Label: "Phone A · 无线"},
		},
		SelectedSerial: "SER001",
	}
	a.mu.Lock()
	resolved := a.resolveDeviceStatusLocked(mockSt)
	a.mu.Unlock()
	a.device.Set(resolved)
	a.setAppCatalog([]scrcpy.DeviceAppItem{
		{Name: "Bilibili", Package: "tv.danmaku.bili", IsSystem: false},
		{Name: "Lark", Package: "com.ss.android.lark", IsSystem: false},
	}, "SER001", false)
	a.backgroundApps.Set([]scrcpy.DeviceBackgroundApp{
		{Package: "tv.danmaku.bili", ActiveProc: true, FromRecent: true},
	})

	tt := ui.NewTester(a.View, 760, 560)
	t.Cleanup(tt.Close)

	if _, ok := tt.Find("任务与后台"); !ok {
		t.Fatal("expected 任务与后台 button visible with 0 sessions")
	}

	// Launch & close Settings without StopOnClose -> stays in recentClosedBg
	if err := tt.Click("Settings"); err != nil {
		t.Fatal(err)
	}
	if len(a.runningSessions.Peek()) != 1 {
		t.Fatalf("expected 1 running session, got %d", len(a.runningSessions.Peek()))
	}
	a.CloseSession(a.runningSessions.Peek()[0].ID, false)
	tt.Frame()

	// Open Tasks tab: sees both Settings (closed window kept alive) and Bilibili (ADB background)
	if err := tt.Click("任务与后台"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	if !tt.HasText("手机后台运行 (2)") || !tt.HasText("Settings") || !tt.HasText("Bilibili") {
		t.Fatalf("expected both Settings and Bilibili in background section, texts=%q", tt.Texts())
	}

	// Clicking Bilibili launches it in virtual display & moves it out of background section
	if err := tt.Click("打开后台应用 Bilibili"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("已启动 Bilibili") || len(a.runningSessions.Peek()) != 1 {
		t.Fatalf("expected Bilibili launched from background list, texts=%q sessions=%d", tt.Texts(), len(a.runningSessions.Peek()))
	}

	// Reopen Tasks tab and force-stop Settings from background list
	if err := tt.Click("任务与后台"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	if tt.HasText("打开后台应用 Bilibili") {
		t.Fatalf("did not expect actively running Bilibili duplicated in background section, texts=%q", tt.Texts())
	}
	if err := tt.Click("停止后台 Settings"); err != nil {
		t.Fatal(err)
	}
	if len(stopped) != 1 || stopped[0] != "SER001:com.android.settings" {
		t.Fatalf("expected Settings force-stopped, stopped=%v", stopped)
	}
	if tt.HasText("打开后台应用 Settings") {
		t.Fatalf("expected Settings removed from background list after force-stop, texts=%q", tt.Texts())
	}

	assertNoViewBugs(t, tt)
}

func TestFloatingBarFixedIconsAndFlyouts(t *testing.T) {
	a, _ := newTestApp(t)
	a.trackMockSessions = true
	mockSt := scrcpy.DeviceStatus{
		State: scrcpy.StateConnected,
		Text:  "V2507A · 无线",
		Devices: []scrcpy.ConnectedDevice{
			{Serial: "SER001", State: "device", Model: "V2507A", IsWireless: true, Label: "V2507A · 无线"},
		},
		SelectedSerial: "SER001",
	}
	a.mu.Lock()
	resolved := a.resolveDeviceStatusLocked(mockSt)
	a.mu.Unlock()
	a.device.Set(resolved)
	a.applyQuickState(scrcpy.DeviceQuickState{
		DNDEnabled:   true,
		BatteryLevel: 68,
		BatteryKnown: true,
		VolumeKnown:  true,
		VolumePct:     75,
	})

	baseW := ComputeFloatingBarWidth(false, false, false, false)
	connectedW := ComputeFloatingBarWidth(true, true, true, true)
	if baseW < 218 || baseW > 262 || connectedW <= baseW || connectedW > 432 {
		t.Fatalf("unexpected floating bar width calculation: base=%d connected=%d", baseW, connectedW)
	}
	compactPixelW := ComputeFloatingBarWidthForState("Pixel 9", true, false, 0, false, false, 0)
	if compactPixelW >= baseW+20 || compactPixelW < 218 {
		t.Fatalf("expected compact floating pill width for short device name, got %d", compactPixelW)
	}
	fullDockW, compactDockW, minDockW := ComputeTitleBarPillWidthTiers("V2507A · 无线", true, true, 68, true, true, 2)
	if fullDockW <= compactDockW || compactDockW <= minDockW || minDockW < 72 || fullDockW > 383 {
		t.Fatalf("unexpected docked titlebar pill width tiers: full=%d compact=%d min=%d", fullDockW, compactDockW, minDockW)
	}

	// 1. Desktop floating bar renders control pill + Quick Apps / Main Window icon buttons (no Quick Input)
	wantW := ComputeFloatingBarWidth(true, true, true, false)
	ttBar := ui.NewTester(a.FloatingBarView, float32(wantW), floatingBarHeight)
	barClosed := false
	t.Cleanup(func() {
		if !barClosed {
			ttBar.Close()
		}
	})
	if !ttBar.HasText("V2507A · 无线") || !ttBar.HasText("68%") || !ttBar.HasText("勿扰") {
		t.Fatalf("expected device telemetry on floating bar, texts=%q", ttBar.Texts())
	}
	pillRect, ok := ttBar.Find("悬浮设备控制中心")
	if !ok {
		t.Fatal("expected 悬浮设备控制中心 pill button on floating bar")
	}
	if _, hasInput := ttBar.Find("快捷中文输入"); hasInput {
		t.Fatal("expected 快捷中文输入 button removed from floating bar")
	}
	appsRect, hasApps := ttBar.Find("打开应用")
	if !hasApps {
		t.Fatalf("expected 打开应用 button on floating bar, texts=%q", ttBar.Texts())
	}
	mainRect, hasMain := ttBar.Find("打开主窗口")
	if !hasMain {
		t.Fatalf("expected 打开主窗口 button on floating bar, texts=%q", ttBar.Texts())
	}

	ttBar.MoveTo(pillRect.Center())
	ttBar.Advance(400 * time.Millisecond)
	ttBar.Frame()
	pillAfter, _ := ttBar.Find("悬浮设备控制中心")
	if pillAfter != pillRect {
		t.Fatalf("expected zero layout jump on hover: pill %+v->%+v", pillRect, pillAfter)
	}
	for _, check := range []struct {
		name string
		rect ui.Rect
	}{
		{"打开应用", appsRect},
		{"打开主窗口", mainRect},
	} {
		ttBar.MoveTo(check.rect.Center())
		ttBar.Advance(400 * time.Millisecond)
		ttBar.Frame()
		after, _ := ttBar.Find(check.name)
		if after != check.rect {
			t.Fatalf("expected zero layout jump on %s hover: %+v->%+v", check.name, check.rect, after)
		}
	}
	if ttBar.HasText("拖动调整位置") || ttBar.HasText("点击打开设备控制中心") || ttBar.HasText("快速搜索并打开手机应用") || ttBar.HasText("显示 ScrcpyApps 主窗口") || ttBar.HasText("手机已开启勿扰模式") {
		t.Fatalf("expected floating bar to suppress tooltips on hover, texts=%q", ttBar.Texts())
	}
	// Toggling refreshingDevice (dot -> spinner) keeps exact pill bounds without width jump
	a.refreshingDevice.Set(true)
	ttBar.Frame()
	pillRefreshing, _ := ttBar.Find("悬浮设备控制中心")
	if pillRefreshing != pillRect {
		t.Fatalf("expected zero pill width shift when spinner activates: %+v -> %+v", pillRect, pillRefreshing)
	}
	a.refreshingDevice.Set(false)
	ttBar.Frame()

	// 1b. Titlebar-docked mode switches cleanly across full / compact / ultra-compact and dark / light host themes
	a.barDocked.Set(true)
	a.barHostDark.Set(true)
	a.barHostThemeKnown.Set(true)
	ttBar.Resize(float32(fullDockW), dockedBarHeight)
	ttBar.Frame()
	if _, hasGrip := ttBar.Find("拖动悬浮条"); hasGrip {
		t.Fatalf("did not expect drag grip in docked titlebar mode, texts=%q", ttBar.Texts())
	}
	if !ttBar.HasText("V2507A · 无线") || !ttBar.HasText("68%") || !ttBar.HasText("勿扰") {
		t.Fatalf("expected full docked pill telemetry, texts=%q", ttBar.Texts())
	}
	for _, btn := range []string{"打开应用", "打开主窗口"} {
		if _, found := ttBar.Find(btn); !found {
			t.Fatalf("expected %s button in full docked bar, texts=%q", btn, ttBar.Texts())
		}
	}
	if _, hasInput := ttBar.Find("快捷中文输入"); hasInput {
		t.Fatalf("expected 快捷中文输入 removed from full docked bar, texts=%q", ttBar.Texts())
	}
	a.barCompact.Set(true)
	a.barHideMain.Set(false)
	a.barHostDark.Set(false)
	ttBar.Resize(float32(compactDockW), dockedBarHeight)
	ttBar.Frame()
	if ttBar.HasText("V2507A · 无线") || !ttBar.HasText("68%") || !ttBar.HasText("勿扰") {
		t.Fatalf("expected compact docked pill to hide device name while preserving battery/DND, texts=%q", ttBar.Texts())
	}
	for _, btn := range []string{"打开应用", "打开主窗口"} {
		if _, found := ttBar.Find(btn); !found {
			t.Fatalf("expected %s button in compact docked bar, texts=%q", btn, ttBar.Texts())
		}
	}
	a.barHideMain.Set(true)
	ttBar.Resize(float32(minDockW), dockedBarHeight)
	ttBar.Frame()
	if ttBar.HasText("V2507A · 无线") || !ttBar.HasText("68%") || !ttBar.HasText("勿扰") {
		t.Fatalf("expected ultra-compact docked pill to keep battery/DND, texts=%q", ttBar.Texts())
	}
	if _, found := ttBar.Find("打开应用"); !found {
		t.Fatalf("expected 打开应用 button in ultra-compact docked bar, texts=%q", ttBar.Texts())
	}
	if _, hasMainMin := ttBar.Find("打开主窗口"); hasMainMin {
		t.Fatalf("expected 打开主窗口 hidden in ultra-compact docked bar, texts=%q", ttBar.Texts())
	}
	if _, hasInputMin := ttBar.Find("快捷中文输入"); hasInputMin {
		t.Fatalf("expected 快捷中文输入 removed in ultra-compact docked bar, texts=%q", ttBar.Texts())
	}
	a.barDocked.Set(false)
	a.barCompact.Set(false)
	a.barHideMain.Set(false)
	a.barHostThemeKnown.Set(false)
	ttBar.Resize(float32(wantW), floatingBarHeight)
	ttBar.Frame()

	assertNoViewBugs(t, ttBar)
	ttBar.Close()
	barClosed = true
	a.mu.Lock()
	if a.floatingCtx != nil {
		a.mu.Unlock()
		t.Fatal("expected a.floatingCtx cleared on floating bar close")
	}
	a.mu.Unlock()

	// 2. Quick Apps Flyout: search + Enter launches matching app, mirror button works
	ttApps := ui.NewTester(a.FloatingAppsFlyoutView, floatingAppsFlyoutW, floatingAppsFlyoutH)
	appsClosed := false
	t.Cleanup(func() {
		if !appsClosed {
			ttApps.Close()
		}
	})
	if !ttApps.HasText("Settings") || !ttApps.HasText("WeChat") {
		t.Fatalf("expected configured apps inside quick apps flyout, texts=%q", ttApps.Texts())
	}
	if err := ttApps.Click("快速搜索应用"); err != nil {
		t.Fatal(err)
	}
	ttApps.Type("wec")
	ttApps.Key(0, ui.KeyEnter)
	ttApps.Frame()
	if len(a.runningSessions.Peek()) != 1 || a.runningSessions.Peek()[0].Package != "com.tencent.mm" {
		t.Fatalf("expected Enter in quick apps flyout to launch WeChat, sessions=%+v", a.runningSessions.Peek())
	}
	if err := ttApps.Click("镜像主屏"); err != nil {
		t.Fatal(err)
	}
	if len(a.runningSessions.Peek()) != 2 {
		t.Fatalf("expected 镜像主屏 to add main mirror session, sessions=%+v", a.runningSessions.Peek())
	}
	assertNoViewBugs(t, ttApps)
	ttApps.Close()
	appsClosed = true
	a.mu.Lock()
	if a.flyoutCtx != nil {
		a.mu.Unlock()
		t.Fatal("expected a.flyoutCtx cleared on quick apps flyout close")
	}
	a.mu.Unlock()

	// 3. Standalone Control Center Flyout: screenshot to clipboard + side-by-side tiling
	ttCtrl := ui.NewTester(a.FloatingControlCenterFlyoutView, floatingControlFlyoutW, floatingControlFlyoutH)
	t.Cleanup(ttCtrl.Close)

	wantPNG := makeTestPNGBytes(t)
	var copiedPNG []byte
	var tiledTargets []scrcpy.WindowTarget
	a.screenshotCaptureHook = func(context.Context, string) ([]byte, error) {
		return wantPNG, nil
	}
	a.clipboardWriteImageHook = func(data []byte) error {
		copiedPNG = append([]byte(nil), data...)
		return nil
	}
	a.tileWindowsHook = func(targets []scrcpy.WindowTarget) bool {
		tiledTargets = append([]scrcpy.WindowTarget(nil), targets...)
		return len(targets) >= 2
	}

	if err := ttCtrl.Click("截屏复制到剪贴板"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(800 * time.Millisecond)
	for time.Now().Before(deadline) {
		ttCtrl.Frame()
		if len(copiedPNG) > 0 && ttCtrl.HasText("已截屏并复制到剪贴板") {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if !bytes.Equal(copiedPNG, wantPNG) || !ttCtrl.HasText("已截屏并复制到剪贴板") {
		t.Fatalf("expected screenshot PNG copied to clipboard, copied=%d texts=%q", len(copiedPNG), ttCtrl.Texts())
	}

	if err := ttCtrl.Click("任务"); err != nil {
		t.Fatal(err)
	}
	ttCtrl.Advance(250 * time.Millisecond)
	ttCtrl.Frame()

	// Close 1 session (< 2 running): tiling disabled & hook not invoked
	a.CloseSession(a.runningSessions.Peek()[0].ID, false)
	ttCtrl.Frame()
	if len(a.runningSessions.Peek()) != 1 {
		t.Fatalf("expected 1 remaining session, got %d", len(a.runningSessions.Peek()))
	}
	_ = ttCtrl.Click("并排窗口")
	if len(tiledTargets) != 0 {
		t.Fatalf("expected 并排窗口 disabled with < 2 sessions, got tiledTargets=%+v", tiledTargets)
	}

	// Launch second session -> click 并排窗口 invokes hook with 2 targets
	a.LaunchApp(0, false)
	ttCtrl.Frame()
	if len(a.runningSessions.Peek()) != 2 {
		t.Fatalf("expected 2 running sessions for tiling, got %d", len(a.runningSessions.Peek()))
	}
	if err := ttCtrl.Click("并排窗口"); err != nil {
		t.Fatal(err)
	}
	if len(tiledTargets) != 2 || !ttCtrl.HasText("已并排排列 2 个窗口") {
		t.Fatalf("expected 2 sessions tiled, targets=%+v texts=%q", tiledTargets, ttCtrl.Texts())
	}

	// Smart active-window screenshot capture & per-window capture button in Tasks tab
	wantWinPNG := makeTestPNGBytes(t)
	var winCapturedCalls int
	a.windowCaptureHook = func(uintptr, int) ([]byte, error) {
		winCapturedCalls++
		return wantWinPNG, nil
	}
	copiedPNG = nil
	if err := ttCtrl.Click("截取窗口 手机主屏"); err != nil {
		t.Fatal(err)
	}
	deadline2 := time.Now().Add(800 * time.Millisecond)
	for time.Now().Before(deadline2) {
		ttCtrl.Frame()
		if winCapturedCalls == 1 && len(copiedPNG) > 0 && ttCtrl.HasText("已截取「手机主屏」画面并复制到剪贴板") {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if winCapturedCalls != 1 || !bytes.Equal(copiedPNG, wantWinPNG) {
		t.Fatalf("expected per-window capture hook & clipboard copy, calls=%d copied=%d texts=%q", winCapturedCalls, len(copiedPNG), ttCtrl.Texts())
	}

	assertNoViewBugs(t, ttCtrl)

	// 3b. Active session selection prefers lastActiveDockHWND over the last session
	a.mu.Lock()
	sessLen := len(a.sessions)
	if sessLen >= 2 {
		a.sessions[0].HWND = 0x1111
		a.sessions[sessLen-1].HWND = 0x2222
		a.lastActiveDockHWND = 0x1111
	}
	picked, hasPicked := a.pickActiveSessionTargetLocked()
	a.lastActiveDockHWND = 0
	if sessLen >= 2 {
		a.sessions[0].HWND = 0
		a.sessions[sessLen-1].HWND = 0
	}
	a.mu.Unlock()
	if sessLen >= 2 && (!hasPicked || picked.HWND != 0x1111) {
		t.Fatalf("expected pickActiveSessionTargetLocked to prefer lastActiveDockHWND 0x1111, got %+v (ok=%v)", picked, hasPicked)
	}
	a.CloseAllSessions(false)

	// 4. Control bar visibility rules for floating vs titlebar modes
	a.LaunchApp(0, false)
	a.mu.Lock()
	a.cfg.Defaults.FloatingBarMode = floatingBarModeFloating
	a.mainWinVisible = true
	a.mainWinFocused = false
	showWhenBlurred := a.shouldShowFloatingBarLocked()
	a.mu.Unlock()
	if !showWhenBlurred {
		t.Fatal("expected floating bar eligible when sessions run and main window lacks focus")
	}
	a.SetMainWindowFocusState(true, true)
	a.mu.Lock()
	showWhenFocused := a.shouldShowFloatingBarLocked()
	a.mu.Unlock()
	if showWhenFocused {
		t.Fatal("expected floating bar hidden when main window is visible and focused in floating mode")
	}
	a.SetMainWindowFocusState(true, false)
	a.mu.Lock()
	showAfterBlur := a.shouldShowFloatingBarLocked()
	a.cfg.Defaults.FloatingBarMode = floatingBarModeTitlebar
	a.mainWinVisible = true
	a.mainWinFocused = true
	showTitlebarWhileMainFocused := a.shouldShowFloatingBarLocked()
	a.mu.Unlock()
	if !showAfterBlur || !showTitlebarWhileMainFocused {
		t.Fatalf("expected blur restore (%v) and titlebar eligibility (%v)", showAfterBlur, showTitlebarWhileMainFocused)
	}

	// 5. Tray menu lists single Quick Apps flyout item instead of flat configured app list (no Quick Input)
	trayItems := a.buildTrayMenuItems()
	var hasQuickApps, hasQuickInput, hasControlCenter, hasModeMenu bool
	var hasFlatApp, hasTitlebarOption, hasFloatingOption, hasOffOption bool
	for _, it := range trayItems {
		switch it.Label {
		case "快速打开应用...":
			hasQuickApps = true
		case "快捷中文输入...":
			hasQuickInput = true
		case "设备控制中心":
			hasControlCenter = true
		case "Settings", "WeChat":
			hasFlatApp = true
		case "投屏控制条":
			hasModeMenu = true
			for _, sub := range it.Submenu {
				switch sub.Label {
				case "嵌入标题栏":
					hasTitlebarOption = true
				case "桌面悬浮":
					hasFloatingOption = true
				case "关闭":
					hasOffOption = true
				}
			}
		}
	}
	if !hasQuickApps || hasQuickInput || !hasControlCenter || !hasModeMenu || hasFlatApp || !hasTitlebarOption || !hasFloatingOption || !hasOffOption {
		t.Fatalf("unexpected tray menu structure: quickApps=%v quickInput=%v ctrl=%v modeMenu=%v flatApp=%v opts=(%v,%v,%v)",
			hasQuickApps, hasQuickInput, hasControlCenter, hasModeMenu, hasFlatApp, hasTitlebarOption, hasFloatingOption, hasOffOption)
	}

	// 6. Flyout toggle-close suppression avoids immediate reopen after external deactivation
	a.mu.Lock()
	a.lastFlyoutClosedAt = time.Now()
	a.lastFlyoutClosedKind = "control"
	suppressedSame := a.shouldSuppressReopenFlyoutLocked("control")
	suppressedOther := a.shouldSuppressReopenFlyoutLocked("apps")
	a.mu.Unlock()
	if !suppressedSame || suppressedOther {
		t.Fatalf("expected flyout reopen suppression only on matching kind, got same=%v other=%v", suppressedSame, suppressedOther)
	}
}

func TestSettingsFloatingBarAndGlobalHotkeyPersist(t *testing.T) {
	a, p := newTestApp(t)
	tt := ui.NewTester(a.View, 760, 560)
	t.Cleanup(tt.Close)

	if err := tt.Click("设置"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(250 * time.Millisecond)
	tt.Frame()

	h0, ok := tt.Find("全局默认设置")
	if !ok {
		t.Fatal("expected Settings dialog found")
	}
	if tt.HasText("投屏控制条") || !tt.HasText("全局热键") {
		t.Fatalf("expected hotkey settings without 投屏控制条 in Tab 0, texts=%q", tt.Texts())
	}

	tt.Scroll(ui.Point{X: 380, Y: 320}, 0, 400)
	if err := tt.Click("Alt+Shift+S"); err != nil {
		t.Fatal(err)
	}

	// Switch to Tab 1 (画面与窗口) to set 投屏控制条 and verify fixed height stays stable
	if err := tt.Click("画面与窗口"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	h1, _ := tt.Find("全局默认设置")
	if d := h0.H - h1.H; d < -1 || d > 1 {
		t.Fatalf("expected Settings dialog height stable across Tab 0 and Tab 1 (%.1f vs %.1f)", h0.H, h1.H)
	}
	if !tt.HasText("投屏控制条") || !tt.HasText("嵌入标题栏") || !tt.HasText("桌面悬浮") {
		t.Fatalf("expected 3-mode control bar settings in Tab 1, texts=%q", tt.Texts())
	}
	tt.Scroll(ui.Point{X: 380, Y: 320}, 0, 500)
	if err := tt.Click("桌面悬浮"); err != nil {
		t.Fatal(err)
	}

	// Switch to Tab 2 (电源与输入) to set 键盘与输入法 and verify fixed height stays stable
	if err := tt.Click("电源与输入"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	h2, _ := tt.Find("全局默认设置")
	if d := h0.H - h2.H; d < -1 || d > 1 {
		t.Fatalf("expected Settings dialog height stable across Tab 0 and Tab 2 (%.1f vs %.1f)", h0.H, h2.H)
	}
	tt.Scroll(ui.Point{X: 380, Y: 320}, 0, 500)
	if !tt.HasText("键盘与输入法") || !tt.HasText("输入方式") ||
		!tt.HasText("物理键盘") || !tt.HasText("窗口软键盘") || !tt.HasText("手机主屏输入") ||
		!tt.HasText("回退窗口软键盘") {
		t.Fatalf("expected consolidated 输入方式 section and default physical keyboard hint in Power & Input tab, texts=%q", tt.Texts())
	}
	if err := tt.Click("窗口软键盘"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("仅注入基础按键") {
		t.Fatalf("expected window soft keyboard hint update, texts=%q", tt.Texts())
	}
	if err := tt.Click("手机主屏输入"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("切回手机主屏输入") {
		t.Fatalf("expected phone main screen input hint update, texts=%q", tt.Texts())
	}

	if err := tt.Click("保存"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(250 * time.Millisecond)
	tt.Frame()

	if !tt.HasText("全局设置已保存") {
		t.Fatalf("expected settings saved feedback, texts=%q", tt.Texts())
	}
	if a.floatingBarMode.Peek() != floatingBarModeFloating || a.globalHotkey.Peek() != "Alt+Shift+S" {
		t.Fatalf("unexpected live signals after save: mode=%q hotkey=%q", a.floatingBarMode.Peek(), a.globalHotkey.Peek())
	}

	loaded, err := config.Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Defaults.FloatingBarMode != floatingBarModeFloating || loaded.Defaults.GlobalHotkey != "Alt+Shift+S" ||
		loaded.Defaults.KeyboardMode != "sdk" || loaded.Defaults.DisplayIMEPolicy != "fallback" {
		t.Fatalf("expected FloatingBarMode=floating, GlobalHotkey=Alt+Shift+S, KeyboardMode=sdk, DisplayIMEPolicy=fallback persisted, got %+v", loaded.Defaults)
	}

	// Reopen Settings: verify saved 手机主屏输入 restores, switch back to 物理键盘 + 嵌入标题栏
	if err := tt.Click("设置"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(250 * time.Millisecond)
	if err := tt.Click("电源与输入"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(250 * time.Millisecond)
	tt.Scroll(ui.Point{X: 380, Y: 320}, 0, 500)
	if !tt.HasText("切回手机主屏输入") {
		t.Fatalf("expected persisted 手机主屏输入 state restored on reopen, texts=%q", tt.Texts())
	}
	if err := tt.Click("物理键盘"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("回退窗口软键盘") {
		t.Fatalf("expected 物理键盘 hint restored after click, texts=%q", tt.Texts())
	}
	if err := tt.Click("画面与窗口"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(250 * time.Millisecond)
	tt.Scroll(ui.Point{X: 380, Y: 320}, 0, 500)
	if err := tt.Click("嵌入标题栏"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("保存"); err != nil {
		t.Fatal(err)
	}
	loaded2, err := config.Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if loaded2.Defaults.FloatingBarMode != floatingBarModeTitlebar ||
		loaded2.Defaults.KeyboardMode != "uhid" || loaded2.Defaults.DisplayIMEPolicy != "local" {
		t.Fatalf("expected FloatingBarMode=titlebar, KeyboardMode=uhid, DisplayIMEPolicy=local persisted, got %+v", loaded2.Defaults)
	}

	assertNoViewBugs(t, tt)
}

func TestAddAndRuntimeDialogListSelectionAndSearchEnter(t *testing.T) {
	a, _ := newTestApp(t)
	a.setAppCatalog([]scrcpy.DeviceAppItem{
		{Name: "Bilibili", Package: "tv.danmaku.bili", IsSystem: false},
		{Name: "Telegram", Package: "org.telegram.messenger", IsSystem: false},
		{Name: "Settings", Package: "com.android.settings", IsSystem: true},
	}, "", false)

	tt := ui.NewTester(a.View, 760, 620)
	t.Cleanup(tt.Close)

	if err := tt.Click("+ 添加"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(200 * time.Millisecond)
	tt.Frame()

	if !tt.HasText("Bilibili") || !tt.HasText("tv.danmaku.bili") {
		t.Fatalf("expected catalog items in Add dialog, texts=%q", tt.Texts())
	}
	if err := tt.Click("Bilibili"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if biliRect, ok := tt.Find("Bilibili"); ok {
		tt.MoveTo(biliRect.Center())
		tt.Frame()
	}
	if !tt.HasText("Bilibili") || !tt.HasText("tv.danmaku.bili") {
		t.Fatalf("expected selected row texts visible, texts=%q", tt.Texts())
	}

	// Search narrowing to 1 item and pressing Enter submits & closes Add dialog cleanly
	if err := tt.Click("搜索应用"); err != nil {
		t.Fatal(err)
	}
	tt.Type("bili")
	tt.Key(0, ui.KeyEnter)
	tt.Advance(200 * time.Millisecond)
	tt.Frame()
	if tt.HasText("添加手机应用") {
		t.Fatalf("expected Enter with single match to add Bilibili and close Add dialog, texts=%q", tt.Texts())
	}
	if !tt.HasText("Bilibili") {
		t.Fatalf("expected Bilibili card after Enter submit, texts=%q", tt.Texts())
	}

	// Open Runtime dialog and exercise row selection + theme switch
	if err := tt.Click("scrcpy v5.1"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(200 * time.Millisecond)
	tt.Frame()
	if !tt.HasText("scrcpy v5.1") {
		t.Fatalf("expected runtime row visible, texts=%q", tt.Texts())
	}
	assertNoViewBugs(t, tt)
}

func TestPhoneFilesDialogBrowseCopyImageSaveAndPush(t *testing.T) {
	a, _ := newTestApp(t)
	dlDir := t.TempDir()
	a.downloadDirOverride = dlDir

	mockSt := scrcpy.DeviceStatus{
		State: scrcpy.StateConnected,
		Text:  "V2507A · 无线",
		Devices: []scrcpy.ConnectedDevice{
			{Serial: "SER001", State: "device", Model: "V2507A", IsWireless: true, Label: "V2507A · 无线"},
		},
		SelectedSerial: "SER001",
	}
	a.mu.Lock()
	a.device.Set(a.resolveDeviceStatusLocked(mockSt))
	a.mu.Unlock()

	wantPNG := makeTestPNGBytes(t)
	var copiedPNG []byte
	var pushedRemote []string
	var lastListedDirs []string

	a.listPhoneFilesHook = func(_ context.Context, _ string, dirs []string) ([]scrcpy.PhoneFileItem, error) {
		lastListedDirs = append([]string(nil), dirs...)
		all := []scrcpy.PhoneFileItem{
			{
				Name:        "screenshot_01.png",
				Path:        "/sdcard/Pictures/Screenshots/screenshot_01.png",
				Dir:         "/sdcard/Pictures/Screenshots",
				DirLabel:    "截屏",
				Size:        204800,
				ModTime:     "12-15 04:10",
				ModTimeUnix: 200,
				IsImage:     true,
			},
			{
				Name:        "invoice.pdf",
				Path:        "/sdcard/Download/invoice.pdf",
				Dir:         "/sdcard/Download",
				DirLabel:    "下载",
				Size:        1048576,
				ModTime:     "12-15 03:50",
				ModTimeUnix: 100,
				IsImage:     false,
			},
		}
		if len(dirs) == 1 && dirs[0] == "/sdcard/Download" {
			return []scrcpy.PhoneFileItem{all[1]}, nil
		}
		return all, nil
	}
	a.pullPhoneFileHook = func(_ context.Context, _, remotePath, localDest string) error {
		if remotePath == "/sdcard/Pictures/Screenshots/screenshot_01.png" {
			return os.WriteFile(localDest, wantPNG, 0o644)
		}
		return os.WriteFile(localDest, []byte("PDFDATA"), 0o644)
	}
	a.clipboardWriteImageHook = func(data []byte) error {
		copiedPNG = append([]byte(nil), data...)
		return nil
	}
	a.pushPhoneFileHook = func(_ context.Context, _, localPath, remoteDir string) (string, error) {
		target := remoteDir + "/" + filepath.Base(localPath)
		pushedRemote = append(pushedRemote, target)
		return target, nil
	}

	tt := ui.NewTester(a.View, 760, 620)
	t.Cleanup(tt.Close)

	if err := tt.Click("手机文件"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(800 * time.Millisecond)
	for time.Now().Before(deadline) {
		tt.Frame()
		if tt.HasText("screenshot_01.png") && tt.HasText("invoice.pdf") {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if !tt.HasText("screenshot_01.png") || !tt.HasText("invoice.pdf") || len(lastListedDirs) < 2 {
		t.Fatalf("expected phone files listed, dirs=%v texts=%q", lastListedDirs, tt.Texts())
	}

	// Copy phone image directly to clipboard
	if err := tt.Click("复制图片 screenshot_01.png"); err != nil {
		t.Fatal(err)
	}
	deadline2 := time.Now().Add(800 * time.Millisecond)
	for time.Now().Before(deadline2) {
		tt.Frame()
		if len(copiedPNG) > 0 && tt.HasText("已复制图片到剪贴板：screenshot_01.png") {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if !bytes.Equal(copiedPNG, wantPNG) {
		t.Fatalf("expected screenshot_01.png copied to clipboard, len=%d texts=%q", len(copiedPNG), tt.Texts())
	}

	// Pull & save PDF to Downloads override dir
	if err := tt.Click("保存文件 invoice.pdf"); err != nil {
		t.Fatal(err)
	}
	savedFile := filepath.Join(dlDir, "invoice.pdf")
	deadline3 := time.Now().Add(800 * time.Millisecond)
	for time.Now().Before(deadline3) {
		tt.Frame()
		if _, err := os.Stat(savedFile); err == nil && tt.HasText("已保存到下载目录：invoice.pdf") {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if gotData, err := os.ReadFile(savedFile); err != nil || string(gotData) != "PDFDATA" {
		t.Fatalf("expected saved invoice.pdf in %s, err=%v", savedFile, err)
	}

	if !tt.HasText("拖入文件可直接发送到 /sdcard/Download") {
		t.Fatalf("expected initial drag-drop push hint for /sdcard/Download, texts=%q", tt.Texts())
	}

	// Filter by category chip "下载"
	if err := tt.Click("下载"); err != nil {
		t.Fatal(err)
	}
	deadline4 := time.Now().Add(800 * time.Millisecond)
	for time.Now().Before(deadline4) {
		tt.Frame()
		if !tt.HasText("screenshot_01.png") && tt.HasText("invoice.pdf") {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if tt.HasText("screenshot_01.png") || !tt.HasText("invoice.pdf") {
		t.Fatalf("expected category filter to show only Download items, texts=%q", tt.Texts())
	}

	// Switching category updates drag-drop push hint to that category's PushDir
	if err := tt.Click("截屏"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("拖入文件可直接发送到 /sdcard/Pictures/Screenshots") {
		t.Fatalf("expected updated drag-drop push hint for Screenshots, texts=%q", tt.Texts())
	}

	// Push local file to phone
	srcLocal := filepath.Join(t.TempDir(), "upload_note.txt")
	if err := os.WriteFile(srcLocal, []byte("hello phone"), 0o644); err != nil {
		t.Fatal(err)
	}
	a.PushFilesToPhoneAsync([]string{srcLocal}, "/sdcard/Download")
	deadline5 := time.Now().Add(800 * time.Millisecond)
	for time.Now().Before(deadline5) {
		tt.Frame()
		if len(pushedRemote) == 1 && tt.HasText("已发送到手机 /sdcard/Download：upload_note.txt") {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if len(pushedRemote) != 1 || pushedRemote[0] != "/sdcard/Download/upload_note.txt" {
		t.Fatalf("expected pushed target /sdcard/Download/upload_note.txt, got %+v texts=%q", pushedRemote, tt.Texts())
	}

	assertNoViewBugs(t, tt)
}

func TestMultiWindowAudioDedupAndRelayHandoff(t *testing.T) {
	a, _ := newTestApp(t)
	a.trackMockSessions = true
	a.mu.Lock()
	a.selectedSerial = "SER001"
	a.mu.Unlock()

	var launchArgs [][]string
	var relayEvents []string
	a.launchArgsHook = func(args []string) {
		launchArgs = append(launchArgs, args)
	}
	a.audioRelayHook = func(action, serial string, args []string) {
		relayEvents = append(relayEvents, action+":"+serial)
	}

	// 1st app gets audio; 2nd app and main mirror automatically receive --no-audio
	a.LaunchAppFresh(0, false, false, false)
	a.LaunchAppFresh(1, false, false, false)
	a.LaunchMainDisplayWithOptions(false)

	if len(launchArgs) != 3 {
		t.Fatalf("expected 3 captured launches, got %d", len(launchArgs))
	}
	if slices.Contains(launchArgs[0], "--no-audio") {
		t.Fatalf("expected first session to own audio, got %v", launchArgs[0])
	}
	if !slices.Contains(launchArgs[1], "--no-audio") {
		t.Fatalf("expected second session to suppress duplicate audio, got %v", launchArgs[1])
	}
	if !slices.Contains(launchArgs[2], "--no-audio") {
		t.Fatalf("expected main mirror session to suppress duplicate audio, got %v", launchArgs[2])
	}
	if len(relayEvents) != 0 {
		t.Fatalf("did not expect audio relay while primary audio session runs: %v", relayEvents)
	}

	sessions := a.runningSessions.Peek()
	if len(sessions) != 3 || !sessions[0].HasAudio || sessions[1].HasAudio || sessions[2].HasAudio {
		t.Fatalf("unexpected HasAudio ownership across sessions: %+v", sessions)
	}

	// Closing primary audio session starts headless audio relay for remaining windows
	a.CloseSession(sessions[0].ID, false)
	if len(relayEvents) != 1 || relayEvents[0] != "start:SER001" {
		t.Fatalf("expected headless audio relay start when primary owner closes, got %v", relayEvents)
	}

	// Closing remaining windows stops the audio relay cleanly
	a.CloseSession(sessions[1].ID, false)
	if len(relayEvents) != 1 {
		t.Fatalf("expected relay to stay active while 3rd window still runs, got %v", relayEvents)
	}
	a.CloseSession(sessions[2].ID, false)
	if len(relayEvents) != 2 || relayEvents[1] != "stop:SER001" {
		t.Fatalf("expected headless audio relay stopped after last window closed, got %v", relayEvents)
	}
}

func TestControlCenterToggleCloseAndNoTitlebarRefresh(t *testing.T) {
	a, _ := newTestApp(t)
	tt := ui.NewTester(a.View, 900, 680)
	t.Cleanup(tt.Close)

	if _, ok := tt.Find("刷新设备"); ok {
		t.Fatal("did not expect redundant 刷新设备 button on titlebar")
	}

	// Opening Tasks popover, clicking 任务与后台 again closes instead of reopening
	if err := tt.Click("任务与后台"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("暂无运行中的投屏窗口") {
		t.Fatalf("expected Tasks tab open, texts=%q", tt.Texts())
	}
	if err := tt.Click("任务与后台"); err != nil {
		t.Fatal(err)
	}
	if tt.HasText("暂无运行中的投屏窗口") {
		t.Fatalf("expected Tasks popover closed on second click, texts=%q", tt.Texts())
	}

	// Opening Notifications popover, switching across triggers, then clicking 手机通知 again closes cleanly
	if err := tt.Click("手机通知"); err != nil {
		t.Fatal(err)
	}
	if !a.showDevicePopover.Peek() || a.controlCenterTab.Peek() != 1 {
		t.Fatalf("expected Notifications tab open, open=%v tab=%d", a.showDevicePopover.Peek(), a.controlCenterTab.Peek())
	}
	if err := tt.Click("任务与后台"); err != nil {
		t.Fatal(err)
	}
	if !a.showDevicePopover.Peek() || a.controlCenterTab.Peek() != 2 {
		t.Fatalf("expected switching directly to Tasks tab, open=%v tab=%d", a.showDevicePopover.Peek(), a.controlCenterTab.Peek())
	}
	if err := tt.Click("任务与后台"); err != nil {
		t.Fatal(err)
	}
	if a.showDevicePopover.Peek() {
		t.Fatal("expected popover closed when clicking active Tasks trigger twice")
	}

	// Slow click (> 600ms hold between PointerPress and PointerRelease) on 任务与后台 / 手机通知
	// closes the popover without bouncing back open.
	for _, tc := range []struct {
		label string
		tab   int
	}{
		{"任务与后台", 2},
		{"手机通知", 1},
	} {
		if err := tt.Click(tc.label); err != nil {
			t.Fatal(err)
		}
		if !a.showDevicePopover.Peek() || a.controlCenterTab.Peek() != tc.tab {
			t.Fatalf("expected %s popover open at tab %d", tc.label, tc.tab)
		}
		r, ok := tt.Find(tc.label)
		if !ok {
			t.Fatalf("expected %s button rect", tc.label)
		}
		pt := r.Center()
		tt.Press(pt, 0)
		tt.Advance(600 * time.Millisecond)
		tt.Release(pt)
		tt.Frame()
		if a.showDevicePopover.Peek() {
			t.Fatalf("expected slow click on %s to close popover cleanly without reopening", tc.label)
		}
	}

	// Flyout sequence guard prevents stale async clear from overwriting an active flyout kind
	a.mu.Lock()
	a.flyoutSeq = 10
	a.floatingFlyoutKindCur = "control"
	a.mu.Unlock()
	a.floatingFlyoutKind.Set("control")
	a.setFloatingFlyoutKindIfSeq("", 9)
	if a.floatingFlyoutKind.Peek() != "control" {
		t.Fatalf("expected stale seq 9 ignored, got %q", a.floatingFlyoutKind.Peek())
	}
	a.setFloatingFlyoutKindIfSeq("", 10)
	if a.floatingFlyoutKind.Peek() != "" {
		t.Fatalf("expected matching seq 10 to clear floatingFlyoutKind, got %q", a.floatingFlyoutKind.Peek())
	}

	assertNoViewBugs(t, tt)
}

func TestNotificationExpandCopyActionsAndClear(t *testing.T) {
	a, _ := newTestApp(t)
	a.trackMockSessions = true
	var copiedText string
	var dismissedKeys []string
	var invokedActions []string
	var badges []int
	a.copyTextHook = func(text string) error {
		copiedText = text
		return nil
	}
	a.dismissNotifHook = func(serial, key string) error {
		dismissedKeys = append(dismissedKeys, serial+":"+key)
		return nil
	}
	a.invokeNotifActionHook = func(serial, key string, actionIdx int) (scrcpy.ActionInvokeResult, error) {
		invokedActions = append(invokedActions, serial+":"+key+"#"+string(rune('0'+actionIdx)))
		if actionIdx == 1 {
			return scrcpy.ActionNeedsRemoteInput, nil
		}
		return scrcpy.ActionInvoked, nil
	}
	a.badgeCountHook = func(n int) {
		badges = append(badges, n)
	}

	mockSt := scrcpy.DeviceStatus{
		State: scrcpy.StateConnected,
		Text:  "Phone A · 无线",
		Devices: []scrcpy.ConnectedDevice{
			{Serial: "SER001", State: "device", Model: "Phone A", IsWireless: true, Label: "Phone A · 无线"},
		},
		SelectedSerial: "SER001",
	}
	a.mu.Lock()
	resolved := a.resolveDeviceStatusLocked(mockSt)
	a.mu.Unlock()
	a.device.Set(resolved)

	now := time.Now().UnixMilli()
	actionMsg := scrcpy.DeviceNotification{
		Key:     "0|com.tencent.mm|100|null|10123",
		Package: "com.tencent.mm",
		Title:   "李四",
		Text:    "审批请确认",
		WhenMs:  now - 500,
		Actions: []scrcpy.NotificationAction{
			{Index: 0, Title: "标记已读", HasPendingIntent: true},
			{Index: 1, Title: "回复", HasPendingIntent: true},
		},
	}
	longMsg := scrcpy.DeviceNotification{
		Key:      "0|com.tencent.mm|101|null|10123",
		Package:  "com.tencent.mm",
		Title:    "张三",
		Text:     "第一行通知内容超出折叠预览长度需要展开才能完整阅读后续补充段落信息",
		FullText: "第一行通知内容超出折叠预览长度\n需要展开才能完整阅读后续补充段落信息\n第三行附加明细",
		WhenMs:   now - 1000,
	}
	secondMsg := scrcpy.DeviceNotification{
		Key:     "0|org.telegram.messenger|102|null|10124",
		Package: "org.telegram.messenger",
		Title:   "Dev Channel",
		Text:    "Build green",
		WhenMs:  now - 2000,
	}
	ongoingMsg := scrcpy.DeviceNotification{
		Key:       "0|com.iqoo.secure|103|null|1000",
		Package:   "com.iqoo.secure",
		IsOngoing: true,
		Title:     "手机管家",
		Text:      "后台守护中",
		WhenMs:    now - 5000,
	}

	a.applyNotificationsSnapshot("SER001", []scrcpy.DeviceNotification{actionMsg, longMsg, secondMsg, ongoingMsg}, false)

	tt := ui.NewTester(a.View, 900, 680)
	t.Cleanup(tt.Close)

	if err := tt.Click("手机通知"); err != nil {
		t.Fatal(err)
	}
	// Plain notifications have NO fabricated 标为已读 / 全部已读; only generic 全部清除 exists
	if tt.HasText("全部已读") || tt.HasText("标为已读") || !tt.HasText("全部清除") {
		t.Fatalf("unexpected read-action chrome in notification list, texts=%q", tt.Texts())
	}
	if _, hasFakeRead := tt.Find("标为已读 张三"); hasFakeRead {
		t.Fatal("did not expect fake 标为已读 action on notification without declared actions")
	}
	if tt.HasText("第三行附加明细") {
		t.Fatalf("did not expect collapsed notification to render 3rd line before expand, texts=%q", tt.Texts())
	}

	// Clicking a declared Notification.Action invokes invokeNotifActionHook
	if err := tt.Click("标记已读"); err != nil {
		t.Fatal(err)
	}
	if len(invokedActions) != 1 || invokedActions[0] != "SER001:0|com.tencent.mm|100|null|10123#0" || !tt.HasText("已执行：标记已读") {
		t.Fatalf("unexpected declared action execution: invoked=%v texts=%q", invokedActions, tt.Texts())
	}

	// Clicking a RemoteInput action falls back to launching main screen notifications
	if err := tt.Click("回复"); err != nil {
		t.Fatal(err)
	}
	if len(invokedActions) != 2 || a.showDevicePopover.Peek() || len(a.runningSessions.Peek()) != 1 {
		t.Fatalf("expected RemoteInput action to dismiss popover and launch mirror, invoked=%v open=%v sessions=%d",
			invokedActions, a.showDevicePopover.Peek(), len(a.runningSessions.Peek()))
	}

	// Reopen Notifications tab: expand and copy full text
	if err := tt.Click("手机通知"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("展开或收起 张三"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("第三行附加明细") {
		t.Fatalf("expected expanded notification full text visible, texts=%q", tt.Texts())
	}
	if err := tt.Click("复制内容"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(copiedText, "张三") || !strings.Contains(copiedText, "第三行附加明细") {
		t.Fatalf("expected copied full text, got %q", copiedText)
	}

	// Single dismiss removes notification & triggers dismissNotifHook
	if err := tt.Click("清除通知 张三"); err != nil {
		t.Fatal(err)
	}
	if len(dismissedKeys) != 1 || dismissedKeys[0] != "SER001:0|com.tencent.mm|101|null|10123" || badges[len(badges)-1] != 2 {
		t.Fatalf("unexpected single dismiss result: keys=%v badges=%v", dismissedKeys, badges)
	}
	// Identical poll stays suppressed; updated notification reappears
	a.applyNotificationsSnapshot("SER001", []scrcpy.DeviceNotification{actionMsg, longMsg, secondMsg, ongoingMsg}, true)
	tt.Frame()
	if badges[len(badges)-1] != 2 {
		t.Fatalf("expected dismissed notification suppressed on unchanged poll, badges=%v", badges)
	}
	updatedLong := longMsg
	updatedLong.Text = "又有新回复"
	updatedLong.FullText = "又有新回复"
	updatedLong.WhenMs = now
	a.applyNotificationsSnapshot("SER001", []scrcpy.DeviceNotification{actionMsg, updatedLong, secondMsg, ongoingMsg}, true)
	tt.Frame()
	if badges[len(badges)-1] != 3 || !tt.HasText("又有新回复") {
		t.Fatalf("expected updated notification to reappear and increment badge=3, badges=%v texts=%q", badges, tt.Texts())
	}

	// 全部清除 clears all remaining non-ongoing notifications, invokes hook for all 3, preserves ongoing notification
	if err := tt.Click("全部清除"); err != nil {
		t.Fatal(err)
	}
	if len(dismissedKeys) != 4 || badges[len(badges)-1] != 0 || !tt.HasText("暂无新通知") {
		t.Fatalf("expected 全部清除 to dismiss remaining 3 regular notifications & reset badge=0, keys=%v badges=%v texts=%q",
			dismissedKeys, badges, tt.Texts())
	}
	if len(a.notifications.Peek()) != 1 || !a.notifications.Peek()[0].IsOngoing {
		t.Fatalf("expected ongoing notification preserved after 全部清除, got %+v", a.notifications.Peek())
	}

	assertNoViewBugs(t, tt)
}

func TestKeepUnlockedSettingAndTempToggles(t *testing.T) {
	a, p := newTestApp(t)
	a.trackMockSessions = true
	a.mu.Lock()
	a.lastDevice = scrcpy.DeviceStatus{
		State:          scrcpy.StateConnected,
		SelectedSerial: "MOCK-SERIAL",
		Devices: []scrcpy.ConnectedDevice{
			{Serial: "MOCK-SERIAL", State: "device", Model: "V2507A", Label: "V2507A · 无线"},
		},
	}
	a.selectedSerial = "MOCK-SERIAL"
	a.mu.Unlock()
	a.device.Set(a.lastDevice)

	var (
		powerMu    sync.Mutex
		powerCalls []bool
	)
	a.setPhysicalDisplayPowerHook = func(_ context.Context, _ string, screenOff bool) error {
		powerMu.Lock()
		powerCalls = append(powerCalls, screenOff)
		powerMu.Unlock()
		return nil
	}

	type keepCall struct {
		serial string
		dur    time.Duration
	}
	startedCh := make(chan keepCall, 8)
	canceledCh := make(chan struct{}, 8)
	var lockTriggerMu sync.Mutex
	var triggerLockCh chan struct{}
	a.keepUnlockedHook = func(ctx context.Context, serial string, dur time.Duration, onAcquired func()) (bool, error) {
		onAcquired()
		startedCh <- keepCall{serial: serial, dur: dur}
		lockTriggerMu.Lock()
		ch := triggerLockCh
		lockTriggerMu.Unlock()
		select {
		case <-ctx.Done():
			canceledCh <- struct{}{}
			return false, nil
		case <-ch:
			return true, nil
		}
	}

	waitKeepActive := func(tt *ui.Tester, want bool) {
		t.Helper()
		deadline := time.Now().Add(800 * time.Millisecond)
		for time.Now().Before(deadline) {
			tt.Frame()
			if a.keepUnlockedActive.Peek() == want {
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for keepUnlockedActive=%v (got %v)", want, a.keepUnlockedActive.Peek())
	}

	waitPowerIdle := func(tt *ui.Tester) {
		t.Helper()
		deadline := time.Now().Add(800 * time.Millisecond)
		for time.Now().Before(deadline) {
			tt.Frame()
			if !a.physicalScreenPending.Peek() {
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
		t.Fatal("timed out waiting for physicalScreenPending=false")
	}

	tt := ui.NewTester(a.View, 900, 680)
	mainClosed := false
	t.Cleanup(func() {
		if !mainClosed {
			tt.Close()
		}
	})

	// 1. Settings Tab 2 no longer shows keep-unlocked duration presets, while TurnScreenOff (-S) persists
	if err := tt.Click("设置"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("电源与输入"); err != nil {
		t.Fatal(err)
	}
	tt.Scroll(ui.Point{X: 450, Y: 360}, 0, 220)
	if tt.HasText("15分钟") || tt.HasText("30分钟") || tt.HasText("60分钟") {
		t.Fatalf("expected legacy keep-unlocked duration presets removed from settings, texts=%q", tt.Texts())
	}
	if err := tt.Click("启动投屏时自动息屏"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("保存"); err != nil {
		t.Fatal(err)
	}
	loaded, err := config.Load(p)
	if err != nil {
		t.Fatalf("config.Load failed: %v", err)
	}
	if !loaded.Defaults.TurnScreenOff {
		t.Fatal("expected TurnScreenOff persisted true")
	}

	// 2. Toolbar one-shot Keep-Unlocked (3h = 180m) stays active after CloseAllSessions, cancels on manual click, and auto-invalidates on lock
	if err := tt.Click("防锁屏"); err != nil {
		t.Fatal(err)
	}
	select {
	case call := <-startedCh:
		if call.dur != 180*time.Minute || call.serial != "MOCK-SERIAL" {
			t.Fatalf("unexpected toolbar keep-unlocked call: %+v", call)
		}
	case <-time.After(800 * time.Millisecond):
		t.Fatal("expected keepUnlockedHook started from toolbar")
	}
	waitKeepActive(tt, true)
	if !tt.HasText("防锁 3h") {
		t.Fatalf("expected toolbar badge 防锁 3h, texts=%q", tt.Texts())
	}

	a.LaunchApp(0, false)
	tt.Frame()
	a.CloseAllSessions(false)
	tt.Frame()
	select {
	case <-canceledCh:
		t.Fatal("expected one-shot keep-unlocked NOT canceled when all sessions close")
	case <-time.After(60 * time.Millisecond):
	}
	if !a.keepUnlockedActive.Peek() {
		t.Fatal("expected keepUnlockedActive to stay true after CloseAllSessions")
	}

	if err := tt.Click("防锁屏"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-canceledCh:
	case <-time.After(800 * time.Millisecond):
		t.Fatal("expected keepUnlockedHook canceled on second toolbar click")
	}
	waitKeepActive(tt, false)

	// Re-enable and simulate device locking once -> auto-invalidates keep-unlocked and marks physicalScreenOff=true
	lockCh := make(chan struct{})
	lockTriggerMu.Lock()
	triggerLockCh = lockCh
	lockTriggerMu.Unlock()
	if err := tt.Click("防锁屏"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-startedCh:
	case <-time.After(800 * time.Millisecond):
		t.Fatal("expected keepUnlockedHook started before lock event")
	}
	waitKeepActive(tt, true)

	findTrayCtrlItem := func(prefix string) *mygo.MenuItem {
		t.Helper()
		for _, top := range a.buildTrayMenuItems() {
			if top.Label != "设备控制" {
				continue
			}
			for _, sub := range top.Submenu {
				if sub.Label == prefix || strings.HasPrefix(sub.Label, prefix+" (") {
					return sub
				}
			}
		}
		t.Fatalf("tray device control item %q not found", prefix)
		return nil
	}

	close(lockCh)
	waitKeepActive(tt, false)
	lockTriggerMu.Lock()
	triggerLockCh = nil
	lockTriggerMu.Unlock()
	if a.keepUnlockedRemainMin.Peek() != 0 {
		t.Fatalf("expected keepUnlockedRemainMin=0 after lock release, got %d", a.keepUnlockedRemainMin.Peek())
	}
	if !a.physicalScreenOff.Peek() {
		t.Fatal("expected physicalScreenOff=true after lock release")
	}
	if !a.deviceLocked.Peek() {
		t.Fatal("expected deviceLocked=true after lock release")
	}
	if a.footerTip.Peek() != "手机已锁屏，防锁屏已自动失效" {
		t.Fatalf("unexpected footer after lock auto-invalidation: %q", a.footerTip.Peek())
	}

	// While locked: toolbar, Control Center, and tray menu must disable both physical-screen-off and keep-unlocked.
	if info, ok := tt.AccessNamed("手机息屏"); !ok || !info.Disabled {
		t.Fatalf("expected toolbar 手机息屏 disabled when locked, got ok=%v info=%+v", ok, info)
	}
	if info, ok := tt.AccessNamed("防锁屏"); !ok || !info.Disabled {
		t.Fatalf("expected toolbar 防锁屏 disabled when locked, got ok=%v info=%+v", ok, info)
	}
	if screenTray := findTrayCtrlItem("物理息屏"); !screenTray.Disabled || screenTray.Checked {
		t.Fatalf("expected tray 物理息屏 disabled & unchecked when locked, got %+v", screenTray)
	}
	if keepTray := findTrayCtrlItem("防锁屏"); !keepTray.Disabled || keepTray.Checked {
		t.Fatalf("expected tray 防锁屏 disabled & unchecked when locked, got %+v", keepTray)
	}

	_ = tt.Click("防锁屏")
	_ = tt.Click("手机息屏")
	tt.Frame()
	select {
	case <-startedCh:
		t.Fatal("did not expect keepUnlockedHook started while device locked")
	case <-time.After(40 * time.Millisecond):
	}
	powerMu.Lock()
	if len(powerCalls) != 0 {
		powerMu.Unlock()
		t.Fatalf("did not expect physical screen hook called while locked, got %v", powerCalls)
	}
	powerMu.Unlock()

	a.ToggleKeepUnlockedAsync()
	tt.Frame()
	if a.footerTip.Peek() != scrcpy.ErrDeviceLocked.Error() {
		t.Fatalf("expected locked guard footer on ToggleKeepUnlockedAsync, got %q", a.footerTip.Peek())
	}
	a.TogglePhysicalScreenOffAsync()
	tt.Frame()
	if a.footerTip.Peek() != scrcpy.ErrDeviceLocked.Error() {
		t.Fatalf("expected locked guard footer on TogglePhysicalScreenOffAsync, got %q", a.footerTip.Peek())
	}

	// 3. Control Center: shows 已锁屏 and disables both tiles while locked; re-enables upon unlock
	if err := tt.Click("设备连接与快捷控制"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("已锁屏") {
		t.Fatalf("expected Control Center tiles to show 已锁屏 while locked, texts=%q", tt.Texts())
	}
	if info, ok := tt.AccessNamed("物理息屏"); !ok || !info.Disabled {
		t.Fatalf("expected Control Center 物理息屏 disabled while locked, got ok=%v info=%+v", ok, info)
	}
	if info, ok := tt.AccessNamed("切换防锁屏"); !ok || !info.Disabled {
		t.Fatalf("expected Control Center 切换防锁屏 disabled while locked, got ok=%v info=%+v", ok, info)
	}
	_ = tt.Click("物理息屏")
	_ = tt.Click("切换防锁屏")
	tt.Frame()
	select {
	case <-startedCh:
		t.Fatal("did not expect Control Center keepUnlockedHook while locked")
	case <-time.After(40 * time.Millisecond):
	}

	// Simulate unlocking phone -> tiles & tray re-enable cleanly
	a.applyQuickState(scrcpy.DeviceQuickState{
		DeviceLockedKnown:   true,
		DeviceLocked:        false,
		PhysicalScreenKnown: true,
		PhysicalScreenOff:   false,
	})
	tt.Frame()
	if a.deviceLocked.Peek() {
		t.Fatal("expected deviceLocked=false after unlock")
	}
	if info, ok := tt.AccessNamed("物理息屏"); !ok || info.Disabled {
		t.Fatalf("expected Control Center 物理息屏 re-enabled after unlock, got ok=%v info=%+v", ok, info)
	}
	if info, ok := tt.AccessNamed("切换防锁屏"); !ok || info.Disabled {
		t.Fatalf("expected Control Center 切换防锁屏 re-enabled after unlock, got ok=%v info=%+v", ok, info)
	}

	if err := tt.Click("物理息屏"); err != nil {
		t.Fatal(err)
	}
	waitPowerIdle(tt)
	if !a.physicalScreenOff.Peek() || !tt.HasText("已熄灭") {
		t.Fatalf("expected physical screen turned off, off=%v texts=%q", a.physicalScreenOff.Peek(), tt.Texts())
	}
	if err := tt.Click("物理息屏"); err != nil {
		t.Fatal(err)
	}
	waitPowerIdle(tt)
	if a.physicalScreenOff.Peek() || !tt.HasText("息屏不锁屏") {
		t.Fatalf("expected physical screen turned back on, off=%v texts=%q", a.physicalScreenOff.Peek(), tt.Texts())
	}
	powerMu.Lock()
	gotPowerCalls := slices.Clone(powerCalls)
	powerMu.Unlock()
	if !slices.Equal(gotPowerCalls, []bool{true, false}) {
		t.Fatalf("unexpected Control Center physical screen calls = %v, want [true false]", gotPowerCalls)
	}

	if err := tt.Click("切换防锁屏"); err != nil {
		t.Fatal(err)
	}
	select {
	case call := <-startedCh:
		if call.dur != 180*time.Minute {
			t.Fatalf("expected Control Center keep-unlocked duration 180m, got %v", call.dur)
		}
	case <-time.After(800 * time.Millisecond):
		t.Fatal("expected keepUnlockedHook started from Control Center")
	}
	waitKeepActive(tt, true)
	if !tt.HasText("剩余 3h") {
		t.Fatalf("expected remaining 3h text in Control Center, texts=%q", tt.Texts())
	}
	if tt.HasText("+1h") {
		t.Fatalf("expected redundant +1h button removed from Control Center, texts=%q", tt.Texts())
	}
	if screenTray := findTrayCtrlItem("物理息屏"); screenTray.Disabled || screenTray.Checked {
		t.Fatalf("expected tray 物理息屏 enabled & unchecked when unlocked/on, got %+v", screenTray)
	}
	if keepTray := findTrayCtrlItem("防锁屏"); keepTray.Disabled || !keepTray.Checked {
		t.Fatalf("expected tray 防锁屏 enabled & checked when active, got %+v", keepTray)
	}

	if err := tt.Click("立即锁屏休眠"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-canceledCh:
	case <-time.After(800 * time.Millisecond):
		t.Fatal("expected keepUnlockedHook canceled on SleepDeviceAsync")
	}
	waitKeepActive(tt, false)
	if !a.physicalScreenOff.Peek() || !a.deviceLocked.Peek() {
		t.Fatalf("expected physicalScreenOff=true and deviceLocked=true after SleepDeviceAsync, off=%v locked=%v", a.physicalScreenOff.Peek(), a.deviceLocked.Peek())
	}
	if info, ok := tt.AccessNamed("物理息屏"); !ok || !info.Disabled {
		t.Fatalf("expected 物理息屏 disabled after SleepDeviceAsync, got ok=%v info=%+v", ok, info)
	}
	if info, ok := tt.AccessNamed("切换防锁屏"); !ok || !info.Disabled {
		t.Fatalf("expected 切换防锁屏 disabled after SleepDeviceAsync, got ok=%v info=%+v", ok, info)
	}

	// Race guard: even if UI signal is still false, queryDeviceLockHook returning locked must block both toggles
	a.applyQuickState(scrcpy.DeviceQuickState{
		DeviceLockedKnown:   true,
		DeviceLocked:        false,
		PhysicalScreenKnown: true,
		PhysicalScreenOff:   false,
	})
	tt.Frame()
	a.queryDeviceLockHook = func(context.Context, string) (bool, bool) {
		return true, true
	}
	a.TogglePhysicalScreenOffAsync()
	waitPowerIdle(tt)
	if !a.deviceLocked.Peek() || a.physicalScreenOff.Peek() {
		t.Fatalf("expected lock-hook race guard to abort screen-off and set deviceLocked=true, locked=%v off=%v", a.deviceLocked.Peek(), a.physicalScreenOff.Peek())
	}
	if a.footerTip.Peek() != scrcpy.ErrDeviceLocked.Error() {
		t.Fatalf("expected ErrDeviceLocked footer after screen-off race guard, got %q", a.footerTip.Peek())
	}

	a.applyQuickState(scrcpy.DeviceQuickState{
		DeviceLockedKnown:   true,
		DeviceLocked:        false,
		PhysicalScreenKnown: true,
		PhysicalScreenOff:   false,
	})
	tt.Frame()
	a.ToggleKeepUnlockedAsync()
	deadline := time.Now().Add(800 * time.Millisecond)
	for time.Now().Before(deadline) {
		tt.Frame()
		if a.deviceLocked.Peek() {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if !a.deviceLocked.Peek() || a.keepUnlockedActive.Peek() {
		t.Fatalf("expected lock-hook race guard to abort keep-unlocked, locked=%v active=%v", a.deviceLocked.Peek(), a.keepUnlockedActive.Peek())
	}
	if a.footerTip.Peek() != scrcpy.ErrDeviceLocked.Error() {
		t.Fatalf("expected ErrDeviceLocked footer after keep-unlocked race guard, got %q", a.footerTip.Peek())
	}

	// Backend ErrDeviceLocked fallback guard (when queryDeviceLockHook is nil/unknown)
	a.queryDeviceLockHook = nil
	origPowerHook := a.setPhysicalDisplayPowerHook
	origKeepHook := a.keepUnlockedHook
	a.setPhysicalDisplayPowerHook = func(context.Context, string, bool) error {
		return scrcpy.ErrDeviceLocked
	}
	a.keepUnlockedHook = func(context.Context, string, time.Duration, func()) (bool, error) {
		return false, scrcpy.ErrDeviceLocked
	}
	a.applyQuickState(scrcpy.DeviceQuickState{
		DeviceLockedKnown:   true,
		DeviceLocked:        false,
		PhysicalScreenKnown: true,
		PhysicalScreenOff:   false,
	})
	tt.Frame()
	a.TogglePhysicalScreenOffAsync()
	waitPowerIdle(tt)
	if !a.deviceLocked.Peek() || a.physicalScreenOff.Peek() || a.footerTip.Peek() != scrcpy.ErrDeviceLocked.Error() {
		t.Fatalf("expected ErrDeviceLocked fallback on screen-off, locked=%v off=%v footer=%q", a.deviceLocked.Peek(), a.physicalScreenOff.Peek(), a.footerTip.Peek())
	}
	a.applyQuickState(scrcpy.DeviceQuickState{
		DeviceLockedKnown:   true,
		DeviceLocked:        false,
		PhysicalScreenKnown: true,
		PhysicalScreenOff:   false,
	})
	tt.Frame()
	a.ToggleKeepUnlockedAsync()
	deadline2 := time.Now().Add(800 * time.Millisecond)
	for time.Now().Before(deadline2) {
		tt.Frame()
		if a.deviceLocked.Peek() {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if !a.deviceLocked.Peek() || a.keepUnlockedActive.Peek() || a.footerTip.Peek() != scrcpy.ErrDeviceLocked.Error() {
		t.Fatalf("expected ErrDeviceLocked fallback on keep-unlocked, locked=%v active=%v footer=%q", a.deviceLocked.Peek(), a.keepUnlockedActive.Peek(), a.footerTip.Peek())
	}
	a.setPhysicalDisplayPowerHook = origPowerHook
	a.keepUnlockedHook = origKeepHook

	assertNoViewBugs(t, tt)
	tt.Close()
	mainClosed = true
}

func TestCastAudioPassThroughAndRelayHandoff(t *testing.T) {
	a, _ := newTestApp(t)
	a.trackMockSessions = true
	mockSt := scrcpy.DeviceStatus{
		State: scrcpy.StateConnected,
		Text:  "Pixel 9 Pro · 无线",
		Devices: []scrcpy.ConnectedDevice{
			{Serial: "SER001", State: "device", Model: "Pixel 9 Pro", IsWireless: true, Label: "Pixel 9 Pro · 无线"},
		},
		SelectedSerial: "SER001",
	}
	a.mu.Lock()
	resolved := a.resolveDeviceStatusLocked(mockSt)
	a.mu.Unlock()
	a.device.Set(resolved)
	a.applyQuickState(scrcpy.DeviceQuickState{
		BatteryLevel: 85,
		BatteryKnown: true,
		VolumeKnown:  true,
		VolumePct:     80,
		VolumeIndex:   120,
		VolumeMin:     0,
		VolumeMax:     150,
	})

	var (
		mu         sync.Mutex
		boostCalls []string
	)
	a.boostRemoteSubmixHook = func(_ context.Context, serial string) (scrcpy.RemoteSubmixBoostResult, error) {
		mu.Lock()
		boostCalls = append(boostCalls, serial)
		mu.Unlock()
		return scrcpy.RemoteSubmixBoostResult{Active: true, Applied: true, Cur: 150, Max: 150}, nil
	}

	trayHasLabel := func(want string) bool {
		var walk func(items []*mygo.MenuItem) bool
		walk = func(items []*mygo.MenuItem) bool {
			for _, it := range items {
				if it.Label == want {
					return true
				}
				if len(it.Submenu) > 0 && walk(it.Submenu) {
					return true
				}
			}
			return false
		}
		return walk(a.buildTrayMenuItems())
	}

	tt := ui.NewTester(a.View, 760, 560)
	t.Cleanup(tt.Close)

	// 1. Neither Control Center nor tray menu renders phone/WASAPI volume controls.
	if err := tt.Click("设备连接与快捷控制"); err != nil {
		t.Fatal(err)
	}
	if tt.HasText("媒体音量") || tt.HasText("投屏音量") || tt.HasExactText("投屏") || tt.HasText("屏幕亮度") || tt.HasText("播放 / 暂停") {
		t.Fatalf("did not expect removed volume/brightness/media controls in Control Center, texts=%q", tt.Texts())
	}
	for _, hidden := range []string{"静音", "投屏静音", "音量 -", "音量 +", "投屏音量 -", "投屏音量 +", "播放 / 暂停"} {
		if trayHasLabel(hidden) {
			t.Fatalf("did not expect tray item %q", hidden)
		}
	}

	// 2. Launch App A with audio: triggers remote_submix 100% pass-through without adding volume controls.
	a.LaunchAppFresh(0, false, false, false)
	tt.Frame()

	mu.Lock()
	gotBoosts := slices.Clone(boostCalls)
	mu.Unlock()
	if len(gotBoosts) != 1 || gotBoosts[0] != "SER001" {
		t.Fatalf("expected boostRemoteSubmixHook for SER001, got %v", gotBoosts)
	}
	if tt.HasText("投屏音量") || tt.HasExactText("投屏") {
		t.Fatalf("did not expect cast volume slider/badge during audio launch, texts=%q", tt.Texts())
	}

	// 3. Reconciling quick state when remote_submix is below max re-boosts pass-through to 100%.
	a.mu.Lock()
	a.lastSubmixBoostAt = time.Time{}
	a.mu.Unlock()
	a.reconcileCastAudioOnQuickState("SER001", scrcpy.DeviceQuickState{
		AudioRemoteSubmix: true,
		VolumeKnown:       true,
		VolumeIndex:       50,
		VolumeMin:         0,
		VolumeMax:         150,
	})
	mu.Lock()
	gotBoosts = slices.Clone(boostCalls)
	mu.Unlock()
	if len(gotBoosts) != 2 || gotBoosts[1] != "SER001" {
		t.Fatalf("expected re-boost on lowered remote_submix, got %v", gotBoosts)
	}

	// 4. Launch App B (WantsAudio=true, HasAudio=false), close App A -> relay takes over and preserves pass-through.
	a.LaunchMainDisplayWithOptions(false)
	tt.Frame()
	sessions := a.runningSessions.Peek()
	if len(sessions) != 2 {
		t.Fatalf("expected 2 running sessions before handoff, got %d", len(sessions))
	}
	a.CloseSession(sessions[0].ID, false)
	tt.Frame()

	a.mu.Lock()
	relayCount := len(a.audioRelays)
	a.mu.Unlock()
	if relayCount == 0 {
		t.Fatal("expected audio relay started on handoff")
	}
	mu.Lock()
	gotBoosts = slices.Clone(boostCalls)
	mu.Unlock()
	if len(gotBoosts) != 3 || gotBoosts[2] != "SER001" {
		t.Fatalf("expected relay handoff to trigger remote_submix pass-through, got %v", gotBoosts)
	}

	// 5. Close final session -> audio relay stops cleanly.
	a.CloseSession(sessions[1].ID, false)
	tt.Frame()
	a.mu.Lock()
	relayCountAfter := len(a.audioRelays)
	a.mu.Unlock()
	if relayCountAfter != 0 {
		t.Fatalf("expected audio relays stopped after closing all sessions, got %d", relayCountAfter)
	}

	assertNoViewBugs(t, tt)
}

func TestControlCenterNoReloadFlashWhenAlreadySynced(t *testing.T) {
	a, _ := newTestApp(t)
	mockSt := scrcpy.DeviceStatus{
		State: scrcpy.StateConnected,
		Text:  "Phone A · 无线",
		Devices: []scrcpy.ConnectedDevice{
			{Serial: "SER001", State: "device", Model: "Phone A", IsWireless: true, Label: "Phone A · 无线"},
		},
		SelectedSerial: "SER001",
	}

	a.mu.Lock()
	a.disableDeviceActions = false
	resolved := a.resolveDeviceStatusLocked(mockSt)
	a.lastDevice = resolved
	a.selectedSerial = "SER001"
	a.mu.Unlock()

	// 1. Cold device before initial notification sync requests fetch with spinner
	serial, fetch, showSpinner := a.shouldFetchNotifications(false)
	if serial != "SER001" || !fetch || !showSpinner {
		t.Fatalf("cold notifications should fetch with spinner, got serial=%q fetch=%v spinner=%v", serial, fetch, showSpinner)
	}

	// Once synced and ForwardNotifications is enabled (live watcher active), switching tabs skips ADB fetch
	a.applyNotificationsSnapshot("SER001", []scrcpy.DeviceNotification{
		{Key: "k1", Package: "com.tencent.mm", Title: "张三", Text: "你好"},
	}, false)
	if _, fetch, showSpinner = a.shouldFetchNotifications(false); fetch || showSpinner {
		t.Fatalf("synced live notifications should skip passive fetch, got fetch=%v spinner=%v", fetch, showSpinner)
	}
	a.mu.Lock()
	a.lastNotifSyncAt = time.Now().Add(-time.Minute)
	a.mu.Unlock()
	if _, fetch, showSpinner = a.shouldFetchNotifications(false); fetch || showSpinner {
		t.Fatalf("live-watched notifications should stay cached even after 60s, got fetch=%v spinner=%v", fetch, showSpinner)
	}
	// Explicit manual refresh fetches silently without hiding existing list behind a spinner
	if _, fetch, showSpinner = a.shouldFetchNotifications(true); !fetch || showSpinner {
		t.Fatalf("manual refresh should fetch without blocking spinner, got fetch=%v spinner=%v", fetch, showSpinner)
	}

	// With ForwardNotifications disabled, passive open respects 15s cache and refreshes silently when stale
	a.mu.Lock()
	a.cfg.Defaults.ForwardNotifications = false
	a.lastNotifSyncAt = time.Now()
	a.mu.Unlock()
	if _, fetch, showSpinner = a.shouldFetchNotifications(false); fetch || showSpinner {
		t.Fatalf("fresh cached notifications without watcher should skip fetch, got fetch=%v spinner=%v", fetch, showSpinner)
	}
	a.mu.Lock()
	a.lastNotifSyncAt = time.Now().Add(-controlCenterCacheTTL - time.Second)
	a.mu.Unlock()
	if _, fetch, showSpinner = a.shouldFetchNotifications(false); !fetch || showSpinner {
		t.Fatalf("stale cached notifications should refresh silently without spinner, got fetch=%v spinner=%v", fetch, showSpinner)
	}

	// 2. Background apps: cold fetch uses spinner, fresh cache skips, closed-app/stale/forced updates silently, disconnect resets
	if _, fetch, showSpinner = a.shouldFetchBackgroundApps(false); !fetch || !showSpinner {
		t.Fatalf("cold background apps should fetch with spinner, got fetch=%v spinner=%v", fetch, showSpinner)
	}
	a.mu.Lock()
	a.bgAppsSyncedSerial = "SER001"
	a.lastBgAppsSyncAt = time.Now()
	a.mu.Unlock()
	if _, fetch, showSpinner = a.shouldFetchBackgroundApps(false); fetch || showSpinner {
		t.Fatalf("fresh background apps should skip passive fetch, got fetch=%v spinner=%v", fetch, showSpinner)
	}
	if _, fetch, showSpinner = a.shouldFetchBackgroundApps(true); !fetch || showSpinner {
		t.Fatalf("forced background apps refresh should run without spinner, got fetch=%v spinner=%v", fetch, showSpinner)
	}
	a.recordClosedBackgroundApp("com.android.settings")
	if _, fetch, showSpinner = a.shouldFetchBackgroundApps(false); !fetch || showSpinner {
		t.Fatalf("after closing an app, background apps should reconcile silently, got fetch=%v spinner=%v", fetch, showSpinner)
	}
	a.mu.Lock()
	a.lastBgAppsSyncAt = time.Now().Add(-controlCenterCacheTTL - time.Second)
	a.mu.Unlock()
	if _, fetch, showSpinner = a.shouldFetchBackgroundApps(false); !fetch || showSpinner {
		t.Fatalf("stale background apps should refresh silently without spinner, got fetch=%v spinner=%v", fetch, showSpinner)
	}
	a.clearBackgroundApps()
	if _, fetch, showSpinner = a.shouldFetchBackgroundApps(false); !fetch || !showSpinner {
		t.Fatalf("after clearBackgroundApps (disconnect), cold fetch with spinner should re-arm, got fetch=%v spinner=%v", fetch, showSpinner)
	}

	// 3. UI defense-in-depth: existing notifications stay visible even if loadingNotifs is true
	a.mu.Lock()
	a.disableDeviceActions = true
	a.mu.Unlock()
	a.device.Set(resolved)
	a.loadingNotifs.Set(true)

	tt := ui.NewTester(a.View, 760, 560)
	t.Cleanup(tt.Close)
	if err := tt.Click("手机通知"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("你好") || tt.HasText("正在读取手机通知...") {
		t.Fatalf("expected existing notification visible without loading spinner flash, texts=%q", tt.Texts())
	}
	assertNoViewBugs(t, tt)
}

func TestCardQuickRatioSubmenuAndPortraitLockGuard(t *testing.T) {
	a, p := newTestApp(t)
	a.mu.Lock()
	a.pkgOrientLocks["com.android.settings"] = scrcpy.AppOrientPortraitLocked
	a.pkgOrientLocks["com.tencent.mm"] = scrcpy.AppOrientFlexible
	var launched [][]string
	a.launchArgsHook = func(args []string) {
		launched = append(launched, args)
	}
	a.mu.Unlock()

	tt := ui.NewTester(a.View, 760, 560)
	t.Cleanup(tt.Close)

	// 1. Flexible app (WeChat): right-click quick submenu switches to 16:9, keeps -x on launch, switches to 2:3, and restores follow-global.
	if err := tt.RightClick("WeChat"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("窗口比例", "16:9 宽屏"); err != nil {
		t.Fatalf("ChooseMenuItem 窗口比例->16:9 failed: %v", err)
	}
	loaded, err := config.Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if !scrcpy.IsLandscapeDisplay(loaded.Apps[1].Display) || !scrcpy.DisplayMatchesRatio(loaded.Apps[1].Display, 1920, 1080) {
		t.Fatalf("expected WeChat switched to 16:9 landscape, got %q", loaded.Apps[1].Display)
	}

	if err := tt.Click("WeChat"); err != nil {
		t.Fatal(err)
	}
	if len(launched) == 0 || !slices.Contains(launched[len(launched)-1], "-x") {
		t.Fatalf("expected flexible app in 16:9 to keep -x flag, got %v", launched)
	}

	if err := tt.RightClick("WeChat"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("窗口比例", "2:3 宽竖"); err != nil {
		t.Fatal(err)
	}
	loaded, err = config.Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if !scrcpy.DisplayMatchesRatio(loaded.Apps[1].Display, 720, 1080) {
		t.Fatalf("expected WeChat switched to 2:3 portrait, got %q", loaded.Apps[1].Display)
	}

	if err := tt.RightClick("WeChat"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("窗口比例", "跟随全局"); err != nil {
		t.Fatal(err)
	}
	loaded, err = config.Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Apps[1].Display != "" {
		t.Fatalf("expected WeChat follow-global cleared Display, got %q", loaded.Apps[1].Display)
	}

	// 2. Portrait-locked app (Settings): submenu marks landscape with 锁竖屏, Edit warns, landscape launch omits -x, 2:3 keeps -x.
	if err := tt.RightClick("Settings"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("窗口比例", "16:9 宽屏（锁竖屏）"); err != nil {
		t.Fatalf("expected locked-portrait suffix on landscape ratio item, got %v", err)
	}
	if err := tt.RightClick("Settings"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("编辑应用..."); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("该应用锁定竖屏，横屏启动将自动关闭实时缩放防闪烁") {
		t.Fatalf("expected portrait-lock landscape warning in Edit dialog, texts=%q", tt.Texts())
	}
	if err := tt.Click("2:3 宽竖"); err != nil {
		t.Fatal(err)
	}
	if tt.HasText("横屏启动将自动关闭实时缩放防闪烁") || !tt.HasText("检测到该应用锁定竖屏") {
		t.Fatalf("expected amber landscape warning replaced by muted hint when switching to 2:3, texts=%q", tt.Texts())
	}
	if err := tt.Click("取消"); err != nil {
		t.Fatal(err)
	}

	beforeLaunchCount := len(launched)
	if err := tt.Click("Settings"); err != nil {
		t.Fatal(err)
	}
	if len(launched) != beforeLaunchCount+1 {
		t.Fatalf("expected Settings launch recorded")
	}
	lockedLandscapeArgs := launched[len(launched)-1]
	if slices.Contains(lockedLandscapeArgs, "-x") {
		t.Fatalf("expected portrait-locked app in 16:9 to omit -x flag, got %v", lockedLandscapeArgs)
	}
	if !tt.HasText("已关闭实时缩放防闪烁") {
		t.Fatalf("expected footer compat notice on portrait-locked landscape launch, texts=%q", tt.Texts())
	}

	if err := tt.RightClick("Settings"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("窗口比例", "2:3 宽竖"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Settings"); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(launched[len(launched)-1], "-x") {
		t.Fatalf("expected portrait-locked app in 2:3 portrait to keep -x flag, got %v", launched[len(launched)-1])
	}

	// 3. Runtime portrait conflict observation updates compat protection for dynamically locked apps (e.g. WeChat).
	if err := tt.RightClick("WeChat"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("窗口比例", "16:9 宽屏"); err != nil {
		t.Fatal(err)
	}
	a.markRuntimePortraitLocked("com.tencent.mm")
	tt.Frame()
	if err := tt.Click("WeChat"); err != nil {
		t.Fatal(err)
	}
	if slices.Contains(launched[len(launched)-1], "-x") {
		t.Fatalf("expected runtime portrait-locked app in 16:9 to omit -x flag, got %v", launched[len(launched)-1])
	}

	assertNoViewBugs(t, tt)
}

func TestCustomSegmentedAndSwitchRowInteractions(t *testing.T) {
	sel := ui.NewSignal(0)
	sw := ui.NewSignal(false)
	disSw := ui.NewSignal(false)

	view := func() {
		ui.Current().SetThemes(appLightTheme, appDarkTheme)
		ui.Column().Children(func() {
			renderSegmentedLabels(sel, "测试分段", "选项一", "选项二", "选项三")
			renderSwitchRow(sw, "启用特性", "测试切换开关行", nil)
			renderSwitchRow(disSw, "禁用开关", "不可交互状态", func() bool { return true })
		})
	}

	tt := ui.NewTesterWith(view, 420, 260, ui.TesterOptions{Dark: true})
	t.Cleanup(tt.Close)

	if err := tt.Click("选项二"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	if got := sel.Peek(); got != 1 {
		t.Fatalf("expected click on second segment to select index 1, got %d", got)
	}

	tt.Key(0, ui.KeyRight)
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	if got := sel.Peek(); got != 2 {
		t.Fatalf("expected Right arrow to advance selection to index 2, got %d", got)
	}

	tt.Key(0, ui.KeyLeft)
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	if got := sel.Peek(); got != 1 {
		t.Fatalf("expected Left arrow to move selection back to index 1, got %d", got)
	}

	if err := tt.Click("启用特性"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	if !sw.Peek() {
		t.Fatal("expected full-row switch click to enable toggle")
	}

	if err := tt.Click("启用特性"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	if sw.Peek() {
		t.Fatal("expected second switch row click to disable toggle")
	}

	_ = tt.Click("禁用开关")
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	if disSw.Peek() {
		t.Fatal("expected disabled switch row not to toggle on click")
	}

	assertNoViewBugs(t, tt)
}

func TestNarrowWindowActionBarNoClip(t *testing.T) {
	for _, dark := range []bool{false, true} {
		a, _ := newTestApp(t)
		tt := ui.NewTesterWith(a.View, 560, 440, ui.TesterOptions{Dark: dark})
		t.Cleanup(tt.Close)
		tt.SetTitleBar(ui.TitleBar{Height: 44, Right: 138, Bottom: 44})

		searchRect, okSearch := tt.Find("搜索已添加应用")
		addRect, okAdd := tt.Find("+ 添加")
		if !okSearch || !okAdd {
			t.Fatalf("dark=%v: expected search and add controls at 560x440 (search=%v add=%v)", dark, okSearch, okAdd)
		}
		if searchRect.X < 0 || addRect.X < 0 || addRect.X+addRect.W > 560 {
			t.Fatalf("dark=%v: action bar clipped at 560x440: search=%+v add=%+v", dark, searchRect, addRect)
		}
		assertNoViewBugs(t, tt)
	}
}

func TestKeepBackgroundAppsExemptFromTasksCleanup(t *testing.T) {
	a, _ := newTestApp(t)
	a.trackMockSessions = true
	var stoppedMu sync.Mutex
	var stopped []string
	a.forceStopHook = func(serial, pkg string) {
		stoppedMu.Lock()
		stopped = append(stopped, serial+":"+pkg)
		stoppedMu.Unlock()
	}
	takeStopped := func() []string {
		stoppedMu.Lock()
		defer stoppedMu.Unlock()
		out := slices.Clone(stopped)
		stopped = nil
		return out
	}

	mockSt := scrcpy.DeviceStatus{
		State: scrcpy.StateConnected,
		Text:  "Phone A · 无线",
		Devices: []scrcpy.ConnectedDevice{
			{Serial: "SER001", State: "device", Model: "Phone A", IsWireless: true, Label: "Phone A · 无线"},
		},
		SelectedSerial: "SER001",
	}
	a.mu.Lock()
	resolved := a.resolveDeviceStatusLocked(mockSt)
	a.mu.Unlock()
	a.device.Set(resolved)

	if err := a.UpdateApp(1, "WeChat", "com.tencent.mm", "", true, "never", ""); err != nil {
		t.Fatalf("UpdateApp WeChat never failed: %v", err)
	}
	a.setAppCatalog([]scrcpy.DeviceAppItem{
		{Name: "Bilibili", Package: "tv.danmaku.bili", IsSystem: false},
	}, "SER001", false)
	a.backgroundApps.Set([]scrcpy.DeviceBackgroundApp{
		{Package: "com.tencent.mm", ActiveProc: true, FromRecent: true},
		{Package: "tv.danmaku.bili", ActiveProc: true, FromRecent: true},
	})

	tt := ui.NewTester(a.View, 760, 560)
	t.Cleanup(tt.Close)

	// Launch and close both WeChat (StopOnClose="never") and Settings (StopOnClose="") without force-stop.
	if err := tt.Click("WeChat"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Settings"); err != nil {
		t.Fatal(err)
	}
	if len(a.runningSessions.Peek()) != 2 {
		t.Fatalf("expected 2 running sessions, got %d", len(a.runningSessions.Peek()))
	}
	a.CloseAllSessions(false)
	tt.Frame()

	regularOnly := a.buildBackgroundAppDisplays(
		a.backgroundApps.Peek(),
		a.recentClosedBg.Peek(),
		a.runningSessions.Peek(),
		a.cards.Peek(),
		a.appCatalog.Peek(),
		false,
		false,
	)
	for _, it := range regularOnly {
		if strings.EqualFold(it.Package, "com.tencent.mm") {
			t.Fatalf("did not expect keep-background WeChat in regular-only count, got %+v", regularOnly)
		}
	}
	withKeepBg := a.buildBackgroundAppDisplays(
		a.backgroundApps.Peek(),
		a.recentClosedBg.Peek(),
		a.runningSessions.Peek(),
		a.cards.Peek(),
		a.appCatalog.Peek(),
		false,
		true,
	)
	foundWeChatKeep := false
	for _, it := range withKeepBg {
		if strings.EqualFold(it.Package, "com.tencent.mm") && it.KeepBg {
			foundWeChatKeep = true
		}
	}
	if !foundWeChatKeep {
		t.Fatalf("expected keep-background WeChat classified as KeepBg=true when includeKeepBg=true, got %+v", withKeepBg)
	}

	// Open Tasks tab: sees Settings + Bilibili, while WeChat is collapsed into 常驻 (1).
	if err := tt.Click("任务与后台"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	if !tt.HasText("手机后台运行 (2)") || !tt.HasText("Settings") || !tt.HasText("Bilibili") {
		t.Fatalf("expected Settings and Bilibili in background section, texts=%q", tt.Texts())
	}
	if _, ok := tt.Find("显示或隐藏常驻后台"); !ok || !tt.HasText("常驻 (1)") {
		t.Fatalf("expected 常驻 (1) toggle chip in Tasks tab, texts=%q", tt.Texts())
	}
	if _, ok := tt.Find("打开后台应用 WeChat"); ok || tt.HasText("停止后台 WeChat") {
		t.Fatalf("expected keep-background WeChat collapsed by default in Tasks background list, texts=%q", tt.Texts())
	}

	// Bulk "清理后台" stops Settings and Bilibili, never WeChat, and reveals empty state + "显示 1 个常驻后台".
	if err := tt.Click("清理后台"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	gotStopped := takeStopped()
	if !slices.Contains(gotStopped, "SER001:com.android.settings") || !slices.Contains(gotStopped, "SER001:tv.danmaku.bili") {
		t.Fatalf("expected Settings and Bilibili stopped by 清理后台, got %v", gotStopped)
	}
	if slices.Contains(gotStopped, "SER001:com.tencent.mm") {
		t.Fatalf("did not expect 清理后台 to stop keep-background WeChat, got %v", gotStopped)
	}
	if !tt.HasText("暂无运行中的投屏窗口") || !tt.HasText("显示 1 个常驻后台") {
		t.Fatalf("expected empty task state + 显示 1 个常驻后台 button, texts=%q", tt.Texts())
	}

	// Expand resident background apps via empty-state button: read-only row (clickable to open, no stop or bulk clear).
	if err := tt.Click("显示 1 个常驻后台"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("常驻后台 (1)") || !tt.HasText("常驻") {
		t.Fatalf("expected 常驻后台 (1) header and 常驻 pill when expanded, texts=%q", tt.Texts())
	}
	if _, ok := tt.Find("打开后台应用 WeChat"); !ok {
		t.Fatalf("expected 打开后台应用 WeChat visible when 常驻后台 expanded, texts=%q", tt.Texts())
	}
	if _, ok := tt.Find("停止后台 WeChat"); ok {
		t.Fatalf("did not expect 停止后台 WeChat button on read-only resident row, texts=%q", tt.Texts())
	}
	if _, ok := tt.Find("清理后台"); ok {
		t.Fatalf("did not expect 清理后台 button when only 常驻后台 items are present, texts=%q", tt.Texts())
	}

	// Clicking resident row opens WeChat in a virtual display.
	if err := tt.Click("打开后台应用 WeChat"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(a.runningSessions.Peek()) != 1 {
		t.Fatalf("expected WeChat launched from resident list, sessions=%d texts=%q", len(a.runningSessions.Peek()), tt.Texts())
	}

	// Closing WeChat keeps it out of recentClosedBg and still visible read-only under 常驻后台 (1); collapsing via chip restores empty state.
	a.CloseAllSessions(false)
	tt.Frame()
	if err := tt.Click("任务与后台"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	if !tt.HasText("常驻后台 (1)") {
		t.Fatalf("expected 常驻后台 (1) still shown when expanded after closing WeChat, texts=%q", tt.Texts())
	}
	if _, ok := tt.Find("停止后台 WeChat"); ok {
		t.Fatalf("did not expect 停止后台 WeChat after reopening Tasks, texts=%q", tt.Texts())
	}
	if err := tt.Click("显示或隐藏常驻后台"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("暂无运行中的投屏窗口") || !tt.HasText("显示 1 个常驻后台") {
		t.Fatalf("expected Tasks collapsed back to empty state + 显示 1 个常驻后台, texts=%q", tt.Texts())
	}

	// Direct ForceStopAllBackgroundApps defense-in-depth skips WeChat while stopping Bilibili.
	a.ForceStopAllBackgroundApps([]string{"com.tencent.mm", "tv.danmaku.bili"})
	tt.Frame()
	gotStopped = takeStopped()
	if len(gotStopped) != 1 || gotStopped[0] != "SER001:tv.danmaku.bili" {
		t.Fatalf("expected ForceStopAllBackgroundApps to skip com.tencent.mm and stop only tv.danmaku.bili, got %v", gotStopped)
	}

	// Close Tasks popover, then verify card context menu "停止手机后台" still explicitly stops WeChat.
	tt.Key(ui.Cmd, ui.KeyT)
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	if err := tt.RightClick("WeChat"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("停止手机后台"); err != nil {
		t.Fatalf("expected explicit 停止手机后台 menu item on WeChat card, got %v", err)
	}
	tt.Frame()
	gotStopped = takeStopped()
	if len(gotStopped) != 1 || gotStopped[0] != "SER001:com.tencent.mm" {
		t.Fatalf("expected explicit card stop to invoke force-stop on com.tencent.mm, got %v", gotStopped)
	}

	// Re-seed cached ADB background snapshot with WeChat, expand resident view, and verify toggling Edit dialog between 跟随默认 and 保持后台 updates rows/actions reactively.
	a.backgroundApps.Set([]scrcpy.DeviceBackgroundApp{
		{Package: "com.tencent.mm", ActiveProc: true, FromRecent: true},
	})
	a.showKeepBgApps.Set(true)
	tt.Frame()

	if err := tt.RightClick("WeChat"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("编辑应用..."); err != nil {
		t.Fatal(err)
	}
	tt.Scroll(ui.Point{X: 380, Y: 320}, 0, 180)
	if err := tt.Click("跟随默认"); err != nil {
		t.Fatalf("click 跟随默认 failed: %v", err)
	}
	if err := tt.Click("保存"); err != nil {
		t.Fatal(err)
	}

	if err := tt.Click("任务与后台"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	if !tt.HasText("手机后台运行 (1)") {
		t.Fatalf("expected WeChat to appear in background list after switching to 跟随默认, texts=%q", tt.Texts())
	}
	if _, ok := tt.Find("打开后台应用 WeChat"); !ok {
		t.Fatalf("expected 打开后台应用 WeChat button when WeChat follows default, texts=%q", tt.Texts())
	}
	if _, ok := tt.Find("停止后台 WeChat"); !ok {
		t.Fatalf("expected 停止后台 WeChat restored when WeChat follows default, texts=%q", tt.Texts())
	}
	if _, ok := tt.Find("清理后台"); !ok {
		t.Fatalf("expected 清理后台 restored when WeChat follows default, texts=%q", tt.Texts())
	}

	tt.Key(ui.Cmd, ui.KeyT)
	tt.Advance(250 * time.Millisecond)
	tt.Frame()

	if err := tt.RightClick("WeChat"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("编辑应用..."); err != nil {
		t.Fatal(err)
	}
	tt.Scroll(ui.Point{X: 380, Y: 320}, 0, 180)
	if err := tt.Click("保持后台"); err != nil {
		t.Fatalf("click 保持后台 failed: %v", err)
	}
	if err := tt.Click("保存"); err != nil {
		t.Fatal(err)
	}

	if err := tt.Click("任务与后台"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	if !tt.HasText("常驻后台 (1)") || !tt.HasText("常驻") {
		t.Fatalf("expected 常驻后台 (1) and 常驻 pill after restoring 保持后台 while expanded, texts=%q", tt.Texts())
	}
	if _, ok := tt.Find("停止后台 WeChat"); ok {
		t.Fatalf("expected 停止后台 WeChat removed after restoring 保持后台, texts=%q", tt.Texts())
	}
	if _, ok := tt.Find("清理后台"); ok {
		t.Fatalf("expected 清理后台 removed after restoring 保持后台, texts=%q", tt.Texts())
	}

	// Collapsing back hides the resident list and shows the empty state + toggle button.
	if err := tt.Click("显示或隐藏常驻后台"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("暂无运行中的投屏窗口") || !tt.HasText("显示 1 个常驻后台") {
		t.Fatalf("expected empty state + 显示 1 个常驻后台 after collapsing, texts=%q", tt.Texts())
	}
	if _, ok := tt.Find("打开后台应用 WeChat"); ok {
		t.Fatalf("expected 打开后台应用 WeChat hidden when collapsed, texts=%q", tt.Texts())
	}

	assertNoViewBugs(t, tt)
}

func TestRuntimeOrientationSyncProbeAndCache(t *testing.T) {
	tmp := t.TempDir()
	p := paths.NewForRoot(tmp)

	v51 := filepath.Join(p.RuntimeDir(), "v5.1")
	if err := os.MkdirAll(v51, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(v51, "scrcpy.exe"), []byte("exe"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p.ActiveRuntimeFile(), []byte("v5.1\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg := &config.AppConfig{
		Defaults: config.DefaultDefaults(),
		Apps: []config.AppEntry{
			{Name: "红果免费短剧", Package: "com.phoenix.read"},
			{Name: "WeChat", Package: "com.tencent.mm", NoAudio: true},
			{Name: "Weather", Package: "com.vivo.weather"},
		},
	}
	if err := config.Save(p, cfg); err != nil {
		t.Fatal(err)
	}
	appsJSONBefore, err := os.ReadFile(p.ConfigPath())
	if err != nil {
		t.Fatal(err)
	}

	dev1 := scrcpy.ConnectedDevice{
		Serial: "dev-1-serial",
		Model:  "V2507A",
		Label:  "V2507A",
	}
	dev2 := scrcpy.ConnectedDevice{
		Serial: "dev-2-serial",
		Model:  "Pixel9",
		Label:  "Pixel9",
	}
	dev1Key := scrcpy.DeviceCatalogKey(dev1)

	a := New(p, cfg, nil)
	a.disableNativeLaunch = true
	a.disableDeviceActions = true
	a.mu.Lock()
	a.selectedSerial = dev1.Serial
	a.lastDevice = scrcpy.DeviceStatus{
		State:          scrcpy.StateConnected,
		SelectedSerial: dev1.Serial,
		Devices:        []scrcpy.ConnectedDevice{dev1},
	}
	a.queryStaticOrientHook = func(_ context.Context, _ string, _ []string) map[string]scrcpy.AppOrientationLock {
		return map[string]scrcpy.AppOrientationLock{
			"com.phoenix.read": scrcpy.AppOrientFlexible,
			"com.tencent.mm":   scrcpy.AppOrientFlexible,
			"com.vivo.weather": scrcpy.AppOrientPortraitLocked,
		}
	}
	a.queryRunningOrientHook = func(_ context.Context, _ string) map[string]scrcpy.AppOrientationLock {
		return map[string]scrcpy.AppOrientationLock{
			"com.phoenix.read":  scrcpy.AppOrientPortraitLocked,
			"com.bbk.launcher2": scrcpy.AppOrientPortraitLocked,
		}
	}
	a.mu.Unlock()

	// 1. Sync merges static launcher locks + running root activities, persists configured apps only, never modifies apps.json.
	a.SyncAppOrientationLocksAsync()

	if locked, rt := a.PackageOrientationStatus("com.phoenix.read"); !locked || !rt {
		t.Fatalf("expected Hongguo portrait-locked from runtime sync, got locked=%v rt=%v", locked, rt)
	}
	if locked, rt := a.PackageOrientationStatus("com.tencent.mm"); locked || rt {
		t.Fatalf("expected WeChat flexible initially, got locked=%v rt=%v", locked, rt)
	}
	if locked, rt := a.PackageOrientationStatus("com.vivo.weather"); !locked || rt {
		t.Fatalf("expected Weather portrait-locked from static metadata, got locked=%v rt=%v", locked, rt)
	}

	diskCache := scrcpy.LoadAppOrientationCache(p)
	if diskCache.Devices[dev1Key]["com.phoenix.read"] != "portrait" {
		t.Fatalf("expected Hongguo persisted in orientation.json, got %+v", diskCache.Devices)
	}
	if _, leaked := diskCache.Devices[dev1Key]["com.bbk.launcher2"]; leaked {
		t.Fatalf("did not expect unconfigured launcher persisted in orientation.json: %+v", diskCache.Devices)
	}
	appsJSONAfter, err := os.ReadFile(p.ConfigPath())
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(appsJSONBefore, appsJSONAfter) {
		t.Fatalf("expected data/apps.json untouched by orientation cache")
	}

	// 2. Fresh App instance hydrates dev1's cached runtime lock before any live ADB probe.
	a2 := New(p, cfg, nil)
	a2.disableNativeLaunch = true
	a2.disableDeviceActions = true
	a2.mu.Lock()
	a2.selectedSerial = dev1.Serial
	a2.lastDevice = scrcpy.DeviceStatus{
		State:          scrcpy.StateConnected,
		SelectedSerial: dev1.Serial,
		Devices:        []scrcpy.ConnectedDevice{dev1, dev2},
	}
	a2.mu.Unlock()
	a2.hydrateRuntimeOrientationCache(dev1Key)

	if locked, rt := a2.PackageOrientationStatus("com.phoenix.read"); !locked || !rt {
		t.Fatalf("expected fresh App to hydrate Hongguo portrait lock from cache, got locked=%v rt=%v", locked, rt)
	}

	// 3. Switching devices isolates per-device cache and restores when switching back.
	a2.SelectDevice(dev2.Serial)
	if locked, rt := a2.PackageOrientationStatus("com.phoenix.read"); locked || rt {
		t.Fatalf("expected dev2 not to inherit dev1 orientation cache, got locked=%v rt=%v", locked, rt)
	}
	a2.SelectDevice(dev1.Serial)
	if locked, rt := a2.PackageOrientationStatus("com.phoenix.read"); !locked || !rt {
		t.Fatalf("expected switching back to dev1 to restore cached Hongguo lock, got locked=%v rt=%v", locked, rt)
	}

	// 4. Post-launch probe retries when first attempt misses, records portrait lock, and later clears if flexible.
	var attempts atomic.Int32
	a2.mu.Lock()
	a2.runtimeOrientProbeDelays = []time.Duration{5 * time.Millisecond, 5 * time.Millisecond}
	a2.queryRunningOrientHook = func(_ context.Context, _ string) map[string]scrcpy.AppOrientationLock {
		if attempts.Add(1) == 1 {
			return nil
		}
		return map[string]scrcpy.AppOrientationLock{
			"com.tencent.mm": scrcpy.AppOrientPortraitLocked,
		}
	}
	a2.mu.Unlock()

	a2.probeLaunchedAppOrientationAsync(dev1.Serial, dev1Key, "com.tencent.mm", make(chan struct{}), nil)
	if got := attempts.Load(); got != 2 {
		t.Fatalf("expected 2 probe attempts (retry after miss), got %d", got)
	}
	if locked, rt := a2.PackageOrientationStatus("com.tencent.mm"); !locked || !rt {
		t.Fatalf("expected WeChat portrait-locked after probe retry, got locked=%v rt=%v", locked, rt)
	}
	diskCache = scrcpy.LoadAppOrientationCache(p)
	if diskCache.Devices[dev1Key]["com.tencent.mm"] != "portrait" {
		t.Fatalf("expected WeChat persisted as portrait, got %+v", diskCache.Devices[dev1Key])
	}

	a2.mu.Lock()
	a2.queryRunningOrientHook = func(_ context.Context, _ string) map[string]scrcpy.AppOrientationLock {
		return map[string]scrcpy.AppOrientationLock{
			"com.tencent.mm": scrcpy.AppOrientFlexible,
		}
	}
	a2.mu.Unlock()
	a2.probeLaunchedAppOrientationAsync(dev1.Serial, dev1Key, "com.tencent.mm", make(chan struct{}), nil)
	if locked, rt := a2.PackageOrientationStatus("com.tencent.mm"); locked || rt {
		t.Fatalf("expected WeChat portrait lock cleared after flexible observation, got locked=%v rt=%v", locked, rt)
	}
	diskCache = scrcpy.LoadAppOrientationCache(p)
	if diskCache.Devices[dev1Key]["com.tencent.mm"] != "flexible" {
		t.Fatalf("expected WeChat updated to flexible in cache, got %+v", diskCache.Devices[dev1Key])
	}

	// 5. Same-session portraitConflict guard prevents flexible probe from downgrading portrait lock.
	a2.markRuntimePortraitLocked("com.tencent.mm")
	var conflict atomic.Bool
	conflict.Store(true)
	a2.probeLaunchedAppOrientationAsync(dev1.Serial, dev1Key, "com.tencent.mm", make(chan struct{}), &conflict)
	if locked, rt := a2.PackageOrientationStatus("com.tencent.mm"); !locked || !rt {
		t.Fatalf("expected portraitConflict guard to prevent downgrade, got locked=%v rt=%v", locked, rt)
	}

	// 6. Explicit static portrait lock is never downgraded by a runtime flexible observation.
	a2.mu.Lock()
	a2.pkgOrientLocks["com.vivo.weather"] = scrcpy.AppOrientPortraitLocked
	a2.mu.Unlock()
	a2.recordRuntimeOrientationObservation(dev1Key, "com.vivo.weather", scrcpy.AppOrientFlexible)
	if locked, rt := a2.PackageOrientationStatus("com.vivo.weather"); !locked || rt {
		t.Fatalf("expected static portrait lock preserved over runtime flexible, got locked=%v rt=%v", locked, rt)
	}
}

func TestOpenAppPermissionsAndCardMenu(t *testing.T) {
	a, _ := newTestApp(t)
	a.trackMockSessions = true
	a.mu.Lock()
	a.selectedSerial = "SER001"
	a.cfg.Defaults.AfterLaunch = "exit"
	// Append an invalid-package card to verify the menu item is omitted for invalid packages.
	a.cfg.Apps = append(a.cfg.Apps, config.AppEntry{Name: "BadApp", Package: "bad pkg"})
	var launchedArgs [][]string
	a.launchArgsHook = func(args []string) {
		launchedArgs = append(launchedArgs, args)
	}
	type permCall struct {
		serial    string
		displayID int
		pkg       string
	}
	var permCalls []permCall
	var permMu sync.Mutex
	permFallback := false
	permCh := make(chan permCall, 8)
	a.openAppPermissionsHook = func(_ context.Context, serial string, displayID int, pkg string) (bool, error) {
		call := permCall{serial: serial, displayID: displayID, pkg: pkg}
		permMu.Lock()
		permCalls = append(permCalls, call)
		fb := permFallback
		permMu.Unlock()
		permCh <- call
		return fb, nil
	}
	a.mu.Unlock()
	a.syncCardsOnMain()

	tt := ui.NewTester(a.View, 760, 560)
	t.Cleanup(tt.Close)

	// 1. Trigger 「应用权限」 from right-click menu on an idle card (WeChat).
	if err := tt.RightClick("WeChat"); err != nil {
		t.Fatalf("RightClick WeChat failed: %v", err)
	}
	if err := tt.ChooseMenuItem("应用权限"); err != nil {
		t.Fatalf("ChooseMenuItem 应用权限 failed: %v", err)
	}

	select {
	case got := <-permCh:
		if got.serial != "SER001" || got.displayID != 99 || got.pkg != "com.tencent.mm" {
			t.Fatalf("unexpected first perm call: %+v", got)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for openAppPermissionsHook on fresh launch")
	}

	// Wait for posted footer success message.
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		if a.footerTip.Peek() == "已打开 WeChat 的应用权限" {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if a.footerTip.Peek() != "已打开 WeChat 的应用权限" {
		t.Fatalf("footerTip = %q, want 已打开 WeChat 的应用权限", a.footerTip.Peek())
	}

	if len(launchedArgs) != 1 {
		t.Fatalf("expected 1 scrcpy launch, got %d (%v)", len(launchedArgs), launchedArgs)
	}
	args := launchedArgs[0]
	if !slices.Contains(args, "--no-audio") || !slices.Contains(args, "--vd-name="+scrcpy.AppPermissionsVDName) {
		t.Fatalf("expected --no-audio and --vd-name=%s, got %v", scrcpy.AppPermissionsVDName, args)
	}
	for _, tok := range args {
		if strings.HasPrefix(tok, "--start-app") {
			t.Fatalf("unexpected --start-app in permissions launch args: %v", args)
		}
	}

	sessions := a.runningSessions.Peek()
	if len(sessions) != 1 {
		t.Fatalf("expected 1 running session, got %+v", sessions)
	}
	if sessions[0].AuxKey != scrcpy.AppPermissionsAuxKey || sessions[0].Package != "" || sessions[0].StopOnClose {
		t.Fatalf("unexpected auxiliary session metadata: %+v", sessions[0])
	}
	a.mu.Lock()
	_, collided := a.findRunningSessionLocked("SER001", "com.tencent.mm")
	a.mu.Unlock()
	if collided {
		t.Fatal("auxiliary permissions session must not collide with findRunningSessionLocked(com.tencent.mm)")
	}
	if a.quitting.Load() {
		t.Fatal("opening app permissions must not trigger AfterLaunch=exit quit")
	}

	// 2. While Settings app itself is running as a normal session, its card menu STILL offers 「应用权限」,
	// and invoking it reuses the existing auxiliary permissions window & virtual display without launching a 2nd permissions window.
	a.LaunchApp(0, false)
	tt.Frame()
	if len(a.runningSessions.Peek()) != 2 {
		t.Fatalf("expected 2 sessions after launching Settings, got %+v", a.runningSessions.Peek())
	}

	permMu.Lock()
	permFallback = true
	permMu.Unlock()

	if err := tt.RightClick("Settings"); err != nil {
		t.Fatalf("RightClick Settings failed: %v", err)
	}
	if err := tt.ChooseMenuItem("应用权限"); err != nil {
		t.Fatalf("ChooseMenuItem 应用权限 on running card failed: %v", err)
	}

	select {
	case got := <-permCh:
		if got.serial != "SER001" || got.displayID != 99 || got.pkg != "com.android.settings" {
			t.Fatalf("unexpected reused perm call: %+v", got)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for reused openAppPermissionsHook")
	}

	// Launched args count should only increase for LaunchApp(Settings), NOT a second permissions window (total = 2).
	if len(launchedArgs) != 2 {
		t.Fatalf("expected permissions reuse without extra scrcpy launch (total launches=2), got %d", len(launchedArgs))
	}

	deadline2 := time.Now().Add(time.Second)
	for time.Now().Before(deadline2) {
		tt.Frame()
		if a.footerTip.Peek() == "已打开 Settings 的应用详情" {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if a.footerTip.Peek() != "已打开 Settings 的应用详情" {
		t.Fatalf("footerTip = %q, want 已打开 Settings 的应用详情", a.footerTip.Peek())
	}
	for _, s := range a.runningSessions.Peek() {
		if s.AuxKey == scrcpy.AppPermissionsAuxKey && s.Label != "应用权限 · Settings" {
			t.Fatalf("expected reused session label updated to 应用权限 · Settings, got %q", s.Label)
		}
	}

	// 3. Invalid package name omits 「应用权限」 menu item.
	if err := tt.RightClick("BadApp"); err != nil {
		t.Fatalf("RightClick BadApp failed: %v", err)
	}
	if err := tt.ChooseMenuItem("应用权限"); err == nil {
		t.Fatal("expected 「应用权限」 to be omitted for invalid package name")
	}

	assertNoViewBugs(t, tt)
}

func TestActivityLaunchBlockedHintFlow(t *testing.T) {
	a, _ := newTestApp(t)
	a.trackMockSessions = true

	var (
		hintMu sync.Mutex
		hints  []ActivityBlockedHint
	)
	permCh := make(chan string, 8)
	a.mu.Lock()
	a.selectedSerial = "SER001"
	a.permHintNotifyHook = func(h ActivityBlockedHint) {
		hintMu.Lock()
		hints = append(hints, h)
		hintMu.Unlock()
	}
	a.openAppPermissionsHook = func(_ context.Context, _ string, _ int, pkg string) (bool, error) {
		permCh <- pkg
		return false, nil
	}
	a.mu.Unlock()

	tt := ui.NewTester(a.View, 760, 560)
	t.Cleanup(tt.Close)

	// 1. Ignore blocked events when the target package has no running virtual-display session.
	a.HandleActivityLaunchBlocked("SER001", "com.tencent.mm")
	tt.Frame()
	if got := a.permHint.Peek(); got != nil {
		t.Fatalf("expected nil permHint for non-running package, got %+v", got)
	}
	hintMu.Lock()
	if len(hints) != 0 {
		hintMu.Unlock()
		t.Fatalf("expected 0 notifications for non-running package, got %d", len(hints))
	}
	hintMu.Unlock()

	// 2. Launch WeChat, trigger blocked event -> banner + single desktop notification fallback.
	a.LaunchApp(1, false)
	tt.Frame()
	var wechatSessID int64
	for _, s := range a.runningSessions.Peek() {
		if s.Package == "com.tencent.mm" {
			wechatSessID = s.ID
			break
		}
	}
	if wechatSessID == 0 {
		t.Fatalf("expected running WeChat session, got %+v", a.runningSessions.Peek())
	}

	a.HandleActivityLaunchBlocked("SER001", "com.tencent.mm")
	tt.Frame()
	if got := a.permHint.Peek(); got == nil || got.Package != "com.tencent.mm" || got.Label != "WeChat" {
		t.Fatalf("unexpected permHint: %+v", got)
	}
	hintMu.Lock()
	if len(hints) != 1 || hints[0].Package != "com.tencent.mm" {
		hintMu.Unlock()
		t.Fatalf("expected 1 desktop permHint notification for WeChat, got %+v", hints)
	}
	hintMu.Unlock()
	if !tt.HasText("「WeChat」页内跳转被系统拦截，需开启「后台弹出界面」权限") || !tt.HasText("去开权限") {
		t.Fatalf("expected context banner for WeChat blocked hint, texts=%q", tt.Texts())
	}

	// Repeated block events in the same session are deduplicated.
	a.HandleActivityLaunchBlocked("SER001", "com.tencent.mm")
	tt.Frame()
	hintMu.Lock()
	if len(hints) != 1 {
		hintMu.Unlock()
		t.Fatalf("expected deduplicated notification count=1 within same session, got %d", len(hints))
	}
	hintMu.Unlock()

	// 3. Verify floating bar perm-hint flyout view renders cleanly and reactively.
	permTT := ui.NewTester(a.FloatingPermHintFlyoutView, floatingPermHintFlyoutW, floatingPermHintFlyoutH)
	t.Cleanup(permTT.Close)
	if !permTT.HasText("「WeChat」页内跳转被系统拦截") || !permTT.HasText("去开权限") {
		t.Fatalf("expected FloatingPermHintFlyoutView copy and action, texts=%q", permTT.Texts())
	}
	assertNoViewBugs(t, permTT)

	// 4. Click 「去开权限」 in main window -> clears banner and opens permissions for WeChat.
	if err := tt.Click("去开权限"); err != nil {
		t.Fatalf("Click 去开权限 failed: %v", err)
	}
	tt.Frame()
	if got := a.permHint.Peek(); got != nil {
		t.Fatalf("expected permHint cleared after clicking 去开权限, got %+v", got)
	}
	select {
	case pkg := <-permCh:
		if pkg != "com.tencent.mm" {
			t.Fatalf("expected OpenAppPermissions(com.tencent.mm), got %q", pkg)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for OpenAppPermissions after clicking 去开权限")
	}

	// 5. Desktop notification click also routes to OpenAppPermissions for the hinted package.
	a.HandleDesktopNotificationClick(permHintNotifID)
	select {
	case pkg := <-permCh:
		if pkg != "com.tencent.mm" {
			t.Fatalf("expected desktop notification click to open com.tencent.mm, got %q", pkg)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for OpenAppPermissions from desktop notification click")
	}

	// 6. Close session and relaunch -> new session can be notified once, dismissed via X, and auto-cleared on exit.
	a.CloseSession(wechatSessID, false)
	tt.Frame()
	a.LaunchApp(1, false)
	tt.Frame()
	var wechatSessID2 int64
	for _, s := range a.runningSessions.Peek() {
		if s.Package == "com.tencent.mm" {
			wechatSessID2 = s.ID
			break
		}
	}
	if wechatSessID2 == 0 || wechatSessID2 == wechatSessID {
		t.Fatalf("expected new WeChat session ID != %d, got %d", wechatSessID, wechatSessID2)
	}

	a.HandleActivityLaunchBlocked("SER001", "com.tencent.mm")
	tt.Frame()
	if got := a.permHint.Peek(); got == nil || got.Package != "com.tencent.mm" {
		t.Fatalf("expected permHint re-shown for new session, got %+v", got)
	}
	hintMu.Lock()
	if len(hints) != 2 {
		hintMu.Unlock()
		t.Fatalf("expected second notification for new session, got %d", len(hints))
	}
	hintMu.Unlock()

	if err := tt.Click("关闭权限提示"); err != nil {
		t.Fatalf("Click 关闭权限提示 failed: %v", err)
	}
	tt.Frame()
	if got := a.permHint.Peek(); got != nil {
		t.Fatalf("expected permHint cleared after dismiss button, got %+v", got)
	}

	// Verify closing a session auto-clears an active hint banner.
	a.CloseSession(wechatSessID2, false)
	tt.Frame()
	a.LaunchApp(1, false)
	tt.Frame()
	var wechatSessID3 int64
	for _, s := range a.runningSessions.Peek() {
		if s.Package == "com.tencent.mm" {
			wechatSessID3 = s.ID
			break
		}
	}
	a.HandleActivityLaunchBlocked("SER001", "com.tencent.mm")
	tt.Frame()
	if a.permHint.Peek() == nil {
		t.Fatal("expected active permHint before closing session")
	}
	a.CloseSession(wechatSessID3, false)
	tt.Frame()
	if got := a.permHint.Peek(); got != nil {
		t.Fatalf("expected permHint auto-cleared when session closes, got %+v", got)
	}

	assertNoViewBugs(t, tt)
}

func TestColdStartUsesSoftPreLaunchStopWithoutPlusPrefix(t *testing.T) {
	a, _ := newTestApp(t)
	a.trackMockSessions = true
	a.mu.Lock()
	a.selectedSerial = "SER001"
	a.cfg.Defaults.StopAppOnClose = true
	a.mu.Unlock()
	if err := a.UpdateApp(1, "WeChat", "com.tencent.mm", "", true, "never", ""); err != nil {
		t.Fatalf("UpdateApp WeChat never failed: %v", err)
	}

	var preStops []string
	var capturedArgs [][]string
	a.coldStartStopHook = func(serial, pkg string) {
		preStops = append(preStops, serial+":"+pkg)
	}
	a.launchArgsHook = func(args []string) {
		capturedArgs = append(capturedArgs, args)
	}

	// 1. Settings inherits global StopAppOnClose=true -> pre-launch soft-stop, no `+pkg`.
	a.LaunchAppFresh(0, false, false, false)
	if len(preStops) != 1 || preStops[0] != "SER001:com.android.settings" {
		t.Fatalf("expected pre-launch soft-stop for Settings, got %v", preStops)
	}
	if len(capturedArgs) != 1 || !slices.Contains(capturedArgs[0], "--start-app=com.android.settings") || slices.Contains(capturedArgs[0], "--start-app=+com.android.settings") {
		t.Fatalf("expected --start-app=com.android.settings without + prefix, got %v", capturedArgs)
	}

	// 2. WeChat has StopOnClose="never" -> normal launch skips pre-launch soft-stop.
	a.LaunchAppFresh(1, false, false, false)
	if len(preStops) != 1 {
		t.Fatalf("did not expect pre-launch soft-stop for keep-background WeChat, got %v", preStops)
	}
	if len(capturedArgs) != 2 || !slices.Contains(capturedArgs[1], "--start-app=com.tencent.mm") {
		t.Fatalf("expected --start-app=com.tencent.mm, got %v", capturedArgs[1])
	}

	// 3. Explicit cold restart on WeChat triggers pre-launch soft-stop, still without `+pkg`.
	a.RestartAppCold(1)
	if len(preStops) != 2 || preStops[1] != "SER001:com.tencent.mm" {
		t.Fatalf("expected pre-launch soft-stop on explicit RestartAppCold, got %v", preStops)
	}
	if len(capturedArgs) != 3 || !slices.Contains(capturedArgs[2], "--start-app=com.tencent.mm") || slices.Contains(capturedArgs[2], "--start-app=+com.tencent.mm") {
		t.Fatalf("expected cold restart to omit + prefix, got %v", capturedArgs[2])
	}
}

func TestWirelessDialogQRCodePairingUI(t *testing.T) {
	for _, dark := range []bool{false, true} {
		a, _ := newTestApp(t)
		tt := ui.NewTesterWith(a.View, 760, 560, ui.TesterOptions{Dark: dark})
		t.Cleanup(tt.Close)

		if err := tt.Click("无线连接"); err != nil {
			t.Fatalf("dark=%v: open wireless dialog failed: %v", dark, err)
		}
		tt.Advance(250 * time.Millisecond)
		tt.Frame()
		if !tt.HasText("无线连接与配对") || !tt.HasText("二维码配对") || !tt.HasText("配对码配对") {
			t.Fatalf("dark=%v: expected wireless dialog tabs, texts=%q", dark, tt.Texts())
		}
		tab0Rect, ok0 := tt.Find("无线连接与配对")
		if !ok0 {
			t.Fatalf("dark=%v: expected dialog panel on Tab 0", dark)
		}

		// Switch to QR code pairing tab and verify large QR box + refresh action.
		if err := tt.Click("二维码配对"); err != nil {
			t.Fatalf("dark=%v: switch to 二维码配对 failed: %v", dark, err)
		}
		tt.Advance(250 * time.Millisecond)
		tt.Frame()
		tab1Rect, ok1 := tt.Find("无线连接与配对")
		if !ok1 || tab0Rect.H-tab1Rect.H > 1 || tab1Rect.H-tab0Rect.H > 1 {
			t.Fatalf("dark=%v: expected stable dialog height across tabs (%.1f vs %.1f)", dark, tab0Rect.H, tab1Rect.H)
		}
		qrRect, okQR := tt.Find("无线配对二维码")
		if !okQR || qrRect.W < 150 || qrRect.H < 150 {
			t.Fatalf("dark=%v: expected large QR code box rendered, ok=%v rect=%+v", dark, okQR, qrRect)
		}
		if !tt.HasText("等待手机扫码...") || !tt.HasText("刷新二维码") {
			t.Fatalf("dark=%v: expected QR status and refresh button, texts=%q", dark, tt.Texts())
		}
		if err := tt.Click("刷新二维码"); err != nil {
			t.Fatalf("dark=%v: click 刷新二维码 failed: %v", dark, err)
		}
		if !tt.HasText("等待手机扫码...") {
			t.Fatalf("dark=%v: expected waiting status after QR refresh, texts=%q", dark, tt.Texts())
		}

		// Switch to 6-digit pairing code tab and verify inputs & validation still work.
		if err := tt.Click("配对码配对"); err != nil {
			t.Fatalf("dark=%v: switch to 配对码配对 failed: %v", dark, err)
		}
		tt.Advance(250 * time.Millisecond)
		tt.Frame()
		tab2Rect, ok2 := tt.Find("无线连接与配对")
		if !ok2 || tab0Rect.H-tab2Rect.H > 1 || tab2Rect.H-tab0Rect.H > 1 {
			t.Fatalf("dark=%v: expected stable dialog height on Tab 2 (%.1f vs %.1f)", dark, tab0Rect.H, tab2Rect.H)
		}
		if !tt.HasText("配对并连接") {
			t.Fatalf("dark=%v: expected 配对并连接 button in pairing code tab, texts=%q", dark, tt.Texts())
		}
		if err := tt.Click("配对地址"); err != nil {
			t.Fatalf("dark=%v: focus 配对地址 failed: %v", dark, err)
		}
		tt.Type("192.168.1.50:37123")
		if err := tt.Click("配对并连接"); err != nil {
			t.Fatalf("dark=%v: click 配对并连接 failed: %v", dark, err)
		}
		if !tt.HasText("请输入 4–8 位数字配对码。") {
			t.Fatalf("dark=%v: expected pairing code validation error, texts=%q", dark, tt.Texts())
		}

		// Switch back to QR tab and close cleanly.
		if err := tt.Click("二维码配对"); err != nil {
			t.Fatalf("dark=%v: switch back to 二维码配对 failed: %v", dark, err)
		}
		if _, okQRBack := tt.Find("无线配对二维码"); !okQRBack {
			t.Fatalf("dark=%v: expected QR box restored when switching back to 二维码配对", dark)
		}
		if err := tt.Click("关闭"); err != nil {
			t.Fatalf("dark=%v: close wireless dialog failed: %v", dark, err)
		}

		assertNoViewBugs(t, tt)
	}
}

func TestAfterLaunchFourOptionsSettingsAndResolution(t *testing.T) {
	for _, tc := range []struct {
		after        string
		hasTray      bool
		suppressExit bool
		want         string
	}{
		{"keep", true, false, ""},
		{"minimize", true, false, "minimize"},
		{"minimize", false, false, "minimize"},
		{"tray", true, false, "hide"},
		{"tray", false, false, "minimize"},
		{"exit", true, false, "exit"},
		{"exit", true, true, ""},
	} {
		got := resolveAfterLaunchWindowAction(tc.after, tc.hasTray, tc.suppressExit)
		if got != tc.want {
			t.Fatalf("resolveAfterLaunchWindowAction(%q, tray=%v, suppress=%v) = %q, want %q",
				tc.after, tc.hasTray, tc.suppressExit, got, tc.want)
		}
	}

	a, _ := newTestApp(t)
	tt := ui.NewTesterWith(a.View, 820, 680, ui.TesterOptions{})
	t.Cleanup(tt.Close)

	if err := tt.Click("设置"); err != nil {
		t.Fatalf("open settings failed: %v", err)
	}
	tt.Advance(220 * time.Millisecond)
	tt.Frame()

	for _, lbl := range []string{"保持打开", "最小化", "隐藏到托盘", "自动退出"} {
		if !tt.HasText(lbl) {
			t.Fatalf("expected after-launch option %q in settings dialog, texts=%q", lbl, tt.Texts())
		}
	}

	if err := tt.Click("隐藏到托盘"); err != nil {
		t.Fatalf("select 隐藏到托盘 failed: %v", err)
	}
	if err := tt.Click("保存"); err != nil {
		t.Fatalf("save settings failed: %v", err)
	}
	tt.Advance(180 * time.Millisecond)
	tt.Frame()

	a.mu.Lock()
	savedAfter := a.cfg.Defaults.AfterLaunch
	savedTray := a.cfg.Defaults.CloseToTray
	a.mu.Unlock()
	if savedAfter != "tray" {
		t.Fatalf("saved AfterLaunch = %q, want %q", savedAfter, "tray")
	}
	if !savedTray {
		t.Fatalf("expected CloseToTray to remain true")
	}

	// Reopen and switch to 最小化 (stays independent of CloseToTray=true).
	if err := tt.Click("设置"); err != nil {
		t.Fatalf("reopen settings failed: %v", err)
	}
	tt.Advance(220 * time.Millisecond)
	tt.Frame()
	if err := tt.Click("最小化"); err != nil {
		t.Fatalf("select 最小化 failed: %v", err)
	}
	if err := tt.Click("保存"); err != nil {
		t.Fatalf("save settings failed: %v", err)
	}
	tt.Advance(180 * time.Millisecond)
	tt.Frame()

	a.mu.Lock()
	savedAfter = a.cfg.Defaults.AfterLaunch
	a.mu.Unlock()
	if savedAfter != "minimize" {
		t.Fatalf("saved AfterLaunch = %q, want %q", savedAfter, "minimize")
	}

	assertNoViewBugs(t, tt)
}

func TestUninstalledAppsGridBannerCleanupAndReinstallLaunch(t *testing.T) {
	a, _ := newTestApp(t)
	a.trackMockSessions = true
	a.activeVersion.Set("v3.3.4")

	dev := scrcpy.DeviceStatus{
		State:          scrcpy.StateConnected,
		Text:           "Pixel 9",
		SelectedSerial: "SER001",
		Devices:        []scrcpy.ConnectedDevice{{Serial: "SER001", Model: "Pixel 9", Label: "Pixel 9"}},
	}
	a.mu.Lock()
	a.selectedSerial = "SER001"
	a.lastDevice = dev
	a.mu.Unlock()
	a.device.Set(dev)
	a.setAppCatalog([]scrcpy.DeviceAppItem{
		{Name: "Settings", Package: "com.android.settings", IsSystem: true},
		{Name: "WeChat", Package: "com.tencent.mm"},
	}, scrcpy.DeviceCatalogKey(dev.Devices[0]), false)

	var launchedArgs [][]string
	a.launchArgsHook = func(args []string) {
		launchedArgs = append(launchedArgs, args)
	}

	tt := ui.NewTesterWith(a.View, 820, 620, ui.TesterOptions{})
	t.Cleanup(tt.Close)

	// 1. Mark only Settings as installed -> WeChat becomes uninstalled on grid & banner.
	missingCnt := a.applyInstalledPackages("SER001", map[string]struct{}{
		"com.android.settings": {},
	})
	tt.Frame()
	if missingCnt != 1 {
		t.Fatalf("missingCnt = %d, want 1", missingCnt)
	}
	if !tt.HasText("未安装") {
		t.Fatalf("expected 未安装 pill badge on uninstalled card, texts=%q", tt.Texts())
	}
	if !tt.HasText("「WeChat」已在当前手机卸载，卡片不可启动") || !tt.HasText("移除未安装") {
		t.Fatalf("expected uninstalled context banner, texts=%q", tt.Texts())
	}
	// Catalog cache should also prune uninstalled WeChat for the same device.
	if cat := a.appCatalog.Peek(); len(cat) != 1 || cat[0].Package != "com.android.settings" {
		t.Fatalf("expected catalog pruned to installed apps only, got %+v", cat)
	}

	// 2. Clicking uninstalled WeChat card does not spawn scrcpy and reports actionable footer.
	if err := tt.Click("WeChat"); err != nil {
		t.Fatalf("click uninstalled card failed: %v", err)
	}
	tt.Frame()
	if len(launchedArgs) != 0 {
		t.Fatalf("did not expect scrcpy launch for uninstalled app, got %v", launchedArgs)
	}
	if !strings.Contains(a.footerTip.Peek(), "未在当前手机安装") {
		t.Fatalf("expected uninstalled footer hint, got %q", a.footerTip.Peek())
	}

	// 3. Dismiss banner -> banner disappears while card keeps 未安装 badge.
	if err := tt.Click("关闭未安装提示"); err != nil {
		t.Fatalf("dismiss uninstalled banner failed: %v", err)
	}
	tt.Frame()
	if tt.HasText("移除未安装") {
		t.Fatalf("expected banner dismissed, texts=%q", tt.Texts())
	}
	if !tt.HasText("未安装") {
		t.Fatalf("expected card badge to remain visible after dismissing banner, texts=%q", tt.Texts())
	}

	// 4. Quick Apps flyout renders cleanly with uninstalled state.
	ttFlyout := ui.NewTesterWith(a.FloatingAppsFlyoutView, 340, 420, ui.TesterOptions{})
	t.Cleanup(ttFlyout.Close)
	ttFlyout.Frame()
	assertNoViewBugs(t, ttFlyout)

	// 5. Reinstall WeChat on device: clicking WeChat re-verifies via hook and launches seamlessly.
	reverifyDone := make(chan struct{}, 1)
	a.mu.Lock()
	a.queryInstalledPackagesHook = func(ctx context.Context, serial string) (map[string]struct{}, error) {
		defer func() {
			select {
			case reverifyDone <- struct{}{}:
			default:
			}
		}()
		return map[string]struct{}{
			"com.android.settings": {},
			"com.tencent.mm":       {},
		}, nil
	}
	a.mu.Unlock()
	if err := tt.Click("WeChat"); err != nil {
		t.Fatalf("click reinstalled card failed: %v", err)
	}
	select {
	case <-reverifyDone:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for reinstall re-verification")
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		if len(launchedArgs) == 1 && !a.isPackageUninstalled("com.tencent.mm") {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if len(launchedArgs) != 1 || !slices.Contains(launchedArgs[0], "--start-app=com.tencent.mm") {
		t.Fatalf("expected WeChat launch after reinstall re-verify, got %v", launchedArgs)
	}
	if tt.HasText("未安装") {
		t.Fatalf("expected 未安装 badge cleared after reinstall, texts=%q", tt.Texts())
	}

	// 6. Uninstall WeChat again -> reset dismissal and click 「移除未安装」 to clean up card.
	a.dismissedUninstalledKey.Set("")
	a.applyInstalledPackages("SER001", map[string]struct{}{
		"com.android.settings": {},
	})
	tt.Frame()
	if !tt.HasText("移除未安装") {
		t.Fatalf("expected banner to reappear for uninstalled card, texts=%q", tt.Texts())
	}
	if err := tt.Click("移除未安装"); err != nil {
		t.Fatalf("click 移除未安装 failed: %v", err)
	}
	tt.Frame()
	if cards := a.cards.Peek(); len(cards) != 1 || cards[0].Entry.Package != "com.android.settings" {
		t.Fatalf("expected only Settings card remaining after cleanup, got %+v", cards)
	}
	if slices.Contains(tt.Texts(), "移除未安装") || slices.Contains(tt.Texts(), "未安装") {
		t.Fatalf("expected uninstalled banner and badge gone after cleanup, texts=%q", tt.Texts())
	}
	if !tt.HasText("已移除未安装应用：WeChat") {
		t.Fatalf("expected cleanup confirmation in footer/toast, texts=%q", tt.Texts())
	}

	// 7. Disconnecting clears uninstalled markers (no offline false positives).
	if err := a.AddApp("Temp", "com.example.temp"); err != nil {
		t.Fatalf("AddApp failed: %v", err)
	}
	tt.Frame()
	if !a.isPackageUninstalled("com.example.temp") {
		t.Fatal("expected newly added missing app to be marked uninstalled while connected")
	}
	a.clearInstalledPackages()
	tt.Frame()
	if a.isPackageUninstalled("com.example.temp") {
		t.Fatal("expected uninstalled markers cleared on disconnect")
	}

	assertNoViewBugs(t, tt)
}
