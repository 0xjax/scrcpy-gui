package scrcpy

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/0xjax/scrcpy-gui/internal/config"
	"github.com/0xjax/scrcpy-gui/internal/paths"
	"github.com/0xjax/scrcpy-gui/internal/runtime"
)

const maxLogChars = 6000

// VirtualDisplayMouseBind configures secondary mouse button bindings for virtual display sessions:
// right-click -> BACK, middle-click -> ignored, 4th/Back -> BACK, 5th/Forward -> forwarded to app,
// while Shift+click forwards all four buttons directly. This prevents scrcpy's default SDK bindings
// ('bhsn:++++') from leaking APP_SWITCH (4th) and notification shade (5th) onto the phone's main screen.
const VirtualDisplayMouseBind = "b-b+:++++"

// DeviceConnectionState represents the current ADB connection status.
type DeviceConnectionState string

const (
	StateDisconnected DeviceConnectionState = "disconnected"
	StateUnauthorized DeviceConnectionState = "unauthorized"
	StateConnected    DeviceConnectionState = "connected"
)

// DeviceStatus summarizes the detected phone connection for the header status pill.
type DeviceStatus struct {
	State          DeviceConnectionState `json:"state"`
	Text           string                `json:"text"`
	Devices        []ConnectedDevice     `json:"devices,omitempty"`
	SelectedSerial string                `json:"selectedSerial,omitempty"`
	MDNSServices   []MDNSService         `json:"mdnsServices,omitempty"`
	AutoConnected  bool                  `json:"autoConnected,omitempty"`
}

// LaunchOptions overrides per-launch scrcpy flags without mutating saved defaults.
type LaunchOptions struct {
	ForceNoAudio       bool
	ForceTurnScreenOff bool
	ForceColdStart     bool
	DisableFlexDisplay bool
	Serial             string
	WindowTitle        string
}

// DeviceAppItem describes an installed application discovered via `scrcpy --list-apps`.
type DeviceAppItem struct {
	Name     string `json:"name"`
	Package  string `json:"package"`
	IsSystem bool   `json:"isSystem"`
}

// CommandResult captures stdout+stderr, exit code, and timeout state from a subprocess.
type CommandResult struct {
	ExitCode int
	Output   string
	TimedOut bool
}

// ClampDisplayForFlex shrinks display width/height proportionally inside safe work area bounds while aligning to 8px.
func ClampDisplayForFlex(dispSpec string) string {
	maxW, maxH, _, ok := TryGetSafeFlexBounds()
	if !ok {
		return dispSpec
	}
	return ClampDisplayToBounds(dispSpec, maxW, maxH)
}

// SplitArgs splits an extra-args CLI string into tokens respecting single/double quotes and backslashes.
func SplitArgs(raw string) []string {
	var args []string
	var cur strings.Builder
	inSingle := false
	inDouble := false
	hasToken := false

	runes := []rune(raw)
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		switch {
		case r == '\\' && !inSingle && i+1 < len(runes) && (runes[i+1] == '"' || runes[i+1] == '\\'):
			i++
			cur.WriteRune(runes[i])
			hasToken = true
		case r == '\'' && !inDouble:
			inSingle = !inSingle
			hasToken = true
		case r == '"' && !inSingle:
			inDouble = !inDouble
			hasToken = true
		case unicode.IsSpace(r) && !inSingle && !inDouble:
			if hasToken {
				args = append(args, cur.String())
				cur.Reset()
				hasToken = false
			}
		default:
			cur.WriteRune(r)
			hasToken = true
		}
	}
	if hasToken {
		args = append(args, cur.String())
	}
	return args
}

func hasArgFlag(tokens []string, names ...string) bool {
	for _, tok := range tokens {
		for _, name := range names {
			if tok == name || (strings.HasPrefix(name, "--") && strings.HasPrefix(tok, name+"=")) {
				return true
			}
		}
	}
	return false
}

// HasFullscreenFlag checks whether extraArgs requests fullscreen (`-f` or `--fullscreen`).
func HasFullscreenFlag(extraArgs string) bool {
	return hasArgFlag(SplitArgs(extraArgs), "-f", "--fullscreen")
}

// BuildAppArgs constructs argv for launching an app on a scrcpy virtual display.
func BuildAppArgs(d config.DefaultsConfig, app config.AppEntry, forceNoAudio bool) []string {
	return BuildAppArgsWithOptions(d, app, LaunchOptions{ForceNoAudio: forceNoAudio})
}

func appendVirtualDisplayArgs(d config.DefaultsConfig, disp, serial string, forceTurnScreenOff, disableFlexDisplay bool, extra []string) []string {
	var parts []string
	if cleanSerial := strings.TrimSpace(serial); cleanSerial != "" && !hasArgFlag(extra, "-s", "--serial") {
		parts = append(parts, "-s", cleanSerial)
	}
	if disp != "" {
		if d.FlexDisplay && !hasArgFlag(extra, "-f", "--fullscreen") {
			disp = ClampDisplayForFlex(disp)
		}
		parts = append(parts, "--new-display="+disp)
	} else {
		parts = append(parts, "--new-display")
	}
	if d.FlexDisplay && !disableFlexDisplay {
		parts = append(parts, "-x")
	}
	if bitrate := strings.TrimSpace(d.Bitrate); bitrate != "" {
		parts = append(parts, "-b"+bitrate)
	}
	if d.StayAwake {
		parts = append(parts, "--stay-awake")
	}
	if d.KeepActive && !hasArgFlag(extra, "--keep-active") {
		parts = append(parts, "--keep-active")
	}
	if (d.TurnScreenOff || forceTurnScreenOff) && !hasArgFlag(extra, "-S", "--turn-screen-off") {
		parts = append(parts, "--turn-screen-off")
	}
	if d.NoSystemDecorations {
		parts = append(parts, "--no-vd-system-decorations")
	}
	if strings.EqualFold(strings.TrimSpace(d.KeyboardMode), "uhid") && !hasArgFlag(extra, "-K", "--keyboard") {
		parts = append(parts, "--keyboard=uhid")
	}
	if ime := strings.ToLower(strings.TrimSpace(d.DisplayIMEPolicy)); (ime == "local" || ime == "fallback" || ime == "hide") && !hasArgFlag(extra, "--display-ime-policy") {
		parts = append(parts, "--display-ime-policy="+ime)
	}
	if !hasArgFlag(extra, "--mouse-bind", "-M", "--mouse") {
		parts = append(parts, "--mouse-bind="+VirtualDisplayMouseBind)
	}
	return parts
}

// ShouldColdStart reports whether launching app should stop its existing process
// first (via `am stop-app`, avoiding upstream `scrcpy --start-app=+pkg` which calls
// `forceStopPackage` and triggers Android 15+ FLAG_STOPPED widget disabling).
func ShouldColdStart(d config.DefaultsConfig, app config.AppEntry, opts LaunchOptions) bool {
	return opts.ForceColdStart || config.ResolveStopOnClose(d, app)
}

// BuildAppArgsWithOptions constructs argv for launching an app with optional serial and screen-off overrides.
func BuildAppArgsWithOptions(d config.DefaultsConfig, app config.AppEntry, opts LaunchOptions) []string {
	extra := SplitArgs(app.ExtraArgs)
	disp := strings.TrimSpace(app.Display)
	if disp == "" {
		disp = strings.TrimSpace(d.Display)
	}
	parts := appendVirtualDisplayArgs(d, disp, opts.Serial, opts.ForceTurnScreenOff, opts.DisableFlexDisplay, extra)

	pkg := strings.TrimSpace(app.Package)
	// Never auto-inject upstream `+pkg` here: `scrcpy --start-app=+pkg` invokes
	// `ActivityManager.forceStopPackage`, which sets Android 15+ FLAG_STOPPED and
	// disables/shrinks home-screen widgets. Cold starts are handled before launch
	// via `ForceStopApp` (`am stop-app` with Android <=12 fallback).
	parts = append(parts, "--start-app="+pkg)
	parts = append(parts, "--vd-name="+SanitizeAsciiName(pkg))

	if app.NoAudio || opts.ForceNoAudio {
		parts = append(parts, "--no-audio")
	}

	title := strings.TrimSpace(opts.WindowTitle)
	if title == "" {
		title = strings.TrimSpace(app.Name)
	}
	if title == "" {
		title = pkg
	}
	title = strings.ReplaceAll(title, `"`, `'`)
	parts = append(parts, "--window-title="+title)

	if len(extra) > 0 {
		parts = append(parts, extra...)
	}
	return parts
}

// BuildMirrorArgs constructs argv for mirroring the phone's main screen.
func BuildMirrorArgs(d config.DefaultsConfig) []string {
	return BuildMirrorArgsWithOptions(d, LaunchOptions{})
}

// BuildMirrorArgsWithOptions constructs argv for mirroring the main screen with optional serial and screen-off overrides.
func BuildMirrorArgsWithOptions(d config.DefaultsConfig, opts LaunchOptions) []string {
	var parts []string
	if serial := strings.TrimSpace(opts.Serial); serial != "" {
		parts = append(parts, "-s", serial)
	}
	if bitrate := strings.TrimSpace(d.Bitrate); bitrate != "" {
		parts = append(parts, "-b"+bitrate)
	}
	if d.StayAwake {
		parts = append(parts, "--stay-awake")
	}
	if d.KeepActive {
		parts = append(parts, "--keep-active")
	}
	if d.TurnScreenOff || opts.ForceTurnScreenOff {
		parts = append(parts, "--turn-screen-off")
	}
	if strings.EqualFold(strings.TrimSpace(d.KeyboardMode), "uhid") {
		parts = append(parts, "--keyboard=uhid")
	}
	if opts.ForceNoAudio {
		parts = append(parts, "--no-audio")
	}
	title := strings.TrimSpace(opts.WindowTitle)
	if title == "" {
		title = "手机主屏"
	}
	title = strings.ReplaceAll(title, `"`, `'`)
	parts = append(parts, "--window-title="+title)
	return parts
}

// BuildAudioRelayArgs builds argv for a headless audio-only scrcpy session when secondary windows outlive the primary audio owner.
func BuildAudioRelayArgs(serial string) []string {
	var parts []string
	if s := strings.TrimSpace(serial); s != "" {
		parts = append(parts, "-s", s)
	}
	parts = append(parts, "--no-video", "--no-control", "--no-window")
	return parts
}

// SanitizeAsciiName keeps only [A-Za-z0-9._-] for virtual display naming.
func SanitizeAsciiName(raw string) string {
	if raw == "" {
		return "scrcpy"
	}
	var sb strings.Builder
	sb.Grow(len(raw))
	for i := 0; i < len(raw); i++ {
		c := raw[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '.' || c == '_' || c == '-' {
			sb.WriteByte(c)
		}
	}
	if sb.Len() == 0 {
		return "scrcpy"
	}
	return sb.String()
}

// IsPortraitDisplay reports whether a display spec `WxH[/DPI]` has width < height.
func IsPortraitDisplay(disp string) bool {
	spec, ok := ParseDisplaySpec(disp)
	return ok && spec.Width > 0 && spec.Height > 0 && spec.Width < spec.Height
}

type rollingTailBuffer struct {
	mu  sync.Mutex
	buf []byte
	max int
}

func (r *rollingTailBuffer) Write(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.buf = append(r.buf, p...)
	if len(r.buf) > r.max {
		r.buf = append([]byte(nil), r.buf[len(r.buf)-r.max:]...)
	}
	return len(p), nil
}

func (r *rollingTailBuffer) String() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return strings.TrimSpace(string(r.buf))
}

// ProcessCallbacks receives lifecycle events for a launched scrcpy process.
type ProcessCallbacks struct {
	OnDisplayCreated   func(displayID int)
	OnWindowReady      func(hwnd uintptr)
	OnTitleBarStyle    func(hwnd uintptr, style TitleBarStyle)
	OnPortraitConflict func()
	OnExit             func(exitCode int, logTail string)
	OnError            func(errMsg string)
}

// ManagedProcess represents a running scrcpy child process.
type ManagedProcess struct {
	PID  int
	Kill func() error
}

type scrcpyOutputMonitor struct {
	tail               *rollingTailBuffer
	texCh              chan TextureSize
	onDisplayCreated   func(int)
	displayCreatedOnce sync.Once
	mu                 sync.Mutex
	lineBuf            strings.Builder
}

func (m *scrcpyOutputMonitor) Write(p []byte) (int, error) {
	_, _ = m.tail.Write(p)
	if m.texCh == nil && m.onDisplayCreated == nil {
		return len(p), nil
	}
	var detectedDisplayID int
	m.mu.Lock()
	for _, b := range p {
		if b == '\n' || b == '\r' {
			if m.lineBuf.Len() > 0 {
				line := m.lineBuf.String()
				m.lineBuf.Reset()
				if m.onDisplayCreated != nil && detectedDisplayID <= 0 {
					if dispID, ok := ParseScrcpyNewDisplayID(line); ok {
						detectedDisplayID = dispID
					}
				}
				if m.texCh != nil {
					if w, h, ok := ParseScrcpyTextureSize(line); ok {
						ts := TextureSize{Width: w, Height: h}
						select {
						case m.texCh <- ts:
						default:
							select {
							case <-m.texCh:
							default:
							}
							select {
							case m.texCh <- ts:
							default:
							}
						}
					}
				}
			}
		} else if m.lineBuf.Len() < 512 {
			m.lineBuf.WriteByte(b)
		}
	}
	m.mu.Unlock()
	if detectedDisplayID > 0 && m.onDisplayCreated != nil {
		cb := m.onDisplayCreated
		id := detectedDisplayID
		m.displayCreatedOnce.Do(func() {
			go cb(id)
		})
	}
	return len(p), nil
}

// LaunchScrcpy spawns scrcpy detached and reports exit code 1 failures asynchronously via onError.
func LaunchScrcpy(p *paths.Paths, args []string, label string, onError func(string)) {
	LaunchScrcpyWithWindow(p, args, label, WindowAdjustOptions{}, onError)
}

// LaunchScrcpyWithWindow spawns scrcpy detached, applies post-launch window adjustments,
// and reports exit code 1 failures asynchronously via onError.
func LaunchScrcpyWithWindow(p *paths.Paths, args []string, label string, winOpts WindowAdjustOptions, onError func(string)) {
	_, _ = LaunchScrcpyManaged(p, args, label, winOpts, ProcessCallbacks{OnError: onError})
}

// LaunchScrcpyManaged spawns scrcpy detached, tracks window/stream orientation lifecycle,
// and delivers ready/exit/error callbacks without blocking the caller.
func LaunchScrcpyManaged(p *paths.Paths, args []string, label string, winOpts WindowAdjustOptions, cb ProcessCallbacks) (*ManagedProcess, error) {
	scrcpyExe := runtime.ScrcpyExe(p)
	if _, err := os.Stat(scrcpyExe); err != nil {
		msg := "未找到 scrcpy.exe：\n" + scrcpyExe
		if cb.OnError != nil {
			cb.OnError(msg)
		}
		return nil, err
	}

	cmd := exec.Command(scrcpyExe, args...)
	cmd.Dir = filepath.Dir(scrcpyExe)
	var extraEnv map[string]string
	if iconDir := strings.TrimSpace(winOpts.IconDir); iconDir != "" {
		extraEnv = map[string]string{
			"SCRCPY_ICON_DIR":  iconDir,
			"SCRCPY_ICON_PATH": filepath.Join(iconDir, "scrcpy.png"),
		}
	}
	cmd.Env = BuildADBProcessEnv(os.Environ(), extraEnv)
	hideWindow(cmd)

	logBuf := &rollingTailBuffer{max: maxLogChars}
	texCh := make(chan TextureSize, 16)
	monitor := &scrcpyOutputMonitor{
		tail:             logBuf,
		texCh:            texCh,
		onDisplayCreated: cb.OnDisplayCreated,
	}
	cmd.Stdout = monitor
	cmd.Stderr = monitor

	if err := cmd.Start(); err != nil {
		if cb.OnError != nil {
			cb.OnError("启动失败：" + err.Error())
		}
		return nil, err
	}

	procDone := make(chan struct{})
	proc := cmd.Process
	pid := 0
	if proc != nil {
		pid = proc.Pid
		go applyLaunchedWindowAdjustments(pid, winOpts, procDone, texCh, cb.OnWindowReady, cb.OnTitleBarStyle, cb.OnPortraitConflict)
	}

	go func() {
		defer close(procDone)
		waitErr := cmd.Wait()
		exitCode := 0
		if waitErr != nil {
			exitCode = -1
			var exitErr *exec.ExitError
			if errors.As(waitErr, &exitErr) {
				exitCode = exitErr.ExitCode()
			}
		}
		text := logBuf.String()
		if cb.OnExit != nil {
			cb.OnExit(exitCode, text)
		}
		if exitCode == 1 && cb.OnError != nil {
			if text == "" {
				text = label + " 启动失败（退出码 1）。"
			}
			cb.OnError(text)
		}
	}()

	return &ManagedProcess{
		PID: pid,
		Kill: func() error {
			if proc == nil {
				return nil
			}
			select {
			case <-procDone:
				return nil
			default:
				return proc.Kill()
			}
		},
	}, nil
}

// RunCommandCapture runs an executable with hidden console window, timeout, and captured output.
func RunCommandCapture(ctx context.Context, exePath string, args []string, workingDir string, timeout time.Duration) CommandResult {
	if _, err := os.Stat(exePath); err != nil {
		return CommandResult{
			ExitCode: -1,
			Output:   "未找到程序：" + exePath,
		}
	}

	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	cmd := exec.CommandContext(runCtx, exePath, args...)
	cmd.Dir = workingDir
	cmd.Env = BuildADBProcessEnv(os.Environ(), nil)
	hideWindow(cmd)

	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out

	err := cmd.Run()
	if errors.Is(runCtx.Err(), context.DeadlineExceeded) {
		return CommandResult{
			ExitCode: -1,
			Output:   out.String(),
			TimedOut: true,
		}
	}

	code := 0
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			code = exitErr.ExitCode()
		} else {
			code = -1
			if out.Len() > 0 && !strings.HasSuffix(out.String(), "\n") {
				out.WriteByte('\n')
			}
			out.WriteString(err.Error())
		}
	}
	return CommandResult{
		ExitCode: code,
		Output:   out.String(),
	}
}

// QueryDeviceStatus runs `adb devices -l` and auto-recovers wireless endpoints via mDNS when disconnected.
func QueryDeviceStatus(ctx context.Context, p *paths.Paths) DeviceStatus {
	adbExe := runtime.AdbExe(p)
	if _, err := os.Stat(adbExe); err != nil {
		return DeviceStatus{State: StateDisconnected, Text: "未找到 adb.exe"}
	}

	res := RunCommandCapture(ctx, adbExe, []string{"devices", "-l"}, filepath.Dir(adbExe), 4500*time.Millisecond)
	if res.TimedOut {
		return DeviceStatus{State: StateDisconnected, Text: "ADB 检测超时"}
	}
	st := ParseDeviceStatusOutput(res.Output)
	if st.State == StateConnected {
		return deduplicateLiveDeviceStatus(ctx, p, st, nil)
	}
	if st.State == StateUnauthorized {
		return st
	}

	offlineSerials := ExtractOfflineWirelessSerials(res.Output)
	for _, offSerial := range offlineSerials {
		_, _ = runADBCommand(ctx, p, 1500*time.Millisecond, "disconnect", offSerial)
	}

	services := QueryMDNSServices(ctx, p)
	if len(offlineSerials) > 0 && len(services) > 0 {
		// ADB's built-in mDNS daemon often auto-reconnects `_adb-tls-connect._tcp` immediately
		// after an offline transport is cleared; check once before running `adb connect ip:port`
		// so we do not open a duplicate TLS transport to the same phone port.
		if resMid := RunCommandCapture(ctx, adbExe, []string{"devices", "-l"}, filepath.Dir(adbExe), 2500*time.Millisecond); !resMid.TimedOut {
			stMid := deduplicateLiveDeviceStatus(ctx, p, ParseDeviceStatusOutput(resMid.Output), services)
			if stMid.State == StateConnected {
				stMid.AutoConnected = true
				stMid.MDNSServices = services
				return stMid
			}
		}
	}
	if len(services) > 0 {
		reconnected := false
		allRefused := true
		var liveCandidates []MDNSService
		for i := 0; i < len(services) && i < 3; i++ {
			if _, connErr := connectWirelessWithServices(ctx, p, services[i].Address, services); connErr == nil {
				reconnected = true
				break
			} else if !errors.Is(connErr, ErrWirelessPortClosed) {
				allRefused = false
				liveCandidates = append(liveCandidates, services[i])
			}
		}
		if reconnected {
			res2 := RunCommandCapture(ctx, adbExe, []string{"devices", "-l"}, filepath.Dir(adbExe), 3*time.Second)
			if !res2.TimedOut {
				st2 := deduplicateLiveDeviceStatus(ctx, p, ParseDeviceStatusOutput(res2.Output), services)
				if st2.State == StateConnected {
					st2.AutoConnected = true
					st2.MDNSServices = services
					return st2
				}
			}
		}
		if allRefused && len(liveCandidates) == 0 {
			st.MDNSServices = nil
			if st.State == StateDisconnected {
				st.Text = "无线调试端口已关闭"
			}
		} else {
			st.MDNSServices = liveCandidates
			if st.State == StateDisconnected && len(liveCandidates) > 0 {
				st.Text = "发现无线设备（点击重连）"
			}
		}
	}
	return st
}

// ParseDeviceStatusOutput parses `adb devices -l` stdout into DeviceStatus.
func ParseDeviceStatusOutput(output string) DeviceStatus {
	var devices []ConnectedDevice
	hasUnauthorized := false
	hasOffline := false

	lines := strings.FieldsFunc(output, func(r rune) bool { return r == '\r' || r == '\n' })
	for _, rawLine := range lines {
		line := strings.TrimSpace(rawLine)
		if line == "" ||
			strings.HasPrefix(strings.ToLower(line), "list of devices") ||
			strings.HasPrefix(line, "* ") {
			continue
		}

		tokens := strings.Fields(line)
		if len(tokens) < 2 {
			continue
		}

		serial := tokens[0]
		state := tokens[1]

		switch {
		case strings.EqualFold(state, "device"):
			model := extractTokenValue(tokens, "model:")
			if model == "" {
				if len(serial) > 18 {
					model = serial[:15] + "..."
				} else {
					model = serial
				}
			}
			isTCP := isMDNSSerial(serial) || strings.Contains(serial, ":")
			suffix := " · USB"
			if isTCP {
				suffix = " · 无线"
			}
			devices = append(devices, ConnectedDevice{
				Serial:     serial,
				State:      "device",
				Model:      model,
				IsWireless: isTCP,
				Label:      model + suffix,
			})
		case strings.EqualFold(state, "unauthorized"):
			hasUnauthorized = true
		case strings.EqualFold(state, "offline"):
			hasOffline = true
		}
	}

	switch {
	case len(devices) == 1:
		return DeviceStatus{
			State:          StateConnected,
			Text:           devices[0].Label,
			Devices:        devices,
			SelectedSerial: devices[0].Serial,
		}
	case len(devices) > 1:
		return DeviceStatus{
			State:          StateConnected,
			Text:           fmt.Sprintf("已连接 %d 台设备", len(devices)),
			Devices:        devices,
			SelectedSerial: devices[0].Serial,
		}
	case hasUnauthorized:
		return DeviceStatus{State: StateUnauthorized, Text: "设备未授权（请在手机点允许）"}
	case hasOffline:
		return DeviceStatus{State: StateDisconnected, Text: "设备离线（请重新连接）"}
	default:
		return DeviceStatus{State: StateDisconnected, Text: "未检测到设备"}
	}
}

// DeduplicateDeviceStatus collapses duplicate ip:port + mDNS wireless transports that target the same endpoint.
func DeduplicateDeviceStatus(st DeviceStatus, services []MDNSService) DeviceStatus {
	if st.State != StateConnected || len(st.Devices) == 0 || len(services) == 0 {
		return st
	}

	mdnsByAddr := make(map[string][]string, len(services))
	addrByMDNS := make(map[string]string, len(services))
	for _, svc := range services {
		addr := strings.TrimSpace(svc.Address)
		addrKey := strings.ToLower(addr)
		mdnsSerial := canonicalMDNSSerial(svc)
		if addrKey == "" || mdnsSerial == "" {
			continue
		}
		mdnsByAddr[addrKey] = append(mdnsByAddr[addrKey], mdnsSerial)
		if _, exists := addrByMDNS[mdnsSerial]; !exists {
			addrByMDNS[mdnsSerial] = addr
		}
	}

	onlineNorm := make(map[string]struct{}, len(st.Devices))
	for _, d := range st.Devices {
		onlineNorm[normalizeADBSerial(d.Serial)] = struct{}{}
	}

	dedup := make([]ConnectedDevice, 0, len(st.Devices))
	for _, d := range st.Devices {
		norm := normalizeADBSerial(d.Serial)
		if isMDNSSerial(d.Serial) {
			if addr, ok := addrByMDNS[norm]; ok && d.Address == "" {
				d.Address = addr
			}
			dedup = append(dedup, d)
			continue
		}
		if d.IsWireless {
			duplicate := false
			for _, mdnsSerial := range mdnsByAddr[norm] {
				if _, ok := onlineNorm[mdnsSerial]; ok {
					duplicate = true
					break
				}
			}
			if duplicate {
				continue
			}
		}
		dedup = append(dedup, d)
	}
	return finalizeDeviceStatus(st, dedup)
}

func finalizeDeviceStatus(st DeviceStatus, dedup []ConnectedDevice) DeviceStatus {
	if len(dedup) == 0 {
		return st
	}

	st.Devices = dedup
	if len(dedup) == 1 {
		st.Text = dedup[0].Label
		st.SelectedSerial = dedup[0].Serial
		return st
	}

	st.Text = fmt.Sprintf("已连接 %d 台设备", len(dedup))
	selected := dedup[0].Serial
	for _, d := range dedup {
		if d.Serial == st.SelectedSerial {
			selected = d.Serial
			break
		}
	}
	st.SelectedSerial = selected
	return st
}

func countWirelessDevices(devices []ConnectedDevice) int {
	n := 0
	for _, d := range devices {
		if d.IsWireless {
			n++
		}
	}
	return n
}

func sanitizeHardwareSerial(raw string) string {
	v := strings.TrimSpace(raw)
	if v == "" || strings.EqualFold(v, "unknown") || strings.IndexFunc(v, unicode.IsSpace) >= 0 {
		return ""
	}
	return strings.ToLower(v)
}

func queryWirelessHardwareSerials(ctx context.Context, p *paths.Paths, devices []ConnectedDevice) map[string]string {
	if countWirelessDevices(devices) < 2 {
		return nil
	}

	out := make(map[string]string, len(devices))
	var mu sync.Mutex
	var wg sync.WaitGroup

	for _, d := range devices {
		if !d.IsWireless {
			continue
		}
		serial := d.Serial
		wg.Add(1)
		go func() {
			defer wg.Done()
			res, err := runADBCommand(ctx, p, 2*time.Second, adbArgs(serial, "shell", "getprop", "ro.serialno")...)
			if err != nil || res.ExitCode != 0 {
				return
			}
			if hw := sanitizeHardwareSerial(res.Output); hw != "" {
				mu.Lock()
				out[serial] = hw
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	return out
}

// DeduplicateWirelessByHardwareSerial collapses duplicate wireless transports sharing the same ro.serialno,
// preserving USB transports and preferring native mDNS connections.
func DeduplicateWirelessByHardwareSerial(st DeviceStatus, hwSerialByADB map[string]string) DeviceStatus {
	if st.State != StateConnected || len(st.Devices) < 2 || len(hwSerialByADB) == 0 {
		return st
	}

	lookupHW := func(serial string) string {
		if v, ok := hwSerialByADB[serial]; ok {
			return sanitizeHardwareSerial(v)
		}
		if v, ok := hwSerialByADB[normalizeADBSerial(serial)]; ok {
			return sanitizeHardwareSerial(v)
		}
		return ""
	}

	bestIdxByHW := make(map[string]int, len(st.Devices))
	for i, d := range st.Devices {
		if !d.IsWireless {
			continue
		}
		hw := lookupHW(d.Serial)
		if hw == "" {
			continue
		}
		prevIdx, seen := bestIdxByHW[hw]
		if !seen {
			bestIdxByHW[hw] = i
			continue
		}
		prev := st.Devices[prevIdx]
		prevMDNS := isMDNSSerial(prev.Serial)
		curMDNS := isMDNSSerial(d.Serial)
		if !prevMDNS && curMDNS {
			bestIdxByHW[hw] = i
		} else if prevMDNS == curMDNS && d.Serial == st.SelectedSerial {
			bestIdxByHW[hw] = i
		}
	}

	dedup := make([]ConnectedDevice, 0, len(st.Devices))
	for i, d := range st.Devices {
		if !d.IsWireless {
			dedup = append(dedup, d)
			continue
		}
		hw := lookupHW(d.Serial)
		if hw == "" || bestIdxByHW[hw] == i {
			dedup = append(dedup, d)
		}
	}
	return finalizeDeviceStatus(st, dedup)
}

func deduplicateLiveDeviceStatus(ctx context.Context, p *paths.Paths, st DeviceStatus, knownServices []MDNSService) DeviceStatus {
	if st.State != StateConnected || len(st.Devices) == 0 {
		return st
	}
	if hasAnyMDNSDevice(st.Devices) {
		services := knownServices
		if len(services) == 0 {
			services = QueryMDNSServices(ctx, p)
		}
		if len(services) > 0 {
			st = DeduplicateDeviceStatus(st, services)
			st.MDNSServices = services
		}
	}
	if countWirelessDevices(st.Devices) >= 2 {
		hwSerials := queryWirelessHardwareSerials(ctx, p, st.Devices)
		st = DeduplicateWirelessByHardwareSerial(st, hwSerials)
	}
	return st
}

func extractTokenValue(tokens []string, prefix string) string {
	for i := 2; i < len(tokens); i++ {
		if strings.HasPrefix(tokens[i], prefix) {
			return strings.TrimSpace(strings.ReplaceAll(tokens[i][len(prefix):], "_", " "))
		}
	}
	return ""
}

// FetchInstalledApps invokes `scrcpy --list-apps` and returns sorted user+system apps.
func FetchInstalledApps(ctx context.Context, p *paths.Paths) ([]DeviceAppItem, error) {
	return FetchInstalledAppsForDevice(ctx, p, "")
}

// FetchInstalledAppsForDevice invokes `scrcpy [-s serial] --list-apps` and returns sorted user+system apps.
func FetchInstalledAppsForDevice(ctx context.Context, p *paths.Paths, serial string) ([]DeviceAppItem, error) {
	scrcpyExe := runtime.ScrcpyExe(p)
	res := RunCommandCapture(ctx, scrcpyExe, adbArgs(serial, "--list-apps"), filepath.Dir(scrcpyExe), 25*time.Second)
	items := ParseInstalledAppsOutput(res.Output)
	if len(items) == 0 {
		if res.TimedOut {
			return nil, errors.New("读取手机应用超时。")
		}
		trimmed := strings.TrimSpace(res.Output)
		if trimmed != "" {
			return nil, errors.New(trimmed)
		}
		return nil, errors.New("未能获取应用列表，请确认手机已连接并开启 USB 调试。")
	}
	return items, nil
}

// ParseInstalledAppsOutput parses `scrcpy --list-apps` output and sorts user apps before system apps.
func ParseInstalledAppsOutput(output string) []DeviceAppItem {
	var items []DeviceAppItem
	lines := strings.FieldsFunc(output, func(r rune) bool { return r == '\r' || r == '\n' })
	for _, raw := range lines {
		var isSystem bool
		switch {
		case strings.HasPrefix(raw, " * "):
			isSystem = true
		case strings.HasPrefix(raw, " - "):
			isSystem = false
		default:
			continue
		}

		body := strings.TrimRightFunc(raw[3:], unicode.IsSpace)
		splitIdx := strings.LastIndexAny(body, " \t")
		if splitIdx <= 0 {
			continue
		}

		appName := strings.TrimSpace(body[:splitIdx])
		pkg := strings.TrimSpace(body[splitIdx+1:])
		if pkg == "" || strings.Contains(pkg, " ") {
			continue
		}
		if appName == "" {
			appName = pkg
		}
		items = append(items, DeviceAppItem{
			Name:     appName,
			Package:  pkg,
			IsSystem: isSystem,
		})
	}

	slices.SortFunc(items, func(a, b DeviceAppItem) int {
		if a.IsSystem != b.IsSystem {
			if !a.IsSystem {
				return -1
			}
			return 1
		}
		la := strings.ToLower(a.Name)
		lb := strings.ToLower(b.Name)
		if la < lb {
			return -1
		}
		if la > lb {
			return 1
		}
		return strings.Compare(a.Package, b.Package)
	})
	return items
}
