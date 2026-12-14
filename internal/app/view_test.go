package app

import (
	"os"
	"path/filepath"
	"testing"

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
		tt := ui.NewTesterWith(a.View, 640, 490, ui.TesterOptions{Dark: dark})
		t.Cleanup(tt.Close)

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
	tt := ui.NewTester(a.View, 640, 490)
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
	tt := ui.NewTester(a.View, 640, 490)
	t.Cleanup(tt.Close)

	// Settings dialog
	if err := tt.Click("设置"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("全局默认设置") {
		t.Fatalf("expected settings dialog, got %q", tt.Texts())
	}
	if err := tt.Click("保存"); err != nil {
		t.Fatal(err)
	}
	if tt.HasText("全局默认设置") {
		t.Fatal("expected settings dialog to close after save")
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
	tt := ui.NewTester(a.View, 640, 490)
	t.Cleanup(tt.Close)

	if err := tt.Click("设置"); err != nil {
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

	tt := ui.NewTester(a.View, 640, 490)
	t.Cleanup(tt.Close)

	// Switch target device
	if err := tt.Click("设备连接与快捷控制"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("Phone B · 无线"); err != nil {
		t.Fatal(err)
	}
	if a.SelectedSerial() != "192.168.1.50:34023" {
		t.Fatalf("expected SelectedSerial switched, got %q", a.SelectedSerial())
	}
	if !tt.HasText("已切换目标设备：Phone B · 无线") {
		t.Fatalf("expected device switch footer, texts=%q", tt.Texts())
	}

	// Toggle DND on and check menu checkmark, then toggle off
	if err := tt.Click("设备连接与快捷控制"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("勿扰模式"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("已开启手机勿扰模式") {
		t.Fatalf("expected DND on footer, texts=%q", tt.Texts())
	}
	if err := tt.Click("设备连接与快捷控制"); err != nil {
		t.Fatal(err)
	}
	dndChecked := false
	for _, it := range tt.SystemMenu().Items {
		if it.Label == "勿扰模式" {
			dndChecked = it.Checked
			break
		}
	}
	if !dndChecked {
		t.Fatal("expected DND menu item checked after toggle on")
	}
	if err := tt.ChooseMenuItem("勿扰模式"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("已关闭手机勿扰模式") {
		t.Fatalf("expected DND off footer, texts=%q", tt.Texts())
	}

	// Notifications, Quick Settings, and Sleep
	if err := tt.Click("设备连接与快捷控制"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("查看通知（主屏展开）"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("已打开主屏并展开通知栏") {
		t.Fatalf("expected notifications footer, texts=%q", tt.Texts())
	}

	if err := tt.Click("设备连接与快捷控制"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("快捷设置（主屏展开）"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("已打开主屏并展开快捷设置") {
		t.Fatalf("expected quick settings footer, texts=%q", tt.Texts())
	}

	if err := tt.Click("设备连接与快捷控制"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("立即锁屏休眠"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("已发送锁屏休眠指令") {
		t.Fatalf("expected sleep footer, texts=%q", tt.Texts())
	}

	// Open wireless dialog and validate error handling
	if err := tt.Click("设备连接与快捷控制"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("无线连接与配对..."); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("无线连接与配对") {
		t.Fatalf("expected wireless dialog open, texts=%q", tt.Texts())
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

func TestMirrorSplitMenuAndCardScreenOffLaunch(t *testing.T) {
	a, _ := newTestApp(t)
	tt := ui.NewTester(a.View, 640, 490)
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
	tt := ui.NewTester(a.View, 640, 490)
	t.Cleanup(tt.Close)

	if err := tt.Click("设置"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("未添加（添加后可在 Windows 搜索启动）") {
		t.Fatalf("expected shortcut missing text, texts=%q", tt.Texts())
	}
	tt.Scroll(ui.Point{X: 320, Y: 245}, 0, 600)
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
