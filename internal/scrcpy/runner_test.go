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
	if !slices.Contains(normal, "-x") || !slices.Contains(normal, "--stay-awake") || !slices.Contains(normal, "--keep-active") || !slices.Contains(normal, "--no-vd-system-decorations") {
		t.Fatalf("unexpected normal args: %v", normal)
	}
	if slices.Contains(normal, "--turn-screen-off") || slices.Contains(normal, "--power-off-on-close") {
		t.Fatalf("screen-off flags should be disabled by default: %v", normal)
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
	if !slices.Contains(mirror, "-b16M") || !slices.Contains(mirror, "--keep-active") || !slices.Contains(mirror, "--window-title=手机主屏") {
		t.Fatalf("mirror args mismatch: %v", mirror)
	}
}

func TestBuildArgsWithScreenOffAndSerial(t *testing.T) {
	d := config.DefaultDefaults()
	d.TurnScreenOff = true
	d.PowerOffOnClose = true

	args := BuildAppArgsWithOptions(d, config.AppEntry{Name: "App", Package: "com.example.app"}, LaunchOptions{
		Serial: "DEMO0001",
	})
	if len(args) < 2 || args[0] != "-s" || args[1] != "DEMO0001" {
		t.Fatalf("expected leading -s DEMO0001, got %v", args)
	}
	if !slices.Contains(args, "--turn-screen-off") || !slices.Contains(args, "--power-off-on-close") || !slices.Contains(args, "--keep-active") {
		t.Fatalf("expected screen-off and keep-active flags, got %v", args)
	}

	// ExtraArgs overriding -s and -S should not emit duplicates.
	dedup := BuildAppArgsWithOptions(d, config.AppEntry{
		Name:      "App",
		Package:   "com.example.app",
		ExtraArgs: "-s CUSTOM99 -S --keep-active",
	}, LaunchOptions{
		Serial:             "DEMO0001",
		ForceTurnScreenOff: true,
	})
	if slices.Contains(dedup, "DEMO0001") || slices.Contains(dedup, "--turn-screen-off") {
		t.Fatalf("expected ExtraArgs -s/-S to suppress duplicate flags, got %v", dedup)
	}

	dOff := config.DefaultDefaults()
	mirrorOff := BuildMirrorArgsWithOptions(dOff, LaunchOptions{
		Serial:             "192.168.1.50:5555",
		ForceTurnScreenOff: true,
	})
	if len(mirrorOff) < 2 || mirrorOff[0] != "-s" || mirrorOff[1] != "192.168.1.50:5555" || !slices.Contains(mirrorOff, "--turn-screen-off") {
		t.Fatalf("mirror options mismatch: %v", mirrorOff)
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
	if st.State != StateConnected || st.Text != "Pixel 8 · 无线" || len(st.Devices) != 1 || st.SelectedSerial != "adb-DEMO0001-mock01._adb-tls-connect._tcp" {
		t.Fatalf("unexpected parsed status: %+v", st)
	}

	multi := "List of devices attached\n" +
		"USB0001\tdevice product:akita model:Pixel_8a device:akita\n" +
		"192.168.1.50:34023\tdevice product:husky model:Pixel_8 device:husky\n"
	multiSt := ParseDeviceStatusOutput(multi)
	if multiSt.State != StateConnected || multiSt.Text != "已连接 2 台设备" || len(multiSt.Devices) != 2 || multiSt.SelectedSerial != "USB0001" {
		t.Fatalf("unexpected multi-device status: %+v", multiSt)
	}
	if multiSt.Devices[0].IsWireless || !multiSt.Devices[1].IsWireless {
		t.Fatalf("unexpected wireless flags in devices: %+v", multiSt.Devices)
	}

	unauth := ParseDeviceStatusOutput("List of devices attached\nXYZ123 unauthorized\n")
	if unauth.State != StateUnauthorized {
		t.Fatalf("expected unauthorized, got %+v", unauth)
	}
}

func TestWirelessParsersAndValidation(t *testing.T) {
	mdnsRaw := "List of discovered mdns services\n" +
		"adb-DEMO0001-pair\t_adb-tls-pairing._tcp\t192.168.1.50:39999\n" +
		"adb-DEMO0001-conn\t_adb-tls-connect._tcp\t192.168.1.50:34023\n" +
		"adb-DEMO0001-dup\t_adb-tls-connect._tcp\t192.168.1.50:34023\n" +
		"adb-DEMO0002-tcp\t_adb._tcp.\t192.168.1.66:5555\n"
	services := ParseMDNSServicesOutput(mdnsRaw)
	if len(services) != 2 || services[0].Address != "192.168.1.50:34023" || services[1].Address != "192.168.1.66:5555" {
		t.Fatalf("unexpected mDNS services: %+v", services)
	}

	if got, err := NormalizeWirelessAddr("192.168.1.50", "5555"); err != nil || got != "192.168.1.50:5555" {
		t.Fatalf("NormalizeWirelessAddr default port failed: %q, err=%v", got, err)
	}
	if got, err := NormalizeWirelessAddr("192.168.1.50:34023", "5555"); err != nil || got != "192.168.1.50:34023" {
		t.Fatalf("NormalizeWirelessAddr explicit port failed: %q, err=%v", got, err)
	}
	if _, err := NormalizeWirelessAddr("192.168.1.50", ""); err == nil {
		t.Fatal("expected error when port missing with empty defaultPort")
	}
	if _, err := NormalizeWirelessAddr("192.168.1.50:99999", "5555"); err == nil {
		t.Fatal("expected error for out-of-range port")
	}
	if _, err := NormalizeWirelessAddr("192.168.1.50;rm", "5555"); err == nil {
		t.Fatal("expected error for shell metacharacters")
	}
	if _, err := NormalizeWirelessAddr("", "5555"); err == nil {
		t.Fatal("expected error for empty address")
	}

	if !IsValidPairingCode("123456") || !IsValidPairingCode(" 004219 ") || !IsValidPairingCode("12345678") {
		t.Fatal("expected valid pairing codes to pass")
	}
	if IsValidPairingCode("123") || IsValidPairingCode("12ab56") || IsValidPairingCode("123456789") {
		t.Fatal("expected invalid pairing codes to fail")
	}

	routeOut := "127.0.0.0/8 dev lo scope link src 127.0.0.1\n192.168.1.0/24 dev wlan0 proto kernel scope link src 192.168.1.50\n"
	if ip := ParseDeviceIPv4(routeOut, ""); ip != "192.168.1.50" {
		t.Fatalf("ParseDeviceIPv4 route failed: got %q", ip)
	}
	addrOut := "2: wlan0: <BROADCAST,MULTICAST,UP>\n    inet 10.0.0.42/24 brd 10.0.0.255 scope global wlan0\n"
	if ip := ParseDeviceIPv4("", addrOut); ip != "10.0.0.42" {
		t.Fatalf("ParseDeviceIPv4 addr fallback failed: got %q", ip)
	}

	if ok, _ := ParseADBConnectResult("connected to 192.168.1.50:5555", 0); !ok {
		t.Fatal("expected connected result to pass")
	}
	if ok, _ := ParseADBConnectResult("already connected to 192.168.1.50:5555", 0); !ok {
		t.Fatal("expected already connected result to pass")
	}
	if ok, msg := ParseADBConnectResult("failed to connect to 192.168.1.50:5555", 0); ok || msg == "" || strings.Contains(msg, "failed to connect") {
		t.Fatalf("expected localized failure message for exit-0 failed connect, got ok=%v msg=%q", ok, msg)
	}
	if ok, msg := ParseADBConnectResult("cannot connect to 192.168.15.234:34023: No connection could be made because the target machine actively refused it. (10061)", 0); ok || msg != ErrWirelessPortClosed.Error() {
		t.Fatalf("expected ErrWirelessPortClosed translation, got ok=%v msg=%q", ok, msg)
	}
	if ok, msg := ParseADBConnectResult("cannot connect to 192.168.1.50:5555: timed out (10060)", 1); ok || !strings.Contains(msg, "连接超时") {
		t.Fatalf("expected localized timeout error, got ok=%v msg=%q", ok, msg)
	}

	if ok, _ := ParseADBPairResult("Successfully paired to 192.168.1.50:37123 [guid=adb-DEMO0001]", 0); !ok {
		t.Fatal("expected pair success")
	}
	if ok, msg := ParseADBPairResult("Failed: Wrong password or connection was dropped", 0); ok || !strings.Contains(msg, "配对失败") || strings.Contains(msg, "Wrong password") {
		t.Fatalf("expected localized pair failure message, got ok=%v msg=%q", ok, msg)
	}

	if !slices.Equal(adbArgs("", "get-state"), []string{"get-state"}) {
		t.Fatalf("unexpected empty serial adbArgs")
	}
	if !slices.Equal(adbArgs("DEMO0001", "get-state"), []string{"-s", "DEMO0001", "get-state"}) {
		t.Fatalf("unexpected serial adbArgs")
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
