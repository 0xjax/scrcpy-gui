package scrcpy

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/0xjax/scrcpy-gui/internal/config"
	"github.com/0xjax/scrcpy-gui/internal/paths"
)

const (
	// AppPermissionsVDName is the virtual display name used for the reusable app permissions window.
	AppPermissionsVDName = "scrcpy-app-permissions"
	// AppPermissionsAuxKey identifies the reusable auxiliary session storing the app permissions window.
	AppPermissionsAuxKey = "app-permissions"
)

// ResolvePermissionsDisplay returns a portrait virtual display spec suited for the Android permissions screen,
// keeping the user's configured portrait spec or DPI when available.
func ResolvePermissionsDisplay(d config.DefaultsConfig) string {
	disp := strings.TrimSpace(d.Display)
	if disp == "" {
		return config.DefaultDisplay
	}
	spec, ok := ParseDisplaySpec(disp)
	if !ok {
		return config.DefaultDisplay
	}
	if spec.Width > 0 && spec.Height > 0 && spec.Width < spec.Height {
		return disp
	}
	if spec.DPI > 0 {
		return fmt.Sprintf("864x1296/%d", spec.DPI)
	}
	return config.DefaultDisplay
}

// BuildAppPermissionsArgs constructs scrcpy CLI arguments for opening a reusable silent virtual display
// hosting the Android app permissions screen without launching any launcher activity upfront.
func BuildAppPermissionsArgs(d config.DefaultsConfig, serial, windowTitle string) []string {
	disp := ResolvePermissionsDisplay(d)
	parts := appendVirtualDisplayArgs(d, disp, serial, false, false, nil)
	parts = append(parts, "--no-audio", "--vd-name="+AppPermissionsVDName)

	title := strings.TrimSpace(windowTitle)
	if title == "" {
		title = "应用权限"
	}
	title = strings.ReplaceAll(title, `"`, `'`)
	parts = append(parts, "--window-title="+title)
	return parts
}

// BuildAppPermissionsWindowOptions derives post-launch window placement and DWM styling options for
// the auxiliary app permissions window.
func BuildAppPermissionsWindowOptions(d config.DefaultsConfig) WindowAdjustOptions {
	return buildWindowOptionsForDisplay(d, BuildAppUserModelID(AppPermissionsAuxKey, false), ResolvePermissionsDisplay(d), nil)
}

// ParseScrcpyNewDisplayID extracts the Android virtual display ID from scrcpy log lines such as
// `[server] INFO: New display: 832x1040/200 (id=46)`.
func ParseScrcpyNewDisplayID(line string) (int, bool) {
	idx := strings.Index(line, "New display:")
	if idx < 0 {
		return 0, false
	}
	rest := line[idx+len("New display:"):]
	idIdx := strings.Index(rest, "(id=")
	if idIdx < 0 {
		return 0, false
	}
	numRest := rest[idIdx+len("(id="):]
	endIdx := strings.IndexByte(numRest, ')')
	if endIdx <= 0 {
		return 0, false
	}
	id, err := strconv.Atoi(strings.TrimSpace(numRest[:endIdx]))
	if err != nil || id <= 0 {
		return 0, false
	}
	return id, true
}

// ParseVirtualDisplayIDByName extracts the highest positive virtual display ID matching vdName from
// `adb shell dumpsys display` output as a fallback if scrcpy's creation log line is missed.
func ParseVirtualDisplayIDByName(output, vdName string) (int, bool) {
	cleanName := strings.TrimSpace(vdName)
	if cleanName == "" || strings.TrimSpace(output) == "" {
		return 0, false
	}
	needle := "uniqueId='virtual:com.android.shell,2000," + cleanName + ","
	bestID := 0

	// Evaluate each DisplayViewport{...} token (multiple viewports often share a single mViewports line),
	// plus individual lines as a fallback.
	scan := func(chunk string) {
		if !strings.Contains(chunk, "type=VIRTUAL") || !strings.Contains(chunk, needle) {
			return
		}
		if id, ok := parseIntField(chunk, "displayId="); ok && id > bestID {
			bestID = id
		}
	}

	remaining := output
	for {
		start := strings.Index(remaining, "DisplayViewport{")
		if start < 0 {
			break
		}
		remaining = remaining[start:]
		end := strings.IndexByte(remaining, '}')
		if end < 0 {
			scan(remaining)
			break
		}
		scan(remaining[:end+1])
		remaining = remaining[end+1:]
	}

	if bestID <= 0 {
		for _, line := range strings.FieldsFunc(output, func(r rune) bool { return r == '\r' || r == '\n' }) {
			scan(line)
		}
	}
	return bestID, bestID > 0
}

func parseIntField(text, prefix string) (int, bool) {
	idx := strings.Index(text, prefix)
	if idx < 0 {
		return 0, false
	}
	rest := text[idx+len(prefix):]
	end := 0
	for end < len(rest) && (rest[end] >= '0' && rest[end] <= '9') {
		end++
	}
	if end == 0 {
		return 0, false
	}
	val, err := strconv.Atoi(rest[:end])
	if err != nil {
		return 0, false
	}
	return val, true
}

// QueryVirtualDisplayIDByName queries filtered, on-device buffered `dumpsys -t 3 display` output
// for a virtual display created under vdName without blocking DisplayManagerService on ADB I/O.
func QueryVirtualDisplayIDByName(ctx context.Context, p *paths.Paths, serial, vdName string) (int, bool) {
	if strings.TrimSpace(vdName) == "" {
		return 0, false
	}
	const shellCmd = `_out=$(dumpsys -t 3 display 2>/dev/null | grep -E 'DisplayViewport\{|type=VIRTUAL'); printf '%s\n' "$_out"`
	res, err := runADBCommand(ctx, p, 4*time.Second, adbArgs(serial, "shell", shellCmd)...)
	if err != nil || (res.ExitCode != 0 && strings.TrimSpace(res.Output) == "") {
		return 0, false
	}
	return ParseVirtualDisplayIDByName(res.Output, vdName)
}

// AppPermissionsIntentCandidate describes one implicit `am start` candidate used to open an app's permissions UI.
type AppPermissionsIntentCandidate struct {
	Args         []string
	UsedFallback bool
}

func buildAmStartActionExtraArgs(serial string, displayID int, action, extraKey, pkg string) []string {
	return adbArgs(
		serial,
		"shell", "am", "start",
		"--display", strconv.Itoa(displayID),
		"-a", action,
		"--es", extraKey, strings.TrimSpace(pkg),
		"--activity-clear-task",
	)
}

// BuildVivoAppPermissionsArgs builds the `adb shell am start` argv for opening pkg's Vivo/OriginOS
// unified app permissions screen on displayID.
func BuildVivoAppPermissionsArgs(serial string, displayID int, pkg string) []string {
	return buildAmStartActionExtraArgs(serial, displayID, "permission.intent.action.softPermissionDetail", "packagename", pkg)
}

// BuildMIUIAppPermissionsArgs builds the `adb shell am start` argv for opening pkg's MIUI/HyperOS
// app permissions editor on displayID.
func BuildMIUIAppPermissionsArgs(serial string, displayID int, pkg string) []string {
	return buildAmStartActionExtraArgs(serial, displayID, "miui.intent.action.APP_PERM_EDITOR", "extra_pkgname", pkg)
}

// BuildManageAppPermissionsArgs builds the `adb shell am start` argv for opening pkg's Android
// permission management screen on displayID.
func BuildManageAppPermissionsArgs(serial string, displayID int, pkg string) []string {
	return buildAmStartActionExtraArgs(serial, displayID, "android.intent.action.MANAGE_APP_PERMISSIONS", "android.intent.extra.PACKAGE_NAME", pkg)
}

// BuildAppDetailsSettingsArgs builds the fallback `adb shell am start` argv for opening pkg's
// standard Android app details screen on displayID.
func BuildAppDetailsSettingsArgs(serial string, displayID int, pkg string) []string {
	return adbArgs(
		serial,
		"shell", "am", "start",
		"--display", strconv.Itoa(displayID),
		"-a", "android.settings.APPLICATION_DETAILS_SETTINGS",
		"-d", "package:"+strings.TrimSpace(pkg),
		"--activity-clear-task",
	)
}

// BuildAppPermissionsIntentCandidates returns the ordered list of implicit `am start` candidates to try
// when opening pkg's permissions page on displayID, prioritizing OEM unified permission managers before
// standard AOSP app permissions and universal App Details fallback.
func BuildAppPermissionsIntentCandidates(serial string, displayID int, pkg string) []AppPermissionsIntentCandidate {
	return []AppPermissionsIntentCandidate{
		{Args: BuildVivoAppPermissionsArgs(serial, displayID, pkg), UsedFallback: false},
		{Args: BuildMIUIAppPermissionsArgs(serial, displayID, pkg), UsedFallback: false},
		{Args: BuildManageAppPermissionsArgs(serial, displayID, pkg), UsedFallback: false},
		{Args: BuildAppDetailsSettingsArgs(serial, displayID, pkg), UsedFallback: true},
	}
}

// IsAmStartError reports whether `am start` exited non-zero or emitted an error line, while treating
// normal top-activity re-delivery warnings as success.
func IsAmStartError(exitCode int, output string) bool {
	if exitCode != 0 {
		return true
	}
	lower := strings.ToLower(output)
	for _, marker := range []string{
		"error:",
		"error type",
		"securityexception",
		"permission denial",
		"unable to resolve",
		"exception occurred",
		"unknown option",
	} {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}

func isTransientDisplayNotReadyError(output string) bool {
	lower := strings.ToLower(output)
	return strings.Contains(lower, "display") &&
		(strings.Contains(lower, "not found") ||
			strings.Contains(lower, "invalid") ||
			strings.Contains(lower, "does not exist"))
}

// OpenAppPermissionsOnDisplay launches pkg's Android permissions screen on displayID by trying implicit
// OEM and AOSP permission Intents in priority order, retrying once on transient display-not-ready errors,
// and falling back to App Details if needed.
func OpenAppPermissionsOnDisplay(ctx context.Context, p *paths.Paths, serial string, displayID int, pkg string) (usedFallback bool, err error) {
	cleanPkg := strings.TrimSpace(pkg)
	if !IsValidPackageName(cleanPkg) || displayID <= 0 {
		return false, errors.New("无效的应用包名或虚拟屏编号。")
	}

	retriedDisplay := false
	for _, cand := range BuildAppPermissionsIntentCandidates(serial, displayID, cleanPkg) {
		if ctxErr := ctx.Err(); ctxErr != nil {
			if errors.Is(ctxErr, context.Canceled) {
				return false, errors.New("打开应用权限已取消。")
			}
			return false, errors.New("未能打开应用权限页面，请确认手机已连接。")
		}
		res, cmdErr := runADBCommand(ctx, p, 5*time.Second, cand.Args...)
		if cmdErr == nil && !res.TimedOut && IsAmStartError(res.ExitCode, res.Output) && isTransientDisplayNotReadyError(res.Output) && !retriedDisplay {
			retriedDisplay = true
			timer := time.NewTimer(250 * time.Millisecond)
			select {
			case <-ctx.Done():
				timer.Stop()
				if errors.Is(ctx.Err(), context.Canceled) {
					return false, errors.New("打开应用权限已取消。")
				}
				return false, errors.New("未能打开应用权限页面，请确认手机已连接。")
			case <-timer.C:
			}
			res, cmdErr = runADBCommand(ctx, p, 5*time.Second, cand.Args...)
		}
		if cmdErr == nil && !res.TimedOut && !IsAmStartError(res.ExitCode, res.Output) {
			return cand.UsedFallback, nil
		}
	}
	return false, errors.New("未能打开应用权限页面，请确认手机已连接。")
}
