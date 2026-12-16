package scrcpy

import (
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/0xjax/scrcpy-gui/internal/config"
)

func TestResolvePermissionsDisplay(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want string
	}{
		{name: "empty", raw: "", want: config.DefaultDisplay},
		{name: "invalid", raw: "bad-spec", want: config.DefaultDisplay},
		{name: "portrait preserved", raw: "832x1040/200", want: "832x1040/200"},
		{name: "landscape normalized preserving dpi", raw: "1920x1080/240", want: "864x1296/240"},
		{name: "landscape without dpi uses default", raw: "1920x1080", want: config.DefaultDisplay},
		{name: "square normalized preserving dpi", raw: "1000x1000/200", want: "864x1296/200"},
		{name: "dpi only normalized", raw: "/260", want: "864x1296/260"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d := config.DefaultDefaults()
			d.Display = tc.raw
			if got := ResolvePermissionsDisplay(d); got != tc.want {
				t.Fatalf("ResolvePermissionsDisplay(%q) = %q, want %q", tc.raw, got, tc.want)
			}
		})
	}
}

func TestBuildAppPermissionsArgsAndWindowOptions(t *testing.T) {
	d := config.DefaultDefaults()
	d.Display = "1920x1080/240"
	d.FlexDisplay = true
	d.TurnScreenOff = true

	args := BuildAppPermissionsArgs(d, "SER123", `应用"权限`)
	wantIdx := slices.Index(args, "-s")
	if wantIdx < 0 || wantIdx+1 >= len(args) || args[wantIdx+1] != "SER123" {
		t.Fatalf("expected -s SER123 in args, got %v", args)
	}
	hasNewDisplay := false
	for _, tok := range args {
		if strings.HasPrefix(tok, "--new-display=") {
			hasNewDisplay = true
			spec, ok := ParseDisplaySpec(strings.TrimPrefix(tok, "--new-display="))
			if !ok || spec.Width <= 0 || spec.Height <= 0 || spec.Width >= spec.Height || spec.DPI != 240 {
				t.Fatalf("expected portrait 240dpi new-display, got %q", tok)
			}
		}
		if strings.HasPrefix(tok, "--start-app") {
			t.Fatalf("permissions args must not emit --start-app, got %v", args)
		}
	}
	if !hasNewDisplay {
		t.Fatalf("expected --new-display=... in args, got %v", args)
	}
	for _, required := range []string{
		"-x",
		"--no-audio",
		"--turn-screen-off",
		"--no-vd-system-decorations",
		"--keyboard=uhid",
		"--display-ime-policy=local",
		"--vd-name=" + AppPermissionsVDName,
		"--window-title=应用'权限",
	} {
		if !slices.Contains(args, required) {
			t.Fatalf("expected %q in permissions args, got %v", required, args)
		}
	}

	dNoFlex := d
	dNoFlex.FlexDisplay = false
	dNoFlex.TitleBarTheme = "dark"
	dNoFlex.Theme = "dark"
	noFlexArgs := BuildAppPermissionsArgs(dNoFlex, "", "")
	if slices.Contains(noFlexArgs, "-x") {
		t.Fatalf("did not expect -x when FlexDisplay=false, got %v", noFlexArgs)
	}
	if !slices.Contains(noFlexArgs, "--window-title=应用权限") {
		t.Fatalf("expected default title 应用权限, got %v", noFlexArgs)
	}

	opts := BuildAppPermissionsWindowOptions(dNoFlex)
	if opts.TargetWidth <= 0 || opts.TargetHeight <= 0 || opts.TargetWidth >= opts.TargetHeight {
		t.Fatalf("expected portrait TargetWidth < TargetHeight, got %+v", opts)
	}
	if opts.TitleBarTheme != "dark" || opts.LauncherTheme != "dark" {
		t.Fatalf("unexpected theme fields in WindowAdjustOptions: %+v", opts)
	}
	if opts.AppUserModelID != BuildAppUserModelID(AppPermissionsAuxKey, false) {
		t.Fatalf("AppUserModelID = %q, want %q", opts.AppUserModelID, BuildAppUserModelID(AppPermissionsAuxKey, false))
	}
}

func TestParseScrcpyNewDisplayIDAndOutputMonitor(t *testing.T) {
	cases := []struct {
		line   string
		wantID int
		wantOK bool
	}{
		{line: "[server] INFO: New display: 832x1040/200 (id=46)", wantID: 46, wantOK: true},
		{line: "INFO: New display: 1080x1920/200 (id=7) ", wantID: 7, wantOK: true},
		{line: "[server] INFO: New display: 832x1040/200 (id=0)", wantID: 0, wantOK: false},
		{line: "[server] INFO: New display: 832x1040/200 (id=-1)", wantID: 0, wantOK: false},
		{line: "[server] INFO: Texture: 832x1040", wantID: 0, wantOK: false},
		{line: "New display: unknown", wantID: 0, wantOK: false},
	}
	for _, tc := range cases {
		id, ok := ParseScrcpyNewDisplayID(tc.line)
		if id != tc.wantID || ok != tc.wantOK {
			t.Fatalf("ParseScrcpyNewDisplayID(%q) = (%d, %v), want (%d, %v)", tc.line, id, ok, tc.wantID, tc.wantOK)
		}
	}

	// Verify scrcpyOutputMonitor fires onDisplayCreated at most once and emits texture sizes cleanly.
	gotIDs := make(chan int, 2)
	texCh := make(chan TextureSize, 4)
	mon := &scrcpyOutputMonitor{
		tail:  &rollingTailBuffer{max: 1024},
		texCh: texCh,
		onDisplayCreated: func(id int) {
			gotIDs <- id
		},
	}
	_, _ = mon.Write([]byte("[server] INFO: New display: 832x1040/200 (id=46)\n[server] INFO: New display: 832x1040/200 (id=47)\nINFO: Texture: 832x1040\n"))
	select {
	case id := <-gotIDs:
		if id != 46 {
			t.Fatalf("got display ID %d, want 46", id)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for OnDisplayCreated callback")
	}
	select {
	case extra := <-gotIDs:
		t.Fatalf("expected single OnDisplayCreated callback, got extra %d", extra)
	case <-time.After(40 * time.Millisecond):
	}
	select {
	case ts := <-texCh:
		if ts.Width != 832 || ts.Height != 1040 {
			t.Fatalf("unexpected TextureSize %+v", ts)
		}
	case <-time.After(time.Second):
		t.Fatal("expected TextureSize still emitted when onDisplayCreated is set")
	}
}

func TestParseVirtualDisplayIDByName(t *testing.T) {
	dumpsysSample := `
  mViewports=[DisplayViewport{type=INTERNAL, valid=true, isActive=false, displayId=0, uniqueId='local:4627039422300187648'}, DisplayViewport{type=VIRTUAL, valid=true, isActive=true, displayId=44, uniqueId='virtual:com.android.shell,2000,com.phoenix.read,42'}, DisplayViewport{type=VIRTUAL, valid=true, isActive=true, displayId=45, uniqueId='virtual:com.android.shell,2000,scrcpy-app-permissions,41'}, DisplayViewport{type=VIRTUAL, valid=true, isActive=true, displayId=49, uniqueId='virtual:com.android.shell,2000,scrcpy-app-permissions,43'}]
`
	if id, ok := ParseVirtualDisplayIDByName(dumpsysSample, AppPermissionsVDName); !ok || id != 49 {
		t.Fatalf("ParseVirtualDisplayIDByName() = (%d, %v), want (49, true)", id, ok)
	}
	if id, ok := ParseVirtualDisplayIDByName(dumpsysSample, "com.phoenix.read"); !ok || id != 44 {
		t.Fatalf("ParseVirtualDisplayIDByName(com.phoenix.read) = (%d, %v), want (44, true)", id, ok)
	}
	if id, ok := ParseVirtualDisplayIDByName(dumpsysSample, "scrcpy-app"); ok || id != 0 {
		t.Fatalf("expected prefix collision not to match, got (%d, %v)", id, ok)
	}
}

func TestBuildAmStartArgsAndIsAmStartError(t *testing.T) {
	vivoArgs := BuildVivoAppPermissionsArgs("SER123", 46, "com.phoenix.read")
	wantVivo := []string{
		"-s", "SER123",
		"shell", "am", "start",
		"--display", "46",
		"-a", "permission.intent.action.softPermissionDetail",
		"--es", "packagename", "com.phoenix.read",
		"--activity-clear-task",
	}
	if !reflect.DeepEqual(vivoArgs, wantVivo) {
		t.Fatalf("BuildVivoAppPermissionsArgs() = %v, want %v", vivoArgs, wantVivo)
	}

	miuiArgs := BuildMIUIAppPermissionsArgs("SER123", 46, "com.phoenix.read")
	wantMIUI := []string{
		"-s", "SER123",
		"shell", "am", "start",
		"--display", "46",
		"-a", "miui.intent.action.APP_PERM_EDITOR",
		"--es", "extra_pkgname", "com.phoenix.read",
		"--activity-clear-task",
	}
	if !reflect.DeepEqual(miuiArgs, wantMIUI) {
		t.Fatalf("BuildMIUIAppPermissionsArgs() = %v, want %v", miuiArgs, wantMIUI)
	}

	permArgs := BuildManageAppPermissionsArgs("SER123", 46, "com.phoenix.read")
	wantPerm := []string{
		"-s", "SER123",
		"shell", "am", "start",
		"--display", "46",
		"-a", "android.intent.action.MANAGE_APP_PERMISSIONS",
		"--es", "android.intent.extra.PACKAGE_NAME", "com.phoenix.read",
		"--activity-clear-task",
	}
	if !reflect.DeepEqual(permArgs, wantPerm) {
		t.Fatalf("BuildManageAppPermissionsArgs() = %v, want %v", permArgs, wantPerm)
	}

	detailsArgs := BuildAppDetailsSettingsArgs("", 46, "com.phoenix.read")
	wantDetails := []string{
		"shell", "am", "start",
		"--display", "46",
		"-a", "android.settings.APPLICATION_DETAILS_SETTINGS",
		"-d", "package:com.phoenix.read",
		"--activity-clear-task",
	}
	if !reflect.DeepEqual(detailsArgs, wantDetails) {
		t.Fatalf("BuildAppDetailsSettingsArgs() = %v, want %v", detailsArgs, wantDetails)
	}

	candidates := BuildAppPermissionsIntentCandidates("SER123", 46, "com.phoenix.read")
	wantCandidates := []AppPermissionsIntentCandidate{
		{Args: wantVivo, UsedFallback: false},
		{Args: wantMIUI, UsedFallback: false},
		{Args: wantPerm, UsedFallback: false},
		{Args: BuildAppDetailsSettingsArgs("SER123", 46, "com.phoenix.read"), UsedFallback: true},
	}
	if !reflect.DeepEqual(candidates, wantCandidates) {
		t.Fatalf("BuildAppPermissionsIntentCandidates() = %+v, want %+v", candidates, wantCandidates)
	}

	successOutputs := []string{
		"Starting: Intent { act=android.intent.action.MANAGE_APP_PERMISSIONS (has extras) }",
		"Starting: Intent { act=android.settings.APPLICATION_DETAILS_SETTINGS dat=package:com.phoenix.read }\nWarning: Activity not started, intent has been delivered to currently running top-most instance.",
	}
	for _, out := range successOutputs {
		if IsAmStartError(0, out) {
			t.Fatalf("expected IsAmStartError(0, %q) = false", out)
		}
	}

	errCases := []struct {
		code int
		out  string
	}{
		{code: 1, out: "Starting: Intent {}"},
		{code: 0, out: "Error: Activity not started, unable to resolve Intent { act=android.intent.action.MANAGE_APP_PERMISSIONS }"},
		{code: 0, out: "Error type 3\nError: Activity class does not exist."},
		{code: 0, out: "java.lang.SecurityException: Permission Denial: starting Intent"},
		{code: 0, out: "Exception occurred while executing 'start':"},
		{code: 0, out: "Error: Unknown option: --display"},
	}
	for _, tc := range errCases {
		if !IsAmStartError(tc.code, tc.out) {
			t.Fatalf("expected IsAmStartError(%d, %q) = true", tc.code, tc.out)
		}
	}
}
