package scrcpy

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/0xjax/scrcpy-gui/internal/paths"
)

const maxParsedBackgroundApps = 25

// DeviceBackgroundApp represents an app still alive in the phone's background / recent tasks.
type DeviceBackgroundApp struct {
	Package    string
	ActiveProc bool
	FromRecent bool
}

var ignoredBackgroundExact = map[string]struct{}{
	"android":                              {},
	"com.android.systemui":                 {},
	"com.android.shell":                    {},
	"com.android.permissioncontroller":     {},
	"com.android.packageinstaller":         {},
	"com.google.android.packageinstaller":  {},
	"com.android.gms":                      {},
	"com.android.vending":                  {},
	"com.miui.home":                        {},
	"com.sec.android.app.launcher":         {},
	"com.google.android.apps.nexuslauncher": {},
}

var ignoredBackgroundPrefixes = []string{
	"com.android.inputmethod.",
	"com.android.launcher",
	"com.bbk.launcher",
	"com.vivo.launcher",
	"com.oppo.launcher",
	"com.huawei.android.launcher",
	"com.oneplus.launcher",
	"com.hihonor.android.launcher",
}

func isIgnoredBackgroundPackage(pkg string) bool {
	lower := strings.ToLower(strings.TrimSpace(pkg))
	if lower == "" || !strings.Contains(lower, ".") {
		return true
	}
	if _, ok := ignoredBackgroundExact[lower]; ok {
		return true
	}
	for _, prefix := range ignoredBackgroundPrefixes {
		if strings.HasPrefix(lower, prefix) {
			return true
		}
	}
	return false
}

// QueryBackgroundApps reads recent tasks and live LRU processes from the connected phone via read-only ADB,
// buffering `dumpsys -t 3` output in device RAM before writing to ADB stdout.
func QueryBackgroundApps(ctx context.Context, p *paths.Paths, serial string) ([]DeviceBackgroundApp, error) {
	const shellCmd = `_r=$(dumpsys -t 3 activity recents 2>/dev/null); _l=$(dumpsys -t 3 activity lru 2>/dev/null); printf '%s\n%s\n%s\n%s\n' '---RECENTS---' "$_r" '---LRU---' "$_l"`
	res, err := runADBCommand(ctx, p, 5*time.Second, adbArgs(serial, "shell", shellCmd)...)
	if err != nil {
		return nil, err
	}
	if res.ExitCode != 0 && strings.TrimSpace(res.Output) == "" {
		return nil, errors.New("读取手机后台应用失败。")
	}
	return ParseBackgroundAppsOutput(res.Output), nil
}

// ParseBackgroundAppsOutput merges `dumpsys activity recents` and `dumpsys activity lru` into
// a deduplicated list of background apps still alive (or recently active) on the phone.
func ParseBackgroundAppsOutput(output string) []DeviceBackgroundApp {
	lines := strings.FieldsFunc(output, func(r rune) bool { return r == '\r' || r == '\n' })

	var (
		section    string
		recents    []string
		recentSeen = make(map[string]struct{})
		lruOrder   []string
		liveSet    = make(map[string]string) // lowerPkg -> canonicalPkg
	)

	type recentBlock struct {
		skip       bool
		realPkg    string
		origPkg    string
		cmpPkg     string
		affPkg     string
	}
	var curRecent *recentBlock

	commitRecent := func() {
		if curRecent == nil {
			return
		}
		if !curRecent.skip {
			pkg := curRecent.realPkg
			if pkg == "" {
				pkg = curRecent.origPkg
			}
			if pkg == "" {
				pkg = curRecent.cmpPkg
			}
			if pkg == "" {
				pkg = curRecent.affPkg
			}
			if pkg != "" && !isIgnoredBackgroundPackage(pkg) {
				lower := strings.ToLower(pkg)
				if _, exists := recentSeen[lower]; !exists {
					recentSeen[lower] = struct{}{}
					recents = append(recents, pkg)
				}
			}
		}
		curRecent = nil
	}

	for _, rawLine := range lines {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}
		switch line {
		case "---RECENTS---":
			commitRecent()
			section = "recents"
			continue
		case "---LRU---":
			commitRecent()
			section = "lru"
			continue
		}

		switch section {
		case "recents":
			if strings.HasPrefix(line, "* Recent #") || strings.HasPrefix(line, "Recent #") {
				commitRecent()
				skip := strings.Contains(line, "type=home") || strings.Contains(line, "type=recents")
				curRecent = &recentBlock{skip: skip}
				if aff := extractRecentAffinityPackage(line); aff != "" {
					curRecent.affPkg = aff
				}
				continue
			}
			if curRecent == nil {
				continue
			}
			if strings.Contains(line, "type=home") || strings.Contains(line, "type=recents") {
				curRecent.skip = true
			}
			if curRecent.realPkg == "" {
				if pkg := extractRecentComponentPackage(line, "realActivity="); pkg != "" {
					curRecent.realPkg = pkg
				}
			}
			if curRecent.origPkg == "" {
				if pkg := extractRecentComponentPackage(line, "origActivity="); pkg != "" {
					curRecent.origPkg = pkg
				}
			}
			if curRecent.cmpPkg == "" {
				if pkg := extractRecentComponentPackage(line, "cmp="); pkg != "" {
					curRecent.cmpPkg = pkg
				}
			}
			if curRecent.affPkg == "" {
				if pkg := extractRecentAffinityPackage(line); pkg != "" {
					curRecent.affPkg = pkg
				}
			}

		case "lru":
			if pkg := extractLRUProcessPackage(line); pkg != "" && !isIgnoredBackgroundPackage(pkg) {
				lower := strings.ToLower(pkg)
				if _, exists := liveSet[lower]; !exists {
					liveSet[lower] = pkg
					lruOrder = append(lruOrder, pkg)
				}
			}
		}
	}
	commitRecent()

	var out []DeviceBackgroundApp
	if len(liveSet) > 0 {
		for _, pkg := range recents {
			if _, alive := liveSet[strings.ToLower(pkg)]; alive {
				out = append(out, DeviceBackgroundApp{
					Package:    pkg,
					ActiveProc: true,
					FromRecent: true,
				})
				if len(out) >= maxParsedBackgroundApps {
					return out
				}
			}
		}
		if len(out) == 0 && len(recents) == 0 {
			for _, pkg := range lruOrder {
				out = append(out, DeviceBackgroundApp{
					Package:    pkg,
					ActiveProc: true,
					FromRecent: false,
				})
				if len(out) >= maxParsedBackgroundApps {
					return out
				}
			}
		}
		return out
	}

	for _, pkg := range recents {
		out = append(out, DeviceBackgroundApp{
			Package:    pkg,
			ActiveProc: false,
			FromRecent: true,
		})
		if len(out) >= maxParsedBackgroundApps {
			break
		}
	}
	return out
}

func extractRecentComponentPackage(line, marker string) string {
	idx := strings.Index(line, marker)
	if idx < 0 {
		return ""
	}
	rest := line[idx+len(marker):]
	if end := strings.IndexAny(rest, " \t},)]"); end >= 0 {
		rest = rest[:end]
	}
	pkg, _, hasSlash := strings.Cut(strings.TrimSpace(rest), "/")
	if !hasSlash {
		return ""
	}
	pkg = strings.TrimSpace(pkg)
	if !IsValidPackageName(pkg) || !strings.Contains(pkg, ".") {
		return ""
	}
	return pkg
}

func extractRecentAffinityPackage(line string) string {
	for _, marker := range []string{"affinity=", "A="} {
		idx := strings.Index(line, marker)
		if idx < 0 {
			continue
		}
		rest := line[idx+len(marker):]
		if end := strings.IndexAny(rest, " \t},)]"); end >= 0 {
			rest = rest[:end]
		}
		rest = strings.TrimSpace(rest)
		if _, right, hasColon := strings.Cut(rest, ":"); hasColon {
			rest = strings.TrimSpace(right)
		}
		if IsValidPackageName(rest) && strings.Contains(rest, ".") {
			return rest
		}
	}
	return ""
}

func extractLRUProcessPackage(line string) string {
	for _, tok := range strings.Fields(line) {
		left, uid, hasSlash := strings.Cut(tok, "/")
		if !hasSlash || uid == "" {
			continue
		}
		if uid[0] != 'u' && (uid[0] < '0' || uid[0] > '9') {
			continue
		}
		pidStr, procName, hasColon := strings.Cut(left, ":")
		if !hasColon || !isAllASCIIDigits(pidStr) {
			continue
		}
		basePkg, _, _ := strings.Cut(procName, ":")
		basePkg = strings.TrimSpace(basePkg)
		if IsValidPackageName(basePkg) && strings.Contains(basePkg, ".") {
			return basePkg
		}
	}
	return ""
}

func isAllASCIIDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}
