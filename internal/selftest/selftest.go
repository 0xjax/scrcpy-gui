package selftest

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/0xjax/scrcpy-gui/internal/config"
	"github.com/0xjax/scrcpy-gui/internal/paths"
	"github.com/0xjax/scrcpy-gui/internal/runtime"
	"github.com/0xjax/scrcpy-gui/internal/scrcpy"
)

// Run executes CLI verification (--self-test) and returns process exit code 0 on pass or 1 on failure.
func Run() int {
	failures := 0
	offline := slices.Contains(os.Args[1:], "--offline")
	p := paths.Resolve()

	active := runtime.ActiveVersion(p)
	scrcpyDir := runtime.ScrcpyDir(p)
	scrcpyExe := runtime.ScrcpyExe(p)
	adbExe := runtime.AdbExe(p)
	installed := runtime.ListInstalledVersions(p)
	dexLen := scrcpy.EmbeddedIconDexLen()

	_, scrcpyErr := os.Stat(scrcpyExe)
	_, adbErr := os.Stat(adbExe)

	fmt.Println("RootDir:", p.RootDir())
	fmt.Println("DataDir:", p.DataDir())
	fmt.Println("RuntimeDir:", p.RuntimeDir())
	fmt.Println("ActiveVersion:", active)
	fmt.Println("ScrcpyDir:", scrcpyDir)
	fmt.Println("scrcpy.exe exists:", scrcpyErr == nil)
	fmt.Println("adb.exe exists:", adbErr == nil)
	fmt.Println("Installed versions:", strings.Join(installed, ", "))
	fmt.Printf("Embedded icon-helper.dex bytes: %d\n", dexLen)

	if active == "" || !slices.Contains(installed, active) || scrcpyErr != nil || adbErr != nil || dexLen == 0 {
		failures++
	}

	if offline {
		fmt.Println("Upstream win64 releases check skipped (--offline)")
	} else {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		upstream, relErr := runtime.FetchUpstreamReleases(ctx)
		latestTag := "none"
		if len(upstream) > 0 {
			latestTag = upstream[0].TagName
		}
		errText := "none"
		if relErr != nil {
			errText = relErr.Error()
		}
		fmt.Printf("Upstream win64 releases fetched: %d, latest=%s, err=%s\n", len(upstream), latestTag, errText)

		if relErr != nil || len(upstream) == 0 || upstream[0].DownloadUrl == "" || upstream[0].Sha256Url == "" {
			failures++
		}
	}

	cfg, cfgErr := config.Load(p)
	if cfgErr != nil {
		fmt.Println("Config load error:", cfgErr)
		failures++
	}
	fmt.Println("Loaded apps count:", len(cfg.Apps))
	fmt.Printf("Defaults: closeToTray=%v, afterLaunch=%s, theme=%s, titleBarTheme=%s\n",
		cfg.Defaults.CloseToTray, cfg.Defaults.AfterLaunch, cfg.Defaults.Theme, cfg.Defaults.TitleBarTheme)

	validAction := cfg.Defaults.AfterLaunch == "keep" || cfg.Defaults.AfterLaunch == "minimize" || cfg.Defaults.AfterLaunch == "tray" || cfg.Defaults.AfterLaunch == "exit"
	validTheme := cfg.Defaults.Theme == "system" || cfg.Defaults.Theme == "light" || cfg.Defaults.Theme == "dark"
	validTitleBarTheme := cfg.Defaults.TitleBarTheme == "auto" || cfg.Defaults.TitleBarTheme == "dark" || cfg.Defaults.TitleBarTheme == "light" || cfg.Defaults.TitleBarTheme == "follow" || cfg.Defaults.TitleBarTheme == "system"
	if cfg.Apps == nil || !validAction || !validTheme || !validTitleBarTheme {
		failures++
	}

	safeW, safeH, dpiScale, gotBounds := scrcpy.TryGetSafeFlexBounds()
	sampleDefaults := config.DefaultDefaults()
	normalArgs := strings.Join(scrcpy.BuildAppArgs(sampleDefaults, config.AppEntry{Name: "Test", Package: "com.example.test"}, false), " ")
	fsArgs := strings.Join(scrcpy.BuildAppArgs(sampleDefaults, config.AppEntry{Name: "Test", Package: "com.example.test", ExtraArgs: "--fullscreen"}, false), " ")
	portraitArgs := strings.Join(scrcpy.BuildAppArgs(sampleDefaults, config.AppEntry{Name: "Test", Package: "com.example.test", Display: "600x1000/160"}, false), " ")
	fmt.Printf("Safe flex bounds: ok=%v, max=%dx%d, scale=%.2f\n", gotBounds, safeW, safeH, dpiScale)
	fmt.Println("Flex args (normal):", normalArgs)
	fmt.Println("Flex args (fullscreen):", fsArgs)
	fmt.Println("Flex args (portrait):", portraitArgs)

	wantPortrait := "--new-display=" + scrcpy.ClampDisplayForFlex("600x1000/160")
	if !gotBounds ||
		!strings.Contains(normalArgs, "--keep-active") ||
		!strings.Contains(normalArgs, "--keyboard=uhid") ||
		!strings.Contains(normalArgs, "--display-ime-policy=local") ||
		!strings.Contains(normalArgs, "--mouse-bind="+scrcpy.VirtualDisplayMouseBind) ||
		!strings.Contains(fsArgs, "--new-display="+config.DefaultDisplay) ||
		!strings.Contains(portraitArgs, wantPortrait) {
		failures++
	}

	screenOffDefaults := sampleDefaults
	screenOffDefaults.TurnScreenOff = true
	screenOffArgs := scrcpy.BuildAppArgsWithOptions(screenOffDefaults, config.AppEntry{Name: "Test", Package: "com.example.test"}, scrcpy.LaunchOptions{
		Serial: "DEMO0001",
	})
	screenOffStr := strings.Join(screenOffArgs, " ")
	fmt.Println("ScreenOff args:", screenOffStr)
	if !strings.Contains(screenOffStr, "-s DEMO0001") ||
		!strings.Contains(screenOffStr, "--turn-screen-off") {
		failures++
	}
	screenOffVerRes := scrcpy.RunCommandCapture(context.Background(), scrcpyExe, append(screenOffArgs, "--version"), scrcpyDir, 5*time.Second)
	if screenOffVerRes.ExitCode != 0 {
		fmt.Printf("ScreenOff flags version probe failed: exit=%d out=%s\n", screenOffVerRes.ExitCode, strings.TrimSpace(screenOffVerRes.Output))
		failures++
	}

	uhidDefaults := sampleDefaults
	uhidDefaults.KeyboardMode = "uhid"
	uhidDefaults.DisplayIMEPolicy = "local"
	uhidAppArgs := scrcpy.BuildAppArgsWithOptions(uhidDefaults, config.AppEntry{Name: "Test", Package: "com.example.test"}, scrcpy.LaunchOptions{
		Serial: "DEMO0001",
	})
	uhidMirrorArgs := scrcpy.BuildMirrorArgsWithOptions(uhidDefaults, scrcpy.LaunchOptions{
		Serial: "DEMO0001",
	})
	uhidAppVerRes := scrcpy.RunCommandCapture(context.Background(), scrcpyExe, append(uhidAppArgs, "--version"), scrcpyDir, 5*time.Second)
	uhidMirrorVerRes := scrcpy.RunCommandCapture(context.Background(), scrcpyExe, append(uhidMirrorArgs, "--version"), scrcpyDir, 5*time.Second)
	if uhidAppVerRes.ExitCode != 0 || uhidMirrorVerRes.ExitCode != 0 {
		fmt.Printf("UHID/IME flags version probe failed: appExit=%d mirrorExit=%d\n", uhidAppVerRes.ExitCode, uhidMirrorVerRes.ExitCode)
		failures++
	}

	testApps := cfg.Apps
	if len(testApps) == 0 {
		testApps = []config.AppEntry{{Name: "Settings", Package: "com.android.settings"}}
	}
	expectedVer := strings.TrimPrefix(strings.ToLower(active), "v")
	for _, app := range testApps {
		args := append(scrcpy.BuildAppArgs(cfg.Defaults, app, false), "--version")
		res := scrcpy.RunCommandCapture(context.Background(), scrcpyExe, args, scrcpyDir, 5*time.Second)
		outLower := strings.ToLower(res.Output)
		ok := res.ExitCode == 0 && strings.Contains(outLower, "scrcpy ")
		if expectedVer != "" && expectedVer[0] >= '0' && expectedVer[0] <= '9' {
			ok = ok && strings.Contains(outLower, expectedVer)
		}
		fmt.Printf("  App [%s] (%s) -> exit=%d, ok=%v\n", app.Name, app.Package, res.ExitCode, ok)
		if !ok {
			failures++
		}
	}

	dev := scrcpy.QueryDeviceStatus(context.Background(), p)
	fmt.Printf("ADB device status: %s (%s)\n", dev.State, dev.Text)
	if dev.State == scrcpy.StateConnected {
		pkgs := make([]string, 0, len(cfg.Apps))
		for _, a := range cfg.Apps {
			pkgs = append(pkgs, a.Package)
		}
		fetched, iconErr := scrcpy.FetchAppIconsForDevice(context.Background(), p, dev.SelectedSerial, pkgs)
		iconErrText := "none"
		if iconErr != nil {
			iconErrText = iconErr.Error()
		}
		fmt.Printf("Icon extraction count: %d/%d, err=%s\n", fetched, len(pkgs), iconErrText)
		for _, a := range cfg.Apps {
			iconPath := scrcpy.ResolveIconPath(p, a)
			var size int64
			if iconPath != "" {
				if info, statErr := os.Stat(iconPath); statErr == nil {
					size = info.Size()
				}
			}
			iconOk := iconPath != "" && size > 0
			base := "none"
			if iconPath != "" {
				base = filepath.Base(iconPath)
			}
			fmt.Printf("  Icon [%s] (%s) -> %s (%d bytes, ok=%v)\n", a.Name, a.Package, base, size, iconOk)
			if !iconOk {
				failures++
			}
		}
	}

	fmt.Println("Self-test failures:", failures)
	if failures == 0 {
		return 0
	}
	return 1
}
