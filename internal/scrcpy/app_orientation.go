package scrcpy

import (
	"context"
	"fmt"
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
