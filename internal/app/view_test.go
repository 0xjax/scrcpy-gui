package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/0xjax/scrcpy-gui/internal/config"
	"github.com/0xjax/scrcpy-gui/internal/paths"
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
