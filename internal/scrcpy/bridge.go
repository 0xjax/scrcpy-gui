package scrcpy

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/0xjax/scrcpy-gui/internal/paths"
)

const maxParsedNotifications = 30

// DeviceQuickState captures non-main-screen readable phone telemetry and toggle states.
type DeviceQuickState struct {
	BatteryLevel      int
	BatteryCharging   bool
	BatteryKnown      bool
	DNDEnabled        bool
	BluetoothEnabled  bool
	PowerSaverEnabled bool
	AutoRotateEnabled bool
	AutoBrightness    bool
	BrightnessPct     int
	HasFloatBright    bool
}

// DeviceNotification represents a read-only Android notification record snapshot.
type DeviceNotification struct {
	Key         string
	Package     string
	ChannelName string
	Title       string
	Text        string
	SubText     string
	WhenMs      int64
	IsOngoing   bool
	IsSystem    bool
}

const quickStateShellCmd = `echo BT=$(settings get global bluetooth_on 2>/dev/null); ` +
	`echo LP=$(settings get global low_power 2>/dev/null); ` +
	`echo DND=$(settings get global zen_mode 2>/dev/null); ` +
	`echo ROT=$(settings get system accelerometer_rotation 2>/dev/null); ` +
	`echo BM=$(settings get system screen_brightness_mode 2>/dev/null); ` +
	`echo BF=$(settings get system screen_brightness_float 2>/dev/null); ` +
	`echo BI=$(settings get system screen_brightness 2>/dev/null); ` +
	`echo ---BAT---; dumpsys battery`

// QueryDeviceQuickState fetches battery, DND, Bluetooth, power saver, rotation, and brightness in one ADB call.
func QueryDeviceQuickState(ctx context.Context, p *paths.Paths, serial string) (DeviceQuickState, error) {
	res, err := runADBCommand(ctx, p, 5*time.Second, adbArgs(serial, "shell", quickStateShellCmd)...)
	if err != nil {
		return DeviceQuickState{BatteryLevel: -1, BrightnessPct: -1}, err
	}
	if res.ExitCode != 0 && strings.TrimSpace(res.Output) == "" {
		return DeviceQuickState{BatteryLevel: -1, BrightnessPct: -1}, errors.New("读取设备快捷状态失败。")
	}
	return ParseDeviceQuickStateOutput(res.Output), nil
}

// ParseDeviceQuickStateOutput parses the combined settings + `dumpsys battery` stdout.
func ParseDeviceQuickStateOutput(output string) DeviceQuickState {
	st := DeviceQuickState{
		BatteryLevel:  -1,
		BrightnessPct: -1,
	}
	var (
		inBattery bool
		hasLevel  bool
		batLevel  int
		batScale  = 100
		batStatus int
		acPow     bool
		usbPow    bool
		wlPow     bool
		hasIntBri bool
		intBriVal int
	)

	lines := strings.FieldsFunc(output, func(r rune) bool { return r == '\r' || r == '\n' })
	for _, rawLine := range lines {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}
		if line == "---BAT---" {
			inBattery = true
			continue
		}
		if !inBattery {
			k, v, ok := strings.Cut(line, "=")
			if !ok {
				continue
			}
			key := strings.TrimSpace(k)
			val := strings.TrimSpace(v)
			if val == "" || strings.EqualFold(val, "null") {
				continue
			}
			switch key {
			case "BT":
				st.BluetoothEnabled = val == "1"
			case "LP":
				st.PowerSaverEnabled = val == "1"
			case "DND":
				if n, err := strconv.Atoi(val); err == nil {
					st.DNDEnabled = n != 0
				}
			case "ROT":
				st.AutoRotateEnabled = val == "1"
			case "BM":
				st.AutoBrightness = val == "1"
			case "BF":
				if f, err := strconv.ParseFloat(val, 64); err == nil && f >= 0 && f <= 1 {
					st.HasFloatBright = true
					pct := int(math.Round(f * 100))
					st.BrightnessPct = clampInt(pct, 5, 100)
				}
			case "BI":
				if n, err := strconv.Atoi(val); err == nil && n >= 0 {
					hasIntBri = true
					intBriVal = n
				}
			}
			continue
		}

		k, v, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		key := strings.TrimSpace(k)
		val := strings.TrimSpace(v)
		switch key {
		case "level":
			if n, err := strconv.Atoi(val); err == nil {
				hasLevel = true
				batLevel = n
			}
		case "scale":
			if n, err := strconv.Atoi(val); err == nil && n > 0 {
				batScale = n
			}
		case "status":
			if n, err := strconv.Atoi(val); err == nil {
				batStatus = n
			}
		case "AC powered":
			acPow = strings.EqualFold(val, "true")
		case "USB powered":
			usbPow = strings.EqualFold(val, "true")
		case "Wireless powered":
			wlPow = strings.EqualFold(val, "true")
		}
	}

	if !st.HasFloatBright && hasIntBri {
		var pct int
		if intBriVal > 255 {
			pct = int(math.Round(float64(intBriVal) / 4095.0 * 100.0))
		} else {
			pct = int(math.Round(float64(intBriVal) / 255.0 * 100.0))
		}
		st.BrightnessPct = clampInt(pct, 5, 100)
	}

	if hasLevel && batScale > 0 {
		pct := batLevel * 100 / batScale
		st.BatteryKnown = true
		st.BatteryLevel = clampInt(pct, 0, 100)
		st.BatteryCharging = batStatus == 2 || acPow || usbPow || wlPow
	}
	return st
}

// SetBluetoothEnabled turns Android Bluetooth on or off via `cmd bluetooth_manager`.
func SetBluetoothEnabled(ctx context.Context, p *paths.Paths, serial string, enabled bool) error {
	sub := "disable"
	if enabled {
		sub = "enable"
	}
	return runADBShellAction(ctx, p, serial, 5*time.Second, "切换蓝牙失败。", "cmd", "bluetooth_manager", sub)
}

// SetPowerSaverEnabled turns Android Battery Saver on (`1`) or off (`0`) via `cmd power set-mode`.
func SetPowerSaverEnabled(ctx context.Context, p *paths.Paths, serial string, enabled bool) error {
	mode := "0"
	if enabled {
		mode = "1"
	}
	return runADBShellAction(ctx, p, serial, 4*time.Second, "切换省电模式失败。", "cmd", "power", "set-mode", mode)
}

// SetAutoRotateEnabled enables (`1`) or disables (`0`) accelerometer auto-rotation.
func SetAutoRotateEnabled(ctx context.Context, p *paths.Paths, serial string, enabled bool) error {
	val := "0"
	if enabled {
		val = "1"
	}
	return runADBShellAction(ctx, p, serial, 4*time.Second, "切换自动旋转失败。", "settings", "put", "system", "accelerometer_rotation", val)
}

// SetAutoBrightnessEnabled enables (`1`) or disables (`0`) adaptive screen brightness mode.
func SetAutoBrightnessEnabled(ctx context.Context, p *paths.Paths, serial string, enabled bool) error {
	val := "0"
	if enabled {
		val = "1"
	}
	return runADBShellAction(ctx, p, serial, 4*time.Second, "切换自动亮度失败。", "settings", "put", "system", "screen_brightness_mode", val)
}

// SetBrightnessPct switches brightness to manual and sets screen brightness percentage (`5..100`).
func SetBrightnessPct(ctx context.Context, p *paths.Paths, serial string, pct int, hasFloat bool) error {
	clamped := clampInt(pct, 5, 100)
	intVal := clampInt(int(math.Round(float64(clamped)/100.0*255.0)), 1, 255)
	var cmd string
	if hasFloat {
		floatVal := fmt.Sprintf("%.4f", float64(clamped)/100.0)
		cmd = fmt.Sprintf(
			"settings put system screen_brightness_mode 0; settings put system screen_brightness_float %s; settings put system screen_brightness %d",
			floatVal,
			intVal,
		)
	} else {
		cmd = fmt.Sprintf(
			"settings put system screen_brightness_mode 0; settings put system screen_brightness %d",
			intVal,
		)
	}
	return runADBShellAction(ctx, p, serial, 4*time.Second, "调节屏幕亮度失败。", cmd)
}

// QueryNotifications reads active Android notifications via `dumpsys notification --noredact` (with fallback).
func QueryNotifications(ctx context.Context, p *paths.Paths, serial string) ([]DeviceNotification, error) {
	res, err := runADBCommand(ctx, p, 5*time.Second, adbArgs(serial, "shell", "dumpsys", "notification", "--noredact")...)
	if err != nil || res.ExitCode != 0 {
		res2, err2 := runADBCommand(ctx, p, 5*time.Second, adbArgs(serial, "shell", "dumpsys", "notification")...)
		if err2 != nil {
			if err != nil {
				return nil, err
			}
			return nil, err2
		}
		if res2.ExitCode != 0 {
			if msg := strings.TrimSpace(res2.Output); msg != "" {
				return nil, errors.New(msg)
			}
			return nil, errors.New("读取手机通知失败。")
		}
		res = res2
	}
	return ParseNotificationsDump(res.Output), nil
}

type notificationBuilder struct {
	notif     DeviceNotification
	flags     map[string]bool
	bigText   string
	extraKind string
	extraBuf  strings.Builder
}

func (b *notificationBuilder) flushExtra() {
	if b == nil || b.extraKind == "" {
		return
	}
	val := strings.TrimSpace(b.extraBuf.String())
	val = strings.TrimSuffix(val, ")")
	val = normalizeNotificationText(val)
	switch b.extraKind {
	case "title":
		b.notif.Title = val
	case "text":
		b.notif.Text = val
	case "bigText":
		b.bigText = val
	case "subText":
		b.notif.SubText = val
	}
	b.extraKind = ""
	b.extraBuf.Reset()
}

func (b *notificationBuilder) addFlags(raw string) {
	for _, tok := range strings.Split(raw, "|") {
		f := strings.TrimSpace(tok)
		if f != "" {
			b.flags[f] = true
		}
	}
}

func (b *notificationBuilder) build() (DeviceNotification, bool) {
	if b == nil {
		return DeviceNotification{}, false
	}
	b.flushExtra()
	if b.flags["GROUP_SUMMARY"] || b.flags["AUTOGROUP_SUMMARY"] {
		return DeviceNotification{}, false
	}
	n := b.notif
	if b.bigText != "" && (n.Text == "" || len([]rune(b.bigText)) >= len([]rune(n.Text))) {
		n.Text = b.bigText
	}
	if n.Title == "" && n.Text == "" && n.SubText == "" {
		return DeviceNotification{}, false
	}
	n.IsOngoing = b.flags["ONGOING_EVENT"] || b.flags["FOREGROUND_SERVICE"] || b.flags["NO_DISMISS"]
	n.IsSystem = n.Package == "" || n.Package == "android" || n.Package == "com.android.systemui"
	return n, true
}

// ParseNotificationsDump parses Android `dumpsys notification [--noredact]` output into structured items.
func ParseNotificationsDump(output string) []DeviceNotification {
	lines := strings.FieldsFunc(output, func(r rune) bool { return r == '\r' || r == '\n' })
	inList := false
	var current *notificationBuilder
	seen := make(map[string]struct{})
	var out []DeviceNotification

	commitCurrent := func() {
		if current == nil {
			return
		}
		if n, ok := current.build(); ok {
			dedupKey := n.Key
			if dedupKey == "" {
				dedupKey = n.Package + "|" + n.Title + "|" + n.Text
			}
			if _, exists := seen[dedupKey]; !exists {
				seen[dedupKey] = struct{}{}
				out = append(out, n)
			}
		}
		current = nil
	}

	for _, rawLine := range lines {
		trimmed := strings.TrimSpace(rawLine)
		if !inList {
			if trimmed == "Notification List:" {
				inList = true
			}
			continue
		}
		if trimmed == "" {
			continue
		}

		// Top-level dumpsys section boundary ends the Notification List block.
		leadingSpaces := len(rawLine) - len(strings.TrimLeft(rawLine, " \t"))
		if leadingSpaces <= 2 && strings.HasSuffix(trimmed, ":") && !strings.HasPrefix(trimmed, "NotificationRecord(") {
			break
		}

		if strings.HasPrefix(trimmed, "NotificationRecord(") {
			commitCurrent()
			current = parseNotificationHeader(trimmed)
			continue
		}
		if current == nil {
			continue
		}

		if current.extraKind != "" {
			if isNotificationFieldLine(trimmed) {
				current.flushExtra()
			} else {
				if current.extraBuf.Len() > 0 {
					current.extraBuf.WriteByte(' ')
				}
				current.extraBuf.WriteString(trimmed)
				continue
			}
		}

		switch {
		case strings.HasPrefix(trimmed, "flags="):
			current.addFlags(strings.TrimPrefix(trimmed, "flags="))
		case strings.HasPrefix(trimmed, "when="):
			current.notif.WhenMs = parseNotificationWhen(strings.TrimPrefix(trimmed, "when="))
		case strings.HasPrefix(trimmed, "effectiveNotificationChannel="):
			if name := parseNotificationChannelName(trimmed); name != "" {
				current.notif.ChannelName = name
			}
		case strings.HasPrefix(trimmed, "android.title="):
			startExtraField(current, "title", strings.TrimPrefix(trimmed, "android.title="))
		case strings.HasPrefix(trimmed, "android.text="):
			startExtraField(current, "text", strings.TrimPrefix(trimmed, "android.text="))
		case strings.HasPrefix(trimmed, "android.bigText="):
			startExtraField(current, "bigText", strings.TrimPrefix(trimmed, "android.bigText="))
		case strings.HasPrefix(trimmed, "android.subText="):
			startExtraField(current, "subText", strings.TrimPrefix(trimmed, "android.subText="))
		}
	}
	commitCurrent()

	sort.SliceStable(out, func(i, j int) bool {
		if out[i].IsOngoing != out[j].IsOngoing {
			return !out[i].IsOngoing
		}
		return out[i].WhenMs > out[j].WhenMs
	})
	if len(out) > maxParsedNotifications {
		out = out[:maxParsedNotifications]
	}
	return out
}

func parseNotificationHeader(line string) *notificationBuilder {
	b := &notificationBuilder{
		flags: make(map[string]bool),
	}
	b.notif.Package = extractHeaderToken(line, "pkg=")
	key := extractHeaderToken(line, "key=")
	b.notif.Key = strings.TrimRight(key, ":")
	if flagsIdx := strings.Index(line, "flags="); flagsIdx >= 0 {
		rest := line[flagsIdx+len("flags="):]
		if end := strings.IndexAny(rest, " )"); end >= 0 {
			rest = rest[:end]
		}
		b.addFlags(rest)
	}
	return b
}

func extractHeaderToken(line, prefix string) string {
	idx := strings.Index(line, prefix)
	if idx < 0 {
		return ""
	}
	rest := line[idx+len(prefix):]
	if end := strings.IndexAny(rest, " \t"); end >= 0 {
		rest = rest[:end]
	}
	return strings.TrimSpace(rest)
}

func startExtraField(b *notificationBuilder, kind, rawVal string) {
	openIdx := strings.IndexByte(rawVal, '(')
	if openIdx < 0 {
		return
	}
	b.extraKind = kind
	b.extraBuf.Reset()
	b.extraBuf.WriteString(rawVal[openIdx+1:])
}

func isNotificationFieldLine(trimmed string) bool {
	if strings.HasPrefix(trimmed, "NotificationRecord(") {
		return true
	}
	eq := strings.IndexByte(trimmed, '=')
	if eq <= 0 || eq > 40 {
		return false
	}
	key := trimmed[:eq]
	for i := 0; i < len(key); i++ {
		c := key[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '.' || c == '_' || c == '-' {
			continue
		}
		return false
	}
	return true
}

func parseNotificationWhen(raw string) int64 {
	s := strings.TrimSpace(raw)
	if slash := strings.IndexAny(s, "/ "); slash >= 0 {
		s = s[:slash]
	}
	v, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return 0
	}
	return v
}

func parseNotificationChannelName(line string) string {
	idx := strings.Index(line, "mName=")
	if idx < 0 {
		return ""
	}
	rest := line[idx+len("mName="):]
	if comma := strings.Index(rest, ", m"); comma >= 0 {
		rest = rest[:comma]
	} else if end := strings.IndexAny(rest, ",}"); end >= 0 {
		rest = rest[:end]
	}
	val := strings.Trim(strings.TrimSpace(rest), "'\"")
	if strings.EqualFold(val, "null") {
		return ""
	}
	return val
}

func normalizeNotificationText(s string) string {
	fields := strings.Fields(s)
	return strings.Join(fields, " ")
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
