package scrcpy

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/0xjax/scrcpy-gui/internal/paths"
)

// AppOrientationLock classifies an Android launcher activity's declared screenOrientation policy.
type AppOrientationLock uint8

const (
	AppOrientUnknown AppOrientationLock = iota
	AppOrientFlexible
	AppOrientPortraitLocked
	AppOrientLandscapeLocked
)

// ParseResolveActivityOrientation extracts the launcher ActivityInfo's screenOrientation lock policy
// from `adb shell cmd package resolve-activity` output.
func ParseResolveActivityOrientation(output string) AppOrientationLock {
	sawSection := false
	fallbackLock := AppOrientUnknown

	lines := strings.FieldsFunc(output, func(r rune) bool { return r == '\r' || r == '\n' })
	for _, raw := range lines {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "ActivityInfo:") {
			sawSection = true
			continue
		}
		if lock, ok := parseScreenOrientationLine(line); ok {
			if sawSection {
				return lock
			}
			if fallbackLock == AppOrientUnknown {
				fallbackLock = lock
			}
		}
	}
	return fallbackLock
}

func parseScreenOrientationLine(line string) (AppOrientationLock, bool) {
	const key = "screenOrientation="
	for _, tok := range strings.Fields(line) {
		if !strings.HasPrefix(tok, key) {
			continue
		}
		valStr := strings.TrimSpace(tok[len(key):])
		code, err := strconv.Atoi(valStr)
		if err != nil {
			continue
		}
		switch code {
		case 1, 7, 9, 12:
			return AppOrientPortraitLocked, true
		case 0, 6, 8, 11:
			return AppOrientLandscapeLocked, true
		default:
			return AppOrientFlexible, true
		}
	}
	return AppOrientUnknown, false
}

// ParseBatchResolveActivityOrientation parses concatenated `===PKG:<pkg>===` sections emitted by
// QueryAppsOrientationLocks into a lowercase-package map of orientation locks.
func ParseBatchResolveActivityOrientation(output string) map[string]AppOrientationLock {
	out := make(map[string]AppOrientationLock)
	var curPkg string
	var buf strings.Builder

	flush := func() {
		if curPkg == "" {
			return
		}
		if lock := ParseResolveActivityOrientation(buf.String()); lock != AppOrientUnknown {
			out[strings.ToLower(curPkg)] = lock
		}
		buf.Reset()
	}

	lines := strings.FieldsFunc(output, func(r rune) bool { return r == '\r' || r == '\n' })
	for _, raw := range lines {
		line := strings.TrimSpace(raw)
		if strings.HasPrefix(line, "===PKG:") && strings.HasSuffix(line, "===") && len(line) > len("===PKG:===") {
			flush()
			curPkg = strings.TrimSpace(line[len("===PKG:") : len(line)-len("===")])
			continue
		}
		if curPkg != "" {
			buf.WriteString(raw)
			buf.WriteByte('\n')
		}
	}
	flush()
	return out
}

// QueryAppOrientationLock queries a single package's launcher activity orientation lock via read-only ADB.
func QueryAppOrientationLock(ctx context.Context, p *paths.Paths, serial, pkg string) AppOrientationLock {
	cleanPkg := strings.TrimSpace(pkg)
	if !IsValidPackageName(cleanPkg) {
		return AppOrientUnknown
	}
	res, err := runADBCommand(
		ctx,
		p,
		3*time.Second,
		adbArgs(serial, "shell", "cmd", "package", "resolve-activity", "-a", "android.intent.action.MAIN", "-c", "android.intent.category.LAUNCHER", cleanPkg)...,
	)
	if err != nil || (res.ExitCode != 0 && strings.TrimSpace(res.Output) == "") {
		return AppOrientUnknown
	}
	return ParseResolveActivityOrientation(res.Output)
}

// QueryAppsOrientationLocks queries launcher activity orientation locks for multiple packages in one ADB call.
func QueryAppsOrientationLocks(ctx context.Context, p *paths.Paths, serial string, pkgs []string) map[string]AppOrientationLock {
	seen := make(map[string]struct{}, len(pkgs))
	validPkgs := make([]string, 0, len(pkgs))
	for _, raw := range pkgs {
		clean := strings.TrimSpace(raw)
		if !IsValidPackageName(clean) {
			continue
		}
		k := strings.ToLower(clean)
		if _, ok := seen[k]; ok {
			continue
		}
		seen[k] = struct{}{}
		validPkgs = append(validPkgs, clean)
	}
	if len(validPkgs) == 0 {
		return nil
	}

	shellCmd := fmt.Sprintf(
		`for p in %s; do echo "===PKG:$p==="; cmd package resolve-activity -a android.intent.action.MAIN -c android.intent.category.LAUNCHER "$p" 2>/dev/null; done`,
		strings.Join(validPkgs, " "),
	)
	res, err := runADBCommand(ctx, p, 8*time.Second, adbArgs(serial, "shell", shellCmd)...)
	if err != nil || (res.ExitCode != 0 && strings.TrimSpace(res.Output) == "") {
		return nil
	}
	return ParseBatchResolveActivityOrientation(res.Output)
}

type runtimeOrientKind uint8

const (
	runtimeOrientInvalid runtimeOrientKind = iota
	runtimeOrientPortrait
	runtimeOrientLandscape
	runtimeOrientFlexible
	runtimeOrientAmbiguous
)

func (k runtimeOrientKind) toLock() AppOrientationLock {
	switch k {
	case runtimeOrientPortrait:
		return AppOrientPortraitLocked
	case runtimeOrientLandscape:
		return AppOrientLandscapeLocked
	case runtimeOrientFlexible:
		return AppOrientFlexible
	default:
		return AppOrientUnknown
	}
}

func parseRuntimeOrientationToken(raw string) (runtimeOrientKind, bool) {
	s := strings.TrimSpace(strings.TrimRight(strings.TrimSpace(raw), ",;)}"))
	if s == "" {
		return runtimeOrientInvalid, false
	}
	if code, err := strconv.Atoi(s); err == nil {
		switch code {
		case 1, 7, 9, 12:
			return runtimeOrientPortrait, true
		case 0, 6, 8, 11:
			return runtimeOrientLandscape, true
		case 3, 5, 14:
			return runtimeOrientAmbiguous, true
		case -1, 2, 4, 10, 13:
			return runtimeOrientFlexible, true
		default:
			return runtimeOrientAmbiguous, true
		}
	}
	upper := strings.TrimPrefix(strings.ToUpper(s), "SCREEN_ORIENTATION_")
	switch upper {
	case "PORTRAIT", "SENSOR_PORTRAIT", "REVERSE_PORTRAIT", "USER_PORTRAIT":
		return runtimeOrientPortrait, true
	case "LANDSCAPE", "SENSOR_LANDSCAPE", "REVERSE_LANDSCAPE", "USER_LANDSCAPE":
		return runtimeOrientLandscape, true
	case "UNSPECIFIED", "USER", "SENSOR", "FULL_SENSOR", "FULL_USER":
		return runtimeOrientFlexible, true
	case "BEHIND", "NOSENSOR", "LOCKED":
		return runtimeOrientAmbiguous, true
	default:
		return runtimeOrientInvalid, false
	}
}

type activityHistRecord struct {
	active        bool
	headerIndent  int
	pkg           string
	displayID     int
	rootOfTask    bool
	finishing     bool
	noDisplay     bool
	sawState      bool
	state         string
	hasRequested  bool
	requestedKind runtimeOrientKind
	hasOverride   bool
	overrideKind  runtimeOrientKind
	hasLegacy     bool
	legacyKind    runtimeOrientKind
}

func countLeadingIndent(s string) int {
	n := 0
	for n < len(s) && (s[n] == ' ' || s[n] == '\t') {
		n++
	}
	return n
}

func parseActivityHistHeader(raw string) (indent int, fallbackPkg string, fallbackDisplayID int, ok bool) {
	fallbackDisplayID = -1
	indent = countLeadingIndent(raw)
	trimmed := strings.TrimRight(raw[indent:], " \t\r")
	if !strings.HasPrefix(trimmed, "* Hist") {
		return 0, "", -1, false
	}
	rest := trimmed[len("* Hist"):]
	if len(rest) == 0 || (rest[0] != ' ' && rest[0] != '\t') {
		return 0, "", -1, false
	}
	rest = strings.TrimLeft(rest, " \t")
	if !strings.HasPrefix(rest, "#") {
		return 0, "", -1, false
	}
	rest = rest[1:]
	digits := 0
	for digits < len(rest) && rest[digits] >= '0' && rest[digits] <= '9' {
		digits++
	}
	if digits == 0 || digits >= len(rest) || rest[digits] != ':' {
		return 0, "", -1, false
	}
	rest = rest[digits+1:]
	if len(rest) == 0 || (rest[0] != ' ' && rest[0] != '\t') {
		return 0, "", -1, false
	}
	rest = strings.TrimLeft(rest, " \t")
	if !strings.HasPrefix(rest, "ActivityRecord{") {
		return 0, "", -1, false
	}

	inner := rest[len("ActivityRecord{"):]
	if end := strings.IndexByte(inner, '}'); end >= 0 {
		inner = inner[:end]
	}
	for _, tok := range strings.Fields(inner) {
		if fallbackPkg == "" {
			if slash := strings.IndexByte(tok, '/'); slash > 0 {
				cand := tok[:slash]
				if IsValidPackageName(cand) {
					fallbackPkg = cand
				}
			}
		}
		if fallbackDisplayID < 0 && len(tok) >= 2 && tok[0] == 'd' {
			if id, err := strconv.Atoi(tok[1:]); err == nil && id >= 0 {
				fallbackDisplayID = id
			}
		}
	}
	return indent, fallbackPkg, fallbackDisplayID, true
}

func parseActivityHistBodyLine(rec *activityHistRecord, trimmed string) {
	for _, tok := range strings.Fields(trimmed) {
		eq := strings.IndexByte(tok, '=')
		if eq <= 0 {
			continue
		}
		key := tok[:eq]
		val := strings.TrimRight(tok[eq+1:], ",;)}")
		switch key {
		case "packageName":
			if IsValidPackageName(val) {
				rec.pkg = val
			}
		case "rootOfTask":
			if strings.EqualFold(val, "true") {
				rec.rootOfTask = true
			} else if strings.EqualFold(val, "false") {
				rec.rootOfTask = false
			}
		case "displayId":
			if id, err := strconv.Atoi(val); err == nil && id >= 0 {
				rec.displayID = id
			}
		case "state":
			if val != "" {
				rec.sawState = true
				rec.state = strings.ToUpper(val)
			}
		case "finishing":
			if strings.EqualFold(val, "true") {
				rec.finishing = true
			} else if strings.EqualFold(val, "false") {
				rec.finishing = false
			}
		case "mNoDisplay":
			if strings.EqualFold(val, "true") {
				rec.noDisplay = true
			} else if strings.EqualFold(val, "false") {
				rec.noDisplay = false
			}
		case "requestedOrientation":
			if kind, ok := parseRuntimeOrientationToken(val); ok {
				rec.hasRequested = true
				rec.requestedKind = kind
			}
		case "overrideOrientation":
			if kind, ok := parseRuntimeOrientationToken(val); ok {
				rec.hasOverride = true
				rec.overrideKind = kind
			}
		case "mOrientation":
			if kind, ok := parseRuntimeOrientationToken(val); ok {
				rec.hasLegacy = true
				rec.legacyKind = kind
			}
		}
	}
}

// ParseRunningActivitiesOrientations extracts live root-activity orientation policies per package
// from `adb shell dumpsys activity activities` output.
func ParseRunningActivitiesOrientations(output string) map[string]AppOrientationLock {
	type scoredOrient struct {
		lock  AppOrientationLock
		score int
	}
	best := make(map[string]scoredOrient)
	var rec activityHistRecord

	flush := func() {
		if !rec.active {
			return
		}
		defer func() { rec = activityHistRecord{} }()

		cleanPkg := strings.TrimSpace(rec.pkg)
		if !IsValidPackageName(cleanPkg) || !rec.rootOfTask || rec.finishing || rec.noDisplay || !rec.sawState {
			return
		}
		var stateBonus int
		switch rec.state {
		case "RESUMED":
			stateBonus = 2
		case "PAUSED":
			stateBonus = 1
		case "STOPPED":
			stateBonus = 0
		default:
			return
		}

		var lock AppOrientationLock
		switch {
		case rec.hasRequested && rec.requestedKind != runtimeOrientAmbiguous:
			lock = rec.requestedKind.toLock()
		case rec.hasOverride && rec.overrideKind != runtimeOrientAmbiguous:
			lock = rec.overrideKind.toLock()
		case rec.hasLegacy && rec.legacyKind != runtimeOrientAmbiguous:
			lock = rec.legacyKind.toLock()
		case !rec.hasRequested && !rec.hasOverride && !rec.hasLegacy:
			lock = AppOrientFlexible
		default:
			return
		}
		if lock == AppOrientUnknown {
			return
		}

		score := stateBonus
		if rec.displayID > 0 {
			score += 4
		}
		pkgKey := strings.ToLower(cleanPkg)
		if prev, exists := best[pkgKey]; !exists || score > prev.score {
			best[pkgKey] = scoredOrient{lock: lock, score: score}
		}
	}

	lines := strings.Split(output, "\n")
	for _, raw := range lines {
		lineNoCR := strings.TrimRight(raw, "\r")
		trimmed := strings.TrimSpace(lineNoCR)
		if trimmed == "" {
			continue
		}
		indent := countLeadingIndent(lineNoCR)
		if rec.active && indent <= rec.headerIndent {
			flush()
		}
		if hIndent, fbPkg, fbDisp, ok := parseActivityHistHeader(lineNoCR); ok {
			if rec.active {
				flush()
			}
			rec = activityHistRecord{
				active:       true,
				headerIndent: hIndent,
				pkg:          fbPkg,
				displayID:    fbDisp,
			}
			continue
		}
		if !rec.active {
			continue
		}
		parseActivityHistBodyLine(&rec, trimmed)
	}
	if rec.active {
		flush()
	}

	if len(best) == 0 {
		return nil
	}
	out := make(map[string]AppOrientationLock, len(best))
	for k, v := range best {
		out[k] = v.lock
	}
	return out
}

// QueryRunningActivitiesOrientations queries live root-activity orientation states via read-only ADB,
// buffering `dumpsys -t 3 activity activities` in device RAM before streaming over ADB.
func QueryRunningActivitiesOrientations(ctx context.Context, p *paths.Paths, serial string) map[string]AppOrientationLock {
	const shellCmd = `_out=$(dumpsys -t 3 activity activities 2>/dev/null); printf '%s\n' "$_out"`
	res, err := runADBCommand(ctx, p, 5*time.Second, adbArgs(serial, "shell", shellCmd)...)
	if err != nil || (res.ExitCode != 0 && strings.TrimSpace(res.Output) == "") {
		return nil
	}
	return ParseRunningActivitiesOrientations(res.Output)
}

// AppOrientationCache stores per-device runtime orientation observations inside data/cache/orientation.json.
type AppOrientationCache struct {
	UpdatedAt int64                        `json:"updatedAt,omitempty"`
	Devices   map[string]map[string]string `json:"devices,omitempty"`
}

// FormatOrientationLockCacheValue serializes a definitive AppOrientationLock for disk caching.
func FormatOrientationLockCacheValue(lock AppOrientationLock) string {
	switch lock {
	case AppOrientPortraitLocked:
		return "portrait"
	case AppOrientLandscapeLocked:
		return "landscape"
	case AppOrientFlexible:
		return "flexible"
	default:
		return ""
	}
}

// ParseOrientationLockCacheValue parses a cached orientation value back into AppOrientationLock.
func ParseOrientationLockCacheValue(raw string) AppOrientationLock {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "portrait":
		return AppOrientPortraitLocked
	case "landscape":
		return AppOrientLandscapeLocked
	case "flexible":
		return AppOrientFlexible
	default:
		return AppOrientUnknown
	}
}

// LoadAppOrientationCache reads per-device runtime orientation observations from data/cache/orientation.json.
func LoadAppOrientationCache(p *paths.Paths) AppOrientationCache {
	if p == nil {
		return AppOrientationCache{}
	}
	raw, err := os.ReadFile(p.OrientationCachePath())
	if err != nil {
		return AppOrientationCache{}
	}
	var loaded AppOrientationCache
	if err := json.Unmarshal(raw, &loaded); err != nil {
		return AppOrientationCache{}
	}
	clean := AppOrientationCache{
		UpdatedAt: loaded.UpdatedAt,
	}
	if len(loaded.Devices) > 0 {
		cleanDevices := make(map[string]map[string]string, len(loaded.Devices))
		for devKey, pkgMap := range loaded.Devices {
			cleanDev := strings.TrimSpace(devKey)
			if cleanDev == "" || len(pkgMap) == 0 {
				continue
			}
			cleanPkgs := make(map[string]string, len(pkgMap))
			for pkg, rawVal := range pkgMap {
				k := strings.ToLower(strings.TrimSpace(pkg))
				if !IsValidPackageName(k) {
					continue
				}
				if norm := FormatOrientationLockCacheValue(ParseOrientationLockCacheValue(rawVal)); norm != "" {
					cleanPkgs[k] = norm
				}
			}
			if len(cleanPkgs) > 0 {
				cleanDevices[cleanDev] = cleanPkgs
			}
		}
		if len(cleanDevices) > 0 {
			clean.Devices = cleanDevices
		}
	}
	return clean
}

// SaveAppOrientationCache atomically persists per-device runtime orientation observations to data/cache/orientation.json.
func SaveAppOrientationCache(p *paths.Paths, cache AppOrientationCache) error {
	if p == nil {
		return nil
	}
	if cache.Devices == nil {
		cache.Devices = map[string]map[string]string{}
	}
	cacheDir := p.CacheDir()
	if err := os.MkdirAll(cacheDir, 0o755); err != nil {
		return err
	}

	encoded, err := json.MarshalIndent(cache, "", "  ")
	if err != nil {
		return err
	}
	encoded = append(encoded, '\n')

	tmpFile, err := os.CreateTemp(cacheDir, "orientation-*.json.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmpFile.Name()

	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := tmpFile.Write(encoded); err != nil {
		_ = tmpFile.Close()
		return err
	}
	if err := tmpFile.Close(); err != nil {
		return err
	}

	destPath := p.OrientationCachePath()
	if err := os.MkdirAll(filepath.Dir(destPath), 0o755); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, destPath); err != nil {
		_ = os.Remove(destPath)
		if err2 := os.Rename(tmpPath, destPath); err2 != nil {
			return err2
		}
	}
	cleanup = false
	return nil
}
