package scrcpy

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/0xjax/scrcpy-gui/internal/config"
	"github.com/0xjax/scrcpy-gui/internal/paths"
	scrcpyrt "github.com/0xjax/scrcpy-gui/internal/runtime"
)

func TestEmbeddedDexNotEmpty(t *testing.T) {
	if EmbeddedIconDexLen() < 1000 {
		t.Fatalf("expected embedded icon-helper.dex to be populated, got %d bytes", EmbeddedIconDexLen())
	}
}

func TestSplitArgsAndFullscreen(t *testing.T) {
	args := SplitArgs(`--max-fps=60 --window-title="My App" --turn-screen-off`)
	want := []string{"--max-fps=60", "--window-title=My App", "--turn-screen-off"}
	if !slices.Equal(args, want) {
		t.Fatalf("SplitArgs got %v, want %v", args, want)
	}
	if !HasFullscreenFlag("--max-fps=60 -f") || !HasFullscreenFlag("--fullscreen") {
		t.Fatal("expected fullscreen flag detection")
	}
	if HasFullscreenFlag("--max-fps=60") {
		t.Fatal("did not expect fullscreen flag")
	}
}

func TestBuildAppArgsAndFlexClamping(t *testing.T) {
	d := config.DefaultDefaults()

	normal := BuildAppArgs(d, config.AppEntry{Name: "Test", Package: "com.example.test"}, false)
	if !slices.Contains(normal, "-x") || !slices.Contains(normal, "--stay-awake") || !slices.Contains(normal, "--no-vd-system-decorations") {
		t.Fatalf("unexpected normal args: %v", normal)
	}
	if !slices.Contains(normal, "--start-app=com.example.test") || !slices.Contains(normal, "--window-title=Test") {
		t.Fatalf("missing start-app/window-title: %v", normal)
	}

	fs := BuildAppArgs(d, config.AppEntry{Name: "FS", Package: "com.example.test", ExtraArgs: "--fullscreen"}, false)
	if !slices.Contains(fs, "--new-display=1920x1200/160") {
		t.Fatalf("fullscreen display should not be clamped: %v", fs)
	}

	wantPortrait := "--new-display=" + ClampDisplayForFlex("600x1000/160")
	portrait := BuildAppArgs(d, config.AppEntry{Name: "Portrait", Package: "com.example.test", Display: "600x1000/160", NoAudio: true}, false)
	if !slices.Contains(portrait, wantPortrait) || !slices.Contains(portrait, "--no-audio") {
		t.Fatalf("portrait args mismatch: want %s, got %v", wantPortrait, portrait)
	}

	smallPortrait := BuildAppArgs(d, config.AppEntry{Name: "Small", Package: "com.example.test", Display: "300x320/160"}, false)
	if !slices.Contains(smallPortrait, "--new-display=300x320/160") {
		t.Fatalf("small portrait should not be clamped: %v", smallPortrait)
	}

	mirror := BuildMirrorArgs(d)
	if !slices.Contains(mirror, "-b16M") || !slices.Contains(mirror, "--window-title=手机主屏") {
		t.Fatalf("mirror args mismatch: %v", mirror)
	}
}

func TestClampDisplayForFlexOnWindows(t *testing.T) {
	if runtime.GOOS != "windows" {
		return
	}
	maxW, maxH, _, ok := TryGetSafeFlexBounds()
	if !ok {
		t.Fatal("expected TryGetSafeFlexBounds to succeed on Windows")
	}
	if maxW < 320 || maxH < 320 {
		t.Fatalf("unexpected work area bounds: %dx%d", maxW, maxH)
	}

	clamped := ClampDisplayForFlex("9999x9999/160")
	if clamped == "9999x9999/160" || !strings.HasSuffix(clamped, "/160") {
		t.Fatalf("expected 9999x9999/160 to be clamped with /160 suffix, got %q", clamped)
	}
}

func TestParseDeviceStatusOutput(t *testing.T) {
	out := "List of devices attached\n" +
		"adb-DEMO0001-mock01._adb-tls-connect._tcp\tdevice product:husky model:Pixel_8 device:husky\n"
	st := ParseDeviceStatusOutput(out)
	if st.State != StateConnected || st.Text != "Pixel 8 · 无线" {
		t.Fatalf("unexpected parsed status: %+v", st)
	}

	unauth := ParseDeviceStatusOutput("List of devices attached\nXYZ123 unauthorized\n")
	if unauth.State != StateUnauthorized {
		t.Fatalf("expected unauthorized, got %+v", unauth)
	}
}

func TestParseInstalledAppsOutput(t *testing.T) {
	out := " * Settings com.android.settings\n - WeChat com.tencent.mm\n - Alipay com.eg.android.AlipayGphone\n"
	items := ParseInstalledAppsOutput(out)
	if len(items) != 3 {
		t.Fatalf("expected 3 items, got %d", len(items))
	}
	if items[0].IsSystem || items[0].Package != "com.eg.android.AlipayGphone" {
		t.Fatalf("expected Alipay user app first, got %+v", items[0])
	}
	if !items[2].IsSystem || items[2].Package != "com.android.settings" {
		t.Fatalf("expected Settings system app last, got %+v", items[2])
	}
}

func TestIsValidPackageName(t *testing.T) {
	if !IsValidPackageName("com.tencent.mm") {
		t.Fatal("expected valid package name")
	}
	if IsValidPackageName("") || IsValidPackageName("com.bad;rm -rf") || IsValidPackageName("a b") {
		t.Fatal("expected invalid package name rejection")
	}
}

func TestLiveScrcpyVersionIfPresent(t *testing.T) {
	repoRoot := filepath.Clean(filepath.Join("..", ".."))
	p := paths.NewForRoot(repoRoot)
	active := scrcpyrt.ActiveVersion(p)
	scrcpyExe := scrcpyrt.ScrcpyExe(p)
	if active == "" {
		t.Skip("no active scrcpy runtime in test root")
	}
	if _, err := os.Stat(scrcpyExe); err != nil {
		t.Skip("active scrcpy.exe not present in test root")
	}
	res := RunCommandCapture(context.Background(), scrcpyExe, []string{"--version"}, filepath.Dir(scrcpyExe), 15*time.Second)
	outLower := strings.ToLower(res.Output)
	trimmed := strings.TrimPrefix(strings.ToLower(active), "v")
	verOK := strings.Contains(outLower, "scrcpy ")
	if trimmed != "" && trimmed[0] >= '0' && trimmed[0] <= '9' {
		verOK = verOK && strings.Contains(outLower, trimmed)
	}
	if res.ExitCode != 0 || !verOK {
		t.Fatalf("scrcpy --version failed: active=%q exit=%d out=%q", active, res.ExitCode, res.Output)
	}
}
