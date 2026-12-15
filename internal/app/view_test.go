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
	if err := tt.Click("3:4 平板"); err != nil {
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
	wantDisp := scrcpy.ApplyDisplayRatioInBounds("跟随全局默认", 864, 1152, safeW, safeH, 1.00, scrcpy.DefaultDisplayDPI)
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
	if err := tt.Click("小 65%"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("280"); err != nil {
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
			scrcpy.ApplyDisplayRatioInBounds(config.DefaultDisplay, 960, 1200, safeW, safeH, 1.00, scrcpy.DefaultDisplayDPI),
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
	s65 := saveSettingsDisplay("1:1 方形", "小 65%")
	s80 := saveSettingsDisplay("中 80%")
	s100 := saveSettingsDisplay("满高 100%")
	if !(s65.Width < s80.Width && s80.Width < s100.Width && s65.Height < s80.Height && s80.Height < s100.Height) {
		t.Fatalf("expected window tiers strictly increasing: 65%%=%+v 80%%=%+v 100%%=%+v", s65, s80, s100)
	}
	if s65.DPI != s80.DPI || s80.DPI != s100.DPI {
		t.Fatalf("expected window tier changes to preserve DPI: 65%%=%d 80%%=%d 100%%=%d", s65.DPI, s80.DPI, s100.DPI)
	}
	if hasBounds && (s100.Width > safeW || s100.Height > safeH) {
		t.Fatalf("expected 100%% tier within safe bounds %dx%d, got %+v", safeW, safeH, s100)
	}

	// 2. DPI presets & stepping change only DPI while keeping physical pixel width/height identical
	s280 := saveSettingsDisplay("280")
	if s280.Width != s100.Width || s280.Height != s100.Height || s280.DPI != 280 {
		t.Fatalf("expected DPI 280 to keep size %dx%d unchanged, got %+v", s100.Width, s100.Height, s280)
	}
	s300 := saveSettingsDisplay("+20")
	if s300.Width != s100.Width || s300.Height != s100.Height || s300.DPI != 300 {
		t.Fatalf("expected +20 DPI to keep size unchanged and set 300, got %+v", s300)
	}
	s280Again := saveSettingsDisplay("-20")
	if s280Again.Width != s100.Width || s280Again.Height != s100.Height || s280Again.DPI != 280 {
		t.Fatalf("expected -20 DPI to keep size unchanged and set 280, got %+v", s280Again)
	}

	// 3. Switching ratio preserves both active window scale (65%) and custom DPI (280)
	_ = saveSettingsDisplay("小 65%")
	sPortrait := saveSettingsDisplay("3:4 平板")
	if sPortrait.DPI != 280 || sPortrait.Width >= sPortrait.Height {
		t.Fatalf("expected ratio switch to preserve DPI=280 and switch to portrait, got %+v", sPortrait)
	}
	if !scrcpy.DisplayMatchesWindowScale(sPortrait.Format(), 0.65, safeW, safeH) {
		t.Fatalf("expected ratio switch to preserve ~65%% window scale, got %+v", sPortrait)
	}

	// 4. Reset restores Settings to recommended 4:5 full-height 200-DPI default and Edit dialog to follow-global ("")
	sReset := saveSettingsDisplay("恢复默认")
	wantReset := scrcpy.RecommendedDefaultDisplay(safeW, safeH, hasBounds)
	if sReset.Format() != wantReset || !scrcpy.DisplayMatchesRatio(sReset.Format(), 4, 5) || sReset.DPI != 200 {
		t.Fatalf("expected Settings 恢复默认 -> %q (4:5, 200 DPI), got %q", wantReset, sReset.Format())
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
	if err := tt.Click("3:4 平板"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("跟随全局"); err != nil {
		t.Fatal(err)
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
	if err := tt.Click("启动投屏时自动息屏"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("关闭窗口时熄灭手机屏幕"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("保存"); err != nil {
		t.Fatal(err)
	}

	loaded, err := config.Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if !loaded.Defaults.KeepActive || !loaded.Defaults.TurnScreenOff || !loaded.Defaults.PowerOffOnClose {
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
		BatteryLevel:  -1,
		BrightnessPct: 50,
		VolumeKnown:   true,
		VolumePct:     80,
		VolumeIndex:   120,
		VolumeMin:     0,
		VolumeMax:     150,
	})

	tt := ui.NewTester(a.View, 760, 560)
	t.Cleanup(tt.Close)

	if err := tt.Click("设备连接与快捷控制"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("12/15") {
		t.Fatalf("expected initial 12/15 native volume readout, texts=%q", tt.Texts())
	}

	mediaChecks := []struct {
		btn  string
		want string
	}{
		{"静音 / 取消静音", "已开启静音"},
		{"静音 / 取消静音", "已取消静音"},
		{"播放 / 暂停", "已切换播放/暂停"},
	}
	for _, tc := range mediaChecks {
		if err := tt.Click(tc.btn); err != nil {
			t.Fatalf("click %q failed: %v", tc.btn, err)
		}
		if !tt.HasText(tc.want) {
			t.Fatalf("expected feedback %q, texts=%q", tc.want, tt.Texts())
		}
		if tc.want == "已开启静音" && (!tt.HasText("0/15") || !tt.HasText("静音")) {
			t.Fatalf("expected muted readout 0/15 + 静音, texts=%q", tt.Texts())
		}
		if tc.want == "已取消静音" && !tt.HasText("12/15") {
			t.Fatalf("expected restored 12/15 readout, texts=%q", tt.Texts())
		}
		if !tt.HasText("投屏快捷键：Alt+V 粘贴 · Alt+O 息屏 · Alt+N 通知") {
			t.Fatalf("expected popover to remain open after %q", tc.btn)
		}
	}

	a.ScheduleSetVolume(60)
	tt.Frame()
	if !tt.HasText("9/15") || !tt.HasText("媒体音量 60%") {
		t.Fatalf("expected updated 9/15 (60%%) media volume, texts=%q", tt.Texts())
	}

	// Regression (#1): a slower in-flight RefreshQuickStateAsync started BEFORE the user changed volume
	// must never overwrite the newer user slider value back to 80%.
	staleVSeq := a.volSeq.Load()
	staleBSeq := a.brightSeq.Load()
	a.ScheduleSetVolume(35)
	a.applyFetchedQuickState(scrcpy.DeviceQuickState{
		BrightnessPct: 50,
		VolumeKnown:   true,
		VolumePct:     80,
		VolumeIndex:   120,
		VolumeMin:     0,
		VolumeMax:     150,
	}, staleVSeq, staleBSeq)
	tt.Frame()
	if gotVol := a.quickState.Peek().VolumePct; gotVol != 35 {
		t.Fatalf("expected stale quick-state refresh not to overwrite volume 35%% back to 80%%, got %d%%", gotVol)
	}

	if err := tt.Click("媒体音量 7/15"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("7/15") || !tt.HasText("媒体音量 7/15") || a.quickState.Peek().VolumeIndex != 70 || !tt.HasText("投屏快捷键：Alt+V 粘贴 · Alt+O 息屏 · Alt+N 通知") {
		t.Fatalf("expected native volume click 7/15 (idx=70) to update and keep popover open, qs=%+v texts=%q", a.quickState.Peek(), tt.Texts())
	}
	if err := tt.Click("提高媒体音量"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("8/15") || !tt.HasText("媒体音量 8/15") || a.quickState.Peek().VolumeIndex != 80 {
		t.Fatalf("expected native volume step up to 8/15 (idx=80), qs=%+v texts=%q", a.quickState.Peek(), tt.Texts())
	}
	if err := tt.Click("降低媒体音量"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("7/15") || !tt.HasText("媒体音量 7/15") || a.quickState.Peek().VolumeIndex != 70 {
		t.Fatalf("expected native volume step down to 7/15 (idx=70), qs=%+v texts=%q", a.quickState.Peek(), tt.Texts())
	}

	// Switching to a 0..25 volume device dynamically renders 25 native segments.
	a.applyQuickState(scrcpy.DeviceQuickState{
		BrightnessPct: 50,
		VolumeKnown:   true,
		VolumePct:     52,
		VolumeIndex:   13,
		VolumeMin:     0,
		VolumeMax:     25,
	})
	tt.Frame()
	if !tt.HasText("13/25") {
		t.Fatalf("expected dynamic 13/25 volume readout, texts=%q", tt.Texts())
	}
	if err := tt.Click("媒体音量 13/25"); err != nil {
		t.Fatalf("expected 13/25 segment on 25-step device: %v", err)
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
		AutoBrightness:  true,
		BrightnessPct:   45,
		HasFloatBright:  true,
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
	if !tt.HasText("63% · 充电中") || !tt.HasText("45%") {
		t.Fatalf("expected charging battery and brightness in popover, texts=%q", tt.Texts())
	}

	toggleChecks := []struct {
		btn  string
		want string
	}{
		{"蓝牙", "已开启手机蓝牙"},
		{"省电模式", "已开启省电模式"},
		{"自动旋转", "已开启自动旋转"},
		{"自动亮度", "已切换为手动亮度"},
	}
	for _, tc := range toggleChecks {
		if err := tt.Click(tc.btn); err != nil {
			t.Fatalf("click %q failed: %v", tc.btn, err)
		}
		if !tt.HasText(tc.want) {
			t.Fatalf("expected %q feedback, texts=%q", tc.want, tt.Texts())
		}
		if !tt.HasText("屏幕亮度") {
			t.Fatalf("expected popover to stay open after clicking %q", tc.btn)
		}
	}

	// Brightness adjustment updates percentage and clears auto-brightness cleanly
	a.ScheduleSetBrightness(80)
	tt.Frame()
	if !tt.HasText("80%") || !tt.HasText("屏幕亮度 80%") {
		t.Fatalf("expected updated 80%% brightness state, texts=%q", tt.Texts())
	}

	if err := tt.Click("屏幕亮度 70%"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("70%") || !tt.HasText("屏幕亮度 70%") || !tt.HasText("屏幕亮度") {
		t.Fatalf("expected discrete brightness click 70%% to update and keep popover open, texts=%q", tt.Texts())
	}
	if err := tt.Click("提高屏幕亮度"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("80%") || !tt.HasText("屏幕亮度 80%") {
		t.Fatalf("expected brightness step up to 80%%, texts=%q", tt.Texts())
	}
	if err := tt.Click("降低屏幕亮度"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("70%") || !tt.HasText("屏幕亮度 70%") {
		t.Fatalf("expected brightness step down to 70%%, texts=%q", tt.Texts())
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
		BrightnessPct:    65,
		HasFloatBright:   true,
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
	a.applyQuickState(scrcpy.DeviceQuickState{DNDEnabled: true, BatteryLevel: -1, BrightnessPct: 50})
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
		DNDEnabled:    true,
		BatteryLevel:  68,
		BatteryKnown:  true,
		BrightnessPct: 50,
		VolumeKnown:   true,
		VolumePct:     75,
	})

	baseW := ComputeFloatingBarWidth(false, false, false, false)
	connectedW := ComputeFloatingBarWidth(true, true, true, true)
	if baseW < 164 || baseW > 230 || connectedW <= baseW || connectedW > 360 {
		t.Fatalf("unexpected floating bar width calculation: base=%d connected=%d", baseW, connectedW)
	}
	compactPixelW := ComputeFloatingBarWidthForState("Pixel 9", true, false, 0, false, false, 0)
	if compactPixelW >= baseW+20 || compactPixelW < 164 {
		t.Fatalf("expected compact floating pill width for short device name, got %d", compactPixelW)
	}
	fullDockW, compactDockW := ComputeTitleBarPillWidths("V2507A · 无线", true, true, 68, true, true, 2)
	if fullDockW <= compactDockW || compactDockW < 140 || fullDockW > 340 {
		t.Fatalf("unexpected docked titlebar pill widths: full=%d compact=%d", fullDockW, compactDockW)
	}

	// 1. Desktop floating bar renders single compact control pill (no Quick Apps / Main Window buttons)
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
	inputRect, hasInput := ttBar.Find("快捷中文输入")
	if !hasInput {
		t.Fatal("expected 快捷中文输入 button on floating bar")
	}
	if _, hasApps := ttBar.Find("打开应用"); hasApps {
		t.Fatalf("did not expect 打开应用 button on simplified control bar, texts=%q", ttBar.Texts())
	}
	if _, hasMain := ttBar.Find("打开主窗口"); hasMain {
		t.Fatalf("did not expect 打开主窗口 button on simplified control bar, texts=%q", ttBar.Texts())
	}

	ttBar.MoveTo(pillRect.Center())
	ttBar.Advance(400 * time.Millisecond)
	ttBar.Frame()
	pillAfter, _ := ttBar.Find("悬浮设备控制中心")
	if pillAfter != pillRect {
		t.Fatalf("expected zero layout jump on hover: pill %+v->%+v", pillRect, pillAfter)
	}
	ttBar.MoveTo(inputRect.Center())
	ttBar.Advance(400 * time.Millisecond)
	ttBar.Frame()
	inputAfter, _ := ttBar.Find("快捷中文输入")
	if inputAfter != inputRect {
		t.Fatalf("expected zero layout jump on keyboard icon hover: %+v->%+v", inputRect, inputAfter)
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

	// 1b. Titlebar-docked mode switches cleanly between full/compact and dark/light host themes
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
	if _, hasDockedInput := ttBar.Find("快捷中文输入"); !hasDockedInput {
		t.Fatalf("expected 快捷中文输入 button in full docked bar, texts=%q", ttBar.Texts())
	}
	a.barCompact.Set(true)
	a.barHostDark.Set(false)
	ttBar.Resize(float32(compactDockW), dockedBarHeight)
	ttBar.Frame()
	if ttBar.HasText("V2507A · 无线") || !ttBar.HasText("68%") || !ttBar.HasText("勿扰") {
		t.Fatalf("expected compact docked pill to hide device name while preserving battery/DND, texts=%q", ttBar.Texts())
	}
	if _, hasCompactInput := ttBar.Find("快捷中文输入"); !hasCompactInput {
		t.Fatalf("expected 快捷中文输入 button in compact docked bar, texts=%q", ttBar.Texts())
	}
	a.barDocked.Set(false)
	a.barCompact.Set(false)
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

	// 3b. Quick Chinese Input Flyout: copies text + triggers FocusAndPaste hook for active session, or falls back to copy-only when idle
	ttInput := ui.NewTester(a.FloatingTextInputFlyoutView, floatingInputFlyoutW, floatingInputFlyoutH)
	t.Cleanup(ttInput.Close)

	var copiedChinese string
	var pastedCount int
	a.copyTextHook = func(text string) error {
		copiedChinese = text
		return nil
	}
	a.pasteToWindowHook = func(uintptr, int) bool {
		pastedCount++
		return true
	}

	if !ttInput.HasText("快捷中文输入") || !ttInput.HasText("→ Settings") {
		t.Fatalf("expected target indicator in Quick Chinese Input flyout, texts=%q", ttInput.Texts())
	}
	inputBoxRect, okBox := ttInput.Find("快捷中文输入框")
	if !okBox || inputBoxRect.W < 250 {
		t.Fatalf("expected wide input box >= 250px inside %dpx flyout, got ok=%v rect=%+v", floatingInputFlyoutW, okBox, inputBoxRect)
	}

	// Verify lastActiveDockHWND target selection prefers the matching session over the last session.
	a.mu.Lock()
	sessLen := len(a.sessions)
	if sessLen >= 2 {
		a.sessions[0].HWND = 0x1111
		a.sessions[sessLen-1].HWND = 0x2222
		a.lastActiveDockHWND = 0x1111
	}
	picked, hasPicked := a.pickActiveInputTargetLocked()
	a.lastActiveDockHWND = 0
	if sessLen >= 2 {
		a.sessions[0].HWND = 0
		a.sessions[sessLen-1].HWND = 0
	}
	a.mu.Unlock()
	if sessLen >= 2 && (!hasPicked || picked.HWND != 0x1111) {
		t.Fatalf("expected pickActiveInputTargetLocked to prefer lastActiveDockHWND 0x1111, got %+v (ok=%v)", picked, hasPicked)
	}

	if err := ttInput.Click("快捷中文输入框"); err != nil {
		t.Fatal(err)
	}
	ttInput.Type("你好，世界")
	ttInput.Key(0, ui.KeyEnter)
	ttInput.Frame()
	if copiedChinese != "你好，世界" || pastedCount != 1 || !strings.HasPrefix(a.footerTip.Peek(), "已粘贴到 ") {
		t.Fatalf("expected Chinese text copied and pasted to active window, copied=%q pasted=%d footer=%q", copiedChinese, pastedCount, a.footerTip.Peek())
	}
	// Draft cleared after successful submit -> clicking 粘贴 does nothing
	_ = ttInput.Click("粘贴")
	if pastedCount != 1 {
		t.Fatalf("expected draft cleared and 粘贴 disabled after submit, pasted=%d", pastedCount)
	}

	a.CloseAllSessions(false)
	ttInput.Advance(3500 * time.Millisecond)
	ttInput.Frame()
	if !ttInput.HasText("仅复制") {
		t.Fatalf("expected 仅复制 pill when no session is running, texts=%q", ttInput.Texts())
	}
	if err := ttInput.Click("快捷中文输入框"); err != nil {
		t.Fatal(err)
	}
	ttInput.Type("测试复制")
	if err := ttInput.Click("粘贴"); err != nil {
		t.Fatal(err)
	}
	if copiedChinese != "测试复制" || pastedCount != 1 || a.footerTip.Peek() != "已复制到剪贴板（打开投屏窗口后按 Alt+V 粘贴）" {
		t.Fatalf("expected copy-only fallback when idle, copied=%q pasted=%d footer=%q", copiedChinese, pastedCount, a.footerTip.Peek())
	}
	assertNoViewBugs(t, ttInput)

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

	// 5. Tray menu lists single Quick Apps flyout item instead of flat configured app list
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
	if !hasQuickApps || !hasQuickInput || !hasControlCenter || !hasModeMenu || hasFlatApp || !hasTitlebarOption || !hasFloatingOption || !hasOffOption {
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
	if !tt.HasText("键盘与输入法") {
		t.Fatalf("expected 键盘与输入法 section in Power & Input tab, texts=%q", tt.Texts())
	}
	if err := tt.Click("物理键盘 (UHID)"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("窗口内显示"); err != nil {
		t.Fatal(err)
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
		loaded.Defaults.KeyboardMode != "uhid" || loaded.Defaults.DisplayIMEPolicy != "local" {
		t.Fatalf("expected FloatingBarMode=floating, GlobalHotkey=Alt+Shift+S, KeyboardMode=uhid, DisplayIMEPolicy=local persisted, got %+v", loaded.Defaults)
	}

	// Switch back to 嵌入标题栏 in Tab 1 and verify persistence
	if err := tt.Click("设置"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(250 * time.Millisecond)
	if err := tt.Click("画面与窗口"); err != nil {
		t.Fatal(err)
	}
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
	if loaded2.Defaults.FloatingBarMode != floatingBarModeTitlebar {
		t.Fatalf("expected FloatingBarMode=titlebar persisted, got %+v", loaded2.Defaults)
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


func TestStepDiscretePctAndFill(t *testing.T) {
	brightnessCases := []struct {
		cur, delta, want int
	}{
		{5, 1, 10},
		{10, -1, 5},
		{13, -1, 5},
		{45, 1, 50},
		{45, -1, 40},
		{100, -1, 90},
		{100, 1, 100},
	}
	for _, tc := range brightnessCases {
		if got := StepDiscretePct(tc.cur, tc.delta, 5, 100, 10); got != tc.want {
			t.Fatalf("StepDiscretePct(bright %d, delta=%d) = %d, want %d", tc.cur, tc.delta, got, tc.want)
		}
	}

	volumeLevelCases := []struct {
		idx, minV, maxV, wantLevel int
	}{
		{0, 0, 150, 0},
		{70, 0, 150, 7},
		{80, 0, 150, 8},
		{150, 0, 150, 15},
		{13, 0, 25, 13},
	}
	for _, tc := range volumeLevelCases {
		if got := scrcpy.VolumeLevelForIndex(tc.idx, tc.minV, tc.maxV); got != tc.wantLevel {
			t.Fatalf("VolumeLevelForIndex(%d, %d..%d) = %d, want %d", tc.idx, tc.minV, tc.maxV, got, tc.wantLevel)
		}
	}

	a, _ := newTestApp(t)
	a.applyQuickState(scrcpy.DeviceQuickState{
		BrightnessPct: 50,
		VolumeKnown:   true,
		VolumePct:     47,
		VolumeIndex:   70,
		VolumeMin:     0,
		VolumeMax:     150,
	})
	a.StepVolume(1)
	if got := a.quickState.Peek().VolumeIndex; got != 80 {
		t.Fatalf("StepVolume(+1) from 70/150 gave VolumeIndex=%d, want 80", got)
	}
	a.StepVolume(-1)
	if got := a.quickState.Peek().VolumeIndex; got != 70 {
		t.Fatalf("StepVolume(-1) from 80/150 gave VolumeIndex=%d, want 70", got)
	}

	countFilled := func(pct, minNonZero int) int {
		n := 0
		for _, lvl := range discreteLevelSteps {
			if isDiscreteLevelFilled(pct, lvl, minNonZero) {
				n++
			}
		}
		return n
	}
	if got := countFilled(0, 0); got != 0 {
		t.Fatalf("0%% volume filled bars = %d, want 0", got)
	}
	if got := countFilled(5, 5); got != 1 {
		t.Fatalf("5%% brightness filled bars = %d, want 1", got)
	}
	if got := countFilled(33, 0); got != 3 || isDiscreteLevelFilled(33, 40, 0) {
		t.Fatalf("33%% volume expected 3 filled bars (10..30), got %d", got)
	}
	if got := countFilled(100, 0); got != 10 {
		t.Fatalf("100%% filled bars = %d, want 10", got)
	}
}

func TestQuickChineseInputLockAwareRouting(t *testing.T) {
	a, _ := newTestApp(t)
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
	a.LaunchApp(0, false)

	var copied []string
	var pasteCalls, injectCalls int
	deviceLocked := true
	a.copyTextHook = func(text string) error {
		copied = append(copied, text)
		return nil
	}
	a.pasteToWindowHook = func(uintptr, int) bool {
		pasteCalls++
		return true
	}
	a.injectTextToWindowHook = func(uintptr, int) bool {
		injectCalls++
		return true
	}
	a.queryDeviceLockHook = func(context.Context, string) (bool, bool) {
		return deviceLocked, true
	}

	ttInput := ui.NewTester(a.FloatingTextInputFlyoutView, floatingInputFlyoutW, floatingInputFlyoutWarnH)
	t.Cleanup(ttInput.Close)

	a.RefreshInputLockStateAsync()
	ttInput.Frame()
	if !ttInput.HasText("手机已锁屏：英文自动按键输入，粘贴中文需先解锁手机") {
		t.Fatalf("expected initial lock warning banner, texts=%q", ttInput.Texts())
	}

	// 1. Locked device + pure ASCII -> inject hook (Alt+Shift+V), NOT paste hook, clears draft
	if err := ttInput.Click("快捷中文输入框"); err != nil {
		t.Fatal(err)
	}
	ttInput.Type("hello 123")
	ttInput.Key(0, ui.KeyEnter)
	ttInput.Frame()

	if injectCalls != 1 || pasteCalls != 0 {
		t.Fatalf("expected inject=1 paste=0 for locked ASCII, got inject=%d paste=%d", injectCalls, pasteCalls)
	}
	if !strings.HasPrefix(a.footerTip.Peek(), "已按键输入到 ") {
		t.Fatalf("unexpected footer after locked ASCII inject: %q", a.footerTip.Peek())
	}
	if got := ttInput.TextInputState().Text; got != "" {
		t.Fatalf("expected draft cleared in TextInputState after ASCII submit, got %q", got)
	}
	_ = ttInput.Click("粘贴")
	ttInput.Frame()
	if injectCalls != 1 || pasteCalls != 0 {
		t.Fatalf("expected draft cleared after ASCII submit, got inject=%d paste=%d", injectCalls, pasteCalls)
	}

	// 2. Locked device + Chinese -> copies to clipboard, invokes neither hook, preserves draft, shows lock warning
	if err := ttInput.Click("快捷中文输入框"); err != nil {
		t.Fatal(err)
	}
	ttInput.Type("你好世界")
	ttInput.Key(0, ui.KeyEnter)
	ttInput.Frame()

	if pasteCalls != 0 || injectCalls != 1 {
		t.Fatalf("expected locked Chinese NOT to invoke paste/inject hooks, got paste=%d inject=%d", pasteCalls, injectCalls)
	}
	if len(copied) == 0 || copied[len(copied)-1] != "你好世界" {
		t.Fatalf("expected Chinese draft copied to clipboard, copied=%q", copied)
	}
	if !ttInput.HasText("手机已锁屏，系统禁止粘贴中文（已复制）；解锁手机后按 Enter 重试") {
		t.Fatalf("expected Chinese locked warning banner, texts=%q", ttInput.Texts())
	}
	if got := ttInput.TextInputState().Text; got != "你好世界" {
		t.Fatalf("expected draft preserved when locked Chinese blocked, TextInputState=%+v texts=%q", ttInput.TextInputState(), ttInput.Texts())
	}

	// 3. Unlock device + press Enter without retyping -> invokes pasteHook (Alt+V), clears draft & warning
	deviceLocked = false
	if err := ttInput.Click("快捷中文输入框"); err != nil {
		t.Fatal(err)
	}
	ttInput.Key(0, ui.KeyEnter)
	ttInput.Frame()

	if pasteCalls != 1 || injectCalls != 1 {
		t.Fatalf("expected unlocked retry to invoke paste=1 inject=1, got paste=%d inject=%d", pasteCalls, injectCalls)
	}
	if !strings.HasPrefix(a.footerTip.Peek(), "已粘贴到 ") {
		t.Fatalf("unexpected footer after unlocked Chinese retry: %q", a.footerTip.Peek())
	}
	if ttInput.HasText("手机已锁屏") {
		t.Fatalf("expected lock warning cleared after unlock submit, texts=%q", ttInput.Texts())
	}
	if got := ttInput.TextInputState().Text; got != "" {
		t.Fatalf("expected draft cleared after unlocked retry, got %q", got)
	}

	assertNoViewBugs(t, ttInput)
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
	if a.footerTip.Peek() != "手机已锁屏，防锁屏已自动失效" {
		t.Fatalf("unexpected footer after lock auto-invalidation: %q", a.footerTip.Peek())
	}

	// 3. Control Center: Physical Screen tile, Keep-Unlocked tile (no +1h button), and SleepDeviceAsync
	if err := tt.Click("设备连接与快捷控制"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("已熄灭") {
		t.Fatalf("expected Control Center physical screen tile to show screen off, texts=%q", tt.Texts())
	}
	if err := tt.Click("物理息屏"); err != nil {
		t.Fatal(err)
	}
	waitPowerIdle(tt)
	if a.physicalScreenOff.Peek() || !tt.HasText("息屏不锁屏") {
		t.Fatalf("expected physical screen turned back on, off=%v texts=%q", a.physicalScreenOff.Peek(), tt.Texts())
	}
	if err := tt.Click("物理息屏"); err != nil {
		t.Fatal(err)
	}
	waitPowerIdle(tt)
	if !a.physicalScreenOff.Peek() || !tt.HasText("已熄灭") {
		t.Fatalf("expected physical screen turned off again, off=%v texts=%q", a.physicalScreenOff.Peek(), tt.Texts())
	}
	powerMu.Lock()
	gotPowerCalls := slices.Clone(powerCalls)
	powerMu.Unlock()
	if !slices.Equal(gotPowerCalls, []bool{false, true}) {
		t.Fatalf("unexpected Control Center physical screen calls = %v, want [false true]", gotPowerCalls)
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

	if err := tt.Click("立即锁屏休眠"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-canceledCh:
	case <-time.After(800 * time.Millisecond):
		t.Fatal("expected keepUnlockedHook canceled on SleepDeviceAsync")
	}
	waitKeepActive(tt, false)
	if !a.physicalScreenOff.Peek() {
		t.Fatal("expected physicalScreenOff=true after SleepDeviceAsync")
	}
	assertNoViewBugs(t, tt)
	tt.Close()
	mainClosed = true

	// 4. Quick Chinese Input flyout: Pin ("固定") replaces Keep-Unlocked and supports continuous multi-line submits
	var copied []string
	var pasteCalls int
	a.copyTextHook = func(text string) error {
		copied = append(copied, text)
		return nil
	}
	a.pasteToWindowHook = func(uintptr, int) bool {
		pasteCalls++
		return true
	}
	a.queryDeviceLockHook = func(context.Context, string) (bool, bool) {
		return false, true
	}
	a.LaunchApp(0, false)

	ttInput := ui.NewTester(a.FloatingTextInputFlyoutView, floatingInputFlyoutW, floatingInputFlyoutH)
	t.Cleanup(ttInput.Close)
	if _, hasOldKeep := ttInput.Find("息屏防锁屏开关"); hasOldKeep {
		t.Fatal("expected 息屏防锁屏开关 removed from Quick Chinese Input flyout")
	}
	if !ttInput.HasText("固定") {
		t.Fatalf("expected 固定 pin button in flyout, texts=%q", ttInput.Texts())
	}

	a.mu.Lock()
	a.floatingFlyoutKindCur = "input"
	a.mu.Unlock()
	a.floatingFlyoutKind.Set("input")

	if err := ttInput.Click("快捷中文输入框"); err != nil {
		t.Fatal(err)
	}
	ttInput.Type("第一句")
	ttInput.Key(0, ui.KeyEnter)
	ttInput.Frame()
	if pasteCalls != 1 || len(copied) == 0 || copied[len(copied)-1] != "第一句" {
		t.Fatalf("expected unpinned submit to copy & paste, pasteCalls=%d copied=%q", pasteCalls, copied)
	}
	if a.floatingFlyoutKind.Peek() != "" || a.floatingFlyoutKindCur != "" {
		t.Fatalf("expected unpinned submit to close flyout, kind=%q cur=%q", a.floatingFlyoutKind.Peek(), a.floatingFlyoutKindCur)
	}

	// Re-open flyout and pin it for continuous input
	a.mu.Lock()
	a.floatingFlyoutKindCur = "input"
	a.mu.Unlock()
	a.floatingFlyoutKind.Set("input")

	if err := ttInput.Click("固定快捷输入框"); err != nil {
		t.Fatal(err)
	}
	if !a.inputPinned.Peek() || !ttInput.HasText("已固定") {
		t.Fatalf("expected inputPinned=true and 已固定 label, pinned=%v texts=%q", a.inputPinned.Peek(), ttInput.Texts())
	}

	if err := ttInput.Click("快捷中文输入框"); err != nil {
		t.Fatal(err)
	}
	ttInput.Type("连续第一")
	ttInput.Key(0, ui.KeyEnter)
	ttInput.Frame()
	if pasteCalls != 2 || copied[len(copied)-1] != "连续第一" {
		t.Fatalf("expected first pinned submit pasted, pasteCalls=%d copied=%q", pasteCalls, copied)
	}
	if a.floatingFlyoutKind.Peek() != "input" || a.floatingFlyoutKindCur != "input" {
		t.Fatalf("expected pinned flyout to stay open after Enter, kind=%q cur=%q", a.floatingFlyoutKind.Peek(), a.floatingFlyoutKindCur)
	}

	// Second message immediately without re-clicking input field (refocus kept focus)
	ttInput.Type("连续第二")
	ttInput.Key(0, ui.KeyEnter)
	ttInput.Frame()
	if pasteCalls != 3 || copied[len(copied)-1] != "连续第二" {
		t.Fatalf("expected second continuous pinned submit pasted, pasteCalls=%d copied=%q", pasteCalls, copied)
	}
	if a.floatingFlyoutKind.Peek() != "input" || a.floatingFlyoutKindCur != "input" {
		t.Fatalf("expected pinned flyout still open after second Enter, kind=%q cur=%q", a.floatingFlyoutKind.Peek(), a.floatingFlyoutKindCur)
	}

	if err := ttInput.Click("固定快捷输入框"); err != nil {
		t.Fatal(err)
	}
	if a.inputPinned.Peek() || !ttInput.HasText("固定") {
		t.Fatalf("expected unpinned state after second click, pinned=%v texts=%q", a.inputPinned.Peek(), ttInput.Texts())
	}
	assertNoViewBugs(t, ttInput)
}

func TestCastAudioPassThroughAndWindowsVolumeSwitch(t *testing.T) {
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
		BatteryLevel:  85,
		BatteryKnown:  true,
		BrightnessPct: 50,
		VolumeKnown:   true,
		VolumePct:     80,
		VolumeIndex:   120,
		VolumeMin:     0,
		VolumeMax:     150,
	})

	type audioWrite struct {
		pct   int
		muted bool
	}
	var (
		mu         sync.Mutex
		boostCalls []string
		writes     []audioWrite
	)
	a.boostRemoteSubmixHook = func(_ context.Context, serial string) (scrcpy.RemoteSubmixBoostResult, error) {
		mu.Lock()
		boostCalls = append(boostCalls, serial)
		mu.Unlock()
		return scrcpy.RemoteSubmixBoostResult{Active: true, Applied: true, Cur: 150, Max: 150}, nil
	}
	a.queryAppAudioHook = func([]int) scrcpy.AppAudioState {
		return scrcpy.AppAudioState{Found: true, VolumePct: 100, Muted: false}
	}
	a.setAppAudioHook = func(_ []int, pct int, muted bool) bool {
		mu.Lock()
		writes = append(writes, audioWrite{pct: pct, muted: muted})
		mu.Unlock()
		return true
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

	// 1. Before launching any audio session, Control Center and tray control phone media volume (12/15).
	if err := tt.Click("设备连接与快捷控制"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("12/15") || tt.HasExactText("投屏") {
		t.Fatalf("expected phone volume bar 12/15 without cast badge before audio launch, texts=%q", tt.Texts())
	}
	if !trayHasLabel("静音") || trayHasLabel("投屏静音") {
		t.Fatal("expected phone mute label in tray before casting audio")
	}

	// 2. Launch App A with audio: triggers remote_submix 100% pass-through and switches UI/tray to Windows cast volume.
	a.LaunchAppFresh(0, false, false, false)
	tt.Frame()

	mu.Lock()
	gotBoosts := slices.Clone(boostCalls)
	mu.Unlock()
	if len(gotBoosts) != 1 || gotBoosts[0] != "SER001" {
		t.Fatalf("expected boostRemoteSubmixHook for SER001, got %v", gotBoosts)
	}
	if !tt.HasText("100%") || !tt.HasExactText("投屏") {
		t.Fatalf("expected cast volume badge and 100%% readout, texts=%q", tt.Texts())
	}
	if _, ok := tt.Find("投屏音量 70%"); !ok {
		t.Fatalf("expected discrete cast volume bar segments, texts=%q", tt.Texts())
	}
	if !trayHasLabel("投屏静音") || !trayHasLabel("投屏音量 -") || !trayHasLabel("投屏音量 +") {
		t.Fatal("expected tray volume items switched to 投屏音量/投屏静音 while casting audio")
	}

	// 3. Clicking segments, +/- steppers, and Mute routes to Windows per-app volume without altering phone VolumeIndex.
	if err := tt.Click("投屏音量 70%"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("70%") || !tt.HasText("投屏音量 70%") {
		t.Fatalf("expected 70%% readout and footer after clicking 70%%, texts=%q", tt.Texts())
	}
	if err := tt.Click("提高投屏音量"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("80%") {
		t.Fatalf("expected 80%% after stepping cast volume up, texts=%q", tt.Texts())
	}
	if err := tt.Click("降低投屏音量"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("70%") {
		t.Fatalf("expected 70%% after stepping cast volume down, texts=%q", tt.Texts())
	}
	if err := tt.Click("静音 / 取消静音"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("0%") || !tt.HasText("已静音投屏窗口") {
		t.Fatalf("expected muted cast volume 0%% and footer, texts=%q", tt.Texts())
	}
	if err := tt.Click("静音 / 取消静音"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("70%") || !tt.HasText("已取消投屏静音") {
		t.Fatalf("expected unmuted cast volume restored to 70%%, texts=%q", tt.Texts())
	}
	if gotPhoneIdx := a.quickState.Peek().VolumeIndex; gotPhoneIdx != 120 {
		t.Fatalf("expected phone VolumeIndex untouched at 120, got %d", gotPhoneIdx)
	}

	mu.Lock()
	wantWrites := []audioWrite{
		{pct: 70, muted: false},
		{pct: 80, muted: false},
		{pct: 70, muted: false},
		{pct: 70, muted: true},
		{pct: 70, muted: false},
	}
	gotWrites := slices.Clone(writes)
	mu.Unlock()
	if !slices.Equal(gotWrites, wantWrites) {
		t.Fatalf("unexpected setAppAudioHook writes = %+v, want %+v", gotWrites, wantWrites)
	}

	// 4. Launch App B (WantsAudio=true, HasAudio=false), close App A -> relay takes over and preserves 70%.
	a.LaunchMainDisplayWithOptions(false)
	tt.Frame()
	sessions := a.runningSessions.Peek()
	if len(sessions) != 2 {
		t.Fatalf("expected 2 running sessions before handoff, got %d", len(sessions))
	}
	writeCountBeforeRelay := len(gotWrites)
	a.CloseSession(sessions[0].ID, false)
	tt.Frame()

	if !a.castAudioActive.Peek() || !tt.HasText("70%") {
		t.Fatalf("expected cast audio active and preserved 70%% on relay handoff, active=%v texts=%q", a.castAudioActive.Peek(), tt.Texts())
	}
	mu.Lock()
	gotWritesAfterRelay := slices.Clone(writes)
	mu.Unlock()
	if len(gotWritesAfterRelay) <= writeCountBeforeRelay || gotWritesAfterRelay[len(gotWritesAfterRelay)-1] != (audioWrite{pct: 70, muted: false}) {
		t.Fatalf("expected relay handoff to re-apply preserved 70%% volume, writes=%+v", gotWritesAfterRelay)
	}

	// 5. Close final session (stops relay) -> Control Center & tray revert to phone volume bar (12/15).
	a.CloseSession(sessions[1].ID, false)
	tt.Frame()
	if a.castAudioActive.Peek() || !tt.HasText("12/15") || tt.HasExactText("投屏") {
		t.Fatalf("expected reversion to phone volume 12/15 without cast badge after closing all audio sessions, active=%v texts=%q", a.castAudioActive.Peek(), tt.Texts())
	}
	if _, ok := tt.Find("投屏音量 70%"); ok {
		t.Fatal("did not expect cast volume bar after all sessions closed")
	}
	if !trayHasLabel("静音") || trayHasLabel("投屏静音") {
		t.Fatal("expected tray volume items reverted to phone controls after sessions closed")
	}

	assertNoViewBugs(t, tt)
}