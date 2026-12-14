package app

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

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
	tt := ui.NewTester(a.View, 760, 560)
	t.Cleanup(tt.Close)

	if err := tt.RightClick("WeChat"); err != nil {
		t.Fatalf("RightClick WeChat failed: %v", err)
	}
	if err := tt.ChooseMenuItem("编辑名称与参数..."); err != nil {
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
	if loaded.Apps[1].Name != "微信" {
		t.Fatalf("expected persisted name 微信, got %q", loaded.Apps[1].Name)
	}
	assertNoViewBugs(t, tt)
}

func TestSettingsAndAddDialogsAndRuntimeView(t *testing.T) {
	a, p := newTestApp(t)
	tt := ui.NewTester(a.View, 760, 560)
	t.Cleanup(tt.Close)

	// Settings dialog + tab navigation + preset chip
	if err := tt.Click("设置"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("全局默认设置") {
		t.Fatalf("expected settings dialog, got %q", tt.Texts())
	}
	if err := tt.Click("显示与投屏"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("1600×1000"); err != nil {
		t.Fatal(err)
	}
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
	if loadedAfterSettings.Defaults.Display != "1600x1000/160" || loadedAfterSettings.Defaults.Bitrate != "12M" {
		t.Fatalf("expected preset chip values saved, got display=%q bitrate=%q",
			loadedAfterSettings.Defaults.Display, loadedAfterSettings.Defaults.Bitrate)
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

func TestSettingsScreenOffAndKeepActivePersist(t *testing.T) {
	a, p := newTestApp(t)
	tt := ui.NewTester(a.View, 760, 560)
	t.Cleanup(tt.Close)

	if err := tt.Click("设置"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("息屏与保活"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("启动时熄灭手机屏幕 (-S / --turn-screen-off)"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("关闭窗口时熄灭屏幕 (--power-off-on-close)"); err != nil {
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
	if err := tt.Click("勿扰模式"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("已开启手机勿扰模式") || !tt.HasText("已开启 · 点击关闭") {
		t.Fatalf("expected DND on feedback and open popover, texts=%q", tt.Texts())
	}
	if err := tt.Click("勿扰模式"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("已关闭手机勿扰模式") || !tt.HasText("已关闭 · 点击开启") {
		t.Fatalf("expected DND off feedback, texts=%q", tt.Texts())
	}

	// Sleep device (keeps popover open)
	if err := tt.Click("立即锁屏休眠"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("已发送锁屏休眠指令") {
		t.Fatalf("expected sleep footer, texts=%q", tt.Texts())
	}

	// Notifications (closes popover)
	if err := tt.Click("查看通知"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("已打开主屏并展开通知栏") {
		t.Fatalf("expected notifications footer, texts=%q", tt.Texts())
	}
	if tt.HasText("设备控制中心") {
		t.Fatal("expected popover closed after launching notifications")
	}

	// Quick Settings (reopen popover first)
	if err := tt.Click("设备连接与快捷控制"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("快捷设置"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("已打开主屏并展开快捷设置") {
		t.Fatalf("expected quick settings footer, texts=%q", tt.Texts())
	}

	// Open wireless dialog from popover and validate error handling
	if err := tt.Click("设备连接与快捷控制"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("无线配对"); err != nil {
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
	if err := tt.ChooseMenuItem("息屏镜像主屏 (-S)"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("已启动 手机主屏") {
		t.Fatalf("expected mirror launch footer, texts=%q", tt.Texts())
	}

	if err := tt.RightClick("WeChat"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("息屏启动 (-S)"); err != nil {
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
	if !tt.HasText("未添加（添加后可在 Windows 搜索启动）") {
		t.Fatalf("expected shortcut missing text, texts=%q", tt.Texts())
	}
	if err := tt.Click("添加到开始菜单"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("已添加到开始菜单（支持 Windows 搜索）") || !tt.HasText("更新快捷方式") {
		t.Fatalf("expected shortcut installed state, texts=%q", tt.Texts())
	}
	if !a.StartMenuShortcutExists() {
		t.Fatal("expected shortcut file created on disk")
	}

	if err := tt.Click("移除"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("未添加（添加后可在 Windows 搜索启动）") {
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
	if !tt.DragRegionAt(ui.Point{X: 430, Y: 22}) {
		t.Fatal("expected empty titlebar region to be draggable")
	}
	if pillRect, ok := tt.Find("设备连接与快捷控制"); !ok || tt.DragRegionAt(pillRect.Center()) {
		t.Fatalf("expected device pill (found=%v) not to trigger window drag", ok)
	}

	tt.SetVibrancy(false)

	wantSeq := []string{"light", "dark", "system"}
	for _, want := range wantSeq {
		if err := tt.Click("切换主题"); err != nil {
			t.Fatal(err)
		}
		if got := a.themeMode.Peek(); got != want {
			t.Fatalf("expected themeMode %q, got %q", want, got)
		}
		loaded, err := config.Load(p)
		if err != nil {
			t.Fatal(err)
		}
		if loaded.Defaults.Theme != want {
			t.Fatalf("expected persisted theme %q, got %q", want, loaded.Defaults.Theme)
		}
	}

	assertNoViewBugs(t, tt)
}

func TestSearchFilterAndScreenOffToolbarToggle(t *testing.T) {
	a, p := newTestApp(t)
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

	// 1-click toolbar screen-off toggle persists to config
	if err := tt.Click("息屏启动"); err != nil {
		t.Fatal(err)
	}
	if !a.turnScreenOff.Peek() {
		t.Fatal("expected turnScreenOff enabled after toolbar toggle")
	}
	loaded, err := config.Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if !loaded.Defaults.TurnScreenOff {
		t.Fatal("expected TurnScreenOff persisted true")
	}
	if err := tt.Click("息屏启动"); err != nil {
		t.Fatal(err)
	}
	if a.turnScreenOff.Peek() {
		t.Fatal("expected turnScreenOff disabled after second toolbar toggle")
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

	tt := ui.NewTester(a.View, 760, 560)
	t.Cleanup(tt.Close)

	if err := tt.Click("设备连接与快捷控制"); err != nil {
		t.Fatal(err)
	}

	mediaChecks := []struct {
		btn  string
		want string
	}{
		{"音量 +", "音量 +"},
		{"音量 -", "音量 -"},
		{"静音 / 取消静音", "已切换静音"},
		{"播放 / 暂停", "已切换播放/暂停"},
	}
	for _, tc := range mediaChecks {
		if err := tt.Click(tc.btn); err != nil {
			t.Fatalf("click %q failed: %v", tc.btn, err)
		}
		if !tt.HasText(tc.want) {
			t.Fatalf("expected feedback %q, texts=%q", tc.want, tt.Texts())
		}
		if !tt.HasText("投屏快捷键：Alt+O 息屏 · Alt+Shift+O 亮屏 · Alt+N 通知") {
			t.Fatalf("expected popover to remain open after %q", tc.btn)
		}
	}

	if err := tt.Click("息屏镜像"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("已启动 手机主屏") {
		t.Fatalf("expected main display launch feedback, texts=%q", tt.Texts())
	}
	if tt.HasText("投屏快捷键：Alt+O 息屏 · Alt+Shift+O 亮屏 · Alt+N 通知") {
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
		_ = tt.Click("息屏启动")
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
		tt.Close()
	}
	{
		a := newSnapshotApp(t)
		tt := ui.NewTesterWith(a.View, 760, 560, ui.TesterOptions{Dark: true})
		tt.SetTitleBar(ui.TitleBar{Height: 44, Right: 138, Bottom: 44})
		_ = tt.Click("设置")
		_ = tt.Click("息屏与保活")
		saveSnapshot(t, tt, dir, "06-settings-screenoff-dark.png")
		tt.Close()
	}

	// 6. Edit dialog Dark
	{
		a := newSnapshotApp(t)
		tt := ui.NewTesterWith(a.View, 760, 560, ui.TesterOptions{Dark: true})
		tt.SetTitleBar(ui.TitleBar{Height: 44, Right: 138, Bottom: 44})
		_ = tt.RightClick("微信")
		_ = tt.ChooseMenuItem("编辑名称与参数...")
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
