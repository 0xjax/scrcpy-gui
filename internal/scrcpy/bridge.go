package scrcpy

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/0xjax/scrcpy-gui/internal/paths"
	"github.com/0xjax/scrcpy-gui/internal/runtime"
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
	VolumeKnown       bool
	VolumePct         int
	VolumeIndex       int
	VolumeMin         int
	VolumeMax         int
	VolumeMuted         bool
	StreamMutedFlag     bool
	AudioRemoteSubmix   bool
	PhysicalScreenKnown bool
	PhysicalScreenOff   bool
	DeviceLockedKnown   bool
	DeviceLocked        bool
}

// DevicePowerLockState captures physical display power and keyguard lock status.
type DevicePowerLockState struct {
	PhysicalScreenKnown bool
	PhysicalScreenOff   bool
	DeviceLockedKnown   bool
	DeviceLocked        bool
}

// NotificationAction represents a quick action button declared by an Android notification.
type NotificationAction struct {
	Index            int
	Title            string
	HasPendingIntent bool
	IsActivity       bool
}

// DeviceNotification represents a read-only Android notification record snapshot.
type DeviceNotification struct {
	Key         string
	Package     string
	ChannelName string
	Title       string
	Text        string
	FullText    string
	SubText     string
	WhenMs      int64
	IsOngoing   bool
	IsSystem    bool
	Actions     []NotificationAction
}

// DeviceNotificationEqual reports whether two DeviceNotification records are identical including actions.
func DeviceNotificationEqual(a, b DeviceNotification) bool {
	return a.Key == b.Key &&
		a.Package == b.Package &&
		a.ChannelName == b.ChannelName &&
		a.Title == b.Title &&
		a.Text == b.Text &&
		a.FullText == b.FullText &&
		a.SubText == b.SubText &&
		a.WhenMs == b.WhenMs &&
		a.IsOngoing == b.IsOngoing &&
		a.IsSystem == b.IsSystem &&
		slices.Equal(a.Actions, b.Actions)
}

// DeviceNotificationsEqual compares two slices of DeviceNotification by element equality.
func DeviceNotificationsEqual(x, y []DeviceNotification) bool {
	return slices.EqualFunc(x, y, DeviceNotificationEqual)
}

const deviceDispPowerShellCmd = `echo ---DISP---; dumpsys SurfaceFlinger 2>/dev/null | grep -E '^(Virtual )?Display [0-9]+$|^[[:space:]]*powerMode=' | head -n 10; ` +
	`dumpsys power 2>/dev/null | grep -m 1 'mWakefulness='`

const deviceTrustWinShellCmd = `echo ---TRUST---; dumpsys trust 2>/dev/null | grep -m 4 'deviceLocked='; ` +
	`echo ---WIN---; dumpsys window policy 2>/dev/null | grep -E 'isStatusBarKeyguard|mShowingLockscreen|mInputRestricted|mKeyguardOccluded' | head -n 8`

const devicePowerLockStateShellCmd = deviceDispPowerShellCmd + `; ` + deviceTrustWinShellCmd

const quickStateShellCmd = `echo BT=$(settings get global bluetooth_on 2>/dev/null); ` +
	`echo LP=$(settings get global low_power 2>/dev/null); ` +
	`echo DND=$(settings get global zen_mode 2>/dev/null); ` +
	`echo ROT=$(settings get system accelerometer_rotation 2>/dev/null); ` +
	`echo BM=$(settings get system screen_brightness_mode 2>/dev/null); ` +
	`echo BF=$(settings get system screen_brightness_float 2>/dev/null); ` +
	`echo BI=$(settings get system screen_brightness 2>/dev/null); ` +
	`echo ---BAT---; dumpsys battery; ` +
	`echo ---VOL---; cmd media_session volume --stream 3 --get 2>/dev/null; ` +
	`echo ---AUD---; dumpsys audio 2>/dev/null | sed -n '/- STREAM_MUSIC:/,/^$/p'; ` +
	deviceDispPowerShellCmd + `; ` +
	deviceTrustWinShellCmd

// QueryDeviceQuickState fetches battery, DND, Bluetooth, power saver, rotation, brightness, and volume in one ADB call.
func QueryDeviceQuickState(ctx context.Context, p *paths.Paths, serial string) (DeviceQuickState, error) {
	res, err := runADBCommand(ctx, p, 5*time.Second, adbArgs(serial, "shell", quickStateShellCmd)...)
	if err != nil {
		return DeviceQuickState{BatteryLevel: -1, BrightnessPct: -1, VolumePct: -1, VolumeIndex: -1}, err
	}
	if res.ExitCode != 0 && strings.TrimSpace(res.Output) == "" {
		return DeviceQuickState{BatteryLevel: -1, BrightnessPct: -1, VolumePct: -1, VolumeIndex: -1}, errors.New("读取设备快捷状态失败。")
	}
	return ParseDeviceQuickStateOutput(res.Output), nil
}

// ParseDeviceQuickStateOutput parses the combined settings, `dumpsys battery`, and media volume stdout.
func ParseDeviceQuickStateOutput(output string) DeviceQuickState {
	st := DeviceQuickState{
		BatteryLevel:  -1,
		BrightnessPct: -1,
		VolumePct:     -1,
		VolumeIndex:   -1,
	}
	var (
		section   = "kv"
		hasLevel  bool
		batLevel  int
		batScale  = 100
		batStatus int
		acPow     bool
		usbPow    bool
		wlPow     bool
		hasIntBri bool
		intBriVal int
		hasVol    bool
		volCur    int
		volMin    int
		volMax    int
		audMuted        bool
		audRemoteSubmix bool
		audStreamState  int // 0=before STREAM_MUSIC, 1=inside STREAM_MUSIC, 2=after STREAM_MUSIC
		hasAudMin       bool
		audMin          int
		hasAudMax       bool
		audMax          int
		hasAudVol       bool
		audVol          int
		disp            dispPowerTracker
		lock            lockStateTracker
	)

	lines := strings.FieldsFunc(output, func(r rune) bool { return r == '\r' || r == '\n' })
	for _, rawLine := range lines {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}
		switch line {
		case "---BAT---":
			section = "bat"
			continue
		case "---VOL---":
			section = "vol"
			continue
		case "---AUD---":
			section = "aud"
			continue
		case "---DISP---":
			section = "disp"
			continue
		case "---TRUST---":
			section = "trust"
			continue
		case "---WIN---":
			section = "win"
			continue
		case "---PWR---":
			section = "pwr"
			continue
		}

		switch section {
		case "kv":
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

		case "bat":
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

		case "vol":
			if cur, minV, maxV, ok := parseMediaSessionVolumeLine(line); ok {
				hasVol = true
				volCur = cur
				volMin = minV
				volMax = maxV
			}

		case "aud":
			if strings.HasPrefix(line, "- STREAM_") {
				if audStreamState == 0 && strings.HasPrefix(line, "- STREAM_MUSIC:") {
					audStreamState = 1
				} else if audStreamState == 1 {
					audStreamState = 2
				}
				continue
			}
			if audStreamState != 1 {
				continue
			}
			k, v, ok := strings.Cut(line, ":")
			if !ok {
				continue
			}
			key := strings.TrimSpace(k)
			val := strings.TrimSpace(v)
			switch key {
			case "Muted":
				audMuted = strings.EqualFold(val, "true")
			case "Min":
				if n, ok := parseLeadingInt(val); ok {
					hasAudMin = true
					audMin = n
				}
			case "Max":
				if n, ok := parseLeadingInt(val); ok {
					hasAudMax = true
					audMax = n
				}
			case "streamVolume":
				if n, ok := parseLeadingInt(val); ok {
					hasAudVol = true
					audVol = n
				}
			case "Devices":
				audRemoteSubmix = strings.Contains(strings.ToLower(val), "remote_submix")
			}

		case "disp":
			disp.feed(line)
		case "trust":
			lock.feedTrust(line)
		case "win":
			lock.feedWin(line)
		case "pwr":
			disp.feedWakefulness(line)
		}
	}

	if off, known := disp.physicalScreen(); known {
		st.PhysicalScreenKnown = true
		st.PhysicalScreenOff = off
	}
	if locked, known := lock.resolve(disp.hasWakefulness, disp.wakefulnessOff); known {
		st.DeviceLockedKnown = true
		st.DeviceLocked = locked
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

	if !hasVol && hasAudVol && hasAudMax {
		if !hasAudMin {
			audMin = 0
		}
		if audMax > audMin {
			hasVol = true
			volCur = audVol
			volMin = audMin
			volMax = audMax
		}
	}
	st.AudioRemoteSubmix = audRemoteSubmix
	st.StreamMutedFlag = audMuted
	if hasVol && volMax > volMin {
		st.VolumeKnown = true
		st.VolumeMin = volMin
		st.VolumeMax = volMax
		st.VolumeIndex = clampInt(volCur, volMin, volMax)
		st.VolumePct = clampInt(int(math.Round(float64(st.VolumeIndex-volMin)/float64(volMax-volMin)*100.0)), 0, 100)
		st.VolumeMuted = audMuted
	}
	return st
}

func parseLeadingInt(val string) (int, bool) {
	fields := strings.Fields(val)
	if len(fields) == 0 {
		return 0, false
	}
	n, err := strconv.Atoi(fields[0])
	if err != nil {
		return 0, false
	}
	return n, true
}

func parseMediaSessionVolumeLine(line string) (cur, minV, maxV int, ok bool) {
	const prefix = "volume is "
	idx := strings.Index(line, prefix)
	if idx < 0 {
		return 0, 0, 0, false
	}
	rest := line[idx+len(prefix):]
	const rangeMarker = " in range ["
	rIdx := strings.Index(rest, rangeMarker)
	if rIdx <= 0 {
		return 0, 0, 0, false
	}
	curStr := strings.TrimSpace(rest[:rIdx])
	rangePart := rest[rIdx+len(rangeMarker):]
	closeIdx := strings.IndexByte(rangePart, ']')
	if closeIdx <= 0 {
		return 0, 0, 0, false
	}
	minStr, maxStr, hasDots := strings.Cut(rangePart[:closeIdx], "..")
	if !hasDots {
		return 0, 0, 0, false
	}
	var err error
	cur, err = strconv.Atoi(curStr)
	if err != nil {
		return 0, 0, 0, false
	}
	minV, err = strconv.Atoi(strings.TrimSpace(minStr))
	if err != nil {
		return 0, 0, 0, false
	}
	maxV, err = strconv.Atoi(strings.TrimSpace(maxStr))
	if err != nil || maxV <= minV {
		return 0, 0, 0, false
	}
	return cur, minV, maxV, true
}

// ErrVolumeControlRejected reports that Android AudioService ignored background volume writes.
var ErrVolumeControlRejected = errors.New("设备拦截了后台音量调节（请点亮屏幕或播放媒体后重试）")

// VolumeWriteResult captures the verified device media volume state after a write.
type VolumeWriteResult struct {
	VolumeKnown bool
	VolumePct   int
	VolumeIndex int
	VolumeMin   int
	VolumeMax   int
}

// VolumeStepPlan describes a batched hardware volume key fallback sequence.
type VolumeStepPlan struct {
	KeyCode string
	Count   int
}

// ParseMediaSessionVolumeOutput scans `cmd media_session volume --get` stdout and returns cur, min, max.
func ParseMediaSessionVolumeOutput(output string) (cur, minV, maxV int, ok bool) {
	lines := strings.FieldsFunc(output, func(r rune) bool { return r == '\r' || r == '\n' })
	for _, rawLine := range lines {
		if c, lo, hi, matched := parseMediaSessionVolumeLine(strings.TrimSpace(rawLine)); matched {
			return c, lo, hi, true
		}
	}
	return 0, 0, 0, false
}

// VolumeStepUnit returns the device's single hardware-button index increment across [volMin..volMax].
func VolumeStepUnit(volMin, volMax int) int {
	span := volMax - volMin
	if span < 60 {
		return 1
	}
	return max(1, int(math.Round(float64(span)/15.0)))
}

// VolumeNativeSteps returns the discrete hardware volume step count across [volMin..volMax].
func VolumeNativeSteps(volMin, volMax int) int {
	if volMax <= volMin {
		return 15
	}
	unit := VolumeStepUnit(volMin, volMax)
	return max(1, int(math.Round(float64(volMax-volMin)/float64(unit))))
}

// VolumePctForIndex converts a raw stream index within [volMin..volMax] into a clamped 0..100 percentage.
func VolumePctForIndex(idx, volMin, volMax int) int {
	if volMax <= volMin {
		return 0
	}
	clamped := clampInt(idx, volMin, volMax)
	return clampInt(int(math.Round(float64(clamped-volMin)/float64(volMax-volMin)*100.0)), 0, 100)
}

// VolumeIndexForPct maps a 0..100 volume percentage onto the device stream's [volMin..volMax] index range.
func VolumeIndexForPct(pct, volMin, volMax int) int {
	if volMax <= volMin {
		volMin = 0
		volMax = 15
	}
	clampedPct := clampInt(pct, 0, 100)
	idx := volMin + int(math.Round(float64(clampedPct)/100.0*float64(volMax-volMin)))
	return clampInt(idx, volMin, volMax)
}

// VolumeLevelForIndex converts a raw stream index within [volMin..volMax] into a discrete 0..steps level.
func VolumeLevelForIndex(idx, volMin, volMax int) int {
	if volMax <= volMin {
		volMin = 0
		volMax = 15
	}
	steps := VolumeNativeSteps(volMin, volMax)
	clamped := clampInt(idx, volMin, volMax)
	if clamped <= volMin {
		return 0
	}
	if clamped >= volMax {
		return steps
	}
	unit := VolumeStepUnit(volMin, volMax)
	return clampInt(int(math.Round(float64(clamped-volMin)/float64(unit))), 0, steps)
}

// VolumeIndexForLevel maps a discrete 0..steps volume level onto the device stream's [volMin..volMax] range.
func VolumeIndexForLevel(level, volMin, volMax int) int {
	if volMax <= volMin {
		volMin = 0
		volMax = 15
	}
	steps := VolumeNativeSteps(volMin, volMax)
	clamped := clampInt(level, 0, steps)
	if clamped <= 0 {
		return volMin
	}
	if clamped >= steps {
		return volMax
	}
	unit := VolumeStepUnit(volMin, volMax)
	return clampInt(volMin+clamped*unit, volMin, volMax)
}

// VolumePctForLevel converts a discrete 0..steps volume level into a clamped 0..100 percentage.
func VolumePctForLevel(level, volMin, volMax int) int {
	return VolumePctForIndex(VolumeIndexForLevel(level, volMin, volMax), volMin, volMax)
}

// ComputeVolumeKeySteps plans a batched KEYCODE_VOLUME_UP/DOWN keyevent sequence when direct set is ignored.
func ComputeVolumeKeySteps(curIdx, targetIdx, volMin, volMax int) VolumeStepPlan {
	if volMax <= volMin {
		return VolumeStepPlan{}
	}
	cur := clampInt(curIdx, volMin, volMax)
	target := clampInt(targetIdx, volMin, volMax)
	if cur == target {
		return VolumeStepPlan{}
	}

	span := volMax - volMin
	step := VolumeStepUnit(volMin, volMax)

	key := "24"
	diff := target - cur
	if target < cur {
		key = "25"
		diff = cur - target
	}

	var count int
	if target == volMin || target == volMax {
		count = (diff + step - 1) / step
	} else {
		count = int(math.Round(float64(diff) / float64(step)))
		if count == 0 && diff*2 >= step {
			count = 1
		}
	}
	maxCount := min(20, max(15, (span+step-1)/step))
	if count > maxCount {
		count = maxCount
	}
	if count <= 0 {
		return VolumeStepPlan{}
	}
	return VolumeStepPlan{KeyCode: key, Count: count}
}

// SetMediaVolumePct sets Android media stream (STREAM_MUSIC=3) volume by percentage,
// verifies readback, and falls back to batched volume key events if OEM hardening ignores `--set`.
func SetMediaVolumePct(ctx context.Context, p *paths.Paths, serial string, pct, volMin, volMax int) (VolumeWriteResult, error) {
	initialTarget := VolumeIndexForPct(pct, volMin, volMax)
	return setMediaVolumeTarget(ctx, p, serial, initialTarget, func(gotMin, gotMax int) int {
		return VolumeIndexForPct(pct, gotMin, gotMax)
	})
}

// SetMediaVolumeLevel sets Android media stream (STREAM_MUSIC=3) volume by native discrete level,
// verifies readback, and falls back to batched volume key events if OEM hardening ignores `--set`.
func SetMediaVolumeLevel(ctx context.Context, p *paths.Paths, serial string, level, volMin, volMax int) (VolumeWriteResult, error) {
	initialTarget := VolumeIndexForLevel(level, volMin, volMax)
	return setMediaVolumeTarget(ctx, p, serial, initialTarget, func(gotMin, gotMax int) int {
		return VolumeIndexForLevel(level, gotMin, gotMax)
	})
}

func setMediaVolumeTarget(
	ctx context.Context,
	p *paths.Paths,
	serial string,
	initialTarget int,
	resolveTarget func(gotMin, gotMax int) int,
) (VolumeWriteResult, error) {
	setCmd := fmt.Sprintf("cmd media_session volume --stream 3 --set %d >/dev/null 2>&1; cmd media_session volume --stream 3 --get 2>/dev/null", initialTarget)
	res, err := runADBCommand(ctx, p, 4*time.Second, adbArgs(serial, "shell", setCmd)...)
	if err != nil {
		return VolumeWriteResult{}, err
	}

	curIdx, gotMin, gotMax, ok := ParseMediaSessionVolumeOutput(res.Output)
	if !ok {
		if res.ExitCode != 0 {
			return VolumeWriteResult{}, errors.New("调节音量失败。")
		}
		return VolumeWriteResult{}, nil
	}

	targetIdx := resolveTarget(gotMin, gotMax)
	if targetIdx != initialTarget {
		retryCmd := fmt.Sprintf("cmd media_session volume --stream 3 --set %d >/dev/null 2>&1; cmd media_session volume --stream 3 --get 2>/dev/null", targetIdx)
		resRetry, errRetry := runADBCommand(ctx, p, 4*time.Second, adbArgs(serial, "shell", retryCmd)...)
		if errRetry != nil {
			return VolumeWriteResult{}, errRetry
		}
		if cur2, min2, max2, ok2 := ParseMediaSessionVolumeOutput(resRetry.Output); ok2 {
			curIdx, gotMin, gotMax = cur2, min2, max2
			targetIdx = resolveTarget(gotMin, gotMax)
		}
	}

	tol := (VolumeStepUnit(gotMin, gotMax) - 1) / 2
	diff := curIdx - targetIdx
	if diff < 0 {
		diff = -diff
	}
	if diff <= tol {
		return VolumeWriteResult{
			VolumeKnown: true,
			VolumePct:   VolumePctForIndex(curIdx, gotMin, gotMax),
			VolumeIndex: curIdx,
			VolumeMin:   gotMin,
			VolumeMax:   gotMax,
		}, nil
	}

	plan := ComputeVolumeKeySteps(curIdx, targetIdx, gotMin, gotMax)
	if plan.Count == 0 {
		return VolumeWriteResult{
			VolumeKnown: true,
			VolumePct:   VolumePctForIndex(curIdx, gotMin, gotMax),
			VolumeIndex: curIdx,
			VolumeMin:   gotMin,
			VolumeMax:   gotMax,
		}, nil
	}

	keyCmd := "input keyevent" + strings.Repeat(" "+plan.KeyCode, plan.Count) + " >/dev/null 2>&1; cmd media_session volume --stream 3 --get 2>/dev/null"
	res2, err2 := runADBCommand(ctx, p, 5*time.Second, adbArgs(serial, "shell", keyCmd)...)
	if err2 != nil {
		return VolumeWriteResult{}, err2
	}
	afterIdx, afterMin, afterMax, ok2 := ParseMediaSessionVolumeOutput(res2.Output)
	if !ok2 {
		if res2.ExitCode != 0 {
			return VolumeWriteResult{}, errors.New("调节音量失败。")
		}
		return VolumeWriteResult{}, nil
	}

	final := VolumeWriteResult{
		VolumeKnown: true,
		VolumePct:   VolumePctForIndex(afterIdx, afterMin, afterMax),
		VolumeIndex: afterIdx,
		VolumeMin:   afterMin,
		VolumeMax:   afterMax,
	}
	if afterIdx == curIdx {
		return final, ErrVolumeControlRejected
	}
	return final, nil
}

// RemoteSubmixStreamState captures the parsed STREAM_MUSIC status for scrcpy remote_submix detection.
type RemoteSubmixStreamState struct {
	Active bool
	Muted  bool
	Min    int
	Max    int
	Cur    int
	HasMax bool
	HasCur bool
}

// RemoteSubmixBoostResult reports whether scrcpy's remote_submix output was active and boosted to 100%.
type RemoteSubmixBoostResult struct {
	Active  bool
	Applied bool
	Cur     int
	Max     int
}

const (
	remoteSubmixDumpMusicCmd = `dumpsys audio 2>/dev/null | { s=0; while read -r l; do case "$l" in "- STREAM_MUSIC:"*) s=1; printf '%s\n' "$l" ;; "- STREAM_"*) [ "$s" = 1 ] && break ;; *) [ "$s" = 1 ] && printf '%s\n' "$l" ;; esac; done; }`
	remoteSubmixGuardPrefix  = `if dumpsys audio 2>/dev/null | { s=0; while read -r l; do case "$l" in "- STREAM_MUSIC:"*) s=1 ;; "- STREAM_"*) [ "$s" = 1 ] && exit 1 ;; *"Devices:"*remote_submix*) [ "$s" = 1 ] && exit 0 ;; esac; done; exit 1; }; then `
	remoteSubmixGuardSuffix  = `; cmd media_session volume --stream 3 --get 2>/dev/null; echo SUBMIX_GUARD=OK; else echo SUBMIX_GUARD=SKIP; fi`
)

func parseRemoteSubmixCurrentValue(val string) (int, bool) {
	lower := strings.ToLower(val)
	idx := strings.Index(lower, "(remote_submix)")
	if idx < 0 {
		return 0, false
	}
	rest := val[idx+len("(remote_submix)"):]
	_, afterColon, ok := strings.Cut(rest, ":")
	if !ok {
		return 0, false
	}
	fields := strings.Fields(afterColon)
	if len(fields) == 0 {
		return 0, false
	}
	token := strings.TrimRight(fields[0], ",;")
	n, err := strconv.Atoi(token)
	if err != nil {
		return 0, false
	}
	return n, true
}

// ParseRemoteSubmixStreamState scans `dumpsys audio` output inside `- STREAM_MUSIC:` for remote_submix status.
func ParseRemoteSubmixStreamState(output string) RemoteSubmixStreamState {
	var (
		st             RemoteSubmixStreamState
		inStreamMusic  bool
		fallbackCur    int
		hasFallbackCur bool
	)
	lines := strings.FieldsFunc(output, func(r rune) bool { return r == '\r' || r == '\n' })
	for _, rawLine := range lines {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "- STREAM_") {
			if strings.HasPrefix(line, "- STREAM_MUSIC:") {
				inStreamMusic = true
				continue
			}
			if inStreamMusic {
				break
			}
			continue
		}
		if !inStreamMusic {
			continue
		}
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		key := strings.TrimSpace(k)
		val := strings.TrimSpace(v)
		switch key {
		case "Muted":
			st.Muted = strings.EqualFold(val, "true")
		case "Min":
			if n, ok := parseLeadingInt(val); ok {
				st.Min = n
			}
		case "Max":
			if n, ok := parseLeadingInt(val); ok {
				st.Max = n
				st.HasMax = true
			}
		case "streamVolume":
			if n, ok := parseLeadingInt(val); ok {
				st.Cur = n
				st.HasCur = true
			}
		case "Current":
			if n, ok := parseRemoteSubmixCurrentValue(val); ok {
				fallbackCur = n
				hasFallbackCur = true
			}
		case "Devices":
			st.Active = strings.Contains(strings.ToLower(val), "remote_submix")
		}
	}
	if !st.HasCur && hasFallbackCur {
		st.Cur = fallbackCur
		st.HasCur = true
	}
	return st
}

func runGuardedRemoteSubmixAction(ctx context.Context, p *paths.Paths, serial, action string, timeout time.Duration) (curIdx, gotMin, gotMax int, guardOK, volOK bool, err error) {
	shellCmd := remoteSubmixGuardPrefix + action + remoteSubmixGuardSuffix
	res, err := runADBCommand(ctx, p, timeout, adbArgs(serial, "shell", shellCmd)...)
	if err != nil {
		return 0, 0, 0, false, false, err
	}
	lines := strings.FieldsFunc(res.Output, func(r rune) bool { return r == '\r' || r == '\n' })
	for _, raw := range lines {
		if strings.TrimSpace(raw) == "SUBMIX_GUARD=OK" {
			guardOK = true
			break
		}
	}
	if !guardOK {
		return 0, 0, 0, false, false, nil
	}
	curIdx, gotMin, gotMax, volOK = ParseMediaSessionVolumeOutput(res.Output)
	return curIdx, gotMin, gotMax, true, volOK, nil
}

// EnsureRemoteSubmixFullVolume sets Android's STREAM_MUSIC remote_submix channel to 100% (Max)
// only when remote_submix is currently active, never touching speaker or other output devices.
func EnsureRemoteSubmixFullVolume(ctx context.Context, p *paths.Paths, serial string) (RemoteSubmixBoostResult, error) {
	res, err := runADBCommand(ctx, p, 4*time.Second, adbArgs(serial, "shell", remoteSubmixDumpMusicCmd)...)
	if err != nil {
		return RemoteSubmixBoostResult{}, err
	}
	st := ParseRemoteSubmixStreamState(res.Output)
	if !st.Active {
		return RemoteSubmixBoostResult{Active: false}, nil
	}

	minV, maxV := st.Min, st.Max
	if !st.HasMax || maxV <= minV {
		minV, maxV = 0, 15
	}
	if !st.Muted && st.HasCur && st.Cur >= maxV {
		return RemoteSubmixBoostResult{
			Active:  true,
			Applied: true,
			Cur:     st.Cur,
			Max:     maxV,
		}, nil
	}

	setAction := fmt.Sprintf("cmd media_session volume --stream 3 --set %d >/dev/null 2>&1", maxV)
	curIdx, gotMin, gotMax, guardOK, volOK, err := runGuardedRemoteSubmixAction(ctx, p, serial, setAction, 4*time.Second)
	if err != nil {
		return RemoteSubmixBoostResult{}, err
	}
	if !guardOK {
		return RemoteSubmixBoostResult{Active: false}, nil
	}
	if !volOK || gotMax <= gotMin {
		return RemoteSubmixBoostResult{Active: true, Applied: false, Cur: st.Cur, Max: maxV}, nil
	}

	if gotMax != maxV {
		retryAction := fmt.Sprintf("cmd media_session volume --stream 3 --set %d >/dev/null 2>&1", gotMax)
		c2, min2, max2, g2, v2, err2 := runGuardedRemoteSubmixAction(ctx, p, serial, retryAction, 4*time.Second)
		if err2 != nil {
			return RemoteSubmixBoostResult{}, err2
		}
		if !g2 {
			return RemoteSubmixBoostResult{Active: false}, nil
		}
		if v2 && max2 > min2 {
			curIdx, gotMin, gotMax = c2, min2, max2
		}
	}

	tol := (VolumeStepUnit(gotMin, gotMax) - 1) / 2
	if curIdx >= gotMax-tol {
		return RemoteSubmixBoostResult{
			Active:  true,
			Applied: true,
			Cur:     curIdx,
			Max:     gotMax,
		}, nil
	}

	plan := ComputeVolumeKeySteps(curIdx, gotMax, gotMin, gotMax)
	if plan.Count > 0 && plan.KeyCode == "24" {
		keyAction := "input keyevent" + strings.Repeat(" "+plan.KeyCode, plan.Count) + " >/dev/null 2>&1"
		afterIdx, afterMin, afterMax, g3, v3, err3 := runGuardedRemoteSubmixAction(ctx, p, serial, keyAction, 5*time.Second)
		if err3 != nil {
			return RemoteSubmixBoostResult{}, err3
		}
		if !g3 {
			return RemoteSubmixBoostResult{Active: false}, nil
		}
		if v3 && afterMax > afterMin {
			afterTol := (VolumeStepUnit(afterMin, afterMax) - 1) / 2
			return RemoteSubmixBoostResult{
				Active:  true,
				Applied: afterIdx >= afterMax-afterTol,
				Cur:     afterIdx,
				Max:     afterMax,
			}, nil
		}
	}

	return RemoteSubmixBoostResult{
		Active:  true,
		Applied: false,
		Cur:     curIdx,
		Max:     gotMax,
	}, nil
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

const displayPowerUnlockGuardShell = `w=$(dumpsys power 2>/dev/null | grep -m 1 'mWakefulness='); ` +
	`case "$w" in *Asleep*|*Dozing*) echo ERR:DEVICE_LOCKED; exit 0 ;; esac; ` +
	`t=$(dumpsys trust 2>/dev/null | grep -m 4 'deviceLocked='); ` +
	`tline=$(printf '%s\n' "$t" | grep -F -m 1 '(current)'); ` +
	`if [ -z "$tline" ]; then tline=$(printf '%s\n' "$t" | grep -F -m 1 '(id=0,'); fi; ` +
	`if [ -z "$tline" ]; then tline=$(printf '%s\n' "$t" | grep -F -m 1 'User '); fi; ` +
	`if [ -z "$tline" ]; then tline=$(printf '%s\n' "$t" | grep -F -m 1 'deviceLocked='); fi; ` +
	`case "$tline" in *'deviceLocked=1'*|*'deviceLocked=true'*) echo ERR:DEVICE_LOCKED; exit 0 ;; esac; ` +
	`win=$(dumpsys window policy 2>/dev/null | grep -E 'isStatusBarKeyguard|mShowingLockscreen|mInputRestricted|mKeyguardOccluded' | head -n 8); ` +
	`case "$win" in *'mInputRestricted=true'*) echo ERR:DEVICE_LOCKED; exit 0 ;; esac; ` +
	`case "$win" in *'mKeyguardOccluded=true'*) ;; *'mShowingLockscreen=true'*|*'isStatusBarKeyguard=true'*) echo ERR:DEVICE_LOCKED; exit 0 ;; esac; `

func parseCmdDisplayPowerResult(output string) (ok bool, locked bool) {
	lines := strings.FieldsFunc(output, func(r rune) bool { return r == '\r' || r == '\n' })
	for _, rawLine := range lines {
		line := strings.TrimSpace(rawLine)
		if line == "ERR:DEVICE_LOCKED" {
			return false, true
		}
		if strings.HasPrefix(line, "OK:CMD_DISPLAY:") {
			return true, false
		}
	}
	return false, false
}

// ParseCmdDisplayPowerOutput reports whether `cmd display power-off/power-reset` completed cleanly.
func ParseCmdDisplayPowerOutput(output string) bool {
	ok, locked := parseCmdDisplayPowerResult(output)
	return ok && !locked
}

// SetPhysicalDisplayPower turns the phone's physical screen panel off (`screenOff=true`) or on (`screenOff=false`)
// via `cmd display power-off/power-reset` on Android 15+ (and SurfaceControl/DisplayControl fallback on older OSes)
// without locking or waking a locked/asleep device.
func SetPhysicalDisplayPower(ctx context.Context, p *paths.Paths, serial string, screenOff bool) error {
	var shellCmd string
	modeArg := "on"
	if screenOff {
		modeArg = "off"
		shellCmd = displayPowerUnlockGuardShell + `if cmd display help 2>&1 | grep -q 'power-off'; then cmd display power-off 0 >/dev/null 2>&1 && echo OK:CMD_DISPLAY:off || echo ERR:CMD_DISPLAY:off; else echo UNSUPPORTED:CMD_DISPLAY; fi`
	} else {
		shellCmd = displayPowerUnlockGuardShell + `if cmd display help 2>&1 | grep -q 'power-reset'; then cmd display power-off 0 >/dev/null 2>&1; sleep 0.15; cmd display power-reset 0 >/dev/null 2>&1 && echo OK:CMD_DISPLAY:on || echo ERR:CMD_DISPLAY:on; else echo UNSUPPORTED:CMD_DISPLAY; fi`
	}
	if cmdRes, cmdErr := runADBCommand(ctx, p, 6*time.Second, adbArgs(serial, "shell", shellCmd)...); cmdErr == nil {
		ok, locked := parseCmdDisplayPowerResult(cmdRes.Output)
		if locked {
			return ErrDeviceLocked
		}
		if ok {
			return nil
		}
	}

	res, err := runIconHelperDex(ctx, p, serial, 8*time.Second, "--display-power", modeArg)
	if err != nil {
		return err
	}
	for _, rawLine := range strings.FieldsFunc(res.Output, func(r rune) bool { return r == '\r' || r == '\n' }) {
		line := strings.TrimSpace(rawLine)
		switch {
		case line == "ERR:DEVICE_LOCKED" || line == "OK:DISPLAY_POWER:on:asleep":
			return ErrDeviceLocked
		case strings.HasPrefix(line, "OK:DISPLAY_POWER:"):
			return nil
		case strings.HasPrefix(line, "ERR:DISPLAY_POWER:"):
			detail := strings.TrimSpace(strings.TrimPrefix(line, "ERR:DISPLAY_POWER:"))
			if detail == "" {
				return errors.New("切换手机息屏失败。")
			}
			return errors.New("切换手机息屏失败：" + detail)
		}
	}
	if msg := strings.TrimSpace(res.Output); msg != "" && res.ExitCode != 0 {
		return errors.New(msg)
	}
	return errors.New("切换手机息屏失败。")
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
	textLines []string
	extraKind string
	extraBuf  strings.Builder
	inActions bool
}

func (b *notificationBuilder) flushExtra() {
	if b == nil || b.extraKind == "" {
		return
	}
	raw := strings.TrimSpace(b.extraBuf.String())
	raw = strings.TrimSuffix(raw, ")")
	switch b.extraKind {
	case "title":
		b.notif.Title = normalizeNotificationText(raw)
	case "text":
		b.notif.Text = normalizeNotificationText(raw)
	case "bigText":
		b.bigText = normalizeNotificationMultiline(raw)
	case "subText":
		b.notif.SubText = normalizeNotificationText(raw)
	case "textLines":
		b.textLines = parseNotificationTextLines(raw)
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
	full := normalizeNotificationMultiline(n.Text)
	if len(b.textLines) > 0 {
		linesJoined := strings.Join(b.textLines, "\n")
		if len([]rune(linesJoined)) >= len([]rune(full)) {
			full = linesJoined
		}
		if n.Text == "" {
			n.Text = normalizeNotificationText(linesJoined)
		}
	}
	if b.bigText != "" {
		if len([]rune(b.bigText)) >= len([]rune(full)) {
			full = b.bigText
		}
		flatBig := normalizeNotificationText(b.bigText)
		if n.Text == "" || len([]rune(flatBig)) >= len([]rune(n.Text)) {
			n.Text = flatBig
		}
	}
	if full == "" {
		full = strings.TrimSpace(n.Text)
	}
	n.FullText = full
	if n.Title == "" && n.Text == "" && n.SubText == "" && n.FullText == "" {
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
					current.extraBuf.WriteByte('\n')
				}
				current.extraBuf.WriteString(trimmed)
				continue
			}
		}

		if current.inActions {
			if trimmed == "}" {
				current.inActions = false
				continue
			}
			if act, ok := parseNotificationActionLine(trimmed); ok {
				current.notif.Actions = append(current.notif.Actions, act)
				continue
			}
			if !isNotificationFieldLine(trimmed) {
				continue
			}
			current.inActions = false
		}

		switch {
		case trimmed == "actions={":
			current.flushExtra()
			current.inActions = true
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
		case strings.HasPrefix(trimmed, "android.textLines="):
			startTextLinesField(current, strings.TrimPrefix(trimmed, "android.textLines="))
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

func startTextLinesField(b *notificationBuilder, rawVal string) {
	trimmed := strings.TrimSpace(rawVal)
	var body string
	switch {
	case strings.HasPrefix(trimmed, "["):
		body = trimmed
	case strings.Contains(trimmed, " ("):
		idx := strings.Index(trimmed, " (")
		body = trimmed[idx+2:]
	case strings.IndexByte(trimmed, '(') >= 0:
		idx := strings.IndexByte(trimmed, '(')
		body = trimmed[idx+1:]
	case strings.Contains(trimmed, " ["):
		idx := strings.Index(trimmed, " [")
		body = trimmed[idx+1:]
	default:
		return
	}
	b.extraKind = "textLines"
	b.extraBuf.Reset()
	b.extraBuf.WriteString(body)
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

func normalizeNotificationMultiline(raw string) string {
	lines := strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n")
	var clean []string
	for _, ln := range lines {
		norm := normalizeNotificationText(ln)
		if norm != "" {
			clean = append(clean, norm)
		}
	}
	return strings.Join(clean, "\n")
}

func parseNotificationTextLines(raw string) []string {
	s := strings.TrimSpace(raw)
	if strings.HasPrefix(s, "(") && strings.HasSuffix(s, ")") {
		s = strings.TrimSpace(s[1 : len(s)-1])
	}
	s = strings.TrimPrefix(s, "[")
	s = strings.TrimSuffix(s, "]")
	if strings.TrimSpace(s) == "" {
		return nil
	}
	var parts []string
	if strings.Contains(s, "\n") {
		parts = strings.Split(s, "\n")
	} else {
		parts = strings.Split(s, ", ")
	}
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSuffix(strings.TrimSpace(p), ",")
		norm := normalizeNotificationText(p)
		if norm != "" {
			out = append(out, norm)
		}
	}
	return out
}

func parseNotificationActionLine(trimmed string) (NotificationAction, bool) {
	if !strings.HasPrefix(trimmed, "[") {
		return NotificationAction{}, false
	}
	closeIdx := strings.IndexByte(trimmed, ']')
	if closeIdx <= 1 {
		return NotificationAction{}, false
	}
	idx, err := strconv.Atoi(strings.TrimSpace(trimmed[1:closeIdx]))
	if err != nil || idx < 0 {
		return NotificationAction{}, false
	}
	rest := strings.TrimSpace(trimmed[closeIdx+1:])
	if !strings.HasPrefix(rest, `"`) {
		return NotificationAction{}, false
	}
	arrowIdx := strings.LastIndex(rest, `" -> `)
	if arrowIdx <= 0 {
		return NotificationAction{}, false
	}
	title := normalizeNotificationText(rest[1:arrowIdx])
	if title == "" || strings.EqualFold(title, "null") {
		return NotificationAction{}, false
	}
	rhs := strings.TrimSpace(rest[arrowIdx+len(`" -> `):])
	hasPI := !strings.EqualFold(rhs, "null") && strings.Contains(rhs, "PendingIntent")
	isAct := hasPI && strings.Contains(rhs, "startActivity")
	return NotificationAction{
		Index:            idx,
		Title:            title,
		HasPendingIntent: hasPI,
		IsActivity:       isAct,
	}, true
}

func shellSingleQuote(raw string) string {
	return "'" + strings.ReplaceAll(raw, "'", `'\''`) + "'"
}

// ActionInvokeResult classifies the outcome of invoking a Notification.Action on the device.
type ActionInvokeResult uint8

const (
	ActionInvoked ActionInvokeResult = iota
	ActionNeedsRemoteInput
	ActionUnsupported
)

// DismissNotifications cancels dismissible notifications via the temporary shell helper,
// falling back to `cmd notification snooze` when the ROM restricts listener cancellation.
func DismissNotifications(ctx context.Context, p *paths.Paths, serial string, notifKeys []string) (usedSnooze bool, err error) {
	var cleanKeys []string
	seen := make(map[string]struct{}, len(notifKeys))
	for _, raw := range notifKeys {
		k := strings.TrimSpace(raw)
		if k == "" || strings.ContainsAny(k, "\r\n\x00") {
			continue
		}
		if _, ok := seen[k]; ok {
			continue
		}
		seen[k] = struct{}{}
		cleanKeys = append(cleanKeys, k)
	}
	if len(cleanKeys) == 0 {
		return false, errors.New("通知标识无效。")
	}

	args := append([]string{"--notif-dismiss"}, cleanKeys...)
	if res, helperErr := runIconHelperDex(ctx, p, serial, 10*time.Second, args...); helperErr == nil {
		for _, line := range strings.FieldsFunc(res.Output, func(r rune) bool { return r == '\r' || r == '\n' }) {
			if strings.HasPrefix(strings.TrimSpace(line), "OK:DISMISS:") {
				return false, nil
			}
		}
	}

	var cmds []string
	for _, k := range cleanKeys {
		cmds = append(cmds, fmt.Sprintf("cmd notification snooze --for 86400000 %s", shellSingleQuote(k)))
	}
	err = runADBShellAction(ctx, p, serial, 6*time.Second, "暂隐手机通知失败。", strings.Join(cmds, "; "))
	return true, err
}

// DismissNotification cancels or temporarily snoozes a single dismissible Android notification over ADB.
func DismissNotification(ctx context.Context, p *paths.Paths, serial, notifKey string) error {
	_, err := DismissNotifications(ctx, p, serial, []string{notifKey})
	return err
}

// InvokeNotificationAction sends a notification's declared PendingIntent action via the temporary shell helper.
func InvokeNotificationAction(ctx context.Context, p *paths.Paths, serial, notifKey string, actionIndex int) (ActionInvokeResult, error) {
	clean := strings.TrimSpace(notifKey)
	if clean == "" || strings.ContainsAny(clean, "\r\n\x00") || actionIndex < 0 {
		return ActionUnsupported, errors.New("通知快捷操作参数无效。")
	}
	res, err := runIconHelperDex(ctx, p, serial, 10*time.Second, "--notif-action", clean, strconv.Itoa(actionIndex))
	if err != nil {
		return ActionUnsupported, err
	}
	for _, rawLine := range strings.FieldsFunc(res.Output, func(r rune) bool { return r == '\r' || r == '\n' }) {
		line := strings.TrimSpace(rawLine)
		switch {
		case line == "OK:ACTION":
			return ActionInvoked, nil
		case line == "ERR:REMOTE_INPUT":
			return ActionNeedsRemoteInput, nil
		case strings.HasPrefix(line, "ERR:"):
			return ActionUnsupported, errors.New(strings.TrimPrefix(line, "ERR:"))
		}
	}
	if res.ExitCode != 0 {
		return ActionUnsupported, errors.New("执行通知快捷操作失败。")
	}
	return ActionUnsupported, errors.New("系统限制后台触发该通知操作。")
}

func runADBCommandBytes(ctx context.Context, p *paths.Paths, timeout time.Duration, args ...string) ([]byte, error) {
	adbExe := runtime.AdbExe(p)
	if _, err := os.Stat(adbExe); err != nil {
		return nil, errors.New("未找到 adb.exe")
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	cmd := exec.CommandContext(runCtx, adbExe, args...)
	cmd.Dir = filepath.Dir(adbExe)
	hideWindow(cmd)

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	if errors.Is(runCtx.Err(), context.DeadlineExceeded) {
		return nil, errors.New("ADB 命令执行超时。")
	}
	if err != nil {
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return nil, errors.New(msg)
		}
		return nil, err
	}
	return stdout.Bytes(), nil
}

var pngMagicHeader = []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}

// IsValidPNG reports whether data begins with the 8-byte PNG signature.
func IsValidPNG(data []byte) bool {
	return len(data) >= len(pngMagicHeader) && bytes.Equal(data[:len(pngMagicHeader)], pngMagicHeader)
}

// CaptureScreenshotPNG captures the phone screen as raw PNG bytes via read-only `adb exec-out screencap -p`.
func CaptureScreenshotPNG(ctx context.Context, p *paths.Paths, serial string) ([]byte, error) {
	data, err := runADBCommandBytes(ctx, p, 8*time.Second, adbArgs(serial, "exec-out", "screencap", "-p")...)
	if err != nil {
		return nil, errors.New("截屏失败，请确认手机已解锁并保持连接。")
	}
	if !IsValidPNG(data) {
		return nil, errors.New("截屏失败，请确认手机已解锁并保持连接。")
	}
	return data, nil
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

const deviceLockStateShellCmd = deviceTrustWinShellCmd + `; echo ---PWR---; dumpsys power 2>/dev/null | grep -m 1 'mWakefulness='`

type dispPowerTracker struct {
	dispKind       string
	hasSFPower     bool
	sfOff          bool
	hasWakefulness bool
	wakefulnessOff bool
}

func (d *dispPowerTracker) feed(line string) {
	if strings.HasPrefix(line, "Virtual Display ") {
		d.dispKind = "virtual"
		return
	}
	if strings.HasPrefix(line, "Display ") {
		d.dispKind = "physical"
		return
	}
	if val, ok := strings.CutPrefix(line, "powerMode="); ok {
		if d.dispKind == "physical" && !d.hasSFPower {
			d.hasSFPower = true
			m := strings.ToLower(strings.TrimSpace(val))
			d.sfOff = !(m == "on" || m == "normal" || m == "2")
		}
		return
	}
	d.feedWakefulness(line)
}

func (d *dispPowerTracker) feedWakefulness(line string) {
	if idx := strings.Index(line, "mWakefulness="); idx >= 0 {
		fields := strings.Fields(line[idx+len("mWakefulness="):])
		if len(fields) > 0 {
			w := strings.ToLower(fields[0])
			if w == "asleep" || w == "dozing" {
				d.hasWakefulness = true
				d.wakefulnessOff = true
			} else if w == "awake" {
				d.hasWakefulness = true
				d.wakefulnessOff = false
			}
		}
	}
}

func (d *dispPowerTracker) physicalScreen() (off bool, known bool) {
	if d.hasSFPower {
		return d.sfOff, true
	}
	if d.hasWakefulness {
		return d.wakefulnessOff, true
	}
	return false, false
}

type lockStateTracker struct {
	hasCurrent, currentLocked bool
	hasID0, id0Locked         bool
	hasUser, userLocked       bool
	hasAnyTrust, anyTrustLock bool

	hasShowing, showingLockscreen bool
	hasKeyguard, statusKeyguard   bool
	hasOccluded, keyguardOccluded bool
	hasInputRestr, inputRestr     bool
}

func (l *lockStateTracker) feedTrust(line string) {
	if val, ok := extractDeviceLockedFlag(line); ok {
		if !l.hasCurrent && strings.Contains(line, "(current)") {
			l.hasCurrent, l.currentLocked = true, val
		}
		if !l.hasID0 && strings.Contains(line, "(id=0,") {
			l.hasID0, l.id0Locked = true, val
		}
		if !l.hasUser && strings.HasPrefix(line, "User ") {
			l.hasUser, l.userLocked = true, val
		}
		if !l.hasAnyTrust {
			l.hasAnyTrust, l.anyTrustLock = true, val
		}
	}
}

func (l *lockStateTracker) feedWin(line string) {
	if v, ok := extractBoolAttr(line, "mShowingLockscreen"); ok {
		l.hasShowing, l.showingLockscreen = true, v
	}
	if v, ok := extractBoolAttr(line, "isStatusBarKeyguard"); ok {
		l.hasKeyguard, l.statusKeyguard = true, v
	}
	if v, ok := extractBoolAttr(line, "mKeyguardOccluded"); ok {
		l.hasOccluded, l.keyguardOccluded = true, v
	}
	if v, ok := extractBoolAttr(line, "mInputRestricted"); ok {
		l.hasInputRestr, l.inputRestr = true, v
	}
}

func (l *lockStateTracker) resolve(hasWakefulness, wakefulnessOff bool) (locked bool, known bool) {
	var trustLocked, trustKnown bool
	switch {
	case l.hasCurrent:
		trustLocked, trustKnown = l.currentLocked, true
	case l.hasID0:
		trustLocked, trustKnown = l.id0Locked, true
	case l.hasUser:
		trustLocked, trustKnown = l.userLocked, true
	case l.hasAnyTrust:
		trustLocked, trustKnown = l.anyTrustLock, true
	}

	var winLocked, winKnown bool
	occluded := l.hasOccluded && l.keyguardOccluded
	switch {
	case l.hasShowing:
		winLocked, winKnown = l.showingLockscreen && !occluded, true
	case l.hasKeyguard:
		winLocked, winKnown = l.statusKeyguard && !occluded, true
	case l.hasInputRestr:
		winLocked, winKnown = l.inputRestr, true
	}

	locked = (trustKnown && trustLocked) || (winKnown && winLocked) || (hasWakefulness && wakefulnessOff)
	known = trustKnown || winKnown || (hasWakefulness && wakefulnessOff)
	return locked, known
}

// QueryDevicePowerLockState fetches physical display power and keyguard lock status in a single lightweight ADB call.
func QueryDevicePowerLockState(ctx context.Context, p *paths.Paths, serial string) DevicePowerLockState {
	res, err := runADBCommand(ctx, p, 3*time.Second, adbArgs(serial, "shell", devicePowerLockStateShellCmd)...)
	if err != nil {
		return DevicePowerLockState{}
	}
	if res.ExitCode != 0 && strings.TrimSpace(res.Output) == "" {
		return DevicePowerLockState{}
	}
	return ParseDevicePowerLockStateOutput(res.Output)
}

// ParseDevicePowerLockStateOutput parses combined SurfaceFlinger/PowerManager/Trust/WindowPolicy stdout.
func ParseDevicePowerLockStateOutput(output string) DevicePowerLockState {
	var (
		section string
		disp    dispPowerTracker
		lock    lockStateTracker
		out     DevicePowerLockState
	)
	lines := strings.FieldsFunc(output, func(r rune) bool { return r == '\r' || r == '\n' })
	for _, rawLine := range lines {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}
		switch line {
		case "---DISP---":
			section = "disp"
			continue
		case "---TRUST---":
			section = "trust"
			continue
		case "---WIN---":
			section = "win"
			continue
		case "---PWR---":
			section = "pwr"
			continue
		}
		switch section {
		case "disp":
			disp.feed(line)
		case "trust":
			lock.feedTrust(line)
		case "win":
			lock.feedWin(line)
		case "pwr":
			disp.feedWakefulness(line)
		}
	}
	if off, known := disp.physicalScreen(); known {
		out.PhysicalScreenKnown = true
		out.PhysicalScreenOff = off
	}
	if locked, known := lock.resolve(disp.hasWakefulness, disp.wakefulnessOff); known {
		out.DeviceLockedKnown = true
		out.DeviceLocked = locked
	}
	return out
}

// QueryDeviceLockState queries whether the target Android device's main lock/keyguard is currently locked.
func QueryDeviceLockState(ctx context.Context, p *paths.Paths, serial string) (locked bool, known bool) {
	res, err := runADBCommand(ctx, p, 2*time.Second, adbArgs(serial, "shell", deviceLockStateShellCmd)...)
	if err != nil {
		return false, false
	}
	if res.ExitCode != 0 && strings.TrimSpace(res.Output) == "" {
		return false, false
	}
	return ParseDeviceLockStateOutput(res.Output)
}

func extractDeviceLockedFlag(line string) (locked bool, ok bool) {
	idx := strings.Index(line, "deviceLocked=")
	if idx < 0 {
		return false, false
	}
	rest := line[idx+len("deviceLocked="):]
	if rest == "" {
		return false, false
	}
	switch {
	case rest[0] == '1' || strings.HasPrefix(rest, "true"):
		return true, true
	case rest[0] == '0' || strings.HasPrefix(rest, "false"):
		return false, true
	default:
		return false, false
	}
}

func extractBoolAttr(line, key string) (val bool, ok bool) {
	prefix := key + "="
	idx := strings.Index(line, prefix)
	if idx < 0 {
		return false, false
	}
	rest := line[idx+len(prefix):]
	switch {
	case strings.HasPrefix(rest, "true"):
		return true, true
	case strings.HasPrefix(rest, "false"):
		return false, true
	default:
		return false, false
	}
}

// ParseDeviceLockStateOutput parses combined `dumpsys trust`, `dumpsys window policy`, and wakefulness stdout into (locked, known).
func ParseDeviceLockStateOutput(output string) (locked bool, known bool) {
	var (
		section string
		disp    dispPowerTracker
		lock    lockStateTracker
	)

	lines := strings.FieldsFunc(output, func(r rune) bool { return r == '\r' || r == '\n' })
	for _, rawLine := range lines {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}
		switch line {
		case "---TRUST---":
			section = "trust"
			continue
		case "---WIN---":
			section = "win"
			continue
		case "---PWR---":
			section = "pwr"
			continue
		}

		if section == "trust" || section == "" {
			lock.feedTrust(line)
			if section == "trust" {
				continue
			}
		}
		if section == "win" || section == "" {
			lock.feedWin(line)
		}
		if section == "pwr" || section == "" {
			disp.feedWakefulness(line)
		}
	}

	return lock.resolve(disp.hasWakefulness, disp.wakefulnessOff)
}
