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
	if !slices.Contains(normal, "--keyboard=uhid") || !slices.Contains(normal, "--display-ime-policy=local") {
		t.Fatalf("expected default physical keyboard + local IME flags on normal args, got %v", normal)
	}
	if !slices.Contains(normal, "--mouse-bind="+VirtualDisplayMouseBind) {
		t.Fatalf("expected virtual display mouse-bind flag on normal args, got %v", normal)
	}

	fs := BuildAppArgs(d, config.AppEntry{Name: "FS", Package: "com.example.test", ExtraArgs: "--fullscreen"}, false)
	if !slices.Contains(fs, "--new-display="+config.DefaultDisplay) {
		t.Fatalf("fullscreen display should not be clamped: %v", fs)
	}

	fsCustom := BuildAppArgs(d, config.AppEntry{Name: "FSWide", Package: "com.example.test", Display: "1920x1200/240", ExtraArgs: "--fullscreen"}, false)
	if !slices.Contains(fsCustom, "--new-display=1920x1200/240") {
		t.Fatalf("custom fullscreen display should not be clamped: %v", fsCustom)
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
	if !slices.Contains(mirror, "-b16M") || !slices.Contains(mirror, "--keep-active") || !slices.Contains(mirror, "--keyboard=uhid") || !slices.Contains(mirror, "--window-title=手机主屏") {
		t.Fatalf("mirror args mismatch: %v", mirror)
	}
	for _, tok := range mirror {
		if strings.HasPrefix(tok, "--display-ime-policy") || strings.HasPrefix(tok, "--mouse-bind") {
			t.Fatalf("mirror args must never emit --display-ime-policy or --mouse-bind, got %v", mirror)
		}
	}
}

func TestBuildArgsWithScreenOffAndSerial(t *testing.T) {
	d := config.DefaultDefaults()
	d.TurnScreenOff = true

	args := BuildAppArgsWithOptions(d, config.AppEntry{Name: "App", Package: "com.example.app"}, LaunchOptions{
		Serial: "DEMO0001",
	})
	if len(args) < 2 || args[0] != "-s" || args[1] != "DEMO0001" {
		t.Fatalf("expected leading -s DEMO0001, got %v", args)
	}
	if !slices.Contains(args, "--turn-screen-off") || !slices.Contains(args, "--keep-active") || slices.Contains(args, "--power-off-on-close") {
		t.Fatalf("expected screen-off and keep-active without power-off-on-close, got %v", args)
	}

	manualCloseOff := BuildAppArgsWithOptions(d, config.AppEntry{
		Name:      "App",
		Package:   "com.example.app",
		ExtraArgs: "--power-off-on-close",
	}, LaunchOptions{Serial: "DEMO0001"})
	if !slices.Contains(manualCloseOff, "--power-off-on-close") {
		t.Fatalf("expected manual ExtraArgs --power-off-on-close preserved, got %v", manualCloseOff)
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

	// Cold-start policy is resolved by ShouldColdStart (handled pre-launch via `am stop-app`),
	// while BuildAppArgsWithOptions deliberately omits upstream `+pkg` so scrcpy-server never
	// invokes forceStopPackage (which sets Android 15+ FLAG_STOPPED and breaks widgets).
	dCold := config.DefaultDefaults()
	dCold.StopAppOnClose = true
	if !ShouldColdStart(dCold, config.AppEntry{Name: "App", Package: "com.example.app"}, LaunchOptions{}) {
		t.Fatal("expected global StopAppOnClose to request cold start")
	}
	coldGlobal := BuildAppArgsWithOptions(dCold, config.AppEntry{Name: "App", Package: "com.example.app"}, LaunchOptions{})
	if !slices.Contains(coldGlobal, "--start-app=com.example.app") || slices.Contains(coldGlobal, "--start-app=+com.example.app") || !slices.Contains(coldGlobal, "--vd-name=com.example.app") {
		t.Fatalf("expected global StopAppOnClose to omit + prefix in scrcpy args, got %v", coldGlobal)
	}
	if ShouldColdStart(dCold, config.AppEntry{Name: "WeChat", Package: "com.tencent.mm", StopOnClose: "never"}, LaunchOptions{}) {
		t.Fatal("expected StopOnClose=never to skip cold start")
	}
	neverOverride := BuildAppArgsWithOptions(dCold, config.AppEntry{Name: "WeChat", Package: "com.tencent.mm", StopOnClose: "never"}, LaunchOptions{})
	if !slices.Contains(neverOverride, "--start-app=com.tencent.mm") {
		t.Fatalf("expected StopOnClose=never to omit + prefix, got %v", neverOverride)
	}
	if !ShouldColdStart(config.DefaultDefaults(), config.AppEntry{Name: "Video", Package: "com.phoenix.read", StopOnClose: "always"}, LaunchOptions{}) {
		t.Fatal("expected StopOnClose=always to request cold start")
	}
	alwaysOverride := BuildAppArgsWithOptions(config.DefaultDefaults(), config.AppEntry{Name: "Video", Package: "com.phoenix.read", StopOnClose: "always"}, LaunchOptions{})
	if !slices.Contains(alwaysOverride, "--start-app=com.phoenix.read") || slices.Contains(alwaysOverride, "--start-app=+com.phoenix.read") {
		t.Fatalf("expected StopOnClose=always to omit + prefix in scrcpy args, got %v", alwaysOverride)
	}
	if !ShouldColdStart(config.DefaultDefaults(), config.AppEntry{Name: "WeChat", Package: "com.tencent.mm", StopOnClose: "never"}, LaunchOptions{ForceColdStart: true}) {
		t.Fatal("expected ForceColdStart to request cold start even when StopOnClose=never")
	}
	forcedCold := BuildAppArgsWithOptions(config.DefaultDefaults(), config.AppEntry{Name: "WeChat", Package: "com.tencent.mm", StopOnClose: "never"}, LaunchOptions{ForceColdStart: true})
	if !slices.Contains(forcedCold, "--start-app=com.tencent.mm") || slices.Contains(forcedCold, "--start-app=+com.tencent.mm") {
		t.Fatalf("expected ForceColdStart to omit + prefix in scrcpy args, got %v", forcedCold)
	}

	// Input mode presets (uhid+local, sdk+local, sdk+fallback), manual hide, and ExtraArgs overrides.
	dUHID := config.DefaultDefaults()
	uhidApp := BuildAppArgsWithOptions(dUHID, config.AppEntry{Name: "WeChat", Package: "com.tencent.mm"}, LaunchOptions{Serial: "SER01"})
	if !slices.Contains(uhidApp, "--keyboard=uhid") || !slices.Contains(uhidApp, "--display-ime-policy=local") {
		t.Fatalf("expected --keyboard=uhid and --display-ime-policy=local on default app args, got %v", uhidApp)
	}

	dWindowIME := config.DefaultDefaults()
	dWindowIME.KeyboardMode = "sdk"
	dWindowIME.DisplayIMEPolicy = "local"
	windowIMEApp := BuildAppArgsWithOptions(dWindowIME, config.AppEntry{Name: "App", Package: "com.example.app"}, LaunchOptions{})
	if slices.Contains(windowIMEApp, "--keyboard=uhid") || !slices.Contains(windowIMEApp, "--display-ime-policy=local") {
		t.Fatalf("expected sdk keyboard (no --keyboard=uhid) and --display-ime-policy=local, got %v", windowIMEApp)
	}

	dPhoneIME := config.DefaultDefaults()
	dPhoneIME.KeyboardMode = "sdk"
	dPhoneIME.DisplayIMEPolicy = "fallback"
	phoneIMEApp := BuildAppArgsWithOptions(dPhoneIME, config.AppEntry{Name: "App", Package: "com.example.app"}, LaunchOptions{})
	if slices.Contains(phoneIMEApp, "--keyboard=uhid") || !slices.Contains(phoneIMEApp, "--display-ime-policy=fallback") {
		t.Fatalf("expected sdk keyboard and --display-ime-policy=fallback, got %v", phoneIMEApp)
	}

	dHide := config.DefaultDefaults()
	dHide.KeyboardMode = "sdk"
	dHide.DisplayIMEPolicy = "hide"
	hideApp := BuildAppArgsWithOptions(dHide, config.AppEntry{Name: "App", Package: "com.example.app"}, LaunchOptions{})
	if slices.Contains(hideApp, "--keyboard=uhid") || !slices.Contains(hideApp, "--display-ime-policy=hide") {
		t.Fatalf("expected sdk keyboard (no --keyboard=uhid) and --display-ime-policy=hide, got %v", hideApp)
	}

	overrideApp := BuildAppArgsWithOptions(dUHID, config.AppEntry{
		Name:      "Game",
		Package:   "com.example.game",
		ExtraArgs: "-K --display-ime-policy=hide --mouse-bind=b---:++++",
	}, LaunchOptions{})
	if slices.Contains(overrideApp, "--keyboard=uhid") || slices.Contains(overrideApp, "--display-ime-policy=local") || slices.Contains(overrideApp, "--mouse-bind="+VirtualDisplayMouseBind) {
		t.Fatalf("expected ExtraArgs -K/--display-ime-policy/--mouse-bind to suppress duplicate global flags, got %v", overrideApp)
	}
	if !slices.Contains(overrideApp, "--mouse-bind=b---:++++") {
		t.Fatalf("expected custom ExtraArgs --mouse-bind preserved, got %v", overrideApp)
	}

	uhidMouseApp := BuildAppArgsWithOptions(dUHID, config.AppEntry{
		Name:      "Remote",
		Package:   "com.example.remote",
		ExtraArgs: "-M",
	}, LaunchOptions{})
	for _, tok := range uhidMouseApp {
		if strings.HasPrefix(tok, "--mouse-bind") {
			t.Fatalf("expected ExtraArgs -M to skip SDK virtual display --mouse-bind, got %v", uhidMouseApp)
		}
	}

	uhidMirror := BuildMirrorArgsWithOptions(dUHID, LaunchOptions{Serial: "SER01"})
	if !slices.Contains(uhidMirror, "--keyboard=uhid") {
		t.Fatalf("expected --keyboard=uhid on mirror args, got %v", uhidMirror)
	}
	for _, tok := range uhidMirror {
		if strings.HasPrefix(tok, "--display-ime-policy") || strings.HasPrefix(tok, "--mouse-bind") {
			t.Fatalf("mirror args must never emit --display-ime-policy or --mouse-bind, got %v", uhidMirror)
		}
	}
}

func TestClampDisplayForFlexOnWindows(t *testing.T) {
	if runtime.GOOS != "windows" {
		return
	}
	maxW, maxH, scale, ok := TryGetSafeFlexBounds()
	if !ok {
		t.Fatal("expected TryGetSafeFlexBounds to succeed on Windows")
	}
	if maxW < 320 || maxH < 320 || scale <= 0 {
		t.Fatalf("unexpected work area bounds: %dx%d scale=%.2f", maxW, maxH, scale)
	}
	_, topChrome, bottomChrome := queryStandardWindowChrome(int(96.0*scale+0.5), scale)
	if topChrome < 16 || topChrome > int(80*scale) || bottomChrome <= 0 {
		t.Fatalf("unexpected window chrome dimensions: top=%d bottom=%d scale=%.2f", topChrome, bottomChrome, scale)
	}

	clamped := ClampDisplayForFlex("9999x9999/160")
	if clamped == "9999x9999/160" {
		t.Fatalf("expected 9999x9999/160 to be clamped, got %q", clamped)
	}
	spec, ok := ParseDisplaySpec(clamped)
	if !ok || spec.Width <= 0 || spec.Height <= 0 || spec.Width > maxW || spec.Height > maxH {
		t.Fatalf("expected clamped bounds <= %dx%d, got %q (%+v)", maxW, maxH, clamped, spec)
	}
	if spec.DPI != 160 {
		t.Fatalf("expected ClampDisplayForFlex to preserve DPI=160, got %d (%q)", spec.DPI, clamped)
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

func TestDeduplicateDeviceStatusAndEndpointMatching(t *testing.T) {
	// 1. Exact duplicate wireless transports (IP:port + native mDNS TLS for same phone)
	dupOut := "List of devices attached\n" +
		"192.168.15.234:42521\tdevice product:PD2507 model:V2507A device:PD2507 transport_id:22\n" +
		"adb-10AF9P0L2C0057C-vKLRMG._adb-tls-connect._tcp\tdevice product:PD2507 model:V2507A device:PD2507 transport_id:21\n"
	services := ParseMDNSServicesOutput("List of discovered mdns services\n" +
		"adb-10AF9P0L2C0057C-vKLRMG\t_adb-tls-connect._tcp\t192.168.15.234:42521\n")

	dedup := DeduplicateDeviceStatus(ParseDeviceStatusOutput(dupOut), services)
	if dedup.State != StateConnected || len(dedup.Devices) != 1 {
		t.Fatalf("expected duplicate wireless transports collapsed to 1 device, got %+v", dedup)
	}
	if dedup.Devices[0].Serial != "adb-10AF9P0L2C0057C-vKLRMG._adb-tls-connect._tcp" {
		t.Fatalf("expected native mDNS transport preserved, got %q", dedup.Devices[0].Serial)
	}
	if dedup.Devices[0].Address != "192.168.15.234:42521" {
		t.Fatalf("expected mDNS Address populated, got %q", dedup.Devices[0].Address)
	}
	if dedup.Text != "V2507A · 无线" || dedup.SelectedSerial != dedup.Devices[0].Serial {
		t.Fatalf("unexpected dedup header/selection: %+v", dedup)
	}

	// 2. Trailing dot normalization in both mDNS type and device serial
	dotOut := "List of devices attached\n" +
		"192.168.15.234:42521\tdevice product:PD2507 model:V2507A device:PD2507\n" +
		"adb-10AF9P0L2C0057C-vKLRMG._adb-tls-connect._tcp.\tdevice product:PD2507 model:V2507A device:PD2507\n"
	dotServices := ParseMDNSServicesOutput("List of discovered mdns services\n" +
		"adb-10AF9P0L2C0057C-vKLRMG\t_adb-tls-connect._tcp.\t192.168.15.234:42521\n")
	dotDedup := DeduplicateDeviceStatus(ParseDeviceStatusOutput(dotOut), dotServices)
	if len(dotDedup.Devices) != 1 || dotDedup.Devices[0].Address != "192.168.15.234:42521" {
		t.Fatalf("expected trailing-dot mDNS dedup to collapse to 1 device, got %+v", dotDedup)
	}

	// 3. Same phone over USB + mDNS wireless keeps both channels
	usbAndWirelessOut := "List of devices attached\n" +
		"10AF9P0L2C0057C\tdevice product:PD2507 model:V2507A device:PD2507\n" +
		"adb-10AF9P0L2C0057C-vKLRMG._adb-tls-connect._tcp\tdevice product:PD2507 model:V2507A device:PD2507\n"
	usbWirelessSt := DeduplicateDeviceStatus(ParseDeviceStatusOutput(usbAndWirelessOut), services)
	if len(usbWirelessSt.Devices) != 2 || usbWirelessSt.Text != "已连接 2 台设备" {
		t.Fatalf("expected USB + wireless to remain 2 transports, got %+v", usbWirelessSt)
	}
	if usbWirelessSt.Devices[1].Address != "192.168.15.234:42521" {
		t.Fatalf("expected mDNS Address populated alongside USB, got %+v", usbWirelessSt.Devices[1])
	}

	// 4. Two genuinely distinct wireless phones with identical model remain 2 devices
	twoPhonesOut := "List of devices attached\n" +
		"192.168.15.100:5555\tdevice product:PD2507 model:V2507A device:PD2507\n" +
		"adb-10AF9P0L2C0057C-vKLRMG._adb-tls-connect._tcp\tdevice product:PD2507 model:V2507A device:PD2507\n"
	twoPhonesSt := DeduplicateDeviceStatus(ParseDeviceStatusOutput(twoPhonesOut), services)
	if len(twoPhonesSt.Devices) != 2 || twoPhonesSt.Text != "已连接 2 台设备" {
		t.Fatalf("expected 2 distinct phones to remain 2 devices, got %+v", twoPhonesSt)
	}

	// 5. FindOnlineSerialForEndpoint prefers mDNS serial, falls back to IP:port, misses mismatched port
	bothDevices := ParseDeviceStatusOutput(dupOut).Devices
	if got := FindOnlineSerialForEndpoint(bothDevices, services, "192.168.15.234:42521"); got != "adb-10AF9P0L2C0057C-vKLRMG._adb-tls-connect._tcp" {
		t.Fatalf("expected mDNS serial preferred, got %q", got)
	}
	ipOnlyDevices := []ConnectedDevice{{Serial: "192.168.15.234:42521", IsWireless: true}}
	if got := FindOnlineSerialForEndpoint(ipOnlyDevices, nil, "192.168.15.234:42521"); got != "192.168.15.234:42521" {
		t.Fatalf("expected ip:port fallback serial, got %q", got)
	}
	if got := FindOnlineSerialForEndpoint(bothDevices, services, "192.168.15.234:5555"); got != "" {
		t.Fatalf("expected empty serial on port mismatch, got %q", got)
	}

	// 6. IsMDNSServiceConnected matches by mDNS serial, Address, or ip:port serial
	svcConnected := MDNSService{Name: "adb-10AF9P0L2C0057C-vKLRMG", Type: "_adb-tls-connect._tcp.", Address: "192.168.15.234:42521"}
	svcOther := MDNSService{Name: "adb-OTHER002-abc123", Type: "_adb-tls-connect._tcp", Address: "192.168.15.200:41111"}
	if !IsMDNSServiceConnected(dedup.Devices, svcConnected) {
		t.Fatal("expected mDNS service connected via mDNS serial / Address")
	}
	if !IsMDNSServiceConnected(ipOnlyDevices, svcConnected) {
		t.Fatal("expected mDNS service connected via ip:port serial")
	}
	if !IsMDNSServiceConnected([]ConnectedDevice{{Serial: "adb-10AF9P0L2C0057C-vKLRMG._adb-tls-connect._tcp", IsWireless: true}}, svcConnected) {
		t.Fatal("expected mDNS service connected by canonical mDNS serial without Address")
	}
	if IsMDNSServiceConnected(dedup.Devices, svcOther) {
		t.Fatal("did not expect unconnected mDNS service to match")
	}

	// 7. FormatDeviceSubtitle formatting cases
	if got := FormatDeviceSubtitle(ConnectedDevice{Serial: "adb-10AF9P0L2C0057C-vKLRMG._adb-tls-connect._tcp", Address: "192.168.15.234:42521"}); got != "192.168.15.234:42521" {
		t.Fatalf("expected Address subtitle, got %q", got)
	}
	if got := FormatDeviceSubtitle(ConnectedDevice{Serial: "adb-10AF9P0L2C0057C-vKLRMG._adb-tls-connect._tcp"}); got != "mDNS · 10AF9P0L2C0057C" {
		t.Fatalf("expected short mDNS subtitle, got %q", got)
	}
	if got := FormatDeviceSubtitle(ConnectedDevice{Serial: "192.168.15.100:5555"}); got != "192.168.15.100:5555" {
		t.Fatalf("expected ip:port subtitle, got %q", got)
	}
	if got := FormatDeviceSubtitle(ConnectedDevice{Serial: "USB0001"}); got != "USB0001" {
		t.Fatalf("expected USB serial subtitle, got %q", got)
	}
}

func TestDeduplicateWirelessByHardwareSerial(t *testing.T) {
	// 1. Empty mDNS services + duplicate wireless transports sharing ro.serialno prefers native mDNS
	dupOut := "List of devices attached\n" +
		"192.168.15.234:42521\tdevice product:PD2507 model:V2507A device:PD2507 transport_id:22\n" +
		"adb-10AF9P0L2C0057C-vKLRMG._adb-tls-connect._tcp\tdevice product:PD2507 model:V2507A device:PD2507 transport_id:21\n"
	hwSame := map[string]string{
		"192.168.15.234:42521":                             "10AF9P0L2C0057C",
		"adb-10AF9P0L2C0057C-vKLRMG._adb-tls-connect._tcp": "10AF9P0L2C0057C",
	}
	dedup := DeduplicateWirelessByHardwareSerial(ParseDeviceStatusOutput(dupOut), hwSame)
	if dedup.State != StateConnected || len(dedup.Devices) != 1 {
		t.Fatalf("expected hardware-serial fallback to collapse to 1 device, got %+v", dedup)
	}
	if dedup.Devices[0].Serial != "adb-10AF9P0L2C0057C-vKLRMG._adb-tls-connect._tcp" {
		t.Fatalf("expected native mDNS serial preserved, got %q", dedup.Devices[0].Serial)
	}
	if dedup.Text != "V2507A · 无线" || dedup.SelectedSerial != dedup.Devices[0].Serial {
		t.Fatalf("unexpected dedup status after hardware-serial fallback: %+v", dedup)
	}

	// 2. Two ip:port wireless endpoints on the same phone preserve current SelectedSerial
	twoPorts := ParseDeviceStatusOutput("List of devices attached\n" +
		"192.168.15.234:5555\tdevice product:PD2507 model:V2507A device:PD2507\n" +
		"192.168.15.234:42521\tdevice product:PD2507 model:V2507A device:PD2507\n")
	twoPorts.SelectedSerial = "192.168.15.234:42521"
	twoPortsDedup := DeduplicateWirelessByHardwareSerial(twoPorts, map[string]string{
		"192.168.15.234:5555":  "10AF9P0L2C0057C",
		"192.168.15.234:42521": "10AF9P0L2C0057C",
	})
	if len(twoPortsDedup.Devices) != 1 || twoPortsDedup.SelectedSerial != "192.168.15.234:42521" {
		t.Fatalf("expected SelectedSerial :42521 preserved when deduping ip:port transports, got %+v", twoPortsDedup)
	}

	// 3. Same phone connected via USB + wireless keeps both transports
	usbAndWireless := ParseDeviceStatusOutput("List of devices attached\n" +
		"10AF9P0L2C0057C\tdevice product:PD2507 model:V2507A device:PD2507\n" +
		"adb-10AF9P0L2C0057C-vKLRMG._adb-tls-connect._tcp\tdevice product:PD2507 model:V2507A device:PD2507\n")
	usbAndWirelessDedup := DeduplicateWirelessByHardwareSerial(usbAndWireless, map[string]string{
		"adb-10AF9P0L2C0057C-vKLRMG._adb-tls-connect._tcp": "10AF9P0L2C0057C",
	})
	if len(usbAndWirelessDedup.Devices) != 2 || usbAndWirelessDedup.Text != "已连接 2 台设备" {
		t.Fatalf("expected USB + wireless to remain 2 transports, got %+v", usbAndWirelessDedup)
	}

	// 4. Distinct hardware serials or unknown/empty values are never merged
	distinctPhones := ParseDeviceStatusOutput("List of devices attached\n" +
		"192.168.15.100:5555\tdevice product:PD2507 model:V2507A device:PD2507\n" +
		"192.168.15.234:42521\tdevice product:PD2507 model:V2507A device:PD2507\n")
	distinctRes := DeduplicateWirelessByHardwareSerial(distinctPhones, map[string]string{
		"192.168.15.100:5555":  "SERIAL_A",
		"192.168.15.234:42521": "SERIAL_B",
	})
	if len(distinctRes.Devices) != 2 {
		t.Fatalf("expected distinct hardware serials preserved, got %+v", distinctRes)
	}
	unknownRes := DeduplicateWirelessByHardwareSerial(distinctPhones, map[string]string{
		"192.168.15.100:5555":  "unknown",
		"192.168.15.234:42521": "unknown",
	})
	if len(unknownRes.Devices) != 2 {
		t.Fatalf("expected unknown hardware serials preserved, got %+v", unknownRes)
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

func TestAppCatalogCacheAndIconResolution(t *testing.T) {
	p := paths.NewForRoot(t.TempDir())

	if empty := LoadAppCatalogCache(p); len(empty.Apps) != 0 || empty.DeviceKey != "" {
		t.Fatalf("expected empty initial cache, got %+v", empty)
	}

	kMDNS := DeviceCatalogKey(ConnectedDevice{
		Serial:     "adb-10AF9P0L2C0057C-vKLRMG._adb-tls-connect._tcp",
		Model:      "V2507A",
		IsWireless: true,
	})
	if kMDNS != "V2507A|mdns:10af9p0l2c0057c" {
		t.Fatalf("unexpected mDNS device key: %q", kMDNS)
	}
	kIP := DeviceCatalogKey(ConnectedDevice{
		Serial:     "192.168.15.234:42521",
		Model:      "V2507A",
		IsWireless: true,
	})
	if kIP != "V2507A|ip:192.168.15.234" {
		t.Fatalf("unexpected wireless IP device key: %q", kIP)
	}

	wantCache := AppCatalogCache{
		DeviceKey: kMDNS,
		UpdatedAt: 1797250000,
		Apps: []DeviceAppItem{
			{Name: "Telegram", Package: "org.telegram.messenger", IsSystem: false},
			{Name: "Settings", Package: "com.android.settings", IsSystem: true},
		},
	}
	if err := SaveAppCatalogCache(p, wantCache); err != nil {
		t.Fatalf("SaveAppCatalogCache failed: %v", err)
	}
	loaded := LoadAppCatalogCache(p)
	if loaded.DeviceKey != wantCache.DeviceKey || loaded.UpdatedAt != wantCache.UpdatedAt || !slices.Equal(loaded.Apps, wantCache.Apps) {
		t.Fatalf("loaded catalog mismatch: got %+v, want %+v", loaded, wantCache)
	}

	// Cached icon in data/cache/icons resolves via ResolveCachedIconPath / ResolveAnyIconPath,
	// NOT ResolveIconPath (so launcher cards keep user-managed data/icons separate).
	if err := os.MkdirAll(p.CacheIconsDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	cachedIcon := filepath.Join(p.CacheIconsDir(), "org.telegram.messenger.png")
	if err := os.WriteFile(cachedIcon, []byte{0x89, 0x50, 0x4E, 0x47, 1, 2, 3, 4}, 0o644); err != nil {
		t.Fatal(err)
	}
	if got := ResolveIconPath(p, config.AppEntry{Package: "org.telegram.messenger"}); got != "" {
		t.Fatalf("expected ResolveIconPath to ignore cache icons, got %q", got)
	}
	if got := ResolveCachedIconPath(p, "org.telegram.messenger"); got != cachedIcon {
		t.Fatalf("expected ResolveCachedIconPath %q, got %q", cachedIcon, got)
	}
	if got := ResolveAnyIconPath(p, config.AppEntry{Package: "org.telegram.messenger"}); got != cachedIcon {
		t.Fatalf("expected ResolveAnyIconPath %q, got %q", cachedIcon, got)
	}

	// CopyCachedIconToUserIcons promotes cached icon to data/icons/.
	if !CopyCachedIconToUserIcons(p, "org.telegram.messenger") {
		t.Fatal("expected CopyCachedIconToUserIcons to succeed")
	}
	promoted := filepath.Join(p.IconsDir(), "org.telegram.messenger.png")
	if got := ResolveIconPath(p, config.AppEntry{Package: "org.telegram.messenger"}); got != promoted {
		t.Fatalf("expected promoted icon %q, got %q", promoted, got)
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

func TestExtractOfflineWirelessSerials(t *testing.T) {
	raw := "List of devices attached\n" +
		"USB12345\toffline product:x model:Y\n" +
		"192.168.15.234:42521\toffline\n" +
		"adb-10AF9P0L2C0057C-vKLRMG._adb-tls-connect._tcp\toffline transport_id:4\n" +
		"192.168.15.234:42521\toffline\n" +
		"192.168.15.200:5555\tdevice product:PD2507 model:V2507A\n"
	got := ExtractOfflineWirelessSerials(raw)
	want := []string{"192.168.15.234:42521", "adb-10AF9P0L2C0057C-vKLRMG._adb-tls-connect._tcp"}
	if !slices.Equal(got, want) {
		t.Fatalf("ExtractOfflineWirelessSerials = %v, want %v", got, want)
	}
}

func TestBuildMirrorNoAudioAndRelayArgs(t *testing.T) {
	d := config.DefaultDefaults()
	noAudioMirror := BuildMirrorArgsWithOptions(d, LaunchOptions{
		Serial:       "SER001",
		ForceNoAudio: true,
	})
	if !slices.Contains(noAudioMirror, "--no-audio") {
		t.Fatalf("expected --no-audio on secondary mirror session, got %v", noAudioMirror)
	}

	relay := BuildAudioRelayArgs("SER001")
	wantRelay := []string{"-s", "SER001", "--no-video", "--no-control", "--no-window"}
	if !slices.Equal(relay, wantRelay) {
		t.Fatalf("BuildAudioRelayArgs = %v, want %v", relay, wantRelay)
	}

	relayDefault := BuildAudioRelayArgs("")
	if !slices.Equal(relayDefault, []string{"--no-video", "--no-control", "--no-window"}) {
		t.Fatalf("BuildAudioRelayArgs(\"\") = %v", relayDefault)
	}
}

func TestBuildAppArgsDisableFlexCompat(t *testing.T) {
	d := config.DefaultDefaults()
	app := config.AppEntry{
		Name:    "Weather",
		Package: "com.vivo.weather",
		Display: "1920x1080/200",
	}
	wantDisp := "--new-display=" + ClampDisplayForFlex("1920x1080/200")
	compatArgs := BuildAppArgsWithOptions(d, app, LaunchOptions{
		DisableFlexDisplay: true,
	})
	if !slices.Contains(compatArgs, wantDisp) {
		t.Fatalf("expected clamped display %q preserved when DisableFlexDisplay=true, got %v", wantDisp, compatArgs)
	}
	if slices.Contains(compatArgs, "-x") {
		t.Fatalf("did not expect -x flag when DisableFlexDisplay=true, got %v", compatArgs)
	}

	normalArgs := BuildAppArgsWithOptions(d, app, LaunchOptions{})
	if !slices.Contains(normalArgs, "-x") {
		t.Fatalf("expected -x flag when DisableFlexDisplay=false, got %v", normalArgs)
	}
}

func TestEvaluateStopAppResult(t *testing.T) {
	cases := []struct {
		name         string
		output       string
		exitCode     int
		wantOK       bool
		wantFallback bool
	}{
		{
			name:         "android13_plus_clean_success",
			output:       "",
			exitCode:     0,
			wantOK:       true,
			wantFallback: false,
		},
		{
			name:         "android12_unknown_command_nonzero",
			output:       "Unknown command: stop-app\n",
			exitCode:     255,
			wantOK:       false,
			wantFallback: true,
		},
		{
			name:         "android11_unknown_command_zero_exit",
			output:       "Error: unknown command 'stop-app'",
			exitCode:     0,
			wantOK:       false,
			wantFallback: true,
		},
		{
			name:         "permission_denial_falls_back",
			output:       "java.lang.SecurityException: Permission Denial: stopAppForUser() requires MANAGE_ACTIVITY_TASKS",
			exitCode:     255,
			wantOK:       false,
			wantFallback: true,
		},
		{
			name:         "device_offline_does_not_fallback",
			output:       "adb.exe: device offline",
			exitCode:     1,
			wantOK:       false,
			wantFallback: false,
		},
		{
			name:         "device_not_found_does_not_fallback",
			output:       "adb.exe: device 'SER001' not found",
			exitCode:     1,
			wantOK:       false,
			wantFallback: false,
		},
		{
			name:         "unauthorized_does_not_fallback",
			output:       "adb.exe: device unauthorized.",
			exitCode:     1,
			wantOK:       false,
			wantFallback: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gotOK, gotFallback := EvaluateStopAppResult(tc.output, tc.exitCode)
			if gotOK != tc.wantOK || gotFallback != tc.wantFallback {
				t.Fatalf("EvaluateStopAppResult(%q, %d) = (%v, %v), want (%v, %v)",
					tc.output, tc.exitCode, gotOK, gotFallback, tc.wantOK, tc.wantFallback)
			}
		})
	}
}

func TestParseInstalledPackagesOutput(t *testing.T) {
	raw := "WARNING: linker warning\r\n" +
		"package:com.android.settings\r\n" +
		"package:com.Tencent.MM\n" +
		"package:invalid package name\n" +
		"package:\n" +
		"  package:org.example.app_1  \n"
	got := ParseInstalledPackagesOutput(raw)
	if len(got) != 3 {
		t.Fatalf("ParseInstalledPackagesOutput len = %d (%v), want 3", len(got), got)
	}
	for _, want := range []string{"com.android.settings", "com.tencent.mm", "org.example.app_1"} {
		if _, ok := got[want]; !ok {
			t.Fatalf("expected package %q in %v", want, got)
		}
	}
}
